//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: kernelcap_linux.go -- the flowexport-conntrack capability and its probe

package flowexport

import "github.com/ze-software/ze/internal/component/kernelcap"

func init() {
	kernelcap.MustRegister(conntrackKernelCapability())
}
