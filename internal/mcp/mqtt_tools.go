package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
	"github.com/freemanjava/ha-explorer-mcp/internal/model"
	"github.com/freemanjava/ha-explorer-mcp/internal/mqtt"
	"github.com/freemanjava/ha-explorer-mcp/internal/policy"
	"github.com/freemanjava/ha-explorer-mcp/internal/redact"
)

// GetMQTTMessagesInput is get_mqtt_messages' typed input: a Zigbee2MQTT device
// name and a bounded listen window. There is no topic, filter or pattern
// parameter; the topics are built from the name inside internal/mqtt (CLAUDE.md
// rule 2).
type GetMQTTMessagesInput struct {
	Device        string `json:"device" jsonschema:"the device's Zigbee2MQTT friendly name, exactly as the bridge lists it"`
	ListenSeconds int    `json:"listen_seconds,omitempty" jsonschema:"0 (default) reads retained messages only; above 0 also listens live for that many seconds, max 30"`
}

const (
	// MaxMQTTListenSeconds caps listen_seconds. It equals mqtt.MaxListen, the
	// client's own cap, which P10-12 measures; the tool refuses above it rather
	// than clamp, so the caller learns the window it asked for was not granted.
	MaxMQTTListenSeconds = int(mqtt.MaxListen / time.Second)

	// maxMQTTDeviceNameBytes bounds the name before it is looked up; a
	// Zigbee2MQTT friendly name is a short label, and the client's own topic
	// limit is 64 KiB.
	maxMQTTDeviceNameBytes = 1024

	// mqttEnvelopeBytes is the room kept for the fields around the messages
	// when the response byte cap is applied, as logEnvelopeBytes.
	mqttEnvelopeBytes = 2048

	mqttUnconfiguredReason = "MQTT is not configured: set the mqtt_host App option (and a read-only broker user) to enable get_mqtt_messages"
)

// withMQTTTools binds get_mqtt_messages when opts carries a broker reader or a
// reason it is off. A disabled broker then answers `unsupported` with D-10-8's
// reason; only a build that wires neither leaves the row "not implemented"
// (rule 7).
func withMQTTTools(tools []Tool, opts Options) []Tool {
	out := make([]Tool, len(tools))
	copy(out, tools)
	if opts.MQTT == nil && opts.MQTTDisabledReason == "" {
		return out
	}
	// One scrubber per server so mask tokens stay stable across calls and tools
	// (D-10-3); the name set is rebuilt per request (D-10-9).
	scrubber := redact.NewTextScrubber(opts.Profile, opts.Secrets...)
	names := newRegistryNames(inventoryOrNil(opts), opts.Profile)
	for i := range out {
		if out[i].Name == "get_mqtt_messages" {
			out[i].bind = bindGetMQTTMessages(opts.MQTT, opts.MQTTDisabledReason, scrubber, names)
		}
	}
	return out
}

func bindGetMQTTMessages(reader mqtt.MessageReader, disabled string, scrubber *redact.TextScrubber, names *registryNames) binder {
	return func(srv *sdkmcp.Server, def *sdkmcp.Tool) {
		sdkmcp.AddTool(srv, def, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in GetMQTTMessagesInput) (*sdkmcp.CallToolResult, model.MQTTExtract, error) {
			out, err := getMQTTMessages(ctx, reader, disabled, scrubber, names, in)
			return nil, out, err
		})
	}
}

// getMQTTMessages reads one device's retained state and availability, plus an
// optional live window, and scrubs the payloads (D-10-3, D-10-4). The name is
// checked against the bridge's own device list before any of its topics is
// subscribed. A broker that cannot be reached or refuses us is `unsupported`
// with a reason; an unknown device is ErrNotFound; a policy refusal stays an
// error: three different answers.
func getMQTTMessages(ctx context.Context, reader mqtt.MessageReader, disabled string, scrubber *redact.TextScrubber, names *registryNames, in GetMQTTMessagesInput) (model.MQTTExtract, error) {
	if err := validateMQTTInput(in); err != nil {
		return model.MQTTExtract{}, fmt.Errorf("get_mqtt_messages: %w", err)
	}
	out := model.MQTTExtract{Source: "zigbee2mqtt_broker", ObservedAt: time.Now().UTC()}

	if reader == nil {
		if disabled == "" {
			disabled = mqttUnconfiguredReason
		}
		return unsupportedMQTT(out, disabled), nil
	}
	if err := mqtt.ValidateDeviceName(in.Device); err != nil {
		return unsupportedMQTT(out, err.Error()), nil
	}

	known, err := deviceListed(ctx, reader, in.Device)
	if err != nil {
		return mqttFailure(out, err)
	}
	if !known.listPublished {
		return unsupportedMQTT(out, "Zigbee2MQTT has not published its device list (no retained bridge/devices message), so the device name cannot be checked"), nil
	}
	if !known.found {
		return model.MQTTExtract{}, fmt.Errorf("get_mqtt_messages: %w: no Zigbee2MQTT device is named that", ha.ErrNotFound)
	}
	if known.overlap != "" {
		return unsupportedMQTT(out, mqtt.RefuseDeviceName(known.overlap).Error()), nil
	}

	res, err := reader.Device(ctx, in.Device, time.Duration(in.ListenSeconds)*time.Second)
	if err != nil {
		return mqttFailure(out, err)
	}

	// Built after the read and before any payload is kept: a registry that
	// cannot be read fails the call with no text in the result (D-10-9).
	classifier, err := names.classifier(ctx)
	if err != nil {
		return model.MQTTExtract{}, fmt.Errorf("get_mqtt_messages: %w", err)
	}
	out.Messages, out.Scrubbed, out.Truncated = scrubMessages(scrubber, classifier, res.Messages)
	out.Truncated = out.Truncated || res.Truncated
	out.NoneRetained = !anyRetained(res.Messages)
	if capMQTTBytes(&out, maxResponseBytes(ctx)) {
		out.Truncated = true
	}
	return out, nil
}

