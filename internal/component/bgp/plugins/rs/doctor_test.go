// Design: docs/architecture/doctor-and-health-checks.md -- doctor checks and coded reporting for bgp-rs.
// Related: doctor.go -- runtime health check, transient event helpers, and bgp-rs-replay-store.
// Related: register.go -- post-config check registration.
// Related: lifecycle_diagnostic.go -- existing bgp-rs-lifecycle runtime check.

package rs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/hub/yang"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	_ "github.com/ze-software/ze/internal/component/plugin/yang"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type rsDoctorSyncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *rsDoctorSyncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *rsDoctorSyncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type rsDoctorIssueCapture struct {
	mu     sync.Mutex
	issues []sdk.Issue
}

func (c *rsDoctorIssueCapture) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	c.mu.Lock()
	c.issues = append(c.issues, issue)
	c.mu.Unlock()
	return nil
}

func (c *rsDoctorIssueCapture) ClearIssue(context.Context, string, string) error {
	return nil
}

func (c *rsDoctorIssueCapture) snapshot() []sdk.Issue {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]sdk.Issue, len(c.issues))
	copy(out, c.issues)
	return out
}

type rsDoctorFakeClock struct {
	clock.RealClock
	mu  sync.Mutex
	cur time.Time
}

func newRSDoctorFakeClock(start time.Time) *rsDoctorFakeClock {
	return &rsDoctorFakeClock{cur: start}
}

func (c *rsDoctorFakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur
}

func (c *rsDoctorFakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.cur = c.cur.Add(d)
	c.mu.Unlock()
}

func (c *rsDoctorFakeClock) Sleep(d time.Duration) {
	c.Advance(d)
}

func captureRSDoctorLogs(t *testing.T) *rsDoctorSyncBuf {
	t.Helper()
	logs := &rsDoctorSyncBuf{}
	prev := logger()
	SetLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { SetLogger(prev) })
	return logs
}

func startRSDoctorQueue(t *testing.T, rs *routeServer) (*rsDoctorIssueCapture, *issuequeue.Queue) {
	t.Helper()
	pub := &rsDoctorIssueCapture{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)
	rs.issues = q
	return pub, q
}

func parseRSConfigTree(t *testing.T, text string) *config.Tree {
	t.Helper()
	tree, err := config.ParseTreeWithYANG(text, nil)
	require.NoError(t, err, "fixture config must parse cleanly")
	return tree
}

// TestDoctorRouteServerCleanAndUnknownCheck verifies bgp-rs runtime and
// post-config check declarations, clean output on a healthy route server,
// and operator error on an unknown check name.
//
// VALIDATES: rsDoctorDeclarations, doctorCheck, and registry registration of bgp-rs-replay-store.
// PREVENTS: false-positive findings on a healthy route server or duplicate check names across routes.
func TestDoctorRouteServerCleanAndUnknownCheck(t *testing.T) {
	decls := rsDoctorDeclarations()
	require.Len(t, decls, 2)
	assert.Equal(t, lifecycleDoctorName, decls[0].Name)
	assert.Equal(t, rsRuntimeDoctorName, decls[1].Name)
	assert.Equal(t, rpc.DoctorPhaseRuntime, decls[1].Phase)
	assert.ElementsMatch(t, []string{
		codeDoctorBGPNLRIUnsplittable,
		codeDoctorBGPRIBGateUnannounced,
		codeDoctorBGPReplayUnclaimed,
		codeDoctorBGPSessionReadyFailed,
		codeDoctorBGPRSSourcePaused,
	}, decls[1].Codes)

	reg := registry.Lookup(rsPluginName)
	require.NotNil(t, reg)
	require.Len(t, reg.DoctorChecks, 1)
	assert.Equal(t, rsReplayStoreCheckName, reg.DoctorChecks[0].Name)
	assert.Equal(t, rpc.DoctorPhasePostConfig, reg.DoctorChecks[0].Phase)
	assert.Equal(t, []string{codeDoctorBGPRSReplayStoreAbsent}, reg.DoctorChecks[0].Codes)

	rs := &routeServer{peers: make(map[workerKey]*PeerState)}
	rows, err := rs.doctorCheck(rsRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, rows)

	_, err = rs.doctorCheck("bgp-rs-nonexistent")
	require.Error(t, err)
	assert.Contains(t, err.Error(), fixShowDoctor)
}

