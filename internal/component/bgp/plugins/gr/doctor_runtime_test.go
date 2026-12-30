// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor checks for bgp-gr.
// Related: doctor_runtime.go -- Stage 1 bgp-gr-runtime check and transient report helpers.
// Related: gr.go -- retention emit, RIB command dispatch, and OPEN capability decode hooks.

package gr

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func captureGRDoctorLogs(t *testing.T) *grSyncWriter {
	t.Helper()
	logs := &grSyncWriter{}
	prevLogger := logger()
	prevConfigured := loggerConfigured.Load()
	SetLogger(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() {
		loggerPtr.Store(prevLogger)
		loggerConfigured.Store(prevConfigured)
	})
	return logs
}

func newDoctorTestGRPlugin(t *testing.T) (*grPlugin, *grTestPublisher, *issuequeue.Queue) {
	t.Helper()
	pub := &grTestPublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)

	gp := &grPlugin{
		issues:       q,
		peerCaps:     make(map[uint64]*grPeerCap),
		peerLLGRCaps: make(map[uint64]*llgrPeerCap),
	}
	gp.wireStateCallbacks()
	t.Cleanup(gp.state.stopAll)

	prevState := egressState.Load()
	prevMissingWarned := egressStateMissingWarned.Load()
	prevMetaDefect := staleMetaTypeDefectRaised.Load()
	setEgressState(&egressFilterState{
		mu:           &gp.mu,
		peerLLGRCaps: gp.peerLLGRCaps,
		issues:       q,
	})
	t.Cleanup(func() {
		egressState.Store(prevState)
		egressStateMissingWarned.Store(prevMissingWarned)
		staleMetaTypeDefectRaised.Store(prevMetaDefect)
	})

	return gp, pub, q
}

func snapshotGRIssues(pub *grTestPublisher) []sdk.Issue {
	pub.mu.Lock()
	defer pub.mu.Unlock()
	return slices.Clone(pub.raises)
}

func grJSONOpenEnvelope(t *testing.T, peer string, owner, conn uint64, hexVal string) string {
	t.Helper()
	ev := map[string]any{
		"type": "bgp",
		"bgp": map[string]any{
			"peer": map[string]any{
				"remote": map[string]any{"address": peer},
			},
			"peer-owner":    owner,
			"connection-id": jsonNumberString(conn),
			"message": map[string]any{
				"type":      "open",
				"direction": "received",
			},
			"open": map[string]any{
				"capabilities": []any{
					map[string]any{"code": int(grCapCode), "value": hexVal},
				},
			},
		},
	}
	raw, err := json.Marshal(ev)
	require.NoError(t, err)
	return string(raw)
}

func grJSONSentOpenEnvelope(t *testing.T, peer string, owner, conn uint64) string {
	t.Helper()
	ev := map[string]any{
		"type": "bgp",
		"bgp": map[string]any{
			"peer": map[string]any{
				"remote": map[string]any{"address": peer},
			},
			"peer-owner":    owner,
			"connection-id": jsonNumberString(conn),
			"message": map[string]any{
				"type":      "open",
				"direction": "sent",
			},
			"open": map[string]any{
				"capabilities": []any{},
			},
		},
	}
	raw, err := json.Marshal(ev)
	require.NoError(t, err)
	return string(raw)
}

func grJSONStateEnvelope(t *testing.T, peer string, owner, conn uint64, state, reason string) string {
	t.Helper()
	ev := map[string]any{
		"type": "bgp",
		"bgp": map[string]any{
			"peer": map[string]any{
				"remote": map[string]any{"address": peer},
			},
			"peer-owner":    owner,
			"connection-id": jsonNumberString(conn),
			"message": map[string]any{
				"type": "state",
			},
			"state":  state,
			"reason": reason,
		},
	}
	raw, err := json.Marshal(ev)
	require.NoError(t, err)
	return string(raw)
}

