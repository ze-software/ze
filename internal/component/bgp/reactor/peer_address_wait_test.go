// Design: docs/architecture/behavior/peer-lifecycle.md -- the wait for the local address
// Related: peer_local_address.go -- awaitLocalAddress and the state of the wait
// Related: peer_local_address_test.go -- scriptLocalAddress, which answers the question
// Related: peer_wait_test.go -- newPeerWait, the passive peer some of these tests run

package reactor

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// testAddressWaitDetail is what an operator reads about a peer whose local
// address is testWaitAddress.
const (
	testWaitAddress       = "127.0.0.1"
	testAddressWaitDetail = "no interface has the local address 127.0.0.1; the peer starts when it is there"
)

// addressed gives the peer a local address to wait for, and an import filter
// that has its data.
func addressed(settings *PeerSettings, _ *Reactor, source *scriptedReadiness) {
	settings.LocalAddress = netip.MustParseAddr(testWaitAddress)
	source.answer(rpc.PeerReadyStart, false)
	source.free = true
}

// awaitsAddress reports whether the peer records a wait for its local address.
func awaitsAddress(peer *Peer) bool {
	peer.mu.RLock()
	defer peer.mu.RUnlock()
	return peer.addressWait.local.IsValid()
}

// requireAddressWait requires that the peer waits for testWaitAddress and says
// so to show bgp peer.
func requireAddressWait(t *testing.T, peer *Peer) {
	t.Helper()
	require.Eventually(t, func() bool { return awaitsAddress(peer) && peer.State() == PeerStateIdleHold },
		peerWaitBound, time.Millisecond, "the peer waits for its local address")
	info := onlyPeerReason(t, peerReasonAdapter(peer))
	require.Equal(t, plugin.PeerStateReasonAddressWait, info.StateReason)
	require.Equal(t, testAddressWaitDetail, info.ReasonDetail)
	require.True(t, info.NextRetry.IsZero(), "the peer waits for an address, not for a retry")
}

// addressWaitRows answers the rows of show doctor about a peer that waits for
// its local address.
func addressWaitRows(t *testing.T) []diagnostic.Diagnostic {
	t.Helper()
	var rows []diagnostic.Diagnostic
	findings := showDoctorTestFindings(t)
	for i := range findings {
		if findings[i].Code == codeDoctorBGPPeerAwaitsAddress {
			rows = append(rows, findings[i])
		}
	}
	return rows
}

// TestStateReasonOrderAddressWait puts every hold on one peer and takes them off
// from the strongest to the weakest.
//
// VALIDATES: spec-bgp-local-address-lifecycle: the operator's shutdown and a
// prefix limit are shown before the wait for the local address, and that wait
// before the one for an import filter and before the last failed dial. Its code
// is address-wait, with the address in the detail and no retry time.
// PREVENTS: an operator who reads that a filter lacks data, or that a dial was
// refused, on a peer that cannot start whatever the filter and the neighbor do.
//
// MUTATION: move the address check of stateReasonLocked below the filter check,
// and "the address" reads filter-data-wait. Move it above the prefix check, and
// "the prefix limit" reads address-wait.
func TestStateReasonOrderAddressWait(t *testing.T) {
	settings := NewPeerSettings(mustParseAddr("192.0.2.2"), 65000, 65001, 0x01010101)
	peer := NewPeer(settings)
	adapter := peerReasonAdapter(peer)
	peer.mu.Lock()
	peer.dialFailure = peerDialFailure{reason: plugin.PeerStateReasonConnectRefused, detail: "refused", at: time.Now()}
	peer.mu.Unlock()
	peer.setFilterWait(testFilterWaitDetail)
	require.True(t, peer.startAddressWait(netip.MustParseAddr(testWaitAddress)))
	peer.prefixHold.Store(&prefixLimitError{Family: "ipv4/unicast"})
	peer.adminDown.Store(true)

	for _, step := range []struct {
		name   string
		reason plugin.PeerStateReason
		detail string
		end    func()
	}{
		{"the operator", plugin.PeerStateReasonOperatorShutdown, "", func() { peer.adminDown.Store(false) }},
		{"the prefix limit", plugin.PeerStateReasonPrefixLimit, "ipv4/unicast", func() { peer.prefixHold.Store(nil) }},
		{"the address", plugin.PeerStateReasonAddressWait, testAddressWaitDetail, peer.endAddressWait},
		{"the filter", plugin.PeerStateReasonFilterDataWait, testFilterWaitDetail, func() { peer.setFilterWait("") }},
		{"the dial", plugin.PeerStateReasonConnectRefused, "refused", func() {}},
	} {
		info := onlyPeerReason(t, adapter)
		require.Equal(t, step.reason, info.StateReason, step.name)
		require.Equal(t, step.detail, info.ReasonDetail, step.name)
		require.True(t, info.NextRetry.IsZero(), step.name)
		step.end()
	}
	assert.Equal(t, "address-wait", plugin.PeerStateReasonAddressWait.String())
}

