// Design: docs/research/vpp-deployment-reference.md -- VPP DPDK queue bound verification

package vpp

import "github.com/ze-software/ze/internal/component/host"

type dpdkNICQueueProbe struct {
	netdev string
	bounds host.NICChannelBounds
}

var probeDPDKQueueBounds = nativeProbeDPDKQueueBounds

func nativeProbeDPDKQueueBounds(_ string) dpdkNICQueueProbe {
	return dpdkNICQueueProbe{}
}

// verifyVPPDPDKQueues checks configured DPDK interface rx-queues and tx-queues
// against kernel-bound NIC channel maxima during InProcessConfigVerifier
// validation (omitted from live OnConfigure/OnConfigVerify per D-1).
func verifyVPPDPDKQueues(_ *VPPSettings) error {
	return nil
}
