package policy

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/freemanjava/ha-explorer-mcp/internal/model"
)

// TextCategory is one kind of sensitive substring found in free text: a log
// line, a dashboard string, an MQTT payload (D-10-3). Free text has no keys to
// classify by, so the class comes from the substring's shape instead.
//
// The order matters only as a tie-break: when two shapes claim exactly the same
// bytes, the lower value names them. An 8-group colon address is an IEEE
// address before it is an IPv6 one.
type TextCategory int

const (
	// TextProcessSecret is the exact value of one of this process's own
	// secrets (SUPERVISOR_TOKEN, http_secret, the broker password). It is
	// matched by value in internal/redact, because a secret that matches no
	// pattern is still a secret.
	TextProcessSecret TextCategory = iota
	TextBearer
	TextJWT
	// TextCredentialPair is a token=, password=, api_key style key-value pair,
	// an access_token query value included.
	TextCredentialPair
	TextURLUserinfo
	TextIEEE
	TextMAC
	TextIPv4
	TextIPv6
	TextEntityID
	TextPrivateEntityID
	// TextRegistryName is a name the registry knows (D-10-7).
	TextRegistryName
)

// String returns the stable name a count or a mask token carries.
func (c TextCategory) String() string {
	switch c {
	case TextProcessSecret:
		return "process_secret"
	case TextBearer:
		return "bearer"
	case TextJWT:
		return "jwt"
	case TextCredentialPair:
		return "credential_pair"
	case TextURLUserinfo:
		return "url_userinfo"
	case TextIEEE:
		return "ieee"
	case TextMAC:
		return "mac"
	case TextIPv4:
		return "ipv4"
	case TextIPv6:
		return "ipv6"
	case TextEntityID:
		return "entity_id"
	case TextPrivateEntityID:
		return "private_entity_id"
	case TextRegistryName:
		return "registry_name"
	default:
		return "unknown"
	}
}

// textRule is one category's handling under each profile.
type textRule struct {
	allow, mask, deny Action
	// rank decides overlaps: the lower rank keeps the bytes. Secrets come
	// first so no other reading can leave part of one behind. Names come last
	// because they are the loosest match, and an entity id stays one id rather
	// than becoming the names inside it.
	rank int
}

// textRules is D-10-3 as a table, so a reviewer reads each category's handling
// off one list. Secrets are stripped under every profile. Identifiers are kept
// under allow and become stable tokens under mask and deny, so one device still
// correlates across lines. Only deny masks a PRIVATE entity id (D-09-4). Deny
// masks free text rather than refusing it: a log withheld is no log at all
// (D-10-3), so ActionDeny never appears here.
var textRules = map[TextCategory]textRule{
	TextProcessSecret:   {ActionRedact, ActionRedact, ActionRedact, 0},
	TextBearer:          {ActionRedact, ActionRedact, ActionRedact, 0},
	TextJWT:             {ActionRedact, ActionRedact, ActionRedact, 0},
	TextCredentialPair:  {ActionRedact, ActionRedact, ActionRedact, 0},
	TextURLUserinfo:     {ActionRedact, ActionRedact, ActionRedact, 0},
	TextIEEE:            {ActionAllow, ActionMask, ActionMask, 1},
	TextMAC:             {ActionAllow, ActionMask, ActionMask, 1},
	TextIPv4:            {ActionAllow, ActionMask, ActionMask, 1},
	TextIPv6:            {ActionAllow, ActionMask, ActionMask, 1},
	TextEntityID:        {ActionAllow, ActionAllow, ActionAllow, 2},
	TextPrivateEntityID: {ActionAllow, ActionAllow, ActionMask, 2},
	TextRegistryName:    {ActionAllow, ActionMask, ActionMask, 3},
}

