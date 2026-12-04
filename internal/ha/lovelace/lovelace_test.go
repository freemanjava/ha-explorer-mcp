package lovelace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
	"github.com/freemanjava/ha-explorer-mcp/internal/model"
)

type fakeCaller struct {
	answers map[string]json.RawMessage // keyed by command type, or type+"|"+url_path
	errs    map[string]error
	sent    []ha.Command
}

func (f *fakeCaller) Call(_ context.Context, cmd ha.Command) (json.RawMessage, error) {
	f.sent = append(f.sent, cmd)
	key := cmd.CommandType()
	if c, ok := cmd.(ha.LovelaceConfigCommand); ok && c.URLPath != "" {
		key += "|" + c.URLPath
	}
	if err := f.errs[key]; err != nil {
		return nil, err
	}
	return f.answers[key], nil
}

func fixture(t *testing.T, name string) json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "test", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newReader(t *testing.T) (*Reader, *fakeCaller) {
	t.Helper()
	fc := &fakeCaller{
		answers: map[string]json.RawMessage{
			ha.CommandLovelaceDashboardsList: fixture(t, "lovelace_dashboards_list.json"),
			ha.CommandLovelaceConfig:         fixture(t, "lovelace_config.json"),
			ha.CommandLovelaceResources:      fixture(t, "lovelace_resources.json"),
		},
		errs: map[string]error{},
	}
	return NewReader(fc), fc
}

func marshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const freeTextConfig = `{
  "title": "SECRET-TITLE",
  "button_card_templates": {"SECRET-USER-KEY": {"name": "SECRET-TPL-NAME"}},
  "views": [
    {"title": "SECRET-VIEW-TITLE", "path": "living", "type": "sections",
     "cards": [
       {"type": "markdown", "content": "SECRET-MARKDOWN", "title": "SECRET-CARD-TITLE"},
       {"type": "entities", "name": "SECRET-NAME", "entities": ["light.kitchen", {"entity": "sensor.temp", "name": "SECRET-ROW"}, "not an id"]},
       {"type": "custom:button-card", "entity": "switch.fan", "label": "{{ states('sensor.temp') }}"},
       {"type": "grid", "cards": [{"type": "tile", "entity": "light.hall", "name": "{% if true %}SECRET-JINJA{% endif %}"}]}
     ]}
  ]
}`

func mapJSON(t *testing.T, body string) model.Dashboard {
	t.Helper()
	d, err := MapConfig(json.RawMessage(body))
	if err != nil {
		t.Fatalf("MapConfig: %v", err)
	}
	return d
}

func TestMapConfig_FreeText_WithheldAndCounted_NoFixtureStringInOutput(t *testing.T) {
	d := mapJSON(t, freeTextConfig)
	out := marshal(t, d)

	// Everything except the two template strings is free text or a user key.
	for _, secret := range []string{"SECRET-TITLE", "SECRET-USER-KEY", "SECRET-TPL-NAME", "SECRET-VIEW-TITLE",
		"SECRET-MARKDOWN", "SECRET-CARD-TITLE", "SECRET-NAME", "SECRET-ROW", "not an id"} {
		if strings.Contains(out, secret) {
			t.Errorf("output carries free text %q: %s", secret, out)
		}
	}
	if d.Withheld == 0 {
		t.Error("free text was dropped but not counted")
	}
	if len(d.Views) != 1 || d.Views[0].Path != "living" || d.Views[0].Type != "sections" {
		t.Fatalf("views = %+v", d.Views)
	}
}

func TestMapConfig_Templates_OnlyInTemplates(t *testing.T) {
	d := mapJSON(t, freeTextConfig)
	if len(d.Templates) != 2 {
		t.Fatalf("templates = %+v, want 2", d.Templates)
	}
	// Strip the Templates field and the template text must be gone everywhere.
	d.Templates = nil
	out := marshal(t, d)
	for _, tpl := range []string{"{{", "{%", "SECRET-JINJA", "states("} {
		if strings.Contains(out, tpl) {
			t.Errorf("template text %q outside Templates: %s", tpl, out)
		}
	}
}

