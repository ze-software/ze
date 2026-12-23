// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one

package rpki

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// init declares the local address of each connection to a cache server. RPKI
// runs in the default network instance only, so an address that only interfaces
// of another instance hold is refused.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "RPKI",
		SchemaPaths: []string{"bgp/rpki/cache-server/source-address"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      sourceAddressValues,
	}); err != nil {
		panic("BUG: bgp-rpki: interface use: " + err.Error())
	}
}

// sourceAddressValues answers the source address of each cache server.
func sourceAddressValues(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	servers := configvalue.Section(configRootBGP+"/rpki", root)["cache-server"]
	for _, server := range configvalue.ListEntries(servers) {
		text, _ := server.Fields["source-address"].(string) // an unset leaf names no address
		if _, err := netip.ParseAddr(text); err != nil {
			continue // the check of the leaf judges a text that is no address
		}
		values = append(values, ni.InterfaceUseValue{
			Value: text,
			Path:  "bgp rpki cache-server " + configtext.QuoteCommandWord(server.Key) + " source-address",
		})
	}
	return values
}
