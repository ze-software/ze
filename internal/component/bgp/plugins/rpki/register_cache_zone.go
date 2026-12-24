// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface
// Related: rpki_config.go -- parseRPKIConfigWithGroups, the parser of the same list

package rpki

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The connection to an RPKI cache is in the default instance, so it cannot
// reach a cache on a link of a named one. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to an RPKI cache",
		SchemaPaths: []string{"bgp/rpki/cache-server/address"},
		Kind:        ni.InterfaceUseName,
		Values:      cacheZoneUses,
	}); err != nil {
		panic("BUG: bgp-rpki: address zone: " + err.Error())
	}
}

// cacheZoneUses answers the interface that the address of each cache server
// names. The address is the key of the list.
func cacheZoneUses(root map[string]any) []ni.InterfaceUseValue {
	servers := configvalue.Section(configRootBGP+"/rpki", root)["cache-server"]
	entries := configvalue.ListEntries(servers)
	values := make([]ni.InterfaceUseValue, 0, len(entries))
	for _, server := range entries {
		path := "bgp rpki cache-server " + configtext.QuoteCommandWord(server.Key)
		values = append(values, ni.ServerInterfaceUse(server.Key, path)...)
	}
	return values
}
