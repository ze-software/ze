// Design: docs/architecture/api/process-protocol.md -- origin admission results.
package rpc

import (
	"encoding/json"
	"errors"
	"testing"
)

// TestUpdateRouteRetiredCauseSurvivesTheFrame encodes an engine answer whose
// failure the engine classified as a retired target session, decodes it as a
// forked plugin would, and reads its error.
//
// VALIDATES: the cause crosses the framed transport under `failure-cause`, the
// decoded error answers errors.Is(err, ErrTargetSessionRetired) and keeps the
// engine's whole failure text, and the same failure with no cause does not.
// PREVENTS: a plugin recognizing a definite non-delivery by matching text.
func TestUpdateRouteRetiredCauseSurvivesTheFrame(t *testing.T) {
	const failure = "native withdrawal refused: outbound work belongs to a retired session"
	encoded, err := json.Marshal(&UpdateRouteOutput{Failure: failure, FailureCause: UpdateRouteFailureTargetRetired})
	if err != nil {
		t.Fatal(err)
	}
	var decoded *UpdateRouteOutput
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	got := decoded.Err()
	if !errors.Is(got, ErrTargetSessionRetired) {
		t.Fatalf("decoded %s: error %v does not answer ErrTargetSessionRetired", encoded, got)
	}
	if got.Error() != failure {
		t.Fatalf("error text %q, want the engine's failure %q", got.Error(), failure)
	}
	plain := (&UpdateRouteOutput{Failure: failure}).Err()
	if errors.Is(plain, ErrTargetSessionRetired) {
		t.Fatal("a failure with no cause was classified from its text")
	}
}

// TestUpdateRouteFailureCauseRefusals checks the two shapes the cause must not
// take.
//
// VALIDATES: a cause with no failure, and a cause value this SDK does not
// know, are refused by Validate, and Err never answers ErrTargetSessionRetired
// for them.
// PREVENTS: an unknown or empty classification turning an unknown outcome
// into a definite one.
func TestUpdateRouteFailureCauseRefusals(t *testing.T) {
	cases := map[string]*UpdateRouteOutput{
		"cause without failure": {FailureCause: UpdateRouteFailureTargetRetired},
		"unknown cause":         {Failure: "refused", FailureCause: UpdateRouteFailureEndOfRIBNotSent + 1},
	}
	for name, output := range cases {
		if err := output.Validate(); err == nil {
			t.Errorf("%s: Validate accepted it", name)
		}
		if errors.Is(output.Err(), ErrTargetSessionRetired) {
			t.Errorf("%s: Err answered ErrTargetSessionRetired", name)
		}
	}
}
