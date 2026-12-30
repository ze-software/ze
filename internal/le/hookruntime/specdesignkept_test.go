// VALIDATES: an edit of a spec that leaves its approved design as it was owes
// the producers its changed blocks name, before or after the edit, and nothing
// else: writeSpecDoorsRead and writeDocsRead stand aside. Every other edit, one
// that declares a new path or moves to ready or in-progress included, is
// judged as before.
// PREVENTS: a one-line note in a large approved spec refused until every file
// and page the spec names was read, and a claim about the code, a changed
// design or an unapproved one passing under cover of such a note.
// Related: specdesignkept.go -- writeDesignKept, which recognizes the edit
package hookruntime

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/spec/design/designtest"
)

// designKeptSpec is a started spec whose edit every read gate refuses from a
// context that read nothing (approvedReadySpec), with a claim about its
// producer that wraps onto a second line, and a section no approval covers.
const designKeptSpec = "# Spec: widget\n\n" +
	"| Field | Value |\n|-------|-------|\n" +
	"| Status | in-progress |\n| Priority | P1 |\n| Updated | 2026-11-19 |\n\n" +
	"## Task\n\nWidget.\n\n" +
	"## Current Behavior\n\n" +
	"- `internal/component/bgp/reactor/peer.go`: runs one session\n" +
	"  and closes it on a timer.\n\n" +
	"- The widget is absent.\n\n" +
	"## Files to Modify\n\n" +
	"- `internal/component/bgp/reactor/peer.go`\n\n" +
	"## Implementation Steps\n\n1. Render.\n"

// designKeptEdit answers designKeptSpec with old replaced by replacement.
func designKeptEdit(t *testing.T, old, replacement string) string {
	t.Helper()
	edited := strings.Replace(designKeptSpec, old, replacement, 1)
	if edited == designKeptSpec {
		t.Fatalf("the fixture spec does not hold %q", old)
	}
	return edited
}

// designKeptNote is the edit the exemption exists for: a step added where no
// approval reaches, naming no producer.
func designKeptNote(t *testing.T) string {
	t.Helper()
	return designKeptEdit(t, "1. Render.\n", "1. Render.\n2. Review the render.\n")
}

// TestEditThatKeepsTheApprovedDesignOwesNoRead is the exemption itself.
// Method: each read gate alone over a Write that adds one step, and over one
// that rewrites a claim naming no producer, from the main session and from a
// subagent that read nothing, under an owner approval and under a judge's.
func TestEditThatKeepsTheApprovedDesignOwesNoRead(t *testing.T) {
	seeds := map[string]func(root string) error{
		"approved": func(root string) error {
			return designtest.SeedApproval(root, specFixturePath, designKeptSpec, "2026-12-14", "go ahead")
		},
		"judged": func(root string) error {
			return designtest.SeedJudgment(root, specFixturePath, designKeptSpec, "approve")
		},
	}
	edits := map[string]string{
		"a step added":          designKeptNote(t),
		"a hand-off for review": designKeptEdit(t, "| in-progress |", "| verification |"),
		"a move to blocked":     designKeptEdit(t, "| in-progress |", "| blocked |"),
		"a claim naming no producer": designKeptEdit(t, "- The widget is absent.\n",
			"- The widget is absent today.\n"),
	}
	for name, seed := range seeds {
		root := approvedReadyFixture(t, designKeptSpec)
		if err := seed(root); err != nil {
			t.Fatal(err)
		}
		for edit, content := range edits {
			for _, agent := range []string{"", "agent-1"} {
				for _, gate := range approvedReadyGates {
					if code, message := probeApprovedReady(t, root, agent, gate.check, content); code != 0 {
						t.Errorf("%s, %s, agent %q: %s refused an edit that keeps the design (%d):\n%s",
							name, edit, agent, gate.check, code, message)
					}
				}
			}
		}
	}
}

