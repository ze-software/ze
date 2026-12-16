// Related: review.go -- closureStem, closedSpecStem; designapproval.go -- departureRefusal; ../spec/path/closure.go -- ClosedStems, splitSpecs
//
// VALIDATES: a spec removed in the commit that adds two or more new specs,
// each declaring in its metadata table that it was split from the removed
// spec, is a split and not a closure, for every gate that reads a closure: the
// review artifact, the design-departure check, and an owed item's answer
// re-derived from the commit's own blobs.
// PREVENTS: the owner's split of a spec into a set being refused with "no
// independent-review artifact" or an uncorrected departure, and the opposite
// failure: a real closure passing as a split because one follow-up spec names
// it.
package commit

import (
	"strings"
	"testing"
)

// splitOrigin is the spec the fixtures split, as commitRenameBaseline lands it.
const splitOrigin = "plan/post-release/engineering/spec-old-name.md"

// splitPieces are the two new specs of the fixture split, filed under another
// bucket as a set's children would be.
var splitPieces = []string{
	"plan/release/fixes/spec-old-name-1-part.md",
	"plan/release/fixes/spec-old-name-2-part.md",
}

// splitPieceSpec is a new skeleton spec whose metadata table declares it was
// split from origin, the Split from row the specpath rule reads.
func splitPieceSpec(stem, origin string) string {
	return "# Spec: " + stem + "\n\n| Field | Value |\n|-------|-------|\n| Status | skeleton |\n" +
		"| Split from | `" + origin + "` |\n\nCarry part of the split work.\n"
}

// writeSplitPieces writes the first count pieces, each declaring origin.
func writeSplitPieces(t *testing.T, root, origin string, count int) []string {
	t.Helper()
	for _, path := range splitPieces[:count] {
		stem := strings.TrimSuffix(strings.TrimPrefix(path, "plan/release/fixes/spec-"), ".md")
		writeCommitFixture(t, root, path, splitPieceSpec(stem, origin))
	}
	return splitPieces[:count]
}

// TestCreateAcceptsADeclaredSplit runs the split through the real entry point,
// where the refusal was observed: with no review recorded, a closure would be
// refused, so a prepared commit proves the review gate read no closure.
func TestCreateAcceptsADeclaredSplit(t *testing.T) {
	root := commitRenameBaseline(t, "old-name")
	pieces := writeSplitPieces(t, root, "spec-old-name", 2)

	stem, err := closureStemOnHead(root, append(append([]string{}, pieces...), splitOrigin), []string{splitOrigin})
	if err != nil {
		t.Fatalf("closureStem: %v", err)
	}
	if stem != "" {
		t.Fatalf("closureStem = %q, want empty: a declared split closes nothing", stem)
	}
	if _, err := Create(root, &Options{
		Subject: "plan: split a spec into a set",
		Files:   pieces,
		Remove:  []string{splitOrigin},
	}); err != nil {
		t.Fatalf("Create refused a declared split: %v", err)
	}
}

// TestCreateRefusesASplitOfOne: one new spec that names the removed one is its
// continuation, not a split, so the removal is a closure and owes its review.
// The same holds for two new specs of which only one declares the origin.
func TestCreateRefusesASplitOfOne(t *testing.T) {
	for name, undeclared := range map[string]bool{"one piece": false, "second piece undeclared": true} {
		t.Run(name, func(t *testing.T) {
			root := commitRenameBaseline(t, "old-name")
			pieces := writeSplitPieces(t, root, "spec-old-name", 1)
			if undeclared {
				writeCommitFixture(t, root, splitPieces[1],
					"# Spec: old-name-2-part\n\n| Field | Value |\n|-------|-------|\n| Status | skeleton |\n\nOther work.\n")
				pieces = splitPieces
			}
			stem, err := closureStemOnHead(root, append(append([]string{}, pieces...), splitOrigin), []string{splitOrigin})
			if err != nil {
				t.Fatalf("closureStem: %v", err)
			}
			if stem != "old-name" {
				t.Fatalf("closureStem = %q, want \"old-name\": this population is no split", stem)
			}
			_, err = Create(root, &Options{
				Subject: "plan: remove a spec beside one follow-up",
				Files:   pieces,
				Remove:  []string{splitOrigin},
			})
			if err == nil || !strings.Contains(err.Error(), "no independent-review artifact") {
				t.Fatalf("Create = %v, want the closure refused for want of a review", err)
			}
		})
	}
}

// TestASplitOwesNoDepartureCorrection: the departure fixture's spec, whose
// closure TestClosureRefusesUncorrectedDeparture shows refused because its
// change set never corrects the page, is split instead: no spec closes, so
// the departure check owes nothing and the commit is prepared.
func TestASplitOwesNoDepartureCorrection(t *testing.T) {
	root := departureFixture(t)
	seedDepartureApproval(t, root)
	pieces := writeSplitPieces(t, root, "spec-departure", 2)

	if _, err := Create(root, &Options{Subject: "plan: split the departure spec", Files: pieces,
		Remove: []string{departureSpec}}); err != nil {
		t.Fatalf("Create refused a split as a closure: %v", err)
	}
}

// TestAnAnswerReadsASplitFromTheCommitBlobs pins the second caller: an owed
// item's answer re-derives the closure from the commit alone, so the split is
// recognized from the commit's blobs with nothing left in the working tree.
func TestAnAnswerReadsASplitFromTheCommitBlobs(t *testing.T) {
	root := commitRenameBaseline(t, "old-name")
	parent := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD"))
	pieces := writeSplitPieces(t, root, "spec-old-name", 2)
	runCommitGit(t, root, append([]string{"add", "--"}, pieces...)...)
	runCommitGit(t, root, "rm", "-q", "--", splitOrigin)
	runCommitGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t",
		"-c", "commit.gpgsign=false", "commit", "-q", "-m", "split")
	sha := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD"))
	runCommitGit(t, root, append([]string{"rm", "-q", "--"}, pieces...)...)

	facts := commitFacts{
		SHA: sha, Parent: parent, Subject: "split",
		Paths:   append(append([]string{}, pieces...), splitOrigin),
		Removed: []string{splitOrigin},
	}
	if err := answerNotApplicable(root, owedItemReview, facts); err != nil {
		t.Fatalf("the not-applicable answer read the committed split as a closure: %v", err)
	}
	path, err := removedSpecPath(root, facts)
	if err != nil || path != "" {
		t.Fatalf("removedSpecPath = %q, %v; want no closure", path, err)
	}
}