// validateMQTTInput refuses what is not a device name or is outside the listen
// window, before the broker is contacted. '/' is not refused here: a real
// Zigbee2MQTT name can contain it, and D-10-12 decides it later through
// mqtt.ValidateDeviceName and the overlap check, answering `unsupported`.
func validateMQTTInput(in GetMQTTMessagesInput) error {
	switch {
	case in.Device == "":
		return errors.New("device is required")
	case len(in.Device) > maxMQTTDeviceNameBytes || !utf8.ValidString(in.Device):
		return errors.New("device is not a valid name")
	case strings.ContainsAny(in.Device, "+#\x00") || strings.ContainsFunc(in.Device, unicode.IsControl):
		return errors.New("device must be a friendly name, not a topic or pattern")
	case in.ListenSeconds < 0 || in.ListenSeconds > MaxMQTTListenSeconds:
		return fmt.Errorf("listen_seconds must be between 0 and %d", MaxMQTTListenSeconds)
	}
	return nil
}

// deviceLookup is what the bridge's own list says about one name. overlap is
// the refusal reason of D-10-12 rule 4, empty when none applies.
type deviceLookup struct {
	listPublished, found bool
	overlap              string
}

// deviceListed looks the name up in the retained bridge/devices message and
// applies D-10-12 rule 4 in the same pass: another listed device named after a
// leading part of this name, or `<name>/availability`, would put an exact
// filter on that device's topics. The payload is parsed only to compare names,
// never to decide behavior from anything else in it (rule 6).
func deviceListed(ctx context.Context, reader mqtt.MessageReader, device string) (deviceLookup, error) {
	res, err := reader.Devices(ctx)
	if err != nil {
		return deviceLookup{}, err
	}
	for _, m := range res.Messages {
		if m.Kind != mqtt.KindBridgeDevices {
			continue
		}
		var list []struct {
			FriendlyName string `json:"friendly_name"`
		}
		if err := json.Unmarshal([]byte(m.Payload), &list); err != nil {
			return deviceLookup{}, fmt.Errorf("%w: the bridge device list is not a JSON array", ha.ErrUnexpectedMessage)
		}
		out := deviceLookup{listPublished: true}
		for _, d := range list {
			switch {
			case d.FriendlyName == device:
				out.found = true
			case strings.HasPrefix(device, d.FriendlyName+"/"):
				out.overlap = "another listed device is named after a leading part of the device name, so its topics could be that device's"
			case d.FriendlyName == device+"/availability":
				out.overlap = "another listed device is named like this device's availability topic"
			}
		}
		return out, nil
	}
	return deviceLookup{}, nil
}

// mqttFailure maps a broker error. Refused and unreachable are "cannot check":
// unsupported with the (credential-free) reason. Anything else, a policy
// refusal included, stays an error.
func mqttFailure(out model.MQTTExtract, err error) (model.MQTTExtract, error) {
	if errors.Is(err, ha.ErrUpstreamUnavailable) || errors.Is(err, ha.ErrUnsupported) {
		return unsupportedMQTT(out, fmt.Sprintf("the broker cannot be read: %v", err)), nil
	}
	return model.MQTTExtract{}, fmt.Errorf("get_mqtt_messages: %w", err)
}

func unsupportedMQTT(out model.MQTTExtract, reason string) model.MQTTExtract {
	out.Unsupported = true
	out.UnsupportedReason = reason
	// The output schema types Scrubbed as an object, so a nil map would fail
	// validation: "nothing scrubbed" is an empty map.
	out.Scrubbed = map[string]int{}
	return out
}

// scrubMessages scrubs each payload on its own so a message stays a message and
// the counts add up. Empty input is an empty, non-nil slice: "none" is an
// answer. Messages of the device-list kind are never returned: the list names
// every device.
func scrubMessages(s *redact.TextScrubber, names *policy.TextClassifier, in []mqtt.Message) (out []model.MQTTMessage, counts map[string]int, truncated bool) {
	out = make([]model.MQTTMessage, 0, len(in))
	counts = map[string]int{}
	for _, m := range in {
		kind, ok := mqttKindName(m.Kind)
		if !ok {
			continue
		}
		text, report := s.Scrub(m.Payload, names)
		out = append(out, model.MQTTMessage{Kind: kind, Retained: m.Retained, UntrustedText: text})
		truncated = truncated || report.Truncated
		for cat, n := range report.Counts {
			counts[cat.String()] += n
		}
	}
	return out, counts, truncated
}

func mqttKindName(k mqtt.Kind) (string, bool) {
	switch k {
	case mqtt.KindState:
		return "state", true
	case mqtt.KindAvailability:
		return "availability", true
	}
	return "", false
}

func anyRetained(msgs []mqtt.Message) bool {
	for _, m := range msgs {
		if m.Retained {
			if _, ok := mqttKindName(m.Kind); ok {
				return true
			}
		}
	}
	return false
}

// capMQTTBytes keeps whole messages from the start until the byte budget is
// spent and reports whether it dropped any. Retained messages come first, so
// the cut loses the newest live ones.
func capMQTTBytes(out *model.MQTTExtract, max int64) bool {
	budget := max - mqttEnvelopeBytes
	for i, m := range out.Messages {
		size := jsonBytes(m)
		if size > budget {
			out.Messages = out.Messages[:i]
			return true
		}
		budget -= size
	}
	return false
}
