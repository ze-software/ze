// VALIDATES: the engine gives a backend with one SPD for its WAN interface the final
// entries with the bind, and handles each answer: in, refused at a commit, refused at a
// start, and refused when VPP came back after a restart.
// PREVENTS: an SPD in force with no final entry, and a refusal that nobody sees.

package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
)

// bindFinalsDP models VPP: the final entries go in before the bind.
type bindFinalsDP struct {
	policyIfaceDP
	// binds is the disposition of the final entries of each bind, in order.
	binds [][]dataplane.SPAction
}

var _ dataplane.PreBindPolicyInterfaceSetter = (*bindFinalsDP)(nil)

func (d *bindFinalsDP) BindPolicyInterface(name string, finals []dataplane.SPParams, bestEffort bool) (bindErr, finalsErr error) {
	if d.setErr != nil {
		if err := d.setErr(name); err != nil {
			return err, nil
		}
	}
	if d.bound == name && !bestEffort {
		return nil, nil // As in VPP: a bind that is there already takes nothing with it.
	}
	var refused []error
	var actions []dataplane.SPAction
	for i := range finals {
		actions = append(actions, finals[i].Action)
		if d.installErr != nil {
			if err := d.installErr(finals[i]); err != nil {
				refused = append(refused, err)
				continue
			}
		}
		if err := d.bypassDP.InstallPolicy(finals[i]); err != nil {
			refused = append(refused, err)
		}
	}
	if len(refused) > 0 && !bestEffort {
		return nil, errors.Join(refused...)
	}
	d.binds = append(d.binds, actions)
	d.bound = name
	return nil, errors.Join(refused...)
}

func (d *bindFinalsDP) PolicyInterfaceBound(name string) bool { return d.bound == name }

// ReleaseOldInterfaces has nothing to do: this model knows one interface (takeoverDP knows more).
func (d *bindFinalsDP) ReleaseOldInterfaces() error { return nil }

func TestFinalEntriesGoInWithTheBind(t *testing.T) {
	t.Run("start, then a commit that is refused", func(t *testing.T) {
		dp := &bindFinalsDP{requireIface: true}
		w := startFinalEntryWorker(t, dp)
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard))
		w.locked(func() {
			if len(dp.binds) == 0 || len(dp.binds[0]) != 4 {
				t.Fatalf("the binds carried %v, want the final entry of each family and direction first", dp.binds)
			}
			for _, action := range dp.binds[0] {
				if action != dataplane.SPActionDiscard {
					t.Errorf("a final entry of the bind is %v, want discard", action)
				}
			}
			if !w.state.discardInForce.Load() {
				t.Error("the engine records no discard in force after the bind")
			}
		})
		if findings := answerSPDInstall(w.state); len(findings) != 0 {
			t.Fatalf("the doctor reports %+v", findings)
		}

		w.locked(func() { dp.installErr = func(dataplane.SPParams) error { return errSPDRefusedByTest } })
		next := finalEntryConfig(t, dataplane.SPActionDiscard)
		next.Interface = "wan1"
		if err := w.state.applyConfig(next, applyReload); !errors.Is(err, errSPDRefusedByTest) {
			t.Errorf("the commit answers %v, want the refusal", err)
		}
		w.locked(func() {
			if dp.bound != "wan0" {
				t.Errorf("the refused commit bound %s", dp.bound)
			}
		})
	})

	t.Run("refused at the start", func(t *testing.T) {
		var refusal finalEntryRefusal
		refusal.refuse(errSPDRefusedByTest)
		dp := &bindFinalsDP{requireIface: true, installErr: refusal.answer}
		w := startFinalEntryWorker(t, dp)
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard))
		w.waitArmed(t)
		if message := oneFinding(t, w.state); !strings.Contains(message, retryClause) {
			t.Errorf("the finding does not name the retry: %q", message)
		}
		w.locked(func() {
			if dp.bound != "wan0" {
				t.Error("the start did not bind, so no tunnel comes up")
			}
			if w.state.discardInForce.Load() {
				t.Error("the engine records a discard in force that the dataplane refused")
			}
		})
		refusal.accept()
		w.fireTimer(t)
		waitFinalEntryInstalled(t, w.state, w.armed)
		if findings := answerSPDInstall(w.state); len(findings) != 0 {
			t.Errorf("the retry left %+v", findings)
		}
	})

	t.Run("refused when VPP came back", func(t *testing.T) {
		var refusal finalEntryRefusal
		dp := &bindFinalsDP{requireIface: true, installErr: refusal.answer}
		w := startFinalEntryWorker(t, dp)
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard))
		w.settle(t)
		refusal.refuse(errSPDRefusedByTest)
		w.state.vppRecovered(dataplane.VPPRecoveryCatchAllEvent{Err: errSPDRefusedByTest})
		w.waitArmed(t)
		oneFinding(t, w.state)
		if w.state.discardInForce.Load() {
			t.Error("the engine still records the discard in force")
		}
		refusal.accept()
		w.fireTimer(t)
		waitFinalEntryInstalled(t, w.state, w.armed)
		if !w.state.discardInForce.Load() {
			t.Error("the engine records no discard in force after the retry")
		}
	})
}

