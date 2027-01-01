// Design: docs/architecture/doctor-and-health-checks.md -- runtime health doctor check for bgp-rib.
// Related: rib.go -- Stage 1 DoctorChecks declaration and issuequeue lifecycle.
// Related: rib_next_hop_doctor.go -- OnDoctorCheck dispatch and bounded exclusion tracker.
// Related: doctor_codes.go -- doctor diagnostic code constants owned by bgp-rib.

package rib

import (
	"cmp"
	"net/netip"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// runtimeHealthDoctorName names the Stage 1 runtime doctor check covering
	// general bgp-rib runtime state (unstorable families, NLRI split failures,
	// unannounced gates, best-change tracker overflow, next-hop-self exclusions,
	// and owed session-ready reports).
	runtimeHealthDoctorName = "bgp-rib-runtime-health"

	doctorSeverityError = "error"

	fixUnstorableFamily  = "ze show plugin list"
	fixShowErrors        = "ze show errors"
	fixShowBGPRIB        = "ze show rib bgp"
	fixShowBGPPeers      = "ze show bgp peer"
	fixShowBGPPeerPrefix = "ze show bgp peer | limit ip "

	maxTrackedSplitFailurePeers = 4096
	maxTrackedSessionReadyPeers = 4096
	nlriSplitRaiseWindow        = time.Minute

	nlriOpAnnounce              = "announce"
	nlriOpWithdrawal            = "withdrawal"
	unknownPeerLabel            = "unknown"
	forwardOpUpdateRoute        = "update-route"
	forwardOpDispatchPeerAction = "dispatch peer-action"
)

// nlriSplitFailure records the latest NLRI split error observed for one peer.
type nlriSplitFailure struct {
	family    family.Family
	operation string
	errText   string
	count     uint64
	lastRaise time.Time
}

// nlriSplitSnapshot is one peer's sorted split-failure entry for doctor output.
type nlriSplitSnapshot struct {
	peer      string
	family    family.Family
	operation string
	errText   string
	count     uint64
}

// nlriSplitTracker records per-peer active NLRI split failures until the peer
// disconnects or resets. Memory is bounded by maxTrackedSplitFailurePeers.
//
// Concurrency: safe for concurrent use. mu is a leaf mutex and NEVER acquires
// peerMu, shard locks, or performs blocking RPCs.
type nlriSplitTracker struct {
	mu       sync.Mutex
	peers    map[string]nlriSplitFailure
	overflow uint64
}

func (t *nlriSplitTracker) note(peer string, fam family.Family, operation string, err error, now time.Time) (count uint64, shouldRaise bool) {
	if peer == "" {
		peer = unknownPeerLabel
	}
	errText := ""
	if err != nil {
		errText = err.Error()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.peers == nil {
		t.peers = make(map[string]nlriSplitFailure)
	}
	entry, exists := t.peers[peer]
	if !exists {
		if len(t.peers) >= maxTrackedSplitFailurePeers {
			t.overflow++
			return t.overflow, false
		}
	}
	entry.count++
	familyChanged := exists && entry.family != fam
	entry.family = fam
	entry.operation = operation
	entry.errText = errText
	if !exists || familyChanged || now.Sub(entry.lastRaise) >= nlriSplitRaiseWindow {
		entry.lastRaise = now
		shouldRaise = true
	}
	t.peers[peer] = entry
	return entry.count, shouldRaise
}

func (t *nlriSplitTracker) clearPeer(peer string) {
	if peer == "" {
		return
	}
	t.mu.Lock()
	delete(t.peers, peer)
	if len(t.peers) == 0 {
		t.overflow = 0
	}
	t.mu.Unlock()
}

func (t *nlriSplitTracker) snapshot() ([]nlriSplitSnapshot, uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.peers) == 0 {
		if t.overflow == 0 {
			return nil, 0
		}
	}
	out := make([]nlriSplitSnapshot, 0, len(t.peers))
	for peer, f := range t.peers {
		out = append(out, nlriSplitSnapshot{
			peer:      peer,
			family:    f.family,
			operation: f.operation,
			errText:   f.errText,
			count:     f.count,
		})
	}
	slices.SortFunc(out, func(a, b nlriSplitSnapshot) int {
		return cmp.Compare(a.peer, b.peer)
	})
	return out, t.overflow
}

