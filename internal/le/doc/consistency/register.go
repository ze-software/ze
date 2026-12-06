// Design: docs/architecture/core-design.md -- le's composition, one import per tool
//
// One package, one register.go, one init(). Adding a tool to le is this file
// plus a blank import in internal/le/register.go, and nothing else.

package docconsistency

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// name is the word this command is typed as.
const name = "doc consistency"

// areaDescription is what the gate judges. The area's long help and the action's Why both
// read it, so the two cannot drift.
const areaDescription = "where the code and the documentation disagree: design refs, design decisions, facts, cross-refs, JSON tags, file sizes"

// checkVerb names the gate, which is also what the bare command line runs.
const checkVerb = "check"

// table declares the whole command surface. The one action takes no value: the
// tree is the checkout and the rendering is a pipe operator.
var table = leaction.New(name, leaction.Action{
	Verb:    checkVerb,
	Summary: "check documentation agrees with the code it names",
	Why:     areaDescription,
	Answer:  answerCheck,
})

func init() {
	leroot.Register(name, leroot.GroupGate, Answer, registry.Meta{
		ShortHelp:   "report where code and documentation disagree",
		Description: areaDescription,
		Mode:        "offline",
		// SectionTest is where ze files a tool rather than a product command;
		// internal/perf/cli registers le perf under it for the same reason.
		Section:  registry.SectionTest,
		SubsFunc: table.Subs,
	})
	leroot.RegisterActions(name, table.Actions)

	// The answer carries rows, so the row operators act on the findings rather
	// than being refused. Declaring it lets the engine refuse what the shape
	// cannot support BEFORE the tool walks the tree (ai/rules/cli.md).
	leroot.RegisterShape(name, command.ShapeMap)

	// The census counts this gate as ported from here, in the same init() that
	// registers the command. A claim whose command never registered is red, so
	// the count cannot fall for a tool nothing can reach.

	// `./le commit create` judges the decision rows the commit adds, changes
	// or removes (decisionschange.go), and the fact rows it adds or changes
	// (factschange.go), through this package's one change-set check.
	changecheck.Register(changecheck.Check{Name: changeCheckName, Judge: judgeDocRows})
}

// changeCheckName is the name the package's change-set check registers
// under. A change-set check is its package, so a package registers one: every
// `ze point:` binding in it binds that one name (internal/le/ai/rules,
// changeset.go), and a second registration would leave the binding unable to
// say which check it gates.
const changeCheckName = name + " " + checkVerb

// judgeDocRows answers the refusal of a commit for its decision rows and its
// fact rows together: each judge's refusal, the decisions first, or "" when
// neither refuses. A judge that cannot judge stops the check with its error.
func judgeDocRows(change changecheck.Change) (string, error) {
	decisions, err := judgeDecisionRows(change)
	if err != nil {
		return "", err
	}
	facts, err := judgeFactRows(change)
	if err != nil {
		return "", err
	}
	if decisions == "" {
		return facts, nil
	}
	if facts == "" {
		return decisions, nil
	}
	return decisions + "\n" + facts, nil
}
