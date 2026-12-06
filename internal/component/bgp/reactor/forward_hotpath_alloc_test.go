// Design: docs/architecture/bgp/structural-forwarding.md -- hot-path allocation bounds for forwarding and event dispatch
// Related: forward_scratch.go -- pooled per-UPDATE forward section scratch
// Related: reactor_notify.go -- sent-path short-circuit when no subscriber listens
// Related: reactor.go -- emitUpdateNotificationEvent zero-alloc short-circuit

package reactor

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// stubSubCheckingEventBus is a minimal EventBus implementing
// eventSubscriberChecker so tests can isolate emitUpdateNotificationEvent.
type stubSubCheckingEventBus struct {
	hasSubs     bool
	emitted     int
	lastNS      string
	lastEvent   string
	lastPayload any
}

func (b *stubSubCheckingEventBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.emitted++
	b.lastNS = namespace
	b.lastEvent = eventType
	b.lastPayload = payload
	return 1, nil
}

func (b *stubSubCheckingEventBus) Subscribe(string, string, func(any)) func() {
	return func() {}
}

func (b *stubSubCheckingEventBus) HasEventSubscribers(string, string) bool {
	return b.hasSubs
}

// stubPlainEventBus implements ze.EventBus without eventSubscriberChecker.
type stubPlainEventBus struct {
	emitted     int
	lastPayload any
}

func (b *stubPlainEventBus) Emit(_, _ string, payload any) (int, error) {
	b.emitted++
	b.lastPayload = payload
	return 1, nil
}

func (b *stubPlainEventBus) Subscribe(string, string, func(any)) func() {
	return func() {}
}

// ensureBGPTestEvents registers the BGP event namespace idempotently for tests
// that construct pluginserver.Server without importing internal/component/bgp/plugin.
func ensureBGPTestEvents(t *testing.T) {
	t.Helper()
	require.NoError(t, events.RegisterNamespace(
		bgpevents.Namespace,
		bgpevents.EventUpdate,
		bgpevents.EventUpdateFiltered,
		bgpevents.EventUpdatePrePolicyOut,
		bgpevents.EventOpen,
		bgpevents.EventNotification,
		bgpevents.EventKeepalive,
		bgpevents.EventRefresh,
		bgpevents.EventState,
		bgpevents.EventUpdateNotification,
	))
}

func newHotpathTestServer(t *testing.T) *pluginserver.Server {
	t.Helper()
	ensureBGPTestEvents(t)
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	require.NoError(t, srv.StartWithContext(t.Context()))
	t.Cleanup(func() { srv.Stop() })
	return srv
}

// TestEmitUpdateNotificationEventZeroAllocWhenUnsubscribed verifies that
// emitUpdateNotificationEvent performs zero allocations when no subscriber
// listens and produces valid compact JSON when subscribed.
//
// VALIDATES: emitUpdateNotificationEvent skips payload construction when
// HasEventSubscribers returns false and encodes {"direction":...,"peer":...}
// via textbuf.Buffer when a subscriber exists or EventBus lacks the check.
//
// PREVENTS: Per-UPDATE map[string]string and json.Marshal heap allocations on
// the hot path when zero subscribers listen to bgp:update-notification.
func TestEmitUpdateNotificationEventZeroAllocWhenUnsubscribed(t *testing.T) {
	t.Run("zero_alloc_when_unsubscribed_stub", func(t *testing.T) {
		bus := &stubSubCheckingEventBus{hasSubs: false}
		r := &Reactor{eventBus: bus}

		allocs := testing.AllocsPerRun(100, func() {
			r.emitUpdateNotificationEvent("192.0.2.1", "receive")
		})
		assert.Zero(t, allocs, "emitUpdateNotificationEvent must not allocate when unsubscribed")
		assert.Zero(t, bus.emitted, "unsubscribed bus must not receive Emit calls")
	})

	t.Run("valid_json_when_subscribed_stub", func(t *testing.T) {
		bus := &stubSubCheckingEventBus{hasSubs: true}
		r := &Reactor{eventBus: bus}

		r.emitUpdateNotificationEvent("192.0.2.1", "receive")
		require.Equal(t, 1, bus.emitted)
		assert.Equal(t, bgpevents.Namespace, bus.lastNS)
		assert.Equal(t, bgpevents.EventUpdateNotification, bus.lastEvent)

		raw, ok := bus.lastPayload.(string)
		require.True(t, ok, "payload must be a JSON string")
		assert.Equal(t, `{"direction":"receive","peer":"192.0.2.1"}`, raw)

		var parsed map[string]string
		require.NoError(t, json.Unmarshal([]byte(raw), &parsed))
		assert.Equal(t, map[string]string{"direction": "receive", "peer": "192.0.2.1"}, parsed)
	})

	t.Run("escapes_special_characters", func(t *testing.T) {
		bus := &stubPlainEventBus{}
		r := &Reactor{eventBus: bus}

		r.emitUpdateNotificationEvent("peer\"\\a\nb\x01", "sent")
		require.Equal(t, 1, bus.emitted)
		raw, ok := bus.lastPayload.(string)
		require.True(t, ok)

		var parsed map[string]string
		require.NoError(t, json.Unmarshal([]byte(raw), &parsed))
		assert.Equal(t, "sent", parsed["direction"])
		assert.Equal(t, "peer\"\\a\nb\x01", parsed["peer"])
	})

	t.Run("zero_alloc_with_real_server_unsubscribed", func(t *testing.T) {
		srv := newHotpathTestServer(t)
		r := &Reactor{eventBus: srv}

		allocs := testing.AllocsPerRun(100, func() {
			r.emitUpdateNotificationEvent("192.0.2.10", "receive")
		})
		assert.Zero(t, allocs, "real plugin server with no subscribers must incur zero allocations")
	})

	t.Run("delivers_to_real_server_engine_subscriber", func(t *testing.T) {
		srv := newHotpathTestServer(t)
		r := &Reactor{eventBus: srv}

		var gotPayload string
		unsub := srv.Subscribe(bgpevents.Namespace, bgpevents.EventUpdateNotification, func(payload any) {
			if s, ok := payload.(string); ok {
				gotPayload = s
			}
		})
		defer unsub()

		r.emitUpdateNotificationEvent("2001:db8::1", "sent")
		assert.Equal(t, `{"direction":"sent","peer":"2001:db8::1"}`, gotPayload)
	})
}

