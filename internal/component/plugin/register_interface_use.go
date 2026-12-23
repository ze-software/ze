// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: ../config/loader_extract.go -- extractHubClientConfig, the parser of the same list

package plugin

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The connection to a plugin hub is in the default instance, so it cannot bind
// an address that only an interface of a named one holds. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "the connection to a plugin hub",
		SchemaPaths: []string{"bus/hub/client/source-address"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      hubClientSourceUses,
	}); err != nil {
		panic("BUG: plugin hub: interface use: " + err.Error())
	}
}

// hubClientSourceUses answers the source address of each hub client. The word
// auto is no address, so it is left out with every other text that is none.
func hubClientSourceUses(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, client := range configvalue.ListEntries(configvalue.Section("bus/hub", root)["client"]) {
		address, _ := client.Fields["source-address"].(string) // no leaf names no address
		if _, err := netip.ParseAddr(address); err != nil {
			continue
		}
		values = append(values, ni.InterfaceUseValue{
			Value: address,
			Path:  "bus hub client " + configtext.QuoteCommandWord(client.Key) + " source-address",
		})
	}
	return values
}
