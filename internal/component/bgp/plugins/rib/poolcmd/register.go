// Design: docs/architecture/pool-architecture.md -- pool-stats, the operator view of the attribute pools

package poolcmd

import (
	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:pool-stats", Handler: handlePoolStats},
	)
	command.RegisterShape([]string{"show metrics pool"}, command.ShapeTab)
	command.RegisterColumns([]string{"show metrics pool"}, command.ColumnOrder{
		"name", "live-slots", "dead-slots", "live-bytes", "dead-bytes", "intern", "hits", "dedup-rate",
	})
}