// DecideText returns what must happen to a substring of this category under
// this profile. An unknown category is redacted: fail closed (rule 3).
func (p Profile) DecideText(c TextCategory) Action {
	rule, ok := textRules[c]
	if !ok {
		return ActionRedact
	}
	switch p.Private {
	case HandlingAllow:
		return rule.allow
	case HandlingDeny:
		return rule.deny
	default:
		return rule.mask
	}
}

// Rank orders overlapping spans: where two overlap, the lower rank keeps the
// bytes. An unknown category ranks with the secrets, failing closed.
func (c TextCategory) Rank() int {
	return textRules[c].rank
}

// TextSpan is one classified substring, s[Start:End].
type TextSpan struct {
	Start, End int
	Category   TextCategory
}

var (
	// bearerSuffix, credentialSuffix and userinfoSuffix are anchored: each
	// runs only where its keyword was found (see appendAfter), never as a
	// scan of the whole text. A quoted credential is taken whole, spaces
	// included, up to its closing quote or the end of the line, so an
	// unterminated one is still stripped. A bare one stops at a separator.
	bearerSuffix     = regexp.MustCompile(`^\s+([A-Za-z0-9\-._~+/]+=*)`)
	credentialSuffix = regexp.MustCompile(`^["']?\s*[:=]\s*(?:"([^"\n]*)"?|'([^'\n]*)'?|([^\s"'&,;]+))`)
	userinfoSuffix   = regexp.MustCompile(`^([^\s/?#@]+)@`)
	jwtPattern       = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)
	ieeePattern      = regexp.MustCompile(`0x[0-9A-Fa-f]{16}`)
	// eui64Pattern is an IEEE address written as eight colon-separated
	// octets, as some Zigbee stacks log it.
	eui64Pattern = regexp.MustCompile(`[0-9A-Fa-f]{2}(?::[0-9A-Fa-f]{2}){7}`)
	macPattern   = regexp.MustCompile(`[0-9A-Fa-f]{2}(?::[0-9A-Fa-f]{2}){5}|[0-9A-Fa-f]{2}(?:-[0-9A-Fa-f]{2}){5}`)
	ipv4Pattern  = regexp.MustCompile(`\d{1,3}(?:\.\d{1,3}){3}`)
	ipv6Pattern  = longest(`(?:[0-9A-Fa-f]{1,4}:){7}[0-9A-Fa-f]{1,4}` +
		`|(?:[0-9A-Fa-f]{1,4}:){1,7}:` +
		`|(?:[0-9A-Fa-f]{1,4}:){1,6}(?::[0-9A-Fa-f]{1,4}){1}` +
		`|(?:[0-9A-Fa-f]{1,4}:){1,5}(?::[0-9A-Fa-f]{1,4}){1,2}` +
		`|(?:[0-9A-Fa-f]{1,4}:){1,4}(?::[0-9A-Fa-f]{1,4}){1,3}` +
		`|(?:[0-9A-Fa-f]{1,4}:){1,3}(?::[0-9A-Fa-f]{1,4}){1,4}` +
		`|(?:[0-9A-Fa-f]{1,4}:){1,2}(?::[0-9A-Fa-f]{1,4}){1,5}` +
		`|[0-9A-Fa-f]{1,4}:(?::[0-9A-Fa-f]{1,4}){1,6}` +
		`|:(?::[0-9A-Fa-f]{1,4}){1,7}|::` +
		`|(?:[0-9A-Fa-f]{1,4}:){1,6}:?\d{1,3}(?:\.\d{1,3}){3}` +
		`|::(?:[Ff]{4}:)?\d{1,3}(?:\.\d{1,3}){3}`)
	entityIDPattern = regexp.MustCompile(`[a-z_][a-z0-9_]*\.[a-z0-9_]+`)
)

// credentialKeys are the key spellings whose value is a credential: token=,
// password=, api_key and their kin (D-10-3). A key only containing one
// (access_token, mqtt_password, client_secret) is caught too, because the
// match starts at the keyword and what precedes it does not matter.
var credentialKeys = []string{"token", "password", "passwd", "pwd", "secret", "api_key", "api-key", "apikey"}

