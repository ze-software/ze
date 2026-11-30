//go:build linux

// Design: docs/architecture/l2tp/subscriber-session-model.md -- Linux network-lifetime fixture operations
// Related: current_core_fixture_test.go -- shared genuine Driver and protocol owner
package pppoe

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
)

func (fixture *fixtureCurrentPPP) allocate(t *testing.T, v4 ppp.EventSessionIPAssigned) {
	t.Helper()
	for range 2 {
		select {
		case event := <-fixture.driver.IPEventsOut():
			request, ok := event.(ppp.EventIPRequest)
			if !ok {
				t.Fatal("actual IP request missing")
			}
			answer := ppp.IPResponseArgs{Accept: true, Family: request.Family}
			if request.Family == ppp.AddressFamilyIPv4 {
				answer.Local = netip.MustParseAddr("192.0.2.1")
				answer.Peer = v4.Peer
				answer.DNSPrimary = v4.DNSPrimary
				answer.DNSSecondary = v4.DNSSecondary
			}
			if err := fixture.driver.IPResponse(request, answer); err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("actual IP request missing")
		}
	}
}
func (fixture *fixtureCurrentPPP) assigned(t *testing.T, want ppp.EventSessionIPAssigned) ppp.EventSessionIPAssigned {
	t.Helper()
	protocol := ppp.ProtoIPCP
	data := []byte{3, 6}
	if want.Family == ppp.AddressFamilyIPv4 {
		address := want.Peer.As4()
		data = append(data, address[:]...)
	} else {
		protocol = ppp.ProtoIPv6CP
		data = append([]byte{1, 10}, want.InterfaceID[:]...)
	}
	request := fixture.read(t, protocol, ppp.LCPConfigureRequest)
	fixture.send(t, protocol, ppp.LCPConfigureAck, request.Identifier, request.Data)
	fixture.send(t, protocol, ppp.LCPConfigureRequest, 0x31, data)
	fixture.read(t, protocol, ppp.LCPConfigureAck)
	assignment, ok := fixture.next(t).(ppp.EventSessionIPAssigned)
	if !ok || assignment.Control != fixture.control || assignment.Family != want.Family {
		t.Fatal("actual Driver assignment changed owner/family")
	}
	return assignment
}

// restart MUST run before the session's EventSessionUp: an LCP
// Configure-Request then still ends the network lifetime through EventLCPDown.
// An established session renegotiates instead (renegotiate).
func (fixture *fixtureCurrentPPP) restart(t *testing.T) ppp.EventLCPDown {
	t.Helper()
	fixture.send(t, ppp.ProtoLCP, ppp.LCPConfigureRequest, 0x41, []byte{1, 4, 5, 212})
	down, ok := fixture.next(t).(ppp.EventLCPDown)
	if !ok || down.Control != fixture.control {
		t.Fatal("actual Driver omitted same-owner LCPDown")
	}
	return down
}

// terminate sends the peer's LCP Terminate-Request, which ends an established
// session's network lifetime through EventLCPDown (an LCP renegotiation keeps
// it). The caller MUST hand the event to the subsystem, whose acknowledgement
// lets the Driver answer Terminate-Ack.
func (fixture *fixtureCurrentPPP) terminate(t *testing.T) ppp.EventLCPDown {
	t.Helper()
	fixture.send(t, ppp.ProtoLCP, ppp.LCPTerminateRequest, 0x43, nil)
	down, ok := fixture.next(t).(ppp.EventLCPDown)
	if !ok || down.Control != fixture.control || !down.NetworkPhase {
		t.Fatal("actual Driver omitted the same-owner network LCPDown on Terminate-Request")
	}
	return down
}

// reopen completes the LCP restart and returns the reopened LCP's EventLCPUp,
// which a caller hands to the subsystem when the test needs it to see LCP open.
func (fixture *fixtureCurrentPPP) reopen(t *testing.T) ppp.EventLCPUp {
	t.Helper()
	request := fixture.read(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
	fixture.read(t, ppp.ProtoLCP, ppp.LCPConfigureAck)
	fixture.send(t, ppp.ProtoLCP, ppp.LCPConfigureAck, request.Identifier, request.Data)
	up, ok := fixture.next(t).(ppp.EventLCPUp)
	if !ok || up.Control != fixture.control {
		t.Fatal("actual Driver changed owner across LCP restart")
	}
	// LCPUp is emitted after the old network lifetime and LCP replies. Retire
	// only the peer helper's buffered old replies, never source input frames.
	fixture.packets = make(map[uint16][]ppp.LCPPacket)
	return up
}

// renegotiate drives the peer side of an LCP renegotiation of an established
// session whose kept assignments are listed, handing every lifecycle event to
// handle, which MUST acknowledge each assignment. PPP releases each family on
// the kept network lifetime, reopens LCP without authenticating again, reopens
// every NCP on the kept addresses and ends with EventSessionParamsChanged,
// never EventLCPDown.
func (fixture *fixtureCurrentPPP) renegotiate(t *testing.T, handle func(ppp.Event), kept []ppp.EventSessionIPAssigned) ppp.EventSessionParamsChanged {
	t.Helper()
	fixture.send(t, ppp.ProtoLCP, ppp.LCPConfigureRequest, 0x42, []byte{1, 4, 5, 212})
	for range kept {
		released, ok := fixture.next(t).(ppp.EventSessionIPReleased)
		if !ok || released.Control != fixture.control {
			t.Fatal("actual Driver renegotiation omitted a same-owner family release")
		}
		handle(released)
	}
	request := fixture.read(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
	fixture.read(t, ppp.ProtoLCP, ppp.LCPConfigureAck)
	fixture.send(t, ppp.ProtoLCP, ppp.LCPConfigureAck, request.Identifier, request.Data)
	reopened, ok := fixture.next(t).(ppp.EventLCPUp)
	if !ok || reopened.Control != fixture.control {
		t.Fatal("actual Driver changed owner across LCP renegotiation")
	}
	// As in reopen: retire the helper's buffered replies of the old LCP lifetime.
	fixture.packets = make(map[uint16][]ppp.LCPPacket)
	handle(reopened)
	for index := range kept {
		handle(fixture.assigned(t, kept[index]))
	}
	changed, ok := fixture.next(t).(ppp.EventSessionParamsChanged)
	if !ok || changed.Control != fixture.control {
		t.Fatal("actual Driver renegotiation omitted same-owner EventSessionParamsChanged")
	}
	handle(changed)
	return changed
}
