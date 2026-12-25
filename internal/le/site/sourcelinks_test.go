// Design: website/AI.md -- a website page carries source links, and the published page does not
package site

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	docindex "github.com/ze-software/ze/internal/le/doc/index"
)

// sourceCommentOpen is how a source link starts in a page's source.
const sourceCommentOpen = "<!-- source:"

// VALIDATES: AC-9, for a page authored in HTML and one authored in Markdown.
// The index reads the links of both and refuses the broken ones, and the HTML
// the site publishes holds none of them.
// PREVENTS: a source link leaking into a published page, or a link the site
// drops being one the check never judged.
func TestWebsiteSourceLinksAreIndexedAndNotPublished(t *testing.T) {
	root := t.TempDir()
	paths := Paths{Repository: root, Source: filepath.Join(root, "website"), Output: filepath.Join(root, "artifact")}
	const code = "internal/lab/lab.go"
	htmlSource := strings.Join([]string{
		`<!doctype html>`,
		`<html lang="en">`,
		`<head><title>Lab - Ze</title><meta name="description" content="A lab." /></head>`,
		`<body>`,
		`<main id="top">`,
		`<h1>Lab</h1>`,
		`<p>Ze runs the lab.</p>`,
		`<!-- source: internal/lab/lab.go -- Run -->`,
		`<pre><code>first line`,
		`<!-- source: internal/lab/lab.go -- Run -->`,
		`second line <!-- source: internal/lab/lab.go -- Vanished -->`,
		`third line</code></pre>`,
		`</main>`,
		`</body>`,
		`</html>`,
		``,
	}, "\n")
	markdownSource := "# Peers\n\nZe compares peers.\n<!-- source: internal/lab/gone.go -- peers -> routes -->\n"
	markdownPage := sitePage{
		Source: "website/compare/peers.md",
		Dest:   "compare/peers/" + pageIndexFile,
		Desc:   "How peers compare.",
	}
	writeFixtureFile(t, filepath.Join(root, filepath.FromSlash(code)), "package lab\n\nfunc Run() {}\n")
	writeFixtureFile(t, filepath.Join(paths.Source, "labs", "lab", pageIndexFile), htmlSource)
	writeFixtureFile(t, filepath.Join(root, filepath.FromSlash(markdownPage.Source)), markdownSource)
	writeFixtureFile(t, filepath.Join(paths.Source, "data", "page-links.json"), `{"pages":{}}`)

	report, err := docindex.CheckCodeIndex(root)
	if err != nil {
		t.Fatalf("check the index: %v", err)
	}
	if want := []docindex.StaleRef{{Path: "internal/lab/gone.go", Doc: markdownPage.Source, Line: 4}}; !slices.Equal(report.Stale, want) {
		t.Errorf("stale = %+v, want %+v", report.Stale, want)
	}
	if len(report.Claims) != 1 || !strings.Contains(report.Claims[0], "website/labs/lab/index.html:11") {
		t.Errorf("claims = %v, want the one of website/labs/lab/index.html:11", report.Claims)
	}

	if _, err := renderAuthoredPages(paths); err != nil {
		t.Fatalf("render the authored page: %v", err)
	}
	renderer, err := newDocsRenderer(paths)
	if err != nil {
		t.Fatalf("renderer: %v", err)
	}
	if err := renderer.render(markdownPage); err != nil {
		t.Fatalf("render the Markdown page: %v", err)
	}

	lab := readArtifact(t, paths.Output, "labs/lab/index.html")
	peers := readArtifact(t, paths.Output, markdownPage.Dest)
	for name, page := range map[string]string{"labs/lab": lab, "compare/peers": peers} {
		if strings.Contains(page, sourceCommentOpen) {
			t.Errorf("%s publishes a source link", name)
		}
	}
	if want := "first line\nsecond line\nthird line"; !strings.Contains(lab, want) {
		t.Errorf("the <pre> block lost its lines, want %q in\n%s", want, lab)
	}
	if !strings.Contains(peers, "Ze compares peers.") {
		t.Errorf("the Markdown page lost its text:\n%s", peers)
	}
	if mirror := readArtifact(t, paths.Output, "labs/lab/"+pageMirrorFile); strings.Contains(mirror, "source:") {
		t.Errorf("the mirror of the HTML page carries a source link:\n%s", mirror)
	}
}

// VALIDATES: AC-9, the exception. A talk deck is published byte for byte, a
// source comment its author wrote included.
// PREVENTS: the removal of source links reaching a frozen deck.
func TestTalkDeckIsPublishedUnchanged(t *testing.T) {
	root := t.TempDir()
	paths := Paths{Repository: root, Source: filepath.Join(root, "website"), Output: filepath.Join(root, "artifact")}
	deck := strings.Replace(frozenDeckHTML, "<section>",
		"\n<!-- source: internal/lab/lab.go -- Run -->\n<section>", 1)
	if !strings.Contains(deck, sourceCommentOpen) {
		t.Fatal("the fixture deck holds no source comment")
	}
	writeFixtureFile(t, filepath.Join(paths.Source, "talks", "linx-2026-06", pageIndexFile), deck)

	if _, err := renderAuthoredPages(paths); err != nil {
		t.Fatalf("publish the deck: %v", err)
	}
	if got := readArtifact(t, paths.Output, "talks/linx-2026-06/"+pageIndexFile); got != deck {
		t.Errorf("the published deck is\n%q\nwant the authored bytes\n%q", got, deck)
	}
}

// VALIDATES: a source comment leaves without disturbing the text around it, in
// Markdown and in HTML.
// PREVENTS: a comment at the end of a line joining that line to the next, a
// description that holds `>` being published, and a shown example vanishing.
func TestStripSourceCommentsKeepsTheTextAroundThem(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"a line of its own", "a\n  <!-- source: x.go -- X -->\nb\n", "a\nb\n"},
		{"two on one line", "a\n<!-- source: x.go --> <!-- source: y.go -->\nb\n", "a\nb\n"},
		{"the last line", "a\n<!-- source: x.go -->", "a\n"},
		{"the end of a line", "| a | b | <!-- source: x.go -- X -->\n| c | d |\n", "| a | b |\n| c | d |\n"},
		{"between two words", "one <!-- source: x.go -- X --> two\n", "one two\n"},
		{"a description with a greater-than", "a\n<!-- source: x.go -- X -> Y, a > b -->\nb --> c\n", "a\nb --> c\n"},
		{"over two lines", "a\n<!-- source: x.go --\n     X -->\nb\n", "a\nb\n"},
		{"an example in a code span", "An anchor is `<!-- source: <path> -- Sym -->`.\n", "An anchor is `<!-- source: <path> -- Sym -->`.\n"},
		{"another comment", "<!-- site-block: x -->\n", "<!-- site-block: x -->\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := stripSourceComments(tc.in); got != tc.want {
				t.Errorf("stripSourceComments(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
