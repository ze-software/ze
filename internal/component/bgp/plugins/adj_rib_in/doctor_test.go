// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor checks for bgp-adj-rib-in.
// Related: doctor.go -- Stage 1 runtime check and per-condition health records.
// Related: register_doctor_codes.go -- doctor diagnostic and event codes owned by bgp-adj-rib-in.

package adj_rib_in

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func captureDoctorLogs(t *testing.T) *complexSyncWriter {
	t.Helper()
	logs := &complexSyncWriter{}
	prev := logger()
	setLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { setLogger(prev) })
	return logs
}

func startDoctorIssueQueue(t *testing.T, r *AdjRIBInManager) (*complexTestPublisher, *issuequeue.Queue) {
	t.Helper()
	pub := &complexTestPublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)
	r.issues = q
	return pub, q
}

func flowSpecGateEnvelope(t *testing.T, payload json.RawMessage) string {
	t.Helper()
	raw, err := json.Marshal(rpc.EventEnvelope{
		Namespace: ribevents.Namespace,
		Event:     ribevents.EventFlowSpecGate,
		Payload:   payload,
	})
	require.NoError(t, err)
	return string(raw)
}

func snapshotDoctorIssues(pub *complexTestPublisher) []sdk.Issue {
	pub.mu.Lock()
	defer pub.mu.Unlock()
	return append([]sdk.Issue(nil), pub.raises...)
}

// TestDoctorAdjRIBInCleanAndUnknownCheck proves that a healthy manager reports
// no runtime findings, declares every expected runtime code, and rejects
// unknown check names with an operator error.
//
// VALIDATES: adjRIBInDoctorDeclarations and doctorCheck clean/unknown paths.
// PREVENTS: false-positive findings on a healthy store or silent acceptance of an unknown check name.
func TestDoctorAdjRIBInCleanAndUnknownCheck(t *testing.T) {
	decls := adjRIBInDoctorDeclarations()
	require.Len(t, decls, 1)
	assert.Equal(t, adjRIBInRuntimeDoctorName, decls[0].Name)
	assert.Equal(t, rpc.DoctorPhaseRuntime, decls[0].Phase)
	assert.ElementsMatch(t, []string{
		codeDoctorBGPAdjRIBInStopped,
		codeDoctorBGPValidationTimeout,
		codeDoctorBGPRIBGateUnannounced,
		codeDoctorBGPPeerUpReplayIncomplete,
		codeDoctorBGPSessionReadyFailed,
		codeDoctorBGPAdjRIBInNLRIKeyFailed,
	}, decls[0].Codes)

	r := newTestManager(t)
	findings, err := r.doctorCheck(adjRIBInRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	_, err = r.doctorCheck("bgp-adj-rib-in-nonexistent")
	require.Error(t, err)
	assert.Contains(t, err.Error(), fixShowDoctor)
}

// TestDoctorAdjRIBInNLRIKeyFailed proves AC-5: complex NLRI split/key failures
// are recorded per peer with family, last reason, and count, raise a transient
// event through issuequeue, emit coded Warn logs, and clear when the peer resets.
//
// VALIDATES: AC-5 (rib_complex.go, doctor.go, source_state.go).
// PREVENTS: silent NLRI split or key-derivation drops missing from runtime doctor or surviving peer reset.
func TestDoctorAdjRIBInNLRIKeyFailed(t *testing.T) {
	logs := captureDoctorLogs(t)
	r := newTestManager(t)
	pub, q := startDoctorIssueQueue(t, r)
	source := netip.MustParseAddr("192.0.2.10")

	// Start clean.
	assert.Empty(t, r.runtimeDoctorCheck())

	// Two key-derivation failures (prefix length 40 > 32) on ipv4/mpls-label.
	badKey := append([]byte{64}, labelOneBottom...)
	badKey = append(badKey, 10, 0, 1, 2, 3)
	feedStructured(t, r, source, mpAnnounce(ipv4Labeled, []byte{10, 0, 0, 1}, badKey))
	feedStructured(t, r, source, mpAnnounce(ipv4Labeled, []byte{10, 0, 0, 1}, badKey))

	// One malformed NLRI section (declares 24-bit label + 8-bit prefix, truncated).
	feedStructured(t, r, source, mpAnnounce(ipv4Labeled, []byte{10, 0, 0, 1}, []byte{32, 0x00, 0x01}))

	// One family with no registered splitter (install + withdraw paths).
	unregistered := family.Family{AFI: family.AFIIPv4, SAFI: 250}
	r.mu.Lock()
	r.installComplexNLRIs(receivedPeer{address: source}, unregistered, []byte{0x08, 0x0a}, false, "40010100", "0a000001", 1, 0, 0, 0, 0)
	r.removeComplexNLRIs(receivedPeer{address: source}, unregistered, []byte{0x08, 0x0a}, false, 0, 2)
	r.mu.Unlock()

	q.Flush()

	findings := r.runtimeDoctorCheck()
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPAdjRIBInNLRIKeyFailed, findings[0].Code)
	assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
	assert.Equal(t, fixShowAdjRIBIn, findings[0].Fix)
	assert.Contains(t, findings[0].Message, source.String())
	assert.Contains(t, findings[0].Message, unregistered.String())
	assert.Contains(t, findings[0].Message, "5 NLRIs")
	assert.Contains(t, findings[0].Message, nlriNoSplitterReason)

	issues := snapshotDoctorIssues(pub)
	require.NotEmpty(t, issues)
	for _, issue := range issues {
		assert.Equal(t, codeDoctorBGPAdjRIBInNLRIKeyFailed, issue.Code)
		assert.Equal(t, rpc.ReportError, issue.Severity)
		assert.Equal(t, fixShowAdjRIBIn, issue.Fix)
	}

	out := logs.String()
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		assert.Contains(t, line, "code="+codeDoctorBGPAdjRIBInNLRIKeyFailed)
	}

	// Peer disconnect clears the per-peer split failure.
	r.handleStructuredState(&rpc.StructuredEvent{
		EventType:   rpc.EventKindState,
		PeerAddress: source.String(),
		State:       rpc.SessionStateDown,
	})
	assert.Empty(t, r.runtimeDoctorCheck())
}

