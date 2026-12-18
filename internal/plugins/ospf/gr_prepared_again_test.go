// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- a second preparation replaces the first.
// Related: gr_restarter.go -- prepareRestart, openPreparation and nextGrace, the code these tests drive.
// Related: gr_prepared_test.go -- one preparation and its end.
// Related: drain_test.go -- setupDrainEngine, the engine with a Full neighbor.
//
// VALIDATES: a graceful restart prepared again before the first one ended keeps a forwarding
// table that is up to date, and gives this router and its helpers the same grace period. One
// that is refused, or that meets the end of the first, leaves the one in force whole.
// PREVENTS: a command right before a daemon restart leaving stale routes in the kernel, a router
// that counts on helpers which stopped helping, and a next start that is cold although the
// forwarding table was kept.
package ospf

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"

	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// grClock replaces the clock of e's graceful-restart manager. The test moves it between two
// calls, never while another goroutine reads it.
func grClock(e *engine) *time.Time {
	now := time.Unix(1_000_000, 0)
	e.gr.now = func() time.Time { return now }
	return &now
}

// grFamilyCases names the subtest of each OSPF version.
var grFamilyCases = []struct {
	name string
	v6   bool
}{{"v2", false}, {"v3", true}}

// requirePreparedUntil fails unless e keeps its forwarding table for a restart whose saved fact
// and shown state both end at end and carry reason.
func requirePreparedUntil(t *testing.T, e *engine, end time.Time, reason uint8) {
	t.Helper()
	if !e.gr.suppressInstall() {
		t.Fatal("the engine does not keep its forwarding table")
	}
	fact, _, err := readRestartFact(context.Background(), e.state, e.grFactKey())
	if err != nil {
		t.Fatalf("read the restart fact: %v", err)
	}
	if !fact.Restarting {
		t.Fatal("no restart fact is in force, so the next start would be cold")
	}
	if fact.GraceEndUnix != end.Unix() || fact.Reason != reason {
		t.Fatalf("restart fact ends at %d with reason %d, want %d and %d", fact.GraceEndUnix, fact.Reason, end.Unix(), reason)
	}
	if snap := e.grSnapshot(); snap.GraceEndUnix != end.Unix() || snap.Reason != reason {
		t.Fatalf("shown state = %+v, want the end %d and reason %d", snap, end.Unix(), reason)
	}
}

// TestSecondPreparationRestartsTheGracePeriod prepares twice with the same reason, so that the
// second Grace-LSA has the contents of the first. The helpers count from a new instance, and
// this router moves its own end with them.
func TestSecondPreparationRestartsTheGracePeriod(t *testing.T) {
	for _, tc := range grFamilyCases {
		t.Run(tc.name, func(t *testing.T) {
			e, _, _ := setupDrainEngine(t, tc.v6, grTestConfig())
			e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
			timers := grCaptureTimers(e.gr)
			now := grClock(e)
			first, err := e.gr.prepareRestart(grReasonReload)
			if err != nil {
				t.Fatalf("first prepareRestart: %v", err)
			}
			if len(first) != 1 || !first[0].Installed {
				t.Fatalf("precondition: first preparation = %+v, want one Grace-LSA sent", first)
			}
			*now = now.Add(100 * time.Second)

			second, err := e.gr.prepareRestart(grReasonReload)

			if err != nil {
				t.Fatalf("second prepareRestart: %v", err)
			}
			if len(second) != 1 || !second[0].Installed {
				t.Fatalf("second preparation = %+v, want a new Grace-LSA", second)
			}
			if got, want := second[0].Header.Sequence, first[0].Header.Sequence.Next(); got != want {
				t.Fatalf("second Grace-LSA sequence = %v, want %v", got, want)
			}
			end := now.Add(120 * time.Second)
			requirePreparedUntil(t, e, end, grReasonReload)
			timers.fire(t, 0)
			requirePreparedUntil(t, e, end, grReasonReload)
			timers.fire(t, 1)
			requireNoGracefulState(t, e)
		})
	}
}

