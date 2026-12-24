// Design: docs/architecture/doctor-and-health-checks.md -- a runtime check reads live state, never the configuration tree
// Overview: doctor.go -- vppDoctorChecks
// Related: host_side_state.go -- the faults this check reports
// Related: doctor_lcp_netns.go -- the namespace of every pair, reported once for all
// Related: doctor_lcp_config.go -- the same code for a name VPP refuses, from the configuration

package ifacevpp

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// checkVPPLCPPairs warns of each interface that the last apply left without its
// Linux device, or with one Ze cannot use as it should. It reads what the backend
// recorded and asks VPP for nothing.
func checkVPPLCPPairs(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	// refuse-by-default: guards vppDoctorChecks -- with LCP off no interface is meant to have a Linux device
	if _, enabled := enabledLCP(); !enabled {
		return nil
	}
	backend, active := activeVPPBackend()
	// refuse-by-default: guards vppDoctorChecks -- another interface backend runs, which has no pair
	if !active {
		return nil
	}
	faults := backend.hostSides.sortedFaults()
	diags := make([]diagnostic.Diagnostic, 0, len(faults))
	for _, fault := range faults {
		diags = append(diags, lcpPairDiagnostic(fault))
	}
	return diags
}

func lcpPairDiagnostic(fault *hostSideFault) diagnostic.Diagnostic {
	var tb textbuf.Buffer
	tb.Str("interface ").Quoted(fault.configured)
	if fault.kept {
		tb.Str(" has the Linux device ").Quoted(fault.hostName).Str(", which ze cannot use as it should: ")
	} else {
		tb.Str(" gets no Linux device ").Quoted(fault.hostName).Str(", so nothing on this host can bind its addresses. It forwards in VPP. The reason: ")
	}
	tb.Err(fault.cause)
	for i, vlan := range fault.vlans {
		if i == 0 {
			tb.Str(". Its VLANs have none either: ")
		} else {
			tb.Str(", ")
		}
		tb.Quoted(vlan)
	}
	fix := fault.fix
	if fix == "" {
		fix = fixShowLCPPair
	}
	return diagnostic.Diagnostic{
		Code:     codeDoctorVPPLCPPair,
		Fix:      fix,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
	}
}
