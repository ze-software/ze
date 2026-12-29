// Design: docs/architecture/api/process-protocol.md -- origin admission results.
package rpc

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func admissionResultFixture() *UpdateRouteOutput {
	return &UpdateRouteOutput{Admissions: []RouteAdmission{{Family: "ipv4/unicast",
		KeyNLRI: []byte{24, 10, 0, 0}, Destination: "192.0.2.7", PeerOwner: 17,
		Generation: 3, Outcome: RouteAdmissionRetained, Disposition: RouteAdmissionSuppressedSelection}}}
}

// An explicit retained loser is success with no announcement; absence is never
// accepted by accident, and malformed receipt facts are refused.
func TestUpdateRouteAdmissionResultValidity(t *testing.T) {
	out := admissionResultFixture()
	if err := out.Err(); err != nil {
		t.Fatal(err)
	}
	if !out.Retained() {
		t.Fatal("retained loser lost its admission")
	}
	if out.Announced != 0 {
		t.Fatal("retained loser counted an announcement")
	}
	for _, change := range []struct {
		name   string
		change func(*RouteAdmission)
	}{
		{"outcome", func(a *RouteAdmission) { a.Outcome = RouteAdmissionUnspecified }},
		{"unknown-outcome", func(a *RouteAdmission) { a.Outcome = RouteAdmissionOutcome(255) }},
		{"generation", func(a *RouteAdmission) { a.Generation = 0 }},
		{"scope", func(a *RouteAdmission) { a.PeerOwner = 0 }},
		{"destination", func(a *RouteAdmission) { a.Destination = "not-a-peer" }},
		{"key", func(a *RouteAdmission) { a.KeyNLRI = nil }},
		{"family", func(a *RouteAdmission) { a.Family = "" }},
		{"disposition", func(a *RouteAdmission) { a.Disposition = RouteAdmissionDispositionUnspecified }},
		{"unknown-disposition", func(a *RouteAdmission) { a.Disposition = RouteAdmissionDisposition(255) }},
	} {
		t.Run(change.name, func(t *testing.T) {
			bad := admissionResultFixture()
			change.change(&bad.Admissions[0])
			if err := bad.Err(); err == nil {
				t.Fatal("malformed admission was accepted")
			}
			if bad.Retained() {
				t.Fatal("malformed admission implies retention")
			}
		})
	}
	var missing *UpdateRouteOutput
	if err := missing.Err(); err == nil {
		t.Fatal("nil result was accepted")
	}
	if missing.Retained() {
		t.Fatal("nil result implies retention")
	}
	zero := &UpdateRouteOutput{}
	if err := zero.Err(); err != nil {
		t.Fatal("explicit control result refused", err)
	}
	if zero.Retained() {
		t.Fatal("zero counts imply retention")
	}
}

// Failure does not erase earlier command counts or warning reasons.
func TestUpdateRouteAdmissionFailurePreservesPartialResult(t *testing.T) {
	for _, outcome := range []RouteAdmissionOutcome{RouteAdmissionRefused, RouteAdmissionFailed} {
		out := admissionResultFixture()
		out.Announced, out.Withdrawn = 2, 1
		out.Warnings = []string{"withdrawal withheld at 192.0.2.8"}
		out.Admissions[0].Outcome, out.Admissions[0].Generation = outcome, 0
		out.Admissions[0].Disposition = RouteAdmissionDispositionUnspecified
		out.Admissions[0].Reason = "origin admission denied"
		if err := out.Err(); err == nil || err.Error() != "origin admission denied" {
			t.Fatalf("failure lost: %v", err)
		}
		if out.Retained() {
			t.Fatal("refusal implies retention")
		}
		if out.Announced != 2 || out.Withdrawn != 1 || len(out.Warnings) != 1 {
			t.Fatalf("partial result lost: %+v", out)
		}
		out.Admissions[0].Reason = ""
		if err := out.Err(); err == nil {
			t.Fatal("failure without its reason accepted")
		}
	}
}

