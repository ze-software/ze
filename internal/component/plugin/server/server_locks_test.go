// Design: docs/architecture/api/process-protocol.md -- internal Server lock hierarchy and state encapsulation
//
// VALIDATES: concurrent reload, restart, removal, route-install, doctor-worker,
// drain, drift, inspect, and participant-filter operations stay race-free and
// zero-value safe across all encapsulated Server sub-structs under -race.
// PREVENTS: lock-order regressions, data races, or nil-map panics on zero-value
// &Server{} literals after moving flat mutexes into lock-owning sub-structs.

package server

import (
	"context"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestReloadAndRestartUnderEncapsulatedServerLocks exercises concurrent access
// across the encapsulated lock-owning sub-structs on a zero-value Server:
// reloadCoordinator, removalTracker, routeInstallTable, doctorWorkerPool,
// drainTracker, driftRegistry, inspectTracker, filterPushPool, and the smaller
// state holders (roleGraphCache, acceptedExternalSet, coordinatorSlot,
// runtimeFamilyRegistry, runningSelectionState, advertisedClaimRegistry,
// busCatalogState).
func TestReloadAndRestartUnderEncapsulatedServerLocks(t *testing.T) {
	// Zero-value Server proves every sub-struct initializes its maps lazily.
	s := &Server{}

	procA := process.NewProcess(plugin.PluginConfig{Name: "alpha"})
	procB := process.NewProcess(plugin.PluginConfig{Name: "beta"})
	procC := process.NewProcess(plugin.PluginConfig{Name: "gamma"})

	protoA := redistevents.RegisterProtocol("encap-locks-a")
	protoB := redistevents.RegisterProtocol("encap-locks-b")
	sharedKey := routeKey{
		table:  networkinstance.DefaultTableID,
		fam:    family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
		prefix: netip.MustParsePrefix("198.51.100.0/24"),
		source: protoA,
	}
	otherKey := routeKey{
		table:  networkinstance.DefaultTableID,
		fam:    family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
		prefix: netip.MustParsePrefix("203.0.113.0/24"),
		source: protoB,
	}

	const iterations = 40
	var wg sync.WaitGroup

	// 1. reloadCoordinator: transaction lock acquire/release, generation and
	// history updates, read preview counters, stall override, and unsettled reads.
	wg.Go(func() {
		for i := range iterations {
			if s.reload.tryAcquire() {
				s.reload.advanceAppliedGen()
				s.reload.incReadPreviewCompiles()
				s.reload.setStallThreshold(time.Duration(i+1) * time.Millisecond)
				_ = s.reload.stallLimit(txLockStallThreshold)
				s.reload.release()
			}
			s.MarkReloadProcessedWithRecord(ReloadRecord{
				OpID:    "op-encap",
				Outcome: ReloadOutcomeApplied,
			})
			_, _, _, _ = s.ReloadStatusWithOp()
			_ = s.ReloadHistory(8, "")
			_ = s.ConfigUnsettled()
		}
	})
	wg.Go(func() {
		for range iterations {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			if err := s.reload.acquireFor(ctx, txHolder{work: txWorkPluginRestart, plugin: "alpha"}); err == nil {
				_ = s.reload.holderSnapshot()
				_ = s.AppliedGen()
				_ = s.ReadPreviewCompileCount()
				s.reload.release()
			}
			cancel()
		}
	})

	// 2. removalTracker: accept and reject scopes, unconfigure-on-accept,
	// held-down-on-reject, and Configure authority scopes.
	wg.Go(func() {
		for range iterations {
			acceptScope := &reloadAcceptance{done: make(chan struct{})}
			rejectScope := &reloadAcceptance{done: make(chan struct{})}

			s.removals.setForTest(procA, &pluginRemoval{scope: acceptScope, stopped: true, done: make(chan struct{})})
			s.removals.addUnconfigureOnAccept(acceptScope, "alpha-down")
			s.removals.recordHeldDown(acceptScope, map[string]*heldDownPlugin{"alpha-held": {started: true}}, true)
			_ = s.removals.isPending(procA)
			_ = s.removals.isPendingByName("alpha")
			_ = s.removals.isRemovedForScope(procA, acceptScope)
			_ = s.removals.heldDownOrUnconfigureNames(acceptScope)

			finalized, uncfg, rejected := s.removals.finishScope(acceptScope, true)
			assert.Contains(t, finalized, "alpha")
			assert.Contains(t, uncfg, "alpha-down")
			assert.Empty(t, rejected)
			s.removals.dropHeldDown(acceptScope)

			s.removals.setForTest(procB, &pluginRemoval{scope: rejectScope, stopped: true, done: make(chan struct{})})
			s.removals.addUnconfigureOnAccept(rejectScope, "beta-down")
			s.removals.recordHeldDown(rejectScope, map[string]*heldDownPlugin{"beta-held": {started: true}}, true)
			finRej, uncfgRej, rejMap := s.removals.finishScope(rejectScope, false)
			assert.Empty(t, finRej)
			assert.Contains(t, uncfgRej, "beta-down")
			assert.Contains(t, rejMap, procB)
			s.removals.finishRecovery(procB, rejMap[procB], nil)
			s.removals.dropHeldDown(rejectScope)

			_ = s.removals.bindConfigureConfig([]*process.Process{procC}, configureConfig{tree: map[string]any{"k": "v"}})
			_, _ = s.removals.configureConfigFor(procC)
			s.removals.clearConfigureConfig([]*process.Process{procC})
		}
	})

	// 3. routeInstallTable: concurrent install/remove ownership transfer under
	// strict applyMu -> mu order plus lazy counter initialization.
	wg.Go(func() {
		for range iterations {
			_, _ = s.routes.install("alpha", func() ([]routeKey, error) {
				return []routeKey{sharedKey}, nil
			})
			_ = s.routes.hasRoute("alpha", sharedKey)
			_ = s.routes.snapshotKeys("alpha")
			_ = s.routes.remove("alpha", []routeKey{sharedKey}, func([]routeKey) {})
			_ = s.routes.counter(nil)
		}
	})
	wg.Go(func() {
		for range iterations {
			_, _ = s.routes.install("beta", func() ([]routeKey, error) {
				return []routeKey{sharedKey, otherKey}, nil
			})
			_ = s.routes.hasPlugin("beta")
			_ = s.routes.remove("beta", []routeKey{sharedKey, otherKey}, func([]routeKey) {})
		}
	})

	// 4. doctorWorkerPool: concurrent add/lookup/notify/remove.
	wg.Go(func() {
		for range iterations {
			w := newDoctorWorker("alpha", nil)
			s.doctorWorkers.add(procA, w)
			_ = s.doctorWorkers.get(procA)
			_ = s.doctorWorkers.count()
			s.doctorWorkers.remove(procA)
		}
	})
	wg.Go(func() {
		for range iterations {
			w, notify := s.doctorWorkers.getOrNotify(procA)
			if w == nil && notify != nil {
				select {
				case <-notify:
				case <-time.After(5 * time.Millisecond):
				}
			}
		}
	})

	// 5. drainTracker: concurrent add/snapshot/get/remove.
	wg.Go(func() {
		for range iterations {
			s.drain.add(procB, &drainCaller{plugin: "beta", budget: time.Second})
			s.drain.add(procA, &drainCaller{plugin: "alpha", budget: 2 * time.Second})
			snap := s.drain.snapshot()
			for i := 1; i < len(snap); i++ {
				assert.LessOrEqual(t, snap[i-1].plugin, snap[i].plugin)
			}
			_ = s.drain.get(procA)
			_ = s.drain.count()
			s.drain.remove(procA)
			s.drain.remove(procB)
		}
	})

	// 6. driftRegistry: concurrent register/prune/snapshot/unregister.
	wg.Go(func() {
		live := map[*process.Process]struct{}{procA: {}, procB: {}}
		for range iterations {
			_ = s.drift.register(procA, []string{"firewall"}, nil, live)
			_ = s.drift.register(procB, []string{"fib-kernel"}, nil, live)
			_ = s.drift.snapshotTargets(live, []*process.Process{procA, procB}, "")
			_ = s.drift.count()
			s.drift.unregister(procA)
			s.drift.unregister(procB)
		}
	})

	// 7. inspectTracker: concurrent refcounted slot acquire/release at cap.
	wg.Go(func() {
		for range iterations {
			releases := make([]func(), 0, runtimeInspectMaxInFlight)
			for range runtimeInspectMaxInFlight {
				rel, ok := s.inspect.acquire(procA, runtimeInspectMaxInFlight)
				if ok {
					releases = append(releases, rel)
				}
			}
			for _, rel := range releases {
				rel()
				// Second call must be idempotent and never underflow.
				rel()
			}
			_ = s.inspect.count()
		}
	})

	// 8. filterPushPool: per-connection worker start, reuse, replacement, and
	// clean stop joining all goroutines.
	workerCtx, cancelWorkers := context.WithCancel(t.Context())
	defer cancelWorkers()
	wg.Go(func() {
		for range iterations {
			w := s.filterPush.getOrStart(
				procA,
				nil,
				func() context.Context { return workerCtx },
				func(w *participantFilterWorker) {
					defer s.filterPush.removeIfCurrent(w)
					<-w.ctx.Done()
				},
			)
			if w != nil {
				w.cancel()
			}
		}
	})

	// 9. Remaining leaf state holders: roleGraphCache, acceptedExternalSet,
	// coordinatorSlot, runtimeFamilyRegistry, runningSelectionState,
	// advertisedClaimRegistry, busCatalogState.
	wg.Go(func() {
		emptyGraph := busgraph.EmptyDeliveryGraph()
		defaultScope := networkinstance.DefaultScope()
		for range iterations {
			entry, hit := s.roleGraphs.lookupOrInsert(emptyGraph, plugin.BusConfig{}, nil, func() bool { return true })
			if hit {
				<-entry.ready
			} else {
				close(entry.ready)
			}
			_ = s.roleGraphs.latest()

			s.acceptedExternal.set(map[string]plugin.PluginConfig{
				"ext-a": {Name: "ext-a", Run: "/usr/bin/true"},
			})
			_, _ = s.acceptedExternal.get("ext-a")
			_ = s.acceptedExternal.names()
			s.acceptedExternal.clear()

			s.coordinator.set(plugin.NewStartupCoordinator(1))
			_ = s.coordinator.get()
			s.coordinator.set(nil)

			s.runtimeFamilies.add("alpha", []family.FamilyRegistration{{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast, AFIName: "ipv4", SAFIName: "unicast"}})
			_ = s.runtimeFamilies.take("alpha")

			s.runningSelection.store([]plugin.PluginConfig{{Name: "alpha"}}, true)
			_, _ = s.runningSelection.get()

			scope := claimScope{instance: defaultScope, token: "bgp-replay"}
			s.advertisedClaims.record(scope, "alpha")
			_ = s.advertisedClaims.allByToken()
			_ = s.advertisedClaims.byTokenInInstance(defaultScope)
			_ = s.advertisedClaims.claimantsForScope(scope)
			s.advertisedClaims.replace(defaultScope, "alpha", map[string]bool{"bgp-replay": true})
			s.advertisedClaims.retract(scope, "alpha")

			s.busCatalog.set("alpha", []rpc.MessageSendDecl{{Message: "custom:ping"}})
			s.busCatalog.forEach(func(string, []rpc.MessageSendDecl) {})
			s.busCatalog.delete("alpha")
		}
	})

	wg.Wait()
	s.filterPush.stop()

	// Verify final post-test state is settled and clean.
	require.Equal(t, 0, s.inspect.count(), "all inspect slots must be released and pruned")
	require.Equal(t, 0, s.drain.count(), "all drain callers must be removed")
	require.Equal(t, 0, s.doctorWorkers.count(), "all doctor workers must be removed")
	require.Equal(t, 0, s.drift.count(), "all drift subsystems must be unregistered")
	require.False(t, s.routes.hasPlugin("alpha"), "alpha routes must be withdrawn")
	require.False(t, s.routes.hasPlugin("beta"), "beta routes must be withdrawn")
	require.GreaterOrEqual(t, s.AppliedGen(), uint64(1), "appliedGen must advance")
	gen, outcome, _, opID := s.ReloadStatusWithOp()
	require.Equal(t, uint64(iterations), gen)
	require.Equal(t, ReloadOutcomeApplied, outcome)
	require.Equal(t, "op-encap", opID)
}
