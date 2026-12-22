// Design: docs/features/interfaces.md -- Boot-scoped snapshot of original device values
// Related: mac_restore.go -- original MAC addresses kept in a snapshot
// Related: mtu_restore.go -- original MTUs kept in a snapshot
// Related: mac_restore_linux.go -- Linux boot ID reader
// Related: mac_restore_other.go -- non-Linux boot ID stub

package iface

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	deviceSnapshotVersion   = 1
	deviceSnapshotIOTimeout = 5 * time.Second
)

// deviceSnapshotStore is the persisted form of one setting's original values,
// by kernel device, scoped to a single kernel boot ID.
type deviceSnapshotStore[V any] struct {
	Version int          `json:"version"`
	BootID  string       `json:"boot-id"`
	Devices map[string]V `json:"devices"`
}

// ifaceStatePlugin holds the active SDK plugin handle when running inside the
// plugin engine so snapshot reads and writes cross the SDK state boundary.
// In-process unit tests leave it nil and fall back to statestore directly.
var ifaceStatePlugin atomic.Pointer[sdk.Plugin]

// setIfaceStatePlugin installs or clears the active SDK plugin handle used for
// persistent original-value snapshot access. Safe for concurrent use.
func setIfaceStatePlugin(p *sdk.Plugin) {
	ifaceStatePlugin.Store(p)
}

// isDeviceStateUnavailable reports whether err means the daemon has no persistent
// runtime store configured, whether returned directly by statestore or over
// the plugin SDK state RPC boundary. Other failures (corrupt, read/persist
// errors) return false so they remain visible.
func isDeviceStateUnavailable(err error) bool {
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
		ctx, cancel := context.WithTimeout(context.Background(), deviceSnapshotIOTimeout)
		defer cancel()
		data, found, err := p.StateGet(ctx, key)
		if isDeviceStateUnavailable(err) {
			return nil, false, statestore.ErrUnavailable
		}
		return data, found, err
	}
	return statestore.Read(key)
}

func stateWriteKey(key string, data []byte) error {
	if p := ifaceStatePlugin.Load(); p != nil {
		ctx, cancel := context.WithTimeout(context.Background(), deviceSnapshotIOTimeout)
		defer cancel()
		err := p.StatePut(ctx, key, data)
		if isDeviceStateUnavailable(err) {
			return nil
		}
		return err
	}
	_, err := statestore.Put(key, data)
	return err
}

func stateRemoveKey(key string) error {
	if p := ifaceStatePlugin.Load(); p != nil {
		ctx, cancel := context.WithTimeout(context.Background(), deviceSnapshotIOTimeout)
		defer cancel()
		err := p.StateRemove(ctx, key)
		if isDeviceStateUnavailable(err) {
			return nil
		}
		return err
	}
	return statestore.Remove(key)
}

// deviceSnapshotTracker coordinates snapshot loading, pre-override recording,
// deferred deletion, rollback, and commit of one setting's original values
// within a single applyConfigPass. key is the ZeFS runtime key that holds them,
// and setting names them in a log line.
// NOT safe for concurrent use; owned by a single applyConfigPass call under applyMu.
type deviceSnapshotTracker[V any] struct {
	key     string
	setting string
	bootID  string
	devices map[string]V
	added   map[string]bool
	cleared map[string]bool
	dirty   bool
	loaded  bool
}

func newDeviceSnapshotTracker[V any](key, setting string) *deviceSnapshotTracker[V] {
	return &deviceSnapshotTracker[V]{
		key:     key,
		setting: setting,
		devices: make(map[string]V),
	}
}

