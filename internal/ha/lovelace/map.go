// Package lovelace reads Home Assistant dashboards and maps them to
// model.Dashboard (D-10-6). A dashboard config is the owner's own text:
// titles, names, markdown bodies, plugin template libraries. The mapper keeps
// structure and drops text. A string survives only by matching a grammar
// (a type token, an entity id) or by being a template, which goes to
// Dashboard.Templates and nowhere else. Everything else is counted.
//
// The package holds no write path: it sends only the three reads P10-01
// allow-listed, through a gateway that would refuse anything else.
package lovelace

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/freemanjava/ha-explorer-mcp/internal/model"
)

// Caps on one dashboard (phase 10 Design Notes, D-10-6). The Pi's default
// config is 141 KB, almost all of it one plugin's template library, so these
// bound what the mapper walks, not what HA stores. Starting values, not
// measurements (architecture doc §26).
const (
	// maxCards bounds cards mapped across every view and nesting level. A
	// large hand-built dashboard has a few hundred.
	maxCards = 2000
	// maxCardDepth bounds stack/grid nesting. Real dashboards nest two or three.
	maxCardDepth = 8
	// maxTemplates bounds template strings kept; the rest are counted by Truncated.
	maxTemplates = 200
	// maxTemplateBytes caps one template's text, as D-09-2 does for automations.
	maxTemplateBytes = 1024
	// maxEntitiesPerCard bounds the entity ids one card carries.
	maxEntitiesPerCard = 64
	// maxScanDepth bounds how deep a card's other keys are searched for strings
	// to count or to keep as templates.
	maxScanDepth = 6
	// maxResources bounds resources mapped; HA installs have a handful.
	maxResources = 200
	// maxPartialReasons caps the reasons joined into PartialReason.
	maxPartialReasons = 8
)

var (
	// tokenPattern is a type, path or strategy name: lowercase words. A
	// "custom:" prefix is stripped before the check.
	tokenPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	// entityIDPattern is the shape of an entity id, the same one internal/ha
	// uses to pick ids out of untrusted values. A malformed string is never kept.
	entityIDPattern = regexp.MustCompile(`^[a-z0-9_]+\.[a-z0-9_]+$`)
	// templateKeyPattern gates the config key recorded beside a template; any
	// other key is user-defined and is recorded as empty.
	templateKeyPattern = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
)

type walker struct {
	d       model.Dashboard
	reasons []string
}

func (w *walker) partial(format string, args ...any) {
	if len(w.reasons) < maxPartialReasons {
		w.reasons = append(w.reasons, fmt.Sprintf(format, args...))
	}
}

// MapConfig maps one lovelace/config answer. A payload that is not a JSON
// object is an error; one with the wrong shape inside maps as far as it can
// and is marked partial. The mapper never panics on external data.
func MapConfig(raw json.RawMessage) (model.Dashboard, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return model.Dashboard{}, fmt.Errorf("lovelace: decoding lovelace/config: %w", err)
	}
	if body == nil {
		return model.Dashboard{}, fmt.Errorf("lovelace: lovelace/config answered null")
	}
	w := &walker{}
	w.config(body)
	if len(w.reasons) > 0 {
		w.d.Partial = true
		w.d.PartialReason = strings.Join(w.reasons, "; ")
	}
	return w.d, nil
}

func (w *walker) config(body map[string]any) {
	for _, k := range sortedKeys(body) {
		switch k {
		case "views":
			w.views(body[k])
		case "strategy":
			w.strategy(body[k])
		default:
			// A title, background or a plugin's template library: user text or
			// user-named keys. Counted, not read (P10-04 #2).
			w.d.Withheld++
		}
	}
}

func (w *walker) strategy(v any) {
	m, ok := v.(map[string]any)
	if !ok {
		w.partial("strategy is not an object")
		return
	}
	if t, ok := m["type"].(string); ok && tokenPattern.MatchString(strings.TrimPrefix(t, "custom:")) {
		w.d.Strategy = t
	} else {
		w.d.Withheld++
	}
}

func (w *walker) views(v any) {
	list, ok := v.([]any)
	if !ok {
		w.partial("views is not a list")
		return
	}
	for i, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			w.partial("view %d is not an object", i)
			continue
		}
		w.d.Views = append(w.d.Views, w.view(m))
	}
}

func (w *walker) view(m map[string]any) model.DashboardView {
	var view model.DashboardView
	for _, k := range sortedKeys(m) {
		switch k {
		case "path":
			view.Path = w.token(m[k])
		case "type":
			view.Type = w.token(m[k])
		case "cards":
			view.Cards = append(view.Cards, w.cards(m[k], 1)...)
		case "sections":
			view.Cards = append(view.Cards, w.sections(m[k])...)
		default:
			w.scan(k, m[k], 0)
		}
	}
	return view
}

// sections flattens a sections-type view's cards into the view: the grouping
// is layout, and the cards are what the dashboard depends on.
func (w *walker) sections(v any) []model.DashboardCard {
	list, ok := v.([]any)
	if !ok {
		w.partial("sections is not a list")
		return nil
	}
	var out []model.DashboardCard
	for i, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			w.partial("section %d is not an object", i)
			continue
		}
		for _, k := range sortedKeys(m) {
			if k == "cards" {
				out = append(out, w.cards(m[k], 1)...)
				continue
			}
			w.scan(k, m[k], 0)
		}
	}
	return out
}

