// Design: docs/guide/graceful-restart.md -- RIB safety timers for LLGR
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, Session Resets
// Related: real_rib_test.go -- registered RIB engine
package gr

import (
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// TestLLGRExpiryWithoutGR removes the GR plugin's timers once two families are
// stale. Only the real RIB can expire either route.
//
// VALIDATES: RFC 9494 Section 4.2, each family's stale routes expire at its own
// Long-Lived Stale Time, even when a second family expires later.
// PREVENTS: keeping both routes until the last deadline or indefinitely.
// MUTATION: skip the family timer in armPhysicalExpiryLocked.
func TestLLGRExpiryWithoutGR(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gp, rib := newGRWithRealRIB(t)
		gp.peerCaps[rib.source.owner] = testCap(0, famIPv4, famIPv6)
		gp.peerLLGRCaps[rib.source.owner] = &llgrPeerCap{connectionID: rib.source.connectionID, Families: []llgrCapFamily{
			{Family: family.IPv4Unicast, ForwardState: true, LLST: 2},
			{Family: family.IPv6Unicast, ForwardState: true, LLST: 4},
		}}
		declareLocalLLGR(gp, rib.source, family.IPv4Unicast, family.IPv6Unicast)
		rib.received("18c63364", grReceivedAttrs)
		rib.receivedIPv6()
		rfc9494Down(t, gp, true)
		synctest.Wait()
		rib.down()
		gp.state.stopAll()

		<-time.After(2*time.Second - time.Nanosecond)
		synctest.Wait()
		rib.requireStale("198.51.100.0/24", 2)
		rib.requireStale("2001:db8::/32", 2)
		<-time.After(time.Nanosecond)
		synctest.Wait()
		require.Empty(t, rib.routes("198.51.100.0/24"))
		rib.requireStale("2001:db8::/32", 2)
		<-time.After(2*time.Second - time.Nanosecond)
		synctest.Wait()
		rib.requireStale("2001:db8::/32", 2)
		<-time.After(time.Nanosecond)
		synctest.Wait()
		require.Empty(t, rib.routes("2001:db8::/32"))
	})
}

// TestLLGRDoesNotExtendConventionalSafetyTimer loses the GR plugin with one
// family already in LLGR while the other is still in its Restart Time.
//
// VALIDATES: an omitted IPv4 family starts LLGR immediately, while the IPv6
// family keeps its original Restart Time and five-second safety margin.
// PREVENTS: an LLGR mark replacing the conventional family's safety timer.
// MUTATION: omit the conventional deadlines from familyExpiry.
func TestLLGRDoesNotExtendConventionalSafetyTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gp, rib := newGRWithRealRIB(t)
		gp.peerCaps[rib.source.owner] = testCap(1, famIPv6)
		gp.peerLLGRCaps[rib.source.owner] = &llgrPeerCap{connectionID: rib.source.connectionID, Families: []llgrCapFamily{
			{Family: family.IPv4Unicast, ForwardState: true, LLST: 9},
		}}
		declareLocalLLGR(gp, rib.source, family.IPv4Unicast)
		rib.received("18c63364", grReceivedAttrs)
		rib.receivedIPv6()
		rfc9494Down(t, gp, true)
		synctest.Wait()
		rib.down()
		gp.state.stopAll()
		<-time.After(6*time.Second - time.Nanosecond)
		synctest.Wait()
		rib.requireStale("2001:db8::/32", 1)
		<-time.After(time.Nanosecond)
		synctest.Wait()
		require.Empty(t, rib.routes("2001:db8::/32"))
		rib.requireStale("198.51.100.0/24", 2)
		<-time.After(3 * time.Second)
		synctest.Wait()
		require.Empty(t, rib.routes("198.51.100.0/24"))
	})
}

// TestLLGRRetainKeepsOriginalDeadline stops the helper after the second
// retain-routes and before it can send the next mark-stale.
//
// VALIDATES: RFC 9494 Section 4.2, a still-stale route retains the original
// deadline even if the helper never gets to repeat it for the new connection.
// PREVENTS: retain-routes cancelling the only timer that still runs.
// MUTATION: omit the timer transfer in retainPhysicalStateLocked.
func TestLLGRRetainKeepsOriginalDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gp, rib := newGRWithRealRIB(t)
		gp.peerCaps[rib.source.owner] = testCap(0, famIPv4)
		gp.peerLLGRCaps[rib.source.owner] = &llgrPeerCap{connectionID: rib.source.connectionID, Families: []llgrCapFamily{
			{Family: family.IPv4Unicast, ForwardState: true, LLST: 10},
		}}
		declareLocalLLGR(gp, rib.source, family.IPv4Unicast)
		rib.received("18c63364", grReceivedAttrs)
		rfc9494Down(t, gp, true)
		synctest.Wait()
		rib.down()
		<-time.After(4 * time.Second)
		rfc9494Reconnect(t, gp, rib, grFixtureSource(t, testPeer, 701, 42), 142)
		rib.received("18c63365", grReceivedAttrs)
		requireFresh(t, rib, llgrRouteOfSecond)
		rib.command("request bgp rib source retain-routes", "owner", "701", "connection", "42", "on-down", "families", "ipv4/unicast")
		gp.state.stopAll()
		rib.down()
		require.Empty(t, rib.routes(llgrRouteOfSecond), "a half-finished handoff left a fresh route on a down peer")
		<-time.After(6*time.Second - time.Nanosecond)
		synctest.Wait()
		requireLLGRStale(t, rib, llgrRouteOfFirst)
		<-time.After(time.Nanosecond)
		synctest.Wait()
		require.Empty(t, rib.routes(llgrRouteOfFirst))
	})
}