// TestDoctorRouteServerReplayStoreAbsent proves AC-15: bgp-rs-replay-store
// emits Warning under doctor-bgp-rs-replay-store-absent when bgp-rs is
// configured and bgp-adj-rib-in is not in the plugin registry, and stays quiet
// when bgp-adj-rib-in is present or bgp-rs is not configured.
//
// VALIDATES: AC-15 (rs/register.go, rs/doctor.go checkRSReplayStoreWith).
// PREVENTS: operators running bgp-rs without bgp-adj-rib-in receiving no warning that unicast peer-up replay is missing.
func TestDoctorRouteServerReplayStoreAbsent(t *testing.T) {
	rsCfg := parseRSConfigTree(t, `
bus {
	endpoint rs {
		internal bgp-rs;
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000 } }
}
`)
	plainCfg := parseRSConfigTree(t, `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000 } }
	peer p1 {
		connection { remote { ip 192.0.2.1 } local { ip auto } }
		session { asn { remote 65001 } }
	}
}
`)

	absent := func(string) bool { return false }
	present := func(name string) bool { return name == adjRIBInPluginName }

	// bgp-rs configured + adj-rib-in absent -> warning.
	diags := checkRSReplayStoreWith(registry.DoctorCheckContext{Tree: rsCfg}, absent)
	require.Len(t, diags, 1)
	assert.Equal(t, codeDoctorBGPRSReplayStoreAbsent, diags[0].Code)
	assert.Equal(t, doctorSeverityWarning, diags[0].Severity)
	assert.Contains(t, diags[0].Message, "bgp-adj-rib-in")
	assert.Contains(t, diags[0].Message, "FlowSpec")
	assert.Equal(t, fixShowPluginList, diags[0].Fix)

	// bgp-rs configured + adj-rib-in present -> clean.
	assert.Empty(t, checkRSReplayStoreWith(registry.DoctorCheckContext{Tree: rsCfg}, present))

	// Plain BGP without bgp-rs + adj-rib-in absent -> clean.
	assert.Empty(t, checkRSReplayStoreWith(registry.DoctorCheckContext{Tree: plainCfg}, absent))
}

// TestDoctorRouteServerNLRISplitFailed proves AC-5: opaque NLRI split/framing
// failures record per-peer count and last failure in bgp-rs-runtime under
// doctor-bgp-nlri-unsplittable, raise a transient event, and clear on peer down.
//
// VALIDATES: AC-5 (rs/server_inventory.go, rs/server_withdrawal.go, rs/doctor.go).
// PREVENTS: silent NLRI split drops missing from runtime doctor or leaking after peer reset.
func TestDoctorRouteServerNLRISplitFailed(t *testing.T) {
	logs := captureRSDoctorLogs(t)
	rs := newTestRouteServer(t)
	pub, q := startRSDoctorQueue(t, rs)

	key, err := newWorkerKey("192.0.2.11", 801, 51)
	require.NoError(t, err)
	rs.peers[key] = &PeerState{Address: "192.0.2.11", Up: true, RSClient: true, DestinationSession: 151}

	unregistered := family.Family{AFI: family.AFIIPv4, SAFI: 250}
	rs.recordNLRISplitFailure(key, unregistered, "no registered NLRI framer")
	rs.recordNLRISplitFailure(key, unregistered, "truncated opaque NLRI")
	q.Flush()

	rows := rs.runtimeDoctorCheck()
	require.Len(t, rows, 1)
	assert.Equal(t, codeDoctorBGPNLRIUnsplittable, rows[0].Code)
	assert.Equal(t, doctorSeverityWarning, rows[0].Severity)
	assert.Contains(t, rows[0].Message, "192.0.2.11")
	assert.Contains(t, rows[0].Message, "2 received NLRIs")
	assert.Contains(t, rows[0].Message, "truncated opaque NLRI")
	assert.Equal(t, "ze show bgp peer | limit ip 192.0.2.11 | recursive", rows[0].Fix)

	// Rate-limited within window: one transient event raised for the same peer+family.
	issues := pub.snapshot()
	require.Len(t, issues, 1)
	assert.Equal(t, codeDoctorBGPNLRIUnsplittable, issues[0].Code)
	assert.Contains(t, issues[0].Message, "192.0.2.11")

	// Also verify appendOpaqueRecords logs codeDoctorBGPNLRIUnsplittable on unregistered family.
	var splitFails []nlriInventoryFailure
	var scratch [64]byte
	unregWire, err := nlri.NewWireNLRI(unregistered, []byte{0x08, 0x0a}, false)
	require.NoError(t, err)
	_ = appendOpaqueRecords(nil, unregistered, unregistered.String(), unregWire, actionAdd, false, scratch[:], &splitFails, nil)
	require.Len(t, splitFails, 1)
	assert.Contains(t, logs.String(), "code="+codeDoctorBGPNLRIUnsplittable)

	// Peer reset / DOWN clears split failure state.
	require.NoError(t, rs.retained.Begin(key.owner, key.connectionID))
	rs.handleStateDown(key, 2001)
	assert.Empty(t, rs.runtimeDoctorCheck())
}

