// Design: docs/features/interfaces.md -- interface rate show + monitor handlers
// Related: interface_rate.go -- the handlers registered here

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const cmdMonitorInterfaceRate = "monitor interface rate"

func init() {
	command.RegisterShape([]string{cmdMonitorInterfaceRate}, command.ShapeTab)
	command.RegisterColumns([]string{cmdMonitorInterfaceRate},
		command.ColumnOrder{fieldName, "rx-bps", "tx-bps", "rx-pps", "tx-pps"},
	)
	command.RegisterAddressFields([]string{cmdMonitorInterfaceRate})
	command.RegisterPipeFilters([]string{cmdMonitorInterfaceRate},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Stream traffic rates for one interface",
			Argument:    command.ArgText,
			Keys:        []string{fieldName},
			KeyKinds:    map[string]string{fieldName: command.ValueKindName},
		},
	)
	// One word after the command is the interface it streams
	// (`monitor interface rate eth0` runs as `| limit name eth0`) where the
	// dispatcher judges the line; monitorRateNames still refuses a word on
	// the stream route, which does not.
	command.RegisterDefaultSelector([]string{cmdMonitorInterfaceRate}, command.SelectByKey(fieldName))

	// The rates live in the iface plugin's tracker, so the stream and its
	// one-shot sample forward to the command that plugin serves.
	plugindispatch.RegisterPluginStreamingHandler(cmdMonitorInterfaceRate, plugindispatch.OneShotSample,
		iface.RateCommand, streamInterfaceRate)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-iface:monitor-interface-rate",
			Handler:    handleMonitorInterfaceRate,
		},
		plugindispatch.RPCRegistration{
			WireMethod:    "ze-iface:show-fleet-source-iface",
			Handler:       handleShowFleetSourceIface,
			PluginCommand: iface.FleetSourceCommand,
		},
	)
}
