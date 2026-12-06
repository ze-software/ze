//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: kernelcap_linux.go -- the flowexport-sampling capability and its probe

package sampling

import "github.com/ze-software/ze/internal/component/kernelcap"

func init() {
	kernelcap.MustRegister(samplingKernelCapability())
}