// TestServerHasEventSubscribers verifies HasEventSubscribers across empty,
// engine-subscribed, and plugin-subscribed states.
//
// VALIDATES: HasEventSubscribers returns false with no subscribers, true when
// an engine Subscribe handler or a plugin Subscription is registered, and false
// again once unsubscribed.
//
// PREVENTS: False negatives that drop live event subscribers, or false
// positives that defeat zero-allocation emitter short-circuiting.
func TestServerHasEventSubscribers(t *testing.T) {
	srv := newHotpathTestServer(t)

	assert.False(t, srv.HasEventSubscribers(bgpevents.Namespace, bgpevents.EventUpdateNotification))
	assert.False(t, srv.HasEventSubscribers("unknown-ns", "unknown-event"))

	// Engine-side subscriber toggles HasEventSubscribers to true, then back to false on unsub.
	unsub := srv.Subscribe(bgpevents.Namespace, bgpevents.EventUpdateNotification, func(any) {})
	assert.True(t, srv.HasEventSubscribers(bgpevents.Namespace, bgpevents.EventUpdateNotification))
	assert.False(t, srv.HasEventSubscribers(bgpevents.Namespace, bgpevents.EventKeepalive))
	unsub()
	assert.False(t, srv.HasEventSubscribers(bgpevents.Namespace, bgpevents.EventUpdateNotification))

	// Plugin subscription toggles HasEventSubscribers to true, then back to false on Remove.
	proc := process.NewProcess(plugin.PluginConfig{Name: "sub-check-plugin"})
	sub := &pluginserver.Subscription{
		Namespace: events.LookupNamespaceID(bgpevents.Namespace),
		EventType: events.LookupEventTypeID(bgpevents.EventUpdateNotification),
		Direction: events.DirBoth,
	}
	srv.Subscriptions().Add(proc, sub)
	assert.True(t, srv.HasEventSubscribers(bgpevents.Namespace, bgpevents.EventUpdateNotification))
	assert.True(t, srv.Subscriptions().Remove(proc, sub))
	assert.False(t, srv.HasEventSubscribers(bgpevents.Namespace, bgpevents.EventUpdateNotification))
}

