// Design: docs/architecture/core-design.md -- le's composition, one import per tool
// Related: nameresolution.go -- the AST check and Answer entry point
//
// One package, one register.go, one init(). Adding a tool to le is this file
// plus a blank import in internal/le/register.go, and nothing else.

package archnameresolution

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// areaDescription is what the gate judges. The area's long help and the
// action's Why both read it, so the two cannot drift.
const areaDescription = "no shipped Ze code or linked vendored package bypasses Ze's DNS lookup or reads /etc/resolv.conf"

// checkVerb names the gate, which is also what the bare command line runs.
const checkVerb = "check"

// table declares the whole command surface. The one action takes no value: the
// tree is the checkout and the rendering is a pipe operator.
var table = leaction.New(name, leaction.Action{
	Verb:    checkVerb,
	Summary: "check name lookups stay on Ze's resolver",
	Why:     areaDescription,
	Answer:  answerCheck,
})

func init() {
	leroot.Register(name, leroot.GroupGate, Answer, registry.Meta{
		ShortHelp:   "route every name lookup through Ze's DNS resolver",
		Description: areaDescription,
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    table.Subs,
	})
	leroot.RegisterActions(name, table.Actions)
	leroot.RegisterShape(name, command.ShapeMap)
}
