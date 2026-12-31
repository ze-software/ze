// Design: docs/architecture/core-design.md -- the wiki-index area, as one command
//
// actions.go is the command surface. `le site wiki update` derives the index
// from the committed HEAD of a wiki checkout and writes the committed file;
// `le site wiki check` reports what the committed file and that HEAD disagree
// about, and names each configuration example of the wiki that Ze refuses.
//
// The pair is the shape `le site facts` already has, and for the same reason: a
// generated file nobody gates goes stale in silence.
//
// Related: index.go -- the derivation and the file format.
// Related: examples.go -- the pages whose examples the check hands to the website's checker.
package sitewiki

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// area is the name this command is typed as.
const area = "site wiki"

// The keywords this area accepts. A value is accepted only after its keyword,
// so a path can never occupy a verb position.
const (
	keywordWiki    = "wiki"
	keywordBaseURL = "base-url"
	// keywordWorkingTree reads the examples an author has not committed yet.
	keywordWorkingTree = "working-tree"
)

var actions = leaction.New(area,
	leaction.Action{Verb: "update",
		Summary: "write the wiki page index from a wiki checkout",
		Why:     "derive the wiki page index from the committed HEAD of a wiki checkout and write website/data/wiki.json, the file the site build reads instead of opening the wiki",
		Writes:  true,
		Parameters: []leaction.Parameter{
			{Keyword: keywordWiki, Kind: leaction.KindPath, Help: "the wiki checkout to read", Value: "directory", Requirement: leaction.Optional},
			{Keyword: keywordBaseURL, Kind: leaction.KindString, Help: "the URL the wiki pages are served under", Value: "url", Requirement: leaction.Optional},
		},
		AnswerArgs: runUpdate},
	leaction.Action{Verb: "check", Heavy: true,
		Summary: "check the wiki index and the wiki's Ze examples",
		Why:     "report whether the committed wiki index still states what the wiki checkout commits at HEAD, and validate the marked configuration examples of the wiki with Linux Ze in Docker, as `site check` does for the website",
		Parameters: []leaction.Parameter{
			{Keyword: keywordWiki, Kind: leaction.KindPath, Help: "the wiki checkout to read", Value: "directory", Requirement: leaction.Optional},
			{Keyword: keywordWorkingTree, Kind: leaction.KindSwitch, Help: "check uncommitted pages; the index is still read at HEAD"},
		},
		AnswerArgs: runCheck},
)

// Actions answers the command surface as data, so the listing, the help line
// and the test that checks them all read one table.
func Actions() leaction.List { return actions.Actions() }

// Subs is the one-line hint help renders under the command.
func Subs() string { return actions.Subs() }

// Answer is the `le site wiki` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }

// written is what the update answers: the file it wrote and what went into it.
type written struct {
	File     string     `json:"file"`
	BaseURL  string     `json:"base-url"`
	Groups   int        `json:"groups"`
	Pages    int        `json:"pages"`
	Unlisted []Unlisted `json:"unlisted,omitempty"`
}

// report is what the check answers.
type report struct {
	File  string `json:"file"`
	Wiki  string `json:"wiki"`
	Stale bool   `json:"stale"`
	// Fix names the action that makes a stale file current, so the answer
	// carries its own next step.
	Fix string `json:"fix,omitempty"`
	// ExamplesFrom says where the examples were read: the wiki's HEAD, or its
	// working tree.
	ExamplesFrom string `json:"examples-from"`
	// Examples counts the marked examples that were judged. It is absent when
	// none could be, which is not the same as a wiki that holds none.
	Examples *int `json:"examples,omitempty"`
	// InvalidExamples names each refused example by page and line.
	InvalidExamples []ExampleRefusal `json:"invalid-examples,omitempty"`
}

// runUpdate is `le site wiki update`.
func runUpdate(arguments leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	wikiRoot, err := wikiCheckout(root, arguments.One(keywordWiki))
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	index, err := Derive(wikiRoot, arguments.One(keywordBaseURL))
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	path, err := Write(root, index)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return written{
		File: path, BaseURL: index.BaseURL, Groups: len(index.Groups),
		Pages: index.PageCount(), Unlisted: index.Unlisted,
	}, 0
}

