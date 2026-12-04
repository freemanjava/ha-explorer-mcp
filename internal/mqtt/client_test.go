package mqtt

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
)

const (
	testBase     = "zigbee2mqtt"
	testDevice   = "Kitchen Light"
	testUser     = "inspector"
	testPassword = "br0ker-pa55word-never-in-an-error"
)

var (
	stateTopic   = testBase + "/" + testDevice
	availTopic   = stateTopic + "/availability"
	devicesTopic = testBase + "/bridge/devices"
)

// newTestClient builds a client against addr with short windows; tune adjusts
// limits further for one test.
func newTestClient(t *testing.T, addr string, tune func(*limits)) *Client {
	t.Helper()
	c, err := NewClient(Config{Addr: addr, Username: testUser, Password: testPassword, BaseTopic: testBase})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	c.limits.retainedWait = 150 * time.Millisecond
	c.limits.handshake = 2 * time.Second
	if tune != nil {
		tune(&c.limits)
	}
	return c
}

func ctxWith(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

// --- DoD 3: retained read --------------------------------------------------

func TestDevice_RetainedRead_ReturnsMessagesAndStopsAtDeadline(t *testing.T) {
	// Only the state is retained: the read cannot know availability will never
	// come, so it waits out the retained window and returns what it has.
	b := newBroker(t, serveRetained(map[string]string{stateTopic: `{"state":"ON"}`}))
	c := newTestClient(t, b.addr(), nil)

	start := time.Now()
	res, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Device: %v", err)
	}
	if len(res.Messages) != 1 || res.Truncated {
		t.Fatalf("got %+v", res)
	}
	m := res.Messages[0]
	if m.Kind != KindState || m.Topic != stateTopic || m.Payload != `{"state":"ON"}` || !m.Retained {
		t.Fatalf("message %+v", m)
	}
	if elapsed < c.limits.retainedWait || elapsed > c.limits.retainedWait+time.Second {
		t.Fatalf("returned after %v, retained window is %v", elapsed, c.limits.retainedWait)
	}
}

func TestDevice_EveryTopicRetained_ReturnsWithoutWaitingOutTheWindow(t *testing.T) {
	b := newBroker(t, serveRetained(map[string]string{stateTopic: `{"state":"ON"}`, availTopic: `{"state":"online"}`}))
	c := newTestClient(t, b.addr(), func(l *limits) { l.retainedWait = 5 * time.Second })

	start := time.Now()
	res, err := c.Device(ctxWith(t, 10*time.Second), testDevice, 0)
	if err != nil {
		t.Fatalf("Device: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("waited %v with both retained messages in hand", time.Since(start))
	}
	kinds := []Kind{res.Messages[0].Kind, res.Messages[1].Kind}
	slices.Sort(kinds)
	if len(res.Messages) != 2 || !slices.Equal(kinds, []Kind{KindState, KindAvailability}) {
		t.Fatalf("got %+v", res)
	}
}

func TestDevice_NothingRetained_EmptyNotError(t *testing.T) {
	b := newBroker(t, serveRetained(nil))
	c := newTestClient(t, b.addr(), nil)
	res, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0)
	if err != nil {
		t.Fatalf("Device: %v", err)
	}
	if res.Messages == nil || len(res.Messages) != 0 || res.Truncated {
		t.Fatalf("got %+v, want an empty, non-nil, complete result", res)
	}
}

func TestDevices_RetainedBridgeDevices_Returned(t *testing.T) {
	b := newBroker(t, serveRetained(map[string]string{devicesTopic: `[{"friendly_name":"Kitchen Light"}]`}))
	c := newTestClient(t, b.addr(), func(l *limits) { l.retainedWait = 5 * time.Second })
	start := time.Now()
	res, err := c.Devices(ctxWith(t, 10*time.Second))
	if err != nil {
		t.Fatalf("Devices: %v", err)
	}
	if len(res.Messages) != 1 || res.Messages[0].Kind != KindBridgeDevices || !res.Messages[0].Retained {
		t.Fatalf("got %+v", res)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("waited out the window after the one retained message")
	}
}

