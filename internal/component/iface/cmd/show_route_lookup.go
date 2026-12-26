// Design: docs/architecture/diagnostics/active-probes.md -- route lookup via netlink.
// Owned by the iface component: resolves the kernel FIB next-hop through the
// iface backend (iface.RouteLookup). See ai/rules/plugins.md.
// Related: route_instance.go -- the network instance the lookup answers for

package cmd

import (
	"net/netip"
	"strconv"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const cmdShowRouteLookup = "show route lookup"

func init() {
	command.RegisterShape([]string{cmdShowRouteLookup}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowRouteLookup},
		command.ColumnOrder{"destination", limitKeyPrefix, fieldNextHop, fieldInterface, fieldProtocol, "metric", "table"},
	)
	command.RegisterAddressFields([]string{cmdShowRouteLookup}, "destination", fieldNextHop)
	command.RegisterInstanceCommand(cmdShowRouteLookup)

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-iface:show-route-lookup",
			Handler:    handleRouteLookup,
		},
	)
}

// handleRouteLookup answers the route to one address. `show network instance
// <name> route lookup` looks it up in the table of that instance.
func handleRouteLookup(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	if len(args) == 0 {
		return &plugin.Response{Status: plugin.StatusError, Error: "usage: show route lookup <destination-ip>"}, nil
	}
	dest, err := netip.ParseAddr(args[0])
	if err != nil {
		msg := "invalid destination " + strconv.Quote(args[0]) + ": " + err.Error()
		return &plugin.Response{Status: plugin.StatusError, Error: msg}, nil //nolint:nilerr // operational error in Response
	}
	instance, instanceErr := routeInstance(ctx)
	if instanceErr != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: instanceErr.Error()}, nil //nolint:nilerr // operational error in Response
	}

	route, lookupErr := iface.RouteLookup(instance, dest)
	if lookupErr != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: lookupErr.Error()}, nil //nolint:nilerr // operational error in Response
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(route)}, nil
}
