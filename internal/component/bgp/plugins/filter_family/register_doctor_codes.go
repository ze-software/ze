// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/filter_family.

package filter_family

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorBGPFilterFamilyNoInstance fires when bgp-filter-family is asked
	// to evaluate a filter name for which it holds no configured instance.
	codeDoctorBGPFilterFamilyNoInstance = "doctor-bgp-filter-family-no-instance"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPFilterFamilyNoInstance,
		Title: "BGP family filter references an unknown filter instance",
		Description: "A peer's policy chain references a `family` filter name that `bgp-filter-family` has no loaded " +
			"instance for, so every route evaluated by that filter is rejected fail-closed. Remedy: define the referenced " +
			"family filter or remove the stale reference from the peer's filter chain.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorBGPFilterFamilyNoInstance},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorBGPFilterFamilyNoInstance},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bgp-filter-family: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: bgp-filter-family: doctor event code registration refused: " + err.Error())
		}
	}
}