// TestDoctorRouteServerGateAndReplayClaim proves AC-8 and AC-14 for bgp-rs:
// gate-query failure reports doctor-bgp-rib-gate-unannounced until cleared by
// a flowspec-gate event; replay-claim refusal reports doctor-bgp-replay-unclaimed
// while an absent optional adj-rib-in (unknown command) does not.
//
// VALIDATES: AC-8 and AC-14 (rs/server.go, rs/server_handlers.go, rs/doctor.go).
// PREVENTS: hidden gate-query failure or duplicate peer-up replay warning regression.
func TestDoctorRouteServerGateAndReplayClaim(t *testing.T) {
	logs := captureRSDoctorLogs(t)
	rs := &routeServer{peers: make(map[workerKey]*PeerState)}

	// AC-8: gate-query failure, then cleared when flowspec-gate arrives.
	rs.recordGateQueryFailure(errors.New("bus closed"))
	rows := rs.runtimeDoctorCheck()
	require.Len(t, rows, 1)
	assert.Equal(t, codeDoctorBGPRIBGateUnannounced, rows[0].Code)
	assert.Equal(t, doctorSeverityWarning, rows[0].Severity)
	assert.Contains(t, rows[0].Message, "bgp-rs")
	assert.Equal(t, lifecycleDoctorFix, rows[0].Fix)

	gateEnv, err := json.Marshal(rpc.EventEnvelope{
		Namespace: ribevents.Namespace,
		Event:     ribevents.EventFlowSpecGate,
		Payload:   json.RawMessage(`{"command":"request bgp rib flowspec-gate"}`),
	})
	require.NoError(t, err)
	assert.True(t, rs.noteGateCommands(string(gateEnv)))
	assert.Empty(t, rs.runtimeDoctorCheck())

	// AC-14: claim-replay failure records and logs codeDoctorBGPReplayUnclaimed.
	rs.dispatchCommandHook = func(string, []string, string) (string, json.RawMessage, error) {
		return statusError, nil, errors.New("claim refused")
	}
	rs.claimReplayOwnership()
	rows = rs.runtimeDoctorCheck()
	require.Len(t, rows, 1)
	assert.Equal(t, codeDoctorBGPReplayUnclaimed, rows[0].Code)
	assert.Equal(t, doctorSeverityWarning, rows[0].Severity)
	assert.Contains(t, rows[0].Message, "peer-up routes may be announced twice")
	assert.Equal(t, lifecycleDoctorFix, rows[0].Fix)
	assert.Contains(t, logs.String(), "code="+codeDoctorBGPReplayUnclaimed)

	// Absent optional adj-rib-in (unknown command) clears AC-14 (covered by AC-15).
	rs.dispatchCommandHook = func(string, []string, string) (string, json.RawMessage, error) {
		return statusError, nil, errors.New(errUnknownCommandMarker)
	}
	rs.claimReplayOwnership()
	assert.Empty(t, rs.runtimeDoctorCheck())
}

