// Design: docs/architecture/config/apply-ordering.md -- a restart of Ze in a confirmed-commit window
// Related: adoption.go -- the record that is stored here
// Related: device_snapshot.go -- the state store, and the boot ID that scopes what it holds
// Related: window_end.go -- the end of a window, which deletes the stored record

package iface

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/zefs"
)

const openWindowVersion = 1

// openWindow is the stored form of the record of an open confirmed-commit window. Earlier is the
// fingerprint of the config from before the window, which is the one that a daemon that stopped in
// the window starts with. The end of the window deletes the record (window_end.go). When Ze stops
// before it did, the fingerprint tells that the config of the start is not that one.
type openWindow struct {
	Version int                     `json:"version"`
	BootID  string                  `json:"boot-id"`
	Earlier string                  `json:"earlier"`
	Devices map[string]storedDevice `json:"devices"`
	Added   map[string][]string     `json:"added"`
	Applied map[string]bool         `json:"applied"`
	Named   map[string]bool         `json:"named"`
	Moved   map[string]bool         `json:"moved"`
}

// storedDevice is the stored form of heldInterface. It has the numbers of AdminState and
// BridgeSTP, whose text form is one for the operator.
type storedDevice struct {
	Kind    string               `json:"kind"`
	Owner   string               `json:"owner"`
	Peer    string               `json:"peer"`
	Master  string               `json:"master"`
	VLAN    bool                 `json:"vlan"`
	Parent  string               `json:"parent"`
	MAC     string               `json:"mac"`
	Admin   uint8                `json:"admin"`
	STP     uint8                `json:"stp"`
	Ingress map[uint32]uint32    `json:"ingress"`
	Egress  map[uint32]uint32    `json:"egress"`
	QoSRead bool                 `json:"qos-read"`
	Loose   bool                 `json:"loose"`
	Addrs   []string             `json:"addresses"`
	Learned map[string]bool      `json:"learned"`
	Leases  map[string]heldLease `json:"leases"`
	Routes  []HeldRoute          `json:"routes"`
	// Leased, Settings and Stayed are the fields of heldInterface.
	Leased   map[string]bool   `json:"leased"`
	Settings map[string]string `json:"settings"`
	Stayed   map[string]bool   `json:"stayed"`
}

func storedForm(held *heldInterface) storedDevice {
	return storedDevice{
		Kind: held.kind, Owner: held.owner, Peer: held.peer, Master: held.master, VLAN: held.vlan, Parent: held.parent, MAC: held.mac,
		Admin: uint8(held.admin), STP: uint8(held.stp), Ingress: held.qos.ingress, Egress: held.qos.egress,
		QoSRead: held.qosRead, Loose: held.loose, Addrs: held.addrs, Learned: held.learned, Leases: held.leases,
		Routes: held.routes, Leased: held.leased, Settings: held.settings, Stayed: held.stayed,
	}
}

func (d *storedDevice) held() heldInterface {
	return heldInterface{
		kind: d.Kind, owner: d.Owner, peer: d.Peer, master: d.Master, vlan: d.VLAN, parent: d.Parent, mac: d.MAC,
		admin: AdminState(d.Admin), stp: BridgeSTP(d.STP), qos: unitQoS{ingress: d.Ingress, egress: d.Egress},
		qosRead: d.QoSRead, loose: d.Loose, addrs: d.Addrs, learned: d.Learned, leases: d.Leases, routes: d.Routes,
		leased: d.Leased, settings: d.Settings, stayed: d.Stayed,
	}
}

