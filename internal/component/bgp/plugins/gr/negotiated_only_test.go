// Design: docs/guide/graceful-restart.md -- a connection whose session never came up.
// Related: gr.go -- handleNegotiatedOnlyDown

package gr

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// negotiatedOnlyDown delivers the down of a connection that exchanged its OPENs
// and whose session never came up, on either receiving rail.
func negotiatedOnlyDown(t *testing.T, gp *grPlugin, source grSource, typed bool) {
	t.Helper()
	if typed {
		require.NoError(t, gp.handleStructuredEvent(&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerAddress: source.peer(),
			PeerOwner: source.owner, ConnectionID: source.connectionID, State: rpc.SessionStateDown, Reason: rpc.ReasonTCPFailure,
			NegotiatedOnly: true}))
		return
	}
	grConnectionJSON(t, gp, source, map[string]any{"message": map[string]any{"type": "state"}, "state": "down",
		"reason": rpc.ReasonTCPFailure, "negotiated-only": true})
}

// newNegotiatedOnlyPlugin answers a plugin with the commands it sends and the
// families of its last retention verdict.
func newNegotiatedOnlyPlugin(t *testing.T) (gp *grPlugin, commands, verdict *[]string) {
	t.Helper()
	commands, verdict = new([]string), new([]string)
	gp = &grPlugin{peerCaps: make(map[uint64]*grPeerCap), peerLLGRCaps: make(map[uint64]*llgrPeerCap)}
	gp.wireStateCallbacks()
	t.Cleanup(gp.state.stopAll)
	gp.dispatchHook = func(command string, _ ...string) { *commands = append(*commands, command) }
	gp.emitHook = func(payload string) {
		var sent retention.Verdict
		require.NoError(t, json.Unmarshal([]byte(payload), &sent))
		*verdict = sent.Families
	}
	return gp, commands, verdict
}

// TestNegotiatedOnlyDownRetainsNothing ends a connection in OpenConfirm, after
// both OPENs carried the Graceful Restart capabilities.
//
// VALIDATES: no cycle begins, no RIB command is sent, and the verdict names no
// family.
// PREVENTS: a cycle for a connection whose session never came up. bgp-rib refuses
// that retention, so doctor-bgp-gr-rib-command-failed is raised for nothing.
func TestNegotiatedOnlyDownRetainsNothing(t *testing.T) {
	for _, typed := range []bool{false, true} {
		t.Run(map[bool]string{false: "json", true: "typed"}[typed], func(t *testing.T) {
			gp, commands, verdict := newNegotiatedOnlyPlugin(t)
			*verdict = []string{"no verdict yet"}
			failed := grFixtureSource(t, "192.0.2.71", 1771, 71)
			grConnectionOpen(t, gp, failed, typed)
			negotiatedOnlyDown(t, gp, failed, typed)
			assert.Empty(t, *commands)
			assert.False(t, gp.state.peerActive(failed))
			assert.Empty(t, *verdict)
		})
	}
}

// TestNegotiatedOnlyDownKeepsTheRetainedCycle has a neighbor come back, exchange
// OPENs and lose the connection before the session comes up.
//
// VALIDATES: RFC 4724 Section 4.2 and RFC 9494 Section 4.2. The routes of the
// session before stay retained, under their own timer, because the session is not
// re-established.
// PREVENTS: one failed attempt that purges them before the Restart Time ends.
func TestNegotiatedOnlyDownKeepsTheRetainedCycle(t *testing.T) {
	for _, typed := range []bool{false, true} {
		t.Run(map[bool]string{false: "json", true: "typed"}[typed], func(t *testing.T) {
			gp, commands, _ := newNegotiatedOnlyPlugin(t)
			ended := grFixtureSource(t, "192.0.2.72", 1772, 72)
			grConnectionOpen(t, gp, ended, typed)
			grConnectionState(t, gp, ended, typed, rpc.SessionStateUp)
			grConnectionState(t, gp, ended, typed, rpc.SessionStateDown)
			require.Equal(t, []family.Family{family.IPv4Unicast}, gp.state.retainedFamilies(ended))
			before := len(*commands)

			failed := grFixtureSource(t, "192.0.2.72", 1772, 73)
			grConnectionOpen(t, gp, failed, typed)
			negotiatedOnlyDown(t, gp, failed, typed)
			assert.Len(t, *commands, before, "a failed attempt sends no RIB command")
			assert.Equal(t, []family.Family{family.IPv4Unicast}, gp.state.retainedFamilies(ended))
			gp.state.mu.Lock()
			defer gp.state.mu.Unlock()
			assert.NotNil(t, gp.state.peers[ended.owner].restartTimer, "the Restart Time still runs")
		})
	}
}

