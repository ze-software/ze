// Design: docs/architecture/api/process-protocol.md -- tests for SelectedHeldBack, RIB event facts reset, and set-exit-disposition validation
// Related: selected.go -- SelectedHeldBack and SelectRoutesOutput.Validate
// Related: bridge.go -- StructuredEvent and PutStructuredEvent
// Related: exit_disposition.go -- SetExitDispositionInput.Validate

package rpc

import "testing"

// TestSelectedHeldBackReceipt verifies SelectedHeldBack string rendering and
// SelectRoutesOutput.Validate rules.
//
// VALIDATES: SelectedHeldBack (numeric 6, "held-back") is accepted for received
// and origin selections on both ordinary and refresh passes with matching
// current revision, and refused for absences or mismatched revisions.
// PREVENTS: Rejecting valid held-back outcomes on the wire or accepting
// held-back for a selected absence.
func TestSelectedHeldBackReceipt(t *testing.T) {
	if SelectedHeldBack != 6 {
		t.Fatalf("SelectedHeldBack = %d, want 6", SelectedHeldBack)
	}
	if got := SelectedHeldBack.String(); got != "held-back" {
		t.Fatalf("SelectedHeldBack.String() = %q, want %q", got, "held-back")
	}

	for _, tc := range []struct {
		name    string
		kind    SelectedRouteKind
		refresh bool
		current uint64
		valid   bool
	}{
		{"received", SelectedRouteReceived, false, 7, true},
		{"received refresh", SelectedRouteReceived, true, 7, true},
		{"origin", SelectedRouteOrigin, false, 7, true},
		{"origin refresh", SelectedRouteOrigin, true, 7, true},
		{"absence", SelectedRouteAbsent, false, 7, false},
		{"mismatched revision", SelectedRouteReceived, false, 8, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input, output := selectedResultFixture()
			input.Refresh = tc.refresh
			input.Routes[0].Kind = tc.kind
			output.Results[0].Outcome = SelectedHeldBack
			output.Results[0].CurrentRevision = tc.current
			if err := output.Validate(input); (err == nil) != tc.valid {
				t.Fatalf("held-back validation = %v, want valid %t", err, tc.valid)
			}
		})
	}
}

// TestPutStructuredEventZeroesRIBFlags verifies that returning a
// StructuredEvent to the pool clears RIBFromDisable and RIBToDisable.
//
// VALIDATES: PutStructuredEvent zeroes RIBFromDisable and RIBToDisable before
// pooling.
// PREVENTS: Stale RIB opt-out flags leaking across pooled peer events.
func TestPutStructuredEventZeroesRIBFlags(t *testing.T) {
	se := GetStructuredEvent()
	se.RIBFromDisable = true
	se.RIBToDisable = true
	PutStructuredEvent(se)
	if se.RIBFromDisable {
		t.Fatal("PutStructuredEvent did not zero RIBFromDisable")
	}
	if se.RIBToDisable {
		t.Fatal("PutStructuredEvent did not zero RIBToDisable")
	}
}

// TestSetExitDispositionInputValidate verifies that SetExitDispositionInput
// accepts only keep and withdraw.
//
// VALIDATES: SetExitDispositionInput.Validate accepts ExitDispositionKeep and
// ExitDispositionWithdraw and refuses empty or unknown strings.
// PREVENTS: Sending malformed runtime exit dispositions across the plugin RPC
// boundary.
func TestSetExitDispositionInputValidate(t *testing.T) {
	for _, valid := range []string{ExitDispositionKeep, ExitDispositionWithdraw} {
		if err := (SetExitDispositionInput{Disposition: valid}).Validate(); err != nil {
			t.Fatalf("Validate(%q) = %v, want nil", valid, err)
		}
	}
	for _, invalid := range []string{"", "KEEP", "drop", "default"} {
		if err := (SetExitDispositionInput{Disposition: invalid}).Validate(); err == nil {
			t.Fatalf("Validate(%q) = nil, want error", invalid)
		}
	}
}
