// Design: docs/features/interfaces.md -- what follows the interfaces after a dataplane pass
// Related: config_apply.go -- reconcileOnVPPReady and reconcileOnVPPConnected, which signal here
// Related: register.go -- runEngine, which counts itself as the engine to wait for

package iface

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/events"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/ze"
)

// WaitingLinkBackend is optionally implemented by a backend that can hold
// links down until a downstream follower applies its rules, and that tracks
// whether links belong to an open configuration commit.
type WaitingLinkBackend interface {
	BeginOpenCommit()
	EndOpenCommit()
	HasWaitingLinks() bool
	ReleaseWaitingLinksWhenHoldOff() error
}

// openCommitHold pairs BeginOpenCommit and EndOpenCommit across a commit's
// openReloads lifecycle, even if the commit switches away from the backend
// that opened it. NOT safe for concurrent use; callers MUST hold operationMu.
type openCommitHold struct {
	opened WaitingLinkBackend
}

func (h *openCommitHold) begin(b Backend) {
	if h.opened != nil {
		return
	}
	wb, ok := b.(WaitingLinkBackend)
	if !ok {
		return
	}
	wb.BeginOpenCommit()
	h.opened = wb
}

func (h *openCommitHold) end(b Backend) {
	if h.opened == nil {
		return
	}
	prev := h.opened
	h.opened = nil
	if wb, ok := b.(WaitingLinkBackend); ok {
		wb.EndOpenCommit()
		return
	}
	prev.EndOpenCommit()
}

// hasWaitingLinks reports whether b implements WaitingLinkBackend and still
// has waiting links outside an open commit.
func hasWaitingLinks(b Backend) bool {
	wb, ok := b.(WaitingLinkBackend)
	if !ok {
		return false
	}
	return wb.HasWaitingLinks()
}

// waitingReleaseRetryInterval is how often the interface engine retries
// ReleaseWaitingLinksWhenHoldOff after the dataplane leaves a release
// unanswered.
const waitingReleaseRetryInterval = 30 * time.Second

// newWaitingReleaseTimer creates the retry timer for waitingReleaseRetry.
// Unit tests override this seam to drive the 30s retry deterministically.
var newWaitingReleaseTimer = defaultWaitingReleaseTimer

func defaultWaitingReleaseTimer(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTimer(d)
	return t.C, func() { t.Stop() }
}

// waitingReleaseRetry retries ReleaseWaitingLinksWhenHoldOff on a bounded
// interval when the dataplane leaves a release unanswered (ErrBackendTimeout).
// One long-lived worker goroutine runs for the lifetime of the owner and stops
// when stopAndWait is called. Safe for concurrent use.
type waitingReleaseRetry struct {
	interval time.Duration
	newTimer func(time.Duration) (<-chan time.Time, func())
	attempt  func() error

	armed atomic.Bool
	wake  chan struct{}
	stop  chan struct{}
	done  chan struct{}
	once  sync.Once
}

func newWaitingReleaseRetry(interval time.Duration, attempt func() error, newTimer func(time.Duration) (<-chan time.Time, func())) *waitingReleaseRetry {
	if interval <= 0 {
		interval = waitingReleaseRetryInterval
	}
	if newTimer == nil {
		newTimer = newWaitingReleaseTimer
	}
	r := &waitingReleaseRetry{
		interval: interval,
		newTimer: newTimer,
		attempt:  attempt,
		wake:     make(chan struct{}, 1),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
	}
	go r.run()
	return r
}

func (r *waitingReleaseRetry) setArmed(on bool) {
	if r == nil {
		return
	}
	r.armed.Store(on)
	nonBlockingNotify(r.wake)
}

func (r *waitingReleaseRetry) run() {
	defer close(r.done)
	var timerCh <-chan time.Time
	var stopTimer func()
	clearTimer := func() {
		if stopTimer != nil {
			stopTimer()
			stopTimer = nil
		}
		timerCh = nil
	}
	defer clearTimer()

	for {
		select {
		case <-r.stop:
			return
		case <-r.wake:
			if !r.armed.Load() {
				clearTimer()
				continue
			}
			if timerCh == nil {
				timerCh, stopTimer = r.newTimer(r.interval)
			}
		case <-timerCh:
			clearTimer()
			if !r.armed.Load() {
				continue
			}
			err := r.attempt()
			if errors.Is(err, ErrBackendTimeout) {
				if r.armed.Load() {
					timerCh, stopTimer = r.newTimer(r.interval)
				}
				continue
			}
			r.armed.Store(false)
		}
	}
}

// stopAndWait stops the worker goroutine and waits for it to exit. Idempotent.
func (r *waitingReleaseRetry) stopAndWait() {
	if r == nil {
		return
	}
	r.once.Do(func() { close(r.stop) })
	<-r.done
}