func (w *walker) cards(v any, depth int) []model.DashboardCard {
	list, ok := v.([]any)
	if !ok {
		w.partial("cards is not a list")
		return nil
	}
	var out []model.DashboardCard
	for i, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			w.partial("card %d is not an object", i)
			continue
		}
		if depth > maxCardDepth || w.d.CardCount >= maxCards {
			w.d.Truncated = true
			break
		}
		out = append(out, w.card(m, depth))
	}
	return out
}

func (w *walker) card(m map[string]any, depth int) model.DashboardCard {
	w.d.CardCount++
	var card model.DashboardCard
	for _, k := range sortedKeys(m) {
		switch k {
		case "type":
			card.Type = w.token(m[k])
		case "entity":
			w.entity(&card, k, m[k])
		case "entities":
			w.entityList(&card, m[k])
		case "cards":
			card.Children = append(card.Children, w.cards(m[k], depth+1)...)
		case "card":
			card.Children = append(card.Children, w.cards([]any{m[k]}, depth+1)...)
		default:
			w.scan(k, m[k], 0)
		}
	}
	return card
}

// token passes a type, path or strategy name only if it is lowercase words,
// optionally behind "custom:" (a plugin the owner installed). Anything else is
// free text and is counted.
func (w *walker) token(v any) string {
	s, ok := v.(string)
	if ok && tokenPattern.MatchString(strings.TrimPrefix(s, "custom:")) {
		return s
	}
	w.d.Withheld++
	return ""
}

func (w *walker) entity(card *model.DashboardCard, key string, v any) {
	s, ok := v.(string)
	switch {
	case !ok:
		w.d.Withheld++
	case entityIDPattern.MatchString(s):
		if len(card.Entities) >= maxEntitiesPerCard {
			w.d.Truncated = true
			return
		}
		card.Entities = append(card.Entities, model.EntityID(s))
	default:
		w.text(key, s)
	}
}

func (w *walker) entityList(card *model.DashboardCard, v any) {
	list, ok := v.([]any)
	if !ok {
		w.partial("entities is not a list")
		return
	}
	for _, item := range list {
		switch e := item.(type) {
		case string:
			w.entity(card, "entities", e)
		case map[string]any:
			for _, k := range sortedKeys(e) {
				if k == "entity" {
					w.entity(card, k, e[k])
					continue
				}
				w.scan(k, e[k], 0)
			}
		default:
			w.d.Withheld++
		}
	}
}

// scan walks a key this mapper does not interpret and routes every string in
// it: a template is kept, any other string is counted. Numbers and booleans
// are neither free text nor a template and are ignored.
func (w *walker) scan(key string, v any, depth int) {
	if depth > maxScanDepth {
		w.d.Truncated = true
		return
	}
	switch x := v.(type) {
	case string:
		w.text(key, x)
	case []any:
		for _, item := range x {
			w.scan(key, item, depth+1)
		}
	case map[string]any:
		for _, k := range sortedKeys(x) {
			w.scan(k, x[k], depth+1)
		}
	}
}

// text routes one string: a Jinja template to Templates (capped), anything
// else to the Withheld count.
func (w *walker) text(key, s string) {
	if !strings.Contains(s, "{{") && !strings.Contains(s, "{%") {
		w.d.Withheld++
		return
	}
	if len(w.d.Templates) >= maxTemplates {
		w.d.Truncated = true
		return
	}
	if !templateKeyPattern.MatchString(key) {
		key = ""
	}
	t := model.Template{Key: key, Text: s}
	if len(s) > maxTemplateBytes {
		cut := maxTemplateBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		t.Text, t.Truncated = s[:cut], true
	}
	w.d.Templates = append(w.d.Templates, t)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// MapResources maps lovelace/resources. A URL loses its userinfo, query and
// fragment, so a credential or token carried in one never reaches a response;
// what remains is scheme, host and path. An entry that is not an object or
// whose URL does not parse is dropped and reported through partial.
func MapResources(raw json.RawMessage) (resources []model.DashboardResource, partial bool) {
	var list []any
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, true
	}
	for _, item := range list {
		if len(resources) >= maxResources {
			return resources, true
		}
		m, ok := item.(map[string]any)
		if !ok {
			partial = true
			continue
		}
		u, ok := m["url"].(string)
		clean, ok2 := sanitizeResourceURL(u)
		if !ok || !ok2 {
			partial = true
			continue
		}
		typ, _ := m["type"].(string)
		if !tokenPattern.MatchString(typ) {
			typ = ""
		}
		resources = append(resources, model.DashboardResource{Type: typ, URL: clean})
	}
	return resources, partial
}

func sanitizeResourceURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if u.Host == "" {
		return u.EscapedPath(), u.EscapedPath() != ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	return u.Scheme + "://" + u.Host + u.EscapedPath(), true
}
