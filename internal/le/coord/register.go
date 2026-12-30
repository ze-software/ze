// Design: docs/architecture/core-design.md -- le's composition, one import per tool

package coord

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	leroot.Register(areaName, leroot.GroupWorkflow, Answer, registry.Meta{
		Description: "Coordinate multiple concurrent agents: claim specs and paths, check overlaps before editing, and inspect active claims and remote build host slots.",
		ShortHelp:   "coordinate agent claims, overlaps, and remote hosts",
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    Subs,
	})
	leroot.RegisterActions(areaName, Actions)
	leroot.RegisterShape(areaName, command.ShapeDoc)
}
