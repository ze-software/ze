// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- detector events delivered to a responder over the plugin protocol
// Related: delivery.go (LocalBus, DetectorReceives, Deliver)

package ddosevent

import (
	"encoding/json"
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestLocalBusDispatchesUntilUnsubscribed proves that a LocalBus runs a
// subscribed handler on every Emit until that handler is unsubscribed.
//
// VALIDATES: a nil handler registers nothing, Emit reaches a subscribed
// handler and counts no plugin-process subscriber, and an unsubscribe is
// idempotent.
// PREVENTS: a responder that stays subscribed after unsubscribe, and so acts
// on a detector event a reload or the plugin's exit had detached it from.
func TestLocalBusDispatchesUntilUnsubscribed(t *testing.T) {
	bus := NewLocalBus()
	evType := Detected.EventType()

	noop := bus.Subscribe(Namespace, evType, nil)
	noop()

	var received []any
	unsub := bus.Subscribe(Namespace, evType, func(payload any) {
		received = append(received, payload)
	})
	n, err := bus.Emit(Namespace, evType, "hit")
	if err != nil {
		t.Fatalf("Emit() error = %v, want nil", err)
	}
	if n != 0 {
		t.Fatalf("Emit() delivered = %d, want 0", n)
	}
	if !slices.Equal(received, []any{"hit"}) {
		t.Fatalf("received = %v, want [hit]", received)
	}
	if _, err := bus.Emit(Namespace, Cleared.EventType(), "other event"); err != nil {
		t.Fatalf("Emit of another event error = %v", err)
	}
	if !slices.Equal(received, []any{"hit"}) {
		t.Fatalf("received after another event = %v, want [hit]: a handler hears only its own event", received)
	}
	unsub()
	unsub()
	if _, err := bus.Emit(Namespace, evType, "after-unsub"); err != nil {
		t.Fatalf("Emit after unsubscribe error = %v", err)
	}
	if !slices.Equal(received, []any{"hit"}) {
		t.Fatalf("received after unsubscribe = %v, want [hit]", received)
	}
}

// TestDetectorReceivesNamesTheFourEvents proves the declared receptions are
// exactly the detector's four events.
//
// VALIDATES: DetectorReceives, the list a responder declares on its
// registration and its Stage 1 declaration.
// PREVENTS: a responder the daemon never delivers one of the four events to.
func TestDetectorReceivesNamesTheFourEvents(t *testing.T) {
	var got []string
	for _, decl := range DetectorReceives() {
		got = append(got, decl.Message)
	}
	want := []string{
		Namespace + ":" + Detected.EventType(),
		Namespace + ":" + Characterized.EventType(),
		Namespace + ":" + Ongoing.EventType(),
		Namespace + ":" + Cleared.EventType(),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("DetectorReceives() = %v, want %v", got, want)
	}
}

// TestDeliverEmitsTheDecodedEvent proves that a delivered envelope reaches the
// handler subscribed for its event as the registered type, with its fields.
//
// VALIDATES: Deliver decodes each of the four events into its type and emits
// it on the dispatch before it returns.
// PREVENTS: a delivery that decodes into the wrong type, or reaches no handler.
func TestDeliverEmitsTheDecodedEvent(t *testing.T) {
	bus := NewLocalBus()
	victim := netip.MustParsePrefix("192.0.2.9/32")
	var heard []string
	unsubs := []func(){
		Detected.Subscribe(bus, func(e *AttackDetected) {
			if e.Target.DstPrefix != victim || e.Family != FamilyUDPFlood {
				t.Errorf("attack-detected = %+v, want victim %s and family %s", e, victim, FamilyUDPFlood)
			}
			heard = append(heard, Detected.EventType())
		}),
		Characterized.Subscribe(bus, func(e *AttackCharacterized) {
			if e.Confidence != 80 {
				t.Errorf("attack-characterized confidence = %d, want 80", e.Confidence)
			}
			heard = append(heard, Characterized.EventType())
		}),
		Ongoing.Subscribe(bus, func(e *AttackOngoing) {
			if e.CurrentPps != 1234 {
				t.Errorf("attack-ongoing current-pps = %v, want 1234", e.CurrentPps)
			}
			heard = append(heard, Ongoing.EventType())
		}),
		Cleared.Subscribe(bus, func(e *AttackCleared) {
			if e.Interface != "xe0" {
				t.Errorf("attack-cleared interface = %q, want xe0", e.Interface)
			}
			heard = append(heard, Cleared.EventType())
		}),
	}
	t.Cleanup(func() {
		for _, unsub := range unsubs {
			unsub()
		}
	})

	deliveries := []struct {
		event   string
		payload any
	}{
		{Detected.EventType(), &AttackDetected{Target: VectorTuple{DstPrefix: victim}, Family: FamilyUDPFlood}},
		{Characterized.EventType(), &AttackCharacterized{Confidence: 80}},
		{Ongoing.EventType(), &AttackOngoing{CurrentPps: 1234}},
		{Cleared.EventType(), &AttackCleared{Interface: "xe0"}},
	}
	for _, d := range deliveries {
		body, err := json.Marshal(d.payload)
		if err != nil {
			t.Fatalf("marshal %s: %v", d.event, err)
		}
		text, err := json.Marshal(rpc.EventEnvelope{Namespace: Namespace, Event: d.event, Payload: body})
		if err != nil {
			t.Fatalf("marshal %s envelope: %v", d.event, err)
		}
		if err := Deliver(bus, string(text)); err != nil {
			t.Fatalf("Deliver(%s) = %v, want nil", d.event, err)
		}
	}
	want := []string{Detected.EventType(), Characterized.EventType(), Ongoing.EventType(), Cleared.EventType()}
	if !slices.Equal(heard, want) {
		t.Fatalf("handlers heard %v, want %v", heard, want)
	}
}

// TestDeliverRefusesWhatItCannotActOn proves that an event outside the
// declared receptions, and a payload that does not decode, are answered with
// an error, never dropped in silence.
//
// VALIDATES: Deliver's refusals.
// PREVENTS: a delivery the plugin cannot act on reading as handled.
func TestDeliverRefusesWhatItCannotActOn(t *testing.T) {
	bus := NewLocalBus()
	for _, envelope := range []rpc.EventEnvelope{
		{Namespace: "bgp", Event: "update", Payload: json.RawMessage(`{}`)},
		{Namespace: Namespace, Event: "attack-unknown", Payload: json.RawMessage(`{}`)},
		{Namespace: Namespace, Event: Detected.EventType(), Payload: json.RawMessage(`"not an object"`)},
	} {
		text, err := json.Marshal(envelope)
		if err != nil {
			t.Fatalf("marshal envelope: %v", err)
		}
		if err := Deliver(bus, string(text)); err == nil {
			t.Errorf("Deliver(%s/%s %s) = nil, want a refusal", envelope.Namespace, envelope.Event, envelope.Payload)
		}
	}
	if err := Deliver(bus, "not an envelope"); err == nil {
		t.Error("Deliver of text that is no envelope = nil, want a refusal")
	}
}
