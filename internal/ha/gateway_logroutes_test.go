package ha

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// P10-06: at hassio_role: manager Supervisor's own role check no longer bounds
// writes (D-10-2), so the gateway's GET allow-list is the only lock towards
// Supervisor. These tests walk the phase 10 Design Notes table path by path.
// The App slugs are placeholders, never a real installation's (CLAUDE.md,
// secret scanning).

// testAppSlug is a slug that satisfies the grammar; it names no real App.
const testAppSlug = "example_app"

// assertRefusedBeforeTransmission proves a route is refused by the gateway
// check, for GET and for a write method, and that the client's only request
// path sends no byte for it.
func assertRefusedBeforeTransmission(t *testing.T, route string) {
	t.Helper()
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if err := checkSupervisorRoute(method, route); !errors.Is(err, ErrPolicyDenied) {
			t.Fatalf("checkSupervisorRoute(%s, %q): got %v, want ErrPolicyDenied", method, route, err)
		}
	}
	srv, requests := countingServer(t, nil)
	c := NewSupervisorClient(srv.URL, testToken, srv.Client(), nil)
	if _, err := c.get(testCtx(t), route); !errors.Is(err, ErrPolicyDenied) {
		t.Fatalf("get(%q): got %v, want ErrPolicyDenied", route, err)
	}
	if n := requests.Load(); n != 0 {
		t.Fatalf("refused route %q still reached the server: %d requests", route, n)
	}
}

func runRefusedTable(t *testing.T, routes []string) {
	t.Helper()
	for _, route := range routes {
		t.Run(route, func(t *testing.T) { assertRefusedBeforeTransmission(t, route) })
	}
}

// logRoutes are the four GET shapes P10-06 adds, the App one instantiated
// with a grammar-valid placeholder slug.
var logRoutes = []string{
	SupervisorRouteCoreLogs,
	SupervisorRouteSupervisorLogs,
	SupervisorRouteHostLogs,
	"/addons/" + testAppSlug + "/logs",
}

func TestGateway_LogRoutes_GetAllowed(t *testing.T) {
	for _, route := range logRoutes {
		if err := checkSupervisorRoute(http.MethodGet, route); err != nil {
			t.Errorf("checkSupervisorRoute(GET, %q): got %v, want allowed", route, err)
		}
	}
}

// TestGateway_ManagerWriteFamilies_RefusedBeforeTransmission is DoD #1: every
// write-capable family the manager regex grants, Supervisor ignoring the method.
func TestGateway_ManagerWriteFamilies_RefusedBeforeTransmission(t *testing.T) {
	var routes []string
	for _, verb := range []string{"install", "uninstall", "update", "start", "stop", "restart", "rebuild", "options", "stdin"} {
		routes = append(routes, "/addons/"+testAppSlug+"/"+verb, "/addons/self/"+verb)
	}
	routes = append(routes,
		"/store", "/store/reload", "/store/addons", "/store/addons/"+testAppSlug+"/install", "/store/repositories",
		"/host/reboot", "/host/shutdown", "/host/options",
		"/core/restart", "/core/stop", "/core/update", "/core/rebuild",
		"/supervisor/update", "/supervisor/restart", "/supervisor/options",
		"/os/update", "/os/config/sync", "/os/boot-slot", "/os/datadisk/move",
		"/network/reload", "/network/interface/default/update",
		"/backups", "/backups/new/full", "/backups/new/partial", "/backups/abc123/restore/full", "/backups/abc123",
		"/docker/registries", "/docker/options",
		"/mounts", "/mounts/backup_share", "/mounts/options",
		"/security/options", "/security/integrity",
	)
	runRefusedTable(t, routes)
}

// TestGateway_LogRoutes_NonGet_Denied is DoD #2.
func TestGateway_LogRoutes_NonGet_Denied(t *testing.T) {
	methods := []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions}
	for _, route := range logRoutes {
		for _, method := range methods {
			t.Run(method+" "+route, func(t *testing.T) {
				err := checkSupervisorRoute(method, route)
				if !errors.Is(err, ErrPolicyDenied) {
					t.Fatalf("checkSupervisorRoute(%s, %q): got %v, want ErrPolicyDenied", method, route, err)
				}
				if !strings.Contains(err.Error(), "method") {
					t.Fatalf("denial reason %q does not name the method check", err)
				}
			})
		}
	}
}

