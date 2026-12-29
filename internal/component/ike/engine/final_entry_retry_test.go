// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- the address worker that owns this timer
// Related: final_entry_retry.go -- the timer and the timed pass under test

package engine

import (
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
)

// finalEntryWait bounds each wait of these tests for the worker. The worker owes the
// answer in microseconds, so the bound is only how long a broken worker takes to fail.
const finalEntryWait = 5 * time.Second

// handFinalEntryTimer replaces the wait between two timed passes for the test's life.
// armed receives once each time the worker arms the timer, and a send on fire ends the
// wait. Call it before startAddressWorker.
func handFinalEntryTimer(t *testing.T) (armed <-chan struct{}, fire chan<- time.Time) {
	t.Helper()
	starts := make(chan struct{}, 16)
	due := make(chan time.Time)
	previous := startFinalEntryTimerFn
	startFinalEntryTimerFn = func() (<-chan time.Time, func() bool) {
		starts <- struct{}{}
		return due, func() bool { return true }
	}
	t.Cleanup(func() { startFinalEntryTimerFn = previous })
	return starts, due
}

// VALIDATES: AC-1. A start whose dataplane refuses the inbound final entries, and then
// accepts them, gets them installed with no commit, no address event and no restart: the
// worker's timer fires, the whole catch-all is in the dataplane, the discard is in force
// under `unmatched discard` and not under `bypass`, one Info line says the catch-all is
// installed, and ipsec-spd-install reports nothing.
// METHOD: run the real worker with a timer the test fires by hand. Start under the
// refusal, read the state before, lift the refusal, fire once, and read the state after.
// The timer armed a second time is the proof that the pass ran and left the refusal.
// PREVENTS: a router that passes unmatched traffic until an operator restarts it, because
// its kernel refused one entry for a moment at boot.
func TestFinalEntryRetriedAfterStart(t *testing.T) {
	for _, action := range []dataplane.SPAction{dataplane.SPActionDiscard, dataplane.SPActionBypass} {
		t.Run(unmatchedActionName(action), func(t *testing.T) {
			resetSPDLeft(t)
			var accepts atomic.Bool
			dp := &refusingSPDDP{refuse: func(p dataplane.SPParams) error {
				if accepts.Load() || p.Role != dataplane.PolicyRoleCatchAll || p.Dir != dataplane.SADirIn {
					return nil
				}
				return errSPDRefusedByTest
			}}
			loadFailClosedBackend(t, dp)
			logged := &ikeGuardLog{}
			state := applyTestState(t)
			state.log = slog.New(slog.NewTextHandler(logged, nil))
			installAddressTableWatch(t)
			armed, fire := handFinalEntryTimer(t)
			state.worker = startAddressWorker(state, nil)
			t.Cleanup(func() {
				state.worker.Stop()
				state.worker = nil
			})

			cfg := lifecycleConfig(t)
			cfg.Unmatched = action
			cfg.UnmatchedByDefault = false
			if err := state.applyConfig(cfg, applyStartup); err != nil {
				t.Fatalf("the start refused the IPsec block over its catch-all: %v", err)
			}
			wantCatchAllLocked(t, state, dp, action, func(dir dataplane.SADir) bool { return dir != dataplane.SADirIn })
			if state.discardInForce.Load() {
				t.Fatal("the engine records a discard in force although its inbound catch-all is not installed")
			}
			if findings := answerSPDInstall(state); len(findings) != 1 || findings[0].Code != codeDoctorIPsecSPDCatchAllMissing {
				t.Fatalf("after the start the doctor check answered %+v, want one %s", findings, codeDoctorIPsecSPDCatchAllMissing)
			}
			select {
			case <-armed:
			case <-time.After(finalEntryWait):
				t.Fatal("the worker never armed the timer for the refused node-wide final entry")
			}

			accepts.Store(true)
			select {
			case fire <- time.Now():
			case <-time.After(finalEntryWait):
				t.Fatal("the worker armed the timer and never read it")
			}
			waitFinalEntryInstalled(t, state, armed)

			wantCatchAllLocked(t, state, dp, action, func(dataplane.SADir) bool { return true })
			if findings := answerSPDInstall(state); len(findings) != 0 {
				t.Fatalf("the doctor still reports a catch-all the timed pass installed: %+v", findings)
			}
			if got, want := state.discardInForce.Load(), action == dataplane.SPActionDiscard; got != want {
				t.Errorf("discardInForce is %v after the timed pass, want %v", got, want)
			}
			wantOneRecoveryLine(t, logged.String(), "`vpn ipsec unmatched "+unmatchedActionName(action)+"`")
		})
	}
}

// wantCatchAllLocked is wantCatchAll under applyMu, which the worker holds for each
// dataplane write it makes.
func wantCatchAllLocked(t *testing.T, state *ikeEngineState, dp *refusingSPDDP, action dataplane.SPAction, want func(dataplane.SADir) bool) {
	t.Helper()
	state.applyMu.Lock()
	defer state.applyMu.Unlock()
	wantCatchAll(t, dp, action, want)
}

// waitFinalEntryInstalled returns once the engine records no refused node-wide final
// entry. It fails at once when the worker arms the timer again, which it does only after
// a timed pass that left the refusal in the record.
func waitFinalEntryInstalled(t *testing.T, state *ikeEngineState, armed <-chan struct{}) {
	t.Helper()
	recorded := func() bool {
		state.applyMu.Lock()
		defer state.applyMu.Unlock()
		return state.unmatchedRefused != nil
	}
	look := time.NewTicker(time.Millisecond)
	defer look.Stop()
	deadline := time.After(finalEntryWait)
	for recorded() {
		select {
		case <-armed:
			t.Fatal("the timed retry ran and left the node-wide final entry refused, although the dataplane accepts it now")
		case <-deadline:
			t.Fatal("the timer fired and the node-wide final entry is still recorded as refused")
		case <-look.C:
		}
	}
}

// wantOneRecoveryLine fails unless out holds exactly one line that says the catch-all is
// now installed, at Info, naming the leaf in force.
func wantOneRecoveryLine(t *testing.T, out, leaf string) {
	t.Helper()
	var found []string
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, "the SPD catch-all is now installed") {
			found = append(found, line)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d lines say the catch-all is now installed, want 1:\n%s", len(found), out)
	}
	if !strings.Contains(found[0], "level=INFO") || !strings.Contains(found[0], leaf) {
		t.Fatalf("the recovery line is not an Info line naming %s: %s", leaf, found[0])
	}
}
