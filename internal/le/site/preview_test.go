// VALIDATES: a page under review is written where nothing publishes it.
// PREVENTS: an unapproved page in the published site, its sitemap or its search.
package site

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPreviewsStayOutOfThePublishedSite(t *testing.T) {
	if !slices.Contains(strings.Fields(artifactIgnoreContent), strings.SplitAfter(previewDirectory, "/")[0]) {
		t.Errorf("the artifact's ignore file does not name the parent of %s", previewDirectory)
	}
	if !isSourceOnly(drawnSource + "/front.html") {
		t.Errorf("a full build would publish website/%s", drawnSource)
	}
	output := t.TempDir()
	writeProducerPage(t, output, previewDirectory+"/front")
	pages, err := pageRegistry(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 0 {
		t.Errorf("the page registry holds a preview: %v", pages)
	}
}

func TestAFullBuildRendersNoRequestedProducer(t *testing.T) {
	ran := 0
	count := func(Paths) ([]string, error) { ran++; return nil, nil }
	stubProducers(t, Producer{Name: "review", Render: count, OnRequest: true})
	if _, err := renderProducers(Paths{Output: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if ran != 0 {
		t.Error("a full build ran a producer that runs on request only")
	}
	selection, err := selectProducers([]string{"review"})
	if err != nil || len(selection.pages) != 1 {
		t.Errorf("a named run selects %d producers: %v", len(selection.pages), err)
	}
}

func TestDrawnSlots(t *testing.T) {
	got, err := fillDrawn(`<a href="{root}x/">{count}</a>`, "../", []string{"{count}", "3"})
	if err != nil || got != `<a href="../x/">3</a>` {
		t.Errorf("filled %q, %v", got, err)
	}
	for name, test := range map[string]struct {
		template string
		slots    []string
	}{
		"unfilled slot": {"{count}", nil},
		"lost value":    {"nothing", []string{"{count}", "3"}},
		"odd list":      {"{count}", []string{"{count}"}},
	} {
		if _, err := fillDrawn(test.template, "", test.slots); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// VALIDATES: each drawn page has its markup and an address of its own, and each
// source file belongs to a page.
func TestEveryDrawnPageHasItsSources(t *testing.T) {
	source := filepath.Join(repositoryRoot(t), "website", drawnSource)
	entries, err := os.ReadDir(source)
	if err != nil {
		t.Fatal(err)
	}
	named, routes := map[string]bool{}, map[string]bool{}
	for index := range drawnPages {
		page := &drawnPages[index]
		if named[page.Name] || page.Title == "" || page.Description == "" {
			t.Errorf("page %q is named twice or has no title or description", page.Name)
		}
		if routes[page.Route] || !strings.HasPrefix(page.Route, "/") || !strings.HasSuffix(page.Route, "/") {
			t.Errorf("page %q has the address %q, and it needs one of its own between two slashes", page.Name, page.Route)
		}
		named[page.Name], routes[page.Route] = true, true
		if _, err := os.Stat(filepath.Join(source, page.Name+".html")); err != nil {
			t.Error(err)
		}
	}
	for _, entry := range entries {
		name, _, _ := strings.Cut(entry.Name(), ".")
		if !named[name] {
			t.Errorf("website/%s/%s belongs to no page in drawnPages", drawnSource, entry.Name())
		}
	}
}

// VALIDATES: a published page carries its mirror, its style and its script at
// its versioned address, and one under review goes only where it is reviewed.
// PREVENTS: a page Thomas has not approved in the published site.
func TestADrawnPageGoesWhereItsReviewSays(t *testing.T) {
	paths := Paths{Source: t.TempDir(), Output: t.TempDir()}
	for name, content := range map[string]string{
		"p.html": `<h1>Hello</h1><a href="{root}guides/x/">x</a>`, "p.css": "h1 { color: red; }", "p.js": "let a = 1;\n",
	} {
		writeFixtureFile(t, filepath.Join(paths.Source, drawnSource, name), content)
	}
	pages := []drawnPage{{Name: "p", Title: "P - Ze", Description: "A page.", Route: "/labs/p/", Review: true}}
	published := documentationPrefix[1:] + "/labs/p/"
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(paths.Output, filepath.FromSlash(name)))
		return err == nil
	}
	if err := writePreviews(paths, pages); err != nil {
		t.Fatal(err)
	}
	if exists(published+pageIndexFile) || !exists(previewDirectory+"/p/page.css") {
		t.Error("the page under review is published, or is not where it is reviewed")
	}
	if page := readArtifact(t, paths.Output, previewDirectory+"/p/"+pageIndexFile); !strings.Contains(page, "noindex") {
		t.Error("the page under review does not ask search engines to pass it over")
	}
	if !strings.Contains(readArtifact(t, paths.Output, previewDirectory+"/"+pageIndexFile), `<a href="p/">`) {
		t.Error("the list does not link the page under review")
	}
	pages[0].Review = false
	routes, err := pages[0].publish(paths)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 || routes[0] != "/labs/p/" {
		t.Errorf("it answers %v", routes)
	}
	for _, name := range []string{pageIndexFile, "index.md", "page.css", "page.js"} {
		if !exists(published + name) {
			t.Errorf("%s%s is not there", published, name)
		}
	}
	page := readArtifact(t, paths.Output, published+pageIndexFile)
	if strings.Contains(page, "noindex") || !strings.Contains(page, `href="../../guides/x/"`) {
		t.Errorf("the published page is hidden or its link is wrong:\n%s", page)
	}
	if err := writePreviews(paths, pages); err != nil {
		t.Fatal(err)
	}
	if exists(previewDirectory + "/p") {
		t.Error("the review area still holds a published page")
	}
}

// VALIDATES: a render takes away a page that left the list, and leaves the
// pages still on it in place for the reader who has one open.
// PREVENTS: a page under review that answers 404 while it is rendered again.
func TestRemoveOldPreviewsKeepsTheListedPages(t *testing.T) {
	paths := Paths{Output: t.TempDir()}
	writeProducerPage(t, paths.Output, previewDirectory+"/kept")
	writeProducerPage(t, paths.Output, previewDirectory+"/no-longer-listed")
	if err := removeOldPreviews(paths, []drawnPage{{Name: "kept", Review: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(paths.Output, filepath.FromSlash(previewDirectory), "kept", pageIndexFile)); err != nil {
		t.Errorf("a listed page is gone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.Output, filepath.FromSlash(previewDirectory), "no-longer-listed")); !os.IsNotExist(err) {
		t.Errorf("a page that left the list is still there: %v", err)
	}
}
