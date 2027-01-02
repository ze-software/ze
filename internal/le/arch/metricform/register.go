// Design: docs/architecture/core-design.md -- le's composition, one import per tool
//
// One package, one register.go, one init(). Adding a tool to le is this file
// plus a blank import in internal/le/register.go, and nothing else.

package archmetricform

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// area is the name this command is typed as.
const area = "arch metric-form"

// actions is the whole command surface.
var actions = leaction.New(area,
	leaction.Action{Verb: "check", Summary: "refuse a metric outside the one form of Ze", Why: "every metric of Ze's own belongs to a subject: no code registers a whole name that the list of old names does not hold, and no row of that list stays when its metric is gone",
		Answer: runCheck},
	leaction.Action{Verb: "report", Summary: "list each old name and the child spec that converts it", Why: "the metrics that still have to be converted, each with its place in the code, counted for each child spec, and the places whose names the check cannot read",
		Answer: runReport},
)

func init() {
	leroot.Register(area, leroot.GroupGate, actions.Answer, registry.Meta{
		Description: "Every metric of Ze's own has one form: an owner declares a subject, and no code registers a metric by its whole name. The names that still wait for their conversion are the rows of docs/plugin-development/metric-names.tsv, which only shrinks.",
		ShortHelp:   "refuse a metric outside the one form of Ze",
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    actions.Subs,
	})
	leroot.RegisterActions(area, actions.Actions)
	leroot.RegisterShape(area, command.ShapeDoc)

	// `./le commit create` judges what the commit adds and takes away.
	// ze point: none -- metric naming policy is declared in docs/plugin-development/metrics.md rather than ai/rules/
	changecheck.Register(changecheck.Check{Name: area + " check", Judge: judgeChange})
}

// runCheck is the `le arch metric-form check` action. It judges the whole
// tree. It exits 1 on a finding, and 2 on a tree that it cannot read.
func runCheck() (any, int) {
	report, ok := readTree()
	if !ok {
		return nil, 2
	}
	if len(report.Findings) > 0 {
		return report.verdict(), 1
	}
	return report.verdict(), 0
}

// runReport is the `le arch metric-form report` action. It exits 0 on a
// finding, because a reader who asks what is left is no gate.
func runReport() (any, int) {
	report, ok := readTree()
	if !ok {
		return nil, 2
	}
	return report, 0
}

// readTree answers the whole tree, and false after it said why it cannot.
func readTree() (Report, bool) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"arch metric-form found no Ze checkout",
			"it reads the Go source and the list of old names of one checkout",
			"run ./le arch metric-form check from inside the checkout"))
		return Report{}, false
	}
	report, err := checkTree(root, shippedPlaces)
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"arch metric-form could not read the metrics of "+root,
			"a file that it cannot read can hold a metric outside the form",
			"repair the file that the error names, then run ./le arch metric-form check"))
		return Report{}, false
	}
	return report, true
}