// TestLLGRInterruptedFirstRetention stops GR with no previous cycle.
//
// VALIDATES: a retain request on its own keeps nothing fresh. With only
// a zero Restart Time mark, the RIB arms the safety timer on DOWN.
// PREVENTS: retention with neither a plugin timer nor a RIB timer.
// MUTATION: leave the timer unarmed in finishRetentionOnDownLocked.
func TestLLGRInterruptedFirstRetention(t *testing.T) {
	for _, marked := range []bool{false, true} {
		t.Run("marked="+strconv.FormatBool(marked), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gp, rib := newGRWithRealRIB(t)
				rib.received("18c63364", grReceivedAttrs)
				rib.command("request bgp rib source retain-routes", "owner", "701", "connection", "41", "on-down", "families", "ipv4/unicast")
				if marked {
					rib.command("request bgp rib source mark-stale", "owner", "701", "connection", "41", "restart-time", "0")
				}
				gp.state.stopAll()
				rib.down()
				if marked {
					<-time.After(5*time.Second - time.Nanosecond)
					synctest.Wait()
					rib.requireStale(llgrRouteOfFirst, 1)
					<-time.After(time.Nanosecond)
					synctest.Wait()
				}
				require.Empty(t, rib.routes(llgrRouteOfFirst))
			})
		})
	}
}

// TestLLGRIncompleteFirstMark stops GR before it can supply the deadline.
//
// VALIDATES: a zero Restart Time still has bounded cleanup if the handoff
// stops at level 1. An announced LLST for a sibling remains authoritative.
// PREVENTS: a stale family lasting as long as its sibling, or indefinitely.
// MUTATION: skip the conventional safety expiry for a zero Restart Time.
func TestLLGRIncompleteFirstMark(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gp, rib := newGRWithRealRIB(t)
		rib.received("18c63364", grReceivedAttrs)
		rib.receivedIPv6()
		rib.command("request bgp rib source retain-routes", "owner", "701", "connection", "41", "on-down", "families", "ipv4/unicast", "ipv6/unicast")
		rib.command("request bgp rib source mark-stale", "owner", "701", "connection", "41", "restart-time", "0")
		deadline := time.Now().Add(9 * time.Second)
		rib.command("request bgp rib source mark-stale", "owner", "701", "connection", "41", "restart-time", "0",
			"stale-level", "2", "long-lived-deadline", strconv.FormatInt(deadline.UnixNano(), 10), "family", "ipv4/unicast")
		gp.state.stopAll()
		rib.down()
		rib.requireStale("2001:db8::/32", 1)
		<-time.After(5 * time.Second)
		synctest.Wait()
		require.Empty(t, rib.routes("2001:db8::/32"))
		rib.requireStale("198.51.100.0/24", 2)
		<-time.After(4 * time.Second)
		synctest.Wait()
		require.Empty(t, rib.routes("198.51.100.0/24"))
	})
}

// TestLLGRMarkKeepsOriginalDeadline refreshes just one route on a third
// connection before stopping the GR plugin.
//
// VALIDATES: RFC 9494 Section 4.2, consecutive restarts never extend LLST.
// At the first deadline only the third connection's fresh route remains.
// PREVENTS: leaving the first connection's route behind, deleting the fresh
// replacement, or starting the timer over at the second DOWN.
// MUTATION: remove only the newest source in expirePhysicalFamily.
func TestLLGRMarkKeepsOriginalDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gp, rib, deadline := rfc9494SecondRestartDuringLLGR(t)
		rfc9494Reconnect(t, gp, rib, grFixtureSource(t, testPeer, rib.source.owner, 43), 143)
		rib.received("18c63366", grReceivedAttrs)
		gp.state.stopAll()
		<-time.After(time.Until(deadline) - time.Nanosecond)
		synctest.Wait()
		requireLLGRStale(t, rib, llgrRouteOfFirst)
		requireLLGRStale(t, rib, llgrRouteOfSecond)
		requireFresh(t, rib, llgrRouteOfEvery)
		<-time.After(time.Nanosecond)
		synctest.Wait()
		require.Empty(t, rib.routes(llgrRouteOfFirst))
		require.Empty(t, rib.routes(llgrRouteOfSecond))
		requireFresh(t, rib, llgrRouteOfEvery)
	})
}