// TestDoctorRouteServerReplayAndSessionReady proves AC-17 and AC-18 for bgp-rs:
// failed replay records into actor.replayFailure (bgp-rs-lifecycle) and raises
// a recent event; missing peer-up receipt (initialReplay == 0) or failed
// session-ready delivery records into bgp-rs-runtime under
// doctor-bgp-session-ready-failed and raises a recent event; peer down clears both.
//
// VALIDATES: AC-17 and AC-18 (rs/server_handlers.go, rs/source_lifetime.go, rs/doctor.go).
// PREVENTS: hidden peer-up replay failure or permanently fenced destination peer.
func TestDoctorRouteServerReplayAndSessionReady(t *testing.T) {
	logs := captureRSDoctorLogs(t)
	rs := newTestRouteServer(t)
	pub, q := startRSDoctorQueue(t, rs)

	key, err := newWorkerKey("192.0.2.21", 811, 61)
	require.NoError(t, err)
	rs.peers[key] = &PeerState{
		Address:            "192.0.2.21",
		Up:                 true,
		RSClient:           true,
		DestinationSession: 161,
		ReplayGen:          1,
	}

	// AC-17: failReplay records into bgp-rs-lifecycle and raises event.
	rs.failReplay(key, 1, errors.New("original peer-up replay did not cover its captured cut"))
	q.Flush()

	lifecycleRows, err := rs.doctorCheck(lifecycleDoctorName)
	require.NoError(t, err)
	require.Len(t, lifecycleRows, 1)
	assert.Equal(t, lifecycleDoctorCode, lifecycleRows[0].Code)
	assert.Contains(t, lifecycleRows[0].Message, "192.0.2.21")

	// AC-18: signalSessionReady with initialReplay == 0 records owed readiness + raises event.
	target := rpc.ForwardTarget{Destination: "192.0.2.21", DestinationOwner: 811, DestinationSession: 161}
	err = rs.signalSessionReady(t.Context(), target, 0)
	require.Error(t, err)
	q.Flush()

	runtimeRows := rs.runtimeDoctorCheck()
	require.Len(t, runtimeRows, 1)
	assert.Equal(t, codeDoctorBGPSessionReadyFailed, runtimeRows[0].Code)
	assert.Equal(t, doctorSeverityWarning, runtimeRows[0].Severity)
	assert.Contains(t, runtimeRows[0].Message, "192.0.2.21")
	assert.Contains(t, runtimeRows[0].Message, "delayed behind the replay fence")
	assert.Contains(t, runtimeRows[0].Message, "live forwards for this peer, and an End-of-RIB that is not sent yet, stay delayed behind the replay fence until it falls")
	assert.Equal(t, "ze show bgp peer | limit ip 192.0.2.21 | recursive", runtimeRows[0].Fix)

	issues := pub.snapshot()
	require.Len(t, issues, 2)
	assert.Equal(t, lifecycleDoctorCode, issues[0].Code)
	assert.Equal(t, codeDoctorBGPSessionReadyFailed, issues[1].Code)
	assert.Contains(t, logs.String(), "code="+codeDoctorBGPSessionReadyFailed)

	// Peer reset / DOWN clears both findings.
	require.NoError(t, rs.retained.Begin(key.owner, key.connectionID))
	rs.handleStateDown(key, 3001)
	lifecycleRows, err = rs.doctorCheck(lifecycleDoctorName)
	require.NoError(t, err)
	assert.Empty(t, lifecycleRows)
	assert.Empty(t, rs.runtimeDoctorCheck())
}

