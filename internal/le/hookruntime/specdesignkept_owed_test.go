// VALIDATES: what an edit that keeps an approved design still owes: each
// producer a changed statement names, wherever the spec states it, and none
// that only a neighboring statement names.
// PREVENTS: a claim about a file no file section lists passing unread, and one
// changed bullet asking for the producers of the whole list.
// Related: specdesignkept.go -- changedSubjects and changedBlocks
// Related: specdesignkept_test.go -- the exemption, its conditions and the fixture spec
package hookruntime

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestDesignKeptOwesAProducerNoFileSectionLists judges a claim by the file it
// is about and not by the sections that list the file. Method: a Write that
// adds a step naming a producer the spec cites nowhere else, by its full path
// and by its package-relative name, is refused naming that producer and not
// the one of the unchanged claim; a step naming a file not written yet passes.
func TestDesignKeptOwesAProducerNoFileSectionLists(t *testing.T) {
	const unlisted = "internal/component/bgp/reactor/unlisted.go"
	root := approvedReadyFixture(t, designKeptSpec)
	writeFixtureFile(t, root, unlisted, "package reactor\n")
	derivedDebtGit(t, root, "add", "--", unlisted)
	seedApproved(t, root, designKeptSpec)
	for _, named := range []string{unlisted, "reactor/unlisted.go"} {
		content := designKeptEdit(t, "1. Render.\n", "1. Render.\n2. `"+named+"` closes twice.\n")
		code, message := probeApprovedReady(t, root, "", "writeDesignEvidence", content)
		if code != 2 || !strings.Contains(message, "Missing current subject evidence: "+unlisted+"\n") {
			t.Errorf("a claim about %s was not judged by that file alone (%d):\n%s", named, code, message)
		}
	}
	planned := designKeptEdit(t, "1. Render.\n", "1. Render.\n2. Write `internal/component/bgp/reactor/planned.go`.\n") // <!-- doc-links: ignore (synthetic fixture path in test, not a real repository file) -->
	if code, message := probeApprovedReady(t, root, "", "writeDesignEvidence", planned); code != 0 {
		t.Errorf("a file not written yet was owed (%d):\n%s", code, message)
	}
}

// TestDesignKeptJudgesTheEditTool runs the exemption over the Edit tool, whose
// text is a fragment of the spec. Method: an Edit that adds a step passes each
// gate, and one that rewrites the wrapped line of a claim owes its producer.
func TestDesignKeptJudgesTheEditTool(t *testing.T) {
	root := approvedReadyFixture(t, designKeptSpec)
	seedApproved(t, root, designKeptSpec)
	probe := func(check, old, replacement string) (int, string) {
		code, message, found := Probe(check, Payload{SessionID: "sess-a", ToolName: toolEdit, ToolInput: map[string]any{
			"file_path":  filepath.Join(root, filepath.FromSlash(specFixturePath)),
			"old_string": old, "new_string": replacement,
		}}, root)
		if !found {
			t.Fatalf("no pre-write check is named %s", check)
		}
		return code, message
	}
	for _, gate := range approvedReadyGates {
		if code, message := probe(gate.check, "1. Render.\n", "1. Render.\n2. Review.\n"); code != 0 {
			t.Errorf("%s refused an Edit that keeps the design (%d):\n%s", gate.check, code, message)
		}
	}
	code, message := probe("writeDesignEvidence", "closes it on a timer", "never closes it")
	if code != 2 || !strings.Contains(message, "reactor/peer.go") {
		t.Errorf("an Edit of a claim's wrapped line owed no producer (%d):\n%s", code, message)
	}
}

// TestChangedBlocksHoldsOneStatement pins where one statement ends. Method:
// each pair of texts differs in one statement; the answer is that statement
// whole and none of its neighbors.
func TestChangedBlocksHoldsOneStatement(t *testing.T) {
	cases := []struct {
		name, current, proposed, want string
	}{
		{"adjacent bullets", "- a one\n- b two\n", "- a one\n- b new\n", "- b new"},
		{"adjacent numbered steps", "1. a one\n2. b two\n", "1. a one\n2. b new\n", "2. b new"},
		{"numbered with a parenthesis", "1) a one\n2) b two\n", "1) a one\n2) b new\n", "2) b new"},
		{"table rows", "| a | one |\n| b | two |\n", "| a | one |\n| b | new |\n", "| b | new |"},
		{"a second paragraph", "- a one\n\n  more\n- b two\n", "- a one\n\n  less\n- b two\n", "- a one\n  less"},
		{"a nested item", "- a one\n  - in\n- b two\n", "- a one\n  - out\n- b two\n", "- a one\n  - out"},
		{"a wrapped number", "a one in\n1999 it was\n", "a one in\n2000 it was\n", "a one in\n2000 it was"},
		{"a removed bullet", "- a one\n- b two\n", "- a one\n", ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := changedBlocks(test.current, test.proposed); got != test.want {
				t.Errorf("changedBlocks answered %q, want %q", got, test.want)
			}
		})
	}
}