// minIdentifierRun is the shortest run of address characters worth matching:
// "1.1.1.1" is seven bytes. A shorter IPv6 form ("::1", "fe80::") names no
// particular host.
const minIdentifierRun = 7

// longest compiles a leftmost-longest pattern: IPv6's alternatives overlap, and
// leftmost-first would stop "fe80::1c2:3ff" at "fe80::".
func longest(expr string) *regexp.Regexp {
	re := regexp.MustCompile(expr)
	re.Longest()
	return re
}

// TextClassifier finds the sensitive substrings of free text. It holds the
// registry name set (D-10-7), which the caller builds from person entities and
// the user-visible names of devices, entities and areas, and injects. Nothing
// here fetches it. A name the set does not hold passes unrecognized.
//
// A nil *TextClassifier is valid: it classifies every shape and knows no names.
type TextClassifier struct {
	// byFirst maps a name's case-folded first rune to the distinct byte
	// lengths of the names starting with it, longest first, so a position is
	// checked against a few lengths rather than every name.
	byFirst map[rune][]int
	names   map[string]struct{}
}

// NewTextClassifier builds a classifier for this name set. Names are matched
// case-insensitively and only as whole words, so "Hall" does not match inside
// "Hallway". Blank names are dropped: an empty name would match everywhere. So
// is a floor of names that would mask ordinary text (see nameBelowFloor,
// D-10-9). Secrets get no floor; they are matched elsewhere (rule 4).
func NewTextClassifier(names []string) *TextClassifier {
	c := &TextClassifier{byFirst: map[rune][]int{}, names: map[string]struct{}{}}
	for _, n := range names {
		n = strings.TrimSpace(strings.ToValidUTF8(n, "�"))
		if nameBelowFloor(n) {
			continue
		}
		first, _ := utf8.DecodeRuneInString(n)
		key := foldRune(first)
		if !slices.Contains(c.byFirst[key], len(n)) {
			c.byFirst[key] = append(c.byFirst[key], len(n))
		}
		c.names[fold(n)] = struct{}{}
	}
	for key := range c.byFirst {
		slices.SortFunc(c.byFirst[key], func(a, b int) int { return b - a })
	}
	return c
}

// nameBelowFloor reports a name too trivial to mask (D-10-9): empty, one rune,
// or without a single letter ("1", "12", "#3"). Masking those would turn
// "retry 1 of 3" into noise. Two-rune names stay: masking "TV" costs a little
// readability, while missing a two-character personal name is a leak.
func nameBelowFloor(n string) bool {
	if utf8.RuneCountInString(n) < 2 {
		return true
	}
	return !strings.ContainsFunc(n, unicode.IsLetter)
}

// Classify returns every sensitive substring of s, overlaps included: choosing
// between overlapping readings is Rank's job, applied by internal/redact. s
// must be valid UTF-8. Classify branches on nothing: it reports shapes and
// transforms nothing (rule 6).
//
// Every pattern is RE2, so matching is linear in the input whatever it holds,
// and each runs only where a cheap byte scan found a candidate: the whole text
// is never scanned by a pattern without a literal prefix. HA text is untrusted
// (rule 6), and this runs on a Raspberry Pi beside Home Assistant.
func (c *TextClassifier) Classify(s string) []TextSpan {
	lower := asciiLower(s)
	var spans []TextSpan
	spans = appendAfter(spans, s, lower, []string{"bearer"}, bearerSuffix, TextBearer, startsWord)
	spans = appendAfter(spans, s, lower, credentialKeys, credentialSuffix, TextCredentialPair, nil)
	spans = appendAfter(spans, s, lower, []string{"://"}, userinfoSuffix, TextURLUserinfo, followsScheme)
	spans = appendMatches(spans, s, 0, len(s), jwtPattern, TextJWT, nil)
	for _, run := range identifierRuns(s) {
		spans = appendIdentifiers(spans, s, run[0], run[1])
	}
	spans = appendEntityIDs(spans, s)
	if c != nil {
		spans = c.appendNames(spans, s)
	}
	return spans
}

