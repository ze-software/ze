// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: ra_dns_source.go -- raParseRDNSSSources, the parser of the same block
// Related: instance_pairs.go -- the settings that need two interfaces in one instance

package iface

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dnssource"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// unitListKinds are the interface lists whose entries hold units. The loopback
// container and the ports of a cross-connect hold units too, and are read
// beside them.
var unitListKinds = []string{
	zeTypeEthernet, TypeDummy, TypeVeth, TypeBridge, TypeBond, zeTypeTunnel, zeTypeWireguard, zeTypeXFRM,
}

// The containers of a unit that start a DHCP client, as schema paths.
const (
	unitDHCPv4 = "ipv4/dhcp"
	unitDHCPv6 = "ipv6/dhcpv6"
)

// The commit refuses each of these settings on an interface of a named
// instance, because what works for it is in the default instance:
//   - Ze gives the DNS servers it learns on such an interface to no other
//     instance, so a router advertisement cannot carry them;
//   - the outer packets of a tunnel and of IPsec leave from the default
//     instance, whatever instance the tunnel interface itself is in;
//   - the sockets and the routes of the DHCP client of a unit are there. The
//     DHCPv6 client of a pppoe-client is no use: its session is in the
//     instance, and the units that take its prefix are judged against it
//     (verifyInstancePairs).
func init() {
	for _, use := range []ni.InterfaceUse{
		{
			Feature:     "the DNS server list of a router advertisement",
			SchemaPaths: unitSchemaPaths("ipv6/router-advertisement/rdnss/dns-source/received-interface"),
			Kind:        ni.InterfaceUseName,
			Values:      raReceivedInterfaceUses,
		},
		{
			Feature:     "a DHCP client",
			SchemaPaths: unitSchemaPaths(unitDHCPv4+"/enabled", unitDHCPv6+"/enabled"),
			Kind:        ni.InterfaceUseName,
			Values:      dhcpClientUses,
		},
		{
			Feature:     "the underlay interface of a tunnel",
			SchemaPaths: tunnelLocalSchemaPaths("interface"),
			Kind:        ni.InterfaceUseName,
			Values:      func(root map[string]any) []ni.InterfaceUseValue { return tunnelLocalUses(root, "interface") },
		},
		{
			Feature:     "the local address of a tunnel",
			SchemaPaths: tunnelLocalSchemaPaths("ip"),
			Kind:        ni.InterfaceUseLocalAddress,
			Values:      func(root map[string]any) []ni.InterfaceUseValue { return tunnelLocalUses(root, "ip") },
		},
		{
			Feature:     "the parent device of an XFRM interface",
			SchemaPaths: []string{configRootInterface + "/" + zeTypeXFRM + "/dev"},
			Kind:        ni.InterfaceUseName,
			Values:      xfrmParentUses,
		},
	} {
		if err := ni.RegisterInterfaceUse(use); err != nil {
			panic("BUG: iface: interface use: " + err.Error())
		}
	}
}

// unitSchemaPaths answers the schema path of each leaf, for every node of the
// schema that holds units. A leaf is given as its path from the unit.
func unitSchemaPaths(leaves ...string) []string {
	holders := []string{zeTypeLoopback, zeTypeCrossConnect + "/port"}
	paths := make([]string, 0, len(leaves)*(len(holders)+len(unitListKinds)))
	for _, holder := range append(holders, unitListKinds...) {
		for _, leaf := range leaves {
			paths = append(paths, configRootInterface+"/"+holder+"/unit/"+leaf)
		}
	}
	return paths
}

// usedUnit is one unit of a config in Tree.ToPluginMap form.
type usedUnit struct {
	// path is the config path of the unit, as an operator types it.
	path string
	// device is the name of the unit as an interface: that of its holder, or
	// <holder>.<vlan-id>.
	device string
	fields map[string]any
}

// usedUnits answers every unit of root. A disabled one is among them, or the
// config would be refused on the day it is enabled.
func usedUnits(root map[string]any) []usedUnit {
	section := configvalue.Section(configRootInterface, root)
	units := unitsOf(configvalue.Section(zeTypeLoopback, section), "interface loopback", loopbackConfigName)
	for _, kind := range unitListKinds {
		for _, entry := range configvalue.ListEntries(section[kind]) {
			path := "interface " + kind + " " + configtext.QuoteCommandWord(entry.Key)
			units = append(units, unitsOf(entry.Fields, path, entry.Key)...)
		}
	}
	for _, pair := range configvalue.ListEntries(section[zeTypeCrossConnect]) {
		for _, port := range configvalue.ListEntries(pair.Fields["port"]) {
			path := "interface cross-connect " + configtext.QuoteCommandWord(pair.Key) +
				" port " + configtext.QuoteCommandWord(port.Key)
			units = append(units, unitsOf(port.Fields, path, port.Key)...)
		}
	}
	return units
}

