// Design: docs/architecture/doctor-and-health-checks.md -- the BGP engine's runtime doctor check
// Related: doctor_snapshot.go -- the snapshot of a running reactor this check judges
// Related: doctor_codes.go -- the codes bgp-runtime declares
// Related: source_session_diagnostic.go -- the other runtime check the reactor registers

package reactor

import (
	"strings"
	"time"

	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bgpRuntimeCheckName names the reactor's runtime doctor check in the registry.
const bgpRuntimeCheckName = "bgp-runtime"

// heldPeersNamedMax bounds the peers a peers-not-started finding names; the
// rest are counted, so the message stays readable on a box with many peers.
const heldPeersNamedMax = 8

// The reactor always runs in the daemon's process (bgp/plugin attaches it to
// the coordinator in process), so a runtime check it registers from its own
// init() reads the live reactor on `show doctor`, as bgp-source-receipt-issuer
// does. It declares no bus warning code: recent-events leaves to a runtime
// check every active warning whose code that check declares, so a declared
// warning this check does not report would vanish from `show doctor`.
func init() {
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name: bgpRuntimeCheckName, Phase: diagnostic.DoctorPhaseRuntime, Order: 736,
		Component: reportSourceBGP, Dependencies: []string{"bgp-reactor"},
		Platforms: []string{diagnostic.DoctorPlatformAny},
		Codes: []string{
			codeDoctorBGPPeersNotStarted,
			bgpserver.CodeDoctorBGPOpenValidationUnavailable,
			codeDoctorBGPFilterFailing,
		},
		Check: bgpRuntimeDiagnostics,
	}); err != nil {
		panic("BUG: bgp reactor: bgp-runtime doctor registration failed: " + err.Error())
	}
}

// bgpRuntimeDiagnostics answers one finding per problem the running reactor
// holds. A reactor is judged from the snapshot it gives while its run is live
// (doctorReactors); with no reactor published there is no live state to judge
// and the check answers no finding, which is the guard for a daemon whose
// reactor never started: the startup check reports that.
func bgpRuntimeDiagnostics(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	return doctorReactors.diagnostics()
}

// bgpRuntimeFindings judges one reactor's snapshot. Each problem class is one
// block here over the state the snapshot carries for it.
func bgpRuntimeFindings(snapshot *doctorSnapshot) []diagnostic.Diagnostic {
	var findings []diagnostic.Diagnostic
	if snapshot.peerStart.refused {
		findings = append(findings, peersNotStartedFinding(&snapshot.peerStart))
	}
	for i := range snapshot.peers {
		peer := &snapshot.peers[i]
		if len(peer.openValidation.plugins) > 0 {
			findings = append(findings, openValidationUnavailableFinding(peer))
		}
	}
	return findings
}

// peersNotStartedFinding reports a refused peer start: the peer and family
// that caused it, what it costs, and the peers it holds. The fix deletes the
// family; the message names the restart, because the barrier a refusal closed
// is opened again only by a new run of the engine.
func peersNotStartedFinding(start *peerStartSnapshot) diagnostic.Diagnostic {
	named := start.heldPeers
	if len(named) > heldPeersNamedMax {
		named = named[:heldPeersNamedMax]
	}
	var b textbuf.Buffer
	b.Str("BGP started no peer: peer ").Str(start.peer).Str(" is configured with family ").Str(start.family).
		Str(", and no loaded plugin decodes that family. No BGP peer connects until the family is deleted or its plugin is loaded, and Ze is restarted with ze request restart. Peers not started: ").
		Str(strings.Join(named, ", "))
	if more := len(start.heldPeers) - len(named); more > 0 {
		b.Str(" and ").Int(int64(more)).Str(" more")
	}
	b.Byte('.')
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
	b.Str("BGP peer ").Str(peer.address).Str(" was refused at OPEN: plugin ").
		Str(strings.Join(peer.openValidation.plugins, ", ")).
		Str(" validates this peer's OPEN and did not answer at ").
		Str(peer.openValidation.at.UTC().Format(time.RFC3339)).
		Str(". Ze refuses the session rather than establish it unchecked, so the peer stays down until the plugin answers.")
	return diagnostic.Diagnostic{
		Code:     bgpserver.CodeDoctorBGPOpenValidationUnavailable,
		Severity: diagnostic.SeverityError,
		Message:  b.String(),
		Fix:      bgpserver.OpenValidationUnavailableFix,
	}
}
