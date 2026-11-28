// VALIDATES: Relocated accepts a text that differs from its base only in where
// specs are filed, and answers the metadata rows a move rewrote.
// PREVENTS: an edit of a design passing the spec gates as a move: a Status
// change, a row renamed, a line added or removed, a citation pointed at a
// bucket that holds no such spec; and a relative citation's repair judged as
// an edit, or resolved from where the text no longer lies.
package specstatus

import (
	"slices"
	"strings"
	"testing"
)

// The paths of the relocation fixture: the spec leaves fixes for features, and
// the sibling it cites has already been filed there.
const (
	relocationOld     = "plan/release/fixes/spec-widget.md"
	relocationNew     = "plan/post-release/features/spec-widget.md"
	relocationSibling = "plan/release/fixes/spec-gadget.md"
	relocationFiled   = "plan/post-release/features/spec-gadget.md"
)

// relocationText is the committed text of the fixture spec. It cites the
// sibling twice, from the checkout root and relative to itself. Its last line
// is a row shaped like a metadata row, outside the metadata table.
const relocationText = "# Spec: widget\n\n" +
	"| Field | Value |\n|-------|-------|\n" +
	"| Status | ready |\n| Priority | P1 |\n| Release reason | Widget is in the first release. |\n| Updated | 2026-11-19 |\n\n" +
	"## Task\n\n" +
	"Widget, once `" + relocationSibling + "` lands. This spec is " + relocationOld + ".\n\n" +
	"It follows [gadget](./spec-gadget.md).\n\n" + // <!-- doc-links: ignore (a synthetic path in a test fixture; these tests are about dead-path detection, so the paths must not resolve) -->
	"| Priority | P1 |\n"

// relocationHolds confirms the two paths the fixture files a spec at, and a
// retired directory, which no relocation may cite however the caller answers.
func relocationHolds(path string) bool {
	return slices.Contains([]string{relocationNew, relocationFiled, "plan/spec-gadget.md"}, path)
}

// TestRelocatedAcceptsOnlyWhereSpecsAreFiled is the table of the rule.
// Method: each case rewrites the fixture text and asks Relocated, with the
// spec moving (moves, written at relocationNew) or cited from a file that
// stays where it is (relocationOld). The pair of cases that rewrite
// ./spec-gadget.md as ../features/spec-gadget.md tells a relative citation
// resolved from where the text is written from one resolved from where it
// was: only from relocationNew does it name the filed sibling.
func TestRelocatedAcceptsOnlyWhereSpecsAreFiled(t *testing.T) {
	replace := func(old, replacement string) func(string) string {
		return func(text string) string { return strings.Replace(text, old, replacement, 1) }
	}
	movedRows := []string{"| Priority | P3 |", "| Release reason | Widget ships Experimental, so this is post-release work. |"}
	cases := []struct {
		name  string
		edit  func(string) string
		moves bool
		rows  []string
		only  bool
	}{
		{name: "the text unchanged at a new path", edit: func(text string) string { return text }, moves: true, only: true},
		{name: "the two re-filing rows and the spec's own path", moves: true, rows: movedRows, only: true, edit: func(text string) string {
			text = strings.Replace(text, "| Priority | P1 |", movedRows[0], 1)
			text = strings.Replace(text, "| Release reason | Widget is in the first release. |", movedRows[1], 1)
			return strings.Replace(text, relocationOld, relocationNew, 1)
		}},
		{name: "a sibling cited where it is filed now", edit: replace(relocationSibling, relocationFiled), moves: true, only: true},
		{name: "a citation repaired in a file that does not move", edit: replace(relocationSibling, relocationFiled), only: true},
		{name: "a relative citation rewritten from where the moved spec lies", edit: replace("(./spec-gadget.md)", "(../features/spec-gadget.md)"), moves: true, only: true},
		{name: "a relative citation repaired in a file that does not move", edit: replace("(./spec-gadget.md)", "(../../post-release/features/spec-gadget.md)"), only: true},
		{name: "a root citation repaired as a relative one", edit: replace("`"+relocationSibling+"`", "`../../post-release/features/spec-gadget.md`"), only: true}, // <!-- doc-links: ignore (a synthetic path in a test fixture; these tests are about dead-path detection, so the paths must not resolve) -->

		{name: "the text unchanged in a file that does not move", edit: func(text string) string { return text }},
		{name: "a Status change", edit: replace("| Status | ready |", "| Status | design |"), moves: true},
		{name: "a re-filing row turned into another field", edit: replace("| Priority | P1 |", "| Depends | P1 |"), moves: true},
		{name: "a metadata row that is not a re-filing row", edit: replace("| Updated | 2026-11-19 |", "| Updated | 2026-11-28 |"), moves: true},
		{name: "a re-filing row in a file that does not move", edit: replace("| Priority | P1 |", "| Priority | P3 |")},
		{name: "a row of the same shape outside the metadata table", moves: true, edit: func(text string) string {
			return strings.TrimSuffix(text, "| Priority | P1 |\n") + "| Priority | P3 |\n"
		}},
		{name: "a line added", edit: replace("## Task\n", "## Task\n\nOne more criterion.\n"), moves: true},
		{name: "a line removed", edit: replace("| Updated | 2026-11-19 |\n", ""), moves: true},
		{name: "a word of prose beside the citation", edit: replace("Widget, once `"+relocationSibling, "Widget, after `"+relocationFiled), moves: true},
		{name: "a citation of a bucket that holds no such spec", edit: replace(relocationSibling, "plan/proposals/spec-gadget.md"), moves: true},
		{name: "a citation turned into another spec", edit: replace(relocationSibling, relocationNew), moves: true},
		{name: "a citation of a retired directory", edit: replace(relocationSibling, "plan/spec-gadget.md"), moves: true},
		{name: "a citation removed", edit: replace("`"+relocationSibling+"`", "the gadget spec"), moves: true},
		{name: "the same relative rewrite in a file that does not move", edit: replace("(./spec-gadget.md)", "(../features/spec-gadget.md)")},
		{name: "a relative citation of a bucket that holds no such spec", edit: replace("(./spec-gadget.md)", "(../../proposals/spec-gadget.md)")},
		{name: "a relative citation outside every spec directory", edit: replace("(./spec-gadget.md)", "(../spec-gadget.md)")},
		{name: "a relative citation above the checkout root", edit: replace("(./spec-gadget.md)", "(../../../../spec-gadget.md)")},
		{name: "a relative citation of a retired directory", edit: replace("(./spec-gadget.md)", "(../../spec-gadget.md)")},
		{name: "a word of prose beside a relative citation", edit: replace("It follows [gadget](./spec-gadget.md)", "It needs [gadget](../../post-release/features/spec-gadget.md)")}, // <!-- doc-links: ignore (a synthetic path in a test fixture; these tests are about dead-path detection, so the paths must not resolve) -->
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			after := test.edit(relocationText)
			file := relocationOld
			if test.moves {
				file = relocationNew
			}
			rows, only := Relocated(relocationText, after, file, test.moves, relocationHolds)
			if only != test.only {
				t.Fatalf("Relocated = %v, want %v, for:\n%s", only, test.only, after)
			}
			if !slices.Equal(rows, test.rows) {
				t.Fatalf("rewritten rows = %q, want %q", rows, test.rows)
			}
		})
	}
}
