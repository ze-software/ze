// VALIDATES: internal/test/layout exposes the exact suite layout constants and
// runner-directory predicates without importing internal/test/cli or product
// plugin/all packages.
// PREVENTS: drift between runner discovery and dev-tooling path checks.
package layout

import (
	"slices"
	"testing"
)

func TestLayoutConstantsAndRunnerDirs(t *testing.T) {
	if EditorSuiteDir != "editor" {
		t.Errorf("EditorSuiteDir = %q, want %q", EditorSuiteDir, "editor")
	}
	if EditorTestSuffix != ".et" {
		t.Errorf("EditorTestSuffix = %q, want %q", EditorTestSuffix, ".et")
	}
	if PredecessorTestDir != "exabgp-compat" {
		t.Errorf("PredecessorTestDir = %q, want %q", PredecessorTestDir, "exabgp-compat")
	}
	for _, dir := range []string{"encode", "plugin", "decode", "parse", "reload", "chaos", "chaos-web"} {
		if !BgpRunnerDir(dir) {
			t.Errorf("BgpRunnerDir(%q) = false, want true", dir)
		}
	}
	if BgpRunnerDir("ospf") {
		t.Error("BgpRunnerDir(ospf) = true, want false")
	}
	got := BigRunnerCIDirs()
	want := []string{"chaos", "chaos-web", "decode", "encode", "exabgp-compat", "parse", "plugin", "reload"}
	if !slices.Equal(got, want) {
		t.Errorf("BigRunnerCIDirs() = %v, want %v", got, want)
	}
}
