//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: kernelcap_linux.go -- the capabilities and their probes
//
// The kernel firewall backend enrolls its nftables and flowtable kernel
// capabilities from here, beside the backend registration in register.go.

package firewallnft

import "github.com/ze-software/ze/internal/component/kernelcap"

func init() {
	caps := firewallKernelCapabilities()
	for i := range caps {
		kernelcap.MustRegister(caps[i])
	}
}
