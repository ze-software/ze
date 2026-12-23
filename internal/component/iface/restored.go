// Design: docs/features/interfaces.md -- what follows the interfaces after a VPP restart
// Related: config_apply.go -- reconcileOnVPPReady, the pass this signal comes after
// Related: register.go -- runEngine, which counts itself as the engine to wait for

package iface

import (
	"sync"

	"github.com/ze-software/ze/internal/core/events"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/ze"
)

// restoredFollowers holds who asked to hear that the interfaces are back after
// a VPP restart. engines counts the interface engines that restore them: while
// it is zero nobody restores an interface, so a follower hears the VPP event
// itself. It is a count because a respawned engine can start before the one it
// replaces has finished stopping. Safe for concurrent use through mu.
var restoredFollowers = struct {
	mu      sync.Mutex
	nextID  int
	notify  map[int]func()
	engines int
}{notify: make(map[int]func())}

// addRestoringEngine counts one interface engine that follows the VPP events.
// The caller MUST call the returned function when the engine stops. A second
// call of it does nothing.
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

// interfacesAreRestored reports whether an interface engine will restore the
// interfaces, and signal it, after a VPP reconnect.
func interfacesAreRestored() bool {
	restoredFollowers.mu.Lock()
	defer restoredFollowers.mu.Unlock()
	return restoredFollowers.engines > 0
}

// notifyDataplaneRestored tells every follower that the interface pass of a VPP
// reconnect has ended. It runs after a failed pass too: the interfaces that
// exist still need their filters.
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

// RestoreFollower runs one owner's reapply after each VPP reconnect. Requests
// that arrive while a reapply runs coalesce into one more run. The zero value
// is invalid: FollowDataplaneRestored makes it. Safe for concurrent use.
type RestoreFollower struct {
	stop chan struct{}
	done chan struct{}
	once sync.Once
	drop func()
}

// FollowDataplaneRestored starts a worker that calls work after every VPP
// reconnect, once the interface engine has put the interfaces back. An owner
// that binds to an interface (a filter, a policer, a route out of a device)
// follows this signal instead of vppevents.EventReconnected, because the
// interface does not exist yet when that event fires. When no interface engine
// runs, there is no pass to wait for, and the event itself starts work.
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

	unsubscribe := bus.Subscribe(vppevents.Namespace, vppevents.EventReconnected, events.AsString(func(_ string) {
		if interfacesAreRestored() {
			return
		}
		notify()
	}))
	f.drop = func() {
		unsubscribe()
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
