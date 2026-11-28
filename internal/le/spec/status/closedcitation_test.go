// VALIDATES: a citation of a closed and deleted spec may be replaced by its
// closed citation (specpath.ClosedCitation) exactly when that is true: the
// commit it names exists and deleted the path, and HEAD files the spec under
// its file name nowhere. ClosingCommit finds that commit for the citation
// checker's advice.
// PREVENTS: the closed form passing the relocation rule over a wrong commit,
// a commit that did not delete the path, a spec still filed at the path or
// moved to another bucket, a malformed form, or a caller with no git check;
// and a move commit, which git reports as a deletion when renames are off,
// read as the closure.
package specstatus

import (
	"strings"
	"testing"

	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// The paths of the closure fixture: gadget is closed, widget moves to
// features, and the citer stays.
const (
	closureClosed = "plan/release/fixes/spec-gadget.md"
	closureMoved  = "plan/release/fixes/spec-widget.md"
	closureFiled  = "plan/post-release/features/spec-widget.md"
	closureCiter  = "plan/release/fixes/spec-citer.md"
	// roamer moves to features with widget, and a later commit closes it
	// there: its fixes path was deleted by the move, not by the closure.
	closureRoamer      = "plan/release/fixes/spec-roamer.md"
	closureRoamerFiled = "plan/post-release/features/spec-roamer.md"
)

// closureFixture is a repository whose history adds gadget, widget and
// roamer, then closes gadget in one commit, moves widget and roamer in
// another, then closes roamer at its new path. It answers the root and the
// first three commits.
func closureFixture(t *testing.T) (root, added, closing, moving string) {
	t.Helper()
	root = closedFixtureRepository(t)
	tree := map[string]string{
		closureClosed: "# Spec: gadget\n",
		closureMoved:  "# Spec: widget\n",
		closureRoamer: "# Spec: roamer\n",
		closureCiter:  "# Spec: citer\n",
	}
	added = closedFixtureCommit(t, root, tree)
	delete(tree, closureClosed)
	closing = closedFixtureCommit(t, root, tree)
	delete(tree, closureMoved)
	delete(tree, closureRoamer)
	tree[closureFiled] = "# Spec: widget\n"
	tree[closureRoamerFiled] = "# Spec: roamer\n"
	moving = closedFixtureCommit(t, root, tree)
	delete(tree, closureRoamerFiled)
	closedFixtureCommit(t, root, tree)
	return root, added, closing, moving
}

// TestClosedInConfirmsOnlyTheClosingCommit is ClosedIn over real git history.
// Method: each case names a path and a commit of closureFixture.
func TestClosedInConfirmsOnlyTheClosingCommit(t *testing.T) {
	root, added, closing, moving := closureFixture(t)
	cases := []struct {
		name, target, commit string
		closed               bool
	}{
		{name: "the commit that deleted the closed spec", target: closureClosed, commit: closing[:10], closed: true},
		{name: "the closing commit named in full, not as git abbreviates it", target: closureClosed, commit: closing},
		{name: "the closing commit named at eleven digits", target: closureClosed, commit: closing[:11]},
		{name: "the move of a spec a later commit closed", target: closureRoamer, commit: moving[:10]},
		{name: "a commit that does not exist", target: closureClosed, commit: "ffffffffff"},
		{name: "a commit that added the path, not deleted it", target: closureClosed, commit: added[:10]},
		{name: "a later commit that did not touch the path", target: closureClosed, commit: moving[:10]},
		{name: "the move of a spec still filed in another bucket", target: closureMoved, commit: moving[:10]},
		{name: "a path HEAD still holds", target: closureCiter, commit: closing[:10]},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			closed, err := ClosedIn(t.Context(), root, "HEAD", test.target, test.commit)
			if err != nil {
				t.Fatalf("ClosedIn: %v", err)
			}
			if closed != test.closed {
				t.Fatalf("ClosedIn(%s, %s) = %v, want %v", test.target, test.commit, closed, test.closed)
			}
		})
	}
}

// TestClosingCommitFindsTheClosureAndNotTheMove is the checker's lookup.
// Method: the closed spec answers its closing commit at ten digits, the moved
// spec and a path never deleted answer none.
func TestClosingCommitFindsTheClosureAndNotTheMove(t *testing.T) {
	root, _, closing, _ := closureFixture(t)
	commit, found, err := ClosingCommit(t.Context(), root, "HEAD", closureClosed)
	if err != nil {
		t.Fatalf("ClosingCommit: %v", err)
	}
	if !found {
		t.Fatalf("ClosingCommit found no closure of %s", closureClosed)
	}
	if commit != closing[:specpath.ClosedCommitDigits] {
		t.Fatalf("ClosingCommit = %q, want %q", commit, closing[:specpath.ClosedCommitDigits])
	}
	for _, target := range []string{closureMoved, closureRoamer, "plan/release/fixes/spec-never.md"} {
		if commit, found, err := ClosingCommit(t.Context(), root, "HEAD", target); err != nil || found {
			t.Fatalf("ClosingCommit(%s) = %q, %v, %v; want no closure", target, commit, found, err)
		}
	}
}

