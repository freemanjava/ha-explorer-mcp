// Package mqtt is a read-only MQTT 3.1.1 subscriber subset for Zigbee2MQTT
// evidence (phase 10, D-10-5). It can encode CONNECT, SUBSCRIBE, PINGREQ and
// DISCONNECT and nothing else, and it decodes CONNACK, SUBACK, PUBLISH and
// PINGRESP; any other packet is a protocol error that closes the connection.
// There is no PUBLISH encoder in the binary: read-only is a property of what
// is linked in (ADR-008). The broker adds no second lock: the Mosquitto App
// grants every login every topic (D-10-13).
//
// It hand-rolls the wire format on purpose. CLAUDE.md's "never hand-roll the
// wire protocol" is about MCP; any general MQTT client links a Publish method,
// and one publish to `<base>/<device>/set` switches a light.
package mqtt

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
)

// Bounds on one read. Starting values, not measurements: P10-12 measures on
// the Pi and replaces them, citing its note (doc §26).
const (
	// KeepAlive is announced in CONNECT; a PINGREQ goes out after half of it
	// without a write, so a long listen window is not dropped by the broker.
	KeepAlive = 30 * time.Second
	// HandshakeTimeout bounds dialing, CONNECT→CONNACK and SUBSCRIBE→SUBACK.
	HandshakeTimeout = 5 * time.Second
	// RetainedWait is how long a retained-only read waits after SUBACK. MQTT
	// has no end-of-retained marker; a broker sends retained messages right
	// after SUBACK, so on a LAN this is generous. A read whose every topic
	// has delivered its retained message stops sooner.
	RetainedWait = time.Second
	// MaxListen caps a live window (D-10-4's listen_seconds cap is the tool's).
	// 30 s is the owner's choice (2026-12-04, F-67): a person who triggers the
	// device by hand needs room to do it, and the live budget class's 40 s
	// deadline outlasts it (docs/research/2026-12-04-extended-read-on-pi.md).
	MaxListen = 30 * time.Second
	// MaxMessages caps messages per read; a read that hits it is Truncated.
	MaxMessages = 100
	// MaxReadBytes caps payload bytes per read. bridge/devices carries every
	// device's definition and is the largest message expected; 2 MiB is a
	// guess at a large network until P10-12 measures one.
	MaxReadBytes = 2 << 20
	// MaxPacketBytes caps any one inbound packet, checked from its header
	// before the body is allocated: one payload of MaxReadBytes plus its topic.
	MaxPacketBytes = MaxReadBytes + 64<<10
)

// clientIDPrefix plus a random suffix per connection, never configurable: a
// reused id makes the broker drop the other client, Zigbee2MQTT included
// (P10-01). Prefix and 10 hex digits make 23 bytes, the length every 3.1.1
// broker must accept (§3.1.3.1).
const clientIDPrefix = "ha-inspector-"

type limits struct {
	keepAlive, handshake, retainedWait, maxListen time.Duration
	maxMessages, maxReadBytes, maxPacket          int
}

var defaultLimits = limits{
	keepAlive:    KeepAlive,
	handshake:    HandshakeTimeout,
	retainedWait: RetainedWait,
	maxListen:    MaxListen,
	maxMessages:  MaxMessages,
	maxReadBytes: MaxReadBytes,
	maxPacket:    MaxPacketBytes,
}

// Message is one PUBLISH as received. Payload is raw broker data — untrusted
// (rule 6); scrubbing it is the tool's job (P10-11).
type Message struct {
	Kind     Kind
	Topic    string
	Payload  string
	Retained bool
}

// Result is one bounded read. Messages is non-nil: empty means the broker held
// nothing for these topics, never "could not check" — that is an error.
// Truncated means a cap or the end of the window cut the read short.
type Result struct {
	Messages  []Message
	Truncated bool
}

// MessageReader is the read surface get_mqtt_messages depends on. It takes a
// device name, never a topic or pattern; the topics are built here.
type MessageReader interface {
	// Devices returns the retained `<base>/bridge/devices` message.
	Devices(ctx context.Context) (Result, error)
	// Device returns the retained state and availability of one device, then
	// listens for live messages for up to listen (clamped to MaxListen); 0
	// reads retained messages only.
	Device(ctx context.Context, device string, listen time.Duration) (Result, error)
}

// Config is the broker connection (D-10-8: App options only, never
// Supervisor's /services/mqtt).
type Config struct {
	Addr      string // host:port
	Username  string
	Password  string
	BaseTopic string
}

// Client implements MessageReader. Each read is its own short connection:
// nothing is held open between tool calls.
type Client struct {
	cfg    Config
	limits limits
}

var _ MessageReader = (*Client)(nil)

