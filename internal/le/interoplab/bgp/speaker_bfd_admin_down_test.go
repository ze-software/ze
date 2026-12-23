// Design: docs/architecture/testing/interop.md -- the interop suites and their peers
// Related: speaker_bfd_admin_down.go -- judgeBFDAdminDown
// Related: checkers.go -- scenarioOperations
package bgp

import (
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestBFDAdminDownResponderStaysInAdminDown sends the responder every state while
// it is in AdminDown.
//
// RFC 5880 Section 6.8.6: "If bfd.SessionState is AdminDown", "Discard the
// packet".
//
// VALIDATES: no packet moves it, so what it transmits stays AdminDown.
// PREVENTS: a scenario that names AdminDown and in fact brings BFD Up.
// MUTATION: give receive an arm that leaves AdminDown.
func TestBFDAdminDownResponderStaysInAdminDown(t *testing.T) {
	responder := newBFDResponder(net.ParseIP("172.30.0.2"), 0)
	responder.state = bfdStateAdminDown
	far := newBFDResponder(net.ParseIP("172.30.0.10"), 0)
	for _, received := range []uint8{bfdStateDown, bfdStateInit, bfdStateUp, bfdStateAdminDown} {
		if state, _ := responder.receive(far.encodeControl(received, responder.discriminator)); state != bfdStateAdminDown {
			t.Fatalf("state after a received %d = %d, want AdminDown", received, state)
		}
	}
	if up, _ := responder.isUp(); up {
		t.Fatal("a responder in AdminDown reported Up")
	}
	if sent := responder.encodeControl(responder.state, responder.remote)[1] >> 6; sent != bfdStateAdminDown {
		t.Fatalf("transmitted state = %d, want AdminDown", sent)
	}
}

// TestBFDAdminDownOracle holds the verdicts the interop scenario's PASS rests on.
//
// VALIDATES: only a Ze that opened inside the silent window, and sent its
// KEEPALIVE after the first AdminDown that was really sent, passes.
// PREVENTS: a pass for a Ze that opened too late to wait, one that did not wait
// until the AdminDown, one that never came up, and a responder that sent nothing.
// MUTATION: drop any one of the failures of judgeBFDAdminDown, or compare the
// KEEPALIVE with the end of the silence.
func TestBFDAdminDownOracle(t *testing.T) {
	const delay = 15 * time.Second
	never := time.Time{}
	silenceEnded := time.Now()
	opened := silenceEnded.Add(-7 * time.Second)
	sent := silenceEnded.Add(bfdTransmitInterval)
	for _, tc := range []struct {
		name           string
		delay          time.Duration
		up             bool
		opened         time.Time
		silenceEnded   time.Time
		sent           time.Time
		firstKeepalive time.Time
		wantFailure    string
	}{
		{"keepalive after AdminDown", delay, false, opened, silenceEnded, sent, sent.Add(time.Millisecond), ""},
		{"keepalive during the silence", delay, false, opened, silenceEnded, sent, silenceEnded.Add(-3 * time.Second), "was not held"},
		{"keepalive before the first AdminDown", delay, false, opened, silenceEnded, sent, sent.Add(-time.Millisecond), "was not held"},
		{"open after the silence", delay, false, silenceEnded.Add(time.Second), silenceEnded, sent, silenceEnded.Add(2 * time.Second), "never waited"},
		{"no open", delay, false, never, silenceEnded, sent, never, "sent no OPEN"},
		{"no keepalive", delay, false, opened, silenceEnded, sent, never, "sent no KEEPALIVE"},
		{"no silent window", 0, false, opened, silenceEnded, sent, sent.Add(time.Second), "needs a --bfd-delay"},
		{"still silent", delay, false, opened, never, never, silenceEnded, "never sent AdminDown"},
		{"every send refused", delay, false, opened, silenceEnded, never, sent, "never sent AdminDown"},
		{"bfd came up", delay, true, opened, silenceEnded, sent, sent.Add(time.Second), "reached Up"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			responder := newBFDResponder(net.ParseIP("172.30.0.2"), tc.delay)
			responder.adminDown = true
			if !tc.silenceEnded.IsZero() {
				responder.silenceEndedAt.Store(tc.silenceEnded.UnixNano())
			}
			if !tc.sent.IsZero() {
				responder.firstSentAt.Store(tc.sent.UnixNano())
			}
			responder.up.Store(tc.up)
			verdict := &speakerVerdict{plugin: speakerOracleBFDStrictHold}
			judgeBFDAdminDown(responder, tc.opened, tc.firstKeepalive, verdict)
			if tc.wantFailure == "" {
				if len(verdict.failures) != 0 {
					t.Fatalf("failures = %v, want none", verdict.failures)
				}
				return
			}
			if len(verdict.failures) != 1 || !strings.Contains(verdict.failures[0], tc.wantFailure) {
				t.Fatalf("failures = %v, want one that says %q", verdict.failures, tc.wantFailure)
			}
		})
	}
}

// TestShutdownLiftedScenarioProvesItsStart reads the checks of the scenario that
// lifts Ze's BFD shutdown.
//
// VALIDATES: between the established BGP session and the reload, `show bfd` must
// name AdminDown and two clients in one answer.
// PREVENTS: a pass when Ze ignored `shutdown true`, or ran two BFD sessions, so
// that the reload lifted nothing the BGP session depends on.
// MUTATION: drop that check from the scenario, or move it after the reload.
func TestShutdownLiftedScenarioProvesItsStart(t *testing.T) {
	proven := false
	for _, op := range scenarioOperations["bgp-bfd-shutdown-lifted-speaker"] {
		if op.kind == opSignal {
			if !proven {
				t.Fatal("the reload comes before AdminDown and the shared session are proven")
			}
			return
		}
		if op.kind == opRequireContains && slices.Contains(op.contains, bfdStateAdminDownJSON) {
			proven = slices.Contains(op.contains, bfdRefcountTwoJSON)
		}
	}
	t.Fatal("the scenario sends no reload")
}
