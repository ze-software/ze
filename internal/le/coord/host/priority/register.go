// Design: docs/architecture/core-design.md -- le's composition, one import per tool

package priority

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	leroot.Register(areaName, leroot.GroupWorkflow, Answer, registry.Meta{
		Description: "Inspect, set, or clean modular priority rules that boost matching remote host compile queue requests.",
		ShortHelp:   "manage remote host queue priority rules",
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    Subs,
	})
	leroot.RegisterActions(areaName, Actions)
	leroot.RegisterShape(areaName, command.ShapeDoc)
}
