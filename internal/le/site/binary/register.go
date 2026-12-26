// Design: docs/architecture/core-design.md -- le's composition, one import per tool
//
// One package, one register.go, one init(). Adding a tool to le is this file
// plus a blank import in internal/le/register.go, and nothing else.
package sitebinary

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	leroot.Register(commandName, leroot.GroupGenerate, Answer, registry.Meta{
		Description: "The binary map the homepage draws: measure the compiled code of a built Ze binary, by source file, into website/data/binary-map.json.",
		ShortHelp:   "measure a Ze binary for the homepage map",
		Mode:        "offline",
		// SectionTest is where ze files a tool rather than a product command,
		// as internal/le/site/facts does.
		Section: registry.SectionTest,
		// Derived from the action table, so help cannot disagree with the
		// listing about which action WRITES (actions.go, actions).
		SubsFunc: Subs,
	})
	leroot.RegisterActions(commandName, Actions)

	// The update answers one map, as le site release does.
	leroot.RegisterShape(commandName, command.ShapeMap)
}
