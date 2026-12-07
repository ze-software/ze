// Design: docs/architecture/doctor-and-health-checks.md -- unit tests for bgp-rib runtime health and transient doctor checks.
// Related: doctor_runtime.go, doctor_codes.go, rib_unstorable.go, rib_received_drop.go, rib_bestchange.go, rib_flowspec_validation.go, rib_commands.go, rib_replay.go, rib_remote.go.
package rib

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// recordingIssuePublisher records all RaiseIssue and ClearIssue calls made by
// an issuequeue.Queue for deterministic unit-test assertions.
type recordingIssuePublisher struct {
	mu      sync.Mutex
	raised  []sdk.Issue
	cleared []struct{ code, subject string }
}

func (p *recordingIssuePublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	p.raised = append(p.raised, issue)
	p.mu.Unlock()
	return nil
}

func (p *recordingIssuePublisher) ClearIssue(_ context.Context, code, subject string) error {
	p.mu.Lock()
	p.cleared = append(p.cleared, struct{ code, subject string }{code: code, subject: subject})
	p.mu.Unlock()
	return nil
}

func (p *recordingIssuePublisher) issues() []sdk.Issue {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]sdk.Issue, len(p.raised))
	copy(out, p.raised)
	return out
}

func attachTestIssues(t *testing.T, r *RIBManager) *recordingIssuePublisher {
	t.Helper()
	pub := &recordingIssuePublisher{}
	q := issuequeue.Start(pub)
	r.issues = q
	t.Cleanup(q.Stop)
	return pub
}

// failingEventBus fails Emit for every event matching failType (or all events
// when failType is empty).
type failingEventBus struct {
	failType string
	err      error
}

func (b *failingEventBus) Emit(_, eventType string, _ any) (int, error) {
	if b.failType == "" || b.failType == eventType {
		return 0, b.err
	}
	return 0, nil
}

func (b *failingEventBus) Subscribe(_, _ string, _ func(any)) func() {
	return func() {}
}

func newDirectBridgePlugin(t *testing.T, dispatch func(context.Context, string, json.RawMessage) (json.RawMessage, error)) *sdk.Plugin {
	t.Helper()
	clientSide, engineSide := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDeliverEvents(func([]string) error { return nil })
	bridge.SetDispatchRPC(dispatch)
	bridge.SetReady()
	conn := rpc.NewBridgedConn(clientSide, bridge)
	p := sdk.NewWithConn(pluginName, conn)
	t.Cleanup(func() {
		_ = p.Close()
		_ = engineSide.Close()
	})
	return p
}

func assertSingleCommandFix(t *testing.T, fix string) {
	t.Helper()
	require.NotEmpty(t, fix, "Diagnostic.Fix must name a command")
	assert.NotContains(t, fix, "\n", "Diagnostic.Fix must be one command alone on its own line")
	assert.True(t, strings.HasPrefix(fix, "ze "), "Diagnostic.Fix %q must start with a ze command", fix)
}

// VALIDATES: all bgp-rib runtime health doctor codes and transient event codes
// are registered with diagnostic metadata and declared in Stage 1 checks, and a
// clean RIBManager produces zero runtime-health diagnostics.
// PREVENTS: unregistered doctor codes or false-positive findings on a clean RIB.
func TestDoctorRuntimeHealthDeclarationAndCodes(t *testing.T) {
	decl := runtimeHealthDoctorDeclaration()
	require.Equal(t, runtimeHealthDoctorName, decl.Name)
	require.Equal(t, rpc.DoctorPhaseRuntime, decl.Phase)

	expectedRuntimeCodes := []string{
		codeDoctorBGPFamilyUnstorable,
		codeDoctorBGPNLRIUnsplittable,
		codeDoctorBGPRIBGateUnannounced,
		codeDoctorBGPBestChangeUntracked,
		codeDoctorBGPNextHopSelfExcluded,
		codeDoctorBGPSessionReadyFailed,
	}
	for _, code := range expectedRuntimeCodes {
		assert.Contains(t, decl.Codes, code)
		meta := diagnostic.Lookup(code)
		require.NotNil(t, meta, "code %s must be registered in diagnostic.Lookup", code)
		assert.NotEmpty(t, meta.Title)
		assert.NotEmpty(t, meta.Description)
	}

	registeredEvents := diagnostic.EventCodes()
	for _, ev := range doctorEventCodes {
		assert.Contains(t, registeredEvents, ev.Code)
		meta := diagnostic.Lookup(ev.Code)
		require.NotNil(t, meta, "event code %s must be registered in diagnostic.Lookup", ev.Code)
		assert.NotEmpty(t, meta.Title)
		assert.NotEmpty(t, meta.Description)
	}

	r := newTestRIBManager(t)
	findings, err := r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings, "a clean RIBManager must report no runtime health findings")
}

