// Design: website/AI.md -- the wiki is referenced by the site, never republished by it
package sitewiki

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The dates the fixtures commit at, in order.
const (
	firstDay  = "2026-01-01T00:00:00Z"
	secondDay = "2026-01-02T00:00:00Z"
	thirdDay  = "2026-01-03T00:00:00Z"
	fourthDay = "2026-01-04T00:00:00Z"
	fifthDay  = "2026-01-05T00:00:00Z"
)

// The pages of this repository the fixtures follow.
const (
	applianceGuide     = "docs/guide/appliance.md"
	bfdGuide           = "docs/guide/bfd.md"
	containersFeature  = "features/containers.md"
	applianceWikiPage  = "appliance.md"
	zeInstallWikiPage  = "ze-install.md"
	bfdWikiPage        = "bfd.md"
	containersWikiPage = "containers.md"
)

// newRepository answers an empty git repository.
func newRepository(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	fixtureGit(t, root)("init", "--quiet")
	return root
}

// gitAt answers a git runner whose commits carry these two dates.
func gitAt(t *testing.T, root, authored, committed string) func(args ...string) {
	t.Helper()
	// fixtureGit reads the environment when it is made.
	t.Setenv("GIT_AUTHOR_DATE", authored)
	t.Setenv("GIT_COMMITTER_DATE", committed)
	return fixtureGit(t, root)
}

// commitFiles writes files and commits them, authored and committed on one
// date, and answers the commit's ID.
func commitFiles(t *testing.T, root, date string, files map[string]string) string {
	t.Helper()
	return commitRebased(t, root, date, date, files)
}

// commitRebased writes files and commits them with an author date and a
// committer date that differ, as a rebase leaves them.
func commitRebased(t *testing.T, root, authored, committed string, files map[string]string) string {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git := gitAt(t, root, authored, committed)
	git("add", "--all")
	git("commit", "--quiet", "--message", "fixture")
	return headCommit(t, root)
}

// headCommit answers the ID of the commit HEAD names.
func headCommit(t *testing.T, root string) string {
	t.Helper()
	id, err := readGit(root, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(id))
}

// adaptedNote answers a wiki page that follows one page, in the wiki's usual form.
func adaptedNote(path string) string {
	return "# Page\n\nProse.\n\n> Adapted from [main/" + path +
		"](https://github.com/ze-software/ze/blob/main/" + path + ").\n"
}

// laggingWiki answers this repository and a wiki written on the second day from
// its first commit. On the third day the appliance guide and the containers
// declaration changed.
func laggingWiki(t *testing.T) (root, wikiRoot string) {
	t.Helper()
	root = newRepository(t)
	source := commitFiles(t, root, firstDay, map[string]string{
		applianceGuide: "one\n", bfdGuide: "one\n", containersFeature: "one\n",
	})
	wikiRoot = newRepository(t)
	commitFiles(t, wikiRoot, secondDay, map[string]string{
		sourceCommitFile:   source + "\n",
		sidebarFile:        "**Home**\n",
		applianceWikiPage:  adaptedNote(applianceGuide),
		zeInstallWikiPage:  "# Install\n\n*Adapted from " + applianceGuide + ".*\n",
		bfdWikiPage:        adaptedNote(bfdGuide),
		containersWikiPage: adaptedNote(containersFeature),
		"Home.md":          "# Home\n\nRead " + applianceGuide + " first.\n",
	})
	commitFiles(t, root, thirdDay, map[string]string{applianceGuide: "two\n", containersFeature: "two\n"})
	return root, wikiRoot
}

// requireReport compares one wiki line with the text a closure must print.
func requireReport(t *testing.T, have, want string) {
	t.Helper()
	if have != want {
		t.Errorf("the wiki line reads\n%s\nwanted\n%s", have, want)
	}
}

