// Design: docs/architecture/doctor-and-health-checks.md -- the BGP engine's runtime doctor check
// Related: doctor_codes.go -- the codes bgp-runtime declares
// Related: source_session_diagnostic.go -- the other runtime check the reactor registers

package reactor

import "github.com/ze-software/ze/internal/core/diagnostic"

// bgpRuntimeCheckName names the reactor's runtime doctor check in the registry.
const bgpRuntimeCheckName = "bgp-runtime"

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
		Codes:     []string{codeDoctorBGPPeersNotStarted, codeDoctorBGPFilterFailing},
		Check:     bgpRuntimeDiagnostics,
	}); err != nil {
		panic("BUG: bgp reactor: bgp-runtime doctor registration failed: " + err.Error())
	}
}

// bgpRuntimeDiagnostics answers one finding per problem the running reactor
// holds. No reactor publishes a doctor snapshot yet, so the check has no live
// state to judge and answers no finding: this empty answer is the guard for a
// daemon whose reactor never started, which the startup check reports.
func bgpRuntimeDiagnostics(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	// refuse-by-default: guards bgpRuntimeDiagnostics -- no reactor has published a snapshot, so no finding exists to answer
	return nil
}
