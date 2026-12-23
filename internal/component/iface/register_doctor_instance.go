// Design: docs/architecture/doctor-and-health-checks.md -- registers the runtime check of the named network instances
// Related: doctor_instance.go -- checkInstances, the check registered here
// Related: register.go -- the component registration this init() runs beside

package iface

import "github.com/ze-software/ze/internal/core/diagnostic"

func init() {
	// A refusal is a programmer error in the declaration of the check. It stops the
	// process, because `ze show doctor` would run without the check and not say so.
	if err := diagnostic.RegisterDoctorCheck(instanceDoctorCheck); err != nil {
		panic("BUG: iface: doctor check registration refused: " + err.Error())
	}
}