// VALIDATES: AC-8 -- the line names each wiki page behind a page this work
// changed, then counts every page behind and those that name no page.
// PREVENTS: a page that only mentions a docs/ page being counted as following
// it, and a page the closure's own script changes being read as unchanged.
func TestWikiLineNamesPagesBehindAndCountsTheUnjudged(t *testing.T) {
	root, wikiRoot := laggingWiki(t)

	requireReport(t, Report(root, "HEAD", wikiRoot, []string{applianceGuide}, nil),
		"2 page(s) follow what this work changed: appliance.md, ze-install.md; "+
			"3 in all are older than a page they follow, and 1 name none")

	// The script's change has no commit yet, so only changing can carry it.
	uncommitted := []string{bfdGuide}
	requireReport(t, Report(root, "HEAD", wikiRoot, uncommitted, uncommitted),
		"1 page(s) follow what this work changed: bfd.md; "+
			"4 in all are older than a page they follow, and 1 name none")

	requireReport(t, Report(root, "HEAD", wikiRoot, []string{"internal/a.go"}, nil),
		"no page is behind what this work changed; "+
			"3 in all are older than a page they follow, and 1 name none")
}

// VALIDATES: AC-8 -- a commit to one wiki page clears that page alone, with
// .source-commit where it was.
func TestWikiLineClearsAfterATargetedCommit(t *testing.T) {
	root, wikiRoot := laggingWiki(t)
	commitFiles(t, wikiRoot, fourthDay, map[string]string{
		applianceWikiPage: "Updated.\n\n" + adaptedNote(applianceGuide),
	})

	requireReport(t, Report(root, "HEAD", wikiRoot, []string{applianceGuide}, nil),
		"1 page(s) follow what this work changed: ze-install.md; "+
			"2 in all are older than a page they follow, and 1 name none")
}

// VALIDATES: AC-8 -- a full sync clears every page, those it left unchanged
// included, because it moves .source-commit.
// PREVENTS: a sync clearing a page for good: the next change to the page it
// follows puts it behind again.
func TestWikiLineClearsAPageAFullSyncLeftUnchanged(t *testing.T) {
	root, wikiRoot := laggingWiki(t)
	commitFiles(t, wikiRoot, fourthDay, map[string]string{
		sourceCommitFile:  headCommit(t, root) + "\n",
		zeInstallWikiPage: "Updated.\n\n" + adaptedNote(applianceGuide),
	})
	work := []string{applianceGuide}

	requireReport(t, Report(root, "HEAD", wikiRoot, work, nil),
		"no page is behind what this work changed; "+
			"0 in all are older than a page they follow, and 1 name none")

	commitFiles(t, root, fifthDay, map[string]string{applianceGuide: "three\n"})
	requireReport(t, Report(root, "HEAD", wikiRoot, work, nil),
		"2 page(s) follow what this work changed: appliance.md, ze-install.md; "+
			"2 in all are older than a page they follow, and 1 name none")
}

// VALIDATES: a rebase on either side never hides a page that is behind.
//
// Each case leaves the commit with the two dates a rebase gives it: the author
// date of the writing and a later committer date.
func TestARebaseHidesNoPageBehind(t *testing.T) {
	for _, test := range []struct {
		name                        string
		docsAuthored, docsCommitted string
		wikiAuthored, wikiCommitted string
		wantBehind                  bool
	}{
		{"the docs commit was rebased past the wiki commit", secondDay, fourthDay, thirdDay, thirdDay, true},
		{"the wiki commit was rebased past the docs commit", thirdDay, thirdDay, secondDay, fourthDay, true},
		{"neither was rebased and the wiki came last", secondDay, secondDay, thirdDay, thirdDay, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := newRepository(t)
			source := commitFiles(t, root, firstDay, map[string]string{bfdGuide: "one\n"})
			commitRebased(t, root, test.docsAuthored, test.docsCommitted, map[string]string{bfdGuide: "two\n"})
			wikiRoot := newRepository(t)
			commitRebased(t, wikiRoot, test.wikiAuthored, test.wikiCommitted, map[string]string{
				sourceCommitFile: source + "\n", bfdWikiPage: adaptedNote(bfdGuide),
			})

			lag, err := Behind(root, "HEAD", wikiRoot, nil)
			if err != nil {
				t.Fatal(err)
			}
			if behind := len(lag.Behind) == 1; behind != test.wantBehind {
				t.Errorf("behind is %t, wanted %t: %+v", behind, test.wantBehind, lag)
			}
		})
	}
}

