// Design: docs/architecture/core-design.md -- le's composition, one import per tool
// Related: exposedsurface.go -- the scan and the Answer entry point

package archexposedsurface

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// areaDescription is what the gate judges. The area's long help and the check's
// Why both read it.
const areaDescription = "every place where Ze reads network input before it knows the sender is declared, with its limits and its fuzz target"

// checkVerb names the gate, which is also what the bare command line runs.
const checkVerb = "check"

var table = leaction.New(name, leaction.Action{
	Verb:    checkVerb,
	Summary: "check each reader of network input is declared",
	Why:     areaDescription,
	Answer:  answerCheck,
}, leaction.Action{
	Verb:    "list",
	Summary: "list what a stranger on the network can reach",
	Why:     "the attacks before a release need a complete list of targets",
	Answer:  answerList,
})

func init() {
	leroot.Register(name, leroot.GroupGate, Answer, registry.Meta{
		ShortHelp:   "declare each place that reads a stranger's bytes",
		Description: areaDescription,
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    table.Subs,
	})
	leroot.RegisterActions(name, table.Actions)
	leroot.RegisterShape(name, command.ShapeMap)
}
