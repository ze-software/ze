// Design: docs/architecture/api/process-protocol.md -- selected-output failure cause.
package rpc

import (
	"encoding/json"
	"errors"
	"testing"
)

// VALIDATES: a begin refused before the End-of-RIB is a valid output whose Err names
// that refusal, before and after the JSON framing a forked plugin reads.
// PREVENTS: a forked bgp-rib that cannot tell this refusal from any other, and then
// holds its readiness report for a refresh that waits for that report.
func TestSelectedRefreshEndOfRIBCause(t *testing.T) {
	input, output := selectedRefreshFixture()
	output.Outcome, output.FailureCause = SelectedRefreshOutcomeUnspecified, SelectedFailureEndOfRIBNotSent
	encoded, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	var framed *SelectRefreshOutput
	if err := json.Unmarshal(encoded, &framed); err != nil {
		t.Fatal(err)
	}
	for transport, answer := range map[string]*SelectRefreshOutput{"native": output, "framed": framed} {
		if err := answer.Validate(input); err != nil {
			t.Fatalf("%s: %v", transport, err)
		}
		if !errors.Is(answer.Err(), ErrEndOfRIBNotSent) {
			t.Fatalf("%s: answered %v", transport, answer.Err())
		}
		if errors.Is(answer.Err(), ErrTargetSessionRetired) {
			t.Fatalf("%s: a live session reads as ended", transport)
		}
	}
}

// VALIDATES: the cause is refused beside an outcome, on an End and on a route batch.
// PREVENTS: a refusal of a begin that settles something else.
func TestSelectedRefreshEndOfRIBCauseIsForABeginOnly(t *testing.T) {
	input, output := selectedRefreshFixture()
	output.FailureCause = SelectedFailureEndOfRIBNotSent
	if err := output.Validate(input); err == nil {
		t.Fatal("accepted beside an outcome")
	}
	input.Action, output.Action = SelectedRefreshEnd, SelectedRefreshEnd
	output.Outcome = SelectedRefreshOutcomeUnspecified
	if err := output.Validate(input); err == nil {
		t.Fatal("accepted on an End")
	}
	routesInput, routes := selectedResultFixture()
	routes.Results, routes.FailureCause = nil, SelectedFailureEndOfRIBNotSent
	if err := routes.Validate(routesInput); err == nil {
		t.Fatal("accepted on a route batch")
	}
}
