package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// P10-02's probes. Phase 10 widens the read surface to Lovelace dashboards,
// Supervisor logs and raw Zigbee2MQTT topics, and every mapper rests on shapes
// nobody has observed. Like the rest of this binary, the output is field names,
// types, counts, sizes and timings only — never a log line, a dashboard value,
// a slug or an id. They run only under SPIKE_EXTENDED=1: three more sources
// are not what an unrelated probe run should pay for.

// logReadCap bounds how much of one log response the probe reads. Core's
// default answer is the figure being measured, but an unbounded read of a
// misbehaving endpoint on a Pi is not an experiment worth running; hitting the
// cap is itself reported.
const logReadCap = 8 << 20

// logRangeLines is the tail the Range probe asks for — small enough to show
// whether the bound is honoured, large enough to count lines.
const logRangeLines = 50

// supervisorLogTargets are the fixed log sources of D-10-4. The add-on source
// is appended at run time from the Supervisor's own list; its slug is never
// printed.
var supervisorLogTargets = []string{"core", "supervisor", "host"}

// timestampPrefix matches the leading date a Core or Supervisor log line
// carries; the report counts matches rather than showing any line.
var timestampPrefix = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}:\d{2}`)

type logSummary struct {
	Bytes             int
	Lines             int
	TimestampPrefixed int
	ANSILines         int
	MaxLineBytes      int
	Capped            bool
}

// summarizeLog reduces a log body to counts. It deliberately keeps no text:
// log lines are the installation's own data (threat T2) and the research
// file this feeds is committed to a public repository.
func summarizeLog(body []byte, capped bool) logSummary {
	out := logSummary{Bytes: len(body), Capped: capped}
	if len(body) == 0 {
		return out
	}
	text := strings.TrimSuffix(string(body), "\n")
	for line := range strings.SplitSeq(text, "\n") {
		out.Lines++
		out.MaxLineBytes = max(out.MaxLineBytes, len(line))
		if strings.Contains(line, "\x1b[") {
			out.ANSILines++
		}
		if timestampPrefix.MatchString(stripANSI(line)) {
			out.TimestampPrefixed++
		}
	}
	return out
}

var ansiEscape = regexp.MustCompile("\x1b\\[[0-9;]*m")

func stripANSI(s string) string { return ansiEscape.ReplaceAllString(s, "") }

func renderLogSummary(s logSummary) string {
	return fmt.Sprintf("%d bytes, %d lines, %d timestamp-prefixed, %d with ANSI colour, longest line %d bytes, read cap hit: `%t`",
		s.Bytes, s.Lines, s.TimestampPrefixed, s.ANSILines, s.MaxLineBytes, s.Capped)
}

// pickRunningAddonSlug returns a started App's slug from the Supervisor's
// add-on list, or "" if none is readable. Which App is irrelevant to the
// shape being measured, so the first started one serves.
func pickRunningAddonSlug(decoded any) string {
	root, _ := decoded.(map[string]any)
	data, _ := root["data"].(map[string]any)
	list, _ := data["addons"].([]any)
	for _, a := range list {
		m, _ := a.(map[string]any)
		if state, _ := m["state"].(string); state != "started" {
			continue
		}
		if slug, _ := m["slug"].(string); slug != "" {
			return slug
		}
	}
	return ""
}

// dashboardURLPaths lists every non-default dashboard's url_path, in list
// order: F-60 needs every one tried, not the first.
func dashboardURLPaths(decoded any) []string {
	list, _ := decoded.([]any)
	var paths []string
	for _, d := range list {
		m, _ := d.(map[string]any)
		if p, _ := m["url_path"].(string); p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}

// renderURLPathVerdict states F-60's answer without printing any config.
func renderURLPathVerdict(tried, differing int) string {
	if differing == 0 {
		return fmt.Sprintf("All %d `url_path` answers are identical to the default: `url_path` was ignored, or every one names the default dashboard.", tried)
	}
	return fmt.Sprintf("%d of %d `url_path` answers differ from the default: `url_path` selects a dashboard.", differing, tried)
}

// probeLovelace asks the three commands P10-04 would allow-list: which
// principals may call them, whether the default dashboard is storage or YAML
// mode, and how big each answer is.
func probeLovelace(ctx context.Context, out *report, conn *websocket.Conn, ids *idSeq, red *redactor) {
	out.writef("## WebSocket Lovelace commands (P10-02)\n\n")

	list, err := wsCall(ctx, conn, ids, map[string]any{"type": "lovelace/dashboards/list"})
	reportWS(out, red, "`lovelace/dashboards/list`", list, err)

	def, defErr := wsCall(ctx, conn, ids, map[string]any{"type": "lovelace/config", "force": false})
	reportLovelaceConfig(out, red, "`lovelace/config` (default dashboard)", def, defErr)

	if err == nil && list.status == "OK" {
		paths := dashboardURLPaths(list.decoded)
		if len(paths) == 0 {
			out.writef("No dashboard with a `url_path` exists; no second `lovelace/config` call was made.\n\n")
		}
		tried, differing := 0, 0
		for i, path := range paths {
			other, otherErr := wsCall(ctx, conn, ids, map[string]any{"type": "lovelace/config", "url_path": path, "force": false})
			// The url_path is the owner's own data; name each dashboard by position.
			reportLovelaceConfig(out, red, fmt.Sprintf("`lovelace/config` (`url_path` dashboard #%d)", i+1), other, otherErr)
			if otherErr != nil || other.status != "OK" || defErr != nil || def.status != "OK" {
				continue
			}
			tried++
			if !sameJSON(def.decoded, other.decoded) {
				differing++
			}
		}
		if tried > 0 {
			out.writef("%s\n\n", renderURLPathVerdict(tried, differing))
		}
	}

	reportWS2(ctx, out, conn, ids, red, "`lovelace/resources`", map[string]any{"type": "lovelace/resources"})
}

// reportLovelaceConfig prints counts, never the structure: a config's key names
// include the owner's own template names.
func reportLovelaceConfig(out *report, red *redactor, title string, res callResult, err error) {
	out.writef("### %s\n\n", title)
	if err != nil {
		out.writef("TRANSPORT FAILURE: %v\n\n", err)
		return
	}
	out.writef("Status: %s (%d bytes, %s)\n\n", red.apply(res.status), res.bytes, res.elapsed)
	if res.decoded != nil {
		out.writef("%s\n\n", renderLovelaceSummary(summarizeLovelace(res.decoded)))
	}
}

func reportWS2(ctx context.Context, out *report, conn *websocket.Conn, ids *idSeq, red *redactor, title string, payload map[string]any) {
	res, err := wsCall(ctx, conn, ids, payload)
	reportWS(out, red, title, res, err)
}

func reportWS(out *report, red *redactor, title string, res callResult, err error) {
	out.writef("### %s\n\n", title)
	if err != nil {
		out.writef("TRANSPORT FAILURE: %v\n\n", err)
		return
	}
	out.writef("Status: %s (%d bytes, %s)\n\n", red.apply(res.status), res.bytes, res.elapsed)
	if res.decoded != nil {
		out.writef("```\n%s```\n\n", red.apply(renderShape(shapeOf(res.decoded))))
	}
}

type logProbe struct {
	status      string
	contentType string
	firstByte   time.Duration
	total       time.Duration
	summary     logSummary
}

// fetchLog reads one Supervisor log route through Core's proxy with the given
// extra headers. A refusal is the result, not a probe defect.
func fetchLog(ctx context.Context, baseURL, token, path string, headers map[string]string) logProbe {
	reqCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, baseURL+path, nil)
	if err != nil {
		return logProbe{status: fmt.Sprintf("request could not be built: %v", err)}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return logProbe{status: fmt.Sprintf("TRANSPORT FAILURE: %v", err)}
	}
	defer func() { _ = resp.Body.Close() }()
	firstByte := time.Since(start).Round(time.Millisecond)

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, logReadCap+1))
	capped := len(body) > logReadCap
	if capped {
		body = body[:logReadCap]
	}
	status := fmt.Sprintf("HTTP %d", resp.StatusCode)
	if readErr != nil {
		status += fmt.Sprintf(", body unreadable: %v", readErr)
	}
	return logProbe{
		status:      status,
		contentType: resp.Header.Get("Content-Type"),
		firstByte:   firstByte,
		total:       time.Since(start).Round(time.Millisecond),
		summary:     summarizeLog(body, capped),
	}
}

// probeSupervisorLogs measures each log route three ways: with no bounding
// header, with `Range: entries=` (does it bound the read server-side?), and
// with the verbose `Accept` type.
func probeSupervisorLogs(ctx context.Context, out *report, baseURL, token string) {
	out.writef("## Supervisor logs through Core's `/api/hassio` proxy (P10-02)\n\n")

	targets := append([]string(nil), supervisorLogTargets...)
	slug := os.Getenv(addonSlugEnv)
	if slug == "" {
		addons := restCall(ctx, baseURL, token, "/api/hassio/addons")
		slug = pickRunningAddonSlug(addons.decoded)
		out.writef("`GET /api/hassio/addons` through Core's proxy: %s.\n\n", addons.status)
	}
	if slug != "" {
		targets = append(targets, "addons/"+slug)
	} else {
		out.writef("No App slug (set `%s`); the App route was not probed.\n\n", addonSlugEnv)
	}

	rangeValue := fmt.Sprintf("entries=:-%d:%d", logRangeLines, logRangeLines)
	variants := []struct {
		name    string
		headers map[string]string
	}{
		{"no header", nil},
		{"`Range: " + rangeValue + "`", map[string]string{"Range": rangeValue}},
		{"`Accept: text/x-log`", map[string]string{"Accept": "text/x-log"}},
	}

	for _, target := range targets {
		// The App route's slug is the owner's own data; name it by position.
		label := fmt.Sprintf("`/api/hassio/%s/logs`", target)
		if strings.HasPrefix(target, "addons/") {
			label = "`/api/hassio/addons/<slug>/logs`"
		}
		out.writef("### %s\n\n", label)
		out.writef("| request | status | content type | first byte | total | body |\n|---|---|---|--:|--:|---|\n")
		for _, v := range variants {
			p := fetchLog(ctx, baseURL, token, "/api/hassio/"+target+"/logs", v.headers)
			out.writef("| %s | %s | `%s` | %s | %s | %s |\n",
				v.name, p.status, p.contentType, p.firstByte, p.total, renderLogSummary(p.summary))
		}
		out.writef("\n")
	}
}

// probeMQTTInstructions prints what the owner runs by hand: the broker
// credential never reaches this binary (D-10-8), so the Zigbee2MQTT half of
// P10-02 is theirs to run and describe, shapes and counts only.
func probeMQTTInstructions(out *report) {
	out.writef("## Zigbee2MQTT retained topics (P10-02) — run by the owner\n\n")
	out.writef("This binary holds no broker credential. From the Terminal App, run, then paste the **counts and topic *shapes*** " +
		"(not payloads, not device names):\n\n")
	out.writef("```\nmosquitto_sub -h <broker> -u <user> -P <password> -t '<base>/bridge/#' --retained-only -v -W 5 | wc -l\n" +
		"mosquitto_sub -h <broker> -u <user> -P <password> -t '<base>/bridge/#' --retained-only -v -W 5 | cut -d' ' -f1\n" +
		"mosquitto_sub -h <broker> -u <user> -P <password> -t '<base>/+' --retained-only -v -W 5 | wc -l\n```\n\n")
	out.writef("Report: the base topic's *form* (default `zigbee2mqtt` or not), which `bridge/*` topics are retained, " +
		"their byte sizes, and whether any device topic (`<base>/<friendly_name>`) is retained at all.\n\n")
}

