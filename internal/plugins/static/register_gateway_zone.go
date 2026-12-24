// Design: docs/architecture/cli/command-namespacing.md -- a gateway address that names an interface of another instance
// Related: register_interface_use.go -- the interface leaves of the same routes
// Related: config.go -- parseNextHop, which accepts an address with a zone

package static

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/routingtable"
)

// A link-local gateway names its interface after a '%', as eth0 in
// fe80::1%eth0. A gateway on an interface outside the network instance of the route
// is refused.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature: "a link-local next hop of a static route",
		SchemaPaths: []string{
			staticTables + "/route/next/hop/address",
			namedTables + "/route/next/hop/address",
			instanceBlock + "/route/next/hop/address",
		},
		Kind:         ni.InterfaceUseName,
		Values:       gatewayZoneValues,
		InInstance:   func(root map[string]any) []ni.InstanceInterfaceValue { return inEachInstance(root, routeGatewayZones) },
		SendsPackets: true,
	}); err != nil {
		panic("BUG: static: gateway zone: " + err.Error())
	}
}

// gatewayZoneValues answers the interface that each gateway of the main table
// and of each named routing table names.
func gatewayZoneValues(root map[string]any) []ni.InterfaceUseValue {
	tables := configvalue.ListEntries(configvalue.Section(pluginName, root)[routingtable.TableListKey])
	named := configvalue.ListEntries(configvalue.Section(routingtable.ConfigRoot, root)[routingtable.TableListKey])
	values := make([]ni.InterfaceUseValue, 0, len(tables)+len(named))
	for _, table := range tables {
		values = append(values, routeGatewayZones(table.Fields,
			"static table "+configtext.QuoteCommandWord(table.Key))...)
	}
	for _, table := range named {
		values = append(values, routeGatewayZones(configvalue.Section(pluginName, table.Fields),
			"routing table "+configtext.QuoteCommandWord(table.Key)+" static")...)
	}
	return values
}

// routeGatewayZones answers the interface each gateway of the route list in
// block names. path is the config path of block.
func routeGatewayZones(block map[string]any, path string) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, route := range configvalue.ListEntries(block["route"]) {
		next := configvalue.Section("next", route.Fields)
		for _, hop := range configvalue.ListEntries(next["hop"]) {
			values = append(values, ni.ServerInterfaceUse(hop.Key,
				path+" route "+configtext.QuoteCommandWord(route.Key)+
					" next hop "+configtext.QuoteCommandWord(hop.Key))...)
		}
	}
	return values
}