// TestDoctorAdjRIBInStopped proves AC-6: failValidationOwner latches terminal
// state reported at SeverityError with the daemon restart command alone on Fix,
// while normal removal (removeValidationOwner) does not fire the stopped error.
//
// VALIDATES: AC-6 (rib_publication_owner.go, doctor.go).
// PREVENTS: a halted receive store refusing all routes without an actionable error in doctor.
func TestDoctorAdjRIBInStopped(t *testing.T) {
	t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })
	ribevents.RegisterValidationLookup(nil, nil)

	r := newTestManager(t)
	assert.Empty(t, r.runtimeDoctorCheck())

	cause := errors.New("validation publication refused")
	r.failValidationOwner(cause)

	findings := r.runtimeDoctorCheck()
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPAdjRIBInStopped, findings[0].Code)
	assert.Equal(t, doctorSeverityError, findings[0].Severity)
	assert.Equal(t, fixRestartDaemon, findings[0].Fix)
	assert.Contains(t, findings[0].Message, cause.Error())
	assert.Contains(t, findings[0].Message, "refuses every route until the daemon restarts")

	// Normal removal sets errReceiveStoreRemoved and must not report stopped.
	removed := newTestManager(t)
	require.NoError(t, removed.removeValidationOwner("removed"))
	assert.Empty(t, removed.runtimeDoctorCheck())
}