// asciiLower lowercases ASCII letters only, so every byte offset into the
// result is the same offset into s.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// appendAfter records, at each occurrence of a keyword (found in lower, so
// case-insensitively), the first non-empty capture group of suffix matched
// right after it: the credential, not the key or scheme that announced it.
// The search resumes after each match, so a value that itself repeats the
// keyword is not rescanned, which keeps the work linear.
func appendAfter(spans []TextSpan, s, lower string, keywords []string, suffix *regexp.Regexp, cat TextCategory, accept func(lower string, at int) bool) []TextSpan {
	for _, kw := range keywords {
		for pos := 0; pos < len(s); {
			i := strings.Index(lower[pos:], kw)
			if i < 0 {
				break
			}
			at := pos + i
			pos = at + len(kw)
			if accept != nil && !accept(lower, at) {
				continue
			}
			m := suffix.FindStringSubmatchIndex(s[pos:])
			if m == nil {
				continue
			}
			for g := 2; g+1 < len(m); g += 2 {
				if m[g] >= 0 && m[g+1] > m[g] {
					spans = append(spans, TextSpan{Start: pos + m[g], End: pos + m[g+1], Category: cat})
					break
				}
			}
			pos += m[1]
		}
	}
	return spans
}

// startsWord accepts a keyword that does not continue a longer word.
func startsWord(lower string, at int) bool {
	return at == 0 || !isASCIIWord(lower[at-1])
}

// followsScheme accepts a "://" with a URL scheme character before it.
func followsScheme(lower string, at int) bool {
	if at == 0 {
		return false
	}
	c := lower[at-1]
	return isASCIIWord(c) || c == '+' || c == '.' || c == '-'
}

func isASCIIWord(c byte) bool {
	return c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}

// identifierRuns returns the maximal runs of bytes an address can be written
// with (hex digits, ':', '.', '-', 'x'), at least minIdentifierRun long. Every
// identifier pattern draws only on these bytes, so no match can cross a run's
// edge, and ordinary prose never reaches a pattern at all.
func identifierRuns(s string) [][2]int {
	var runs [][2]int
	start := -1
	for i := 0; i <= len(s); i++ {
		if i < len(s) && isAddressByte(s[i]) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 && i-start >= minIdentifierRun {
			runs = append(runs, [2]int{start, i})
		}
		start = -1
	}
	return runs
}

func isAddressByte(c byte) bool {
	switch {
	case '0' <= c && c <= '9', 'a' <= c && c <= 'f', 'A' <= c && c <= 'F':
		return true
	default:
		return c == ':' || c == '.' || c == '-' || c == 'x'
	}
}

// appendIdentifiers matches the address patterns in one run, each only if the
// run holds the separators that pattern needs. A timestamp reaches the IPv6
// pattern at most, and a plain word reaches none: a regexp call costs far more
// than counting bytes.
func appendIdentifiers(spans []TextSpan, s string, from, to int) []TextSpan {
	run := s[from:to]
	colons, dots, dashes := strings.Count(run, ":"), strings.Count(run, "."), strings.Count(run, "-")
	if strings.Contains(run, "0x") {
		spans = appendMatches(spans, s, from, to, ieeePattern, TextIEEE, nil)
	}
	if colons >= 7 {
		spans = appendMatches(spans, s, from, to, eui64Pattern, TextIEEE, nil)
	}
	if colons >= 5 || dashes >= 5 {
		spans = appendMatches(spans, s, from, to, macPattern, TextMAC, nil)
	}
	if dots >= 3 {
		spans = appendMatches(spans, s, from, to, ipv4Pattern, TextIPv4, isIPv4)
	}
	if colons >= 2 {
		spans = appendMatches(spans, s, from, to, ipv6Pattern, TextIPv6, isIPv6)
	}
	return spans
}

