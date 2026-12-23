// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names a local address
// Related: register_interface_use.go -- the interfaces OSPF names

package ospf

import (
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// RFC 3630 Section 2.4.1: "The Router Address TLV specifies a stable IP address
// of the advertising router that is always reachable if there is any
// connectivity to it". No router of the default instance reaches an address that
// only an interface of a named instance holds, so the commit refuses it.
func init() {
	if err := ni.RegisterInterfaceUse(ni.InterfaceUse{
		Feature:     "the router address OSPF advertises",
		SchemaPaths: []string{"ospf/router-address"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      routerAddressValues,
	}); err != nil {
		panic("BUG: ospf: router address: " + err.Error())
	}
}

// routerAddressValues answers the router address, if the config has one.
func routerAddressValues(root map[string]any) []ni.InterfaceUseValue {
	address, _ := configvalue.Section(Namespace, root)["router-address"].(string) // an unset leaf names no address
	if address == "" {
		return nil
	}
	return []ni.InterfaceUseValue{{Value: address, Path: Namespace + " router-address"}}
}
