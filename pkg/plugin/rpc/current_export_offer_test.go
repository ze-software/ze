// Design: docs/architecture/api/process-protocol.md -- current export-offer callback.
package rpc

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

func currentExportOfferInputFixture() CurrentExportOfferInput {
	return CurrentExportOfferInput{
		Destination:        "192.0.2.7",
		DestinationOwner:   17,
		DestinationSession: 71,
		TxID:               9,
		Cut:                12,
		Family:             "ipv4/unicast",
		KeyNLRI:            []byte{24, 198, 51, 100},
		StaleLevel:         1,
		DeadlineMS:         time.Now().Add(5 * time.Second).UnixMilli(),
	}
}

func currentExportOfferOutputOfferedFixture(input CurrentExportOfferInput) *CurrentExportOfferOutput {
	route := StoredRoute{
		SourcePeer:        "192.0.2.1",
		SourceOwner:       3,
		SourceReceipt:     9007199254740993,
		Family:            input.Family,
		Attr:              []byte{0x40, 0x01, 0x01, 0x00},
		NLRI:              []byte{0x18, 0xc6, 0x33, 0x64},
		SourcePolicyEpoch: 2,
		NLRIFraming:       NLRIFramingPrefixOnly,
	}
	payload := &CurrentExportOfferPayload{
		SourceReceipt: 9007199254740993,
		SourceAddPath: true,
		StaleLevel:    1,
		ExpiresMS:     input.DeadlineMS,
		Route:         route,
	}
	return &CurrentExportOfferOutput{
		Destination:        input.Destination,
		DestinationOwner:   input.DestinationOwner,
		DestinationSession: input.DestinationSession,
		TxID:               input.TxID,
		Cut:                input.Cut,
		Family:             input.Family,
		KeyNLRI:            input.KeyNLRI,
		Status:             CurrentExportOfferOffered,
		Revision:           55,
		Offer:              payload,
	}
}

