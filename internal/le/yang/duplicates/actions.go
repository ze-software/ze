// Design: docs/architecture/le-tooling.md -- the duplicate YANG declaration check
// Overview: duplicates.go -- the check this area runs

package yangduplicates

import (
	"errors"

	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// area is the name this command is typed as.
const area = "yang duplicates"

var actions = leaction.New(area,
	leaction.Action{Verb: "check", Summary: "refuse a YANG declaration written twice", Why: "one declaration is written once in the shipped modules, so a change to it reaches every place that uses it",
		Answer: runCheck},
)

// Actions answers the command surface as data.
func Actions() leaction.List { return actions.Actions() }

// Subs is the one-line hint help renders under the command.
func Subs() string { return actions.Subs() }

// Answer is the `le yang duplicates` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }

// runCheck answers 1 for a tree that holds a finding and 2 for a tree the
// check could not read, which is a different fact.
func runCheck() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "yang duplicates cannot find the Ze checkout",
			"The check reads the YANG sources of the checkout. Change to a directory inside it before you run the check.",
			checkCommand))
		return nil, 2
	}
	report, err := Check(root, allowlist)
	if err != nil {
		leaction.ReportError(checkRefusal(err))
		return nil, 2
	}
	if len(report.Findings) > 0 {
		return report, 1
	}
	return report, 0
}

// checkRefusal answers the operator error Check refused with, and gives any
// other error the same three parts.
func checkRefusal(err error) *opererr.Error {
	if refusal, operator := errors.AsType[*opererr.Error](err); operator {
		return refusal
	}
	return opererr.Wrap(err, "yang duplicates could not finish the check",
		"No verdict was reached, so a copied declaration may be present. Correct the cause named here, then run the check again",
		checkCommand)
}
