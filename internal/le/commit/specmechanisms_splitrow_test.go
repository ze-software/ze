// Design: docs/contributing/spec-workflow.md -- the Split from row, and the row-only edit the Existing Mechanisms gate does not judge
// Related: specmechanisms.go -- specTextUnedited, which recognizes the row
//
// VALIDATES: the Existing Mechanisms gate leaves unjudged a committed spec
// whose whole change is one added Split from row in its header table with a
// value the split rule reads, and judges it as any edit when the row comes
// with another changed line, a second Split from row, a row below the header
// table, or a malformed value.
// PREVENTS: the Split from backfill of approved specs refused for a section
// the row does not touch, and a design edit passing the gate under cover of
// the row.
package commit

import (
	"strings"
	"testing"
)

// TestSplitFromRowOnlyEditIsNotJudgedByTheMechanismsGate is the table. Method:
// commit commitMechanismsSpec, a ready spec with no Existing Mechanisms
// section that the gate refuses as an edit, then carry it with the row added.
func TestSplitFromRowOnlyEditIsNotJudgedByTheMechanismsGate(t *testing.T) {
	const file = "plan/post-release/engineering/spec-split-row.md"
	const status = "| Status | ready |\n"
	if !strings.Contains(commitMechanismsSpec, status) {
		t.Fatal("the fixture no longer holds the Status row the Split from row is written after")
	}
	rowed := func(rows string) string {
		return strings.Replace(commitMechanismsSpec, status, status+rows, 1)
	}
	for _, test := range []struct {
		name   string
		body   string
		judged bool
	}{
		{"row alone", rowed("| Split from | `spec-whole` |\n"), false},
		{"row alone, bare value", rowed("| Split from | spec-whole |\n"), false},
		{"row and another changed line", strings.Replace(rowed("| Split from | `spec-whole` |\n"), "nothing", "something", 1), true},
		{"second Split from row", rowed("| Split from | spec-whole |\n| Split from | spec-other |\n"), true},
		{"row below the header table", commitMechanismsSpec + "\n| Split from | spec-whole |\n", true},
		{"malformed value", rowed("| Split from | spec-whole.md |\n"), true},
		{"Split from and Subsystem rows together", rowed("| Subsystem | bgp |\n| Split from | spec-whole |\n"), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := newCommitRepository(t)
			writeMechanismsFixture(t, root, file, commitMechanismsSpec)
			runCommitGit(t, root, "add", "--", file)
			runCommitGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t",
				"-c", "commit.gpgsign=false", "commit", "-q", "-m", "spec baseline")
			writeMechanismsFixture(t, root, file, test.body)

			err := specMechanismsRefusal(root, []string{file}, nil, nil, "HEAD")
			if !test.judged {
				if err != nil {
					t.Fatalf("a write that only adds the Split from row was judged: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "Missing required section: ## Existing Mechanisms -- "+file) {
				t.Fatalf("the edit escaped the mechanisms judgment: %v", err)
			}
		})
	}
}

// TestSubsystemRowOnlyEditIsStillNotJudgedByTheMechanismsGate keeps the first
// exempt row as it was: one added Subsystem row alone is no edit.
func TestSubsystemRowOnlyEditIsStillNotJudgedByTheMechanismsGate(t *testing.T) {
	const file = "plan/post-release/engineering/spec-subsystem-row.md"
	root := newCommitRepository(t)
	writeMechanismsFixture(t, root, file, commitMechanismsSpec)
	runCommitGit(t, root, "add", "--", file)
	runCommitGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t",
		"-c", "commit.gpgsign=false", "commit", "-q", "-m", "spec baseline")
	writeMechanismsFixture(t, root, file,
		strings.Replace(commitMechanismsSpec, "| Status | ready |\n", "| Status | ready |\n| Subsystem | bgp |\n", 1))

	if err := specMechanismsRefusal(root, []string{file}, nil, nil, "HEAD"); err != nil {
		t.Fatalf("a write that only adds the Subsystem row was judged: %v", err)
	}
}
