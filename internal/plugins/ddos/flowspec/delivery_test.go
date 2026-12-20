// Design: docs/guide/ddos-mitigation.md -- the detector's events reach the responder however the plugin runs
// Related: register.go (runEngine), internal/core/ddosevent/delivery.go (DetectorReceives, Deliver), exit_test.go (engineStub)

package flowspec

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRegistrationReceivesTheDetectorEvents proves the registration declares
// the detector's four events as receptions, the only way the daemon delivers
// them to the plugin.
//
// VALIDATES: ddosevent.DetectorReceives on the registry registration.
// PREVENTS: a ddos-flowspec the daemon never delivers an attack to.
func TestRegistrationReceivesTheDetectorEvents(t *testing.T) {
	reg := registry.Lookup(Name)
	if reg == nil {
		t.Fatalf("registry.Lookup(%q) = nil, want registered plugin", Name)
	}
	assertReceivesDetectorEvents(t, "registration", reg.Receives)
}

// assertReceivesDetectorEvents fails the test unless receives names each of the
// detector's four events.
func assertReceivesDetectorEvents(t *testing.T, where string, receives []rpc.MessageReceiveDecl) {
	t.Helper()
	for _, event := range []string{
		ddosevent.Detected.EventType(),
		ddosevent.Characterized.EventType(),
		ddosevent.Ongoing.EventType(),
		ddosevent.Cleared.EventType(),
	} {
		message := ddosevent.Namespace + ":" + event
		if !slices.ContainsFunc(receives, func(decl rpc.MessageReceiveDecl) bool { return decl.Message == message }) {
			t.Errorf("%s receives %+v omit %s", where, receives, message)
		}
	}
}

// launchForkedEngine starts runEngine over a bare net.Pipe, so the plugin runs
// as a forked process does (no DirectBridge, IsInternal false), with its own
// dispatch: no test bus is installed, and an event reaches the responder only
// through the plugin protocol.
func launchForkedEngine(ctx context.Context, t *testing.T) *engineStub {
	t.Helper()
	pluginEnd, engineEnd := net.Pipe()
	e := &engineStub{
		t:     t,
		mux:   rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		store: newStubStore(nil),
		seen:  make(chan string, 256),
		done:  make(chan struct{}),
	}
	go e.run(pluginEnd)
	go e.serve(ctx)
	t.Cleanup(func() {
		_ = e.mux.Close()
		_ = engineEnd.Close()
		_ = pluginEnd.Close()
		select {
		case <-e.done:
		case <-time.After(5 * time.Second):
			t.Error("the forked ddos-flowspec engine did not exit after its transport closed")
		}
	})
	return e
}

// deliverEvent sends one deliver-event callback carrying the enveloped event,
// as the daemon delivers an event to a plugin that declared the reception and
// opted into envelopes, and returns once the plugin answered it.
func (e *engineStub) deliverEvent(ctx context.Context, namespace, event string, payload any) {
	e.t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		e.t.Fatalf("marshal %s/%s payload: %v", namespace, event, err)
	}
	envelope, err := json.Marshal(rpc.EventEnvelope{Namespace: namespace, Event: event, Payload: body})
	if err != nil {
		e.t.Fatalf("marshal %s/%s envelope: %v", namespace, event, err)
	}
	e.callback(ctx, "ze-plugin-callback:deliver-event", map[string]string{"event": string(envelope)})
}