func jsonNumberString(v uint64) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func waitForReportedIssue(t *testing.T, get func() []rpc.ReportIssueInput, wantCode string) rpc.ReportIssueInput {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, item := range get() {
			if item.Code == wantCode {
				return item
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for report-issue with code %q (got %+v)", wantCode, get())
	return rpc.ReportIssueInput{}
}

// TestDoctorGRRuntimeCleanAndUnknownCheck verifies that bgp-gr declares its
// Stage 1 runtime check with all expected codes, registers every GR diagnostic
// code, reports empty when healthy, and rejects unknown check names.
//
// VALIDATES: grRuntimeDoctorDeclarations, registerGRDoctorCodes, and doctorCheck.
// PREVENTS: false positives on a healthy plugin or silent acceptance of an unknown check name.
func TestDoctorGRRuntimeCleanAndUnknownCheck(t *testing.T) {
	decls := grRuntimeDoctorDeclarations()
	require.Len(t, decls, 1)
	assert.Equal(t, grRuntimeDoctorName, decls[0].Name)
	assert.Equal(t, rpc.DoctorPhaseRuntime, decls[0].Phase)
	assert.ElementsMatch(t, []string{
		codeDoctorBGPGRCapability,
		codeDoctorBGPLLGREgressUnloaded,
		codeDoctorBGPGRCapabilityDecode,
	}, decls[0].Codes)

	for _, code := range []string{
		codeDoctorBGPGRCapability,
		codeDoctorBGPGRCapabilityDecode,
		codeDoctorBGPGRRetentionNotSent,
		codeDoctorBGPGRRIBCommandFailed,
		codeDoctorBGPLLGREgressUnloaded,
	} {
		assert.NotNil(t, diagnostic.Lookup(code), "diagnostic code %s must be registered", code)
	}

	gp, _, _ := newDoctorTestGRPlugin(t)
	findings, err := gp.doctorCheck(grRuntimeDoctorName)
	require.NoError(t, err)
	assert.Empty(t, findings)

	_, err = gp.doctorCheck("bgp-gr-nonexistent")
	require.Error(t, err)
	assert.Contains(t, err.Error(), fixShowDoctor)
}

// TestDoctorGRRetentionNotSent proves AC-46: when a GR retention verdict cannot
// be encoded or emitted, bgp-gr logs Error with doctor-bgp-gr-retention-not-sent
// and raises a transient error event stating bgp-rr and bgp-rs withdraw the
// restarting peer's routes.
//
// VALIDATES: AC-46 (gr.go emitRetention, doctor_runtime.go reportRetentionNotSent).
// PREVENTS: silent retention verdict loss leaving bgp-rr and bgp-rs withdrawing routes without doctor visibility.
func TestDoctorGRRetentionNotSent(t *testing.T) {
	t.Run("encode_failure", func(t *testing.T) {
		logs := captureGRDoctorLogs(t)
		gp, pub, q := newDoctorTestGRPlugin(t)

		// Zero grSource fails retention.Encode (zero owner and connectionID).
		gp.emitRetention(grSource{})
		q.Flush()

		out := logs.String()
		assert.Contains(t, out, "level=ERROR")
		assert.Contains(t, out, "code="+codeDoctorBGPGRRetentionNotSent)
		assert.Contains(t, out, "bgp-rr and bgp-rs withdraw")

		issues := snapshotGRIssues(pub)
		require.Len(t, issues, 1)
		assert.Equal(t, codeDoctorBGPGRRetentionNotSent, issues[0].Code)
		assert.Equal(t, rpc.ReportError, issues[0].Severity)
		assert.Equal(t, fixShowDoctor, issues[0].Fix)
		assert.Contains(t, issues[0].Message, "bgp-rr and bgp-rs withdraw")
	})

	t.Run("emit_failure_over_sdk", func(t *testing.T) {
		logs := captureGRDoctorLogs(t)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		prevState := egressState.Load()
		prevMissing := egressStateMissingWarned.Load()
		t.Cleanup(func() {
			egressState.Store(prevState)
			egressStateMissingWarned.Store(prevMissing)
		})

		engine := pluginengine.Start(t, pluginengine.TransportBridge, runGRPlugin)

		var mu sync.Mutex
		var reported []rpc.ReportIssueInput
		engine.SetRPCHandler(func(_ context.Context, method string, params json.RawMessage) (any, error) {
			switch method {
			case rpc.MethodEmitEvent:
				return nil, errors.New("event bus unavailable")
			case rpc.MethodReportIssue:
				var in rpc.ReportIssueInput
				if err := json.Unmarshal(params, &in); err == nil {
					mu.Lock()
					reported = append(reported, in)
					mu.Unlock()
				}
				return struct{}{}, nil
			default:
				return nil, pluginengine.ErrUnhandledRPC
			}
		})

		require.NoError(t, engine.Deliver(ctx, grJSONSentOpenEnvelope(t, "192.0.2.46", 4601, 1)))
		require.NoError(t, engine.Deliver(ctx, grJSONOpenEnvelope(t, "192.0.2.46", 4601, 1, "007800010100")))
		require.NoError(t, engine.Deliver(ctx, grJSONStateEnvelope(t, "192.0.2.46", 4601, 1, "down", rpc.ReasonTCPFailure)))

		ev := waitForReportedIssue(t, func() []rpc.ReportIssueInput {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(reported)
		}, codeDoctorBGPGRRetentionNotSent)

		assert.Equal(t, rpc.ReportError, ev.Severity)
		assert.Equal(t, fixShowDoctor, ev.Fix)
		assert.Contains(t, ev.Subject, "192.0.2.46")
		assert.Contains(t, ev.Message, "not emitted")
		assert.Contains(t, ev.Message, "bgp-rr and bgp-rs withdraw")

		out := logs.String()
		assert.Contains(t, out, "level=ERROR")
		assert.Contains(t, out, "code="+codeDoctorBGPGRRetentionNotSent)
	})
}

// TestDoctorGRRIBCommandFailed proves AC-47: failed or refused mark-stale,
// attach-community, and purge-stale commands to bgp-rib log Warn with
// doctor-bgp-gr-rib-command-failed and raise a transient error event naming
// peer and command.
//
// VALIDATES: AC-47 (gr.go dispatchCommandAnswer, doctor_runtime.go reportRIBCommandFailed).
// PREVENTS: RIB stale-marking or purge failures going unreported in doctor.
func TestDoctorGRRIBCommandFailed(t *testing.T) {
	t.Run("direct_commands_log_and_raise", func(t *testing.T) {
		logs := captureGRDoctorLogs(t)
		gp, pub, q := newDoctorTestGRPlugin(t)

		commands := []string{
			"request bgp rib source mark-stale",
			"request bgp rib source attach-community",
			"request bgp rib source purge-stale",
		}
		for _, cmd := range commands {
			gp.reportRIBCommandFailed("192.0.2.47", cmd, []string{"owner", "47"}, errors.New("rib unreachable"))
		}
		q.Flush()

		issues := snapshotGRIssues(pub)
		require.Len(t, issues, len(commands))
		for i, cmd := range commands {
			assert.Equal(t, codeDoctorBGPGRRIBCommandFailed, issues[i].Code)
			assert.Equal(t, rpc.ReportError, issues[i].Severity)
			assert.Equal(t, fixShowDoctor, issues[i].Fix)
			assert.Contains(t, issues[i].Subject, "192.0.2.47")
			assert.Contains(t, issues[i].Subject, cmd)
			assert.Contains(t, issues[i].Message, "192.0.2.47")
			assert.Contains(t, issues[i].Message, cmd)
		}

		out := logs.String()
		assert.Contains(t, out, "code="+codeDoctorBGPGRRIBCommandFailed)
		assert.Contains(t, out, "mark-stale")
		assert.Contains(t, out, "attach-community")
		assert.Contains(t, out, "purge-stale")
	})

	t.Run("dispatch_error_and_refusal_over_sdk", func(t *testing.T) {
		logs := captureGRDoctorLogs(t)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		prevState := egressState.Load()
		prevMissing := egressStateMissingWarned.Load()
		t.Cleanup(func() {
			egressState.Store(prevState)
			egressStateMissingWarned.Store(prevMissing)
		})

		engine := pluginengine.Start(t, pluginengine.TransportBridge, runGRPlugin)

		var mu sync.Mutex
		var reported []rpc.ReportIssueInput
		// A refused retain-routes ends the DOWN with no mark, so one DOWN fails one
		// command: failing names it, and the engine answers the others done.
		refuseWithStatus, failing := false, ""
		engine.SetRPCHandler(func(_ context.Context, method string, params json.RawMessage) (any, error) {
			switch method {
			case rpc.MethodDispatchCommandArgs:
				var in rpc.DispatchCommandArgsInput
				if err := json.Unmarshal(params, &in); err != nil {
					return nil, err
				}
				mu.Lock()
				useStatus, fails := refuseWithStatus, in.Command == failing
				mu.Unlock()
				if !fails {
					return &rpc.DispatchCommandOutput{Status: "done"}, nil
				}
				if useStatus {
					return &rpc.DispatchCommandOutput{Status: "error", Error: "rib refused"}, nil
				}
				return nil, errors.New("rib dispatch failed")
			case rpc.MethodReportIssue:
				var in rpc.ReportIssueInput
				if err := json.Unmarshal(params, &in); err == nil {
					mu.Lock()
					reported = append(reported, in)
					mu.Unlock()
				}
				return struct{}{}, nil
			default:
				return nil, pluginengine.ErrUnhandledRPC
			}
		})

		// Each command fails in a DOWN of its own, on a connection of its own. Its
		// asynchronous report is matched before the simulated failure changes.
		checkFailures := func(peer string, owner uint64, cause string) {
			t.Helper()
			for i, command := range []string{"request bgp rib source retain-routes", "request bgp rib source mark-stale"} {
				mu.Lock()
				failing = command
				mu.Unlock()
				connection := uint64(i + 1)
				require.NoError(t, engine.Deliver(ctx, grJSONSentOpenEnvelope(t, peer, owner, connection)))
				require.NoError(t, engine.Deliver(ctx, grJSONOpenEnvelope(t, peer, owner, connection, "007800010100")))
				require.NoError(t, engine.Deliver(ctx, grJSONStateEnvelope(t, peer, owner, connection, "down", rpc.ReasonTCPFailure)))
				subject := peer + "/" + command
				ev := waitForReportedIssue(t, func() []rpc.ReportIssueInput {
					mu.Lock()
					defer mu.Unlock()
					return slices.DeleteFunc(slices.Clone(reported), func(item rpc.ReportIssueInput) bool {
						return item.Subject != subject
					})
				}, codeDoctorBGPGRRIBCommandFailed)
				assert.Equal(t, rpc.ReportError, ev.Severity)
				assert.Equal(t, fixShowDoctor, ev.Fix)
				assert.Contains(t, ev.Message, peer)
				assert.Contains(t, ev.Message, command)
				assert.Contains(t, ev.Message, cause)
			}
		}

		checkFailures("192.0.2.48", 4801, "rib dispatch failed")

		// The SDK returns the explicit command refusal as an error.
		mu.Lock()
		refuseWithStatus = true
		mu.Unlock()

		checkFailures("192.0.2.49", 4901, "rib refused")

		assert.Contains(t, logs.String(), "code="+codeDoctorBGPGRRIBCommandFailed)
	})
}

// TestDoctorGRCapabilityRuntimeOmissions proves AC-48: runtime family omissions
// (unknown family, RIB-unstorable family, and RFC 4724/5492 truncation) are
// logged with doctor-bgp-gr-capability, reported as SeverityWarning by
// bgp-gr-runtime naming peer, family, and reason, cleared on clean config reload,
// restored on rollback, and pruned on peer removal.
//
// VALIDATES: AC-48 (gr_capability.go, gr_llgr.go, doctor_runtime.go, gr_removal.go).
// PREVENTS: runtime capability omissions going unreported or sticking after reload or peer removal.
func TestDoctorGRCapabilityRuntimeOmissions(t *testing.T) {
	registerRIBLessFamily(t)
	logs := captureGRDoctorLogs(t)
	gp, _, _ := newDoctorTestGRPlugin(t)

	// 1. Direct truncation check (> 63 families for short-lived GR).
	manyShort := make([]string, 0, grFamilyMax+1)
	for range grFamilyMax + 1 {
		manyShort = append(manyShort, "ipv4/unicast")
	}
	var truncOmissions []grCapabilityOmission
	parseGRCapValueWithOmissions(map[string]any{
		grConfigName: map[string]any{
			grShortLivedNode: map[string]any{},
		},
	}, "192.0.2.64", manyShort, true, func(o grCapabilityOmission) {
		truncOmissions = append(truncOmissions, o)
	})
	require.Len(t, truncOmissions, 1)
	assert.Equal(t, "192.0.2.64", truncOmissions[0].peer)
	assert.Equal(t, "ipv4/unicast", truncOmissions[0].family)
	assert.Contains(t, truncOmissions[0].reason, "RFC 4724 maximum")

	// 2. Config transaction with unknown + RIB-unstorable families on two peers.
	badSectionJSON := `{"bgp":{"peer":{
		"192.0.2.10":{
			"connection":{"remote":{"ip":"192.0.2.10"}},
			"session":{
				"family":{"ipv4/unicast":{},"unknown/safi":{},"ipv4/rib-less":{}},
				"capability":{"graceful-restart":{
					"short-lived":{"family":{"ipv4/unicast":{},"unknown/safi":{},"ipv4/rib-less":{}}},
					"long-lived":{"family":{"ipv4/rib-less":{"stale-time":300}}}
				}}
			}
		},
		"192.0.2.11":{
			"connection":{"remote":{"ip":"192.0.2.11"}},
			"session":{
				"family":{"ipv4/unicast":{},"ipv4/rib-less":{}},
				"capability":{"graceful-restart":{
					"short-lived":{"family":{"ipv4/rib-less":{}}}
				}}
			}
		}
	}}}`
	// Exercise the warning path too so logs carry codeDoctorBGPGRCapability.
	_ = extractGRCapabilities(badSectionJSON)
	_ = extractLLGRCapabilities(badSectionJSON)
	assert.Contains(t, logs.String(), "code="+codeDoctorBGPGRCapability)

	cfgTx := sdk.NewConfigTx(grRuntimeConfig{}, parseGRRuntimeConfig, func(cfg grRuntimeConfig) error {
		gp.setCapabilityOmissions(cfg.omissions)
		return nil
	})
	require.NoError(t, cfgTx.Configure([]sdk.ConfigSection{{Root: configRootBGP, Data: badSectionJSON}}))

	findings := gp.runtimeDoctorCheck()
	require.Len(t, findings, 4)
	for _, f := range findings {
		assert.Equal(t, codeDoctorBGPGRCapability, f.Code)
		assert.Equal(t, string(diagnostic.SeverityWarning), f.Severity)
		assert.Equal(t, grDoctorFix, f.Fix)
	}
	assert.Contains(t, findings[0].Message, "192.0.2.10")
	assert.Contains(t, findings[0].Message, ribLessFamily)
	assert.Contains(t, findings[0].Message, grOmissionReasonNotStorable)
	assert.Contains(t, findings[2].Message, "unknown/safi")
	assert.Contains(t, findings[2].Message, grOmissionReasonUnknownFamily)

	// 3. Peer removal prunes only the removed peer's omissions.
	peer11, err := newGRPeer("192.0.2.11", 11)
	require.NoError(t, err)
	gp.onPeerRemoved(peer11)
	afterRemove := gp.runtimeDoctorCheck()
	require.Len(t, afterRemove, 3)
	for _, f := range afterRemove {
		assert.NotContains(t, f.Message, "192.0.2.11")
	}

	// 4. Clean config reload Verify + Apply clears all runtime omissions.
	cleanSectionJSON := `{"bgp":{"peer":{
		"192.0.2.10":{
			"connection":{"remote":{"ip":"192.0.2.10"}},
			"session":{
				"family":{"ipv4/unicast":{}},
				"capability":{"graceful-restart":{"short-lived":{}}}
			}
		}
	}}}`
	require.NoError(t, cfgTx.Verify([]sdk.ConfigSection{{Root: configRootBGP, Data: cleanSectionJSON}}))
	require.NoError(t, cfgTx.Apply())
	assert.Empty(t, gp.runtimeDoctorCheck())

	// 5. Rollback restores the previous omissions.
	require.NoError(t, cfgTx.Rollback())
	assert.Len(t, gp.runtimeDoctorCheck(), 4)
}

// TestDoctorGRLLGREgressUnloaded proves AC-49: when LLGR egress state is not
// loaded, LLGREgressFilter logs Warn with doctor-bgp-llgr-egress-unloaded,
// bgp-gr-runtime reports SeverityError stating stale routes are withdrawn from
// every neighbor as if no destination were LLGR-capable, and loading state clears it.
//
// VALIDATES: AC-49 (gr_egress.go, doctor_runtime.go).
// PREVENTS: an unloaded egress filter silently withdrawing stale routes without a doctor error.
func TestDoctorGRLLGREgressUnloaded(t *testing.T) {
	logs := captureGRDoctorLogs(t)
	gp, _, _ := newDoctorTestGRPlugin(t)

	// Healthy while egress state is loaded.
	assert.Empty(t, gp.runtimeDoctorCheck())

	// Unload egress state and run the filter on an LLGR-stale route.
	setEgressState(nil)
	egressStateMissingWarned.Store(false)

	var mods filterapi.ModAccumulator
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("192.0.2.1"), LLGRAdvertised: true}
	dst := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("192.0.2.2"), PeerOwner: 2, ConnectionID: 1}
	require.True(t, LLGREgressFilter(src, dst, nil, map[string]any{"stale": llgrStaleLevel}, &mods))
	assert.True(t, mods.IsWithdraw(), "unloaded egress state fails closed as LLGR-incapable")

	out := logs.String()
	assert.Contains(t, out, "code="+codeDoctorBGPLLGREgressUnloaded)
	assert.Contains(t, out, fixShowDoctor)

	findings := gp.runtimeDoctorCheck()
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPLLGREgressUnloaded, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)
	assert.Equal(t, fixShowDoctor, findings[0].Fix)
	assert.Contains(t, findings[0].Message, "long-lived stale routes are withdrawn from every neighbor, as if no destination were LLGR-capable")

	// Loading egress state clears both the runtime error and the warning latch.
	setEgressState(&egressFilterState{mu: &gp.mu, peerLLGRCaps: gp.peerLLGRCaps, issues: gp.issues})
	assert.Empty(t, gp.runtimeDoctorCheck())
	assert.False(t, egressStateMissingWarned.Load())
}

