// Design: docs/architecture/fib/README.md -- the sweep waits until the system RIB passed the selected routes on
// Related: ../../../component/sysrib/stalesweep/schedule.go -- Schedule.selectionComplete, replayDue, replayComplete
// Related: rfc4724_sweep_instance_test.go -- sweepRun, and the tests of when each instance is swept
// RFC 4724 Section 4.1 -- see standards/rfc/short/rfc4724.md

package fibkernel

import (
	"net/netip"
	"testing"
	"time"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/component/sysrib/stalesweep"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/replay"
)

// answerReplays is a system RIB with nothing left to pass on: it answers each
// replay request at once.
func answerReplays(t *testing.T, bus *rfc4724FIBTestBus) {
	t.Helper()
	t.Cleanup(sysribevents.ReplayRequest.Subscribe(bus, func(request *replay.Request) {
		if _, err := sysribevents.ReplayComplete.Emit(bus, request); err != nil {
			t.Errorf("answer the replay request: %v", err)
		}
	}))
}

// slowSystemRIB records the replay requests, and answers when the test says so.
type slowSystemRIB struct {
	run      *sweepRun
	requests chan uint64
}

// prepareSlowSweep is prepareSweep with a system RIB that has work left. begin
// answers the request fib-kernel sends as it starts, so the first request that a
// test sees is one that follows a completed selection.
func prepareSlowSweep(t *testing.T, tables ...uint32) (*sweepRun, *slowSystemRIB) {
	t.Helper()
	run := prepareSweep(t, tables...)
	run.bus.mu.Lock()
	delete(run.bus.handlers, sysribevents.Namespace+"/"+sysribevents.EventReplayRequest)
	run.bus.mu.Unlock()
	system := &slowSystemRIB{run: run, requests: make(chan uint64, 64)}
	t.Cleanup(sysribevents.ReplayRequest.Subscribe(run.bus, func(request *replay.Request) {
		system.requests <- request.ReplayID
	}))
	run.opening = system
	return run, system
}

func (s *slowSystemRIB) awaitRequest() uint64 {
	s.run.t.Helper()
	select {
	case token := <-s.requests:
		return token
	case <-time.After(sweepTestWait):
		s.run.t.Fatalf("fib-kernel asked for no replay: swept tables %v", s.run.sweptTables())
		return 0
	}
}

func (s *slowSystemRIB) answer(token uint64) {
	s.run.t.Helper()
	if _, err := sysribevents.ReplayComplete.Emit(s.run.bus, &replay.Request{ReplayID: token}); err != nil {
		s.run.t.Fatal(err)
	}
}

// refresh passes the route of one table on, as a change or a replay does.
func (s *slowSystemRIB) refresh(table uint32) {
	s.run.fib.processEvent(makeSysribPayload([]incomingChange{{
		Action: routeaction.Add, TableID: table, Protocol: "bgp",
		Prefix: netip.MustParsePrefix(sweepTestPrefix), NextHop: netip.MustParseAddr("192.0.2.1"),
	}}))
}

// Goal: a route BGP selected again keeps forwarding when it reaches fib-kernel
// after BGP reported its selection complete.
// Method: complete the selection first, refresh one of two routes, then answer the
// replay request.
//
// VALIDATES: AC-28 (a).
// PREVENTS: a planned restart that deletes a kernel route on its way to be
// refreshed, and loses its traffic until it is installed again.
// RFC requirement: RFC4724-4.1-6 positive -- a stale route that no protocol refreshed is removed once the system RIB answers the replay fib-kernel asked for after route selection completed.
// RFC requirement: RFC4724-4.1-6 negative -- a stale route that is refreshed after route selection completed, and before that answer, is not removed.
func TestRouteRefreshedAfterTheCompletionIsNotSwept(t *testing.T) {
	const sweepDelay, bound = 90 * time.Second, 120 * time.Second
	run, system := prepareSlowSweep(t, mainTableID, sweepTestOldTable)
	run.begin(sweepDelay)
	run.deferSelection("", bound)
	run.completeSelection("")

	token := system.awaitRequest()
	run.awaitDeadline(stalesweep.ReplayRetry)
	run.requireSwept("the system RIB did not answer yet")

	system.refresh(mainTableID)
	system.answer(token)
	run.awaitSwept(sweepTestOldTable)
	run.awaitDeadline(sweepDelay)
	run.requireSwept("the system RIB answered", sweepTestOldTable)
}

