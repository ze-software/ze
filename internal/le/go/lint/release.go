// Design: docs/contributing/testing.md -- the linter is the pinned release
// Related: verifylint.go -- newRunner, which refuses a linter of another release before planning
// Related: added.go -- LintAdded, whose lint= report reads NOT-JUDGED for one
//
// release.go resolves the golangci-lint a run in this checkout starts and
// proves it the release the repository pins (lintversion.Check), once per
// run, before anything is linted with it.

package golint

import (
	"context"
	"errors"
	"os"

	leexec "github.com/ze-software/ze/internal/le/exec"
	"github.com/ze-software/ze/internal/le/go/lintversion"
	"github.com/ze-software/ze/internal/le/heavytool"
	"github.com/ze-software/ze/internal/le/job"
)

// Linter answers the golangci-lint a run in repo starts: the real binary past
// the le shims, with the environment `le exec` gives it (leexec.Program), the
// binary the shim on PATH runs. It answers it only once lintversion.Check has
// proved it the pinned release; a linter of another release, or one that
// cannot say, is the *opererr.Error Check answered, so the caller names the
// install line as the fix. A linter that cannot be resolved is a plain error.
func Linter(ctx context.Context, repo string) (job.Tool, error) {
	linter, err := leexec.Program(repo, []string{heavytool.Linter}, os.Environ())
	if err != nil {
		return job.Tool{}, errors.New("golangci-lint could not be resolved past the le shims: " + firstLine(err.Error()))
	}
	if refusal := lintversion.Check(ctx, lintversion.Run, linter.Path, linter.Environ, repo); refusal != nil {
		return job.Tool{}, refusal
	}
	return linter, nil
}

// pinnedRelease is the runner's release check (runnerOps.release): Linter,
// keeping only its refusal, because the passes start golangci-lint through
// PATH, where the shim runs the same binary inside the run's job slot.
func pinnedRelease(ctx context.Context, root string) error {
	_, err := Linter(ctx, root)
	return err
}
