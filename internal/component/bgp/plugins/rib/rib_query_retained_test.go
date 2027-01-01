// Design: docs/architecture/plugin/rib-storage-design.md -- request bgp rib query-retained, what Graceful Restart retains of one address
// Related: rib_query_retained.go -- queryRetainedCommand, retainedAtAddress
// Related: command_node_test.go -- ribCommandTree, assertHiddenCommandNode

package rib

import (
	"errors"
	"net/netip"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
)

// retainedOwner gives r a peer owner at address with one received route for each
// of prefixes, the second octet of a 10.0.0.0/16. With no prefix the owner holds
// no Adj-RIB-In.
func retainedOwner(r *RIBManager, owner uint64, address string, prefixes ...byte) {
	r.peerMeta[owner] = &peerMetadata{Address: netip.MustParseAddr(address)}
	if len(prefixes) == 0 {
		return
	}
	routes := storage.NewPeerRIB(address)
	for _, prefix := range prefixes {
		routes.Insert(family.IPv4Unicast, concatBytes(testWireOriginIGP, testWireNextHop), []byte{16, 10, prefix})
	}
	r.bgpPeers[owner] = routes
}

// retainedCommand runs a bgp-rib command that must succeed, and returns its
// answer as the JSON document that crosses the process boundary.
func retainedCommand(t *testing.T, r *RIBManager, name string, args ...string) string {
	t.Helper()
	status, answer, err := r.handleCommand(name, "*", args)
	require.NoError(t, err, "%s %v", name, args)
	require.Equal(t, statusDone, status)
	return string(mustMarshal(t, answer))
}