// VALIDATES: one cause makes one Error line, whether the start, a timed pass or an address
// event meets it. When only the catch-all was refused, an address event alone installs it,
// clears the finding and records the discard in force.
// PREVENTS: one more Error line at each change between a timed pass and an address event.
func TestBoundInterfaceRefusalLoggedOncePerCause(t *testing.T) {
	var refusal finalEntryRefusal
	backends := map[string]dataplane.Dataplane{
		"finals with the bind": &bindFinalsDP{requireIface: true, installErr: refusal.answer},
		"finals after it":      &policyIfaceDP{requireIface: true, installErr: refusal.answer},
	}
	for name, dp := range backends {
		t.Run(name, func(t *testing.T) {
			refusal.refuse(errSPDRefusedByTest)
			w := startFinalEntryWorker(t, dp)
			w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard))
			w.waitArmed(t)
			for range 2 {
				w.refusedPass(t)
				w.settle(t)
			}
			if got := linesWith(w.logged.String(), "level=ERROR", "NOT in force"); got != 1 {
				t.Fatalf("one cause made %d Error lines, want 1:\n%s", got, w.logged.String())
			}
			oneFinding(t, w.state)

			w.state.worker.Stop()
			w.state.worker = nil
			refusal.accept()
			w.state.followAddress()
			if findings := answerSPDInstall(w.state); len(findings) != 0 {
				t.Errorf("the address event left %+v", findings)
			}
			if !w.state.discardInForce.Load() {
				t.Error("the engine records no discard in force after the address event installed it")
			}
		})
	}
}

// VALIDATES: a commit that moves the interface is refused when VPP refuses a final entry at
// the bind, also when VPP takes the same entry a moment later.
// PREVENTS: a commit that succeeds while the rules stay on the interface of before.
func TestMoveRefusedAtTheBindRefusesTheCommit(t *testing.T) {
	dp := &bindFinalsDP{requireIface: true}
	w := startFinalEntryWorker(t, dp)
	w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard))
	w.settle(t)
	// The refusal comes once, and a bind of the worker could take it before the commit.
	w.state.worker.Stop()
	w.state.worker = nil
	w.locked(func() {
		left := 1
		dp.installErr = func(dataplane.SPParams) error {
			if left == 0 {
				return nil
			}
			left--
			return errSPDRefusedByTest
		}
	})
	next := finalEntryConfig(t, dataplane.SPActionDiscard)
	next.Interface = "wan1"
	if err := w.state.applyConfig(next, applyReload); !errors.Is(err, errSPDRefusedByTest) {
		t.Fatalf("the commit answers %v, want the refusal of the bind", err)
	}
	w.locked(func() {
		if dp.bound != "wan0" {
			t.Errorf("the refused commit bound %s", dp.bound)
		}
	})
}

