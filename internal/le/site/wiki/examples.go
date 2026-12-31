// Design: docs/contributing/gh-pages.md -- the wiki's configuration examples, judged as the website's are
//
// Related: actions.go -- `le site wiki check`, which reports what this file answers.
// Related: index.go -- headTree, the reader of the committed HEAD.
package sitewiki

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ExamplePage is one wiki page whose configuration examples are judged.
type ExamplePage struct {
	// Name is the page's file name, such as "firewall.md".
	Name   string
	Source []byte
}

// ExampleRefusal is one example a reader must not be shown as it stands. Its
// Problem names the page and the line.
type ExampleRefusal struct {
	Problem string `json:"problem"`
	Why     string `json:"why"`
	Fix     string `json:"fix"`
}

// ExampleReport is the verdict on every example of the pages handed over.
type ExampleReport struct {
	// Checked counts the marked examples that were judged.
	Checked int
	Refused []ExampleRefusal
}

// ExampleChecker judges the examples of pages with the Ze that repository
// builds. An error means that they could not be judged.
type ExampleChecker func(ctx context.Context, repository string, pages []ExamplePage) (ExampleReport, error)

// exampleChecker is the website's own checker. The site package reads this
// package's index, so it fills this seam from its init and is never imported
// here.
var exampleChecker ExampleChecker

// RegisterExampleChecker installs the checker. It MUST be called once, from an
// init.
func RegisterExampleChecker(checker ExampleChecker) {
	if checker == nil {
		panic("BUG: sitewiki: a nil example checker was registered")
	}
	if exampleChecker != nil {
		panic("BUG: sitewiki: the example checker was registered twice")
	}
	exampleChecker = checker
}

// checkExamples judges the examples of the wiki at wikiRoot: what its HEAD
// commits or, for workingTree, what the author is about to commit.
func checkExamples(ctx context.Context, repository, wikiRoot string, workingTree bool) (ExampleReport, error) {
	if exampleChecker == nil {
		return ExampleReport{}, errors.New("this le was built without the website's example checker, so no wiki example was checked")
	}
	read := committedPages
	if workingTree {
		read = workingPages
	}
	pages, err := read(wikiRoot)
	if err != nil {
		return ExampleReport{}, err
	}
	return exampleChecker(ctx, repository, pages)
}

// committedPages answers the pages the wiki commits, in name order.
func committedPages(wikiRoot string) ([]ExamplePage, error) {
	head, err := readHead(wikiRoot)
	if err != nil {
		return nil, err
	}
	var pages []ExamplePage
	for name := range head.blobs {
		if !isPage(name) {
			continue
		}
		source, err := head.file(name)
		if err != nil {
			return nil, fmt.Errorf("read the wiki page %s: %w", name, err)
		}
		pages = append(pages, ExamplePage{Name: name, Source: source})
	}
	slices.SortFunc(pages, func(left, right ExamplePage) int { return strings.Compare(left.Name, right.Name) })
	return pages, nil
}

// workingPages answers the pages a commit of the whole working directory would
// hold, in name order: each tracked page as it is now, and each new page git
// does not ignore. A page deleted there is not one.
func workingPages(wikiRoot string) ([]ExamplePage, error) {
	listing, err := readGit(wikiRoot, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, fmt.Errorf("list the wiki's working directory: %w", err)
	}
	var names []string
	for name := range strings.SplitSeq(string(listing), "\x00") {
		if strings.Contains(name, "/") {
			continue
		}
		if isPage(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var pages []ExamplePage
	// A conflicted page is listed once for each side.
	for _, name := range slices.Compact(names) {
		source, err := os.ReadFile(filepath.Join(wikiRoot, name)) //nolint:gosec // a page git lists in the checkout the caller was pointed at
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read the wiki page %s: %w", name, err)
		}
		pages = append(pages, ExamplePage{Name: name, Source: source})
	}
	return pages, nil
}
