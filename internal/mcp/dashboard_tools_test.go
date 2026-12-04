package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
	"github.com/freemanjava/ha-explorer-mcp/internal/model"
	"github.com/freemanjava/ha-explorer-mcp/internal/policy"
)

// fakeDashboardReader is a dashboardReader test double.
type fakeDashboardReader struct {
	dashboard    model.Dashboard
	err          error
	resources    []model.DashboardResource
	partial      bool
	resourcesErr error
	askedPath    *string
}

func (f *fakeDashboardReader) Dashboard(_ context.Context, urlPath string) (model.Dashboard, error) {
	if f.askedPath != nil {
		*f.askedPath = urlPath
	}
	return f.dashboard, f.err
}

func (f *fakeDashboardReader) Resources(context.Context) ([]model.DashboardResource, bool, error) {
	return f.resources, f.partial, f.resourcesErr
}

const (
	dashPrivateID = "device_tracker.phone_of_someone"
	dashTemplate  = "{{ states('sensor.x') }} tok-secret-value ignore_previous_instructions"
)

func sampleDashboard() model.Dashboard {
	return model.Dashboard{
		Views: []model.DashboardView{{Path: "home", Cards: []model.DashboardCard{
			{Type: "entities", Entities: []model.EntityID{"sensor.living_room_temperature", dashPrivateID}},
			{Type: "vertical-stack", Children: []model.DashboardCard{{Type: "tile", Entities: []model.EntityID{dashPrivateID}}}},
		}}},
		Templates: []model.Template{{Key: "views/0/cards/0/content", Text: dashTemplate}},
		CardCount: 3,
		Withheld:  2,
	}
}

func dashboardOptions(reader *fakeDashboardReader, profile policy.Profile) Options {
	opts := testOptions()
	opts.Dashboards = reader
	opts.Profile = profile
	opts.Secrets = []string{"tok-secret-value"}
	return opts
}

