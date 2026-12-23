// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// Related: session_paths_limit.go -- commitUpdateSender, the sender a named commit writes through
// Related: origin_refused.go -- the withdrawal of a route that could not be sent

package reactor

import (
	"context"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// SendErrorEndsCommit reports whether err ends the commit: it belongs to the
// session or its context, so no later group can be sent. A refused route whose
// withdrawal then failed with the session carries both errors, and ends it too.
func (c *commitUpdateSender) SendErrorEndsCommit(err error) bool {
	if !isRouteScopedSendError(err) {
		return true
	}
	return isSessionFatalStaticSendError(c.peer.currentSession(), err)
}

// WithdrawUnbuiltRoutes withdraws the version this peer holds of routes, whose
// new version did not build. It names no owner, as SendUpdate names none for the
// announcement, so a direct route that took the slot since stays
// (refusalWithdrawalOwner). MUST be called without writeMu held.
func (c *commitUpdateSender) WithdrawUnbuiltRoutes(fam family.Family, routes []nlri.NLRI) error {
	session := c.peer.currentSession()
	if session == nil {
		return ErrNotConnected
	}
	return c.peer.sendRefusedRoutes(context.Background(), session, fam, routes, nil, currentMsgID())
}
