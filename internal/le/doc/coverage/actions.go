// Design: docs/contributing/navigating-the-code.md -- le doc coverage action table
// Related: register.go -- registers this table under `le doc coverage`
// Related: coverage.go -- subsystem, file, and registry coverage producer
// Related: baseline.go -- shrink-only baseline writer and ratchet check
//
// actions.go declares the command surface for `./le doc coverage`: report
// (with optional unit <dir>), path <path>, baseline write, and check.
package doccoverage

import (
	"errors"

	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// area is the name this command is typed as.
const area = "doc coverage"

const (
	unitKeyword         = "unit"
	pathValue           = "path"
	baselineActionValue = "action"
	baselineWriteValue  = "write"
	doesReport          = "report"
	doesUpdate          = "update"
)

var actions = leaction.New(area,
	leaction.Action{
		Verb:    "report",
		Summary: "report subsystem and file documentation coverage",
		Why: "counts of uncovered subsystems, missing README.md files, missing or catch-all primary design docs, " +
			"and uncovered files; pass unit <dir> to inspect one subsystem",
		Parameters: []leaction.Parameter{{
			Keyword:     unitKeyword,
			Kind:        leaction.KindPath,
			Value:       "dir",
			Requirement: leaction.Optional,
			Help:        "subsystem directory to inspect",
		}},
		AnswerArgs: answerReport,
	},
	leaction.Action{
		Verb:    "path",
		Does:    doesReport,
		Summary: "show required and advisory docs for one path",
		Why: "required pages (subsystem README.md, primary design doc, // Design: pages), " +
			"advisory anchor pages, and whether this context read each",
		Parameters: []leaction.Parameter{{
			Kind:        leaction.KindPath,
			Value:       pathValue,
			Requirement: leaction.Required,
			Help:        "repository-relative file or directory path",
		}},
		AnswerArgs: answerPath,
	},
	leaction.Action{
		Verb:    "baseline",
		Does:    doesUpdate,
		Summary: "rewrite the shrink-only doc coverage baseline",
		Why:     "rewrite ai/doc-coverage-baseline.txt from current uncovered subsystems and files",
		Writes:  true,
		Parameters: []leaction.Parameter{{
			Kind:        leaction.KindEnum,
			Value:       baselineActionValue,
			Requirement: leaction.Required,
			Help:        "baseline operation to run",
			Values:      []string{baselineWriteValue},
			ValueHelp: map[string]string{
				baselineWriteValue: "rewrite ai/doc-coverage-baseline.txt from current gaps",
			},
		}},
		AnswerArgs: answerBaseline,
	},
	leaction.Action{
		Verb:    "check",
		Summary: "refuse new uncovered subsystems or baseline growth",
		Why: "refuse covered entries still listed in ai/doc-coverage-baseline.txt, " +
			"new uncovered subsystems or files absent at HEAD, or baseline growth",
		Answer: answerCheck,
	},
)

// Actions returns the complete command surface as structured data.
func Actions() leaction.List { return actions.Actions() }

// Subs returns the one-line action hint that help renders.
func Subs() string { return actions.Subs() }

// Answer is the `le doc coverage` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }

func repoRoot(verb string) (string, bool) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"doc coverage "+verb+" cannot find the Ze checkout",
			"documentation coverage reads files inside the Ze checkout",
			"cd into the Ze checkout, then run ./le doc coverage "+verb,
		))
		return "", false
	}
	return root, true
}

func answerReport(args leaction.Arguments) (any, int) {
	root, ok := repoRoot("report")
	if !ok {
		return nil, 2
	}
	if args.Has(unitKeyword) {
		unit, err := BuildUnitReport(root, args.One(unitKeyword))
		if err != nil {
			return reportError(err)
		}
		return unit, 0
	}
	report, err := BuildReport(root)
	if err != nil {
		return reportError(err)
	}
	return report, 0
}

func answerPath(args leaction.Arguments) (any, int) {
	root, ok := repoRoot("path")
	if !ok {
		return nil, 2
	}
	report, err := InspectPath(root, args.One(pathValue))
	if err != nil {
		return reportError(err)
	}
	return report, 0
}

func answerBaseline(_ leaction.Arguments) (any, int) {
	root, ok := repoRoot("baseline write")
	if !ok {
		return nil, 2
	}
	report, err := WriteBaseline(root)
	if err != nil {
		return reportError(err)
	}
	return report, 0
}

func answerCheck() (any, int) {
	root, ok := repoRoot("check")
	if !ok {
		return nil, 2
	}
	report, err := CheckBaseline(root)
	if err != nil {
		return reportError(err)
	}
	if len(report.Violations) > 0 {
		return report, 1
	}
	return report, 0
}

func reportError(err error) (any, int) {
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		leaction.ReportError(opErr)
		return nil, 1
	}
	leaction.ReportError(opererr.Wrap(err,
		"doc coverage could not complete the request",
		"the repository files or baseline could not be inspected",
		"fix the underlying file or git error above, then rerun ./le doc coverage",
	))
	return nil, 2
}
