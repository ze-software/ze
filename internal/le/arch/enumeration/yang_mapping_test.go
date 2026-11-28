// Design: docs/architecture/config/yang-config-design.md -- model and parser enum agreement

package archenumeration

import (
	"strings"
	"testing"
)

// VALIDATES: the gate compares a mapped switch with a two-value leaf in the registered model.
// PREVENTS: a missing model value and a stale Go case passing the enumeration check together.
func TestEveryYANGEnumMappingAgrees(t *testing.T) {
	found := fixtureFindings(t, "yang-mapping")
	wantOneCopy(t, found, "YANG enumerations", "recordTranscript")
	if len(found) != 1 {
		t.Fatalf("want only the mapping mismatch, got:\n%s", found.Text())
	}
	if found[0].File != "transcript.go" {
		t.Errorf("finding names %q, want transcript.go", found[0].File)
	}
	report := found.Text()
	for _, want := range []string{"ze-hub-conf/environment/cli/transcript", "disabled", "stale-mode"} {
		if !strings.Contains(report, want) {
			t.Errorf("finding omits %q:\n%s", want, report)
		}
	}
}
