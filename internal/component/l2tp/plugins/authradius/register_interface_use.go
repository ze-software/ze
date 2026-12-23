// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: config.go -- parseConfigFromTree, the parser of the same block

package l2tpauthradius

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// The RADIUS socket is in the default instance, so it cannot bind an address
// that only an interface of a named one holds. The commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "RADIUS for L2TP sessions",
		SchemaPaths: []string{"l2tp/auth/radius/source-address"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      sourceAddressUses,
	}); err != nil {
		panic("BUG: l2tp-auth-radius: interface use: " + err.Error())
	}
}

// sourceAddressUses answers the source address of the RADIUS client. The word
// auto is no address, so it is left out with every other text that is none.
func sourceAddressUses(root map[string]any) []ni.InterfaceUseValue {
	block := configvalue.Section("l2tp/auth/radius", root)
	address, _ := block["source-address"].(string) // no leaf names no address
	// Text that is no address names no interface, and the leaf's own type judges it.
	if _, err := netip.ParseAddr(address); err != nil {
		return nil
	}
	return []ni.InterfaceUseValue{{Value: address, Path: "l2tp auth radius source-address"}}
}
