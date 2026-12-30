// Design: docs/architecture/api/process-protocol.md -- "Event Delivery", an End-of-RIB is queued and not waited for.
// Related: events.go -- onEORReceived, queueEndOfRIB.
// Related: retention_order_test.go -- the end of a session, which is still waited for.

package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/report"
	pluginrpc "github.com/ze-software/ze/pkg/plugin/rpc"
)

// endOfRIBPatience bounds each wait of these tests. It MUST stay below the 5 seconds
// after which a delivery fails by itself: a caller that waits for a held plugin
// returns then, and a longer patience would take that for a caller that did not wait.
const endOfRIBPatience = 3 * time.Second

// What each plugin of these tests is handed, as endOfRIBKind names it.
const (
	kindUpdate  = "update"
	kindState   = "state"
	kindEORIPv4 = "eor ipv4/unicast"
	kindEORIPv6 = "eor ipv6/unicast"
)

// endOfRIBKind names one delivered JSON event.
func endOfRIBKind(event string) string {
	switch {
	case strings.Contains(event, `"message":{"type":"eor"}`):
		_, rest, _ := strings.Cut(event, `"eor":{"family":"`)
		fam, _, _ := strings.Cut(rest, `"`)
		return "eor " + fam
	case strings.Contains(event, `"message":{"type":"state"}`):
		return kindState
	default: // The tests send nothing but UPDATEs beside these two.
		return kindUpdate
	}
}

func endOfRIBKinds(delivered []string) []string {
	kinds := make([]string, 0, len(delivered))
	for _, event := range delivered {
		kinds = append(kinds, endOfRIBKind(event))
	}
	return kinds
}

// endOfRIBUpdate is a received UPDATE with the given body.
func endOfRIBUpdate(t *testing.T, id uint64, body ...byte) bgptypes.RawMessage {
	t.Helper()
	wire := wireu.NewOwnedWireUpdate(body, 0)
	wire.SetMessageID(id)
	attrs, err := wire.Attrs()
	require.NoError(t, err)
	return bgptypes.RawMessage{
		Type: msgtype.TypeUPDATE, Direction: pluginrpc.DirectionReceived, MessageID: id,
		WireUpdate: wire, RawBytes: body, AttrsWire: attrs,
	}
}

// endOfRIBPlugin is a process that runs implementation run and takes eventTypes.
func endOfRIBPlugin(t *testing.T, srv *pluginserver.Server, name, run string, queueMax int, eventTypes ...string) (*process.Process, *plugipc.PluginConn) {
	t.Helper()
	proc, conn := newConfiguredProcWithConn(t, plugin.PluginConfig{Name: name, Internal: true, Run: run, DeliveryQueueMax: queueMax})
	for _, eventType := range eventTypes {
		direction := events.DirReceived
		if eventType == bgpevents.EventState {
			direction = events.DirUnspecified
		}
		srv.Subscriptions().Add(proc, &pluginserver.Subscription{
			Namespace: events.LookupNamespaceID(bgpevents.Namespace),
			EventType: events.LookupEventTypeID(eventType), Direction: direction,
		})
	}
	return proc, conn
}

// endOfRIBHeldResponder reads one delivery, closes held, and answers it once release
// is closed. It answers every later delivery at once.
func endOfRIBHeldResponder(ctx context.Context, conn *plugipc.PluginConn, held, release chan struct{}) {
	req, err := conn.ReadRequest(ctx)
	if err != nil {
		return
	}
	close(held)
	select {
	case <-release:
	case <-ctx.Done():
		return
	}
	if err := conn.SendResult(ctx, req.ID, nil); err != nil {
		return
	}
	mockPluginResponder(ctx, conn, 0)
}

// endOfRIBAwait waits for a channel to close.
func endOfRIBAwait(t *testing.T, closed <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-closed:
	case <-time.After(endOfRIBPatience):
		t.Fatal("timed out waiting for " + what)
	}
}