// gateAnnounceState records active gate announcement and gate-query delivery
// failures so runtimeHealthDoctorCheck reports them until a later attempt
// succeeds.
//
// Concurrency: safe for concurrent use. mu is a leaf mutex.
type gateAnnounceState struct {
	mu              sync.Mutex
	flowSpecGateErr string
	gateQueryErr    string
}

func (g *gateAnnounceState) setFlowSpecGateErr(errText string) {
	g.mu.Lock()
	g.flowSpecGateErr = errText
	g.mu.Unlock()
}

func (g *gateAnnounceState) setGateQueryErr(errText string) {
	g.mu.Lock()
	g.gateQueryErr = errText
	g.mu.Unlock()
}

func (g *gateAnnounceState) snapshot() (flowSpecGateErr, gateQueryErr string) {
	g.mu.Lock()
	flowSpecGateErr = g.flowSpecGateErr
	gateQueryErr = g.gateQueryErr
	g.mu.Unlock()
	return flowSpecGateErr, gateQueryErr
}

// sessionReadyFailure records a peer whose session-ready report was not
// delivered, leaving its live forwards fenced behind replay.
type sessionReadyFailure struct {
	session uint64
	reason  string
}

// sessionReadySnapshot is one peer's sorted owed session-ready entry.
type sessionReadySnapshot struct {
	peer    string
	session uint64
	reason  string
}

// sessionReadyTracker holds peers whose session-ready report is still owed.
// Memory is bounded by maxTrackedSessionReadyPeers.
//
// Concurrency: safe for concurrent use. mu is a leaf mutex.
type sessionReadyTracker struct {
	mu       sync.Mutex
	owed     map[string]sessionReadyFailure
	overflow uint64
}

func (t *sessionReadyTracker) record(peer string, session uint64, reason string) {
	if peer == "" {
		peer = unknownPeerLabel
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.owed == nil {
		t.owed = make(map[string]sessionReadyFailure)
	}
	if _, exists := t.owed[peer]; !exists {
		if len(t.owed) >= maxTrackedSessionReadyPeers {
			t.overflow++
			return
		}
	}
	t.owed[peer] = sessionReadyFailure{session: session, reason: reason}
}

func (t *sessionReadyTracker) clearPeer(peer string) {
	if peer == "" {
		return
	}
	t.mu.Lock()
	delete(t.owed, peer)
	if len(t.owed) == 0 {
		t.overflow = 0
	}
	t.mu.Unlock()
}

func (t *sessionReadyTracker) snapshot() ([]sessionReadySnapshot, uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.owed) == 0 {
		if t.overflow == 0 {
			return nil, 0
		}
	}
	out := make([]sessionReadySnapshot, 0, len(t.owed))
	for peer, f := range t.owed {
		out = append(out, sessionReadySnapshot{
			peer:    peer,
			session: f.session,
			reason:  f.reason,
		})
	}
	slices.SortFunc(out, func(a, b sessionReadySnapshot) int {
		return cmp.Compare(a.peer, b.peer)
	})
	return out, t.overflow
}

// runtimeHealthDoctorDeclaration declares the bgp-rib runtime health check.
func runtimeHealthDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  runtimeHealthDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPFamilyUnstorable,
			codeDoctorBGPNLRIUnsplittable,
			codeDoctorBGPRIBGateUnannounced,
			codeDoctorBGPBestChangeUntracked,
			codeDoctorBGPNextHopSelfExcluded,
			codeDoctorBGPSessionReadyFailed,
			codeDoctorBGPRIBTableFull,
			codeDoctorBGPRIBLongRead,
		},
	}
}

// ribDoctorDeclarations returns all Stage 1 runtime doctor checks declared by bgp-rib.
func ribDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{
		advertiseDoctorDeclaration(),
		unresolvedNextHopDoctorDeclaration(),
		unresolvedSRv6SIDDoctorDeclaration(),
		nextHopMetricsDoctorDeclaration(),
		receivedDropDoctorDeclaration(),
		runtimeHealthDoctorDeclaration(),
		aggregateSuppressedDoctorDeclaration(),
		l3vpnLabelDoctorCheckDecl(),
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
		return tb.Str(fixShowBGPPeerPrefix).Str(peer).String()
	}
	return fixShowBGPPeers
}