// TestDoctorAdjRIBInValidationTimeout proves AC-7: sweepExpiredPending records
// per-peer promotion count and last timestamp, logs with the registered code,
// reports within the 1-hour window, and stops reporting once older than 1 hour.
//
// VALIDATES: AC-7 (rib_validation.go, doctor.go) including the 1-hour expiry boundary.
// PREVENTS: silent fail-open promotions or stale timeout warnings sticking past one hour.
func TestDoctorAdjRIBInValidationTimeout(t *testing.T) {
	t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })
	ribevents.RegisterValidationLookup(nil, nil)

	logs := captureDoctorLogs(t)
	r := newTestManager(t)
	r.validationEnabled = true
	r.validationTimeout = 30 * time.Second

	var clockMu sync.Mutex
	baseTime := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	now := baseTime
	r.nowFn = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	setNow := func(ts time.Time) {
		clockMu.Lock()
		now = ts
		clockMu.Unlock()
	}

	source := receivedPeer{address: netip.MustParseAddr("192.0.2.20")}
	rk1 := routeKeyFromStrings(family.IPv4Unicast, "203.0.113.0/24", 0)
	rk2 := routeKeyFromStrings(family.IPv4Unicast, "198.51.100.0/24", 0)

	r.mu.Lock()
	r.pending[pendingKey(source, rk1)] = &pendingRoute{
		peerAddr: source, family: family.IPv4Unicast, prefix: "203.0.113.0/24",
		routeKey: rk1, route: &RawRoute{Family: family.IPv4Unicast}, receivedAt: baseTime, state: ValidationPending,
	}
	r.pending[pendingKey(source, rk2)] = &pendingRoute{
		peerAddr: source, family: family.IPv4Unicast, prefix: "198.51.100.0/24",
		routeKey: rk2, route: &RawRoute{Family: family.IPv4Unicast}, receivedAt: baseTime, state: ValidationPending,
	}
	r.mu.Unlock()

	// Before timeout: nothing promoted, nothing reported.
	r.mu.Lock()
	r.sweepExpiredPending()
	r.mu.Unlock()
	assert.Empty(t, r.runtimeDoctorCheck())

	// Advance past 30s timeout and sweep.
	promotedAt := baseTime.Add(31 * time.Second)
	setNow(promotedAt)
	r.mu.Lock()
	r.sweepExpiredPending()
	r.mu.Unlock()

	out := logs.String()
	assert.Contains(t, out, "code="+codeDoctorBGPValidationTimeout)
	assert.Contains(t, out, fixShowRPKI)

	findings := r.runtimeDoctorCheck()
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPValidationTimeout, findings[0].Code)
	assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
	assert.Equal(t, fixShowRPKI, findings[0].Fix)
	assert.Contains(t, findings[0].Message, source.address.String())
	assert.Contains(t, findings[0].Message, "2 routes")
	assert.Contains(t, findings[0].Message, promotedAt.UTC().Format(time.RFC3339))

	// Boundary: exactly 1 hour later is still within the window.
	setNow(promotedAt.Add(validationTimeoutReportWindow))
	require.Len(t, r.runtimeDoctorCheck(), 1)

	// Boundary: 1 hour + 1 second later is outside the window and not reported.
	setNow(promotedAt.Add(validationTimeoutReportWindow + time.Second))
	assert.Empty(t, r.runtimeDoctorCheck())

	// A new promotion after expiry starts a fresh count of 1.
	rk3 := routeKeyFromStrings(family.IPv4Unicast, "192.0.2.0/24", 0)
	reopenAt := promotedAt.Add(validationTimeoutReportWindow + 2*time.Minute)
	r.mu.Lock()
	r.pending[pendingKey(source, rk3)] = &pendingRoute{
		peerAddr: source, family: family.IPv4Unicast, prefix: "192.0.2.0/24",
		routeKey: rk3, route: &RawRoute{Family: family.IPv4Unicast}, receivedAt: reopenAt.Add(-time.Minute), state: ValidationPending,
	}
	setNow(reopenAt)
	r.sweepExpiredPending()
	r.mu.Unlock()

	findings = r.runtimeDoctorCheck()
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "1 route from peer")
}

