// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-adj-rib-in.
// Related: rib.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: register_doctor_codes.go -- doctor diagnostic codes owned by bgp-adj-rib-in.

package adj_rib_in

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/doctorcode"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// adjRIBInRuntimeDoctorName names the Stage 1 runtime doctor check for bgp-adj-rib-in.
	adjRIBInRuntimeDoctorName = "bgp-adj-rib-in-runtime"

	// Shared codes registered by bgp-rib and also reported by bgp-adj-rib-in.
	codeDoctorBGPRIBGateUnannounced = doctorcode.RIBGateUnannounced
	codeDoctorBGPSessionReadyFailed = doctorcode.SessionReadyFailed

	doctorSeverityError   = "error"
	doctorSeverityWarning = "warning"

	// Operator fixing commands rendered alone on their own line in doctor output.
	fixRestartDaemon = "ze request restart"
	fixShowRPKI      = "ze show bgp rpki"
	fixShowDoctor    = "ze show doctor"

	// Gate identifiers named in AC-8 doctor findings.
	gateNameFlowSpec   = "flowspec-gate"
	gateNameValidation = "validation-gate"
	gateReaderSelf     = "bgp-adj-rib-in"

	// validationTimeoutReportWindow bounds how long fail-open promotions are reported.
	validationTimeoutReportWindow = time.Hour
)

// gateFailureKind identifies a FlowSpec or validation gate failure on AdjRIBInManager.
type gateFailureKind uint8

const (
	gateFailureUnspecified gateFailureKind = iota
	gateFailureFlowSpecApply
	gateFailureFlowSpecQuery
	gateFailureValidationAnnounce
	gateFailureCount
)

// nlriSplitFailure records the last NLRI split or key-derivation failure for a
// source peer until that peer resets or disconnects. Guarded by AdjRIBInManager.mu.
type nlriSplitFailure struct {
	family family.Family
	reason string
	count  uint64
}

// validationTimeoutRecord records per-peer fail-open promotions within
// validationTimeoutReportWindow. Guarded by AdjRIBInManager.mu.
type validationTimeoutRecord struct {
	count    uint64
	lastTime time.Time
}

// gateFailure records an unannounced or refused FlowSpec or validation gate
// until a subsequent announcement or query succeeds. Guarded by AdjRIBInManager.mu.
type gateFailure struct {
	active bool
	gate   string
	reader string
	reason string
}

// replayFailureRecord records a peer-up replay failure for a destination peer
// until that peer resets or disconnects. Guarded by AdjRIBInManager.mu.
type replayFailureRecord struct {
	reason string
}

// sessionReadyFailure records a peer whose session-ready report is still owed
// because delivery failed. Guarded by AdjRIBInManager.mu.
type sessionReadyFailure struct {
	session uint64
	reason  string
}

type nlriSplitSample struct {
	peer    receivedPeer
	failure nlriSplitFailure
}

type validationTimeoutSample struct {
	peer   receivedPeer
	record validationTimeoutRecord
}

type replayFailureSample struct {
	peer   receivedPeer
	record replayFailureRecord
}

type sessionReadySample struct {
	peer   receivedPeer
	record sessionReadyFailure
}

// fixResetBGPPeer returns the exact peer reset command for peer alone on one
// line. Only a new session starts another replay and another session-ready
// report, and subcode 4 is the Cease subcode Administrative Reset (RFC 4486).
func fixResetBGPPeer(peer string) string {
	return fixResetBGPPeerInInstance("", peer)
}

func fixResetBGPPeerInInstance(inst, peer string) string {
	var tb textbuf.Buffer
	tb.Str("ze request ")
	if inst != "" {
		tb.Str("network instance ").Str(inst).Byte(' ')
	}
	return tb.Str("peer ").Str(peer).Str(" teardown 4").String()
}

func (r *AdjRIBInManager) instanceLabelPrefix() string {
	if r.networkInstance == "" {
		return ""
	}
	return "network instance " + r.networkInstance + " "
}

// compareReceivedPeer provides a deterministic ordering for peer-keyed doctor rows.
func compareReceivedPeer(a, b receivedPeer) int {
	if c := a.address.Compare(b.address); c != 0 {
		return c
	}
	return cmp.Compare(a.owner, b.owner)
}

// adjRIBInDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-adj-rib-in.
func adjRIBInDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  adjRIBInRuntimeDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{
			codeDoctorBGPAdjRIBInStopped,
			codeDoctorBGPValidationTimeout,
			codeDoctorBGPRIBGateUnannounced,
			codeDoctorBGPPeerUpReplayIncomplete,
			codeDoctorBGPSessionReadyFailed,
			codeDoctorBGPAdjRIBInNLRIKeyFailed,
		},
	}}
}

// now returns the current time, honoring the unit-test clock hook when set.
func (r *AdjRIBInManager) now() time.Time {
	if r.nowFn != nil {
		return r.nowFn()
	}
	return time.Now()
}

// recordNLRIKeyFailureLocked records the last NLRI split or key-derivation
// failure and total failure count for peer. Caller MUST hold r.mu.
func (r *AdjRIBInManager) recordNLRIKeyFailureLocked(peer receivedPeer, fam family.Family, reason string) {
	if r.nlriSplitFailures == nil {
		r.nlriSplitFailures = make(map[receivedPeer]*nlriSplitFailure)
	}
	rec := r.nlriSplitFailures[peer]
	if rec == nil {
		rec = &nlriSplitFailure{}
		r.nlriSplitFailures[peer] = rec
	}
	rec.family = fam
	rec.reason = reason
	rec.count++
}

// pruneValidationTimeoutsLocked drops the records older than
// validationTimeoutReportWindow at now. It walks every peer, so
// sweepExpiredPending runs it once per sweep and never once per route.
// Caller MUST hold r.mu.
func (r *AdjRIBInManager) pruneValidationTimeoutsLocked(now time.Time) {
	for peer, rec := range r.validationTimeouts {
		if now.Sub(rec.lastTime) > validationTimeoutReportWindow {
			delete(r.validationTimeouts, peer)
		}
	}
}

// recordValidationTimeoutLocked records one fail-open route promotion for peer.
// Caller MUST hold r.mu and MUST call pruneValidationTimeoutsLocked for at
// first, so that a count never resumes from a record past its window.
func (r *AdjRIBInManager) recordValidationTimeoutLocked(peer receivedPeer, at time.Time) {
	if r.validationTimeouts == nil {
		r.validationTimeouts = make(map[receivedPeer]*validationTimeoutRecord)
	}
	rec := r.validationTimeouts[peer]
	if rec == nil {
		r.validationTimeouts[peer] = &validationTimeoutRecord{count: 1, lastTime: at}
		return
	}
	rec.count++
	rec.lastTime = at
}

// recordGateFailure records an unannounced or refused FlowSpec or validation gate.
// Safe for concurrent use.
func (r *AdjRIBInManager) recordGateFailure(kind gateFailureKind, gate, reader string, err error) {
	if kind == gateFailureUnspecified {
		return
	}
	if kind >= gateFailureCount {
		return
	}
	reason := ""
	if err != nil {
		reason = err.Error()
	}
	r.mu.Lock()
	r.gateFailures[kind] = gateFailure{
		active: true,
		gate:   gate,
		reader: reader,
		reason: reason,
	}
	r.mu.Unlock()
}

// clearGateFailure clears a previously recorded gate failure after recovery.
// Safe for concurrent use.
func (r *AdjRIBInManager) clearGateFailure(kind gateFailureKind) {
	if kind == gateFailureUnspecified {
		return
	}
	if kind >= gateFailureCount {
		return
	}
	r.mu.Lock()
	r.gateFailures[kind] = gateFailure{}
	r.mu.Unlock()
}

// recordReplayFailure records a peer-up replay failure for peer.
// Safe for concurrent use.
func (r *AdjRIBInManager) recordReplayFailure(peer receivedPeer, reason string) {
	r.mu.Lock()
	if r.replayFailures == nil {
		r.replayFailures = make(map[receivedPeer]replayFailureRecord)
	}
	if existing, ok := r.replayFailures[peer]; ok && existing.reason != "" && existing.reason != reason {
		reason = existing.reason + "; " + reason
	}
	r.replayFailures[peer] = replayFailureRecord{reason: reason}
	r.mu.Unlock()
}

// clearReplayFailure clears any recorded peer-up replay failure for peer.
// Safe for concurrent use.
func (r *AdjRIBInManager) clearReplayFailure(peer receivedPeer) {
	r.mu.Lock()
	delete(r.replayFailures, peer)
	r.mu.Unlock()
}

