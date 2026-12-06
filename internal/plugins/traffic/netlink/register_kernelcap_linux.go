//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: kernelcap_linux.go -- the capabilities and their probes
//
// The kernel traffic control backend enrolls its ingress policer, qdisc, and
// classifier capabilities from here, beside the backend registration in
// register.go.

package trafficnetlink

import "github.com/ze-software/ze/internal/component/kernelcap"

func init() {
	caps := trafficKernelCapabilities()
	for i := range caps {
		kernelcap.MustRegister(caps[i])
	}
}
