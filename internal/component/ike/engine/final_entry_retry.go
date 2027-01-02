// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- the address worker that owns this timer
// Related: dynamic_wan.go -- addressWorker.run, the one goroutine that arms, fires and stops the timer
// Related: apply.go -- unmatchedRefused, interfaceCatchAllRefused and spdRefused, the refusals that arm it, and assertUnmatched
// Related: spd_policy.go -- installEachSPDPolicy, the install pass of the refused operator entries
// Related: unmatched.go -- unmatchedStartRefusal, which tells the operator of this retry
// Related: unmatched_xfrm_interface.go -- the final entries of the bound XFRM interfaces, and their record rules
// Related: tunnel_hold.go -- retryHolds, the holds the dataplane refused or did not release
// Related: takeover.go -- the rules of an earlier ze, which the same timer goes on with
// RFC: standards/rfc/short/rfc4301.md -- Section 5, the disposition of an unmatched packet

package engine

import (
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/opererr"
)

// finalEntryRetry is the wait between two timed passes over the SPD entries recorded as
// refused, the final ones and the operator's.
const finalEntryRetry = 10 * time.Second

// startFinalEntryTimerFn starts one wait of finalEntryRetry. It answers the channel that
// delivers when the wait is over and the function that ends the wait early. A test
// replaces it before startAddressWorker, which reads it once, and restores it in
// t.Cleanup, so the test decides when the wait is over.
var startFinalEntryTimerFn = func() (<-chan time.Time, func() bool) {
	timer := time.NewTimer(finalEntryRetry)
	return timer.C, timer.Stop
}

// finalEntryTimer is the address worker's timer for the refused SPD entries. Its zero
// value with start set is a timer that is not armed. Only addressWorker.run touches it,
// so it holds no lock.
type finalEntryTimer struct {
	// start begins one wait (startFinalEntryTimerFn).
	start func() (<-chan time.Time, func() bool)
	// due delivers when the wait is over. It is nil while the timer is not armed, so
	// run's select never picks it.
	due <-chan time.Time
	// cancel ends the wait in progress; nil while the timer is not armed.
	cancel func() bool
}

// arm starts a wait when s records a refused entry the timer serves. A timer that
// is already armed keeps its deadline, so a stream of address events cannot put the
// timed pass off.
func (f *finalEntryTimer) arm(s *ikeEngineState) {
	if f.due != nil {
		return
	}
	if !s.wantsFinalEntryRetry() {
		return
	}
	f.due, f.cancel = f.start()
}

// disarm ends the wait in progress and leaves the timer not armed. It is also called
// after the wait is over, and does nothing on a timer that is not armed.
func (f *finalEntryTimer) disarm() {
	if f.due == nil {
		return
	}
	f.cancel()
	f.due, f.cancel = nil, nil
}

// wantsFinalEntryRetry reports whether the worker's timer has a refused entry to serve. It
// takes applyMu.
func (s *ikeEngineState) wantsFinalEntryRetry() bool {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	return s.finalEntryRetryDue()
}

// finalEntryRetryDue reports whether the running configuration has an SPD entry recorded as
// refused on a dataplane the timer serves: the node-wide final entry, the final entry of a
// bound XFRM interface, an operator entry, or the hold of a tunnel. The start records all
// four, and an address event the second. A hold that the dataplane did not release is due too. It answers false before the first apply and with no dataplane loaded.
//
// An operator entry alone keeps the timer armed, because a bypass refused under a DISCARD
// in force can be the one that lets the operator in.
//
// VPP binds its SPD to one interface and is served too: a final entry there replaces no
// entry of another role (vppSameSPDScope). Two more things are due on VPP and on the Linux
// kernel: a takeover that waits, and an old rule that is still there. On VPP so is an interface
// that it did not release. The caller holds applyMu.
func (s *ikeEngineState) finalEntryRetryDue() bool {
	if s.applied == nil {
		return false
	}
	if s.deletionOpen() {
		return false // The records are those of the rules that a rollback would keep.
	}
	dp := dataplane.Get()
	if dp == nil {
		return false
	}
	if len(s.spdRefused) > 0 {
		return true
	}
	if s.takeoverRefused != nil {
		return true
	}
	if s.oldRules.TryAgain() {
		return true
	}
	if s.releaseRefused != nil && !s.txOpen {
		return true
	}
	if s.policyInterfaceRefused != nil && s.applied.Interface != "" {
		return true // The final entry waits for this bind, as after a restart of VPP.
	}
	if s.holdRetryDue() {
		return true
	}
	return s.unmatchedRefused != nil || len(s.interfaceCatchAllRefused) > 0
}