// TestNotifyOneMessageSentZeroAllocWhenNoSentSubscriber verifies that
// notifyOneMessage skips eager sent-path allocations when no process subscribes
// to sent events and no monitor is active, while keeping custom mock receivers
// working even when r.api is non-nil.
//
// VALIDATES: notifyOneMessage performs zero allocations on DirectionSent when
// r.api != nil, receiver == r.eventDispatcher, zero sent subscribers match, and
// zero monitors are active; still increments peer UpdatesSent; still delivers
// when a custom MessageReceiver is installed.
//
// PREVENTS: Per-sent-UPDATE rawCopy, WireUpdate, AttrsWire, and callbackPeer
// heap allocations when nothing consumes sent UPDATEs.
func TestNotifyOneMessageSentZeroAllocWhenNoSentSubscriber(t *testing.T) {
	srv := newHotpathTestServer(t)
	dispatcher := bgpserver.NewEventDispatcher(srv)

	peerAddr := netip.MustParseAddr("192.0.2.60")
	peer := NewPeer(&PeerSettings{
		Address: peerAddr,
		Name:    "peer-60",
		LocalAS: 65001,
		PeerAS:  65002,
	})

	r := &Reactor{
		clock:           clock.RealClock{},
		peers:           map[netip.AddrPort]*Peer{netip.AddrPortFrom(peerAddr, 179): peer},
		api:             srv,
		eventBus:        srv,
		eventDispatcher: dispatcher,
		messageReceiver: dispatcher,
	}

	rawBody := []byte{0, 0, 0, 4, 0x40, 1, 1, 0}
	wu := wireu.NewWireUpdate(rawBody, 0)
	wu.SetMessageID(42)

	beforeSent := peer.Stats().UpdatesSent
	allocs := testing.AllocsPerRun(100, func() {
		r.notifyOneMessage(peer, nil, peerAddr, msgtype.TypeUPDATE, rawBody, wu, 0,
			rpc.DirectionSent, BufHandle{}, nil, "", 0, ingressPolicyUndecided, 0, false, "", nil)
	})
	assert.Zero(t, allocs, "sent UPDATE with no sent subscriber and no monitor must allocate 0")
	assert.Greater(t, peer.Stats().UpdatesSent, beforeSent, "peer UpdatesSent counter must still increment")

	// Installing a custom mock MessageReceiver on the same reactor (r.api != nil)
	// must bypass the skip and still invoke OnMessageSent.
	var mockCalls int
	var gotMsg bgptypes.RawMessage
	r.setMessageReceiver(&testMessageReceiver{
		onSent: func(_ plugin.PeerInfo, msg bgptypes.RawMessage) {
			mockCalls++
			gotMsg = msg
		},
	})
	r.notifyOneMessage(peer, nil, peerAddr, msgtype.TypeUPDATE, rawBody, wu, 0,
		rpc.DirectionSent, BufHandle{}, nil, "", 0, ingressPolicyUndecided, 0, false, "", nil)
	assert.Equal(t, 1, mockCalls, "custom MessageReceiver must still receive OnMessageSent when r.api is non-nil")
	assert.NotNil(t, gotMsg.WireUpdate, "custom MessageReceiver must receive populated WireUpdate")
	assert.Equal(t, rawBody, gotMsg.RawBytes)
}

// TestFwdSectionScratchClearsPointersOnReturn verifies that putFwdSectionScratch
// clears all pointer-bearing fields before pooling.
//
// VALIDATES: mods, aspathEdit, origBuf, prependBuf, redirect, cp, and every
// used pendingBuf slot are zeroed by putFwdSectionScratch.
//
// PREVENTS: Pooled forward scratch from pinning peers, sessions, buffers, or
// closures across UPDATEs.
func TestFwdSectionScratchClearsPointersOnReturn(t *testing.T) {
	s := getFwdSectionScratch()
	s.mods.Op(8, filterapi.AttrModRemove, []byte{1, 2, 3, 4})
	s.origBuf = [4]byte{10, 0, 0, 1}
	s.prependBuf = [3]uint32{65001, 65002, 65003}
	s.cp = wireu.CommunityPolicy{
		BlacklistASNs: []uint32{65100},
		RSBlackhole:   true,
	}
	s.pendingBuf[0] = pendingFwd{
		item: fwdItem{
			peer: NewPeer(&PeerSettings{Address: netip.MustParseAddr("192.0.2.70")}),
			done: func() {},
		},
		withdraw: true,
	}
	s.notePendingLen(1)

	putFwdSectionScratch(s)

	assert.False(t, s.mods.HasModifications(), "mods must be reset")
	assert.Equal(t, [4]byte{}, s.origBuf, "origBuf must be zeroed")
	assert.Equal(t, [3]uint32{}, s.prependBuf, "prependBuf must be zeroed")
	assert.Nil(t, s.cp.BlacklistASNs, "cp slices must be cleared")
	assert.False(t, s.cp.RSBlackhole, "cp flags must be cleared")
	assert.Nil(t, s.pendingBuf[0].item.peer, "pendingBuf peer pointer must be cleared")
	assert.Nil(t, s.pendingBuf[0].item.done, "pendingBuf done closure must be cleared")
	assert.Zero(t, s.pendingUsed, "pendingUsed must be reset to zero")
}
