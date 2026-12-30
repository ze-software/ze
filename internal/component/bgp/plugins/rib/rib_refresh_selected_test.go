// Design: docs/architecture/plugin/rib-storage-design.md -- settled selected family refresh and transactional overtaken-receipt retry.
// RFC: standards/rfc/short/rfc7313.md -- Section 4 BoRR/EoRR bracket covering the whole family.
// Related: rib_commands.go -- refreshSelectedCommand, refreshSelected.
// Related: rib_selected_refresh_configured.go -- replayConfiguredSent, configuredForSession.
// Related: rib_replay_tx.go -- executeReplayTransition, errReplayReceiptOvertaken.
package rib

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrpool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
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
			assert.Equal(t, shapeMap, decl.Shape)
		}
	}
	require.True(t, foundDecl, "refresh-selected must be declared in commandDecls()")
	assertHiddenCommandNode(t, ribCommandTree(t), ribevents.RefreshSelectedCommand)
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

const testConfiguredRIBInstanceName = "rib-west"

// newTestRIBManagerWithInstanceName returns a RIBManager whose SDK plugin has
// completed Stage 1 declare-registration with the engine-acknowledged
// configured instance name testConfiguredRIBInstanceName, so advertiseRepair
// returns "ze request plugin restart " + testConfiguredRIBInstanceName.
func newTestRIBManagerWithInstanceName(t *testing.T) *RIBManager {
	t.Helper()
	instanceName := testConfiguredRIBInstanceName
	registerBuiltinCommands()
	pluginEnd, engineEnd := net.Pipe()
	p := sdk.NewWithConn(pluginName, pluginEnd)
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	p.OnConfigure(func([]sdk.ConfigSection) error {
		return errors.New("instance identity acknowledged")
	})
	runDone := make(chan error, 1)
	go func() { runDone <- p.Run(ctx, &sdk.Registration{}) }()

	select {
	case req := <-mux.Requests():
		require.Equal(t, rpc.MethodDeclareRegistration, req.Method)
		require.NoError(t, mux.SendResult(ctx, req.ID, map[string]any{
			"protocol-version": rpc.ProtocolVersion,
			"plugin-name":      instanceName,
		}))
	case <-ctx.Done():
		t.Fatalf("timed out waiting for Stage 1 declare-registration: %v", ctx.Err())
	}

	_, _ = mux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{})
	cancel()
	_ = mux.Close()
	_ = engineEnd.Close()
	select {
	case err := <-runDone:
		t.Logf("runDone delivered: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SDK Run exit")
	}
	_ = p.Close()
	require.Equal(t, instanceName, p.InstanceName())
	r := newRIBManager(p)
	t.Cleanup(r.shutdownReceivedSources)
	return r
}

// compileDeclPattern turns a declared failure template containing placeholders
// into a strict anchored regular expression.
func compileDeclPattern(t *testing.T, template string) *regexp.Regexp {
	t.Helper()
	type placeholder struct {
		token string
		expr  string
	}
	tokens := []placeholder{
		{token: " [family <afi/safi>]", expr: `(?: family [a-z0-9_-]+/[a-z0-9_-]+)?`},
		{token: "destination(s)", expr: `destinations?`},
		{token: "<configured-name>", expr: `[A-Za-z0-9._-]+`},
		{token: "<peer>", expr: `[0-9a-fA-F:.]+`},
		{token: "<afi/safi>", expr: `[a-z0-9_-]+/[a-z0-9_-]+`},
		{token: "<family>", expr: `(?:all families|[a-z0-9_-]+/[a-z0-9_-]+)`},
		{token: "<owner>", expr: `[1-9][0-9]*`},
		{token: "<nonzero-owner>", expr: `[1-9][0-9]*`},
		{token: "<peer-owner>", expr: `[1-9][0-9]*`},
		{token: "<destination-session>", expr: `[1-9][0-9]*`},
		{token: "<count>", expr: `[1-9][0-9]*`},
		{token: "<prefix>", expr: `[^\s:;]+`},
		{token: "<cause>", expr: `(?s:.+)`},
		{token: "<failure>", expr: `(?s:.+)`},
		{token: "<warnings>", expr: `(?s:.+)`},
	}
	quoted := regexp.QuoteMeta(template)
	for _, p := range tokens {
		quoted = strings.ReplaceAll(quoted, regexp.QuoteMeta(p.token), p.expr)
	}
	return regexp.MustCompile("^" + quoted + "$")
}

func matchDeclFix(t *testing.T, declFix, gotFix string) bool {
	t.Helper()
	if gotFix == declFix {
		return true
	}
	return compileDeclPattern(t, declFix).MatchString(gotFix)
}

func matchSingleFaultDecl(t *testing.T, decl command.CommandFailure, rendered *opererr.Error) bool {
	t.Helper()
	if !matchDeclFix(t, decl.Fix, rendered.Fix()) {
		return false
	}
	// Direct opererr.New match: Problem matches decl.Message and Why matches decl.Why.
	if rendered.Problem() == decl.Message || compileDeclPattern(t, decl.Message).MatchString(rendered.Problem()) {
		if decl.Why == "" || rendered.Why() == decl.Why || compileDeclPattern(t, decl.Why).MatchString(rendered.Why()) {
			return true
		}
	}
	// Wrapped opererr.Wrap match: decl.Message is "<problem>: <cause>" and
	// rendered.Why() is "<decl.Why>: <cause>".
	probTpl, causeTpl, hasCause := strings.Cut(decl.Message, ": ")
	if !hasCause {
		return false
	}
	if !compileDeclPattern(t, probTpl).MatchString(rendered.Problem()) {
		return false
	}
	whyPattern := decl.Why + ": " + causeTpl
	return compileDeclPattern(t, whyPattern).MatchString(rendered.Why())
}

