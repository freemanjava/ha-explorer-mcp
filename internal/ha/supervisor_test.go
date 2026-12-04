package ha

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/freemanjava/ha-explorer-mcp/internal/model"
)

// TestSupervisorRoutes_AreGetShapedExactMatch guards the allow-list itself:
// every entry is a concrete path (no template placeholder), so there is no
// parameter that could widen it at request time.
func TestSupervisorRoutes_AreGetShapedExactMatch(t *testing.T) {
	for route := range allowedSupervisorRoutes {
		if !strings.HasPrefix(route, "/") {
			t.Errorf("route %q must be an absolute path", route)
		}
		if strings.Contains(route, "{") {
			t.Errorf("route %q carries a template placeholder; Supervisor routes must be exact-match concrete paths", route)
		}
	}
}

// TestSupervisorRoute_OutsideAllowList_Denied covers the phase 01 DoD's named
// examples: /core/stats, /addons and anything under /host/ beyond /host/info
// and /host/logs (the one log route P10-06 adds; its variants stay refused,
// see gateway_logroutes_test.go).
func TestSupervisorRoute_OutsideAllowList_Denied(t *testing.T) {
	outside := []string{
		"/core/stats",
		"/core/info",
		"/addons",
		"/addons/self/stats/extra",
		"/host/logs/follow",
		"/supervisor/stats",
		"/supervisor/restart",
		"/store",
		"/available_updates",
		// Dropped by P8-14 (F-49): no caller, so no entry.
		"/network/info",
		"/hardware/info",
		"/jobs/info",
		"/addons/self/info",
		"/supervisor/ping",
	}
	for _, route := range outside {
		t.Run(route, func(t *testing.T) {
			if err := checkSupervisorRoute(http.MethodGet, route); !errors.Is(err, ErrPolicyDenied) {
				t.Fatalf("checkSupervisorRoute(GET, %q): got %v, want ErrPolicyDenied", route, err)
			}
		})
	}
}

// TestSupervisorRoute_OutsideAllowList_NoBytesReachServer proves the denial
// happens before any request is issued, not merely that checkSupervisorRoute
// alone returns a denial.
func TestSupervisorRoute_OutsideAllowList_NoBytesReachServer(t *testing.T) {
	srv, requests := countingServer(t, nil)
	c := NewSupervisorClient(srv.URL, testToken, srv.Client(), nil)

	_, err := c.get(testCtx(t), "/addons")
	if !errors.Is(err, ErrPolicyDenied) {
		t.Fatalf("get(/addons): got %v, want ErrPolicyDenied", err)
	}
	if n := requests.Load(); n != 0 {
		t.Fatalf("denied Supervisor route still reached the server: %d requests", n)
	}
}

// TestSupervisorRoute_NonGetMethod_Denied — the method check happens before
// the table lookup, before the route table is consulted.
func TestSupervisorRoute_NonGetMethod_Denied(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			err := checkSupervisorRoute(method, SupervisorRouteInfo)
			if !errors.Is(err, ErrPolicyDenied) {
				t.Fatalf("checkSupervisorRoute(%s, %s): got %v, want ErrPolicyDenied", method, SupervisorRouteInfo, err)
			}
			if !strings.Contains(err.Error(), "method") {
				t.Fatalf("denial reason %q does not name the method check", err)
			}
		})
	}
}

// TestNoNonGetSupervisorRequestPathExists: read-only-ness must hold because no code
// path here can build a mutating request, not only because the gateway check
// catches it (CLAUDE.md rule 1).
func TestNoNonGetSupervisorRequestPathExists(t *testing.T) {
	b, err := os.ReadFile("supervisor.go")
	if err != nil {
		t.Fatalf("reading supervisor.go: %v", err)
	}
	src := string(b)
	for _, method := range []string{"MethodPost", "MethodPut", "MethodPatch", "MethodDelete", "MethodHead", "MethodOptions"} {
		if strings.Contains(src, "http."+method) {
			t.Fatalf("supervisor.go references http.%s: the Supervisor client must be able to issue GET only", method)
		}
	}
}

