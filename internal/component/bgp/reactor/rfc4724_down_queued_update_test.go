// Design: docs/guide/graceful-restart.md -- the retention of a lost neighbor's routes.
// Related: rfc4724_purge_queued_update_test.go -- the held queue at End-of-RIB, and the router used here.
// Related: llgr_down_writer_test.go -- a peer DOWN with nothing left in bgp-rib's queue.
// Related: rr_withdrawal_replacement_test.go -- the route reflector's client settings.
// RFC 4724 Section 4.2 -- see standards/rfc/short/rfc4724.md.
package reactor

import (
	"context"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/family"
)

// grDownCase is one run of grDownKeepsAQueuedRoute.
type grDownCase struct {
	// changed is true when the queued UPDATE changes a route bgp-rib already holds,
	// and false when it announces a new one.
	changed bool
	// failedEvent has bgp-rib fail one event before its queue is held. The strict
	// drains are refused from then on, and so is an election, so the client MUST be
	// an ordinary one.
	failedEvent bool
	// forwarders is what grPurgeRouter takes.
	forwarders []string
}

// grDownBothUpdates runs the two kinds of queued UPDATE for one kind of client.
func grDownBothUpdates(t *testing.T, forwarders ...string) {
	t.Helper()
	t.Run("changed route", func(t *testing.T) { grDownKeepsAQueuedRoute(t, grDownCase{changed: true, forwarders: forwarders}) })
	t.Run("new route", func(t *testing.T) { grDownKeepsAQueuedRoute(t, grDownCase{forwarders: forwarders}) })
}

// TestDownRetainsAQueuedRouteForAnOrdinaryClient asks it for a client that
// bgp-rib itself serves (grDownKeepsAQueuedRoute).
//
// VALIDATES: a route received before the session was lost is retained as stale, and an ordinary client keeps it.
// PREVENTS: retain-routes and mark-stale overtaking the neighbor's UPDATEs in bgp-rib's event queue.
//
// RFC requirement: RFC4724-4.2-3 positive -- the session of a graceful neighbor ends while its last UPDATE waits in bgp-rib's queue: bgp-rib retains the route of that UPDATE at stale level 1, and a client that bgp-rib serves receives no withdrawal of it.
func TestDownRetainsAQueuedRouteForAnOrdinaryClient(t *testing.T) {
	grDownBothUpdates(t)
}

// TestDownRetainsAQueuedRouteForARouteServerClient asks it for a client that
// bgp-rs serves. bgp-rs forwards the late UPDATE from its own queue, so the
// client already holds the late route when bgp-rib reads it.
//
// VALIDATES: a route received before the session was lost is retained as stale, and a bgp-rs client keeps it.
// PREVENTS: bgp-rib withdrawing from a bgp-rs client a route bgp-rs was told to keep.
//
// RFC requirement: RFC4724-4.2-3 positive -- the session of a graceful neighbor ends while its last UPDATE waits in bgp-rib's queue: bgp-rib retains the route of that UPDATE at stale level 1, and a client that bgp-rs serves receives no withdrawal of it.
func TestDownRetainsAQueuedRouteForARouteServerClient(t *testing.T) {
	grDownBothUpdates(t, grPurgeRouteServer)
}

// TestDownRetainsAQueuedRouteForAReflectorClient is the same for bgp-rr.
//
// VALIDATES: a route received before the session was lost is retained as stale, and a bgp-rr client keeps it.
// PREVENTS: bgp-rib withdrawing from a bgp-rr client a route bgp-rr was told to keep.
//
// RFC requirement: RFC4724-4.2-3 positive -- the session of a graceful neighbor ends while its last UPDATE waits in bgp-rib's queue: bgp-rib retains the route of that UPDATE at stale level 1, and a client that bgp-rr serves receives no withdrawal of it.
func TestDownRetainsAQueuedRouteForAReflectorClient(t *testing.T) {
	grDownBothUpdates(t, grPurgeReflector)
}

