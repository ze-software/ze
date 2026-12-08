// VALIDATES: internal/le/test/crashsig exports the single authoritative list of
// runtime stderr crash signatures, protects it from caller mutation, and matches
// both whole output and individual lines.
// PREVENTS: silent drift between crash signature lists or callers mutating the
// shared signature slice.
package crashsig

import (
	"slices"
	"testing"
)

func TestAllReturnsFreshCopy(t *testing.T) {
	want := []string{
		"slice bounds out of range",
		"panic:",
		"fatal error:",
		"DATA RACE",
		"runtime error:",
		"index out of range",
		"invalid memory address",
		"nil pointer dereference",
	}

	got := All()
	if !slices.Equal(got, want) {
		t.Fatalf("All() = %#v, want %#v", got, want)
	}

	got[0] = "mutated"
	again := All()
	if !slices.Equal(again, want) {
		t.Fatalf("All() after caller mutation = %#v, want %#v", again, want)
	}
}

func TestMatchDetectsEverySignature(t *testing.T) {
	for _, sig := range All() {
		output := "prefix line\n" + sig + " detail\nsuffix line\n"
		got, ok := Match(output)
		if !ok {
			t.Errorf("Match(%q) matched = false, want true", sig)
			continue
		}
		if got != sig {
			t.Errorf("Match(%q) = %q, want %q", sig, got, sig)
		}
	}

	if sig, ok := Match("2026-12-07 INFO Ze running.\nclean exit\n"); ok || sig != "" {
		t.Fatalf("Match(clean) = (%q, %v), want (\"\", false)", sig, ok)
	}
}

func TestMatchLineExtractsMatchingLine(t *testing.T) {
	output := "line 1 ok\nWARNING: DATA RACE at goroutine 12\nline 3 ok\n"
	sig, line, ok := MatchLine(output)
	if !ok {
		t.Fatal("MatchLine() matched = false, want true")
	}
	if sig != "DATA RACE" {
		t.Errorf("MatchLine() signature = %q, want %q", sig, "DATA RACE")
	}
	if line != "WARNING: DATA RACE at goroutine 12" {
		t.Errorf("MatchLine() line = %q, want %q", line, "WARNING: DATA RACE at goroutine 12")
	}

	if sig, line, ok := MatchLine("no crash here\nall clean\n"); ok || sig != "" || line != "" {
		t.Fatalf("MatchLine(clean) = (%q, %q, %v), want (\"\", \"\", false)", sig, line, ok)
	}
}
