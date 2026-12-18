// Design: docs/architecture/cli/command-verbs.md -- exact session reset targets.
// Related: peer.go -- Peer.teardownOf and its initial-sync queue.
package reactor

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
)

// ResetBGPSession asks for an Administrative Reset of the operator's captured
// session. Hold the reactor lock only while looking up the original object.
func (a *reactorAPIAdapter) ResetBGPSession(addr netip.Addr, sender plugin.Sender) (plugin.BGPSessionResetResult, error) {
	refuse := func() (plugin.BGPSessionResetResult, error) {
		return plugin.BGPSessionResetUnspecified, opererr.New("Cannot reset the selected BGP session",
			"The action requires an operator and a captured peer and session.",
			"ze show bgp | summary")
	}
	owner, sessionID := sender.Destination()
	if !sender.IsOperator() {
		return refuse()
	}
	if owner == 0 {
		return refuse()
	}
	if sessionID == 0 {
		return refuse()
	}
	if !addr.IsValid() {
		return refuse()
	}
	sel := selector.ParseDefault(addr.String())
	a.r.mu.RLock()
	peer, session, err := a.matchCapturedDestination(sel, sender)
	a.r.mu.RUnlock()
	// refuse-by-default: guards teardownOfResult -- captured session no longer matches so reset is skipped
	if err != nil {
		return plugin.BGPSessionResetSkipped, nil //nolint:nilerr // matchCapturedDestination answers only errAdjOutSession: the captured session is gone, which is the Skipped result, not a failure.
	}
	notice := ceaseNotice(message.NotifyCeaseAdminReset, message.CeaseSubcodeString(message.NotifyCeaseAdminReset))
	_, result, err := peer.teardownOfResult(session, notice, false)
	return result, err
}
