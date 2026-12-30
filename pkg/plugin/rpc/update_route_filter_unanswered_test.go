// Design: docs/architecture/api/process-protocol.md -- update-route failure-cause
// Related: update_route_result.go -- UpdateRouteFailureFilterUnanswered

package rpc

import (
	"encoding/json"
	"errors"
	"testing"
)

// TestFilterUnansweredCauseNamesItself gives an update-route result the cause of an
// export filter that gave no answer, as it is and as decoded from JSON.
//
// VALIDATES: both transports answer errors.Is(err, ErrExportFilterUnanswered) and
// keep the engine's text, which names the filter. The cause is refused with no
// failure, and beside a replay-result.
// PREVENTS: bgp-rib reading an unanswered filter as an ended session, as a refusal
// that stops the refresh, or as a prepared transaction.
func TestFilterUnansweredCauseNamesItself(t *testing.T) {
	const reason = `export filter "edge:out" did not answer`
	typed := &UpdateRouteOutput{Failure: reason, FailureCause: UpdateRouteFailureFilterUnanswered}
	encoded, err := json.Marshal(typed)
	if err != nil {
		t.Fatal(err)
	}
	framed := new(UpdateRouteOutput)
	if err := json.Unmarshal(encoded, framed); err != nil {
		t.Fatal(err)
	}
	for transport, output := range map[string]*UpdateRouteOutput{"direct": typed, "framed": framed} {
		got := output.Err()
		if !errors.Is(got, ErrExportFilterUnanswered) {
			t.Fatalf("%s: error %v does not answer ErrExportFilterUnanswered", transport, got)
		}
		if got.Error() != reason {
			t.Errorf("%s: error text %q, want %q", transport, got, reason)
		}
		for _, other := range []error{ErrTargetSessionRetired, ErrEndOfRIBNotSent} {
			if errors.Is(got, other) {
				t.Errorf("%s: the error also answers %v", transport, other)
			}
		}
	}
	refused := map[string]*UpdateRouteOutput{
		"no failure": {FailureCause: UpdateRouteFailureFilterUnanswered},
		"beside a replay-result": {Failure: reason, FailureCause: UpdateRouteFailureFilterUnanswered,
			ReplayResult: replayResultPreparedFixture()},
	}
	for name, output := range refused {
		if err := output.Validate(); err == nil {
			t.Errorf("%s: Validate accepted it", name)
		}
		if errors.Is(output.Err(), ErrExportFilterUnanswered) {
			t.Errorf("%s: Err answered ErrExportFilterUnanswered", name)
		}
	}
}