// Native replies honor the same maximum framed result size as socket replies.
func TestUpdateRouteResultFrameLimit(t *testing.T) {
	output := &UpdateRouteOutput{Warnings: []string{strings.Repeat("x", MaxMessageSize)}}
	if err := output.Validate(); err == nil {
		t.Fatal("oversized result accepted by native adapter")
	}
	output.Warnings = []string{"warning reason"}
	if err := output.Validate(); err != nil {
		t.Fatal(err)
	}
}

func replayResultPreparedFixture() *ReplayResult {
	return &ReplayResult{
		Phase:              ReplayPhasePrepared,
		TxID:               42,
		Destination:        "192.0.2.7",
		DestinationSession: 99,
		Cut:                7,
		Digest:             "deadbeef",
		Candidate:          []byte{0, 0, 0, 0},
		Restored:           true,
	}
}

func replayResultCommittedRestoreFixture() *ReplayResult {
	return &ReplayResult{
		Phase:              ReplayPhaseCommitted,
		TxID:               42,
		Destination:        "192.0.2.7",
		DestinationSession: 99,
		Cut:                8,
		Digest:             "deadbeef",
		FinalMessageID:     9007199254740993,
		Restored:           true,
	}
}

func replayResultCommittedDenialFixture() *ReplayResult {
	return &ReplayResult{
		Phase:              ReplayPhaseCommitted,
		TxID:               43,
		Destination:        "192.0.2.7",
		DestinationSession: 99,
		Cut:                9,
		Digest:             "cafebabe",
		FinalMessageID:     101,
		DenialReceipt:      "v1:w-token-proof",
		Denied:             true,
	}
}

func replayResultCancelledFixture() *ReplayResult {
	return &ReplayResult{
		Phase:              ReplayPhaseCancelled,
		TxID:               44,
		Destination:        "192.0.2.7",
		DestinationSession: 99,
		Cut:                9,
		Digest:             "01234567",
	}
}

