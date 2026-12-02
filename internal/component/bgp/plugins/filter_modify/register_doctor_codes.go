// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/filter_modify.

package filter_modify

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorBGPModifyMEDIgnored fires when a modify filter containing
	// `del { med; }` is referenced from an export chain where RFC 4271
	// Section 5.1.4 governs MED handling.
	codeDoctorBGPModifyMEDIgnored = "doctor-bgp-modify-med-ignored"

	exampleDoctorJSON     = "ze doctor --json"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPModifyMEDIgnored,
		Title: "Modify filter MED deletion is ignored on BGP export",
		Description: "A `modify` filter with `del { med; }` is referenced from a BGP export chain. Per RFC 4271 Section " +
			"5.1.4, MED deletion is not applied on export, so the rule has no effect there. Remedy: remove `del { med; }` from " +
			"the export filter or move it to an import chain.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPModifyMEDIgnored},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bgp-filter-modify: doctor code registration refused: " + err.Error())
		}
	}
}
