package mqtt

import (
	"fmt"
	"strings"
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

// deviceSubscriptions builds the two filters Device sends from the validated
// base topic and one name, which must be exactly one topic level.
func deviceSubscriptions(base, device string) ([]subscription, error) {
	const availabilitySuffix = "/availability"
	if device == "" || strings.ContainsAny(device, "+#/\x00") || !utf8.ValidString(device) {
		return nil, ErrInvalidDeviceName
	}
	state := base + "/" + device
	if len(state)+len(availabilitySuffix) > maxStringBytes {
		return nil, ErrInvalidDeviceName
	}
	return []subscription{
		{topic: state, kind: KindState},
		{topic: state + availabilitySuffix, kind: KindAvailability},
	}, nil
}
