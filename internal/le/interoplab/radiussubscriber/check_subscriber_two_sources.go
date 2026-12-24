// Design: docs/architecture/testing/interop.md -- the FreeRADIUS subscriber suite, radius-subscriber-two-sources
// Related: checkers.go -- waitStart, the server's own record of the session

package radiussubscriber

import "context"

// checkSubscriberTwoSources proves L2TP RADIUS accepts per-server source
// settings (an explicit source-address and source-address listener) and
// completes subscriber authentication, accounting Start, and data plane ping
// against FreeRADIUS.
func checkSubscriberTwoSources(ctx context.Context, lab *scenarioLab) error {
	if _, err := lab.waitStart(ctx, ""); err != nil {
		return err
	}
	return lab.subscriberPing(ctx)
}
