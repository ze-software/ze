// Design: docs/features/interfaces.md -- Boot-scoped pre-override MAC snapshot and restore
// Related: config_apply.go -- applyConfigPass calls snapshot record and restore hooks
// Related: config_bond_apply.go -- releaseRemovedBondMembers returns released member devices
// Related: device_snapshot.go -- boot-scoped snapshot the original MACs are kept in
// Related: mtu_restore.go -- the same restore for a removed mtu

package iface

import (
	"slices"

	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

// macSnapshotVersion is the stored format of the original-mac snapshot.
const macSnapshotVersion = deviceSnapshotVersion

// macSnapshotStore persists pre-override MAC addresses for devices that report
// no IFLA_PERM_ADDRESS, scoped to a single kernel boot ID.
type macSnapshotStore = deviceSnapshotStore[string]

// macSnapshotTracker tracks the pre-override MAC of each device through one
// applyConfigPass.
type macSnapshotTracker = deviceSnapshotTracker[string]

func newMACSnapshotTracker() *macSnapshotTracker {
	return newDeviceSnapshotTracker[string](zefs.KeyIfaceOriginalMAC.Pattern, "original-mac")
}

// permMACFromInfos returns the permanent hardware address reported for device
// in infos, or "" when absent.
func permMACFromInfos(infos []InterfaceInfo, device string) string {
	for i := range infos {
		if infos[i].Name == device {
			return infos[i].PermanentMAC
		}
	}
	return ""
}

// recordOriginalMACBeforeOverride records a device's pre-override MAC before
// Ze writes an explicit mac address on a device without IFLA_PERM_ADDRESS.
func recordOriginalMACBeforeOverride(tracker *macSnapshotTracker, device, permMAC, oldMAC string) error {
	if permMAC != "" {
		return nil
	}
	if oldMAC == "" {
		return nil
	}
	return tracker.record(map[string]string{device: oldMAC})
}

// restoreRemovedMACAddresses restores permanent or boot-scoped snapshot MACs
// for devices whose mac address leaf or ethernet entry was removed, devices
// released from a bond without an explicit mac address, and devices present in
// the current boot's snapshot store after an offline removal.
func restoreRemovedMACAddresses(
	cfg, previous *ifaceConfig,
	devices, previousDevices map[string]string,
	releasedBondMembers []string,
	infos []InterfaceInfo,
	b Backend,
	journal *sdk.Journal,
	tracker *macSnapshotTracker,
	record func(string, error) ([]error, bool),
) (errs []error, deferred, stopped bool) {
	byName := indexInterfaceInfos(infos)
	bondMembers := bondMemberDevices(cfg, newInterfaceTargets(cfg, devices))

	explicitMACDevices := make(map[string]bool)
	for _, e := range allIfaceEntries(cfg) {
		if e.Disable {
			continue
		}
		if e.MACAddress == "" {
			continue
		}
		device, bound := deviceFor(devices, e.Name)
		if !bound {
			continue
		}
		if bondMembers[device] {
			continue
		}
		explicitMACDevices[device] = true
	}

	candidates := make(map[string]bool)
	addCandidate := func(device string) {
		if _, exists := byName[device]; !exists {
			return
		}
		if explicitMACDevices[device] {
			return
		}
		if bondMembers[device] {
			return
		}
		candidates[device] = true
	}

	if previous != nil {
		for _, e := range allIfaceEntries(previous) {
			if e.Disable {
				continue
			}
			if e.MACAddress == "" {
				continue
			}
			device, bound := deviceFor(previousDevices, e.Name)
			if !bound {
				continue
			}
			addCandidate(device)
		}
	} else if tracker != nil {
		for device := range tracker.devices {
			addCandidate(device)
		}
	}

	for _, device := range releasedBondMembers {
		addCandidate(device)
	}

	if len(candidates) == 0 {
		return nil, false, false
	}

	candidateList := make([]string, 0, len(candidates))
	for device := range candidates {
		candidateList = append(candidateList, device)
	}
	slices.Sort(candidateList)

	for _, device := range candidateList {
		restoreMAC := byName[device].PermanentMAC
		if restoreMAC == "" && tracker != nil {
			restoreMAC = tracker.devices[device]
		}
		if restoreMAC == "" {
			continue
		}
		currentMAC, macErr := b.GetMACAddress(device)
		if macErr != nil {
			logUnreadState(device, macErr)
			currentMAC = byName[device].MAC
		}
		if sameMAC(currentMAC, restoreMAC) {
			tracker.markCleared(device)
			continue
		}
		if err := applyBackendStep(b, journal, func() error {
			return b.SetMACAddress(device, restoreMAC)
		}, func() error {
			if currentMAC == "" {
				return nil
			}
			return b.SetMACAddress(device, currentMAC)
		}); err != nil {
			errs, deferred = record(device+" restore mac", err)
			return errs, deferred, true
		}
		tracker.markCleared(device)
	}
	return nil, false, false
}