// releaseWaitingLinks asks b to release any waiting links when its hold is
// off. When the dataplane leaves the release unanswered (ErrBackendTimeout),
// it logs a warning and arms retry; on success or any non-timeout outcome it
// disarms retry.
func releaseWaitingLinks(b Backend, retry *waitingReleaseRetry) error {
	wb, ok := b.(WaitingLinkBackend)
	// refuse-by-default: guards runEngine -- a backend without WaitingLinkBackend holds no waiting links to release
	if !ok {
		retry.setArmed(false)
		return nil
	}
	err := wb.ReleaseWaitingLinksWhenHoldOff()
	if err == nil {
		retry.setArmed(false)
		return nil
	}
	log := loggerPtr.Load()
	if errors.Is(err, ErrBackendTimeout) {
		log.Warn("interface: waiting links could not be raised because the dataplane did not answer; Ze will try again in 30s",
			"err", err, "code", codeDoctorIfaceVPPRestore, "fix", restoreFix)
		retry.setArmed(true)
		return err
	}
	retry.setArmed(false)
	if errors.Is(err, ErrBackendNotConnected) {
		log.Debug("interface: waiting links not released yet, dataplane not connected", "err", err)
		return err
	}
	log.Warn("interface: waiting links could not be raised",
		"err", err, "code", codeDoctorIfaceVPPRestore, "fix", restoreFix)
	return err
}

// restoredFollowers holds who asked to hear that an interface pass finished
// (first connection, reconnect, commit end, or non-commit pass with waiting
// links). engines counts the interface engines that restore them: while it is
// zero nobody restores an interface, so a follower hears the dataplane event
// itself. It is a count because a respawned engine can start before the one it
// replaces has finished stopping. Safe for concurrent use through mu.
var restoredFollowers = struct {
	mu      sync.Mutex
	nextID  int
	notify  map[int]func()
	engines int
}{notify: make(map[int]func())}

// addRestoringEngine counts one interface engine that follows the dataplane
// lifecycle events. The caller MUST call the returned function when the engine
// stops. A second call of it does nothing.
func addRestoringEngine() (remove func()) {
	restoredFollowers.mu.Lock()
	restoredFollowers.engines++
	restoredFollowers.mu.Unlock()
	return sync.OnceFunc(func() {
		restoredFollowers.mu.Lock()
		restoredFollowers.engines--
		restoredFollowers.mu.Unlock()
	})
}

// interfacesAreRestored reports whether an interface engine will run the
// interface pass, and signal it, after a dataplane connection or reconnect.
func interfacesAreRestored() bool {
	restoredFollowers.mu.Lock()
	defer restoredFollowers.mu.Unlock()
	return restoredFollowers.engines > 0
}

// notifyDataplaneRestored tells every follower that an interface pass has
// ended (first connection, reconnect, commit end, or non-commit pass with
// waiting links). It runs after a failed pass too: the interfaces that exist
// still need their filters.
func notifyDataplaneRestored() {
	restoredFollowers.mu.Lock()
	notify := make([]func(), 0, len(restoredFollowers.notify))
	for _, fn := range restoredFollowers.notify {
		notify = append(notify, fn)
	}
	restoredFollowers.mu.Unlock()
	for _, fn := range notify {
		fn()
	}
}

// RestoreFollower runs one owner's reapply after each dataplane connection,
// reconnect, or interface pass that left links waiting. Requests that arrive
// while a reapply runs coalesce into one more run. The zero value is invalid:
// FollowDataplaneRestored makes it. Safe for concurrent use.
type RestoreFollower struct {
	stop chan struct{}
	done chan struct{}
	once sync.Once
	drop func()
}

// FollowDataplaneRestored starts a worker that calls work after every VPP
// connection and reconnect, once the interface engine has run its pass, and
// after any commit or non-commit interface pass that left links waiting. An
// owner that binds to an interface (a filter, a policer, a route out of a
// device) follows this signal instead of vppevents.EventConnected or
// vppevents.EventReconnected directly, because the interface does not exist
// yet when those events fire. When no interface engine runs, there is no pass
// to wait for, and both events start work directly.
//
// bus MUST NOT be nil. The caller MUST call Stop when it no longer wants the
// calls.
func FollowDataplaneRestored(bus ze.EventBus, work func()) *RestoreFollower {
	f := &RestoreFollower{stop: make(chan struct{}), done: make(chan struct{})}
	wake := make(chan struct{}, 1)
	notify := func() { nonBlockingNotify(wake) }

	restoredFollowers.mu.Lock()
	id := restoredFollowers.nextID
	restoredFollowers.nextID++
	restoredFollowers.notify[id] = notify
	restoredFollowers.mu.Unlock()

	onEvent := events.AsString(func(_ string) {
		if interfacesAreRestored() {
			return
		}
		notify()
	})
	unsubConnected := bus.Subscribe(vppevents.Namespace, vppevents.EventConnected, onEvent)
	unsubReconnected := bus.Subscribe(vppevents.Namespace, vppevents.EventReconnected, onEvent)
	unsubAdopted := bus.Subscribe(vppevents.Namespace, vppevents.EventAdopted, onEvent)
	f.drop = func() {
		unsubConnected()
		unsubReconnected()
		unsubAdopted()
		restoredFollowers.mu.Lock()
		delete(restoredFollowers.notify, id)
		restoredFollowers.mu.Unlock()
	}
	go runVPPReconcileWorker(wake, f.stop, f.done, work)
	return f
}

// Stop ends the calls. It does not wait for a call in progress, so an owner may
// call it under a lock its work also takes. Idempotent.
func (f *RestoreFollower) Stop() {
	f.once.Do(func() {
		f.drop()
		close(f.stop)
	})
}

// Wait returns when the worker has ended. The caller MUST have called Stop, and
// MUST NOT hold a lock its work takes.
func (f *RestoreFollower) Wait() { <-f.done }
