// Design: docs/architecture/policyroute/policy-routing.md -- a lost next-hop route is written again
// Related: installer.go -- policyState.repair, policyState.refreshGuards and policyState.settle

package policyroute

import (
	"time"

	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/pkg/ze"
)

// settleInterval is how often the worker asks again for a ze_pr that is queued or could
// not be put back, and compares the guards with the addresses of the members. The second
// look finds an address whose event met a set that was not there yet, and retries a failed
// write. Each look also ends the holds that can end (lift). A router with no guarded policy
// and no hold pays nothing for it.
const settleInterval = 5 * time.Second

// repairEvents are the interface events after which the kernel can reach a next hop it
// could not reach before, or after which a member of a network instance has other
// addresses. After created, up and down an interface can have another device or none (rebind):
// a device that is deleted comes as down. The resolver drops what it knew at the same event,
// and can do so after this look. The next tick then finds the device.
var repairEvents = []string{
	ifaceevents.EventCreated,
	ifaceevents.EventDown,
	ifaceevents.EventUp,
	ifaceevents.EventAddrAdded,
	ifaceevents.EventInstanceAddrAdded,
	ifaceevents.EventInstanceAddrRemoved,
}

// startRepairWorker wakes the repair worker of s at each of repairEvents, for one run of
// the plugin. The answer ends that, and the caller MUST call it once. bus is nil in a
// process with no event bus.
//
// The first call starts the worker, which runs for as long as the daemon does and not as
// long as the plugin: an install that is queued when the plugin stops still has rules and
// routes to remove later.
func startRepairWorker(s *policyState, bus ze.EventBus) (stop func()) {
	s.worker.Do(func() {
		// One slot is enough: a wake that waits is for a look that has not started, and
		// that look sees everything the events before it announced.
		s.wake = make(chan struct{}, 1)
		ticker := time.NewTicker(settleInterval)
		go s.repairOn(s.wake, ticker.C)
	})
	if bus == nil {
		return func() {}
	}
	signal := events.AsString(func(string) { s.lookSoon() })
	unsubscribe := make([]func(), 0, len(repairEvents))
	for _, event := range repairEvents {
		unsubscribe = append(unsubscribe, bus.Subscribe(ifaceevents.Namespace, event, signal))
	}
	return func() {
		for _, end := range unsubscribe {
			end()
		}
	}
}

// lookSoon wakes the worker. startRepairWorker MUST be called before it. At a boot the policies
// go in before the interface component has published which device each interface has, so the
// end of the startup calls it.
func (s *policyState) lookSoon() {
	select {
	case s.wake <- struct{}{}:
	default: // A look that has not started is waiting already.
	}
}

// repairOn is the repair worker. It ends when wake closes, which the daemon never does.
func (s *policyState) repairOn(wake <-chan struct{}, tick <-chan time.Time) {
	for {
		select {
		case _, open := <-wake:
			if !open {
				return
			}
			s.repair()
			s.refreshGuards()
		case <-tick:
			s.settle()
			s.refreshGuards()
		}
	}
}
