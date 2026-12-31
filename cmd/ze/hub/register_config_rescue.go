// Design: docs/architecture/hub-architecture.md -- starting from an earlier accepted configuration.
// Related: rescue_report.go -- checkConfigRescue and the shared report builder.
//
// Registration of the runtime doctor check and of the health row that report
// when this daemon runs an earlier configuration than the one it was started
// with (earlier_config_health.go).

package hub

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/health"
)

// configRescueOrder places this finding ahead of servicesNotStartedOrder so an
// operator running an earlier configuration reads that fact first.
const configRescueOrder = 2800

func init() {
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         "hub-config-rescue",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        configRescueOrder,
		Component:    "hub",
		Dependencies: []string{depServiceConfiguration},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorConfigRescue, codeDoctorConfigDowngraded},
		Check:        checkConfigRescue,
	}); err != nil {
		panic("BUG: hub: config-rescue doctor registration refused: " + err.Error())
	}
	health.RegisterWhen("configuration", runsEarlierConfig, checkEarlierConfigHealth)
}
