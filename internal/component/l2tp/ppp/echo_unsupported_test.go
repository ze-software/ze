// Design: docs/architecture/l2tp/l2tp-9-observer.md -- a peer that implements no Echo-Request
// Related: session_run.go -- the echo ticker arm of run
// Related: rfc1661_lcp_code_reject_test.go -- runCodeRejectSession, and the proof that the probes stop

package ppp

import (
	"testing"
	"testing/synctest"
	"time"
)

// TestCodeRejectedEchoRequestTellsTheTransport rejects the first Echo-Request
// of a session through its real run loop.
//
// VALIDATES: the transport hears once that Ze stopped its echo probes, for the
// session whose peer rejected them.
// PREVENTS: a transport that counts the answers of a silent probe as lost.
func TestCodeRejectedEchoRequestTellsTheTransport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		peer, events := runCodeRejectSession(t, codeRejectEchoInterval)
		echo := readLifecyclePacket(t, peer, ProtoLCP, LCPEchoRequest)
		writeLifecyclePacket(t, peer, ProtoLCP, LCPCodeReject, 0x61, codeRejectOf(echo))
		time.Sleep(6 * codeRejectEchoInterval)
		synctest.Wait()

		var told []EventEchoUnsupported
		for len(events) > 0 {
			if unsupported, ok := (<-events).(EventEchoUnsupported); ok {
				told = append(told, unsupported)
			}
		}
		if len(told) != 1 {
			t.Fatalf("the transport heard %d times that the peer implements no Echo-Request, want once", len(told))
		}
		if told[0].TunnelID != 1 {
			t.Errorf("tunnel ID = %d, want the session's 1", told[0].TunnelID)
		}
		if told[0].SessionID != 2 {
			t.Errorf("session ID = %d, want the session's 2", told[0].SessionID)
		}
	})
}

// TestEchoUnsupportedCarriesTheEmittersControl binds the event as sendEvent
// does.
//
// VALIDATES: the event names the exact worker that published it.
// PREVENTS: a reactor that refuses the event because it carries no control.
func TestEchoUnsupportedCarriesTheEmittersControl(t *testing.T) {
	session := &pppSession{subscriberID: "opaque/emitter", sessStop: make(chan struct{})}
	session.control = SessionControl{worker: session}
	bound, ok := session.bindEventControl(EventEchoUnsupported{}).(EventEchoUnsupported)
	if !ok {
		t.Fatal("binding changed the event's type")
	}
	if bound.Control != session.control {
		t.Error("the event lost the exact emitter control")
	}
	if bound.SubscriberID != session.subscriberID {
		t.Errorf("subscriber ID = %q, want %q", bound.SubscriberID, session.subscriberID)
	}
}
