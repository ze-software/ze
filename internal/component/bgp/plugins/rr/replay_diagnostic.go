// Design: docs/architecture/doctor-and-health-checks.md -- live plugin replay health.
// Related: rr.go -- optional replay warning; replay_retry.go -- current obligations.
package rr

import (
	"context"
	"errors"
	"net/netip"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const replayDoctorName = "bgp-rr-replay"
const replayDoctorCode = "doctor-bgp-rr-replay"
const replayDoctorFix = "ze show doctor"

func init() {
	err := diagnostic.Register(diagnostic.CodeMeta{Code: replayDoctorCode, Title: "Reflector replay needs attention",
		Description: "The receive store is absent, or the reflector could not read or send every stored route for a peer. A peer that misses stored routes still gets the FlowSpec rules, and its End-of-RIB and later changes leave when the replay fence falls. The runtime check names the current scope and cause.", Examples: []string{replayDoctorFix, "ze show rr | status"}})
	if err != nil {
		panic("BUG: reflector replay diagnostic registration: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: replayDoctorCode}); err != nil {
		panic("BUG: reflector replay event registration: " + err.Error())
	}
}

func replayDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{Name: replayDoctorName, Phase: rpc.DoctorPhaseRuntime, Codes: []string{replayDoctorCode}}
}

func (rr *routeReflector) replayDoctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != replayDoctorName {
		return nil, opererr.New("The reflector has no doctor check named "+name, "Its current replay state cannot be read through that name.", replayDoctorFix)
	}
	var rows []rpc.DoctorCheckDiagnostic
	rr.mu.RLock()
	for source, state := range rr.peers {
		scope := "Reflector peer " + source.address.String() + " owner " + strconv.FormatUint(source.owner, 10) + " connection " + strconv.FormatUint(source.connection, 10) + ": "
		if state.optionalReplayErr != nil {
			severity := doctorSeverityWarning
			if _, lost := errors.AsType[*unrepeatedReplayError](state.optionalReplayErr); lost {
				severity = statusError
			}
			rows = append(rows, rpc.DoctorCheckDiagnostic{Code: replayDoctorCode, Severity: severity, Message: scope + state.optionalReplayErr.Error(), Fix: storedReplayFix(rr.networkInstance, source.address, state.optionalReplayErr)})
		}
		for _, debt := range []error{state.sourceOutputDebt, state.targetOutputDebt} {
			if debt != nil {
				rows = append(rows, rpc.DoctorCheckDiagnostic{Code: replayDoctorCode, Severity: statusError, Message: scope + debt.Error(), Fix: rr.outputDebtFix(source)})
			}
		}
		if state.replayDebt != nil {
			cause := state.replayDebt.cause
			rows = append(rows, rpc.DoctorCheckDiagnostic{Code: replayDoctorCode, Severity: statusError, Message: scope + cause.Error(), Fix: replayFailureFix(rr.networkInstance, source, cause)})
		}
	}
	rr.mu.RUnlock()
	rr.workMu.Lock()
	workErr := rr.workErr
	rr.workMu.Unlock()
	if workErr != nil {
		rows = append(rows, rpc.DoctorCheckDiagnostic{Code: replayDoctorCode, Severity: statusError, Message: workErr.Error(), Fix: replayDoctorFix})
	}
	if q := rr.validation; q != nil {
		for client, failed := range q.failures() {
			var tb textbuf.Buffer
			tb.Str("bgp-rr: validation changes for peer ").Str(bgp.PeerInInstance(rr.networkInstance, client.address.String())).Str(" are not relayed: ").Err(failed)
			rows = append(rows, rpc.DoctorCheckDiagnostic{Code: replayDoctorCode, Severity: statusError, Message: tb.String(), Fix: replayDoctorFix})
		}
	}
	return rows, nil
}

// unrepeatedReplayError is a failed read of the receive store after which this
// plugin does not repeat the replay. The client misses stored routes until its next
// session. The zero value is invalid.
type unrepeatedReplayError struct{ cause error }

func (e *unrepeatedReplayError) Error() string {
	return unrepeatedReplayProblem + ": " + e.cause.Error()
}

func (e *unrepeatedReplayError) Unwrap() error { return e.cause }

