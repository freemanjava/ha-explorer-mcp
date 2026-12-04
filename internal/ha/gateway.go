package ha

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// The WebSocket commands this binary is permitted to send. Every entry was
// observed answering successfully against live HA 2026.8.3 by a Phase 00
// probe; nothing is listed on the strength of the architecture doc's
// illustrative lists alone (P1-02, phase 01 "Depends On").
//
// Sources: docs/research/2026-08-23-ha-registry-apis.md (P0-04),
// docs/research/2026-08-23-ha-automation-traces.md (P0-05),
// docs/research/2026-08-23-ha-history-statistics.md (P0-07).
const (
	// Core state and identity.
	CommandGetConfig = "get_config"
	CommandGetStates = "get_states"

	// Registries. list_for_display is absent on purpose: it is a
	// *display-filtered* population, not a cheaper form of the full list
	// (P0-04 finding 1), and inventory reads the full list. Like
	// trace/contexts, auth/current_user, entity_registry/get and
	// category_registry/list, it is re-added with its caller (D-08-3, F-40).
	CommandEntityRegistryList = "config/entity_registry/list"
	CommandDeviceRegistryList = "config/device_registry/list"
	CommandAreaRegistryList   = "config/area_registry/list"
	CommandFloorRegistryList  = "config/floor_registry/list"
	CommandLabelRegistryList  = "config/label_registry/list"

	// Config entries. config_entries/get_single is deliberately absent: it
	// returns the same data as the list form but is the one registry command
	// HA gates on admin, and P0-04 decided the detail path reads the open
	// list endpoint and selects in-process.
	CommandConfigEntriesGet = "config_entries/get"

	// Repairs/issues. Unlike the automation surface, confirmed reachable by
	// both an admin and a non-admin principal
	// (docs/research/2026-09-05-ha-repairs-api.md, F-22).
	CommandRepairsListIssues = "repairs/list_issues"

	// Automations and traces. Every one of these is admin-gated by HA
	// (P0-05); a non-admin principal gets `unauthorized`, which the layers
	// above must surface as unsupported rather than as an empty answer.
	CommandAutomationConfig = "automation/config"
	CommandTraceList        = "trace/list"
	// trace/get returns one run's full trace, whose changed_variables and
	// embedded state objects carry whole entity states (F-12). It is listed
	// only because trace_steps.go drops all of that before mapping (P9-03).
	CommandTraceGet = "trace/get"

	// History and logbook. The recorder statistics commands are deliberately
	// absent: no production call site sends them in v1 (F-17 wont-fix, F-36
	// deferred), and an allow-list entry nobody calls is surface for nothing.
	// A future statistics reader re-adds its command in the same change.
	CommandLogbookGetEvents    = "logbook/get_events"
	CommandHistoryDuringPeriod = "history/history_during_period"
)

// Lovelace's three read commands are declared in lovelace_commands.go beside
// the one that carries an argument (P10-04).

// allowedCommands is an exact-match set — never a prefix or pattern rule. A
// pattern that admits config/entity_registry/list also admits
// config/entity_registry/update, which is precisely how the read-only
// guarantee would be lost without anyone editing a security file (phase 01
// Design Notes, ADR-008).
var allowedCommands = map[string]struct{}{
	CommandGetConfig:           {},
	CommandGetStates:           {},
	CommandEntityRegistryList:  {},
	CommandDeviceRegistryList:  {},
	CommandAreaRegistryList:    {},
	CommandFloorRegistryList:   {},
	CommandLabelRegistryList:   {},
	CommandConfigEntriesGet:    {},
	CommandRepairsListIssues:   {},
	CommandAutomationConfig:    {},
	CommandTraceList:           {},
	CommandTraceGet:            {},
	CommandLogbookGetEvents:    {},
	CommandHistoryDuringPeriod: {},

	// Dashboards (P10-04, phase 10 Design Notes). Reads only; the
	// lovelace/*/save, create, update and delete family is absent.
	CommandLovelaceDashboardsList: {},
	CommandLovelaceConfig:         {},
	CommandLovelaceResources:      {},
}

// deniedCommands is a small, explicit deny set of known privileged escape
// hatches, consulted before the allow-list (F-13). An allow-list alone
// already refuses everything here — this table exists so the refusal is
// documented in the code that enforces it, not left to depend on nobody
// having typed a name into allowedCommands.
var deniedCommands = map[string]struct{}{
	// supervisor/api accepts a free-form endpoint and method and runs as
	// Core's Supervisor user, which Core 2026.8.3 puts in GROUP_ID_ADMIN: a
	// single command that is both a universal escape hatch and a write path,
	// the two shapes CLAUDE.md rules 1 and 2 forbid outright (F-13).
	"supervisor/api": {},
}

// checkCommand decides whether name may be sent at all. It fails closed: an
// unlisted command is refused, never passed through because it "looks
// harmless". The deny set is consulted first and does not depend on the
// allow-list's contents, so a name refused here stays refused even if it is
// (or later becomes) allow-listed by mistake — the guard test
// TestGateway_DenySet_NotInAllowList exists precisely to catch that mistake
// before it ships. The reason names the table that refused it, so an audit
// record can distinguish "denied by name" from "not allow-listed" (P1-07).
//
// There is deliberately no parameter, flag or profile that widens either set
// at runtime — read-only-ness is a property of what is linked in, not of
// configuration (CLAUDE.md rule 1).
func checkCommand(name string) error {
	if _, ok := deniedCommands[name]; ok {
		return fmt.Errorf("%w: websocket command %q is denied by name", ErrPolicyDenied, name)
	}
	if _, ok := allowedCommands[name]; !ok {
		return fmt.Errorf("%w: websocket command %q is not allow-listed", ErrPolicyDenied, name)
	}
	return nil
}