// TestDoctorRouteServerSourcePausedBoundary proves AC-23 and its 1-second
// numeric boundary: a source paused in pausedPeers or workerPool.inBackpressure
// for 999ms is NOT reported, at 1s (1000ms) IS reported under
// doctor-bgp-rs-source-paused naming source and duration, workerPool.backpressure
// alone is never read, and resuming clears the finding.
//
// VALIDATES: AC-23 boundary (999ms not reported, 1s reported) and inBackpressure-only read.
// PREVENTS: transient backpressure noise under 1s or reading clear-on-read backpressure map.
func TestDoctorRouteServerSourcePausedBoundary(t *testing.T) {
	t0 := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	clk := newRSDoctorFakeClock(t0)
	wp := newWorkerPool(func(workerKey, workItem) {}, poolConfig{clk: clk})
	t.Cleanup(wp.Stop)

	rs := &routeServer{
		peers:       make(map[workerKey]*PeerState),
		workers:     wp,
		clk:         clk,
		pausedPeers: make(map[workerKey]bool),
		pausedSince: make(map[workerKey]time.Time),
	}

	keyPaused, err := newWorkerKey("192.0.2.31", 901, 71)
	require.NoError(t, err)
	keyBP, err := newWorkerKey("192.0.2.32", 902, 72)
	require.NoError(t, err)
	keyClearOnReadOnly, err := newWorkerKey("192.0.2.33", 903, 73)
	require.NoError(t, err)

	// Seed pausedPeers and inBackpressure at t0; seed backpressure (clear-on-read) alone for a third key.
	rs.mu.Lock()
	rs.pausedPeers[keyPaused] = true
	rs.pausedSince[keyPaused] = t0
	rs.mu.Unlock()
	wp.inBackpressure.Store(keyBP, t0)
	wp.backpressure.Store(keyClearOnReadOnly, true)

	// Boundary below: 999ms must NOT report either source.
	clk.Advance(999 * time.Millisecond)
	assert.Empty(t, rs.runtimeDoctorCheck(), "pause of 999ms must not be reported")

	// Exact boundary: 1000ms (1s) MUST report both pausedPeers and inBackpressure sources,
	// and MUST NOT report keyClearOnReadOnly.
	clk.Advance(1 * time.Millisecond)
	rows := rs.runtimeDoctorCheck()
	require.Len(t, rows, 2)
	assert.Equal(t, codeDoctorBGPRSSourcePaused, rows[0].Code)
	assert.Equal(t, doctorSeverityWarning, rows[0].Severity)
	assert.Equal(t, lifecycleDoctorFix, rows[0].Fix)
	assert.Contains(t, rows[0].Message, "192.0.2.31")
	assert.Contains(t, rows[0].Message, "1s")

	assert.Equal(t, codeDoctorBGPRSSourcePaused, rows[1].Code)
	assert.Equal(t, doctorSeverityWarning, rows[1].Severity)
	assert.Equal(t, lifecycleDoctorFix, rows[1].Fix)
	assert.Contains(t, rows[1].Message, "192.0.2.32")
	assert.Contains(t, rows[1].Message, "1s")

	// Confirm workerPool.backpressure was NEVER touched or cleared by doctor.
	assert.True(t, wp.backpressureDetected(keyClearOnReadOnly), "doctor must never read or clear workerPool.backpressure")

	// Clearing pausedPeers and inBackpressure removes the findings.
	rs.mu.Lock()
	delete(rs.pausedPeers, keyPaused)
	delete(rs.pausedSince, keyPaused)
	rs.mu.Unlock()
	wp.inBackpressure.Delete(keyBP)
	assert.Empty(t, rs.runtimeDoctorCheck())
}

