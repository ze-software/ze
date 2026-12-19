// Design: docs/architecture/api/commands.md -- the RIB commands keep the interface zone of a link-local peer
// Related: rib_query_retained_test.go -- retainedOwner, retainedCommand
// Related: limit_value_dispatch_test.go -- links the model the dispatcher judges a line with

package rib

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// The same link-local address on two links: two peers.
const (
	scopedPeer      = "fe80::2%sp"
	scopedPeerOther = "fe80::2%eth1"
)

// judgedCommand judges args against the node of name, as the dispatcher does
// before it asks a plugin (command.ValidateModelArgs), and runs the command with
// the judged words. It returns the answer as JSON.
func judgedCommand(t *testing.T, r *RIBManager, name string, args ...string) string {
	t.Helper()
	validated, err := command.ValidateModelArgs(name, args, nil)
	require.NoError(t, err, "%s %v", name, args)
	return retainedCommand(t, r, name, validated.Tokens()...)
}

// TestStaleCommandsActOnOneZone runs the stale route commands for a link-local
// peer, beside a peer that holds the same address on another link.
//
// VALIDATES: each command passes the grammar with the zone, acts on the routes of
// that peer, and leaves the routes and restart cycle on the other link intact.
// PREVENTS: the purge of a departed AS refused for a link-local member, or one
// that removes the routes of the neighbor on another link.
// MUTATION: the peer leaf of purge-stale has the type zt:ip-address.
func TestStaleCommandsActOnOneZone(t *testing.T) {
	const oneStale, nothing = `{"stale-routes":1}`, `{"stale-routes":0}`
	zones := func(t *testing.T) *RIBManager {
		t.Helper()
		r := newTestRIBManager(t)
		retainedOwner(r, 1, scopedPeer, 1)
		retainedOwner(r, 2, scopedPeerOther, 1)
		judgedCommand(t, r, "request bgp rib mark-stale", scopedPeer, "0")
		require.NotNil(t, r.grState[1])
		require.Nil(t, r.grState[2], "the mark started a restart on the other link")
		require.Equal(t, oneStale, judgedCommand(t, r, ribevents.QueryRetainedCommand, scopedPeer))
		require.Equal(t, nothing, judgedCommand(t, r, ribevents.QueryRetainedCommand, scopedPeerOther))
		judgedCommand(t, r, "request bgp rib mark-stale", scopedPeerOther, "0")
		require.NotNil(t, r.grState[2])
		require.Equal(t, oneStale, judgedCommand(t, r, ribevents.QueryRetainedCommand, scopedPeerOther))
		return r
	}

	t.Run("purge-stale", func(t *testing.T) {
		r := zones(t)
		otherCycle := r.grState[2]
		assert.Equal(t, `{"purged":1}`, judgedCommand(t, r, "request bgp rib purge-stale", scopedPeer))
		assert.Nil(t, r.grState[1])
		assert.Same(t, otherCycle, r.grState[2], "the purge changed the other link's restart cycle")
		assert.Equal(t, nothing, judgedCommand(t, r, ribevents.QueryRetainedCommand, scopedPeer))
		assert.Equal(t, oneStale, judgedCommand(t, r, ribevents.QueryRetainedCommand, scopedPeerOther))
	})
	t.Run("attach and delete a community", func(t *testing.T) {
		r := zones(t)
		judgedCommand(t, r, "request bgp rib attach-community", scopedPeer, "ipv4/unicast", "ffff0007")
		judgedCommand(t, r, "request bgp rib delete-with-community", scopedPeerOther, "ipv4/unicast", "ffff0007")
		require.Equal(t, 1, r.bgpPeers[2].Len(), "the community reached the peer on another link")
		judgedCommand(t, r, "request bgp rib delete-with-community", scopedPeer, "ipv4/unicast", "ffff0007")
		assert.Zero(t, r.bgpPeers[1].Len(), "the route with the community stays")
		assert.Equal(t, 1, r.bgpPeers[2].Len())
	})
}

// TestInjectedRouteIsFiledUnderItsZone injects a route for a link-local peer and
// withdraws it.
//
// VALIDATES: the route is filed under the address with its zone, so a withdrawal
// for the same address on another link is refused and leaves it.
// PREVENTS: an injected route that only another peer's address can withdraw.
// MUTATION: the peer leaf of inject has the type zt:ip-address.
func TestInjectedRouteIsFiledUnderItsZone(t *testing.T) {
	const inject, withdraw = "request bgp rib inject", "request bgp rib withdraw peer"
	r := newTestRIBManager(t)
	judgedCommand(t, r, inject, scopedPeer, "ipv4/unicast", "10.1.0.0/24")
	require.Contains(t, r.ribInPool[bgpProtocolID], scopedPeer)

	status, _, err := r.handleCommand(withdraw, "*", []string{scopedPeerOther, "ipv4/unicast", "10.1.0.0/24"})
	require.Error(t, err)
	require.Equal(t, statusError, status)
	require.Equal(t, 1, r.ribInPool[bgpProtocolID][scopedPeer].Len())

	judgedCommand(t, r, withdraw, scopedPeer, "ipv4/unicast", "10.1.0.0/24")
	assert.NotContains(t, r.ribInPool[bgpProtocolID], scopedPeer)
}
