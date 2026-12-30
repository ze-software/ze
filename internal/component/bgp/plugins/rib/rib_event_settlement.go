// Design: docs/architecture/plugin/rib-storage-design.md -- deferred event settlement.
package rib

import "context"

// settleEvents joins effects deferred by already-applied events. The SDK runs
// this callback independently of event application and current-selection RPCs,
// so selected output and its nested receipts can finish while it waits. No
// peer, election, publication or storage lock is held across either barrier.
// A destination whose Session the engine ended owes the events nothing more. A
// refresh that waits for the End-of-RIB is left out (eventsSettledLocked): a change
// of any neighbor's export policy asks for this settlement.
func (r *RIBManager) settleEvents(ctx context.Context) error {
	d := r.selectedDispatch
	if err := d.settleOwed(ctx, d.admittedDestinations(), d.eventsSettledLocked); err != nil {
		return err
	}
	// A selected write can release its final original-source reference. Join
	// those zero-reference leases after output, using the existing lease owner.
	return r.sourceLeases.settle(ctx)
}