// NewClient validates cfg and returns a client. It does not connect.
func NewClient(cfg Config) (*Client, error) {
	if cfg.Addr == "" {
		return nil, fmt.Errorf("%w: no broker address", ErrInvalidConfig)
	}
	if err := ValidateBaseTopic(cfg.BaseTopic); err != nil {
		return nil, err
	}
	if cfg.Password != "" && cfg.Username == "" {
		return nil, fmt.Errorf("%w: a password needs a username", ErrInvalidConfig)
	}
	if len(cfg.Username) > maxStringBytes || len(cfg.Password) > maxStringBytes {
		return nil, fmt.Errorf("%w: username or password over 65535 bytes", ErrInvalidConfig)
	}
	return &Client{cfg: cfg, limits: defaultLimits}, nil
}

// Devices implements MessageReader.
func (c *Client) Devices(ctx context.Context) (Result, error) {
	return c.read(ctx, bridgeDevicesSubscription(c.cfg.BaseTopic), 0)
}

// Device implements MessageReader. An invalid name is refused before any
// connection is made.
func (c *Client) Device(ctx context.Context, device string, listen time.Duration) (Result, error) {
	subs, err := deviceSubscriptions(c.cfg.BaseTopic, device)
	if err != nil {
		return Result{}, err
	}
	return c.read(ctx, subs, listen)
}

func (c *Client) read(ctx context.Context, subs []subscription, listen time.Duration) (Result, error) {
	window := c.limits.retainedWait
	if listen > 0 {
		window = min(listen, c.limits.maxListen)
	}
	conn, err := c.dial(ctx)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = conn.Close() }()
	// The caller's cancellation or deadline closes the connection, which
	// unblocks a read or write at once; a read deadline set from ctx could be
	// overwritten by the loop's own window deadlines.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	s := &session{ctx: ctx, conn: conn, r: bufio.NewReader(conn), limits: c.limits}
	if err := s.connect(c.cfg); err != nil {
		return Result{}, err
	}
	if err := s.writePacket(packetSubscribe, subscribeBody(topics(subs))); err != nil {
		return Result{}, err
	}
	res, err := s.collect(subs, window, listen <= 0)
	if err != nil {
		// A protocol violation, like every other failure, closes the
		// connection without DISCONNECT (§4.8).
		return Result{}, err
	}
	s.disconnect()
	return res, nil
}

func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	d := net.Dialer{Timeout: c.limits.handshake}
	conn, err := d.DialContext(ctx, "tcp", c.cfg.Addr)
	if err != nil {
		if ctxErr := callerError(ctx); ctxErr != nil {
			return nil, ctxErr
		}
		// The dial error names the address; the answer does not need it.
		return nil, fmt.Errorf("%w: mqtt: broker unreachable", ha.ErrUpstreamUnavailable)
	}
	return conn, nil
}

func topics(subs []subscription) []string {
	out := make([]string, len(subs))
	for i, s := range subs {
		out[i] = s.topic
	}
	return out
}

// session is one connection's state. It is used by one goroutine only — the
// read loop also sends PINGREQ — so there is exactly one writer.
type session struct {
	ctx       context.Context
	conn      net.Conn
	r         *bufio.Reader
	limits    limits
	connected bool // CONNACK accepted; PINGREQ allowed from here on
	lastWrite time.Time
}

func (s *session) connect(cfg Config) error {
	body := connectBody(newClientID(), cfg.Username, cfg.Password, keepAliveSeconds(s.limits.keepAlive))
	if err := s.writePacket(packetConnect, body); err != nil {
		return err
	}
	p, state, err := s.next(time.Now().Add(s.limits.handshake))
	if err != nil {
		return err
	}
	if state != gotPacket {
		return fmt.Errorf("%w: mqtt: broker did not answer CONNECT in time", ha.ErrUpstreamUnavailable)
	}
	if p.typ != packetConnack {
		return protocolError("first packet is not CONNACK")
	}
	if err := decodeConnack(p); err != nil {
		return err
	}
	s.connected = true
	return nil
}