// VALIDATES: AC-4 (doctor-bgp-family-unstorable): reporting an unstorable
// family logs codeDoctorBGPFamilyUnstorable and surfaces a deterministic
// warning row per (peer, family) naming peer, family, what is lost, and a
// single-line command Fix.
// PREVENTS: silently dropping negotiated families without doctor visibility.
func TestDoctorFamilyUnstorable(t *testing.T) {
	unstorable := family.Family{AFI: family.AFIIPv4, SAFI: 250}
	require.False(t, nlrisplit.Supported(unstorable), "fixture family must have no splitter")

	logs := captureRIBLogs(t)
	r := newTestRIBManager(t)

	findings, err := r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	r.reportUnstorableFamily("192.0.2.2", unstorable)
	r.reportUnstorableFamily("192.0.2.2", unstorable) // duplicate must warn once
	r.reportUnstorableFamily("192.0.2.1", unstorable)

	assert.Equal(t, 2, logs.count(t, "WARN", codeDoctorBGPFamilyUnstorable))

	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 2)

	for i, peer := range []string{"192.0.2.1", "192.0.2.2"} {
		f := findings[i]
		assert.Equal(t, codeDoctorBGPFamilyUnstorable, f.Code)
		assert.Equal(t, doctorSeverityWarning, f.Severity)
		assert.Contains(t, f.Message, peer)
		assert.Contains(t, f.Message, unstorable.String())
		assert.Contains(t, f.Message, "not stored")
		assert.Contains(t, f.Message, "selected")
		assert.Contains(t, f.Message, "shown")
		assert.Contains(t, f.Message, "re-sent")
		assert.Equal(t, fixUnstorableFamily, f.Fix)
		assertSingleCommandFix(t, f.Fix)
	}
}

// VALIDATES: AC-5 (received-update-dropped half): JSON and structured UPDATEs
// dropped before reaching the RIB increment their receivedDropReason counter,
// log codeDoctorBGPReceivedUpdateDropped, and surface in receivedDropDoctorCheck.
// PREVENTS: uncoded Warn lines when handleReceived or handleReceivedStructured
// drops an UPDATE before storing it.
func TestDoctorReceivedUpdateDropped(t *testing.T) {
	logs := captureRIBLogs(t)
	r := newTestRIBManager(t)

	// Empty peer address (JSON).
	r.handleReceived(&Event{})
	// Invalid peer address (structured).
	r.handleReceivedStructured(&rpc.StructuredEvent{
		EventType:   rpc.EventKindUpdate,
		PeerAddress: "not-an-ip",
	})
	// Unknown peer AS (JSON).
	peerJSON, err := json.Marshal(PeerInfoJSON{Remote: PeerRemoteInfo{Address: "192.0.2.10"}})
	require.NoError(t, err)
	r.handleReceived(&Event{Peer: peerJSON})
	// Missing raw fields (JSON).
	peerWithAS, err := json.Marshal(PeerInfoJSON{Remote: PeerRemoteInfo{Address: "192.0.2.11", AS: 65001}})
	require.NoError(t, err)
	r.handleReceived(&Event{
		Peer:      peerWithAS,
		FamilyOps: map[family.Family][]FamilyOperation{family.IPv4Unicast: {{}}},
	})
	// Invalid next hop in handleReceivedPool.
	r.peerMu.Lock()
	r.handleReceivedPool(&Event{
		PeerOwner:         7,
		RawAttributeBytes: makeAttrBytes([4]byte{192, 0, 2, 1}),
		RawNLRIBytes:      map[family.Family][]byte{family.IPv4Unicast: ipv4Prefix(24, 10, 0, 0)},
		FamilyOps: map[family.Family][]FamilyOperation{
			family.IPv4Unicast: {{Action: routeaction.Add, NextHop: "bad-next-hop"}},
		},
	}, netip.MustParseAddr("192.0.2.12"), nil)
	r.peerMu.Unlock()

	assert.Equal(t, uint64(2), r.receivedDrops.count[receivedDropBadPeerAddress].Load())
	assert.Equal(t, uint64(1), r.receivedDrops.count[receivedDropNoPeerAS].Load())
	assert.Equal(t, uint64(1), r.receivedDrops.count[receivedDropMissingRawFields].Load())
	assert.Equal(t, uint64(1), r.receivedDrops.count[receivedDropInvalidNextHop].Load())
	assert.GreaterOrEqual(t, logs.count(t, "WARN", codeDoctorBGPReceivedUpdateDropped), 4)

	findings, err := r.doctorCheck(receivedDropDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 4)
	for _, f := range findings {
		assert.Equal(t, codeDoctorBGPReceivedUpdateDropped, f.Code)
		assert.Equal(t, doctorSeverityWarning, f.Severity)
		assert.Equal(t, receivedDropFix, f.Fix)
		assertSingleCommandFix(t, f.Fix)
	}
}

