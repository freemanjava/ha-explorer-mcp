package ha

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// recordingServer answers every command it receives and records the command
// names that actually reached the wire. Denial tests assert on this, not on
// the returned error: a gateway that returns ErrPolicyDenied *after*
// transmitting has already failed (doc §11, ADR-008).
type recordingServer struct {
	mu   sync.Mutex
	seen []string
}

func (r *recordingServer) record(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, name)
}

func (r *recordingServer) transmitted() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.seen...)
}

// startGatewayFixture brings up a fake HA that echoes every command back and
// records what it saw, plus a manager talking to it.
func startGatewayFixture(t *testing.T) (*Manager, *recordingServer) {
	t.Helper()
	rec := &recordingServer{}
	srv := newFakeHAServer(t, func(ctx context.Context, conn *websocket.Conn) {
		if !serveAuthHandshake(ctx, conn, testToken) {
			return
		}
		serveCommands(ctx, conn, func(cmd commandFrame) {
			rec.record(cmd.Type)
			_ = writeResult(ctx, conn, cmd.ID, map[string]any{"echoed": cmd.Type})
		})
	})
	return startManager(t, wsURL(srv), nil), rec
}

// waitConnected forces the manager to establish its connection, so a later
// denial cannot be mistaken for "nothing was sent because nothing could be".
func waitConnected(t *testing.T, m *Manager) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := m.Call(ctx, BareCommand(CommandGetConfig)); err != nil {
		t.Fatalf("priming call: unexpected error: %v", err)
	}
}

func TestUnknownCommandDenied(t *testing.T) {
	m, rec := startGatewayFixture(t)
	waitConnected(t, m)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := m.Call(ctx, BareCommand("definitely_not_a_command"))
	if !errors.Is(err, ErrPolicyDenied) {
		t.Fatalf("Call returned %v, want ErrPolicyDenied", err)
	}
	assertNotTransmitted(t, rec, "definitely_not_a_command")
}

func TestMutatingCommandDenied(t *testing.T) {
	mutating := []string{
		"call_service",
		"fire_event",
		"config/entity_registry/update",
		"supervisor/restart",
		"supervisor/api",
		// Lovelace's write siblings (P10-04 #1): the three reads are
		// allow-listed, these never are.
		"lovelace/config/save",
		"lovelace/config/delete",
		"lovelace/resources/create",
		"lovelace/resources/update",
		"lovelace/resources/delete",
		"lovelace/dashboards/create",
		"lovelace/dashboards/update",
		"lovelace/dashboards/delete",
	}

	m, rec := startGatewayFixture(t)
	waitConnected(t, m)

	for _, name := range mutating {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			_, err := m.Call(ctx, BareCommand(name))
			if !errors.Is(err, ErrPolicyDenied) {
				t.Fatalf("Call(%q) returned %v, want ErrPolicyDenied", name, err)
			}
			assertNotTransmitted(t, rec, name)
		})
	}
}

// assertNotTransmitted fails unless the denied command left no trace on the
// wire. The echo of the priming call proves the connection was live, so an
// empty recording is a denial, not an outage.
func assertNotTransmitted(t *testing.T, rec *recordingServer, name string) {
	t.Helper()
	seen := rec.transmitted()
	if len(seen) == 0 {
		t.Fatalf("the fake server saw no commands at all; the fixture is not proving anything")
	}
	for _, got := range seen {
		if got == name {
			t.Fatalf("%q reached the socket; denial must happen before transmission", name)
		}
	}
}

// TestAllowList_NoMutationVerb is the guard on future edits: the allow-list is
// the security boundary, and a mutating command added to it would be a silent
// removal of the product's read-only guarantee (CLAUDE.md rule 1).
func TestAllowList_NoMutationVerb(t *testing.T) {
	verbs := []string{"update", "create", "delete", "remove", "set", "call"}
	for name := range allowedCommands {
		for _, verb := range verbs {
			if strings.Contains(name, verb) {
				t.Errorf("allow-list entry %q contains the mutation verb %q", name, verb)
			}
		}
	}
}

// TestAllowList_DenialReasonNamesTheTable keeps the two denial reasons
// distinguishable for the audit record P1-07 builds on.
func TestAllowList_DenialReasonNamesTheTable(t *testing.T) {
	err := checkCommand("definitely_not_a_command")
	if !errors.Is(err, ErrPolicyDenied) {
		t.Fatalf("checkCommand returned %v, want ErrPolicyDenied", err)
	}
	if !strings.Contains(err.Error(), "not allow-listed") {
		t.Fatalf("denial reason %q does not say the command is not allow-listed", err)
	}
	if !strings.Contains(err.Error(), "definitely_not_a_command") {
		t.Fatalf("denial reason %q does not name the refused command", err)
	}
}

