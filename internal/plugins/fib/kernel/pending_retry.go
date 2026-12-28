// Design: docs/architecture/core-design.md -- bounded retry of pending FIB installs
// Related: fibkernel.go -- processEvent, run, flushRoutes

package fibkernel

import (
	"context"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	defaultRetryBaseDelay   = 500 * time.Millisecond
	defaultRetryMaxDelay    = 30 * time.Second
	defaultRetryMaxAttempts = 10
)

// pendingRetry holds the latest failed install or replace change for a route
// together with its bounded retry schedule.
type pendingRetry struct {
	change    incomingChange
	attempts  int
	nextRetry time.Time
}

// trackPendingChangeLocked records a failed install or replace for retry and
// wakes runRetryLoop so it arms its timer to the earliest deadline. Caller MUST
// hold f.mu.
func (f *fibKernel) trackPendingChangeLocked(key routeKey, c *incomingChange, now time.Time) {
	f.trackPendingLocked(key, now)
	if _, exists := f.pendingChanges[key]; !exists {
		if len(f.pendingChanges) >= maxPendingEntries {
			return
		}
	}
	f.pendingChanges[key] = &pendingRetry{
		change:    cloneForwardingChange(c),
		attempts:  0,
		nextRetry: now.Add(f.retryBackoff(0)),
	}
	f.wakeRetryLoop()
}

func (f *fibKernel) wakeRetryLoop() {
	if f.retryWake == nil {
		return
	}
	select {
	case f.retryWake <- struct{}{}:
	default:
	}
}

func (f *fibKernel) wakeRecovery() {
	if f.stopped.Load() {
		return
	}
	if f.recoveryWake == nil {
		return
	}
	select {
	case f.recoveryWake <- struct{}{}:
	default:
	}
}

// retryBackoff doubles retryBaseDelay for each failed retry attempt up to
// retryMaxDelay without overflowing time.Duration.
func (f *fibKernel) retryBackoff(attempts int) time.Duration {
	delay := f.retryBaseDelay
	if delay <= 0 {
		delay = defaultRetryBaseDelay
	}
	maxDelay := max(f.retryMaxDelay, delay)
	for range attempts {
		if delay >= maxDelay/2 {
			return maxDelay
		}
		delay *= 2
	}
	return delay
}

// nextPendingRetry returns the earliest nextRetry deadline among entries that
// have remaining retry attempts.
func (f *fibKernel) nextPendingRetry() (time.Time, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.stopped.Load() {
		return time.Time{}, false
	}
	var earliest time.Time
	hasNext := false
	for _, entry := range f.pendingChanges {
		if entry.attempts >= f.retryMaxAttempts {
			continue
		}
		if entry.nextRetry.IsZero() {
			continue
		}
		if !hasNext || entry.nextRetry.Before(earliest) {
			earliest = entry.nextRetry
			hasNext = true
		}
	}
	return earliest, hasNext
}

// runRetryLoop retries failed FIB installs and checks for silent kernel route
// loss on the caller's goroutine until ctx is canceled. Its reusable retry
// timer is armed to the earliest eligible entry's nextRetry, link-up signals
// coalesce through a short debounce timer, and a periodic ticker runs as a
// fallback.
func (f *fibKernel) runRetryLoop(ctx context.Context) {
	recovery := time.NewTicker(routeRecoveryInterval)
	defer recovery.Stop()
	defer report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, routeRecoverySubject)

	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()

	var debounce *time.Timer
	var debounceC <-chan time.Time
	defer func() {
		if debounce != nil {
			debounce.Stop()
		}
	}()

	for {
		if ctx.Err() != nil {
			return
		}
		next, hasNext := f.nextPendingRetry()
		var timerC <-chan time.Time
		if hasNext {
			wait := max(time.Until(next), 0)
			if timer == nil {
				timer = time.NewTimer(wait)
			} else {
				timer.Stop()
				timer.Reset(wait)
			}
			timerC = timer.C
		} else if timer != nil {
			timer.Stop()
		}

		select {
		case <-ctx.Done():
			return
		case <-f.retryWake:
		case <-timerC:
			f.retryDuePending(time.Now())
		case <-f.recoveryWake:
			if debounceC == nil {
				if debounce == nil {
					debounce = time.NewTimer(routeRecoveryDebounce)
				} else {
					debounce.Reset(routeRecoveryDebounce)
				}
				debounceC = debounce.C
			}
		case <-debounceC:
			debounceC = nil
			f.recoverMissingRoutes(ctx)
			recovery.Reset(routeRecoveryInterval)
		case <-recovery.C:
			if debounce != nil {
				debounce.Stop()
				debounceC = nil
			}
			f.recoverMissingRoutes(ctx)
		}
	}
}

