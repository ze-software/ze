// Design: docs/architecture/api/process-protocol.md -- complete selected receipts.
package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
)

type selectedContextKey struct{}

// VALIDATES: a retained receipt can settle only the requested revision of an
// ordinary origin or received route. Refresh must replay every eligible route
// on the wire, and an absence retires output rather than keeping it.
func TestSelectedUnchangedReceipt(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kind    SelectedRouteKind
		refresh bool
		current uint64
		valid   bool
	}{
		{"ordinary origin", SelectedRouteOrigin, false, 7, true},
		{"refresh", SelectedRouteOrigin, true, 7, false},
		{"received", SelectedRouteReceived, false, 7, true},
		{"received refresh", SelectedRouteReceived, true, 7, false},
		{"absence", SelectedRouteAbsent, false, 7, false},
		{"another revision", SelectedRouteOrigin, false, 8, false},
		{"another received revision", SelectedRouteReceived, false, 8, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input, output := selectedResultFixture()
			input.Refresh = tc.refresh
			input.Routes[0].Kind = tc.kind
			output.Results[0].Outcome = 5 // Public numeric value.
			output.Results[0].CurrentRevision = tc.current
			if err := output.Validate(input); (err == nil) != tc.valid {
				t.Fatalf("unchanged receipt validation = %v, want valid %t", err, tc.valid)
			}
		})
	}
	input, output := selectedResultFixture()
	input.Routes[0].Kind, input.Routes[0].Revision = SelectedRouteOrigin, 0
	output.Results[0].Outcome = SelectedUnchanged
	output.Results[0].Revision, output.Results[0].CurrentRevision = 0, 0
	if err := output.Validate(input); err == nil {
		t.Fatal("unchanged receipt accepted an unrecorded revision")
	}
}

func selectedResultFixture() (SelectRoutesInput, *SelectRoutesOutput) {
	input := SelectRoutesInput{Destination: "192.0.2.1", DestinationSession: 3,
		Routes: []SelectedRoute{{Kind: SelectedRouteReceived, Family: "ipv4/unicast",
			KeyNLRI: []byte{24, 10, 0, 0}, Revision: 7}}}
	output := &SelectRoutesOutput{Results: []SelectedRouteResult{{Family: "ipv4/unicast",
		KeyNLRI: []byte{24, 10, 0, 0}, Revision: 7, CurrentRevision: 7, Outcome: SelectedWritten}}}
	return input, output
}

// Complete wire receipts remain useful, while omission, reordering and unknown
// outcomes cannot be mistaken for downstream completion.
func TestSelectedFinalResultCompleteness(t *testing.T) {
	input, output := selectedResultFixture()
	if err := output.Validate(input); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		mutate func(*SelectRoutesOutput)
	}{
		{"missing", func(out *SelectRoutesOutput) { out.Results = nil }},
		{"key", func(out *SelectRoutesOutput) { out.Results[0].KeyNLRI = []byte{0} }},
		{"revision", func(out *SelectRoutesOutput) { out.Results[0].Revision = 8 }},
		{"frontier", func(out *SelectRoutesOutput) { out.Results[0].CurrentRevision = 8 }},
		{"absence for an announcement", func(out *SelectRoutesOutput) { out.Results[0].Outcome = SelectedAbsent }},
		{"unspecified", func(out *SelectRoutesOutput) { out.Results[0].Outcome = SelectedOutcomeUnspecified }},
		{"unknown", func(out *SelectRoutesOutput) { out.Results[0].Outcome = 99 }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, output := selectedResultFixture()
			test.mutate(output)
			if err := output.Validate(input); err == nil {
				t.Fatal("incomplete final result was accepted")
			}
		})
	}
	var missing *SelectRoutesOutput
	if err := missing.Validate(input); err == nil {
		t.Fatal("nil final result was accepted")
	}
}

// VALIDATES: the writer must confirm retirement of an explicit absence.
func TestSelectedAbsenceRequiresRetirement(t *testing.T) {
	input, output := selectedResultFixture()
	input.Routes[0].Kind = SelectedRouteAbsent
	for _, outcome := range []SelectedRouteOutcome{SelectedWritten, SelectedSuppressed, SelectedUnchanged} {
		output.Results[0].Outcome = outcome
		if err := output.Validate(input); err == nil {
			t.Fatalf("absence accepted outcome %v", outcome)
		}
	}
	output.Results[0].Outcome = SelectedAbsent
	if err := output.Validate(input); err != nil {
		t.Fatal(err)
	}
}

// Typed dispatch retains context cancellation and validates the same final
// result as the socket adapter, rather than accepting queue admission.
func TestSelectedTypedBridgeCancellationAndFinalReceipt(t *testing.T) {
	input, output := selectedResultFixture()
	bridge := NewDirectBridge()
	called := false
	bridge.SetSelectRoutes(func(ctx context.Context, got SelectRoutesInput) (*SelectRoutesOutput, error) {
		called = true
		if ctx.Value(selectedContextKey{}) != "retained" {
			t.Fatal("typed selected call discarded its context")
		}
		if got.Routes[0].Revision != 7 {
			t.Fatal("typed selected call changed its input")
		}
		return output, nil
	})
	bridge.SetReady()
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := bridge.SelectRoutes(canceled, input); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled selected call: %v", err)
	}
	if called {
		t.Fatal("canceled selected call reached its handler")
	}
	ctx := context.WithValue(t.Context(), selectedContextKey{}, "retained")
	if _, err := bridge.SelectRoutes(ctx, input); err != nil {
		t.Fatal(err)
	}
	output.Results = nil
	if _, err := bridge.SelectRoutes(ctx, input); err == nil {
		t.Fatal("typed selected call accepted a missing final receipt")
	}
}

// Byte accounting includes the actual selected JSON and the widest RPC ID.
func TestSelectedFrameSizeMatchesWireEnvelope(t *testing.T) {
	input, _ := selectedResultFixture()
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	got, err := SelectRoutesFrameSize(input)
	if err != nil {
		t.Fatal(err)
	}
	if want := len(AppendRequest(nil, math.MaxUint64, MethodSelectRoutes, encoded)); got != want {
		t.Fatalf("selected frame size %d, wire size %d", got, want)
	}
}