// TestGateway_SupervisorAPICommand_Denied is P1-07's DoD: supervisor/api is
// refused by name, with no bytes reaching the fake server.
func TestGateway_SupervisorAPICommand_Denied(t *testing.T) {
	m, rec := startGatewayFixture(t)
	waitConnected(t, m)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := m.Call(ctx, BareCommand("supervisor/api"))
	if !errors.Is(err, ErrPolicyDenied) {
		t.Fatalf("Call returned %v, want ErrPolicyDenied", err)
	}
	assertNotTransmitted(t, rec, "supervisor/api")
}

// TestGateway_DenySet_IndependentOfAllowList proves the deny does not depend
// on allow-list contents: supervisor/api is refused identically whether the
// allow-list holds its usual entries or is empty (F-13).
func TestGateway_DenySet_IndependentOfAllowList(t *testing.T) {
	populated := checkCommand("supervisor/api")
	if !errors.Is(populated, ErrPolicyDenied) {
		t.Fatalf("checkCommand with a populated allow-list returned %v, want ErrPolicyDenied", populated)
	}

	original := allowedCommands
	allowedCommands = map[string]struct{}{}
	t.Cleanup(func() { allowedCommands = original })

	empty := checkCommand("supervisor/api")
	if !errors.Is(empty, ErrPolicyDenied) {
		t.Fatalf("checkCommand with an empty allow-list returned %v, want ErrPolicyDenied", empty)
	}
	if populated.Error() != empty.Error() {
		t.Fatalf("denial reason changed with the allow-list emptied: %q vs %q", populated, empty)
	}
}

// TestGateway_DenySet_NotInAllowList keeps the two tables from contradicting
// each other: nothing refused by name may also be permitted by the
// allow-list.
func TestGateway_DenySet_NotInAllowList(t *testing.T) {
	for name := range deniedCommands {
		if _, ok := allowedCommands[name]; ok {
			t.Errorf("denied command %q also appears in the allow-list", name)
		}
	}
}

// TestGateway_DenialReason_DistinguishesDenyFromAllowList lets an audit
// record say which table refused a command (P1-07).
func TestGateway_DenialReason_DistinguishesDenyFromAllowList(t *testing.T) {
	denied := checkCommand("supervisor/api")
	if !strings.Contains(denied.Error(), "denied by name") {
		t.Fatalf("denial reason %q does not say the command is denied by name", denied)
	}
	notAllowed := checkCommand("definitely_not_a_command")
	if strings.Contains(notAllowed.Error(), "denied by name") {
		t.Fatalf("denial reason %q for an unlisted command should not read as a named deny", notAllowed)
	}
}

// TestSession_Write_DeniedCommand_NeverReachesSocket is F-18's chokepoint
// property: a denied command cannot be turned into a sendable frame even
// when the caller talks to the session directly, bypassing Manager.Call
// entirely. This is what proves the guarantee survives a future second
// send site inside internal/ha.
func TestSession_Write_DeniedCommand_NeverReachesSocket(t *testing.T) {
	rec := &recordingServer{}
	srv := newFakeHAServer(t, func(ctx context.Context, conn *websocket.Conn) {
		if !serveAuthHandshake(ctx, conn, testToken) {
			return
		}
		serveCommands(ctx, conn, func(cmd commandFrame) {
			rec.record(cmd.Type)
			_ = writeResult(ctx, conn, cmd.ID, map[string]any{"echoed": cmd.Type})
		})
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL(srv), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.CloseNow() }()
	if err := authenticate(ctx, conn, testToken); err != nil {
		t.Fatalf("authenticate: %v", err)
	}

	s := newSession(conn, nil)
	cmd := BareCommand("supervisor/api")
	frame, err := encodeCommand(1, cmd)
	if err != nil {
		t.Fatalf("encodeCommand: %v", err)
	}

	if err := s.write(ctx, cmd, frame); !errors.Is(err, ErrPolicyDenied) {
		t.Fatalf("session.write returned %v, want ErrPolicyDenied", err)
	}

	// Prove the connection was live by sending a permitted command on it,
	// then assert the denied one never reached the server at any point.
	allowedFrame, err := encodeCommand(2, BareCommand(CommandGetConfig))
	if err != nil {
		t.Fatalf("encodeCommand: %v", err)
	}
	if err := s.write(ctx, BareCommand(CommandGetConfig), allowedFrame); err != nil {
		t.Fatalf("session.write of a permitted command: unexpected error: %v", err)
	}
	// Wait for the reply so the server's record() call for get_config has
	// definitely happened before the assertion below — the fixture serves
	// commands from one goroutine, in order, so a reply proves it.
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatalf("reading reply to the permitted command: %v", err)
	}
	assertNotTransmitted(t, rec, "supervisor/api")
}