var ownerExcludedProblemPattern = regexp.MustCompile(
	`^The owner-excluded route replay failed for ([1-9][0-9]*) destinations? \((all families|[a-z0-9_-]+/[a-z0-9_-]+)\)$`,
)

func matchOwnerExcludedDecl(t *testing.T, decl command.CommandFailure, rendered *opererr.Error) bool {
	t.Helper()
	// Groups (1) and (2) match as single-fault operator errors.
	if !strings.HasPrefix(decl.Message, "The owner-excluded route replay failed for ") {
		return matchSingleFaultDecl(t, decl, rendered)
	}
	if !matchDeclFix(t, decl.Fix, rendered.Fix()) {
		return false
	}
	sub := ownerExcludedProblemPattern.FindStringSubmatch(rendered.Problem())
	if len(sub) != 3 {
		return false
	}
	whyLines := strings.Split(rendered.Why(), "\n")
	// Rung (iii): two or more live destinations failed; repeat command as typed.
	if decl.Message == "The owner-excluded route replay failed for <count> destinations (<family>)" {
		return sub[1] != "1" && len(whyLines) >= 2 && strings.Contains(rendered.Why(), "no EoRR")
	}
	// Several failed families of one live destination: repair that one alone.
	if decl.Message == "The owner-excluded route replay failed for 1 destination (all families)" {
		return rendered.Problem() == decl.Message && len(whyLines) >= 2 && strings.Contains(rendered.Why(), "no EoRR")
	}
	_, causeTag, hasTag := strings.Cut(decl.Message, "): ")
	if !hasTag {
		return false
	}
	for _, line := range whyLines {
		if ownerExcludedWhyLineMatchesTag(line, causeTag) {
			return true
		}
	}
	return false
}

func ownerExcludedWhyLineMatchesTag(line, causeTag string) bool {
	switch causeTag {
	case "selected dispatcher failed fatally":
		return strings.Contains(line, "the dispatcher stopped deciding output for every destination, so no refresh can settle and the bracket was left open with no EoRR")
	case "selected refresh dispatcher has stopped":
		return strings.Contains(line, "selected refresh dispatcher has stopped") && strings.Contains(line, "no EoRR")
	case "selected refresh family was not registered for this captured Session":
		return strings.Contains(line, "selected refresh family was not registered for this captured Session") && strings.Contains(line, "no EoRR")
	case "selected refresh marker writer is unavailable":
		return strings.Contains(line, "selected refresh marker writer is unavailable") && strings.Contains(line, "no EoRR")
	case "selected refresh owner differs from the captured Session":
		return strings.Contains(line, "selected refresh owner differs from the ") && strings.Contains(line, "no EoRR")
	case "ordinary destination did not queue or settle before the deadline":
		return (strings.Contains(line, "selected output") || strings.Contains(line, "context deadline exceeded") || strings.Contains(line, "context canceled")) && strings.Contains(line, "no EoRR")
	case "captured ordinary destination session ended":
		return strings.Contains(line, "selected output to ") && strings.Contains(line, "retired that Session") && strings.Contains(line, "new session's initial advertisement sends this family again")
	case "captured auxiliary destination session ended":
		return !strings.Contains(line, "selected output to ") && strings.Contains(line, "new session's initial advertisement sends this family again")
	case "overtaken row did not settle before the command deadline":
		return strings.Contains(line, "overtaken row ") && strings.Contains(line, "did not settle before the command deadline") && strings.Contains(line, "no EoRR")
	case "auxiliary BoRR, bound replay, or EoRR request failed":
		return strings.Contains(line, "no EoRR") &&
			!strings.Contains(line, "overtaken row ") &&
			!strings.Contains(line, "selected refresh") &&
			!strings.Contains(line, "selected output") &&
			!strings.Contains(line, "dispatcher stopped deciding")
	default:
		return false
	}
}