// TestPeerAddressWaitBeforeStart runs a peer with strict BFD whose local address
// is absent.
//
// VALIDATES: spec-bgp-local-address-lifecycle: the peer dials nothing, opens no
// BFD session and stays in Idle, and it says which address it waits for. A wake
// after the address arrived starts it.
// PREVENTS: a strict BFD session bound to an address this router does not have,
// and a peer that is down without a reason.
//
// MUTATION: remove the call of startAddressWait from awaitLocalAddress, and no
// wait is recorded. Move the call of awaitLocalAddress in Peer.run below
// safeRunOnce, and the peer opens a BFD session.
func TestPeerAddressWaitBeforeStart(t *testing.T) {
	before := api.GetService()
	bfd := &fakeBFDService{}
	api.SetService(bfd)
	t.Cleanup(func() { api.SetService(before) })
	script := scriptLocalAddress(t, network.AddressAbsent, nil)
	peer, source, dialed := waitingPeer(t)
	source.answer(rpc.PeerReadyStart, false)
	peer.settings.LocalAddress = netip.MustParseAddr(testWaitAddress)
	peer.settings.BFD = &BFDSettings{Enabled: true, Strict: true}
	clk := newBackoffClock()
	peer.SetClock(clk)
	t.Cleanup(startAndStop(t, peer))

	require.Equal(t, localAddressAskInterval, clk.awaitWait(t))
	requireAddressWait(t, peer)
	assert.Equal(t, fsm.StateIdle, peer.SessionState())
	assert.Nil(t, peer.currentSession())
	assert.Zero(t, dialed(), "a peer without its address must not dial")
	assert.Zero(t, bfd.ensure.Load(), "a peer without its address must open no BFD session")

	script.answer(network.AddressPresent)
	peer.wakeAddress()
	require.Eventually(t, func() bool { return bfd.ensure.Load() > 0 },
		peerWaitBound, time.Millisecond, "a peer that has its address opens its BFD session")
	require.Eventually(t, func() bool { return dialed() > 0 },
		peerWaitBound, time.Millisecond, "a peer that has its address dials")
	assert.False(t, awaitsAddress(peer), "the wait is over")
}

// TestPeerAddressWaitWakes loses the local address of a peer whose dials fail,
// and brings it back.
//
// VALIDATES: spec-bgp-local-address-lifecycle: a wake starts the peer at once,
// without the interval passing, and the next failed dial waits the minimum
// reconnect delay again.
// PREVENTS: a peer that stays down for 10 seconds after its address arrived, and
// one that pays the backoff of the failures before its wait.
//
// MUTATION: remove the addressWake case of awaitLocalAddress, and the wait after
// the wake never comes. Remove the reset of delay after the gate in Peer.run,
// and that wait is twice as long.
func TestPeerAddressWaitWakes(t *testing.T) {
	const reconnectMin = 4 * time.Second
	script := scriptLocalAddress(t, network.AddressPresent, nil)
	peer, source, _ := waitingPeer(t)
	source.answer(rpc.PeerReadyStart, false)
	peer.settings.LocalAddress = netip.MustParseAddr(testWaitAddress)
	var dials atomic.Int32
	peer.SetDialer(reasonDialer(func(context.Context) (net.Conn, error) {
		dials.Add(1)
		return nil, syscall.ECONNREFUSED
	}))
	peer.setReconnectDelay(reconnectMin, time.Hour)
	clk := newBackoffClock()
	peer.SetClock(clk)
	t.Cleanup(startAndStop(t, peer))

	requireBackoffBase(t, clk.awaitWait(t), reconnectMin, "the first failed dial")
	require.Equal(t, int32(1), dials.Load())

	script.answer(network.AddressAbsent)
	clk.release()
	require.Equal(t, localAddressAskInterval, clk.awaitWait(t), "the retry finds the address gone")
	requireAddressWait(t, peer)
	require.Equal(t, int32(1), dials.Load(), "a peer without its address must not dial")

	script.answer(network.AddressPresent)
	peer.wakeAddress()
	requireBackoffBase(t, clk.awaitWait(t), reconnectMin, "the first failed dial after the wait")
	require.Equal(t, int32(2), dials.Load())
	assert.False(t, awaitsAddress(peer))
}

