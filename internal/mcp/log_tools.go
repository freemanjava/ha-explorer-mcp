package mcp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
	"github.com/freemanjava/ha-explorer-mcp/internal/ha/logs"
	"github.com/freemanjava/ha-explorer-mcp/internal/model"
	"github.com/freemanjava/ha-explorer-mcp/internal/policy"
	"github.com/freemanjava/ha-explorer-mcp/internal/redact"
)

// GetLogsInput is get_logs' typed input: a source from a closed set, an App
// slug that must be installed, and a bounded line count. Nothing here is a
// route, path or query (CLAUDE.md rule 2).
type GetLogsInput struct {
	Source string `json:"source" jsonschema:"which log: core, supervisor, host or app"`
	App    string `json:"app,omitempty" jsonschema:"the App's slug, e.g. core_mosquitto; required when source is app, not allowed otherwise"`
	Lines  int    `json:"lines,omitempty" jsonschema:"how many of the latest lines, default 100, max 500"`
}

// logAppPattern is Phase 10's App slug grammar (Design Notes). It is checked
// here as well as at the gateway so a bad value is refused as input.
var logAppPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// logEnvelopeBytes is the room kept for the fields around the lines
// (provenance, counters) when the byte cap is applied. A generous bound on
// what is not a log line, not a measurement.
const logEnvelopeBytes = 2048

// logSources maps the tool's source names onto the reader's closed set.
var logSources = map[string]ha.LogSource{
	"core":       ha.LogSourceCore,
	"supervisor": ha.LogSourceSupervisor,
	"host":       ha.LogSourceHost,
	"app":        ha.LogSourceApp,
}

// withLogTools returns tools with get_logs' handler bound, when opts supplies
// the log reader. The App slug is checked against Supervisor's installed set,
// so without a Supervisor reader only the three fixed sources could work; the
// row is still bound and answers app reads as unsupported.
func withLogTools(tools []Tool, opts Options) []Tool {
	out := make([]Tool, len(tools))
	copy(out, tools)
	if opts.Logs == nil {
		return out
	}
	// One scrubber per server: its mask tokens are stable for the process
	// (D-10-3), so the same address correlates across calls.
	scrubber := redact.NewTextScrubber(opts.Profile, opts.Secrets...)
	// The name set is built per request (D-10-9), never once here.
	names := newRegistryNames(inventoryOrNil(opts), opts.Profile)
	for i := range out {
		if out[i].Name == "get_logs" {
			out[i].bind = bindGetLogs(opts.Logs, opts.Supervisor, scrubber, names)
		}
	}
	return out
}

// bindGetLogs registers get_logs' typed handler. apps may be nil.
func bindGetLogs(reader logs.LogReader, apps supervisorAppReader, scrubber *redact.TextScrubber, names *registryNames) binder {
	return func(srv *sdkmcp.Server, def *sdkmcp.Tool) {
		sdkmcp.AddTool(srv, def, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in GetLogsInput) (*sdkmcp.CallToolResult, model.LogExtract, error) {
			out, err := getLogs(ctx, reader, apps, scrubber, names, in)
			return nil, out, err
		})
	}
}

// getLogs reads the tail of one log and scrubs it (D-10-3, D-10-4). An
// unreachable Supervisor answers Unsupported with a reason, never an empty
// log (rule 7); an unknown App is ErrNotFound; a refusal by policy stays an
// error. The three are different answers.
func getLogs(ctx context.Context, reader logs.LogReader, apps supervisorAppReader, scrubber *redact.TextScrubber, names *registryNames, in GetLogsInput) (model.LogExtract, error) {
	source, err := validateLogInput(in)
	if err != nil {
		return model.LogExtract{}, fmt.Errorf("get_logs: %w", err)
	}
	out := model.LogExtract{
		Source:     "home_assistant_supervisor",
		ObservedAt: time.Now().UTC(),
		Log:        in.Source,
		App:        in.App,
	}

	if source == ha.LogSourceApp {
		if apps == nil {
			return unsupportedLog(out, "the installed Apps cannot be listed in this build"), nil
		}
		if err := checkInstalled(ctx, apps, in.App); err != nil {
			if errors.Is(err, ha.ErrUpstreamUnavailable) || errors.Is(err, ha.ErrUnsupported) {
				return unsupportedLog(out, fmt.Sprintf("the installed Apps cannot be listed: %v", err)), nil
			}
			return model.LogExtract{}, fmt.Errorf("get_logs: %w", err)
		}
	}

	res, err := reader.Read(ctx, source, in.App, in.Lines)
	if err != nil {
		if errors.Is(err, ha.ErrUpstreamUnavailable) || errors.Is(err, ha.ErrUnsupported) {
			return unsupportedLog(out, fmt.Sprintf("the log cannot be read: %v", err)), nil
		}
		return model.LogExtract{}, fmt.Errorf("get_logs: %w", err)
	}

	// Built after the read and before any line is kept: a registry that cannot
	// be read fails the call with no text in the result (D-10-9).
	classifier, err := names.classifier(ctx)
	if err != nil {
		return model.LogExtract{}, fmt.Errorf("get_logs: %w", err)
	}
	out.UntrustedText, out.Scrubbed, out.Truncated = scrubLines(scrubber, classifier, res.Lines)
	out.Truncated = out.Truncated || res.Truncated
	if capLogBytes(&out, maxResponseBytes(ctx)) {
		out.Truncated = true
	}
	return out, nil
}

