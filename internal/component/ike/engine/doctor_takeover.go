// Design: docs/architecture/doctor-and-health-checks.md -- the runtime phase: checks only the daemon runs
// Related: doctor_runtime.go -- engineDoctorChecks, where this runtime check is declared and dispatched
// Related: takeover.go -- recordTakeoverRefusal, settleOldRules and holdOldTunnels, which write the records
// Related: apply.go -- recordReleaseRefusal, which records the interface that VPP did not release
// Related: doctor_spd_install.go -- spdRefusalMessage, the message of a recorded refusal

package engine

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// holdUsual is how long a tunnel can need after a start of ze before its hold is a warning.
// Most are back within seconds. When the peer has to start the negotiation, its dead peer
// detection must end the old session first.
const holdUsual = 2 * time.Minute

// takeoverCheckDecl declares the check at the runtime phase: its records live only in the
// daemon.
var takeoverCheckDecl = rpc.DoctorCheckDecl{
	Name:  "ipsec-takeover",
	Phase: rpc.DoctorPhaseRuntime,
	Order: 754,
	Codes: []string{
		codeDoctorIPsecTakeoverWaits,
		codeDoctorIPsecTunnelHold,
		codeDoctorIPsecSPDUndoIncomplete,
	},
}

// answerTakeover answers ipsec-takeover from the engine's process. It only reads. Safe for
// concurrent use: applyMu guards the records.
func answerTakeover(s *ikeEngineState) []rpc.DoctorCheckDiagnostic {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	return s.takeoverFindings(time.Now())
}

// takeoverFindings answers, in this order: one error while the takeover waits, one error for
// each old rule that the dataplane did not remove, one warning for each that Ze cannot read,
// one error for an interface that was not released, and one finding for each peer whose traffic
// is dropped until its tunnel is back. The caller holds applyMu.
//
// A refused bind stops the takeover too. The ipsec-spd-install check reports it, so the takeover
// is not reported beside it.
func (s *ikeEngineState) takeoverFindings(now time.Time) []rpc.DoctorCheckDiagnostic {
	var out []rpc.DoctorCheckDiagnostic
	if s.takeoverRefused != nil && s.policyInterfaceRefused == nil {
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorIPsecTakeoverWaits,
			Severity: severityError,
			Message:  spdRefusalMessage(s.takeoverRefused),
			Fix:      s.takeoverRefused.Fix(),
		})
	}
	waiting, left := s.tunnelHolds()
	refused := slices.Clone(s.oldRules.Refused)
	for _, rule := range left {
		// The settlement can have named the same hold, which has the same command.
		if !slices.ContainsFunc(refused, func(named dataplane.LeftRule) bool { return named.Fix == rule.Fix }) {
			refused = append(refused, rule)
		}
	}
	for _, rule := range refused {
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorIPsecSPDUndoIncomplete,
			Severity: severityError,
			Message:  "The configuration does not ask for it, but " + rule.Problem + ". The other tunnels work beside it, and Ze tries again to remove it.",
			Fix:      rule.Fix,
		})
	}
	for _, rule := range s.oldRules.Unread {
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorIPsecSPDUndoIncomplete,
			Severity: severityWarning,
			Message:  rule.Problem + ". Ze does not remove what it cannot read, and the tunnels work beside it. To end it, restart VPP at a quiet time: that ends all traffic until VPP is back, and packets can pass in the clear for a moment before Ze has its rules in again.",
			Fix:      rule.Fix,
		})
	}
	if s.releaseRefused != nil {
		out = append(out, releaseFinding(s.releaseRefused))
	}
	reported := make(map[string]bool)
	for i := range waiting {
		peer := waiting[i].Peer
		if reported[peer] {
			continue
		}
		reported[peer] = true
		out = append(out, holdFinding(peer, heldNetworks(waiting, peer), now.Sub(s.holdsSince)))
	}
	return out
}

// tunnelHolds asks the loaded dataplane for its holds. One without the contract has none.
func (s *ikeEngineState) tunnelHolds() (waiting []dataplane.TunnelHold, left []dataplane.LeftRule) {
	takeover, ok := dataplane.Get().(dataplane.TunnelTakeover)
	// refuse-by-default: guards takeoverFindings -- a dataplane without the contract holds no traffic back, so there is nothing to report
	if !ok {
		return nil, nil
	}
	return takeover.Holds()
}

func releaseFinding(err error) rpc.DoctorCheckDiagnostic {
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		refusal = opererr.Wrap(err,
			"Ze did not take its IPsec rules off an interface that the configuration does not name any more",
			"packets on that interface still meet these rules. Ze tries again every 10 seconds",
			"vppctl show ipsec spd bindings")
	}
	return rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorIPsecSPDUndoIncomplete,
		Severity: severityError,
		Message:  spdRefusalMessage(refusal),
		Fix:      refusal.Fix(),
	}
}

// holdFinding is the finding of one peer whose tunnel has been away for the time away. It is a
// fact and no problem at first, so that a healthy restart does not look like a fault.
func holdFinding(peer string, networks []string, away time.Duration) rpc.DoctorCheckDiagnostic {
	var tb textbuf.Buffer
	tb.Str("Ze drops the traffic ").Str(strings.Join(networks, ", and ")).
		Str(", because the tunnel of peer `").Str(peer).
		Str("` is not back yet. An earlier ze had it, and Ze lets nothing of it out in the clear. ")
	severity := severityInfo
	if away > holdUsual {
		severity = severityWarning
		tb.Str("The tunnel has been away for more than ").Int(int64(holdUsual / time.Minute)).
			Str(" minutes, so check whether the peer answers. ")
	} else {
		tb.Str("This is normal for a moment after a start: it ends when the tunnel is up. ")
	}
	tb.Str("To end it without the tunnel, enter `configure`, `delete vpn ipsec site-to-site peer ").Str(peer).
		Str("` and `commit`: the traffic then follows `vpn ipsec policy` and `vpn ipsec unmatched`. ").
		Str("If it keeps you out of this router, do that on its console.")
	return rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorIPsecTunnelHold,
		Severity: severity,
		Message:  tb.String(),
		Fix:      fixShowIPsecSA,
	}
}

// heldNetworks words the traffic that the holds of peer drop, each pair of networks once for
// both directions.
func heldNetworks(holds []dataplane.TunnelHold, peer string) []string {
	var networks []string
	for i := range holds {
		if holds[i].Peer != peer {
			continue
		}
		policy := &holds[i].Policy
		local, remote := policy.Src, policy.Dst
		localPort, remotePort := policy.SrcPort, policy.DstPort
		if policy.Dir == dataplane.SADirIn {
			local, remote = remote, local
			localPort, remotePort = remotePort, localPort
		}
		var tb textbuf.Buffer
		tb.Str("between ").Str(local.String()).Str(" and ").Str(remote.String())
		if policy.UpperProto != 0 {
			tb.Str(" of protocol ").Uint8(policy.UpperProto)
		}
		if !localPort.IsAny() {
			tb.Str(" with local port ").Uint16(localPort.Port)
		}
		if !remotePort.IsAny() {
			tb.Str(" with remote port ").Uint16(remotePort.Port)
		}
		text := tb.String()
		if !slices.Contains(networks, text) {
			networks = append(networks, text)
		}
	}
	return networks
}