// TestDormantPeerAsksWithoutWatch runs a peer that nobody wakes.
//
// VALIDATES: spec-bgp-local-address-lifecycle: the peer asks once every 10
// seconds and starts on the first yes. The time its wait began stays the same
// from one question to the next.
// PREVENTS: a peer that stays down for good because the address watch does not
// run, and a wait that never gets old enough for show doctor to report.
//
// MUTATION: remove the localAddressAskInterval case of awaitLocalAddress, and
// the peer asks once only. Remove the comparison with the present address from
// startAddressWait, and the wait begins again at each question.
func TestDormantPeerAsksWithoutWatch(t *testing.T) {
	script := scriptLocalAddress(t, network.AddressAbsent, nil)
	peer, source, dialed := waitingPeer(t)
	source.answer(rpc.PeerReadyStart, false)
	peer.settings.LocalAddress = netip.MustParseAddr(testWaitAddress)
	clk := newBackoffClock()
	peer.SetClock(clk)
	t.Cleanup(startAndStop(t, peer))
	began := func() time.Time {
		peer.mu.RLock()
		defer peer.mu.RUnlock()
		return peer.addressWait.since
	}

	require.Equal(t, 10*time.Second, clk.awaitWait(t))
	first := began()
	require.False(t, first.IsZero())
	for asked := range 3 {
		require.Equal(t, asked+1, script.questions(), "one question for each interval")
		clk.requireNoWait(t, "the peer asks once in an interval")
		clk.advance(10 * time.Second)
		clk.release()
		require.Equal(t, 10*time.Second, clk.awaitWait(t))
		require.Equal(t, first, began(), "the same wait goes on")
	}
	requireAddressWait(t, peer)
	require.Zero(t, dialed())

	script.answer(network.AddressPresent)
	clk.release()
	require.Eventually(t, func() bool { return dialed() > 0 },
		peerWaitBound, time.Millisecond, "the peer starts on the first yes")
	assert.Zero(t, began(), "the wait is over")
}

