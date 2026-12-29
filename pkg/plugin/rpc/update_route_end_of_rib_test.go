// Design: docs/architecture/api/process-protocol.md -- origin admission results.
package rpc

import (
	"encoding/json"
	"errors"
	"testing"
)

// TestRefreshRefusalNameCrossesRPC encodes the engine's answer to a BoRR it
// refused before the End-of-RIB, and reads its error on both transports: as the
// value a compiled-in plugin receives, and decoded from the frame a forked one
// receives.
//
// VALIDATES: both transports answer errors.Is(err, ErrEndOfRIBNotSent) and keep
// the engine's whole text, neither names a retired session, and the same text
// without the cause is an unnamed failure. The name needs a failure, and is
// refused beside a replay-result.
// PREVENTS: bgp-rib reading the refusal as an ended session, or as a marker the
// peer is not owed, and sending the routes without a BoRR.
// Break: drop the UpdateRouteFailureEndOfRIBNotSent arm of UpdateRouteOutput.Err.
func TestRefreshRefusalNameCrossesRPC(t *testing.T) {
	const failure = "borr failed: the End-of-RIB of this family is not sent yet"
	answer := &UpdateRouteOutput{Failure: failure, FailureCause: UpdateRouteFailureEndOfRIBNotSent}
	encoded, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	var decoded *UpdateRouteOutput
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	for transport, output := range map[string]*UpdateRouteOutput{"internal": answer, "forked": decoded} {
		got := output.Err()
		if !errors.Is(got, ErrEndOfRIBNotSent) {
			t.Fatalf("%s: error %v does not answer ErrEndOfRIBNotSent", transport, got)
		}
		if errors.Is(got, ErrTargetSessionRetired) {
			t.Errorf("%s: the refusal names a retired session", transport)
		}
		if got.Error() != failure {
			t.Errorf("%s: error text %q, want the engine's failure %q", transport, got.Error(), failure)
		}
	}
	if errors.Is((&UpdateRouteOutput{Failure: failure}).Err(), ErrEndOfRIBNotSent) {
		t.Error("a failure with no cause was classified from its text")
	}
	if err := (&UpdateRouteOutput{FailureCause: UpdateRouteFailureEndOfRIBNotSent}).Validate(); err == nil {
		t.Error("Validate accepted the cause without a failure")
	}
	beside := &UpdateRouteOutput{Failure: failure, FailureCause: UpdateRouteFailureEndOfRIBNotSent, ReplayResult: &ReplayResult{}}
	if errors.Is(beside.Err(), ErrEndOfRIBNotSent) {
		t.Error("Err named the refusal beside a replay-result")
	}
}
