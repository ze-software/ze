// Design: docs/architecture/core-design.md -- FIB kernel route monitoring
// Related: monitor.go -- recovery when the kernel does send a notification

package fibkernel

import (
	"context"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/report"
)

const routeRecoveryInterval = 30 * time.Second
const routeRecoverySubject = "route-recovery"
const routeRecoveryInspect = "ze show system drift"

type kernelRouteSlot struct {
	prefix string
	table  uint32
	metric uint32
}

// kernelRoutePriority accounts for the priority Linux assigns when no metric
// is supplied for an IPv6 user route.
func kernelRoutePriority(change *incomingChange) uint32 {
	if change.Metric == 0 && change.Prefix.Addr().Is6() {
		return 1024
	}
	return change.Metric
}

// recoverMissingRoutes handles silent kernel deletions, such as an IPv4 FIB
// flush on link-down. One dump covers all owned routes. An exclusive add
// protects writes that raced the dump, including another protocol's route.
func (f *fibKernel) recoverMissingRoutes(ctx context.Context) {
	f.mu.RLock()
	hasForwarding := len(f.forwarding) > 0
	f.mu.RUnlock()
	if !hasForwarding {
		report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, routeRecoverySubject)
		return
	}
	routes, err := f.backend.listZeRoutes()
	if err != nil {
		report.RaiseWarningFix(reportSourceFIB, reportCodeFIBSyncFailure, routeRecoverySubject,
			report.FitMessage("Could not list kernel routes. Missing routes could not be checked: "+err.Error()), routeRecoveryInspect)
		return
	}
	present := make(map[kernelRouteSlot]struct{}, len(routes))
	for _, route := range routes {
		present[kernelRouteSlot{route.prefix, route.table, route.metric}] = struct{}{}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	rb := f.asRichBackend()
	var firstPrefix string
	var firstErr error
	var retryTime time.Time
	failed := 0
	for prefix := range f.forwarding {
		if ctx.Err() != nil {
			break
		}
		if f.stopped.Load() {
			break
		}
		change := f.forwarding[prefix]
		if change.Action.Verb() == routeaction.VerbRemove {
			continue
		}
		table := change.TableID
		if table == 254 { // Linux RT_TABLE_MAIN, listed as table 0.
			table = 0
		}
		if _, installed := present[kernelRouteSlot{prefix, table, kernelRoutePriority(&change)}]; installed {
			continue
		}
		// A newer selection supersedes the cached route. Its normal retry
		// schedule takes precedence. If those retries ran out while the link
		// was down, give the newer selection another chance on this pass.
		if pending := f.pendingChanges[prefix]; pending != nil {
			if pending.attempts >= f.retryMaxAttempts {
				if retryTime.IsZero() {
					retryTime = time.Now()
				}
				f.retryOnePendingLocked(prefix, retryTime, rb)
			}
			continue
		}
		err := f.addExclusive(&change, prefix, rb)
		if err == nil {
			continue
		}
		failed++
		if firstErr == nil {
			firstPrefix, firstErr = prefix, err
		}
	}
	if !retryTime.IsZero() {
		f.checkPendingLagLocked(retryTime)
		f.reportBackupsLocked()
	}
	if firstErr != nil {
		report.RaiseWarningFix(reportSourceFIB, reportCodeFIBSyncFailure, routeRecoverySubject,
			report.FitMessage("Could not restore missing kernel routes. Ze will retry: "+firstErr.Error()),
			routeRecoveryInspect, map[string]any{"routes-not-restored": failed, "first-prefix": firstPrefix})
		return
	}
	report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, routeRecoverySubject)
}