// TestDoctorAdjRIBInGateUnannounced proves AC-8: FlowSpec gate refusal,
// gate-query failure, and validation-gate announcement failures are logged with
// codeDoctorBGPRIBGateUnannounced, reported by runtimeDoctorCheck, and cleared
// once a later gate announcement or query succeeds.
//
// VALIDATES: AC-8 (rib_gate_events.go, rib_eligibility.go, doctor.go).
// PREVENTS: an unannounced FlowSpec or validation gate leaving readers ungated without a doctor warning.
func TestDoctorAdjRIBInGateUnannounced(t *testing.T) {
	t.Cleanup(func() {
		ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil)
		ribevents.RegisterValidationLookup(nil, nil)
	})

	t.Run("flowspec gate refused clears on valid announcement", func(t *testing.T) {
		logs := captureDoctorLogs(t)
		r := newTestManager(t)

		bad := flowSpecGateEnvelope(t, json.RawMessage(`"not-an-object"`))
		require.True(t, r.handleGateEvent(bad))
		assert.Contains(t, logs.String(), "code="+codeDoctorBGPRIBGateUnannounced)

		findings := r.runtimeDoctorCheck()
		require.Len(t, findings, 1)
		assert.Equal(t, codeDoctorBGPRIBGateUnannounced, findings[0].Code)
		assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
		assert.Equal(t, fixShowDoctor, findings[0].Fix)
		assert.Contains(t, findings[0].Message, gateNameFlowSpec)
		assert.Contains(t, findings[0].Message, gateReaderSelf)

		good := flowSpecGateEnvelope(t, json.RawMessage(`{"command":"request bgp rib flowspec-gate"}`))
		require.True(t, r.handleGateEvent(good))
		assert.Empty(t, r.runtimeDoctorCheck())
	})

	t.Run("askGateOwners failure clears on valid flowspec announcement", func(t *testing.T) {
		logs := captureDoctorLogs(t)
		r := newTestManager(t)

		err := r.askGateOwners(context.Background())
		require.Error(t, err)
		assert.Contains(t, logs.String(), "code="+codeDoctorBGPRIBGateUnannounced)

		findings := r.runtimeDoctorCheck()
		require.Len(t, findings, 1)
		assert.Equal(t, codeDoctorBGPRIBGateUnannounced, findings[0].Code)
		assert.Contains(t, findings[0].Message, gateNameFlowSpec)
		assert.Contains(t, findings[0].Message, gateReaderSelf)

		good := flowSpecGateEnvelope(t, json.RawMessage(`{"command":"request bgp rib flowspec-gate"}`))
		require.True(t, r.handleGateEvent(good))
		assert.Empty(t, r.runtimeDoctorCheck())
	})

	t.Run("validation gate announce failure clears on recovery", func(t *testing.T) {
		logs := captureDoctorLogs(t)
		r := newTestManager(t)
		r.ingestTracked = true

		announceErr := errors.New("engine bus closed")
		failAnnounce := true
		r.announceGate = func(ribevents.ValidationGateState) error {
			if failAnnounce {
				return announceErr
			}
			return nil
		}

		_, _, err := r.handleCommand("request bgp adj-rib-in enable-validation", nil, "")
		require.ErrorIs(t, err, announceErr)
		assert.Contains(t, logs.String(), "code="+codeDoctorBGPRIBGateUnannounced)

		findings := r.runtimeDoctorCheck()
		require.Len(t, findings, 1)
		assert.Equal(t, codeDoctorBGPRIBGateUnannounced, findings[0].Code)
		assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
		assert.Equal(t, fixShowDoctor, findings[0].Fix)
		assert.Contains(t, findings[0].Message, gateNameValidation)
		assert.Contains(t, findings[0].Message, "BGP readers")

		// Late gate-query while still failing updates the reader detail.
		require.True(t, r.handleGateEvent(gateQueryEnvelope(t)))
		findings = r.runtimeDoctorCheck()
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0].Message, "late-subscribing BGP readers")

		// Recovery on subsequent gate-query clears the finding.
		failAnnounce = false
		require.True(t, r.handleGateEvent(gateQueryEnvelope(t)))
		assert.Empty(t, r.runtimeDoctorCheck())
	})
}

