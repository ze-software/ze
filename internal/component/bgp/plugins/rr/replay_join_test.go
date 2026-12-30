// Design: docs/architecture/plugin/rib-storage-design.md -- current replay obligations.
// Related: replay_lifecycle.go -- the lifecycles that these helpers wait for
package rr

import "context"

// snapshot captures the lifecycles that still run, including any superseded by a
// reconnect. Only stop joins them in the plugin; a test waits for one with
// settleReplays.
func (r *replayLifetimes) snapshot() []chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	pending := make([]chan struct{}, 0, len(r.active))
	for done := range r.active {
		pending = append(pending, done)
	}
	return pending
}

// settleReplays waits for every replay that was started before the call.
func (rr *routeReflector) settleReplays(ctx context.Context) error {
	for _, done := range rr.replays.snapshot() {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}
