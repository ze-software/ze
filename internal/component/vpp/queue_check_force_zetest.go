//go:build zetest

// Design: docs/architecture/vpp-host-tuning.md -- zetest-only forced DPDK NIC queue limits
// Overview: queue_check.go -- DPDK queue bound verification and startup clamping
// Related: queue_check_force_prod.go -- shipped builds trust no forced queue maxima

package vpp

import (
	"errors"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/env"
)

const (
	dpdkQueuesForceEnv = "ze.test.vpp.dpdk-queues.force"
	forcedDriverName   = "forced"
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         dpdkQueuesForceEnv,
	Type:        envTypeString,
	Description: "Force VPP DPDK NIC queue probe answers: <pci>=<rx>:<tx>|<max>|vfio-pci|unreadable[,...] (zetest builds only)",
	Private:     true,
})

func forcedDPDKQueueProbe(pci string) (dpdkNICQueueProbe, bool) {
	raw := strings.TrimSpace(env.Get(dpdkQueuesForceEnv))
	if raw == "" {
		return dpdkNICQueueProbe{}, false
	}
	wantPCI := strings.ToLower(strings.TrimSpace(pci))
	for item := range strings.SplitSeq(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		key, val, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		if strings.ToLower(strings.TrimSpace(key)) != wantPCI {
			continue
		}
		return parseForcedDPDKQueueSpec(strings.TrimSpace(val)), true
	}
	return dpdkNICQueueProbe{}, false
}

func invalidForcedDPDKQueueSpec(val string) dpdkNICQueueProbe {
	return dpdkNICQueueProbe{
		state:    dpdkKernelDriver,
		driver:   forcedDriverName,
		probeErr: errors.New("invalid forced DPDK queue spec " + strconv.Quote(val)),
	}
}

func parseForcedDPDKQueueSpec(val string) dpdkNICQueueProbe {
	switch val {
	case dpdkVFIODriver:
		return dpdkNICQueueProbe{
			state:  dpdkBoundVFIO,
			driver: dpdkVFIODriver,
		}
	case "unreadable":
		return dpdkNICQueueProbe{
			state:    dpdkKernelDriver,
			driver:   forcedDriverName,
			probeErr: errors.New("forced unreadable NIC channel bounds (" + dpdkQueuesForceEnv + ")"),
		}
	}
	rxText, txText, hasColon := strings.Cut(val, ":")
	if !hasColon {
		maxQueues, err := strconv.Atoi(val)
		if err != nil {
			return invalidForcedDPDKQueueSpec(val)
		}
		if maxQueues < 0 {
			return invalidForcedDPDKQueueSpec(val)
		}
		return dpdkNICQueueProbe{
			state:  dpdkKernelDriver,
			driver: forcedDriverName,
			netdev: "eth0",
			bounds: host.NICChannelBounds{MaxRx: maxQueues, MaxTx: maxQueues},
		}
	}
	maxRx, rxErr := strconv.Atoi(strings.TrimSpace(rxText))
	if rxErr != nil {
		return invalidForcedDPDKQueueSpec(val)
	}
	if maxRx < 0 {
		return invalidForcedDPDKQueueSpec(val)
	}
	maxTx, txErr := strconv.Atoi(strings.TrimSpace(txText))
	if txErr != nil {
		return invalidForcedDPDKQueueSpec(val)
	}
	if maxTx < 0 {
		return invalidForcedDPDKQueueSpec(val)
	}
	return dpdkNICQueueProbe{
		state:  dpdkKernelDriver,
		driver: forcedDriverName,
		netdev: "eth0",
		bounds: host.NICChannelBounds{MaxRx: maxRx, MaxTx: maxTx},
	}
}