func (t *deviceSnapshotTracker[V]) load() {
	if t == nil {
		return
	}
	log := loggerPtr.Load()
	t.loaded = true
	t.dirty = false
	t.devices = make(map[string]V)

	bootID, err := currentBootID()
	if err != nil {
		log.Warn("iface config: could not read kernel boot ID; original device values are not recorded for this apply",
			"setting", t.setting,
			"err", err, "code", codeDoctorIfaceStateUnread,
			"fix", "Check that /proc/sys/kernel/random/boot_id is readable")
		return
	}
	if bootID == "" {
		log.Warn("iface config: kernel boot ID is empty; original device values are not recorded for this apply",
			"setting", t.setting,
			"code", codeDoctorIfaceStateUnread,
			"fix", "Check that /proc/sys/kernel/random/boot_id is present on this host")
		return
	}
	t.bootID = bootID

	key := t.key
	data, found, err := stateReadKey(key)
	if err != nil {
		if errors.Is(err, statestore.ErrUnavailable) {
			log.Debug("iface config: runtime state store unavailable for the original-value snapshot", "setting", t.setting, "key", key, "err", err)
			return
		}
		log.Warn("iface config: could not read the original-value snapshot; starting with an empty snapshot", "setting", t.setting,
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

	var snap deviceSnapshotStore[V]
	if err := json.Unmarshal(data, &snap); err != nil {
		log.Warn("iface config: original-value snapshot is unreadable; discarding it so startup continues", "setting", t.setting,
			"key", key, "err", err, "code", codeDoctorIfaceStateUnread,
			"fix", "ze data rm "+key)
		t.dirty = true
		return
	}
	if snap.Version != deviceSnapshotVersion {
		log.Warn("iface config: original-value snapshot has an unsupported version; discarding it so startup continues", "setting", t.setting,
			"key", key, "version", snap.Version, "want", deviceSnapshotVersion, "code", codeDoctorIfaceStateUnread,
			"fix", "ze data rm "+key)
		t.dirty = true
		return
	}
	if snap.BootID != bootID {
		log.Info("iface config: discarding the original-value snapshot of a previous kernel boot without changing the devices", "setting", t.setting,
			"key", key, "snapshot-boot-id", snap.BootID, "boot-id", bootID)
		t.dirty = true
		return
	}
	if snap.Devices != nil {
		t.devices = snap.Devices
	}
}

func (t *deviceSnapshotTracker[V]) persist() error {
	key := t.key
	if len(t.devices) == 0 {
		if err := stateRemoveKey(key); err != nil {
			return err
		}
		t.dirty = false
		return nil
	}
	payload := deviceSnapshotStore[V]{
		Version: deviceSnapshotVersion,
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

// record persists the original value of each device in values that has none
// recorded yet, in one write, so they are durable before the backend changes
// the device. A device already recorded keeps its first value: what it holds
// now is what Ze wrote.
func (t *deviceSnapshotTracker[V]) record(values map[string]V) error {
	if t == nil {
		return nil
	}
	if !t.loaded {
		return nil
	}
	if t.bootID == "" {
		return nil
	}
	var fresh []string
	for device, value := range values {
		delete(t.cleared, device)
		if _, exists := t.devices[device]; exists {
			continue
		}
		if t.devices == nil {
			t.devices = make(map[string]V)
		}
		t.devices[device] = value
		fresh = append(fresh, device)
	}
	if len(fresh) == 0 {
		return nil
	}
	if err := t.persist(); err != nil {
		for _, device := range fresh {
			delete(t.devices, device)
		}
		return err
	}
	if t.added == nil {
		t.added = make(map[string]bool)
	}
	for _, device := range fresh {
		t.added[device] = true
	}
	return nil
}

// forget drops the record of a device that no longer exists. The store follows
// when the apply commits.
func (t *deviceSnapshotTracker[V]) forget(device string) {
	delete(t.devices, device)
	t.dirty = true
}

// markCleared defers removing device from the snapshot until commit succeeds,
// so rollback retains the original value when a later apply step fails.
func (t *deviceSnapshotTracker[V]) markCleared(device string) {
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
func (t *deviceSnapshotTracker[V]) rollback() {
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
		loggerPtr.Load().Warn("iface config: could not roll back newly recorded original-value snapshot entries", "setting", t.setting,
			"key", t.key, "err", err, "code", codeDoctorIfaceStateUnread,
			"fix", "ze data check")
	}
}

// commit applies deferred deletions and removes stale snapshot keys once the
// apply pass succeeds.
func (t *deviceSnapshotTracker[V]) commit() error {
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