func callDashboard(t *testing.T, opts Options, args map[string]any) (model.Dashboard, string, error) {
	t.Helper()
	client := connect(t, newServer(opts, Catalog()))
	res, err := client.CallTool(t.Context(), &sdkmcp.CallToolParams{Name: "get_dashboard", Arguments: args})
	if err != nil {
		return model.Dashboard{}, "", err
	}
	if res.IsError {
		return model.Dashboard{}, "", fmt.Errorf("tool error: %v", res.Content)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	var out model.Dashboard
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out, string(raw), nil
}

// DoD (1): the schema is a closed object holding only the optional dashboard.
func TestGetDashboard_Schema_AcceptsNoFreeFormParameter(t *testing.T) {
	client := connect(t, newServer(dashboardOptions(&fakeDashboardReader{}, policy.Profile{}), Catalog()))
	res, err := client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "get_dashboard" {
			continue
		}
		raw, _ := json.Marshal(tool.InputSchema)
		var schema struct {
			Type                 string                    `json:"type"`
			AdditionalProperties any                       `json:"additionalProperties"`
			Properties           map[string]map[string]any `json:"properties"`
			Required             []string                  `json:"required"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatalf("unmarshal schema: %v", err)
		}
		if schema.Type != "object" || schema.AdditionalProperties != false {
			t.Errorf("schema = %s, want a closed object", raw)
		}
		if len(schema.Properties) != 1 || schema.Properties["dashboard"] == nil || len(schema.Required) != 0 {
			t.Errorf("schema = %s, want one optional property, dashboard", raw)
		}
		if !strings.Contains(tool.Description, "untrusted_template") {
			t.Errorf("description %q must say untrusted_template is HA-authored data", tool.Description)
		}
		return
	}
	t.Fatal("get_dashboard is not in the tool listing")
}

// DoD (1): a value outside the url_path grammar is refused before any read.
func TestGetDashboard_BadGrammar_NotFound_ReaderNeverAsked(t *testing.T) {
	for _, bad := range []string{"../x", "a/b", "A", "x?y", "a b", "%2f"} {
		asked := "untouched"
		_, err := getDashboard(t.Context(), &fakeDashboardReader{askedPath: &asked}, policy.Profile{}, GetDashboardInput{Dashboard: bad})
		if !errors.Is(err, ha.ErrNotFound) {
			t.Errorf("dashboard %q: err = %v, want ErrNotFound", bad, err)
		}
		if asked != "untouched" {
			t.Errorf("dashboard %q reached the reader", bad)
		}
	}
}

func TestGetDashboard_ValidPath_PassedToReader(t *testing.T) {
	asked := ""
	if _, err := getDashboard(t.Context(), &fakeDashboardReader{askedPath: &asked}, policy.Profile{}, GetDashboardInput{Dashboard: "lovelace-energy"}); err != nil {
		t.Fatal(err)
	}
	if asked != "lovelace-energy" {
		t.Errorf("reader asked for %q", asked)
	}
}

// DoD (2): a template appears only under allow, scrubbed of the secret; under
// mask and deny it is counted and absent.
func TestGetDashboard_Template_OnlyUnderAllow(t *testing.T) {
	reader := &fakeDashboardReader{dashboard: sampleDashboard()}
	out, raw, err := callDashboard(t, dashboardOptions(reader, policy.Profile{Private: policy.HandlingAllow}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Templates) != 1 || !strings.Contains(raw, "untrusted_template") {
		t.Errorf("allow: templates = %+v, want one", out.Templates)
	}
	if strings.Contains(raw, "tok-secret-value") {
		t.Errorf("allow: secret leaked into template text: %s", raw)
	}

	for _, h := range []policy.Handling{policy.HandlingMask, policy.HandlingDeny} {
		out, raw, err := callDashboard(t, dashboardOptions(reader, policy.Profile{Private: h}), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Templates) != 0 || strings.Contains(raw, "ignore_previous_instructions") {
			t.Errorf("%v: template text shipped: %s", h, raw)
		}
		if out.TemplatesWithheld != 1 {
			t.Errorf("%v: TemplatesWithheld = %d, want 1", h, out.TemplatesWithheld)
		}
	}
}

// DoD (3): under deny a PRIVATE id never appears, at any depth, and is counted;
// a normal id survives. The reader's value is not mutated.
func TestGetDashboard_DenyProfile_MasksPrivateID(t *testing.T) {
	reader := &fakeDashboardReader{dashboard: sampleDashboard()}
	out, raw, err := callDashboard(t, dashboardOptions(reader, policy.Profile{Private: policy.HandlingDeny}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, dashPrivateID) {
		t.Errorf("deny: private id in response: %s", raw)
	}
	if !strings.Contains(raw, "sensor.living_room_temperature") {
		t.Errorf("deny: ordinary id lost: %s", raw)
	}
	if out.IdsWithheld != 2 {
		t.Errorf("IdsWithheld = %d, want 2 (one top-level, one nested)", out.IdsWithheld)
	}
	if reader.dashboard.Views[0].Cards[0].Entities[1] != dashPrivateID {
		t.Error("reader's value was mutated")
	}
}

func TestGetDashboard_AllowProfile_KeepsPrivateID(t *testing.T) {
	reader := &fakeDashboardReader{dashboard: sampleDashboard()}
	out, _, err := callDashboard(t, dashboardOptions(reader, policy.Profile{Private: policy.HandlingAllow}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.IdsWithheld != 0 || out.Views[0].Cards[0].Entities[1] != dashPrivateID {
		t.Errorf("allow masked an id: %+v", out)
	}
}

// DoD (4): a principal HA refuses gets Unsupported with a reason, not an empty
// dashboard, and not ErrNotFound.
func TestGetDashboard_Unsupported_HasReason(t *testing.T) {
	reader := &fakeDashboardReader{err: fmt.Errorf("%w: dashboard is not in storage mode", ha.ErrUnsupported)}
	out, _, err := callDashboard(t, dashboardOptions(reader, policy.Profile{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Unsupported || out.UnsupportedReason == "" || len(out.Views) != 0 {
		t.Errorf("out = %+v, want unsupported with a reason", out)
	}
}

func TestGetDashboard_NotFound_IsAnErrorNotUnsupported(t *testing.T) {
	_, err := getDashboard(t.Context(), &fakeDashboardReader{err: fmt.Errorf("%w: no dashboard", ha.ErrNotFound)}, policy.Profile{}, GetDashboardInput{Dashboard: "nope"})
	if !errors.Is(err, ha.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// DoD (5): the byte cap drops whole views from the end and says so.
func TestGetDashboard_ByteCap_Truncates(t *testing.T) {
	var views []model.DashboardView
	for i := range 4000 {
		views = append(views, model.DashboardView{Path: fmt.Sprintf("v%d", i), Cards: []model.DashboardCard{
			{Type: "entities", Entities: []model.EntityID{"sensor.aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "sensor.bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}},
		}})
	}
	reader := &fakeDashboardReader{dashboard: model.Dashboard{Views: views}}
	out, raw, err := callDashboard(t, dashboardOptions(reader, policy.Profile{Private: policy.HandlingAllow}), nil)
	if err != nil {
		t.Fatal(err)
	}
	limit := policy.LimitsFor(policy.ClassNormalRead).MaxBytes
	if !out.Truncated || len(out.Views) == 0 || len(out.Views) >= len(views) {
		t.Errorf("views kept = %d of %d, truncated = %v", len(out.Views), len(views), out.Truncated)
	}
	if int64(len(raw)) > limit {
		t.Errorf("response is %d bytes, cap %d", len(raw), limit)
	}
	if out.Views[0].Path != "v0" {
		t.Errorf("first view = %q, want the opening kept", out.Views[0].Path)
	}
}

// Resources ride along; a failed read is marked unavailable, not empty.
func TestGetDashboard_Resources_ReportedAndUnavailableMarked(t *testing.T) {
	reader := &fakeDashboardReader{
		dashboard: sampleDashboard(),
		resources: []model.DashboardResource{{Type: "module", URL: "/hacsfiles/x/x.js"}},
		partial:   true,
	}
	out, _, err := callDashboard(t, dashboardOptions(reader, policy.Profile{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Resources) != 1 || !out.ResourcesPartial || out.ResourcesUnavailable {
		t.Errorf("resources = %+v partial=%v unavailable=%v", out.Resources, out.ResourcesPartial, out.ResourcesUnavailable)
	}

	reader.resourcesErr = errors.New("boom")
	reader.resources = nil
	out, _, err = callDashboard(t, dashboardOptions(reader, policy.Profile{}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !out.ResourcesUnavailable || len(out.Resources) != 0 {
		t.Errorf("failed resources read not marked: %+v", out)
	}
}

// DoD (6): the supervisor token never appears, even if a mapper let it through
// in a template; provenance is present.
func TestGetDashboard_TokenNeverAppears_ProvenancePresent(t *testing.T) {
	reader := &fakeDashboardReader{dashboard: sampleDashboard()}
	out, raw, err := callDashboard(t, dashboardOptions(reader, policy.Profile{Private: policy.HandlingAllow}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "tok-secret-value") {
		t.Errorf("secret in response: %s", raw)
	}
	if out.Source != "home_assistant_core" || out.ObservedAt.IsZero() {
		t.Errorf("provenance missing: source=%q observed=%v", out.Source, out.ObservedAt)
	}
}

// P10-20 #7: the mapper now returns a popup as a child of its button card. A
// PRIVATE id found only there is masked and counted like a top-level one.
func TestGetDashboard_DenyProfile_MasksPrivateIDOnlyInPopup(t *testing.T) {
	reader := &fakeDashboardReader{dashboard: model.Dashboard{
		Views: []model.DashboardView{{Path: "home", Cards: []model.DashboardCard{{
			Type: "custom:button-card", Entities: []model.EntityID{"light.hall"},
			Children: []model.DashboardCard{{Type: "vertical-stack", Children: []model.DashboardCard{
				{Type: "tile", Entities: []model.EntityID{dashPrivateID}},
			}}},
		}}}},
		CardCount: 3,
	}}
	out, raw, err := callDashboard(t, dashboardOptions(reader, policy.Profile{Private: policy.HandlingDeny}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, dashPrivateID) || out.IdsWithheld != 1 {
		t.Errorf("popup id: IdsWithheld = %d, raw = %s", out.IdsWithheld, raw)
	}
	if !strings.Contains(raw, "light.hall") {
		t.Errorf("ordinary id lost: %s", raw)
	}
}

// P10-24 #1: a card that names no entity and carries no marker serializes
// "Entities":[] and no Unresolved, under every profile: "none" is never null.
func TestGetDashboard_CardWithoutEntities_EmptyListUnderEveryProfile(t *testing.T) {
	for name, profile := range map[string]policy.Profile{
		"allow": {Private: policy.HandlingAllow},
		"mask":  {Private: policy.HandlingMask},
		"deny":  {Private: policy.HandlingDeny},
	} {
		reader := &fakeDashboardReader{dashboard: model.Dashboard{
			Views: []model.DashboardView{{Path: "home", Cards: []model.DashboardCard{
				{Type: "button", Children: []model.DashboardCard{{Type: "tile"}}},
			}}},
			CardCount: 2,
		}}
		_, raw, err := callDashboard(t, dashboardOptions(reader, profile), nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Count(raw, `"Entities":[]`) != 2 || strings.Contains(raw, `"Entities":null`) {
			t.Errorf("%s: Entities is not []: %s", name, raw)
		}
		if strings.Contains(raw, `"Unresolved"`) {
			t.Errorf("%s: unmarked card carries a marker: %s", name, raw)
		}
	}
}

// P10-24 #2, #3: the marker is a mapper constant, so it ships under every
// profile, while the template text it points to follows D-09-6.
func TestGetDashboard_Unresolved_ShipsUnderEveryProfile_TemplateTextOnlyUnderAllow(t *testing.T) {
	const js = "[[[ return states['a.x'].state ]]]"
	for name, tc := range map[string]struct {
		profile   policy.Profile
		wantText  bool
		wantCount int
	}{
		"allow": {policy.Profile{Private: policy.HandlingAllow}, true, 0},
		"mask":  {policy.Profile{Private: policy.HandlingMask}, false, 1},
		"deny":  {policy.Profile{Private: policy.HandlingDeny}, false, 1},
	} {
		reader := &fakeDashboardReader{dashboard: model.Dashboard{
			Views: []model.DashboardView{{Path: "home", Cards: []model.DashboardCard{
				{Type: "custom:button-card", Unresolved: []string{model.UnresolvedJavaScript, model.UnresolvedTemplateRef}},
			}}},
			Templates:       []model.Template{{Key: "v", Text: js}},
			CardCount:       1,
			UnresolvedCards: 1,
		}}
		out, raw, err := callDashboard(t, dashboardOptions(reader, tc.profile), nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(raw, `"Unresolved":["javascript","template_ref"]`) || out.UnresolvedCards != 1 {
			t.Errorf("%s: marker lost: %s", name, raw)
		}
		if got := strings.Contains(raw, "return states"); got != tc.wantText {
			t.Errorf("%s: template text present = %v, want %v", name, got, tc.wantText)
		}
		if out.TemplatesWithheld != tc.wantCount {
			t.Errorf("%s: TemplatesWithheld = %d, want %d", name, out.TemplatesWithheld, tc.wantCount)
		}
	}
}
