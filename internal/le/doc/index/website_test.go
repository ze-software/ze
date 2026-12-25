// Design: docs/architecture/core-design.md -- the source anchors of the website's own pages

package docindex

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// websitePagesTree lays out one Go file that a guide and two website pages
// anchor, one page of each format.
func websitePagesTree(t *testing.T) string {
	t.Helper()
	return tree(t, map[string]string{
		"internal/a/a.go":           "package a\n\nfunc Run() {}\n",
		"docs/guide/a.md":           "# A\n\n<!-- source: internal/a/a.go -- Run -->\n",
		"website/compare/a.md":      "# A\n\n<!-- source: internal/a/a.go -- Run -->\n",
		"website/labs/a/index.html": "<main>\n<p>A</p>\n<!-- source: internal/a/a.go -- Run -->\n</main>\n",
	})
}

// VALIDATES: AC-9, the boundary between the two populations. The maps behind
// the coverage gate, the read hooks and the drift check hold documentation
// pages alone.
// PREVENTS: a source link on a website page making that page count as coverage,
// or as required reading before an edit of the Go file.
func TestCoverageAndReadHooksIgnoreWebsiteLinks(t *testing.T) {
	root := websitePagesTree(t)
	const code, guide = "internal/a/a.go", "docs/guide/a.md"

	anchored, err := AnchoredDocumentsByPath(root)
	if err != nil {
		t.Fatalf("AnchoredDocumentsByPath: %v", err)
	}
	if got := anchored[code]; !slices.Equal(got, []string{guide}) {
		t.Errorf("AnchoredDocumentsByPath = %v, want the guide alone", got)
	}
	linked, err := DocumentsByPath(root)
	if err != nil {
		t.Fatalf("DocumentsByPath: %v", err)
	}
	if got := linked[code]; !slices.Equal(got, []string{guide}) {
		t.Errorf("DocumentsByPath = %v, want the guide alone", got)
	}
	claims, err := ClaimsByPath(root)
	if err != nil {
		t.Fatalf("ClaimsByPath: %v", err)
	}
	if got := claimingPages(claims[code]); !slices.Equal(got, []string{guide}) {
		t.Errorf("ClaimsByPath = %v, want the guide alone", got)
	}
	if IsAnchorSource("website/compare/a.md") {
		t.Error("IsAnchorSource accepts a website page")
	}

	// The control: the website population does see both links, so the three
	// answers above leave them out rather than miss them.
	pages, err := WebsitePages(root)
	if err != nil {
		t.Fatalf("WebsitePages: %v", err)
	}
	want := []string{"website/compare/a.md", "website/labs/a/index.html"}
	if got := claimingPages(WebsiteClaimsByPath(pages)[code]); !slices.Equal(got, want) {
		t.Errorf("WebsiteClaimsByPath = %v, want %v", got, want)
	}
}

// claimingPages answers the page of each claim, in order.
func claimingPages(claims []AnchorClaim) []string {
	var pages []string
	for _, claim := range claims {
		pages = append(pages, claim.Doc)
	}
	return pages
}

// VALIDATES: the website population is Markdown and HTML pages, without the
// maintainers' page, dated posts, articles, decks and assets.
// PREVENTS: a frozen or dated page owing its links an edit forever.
func TestIsWebsitePageLeavesOutFrozenAndDatedPages(t *testing.T) {
	cases := map[string]bool{
		"website/compare/bgp.md":            true,
		"website/zeledon/index.html":        true,
		"website/index.html":                true,
		"website/AI.md":                     false,
		"website/assets/header.html":        false,
		"website/blog/posts/a.md":           false,
		"website/changes/posts/a.md":        false,
		"website/talks/linx/index.html":     false,
		"website/data/nav.json":             false,
		"docs/guide/bgp.md":                 false,
		"website-old/compare/bgp.md":        false,
		"website/talks-and-labs/index.html": true,
	}
	for path, want := range cases {
		if got := IsWebsitePage(path); got != want {
			t.Errorf("IsWebsitePage(%q) = %v, want %v", path, got, want)
		}
	}
}

// VALIDATES: a tree without website/ holds no website page, and a page git
// ignores is not part of the population.
// PREVENTS: the check failing on a tree that has no website, or judging a page
// that exists on one machine only.
func TestWebsitePagesReadsTheTreeWithoutIgnoredPages(t *testing.T) {
	root := t.TempDir()
	pages, err := WebsitePages(root)
	if err != nil {
		t.Fatalf("WebsitePages of a tree with no website: %v", err)
	}
	if len(pages) != 0 {
		t.Fatalf("a tree with no website answered %v", pages)
	}

	gitInit(t, root)
	writeFixture(t, filepath.Join(root, ".gitignore"), "/website/local/\n")
	writeFixture(t, filepath.Join(root, "website", "local", "a.md"), "# Local\n")
	writeFixture(t, filepath.Join(root, "website", "labs", "index.html"), "<main></main>\n")
	pages, err = WebsitePages(root)
	if err != nil {
		t.Fatalf("WebsitePages: %v", err)
	}
	if want := []WebsitePage{{Path: "website/labs/index.html", Text: "<main></main>\n"}}; !slices.Equal(pages, want) {
		t.Errorf("WebsitePages = %+v, want %+v", pages, want)
	}
}

// VALIDATES: AC-9, the check. Both check functions report a stale path and an
// undeclared symbol of a website page and count what they read.
// PREVENTS: a renamed file or symbol leaving a website page pointing nowhere.
func TestTheIndexCheckJudgesWebsitePages(t *testing.T) {
	root := websitePagesTree(t)
	writeFixture(t, filepath.Join(root, "website", "compare", "b.md"),
		"# B\n\n<!-- source: internal/a/gone.go -- Run -->\n<!-- source: internal/a/a.go -- Vanished -->\n")
	if err := os.MkdirAll(filepath.Join(root, "ai"), 0o750); err != nil {
		t.Fatal(err)
	}

	for name, judge := range map[string]func(string) (CodeReport, error){
		"CheckCodeIndex":     CheckCodeIndex,
		"CheckCodeIndexFile": CheckCodeIndexFile,
	} {
		report, err := judge(root)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if want := []StaleRef{{Path: "internal/a/gone.go", Doc: "website/compare/b.md", Line: 3}}; !slices.Equal(report.Stale, want) {
			t.Errorf("%s: stale = %+v, want %+v", name, report.Stale, want)
		}
		if len(report.Claims) != 1 || !strings.Contains(report.Claims[0], "website/compare/b.md:4") {
			t.Errorf("%s: claims = %v, want the one of website/compare/b.md:4", name, report.Claims)
		}
		if report.Website == nil {
			t.Fatalf("%s: the report counts no website page", name)
		}
		if want := (WebsiteReport{Pages: 3, Links: 4}); *report.Website != want {
			t.Errorf("%s: website = %+v, want %+v", name, *report.Website, want)
		}
		if report.Paths != 1 {
			t.Errorf("%s: paths = %d, want the one path the guide anchors", name, report.Paths)
		}
		if !strings.Contains(report.Text(), "checked 4 source links in 3 website pages\n") {
			t.Errorf("%s: the text does not count the website pages:\n%s", name, report.Text())
		}
	}
}
