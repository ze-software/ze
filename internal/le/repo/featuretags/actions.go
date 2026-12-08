// Design: docs/architecture/core-design.md -- the feature-tags area, as one command
//
// actions.go is the table. The dispatch, the listing, the help line and the two
// refusals are internal/le/le/action, which every ported area shares.
//
// runCheck and runWrite are where the tree is found and a failure becomes an
// exit code. Check and Write take the tree as an argument instead, so a test
// names a fixture by calling the function.

package repofeaturetags

import (
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// area is the name this command is typed as, and the prefix leaction removes
// from the gate name to derive its verb.
const area = "repo feature-tags"

var actions = leaction.New(area,
	leaction.Action{Verb: "check", Summary: "check the files derived from feature-gates.txt", Why: "the four files derived from feature-gates.txt are current: .golangci.yml," +
		" deploy/appliance/ze/config.json, docs/guide/quickstart.md and .github/workflows/codeql.yml." +
		" A stale one leaves a gated package unlinted, unshipped, or unanalysed",
		Answer: runCheckHere},
	leaction.Action{
		Verb:    "update",
		Summary: "rewrite the tag lists from feature-gates.txt",
		Why:     "rewrite the four derived tag lists from feature-gates.txt",
		Writes:  true,
		Answer:  runWriteHere,
	},
)

// Actions answers the command surface as data.
func Actions() leaction.List { return actions.Actions() }

// Subs is the one-line hint help renders under the command.
func Subs() string { return actions.Subs() }

// Answer is the `le repo feature-tags` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }

func runCheckHere() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return runCheck(root)
}

func runWriteHere() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return runWrite(root)
}

// runCheck answers the check over one tree. A stale file is a verdict rather
// than an error, so it answers 1 with the report; a file that could not be read
// or edited is an error and answers 1 with none.
func runCheck(root string) (CheckReport, int) {
	report, err := Check(root)
	if err != nil {
		leaction.ReportError(err)
		return CheckReport{}, 1
	}
	if len(report.Stale) > 0 {
		return report, 1
	}
	return report, 0
}

// runWrite answers the write over one tree.
func runWrite(root string) (WriteReport, int) {
	report, err := Write(root)
	if err != nil {
		leaction.ReportError(err)
		return WriteReport{}, 1
	}
	return report, 0
}