// TestDoctorAdjRIBInPeerUpReplayIncomplete proves AC-17: peer-up route and
// FlowSpec replay failures record per-peer findings, log coded Errors, raise
// transient events through issuequeue, and clear when the peer resets.
//
// VALIDATES: AC-17 (rib.go, doctor.go, source_state.go).
// PREVENTS: a failed peer-up replay leaving a peer missing routes with no doctor finding or transient event.
func TestDoctorAdjRIBInPeerUpReplayIncomplete(t *testing.T) {
	t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })

	logs := captureDoctorLogs(t)
	r := newTestManager(t)
	pub, q := startDoctorIssueQueue(t, r)
	r.dispatchSessionReady = func(context.Context, string) error { return nil }

	sourcePeer := netip.MustParseAddr("10.0.0.1")
	targetPeer := netip.MustParseAddr("10.0.0.2")
	feedStructured(t, r, sourcePeer, rfc4271Announce(1, 24, 203, 0, 113))

	// Register one FlowSpec rule from sourcePeer so FlowSpec replay also runs.
	fsKey := ribevents.ValidationRoute{
		Peer:         sourcePeer,
		PeerOwner:    1,
		ConnectionID: 1,
		Family:       family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec},
		NLRI:         string([]byte{0x04, 0x01, 0x18, 0xcb, 0x00, 0x71}),
	}
	ribevents.RegisterFlowSpecLookup(
		func(ribevents.ValidationRoute, uint64) bool { return true },
		func(ribevents.ValidationRoute) bool { return true },
		func(k ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) {
			if k == fsKey {
				return ribevents.FlowSpecPath{Attributes: []byte{0x40, 0x01, 0x01, 0x00}}, true
			}
			return ribevents.FlowSpecPath{}, false
		},
		func() []ribevents.ValidationRoute { return []ribevents.ValidationRoute{fsKey} },
	)

	relayErr := errors.New("engine relay refused")
	r.routeRelayer = func(string, []rpc.StoredRoute) error { return relayErr }

	r.handleStructuredState(&rpc.StructuredEvent{
		EventType:     rpc.EventKindState,
		PeerAddress:   targetPeer.String(),
		State:         rpc.SessionStateUp,
		InitialReplay: 7,
		UnheldRoles:   []string{claimPeerUpReplay},
	})
	q.Flush()

	wantFix := bgp.ResetPeerCommand("", targetPeer.String())
	findings := r.runtimeDoctorCheck()
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPPeerUpReplayIncomplete, findings[0].Code)
	assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
	assert.Equal(t, wantFix, findings[0].Fix)
	assert.Contains(t, findings[0].Message, targetPeer.String())
	assert.Contains(t, findings[0].Message, "route replay failed")
	assert.Contains(t, findings[0].Message, "FlowSpec replay failed")

	issues := snapshotDoctorIssues(pub)
	require.Len(t, issues, 2)
	for _, issue := range issues {
		assert.Equal(t, codeDoctorBGPPeerUpReplayIncomplete, issue.Code)
		assert.Equal(t, rpc.ReportError, issue.Severity)
		assert.Equal(t, wantFix, issue.Fix)
		assert.Equal(t, targetPeer.String(), issue.Subject)
	}

	out := logs.String()
	assert.Contains(t, out, "code="+codeDoctorBGPPeerUpReplayIncomplete)
	assert.Contains(t, out, wantFix)

	// Peer reset (DOWN) clears the replay failure finding.
	r.handleStructuredState(&rpc.StructuredEvent{
		EventType:   rpc.EventKindState,
		PeerAddress: targetPeer.String(),
		State:       rpc.SessionStateDown,
	})
	assert.Empty(t, r.runtimeDoctorCheck())
}

// TestDoctorAdjRIBInSessionReadyFailed proves AC-18: failed session-ready
// delivery records the peer as owed, logs with codeDoctorBGPSessionReadyFailed,
// raises a transient event through issuequeue, says live forwards stay fenced
// and delayed (never refused), and clears on subsequent success or peer reset.
//
// VALIDATES: AC-18 (rib.go, doctor.go, source_state.go).
// PREVENTS: a failed session-ready report leaving a peer's live forwards delayed with no doctor finding.
func TestDoctorAdjRIBInSessionReadyFailed(t *testing.T) {
	logs := captureDoctorLogs(t)
	r := newTestManager(t)
	pub, q := startDoctorIssueQueue(t, r)

	targetPeer := netip.MustParseAddr("10.0.0.3")
	readyErr := errors.New("session ready dispatch timed out")
	failReady := true
	r.dispatchSessionReady = func(context.Context, string) error {
		if failReady {
			return readyErr
		}
		return nil
	}

	r.handleStructuredState(&rpc.StructuredEvent{
		EventType:           rpc.EventKindState,
		PeerAddress:         targetPeer.String(),
		State:               rpc.SessionStateUp,
		InitialReplay:       11,
		OrdinaryReplayOwned: true,
	})
	q.Flush()

	wantFix := bgp.ResetPeerCommand("", targetPeer.String())
	findings := r.runtimeDoctorCheck()
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPSessionReadyFailed, findings[0].Code)
	assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
	assert.Equal(t, wantFix, findings[0].Fix)
	assert.Contains(t, findings[0].Message, targetPeer.String())
	assert.Contains(t, findings[0].Message, "fenced and delayed")
	assert.NotContains(t, strings.ToLower(findings[0].Message), "refused")

	issues := snapshotDoctorIssues(pub)
	require.Len(t, issues, 1)
	assert.Equal(t, codeDoctorBGPSessionReadyFailed, issues[0].Code)
	assert.Equal(t, rpc.ReportError, issues[0].Severity)
	assert.Equal(t, wantFix, issues[0].Fix)
	assert.Contains(t, issues[0].Message, "fenced and delayed")
	assert.NotContains(t, strings.ToLower(issues[0].Message), "refused")

	assert.Contains(t, logs.String(), "code="+codeDoctorBGPSessionReadyFailed)

	// Clearing on subsequent successful delivery.
	failReady = false
	r.signalSessionReady(receivedPeer{address: targetPeer}, targetPeer.String(), 11)
	assert.Empty(t, r.runtimeDoctorCheck())

	// Clearing on peer reset (DOWN).
	failReady = true
	r.signalSessionReady(receivedPeer{address: targetPeer}, targetPeer.String(), 12)
	require.Len(t, r.runtimeDoctorCheck(), 1)
	r.handleStructuredState(&rpc.StructuredEvent{
		EventType:   rpc.EventKindState,
		PeerAddress: targetPeer.String(),
		State:       rpc.SessionStateDown,
	})
	assert.Empty(t, r.runtimeDoctorCheck())
}