// TestDoctorRouteServerTransientEvents proves AC-19, AC-20, AC-21, AC-22,
// AC-24, AC-73, and AC-74 for bgp-rs: engine call refusal, validation relay
// failure, FlowSpec out-of-order release, discarded announcement (warning) vs
// withdrawal (error), untracked withdrawal inventory (unknown context),
// invalid text event refusal, and worker panic all emit coded logs and raise
// the exact doctor event codes through rs.issues.
//
// VALIDATES: AC-19, AC-20, AC-21, AC-22, AC-24, AC-73, AC-74.
// PREVENTS: uncoded Warn/Error lines or transient route-server faults failing to reach the daemon bus.
func TestDoctorRouteServerTransientEvents(t *testing.T) {
	logs := captureRSDoctorLogs(t)
	rs := &routeServer{
		peers:             make(map[workerKey]*PeerState),
		releaseCachedHook: func([]uint64) {},
	}
	pub, q := startRSDoctorQueue(t, rs)

	key, err := newWorkerKey("192.0.2.41", 911, 81)
	require.NoError(t, err)
	rs.peers[key] = &PeerState{Address: "192.0.2.41", Up: true, RSClient: true, DestinationSession: 181}

	// AC-19: logEngineCallFailure raises doctor-bgp-forward-refused.
	rs.logEngineCallFailure("captured cached forward failed", errors.New("engine refused write"), "ids", 3)

	// AC-20: validation replay failure raises doctor-bgp-validation-relay-failed.
	rs.reportValidationRelayFailed("192.0.2.41", "192.0.2.42", "10.0.0.0/24", 1, errors.New("relay rejected"))

	// AC-21: releaseParkedValidations raises doctor-bgp-rs-flowspec-out-of-order.
	flowSpecV4 := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	batch := rs.workerBatch(key)
	batch.parked = []parkedValidation{{
		route: ribevents.ValidationRoute{Peer: netip.MustParseAddr("192.0.2.41"), Family: flowSpecV4},
		msgID: 99,
	}}
	rs.releaseParkedValidations(key)

	// AC-22: discarded announcement raises warning; discarded withdrawal raises error.
	ipv4 := map[family.Family]bool{family.IPv4Unicast: true}
	rs.forwardUpdate(key, "192.0.2.41", updateFacts{msgID: 10, families: ipv4})
	rs.forwardUpdate(key, "192.0.2.41", updateFacts{msgID: 11, families: ipv4, withdraws: true})

	// AC-24: processForward with unknown encoding context raises doctor-bgp-withdrawal-untracked.
	unknownCtx := bgpctx.ContextID(65000)
	body := []byte{0x00, 0x00, 0x00, 0x00, 0x18, 10, 0, 1}
	rs.processForward(key, workItem{
		msgID:      12,
		sourcePeer: "192.0.2.41",
		msg:        &bgptypes.RawMessage{RawBytes: body, WireUpdate: wireu.NewWireUpdate(body, unknownCtx)},
	})

	// AC-73: dispatchText parse error raises doctor-internal-defect.
	rs.dispatchText("not a valid bgp text line")

	// AC-74: worker handler panic raises doctor-internal-defect.
	panicPool := newWorkerPool(func(workerKey, workItem) { panic("simulated worker defect") }, poolConfig{issues: q})
	t.Cleanup(panicPool.Stop)
	panicPool.safeHandle(key, workItem{msgID: 13})

	q.Flush()
	issues := pub.snapshot()

	var sawForwardRefused, sawValidationFailed, sawFlowSpecOOO, sawDiscardWarn, sawDiscardErr, sawWithdrawalErr, sawInternalDefect bool
	for _, iss := range issues {
		switch iss.Code {
		case codeDoctorBGPForwardRefused:
			sawForwardRefused = true
		case codeDoctorBGPValidationRelayFailed:
			sawValidationFailed = true
			assert.Contains(t, iss.Message, "192.0.2.42")
			assert.Contains(t, iss.Message, "1 route")
		case codeDoctorBGPRSFlowSpecOutOfOrder:
			sawFlowSpecOOO = true
			assert.Contains(t, iss.Message, "192.0.2.41")
		case codeDoctorBGPRSForwardDiscarded:
			if iss.Severity == rpc.ReportWarning {
				sawDiscardWarn = true
			}
			if iss.Severity == rpc.ReportError {
				sawDiscardErr = true
			}
		case codeDoctorBGPWithdrawalUntracked:
			sawWithdrawalErr = true
			assert.Equal(t, rpc.ReportError, iss.Severity)
			assert.Equal(t, "ze request peer 192.0.2.41 teardown 4", iss.Fix)
		case diagnostic.CodeDoctorInternalDefect:
			sawInternalDefect = true
		}
	}

	assert.True(t, sawForwardRefused, "AC-19 forward refused event must be raised")
	assert.True(t, sawValidationFailed, "AC-20 validation relay failed event must be raised")
	assert.True(t, sawFlowSpecOOO, "AC-21 FlowSpec out-of-order event must be raised")
	assert.True(t, sawDiscardWarn, "AC-22 discarded announcement must raise warning event")
	assert.True(t, sawDiscardErr, "AC-22 discarded withdrawal must raise error event")
	assert.True(t, sawWithdrawalErr, "AC-24 untracked withdrawal must raise error event")
	assert.True(t, sawInternalDefect, "AC-73/AC-74 internal defect event must be raised")

	logOut := logs.String()
	assert.Contains(t, logOut, "code="+codeDoctorBGPForwardRefused)
	assert.Contains(t, logOut, "code="+codeDoctorBGPValidationRelayFailed)
	assert.Contains(t, logOut, "code="+codeDoctorBGPRSFlowSpecOutOfOrder)
	assert.Contains(t, logOut, "code="+codeDoctorBGPRSForwardDiscarded)
	assert.Contains(t, logOut, "code="+codeDoctorBGPWithdrawalUntracked)
	assert.Contains(t, logOut, "code="+diagnostic.CodeDoctorInternalDefect)
}