// Goal: an answer sweeps only the instances that completed before its request, and
// the others share the next request.
// Method: complete the default instance, then blue before the answer.
//
// VALIDATES: AC-28 (b).
// PREVENTS: a replay that started before blue was selected ending the wait of
// blue, and one queued request for each instance.
func TestReplayAnswersOnlyTheInstancesCompletedBeforeIt(t *testing.T) {
	const bound = 120 * time.Second
	run, system := prepareSlowSweep(t, mainTableID, sweepTestTable)
	run.begin(30 * time.Second)
	run.deferSelection("", bound)
	run.deferSelection(sweepTestInstance, bound)

	run.completeSelection("")
	first := system.awaitRequest()
	run.completeSelection(sweepTestInstance)
	system.answer(first)

	second := system.awaitRequest()
	if second == first {
		t.Fatalf("both requests carry token %d, so an answer to the first ends the wait of blue", first)
	}
	run.requireSwept("the first request is answered", mainTableID)
	system.answer(first)
	run.awaitDeadline(stalesweep.ReplayRetry)
	run.requireSwept("the first request is answered twice", mainTableID)

	system.answer(second)
	run.awaitDone()
	run.requireSwept("the second request is answered", mainTableID, sweepTestTable)
}

// Goal: a request the system RIB refused or lost is sent again, and one it never
// answers does not keep the stale routes.
// Method: answer nothing, and move the clock.
//
// VALIDATES: AC-28 (c).
// PREVENTS: a full request queue, or a system RIB that does not run, keeping a
// route of the previous run for ever.
// RFC requirement: RFC4724-4.1-6 positive -- stale routes are removed five minutes after route selection completed when the system RIB never answers.
func TestUnansweredReplayIsAskedAgainAndBounded(t *testing.T) {
	const bound = 120 * time.Second
	run, system := prepareSlowSweep(t, mainTableID, sweepTestTable)
	run.begin(30 * time.Second)
	run.deferSelection("", bound)
	run.deferSelection(sweepTestInstance, bound)
	run.completeSelection("")
	run.completeSelection(sweepTestInstance)
	token := system.awaitRequest()

	for asked := stalesweep.ReplayRetry; asked < stalesweep.ReplayWait; asked += stalesweep.ReplayRetry {
		run.awaitDeadline(asked)
		run.clock.Add(stalesweep.ReplayRetry)
		if again := system.awaitRequest(); again != token {
			t.Fatalf("the request was sent again with token %d, want %d", again, token)
		}
		run.requireSwept("no answer " + asked.String() + " after the completion")
	}
	run.awaitDeadline(stalesweep.ReplayWait)
	run.clock.Add(stalesweep.ReplayRetry)
	run.awaitDone()
	run.requireSwept("the wait for the answer passed its bound", mainTableID, sweepTestTable)
}

