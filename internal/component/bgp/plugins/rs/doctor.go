// Design: docs/architecture/doctor-and-health-checks.md -- runtime and post-config doctor checks for bgp-rs.
// Related: server.go -- Stage 1 DoctorChecks declaration, OnDoctorCheck wiring, and issuequeue lifecycle.
// Related: lifecycle_diagnostic.go -- existing bgp-rs-lifecycle runtime check.
// Related: register.go -- post-config bgp-rs-replay-store registration.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-rs.

package rs

import (
	"cmp"
	"net/netip"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/doctorcode"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// rsRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-rs
	// covering split failures, unannounced gates, unclaimed replay, owed
	// session-ready reports, and paused sources.
	rsRuntimeDoctorName = "bgp-rs-runtime"

	// rsReplayStoreCheckName names the post-config doctor check that reports
	// bgp-rs configured when bgp-adj-rib-in is absent from the plugin registry.
	rsReplayStoreCheckName = "bgp-rs-replay-store"

	// Shared codes registered by bgp-rib, bgp-rr, and the BGP reactor and
	// reported or logged by bgp-rs.
	codeDoctorBGPNLRIUnsplittable      = doctorcode.NLRIUnsplittable
	codeDoctorBGPRIBGateUnannounced    = doctorcode.RIBGateUnannounced
	codeDoctorBGPReplayUnclaimed       = doctorcode.ReplayUnclaimed
	codeDoctorBGPSessionReadyFailed    = doctorcode.SessionReadyFailed
	codeDoctorBGPForwardRefused        = doctorcode.ForwardRefused
	codeDoctorBGPValidationRelayFailed = doctorcode.ValidationRelayFailed
	codeDoctorBGPMalformedFromPeer     = doctorcode.MalformedFromPeer

	doctorSeverityWarning = "warning"

	fixShowDoctor     = "ze show doctor"
	fixShowPluginList = "ze show plugin list"
	fixShowBGPPeers   = "ze show bgp peer"
	fixConfigValidate = "ze config validate"

	adjRIBInPluginName = "bgp-adj-rib-in"
	rsUnknownPeerLabel = "unknown"

	// sourcePausedThreshold is the minimum pause/backpressure duration before
	// AC-23 reports a source peer: shorter bursts that drain are normal.
	sourcePausedThreshold = time.Second

	nlriSplitRaiseWindow        = time.Minute
	maxTrackedSplitFailurePeers = 4096
	maxTrackedSessionReadyRS    = 4096
)

// nlriSplitFailure records the last NLRI split failure and count for one
// route-server source peer until that peer resets or disconnects (AC-5).
type nlriSplitFailure struct {
	family    family.Family
	reason    string
	count     uint64
	lastRaise time.Time
}

// nlriSplitSample is one sorted split-failure entry for doctor output.
type nlriSplitSample struct {
	key     workerKey
	failure nlriSplitFailure
}

// sessionReadyKey identifies one destination session whose readiness report is owed.
type sessionReadyKey struct {
	owner   uint64
	session uint64
}

// sessionReadyFailure records a peer whose session-ready report is still owed (AC-18).
type sessionReadyFailure struct {
	peer          string
	initialReplay uint64
	reason        string
}

// sessionReadySample is one sorted owed session-ready finding for doctor output.
type sessionReadySample struct {
	key    sessionReadyKey
	record sessionReadyFailure
}

// pausedSourceSample is one sorted paused/backpressured source peer (AC-23).
type pausedSourceSample struct {
	key     workerKey
	elapsed time.Duration
}

// runtimeDoctorDeclaration declares the bgp-rs runtime doctor check.
func runtimeDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  rsRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPNLRIUnsplittable,
			codeDoctorBGPRIBGateUnannounced,
			codeDoctorBGPReplayUnclaimed,
			codeDoctorBGPSessionReadyFailed,
			codeDoctorBGPRSSourcePaused,
		},
	}
}

// rsDoctorDeclarations returns all Stage 1 runtime doctor checks declared by bgp-rs.
func rsDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{
		lifecycleDoctorDeclaration(),
		runtimeDoctorDeclaration(),
	}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-rs.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (rs *routeServer) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	switch name {
	case lifecycleDoctorName:
		return rs.lifecycleDoctorCheck(name)
	case rsRuntimeDoctorName:
		return rs.runtimeDoctorCheck(), nil
	default:
		return nil, opererr.New(
			"The route server has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-rs.",
			fixShowDoctor,
		)
	}
}

