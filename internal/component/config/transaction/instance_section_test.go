// Design: docs/architecture/config/transaction-protocol.md -- a root has one section for each network instance
// Related: orchestrator.go -- checkOperationRootCoverage and OwnedDiffs, which these tests drive

package transaction

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const instanceRoot = "network/instance/*/static"

// VALIDATES: an operation covers the section of its own instance, so a plugin
// that decomposes one instance and leaves another is refused, by name.
// PREVENTS: a commit that edits two instances and applies one of them.
// MUTATION: key the operations by Root alone in checkOperationRootCoverage and
// the uncovered instance passes.
func TestCoverageIsCheckedForEachInstance(t *testing.T) {
	o := &TxCoordinator{participants: []Participant{{Name: "static-like", Scope: instancekey.Default(), ConfigRoots: []string{instanceRoot}}}}
	diffs := map[string][]DiffSection{instanceRoot: {
		{Root: instanceRoot, NetworkInstance: "blue", Added: "b"},
		{Root: instanceRoot, NetworkInstance: "red", Added: "a"},
	}}
	ops := []ConfigOperation{{ID: "blue", Owner: "static-like", Root: instanceRoot, NetworkInstance: "blue"}}
	err := o.checkOperationRootCoverage(ops, diffs)
	if !errors.Is(err, ErrParticipantRootUncovered) {
		t.Fatalf("one instance of two covered: err = %v, want %v", err, ErrParticipantRootUncovered)
	}
	for _, want := range []string{"static-like", instanceRoot, "network instance red"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not name %q", err, want)
		}
	}
	ops = append(ops, ConfigOperation{ID: "red", Owner: "static-like", Root: instanceRoot, NetworkInstance: "red"})
	if err := o.checkOperationRootCoverage(ops, diffs); err != nil {
		t.Fatalf("both instances covered: %v", err)
	}
}

// VALIDATES: the answers of a participant join the section of their own
// instance, one with no other change adds a section, and the shared diff stays
// as it was.
// PREVENTS: a second instance dropped because its root has an answer, and one
// participant reading the answers of another.
// MUTATION: return only the first section in OwnedDiffs and red or green is
// missing. Write into sections in place of the clone and the shared diff
// changes.
func TestOwnedDiffsKeepsEveryInstance(t *testing.T) {
	section := func(instance, added, resolved string) DiffSection {
		return DiffSection{Root: instanceRoot, NetworkInstance: instance, Added: added, Resolved: resolved}
	}
	shared := map[string][]DiffSection{instanceRoot: {section("blue", "b", ""), section("red", "a", "")}}
	participant := Participant{Name: "static-like", Scope: instancekey.Default(), ConfigRoots: []string{instanceRoot}, Projected: map[rpc.SectionKey]DiffSection{
		section("red", "", "").Key():   section("red", "", "[1]"),
		section("green", "", "").Key(): section("green", "", "[2]"),
	}}
	type row struct{ instance, added, resolved string }
	var got []row
	for _, diff := range participant.OwnedDiffs(instanceRoot, shared) {
		got = append(got, row{diff.NetworkInstance, diff.Added, diff.Resolved})
	}
	if want := []row{{"blue", "b", ""}, {"red", "a", "[1]"}, {"green", "", "[2]"}}; !slices.Equal(got, want) {
		t.Errorf("OwnedDiffs = %v, want %v", got, want)
	}
	if shared[instanceRoot][1].Resolved != "" {
		t.Error("the answer of one participant reached the shared diff")
	}
}