// VALIDATES: a change the last sync read stays read after a rebase of this
// repository gives its commit another ID and a later date.
func TestARebasedSourceCommitKeepsWhatItHeld(t *testing.T) {
	root := newRepository(t)
	base := commitFiles(t, root, firstDay, map[string]string{bfdGuide: "one\n"})
	synced := commitFiles(t, root, secondDay, map[string]string{bfdGuide: "two\n"})
	wikiRoot := newRepository(t)
	commitFiles(t, wikiRoot, thirdDay, map[string]string{
		sourceCommitFile: synced + "\n", bfdWikiPage: adaptedNote(bfdGuide),
	})

	fixtureGit(t, root)("checkout", "--quiet", "-b", "rebased", base)
	commitFiles(t, root, fourthDay, map[string]string{"internal/a.go": "package a\n"})
	gitAt(t, root, fifthDay, fifthDay)("cherry-pick", synced)

	lag, err := Behind(root, "HEAD", wikiRoot, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(lag.Behind) != 0 {
		t.Errorf("a change the sync had read is reported again: %+v", lag.Behind)
	}
}

// VALIDATES: a wiki that cannot be compared is reported as unknown, with why.
// PREVENTS: an unreadable .source-commit being read as nothing behind, and its
// value reaching git as an option.
func TestWikiLineSaysWhyItIsUnknown(t *testing.T) {
	for _, test := range []struct{ name, source, want string }{
		{"missing", "", "commits no .source-commit"},
		{"malformed", "--all\n", `holds "--all", which is no full commit ID`},
		{"abbreviated", "94e6deb952\n", "is no full commit ID"},
		{"unknown here", strings.Repeat("a", 40) + "\n", "a commit this checkout does not hold"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := newRepository(t)
			commitFiles(t, root, firstDay, map[string]string{bfdGuide: "one\n"})
			wikiRoot := newRepository(t)
			files := map[string]string{bfdWikiPage: adaptedNote(bfdGuide)}
			if test.source != "" {
				files[sourceCommitFile] = test.source
			}
			commitFiles(t, wikiRoot, secondDay, files)

			report := Report(root, "HEAD", wikiRoot, []string{bfdGuide}, nil)
			if !strings.HasPrefix(report, "unknown: ") {
				t.Errorf("the comparison could not be made, and the line reads %q", report)
			}
			if !strings.Contains(report, test.want) {
				t.Errorf("the line %q does not say %q", report, test.want)
			}
		})
	}
}

// VALIDATES: an absent wiki is ErrNoWiki to a caller and a stated unknown in
// the line, for a directory that is missing and for one that is no checkout.
func TestAnAbsentWikiIsNeverAnEmptyOne(t *testing.T) {
	root := newRepository(t)
	commitFiles(t, root, firstDay, map[string]string{bfdGuide: "one\n"})
	// A directory inside a repository: git alone would answer for the outer one.
	inside := filepath.Join(root, "docs")

	for _, wikiRoot := range []string{filepath.Join(t.TempDir(), "absent"), inside} {
		pages, err := Following(wikiRoot)
		if !errors.Is(err, ErrNoWiki) {
			t.Errorf("%s answered %v and the error %v, wanted ErrNoWiki", wikiRoot, pages, err)
		}
		report := Report(root, "HEAD", wikiRoot, nil, nil)
		if !strings.HasPrefix(report, "unknown: no wiki checkout at "+wikiRoot) {
			t.Errorf("the line for an absent wiki reads %q", report)
		}
	}
}