func TestMapConfig_Entities_ByGrammarOnly(t *testing.T) {
	d := mapJSON(t, freeTextConfig)
	var got []model.EntityID
	var walk func(cs []model.DashboardCard)
	walk = func(cs []model.DashboardCard) {
		for _, c := range cs {
			got = append(got, c.Entities...)
			walk(c.Children)
		}
	}
	walk(d.Views[0].Cards)
	want := map[model.EntityID]bool{"light.kitchen": true, "sensor.temp": true, "switch.fan": true, "light.hall": true}
	if len(got) != len(want) {
		t.Fatalf("entities = %v", got)
	}
	for _, e := range got {
		if !want[e] {
			t.Errorf("unexpected entity %q", e)
		}
	}
	if d.CardCount != 5 {
		t.Errorf("CardCount = %d, want 5 (nested counted)", d.CardCount)
	}
}

func TestMapConfig_Fixture_MapsCustomCardAndHidesUserKeys(t *testing.T) {
	d := mapJSON(t, string(fixture(t, "lovelace_config.json")))
	out := marshal(t, d)
	if strings.Contains(out, "example_template") || strings.Contains(out, "Example View") {
		t.Errorf("fixture string leaked: %s", out)
	}
	if d.CardCount != 5 || d.Partial {
		t.Errorf("CardCount=%d partial=%v", d.CardCount, d.Partial)
	}
}

func TestMapConfig_StrategyOnly_IsNotEmpty(t *testing.T) {
	d := mapJSON(t, `{"strategy": {"type": "original-states"}}`)
	if d.Strategy != "original-states" || len(d.Views) != 0 || d.Partial {
		t.Fatalf("strategy dashboard mapped %+v", d)
	}
}

func TestMapConfig_CustomStrategyType_NotEchoedWhenNotToken(t *testing.T) {
	d := mapJSON(t, `{"strategy": {"type": "Some Free Text!"}}`)
	if d.Strategy != "" || d.Withheld == 0 {
		t.Fatalf("strategy = %q withheld = %d", d.Strategy, d.Withheld)
	}
}

func TestMapConfig_DepthCap_Truncates(t *testing.T) {
	card := `{"type":"tile"}`
	for range maxCardDepth + 3 {
		card = `{"type":"vertical-stack","cards":[` + card + `]}`
	}
	d := mapJSON(t, `{"views":[{"cards":[`+card+`]}]}`)
	if !d.Truncated {
		t.Fatal("depth cap hit but not marked Truncated")
	}
}

func TestMapConfig_CardCap_Truncates(t *testing.T) {
	cards := strings.Repeat(`{"type":"tile"},`, maxCards+10)
	d := mapJSON(t, `{"views":[{"cards":[`+strings.TrimSuffix(cards, ",")+`]}]}`)
	if !d.Truncated || d.CardCount != maxCards {
		t.Fatalf("truncated=%v cards=%d", d.Truncated, d.CardCount)
	}
}

func TestMapConfig_TemplateCap_TruncatesTextAndCount(t *testing.T) {
	long := "{{ " + strings.Repeat("x", maxTemplateBytes*2) + " }}"
	d := mapJSON(t, `{"views":[{"cards":[{"type":"markdown","content":"`+long+`"}]}]}`)
	if len(d.Templates) != 1 || !d.Templates[0].Truncated || len(d.Templates[0].Text) > maxTemplateBytes {
		t.Fatalf("templates = %+v", d.Templates)
	}
	var many []string
	for range maxTemplates + 5 {
		many = append(many, `{"type":"markdown","content":"{{ 1 }}"}`)
	}
	d = mapJSON(t, `{"views":[{"cards":[`+strings.Join(many, ",")+`]}]}`)
	if len(d.Templates) != maxTemplates || !d.Truncated {
		t.Fatalf("templates = %d truncated=%v", len(d.Templates), d.Truncated)
	}
}

