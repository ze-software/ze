// Design: docs/architecture/le-tooling.md -- the duplicate YANG declaration check
//
// One package, one register.go, one init(). The composition root links it with
// a blank import in internal/le/register.go.

package yangduplicates

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	leroot.Register(area, leroot.GroupGate, Answer, registry.Meta{
		Description: "Each declaration of the shipped YANG modules is written once: a copied typedef, grouping, node or enumeration, or a typedef that only renames another, is refused.",
		ShortHelp:   "refuse a YANG declaration written twice",
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    Subs,
	})
	leroot.RegisterActions(area, Actions)
	// The findings are the answer's one row set, so the row operators act on them.
	leroot.RegisterShape(area, command.ShapeMap)
}