// TestEndOfRIBDeliveryDoesNotHoldTheSession holds bgp-gr inside its handler of an
// End-of-RIB. The worker that delivers the session's events must hand the End-of-RIB
// to bgp-rib, go on with the next UPDATE, and return, all while bgp-gr is held.
//
// VALIDATES: AC-30: the worker of a session does not wait for a plugin at an End-of-RIB.
// PREVENTS: a cleanup of bgp-gr and an election that waits for this worker waiting for
// each other.
func TestEndOfRIBDeliveryDoesNotHoldTheSession(t *testing.T) {
	srv, _ := newBarrierTestServer(t)
	peer := testPeerInfo()
	gr, grConn := endOfRIBPlugin(t, srv, "zzz-gr", "ze.bgp-gr", 0, bgpevents.EventEOR)
	rib, ribConn := endOfRIBPlugin(t, srv, "aaa-rib", "ze.bgp-rib", 0, bgpevents.EventEOR, bgpevents.EventUpdate)
	attachForDelivery(t, srv, peer, gr.Name(), rib.Name())

	held, release := make(chan struct{}), make(chan struct{})
	go endOfRIBHeldResponder(t.Context(), grConn, held, release)
	ribLog := &receivedLog{}
	go ribLog.record(t, ribConn)

	returned := make(chan struct{})
	go func() {
		defer close(returned)
		onMessageBatchReceived(srv, format.NewJSONEncoder("test"), peer, []bgptypes.RawMessage{
			endOfRIBUpdate(t, 1, 0, 0, 0, 0),
			endOfRIBUpdate(t, 2, 0, 0, 0, 4, 0x40, 1, 1, 0),
		})
	}()
	defer close(release)
	endOfRIBAwait(t, held, "bgp-gr to be handed the End-of-RIB")
	endOfRIBAwait(t, returned, "the session's worker, which waits for bgp-gr to finish with the End-of-RIB")
	want := []string{kindUpdate, kindEORIPv4, kindUpdate}
	require.Eventually(t, func() bool { return len(ribLog.all()) == len(want) }, endOfRIBPatience, time.Millisecond,
		"bgp-rib is handed the End-of-RIB and the next UPDATE while bgp-gr is held")
	require.Equal(t, want, endOfRIBKinds(ribLog.all()))
}

// TestEndOfRIBIsQueuedInOrder asks what replaces the wait: the order in which one plugin
// is handed the events of a session, the order in which the plugins are handed one
// End-of-RIB, and the report of a delivery that failed after the caller went on.
//
// VALIDATES: AC-30 and A-20: the order of handing over stays, a failure is reported once,
// and a daemon stop or a plugin that is stopped reports nothing.
// PREVENTS: an End-of-RIB handled after the end of its session, and one lost in silence.
func TestEndOfRIBIsQueuedInOrder(t *testing.T) {
	t.Run("the events of a session", endOfRIBKeepsSessionOrder)
	t.Run("dependents first", endOfRIBReachesDependentFirst)
	t.Run("a failed delivery", func(t *testing.T) { endOfRIBFailure(t, false) })
	t.Run("a failed delivery while the daemon stops", func(t *testing.T) { endOfRIBFailure(t, true) })
	t.Run("a stopped plugin", endOfRIBStoppedPlugin)
}

// endOfRIBKeepsSessionOrder sends an UPDATE, two End-of-RIB and an UPDATE, and then ends
// the session. The announcement of the end returns once each plugin handled it, so
// everything before it is in the two logs then.
func endOfRIBKeepsSessionOrder(t *testing.T) {
	srv, _ := newBarrierTestServer(t)
	peer := testPeerInfo()
	all := []string{bgpevents.EventEOR, bgpevents.EventUpdate, bgpevents.EventState}
	gr, grConn := endOfRIBPlugin(t, srv, "zzz-gr", "ze.bgp-gr", 0, all...)
	rib, ribConn := endOfRIBPlugin(t, srv, "aaa-rib", "ze.bgp-rib", 0, all...)
	attachForDelivery(t, srv, peer, gr.Name(), rib.Name())
	grLog, ribLog := &receivedLog{}, &receivedLog{}
	go grLog.record(t, grConn)
	go ribLog.record(t, ribConn)

	onMessageBatchReceived(srv, format.NewJSONEncoder("test"), peer, []bgptypes.RawMessage{
		endOfRIBUpdate(t, 1, 0, 0, 0, 4, 0x40, 1, 1, 0),
		endOfRIBUpdate(t, 2, 0, 0, 0, 0),
		endOfRIBUpdate(t, 3, 0, 0, 0, 6, 0x80, 15, 3, 0, 2, 1), // MP_UNREACH_NLRI, IPv6 unicast, no prefix.
		endOfRIBUpdate(t, 4, 0, 0, 0, 4, 0x40, 1, 1, 0),
	})
	onPeerStateChange(srv, peer, pluginrpc.SessionStateDown, pluginrpc.ReasonTCPFailure)

	// Each marker is an UPDATE too, and arrives as one just before its own event.
	want := []string{kindUpdate, kindUpdate, kindEORIPv4, kindUpdate, kindEORIPv6, kindUpdate, kindState}
	require.Equal(t, want, endOfRIBKinds(grLog.all()), "what bgp-gr was handed")
	require.Equal(t, want, endOfRIBKinds(ribLog.all()), "what bgp-rib was handed")
}