// TestDoctorPeerResetFixNamesTheInstance fails the replay and the session-ready
// report of a peer in network instance red.
//
// VALIDATES: the command of each report resets the peer of red, and the text of each
// report names the peer with its instance.
// PREVENTS: an operator who runs the printed command and resets the peer of the
// default instance at the same address, or who looks for the problem there.
// MUTATION: reportPeerUpReplayFailure or signalSessionReady with instance "".
func TestDoctorPeerResetFixNamesTheInstance(t *testing.T) {
	r := newTestManager(t)
	r.networkInstance = "red"
	pub, q := startDoctorIssueQueue(t, r)
	address := netip.MustParseAddr("10.0.0.4")
	failed := errors.New("refused")
	r.dispatchSessionReady = func(context.Context, string) error { return failed }

	r.reportPeerUpReplayFailure(receivedPeer{address: address}, address.String(), "route replay", 1, failed)
	r.signalSessionReady(receivedPeer{address: address}, address.String(), 13)
	q.Flush()

	issues := snapshotDoctorIssues(pub)
	require.Len(t, issues, 2)
	for _, issue := range issues {
		assert.Equal(t, "ze request network instance red peer 10.0.0.4 teardown 4", issue.Fix, issue.Code)
		assert.Contains(t, issue.Message, "for peer 10.0.0.4 of network instance red", issue.Code)
	}
}

// TestDoctorAdjRIBInRuntimeCheckBothTransports proves A-1 / AC-71 for
// bgp-adj-rib-in: the Stage 1 runtime doctor check answers identically over
// both DirectBridge (internal) and external transports.
//
// VALIDATES: Stage 1 DoctorChecks declaration and OnDoctorCheck callback on both transports.
// PREVENTS: a runtime check working only in-process and returning empty when forked.
func TestDoctorAdjRIBInRuntimeCheckBothTransports(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			t.Cleanup(func() {
				ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil)
				ribevents.RegisterValidationLookup(nil, nil)
			})
			ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil)
			ribevents.RegisterValidationLookup(nil, nil)

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			engine := pluginengine.Start(t, transport, runAdjRIBInPlugin)
			clean, err := engine.DoctorCheck(ctx, adjRIBInRuntimeDoctorName)
			require.NoError(t, err)
			assert.Empty(t, clean)

			require.NoError(t, engine.Deliver(ctx, flowSpecGateEnvelope(t, json.RawMessage(`"bad"`))))
			findings, err := engine.DoctorCheck(ctx, adjRIBInRuntimeDoctorName)
			require.NoError(t, err)
			require.Len(t, findings, 1)
			assert.Equal(t, codeDoctorBGPRIBGateUnannounced, findings[0].Code)
			assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
			assert.Equal(t, fixShowDoctor, findings[0].Fix)

			require.NoError(t, engine.Deliver(ctx, flowSpecGateEnvelope(t, json.RawMessage(`{"command":"request bgp rib flowspec-gate"}`))))
			recovered, err := engine.DoctorCheck(ctx, adjRIBInRuntimeDoctorName)
			require.NoError(t, err)
			assert.Empty(t, recovered)
		})
	}
}
