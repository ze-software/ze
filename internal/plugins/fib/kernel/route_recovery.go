// Design: docs/architecture/fib/README.md -- FIB kernel route monitoring
// Related: monitor.go -- recovery when the kernel does send a notification

package fibkernel

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/report"
)

const routeRecoveryInterval = 30 * time.Second
const routeRecoveryDebounce = 250 * time.Millisecond
const routeRecoverySubject = "route-recovery"
const routeRecoveryInspect = "ze show system drift"

type kernelRouteSlot struct {
	key    routeKey
	metric uint32
}

type kernelSlotState struct {
	liveNextHops int
	degraded     bool
}

// kernelRoutePriority returns the RTA_PRIORITY Linux stores for change,
// accounting for Linux normalizing an omitted IPv6 metric to 1024.
func kernelRoutePriority(change *incomingChange) uint32 {
	priority := routePriority(change.Distance, change.Metric)
	if priority == 0 {
		if change.Prefix.Addr().Is6() {
			return 1024
		}
	}
	return priority
}

// desiredNextHops returns the number of live kernel next hops change requires.
func desiredNextHops(change *incomingChange) int {
	if change.RouteType.Discards() {
		return 1
	}
	if len(change.ECMPPaths) == 0 {
		return 1
	}
	count := len(change.ECMPPaths)
	if change.NextHop.IsValid() {
		return count + 1
	}
	if change.Interface != "" {
		return count + 1
	}
	return count
}

func slotHealthy(state kernelSlotState, wantHops int) bool {
	if state.degraded {
		return false
	}
	return state.liveNextHops >= wantHops
}

func (f *fibKernel) hasExhaustedPendingLocked() bool {
	for _, entry := range f.pendingChanges {
		if entry.attempts >= f.retryMaxAttempts {
			return true
		}
	}
	return false
}