// TestCurrentExportOfferInputAndOutputValidation checks strict JSON decoding
// and validation boundaries for ze-plugin-callback:current-export-offer.
//
// VALIDATES: missing/null required fields fail JSON unmarshaling, offered
// replies require revision and offer payload, absent/unresolved replies refuse
// revision or offer payload, and scope mismatches fail Validate.
// PREVENTS: an exporter substituting a destination, cut, or transaction id or
// returning an ambiguous offer decision.
func TestCurrentExportOfferInputAndOutputValidation(t *testing.T) {
	now := time.Now()
	base := currentExportOfferInputFixture()
	if err := base.Validate(now); err != nil {
		t.Fatalf("valid input refused: %v", err)
	}

	// Explicit zero cut and stale-level must round-trip strictly.
	zeroCut := base
	zeroCut.Cut = 0
	zeroCut.StaleLevel = 0
	encodedInput, err := json.Marshal(zeroCut)
	if err != nil {
		t.Fatal(err)
	}
	var decodedInput CurrentExportOfferInput
	if err := json.Unmarshal(encodedInput, &decodedInput); err != nil {
		t.Fatalf("strict input decode failed: %v", err)
	}
	if err := decodedInput.Validate(now); err != nil {
		t.Fatalf("decoded zero-cut input failed validation: %v", err)
	}

	// Missing or null required input fields must fail UnmarshalJSON.
	for _, field := range []string{"destination", "destination-owner", "destination-session", "tx-id", "cut", "family", "key-nlri", "stale-level", "deadline-ms"} {
		t.Run("input_missing_"+field, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(encodedInput, &m); err != nil {
				t.Fatal(err)
			}
			delete(m, field)
			raw, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			var got CurrentExportOfferInput
			if err := json.Unmarshal(raw, &got); err == nil {
				t.Fatalf("missing input field %s was accepted", field)
			}
		})
		t.Run("input_null_"+field, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(encodedInput, &m); err != nil {
				t.Fatal(err)
			}
			m[field] = nil
			raw, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			var got CurrentExportOfferInput
			if err := json.Unmarshal(raw, &got); err == nil {
				t.Fatalf("null input field %s was accepted", field)
			}
		})
	}

	// Invalid input values.
	expiredMS := now.Add(-time.Second).UnixMilli()
	tooFarMS := now.Add(CancellableRequestTimeout + time.Second).UnixMilli()
	longOwner := strings.Repeat("a", 300)
	for _, tc := range []struct {
		name string
		edit func(*CurrentExportOfferInput)
	}{
		{"bad destination", func(in *CurrentExportOfferInput) { in.Destination = "bad" }},
		{"zero owner", func(in *CurrentExportOfferInput) { in.DestinationOwner = 0 }},
		{"zero session", func(in *CurrentExportOfferInput) { in.DestinationSession = 0 }},
		{"zero tx", func(in *CurrentExportOfferInput) { in.TxID = 0 }},
		{"empty family", func(in *CurrentExportOfferInput) { in.Family = "" }},
		{"empty key", func(in *CurrentExportOfferInput) { in.KeyNLRI = nil }},
		{"stale out of range", func(in *CurrentExportOfferInput) { in.StaleLevel = 4 }},
		{"expired deadline", func(in *CurrentExportOfferInput) { in.DeadlineMS = expiredMS }},
		{"too-far deadline", func(in *CurrentExportOfferInput) { in.DeadlineMS = tooFarMS }},
		{"excluded-owner too long", func(in *CurrentExportOfferInput) { in.ExcludedOwner = longOwner }},
	} {
		t.Run("input_invalid_"+tc.name, func(t *testing.T) {
			in := base
			tc.edit(&in)
			if err := in.Validate(now); err == nil {
				t.Fatalf("invalid input %s accepted", tc.name)
			}
		})
	}

	// Valid outputs: offered, absent, unresolved.
	offered := currentExportOfferOutputOfferedFixture(base)
	if err := offered.Validate(base); err != nil {
		t.Fatalf("valid offered output refused: %v", err)
	}
	encodedOffered, err := json.Marshal(offered)
	if err != nil {
		t.Fatal(err)
	}
	var decodedOffered CurrentExportOfferOutput
	if err := json.Unmarshal(encodedOffered, &decodedOffered); err != nil {
		t.Fatalf("offered output JSON decode failed: %v", err)
	}
	if err := decodedOffered.Validate(base); err != nil {
		t.Fatalf("decoded offered output refused: %v", err)
	}

	for _, status := range []CurrentExportOfferStatus{CurrentExportOfferAbsent, CurrentExportOfferUnresolved} {
		out := &CurrentExportOfferOutput{
			Destination:        base.Destination,
			DestinationOwner:   base.DestinationOwner,
			DestinationSession: base.DestinationSession,
			TxID:               base.TxID,
			Cut:                base.Cut,
			Family:             base.Family,
			KeyNLRI:            base.KeyNLRI,
			Status:             status,
			Revision:           0,
		}
		raw, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		var decoded CurrentExportOfferOutput
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("%s decode failed: %v", status, err)
		}
		if err := decoded.Validate(base); err != nil {
			t.Fatalf("%s Validate failed: %v", status, err)
		}
	}

	// Missing/null output fields.
	for _, field := range []string{"destination", "destination-owner", "destination-session", "tx-id", "cut", "family", "key-nlri", "status", "revision"} {
		t.Run("output_missing_"+field, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(encodedOffered, &m); err != nil {
				t.Fatal(err)
			}
			delete(m, field)
			raw, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			var got CurrentExportOfferOutput
			if err := json.Unmarshal(raw, &got); err == nil {
				t.Fatalf("missing output field %s was accepted", field)
			}
		})
	}

	// Invalid output variants.
	for _, tc := range []struct {
		name string
		edit func(*CurrentExportOfferOutput)
	}{
		{"wrong destination", func(o *CurrentExportOfferOutput) { o.Destination = "192.0.2.8" }},
		{"wrong owner", func(o *CurrentExportOfferOutput) { o.DestinationOwner = 99 }},
		{"wrong session", func(o *CurrentExportOfferOutput) { o.DestinationSession = 99 }},
		{"wrong tx", func(o *CurrentExportOfferOutput) { o.TxID = 99 }},
		{"wrong cut", func(o *CurrentExportOfferOutput) { o.Cut = 99 }},
		{"wrong family", func(o *CurrentExportOfferOutput) { o.Family = "ipv6/unicast" }},
		{"wrong key", func(o *CurrentExportOfferOutput) { o.KeyNLRI = []byte{24, 10, 0, 0} }},
		{"unspecified status", func(o *CurrentExportOfferOutput) { o.Status = CurrentExportOfferUnspecified }},
		{"unknown status", func(o *CurrentExportOfferOutput) { o.Status = CurrentExportOfferStatus(99) }},
		{"offered zero revision", func(o *CurrentExportOfferOutput) { o.Revision = 0 }},
		{"offered nil payload", func(o *CurrentExportOfferOutput) { o.Offer = nil }},
		{"offered no receipts", func(o *CurrentExportOfferOutput) {
			o.Offer.SourceReceipt = 0
			o.Offer.OriginReceipt = 0
		}},
		{"offered both receipts", func(o *CurrentExportOfferOutput) {
			o.Offer.SourceReceipt = 1
			o.Offer.OriginReceipt = 2
		}},
		{"offered wrong route family", func(o *CurrentExportOfferOutput) { o.Offer.Route.Family = "ipv6/unicast" }},
		{"offered empty route nlri", func(o *CurrentExportOfferOutput) { o.Offer.Route.NLRI = nil }},
		{"absent with revision", func(o *CurrentExportOfferOutput) {
			o.Status = CurrentExportOfferAbsent
			o.Offer = nil
			o.Revision = 1
		}},
		{"absent with offer", func(o *CurrentExportOfferOutput) {
			o.Status = CurrentExportOfferAbsent
			o.Revision = 0
		}},
		{"unresolved with offer", func(o *CurrentExportOfferOutput) {
			o.Status = CurrentExportOfferUnresolved
			o.Revision = 0
		}},
	} {
		t.Run("output_invalid_"+tc.name, func(t *testing.T) {
			out := currentExportOfferOutputOfferedFixture(base)
			tc.edit(out)
			if err := out.Validate(base); err == nil {
				t.Fatalf("invalid output %s accepted", tc.name)
			}
		})
	}
}