// recordSessionReadyFailure records that peer's session-ready report is still owed.
// Safe for concurrent use.
func (r *AdjRIBInManager) recordSessionReadyFailure(peer receivedPeer, session uint64, err error) {
	reason := ""
	if err != nil {
		reason = err.Error()
	}
	r.mu.Lock()
	if r.sessionReadyOwed == nil {
		r.sessionReadyOwed = make(map[receivedPeer]sessionReadyFailure)
	}
	r.sessionReadyOwed[peer] = sessionReadyFailure{session: session, reason: reason}
	r.mu.Unlock()
}

// clearSessionReadyFailure clears an owed session-ready report for peer after
// a successful delivery. Safe for concurrent use.
func (r *AdjRIBInManager) clearSessionReadyFailure(peer receivedPeer) {
	r.mu.Lock()
	delete(r.sessionReadyOwed, peer)
	r.mu.Unlock()
}

// clearPeerDoctorStateLocked clears per-peer failure records when peer resets
// or disconnects. Caller MUST hold r.mu.
func (r *AdjRIBInManager) clearPeerDoctorStateLocked(peer receivedPeer) {
	delete(r.nlriSplitFailures, peer)
	delete(r.replayFailures, peer)
	delete(r.sessionReadyOwed, peer)
}

// clearPeerUpDoctorStateLocked clears per-session replay and readiness records
// before a fresh peer-up runs. Caller MUST hold r.mu.
func (r *AdjRIBInManager) clearPeerUpDoctorStateLocked(peer receivedPeer) {
	delete(r.replayFailures, peer)
	delete(r.sessionReadyOwed, peer)
}

