// Design: docs/architecture/diagnostics/debug-filtering.md -- debug RPC command registration

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

const cmdShowDebug = "show debug"

func init() {
	pluginserver.RegisterRPCs(RPCs()...)
	command.RegisterChildBoundary(cmdShowDebug, nil)
	command.RegisterShape([]string{cmdShowDebug}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowDebug}, command.ColumnOrder{"name", "level", "flags", "scopes"})
	command.RegisterAddressFields([]string{cmdShowDebug})
}
