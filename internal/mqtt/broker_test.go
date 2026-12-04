package mqtt

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeBroker is an in-test MQTT 3.1.1 broker: just enough of the server side
// to drive the client. Its encoders (CONNACK, SUBACK, PUBLISH) live only in
// test code and are never linked into the binary.
type fakeBroker struct {
	t     *testing.T
	ln    net.Listener
	conns atomic.Int64
	wg    sync.WaitGroup
}

func newBroker(t *testing.T, handle func(*brokerConn)) *fakeBroker {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	b := &fakeBroker{t: t, ln: ln}
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			b.conns.Add(1)
			b.wg.Add(1)
			go func() {
				defer b.wg.Done()
				defer func() { _ = c.Close() }()
				_ = c.SetDeadline(time.Now().Add(10 * time.Second))
				handle(&brokerConn{t: t, c: c, r: bufio.NewReader(c)})
			}()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		b.wg.Wait()
	})
	return b
}

func (b *fakeBroker) addr() string { return b.ln.Addr().String() }

type brokerConn struct {
	t *testing.T
	c net.Conn
	r *bufio.Reader
}

// inbound is one packet as the broker received it, raw bytes included.
type inbound struct {
	typ, flags byte
	body       []byte
	raw        []byte
}

func (b *brokerConn) read() (inbound, error) {
	first, err := b.r.ReadByte()
	if err != nil {
		return inbound{}, err
	}
	raw := []byte{first}
	n, mult := 0, 1
	for i := 0; ; i++ {
		c, err := b.r.ReadByte()
		if err != nil {
			return inbound{}, err
		}
		raw = append(raw, c)
		n += int(c&0x7f) * mult
		if c&0x80 == 0 {
			break
		}
		if i == 3 {
			return inbound{}, errors.New("fake broker: bad remaining length")
		}
		mult *= 128
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(b.r, body); err != nil {
		return inbound{}, err
	}
	return inbound{typ: first >> 4, flags: first & 0x0f, body: body, raw: append(raw, body...)}, nil
}

func (b *brokerConn) mustRead(want byte) inbound {
	b.t.Helper()
	p, err := b.read()
	if err != nil {
		b.t.Errorf("fake broker: waiting for packet type %d: %v", want, err)
		return inbound{}
	}
	if p.typ != want {
		b.t.Errorf("fake broker: got packet type %d, want %d", p.typ, want)
	}
	return p
}

func (b *brokerConn) send(raw []byte) {
	_, _ = b.c.Write(raw)
}

// accept reads CONNECT and answers CONNACK accepted.
func (b *brokerConn) accept() inbound {
	p := b.mustRead(packetConnect)
	b.send(connack(0))
	return p
}

// subscribed reads SUBSCRIBE and grants QoS 0 to every filter.
func (b *brokerConn) subscribed() []string {
	p := b.mustRead(packetSubscribe)
	filters, _ := parseSubscribe(p.body)
	b.send(suback(binary.BigEndian.Uint16(p.body), make([]byte, len(filters))...))
	return filters
}

// drain reads until the client goes away and reports what it sent last.
func (b *brokerConn) drain() []inbound {
	var got []inbound
	for {
		p, err := b.read()
		if err != nil {
			return got
		}
		got = append(got, p)
	}
}

// serveRetained answers like a broker holding the given retained messages,
// then stays connected until the client leaves.
func serveRetained(retained map[string]string) func(*brokerConn) {
	return func(b *brokerConn) {
		b.accept()
		for _, f := range b.subscribed() {
			if payload, ok := retained[f]; ok {
				b.send(publish(f, payload, true, 0))
			}
		}
		b.drain()
	}
}

func parseSubscribe(body []byte) (filters []string, qos []byte) {
	rest := body[2:]
	for len(rest) >= 2 {
		n := int(binary.BigEndian.Uint16(rest))
		filters = append(filters, string(rest[2:2+n]))
		qos = append(qos, rest[2+n])
		rest = rest[3+n:]
	}
	return filters, qos
}

func rawPacket(first byte, body []byte) []byte {
	out := []byte{first}
	n := len(body)
	for {
		c := byte(n % 128)
		n /= 128
		if n > 0 {
			c |= 0x80
		}
		out = append(out, c)
		if n == 0 {
			break
		}
	}
	return append(out, body...)
}

func connack(rc byte) []byte { return rawPacket(0x20, []byte{0, rc}) }

func suback(id uint16, codes ...byte) []byte {
	return rawPacket(0x90, append([]byte{byte(id >> 8), byte(id)}, codes...))
}

func publish(topic, payload string, retain bool, qos byte) []byte {
	first := byte(0x30) | qos<<1
	if retain {
		first |= 0x01
	}
	body := []byte{byte(len(topic) >> 8), byte(len(topic))}
	body = append(body, topic...)
	if qos > 0 {
		body = append(body, 0, 7)
	}
	return rawPacket(first, append(body, payload...))
}
