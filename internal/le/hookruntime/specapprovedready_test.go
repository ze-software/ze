// VALIDATES: the read gates of a spec edit (writeDesignEvidence,
// writeSpecDoorsRead, writeDocsRead) stand aside for the main session's write
// whose whole change is the Status row from design to ready, of a spec whose
// text on disk Thomas approved, and judge as before the same write plus any
// other changed line, a flip of a text whose digest his approval does not
// hold, a flip with no approval record, and a subagent's flip, which
// writeSpecReady still refuses.
// PREVENTS: a design Thomas approved held at design for reads of doors,
// subsystem pages and producers the flip does not touch, and a design edit,
// an unapproved design or a subagent passing those gates under cover of the
// flip (ai/META-DECISIONS.md, "How agents work").
// Related: specapprovedready.go -- writeApprovedReady, which recognizes the flip
package hookruntime

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/spec/design/designtest"
)

// approvedReadySpec is a spec in design whose edit every read gate refuses
// from a context that read nothing: it names a producer nobody read, in a
// subsystem whose README and primary design document nobody read, under a
// door nobody read.
const approvedReadySpec = "# Spec: widget\n\n" +
	"| Field | Value |\n|-------|-------|\n" +
	"| Status | design |\n| Priority | P1 |\n| Updated | 2026-11-19 |\n\n" +
	"## Task\n\nWidget.\n\n" +
	"## Current Behavior\n\nnothing\n\n" +
	"## Files to Modify\n\n" +
	"- `internal/component/bgp/reactor/peer.go`\n"

// The Status rows of the flip, and the subsystem the spec names.
const (
	approvedDesignRow   = "| Status | design |"
	approvedReadyRow    = "| Status | ready |"
	approvedReadyReadme = "internal/component/bgp/README.md"
)

// approvedReadyGates are the read gates the flip passes, each with the
// refusal it gives the same spec edit otherwise.
var approvedReadyGates = []struct {
	check string
	want  string
}{
	{"writeDesignEvidence", "read the producing source before writing a design/spec"},
	{"writeSpecDoorsRead", doorGateRefusal},
	{"writeDocsRead", approvedReadyReadme},
}

// approvedReadyFixture is a checkout whose HEAD holds the producer the spec
// names, its subsystem's README and primary design document, and the doors,
// with spec on disk at specFixturePath and no approval recorded. The
// subsystem is internal/component/bgp, the immediate child of
// internal/component that owes the README (docindex), so the README sits
// there and not beside the producer, where coverage never looks.
func approvedReadyFixture(t *testing.T, spec string) string {
	t.Helper()
	root := t.TempDir()
	seedCoveredSubsystemFixture(t, root, "internal/component/bgp", "docs/architecture/bgp/engine.md", "")
	writeDoors(t, root)
	writeFixtureFile(t, root, "internal/component/bgp/reactor/peer.go", "package reactor\n")
	writeFixtureFile(t, root, specFixturePath, spec)
	derivedDebtGit(t, root, "init", "-q")
	derivedDebtGit(t, root, "add", "--", "ai", "docs", "internal", "plan")
	derivedDebtGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false",
		"commit", "-q", "-m", "baseline")
	return root
}

// probeApprovedReady runs check alone over a Write of content at
// specFixturePath in root, from the main session (agent "") or a subagent,
// from a context that read nothing.
func probeApprovedReady(t *testing.T, root, agent, check, content string) (int, string) {
	t.Helper()
	code, message, found := Probe(check, Payload{SessionID: "sess-a", AgentID: agent, ToolName: toolWrite, ToolInput: map[string]any{
		"file_path": filepath.Join(root, filepath.FromSlash(specFixturePath)), "content": content,
	}}, root)
	if !found {
		t.Fatalf("no pre-write check is named %s", check)
	}
	return code, message
}

// flipped answers spec with its Status row moved from design to ready.
func flipped(t *testing.T, spec string) string {
	t.Helper()
	ready := strings.Replace(spec, approvedDesignRow, approvedReadyRow, 1)
	if ready == spec {
		t.Fatal("the fixture spec holds no Status design row")
	}
	return ready
}

// seedApproved records Thomas's approval of text for the fixture spec.
func seedApproved(t *testing.T, root, text string) {
	t.Helper()
	if err := designtest.SeedApproval(root, specFixturePath, text, "2026-12-14", "go ahead"); err != nil {
		t.Fatal(err)
	}
}