// TestDormantPeerAdmin gives the administrative commands to a peer that waits for
// its local address.
//
// VALIDATES: spec-bgp-local-address-lifecycle: a teardown succeeds, queues
// nothing and makes the peer ask again. A disabled peer reads operator-shutdown
// and records no wait, and an enabled one asks again: it waits while the address
// is absent and starts when it is there.
// PREVENTS: a teardown that ends the session the peer starts an hour later, and a
// disabled peer that show doctor says waits for an address.
//
// MUTATION: remove the address check of teardownOfResult, and the teardown is
// queued. Remove the endAddressWaitLocked of Disable, and the wait outlives the
// disable. Remove the adminDown check of startAddressWait, and "a held peer"
// records a wait.
func TestDormantPeerAdmin(t *testing.T) {
	script := scriptLocalAddress(t, network.AddressAbsent, nil)
	w := newPeerWait(t, addressed)
	clk := afterClock{FakeClock: w.clock, waits: make(chan afterWait, 64)}
	w.peer.SetClock(clk)
	t.Cleanup(startAndStop(t, w.peer))
	adapter := peerReasonAdapter(w.peer)
	addr := w.peer.settings.Address
	require.Equal(t, localAddressAskInterval, clk.next(t).length)
	requireAddressWait(t, w.peer)
	require.Equal(t, 1, script.questions())

	require.NoError(t, adapter.TeardownPeer(addr, uint8(message.NotifyCease), message.NotifyCeaseAdminShutdown, nil))
	require.Equal(t, localAddressAskInterval, clk.next(t).length, "the teardown makes the peer ask again")
	require.Equal(t, 2, script.questions())
	w.peer.mu.RLock()
	queued := len(w.peer.opQueue)
	w.peer.mu.RUnlock()
	require.Zero(t, queued, "the teardown waits for no later session")
	requireAddressWait(t, w.peer)

	require.NoError(t, adapter.DisablePeer(addr, "maintenance"))
	require.False(t, awaitsAddress(w.peer), "a disabled peer waits for no address, from the command on")
	require.Equal(t, plugin.PeerStateReasonOperatorShutdown, onlyPeerReason(t, adapter).StateReason)
	require.Equal(t, 2, script.questions(), "a disabled peer asks nothing")

	require.NoError(t, adapter.EnablePeer(addr))
	require.Equal(t, localAddressAskInterval, clk.next(t).length, "an enabled peer asks again")
	requireAddressWait(t, w.peer)

	require.NoError(t, adapter.DisablePeer(addr, "maintenance"))
	require.Eventually(t, func() bool { return !awaitsAddress(w.peer) }, peerWaitBound, time.Millisecond)
	script.answer(network.AddressPresent)
	require.NoError(t, adapter.EnablePeer(addr))
	require.Eventually(t, func() bool { return w.peer.currentSession() != nil },
		peerWaitBound, time.Millisecond, "an enabled peer that has its address starts")
	assert.False(t, awaitsAddress(w.peer))

	t.Run("a held peer", func(t *testing.T) {
		local := netip.MustParseAddr(testWaitAddress)
		for name, hold := range map[string]func(*Peer){
			"disabled": func(peer *Peer) { peer.adminDown.Store(true) },
			"stopping": func(peer *Peer) { peer.stopping.Store(true) },
		} {
			peer := NewPeer(NewPeerSettings(mustParseAddr("192.0.2.2"), 65000, 65001, 0x01010101))
			hold(peer)
			assert.False(t, peer.startAddressWait(local), name)
			assert.False(t, awaitsAddress(peer), name)
		}
	})
}

// TestDormantPeerReported reads show doctor and /metrics while a peer waits for
// its local address.
//
// VALIDATES: spec-bgp-local-address-lifecycle: no finding for the first minute,
// then one warning that names the peer, the address and the command that changes
// it. The gauge reads 1 at once. Both end when the peer starts, is disabled,
// stops or is removed, and a removed peer leaves no series.
// PREVENTS: a warning at every start of the router, a wait that no report shows,
// and a report that outlives the wait.
//
// MUTATION: write < for <= in addressWaitFinding, and the row is there at one
// minute. Remove the call of addressWaitFinding from livePeerFindings, and it
// never comes. Remove the Set of setAddressWaitLocked, and the gauge stays 0.
// Remove the Delete of deletePeerGauges, and "removed" keeps its series.
func TestDormantPeerReported(t *testing.T) {
	const series = `ze_peer_address_wait{network_instance="default",peer="127.0.0.1:179"} `
	for name, tc := range map[string]struct {
		end   func(*testing.T, *peerWait, *scriptedAddress, *Reactor, func())
		gauge string
	}{
		"starts": {func(_ *testing.T, w *peerWait, script *scriptedAddress, _ *Reactor, _ func()) {
			script.answer(network.AddressPresent)
			w.peer.wakeAddress()
		}, "0"},
		"disabled": {func(t *testing.T, w *peerWait, _ *scriptedAddress, _ *Reactor, _ func()) {
			require.NoError(t, w.peer.Disable("maintenance"))
		}, "0"},
		"stops": {func(_ *testing.T, _ *peerWait, _ *scriptedAddress, _ *Reactor, stop func()) { stop() }, "0"},
		"removed": {func(_ *testing.T, w *peerWait, _ *scriptedAddress, r *Reactor, _ func()) {
			w.removePeer(r)
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			script := scriptLocalAddress(t, network.AddressAbsent, nil)
			reg := metrics.NewPrometheusRegistry()
			w := newPeerWait(t, addressed, func(_ *PeerSettings, r *Reactor, _ *scriptedReadiness) {
				r.rmetrics = initReactorMetrics(reg, "test", "1.2.3.4", "65000")
			})
			r := w.addPeer(t)
			doctorReactors.publish(r)
			t.Cleanup(func() { doctorReactors.withdraw(r) })
			gauge := func() string { return gaugeSeriesValue(scrapePromMetrics(t, reg), series) }
			require.Equal(t, "0", gauge())
			stop := startAndStop(t, w.peer)
			t.Cleanup(stop)
			requireAddressWait(t, w.peer)
			require.Equal(t, "1", gauge())

			w.clock.Add(time.Minute)
			require.Empty(t, addressWaitRows(t), "one minute is a normal start")
			w.clock.Add(time.Second)
			rows := addressWaitRows(t)
			require.Len(t, rows, 1)
			assert.Equal(t, diagnostic.SeverityWarning, rows[0].Severity)
			assert.Contains(t, rows[0].Message, "BGP peer 127.0.0.1 (edge1) has waited since ")
			assert.Contains(t, rows[0].Message, "for its local address 127.0.0.1, which no interface has")
			assert.Contains(t, rows[0].Message, "`set bgp peer edge1 connection local ip <address>`")
			assert.Equal(t, "ze show interface | summary", rows[0].Fix)

			tc.end(t, w, script, r, stop)
			require.Eventually(t, func() bool { return len(addressWaitRows(t)) == 0 },
				peerWaitBound, 10*time.Millisecond, "the finding ends with the wait")
			require.Eventually(t, func() bool { return gauge() == tc.gauge },
				peerWaitBound, 5*time.Millisecond, "the gauge ends with the wait")
		})
	}
}

