// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: config.go -- parseRoute, which reads the same routes

package static

import (
	"strings"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/routingtable"
)

// The places of the config that hold the routes of the default network instance.
// instanceBlock (instance.go) is the one of a named instance.
const (
	staticTables = pluginName + "/" + routingtable.TableListKey
	namedTables  = routingtable.TableConfigPath + "/" + pluginName
)

// init declares the interfaces a static route names. A route leaves by an interface
// of its own network instance, so one that names an interface of another is refused.
// Values answers the routes of the default instance, and InInstance those of each
// named one. A route of the default instance that leaves by the kernel device of an
// instance is refused too, because it leads into that instance. Behind a policy
// route on a member it can also make an IPv6 packet circle in the router until its
// hop limit ends.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature: "a static route",
		SchemaPaths: []string{
			staticTables + "/route/next/hop/interface",
			staticTables + "/route/next/interface/name",
			namedTables + "/route/next/hop/interface",
			namedTables + "/route/next/interface/name",
			namedTables + "/route/local/interface",
			instanceBlock + "/route/next/hop/interface",
			instanceBlock + "/route/next/interface/name",
		},
		Kind:   ni.InterfaceUseName,
		Values: interfaceUseValues,
		InInstance: func(root map[string]any) []ni.InstanceInterfaceValue {
			return inEachInstance(root, routeInterfaceValues)
		},
		SendsPackets: true,
	}); err != nil {
		panic("BUG: static: interface use: " + err.Error())
	}
}

// interfaceUseValues answers the interfaces of the routes of the main table and
// of each named routing table.
func interfaceUseValues(root map[string]any) []ni.InterfaceUseValue {
	tables := configvalue.ListEntries(configvalue.Section(pluginName, root)[routingtable.TableListKey])
	named := configvalue.ListEntries(configvalue.Section(routingtable.ConfigRoot, root)[routingtable.TableListKey])
	values := make([]ni.InterfaceUseValue, 0, len(tables)+len(named))
	for _, table := range tables {
		values = append(values, routeInterfaceValues(table.Fields,
			"static table "+configtext.QuoteCommandWord(table.Key))...)
	}
	for _, table := range named {
		values = append(values, routeInterfaceValues(configvalue.Section(pluginName, table.Fields),
			"routing table "+configtext.QuoteCommandWord(table.Key)+" static")...)
	}
	return values
}

// inEachInstance answers what read finds in the static block of each network instance.
func inEachInstance(root map[string]any, read func(block map[string]any, path string) []ni.InterfaceUseValue) []ni.InstanceInterfaceValue {
	var values []ni.InstanceInterfaceValue
	for _, block := range instanceStaticBlocks(root) {
		for _, value := range read(block.fields, block.path) {
			values = append(values, ni.InstanceInterfaceValue{Instance: block.instance, InterfaceUseValue: value})
		}
	}
	return values
}

// routeInterfaceValues answers the interfaces of the route list in block, whose
// config path is path.
func routeInterfaceValues(block map[string]any, path string) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	add := func(name, path string) {
		if name != "" {
			values = append(values, ni.InterfaceUseValue{Value: name, Path: path})
		}
	}
	for _, route := range configvalue.ListEntries(block["route"]) {
		routePath := path + " route " + configtext.QuoteCommandWord(route.Key)
		next := configvalue.Section("next", route.Fields)
		for _, hop := range configvalue.ListEntries(next["hop"]) {
			name, _ := hop.Fields["interface"].(string) // a hop with no interface names none
			add(name, routePath+" next hop "+configtext.QuoteCommandWord(hop.Key)+" interface")
		}
		for _, entry := range configvalue.ListEntries(next["interface"]) {
			name, err := configvalue.EntryKey(entry.Key, entry.Fields)
			if err != nil {
				continue // no config tree writes such a key record, so the entry names no interface
			}
			add(name, routePath+" next interface "+configtext.QuoteCommandWord(entry.Key))
		}
		name, _ := configvalue.Section("local", route.Fields)["interface"].(string) // a route of another action names none here
		add(strings.TrimSpace(name), routePath+" local interface")
	}
	return values
}
