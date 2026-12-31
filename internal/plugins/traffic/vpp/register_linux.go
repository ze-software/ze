// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- Linux-only runtime doctor check registration

//go:build linux

package trafficvpp

import "github.com/ze-software/ze/internal/core/diagnostic"

func init() {
	if err := diagnostic.RegisterDoctorCheck(trafficVPPOrphanDoctorCheck()); err != nil {
		panic("BUG: trafficvpp: doctor check registration refused: " + err.Error())
	}
}
