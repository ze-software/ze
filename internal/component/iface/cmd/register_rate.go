// Design: docs/features/interfaces.md -- interface rate show + monitor handlers
// Related: interface_rate.go -- the handlers registered here

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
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
		},
	)

	// The rates live in the iface plugin's tracker, so the stream and its
	// one-shot sample forward to the command that plugin serves.
	pluginserver.RegisterPluginStreamingHandler(cmdMonitorInterfaceRate, pluginserver.OneShotSample,
		iface.RateCommand, streamInterfaceRate)
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-iface:monitor-interface-rate",
			Handler:    handleMonitorInterfaceRate,
		},
		pluginserver.RPCRegistration{
			WireMethod:    "ze-iface:show-fleet-source-iface",
			Handler:       handleShowFleetSourceIface,
			PluginCommand: iface.FleetSourceCommand,
		},
	)
}
