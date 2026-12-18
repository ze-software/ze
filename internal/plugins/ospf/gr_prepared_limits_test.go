// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- when a preparation is refused, and the stop.
// Related: gr_restarter.go -- openPreparation and graceLSAWait, the refusal.
// Related: instance.go -- shutdown, the order of the stop.
// Related: gr_prepared_again_test.go -- a second preparation while the first is in force.
//
// VALIDATES: a graceful restart is prepared only when OSPF may send its Grace-LSAs, and an engine
// that stops ends every preparation before it takes a link down. A prepared restart that does not
// take place is reported to the operator.
// PREVENTS: a command that answers "prepared" although no neighbor was asked to help, and a
// virtual link lost while a preparation has the suppression lifted.
package ospf

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
)

// TestPreparationThatCouldSendNoGraceLSAIsRefused lets a graceful restart of 2 seconds end, and
// prepares another one 3 seconds after its Grace-LSA, within the MinLSInterval of 5 seconds. The
// command must refuse and change nothing, and must prepare with a Grace-LSA once the time it
// names has passed. Method: the bubble's clock runs the grace timer and the LSDB alike.
func TestPreparationThatCouldSendNoGraceLSAIsRefused(t *testing.T) {
	for _, family := range grFamilyCases {
		for _, tc := range []struct {
			name  string
			begin func(t *testing.T, e *engine)
		}{
			{"after a preparation", func(t *testing.T, e *engine) {
				t.Helper()
				if _, err := e.gr.prepareRestart(grReasonReload); err != nil {
					t.Fatalf("first prepareRestart: %v", err)
				}
			}},
			{"after an unplanned restart", func(_ *testing.T, e *engine) { e.gr.maybeUnplannedRestart() }},
		} {
			t.Run(family.name+" "+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					cfg := grTestConfig()
					cfg.RestarterSupport = grSupportPlannedAndUnplanned
					cfg.RestartInterval = 2
					e, _, _ := setupDrainEngine(t, family.v6, cfg)
					e.gr.now = time.Now
					tc.begin(t, e)
					if lsas := e.lsdb.LinkLSAs("eth0"); len(lsas) != 1 {
						t.Fatalf("precondition: link LSAs = %+v, want one Grace-LSA", lsas)
					}
					time.Sleep(3 * time.Second)
					synctest.Wait()
					requireNoGracefulState(t, e)

					_, err := e.gr.prepareRestart(grReasonReload)

					if !errors.Is(err, errGRTooSoon) {
						t.Fatalf("prepareRestart 3 s after the last Grace-LSA = %v, want %v", err, errGRTooSoon)
					}
					if !strings.Contains(err.Error(), "wait 2 s,") {
						t.Fatalf("refusal = %q, want it to name the 2 s left", err)
					}
					requireNoGracefulState(t, e)

					time.Sleep(2 * time.Second)
					synctest.Wait()
					results, err := e.gr.prepareRestart(grReasonReload)
					if err != nil {
						t.Fatalf("prepareRestart after the wait it named: %v", err)
					}
					if len(results) != 1 || !results[0].Installed {
						t.Fatalf("preparation after the wait = %+v, want one Grace-LSA sent", results)
					}
				})
			})
		}
	}
}

