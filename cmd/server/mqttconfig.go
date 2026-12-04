package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"

	"github.com/freemanjava/ha-explorer-mcp/internal/mqtt"
)

const (
	// App option keys (D-10-8). All optional; the password is declared a
	// password in the schema so the UI masks it.
	optionMQTTHost      = "mqtt_host"
	optionMQTTPort      = "mqtt_port"
	optionMQTTUsername  = "mqtt_username"
	optionMQTTPassword  = "mqtt_password"
	optionMQTTBaseTopic = "mqtt_base_topic"

	// Development fallbacks, used only when no options file exists (D-08-9's
	// one-source rule).
	envMQTTHost      = "HA_INSPECTOR_MQTT_HOST"
	envMQTTPort      = "HA_INSPECTOR_MQTT_PORT"
	envMQTTUsername  = "HA_INSPECTOR_MQTT_USERNAME"
	envMQTTPassword  = "HA_INSPECTOR_MQTT_PASSWORD"
	envMQTTBaseTopic = "HA_INSPECTOR_MQTT_BASE_TOPIC"

	// defaultMQTTPort is the plain-text MQTT port; defaultMQTTBase is
	// Zigbee2MQTT's own default base topic (D-10-8).
	defaultMQTTPort = 1883
	defaultMQTTBase = "zigbee2mqtt"
	maxPort         = 65535

	// mqttDisabledReason is what get_mqtt_messages answers `unsupported`
	// with when no broker is configured (D-10-8). It names the option, never a
	// value.
	mqttDisabledReason = "MQTT is not configured: set the mqtt_host App option (and a read-only broker user) to enable get_mqtt_messages"
)

// mqttSettings is the optional broker connection. A nil client means MQTT is
// off and disabledReason says why; the tool reports that instead of an empty
// result (CLAUDE.md rule 7).
type mqttSettings struct {
	client         *mqtt.Client
	addr           string
	baseTopic      string
	password       string // held for redaction only, never logged or returned
	disabledReason string
}

// reader returns the client as the interface the tool takes, keeping a disabled
// broker a nil interface: a typed nil would pass the tool's nil check and panic.
func (m mqttSettings) reader() mqtt.MessageReader {
	if m.client == nil {
		return nil
	}
	return m.client
}

// loadMQTT reads the D-10-8 options once. Unset host means disabled, not an
// error; a malformed value or a wildcard base topic refuses start-up, naming
// the option and never a value (rule 4).
func loadMQTT(getenv func(string) string, optionsFile string) (mqttSettings, error) {
	raw, err := readMQTTOptions(getenv, optionsFile)
	if err != nil {
		return mqttSettings{}, err
	}
	if raw.host == "" {
		return mqttSettings{disabledReason: mqttDisabledReason}, nil
	}
	if raw.base == "" {
		raw.base = defaultMQTTBase
	}
	if err := mqtt.ValidateBaseTopic(raw.base); err != nil {
		return mqttSettings{}, fmt.Errorf("option %s is invalid: no wildcards, no empty levels, not starting with $", optionMQTTBaseTopic)
	}
	if raw.password != "" && raw.username == "" {
		return mqttSettings{}, fmt.Errorf("option %s needs %s", optionMQTTPassword, optionMQTTUsername)
	}
	addr := net.JoinHostPort(raw.host, strconv.Itoa(raw.port))
	client, err := mqtt.NewClient(mqtt.Config{Addr: addr, Username: raw.username, Password: raw.password, BaseTopic: raw.base})
	if err != nil {
		// Not wrapped: keep the password out of any chain.
		return mqttSettings{}, errors.New("the mqtt_* options are invalid")
	}
	return mqttSettings{client: client, addr: addr, baseTopic: raw.base, password: raw.password}, nil
}

type mqttRaw struct {
	host, username, password, base string
	port                           int
}

func readMQTTOptions(getenv func(string) string, optionsFile string) (mqttRaw, error) {
	opts, err := readOptions(optionsFile)
	if err != nil {
		return mqttRaw{}, err
	}
	if opts == nil {
		return mqttFromEnv(getenv)
	}
	var r mqttRaw
	for key, dst := range map[string]*string{
		optionMQTTHost: &r.host, optionMQTTUsername: &r.username,
		optionMQTTPassword: &r.password, optionMQTTBaseTopic: &r.base,
	} {
		if *dst, err = stringOption(opts, key); err != nil {
			return mqttRaw{}, err
		}
	}
	r.port = defaultMQTTPort
	if v, ok := opts[optionMQTTPort]; ok {
		if err := json.Unmarshal(v, &r.port); err != nil {
			return mqttRaw{}, portError()
		}
	}
	return r, checkPort(r)
}

func mqttFromEnv(getenv func(string) string) (mqttRaw, error) {
	r := mqttRaw{
		host: strings.TrimSpace(getenv(envMQTTHost)), username: getenv(envMQTTUsername),
		password: getenv(envMQTTPassword), base: strings.TrimSpace(getenv(envMQTTBaseTopic)),
		port: defaultMQTTPort,
	}
	if p := strings.TrimSpace(getenv(envMQTTPort)); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return mqttRaw{}, portError()
		}
		r.port = n
	}
	return r, checkPort(r)
}

func checkPort(r mqttRaw) error {
	if r.port < 1 || r.port > maxPort {
		return portError()
	}
	return nil
}

func portError() error {
	return fmt.Errorf("option %s must be a number from 1 to %d", optionMQTTPort, maxPort)
}

// logMQTT reports the broker's state at start-up: address and base topic
// only, counts and ids never credentials (CLAUDE.md Logging).
func logMQTT(ctx context.Context, log *slog.Logger, cfg mqttSettings) {
	if cfg.client == nil {
		log.InfoContext(ctx, "mqtt disabled", "reason", cfg.disabledReason)
		return
	}
	log.InfoContext(ctx, "mqtt configured", "broker", cfg.addr, "base_topic", cfg.baseTopic)
}
