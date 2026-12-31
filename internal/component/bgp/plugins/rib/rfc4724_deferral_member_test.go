// Design: docs/architecture/plugin/rib-storage-design.md -- which neighbors a deferred family waits for
// Related: selection_deferral.go -- onPeerNegotiated, onPeerDown, evaluateReleasesLocked, keepExpected
// RFC 4724 Section 4.1 -- see standards/rfc/short/rfc4724.md

package rib

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/sim"
)

// memberDeferral is a hold that names one static neighbor, or none, and a
// neighbor it does not name, as a member of a dynamic group is.
type memberDeferral struct {
	selectionDeferral
	t              *testing.T
	clock          *sim.FakeClock
	static, member netip.Addr
	completed      int
}

func newMemberDeferral(t *testing.T, withStatic bool) *memberDeferral {
	t.Helper()
	d := &memberDeferral{
		t:      t,
		clock:  sim.NewFakeClock(time.Unix(1_700_000_000, 0)),
		static: netip.MustParseAddr("192.0.2.1"),
		member: netip.MustParseAddr("198.51.100.7"),
	}
	var named []netip.Addr
	if withStatic {
		named = append(named, d.static)
	}
	require.True(t, d.arm(d.clock, time.Minute, named, func(family.Family) {}, func() { d.completed++ }))
	t.Cleanup(d.stop)
	require.True(t, d.isDeferred(family.IPv4Unicast))
	return d
}

func (d *memberDeferral) negotiate(peer netip.Addr, gracefulRestart, restartState bool) {
	d.onPeerNegotiated(1, peer, gracefulRestart, restartState, []family.Family{family.IPv4Unicast})
}

func (d *memberDeferral) converge(peer netip.Addr) {
	d.negotiate(peer, true, false)
	d.onPeerEOR(1, peer, family.IPv4Unicast)
}

// Goal: a member of a dynamic group that comes up during the wait is one of the
// neighbors the restarting router waits for.
// Method: bring the member up, then let the static neighbor send its End-of-RIB.
//
// VALIDATES: AC-30 (a) to (e), the half of bgp-rib. The reactor holds its
// advertisement until bgp-rib reports the selection: that half is
// TestSelectionCompleteAloneDoesNotEndTheHold (bgp/reactor).
// PREVENTS: a route selection without the routes of a member that is up and still
// sending them, and a wait for a member RFC 4724 excludes or that never comes.
// RFC requirement: RFC4724-4.1-5 positive -- a neighbor the configuration does not name, up with graceful restart and the Restart State bit clear, holds the selection of a family until its End-of-RIB.
// RFC requirement: RFC4724-4.1-5 negative -- a neighbor the configuration does not name holds nothing when it set the Restart State bit, when it advertised no graceful restart, or when its session ended.
func TestDynamicMemberUpDuringTheWaitIsWaitedFor(t *testing.T) {
	t.Run("until its End-of-RIB", func(t *testing.T) {
		d := newMemberDeferral(t, true)
		d.negotiate(d.member, true, false)
		d.converge(d.static)
		require.True(t, d.isDeferred(family.IPv4Unicast), "the member is up and owes its End-of-RIB")
		d.onPeerEOR(1, d.member, family.IPv4Unicast)
		require.False(t, d.isDeferred(family.IPv4Unicast))
		require.Equal(t, 1, d.completed)
	})
	t.Run("until the bound", func(t *testing.T) {
		d := newMemberDeferral(t, true)
		d.negotiate(d.member, true, false)
		d.converge(d.static)
		d.clock.Add(59 * time.Second)
		require.True(t, d.isDeferred(family.IPv4Unicast))
		d.clock.Add(time.Second)
		require.False(t, d.isDeferred(family.IPv4Unicast))
		require.Equal(t, 1, d.completed)
	})
	t.Run("not when it restarts too", func(t *testing.T) {
		d := newMemberDeferral(t, true)
		d.negotiate(d.member, true, true)
		d.converge(d.static)
		require.False(t, d.isDeferred(family.IPv4Unicast))
	})
	t.Run("not without graceful restart", func(t *testing.T) {
		d := newMemberDeferral(t, true)
		d.negotiate(d.member, false, false)
		d.converge(d.static)
		require.False(t, d.isDeferred(family.IPv4Unicast))
	})
	t.Run("not when it never comes", func(t *testing.T) {
		d := newMemberDeferral(t, true)
		d.converge(d.static)
		require.False(t, d.isDeferred(family.IPv4Unicast))
	})
	t.Run("not after its session ended", func(t *testing.T) {
		d := newMemberDeferral(t, true)
		d.negotiate(d.member, true, false)
		d.converge(d.static)
		require.True(t, d.isDeferred(family.IPv4Unicast))
		d.onPeerDown(1, d.member)
		require.False(t, d.isDeferred(family.IPv4Unicast), "the only neighbor waited for is gone")
		require.Equal(t, 1, d.completed)
	})
}

// Goal: a router with dynamic groups alone waits for the whole bound, because it
// cannot know how many members come.
// Method: let the one member that is up converge.
//
// VALIDATES: AC-11 (c).
// PREVENTS: the first member that converges ending the wait of all the others.
func TestDynamicGroupsAloneWaitForTheBound(t *testing.T) {
	d := newMemberDeferral(t, false)
	d.converge(d.member)
	require.True(t, d.isDeferred(family.IPv4Unicast))
	d.clock.Add(time.Minute)
	require.False(t, d.isDeferred(family.IPv4Unicast))
	require.Equal(t, 1, d.completed)
}

// Goal: a reload changes nothing for a member that is up.
// Method: accept a reload that keeps the static neighbor, and one that removes it.
//
// VALIDATES: AC-30 (f).
// PREVENTS: a commit during the wait that ends the wait for a member still sending
// its routes.
func TestReloadKeepsTheWaitForADynamicMember(t *testing.T) {
	for _, tc := range []struct {
		name string
		kept bool
	}{{"the static neighbor stays", true}, {"the static neighbor goes", false}} {
		t.Run(tc.name, func(t *testing.T) {
			d := newMemberDeferral(t, true)
			d.negotiate(d.member, true, false)
			var configured []netip.Addr
			if tc.kept {
				configured = append(configured, d.static)
			}
			d.keepExpected(configured)
			d.clock.Add(time.Second) // the release of a reload runs on the clock
			if tc.kept {
				d.converge(d.static)
			}
			require.True(t, d.isDeferred(family.IPv4Unicast), "the member is up and owes its End-of-RIB")
			d.onPeerEOR(1, d.member, family.IPv4Unicast)
			require.False(t, d.isDeferred(family.IPv4Unicast))
			require.Equal(t, 1, d.completed)
		})
	}
}

// The three events below return once what they released is settled, because that runs on
// the clock (settleOwed).

func (d *memberDeferral) onPeerNegotiated(owner uint64, peer netip.Addr, gracefulRestart, restartState bool, families []family.Family) {
	d.t.Helper()
	d.selectionDeferral.onPeerNegotiated(owner, peer, gracefulRestart, restartState, families)
	awaitReleases(d.t, &d.selectionDeferral)
}

func (d *memberDeferral) onPeerEOR(owner uint64, peer netip.Addr, fam family.Family) {
	d.t.Helper()
	d.selectionDeferral.onPeerEOR(owner, peer, fam)
	awaitReleases(d.t, &d.selectionDeferral)
}

func (d *memberDeferral) onPeerDown(owner uint64, peer netip.Addr) {
	d.t.Helper()
	d.selectionDeferral.onPeerDown(owner, peer)
	awaitReleases(d.t, &d.selectionDeferral)
}