// validateLogInput checks the closed source set, the app-iff-source=app rule,
// the slug grammar and the line bound, before anything is read.
func validateLogInput(in GetLogsInput) (ha.LogSource, error) {
	source, ok := logSources[in.Source]
	if !ok {
		return "", fmt.Errorf("source %q is not one of core, supervisor, host, app", in.Source)
	}
	switch {
	case source == ha.LogSourceApp && in.App == "":
		return "", errors.New("app is required when source is app")
	case source != ha.LogSourceApp && in.App != "":
		return "", errors.New("app is allowed only when source is app")
	case source == ha.LogSourceApp && !logAppPattern.MatchString(in.App):
		return "", errors.New("app is not a valid App slug")
	case in.Lines < 0 || in.Lines > logs.MaxLines:
		return "", fmt.Errorf("lines must be between 0 and %d", logs.MaxLines)
	}
	return source, nil
}

// checkInstalled returns ErrNotFound unless slug is an installed App. The set
// comes from /supervisor/info, the only enumeration the role grants that the
// gateway allows, so a typo never becomes a request for another route.
func checkInstalled(ctx context.Context, apps supervisorAppReader, slug string) error {
	info, err := apps.SupervisorInfo(ctx)
	if err != nil {
		return err
	}
	for _, a := range info.Apps {
		if a.Slug == slug {
			return nil
		}
	}
	return fmt.Errorf("%w: App %q is not installed", ha.ErrNotFound, slug)
}

func unsupportedLog(out model.LogExtract, reason string) model.LogExtract {
	out.Unsupported = true
	out.UnsupportedReason = reason
	// The output schema types Scrubbed as an object, so a nil map would fail
	// validation: "nothing scrubbed" is an empty map.
	out.Scrubbed = map[string]int{}
	return out
}

// scrubLines applies the process scrubber line by line, so a line stays a line
// and the counts add up across the extract. nil input stays an empty, non-nil
// slice and the counts an empty map: "no lines" and "nothing scrubbed" are
// answers, not missing fields.
func scrubLines(s *redact.TextScrubber, names *policy.TextClassifier, lines []string) (clean []string, counts map[string]int, truncated bool) {
	clean = make([]string, 0, len(lines))
	counts = map[string]int{}
	for _, l := range lines {
		text, report := s.Scrub(l, names)
		clean = append(clean, text)
		truncated = truncated || report.Truncated
		for cat, n := range report.Counts {
			counts[cat.String()] += n
		}
	}
	return clean, counts, truncated
}

// capLogBytes keeps whole lines from the start until the byte budget is spent
// and reports whether it dropped any. The newest lines are last, so the cut
// loses the newest, which the caller can re-ask for with fewer lines.
func capLogBytes(out *model.LogExtract, max int64) bool {
	budget := max - logEnvelopeBytes
	for i, l := range out.UntrustedText {
		size := jsonBytes(l)
		if size > budget {
			out.UntrustedText = out.UntrustedText[:i]
			return true
		}
		budget -= size
	}
	return false
}

// inventoryOrNil returns Options.Inventory as the name reader, keeping a nil
// interface nil: a typed nil would pass the reader check and panic on use.
func inventoryOrNil(opts Options) nameRegistryReader {
	if opts.Inventory == nil {
		return nil
	}
	return opts.Inventory
}
