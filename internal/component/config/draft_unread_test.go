// Design: docs/architecture/config/change-file-structural-ops.md -- what can still be told of a draft that nobody can read
// Related: draft_record.go -- DescribeUnreadDraft

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDescribeUnreadDraft damages one line of a draft that names thomas, alice
// and marie, and one that names nobody else twice.
//
// VALIDATES: AC-20: every account that a line still names is answered, once and
// sorted. An unfinished commit is ruled out only when the record can be read.
// PREVENTS: a question that leaves out a user whose name is there, or says
// nothing of a commit whose note is the damaged line.
func TestDescribeUnreadDraft(t *testing.T) {
	note := "# ze-publishing " + draftTestSession + " none unknown\n"
	held := "# ze-held #alice @web %2026-12-27T10:00:00Z delete-entry interface dummy x\n"
	const broken = "set no-such-setting secret-value\n"
	for _, tt := range []struct {
		name, content string
		users         []string
		mayHoldNote   bool
	}{
		{"every kind of line", draftTestFull() + broken, []string{"alice", "marie", "thomas"}, true},
		{"broken setting, no note", "# ze-draft\n" + held + draftTestBody + broken, []string{"alice", "marie"}, false},
		{"broken setting, readable note", "# ze-draft\n" + note + held + broken, []string{"alice", "thomas"}, true},
		{"damaged note names its session", "# ze-draft\n" + strings.Replace(note, " unknown", "", 1), []string{"thomas"}, true},
		{"damaged start of a line", "# ze-draft\n" + strings.Replace(held, "#alice", "alice", 1) + draftTestBody, []string{"marie"}, true},
		{"unknown record line", "# ze-draft\n# ze-later #alice @web %2026-12-27T10:00:00Z x\n", nil, true},
		{"no header", draftTestBody + draftTestBody, []string{"marie"}, true},
		{"a user with no session", "# ze-draft\n#alice set interface dummy a mtu 1\n" + broken, nil, false},
		{"empty", "", nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, err := ParseDraft(tt.content, NewSetParser(baseTestSchema()))
			require.Error(t, err)
			users, mayHoldNote := DescribeUnreadDraft([]byte(tt.content), baseTestSchema())
			assert.ElementsMatch(t, tt.users, users)
			assert.IsNonDecreasing(t, append([]string{""}, users...))
			assert.Equal(t, tt.mayHoldNote, mayHoldNote)
		})
	}
}