// TestRouteServerResetFixNamesTheInstance has the route server of network instance blue
// fail to record the routes of an UPDATE, and give up a replay for a source that the
// receive store is behind for.
//
// VALIDATES: the fix of each report resets the peer in its instance, and the second one
// resets the source and then the client there. Both messages name the instance.
// PREVENTS: a fix that resets the peer of the same address in the default instance.
func TestRouteServerResetFixNamesTheInstance(t *testing.T) {
	rs := &routeServer{networkInstance: "blue"}
	pub, q := startRSDoctorQueue(t, rs)

	rs.reportWithdrawalUntracked("192.0.2.41", family.IPv4Unicast, "truncated prefix", 1)
	client, err := newWorkerKey("192.0.2.42", 912, 82)
	require.NoError(t, err)
	rs.raiseReplayFailure(client, &ribevents.ReplaySourcesBehindError{Store: []netip.Addr{netip.MustParseAddr("192.0.2.41")}})

	q.Flush()
	issues := pub.snapshot()
	require.Len(t, issues, 2)
	for _, issue := range issues {
		assert.Contains(t, issue.Message, "peer "+issue.Subject+" of network instance blue")
	}
	const source = "ze request network instance blue peer 192.0.2.41 teardown 4"
	assert.Equal(t, source, issues[0].Fix)
	assert.Equal(t, source+" && ze request network instance blue peer 192.0.2.42 teardown 4", issues[1].Fix)
}

// TestBGPPluginRuntimeChecksAnswerBothTransports proves AC-71: bgp-rs answers
// its Stage 1 runtime doctor checks identically on both internal (DirectBridge)
// and forked (RPC) transports.
//
// VALIDATES: A-1 and AC-71 (rs/server.go, rs/doctor.go).
// PREVENTS: Stage 1 declaration refusal or runtime checks failing over forked RPC transport.
func TestBGPPluginRuntimeChecksAnswerBothTransports(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			engine := pluginengine.Start(t, transport, RunRouteServer)
			rows, err := engine.DoctorCheck(ctx, rsRuntimeDoctorName)
			require.NoError(t, err)
			assert.Empty(t, rows)

			lifecycleRows, err := engine.DoctorCheck(ctx, lifecycleDoctorName)
			require.NoError(t, err)
			assert.Empty(t, lifecycleRows)
		})
	}
}
