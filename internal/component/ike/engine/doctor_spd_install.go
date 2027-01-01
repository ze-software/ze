// Design: docs/architecture/doctor-and-health-checks.md -- the runtime phase: checks only the daemon runs
// Related: doctor_runtime.go -- engineDoctorChecks, where this runtime check is declared and dispatched
// Related: spd_policy.go -- installSPDPoliciesAtStart, which records the entries the start could not install
// Related: spd_policy.go -- spdReconcile, what each reconcile left in the dataplane, selector by selector
// Related: apply.go -- assertUnmatched, which records a catch-all the start could not install
// RFC: standards/rfc/short/rfc4301.md -- the SPD management interface (Section 4.4.1)

package engine

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// spdInstallCheckName names the check in the engine's Stage 1 registration and in the
// doctor callback's dispatch.
const spdInstallCheckName = "ipsec-spd-install"

// spdInstallCheckDecl declares the check at the runtime phase, so show doctor asks the
// running engine: the record of what the start installed lives only in the daemon
// (ai/rules/plugins.md).
var spdInstallCheckDecl = rpc.DoctorCheckDecl{
	Name:  spdInstallCheckName,
	Phase: rpc.DoctorPhaseRuntime,
	Order: 746,
	Codes: []string{
		codeDoctorIPsecSPDInterfaceUnresolvable,
		codeDoctorIPsecSPDInterfaceConflict,
		codeDoctorIPsecSPDCatchAllMissing,
		codeDoctorIPsecSPDExemptionMissing,
		codeDoctorIPsecSPDInstallRefused,
		codeDoctorIPsecSPDUndoIncomplete,
	},
}

// recordSPDReconcile folds what one reconcile left in the dataplane into spdDiverged.
// The caller holds applyMu, as every apply does.
//
// The record is NOT replaced by each apply, because a reconcile rewrites only the
// selectors of the entries it changed: a divergence at a selector no later reconcile
// touches is still in the dataplane, so it stays recorded and reported until a restart
// rebuilds the SPD. A reconcile that leaves a selector holding what the running
// configuration means (an install, a restore or a removal the dataplane accepted)
// clears that selector's record, and one that fails there again replaces it. Settled
// selectors are applied before diverged ones, because the undo of a write runs after
// the write (spdReconcile).
func (s *ikeEngineState) recordSPDReconcile(outcome spdReconcile) {
	for _, sel := range outcome.settled {
		delete(s.spdDiverged, sel)
	}
	for _, d := range outcome.diverged {
		if s.spdDiverged == nil {
			s.spdDiverged = make(map[spdSelector]spdDivergence)
		}
		s.spdDiverged[d.selector] = d
	}
	if len(s.spdDiverged) == 0 {
		s.spdDiverged = nil
	}
}

