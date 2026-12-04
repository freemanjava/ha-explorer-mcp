package mqtt

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxStringBytes is the §1.5.3 ceiling on any MQTT string, topics included.
const maxStringBytes = 65535

// Kind says which of the three subscribed topics a message came from, so a
// caller never parses a topic string to find out.
type Kind int

const (
	// KindBridgeDevices is `<base>/bridge/devices`: Zigbee2MQTT's device list.
	KindBridgeDevices Kind = iota + 1
	// KindState is `<base>/<device>`: the device's last reported state.
	KindState
	// KindAvailability is `<base>/<device>/availability`.
	KindAvailability
)

// subscription is one exact topic filter and the kind its messages carry.
// Filters are exact topics, never patterns: '+' and '#' are refused in every
// part a filter is built from.
type subscription struct {
	topic string
	kind  Kind
}

// ValidateBaseTopic checks the P10-01 grammar: one or more '/'-separated
// levels, each non-empty, none containing '+', '#' or NUL, valid UTF-8, the
// first not starting with '$' (broker-internal topics such as $SYS).
func ValidateBaseTopic(base string) error {
	if base == "" || len(base) > maxStringBytes || !utf8.ValidString(base) {
		return fmt.Errorf("%w: base topic is empty, too long, or not UTF-8", ErrInvalidConfig)
	}
	if strings.HasPrefix(base, "$") {
		return fmt.Errorf("%w: base topic starts with '$'", ErrInvalidConfig)
	}
	for _, level := range strings.Split(base, "/") {
		if level == "" || strings.ContainsAny(level, "+#\x00") {
			return fmt.Errorf("%w: base topic has an empty level or contains '+', '#' or NUL", ErrInvalidConfig)
		}
	}
	return nil
}

// bridgeDevicesSubscription is the one filter Devices sends.
func bridgeDevicesSubscription(base string) []subscription {
	return []subscription{{topic: base + "/bridge/devices", kind: KindBridgeDevices}}
}

// deviceRenameHint ends every refusal reason: the name is the only thing the
// caller can change, and it is changed in Zigbee2MQTT, never here.
const deviceRenameHint = "renaming the device in Zigbee2MQTT makes it readable"

// RefuseDeviceName builds the refusal for one failed rule of D-10-12. The
// reason names the rule and never the name, which is data (rule 6).
func RefuseDeviceName(rule string) error {
	return fmt.Errorf("%w: %s; %s", ErrInvalidDeviceName, rule, deviceRenameHint)
}

// ValidateDeviceName applies D-10-12 rules 2 and 3 to a Zigbee2MQTT friendly
// name: the grammar, then the levels that would put an exact filter on a topic
// belonging to something else (`bridge/...`, command topics, another device's
// availability). It is the one copy of those rules: the tool calls it before
// the broker is contacted and deviceSubscriptions calls it again, so the lock
// holds for any caller. Rule 4 (overlap with another listed device) needs the
// device list and lives with the lookup.
func ValidateDeviceName(name string) error {
	if name == "" || len(name) > maxStringBytes || !utf8.ValidString(name) {
		return RefuseDeviceName("the device name is empty, too long, or not UTF-8")
	}
	if strings.ContainsAny(name, "+#\x00") || strings.ContainsFunc(name, unicode.IsControl) {
		return RefuseDeviceName("the device name contains '+', '#', NUL or a control character")
	}
	levels := strings.Split(name, "/")
	for _, level := range levels {
		if level == "" {
			return RefuseDeviceName("the device name has an empty topic level (leading, trailing or doubled '/')")
		}
	}
	// ASCII case-insensitive on purpose: over-refusing is the safe error, and
	// the check does not depend on how a regex flag folds Unicode.
	if equalFoldASCII(levels[0], "bridge") {
		return RefuseDeviceName("the device name starts with the reserved level 'bridge'")
	}
	for _, level := range levels[1:] {
		if equalFoldASCII(level, "set") || equalFoldASCII(level, "get") {
			return RefuseDeviceName("the device name has a later level 'set' or 'get', which Zigbee2MQTT reads as a command topic")
		}
	}
	if len(levels) > 1 && equalFoldASCII(levels[len(levels)-1], "availability") {
		return RefuseDeviceName("the device name ends in 'availability', another entity's availability topic")
	}
	return nil
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// deviceSubscriptions builds the two filters Device sends from the validated
// base topic and one name that ValidateDeviceName accepts. The name may span
// levels (D-10-12); both filters stay exact, under the base, with no wildcard.
func deviceSubscriptions(base, device string) ([]subscription, error) {
	const availabilitySuffix = "/availability"
	if err := ValidateDeviceName(device); err != nil {
		return nil, err
	}
	state := base + "/" + device
	if len(state)+len(availabilitySuffix) > maxStringBytes {
		return nil, RefuseDeviceName("the device name makes the topic too long")
	}
	return []subscription{
		{topic: state, kind: KindState},
		{topic: state + availabilitySuffix, kind: KindAvailability},
	}, nil
}