// TestApprovedFlipToReadyPassesEachReadGate is the exception itself. Method:
// each read gate alone over the main session's Write of the approved spec
// with only its Status moved to ready, which passes with nothing read, and
// writeSpecReady over the same write, which admits it.
func TestApprovedFlipToReadyPassesEachReadGate(t *testing.T) {
	root := approvedReadyFixture(t, approvedReadySpec)
	seedApproved(t, root, approvedReadySpec)
	ready := flipped(t, approvedReadySpec)
	for _, gate := range approvedReadyGates {
		if code, message := probeApprovedReady(t, root, "", gate.check, ready); code != 0 {
			t.Errorf("%s refused the approved design's move to ready with nothing else changed (%d):\n%s", gate.check, code, message)
		}
	}
	if code, message := probeApprovedReady(t, root, "", "writeSpecReady", ready); code != 0 {
		t.Errorf("writeSpecReady refused the approved design's move to ready (%d):\n%s", code, message)
	}
}

// TestApprovedFlipIsGatedOtherwise is each condition of the exception. Method:
// each read gate alone over the main session's flip plus one more changed
// line (the Task, then the Updated row), over a flip of a text whose digest
// the approval does not hold, and over a flip with no approval record; each
// draws the refusal the gate gives any edit.
func TestApprovedFlipIsGatedOtherwise(t *testing.T) {
	ready := flipped(t, approvedReadySpec)
	revised := strings.Replace(approvedReadySpec, "Widget.\n", "Widget, revised.\n", 1)
	cases := []struct {
		name     string
		approved string
		before   string
		after    string
	}{
		{"the flip and a changed Task", approvedReadySpec, approvedReadySpec,
			strings.Replace(ready, "Widget.\n", "Widget, revised.\n", 1)},
		{"the flip and a changed Updated row", approvedReadySpec, approvedReadySpec,
			strings.Replace(ready, "| Updated | 2026-11-19 |", "| Updated | 2026-12-15 |", 1)},
		{"a flip of a text the approval does not hold", approvedReadySpec, revised, flipped(t, revised)},
		{"a flip with no approval record", "", approvedReadySpec, ready},
	}
	for _, test := range cases {
		for _, gate := range approvedReadyGates {
			t.Run(test.name+"/"+gate.check, func(t *testing.T) {
				root := approvedReadyFixture(t, test.before)
				if test.approved != "" {
					seedApproved(t, root, test.approved)
				}
				if test.after == test.before {
					t.Fatal("the case changes nothing")
				}
				code, message := probeApprovedReady(t, root, "", gate.check, test.after)
				if code != 2 {
					t.Fatalf("%s let through %s (%d), want 2:\n%s", gate.check, test.name, code, message)
				}
				if !strings.Contains(message, gate.want) {
					t.Fatalf("%s refused %s without %q, the refusal it gives any edit:\n%s", gate.check, test.name, gate.want, message)
				}
			})
		}
	}
}

// TestApprovedFlipFromSubagentIsRefused keeps the subagent refusal. Method: a
// subagent's Write of the approved spec with only its Status moved to ready;
// writeSpecReady refuses it, and each read gate judges it as any edit.
func TestApprovedFlipFromSubagentIsRefused(t *testing.T) {
	root := approvedReadyFixture(t, approvedReadySpec)
	seedApproved(t, root, approvedReadySpec)
	ready := flipped(t, approvedReadySpec)
	code, message := probeApprovedReady(t, root, "agent-1", "writeSpecReady", ready)
	if code != 2 {
		t.Fatalf("a subagent's move to ready of an approved design passed writeSpecReady (%d), want 2:\n%s", code, message)
	}
	if !strings.Contains(message, "a subagent cannot move a spec to ready") {
		t.Fatalf("writeSpecReady refused the subagent without saying a subagent cannot move a spec to ready:\n%s", message)
	}
	for _, gate := range approvedReadyGates {
		code, message := probeApprovedReady(t, root, "agent-1", gate.check, ready)
		if code != 2 {
			t.Errorf("%s let through a subagent's move to ready (%d), want 2:\n%s", gate.check, code, message)
			continue
		}
		if !strings.Contains(message, gate.want) {
			t.Errorf("%s refused the subagent without %q:\n%s", gate.check, gate.want, message)
		}
	}
}

// TestJudgedFlipToReadyPassesEachReadGate verifies a judged clean design's
// design-to-ready flip passes each read gate from the main session.
func TestJudgedFlipToReadyPassesEachReadGate(t *testing.T) {
	root := approvedReadyFixture(t, approvedReadySpec)
	if err := designtest.SeedJudgment(root, specFixturePath, approvedReadySpec, "approve"); err != nil {
		t.Fatal(err)
	}
	ready := flipped(t, approvedReadySpec)
	for _, gate := range approvedReadyGates {
		if code, message := probeApprovedReady(t, root, "", gate.check, ready); code != 0 {
			t.Errorf("%s refused the judged design's move to ready (%d):\n%s", gate.check, code, message)
		}
	}
}
