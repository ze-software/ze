// Design: docs/architecture/doctor-and-health-checks.md -- the BGP engine's runtime doctor check
// Related: doctor_snapshot.go -- the snapshot of a running reactor this check judges
// Related: doctor_codes.go -- the codes bgp-runtime declares
// Related: source_session_diagnostic.go -- the other runtime check the reactor registers

package reactor

import (
	"slices"
	"strings"
	"time"

	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bgpRuntimeCheckName names the reactor's runtime doctor check in the registry.
const bgpRuntimeCheckName = "bgp-runtime"

// doctorDepBGPReactor names the BGP reactor dependency shared by runtime doctor checks.
const doctorDepBGPReactor = "bgp-reactor"

// heldPeersNamedMax keeps each finding readable on a box with many held peers.
const heldPeersNamedMax = 8

// The reactor always runs in the daemon's process (bgp/plugin attaches it to
// the coordinator in process), so a runtime check it registers from its own
// init() reads the live reactor on `show doctor`, as bgp-source-receipt-issuer
// does. It reports every stale family with the saved config check. It also
// reports the active prefix hold, including the count that triggered it.
// Other bus warnings stay with recent-events.
func init() {
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name: bgpRuntimeCheckName, Phase: diagnostic.DoctorPhaseRuntime, Order: 736,
		Component: reportSourceBGP, Dependencies: []string{doctorDepBGPReactor},
		Platforms: []string{diagnostic.DoctorPlatformAny},
		Codes: []string{
			bgpserver.CodeDoctorBGPPluginsNotReady,
			codeDoctorBGPRecoveryOwnerMissing,
			codeDoctorBGPListenerDown,
			codeDoctorBGPAddressWatchStopped,
			codeDoctorBGPAddressReadFailed, codeDoctorBGPCacheAckTracking,
			codeDoctorBGPNeighborWatchStopped,
			codeDoctorBGPFamilyNotNegotiated,
			codeDoctorBGPPathsLimitUnenforced,
			codeDoctorBGPReadPaused, codeDoctorBGPTeardownNotQueued,
			codeDoctorBGPContextExhausted,
			codeDoctorBGPCaptureStopped,
			codeDoctorBGPBFDUnavailable,
			codeDoctorBGPCachePressure,
			codeDoctorBGPPeersNotStarted,
			bgpserver.CodeDoctorBGPOpenValidationUnavailable,
			codeDoctorBGPFilterFailing,
			codeDoctorBGPFilterNotCompiled, codeDoctorBGPConfigNotInEffect,
			codeDoctorBGPPeerCongested,
			codeDoctorBGPRouteNotSent, codeDoctorBGPSendRefused, codeDoctorBGPForwardSuppressed,
			codeDoctorBGPMalformedFromPeer, codeDoctorBGPASSetWithdrawn, codeDoctorBGPASPathEditSkipped,
			codeDoctorBGPReceivedRouteRefused,
			codeDoctorBGPPrefixHold, codeDoctorBGPPeerAwaitsFilterData, codeDoctorBGPPeerAwaitsAddress,
			CodeDoctorBGPPrefixStale,
			CodeDoctorBGPDynamicPeerRefused,
			CodeDoctorBGPDefaultOriginateNotSent,
			CodeDoctorBGPRFC8212NoPolicy,
		},
		Check: bgpRuntimeDiagnostics,
	}); err != nil {
		panic("BUG: bgp reactor: bgp-runtime doctor registration failed: " + err.Error())
	}
	registerReadvertiseDiagnostic()
}

// bgpRuntimeDiagnostics answers one finding per problem the running reactor
// holds. A reactor is judged from the snapshot it gives while its run is live
// (doctorReactors); with no reactor published there is no live state to judge
// and the check answers no finding, which is the guard for a daemon whose
// reactor never started: the startup check reports that.
func bgpRuntimeDiagnostics(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	return doctorReactors.diagnostics(ctx)
}

// bgpRuntimeFindings judges one reactor's snapshot. Each problem class is one
// block here over the state the snapshot carries for it.
func bgpRuntimeFindings(snapshot *doctorSnapshot) []diagnostic.Diagnostic {
	findings := slices.Concat(snapshot.groups, snapshot.runtimeFindings)
	if snapshot.peerStart.refused {
		start := &snapshot.peerStart
		if len(start.heldPeers) == 0 {
			findings = append(findings, peersNotStartedFinding(start, nil))
		}
		for peers := range slices.Chunk(start.heldPeers, heldPeersNamedMax) {
			findings = append(findings, peersNotStartedFinding(start, peers))
		}
	}
	for i := range snapshot.peers {
		peer := &snapshot.peers[i]
		findings = append(findings, peer.runtimeFindings...)
		for _, finding := range peer.configFindings {
			if snapshot.saved[finding.key()] {
				continue
			}
			severity := diagnostic.SeverityWarning
			if finding.Code == CodeDoctorBGPDefaultOriginateNotSent {
				severity = diagnostic.SeverityError
			}
			findings = append(findings, diagnostic.Diagnostic{
				Code: finding.Code, Message: finding.Subject + ": " + finding.Message,
				Fix: finding.Fix, Severity: severity,
			})
		}
		if len(peer.openValidation.plugins) > 0 {
			findings = append(findings, openValidationUnavailableFinding(peer))
		}
	}
	return findings
}

// peersNotStartedFinding gives one group of held peers the cause and repair.
func peersNotStartedFinding(start *peerStartSnapshot, peers []string) diagnostic.Diagnostic {
	var b textbuf.Buffer
	if start.family == "" {
		b.Str("The configured families now have decoders. Committing the correction starts the waiting peers. ")
	} else {
		b.Str("BGP peer startup is held: peer ").Str(start.peer).Str(" is configured with family ").Str(start.family).
			Str(", and no loaded plugin decodes that family. Delete the family or load its decoder, then commit. ")
	}
	b.Str("Peers not started: ").Str(strings.Join(peers, ", ")).Byte('.')
	return diagnostic.Diagnostic{
		Code:     codeDoctorBGPPeersNotStarted,
		Severity: diagnostic.SeverityError,
		Message:  b.String(),
		Fix:      start.fix,
	}
}

// openValidationUnavailableFinding reports a peer whose last OPEN was refused
// because the plugins that hold its OPEN policy did not answer.
func openValidationUnavailableFinding(peer *peerDoctorSnapshot) diagnostic.Diagnostic {
	var b textbuf.Buffer
	b.Str("BGP refused the OPEN for peer ").Str(peer.address).Str(" on ")
	if peer.openValidation.provisional {
		b.Str("provisional ")
	}
	b.Str("connection ").Uint(peer.openValidation.connectionID).Str(" at ").
		Str(peer.openValidation.at.UTC().Format(time.RFC3339)).
		Str(". No validation answer from ").Str(strings.Join(peer.openValidation.plugins, ", ")).
		Str(". Current peer state: ").Str(peer.state.String()).Byte('.')
	return diagnostic.Diagnostic{
		Code:     bgpserver.CodeDoctorBGPOpenValidationUnavailable,
		Severity: diagnostic.SeverityError,
		Message:  b.String(),
		Fix:      bgpserver.OpenValidationUnavailableFix,
	}
}