// grDownKeepsAQueuedRoute loses a graceful neighbor's session while the last
// UPDATE it sent is still in bgp-rib's event queue. The UPDATE announces the
// route late, or gives it a new NEXT_HOP when run.changed. Another route,
// settled, was announced long before. It is the control that Graceful Restart
// retained the neighbor at all.
// RFC 4724 Section 4.2: "When the Receiving Speaker detects termination of the
// TCP session for a BGP session with a peer that has advertised the Graceful
// Restart Capability, it MUST retain the routes received from the peer for all
// the address families that were previously received in the Graceful Restart
// Capability and MUST mark them as stale routing information."
//
// The queue is released on one of two states. bgp-gr published its verdict,
// which it does after its commands were answered: they overtook the UPDATE. Or
// something joined bgp-rib's queue before that verdict: a command that waits
// for the UPDATE. bgp-rib's own DOWN is neither, because the engine queues it
// only after bgp-gr returned, so after the verdict.
//
// Every message that starts with "control:", and every timeout, reports a
// fixture that did not reach the question.
func grDownKeepsAQueuedRoute(t *testing.T, run grDownCase) {
	t.Helper()
	const earlyHop, lateHop = "198.18.249.1", "198.18.249.2"
	late := netip.MustParsePrefix("198.19.242.0/24")
	settled := netip.MustParsePrefix("198.19.243.0/24")
	early := []netip.Prefix{settled}
	var before netip.Addr // the next hop of late before the queued UPDATE, none for a new route
	if run.changed {
		early = append(early, late)
		before = netip.MustParseAddr(earlyHop)
	}
	admissions := &grPurgeAdmissions{}
	peers, srv := grPurgeRouter(t, admissions, run.forwarders...)
	installLiveNextHop(t, netip.MustParseAddr(earlyHop))
	installLiveNextHop(t, netip.MustParseAddr(lateHop))
	source := grPurgeConnect(t, peers[0], 0x0a00f101)
	client := lowLiveConnect(t, peers[1], 0x0a00f102)
	if len(run.forwarders) != 0 {
		// A route sent before this fence is lowered can reach the client twice.
		for _, peer := range peers {
			lowEventually(t, func() bool { return !peer.initialUpdateOwed.Load() }, "the peer-up replay fence lowered")
		}
	}
	address := source.peer.Settings().Address.String()

	var verdict atomic.Pointer[retention.Verdict]
	stopVerdicts := srv.Subscribe(retention.Namespace, retention.EventType, func(payload any) {
		if v, ok := payload.(*retention.Verdict); ok && v.PeerAddress == source.peer.addrString {
			verdict.Store(v)
		}
	})
	t.Cleanup(stopVerdicts)

	ownershipLiveSend(t, source, nil, ordinarySelectedAttrs(earlyHop, 100), early...)
	for _, prefix := range early {
		ordinarySelectedWire(t, client, prefix, earlyHop)
	}
	lowEventually(t, func() bool {
		return len(llgrWriterRoutes(t, srv, "received", address)) == len(early)
	}, "the early routes stored by bgp-rib")
	lowEventually(t, func() bool {
		return len(llgrWriterRoutes(t, srv, "advertised", client.peer.Settings().Address.String())) == len(early)
	}, "the early routes recorded by bgp-rib as sent to the client")
	// Nothing of the first UPDATE may reach bgp-rib's queue once it is counted.
	// The second drain takes the sent events the first one's writes published.
	ordinaryBoundaryDrain(t, source)
	ordinaryBoundaryDrain(t, source)

	rib := srv.ProcessManager().Get("bgp-rib")
	require.NotNil(t, rib)
	if run.failedEvent {
		grPurgeFailOneEvent(t, rib)
	}
	release := grPurgeHoldQueue(t, rib)
	held := admissions.rib.Load()
	require.GreaterOrEqual(t, held, int64(grPurgeGateItems), "control: the counter sees bgp-rib's queue")
	ownershipLiveSend(t, source, nil, ordinarySelectedAttrs(lateHop, 100), late)
	queued := held + 1 // The received UPDATE.
	if len(run.forwarders) != 0 {
		// The forwarder does not wait for bgp-rib. Its write is an event of its
		// own, which MUST be counted here and not taken for a waiting command.
		ordinarySelectedWire(t, client, late, lateHop)
		queued++
	}
	lowEventually(t, func() bool { return admissions.rib.Load() >= queued }, "the late UPDATE in bgp-rib's queue")
	forwardSocketBarrier(t, source.peer.reactor)
	require.Equal(t, queued, admissions.rib.Load(), "control: only the late UPDATE and its forward joined bgp-rib's queue")
	if len(run.forwarders) == 0 {
		require.Equal(t, before, ordinarySelectedNextHop(t, ownershipLiveRead(t, client).routes[late]),
			"control: bgp-rib cannot have sent the late route while its queue is held")
	}
	require.Nil(t, verdict.Load(), "control: bgp-gr decided a DOWN before the session was lost")

	lowLiveDepart(t, source)
	lowEventually(t, func() bool {
		return verdict.Load() != nil || admissions.rib.Load() > queued
	}, "bgp-gr to answer the DOWN or to wait for bgp-rib's queue")
	overtook := verdict.Load() != nil
	t.Logf("released with bgp-gr's commands already answered: %t (false: a command waits in bgp-rib's queue)", overtook)
	// This reads the store directly: no command, so nothing here waits or queues.
	require.Equal(t, before, grDownStoredHop(t, address, late),
		"control: bgp-rib applied the late UPDATE although its queue was held")
	if overtook {
		require.Equal(t, uint8(1), grDownStaleLevels(t, llgrWriterRoutes(t, srv, "received", address))[settled.String()],
			"control: bgp-gr answered the DOWN without marking the neighbor's routes stale")
	}
	release()

	// runOnce clears the lost session after every plugin answered its DOWN, so
	// an Active session is a new one and bgp-rib has handled the DOWN.
	lowEventually(t, func() bool {
		if peers[0].currentSession() != nil && peers[0].SessionState() == fsm.StateActive {
			return true
		}
		lowLiveWakeReconnect(peers[0])
		return false
	}, "every plugin to answer the DOWN")
	decided := verdict.Load()
	require.NotNil(t, decided, "control: bgp-gr published no verdict on the DOWN")
	require.Contains(t, decided.Families, family.IPv4Unicast.String(),
		"control: bgp-gr did not decide to retain IPv4 unicast")
	grDownSettle(t, srv, source.peer.reactor)

	levels := grDownStaleLevels(t, llgrWriterRoutes(t, srv, "received", address))
	level, present := levels[settled.String()]
	require.True(t, present, "control: Graceful Restart retained nothing, not even the route applied long before the DOWN")
	require.Equal(t, uint8(1), level, "control: the route applied long before the DOWN is not stale")
	level, retained := levels[late.String()]
	if assert.True(t, retained, "bgp-rib removed the route of an UPDATE received before the DOWN (commands answered before the release: %t)", overtook) {
		assert.Equal(t, uint8(1), level, "the retained route is not marked stale")
		assert.Equal(t, netip.MustParseAddr(lateHop), grDownStoredHop(t, address, late), "the retained route is not the last one received")
		// The client's copy of the late route follows anything sent before it.
		ordinarySelectedWire(t, client, late, lateHop)
	}
	ordinaryBoundaryCapture(t, client)
	view := ownershipLiveRead(t, client)
	require.Zero(t, view.withdrawals[settled], "control: the client lost the route applied long before the DOWN")
	assert.Zero(t, view.withdrawals[late], "the client received a withdrawal of a route Graceful Restart must retain")
	assert.Equal(t, PeerStateEstablished, client.peer.State(), "control: the client's session was lost")
}