// TestDoctorGRCapabilityDecodeRuntime proves AC-50: unreadable capability 64 or
// 71 (including truncated TLVs) logs Warn and raises via issuequeue under
// doctor-bgp-gr-capability-decode, records per-peer runtime state reported as
// SeverityWarning stating helper mode is not applied on restart, survives a
// valid sent OPEN or stale connection DOWN, and clears on readable reconnect,
// matching disconnect, or peer removal.
//
// VALIDATES: AC-50 (gr.go, gr_llgr_exchange.go, gr_removal.go, doctor_runtime.go).
// PREVENTS: unreadable peer GR/LLGR capabilities vanishing from runtime doctor or leaking past reconnect/disconnect.
func TestDoctorGRCapabilityDecodeRuntime(t *testing.T) {
	logs := captureGRDoctorLogs(t)
	gp, pub, q := newDoctorTestGRPlugin(t)

	peerAddr := "192.0.2.50"
	conn1, err := newGRSource(peerAddr, 500, 1)
	require.NoError(t, err)
	conn2, err := newGRSource(peerAddr, 500, 2)
	require.NoError(t, err)

	// 1. Truncated capability 64 TLV inside extractGRCapsWithStatus (code 64, declared len 6, only 2 bytes).
	found, failed := gp.extractGRCapsWithStatus(conn1, []byte{64, 6, 0x00, 0x78}, false)
	assert.False(t, found)
	assert.True(t, failed)
	q.Flush()

	wantFix := fixShowBGPPeerDetail(peerAddr)
	assert.Contains(t, logs.String(), "code="+codeDoctorBGPGRCapabilityDecode)

	issues := snapshotGRIssues(pub)
	require.Len(t, issues, 1)
	assert.Equal(t, codeDoctorBGPGRCapabilityDecode, issues[0].Code)
	assert.Equal(t, rpc.ReportError, issues[0].Severity)
	assert.Equal(t, wantFix, issues[0].Fix)

	findings := gp.runtimeDoctorCheck()
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPGRCapabilityDecode, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
	assert.Equal(t, wantFix, findings[0].Fix)
	assert.Contains(t, findings[0].Message, peerAddr)
	assert.Contains(t, findings[0].Message, "helper mode is not applied when this peer restarts")

	// 2. A healthy sent OPEN on the same connection must not erase the received-OPEN failure.
	gp.handleSentOpenEvent(conn1, map[string]any{"open": map[string]any{"capabilities": []any{}}})
	require.Len(t, gp.runtimeDoctorCheck(), 1)

	// 3. A stale DOWN from a different connectionID must not clear conn1's failure.
	gp.handleStructuredState(conn2, rpc.SessionStateDown, rpc.ReasonTCPFailure)
	require.Len(t, gp.runtimeDoctorCheck(), 1)

	// 4. Matching connection disconnect clears the failure.
	gp.handleStructuredState(conn1, rpc.SessionStateDown, rpc.ReasonTCPFailure)
	assert.Empty(t, gp.runtimeDoctorCheck())

	// 5. Reconnecting with another malformed cap 64 within the 1-minute warn rate-limit
	// window still records the runtime failure for doctor.
	gp.handleOpenEvent(conn2, map[string]any{
		"open": map[string]any{
			"capabilities": []any{
				map[string]any{"code": float64(64), "value": "01"},
			},
		},
	})
	require.Len(t, gp.runtimeDoctorCheck(), 1)

	// 6. Reconnecting with readable capabilities clears the failure.
	gp.handleOpenEvent(conn2, map[string]any{
		"open": map[string]any{
			"capabilities": []any{
				map[string]any{"code": float64(64), "value": "007800010100"},
			},
		},
	})
	assert.Empty(t, gp.runtimeDoctorCheck())

	// 7. Malformed cap 71 is also recorded and cleared on peer removal.
	gp.handleOpenEvent(conn2, map[string]any{
		"open": map[string]any{
			"capabilities": []any{
				map[string]any{"code": float64(71), "value": "0001"},
			},
		},
	})
	require.Len(t, gp.runtimeDoctorCheck(), 1)
	gp.onPeerRemoved(conn2.grPeer)
	assert.Empty(t, gp.runtimeDoctorCheck())
}

