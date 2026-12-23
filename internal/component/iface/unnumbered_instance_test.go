// Design: docs/features/interfaces.md -- Bus Topics: the readers of the address events
// Related: unnumbered_donor.go -- subscribeUnnumberedEvents

package iface

import (
	"testing"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
)

// VALIDATES: spec-vrf-3-linux-instances: the unnumbered donor reads both pairs of address
// events, because a donor inside an instance still lends its address there.
// PREVENTS: a borrowed address that stays after a donor in an instance lost its own.
// METHOD: each event on a bus that delivers at once, and the pending signal it leaves.
func TestUnnumberedDonorReadsInstanceAddresses(t *testing.T) {
	bus := newRecordingEventBus()
	pending := make(chan struct{}, 1)
	subscribeUnnumberedEvents(bus, pending)
	for _, event := range []string{
		ifaceevents.EventAddrAdded, ifaceevents.EventAddrRemoved,
		ifaceevents.EventInstanceAddrAdded, ifaceevents.EventInstanceAddrRemoved,
	} {
		if _, err := bus.Emit(ifaceevents.Namespace, event, `{"name":"dummy0","table-id":1001}`); err != nil {
			t.Fatal(err)
		}
		select {
		case <-pending:
		default:
			t.Errorf("%s left no signal, so the borrowed addresses are not looked at again", event)
		}
	}
}
