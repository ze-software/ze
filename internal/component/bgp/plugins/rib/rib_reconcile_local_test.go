// Design: docs/architecture/plugin/rib-storage-design.md — committed export-policy local Adj-RIB-Out reconciliation
// RFC: standards/rfc/short/rfc4271.md — Section 9.1.3 exclusion withdrawal and Section 9.2 duplicate suppression
// Related: rib_reconcile_local.go — reconcileExportLocalCommand, collectReconcileExportLocalLocked
package rib

import (
	"bytes"
	"context"
	"encoding/hex"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestReconcileExportLocalReplaysOnlyNonSelectedLocal verifies the hidden
// request bgp rib reconcile-export-local command declaration, filtering,
// pre-policy input stamping, reconcile metadata, fail-closed handling of
// unrecorded entries, and safe empty/unknown/invalid-argument handling.
//
// VALIDATES: AC-4 — commandDecls() declares ReconcileExportLocalCommand with
// Shape: shapeMap matching registeredCommands, and its node in ze-rib-cmd.yang
// carries ze:hidden and a ze:help summary; the command
// replays ONLY LocalOrigin && !ConfigStatic entries matching the requested
// session ID that are not owned by selectedDispatch; replayed requests carry
// pre-policy export input via stampReplayInput + replayRequestMeta,
// SentOwnerMessageMeta, replay=true, ReconcileMeta=true, and bound destination
// owner/session; ribOutInputUnrecorded entries fail closed under
// doctor-bgp-selected-output without falling back to sent AttrHandle bytes;
// unknown peers, empty ribOut, and stale sessions return zero counts cleanly.
// PREVENTS: Duplicating ordinary selected output or configured static routes,
// replaying received routes as local, leaking post-policy attributes on
// unrecorded entries, or panicking on unknown peers.
func TestReconcileExportLocalReplaysOnlyNonSelectedLocal(t *testing.T) {
	// 1. Verify dual command declaration (commandDecls feeds both compiled
	// registry.Registration.Commands and Stage 1 sdk.Registration.Commands)
	// and dispatch-table registration.
	foundDecl := false
	for _, decl := range commandDecls() {
		if decl.Name == ribevents.ReconcileExportLocalCommand {
			foundDecl = true
			assert.Equal(t, shapeMap, decl.Shape)
		}
	}
	require.True(t, foundDecl, "reconcile-export-local must appear in commandDecls()")
	assertHiddenCommandNode(t, ribCommandTree(t), ribevents.ReconcileExportLocalCommand)
	require.NotNil(t, registeredCommands[ribevents.ReconcileExportLocalCommand],
		"reconcile-export-local must be registered in registeredCommands")

	prevLog := logger()
	var logs bytes.Buffer
	SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { SetLogger(prevLog) })

	r := newTestRIBManager(t)
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	// Attach a real selectedDispatch with Peer 1 admitted so we prove
	// selectedDispatch-owned keys are excluded while non-selected local keys on
	// the same destination are still replayed.
	selected, err := newSelectedDispatch(
		t.Context(),
		func(_ context.Context, in rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
			results := make([]rpc.SelectedRouteResult, len(in.Routes))
			for i, rt := range in.Routes {
				results[i] = rpc.SelectedRouteResult{
					Family:   rt.Family,
					KeyNLRI:  rt.KeyNLRI,
					Revision: rt.Revision,
					Outcome:  rpc.SelectedWritten,
				}
			}
			return &rpc.SelectRoutesOutput{Results: results}, nil
		},
		func(context.Context, string, uint64) error { return nil },
		nil,
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = selected.stop(stopCtx)
	})
	r.selectedDispatch = selected

	peer1 := netip.MustParseAddr("192.0.2.10")
	const owner1 = uint64(1)
	const session1 = uint64(101)
	r.peerMeta[owner1] = &peerMetadata{
		Address:         peer1,
		Session:         session1,
		refreshOwner:    owner1,
		refreshSession:  session1,
		refreshOrdinary: true,
	}
	r.peerUp[owner1] = true
	require.NoError(t, selected.destinationOwnerUp(peer1, owner1, session1))

	// Mark 198.51.100.0/24 as owned by selectedDispatch for peer1/owner1/session1.
	selectedPfx := netip.MustParsePrefix("198.51.100.0/24")
	selectedAdvKey := advertiseKey{family: family.IPv4Unicast, prefix: selectedPfx}
	selected.mu.Lock()
	scope1 := originScope{peer: peer1, owner: owner1}
	selected.scoped[scope1] = map[advertiseKey]originScopedWinner{
		selectedAdvKey: {},
	}
	if dest := selected.destinations[selectedDestinationID{peer: peer1, session: session1}]; dest != nil {
		dest.acknowledged[selectedAdvKey] = selectedAcknowledgment{possible: true, family: family.IPv4Unicast.String()}
	}
	selected.mu.Unlock()

	prePolicyAttrs := makeDrainTestAttrs(100)
	postPolicySentAttrs := makeDrainTestAttrs(200)

	feedSent := func(owner, session, msgID uint64, peer netip.Addr, octet byte, local, configStatic bool, prePolicy wireu.PrePolicyInput) {
		body := buildDrainTestBody(postPolicySentAttrs, []byte{24, 198, 51, octet})
		wu := wireu.NewWireUpdate(body, ctxID)
		aw, attrErr := wu.Attrs()
		require.NoError(t, attrErr)
		rawMsg := &bgptypes.RawMessage{
			WireUpdate:   wu,
			AttrsWire:    aw,
			SourceLocal:  local,
			ConfigStatic: configStatic,
			PrePolicy:    prePolicy,
		}
		se := &rpc.StructuredEvent{
			PeerAddress:        peer.String(),
			PeerOwner:          owner,
			DestinationSession: session,
			MessageID:          msgID,
			RawMessage:         rawMsg,
		}
		if !local {
			se.SourcePeerStr = "192.0.2.50"
			rawMsg.SourceOwner = 50
			rawMsg.SourceConnectionID = 500
			rawMsg.SourceMessageID = msgID
		}
		r.handleSentStructured(se)
	}

	distinctPrePolicy := wireu.PrePolicyInput{
		Rail:               wireu.PrePolicyRailAnnounce,
		ASN4:               true,
		AttributesDistinct: true,
		Attributes:         prePolicyAttrs,
	}

	// Entry A (selectedDispatch-owned local): MUST be skipped.
	feedSent(owner1, session1, 20, peer1, 100, true, false, distinctPrePolicy)
	// Entry B (eligible non-selected local, matching session): MUST be replayed.
	feedSent(owner1, session1, 21, peer1, 101, true, false, distinctPrePolicy)
	// Entry C (received/forwarded, !LocalOrigin): MUST be skipped.
	feedSent(owner1, session1, 22, peer1, 102, false, false, wireu.PrePolicyInput{
		Rail: wireu.PrePolicyRailForward, ASN4: true,
	})
	// Entry D (configured static, ConfigStatic == true): MUST be skipped.
	feedSent(owner1, session1, 23, peer1, 103, true, true, distinctPrePolicy)
	// Entry E (other session 99 != 101): MUST be skipped.
	feedSent(owner1, 99, 24, peer1, 104, true, false, distinctPrePolicy)
	// Entry F (unrecorded export input, ribOutInputUnrecorded): MUST fail closed.
	feedSent(owner1, session1, 25, peer1, 105, true, false, wireu.PrePolicyInput{})

	var captured []rpc.UpdateRouteInput
	r.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
		captured = append(captured, input)
		return nil
	}
	r.updateHook = func(string, map[string]any) {}

	status, answer, err := r.handleCommand(
		ribevents.ReconcileExportLocalCommand, "", []string{peer1.String(), "1", "101"},
	)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	ansMap, ok := answer.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 1, ansMap[reconcileKeyReplayed])
	assert.Equal(t, 0, ansMap[reconcileKeyRefused])
	assert.Equal(t, 1, ansMap[reconcileKeySkippedUnrecorded])

	require.Len(t, captured, 1, "must replay only the single eligible non-selected local entry")
	got := captured[0]
	assert.Equal(t, peer1.String(), got.PeerSelector)
	assert.Equal(t, owner1, got.DestinationOwner)
	assert.Equal(t, session1, got.DestinationSession)
	assert.Greater(t, got.DeadlineMS, int64(0), "bound session replay must set a deadline")
	assert.True(t, strings.Contains(got.Command, "198.51.101.0/24") || strings.Contains(got.Command, "18c63365"),
		"replayed command must carry 198.51.101.0/24: %s", got.Command)
	for _, excluded := range []string{"198.51.100.0/24", "18c63364", "198.51.102.0/24", "18c63366",
		"198.51.103.0/24", "18c63367", "198.51.104.0/24", "18c63368", "198.51.105.0/24", "18c63369"} {
		assert.NotContains(t, got.Command, excluded)
	}

	assert.Equal(t, true, got.Meta[metaKeyReplay])
	assert.Equal(t, "21", got.Meta[bgptypes.SentOwnerMessageMeta])
	assert.Equal(t, true, got.Meta[bgptypes.ReconcileMeta])
	assert.Equal(t, wireu.PrePolicyRailAnnounce.String(), got.Meta[bgptypes.PrePolicyRailMeta])
	assert.Equal(t, true, got.Meta[bgptypes.PrePolicyASN4Meta])
	assert.Equal(t, hex.EncodeToString(prePolicyAttrs), got.Meta[bgptypes.PrePolicyAttributesMeta],
		"must stamp recorded pre-policy attributes, not post-policy sent AttrHandle bytes")
	assert.NotEqual(t, hex.EncodeToString(postPolicySentAttrs), got.Meta[bgptypes.PrePolicyAttributesMeta])

	// Verify unrecorded entry failed closed under doctor-bgp-selected-output.
	logged := logs.String()
	assert.Contains(t, logged, codeDoctorBGPSelectedOutput)
	assert.Contains(t, logged, "198.51.105.0/24")

	// 2. Peer with ONLY unrecorded entries emits zero update-route calls (no fallback).
	peer2 := netip.MustParseAddr("192.0.2.20")
	r.peerMeta[2] = &peerMetadata{Address: peer2, Session: 202, refreshOwner: 2, refreshSession: 202}
	r.peerUp[2] = true
	feedSent(2, 202, 30, peer2, 110, true, false, wireu.PrePolicyInput{})

	captured = nil
	cursorCalls := 0
	r.updateHook = func(cmd string, _ map[string]any) {
		cursorCalls++
		_ = cmd
	}
	status, answer, err = r.handleCommand(
		ribevents.ReconcileExportLocalCommand, "", []string{peer2.String(), "2", "202"},
	)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	ansMap, ok = answer.(map[string]any)
	require.True(t, ok, "reconcile answer is %T, want map[string]any", answer)
	assert.Equal(t, 0, ansMap[reconcileKeyReplayed])
	assert.Equal(t, 1, ansMap[reconcileKeySkippedUnrecorded])
	assert.Empty(t, captured, "unrecorded-only peer must emit zero route commands")
	assert.Equal(t, 0, cursorCalls, "unrecorded-only peer must not even open a cursor session")

	// 3. Stale session ID on a live peer emits nothing.
	status, answer, err = r.handleCommand(
		ribevents.ReconcileExportLocalCommand, "", []string{peer1.String(), "1", "99"},
	)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	ansMap, ok = answer.(map[string]any)
	require.True(t, ok, "reconcile answer is %T, want map[string]any", answer)
	assert.Equal(t, 0, ansMap[reconcileKeyReplayed])
	assert.Equal(t, 0, ansMap[reconcileKeySkippedUnrecorded])
	assert.Empty(t, captured)

	// 4. Unknown peer and empty ribOut return zero counts with no panic.
	status, answer, err = r.handleCommand(
		ribevents.ReconcileExportLocalCommand, "", []string{"192.0.2.99", "99", "999"},
	)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	ansMap, ok = answer.(map[string]any)
	require.True(t, ok, "reconcile answer is %T, want map[string]any", answer)
	assert.Equal(t, 0, ansMap[reconcileKeyReplayed])
	assert.Equal(t, 0, ansMap[reconcileKeySkippedUnrecorded])

	peer3 := netip.MustParseAddr("192.0.2.30")
	r.peerMeta[3] = &peerMetadata{Address: peer3, Session: 303, refreshOwner: 3, refreshSession: 303}
	r.peerUp[3] = true
	status, answer, err = r.handleCommand(
		ribevents.ReconcileExportLocalCommand, "", []string{peer3.String(), "3", "303"},
	)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	ansMap, ok = answer.(map[string]any)
	require.True(t, ok, "reconcile answer is %T, want map[string]any", answer)
	assert.Equal(t, 0, ansMap[reconcileKeyReplayed])
	assert.Equal(t, 0, ansMap[reconcileKeySkippedUnrecorded])

	// 5. Malformed arguments are refused with an operator error naming the command.
	for _, badArgs := range [][]string{
		nil,
		{"192.0.2.10", "1"},
		{"not-an-ip", "1", "101"},
		{"192.0.2.10", "0", "101"},
		{"192.0.2.10", "abc", "101"},
		{"192.0.2.10", "1", "abc"},
	} {
		status, _, err = r.handleCommand(ribevents.ReconcileExportLocalCommand, "", badArgs)
		require.Error(t, err, "args %v must be refused", badArgs)
		assert.Equal(t, statusError, status)
		assert.Contains(t, err.Error(), ribevents.ReconcileExportLocalCommand)
	}

	// 6. Forked JSON transport (handleSent) produces identical filtering,
	// pre-policy stamping, ReconcileMeta, and fail-closed unrecorded handling.
	peer4 := netip.MustParseAddr("192.0.2.40")
	const owner4 = uint64(4)
	const session4 = uint64(404)
	r.peerMeta[owner4] = &peerMetadata{
		Address:        peer4,
		Session:        session4,
		refreshOwner:   owner4,
		refreshSession: session4,
	}
	r.peerUp[owner4] = true
	peer4JSON := mustMarshal(t, PeerInfoJSON{Remote: PeerRemoteInfo{Address: peer4.String(), AS: 65004}})
	r.handleSent(&Event{
		PeerOwner:          owner4,
		DestinationSession: session4,
		Message:            &MessageInfo{Type: rpc.EventKindSent, ID: 41},
		Peer:               peer4JSON,
		RawAttributes:      hex.EncodeToString(postPolicySentAttrs),
		RawNLRI:            map[family.Family]string{family.IPv4Unicast: hex.EncodeToString([]byte{24, 198, 51, 140})},
		RouteMeta:          map[string]any{bgptypes.SourceLocalMeta: true},
		PrePolicy:          distinctPrePolicy,
	})
	r.handleSent(&Event{
		PeerOwner:          owner4,
		DestinationSession: session4,
		Message:            &MessageInfo{Type: rpc.EventKindSent, ID: 42},
		Peer:               peer4JSON,
		RawAttributes:      hex.EncodeToString(postPolicySentAttrs),
		RawNLRI:            map[family.Family]string{family.IPv4Unicast: hex.EncodeToString([]byte{24, 198, 51, 141})},
		RouteMeta:          map[string]any{bgptypes.SourceLocalMeta: true},
		PrePolicy:          wireu.PrePolicyInput{},
	})

	captured = nil
	logs.Reset()
	status, answer, err = r.handleCommand(
		ribevents.ReconcileExportLocalCommand, "", []string{peer4.String(), "4", "404"},
	)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	ansMap, ok = answer.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 1, ansMap[reconcileKeyReplayed])
	assert.Equal(t, 0, ansMap[reconcileKeyRefused])
	assert.Equal(t, 1, ansMap[reconcileKeySkippedUnrecorded])
	require.Len(t, captured, 1)
	assert.Equal(t, true, captured[0].Meta[metaKeyReplay])
	assert.Equal(t, "41", captured[0].Meta[bgptypes.SentOwnerMessageMeta])
	assert.Equal(t, true, captured[0].Meta[bgptypes.ReconcileMeta])
	assert.Equal(t, hex.EncodeToString(prePolicyAttrs), captured[0].Meta[bgptypes.PrePolicyAttributesMeta])
	assert.Contains(t, logs.String(), codeDoctorBGPSelectedOutput)
	assert.Contains(t, logs.String(), "198.51.141.0/24")
}