const (
	absentStoreProblem      = "Optional received-route replay is unavailable; mandatory FlowSpec replay continues"
	unrepeatedReplayProblem = "bgp-rr could not read every stored route for this peer, so the peer misses stored routes. " +
		"bgp-rr does not repeat this replay, so only a new session of the peer sends them; " + replayFenceEffect
)

// storedReplayFix is the command that ends a report about the stored routes of
// client. A missing store has to run. The restart refuses with a fix of its own when
// the configuration holds no such endpoint. A replay that is not repeated needs a new
// session of the client in network instance instance, which starts a whole replay.
func storedReplayFix(instance string, client netip.Addr, cause error) string {
	if _, lost := errors.AsType[*unrepeatedReplayError](cause); lost {
		return resetPeerFix(instance, client.String())
	}
	return "ze request plugin restart bgp-adj-rib-in"
}

// reportOptionalReplay records that the receive store is absent, which is no
// failure of the replay. A nil cause clears the report of an earlier run.
func (rr *routeReflector) reportOptionalReplay(parent context.Context, target peerTarget, cause error) {
	rr.reportStoredReplay(parent, target, cause)
}

// reportStoredReplay raises cause about the stored routes of target: an absent
// store, or an *unrepeatedReplayError. A nil cause clears what an earlier run
// reported and raises nothing.
//
// It performs no I/O under a role lock. Its warning is
// scoped by the exact target tuple through the same immutable identity label;
// the event bus retains the bounded transient event. A report refusal is also logged
// under the declared code and never changes required replay admission.
func (rr *routeReflector) reportStoredReplay(parent context.Context, target peerTarget, cause error) {
	rr.mu.Lock()
	state := rr.peers[target.identity]
	if state == nil {
		rr.mu.Unlock()
		return
	}
	if !state.Up {
		rr.mu.Unlock()
		return
	}
	if state.DestinationSession != target.session {
		rr.mu.Unlock()
		return
	}
	if state.ReplayGen != target.generation {
		rr.mu.Unlock()
		return
	}
	state.optionalReplayErr = cause
	rr.mu.Unlock()
	if cause == nil {
		return
	}
	subject := target.identity.address.String() + " owner " + strconv.FormatUint(target.identity.owner, 10) + " connection " + strconv.FormatUint(target.identity.connection, 10) + " session " + strconv.FormatUint(target.session, 10)
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	fix := storedReplayFix(rr.networkInstance, target.identity.address, cause)
	problem, message := absentStoreProblem, absentStoreProblem+": "+cause.Error()
	if lost, ok := errors.AsType[*unrepeatedReplayError](cause); ok {
		problem, message = unrepeatedReplayProblem, cause.Error()
		cause = lost.cause // the log line names it beside the problem
	}
	logger().Warn(problem, "peer", subject, "error", cause, "code", replayDoctorCode, "fix", fix)
	failed := rr.plugin.RaiseIssue(ctx, sdk.Issue{NetworkInstance: rr.networkInstance, Severity: rpc.ReportError, Code: replayDoctorCode, Subject: subject, Message: report.FitMessage(message), Fix: fix})
	if failed != nil {
		logger().Warn("Reflector replay warning was not acknowledged by the daemon", "peer", subject, "error", failed, "code", replayDoctorCode, "fix", replayDoctorFix)
	}
}

// replayFailureFix is the command that can end the cause of a failed replay toward
// client that is still owed. A replay that gave up on its sources needs a new session
// of one of them: it starts the count of both plugins again. After any other cause, a
// new session of the client starts a whole replay at once. The client and its sources
// are in network instance instance.
func replayFailureFix(instance string, client peerIdentity, cause error) string {
	if behind, ok := errors.AsType[*ribevents.ReplaySourcesBehindError](cause); ok {
		return resetPeerFix(instance, behind.First().String())
	}
	return resetPeerFix(instance, client.address.String())
}

// replayFenceEffect says what a replay that did not report holds back. A repeat can
// fail after the fence fell, so the sentence does not say that it is up.
const replayFenceEffect = "if its replay fence is still up, its End-of-RIB and later changes leave when it falls"

// replayFailureEffect says what a failed replay left the peer without.
func replayFailureEffect(cause error) string {
	if _, ok := errors.AsType[*ribevents.ReplaySourcesBehindError](cause); ok {
		return "the peer was sent no reflected route that was stored before it came up; " + replayFenceEffect
	}
	return "the peer may be missing reflected routes; " + replayFenceEffect
}