// VALIDATES: AC-5 (doctor-bgp-nlri-unsplittable): malformed NLRI sections in
// insertPoolNLRIs, removePoolNLRIs, handleReceivedStructured, and
// reconcileReceivedNLRIs log codeDoctorBGPNLRIUnsplittable, raise a transient
// event via issuequeue, report per-peer count/family/error in
// runtimeHealthDoctorCheck, and clear when the peer resets/disconnects.
// PREVENTS: silent or uncoded NLRI split failures and stale findings after reset.
func TestDoctorNLRIUnsplittable(t *testing.T) {
	logs := captureRIBLogs(t)
	r := newTestRIBManager(t)
	pub := attachTestIssues(t, r)

	peerAddr := "192.0.2.20"
	peerRIB := storage.NewPeerRIB(peerAddr)
	// Truncated IPv4 NLRI: prefix length 24 requires 3 bytes, only 1 follows.
	truncated := []byte{24, 10}
	ok := r.insertPoolNLRIs(peerRIB, family.IPv4Unicast, truncated, makeAttrBytes([4]byte{192, 0, 2, 20}), false, 1, 0, 0, false, nil)
	assert.False(t, ok)

	ok = r.removePoolNLRIs(peerRIB, family.IPv4Unicast, truncated, false)
	assert.False(t, ok)

	r.reconcileReceivedNLRIs(peerAddr, family.IPv4Unicast, truncated, false, false)

	// Also exercise the structured receive path with a truncated NLRI section.
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	// UPDATE: withdrawn len 0, attrs len 14 (ORIGIN+AS_PATH+NEXT_HOP), truncated NLRI {24, 10}.
	badUpdate := []byte{
		0x00, 0x00,
		0x00, 0x0e,
		0x40, 0x01, 0x01, 0x00,
		0x40, 0x02, 0x00,
		0x40, 0x03, 0x04, 0xc0, 0x00, 0x02, 0x15,
		24, 10,
	}
	wu := wireu.NewWireUpdate(badUpdate, ctxID)
	wu.SetSourceOwner(21)
	attrs, err := wu.Attrs()
	require.NoError(t, err)
	r.handleReceivedStructured(&rpc.StructuredEvent{
		EventType:    rpc.EventKindUpdate,
		PeerOwner:    21,
		ConnectionID: 99,
		PeerAddress:  "192.0.2.21",
		PeerAS:       rpc.RemoteASOf(65001),
		LocalAS:      65000,
		RawMessage: &bgptypes.RawMessage{
			Type:        msgtype.TypeUPDATE,
			SourceOwner: 21,
			RawBytes:    badUpdate,
			WireUpdate:  wu,
			AttrsWire:   attrs,
		},
	})

	r.issues.Flush()
	assert.Equal(t, 4, logs.count(t, "WARN", codeDoctorBGPNLRIUnsplittable))

	raised := pub.issues()
	require.Len(t, raised, 2, "one transient raise per peer within the rate-limit window")
	for _, iss := range raised {
		assert.Equal(t, codeDoctorBGPNLRIUnsplittable, iss.Code)
		assert.Equal(t, rpc.ReportError, iss.Severity)
		assert.Contains(t, iss.Message, family.IPv4Unicast.String())
		assertSingleCommandFix(t, iss.Fix)
	}

	findings, err := r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 2)
	assert.Equal(t, codeDoctorBGPNLRIUnsplittable, findings[0].Code)
	assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "192.0.2.20")
	assert.Contains(t, findings[0].Message, "3 received NLRI split failures")
	assert.Contains(t, findings[0].Message, family.IPv4Unicast.String())
	assert.Equal(t, "ze show bgp peer | limit peer 192.0.2.20 | extensive", findings[0].Fix)
	assert.Contains(t, findings[1].Message, "192.0.2.21")
	assert.Contains(t, findings[1].Message, "1 received NLRI split failure")

	// Peer disconnect clears only that peer's active split-failure row.
	r.peerMu.Lock()
	r.peerUp[21] = true
	if r.peerMeta[21] == nil {
		r.peerMeta[21] = &peerMetadata{}
	}
	r.peerMeta[21].Session = 210
	r.peerUp[20] = true
	r.peerMeta[20] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.20"), Session: 200}
	r.peerMu.Unlock()

	r.handleStructuredState(&rpc.StructuredEvent{
		EventType:          rpc.EventKindState,
		PeerOwner:          21,
		DestinationSession: 210,
		PeerAddress:        "192.0.2.21",
		State:              rpc.SessionStateDown,
	})
	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "192.0.2.20")

	r.handleState(&Event{
		PeerOwner:          20,
		DestinationSession: 200,
		Peer:               []byte(`{"state":"down","remote":{"address":"192.0.2.20"}}`),
	})
	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)
}