// appendMatches records each match of re in s[from:to] that passes valid. A
// candidate that fails is retried one byte later rather than skipped whole, so
// "1.999.10.0.0.1" still yields 10.0.0.1. Each retry rescans at most one
// candidate's length, which keeps the scan linear.
func appendMatches(spans []TextSpan, s string, from, to int, re *regexp.Regexp, cat TextCategory, valid func(s string, start, end int) bool) []TextSpan {
	for pos := from; pos < to; {
		loc := re.FindStringIndex(s[pos:to])
		if loc == nil {
			break
		}
		start, end := pos+loc[0], pos+loc[1]
		if valid != nil && !valid(s, start, end) {
			pos = start + 1
			continue
		}
		spans = append(spans, TextSpan{Start: start, End: end, Category: cat})
		pos = end
	}
	return spans
}

// isIPv4 accepts a dotted quad that is an address and not the middle of a
// longer number: "1192.168.1.1" is not 192.168.1.1.
func isIPv4(s string, start, end int) bool {
	if start > 0 && isDigit(s[start-1]) || end < len(s) && isDigit(s[end]) {
		return false
	}
	addr, err := netip.ParseAddr(s[start:end])
	return err == nil && addr.Is4()
}

func isIPv6(s string, start, end int) bool {
	addr, err := netip.ParseAddr(s[start:end])
	return err == nil && addr.Is6()
}

func isDigit(c byte) bool {
	return '0' <= c && c <= '9'
}

// appendEntityIDs records every entity-id-shaped substring, PRIVATE or not.
// A NORMAL one is still recorded, so that a name inside it ("light.kitchen"
// beside an area called Kitchen) yields to the id rather than splitting it.
func appendEntityIDs(spans []TextSpan, s string) []TextSpan {
	for _, m := range entityIDPattern.FindAllStringIndex(s, -1) {
		cat := TextEntityID
		if ClassifyEntity(model.EntityID(s[m[0]:m[1]])) == SensitivityPrivate {
			cat = TextPrivateEntityID
		}
		spans = append(spans, TextSpan{Start: m[0], End: m[1], Category: cat})
	}
	return spans
}

// appendNames records, at each word start, the longest registry name found
// there.
func (c *TextClassifier) appendNames(spans []TextSpan, s string) []TextSpan {
	if len(c.names) == 0 {
		return spans
	}
	prev := ' '
	for i, r := range s {
		atStart := !isWord(prev) || !isWord(r)
		prev = r
		if !atStart {
			continue
		}
		if end, ok := c.nameAt(s, i); ok {
			spans = append(spans, TextSpan{Start: i, End: end, Category: TextRegistryName})
		}
	}
	return spans
}

// nameAt returns the end of the longest name starting at s[i], if one does and
// it ends on a word boundary.
func (c *TextClassifier) nameAt(s string, i int) (int, bool) {
	first, _ := utf8.DecodeRuneInString(s[i:])
	for _, n := range c.byFirst[foldRune(first)] {
		end := i + n
		if end > len(s) || !endsWord(s, end) {
			continue
		}
		if _, ok := c.names[fold(s[i:end])]; ok {
			return end, true
		}
	}
	return 0, false
}

// endsWord reports whether a match may end at s[end]: on a rune boundary, and
// not with a word character on both sides of it.
func endsWord(s string, end int) bool {
	if end == len(s) {
		return true
	}
	if !utf8.RuneStart(s[end]) {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(s[:end])
	next, _ := utf8.DecodeRuneInString(s[end:])
	return !isWord(last) || !isWord(next)
}

func isWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// fold maps s to one spelling per case-insensitive equivalence class.
func fold(s string) string {
	return strings.Map(foldRune, s)
}

// foldRune returns the smallest rune in r's case-folding orbit, a canonical
// representative: "K", "k" and the Kelvin sign all fold to "K".
func foldRune(r rune) rune {
	lowest := r
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		if f < lowest {
			lowest = f
		}
	}
	return lowest
}
