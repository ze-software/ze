// Design: docs/architecture/iface/management.md -- VRF device startup preserved-forwarding query seam
// Related: internal/component/iface/instance_startup_state.go -- producer registering the reader
// Related: internal/component/bgp/plugin/register.go -- consumer querying GR F-bit eligibility

package networkinstance

import "sync/atomic"

// InstanceForwardingPreservedReader reports whether a named network instance's
// Linux VRF device already existed before Ze started and was not deleted or
// recreated during this daemon run (RFC 4724 Forwarding State F-bit).
type InstanceForwardingPreservedReader func(instance string) bool

type forwardingPreservedSlot struct {
	fn InstanceForwardingPreservedReader
}

var forwardingPreservedReader atomic.Pointer[forwardingPreservedSlot]

// RegisterInstanceForwardingPreserved installs the reader that answers whether
// a named network instance's VRF device persisted across restart. Returns a
// restore function for tests.
func RegisterInstanceForwardingPreserved(fn InstanceForwardingPreservedReader) func() {
	var next *forwardingPreservedSlot
	if fn != nil {
		next = &forwardingPreservedSlot{fn: fn}
	}
	prev := forwardingPreservedReader.Swap(next)
	return func() {
		forwardingPreservedReader.Store(prev)
	}
}

// InstanceForwardingPreserved reports whether the named network instance's VRF
// device already existed before Ze started and has not been recreated. Returns
// false fail-closed when no reader is registered or the instance is unknown.
func InstanceForwardingPreserved(instance string) bool {
	slot := forwardingPreservedReader.Load()
	if slot == nil {
		return false
	}
	if slot.fn == nil {
		return false
	}
	return slot.fn(instance)
}
