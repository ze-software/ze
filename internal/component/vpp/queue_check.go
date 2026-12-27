// Design: docs/architecture/vpp-host-tuning.md -- VPP DPDK queue bound verification
// Detail: queue_check_linux.go -- Linux sysfs and ETHTOOL_GCHANNELS probe
// Detail: queue_check_other.go -- non-Linux probe stub (honoring zetest force env)

package vpp

import (
	"errors"
	"os"
	"strconv"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

type dpdkDriverState uint8

const (
	dpdkDriverUnspecified dpdkDriverState = iota
	dpdkUnboundOrMissing
	dpdkKernelDriver
	dpdkBoundVFIO
)

type dpdkNICQueueProbe struct {
	state    dpdkDriverState
	driver   string
	netdev   string
	bounds   host.NICChannelBounds
	probeErr error
}

var probeDPDKQueueBounds = nativeProbeDPDKQueueBounds

func measuringProcessLabel() string {
	if registry.GetPluginServer() != nil {
		return "daemon"
	}
	if getEventBus() != nil {
		return "daemon"
	}
	return "local process"
}

// verifyVPPDPDKQueues checks configured DPDK interface rx-queues and tx-queues
// against kernel-bound NIC channel maxima during InProcessConfigVerifier
// validation (omitted from live OnConfigure/OnConfigVerify per D-1).
func verifyVPPDPDKQueues(s *VPPSettings) error {
	if s == nil {
		return nil
	}
	if !s.Enabled {
		return nil
	}
	if s.External {
		return nil
	}
	if len(s.DPDK.Interfaces) == 0 {
		return nil
	}

	var errs []error
	for _, iface := range s.DPDK.Interfaces {
		rx := 0
		if iface.RxQueues != nil {
			rx = int(*iface.RxQueues)
		}
		tx := 0
		if iface.TxQueues != nil {
			tx = int(*iface.TxQueues)
		}
		if rx == 0 && tx == 0 {
			continue
		}

		probe := probeDPDKQueueBounds(iface.PCIAddress)
		if probe.state == dpdkBoundVFIO {
			continue
		}
		if probe.probeErr != nil {
			continue
		}
		if rx > 0 && probe.bounds.MaxRx > 0 && rx > probe.bounds.MaxRx {
			errs = append(errs, queueLimitExceededError(iface.PCIAddress, "rx-queues", "receive", rx, probe.bounds.MaxRx, probe))
		}
		if tx > 0 && probe.bounds.MaxTx > 0 && tx > probe.bounds.MaxTx {
			errs = append(errs, queueLimitExceededError(iface.PCIAddress, "tx-queues", "transmit", tx, probe.bounds.MaxTx, probe))
		}
	}

	if len(errs) == 0 {
		return nil
	}
	if len(errs) == 1 {
		return errs[0]
	}
	return errors.Join(errs...)
}

func queueProbeDeviceLabel(probe dpdkNICQueueProbe) string {
	if probe.netdev != "" {
		return probe.netdev
	}
	if probe.driver != "" {
		return "driver " + probe.driver
	}
	return "unknown device"
}

func queueLimitExceededError(pci, leaf, direction string, requested, maxQueues int, probe dpdkNICQueueProbe) error {
	deviceLabel := queueProbeDeviceLabel(probe)
	hostName, err := os.Hostname()
	if err != nil || hostName == "" {
		hostName = "unknown host"
	}
	procLabel := measuringProcessLabel()
	reqStr := strconv.Itoa(requested)
	maxStr := strconv.Itoa(maxQueues)
	fix := "set vpp dpdk interface " + pci + " " + leaf + " " + maxStr
	problem := "vpp dpdk interface " + pci + " " + leaf + " " + reqStr +
		" exceeds NIC " + direction + " maximum " + maxStr + " (" + deviceLabel + ")"
	why := "Host " + hostName + " (" + procLabel + ") reports a maximum of " + maxStr + " " + direction +
		" queues for " + pci + " (" + deviceLabel + "); configuring " + reqStr + " exceeds what the NIC supports."
	return diagnostic.HostVerdict(opererr.New(problem, why, fix))
}
