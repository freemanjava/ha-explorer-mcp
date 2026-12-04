package redact

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/freemanjava/ha-explorer-mcp/internal/policy"
)

// MaxTextBytes bounds what one Scrub call reads. It bounds the scan, not the
// output, which the calling tool caps with the rest of its response. 128 KiB
// matches the request body cap (internal/mcp/transport_http.go) and is roughly
// nine times the largest log answer P10-02 observed: Supervisor's default 100
// lines, 14.6 KB (docs/research/2026-12-03-extended-read-sources.md).
const MaxTextBytes = 128 << 10

// textTokenBytes is how much of the HMAC a mask token shows: 48 bits, so two
// distinct values in one installation sharing a token is negligible, and short
// enough to read in a log line.
const textTokenBytes = 6

// ansiPattern matches terminal escape sequences (CSI and two-byte escapes) and
// any stray ESC. P10-02 saw ANSI colour in core and supervisor logs, and a
// colour code inside an address or a secret would hide it from every pattern.
var ansiPattern = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|[@-Z\\-_])?`)

// TextReport records what one Scrub call changed.
type TextReport struct {
	// Counts is the number of replacements per category. A category with
	// none is absent; kept identifiers are not counted.
	Counts map[policy.TextCategory]int
	// Truncated says the input exceeded MaxTextBytes and its tail was dropped.
	Truncated bool
}

// TextScrubber applies internal/policy's free-text decisions (D-10-3). It
// strips secrets under every profile and turns identifiers into mask tokens
// under mask and deny.
//
// Unlike Redactor's per-response tokens, its tokens are stable for the life of
// the process: D-10-3 wants the same device to correlate across log lines,
// calls and tools. They are an HMAC under a key drawn once at construction, so
// no table grows with the input, two processes mint different tokens, and a
// token cannot be reversed by enumerating the address space without the key.
//
// One TextScrubber serves the whole process and is safe for concurrent use: it
// holds no state after construction.
type TextScrubber struct {
	profile policy.Profile
	secrets []string
	key     []byte
}

// NewTextScrubber returns the process's scrubber. Secrets are this process's
// own secret values (SUPERVISOR_TOKEN, http_secret, the broker password),
// stripped by exact value wherever they appear. Empty ones are ignored, since
// a zero-length secret would match everywhere.
func NewTextScrubber(profile policy.Profile, secrets ...string) *TextScrubber {
	kept := make([]string, 0, len(secrets))
	for _, s := range secrets {
		if s != "" {
			kept = append(kept, s)
		}
	}
	return &TextScrubber{profile: profile, secrets: kept, key: []byte(rand.Text())}
}

// Scrub returns text with the profile applied, and what it changed. names
// carries the registry name set (D-10-7); nil knows no names. The result is
// valid UTF-8 whatever the input was.
func (s *TextScrubber) Scrub(text string, names *policy.TextClassifier) (string, TextReport) {
	capped, truncated := capText(text)
	clean := strings.ToValidUTF8(ansiPattern.ReplaceAllString(capped, ""), "�")

	spans := append(s.secretSpans(clean), names.Classify(clean)...)
	edits := s.resolve(len(clean), spans)

	report := TextReport{Counts: map[policy.TextCategory]int{}, Truncated: truncated}
	var out strings.Builder
	out.Grow(len(clean))
	last := 0
	for _, e := range edits {
		out.WriteString(clean[last:e.Start])
		out.WriteString(s.replacement(e, clean[e.Start:e.End]))
		report.Counts[e.Category]++
		last = e.End
	}
	out.WriteString(clean[last:])
	return out.String(), report
}

// capText cuts text to MaxTextBytes, back to the last line break or, failing
// that, the last whitespace. A cut inside a word could leave the head of a
// secret behind, a prefix no pattern and no exact match recognizes. With no
// whitespace to cut at, nothing is kept: fail closed.
func capText(text string) (string, bool) {
	if len(text) <= MaxTextBytes {
		return text, false
	}
	head := text[:MaxTextBytes]
	cut := strings.LastIndexByte(head, '\n')
	if cut < 0 {
		cut = strings.LastIndexFunc(head, unicode.IsSpace)
	}
	if cut < 0 {
		return "", true
	}
	return head[:cut+1], true
}

// secretSpans finds every occurrence of every process secret.
func (s *TextScrubber) secretSpans(text string) []policy.TextSpan {
	var spans []policy.TextSpan
	for _, secret := range s.secrets {
		for pos := 0; ; {
			i := strings.Index(text[pos:], secret)
			if i < 0 {
				break
			}
			start := pos + i
			spans = append(spans, policy.TextSpan{Start: start, End: start + len(secret), Category: policy.TextProcessSecret})
			pos = start + 1
		}
	}
	return spans
}

// edit is one span that will be rewritten.
type edit struct {
	policy.TextSpan
	action policy.Action
}

// resolve picks which spans are rewritten. Redacted spans are merged into
// their union first, so overlapping secrets leave no byte of either behind.
// The rest claim bytes by rank, then position, then length, and a span whose
// bytes are already claimed is dropped. A kept span still claims its bytes:
// that is how an entity id keeps a name inside it from being split out.
func (s *TextScrubber) resolve(n int, spans []policy.TextSpan) []edit {
	var redacted, others []edit
	for _, sp := range spans {
		e := edit{TextSpan: sp, action: s.profile.DecideText(sp.Category)}
		if e.action == policy.ActionRedact {
			redacted = append(redacted, e)
		} else {
			others = append(others, e)
		}
	}

	edits := mergeOverlaps(redacted)
	claimed := make([]bool, n)
	for _, e := range edits {
		claim(claimed, e.TextSpan)
	}

	slices.SortFunc(others, func(a, b edit) int {
		if d := a.Category.Rank() - b.Category.Rank(); d != 0 {
			return d
		}
		if a.Start != b.Start {
			return a.Start - b.Start
		}
		if d := (b.End - b.Start) - (a.End - a.Start); d != 0 {
			return d
		}
		return int(a.Category) - int(b.Category)
	})
	for _, e := range others {
		if slices.Contains(claimed[e.Start:e.End], true) {
			continue
		}
		claim(claimed, e.TextSpan)
		if e.action == policy.ActionMask {
			edits = append(edits, e)
		}
	}

	slices.SortFunc(edits, func(a, b edit) int { return a.Start - b.Start })
	return edits
}

// mergeOverlaps returns the union of overlapping spans, each region named for
// the first span in it.
func mergeOverlaps(in []edit) []edit {
	slices.SortFunc(in, func(a, b edit) int { return a.Start - b.Start })
	var out []edit
	for _, e := range in {
		if k := len(out) - 1; k >= 0 && e.Start < out[k].End {
			out[k].End = max(out[k].End, e.End)
			continue
		}
		out = append(out, e)
	}
	return out
}

func claim(claimed []bool, sp policy.TextSpan) {
	for i := sp.Start; i < sp.End; i++ {
		claimed[i] = true
	}
}

// replacement is what one edited span becomes.
func (s *TextScrubber) replacement(e edit, value string) string {
	if e.action == policy.ActionRedact {
		return RedactedPlaceholder
	}
	return s.token(e.Category, value)
}

// token is the process-stable mask token for a value. The canonical spelling
// goes into the HMAC, so 0x00124B… and 00:12:4b:… are one device and
// "Hallway Lamp" and "hallway lamp" one name.
func (s *TextScrubber) token(cat policy.TextCategory, value string) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(cat.String()))
	mac.Write([]byte{0})
	mac.Write([]byte(canonical(cat, value)))
	return maskedPrefix + cat.String() + "_" + hex.EncodeToString(mac.Sum(nil)[:textTokenBytes]) + "]"
}

// canonical normalizes a value's spelling within its category. It only
// normalizes; policy decided the category.
func canonical(cat policy.TextCategory, value string) string {
	switch cat {
	case policy.TextIPv4, policy.TextIPv6:
		if addr, err := netip.ParseAddr(value); err == nil {
			return addr.String()
		}
		return strings.ToLower(value)
	case policy.TextMAC:
		return strings.ReplaceAll(strings.ToLower(value), "-", ":")
	case policy.TextIEEE:
		return strings.ReplaceAll(strings.TrimPrefix(strings.ToLower(value), "0x"), ":", "")
	case policy.TextRegistryName:
		return strings.ToLower(value)
	default:
		return value
	}
}
