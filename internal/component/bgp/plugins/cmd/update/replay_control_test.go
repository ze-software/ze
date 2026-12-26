// Design: docs/architecture/api/process-protocol.md -- session-bound replay transaction control decoding.
package update

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type stubReplayBatchReactor struct {
	mockReactorBatch
	gotBatch  bgptypes.NLRIBatch
	gotSender plugin.Sender
	out       *rpc.UpdateRouteOutput
	err       error
}

func (s *stubReplayBatchReactor) AnnounceNLRIBatchResult(_ context.Context, _ *selector.Selector, batch bgptypes.NLRIBatch, sender plugin.Sender) (*rpc.UpdateRouteOutput, error) {
	s.gotBatch = batch
	s.gotSender = sender
	return s.out, s.err
}

func (s *stubReplayBatchReactor) WithdrawNLRIBatchResult(_ context.Context, _ *selector.Selector, _ bgptypes.NLRIBatch, _ plugin.Sender) (*rpc.UpdateRouteOutput, error) {
	return &rpc.UpdateRouteOutput{}, nil
}

func oneAnnounceGroup() []bgptypes.NLRIGroup {
	return []bgptypes.NLRIGroup{{
		Family:   family.IPv4Unicast,
		Announce: []nlri.NLRI{nil},
	}}
}