// VALIDATES: AC-8 (doctor-bgp-rib-gate-unannounced): FlowSpec gate announce
// failure and validation gate-query failure record state on RIBManager, log
// codeDoctorBGPRIBGateUnannounced, report Warning findings in
// runtimeHealthDoctorCheck naming the gate and lacking readers, and clear once
// a subsequent announce/query succeeds or a validation-gate event arrives.
// PREVENTS: silent gate-announcement failures leaving remote readers fail-closed.
func TestDoctorRIBGateUnannounced(t *testing.T) {
	logs := captureRIBLogs(t)
	var failEmit bool
	var mu sync.Mutex
	p := newDirectBridgePlugin(t, func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		mu.Lock()
		shouldFail := failEmit
		mu.Unlock()
		if method == rpc.MethodEmitEvent && shouldFail {
			return nil, errors.New("engine bus unavailable")
		}
		return json.RawMessage(`{"delivered":1}`), nil
	})
	r := newRIBManager(p)

	mu.Lock()
	failEmit = true
	mu.Unlock()

	// Gate query received via dispatchText triggers announceFlowSpecGate and logs coded Error.
	gateQueryJSON, err := json.Marshal(rpc.EventEnvelope{
		Namespace: ribevents.Namespace,
		Event:     ribevents.EventGateQuery,
		Payload:   json.RawMessage(`{}`),
	})
	require.NoError(t, err)
	r.dispatchText(string(gateQueryJSON))
	assert.Equal(t, 1, logs.count(t, "ERROR", codeDoctorBGPRIBGateUnannounced))

	require.Error(t, r.askGateOwners())

	findings, err := r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 2)
	assert.Equal(t, codeDoctorBGPRIBGateUnannounced, findings[0].Code)
	assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "FlowSpec gate")
	assert.Contains(t, findings[0].Message, "bgp-rr")
	assertSingleCommandFix(t, findings[0].Fix)

	assert.Equal(t, codeDoctorBGPRIBGateUnannounced, findings[1].Code)
	assert.Equal(t, doctorSeverityWarning, findings[1].Severity)
	assert.Contains(t, findings[1].Message, "validation gate-query")
	assert.Contains(t, findings[1].Message, "bgp-adj-rib-in")
	assertSingleCommandFix(t, findings[1].Fix)

	// Recovery: later announceFlowSpecGate and askGateOwners succeed and clear findings.
	mu.Lock()
	failEmit = false
	mu.Unlock()

	require.NoError(t, r.announceFlowSpecGate())
	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1, "only gate-query failure remains")
	assert.Contains(t, findings[0].Message, "validation gate-query")

	require.NoError(t, r.askGateOwners())
	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)
}

// VALIDATES: AC-9 (doctor-bgp-best-change-untracked): tripping each
// bestPrevInterner overflow latch (peers, next hops, metrics) logs Error under
// codeDoctorBGPBestChangeUntracked and surfaces an Error finding in
// runtimeHealthDoctorCheck naming every full table.
// PREVENTS: silent interner saturation dropping best-path updates without a
// doctor error.
func TestDoctorBestChangeUntracked(t *testing.T) {
	logs := captureRIBLogs(t)
	r := newTestRIBManager(t)

	findings, err := r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	// Pre-fill each reverse table to internerCap without allocating 65k map keys.
	r.bestPathInterner.peers = make([]string, internerCap)
	r.bestPathInterner.peerOwners = make([]uint64, internerCap)
	r.bestPathInterner.peerRefs = make([]uint64, internerCap)
	_, ok := r.bestPathInterner.internPeer(bestPeer{owner: 1, address: "192.0.2.1"})
	assert.False(t, ok)

	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPBestChangeUntracked, findings[0].Code)
	assert.Equal(t, doctorSeverityError, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "peers")
	assert.NotContains(t, findings[0].Message, "next hops")
	assertSingleCommandFix(t, findings[0].Fix)

	r.bestPathInterner.nextHops = make([]netip.Addr, internerCap)
	_, ok = r.bestPathInterner.internNextHop(netip.MustParseAddr("192.0.2.2"))
	assert.False(t, ok)

	r.bestPathInterner.metrics = make([]bestPathMetrics, internerCap)
	_, ok = r.bestPathInterner.internMetric(bestPathMetrics{MED: 42})
	assert.False(t, ok)

	assert.Equal(t, 3, logs.count(t, "ERROR", codeDoctorBGPBestChangeUntracked))

	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPBestChangeUntracked, findings[0].Code)
	assert.Equal(t, doctorSeverityError, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "peers")
	assert.Contains(t, findings[0].Message, "next hops")
	assert.Contains(t, findings[0].Message, "metrics")
}

