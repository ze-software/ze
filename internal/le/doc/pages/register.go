// Design: docs/architecture/le-tooling.md -- le doc pages command registration
// Related: actions.go -- the action table and its handler
//
// Package docpages owns the `./le doc pages` command, which lists the public
// pages a change reaches.
package docpages

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	leroot.Register(area, leroot.GroupReport, Answer, registry.Meta{
		Description: "List the public pages a change reaches: the feature declaration, the user guides, the website-only pages, the comparisons and the wiki pages.",
		ShortHelp:   "list the public pages a change reaches",
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    Subs,
	})
	leroot.RegisterActions(area, Actions)
	leroot.RegisterShape(area, command.ShapeMap)
}