func TestMapConfig_Malformed_PartialNoPanic(t *testing.T) {
	for name, body := range map[string]string{
		"views not array":   `{"views": "x"}`,
		"view not object":   `{"views": [1, null, "s"]}`,
		"cards not array":   `{"views": [{"cards": {"a": 1}}]}`,
		"card not object":   `{"views": [{"cards": [1, null]}]}`,
		"strategy not obj":  `{"strategy": 7}`,
		"entities not list": `{"views":[{"cards":[{"type":"entities","entities":"light.a"}]}]}`,
		"bad utf8 type":     "{\"views\":[{\"cards\":[{\"type\":\"\xff\xfe\"}]}]}",
	} {
		t.Run(name, func(t *testing.T) {
			d := mapJSON(t, body)
			if !d.Partial && d.Withheld == 0 {
				t.Errorf("malformed body mapped as clean: %+v", d)
			}
		})
	}
	if _, err := MapConfig(json.RawMessage(`[1,2]`)); err == nil {
		t.Error("a non-object config returned no error")
	}
	if _, err := MapConfig(json.RawMessage(`not json`)); err == nil {
		t.Error("invalid JSON returned no error")
	}
}

func TestMapResources_StripsUserinfoQueryFragment(t *testing.T) {
	raw := json.RawMessage(`[
	  {"type":"module","url":"https://user:pw@cdn.example.com/a/b.js?token=SECRET-Q#frag"},
	  {"type":"module","url":"/hacsfiles/example/example.js?hacstag=123"},
	  {"type":"module","url":"http://[::1"},
	  {"type":"css","url":"/local/x.css"}
	]`)
	rs, partial := MapResources(raw)
	out := marshal(t, rs)
	for _, leak := range []string{"user", "pw@", "SECRET-Q", "frag", "hacstag", "?"} {
		if strings.Contains(out, leak) {
			t.Errorf("resource output carries %q: %s", leak, out)
		}
	}
	if len(rs) != 3 || !partial {
		t.Fatalf("resources = %+v partial = %v", rs, partial)
	}
	if rs[0].URL != "https://cdn.example.com/a/b.js" || rs[1].URL != "/hacsfiles/example/example.js" {
		t.Errorf("urls = %q, %q", rs[0].URL, rs[1].URL)
	}
}

func TestReader_Dashboard_Known_ReadsConfigWithURLPath(t *testing.T) {
	r, fc := newReader(t)
	fc.answers[ha.CommandLovelaceConfig+"|example-one"] = json.RawMessage(`{"views":[]}`)
	d, err := r.Dashboard(context.Background(), "example-one")
	if err != nil {
		t.Fatal(err)
	}
	if d.URLPath != "example-one" {
		t.Errorf("URLPath = %q", d.URLPath)
	}
	last := fc.sent[len(fc.sent)-1].(ha.LovelaceConfigCommand)
	if last.URLPath != "example-one" || last.Force {
		t.Errorf("sent %+v", last)
	}
}