// TestPreparedRestartThatLapsesIsReported ends the grace period of a prepared restart in the
// engine that prepared it. The log line and the event on the daemon's report bus must carry the
// same doctor code, and the event the command that shows this family's state. The end of a
// restart in force is the normal end of one, so it adds no event.
func TestPreparedRestartThatLapsesIsReported(t *testing.T) {
	for _, tc := range []struct {
		family string
		v6     bool
		fix    string
	}{
		{interfaceFamilyIPv4, false, "ze show ospf graceful-restart"},
		{interfaceFamilyIPv6, true, "ze show ospf ipv6 graceful-restart"},
	} {
		t.Run(tc.family, func(t *testing.T) {
			recorded := recordIssues(t)
			e, _, logs := setupDrainEngine(t, tc.v6, grTestConfig())
			timers := grCaptureTimers(e.gr)
			if _, err := e.gr.prepareRestart(grReasonReload); err != nil {
				t.Fatalf("prepareRestart: %v", err)
			}

			timers.fire(t, 0)

			raised := recorded.withCode(codeOSPFGracefulRestartLapsed)
			if len(raised) != 1 {
				t.Fatalf("raised %+v, want one event for the canceled restart", raised)
			}
			if raised[0].Subject != tc.family || raised[0].Fix != tc.fix {
				t.Fatalf("event = %+v, want subject %s and fix %q", raised[0], tc.family, tc.fix)
			}
			if !strings.Contains(logs.String(), "code="+codeOSPFGracefulRestartLapsed) {
				t.Fatalf("no log line carries the code:\n%s", logs.String())
			}

			e.gr.enterRestart(e.gr.now().Add(time.Minute), grReasonReload, nil)
			timers.fire(t, 1)
			requireNoGracefulState(t, e)
			if after := recorded.withCode(codeOSPFGracefulRestartLapsed); len(after) != 1 {
				t.Fatalf("raised %+v after the end of a restart in force, want no new event", after)
			}
		})
	}
}

// linkDownBus runs onDown when the engine publishes that the interface name is down. It reads the
// interface-state event alone: the stop of an interface publishes its neighbor-change event with
// the same payload.
type linkDownBus struct {
	name   string
	onDown func()
}

func (b *linkDownBus) Emit(_, eventType string, payload any) (int, error) {
	if eventType != EventInterfaceState {
		return 0, nil
	}
	ev, ok := payload.(*interfaceEvent)
	if !ok {
		return 0, nil
	}
	if ev.Interface == b.name && ev.State == ospflsdb.InterfaceStateDown {
		b.onDown()
	}
	return 0, nil
}

func (b *linkDownBus) Subscribe(_, _ string, _ func(any)) func() { return func() {} }

// TestShutdownStopsPreparationsBeforeItTakesALinkDown stops an engine that has a virtual link up.
// A preparation lifts the suppression for a moment, so when the link goes down none may be in
// progress or begin. Method: the event of the link going down, which the shutdown publishes on
// its own goroutine, asks for a preparation, as an operator command at that moment does.
func TestShutdownStopsPreparationsBeforeItTakesALinkDown(t *testing.T) {
	e, _, _ := setupDrainEngine(t, false, grTestConfig())
	e.spf.Stop() // the test resolves the virtual link itself
	area, peer := vlArea(t, "0.0.0.1"), vlRID(t, "10.0.0.2")
	e.mu.Lock()
	e.cfg.VirtualLinks = []virtualLinkConfig{{TransitArea: area, RemoteRouterID: peer}}
	cfg := e.cfg
	e.mu.Unlock()
	var asked []error
	e.setEventSink(newEventSink(&linkDownBus{
		name: virtualLinkName(virtualLinkKey{transit: area, neighbor: peer}),
		onDown: func() {
			_, _, err := e.gr.openPreparation()
			asked = append(asked, err)
		},
	}))
	e.configureVirtualLinks(cfg)
	e.onVirtualLinksResolved([]ospfspf.VirtualNeighborResult{{
		TransitArea: area, Neighbor: peer, Reachable: true, Cost: 10,
		Address:  netip.MustParseAddr("192.0.2.2"),
		NextHops: []ospfspf.NextHop{{Addr: netip.MustParseAddr("192.0.2.2"), Interface: "eth0"}},
	}})
	if len(asked) != 0 {
		t.Fatalf("precondition: the virtual link went down %d times before the shutdown", len(asked))
	}

	e.shutdown()

	if len(asked) != 1 {
		t.Fatalf("the shutdown took the virtual link down %d times, want once", len(asked))
	}
	if !errors.Is(asked[0], errGREngineStopped) {
		t.Fatalf("a preparation while the shutdown takes the link down = %v, want %v", asked[0], errGREngineStopped)
	}
}
