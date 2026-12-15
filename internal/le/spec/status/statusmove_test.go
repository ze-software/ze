// VALIDATES: MovesOnlyToReady answers true only for a write whose whole
// change is the metadata Status row from design to ready, and an error for a
// Status that cannot be read.
// PREVENTS: the read gates standing aside for a design edit, another status
// move, or a Status-shaped row outside the metadata table.
package specstatus

import (
	"strings"
	"testing"
)

// moveSpec is a spec in design, with a Status-shaped row in a later table.
const moveSpec = "# Spec: widget\n\n| Field | Value |\n|-------|-------|\n" +
	"| Status | design |\n| Updated | 2026-11-19 |\n\n## Task\n\nWidget.\n\n" +
	"## Notes\n\n| Field | Value |\n|-------|-------|\n| Status | design |\n"

// TestMovesOnlyToReady is the table of writes. Method: each after text
// against moveSpec, or against the before text the case names.
func TestMovesOnlyToReady(t *testing.T) {
	flip := strings.Replace(moveSpec, "| Status | design |", "| Status | ready |", 1)
	cases := []struct {
		name   string
		before string
		after  string
		want   bool
	}{
		{"the Status row alone", moveSpec, flip, true},
		{"the Status row and the Task", moveSpec, strings.Replace(flip, "Widget.", "Widget, revised.", 1), false},
		{"the Status row and the Updated row", moveSpec, strings.Replace(flip, "2026-11-19", "2026-12-15", 1), false},
		{"the Status row and an added line", moveSpec, flip + "more\n", false},
		{"design to in-progress", moveSpec, strings.Replace(moveSpec, "| Status | design |", "| Status | in-progress |", 1), false},
		{"skeleton to ready", strings.Replace(moveSpec, "| Status | design |", "| Status | skeleton |", 1), flip, false},
		{"a Status-shaped row outside the metadata table", moveSpec,
			strings.Replace(moveSpec, "## Notes\n\n| Field | Value |\n|-------|-------|\n| Status | design |",
				"## Notes\n\n| Field | Value |\n|-------|-------|\n| Status | ready |", 1), false},
		{"nothing changed", moveSpec, moveSpec, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, err := MovesOnlyToReady(test.before, test.after)
			if err != nil {
				t.Fatalf("MovesOnlyToReady refused a readable Status: %v", err)
			}
			if got != test.want {
				t.Fatalf("MovesOnlyToReady = %v, want %v", got, test.want)
			}
		})
	}
	if _, err := MovesOnlyToReady(strings.Replace(moveSpec, "| Status | design |\n", "", 1), flip); err == nil {
		t.Fatal("a before text with no Status row was answered without an error")
	}
}
