// Design: docs/architecture/diagnostics/debug-filtering.md -- debug RPC command registration

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const cmdShowDebug = "show debug"

func init() {
	plugindispatch.RegisterRPCs(RPCs()...)
	command.RegisterChildBoundary(cmdShowDebug)
	command.RegisterShape([]string{cmdShowDebug}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowDebug}, command.ColumnOrder{"name", "level", "flags", "scopes"})
	command.RegisterAddressFields([]string{cmdShowDebug})
}
