// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface

package ipsec

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// ipsecPath is the config path of the IPsec block, as an operator types it.
const ipsecPath = "vpn ipsec"

// The IKE sockets, the outer packets and the tunnels are those of the default
// instance. The commit refuses an interface of a named instance for any of them,
// and a local address only such an interface holds.
func init() {
	for _, use := range []ni.InterfaceUse{{
		Feature:     "IPsec",
		SchemaPaths: []string{"vpn/ipsec/interface", "vpn/ipsec/site-to-site/peer/vti/bind"},
		Kind:        ni.InterfaceUseName,
		Values:      ipsecInterfaces,
	}, {
		Feature:     "IPsec",
		SchemaPaths: []string{"vpn/ipsec/site-to-site/peer/local-address"},
		Kind:        ni.InterfaceUseLocalAddress,
		Values:      peerLocalAddresses,
	}} {
		if err := ni.RegisterInterfaceUse(use); err != nil {
			panic("BUG: ipsec: interface use: " + err.Error())
		}
	}
}

// ipsecInterfaces answers the interface IPsec runs on, then the XFRM interface
// each peer is bound to.
func ipsecInterfaces(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	if name, _ := ipsecBlock(root)["interface"].(string); name != "" { // the leaf is optional
		values = append(values, ni.InterfaceUseValue{Value: name, Path: ipsecPath + " interface"})
	}
	for _, peer := range siteToSitePeers(root) {
		vti, _ := peer.Fields["vti"].(map[string]any) // a peer with no vti block has no XFRM interface
		name, _ := vti["bind"].(string)               // nor has a vti block without the leaf
		if name == "" {
			continue
		}
		values = append(values, ni.InterfaceUseValue{Value: name, Path: peerPath(peer.Key) + " vti bind"})
	}
	return values
}

// peerLocalAddresses answers the local address of every peer that has one.
func peerLocalAddresses(root map[string]any) []ni.InterfaceUseValue {
	var values []ni.InterfaceUseValue
	for _, peer := range siteToSitePeers(root) {
		address, _ := peer.Fields["local-address"].(string) // without the leaf the interface or the route gives the address
		if _, err := netip.ParseAddr(address); err != nil { // no address: parseSiteToSitePeerWithGroups refuses any text here
			continue
		}
		values = append(values, ni.InterfaceUseValue{Value: address, Path: peerPath(peer.Key) + " local-address"})
	}
	return values
}

// siteToSitePeers answers every site-to-site peer. No leaf disables a peer, so
// each one counts.
func siteToSitePeers(root map[string]any) []configvalue.ListEntry {
	block, _ := ipsecBlock(root)["site-to-site"].(map[string]any) // no site-to-site block has no peer
	return configvalue.ListEntries(block["peer"])
}

// ipsecBlock answers the `vpn ipsec` block. It is nil, and so holds no key, when
// the config has none.
func ipsecBlock(root map[string]any) map[string]any {
	vpn, _ := root["vpn"].(map[string]any)    // no vpn block has no ipsec block
	block, _ := vpn["ipsec"].(map[string]any) // nor has a vpn block without it
	return block
}

// peerPath is the config path of the site-to-site peer called name.
func peerPath(name string) string {
	return ipsecPath + " site-to-site peer " + configtext.QuoteCommandWord(name)
}
