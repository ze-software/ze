// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- "Rules that no IPsec of this ze uses"
// Related: hold_remove.go -- the command

package cmd

import (
	"os"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
)

func init() {
	registry.MustRegisterRootHandler("ipsec", func(_ *registry.RuntimeContext, args []string) int {
		return runHoldRemove(args, os.Stdout, os.Stderr, dataplane.RemoveKernelRules)
	}, registry.Meta{
		ShortHelp: holdRemoveHelp,
		Mode:      "offline",
		Section:   registry.SectionSystem,
		Subs:      "hold remove",
	})
	command.RegisterShape([]string{holdRemovePath}, command.ShapeTab)
	command.RegisterColumns([]string{holdRemovePath}, command.ColumnOrder{
		"kind", fieldDirection, fieldAction, fieldSrc, fieldDst, fieldTunnelSrc, fieldTunnelDst, fieldSPI,
	})
}