// clearOwnerDoctorStateLocked removes every doctor record owned by a removed
// source owner so removed peers leak no state. Caller MUST hold r.mu.
func (r *AdjRIBInManager) clearOwnerDoctorStateLocked(owner uint64) {
	for k := range r.nlriSplitFailures {
		if k.owner == owner {
			delete(r.nlriSplitFailures, k)
		}
	}
	for k := range r.validationTimeouts {
		if k.owner == owner {
			delete(r.validationTimeouts, k)
		}
	}
	for k := range r.replayFailures {
		if k.owner == owner {
			delete(r.replayFailures, k)
		}
	}
	for k := range r.sessionReadyOwed {
		if k.owner == owner {
			delete(r.sessionReadyOwed, k)
		}
	}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-adj-rib-in.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (r *AdjRIBInManager) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != adjRIBInRuntimeDoctorName {
		return nil, opererr.New(
			"Adj-RIB-In has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-adj-rib-in.",
			fixShowDoctor,
		)
	}
	return r.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-adj-rib-in runtime health findings.
// Safe for concurrent use.
func (r *AdjRIBInManager) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	now := r.now()

	r.mu.RLock()
	var termErr error
	if r.terminal != nil && !errors.Is(r.terminal, errReceiveStoreRemoved) {
		termErr = r.terminal
	}
	var splitSamples []nlriSplitSample
	for peer, rec := range r.nlriSplitFailures {
		if rec == nil {
			continue
		}
		if rec.count == 0 {
			continue
		}
		splitSamples = append(splitSamples, nlriSplitSample{peer: peer, failure: *rec})
	}
	var timeoutSamples []validationTimeoutSample
	for peer, rec := range r.validationTimeouts {
		if rec == nil {
			continue
		}
		if rec.count == 0 {
			continue
		}
		if now.Sub(rec.lastTime) > validationTimeoutReportWindow {
			continue
		}
		timeoutSamples = append(timeoutSamples, validationTimeoutSample{peer: peer, record: *rec})
	}
	gateSnapshot := r.gateFailures
	replaySamples := make([]replayFailureSample, 0, len(r.replayFailures))
	for peer, rec := range r.replayFailures {
		replaySamples = append(replaySamples, replayFailureSample{peer: peer, record: rec})
	}
	readySamples := make([]sessionReadySample, 0, len(r.sessionReadyOwed))
	for peer, rec := range r.sessionReadyOwed {
		readySamples = append(readySamples, sessionReadySample{peer: peer, record: rec})
	}
	r.mu.RUnlock()

	var findings []rpc.DoctorCheckDiagnostic
	var tb textbuf.Buffer
	instPrefix := r.instanceLabelPrefix()

	if termErr != nil {
		tb.Reset().Str("Adj-RIB-In ").Str(instPrefix).Str("entered terminal state (").Str(termErr.Error()).
			Str("); the receive store refuses every route until the daemon restarts.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPAdjRIBInStopped,
			Severity: doctorSeverityError,
			Message:  tb.String(),
			Fix:      fixRestartDaemon,
		})
	}

	slices.SortFunc(splitSamples, func(a, b nlriSplitSample) int {
		return compareReceivedPeer(a.peer, b.peer)
	})
	for _, s := range splitSamples {
		tb.Reset().Str("Adj-RIB-In ").Str(instPrefix).Str("could not split or key ").Uint(s.failure.count)
		if s.failure.count == 1 {
			tb.Str(" NLRI from peer ")
		} else {
			tb.Str(" NLRIs from peer ")
		}
		tb.Str(s.peer.address.String()).Str(" for family ").Str(s.failure.family.String()).
			Str(" (last error: ").Str(s.failure.reason).
			Str("); those routes were not stored or withdrawn.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPAdjRIBInNLRIKeyFailed,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowAdjRIBIn,
		})
	}

	slices.SortFunc(timeoutSamples, func(a, b validationTimeoutSample) int {
		return compareReceivedPeer(a.peer, b.peer)
	})
	for _, s := range timeoutSamples {
		tb.Reset().Str("Adj-RIB-In ").Str(instPrefix).Str("promoted ").Uint(s.record.count)
		if s.record.count == 1 {
			tb.Str(" route from peer ")
		} else {
			tb.Str(" routes from peer ")
		}
		tb.Str(s.peer.address.String()).Str(" to NotValidated after the validation timeout (last at ").
			Str(s.record.lastTime.UTC().Format(time.RFC3339)).
			Str("); inspect RPKI cache status and validation-timeout configuration.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPValidationTimeout,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowRPKI,
		})
	}

	for kind := gateFailureFlowSpecApply; kind < gateFailureCount; kind++ {
		f := gateSnapshot[kind]
		if !f.active {
			continue
		}
		tb.Reset().Str("Adj-RIB-In ").Str(instPrefix).Str(f.gate).Str(" is unannounced for ").Str(f.reader)
		if f.reason != "" {
			tb.Str(" (").Str(f.reason).Byte(')')
		}
		tb.Str("; downstream readers may not know whether route admission is gated.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRIBGateUnannounced,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixShowDoctor,
		})
	}

	slices.SortFunc(replaySamples, func(a, b replayFailureSample) int {
		return compareReceivedPeer(a.peer, b.peer)
	})
	for _, s := range replaySamples {
		peer := s.peer.address.String()
		tb.Reset().Str("Adj-RIB-In ").Str(instPrefix).Str("peer-up replay for peer ").Str(peer).
			Str(" failed (").Str(s.record.reason).
			Str("); the peer may be missing routes learned before it came up.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPPeerUpReplayIncomplete,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixResetBGPPeerInInstance(r.networkInstance, peer),
		})
	}

	slices.SortFunc(readySamples, func(a, b sessionReadySample) int {
		return compareReceivedPeer(a.peer, b.peer)
	})
	for _, s := range readySamples {
		peer := s.peer.address.String()
		tb.Reset().Str("Adj-RIB-In ").Str(instPrefix).Str("session-ready report for peer ").Str(peer).
			Str(" is still owed")
		if s.record.reason != "" {
			tb.Str(" (").Str(s.record.reason).Byte(')')
		}
		tb.Str("; the peer's live forwards stay fenced and delayed behind replay.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPSessionReadyFailed,
			Severity: doctorSeverityWarning,
			Message:  tb.String(),
			Fix:      fixResetBGPPeerInInstance(r.networkInstance, peer),
		})
	}

	return findings
}

func (r *AdjRIBInManager) reportInternalDefect(subject, detail string, err error) {
	if r == nil {
		return
	}
	if r.issues == nil {
		return
	}
	var tb textbuf.Buffer
	tb.Str("bgp-adj-rib-in: ").Str(detail)
	if err != nil {
		tb.Str(": ").Err(err)
	}
	msg := fitReportText(tb.String(), rpc.ReportMessageMax)
	subject = fitReportText(subject, rpc.ReportSubjectMax)
	reportErr := r.issues.RaiseError(diagnostic.CodeDoctorInternalDefect, subject, msg, fixShowDoctor, func(cbErr error) {
		logger().Warn("bgp-adj-rib-in: failed to report internal defect to daemon",
			"code", diagnostic.CodeDoctorInternalDefect, "subject", subject, "error", cbErr)
	})
	if reportErr != nil {
		logger().Warn("bgp-adj-rib-in: could not enqueue internal defect report",
			"code", diagnostic.CodeDoctorInternalDefect, "subject", subject, issuequeue.Outcome(reportErr))
	}
}
