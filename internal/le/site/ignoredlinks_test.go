// Design: docs/contributing/gh-pages.md -- what ./le site check refuses to publish
// Related: ignoredlinks.go -- checkIgnoredLinks

package site

import (
	"os/exec"
	"strings"
	"testing"
)

// ignoredLinksFixture is a checkout with one tracked file, one ignored file
// and one tracked file an ignore pattern matches.
func ignoredLinksFixture(t *testing.T) Paths {
	t.Helper()
	paths := Paths{Repository: t.TempDir(), Output: t.TempDir()}
	writeArtifactFile(t, paths.Repository, ".gitignore", "/GENERATED.md\n/kept.md\n")
	writeArtifactFile(t, paths.Repository, "GENERATED.md", "written by a tool")
	writeArtifactFile(t, paths.Repository, "kept.md", "tracked on purpose")
	writeArtifactFile(t, paths.Repository, "docs/guide.md", "tracked")
	for _, arguments := range [][]string{
		{"init", "-q", "-b", "main"},
		{"update-index", "--add", "docs/guide.md", "kept.md", ".gitignore"},
	} {
		command := exec.CommandContext(t.Context(), "git", arguments...)
		command.Dir = paths.Repository
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", arguments, err, output)
		}
	}
	return paths
}

// VALIDATES: the site check refuses a published link to a file git ignores and
// names the file and every page that links to it.
// PREVENTS: a page that sends its reader to a file no push ever publishes.
func TestCheckRefusesALinkToAnIgnoredFile(t *testing.T) {
	paths := ignoredLinksFixture(t)
	const link = repositoryBlob + "/GENERATED.md"
	writeArtifactFile(t, paths.Output, "blog/post/index.html", `<a href="`+link+`#rules">rules</a>`)
	writeArtifactFile(t, paths.Output, "blog/post/index.md", `[rules](`+link+`)`)
	writeArtifactFile(t, paths.Output, "guide/index.html", `<a href="`+repositoryBlob+`/docs/guide.md">guide</a>`)

	refusals, err := checkIgnoredLinks(t.Context(), paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(refusals) != 1 {
		t.Fatalf("refusals = %+v, want the one ignored file", refusals)
	}
	for _, want := range []string{"GENERATED.md", "blog/post/index.html", "blog/post/index.md"} {
		if !strings.Contains(refusals[0].Problem, want) {
			t.Errorf("the refusal does not name %s: %s", want, refusals[0].Problem)
		}
	}
	if report := (&checkReport{IgnoredLinks: refusals}); report.exit() != 1 || len(report.refusals()) != 1 {
		t.Error("the check accepted an artifact that links to an ignored file")
	}
}

// VALIDATES: a tracked file is accepted even when an ignore pattern matches
// it, a file not pushed yet is accepted, and a frozen release is not judged.
// PREVENTS: the check refusing a link that works.
func TestCheckAcceptsLinksToTrackedFiles(t *testing.T) {
	paths := ignoredLinksFixture(t)
	writeArtifactFile(t, paths.Output, "index.html",
		`<a href="`+repositoryBlob+`/kept.md">kept</a><a href="`+repositoryBlob+`/docs/new.md">new</a>`+
			`<a href="https://github.com/example/other/blob/main/GENERATED.md">other</a>`)
	writeArtifactFile(t, paths.Output, "release/26.10.01/index.html", `<a href="`+repositoryBlob+`/GENERATED.md">old</a>`)
	refusals, err := checkIgnoredLinks(t.Context(), paths)
	if err != nil || len(refusals) != 0 {
		t.Fatalf("refusals = %+v, error %v", refusals, err)
	}
}

// PREVENTS: a checkout git cannot read passing as one with no ignored file.
func TestCheckRefusesWhenGitCannotAnswer(t *testing.T) {
	paths := Paths{Repository: t.TempDir(), Output: t.TempDir()}
	t.Setenv("GIT_CEILING_DIRECTORIES", paths.Repository)
	writeArtifactFile(t, paths.Repository, ".git", "not a repository")
	writeArtifactFile(t, paths.Output, "index.html", `<a href="`+repositoryBlob+`/docs/guide.md">guide</a>`)
	if _, err := checkIgnoredLinks(t.Context(), paths); err == nil {
		t.Fatal("a git failure was read as no ignored link")
	}
}
