// Design: docs/guide/graceful-restart.md -- RIB safety timers for LLGR
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, Session Resets
// Related: real_rib_test.go -- registered RIB engine
package gr

import (
	"encoding/json"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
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
// PREVENTS: retain-routes canceling the only timer that still runs.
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
		rib.command("request bgp rib source mark-stale", "owner", "701", "connection", "41", "restart-time", "0",
			"stale-level", "2", "long-lived-remaining", strconv.FormatInt((9*time.Second).Nanoseconds(), 10), "family", "ipv4/unicast")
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

// TestLLGROmittedGRFamilyUsesZeroRestartTimeAndAccurateExpiresAt verifies that
// an address family omitted from the received GR capability is deemed to have
// a zero GR Restart Time (RFC 9494 Section 4.2) even when cap.RestartTime is
// nonzero, on both first and consecutive restarts, and that ExpiresAt reflects
// the LLGR deadline rather than the inflated Restart Time.
//
// VALIDATES: RFC 9494 Section 4.2, omitted-GR immediate-LLGR families get
// restart-time 0 (not cap.RestartTime = 120) so an interrupted handoff expires
// in 5s rather than 125s, and ExpiresAt reports downAt + LLST (10s).
// PREVENTS: retaining an omitted-GR family for 125s on interrupted handoff or
// reporting an inflated 120s ExpiresAt in RIB status.
// MUTATION: send cap.RestartTime for immediateLLGRFams in handleStructuredState
// or keep max(old, new) instead of recomputing ExpiresAt from familyExpiry.
func TestLLGROmittedGRFamilyUsesZeroRestartTimeAndAccurateExpiresAt(t *testing.T) {
	grStatusRows := func(t *testing.T, rib *realGRRIB) []map[string]any {
		t.Helper()
		raw, err := rib.engine.ExecutePeerPipe(rib.ctx, "request bgp rib query-routes", nil, "*", []rpc.PipeOperation{
			{Name: "status"},
		})
		require.NoError(t, err)
		var payload struct {
			GRState []map[string]any `json:"gr-state"`
		}
		require.NoError(t, json.Unmarshal(raw, &payload))
		return payload.GRState
	}

	t.Run("interrupted-handoff", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			gp, rib := newGRWithRealRIB(t)
			gp.peerCaps[rib.source.owner] = testCap(120, famIPv6)
			gp.peerLLGRCaps[rib.source.owner] = &llgrPeerCap{connectionID: rib.source.connectionID, Families: []llgrCapFamily{
				{Family: family.IPv4Unicast, ForwardState: true, LLST: 10},
			}}
			declareLocalLLGR(gp, rib.source, family.IPv4Unicast)
			rib.received("18c63364", grReceivedAttrs)
			rib.receivedIPv6()

			var markCmds [][]string
			gp.answerHook = func(command string, args ...string) json.RawMessage {
				if command == "request bgp rib source mark-stale" {
					markCmds = append(markCmds, append([]string{command}, args...))
				}
				// Simulate GR stopping after level-1 mark-stale, before immediate LLGR entry reaches the RIB.
				if command == "request bgp rib source delete-with-community" {
					gp.state.stopAll()
					return nil
				}
				return rib.command(command, args...)
			}

			rfc9494Down(t, gp, true)
			synctest.Wait()
			rib.down()

			require.Contains(t, markCmds, []string{
				"request bgp rib source mark-stale", "owner", "701", "connection", "41",
				"restart-time", "120", "family", "ipv6/unicast",
			})
			require.Contains(t, markCmds, []string{
				"request bgp rib source mark-stale", "owner", "701", "connection", "41",
				"restart-time", "0", "family", "ipv4/unicast",
			})

			<-time.After(5*time.Second - time.Nanosecond)
			synctest.Wait()
			rib.requireStale("198.51.100.0/24", 1)
			rib.requireStale("2001:db8::/32", 1)

			<-time.After(time.Nanosecond)
			synctest.Wait()
			require.Empty(t, rib.routes("198.51.100.0/24"), "omitted-GR family must not be held for cap.RestartTime")
			rib.requireStale("2001:db8::/32", 1)
		})
	})

	t.Run("accurate-expires-at", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			gp, rib := newGRWithRealRIB(t)
			gp.peerCaps[rib.source.owner] = testCap(120)
			gp.peerLLGRCaps[rib.source.owner] = &llgrPeerCap{connectionID: rib.source.connectionID, Families: []llgrCapFamily{
				{Family: family.IPv4Unicast, ForwardState: true, LLST: 4},
			}}
			declareLocalLLGR(gp, rib.source, family.IPv4Unicast)
			rib.received("18c63364", grReceivedAttrs)

			downAt := time.Now()
			rfc9494Down(t, gp, true)
			synctest.Wait()
			rib.down()
			gp.state.stopAll()

			rows := grStatusRows(t, rib)
			require.Len(t, rows, 1)
			require.Equal(t, downAt.Add(4*time.Second).Format(time.RFC3339), rows[0]["expires-at"],
				"ExpiresAt must match the 4s LLGR deadline, not cap.RestartTime (120s)")

			<-time.After(4*time.Second - time.Nanosecond)
			synctest.Wait()
			rib.requireStale("198.51.100.0/24", 2)

			<-time.After(time.Nanosecond)
			synctest.Wait()
			require.Empty(t, rib.routes("198.51.100.0/24"))

			<-time.After(5 * time.Second)
			synctest.Wait()
			require.Empty(t, grStatusRows(t, rib))
		})
	})

	t.Run("consecutive-restart-omitted-family", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			gp, rib := newGRWithRealRIB(t)
			// First restart: IPv6 enters LLGR (60s) immediately.
			gp.peerCaps[rib.source.owner] = testCap(0, famIPv6)
			gp.peerLLGRCaps[rib.source.owner] = &llgrPeerCap{connectionID: rib.source.connectionID, Families: []llgrCapFamily{
				{Family: family.IPv6Unicast, ForwardState: true, LLST: 60},
			}}
			declareLocalLLGR(gp, rib.source, family.IPv6Unicast)
			rib.receivedIPv6()
			rfc9494Down(t, gp, true)
			synctest.Wait()
			rib.down()

			// Reconnect on connection 42 with RestartTime=120 omitting IPv4 from GR,
			// while advertising LLGR for both IPv6 (preserved) and IPv4 (new immediate).
			<-time.After(4 * time.Second)
			succ := grFixtureSource(t, testPeer, rib.source.owner, 42)
			succCap := testCap(120, famIPv6)
			succCap.connectionID = succ.connectionID
			gp.peerCaps[succ.owner] = succCap
			gp.peerLLGRCaps[succ.owner] = &llgrPeerCap{connectionID: succ.connectionID, Families: []llgrCapFamily{
				{Family: family.IPv6Unicast, ForwardState: true, LLST: 60},
				{Family: family.IPv4Unicast, ForwardState: true, LLST: 10},
			}}
			declareLocalLLGR(gp, succ, family.IPv6Unicast, family.IPv4Unicast)
			gp.handleStateEvent(succ, map[string]any{"state": "up"})
			rib.reconnect(succ, 142)
			rib.received("18c63364", grReceivedAttrs)

			var markCmds [][]string
			gp.answerHook = func(command string, args ...string) json.RawMessage {
				if command == "request bgp rib source mark-stale" {
					markCmds = append(markCmds, append([]string{command}, args...))
				}
				if command == "request bgp rib source delete-with-community" && len(args) >= 6 && args[5] == "ipv4/unicast" {
					gp.state.stopAll()
					return nil
				}
				return rib.command(command, args...)
			}

			gp.handleStructuredState(succ, rpc.SessionStateDown, rpc.ReasonTCPFailure)
			synctest.Wait()
			rib.down()

			require.Contains(t, markCmds, []string{
				"request bgp rib source mark-stale", "owner", "701", "connection", "42",
				"restart-time", "0", "family", "ipv4/unicast",
			})

			<-time.After(5 * time.Second)
			synctest.Wait()
			require.Empty(t, rib.routes("198.51.100.0/24"), "omitted-GR family on consecutive restart must not be held for cap.RestartTime")
			rib.requireStale("2001:db8::/32", 2)
		})
	})
}