func probeExtendedRead(ctx context.Context, out *report, conn *websocket.Conn, ids *idSeq, red *redactor, baseURL, token string) {
	probeLovelace(ctx, out, conn, ids, red)
	probeSupervisorLogs(ctx, out, baseURL, token)
	probeMQTTInstructions(out)
}

// lovelaceTopLevelVocabulary is Lovelace's own schema: key names the report
// may print. Any other top-level key (button_card_templates and the like) is
// user- or plugin-defined and is only counted.
var lovelaceTopLevelVocabulary = []string{"title", "views", "strategy", "background"}

type lovelaceSummary struct {
	TopLevel      []string
	OtherTopLevel int
	Views         int
	ViewKeys      []string
	Cards         int
	BuiltinTypes  map[string]int
	CustomCards   int
}

// summarizeLovelace reduces a dashboard config to counts. Card types are kept
// only when built in: a `custom:` type names a plugin the owner installed, and
// every title, path and template name is the installation's own data.
func summarizeLovelace(decoded any) lovelaceSummary {
	out := lovelaceSummary{BuiltinTypes: map[string]int{}}
	root, ok := decoded.(map[string]any)
	if !ok {
		return out
	}
	for k := range root {
		if slices.Contains(lovelaceTopLevelVocabulary, k) {
			out.TopLevel = append(out.TopLevel, k)
		} else {
			out.OtherTopLevel++
		}
	}
	slices.Sort(out.TopLevel)

	views, _ := root["views"].([]any)
	out.Views = len(views)
	viewKeys := map[string]bool{}
	for _, v := range views {
		view, _ := v.(map[string]any)
		for k := range view {
			viewKeys[k] = true
		}
		cards, _ := view["cards"].([]any)
		for _, c := range cards {
			out.Cards++
			card, _ := c.(map[string]any)
			typ, _ := card["type"].(string)
			if strings.HasPrefix(typ, "custom:") {
				out.CustomCards++
				continue
			}
			out.BuiltinTypes[typ]++
		}
	}
	for k := range viewKeys {
		out.ViewKeys = append(out.ViewKeys, k)
	}
	slices.Sort(out.ViewKeys)
	return out
}

func renderLovelaceSummary(s lovelaceSummary) string {
	return fmt.Sprintf("schema top-level keys %v, %d other top-level keys (names withheld), %d views with keys %v, "+
		"%d cards (%d custom, types withheld), built-in card types: %v",
		s.TopLevel, s.OtherTopLevel, s.Views, s.ViewKeys, s.Cards, s.CustomCards, s.BuiltinTypes)
}

// sameJSON answers whether two decoded answers are identical, so the report
// can say a `url_path` request was or was not honoured without printing either.
func sameJSON(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(x) == string(y)
}

// addonSlugEnv lets the owner name an App whose logs to probe when the
// Supervisor's App list is not reachable through Core's proxy. The slug is the
// owner's own data and is never printed.
const addonSlugEnv = "SPIKE_ADDON_SLUG"
