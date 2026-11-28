// Design: docs/contributing/spec-workflow.md -- moving a spec between queues
// Related: move.go -- Move, the checks and the write the action runs
//
// This file owns registration. Each composition root needs only a blank import
// of this package.

package specmove

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	leroot "github.com/ze-software/ze/internal/le/le/root"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

const commandName = "spec move"

// The keywords of `le spec move`.
const (
	keywordSpec     = "spec"
	keywordTo       = "to"
	keywordPriority = "priority"
	keywordReason   = "reason"
)

// areaDescription is what the action does. The area's long help and the
// action's Why both read it, so the two cannot drift.
const areaDescription = "write a committed spec at the same file name in another queue directory," +
	" changing only its Priority and Release reason rows when given and the citations of its old path," +
	" re-point every tracked file that cites the old path, and print the ./le commit create line that" +
	" lands the move; the old file stays until that commit removes it"

func init() {
	// The table is built once here, so a table that cannot be dispatched
	// panics at init rather than on the first call.
	actions := table()
	leroot.Register(commandName, leroot.GroupWorkflow, Answer, registry.Meta{
		ShortHelp:   "re-file a spec in another queue directory",
		Description: areaDescription,
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    actions.Subs,
	})
	leroot.RegisterActions(commandName, actions.Actions)
	leroot.RegisterShape(commandName, command.ShapeDoc)
}

// table declares the whole command surface. The queue directories and the
// priority values come from their declarations (specpath, specstatus), so a
// queue or a rank added there is offered here with no edit.
func table() leaction.Area {
	ranks := specstatus.Priorities()
	names := make([]string, 0, len(ranks))
	meanings := make(map[string]string, len(ranks))
	for _, rank := range ranks {
		names = append(names, rank.Name)
		meanings[rank.Name] = rank.Meaning
	}
	return leaction.New(commandName, leaction.Action{
		Does:    "move",
		Summary: "re-file a spec in another queue, with its citations",
		Why:     areaDescription,
		Writes:  true,
		Parameters: []leaction.Parameter{
			{
				Keyword: keywordSpec, Kind: leaction.KindSpec, Value: "bucket/spec-name.md",
				Help: "the spec to move, committed and unedited", Requirement: leaction.Required,
			},
			{
				Keyword: keywordTo, Kind: leaction.KindPath, Value: "plan/queue",
				Help: "the queue directory the spec moves to", Requirement: leaction.Required,
				Source: queueCandidates,
			},
			{
				Keyword: keywordPriority, Kind: leaction.KindEnum, Value: "rank",
				Values: names, ValueHelp: meanings,
				Help: "the new Priority row; the old one stays when absent", Requirement: leaction.Optional,
			},
			{
				Keyword: keywordReason, Kind: leaction.KindString, Value: "text",
				Help: "the new Release reason row; the old one stays when absent", Requirement: leaction.Optional,
			},
		},
		AnswerArgs: answer,
	})
}

// queueCandidates offers each current queue directory with its label.
func queueCandidates() []leaction.Candidate {
	categories := specpath.Categories()
	out := make([]leaction.Candidate, 0, len(categories))
	for _, category := range categories {
		out = append(out, leaction.Candidate{Value: category.Dir, Summary: category.Label})
	}
	return out
}

// Answer is the `le spec move` command.
func Answer(args []string) (any, int) {
	return table().Answer(args)
}

// answer moves the spec the line names.
func answer(args leaction.Arguments) (any, int) {
	request := Request{Spec: args.One(keywordSpec), Dir: args.One(keywordTo)}
	if args.Has(keywordPriority) {
		request.Priority = args.One(keywordPriority)
	}
	if args.Has(keywordReason) {
		request.Reason = args.One(keywordReason)
		if strings.TrimSpace(request.Reason) == "" {
			leaction.ReportError(opererr.New("spec move was given an empty reason",
				"the Release reason row says why the spec belongs in its new queue, and an empty one says nothing",
				"./le spec move spec "+request.Spec+" to "+request.Dir+` reason "<why it belongs there>"`))
			return nil, 2
		}
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "spec move cannot find the Ze checkout",
			"the spec and the files that cite it are read and written inside the checkout",
			"cd into the Ze checkout, then run ./le spec move spec "+request.Spec+" to "+request.Dir))
		return nil, 2
	}
	// Every refusal Move answers is an operator error naming its fix, and it
	// writes nothing before the last of them, so a refusal leaves the tree as
	// it was.
	report, err := Move(root, request)
	if err != nil {
		leaction.ReportError(moveRefusal(err, request))
		return nil, 1
	}
	// The move is on disk even when a step after the write failed, so the
	// report and its commit line are answered either way, and the code says
	// whether a problem is owed a look.
	if len(report.Problems) > 0 {
		return report, 1
	}
	return report, 0
}

// moveRefusal answers the operator error Move refused with, and gives any
// other error the fix every failed move shares, so the message always names
// what to run next.
func moveRefusal(err error, request Request) *opererr.Error {
	if refusal, operator := errors.AsType[*opererr.Error](err); operator {
		return refusal
	}
	return opererr.Wrap(err, "spec move stopped before it finished",
		"a step outside the move's own checks failed, so the tree may hold part of the move",
		"git status, then run ./le spec move spec "+request.Spec+" to "+request.Dir+" again")
}
