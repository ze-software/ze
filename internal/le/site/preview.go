// Design: website/AI.md -- a new page is reviewed at its own address before it is published
// Related: drawn.go holds the pages; artifactignore.go keeps the preview area off the published branch.
package site

import (
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	previewProducerName = "preview"
	// previewDirectory is where the pages are read. The artifact's ignore file
	// names tmp/, and the page registry, the sitemap and the search index pass
	// it over, so a preview cannot reach the published site.
	previewDirectory = "tmp/preview"
	previewNoIndex   = "        <meta name=\"robots\" content=\"noindex\" />\n"
)

// renderPreviews writes every page under review and the list that links them.
// It answers no route, because none of these pages is published.
func renderPreviews(paths Paths) ([]string, error) {
	return nil, writePreviews(paths, drawnPages)
}

func writePreviews(paths Paths, pages []drawnPage) error {
	// A reader may have a page open, so each stays until its new one replaces it.
	for index := range pages {
		page := &pages[index]
		if !page.Review {
			continue
		}
		if err := page.preview(paths); err != nil {
			return fmt.Errorf("preview %s: %w", page.Name, err)
		}
	}
	if err := removeOldPreviews(paths, pages); err != nil {
		return err
	}
	return writePreviewFile(paths, previewDirectory+"/"+pageIndexFile, previewIndex(pages))
}

// preview writes the page where it is reviewed. No mirror goes with it.
func (page *drawnPage) preview(paths Paths) error {
	content, err := page.render(paths)
	if err != nil {
		return err
	}
	if err := page.writeBeside(paths); err != nil {
		return err
	}
	content, _, err = versionPageLinks(content, "", "/"+strings.TrimSuffix(page.dest(), pageIndexFile))
	if err != nil {
		return err
	}
	return writePreviewFile(paths, page.dest(), content)
}

// writePreviewFile writes a file of the review area, which no check of the
// published site looks for.
func writePreviewFile(paths Paths, name, content string) error {
	path := filepath.Join(paths.Output, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // a web server, often another account, serves these bytes
		return err
	}
	return writeAtomicFile(path, []byte(content), 0o644)
}

// removeOldPreviews takes away the directory of each page that is no longer
// under review.
func removeOldPreviews(paths Paths, pages []drawnPage) error {
	directory := filepath.Join(paths.Output, filepath.FromSlash(previewDirectory))
	entries, err := os.ReadDir(directory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if slices.ContainsFunc(pages, func(page drawnPage) bool { return page.Review && page.Name == entry.Name() }) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(directory, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// previewIndex lists the pages under review and the address each would take.
func previewIndex(pages []drawnPage) string {
	dest := previewDirectory + "/" + pageIndexFile
	root := pageRoot(dest)
	var list textbuf.Buffer
	for index := range pages {
		page := &pages[index]
		if !page.Review {
			continue
		}
		address := versionRoute(page.Route)
		list.Str(`<li><a href="`).Str(page.Name).Str(`/">`).Str(html.EscapeString(page.Title)).
			Str(`</a>: would be at <a href="`).Str(html.EscapeString(root + strings.TrimPrefix(address, "/"))).Str(`">`).
			Str(html.EscapeString(address)).Str("</a></li>\n")
	}
	body := "<div class=\"wrap\">\n<h1>Pages under review</h1>\n"
	if waiting := list.String(); waiting == "" {
		body += "<p>No page waits for review.</p>\n"
	} else {
		body += "<p>The published site does not hold these pages.</p>\n<ul>\n" + waiting + "</ul>\n"
	}
	shell := pageShell{Title: "Pages under review - Ze", Description: "The pages of the Ze website that wait for review.",
		Root: root, Path: dest, ExtraHead: previewNoIndex}
	return shell.render(body + "</div>\n")
}
