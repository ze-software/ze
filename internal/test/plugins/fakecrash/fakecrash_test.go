// VALIDATES: fakecrash parses every declared selftest fault mode cleanly and
// refuses any unrecognized mode value instead of falling back to clean.
// PREVENTS: a typo in ZE_TEST_FAKECRASH_MODE silently running clean mode and
// turning a selftest fault case vacuous.
package fakecrash

import "testing"

func TestParseModeAcceptsDeclaredModesAndRefusesUnknown(t *testing.T) {
	cases := []struct {
		raw  string
		want crashMode
	}{
		{"", modeClean},
		{ModeClean, modeClean},
		{ModeGoroutinePanic, modeGoroutinePanic},
		{ModeCallbackPanic, modeCallbackPanic},
		{ModeImmediateExit, modeImmediateExit},
		{ModeDataRace, modeDataRace},
		{ModeRefuse, modeRefuse},
		{ModeMidHoldExit, modeMidHoldExit},
		{ModeUncleanStop, modeUncleanStop},
	}

	for _, tc := range cases {
		got, err := parseMode(tc.raw)
		if err != nil {
			t.Errorf("parseMode(%q) returned unexpected error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseMode(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}

	if got, err := parseMode("not-a-mode"); err == nil || got != modeUnspecified {
		t.Fatalf("parseMode(unknown) = (%d, %v), want (%d, non-nil error)", got, err, modeUnspecified)
	}
}
