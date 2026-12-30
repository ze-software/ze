// Design: docs/architecture/traffic/cos-dynamic.md -- AccessInterface propagation test
// VALIDATES: AC-10 -- AccessInterface propagated from L2TP session-up to subscriber.Session

package l2tp

import (
	"log/slog"
	"sync"
	"testing"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/pkg/ze"
)

type testBus struct {
	mu       sync.Mutex
	handlers map[string][]func(any)
}

var _ ze.EventBus = (*testBus)(nil)

func newTestBus() *testBus {
	return &testBus{handlers: make(map[string][]func(any))}
}

func (b *testBus) Emit(namespace, eventType string, payload any) (int, error) {
	key := namespace + "/" + eventType
	b.mu.Lock()
	src := b.handlers[key]
	hs := make([]func(any), len(src))
	copy(hs, src)
	b.mu.Unlock()
	for _, h := range hs {
		h(payload)
	}
	return 0, nil
}

func (b *testBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	key := namespace + "/" + eventType
	b.mu.Lock()
	b.handlers[key] = append(b.handlers[key], handler)
	b.mu.Unlock()
	return func() {}
}

func TestAccessInterfacePropagation(t *testing.T) {
	bus := newTestBus()
	reg := subscriber.NewRegistry()
	logger := slog.Default()

	bridge := newSubscriberBridge(reg, bus, logger)
	defer bridge.stop()

	birth := newFixtureBirth(t)
	id := birth.String()
	StoreSessionMetadata(id, &AuthMetadata{
		FramedPool: "pool1",
	})
	defer ClearSessionMetadata(id)

	var received *subevents.SessionUpPayload
	subevents.SessionUp.Subscribe(bus, func(p *subevents.SessionUpPayload) {
		received = p
	})

	if _, err := l2tpevents.SessionUp.Emit(bus, &l2tpevents.SessionUpPayload{
		Birth: birth, SubscriberID: id,
		TunnelID:        1,
		SessionID:       10,
		Interface:       "ppp0",
		IfIndex:         77,
		AccessInterface: "eth0.100",
	}); err != nil {
		t.Fatalf("emit session-up: %v", err)
	}

	if received == nil {
		t.Fatal("subscriber session-up event not received")
	}
	if received.Session.AccessInterface != "eth0.100" {
		t.Fatalf("AccessInterface: got %q, want %q", received.Session.AccessInterface, "eth0.100")
	}
	if received.Session.PppInterface != "ppp0" {
		t.Fatalf("PppInterface: got %q, want %q", received.Session.PppInterface, "ppp0")
	}
	if received.Session.PppIfIndex != 77 {
		t.Fatalf("PppIfIndex: got %d, want 77", received.Session.PppIfIndex)
	}

	sess, ok := reg.Get(id)
	if !ok {
		t.Fatal("session not found in registry")
	}
	if sess.AccessInterface != "eth0.100" {
		t.Fatalf("registry AccessInterface: got %q, want %q", sess.AccessInterface, "eth0.100")
	}
	if sess.PppIfIndex != 77 {
		t.Fatalf("registry PppIfIndex: got %d, want 77", sess.PppIfIndex)
	}
}

func TestAccessInterfacePropagationEmpty(t *testing.T) {
	birth := newFixtureBirth(t)
	bus := newTestBus()
	reg := subscriber.NewRegistry()
	logger := slog.Default()

	bridge := newSubscriberBridge(reg, bus, logger)
	defer bridge.stop()

	var received *subevents.SessionUpPayload
	subevents.SessionUp.Subscribe(bus, func(p *subevents.SessionUpPayload) {
		received = p
	})

	if _, err := l2tpevents.SessionUp.Emit(bus, &l2tpevents.SessionUpPayload{
		Birth: birth, SubscriberID: birth.String(),
		TunnelID:  2,
		SessionID: 20,
		Interface: "ppp1",
	}); err != nil {
		t.Fatalf("emit session-up: %v", err)
	}

	if received == nil {
		t.Fatal("subscriber session-up event not received")
	}
	if received.Session.AccessInterface != "" {
		t.Fatalf("AccessInterface: got %q, want empty (pure LNS)", received.Session.AccessInterface)
	}
}

