// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface

package ntp

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// Each NTP server sends its queries from its configured network-instance
// (default when omitted), so a link-local address must name an interface
// belonging to that same network instance.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to an NTP server",
		SchemaPaths: []string{"environment/ntp/server/address"},
		Kind:        ni.InterfaceUseName,
		Values:      serverZoneUses,
		InInstance:  serverZoneInInstanceUses,
	}); err != nil {
		panic("BUG: ntp: interface use: " + err.Error())
	}
}

// serverZoneUses answers the interfaces that default-instance server addresses
// of an enabled client name. A disabled client queries no server.
func serverZoneUses(root map[string]any) []ni.InterfaceUseValue {
	client := configvalue.Section("environment/ntp", root)
	// The default of the leaf is false, and the commit that enables the client judges its servers.
	if enabled, _ := configvalue.Bool(client[fieldEnabled]); !enabled {
		return nil
	}
	var values []ni.InterfaceUseValue
	for _, server := range configvalue.ListEntries(client["server"]) {
		rawNI, _ := server.Fields["network-instance"].(string) // absent or non-string leaf means default instance
		if normalizeNetworkInstance(rawNI) != ni.DefaultName {
			continue
		}
		address, _ := server.Fields["address"].(string) // no leaf names no interface
		path := "environment ntp server " + configtext.QuoteCommandWord(server.Key) + " address"
		values = append(values, ni.ServerInterfaceUse(address, path)...)
	}
	return values
}

// serverZoneInInstanceUses answers the interfaces that named-instance server
// addresses of an enabled client name.
func serverZoneInInstanceUses(root map[string]any) []ni.InstanceInterfaceValue {
	client := configvalue.Section("environment/ntp", root)
	if enabled, _ := configvalue.Bool(client[fieldEnabled]); !enabled {
		return nil
	}
	var values []ni.InstanceInterfaceValue
	for _, server := range configvalue.ListEntries(client["server"]) {
		rawNI, _ := server.Fields["network-instance"].(string) // absent or non-string leaf means default instance
		inst := normalizeNetworkInstance(rawNI)
		if inst == ni.DefaultName {
			continue
		}
		address, _ := server.Fields["address"].(string) // no leaf names no interface
		path := "environment ntp server " + configtext.QuoteCommandWord(server.Key) + " address"
		for _, v := range ni.ServerInterfaceUse(address, path) {
			values = append(values, ni.InstanceInterfaceValue{
				Instance:          inst,
				InterfaceUseValue: v,
			})
		}
	}
	return values
}
