// Design: docs/architecture/plugin/rib-storage-design.md -- settled selected family refresh and transactional overtaken-receipt retry.
// RFC: standards/rfc/short/rfc7313.md -- Section 4 BoRR/EoRR bracket covering the whole family.
// Related: rib_commands.go -- refreshSelectedCommand, refreshSelected.
// Related: rib_selected_refresh_configured.go -- replayConfiguredSent, configuredForSession.
// Related: rib_replay_tx.go -- executeReplayTransition, errReplayReceiptOvertaken.
package rib

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRIBRefreshSelectedCommand proves the hidden request bgp rib refresh-selected
// command contract, fatal dispatcher handling, settlement barrier, duplicate
// absorption, direct-row Configured-phase inclusion (including ADD-PATH beside a
// selected path), pending-desired metadata preservation, and transactional
// ReplayPhaseCancelled overtaken-receipt retry.
//
// VALIDATES: AC-6, AC-10, AC-12 — refresh-selected validates grammar/tuple,
// refuses nil dispatcher/stale session/unnegotiated family/fatal dispatcher/
// timeout with *opererr.Error, answers only after settlement, absorbs duplicate
// family requests; replayConfiguredSent replays config-static AND direct rows
// (including ADD-PATH direct paths beside selected paths) while keeping
// configuredKey strictly ConfigStatic && LocalOrigin; executeReplayTransition
// ACKs and returns errReplayReceiptOvertaken on ReplayPhaseCancelled for a held
// row so replayConfiguredSent keeps the key pending and retries under the new
// receipt; pendingDesiredEntry and replayInFlightStage preserve selected and
// nextHopSelf.
// PREVENTS: Closing EoRR without direct rows, dropping overtaken held rows on
// ReplayPhaseCancelled, invoking static renewal for direct rows, or answering
// refresh-selected before settlement.
func TestRIBRefreshSelectedCommand(t *testing.T) {
	family.RegisterTestFamilies()

	// 1. Declaration and dispatch table checks.
	foundDecl := false
	for _, decl := range commandDecls() {
		if decl.Name == ribevents.RefreshSelectedCommand {
			foundDecl = true
			assert.True(t, decl.Hidden)
			assert.Equal(t, shapeMap, decl.Shape)
			assert.NotEmpty(t, decl.ShortHelp)
		}
	}
	require.True(t, foundDecl, "refresh-selected must be declared in commandDecls()")
	require.NotNil(t, registeredCommands[ribevents.RefreshSelectedCommand])

	peer := netip.MustParseAddr("192.0.2.250")
	const owner uint64 = 1250
	const session uint64 = 2250

	// 2. Nil dispatcher and argument/tuple refusals.
	rNoDisp := newTestRIBManager(t)
	t.Cleanup(rNoDisp.shutdownReceivedSources)
	rNoDisp.peerUp[owner] = true
	rNoDisp.peerMeta[owner] = &peerMetadata{
		Address: peer, Session: session,
		refreshOwner: owner, refreshSession: session, refreshOrdinary: true,
	}
	status, _, err := rNoDisp.handleCommand(ribevents.RefreshSelectedCommand, "", []string{
		peer.String(), "owner", "1250", "session", "2250", "family", "ipv4/unicast",
	})
	require.Error(t, err)
	assert.Equal(t, statusError, status)
	assert.Contains(t, err.Error(), "an ordinary destination has no deciding refresh worker")
	_, isOper := errors.AsType[*opererr.Error](err)
	assert.True(t, isOper)

	badArgs := [][]string{
		{},
		{peer.String(), "owner", "1250"},
		{"bad-ip", "owner", "1250", "session", "2250", "family", "ipv4/unicast"},
		{peer.String(), "bad", "1250", "session", "2250", "family", "ipv4/unicast"},
		{peer.String(), "owner", "notuint", "session", "2250", "family", "ipv4/unicast"},
		{peer.String(), "owner", "0", "session", "2250", "family", "ipv4/unicast"},
		{peer.String(), "owner", "1250", "bad", "2250", "family", "ipv4/unicast"},
		{peer.String(), "owner", "1250", "session", "notuint", "family", "ipv4/unicast"},
		{peer.String(), "owner", "1250", "session", "0", "family", "ipv4/unicast"},
		{peer.String(), "owner", "1250", "session", "2250", "bad", "ipv4/unicast"},
		{peer.String(), "owner", "1250", "session", "2250", "family", "ipv99/unknown"},
	}
	for _, args := range badArgs {
		st, _, cmdErr := rNoDisp.handleCommand(ribevents.RefreshSelectedCommand, "", args)
		require.Error(t, cmdErr, "args=%v must fail", args)
		assert.Equal(t, statusError, st)
		_, isOperErr := errors.AsType[*opererr.Error](cmdErr)
		assert.True(t, isOperErr)
	}

	// 3. Full dispatcher settlement, duplicate absorption, unnegotiated family, timeout, and fatal error.
	t.Run("settlement_duplicate_and_errors", func(t *testing.T) {
		ctx := selectedDispatchContext(t)
		r := newTestRIBManager(t)
		t.Cleanup(r.shutdownReceivedSources)
		r.peerUp[owner] = true
		r.peerMeta[owner] = &peerMetadata{
			Address: peer, Session: session,
			refreshOwner: owner, refreshSession: session, refreshOrdinary: true,
		}
		d, err := newSelectedDispatch(ctx, func(_ context.Context, in rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
			return selectedDispatchAnswer(in, rpc.SelectedWritten), nil
		}, nil, nil)
		require.NoError(t, err)
		r.selectedDispatch = d
		t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })

		beginSeen := make(chan struct{}, 4)
		releaseEnd := make(chan struct{})
		endCount := 0
		require.NoError(t, d.setRefreshSender(func(work context.Context, in rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
			if in.Action == rpc.SelectedRefreshBegin {
				beginSeen <- struct{}{}
			}
			if in.Action == rpc.SelectedRefreshEnd {
				select {
				case <-releaseEnd:
				case <-work.Done():
					return nil, work.Err()
				}
				endCount++
			}
			return selectedRefreshReceipt(in), nil
		}))
		require.NoError(t, d.destinationOwnerUp(peer, owner, session))
		require.NoError(t, d.barrier(ctx, peer))

		// Wrong tuple refused.
		st, _, tupleErr := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{
			peer.String(), "owner", "1250", "session", "9999", "family", "ipv4/unicast",
		})
		require.Error(t, tupleErr)
		assert.Equal(t, statusError, st)

		// Unnegotiated family (removed from destination's sealed refreshFamilies) refused.
		d.mu.Lock()
		dest := d.destinations[selectedDestinationID{peer: peer, session: session}]
		delete(dest.refreshFamilies, family.IPv6Unicast)
		d.mu.Unlock()
		st, _, unnegErr := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{
			peer.String(), "owner", "1250", "session", "2250", "family", "ipv6/unicast",
		})
		require.Error(t, unnegErr)
		assert.Equal(t, statusError, st)
		assert.Contains(t, unnegErr.Error(), "not registered for this captured Session")

		// Command answers ONLY AFTER settlement + absorbs duplicate queued refresh.
		done := make(chan error, 1)
		var settledAns map[string]any
		go func() {
			var cmdErr error
			settledAns, cmdErr = r.refreshSelected(ctx, boundFamilyRequest{
				peer: peer, owner: owner, session: session, family: family.IPv4Unicast,
			})
			done <- cmdErr
		}()
		select {
		case <-beginSeen:
		case <-ctx.Done():
			t.Fatal("timed out waiting for Begin marker")
		}
		// While Begin is active, command must NOT have answered yet.
		select {
		case err := <-done:
			t.Fatalf("refresh-selected answered before End settled: %v", err)
		default:
		}
		// Queue a duplicate while active: pending queue holds at most one entry for ipv4/unicast.
		require.NoError(t, d.requestRefresh(peer, owner, session, family.IPv4Unicast))
		require.NoError(t, d.requestRefresh(peer, owner, session, family.IPv4Unicast))
		d.mu.Lock()
		require.Len(t, dest.refreshOrder, 1, "duplicate family refresh must be absorbed")
		d.mu.Unlock()

		// Timeout while still blocked returns an *opererr.Error.
		shortCtx, shortCancel := context.WithTimeout(ctx, 20*time.Millisecond)
		defer shortCancel()
		_, timeoutErr := r.refreshSelected(shortCtx, boundFamilyRequest{
			peer: peer, owner: owner, session: session, family: family.IPv4Unicast,
		})
		require.Error(t, timeoutErr)
		_, isOperTimeout := errors.AsType[*opererr.Error](timeoutErr)
		assert.True(t, isOperTimeout)

		// Release End -> both active and the single absorbed pending refresh finish and command settles.
		close(releaseEnd)
		require.NoError(t, <-done)
		assert.Equal(t, true, settledAns["settled"])
		assert.Equal(t, 2, endCount)

		// Fatal dispatcher error surfaces with restart fix.
		d.mu.Lock()
		d.failLocked(errors.New("dispatcher fatal test fault"))
		d.mu.Unlock()
		_, fatalErr := r.refreshSelected(ctx, boundFamilyRequest{
			peer: peer, owner: owner, session: session, family: family.IPv4Unicast,
		})
		require.Error(t, fatalErr)
		operFatal, isOperFatal := errors.AsType[*opererr.Error](fatalErr)
		require.True(t, isOperFatal)
		assert.Contains(t, operFatal.Error(), "dispatcher fatal test fault")
		assert.Equal(t, r.advertiseRepair(), operFatal.Fix())
	})

	// 4. Configured phase: direct rows + ADD-PATH direct row beside selected path +
	// transactional ReplayPhaseCancelled retry + configuredKey strictly ConfigStatic && LocalOrigin.
	t.Run("configured_phase_direct_rows_and_overtaken_retry", func(t *testing.T) {
		ctx := selectedDispatchContext(t)
		r := newTestRIBManager(t)
		t.Cleanup(r.shutdownReceivedSources)
		setReplayTxSupport(r, true)
		t.Cleanup(func() { setReplayTxSupport(r, false) })

		r.peerUp[owner] = true
		r.peerMeta[owner] = &peerMetadata{
			Address: peer, Session: session,
			refreshOwner: owner, refreshSession: session, refreshOrdinary: true,
		}
		encCtx := bgpctx.NewEncodingContext(
			nil,
			&capability.EncodingCaps{
				ASN4: true,
				AddPathMode: map[capability.Family]capability.AddPathMode{
					{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}: capability.AddPathBoth,
				},
			},
			bgpctx.DirectionSend,
		)
		encoding, err := bgpctx.Registry.Register(encCtx)
		require.NoError(t, err)

		// Record 3 paths on the SAME prefix (198.51.100.0/24) under ADD-PATH + 1 config-static prefix (198.51.101.0/24):
		// - PathID 1 on 198.51.100.0/24: Selected=true (Routes phase -> MUST be skipped by Configured phase)
		// - PathID 2 on 198.51.100.0/24: LocalOrigin=true, ConfigStatic=false, Selected=false (direct row -> MUST be replayed with configuredKey=false)
		// - PathID 1 on 198.51.101.0/24: LocalOrigin=true, ConfigStatic=true, Selected=false (config-static -> MUST be replayed with configuredKey=true)
		recordAddPath := func(lastOctet byte, pathID uint32, msgID uint64, cfgStatic, nhSelf, selected bool) {
			t.Helper()
			body := []byte{
				0, 0, 0, 14,
				0x40, 1, 1, 0,
				0x40, 2, 0,
				0x40, 3, 4, 192, 0, 2, 1,
				byte(pathID >> 24), byte(pathID >> 16), byte(pathID >> 8), byte(pathID),
				24, 198, 51, lastOctet,
			}
			wu := wireu.NewWireUpdate(body, encoding)
			aw, attrErr := wu.Attrs()
			require.NoError(t, attrErr)
			r.handleSentStructured(&rpc.StructuredEvent{
				PeerAddress: peer.String(), PeerOwner: owner,
				DestinationSession: session, MessageID: msgID,
				RawMessage: &bgptypes.RawMessage{
					Type: msgtype.TypeUPDATE, MessageID: msgID,
					WireUpdate: wu, AttrsWire: aw,
					SourceLocal: true, ConfigStatic: cfgStatic, NextHopSelf: nhSelf, Selected: selected,
					PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true},
				},
			})
		}

		recordAddPath(100, 1, 4001, false, true, true)  // Selected path on 198.51.100.0/24
		recordAddPath(100, 2, 4002, false, true, false) // Direct path on 198.51.100.0/24
		recordAddPath(101, 1, 4003, true, false, false) // Config-static path on 198.51.101.0/24

		input := rpc.SelectRefreshInput{
			Destination: peer.String(), PeerOwner: owner,
			DestinationSession: session, Family: family.IPv4Unicast.String(),
		}
		var state selectedConfiguredRefresh

		// Track every offer's configuredKey flag and receipt; inject ReplayPhaseCancelled
		// on the first offer for receipt 4002 to prove overtaken-receipt retry!
		overtakenOnce := false
		ackCountOnOvertaken := 0
		seenOffers := make(map[string]any)
		candBody := buildTestIPv4UpdateBody(nil, prePolicySentAttrs, []byte{24, 198, 51, 100})

		sendTx := func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
			txStr, _ := in.Meta[bgptypes.ReplayTxMeta].(string)
			var tx uint64
			for i := range len(txStr) {
				tx = tx*10 + uint64(txStr[i]-'0')
			}
			switch act {
			case replayControlActionOffer:
				receipt, _ := in.Meta[bgptypes.SentOwnerMessageMeta].(string)
				seenOffers[receipt] = in.Meta[bgptypes.ReplayConfiguredKeyMeta]
				if receipt == "4002" && !overtakenOnce {
					overtakenOnce = true
					return &rpc.UpdateRouteOutput{
						ReplayResult: &rpc.ReplayResult{
							Phase: rpc.ReplayPhaseCancelled, TxID: tx,
							Destination: peer.String(), DestinationSession: session,
							Cut: 10, Digest: "ov01", StatusOnly: true,
						},
					}, nil
				}
				return &rpc.UpdateRouteOutput{
					ReplayResult: &rpc.ReplayResult{
						Phase: rpc.ReplayPhasePrepared, TxID: tx,
						Destination: peer.String(), DestinationSession: session,
						Cut: 10, Digest: "ok01", Candidate: candBody,
					},
				}, nil
			case replayControlActionCommit:
				return &rpc.UpdateRouteOutput{
					Announced: 1,
					ReplayResult: &rpc.ReplayResult{
						Phase: rpc.ReplayPhaseCommitted, TxID: tx,
						Destination: peer.String(), DestinationSession: session,
						Cut: 11, Digest: "ok01", FinalMessageID: 9000,
					},
				}, nil
			case replayControlActionAck:
				if overtakenOnce && ackCountOnOvertaken == 0 {
					ackCountOnOvertaken++
				}
				return &rpc.UpdateRouteOutput{
					ReplayResult: &rpc.ReplayResult{
						Phase: rpc.ReplayPhaseCancelled, TxID: tx,
						Destination: peer.String(), DestinationSession: session,
						Cut: 11, Digest: "ok01", StatusOnly: true,
					},
				}, nil
			default:
				return nil, errors.New("unexpected action: " + act)
			}
		}

		// First attempt hits ReplayPhaseCancelled on receipt 4002 -> MUST return errReplayReceiptOvertaken
		// AFTER sending ack, and MUST NOT pop state.pending[0]!
		firstErr := r.replayConfiguredSent(ctx, input, &state, sendTx)
		require.ErrorIs(t, firstErr, errReplayReceiptOvertaken)
		assert.Equal(t, 1, ackCountOnOvertaken, "executeReplayTransition must ACK before returning errReplayReceiptOvertaken")
		require.NotEmpty(t, state.pending, "overtaken key must stay pending for worker retry")

		// Now apply the newer sent event (receipt 4020) for PathID 2 on 198.51.100.0/24.
		recordAddPath(100, 2, 4020, false, true, false)

		// Retry succeeds cleanly under receipt 4020 and finishes the Configured phase!
		require.NoError(t, r.replayConfiguredSent(ctx, input, &state, sendTx))
		assert.Empty(t, state.pending)

		// Verify: PathID 1 (receipt 4001, Selected=true) was NEVER offered!
		_, sawSelected := seenOffers["4001"]
		assert.False(t, sawSelected, "selected path on same ADD-PATH prefix must NOT be replayed by Configured phase")

		// Verify: direct row (4002 -> 4020) had configuredKey == false (absent), while config-static (4003) had configuredKey == true!
		valDirect, sawDirect := seenOffers["4020"]
		require.True(t, sawDirect, "direct path must be replayed under its updated receipt")
		assert.Nil(t, valDirect, "direct row must NEVER set ReplayConfiguredKeyMeta")

		valCfg, sawCfg := seenOffers["4003"]
		require.True(t, sawCfg, "config-static path must be replayed")
		assert.Equal(t, true, valCfg, "config-static row must set ReplayConfiguredKeyMeta=true")

		// Verify ACK error takes precedence over errReplayReceiptOvertaken.
		recordAddPath(100, 2, 4030, false, true, false)
		var ackFailState selectedConfiguredRefresh
		ackFailure := errors.New("ack transport error")
		ackErr := r.replayConfiguredSent(ctx, input, &ackFailState, func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
			txStr, _ := in.Meta[bgptypes.ReplayTxMeta].(string)
			var tx uint64
			for i := range len(txStr) {
				tx = tx*10 + uint64(txStr[i]-'0')
			}
			if act == replayControlActionOffer {
				return &rpc.UpdateRouteOutput{
					ReplayResult: &rpc.ReplayResult{
						Phase: rpc.ReplayPhaseCancelled, TxID: tx,
						Destination: peer.String(), DestinationSession: session,
						Cut: 10, Digest: "ov02", StatusOnly: true,
					},
				}, nil
			}
			return nil, ackFailure
		})
		require.ErrorIs(t, ackErr, ackFailure)
		require.NotErrorIs(t, ackErr, errReplayReceiptOvertaken)
	})

	// 5. Pending desired entry & replayInFlightStage preserve NextHopSelf and Selected,
	// and configuredPendingFamiliesLocked / replayConfiguredSent include direct pending rows
	// while keeping configuredKey strictly ConfigStatic && LocalOrigin.
	t.Run("pending_desired_and_stage_preserve_scalars", func(t *testing.T) {
		r := newTestRIBManager(t)
		t.Cleanup(r.shutdownReceivedSources)
		setReplayTxSupport(r, true)
		t.Cleanup(func() { setReplayTxSupport(r, false) })

		r.peerUp[owner] = true
		r.peerMeta[owner] = &peerMetadata{
			Address: peer, Session: session,
			refreshOwner: owner, refreshSession: session, refreshOrdinary: true,
		}
		pfx := netip.MustParsePrefix("198.51.102.0/24")
		key := ribOutKey{Prefix: pfx}
		entry := ribOutEntry{
			MsgID:              7001,
			DestinationSession: session,
			ConfigStatic:       false,
			NextHopSelf:        true,
			Selected:           false,
			LocalOrigin:        true,
			NextHop:            "192.0.2.1",
			InputKind:          ribOutInputEmpty,
			InputRail:          wireu.PrePolicyRailAnnounce,
			InputASN4:          true,
		}
		pending := pendingDesiredFromRibOut(owner, session, family.IPv4Unicast, key, entry, "v1:direct:cert", 5)
		require.NotNil(t, pending)
		t.Cleanup(pending.release)
		assert.True(t, pending.nextHopSelf)
		assert.False(t, pending.selected)
		assert.True(t, pending.configuredRefreshEligible())
		asEntry := pending.asRibOutEntry()
		assert.True(t, asEntry.NextHopSelf)
		assert.False(t, asEntry.Selected)

		// Selected local pending entry is NOT eligible for Configured phase.
		selectedEntry := entry
		selectedEntry.Selected = true
		selectedPending := pendingDesiredFromRibOut(owner, session, family.IPv4Unicast, key, selectedEntry, "v1:sel:cert", 5)
		require.NotNil(t, selectedPending)
		t.Cleanup(selectedPending.release)
		assert.True(t, selectedPending.selected)
		assert.False(t, selectedPending.configuredRefreshEligible())

		// Store direct pending entry and verify configuredPendingFamiliesLocked includes it.
		r.peerMu.Lock()
		r.storePendingDesiredLocked(pending.clone())
		fams := r.configuredPendingFamiliesLocked(owner, session)
		r.peerMu.Unlock()
		require.Equal(t, []family.Family{family.IPv4Unicast}, fams)

		// Verify stageFromTransition preserves nextHopSelf and selected from held and pending.
		stage := stageFromTransition(&replayTransitionRequest{
			target:        replayDestination{peer: peer, owner: owner, session: session},
			family:        family.IPv4Unicast,
			key:           key,
			configuredKey: false,
			pending:       pending,
		}, 1, &rpc.ReplayResult{Cut: 5, Digest: "d1", Candidate: []byte{1, 2, 3}})
		t.Cleanup(stage.release)
		assert.True(t, stage.nextHopSelf)
		assert.False(t, stage.selected)
		stageAsRibOut := stage.asRibOutEntry()
		assert.True(t, stageAsRibOut.NextHopSelf)
		assert.False(t, stageAsRibOut.Selected)
	})
}
