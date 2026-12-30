// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface
// Related: ../config/loader_extract.go -- extractHubClientConfig, the parser of the same list

package plugin

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The connection to a plugin hub is in the default instance, so it cannot reach
// a hub on a link of a named one. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to a plugin hub",
		SchemaPaths: []string{"bus/hub/client/address"},
		Kind:        ni.InterfaceUseName,
		Values:      hubClientZoneUses,
	}); err != nil {
		panic("BUG: plugin hub: address zone: " + err.Error())
	}
}

// hubClientZoneUses answers the interface that the address of each hub client
// names.
func hubClientZoneUses(root map[string]any) []ni.InterfaceUseValue {
	clients := configvalue.ListEntries(configvalue.Section("bus/hub", root)["client"])
	values := make([]ni.InterfaceUseValue, 0, len(clients))
	for _, client := range clients {
		address, _ := client.Fields["address"].(string) // no leaf names no interface
		path := "bus hub client " + configtext.QuoteCommandWord(client.Key) + " address"
		values = append(values, ni.ServerInterfaceUse(address, path)...)
	}
	return values
}