// VALIDATES: a commit that changes the disposition puts it in, also when an address event
// had recorded a refused bind while the backend stayed bound.
// PREVENTS: a commit, and a doctor, that report a discard while the dataplane holds a bypass.
func TestCommitAfterARefusedRebindInstallsTheDisposition(t *testing.T) {
	dp := &bindFinalsDP{requireIface: true}
	w := startFinalEntryWorker(t, dp)
	w.start(t, finalEntryConfig(t, dataplane.SPActionBypass))
	w.settle(t)
	w.state.worker.Stop()
	w.state.worker = nil
	dp.setErr = func(string) error { return errSPDRefusedByTest }
	w.state.followAddress()
	if w.state.policyInterfaceRefused == nil {
		t.Fatal("the refused bind is not recorded")
	}
	dp.setErr = nil
	if err := w.state.applyConfig(finalEntryConfig(t, dataplane.SPActionDiscard), applyReload); err != nil {
		t.Fatal(err)
	}
	discards := 0
	for _, entry := range dp.live {
		if entry.Role != dataplane.PolicyRoleCatchAll {
			continue
		}
		if entry.Action != dataplane.SPActionDiscard {
			t.Errorf("the dataplane still holds the final entry %v of direction %v", entry.Action, entry.Dir)
		}
		discards++
	}
	if discards != 4 || !w.state.discardInForce.Load() {
		t.Errorf("the dataplane holds %d final entries and the engine records the discard %v, want 4 and true", discards, w.state.discardInForce.Load())
	}
}

// VALIDATES: when VPP came back and refuses the bind, the timer tries it again, and the
// engine records no discard in force meanwhile.
// PREVENTS: a WAN interface without rules until the next address event.
func TestRefusedBindAfterVPPCameBackIsTriedAgain(t *testing.T) {
	dp := &bindFinalsDP{requireIface: true}
	w := startFinalEntryWorker(t, dp)
	w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard))
	w.settle(t)
	w.locked(func() {
		dp.bound = ""
		dp.setErr = func(string) error { return errSPDRefusedByTest }
	})
	w.state.vppRecovered(dataplane.VPPRecoveryCatchAllEvent{Err: errSPDRefusedByTest})
	w.waitArmed(t)
	if w.state.discardInForce.Load() {
		t.Error("the engine still records the discard in force")
	}
	w.locked(func() { dp.setErr = nil })
	w.fireTimer(t)
	w.settle(t)
	if findings := answerSPDInstall(w.state); len(findings) != 0 {
		t.Errorf("the timed pass left %+v", findings)
	}
	w.locked(func() {
		if dp.bound != "wan0" || !w.state.discardInForce.Load() {
			t.Errorf("bound to %q with the discard %v, want wan0 and true", dp.bound, w.state.discardInForce.Load())
		}
	})
}

// VALIDATES: an address event holds the DISCARD back as the timer does, while a refused
// commit has left a running operator entry missing. It still follows the addresses of the
// interface, and the finding names the entry. A commit that puts the entry back ends it.
// PREVENTS: an operator cut off by an address change, because the bypass for SSH is missing.
func TestAddressEventHoldsTheDiscardWhileARunningEntryIsMissing(t *testing.T) {
	var refusal finalEntryRefusal
	refusal.refuse(errSPDRefusedByTest)
	dp := &bindFinalsDP{requireIface: true, installErr: refusal.answer}
	w := startFinalEntryWorker(t, dp)
	keep := failClosedBypassEntry(t, "a-keep", "192.0.2.0/24")
	w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, keep))
	w.waitArmed(t)
	w.state.worker.Stop()
	w.state.worker = nil
	if err := w.state.applyConfig(finalEntryConfig(t, dataplane.SPActionDiscard), applyReload); !errors.Is(err, errSPDRefusedByTest) {
		t.Fatalf("the commit answers %v, want the refusal", err)
	}
	refusal.accept()
	followed := len(dp.boundNames)
	w.state.followAddress()
	w.state.followAddress()
	for _, entry := range dp.live {
		if entry.Role == dataplane.PolicyRoleCatchAll && entry.Dir == dataplane.SADirIn {
			t.Fatal("the address event put the inbound discard in while a-keep is missing")
		}
	}
	if message := oneFinding(t, w.state); !strings.Contains(message, "`vpn ipsec policy a-keep`") {
		t.Errorf("the finding does not name the missing entry: %q", message)
	}
	if len(dp.boundNames) != followed+2 {
		t.Errorf("the backend was told of %d address events, want 2", len(dp.boundNames)-followed)
	}
	if err := w.state.applyConfig(finalEntryConfig(t, dataplane.SPActionDiscard, keep, failClosedBypassEntry(t, "b-new", "203.0.113.0/24")), applyReload); err != nil {
		t.Fatalf("the commit that ends the hold: %v", err)
	}
	if findings := answerSPDInstall(w.state); len(findings) != 0 || !w.state.discardInForce.Load() {
		t.Errorf("after the hold: findings %+v, discard %v", findings, w.state.discardInForce.Load())
	}
}

