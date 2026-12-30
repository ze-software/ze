// Design: docs/architecture/plugin/rib-storage-design.md -- a long-lived period that starts during an election
// Related: rib_sent_lifecycle.go -- projectRecoveryWriteLocked, recoveryCandidateCrossed

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
)

// TestElectionCrossingLongLivedStart starts the long-lived period of a route
// between the election that chose it and the record of the sent copy.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (n): a copy judged
// below level 2, of a route that is at level 2 when the copy is recorded, leaves
// the inventory and gets the one removal that a purged route gets. That removal
// starts the election which offers the route again at its level. A copy judged at
// level 2 stays, and keeps that level for the next refresh.
// PREVENTS: a neighbor keeping a long-lived stale route without LLGR_STALE, or
// without the capability to hold one; and the opposite fault, a marked route
// that is removed and elected again for ever.
// Method: the sent event at each of the three sites that store one.
func TestElectionCrossingLongLivedStart(t *testing.T) {
	const fresh, restarting, longLived = storage.StaleLevelFresh, uint8(1), storage.DepreferenceThreshold
	cases := []struct {
		name            string
		offered, stored uint8
		replaced        bool // the source sent the route again since
		removed         bool
	}{
		{name: "fresh copy, long-lived route", offered: fresh, stored: longLived, removed: true},
		{name: "restarting copy, long-lived route", offered: restarting, stored: longLived, removed: true},
		{name: "long-lived copy, long-lived route", offered: longLived, stored: longLived},
		{name: "restarting copy, restarting route", offered: restarting, stored: restarting},
		{name: "fresh copy, fresh route", offered: fresh, stored: fresh},
		{name: "a newer revision reaches the neighbor by itself", offered: fresh, stored: longLived, replaced: true},
	}
	for _, site := range []string{"structured", "raw", "family-ops"} {
		for _, tc := range cases {
			t.Run(site+"/"+tc.name, func(t *testing.T) {
				r := newTestRIBManager(t)
				source, destination := netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("192.0.2.20")
				raw := []byte{24, 192, 0, 2}
				received := storage.NewPeerRIB(source.String())
				r.bgpPeers[101] = received
				r.peerMeta[101] = &peerMetadata{Address: source}
				t.Cleanup(received.Release)
				received.Insert(family.IPv4Unicast, nativeSentAttrs(), raw)
				received.ModifyFamilyEntry(family.IPv4Unicast, raw, func(entry *storage.RouteEntry) {
					entry.MsgID = 81 // The message recoverySentEvent names.
					if tc.replaced {
						entry.MsgID = 82
					}
					entry.StaleLevel = tc.stored
				})
				r.updateHook = func(command string, _ map[string]any) {
					t.Errorf("the event path sent %q", command)
				}

				recoverySentEvent(t, r, site, destination, family.IPv4Unicast, raw, true, tc.offered)
				t.Cleanup(func() { r.ribOut.ReleaseAndDeletePeer(201) })

				r.peerMu.Lock()
				defer r.peerMu.Unlock()
				copied, held := r.ribOut.Get(201, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("192.0.2.0/24")})
				if !tc.removed {
					require.True(t, held, "the copy left the inventory")
					require.Equal(t, tc.offered, copied.StaleLevel, "a refresh reads the level from the copy")
					require.Empty(t, r.recoveryPending)
					return
				}
				require.False(t, held, "the copy that lacks the mark stayed")
				require.Len(t, r.recoveryPending, 1)
				require.Equal(t, destination.String(), r.recoveryPending[0].peer)
				require.Equal(t, uint64(91), r.recoveryPending[0].message)
			})
		}
	}
}