// TestReconcileExportLocalGoesOnPastHeldBackRoute answers the first of the two
// commands of a group as the engine does for a route that it left alone.
//
// VALIDATES: the second command still leaves, the group counts in neither replayed
// nor refused, and no doctor issue is raised.
// PREVENTS: routes that stay at the peer under the old export policy after a reload,
// because another route of their group is owed by an election.
// Break: return the error of a held-back command from offerGroupCommands.
func TestReconcileExportLocalGoesOnPastHeldBackRoute(t *testing.T) {
	for name, tc := range leftAloneCauses {
		t.Run(name, func(t *testing.T) {
			r := newTestRIBManager(t)
			issues := attachTestIssues(t, r)
			holdTwoCommandGroup(t, r, &bgptypes.RawMessage{
				SourceLocal: true,
				PrePolicy: wireu.PrePolicyInput{
					Rail:               wireu.PrePolicyRailAnnounce,
					ASN4:               true,
					AttributesDistinct: true,
					Attributes:         makeDrainTestAttrs(200),
				},
			})
			var sent []rpc.UpdateRouteInput
			r.updateAnswerHook = func(input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
				sent = append(sent, input)
				if len(sent) == 1 {
					return leftAloneAnswer(tc.cause)
				}
				return &rpc.UpdateRouteOutput{}, nil
			}

			status, answer, err := r.handleCommand(
				ribevents.ReconcileExportLocalCommand, "", []string{"192.0.2.10", "1", "101"},
			)
			require.NoError(t, err)
			require.Equal(t, statusDone, status)
			require.Len(t, sent, 2)
			require.NotEqual(t, sent[0].Command, sent[1].Command)
			require.Equal(t, true, sent[1].Meta[bgptypes.ReconcileMeta])
			require.Equal(t, reconcileExportLocalResult(0, 0, 0), answer)
			r.issues.Flush()
			require.Empty(t, issues.issues())
		})
	}
}