// TestRIBCommandFailureDeclarations proves AC-12 in both directions for
// request bgp rib refresh-selected, request bgp rib refeed-local, and
// clear bgp rib out-excluding-owner.
//
// VALIDATES: AC-12 — (a) every declared failure in the command registry is
// produced by driving its handler and matches the declared operator text and
// fix; (b) every error return of each handler as written matches at least one
// declared failure; clear bgp rib out-excluding-owner groups (3) and (4) build
// one *opererr.Error counting failed destinations with the family scope, one
// why line per failed destination, and exact 4-rung fix precedence while group
// (2) preserves "ze show rib bgp | status"; clear bgp rib out-excluding-owner
// failures surface through BuildCommandHelp; refeed-local declares neither
// unnegotiated family nor stopped dispatcher.
// PREVENTS: undeclared handler refusals, stale/unreachable failure
// declarations, wrong fix precedence on out-excluding-owner, or missing help
// failure metadata.
func TestRIBCommandFailureDeclarations(t *testing.T) {
	family.RegisterTestFamilies()
	const configuredName = testConfiguredRIBInstanceName
	wantRestartFix := "ze request plugin restart " + configuredName

	// 1. Validate Stage 1 declarations and confirm registry + BuildCommandHelp parity.
	pluginDecls, err := command.PluginFailuresFromDecls(commandDecls())
	require.NoError(t, err)
	const testOwner = "bgp-rib-ac12-test"
	require.NoError(t, command.RegisterPluginFailures(testOwner, pluginDecls))
	t.Cleanup(func() { command.UnregisterPluginFailures(testOwner) })

	refreshDecls := command.DeclaredForCommand(ribevents.RefreshSelectedCommand).Failures
	refeedDecls := command.DeclaredForCommand(ribevents.RefeedLocalCommand).Failures
	excludedDecls := command.DeclaredForCommand(ownerExcludedResendCommand).Failures
	require.NotEmpty(t, refreshDecls)
	require.NotEmpty(t, refeedDecls)
	require.NotEmpty(t, excludedDecls)
	require.Equal(t, refreshDecls, command.FailuresForCommand(ribevents.RefreshSelectedCommand))
	require.Equal(t, refeedDecls, command.FailuresForCommand(ribevents.RefeedLocalCommand))
	require.Equal(t, excludedDecls, command.FailuresForCommand(ownerExcludedResendCommand))

	// Visible command clear bgp rib out-excluding-owner exposes its failures in BuildCommandHelp.
	helpResp := pluginserver.BuildCommandHelp(pluginserver.CommandHelpText{
		Name:      ownerExcludedResendCommand,
		ShortHelp: commandNodeSummary(t, ribCommandTree(t), ownerExcludedResendCommand),
		Source:    pluginName,
	})
	require.NotNil(t, helpResp)
	helpMap, ok := helpResp.Data.(plugin.Map)
	require.True(t, ok, "BuildCommandHelp must return plugin.Map data")
	require.Equal(t, excludedDecls, helpMap["failures"])

	// AC-12 negative control: refeed-local must declare neither unnegotiated family nor stopped dispatcher.
	for _, decl := range refeedDecls {
		lower := strings.ToLower(decl.Message + " " + decl.Why)
		assert.NotContains(t, lower, "not registered for this captured session")
		assert.NotContains(t, lower, "dispatcher has stopped")
	}

	// 2. Both-direction verification for request bgp rib refresh-selected.
	t.Run("refresh_selected", func(t *testing.T) {
		peer := netip.MustParseAddr("192.0.2.250")
		const owner uint64 = 1250
		const session uint64 = 2250
		validArgs := []string{peer.String(), "owner", "1250", "session", "2250", "family", "ipv4/unicast"}

		type failureCase struct {
			name string
			run  func(t *testing.T) error
		}
		setupOrdinary := func(t *testing.T, bindRefresh bool, holdEnd chan struct{}) (*RIBManager, *selectedDispatch) {
			t.Helper()
			ctx := selectedDispatchContext(t)
			r := newTestRIBManagerWithInstanceName(t)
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
			t.Cleanup(func() {
				if holdEnd != nil {
					select {
					case <-holdEnd:
					default:
						close(holdEnd)
					}
				}
				require.NoError(t, d.stop(ctx))
			})
			if bindRefresh {
				require.NoError(t, d.setRefreshSender(func(work context.Context, in rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
					if holdEnd != nil && in.Action == rpc.SelectedRefreshEnd {
						select {
						case <-holdEnd:
						case <-work.Done():
							return nil, work.Err()
						}
					}
					return selectedRefreshReceipt(in), nil
				}))
			}
			return r, d
		}

		cases := []failureCase{
			{name: "wrong_arg_count", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{peer.String()})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_peer_ip", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{"not-an-ip", "owner", "1250", "session", "2250", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_owner_keyword", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{peer.String(), "wrong", "1250", "session", "2250", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_owner_uint", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{peer.String(), "owner", "abc", "session", "2250", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "zero_owner", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{peer.String(), "owner", "0", "session", "2250", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_session_keyword", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{peer.String(), "owner", "1250", "wrong", "2250", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_session_uint", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{peer.String(), "owner", "1250", "session", "abc", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "zero_session", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{peer.String(), "owner", "1250", "session", "0", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_family_keyword", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{peer.String(), "owner", "1250", "session", "2250", "wrong", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "unknown_family", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{peer.String(), "owner", "1250", "session", "2250", "family", "ipv99/bogus"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "nil_selected_dispatcher", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				r.peerUp[owner] = true
				r.peerMeta[owner] = &peerMetadata{Address: peer, Session: session, refreshOwner: owner, refreshSession: session, refreshOrdinary: true}
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", validArgs)
				require.Equal(t, statusError, st)
				rendered, parseErr := opererr.FromRendered(err.Error())
				require.NoError(t, parseErr)
				assert.Equal(t, wantRestartFix, rendered.Fix())
				return err
			}},
			{name: "tuple_not_current", run: func(t *testing.T) error {
				r, _ := setupOrdinary(t, true, nil)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{peer.String(), "owner", "1250", "session", "9999", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "request_refresh_stopped", run: func(t *testing.T) error {
				r, d := setupOrdinary(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, owner, session))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				require.NoError(t, d.stop(selectedDispatchContext(t)))
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "request_refresh_unadmitted_destination", run: func(t *testing.T) error {
				r, _ := setupOrdinary(t, true, nil)
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "request_refresh_wrong_owner", run: func(t *testing.T) error {
				r, d := setupOrdinary(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, owner+1, session))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "request_refresh_retired_destination", run: func(t *testing.T) error {
				r, d := setupOrdinary(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, owner, session))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				d.mu.Lock()
				dest := d.destinations[selectedDestinationID{peer: peer, session: session}]
				d.settleRetiredLocked(dest, &sessionRetiredRefusal{refusal: rpc.ErrTargetSessionRetired})
				d.mu.Unlock()
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "request_refresh_family_not_negotiated", run: func(t *testing.T) error {
				r, d := setupOrdinary(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, owner, session))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				d.mu.Lock()
				delete(d.destinations[selectedDestinationID{peer: peer, session: session}].refreshFamilies, family.IPv6Unicast)
				d.mu.Unlock()
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", []string{peer.String(), "owner", "1250", "session", "2250", "family", "ipv6/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "request_refresh_marker_writer_unavailable", run: func(t *testing.T) error {
				r, d := setupOrdinary(t, false, nil)
				require.NoError(t, d.destinationOwnerUp(peer, owner, session))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "request_refresh_active_owner_mismatch", run: func(t *testing.T) error {
				holdEnd := make(chan struct{})
				r, d := setupOrdinary(t, true, holdEnd)
				require.NoError(t, d.destinationOwnerUp(peer, owner, session))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				d.mu.Lock()
				dest := d.destinations[selectedDestinationID{peer: peer, session: session}]
				dest.refreshActive = &selectedRefreshRun{
					phase: selectedRefreshEnd,
					input: rpc.SelectRefreshInput{PeerOwner: owner + 99},
				}
				d.mu.Unlock()
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", validArgs)
				d.mu.Lock()
				dest.refreshActive = nil
				d.mu.Unlock()
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "request_refresh_queued_owner_mismatch", run: func(t *testing.T) error {
				r, d := setupOrdinary(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, owner, session))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				d.mu.Lock()
				dest := d.destinations[selectedDestinationID{peer: peer, session: session}]
				dest.refreshPending = map[family.Family]uint64{family.IPv4Unicast: owner + 99}
				d.mu.Unlock()
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "fatal_dispatcher", run: func(t *testing.T) error {
				r, d := setupOrdinary(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, owner, session))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				d.mu.Lock()
				d.failLocked(errors.New("selected worker fatal fault"))
				d.mu.Unlock()
				st, _, err := r.handleCommand(ribevents.RefreshSelectedCommand, "", validArgs)
				require.Equal(t, statusError, st)
				rendered, parseErr := opererr.FromRendered(err.Error())
				require.NoError(t, parseErr)
				assert.Equal(t, wantRestartFix, rendered.Fix())
				return err
			}},
			{name: "unsettled_at_deadline", run: func(t *testing.T) error {
				holdEnd := make(chan struct{})
				r, d := setupOrdinary(t, true, holdEnd)
				require.NoError(t, d.destinationOwnerUp(peer, owner, session))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				shortCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
				defer cancel()
				_, err := r.refreshSelected(shortCtx, boundFamilyRequest{
					peer: peer, owner: owner, session: session, family: family.IPv4Unicast,
				})
				return err
			}},
		}

		matched := make([]bool, len(refreshDecls))
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				gotErr := tc.run(t)
				require.Error(t, gotErr)
				rendered, parseErr := opererr.FromRendered(gotErr.Error())
				require.NoError(t, parseErr, "handler error must be a rendered operator error: %v", gotErr)
				foundAny := false
				for i, decl := range refreshDecls {
					if matchSingleFaultDecl(t, decl, rendered) {
						matched[i] = true
						foundAny = true
					}
				}
				assert.True(t, foundAny, "reverse check failed: refusal %q matched no declared failure", gotErr.Error())
			})
		}
		for i, decl := range refreshDecls {
			assert.True(t, matched[i], "forward check failed: declared failure %d (%q) was never produced", i, decl.Message)
		}
	})

	// 3. Both-direction verification for request bgp rib refeed-local.
	t.Run("refeed_local", func(t *testing.T) {
		peer := netip.MustParseAddr("192.0.2.251")
		const owner uint64 = 1251
		const session uint64 = 2251
		validArgs := []string{peer.String(), "owner", "1251", "session", "2251", "family", "ipv4/unicast"}

		setupDirect := func(t *testing.T, msgIDs ...uint64) *RIBManager {
			t.Helper()
			r := newTestRIBManagerWithInstanceName(t)
			r.peerUp[owner] = true
			r.peerMeta[owner] = &peerMetadata{
				Address: peer, Session: session,
				refreshOwner: owner, refreshSession: session,
			}
			for i, msgID := range msgIDs {
				handle, err := pool.RibOut.Intern([]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1})
				require.NoError(t, err)
				pfx := netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 51, byte(100 + i), 0}), 24)
				r.ribOut.Set(owner, family.IPv4Unicast, ribOutKey{Prefix: pfx}, ribOutEntry{
					MsgID:              msgID,
					DestinationSession: session,
					AttrHandle:         handle,
					LocalOrigin:        true,
					NextHop:            "192.0.2.1",
					InputKind:          ribOutInputSharesSent,
					InputRail:          wireu.PrePolicyRailAnnounce,
					InputASN4:          true,
				})
			}
			t.Cleanup(func() {
				r.peerMu.Lock()
				r.ribOut.ReleaseAndDeletePeer(owner)
				r.peerMu.Unlock()
			})
			return r
		}

		type failureCase struct {
			name string
			run  func(t *testing.T) error
		}
		cases := []failureCase{
			{name: "wrong_arg_count", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{peer.String()})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_peer_ip", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{"bad-ip", "owner", "1251", "session", "2251", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_owner_keyword", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{peer.String(), "bad", "1251", "session", "2251", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_owner_uint", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{peer.String(), "owner", "abc", "session", "2251", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "zero_owner", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{peer.String(), "owner", "0", "session", "2251", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_session_keyword", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{peer.String(), "owner", "1251", "bad", "2251", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_session_uint", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{peer.String(), "owner", "1251", "session", "abc", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "zero_session", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{peer.String(), "owner", "1251", "session", "0", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bad_family_keyword", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{peer.String(), "owner", "1251", "session", "2251", "bad", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "unknown_family", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{peer.String(), "owner", "1251", "session", "2251", "family", "ipv99/bogus"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "tuple_not_current", run: func(t *testing.T) error {
				r := setupDirect(t, 5001)
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{peer.String(), "owner", "1251", "session", "9999", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "nil_sender", run: func(t *testing.T) error {
				r := setupDirect(t, 5001)
				_, err := r.refeedLocal(t.Context(), boundFamilyRequest{
					peer: peer, owner: owner, session: session, family: family.IPv4Unicast,
				}, nil)
				rendered, parseErr := opererr.FromRendered(err.Error())
				require.NoError(t, parseErr)
				assert.Equal(t, wantRestartFix, rendered.Fix())
				return err
			}},
			{name: "deadline_passed_before_row", run: func(t *testing.T) error {
				r := setupDirect(t, 5001)
				expiredCtx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
				defer cancel()
				_, err := r.refeedLocal(expiredCtx, boundFamilyRequest{
					peer: peer, owner: owner, session: session, family: family.IPv4Unicast,
				}, func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					return &rpc.UpdateRouteOutput{Announced: 1}, nil
				})
				return err
			}},
			{name: "session_ended_mid_loop", run: func(t *testing.T) error {
				r := setupDirect(t, 5001, 5002)
				r.replaySendHook = func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					r.peerMu.Lock()
					r.peerMeta[owner].refreshSession = session + 1
					r.peerMu.Unlock()
					return &rpc.UpdateRouteOutput{Announced: 1}, nil
				}
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "row_missing_receipt", run: func(t *testing.T) error {
				r := setupDirect(t, 0)
				r.replaySendHook = func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					return &rpc.UpdateRouteOutput{Announced: 1}, nil
				}
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "session_retired_by_engine", run: func(t *testing.T) error {
				r := setupDirect(t, 5001)
				r.replaySendHook = func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					return &rpc.UpdateRouteOutput{
						Failure:      "target session retired",
						FailureCause: rpc.UpdateRouteFailureTargetRetired,
					}, rpc.ErrTargetSessionRetired
				}
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bound_request_error", run: func(t *testing.T) error {
				r := setupDirect(t, 5001)
				r.replaySendHook = func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					return nil, errors.New("engine transport disconnected")
				}
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bound_request_nil_output", run: func(t *testing.T) error {
				r := setupDirect(t, 5001)
				r.replaySendHook = func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					return nil, nil //nolint:nilnil // the case under test is an engine answer with neither output nor error
				}
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "bound_request_output_failure", run: func(t *testing.T) error {
				r := setupDirect(t, 5001)
				r.replaySendHook = func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					return &rpc.UpdateRouteOutput{Failure: "export policy denied rebuild"}, nil
				}
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "row_not_rebuilt_warning", run: func(t *testing.T) error {
				r := setupDirect(t, 5001)
				r.replaySendHook = func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					return &rpc.UpdateRouteOutput{
						Announced: 1,
						Warnings:  []string{"bound rebuild skipped overtaken receipt"},
					}, nil
				}
				st, _, err := r.handleCommand(ribevents.RefeedLocalCommand, "", validArgs)
				require.Equal(t, statusError, st)
				return err
			}},
		}

		matched := make([]bool, len(refeedDecls))
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				gotErr := tc.run(t)
				require.Error(t, gotErr)
				rendered, parseErr := opererr.FromRendered(gotErr.Error())
				require.NoError(t, parseErr, "handler error must be a rendered operator error: %v", gotErr)
				foundAny := false
				for i, decl := range refeedDecls {
					if matchSingleFaultDecl(t, decl, rendered) {
						matched[i] = true
						foundAny = true
					}
				}
				assert.True(t, foundAny, "reverse check failed: refusal %q matched no declared failure", gotErr.Error())
			})
		}
		for i, decl := range refeedDecls {
			assert.True(t, matched[i], "forward check failed: declared failure %d (%q) was never produced", i, decl.Message)
		}
	})

	// 4. Both-direction verification for clear bgp rib out-excluding-owner
	// across all four groups and all four precedence rungs.
	t.Run("out_excluding_owner", func(t *testing.T) {
		newAuxFixture := func(t *testing.T, owners ...uint64) *RIBManager {
			t.Helper()
			r := newTestRIBManagerWithInstanceName(t)
			r.peerUp[701] = true
			r.peerMeta[701] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.69"), refreshOwner: 701, refreshSession: 41}
			for i, ow := range owners {
				handle, err := pool.RibOut.Intern([]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1})
				require.NoError(t, err)
				addr := netip.AddrFrom4([4]byte{192, 0, 2, byte(70 + i)})
				pfx := netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 51, byte(101 + i), 0}), 24)
				r.peerUp[ow] = true
				r.peerMeta[ow] = &peerMetadata{Address: addr, refreshOwner: ow, refreshSession: 42 + uint64(i)}
				r.ribOut.Set(ow, family.IPv4Unicast, ribOutKey{Prefix: pfx}, ribOutEntry{
					MsgID: 1700 + ow, DestinationSession: 42 + uint64(i), AttrHandle: handle, LocalOrigin: true,
					InputKind: ribOutInputSharesSent, InputRail: wireu.PrePolicyRailAnnounce, InputASN4: true,
				})
			}
			t.Cleanup(func() {
				r.peerMu.Lock()
				for _, ow := range owners {
					r.ribOut.ReleaseAndDeletePeer(ow)
				}
				r.peerMu.Unlock()
			})
			return r
		}

		setupOrdinaryExcluded := func(t *testing.T, bindRefresh bool, holdEnd chan struct{}) (*RIBManager, *selectedDispatch, netip.Addr) {
			t.Helper()
			ctx := selectedDispatchContext(t)
			r := newTestRIBManagerWithInstanceName(t)
			peer := netip.MustParseAddr("192.0.2.79")
			r.peerUp[701] = true
			r.peerMeta[701] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.69"), refreshOwner: 701, refreshSession: 41}
			r.peerUp[709] = true
			r.peerMeta[709] = &peerMetadata{Address: peer, refreshOwner: 709, refreshSession: 49, refreshOrdinary: true}
			d, err := newSelectedDispatch(ctx, func(_ context.Context, in rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
				return selectedDispatchAnswer(in, rpc.SelectedWritten), nil
			}, nil, nil)
			require.NoError(t, err)
			r.selectedDispatch = d
			t.Cleanup(func() {
				if holdEnd != nil {
					select {
					case <-holdEnd:
					default:
						close(holdEnd)
					}
				}
				require.NoError(t, d.stop(ctx))
			})
			if bindRefresh {
				require.NoError(t, d.setRefreshSender(func(work context.Context, in rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
					if holdEnd != nil && in.Action == rpc.SelectedRefreshEnd {
						select {
						case <-holdEnd:
						case <-work.Done():
							return nil, work.Err()
						}
					}
					return selectedRefreshReceipt(in), nil
				}))
			}
			return r, d, peer
		}

		type failureCase struct {
			name string
			run  func(t *testing.T) error
		}
		cases := []failureCase{
			// Group (1): invalid scope (all 6 faults).
			{name: "g1_arg_count", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g1_first_word_not_owner", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"peer", "701"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g1_owner_unparsable", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "notuint"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g1_owner_zero", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "0"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g1_third_word_not_family", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "wrong", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g1_unknown_family", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv99/unknown"})
				require.Equal(t, statusError, st)
				return err
			}},
			// Group (2): capture and selection refusals (keep HEAD wrapper + ze show rib bgp | status).
			{name: "g2_deadline_before_capture", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				req, err := parseOwnerExcludedResend([]string{"owner", "701"})
				require.NoError(t, err)
				expiredCtx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
				defer cancel()
				_, resendErr := req.resend(expiredCtx, r)
				require.Error(t, resendErr)
				wrapped := ownerExcludedResendRefusal(resendErr)
				rendered, parseErr := opererr.FromRendered(wrapped.Error())
				require.NoError(t, parseErr)
				assert.Equal(t, fixShowRIBStatus, rendered.Fix())
				return wrapped
			}},
			{name: "g2_zero_owner", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				r.peerUp[0] = true
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g2_missing_metadata", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				delete(r.peerMeta, 702)
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g2_missing_observed_address", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				r.peerMeta[702].Address = netip.Addr{}
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g2_mismatched_original_owner", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				r.peerMeta[702].refreshOwner = 999
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g2_missing_up_receipt", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				r.peerMeta[702].refreshSession = 0
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g2_missing_immutable_snapshot", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				pfx := netip.MustParsePrefix("198.51.101.0/24")
				entry := testRibOutGet(&r.ribOut, 702, family.IPv4Unicast, ribOutKey{Prefix: pfx})
				entry.release()
				entry.AttrHandle = attrpool.InvalidHandle
				r.ribOut.Set(702, family.IPv4Unicast, ribOutKey{Prefix: pfx}, entry)
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g2_ordinary_nil_dispatcher", run: func(t *testing.T) error {
				r := newTestRIBManagerWithInstanceName(t)
				r.peerUp[709] = true
				r.peerMeta[709] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.79"), refreshOwner: 709, refreshSession: 49, refreshOrdinary: true}
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g2_ordinary_destination_ended", run: func(t *testing.T) error {
				r, _, _ := setupOrdinaryExcluded(t, true, nil)
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			{name: "g2_ordinary_destination_another_owner", run: func(t *testing.T) error {
				r, d, peer := setupOrdinaryExcluded(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, 799, 49))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				st, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return err
			}},
			// Group (3): ordinary-destination failures (including rung i fatal + live).
			{name: "g3_rung_i_fatal_beside_live", run: func(t *testing.T) error {
				r, d, peer := setupOrdinaryExcluded(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, 709, 49))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				d.mu.Lock()
				d.failLocked(errors.New("selected worker fatal crash"))
				d.mu.Unlock()
				handle, err := pool.RibOut.Intern([]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1})
				require.NoError(t, err)
				t.Cleanup(func() { _ = pool.RibOut.Release(handle) })
				r.peerUp[702] = true
				r.peerMeta[702] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.70"), refreshOwner: 702, refreshSession: 42}
				r.ribOut.Set(702, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("198.51.101.0/24")}, ribOutEntry{
					MsgID: 2702, DestinationSession: 42, AttrHandle: handle, LocalOrigin: true,
					InputKind: ribOutInputSharesSent, InputRail: wireu.PrePolicyRailAnnounce, InputASN4: true,
				})
				r.updateHook = func(string, map[string]any) {}
				r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
					if in.PeerMarker == "" {
						return errors.New("aux send failed")
					}
					return nil
				}
				st, data, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				assert.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 2}, data)
				rendered, parseErr := opererr.FromRendered(cmdErr.Error())
				require.NoError(t, parseErr)
				assert.Contains(t, rendered.Problem(), "2 destinations")
				assert.Contains(t, rendered.Problem(), "ipv4/unicast")
				assert.Len(t, strings.Split(rendered.Why(), "\n"), 2)
				assert.Equal(t, wantRestartFix, rendered.Fix())
				return cmdErr
			}},
			{name: "g3_request_refresh_stopped", run: func(t *testing.T) error {
				r, d, peer := setupOrdinaryExcluded(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, 709, 49))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				d.mu.Lock()
				d.stopped = true
				d.mu.Unlock()
				st, data, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				assert.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 1}, data)
				rendered, parseErr := opererr.FromRendered(cmdErr.Error())
				require.NoError(t, parseErr)
				assert.Equal(t, "ze clear bgp rib out 192.0.2.79 family ipv4/unicast", rendered.Fix())
				return cmdErr
			}},
			{name: "g3_request_refresh_unnegotiated_family", run: func(t *testing.T) error {
				r, d, peer := setupOrdinaryExcluded(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, 709, 49))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				d.mu.Lock()
				delete(d.destinations[selectedDestinationID{peer: peer, session: 49}].refreshFamilies, family.IPv6Unicast)
				d.mu.Unlock()
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv6/unicast"})
				require.Equal(t, statusError, st)
				rendered, parseErr := opererr.FromRendered(cmdErr.Error())
				require.NoError(t, parseErr)
				assert.Equal(t, "ze clear bgp rib out 192.0.2.79 family ipv6/unicast", rendered.Fix())
				return cmdErr
			}},
			{name: "g3_request_refresh_marker_writer_unavailable", run: func(t *testing.T) error {
				r, d, peer := setupOrdinaryExcluded(t, false, nil)
				require.NoError(t, d.destinationOwnerUp(peer, 709, 49))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return cmdErr
			}},
			{name: "g3_request_refresh_active_owner_mismatch", run: func(t *testing.T) error {
				holdEnd := make(chan struct{})
				r, d, peer := setupOrdinaryExcluded(t, true, holdEnd)
				require.NoError(t, d.destinationOwnerUp(peer, 709, 49))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				d.mu.Lock()
				dest := d.destinations[selectedDestinationID{peer: peer, session: 49}]
				dest.refreshActive = &selectedRefreshRun{
					phase: selectedRefreshEnd,
					input: rpc.SelectRefreshInput{PeerOwner: 999},
				}
				d.mu.Unlock()
				shortCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
				defer cancel()
				req, err := parseOwnerExcludedResend([]string{"owner", "701", "family", "ipv4/unicast"})
				require.NoError(t, err)
				_, resendErr := req.resend(shortCtx, r)
				d.mu.Lock()
				dest.refreshActive = nil
				d.mu.Unlock()
				multi, ok := errors.AsType[*excludedResendError](resendErr)
				require.True(t, ok)
				return multi.refusal
			}},
			{name: "g3_request_refresh_queued_owner_mismatch", run: func(t *testing.T) error {
				r, d, peer := setupOrdinaryExcluded(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, 709, 49))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				d.mu.Lock()
				d.destinations[selectedDestinationID{peer: peer, session: 49}].refreshPending = map[family.Family]uint64{
					family.IPv4Unicast: 999,
				}
				d.mu.Unlock()
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return cmdErr
			}},
			{name: "g3_unsettled_at_deadline", run: func(t *testing.T) error {
				holdEnd := make(chan struct{})
				r, d, peer := setupOrdinaryExcluded(t, true, holdEnd)
				require.NoError(t, d.destinationOwnerUp(peer, 709, 49))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				shortCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
				defer cancel()
				req, err := parseOwnerExcludedResend([]string{"owner", "701", "family", "ipv4/unicast"})
				require.NoError(t, err)
				_, resendErr := req.resend(shortCtx, r)
				multi, ok := errors.AsType[*excludedResendError](resendErr)
				require.True(t, ok)
				return multi.refusal
			}},
			{name: "g3_ordinary_retired_session", run: func(t *testing.T) error {
				r, d, peer := setupOrdinaryExcluded(t, true, nil)
				require.NoError(t, d.destinationOwnerUp(peer, 709, 49))
				require.NoError(t, d.barrier(selectedDispatchContext(t), peer))
				d.mu.Lock()
				d.settleRetiredLocked(d.destinations[selectedDestinationID{peer: peer, session: 49}], &sessionRetiredRefusal{refusal: rpc.ErrTargetSessionRetired})
				d.mu.Unlock()
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				rendered, parseErr := opererr.FromRendered(cmdErr.Error())
				require.NoError(t, parseErr)
				assert.Equal(t, "ze show bgp peer | limit ip 192.0.2.79", rendered.Fix())
				return cmdErr
			}},
			// Group (4): auxiliary-destination failures + precedence rungs ii, iii, iv.
			{name: "g4_rung_iv_aux_session_ended", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702, 703)
				sawEoRR := false
				r.updateHook = func(string, map[string]any) {}
				r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
					if in.PeerMarker == peerMarkerEoRR {
						sawEoRR = true
					}
					r.peerMu.Lock()
					r.peerMeta[in.DestinationOwner].refreshSession = 999
					r.peerMu.Unlock()
					return nil
				}
				st, data, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				assert.False(t, sawEoRR)
				assert.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 2}, data)
				rendered, parseErr := opererr.FromRendered(cmdErr.Error())
				require.NoError(t, parseErr)
				assert.Equal(t, "ze show bgp peer | limit ip 192.0.2.70", rendered.Fix())
				return cmdErr
			}},
			{name: "g4_rung_ii_aux_request_error_alone", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				sawEoRR := false
				r.updateHook = func(string, map[string]any) {}
				r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
					if in.PeerMarker == peerMarkerEoRR {
						sawEoRR = true
					}
					if in.PeerMarker == "" {
						return errors.New("aux replay transport failed")
					}
					return nil
				}
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				assert.False(t, sawEoRR)
				rendered, parseErr := opererr.FromRendered(cmdErr.Error())
				require.NoError(t, parseErr)
				assert.Equal(t, "ze clear bgp rib out 192.0.2.70 family ipv4/unicast", rendered.Fix())
				return cmdErr
			}},
			{name: "g4_rung_ii_aux_live_beside_ended", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702, 703)
				r.updateHook = func(string, map[string]any) {}
				r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
					if in.DestinationOwner == 702 {
						r.peerMu.Lock()
						r.peerMeta[702].refreshSession = 999
						r.peerMu.Unlock()
						return nil
					}
					if in.DestinationOwner == 703 && in.PeerMarker == "" {
						return errors.New("peer 703 write refused")
					}
					return nil
				}
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				rendered, parseErr := opererr.FromRendered(cmdErr.Error())
				require.NoError(t, parseErr)
				assert.Len(t, strings.Split(rendered.Why(), "\n"), 2)
				assert.Equal(t, "ze clear bgp rib out 192.0.2.71 family ipv4/unicast", rendered.Fix())
				return cmdErr
			}},
			{name: "g4_aux_borr_error", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				r.updateHook = func(string, map[string]any) {}
				r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
					if in.PeerMarker == peerMarkerBoRR {
						return errors.New("borr refused")
					}
					return nil
				}
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return cmdErr
			}},
			{name: "g4_aux_eorr_error", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				r.updateHook = func(string, map[string]any) {}
				r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
					if in.PeerMarker == peerMarkerEoRR {
						return errors.New("eorr refused")
					}
					return nil
				}
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return cmdErr
			}},
			{name: "g4_aux_output_failure", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				setReplayTxSupport(r, false)
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker != "" {
						return &rpc.UpdateRouteOutput{}, nil
					}
					return &rpc.UpdateRouteOutput{Failure: "engine rejected replay"}, nil
				}
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return cmdErr
			}},
			{name: "g4_aux_no_bound_sender", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				r.plugin = nil
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				return cmdErr
			}},
			{name: "g4_aux_overtaken_budget_expired", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				setReplayTxSupport(r, false)
				sawEoRR := false
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker == peerMarkerEoRR {
						sawEoRR = true
					}
					if in.PeerMarker != "" {
						return &rpc.UpdateRouteOutput{}, nil
					}
					return &rpc.UpdateRouteOutput{
						Announced: 1,
						Warnings:  []string{"bound replay skipped overtaken receipt"},
					}, nil
				}
				var cmdErr error
				synctest.Test(t, func(t *testing.T) {
					st, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
					require.Equal(t, statusError, st)
					assert.False(t, sawEoRR)
					assert.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 1}, data)
					rendered, parseErr := opererr.FromRendered(err.Error())
					require.NoError(t, parseErr)
					assert.Equal(t, "ze clear bgp rib out 192.0.2.70 family ipv4/unicast", rendered.Fix())
					cmdErr = err
				})
				return cmdErr
			}},
			{name: "g4_rung_iii_two_live_with_family", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702, 703)
				r.updateHook = func(string, map[string]any) {}
				r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
					if in.PeerMarker == "" {
						return errors.New("write refused")
					}
					return nil
				}
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.Equal(t, statusError, st)
				rendered, parseErr := opererr.FromRendered(cmdErr.Error())
				require.NoError(t, parseErr)
				assert.Contains(t, rendered.Problem(), "2 destinations")
				assert.Contains(t, rendered.Problem(), "ipv4/unicast")
				assert.Equal(t, "ze clear bgp rib out-excluding-owner owner 701 family ipv4/unicast", rendered.Fix())
				return cmdErr
			}},
			{name: "g4_rung_iii_two_live_all_families", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702, 703)
				r.updateHook = func(string, map[string]any) {}
				r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
					if in.PeerMarker == "" {
						return errors.New("write refused")
					}
					return nil
				}
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
				require.Equal(t, statusError, st)
				rendered, parseErr := opererr.FromRendered(cmdErr.Error())
				require.NoError(t, parseErr)
				assert.Contains(t, rendered.Problem(), "2 destinations")
				assert.Contains(t, rendered.Problem(), "all families")
				assert.Equal(t, "ze clear bgp rib out-excluding-owner owner 701", rendered.Fix())
				return cmdErr
			}},
			{name: "g4_two_families_of_one_live", run: func(t *testing.T) error {
				r := newAuxFixture(t, 702)
				resendRow(t, r, 702, 0, 0, "2001:db8:1::/48", 1799)
				r.updateHook = func(string, map[string]any) {}
				r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
					if in.PeerMarker == "" {
						return errors.New("write refused")
					}
					return nil
				}
				st, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
				require.Equal(t, statusError, st)
				return cmdErr
			}},
		}

		matched := make([]bool, len(excludedDecls))
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				gotErr := tc.run(t)
				require.Error(t, gotErr)
				rendered, parseErr := opererr.FromRendered(gotErr.Error())
				require.NoError(t, parseErr, "handler error must be a rendered operator error: %v", gotErr)
				foundAny := false
				for i, decl := range excludedDecls {
					if matchOwnerExcludedDecl(t, decl, rendered) {
						matched[i] = true
						foundAny = true
					}
				}
				assert.True(t, foundAny, "reverse check failed: refusal %q matched no declared failure", gotErr.Error())
			})
		}
		for i, decl := range excludedDecls {
			assert.True(t, matched[i], "forward check failed: declared failure %d (%q) was never produced", i, decl.Message)
		}
	})
}
