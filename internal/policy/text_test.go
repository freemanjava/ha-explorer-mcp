package policy

import (
	"testing"
)

// secretCategories are D-10-3's "stripped under every profile" set.
var secretCategories = []TextCategory{TextProcessSecret, TextBearer, TextJWT, TextCredentialPair, TextURLUserinfo}

// identifierCategories are D-10-3's "kept under allow, tokenized under mask
// and deny" set, registry names (D-10-7) included.
var identifierCategories = []TextCategory{TextIEEE, TextMAC, TextIPv4, TextIPv6, TextRegistryName}

var allProfiles = []Profile{{Private: HandlingAllow}, {Private: HandlingMask}, {Private: HandlingDeny}}

func TestDecideText_SecretCategories_RedactedUnderEveryProfile(t *testing.T) {
	for _, p := range allProfiles {
		for _, c := range secretCategories {
			if got := p.DecideText(c); got != ActionRedact {
				t.Errorf("%s under %s: got %s, want redacted", c, p.Private, got)
			}
		}
	}
}

func TestDecideText_Identifiers_KeptUnderAllowMaskedOtherwise(t *testing.T) {
	want := map[Handling]Action{HandlingAllow: ActionAllow, HandlingMask: ActionMask, HandlingDeny: ActionMask}
	for _, p := range allProfiles {
		for _, c := range identifierCategories {
			if got := p.DecideText(c); got != want[p.Private] {
				t.Errorf("%s under %s: got %s, want %s", c, p.Private, got, want[p.Private])
			}
		}
	}
}

func TestDecideText_PrivateEntityID_MaskedOnlyUnderDeny(t *testing.T) {
	want := map[Handling]Action{HandlingAllow: ActionAllow, HandlingMask: ActionAllow, HandlingDeny: ActionMask}
	for _, p := range allProfiles {
		if got := p.DecideText(TextPrivateEntityID); got != want[p.Private] {
			t.Errorf("private entity id under %s: got %s, want %s", p.Private, got, want[p.Private])
		}
		if got := p.DecideText(TextEntityID); got != ActionAllow {
			t.Errorf("entity id under %s: got %s, want allowed", p.Private, got)
		}
	}
}

func TestDecideText_UnknownCategory_RedactedFailClosed(t *testing.T) {
	if got := (Profile{Private: HandlingAllow}).DecideText(TextCategory(999)); got != ActionRedact {
		t.Errorf("unknown category: got %s, want redacted", got)
	}
}