// TestUpdateRouteRetiredCauseRefusesReplayResult verifies every AC-14 rule on
// both the typed UpdateRouteOutput and the framed JSON decode path.
//
// VALIDATES: AC-14 -- cause 1 beside replay-result, a cause with no failure,
// and an unknown cause value are all refused by Validate and Err without ever
// answering ErrTargetSessionRetired; cause 1 beside a failure alone stays valid
// and answers ErrTargetSessionRetired; cause 0 preserves ordinary validation
// and validates replay-result phases.
// PREVENTS: a caller reading a replay phase or a definite non-delivery from a
// contradictory or unknown update-route result.
func TestUpdateRouteRetiredCauseRefusesReplayResult(t *testing.T) {
	const retiredText = "native write refused: outbound work belongs to a retired session"

	checkRefused := func(t *testing.T, typed *UpdateRouteOutput, rawJSON string) {
		t.Helper()
		if err := typed.Validate(); err == nil {
			t.Fatal("typed Validate accepted refused output")
		}
		typedErr := typed.Err()
		if typedErr == nil {
			t.Fatal("typed Err returned nil for refused output")
		}
		if errors.Is(typedErr, ErrTargetSessionRetired) {
			t.Fatalf("typed Err answered ErrTargetSessionRetired for refused output: %v", typedErr)
		}

		var decoded *UpdateRouteOutput
		unmarshalErr := json.Unmarshal([]byte(rawJSON), &decoded)
		if unmarshalErr != nil {
			if errors.Is(unmarshalErr, ErrTargetSessionRetired) {
				t.Fatalf("JSON decode answered ErrTargetSessionRetired: %v", unmarshalErr)
			}
			return
		}
		if err := decoded.Validate(); err == nil {
			t.Fatalf("framed Validate accepted refused JSON %s", rawJSON)
		}
		framedErr := decoded.Err()
		if framedErr == nil {
			t.Fatalf("framed Err returned nil for refused JSON %s", rawJSON)
		}
		if errors.Is(framedErr, ErrTargetSessionRetired) {
			t.Fatalf("framed Err answered ErrTargetSessionRetired for refused JSON %s: %v", rawJSON, framedErr)
		}
	}

	mustMarshal := func(t *testing.T, out *UpdateRouteOutput) string {
		t.Helper()
		data, err := json.Marshal(out)
		if err != nil {
			t.Fatalf("marshal fixture: %v", err)
		}
		return string(data)
	}

	// 1. Cause 1 + failure + non-nil replay-result (prepared, committed, canceled, and empty).
	t.Run("cause1_with_failure_and_prepared_replay_result", func(t *testing.T) {
		out := &UpdateRouteOutput{
			Failure:      retiredText,
			FailureCause: UpdateRouteFailureTargetRetired,
			ReplayResult: replayResultPreparedFixture(),
		}
		checkRefused(t, out, mustMarshal(t, out))
	})
	t.Run("cause1_with_failure_and_committed_replay_result", func(t *testing.T) {
		out := &UpdateRouteOutput{
			Failure:      retiredText,
			FailureCause: UpdateRouteFailureTargetRetired,
			ReplayResult: replayResultCommittedRestoreFixture(),
		}
		checkRefused(t, out, mustMarshal(t, out))
	})
	t.Run("cause1_with_failure_and_canceled_replay_result", func(t *testing.T) {
		out := &UpdateRouteOutput{
			Failure:      retiredText,
			FailureCause: UpdateRouteFailureTargetRetired,
			ReplayResult: replayResultCancelledFixture(),
		}
		checkRefused(t, out, mustMarshal(t, out))
	})
	t.Run("cause1_with_failure_and_empty_replay_result_object", func(t *testing.T) {
		out := &UpdateRouteOutput{
			Failure:      retiredText,
			FailureCause: UpdateRouteFailureTargetRetired,
			ReplayResult: &ReplayResult{},
		}
		checkRefused(t, out, `{"failure":"retired","failure-cause":1,"replay-result":{}}`)
	})

	// 2. Cause 1 + empty failure (without and with replay-result).
	t.Run("cause1_without_failure_no_replay_result", func(t *testing.T) {
		out := &UpdateRouteOutput{FailureCause: UpdateRouteFailureTargetRetired}
		checkRefused(t, out, mustMarshal(t, out))
	})
	t.Run("cause1_without_failure_with_replay_result", func(t *testing.T) {
		out := &UpdateRouteOutput{
			FailureCause: UpdateRouteFailureTargetRetired,
			ReplayResult: replayResultCommittedDenialFixture(),
		}
		checkRefused(t, out, mustMarshal(t, out))
	})

	// 3. Cause 2 without a failure, and beside a replay-result with and without one.
	t.Run("cause2_without_failure", func(t *testing.T) {
		out := &UpdateRouteOutput{FailureCause: UpdateRouteFailureEndOfRIBNotSent}
		checkRefused(t, out, mustMarshal(t, out))
	})
	t.Run("cause2_with_failure_and_replay_result", func(t *testing.T) {
		out := &UpdateRouteOutput{
			Failure:      "refused",
			FailureCause: UpdateRouteFailureEndOfRIBNotSent,
			ReplayResult: replayResultCommittedRestoreFixture(),
		}
		checkRefused(t, out, mustMarshal(t, out))
	})
	t.Run("cause2_without_failure_with_replay_result", func(t *testing.T) {
		out := &UpdateRouteOutput{
			FailureCause: UpdateRouteFailureEndOfRIBNotSent,
			ReplayResult: replayResultPreparedFixture(),
		}
		checkRefused(t, out, mustMarshal(t, out))
	})

	// Unknown cause (3, the first one without a name, and 99) with/without failure
	// and with/without replay-result.
	for _, unknownCause := range []UpdateRouteFailureCause{UpdateRouteFailureEndOfRIBNotSent + 1, 99} {
		t.Run("unknown_cause_with_failure_only", func(t *testing.T) {
			out := &UpdateRouteOutput{Failure: "refused", FailureCause: unknownCause}
			checkRefused(t, out, mustMarshal(t, out))
		})
		t.Run("unknown_cause_without_failure", func(t *testing.T) {
			out := &UpdateRouteOutput{FailureCause: unknownCause}
			checkRefused(t, out, mustMarshal(t, out))
		})
		t.Run("unknown_cause_with_failure_and_replay_result", func(t *testing.T) {
			out := &UpdateRouteOutput{
				Failure:      "refused",
				FailureCause: unknownCause,
				ReplayResult: replayResultCommittedRestoreFixture(),
			}
			checkRefused(t, out, mustMarshal(t, out))
		})
		t.Run("unknown_cause_without_failure_with_replay_result", func(t *testing.T) {
			out := &UpdateRouteOutput{
				FailureCause: unknownCause,
				ReplayResult: replayResultPreparedFixture(),
			}
			checkRefused(t, out, mustMarshal(t, out))
		})
	}

	// 4. Cause 1 + failure + nil replay-result stays valid and answers ErrTargetSessionRetired.
	t.Run("cause1_with_failure_and_nil_replay_result", func(t *testing.T) {
		out := &UpdateRouteOutput{
			Failure:      retiredText,
			FailureCause: UpdateRouteFailureTargetRetired,
		}
		if err := out.Validate(); err != nil {
			t.Fatalf("typed Validate refused valid cause 1: %v", err)
		}
		if err := out.Err(); !errors.Is(err, ErrTargetSessionRetired) {
			t.Fatalf("typed Err = %v, want ErrTargetSessionRetired", err)
		}
		raw := mustMarshal(t, out)
		var decoded *UpdateRouteOutput
		if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
			t.Fatalf("framed decode failed: %v", err)
		}
		if err := decoded.Validate(); err != nil {
			t.Fatalf("framed Validate refused valid cause 1: %v", err)
		}
		if err := decoded.Err(); !errors.Is(err, ErrTargetSessionRetired) {
			t.Fatalf("framed Err = %v, want ErrTargetSessionRetired", err)
		}
	})

	// 5. Cause 0 + valid replay-result (prepared, committed restore, committed denial, continued denial, canceled)
	// and cause 0 + invalid replay-result.
	t.Run("cause0_valid_replay_results", func(t *testing.T) {
		continuedDenial := replayResultCommittedDenialFixture()
		continuedDenial.FinalMessageID = 0
		preparedStatus := replayResultPreparedFixture()
		preparedStatus.Candidate = nil
		preparedStatus.StatusOnly = true
		validFixtures := map[string]*ReplayResult{
			"prepared":         replayResultPreparedFixture(),
			"preparedStatus":   preparedStatus,
			"committedRestore": replayResultCommittedRestoreFixture(),
			"committedDenial":  replayResultCommittedDenialFixture(),
			"continuedDenial":  continuedDenial,
			"canceled":         replayResultCancelledFixture(),
		}
		for name, replay := range validFixtures {
			t.Run(name, func(t *testing.T) {
				out := &UpdateRouteOutput{ReplayResult: replay}
				if err := out.Validate(); err != nil {
					t.Fatalf("typed Validate failed: %v", err)
				}
				if err := out.Err(); err != nil {
					t.Fatalf("typed Err failed: %v", err)
				}
				raw := mustMarshal(t, out)
				var decoded *UpdateRouteOutput
				if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
					t.Fatalf("framed decode failed: %v", err)
				}
				if err := decoded.Validate(); err != nil {
					t.Fatalf("framed Validate failed: %v", err)
				}
				if err := decoded.Err(); err != nil {
					t.Fatalf("framed Err failed: %v", err)
				}
				if decoded.ReplayResult == nil || decoded.ReplayResult.Phase != replay.Phase {
					t.Fatalf("decoded phase = %+v, want %v", decoded.ReplayResult, replay.Phase)
				}
				if decoded.ReplayResult.FinalMessageID != replay.FinalMessageID {
					t.Fatalf("decoded final-message-id = %d, want %d", decoded.ReplayResult.FinalMessageID, replay.FinalMessageID)
				}
			})
		}
	})

	t.Run("cause0_with_unclassified_failure_stays_unknown", func(t *testing.T) {
		out := &UpdateRouteOutput{
			Failure:      retiredText,
			ReplayResult: replayResultCancelledFixture(),
		}
		if err := out.Validate(); err != nil {
			t.Fatalf("cause 0 with failure and valid replay-result refused: %v", err)
		}
		err := out.Err()
		if err == nil || errors.Is(err, ErrTargetSessionRetired) {
			t.Fatalf("cause 0 Err = %v, want non-nil non-retired error", err)
		}
	})

	t.Run("cause0_invalid_replay_results", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			edit func(*ReplayResult)
			base func() *ReplayResult
		}{
			{"unspecified phase", func(r *ReplayResult) { r.Phase = ReplayPhaseUnspecified }, replayResultPreparedFixture},
			{"unknown phase", func(r *ReplayResult) { r.Phase = ReplayPhase(99) }, replayResultPreparedFixture},
			{"missing tx-id", func(r *ReplayResult) { r.TxID = 0 }, replayResultPreparedFixture},
			{"bad destination", func(r *ReplayResult) { r.Destination = "not-an-ip" }, replayResultPreparedFixture},
			{"missing destination-session", func(r *ReplayResult) { r.DestinationSession = 0 }, replayResultPreparedFixture},
			{"missing digest", func(r *ReplayResult) { r.Digest = "" }, replayResultPreparedFixture},
			{"non-hex digest", func(r *ReplayResult) { r.Digest = "zzzz" }, replayResultPreparedFixture},
			{"odd-length digest", func(r *ReplayResult) { r.Digest = "abc" }, replayResultPreparedFixture},
			{"denied and restored", func(r *ReplayResult) { r.Denied = true; r.Restored = true }, replayResultCommittedDenialFixture},
			{"prepared missing candidate", func(r *ReplayResult) { r.Candidate = nil }, replayResultPreparedFixture},
			{"prepared status-only with candidate", func(r *ReplayResult) { r.StatusOnly = true }, replayResultPreparedFixture},
			{"prepared with final-message-id", func(r *ReplayResult) { r.FinalMessageID = 1 }, replayResultPreparedFixture},
			{"prepared with denial-receipt", func(r *ReplayResult) { r.DenialReceipt = "w" }, replayResultPreparedFixture},
			{"committed with candidate", func(r *ReplayResult) { r.Candidate = []byte{1} }, replayResultCommittedRestoreFixture},
			{"committed restore missing final-message-id", func(r *ReplayResult) { r.FinalMessageID = 0 }, replayResultCommittedRestoreFixture},
			{"committed restore with denial-receipt", func(r *ReplayResult) { r.DenialReceipt = "w" }, replayResultCommittedRestoreFixture},
			{"committed denial missing denial-receipt", func(r *ReplayResult) { r.DenialReceipt = "" }, replayResultCommittedDenialFixture},
			{"canceled with candidate", func(r *ReplayResult) { r.Candidate = []byte{1} }, replayResultCancelledFixture},
			{"canceled with final-message-id", func(r *ReplayResult) { r.FinalMessageID = 5 }, replayResultCancelledFixture},
			{"canceled with denial-receipt", func(r *ReplayResult) { r.DenialReceipt = "w" }, replayResultCancelledFixture},
			{"canceled with denied", func(r *ReplayResult) { r.Denied = true }, replayResultCancelledFixture},
			{"canceled with restored", func(r *ReplayResult) { r.Restored = true }, replayResultCancelledFixture},
			{"oversized candidate", func(r *ReplayResult) { r.Candidate = make([]byte, MaxMessageSize) }, replayResultPreparedFixture},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := tc.base()
				tc.edit(r)
				out := &UpdateRouteOutput{ReplayResult: r}
				if err := out.Validate(); err == nil {
					t.Fatal("Validate accepted invalid replay-result")
				}
				if err := out.Err(); err == nil {
					t.Fatal("Err accepted invalid replay-result")
				}
			})
		}
	})
}
