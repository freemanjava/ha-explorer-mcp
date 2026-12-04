package ha

// The three Lovelace reads P10-01 allow-listed (phase 10 Design Notes). Each
// answered on the Pi in P10-02 (docs/research/2026-12-03-extended-read-sources.md).
// The save, delete and create siblings stay refused by absence from the
// allow-list, and the tests name them.
const (
	CommandLovelaceDashboardsList = "lovelace/dashboards/list"
	CommandLovelaceConfig         = "lovelace/config"
	CommandLovelaceResources      = "lovelace/resources"
)

// LovelaceConfigCommand asks lovelace/config for one dashboard's stored
// config. An empty URLPath omits the field, which selects the default
// dashboard; F-60 observed that a url_path selects a different one. Force is
// always false: the field exists only so the wire carries the constant, and
// nothing sets it.
type LovelaceConfigCommand struct {
	URLPath string `json:"url_path,omitempty"`
	Force   bool   `json:"force"`
}

// CommandType implements Command.
func (LovelaceConfigCommand) CommandType() string { return CommandLovelaceConfig }
