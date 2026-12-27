//go:build linux

// Design: docs/research/vpp-deployment-reference.md -- ze doctor check for VPP DPDK queue bounds

package vpp

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
)

func vppDPDKQueuesDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         "vpp-dpdk-queues",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        2221,
		Component:    componentVPP,
		Dependencies: []string{dependencyKernel, dependencySysfs},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{doctorVPPDPDKQueuesUnreadableCode},
		Check:        checkVPPDPDKQueues,
	}
}

func checkVPPDPDKQueues(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	return nil
}
