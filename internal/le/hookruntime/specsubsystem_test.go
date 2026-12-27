// VALIDATES: every pre-write gate that judges text a spec edit leaves
// unchanged stands aside for a write whose whole change is one added Subsystem
// row in the spec's header table, and judges the same write plus one more
// changed line as it judges any edit; writeLineCitation still judges the row.
// PREVENTS: the Subsystem backfill of the release specs refused for doors,
// source reads, cited paths, mechanisms and daemon proof the row does not
// touch, and a design edit passing those gates under cover of the row.
// Related: specrelocation.go -- writeRelocation, which recognizes the row
package hookruntime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// subsystemSpec is a spec every gate below refuses an edit of: it cites a
// source line in prose, names a daemon source nobody read under a door nobody
// read, and claims a design with no Existing Mechanisms section.
const subsystemSpec = "# Spec: widget\n\n" +
	"| Field | Value |\n|-------|-------|\n" +
	"| Status | design |\n| Priority | P1 |\n| Updated | 2026-11-19 |\n\n" +
	"## Task\n\n" +
	"Widget. session.go:12 is where the work starts.\n\n" +
	"## Current Behavior\n\nnothing\n\n" +
	"## Files to Modify\n\n" +
	"- `internal/component/bgp/reactor/peer.go`\n"

// subsystemStatusRow is the header row the Subsystem row is written after.
const subsystemStatusRow = "| Status | design |\n"

// subsystemFixture is a checkout whose HEAD holds the producer the spec
// names and the doors, with spec on disk at specFixturePath.
func subsystemFixture(t *testing.T, spec string) string {
	t.Helper()
	root := t.TempDir()
	writeDoors(t, root)
	writeFixtureFile(t, root, "internal/component/bgp/reactor/peer.go", "package reactor\n")
	writeFixtureFile(t, root, specFixturePath, spec)
	derivedDebtGit(t, root, "init", "-q")
	derivedDebtGit(t, root, "add", "--", "ai", "internal", "plan")
	derivedDebtGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false",
		"commit", "-q", "-m", "baseline")
	return root
}

// probeSubsystemWrite runs check alone over a subagent's Write of content at
// specFixturePath in root, from a context that read nothing.
func probeSubsystemWrite(t *testing.T, root, check, content string) (int, string) {
	t.Helper()
	code, message, found := Probe(check, Payload{SessionID: "sess-a", AgentID: "agent-1", ToolName: toolWrite, ToolInput: map[string]any{
		"file_path": filepath.Join(root, filepath.FromSlash(specFixturePath)), "content": content,
	}}, root)
	if !found {
		t.Fatalf("no pre-write check is named %s", check)
	}
	return code, message
}

// TestSubsystemRowOnlyEditPassesEachSpecGate is the table, one case per gate
// that stands aside. Method: each gate alone (Probe) over the spec with only
// the Subsystem row added, which passes; then over the same write with one
// more line changed, which draws the refusal the gate gives any edit.
func TestSubsystemRowOnlyEditPassesEachSpecGate(t *testing.T) {
	daemonSpec := strings.Replace(subsystemSpec, "## Files to Modify",
		mechanismsSection+"## Data Flow\n\nflow\n\n## Files to Modify", 1)
	revised := [2]string{"Widget. session.go:12", "Widget, revised. session.go:12"}
	cases := []struct {
		check string
		spec  string
		extra [2]string
		want  string
	}{
		{"writeLineCitation", subsystemSpec, revised, "line-number citation in prose"},
		{"writeDesignEvidence", subsystemSpec, revised, "read the producing source before writing a design/spec"},
		{"writeSpecDoorsRead", subsystemSpec, revised, doorGateRefusal},
		{"writeSpecMechanisms", subsystemSpec, revised, "## Existing Mechanisms"},
		{"writeSpecMechanisms", daemonSpec, revised, "Daemon-path changes must reference a functional test file"},
		{"writeSpecReady", subsystemSpec, [2]string{subsystemStatusRow, "| Status | ready |\n"}, "a subagent cannot move a spec to ready"},
		{"writeSpecWIP", subsystemSpec, [2]string{subsystemStatusRow, "| Status | in-progress |\n"}, "./le spec claim spec-widget.md"},
	}
	for _, test := range cases {
		t.Run(test.check+"/"+test.want, func(t *testing.T) {
			root := subsystemFixture(t, test.spec)
			rowed := strings.Replace(test.spec, subsystemStatusRow, subsystemStatusRow+"| Subsystem | bgp |\n", 1)
			if code, message := probeSubsystemWrite(t, root, test.check, rowed); code != 0 {
				t.Fatalf("%s refused a write that only adds the Subsystem row (%d):\n%s", test.check, code, message)
			}
			edited := strings.Replace(rowed, test.extra[0], test.extra[1], 1)
			if edited == rowed {
				t.Fatalf("the extra change %q does not apply to the spec", test.extra[0])
			}
			code, message := probeSubsystemWrite(t, root, test.check, edited)
			if code != 2 {
				t.Fatalf("%s let through the Subsystem row plus one more changed line (%d), want 2:\n%s", test.check, code, message)
			}
			if !strings.Contains(message, test.want) {
				t.Fatalf("%s refused without %q, the refusal it gives the same edit without the row:\n%s", test.check, test.want, message)
			}
		})
	}
}

