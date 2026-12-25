// Design: docs/architecture/le-tooling.md -- the inputs `le doc pages list` derives its answer from
// Overview: actions.go -- the action that asks for the pages of one subject
// Detail: change.go -- the files of the change
// Detail: report.go -- what the action answers
// Related: ../reach/reach.go -- the derivation, which the commit gate shares

package docpages

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/commit"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
	docreach "github.com/ze-software/ze/internal/le/doc/reach"
	"github.com/ze-software/ze/internal/le/feature"
	"github.com/ze-software/ze/internal/le/repo/objects"
	sitewiki "github.com/ze-software/ze/internal/le/site/wiki"
)

// publishedTree is the tree whose site manifest says what the website
// publishes. A page row nobody committed publishes nothing yet.
const publishedTree = "HEAD"

// pagesReached answers the pages selected reaches. The declarations, the links
// and the wiki are read as they stand now, whatever the age of the change,
// because those are the pages somebody can still correct.
func pagesReached(root string, selected subject) (report, error) {
	declarations, malformed, err := feature.Load(root)
	if err != nil {
		return report{}, unreadInput(err, "the feature declarations", selected)
	}
	documents, err := docindex.ClaimsByPath(root)
	if err != nil {
		return report{}, unreadInput(err, "the source links of docs/ and features/", selected)
	}
	website, err := docindex.WebsitePages(root)
	if err != nil {
		return report{}, unreadInput(err, "the pages under website/", selected)
	}
	linked := map[string]bool{}
	addLinked(linked, documents)
	addLinked(linked, docindex.WebsiteClaimsByPath(website))
	changed, err := changeOf(root, selected, linked)
	if err != nil {
		return report{}, err
	}
	published, err := commit.SitePages(root, publishedTree)
	if err != nil {
		return report{}, unreadInput(err, "the pages the website publishes", selected)
	}
	dataFiles, err := comparisonData(root)
	if err != nil {
		return report{}, unreadInput(err, "the data files of the comparison pages", selected)
	}
	follows, err := sitewiki.Following(filepath.Join(filepath.Dir(root), "wiki"))
	wikiProblem := ""
	if err != nil {
		if !errors.Is(err, sitewiki.ErrNoWiki) {
			return report{}, unreadInput(err, "the wiki", selected)
		}
		wikiProblem = err.Error()
	}

	answer, err := docreach.Derive(&docreach.Input{
		Changed:      changed.files,
		Touched:      changed.touched,
		Declarations: declarations,
		Published:    published,
		Documents:    documents,
		Website:      website,
		DataFiles:    dataFiles,
		Follows:      follows,
	})
	if err != nil {
		return report{}, unreadInput(err, "the pages of the change", selected)
	}
	return newReport(selected, len(changed.files), &answer, malformed, wikiProblem), nil
}

// unreadInput refuses a list that one of its inputs is missing from: the pages
// it would leave out would read as pages the change does not reach.
func unreadInput(cause error, input string, selected subject) error {
	return opererr.Wrap(cause, input+" cannot be read",
		"the list would leave out every page they tie to the change",
		"correct what the cause names, then run ./le doc pages list "+selected.String()+" again")
}

// addLinked adds to linked each Go file a claim names a symbol of. A test file
// states no behavior a page describes, so the pages that link one are tied by
// the file.
func addLinked(linked map[string]bool, claims map[string][]docindex.AnchorClaim) {
	for path, named := range claims {
		if !strings.HasSuffix(path, ".go") {
			continue
		}
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		for index := range named {
			if len(named[index].Symbols) != 0 {
				linked[path] = true
				break
			}
		}
	}
}

// comparisonData reads which data file each comparison page renders, from the
// tree commit.SitePages reads.
func comparisonData(root string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitDeadline)
	defer cancel()
	tree, err := objects.ResolveTree(ctx, root, publishedTree)
	if err != nil {
		return nil, err
	}
	manifest, present, err := objects.ReadPath(ctx, root, tree, docreach.ManifestFile)
	if err != nil {
		return nil, err
	}
	if !present {
		return nil, errors.New(docreach.ManifestFile + " is not committed")
	}
	// An absent file reads as no constant, and a row that needs one is then
	// refused by name.
	constants, _, err := objects.ReadPath(ctx, root, tree, docreach.ManifestConstantsFile)
	if err != nil {
		return nil, err
	}
	return docreach.ComparisonData(string(manifest), string(constants))
}
