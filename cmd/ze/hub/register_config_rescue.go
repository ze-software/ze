// Design: docs/architecture/hub-architecture.md -- starting from an earlier accepted configuration.
// Related: rescue_report.go -- checkConfigRescue and the shared report builder.
//
// Registration of the runtime doctor check that reports when this daemon runs
// an earlier configuration after refusing its startup configuration text.

package hub

import "github.com/ze-software/ze/internal/core/diagnostic"

// configRescueOrder places this finding ahead of servicesNotStartedOrder so an
// operator running an earlier configuration reads that fact first.
const configRescueOrder = 2800

func init() {
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         "hub-config-rescue",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        configRescueOrder,
		Component:    "hub",
		Dependencies: []string{"service-configuration"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorConfigRescue},
		Check:        checkConfigRescue,
	}); err != nil {
		panic("BUG: hub: config-rescue doctor registration refused: " + err.Error())
	}
}