// TestSupervisorClient_Unreachable_ReturnsUnsupported — Supervisor being
// absent while Core is up must degrade, not fail the same way as a Core
// outage (CLAUDE.md, Reliability; phase 01 DoD).
func TestSupervisorClient_Unreachable_ReturnsUnsupported(t *testing.T) {
	c := NewSupervisorClient("http://127.0.0.1:1", testToken, http.DefaultClient, nil)

	_, err := c.CoreInfo(testCtx(t))
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("CoreCoreInfo: got %v, want ErrUnsupported", err)
	}
}

func TestSupervisorClient_CoreInfo_ValidToken_MapsBody(t *testing.T) {
	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != SupervisorRouteInfo {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			t.Errorf("server saw method %s, want GET", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"ok","data":{"homeassistant":"2026.8.1","supervisor":"2026.08.0","hostname":"homeassistant"}}`))
	})

	c := NewSupervisorClient(srv.URL, testToken, srv.Client(), nil)
	info, err := c.CoreInfo(testCtx(t))
	if err != nil {
		t.Fatalf("CoreInfo: unexpected error: %v", err)
	}
	if info.SupervisorVersion != "2026.08.0" {
		t.Fatalf("CoreInfo = %+v, want it to carry the supervisor version", info)
	}
}

// TestSupervisorClient_TokenNeverReturned is the phase 01 DoD line verbatim
// (CLAUDE.md rule 4): SUPERVISOR_TOKEN appears in no response, no error
// string and no log line, across every failure mode this client produces.
func TestSupervisorClient_TokenNeverReturned(t *testing.T) {
	var logBuf strings.Builder
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	c := NewSupervisorClient(srv.URL, testToken, srv.Client(), logger)
	ctx := testCtx(t)

	_, statusErr := c.CoreInfo(ctx)
	_, denyErr := c.get(ctx, "/addons")
	_, unreachErr := NewSupervisorClient("http://127.0.0.1:1", testToken, http.DefaultClient, logger).CoreInfo(ctx)
	_, mutatedErr := NewSupervisorClient(srv.URL, testToken, srv.Client(), logger).SupervisorInfo(ctx)
	info, respErr := c.CoreInfo(ctx)

	for name, err := range map[string]error{
		"status":  statusErr,
		"deny":    denyErr,
		"unreach": unreachErr,
		"mutated": mutatedErr,
		"resp":    respErr,
	} {
		if err == nil {
			t.Fatalf("%s: expected an error to inspect", name)
		}
		if strings.Contains(err.Error(), testToken) {
			t.Fatalf("%s: error string carries the token: %q", name, err)
		}
	}
	if strings.Contains(fmt.Sprintf("%+v", info), testToken) {
		t.Fatalf("response carries the token: %+v", info)
	}
	if strings.Contains(logBuf.String(), testToken) {
		t.Fatalf("log output carries the token: %q", logBuf.String())
	}
}

func TestSupervisorInfo_ValidShape_Maps(t *testing.T) {
	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"ok","data":{
			"version": "2026.08.0",
			"version_latest": "2026.09.0",
			"channel": "stable",
			"supported": true,
			"healthy": true,
			"addons": [
				{"slug": "core_ssh", "name": "Terminal & SSH", "version": "9.14.0", "version_latest": "9.14.0", "update_available": false, "state": "started", "repository": "core"}
			]
		}}`))
	})
	c := NewSupervisorClient(srv.URL, testToken, srv.Client(), nil)

	info, err := c.SupervisorInfo(testCtx(t))
	if err != nil {
		t.Fatalf("SupervisorInfo: unexpected error: %v", err)
	}
	if info.Version != "2026.08.0" || info.Channel != "stable" || !info.Supported || !info.Healthy {
		t.Fatalf("SupervisorInfo mapped %+v unexpectedly", info)
	}
	if len(info.Apps) != 1 || info.Apps[0].Slug != "core_ssh" || info.Apps[0].State != "started" {
		t.Fatalf("SupervisorInfo.Apps mapped %+v unexpectedly", info.Apps)
	}
}

