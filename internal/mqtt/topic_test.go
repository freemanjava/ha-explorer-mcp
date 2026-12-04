package mqtt

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
)

func TestDeviceTopics_BuiltFromBaseAndName(t *testing.T) {
	for base, want := range map[string][]string{
		"zigbee2mqtt": {"zigbee2mqtt/Kitchen Light", "zigbee2mqtt/Kitchen Light/availability"},
		"home/z2m":    {"home/z2m/Kitchen Light", "home/z2m/Kitchen Light/availability"},
	} {
		subs, err := deviceSubscriptions(base, "Kitchen Light")
		if err != nil {
			t.Fatalf("%s: %v", base, err)
		}
		var got []string
		for _, s := range subs {
			got = append(got, s.topic)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: topics %v, want %v", base, got, want)
		}
	}
}

func TestDeviceTopics_NameNotOneLevel_Unsupported(t *testing.T) {
	for _, name := range []string{"", "a+b", "#", "a/b", "a\x00b", "\xff\xfe", strings.Repeat("x", 70000)} {
		_, err := deviceSubscriptions("zigbee2mqtt", name)
		if !errors.Is(err, ErrInvalidDeviceName) || !errors.Is(err, ha.ErrUnsupported) {
			t.Errorf("%q: err = %v, want ErrInvalidDeviceName (unsupported)", name, err)
		}
	}
}

func TestDevice_InvalidName_NoConnectionMade(t *testing.T) {
	b := newBroker(t, serveRetained(nil))
	c := newTestClient(t, b.addr(), nil)
	for _, name := range []string{"a/b", "+", "#", "x\x00"} {
		if _, err := c.Device(context.Background(), name, 0); !errors.Is(err, ErrInvalidDeviceName) {
			t.Errorf("%q: err = %v", name, err)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := b.conns.Load(); n != 0 {
		t.Fatalf("%d connections made for rejected names", n)
	}
}

func TestValidateBaseTopic(t *testing.T) {
	for _, ok := range []string{"zigbee2mqtt", "home/z2m", "a/b/c", "z2m-1"} {
		if err := ValidateBaseTopic(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "/z", "z/", "a//b", "$SYS", "$SYS/x", "a/+", "a/#", "+", "a\x00", "\xff"} {
		if err := ValidateBaseTopic(bad); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("%q: err = %v, want ErrInvalidConfig", bad, err)
		}
	}
}

func TestNewClient_InvalidConfig_Refused(t *testing.T) {
	for name, cfg := range map[string]Config{
		"no address":            {BaseTopic: "zigbee2mqtt"},
		"wildcard base":         {Addr: "h:1883", BaseTopic: "z/#"},
		"password, no username": {Addr: "h:1883", BaseTopic: "zigbee2mqtt", Password: testPassword},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewClient(cfg)
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
			if cfg.Password != "" && strings.Contains(err.Error(), cfg.Password) {
				t.Fatal("error carries the password")
			}
		})
	}
}