// TestForkedResponderActsOnDaemonDeliveredAttack proves that ddos-flowspec run
// as its own process acts on an attack the daemon delivers to it: one critical
// remote attack-detected, delivered over the plugin connection, reaches the
// engine as one FlowSpec announcement for the victim. It also proves the
// plugin's Stage 1 declaration carries the four receptions, the declaration the
// daemon activates the delivery from.
//
// VALIDATES: ddosevent.Deliver and the Stage 1 Receives, over the transport a
// forked plugin has.
// PREVENTS: a forked ddos-flowspec that starts cleanly and never responds to an
// attack, because its responder listens on a bus nothing in its process feeds
// (the defect of the process-local fallback bus).
// MUTATION: without the OnEvent registration, or with the Receives dropped from
// the Stage 1 registration, this test fails.
func TestForkedResponderActsOnDaemonDeliveredAttack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := launchForkedEngine(ctx, t)
	e.configure(ctx)
	e.finishStartup(ctx)

	e.mu.Lock()
	declared := e.declaration.Receives
	e.mu.Unlock()
	assertReceivesDetectorEvents(t, "Stage 1 declaration", declared)

	e.deliverEvent(ctx, ddosevent.Namespace, ddosevent.Detected.EventType(), &ddosevent.AttackDetected{
		Interface: "xe0",
		Target:    ddosevent.VectorTuple{DstPrefix: netip.MustParsePrefix(exitTestVictim), Proto: 17},
		Family:    ddosevent.FamilyUDPFlood,
		Severity:  ddosevent.SeverityCritical,
		Direction: ddosevent.DirectionRemote,
	})
	if got := countCommands(e.routeCommands(), "/flow add "); got != 1 {
		t.Fatalf("announcements for a delivered critical attack = %d, want 1 (commands: %v)",
			got, e.routeCommands())
	}

	e.bye(ctx)
	e.waitExit(ctx)
}

// TestForkedResponderActsOnDeliveredAttackAfterReload proves that the responder
// a config-apply builds hears the daemon's deliveries: after a verify and an
// apply, one critical remote attack-detected delivered over the plugin
// connection reaches the engine as one FlowSpec announcement.
//
// VALIDATES: runEngine keeps one dispatch for its whole run. OnEvent re-emits
// on it, and OnConfigApply subscribes the replaced responder on that same one.
// PREVENTS: a reload that subscribes its responder on a dispatch the delivered
// events are not re-emitted on, so the plugin stops responding after the first
// commit. The tests that install their own bus cannot see it: their
// newEventDispatch answers the same bus on every call.
func TestForkedResponderActsOnDeliveredAttackAfterReload(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := launchForkedEngine(ctx, t)
	e.configure(ctx)
	e.finishStartup(ctx)

	updated := `{"ddos":{"flowspec":{"response-level":"enforce","action":"discard","blackhole-fallback":"true","hold-down":"600"}}}`
	status, reason := e.configStatus(ctx, "ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
		Sections: []rpc.ConfigSection{{Root: configRoot, Data: updated}},
	})
	if status != rpc.StatusOK {
		t.Fatalf("config-verify answered %q: %s, want %q", status, reason, rpc.StatusOK)
	}
	status, reason = e.configStatus(ctx, "ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRoot}},
	})
	if status != rpc.StatusOK {
		t.Fatalf("config-apply answered %q: %s, want %q", status, reason, rpc.StatusOK)
	}

	e.deliverEvent(ctx, ddosevent.Namespace, ddosevent.Detected.EventType(), &ddosevent.AttackDetected{
		Interface: "xe0",
		Target:    ddosevent.VectorTuple{DstPrefix: netip.MustParsePrefix(exitTestVictim), Proto: 17},
		Family:    ddosevent.FamilyUDPFlood,
		Severity:  ddosevent.SeverityCritical,
		Direction: ddosevent.DirectionRemote,
	})
	if got := countCommands(e.routeCommands(), "/flow add "); got != 1 {
		t.Fatalf("announcements for a critical attack delivered after a reload = %d, want 1 (commands: %v)",
			got, e.routeCommands())
	}

	e.bye(ctx)
	e.waitExit(ctx)
}

// TestDeliveredEventOutsideTheReceivesIsRefused proves that an event the
// plugin did not declare is answered with an error, never dropped in silence.
//
// VALIDATES: ddosevent.Deliver's refusal of an undeclared event, on the
// dispatch runEngine builds.
// PREVENTS: a delivery the plugin cannot act on reading as handled.
func TestDeliveredEventOutsideTheReceivesIsRefused(t *testing.T) {
	bus := newEventDispatch()
	for _, envelope := range []rpc.EventEnvelope{
		{Namespace: "bgp", Event: "update", Payload: json.RawMessage(`{}`)},
		{Namespace: ddosevent.Namespace, Event: "attack-unknown", Payload: json.RawMessage(`{}`)},
	} {
		text, err := json.Marshal(envelope)
		if err != nil {
			t.Fatalf("marshal envelope: %v", err)
		}
		if err := ddosevent.Deliver(bus, string(text)); err == nil {
			t.Errorf("ddosevent.Deliver(%s/%s) = nil, want a refusal", envelope.Namespace, envelope.Event)
		}
	}
}