// TestDynamicGroupHasNoDormantPeer runs a member of a listen range whose local
// address the kernel does not list.
//
// VALIDATES: spec-bgp-local-address-lifecycle: the member is never asked about
// its address. It takes its first connection, and the next one after that
// connection ended.
// PREVENTS: a member that Ze accepted a connection for and then refuses to run.
//
// MUTATION: remove the IsDynamic check of localAddressAllowsStart, and the
// member waits for its address and has no session.
func TestDynamicGroupHasNoDormantPeer(t *testing.T) {
	script := scriptLocalAddress(t, network.AddressAbsent, nil)
	w := startPeerWait(t, addressed, func(settings *PeerSettings, _ *Reactor, _ *scriptedReadiness) {
		settings.IsDynamic, settings.PeerAS = true, 0
	})
	for _, connection := range []string{"the first connection", "the connection after it"} {
		far, near := collisionProofTCPPair(t)
		require.True(t, (&Reactor{clock: clock.RealClock{}}).acceptOrReject(near, w.peer, nil))
		delayOpenReadType(t, far, 1)
		session := w.peer.currentSession()
		require.NotNil(t, session, connection)
		require.NoError(t, far.Close())
		require.Eventually(t, func() bool { return w.peer.currentSession() != session },
			peerWaitBound, time.Millisecond, "%s ends", connection)
	}
	assert.Zero(t, script.questions(), "a member of a listen range is not asked about its address")
	assert.False(t, awaitsAddress(w.peer))
}

// TestDormantPeerTakesConnectionOnItsAddress connects to a peer that waits for
// its local address.
//
// VALIDATES: spec-bgp-local-address-lifecycle: a connection makes the peer ask
// again. While the address is absent the connection gets a Cease, Connection
// Rejected, also when it was in the slot before the peer first asked. Once the
// address is there the peer starts and answers it with an OPEN, with no wake and
// no interval.
// PREVENTS: a neighbor whose connection nobody answers, and one that is refused
// on an address this router has.
//
// MUTATION: remove the inboundNotify case of awaitLocalAddress, and the second
// connection is never answered. Remove the call of refuseUnaddressedInbound, and
// the first is not. Call it before the question, and the third is refused.
func TestDormantPeerTakesConnectionOnItsAddress(t *testing.T) {
	script := scriptLocalAddress(t, network.AddressAbsent, nil)
	w := newPeerWait(t, addressed)
	accept := func(t *testing.T) net.Conn {
		t.Helper()
		far, near := collisionProofTCPPair(t)
		require.True(t, (&Reactor{clock: clock.RealClock{}}).acceptOrReject(near, w.peer, nil))
		return far
	}

	// The backoff can take the wakeup and leave the connection in the slot.
	held := accept(t)
	<-w.peer.inboundNotify
	t.Cleanup(startAndStop(t, w.peer))
	requireConnectionRejected(t, held)
	requireAddressWait(t, w.peer)

	requireConnectionRejected(t, accept(t))
	requireAddressWait(t, w.peer)

	script.answer(network.AddressPresent)
	delayOpenReadType(t, accept(t), 1)
	assert.False(t, awaitsAddress(w.peer))
}

