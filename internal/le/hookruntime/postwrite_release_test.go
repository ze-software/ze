// Related: postwrite.go -- postLintRelease, the post-edit lint's release check
package hookruntime

import (
	stdcontext "context"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/go/lintversion"
	"github.com/ze-software/ze/internal/le/job"
)

// releaseAsk is a lintversion.Ask whose linter prints the build information
// of a vendor build of release.
func releaseAsk(release string) lintversion.Ask {
	return func(stdcontext.Context, string, []string) (string, error) {
		return "go\tgo1.27.2\nmod\tgithub.com/ze-software/ze\t(devel)\t\ndep\t" + lintversion.Module + "\t" + release + "\t\n", nil
	}
}

// VALIDATES: the post-edit lint lints with the pinned golangci-lint release,
// and for any other release prints its "lint did NOT run" line, naming the
// installed and pinned releases, with CI's install line as the command to run.
// The verdict blocks (code 2), so it reaches the agent that made the edit.
// PREVENTS: a v2.14.0 linter's "0 issues" reading as a clean edit while CI's
// v2.15.0 lint stage refuses the same lines.
func TestPostLintRefusesALinterOfAnotherRelease(t *testing.T) {
	const module = "/home/dev/ze"
	const pkg = "./internal/le/hookruntime/..."
	linter := job.Tool{Path: "/home/dev/go/bin/golangci-lint"}

	if pinned := postLintRelease(t.Context(), releaseAsk(lintversion.Pinned), linter, module, pkg); pinned != nil {
		t.Fatalf("the pinned release was refused: %+v", pinned)
	}
	stale := postLintRelease(t.Context(), releaseAsk("v2.14.0"), linter, module, pkg)
	if stale == nil {
		t.Fatal("a v2.14.0 linter was let lint")
	}
	if stale.code != 2 {
		t.Errorf("code = %d, want 2: only a blocking verdict reaches the agent", stale.code)
	}
	for _, want := range []string{"lint did NOT run on " + pkg, linter.Path, "v2.14.0", lintversion.Pinned} {
		if !strings.Contains(stale.message, want) {
			t.Errorf("message does not name %q:\n%s", want, stale.message)
		}
	}
	if want := "  Run: cd " + module + " && " + lintversion.InstallLine; !strings.HasSuffix(stale.message, want) {
		t.Errorf("message does not end with CI's install line %q:\n%s", want, stale.message)
	}
}
