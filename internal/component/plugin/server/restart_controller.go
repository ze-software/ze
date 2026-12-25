// Design: docs/architecture/api/process-protocol.md -- exact restart ownership.

package server

import (
	"context"
	"errors"
	"sync"

	"github.com/ze-software/ze/internal/core/instancekey"
)

var errRestartControllerBusy = errors.New("another restart of this plugin is still in progress")

// restartControllerSet holds only active controllers. Its zero value is empty
// and ready. Different plugins can restart independently, and so can the copies
// of one plugin in two network instances.
type restartControllerSet struct {
	mu     sync.Mutex
	active map[instancekey.Key]*restartController
}

// restartController reserves the plugin of one key. Its zero and nil values are
// uninitialized. Only acquire and waitFor return a usable reservation.
type restartController struct {
	set  *restartControllerSet
	key  instancekey.Key
	done chan struct{}
}

// acquire refuses an overlapping controller before it can replace a process
// or record it stopped, and refuses a key that states no instance with
// instancekey.ErrUnstated. A successful caller MUST defer release immediately.
func (set *restartControllerSet) acquire(key instancekey.Key) (*restartController, error) {
	if err := key.Validate(); err != nil {
		return nil, err
	}
	set.mu.Lock()
	defer set.mu.Unlock()
	if set.active[key] != nil {
		return nil, errRestartControllerBusy
	}
	return set.reserveLocked(key), nil
}

// reserveLocked creates the reservation. The caller MUST hold set.mu and have
// established that no controller owns key. Its caller MUST release the result.
func (set *restartControllerSet) reserveLocked(key instancekey.Key) *restartController {
	if set.active == nil {
		set.active = make(map[instancekey.Key]*restartController)
	}
	controller := &restartController{set: set, key: key, done: make(chan struct{})}
	set.active[key] = controller
	return controller
}

// waitFor retains a failure controller until the preceding controller settles
// or the daemon ends. It refuses a key that states no instance with
// instancekey.ErrUnstated. A successful caller MUST defer release immediately
// and recheck its exact outgoing process before replacing anything.
func (set *restartControllerSet) waitFor(ctx context.Context, key instancekey.Key) (*restartController, error) {
	if err := key.Validate(); err != nil {
		return nil, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		set.mu.Lock()
		previous := set.active[key]
		if previous == nil {
			controller := set.reserveLocked(key)
			set.mu.Unlock()
			return controller, nil
		}
		set.mu.Unlock()
		select {
		case <-previous.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// release ends the reservation. Its successful acquirer MUST call it exactly
// once, after replacement handshake, cleanup, and result recording have ended.
func (controller *restartController) release() {
	controller.set.mu.Lock()
	defer controller.set.mu.Unlock()
	delete(controller.set.active, controller.key)
	close(controller.done)
}