// endOfRIBReachesDependentFirst fills the queue of bgp-rib, so the caller blocks when it
// puts the End-of-RIB there. bgp-gr must have it by then. Two plugins read their queues
// independently, so the order in which they answer shows nothing.
func endOfRIBReachesDependentFirst(t *testing.T) {
	srv, _ := newBarrierTestServer(t)
	peer := testPeerInfo()
	// bgp-rib is first by name and by subscription, so neither order can pass this test.
	rib, ribConn := endOfRIBPlugin(t, srv, "aaa-rib", "ze.bgp-rib", 1, bgpevents.EventEOR)
	gr, grConn := endOfRIBPlugin(t, srv, "zzz-gr", "ze.bgp-gr", 0, bgpevents.EventEOR)
	attachForDelivery(t, srv, peer, rib.Name(), gr.Name())
	grLog, ribLog := &receivedLog{}, &receivedLog{}
	go grLog.record(t, grConn)
	go ribLog.record(t, ribConn)

	gate := make(chan process.EventResult) // Unbuffered: a barrier holds the queue until it is received.
	for range 2 {                          // One held by the delivery loop, and one that fills the queue.
		require.True(t, rib.Deliver(process.EventDelivery{Barrier: true, Result: gate}))
	}
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		onEORReceived(srv, peer, "ipv4/unicast")
	}()
	reached := func() bool { return len(grLog.all()) == 1 }
	if !waitFor(reached, endOfRIBPatience) {
		<-gate
		<-gate
		t.Fatal("bgp-gr was not handed the End-of-RIB before bgp-rib")
	}
	select {
	case <-returned:
		t.Error("control: the queue of bgp-rib was not full, so this run shows no order")
	default:
	}
	<-gate
	<-gate
	endOfRIBAwait(t, returned, "the End-of-RIB in the queue of bgp-rib")
	require.Eventually(t, func() bool { return len(ribLog.all()) == 1 }, endOfRIBPatience, time.Millisecond, "bgp-rib is handed the End-of-RIB")
	require.Equal(t, []string{kindEORIPv4}, endOfRIBKinds(grLog.all()))
	require.Equal(t, []string{kindEORIPv4}, endOfRIBKinds(ribLog.all()))
}

// waitFor polls ready until it answers true or patience is over.
func waitFor(ready func() bool, patience time.Duration) bool {
	for deadline := time.Now().Add(patience); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if ready() {
			return true
		}
	}
	return ready()
}

// endOfRIBFailure has a plugin refuse an End-of-RIB. With stopping, the daemon stop
// began before that.
func endOfRIBFailure(t *testing.T, stopping bool) {
	log := captureRetentionJSONLog(t)
	srv, _ := newBarrierTestServer(t)
	peer := testPeerInfo()
	gr, conn := endOfRIBPlugin(t, srv, "zzz-gr", "ze.bgp-gr", 0, bgpevents.EventEOR)
	attachForDelivery(t, srv, peer, gr.Name())
	refused := make(chan struct{})
	go func() {
		req, err := conn.ReadRequest(t.Context())
		if err != nil {
			return
		}
		if err := conn.SendError(t.Context(), req.ID, "refused by the test"); err != nil {
			return
		}
		close(refused)
	}()
	if stopping {
		srv.SignalShutdownRequested()
	}

	onEORReceived(srv, peer, "ipv4/unicast")
	endOfRIBAwait(t, refused, "the plugin to refuse the End-of-RIB")
	ctx, cancel := context.WithTimeout(t.Context(), endOfRIBPatience)
	defer cancel()
	require.NoError(t, gr.DrainEvents(ctx), "the failure is handled once a later barrier is")

	issues := report.Errors(0)
	if stopping {
		require.Empty(t, issues, "a daemon that stops reports no missed End-of-RIB")
		require.Empty(t, log.String())
		return
	}
	require.Len(t, issues, 1)
	require.Equal(t, CodeDoctorBGPPluginEventsUndelivered, issues[0].Code)
	require.Equal(t, PluginEventsUndeliveredFix, issues[0].Fix)
	require.Contains(t, issues[0].Message, "zzz-gr missed End-of-RIB")
	require.Equal(t, 1, strings.Count(log.String(), CodeDoctorBGPPluginEventsUndelivered), "one failure is logged once: %s", log.String())
}

// endOfRIBStoppedPlugin stops a plugin that holds one End-of-RIB in its handler and one
// in its queue. Both fail because of the stop.
func endOfRIBStoppedPlugin(t *testing.T) {
	log := captureRetentionJSONLog(t)
	srv, _ := newBarrierTestServer(t)
	peer := testPeerInfo()
	gr, conn := endOfRIBPlugin(t, srv, "zzz-gr", "ze.bgp-gr", 0, bgpevents.EventEOR)
	attachForDelivery(t, srv, peer, gr.Name())
	held, never := make(chan struct{}), make(chan struct{})
	go endOfRIBHeldResponder(t.Context(), conn, held, never)

	onEORReceived(srv, peer, "ipv4/unicast")
	endOfRIBAwait(t, held, "the plugin to be handed the End-of-RIB")
	onEORReceived(srv, peer, "ipv6/unicast")
	gr.Stop()
	ctx, cancel := context.WithTimeout(t.Context(), endOfRIBPatience)
	defer cancel()
	require.NoError(t, gr.Wait(ctx), "the delivery loop ends once it failed what the queue held")
	require.Empty(t, report.Errors(0), "a plugin that is stopped reports no missed End-of-RIB")
	require.Empty(t, log.String())
}
