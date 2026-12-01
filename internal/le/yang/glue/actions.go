// Design: docs/architecture/core-design.md -- the yang-glue area, as one command
//
// actions.go is the table. The dispatch, the listing, the help line and the two
// refusals are internal/le/le/action, which every ported area shares.
//
// The actions find the checkout and execute its standalone generator. The
// in-process Check and Write functions also support fixtures without a
// standalone generator.

package yangglue

import (
	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// area is the name this command is typed as, and the prefix leaction removes
// from the gate name to derive its verb.
const area = "yang glue"

var actions = leaction.New(area,
	leaction.Action{Verb: "check", Summary: "check the compiled YANG files", Why: "compile the built-in YANG sources and compare the generated Go and source hashes without writing files",
		Answer: runCheckHere},
	leaction.Action{
		Verb:    "update",
		Summary: "generate Go for built-in YANG",
		Why:     "compile the built-in YANG modules and write their Go data, registration and source hashes",
		Writes:  true,
		Answer:  runWriteHere,
	},
)

// Actions answers the command surface as data.
func Actions() leaction.List { return actions.Actions() }

// Subs is the one-line hint help renders under the command.
func Subs() string { return actions.Subs() }

// Answer is the `le yang glue` command.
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
// than an error, so it answers 1 with the report; a tree that could not be read
// is an error and answers 1 with none.
func runCheck(root string) (CheckReport, int) {
	report, err := checkoutGeneratorReport(root, "check-report", Check)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "Cannot check the built-in YANG cache",
			"The check needs readable sources and a working generator. Correct the reported problem before retrying.",
			"./le yang glue check"))
		return CheckReport{}, 1
	}
	if len(report.Stale) > 0 {
		return report, 1
	}
	return report, 0
}

// runWrite answers the write over one tree.
func runWrite(root string) (WriteReport, int) {
	report, err := checkoutGeneratorReport(root, "update-report", Write)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "Cannot update the built-in YANG cache",
			"The build needs a cache generated from the current sources. Correct the reported problem before retrying.",
			"./le yang glue update"))
		return WriteReport{}, 1
	}
	return report, 0
}