// TestSupervisorInfo_MutatedShape_FailsLoudly is the phase 01 DoD line
// verbatim: a mutated /supervisor/info shape must fail with a reported error,
// never map silently into a zeroed or garbage value.
func TestSupervisorInfo_MutatedShape_FailsLoudly(t *testing.T) {
	cases := map[string]string{
		"supported is a string, not a bool":    `{"result":"ok","data":{"version":"2026.08.0","addons":[],"supported":"yes"}}`,
		"addons element version is a number":   `{"result":"ok","data":{"version":"2026.08.0","addons":[{"slug":"core_ssh","version":9}]}}`,
		"top-level is an array, not an object": `{"result":"ok","data":[1,2,3]}`,
	}
	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(payload))
			})
			c := NewSupervisorClient(srv.URL, testToken, srv.Client(), nil)

			info, err := c.SupervisorInfo(testCtx(t))
			if err == nil {
				t.Fatalf("SupervisorCoreInfo: got nil error and %+v, want a mapping failure", info)
			}
			if !errors.Is(err, ErrUnexpectedMessage) {
				t.Fatalf("SupervisorCoreInfo: got %v, want ErrUnexpectedMessage", err)
			}
		})
	}
}

// countingServer returns a test server that records how many requests reached
// it, so a denial can be asserted on the wire rather than on the return value
// alone (phase 01 DoD).
func countingServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var got atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Add(1)
		if h != nil {
			h(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"ok","data":{}}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func testCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// TestSupervisorClient_OversizedResponse_TruncatedWithExplicitError — the body
// offered here is unbounded: a client that buffered the whole response would
// never return.
func TestSupervisorClient_OversizedResponse_TruncatedWithExplicitError(t *testing.T) {
	prev := maxSupervisorResponseBytes
	maxSupervisorResponseBytes = 4096
	t.Cleanup(func() { maxSupervisorResponseBytes = prev })

	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		chunk := strings.Repeat("a", 1024)
		for {
			select {
			case <-r.Context().Done():
				return
			default:
			}
			if _, err := w.Write([]byte(chunk)); err != nil {
				return
			}
		}
	})
	c := NewSupervisorClient(srv.URL, testToken, srv.Client(), nil)

	info, err := c.CoreInfo(testCtx(t))
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("CoreCoreInfo: got %v, want ErrResponseTooLarge", err)
	}
	if info != (model.CoreInfo{}) {
		t.Fatalf("CoreInfo: returned %+v alongside a size error, want zero", info)
	}
}

// A caller that supplies no deadline still gets one — no unbounded upstream
// wait exists (CLAUDE.md, Error Handling).
func TestSupervisorClient_NoCallerDeadline_AppliesBackstop(t *testing.T) {
	prev := defaultSupervisorTimeout
	defaultSupervisorTimeout = 50 * time.Millisecond
	t.Cleanup(func() { defaultSupervisorTimeout = prev })

	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	c := NewSupervisorClient(srv.URL, testToken, srv.Client(), nil)

	done := make(chan error, 1)
	go func() {
		_, err := c.CoreInfo(context.Background())
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrDeadline) {
			t.Fatalf("CoreCoreInfo: got %v, want ErrDeadline", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("CoreInfo: no deadline applied — call did not return")
	}
}

// A caller's own deadline, not just the backstop, must surface as
// ErrDeadline — distinguishable from ErrUnsupported, which means Supervisor
// itself could not be reached rather than the caller giving up first.
func TestSupervisorClient_CallerDeadlineExceeded_ReturnsErrDeadline(t *testing.T) {
	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	c := NewSupervisorClient(srv.URL, testToken, srv.Client(), nil)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := c.CoreInfo(ctx)
	if !errors.Is(err, ErrDeadline) {
		t.Fatalf("CoreCoreInfo: got %v, want ErrDeadline", err)
	}
	if errors.Is(err, ErrUnsupported) {
		t.Fatalf("CoreInfo: %v also matches ErrUnsupported, want it distinguishable from ErrDeadline", err)
	}
}