// TestRetainedCycleGoesOnAfterAFailedAttempt follows a failed attempt, which
// exchanged its OPENs and lost the connection, by a session or by none.
//
// VALIDATES: RFC 4724 Section 4.2. The End-of-RIB of the next session purges the
// routes of the session before the attempt and releases them. With no session the
// restart timer is still pending, and its end starts the LLGR period of those
// routes.
// PREVENTS: a failed attempt that takes the cycle over, or that stops its timer, so
// that the old routes stay with nothing to remove them.
func TestRetainedCycleGoesOnAfterAFailedAttempt(t *testing.T) {
	// attempt retains connection 75, fails connection 76, and returns the commands
	// sent, each with its arguments.
	attempt := func(t *testing.T, typed bool) (*grPlugin, grSource, *[]string) {
		t.Helper()
		gp, _, _ := newNegotiatedOnlyPlugin(t)
		sent := new([]string)
		gp.dispatchHook = func(command string, args ...string) {
			*sent = append(*sent, command+" "+strings.Join(args, " "))
		}
		ended := grFixtureSource(t, "192.0.2.75", 1775, 75)
		grConnectionOpen(t, gp, ended, typed)
		grConnectionState(t, gp, ended, typed, rpc.SessionStateUp)
		grConnectionState(t, gp, ended, typed, rpc.SessionStateDown)
		failed := grFixtureSource(t, "192.0.2.75", 1775, 76)
		grConnectionOpen(t, gp, failed, typed)
		negotiatedOnlyDown(t, gp, failed, typed)
		return gp, ended, sent
	}
	for _, typed := range []bool{false, true} {
		rail := map[bool]string{false: "json", true: "typed"}[typed]
		t.Run(rail+", a session and its End-of-RIB", func(t *testing.T) {
			gp, ended, sent := attempt(t, typed)
			before := len(*sent)
			next := grFixtureSource(t, "192.0.2.75", 1775, 77)
			grConnectionOpen(t, gp, next, typed)
			grConnectionState(t, gp, next, typed, rpc.SessionStateUp)
			assert.Equal(t, []string{
				"request bgp rib source mark-stale owner 1775 connection 75 restart-time 360 family ipv4/unicast",
			}, (*sent)[before:], "the up keeps the routes until the End-of-RIB, for end-of-rib-wait at most")
			before = len(*sent)
			gp.handleEOREvent(next, map[string]any{"eor": map[string]any{"family": "ipv4/unicast"}})
			assert.Equal(t, []string{
				"request bgp rib source purge-stale owner 1775 connection 75 family ipv4/unicast",
				"request bgp rib source release-routes owner 1775 connection 75",
			}, (*sent)[before:])
			assert.False(t, gp.state.peerActive(ended))
		})
		t.Run(rail+", no session", func(t *testing.T) {
			gp, ended, _ := attempt(t, typed)
			gp.state.mu.Lock()
			cycle := gp.state.peers[ended.owner]
			gp.state.mu.Unlock()
			require.NotNil(t, cycle)
			require.NotNil(t, cycle.restartTimer)
			require.True(t, cycle.restartTimer.Stop(), "the restart timer is not pending")
			gp.state.handleTimerExpired(ended, cycle)
			assert.True(t, gp.state.llgrFamilyActive(ended, family.IPv4Unicast), "the expiry did not reach the old routes")
		})
	}
}

// TestDownOfAHeldSessionRetains ends an Established session whose up the startup
// convergence hold (update-delay) still held back.
//
// VALIDATES: RFC 4724 Section 4.2. Its routes are retained, although this plugin
// heard no up of it.
// PREVENTS: retention decided from the ups this plugin heard, which leaves the
// routes of such a session in bgp-rib, not stale and with no timer.
func TestDownOfAHeldSessionRetains(t *testing.T) {
	for _, typed := range []bool{false, true} {
		t.Run(map[bool]string{false: "json", true: "typed"}[typed], func(t *testing.T) {
			gp, commands, verdict := newNegotiatedOnlyPlugin(t)
			held := grFixtureSource(t, "192.0.2.74", 1774, 74)
			grConnectionOpen(t, gp, held, typed)
			grConnectionState(t, gp, held, typed, rpc.SessionStateDown)
			assert.Contains(t, *commands, "request bgp rib source retain-routes")
			assert.Equal(t, []string{family.IPv4Unicast.String()}, *verdict)
		})
	}
}
