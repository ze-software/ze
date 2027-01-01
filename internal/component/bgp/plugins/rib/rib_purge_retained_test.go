// Design: docs/architecture/plugin/rib-storage-design.md -- which purge ends a restart cycle
// Related: rib_purge_retained.go -- the code under test
// Related: rib_source_commands_test.go -- the commands bgp-gr sends, and their fixture

package rib

import (
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

const (
	purgedPeer       = "192.0.2.61"
	purgedOwner      = uint64(1361)
	purgedConnection = uint64(41)
)

// retainedByGR answers a RIB that holds 71.0.0.0/8 and 2001:db8::/32 of
// purgedPeer, both stale in the Restart Time of a cycle bgp-gr opened.
func retainedByGR(t *testing.T) *RIBManager {
	t.Helper()
	r, _ := sourceLeaseTestRIB(t, true)
	grSourceCommandRoute(t, r, netip.MustParseAddr(purgedPeer), purgedOwner, purgedConnection, 8361, 71, nil)
	entry := grSourceCommandRead(t, r, purgedOwner, 71)
	require.NoError(t, r.bgpPeers[purgedOwner].InsertEntry(family.IPv6Unicast, entry, 0, 0, []byte{32, 0x20, 1, 0x0d, 0xb8}))
	grSourceCommandRun(t, r, "retain-routes", purgedOwner, purgedConnection, "on-down", "families", "ipv4/unicast", "ipv6/unicast")
	grSourceCommandRun(t, r, "mark-stale", purgedOwner, purgedConnection, "restart-time", "120")
	return r
}

// enterLongLived moves fam of purgedPeer into its long-lived period, as bgp-gr
// does when the Restart Time ends.
func enterLongLived(t *testing.T, r *RIBManager, fam string) {
	t.Helper()
	grSourceCommandRun(t, r, "mark-stale", purgedOwner, purgedConnection, "restart-time", "0", "stale-level", "2",
		"long-lived-remaining", strconv.FormatInt(time.Hour.Nanoseconds(), 10), "family", fam)
}

// purgedCycle answers the restart cycle of purgedPeer, or nil.
func purgedCycle(r *RIBManager) *peerGRState {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	return r.grState[purgedOwner]
}

// TestOperatorPurgeKeepsTheCycleOfTheGRPlugin purges by hand the routes bgp-gr
// retains, then sends what bgp-gr sends at the End-of-RIB of each family or at its
// timer.
//
// VALIDATES: the stale routes are gone at once, the cycle stays, and the later
// commands of bgp-gr succeed. The last one ends the cycle.
// PREVENTS: doctor-bgp-gr-rib-command-failed for a purge the operator asked for.
// MUTATION: endOperatorCycleLocked without the state.source test. The cycle is gone
// after the purge of both families, and bgp-gr's commands are refused.
func TestOperatorPurgeKeepsTheCycleOfTheGRPlugin(t *testing.T) {
	const operatorPurge = "request bgp rib purge-stale"
	for _, tc := range []struct {
		name      string
		longLived bool
		purges    [][]string
		left      string
	}{
		{"every family", false, [][]string{{purgedPeer}}, `{"stale-routes":0}`},
		{"one family", false, [][]string{{purgedPeer, "ipv4/unicast"}}, `{"stale-routes":1}`},
		{"one family after the other", false, [][]string{{purgedPeer, "ipv4/unicast"}, {purgedPeer, "ipv6/unicast"}}, `{"stale-routes":0}`},
		{"the long-lived period", true, [][]string{{purgedPeer}}, `{"stale-routes":0}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := retainedByGR(t)
			if tc.longLived {
				enterLongLived(t, r, "ipv4/unicast")
				enterLongLived(t, r, "ipv6/unicast")
			}
			before := purgedCycle(r)
			require.NotNil(t, before)
			for _, args := range tc.purges {
				retainedCommand(t, r, operatorPurge, args...)
			}
			require.Equal(t, tc.left, retainedCommand(t, r, ribevents.QueryRetainedCommand, purgedPeer))
			require.Same(t, before, purgedCycle(r), "the operator's purge ended the cycle of bgp-gr")

			enterLongLived(t, r, "ipv6/unicast")
			for _, fam := range []string{"ipv4/unicast", "ipv6/unicast"} {
				grSourceCommandRun(t, r, "purge-stale", purgedOwner, purgedConnection, "family", fam)
			}
			grSourceCommandRun(t, r, "release-routes", purgedOwner, purgedConnection)
			require.Nil(t, purgedCycle(r))
		})
	}
}

// TestOperatorPurgeEndsAnOperatorCycle purges routes an operator marked stale.
//
// VALIDATES: a cycle no connection owns goes with its last stale route, and not
// before it.
// PREVENTS: a gr-state row that stays until a timer, for a cycle bgp-gr never ends.
// MUTATION: endOperatorCycleLocked returns for every cycle.
func TestOperatorPurgeEndsAnOperatorCycle(t *testing.T) {
	r := setupGRTestRIB(t)
	retainedCommand(t, r, "request bgp rib mark-stale", "192.0.2.1", "120")
	retainedCommand(t, r, "request bgp rib purge-stale", "192.0.2.1", "ipv4/unicast")
	require.NotNil(t, r.grState[1], "a stale IPv6 route is left")
	retainedCommand(t, r, "request bgp rib purge-stale", "192.0.2.1", "ipv6/unicast")
	require.Nil(t, r.grState[1])
}

// TestRetainedPurgeEndsTheCycle has the engine purge a peer whose whole retention it
// ended.
//
// VALIDATES: the routes and the cycle go, in the Restart Time and in the long-lived
// period, and after an operator purged the routes first.
// PREVENTS: a gr-state row for a peer bgp-gr no longer retains.
// MUTATION: purgeRetainedCommand passes endOperatorCycleLocked.
func TestRetainedPurgeEndsTheCycle(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before func(t *testing.T, r *RIBManager)
	}{
		{"in the Restart Time", func(*testing.T, *RIBManager) {}},
		{"in the long-lived period", func(t *testing.T, r *RIBManager) { enterLongLived(t, r, "ipv4/unicast") }},
		{"after a purge by hand", func(t *testing.T, r *RIBManager) {
			retainedCommand(t, r, "request bgp rib purge-stale", purgedPeer)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := retainedByGR(t)
			tc.before(t, r)
			require.NotNil(t, purgedCycle(r))
			retainedCommand(t, r, ribevents.PurgeRetainedCommand, purgedPeer)
			require.Nil(t, purgedCycle(r))
			require.Equal(t, `{"stale-routes":0}`, retainedCommand(t, r, ribevents.QueryRetainedCommand, purgedPeer))
		})
	}
}

// TestRetainedPurgeOfOneFamily has the engine purge one family after the other from
// the long-lived level up, as a commit that removes them from `long-lived` does.
//
// VALIDATES: in the long-lived period the cycle keeps the deadline of the family that
// is left, and ends with the last one. In the Restart Time, which bgp-gr still runs,
// the cycle and the routes below the level stay.
// PREVENTS: the cycle of a family that is still retained dropped with another one,
// and a gr-state row left after the last family.
// MUTATION: endRetainedCycleLocked without the test of the family deadlines, with
// the routes purged by hand first: the first purge ends the cycle.
func TestRetainedPurgeOfOneFamily(t *testing.T) {
	for _, byHand := range []bool{false, true} {
		t.Run("long-lived, purged by hand first "+strconv.FormatBool(byHand), func(t *testing.T) {
			r := retainedByGR(t)
			enterLongLived(t, r, "ipv4/unicast")
			enterLongLived(t, r, "ipv6/unicast")
			if byHand {
				retainedCommand(t, r, "request bgp rib purge-stale", purgedPeer)
			}
			retainedCommand(t, r, ribevents.PurgeRetainedCommand, purgedPeer, "ipv4/unicast", "2")
			left := purgedCycle(r)
			require.NotNil(t, left, "bgp-gr still retains ipv6/unicast")
			require.NotContains(t, left.familyExpiry, family.IPv4Unicast)
			require.Contains(t, left.familyExpiry, family.IPv6Unicast)
			retainedCommand(t, r, ribevents.PurgeRetainedCommand, purgedPeer, "ipv6/unicast", "2")
			require.Nil(t, purgedCycle(r))
		})
	}
	t.Run("Restart Time", func(t *testing.T) {
		r := retainedByGR(t)
		before := purgedCycle(r)
		retainedCommand(t, r, ribevents.PurgeRetainedCommand, purgedPeer, "ipv4/unicast", "2")
		require.Equal(t, `{"stale-routes":2}`, retainedCommand(t, r, ribevents.QueryRetainedCommand, purgedPeer))
		require.Same(t, before, purgedCycle(r))
	})
	// The mark of ipv6/unicast sets the Restart Time of the cycle to zero.
	// MUTATION: endRetainedCycleLocked without holdsFamilyStaleLocked drops the
	// deadline of ipv4/unicast.
	t.Run("one family in each period", func(t *testing.T) {
		r := retainedByGR(t)
		enterLongLived(t, r, "ipv6/unicast")
		for _, fam := range []string{"ipv6/unicast", "ipv4/unicast"} {
			retainedCommand(t, r, ribevents.PurgeRetainedCommand, purgedPeer, fam, "2")
		}
		require.Equal(t, `{"stale-routes":1}`, retainedCommand(t, r, ribevents.QueryRetainedCommand, purgedPeer))
		left := purgedCycle(r)
		require.NotNil(t, left, "ipv4/unicast is still in its Restart Time")
		require.Contains(t, left.familyExpiry, family.IPv4Unicast)
		require.NotContains(t, left.familyExpiry, family.IPv6Unicast)
	})
}

// TestPurgeRetainedIsInternal proves that purge-retained is plumbing: its node is
// hidden, and an operator who types it is sent to purge-stale.
//
// VALIDATES: the ze:hidden and the summary of the node, and the fix of the refusal
// the dispatcher gives an operator.
// PREVENTS: an operator ending a cycle that bgp-gr still runs.
func TestPurgeRetainedIsInternal(t *testing.T) {
	assertHiddenCommandNode(t, ribCommandTree(t), ribevents.PurgeRetainedCommand)
	fix, internal := command.InternalOnlyCommandFix(ribevents.PurgeRetainedCommand)
	require.True(t, internal)
	require.Equal(t, "request bgp rib purge-stale", fix)
}
