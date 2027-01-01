// Design: docs/architecture/config/environment.md -- startup env scan ignores le harness orchestration variables

package env

import "testing"

// TestScanEnvironIgnoresVerifyScopeAndBinVars proves that ZE_BIN, ze.bin,
// ZE_VERIFY_SCOPE_PACKAGES, and ZE_VERIFY_SCOPE_TAGS are treated as le harness
// orchestration variables rather than unrecognized daemon environment settings.
//
// VALIDATES: docs/architecture/config/environment.md -- le orchestration env exclusion
// PREVENTS: CI verify runs emitting doctor-env-unknown-key warnings that mask or break functional tests.
func TestScanEnvironIgnoresVerifyScopeAndBinVars(t *testing.T) {
	res := scanEnviron([]string{
		"ZE_BIN=/tmp/ze",
		"ze.bin=/tmp/ze",
		"ZE_VERIFY_SCOPE_PACKAGES=/tmp/pkgs",
		"ZE_VERIFY_SCOPE_TAGS=/tmp/tags",
		"ZE_UNKNOWN_PROBE=1",
	})

	if len(res.Overlaps) != 0 {
		t.Fatalf("Overlaps = %v, want empty", res.Overlaps)
	}
	if len(res.Deferred) != 1 {
		t.Fatalf("Deferred = %v, want 1 entry (ZE_UNKNOWN_PROBE)", res.Deferred)
	}
	if res.Deferred[0].Name != "ZE_UNKNOWN_PROBE" {
		t.Fatalf("Deferred[0].Name = %q, want %q", res.Deferred[0].Name, "ZE_UNKNOWN_PROBE")
	}
}
