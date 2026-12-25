// Design: website/AI.md -- the wiki is referenced by the site, never republished by it
//
// docs/ is the source of the wiki (ai/rules/documentation.md). A wiki page says
// which page of this repository it follows in a note that opens with "Adapted
// from". This file reads those notes from the wiki's committed HEAD.
//
// Related: index.go -- headTree and readGit, the readers of a committed HEAD.
// Related: behind.go -- which of these pages are behind the page they follow.
package sitewiki

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ErrNoWiki says that no wiki checkout stands where the caller looked.
var ErrNoWiki = errors.New("no wiki checkout")

// adaptedFrom opens the note in which a wiki page names the pages it follows.
const adaptedFrom = "Adapted from"

// followedPage matches a page under docs/ or features/ that a note links or
// names, with or without the "main/" the wiki writes before a path.
//
// The path must start where a word starts, or directly after the address of a
// tree of this repository on GitHub. So a docs/ page of another project, and a
// docs/ directory inside one of our packages, are not read as pages of ours. An
// underscore counts as the start of a word because Markdown opens emphasis with
// it. A directory matches nothing: it is not a page.
var followedPage = regexp.MustCompile(
	`(?:^|[^A-Za-z0-9./-]|https://github\.com/ze-software/ze/(?:blob|raw|tree)/[^/\s)]+/)` +
		`(?:main/)?((?:docs|features)/[A-Za-z0-9_./-]*\.md)`)

// Follow is one wiki page and the pages of this repository it says it follows.
type Follow struct {
	// Page is the wiki page's file name, such as "appliance.md".
	Page string
	// Follows holds repository-relative paths, such as
	// "docs/guide/appliance.md", each once and without a fragment. It is empty
	// for a page that names none.
	Follows []string
}

// Following answers every page the wiki commits, in name order, with the docs/
// and features/ pages it says it follows. A page mentioned anywhere but in an
// "Adapted from" note is not followed.
//
// It answers ErrNoWiki when there is no checkout at wikiRoot.
func Following(wikiRoot string) ([]Follow, error) {
	head, err := readCheckout(wikiRoot)
	if err != nil {
		return nil, err
	}
	return head.following()
}

// readCheckout answers the committed HEAD of the wiki checkout at wikiRoot, or
// ErrNoWiki when none stands there.
//
// The test is for the checkout's own .git. Without it, git would answer for
// whatever repository encloses an empty directory.
func readCheckout(wikiRoot string) (headTree, error) {
	if _, err := os.Stat(filepath.Join(wikiRoot, ".git")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return headTree{}, fmt.Errorf(
				"%w at %s; make one with git clone https://github.com/ze-software/ze.wiki.git %s",
				ErrNoWiki, wikiRoot, wikiRoot)
		}
		return headTree{}, fmt.Errorf("find the wiki checkout: %w", err)
	}
	return readHead(wikiRoot)
}

// following answers what Following does, for a HEAD already listed.
func (h headTree) following() ([]Follow, error) {
	notes, err := h.adaptedNotes()
	if err != nil {
		return nil, err
	}
	var pages []Follow
	for slug := range readPages(h) {
		page := Follow{Page: slug + markdownExtension}
		for _, note := range notes[page.Page] {
			for _, match := range followedPage.FindAllStringSubmatch(note, -1) {
				if !slices.Contains(page.Follows, match[1]) {
					page.Follows = append(page.Follows, match[1])
				}
			}
		}
		pages = append(pages, page)
	}
	slices.SortFunc(pages, func(left, right Follow) int { return strings.Compare(left.Page, right.Page) })
	return pages, nil
}

// adaptedNotes answers the "Adapted from" notes of each committed Markdown
// file, by file name. One git call reads them all.
//
// The options after "grep" switch off what a user's git configuration can add
// to a line of the answer.
func (h headTree) adaptedNotes() (map[string][]string, error) {
	out, err := readGit(h.root, "grep", "--no-color", "--no-line-number", "--no-column",
		"-a", "-z", "-F", "-e", adaptedFrom, wikiTree, "--", "*"+markdownExtension)
	if err != nil {
		// git grep exits 1 when it read everything and matched nothing.
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 {
			return map[string][]string{}, nil
		}
		return nil, fmt.Errorf("read the wiki's notes: %w", err)
	}
	notes := make(map[string][]string, 128)
	for entry := range strings.SplitSeq(string(out), "\n") {
		if entry == "" {
			continue
		}
		// One entry is "<tree>:<name>\0<line>".
		name, line, found := strings.Cut(strings.TrimPrefix(entry, wikiTree+":"), "\x00")
		if !found {
			return nil, fmt.Errorf("read the wiki's notes: unreadable entry %q", entry)
		}
		// Quote and emphasis marks may stand before the note.
		if note := strings.TrimLeft(line, "> \t*_"); strings.HasPrefix(note, adaptedFrom) {
			notes[name] = append(notes[name], note)
		}
	}
	return notes, nil
}
