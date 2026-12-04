package main

import (
	"strings"
	"testing"
)

func TestSummarizeLog_CountsLinesAndShapes(t *testing.T) {
	body := "2026-12-03 10:00:00.123 WARNING (MainThread) [homeassistant.x] secret-ish text\n" +
		"\x1b[32m2026-12-03 10:00:01.000 INFO (MainThread) [y] more\x1b[0m\n" +
		"no timestamp here\n"
	got := summarizeLog([]byte(body), false)
	if got.Lines != 3 || got.Bytes != len(body) {
		t.Fatalf("counts = %+v", got)
	}
	if got.TimestampPrefixed != 2 || got.ANSILines != 1 {
		t.Fatalf("shape = %+v", got)
	}
	if got.MaxLineBytes < len("no timestamp here") {
		t.Fatalf("max line = %d", got.MaxLineBytes)
	}
}

func TestSummarizeLog_Empty_ZeroLines(t *testing.T) {
	if got := summarizeLog(nil, false); got.Lines != 0 || got.Bytes != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestSummarizeLog_NoTrailingNewline_LastLineCounted(t *testing.T) {
	if got := summarizeLog([]byte("a\nb"), false); got.Lines != 2 {
		t.Fatalf("lines = %d", got.Lines)
	}
}

func TestSummarizeLog_CappedFlagCarried(t *testing.T) {
	if got := summarizeLog([]byte("a\n"), true); !got.Capped {
		t.Fatal("capped flag lost")
	}
}

func TestRenderLogSummary_NeverCarriesLineContent(t *testing.T) {
	body := "2026-12-03 10:00:00.123 WARNING token=abc123 light.kitchen\n"
	text := renderLogSummary(summarizeLog([]byte(body), false))
	for _, leaked := range []string{"abc123", "light.kitchen", "WARNING"} {
		if strings.Contains(text, leaked) {
			t.Fatalf("summary leaked %q: %s", leaked, text)
		}
	}
}

func TestPickRunningAddonSlug_PicksFirstStarted(t *testing.T) {
	decoded := map[string]any{"data": map[string]any{"addons": []any{
		map[string]any{"slug": "stopped_one", "state": "stopped"},
		map[string]any{"slug": "running_one", "state": "started"},
	}}}
	if got := pickRunningAddonSlug(decoded); got != "running_one" {
		t.Fatalf("slug = %q", got)
	}
}

func TestPickRunningAddonSlug_NoneRunning_Empty(t *testing.T) {
	if got := pickRunningAddonSlug(map[string]any{"data": map[string]any{"addons": []any{}}}); got != "" {
		t.Fatalf("slug = %q", got)
	}
	if got := pickRunningAddonSlug("garbage"); got != "" {
		t.Fatalf("slug = %q", got)
	}
}

func TestDashboardURLPaths_SkipsNullEmptyAndKeepsOrder(t *testing.T) {
	decoded := []any{
		map[string]any{"url_path": nil},
		map[string]any{"url_path": ""},
		map[string]any{"url_path": "energy-view"},
		map[string]any{"url_path": "map"},
	}
	got := dashboardURLPaths(decoded)
	if len(got) != 2 || got[0] != "energy-view" || got[1] != "map" {
		t.Fatalf("paths = %v", got)
	}
	if got := dashboardURLPaths("garbage"); len(got) != 0 {
		t.Fatalf("paths = %v", got)
	}
}

func TestRenderURLPathVerdict_SaysWhetherAnyAnswerDiffers(t *testing.T) {
	same := renderURLPathVerdict(3, 0)
	diff := renderURLPathVerdict(3, 2)
	if !strings.Contains(same, "ignored") || strings.Contains(diff, "ignored") {
		t.Fatalf("same=%q diff=%q", same, diff)
	}
	if !strings.Contains(diff, "2 of 3") {
		t.Fatalf("diff=%q", diff)
	}
}

func TestSummarizeLovelace_NeverCarriesUserKeyNamesOrValues(t *testing.T) {
	decoded := map[string]any{
		"title":                 "My Home",
		"button_card_templates": map[string]any{"my_secret_template": map[string]any{"x": 1.0}},
		"views": []any{
			map[string]any{"title": "Kitchen", "path": "kitchen", "cards": []any{
				map[string]any{"type": "entities"},
				map[string]any{"type": "custom:my-private-card"},
				map[string]any{"type": "entities"},
			}},
		},
	}
	text := renderLovelaceSummary(summarizeLovelace(decoded))
	for _, leaked := range []string{"my_secret_template", "Kitchen", "kitchen", "my-private-card", "My Home"} {
		if strings.Contains(text, leaked) {
			t.Fatalf("leaked %q: %s", leaked, text)
		}
	}
	got := summarizeLovelace(decoded)
	if got.Views != 1 || got.Cards != 3 || got.BuiltinTypes["entities"] != 2 || got.CustomCards != 1 {
		t.Fatalf("got %+v", got)
	}
	if got.OtherTopLevel != 1 {
		t.Fatalf("other top-level = %d", got.OtherTopLevel)
	}
}

func TestSummarizeLovelace_NotAnObject_Zero(t *testing.T) {
	if got := summarizeLovelace("x"); got.Views != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestSameJSON_EqualAndDifferent(t *testing.T) {
	a := map[string]any{"a": 1.0, "b": []any{"x"}}
	b := map[string]any{"b": []any{"x"}, "a": 1.0}
	if !sameJSON(a, b) || sameJSON(a, map[string]any{"a": 2.0}) {
		t.Fatal("sameJSON wrong")
	}
}
