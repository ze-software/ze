// Design: docs/guide/route-reflection.md -- what cancels the role's own work.
// Related: retained_settlement.go -- the settlement, which joins no replay.
package rs

import "context"

// replayParent uses the process cancellation bound for mandatory replay. A
// directly constructed synchronous test instance has no process to cancel.
func (rs *routeServer) replayParent() context.Context {
	if rs.downCtx == nil {
		return context.Background()
	}
	return rs.downCtx
}
