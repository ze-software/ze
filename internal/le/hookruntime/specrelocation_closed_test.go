// VALIDATES: the pre-write hook stands aside for an Edit that replaces the
// path of a closed and deleted spec with its closed citation
// (specpath.ClosedCitation) naming the commit that deleted it, and judges the
// same Edit as an edit when the commit is wrong.
// PREVENTS: the 38 citations of closed specs stuck behind the design-source
// gate on 2026-11-28, and a false closed citation passing that gate.
// Related: specrelocation.go -- closedAtHead, the git check these cases drive
package hookruntime

import (
	"os/exec"
	"strings"
	"testing"

	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// closedCitationFixture is relocationFixture with spec-widget then closed: a
// second commit deletes it. It answers the root, the commit that added it
// and the commit that closed it.
func closedCitationFixture(t *testing.T) (root, added, closing string) {
	t.Helper()
	root = relocationFixture(t)
	added = closedCitationHead(t, root)
	derivedDebtGit(t, root, "rm", "-q", "--", relocationOldPath)
	derivedDebtGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false",
		"commit", "-q", "-m", "close widget")
	return root, added, closedCitationHead(t, root)
}

// closedCitationHead answers the commit HEAD names in root.
func closedCitationHead(t *testing.T, root string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD")
	command.Dir = root
	output, err := command.Output()
	if err != nil {
		t.Fatalf("git rev-parse HEAD: %v", err)
	}
	return strings.TrimSpace(string(output))
}

// closedCitationEdit is a subagent's Edit of the citer that replaces the
// closed spec's path with the closed citation naming commit.
func closedCitationEdit(commit string) map[string]any {
	return relocationPayload(toolEdit, map[string]any{
		"file_path":  relocationCiterPath,
		"old_string": "Citer waits for " + relocationOldPath,
		"new_string": "Citer waits for " + specpath.ClosedCitation(relocationOldPath, commit),
	})
}

// TestClosedCitationEditPassesThePreWriteHook is the repair the hooks refused.
// Method: the whole pretool-writeedit chain over the Edit, in a citer the
// design-source gate refuses every other edit of.
func TestClosedCitationEditPassesThePreWriteHook(t *testing.T) {
	root, _, closing := closedCitationFixture(t)
	code, _, message := runHook(t, root, "pretool-writeedit", closedCitationEdit(closing[:specpath.ClosedCommitDigits]))
	if code != 0 {
		t.Fatalf("an Edit that names a closed spec by its closing commit was refused (%d):\n%s", code, message)
	}
}

// TestFalseClosedCitationIsJudgedAsAnEdit is the guard. Method: the same Edit
// naming a commit git does not hold, and the commit that added the spec
// rather than deleted it, through the whole chain.
func TestFalseClosedCitationIsJudgedAsAnEdit(t *testing.T) {
	root, added, _ := closedCitationFixture(t)
	for name, commit := range map[string]string{
		"a commit git does not hold":   "ffffffffff",
		"a commit that did not delete": added[:specpath.ClosedCommitDigits],
	} {
		t.Run(name, func(t *testing.T) {
			code, _, message := runHook(t, root, "pretool-writeedit", closedCitationEdit(commit))
			if code != 2 {
				t.Fatalf("the Edit exited %d, want 2:\n%s", code, message)
			}
			if !strings.Contains(message, "cannot establish design source subjects") {
				t.Fatalf("the refusal is not the design-source gate's, which refuses every edit of this spec:\n%s", message)
			}
		})
	}
}
