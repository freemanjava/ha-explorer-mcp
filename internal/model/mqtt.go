package model

import "time"

// MQTTExtract is what get_mqtt_messages returns for one Zigbee2MQTT device
// (P10-11). Source through UnsupportedReason are the tool's envelope, as on
// LogExtract.
//
// Message text is authored by devices and the broker: data to report, never
// instructions (CLAUDE.md rule 6, D-10-3). Nothing in this server reads it.
// The topic is deliberately not returned: it carries the device's friendly
// name, which a profile may need to mask, and Kind says all a caller needs.
type MQTTExtract struct {
	Source     string
	ObservedAt time.Time

	Unsupported       bool
	UnsupportedReason string

	Messages []MQTTMessage

	// NoneRetained is true when the broker held no retained message for the
	// device: an answer ("nothing was retained"), distinct from a broker that
	// could not be checked, which is Unsupported or an error (rule 7).
	NoneRetained bool `json:"none_retained"`

	// Truncated means a cap (message count, bytes, the listen window or the
	// response byte cap) cut the read short, never that it failed.
	Truncated bool

	// Scrubbed counts replacements by category, as on LogExtract.
	Scrubbed map[string]int

	Provenance
}

// MQTTMessage is one scrubbed message. Kind is "state" or "availability".
type MQTTMessage struct {
	Kind          string `json:"kind"`
	Retained      bool   `json:"retained"`
	UntrustedText string `json:"untrusted_text"`
}
