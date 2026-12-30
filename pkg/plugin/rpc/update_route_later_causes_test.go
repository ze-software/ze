// Design: docs/architecture/api/process-protocol.md -- update-route failure-cause 4 and 5
// Related: update_route_result.go -- UpdateRouteFailureUnsettled, UpdateRouteFailureSourceEnded

package rpc

import (
	"encoding/json"
	"errors"
	"testing"
)

// TestRouteLaterCausesNameThemselves gives an update-route result the two causes of a
// held route that this offer cannot settle, as they are and as decoded from JSON.
//
// VALIDATES: both transports answer errors.Is for the sentinel of the cause and for
// no other one, and keep the engine's text and the counts beside it. The cause is
// refused with no failure, and beside a replay-result.
// PREVENTS: bgp-rib reading an owed route, or one whose source ended, as sent or as
// a refusal that stops the refresh.
func TestRouteLaterCausesNameThemselves(t *testing.T) {
	const reason = "the engine's own words"
	sentinels := map[UpdateRouteFailureCause]error{
		UpdateRouteFailureTargetRetired:    ErrTargetSessionRetired,
		UpdateRouteFailureEndOfRIBNotSent:  ErrEndOfRIBNotSent,
		UpdateRouteFailureFilterUnanswered: ErrExportFilterUnanswered,
		UpdateRouteFailureUnsettled:        ErrRouteUnsettled,
		UpdateRouteFailureSourceEnded:      ErrRouteSourceEnded,
	}
	for name, tc := range map[string]struct {
		cause UpdateRouteFailureCause
		wire  uint8
	}{
		"unsettled":    {UpdateRouteFailureUnsettled, 4},
		"source ended": {UpdateRouteFailureSourceEnded, 5},
	} {
		t.Run(name, func(t *testing.T) {
			if uint8(tc.cause) != tc.wire {
				t.Fatalf("cause is %d on the wire, want %d", tc.cause, tc.wire)
			}
			typed := &UpdateRouteOutput{Announced: 2, Failure: reason, FailureCause: tc.cause}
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
				if got == nil {
					t.Fatalf("%s: Err answered nil", transport)
				}
				for cause, sentinel := range sentinels {
					if is := errors.Is(got, sentinel); is != (cause == tc.cause) {
						t.Errorf("%s: errors.Is(%v, %v) = %t", transport, got, sentinel, is)
					}
				}
				if got.Error() != reason {
					t.Errorf("%s: error text %q, want %q", transport, got, reason)
				}
				if output.Announced != 2 {
					t.Errorf("%s: announced %d, want 2", transport, output.Announced)
				}
			}
			refused := map[string]*UpdateRouteOutput{
				"no failure":             {FailureCause: tc.cause},
				"beside a replay-result": {Failure: reason, FailureCause: tc.cause, ReplayResult: replayResultPreparedFixture()},
			}
			for shape, output := range refused {
				if err := output.Validate(); err == nil {
					t.Errorf("%s: Validate accepted it", shape)
				}
				if errors.Is(output.Err(), sentinels[tc.cause]) {
					t.Errorf("%s: Err answered the sentinel of the cause", shape)
				}
			}
		})
	}
}
