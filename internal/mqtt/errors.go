package mqtt

import (
	"errors"
	"fmt"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
)

// The broker is not Home Assistant, but the answers a tool gives about it are
// the same three the rest of the server gives: "absent", "cannot check",
// "refused". So each error here wraps the internal/ha sentinel that the MCP
// layer already classifies, rather than inventing a parallel set it would have
// to learn (CLAUDE.md, Error Handling).
var (
	// ErrInvalidConfig indicates the broker options cannot be used: no
	// address, a base topic outside the P10-01 grammar, or a password without
	// a username (MQTT 3.1.1 §3.1.2.9). It is a start-up error, not a
	// per-request answer.
	ErrInvalidConfig = errors.New("mqtt: invalid configuration")

	// ErrInvalidDeviceName indicates a device name that cannot be addressed as
	// exactly one topic level: empty, containing '+', '#', '/' or NUL, or not
	// valid UTF-8. The design notes answer a real Zigbee2MQTT name with '/' as
	// unsupported, with this reason, rather than widening the topic.
	ErrInvalidDeviceName = fmt.Errorf("%w: mqtt: device name is not exactly one topic level (empty, or contains '+', '#', '/' or NUL)", ha.ErrUnsupported)

	// ErrRefused indicates the broker refused this client: a CONNACK return
	// code, or a SUBACK failure for a filter the ACL does not grant. The
	// wrapped reason is one of a fixed set of strings, never the credential.
	ErrRefused = fmt.Errorf("%w: mqtt: broker refused", ha.ErrUnsupported)

	// ErrProtocol indicates the broker sent something this subscriber does not
	// accept: a packet type outside {CONNACK, SUBACK, PUBLISH, PINGRESP}, a
	// PUBLISH at QoS > 0 (there is no PUBACK to send), a topic that was not
	// subscribed, or a malformed field. The connection is closed on it.
	ErrProtocol = fmt.Errorf("%w: mqtt: protocol violation", ha.ErrUnexpectedMessage)

	// ErrPacketTooLarge indicates an inbound packet declared a remaining
	// length above the cap. It is refused from the header alone, before any
	// buffer for the body is allocated.
	ErrPacketTooLarge = fmt.Errorf("%w: mqtt: packet exceeds size limit", ha.ErrResponseTooLarge)

	// errServerUnavailable is CONNACK code 3: the broker answered, but its
	// MQTT service is down. Transient, so the caller may retry.
	errServerUnavailable = fmt.Errorf("%w: mqtt: broker reports its service unavailable", ha.ErrUpstreamUnavailable)

	// errNotEncodable is a programmer error: frame was asked for a packet type
	// outside the encodable set. No caller can reach it; it exists so the
	// table is enforced by code, not by convention.
	errNotEncodable = errors.New("mqtt: packet type is not encodable by this subscriber")
)

func protocolError(what string) error {
	return fmt.Errorf("%w: %s", ErrProtocol, what)
}
