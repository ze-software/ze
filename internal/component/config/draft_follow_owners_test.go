// Design: docs/architecture/config/change-file-structural-ops.md -- a draft that a stopped resume left behind the change file
// Related: draft_record.go -- FollowOwners

package config

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// followTestOp answers one operation of user, in the session that started at
// hour. Two operations with one name have the same words.
func followTestOp(user string, hour int, name string) StructuralOp {
	return StructuralOp{
		Type: StructuralOpDeleteEntry, User: user, Source: "ssh",
		Time:       time.Date(2026, 12, 27, hour, 0, 0, 0, time.UTC),
		ParentPath: EditTokens{"interface"}, ListName: "dummy", OldKey: name,
	}
}

// VALIDATES: a saved operation gets the session under which the change file has
// its line, when the file has it under no other. Equal lines are counted, so a
// line typed again after the resume stopped is still a new one.
// PREVENTS: a delete or a rename that acts a second time after an interrupted
// resume, and one that takes the operation of another account, or of another
// place that the account connects from.
func TestDraftRecordFollowOwners(t *testing.T) {
	old, now := followTestOp("thomas", 10, "a"), followTestOp("thomas", 11, "a")
	oldB, nowB := followTestOp("thomas", 10, "b"), followTestOp("thomas", 11, "b")
	marie := followTestOp("marie", 10, "a")
	web := followTestOp("thomas", 11, "a")
	web.Source = "web"
	for _, tc := range []struct {
		name                string
		held, pending, want []StructuralOp
		fresh               int // What is new in the session of hour 11.
	}{
		{"moved", []StructuralOp{old, oldB}, []StructuralOp{now, nowB}, []StructuralOp{now, nowB}, 0},
		{"one of two sessions", []StructuralOp{old, old, now}, []StructuralOp{now, now, now}, []StructuralOp{now, now, now}, 0},
		{"typed again", []StructuralOp{old}, []StructuralOp{now, now}, []StructuralOp{now}, 1},
		{"one line for two held", []StructuralOp{old, old}, []StructuralOp{now}, []StructuralOp{now, old}, 0},
		{"one of two moved", []StructuralOp{old, old}, []StructuralOp{old, now}, []StructuralOp{old, now}, 0},
		{"not resumed", []StructuralOp{old}, []StructuralOp{old, now}, []StructuralOp{old}, 1},
		{"nothing filed", []StructuralOp{old}, nil, []StructuralOp{old}, 0},
		{"another account", []StructuralOp{marie, old}, []StructuralOp{now}, []StructuralOp{marie, now}, 0},
		{"another account only", []StructuralOp{marie}, []StructuralOp{now}, []StructuralOp{marie}, 1},
		{"another origin", []StructuralOp{old}, []StructuralOp{web}, []StructuralOp{old}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := &DraftRecord{Held: slices.Clone(tc.held)}
			filed := slices.Clone(tc.pending)

			record.FollowOwners(filed)

			assert.Equal(t, tc.want, record.Held)
			assert.Len(t, record.NewOperations(now.SessionKey(), filed), tc.fresh)
			assert.Equal(t, tc.pending, filed, "the change file is not touched")
		})
	}
}
