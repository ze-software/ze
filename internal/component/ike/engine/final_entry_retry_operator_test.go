// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- the address worker that owns this timer
// Related: final_entry_retry.go -- the timer and the timed pass under test
// Related: spd_policy.go -- installEachSPDPolicy, the install pass of a refused operator entry, under test
// Related: final_entry_retry_node_test.go -- finalEntryWorker, and the node-wide cases

package engine

import (
	"errors"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
)

const (
	// operatorRetryClause is what the refusal of an operator entry says on a backend the
	// timer serves.
	operatorRetryClause = "Ze tries again every 10 seconds while the SPD catch-all is installed, and installs the entry once the cause is gone"
	// operatorRefusalLine and operatorUndoLine are the Error lines of a refused entry and of
	// a half of it that Ze could not take back.
	operatorRefusalLine = "could not install operator SPD policy let-in"
	operatorUndoLine    = "could not remove an operator SPD entry after a refused install"
)

// operatorRefusal is the switch of a dataplane that refuses the inbound half of each
// operator entry with the stored error, and accepts it while none is stored. It counts
// every try, refused or not.
type operatorRefusal struct {
	cause atomic.Pointer[error]
	tries atomic.Int32
}

func (r *operatorRefusal) refuse(err error) { r.cause.Store(&err) }
func (r *operatorRefusal) accept()          { r.cause.Store(nil) }

func (r *operatorRefusal) answer(p dataplane.SPParams) error {
	if p.Role != dataplane.PolicyRoleOperator || p.Dir != dataplane.SADirIn {
		return nil
	}
	r.tries.Add(1)
	if err := r.cause.Load(); err != nil {
		return *err
	}
	return nil
}

// wantOperatorFinding answers the message of the one doctor finding, which must be the
// refused entry let-in with fix.
func wantOperatorFinding(t *testing.T, state *ikeEngineState, fix string) string {
	t.Helper()
	findings := answerSPDInstall(state)
	if len(findings) != 1 {
		t.Fatalf("the doctor check answered %d findings, want 1 for let-in: %+v", len(findings), findings)
	}
	if findings[0].Code != codeDoctorIPsecSPDInstallRefused || !strings.Contains(findings[0].Message, "let-in") {
		t.Fatalf("the finding is not let-in's refusal: %+v", findings[0])
	}
	if findings[0].Fix != fix {
		t.Fatalf("the finding's fix is %q, want %q", findings[0].Fix, fix)
	}
	return findings[0].Message
}

// wantErrorLines fails unless out holds count Error lines with part.
func wantErrorLines(t *testing.T, out, part string, count int) {
	t.Helper()
	if got := linesWith(out, "level=ERROR", part); got != count {
		t.Fatalf("the log holds %d Error lines with %q, want %d:\n%s", got, part, count, out)
	}
}

// operatorEntryRecovers ends the wait and fails unless that one pass puts entry in: the
// finding goes, one Info line names the entry, and the timer is not armed again.
func (w *finalEntryWorker) operatorEntryRecovers(t *testing.T, dp *refusingSPDDP, entry ipsec.SPDPolicy) {
	t.Helper()
	w.fireTimer(t)
	recorded := func() bool {
		left := 0
		w.locked(func() { left = len(w.state.spdRefused) })
		return left > 0
	}
	look := time.NewTicker(time.Millisecond)
	defer look.Stop()
	deadline := time.After(finalEntryWait)
	for recorded() {
		select {
		case <-w.armed:
			t.Fatal("the timed retry ran and left the operator entry refused, although the dataplane accepts it now")
		case <-deadline:
			t.Fatal("the timer fired and the operator entry is still recorded as refused")
		case <-look.C:
		}
	}
	w.locked(func() { wantEntryHeld(t, dp, entry) })
	if findings := answerSPDInstall(w.state); len(findings) != 0 {
		t.Fatalf("the doctor still reports an entry the timed pass installed: %+v", findings)
	}
	if got := linesWith(w.logged.String(), "level=INFO", "operator SPD policy "+entry.Name+" is now installed"); got != 1 {
		t.Fatalf("%d Info lines say %s is now installed, want 1:\n%s", got, entry.Name, w.logged.String())
	}
	w.settle(t)
	if got := len(w.armed); got != 0 {
		t.Fatalf("the timer was armed %d times with nothing refused, want 0", got)
	}
}