// fitReportText bounds s to maxBytes UTF-8 bytes so report-issue requests stay
// within the daemon's wire limits.
func fitReportText(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	const suffix = "..."
	if maxBytes <= len(suffix) {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + suffix
}

// peerDetailFix returns a concrete peer inspection command when peer is a valid
// IP address, or the peer list command otherwise.
func peerDetailFix(peer string) string {
	if _, err := netip.ParseAddr(peer); err == nil {
		var tb textbuf.Buffer
		return tb.Str("ze show bgp peer | limit ip ").Str(peer).Str(" | recursive").String()
	}
	return fixShowBGPPeers
}

// resetPeerFix returns the exact command that resets peer of network instance
// instance when peer is a valid IP address, or the route-server status command
// otherwise.
func resetPeerFix(instance, peer string) string {
	if _, err := netip.ParseAddr(peer); err == nil {
		return bgp.ResetPeerCommand(instance, peer)
	}
	return lifecycleDoctorFix
}

// compareWorkerKey orders worker keys deterministically for doctor rows.
func compareWorkerKey(a, b workerKey) int {
	if c := a.address.Compare(b.address); c != 0 {
		return c
	}
	if c := cmp.Compare(a.owner, b.owner); c != 0 {
		return c
	}
	return cmp.Compare(a.connectionID, b.connectionID)
}

// raiseTransientIssue enqueues a transient event on the daemon's report bus
// through rs.issues without blocking or acquiring route-server state locks.
func raiseTransientIssue(issues *issuequeue.Queue, severity rpc.ReportSeverity, code, subject, msg, fix string) error {
	if subject == "" {
		subject = rsPluginName
	}
	subject = fitReportText(subject, rpc.ReportSubjectMax)
	msg = fitReportText(msg, rpc.ReportMessageMax)
	fix = fitReportText(fix, rpc.ReportFixMax)
	onFail := func(cbErr error) {
		logger().Warn("bgp-rs: failed to report transient event to daemon",
			"code", diagnostic.CodeDoctorInternalDefect,
			"event-code", code, "subject", subject, "fix", fix, "error", cbErr)
	}
	if severity == rpc.ReportWarning {
		return issues.RaiseWarning(code, subject, msg, fix, onFail)
	}
	return issues.RaiseError(code, subject, msg, fix, onFail)
}

// recordNLRISplitFailure records one received NLRI split/framing failure for
// key and enqueues a rate-limited transient event under codeDoctorBGPNLRIUnsplittable (AC-5).
func (rs *routeServer) recordNLRISplitFailure(key workerKey, fam family.Family, reason string) {
	now := rs.now()
	var shouldRaise bool
	var count uint64
	rs.doctorMu.Lock()
	if rs.nlriSplitFailures == nil {
		rs.nlriSplitFailures = make(map[workerKey]*nlriSplitFailure)
	}
	rec := rs.nlriSplitFailures[key]
	if rec == nil {
		if len(rs.nlriSplitFailures) >= maxTrackedSplitFailurePeers {
			rs.nlriSplitOverflow++
			rs.doctorMu.Unlock()
			return
		}
		rec = &nlriSplitFailure{}
		rs.nlriSplitFailures[key] = rec
		shouldRaise = true
	} else if rec.family != fam || now.Sub(rec.lastRaise) >= nlriSplitRaiseWindow {
		shouldRaise = true
	}
	rec.count++
	rec.family = fam
	rec.reason = reason
	if shouldRaise {
		rec.lastRaise = now
	}
	count = rec.count
	rs.doctorMu.Unlock()

	if !shouldRaise {
		return
	}
	peerAddr := key.address.String()
	famStr := fam.String()
	fix := peerDetailFix(peerAddr)
	var subjBuf, msgBuf textbuf.Buffer
	subject := subjBuf.Str(peerAddr).Byte('/').Str(famStr).String()
	msg := msgBuf.Str("bgp-rs: failed to split or frame received NLRI for peer ").Str(peerAddr).
		Str(" family ").Str(famStr).Str(" (failures ").Uint(count).
		Str(", reason: ").Str(reason).
		Str("); affected routes are not tracked for peer-down withdrawal").String()
	_ = raiseTransientIssue(rs.issues, rpc.ReportError, codeDoctorBGPNLRIUnsplittable, subject, msg, fix)
}

// recordGateQueryFailure records that the FlowSpec gate-query could not be sent (AC-8).
func (rs *routeServer) recordGateQueryFailure(err error) {
	if err == nil {
		return
	}
	rs.doctorMu.Lock()
	rs.gateQueryErr = err.Error()
	rs.doctorMu.Unlock()
}

// clearGateQueryFailure clears any recorded FlowSpec gate-query failure.
func (rs *routeServer) clearGateQueryFailure() {
	rs.doctorMu.Lock()
	rs.gateQueryErr = ""
	rs.doctorMu.Unlock()
}

// recordReplayClaimFailure records that claiming adj-rib-in replay ownership
// failed or returned a non-done status (AC-14).
func (rs *routeServer) recordReplayClaimFailure(status string, err error) {
	var tb textbuf.Buffer
	if err != nil {
		tb.Err(err)
	} else {
		tb.Str("adj-rib-in replay claim returned status ").Quoted(status)
	}
	rs.doctorMu.Lock()
	rs.replayClaimErr = tb.String()
	rs.doctorMu.Unlock()
}

// clearReplayClaimFailure clears any recorded replay-claim failure.
func (rs *routeServer) clearReplayClaimFailure() {
	rs.doctorMu.Lock()
	rs.replayClaimErr = ""
	rs.doctorMu.Unlock()
}

// recordSessionReadyFailure records that target's session-ready report is still
// owed, logs under codeDoctorBGPSessionReadyFailed, and raises a recent event (AC-18).
// It stores nothing for a session that ended, because no DOWN is left to clear
// the record.
func (rs *routeServer) recordSessionReadyFailure(target rpc.ForwardTarget, initialReplay uint64, err error) {
	reason := "session-ready report was not delivered"
	if err != nil {
		reason = err.Error()
	}
	if rs.targetLive(target) {
		rs.storeSessionReadyFailure(target, initialReplay, reason)
	}

	fix := peerDetailFix(target.Destination)
	var tb textbuf.Buffer
	tb.Str("bgp-rs: session-ready report for peer ").Str(target.Destination).
		Str(" session ").Uint(initialReplay).
		Str(" was not delivered (").Str(reason).
		Str("); live forwards for this peer, and an End-of-RIB that is not sent yet, stay delayed behind the replay fence until it falls")
	msg := tb.String()
	reportErr := raiseTransientIssue(rs.issues, rpc.ReportError, codeDoctorBGPSessionReadyFailed, target.Destination, msg, fix)
	logger().Warn(msg,
		"code", codeDoctorBGPSessionReadyFailed,
		"peer", target.Destination,
		"session", initialReplay,
		"error", err,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// storeSessionReadyFailure stores the owed report of target and deletes it
// again if the session ended meanwhile. A DOWN marks the peer not up before it
// clears the record, so either that clear or this second look removes it.
func (rs *routeServer) storeSessionReadyFailure(target rpc.ForwardTarget, initialReplay uint64, reason string) {
	sKey := sessionReadyKey{owner: target.DestinationOwner, session: target.DestinationSession}
	rs.doctorMu.Lock()
	if rs.sessionReadyOwed == nil {
		rs.sessionReadyOwed = make(map[sessionReadyKey]sessionReadyFailure)
	}
	if _, exists := rs.sessionReadyOwed[sKey]; exists {
		rs.sessionReadyOwed[sKey] = sessionReadyFailure{peer: target.Destination, initialReplay: initialReplay, reason: reason}
	} else if len(rs.sessionReadyOwed) < maxTrackedSessionReadyRS {
		rs.sessionReadyOwed[sKey] = sessionReadyFailure{peer: target.Destination, initialReplay: initialReplay, reason: reason}
	} else {
		rs.sessionReadyOverflow++
	}
	rs.doctorMu.Unlock()
	if !rs.targetLive(target) {
		rs.clearSessionReadyFailure(target.DestinationOwner, target.DestinationSession)
	}
}

// clearSessionReadyFailure clears an owed session-ready report for (owner, session).
func (rs *routeServer) clearSessionReadyFailure(owner, session uint64) {
	sKey := sessionReadyKey{owner: owner, session: session}
	rs.doctorMu.Lock()
	delete(rs.sessionReadyOwed, sKey)
	if len(rs.sessionReadyOwed) == 0 {
		rs.sessionReadyOverflow = 0
	}
	rs.doctorMu.Unlock()
}

// clearPeerDoctorState removes per-peer runtime doctor records when key goes down.
func (rs *routeServer) clearPeerDoctorState(key workerKey, destinationSession uint64) {
	rs.doctorMu.Lock()
	delete(rs.nlriSplitFailures, key)
	if len(rs.nlriSplitFailures) == 0 {
		rs.nlriSplitOverflow = 0
	}
	if destinationSession == 0 {
		for sk := range rs.sessionReadyOwed {
			if sk.owner == key.owner {
				delete(rs.sessionReadyOwed, sk)
			}
		}
	} else {
		delete(rs.sessionReadyOwed, sessionReadyKey{owner: key.owner, session: destinationSession})
	}
	if len(rs.sessionReadyOwed) == 0 {
		rs.sessionReadyOverflow = 0
	}
	rs.doctorMu.Unlock()
}

// clearOwnerDoctorState removes all runtime doctor records belonging to owner.
func (rs *routeServer) clearOwnerDoctorState(owner uint64) {
	rs.doctorMu.Lock()
	for k := range rs.nlriSplitFailures {
		if k.owner == owner {
			delete(rs.nlriSplitFailures, k)
		}
	}
	if len(rs.nlriSplitFailures) == 0 {
		rs.nlriSplitOverflow = 0
	}
	for sk := range rs.sessionReadyOwed {
		if sk.owner == owner {
			delete(rs.sessionReadyOwed, sk)
		}
	}
	if len(rs.sessionReadyOwed) == 0 {
		rs.sessionReadyOverflow = 0
	}
	rs.doctorMu.Unlock()
}

// reportForwardRefused raises a transient error event when the BGP engine
// refuses a forward, release-cached, or peer-read-control call (AC-19).
func (rs *routeServer) reportForwardRefused(failure string, err error) error {
	var tb textbuf.Buffer
	tb.Str("bgp-rs: ").Str(failure)
	if err != nil {
		tb.Str(": ").Err(err)
	}
	return raiseTransientIssue(rs.issues, rpc.ReportError, codeDoctorBGPForwardRefused, rsPluginName, tb.String(), lifecycleDoctorFix)
}

// reportValidationRelayFailed logs and raises a recent event when a validation
// change cannot be relayed to a target peer (AC-20).
func (rs *routeServer) reportValidationRelayFailed(sourcePeer, targetAddr, prefix string, count int, err error) {
	fix := peerDetailFix(targetAddr)
	var tb textbuf.Buffer
	tb.Str("bgp-rs: validation change for ").Int(int64(count))
	if count == 1 {
		tb.Str(" route from source ")
	} else {
		tb.Str(" routes from source ")
	}
	tb.Str(sourcePeer).Str(" was not relayed to target ").Str(targetAddr)
	if prefix != "" {
		tb.Str(" (prefix ").Str(prefix).Byte(')')
	}
	if err != nil {
		tb.Str(": ").Err(err)
	}
	msg := tb.String()
	reportErr := raiseTransientIssue(rs.issues, rpc.ReportError, codeDoctorBGPValidationRelayFailed, targetAddr, msg, fix)
	if prefix != "" {
		logger().Error("validation replay failed",
			"code", codeDoctorBGPValidationRelayFailed,
			"source", sourcePeer,
			"target", targetAddr,
			"prefix", prefix,
			"count", count,
			"error", err,
			"fix", fix,
			issuequeue.Outcome(reportErr))
		return
	}
	logger().Error("FlowSpec validation replay failed",
		"code", codeDoctorBGPValidationRelayFailed,
		"source", sourcePeer,
		"target", targetAddr,
		"count", count,
		"error", err,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// reportFlowSpecOutOfOrder raises a transient event when FlowSpec validation
// rules are relayed before their UPDATE arrives or while the worker closes (AC-21).
func (rs *routeServer) reportFlowSpecOutOfOrder(sourcePeer string, count int, msgID, handledMsgID uint64) error {
	var tb textbuf.Buffer
	tb.Str("bgp-rs: ").Int(int64(count))
	if count == 1 {
		tb.Str(" FlowSpec rule from source peer ")
	} else {
		tb.Str(" FlowSpec rules from source peer ")
	}
	tb.Str(sourcePeer).Str(" relayed out of order before its UPDATE was forwarded (msg-id ").
		Uint(msgID).Str(", handled ").Uint(handledMsgID).Byte(')')
	return raiseTransientIssue(rs.issues, rpc.ReportWarning, codeDoctorBGPRSFlowSpecOutOfOrder, sourcePeer, tb.String(), lifecycleDoctorFix)
}

// heldDiscards counts the discarded UPDATEs of one source that no report named.
type heldDiscards struct {
	updates     uint64
	withdrawals uint64 // of updates
}

// discardReports bounds the discard reports of one source peer: a source whose
// UPDATEs all miss sends one report a window, not one per UPDATE. The log line
// and the raised event are bounded together. The zero value reports at once.
type discardReports struct {
	until      time.Time // end of the current window
	withdrawal bool      // the current window reported a withdrawal
	held       heldDiscards
}

// admit decides whether a discard at now is reported. When it is, held is what
// was held back since the last report, and a new window starts. A withdrawal is
// never held back behind a report of announcements alone, because only a
// withdrawal is an error.
func (d *discardReports) admit(now time.Time, withdraws bool) (held heldDiscards, due bool) {
	if now.Before(d.until) {
		escalates := withdraws && !d.withdrawal
		if !escalates {
			d.held.updates++
			if withdraws {
				d.held.withdrawals++
			}
			return heldDiscards{}, false
		}
	}
	held = d.held
	d.held = heldDiscards{}
	d.until = now.Add(rpc.ReportRaiseWindow)
	d.withdrawal = withdraws || held.withdrawals > 0
	return held, true
}

// admitDiscardReport asks the bound of source whether a discard is reported,
// and explains the missing target only when it is: the explanation names every
// peer. The worker of source keeps its actor until its UPDATEs settle. A discard
// with no actor has no bound to ask, so it is reported.
func (rs *routeServer) admitDiscardReport(source workerKey, withdraws bool) (held heldDiscards, reason string, due bool) {
	now := rs.now()
	rs.mu.Lock()
	defer rs.mu.Unlock()
	due = true
	if actor := rs.peers[source]; actor != nil {
		held, due = actor.discards.admit(now, withdraws)
	}
	if !due {
		return heldDiscards{}, "", false
	}
	return held, rs.explainNoTarget(), true
}

// reportForwardDiscarded logs and raises a recent event when an UPDATE forward
// is discarded because no destination matched. Discarded withdrawals raise an
// error event because clients may keep stale routes; discarded announcements
// raise a warning event (AC-22). held is what admitDiscardReport held back
// since the last report: a withdrawal in it makes this report an error too.
func (rs *routeServer) reportForwardDiscarded(sourcePeer string, owner, msgID uint64, reason string, hasWithdraw bool, held heldDiscards) {
	peerLabel := sourcePeer
	if peerLabel == "" {
		peerLabel = rsUnknownPeerLabel
	}
	staleRoutes := hasWithdraw || held.withdrawals > 0
	severity := rpc.ReportWarning
	if staleRoutes {
		severity = rpc.ReportError
	}
	kind := "announcement"
	if hasWithdraw {
		kind = "withdrawal"
	}
	var tb textbuf.Buffer
	tb.Str("bgp-rs: discarded forwarded ").Str(kind).Str(" from source peer ").Str(peerLabel).
		Str(" (message-id ").Uint(msgID).Byte(')')
	if held.updates > 0 {
		tb.Str(", and ").Uint(held.updates).Str(" more since the last report (withdrawals: ").Uint(held.withdrawals).Str("),")
	}
	tb.Str(" because no destination matched (").Str(reason).Byte(')')
	if staleRoutes {
		tb.Str("; clients may retain stale routes")
	}
	reportErr := raiseTransientIssue(rs.issues, severity, codeDoctorBGPRSForwardDiscarded, peerLabel, tb.String(), lifecycleDoctorFix)
	logger().Warn("forward matched no target",
		"code", codeDoctorBGPRSForwardDiscarded,
		"source-peer", sourcePeer,
		"peer-owner", owner,
		"message-id", msgID,
		"has-withdrawal", hasWithdraw,
		"held-back", held.updates,
		"held-back-withdrawals", held.withdrawals,
		"why", reason,
		"fix", lifecycleDoctorFix,
		issuequeue.Outcome(reportErr))
}

// reportWithdrawalUntracked logs and raises an error event when bgp-rs cannot
// update its withdrawal inventory for sourcePeer (AC-24).
func (rs *routeServer) reportWithdrawalUntracked(sourcePeer string, fam family.Family, reason string, msgID uint64) {
	peerLabel := sourcePeer
	if peerLabel == "" {
		peerLabel = rsUnknownPeerLabel
	}
	fix := resetPeerFix(rs.networkInstance, sourcePeer)
	var tb textbuf.Buffer
	tb.Str("bgp-rs: withdrawal inventory was not updated for source peer ").Str(bgp.PeerInInstance(rs.networkInstance, peerLabel))
	if fam.AFI != 0 || fam.SAFI != 0 {
		tb.Str(" family ").Str(fam.String())
	}
	if reason != "" {
		tb.Str(" (").Str(reason).Byte(')')
	}
	tb.Str("; clients may keep stale routes if this source disconnects")
	msg := tb.String()
	reportErr := raiseTransientIssue(rs.issues, rpc.ReportError, codeDoctorBGPWithdrawalUntracked, peerLabel, msg, fix)
	logger().Error("route server inventory not updated: NLRI records not extracted",
		"code", codeDoctorBGPWithdrawalUntracked,
		"source-peer", peerLabel,
		"message-id", msgID,
		"reason", reason,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// reportInternalDefect enqueues a doctor-internal-defect error event via rs.issues.
func (rs *routeServer) reportInternalDefect(subject, msg string) error {
	return raiseTransientIssue(rs.issues, rpc.ReportError, diagnostic.CodeDoctorInternalDefect, subject, msg, lifecycleDoctorFix)
}

// runtimeDoctorCheck reports live bgp-rs runtime health findings
// (AC-5, AC-8, AC-14, AC-18, AC-23). Safe for concurrent use; reads in-memory
// state only and makes no engine RPCs.
func (rs *routeServer) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return slices.Concat(
		rs.nlriSplitDiagnostics(),
		rs.gateAndClaimDiagnostics(),
		rs.sessionReadyDiagnostics(),
		rs.sourcePausedDiagnostics(),
	)
}

func (rs *routeServer) instanceLabelPrefix() string {
	if rs.networkInstance == "" {
		return ""
	}
	return "network instance " + rs.networkInstance + " "
}

func (rs *routeServer) peerDetailFixForInstance(peer string) string {
	if rs.networkInstance != "" {
		if _, err := netip.ParseAddr(peer); err == nil {
			var tb textbuf.Buffer
			return tb.Str("ze show network instance ").Str(rs.networkInstance).Str(" bgp peer | limit ip ").Str(peer).Str(" | recursive").String()
		}
	}
	return peerDetailFix(peer)
}

func (rs *routeServer) nlriSplitDiagnostics() []rpc.DoctorCheckDiagnostic {
	rs.doctorMu.Lock()
	overflow := rs.nlriSplitOverflow
	samples := make([]nlriSplitSample, 0, len(rs.nlriSplitFailures))
	for k, rec := range rs.nlriSplitFailures {
		if rec == nil {
			continue
		}
		if rec.count == 0 {
			continue
		}
		samples = append(samples, nlriSplitSample{key: k, failure: *rec})
	}
	rs.doctorMu.Unlock()

	if len(samples) == 0 {
		if overflow == 0 {
			return nil
		}
	}
	slices.SortFunc(samples, func(a, b nlriSplitSample) int {
		return compareWorkerKey(a.key, b.key)
	})
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(samples)+1)
	instPrefix := rs.instanceLabelPrefix()
	var tb textbuf.Buffer
	for _, s := range samples {
		peerAddr := s.key.address.String()
		tb.Reset().Str("bgp-rs ").Str(instPrefix).Str("could not split or frame ").Uint(s.failure.count)
		if s.failure.count == 1 {
			tb.Str(" received NLRI from peer ")
		} else {
			tb.Str(" received NLRIs from peer ")
		}
		tb.Str(peerAddr).Str(" for family ").Str(s.failure.family.String()).
			Str(" (last error: ").Str(s.failure.reason).
			Str("); affected routes are not tracked in the withdrawal inventory until the peer resets.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPNLRIUnsplittable,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      rs.peerDetailFixForInstance(peerAddr),
		})
	}
	if overflow > 0 {
		tb.Reset().Str(instPrefix).Uint(overflow).Str(" additional received NLRI split failures occurred on route-server peers beyond the ").
			Int(maxTrackedSplitFailurePeers).Str("-peer tracking cap.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPNLRIUnsplittable,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowBGPPeers,
		})
	}
	return findings
}

func (rs *routeServer) gateAndClaimDiagnostics() []rpc.DoctorCheckDiagnostic {
	rs.doctorMu.Lock()
	gateErr := rs.gateQueryErr
	claimErr := rs.replayClaimErr
	rs.doctorMu.Unlock()

	var findings []rpc.DoctorCheckDiagnostic
	instPrefix := rs.instanceLabelPrefix()
	var tb textbuf.Buffer
	if gateErr != "" {
		tb.Reset().Str("bgp-rs ").Str(instPrefix).Str("could not send flowspec-gate query (").Str(gateErr).
			Str("); bgp-rs lacks the FlowSpec gate and replays no FlowSpec rules until bgp-rib announces it.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRIBGateUnannounced,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      lifecycleDoctorFix,
		})
	}
	if claimErr != "" {
		tb.Reset().Str("bgp-rs ").Str(instPrefix).Str("could not claim peer-up replay ownership from bgp-adj-rib-in via request bgp adj-rib-in claim-replay (").
			Str(claimErr).Str("); peer-up routes may be announced twice.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPReplayUnclaimed,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      lifecycleDoctorFix,
		})
	}
	return findings
}

func (rs *routeServer) sessionReadyDiagnostics() []rpc.DoctorCheckDiagnostic {
	rs.doctorMu.Lock()
	overflow := rs.sessionReadyOverflow
	samples := make([]sessionReadySample, 0, len(rs.sessionReadyOwed))
	for k, rec := range rs.sessionReadyOwed {
		samples = append(samples, sessionReadySample{key: k, record: rec})
	}
	rs.doctorMu.Unlock()

	if len(samples) == 0 {
		if overflow == 0 {
			return nil
		}
	}
	slices.SortFunc(samples, func(a, b sessionReadySample) int {
		if c := comparePeerAddress(a.record.peer, b.record.peer); c != 0 {
			return c
		}
		if c := cmp.Compare(a.key.owner, b.key.owner); c != 0 {
			return c
		}
		return cmp.Compare(a.key.session, b.key.session)
	})
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(samples)+1)
	instPrefix := rs.instanceLabelPrefix()
	var tb textbuf.Buffer
	for _, s := range samples {
		tb.Reset().Str("bgp-rs ").Str(instPrefix).Str("session-ready report for peer ").Str(s.record.peer).
			Str(" session ").Uint(s.record.initialReplay).
			Str(" is still owed")
		if s.record.reason != "" {
			tb.Str(" (").Str(s.record.reason).Byte(')')
		}
		tb.Str("; live forwards for this peer, and an End-of-RIB that is not sent yet, stay delayed behind the replay fence until it falls.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPSessionReadyFailed,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      rs.peerDetailFixForInstance(s.record.peer),
		})
	}
	if overflow > 0 {
		tb.Reset().Str(instPrefix).Uint(overflow).Str(" additional route-server peers beyond the ").Int(maxTrackedSessionReadyRS).
			Str("-peer tracking cap still owe a session-ready report, delaying their live forwards behind replay.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPSessionReadyFailed,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowBGPPeers,
		})
	}
	return findings
}

