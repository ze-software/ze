// Design: docs/exabgp/exabgp-migration.md -- md5-ip, the local address ExaBGP connects from
// Related: migrate.go -- copySimpleFields writes the local address md5-ip replaces here
// Related: migrate_next_hop_self.go -- writeOutNextHopSelf writes local-address into the self routes

package migration

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The ExaBGP neighbor leaf and words applyMD5IP reads.
const (
	md5IPLeaf   = "md5-ip"
	addressAuto = "auto"
)

// applyMD5IP gives the migrated peer the local address ExaBGP runs the session
// on when the neighbor states `md5-ip`.
//
// ExaBGP's md5-ip is a LOCAL address and no part of the TCP MD5 key, which
// every version installs for the peer-address (reactor/listener.py, Listener:
// "MD5 must match the peer side of the TCP, not the local one"). ze sets the
// key for the address of the neighbor too, so nothing about md5-ip is written
// under `connection md5`. ExaBGP 4.2, 5.0 and 6.0 use the two addresses for different things:
//
//   - connect: from md5-ip (reactor/protocol.py, Protocol.connect)
//   - accept: a connection to local-address alone (reactor/listener.py,
//     new_connections in 4.2 and 5.0, _matches in 6.0)
//   - router-id: local-address, when it is IPv4 and no router-id is written
//   - next-hop self: local-address, for a route of its family (ip_self;
//     writeOutRouterIDNextHop has the IPv4 route of an IPv6 neighbor)
//
// The two are one address unless the config writes both, because md5-ip
// defaults to local-address. A ze peer has one local address. When they
// differ, it is the one ExaBGP opens the session from, and local-address is
// written out where ExaBGP put it in a message: in the next hop here, and in
// the router-id by copySimpleFields (exabgpRouterID).
//
// MUST be called after copyContainers, which writes the routes read here.
func applyMD5IP(neighbor, peer *config.Tree, peerName string, result *MigrateResult, ledger *consumptionLedger) error {
	md5Text, ok := neighbor.Get(md5IPLeaf)
	// refuse-by-default: guards migrateSingleNeighbor -- no md5-ip is ExaBGP's local-address, which copySimpleFields wrote
	if !ok {
		return nil
	}
	ledger.markValue(neighbor, md5IPLeaf)
	md5IP, err := netip.ParseAddr(md5Text)
	if err != nil {
		return notAnAddress(md5IPLeaf, md5Text)
	}

	localText, ok := neighbor.Get(localAddressLeaf)
	if !ok {
		localText = addressAuto // ExaBGP 5.0 and 6.0 read an absent local-address as auto; 4.2 refuses it.
	}
	if localText == addressAuto {
		peerLocalEndpoint(peer).Set("ip", addressAuto)
		result.Warnings = append(result.Warnings, md5IPWithoutLocalAddressWarning(peerName, md5Text))
		return nil
	}
	localAddress, err := netip.ParseAddr(localText)
	if err != nil {
		return notAnAddress(localAddressLeaf, localText)
	}
	if md5IP == localAddress {
		return nil
	}

	// A passive neighbor never connects, so nothing uses its md5-ip.
	if passive, _ := neighbor.Get("passive"); passive == configTrue {
		result.Warnings = append(result.Warnings, md5IPOfPassiveNeighborWarning(peerName, md5Text, localText))
		return nil
	}
	if md5IP.Is4() != localAddress.Is4() {
		return md5IPFamilyRefusal(md5Text, localText)
	}

	peerLocalEndpoint(peer).Set("ip", md5Text)
	writeOutNextHopSelf(peer, localAddress)
	result.Warnings = append(result.Warnings, md5IPDiffersWarning(peerName, md5Text, localText))
	return nil
}

// peerLocalEndpoint answers the peer's connection > local container, creating
// what the migration has not written yet.
func peerLocalEndpoint(peer *config.Tree) *config.Tree {
	return peer.GetOrCreateContainer("connection").GetOrCreateContainer("local")
}

// md5IPDiffersWarning says what a peer with one local address changes for a
// neighbor that gave ExaBGP two.
func md5IPDiffersWarning(peerName, md5IP, localAddress string) string {
	var tb textbuf.Buffer
	tb.Str("peer ").Str(peerName).Str(": md5-ip ").Str(md5IP).Str(" and local-address ").Str(localAddress).
		Str(" differ. ExaBGP connects from md5-ip and accepts a connection to local-address, and a Ze peer has one local address: the migrated peer connects from ").
		Str(md5IP).Str(" and no longer accepts a connection to ").Str(localAddress).
		Str(". An API script also reads ").Str(md5IP).
		Str(" as the local address, and its next-hop self is that address. If the remote router is configured with ").
		Str(localAddress).Str(", remove md5-ip and migrate again. In a script, write next-hop ").
		Str(localAddress).Str(" in place of next-hop self")
	return tb.String()
}

// md5IPOfPassiveNeighborWarning says why a passive neighbor's md5-ip is not
// carried.
func md5IPOfPassiveNeighborWarning(peerName, md5IP, localAddress string) string {
	var tb textbuf.Buffer
	tb.Str("peer ").Str(peerName).Str(": md5-ip ").Str(md5IP).
		Str(" is not carried. ExaBGP only connects from that address, and this neighbor is passive, so it never connects. ExaBGP accepts its connection to local-address ").
		Str(localAddress).Str(", and the migrated peer does the same. To migrate without this warning, remove md5-ip from the neighbor, or from the template it inherits")
	return tb.String()
}

// md5IPWithoutLocalAddressWarning says why md5-ip is not carried for a
// neighbor that lets the system choose its address.
func md5IPWithoutLocalAddressWarning(peerName, md5IP string) string {
	var tb textbuf.Buffer
	tb.Str("peer ").Str(peerName).Str(": md5-ip ").Str(md5IP).
		Str(" is not carried. ExaBGP ignores it when local-address is auto or is not set, and lets the system choose the address it connects from. The migrated peer does the same. To connect from ").
		Str(md5IP).Str(", set local-address to ").Str(md5IP).Str(", remove md5-ip and migrate again")
	return tb.String()
}

// md5IPFamilyRefusal refuses a neighbor that connects to an address of one
// family from an address of the other. ExaBGP loads it, and every connection
// it opens fails when it binds. The operator says which address to keep.
func md5IPFamilyRefusal(md5IP, localAddress string) error {
	var what, why, fix textbuf.Buffer
	what.Str("md5-ip ").Str(md5IP).Str(" and local-address ").Str(localAddress).
		Str(" are not of the same address family, so this neighbor cannot be migrated")
	why.Str("ExaBGP connects from md5-ip, and an address of the other family cannot reach the neighbor, so ExaBGP never opens this session, and it can only accept one on ").
		Str(localAddress)
	fix.Str("remove md5-ip to connect from ").Str(localAddress).
		Str(", or set md5-ip to an address of the same family as the neighbor, and run `ze exabgp migrate` again")
	return opererr.New(
		what.String(),
		why.String(),
		fix.String(),
	)
}

// notAnAddress refuses a value of leaf that ExaBGP refuses too.
func notAnAddress(leaf, value string) error {
	var what, fix textbuf.Buffer
	what.Str(leaf).Byte(' ').Str(value).Str(" is not an IP address, so this neighbor cannot be migrated")
	fix.Str("set ").Str(leaf).Str(" to one IPv4 or IPv6 address and run `ze exabgp migrate` again")
	return opererr.New(
		what.String(),
		"ExaBGP connects from md5-ip and accepts on local-address, so it refuses a word that is no address",
		fix.String(),
	)
}