// retryRefusedFinalEntries is the timed pass: it tries again to install each entry recorded
// as refused, the node-wide final entry first, then the operator entries that stand on it,
// then the holds of the tunnels (retryHolds), then the final entries of the bound XFRM interfaces. It holds applyMu throughout, so it
// never runs beside an apply, and asks finalEntryRetryDue again, because an apply may have
// changed the record or the dataplane since the timer was armed.
//
// RFC 4301 Section 5: "If no policy is found in the SPD that matches a packet (for either
// inbound or outbound traffic), the packet MUST be discarded."
//
// The pass keeps the start's rules: each entry the dataplane accepts stays in, and a
// refusal is recorded. The operator entries are tried only while the node-wide final entry is
// in, whichever apply or retry put it there, and never while it is refused or held back. The
// interfaces wait for neither.
//
// A takeover that waits goes on first. On VPP that is retryPolicyInterface. On the Linux kernel,
// which binds nothing, it is the order of the start: the list of the old rules, the entries that
// were refused, the old entries that let packets pass, the holds, every entry of the bound XFRM
// interfaces, the settlement and the peers.
func (s *ikeEngineState) retryRefusedFinalEntries() {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	if !s.finalEntryRetryDue() {
		return
	}
	dp := dataplane.Get()
	if dp.RequiresPolicyInterface() {
		if isEmptyIPsecConfig(s.applied) {
			if !s.txOpen {
				s.endApply()
			}
			return
		}
	}
	if s.releaseRefused != nil && !s.txOpen {
		s.endApply()
	}
	waited := s.takeoverRefused != nil
	rebind := s.policyInterfaceRefused != nil || waited
	if rebind && dp.RequiresPolicyInterface() {
		// VPP has no interface to judge yet, or still the rules of an earlier ze. The bind
		// brings the final entry, and after it the operator entries.
		s.retryPolicyInterface(dp, s.applied.Interface)
		return
	}
	if waited {
		if err := s.holdOldTunnels(dp, s.applied); err != nil {
			s.recordTakeoverRefusal(s.applied.Interface, err)
			return
		}
	}
	entriesWaited := s.entriesWait // retryRefusedSPDPolicies clears it.
	recovered := s.retryNodeWideFinalEntry(dp)
	// Entries that waited for the takeover go in as at a start, whatever the final entry meets.
	if s.unmatchedRefused == nil || s.entriesWait {
		s.retryRefusedSPDPolicies(dp)
	}
	// Behind the operator entries, because one of them can pass what a hold would drop.
	if waited {
		s.removeOldPassesAtStart(dp, s.applied.Interface)
		// Every hold, because one that waited is not recorded as refused.
		s.installHoldsAtStart(dp, s.applied)
	} else {
		s.retryHolds(dp)
	}
	if recovered {
		// The discard now cuts the router's own clear traffic, so the start's line about an
		// implicit discard is owed, after the operator entries that exempt some of it.
		warnImplicitDiscardAtStart(s.applied, s.log)
	}
	if entriesWaited {
		// The entries of an XFRM interface that waited are in no record, so this is the whole pass.
		s.followXFRMInterfaces(dp)
	} else {
		s.retryInterfaceFinalEntries(dp)
	}
	// After the final and the operator entries, because an old final entry stays until its
	// successor is in.
	if waited || s.oldRules.TryAgain() {
		s.settleOldRules(dp)
	}
	if waited && s.takeoverRefused == nil {
		s.publishReEstablish(s.plan)
		s.startPeers()
	}
}

// retryNodeWideFinalEntry is the node-wide step of retryRefusedFinalEntries, and does
// nothing when that entry is not recorded as refused. Once the whole entry is in
// (assertUnmatched), one Info line says so. It reports whether this call put the entry in.
//
// A DISCARD is held back while an entry of the running configuration is missing
// (missingRunningEntry): the missing entry may be the one that lets the operator in. A
// BYPASS cuts nothing, so it is never held. The caller holds applyMu.
func (s *ikeEngineState) retryNodeWideFinalEntry(dp dataplane.Dataplane) bool {
	if s.unmatchedRefused == nil && !s.entriesWait {
		return false
	}
	action := s.applied.Unmatched
	if s.holdsDiscard() {
		return false
	}
	inForce, err := s.assertUnmatched(dp, action, applyStartup)
	// The start phase answers an error only for a missing dataplane, and finalEntryRetryDue
	// found one loaded, which only an apply unloads. The branch stays so that an error a later
	// change adds is logged and not dropped.
	//
	// refuse-by-default: guards retryRefusedFinalEntries -- false is "not in", and the refusal stays recorded, so no operator entry is tried
	if err != nil {
		s.log.Error("ike: Ze could not try the SPD catch-all again", "error", err,
			"fix", spdInstallFixRestart(), "code", codeDoctorIPsecSPDCatchAllMissing)
		return false
	}
	if !inForce {
		return false
	}
	s.discardInForce.Store(action == dataplane.SPActionDiscard)
	s.log.Info("ike: the SPD catch-all is now installed, `vpn ipsec unmatched " + unmatchedActionName(action) + "` is in force")
	return true
}

