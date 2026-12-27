//go:build linux

// Design: docs/architecture/vpp-host-tuning.md -- Linux DPDK NIC channel bound probing
// Overview: queue_check.go -- DPDK queue bound verification and startup clamping
// Related: dpdk.go -- PCI sysfs driver helpers (currentDriver, dpdkVFIODriver)

package vpp

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/ze-software/ze/internal/component/host"
)

var detectNICChannelBounds = host.DetectNICChannelBounds

func nativeProbeDPDKQueueBounds(pci string) dpdkNICQueueProbe {
	if forced, ok := forcedDPDKQueueProbe(pci); ok {
		return forced
	}
	if err := validatePCIAddress(pci); err != nil {
		return dpdkNICQueueProbe{
			state:    dpdkUnboundOrMissing,
			probeErr: err,
		}
	}

	root := vppHostRoot()
	pciDir := filepath.Join(sysfsDevDir, pci)
	var driver string
	var err error
	if root == "/" {
		driver, err = currentDriver(pci)
	} else {
		pciDir = filepath.Join(root, "sys", "bus", "pci", "devices", pci)
		driver, err = readPCIDriverAt(pciDir)
	}
	if err != nil {
		return dpdkNICQueueProbe{
			state:    dpdkUnboundOrMissing,
			probeErr: fmt.Errorf("read PCI driver for %s: %w", pci, err),
		}
	}
	if driver == dpdkVFIODriver {
		return dpdkNICQueueProbe{
			state:  dpdkBoundVFIO,
			driver: driver,
		}
	}
	if driver == "" {
		if _, statErr := os.Stat(pciDir); statErr != nil {
			return dpdkNICQueueProbe{
				state:    dpdkUnboundOrMissing,
				probeErr: fmt.Errorf("PCI device %s not found: %w", pci, statErr),
			}
		}
		return dpdkNICQueueProbe{
			state:    dpdkUnboundOrMissing,
			probeErr: fmt.Errorf("PCI device %s has no bound kernel driver", pci),
		}
	}

	netdev, err := readPCINetdev(pciDir)
	if err != nil {
		return dpdkNICQueueProbe{
			state:    dpdkKernelDriver,
			driver:   driver,
			probeErr: fmt.Errorf("find netdev for %s (%s): %w", pci, driver, err),
		}
	}

	bounds, err := detectNICChannelBounds(netdev)
	if err != nil {
		return dpdkNICQueueProbe{
			state:    dpdkKernelDriver,
			driver:   driver,
			netdev:   netdev,
			probeErr: err,
		}
	}
	return dpdkNICQueueProbe{
		state:  dpdkKernelDriver,
		driver: driver,
		netdev: netdev,
		bounds: bounds,
	}
}

func readPCIDriverAt(pciDir string) (string, error) {
	target, err := os.Readlink(filepath.Join(pciDir, "driver"))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return filepath.Base(target), nil
}

func readPCINetdev(pciDir string) (string, error) {
	entries, err := os.ReadDir(filepath.Join(pciDir, "net"))
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Name() != "" {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		return "", fmt.Errorf("no netdev entries under %s", filepath.Join(pciDir, "net"))
	}
	slices.Sort(names)
	return names[0], nil
}
