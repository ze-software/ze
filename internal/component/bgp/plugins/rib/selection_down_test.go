// Design: docs/architecture/plugin/rib-storage-design.md -- the end of a session can release a held family
// Related: rib.go -- handleStructuredState, handleState
// Related: selection_deferral.go -- onPeerDown, reselectDeferredFamily

package rib

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// downAttrs is an EBGP path to hop with an AS_PATH of asns times 65001.
func downAttrs(hop netip.Addr, asns byte) []byte {
	path := []byte{2, asns}
	for range asns {
		path = append(path, 0, 0, 0xfd, 0xe9)
	}
	attrs := append([]byte{0x40, 1, 1, 0, 0x40, 2, byte(len(path))}, path...)
	return append(append(attrs, 0x40, 3, 4), hop.AsSlice()...)
}

// Goal: the end of the session that a held family waited for last does not select
// the routes of that session.
// Method: a neighbor that the configuration does not name holds the better path to
// one prefix and the only path to another, and owes the last End-of-RIB. End its
// session through each state handler, and read every best change.
//
// VALIDATES: child 1 AC-32.
// PREVENTS: a kernel route and an advertisement by way of a neighbor that has just
// gone down, which last until the purge that follows.
func TestRoutesOfTheNeighborThatWentDownAreNotSelected(t *testing.T) {
	const staticOwner, memberOwner, memberSession = uint64(1), uint64(2), uint64(12)
	static, member := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("198.51.100.7")
	staticHop, memberHop := netip.MustParseAddr("192.0.2.101"), netip.MustParseAddr("198.51.100.107")
	shared, alone := ipv4Prefix(24, 10, 91, 0), ipv4Prefix(24, 10, 92, 0)

	for name, down := range map[string]func(t *testing.T, r *RIBManager){
		"structured": func(_ *testing.T, r *RIBManager) {
			r.handleStructuredState(&rpc.StructuredEvent{
				PeerAddress: member.String(), PeerOwner: memberOwner,
				DestinationSession: memberSession, State: rpc.SessionStateDown,
			})
		},
		"text": func(t *testing.T, r *RIBManager) {
			t.Helper()
			r.handleState(&Event{PeerOwner: memberOwner, DestinationSession: memberSession, Peer: mustMarshal(t, map[string]any{
				"state":  "down",
				"remote": map[string]any{"address": member.String(), "as": uint32(65001)},
			})})
		},
	} {
		t.Run(name, func(t *testing.T) {
			bus := newTestEventBus()
			r := newTestRIBManagerWithBus(bus)
			loc := electionFixtureLocRIB(t, r, staticHop, memberHop)
			clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
			completed := 0
			require.True(t, r.selectionDefer.arm(clk, time.Minute, []netip.Addr{static}, r.reselectDeferredFamily, func() { completed++ }))
			t.Cleanup(r.selectionDefer.stop)

			for _, peer := range []struct {
				owner, session uint64
				address, hop   netip.Addr
				asns           byte
				prefixes       [][]byte
			}{
				{staticOwner, 11, static, staticHop, 2, [][]byte{shared}},
				{memberOwner, memberSession, member, memberHop, 1, [][]byte{shared, alone}},
			} {
				r.selectionDefer.onPeerNegotiated(peer.owner, peer.address, true, false, []family.Family{family.IPv4Unicast})
				r.peerUp[peer.owner] = true
				r.peerMeta[peer.owner] = &peerMetadata{Address: peer.address, Session: peer.session, PeerASN: 65001, LocalASN: 65000}
				r.bgpPeers[peer.owner] = storage.NewPeerRIB(peer.address.String())
				for _, prefix := range peer.prefixes {
					r.bgpPeers[peer.owner].Insert(family.IPv4Unicast, downAttrs(peer.hop, peer.asns), prefix)
					_, elected := r.checkBestPathChange(family.IPv4Unicast, prefix, false, nil)
					require.False(t, elected, "the family is held")
				}
			}
			r.selectionDefer.onPeerEOR(staticOwner, static, family.IPv4Unicast)
			require.True(t, r.selectionDefer.isHolding(), "the member owes the last End-of-RIB")

			down(t, r)

			require.False(t, r.selectionDefer.isHolding(), "nobody is left to wait for")
			awaitReleases(t, &r.selectionDefer)
			require.Equal(t, 1, completed)
			published := make(map[netip.Prefix][]netip.Addr)
			bus.mu.Lock()
			for i := range bus.events {
				batch, ok := bus.events[i].Payload.(*bestChangeBatch)
				if !ok {
					continue
				}
				for j := range batch.Changes {
					change := &batch.Changes[j]
					assert.NotEqual(t, ribevents.BestChangeWithdraw, change.Action, "nothing was announced before")
					published[change.Prefix] = append(published[change.Prefix], change.NextHop)
				}
			}
			bus.mu.Unlock()
			assert.Equal(t, map[netip.Prefix][]netip.Addr{
				netip.MustParsePrefix("10.91.0.0/24"): {staticHop},
			}, published, "only the path of the neighbor that is up is selected")
			assert.True(t, hasIPv4Route(loc, netip.MustParsePrefix("10.91.0.0/24")))
			assert.False(t, hasIPv4Route(loc, netip.MustParsePrefix("10.92.0.0/24")))
		})
	}
}