// sourcePausedDiagnostics reports sources held in routeServer.pausedPeers or
// workerPool.inBackpressure for at least sourcePausedThreshold (1 s). It NEVER
// reads workerPool.backpressure, which BackpressureDetected clears on read (AC-23).
func (rs *routeServer) sourcePausedDiagnostics() []rpc.DoctorCheckDiagnostic {
	now := rs.now()
	pausedAt := make(map[workerKey]time.Time)

	rs.mu.RLock()
	for key, paused := range rs.pausedPeers {
		if !paused {
			continue
		}
		if since, ok := rs.pausedSince[key]; ok && !since.IsZero() {
			pausedAt[key] = since
		}
	}
	rs.mu.RUnlock()

	if rs.workers != nil {
		rs.workers.inBackpressure.Range(func(k, v any) bool {
			key, ok := k.(workerKey)
			if !ok {
				return true
			}
			since, ok := v.(time.Time)
			if !ok {
				return true
			}
			if since.IsZero() {
				return true
			}
			if existing, present := pausedAt[key]; !present || since.Before(existing) {
				pausedAt[key] = since
			}
			return true
		})
	}

	if len(pausedAt) == 0 {
		return nil
	}
	samples := make([]pausedSourceSample, 0, len(pausedAt))
	for key, since := range pausedAt {
		elapsed := now.Sub(since)
		if elapsed < sourcePausedThreshold {
			continue
		}
		samples = append(samples, pausedSourceSample{key: key, elapsed: elapsed})
	}
	if len(samples) == 0 {
		return nil
	}
	slices.SortFunc(samples, func(a, b pausedSourceSample) int {
		return compareWorkerKey(a.key, b.key)
	})
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(samples))
	instPrefix := rs.instanceLabelPrefix()
	var tb textbuf.Buffer
	for _, s := range samples {
		tb.Reset().Str("Route-server ").Str(instPrefix).Str("source peer ").Str(s.key.address.String()).
			Str(" has been paused under worker backpressure for ").
			Str(s.elapsed.Truncate(time.Millisecond).String()).
			Str("; forwarding of its updates to other clients is delayed.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRSSourcePaused,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      lifecycleDoctorFix,
		})
	}
	return findings
}