// TestGateway_DenySet_EqualsGolden is DoD #3: the named deny set is exactly
// this list. Growing or shrinking it is a review decision, not an edit.
func TestGateway_DenySet_EqualsGolden(t *testing.T) {
	golden := []string{"supervisor/api"}
	var got []string
	for name := range deniedCommands {
		got = append(got, name)
	}
	slices.Sort(got)
	if !slices.Equal(got, golden) {
		t.Fatalf("deniedCommands = %v, want exactly %v", got, golden)
	}
}

// TestGateway_ServicesRoutes_Refused is DoD #4: /services/mqtt hands out the
// HA integration's own broker login, one that can publish (D-10-8).
func TestGateway_ServicesRoutes_Refused(t *testing.T) {
	runRefusedTable(t, []string{"/services", "/services/mqtt", "/services/mysql"})
}

// TestGateway_AppLogsSlug_OutsideGrammar_Refused is DoD #5 plus the rest of the
// slug grammar: exactly three segments, ^[a-z0-9][a-z0-9_-]{0,63}$.
func TestGateway_AppLogsSlug_OutsideGrammar_Refused(t *testing.T) {
	slugs := []string{
		"a/b",                     // a fourth segment
		"..",                      // parent escape
		"../host",                 // parent escape, then a segment
		"%2f",                     // encoded slash
		"a%2fb",                   // encoded slash inside
		"..%2f..%2fbackups",       // encoded traversal
		"Example_App",             // uppercase
		"",                        // empty: /addons//logs
		strings.Repeat("a", 65),   // over 64 bytes
		"-example",                // must start alphanumeric
		"_example",                // must start alphanumeric
		"example.app",             // dot
		"example app",             // whitespace
		"example\x00",             // NUL
		"example\n",               // trailing newline must not slip past the anchor
		"example?x=1",             // query inside the slug segment
		"example#f",               // fragment inside the slug segment
		"example\\app",            // backslash
		"exämple",                 // non-ASCII
		"self/../" + testAppSlug,  // traversal through a valid slug
		testAppSlug + "/logs/../", // traversal after the shape
	}
	var routes []string
	for _, s := range slugs {
		routes = append(routes, "/addons/"+s+"/logs")
	}
	routes = append(routes,
		"/addons/"+testAppSlug+"/logs?lines=10", // no route carries a query
		"/addons/"+testAppSlug+"/logs#top",      // nor a fragment
		"/addons/"+testAppSlug+"/logs/",         // trailing slash is another path
		"/addons/"+testAppSlug+"/log",
		"/addons/logs",
		"addons/"+testAppSlug+"/logs", // not absolute
	)
	runRefusedTable(t, routes)
}

func TestGateway_AppLogsSlug_GrammarBoundary_Allowed(t *testing.T) {
	for _, slug := range []string{"a", "0", "self", "a_b-c9", strings.Repeat("a", 64)} {
		route := "/addons/" + slug + "/logs"
		if err := checkSupervisorRoute(http.MethodGet, route); err != nil {
			t.Errorf("checkSupervisorRoute(GET, %q): got %v, want allowed", route, err)
		}
	}
}

// TestGateway_LogVariants_Refused is DoD #6: unbounded streams and unreviewed
// variants of the four log routes.
func TestGateway_LogVariants_Refused(t *testing.T) {
	var routes []string
	for _, base := range logRoutes {
		routes = append(routes,
			base+"/follow",
			base+"/latest",
			base+"/boots",
			base+"/boots/0",
			base+"/boots/-1",
			base+"/boots/1/follow",
		)
	}
	routes = append(routes,
		"/host/logs/identifiers",
		"/host/logs/identifiers/kernel",
		"/host/logs/identifiers/kernel/follow",
		"/host/logs/boots/0/identifiers/kernel",
	)
	runRefusedTable(t, routes)
}

// TestGateway_SecretBearingGets_Refused is DoD #7: GET-capable reads that carry
// secrets, and Core reached through the Supervisor client instead of its own
// gateway.
func TestGateway_SecretBearingGets_Refused(t *testing.T) {
	runRefusedTable(t, []string{
		"/backups/abc123/download",
		"/backups/info",
		"/backups/abc123/info",
		"/addons",
		"/addons/" + testAppSlug + "/info",
		"/addons/self/info",
		"/addons/self/options/config",
		"/addons/" + testAppSlug + "/options/config",
		"/addons/" + testAppSlug + "/stats",
		"/auth",
		"/auth/list",
		"/auth/cache",
		"/discovery",
		"/discovery/abc123",
		"/core/api",
		"/core/api/",
		"/core/api/states",
		"/core/api/config",
		"/core/api/services/light/turn_on",
		"/core/websocket",
		"/homeassistant/api/states",
	})
}