func TestDevice_ListenWindow_CollectsLiveMessagesUntilItEnds(t *testing.T) {
	b := newBroker(t, func(bc *brokerConn) {
		bc.accept()
		bc.subscribed()
		bc.send(publish(stateTopic, "retained", true, 0))
		go func() {
			for i := range 40 {
				time.Sleep(25 * time.Millisecond)
				if _, err := bc.c.Write(publish(stateTopic, fmt.Sprintf("live-%d", i), false, 0)); err != nil {
					return
				}
			}
		}()
		bc.drain()
	})
	c := newTestClient(t, b.addr(), nil)
	start := time.Now()
	res, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 300*time.Millisecond)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Device: %v", err)
	}
	if elapsed < 300*time.Millisecond || elapsed > 900*time.Millisecond {
		t.Fatalf("listen of 300ms returned after %v", elapsed)
	}
	live := 0
	for _, m := range res.Messages {
		if !m.Retained {
			live++
		}
	}
	if !res.Messages[0].Retained || live < 3 || live >= 40 {
		t.Fatalf("retained first, then some live messages; got %d live of %d", live, len(res.Messages))
	}
}

func TestDevice_ListenAboveCap_Clamped(t *testing.T) {
	b := newBroker(t, serveRetained(nil))
	c := newTestClient(t, b.addr(), func(l *limits) { l.maxListen = 200 * time.Millisecond })
	start := time.Now()
	if _, err := c.Device(ctxWith(t, 5*time.Second), testDevice, time.Hour); err != nil {
		t.Fatalf("Device: %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("listen of an hour ran %v with a 200ms cap", time.Since(start))
	}
}

func TestDevice_LongListen_SendsPingreq(t *testing.T) {
	var pings atomic.Int64
	b := newBroker(t, func(bc *brokerConn) {
		bc.accept()
		bc.subscribed()
		for {
			p, err := bc.read()
			if err != nil {
				return
			}
			if p.typ == packetPingreq {
				pings.Add(1)
				bc.send([]byte{0xd0, 0})
			}
		}
	})
	c := newTestClient(t, b.addr(), func(l *limits) { l.keepAlive = 200 * time.Millisecond })
	if _, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 600*time.Millisecond); err != nil {
		t.Fatalf("Device: %v", err)
	}
	if n := pings.Load(); n < 2 {
		t.Fatalf("%d PINGREQs in a 600ms listen with a 200ms keep-alive", n)
	}
}

func TestDevice_CallerDeadline_ErrDeadline(t *testing.T) {
	b := newBroker(t, serveRetained(nil))
	c := newTestClient(t, b.addr(), nil)
	start := time.Now()
	_, err := c.Device(ctxWith(t, 200*time.Millisecond), testDevice, 5*time.Second)
	if !errors.Is(err, ha.ErrDeadline) {
		t.Fatalf("err = %v, want ErrDeadline", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("returned %v after a 200ms deadline", time.Since(start))
	}
}

// --- DoD 4: refused CONNACK --------------------------------------------------

func TestConnect_Refused_UnsupportedWithReasonWithoutPassword(t *testing.T) {
	for rc, reason := range map[byte]string{
		1: "protocol",
		2: "client identifier",
		4: "username or password",
		5: "not authorized",
	} {
		t.Run(reason, func(t *testing.T) {
			b := newBroker(t, func(bc *brokerConn) {
				bc.mustRead(packetConnect)
				bc.send(connack(rc))
				bc.drain()
			})
			c := newTestClient(t, b.addr(), nil)
			_, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0)
			if !errors.Is(err, ErrRefused) || !errors.Is(err, ha.ErrUnsupported) {
				t.Fatalf("err = %v, want ErrRefused (unsupported)", err)
			}
			if !strings.Contains(err.Error(), reason) {
				t.Errorf("err %q does not say %q", err, reason)
			}
			if strings.Contains(err.Error(), testPassword) || strings.Contains(err.Error(), testUser) {
				t.Errorf("err %q carries the credential", err)
			}
		})
	}
}

func TestConnect_ServerUnavailable_UpstreamUnavailable(t *testing.T) {
	b := newBroker(t, func(bc *brokerConn) {
		bc.mustRead(packetConnect)
		bc.send(connack(3))
	})
	c := newTestClient(t, b.addr(), nil)
	_, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0)
	if !errors.Is(err, ha.ErrUpstreamUnavailable) {
		t.Fatalf("err = %v, want ErrUpstreamUnavailable", err)
	}
}