// TestDoctorGRInternalDefectsAndYANGClamps proves AC-80 and AC-81 in gr:
// engine-contract invariants log and raise doctor-internal-defect through
// issuequeue, and YANG-bound clamps log doctor-internal-defect.
//
// VALIDATES: AC-80 and AC-81 (gr.go, gr_egress.go, gr_capability.go, gr_llgr.go).
// PREVENTS: uncovered Warn lines in gr or silent engine-contract defects.
func TestDoctorGRInternalDefectsAndYANGClamps(t *testing.T) {
	logs := captureGRDoctorLogs(t)
	gp, pub, q := newDoctorTestGRPlugin(t)

	// AC-80 (1): unexpected RawMessage type on structured OPEN event.
	require.NoError(t, gp.handleStructuredEvent(&rpc.StructuredEvent{
		EventType:    rpc.EventKindOpen,
		PeerAddress:  "192.0.2.80",
		PeerOwner:    80,
		ConnectionID: 1,
		RawMessage:   "not-a-raw-message",
	}))

	// AC-80 (2): unexpected stale metadata type on LLGR egress filter (latched once).
	assert.Equal(t, uint8(0), staleFromMeta(map[string]any{"stale": "wrong-type"}))
	assert.Equal(t, uint8(0), staleFromMeta(map[string]any{"stale": "wrong-type"}))

	// AC-80 (3): invalid JSON in bgp config via capabilityExtractor.
	extract := gp.capabilityExtractor()
	_, err := extract([]sdk.ConfigSection{{Root: configRootBGP, Data: "not-json"}})
	require.Error(t, err)

	// AC-81 (1 & 2): YANG-bound clamps in parseGRCapValue and parseLLGRCapValue.
	_ = parseGRCapValue(map[string]any{
		grConfigName: map[string]any{
			grShortLivedNode: map[string]any{grRestartTimeLeaf: float64(grRestartTimeMax + 10)},
		},
	}, "192.0.2.81", []string{"ipv4/unicast"})
	_ = parseLLGRCapValue(map[string]any{
		grConfigName: map[string]any{
			grLongLivedNode: map[string]any{
				grFamilyNode: map[string]any{
					"ipv4/unicast": map[string]any{grStaleTimeLeaf: float64(llgrStaleTimeMax + 10)},
				},
			},
		},
	}, "192.0.2.81")

	q.Flush()

	issues := snapshotGRIssues(pub)
	require.Len(t, issues, 3, "expected 3 AC-80 internal defect raises (RawMessage, latched stale meta, invalid JSON)")
	for _, issue := range issues {
		assert.Equal(t, diagnostic.CodeDoctorInternalDefect, issue.Code)
		assert.Equal(t, rpc.ReportError, issue.Severity)
		assert.Equal(t, fixShowErrors, issue.Fix)
	}

	out := logs.String()
	assert.Contains(t, out, "code="+diagnostic.CodeDoctorInternalDefect)
	assert.Contains(t, out, "unexpected RawMessage type")
	assert.Contains(t, out, "unexpected stale metadata type")
	assert.Contains(t, out, "invalid JSON in bgp config")
	assert.Contains(t, out, "restart-time exceeds 12-bit max")
	assert.Contains(t, out, "stale-time exceeds 24-bit max")

	// Also verify standalone extractGRCapabilities logs code=doctor-internal-defect on invalid JSON.
	_ = extractGRCapabilities("not-json")
	assert.Contains(t, logs.String(), "code="+diagnostic.CodeDoctorInternalDefect)
}