// VALIDATES: AC-10 (doctor-bgp-rib-event-not-emitted): emit failures on
// best-change, replay best-change, replay-complete, validation-change, and
// flowspec-change (plus missing-attribute best-change reporting) all log
// codeDoctorBGPRIBEventNotEmitted and raise transient sdk.Issue events naming
// the event type and diverging consumers.
// PREVENTS: EventBus failures or missing attributes going unreported to
// doctor-recent-events.
func TestDoctorRIBEventNotEmitted(t *testing.T) {
	logs := captureRIBLogs(t)
	prevBus := getEventBus()
	t.Cleanup(func() {
		if prevBus != nil {
			SetEventBus(prevBus)
		} else {
			eventBusPtr.Store(nil)
		}
	})

	r := newTestRIBManager(t)
	pub := attachTestIssues(t, r)
	emitErr := errors.New("bus closed")

	// 1. publishBestChanges emit failure.
	SetEventBus(&failingEventBus{failType: ribevents.EventBestChange, err: emitErr})
	r.publishBestChanges([]bestChangeEntry{{Prefix: netip.MustParsePrefix("10.0.0.0/24")}}, family.IPv4Unicast)

	// 2. replayBestPaths: replay-complete emit failure (empty table emits ReplayComplete only).
	SetEventBus(&failingEventBus{failType: ribevents.EventReplayComplete, err: emitErr})
	r.replayBestPaths(&replay.Request{ReplayID: 42})

	// 3. replayBestPaths: best-change replay emit failure (seed one flowspec best winner).
	SetEventBus(&failingEventBus{failType: ribevents.EventBestChange, err: emitErr})
	fsFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	fsKey := ribevents.ValidationRoute{PeerOwner: 1, ConnectionID: 1, Family: fsFam, NLRI: "rule1"}
	r.flowSpec.Store(&flowSpecState{
		paths: map[ribevents.ValidationRoute]flowSpecVerdict{fsKey: {eligible: true}},
		best: map[flowSpecRule]*flowSpecWinner{
			{family: fsFam, nlri: "rule1"}: {key: fsKey, change: bestChangeEntry{NLRI: []byte("rule1")}},
		},
	})
	r.replayBestPaths(&replay.Request{ReplayID: 43})

	// 4. emitFlowSpecChanges validation-change emit failure & emitFlowSpec flowspec-change emit failure.
	SetEventBus(&failingEventBus{err: emitErr})
	r.emitFlowSpecChanges(nil, &flowSpecState{
		paths: map[ribevents.ValidationRoute]flowSpecVerdict{fsKey: {eligible: true}},
		best:  map[flowSpecRule]*flowSpecWinner{},
	})
	r.emitFlowSpec(&ribevents.FlowSpecChange{Family: fsFam, NLRI: []byte("rule1")})

	// 5. Missing attribute set on best change.
	r.reportEventNotEmitted(ribevents.EventBestChange, "BMP and Loc-RIB monitoring consumers",
		"best change published without its attribute set for prefix 10.0.0.0/24", errors.New("stale pool handle"))

	r.issues.Flush()
	assert.GreaterOrEqual(t, logs.count(t, "WARN", codeDoctorBGPRIBEventNotEmitted), 6)

	raised := pub.issues()
	require.GreaterOrEqual(t, len(raised), 6)
	seenSubjects := make(map[string]bool)
	for _, iss := range raised {
		assert.Equal(t, codeDoctorBGPRIBEventNotEmitted, iss.Code)
		assert.Equal(t, rpc.ReportError, iss.Severity)
		assert.Contains(t, iss.Message, "diverge")
		assert.Equal(t, fixShowErrors, iss.Fix)
		assertSingleCommandFix(t, iss.Fix)
		seenSubjects[iss.Subject] = true
	}
	assert.True(t, seenSubjects[ribevents.EventBestChange])
	assert.True(t, seenSubjects["best-change-replay"])
	assert.True(t, seenSubjects[ribevents.EventReplayComplete])
	assert.True(t, seenSubjects[ribevents.EventValidationChange])
	assert.True(t, seenSubjects[eventFlowSpecChange])
}

// VALIDATES: AC-11 (doctor-bgp-next-hop-self-excluded): excluding a route whose
// NEXT_HOP is this speaker's own address logs codeDoctorBGPNextHopSelfExcluded,
// reports a Warning per peer naming peer, prefix count, and next hop in
// runtimeHealthDoctorCheck, clears on route withdrawal and peer teardown, and
// stays bounded at maxTrackedUnresolvedNextHops.
// PREVENTS: invisible RFC 4271 Section 6.3 exclusions and unbounded tracker growth.
func TestDoctorNextHopSelfExcluded(t *testing.T) {
	logs := captureRIBLogs(t)
	peer1, peer2 := "192.0.2.30", "192.0.2.31"
	r, _ := selfNextHopRIB(t, netip.MustParseAddr("192.168.1.1"), peer1, peer2)
	fam := family.IPv4Unicast

	p1 := ipv4Prefix(24, 10, 10, 0)
	p2 := ipv4Prefix(24, 10, 10, 1)
	p3 := ipv4Prefix(24, 10, 10, 2)
	selfNH := makeAttrBytes(netip.MustParseAddr(selfAddr).As4())

	r.bgpPeers[1].Insert(fam, selfNH, p1)
	r.bgpPeers[1].Insert(fam, selfNH, p2)
	r.bgpPeers[2].Insert(fam, selfNH, p3)

	_, ok := r.checkBestPathChange(fam, p1, false, nil)
	assert.False(t, ok)
	_, ok = r.checkBestPathChange(fam, p2, false, nil)
	assert.False(t, ok)
	_, ok = r.checkBestPathChange(fam, p3, false, nil)
	assert.False(t, ok)

	assert.Equal(t, 3, logs.count(t, "WARN", codeDoctorBGPNextHopSelfExcluded))

	findings, err := r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 2)

	assert.Equal(t, codeDoctorBGPNextHopSelfExcluded, findings[0].Code)
	assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, peer1)
	assert.Contains(t, findings[0].Message, "2 prefixes")
	assert.Contains(t, findings[0].Message, selfAddr)
	assert.Equal(t, fixShowBGPRIB, findings[0].Fix)
	assertSingleCommandFix(t, findings[0].Fix)

	assert.Equal(t, codeDoctorBGPNextHopSelfExcluded, findings[1].Code)
	assert.Contains(t, findings[1].Message, peer2)
	assert.Contains(t, findings[1].Message, "1 prefix")
	assert.Contains(t, findings[1].Message, selfAddr)

	// Withdrawal of one prefix from peer1 reduces its count to 1.
	r.bgpPeers[1].Remove(fam, p1)
	_, _ = r.checkBestPathChange(fam, p1, false, nil)
	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 2)
	assert.Contains(t, findings[0].Message, "1 prefix excluded")

	// Peer teardown clears peer1 completely while keeping peer2.
	r.peerMu.Lock()
	r.peerUp[1] = true
	r.peerMeta[1].Session = 101
	r.peerMu.Unlock()
	r.handleStructuredState(&rpc.StructuredEvent{
		EventType:          rpc.EventKindState,
		PeerOwner:          1,
		DestinationSession: 101,
		PeerAddress:        peer1,
		State:              rpc.SessionStateDown,
	})
	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, peer2)

	// Verify bounded tracker cap: inserting beyond maxTrackedUnresolvedNextHops
	// caps individual map entries while counting overflow accurately.
	var tracker unresolvedNextHopTracker
	nh := netip.MustParseAddr(selfAddr)
	for i := range maxTrackedUnresolvedNextHops + 5 {
		pfx := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}), 32)
		tracker.reconcilePrefixRoute(fam, pfx, []unresolvedCandidate{{
			owner:         9,
			peerAddr:      peer2,
			displayPrefix: pfx.String(),
			nextHop:       nh,
		}})
	}
	assert.Equal(t, maxTrackedUnresolvedNextHops, len(tracker.entries))
	peers, _ := tracker.snapshotByPeer()
	require.Len(t, peers, 1)
	assert.Equal(t, peer2, peers[0].peerAddr)
	assert.True(t, peers[0].overflowed)
	assert.Greater(t, peers[0].count, maxTrackedUnresolvedNextHops)
}

