// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface or a local address
// Related: config.go -- parseConfig, the parser of the same block

package dhcpserver

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dnssource"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The sockets of the DHCP server and the DNS servers Ze learns for it are in
// the default instance. So it cannot serve an interface of a named one, name
// itself by an address only such an interface holds, or take DNS servers that
// were learned there. The commit refuses each.
func init() {
	for _, use := range []ni.InterfaceUse{{
		Feature: "the DHCP server",
		SchemaPaths: []string{
			"service/dhcp-server/listen-interface",
			"service/dhcp-server/shared-network/subnet/dns-source/received-interface",
		},
		Kind: ni.InterfaceUseName,
		Values: func(root map[string]any) []ni.InterfaceUseValue {
			return append(listenInterfaceUses(root), receivedInterfaceUses(root)...)
		},
	}, {
		Feature:     "the DHCP server",
		SchemaPaths: []string{"service/dhcp-server/shared-network/subnet/server-identifier"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      serverIdentifierUses,
	}} {
		if err := ni.RegisterInterfaceUse(use); err != nil {
			panic("BUG: dhcp-server: interface use: " + err.Error())
		}
	}
}

// enabledServer answers the dhcp-server block of root, and nil when there is
// none or it is disabled. A disabled server answers no client, and verifyConfig
// does not judge its interfaces. The commit that enables it judges them.
func enabledServer(root map[string]any) map[string]any {
	server := configvalue.Section("service/dhcp-server", root)
	// The default of the leaf is false, and a server that does not run uses no interface.
	if enabled, _ := configvalue.Bool(server["enabled"]); !enabled {
		return nil
	}
	return server
}

func listenInterfaceUses(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, name := range configvalue.LeafList(enabledServer(root)["listen-interface"]) {
		if name == "" {
			continue
		}
		values = append(values, ni.InterfaceUseValue{Value: name, Path: "service dhcp-server listen-interface"})
	}
	return values
}

// receivedInterfaceUses answers the interfaces whose learned DNS servers a
// subnet hands out.
func receivedInterfaceUses(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, subnet := range subnetsInUse(root) {
		source, _ := subnet.fields[dnssource.ContainerKey].(map[string]any) // no dns-source block names no interface
		for _, name := range configvalue.LeafList(source["received-interface"]) {
			if name == "" {
				continue
			}
			values = append(values, ni.InterfaceUseValue{Value: name, Path: subnet.path + " dns-source received-interface"})
		}
	}
	return values
}

// serverIdentifierUses answers the server identifier of each subnet. Text that
// is no address is left out: parseServerIdentifier refuses it.
func serverIdentifierUses(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, subnet := range subnetsInUse(root) {
		address, _ := subnet.fields["server-identifier"].(string) // no leaf names no address
		if _, err := netip.ParseAddr(address); err != nil {
			continue
		}
		values = append(values, ni.InterfaceUseValue{Value: address, Path: subnet.path + " server-identifier"})
	}
	return values
}

// configuredSubnet is one subnet of a shared network, as configured.
type configuredSubnet struct {
	// path is the config path of the subnet, as an operator types it.
	path string
	// fields holds the leaves of the subnet. It is the delivered map, so nobody
	// writes to it.
	fields map[string]any
}

// subnetsInUse answers the subnets of an enabled server, sorted by shared
// network and prefix.
func subnetsInUse(root map[string]any) []configuredSubnet {
	var subnets []configuredSubnet
	for _, network := range configvalue.ListEntries(enabledServer(root)["shared-network"]) {
		for _, subnet := range configvalue.ListEntries(network.Fields["subnet"]) {
			subnets = append(subnets, configuredSubnet{
				path: "service dhcp-server shared-network " + configtext.QuoteCommandWord(network.Key) +
					" subnet " + configtext.QuoteCommandWord(subnet.Key),
				fields: subnet.Fields,
			})
		}
	}
	return subnets
}
