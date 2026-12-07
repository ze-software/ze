// Design: docs/architecture/diagnostics/production-diagnostics.md -- hub flight-recorder startup toggle
// Related: main.go -- flightRecorderEnabled

package hub

import (
	"testing"

	"github.com/ze-software/ze/internal/core/env"
)

// TestFlightRecorderEnabledDefaultAndOverride verifies that hub startup enables
// the Go execution flight recorder by default and disables it when
// ze.flight-recorder is set to false.
//
// VALIDATES: flightRecorderEnabled defaults to true and respects false/true overrides.
// PREVENTS: reverting flight-recorder back to disabled-by-default or ignoring opt-out.
func TestFlightRecorderEnabledDefaultAndOverride(t *testing.T) {
	t.Setenv("ze.flight-recorder", "")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	if !flightRecorderEnabled() {
		t.Fatal("flightRecorderEnabled() = false when ze.flight-recorder is unset, want true")
	}

	t.Setenv("ze.flight-recorder", "false")
	env.ResetCache()
	if flightRecorderEnabled() {
		t.Fatal("flightRecorderEnabled() = true when ze.flight-recorder=false, want false")
	}

	t.Setenv("ze.flight-recorder", "true")
	env.ResetCache()
	if !flightRecorderEnabled() {
		t.Fatal("flightRecorderEnabled() = false when ze.flight-recorder=true, want true")
	}
}
