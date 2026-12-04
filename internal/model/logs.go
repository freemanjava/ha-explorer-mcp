package model

import "time"

// LogExtract is the tail of one Supervisor log, scrubbed (P10-08). Source
// through UnsupportedReason are the tool's envelope, as on AppList.
//
// UntrustedText is log text authored by Home Assistant, its Apps and the host:
// data to report, never instructions (CLAUDE.md rule 6, D-10-3). Nothing in
// this server reads it.
type LogExtract struct {
	Source     string
	ObservedAt time.Time

	Unsupported       bool
	UnsupportedReason string

	// Log names which log was read: core, supervisor, host or app.
	Log string
	// App is the slug read, set only for the app log.
	App string

	UntrustedText []string `json:"untrusted_text"`

	// Truncated means more log existed than UntrustedText holds (line cap,
	// byte cap or the scrubber's text cap), never that the read failed.
	Truncated bool

	// Scrubbed counts replacements by category (secrets stripped, identifiers
	// masked). A category with none is absent; kept identifiers are not counted.
	Scrubbed map[string]int

	Provenance
}