// VALIDATES: AC-12 (doctor-bgp-inject-no-session): injecting an IPv4 route with
// an IPv6 next hop for a peer with no session, no encoding context, or a missing
// encoding context logs codeDoctorBGPInjectNoSession and raises a transient
// sdk.Issue naming the peer and that the extended-next-hop check was skipped.
// PREVENTS: skipped RFC 8950 capability checks going unreported.
func TestDoctorInjectNoSession(t *testing.T) {
	logs := captureRIBLogs(t)
	r := newTestRIBManager(t)
	pub := attachTestIssues(t, r)

	// Case 1: unknown peer (no active session).
	status, _, err := r.injectRoute("", []string{"192.0.2.40", "ipv4/unicast", "10.40.0.0/24", "nexthop", "2001:db8::40"})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	// Case 2: peer known in peerMeta with ContextID == 0.
	r.peerMu.Lock()
	r.peerMeta[41] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.41"), ContextID: 0}
	// Case 3: peer known in peerMeta with non-zero ContextID absent from Registry.
	r.peerMeta[42] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.42"), ContextID: bgpctx.ContextID(60000)}
	r.peerMu.Unlock()

	status, _, err = r.injectRoute("", []string{"192.0.2.41", "ipv4/unicast", "10.41.0.0/24", "nexthop", "2001:db8::41"})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	status, _, err = r.injectRoute("", []string{"192.0.2.42", "ipv4/unicast", "10.42.0.0/24", "nexthop", "2001:db8::42"})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	r.issues.Flush()
	assert.Equal(t, 3, logs.count(t, "WARN", codeDoctorBGPInjectNoSession))

	raised := pub.issues()
	require.Len(t, raised, 3)
	for i, peer := range []string{"192.0.2.40", "192.0.2.41", "192.0.2.42"} {
		assert.Equal(t, codeDoctorBGPInjectNoSession, raised[i].Code)
		assert.Equal(t, rpc.ReportError, raised[i].Severity)
		assert.Equal(t, peer, raised[i].Subject)
		assert.Contains(t, raised[i].Message, peer)
		assert.Contains(t, raised[i].Message, "extended-next-hop")
		assert.Equal(t, "ze show bgp peer | limit peer "+peer+" | extensive", raised[i].Fix)
		assertSingleCommandFix(t, raised[i].Fix)
	}
}