// VALIDATES: AC-1 -- an L2TP teardown reaches the subscriber namespace carrying
// the pool's allocation key, which is what lets l2tp-pool subscribe to that
// topic alone and still release L2TP addresses.
// PREVENTS: a silent loss of L2TP pool release. The pool no longer subscribes
// to l2tpevents.SessionDown; this re-emit is its only L2TP path, and the
// reactor and this bridge are created from the same non-nil bus in
// Subsystem.Start, so one exists whenever the other does.
func TestBridgeSessionDownCarriesPoolKey(t *testing.T) {
	birth := newFixtureBirth(t)
	id := birth.String()
	bus := newTestBus()
	reg := subscriber.NewRegistry()

	bridge := newSubscriberBridge(reg, bus, slog.Default())
	defer bridge.stop()

	var down *subevents.SessionDownPayload
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) { down = p })

	if _, err := l2tpevents.SessionUp.Emit(bus, &l2tpevents.SessionUpPayload{
		Birth: birth, SubscriberID: id,
		TunnelID: 3, SessionID: 8, Interface: "ppp0",
	}); err != nil {
		t.Fatalf("emit session-up: %v", err)
	}
	if _, err := l2tpevents.SessionDown.Emit(bus, &l2tpevents.SessionDownPayload{
		Birth: birth, SubscriberID: id,
		TunnelID: 3, SessionID: 8, Username: "alice",
	}); err != nil {
		t.Fatalf("emit session-down: %v", err)
	}

	if down == nil {
		t.Fatal("L2TP session-down was not re-emitted on the subscriber namespace")
	}
	tunnelID, sessionID := down.Session.PPPKey()
	if tunnelID != 3 || sessionID != 8 {
		t.Fatalf("PPPKey = (%d, %d), want (3, 8)", tunnelID, sessionID)
	}
}

// VALIDATES: the same re-emit happens for a session the registry never held,
// so a teardown before session-up still reaches the pool.
func TestBridgeSessionDownCarriesPoolKeyWithoutSessionUp(t *testing.T) {
	birth := newFixtureBirth(t)
	bus := newTestBus()
	reg := subscriber.NewRegistry()

	bridge := newSubscriberBridge(reg, bus, slog.Default())
	defer bridge.stop()

	var down *subevents.SessionDownPayload
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) { down = p })

	if _, err := l2tpevents.SessionDown.Emit(bus, &l2tpevents.SessionDownPayload{
		Birth: birth, SubscriberID: birth.String(),
		TunnelID: 4, SessionID: 9,
	}); err != nil {
		t.Fatalf("emit session-down: %v", err)
	}

	if down == nil {
		t.Fatal("L2TP session-down with no registry entry was not re-emitted")
	}
	tunnelID, sessionID := down.Session.PPPKey()
	if tunnelID != 4 || sessionID != 9 {
		t.Fatalf("PPPKey = (%d, %d), want (4, 9)", tunnelID, sessionID)
	}
}

// TestBridgeRepeatedSessionUpKeepsActivatedAt proves AC-6 at the L2TP bridge:
// a session-up for a session the registry already holds as active publishes
// and stores the activation time it already had, not the time of the repeat.
// VALIDATES: onSessionUp stamps ActivatedAt only on the first activation.
// PREVENTS: D-5, the published subscriber session-up and the registry
// restarting a live session's duration.
// MUTATION: stamping time.Now() whatever wasActive says makes the published
// ActivatedAt the repeat's time.
func TestBridgeRepeatedSessionUpKeepsActivatedAt(t *testing.T) {
	bus := newTestBus()
	reg := subscriber.NewRegistry()
	bridge := newSubscriberBridge(reg, bus, slog.Default())
	defer bridge.stop()

	birth := newFixtureBirth(t)
	id := birth.String()
	first := time.Now().Add(-time.Hour).Truncate(time.Second)
	reg.Add(&subscriber.Session{
		ID: id, L2TPBirth: birth, AccessType: subscriber.AccessL2TP,
		State: subscriber.StateActive, ActivatedAt: first, TunnelID: 1, SessionID: 10,
	})

	var received *subevents.SessionUpPayload
	subevents.SessionUp.Subscribe(bus, func(p *subevents.SessionUpPayload) { received = p })
	if _, err := l2tpevents.SessionUp.Emit(bus, &l2tpevents.SessionUpPayload{
		Birth: birth, SubscriberID: id, TunnelID: 1, SessionID: 10, Interface: "ppp0",
	}); err != nil {
		t.Fatalf("emit session-up: %v", err)
	}

	if received == nil {
		t.Fatal("subscriber session-up event not received")
	}
	if !received.Session.ActivatedAt.Equal(first) {
		t.Fatalf("published ActivatedAt = %v, want the first activation %v", received.Session.ActivatedAt, first)
	}
	stored, ok := reg.Get(id)
	if !ok {
		t.Fatal("session not found in registry")
	}
	if !stored.ActivatedAt.Equal(first) {
		t.Fatalf("registry ActivatedAt = %v, want the first activation %v", stored.ActivatedAt, first)
	}
}

