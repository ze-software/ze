// Design: docs/features/interfaces.md -- Boot-scoped pre-override MAC snapshot and restore
// Related: config_apply.go -- applyConfigPass calls snapshot record and restore hooks
// Related: config_bond_apply.go -- releaseRemovedBondMembers returns released member devices
// Related: mac_restore_linux.go -- Linux boot ID reader
// Related: mac_restore_other.go -- non-Linux boot ID stub

package iface

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	macSnapshotVersion   = 1
	macSnapshotIOTimeout = 5 * time.Second
)

// macSnapshotStore persists pre-override MAC addresses for devices that report
// no IFLA_PERM_ADDRESS, scoped to a single kernel boot ID.
type macSnapshotStore struct {
	Version int               `json:"version"`
	BootID  string            `json:"boot-id"`
	Devices map[string]string `json:"devices"`
}

// ifaceStatePlugin holds the active SDK plugin handle when running inside the
// plugin engine so snapshot reads and writes cross the SDK state boundary.
// In-process unit tests leave it nil and fall back to statestore directly.
var ifaceStatePlugin atomic.Pointer[sdk.Plugin]

// setIfaceStatePlugin installs or clears the active SDK plugin handle used for
// persistent original-MAC snapshot access. Safe for concurrent use.
func setIfaceStatePlugin(p *sdk.Plugin) {
	ifaceStatePlugin.Store(p)
}

// isMACStateUnavailable reports whether err means the daemon has no persistent
// runtime store configured, whether returned directly by statestore or over
// the plugin SDK state RPC boundary. Other failures (corrupt, read/persist
// errors) return false so they remain visible.
func isMACStateUnavailable(err error) bool {
	if errors.Is(err, statestore.ErrUnavailable) {
		return true
	}
	if stateErr, ok := errors.AsType[*rpc.StateError](err); ok {
		return stateErr.Status == rpc.StateUnavailable
	}
	return false
}

func stateReadKey(key string) ([]byte, bool, error) {
	if p := ifaceStatePlugin.Load(); p != nil {
		ctx, cancel := context.WithTimeout(context.Background(), macSnapshotIOTimeout)
		defer cancel()
		data, found, err := p.StateGet(ctx, key)
		if isMACStateUnavailable(err) {
			return nil, false, statestore.ErrUnavailable
		}
		return data, found, err
	}
	return statestore.Read(key)
}

func stateWriteKey(key string, data []byte) error {
	if p := ifaceStatePlugin.Load(); p != nil {
		ctx, cancel := context.WithTimeout(context.Background(), macSnapshotIOTimeout)
		defer cancel()
		err := p.StatePut(ctx, key, data)
		if isMACStateUnavailable(err) {
			return nil
		}
		return err
	}
	_, err := statestore.Put(key, data)
	return err
}

func stateRemoveKey(key string) error {
	if p := ifaceStatePlugin.Load(); p != nil {
		ctx, cancel := context.WithTimeout(context.Background(), macSnapshotIOTimeout)
		defer cancel()
		err := p.StateRemove(ctx, key)
		if isMACStateUnavailable(err) {
			return nil
		}
		return err
	}
	return statestore.Remove(key)
}

// macSnapshotTracker coordinates snapshot loading, pre-override recording,
// deferred deletion, rollback, and commit within a single applyConfigPass.
// NOT safe for concurrent use; owned by a single applyConfigPass call under applyMu.
type macSnapshotTracker struct {
	bootID  string
	devices map[string]string
	added   map[string]bool
	cleared map[string]bool
	dirty   bool
	loaded  bool
}

func newMACSnapshotTracker() *macSnapshotTracker {
	return &macSnapshotTracker{
		devices: make(map[string]string),
	}
}