// TestAddressUnansweredLoggedOnce asks about an address several times while the
// question fails.
//
// VALIDATES: spec-bgp-local-address-lifecycle: a question that failed lets the
// peer start, and is logged once under its doctor code until a question is
// answered again.
// PREVENTS: one warning for each retry of a peer that cannot connect.
//
// MUTATION: answer unanswered alone in noteAddressUnanswered, and each question
// logs.
func TestAddressUnansweredLoggedOnce(t *testing.T) {
	sink := rfc5882WarnSink(t)
	failure := errors.New("too many open files")
	script := scriptLocalAddress(t, network.AddressPresenceUnknown, failure)
	settings := NewPeerSettings(mustParseAddr("192.0.2.2"), 65000, 65001, 0x01010101)
	settings.LocalAddress = netip.MustParseAddr(testWaitAddress)
	peer := NewPeer(settings)
	ask := func(times int) {
		t.Helper()
		for range times {
			_, allows := peer.localAddressAllowsStart()
			require.True(t, allows)
		}
	}

	ask(3)
	lines := rfc5882WarnLines(sink)
	require.Len(t, lines, 1)
	assert.Contains(t, lines[0], codeDoctorBGPAddressReadFailed)
	assert.Contains(t, lines[0], failure.Error())

	script.answer(network.AddressPresent)
	ask(1)
	script.mu.Lock()
	script.presence, script.err = network.AddressPresenceUnknown, failure
	script.mu.Unlock()
	ask(2)
	assert.Len(t, rfc5882WarnLines(sink), 2, "a failure after an answer is news")
}