// VALIDATES: AC-27 -- the bridge carries the three facts RADIUS accounting
// reads from the L2TP notices onto the subscriber namespace: the cause the
// reactor named on session-down, and PPP's counter baseline and the L2TP
// Calling Number on session-ip-assigned.
// PREVENTS: an accountant on subevents sending every L2TP Stop with NAS Error,
// every record with no Calling-Station-Id, and no counters for want of a
// baseline (R-14).
func TestSubscriberPayloadsCarryCauseBaselineStation(t *testing.T) {
	birth := newFixtureBirth(t)
	id := birth.String()
	bus := newTestBus()
	reg := subscriber.NewRegistry()

	bridge := newSubscriberBridge(reg, bus, slog.Default())
	defer bridge.stop()

	var assigned *subevents.SessionIPAssignedPayload
	var down *subevents.SessionDownPayload
	subevents.SessionIPAssigned.Subscribe(bus, func(p *subevents.SessionIPAssignedPayload) { assigned = p })
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) { down = p })

	baseline := l2tpevents.MeasuredTrafficCounters(l2tpevents.TrafficTotals{
		RxBytes: 1100, TxBytes: 2200, RxPackets: 11, TxPackets: 22,
	})
	if _, err := l2tpevents.SessionIPAssigned.Emit(bus, &l2tpevents.SessionIPAssignedPayload{
		Birth: birth, SubscriberID: id, TunnelID: 5, SessionID: 1,
		Username: "alice", PeerAddr: "10.0.0.5", PppInterface: "ppp5",
		BaselineCounters: baseline, CallingStationID: "5551234",
	}); err != nil {
		t.Fatalf("emit session-ip-assigned: %v", err)
	}
	if assigned == nil {
		t.Fatal("L2TP session-ip-assigned was not re-emitted on the subscriber namespace")
	}
	if assigned.CallingStationID != "5551234" {
		t.Fatalf("CallingStationID = %q, want the L2TP Calling Number 5551234", assigned.CallingStationID)
	}
	totals, err := assigned.BaselineCounters.Counters()
	if err != nil {
		t.Fatalf("BaselineCounters unavailable on the subscriber payload: %v", err)
	}
	if totals.RxBytes != 1100 || totals.TxBytes != 2200 || totals.RxPackets != 11 || totals.TxPackets != 22 {
		t.Fatalf("BaselineCounters = %+v, want the L2TP payload's 1100/2200/11/22", totals)
	}

	if _, err := l2tpevents.SessionDown.Emit(bus, &l2tpevents.SessionDownPayload{
		Birth: birth, SubscriberID: id, TunnelID: 5, SessionID: 1,
		Username: "alice", Cause: l2tpevents.TerminateCauseLostCarrier,
	}); err != nil {
		t.Fatalf("emit session-down: %v", err)
	}
	if down == nil {
		t.Fatal("L2TP session-down was not re-emitted on the subscriber namespace")
	}
	if down.Cause != l2tpevents.TerminateCauseLostCarrier {
		t.Fatalf("Cause = %d, want Lost Carrier (%d) as the reactor named it",
			down.Cause, l2tpevents.TerminateCauseLostCarrier)
	}
}