// runCheck is `le site wiki check`.
func runCheck(arguments leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return checkWiki(ctx, root, arguments.One(keywordWiki), arguments.Has(keywordWorkingTree))
}

// checkWiki judges the wiki checkout named, or the one beside root: its
// committed index, then its examples.
//
// A stale index or a refused example answers 1, and a question that could not
// be put answers 2, so a caller tells the two apart. A machine without the wiki
// beside it gets the second answer, and so does one where no Docker daemon
// answers: the site build needs neither, and this check does. When only the
// examples could not be judged, the answer still says what the index comparison
// found.
func checkWiki(ctx context.Context, root, named string, workingTree bool) (any, int) {
	wikiRoot, err := wikiCheckout(root, named)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the wiki checkout was not found, so nothing was checked",
			"the check reads the pages and the sidebar of a wiki checkout",
			"clone the wiki beside this checkout, or name it with `./le site wiki check wiki <directory>`"))
		return nil, 2
	}
	answer, err := compareIndex(root, wikiRoot)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the wiki page index could not be compared, so nothing was checked",
			"the index is derived from the sidebar and the pages at the wiki's HEAD",
			"correct what the cause names in the wiki, commit it there and run `./le site wiki check` again"))
		return nil, 2
	}
	if workingTree {
		answer.ExamplesFrom = keywordWorkingTree
	}
	examples, err := checkExamples(ctx, root, wikiRoot, workingTree)
	if err != nil {
		leaction.ReportError(examplesUnchecked(err))
		return answer, 2
	}
	answer.Examples = &examples.Checked
	answer.InvalidExamples = examples.Refused
	for _, refusal := range examples.Refused {
		leaction.ReportError(opererr.New(refusal.Problem, refusal.Why, refusal.Fix))
	}
	if len(examples.Refused) > 0 {
		return answer, 1
	}
	if answer.Stale {
		return answer, 1
	}
	return answer, 0
}

// examplesUnchecked is the operator error for examples nobody could judge. A
// cause that already carries its own fix, such as a Docker daemon that did not
// answer, is that error: a second fix would hide the one that works.
func examplesUnchecked(err error) *opererr.Error {
	if operator, ok := errors.AsType[*opererr.Error](err); ok {
		return operator
	}
	return opererr.Wrap(err, "the wiki's configuration examples were not checked",
		"the pages, this checkout's Ze or the validator's answer could not be read",
		"correct what the cause names and run `./le site wiki check` again")
}

// compareIndex answers whether the index committed under root still states what
// the wiki's HEAD does.
func compareIndex(root, wikiRoot string) (report, error) {
	index, err := Derive(wikiRoot, committedBaseURL(root))
	if err != nil {
		return report{}, err
	}
	derived, err := Marshal(index)
	if err != nil {
		return report{}, err
	}
	path := filepath.Join(root, filepath.FromSlash(IndexFile))
	committed, err := os.ReadFile(path) //nolint:gosec // the checkout this action was pointed at
	if err != nil && !os.IsNotExist(err) {
		return report{}, err
	}
	answer := report{File: path, Wiki: wikiRoot, Stale: !bytes.Equal(committed, derived), ExamplesFrom: wikiTree}
	if answer.Stale {
		answer.Fix = "le site wiki update"
	}
	return answer, nil
}

// committedBaseURL answers the base URL the committed index states, so a check
// judges the page list rather than reporting the default as a difference.
func committedBaseURL(root string) string {
	index, err := Read(root)
	// refuse-by-default: guards compareIndex -- an index nobody can read differs from the derived one, so it is reported stale whatever the base URL
	if err != nil {
		return ""
	}
	return index.BaseURL
}

// wikiCheckout answers the wiki checkout this run reads.
//
// The default is the sibling directory, which is where every machine that has
// the wiki keeps it. An absent checkout is an error rather than an empty index:
// writing an index of no pages over the committed one would publish the wiki as
// if it were empty.
func wikiCheckout(root, named string) (string, error) {
	path := named
	if path == "" {
		path = filepath.Join(filepath.Dir(root), "wiki")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(filepath.Join(absolute, sidebarFile))
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("no wiki checkout at %s: it must hold %s", absolute, sidebarFile)
	}
	return absolute, nil
}
