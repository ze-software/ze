// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one

package ldp

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// init declares the interfaces and the local address LDP names. It runs in the
// default network instance only, so a config that names an interface of another
// one, or an address only such interfaces hold, is refused.
func init() {
	for _, use := range []ni.InterfaceUse{
		{
			Feature:     "LDP",
			SchemaPaths: []string{"ldp/interfaces"},
			Kind:        ni.InterfaceUseName,
			Values:      interfaceUseValues,
		},
		{
			Feature:     "LDP",
			SchemaPaths: []string{"ldp/transport-address"},
			Kind:        ni.InterfaceUseLocalAddress,
			Values:      transportAddressValues,
		},
	} {
		if err := ni.RegisterInterfaceUse(use); err != nil {
			panic("BUG: ldp: interface use: " + err.Error())
		}
	}
}

// interfaceUseValues answers the interfaces LDP discovery runs on.
func interfaceUseValues(root map[string]any) []ni.InterfaceUseValue {
	names := configvalue.LeafList(configvalue.Section(Namespace, root)["interfaces"])
	values := make([]ni.InterfaceUseValue, 0, len(names))
	for _, name := range names {
		values = append(values, ni.InterfaceUseValue{Value: name, Path: "ldp interfaces"})
	}
	return values
}

// transportAddressValues answers the address LDP binds its TCP connections to.
// The LSR ID is not one: it is a number in the messages.
func transportAddressValues(root map[string]any) []ni.InterfaceUseValue {
	text, _ := configvalue.Section(Namespace, root)["transport-address"].(string) // an unset leaf names no address
	if _, err := netip.ParseAddr(text); err != nil {
		return nil // the check of the leaf judges a text that is no address
	}
	return []ni.InterfaceUseValue{{Value: text, Path: "ldp transport-address"}}
}
