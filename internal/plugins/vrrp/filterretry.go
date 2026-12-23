// Design: docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md -- a filter the firewall did not take
// Related: filterledger.go -- the changes that wait
// Related: register.go -- runVRRPEngine starts and stops the worker
//
// One worker serves every virtual router. The instance workers cannot carry the
// retry: a publish that waits for a kernel that does not answer would hold up their
// advertisements, and a removed router has no worker left to withdraw its entry.

package vrrp

import (
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
)

// The delay between two passes doubles from the first to the longest. A new failure
// starts it again at the first. A pass has no last attempt, because the RFC
// requirement that a waiting filter enforces stays broken until the kernel takes it.
const (
	filterRetryFirst = time.Second
	filterRetryMax   = 30 * time.Second
)

// retriedFilter is one of the three filters as the retry worker drives it.
type retriedFilter struct {
	faults func() []filterFault
	retry  func(router string) error
}

var retriedFilters = []retriedFilter{
	{faults: backupFilterLedger.faults, retry: retryBackupFilter},
	{faults: acceptFilterLedger.faults, retry: retryAcceptFilter},
	{faults: ownerFilterLedger.faults, retry: retryOwnerFilter},
}

// filterFaults answers the waiting changes of every filter. It waits for no publish.
// Safe for concurrent use.
func filterFaults() []filterFault {
	var all []filterFault
	for _, f := range retriedFilters {
		all = append(all, f.faults()...)
	}
	return all
}

// waitingFilters names the filters of one virtual router that wait, and answers nil
// when none does.
func waitingFilters(router string) []string {
	var names []string
	for _, fault := range filterFaults() {
		if fault.router == router {
			names = append(names, fault.filter)
		}
	}
	slices.Sort(names)
	return names
}

// filterRetryLoop publishes the waiting changes again until stop closes. It is one
// goroutine for the plugin, and it holds no timer while nothing waits.
func filterRetryLoop(stop <-chan struct{}, clk clock.Clock) {
	var (
		timer clock.Timer
		delay time.Duration // Zero while no timer is armed.
	)
	due := make(chan struct{}, 1)
	arm := func(d time.Duration) {
		stopTimer(timer)
		delay = d
		timer = clk.AfterFunc(d, func() {
			select {
			case due <- struct{}{}:
			default: // The pass this asks for has not started yet.
			}
		})
	}
	defer func() { stopTimer(timer) }()

	// An earlier run of the plugin can have left a withdrawal behind.
	if len(filterFaults()) > 0 {
		arm(filterRetryFirst)
	}
	for {
		select {
		case <-stop:
			return
		case <-filterRetryWake:
			if delay != filterRetryFirst {
				arm(filterRetryFirst)
			}
		case <-due:
			retryWaitingFilters()
			if len(filterFaults()) == 0 {
				delay = 0
				continue
			}
			arm(min(2*max(delay, filterRetryFirst), filterRetryMax))
		}
	}
}

// retryWaitingFilters runs one pass over the waiting changes. Each router's change is
// published on its own, so one that stays refused does not hold back the others. The
// pass ends when the kernel does not answer: each further publish would wait out one
// more deadline, and the virtual routers that change state meanwhile wait with it.
func retryWaitingFilters() {
	for _, f := range retriedFilters {
		for _, fault := range f.faults() {
			device := strings.TrimPrefix(fault.router, ownerPrefix)
			err := f.retry(fault.router)
			if err == nil {
				logger().Info("vrrp: the firewall took the filter change that waited",
					"device", device, "filter", fault.filter)
				continue
			}
			logger().Warn("vrrp: the firewall still does not take a filter change, and Ze tries again",
				"code", codeVRRPFilterWaiting, "device", device, "filter", fault.filter,
				"effect", fault.effect, "error", err)
			if filterUnanswered(err) {
				return
			}
		}
	}
}
