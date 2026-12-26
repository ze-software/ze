// Design: docs/architecture/core-design.md -- le's composition, one import per tool
//
// One package, one register.go, one init(). The composition root imports this
// package; this file owns the command metadata and output shape.
package testmutation

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/le/job"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	job.RegisterMutationRunner(runMutation)
	leroot.Register(area, leroot.GroupGenerate, Answer, registry.Meta{
		Description: "Combine mutation reports and append their per-package scores to committed history.",
		ShortHelp:   "combine mutation reports into history",
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    Subs,
	})
	leroot.RegisterActions(area, Actions)
	leroot.RegisterShape(area, command.ShapeDoc)
}