func TestSubscribe_RefusedByBroker_Unsupported(t *testing.T) {
	b := newBroker(t, func(bc *brokerConn) {
		bc.accept()
		p := bc.mustRead(packetSubscribe)
		bc.send(suback(binary.BigEndian.Uint16(p.body), 0x00, 0x80))
		bc.drain()
	})
	c := newTestClient(t, b.addr(), nil)
	_, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0)
	if !errors.Is(err, ErrRefused) || !errors.Is(err, ha.ErrUnsupported) {
		t.Fatalf("err = %v, want ErrRefused (unsupported)", err)
	}
}

// --- DoD 5: broker gone --------------------------------------------------------

func TestRead_BrokerGone_UpstreamUnavailable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := ln.Addr().String()
	_ = ln.Close()

	cases := map[string]string{"nothing listening": closedAddr}
	for name, handle := range map[string]func(*brokerConn){
		"closed on accept":       func(*brokerConn) {},
		"closed after CONNECT":   func(bc *brokerConn) { bc.mustRead(packetConnect) },
		"closed after SUBSCRIBE": func(bc *brokerConn) { bc.accept(); bc.mustRead(packetSubscribe) },
		"closed mid-window": func(bc *brokerConn) {
			bc.accept()
			bc.subscribed()
			bc.send(publish(stateTopic, "x", true, 0))
		},
	} {
		cases[name] = newBroker(t, handle).addr()
	}
	for name, addr := range cases {
		t.Run(name, func(t *testing.T) {
			c := newTestClient(t, addr, func(l *limits) { l.retainedWait = time.Second })
			_, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0)
			if !errors.Is(err, ha.ErrUpstreamUnavailable) {
				t.Fatalf("err = %v, want ErrUpstreamUnavailable", err)
			}
			if strings.Contains(err.Error(), testPassword) {
				t.Fatal("error carries the password")
			}
		})
	}
}

// --- DoD 7: caps -----------------------------------------------------------------

func TestDevice_MessageCountCap_Truncated(t *testing.T) {
	b := newBroker(t, func(bc *brokerConn) {
		bc.accept()
		bc.subscribed()
		for i := range 20 {
			bc.send(publish(stateTopic, fmt.Sprint(i), false, 0))
		}
		bc.drain()
	})
	c := newTestClient(t, b.addr(), func(l *limits) { l.maxMessages = 5 })
	res, err := c.Device(ctxWith(t, 5*time.Second), testDevice, time.Second)
	if err != nil {
		t.Fatalf("Device: %v", err)
	}
	if len(res.Messages) != 5 || !res.Truncated {
		t.Fatalf("got %d messages, truncated=%v; want 5, true", len(res.Messages), res.Truncated)
	}
}

func TestDevice_ByteCap_Truncated(t *testing.T) {
	payload := strings.Repeat("p", 100)
	b := newBroker(t, func(bc *brokerConn) {
		bc.accept()
		bc.subscribed()
		for range 20 {
			bc.send(publish(stateTopic, payload, false, 0))
		}
		bc.drain()
	})
	c := newTestClient(t, b.addr(), func(l *limits) { l.maxReadBytes = 350 })
	res, err := c.Device(ctxWith(t, 5*time.Second), testDevice, time.Second)
	if err != nil {
		t.Fatalf("Device: %v", err)
	}
	total := 0
	for _, m := range res.Messages {
		total += len(m.Payload)
	}
	if total > 350 || len(res.Messages) != 3 || !res.Truncated {
		t.Fatalf("got %d messages / %d bytes, truncated=%v; want 3 within 350, true", len(res.Messages), total, res.Truncated)
	}
}

func TestDevice_PacketOverCap_RefusedAsTooLarge(t *testing.T) {
	b := newBroker(t, func(bc *brokerConn) {
		bc.accept()
		bc.subscribed()
		bc.send(publish(stateTopic, strings.Repeat("p", 2000), true, 0))
		bc.drain()
	})
	c := newTestClient(t, b.addr(), func(l *limits) { l.maxPacket = 1000 })
	_, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0)
	if !errors.Is(err, ErrPacketTooLarge) {
		t.Fatalf("err = %v, want ErrPacketTooLarge", err)
	}
}

// --- DoD 9: CONNECT byte by byte ---------------------------------------------------

var clientIDPattern = regexp.MustCompile(`^ha-inspector-[0-9a-f]{10}$`)