// raiseTransientIssue enqueues a transient error event on the daemon's report
// bus via issues without blocking the caller or acquiring RIB locks.
func raiseTransientIssue(issues *issuequeue.Queue, code, subject, msg, fix string) error {
	if subject == "" {
		subject = pluginName
	}
	subject = fitReportText(subject, rpc.ReportSubjectMax)
	msg = fitReportText(msg, rpc.ReportMessageMax)
	fix = fitReportText(fix, rpc.ReportFixMax)
	return issues.RaiseError(code, subject, msg, fix, func(cbErr error) {
		logger().Warn("bgp-rib: failed to report transient event to daemon",
			"code", diagnostic.CodeDoctorInternalDefect, "event-code", code, "subject", subject, "fix", fix, "error", cbErr)
	})
}

func (r *RIBManager) reportInternalDefect(subject, detail string, err error) {
	if r == nil {
		return
	}
	var tb textbuf.Buffer
	tb.Str("bgp-rib: ").Str(detail)
	if err != nil {
		tb.Str(": ").Err(err)
	}
	_ = raiseTransientIssue(r.issues, diagnostic.CodeDoctorInternalDefect, subject, tb.String(), fixShowErrors)
}

// noteNLRISplitFailure records a received NLRI split failure for peer, logs it
// under codeDoctorBGPNLRIUnsplittable, and enqueues a rate-limited transient
// event via issuequeue. Safe for concurrent use and safe while holding peerMu.
func (r *RIBManager) noteNLRISplitFailure(peer string, fam family.Family, operation string, err error, parsed int) {
	count, shouldRaise := r.nlriSplitFailures.note(peer, fam, operation, err, time.Now())
	famStr := fam.String()
	fix := peerDetailFix(peer)
	var msgBuf textbuf.Buffer
	msgBuf.Str("bgp-rib: failed to split received ").Str(operation).
		Str(" NLRI section for peer ").Str(peer).
		Str(" family ").Str(famStr).
		Str(" (parsed ").Int(int64(parsed)).Str(" before error): ").Err(err).
		Str("; routes after the malformed NLRI were not stored")
	msg := msgBuf.String()

	if shouldRaise {
		var subjBuf textbuf.Buffer
		subject := subjBuf.Str(peer).Byte('/').Str(famStr).String()
		reportErr := raiseTransientIssue(r.issues, codeDoctorBGPNLRIUnsplittable, subject, msg, fix)
		logger().Warn(msg,
			"code", codeDoctorBGPNLRIUnsplittable,
			"peer", peer,
			"family", famStr,
			"operation", operation,
			"parsed", parsed,
			"failures", count,
			"error", err,
			"fix", fix,
			issuequeue.Outcome(reportErr))
		return
	}
	logger().Warn(msg,
		"code", codeDoctorBGPNLRIUnsplittable,
		"peer", peer,
		"family", famStr,
		"operation", operation,
		"parsed", parsed,
		"failures", count,
		"error", err,
		"fix", fix)
}

// reportEventNotEmitted logs and raises a transient event when bgp-rib cannot
// emit a best-change, FlowSpec, validation, or replay event (or publishes a
// best-change without its attribute set). Safe while holding RIB locks.
func (r *RIBManager) reportEventNotEmitted(eventType, consumers, detail string, err error, extraAttrs ...any) {
	reportEventNotEmittedWithIssues(r.issues, eventType, consumers, detail, err, extraAttrs...)
}

func reportEventNotEmittedWithIssues(issues *issuequeue.Queue, eventType, consumers, detail string, err error, extraAttrs ...any) {
	var msgBuf textbuf.Buffer
	msgBuf.Str("bgp-rib: ").Str(eventType).Str(" event not emitted (").Str(detail).Str("): ").Err(err).
		Str("; ").Str(consumers).Str(" may diverge from the RIB")
	msg := msgBuf.String()
	reportErr := raiseTransientIssue(issues, codeDoctorBGPRIBEventNotEmitted, eventType, msg, fixShowErrors)
	log := logger()
	if len(extraAttrs) > 0 {
		log = log.With(extraAttrs...)
	}
	log.Warn(msg,
		"code", codeDoctorBGPRIBEventNotEmitted,
		"event-type", eventType,
		"consumers", consumers,
		"error", err,
		"fix", fixShowErrors,
		issuequeue.Outcome(reportErr))
}

