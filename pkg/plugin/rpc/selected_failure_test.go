// Design: docs/architecture/api/process-protocol.md -- selected-output failure cause.
package rpc

import (
	"encoding/json"
	"errors"
	"testing"
)

// VALIDATES: an ended-session cause without receipts is a valid output whose
// Err names the ended session, before and after the JSON framing a forked
// plugin reads.
// PREVENTS: the cause being dropped as an incomplete result, and an output
// without receipts being read as success.
func TestSelectedFailureCauseCrossesBothOutputs(t *testing.T) {
	routesInput, _ := selectedResultFixture()
	routes := &SelectRoutesOutput{Results: []SelectedRouteResult{}, FailureCause: SelectedFailureSessionEnded}
	refreshInput, refresh := selectedRefreshFixture()
	refresh.Outcome, refresh.FailureCause = SelectedRefreshOutcomeUnspecified, SelectedFailureSessionEnded
	for _, framed := range []bool{false, true} {
		if framed {
			encoded, err := json.Marshal(routes)
			if err != nil {
				t.Fatal(err)
			}
			routes = nil
			if err := json.Unmarshal(encoded, &routes); err != nil {
				t.Fatal(err)
			}
			encoded, err = json.Marshal(refresh)
			if err != nil {
				t.Fatal(err)
			}
			refresh = nil
			if err := json.Unmarshal(encoded, &refresh); err != nil {
				t.Fatal(err)
			}
		}
		if err := routes.Validate(routesInput); err != nil {
			t.Fatalf("framed=%t: select-routes refused the cause: %v", framed, err)
		}
		if err := refresh.Validate(refreshInput); err != nil {
			t.Fatalf("framed=%t: select-refresh refused the cause: %v", framed, err)
		}
		for operation, err := range map[string]error{"select-routes": routes.Err(), "select-refresh": refresh.Err()} {
			if !errors.Is(err, ErrSelectedSessionEnded) {
				t.Fatalf("framed=%t: %s answered %v", framed, operation, err)
			}
			if !errors.Is(err, ErrTargetSessionRetired) {
				t.Fatalf("framed=%t: %s is not a retired-session failure: %v", framed, operation, err)
			}
		}
	}
}

// VALIDATES: a cause beside a receipt, and a cause this SDK does not know, fail
// validation; an output with receipts and no cause has no failure.
// PREVENTS: one output claiming both a delivery and an ended session.
func TestSelectedFailureCauseRefusesContradictions(t *testing.T) {
	routesInput, routes := selectedResultFixture()
	refreshInput, refresh := selectedRefreshFixture()
	if err := routes.Err(); err != nil {
		t.Fatal(err)
	}
	if err := refresh.Err(); err != nil {
		t.Fatal(err)
	}
	for _, cause := range []SelectedFailureCause{SelectedFailureSessionEnded, 99} {
		routes.FailureCause, refresh.FailureCause = cause, cause
		if err := routes.Validate(routesInput); err == nil {
			t.Fatalf("select-routes accepted cause %d beside its receipts", cause)
		}
		if err := refresh.Validate(refreshInput); err == nil {
			t.Fatalf("select-refresh accepted cause %d beside its outcome", cause)
		}
	}
	routes.Results, refresh.Outcome = nil, SelectedRefreshOutcomeUnspecified
	if err := routes.Validate(routesInput); err == nil {
		t.Fatal("select-routes accepted an unknown cause")
	}
	if err := refresh.Validate(refreshInput); err == nil {
		t.Fatal("select-refresh accepted an unknown cause")
	}
}