// collect reads until SUBACK, then until the window ends, a cap is hit, or —
// for a retained-only read — every topic has delivered its retained message.
func (s *session) collect(subs []subscription, window time.Duration, retainedOnly bool) (Result, error) {
	kinds := make(map[string]Kind, len(subs))
	for _, sub := range subs {
		kinds[sub.topic] = sub.kind
	}
	res := Result{Messages: []Message{}}
	retained := map[string]bool{}
	payloadBytes := 0
	subacked := false
	end := time.Now().Add(s.limits.handshake)
	for {
		if subacked && retainedOnly && len(retained) == len(subs) {
			return res, nil
		}
		p, state, err := s.next(end)
		if err != nil {
			return Result{}, err
		}
		if state != gotPacket {
			if !subacked {
				return Result{}, fmt.Errorf("%w: mqtt: broker did not answer SUBSCRIBE in time", ha.ErrUpstreamUnavailable)
			}
			res.Truncated = state == windowCut
			return res, nil
		}
		switch p.typ {
		case packetSuback:
			if subacked {
				return Result{}, protocolError("second SUBACK")
			}
			if err := decodeSuback(p, len(subs)); err != nil {
				return Result{}, err
			}
			subacked = true
			end = time.Now().Add(window)
		case packetPublish:
			m, err := decodePublish(p)
			if err != nil {
				return Result{}, err
			}
			kind, ok := kinds[m.topic]
			if !ok {
				return Result{}, protocolError("PUBLISH on a topic that was not subscribed")
			}
			if len(res.Messages) >= s.limits.maxMessages || payloadBytes+len(m.payload) > s.limits.maxReadBytes {
				res.Truncated = true
				return res, nil
			}
			payloadBytes += len(m.payload)
			res.Messages = append(res.Messages, Message{Kind: kind, Topic: m.topic, Payload: m.payload, Retained: m.retained})
			if m.retained {
				retained[m.topic] = true
			}
		case packetPingresp:
		default:
			return Result{}, protocolError("CONNACK after the connection was accepted")
		}
	}
}

type readState int

const (
	gotPacket  readState = iota
	windowOver           // end reached between packets
	windowCut            // end reached with a packet half-read: more existed than was returned
)

// next returns the next packet, or reports that end passed. Every read carries
// a deadline. The first byte waits until end or until a PINGREQ is due; once a
// packet has started, the rest is read against end, so a ping timeout never
// lands mid-packet.
func (s *session) next(end time.Time) (packet, readState, error) {
	for {
		wait := end
		if s.connected {
			ping := s.lastWrite.Add(s.limits.keepAlive / 2)
			if !ping.After(time.Now()) {
				if err := s.writePacket(packetPingreq, nil); err != nil {
					return packet{}, 0, err
				}
				continue
			}
			if ping.Before(wait) {
				wait = ping
			}
		}
		if err := s.conn.SetReadDeadline(wait); err != nil {
			return packet{}, 0, s.lost(err)
		}
		first, err := s.r.ReadByte()
		if err != nil {
			if !errors.Is(err, os.ErrDeadlineExceeded) || s.ctx.Err() != nil {
				return packet{}, 0, s.lost(err)
			}
			if !time.Now().Before(end) {
				return packet{}, windowOver, nil
			}
			continue // a PINGREQ fell due
		}
		if err := s.conn.SetReadDeadline(end); err != nil {
			return packet{}, 0, s.lost(err)
		}
		p, err := readRest(s.r, first, s.limits.maxPacket)
		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) && s.ctx.Err() == nil {
				return packet{}, windowCut, nil
			}
			return packet{}, 0, s.lost(err)
		}
		return p, gotPacket, nil
	}
}

// writePacket is the only place bytes reach the connection, and it goes
// through frame, which refuses any type outside encodable.
func (s *session) writePacket(typ byte, body []byte) error {
	b, err := frame(typ, body)
	if err != nil {
		return err
	}
	if err := s.conn.SetWriteDeadline(time.Now().Add(s.limits.handshake)); err != nil {
		return s.lost(err)
	}
	if _, err := s.conn.Write(b); err != nil {
		return s.lost(err)
	}
	s.lastWrite = time.Now()
	return nil
}

// disconnect ends a clean read. Its error is deliberately dropped: the read
// has already succeeded, and a broker gone in the last millisecond changes
// nothing about what was read.
func (s *session) disconnect() {
	_ = s.writePacket(packetDisconnect, nil)
}

// lost classifies a failed read or write. The caller's own deadline or
// cancellation wins, since it is why the connection closed; a protocol or size
// refusal passes through; anything else is the broker gone. The underlying
// net error is not wrapped: it names addresses, and the answer needs none.
func (s *session) lost(err error) error {
	if ctxErr := callerError(s.ctx); ctxErr != nil {
		return ctxErr
	}
	if errors.Is(err, ErrProtocol) || errors.Is(err, ErrPacketTooLarge) {
		return err
	}
	return fmt.Errorf("%w: mqtt: connection to the broker lost", ha.ErrUpstreamUnavailable)
}

// callerError reports ctx's error as ha.ErrDeadline when it is a deadline, so
// the MCP layer classifies it like every other upstream deadline.
func callerError(ctx context.Context) error {
	err := ctx.Err()
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: mqtt read", ha.ErrDeadline)
	}
	return err
}

func newClientID() string {
	var b [5]byte
	// crypto/rand.Read never returns an error: since Go 1.24 it crashes the
	// program irrecoverably instead.
	_, _ = rand.Read(b[:])
	return clientIDPrefix + hex.EncodeToString(b[:])
}

// keepAliveSeconds rounds up, so a sub-second test value is not sent as 0,
// which would mean "no keep-alive" (§3.1.2.10).
func keepAliveSeconds(d time.Duration) uint16 {
	return uint16(min((d+time.Second-1)/time.Second, 65535))
}
