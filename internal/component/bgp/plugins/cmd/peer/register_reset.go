// Design: docs/architecture/cli/command-verbs.md -- explicit targets for actions.
// Related: reset.go -- BGP reset command handlers and selection logic.

package peer

import (
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	for _, declaration := range []resetCommand{
		{resetPath + " all", "ze-bgp:reset-all", resetAll, []resetDirection{resetHard}},
		{resetPath + " external", "ze-bgp:reset-external", resetExternal, []resetDirection{resetHard}},
		{resetPath + " peer-group hard", "ze-bgp:reset-group-hard", resetGroup, []resetDirection{resetHard}},
		{resetPath + " peer-group soft in", "ze-bgp:reset-group-soft-in", resetGroup, []resetDirection{resetIn}},
		{resetPath + " peer-group soft out", "ze-bgp:reset-group-soft-out", resetGroup, []resetDirection{resetOut}},
		{resetPath + " peer-group soft both", "ze-bgp:reset-group-soft-both", resetGroup, []resetDirection{resetIn, resetOut}},
	} {
		plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{WireMethod: declaration.method, Handler: declaration.handle})
		command.RegisterInstanceCommand(declaration.path)
		command.RegisterShape([]string{declaration.path}, command.ShapeTab)
		command.RegisterColumns([]string{declaration.path}, command.ColumnOrder{
			fieldPeer, fieldName, fieldGroup, fieldAction, resetFieldResult, resetFieldReason,
		})
	}
	plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{WireMethod: "ze-bgp:rib-replay-destination",
		Handler: refuseDirectReplay, PluginCommand: boundReplayPath})
}
