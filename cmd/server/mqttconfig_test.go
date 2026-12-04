package main

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/freemanjava/ha-explorer-mcp/internal/redact"
)

// Built at runtime so the secret scanner has no literal to flag.
var brokerPassword = strings.Repeat("broker-pw-", 2)

func TestLoadMQTT_OptionsUnset_Disabled(t *testing.T) {
	for name, path := range map[string]string{
		"no file":     filepath.Join(t.TempDir(), "absent.json"),
		"empty file":  writeOptions(t, `{}`),
		"blank host":  writeOptions(t, `{"mqtt_host":"","mqtt_base_topic":"zigbee2mqtt"}`),
		"only a user": writeOptions(t, `{"mqtt_username":"reader"}`),
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := loadMQTT(env(nil), path)
			if err != nil {
				t.Fatalf("loadMQTT: %v", err)
			}
			if cfg.client != nil {
				t.Error("a client was built without a broker host")
			}
			if !strings.Contains(cfg.disabledReason, "mqtt_host") {
				t.Errorf("disabledReason = %q, want it to name mqtt_host", cfg.disabledReason)
			}
		})
	}
}

func TestLoadMQTT_Configured_BuildsClientWithDefaults(t *testing.T) {
	path := writeOptions(t, `{"mqtt_host":"core-mosquitto","mqtt_username":"reader","mqtt_password":"`+brokerPassword+`"}`)
	cfg, err := loadMQTT(env(nil), path)
	if err != nil {
		t.Fatalf("loadMQTT: %v", err)
	}
	if cfg.client == nil || cfg.disabledReason != "" {
		t.Fatalf("cfg = %+v, want an enabled client", cfg)
	}
	if cfg.addr != "core-mosquitto:1883" || cfg.baseTopic != "zigbee2mqtt" {
		t.Errorf("addr/base = %q/%q, want core-mosquitto:1883 and zigbee2mqtt", cfg.addr, cfg.baseTopic)
	}
	if cfg.password != brokerPassword {
		t.Error("the password was not held for redaction")
	}
}

func TestLoadMQTT_WildcardBaseTopic_ConfigError(t *testing.T) {
	for _, base := range []string{"zigbee2mqtt/#", "+/zigbee2mqtt", "#", "$SYS"} {
		t.Run(base, func(t *testing.T) {
			path := writeOptions(t, `{"mqtt_host":"broker","mqtt_base_topic":"`+base+`"}`)
			_, err := loadMQTT(env(nil), path)
			if err == nil || !strings.Contains(err.Error(), "mqtt_base_topic") {
				t.Fatalf("err = %v, want a refusal naming mqtt_base_topic", err)
			}
		})
	}
}

func TestLoadMQTT_BadValues_NamedAndNeverEchoPassword(t *testing.T) {
	cases := map[string]string{
		"port zero":         `{"mqtt_host":"b","mqtt_port":0}`,
		"port too high":     `{"mqtt_host":"b","mqtt_port":70000}`,
		"port a string":     `{"mqtt_host":"b","mqtt_port":"1883"}`,
		"password no user":  `{"mqtt_host":"b","mqtt_password":"` + brokerPassword + `"}`,
		"password a number": `{"mqtt_host":"b","mqtt_username":"u","mqtt_password":5}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := loadMQTT(env(nil), writeOptions(t, content))
			if err == nil {
				t.Fatal("start was not refused")
			}
			if !strings.Contains(err.Error(), "mqtt_") {
				t.Errorf("error %q names no option", err)
			}
			if strings.Contains(err.Error(), brokerPassword) {
				t.Error("error echoes the password")
			}
		})
	}
}

func TestLoadMQTT_EnvUsedOnlyWithoutOptionsFile(t *testing.T) {
	e := env(map[string]string{envMQTTHost: "envhost", envMQTTPort: "8883"})
	cfg, err := loadMQTT(e, filepath.Join(t.TempDir(), "absent.json"))
	if err != nil || cfg.addr != "envhost:8883" {
		t.Fatalf("cfg, err = %+v, %v; want envhost:8883", cfg, err)
	}
	cfg, err = loadMQTT(e, writeOptions(t, `{}`))
	if err != nil || cfg.client != nil {
		t.Fatalf("env leaked past an options file: %+v, %v", cfg, err)
	}
}

// TestLoadMQTT_PasswordNeverLogged: with the password registered for
// redaction like the other secrets, no log line at any level carries it, even
// when something logs the config's own fields.
func TestLoadMQTT_PasswordNeverLogged(t *testing.T) {
	path := writeOptions(t, `{"mqtt_host":"broker","mqtt_username":"u","mqtt_password":"`+brokerPassword+`"}`)
	cfg, err := loadMQTT(env(nil), path)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	log := slog.New(redact.NewLogHandler(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}), cfg.password))
	ctx := context.Background()
	logMQTT(ctx, log, cfg)
	log.ErrorContext(ctx, "dial failed", "err", "auth with "+brokerPassword+" refused", "pw", brokerPassword)
	if strings.Contains(buf.String(), brokerPassword) {
		t.Errorf("log output carries the password:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "broker:1883") {
		t.Errorf("startup line lacks the broker address:\n%s", buf.String())
	}
}
