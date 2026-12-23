// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance whose server address names an interface

package ntp

import (
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The NTP client sends its queries in the default instance, so it cannot reach
// a server on a link of a named instance. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "a link-local connection to an NTP server",
		SchemaPaths: []string{"environment/ntp/server/address"},
		Kind:        ni.InterfaceUseName,
		Values:      serverZoneUses,
	}); err != nil {
		panic("BUG: ntp: interface use: " + err.Error())
	}
}

// serverZoneUses answers the interfaces that the server addresses of an enabled
// client name. A disabled one queries no server.
func serverZoneUses(root map[string]any) []ni.InterfaceUseValue {
	client := configvalue.Section("environment/ntp", root)
	// The default of the leaf is false, and the commit that enables the client judges its servers.
	if enabled, _ := configvalue.Bool(client[fieldEnabled]); !enabled {
		return nil
	}
	var values []ni.InterfaceUseValue
	for _, server := range configvalue.ListEntries(client["server"]) {
		address, _ := server.Fields["address"].(string) // no leaf names no interface
		path := "environment ntp server " + configtext.QuoteCommandWord(server.Key) + " address"
		values = append(values, ni.ServerInterfaceUse(address, path)...)
	}
	return values
}
