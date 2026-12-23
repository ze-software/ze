// Design: docs/features/test-health.md -- the test health page
// Related: collect.go -- collectKnownFailures

package testhealth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: the metric over the known-failures directory is named for what it
// counts, the undiagnosed failures somebody filed, and its text says that it
// is not the number of tests that fail in CI and where CI shows that.
// PREVENTS: one filed failure read as "one test is failing" while CI is red.
func TestKnownFailuresMetricIsNamedForWhatItCounts(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, filepath.FromSlash(knownFailures))
	if err := os.MkdirAll(directory, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"README.md":       "# Known Failures\n",
		"verify-timer.md": "# verify: TestTimer\n\nThe mechanism is not known.\n",
	} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	filed, err := collectKnownFailures(newTree(root))
	if err != nil {
		t.Fatal(err)
	}
	absent, err := collectKnownFailures(newTree(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if filed.Value != "1" {
		t.Errorf("one filed failure counts %q, want 1", filed.Value)
	}
	const label = "Undiagnosed test failures on file"
	if filed.Label != label || absent.Label != label {
		t.Errorf("labels = %q and %q, want %q", filed.Label, absent.Label, label)
	}
	for _, want := range []string{"not the number of tests that fail in CI", "https://github.com/ze-software/ze/actions/workflows/verify.yml"} {
		if !strings.Contains(filed.Detail, want) {
			t.Errorf("the detail does not say %q: %q", want, filed.Detail)
		}
	}
}