// retryInterfaceFinalEntries is the interface step of retryRefusedFinalEntries. It reads
// the recorded interfaces and tries their final entries, and no other: it touches no
// exemption, no guard and no other interface, because each of those logs its own refusal
// and would then log it every finalEntryRetry.
//
// Once an interface's final entry is in, one Info line names it, and one full pass
// (followXFRMInterfaces) places its guard and its exemptions after that entry. The caller
// holds applyMu, and dp keeps one SPD for each if_id (finalEntryRetryDue).
func (s *ikeEngineState) retryInterfaceFinalEntries(dp dataplane.Dataplane) {
	recorded := slices.Sorted(maps.Keys(s.interfaceCatchAllRefused))
	if len(recorded) == 0 {
		return
	}
	plan := newXFRMInterfacePlan()
	for _, name := range recorded {
		if facts, read := s.readBoundXFRMInterface(name); read {
			plan.addFinalEntries(name, facts)
		}
	}
	noFinalEntry, waits := s.placeXFRMInterfaceFinalEntries(dp, plan)
	if waits {
		// The pass that ends the wait does a full round over the interfaces.
		return
	}
	s.recordInterfaceCatchAllRefusals(noFinalEntry, interfaceCatchAllLaterRefusal)
	if s.logInterfacesRecovered(recorded) {
		s.followXFRMInterfaces(dp)
	}
}

// finalEntryRetryClause is how the refusal of a final entry the timer serves ends: what Ze
// does by itself. The cause stands in the sentence before it.
func finalEntryRetryClause() string {
	return triesAgainEveryRetry() + ", and installs the catch-all once the cause is gone"
}

// operatorEntryRetryClause is finalEntryRetryClause for an operator entry. It names the
// condition too, because the timed pass tries no operator entry while the node-wide final
// entry is refused or held back.
func operatorEntryRetryClause() string {
	return "Remove the cause the dataplane names. " + triesAgainEveryRetry() +
		" while the SPD catch-all is installed, and installs the entry once the cause is gone"
}

// triesAgainEveryRetry opens both clauses above with the interval of the timer.
func triesAgainEveryRetry() string {
	return "Ze tries again every " + strconv.Itoa(int(finalEntryRetry/time.Second)) + " seconds"
}

// holdsDiscard reports whether the DISCARD that is not in force has to wait, because an entry
// of the running configuration is missing that may be the one that lets the operator in. It
// records that as the reason. The timer and an address event both ask it. The caller holds
// applyMu.
func (s *ikeEngineState) holdsDiscard() bool {
	if s.unmatchedRefused == nil {
		return false
	}
	if s.applied.Unmatched != dataplane.SPActionDiscard {
		return false
	}
	name, missing := s.missingRunningEntry()
	if !missing {
		return false
	}
	s.recordUnmatchedRefusal(unmatchedHeldRefusal(name))
	return true
}

// missingRunningEntry answers the first operator entry of the running configuration, in
// name order, that is neither installed in its running form nor recorded as refused.
//
// A commit refused at the node-wide final entry leaves such an entry behind: the reload had
// already reconciled the operator entries (applyConfigLocked), so installedSPD holds the
// refused configuration's entries and spdRefused is empty. The forms are compared, not the
// names, because that commit may have changed an entry and kept its name. The caller holds
// applyMu, after the first apply.
func (s *ikeEngineState) missingRunningEntry() (string, bool) {
	for _, name := range slices.Sorted(maps.Keys(s.applied.Policies)) {
		if _, refused := s.spdRefused[name]; refused {
			continue
		}
		if held, ok := s.installedSPD[name]; ok && spdPolicySame(held, s.applied.Policies[name]) {
			continue
		}
		return name, true
	}
	return "", false
}

// unmatchedHeldRefusal is the operator error for a DISCARD final entry the timed pass holds
// back because the running operator entry name is missing. It takes the place of
// unmatchedStartRefusal in the record. It carries no cause, because the pass asked the
// dataplane nothing.
func unmatchedHeldRefusal(name string) *opererr.Error {
	return opererr.New(
		"The default discard is NOT in force: Ze holds back the SPD catch-all `vpn ipsec unmatched discard`, "+
			"because the running entry `vpn ipsec policy "+name+"` is not installed",
		"A refused commit removed or changed that entry, and without it the discard could drop traffic the entry lets through, "+
			"such as SSH to this router. Until then the kernel passes traffic that no SPD entry matches in the clear. "+
			"A restart of Ze installs both, and so does the next accepted commit that changes `vpn ipsec`",
		spdInstallFixRestart())
}
