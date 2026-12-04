package mqtt

import (
	"encoding/binary"
	"fmt"
	"io"
)

// MQTT 3.1.1 control packet types (§2.2.1). The full set is named so the
// decoder can refuse the others by name; which of them can be *sent* is decided
// by encodable alone.
const (
	packetConnect     byte = 1
	packetConnack     byte = 2
	packetPublish     byte = 3
	packetSubscribe   byte = 8
	packetSuback      byte = 9
	packetPingreq     byte = 12
	packetPingresp    byte = 13
	packetDisconnect  byte = 14
	subscribeFlags    byte = 0x02 // §3.8.1: reserved bits of SUBSCRIBE are 0010
	subscribePacketID      = 1    // one SUBSCRIBE per connection, so one id
)

// encodable is the P10-01 table, enforced: the only packet types this binary
// can put on the wire. PUBLISH is absent by design (D-10-5) — one publish to
// `<base>/<device>/set` switches a light — and so is PUBACK, which a QoS 1
// subscription would need. A test asserts this set and every call site.
var encodable = map[byte]bool{
	packetConnect:    true,
	packetSubscribe:  true,
	packetPingreq:    true,
	packetDisconnect: true,
}

// frame prefixes body with the fixed header of typ. It refuses any type
// outside encodable, so a packet the table does not list cannot be built even
// by mistake.
func frame(typ byte, body []byte) ([]byte, error) {
	if !encodable[typ] {
		return nil, fmt.Errorf("%w: type %d", errNotEncodable, typ)
	}
	first := typ << 4
	if typ == packetSubscribe {
		first |= subscribeFlags
	}
	out := append(make([]byte, 0, 5+len(body)), first)
	out = appendRemainingLength(out, len(body))
	return append(out, body...), nil
}

// appendRemainingLength writes n in the §2.2.3 variable-length encoding. Every
// body this package builds is far below the 268,435,455 maximum.
func appendRemainingLength(out []byte, n int) []byte {
	for {
		b := byte(n % 128)
		n /= 128
		if n > 0 {
			b |= 0x80
		}
		out = append(out, b)
		if n == 0 {
			return out
		}
	}
}

// appendString writes a §1.5.3 UTF-8 string. Callers have already bounded s to
// 65,535 bytes (validated config and topics).
func appendString(out []byte, s string) []byte {
	out = binary.BigEndian.AppendUint16(out, uint16(len(s)))
	return append(out, s...)
}

// connectBody builds the CONNECT variable header and payload (§3.1). Protocol
// level 4, clean session 1, and no Will: a Will is a message the broker
// publishes on the client's behalf, so its flag, QoS and retain bits stay 0.
func connectBody(clientID, username, password string, keepAliveSeconds uint16) []byte {
	const cleanSession, usernameFlag, passwordFlag = 0x02, 0x80, 0x40
	flags := byte(cleanSession)
	if username != "" {
		flags |= usernameFlag
	}
	if password != "" {
		flags |= passwordFlag
	}
	out := appendString(nil, "MQTT")
	out = append(out, 4, flags)
	out = binary.BigEndian.AppendUint16(out, keepAliveSeconds)
	out = appendString(out, clientID)
	if username != "" {
		out = appendString(out, username)
	}
	if password != "" {
		out = appendString(out, password)
	}
	return out
}

// subscribeBody builds a SUBSCRIBE (§3.8) requesting QoS 0 for every filter:
// a QoS 0 delivery needs no acknowledgement, so nothing beyond the four
// encodable types is ever owed to the broker.
func subscribeBody(filters []string) []byte {
	out := binary.BigEndian.AppendUint16(nil, subscribePacketID)
	for _, f := range filters {
		out = appendString(out, f)
		out = append(out, 0)
	}
	return out
}

// packet is one decoded inbound packet.
type packet struct {
	typ, flags byte
	body       []byte
}

type byteReader interface {
	io.Reader
	io.ByteReader
}

// readRest reads the remainder of a packet whose first byte has been read. The
// type, flags and declared length are all checked before a body buffer is
// allocated: a type outside the decoded set, or a length above maxPacket or
// wrong for the type, never costs more than the header bytes.
func readRest(r byteReader, first byte, maxPacket int) (packet, error) {
	p := packet{typ: first >> 4, flags: first & 0x0f}
	if err := checkFlags(p); err != nil {
		return packet{}, err
	}
	n, err := readRemainingLength(r)
	if err != nil {
		return packet{}, err
	}
	if n > maxPacket {
		return packet{}, ErrPacketTooLarge
	}
	if err := checkLength(p.typ, n); err != nil {
		return packet{}, err
	}
	p.body = make([]byte, n)
	if _, err := io.ReadFull(r, p.body); err != nil {
		return packet{}, err
	}
	return p, nil
}

