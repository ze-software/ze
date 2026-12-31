// Design: docs/architecture/l2tp/bng-5-pppoe.md -- VPP lifecycle event wiring
// Related: lifecycle.go, register.go -- VPP event to LifecycleSignals mapping

package pppoevpp

import (
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane"
	vppdataplane "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

type vppLifecycleTestBus struct {
	mu       sync.Mutex
	handlers map[[2]string][]func(any)
	active   int
}

func (b *vppLifecycleTestBus) Subscribe(namespace, event string, handler func(any)) func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.handlers == nil {
		b.handlers = make(map[[2]string][]func(any))
	}
	key := [2]string{namespace, event}
	idx := len(b.handlers[key])
	b.handlers[key] = append(b.handlers[key], handler)
	b.active++
	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.handlers[key][idx] = nil
			b.active--
		})
	}
}

func (b *vppLifecycleTestBus) Emit(namespace, event string, payload any) (int, error) {
	b.mu.Lock()
	handlers := append([]func(any){}, b.handlers[[2]string{namespace, event}]...)
	b.mu.Unlock()
	delivered := 0
	for _, h := range handlers {
		if h != nil {
			h(payload)
			delivered++
		}
	}
	return delivered, nil
}

func (b *vppLifecycleTestBus) activeCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.active
}

func TestVPPEventsDriveLifecycle(t *testing.T) {
	backend, err := dataplane.LookupSessionDataplane(vppdataplane.Name)
	if err != nil {
		t.Fatal(err)
	}
	bus := &vppLifecycleTestBus{}
	watch, supported, err := backend.WatchLifecycle(bus)
	if err != nil {
		t.Fatal(err)
	}
	if !supported {
		t.Fatal("expected VPP backend to declare changing lifecycle support")
	}
	if bus.activeCount() != 8 {
		t.Fatalf("active subscriptions=%d, want 8", bus.activeCount())
	}

	if !watch.Admit(watch.Snapshot()) {
		t.Fatal("initial Admit failed")
	}

	// Form 1: lost -> Hold, adopted -> ResumeRequested -> Admit.
	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventLost, vppevents.LostPayload{Cause: vppevents.LossCauseAliveTest}); err != nil {
		t.Fatal(err)
	}
	if obs := watch.Snapshot(); !obs.Held() || obs.Unavailable() {
		t.Fatalf("after EventLost: held=%v unavailable=%v", obs.Held(), obs.Unavailable())
	}
	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventAdopted, nil); err != nil {
		t.Fatal(err)
	}
	obs := watch.Snapshot()
	if !obs.ResumeRequested() {
		t.Fatalf("after EventAdopted: resumeRequested=%v", obs.ResumeRequested())
	}
	if !watch.Admit(obs) {
		t.Fatal("Admit after EventAdopted failed")
	}

	// Escalation from Hold -> Disconnected -> Reconnected.
	_, _ = bus.Emit(vppevents.Namespace, vppevents.EventLost, nil)
	_, _ = bus.Emit(vppevents.Namespace, vppevents.EventDisconnected, nil)
	obs = watch.Snapshot()
	if !obs.Unavailable() || obs.LossSequence() != 1 {
		t.Fatalf("after EventDisconnected: unavailable=%v loss=%d", obs.Unavailable(), obs.LossSequence())
	}
	_, _ = bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "{}")
	obs = awaitLifecycleCondition(t, watch, func(o dataplane.LifecycleObservation) bool {
		return o.RetryRequested()
	})
	if !watch.Admit(obs) {
		t.Fatal("expected Reconnected recovery Admit")
	}

	// Withdrawn -> Recovered.
	_, _ = bus.Emit(vppevents.Namespace, vppevents.EventWithdrawn, vppevents.WithdrawnPayload{Reason: vppevents.WithdrawReasonRecoveryDeadline})
	if obs := watch.Snapshot(); !obs.Unavailable() || obs.LossSequence() != 2 {
		t.Fatalf("after EventWithdrawn: unavailable=%v loss=%d", obs.Unavailable(), obs.LossSequence())
	}
	_, _ = bus.Emit(vppevents.Namespace, vppevents.EventRecovered, nil)
	obs = watch.Snapshot()
	if !obs.RetryRequested() || !watch.Admit(obs) {
		t.Fatalf("expected Recovered Admit: retry=%v", obs.RetryRequested())
	}

	// Disconnected -> Connected.
	_, _ = bus.Emit(vppevents.Namespace, vppevents.EventDisconnected, nil)
	if obs := watch.Snapshot(); !obs.Unavailable() || obs.LossSequence() != 3 {
		t.Fatalf("after second EventDisconnected: unavailable=%v loss=%d", obs.Unavailable(), obs.LossSequence())
	}
	_, _ = bus.Emit(vppevents.Namespace, vppevents.EventConnected, "{}")
	obs = awaitLifecycleCondition(t, watch, func(o dataplane.LifecycleObservation) bool {
		return o.RetryRequested()
	})
	if !watch.Admit(obs) {
		t.Fatal("expected Connected Admit")
	}

	// Close unsubscribes all handlers and seals further events.
	watch.Close()
	if bus.activeCount() != 0 {
		t.Fatalf("active subscriptions after Close=%d, want 0", bus.activeCount())
	}
	_, _ = bus.Emit(vppevents.Namespace, vppevents.EventDisconnected, nil)
	if !watch.Snapshot().Closed() {
		t.Fatal("expected watch to stay Closed after post-Close event")
	}
}

func TestVPPForm1HoldIgnoresFollowDataplaneRestoredUntilAdopted(t *testing.T) {
	backend, err := dataplane.LookupSessionDataplane(vppdataplane.Name)
	if err != nil {
		t.Fatal(err)
	}
	bus := &vppLifecycleTestBus{}
	watch, _, err := backend.WatchLifecycle(bus)
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close()
	if !watch.Admit(watch.Snapshot()) {
		t.Fatal("initial Admit failed")
	}

	_, _ = bus.Emit(vppevents.Namespace, vppevents.EventLost, vppevents.LostPayload{Cause: vppevents.LossCauseAliveTest})
	_, _ = bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "{}")
	// sleep(no-signal): FollowDataplaneRestored runs on async bus delivery and exposes no completion signal when EventReconnected is ignored under EventLost
	time.Sleep(30 * time.Millisecond)
	if obs := watch.Snapshot(); !obs.Held() || obs.ResumeRequested() {
		t.Fatalf("FollowDataplaneRestored during EventLost prematurely left Held: held=%v resume=%v", obs.Held(), obs.ResumeRequested())
	}

	_, _ = bus.Emit(vppevents.Namespace, vppevents.EventAdopted, nil)
	obs := watch.Snapshot()
	if !obs.ResumeRequested() || !watch.Admit(obs) {
		t.Fatalf("expected EventAdopted -> ResumeRequested -> Admit, got resume=%v", obs.ResumeRequested())
	}
}

func awaitLifecycleCondition(t *testing.T, watch *dataplane.LifecycleWatch, pred func(dataplane.LifecycleObservation) bool) dataplane.LifecycleObservation {
	t.Helper()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for {
		obs := watch.Snapshot()
		if pred(obs) {
			return obs
		}
		select {
		case <-watch.Changed():
		case <-deadline.C:
			t.Fatalf("timed out waiting for lifecycle condition: held=%v unavailable=%v resume=%v retry=%v closed=%v",
				obs.Held(), obs.Unavailable(), obs.ResumeRequested(), obs.RetryRequested(), obs.Closed())
		}
	}
}
