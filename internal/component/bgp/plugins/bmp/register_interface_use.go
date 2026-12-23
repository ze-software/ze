// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one

package bmp

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// init declares the local address of each connection to a collector. BMP runs in
// the default network instance only, so an address that only interfaces of
// another instance hold is refused. The listen addresses of the receiver are
// not declared: the network-instance plugin reads them from the schema.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "BMP",
		SchemaPaths: []string{"bgp/bmp/sender/collector/source-address"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      sourceAddressValues,
	}); err != nil {
		panic("BUG: bgp-bmp: interface use: " + err.Error())
	}
}

// sourceAddressValues answers the source address of each collector.
func sourceAddressValues(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	collectors := configvalue.Section(configRootBGP+"/bmp/sender", root)["collector"]
	for _, collector := range configvalue.ListEntries(collectors) {
		text, _ := collector.Fields["source-address"].(string) // an unset leaf names no address
		if _, err := netip.ParseAddr(text); err != nil {
			continue // the check of the leaf judges a text that is no address
		}
		values = append(values, ni.InterfaceUseValue{
			Value: text,
			Path:  "bgp bmp sender collector " + configtext.QuoteCommandWord(collector.Key) + " source-address",
		})
	}
	return values
}
