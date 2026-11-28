package specmove

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/spec/design/designtest"
)

// commitAll commits every change in the fixture checkout at root.
func commitAll(t *testing.T, root string) {
	t.Helper()
	if err := designtest.Git(root, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if err := designtest.Git(root, "commit", "-q", "-m", "edit"); err != nil {
		t.Fatal(err)
	}
}

// TestMoveRefusesARewriteRelocatedRejects moves a spec whose citer holds a
// relative citation that runs into the text before it: "etc." ends in a dot,
// so once the citation is re-pointed as ./spec-alpha.md the reference
// expression reads that dot as part of the new path, and the text beside it
// is no longer what it was.
//
// VALIDATES: Move refuses through notRelocation, naming the citer, telling
// the developer to set the citation apart and commit before asking again,
// with the grep fix; nothing is written; and the advice, followed, lets the
// same move through with the citation re-pointed.
// PREVENTS: a refusal whose advice does not unblock the move, or a move that
// writes a citer the commit gate would judge a design edit.
func TestMoveRefusesARewriteRelocatedRejects(t *testing.T) {
	const sameQueue = "plan/release/features"
	root := checkout(t, map[string]string{
		alphaPath: alphaText,
		betaPath:  "# Spec: beta\n\nSee etc.../fixes/spec-alpha.md here.\n",
	})
	before := snapshot(t, root)
	_, err := Move(root, Request{Spec: alphaPath, Dir: sameQueue})
	refusal, operator := errors.AsType[*opererr.Error](err)
	if !operator {
		t.Fatalf("Move answered %v, want the notRelocation refusal", err)
	}
	if !strings.Contains(refusal.Problem(), "the rewritten "+betaPath+" is not a relocation") {
		t.Errorf("problem %q does not name the citer", refusal.Problem())
	}
	for _, words := range []string{
		"set each citation of the old path in " + betaPath + " apart from the text beside it",
		"commit that edit, then run the move again to plan/release/features/spec-alpha.md",
	} {
		if !strings.Contains(refusal.Why(), words) {
			t.Errorf("why %q does not say %q", refusal.Why(), words)
		}
	}
	if refusal.Fix() != "grep -n spec-alpha.md "+betaPath {
		t.Errorf("fix %q", refusal.Fix())
	}
	if after := snapshot(t, root); !slices.Equal(before, after) {
		t.Errorf("a refused move changed the tree:\nbefore %q\nafter  %q", before, after)
	}

	writeFixture(t, root, betaPath, "# Spec: beta\n\nSee etc. ../fixes/spec-alpha.md here.\n")
	commitAll(t, root)
	if _, err := Move(root, Request{Spec: alphaPath, Dir: sameQueue}); err != nil {
		t.Fatalf("the move refused after its advice was followed: %v", err)
	}
	if got := readFixture(t, root, betaPath); got != "# Spec: beta\n\nSee etc. ./spec-alpha.md here.\n" {
		t.Errorf("beta reads %q after the move", got)
	}
}

// TestMoveKeepsACitationOfASpecOutsideEveryQueue moves a spec that cites,
// relatively, a spec file HEAD holds at the plan/ root, a location only
// history recognizes, to a queue of another depth.
//
// VALIDATES: the citation is kept as written and reported in Kept, and the
// move goes through.
// PREVENTS: re-pointing the citation at a path Relocated never reads as
// filed, which refused the whole move with advice that cannot unblock it.
func TestMoveKeepsACitationOfASpecOutsideEveryQueue(t *testing.T) {
	root := checkout(t, map[string]string{
		alphaPath:          alphaText + "It follows [old](../../spec-old.md).\n",
		betaPath:           betaText,
		"plan/spec-old.md": "# Spec: old\n",
	})
	report, err := Move(root, Request{Spec: alphaPath, Dir: "plan/proposals"})
	if err != nil {
		t.Fatalf("Move refused: %v", err)
	}
	if !slices.Contains(report.Kept, "../../spec-old.md") {
		t.Errorf("kept = %q, want the citation of the spec at the plan root", report.Kept)
	}
	if !strings.Contains(readFixture(t, root, "plan/proposals/spec-alpha.md"), "[old](../../spec-old.md)") {
		t.Error("the citation of the spec at the plan root was rewritten")
	}
}

// TestMoveLeavesFrozenCitersAndRewritesGoHeaders moves a spec that a Go
// header, a Go test, a testdata golden, a patch and a manifest-pinned
// snapshot each cite.
//
// VALIDATES: the Go header is re-pointed; the test, the golden, the patch
// and the pinned copy are left byte for byte and reported in Held with why;
// the commit line claims no no-test and Owed names the scoped run of the Go
// package, in the report and in its text.
// PREVENTS: a move that edits a fixture a test compares, a patch that then
// stops applying, or a frozen copy that disagrees with its digest; and a Go
// edit landed under a prose-only no-test claim.
func TestMoveLeavesFrozenCitersAndRewritesGoHeaders(t *testing.T) {
	const header = "// Design: plan/release/fixes/spec-alpha.md -- the design\n"
	const pinnedCopy = "plan/post-release/engineering/tooling-one-off-reboot-assets/base/x.go.txt"
	files := map[string]string{
		alphaPath:                        alphaText,
		"internal/x/x.go":                header + "package x\n",
		"internal/x/x_test.go":           header + "package x\n",
		"internal/x/testdata/golden.txt": "plan/release/fixes/spec-alpha.md\n",
		"gokrazy/patches/fix.patch":      "+see plan/release/fixes/spec-alpha.md\n",
		"plan/post-release/engineering/tooling-one-off-reboot-assets/manifest.json": `{"files":[{"asset":"base/x.go.txt","sha256":"00"}]}`,
		pinnedCopy: header,
	}
	root := checkout(t, files)
	report, err := Move(root, Request{Spec: alphaPath, Dir: queueDir})
	if err != nil {
		t.Fatalf("Move refused: %v", err)
	}
	if !slices.Equal(report.Written, []string{movedPath, "internal/x/x.go"}) {
		t.Errorf("written = %q", report.Written)
	}
	if got := readFixture(t, root, "internal/x/x.go"); got != "// Design: "+movedPath+" -- the design\npackage x\n" {
		t.Errorf("the Go header reads %q", got)
	}
	wantHeld := []string{
		"gokrazy/patches/fix.patch: " + unrewritten[2].why,
		"internal/x/testdata/golden.txt: " + unrewritten[1].why,
		"internal/x/x_test.go: " + unrewritten[0].why,
		pinnedCopy + ": " + snapshotWhy,
	}
	if !slices.Equal(report.Held, wantHeld) {
		t.Errorf("held = %q\nwant %q", report.Held, wantHeld)
	}
	for _, name := range []string{"internal/x/x_test.go", "internal/x/testdata/golden.txt", "gokrazy/patches/fix.patch", pinnedCopy} {
		if got := readFixture(t, root, name); got != files[name] {
			t.Errorf("%s was rewritten: %q", name, got)
		}
	}
	if strings.Contains(report.Commit, "no-test") {
		t.Errorf("the commit line of a move that rewrote Go claims no test: %s", report.Commit)
	}
	const owed = "./le test unit pkg path ./internal/x/"
	if !slices.Equal(report.Owed, []string{owed}) {
		t.Errorf("owed = %q, want %q", report.Owed, owed)
	}
	if !strings.Contains(report.Text(), owed) {
		t.Errorf("the text answer does not print the owed run:\n%s", report.Text())
	}
}
