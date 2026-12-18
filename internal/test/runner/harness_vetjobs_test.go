// Design: docs/architecture/testing/runner-architecture.md -- what a test child inherits

package runner

import (
	"strings"
	"testing"
)

// TestNoTestChildGetsTheVetJobsOfItsRunner builds the environment of a child.
// VALIDATES: neither spelling of the vet core count reaches a test child.
// PREVENTS: overlapping tests that run `le rfc check` each compiling on every
// core of the gating runner.
func TestNoTestChildGetsTheVetJobsOfItsRunner(t *testing.T) {
	t.Setenv("ZE_VET_JOBS", "4")
	t.Setenv("ze.vet.jobs", "4")
	for _, entry := range childEnv() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(strings.ReplaceAll(name, ".", "_"), "ZE_VET_JOBS") {
			t.Errorf("the child environment carries %q", entry)
		}
	}
}
