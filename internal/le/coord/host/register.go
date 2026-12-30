// Design: docs/architecture/core-design.md -- le's composition, one import per tool

package host

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	leroot.Register(areaName, leroot.GroupWorkflow, Answer, registry.Meta{
		Description: "Lease shared or exclusive compile/test slots on named remote build hosts, run commands under automatic heartbeat renewal, and inspect wait queues.",
		ShortHelp:   "lease shared or exclusive remote host slots",
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    Subs,
	})
	leroot.RegisterActions(areaName, Actions)
	leroot.RegisterShape(areaName, command.ShapeDoc)
}