// VALIDATES: the hold lasts while the SPD is bound. When the dataplane lost the bind, as
// after a restart of VPP, the next pass binds with the DISCARD, records a refused bind, and
// tries it again on the timer.
// PREVENTS: a WAN interface with no rules at all, which nobody reports, because of a hold.
func TestHoldEndsWhenTheSPDIsNotBound(t *testing.T) {
	var refusal finalEntryRefusal
	refusal.refuse(errSPDRefusedByTest)
	dp := &bindFinalsDP{requireIface: true, installErr: refusal.answer}
	w := startFinalEntryWorker(t, dp)
	w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, failClosedBypassEntry(t, "a-keep", "192.0.2.0/24")))
	w.waitArmed(t)
	w.state.worker.Stop()
	w.state.worker = nil
	if err := w.state.applyConfig(finalEntryConfig(t, dataplane.SPActionDiscard), applyReload); !errors.Is(err, errSPDRefusedByTest) {
		t.Fatalf("the commit answers %v, want the refusal", err)
	}
	refusal.accept()
	w.state.followAddress()
	oneFinding(t, w.state)

	dp.bound = ""
	dp.setErr = func(string) error { return errSPDRefusedByTest }
	w.state.followAddress()
	if w.state.policyInterfaceRefused == nil {
		t.Error("the refused bind is not recorded")
	}
	if !w.state.wantsFinalEntryRetry() {
		t.Error("nothing tries the bind again")
	}
	dp.setErr = nil
	w.state.retryRefusedFinalEntries()
	if findings := answerSPDInstall(w.state); len(findings) != 0 {
		t.Errorf("the timed pass left %+v", findings)
	}
	if dp.bound != "wan0" || !w.state.discardInForce.Load() {
		t.Errorf("bound to %q with the discard %v, want wan0 and true", dp.bound, w.state.discardInForce.Load())
	}
}

