// Design: docs/architecture/core-design.md -- native documentation verifier actions
// Detail: links.go -- path, citation, suppression, and baseline checks.
// Detail: register.go -- root registration and answer shape.
//
// Package doccheck owns the documentation actions that the verifier runs
// directly. The links action owns its scan. All, hierarchy, and templ-output
// call the Go packages that already own those compositions. The dispatch, the
// listing, the help page and the refusals live in internal/le/le/action.

package doccheck

import (
	"github.com/ze-software/ze/internal/core/textbuf"
	docwiring "github.com/ze-software/ze/internal/le/doc/wiring"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const area = "doc check"

// doesCheck is the vocabulary verb every named gate of this area performs.
const doesCheck = "check"

// actions declares the whole command surface. No action takes a value: each
// judges the checkout, so the table refuses any word after the verb.
var actions = []leaction.Action{
	{
		Verb:    "links",
		Does:    doesCheck,
		Summary: "check instruction links and citations resolve",
		Why:     "instruction links, tracked citations, suppression reasons, and Design references resolve",
		Answer:  atRoot(runLinks),
	},
	{
		Verb:    leaction.SharedName,
		Summary: "run the complete ordered documentation gate",
		Why:     "the complete ordered documentation gate passes",
		Answer:  atRoot(docwiring.Verify),
	},
	{
		Verb:    "templ-output",
		Does:    doesCheck,
		Summary: "check generated templ output matches its sources",
		Why:     "generated templ output matches its sources",
		Answer:  atRoot(docwiring.TemplOutput),
	},
	{
		Verb:    "retired-commands",
		Does:    doesCheck,
		Summary: "refuse retired tags and harness names, and unheld le cites",
		Why: "no tracked line names a retired build tag, harness file name or harness variable, " +
			"or cites an le command le does not hold: its area, namespace and first verb",
		Answer: atRoot(runRetiredCheck),
	},
	{
		Verb:    "retired-selector-values",
		Does:    doesCheck,
		Summary: "refuse a line naming a retired data-plane selector value",
		Why: "no tracked file names a retired data-plane selector value " +
			"outside the declared class and line exceptions",
		Answer: atRoot(runRetiredSelectorCheck),
	},
	{
		Verb:    "hierarchy",
		Does:    doesCheck,
		Summary: "check door targets, docs READMEs, and ai/INDEX.md paths",
		Why: "every ai/doors door-base target resolves on disk, every docs/ directory with markdown has a README " +
			"linking its files and child directories, docs/README.md reaches every doc, and every ai/INDEX.md markdown path resolves from root",
		Answer: atRoot(docwiring.Hierarchy),
	},
}

// table is the area the declaration above builds.
var table = leaction.New(area, actions...)

// Actions returns the whole command surface from its canonical table.
func Actions() leaction.List { return table.Actions() }

// Subs is the one-line action hint shown by help.
func Subs() string { return table.Subs() }

// Answer is the `le doc check` command. Bare, it answers the action listing.
func Answer(args []string) (any, int) { return table.Answer(args) }

// atRoot binds one action to the checkout it judges. A checkout that cannot be
// found answers 2: the gate did not run, which a caller reads apart from a
// tree that failed it.
func atRoot(run func(string) (any, int)) func() (any, int) {
	return func() (any, int) {
		root, err := lepath.Root()
		if err != nil {
			leaction.ReportError(err)
			return nil, 2
		}
		return run(root)
	}
}

func runLinks(root string) (any, int) {
	report, err := checkLinks(root)
	if err != nil {
		return errorReport{Error: err.Error()}, 2
	}
	if len(report.Errors) > 0 {
		return report, 1
	}
	return report, 0
}

// errorReport is an operational failure that prevented a complete judgement.
type errorReport struct {
	Error string `json:"error"`
}

// Text renders the failure for a person.
func (r errorReport) Text() string {
	var out textbuf.Buffer
	return out.Str("error: ").Str(r.Error).Byte('\n').String()
}