func TestReader_Dashboard_Default_OmitsURLPathAndSkipsList(t *testing.T) {
	r, fc := newReader(t)
	if _, err := r.Dashboard(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if len(fc.sent) != 1 || fc.sent[0].(ha.LovelaceConfigCommand).URLPath != "" {
		t.Fatalf("sent %+v", fc.sent)
	}
}

func TestReader_Dashboard_Unknown_NotFound_BeforeAnyConfigRead(t *testing.T) {
	r, fc := newReader(t)
	_, err := r.Dashboard(context.Background(), "no-such-dashboard")
	if !errors.Is(err, ha.ErrNotFound) || errors.Is(err, ha.ErrUnsupported) {
		t.Fatalf("err = %v, want ErrNotFound only", err)
	}
	for _, c := range fc.sent {
		if c.CommandType() == ha.CommandLovelaceConfig {
			t.Fatal("config was read for a dashboard the list does not name")
		}
	}
}

func TestReader_Dashboard_BadGrammar_NotFound_NothingSent(t *testing.T) {
	r, fc := newReader(t)
	for _, p := range []string{"Upper", "has space", "a/b", "../x", "x?y", strings.Repeat("a", 65), "-lead"} {
		if _, err := r.Dashboard(context.Background(), p); !errors.Is(err, ha.ErrNotFound) {
			t.Errorf("Dashboard(%q) = %v, want ErrNotFound", p, err)
		}
	}
	if len(fc.sent) != 0 {
		t.Fatalf("sent %d commands for ungrammatical paths", len(fc.sent))
	}
}

func TestReader_Dashboard_YAMLMode_Unsupported_NotNotFound(t *testing.T) {
	r, fc := newReader(t)
	_, err := r.Dashboard(context.Background(), "example-yaml")
	if !errors.Is(err, ha.ErrUnsupported) || errors.Is(err, ha.ErrNotFound) {
		t.Fatalf("err = %v, want ErrUnsupported only", err)
	}
	for _, c := range fc.sent {
		if c.CommandType() == ha.CommandLovelaceConfig {
			t.Fatal("config read for a YAML-mode dashboard")
		}
	}
}

func TestReader_Dashboard_NoStoredConfig_Unsupported(t *testing.T) {
	r, fc := newReader(t)
	fc.errs[ha.CommandLovelaceConfig+"|example-one"] = &ha.CommandError{Code: "config_not_found", Message: "x"}
	_, err := r.Dashboard(context.Background(), "example-one")
	if !errors.Is(err, ha.ErrUnsupported) || errors.Is(err, ha.ErrNotFound) {
		t.Fatalf("err = %v, want ErrUnsupported only", err)
	}
}

func TestReader_Dashboard_NonAdmin_Unsupported(t *testing.T) {
	r, fc := newReader(t)
	fc.errs[ha.CommandLovelaceConfig] = &ha.CommandError{Code: "unauthorized", Message: "x"}
	if _, err := r.Dashboard(context.Background(), ""); !errors.Is(err, ha.ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
}

func TestReader_Dashboards_MapsSummariesWithoutTitles(t *testing.T) {
	r, _ := newReader(t)
	list, err := r.Dashboards(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[1].URLPath != "example-two" || !list[1].RequireAdmin || list[2].Mode != "yaml" {
		t.Fatalf("list = %+v", list)
	}
	if out := marshal(t, list); strings.Contains(out, "Example") {
		t.Errorf("title leaked: %s", out)
	}
}

func TestReader_Resources_Maps(t *testing.T) {
	r, _ := newReader(t)
	rs, partial, err := r.Resources(context.Background())
	if err != nil || partial || len(rs) != 2 || rs[1].URL != "/hacsfiles/example/example.js" {
		t.Fatalf("resources = %+v err = %v", rs, err)
	}
}

func TestReader_Map_NeverSendsAnyOtherCommand(t *testing.T) {
	r, fc := newReader(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _ = r.Dashboards(ctx)
	_, _ = r.Dashboard(ctx, "example-one")
	_, _, _ = r.Resources(ctx)
	for _, c := range fc.sent {
		switch c.CommandType() {
		case ha.CommandLovelaceDashboardsList, ha.CommandLovelaceConfig, ha.CommandLovelaceResources:
		default:
			t.Errorf("reader sent %q", c.CommandType())
		}
	}
}

// cardEntities flattens every entity id on a card list, children included.
func cardEntities(cs []model.DashboardCard) []model.EntityID {
	var out []model.EntityID
	for _, c := range cs {
		out = append(out, c.Entities...)
		out = append(out, cardEntities(c.Children)...)
	}
	return out
}

func oneCard(t *testing.T, card string) (model.Dashboard, model.DashboardCard) {
	t.Helper()
	d := mapJSON(t, `{"views":[{"cards":[`+card+`]}]}`)
	if len(d.Views) != 1 || len(d.Views[0].Cards) != 1 {
		t.Fatalf("views = %+v", d.Views)
	}
	return d, d.Views[0].Cards[0]
}

func sameIDs(got []model.EntityID, want ...model.EntityID) bool {
	g := slices.Clone(got)
	slices.Sort(g)
	slices.Sort(want)
	return slices.Equal(g, want)
}

func TestMapConfig_TriggersUpdate_ListAndAll(t *testing.T) {
	_, c := oneCard(t, `{"type":"custom:button-card","triggers_update":["a.x","b.y"]}`)
	if !sameIDs(c.Entities, "a.x", "b.y") {
		t.Fatalf("entities = %v", c.Entities)
	}
	for _, v := range []string{`"all"`, `"not an id"`} {
		d, c := oneCard(t, `{"type":"custom:button-card","triggers_update":`+v+`}`)
		if len(c.Entities) != 0 || d.Withheld == 0 {
			t.Errorf("triggers_update %s: entities=%v withheld=%d", v, c.Entities, d.Withheld)
		}
	}
}

func TestMapConfig_ActionEntityKeys_AreRead(t *testing.T) {
	_, c := oneCard(t, `{"type":"button",
	  "tap_action":{"action":"more-info","entity":"a.x"},
	  "hold_action":{"action":"call-service","target":{"entity_id":"b.y"}},
	  "double_tap_action":{"action":"call-service","target":{"entity_id":["c.z","d.w"]}},
	  "hold2":{"service_data":{"entity_id":"e.v"}}}`)
	if !sameIDs(c.Entities, "a.x", "b.y", "c.z", "d.w", "e.v") {
		t.Fatalf("entities = %v", c.Entities)
	}
}

func TestMapConfig_Popups_AreChildren(t *testing.T) {
	d, c := oneCard(t, `{"type":"custom:button-card","entity":"a.x",
	  "tap_action":{"action":"fire-dom-event","a":{"b":{"card":{"type":"tile","entity":"p.one"}}}},
	  "hold_action":{"browser_mod":{"data":{"content":{"type":"vertical-stack","cards":[
	      {"type":"tile","entity":"p.two"},{"type":"tile","entity":"p.three"}]}}}},
	  "custom_fields":{"f":{"card":{"type":"entities","entities":["p.four"]}}}}`)
	if c.Entities[0] != "a.x" || len(c.Entities) != 1 {
		t.Fatalf("parent entities = %v", c.Entities)
	}
	if got := cardEntities(c.Children); !sameIDs(got, "p.one", "p.two", "p.three", "p.four") {
		t.Fatalf("children entities = %v", got)
	}
	if len(c.Children) != 4 || c.Children[0].Type == "" {
		t.Errorf("children = %+v", c.Children)
	}
	// parent + popup tile + the stack's two tiles (its root is not a card) + entities card
	if d.CardCount != 5 {
		t.Errorf("CardCount = %d, want 5", d.CardCount)
	}
}

func TestMapConfig_PopupRootUnderOtherKey_EntityToParent_NoChild(t *testing.T) {
	_, c := oneCard(t, `{"type":"custom:button-card",
	  "tap_action":{"popup":{"type":"tile","entity":"a.x"}}}`)
	if !sameIDs(c.Entities, "a.x") || len(c.Children) != 0 {
		t.Fatalf("entities = %v children = %+v", c.Entities, c.Children)
	}
}

func TestMapConfig_NestedBounds_Truncate_NoHang(t *testing.T) {
	deep := `{"type":"tile"}`
	for range maxCardDepth + 3 {
		deep = `{"type":"button","tap_action":{"card":` + deep + `}}`
	}
	if d := mapJSON(t, `{"views":[{"cards":[`+deep+`]}]}`); !d.Truncated {
		t.Error("popup chain deeper than maxCardDepth not marked Truncated")
	}

	many := strings.Repeat(`{"type":"tile"},`, maxCards+10)
	d, _ := oneCard(t, `{"type":"button","tap_action":{"cards":[`+strings.TrimSuffix(many, ",")+`]}}`)
	if !d.Truncated || d.CardCount != maxCards {
		t.Errorf("truncated=%v cards=%d", d.Truncated, d.CardCount)
	}

	buried := `"a.x"`
	for range maxScanDepth + 3 {
		buried = `{"k":` + buried + `}`
	}
	buried = strings.Replace(buried, `"k":"a.x"`, `"entity":"a.x"`, 1)
	d, c := oneCard(t, `{"type":"button","x":`+buried+`}`)
	if !d.Truncated || len(c.Entities) != 0 {
		t.Errorf("entity below maxScanDepth: truncated=%v entities=%v", d.Truncated, c.Entities)
	}

	var ids []string
	for i := range maxEntitiesPerCard + 5 {
		ids = append(ids, fmt.Sprintf(`"a.e%d"`, i))
	}
	d, c = oneCard(t, `{"type":"button","triggers_update":[`+strings.Join(ids, ",")+`]}`)
	if !d.Truncated || len(c.Entities) != maxEntitiesPerCard {
		t.Errorf("truncated=%v entities=%d", d.Truncated, len(c.Entities))
	}
}

func TestMapConfig_NestedFixtures_NoFreeTextInOutput(t *testing.T) {
	d, _ := oneCard(t, `{"type":"custom:button-card","name":"SECRET-N",
	  "tap_action":{"data":{"title":"SECRET-POPUP-TITLE","content":{"type":"tile","name":"SECRET-IN","entity":"a.x"}},
	    "card":{"type":"markdown","content":"SECRET-MD"}},
	  "triggers_update":"SECRET-ALL"}`)
	out := marshal(t, d)
	for _, s := range []string{"SECRET-N", "SECRET-POPUP-TITLE", "SECRET-IN", "SECRET-MD", "SECRET-ALL"} {
		if strings.Contains(out, s) {
			t.Errorf("output carries %q: %s", s, out)
		}
	}
}

// P10-24 #2: a [[[ ]]] string is a template (D-10-6) and marks its card
// "javascript"; no entity is read out of its text.
func TestMapConfig_JavaScriptTemplate_IsTemplateAndMarksCard(t *testing.T) {
	const js = `[[[ return states['a.x'].state ]]]`
	d, c := oneCard(t, `{"type":"custom:button-card","variables":{"v":"`+js+`"}}`)
	if !slices.Equal(c.Unresolved, []string{model.UnresolvedJavaScript}) {
		t.Fatalf("Unresolved = %v", c.Unresolved)
	}
	if len(c.Entities) != 0 {
		t.Errorf("entity mined from template text: %v", c.Entities)
	}
	if len(d.Templates) != 1 || d.Templates[0].Text != js || d.Templates[0].Key != "v" {
		t.Errorf("Templates = %+v", d.Templates)
	}
	if d.Withheld != 0 {
		t.Errorf("template counted as free text: Withheld = %d", d.Withheld)
	}
}

// P10-24 #3: the three markers, sorted, once each; a child keeps its own.
func TestMapConfig_Unresolved_ClosedVocabulary_SortedOncePerCard(t *testing.T) {
	_, c := oneCard(t, `{"type":"custom:button-card","template":"footer",
	  "label":"{{ 1 }}","name":"{% if x %}y{% endif %}","variables":{"a":"[[[ return 1 ]]]","b":["[[[ return 2 ]]]"]}}`)
	if want := []string{"javascript", "jinja", "template_ref"}; !slices.Equal(c.Unresolved, want) {
		t.Fatalf("Unresolved = %v, want %v", c.Unresolved, want)
	}

	_, c = oneCard(t, `{"type":"custom:button-card","template":"footer"}`)
	if !slices.Equal(c.Unresolved, []string{"template_ref"}) {
		t.Errorf("template ref: %v", c.Unresolved)
	}
	_, c = oneCard(t, `{"type":"custom:button-card","template":["a","b"]}`)
	if !slices.Equal(c.Unresolved, []string{"template_ref"}) {
		t.Errorf("template list: %v", c.Unresolved)
	}
	_, c = oneCard(t, `{"type":"tile","label":"{{ states('a.x') }}"}`)
	if !slices.Equal(c.Unresolved, []string{"jinja"}) {
		t.Errorf("jinja: %v", c.Unresolved)
	}

	_, c = oneCard(t, `{"type":"vertical-stack","cards":[{"type":"tile","entity":"a.x","label":"{{ 1 }}"}]}`)
	if len(c.Unresolved) != 0 || len(c.Children) != 1 || !slices.Equal(c.Children[0].Unresolved, []string{"jinja"}) {
		t.Errorf("child marker: parent %v child %+v", c.Unresolved, c.Children)
	}
}

// P10-24 #1, #4: a card with nothing to mark has no marker, and the dashboard
// counts the cards that do, nested ones included.
func TestMapConfig_UnresolvedCards_CountsMarkedCardsIncludingNested(t *testing.T) {
	d := mapJSON(t, `{"views":[{"cards":[
	  {"type":"tile","entity":"a.x"},
	  {"type":"custom:button-card","template":"t"},
	  {"type":"grid","cards":[{"type":"tile","label":"{{ 1 }}"},{"type":"tile","entity":"b.y"}]}]}]}`)
	if d.UnresolvedCards != 2 {
		t.Errorf("UnresolvedCards = %d, want 2", d.UnresolvedCards)
	}
	if got := d.Views[0].Cards[0].Unresolved; got != nil {
		t.Errorf("plain card marker = %v", got)
	}
	if strings.Contains(marshal(t, d.Views[0].Cards[0]), "Unresolved") {
		t.Errorf("plain card serializes a marker: %s", marshal(t, d.Views[0].Cards[0]))
	}
}

// P10-24 #5: templates are well-formed input, not a shape error.
func TestMapConfig_TemplateHeavyDashboard_NotPartial(t *testing.T) {
	d := mapJSON(t, `{"views":[{"cards":[
	  {"type":"custom:button-card","template":"t","variables":{"v":"[[[ return states['a.x'] ]]]"},"label":"{{ 1 }}"}]}]}`)
	if d.Partial {
		t.Errorf("Partial set: %s", d.PartialReason)
	}
}

// P10-24 #6: no HA text reaches a marker; every value is a model constant.
func TestMapConfig_Unresolved_ValuesAreFromTheVocabulary(t *testing.T) {
	allowed := []string{model.UnresolvedJavaScript, model.UnresolvedJinja, model.UnresolvedTemplateRef}
	for _, body := range []string{
		freeTextConfig,
		`{"views":[{"cards":[{"type":"custom:button-card","template":"SECRET-REF","label":"[[[ SECRET-JS ]]]","name":"{{ SECRET-J }}"}]}]}`,
	} {
		d := mapJSON(t, body)
		var walk func(cs []model.DashboardCard)
		walk = func(cs []model.DashboardCard) {
			for _, c := range cs {
				for _, u := range c.Unresolved {
					if !slices.Contains(allowed, u) {
						t.Errorf("marker %q is outside the vocabulary", u)
					}
				}
				walk(c.Children)
			}
		}
		for _, v := range d.Views {
			walk(v.Cards)
		}
		if strings.Contains(marshal(t, d), "SECRET-REF") {
			t.Errorf("template name reached the output: %s", marshal(t, d))
		}
	}
}

// P10-24 #7: the classes P10-19 observed on the install that raised F-68.
func TestMapConfig_ObservedButtonCardClasses(t *testing.T) {
	_, c := oneCard(t, `{"type":"custom:button-card","entity":"a.x"}`)
	if !sameIDs(c.Entities, "a.x") || len(c.Unresolved) != 0 {
		t.Errorf("plain entity: %v %v", c.Entities, c.Unresolved)
	}

	_, c = oneCard(t, `{"type":"custom:button-card","template":"t","triggers_update":["a.x","b.y"]}`)
	if !sameIDs(c.Entities, "a.x", "b.y") || !slices.Equal(c.Unresolved, []string{"template_ref"}) {
		t.Errorf("triggers_update: %v %v", c.Entities, c.Unresolved)
	}

	_, c = oneCard(t, `{"type":"custom:button-card","template":"t","variables":{"v":"[[[ return states['a.x'].state ]]]"}}`)
	if len(c.Entities) != 0 || !slices.Equal(c.Unresolved, []string{"javascript", "template_ref"}) {
		t.Errorf("states in variables: %v %v", c.Entities, c.Unresolved)
	}

	_, c = oneCard(t, `{"type":"custom:button-card","tap_action":{"action":"navigate","navigation_path":"/x"}}`)
	if len(c.Entities) != 0 || len(c.Unresolved) != 0 {
		t.Errorf("navigation button: %v %v", c.Entities, c.Unresolved)
	}
}
