// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- traffic control after a VPP restart or adoption
// Related: restored_linux.go -- forgetRestartedProcess, followRestoredInterfacesOn

//go:build linux

package trafficvpp

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.fd.io/govpp/binapi/interface_types"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/ze"
)

var errTestNoProcess = errors.New("the connected process has no identity")

// unidentifiedVPP is a connection whose process cannot be told from the last.
// A process lease needs a live VPP peer, so a unit test has no other one.
type unidentifiedVPP struct{}

func (unidentifiedVPP) ConnectionGeneration() (uint64, error) { return 1, nil }

func (unidentifiedVPP) RetainProcessForGeneration(uint64) (*vppcomp.ProcessLease, error) {
	return nil, errTestNoProcess
}

// VALIDATES: R-5 "Ze puts back everything it had configured": the apply that
// follows a VPP restart binds the classify tables again and deletes no table.
// PREVENTS: a delete sent for a table index of the old process, which in the new
// one names nothing or a table of another owner.
func TestApplyAfterAVPPRestartStartsFromNothing(t *testing.T) {
	b := newOpsBackend()
	before := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	before.nextTableIdx = 40
	if err := applyWithOpsLocked(b, before, eth0OneClassProtoHTB()); err != nil {
		t.Fatalf("apply before the restart: %v", err)
	}
	if before.countPrefix("polClassify:") == 0 {
		t.Fatalf("the first apply bound no classify table, calls: %v", before.calls)
	}

	b.mu.Lock()
	err := b.forgetRestartedProcess(unidentifiedVPP{})
	b.mu.Unlock()
	if !errors.Is(err, errTestNoProcess) {
		t.Fatalf("forgetRestartedProcess = %v, want %v", err, errTestNoProcess)
	}
	if len(b.interfaceClassifyBindings) != 0 {
		t.Errorf("classify bindings of the old process are kept: %v", b.interfaceClassifyBindings)
	}
	if len(b.interfaceOutputPolicers) != 0 {
		t.Errorf("policer indexes of the old process are kept: %v", b.interfaceOutputPolicers)
	}
	if len(b.interfaceQdiscTypes) != 0 {
		t.Errorf("qdisc types of the old process are kept: %v", b.interfaceQdiscTypes)
	}

	after := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 9})
	if err := applyWithOpsLocked(b, after, eth0OneClassProtoHTB()); err != nil {
		t.Fatalf("apply after the restart: %v", err)
	}
	if after.countPrefix("polClassify:") == 0 {
		t.Errorf("the restarted VPP got no classify binding, calls: %v", after.calls)
	}
	if got := after.countPrefix("clTable:del"); got != 0 {
		t.Errorf("%d classify table delete(s) sent to the restarted VPP, want 0, calls: %v", got, after.calls)
	}
}

type trafficAdoptedSub struct {
	id uint64
	fn func(any)
}

type trafficAdoptedBus struct {
	mu     sync.Mutex
	nextID uint64
	subs   map[string][]trafficAdoptedSub
}

var _ ze.EventBus = (*trafficAdoptedBus)(nil)

func newTrafficAdoptedBus() *trafficAdoptedBus {
	return &trafficAdoptedBus{subs: make(map[string][]trafficAdoptedSub)}
}

func (b *trafficAdoptedBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	k := namespace + ":" + eventType
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.subs[k] = append(b.subs[k], trafficAdoptedSub{id: id, fn: handler})
	b.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			list := b.subs[k]
			for i := range list {
				if list[i].id == id {
					b.subs[k] = slices.Delete(list, i, i+1)
					break
				}
			}
			b.mu.Unlock()
		})
	}
}

func (b *trafficAdoptedBus) Emit(namespace, eventType string, payload any) (int, error) {
	k := namespace + ":" + eventType
	b.mu.Lock()
	list := slices.Clone(b.subs[k])
	b.mu.Unlock()
	for _, s := range list {
		s.fn(payload)
	}
	return len(list), nil
}

// VALIDATES: spec-vpp-failure-lifecycle D-8 (Phase 5) -- emitting vpp/adopted
// triggers traffic/vpp's RestoreFollower and reapply preserves same-process
// policer and classify table state cleanly.
// PREVENTS: form-1 adoption failing to reapply VPP traffic control.
func TestTrafficVPPAdoptedReappliesConfig(t *testing.T) {
	b := newOpsBackend()
	ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	if err := applyWithOpsLocked(b, ops, eth0OneClassProtoHTB()); err != nil {
		t.Fatalf("initial apply: %v", err)
	}

	bus := newTrafficAdoptedBus()
	var calls atomic.Int32
	done := make(chan error, 1)
	follower := followRestoredInterfacesOn(bus, func() error {
		calls.Add(1)
		err := applyWithOpsLocked(b, ops, eth0OneClassProtoHTB())
		done <- err
		return err
	})
	t.Cleanup(func() {
		follower.Stop()
		follower.Wait()
	})

	delivered, err := bus.Emit(vppevents.Namespace, vppevents.EventAdopted, "")
	if err != nil {
		t.Fatalf("Emit(EventAdopted): %v", err)
	}
	if delivered != 1 {
		t.Fatalf("delivered = %d, want 1", delivered)
	}

	select {
	case applyErr := <-done:
		if applyErr != nil {
			t.Fatalf("reapply on EventAdopted failed: %v", applyErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for traffic reapply on EventAdopted")
	}

	if calls.Load() != 1 {
		t.Fatalf("reapply calls = %d, want 1", calls.Load())
	}
	if len(b.interfaceClassifyBindings) == 0 {
		t.Fatal("expected classify bindings preserved after same-process adoption reapply")
	}
}
