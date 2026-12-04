package lovelace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
	"github.com/freemanjava/ha-explorer-mcp/internal/model"
)

// DashboardReader is the read surface the get_dashboard tool depends on
// (P10-05). It is small on purpose: three reads, no argument that is a route.
type DashboardReader interface {
	// Dashboards lists the dashboards HA names, as url_path and mode.
	Dashboards(ctx context.Context) ([]model.DashboardSummary, error)
	// Dashboard reads one dashboard's mapped structure. An empty urlPath is
	// the default dashboard. An unknown dashboard is ha.ErrNotFound; one that
	// cannot be read (YAML mode, no stored config, non-admin) is ha.ErrUnsupported.
	Dashboard(ctx context.Context, urlPath string) (model.Dashboard, error)
	// Resources lists registered frontend resources, URLs cleaned. partial
	// means an entry was dropped as malformed, so the list is not the whole.
	Resources(ctx context.Context) (resources []model.DashboardResource, partial bool, err error)
}

// caller is what the reader needs of the connection: one command, one answer.
type caller interface {
	Call(ctx context.Context, cmd ha.Command) (json.RawMessage, error)
}

// storageMode is the only dashboard mode whose config HA serves as stored
// data; a YAML-mode dashboard lives in a file this server never reads.
const storageMode = "storage"

// configNotFoundCode is what HA answers when a storage dashboard exists but
// has never been saved: no config to map, which is not "absent".
const configNotFoundCode = "config_not_found"

// dashboardPathPattern is Phase 10's url_path grammar (Design Notes). It
// excludes every character that could escape a path or smuggle a value, so a
// path is checked here before any frame is sent, and then against the list.
var dashboardPathPattern = tokenPattern

// Reader implements DashboardReader over the gateway-guarded connection.
type Reader struct {
	call caller
}

var _ DashboardReader = (*Reader)(nil)

// NewReader returns a reader that fetches through call.
func NewReader(call caller) *Reader {
	return &Reader{call: call}
}

// Dashboards implements DashboardReader.
func (r *Reader) Dashboards(ctx context.Context) ([]model.DashboardSummary, error) {
	raw, err := r.call.Call(ctx, ha.BareCommand(ha.CommandLovelaceDashboardsList))
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("lovelace: decoding lovelace/dashboards/list: %w", err)
	}
	out := make([]model.DashboardSummary, 0, len(list))
	for _, item := range list {
		path, _ := item["url_path"].(string)
		if path == "" {
			continue
		}
		mode, _ := item["mode"].(string)
		if mode != storageMode && mode != "yaml" {
			mode = ""
		}
		admin, _ := item["require_admin"].(bool)
		out = append(out, model.DashboardSummary{URLPath: path, Mode: mode, RequireAdmin: admin})
	}
	return out, nil
}

// Dashboard implements DashboardReader.
func (r *Reader) Dashboard(ctx context.Context, urlPath string) (model.Dashboard, error) {
	if urlPath != "" {
		if err := r.checkReadable(ctx, urlPath); err != nil {
			return model.Dashboard{}, err
		}
	}
	raw, err := r.call.Call(ctx, ha.LovelaceConfigCommand{URLPath: urlPath})
	if err != nil {
		var cmdErr *ha.CommandError
		if errors.As(err, &cmdErr) && cmdErr.Code == configNotFoundCode {
			return model.Dashboard{}, fmt.Errorf("%w: dashboard has no stored config", ha.ErrUnsupported)
		}
		return model.Dashboard{}, err
	}
	d, err := MapConfig(raw)
	if err != nil {
		return model.Dashboard{}, err
	}
	d.URLPath = urlPath
	return d, nil
}

// checkReadable refuses before any config frame: a path outside the grammar or
// not in HA's own list is ErrNotFound, and one in YAML mode is ErrUnsupported.
// The two stay distinct (P10-04 #4).
func (r *Reader) checkReadable(ctx context.Context, urlPath string) error {
	if !dashboardPathPattern.MatchString(urlPath) {
		return fmt.Errorf("%w: dashboard path is not a valid url_path", ha.ErrNotFound)
	}
	list, err := r.Dashboards(ctx)
	if err != nil {
		return err
	}
	for _, s := range list {
		if s.URLPath != urlPath {
			continue
		}
		if s.Mode != storageMode {
			return fmt.Errorf("%w: dashboard is not in storage mode, its config is a file this server does not read", ha.ErrUnsupported)
		}
		return nil
	}
	return fmt.Errorf("%w: no dashboard with that url_path", ha.ErrNotFound)
}

// Resources implements DashboardReader.
func (r *Reader) Resources(ctx context.Context) ([]model.DashboardResource, bool, error) {
	raw, err := r.call.Call(ctx, ha.BareCommand(ha.CommandLovelaceResources))
	if err != nil {
		return nil, false, err
	}
	resources, partial := MapResources(raw)
	return resources, partial, nil
}