// answerSPDInstall answers ipsec-spd-install from the engine's process: first one error
// when the start could not install the SPD catch-all whole and no later apply or retry has,
// or the timed retry holds it back (unmatchedRefused, assertUnmatched,
// retryNodeWideFinalEntry), saying plainly that it is not in force, and one for each bound
// XFRM interface whose own catch-all the start, a timed retry or an address event could
// not install, in name order (interfaceCatchAllRefused, recordInterfaceCatchAllRefusals);
// then one for each bound XFRM interface with an exemption the last full install pass
// could not place, in name order (interfaceExemptionRefused); then one error for each
// operator SPD entry of the running configuration that the dataplane refused at the start
// and that no later apply or retry has installed, in entry name order; then the holds of
// tunnels that it refused or did not release (holdRefused, holds); then one error for
// each selector at which a failed reconcile step left the dataplane disagreeing with the
// running configuration (recordSPDReconcile), in message order; then what a failed install or
// removal of a Child SA left (childPolicyFindings).
//
// A reload never leaves a refused entry behind: its refusal refuses the commit and
// keeps the running entries (reconcileSPDPolicies), so only the start, which nothing
// can refuse, records one (installSPDPoliciesAtStart). An accepted reload installs
// every entry it holds, a refused one included, and clears the record (applyConfig). A
// retry that puts an entry in clears that entry's record (retryRefusedSPDPolicies).
//
// Safe for concurrent use: applyMu guards both records, as it guards every member the
// apply writes.
func answerSPDInstall(s *ikeEngineState) []rpc.DoctorCheckDiagnostic {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	out := make([]rpc.DoctorCheckDiagnostic, 0, 2+len(s.interfaceCatchAllRefused)+len(s.spdRefused)+len(s.spdDiverged))
	if s.policyInterfaceRefused != nil {
		code := s.policyInterfaceRefusalCode
		if code == "" {
			code = codeDoctorIPsecSPDInterfaceUnresolvable
		}
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     code,
			Severity: severityError,
			Message:  spdRefusalMessage(s.policyInterfaceRefused),
			Fix:      s.policyInterfaceRefused.Fix(),
		})
	}
	missing := make([]*opererr.Error, 0, 1+len(s.interfaceCatchAllRefused))
	if s.unmatchedRefused != nil {
		missing = append(missing, s.unmatchedRefused)
	}
	for _, name := range slices.Sorted(maps.Keys(s.interfaceCatchAllRefused)) {
		missing = append(missing, s.interfaceCatchAllRefused[name])
	}
	for _, refusal := range missing {
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorIPsecSPDCatchAllMissing,
			Severity: severityError,
			Message:  spdRefusalMessage(refusal),
			Fix:      refusal.Fix(),
		})
	}
	for _, name := range slices.Sorted(maps.Keys(s.interfaceExemptionRefused)) {
		refusal := s.interfaceExemptionRefused[name]
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorIPsecSPDExemptionMissing,
			Severity: severityError,
			Message:  spdRefusalMessage(refusal),
			Fix:      refusal.Fix(),
		})
	}
	for _, name := range slices.Sorted(maps.Keys(s.spdRefused)) {
		refusal := s.spdRefused[name]
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorIPsecSPDInstallRefused,
			Severity: severityError,
			Message:  spdRefusalMessage(refusal),
			Fix:      refusal.Fix(),
		})
	}
	for _, key := range sortedHolds(s.holdRefused) {
		refusal := s.holdRefused[key]
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorIPsecSPDInstallRefused,
			Severity: severityError,
			Message:  spdRefusalMessage(refusal),
			Fix:      refusal.Fix(),
		})
	}
	for _, key := range sortedHolds(s.holds) {
		cause := s.holds[key].leftBehind
		if cause == "" {
			continue
		}
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorIPsecSPDUndoIncomplete,
			Severity: severityError,
			Message: "The dataplane still drops the traffic of site-to-site peer " + key.peer + " (" + key.selector.source +
				" to " + key.selector.target + "), which left the configuration: removing that entry failed. The dataplane answered: " +
				cause + ".",
			Fix: spdInstallFixRestart(),
		})
	}
	diverged := make([]string, 0, len(s.spdDiverged))
	for _, d := range s.spdDiverged {
		diverged = append(diverged, d.message())
	}
	slices.Sort(diverged)
	for _, message := range diverged {
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorIPsecSPDUndoIncomplete,
			Severity: severityError,
			Message:  message,
			Fix:      spdInstallFixRestart(),
		})
	}
	return append(out, childPolicyFindings(s.peers)...)
}

// childPolicyFindings answers what a failed install or removal of a Child SA left wrong in
// the SPD: each running tunnel that did not get a policy back after a newer one failed
// (ChildSA.policyRestoreFailed), by peer name, and then each policy the dataplane did not
// release (spdLeft), by its text. A policy that a new Child SA took over is no finding.
func childPolicyFindings(peers map[string]*PeerSession) []rpc.DoctorCheckDiagnostic {
	peersMu.RLock()
	running := maps.Clone(peers)
	peersMu.RUnlock()
	var out []rpc.DoctorCheckDiagnostic
	add := func(message, fix string) {
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code: codeDoctorIPsecSPDUndoIncomplete, Severity: severityError, Message: message, Fix: fix,
		})
	}
	for _, name := range slices.Sorted(maps.Keys(running)) {
		child := running[name].getChildSA()
		if child == nil {
			continue
		}
		if atomic.LoadUint32(&child.policyRestoreFailed) == 0 {
			continue
		}
		add("The running tunnel of site-to-site peer "+name+" lost a policy: a newer Child SA replaced it and failed, "+
			"and the dataplane refused to put it back, so traffic of the tunnel may be dropped.", fixClearPeerSA(name))
	}
	left := spdLeft.childPolicies()
	slices.SortFunc(left, func(a, b dataplane.SPParams) int {
		return cmp.Or(cmp.Compare(a.Owner, b.Owner), cmp.Compare(policySelectorText(&a), policySelectorText(&b)))
	})
	for i := range left {
		fix := spdInstallFixRestart()
		if _, configured := running[left[i].Owner]; configured {
			fix = fixClearPeerSA(left[i].Owner)
		}
		add("The dataplane still holds a policy of a tunnel of site-to-site peer "+left[i].Owner+" that is gone ("+
			policySelectorText(&left[i])+"): removing it failed, and it still decides that traffic.", fix)
	}
	return out
}

// spdRefusalMessage is the doctor message of a recorded refusal: its problem,
// why it matters, and the dataplane's own answer as the evidence. A cause that joins
// several answers (installUnmatchedAtStart, one per refused entry) is written on one line,
// each answer after a semicolon, because a finding is one line.
func spdRefusalMessage(refusal *opererr.Error) string {
	message := refusal.Problem() + ". " + refusal.Why() + "."
	if cause := refusal.Unwrap(); cause != nil {
		message += " The dataplane answered: " + strings.ReplaceAll(cause.Error(), "\n", "; ") + "."
	}
	return message
}
