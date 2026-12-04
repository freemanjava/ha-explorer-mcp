package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
	"github.com/freemanjava/ha-explorer-mcp/internal/model"
	"github.com/freemanjava/ha-explorer-mcp/internal/policy"
	"github.com/freemanjava/ha-explorer-mcp/internal/redact"
)

// dashboardReader is get_dashboard's read surface: a dashboard's mapped
// structure plus the registered frontend resources (P10-04). It is satisfied
// by lovelace.Reader; the tool never sees a raw Lovelace payload.
type dashboardReader interface {
	Dashboard(ctx context.Context, urlPath string) (model.Dashboard, error)
	Resources(ctx context.Context) ([]model.DashboardResource, bool, error)
}

// GetDashboardInput is get_dashboard's typed input: an optional url_path and
// nothing an agent could use as a free-form route or query. The reader checks
// it against HA's own dashboard list before any config frame is sent.
type GetDashboardInput struct {
	Dashboard string `json:"dashboard,omitempty" jsonschema:"the dashboard's url_path, e.g. lovelace-energy; omit for the default dashboard"`
}

// dashboardPathPattern is Phase 10's url_path grammar (Design Notes). It is
// checked here as well as in the reader so a bad value is refused as input
// before the tool does any work.
var dashboardPathPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// dashboardEnvelopeBytes is the room kept for the fields around views and
// templates (provenance, counters, resources) when the byte cap is applied.
// A generous bound on what is not a view, not a measurement.
const dashboardEnvelopeBytes = 4096

// bindGetDashboard registers get_dashboard's typed handler. Its output type is
// any because DashboardCard nests itself: the SDK cannot infer a JSON Schema for
// a recursive type and would panic at registration (as for get_automation_logic).
// The result is still the model.Dashboard value, serialized as structured content.
func bindGetDashboard(reader dashboardReader, profile policy.Profile, secrets []string) binder {
	return func(srv *sdkmcp.Server, def *sdkmcp.Tool) {
		sdkmcp.AddTool(srv, def, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in GetDashboardInput) (*sdkmcp.CallToolResult, any, error) {
			out, err := getDashboard(ctx, reader, profile, in, secrets...)
			if err != nil {
				return nil, nil, err
			}
			return nil, out, nil
		})
	}
}

// getDashboard reads one dashboard as structure and applies the privacy
// profile (D-10-6, D-09-4, D-09-6). A dashboard HA cannot serve to this
// principal answers Unsupported with a reason, never an empty one (rule 7); an
// unknown dashboard is ErrNotFound, and the two stay distinct.
func getDashboard(ctx context.Context, reader dashboardReader, profile policy.Profile, in GetDashboardInput, secrets ...string) (model.Dashboard, error) {
	if in.Dashboard != "" && !dashboardPathPattern.MatchString(in.Dashboard) {
		return model.Dashboard{}, fmt.Errorf("get_dashboard: %w: dashboard is not a valid url_path", ha.ErrNotFound)
	}
	envelope := model.Dashboard{Source: "home_assistant_core", ObservedAt: time.Now().UTC(), URLPath: in.Dashboard}

	d, err := reader.Dashboard(ctx, in.Dashboard)
	if err != nil {
		if errors.Is(err, ha.ErrUnsupported) {
			envelope.Unsupported = true
			envelope.UnsupportedReason = fmt.Sprintf("the dashboard configuration cannot be read: %v", err)
			return envelope, nil
		}
		return model.Dashboard{}, err
	}

	applier := dashboardPrivacy{
		deny:           profile.Private == policy.HandlingDeny,
		allowTemplates: profile.Private == policy.HandlingAllow,
		redactor:       redact.New(profile, secrets...),
	}
	d.Source, d.ObservedAt = envelope.Source, envelope.ObservedAt
	d.Views = applier.views(d.Views)
	d.Templates = applier.templateTexts(d.Templates)
	d.IdsWithheld = applier.ids
	d.TemplatesWithheld = applier.templates

	// Resources are a second read: if it fails the dashboard is still the
	// answer, but the list is marked unavailable rather than left empty.
	resources, partial, rerr := reader.Resources(ctx)
	switch {
	case rerr != nil:
		d.ResourcesUnavailable = true
	default:
		d.Resources = resources
		d.ResourcesPartial = partial
	}

	if capDashboardBytes(&d, maxResponseBytes(ctx)) {
		d.Truncated = true
	}
	return d, nil
}

// dashboardPrivacy applies the profile to a mapped dashboard, counting what it
// removes. It works on copies: the reader's value is never mutated.
type dashboardPrivacy struct {
	deny           bool
	allowTemplates bool
	redactor       *redact.Redactor
	ids            int
	templates      int
}

func (p *dashboardPrivacy) views(in []model.DashboardView) []model.DashboardView {
	if in == nil {
		return nil
	}
	out := make([]model.DashboardView, len(in))
	for i, v := range in {
		out[i] = v
		out[i].Cards = p.cards(v.Cards)
	}
	return out
}

func (p *dashboardPrivacy) cards(in []model.DashboardCard) []model.DashboardCard {
	if in == nil {
		return nil
	}
	out := make([]model.DashboardCard, len(in))
	for i, c := range in {
		out[i] = c
		out[i].Entities = p.entities(c.Entities)
		out[i].Children = p.cards(c.Children)
	}
	return out
}

// entities masks a PRIVATE entity id under deny (D-09-4): the card and its
// type stay, only the id is withheld, and IdsWithheld counts it. A card that
// names none gets [], never null (D-10-14 rule 5).
func (p *dashboardPrivacy) entities(in []model.EntityID) []model.EntityID {
	out := make([]model.EntityID, len(in))
	for i, id := range in {
		out[i] = id
		if p.deny && policy.ClassifyEntityWithClass(id, "") == policy.SensitivityPrivate {
			out[i] = maskedID
			p.ids++
		}
	}
	return out
}

// templateTexts ships template text only under allow (D-09-6), scrubbed of the
// process's secrets; mask and deny withhold it and count it.
func (p *dashboardPrivacy) templateTexts(in []model.Template) []model.Template {
	if len(in) == 0 {
		return nil
	}
	if !p.allowTemplates {
		p.templates += len(in)
		return nil
	}
	out := make([]model.Template, len(in))
	for i, t := range in {
		out[i] = t
		out[i].Text = p.redactor.Text(t.Text)
	}
	return out
}

// capDashboardBytes keeps views in order, then templates, until the byte budget
// is spent, drops the rest, and reports whether it dropped any.
func capDashboardBytes(d *model.Dashboard, max int64) bool {
	budget := max - dashboardEnvelopeBytes
	dropped := false

	keptViews := 0
	for _, v := range d.Views {
		size := jsonBytes(v)
		if dropped || size > budget {
			dropped = true
			break
		}
		budget -= size
		keptViews++
	}
	d.Views = d.Views[:keptViews]

	keptTemplates := 0
	for _, t := range d.Templates {
		size := jsonBytes(t)
		if dropped || size > budget {
			dropped = true
			break
		}
		budget -= size
		keptTemplates++
	}
	d.Templates = d.Templates[:keptTemplates]
	return dropped
}

// jsonBytes approximates one value's serialized size for the byte cap,
// including the comma that separates it from the next in its array.
func jsonBytes(v any) int64 {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return int64(len(b)) + 1
}
