// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface
// Related: rpki_config.go -- parseRPKIConfigWithGroups, the parser of the same list

package rpki

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// Each RTR cache server dials out from its configured network-instance
// (default when omitted), so a link-local address must name an interface
// belonging to that same network instance.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to an RPKI cache",
		SchemaPaths: []string{"bgp/rpki/cache-server/address"},
		Kind:        ni.InterfaceUseName,
		Values:      cacheZoneUses,
		InInstance:  cacheZoneInInstanceUses,
	}); err != nil {
		panic("BUG: bgp-rpki: address zone: " + err.Error())
	}
}

// cacheZoneUses answers the interface that the address of each default-instance
// cache server names. The address is the key of the list.
func cacheZoneUses(root map[string]any) []ni.InterfaceUseValue {
	servers := configvalue.Section(configRootBGP+"/rpki", root)["cache-server"]
	entries := configvalue.ListEntries(servers)
	values := make([]ni.InterfaceUseValue, 0, len(entries))
	for _, server := range entries {
		rawNI, _ := server.Fields["network-instance"].(string) // absent or non-string leaf means default instance
		if normalizeNetworkInstance(rawNI) != "" {
			continue
		}
		path := "bgp rpki cache-server " + configtext.QuoteCommandWord(server.Key)
		values = append(values, ni.ServerInterfaceUse(server.Key, path)...)
	}
	return values
}

// cacheZoneInInstanceUses answers the interface that the address of each
// named-instance cache server names.
func cacheZoneInInstanceUses(root map[string]any) []ni.InstanceInterfaceValue {
	servers := configvalue.Section(configRootBGP+"/rpki", root)["cache-server"]
	entries := configvalue.ListEntries(servers)
	var values []ni.InstanceInterfaceValue
	for _, server := range entries {
		rawNI, _ := server.Fields["network-instance"].(string) // absent or non-string leaf means default instance
		inst := normalizeNetworkInstance(rawNI)
		if inst == "" {
			continue
		}
		path := "bgp rpki cache-server " + configtext.QuoteCommandWord(server.Key)
		for _, v := range ni.ServerInterfaceUse(server.Key, path) {
			values = append(values, ni.InstanceInterfaceValue{
				Instance:          inst,
				InterfaceUseValue: v,
			})
		}
	}
	return values
}