// VALIDATES: AC-14. An operator bypass that stays refused is tried again at each timed pass
// while the node-wide DISCARD is in, whether the start or a timed pass put the DISCARD in,
// and never while the DISCARD is refused. One cause makes one Error line and a changed cause
// a second, the doctor finding stays, and its text names the retry. When the dataplane takes
// the bypass, the next pass installs it. The same holds for an entry whose first half went
// in and could not be taken back, whose own Error line follows the same rule, and for an
// entry whose selector a peer holds, whose text and fix do not change. A retry that replaced
// a policy of another entry in place puts that policy back. A backend that binds one
// interface, as VPP does, is served in the same way.
// METHOD: refuse the inbound half of the entry, count the tries inside the fake dataplane,
// fire the timer by hand, and read the log, the doctor check and the dataplane.
// PREVENTS: an operator locked out until a restart, because the bypass that lets him in was
// refused once more in the pass that put the DISCARD in force.
func TestRefusedOperatorEntryRetriedUnderTheDiscard(t *testing.T) {
	for _, fromStart := range []bool{true, false} {
		name := "discard in from the start"
		if !fromStart {
			name = "discard in from a timed pass"
		}
		t.Run(name, func(t *testing.T) {
			var nodeWide finalEntryRefusal
			var operator operatorRefusal
			operator.refuse(errSPDRefusedByTest)
			if !fromStart {
				nodeWide.refuse(errSPDRefusedByTest)
			}
			dp := &refusingSPDDP{refuse: func(p dataplane.SPParams) error {
				return errors.Join(nodeWide.answer(p), operator.answer(p))
			}}
			w := startFinalEntryWorker(t, dp)
			letIn := failClosedBypassEntry(t, "let-in", "192.0.2.0/24")
			w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, letIn))
			w.waitArmed(t)
			want := operator.tries.Load()
			if !fromStart {
				w.refusedPass(t)
				if got := operator.tries.Load(); got != want {
					t.Fatalf("a pass tried the operator entry %d times while the DISCARD is refused, want 0", got-want)
				}
				nodeWide.accept()
				w.refusedPass(t)
				want++
			}
			wantCatchAllLocked(t, w.state, dp, dataplane.SPActionDiscard, anyDirection)

			for range 3 {
				w.refusedPass(t)
			}
			want += 3
			if got := operator.tries.Load(); got != want {
				t.Fatalf("the operator entry was tried %d times, want %d: once at the start and once at each pass under the DISCARD", got, want)
			}
			wantErrorLines(t, w.logged.String(), operatorRefusalLine, 1)
			message := wantOperatorFinding(t, w.state, spdInstallFixRestart())
			if !strings.Contains(message, operatorRetryClause) {
				t.Fatalf("the finding does not name the retry: %q", message)
			}

			changed := errors.New("netlink error: device or resource busy")
			operator.refuse(changed)
			w.refusedPass(t)
			w.refusedPass(t)
			wantErrorLines(t, w.logged.String(), operatorRefusalLine, 2)
			if message := wantOperatorFinding(t, w.state, spdInstallFixRestart()); !strings.Contains(message, changed.Error()) {
				t.Fatalf("the finding does not carry the dataplane's latest answer: %q", message)
			}

			operator.accept()
			w.operatorEntryRecovers(t, dp, letIn)
		})
	}

	t.Run("half installed", func(t *testing.T) {
		var operator operatorRefusal
		operator.refuse(errSPDRefusedByTest)
		letIn := failClosedBypassEntry(t, "let-in", "192.0.2.0/24")
		outbound := keyOf(outboundOf(t, letIn))
		dp := &refusingSPDDP{refuse: operator.answer}
		dp.removeErr = map[spKey]error{outbound: errSPDRemoveRefusedByTest}
		w := startFinalEntryWorker(t, dp)
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, letIn))
		w.waitArmed(t)
		for range 3 {
			w.refusedPass(t)
		}
		wantErrorLines(t, w.logged.String(), operatorRefusalLine, 1)
		wantErrorLines(t, w.logged.String(), operatorUndoLine, 1)
		findings := answerSPDInstall(w.state)
		if len(findings) != 2 {
			t.Fatalf("the doctor check answered %d findings, want the refused entry and the half left in: %+v", len(findings), findings)
		}
		if findings[0].Code != codeDoctorIPsecSPDInstallRefused || findings[1].Code != codeDoctorIPsecSPDUndoIncomplete {
			t.Fatalf("the findings are %s and %s, want %s and %s", findings[0].Code, findings[1].Code,
				codeDoctorIPsecSPDInstallRefused, codeDoctorIPsecSPDUndoIncomplete)
		}

		w.locked(func() {
			dp.removeErr = map[spKey]error{outbound: errors.New("netlink error: device or resource busy")}
		})
		w.refusedPass(t)
		w.refusedPass(t)
		wantErrorLines(t, w.logged.String(), operatorRefusalLine, 1)
		wantErrorLines(t, w.logged.String(), operatorUndoLine, 2)

		operator.accept()
		w.operatorEntryRecovers(t, dp, letIn)
	})

	t.Run("selector held by a peer", func(t *testing.T) {
		var operator operatorRefusal
		operator.refuse(&dataplane.PolicyOwnedError{HeldBy: "branch", WantedRole: dataplane.PolicyRoleOperator})
		dp := &refusingSPDDP{refuse: operator.answer}
		w := startFinalEntryWorker(t, dp)
		letIn := failClosedBypassEntry(t, "let-in", "192.0.2.0/24")
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, letIn))
		w.waitArmed(t)
		w.refusedPass(t)
		w.refusedPass(t)
		wantErrorLines(t, w.logged.String(), "Ze did not install operator SPD policy let-in", 1)
		message := wantOperatorFinding(t, w.state, "delete vpn ipsec policy let-in")
		if !strings.Contains(message, "A Child SA policy of a peer holds the same selector") || strings.Contains(message, "tries again") {
			t.Fatalf("the text of an entry whose selector a peer holds changed: %q", message)
		}
		operator.accept()
		w.operatorEntryRecovers(t, dp, letIn)
	})

	// The start is never verified, so it can hold two entries with one selector. let-in goes
	// first by order, and its outbound half then replaces the one policy of beside.
	t.Run("replaced policy put back", func(t *testing.T) {
		var operator operatorRefusal
		operator.refuse(errSPDRefusedByTest)
		dp := &refusingSPDDP{refuse: operator.answer}
		w := startFinalEntryWorker(t, dp)
		letIn := failClosedBypassEntry(t, "let-in", "192.0.2.0/24")
		beside := failClosedBypassEntry(t, "beside", "192.0.2.0/24")
		beside.Direction = ipsec.SPDDirOut
		beside.Order = letIn.Order + 100
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, letIn, beside))
		w.waitArmed(t)
		w.refusedPass(t)
		w.locked(func() { wantEntryHeld(t, dp, beside) })
		wantOperatorFinding(t, w.state, spdInstallFixRestart())
	})

	t.Run("backend that binds one interface", func(t *testing.T) {
		var operator operatorRefusal
		operator.refuse(errSPDRefusedByTest)
		dp := &policyIfaceDP{requireIface: true, installErr: operator.answer}
		w := startFinalEntryWorker(t, dp)
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, failClosedBypassEntry(t, "let-in", "192.0.2.0/24")))
		w.waitArmed(t)
		want := operator.tries.Load()
		w.refusedPass(t)
		if got := operator.tries.Load(); got != want+1 {
			t.Fatalf("a timed pass tried the operator entry %d times, want 1", got-want)
		}
		if message := wantOperatorFinding(t, w.state, spdInstallFixRestart()); !strings.Contains(message, operatorRetryClause) {
			t.Fatalf("the finding does not name the retry: %q", message)
		}

		w.state.worker.Stop()
		w.state.worker = nil
		operator.accept()
		w.state.retryRefusedFinalEntries()
		if findings := answerSPDInstall(w.state); len(findings) != 0 {
			t.Fatalf("the timed pass left %+v", findings)
		}
		if got := linesWith(w.logged.String(), "level=INFO", "operator SPD policy let-in is now installed"); got != 1 {
			t.Fatalf("%d Info lines say the entry is installed, want 1", got)
		}
	})
}