// TestSubsystemRowIsStillJudgedAsProse is the guard on what the gates still
// read. Method: writeLineCitation alone over a write that adds a Subsystem row
// carrying a line citation, which it refuses naming that row and not the
// citation the spec held before; and a second Subsystem row, which is no
// row-only edit, so the mechanisms gate judges it.
func TestSubsystemRowIsStillJudgedAsProse(t *testing.T) {
	root := subsystemFixture(t, subsystemSpec)
	cited := strings.Replace(subsystemSpec, subsystemStatusRow, subsystemStatusRow+"| Subsystem | bgp (peer.go:40) |\n", 1)
	code, message := probeSubsystemWrite(t, root, "writeLineCitation", cited)
	if code != 2 {
		t.Fatalf("a Subsystem row carrying a line citation passed (%d), want 2:\n%s", code, message)
	}
	if !strings.Contains(message, "peer.go:40") {
		t.Fatalf("the refusal does not name the citation the row adds:\n%s", message)
	}
	if strings.Contains(message, "session.go:12") {
		t.Fatalf("the refusal names a citation the spec held before the row:\n%s", message)
	}

	twice := strings.Replace(subsystemSpec, subsystemStatusRow, subsystemStatusRow+"| Subsystem | bgp |\n| Subsystem | ospf |\n", 1)
	if code, message := probeSubsystemWrite(t, root, "writeSpecMechanisms", twice); code != 2 {
		t.Fatalf("a write adding two Subsystem rows passed the mechanisms gate (%d), want 2:\n%s", code, message)
	}
}

// TestSubsystemConflictResolutionPassesEachSpecGate is the defect a rebase met:
// spec-config-archive-location-credentials gained a
// different Subsystem row on each side, and keeping one of them was refused
// for doors, sources and mechanisms the row does not touch. Method: each gate
// alone over a spec whose header table holds that conflict block, written back
// with one row, which passes; with one more changed line, which draws the
// refusal the gate gives any edit; and with both rows kept, which is no
// row-only edit, so the mechanisms gate judges it.
func TestSubsystemConflictResolutionPassesEachSpecGate(t *testing.T) {
	const block = "<<<<<<< HEAD\n| Subsystem | bgp |\n=======\n| Subsystem | ospf |\n>>>>>>> 1234567 (plan: x)\n"
	conflicted := strings.Replace(subsystemSpec, subsystemStatusRow, subsystemStatusRow+block, 1)
	resolved := strings.Replace(subsystemSpec, subsystemStatusRow, subsystemStatusRow+"| Subsystem | ospf |\n", 1)
	revised := strings.Replace(resolved, "Widget. session.go:12", "Widget, revised. session.go:12", 1)
	cases := []struct {
		check string
		want  string
	}{
		{"writeLineCitation", "line-number citation in prose"},
		{"writeDesignEvidence", "read the producing source before writing a design/spec"},
		{"writeSpecDoorsRead", doorGateRefusal},
		{"writeSpecMechanisms", "## Existing Mechanisms"},
	}
	for _, test := range cases {
		t.Run(test.check, func(t *testing.T) {
			root := subsystemFixture(t, conflicted)
			if code, message := probeSubsystemWrite(t, root, test.check, resolved); code != 0 {
				t.Fatalf("%s refused a conflict resolved to one Subsystem row (%d):\n%s", test.check, code, message)
			}
			code, message := probeSubsystemWrite(t, root, test.check, revised)
			if code != 2 {
				t.Fatalf("%s let through the resolution plus one more changed line (%d), want 2:\n%s", test.check, code, message)
			}
			if !strings.Contains(message, test.want) {
				t.Fatalf("%s refused without %q, the refusal it gives the same edit without the conflict:\n%s", test.check, test.want, message)
			}
		})
	}
	root := subsystemFixture(t, conflicted)
	both := strings.Replace(subsystemSpec, subsystemStatusRow, subsystemStatusRow+"| Subsystem | bgp |\n| Subsystem | ospf |\n", 1)
	if code, message := probeSubsystemWrite(t, root, "writeSpecMechanisms", both); code != 2 {
		t.Fatalf("a resolution keeping both Subsystem rows passed the mechanisms gate (%d), want 2:\n%s", code, message)
	}
}

// TestFilesToCreatePathIsNewWhereverTheSpecCitesIt is the defect the backfill
// met: plan/release/fixes/spec-rfc4861-ze-owned-must-gaps.md lists
// internal/core/ndp/rs.go under Files to Create and cites it in Current
// Behavior, and the design-source gate refused it there as a producer git
// history never deleted. Method: designSubjects over that shape, then over the
// same spec without the Files to Create entry, which still refuses.
func TestFilesToCreatePathIsNewWhereverTheSpecCitesIt(t *testing.T) {
	root := subsystemFixture(t, subsystemSpec)
	repository, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer repository.Close() //nolint:errcheck // read-only fixture root

	const created = "## Files to Create\n\n- `internal/core/ndp/rs.go` - shared validator\n" // <!-- doc-links: ignore (a file the fixture spec declares it creates) -->
	spec := strings.Replace(subsystemSpec, "## Current Behavior\n\nnothing\n",
		"## Current Behavior\n\nPromote the validator to `internal/core/ndp/rs.go`.\n", 1) + "\n" + created // <!-- doc-links: ignore (a file the fixture spec declares it creates) -->
	subjects, err := designSubjects(context{root: root}, repository, spec, spec, false)
	if err != nil {
		t.Fatalf("a path the spec declares it creates was owed as an existing producer: %v", err)
	}
	for _, subject := range subjects {
		if subject == "internal/core/ndp/rs.go" {
			t.Fatalf("the new file is owed a read: %v", subjects)
		}
	}

	undeclared := strings.Replace(spec, created, "", 1)
	if _, err := designSubjects(context{root: root}, repository, undeclared, undeclared, false); err == nil || !strings.Contains(err.Error(), "git history never deleted it") {
		t.Fatalf("an absent Current Behavior path the spec does not create = %v, want the never-deleted refusal", err)
	}
}