// TestSecondPreparationRefreshesRoutes withdraws a route after the first preparation, which
// keeps it. The second one must not keep it across the restart (RFC 3623 Section 2.1).
func TestSecondPreparationRefreshesRoutes(t *testing.T) {
	e := rfc3623PendingEngine(t)
	if _, err := e.gr.prepareRestart(grReasonReload); err != nil {
		t.Fatalf("first prepareRestart: %v", err)
	}
	self, peer := types.RouterID{10, 0, 0, 1}, types.RouterID{10, 0, 0, 2}
	withdrawn := bgplsReachabilityRouter(peer, packet.RouterLink{Type: packet.RouterLinkTypeP2P,
		LinkID: types.LinkStateID(self), LinkData: [4]byte{10, 0, 0, 2}, Metric: 10})
	withdrawn.Header.Sequence++
	if !e.lsdb.Install(types.BackboneArea, withdrawn) {
		t.Fatal("install the peer router-LSA without the stub")
	}
	e.spf.Run()
	if !rfc3623RouteInstalled(t) {
		t.Fatalf("precondition: %s was withdrawn while the first preparation was in force", rfc3623PendingRoute)
	}

	if _, err := e.gr.prepareRestart(grReasonReload); err != nil {
		t.Fatalf("second prepareRestart: %v", err)
	}

	if rfc3623RouteInstalled(t) {
		t.Fatalf("%s is still in the Loc-RIB after the second preparation", rfc3623PendingRoute)
	}
	if !e.gr.suppressInstall() {
		t.Fatal("the second preparation does not keep the forwarding table")
	}
}

// TestSecondPreparationFreesTheLabelOfALostNeighbor is the same for the Adj-SID of a neighbor
// lost after the first preparation.
func TestSecondPreparationFreesTheLabelOfALostNeighbor(t *testing.T) {
	l := newSRLive(t, &srCaptureBus{}, srLiveConfig)
	l.neighborFull(t)
	l.prepare(t)
	l.neighbors.NeighborDown(bfdTestIface, ownSIDPeer)
	adj, kept := l.srAdj.adjFor(bfdTestIface, ownSIDPeer)
	if !kept {
		t.Fatal("precondition: the first preparation did not keep the Adj-SID")
	}

	if res := l.grPrepare(); !res.Prepared {
		t.Fatalf("second preparation = %+v, want it prepared", res)
	}

	if left, still := l.srAdj.adjFor(bfdTestIface, ownSIDPeer); still {
		t.Fatalf("Adj-SID %+v still advertised for a lost neighbor", left)
	}
	pops, _ := ownSIDWanted(l.srAdj.fib)
	if _, wanted := pops[adj.Label]; wanted {
		t.Fatalf("the label entry %d of the lost neighbor is still wanted", adj.Label)
	}
	if !l.gr.suppressInstall() {
		t.Fatal("the second preparation does not keep the forwarding table")
	}
}

// TestSecondPreparationWithinMinLSIntervalKeepsTheGraceEnd is the operator command followed at
// once by a daemon restart, whose drain prepares with another reason. OSPF may not send another
// Grace-LSA yet, so both sides keep the first end, and the drain waits for the acknowledgement
// of the Grace-LSA the neighbor was sent.
func TestSecondPreparationWithinMinLSIntervalKeepsTheGraceEnd(t *testing.T) {
	for _, tc := range grFamilyCases {
		t.Run(tc.name, func(t *testing.T) {
			peer, peerAddr := types.RouterID{10, 0, 0, 2}, netip.MustParseAddr("192.0.2.2")
			if tc.v6 {
				peerAddr = netip.MustParseAddr("fe80::2")
			}
			e, self, logs := setupDrainEngine(t, tc.v6, grTestConfig())
			now := grClock(e)
			driveDrainNeighborFull(t, e, "eth0", self, peer, peerAddr, true)
			end := now.Add(120 * time.Second)
			if res := e.grPrepare(); !res.Prepared {
				t.Fatalf("precondition: the command did not prepare a restart: %+v", res)
			}
			*now = now.Add(2 * time.Second)

			results, err := e.gr.prepareRestart(grReasonSoftwareRestart)

			if err != nil {
				t.Fatalf("second prepareRestart: %v", err)
			}
			requirePreparedUntil(t, e, end, grReasonReload)
			if len(results) != 1 || results[0].Installed || !results[0].Held {
				t.Fatalf("second preparation = %+v, want the Grace-LSA of the first held", results)
			}
			pairs := buildGraceWaitSet(e, results)
			if len(pairs) != 1 || pairs[0].routerID != peer {
				t.Fatalf("the drain waits for %+v, want neighbor %s; logs:\n%s", pairs, peer, logs.String())
			}
		})
	}
}

// grHookStore is a state store that runs afterPut once, behind the next write, and refuses
// every write while putErr is set.
type grHookStore struct {
	*fakeGRStore
	afterPut func()
	putErr   error
}

func (s *grHookStore) StatePut(ctx context.Context, name string, data []byte) error {
	if s.putErr != nil {
		return s.putErr
	}
	err := s.fakeGRStore.StatePut(ctx, name, data)
	if hook := s.afterPut; hook != nil {
		s.afterPut = nil
		hook()
	}
	return err
}