// checkFlags refuses types outside the decoded set and reserved flag bits. A
// PUBLISH above QoS 0 is refused here: acknowledging it would need PUBACK,
// which is not encodable.
func checkFlags(p packet) error {
	switch p.typ {
	case packetConnack, packetSuback, packetPingresp:
		if p.flags != 0 {
			return protocolError(fmt.Sprintf("reserved flags set on packet type %d", p.typ))
		}
		return nil
	case packetPublish:
		const dup, qosMask = 0x08, 0x06
		if p.flags&qosMask != 0 {
			return protocolError("PUBLISH above QoS 0")
		}
		if p.flags&dup != 0 {
			return protocolError("DUP set on a QoS 0 PUBLISH")
		}
		return nil
	default:
		return protocolError(fmt.Sprintf("packet type %d is not one a subscriber receives", p.typ))
	}
}

// checkLength bounds the declared length by what the type can carry.
func checkLength(typ byte, n int) error {
	ok := true
	switch typ {
	case packetConnack:
		ok = n == 2
	case packetPingresp:
		ok = n == 0
	case packetSuback:
		ok = n >= 3
	case packetPublish:
		ok = n >= 2
	}
	if !ok {
		return protocolError(fmt.Sprintf("remaining length %d is wrong for packet type %d", n, typ))
	}
	return nil
}

// readRemainingLength decodes §2.2.3: at most four bytes.
func readRemainingLength(r io.ByteReader) (int, error) {
	n, mult := 0, 1
	for range 4 {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		n += int(b&0x7f) * mult
		if b&0x80 == 0 {
			return n, nil
		}
		mult *= 128
	}
	return 0, protocolError("remaining length longer than four bytes")
}

// published is a decoded PUBLISH.
type published struct {
	topic, payload string
	retained       bool
}

// decodePublish reads a QoS 0 PUBLISH (§3.3): topic, then payload. QoS 0
// carries no packet identifier.
func decodePublish(p packet) (published, error) {
	n := int(binary.BigEndian.Uint16(p.body))
	if 2+n > len(p.body) {
		return published{}, protocolError("PUBLISH topic runs past the packet")
	}
	return published{
		topic:    string(p.body[2 : 2+n]),
		payload:  string(p.body[2+n:]),
		retained: p.flags&0x01 != 0,
	}, nil
}

// connackReasons are the §3.2.2.3 refusals, as fixed strings: an error built
// from them carries no broker text and no credential.
var connackReasons = map[byte]string{
	1: "broker does not accept MQTT 3.1.1 (protocol level 4)",
	2: "broker rejected the client identifier",
	4: "broker rejected the username or password",
	5: "broker says this user is not authorized to connect",
}

// connackServerUnavailable (§3.2.2.3 code 3) is the broker being up but its
// MQTT service not — a transient outage, so upstream-unavailable, not a refusal.
const connackServerUnavailable = 3

// decodeConnack checks a CONNACK. With clean session 1 the broker must report
// no stored session (§3.2.2.2).
func decodeConnack(p packet) error {
	if p.body[0] != 0 {
		return protocolError("CONNACK reports a session for a clean-session connect")
	}
	rc := p.body[1]
	if rc == 0 {
		return nil
	}
	if rc == connackServerUnavailable {
		return errServerUnavailable
	}
	if reason, ok := connackReasons[rc]; ok {
		return fmt.Errorf("%w: %s", ErrRefused, reason)
	}
	return protocolError(fmt.Sprintf("CONNACK return code %d", rc))
}

// decodeSuback checks a SUBACK against the filters asked for (§3.9). QoS 0 was
// requested, so 0x00 is the only grant; 0x80 is the broker's ACL refusing.
func decodeSuback(p packet, filters int) error {
	if binary.BigEndian.Uint16(p.body) != subscribePacketID {
		return protocolError("SUBACK for a packet id that was not sent")
	}
	codes := p.body[2:]
	if len(codes) != filters {
		return protocolError(fmt.Sprintf("SUBACK has %d return codes for %d filters", len(codes), filters))
	}
	for _, c := range codes {
		switch c {
		case 0x00:
		case 0x80:
			return fmt.Errorf("%w: broker refused the subscription; the user's ACL must grant read on the base topic", ErrRefused)
		default:
			return protocolError(fmt.Sprintf("SUBACK return code %#x for a QoS 0 request", c))
		}
	}
	return nil
}
