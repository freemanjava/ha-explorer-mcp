// Package logs reads Supervisor logs through the gateway-guarded client, bounded
// in lines and bytes. It returns raw text: scrubbing is the tool's job (P10-08).
package logs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
)

// Caps on one read (phase 10 D-10-4). P10-02 measured the default 100-line
// answer at 6–15 KB with the longest line 186 B, so 500 lines and 64 KiB leave
// room for a deeper read while one call stays far below the 128 KiB response
// budget a tool shares with its framing.
const (
	DefaultLines = 100 // what Supervisor answers with no Range (P10-02)
	MaxLines     = 500
	MaxBytes     = 64 << 10
)

// Result is one bounded read. Truncated means more log existed than was
// returned, never that the read failed: a failed read is an error.
type Result struct {
	Lines     []string
	Truncated bool
}

// LogReader is the read surface get_logs depends on. It takes a source from a
// closed set and a bounded count — no route, no path, no query.
type LogReader interface {
	// Read returns the last lines of one log. app is read only for
	// ha.LogSourceApp. lines <= 0 means DefaultLines; above MaxLines is clamped
	// and reported Truncated only if the log really had more.
	Read(ctx context.Context, source ha.LogSource, app string, lines int) (Result, error)
}

// Opener starts a log read; *ha.SupervisorClient.OpenLog satisfies it.
type Opener func(ctx context.Context, source ha.LogSource, app string, entries int) (io.ReadCloser, error)

// Reader implements LogReader.
type Reader struct {
	open Opener
}

var _ LogReader = (*Reader)(nil)

// NewReader returns a reader that opens logs through open.
func NewReader(open Opener) *Reader {
	return &Reader{open: open}
}

// Read implements LogReader.
func (r *Reader) Read(ctx context.Context, source ha.LogSource, app string, lines int) (Result, error) {
	if lines <= 0 {
		lines = DefaultLines
	}
	lines = min(lines, MaxLines)

	body, err := r.open(ctx, source, app, lines)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = body.Close() }()

	// One byte past the cap tells "exactly full" from "more to come". The read
	// is bounded here, not trusted to the server: an endless body stops.
	data, err := io.ReadAll(io.LimitReader(body, MaxBytes+1))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			if errors.Is(ctxErr, context.DeadlineExceeded) {
				return Result{}, fmt.Errorf("%w: reading log", ha.ErrDeadline)
			}
			return Result{}, ctxErr
		}
		// A dropped connection is not a short log: report it, never the
		// partial text as if it were the whole.
		return Result{}, fmt.Errorf("%w: log stream ended early", ha.ErrUpstreamUnavailable)
	}
	return split(data, lines), nil
}

// split turns the body into at most lines whole lines.
func split(data []byte, lines int) Result {
	truncated := false
	if len(data) > MaxBytes {
		truncated = true
		data = data[:MaxBytes]
		// Drop a line cut in half rather than return a fragment.
		if i := strings.LastIndexByte(string(data), '\n'); i >= 0 {
			data = data[:i+1]
		}
	}
	text := strings.ToValidUTF8(string(data), "�")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return Result{Lines: []string{}, Truncated: truncated}
	}
	all := strings.Split(text, "\n")
	if len(all) > lines {
		all = all[:lines]
		truncated = true
	}
	for i, l := range all {
		all[i] = strings.TrimSuffix(l, "\r")
	}
	return Result{Lines: all, Truncated: truncated}
}