// VALIDATES: AC-13 (doctor-bgp-next-hop-metrics): a forked RIB whose igpDistance
// lookup fails returns distance 0, reports a warning row under
// codeDoctorBGPNextHopMetrics, raises a warning cleared on recovery, and raises
// an error event when the mandatory feed fails; an internal RIB reports clean.
// PREVENTS: regressions in either half of forked next-hop metric reporting.
func TestDoctorNextHopMetrics(t *testing.T) {
	// Internal RIB (forkRIB == nil) reports clean.
	internalRIB := newTestRIBManager(t)
	findings, err := internalRIB.doctorCheck(nextHopMetricsDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	// Forked RIB: igpDistance failure -> warning row + RaiseIssue(warning) -> recovery clears both.
	var mu sync.Mutex
	failMetrics := true
	var reports []rpc.ReportIssueInput
	p := newDirectBridgePlugin(t, func(_ context.Context, method string, body json.RawMessage) (json.RawMessage, error) {
		switch method {
		case rpc.MethodRouteMetrics:
			mu.Lock()
			shouldFail := failMetrics
			mu.Unlock()
			if shouldFail {
				return nil, errors.New("metrics unavailable")
			}
			return json.Marshal(rpc.RouteMetricsOutput{
				Distances: []rpc.RouteMetric{{Resolved: true, Cost: 10}},
			})
		case rpc.MethodReportIssue:
			var in rpc.ReportIssueInput
			if err := json.Unmarshal(body, &in); err != nil {
				return nil, err
			}
			mu.Lock()
			reports = append(reports, in)
			mu.Unlock()
			return json.RawMessage(`{}`), nil
		default:
			return nil, errors.New("unexpected method")
		}
	})

	r := newRIBManager(p)
	r.setupRemoteRIB(t.Context())

	dist := r.igpDistance(netip.MustParseAddr("198.51.100.5"))
	assert.False(t, dist.Resolved)
	assert.Equal(t, uint64(0), dist.Cost)

	findings, err = r.doctorCheck(nextHopMetricsDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPNextHopMetrics, findings[0].Code)
	assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
	assert.Equal(t, remoteMetricFix, findings[0].Fix)
	assertSingleCommandFix(t, findings[0].Fix)

	r.reportRemoteMetricIssue(context.Background())

	// Recover lookup and verify both doctor check and active warning clear.
	mu.Lock()
	failMetrics = false
	mu.Unlock()
	dist = r.igpDistance(netip.MustParseAddr("198.51.100.5"))
	assert.True(t, dist.Resolved)
	assert.Equal(t, uint64(10), dist.Cost)

	findings, err = r.doctorCheck(nextHopMetricsDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	r.reportRemoteMetricIssue(context.Background())

	// Mandatory feed failure raises an error event.
	r.reportRemoteMetricFailure(context.Background())

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, reports, 3)
	assert.Equal(t, rpc.ReportRaise, reports[0].Action)
	assert.Equal(t, rpc.ReportWarning, reports[0].Severity)
	assert.Equal(t, codeDoctorBGPNextHopMetrics, reports[0].Code)
	assert.Equal(t, rpc.ReportClear, reports[1].Action)
	assert.Equal(t, codeDoctorBGPNextHopMetrics, reports[1].Code)
	assert.Equal(t, rpc.ReportRaise, reports[2].Action)
	assert.Equal(t, rpc.ReportError, reports[2].Severity)
	assert.Equal(t, codeDoctorBGPNextHopMetrics, reports[2].Code)
}

// VALIDATES: AC-18 (doctor-bgp-session-ready-failed): failed session-ready
// delivery logs codeDoctorBGPSessionReadyFailed, raises a transient event, and
// reports the owed peer in runtimeHealthDoctorCheck until delivery succeeds or
// the peer resets/disconnects; a canceled parent context does not leave a
// spurious finding.
// PREVENTS: peers staying fenced behind replay without doctor visibility.
func TestDoctorSessionReadyFailed(t *testing.T) {
	logs := captureRIBLogs(t)
	var mu sync.Mutex
	mode := "err"
	p := newDirectBridgePlugin(t, func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		if method != rpc.MethodDispatchCommand {
			return nil, errors.New("unexpected method")
		}
		mu.Lock()
		m := mode
		mu.Unlock()
		switch m {
		case "err":
			return nil, errors.New("engine dispatch refused")
		case "status_err":
			return json.Marshal(rpc.DispatchCommandOutput{Status: statusError})
		default:
			return json.Marshal(rpc.DispatchCommandOutput{Status: statusDone})
		}
	})
	r := newRIBManager(p)
	pub := attachTestIssues(t, r)

	r.signalReplayReadyContext(context.Background(), "192.0.2.50", 11)

	mu.Lock()
	mode = "status_err"
	mu.Unlock()
	r.signalReplayReadyContext(context.Background(), "192.0.2.51", 12)

	r.issues.Flush()
	assert.Equal(t, 2, logs.count(t, "WARN", codeDoctorBGPSessionReadyFailed))

	raised := pub.issues()
	require.Len(t, raised, 2)
	for i, peer := range []string{"192.0.2.50", "192.0.2.51"} {
		assert.Equal(t, codeDoctorBGPSessionReadyFailed, raised[i].Code)
		assert.Equal(t, rpc.ReportError, raised[i].Severity)
		assert.Equal(t, peer, raised[i].Subject)
		assert.Contains(t, raised[i].Message, "delayed")
		assertSingleCommandFix(t, raised[i].Fix)
	}

	findings, err := r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 2)
	assert.Equal(t, codeDoctorBGPSessionReadyFailed, findings[0].Code)
	assert.Equal(t, doctorSeverityWarning, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "192.0.2.50")
	assert.Contains(t, findings[1].Message, "192.0.2.51")

	// Delivery succeeds for peer .50 -> cleared.
	mu.Lock()
	mode = "ok"
	mu.Unlock()
	r.signalReplayReadyContext(context.Background(), "192.0.2.50", 11)

	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Contains(t, findings[0].Message, "192.0.2.51")

	// Peer reset/disconnect clears .51.
	r.peerMu.Lock()
	r.peerUp[51] = true
	r.peerMeta[51] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.51"), Session: 510}
	r.peerMu.Unlock()
	r.handleStructuredState(&rpc.StructuredEvent{
		EventType:          rpc.EventKindState,
		PeerOwner:          51,
		DestinationSession: 510,
		PeerAddress:        "192.0.2.51",
		State:              rpc.SessionStateDown,
	})
	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	// Canceled parent context must not record a spurious owed peer.
	mu.Lock()
	mode = "err"
	mu.Unlock()
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	r.signalReplayReadyContext(canceledCtx, "192.0.2.52", 13)
	findings, err = r.doctorCheck(runtimeHealthDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)
}

