// Design: docs/exabgp/exabgp-migration.md -- next-hop self, where ExaBGP's self is not the session address
// Overview: migrate.go -- migrateSingleNeighbor writes the router-id next hop of an IPv6 neighbor
// Related: migrate_md5_ip.go -- applyMD5IP writes out the local-address md5-ip replaces
// Related: migrate_routes.go -- the update entries whose next-hop self is written out here

package migration

import (
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
)

// nextHopSelf is the next-hop word ExaBGP and ze share. ze resolves it to the
// address the session runs on. ExaBGP answers local-address for a route of its
// family, and the router-id for an IPv4 route on an IPv6 session (4.2 and 5.0
// Neighbor.ip_self, 6.0 Session.ip_self). Where the two differ, the migration
// writes ExaBGP's address in place of the word.
const nextHopSelf = "self"

// writeOutRouterIDNextHop writes the router-id as the next hop of every IPv4
// route with `next-hop self` on the IPv6 neighbor addr, as ExaBGP sends it. ze
// would resolve self to the IPv6 address of the session, which an IPv4 route
// carries only with the Extended Next Hop capability, and not send the route.
//
// The address of the neighbor decides, because ExaBGP refuses a local-address
// of the other family and 6.0 reads the neighbor's when local-address is auto.
// A neighbor with no router-id keeps the word: ExaBGP refuses an IPv6 one, and
// ze refuses the migrated peer.
//
// MUST be called after copyContainers, which writes the routes read here.
func writeOutRouterIDNextHop(neighbor *config.Tree, addr string, peer *config.Tree) {
	peerAddress, _, _ := strings.Cut(addr, "/") // ExaBGP takes a range of neighbors as a prefix.
	remote, err := netip.ParseAddr(peerAddress)
	if err != nil {
		return // ze refuses the peer for a remote ip that is no address.
	}
	if remote.Is4() {
		return
	}
	text, ok := exabgpRouterID(neighbor)
	if !ok {
		return
	}
	routerID, err := netip.ParseAddr(text)
	if err != nil {
		return // ze refuses the peer for a router-id that is no address.
	}
	if routerID.Is4() {
		writeOutNextHopSelf(peer, routerID)
	}
}

// writeOutNextHopSelf replaces `next-hop self` with nextHop on every migrated
// route of the address family of nextHop. A route of another family keeps the
// word, because ExaBGP does not answer nextHop for it.
func writeOutNextHopSelf(peer *config.Tree, nextHop netip.Addr) {
	addressFamily := afiIPv6
	if nextHop.Is4() {
		addressFamily = afiIPv4
	}
	for _, update := range peer.GetListOrdered("update") {
		attribute := update.Value.GetContainer("attribute")
		if attribute == nil {
			continue
		}
		if written, _ := attribute.Get(routeAttributeNextHop); written != nextHopSelf {
			continue
		}
		for _, nlri := range update.Value.GetListOrdered("nlri") {
			afi, _, _ := strings.Cut(update.Value.ListEntryKey("nlri", nlri.Key), "/")
			if afi == addressFamily {
				attribute.Set(routeAttributeNextHop, nextHop.String())
			}
		}
	}
}