// TestReplayControlValidShapes verifies all six replay-action controls decode
// losslessly (including uint64 values above 2^53) and preserve every typed field.
func TestReplayControlValidShapes(t *testing.T) {
	t.Parallel()
	const bigUint64 = uint64(9007199254740993)
	const bigText = "9007199254740993"
	digest := strings.Repeat("a1", 32)
	candidate := []byte{0x00, 0x00, 0x00, 0x00}
	keyNLRI := []byte{0x18, 0xc0, 0x00, 0x02}

	t.Run("offer with held receipt", func(t *testing.T) {
		t.Parallel()
		meta := map[string]any{
			bgptypes.ReplayActionMeta:        "offer",
			bgptypes.ReplayTxMeta:            bigText,
			bgptypes.ReplayConfiguredKeyMeta: true,
		}
		ctrl, err := replayControlFromMeta(meta, 42, oneAnnounceGroup())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ctrl.Action != bgptypes.ReplayActionOffer || ctrl.TxID != bigUint64 || !ctrl.ConfiguredKey {
			t.Fatalf("got %+v", ctrl)
		}
	})

	t.Run("offer with denial receipt and cut", func(t *testing.T) {
		t.Parallel()
		meta := map[string]any{
			bgptypes.ReplayActionMeta:        "offer",
			bgptypes.ReplayTxMeta:            "11",
			bgptypes.ReplayCutMeta:           bigText,
			bgptypes.ReplayDenialReceiptMeta: "v1:abc:def",
			bgptypes.ReplayStaleLevelMeta:    2,
		}
		ctrl, err := replayControlFromMeta(meta, 0, oneAnnounceGroup())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ctrl.Action != bgptypes.ReplayActionOffer || ctrl.Cut != bigUint64 || !ctrl.HasCut || ctrl.DenialReceipt != "v1:abc:def" || ctrl.StaleLevel != 2 {
			t.Fatalf("got %+v", ctrl)
		}
	})

	t.Run("commit", func(t *testing.T) {
		t.Parallel()
		meta := map[string]any{
			bgptypes.ReplayActionMeta:    "commit",
			bgptypes.ReplayTxMeta:        bigText,
			bgptypes.ReplayCutMeta:       "77",
			bgptypes.ReplayDigestMeta:    digest,
			bgptypes.ReplayCandidateMeta: hex.EncodeToString(candidate),
		}
		ctrl, err := replayControlFromMeta(meta, 0, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ctrl.Action != bgptypes.ReplayActionCommit || ctrl.TxID != bigUint64 || ctrl.Cut != 77 || ctrl.Digest != digest || !bytes.Equal(ctrl.Candidate, candidate) {
			t.Fatalf("got %+v", ctrl)
		}
	})

	t.Run("renew", func(t *testing.T) {
		t.Parallel()
		meta := map[string]any{
			bgptypes.ReplayActionMeta:        "renew",
			bgptypes.ReplayTxMeta:            "5",
			bgptypes.ReplayCutMeta:           "9",
			bgptypes.ReplayFamilyMeta:        family.IPv4Unicast.String(),
			bgptypes.ReplayKeyNLRIMeta:       hex.EncodeToString(keyNLRI),
			bgptypes.ReplayExcludedOwnerMeta: "rib-a",
			bgptypes.ReplayStaleLevelMeta:    "3",
		}
		ctrl, err := replayControlFromMeta(meta, 0, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if ctrl.Action != bgptypes.ReplayActionRenew || !ctrl.HasFamily || ctrl.Family != family.IPv4Unicast || !bytes.Equal(ctrl.KeyNLRI, keyNLRI) || ctrl.ExcludedOwner != "rib-a" || ctrl.StaleLevel != 3 {
			t.Fatalf("got %+v", ctrl)
		}
	})

	for _, action := range []struct {
		token string
		want  bgptypes.ReplayAction
	}{
		{token: "status", want: bgptypes.ReplayActionStatus},
		{token: "cancel", want: bgptypes.ReplayActionCancel},
		{token: "ack", want: bgptypes.ReplayActionAck},
	} {
		t.Run(action.token, func(t *testing.T) {
			t.Parallel()
			meta := map[string]any{
				bgptypes.ReplayActionMeta: action.token,
				bgptypes.ReplayTxMeta:     "3",
			}
			ctrl, err := replayControlFromMeta(meta, 0, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ctrl.Action != action.want || ctrl.TxID != 3 {
				t.Fatalf("got %+v", ctrl)
			}
		})
	}
}

// TestReplayControlRejectsMalformed verifies strict validation before side effects.
func TestReplayControlRejectsMalformed(t *testing.T) {
	t.Parallel()
	validDigest := strings.Repeat("0f", 32)
	oversized := strings.Repeat("aa", replayCandidateMaxBytes+1)
	cases := []struct {
		name   string
		meta   map[string]any
		sent   uint64
		groups []bgptypes.NLRIGroup
	}{
		{
			name: "stray replay key without replay-action",
			meta: map[string]any{bgptypes.ReplayTxMeta: "1"},
		},
		{
			name: "unknown action",
			meta: map[string]any{bgptypes.ReplayActionMeta: "prepare", bgptypes.ReplayTxMeta: "1"},
		},
		{
			name: "zero tx",
			meta: map[string]any{bgptypes.ReplayActionMeta: "status", bgptypes.ReplayTxMeta: "0"},
		},
		{
			name: "non-string numeric tx",
			meta: map[string]any{bgptypes.ReplayActionMeta: "status", bgptypes.ReplayTxMeta: float64(5)},
		},
		{
			name: "ambiguous authority on offer",
			meta: map[string]any{
				bgptypes.ReplayActionMeta:        "offer",
				bgptypes.ReplayTxMeta:            "1",
				bgptypes.ReplayCutMeta:           "2",
				bgptypes.ReplayDenialReceiptMeta: "v1:x:y",
			},
			sent:   7,
			groups: oneAnnounceGroup(),
		},
		{
			name: "offer missing authority",
			meta: map[string]any{
				bgptypes.ReplayActionMeta: "offer",
				bgptypes.ReplayTxMeta:     "1",
			},
			groups: oneAnnounceGroup(),
		},
		{
			name: "offer with denial receipt missing cut",
			meta: map[string]any{
				bgptypes.ReplayActionMeta:        "offer",
				bgptypes.ReplayTxMeta:            "1",
				bgptypes.ReplayDenialReceiptMeta: "v1:x:y",
			},
			groups: oneAnnounceGroup(),
		},
		{
			name: "offer without route group",
			meta: map[string]any{
				bgptypes.ReplayActionMeta: "offer",
				bgptypes.ReplayTxMeta:     "1",
			},
			sent: 7,
		},
		{
			name: "commit uppercase hex candidate",
			meta: map[string]any{
				bgptypes.ReplayActionMeta:    "commit",
				bgptypes.ReplayTxMeta:        "1",
				bgptypes.ReplayCutMeta:       "2",
				bgptypes.ReplayDigestMeta:    validDigest,
				bgptypes.ReplayCandidateMeta: "AABB",
			},
		},
		{
			name: "commit oversized candidate",
			meta: map[string]any{
				bgptypes.ReplayActionMeta:    "commit",
				bgptypes.ReplayTxMeta:        "1",
				bgptypes.ReplayCutMeta:       "2",
				bgptypes.ReplayDigestMeta:    validDigest,
				bgptypes.ReplayCandidateMeta: oversized,
			},
		},
		{
			name: "commit carrying route group",
			meta: map[string]any{
				bgptypes.ReplayActionMeta:    "commit",
				bgptypes.ReplayTxMeta:        "1",
				bgptypes.ReplayCutMeta:       "2",
				bgptypes.ReplayDigestMeta:    validDigest,
				bgptypes.ReplayCandidateMeta: "00000000",
			},
			groups: oneAnnounceGroup(),
		},
		{
			name: "renew missing key nlri",
			meta: map[string]any{
				bgptypes.ReplayActionMeta: "renew",
				bgptypes.ReplayTxMeta:     "1",
				bgptypes.ReplayFamilyMeta: family.IPv4Unicast.String(),
			},
		},
		{
			name: "status carrying sent-owner-message",
			meta: map[string]any{
				bgptypes.ReplayActionMeta: "status",
				bgptypes.ReplayTxMeta:     "1",
			},
			sent: 9,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := replayControlFromMeta(tc.meta, tc.sent, tc.groups); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

// TestDispatchNLRIGroupsPureReplayControl verifies pure replay controls route
// through BatchResultReactor with zero completed route counts and preserve
// ReplayResult (or strip it on ErrTargetSessionRetired per AC-14).
func TestDispatchNLRIGroupsPureReplayControl(t *testing.T) {
	t.Parallel()

	t.Run("status returns ReplayResult with zero counts", func(t *testing.T) {
		t.Parallel()
		want := &rpc.ReplayResult{
			TxID:       42,
			Phase:      rpc.ReplayPhasePrepared,
			Cut:        7,
			Digest:     strings.Repeat("ab", 32),
			StatusOnly: true,
		}
		stub := &stubReplayBatchReactor{out: &rpc.UpdateRouteOutput{ReplayResult: want}}
		sender, err := plugin.OperatorSender().WithDestination(1, 9)
		if err != nil {
			t.Fatal(err)
		}
		ctx := &plugindispatch.CommandContext{
			Server: mustNewServer(&pluginserver.ServerConfig{}, stub),
			Peer:   "192.0.2.7",
			Sender: sender,
			Meta: map[string]any{
				bgptypes.ReplayActionMeta: "status",
				bgptypes.ReplayTxMeta:     "42",
			},
		}
		resp, err := DispatchNLRIGroups(ctx, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		res, ok := resp.Data.(*plugin.RouteResult)
		if !ok {
			t.Fatalf("expected *plugin.RouteResult, got %T", resp.Data)
		}
		if res.Announced != 0 || res.Withdrawn != 0 {
			t.Fatalf("expected zero counts, got announced=%d withdrawn=%d", res.Announced, res.Withdrawn)
		}
		if res.ReplayResult == nil || res.ReplayResult.TxID != 42 || !res.ReplayResult.StatusOnly {
			t.Fatalf("unexpected ReplayResult: %+v", res.ReplayResult)
		}
		_, destSession := stub.gotSender.Destination()
		if stub.gotBatch.ReplayControl.Action != bgptypes.ReplayActionStatus || destSession != 9 {
			t.Fatalf("unexpected dispatched batch: %+v destSession=%d", stub.gotBatch, destSession)
		}
	})

	t.Run("retired session refusal drops ReplayResult", func(t *testing.T) {
		t.Parallel()
		stub := &stubReplayBatchReactor{
			out: &rpc.UpdateRouteOutput{
				ReplayResult: &rpc.ReplayResult{TxID: 42, Phase: rpc.ReplayPhaseCancelled},
			},
			err: rpc.ErrTargetSessionRetired,
		}
		sender, err := plugin.OperatorSender().WithDestination(1, 9)
		if err != nil {
			t.Fatal(err)
		}
		ctx := &plugindispatch.CommandContext{
			Server: mustNewServer(&pluginserver.ServerConfig{}, stub),
			Peer:   "192.0.2.7",
			Sender: sender,
			Meta: map[string]any{
				bgptypes.ReplayActionMeta: "cancel",
				bgptypes.ReplayTxMeta:     "42",
			},
		}
		resp, err := DispatchNLRIGroups(ctx, nil)
		if !errors.Is(err, rpc.ErrTargetSessionRetired) {
			t.Fatalf("expected ErrTargetSessionRetired, got %v", err)
		}
		res, ok := resp.Data.(*plugin.RouteResult)
		if !ok {
			t.Fatalf("expected *plugin.RouteResult, got %T", resp.Data)
		}
		if res.ReplayResult != nil {
			t.Fatalf("AC-14 violation: retired session refusal carried ReplayResult %+v", res.ReplayResult)
		}
	})
}
