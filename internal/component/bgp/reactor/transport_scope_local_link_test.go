// Design: docs/architecture/config/syntax.md -- scoped TCP endpoint identity
// Overview: transport_scope.go -- scopedPeerAddress and peerIsAt, the code under test
// Related: gtsm_link_test.go -- the kernel rules of the same peers
//
// A link-local peer can be written without its interface, which the local address
// then names. The kernel always gives the source of a connection with its interface.
// The interfaces of these tests exist on no host: equal names are the same interface.

package reactor

import (
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// localLinkPeer is a passive peer at remote whose session is on local, port 1179
// (dynamicInboundConnection), and whose remote port is port.
func localLinkPeer(name, remote, local string, port uint16) *PeerSettings {
	settings := NewPeerSettings(netip.MustParseAddr(remote), 65000, 65001, 0x01020304)
	settings.Name = name
	settings.LocalAddress = netip.MustParseAddr(local)
	settings.LocalPort = 1179
	settings.Port = port
	settings.Connection = ConnectionPassive
	return settings
}

// localLinkReactor holds a peer for each of settings, and records the peer that each
// connection is given to.
func localLinkReactor(t *testing.T, settings ...*PeerSettings) (*Reactor, *[]*PeerSettings) {
	t.Helper()
	r := newTestReactor(t)
	for _, s := range settings {
		r.peers[s.PeerKey()] = NewPeer(s)
	}
	accepted := &[]*PeerSettings{}
	r.connCallback = func(_ net.Conn, got *PeerSettings) { *accepted = append(*accepted, got) }
	return r, accepted
}

// TestInboundFindsALinkLocalPeerOnTheLinkOfItsLocalAddress has two peers with one
// link-local address on two interfaces. The first names its interface in the local
// address alone.
//
// VALIDATES: each peer gets the connections of its own interface, on the default remote
// port and on another one, and a connection from a third interface is closed. The
// address as it is written still names the first peer.
// PREVENTS: a peer with `connect false` whose session never comes up, and a peer that
// takes the connection of the neighbor with the same address on another link.
//
// MUTATION: let peerIsAt compare s.Address alone: the connection on eth1 is closed.
// MUTATION: let peerIsAt compare without the zones: the connection on eth3 is accepted.
func TestInboundFindsALinkLocalPeerOnTheLinkOfItsLocalAddress(t *testing.T) {
	for _, port := range []uint16{DefaultBGPPort, scopeAliasPort} {
		first := localLinkPeer("first", "fe80::1", "fe80::2%eth1", port)
		second := localLinkPeer("second", "fe80::1%eth2", "fe80::2%eth2", port)
		for _, tc := range []struct {
			link string
			want *PeerSettings
		}{{"eth1", first}, {"eth2", second}, {"eth3", nil}} {
			for _, withContext := range []bool{false, true} {
				r, accepted := localLinkReactor(t, first, second)
				conn := dynamicInboundConnection(t, "fe80::2%"+tc.link, "fe80::1%"+tc.link)
				dynamicInboundHandle(r, conn, withContext)

				source := netip.MustParseAddr("fe80::1").WithZone(tc.link)
				key, _, keyed := r.findPeerKeyByAddr(source)
				if tc.want == nil {
					assert.Empty(t, *accepted, "%s, port %d", tc.link, port)
					assert.True(t, conn.closed, "%s, port %d", tc.link, port)
					assert.False(t, keyed, "%s, port %d", tc.link, port)
					continue
				}
				require.Len(t, *accepted, 1, "%s, port %d", tc.link, port)
				assert.Same(t, tc.want, (*accepted)[0], "%s, port %d", tc.link, port)
				assert.True(t, keyed)
				assert.Equal(t, tc.want.PeerKey(), key, "the key keeps the address as it is written")

				written, found := r.findPeerByAddr(netip.MustParseAddr("fe80::1"))
				require.True(t, found, "a command names the peer as it is written")
				assert.Same(t, first, written.Settings())
			}
		}
	}
}

// TestInboundLinkLocalPeerComesBeforeAGroup has a peer that names its interface in the
// local address alone, and a dynamic group with its address in the range on each of
// two interfaces.
//
// VALIDATES: the peer gets the connection of its interface and the group there gets
// no member, while the neighbor on the other interface becomes a member.
// PREVENTS: a member created under the policy of a group at the address of a peer.
//
// MUTATION: let peerIsAt compare s.Address alone: the first connection makes a member.
func TestInboundLinkLocalPeerComesBeforeAGroup(t *testing.T) {
	peer := localLinkPeer("static", "fe80::1", "fe80::2%eth1", DefaultBGPPort)
	r, accepted := localLinkReactor(t, peer)
	here := dynamicInboundGroup("here", "fe80::/10", "fe80::2%eth1")
	there := dynamicInboundGroup("there", "fe80::/10", "fe80::2%eth2")
	r.dynamicGroups = []*DynamicGroupConfig{here, there}

	dynamicInboundHandle(r, dynamicInboundConnection(t, "fe80::2%eth1", "fe80::1%eth1"), true)
	require.Len(t, *accepted, 1)
	assert.Same(t, peer, (*accepted)[0])
	assert.Zero(t, here.ActivePeers.Load())

	dynamicInboundHandle(r, dynamicInboundConnection(t, "fe80::2%eth2", "fe80::1%eth2"), true)
	require.Len(t, *accepted, 2)
	assert.Equal(t, "there", (*accepted)[1].GroupName)
	assert.Equal(t, netip.MustParseAddr("fe80::1%eth2"), (*accepted)[1].Address)
	assert.EqualValues(t, 1, there.ActivePeers.Load())
}

// TestReplacementHoldsALinkLocalPeerOnTheLinkOfItsLocalAddress replaces a peer that
// names its interface in the local address alone.
//
// VALIDATES: a connection from its neighbor finds the replacement, also once the old
// peer left the reactor, and one from the same address on another link does not.
// PREVENTS: a commit that resets the connection its neighbor opens meanwhile.
//
// MUTATION: let replacementForLocked compare replacement.address alone: the neighbor
// on eth1 finds no replacement.
func TestReplacementHoldsALinkLocalPeerOnTheLinkOfItsLocalAddress(t *testing.T) {
	settings := localLinkPeer("static", "fe80::1", "fe80::2%eth1", DefaultBGPPort)
	r, _ := localLinkReactor(t, settings)
	neighbor, other := netip.MustParseAddr("fe80::1%eth1"), netip.MustParseAddr("fe80::1%eth2")

	require.True(t, r.beginPeerReplacement(settings.PeerKey()))
	delete(r.peers, settings.PeerKey())
	assert.True(t, r.peerBeingReplaced(neighbor))
	assert.True(t, r.peerBeingReplaced(settings.Address), "the address as it is written")
	assert.False(t, r.peerBeingReplaced(other), "another neighbor")

	r.endPeerReplacement(settings.PeerKey())
	assert.False(t, r.peerBeingReplaced(neighbor))
}

// TestTwoSpellingsOfOneLinkLocalPeerAreRefused checks a peer that names its interface
// in the local address against one that names an interface in its own.
//
// VALIDATES: on one interface the two are one neighbor and the second is refused. On
// two interfaces they are two peers.
// The refusal names both peers, where the interface comes from, and what deletes one.
// PREVENTS: two peers that one connection matches.
//
// MUTATION: pass the peers to sameNeighborRefusal in the other order: the fix deletes a
// peer that does not run.
// MUTATION: build the remote key from peer.Address in validatePeerTransportsLocked:
// the pair on eth1 is accepted.
func TestTwoSpellingsOfOneLinkLocalPeerAreRefused(t *testing.T) {
	r, _ := localLinkReactor(t, localLinkPeer("first", "fe80::1", "fe80::2%eth1", DefaultBGPPort))
	same := localLinkPeer("same", "fe80::1%eth1", "fe80::2%eth1", DefaultBGPPort)
	other := localLinkPeer("other", "fe80::1%eth2", "fe80::2%eth2", DefaultBGPPort)
	err := r.validatePeerTransportsLocked(same)
	require.ErrorIs(t, err, ErrPeerExists)
	require.NoError(t, r.validatePeerTransportsLocked(other))

	refusal := requireRefusal(t, err)
	assert.Equal(t, "BGP peers first (fe80::1) and same (fe80::1%eth1) are one neighbor: fe80::1%eth1, remote port 179", refusal.Problem())
	assert.Contains(t, refusal.Error(), "The remote ip fe80::1 names no interface, so it is on the interface of its local ip fe80::2%eth1.")
	assert.Equal(t, `ze cli -c "delete bgp peer fe80::1"`, refusal.Fix())

	// At start both peers come from the configuration, and no command reaches Ze.
	r.peers[same.PeerKey()] = NewPeer(same)
	atStart := requireRefusal(t, r.validatePeerTransportsLocked(nil))
	assert.Equal(t, "ze config edit", atStart.Fix())
	assert.Contains(t, atStart.Error(), "`delete bgp peer <name>`")
}

// TestDeleteByTheScopedAddressLeavesNoMark creates a peer that names its interface in
// the local address alone, deletes it by its address with the interface, then commits a
// range over the address.
//
// VALIDATES: the deletion takes the mark and the bus authority of the peer with it, and
// the range is accepted.
// PREVENTS: a commit refused because of a peer that no longer runs, with a command that
// finds no peer to delete.
//
// MUTATION: delete the mark by addr in reactorAPIAdapter.RemovePeer: the commit is refused.
// MUTATION: answer addr.Unmap() as the address in removePeerAt: the authority stays too.
func TestDeleteByTheScopedAddressLeavesNoMark(t *testing.T) {
	r := newDynamicPeerReactor(t, 65001, 0x0A000001)
	api := &reactorAPIAdapter{r: r}
	written := netip.MustParseAddr("fe80::1")
	tree := createdPeerTree()
	tree["connection"] = map[string]any{"local": map[string]any{"ip": "fe80::2%eth1"}}
	require.NoError(t, r.AddDynamicPeerWithGrant(written, tree, "creator", nil))
	require.Contains(t, r.createdPeers, written)
	require.Contains(t, r.createdPeerMeta, written)

	require.NoError(t, api.RemovePeer(netip.MustParseAddr("fe80::1%eth1")))
	assert.Empty(t, r.createdPeers)
	assert.Empty(t, r.createdPeerMeta)
	reloadDynamicGroups(t, r, newTestDynamicGroup("ix", []string{"fe80::/10"}, 100))
}