func captureConnect(t *testing.T, cfg Config) []byte {
	t.Helper()
	got := make(chan []byte, 1)
	b := newBroker(t, func(bc *brokerConn) {
		got <- bc.accept().raw
		bc.subscribed()
		bc.drain()
	})
	cfg.Addr, cfg.BaseTopic = b.addr(), testBase
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c.limits.retainedWait = 50 * time.Millisecond
	if _, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0); err != nil {
		t.Fatalf("Device: %v", err)
	}
	return <-got
}

func expectedConnect(flags byte, clientID string, fields ...string) []byte {
	body := []byte{0, 4, 'M', 'Q', 'T', 'T', 4, flags, 0, 30}
	for _, f := range append([]string{clientID}, fields...) {
		body = append(body, byte(len(f)>>8), byte(len(f)))
		body = append(body, f...)
	}
	return rawPacket(0x10, body)
}

func clientIDOf(t *testing.T, raw []byte) string {
	t.Helper()
	// fixed header (2) + protocol name (6) + level (1) + flags (1) + keep-alive (2)
	const at = 12
	if len(raw) < at+2 {
		t.Fatalf("CONNECT too short: %x", raw)
	}
	n := int(binary.BigEndian.Uint16(raw[at:]))
	return string(raw[at+2 : at+2+n])
}

func TestConnect_BytesExact_NoWillCleanSessionRandomClientID(t *testing.T) {
	first := captureConnect(t, Config{Username: testUser, Password: testPassword})
	second := captureConnect(t, Config{Username: testUser, Password: testPassword})
	id1, id2 := clientIDOf(t, first), clientIDOf(t, second)
	if !clientIDPattern.MatchString(id1) || !clientIDPattern.MatchString(id2) {
		t.Fatalf("client ids %q, %q do not match %s", id1, id2, clientIDPattern)
	}
	if id1 == id2 {
		t.Fatalf("two connections reused client id %q", id1)
	}
	// 0xC2: username, password, clean session. Will retain (bit 5), Will QoS
	// (bits 4-3) and Will flag (bit 2) are all 0.
	if want := expectedConnect(0xc2, id1, testUser, testPassword); string(first) != string(want) {
		t.Fatalf("CONNECT\n got %x\nwant %x", first, want)
	}
	if flags := first[9]; flags&0x3c != 0 || flags&0x02 == 0 || flags&0x01 != 0 {
		t.Fatalf("connect flags %08b", flags)
	}
}

func TestConnect_NoCredential_NoUserOrPasswordFlags(t *testing.T) {
	raw := captureConnect(t, Config{})
	if want := expectedConnect(0x02, clientIDOf(t, raw)); string(raw) != string(want) {
		t.Fatalf("CONNECT\n got %x\nwant %x", raw, want)
	}
}

func TestConnect_UsernameOnly_NoPasswordFlag(t *testing.T) {
	raw := captureConnect(t, Config{Username: testUser})
	if want := expectedConnect(0x82, clientIDOf(t, raw), testUser); string(raw) != string(want) {
		t.Fatalf("CONNECT\n got %x\nwant %x", raw, want)
	}
}

// --- DoD 10: SUBSCRIBE and protocol errors ------------------------------------------

