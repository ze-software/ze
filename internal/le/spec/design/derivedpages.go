// Design: docs/contributing/spec-workflow.md -- the spec's Design documents section
// Related: documents.go -- derive, the derivation this answers from

package specdesign

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/le/doc/readrecord"
)

// DerivedPage is one page `le spec design documents` derives for a spec, with
// the first reason the derivation gives for it.
type DerivedPage struct {
	Document string
	Reason   string
}

// DerivedPages answers the pages `le spec design documents` derives for the
// spec at relative, a checkout-relative path, holding text, in the
// derivation's order: the pages whose Design decisions sections the spec owes
// a reading of, and no others. It runs the same derivation as that command,
// over text rather than the file on disk, so the pre-write hook can judge the
// spec an edit proposes. An error is the derivation's: the caller owes a
// verdict on every page it would have listed, so it refuses rather than read
// the answer as "no page".
func DerivedPages(root, relative, text string) ([]DerivedPage, error) {
	cleaned := path.Clean(filepath.ToSlash(relative))
	spec := specFile{
		relative: cleaned,
		stem:     strings.TrimSuffix(path.Base(cleaned), ".md"),
		text:     text,
		sections: readrecord.Sections(text),
	}
	derived, err := derive(root, spec)
	if err != nil {
		return nil, err
	}
	pages := make([]DerivedPage, 0, len(derived.Pages))
	for _, page := range derived.Pages {
		reason := ""
		if len(page.DerivedFrom) != 0 {
			reason = page.DerivedFrom[0]
		}
		pages = append(pages, DerivedPage{Document: page.Document, Reason: reason})
	}
	return pages, nil
}