// fingerprint answers a hash of what the operator configured, or "" for nil. It leaves out the
// names of the policy routes: a reload that does not change that section does not deliver it.
func (cfg *ifaceConfig) fingerprint() (string, error) {
	if cfg == nil {
		return "", nil
	}
	bare := *cfg
	bare.PolicyNames, bare.Instances = nil, nil
	data, err := json.Marshal(struct {
		Config    *ifaceConfig
		Instances []networkinstance.Instance
	}{&bare, cfg.Instances.Named()})
	if err != nil {
		return "", fmt.Errorf("read the interface config from before the window: %w", err)
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", fmt.Errorf("read the interface config from before the window: %w", err)
	}
	parsed, err = unordered(parsed)
	if err != nil {
		return "", fmt.Errorf("read the interface config from before the window: %w", err)
	}
	if data, err = json.Marshal(parsed); err != nil {
		return "", fmt.Errorf("read the interface config from before the window: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// unordered answers value with each list of objects as a count of its elements. The parse walks
// Go maps, so the interfaces and the units of one config come in another order each time.
func unordered(value any) (any, error) {
	switch v := value.(type) {
	case map[string]any:
		for name := range v {
			inner, err := unordered(v[name])
			if err != nil {
				return nil, err
			}
			v[name] = inner
		}
	case []any:
		elements := map[string]int{}
		for i := range v {
			// refuse-by-default: guards json.Marshal -- a list of the operator is written as it is, because its order can matter
			if _, isObject := v[i].(map[string]any); !isObject {
				return v, nil
			}
			inner, err := unordered(v[i])
			if err != nil {
				return nil, err
			}
			data, err := json.Marshal(inner)
			if err != nil {
				return nil, err
			}
			elements[string(data)]++
		}
		return elements, nil
	}
	return value, nil
}

// inWindow reports whether the window of r is open. The trial of a commit outside one is 0.
func (r *adoptionRecord) inWindow() bool { return r != nil && r.trial > endedTrial.Load() }

// startsFrom says which config the window of r came from, unless an earlier commit of the window
// said it. Without a fingerprint nothing is stored.
func (r *adoptionRecord) startsFrom(running *ifaceConfig) {
	if r.earlier != "" {
		return
	}
	earlier, err := running.fingerprint()
	if err != nil {
		loggerPtr.Load().Warn("iface config: could not identify the config from before the commit, so a restart of Ze before `commit accept` does not give back what the commit took over",
			"err", err, "code", codeDoctorIfaceStateUnread, "fix", "commit accept")
		return
	}
	r.earlier = earlier
}

// windowStored is true while the state store has a record that this process wrote, or found at
// its start. A commit outside a window then deletes it, and every other one leaves the disk alone.
var windowStored atomic.Bool

// windowStore is held by each write and delete of the stored record, so that the end of a window
// does not delete that of the next one.
var windowStore sync.Mutex

// storedTrial is the number of the window whose record this process stored, or the highest number
// there is for one that no end of a window deletes (keepWindow). windowStore guards it.
var storedTrial uint64

// store writes the record of an open window, and deletes the one of a window that is over. A
// failure does not fail the commit: only a daemon that stops in the window needs the stored
// record.
func (r *adoptionRecord) store() {
	windowStore.Lock()
	defer windowStore.Unlock()
	if !r.inWindow() && !windowStored.Load() {
		return
	}
	if err := r.write(); err != nil && !isDeviceStateUnavailable(err) {
		loggerPtr.Load().Warn("iface config: could not store what the commit took over, so a restart of Ze before `commit accept` does not give it back",
			"err", err, "code", codeDoctorIfaceStateUnread, "fix", "ze data check")
	}
}

// write is store without the lock, which the caller MUST hold.
func (r *adoptionRecord) write() error {
	key := zefs.KeyIfaceOpenWindow.Pattern
	if !r.inWindow() {
		return removeWindow()
	}
	if r.since == nil {
		return removeWindow()
	}
	if r.earlier == "" {
		return removeWindow()
	}
	bootID, err := currentBootID()
	if err != nil {
		return fmt.Errorf("read the kernel boot ID: %w", err)
	}
	if bootID == "" {
		return nil // Nothing would tell a restart of the kernel from one of Ze.
	}
	window := openWindow{
		Version: openWindowVersion, BootID: bootID, Earlier: r.earlier, Devices: map[string]storedDevice{},
		Added: r.since.added, Applied: r.since.applied, Named: r.since.named, Moved: r.since.moved,
	}
	for name := range r.since.held {
		device := r.since.held[name]
		window.Devices[name] = storedForm(&device)
	}
	data, err := json.Marshal(window)
	if err != nil {
		return err
	}
	if err := stateWriteKey(key, data); err != nil {
		return err
	}
	windowStored.Store(true)
	storedTrial = r.trial
	return nil
}

// removeWindow deletes the stored record. The caller MUST hold windowStore.
func removeWindow() error {
	if err := stateRemoveKey(zefs.KeyIfaceOpenWindow.Pattern); err != nil {
		return err
	}
	windowStored.Store(false)
	return nil
}

// storedAdoption answers what a start with cfg releases, or nil: no window was open when Ze
// stopped, it was accepted, or the kernel started again since. found says that there is a stored
// record to delete.
func storedAdoption(cfg *ifaceConfig) (released *adoption, found bool, err error) {
	data, found, err := stateReadKey(zefs.KeyIfaceOpenWindow.Pattern)
	if err != nil {
		return nil, false, err
	}
	if !found {
		return nil, false, nil
	}
	windowStore.Lock()
	windowStored.Store(true)
	storedTrial = 0 // It is of a daemon that stopped, or of a commit that was cut off.
	windowStore.Unlock()
	var window openWindow
	if err := json.Unmarshal(data, &window); err != nil {
		return nil, true, fmt.Errorf("read the stored record: %w", err)
	}
	if window.Version != openWindowVersion {
		return nil, true, fmt.Errorf("the stored record has version %d, and this Ze reads %d", window.Version, openWindowVersion)
	}
	bootID, err := currentBootID()
	if err != nil {
		return nil, true, fmt.Errorf("read the kernel boot ID: %w", err)
	}
	if bootID == "" {
		return nil, true, nil
	}
	if window.BootID != bootID {
		return nil, true, nil
	}
	starts, err := cfg.fingerprint()
	if err != nil {
		return nil, true, err
	}
	if starts != window.Earlier {
		return nil, true, nil
	}
	released = &adoption{held: heldInterfaces{}, added: window.Added, applied: window.Applied, named: window.Named, moved: window.Moved}
	for name := range window.Devices {
		device := window.Devices[name]
		released.held[name] = device.held()
	}
	return released, true, nil
}

// sparedBy answers the config whose spares methods the placement of cfg asks: previous, or at a
// start in a window what the stored record holds.
func (cfg *ifaceConfig) sparedBy(previous *ifaceConfig) *ifaceConfig {
	if cfg.returning == nil {
		return previous
	}
	return &ifaceConfig{held: cfg.returning.held, undone: true}
}

// applyAtStart applies the config that Ze starts with. When Ze stopped in a confirmed-commit
// window, that is the config from before it, and what its commits took over is given back.
//
// The plugin can also start again inside one run of Ze. A record in memory says that it did: the
// window is still open then, or its end has told what to delete, and nothing is given back.
func applyAtStart(cfg, running *ifaceConfig, b Backend) []error {
	if adoptions.Load() != nil {
		dropEndedWindow()
		return applyOrRepublish(cfg, nil, running, b)
	}
	log := loggerPtr.Load()
	const lost = "iface config: Ze stopped before `commit accept`, and an interface did not get all it had before the commit"
	released, found, err := storedAdoption(cfg)
	if released != nil {
		now, unread := released.heldNow(released.routed(true), b)
		if unread == nil { // Otherwise everything counts as lost by the commits.
			released = released.withoutRemoved(now)
		}
	}
	if err != nil && !isDeviceStateUnavailable(err) {
		log.Warn(lost, "err", err, "code", codeDoctorIfaceStateUnread, "fix", "ze show interface")
	}
	cfg.returning = released
	defer func() { cfg.returning = nil }()
	early := released.returnEarly(b)
	if errs := applyOrRepublish(cfg, nil, running, b); len(errs) > 0 {
		logNotGivenBack(lost, early)
		return errs // The stored record stays for the next start.
	}
	if released != nil {
		warnNotGivenBack(lost, released.release(cfg, b))
	}
	// refuse-by-default: guards dropEndedWindow -- no window was stored, so none has ended
	if !found {
		return nil
	}
	dropEndedWindow()
	return nil
}
