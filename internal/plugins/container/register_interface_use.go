// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: network/port.go -- parsePorts, the parser of the same list

package container

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// A container is reached through the default instance, so nobody reaches a port
// that is published on an address only an interface of a named one holds. The
// commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "the published port of a container",
		SchemaPaths: []string{"container/instance/port/public-address"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      publicAddressUses,
	}); err != nil {
		panic("BUG: container: interface use: " + err.Error())
	}
}

// publicAddressUses answers each public address of each published port. A
// disabled container counts, because parsePorts judges its ports too. Text that
// is no address is left out: parsePorts refuses it.
func publicAddressUses(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, instance := range configvalue.ListEntries(configvalue.Section(configRoot, root)[listInstance]) {
		for _, port := range configvalue.ListEntries(instance.Fields["port"]) {
			path := "container instance " + configtext.QuoteCommandWord(instance.Key) +
				" port " + configtext.QuoteCommandWord(port.Key) + " public-address"
			for _, address := range configvalue.LeafList(port.Fields["public-address"]) {
				if _, err := netip.ParseAddr(address); err != nil {
					continue
				}
				values = append(values, ni.InterfaceUseValue{Value: address, Path: path})
			}
		}
	}
	return values
}
