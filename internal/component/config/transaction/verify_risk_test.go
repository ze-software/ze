package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestVerifyOnlyDiscardsStagedCapabilities verifies that VerifyOnly runs both
// section verify and operation verify, forwards Origin and SessionRoute on both
// events, aggregates and deterministically sorts warnings, emits
// EventVerifyAbort with reason "verify-only", runs zero apply events, and does
// not raise reportCodeCommitAborted on the report bus.
//
// VALIDATES: AC-1, AC-2, AC-3, and design-judge note 2 (no reportCodeCommitAborted).
// PREVENTS: commit verify mutating state or polluting ze show errors.
func TestVerifyOnlyDiscardsStagedCapabilities(t *testing.T) {
	gw := newTestGateway()
	participants := []Participant{
		{Name: "static", Scope: instancekey.Default(), ConfigRoots: []string{"static"}},
		{Name: "bgp", Scope: instancekey.Default(), ConfigRoots: []string{"bgp"}},
	}

	origin := &rpc.VerifyOrigin{
		Surface:         "ssh",
		RemoteAddr:      "198.51.100.7",
		SupportsConfirm: true,
		SessionRoute: &rpc.SessionRoute{
			EgressInterface: "eth0",
			VRF:             "mgmt",
			RoutePrefix:     "198.51.100.0/24",
			RouteProtocol:   "bgp",
			NextHop:         "192.0.2.254",
		},
	}

	var gotSectionOrigins []*rpc.VerifyOrigin
	var gotOpOrigins []*rpc.VerifyOrigin

	gw.SubscribeConfigEvent(EventVerifyFor("static"), func(payload []byte) {
		var ev VerifyEvent
		require.NoError(t, json.Unmarshal(payload, &ev))
		gotSectionOrigins = append(gotSectionOrigins, ev.Origin)
		ack, _ := json.Marshal(VerifyAck{
			TransactionID: ev.TransactionID,
			Plugin:        "static",
			Status:        CodeOK,
			Warnings: []rpc.VerifyWarning{
				{Code: "static-info", Severity: rpc.VerifyWarningSeverityInfo, Subject: "0.0.0.0/0", Message: "static default present"},
			},
		})
		_, _ = gw.EmitConfigEvent(EventVerifyOK, ack)
	})
	gw.SubscribeConfigEvent(EventVerifyFor("bgp"), func(payload []byte) {
		var ev VerifyEvent
		require.NoError(t, json.Unmarshal(payload, &ev))
		gotSectionOrigins = append(gotSectionOrigins, ev.Origin)
		ack, _ := json.Marshal(VerifyAck{
			TransactionID: ev.TransactionID,
			Plugin:        "bgp",
			Status:        CodeOK,
			Warnings: []rpc.VerifyWarning{
				{Code: "bgp-risk", Severity: rpc.VerifyWarningSeverityRisk, Subject: "peer-1", Message: "peer carries mgmt route", Fix: "commit confirmed 120"},
			},
		})
		_, _ = gw.EmitConfigEvent(EventVerifyOK, ack)
	})
	gw.SubscribeConfigEvent(EventOperationVerifyFor("bgp"), func(payload []byte) {
		var ev ConfigOperationVerifyEvent
		require.NoError(t, json.Unmarshal(payload, &ev))
		gotOpOrigins = append(gotOpOrigins, ev.Origin)
		ack, _ := json.Marshal(ConfigOperationVerifyAck{
			TransactionID: ev.TransactionID,
			Plugin:        "bgp",
			OperationID:   ev.Operation.ID,
			Status:        CodeOK,
			Warnings: []rpc.VerifyWarning{
				{Code: "bgp-op-info", Severity: rpc.VerifyWarningSeverityInfo, Subject: "op-1", Message: "operation checked"},
			},
		})
		_, _ = gw.EmitConfigEvent(EventOperationVerifyOK, ack)
	})

	coord, err := NewTxCoordinator(gw, participants, nil)
	require.NoError(t, err)
	coord.SetVerifyOrigin(origin)
	coord.SetOperationPlanner(func(context.Context, OperationPlanRequest) ([]ConfigOperation, error) {
		return []ConfigOperation{
			{
				ID:     "op-1",
				Root:   "bgp",
				Owner:  "bgp",
				Type:   "modify-peer",
				Verb:   VerbModify,
				Target: ResourceRef{Kind: ResourcePeer, Peer: "192.0.2.254"},
			},
		}, nil
	})

	diffs := map[string][]DiffSection{
		"static": {{Root: "static", Changed: `{}`}},
		"bgp":    {{Root: "bgp", Changed: `{}`}},
	}

	res := coord.VerifyOnly(context.Background(), diffs)
	assert.Equal(t, StateAborted, res.State)
	assert.NoError(t, res.Err)

	// Origin reached both section verify and operation verify.
	require.Len(t, gotSectionOrigins, 2)
	for _, got := range gotSectionOrigins {
		assert.Equal(t, origin, got)
	}
	require.Len(t, gotOpOrigins, 1)
	assert.Equal(t, origin, gotOpOrigins[0])

	// Warnings are sorted deterministically by (plugin, code, subject).
	require.Len(t, res.Warnings, 3)
	assert.Equal(t, "bgp-op-info", res.Warnings[0].Code)
	assert.Equal(t, "bgp-risk", res.Warnings[1].Code)
	assert.Equal(t, "static-info", res.Warnings[2].Code)

	// Verify abort emitted with reason "verify-only"; zero apply events emitted.
	aborts := gw.findEmitted(EventVerifyAbort)
	require.Len(t, aborts, 1)
	var abortEv AbortEvent
	require.NoError(t, json.Unmarshal(aborts[0].Payload, &abortEv))
	assert.Equal(t, "verify-only", abortEv.Reason)
	assert.Empty(t, gw.findEmitted(EventApplyFor("bgp")))
	assert.Empty(t, gw.findEmitted(EventApplyFor("static")))
	assert.Empty(t, gw.findEmitted(EventOperationApplyFor("bgp")))

	// Clean verify-only MUST NOT raise reportCodeCommitAborted on ze show errors.
	assert.Nil(t, findReportError(reportCodeCommitAborted, coord.TransactionID()))
}

