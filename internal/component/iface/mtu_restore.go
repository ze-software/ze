// Design: docs/features/interfaces.md -- Restoring the original MTU
// Related: config_apply.go -- applyConfigPass records before it writes an MTU, and restores
// Related: device_snapshot.go -- boot-scoped snapshot the original MTUs are kept in
// Related: mac_restore.go -- the same restore for a removed mac address

package iface

import (
	"cmp"
	"errors"
	"slices"

	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

// errRestoreMTU says which half of an MTU change failed.
var errRestoreMTU = errors.New("put back the MTU the device had before its mtu was configured")

// originalMTU is the MTU a device held before Ze first changed it. Index is the
// kernel index the device had then: a device deleted and made again under the
// same name has another index and its own default MTU, so the record is not its.
type originalMTU struct {
	MTU   int `json:"mtu"`
	Index int `json:"index"`
}

// mtuSnapshotTracker tracks the original MTU of each device through one
// applyConfigPass.
type mtuSnapshotTracker = deviceSnapshotTracker[originalMTU]

func newMTUSnapshotTracker() *mtuSnapshotTracker {
	return newDeviceSnapshotTracker[originalMTU](zefs.KeyIfaceOriginalMTU.Pattern, "original-mtu")
}

// recordOriginalMTUs records what device and its VLANs hold before Ze writes
// the configured mtu. held is device's link state, nil when it was not read.
//
// Once device has a record, Ze has already set its MTU, and a VLAN Ze created
// holds that same MTU: it has no original, and follows its parent on restore. A
// VLAN that holds another MTU then was made outside Ze and is recorded.
func recordOriginalMTUs(tracker *mtuSnapshotTracker, device string, held *InterfaceInfo, vlans []heldMTU, mtu int) error {
	originals := make(map[string]originalMTU, len(vlans)+1)
	if _, recorded := tracker.devices[device]; recorded {
		if held == nil {
			return nil
		}
		for _, v := range vlans {
			if v.mtu != held.MTU {
				originals[v.name] = originalMTU{MTU: v.mtu, Index: v.index}
			}
		}
		return tracker.record(originals)
	}
	parentChanges := true
	if held != nil {
		parentChanges = held.MTU != mtu
		if parentChanges && held.MTU > 0 {
			originals[device] = originalMTU{MTU: held.MTU, Index: held.Index}
		}
	}
	for _, v := range vlans {
		if v.mtu == mtu && !parentChanges {
			continue
		}
		originals[v.name] = originalMTU{MTU: v.mtu, Index: v.index}
	}
	return tracker.record(originals)
}

// keepOriginalMTU makes the record of device name the new kernel index of a device that an undo made
// again: another index says that somebody else replaced the device, and drops the record.
func keepOriginalMTU(device string, index int) {
	tracker := newMTUSnapshotTracker()
	tracker.load()
	original, recorded := tracker.devices[device]
	if !recorded {
		return
	}
	original.Index = index
	tracker.devices[device] = original
	if err := tracker.persist(); err != nil && !isDeviceStateUnavailable(err) {
		loggerPtr.Load().Warn("iface config: could not store the MTU from before Ze changed it, so a later delete of `mtu` leaves the interface as it is",
			"iface", device, "err", err, "code", codeDoctorIfaceStateUnread, "fix", "ze data check")
	}
}

// mtuRestore is one device to put back to target.
type mtuRestore struct {
	info   InterfaceInfo
	target int
}

// restoreRemovedMTUs puts back the original MTU of every recorded device the
// config no longer gives an mtu, and brings the VLANs Ze created on it to the
// same value. infos MUST be a listing the backend answered: a record whose
// device is not in it is dropped as gone. A bond member is left to its bond,
// and its record is kept until the bond releases it.
//
// The devices are listed again before they are compared: a bond release earlier
// in the same apply makes Linux put back the MTU the port had when it joined.
//
// Parents are written before VLANs, and one undo recorded ahead of every write
// puts them back in the same order: Linux refuses a VLAN above its parent and
// caps it when the parent falls.
func restoreRemovedMTUs(
	cfg *ifaceConfig,
	devices map[string]string,
	bondMembers map[string]bool,
	infos []InterfaceInfo,
	b Backend,
	journal *sdk.Journal,
	tracker *mtuSnapshotTracker,
) error {
	byName := indexInterfaceInfos(infos)
	for device, original := range tracker.devices {
		info, exists := byName[device]
		if !exists {
			tracker.forget(device)
			continue
		}
		if info.Index != original.Index {
			tracker.forget(device)
		}
	}

	configured := configuredDriftMTUs(cfg, devices)
	targets := make(map[string]int, len(tracker.devices))
	for device, original := range tracker.devices {
		if _, keepsMTU := configured[device]; keepsMTU {
			continue
		}
		if bondMembers[device] {
			continue
		}
		targets[device] = original.MTU
	}
	if len(targets) == 0 {
		return nil
	}
	addFollowingVLANs(targets, cfg, devices)

	live, err := b.ListInterfaces()
	if err != nil {
		return errors.Join(errRestoreMTU, err)
	}
	plan := planMTURestore(targets, live)
	before := heldBeforeRestore(plan, live)
	if err := applyBackendStep(b, journal, func() error { return nil }, func() error {
		return restoreMTUs(b, before)
	}); err != nil {
		return err
	}
	for i := range plan {
		r := &plan[i]
		if r.info.MTU != r.target {
			if err := applyBackendStep(b, journal, func() error {
				return b.SetMTU(r.info.Name, r.target)
			}, nil); err != nil {
				return errors.Join(errRestoreMTU, err)
			}
		}
		tracker.markCleared(r.info.Name)
	}
	return nil
}

// heldBeforeRestore lists what the devices of plan hold now, then what every
// VLAN on them holds. A VLAN the new config drops is not in plan, and Linux caps
// it with its parent all the same, so a failed commit has to put it back too.
func heldBeforeRestore(plan []mtuRestore, infos []InterfaceInfo) []heldMTU {
	before := make([]heldMTU, 0, len(plan))
	planned := make(map[string]bool, len(plan))
	parents := make(map[int]bool, len(plan))
	for i := range plan {
		info := &plan[i].info
		before = append(before, heldMTU{name: info.Name, mtu: info.MTU, index: info.Index})
		planned[info.Name] = true
		parents[info.Index] = true
	}
	for i := range infos {
		info := &infos[i]
		if info.Type != linkTypeVLAN {
			continue
		}
		if planned[info.Name] {
			continue
		}
		if !parents[info.ParentIndex] {
			continue
		}
		before = append(before, heldMTU{name: info.Name, mtu: info.MTU, index: info.Index})
	}
	return before
}

// addFollowingVLANs gives each configured VLAN with no original of its own the
// MTU its parent is put back to.
func addFollowingVLANs(targets map[string]int, cfg *ifaceConfig, devices map[string]string) {
	for _, e := range allIfaceEntries(cfg) {
		if e.Disable {
			continue
		}
		device, bound := deviceFor(devices, e.Name)
		if !bound {
			continue
		}
		target, restored := targets[device]
		if !restored {
			continue
		}
		for i := range e.Units {
			u := &e.Units[i]
			if u.Disable {
				continue
			}
			if u.VLANID <= 0 {
				continue
			}
			name := unitOSName(device, u)
			if _, recorded := targets[name]; recorded {
				continue
			}
			targets[name] = target
		}
	}
}

// planMTURestore lists the devices of infos that targets names, every VLAN
// after every other device, and holds a VLAN to the MTU its parent will have. A
// VLAN that does not exist yet is not listed: it is created at its parent's.
func planMTURestore(targets map[string]int, infos []InterfaceInfo) []mtuRestore {
	mtuByIndex := make(map[int]int, len(infos))
	for i := range infos {
		mtuByIndex[infos[i].Index] = infos[i].MTU
		if target, restored := targets[infos[i].Name]; restored {
			mtuByIndex[infos[i].Index] = target
		}
	}
	plan := make([]mtuRestore, 0, len(targets))
	for i := range infos {
		target, restored := targets[infos[i].Name]
		if !restored {
			continue
		}
		if infos[i].Type == linkTypeVLAN {
			if limit := mtuByIndex[infos[i].ParentIndex]; limit > 0 {
				target = min(target, limit)
			}
		}
		plan = append(plan, mtuRestore{info: infos[i], target: target})
	}
	slices.SortFunc(plan, func(x, y mtuRestore) int {
		return cmp.Or(
			cmp.Compare(mtuRestoreRank(x.info.Type), mtuRestoreRank(y.info.Type)),
			cmp.Compare(x.info.Name, y.info.Name),
		)
	})
	return plan
}

// mtuRestoreRank puts a VLAN after the device it sits on.
func mtuRestoreRank(linkType string) int {
	if linkType == linkTypeVLAN {
		return 1
	}
	return 0
}
