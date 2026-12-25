// Design: docs/architecture/core-design.md -- the source anchors of the website's own pages
// Overview: codetodocs.go -- the anchor scan and the checks these pages share
//
// website.go reads a population of its own: the pages written only for the
// website, and the pages that compare Ze with other router software, in
// Markdown and in HTML. Their anchors follow the grammar and the validation
// of the documentation trees.
//
// The two populations never mix. The maps codetodocs.go answers drive the
// coverage gate, the read hooks, spec citation and design derivation, and a
// website page in one of them would become a page each of those demands.

package docindex

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// websiteDir holds the website sources.
const websiteDir = "website"

// websiteOutside names what lies under websiteDir and is no part of the
// population: the maintainers' page, the dated change posts and articles, the
// frozen talk decks, and the assets. A directory ends in a slash.
var websiteOutside = []string{
	"website/AI.md",
	"website/assets/",
	"website/blog/",
	"website/changes/",
	"website/talks/",
}

// WebsitePage is one page of the website population.
type WebsitePage struct {
	// Path is relative to the checkout root, in slash form.
	Path string
	// Text is the page source as its author wrote it, anchors included.
	Text string
}

// WebsiteReport counts what a check read of the website population.
type WebsiteReport struct {
	Pages int `json:"pages"`
	// Links is how many source links those pages carry. An anchor that holds
	// two segments carries two.
	Links int `json:"links"`
}

// IsWebsitePage reports whether path is a page of the website population. path
// is relative to the checkout root, in slash form.
func IsWebsitePage(path string) bool {
	if !strings.HasPrefix(path, websiteDir+"/") {
		return false
	}
	for _, outside := range websiteOutside {
		if strings.HasPrefix(path, outside) {
			return false
		}
	}
	return strings.HasSuffix(path, ".md") || strings.HasSuffix(path, ".html")
}

// WebsitePages reads the website population from the working tree, sorted by
// path, without the pages git ignores. A tree with no website/ holds none.
func WebsitePages(root string) ([]WebsitePage, error) {
	base := filepath.Join(root, websiteDir)
	if _, err := os.Stat(base); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	var found []string
	err := filepath.WalkDir(base, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(relative)
		if entry.IsDir() {
			if slices.Contains(websiteOutside, name+"/") {
				return filepath.SkipDir
			}
			return nil
		}
		if IsWebsitePage(name) {
			found = append(found, name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(found)

	kept := filterGitignored(root, []string{websiteDir}, found)
	pages := make([]WebsitePage, 0, len(kept))
	for _, name := range kept {
		body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name))) //nolint:gosec // a website page of the tree the caller named
		if err != nil {
			return nil, err
		}
		pages = append(pages, WebsitePage{Path: name, Text: string(body)})
	}
	return pages, nil
}

// WebsiteClaimsByPath answers, for each code path the given pages anchor, every
// claim written about it, as ClaimsByPath does for the documentation trees.
//
// It reads nothing but its argument, so a caller judging a commit passes the
// pages of the tree that commit produces, and a caller judging the working tree
// passes what WebsitePages answers.
func WebsiteClaimsByPath(pages []WebsitePage) map[string][]AnchorClaim {
	return claimsByPath(websiteIndex(pages))
}

// websiteIndex inverts the source anchors of the given pages.
func websiteIndex(pages []WebsitePage) codeIndex {
	index := newCodeIndex()
	for _, page := range pages {
		index.addPage(page.Path, []byte(page.Text))
	}
	index.sortAllRefs()
	return index
}

// judgeWebsite adds to report the findings and the counts of the website
// population of one tree. The findings join the ones judgeAnchors made for the
// documentation trees, because a stale link is repaired the same way on either.
func judgeWebsite(root string, report *CodeReport) error {
	pages, err := WebsitePages(root)
	if err != nil {
		return err
	}
	index := websiteIndex(pages)
	judged := judgeAnchors(root, index)
	report.Stale = append(report.Stale, judged.Stale...)
	report.Claims = append(report.Claims, judged.Claims...)
	report.Website = &WebsiteReport{Pages: len(pages), Links: len(index.Anchors)}
	return nil
}