// Goal: a fib-kernel that starts during the wait, and so hears its end alone, does
// not remove a route that BGP selected again.
// Method: note the wait, start, complete the selection with no selection-deferred
// before it, and pass sweep-delay before the system RIB answers.
//
// VALIDATES: child 1 AC-33.
// PREVENTS: `request plugin restart` or a respawn of fib-kernel during the wait that
// ends with a sweep of selected routes the system RIB did not pass on yet.
func TestSweepAfterALateStartWaitsForTheReplay(t *testing.T) {
	const sweepDelay, noted = 30 * time.Second, 120 * time.Second
	start := func(t *testing.T) (*sweepRun, *slowSystemRIB, uint64) {
		t.Helper()
		run, system := prepareSlowSweep(t, mainTableID, sweepTestOldTable)
		ribevents.NoteSelectionDeferred(noted)
		run.begin(sweepDelay)
		run.completeSelection("")
		req := system.awaitRequest()
		return run, system, req
	}

	t.Run("answered after sweep-delay", func(t *testing.T) {
		run, system, token := start(t)
		run.awaitDeadline(sweepDelay)
		run.clock.Add(sweepDelay + 10*time.Second)
		if again := system.awaitRequest(); again != token {
			t.Fatalf("the request was sent again with token %d, want %d", again, token)
		}
		run.awaitDeadline(sweepDelay + 10*time.Second + stalesweep.ReplayRetry)
		run.requireSwept("sweep-delay passed, and the system RIB did not answer yet")

		system.refresh(mainTableID)
		system.answer(token)
		run.awaitDone()
		run.requireSwept("the system RIB answered", sweepTestOldTable)
	})

	t.Run("never answered", func(t *testing.T) {
		run, system, _ := start(t)
		for asked := stalesweep.ReplayRetry; asked < stalesweep.ReplayWait; asked += stalesweep.ReplayRetry {
			run.awaitDeadline(asked)
			run.clock.Add(stalesweep.ReplayRetry)
			system.awaitRequest()
			run.requireSwept("no answer " + asked.String() + " after the completion")
		}
		run.awaitDeadline(stalesweep.ReplayWait)
		run.clock.Add(stalesweep.ReplayRetry)
		run.awaitDone()
		run.requireSwept("the wait for the answer passed its bound", mainTableID, sweepTestOldTable)
	})
}

// Goal: a fib-kernel that starts after BGP selected its routes, and so hears nothing
// of BGP, does not remove a route the system RIB did not pass on yet.
// Method: note no wait, pass sweep-delay with no answer to the first request,
// refresh one of two routes, then answer, or never answer.
//
// PREVENTS: `request plugin restart` or a respawn of fib-kernel on a router with a
// large table that ends with a sweep of routes still on their way.
func TestSweepWaitsForTheFirstReplay(t *testing.T) {
	const sweepDelay = 30 * time.Second
	start := func(t *testing.T) (*sweepRun, *slowSystemRIB, uint64) {
		t.Helper()
		run, system := prepareSlowSweep(t, mainTableID, sweepTestOldTable)
		run.opening = nil // the test answers the first request, or does not
		run.begin(sweepDelay)
		token := system.awaitRequest()
		run.awaitDeadline(stalesweep.ReplayRetry)
		run.clock.Add(sweepDelay)
		if again := system.awaitRequest(); again != token {
			t.Fatalf("the request was sent again with token %d, want %d", again, token)
		}
		run.awaitDeadline(sweepDelay + stalesweep.ReplayRetry)
		run.requireSwept("sweep-delay passed, and the system RIB did not answer yet")
		return run, system, token
	}

	t.Run("answered after sweep-delay", func(t *testing.T) {
		run, system, token := start(t)
		system.refresh(mainTableID)
		system.answer(token)
		run.awaitDone()
		run.requireSwept("the system RIB answered", sweepTestOldTable)
	})

	t.Run("never answered", func(t *testing.T) {
		run, _, _ := start(t)
		run.clock.Add(stalesweep.ReplayWait - sweepDelay - time.Second)
		run.awaitDeadline(stalesweep.ReplayWait)
		run.requireSwept("one second before the bound")
		run.clock.Add(time.Second)
		run.awaitSwept(mainTableID, sweepTestOldTable)
	})
}

// Goal: a deferral that starts again takes the place of the end of the last one.
// Method: complete the default instance, defer it again, then answer the request.
//
// VALIDATES: AC-28 (d).
// PREVENTS: the answer to an old request sweeping an instance BGP defers again.
func TestDeferralAfterTheCompletionKeepsTheRoutes(t *testing.T) {
	const sweepDelay, bound = 30 * time.Second, 120 * time.Second
	run, system := prepareSlowSweep(t, mainTableID)
	run.begin(sweepDelay)
	run.deferSelection(sweepTestInstance, bound)
	run.deferSelection("", bound)
	run.completeSelection("")
	token := system.awaitRequest()

	run.deferSelection("", bound)
	system.answer(token)
	run.awaitDeadline(bound + sweepDelay)
	run.requireSwept("the default instance defers again")

	run.completeSelection("")
	system.answer(system.awaitRequest())
	run.awaitSwept(mainTableID)
}
