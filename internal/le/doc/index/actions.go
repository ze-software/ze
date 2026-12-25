// Design: docs/architecture/core-design.md -- the doc index area, as one command
//
// actions.go is the command surface of the two generated indexes. The area
// generates two files, ai/DOCS-TO-CODE.md and ai/CODE-TO-DOCS.md, and like
// every other generated file it answers two verbs: `check` judges both files
// and the anchors, and `update` regenerates both files.
//
// The dispatch, the listing, the help line and the two refusals live in
// internal/le/le/action. What stays here is the TABLE.

package docindex

import (
	"errors"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/derived"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// area is the name this command is typed as, and the prefix leaction removes
// from each gate name to derive its verb.
const area = "doc index"

// CoverageCheckFunc checks documentation coverage baseline compliance for root
// and returns human-readable violation lines (empty when compliant).
type CoverageCheckFunc func(root string) ([]string, error)

var coverageCheck CoverageCheckFunc

// RegisterCoverageCheck registers the coverage baseline checker invoked by
// `le doc index check`. Package doccoverage registers CheckBaseline from its
// init() so docindex does not import doccoverage.
func RegisterCoverageCheck(fn CoverageCheckFunc) {
	coverageCheck = fn
}

// actions is the whole command surface.
var actions = leaction.New(area,
	leaction.Action{
		Verb:    "check",
		Summary: "check doc-to-code indexes, anchors, and coverage baseline",
		Why: "ai/DOCS-TO-CODE.md and ai/CODE-TO-DOCS.md match the tree, every " +
			"`<!-- source: -->` anchor in docs/, ai/patterns/, features/, ai/doors/ and the website pages resolves to a real file and symbol, " +
			"and documentation coverage obeys ai/doc-coverage-baseline.txt",
		Answer: check,
	},
	leaction.Action{Verb: "update", Summary: "regenerate DOCS-TO-CODE.md and CODE-TO-DOCS.md", Why: "regenerate ai/DOCS-TO-CODE.md and ai/CODE-TO-DOCS.md",
		Writes: true,
		Answer: update},
)

// IndexReport is the whole answer of one `le doc index` run: the design-doc
// index, the source-anchor index, and any coverage baseline violations.
type IndexReport struct {
	Design             Report     `json:"docs-to-code"`
	Code               CodeReport `json:"code-to-docs"`
	CoverageViolations []string   `json:"coverage-violations,omitempty"`
}

// Text renders the design-doc index, the source-anchor index, and any coverage
// baseline violations for a person. It ends in a newline.
func (r IndexReport) Text() string {
	var tb textbuf.Buffer
	tb.Str(r.Design.Text()).Str(r.Code.Text())
	for _, violation := range r.CoverageViolations {
		tb.Str(violation).Byte('\n')
	}
	return tb.String()
}

// check judges both files, the anchors, and the registered coverage baseline
// check, answering one verdict for all of them.
//
// A stale anchor, an unproven claim, or a coverage baseline violation answers
// 1: none of those is repaired by regenerating the indexes. A file that differs
// from its rendering answers StaleExit (3), so a caller can tell drift that
// `update` repairs from a defect it does not. A tree without ai/ answers 1, the
// generator failure code. An unreadable tree answers 2.
func check() (any, int) {
	tree, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"doc index check cannot find the Ze checkout",
			"the documentation indexes are checked against files inside the Ze checkout",
			"cd into the Ze checkout, then run ./le doc index check",
		))
		return nil, 2
	}

	design, err := Check(tree)
	if err != nil {
		return nil, generatorFailure(err)
	}
	code, err := CheckCodeIndexFile(tree)
	if err != nil {
		return nil, generatorFailure(err)
	}

	var coverageViolations []string
	if coverageCheck != nil {
		coverageViolations, err = coverageCheck(tree)
		if err != nil {
			if opErr, ok := errors.AsType[*opererr.Error](err); ok {
				leaction.ReportError(opErr)
			} else {
				leaction.ReportError(opererr.Wrap(err,
					"doc index check could not run the documentation coverage baseline check",
					"coverage baseline compliance could not be verified",
					"fix the underlying file or git error above, then rerun ./le doc index check",
				))
			}
			return nil, 2
		}
	}

	report := IndexReport{
		Design:             design,
		Code:               code,
		CoverageViolations: coverageViolations,
	}
	if len(code.Stale) > 0 {
		return report, 1
	}
	if len(code.Claims) > 0 {
		return report, 1
	}
	if len(coverageViolations) > 0 {
		return report, 1
	}
	if design.Stale {
		return report, StaleExit
	}
	if code.FileStale {
		return report, StaleExit
	}
	return report, 0
}

// update regenerates both files from the tree.
func update() (any, int) {
	tree, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"doc index update cannot find the Ze checkout",
			"the documentation indexes are written inside the Ze checkout",
			"cd into the Ze checkout, then run ./le doc index update",
		))
		return nil, 2
	}

	// Under the derived-artifact lock, so a hook's removal never cuts through
	// these writes. Here at the action, never inside Update or UpdateCodeIndex:
	// their registered Rebuild runs under Ensure's lock already.
	var report IndexReport
	err = derived.WithLock(tree, func() error {
		design, updateErr := Update(tree)
		if updateErr != nil {
			return updateErr
		}
		code, updateErr := UpdateCodeIndex(tree)
		if updateErr != nil {
			return updateErr
		}
		report = IndexReport{Design: design, Code: code}
		return nil
	})
	if err != nil {
		return nil, generatorFailure(err)
	}
	return report, 0
}

// generatorFailure reports err and answers its exit code: 1 when the tree
// holds no ai/ directory, 2 when the tree could not be read or written.
func generatorFailure(err error) int {
	if errors.Is(err, ErrNoAIDir) {
		leaction.ReportError(opererr.Wrap(err,
			"doc index cannot find the ai/ directory in this checkout",
			"ai/DOCS-TO-CODE.md and ai/CODE-TO-DOCS.md live under ai/",
			"run ./le doc index check from a Ze repository checkout containing ai/",
		))
		return 1
	}
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		leaction.ReportError(opErr)
		return 2
	}
	leaction.ReportError(opererr.Wrap(err,
		"doc index could not read or write the documentation indexes",
		"the index files or source inputs could not be accessed",
		"fix the underlying file or permission error above, then rerun ./le doc index update",
	))
	return 2
}

// Actions answers the command surface as data, so the listing, the Subs line
// help renders, and the test that checks them all read one table.
func Actions() leaction.List { return actions.Actions() }

// Subs is the one-line hint help renders under the command.
func Subs() string { return actions.Subs() }

// Answer is the `le doc index` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }
