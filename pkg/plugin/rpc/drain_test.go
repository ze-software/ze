// VALIDATES: spec-vrf-5-dynamic AC-5 / Changed-Wire Census (DrainInput
// omits networkInstances when nil or empty for byte-identical daemon stop
// payloads, and round-trips non-empty NetworkInstances cleanly).
// PREVENTS: breaking whole-daemon stop drain wire compatibility or dropping
// scoped network-instance targets during JSON encode/decode.

package rpc

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"
)

// TestDrainInputJSONOmitAndRoundTrip verifies that nil and empty
// NetworkInstances omit the JSON field so whole-daemon stop payloads remain
// byte-identical, while non-empty NetworkInstances round-trip cleanly.
func TestDrainInputJSONOmitAndRoundTrip(t *testing.T) {
	t.Parallel()

	deadline := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	base := DrainInput{
		Kind:         DrainKindRestart,
		RestartCause: DrainRestartInPlace,
		Deadline:     deadline,
	}
	baseJSON, err := json.Marshal(base)
	if err != nil {
		t.Fatalf("marshal base DrainInput: %v", err)
	}
	if bytes.Contains(baseJSON, []byte("networkInstances")) {
		t.Fatalf("nil NetworkInstances encoded networkInstances field: %s", baseJSON)
	}
	if base.IsInstanceScoped() {
		t.Fatal("nil NetworkInstances reported IsInstanceScoped=true")
	}

	emptySlice := DrainInput{
		Kind:             DrainKindRestart,
		RestartCause:     DrainRestartInPlace,
		Deadline:         deadline,
		NetworkInstances: []string{},
	}
	emptyJSON, err := json.Marshal(emptySlice)
	if err != nil {
		t.Fatalf("marshal empty DrainInput: %v", err)
	}
	if !bytes.Equal(baseJSON, emptyJSON) {
		t.Fatalf("empty NetworkInstances changed wire bytes: got %s, want %s", emptyJSON, baseJSON)
	}
	if emptySlice.IsInstanceScoped() {
		t.Fatal("empty NetworkInstances reported IsInstanceScoped=true")
	}

	scoped := DrainInput{
		Kind:             DrainKindStop,
		Deadline:         deadline,
		NetworkInstances: []string{"vrf-a", "vrf-b"},
	}
	if !scoped.IsInstanceScoped() {
		t.Fatal("non-empty NetworkInstances reported IsInstanceScoped=false")
	}
	scopedJSON, err := json.Marshal(scoped)
	if err != nil {
		t.Fatalf("marshal scoped DrainInput: %v", err)
	}
	if !bytes.Contains(scopedJSON, []byte(`"networkInstances":["vrf-a","vrf-b"]`)) {
		t.Fatalf("scoped JSON missing expected networkInstances array: %s", scopedJSON)
	}

	var decoded DrainInput
	if err := json.Unmarshal(scopedJSON, &decoded); err != nil {
		t.Fatalf("unmarshal scoped DrainInput: %v", err)
	}
	if decoded.Kind != DrainKindStop {
		t.Fatalf("decoded Kind=%v, want %v", decoded.Kind, DrainKindStop)
	}
	if !decoded.Deadline.Equal(deadline) {
		t.Fatalf("decoded Deadline=%v, want %v", decoded.Deadline, deadline)
	}
	if !slices.Equal(decoded.NetworkInstances, []string{"vrf-a", "vrf-b"}) {
		t.Fatalf("decoded NetworkInstances=%v, want [vrf-a vrf-b]", decoded.NetworkInstances)
	}
	if !decoded.IsInstanceScoped() {
		t.Fatal("decoded scoped DrainInput reported IsInstanceScoped=false")
	}
}
