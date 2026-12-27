//go:build !zetest

// Design: docs/architecture/vpp-host-tuning.md -- shipped builds trust no forced DPDK queue limits
// Overview: queue_check.go -- DPDK queue bound verification and startup clamping
// Related: queue_check_force_zetest.go -- zetest-only forced queue maxima seam

package vpp

func forcedDPDKQueueProbe(_ string) (dpdkNICQueueProbe, bool) {
	return dpdkNICQueueProbe{}, false
}