// reportInjectNoSession logs and raises a transient event when a route is
// injected with an IPv6 next hop for a peer that has no active session or
// negotiated encoding context.
func (r *RIBManager) reportInjectNoSession(peer netip.Addr, reason string, contextID bgpctx.ContextID) {
	peerStr := peer.String()
	fix := peerDetailFix(peerStr)
	var msgBuf textbuf.Buffer
	msgBuf.Str("bgp-rib: route injected for peer ").Str(peerStr).
		Str(" accepted IPv6 next-hop without RFC 8950 extended-next-hop check because ").Str(reason)
	msg := msgBuf.String()
	reportErr := raiseTransientIssue(r.issues, codeDoctorBGPInjectNoSession, peerStr, msg, fix)
	if contextID != 0 {
		logger().Warn(msg,
			"code", codeDoctorBGPInjectNoSession,
			"peer", peer,
			"context-id", contextID,
			"fix", fix,
			issuequeue.Outcome(reportErr))
		return
	}
	logger().Warn(msg,
		"code", codeDoctorBGPInjectNoSession,
		"peer", peer,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// recordSessionReadyFailure records an undelivered session-ready report for
// peerAddr, logs under codeDoctorBGPSessionReadyFailed, and raises a transient
// event via issuequeue.
func (r *RIBManager) recordSessionReadyFailure(peerAddr string, session uint64, status string, err error) {
	reason := "engine returned error status"
	if err != nil {
		reason = err.Error()
	} else if status != "" {
		reason = "engine returned status " + status
	}
	r.sessionReadyFailures.record(peerAddr, session, reason)
	fix := peerDetailFix(peerAddr)
	var msgBuf textbuf.Buffer
	msgBuf.Str("bgp-rib: session-ready report for peer ").Str(peerAddr).
		Str(" session ").Uint(session).
		Str(" was not delivered (").Str(reason).
		Str("); the End-of-RIB and the live forwards for this peer are delayed until the replay fence falls, 150 seconds after the last progress")
	msg := msgBuf.String()
	reportErr := raiseTransientIssue(r.issues, codeDoctorBGPSessionReadyFailed, peerAddr, msg, fix)
	logger().Warn(msg,
		"code", codeDoctorBGPSessionReadyFailed,
		"peer", peerAddr,
		"session", session,
		"status", status,
		"error", err,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// clearSessionReadyFailure clears any owed session-ready failure for peerAddr.
func (r *RIBManager) clearSessionReadyFailure(peerAddr string) {
	r.sessionReadyFailures.clearPeer(peerAddr)
}

// reportForwardRefused logs and raises a transient event when the BGP engine
// refuses an update-route or dispatch peer-action request.
func (r *RIBManager) reportForwardRefused(op, peerSelector, action string, err error) {
	fix := peerDetailFix(peerSelector)
	peerLabel := peerSelector
	if peerLabel == "" {
		peerLabel = unknownPeerLabel
	}
	var msgBuf textbuf.Buffer
	msgBuf.Str("bgp-rib: ").Str(op).Str(" failed (BGP engine refused)")
	if action != "" {
		msgBuf.Str(" (").Str(action).Byte(')')
	}
	msgBuf.Str(" for destination peer ").Str(peerLabel).Str(": ").Err(err)
	msg := msgBuf.String()
	reportErr := raiseTransientIssue(r.issues, codeDoctorBGPForwardRefused, peerLabel, msg, fix)
	if action != "" {
		logger().Warn(msg,
			"code", codeDoctorBGPForwardRefused,
			"operation", op,
			"peer", peerSelector,
			"action", action,
			"error", err,
			"fix", fix,
			issuequeue.Outcome(reportErr))
		return
	}
	logger().Warn(msg,
		"code", codeDoctorBGPForwardRefused,
		"operation", op,
		"peer", peerSelector,
		"error", err,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// reportRecoveryDestinationUntracked logs and raises a transient issue when
// ADD-PATH source-DOWN recovery queries a destination that has never delivered
// sent-route events to bgp-rib. Safe while holding peerMu.
func (r *RIBManager) reportRecoveryDestinationUntracked(dest netip.Addr, destOwner uint64, fam family.Family, keyCount int) {
	destStr := unknownPeerLabel
	if dest.IsValid() {
		destStr = dest.String()
	}
	fix := peerDetailFix(destStr)
	famStr := fam.String()
	var msgBuf textbuf.Buffer
	msgBuf.Str("bgp-rib: source-DOWN ADD-PATH recovery for destination ").Str(destStr).
		Str(" family ").Str(famStr).
		Str(" found no sent-route inventory (").Int(int64(keyCount)).
		Str(" key(s)); destination is not attached to bgp-rib so ADD-PATH withdrawals cannot be named and stale routes may remain until the peer resets")
	msg := msgBuf.String()
	var subjBuf textbuf.Buffer
	subject := subjBuf.Str(destStr).Byte('/').Str(famStr).String()
	reportErr := raiseTransientIssue(r.issues, codeDoctorBGPRecoveryDestinationUntracked, subject, msg, fix)
	logger().Warn(msg,
		"code", codeDoctorBGPRecoveryDestinationUntracked,
		"destination", destStr,
		"destination-owner", destOwner,
		"family", famStr,
		"keys", keyCount,
		"fix", fix,
		issuequeue.Outcome(reportErr))
}

// runtimeHealthDoctorCheck reports live bgp-rib runtime health findings.
// Safe for concurrent use; reads in-memory state and makes no engine RPCs.
func (r *RIBManager) runtimeHealthDoctorCheck() []rpc.DoctorCheckDiagnostic {
	return slices.Concat(
		r.unstorableFamilyDiagnostics(),
		r.nlriSplitDiagnostics(),
		r.gateUnannouncedDiagnostics(),
		r.bestChangeUntrackedDiagnostics(),
		r.nextHopSelfExcludedDiagnostics(),
		r.sessionReadyFailedDiagnostics(),
		r.refusedRouteDiagnostics(),
		r.refusedInjectedDiagnostics(),
		r.sentRefusedDiagnostics(),
		r.longReadDiagnostics(),
	)
}

func (r *RIBManager) unstorableFamilyDiagnostics() []rpc.DoctorCheckDiagnostic {
	var keys []unstorableFamilyKey
	r.unstorableFamilies.Range(func(k, _ any) bool {
		if key, ok := k.(unstorableFamilyKey); ok {
			keys = append(keys, key)
		}
		return true
	})
	if len(keys) == 0 {
		return nil
	}
	slices.SortFunc(keys, func(a, b unstorableFamilyKey) int {
		if c := cmp.Compare(a.peer, b.peer); c != 0 {
			return c
		}
		return cmp.Compare(a.family.String(), b.family.String())
	})
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(keys))
	for _, key := range keys {
		var tb textbuf.Buffer
		tb.Str("BGP peer ").Str(key.peer).Str(" negotiated address family ").Str(key.family.String()).
			Str(", which has no registered NLRI splitter, so routes for this family are not stored, selected, shown, or re-sent; load the plugin that provides the family's NLRI codec or remove the family from the peer configuration.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPFamilyUnstorable,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixUnstorableFamily,
		})
	}
	return findings
}

func (r *RIBManager) nlriSplitDiagnostics() []rpc.DoctorCheckDiagnostic {
	entries, overflow := r.nlriSplitFailures.snapshot()
	if len(entries) == 0 {
		if overflow == 0 {
			return nil
		}
	}
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(entries)+1)
	for _, e := range entries {
		var tb textbuf.Buffer
		tb.Str("BGP peer ").Str(e.peer).Str(" had ").Uint(e.count)
		if e.count == 1 {
			tb.Str(" received NLRI split failure")
		} else {
			tb.Str(" received NLRI split failures")
		}
		tb.Str(" (last ").Str(e.operation).Str(" in family ").Str(e.family.String())
		if e.errText != "" {
			tb.Str(": ").Str(e.errText)
		}
		tb.Str("), so routes after the malformed NLRI were not stored until the peer resets.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPNLRIUnsplittable,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      peerDetailFix(e.peer),
		})
	}
	if overflow > 0 {
		var tb textbuf.Buffer
		tb.Uint(overflow).Str(" additional received NLRI split failures occurred on peers beyond the ").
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

func (r *RIBManager) gateUnannouncedDiagnostics() []rpc.DoctorCheckDiagnostic {
	flowSpecErr, gateQueryErr := r.gateState.snapshot()
	if flowSpecErr == "" {
		if gateQueryErr == "" {
			return nil
		}
	}
	fix := r.advertiseRepair()
	var findings []rpc.DoctorCheckDiagnostic
	if flowSpecErr != "" {
		var tb textbuf.Buffer
		tb.Str("The BGP RIB FlowSpec gate was not announced (").Str(flowSpecErr).
			Str("), so remote readers (bgp-rr, bgp-rs, bgp-adj-rib-in, and the forwarding path) lack the gate and will not forward or replay FlowSpec rules.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRIBGateUnannounced,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fix,
		})
	}
	if gateQueryErr != "" {
		var tb textbuf.Buffer
		tb.Str("The BGP RIB validation gate-query was not sent (").Str(gateQueryErr).
			Str("), so bgp-rib lacks any validation gate enabled by bgp-adj-rib-in before it subscribed.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRIBGateUnannounced,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fix,
		})
	}
	return findings
}

func (r *RIBManager) bestChangeUntrackedDiagnostics() []rpc.DoctorCheckDiagnostic {
	tables := r.bestPathInterner.overflowedTables()
	if len(tables) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("The BGP RIB best-change previous-state interner reached capacity (").Int(internerCap).
		Str(") for table")
	if len(tables) > 1 {
		tb.Byte('s')
	}
	tb.Str(": ")
	for i, name := range tables {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(name)
	}
	tb.Str("; subsequent best-path changes cannot be tracked accurately for downstream consumers until bgp-rib restarts.")
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorBGPBestChangeUntracked,
		Severity: doctorSeverityError,
		Message:  tb.String(),
		Fix:      r.advertiseRepair(),
	}}
}