// VALIDATES: AC-19 (doctor-bgp-forward-refused): engine refusals on
// updateRouteContext, updateRouteRequest (both via hook and RPC), and
// dispatchPeerAction (both RPC error and error status) log
// codeDoctorBGPForwardRefused and raise transient events naming the destination
// peer and engine reason.
// PREVENTS: silent update-route or peer-action refusals missing from doctor.
func TestDoctorForwardRefused(t *testing.T) {
	logs := captureRIBLogs(t)
	var mu sync.Mutex
	dispatchStatusErr := false
	p := newDirectBridgePlugin(t, func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		switch method {
		case rpc.MethodUpdateRoute:
			return nil, errors.New("bus grant denied")
		case rpc.MethodDispatchCommand:
			mu.Lock()
			stErr := dispatchStatusErr
			mu.Unlock()
			if stErr {
				return json.Marshal(rpc.DispatchCommandOutput{Status: statusError, Error: "status error"})
			}
			return nil, errors.New("peer action refused")
		default:
			return nil, errors.New("unexpected method")
		}
	})
	r := newRIBManager(p)
	pub := attachTestIssues(t, r)

	// 1. updateRouteContext RPC error.
	r.updateRouteContext(context.Background(), "192.0.2.60")
	// 2. updateRouteRequest RPC error.
	err := r.updateRouteRequest(context.Background(), rpc.UpdateRouteInput{PeerSelector: "192.0.2.61", Command: "update cursor done"})
	require.Error(t, err)
	// 3. updateRouteRequest via updateRefuseHook.
	r.updateRefuseHook = func(_ rpc.UpdateRouteInput) error { return errors.New("hook refused") }
	err = r.updateRouteRequest(context.Background(), rpc.UpdateRouteInput{PeerSelector: "192.0.2.62", Command: "announce route 10.0.0.0/24"})
	require.Error(t, err)
	r.updateRefuseHook = nil
	// 4. dispatchPeerAction RPC error.
	r.dispatchPeerAction("192.0.2.63", "borr ipv4/unicast")
	// 5. dispatchPeerAction statusError.
	mu.Lock()
	dispatchStatusErr = true
	mu.Unlock()
	r.dispatchPeerAction("192.0.2.64", "eorr ipv4/unicast")

	r.issues.Flush()
	assert.Equal(t, 5, logs.count(t, "WARN", codeDoctorBGPForwardRefused))

	raised := pub.issues()
	require.Len(t, raised, 5)
	wants := []struct {
		peer   string
		reason string
	}{
		{"192.0.2.60", "bus grant denied"},
		{"192.0.2.61", "bus grant denied"},
		{"192.0.2.62", "hook refused"},
		{"192.0.2.63", "peer action refused"},
		{"192.0.2.64", "status error"},
	}
	for i, w := range wants {
		assert.Equal(t, codeDoctorBGPForwardRefused, raised[i].Code)
		assert.Equal(t, rpc.ReportError, raised[i].Severity)
		assert.Equal(t, w.peer, raised[i].Subject)
		assert.Contains(t, raised[i].Message, w.peer)
		assert.Contains(t, raised[i].Message, w.reason)
		assert.Equal(t, "ze show bgp peer | limit peer "+w.peer+" | extensive", raised[i].Fix)
		assertSingleCommandFix(t, raised[i].Fix)
	}
}

// VALIDATES: AC-1 (wire delivery): transient issues queued through r.issues
// reach the daemon over sdk.Plugin.RaiseIssue (rpc.MethodReportIssue) with a
// valid registered event code and wire-valid ReportIssueInput.
// PREVENTS: broken wiring between issuequeue and sdk.Plugin.RaiseIssue.
func TestDoctorTransientIssueWireDelivery(t *testing.T) {
	received := make(chan rpc.ReportIssueInput, 2)
	p := newDirectBridgePlugin(t, func(_ context.Context, method string, body json.RawMessage) (json.RawMessage, error) {
		if method != rpc.MethodReportIssue {
			return nil, errors.New("unexpected method: " + method)
		}
		var in rpc.ReportIssueInput
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, err
		}
		if err := rpc.ValidateReportIssue(&in); err != nil {
			return nil, err
		}
		received <- in
		return json.RawMessage(`{}`), nil
	})
	r := newRIBManager(p)
	q := issuequeue.Start(p)
	r.issues = q
	t.Cleanup(q.Stop)

	r.reportForwardRefused(forwardOpUpdateRoute, "192.0.2.70", "", errors.New("session down"))
	q.Flush()

	select {
	case in := <-received:
		assert.Equal(t, rpc.ReportRaise, in.Action)
		assert.Equal(t, rpc.ReportError, in.Severity)
		assert.Equal(t, codeDoctorBGPForwardRefused, in.Code)
		assert.Equal(t, "192.0.2.70", in.Subject)
		assert.Contains(t, in.Message, "192.0.2.70")
		assert.Contains(t, in.Message, "session down")
		assertSingleCommandFix(t, in.Fix)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for report-issue RPC")
	}
}
