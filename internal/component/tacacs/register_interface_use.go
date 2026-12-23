// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: config.go -- ExtractConfig, the parser of the same block

package tacacs

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The TACACS+ connection is in the default instance, so it cannot bind an
// address that only an interface of a named one holds. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "TACACS+",
		SchemaPaths: []string{"system/authentication/tacacs/source-address"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      sourceAddressUses,
	}); err != nil {
		panic("BUG: tacacs: interface use: " + err.Error())
	}
}

// sourceAddressUses answers the source address of the TACACS+ client. The word
// auto is no address, so it is left out with every other text that is none.
func sourceAddressUses(root map[string]any) []ni.InterfaceUseValue {
	block := configvalue.Section("system/authentication/tacacs", root)
	address, _ := block["source-address"].(string) // no leaf names no address
	// Text that is no address names no interface, and the leaf's own type judges it.
	if _, err := netip.ParseAddr(address); err != nil {
		return nil
	}
	return []ni.InterfaceUseValue{{Value: address, Path: "system authentication tacacs source-address"}}
}
