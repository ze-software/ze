// Design: docs/architecture/core-design.md -- shared inbound listener attribution
// Related: reactor_connection.go -- handleListenerConnection, listenerPeerKey, hasWildcardDynamicGroupOnPort
// Related: reactor_listener_attribution_test.go -- explicit-address claimant tests

package reactor

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestListenerPeerKeyYieldsToAutoLocalAndWildcardDynamicGroup verifies that a
// per-peer listener on a non-default port refuses direct key routing when a
// passive dynamic group with an auto-local (unspecified/invalid) LocalAddress
// also accepts connections on that port, while keeping sole-claimant direct
// routing untouched when no dynamic group shares the port.
//
// VALIDATES: AC-21a (journal row 2026-08-12 in gate-excludes-part-of-its-population.md).
// PREVENTS: a specific-address per-peer listener swallowing inbound TCP
// connections intended for an auto-local or wildcard dynamic group on the same port.
func TestListenerPeerKeyYieldsToAutoLocalAndWildcardDynamicGroup(t *testing.T) {
	local := netip.MustParseAddr("127.0.0.1")

	autoLocalGroup := func(localPort uint16) *PeerSettings {
		g := NewPeerSettings(netip.Addr{}, 65533, 0, 0x01020304)
		g.LocalPort = localPort
		g.Connection = ConnectionPassive
		g.IsDynamic = true
		return g
	}
	wildcardGroup := func(wildcard string, localPort uint16) *PeerSettings {
		g := autoLocalGroup(localPort)
		g.LocalAddress = netip.MustParseAddr(wildcard)
		return g
	}

	tests := []struct {
		name       string
		configPort int
		listenPort int
		peers      []*PeerSettings
		groups     []*PeerSettings
		want       netip.AddrPort
	}{
		{
			name:       "auto-local dynamic group on same explicit port disables direct routing",
			listenPort: attrTestPort,
			peers:      []*PeerSettings{attrPeer("127.0.0.2", attrTestPort, 0, ConnectionPassive)},
			groups:     []*PeerSettings{autoLocalGroup(attrTestPort)},
			want:       netip.AddrPort{},
		},
		{
			name:       "auto-local dynamic group on daemon port disables direct routing",
			configPort: attrTestPort,
			listenPort: attrTestPort,
			peers:      []*PeerSettings{attrPeer("127.0.0.2", 0, 0, ConnectionPassive)},
			groups:     []*PeerSettings{autoLocalGroup(0)},
			want:       netip.AddrPort{},
		},
		{
			name:       "wildcard 0.0.0.0 dynamic group on same port disables direct routing",
			listenPort: attrTestPort,
			peers:      []*PeerSettings{attrPeer("127.0.0.2", attrTestPort, 0, ConnectionPassive)},
			groups:     []*PeerSettings{wildcardGroup("0.0.0.0", attrTestPort)},
			want:       netip.AddrPort{},
		},
		{
			name:       "wildcard :: dynamic group on same port disables direct routing",
			listenPort: attrTestPort,
			peers:      []*PeerSettings{attrPeer("127.0.0.2", attrTestPort, 0, ConnectionPassive)},
			groups:     []*PeerSettings{wildcardGroup("::", attrTestPort)},
			want:       netip.AddrPort{},
		},
		{
			name:       "auto-local dynamic group on a different port leaves sole peer direct route intact",
			listenPort: attrTestPort,
			peers:      []*PeerSettings{attrPeer("127.0.0.2", attrTestPort, 2790, ConnectionPassive)},
			groups:     []*PeerSettings{autoLocalGroup(attrTestPort + 1)},
			want:       netip.MustParseAddrPort("127.0.0.2:2790"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := attrReactor(t, tt.configPort, tt.peers, tt.groups)
			assert.Equal(t, tt.want, r.listenerPeerKey(local, tt.listenPort))
		})
	}
}

// TestPerPeerListenerDispatchesDynamicGroupInboundWithoutSwallowing reproduces
// the exact topology from gate-excludes-part-of-its-population.md (2026-08-12):
// one passive static "anchor" peer (remote 127.0.0.2, local 127.0.0.1, accept
// true) on a non-179 port alongside an auto-local dynamic group over
// 127.0.0.0/8 on the same port. An inbound TCP connection from 127.0.0.1 MUST
// create a dynamic peer from the group rather than being swallowed by anchor.
//
// VALIDATES: AC-21a end-to-end TCP dispatch through handleListenerConnection ->
// handleConnectionWithContext -> tryCreateDynamicPeerAt.
func TestPerPeerListenerDispatchesDynamicGroupInboundWithoutSwallowing(t *testing.T) {
	listenPort := freePort(t)
	r := New(&Config{
		Port:       listenPort,
		Standalone: true,
	})

	anchor := NewPeerSettings(netip.MustParseAddr("127.0.0.2"), 65000, 65001, 0x01020304)
	anchor.Name = "anchor"
	anchor.LocalAddress = netip.MustParseAddr("127.0.0.1")
	anchor.LocalPort = uint16(listenPort)
	anchor.Connection = ConnectionPassive
	require.NoError(t, r.AddPeer(anchor))

	dg := newTestDynamicGroup("ix-peers", []string{"127.0.0.0/8"}, 10)
	dg.Settings.Connection = ConnectionPassive
	dg.Settings.LocalPort = uint16(listenPort)
	r.SetDynamicGroups([]*DynamicGroupConfig{dg})

	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })

	// Connect from 127.0.0.1 to anchor's specific listener 127.0.0.1:<listenPort>.
	conn := dialStartWindow(t, startWindowEndpoint(listenPort))
	_ = conn

	// The connection must create a dynamic peer for 127.0.0.1 under ix-peers
	// rather than being handed to anchor (127.0.0.2).
	require.Eventually(t, func() bool {
		r.mu.RLock()
		defer r.mu.RUnlock()
		p, ok := r.findPeerByAddr(netip.MustParseAddr("127.0.0.1"))
		return ok && p.Settings().IsDynamic && p.Settings().GroupName == "ix-peers"
	}, startWindowBound, time.Millisecond, "per-peer listener swallowed dynamic group inbound instead of creating a dynamic peer")

	anchorPeer := peerAt(t, r, "127.0.0.2")
	assert.False(t, peerHoldsInbound(anchorPeer), "anchor peer must not hold the dynamic member's inbound connection")
	if sess := anchorPeer.currentSession(); sess != nil {
		assert.Nil(t, sess.Conn(), "anchor peer session must not receive the dynamic member's TCP connection")
	}
}