func (t *macSnapshotTracker) load() {
	if t == nil {
		return
	}
	log := loggerPtr.Load()
	t.loaded = true
	t.dirty = false
	t.devices = make(map[string]string)

	bootID, err := currentBootID()
	if err != nil {
		log.Warn("iface config: could not read kernel boot ID; pre-override MAC snapshots are disabled for this apply",
			"err", err, "code", codeDoctorIfaceStateUnread,
			"fix", "Check that /proc/sys/kernel/random/boot_id is readable")
		return
	}
	if bootID == "" {
		log.Warn("iface config: kernel boot ID is empty; pre-override MAC snapshots are disabled for this apply",
			"code", codeDoctorIfaceStateUnread,
			"fix", "Check that /proc/sys/kernel/random/boot_id is present on this host")
		return
	}
	t.bootID = bootID

	key := zefs.KeyIfaceOriginalMAC.Pattern
	data, found, err := stateReadKey(key)
	if err != nil {
		if errors.Is(err, statestore.ErrUnavailable) {
			log.Debug("iface config: runtime state store unavailable for original-mac snapshot", "key", key, "err", err)
			return
		}
		log.Warn("iface config: could not read original-mac snapshot; starting with an empty snapshot",
			"key", key, "err", err, "code", codeDoctorIfaceStateUnread,
			"fix", "ze data check")
		return
	}
	if !found {
		return
	}
	if len(data) == 0 {
		t.dirty = true
		return
	}

	var snap macSnapshotStore
	if err := json.Unmarshal(data, &snap); err != nil {
		log.Warn("iface config: original-mac snapshot is unreadable; discarding it so startup continues",
			"key", key, "err", err, "code", codeDoctorIfaceStateUnread,
			"fix", "ze data rm "+key)
		t.dirty = true
		return
	}
	if snap.Version != macSnapshotVersion {
		log.Warn("iface config: original-mac snapshot has an unsupported version; discarding it so startup continues",
			"key", key, "version", snap.Version, "want", macSnapshotVersion, "code", codeDoctorIfaceStateUnread,
			"fix", "ze data rm "+key)
		t.dirty = true
		return
	}
	if snap.BootID != bootID {
		log.Info("iface config: discarding original-mac snapshot from a previous kernel boot without changing device MACs",
			"key", key, "snapshot-boot-id", snap.BootID, "boot-id", bootID)
		t.dirty = true
		return
	}
	if snap.Devices != nil {
		t.devices = snap.Devices
	}
}

func (t *macSnapshotTracker) persist() error {
	key := zefs.KeyIfaceOriginalMAC.Pattern
	if len(t.devices) == 0 {
		if err := stateRemoveKey(key); err != nil {
			return err
		}
		t.dirty = false
		return nil
	}
	payload := macSnapshotStore{
		Version: macSnapshotVersion,
		BootID:  t.bootID,
		Devices: t.devices,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := stateWriteKey(key, data); err != nil {
		return err
	}
	t.dirty = false
	return nil
}

// record persists device's pre-override MAC immediately so it is durable before
// the backend writes an override or enslaves a virtual bond port.
func (t *macSnapshotTracker) record(device, permMAC, oldMAC string) error {
	if t == nil {
		return nil
	}
	if !t.loaded {
		return nil
	}
	if permMAC != "" {
		return nil
	}
	if oldMAC == "" {
		return nil
	}
	if t.bootID == "" {
		return nil
	}
	if _, exists := t.devices[device]; exists {
		delete(t.cleared, device)
		return nil
	}
	if t.devices == nil {
		t.devices = make(map[string]string)
	}
	t.devices[device] = oldMAC
	if err := t.persist(); err != nil {
		delete(t.devices, device)
		return err
	}
	if t.added == nil {
		t.added = make(map[string]bool)
	}
	t.added[device] = true
	delete(t.cleared, device)
	return nil
}

// markCleared defers removing device from the snapshot until commit succeeds,
// so rollback retains the pre-override MAC when a later apply step fails.
func (t *macSnapshotTracker) markCleared(device string) {
	if t == nil {
		return
	}
	if device == "" {
		return
	}
	if t.cleared == nil {
		t.cleared = make(map[string]bool)
	}
	t.cleared[device] = true
}

// rollback removes only entries added during this apply and leaves pre-existing
// entries (including any marked cleared) intact in the persisted store.
func (t *macSnapshotTracker) rollback() {
	if t == nil {
		return
	}
	if len(t.added) == 0 {
		return
	}
	for dev := range t.added {
		delete(t.devices, dev)
	}
	clear(t.added)
	if err := t.persist(); err != nil {
		loggerPtr.Load().Warn("iface config: could not roll back newly recorded original-mac snapshot entries",
			"key", zefs.KeyIfaceOriginalMAC.Pattern, "err", err, "code", codeDoctorIfaceStateUnread,
			"fix", "ze data check")
	}
}

// commit applies deferred deletions and removes stale snapshot keys once the
// apply pass succeeds.
func (t *macSnapshotTracker) commit() error {
	if t == nil {
		return nil
	}
	if !t.loaded {
		return nil
	}
	for dev := range t.cleared {
		if _, exists := t.devices[dev]; exists {
			delete(t.devices, dev)
			t.dirty = true
		}
	}
	clear(t.cleared)
	clear(t.added)
	if !t.dirty {
		return nil
	}
	return t.persist()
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
	return tracker.record(device, permMAC, oldMAC)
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
		if err := applyBackendStep(journal, func() error {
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