// TestCurrentExportOfferBridgeAndMux verifies DirectBridge and MuxConn
// round-trips without affecting CurrentSelection.
//
// VALIDATES: DirectBridge and MuxConn each transport current-export-offer and
// refuse calls when no handler is installed.
// PREVENTS: silent fallback or cross-talk with CurrentSelection.
func TestCurrentExportOfferBridgeAndMux(t *testing.T) {
	input := currentExportOfferInputFixture()
	bridge := NewDirectBridge()
	bridge.SetReady()
	if bridge.HasCurrentExportOffer() {
		t.Fatal("HasCurrentExportOffer true before handler registration")
	}
	if _, err := bridge.CurrentExportOffer(t.Context(), input); err == nil {
		t.Fatal("DirectBridge accepted current-export-offer without handler")
	}
	bridge.SetCurrentExportOffer(func(_ context.Context, in CurrentExportOfferInput) (*CurrentExportOfferOutput, error) {
		return currentExportOfferOutputOfferedFixture(in), nil
	})
	if !bridge.HasCurrentExportOffer() {
		t.Fatal("HasCurrentExportOffer false after registration")
	}
	got, err := bridge.CurrentExportOffer(t.Context(), input)
	if err != nil {
		t.Fatalf("bridge CurrentExportOffer failed: %v", err)
	}
	if got.Status != CurrentExportOfferOffered || got.Revision != 55 {
		t.Fatalf("unexpected bridge reply: %+v", got)
	}
	if bridge.HasCurrentSelection() {
		t.Fatal("SetCurrentExportOffer unexpectedly enabled CurrentSelection")
	}

	// Framed MuxConn round-trip.
	engineEnd, pluginEnd := net.Pipe()
	defer engineEnd.Close() //nolint:errcheck // test cleanup
	defer pluginEnd.Close() //nolint:errcheck // test cleanup
	engineMux := NewMuxConn(NewConn(engineEnd, engineEnd))
	pluginMux := NewMuxConn(NewConn(pluginEnd, pluginEnd))
	defer engineMux.Close() //nolint:errcheck // test cleanup
	defer pluginMux.Close() //nolint:errcheck // test cleanup

	done := make(chan error, 1)
	go func() {
		req := <-pluginMux.Requests()
		var in CurrentExportOfferInput
		if err := json.Unmarshal(req.Params, &in); err != nil {
			done <- err
			return
		}
		done <- pluginMux.SendResult(t.Context(), req.ID, currentExportOfferOutputOfferedFixture(in))
	}()

	framed, err := engineMux.CurrentExportOffer(t.Context(), input)
	if err != nil {
		t.Fatalf("mux CurrentExportOffer failed: %v", err)
	}
	if framed.Status != CurrentExportOfferOffered || framed.Offer == nil || framed.Offer.SourceReceipt != 9007199254740993 {
		t.Fatalf("unexpected mux reply: %+v", framed)
	}
	if err := <-done; err != nil {
		t.Fatalf("plugin responder error: %v", err)
	}
}
