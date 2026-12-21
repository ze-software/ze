// Related: closure.go -- ClosedStems, relocatedSpecs, renamedSpecs, splitSpecs, splitDeclaration
//
// The goal is the one rule every reader of a closure applies: a removed spec
// is a closure, a move between buckets, a pure stem rename and a declared
// split are not. Each test drives ClosedStems over a population and two
// in-memory sides, so the rule is judged without git; the commit gate's tests
// drive the same rule through a fixture repository.
package specpath

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// memorySides answers each side from a map: a path the map lacks is absent.
func memorySides(before, after map[string]string) Sides {
	side := func(texts map[string]string) Side {
		return func(path string) (string, bool, string) {
			text, present := texts[path]
			return text, present, ""
		}
	}
	return Sides{Before: side(before), After: side(after)}
}

// TestARemovedSpecIsAClosure: a spec removed and carried nowhere is closed,
// and a commit may close several, which only the commit gate refuses.
func TestARemovedSpecIsAClosure(t *testing.T) {
	removed := []string{"plan/release/fixes/spec-b.md", "plan/post-release/features/spec-a.md", "plan/release/fixes/notes.txt"}
	stems, err := ClosedStems(removed, removed, memorySides(nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "b"}; !reflect.DeepEqual(stems, want) {
		t.Fatalf("ClosedStems = %v, want %v: two removed specs, and a removed non-spec closes nothing", stems, want)
	}
}

// TestABucketMoveIsNoClosure: the same file name removed from one bucket and
// carried in another is a relocation, in either direction.
func TestABucketMoveIsNoClosure(t *testing.T) {
	paths := []string{"plan/post-release/features/spec-moved.md", "plan/release/fixes/spec-back.md"}
	removed := []string{"plan/release/fixes/spec-moved.md", "plan/post-release/engineering/spec-back.md"}
	stems, err := ClosedStems(append(paths, removed...), removed, memorySides(nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(stems) != 0 {
		t.Fatalf("ClosedStems = %v, want none: each removal is a move between buckets", stems)
	}
}

// TestAStemRenameIsNoClosureAndAnEditedOneIs: a new spec whose text is the
// removed spec's with the stem replaced is a rename; one edit more makes the
// removal a closure, because a closure never carries its text verbatim.
func TestAStemRenameIsNoClosureAndAnEditedOneIs(t *testing.T) {
	const gone = "plan/release/fixes/spec-old-name.md"
	const added = "plan/release/fixes/spec-new-name.md"
	oldText := "# Spec: old-name\n\nSee spec-old-name.md.\n"
	renamedText := strings.ReplaceAll(oldText, "old-name", "new-name")
	for name, tc := range map[string]struct {
		after string
		want  []string
	}{
		"pure rename":   {after: renamedText, want: nil},
		"edited rename": {after: renamedText + "One more line.\n", want: []string{"old-name"}},
	} {
		t.Run(name, func(t *testing.T) {
			sides := memorySides(map[string]string{gone: oldText}, map[string]string{added: tc.after})
			stems, err := ClosedStems([]string{added, gone}, []string{gone}, sides)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(stems, tc.want) {
				t.Fatalf("ClosedStems = %v, want %v", stems, tc.want)
			}
		})
	}
}

// TestPriorPathsNamesTheSpecEachCarriedOneContinues: a caller that compares a
// carried spec with its parent text finds the old path of a moved spec, edited
// or not, of a renamed one and of every piece of a split. A spec edited in
// place, a new one and a closure continue nothing under another path. Method:
// one population per kind, over in-memory sides.
//
// VALIDATES: PriorPaths, by the rule ClosedStems judges a closure with.
// PREVENTS: a spec that moves escaping a gate that judges what an edit lost,
// and a closure's follow-up spec read as the closed spec under a new name.
func TestPriorPathsNamesTheSpecEachCarriedOneContinues(t *testing.T) {
	const gone = "plan/post-release/features/spec-whole.md"
	const moved = "plan/release/features/spec-whole.md"
	const renamed = "plan/release/features/spec-entire.md"
	const one = "plan/release/features/spec-whole-1-part.md"
	const two = "plan/release/features/spec-whole-2-part.md"
	const text = "# Spec: whole\n"
	for name, tc := range map[string]struct {
		removed []string
		after   map[string]string
		want    map[string]string
	}{
		"moved and edited": {removed: []string{gone}, after: map[string]string{moved: text + "More.\n"}, want: map[string]string{moved: gone}},
		"renamed":          {removed: []string{gone}, after: map[string]string{renamed: "# Spec: entire\n"}, want: map[string]string{renamed: gone}},
		"split": {removed: []string{gone}, after: map[string]string{
			one: splitPiece("whole-1-part", "`spec-whole`"), two: splitPiece("whole-2-part", "spec-whole"),
		}, want: map[string]string{one: gone, two: gone}},
		"edited in place": {after: map[string]string{gone: text + "More.\n"}, want: map[string]string{}},
		"new":             {after: map[string]string{one: "# Spec: whole-1-part\n"}, want: map[string]string{}},
		"closed, one follow-up": {removed: []string{gone}, after: map[string]string{
			one: splitPiece("whole-1-part", "spec-whole"),
		}, want: map[string]string{}},
	} {
		t.Run(name, func(t *testing.T) {
			paths := append(slices.Sorted(maps.Keys(tc.after)), tc.removed...)
			prior, err := PriorPaths(paths, tc.removed, memorySides(map[string]string{gone: text}, tc.after))
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(prior, tc.want) {
				t.Fatalf("PriorPaths = %v, want %v", prior, tc.want)
			}
		})
	}
}

// TestASideThatCannotBeReadRefuses: a rename cannot be judged without the
// removed spec's text, so the read problem is the answer, never a guess.
func TestASideThatCannotBeReadRefuses(t *testing.T) {
	const gone = "plan/release/fixes/spec-old-name.md"
	const added = "plan/release/fixes/spec-new-name.md"
	broken := func(string) (string, bool, string) { return "", false, "object missing" }
	sides := Sides{Before: broken, After: broken}
	if _, err := ClosedStems([]string{added, gone}, []string{gone}, sides); err == nil {
		t.Fatal("ClosedStems answered over a side it could not read")
	}
}

// splitPiece is a new spec's text that declares, in its metadata table, the
// origin cell given: the Split from row a split piece carries.
func splitPiece(stem, origin string) string {
	return "# Spec: " + stem + "\n\n| Field | Value |\n|-------|-------|\n| Status | skeleton |\n" +
		"| Split from | " + origin + " |\n\nCarry part of the work.\n"
}

// TestADeclaredSplitIsNoClosure: a removed spec whose work two new specs each
// declare they were split from is split, not closed, whether the declaration
// names it bare or in back quotes.
// PREVENTS: the owner's split of a spec into a set being refused as a closure
// with no review and an uncorrected departure (spec-workflow.md: moving or
// splitting a spec is not closure).
func TestADeclaredSplitIsNoClosure(t *testing.T) {
	const gone = "plan/post-release/features/spec-whole.md"
	const one = "plan/release/features/spec-whole-1-part.md"
	const two = "plan/release/features/spec-whole-2-part.md"
	sides := memorySides(map[string]string{gone: "# Spec: whole\n"}, map[string]string{
		one: splitPiece("whole-1-part", "`spec-whole`"),
		two: splitPiece("whole-2-part", "spec-whole"),
	})
	stems, err := ClosedStems([]string{one, two, gone}, []string{gone}, sides)
	if err != nil {
		t.Fatal(err)
	}
	if len(stems) != 0 {
		t.Fatalf("ClosedStems = %v, want none: two new specs declare they split spec-whole", stems)
	}
}

// TestWhatIsNoSplitStaysAClosure: each population short of a split, by one
// condition, leaves the removal a closure. A real closure must never pass as
// a split because some spec was added beside it.
func TestWhatIsNoSplitStaysAClosure(t *testing.T) {
	const gone = "plan/post-release/features/spec-whole.md"
	const one = "plan/release/features/spec-whole-1-part.md"
	const two = "plan/release/features/spec-whole-2-part.md"
	declared := splitPiece("whole-1-part", "`spec-whole`")
	for name, tc := range map[string]struct {
		before map[string]string
		second string
	}{
		"one declaring spec":                {second: ""},
		"second spec declares nothing":      {second: "# Spec: whole-2-part\n\n| Field | Value |\n|-------|-------|\n| Status | skeleton |\n"},
		"second spec declares another spec": {second: splitPiece("whole-2-part", "`spec-other`")},
		"second spec held by the parent":    {before: map[string]string{two: "# Spec: whole-2-part\n"}, second: splitPiece("whole-2-part", "spec-whole")},
		"second spec declares twice": {second: "# Spec: whole-2-part\n\n| Field | Value |\n|-------|-------|\n| Status | skeleton |\n" +
			"| Split from | spec-whole |\n| Split from | spec-whole |\n"},
		"declaration outside the metadata table": {second: "# Spec: whole-2-part\n\n| Field | Value |\n|-------|-------|\n| Status | skeleton |\n\n" +
			"## Notes\n\n| Field | Value |\n|-------|-------|\n| Split from | spec-whole |\n"},
	} {
		t.Run(name, func(t *testing.T) {
			second := tc.second
			before := map[string]string{gone: "# Spec: whole\n"}
			maps.Copy(before, tc.before)
			after := map[string]string{one: declared}
			paths := []string{one, gone}
			if second != "" {
				after[two] = second
				paths = append(paths, two)
			}
			stems, err := ClosedStems(paths, []string{gone}, memorySides(before, after))
			if err != nil {
				t.Fatal(err)
			}
			if want := []string{"whole"}; !reflect.DeepEqual(stems, want) {
				t.Fatalf("ClosedStems = %v, want %v: this population is no split", stems, want)
			}
		})
	}
}

// TestASplitExcusesOnlyTheSpecItNames: of two removed specs, the one the new
// specs declare they split is excused and the other still closes.
func TestASplitExcusesOnlyTheSpecItNames(t *testing.T) {
	const gone = "plan/post-release/features/spec-whole.md"
	const finished = "plan/release/fixes/spec-finished.md"
	const one = "plan/release/features/spec-whole-1-part.md"
	const two = "plan/release/features/spec-whole-2-part.md"
	sides := memorySides(map[string]string{gone: "# Spec: whole\n", finished: "# Spec: finished\n"}, map[string]string{
		one: splitPiece("whole-1-part", "spec-whole"),
		two: splitPiece("whole-2-part", "spec-whole"),
	})
	stems, err := ClosedStems([]string{one, two, gone, finished}, []string{gone, finished}, sides)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"finished"}; !reflect.DeepEqual(stems, want) {
		t.Fatalf("ClosedStems = %v, want %v: only spec-whole was split", stems, want)
	}
}

// TestARenameTargetIsNoSplitPiece: a spec that is another removal's rename
// carries that spec forward, so its Split from row counts for nothing, and
// with one other piece the split falls short and the removal closes. The
// rename itself is unchanged.
func TestARenameTargetIsNoSplitPiece(t *testing.T) {
	const gone = "plan/post-release/features/spec-whole.md"
	const renamedFrom = "plan/release/fixes/spec-old-name.md"
	const renamedTo = "plan/release/fixes/spec-new-name.md"
	const one = "plan/release/features/spec-whole-1-part.md"
	// The renamed spec carries a body line of its own: splitPiece bodies differ
	// only by stem, so without it old-name's text with its stem replaced would
	// also equal the whole-1-part piece, and the one-to-one rename rule would
	// (rightly) refuse a rename with two candidate targets.
	oldText := splitPiece("old-name", "spec-whole") + "Work only the renamed spec carries.\n"
	sides := memorySides(map[string]string{gone: "# Spec: whole\n", renamedFrom: oldText}, map[string]string{
		renamedTo: strings.ReplaceAll(oldText, "old-name", "new-name"),
		one:       splitPiece("whole-1-part", "spec-whole"),
	})
	stems, err := ClosedStems([]string{renamedTo, one, gone, renamedFrom}, []string{gone, renamedFrom}, sides)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"whole"}; !reflect.DeepEqual(stems, want) {
		t.Fatalf("ClosedStems = %v, want %v: old-name is renamed, and spec-whole has one piece", stems, want)
	}
}

// TestASplitDeclarationNamesOneSpec pins the form of the Split from cell: the
// removed spec's file name without its suffix, bare or wholly in back quotes,
// and nothing else.
func TestASplitDeclarationNamesOneSpec(t *testing.T) {
	for origin, want := range map[string]string{
		"spec-whole":    "whole",
		"`spec-whole`":  "whole",
		"`spec-whole":   "",
		"spec-whole.md": "",
		"plan/post-release/features/spec-whole.md": "",
		"whole":                     "",
		"spec-":                     "",
		"``":                        "",
		"spec-whole and spec-other": "",
		"spec-whole | spec-other":   "",
	} {
		stem, declared := splitDeclaration(splitPiece("piece", origin))
		if declared != (want != "") {
			t.Errorf("splitDeclaration(%q) declared = %v, want %v", origin, declared, want != "")
			continue
		}
		if stem != want {
			t.Errorf("splitDeclaration(%q) = %q, want %q", origin, stem, want)
		}
	}
}
