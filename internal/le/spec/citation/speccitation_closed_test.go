// VALIDATES: le spec citation reads a closed citation (specpath.ClosedCitation)
// as no reference to a path, and prints, beside a dangling path of a closed
// spec, the exact closed citation the relocation rule accepts in its place.
// PREVENTS: advice that names a commit the rule refuses, a closed citation
// offered for a spec that only moved, and the closed form read as dangling.
package speccitation

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	specpath "github.com/ze-software/ze/internal/le/spec/path"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

const (
	closedCiter  = "plan/post-release/engineering/spec-a.md"
	closedTarget = "plan/post-release/engineering/spec-gone.md"
)

// closedCiterText cites closedTarget quoted, as the stuck citations do.
const closedCiterText = "first\nSee `" + closedTarget + "`.\n" // <!-- doc-links: ignore (a synthetic path in a test fixture; these tests are about dead-path detection, so the paths must not resolve) -->

// citationGit runs git in root with a fixed identity and answers its trimmed
// output.
func citationGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{"-c", "user.email=t@t", "-c", "user.name=t",
		"-c", "commit.gpgsign=false"}, args...)...)
	command.Dir = root
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

// closedHistory is a checkout whose history adds closedCiter and the spec at
// closedTarget, then deletes the spec as its closure, or moves it to
// features when moved is true. It answers the root and the second commit.
func closedHistory(t *testing.T, moved bool) (root, commit string) {
	t.Helper()
	root = citationTree(t, map[string]string{closedCiter: closedCiterText, closedTarget: "# Spec: gone\n"})
	citationGit(t, root, "init", "-q")
	citationGit(t, root, "add", "--", "plan")
	citationGit(t, root, "commit", "-q", "-m", "baseline")
	citationGit(t, root, "rm", "-q", "--", closedTarget)
	if moved {
		filed := filepath.Join(root, "plan", "post-release", "features", "spec-gone.md")
		if err := os.MkdirAll(filepath.Dir(filed), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filed, []byte("# Spec: gone\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		citationGit(t, root, "add", "--", "plan")
	}
	citationGit(t, root, "commit", "-q", "-m", "second")
	return root, citationGit(t, root, "rev-parse", "HEAD")
}

// TestClosedCitationIsNotDangling scans a spec that already names a closed
// spec by its closed citation.
func TestClosedCitationIsNotDangling(t *testing.T) {
	report := scanCitationTree(t, map[string]string{
		closedCiter: "See " + specpath.ClosedCitation(closedTarget, "2d509d3946") + ".\n",
	})
	if len(report.Dangling) != 0 {
		t.Fatalf("Dangling = %#v, want none for a closed citation", report.Dangling)
	}
	if code := verdict(report); code != 0 {
		t.Fatalf("verdict = %d, want 0", code)
	}
}

// TestDanglingPathOfAClosedSpecPrintsTheReplacement is the advice and its
// round trip. Method: the finding carries the closed citation of the closing
// commit, the text prints it on its own line, and the citer rewritten with it
// passes the relocation rule over the same history.
func TestDanglingPathOfAClosedSpecPrintsTheReplacement(t *testing.T) {
	root, closing := closedHistory(t, false)
	report, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	want := specpath.ClosedCitation(closedTarget, closing[:specpath.ClosedCommitDigits])
	if len(report.Dangling) != 1 {
		t.Fatalf("Dangling = %#v, want the one closed path", report.Dangling)
	}
	if got := report.Dangling[0].Replacement; got != want {
		t.Fatalf("Replacement = %q, want %q", got, want)
	}
	line := "    the spec was closed; replace the path and its backticks with: " + want + "\n"
	if !strings.Contains(report.Text(), line) {
		t.Fatalf("Text does not print the replacement line %q:\n%s", line, report.Text())
	}

	repaired := strings.Replace(closedCiterText, "`"+closedTarget+"`", report.Dangling[0].Replacement, 1)
	closed := func(target, commit string) bool {
		confirmed, err := specstatus.ClosedIn(t.Context(), root, "HEAD", target, commit)
		return err == nil && confirmed
	}
	if _, only := specstatus.Relocated(closedCiterText, repaired, closedCiter, false, func(string) bool { return false }, closed); !only {
		t.Fatalf("the replacement the checker printed is refused by the relocation rule:\n%s", repaired)
	}
}

// TestDanglingPathOfAMovedSpecPrintsNoReplacement is the move: the spec is
// filed in another bucket, so its stale path is repaired by pointing at it.
func TestDanglingPathOfAMovedSpecPrintsNoReplacement(t *testing.T) {
	root, _ := closedHistory(t, true)
	report, err := Scan(root)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(report.Dangling) != 1 {
		t.Fatalf("Dangling = %#v, want the one stale path", report.Dangling)
	}
	if got := report.Dangling[0].Replacement; got != "" {
		t.Fatalf("Replacement = %q for a spec that moved, want none", got)
	}
	if strings.Contains(report.Text(), "the spec was closed") {
		t.Fatalf("Text offers a closed citation for a spec that moved:\n%s", report.Text())
	}
}
