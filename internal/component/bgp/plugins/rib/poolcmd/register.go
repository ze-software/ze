// Design: docs/architecture/pool-architecture.md -- pool-stats, the operator view of the attribute tables

package poolcmd

import (
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:pool-stats", Handler: handlePoolStats},
	)
	command.RegisterShape([]string{"show metrics pool"}, command.ShapeTab)
	command.RegisterColumns([]string{"show metrics pool"}, command.ColumnOrder{
		"name", "live-slots", "waiting-slots", "free-slots",
		"live-bytes", "waiting-bytes", "free-bytes", "intern", "hits", "dedup-rate",
	})
}