func TestSubscribe_QoS0_FiltersExactlyTheDesignNotesThree(t *testing.T) {
	var mu sync.Mutex
	var subs [][]string
	b := newBroker(t, func(bc *brokerConn) {
		bc.accept()
		p := bc.mustRead(packetSubscribe)
		if p.flags != 0x02 {
			t.Errorf("SUBSCRIBE flags %04b, want 0010", p.flags)
		}
		if id := binary.BigEndian.Uint16(p.body); id == 0 {
			t.Error("SUBSCRIBE packet id 0")
		}
		filters, qos := parseSubscribe(p.body)
		for i, q := range qos {
			if q != 0 {
				t.Errorf("filter %q requested QoS %d", filters[i], q)
			}
		}
		mu.Lock()
		subs = append(subs, filters)
		mu.Unlock()
		bc.send(suback(binary.BigEndian.Uint16(p.body), make([]byte, len(filters))...))
		bc.drain()
	})
	c := newTestClient(t, b.addr(), func(l *limits) { l.retainedWait = 50 * time.Millisecond })
	if _, err := c.Devices(ctxWith(t, 5*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(subs) != 2 || !slices.Equal(subs[0], []string{devicesTopic}) || !slices.Equal(subs[1], []string{stateTopic, availTopic}) {
		t.Fatalf("SUBSCRIBE filters %q", subs)
	}
	union := append(slices.Clone(subs[0]), subs[1]...)
	slices.Sort(union)
	want := []string{devicesTopic, stateTopic, availTopic}
	slices.Sort(want)
	if !slices.Equal(union, want) {
		t.Fatalf("filters %q, want exactly %q", union, want)
	}
}

func TestRead_ProtocolViolation_ClosesConnection(t *testing.T) {
	for name, bad := range map[string][]byte{
		"PUBLISH at QoS 1":         publish(stateTopic, "x", false, 1),
		"PUBLISH at QoS 2":         publish(stateTopic, "x", false, 2),
		"PUBLISH on another topic": publish(testBase+"/Other", "x", true, 0),
		"PUBLISH QoS 0 with DUP":   func() []byte { p := publish(stateTopic, "x", false, 0); p[0] |= 0x08; return p }(),
		"second CONNACK":           connack(0),
		"PUBACK":                   {0x40, 2, 0, 1},
		"PUBREC":                   {0x50, 2, 0, 1},
		"PUBREL":                   {0x62, 2, 0, 1},
		"PUBCOMP":                  {0x70, 2, 0, 1},
		"SUBSCRIBE":                {0x82, 0},
		"UNSUBACK":                 {0xb0, 2, 0, 1},
		"PINGREQ":                  {0xc0, 0},
		"DISCONNECT":               {0xe0, 0},
		"CONNECT":                  {0x10, 0},
		"reserved 0":               {0x00, 0},
		"reserved 15":              {0xf0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			closed := make(chan []inbound, 1)
			b := newBroker(t, func(bc *brokerConn) {
				bc.accept()
				bc.subscribed()
				bc.send(bad)
				closed <- bc.drain()
			})
			c := newTestClient(t, b.addr(), func(l *limits) { l.retainedWait = 2 * time.Second })
			_, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0)
			if !errors.Is(err, ErrProtocol) || !errors.Is(err, ha.ErrUnexpectedMessage) {
				t.Fatalf("err = %v, want ErrProtocol", err)
			}
			select {
			case after := <-closed:
				for _, p := range after {
					if p.typ == packetDisconnect {
						t.Error("sent DISCONNECT after a protocol violation; the connection must just close")
					}
				}
			case <-time.After(3 * time.Second):
				t.Fatal("connection still open after a protocol violation")
			}
		})
	}
}

func TestRead_SubackGrantsQoSAboveZero_ProtocolError(t *testing.T) {
	b := newBroker(t, func(bc *brokerConn) {
		bc.accept()
		p := bc.mustRead(packetSubscribe)
		bc.send(suback(binary.BigEndian.Uint16(p.body), 0x01, 0x00))
		bc.drain()
	})
	c := newTestClient(t, b.addr(), nil)
	if _, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0); !errors.Is(err, ErrProtocol) {
		t.Fatalf("err = %v, want ErrProtocol", err)
	}
}

func TestRead_SubackWrongPacketID_ProtocolError(t *testing.T) {
	b := newBroker(t, func(bc *brokerConn) {
		bc.accept()
		p := bc.mustRead(packetSubscribe)
		bc.send(suback(binary.BigEndian.Uint16(p.body)+1, 0x00, 0x00))
		bc.drain()
	})
	c := newTestClient(t, b.addr(), nil)
	if _, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0); !errors.Is(err, ErrProtocol) {
		t.Fatalf("err = %v, want ErrProtocol", err)
	}
}

func TestRead_CleanExit_SendsDisconnect(t *testing.T) {
	got := make(chan []inbound, 1)
	b := newBroker(t, func(bc *brokerConn) {
		bc.accept()
		bc.subscribed()
		got <- bc.drain()
	})
	c := newTestClient(t, b.addr(), nil)
	if _, err := c.Device(ctxWith(t, 5*time.Second), testDevice, 0); err != nil {
		t.Fatal(err)
	}
	after := <-got
	if len(after) != 1 || after[0].typ != packetDisconnect || string(after[0].raw) != "\xe0\x00" {
		t.Fatalf("after the window the client sent %+v, want one DISCONNECT", after)
	}
}
