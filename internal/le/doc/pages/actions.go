// Design: docs/architecture/le-tooling.md -- le doc pages action table
// Related: register.go -- registers this table under `le doc pages`
// Detail: subject.go -- the validated change the list is about
// Detail: pages.go -- the pages of that change

package docpages

import (
	"errors"

	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// area is the name this command is typed as.
const area = "doc pages"

// The keywords that name the change. One line gives exactly one of them.
const (
	keySpec   = "spec"
	keyCommit = "commit"
	keyPath   = "path"
)

var actions = leaction.New(area,
	leaction.Action{
		Verb:    "list",
		Summary: "list the public pages a change reaches",
		Why: "the feature declaration, user guides, website-only pages, comparisons and wiki pages with a declared tie " +
			"to the change, each with that tie; name the change with exactly one of spec, commit and path",
		Parameters: []leaction.Parameter{
			// Exactly one of the three names the change, which a flat keyword
			// table cannot say: subjectOf refuses none and more than one.
			{
				Keyword: keySpec, Kind: leaction.KindLabel, Value: "stem", Requirement: leaction.Optional,
				Help: "the spec whose attributed commits are the change",
			},
			{
				Keyword: keyCommit, Kind: leaction.KindRevision, Value: "revision", Requirement: leaction.Optional,
				Help: "the one commit that is the change",
			},
			{
				Keyword: keyPath, Kind: leaction.KindPath, Value: "directory", Requirement: leaction.Optional,
				Help: "the directory of this checkout whose files are the change",
			},
		},
		AnswerArgs: answerList,
	},
)

// Actions returns the complete command surface as structured data.
func Actions() leaction.List { return actions.Actions() }

// Subs returns the one-line action hint that help renders.
func Subs() string { return actions.Subs() }

// Answer is the `le doc pages` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }

// answerList validates the change the line names, then asks for its pages. It
// answers 2 for a line it refuses and for a list it cannot give.
func answerList(args leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"doc pages list cannot find the Ze checkout",
			"the pages and the change are read from the checkout",
			"cd into the Ze checkout, then run ./le doc pages list again",
		))
		return nil, 2
	}
	selected, err := subjectOf(root, args)
	if err != nil {
		reportRefusal(err)
		return nil, 2
	}
	pages, err := pagesReached(root, selected)
	if err != nil {
		reportRefusal(err)
		return nil, 2
	}
	return pages, 0
}

// reportRefusal prints err. An operator error names its own fix. Any other
// cause is one of the reads the list is built from.
func reportRefusal(err error) {
	if refusal, operator := errors.AsType[*opererr.Error](err); operator {
		leaction.ReportError(refusal)
		return
	}
	leaction.ReportError(opererr.Wrap(err,
		"doc pages list cannot read the change",
		"the list is built from the files the change touches",
		"correct what the cause names, then run ./le doc pages list again",
	))
}
