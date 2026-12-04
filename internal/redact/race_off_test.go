//go:build !race

package redact

// raceSlowdown scales wall-clock budgets in tests; see race_on_test.go.
const raceSlowdown = 1
