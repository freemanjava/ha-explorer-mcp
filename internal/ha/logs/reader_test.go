package logs

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
)

const testToken = "s3cr3t-supervisor-token-do-not-log-me"

func newReader(t *testing.T, h http.HandlerFunc) (*Reader, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	c := ha.NewSupervisorClient(srv.URL, testToken, srv.Client(), nil)
	return NewReader(c.OpenLog), &hits
}

func ctxWith(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

func TestReader_EndlessBody_CappedAndTruncated(t *testing.T) {
	for name, line := range map[string]string{
		"many short lines": "x\n",
		"one endless line": strings.Repeat("y", 1024),
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := newReader(t, func(w http.ResponseWriter, req *http.Request) {
				for req.Context().Err() == nil {
					if _, err := w.Write([]byte(line)); err != nil {
						return
					}
				}
			})
			res, err := r.Read(ctxWith(t, 5*time.Second), ha.LogSourceCore, "", 50)
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if !res.Truncated {
				t.Error("endless body not reported truncated")
			}
			if len(res.Lines) > 50 {
				t.Errorf("got %d lines, cap is 50", len(res.Lines))
			}
			total := 0
			for _, l := range res.Lines {
				total += len(l) + 1
			}
			if total > MaxBytes+1 {
				t.Errorf("returned %d bytes, cap is %d", total, MaxBytes)
			}
		})
	}
}

func TestReader_ShortLog_CompleteNotTruncated(t *testing.T) {
	r, _ := newReader(t, func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("one\r\ntwo\nthree\n"))
	})
	res, err := r.Read(ctxWith(t, 5*time.Second), ha.LogSourceHost, "", 0)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if res.Truncated || strings.Join(res.Lines, "|") != "one|two|three" {
		t.Fatalf("got %+v", res)
	}
}

func TestReader_Request_RangeBoundedAndTokenOnlyInHeader(t *testing.T) {
	var gotRange, gotPath, gotAuth string
	r, _ := newReader(t, func(w http.ResponseWriter, req *http.Request) {
		gotRange, gotPath, gotAuth = req.Header.Get("Range"), req.URL.RequestURI(), req.Header.Get("Authorization")
		_, _ = w.Write([]byte("ok\n"))
	})
	if _, err := r.Read(ctxWith(t, 5*time.Second), ha.LogSourceApp, "example_app", 50); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if gotRange != "entries=:-50:50" || gotPath != "/addons/example_app/logs" || gotAuth != "Bearer "+testToken {
		t.Fatalf("range=%q path=%q auth set=%v", gotRange, gotPath, gotAuth != "")
	}
}

func TestReader_LinesAboveMax_ClampedBeforeTransmission(t *testing.T) {
	var gotRange string
	r, _ := newReader(t, func(w http.ResponseWriter, req *http.Request) {
		gotRange = req.Header.Get("Range")
	})
	if _, err := r.Read(ctxWith(t, 5*time.Second), ha.LogSourceCore, "", 1_000_000); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if gotRange != "entries=:-500:500" {
		t.Fatalf("Range = %q, want clamped to MaxLines", gotRange)
	}
}

func TestReader_SupervisorAbsent_UpstreamUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url, client := srv.URL, srv.Client()
	srv.Close()
	r := NewReader(ha.NewSupervisorClient(url, testToken, client, nil).OpenLog)
	_, err := r.Read(ctxWith(t, 5*time.Second), ha.LogSourceCore, "", 10)
	if !errors.Is(err, ha.ErrUpstreamUnavailable) {
		t.Fatalf("got %v, want ErrUpstreamUnavailable", err)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Fatal("error carries the token")
	}
}

func TestReader_DeadlineMidStream_ErrDeadline(t *testing.T) {
	r, _ := newReader(t, func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("partial\n"))
		w.(http.Flusher).Flush()
		<-req.Context().Done()
	})
	_, err := r.Read(ctxWith(t, 150*time.Millisecond), ha.LogSourceCore, "", 10)
	if !errors.Is(err, ha.ErrDeadline) {
		t.Fatalf("got %v, want ErrDeadline", err)
	}
}

func TestReader_ConnectionDroppedMidStream_NotAComplete(t *testing.T) {
	r, _ := newReader(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Length", "100000")
		_, _ = w.Write([]byte("only the start\n"))
	})
	res, err := r.Read(ctxWith(t, 5*time.Second), ha.LogSourceCore, "", 10)
	if !errors.Is(err, ha.ErrUpstreamUnavailable) {
		t.Fatalf("got %+v, %v; want ErrUpstreamUnavailable", res, err)
	}
	if len(res.Lines) != 0 {
		t.Fatal("a dropped read returned text as if complete")
	}
}

func TestReader_StatusMapping(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusForbidden:           ha.ErrPolicyDenied,
		http.StatusUnauthorized:        ha.ErrAuthFailed,
		http.StatusNotFound:            ha.ErrNotFound,
		http.StatusInternalServerError: ha.ErrUnsupported,
	} {
		r, _ := newReader(t, func(w http.ResponseWriter, req *http.Request) { w.WriteHeader(status) })
		_, err := r.Read(ctxWith(t, 5*time.Second), ha.LogSourceSupervisor, "", 10)
		if !errors.Is(err, want) {
			t.Errorf("status %d: got %v, want %v", status, err, want)
		}
	}
}

func TestReader_RefusedSlug_NeverTransmitted(t *testing.T) {
	r, hits := newReader(t, func(w http.ResponseWriter, req *http.Request) {})
	for _, app := range []string{"", "../core", "A", "a/b", "a%2fb", strings.Repeat("a", 65)} {
		if _, err := r.Read(ctxWith(t, 5*time.Second), ha.LogSourceApp, app, 10); !errors.Is(err, ha.ErrPolicyDenied) {
			t.Errorf("slug %q: got %v, want ErrPolicyDenied", app, err)
		}
	}
	if _, err := r.Read(ctxWith(t, 5*time.Second), ha.LogSource("shell"), "", 10); !errors.Is(err, ha.ErrPolicyDenied) {
		t.Errorf("unknown source: got %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("%d requests reached the server", n)
	}
}