// VALIDATES: a wiki page that follows a page this repository removed before the
// last sync is named, although no change since can put it behind.
func TestWikiLineNamesAPageWhoseSourceIsGone(t *testing.T) {
	root := newRepository(t)
	source := commitFiles(t, root, firstDay, map[string]string{bfdGuide: "one\n"})
	wikiRoot := newRepository(t)
	commitFiles(t, wikiRoot, secondDay, map[string]string{
		sourceCommitFile: source + "\n", "status.md": adaptedNote("docs/features.md"),
	})

	requireReport(t, Report(root, "HEAD", wikiRoot, nil, nil),
		"no page is behind what this work changed; 0 in all are older than a page they follow, and 0 name none; "+
			"1 follow a page this repository no longer holds: status.md (docs/features.md)")
}

// VALIDATES: every form the wiki's notes take, and that nothing else counts.
//
// Each line but the last four is a form the wiki commits today.
func TestFollowingReadsEachFormOfNote(t *testing.T) {
	const address = "https://github.com/ze-software/ze/blob/main/"
	for _, test := range []struct {
		name, line string
		want       []string
	}{
		{"one link", "> Adapted from [main/docs/guide/bfd.md](" + address + "docs/guide/bfd.md).", []string{bfdGuide}},
		{"two links", "> Adapted from [main/features/containers.md](" + address + "features/containers.md) and [main/docs/guide/bfd.md](" + address + "docs/guide/bfd.md).", []string{containersFeature, bfdGuide}},
		{"a fragment", "> Adapted from [main/docs/guide/bfd.md](" + address + "docs/guide/bfd.md#timers).", []string{bfdGuide}},
		{"a bare path in emphasis", "*Adapted from docs/guide/bfd.md.*", []string{bfdGuide}},
		{"emphasis closed before the stop", "*Adapted from docs/guide/bfd.md* .", []string{bfdGuide}},
		{"prose before the link", "> Adapted from the irr plugin source code, and [docs/guide/bfd.md](" + address + "docs/guide/bfd.md).", []string{bfdGuide}},
		{"a directory beside a page", "> Adapted from [main/docs/guide/bfd.md](" + address + "docs/guide/bfd.md) and [main/docs/architecture/dns/](https://github.com/ze-software/ze/tree/main/docs/architecture/dns).", []string{bfdGuide}},
		{"a page outside docs and features", "> Adapted from [main/README.md](" + address + "README.md).", nil},
		{"source code", "> Adapted from the mup plugin source code (draft-mpmz-bess-mup-safi).", nil},
		{"a link under another label", "> Adapted from [the BFD guide](" + address + "docs/guide/bfd.md).", []string{bfdGuide}},
		{"a page of another project", "> Adapted from [GoBGP](https://github.com/osrg/gobgp/blob/master/docs/sources/bfd.md).", nil},
		{"a mention in prose", "This page was Adapted from docs/guide/bfd.md.", nil},
		{"a link outside a note", "See [the guide](" + address + "docs/guide/bfd.md).", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			wikiRoot := newRepository(t)
			commitFiles(t, wikiRoot, firstDay, map[string]string{
				bfdWikiPage: "# BFD\n\n" + test.line + "\n", sidebarFile: test.line + "\n",
			})
			pages, err := Following(wikiRoot)
			if err != nil {
				t.Fatal(err)
			}
			if len(pages) != 1 {
				t.Fatalf("the wiki holds one page and the answer is %+v", pages)
			}
			if pages[0].Page != bfdWikiPage {
				t.Errorf("the page is named %q", pages[0].Page)
			}
			if !slices.Equal(pages[0].Follows, test.want) {
				t.Errorf("the page follows %v, wanted %v", pages[0].Follows, test.want)
			}
		})
	}
}
