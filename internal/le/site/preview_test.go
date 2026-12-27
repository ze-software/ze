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
	if !isSourceOnly(previewSource + "/front.html") {
		t.Errorf("a full build would publish website/%s", previewSource)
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

func TestPreviewSlots(t *testing.T) {
	got, err := fillPreview(`<a href="{root}x/">{count}</a>`, "../", []string{"{count}", "3"})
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
		if _, err := fillPreview(test.template, "", test.slots); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// VALIDATES: each page under review has its markup and names only its own files.
func TestEveryPreviewHasItsSources(t *testing.T) {
	source := filepath.Join(repositoryRoot(t), "website", previewSource)
	entries, err := os.ReadDir(source)
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]bool{}
	for index := range previewPages {
		page := &previewPages[index]
		if named[page.Name] || page.Title == "" || page.Description == "" {
			t.Errorf("page %q is named twice or has no title or description", page.Name)
		}
		named[page.Name] = true
		if _, err := os.Stat(filepath.Join(source, page.Name+".html")); err != nil {
			t.Error(err)
		}
	}
	for _, entry := range entries {
		name, _, _ := strings.Cut(entry.Name(), ".")
		if !named[name] {
			t.Errorf("website/%s/%s belongs to no page in previewPages", previewSource, entry.Name())
		}
	}
}

// VALIDATES: a render takes away a page that left the list, and leaves the
// pages still on it in place for the reader who has one open.
// PREVENTS: a page under review that answers 404 while it is rendered again.
func TestRemoveOldPreviewsKeepsTheListedPages(t *testing.T) {
	paths := Paths{Output: t.TempDir()}
	kept := previewDirectory + "/" + previewPages[0].Name
	writeProducerPage(t, paths.Output, kept)
	writeProducerPage(t, paths.Output, previewDirectory+"/no-longer-listed")
	if err := removeOldPreviews(paths); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(paths.Output, filepath.FromSlash(kept), pageIndexFile)); err != nil {
		t.Errorf("a listed page is gone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.Output, filepath.FromSlash(previewDirectory), "no-longer-listed")); !os.IsNotExist(err) {
		t.Errorf("a page that left the list is still there: %v", err)
	}
}