// closureCiterText is a citer that cites the closed spec quoted, bare, and as
// a Markdown link target.
const closureCiterText = "# Spec: citer\n\n" +
	"Quoted: `" + closureClosed + "` owns it.\n" +
	"Bare: after " + closureClosed + " lands.\n" +
	"Linked: [gadget](./spec-gadget.md).\n" // <!-- doc-links: ignore (a synthetic path in a test fixture; these tests are about dead-path detection, so the paths must not resolve) -->

// TestRelocatedAcceptsAClosedCitationOnlyWhenItIsTrue is the rule's side,
// over the real git check of closureFixture.
// Method: each case rewrites one citation of closureCiterText and asks
// Relocated with the ClosedIn check over the fixture's HEAD.
func TestRelocatedAcceptsAClosedCitationOnlyWhenItIsTrue(t *testing.T) {
	root, added, closing, _ := closureFixture(t)
	check := func(target, commit string) bool {
		closed, err := ClosedIn(t.Context(), root, "HEAD", target, commit)
		return err == nil && closed
	}
	holds := func(string) bool { return false }
	form := specpath.ClosedCitation(closureClosed, closing[:10])
	replace := func(old, replacement string) string { return strings.Replace(closureCiterText, old, replacement, 1) }
	cases := []struct {
		name    string
		after   string
		noCheck bool
		holds   func(string) bool
		only    bool
	}{
		{name: "a quoted path replaced by its closed citation", after: replace("`"+closureClosed+"`", form), only: true},
		{name: "a bare path replaced by its closed citation", after: replace("after "+closureClosed, "after "+form), only: true},
		{name: "the closed citation with the full commit", after: replace("`"+closureClosed+"`", specpath.ClosedCitation(closureClosed, closing))},
		{name: "a commit that does not exist", after: replace("`"+closureClosed+"`", specpath.ClosedCitation(closureClosed, "ffffffffff"))},
		{name: "a commit that did not delete the path", after: replace("`"+closureClosed+"`", specpath.ClosedCitation(closureClosed, added[:10]))},
		{name: "a path the caller still files a spec at", after: replace("`"+closureClosed+"`", form), holds: func(string) bool { return true }},
		{name: "another spec's name with the closing commit", after: replace("`"+closureClosed+"`", "`spec-widget` (closed in "+closing[:10]+")")},
		{name: "the form without its backticks", after: replace("`"+closureClosed+"`", "spec-gadget (closed in "+closing[:10]+")")},
		{name: "the form with a short commit", after: replace("`"+closureClosed+"`", "`spec-gadget` (closed in "+closing[:9]+")")},
		{name: "the form inside the quotes of the old path", after: replace(closureClosed, form)},
		{name: "a Markdown link target replaced", after: replace("(./spec-gadget.md)", "("+form+")")}, // <!-- doc-links: ignore (a synthetic path in a test fixture; these tests are about dead-path detection, so the paths must not resolve) -->
		{name: "a word of prose changed beside the closed citation", after: replace("`"+closureClosed+"` owns it", form+" owned it")},
		{name: "no closed check from the caller", after: replace("`"+closureClosed+"`", form), noCheck: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			closedBy := check
			if test.noCheck {
				closedBy = nil
			}
			filed := holds
			if test.holds != nil {
				filed = test.holds
			}
			_, only := Relocated(closureCiterText, test.after, closureCiter, false, filed, closedBy)
			if only != test.only {
				t.Fatalf("Relocated = %v, want %v, for:\n%s", only, test.only, test.after)
			}
		})
	}

	// A caller that passes no check, as le spec move does, judges the same
	// true replacement as an edit.
	if _, only := Relocated(closureCiterText, replace("`"+closureClosed+"`", form), closureCiter, false, holds); only {
		t.Fatal("Relocated with no closed check accepted a closed citation")
	}
	// A closed citation a text already holds is kept unchanged by a later
	// relocation, and turning it back into a path is an edit.
	closedText := replace("`"+closureClosed+"`", form)
	repaired := strings.Replace(closedText, "after "+closureClosed, "after "+form, 1)
	if _, only := Relocated(closedText, repaired, closureCiter, false, holds, check); !only {
		t.Fatal("a second closed citation beside one the text already held was refused")
	}
	if _, only := Relocated(closedText, closureCiterText, closureCiter, false, holds, check); only {
		t.Fatal("a closed citation turned back into a path was accepted")
	}
}