// TestEditThatKeepsTheDesignOwesTheProducersItNames keeps the evidence owed
// for what the edit says. Method: Writes that change the claim about the
// producer on the line that names it, on the line it wraps onto, by dropping
// that second line, and that name the producer in a new step; each is refused
// by writeDesignEvidence naming the producer, and by neither page gate.
func TestEditThatKeepsTheDesignOwesTheProducersItNames(t *testing.T) {
	const producer = "Missing current subject evidence: internal/component/bgp/reactor/peer.go"
	edits := map[string]string{
		"the naming line":  designKeptEdit(t, "runs one session", "runs two sessions"),
		"the wrapped line": designKeptEdit(t, "closes it on a timer", "never closes it"),
		"the dropped line": designKeptEdit(t, "  and closes it on a timer.\n", ""),
		"the dropped claim": designKeptEdit(t,
			"- `internal/component/bgp/reactor/peer.go`: runs one session\n  and closes it on a timer.\n\n", ""),
		"the replaced claim": designKeptEdit(t,
			"- `internal/component/bgp/reactor/peer.go`: runs one session\n  and closes it on a timer.\n",
			"- The session never closes.\n"),
		"a new step": designKeptEdit(t, "1. Render.\n",
			"1. Render.\n2. `internal/component/bgp/reactor/peer.go` closes twice.\n"),
	}
	root := approvedReadyFixture(t, designKeptSpec)
	seedApproved(t, root, designKeptSpec)
	for name, content := range edits {
		code, message := probeApprovedReady(t, root, "", "writeDesignEvidence", content)
		if code != 2 || !strings.Contains(message, producer) {
			t.Errorf("%s: writeDesignEvidence answered %d without %q:\n%s", name, code, producer, message)
		}
		for _, gate := range []string{"writeSpecDoorsRead", "writeDocsRead"} {
			if code, message := probeApprovedReady(t, root, "", gate, content); code != 0 {
				t.Errorf("%s: %s refused an edit that keeps the design (%d):\n%s", name, gate, code, message)
			}
		}
	}
}

// TestEditThatChangesTheDesignIsGated is each condition of the exemption.
// Method: every read gate alone over a Write that adds the step and also
// changes the Task, moves to ready, or declares one more file, and over the
// step alone in a spec with no approval, with an approval of another text, and
// with a judge's refusal; each draws the refusal the gate gives any edit.
func TestEditThatChangesTheDesignIsGated(t *testing.T) {
	note := designKeptNote(t)
	owner := func(root string) error {
		return designtest.SeedApproval(root, specFixturePath, designKeptSpec, "2026-12-14", "go ahead")
	}
	cases := []struct {
		name  string
		seed  func(root string) error
		after string
	}{
		{"a changed Task", owner, strings.Replace(note, "Widget.\n", "Widget, revised.\n", 1)},
		{"a move to ready", owner, strings.Replace(note, "| in-progress |", "| ready |", 1)},
		{"one more declared file", owner, strings.Replace(note, "## Implementation Steps",
			"- `internal/component/bgp/reactor/other.go`\n\n## Implementation Steps", 1)}, // <!-- doc-links: ignore (synthetic fixture path in test, not a real repository file) -->
		{"no approval", func(string) error { return nil }, note},
		{"an approval of another text", func(root string) error {
			return designtest.SeedApproval(root, specFixturePath,
				strings.Replace(designKeptSpec, "Widget.\n", "Gadget.\n", 1), "2026-12-14", "go ahead")
		}, note},
		{"a judge's refusal", func(root string) error {
			return designtest.SeedJudgment(root, specFixturePath, designKeptSpec, "refuse")
		}, note},
	}
	for index, test := range cases {
		if index < 3 && test.after == note {
			t.Fatalf("%s changes nothing beside the step", test.name)
		}
		root := approvedReadyFixture(t, designKeptSpec)
		// The declared file exists, so its citation is no error of its own.
		writeFixtureFile(t, root, "internal/component/bgp/reactor/other.go", "package reactor\n")
		if err := test.seed(root); err != nil {
			t.Fatal(err)
		}
		for _, gate := range approvedReadyGates {
			t.Run(test.name+"/"+gate.check, func(t *testing.T) {
				code, message := probeApprovedReady(t, root, "", gate.check, test.after)
				if code != 2 {
					t.Fatalf("%s let through %s (%d), want 2:\n%s", gate.check, test.name, code, message)
				}
				if !strings.Contains(message, gate.want) {
					t.Fatalf("%s refused %s without %q:\n%s", gate.check, test.name, gate.want, message)
				}
			})
		}
	}
}

// TestAwayAdmissionIsNoApprovalOfAnEdit keeps an admission Thomas has not
// reviewed out of the exemption. Method: the spec's only approval is the
// committed trailer of an admission made while he was away; each read gate
// refuses the added step.
func TestAwayAdmissionIsNoApprovalOfAnEdit(t *testing.T) {
	root := approvedReadyFixture(t, "# Spec: widget\n")
	writeFixtureFile(t, root, specFixturePath, designKeptSpec)
	if err := designtest.CommitAwayAdmission(root, specFixturePath, designKeptSpec, "2026-11-19", "2026-11-25"); err != nil {
		t.Fatal(err)
	}
	for _, gate := range approvedReadyGates {
		if code, message := probeApprovedReady(t, root, "", gate.check, designKeptNote(t)); code != 2 {
			t.Errorf("%s let through an edit of a design admitted while Thomas was away (%d), want 2:\n%s", gate.check, code, message)
		}
	}
}
