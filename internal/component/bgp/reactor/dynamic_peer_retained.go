// Design: docs/architecture/behavior/peer-lifecycle.md -- an idle dynamic member whose paths are retained stays
// Related: dynamic_peer_idle.go -- removeIdleDynamicPeer, which asks when an idle time ended
// Related: source_policy_reload.go -- runRetainedPurge, which ends a retention
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, the stale routes of a peer
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, how long a stale route is retained

package reactor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// retentionReportWindow bounds how often one member reports that bgp-rib gave no
// usable answer: the question comes back after each idle time, which can be one
// second.
const retentionReportWindow = 10 * time.Minute

// retainsPaths asks bgp-rib whether it still retains paths of peer, which has no
// session, and waits for the answer. bgp-rib alone knows: the reactor keeps no
// copy and no timer of a retention. The answer is a count, because the question
// comes back after each idle time of a retention that can last hours.
//
// A non-nil error means that nobody knows, and the caller MUST NOT read it as
// "not retained". Only a daemon with no bgp-rib configured answers (false, nil)
// without a reply; a configured bgp-rib that is stopped or restarting returns
// its error so the member stays. The caller MUST hold neither r.mu nor peer.mu.
func (r *Reactor) retainsPaths(peer *Peer) (bool, error) {
	// refuse-by-default: guards removeIdleDynamicPeer -- with no plugin server no process retains a path for the peer
	if r.api == nil {
		return false, nil
	}
	r.mu.RLock()
	reqCtx := r.ctx
	r.mu.RUnlock()
	if reqCtx == nil {
		reqCtx = context.Background()
	}
	dispatcher := r.api.Dispatcher()
	request := &plugindispatch.CommandContext{Server: r.api, RequestContext: reqCtx, Instance: peer.networkInstance()}
	response, err := dispatcher.ForwardToPlugin(request, ribevents.QueryRetainedCommand, []string{peer.addrString}, "*")
	if err != nil {
		// refuse-by-default: guards removeIdleDynamicPeer -- no bgp-rib is configured, so no process retains a previous session's paths
		if errors.Is(err, plugindispatch.ErrUnknownCommand) && !errors.Is(err, plugindispatch.ErrConfiguredPluginNotRunning) {
			return false, nil
		}
		return false, err
	}
	document, err := plugin.ResponseJSON(response, nil)
	if err != nil {
		return false, err
	}
	var answer ribevents.RetainedAnswer
	if err := json.Unmarshal([]byte(document), &answer); err != nil {
		return false, fmt.Errorf("the answer about retained paths cannot be read: %w", err)
	}
	if answer.StaleRoutes == nil {
		return false, errors.New("the answer about retained paths has no count of stale routes")
	}
	return *answer.StaleRoutes > 0, nil
}

// retainedShowFix is the command that shows what bgp-rib retains for address in
// instance.
func retainedShowFix(instance, address string) string {
	var tb textbuf.Buffer
	return tb.Str("ze ").Str(operatorInstancePrefix(instance)).Str("show rib bgp | received | limit peer ").Str(address).Str(" | status").String()
}

// reportRetentionUnanswered tells the operator that peer stays because bgp-rib
// gave no usable answer, once per retentionReportWindow.
func reportRetentionUnanswered(peer *Peer, cause error) {
	fix := retainedShowFix(peer.networkInstance(), peer.addrString)
	if refusal, operator := operatorErrorIn(cause); operator {
		fix = refusal.Fix()
	}
	message := report.FitMessage("an idle member of a dynamic group stays and keeps its place under max-peers: " +
		"bgp-rib did not say whether it still retains the paths of that peer (Graceful Restart). " +
		"Ze asks again after the next idle time. " + refusalText(cause))
	if !report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPRetentionUnanswered, peer.peerAddrLabel(), message, fix, retentionReportWindow) {
		return
	}
	peerLogger().Warn(message, "peer", peer.peerAddrLabel(),
		"code", codeDoctorBGPRetentionUnanswered, "fix", fix, "error", cause)
}