func TestAllowList_PermittedCommandsAreSent(t *testing.T) {
	m, rec := startGatewayFixture(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for name := range allowedCommands {
		if _, err := m.Call(ctx, BareCommand(name)); err != nil {
			t.Fatalf("Call(%q): unexpected error: %v", name, err)
		}
	}

	if got, want := len(rec.transmitted()), len(allowedCommands); got != want {
		t.Fatalf("%d commands reached the socket, want %d", got, want)
	}
}

// TestGateway_StatisticsCommands_Denied pins F-25: the recorder statistics
// commands left the allow-list because nothing calls them, and must now be
// refused by the ordinary not-allow-listed path, before any bytes are sent.
func TestGateway_StatisticsCommands_Denied(t *testing.T) {
	m, rec := startGatewayFixture(t)
	waitConnected(t, m)

	for _, name := range []string{
		"recorder/list_statistic_ids",
		"recorder/get_statistics_metadata",
		"recorder/statistics_during_period",
	} {
		t.Run(name, func(t *testing.T) {
			if err := checkCommand(name); !errors.Is(err, ErrPolicyDenied) || !strings.Contains(err.Error(), "not allow-listed") {
				t.Fatalf("checkCommand(%q) = %v, want ErrPolicyDenied via the allow-list", name, err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := m.Call(ctx, BareCommand(name)); !errors.Is(err, ErrPolicyDenied) {
				t.Fatalf("Call(%q) returned %v, want ErrPolicyDenied", name, err)
			}
			assertNotTransmitted(t, rec, name)
		})
	}
}

// TestGateway_UncalledCommands_Denied pins D-08-3 / F-40: six commands left
// the allow-list because no reader calls them, and must now be refused by the
// ordinary not-allow-listed path, before any bytes are sent. trace/get came
// back with its caller (P9-03); TestGateway_TraceGet_OnlyThatTraceCommandAllowed
// covers it.
func TestGateway_UncalledCommands_Denied(t *testing.T) {
	m, rec := startGatewayFixture(t)
	waitConnected(t, m)

	for _, name := range []string{
		"auth/current_user",
		"config/entity_registry/list_for_display",
		"config/entity_registry/get",
		"config/category_registry/list",
		"trace/contexts",
	} {
		t.Run(name, func(t *testing.T) {
			if err := checkCommand(name); !errors.Is(err, ErrPolicyDenied) || !strings.Contains(err.Error(), "not allow-listed") {
				t.Fatalf("checkCommand(%q) = %v, want ErrPolicyDenied via the allow-list", name, err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := m.Call(ctx, BareCommand(name)); !errors.Is(err, ErrPolicyDenied) {
				t.Fatalf("Call(%q) returned %v, want ErrPolicyDenied", name, err)
			}
			assertNotTransmitted(t, rec, name)
		})
	}
}

// TestGateway_TraceGet_OnlyThatTraceCommandAllowed pins P9-03's DoD (4):
// trace/get is allowed and reaches the wire, and every other trace/* command
// is still refused before transmission — the allow-list is exact-match, so
// re-adding one trace command admits no sibling.
func TestGateway_TraceGet_OnlyThatTraceCommandAllowed(t *testing.T) {
	m, rec := startGatewayFixture(t)
	waitConnected(t, m)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := m.Call(ctx, BareCommand(CommandTraceGet)); err != nil {
		t.Fatalf("Call(%q): unexpected error: %v", CommandTraceGet, err)
	}
	if !slices.Contains(rec.transmitted(), CommandTraceGet) {
		t.Fatalf("%q did not reach the socket", CommandTraceGet)
	}

	for _, name := range []string{"trace/contexts", "trace/subscribe", "trace/get/", "trace/get_all", "trace/*"} {
		t.Run(name, func(t *testing.T) {
			if _, err := m.Call(ctx, BareCommand(name)); !errors.Is(err, ErrPolicyDenied) {
				t.Fatalf("Call(%q) returned %v, want ErrPolicyDenied", name, err)
			}
			assertNotTransmitted(t, rec, name)
		})
	}
}

// TestGateway_AllowList_EveryEntryHasACaller fails when an allow-listed
// command or route constant is referenced nowhere outside gateway.go. The
// allow-list is the security boundary; an entry with no caller widens it for
// nothing (F-25). Production files only: a test calling a constant is not a
// reason to ship it. A Supervisor route is held to a stricter bar: mentioning
// its constant in a raw reader nothing calls proves nothing (F-49), so it
// counts only through a SupervisorClient method that a production file outside
// internal/ha uses.
func TestGateway_AllowList_EveryEntryHasACaller(t *testing.T) {
	listed := allowListedConstants(t)
	if len(listed) == 0 {
		t.Fatal("found no allow-listed constants in gateway.go; the parser is not proving anything")
	}
	used := identifiersOutsideGateway(t)
	calledOutside := identifiersOutsideHA(t)
	methodsByRoute := supervisorMethodsByRoute(t)
	for _, name := range listed {
		if !strings.HasPrefix(name, "SupervisorRoute") {
			if !used[name] {
				t.Errorf("allow-listed %s is referenced by no production file outside gateway.go", name)
			}
			continue
		}
		called := anyCalled(methodsByRoute[name], calledOutside)
		if _, pending := awaitingCaller[name]; pending {
			if called {
				t.Errorf("%s now has a caller: delete it from awaitingCaller", name)
			}
			continue
		}
		if !called {
			t.Errorf("allow-listed %s is reached by no SupervisorClient method that a production file outside internal/ha calls", name)
		}
	}
}

// awaitingCaller names the allow-list entries the plan deliberately lands
// before their caller. Phase 10 splits the log routes (P10-06, the security
// change, reviewed on its own) from the reader that calls them (P10-07) and
// the tool above it (P10-08). The exemption expires itself: the test above
// fails as soon as an entry gains a caller, so it cannot outlive its reason.
var awaitingCaller = map[string]struct{}{
	"SupervisorRouteCoreLogs":       {}, // P10-07
	"SupervisorRouteSupervisorLogs": {}, // P10-07
	"SupervisorRouteHostLogs":       {}, // P10-07
}

func anyCalled(methods []string, called map[string]bool) bool {
	for _, m := range methods {
		if called[m] {
			return true
		}
	}
	return false
}

// supervisorMethodsByRoute maps each SupervisorRoute* constant to the names of
// the SupervisorClient methods in supervisor.go whose body mentions it.
func supervisorMethodsByRoute(t *testing.T) map[string][]string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "supervisor.go", nil, 0)
	if err != nil {
		t.Fatalf("parse supervisor.go: %v", err)
	}
	out := map[string][]string{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && strings.HasPrefix(id.Name, "SupervisorRoute") {
				out[id.Name] = append(out[id.Name], fn.Name.Name)
			}
			return true
		})
	}
	return out
}

// identifiersOutsideHA collects every identifier used in the non-test Go files
// of cmd/ and internal/ other than internal/ha itself — the layers that call
// into the adapters.
func identifiersOutsideHA(t *testing.T) map[string]bool {
	t.Helper()
	used := map[string]bool{}
	fset := token.NewFileSet()
	haDir := filepath.Join("..", "..", "internal", "ha")
	for _, root := range []string{filepath.Join("..", "..", "cmd"), filepath.Join("..", "..", "internal")} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if path == haDir {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					used[id.Name] = true
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	return used
}

// allowListedConstants returns the constant names used as keys of the
// allowed* maps in gateway.go.
func allowListedConstants(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "gateway.go", nil, 0)
	if err != nil {
		t.Fatalf("parse gateway.go: %v", err)
	}
	var names []string
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || len(spec.Names) != 1 || !strings.HasPrefix(spec.Names[0].Name, "allowed") {
			return true
		}
		for _, v := range spec.Values {
			lit, ok := v.(*ast.CompositeLit)
			if !ok {
				continue
			}
			for _, elt := range lit.Elts {
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					if id, ok := kv.Key.(*ast.Ident); ok {
						names = append(names, id.Name)
					}
				}
			}
		}
		return false
	})
	return names
}