func TestTextClassifier_EachShape_ClassifiedWithExactSpan(t *testing.T) {
	c := NewTextClassifier([]string{"Hallway Lamp"})
	cases := []struct {
		text, span string
		want       TextCategory
	}{
		{"auth header Bearer abc.DEF-123_xyz~ sent", "abc.DEF-123_xyz~", TextBearer},
		{"tok eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl end", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl", TextJWT},
		{"login password=hunter2 ok", "hunter2", TextCredentialPair},
		{`{"mqtt_password": "s3cret!"}`, "s3cret!", TextCredentialPair},
		{"cfg api_key: K-77 rest", "K-77", TextCredentialPair},
		{`cfg password="my pass phrase" set`, "my pass phrase", TextCredentialPair},
		{`cut off password="hunter2 tail`, "hunter2 tail", TextCredentialPair},
		{"GET /api/x?access_token=abcdef&y=1", "abcdef", TextCredentialPair},
		{"broker mqtt://user:pa55@broker.local:1883 up", "user:pa55", TextURLUserinfo},
		{"from 192.168.10.5 port", "192.168.10.5", TextIPv4},
		{"from fe80::1c2:3ff:fe4d:5e6f%wlan0", "fe80::1c2:3ff:fe4d:5e6f", TextIPv6},
		{"addr [2001:db8::42]:8123", "2001:db8::42", TextIPv6},
		{"addr:fe80::1c2:3ff:fe4d:5e6f up", "fe80::1c2:3ff:fe4d:5e6f", TextIPv6},
		{"1.999.10.0.0.1 retried", "10.0.0.1", TextIPv4},
		{"mac AA:BB:CC:00:11:22 seen", "AA:BB:CC:00:11:22", TextMAC},
		{"mac aa-bb-cc-00-11-22 seen", "aa-bb-cc-00-11-22", TextMAC},
		{"device 0x00124b001234abcd left", "0x00124b001234abcd", TextIEEE},
		{"eui 00:12:4b:00:12:34:ab:cd left", "00:12:4b:00:12:34:ab:cd", TextIEEE},
		{"state of hallway lamp changed", "hallway lamp", TextRegistryName},
		{"tracker device_tracker.phone_of_someone moved", "device_tracker.phone_of_someone", TextPrivateEntityID},
		{"light light.kitchen on", "light.kitchen", TextEntityID},
	}
	for _, tc := range cases {
		if !hasSpan(tc.text, c.Classify(tc.text), tc.span, tc.want) {
			t.Errorf("%q: no %s span %q in %v", tc.text, tc.want, tc.span, c.Classify(tc.text))
		}
	}
}

func TestTextClassifier_NearMisses_NotClassified(t *testing.T) {
	c := NewTextClassifier([]string{"Hall"})
	cases := []struct {
		text string
		not  TextCategory
	}{
		{"the Hallway is lit", TextRegistryName},    // a name inside a longer word
		{"version 1.2.3 released", TextIPv4},        // three parts, not four
		{"at 12:34:56 the run ended", TextIPv6},     // a clock time
		{"tokens: 5 used", TextCredentialPair},      // a key that only starts like one
		{"value 0x00124b00 short", TextIEEE},        // too few digits
		{"999.168.1.1 is not an address", TextIPv4}, // octet out of range
		{"id 1192.168.1.1 is a number", TextIPv4},   // part of a longer number
	}
	for _, tc := range cases {
		for _, sp := range c.Classify(tc.text) {
			if sp.Category == tc.not {
				t.Errorf("%q: unexpected %s span %q", tc.text, tc.not, tc.text[sp.Start:sp.End])
			}
		}
	}
}

func TestTextClassifier_EmptyAndBlankNames_Ignored(t *testing.T) {
	c := NewTextClassifier([]string{"", "   "})
	for _, sp := range c.Classify("a   b") {
		if sp.Category == TextRegistryName {
			t.Errorf("a blank name matched: %v", sp)
		}
	}
}

func TestTextClassifier_NilClassifier_StillFindsShapes(t *testing.T) {
	var c *TextClassifier
	if !hasSpan("x password=p y", c.Classify("x password=p y"), "p", TextCredentialPair) {
		t.Error("a nil classifier must still classify shapes; only names need the set")
	}
}

func hasSpan(text string, spans []TextSpan, want string, cat TextCategory) bool {
	for _, sp := range spans {
		if sp.Category == cat && text[sp.Start:sp.End] == want {
			return true
		}
	}
	return false
}

// D-10-9's floor: a one-rune name and a name with no letter in it would mask
// ordinary text ("retry 1 of 3"), so they are dropped. Two-rune names stay.
func TestNewTextClassifier_Floor_DropsTrivialNames(t *testing.T) {
	c := NewTextClassifier([]string{"1", "12", "a", "#3", "TV", "李明"})
	for _, text := range []string{"retry 1 of 3", "a 12 #3 done"} {
		for _, sp := range c.Classify(text) {
			if sp.Category == TextRegistryName {
				t.Errorf("%q: floor name matched %q", text, text[sp.Start:sp.End])
			}
		}
	}
	if spans := c.Classify("the TV is on"); len(spans) != 1 || spans[0].Category != TextRegistryName {
		t.Errorf("two-rune name TV: spans = %v, want 1", spans)
	}
	if spans := c.Classify("李明 logged in"); len(spans) != 1 {
		t.Errorf("two-rune CJK name: spans = %v, want 1", spans)
	}
}
