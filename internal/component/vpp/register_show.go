// Design: docs/architecture/api/commands.md -- show vpp command registration and | telemetry pipe alias
// Related: show_status.go -- handleShowVPP operational status producer
// Related: yang/ze-vpp-status-cmd.yang -- YANG command declaration

package vpp

import (
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const (
	cmdShowVPP       = "show vpp"
	wireShowVPP      = "ze-vpp:show-vpp"
	showFieldEnabled = "enabled"
)

func init() {
	// Confine `show vpp` shape, columns, and `| telemetry` alias so child
	// commands (`show vpp trace *`, `show vpp runtime`) never inherit them.
	command.RegisterChildBoundary(cmdShowVPP)
	command.RegisterShape([]string{cmdShowVPP}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowVPP},
		command.ColumnOrder{showFieldEnabled, "start-method", "connected", "api-socket", "telemetry"},
		command.ColumnOrder{"name", showFieldEnabled, "state", "last-poll", "last-error"},
	)
	command.RegisterAliases([]string{cmdShowVPP},
		command.Alias{
			Name:        "telemetry",
			Description: "Show VPP stats-segment telemetry status and groups",
			Expansion:   "get telemetry",
		},
	)
	command.RegisterExamples([]string{cmdShowVPP},
		command.CommandExample{
			Command: cmdShowVPP,
			Summary: "Show VPP lifecycle state and stats-segment telemetry health.",
		},
		command.CommandExample{
			Command: cmdShowVPP + " | telemetry",
			Summary: "Show VPP stats-segment telemetry connectivity and per-group status.",
		},
		command.CommandExample{
			Command: cmdShowVPP + " | json",
			Summary: "Show VPP lifecycle and telemetry status as JSON.",
		},
	)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: wireShowVPP,
			Handler:    handleShowVPP,
		},
	)
}
