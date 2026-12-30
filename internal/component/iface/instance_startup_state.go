// Design: docs/architecture/iface/management.md -- VRF device startup found-vs-created tracking for RFC 4724 F-bit
// Related: instance_place.go -- placeInterfaces, which records startup observations

package iface

import (
	"sync"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// InstanceDeviceStartupState reports whether a named network instance's Linux
// VRF device already existed in the kernel with its configured routing table
// when Ze started, or had to be created (or recreated for a table change).
// RFC 4724 Section 4.1 Forwarding State (F-bit) requires that forwarding state
// persisted across the restart: only InstanceDeviceStartupFound satisfies that
// requirement.
type InstanceDeviceStartupState uint8

const (
	// InstanceDeviceStartupUnknown means no startup placement has observed this
	// instance yet (or the instance name is empty/default). Callers MUST fail
	// closed and treat Unknown as forwarding state not preserved.
	InstanceDeviceStartupUnknown InstanceDeviceStartupState = iota
	// InstanceDeviceStartupFound means the VRF device already existed in the
	// kernel with the configured table when Ze first placed it at startup.
	InstanceDeviceStartupFound
	// InstanceDeviceStartupCreated means Ze created the VRF device (or deleted
	// and recreated it because its table differed) at startup or on reload, or that
	// the undo of a failed placement made it again.
	InstanceDeviceStartupCreated
)

// String returns a human-readable name for diagnostics and tests.
func (s InstanceDeviceStartupState) String() string {
	switch s {
	case InstanceDeviceStartupUnknown:
		return "unknown"
	case InstanceDeviceStartupFound:
		return "found"
	case InstanceDeviceStartupCreated:
		return "created"
	default:
		panic("BUG: iface: unknown InstanceDeviceStartupState")
	}
}

// instanceStartupTracker holds the startup found-vs-created state per named
// network instance. Safe for concurrent use.
type instanceStartupTracker struct {
	mu     sync.RWMutex
	states map[string]InstanceDeviceStartupState
}

var instanceStartupDevices instanceStartupTracker

// recordStartup records the first-observed startup outcome for each instance in
// wanted. Because applyConfigPass calls placeInterfaces more than once during
// startup (before and after creating devices), an instance already recorded
// during this startup keeps its initial observation so a freshly created VRF
// device is never overwritten as Found on the second pass.
func (t *instanceStartupTracker) recordStartup(wanted []networkinstance.Instance, fresh map[string]bool) {
	if len(wanted) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.states == nil {
		t.states = make(map[string]InstanceDeviceStartupState, len(wanted))
	}
	for i := range wanted {
		name := wanted[i].Name
		if _, recorded := t.states[name]; recorded {
			continue
		}
		if fresh[name] {
			t.states[name] = InstanceDeviceStartupCreated
		} else {
			t.states[name] = InstanceDeviceStartupFound
		}
	}
}

// recordReload updates tracked state when a live reload deletes or recreates a
// VRF device so stale Found records are not retained for recreated instances.
func (t *instanceStartupTracker) recordReload(wanted []networkinstance.Instance, fresh map[string]bool, gone []InstanceDevice) {
	if len(fresh) == 0 && len(gone) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(gone) > 0 && t.states != nil {
		for i := range gone {
			delete(t.states, gone[i].Name)
		}
	}
	if len(fresh) == 0 {
		return
	}
	if t.states == nil {
		t.states = make(map[string]InstanceDeviceStartupState, len(fresh))
	}
	for i := range wanted {
		name := wanted[i].Name
		if fresh[name] {
			t.states[name] = InstanceDeviceStartupCreated
		}
	}
}

// recordMadeAgain records that this run deleted the VRF device of an instance, for an
// undo that gives the device back. The kernel dropped the routes of the old device, so
// the instance is Created whether or not the new device could be made.
func (t *instanceStartupTracker) recordMadeAgain(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.states == nil {
		t.states = make(map[string]InstanceDeviceStartupState, 1)
	}
	t.states[name] = InstanceDeviceStartupCreated
}

func (t *instanceStartupTracker) state(name string) InstanceDeviceStartupState {
	if name == "" {
		return InstanceDeviceStartupUnknown
	}
	if name == networkinstance.DefaultName {
		return InstanceDeviceStartupUnknown
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	// refuse-by-default: guards InstanceForwardingPreserved -- an unrecorded instance answers Unknown, never Found
	return t.states[name]
}

func (t *instanceStartupTracker) reset() {
	t.mu.Lock()
	t.states = nil
	t.mu.Unlock()
}

// InstanceDeviceStartup reports whether the VRF device for the named network
// instance already existed with its configured routing table at startup
// (InstanceDeviceStartupFound) or was created/recreated
// (InstanceDeviceStartupCreated). Unknown or default instances return
// InstanceDeviceStartupUnknown. Safe for concurrent use.
func InstanceDeviceStartup(name string) InstanceDeviceStartupState {
	return instanceStartupDevices.state(name)
}

// InstanceForwardingPreserved reports whether the named network instance's VRF
// device and routing table already existed when Ze started, satisfying the
// kernel-persistence half of RFC 4724 Section 4.1 Forwarding State (F-bit).
// Returns false for unknown, default, or newly created VRF devices. Safe for
// concurrent use.
func InstanceForwardingPreserved(name string) bool {
	return InstanceDeviceStartup(name) == InstanceDeviceStartupFound
}
