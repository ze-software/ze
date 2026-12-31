// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- doctor diagnostic codes owned by internal/plugins/traffic/vpp.
// Related: doctor_linux.go -- runtime doctor check reporting surviving Ze-owned traffic orphans.

package trafficvpp

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorTrafficVPPOrphan reports Ze-owned policers or classify tables
	// that remain in VPP after failed cleanup or deleted-interface retention.
	codeDoctorTrafficVPPOrphan = "doctor-traffic-vpp-orphan"

	exampleShowDoctor = "ze show doctor"
)

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  codeDoctorTrafficVPPOrphan,
		Title: "Ze policers or classify tables remained in VPP",
		Description: "One or more Ze-owned VPP policers (`ze/<iface>/<class>`) or classify tables (carrying `steerSessionTag` `0x5a655443`) remained in VPP after orphan cleanup failed or an interface was deleted before its classify slot cleared. " +
			"Untagged foreign policers and classify tables are never reported here. Reapply traffic control configuration or restart Ze per the fix command to sweep the leftover objects; the finding clears once the leftover objects are removed or VPP restarts.",
		Examples: []string{exampleShowDoctor, "ze show diagnostic " + codeDoctorTrafficVPPOrphan},
	}); err != nil {
		panic("BUG: trafficvpp: doctor code registration refused: " + err.Error())
	}
}
