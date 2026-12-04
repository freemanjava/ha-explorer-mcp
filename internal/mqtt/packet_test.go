package mqtt

import (
	"bufio"
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
)

// encodableNames is the D-10-5 / P10-01 table: the only packet types this
// binary can put on the wire. PUBLISH is absent on purpose — it is how a
// light gets switched.
var encodableNames = []string{"packetConnect", "packetSubscribe", "packetPingreq", "packetDisconnect"}

func TestFrame_EmittableTypes_ExactlyConnectSubscribePingreqDisconnect(t *testing.T) {
	want := []byte{packetConnect, packetSubscribe, packetPingreq, packetDisconnect}
	var got []byte
	for typ := range byte(16) {
		if _, err := frame(typ, nil); err == nil {
			got = append(got, typ)
		}
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("frame emits types %v, want exactly %v", got, want)
	}
}

func TestFrame_Publish_Refused(t *testing.T) {
	if _, err := frame(packetPublish, []byte("x")); err == nil {
		t.Fatal("frame encoded a PUBLISH")
	}
}

// TestSource_EveryFrameCallSite_UsesAnEncodableConstant parses the package's
// production files: every call to frame names one of the four constants, and
// nothing outside writePacket writes to a connection. A PUBLISH encoder added
// later has to break this test to exist.
func TestSource_EveryFrameCallSite_UsesAnEncodableConstant(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch f := call.Fun.(type) {
				case *ast.Ident:
					if f.Name == "frame" || f.Name == "writePacket" {
						checkTypeArg(t, fset, call, f.Name, seen)
					}
				case *ast.SelectorExpr:
					if f.Sel.Name == "writePacket" {
						checkTypeArg(t, fset, call, f.Sel.Name, seen)
					}
					if f.Sel.Name == "Write" && fn.Name.Name != "writePacket" {
						t.Errorf("%s: %s calls Write; only writePacket may write to the connection", fset.Position(call.Pos()), fn.Name.Name)
					}
				}
				return true
			})
		}
	}
	for _, name := range encodableNames {
		if !seen[name] {
			t.Errorf("%s is encodable but never sent: dead entry in the table", name)
		}
	}
}

func checkTypeArg(t *testing.T, fset *token.FileSet, call *ast.CallExpr, fn string, seen map[string]bool) {
	t.Helper()
	for _, arg := range call.Args {
		id, ok := arg.(*ast.Ident)
		if !ok || !strings.HasPrefix(id.Name, "packet") {
			continue
		}
		if !slices.Contains(encodableNames, id.Name) {
			t.Errorf("%s: %s called with %s, outside the encodable set", fset.Position(call.Pos()), fn, id.Name)
		}
		seen[id.Name] = true
		return
	}
	// frame's own forwarding of its typ parameter inside writePacket.
	if fn == "frame" {
		return
	}
	t.Errorf("%s: %s called without a packet-type constant", fset.Position(call.Pos()), fn)
}

func TestClient_MethodSet_IsTheReadSurfaceOnly(t *testing.T) {
	typ := reflect.TypeFor[*Client]()
	var got []string
	for i := range typ.NumMethod() {
		got = append(got, typ.Method(i).Name)
	}
	if want := []string{"Device", "Devices"}; !slices.Equal(got, want) {
		t.Fatalf("*Client methods %v, want exactly %v", got, want)
	}
}

// resettable feeds the same bytes to every run without allocating a reader.
type resettable struct {
	data []byte
	pos  int
}

func (r *resettable) ReadByte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	r.pos++
	return r.data[r.pos-1], nil
}

func (r *resettable) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

func TestReadRest_RemainingLengthOverFourBytes_ProtocolError(t *testing.T) {
	r := &resettable{data: []byte{0xff, 0xff, 0xff, 0xff, 0x7f}}
	_, err := readRest(r, 0x30, defaultLimits.maxPacket)
	if !errors.Is(err, ErrProtocol) || !errors.Is(err, ha.ErrUnexpectedMessage) {
		t.Fatalf("err = %v, want ErrProtocol", err)
	}
}

func TestReadRest_OversizedLength_RejectedBeforeAllocation(t *testing.T) {
	// 0x80 0x80 0x80 0x64 = 100 * 128^3 = 200 MiB, then nothing: a reader that
	// allocated and read would fail with EOF, not with "too large".
	r := &resettable{data: []byte{0x80, 0x80, 0x80, 0x64}}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := readRest(r, 0x30, defaultLimits.maxPacket)
	runtime.ReadMemStats(&after)
	if !errors.Is(err, ErrPacketTooLarge) || !errors.Is(err, ha.ErrResponseTooLarge) {
		t.Fatalf("err = %v, want ErrPacketTooLarge", err)
	}
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 1<<20 {
		t.Fatalf("allocated %d bytes before refusing", grew)
	}
}

func TestReadRest_LengthWrongForType_ProtocolError(t *testing.T) {
	for name, data := range map[string][]byte{
		"CONNACK of 3 bytes":     {0x20, 3, 0, 0, 0},
		"CONNACK of 1 byte":      {0x20, 1, 0},
		"PINGRESP with a body":   {0xd0, 1, 0},
		"SUBACK without codes":   {0x90, 2, 0, 1},
		"PUBLISH shorter than 2": {0x30, 1, 0},
		"CONNACK flags set":      {0x21, 2, 0, 0},
		"PUBLISH at QoS 3":       {0x36, 3, 0, 1, 'a'},
	} {
		t.Run(name, func(t *testing.T) {
			r := &resettable{data: data[1:]}
			_, err := readRest(r, data[0], defaultLimits.maxPacket)
			if !errors.Is(err, ErrProtocol) {
				t.Fatalf("err = %v, want ErrProtocol", err)
			}
		})
	}
}

func TestReadRest_TypeOutsideDecodedSet_ProtocolErrorWithoutReadingBody(t *testing.T) {
	for typ := range byte(16) {
		switch typ {
		case packetConnack, packetPublish, packetSuback, packetPingresp:
			continue
		}
		// A body of 10 bytes follows; none of it should be consumed.
		data := append([]byte{10}, bytes.Repeat([]byte{0xaa}, 10)...)
		r := &resettable{data: data}
		_, err := readRest(r, typ<<4, defaultLimits.maxPacket)
		if !errors.Is(err, ErrProtocol) {
			t.Errorf("type %d: err = %v, want ErrProtocol", typ, err)
		}
		if r.pos > 1 {
			t.Errorf("type %d: consumed %d bytes of a refused packet", typ, r.pos)
		}
	}
}

func TestReadRest_ValidPublish_Decoded(t *testing.T) {
	raw := publish("z/dev", `{"state":"ON"}`, true, 0)
	r := bufio.NewReader(bytes.NewReader(raw[1:]))
	p, err := readRest(r, raw[0], defaultLimits.maxPacket)
	if err != nil {
		t.Fatal(err)
	}
	m, err := decodePublish(p)
	if err != nil {
		t.Fatal(err)
	}
	if m.topic != "z/dev" || m.payload != `{"state":"ON"}` || !m.retained {
		t.Fatalf("got %+v", m)
	}
}