func (r *RIBManager) nextHopSelfExcludedDiagnostics() []rpc.DoctorCheckDiagnostic {
	peers, overflowOther := r.selfExcludedNextHops.snapshotByPeer()
	if len(peers) == 0 {
		if overflowOther == 0 {
			return nil
		}
	}
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(peers)+1)
	for _, p := range peers {
		var tb textbuf.Buffer
		tb.Str("BGP peer ").Str(p.peerAddr).Str(" has ").Int(int64(p.count))
		if p.count == 1 {
			tb.Str(" prefix excluded from best-path selection")
		} else {
			tb.Str(" prefixes excluded from best-path selection")
		}
		tb.Str(" because its NEXT_HOP is this router's own address")
		if len(p.nextHops) > 0 {
			tb.Str(" (")
			for i, nh := range p.nextHops {
				if i > 0 {
					tb.Str(", ")
				}
				tb.Str(nh.String())
			}
			tb.Byte(')')
		}
		if p.overflowed {
			tb.Str(" (tracking cap ").Int(maxTrackedUnresolvedNextHops).Str(" reached)")
		}
		tb.Str(" per RFC 4271 Section 6.3.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPNextHopSelfExcluded,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowBGPRIB,
		})
	}
	if overflowOther > 0 {
		var tb textbuf.Buffer
		tb.Int(int64(overflowOther)).Str(" additional prefixes across peers beyond the ").
			Int(maxTrackedUnresolvedNextHops).Str("-entry tracking cap were excluded because NEXT_HOP is this router's own address per RFC 4271 Section 6.3.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPNextHopSelfExcluded,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowBGPRIB,
		})
	}
	return findings
}

func (r *RIBManager) sessionReadyFailedDiagnostics() []rpc.DoctorCheckDiagnostic {
	entries, overflow := r.sessionReadyFailures.snapshot()
	if len(entries) == 0 {
		if overflow == 0 {
			return nil
		}
	}
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(entries)+1)
	for _, e := range entries {
		var tb textbuf.Buffer
		tb.Str("BGP peer ").Str(e.peer).Str(" session ").Uint(e.session).
			Str(" session-ready report is still owed (").Str(e.reason).
			Str("), so the End-of-RIB and the live forwards for this peer are delayed until the replay fence falls, 150 seconds after the last progress.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPSessionReadyFailed,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      peerDetailFix(e.peer),
		})
	}
	if overflow > 0 {
		var tb textbuf.Buffer
		tb.Uint(overflow).Str(" additional peers beyond the ").Int(maxTrackedSessionReadyPeers).
			Str("-peer tracking cap still owe a session-ready report, delaying their End-of-RIB and live forwards.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPSessionReadyFailed,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowBGPPeers,
		})
	}
	return findings
}
