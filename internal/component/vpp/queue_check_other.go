//go:build !linux

// Design: docs/architecture/vpp-host-tuning.md -- non-Linux DPDK queue probe stub
// Overview: queue_check.go -- DPDK queue bound verification and startup clamping

package vpp

import "github.com/ze-software/ze/internal/component/host"

func nativeProbeDPDKQueueBounds(pci string) dpdkNICQueueProbe {
	if forced, ok := forcedDPDKQueueProbe(pci); ok {
		return forced
	}
	return dpdkNICQueueProbe{
		state:    dpdkUnboundOrMissing,
		probeErr: host.ErrUnsupported,
	}
}