// identifiersOutsideGateway collects every identifier (selector members
// included, so ha.CommandX counts) used in the non-test Go files of internal/
// other than gateway.go.
func identifiersOutsideGateway(t *testing.T) map[string]bool {
	t.Helper()
	used := map[string]bool{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(filepath.Join("..", "..", "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		base := filepath.Base(path)
		if !strings.HasSuffix(base, ".go") || strings.HasSuffix(base, "_test.go") || base == "gateway.go" {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				used[id.Name] = true
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
	return used
}

func TestGateway_LovelaceReadCommands_Allowed(t *testing.T) {
	for _, name := range []string{CommandLovelaceDashboardsList, CommandLovelaceConfig, CommandLovelaceResources} {
		if err := checkCommand(name); err != nil {
			t.Errorf("checkCommand(%q) = %v, want allowed", name, err)
		}
	}
}

func TestLovelaceConfigCommand_Marshal_OmitsDefaultPathAndPinsForceFalse(t *testing.T) {
	def, _ := json.Marshal(LovelaceConfigCommand{})
	if string(def) != `{"force":false}` {
		t.Fatalf("default = %s", def)
	}
	other, _ := json.Marshal(LovelaceConfigCommand{URLPath: "map"})
	if string(other) != `{"url_path":"map","force":false}` {
		t.Fatalf("other = %s", other)
	}
}