// recoverMissingRoutes handles silent kernel deletions, partial ECMP next-hop
// loss, and exhausted pending installs after a link flap. One dump covers all
// owned routes. A per-route epoch skips entries written after the dump began,
// exclusive adds protect empty slots, and ownership-checked replaces repair
// degraded ECMP groups without overwriting foreign routes.
func (f *fibKernel) recoverMissingRoutes(ctx context.Context) {
	f.mu.RLock()
	hasForwarding := len(f.forwarding) > 0
	hasExhaustedPending := f.hasExhaustedPendingLocked()
	dumpEpoch := f.routeEpoch
	f.mu.RUnlock()
	if !hasForwarding {
		if !hasExhaustedPending {
			report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, routeRecoverySubject)
			return
		}
	}

	var present map[kernelRouteSlot]kernelSlotState
	if hasForwarding {
		routes, err := f.backend.listZeRoutes()
		if err != nil {
			logger().Warn("fib-kernel: route recovery could not list kernel routes",
				"error", err, "fix", routeRecoveryInspect, "code", reportCodeFIBSyncFailure)
			if m := fibMetricsPtr.Load(); m != nil {
				m.errors.With("list").Inc()
			}
			report.RaiseWarningFix(reportSourceFIB, reportCodeFIBSyncFailure, routeRecoverySubject,
				report.FitMessage("Could not list kernel routes. Missing routes could not be checked: "+err.Error()), routeRecoveryInspect)
			return
		}
		present = make(map[kernelRouteSlot]kernelSlotState, len(routes))
		for _, route := range routes {
			slot := kernelRouteSlot{key: routeKey{prefix: route.prefix, table: route.table}, metric: route.metric}
			state := present[slot]
			hops := route.nextHops
			if hops == 0 {
				if !route.degraded {
					hops = 1
				}
			}
			state.liveNextHops += hops
			if route.degraded {
				state.degraded = true
			}
			present[slot] = state
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	rb := f.asRichBackend()
	m := fibMetricsPtr.Load()
	var firstKey routeKey
	var firstErr error
	var retryTime time.Time
	recovered := 0
	failed := 0

	if hasForwarding {
		for key := range f.forwarding {
			if ctx.Err() != nil {
				break
			}
			if f.stopped.Load() {
				break
			}
			if f.forwardingEpoch[key] > dumpEpoch {
				continue
			}
			if f.pendingChanges[key] != nil {
				continue
			}
			change := f.forwarding[key]
			if change.Action.Verb() == routeaction.VerbRemove {
				continue
			}
			slot := kernelRouteSlot{key: key, metric: kernelRoutePriority(&change)}
			state, installed := present[slot]
			if installed {
				if slotHealthy(state, desiredNextHops(&change)) {
					continue
				}
			}
			op, err := f.recoverOneRouteLocked(key, &change, installed, rb)
			if err == nil {
				recovered++
				if m != nil {
					if installed {
						m.routeUpdates.Inc()
					} else {
						m.routeInstalls.Inc()
					}
				}
				continue
			}
			if key.table != mainTableID && isMissingTableOrDevice(err) {
				f.purgeRouteKeyLocked(key)
				logger().Info("fib-kernel: dropped route recovery for missing VRF table or device",
					"prefix", key.prefix, "table", key.table, "error", err)
				continue
			}
			failed++
			if m != nil {
				m.errors.With(op).Inc()
			}
			if firstErr == nil || compareRouteKeys(key, firstKey) < 0 {
				firstKey, firstErr = key, err
			}
		}
	}

	// Retry parked changes whose normal backoff schedule ran out while the link
	// was down, whether they are replacements for an installed route or routes
	// first announced during the outage.
	var exhausted []routeKey
	for key, pending := range f.pendingChanges {
		if pending.attempts >= f.retryMaxAttempts {
			exhausted = append(exhausted, key)
		}
	}
	slices.SortFunc(exhausted, compareRouteKeys)
	for _, key := range exhausted {
		if ctx.Err() != nil {
			break
		}
		if f.stopped.Load() {
			break
		}
		if retryTime.IsZero() {
			retryTime = time.Now()
		}
		f.retryOnePendingLocked(key, retryTime, rb)
	}

	if !retryTime.IsZero() {
		f.checkPendingLagLocked(retryTime)
		f.reportBackupsLocked()
		f.reportSRv6InstanceLocked()
	}
	if recovered > 0 {
		logger().Info("fib-kernel: restored missing kernel routes", "restored", recovered)
	}
	if firstErr != nil {
		logger().Warn("fib-kernel: route recovery could not restore missing routes",
			"routes-not-restored", failed, "first-prefix", firstKey.String(),
			"error", firstErr, "fix", routeRecoveryInspect, "code", reportCodeFIBSyncFailure)
		report.RaiseWarningFix(reportSourceFIB, reportCodeFIBSyncFailure, routeRecoverySubject,
			report.FitMessage("Could not restore missing kernel routes. Ze will retry: "+firstErr.Error()),
			routeRecoveryInspect, map[string]any{"routes-not-restored": failed, "first-prefix": firstKey.String()})
		return
	}
	report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, routeRecoverySubject)
}

// recoverOneRouteLocked restores one missing or degraded route. A missing slot
// uses an exclusive add so a foreign route is never overwritten; a degraded
// slot uses the ownership-checked replace path to restore lost ECMP next hops.
// Caller MUST hold f.mu.
func (f *fibKernel) recoverOneRouteLocked(key routeKey, change *incomingChange, installed bool, rb richRouteBackend) (string, error) {
	if installed {
		err := f.replaceChange(change, key, rb)
		if err == nil {
			delete(f.supersededRoutes, key)
			return opReplace, nil
		}
		if partial, ok := errors.AsType[*supersededDeleteError](err); ok {
			f.recordSupersededLocked(key, partial.count)
		}
		return opReplace, err
	}
	return opAdd, f.addExclusive(change, key, rb)
}
