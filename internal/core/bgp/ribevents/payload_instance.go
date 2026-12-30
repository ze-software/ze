// Design: docs/architecture/plugin/rib-storage-design.md -- network-instance scoping on ribevents
// Related: ribevents.go -- BestChangeBatch, SelectionDeferredEvent, SelectionCompleteEvent
// Related: flowspec.go -- FlowSpecChange

package ribevents

import "github.com/ze-software/ze/internal/core/events"

var (
	_ events.InstancePayload = (*BestChangeBatch)(nil)
	_ events.InstancePayload = (*FlowSpecChange)(nil)
	_ events.InstancePayload = (*SelectionDeferredEvent)(nil)
	_ events.InstancePayload = (*SelectionCompleteEvent)(nil)
	_ events.InstancePayload = (*FamilySelectionCompleteEvent)(nil)
)

// EventNetworkInstance names the instance whose best paths changed.
func (b *BestChangeBatch) EventNetworkInstance() (instance string, confined bool) {
	if b == nil {
		return "", true
	}
	return b.NetworkInstance, true
}

// EventNetworkInstance names the instance of the rule.
func (c *FlowSpecChange) EventNetworkInstance() (instance string, confined bool) {
	if c == nil {
		return "", true
	}
	return c.NetworkInstance, true
}

// EventNetworkInstance names the instance that defers its route selection.
func (e *SelectionDeferredEvent) EventNetworkInstance() (instance string, confined bool) {
	if e == nil {
		return "", true
	}
	return e.NetworkInstance, true
}

// EventNetworkInstance names the instance whose family finished its route
// selection.
func (e *FamilySelectionCompleteEvent) EventNetworkInstance() (instance string, confined bool) {
	if e == nil {
		return "", true
	}
	return e.NetworkInstance, true
}

// EventNetworkInstance names the instance that finished its route selection.
func (e *SelectionCompleteEvent) EventNetworkInstance() (instance string, confined bool) {
	if e == nil {
		return "", true
	}
	return e.NetworkInstance, true
}