// TestSecondPreparationIsWholeForWhatEndsTheFirst lets the first grace timer, or the plugin
// exit, come while the second preparation has saved its fact and not yet raised the graceful
// stop. Method: the state store starts it there. It runs to its end at once when nothing holds
// it back, and on its own goroutine when the preparation does. The forwarding table must be
// kept when it returns, and the saved fact must be the second one's.
func TestSecondPreparationIsWholeForWhatEndsTheFirst(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(m *grManager, firstTimer func())
	}{
		{"grace timer", func(_ *grManager, firstTimer func()) { firstTimer() }},
		{"plugin exit", func(m *grManager, _ func()) { m.stop() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _, _ := setupDrainEngine(t, false, grTestConfig())
			e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
			store := &grHookStore{fakeGRStore: newFakeGRStore()}
			e.state = store
			timers := grCaptureTimers(e.gr)
			now := grClock(e)
			if _, err := e.gr.prepareRestart(grReasonReload); err != nil {
				t.Fatalf("first prepareRestart: %v", err)
			}
			if len(timers.armed) != 1 {
				t.Fatalf("precondition: %d grace timers armed, want 1", len(timers.armed))
			}
			firstTimer := timers.armed[0]
			*now = now.Add(100 * time.Second)
			var (
				running sync.WaitGroup
				kept    bool
			)
			end := func() {
				tc.end(e.gr, firstTimer)
				kept = e.gr.suppressInstall()
			}
			store.afterPut = func() {
				if e.gr.transition.TryLock() {
					e.gr.transition.Unlock()
					end()
					return
				}
				running.Go(end)
			}

			_, err := e.gr.prepareRestart(grReasonReload)
			running.Wait()

			if err != nil {
				t.Fatalf("second prepareRestart: %v", err)
			}
			if !kept {
				t.Fatal("the forwarding table was released in the middle of the second preparation")
			}
			requirePreparedUntil(t, e, now.Add(120*time.Second), grReasonReload)
		})
	}
}

// TestRefusedPreparationKeepsTheOneInForce refuses a second preparation, because the engine is
// stopping or because its fact cannot be saved. The engine keeps its forwarding table for the
// first one, so the fact of the first one must still be there for the next start.
func TestRefusedPreparationKeepsTheOneInForce(t *testing.T) {
	errPut := errors.New("the state store refuses the write")
	for _, tc := range []struct {
		name   string
		refuse func(m *grManager, store *grHookStore)
		want   error
	}{
		{"engine stopping", func(m *grManager, _ *grHookStore) { m.stop() }, errGREngineStopped},
		{"fact not saved", func(_ *grManager, store *grHookStore) { store.putErr = errPut }, errPut},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _, _ := setupDrainEngine(t, false, grTestConfig())
			store := &grHookStore{fakeGRStore: newFakeGRStore()}
			e.state = store
			now := grClock(e)
			end := now.Add(120 * time.Second)
			if _, err := e.gr.prepareRestart(grReasonReload); err != nil {
				t.Fatalf("first prepareRestart: %v", err)
			}
			*now = now.Add(100 * time.Second)
			tc.refuse(e.gr, store)

			_, err := e.gr.prepareRestart(grReasonSoftwareRestart)

			if !errors.Is(err, tc.want) {
				t.Fatalf("second prepareRestart = %v, want %v", err, tc.want)
			}
			requirePreparedUntil(t, e, end, grReasonReload)
		})
	}
}

// TestPreparationRefusedDuringARestart proves an engine still in a graceful restart prepares no
// other one: it installs no route, so its forwarding table is not up to date (RFC 3623 Section
// 2.1). The restart in force keeps its grace end and its own exit.
func TestPreparationRefusedDuringARestart(t *testing.T) {
	e, _, _ := setupDrainEngine(t, false, grTestConfig())
	timers := grCaptureTimers(e.gr)
	end := grClock(e).Add(60 * time.Second)
	e.gr.enterRestart(end, grReasonSoftwareRestart, nil)

	if _, err := e.gr.prepareRestart(grReasonReload); !errors.Is(err, errGRInRestart) {
		t.Fatalf("prepareRestart during a restart = %v, want %v", err, errGRInRestart)
	}

	if snap := e.grSnapshot(); snap.GraceEndUnix != end.Unix() || snap.Reason != grReasonSoftwareRestart {
		t.Fatalf("shown state = %+v, want the restart in force unchanged", snap)
	}
	if lsas := e.lsdb.LinkLSAs("eth0"); len(lsas) != 0 {
		t.Fatalf("link LSAs = %+v, want no Grace-LSA for a refused preparation", lsas)
	}
	timers.fire(t, 0)
	requireNoGracefulState(t, e)
}