// TestDormantPeerKeepsRestartTime loses the TCP session of a GR-capable peer
// while its local address is absent, through the real bgp-gr and bgp-rib
// plugins.
//
// VALIDATES: spec-bgp-local-address-lifecycle AC-15 (RFC 4724 Section 4.2):
// the peer enters address-wait once its session ends, its received route stays
// retained and marked stale during the Restart Time, and the route is deleted
// when the Restart Time ends while the peer stays dormant. Dormancy adds no
// extra time to Graceful Restart retention.
// PREVENTS: a dormant peer whose stale routes are purged early on address-wait
// entry or held past the Restart Time because the peer never reconnects.
//
// MUTATION: stop Graceful Restart retention on address-wait entry, and the
// stale route is already gone while the peer is dormant; extend the restart
// timer while dormant, and the route survives past the Restart Time.
func TestDormantPeerKeepsRestartTime(t *testing.T) {
	const restartSec = 3
	script := scriptLocalAddress(t, network.AddressPresent, nil)

	r := New(&Config{Port: freePort(t)})
	settings := lowLiveSettings("192.0.2.1", 65000, 65000)
	settings.LocalAddress = netip.MustParseAddr(testWaitAddress)
	grCaps, err := capability.Parse([]byte{64, 6, 0, 120, 0, 1, 1, 0x80})
	require.NoError(t, err)
	settings.Capabilities = append(settings.Capabilities, grCaps...)
	for _, binding := range []struct{ name, receive string }{
		{"bgp-gr", "open state eor"},
		{"bgp-rib", "update state refresh"},
		{"bgp-rs", "update-received state open-received"},
		{"bgp-adj-rib-in", "update-received state"},
	} {
		addTestPeerBusGrant(settings, testPeerEndpointGrant{
			Name:    binding.name,
			Receive: strings.Fields(binding.receive),
		})
	}
	require.NoError(t, r.AddPeer(settings))

	srv := flowForwardPluginServer(t, r,
		plugin.PluginConfig{Name: routepolicy.PluginName, Internal: true, Encoder: "json"},
		plugin.PluginConfig{Name: "bgp-gr", Internal: true, Encoder: "json"})
	r.SetPluginServer(srv)
	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })
	startBorrowedPeers(t, r, srv)

	peer := r.peers[settings.PeerKey()]
	require.NotNil(t, peer)
	t.Cleanup(func() {
		r.notifyPeerClosed(peer, closeWithReason(rpc.ReasonPeerRemoved))
	})

	lowEventually(t, func() bool {
		return peer.currentSession() != nil && peer.SessionState() == fsm.StateActive
	}, "GR peer active")

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	remote, err := (&net.Dialer{}).DialContext(t.Context(), "tcp4", listener.Addr().String())
	require.NoError(t, err)
	server, err := listener.Accept()
	require.NoError(t, err)
	require.NoError(t, listener.Close())
	capture := &lowLivePeer{peer: peer, remote: remote, stopped: make(chan struct{})}
	capture.startCapture(t)
	t.Cleanup(func() {
		_ = remote.Close()
		_ = server.Close()
		<-capture.stopped
	})

	require.NoError(t, peer.acceptConnection(server))
	params := []byte{
		2, 6, 65, 4, 0, 0, 0xfd, 0xe8, // ASN4: 65000.
		2, 6, 1, 4, 0, 1, 0, 1, // IPv4 unicast.
		2, 8, 64, 6, 0, restartSec, 0, 1, 1, 0x80, // GR: Restart Time 3s, IPv4 unicast F=1.
	}
	capture.send(t, message.PackTo(&message.Open{
		Version: 4, MyAS: 65000, HoldTime: 90,
		BGPIdentifier: 0x0a000001, OptionalParams: params,
	}, nil))
	lowEventually(t, func() bool { return peer.SessionState() == fsm.StateOpenConfirm }, "GR OPEN accepted")
	capture.send(t, message.PackTo(message.NewKeepalive(), nil))
	lowEventually(t, func() bool { return peer.State() == PeerStateEstablished && !peer.pendingSync() }, "GR initial sync")

	capture.send(t, message.PackTo(&message.Update{
		PathAttributes: []byte{
			0x40, 1, 1, 0, // ORIGIN: IGP.
			0x40, 2, 0, // AS_PATH: empty iBGP path.
			0x40, 3, 4, 192, 0, 2, 1, // NEXT_HOP.
			0x40, 5, 4, 0, 0, 0, 100, // LOCAL_PREF.
		},
		NLRI: []byte{24, 10, 0, 3},
	}, nil))
	stored := func() []llgrWriterRoute { return llgrWriterRoutes(t, srv, "received", peer.addrString) }
	lowEventually(t, func() bool {
		rows := stored()
		return len(rows) == 1 && rows[0].Prefix == "10.0.3.0/24" && rows[0].Attributes.StaleLevel == 0
	}, "fresh received route")

	var verdict atomic.Pointer[retention.Verdict]
	stopVerdicts := r.api.Subscribe(retention.Namespace, retention.EventType, func(payload any) {
		if v, ok := payload.(*retention.Verdict); ok && v.PeerAddress == peer.addrString {
			verdict.Store(v)
		}
	})
	t.Cleanup(stopVerdicts)

	// The local address leaves while the session is Established, then TCP closes
	// with no NOTIFICATION so Graceful Restart retains the route while the peer
	// parks in address-wait.
	script.answer(network.AddressAbsent)
	require.Equal(t, PeerStateEstablished, peer.State())
	require.NoError(t, capture.remote.Close())

	lowEventually(t, func() bool { return verdict.Load() != nil }, "bgp-gr retention verdict")
	require.Equal(t, []string{family.IPv4Unicast.String()}, verdict.Load().Families)
	requireAddressWait(t, peer)

	rows := stored()
	require.Len(t, rows, 1, "the route stays retained during the Restart Time while the peer is dormant")
	require.Equal(t, uint8(1), rows[0].Attributes.StaleLevel)

	require.Eventually(t, func() bool { return len(stored()) == 0 },
		6*time.Second, 20*time.Millisecond, "the retained route is deleted when the Restart Time ends")
	requireAddressWait(t, peer)
}