// --- Post-config check: bgp-rs-replay-store (AC-15) ---

// checkRSReplayStore reports a warning when bgp-rs is configured and
// bgp-adj-rib-in is not registered in the plugin registry (AC-15).
func checkRSReplayStore(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	return checkRSReplayStoreWith(ctx, registry.Has)
}

func checkRSReplayStoreWith(ctx registry.DoctorCheckContext, hasPlugin func(string) bool) []rpc.DoctorCheckDiagnostic {
	// refuse-by-default: guards registry.DoctorCheckDef -- no config tree means no bgp-rs configuration to inspect.
	if ctx.Tree == nil {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPRSReplayStoreAbsent,
			Severity: doctorSeverityWarning,
			Message:  "bgp-rs: could not check replay-store availability because the doctor runner passed an unexpected config tree type.",
			Fix:      fixConfigValidate,
		}}
	}
	if tree == nil {
		return nil
	}
	if hasPlugin(adjRIBInPluginName) {
		return nil
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPRSReplayStoreAbsent,
			Severity: doctorSeverityWarning,
			Message: textbuf.New().
				Str("bgp-rs: could not check replay-store availability because the YANG schema could not be loaded: ").
				Err(err).Byte('.').String(),
			Fix: fixConfigValidate,
		}}
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)
	if !isRouteServerConfigured(clone) {
		return nil
	}
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorBGPRSReplayStoreAbsent,
		Severity: doctorSeverityWarning,
		Message: "bgp-rs is configured without bgp-adj-rib-in registered in the plugin registry, " +
			"so a newly connected route-server client gets no existing unicast routes on peer-up and only receives FlowSpec routes.",
		Fix: fixShowPluginList,
	}}
}

// isRouteServerConfigured reports whether tree configures bgp-rs explicitly via
// a bus endpoint, via bgp > route-server, or via a peer whose effective
// rs-client is true in either top-level bgp or any network/instance/*/bgp.
func isRouteServerConfigured(tree *config.Tree) bool {
	if plugins, err := config.ExtractPluginsFromTree(tree); err == nil {
		for i := range plugins {
			if plugins[i].CompiledIdentity() == rsPluginName {
				return true
			}
		}
	}
	for _, block := range config.BGPBlocks(tree) {
		if block.Tree == nil {
			continue
		}
		if block.Tree.GetContainer("route-server") != nil {
			return true
		}
		bgpMap := block.Tree.ToPluginMap()
		foundClient := false
		configjson.ForEachPeer(bgpMap, func(_ string, peerMap, groupMap map[string]any, _ configjson.PeerOrigin) {
			if foundClient {
				return
			}
			foundClient = effectiveRSClient(peerMap, groupMap)
		})
		if foundClient {
			return true
		}
	}
	return false
}