func (f *fibKernel) retryDuePending(now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopped.Load() {
		return
	}
	due := make([]routeKey, 0, len(f.pendingChanges))
	for key, entry := range f.pendingChanges {
		if entry.attempts >= f.retryMaxAttempts {
			continue
		}
		if entry.nextRetry.IsZero() {
			continue
		}
		if entry.nextRetry.After(now) {
			continue
		}
		due = append(due, key)
	}
	if len(due) == 0 {
		return
	}
	slices.SortFunc(due, compareRouteKeys)
	rb := f.asRichBackend()
	for _, key := range due {
		if f.stopped.Load() {
			return
		}
		f.retryOnePendingLocked(key, now, rb)
	}
	f.checkPendingLagLocked(now)
	f.reportBackupsLocked()
	f.reportSRv6InstanceLocked()
}

// retryPendingAfterProgressLocked makes one bounded pass over pending installs
// that did not fail in the current batch after another route installed cleanly
// (for example, a covering gateway route arriving in a later batch). Caller
// MUST hold f.mu.
func (f *fibKernel) retryPendingAfterProgressLocked(now time.Time, rb richRouteBackend, failedInBatch map[routeKey]bool) {
	candidates := make([]routeKey, 0, len(f.pendingChanges))
	for key, entry := range f.pendingChanges {
		if failedInBatch[key] {
			continue
		}
		if entry.attempts >= f.retryMaxAttempts {
			continue
		}
		candidates = append(candidates, key)
	}
	if len(candidates) == 0 {
		return
	}
	slices.SortFunc(candidates, compareRouteKeys)
	for _, key := range candidates {
		if f.stopped.Load() {
			return
		}
		f.retryOnePendingLocked(key, now, rb)
	}
}

// retryOnePendingLocked attempts to program one parked change. On success it
// clears pending state and the fib-sync-failure warning. On failure it
// refreshes only the warning (not the error ring), increments attempts, and
// doubles backoff up to retryMaxDelay until retryMaxAttempts is reached.
// Caller MUST hold f.mu.
func (f *fibKernel) retryOnePendingLocked(key routeKey, now time.Time, rb richRouteBackend) {
	entry, exists := f.pendingChanges[key]
	if !exists {
		return
	}
	isReplace := entry.change.Action.Verb() == routeaction.VerbReplace
	op, err := f.programRouteLocked(&entry.change, key, 0, isReplace, rb)
	if err == nil {
		delete(f.pending, key)
		delete(f.pendingChanges, key)
		report.ClearWarning(reportSourceFIB, reportCodeFIBSyncFailure, key.String())
		return
	}
	if key.table != mainTableID && isMissingTableOrDevice(err) {
		f.purgeRouteKeyLocked(key)
		logger().Info("fib-kernel: dropped pending retry for missing VRF table or device",
			"prefix", key.prefix, "table", key.table, "error", err)
		return
	}
	entry.attempts++
	if entry.attempts < f.retryMaxAttempts {
		entry.nextRetry = now.Add(f.retryBackoff(entry.attempts))
	} else {
		entry.nextRetry = time.Time{}
	}
	report.RaiseWarning(reportSourceFIB, reportCodeFIBSyncFailure, key.String(),
		"FIB "+op+" retry failed: "+err.Error(), syncFailureDetail(op, key))
}
