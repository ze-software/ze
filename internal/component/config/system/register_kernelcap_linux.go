//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: kernelcap_linux.go -- the derived conntrack helper capabilities and probes

package system

import "github.com/ze-software/ze/internal/component/kernelcap"

func init() {
	caps := conntrackHelperKernelCapabilities()
	for i := range caps {
		kernelcap.MustRegister(caps[i])
	}
}
