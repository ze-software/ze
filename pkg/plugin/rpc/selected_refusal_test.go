// Design: docs/architecture/api/process-protocol.md -- complete selected receipts.
// Related: selected_test.go -- selectedResultFixture and the other outcomes

package rpc

import "testing"

// TestSelectedRefusalValidation reads which results of a refused route are
// accepted.
//
// VALIDATES: outcome 7 needs one of the three known causes, an announced route
// and the requested revision, and no other outcome may carry a cause.
// PREVENTS: a refusal with no cause, or with one this version does not know,
// being taken for a complete receipt, and a written route reported as refused.
func TestSelectedRefusalValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kind    SelectedRouteKind
		outcome SelectedRouteOutcome
		refusal SelectedRefusal
		current uint64
		valid   bool
	}{
		{name: "size", kind: SelectedRouteReceived, outcome: SelectedRefused, refusal: SelectedRefusalSize, current: 7, valid: true},
		{name: "next hop", kind: SelectedRouteReceived, outcome: SelectedRefused, refusal: SelectedRefusalNextHop, current: 7, valid: true},
		{name: "build", kind: SelectedRouteReceived, outcome: SelectedRefused, refusal: SelectedRefusalBuild, current: 7, valid: true},
		{name: "origin route", kind: SelectedRouteOrigin, outcome: SelectedRefused, refusal: SelectedRefusalNextHop, current: 7, valid: true},
		{name: "no cause", kind: SelectedRouteReceived, outcome: SelectedRefused, refusal: SelectedRefusalUnspecified, current: 7},
		{name: "unknown cause", kind: SelectedRouteReceived, outcome: SelectedRefused, refusal: SelectedRefusalBuild + 1, current: 7},
		{name: "absence", kind: SelectedRouteAbsent, outcome: SelectedRefused, refusal: SelectedRefusalSize, current: 7},
		{name: "another revision", kind: SelectedRouteReceived, outcome: SelectedRefused, refusal: SelectedRefusalSize, current: 8},
		{name: "cause beside written", kind: SelectedRouteReceived, outcome: SelectedWritten, refusal: SelectedRefusalSize, current: 7},
		{name: "cause beside suppressed", kind: SelectedRouteReceived, outcome: SelectedSuppressed, refusal: SelectedRefusalSize, current: 7},
		{name: "cause beside stale", kind: SelectedRouteReceived, outcome: SelectedStaleRevision, refusal: SelectedRefusalSize, current: 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input, output := selectedResultFixture()
			input.Routes[0].Kind = tc.kind
			output.Results[0].Outcome = tc.outcome
			output.Results[0].Refusal = tc.refusal
			output.Results[0].CurrentRevision = tc.current
			err := output.Validate(input)
			if tc.valid && err != nil {
				t.Fatalf("a complete refusal was rejected: %v", err)
			}
			if !tc.valid && err == nil {
				t.Fatal("an incomplete or contradictory refusal was accepted")
			}
		})
	}
}