// grDownSettle joins what the DOWN left behind: the events queued to the two
// plugins, then the writes, then the sent events those writes published.
func grDownSettle(t *testing.T, srv *pluginserver.Server, r *Reactor) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, name := range []string{"bgp-gr", "bgp-rib"} {
		proc := srv.ProcessManager().Get(name)
		require.NotNil(t, proc)
		require.NoError(t, proc.DrainEvents(ctx))
	}
	forwardSocketBarrier(t, r)
	require.NoError(t, srv.ProcessManager().Get("bgp-rib").DrainEvents(ctx))
}

// grDownStaleLevels indexes one neighbor's stored routes by prefix.
func grDownStaleLevels(t *testing.T, rows []llgrWriterRoute) map[string]uint8 {
	t.Helper()
	levels := make(map[string]uint8, len(rows))
	for _, row := range rows {
		_, twice := levels[row.Prefix]
		require.False(t, twice, "control: bgp-rib holds %s twice from one neighbor", row.Prefix)
		levels[row.Prefix] = row.Attributes.StaleLevel
	}
	return levels
}

// grDownStoredHop is the NEXT_HOP bgp-rib holds for a neighbor's /24, and the
// zero address when it holds no route. It sends no command and queues nothing.
func grDownStoredHop(t *testing.T, address string, prefix netip.Prefix) netip.Addr {
	t.Helper()
	octets := prefix.Addr().As4()
	return ordinarySelectedNextHop(t, extendedRecoveryStoredAttributes(address, octets[:3]))
}