// TestExecuteGatesRiskWarnings verifies the Phase 1 -> Phase 2 risk warning
// gate across remote plain, confirmed, forced, local-verified, nil-origin,
// info-only, and unknown-severity cases.
//
// VALIDATES: AC-4, AC-5, AC-6, and boundary handling for VerifyWarning.Severity.
// PREVENTS: Risky plain remote commits applying without confirmation or force,
// or info/unknown warnings blocking ordinary commits.
func TestExecuteGatesRiskWarnings(t *testing.T) {
	riskWarnings := []rpc.VerifyWarning{
		{
			Code:     "bgp-session-path",
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  "peer-1",
			Message:  "peer carries management route",
			Fix:      "run commit confirmed 120",
		},
	}
	infoWarnings := []rpc.VerifyWarning{
		{Code: "info-only", Severity: rpc.VerifyWarningSeverityInfo, Subject: "x", Message: "informational"},
	}
	unknownWarnings := []rpc.VerifyWarning{
		{Code: "unknown-sev", Severity: "critical-typo", Subject: "y", Message: "treated as info"},
	}

	tests := []struct {
		name         string
		origin       *rpc.VerifyOrigin
		warnings     []rpc.VerifyWarning
		wantState    string
		wantApply    bool
		wantErr      bool
		wantSeverity string
	}{
		{
			name:         "remote plain blocks on risk",
			origin:       &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: "198.51.100.7", SupportsConfirm: true},
			warnings:     riskWarnings,
			wantState:    StateAborted,
			wantApply:    false,
			wantErr:      true,
			wantSeverity: rpc.VerifyWarningSeverityRisk,
		},
		{
			name:         "nil origin fails closed on risk",
			origin:       nil,
			warnings:     riskWarnings,
			wantState:    StateAborted,
			wantApply:    false,
			wantErr:      true,
			wantSeverity: rpc.VerifyWarningSeverityRisk,
		},
		{
			name:         "remote confirmed proceeds",
			origin:       &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: "198.51.100.7", Confirmed: true, SupportsConfirm: true},
			warnings:     riskWarnings,
			wantState:    StateCommitted,
			wantApply:    true,
			wantErr:      false,
			wantSeverity: rpc.VerifyWarningSeverityRisk,
		},
		{
			name:         "remote confirmed without rollback window aborts",
			origin:       &rpc.VerifyOrigin{Surface: "rest", RemoteAddr: "198.51.100.7", Confirmed: true, SupportsConfirm: false},
			warnings:     riskWarnings,
			wantState:    StateAborted,
			wantApply:    false,
			wantErr:      true,
			wantSeverity: rpc.VerifyWarningSeverityRisk,
		},
		{
			name:         "remote force proceeds",
			origin:       &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: "198.51.100.7", Force: true},
			warnings:     riskWarnings,
			wantState:    StateCommitted,
			wantApply:    true,
			wantErr:      false,
			wantSeverity: rpc.VerifyWarningSeverityRisk,
		},
		{
			name:         "local verified proceeds",
			origin:       &rpc.VerifyOrigin{Surface: "local-console", LocalVerified: true},
			warnings:     riskWarnings,
			wantState:    StateCommitted,
			wantApply:    true,
			wantErr:      false,
			wantSeverity: rpc.VerifyWarningSeverityRisk,
		},
		{
			name:         "info warning alone does not block",
			origin:       &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: "198.51.100.7"},
			warnings:     infoWarnings,
			wantState:    StateCommitted,
			wantApply:    true,
			wantErr:      false,
			wantSeverity: rpc.VerifyWarningSeverityInfo,
		},
		{
			name:         "unknown severity normalized to info and does not block",
			origin:       &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: "198.51.100.7"},
			warnings:     unknownWarnings,
			wantState:    StateCommitted,
			wantApply:    true,
			wantErr:      false,
			wantSeverity: rpc.VerifyWarningSeverityInfo,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gw := newTestGateway()
			gw.SubscribeConfigEvent(EventVerifyFor("bgp"), func(payload []byte) {
				var ev VerifyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				ack, _ := json.Marshal(VerifyAck{
					TransactionID: ev.TransactionID,
					Plugin:        "bgp",
					Status:        CodeOK,
					Warnings:      tc.warnings,
				})
				_, _ = gw.EmitConfigEvent(EventVerifyOK, ack)
			})
			gw.SubscribeConfigEvent(EventApplyFor("bgp"), func(payload []byte) {
				var ev ApplyEvent
				require.NoError(t, json.Unmarshal(payload, &ev))
				ack, _ := json.Marshal(ApplyAck{
					TransactionID: ev.TransactionID,
					Plugin:        "bgp",
					Status:        CodeOK,
				})
				_, _ = gw.EmitConfigEvent(EventApplyOK, ack)
			})

			coord, err := NewTxCoordinator(gw, []Participant{{Name: "bgp", Scope: instancekey.Default(), ConfigRoots: []string{"bgp"}}}, nil)
			require.NoError(t, err)
			if tc.origin != nil {
				coord.SetVerifyOrigin(tc.origin)
			}

			res := coord.Execute(context.Background(), map[string][]DiffSection{
				"bgp": {{Root: "bgp", Changed: `{}`}},
			})
			assert.Equal(t, tc.wantState, res.State)
			assert.Equal(t, tc.wantApply, len(gw.findEmitted(EventApplyFor("bgp"))) == 1)
			require.Len(t, res.Warnings, 1)
			assert.Equal(t, tc.wantSeverity, res.Warnings[0].Severity)

			if tc.wantErr {
				require.Error(t, res.Err)
				var opErr *opererr.Error
				require.True(t, errors.As(res.Err, &opErr), "risk gate must return *opererr.Error")
				assert.Contains(t, res.Err.Error(), "bgp-session-path")
				assert.Contains(t, res.Err.Error(), "peer-1")
				assert.Contains(t, res.Err.Error(), "commit confirmed <seconds>")
				assert.Contains(t, res.Err.Error(), "commit now force")
				assert.Len(t, gw.findEmitted(EventVerifyAbort), 1)
				assert.Nil(t, findReportError(reportCodeCommitAborted, coord.TransactionID()))
			} else {
				assert.NoError(t, res.Err)
				assert.Empty(t, gw.findEmitted(EventVerifyAbort))
			}
		})
	}
}