// The Supervisor REST endpoints this binary is permitted to request, as exact
// paths — never a prefix or pattern rule, for the same reason as the command
// allow-list. Each is commented with the evidence that established it.
//
// Since D-10-2 the App runs at hassio_role: manager, and Supervisor's role
// check ignores the HTTP method: for this token Supervisor itself would allow
// App install/uninstall, host reboot and Core restart. The role therefore
// bounds nothing useful, and this table plus the GET-only method check are the
// whole read-only lock towards Supervisor (ADR-014). Notably absent, though
// manager grants them: every write family, /backups* (a whole backup), /addons
// and /addons/<slug>/info (other Apps' configured options), /services* (the
// HA integration's broker login, D-10-8), /auth*, /discovery*, the log
// follow/boots/latest/identifiers variants, and /core/api/* — Core is reached
// only through its own gateway (phase 10 Design Notes, P10-01).
const (
	SupervisorRouteInfo           = "/info"              // api_bypass — granted at hassio_api: false too
	SupervisorRouteSupervisorInfo = "/supervisor/info"   // default role — embeds the App inventory (addons[])
	SupervisorRouteOSInfo         = "/os/info"           // default role
	SupervisorRouteHostInfo       = "/host/info"         // default role
	SupervisorRouteResolutionInfo = "/resolution/info"   // default role
	SupervisorRouteAddonSelfStats = "/addons/self/stats" // api_bypass — this App's own container only

	// Logs (P10-06, D-10-2). All four shapes observed answering 200 text/plain
	// on the Pi by P10-02, through Core's /api/hassio proxy
	// (docs/research/2026-12-03-extended-read-sources.md). Only the bare routes:
	// their default answer is already a bounded tail (the last 100 lines).
	SupervisorRouteCoreLogs       = "/core/logs"       // homeassistant role, which manager includes
	SupervisorRouteSupervisorLogs = "/supervisor/logs" // manager
	SupervisorRouteHostLogs       = "/host/logs"       // manager
)

// allowedSupervisorRoutes is an exact-match set of concrete paths. None of
// these carries a path parameter — every one names a fixed Supervisor
// resource — so a parameter can never widen the surface. The single
// parameterized shape, an App's log, is matched by isAppLogsRoute instead.
var allowedSupervisorRoutes = map[string]struct{}{
	SupervisorRouteInfo:           {},
	SupervisorRouteSupervisorInfo: {},
	SupervisorRouteOSInfo:         {},
	SupervisorRouteHostInfo:       {},
	SupervisorRouteResolutionInfo: {},
	SupervisorRouteAddonSelfStats: {},
	SupervisorRouteCoreLogs:       {},
	SupervisorRouteSupervisorLogs: {},
	SupervisorRouteHostLogs:       {},
}

// The one parameterized Supervisor route: /addons/{slug}/logs, manager role
// (P10-06). Exactly three segments, enforced by the slug grammar rather than
// by splitting, because the grammar excludes "/".
const (
	appLogsRoutePrefix = "/addons/"
	appLogsRouteSuffix = "/logs"
)

// appSlugPattern is the App slug grammar from the phase 10 Design Notes
// (P10-01). It excludes "/", ".", "%", "?", "#", "\", whitespace, NUL and
// uppercase by construction, so a slug can neither escape the path nor smuggle
// a query or an encoded separator. RE2's "$" without (?m) anchors at the end
// of the text only, so a trailing newline does not slip past it.
var appSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// isAppLogsRoute reports whether route is exactly /addons/{slug}/logs with a
// slug that passes the grammar. Whether that App is installed is the tool's
// question (D-10-4), not the gateway's: the gateway decides only what shape
// may leave the process.
func isAppLogsRoute(route string) bool {
	rest, ok := strings.CutPrefix(route, appLogsRoutePrefix)
	if !ok {
		return false
	}
	slug, ok := strings.CutSuffix(rest, appLogsRouteSuffix)
	if !ok {
		return false
	}
	return appSlugPattern.MatchString(slug)
}

// checkSupervisorRoute decides whether a Supervisor REST request may be
// issued at all. Method is checked before the route: this binary has no write
// path (CLAUDE.md rule 1), so a non-GET method is refused whatever it is aimed
// at. Both checks fail closed, before any bytes leave the process.
func checkSupervisorRoute(method, route string) error {
	if method != http.MethodGet {
		return fmt.Errorf("%w: Supervisor method %q is not permitted; this binary issues GET only", ErrPolicyDenied, method)
	}
	if _, ok := allowedSupervisorRoutes[route]; ok {
		return nil
	}
	if isAppLogsRoute(route) {
		return nil
	}
	return fmt.Errorf("%w: Supervisor route %q is not allow-listed", ErrPolicyDenied, route)
}