// VALIDATES: VPP recovery during a discard hold keeps discardInForce and
// unmatchedRefused accurate: when VPP restarted and bound wan0 with all four
// DISCARD catch-alls (Err == nil), discardInForce turns true and the stale
// doctor-ipsec-spd-catch-all-missing finding clears; when VPP recovery failed a
// catch-all while bound (Err != nil), the discard hold stays intact and DISCARD
// is not installed prematurely while the running operator entry is missing.
// PREVENTS: stale doctor-ipsec-spd-catch-all-missing after VPP restart with
// DISCARD active, or premature DISCARD installation when recovery left it failed.
func TestVPPRestartDuringDiscardHold(t *testing.T) {
	t.Run("VPP restarted and bound with DISCARD syncs state and clears finding", func(t *testing.T) {
		var refusal finalEntryRefusal
		refusal.refuse(errSPDRefusedByTest)
		dp := &bindFinalsDP{requireIface: true, installErr: refusal.answer}
		w := startFinalEntryWorker(t, dp)
		keep := failClosedBypassEntry(t, "a-keep", "192.0.2.0/24")
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, keep))
		w.waitArmed(t)
		w.settle(t)
		if err := w.state.applyConfig(finalEntryConfig(t, dataplane.SPActionDiscard), applyReload); !errors.Is(err, errSPDRefusedByTest) {
			t.Fatalf("the commit answers %v, want the refusal", err)
		}
		refusal.accept()
		w.locked(func() {
			// Verify the discard hold is active before VPP restarts.
			if !w.state.holdsDiscard() {
				t.Fatal("setup: holdsDiscard = false, want active discard hold")
			}
			if w.state.discardInForce.Load() {
				t.Fatal("setup: discardInForce = true during hold, want false")
			}
			// Simulate VPP restart replaying desiredFinals (all 4 DISCARDs) and binding wan0.
			finals, err := preBindFinalEntries(dp, dataplane.SPActionDiscard)
			if err != nil {
				t.Fatalf("preBindFinalEntries: %v", err)
			}
			for _, f := range finals {
				if err := dp.InstallPolicy(f); err != nil {
					t.Fatalf("InstallPolicy(final): %v", err)
				}
			}
			dp.bound = "wan0"
		})
		w.state.vppRecovered(dataplane.VPPRecoveryCatchAllEvent{Err: nil})
		w.settle(t)

		if !w.state.discardInForce.Load() {
			t.Error("discardInForce = false after VPP recovery bound wan0 with DISCARD, want true")
		}
		if w.state.unmatchedRefused != nil {
			t.Errorf("unmatchedRefused = %v after VPP recovery installed DISCARD, want nil", w.state.unmatchedRefused)
		}
		if findings := answerSPDInstall(w.state); len(findings) != 0 {
			t.Errorf("answerSPDInstall returned %+v after VPP recovery installed DISCARD, want none", findings)
		}
	})

	t.Run("VPP recovery failed catch-all while bound keeps discard hold", func(t *testing.T) {
		var refusal finalEntryRefusal
		refusal.refuse(errSPDRefusedByTest)
		dp := &bindFinalsDP{requireIface: true, installErr: refusal.answer}
		w := startFinalEntryWorker(t, dp)
		keep := failClosedBypassEntry(t, "a-keep", "192.0.2.0/24")
		w.start(t, finalEntryConfig(t, dataplane.SPActionDiscard, keep))
		w.waitArmed(t)
		w.settle(t)
		if err := w.state.applyConfig(finalEntryConfig(t, dataplane.SPActionDiscard), applyReload); !errors.Is(err, errSPDRefusedByTest) {
			t.Fatalf("the commit answers %v, want the refusal", err)
		}
		refusal.accept()
		var beforeLive int
		w.locked(func() {
			if !w.state.holdsDiscard() {
				t.Fatal("setup: holdsDiscard = false, want active discard hold")
			}
			beforeLive = len(dp.live)
		})

		// VPP bound wan0 under C-1 Option A, but one catch-all failed during recovery.
		// Even though dp no longer refuses, retryPolicyInterface must preserve the hold
		// and must NOT install DISCARD prematurely while a-keep is missing.
		w.state.vppRecovered(dataplane.VPPRecoveryCatchAllEvent{Err: errSPDRefusedByTest})
		w.settle(t)
		w.locked(func() {
			if !w.state.finalEntryRetryDue() {
				t.Error("finalEntryRetryDue = false while recovery catch-all failed during hold")
			}
			if len(dp.live) != beforeLive {
				t.Errorf("dp.live grew from %d to %d during held recovery", beforeLive, len(dp.live))
			}
			for _, entry := range dp.live {
				if entry.Role == dataplane.PolicyRoleCatchAll && entry.Action == dataplane.SPActionDiscard && entry.Dir == dataplane.SADirIn {
					t.Errorf("held inbound DISCARD catch-all was installed prematurely")
				}
			}
		})

		if w.state.discardInForce.Load() {
			t.Error("discardInForce = true when recovery catch-all failed during hold, want false")
		}
		if message := oneFinding(t, w.state); !strings.Contains(message, "`vpn ipsec policy a-keep`") {
			t.Errorf("finding = %q, want missing a-keep hold message", message)
		}
	})
}
