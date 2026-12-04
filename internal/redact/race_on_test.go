//go:build race

package redact

// raceSlowdown scales wall-clock budgets in tests: the race detector
// instruments every memory access, and the regexp engine is little else.
const raceSlowdown = 10
