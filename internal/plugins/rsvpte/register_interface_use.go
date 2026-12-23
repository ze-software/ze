// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one

package rsvpte

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// init declares the interfaces and the local address RSVP-TE names. It runs in
// the default network instance only, so a config that names an interface of
// another one, or an address only such interfaces hold, is refused.
func init() {
	for _, use := range []ni.InterfaceUse{
		{
			Feature:     "RSVP-TE",
			SchemaPaths: []string{"rsvp-te/interface/name"},
			Kind:        ni.InterfaceUseName,
			Values:      interfaceUseValues,
		},
		{
			Feature:     "RSVP-TE",
			SchemaPaths: []string{"rsvp-te/router-id"},
			Kind:        ni.InterfaceUseLocalAddress,
			Values:      routerIDValues,
		},
	} {
		if err := ni.RegisterInterfaceUse(use); err != nil {
			panic("BUG: rsvp-te: interface use: " + err.Error())
		}
	}
}

// interfaceUseValues answers the entries of the RSVP-TE interface list.
func interfaceUseValues(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, entry := range configvalue.ListEntries(configvalue.Section(Namespace, root)["interface"]) {
		name, err := configvalue.EntryKey(entry.Key, entry.Fields)
		if err != nil {
			continue // no config tree writes such a key record, so the entry names no interface
		}
		values = append(values, ni.InterfaceUseValue{
			Value: name,
			Path:  "rsvp-te interface " + configtext.QuoteCommandWord(entry.Key),
		})
	}
	return values
}

// routerIDValues answers the router ID. It is an address of this router: a
// tunnel signals from it, and it is the source of the packets it sends.
func routerIDValues(root map[string]any) []ni.InterfaceUseValue {
	text, _ := configvalue.Section(Namespace, root)["router-id"].(string) // an unset leaf names no address
	if _, err := netip.ParseAddr(text); err != nil {
		return nil // the check of the leaf judges a text that is no address
	}
	return []ni.InterfaceUseValue{{Value: text, Path: "rsvp-te router-id"}}
}
