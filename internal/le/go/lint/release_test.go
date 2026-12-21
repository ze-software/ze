package golint

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/go/lintversion"
	"github.com/ze-software/ze/internal/le/job"
)

// staleRelease is the build information a golangci-lint v2.14.0 built from a
// vendor tree prints for `version --debug`: the release CI no longer runs.
const staleRelease = "go\tgo1.27.2\npath\t" + lintversion.Package + "\nmod\tgithub.com/ze-software/ze\t(devel)\t\ndep\t" +
	lintversion.Module + "\tv2.14.0\t\n"

// staleLinter is the refusal lintversion.Check answers for that linter.
func staleLinter(ctx context.Context, root string) *opererr.Error {
	ask := func(context.Context, string, []string) (string, error) { return staleRelease, nil }
	return lintversion.Check(ctx, ask, "/bin/golangci-lint", nil, root)
}

// VALIDATES: `./le go lint run` refuses a golangci-lint of another release
// before any population query starts, and the refusal it returns is the
// operator error whole: the installed and pinned releases, then CI's install
// line as the fix. runHere reports it and exits cannotPlan.
// PREVENTS: a v2.14.0 linter printing "0 issues" on code CI's v2.15.0 lint
// stage refuses.
func TestTheRunnerRefusesALinterOfAnotherRelease(t *testing.T) {
	root, tracked := lintFixture(t)
	ops, calls := fixtureOps(root, tracked)
	ops.release = func(ctx context.Context, root string) error {
		if refusal := staleLinter(ctx, root); refusal != nil {
			return refusal
		}
		return nil
	}
	runner, err := newRunner(t.Context(), root, fixtureChain(root), ops)
	if err == nil {
		t.Fatalf("newRunner accepted a v2.14.0 linter: %+v", runner)
	}
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("the refusal is not an operator error: %v", err)
	}
	if !strings.Contains(refusal.Problem(), "v2.14.0") || !strings.Contains(refusal.Problem(), lintversion.Pinned) {
		t.Errorf("problem %q does not name both releases", refusal.Problem())
	}
	if !strings.HasSuffix(err.Error(), "fix: cd "+root+" && "+lintversion.InstallLine) {
		t.Errorf("the refusal does not end with CI's install line:\n%s", err)
	}
	if len(*calls) != 0 {
		t.Errorf("the refused run still queried: %v", *calls)
	}
}

// VALIDATES: the lint= report's lint of added lines answers NOT-JUDGED for a
// linter of another release, with the problem and why as its reason and CI's
// install line as its fix, keeping the packages it was asked to lint.
// PREVENTS: a commit or push report reading a stale linter's silence as OK.
func TestLintAddedIsNotJudgedWithALinterOfAnotherRelease(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tree := t.TempDir()
	if err := os.WriteFile(filepath.Join(tree, configName), []byte("version: \"2\"\n"), 0o600); err != nil {
		t.Fatalf("write lint config: %v", err)
	}
	added := AddedLines{"pkg/a.go": {{first: 1, last: 1}}}

	stale := LintAdded(ctx, AddedRun{Repo: tree, Tree: tree, Added: added,
		Linter: func(ctx context.Context, repo string) (job.Tool, error) {
			if refusal := staleLinter(ctx, repo); refusal != nil {
				return job.Tool{}, refusal
			}
			return job.Tool{}, nil
		}})
	if stale.State != AddedNotJudged {
		t.Fatalf("state = %d, want not judged", stale.State)
	}
	for _, want := range []string{"v2.14.0", lintversion.Pinned, "GitHub CI"} {
		if !strings.Contains(stale.Detail, want) {
			t.Errorf("detail %q does not name %q", stale.Detail, want)
		}
	}
	if want := "cd " + tree + " && " + lintversion.InstallLine; stale.Fix != want {
		t.Errorf("fix = %q, want %q", stale.Fix, want)
	}
	if len(stale.Packages) != 1 || stale.Packages[0] != "./pkg" {
		t.Errorf("packages = %v, want ./pkg", stale.Packages)
	}

	unresolved := LintAdded(ctx, AddedRun{Repo: tree, Tree: tree, Added: added,
		Linter: func(context.Context, string) (job.Tool, error) {
			return job.Tool{}, errors.New("golangci-lint could not be resolved past the le shims: not found")
		}})
	if unresolved.State != AddedNotJudged {
		t.Fatalf("state = %d, want not judged", unresolved.State)
	}
	if unresolved.Fix != "" {
		t.Errorf("an unresolved linter carries a fix that is not a rerun: %q", unresolved.Fix)
	}
}