// TestQueryRetainedAnswersWhatAnAddressRetains asks what Graceful Restart retains
// of one address, in each state the address can be in.
//
// VALIDATES: the answer counts stale routes of every owner at the address.
// A cycle without a stale route counts as zero, as does an unknown address.
// PREVENTS: losing the paths of a second owner or keeping an empty member.
// MUTATION: retainedAtAddress reads the first owner alone.
func TestQueryRetainedAnswersWhatAnAddressRetains(t *testing.T) {
	const asked, other = "192.0.2.1", "192.0.2.2"
	for _, tc := range []struct {
		name  string
		state func(t *testing.T, r *RIBManager)
		want  string
	}{
		{"stale routes", func(t *testing.T, r *RIBManager) {
			retainedOwner(r, 1, asked, 1, 2)
			retainedCommand(t, r, "request bgp rib mark-stale", asked, "0")
		}, `{"stale-routes":2}`},
		{"a fresh route beside a stale one", func(t *testing.T, r *RIBManager) {
			retainedOwner(r, 1, asked, 1)
			retainedCommand(t, r, "request bgp rib mark-stale", asked, "0")
			r.bgpPeers[1].Insert(family.IPv4Unicast, concatBytes(testWireOriginIGP, testWireNextHop), []byte{16, 10, 2})
		}, `{"stale-routes":1}`},
		{"an open cycle with no stale route", func(t *testing.T, r *RIBManager) {
			retainedOwner(r, 1, asked)
			retainedCommand(t, r, "request bgp rib mark-stale", asked, "0")
		}, `{"stale-routes":0}`},
		{"a purge ended the retention", func(t *testing.T, r *RIBManager) {
			retainedOwner(r, 1, asked, 1, 2)
			retainedCommand(t, r, "request bgp rib mark-stale", asked, "0")
			retainedCommand(t, r, "request bgp rib purge-stale", asked)
		}, `{"stale-routes":0}`},
		{"fresh routes only", func(_ *testing.T, r *RIBManager) {
			retainedOwner(r, 1, asked, 1, 2)
		}, `{"stale-routes":0}`},
		{"an unknown address beside a retained one", func(t *testing.T, r *RIBManager) {
			retainedOwner(r, 2, other, 1)
			retainedCommand(t, r, "request bgp rib mark-stale", other, "0")
		}, `{"stale-routes":0}`},
		{"two owners at the address", func(t *testing.T, r *RIBManager) {
			retainedOwner(r, 1, asked, 1)
			retainedOwner(r, 2, asked, 1, 2)
			retainedOwner(r, 3, other, 1, 2, 3)
			retainedCommand(t, r, "request bgp rib mark-stale", asked, "0")
			retainedCommand(t, r, "request bgp rib mark-stale", other, "0")
		}, `{"stale-routes":3}`},
		{"two owners at the address and a cycle of one", func(_ *testing.T, r *RIBManager) {
			retainedOwner(r, 1, asked, 1)
			retainedOwner(r, 2, asked)
			r.grState[2] = &peerGRState{}
		}, `{"stale-routes":0}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestRIBManager(t)
			tc.state(t, r)
			assert.Equal(t, tc.want, retainedCommand(t, r, ribevents.QueryRetainedCommand, asked))
		})
	}
}

// TestPurgeStaleEndsEmptyCycle removes a cycle without an Adj-RIB-In.
//
// VALIDATES: a full purge and a non-retained DOWN both end the empty cycle.
// PREVENTS: displaying a cycle forever after its retention has ended.
// MUTATION: skip the purge if the peer has no received routes.
func TestPurgeStaleEndsEmptyCycle(t *testing.T) {
	const peer = "192.0.2.1"
	r := newTestRIBManager(t)
	retainedOwner(r, 1, peer)
	retainedCommand(t, r, "request bgp rib mark-stale", peer, "0")
	require.NotNil(t, r.grState[1])
	require.Nil(t, r.bgpPeers[1])
	retainedCommand(t, r, "request bgp rib purge-stale", peer)
	require.Nil(t, r.grState[1])

	retainedCommand(t, r, "request bgp rib mark-stale", peer, "0")
	require.NotNil(t, r.grState[1])
	r.peerMu.Lock()
	r.applyPeerTransitionLocked(peerTransition{owner: 1, wasUp: true})
	r.peerMu.Unlock()
	require.Nil(t, r.grState[1])
}

// TestLLGRExpiryBeforeOutputJoin holds the withdrawal for the first connection
// while the second still owns routes of the same family and a later family.
//
// VALIDATES: RFC 9494 Section 4.2, both IPv4 routes leave at the first
// deadline and IPv6 at the next, before the IPv4 writer is released.
// PREVENTS: an output join extending the next retention.
// MUTATION: join each connection's output immediately in expirePhysicalFamily.
func TestLLGRExpiryBeforeOutputJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _ := sourceLeaseTestRIB(t, true)
		address := netip.MustParseAddr("192.0.2.251")
		mark := func(connection uint64, fam string, seconds time.Duration) {
			t.Helper()
			grSourceCommandRun(t, r, "mark-stale", 1270, connection, "restart-time", "0",
				"stale-level", "2", "long-lived-remaining", strconv.FormatInt((seconds*time.Second).Nanoseconds(), 10), "family", fam)
		}
		grSourceCommandRoute(t, r, address, 1270, 41, 8270, 70, nil)
		grSourceCommandRun(t, r, "retain-routes", 1270, 41, "on-down", "families", "ipv4/unicast")
		mark(41, "ipv4/unicast", 2)
		grSourceCommandRoute(t, r, address, 1270, 42, 8272, 72, nil)
		entry := grSourceCommandRead(t, r, 1270, 72)
		require.NoError(t, r.bgpPeers[1270].InsertEntry(family.IPv6Unicast, entry, 0, 0, []byte{32, 0x20, 1, 0x0d, 0xb8}))
		grSourceCommandRun(t, r, "retain-routes", 1270, 42, "on-down", "families", "ipv4/unicast", "ipv6/unicast")
		mark(42, "ipv4/unicast", 2)
		mark(42, "ipv6/unicast", 3)
		grAuxSent(t, r, false, 2270, 91, 1270, 41, 9270, 170, 70)
		entered, release := make(chan struct{}), make(chan struct{})
		defer func() {
			close(release)
			synctest.Wait()
			r.peerMu.Lock()
			r.stopGRExpiryLocked(r.grState[1270])
			r.peerMu.Unlock()
			r.grTimers.Wait()
		}()
		r.updateHook = func(string, map[string]any) {
			close(entered)
			<-release
		}
		require.Equal(t, 3, r.bgpPeers[1270].StaleCount())
		<-time.After(2 * time.Second)
		synctest.Wait()
		select {
		case <-entered:
		default:
			t.Fatal("the first connection's withdrawal did not reach its writer")
		}
		require.Equal(t, 1, r.bgpPeers[1270].StaleCount())
		<-time.After(time.Second)
		synctest.Wait()
		require.Nil(t, r.bgpPeers[1270])
	})
}

// TestLLGRDeadlineRefusals sends an invalid or incomplete deadline to the
// registered source command while the source owns a route.
//
// VALIDATES: refusal precedes stale marking and timer replacement.
// PREVENTS: a malformed mark creating an unbounded retention.
// MUTATION: allow a deadline without a family in markPhysicalSourceCommand.
func TestLLGRDeadlineRefusals(t *testing.T) {
	r, _ := sourceLeaseTestRIB(t, true)
	grSourceCommandRoute(t, r, netip.MustParseAddr("192.0.2.1"), 731, 91, 61, 40, nil)
	grSourceCommandRun(t, r, "retain-routes", 731, 91, "on-down", "families", "ipv4/unicast")
	original := r.grState[731]
	require.NotNil(t, original)
	for _, tail := range [][]string{
		{"0", "stale-level", "2", "long-lived-remaining"},
		{"0", "stale-level", "2", "long-lived-remaining", "invalid", "family", "ipv4/unicast"},
		{"0", "stale-level", "2", "long-lived-remaining", "0", "family", "ipv4/unicast"},
		{"0", "stale-level", "2", "long-lived-remaining", "10000000000"},
		{"0", "stale-level", "1", "long-lived-remaining", "10000000000", "family", "ipv4/unicast"},
		{"1", "stale-level", "2", "long-lived-remaining", "10000000000", "family", "ipv4/unicast"},
	} {
		args := append([]string{"owner", "731", "connection", "91", "restart-time"}, tail...)
		status, _, err := r.handleCommand(cmdRIBSourceMarkStale, "*", args)
		require.Error(t, err, "%v", tail)
		require.Equal(t, statusError, status)
		require.Same(t, original, r.grState[731])
		require.Zero(t, grSourceCommandRead(t, r, 731, 40).StaleLevel)
	}
}

// TestQueryRetainedRefusesWhatItCannotAnswer sends query-retained no address, two
// of them and a word that is none, and asks a RIB that is stopping.
//
// VALIDATES: each is an operator error with a fix, and carries no answer.
// PREVENTS: 0 for a question nobody read, or from a RIB whose routes are
// being released, which the reactor would take as "nothing is retained".
// MUTATION: retainedAtAddress does not read stopping.
func TestQueryRetainedRefusesWhatItCannotAnswer(t *testing.T) {
	r := newTestRIBManager(t)
	refusal := func(args ...string) *opererr.Error {
		t.Helper()
		status, answer, err := r.handleCommand(ribevents.QueryRetainedCommand, "*", args)
		require.Equal(t, statusError, status, "%v", args)
		require.Nil(t, answer, "%v", args)
		refused, operator := errors.AsType[*opererr.Error](err)
		require.True(t, operator, "%v: %v", args, err)
		return refused
	}

	assert.Contains(t, refusal().Problem(), "takes one argument")
	assert.Contains(t, refusal("192.0.2.1", "192.0.2.2").Problem(), "takes one argument")
	bad := refusal("not-an-address")
	assert.Contains(t, bad.Problem(), `invalid peer address "not-an-address"`)
	assert.Equal(t, "ze show rib bgp | received | status", bad.Fix())

	r.stopping = true
	assert.Same(t, errRIBStopped, refusal("192.0.2.1"))
}

// TestQueryRetainedIsInternal proves that query-retained is plumbing: its node is
// hidden, and an operator who types it is sent to the command that shows what it
// counts.
//
// VALIDATES: the ze:hidden and the summary of the node, and the fix of the refusal
// the dispatcher gives an operator.
// PREVENTS: an internal command offered by help, completion or a catalog.
func TestQueryRetainedIsInternal(t *testing.T) {
	assertHiddenCommandNode(t, ribCommandTree(t), ribevents.QueryRetainedCommand)
	fix, internal := command.InternalOnlyCommandFix(ribevents.QueryRetainedCommand)
	require.True(t, internal)
	assert.Equal(t, "show rib bgp | received | status", fix)
}

// TestPerFamilyPurgeStalePrunesFamilyExpiryAndRecomputesExpiresAt proves that
// per-family purge-stale removes that family from familyExpiry, shrinks
// ExpiresAt to the remaining families (or now when none remain), and re-arms
// the cycle timer so purged families never trigger a spurious later expiry.
//
// VALIDATES: per-family purge-stale updates familyExpiry, ExpiresAt, and the
// cycle timer.
// PREVENTS: stale familyExpiry entries keeping ExpiresAt inflated or firing a
// spurious timer after the family was purged.
// MUTATION: omit the removalPruneFamily branch in beginPhysicalRemoval.
func TestPerFamilyPurgeStalePrunesFamilyExpiryAndRecomputesExpiresAt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _ := sourceLeaseTestRIB(t, true)
		address := netip.MustParseAddr("192.0.2.252")
		grSourceCommandRoute(t, r, address, 1271, 41, 8271, 71, nil)
		entry := grSourceCommandRead(t, r, 1271, 71)
		require.NoError(t, r.bgpPeers[1271].InsertEntry(family.IPv6Unicast, entry, 0, 0, []byte{32, 0x20, 1, 0x0d, 0xb8}))
		grSourceCommandRun(t, r, "retain-routes", 1271, 41, "on-down", "families", "ipv4/unicast", "ipv6/unicast")

		start := time.Now()
		grSourceCommandRun(t, r, "mark-stale", 1271, 41, "restart-time", "0",
			"stale-level", "2", "long-lived-remaining", strconv.FormatInt((10*time.Second).Nanoseconds(), 10), "family", "ipv4/unicast")
		grSourceCommandRun(t, r, "mark-stale", 1271, 41, "restart-time", "0",
			"stale-level", "2", "long-lived-remaining", strconv.FormatInt((60*time.Second).Nanoseconds(), 10), "family", "ipv6/unicast")

		r.peerMu.Lock()
		state := r.grState[1271]
		require.NotNil(t, state)
		require.Len(t, state.familyExpiry, 2)
		require.Equal(t, start.Add(60*time.Second), state.ExpiresAt)
		r.peerMu.Unlock()

		// Purging ipv6/unicast removes its deadline and shrinks ExpiresAt to ipv4's 10s.
		grSourceCommandRun(t, r, "purge-stale", 1271, 41, "family", "ipv6/unicast")
		r.peerMu.Lock()
		_, hasIPv6 := state.familyExpiry[family.IPv6Unicast]
		_, hasIPv4 := state.familyExpiry[family.IPv4Unicast]
		require.False(t, hasIPv6, "purged family must be removed from familyExpiry")
		require.True(t, hasIPv4, "remaining family must keep its deadline")
		require.Equal(t, start.Add(10*time.Second), state.ExpiresAt)
		r.peerMu.Unlock()

		// Purging the last family empties familyExpiry, shrinks ExpiresAt to now,
		// and arms cleanup in grTimerMargin (5s) rather than keeping 10s+5s.
		<-time.After(time.Second)
		purgeAt := time.Now()
		grSourceCommandRun(t, r, "purge-stale", 1271, 41, "family", "ipv4/unicast")
		r.peerMu.Lock()
		require.Empty(t, state.familyExpiry)
		require.Equal(t, purgeAt, state.ExpiresAt)
		r.peerMu.Unlock()

		// A fresh route installed after the purge survives cleanup without spurious expiry.
		grSourceCommandRoute(t, r, address, 1271, 42, 8272, 72, nil)
		<-time.After(grTimerMargin - time.Nanosecond)
		synctest.Wait()
		r.peerMu.Lock()
		require.NotNil(t, r.grState[1271])
		r.peerMu.Unlock()

		<-time.After(time.Nanosecond)
		synctest.Wait()
		r.peerMu.Lock()
		require.Nil(t, r.grState[1271], "empty cycle must clean up after grTimerMargin")
		require.False(t, r.retainedPeers[1271])
		r.peerMu.Unlock()
		require.Zero(t, grSourceCommandRead(t, r, 1271, 72).StaleLevel)
	})
}

// TestZeroRoutePeerWithZeroRestartTimeArmsCleanupOnDown proves that a peer
// with zero received routes marked stale with restart-time 0 still arms its
// safety cleanup timer on DOWN instead of leaking grState and retainedPeers.
//
// VALIDATES: finishRetentionOnDownLocked arms armPhysicalExpiryLocked even
// when familyExpiry is empty.
// PREVENTS: indefinite grState / retainedPeers leak for zero-route peers with
// restart-time 0.
// MUTATION: guard armPhysicalExpiryLocked on len(state.familyExpiry) > 0.
func TestZeroRoutePeerWithZeroRestartTimeArmsCleanupOnDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _ := sourceLeaseTestRIB(t, true)
		address := netip.MustParseAddr("192.0.2.253")
		r.peerMu.Lock()
		r.peerMeta[1272] = &peerMetadata{Address: address, ConnectionID: 41}
		r.peerMu.Unlock()

		grSourceCommandRun(t, r, "retain-routes", 1272, 41, "on-down", "families", "ipv4/unicast")
		grSourceCommandRun(t, r, "mark-stale", 1272, 41, "restart-time", "0")

		r.peerMu.Lock()
		require.Nil(t, r.bgpPeers[1272])
		require.NotNil(t, r.grState[1272])
		require.Empty(t, r.grState[1272].familyExpiry)
		require.Nil(t, r.grState[1272].expiryTimer)
		r.applyPeerTransitionLocked(peerTransition{owner: 1272, addr: address, wasUp: true})
		require.NotNil(t, r.grState[1272].expiryTimer, "DOWN must arm cleanup timer even with empty familyExpiry")
		r.peerMu.Unlock()

		<-time.After(grTimerMargin - time.Nanosecond)
		synctest.Wait()
		r.peerMu.Lock()
		require.NotNil(t, r.grState[1272])
		require.True(t, r.retainedPeers[1272])
		r.peerMu.Unlock()

		<-time.After(time.Nanosecond)
		synctest.Wait()
		r.peerMu.Lock()
		require.Nil(t, r.grState[1272], "zero-route restart-time 0 cycle must expire after grTimerMargin")
		require.False(t, r.retainedPeers[1272])
		r.peerMu.Unlock()
	})
}
