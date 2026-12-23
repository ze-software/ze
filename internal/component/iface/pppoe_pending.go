// Design: docs/architecture/iface/management.md -- a PPPoE client that waits for the cleanup of its ended session
// Related: pppoe_instance.go -- stopMovedPPPoEClients, which ends the session
// Related: pppoe_client.go -- reconcilePPPoEClients, which starts the client
// Related: register.go -- the list of each second and the worker that call this

package iface

import (
	"log/slog"
	"sync"
	"time"
)

const (
	// pppoeRetryMin and pppoeRetryMax bound the wait before Ze asks a pending cleanup again. Each
	// attempt logs, so they also bound the log.
	pppoeRetryMin = 5 * time.Second
	pppoeRetryMax = time.Minute
)

// pppoeRetry wakes the worker that starts a client whose ended session was not cleaned up when
// the config was applied. tick runs on one worker only.
type pppoeRetry struct {
	// wake is never closed, so a tick can still come while the worker stops.
	wake    chan struct{}
	now     func() time.Time
	delay   time.Duration
	retryAt time.Time
}

func newPPPoERetry() *pppoeRetry {
	return &pppoeRetry{wake: make(chan struct{}, 1), now: time.Now}
}

// tick wakes the worker while active has a client that was stopped. A stopped client leaves active
// once its cleanup is over, so one that is there still waits for it. mu MUST be the mutex that
// guards active.
func (r *pppoeRetry) tick(active map[string]*PPPoEClient, mu *sync.Mutex) {
	waits := false
	for _, client := range snapshotPPPoEClients(active, mu) {
		waits = waits || client.stopped()
	}
	if !waits {
		r.delay, r.retryAt = 0, time.Time{}
		return
	}
	if r.now().Before(r.retryAt) {
		return
	}
	r.delay = min(max(2*r.delay, pppoeRetryMin), pppoeRetryMax)
	r.retryAt = r.now().Add(r.delay)
	nonBlockingNotify(r.wake)
}

// endedSessions answers the clients whose session was ended and whose cleanup is pending. Their
// device can still be there with the addresses of that session, and nobody looks after them.
func endedSessions() map[string]bool {
	ended := map[string]bool{}
	set := globalPPPoEClients.Load()
	if set == nil {
		return ended
	}
	for name, client := range snapshotPPPoEClients(set.active, set.mu) {
		if client.stopped() {
			ended[name] = true
		}
	}
	return ended
}

// onPendingSession answers what stopMovedPPPoEClients does with a session whose device can still be
// there. A commit of the operator is refused. A config that comes back goes on without the client,
// and pppoeRetry starts it in its instance later.
func (h *commitHold) onPendingSession(log *slog.Logger) func(name string, cause error) error {
	if h == nil {
		return refusePendingSession
	}
	if !h.record.comesBack(h.origin) {
		return refusePendingSession
	}
	return func(name string, cause error) error {
		log.Warn("pppoe-client: the earlier config is back without this client, because its ended session is not cleaned up yet; the client starts once it is",
			"name", name, "error", cause, "code", pppoeCleanupDoctorCode, "fix", pppoeCleanupRecovery(cause))
		return nil
	}
}
