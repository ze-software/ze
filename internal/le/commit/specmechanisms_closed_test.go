// VALIDATES: the commit gate spares a spec whose only change replaces the path
// of a closed and deleted spec with its closed citation
// (specpath.ClosedCitation), when the commit it names deleted that path, and
// judges the spec as an edit when the commit is false or when this commit
// files the closed spec's name again.
// PREVENTS: a closed-citation repair the write hook admitted being refused at
// commit, and a false one landing as bookkeeping.
package commit

import (
	"strings"
	"testing"

	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// TestSpecMechanismsRefusalSparesAClosedCitation walks the repair over real
// git history: a citer of a spec that a later commit deleted.
func TestSpecMechanismsRefusalSparesAClosedCitation(t *testing.T) {
	root := newCommitRepository(t)
	closed := "plan/release/fixes/spec-gadget.md"
	citer := "plan/release/fixes/spec-citer.md"
	citing := "# Spec: citer\n\n| Field | Value |\n|---|---|\n| Status | design |\n\n## Task\n\nAfter `" + closed + "`.\n"
	writeCommitFixture(t, root, closed, "# Spec: gadget\n")
	writeCommitFixture(t, root, citer, citing)
	runCommitGit(t, root, "add", "--", closed, citer)
	runCommitGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "spec baseline")
	added := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD"))
	runCommitGit(t, root, "rm", "-q", "--", closed)
	runCommitGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "close gadget")
	closing := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD"))

	cite := func(commit string) string {
		return strings.Replace(citing, "`"+closed+"`", specpath.ClosedCitation(closed, commit), 1)
	}
	writeCommitFixture(t, root, citer, cite(closing[:specpath.ClosedCommitDigits]))
	if err := specMechanismsRefusal(root, []string{citer}, nil, nil, "HEAD"); err != nil {
		t.Fatalf("a citer that names a closed spec by its closing commit was refused:\n%v", err)
	}

	for name, commit := range map[string]string{
		"a commit git does not hold":   "ffffffffff",
		"a commit that did not delete": added[:specpath.ClosedCommitDigits],
	} {
		t.Run(name, func(t *testing.T) {
			writeCommitFixture(t, root, citer, cite(commit))
			err := specMechanismsRefusal(root, []string{citer}, nil, nil, "HEAD")
			if err == nil || !strings.Contains(err.Error(), "Missing required section: ## Existing Mechanisms -- "+citer) {
				t.Fatalf("a false closed citation was admitted: %v", err)
			}
		})
	}

	// The commit that carries the repair also files a spec of the closed
	// spec's name again, so the closure the citation records is no longer
	// what the tree shows.
	refiled := "plan/post-release/features/spec-gadget.md"
	writeCommitFixture(t, root, citer, cite(closing[:specpath.ClosedCommitDigits]))
	writeCommitFixture(t, root, refiled, "# Spec: gadget\n")
	err := specMechanismsRefusal(root, []string{citer, refiled}, nil, nil, "HEAD")
	if err == nil || !strings.Contains(err.Error(), "Missing required section: ## Existing Mechanisms -- "+citer) {
		t.Fatalf("a closed citation of a spec this commit files again was admitted: %v", err)
	}
}