// VALIDATES: AC-15. A start on a kernel that answers it has no XFRM records each operator entry as refused,
// one Error line and one finding for each, beside the refused DISCARD. A commit refused in
// that state leaves the record of the running entry as it was. Once the kernel accepts, one timed
// pass puts the DISCARD in and then the bypass, and both findings go.
// METHOD: answer EPROTONOSUPPORT to every install, start, run timed passes, commit one more
// entry, then accept every install and fire the timer once.
// PREVENTS: an operator locked out when the kernel accepts after the start, by a DISCARD that
// goes in above a bypass Ze recorded as installed and never wrote.
func TestStartWithoutXFRMRecordsEachOperatorEntry(t *testing.T) {
	for _, refusedCommit := range []bool{false, true} {
		name := "start alone"
		if refusedCommit {
			name = "refused commit after the start"
		}
		t.Run(name, func(t *testing.T) {
			var accepts atomic.Bool
			dp := &refusingSPDDP{refuse: func(dataplane.SPParams) error {
				if accepts.Load() {
					return nil
				}
				return syscall.EPROTONOSUPPORT
			}}
			w := startFinalEntryWorker(t, dp)
			letIn := failClosedBypassEntry(t, "let-in", "192.0.2.0/24")
			w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, letIn))
			w.waitArmed(t)
			if refusedCommit {
				added := failClosedBypassEntry(t, "added", "203.0.113.0/24")
				if err := w.state.applyConfig(finalEntryConfig(t, dataplane.SPActionDiscard, letIn, added), applyReload); !errors.Is(err, syscall.EPROTONOSUPPORT) {
					t.Fatalf("a commit on a kernel with no XFRM answered %v, want its refusal", err)
				}
			}
			w.refusedPass(t)
			w.refusedPass(t)

			wantErrorLines(t, w.logged.String(), operatorRefusalLine, 1)
			findings := answerSPDInstall(w.state)
			if len(findings) != 2 {
				t.Fatalf("the doctor check answered %d findings, want the DISCARD and let-in: %+v", len(findings), findings)
			}
			if findings[0].Code != codeDoctorIPsecSPDCatchAllMissing || findings[1].Code != codeDoctorIPsecSPDInstallRefused {
				t.Fatalf("the findings are %s and %s, want %s and %s", findings[0].Code, findings[1].Code,
					codeDoctorIPsecSPDCatchAllMissing, codeDoctorIPsecSPDInstallRefused)
			}
			if !strings.Contains(findings[1].Message, "let-in") {
				t.Fatalf("the second finding does not name let-in: %q", findings[1].Message)
			}

			accepts.Store(true)
			w.operatorEntryRecovers(t, dp, letIn)
			wantCatchAllLocked(t, w.state, dp, dataplane.SPActionDiscard, anyDirection)
		})
	}
}
