// VALIDATES: every pre-write gate that stands aside for an added Subsystem row
// stands aside for a write whose whole change is one added Split from row in
// the spec's header table with a value the split rule reads, and judges as any
// edit the same row with one more changed line, a second Split from row, a row
// below the header table, or a malformed value; writeLineCitation still judges
// the row.
// PREVENTS: the Split from backfill of approved specs refused for doors,
// source reads, cited paths, mechanisms and daemon proof the row does not
// touch, and a design edit passing those gates under cover of the row.
// Related: specrelocation.go -- writeRelocation, which recognizes the row
package hookruntime

import (
	"strings"
	"testing"
)

// splitFromRow is the row the passing writes add after the Status row.
const splitFromRow = "| Split from | `spec-whole` |\n"

// TestSplitFromRowOnlyEditPassesEachSpecGate is the table, one case per gate
// that stands aside, as TestSubsystemRowOnlyEditPassesEachSpecGate is for the
// Subsystem row. Method: each gate alone (Probe) over the spec with only the
// Split from row added, which passes; then over the same write with one more
// line changed, which draws the refusal the gate gives any edit.
func TestSplitFromRowOnlyEditPassesEachSpecGate(t *testing.T) {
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
			rowed := strings.Replace(test.spec, subsystemStatusRow, subsystemStatusRow+splitFromRow, 1)
			if code, message := probeSubsystemWrite(t, root, test.check, rowed); code != 0 {
				t.Fatalf("%s refused a write that only adds the Split from row (%d):\n%s", test.check, code, message)
			}
			edited := strings.Replace(rowed, test.extra[0], test.extra[1], 1)
			if edited == rowed {
				t.Fatalf("the extra change %q does not apply to the spec", test.extra[0])
			}
			code, message := probeSubsystemWrite(t, root, test.check, edited)
			if code != 2 {
				t.Fatalf("%s let through the Split from row plus one more changed line (%d), want 2:\n%s", test.check, code, message)
			}
			if !strings.Contains(message, test.want) {
				t.Fatalf("%s refused without %q, the refusal it gives the same edit without the row:\n%s", test.check, test.want, message)
			}
		})
	}
}

// TestSplitFromRowIsNoExemptionOutOfShape is the guard on what the exemption
// covers. Method: the mechanisms gate alone over each write that is not one
// well-formed Split from row alone in the header table, which it judges as an
// edit; and writeLineCitation over a row carrying a line citation, which is a
// malformed value and is judged naming that citation.
func TestSplitFromRowIsNoExemptionOutOfShape(t *testing.T) {
	root := subsystemFixture(t, subsystemSpec)
	for name, content := range map[string]string{
		"second row":     strings.Replace(subsystemSpec, subsystemStatusRow, subsystemStatusRow+splitFromRow+"| Split from | spec-other |\n", 1),
		"below table":    subsystemSpec + "\n| Field | Value |\n|-------|-------|\n" + splitFromRow,
		"file suffix":    strings.Replace(subsystemSpec, subsystemStatusRow, subsystemStatusRow+"| Split from | spec-whole.md |\n", 1),
		"no spec prefix": strings.Replace(subsystemSpec, subsystemStatusRow, subsystemStatusRow+"| Split from | whole |\n", 1),
		"with Subsystem": strings.Replace(subsystemSpec, subsystemStatusRow, subsystemStatusRow+"| Subsystem | bgp |\n"+splitFromRow, 1),
	} {
		t.Run(name, func(t *testing.T) {
			code, message := probeSubsystemWrite(t, root, "writeSpecMechanisms", content)
			if code != 2 {
				t.Fatalf("%s passed the mechanisms gate (%d), want 2:\n%s", name, code, message)
			}
			if !strings.Contains(message, "## Existing Mechanisms") {
				t.Fatalf("%s was refused for another reason:\n%s", name, message)
			}
		})
	}

	cited := strings.Replace(subsystemSpec, subsystemStatusRow, subsystemStatusRow+"| Split from | spec-whole (peer.go:40) |\n", 1)
	code, message := probeSubsystemWrite(t, root, "writeLineCitation", cited)
	if code != 2 {
		t.Fatalf("a Split from row carrying a line citation passed (%d), want 2:\n%s", code, message)
	}
	if !strings.Contains(message, "peer.go:40") {
		t.Fatalf("the refusal does not name the citation the row adds:\n%s", message)
	}
}
