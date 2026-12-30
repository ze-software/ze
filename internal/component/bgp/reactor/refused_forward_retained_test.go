// Design: docs/guide/graceful-restart.md -- what a client holds of a neighbor whose routes are retained.
// Related: rfc4724_down_queued_update_test.go -- the loss while bgp-rib's own queue is held, and its helpers.
// Related: rfc4724_purge_queued_update_test.go -- the router and the graceful neighbor used here.
// Related: ended_source_rails_test.go -- the withdrawals of an UPDATE whose source ended.
package reactor

import (
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// refusedForwardWait and refusedForwardPoll bound the wait for the client's table.
const (
	refusedForwardWait = 3 * time.Second
	refusedForwardPoll = 5 * time.Millisecond
)

// refusedForwardCase is one run of refusedForwardLosesNoRoute.
type refusedForwardCase struct {
	// forwarders is what grPurgeRouter takes.
	forwarders []string
	// heldForwarder holds the event queue of the forwarder while the neighbor
	// leaves. False holds the client's writer, as a client that reads slowly does.
	heldForwarder bool
	// expires ends the retention by the Restart Time. False ends it by the
	// End-of-RIB of the returned neighbor, which does not send the route again.
	expires bool
	// again loses the neighbor once before: the client then holds the version of the
	// first session, and the change comes on the second one. It needs a Restart Time
	// that the neighbor can meet, so it does not go with expires.
	again bool
	// forkedRIB runs bgp-rib on a connection, as in its own process.
	forkedRIB bool
}

// TestChangeRefusedAtTheLossReachesTheClient changes a route that the client holds,
// and loses the neighbor's session before Ze has sent the change.
//
// VALIDATES: the client gets the version that Ze retains, and loses it when the
// retention ends.
// PREVENTS: the client left on the version that the neighbor had replaced, and
// left on a dead route once Ze retains nothing.
func TestChangeRefusedAtTheLossReachesTheClient(t *testing.T) {
	for _, client := range []struct {
		name string
		run  refusedForwardCase
	}{
		{"ordinary client that reads slowly", refusedForwardCase{}},
		{"bgp-rs client that reads slowly", refusedForwardCase{forwarders: []string{grPurgeRouteServer}}},
		{"bgp-rr client that reads slowly", refusedForwardCase{forwarders: []string{grPurgeReflector}}},
		{"bgp-rs client behind a busy bgp-rs", refusedForwardCase{forwarders: []string{grPurgeRouteServer}, heldForwarder: true}},
		{"bgp-rr client behind a busy bgp-rr", refusedForwardCase{forwarders: []string{grPurgeReflector}, heldForwarder: true}},
		{"bgp-rs client that reads slowly, bgp-rib on its own connection",
			refusedForwardCase{forwarders: []string{grPurgeRouteServer}, forkedRIB: true}},
	} {
		run := client.run
		t.Run(client.name+", End-of-RIB", func(t *testing.T) { refusedForwardLosesNoRoute(t, run) })
		if len(run.forwarders) != 0 {
			returning := run
			returning.again = true
			t.Run(client.name+", End-of-RIB after a second loss", func(t *testing.T) { refusedForwardLosesNoRoute(t, returning) })
		}
		expiring := run
		expiring.expires = true
		t.Run(client.name+", Restart Time", func(t *testing.T) { refusedForwardLosesNoRoute(t, expiring) })
	}
}

// refusedForwardLosesNoRoute announces a route, changes it, and loses the session
// while the change is received and not yet sent. The other route, settled, is the
// control that Graceful Restart retained the neighbor and that its end withdraws.
func refusedForwardLosesNoRoute(t *testing.T, run refusedForwardCase) {
	t.Helper()
	const earlyHop, lateHop = "198.18.249.1", "198.18.249.2"
	changed := netip.MustParsePrefix("198.19.242.0/24")
	settled := netip.MustParsePrefix("198.19.243.0/24")
	if run.forkedRIB {
		pluginOnItsOwnConnection(t, "bgp-rib")
	}
	peers, srv := grPurgeRouter(t, &grPurgeAdmissions{}, run.forwarders...)
	installLiveNextHop(t, netip.MustParseAddr(earlyHop))
	installLiveNextHop(t, netip.MustParseAddr(lateHop))
	restart := byte(120)
	if run.expires {
		restart = 1
	}
	source := grPurgeConnectRestart(t, peers[0], 0x0a00f101, restart)
	client := lowLiveConnect(t, peers[1], 0x0a00f102)
	if len(run.forwarders) != 0 {
		// A route sent before this fence is lowered can reach the client twice.
		for _, peer := range peers {
			lowEventually(t, func() bool { return !peer.initialUpdateOwed.Load() }, "the peer-up replay fence lowered")
		}
	}
	address := source.peer.Settings().Address.String()
	stored := func(count int) func() bool {
		return func() bool { return len(llgrWriterRoutes(t, srv, "received", address)) == count }
	}
	ownershipLiveSend(t, source, nil, ordinarySelectedAttrs(earlyHop, 100), changed, settled)
	lowEventually(t, stored(2), "the first announcement stored")
	ordinarySelectedWire(t, client, changed, earlyHop)
	ordinarySelectedWire(t, client, settled, earlyHop)
	ordinaryBoundaryDrain(t, source)
	ordinaryBoundaryDrain(t, source)
	if run.again {
		// Only the route settled comes again on the second session. The second loss
		// removes what is still stale from the first one, so it has to be fresh.
		lowLiveDepart(t, source)
		source = grPurgeConnectRestart(t, peers[0], 0x0a00f101, restart)
		lowEventually(t, func() bool { return !peers[0].initialUpdateOwed.Load() }, "the replay fence of the returned neighbor lowered")
		ownershipLiveSend(t, source, nil, ordinarySelectedAttrs(earlyHop, 100), settled)
		lowEventually(t, func() bool {
			levels := grDownStaleLevels(t, llgrWriterRoutes(t, srv, "received", address))
			return len(levels) == 2 && levels[settled.String()] == 0 && levels[changed.String()] == 1
		}, "one route fresh and one still stale after the return")
		ordinaryBoundaryDrain(t, source)
		ordinaryBoundaryDrain(t, source)
		require.Zero(t, ownershipLiveRead(t, client).withdrawals[changed], "control: the client kept the route over the first loss")
	}

	release := refusedForwardHold(t, srv, client, run)
	ownershipLiveSend(t, source, nil, ordinarySelectedAttrs(lateHop, 100), changed)
	lowEventually(t, func() bool {
		return grDownStoredHop(t, address, changed) == netip.MustParseAddr(lateHop)
	}, "the change stored by bgp-rib")
	require.Equal(t, netip.MustParseAddr(earlyHop), ordinarySelectedNextHop(t, ownershipLiveRead(t, client).routes[changed]),
		"control: the change reached the client before the loss")
	lowLiveDepart(t, source)
	release()

	lowEventually(t, func() bool {
		if peers[0].currentSession() != nil && peers[0].SessionState() == fsm.StateActive {
			return true
		}
		lowLiveWakeReconnect(peers[0])
		return false
	}, "every plugin to answer the DOWN")
	if !run.expires {
		grDownSettle(t, srv, source.peer.reactor)
		levels := grDownStaleLevels(t, llgrWriterRoutes(t, srv, "received", address))
		require.Equal(t, map[string]uint8{changed.String(): 1, settled.String(): 1}, levels, "control: both routes are retained")
		require.Equal(t, netip.MustParseAddr(lateHop), grDownStoredHop(t, address, changed), "control: Ze retains the change")
		assert.Eventually(t, func() bool {
			return ordinarySelectedNextHop(t, ownershipLiveRead(t, client).routes[changed]) == netip.MustParseAddr(lateHop)
		}, refusedForwardWait, refusedForwardPoll, "the client stays on the version that the neighbor replaced")
		assert.Zero(t, ownershipLiveRead(t, client).withdrawals[changed], "the client lost a route that Ze retains")
		returned := grPurgeConnect(t, peers[0], 0x0a00f101)
		returned.send(t, message.PackTo(&message.Update{}, nil)) // End-of-RIB, IPv4 unicast.
	}
	lowEventually(t, stored(0), "the retained routes removed at the end of the retention")
	ownershipLiveDecided(t, client, settled)
	assert.Eventually(t, func() bool {
		_, held := ownershipLiveRead(t, client).routes[changed]
		return !held
	}, refusedForwardWait, refusedForwardPoll, "the client keeps a route that Ze no longer holds")
	assert.Equal(t, PeerStateEstablished, client.peer.State(), "control: the client's session was lost")
}

// refusedForwardHold keeps the change from the client until the function it answers
// is called.
func refusedForwardHold(t *testing.T, srv *pluginserver.Server, client *lowLivePeer, run refusedForwardCase) func() {
	t.Helper()
	if run.heldForwarder {
		forwarder := srv.ProcessManager().Get(run.forwarders[0])
		require.NotNil(t, forwarder)
		return grPurgeHoldQueue(t, forwarder)
	}
	session := client.peer.currentSession()
	session.writeMu.Lock()
	release := sync.OnceFunc(session.writeMu.Unlock)
	t.Cleanup(release)
	return release
}