// TestDoctorGRRuntimeCheckBothTransports proves A-1 / AC-71 for bgp-gr:
// the Stage 1 bgp-gr-runtime doctor check answers identically over both
// DirectBridge (internal) and external wire transports.
//
// VALIDATES: Stage 1 DoctorChecks declaration and OnDoctorCheck callback on both transports.
// PREVENTS: a runtime check working only in-process and returning empty when forked.
func TestDoctorGRRuntimeCheckBothTransports(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			prevState := egressState.Load()
			prevMissing := egressStateMissingWarned.Load()
			t.Cleanup(func() {
				egressState.Store(prevState)
				egressStateMissingWarned.Store(prevMissing)
			})

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			engine := pluginengine.Start(t, transport, runGRPlugin)

			clean, err := engine.DoctorCheck(ctx, grRuntimeDoctorName)
			require.NoError(t, err)
			assert.Empty(t, clean)

			require.NoError(t, engine.Deliver(ctx, grJSONOpenEnvelope(t, "192.0.2.88", 8801, 1, "01")))
			findings, err := engine.DoctorCheck(ctx, grRuntimeDoctorName)
			require.NoError(t, err)
			require.Len(t, findings, 1)
			assert.Equal(t, codeDoctorBGPGRCapabilityDecode, findings[0].Code)
			assert.Equal(t, string(diagnostic.SeverityWarning), findings[0].Severity)
			assert.Equal(t, fixShowBGPPeerDetail("192.0.2.88"), findings[0].Fix)
			assert.Contains(t, findings[0].Message, "192.0.2.88")
			assert.Contains(t, findings[0].Message, "helper mode is not applied")

			require.NoError(t, engine.Deliver(ctx, grJSONOpenEnvelope(t, "192.0.2.88", 8801, 2, "007800010100")))
			recovered, err := engine.DoctorCheck(ctx, grRuntimeDoctorName)
			require.NoError(t, err)
			assert.Empty(t, recovered)
		})
	}
}