// unitsOf answers the units of holder, the interface called name. path is the
// config path of holder.
func unitsOf(holder map[string]any, path, name string) []usedUnit {
	entries := configvalue.ListEntries(holder["unit"])
	units := make([]usedUnit, 0, len(entries))
	for _, unit := range entries {
		device := name
		if vlanID, _ := unit.Fields["vlan-id"].(string); vlanID != "" { // a unit with no vlan-id is the device of its holder
			device = name + "." + vlanID
		}
		units = append(units, usedUnit{
			path:   path + " unit " + configtext.QuoteCommandWord(unit.Key),
			device: device,
			fields: unit.Fields,
		})
	}
	return units
}

// raReceivedInterfaceUses answers the interfaces whose learned DNS servers a
// unit advertises.
func raReceivedInterfaceUses(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, unit := range usedUnits(root) {
		source := configvalue.Section("ipv6/router-advertisement/rdnss/"+dnssource.ContainerKey, unit.fields)
		for _, name := range configvalue.LeafList(source["received-interface"]) {
			if name == "" {
				continue
			}
			values = append(values, ni.InterfaceUseValue{
				Value: name,
				Path:  unit.path + raRDNSSSourceSuffix + " received-interface",
			})
		}
	}
	return values
}

// dhcpClientUses answers the interface of each unit that runs a DHCP client.
// The setting is a flag, so the unit it is in names the interface.
func dhcpClientUses(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, unit := range usedUnits(root) {
		for _, client := range []struct{ container, path string }{
			{unitDHCPv4, " ipv4 dhcp enabled"},
			{unitDHCPv6, " ipv6 dhcpv6 enabled"},
		} {
			enabled, _ := configvalue.Bool(configvalue.Section(client.container, unit.fields)["enabled"]) // an unset leaf starts no client
			if enabled {
				values = append(values, ni.InterfaceUseValue{Value: unit.device, Path: unit.path + client.path})
			}
		}
	}
	return values
}

// tunnelEncapsulations answers the names of the encapsulation containers.
func tunnelEncapsulations() []string {
	return slices.Sorted(maps.Values(tunnelKindNames))
}

// tunnelLocalSchemaPaths answers the schema path of leaf in the `local` block of
// each encapsulation.
func tunnelLocalSchemaPaths(leaf string) []string {
	encapsulations := tunnelEncapsulations()
	paths := make([]string, 0, len(encapsulations))
	for _, encapsulation := range encapsulations {
		paths = append(paths, configRootInterface+"/"+zeTypeTunnel+"/encapsulation/"+encapsulation+"/local/"+leaf)
	}
	return paths
}

// tunnelLocalUses answers the value of leaf in the `local` block of each tunnel.
func tunnelLocalUses(root map[string]any, leaf string) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, tunnel := range configvalue.ListEntries(configvalue.Section(configRootInterface, root)[zeTypeTunnel]) {
		for _, encapsulation := range tunnelEncapsulations() {
			local := configvalue.Section("encapsulation/"+encapsulation+"/local", tunnel.Fields)
			text, _ := local[leaf].(string) // an unset leaf names nothing
			if text == "" {
				continue
			}
			values = append(values, ni.InterfaceUseValue{
				Value: text,
				Path: "interface tunnel " + configtext.QuoteCommandWord(tunnel.Key) +
					" encapsulation " + encapsulation + " local " + leaf,
			})
		}
	}
	return values
}

// xfrmParentUses answers the device each XFRM interface is bound to.
func xfrmParentUses(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, entry := range configvalue.ListEntries(configvalue.Section(configRootInterface, root)[zeTypeXFRM]) {
		device, _ := entry.Fields["dev"].(string) // an unset leaf binds to no device
		if device == "" {
			continue
		}
		values = append(values, ni.InterfaceUseValue{
			Value: device,
			Path:  "interface xfrm " + configtext.QuoteCommandWord(entry.Key) + " dev",
		})
	}
	return values
}
