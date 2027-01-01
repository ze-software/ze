// Design: docs/architecture/l2tp/bng-5-pppoe.md -- RFC 1661 conformance coverage
// Related: pap.go -- runPAPAuthPhase, the wait for the PAP request
// Related: auth.go -- waitCHAPLike and serveFrameAwaitingDecision
// Related: rfc1661_clauses_test.go -- the same requirement in handleFrame
//
// The waits of the authentication phase compare the Protocol field before
// handleFrame does, so each gets a Protocol that breaks a parity rule of RFC
// 1661 Section 2.

package ppp

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

// authProtocolTestBound is how long a step of the authentication phase may take
// before the test gives up. Nothing is proven by its passing.
const authProtocolTestBound = 5 * time.Second

// papRequestUnder is papAuthRequestFrame under another Protocol and Identifier.
func papRequestUnder(proto uint16, id uint8) []byte {
	frame := papAuthRequestFrame()
	binary.BigEndian.PutUint16(frame, proto)
	frame[ProtoFieldLen+1] = id
	return frame
}

// chapResponseUnder is a CHAP-MD5 Response from name under Protocol proto.
func chapResponseUnder(proto uint16, id uint8, name string) []byte {
	data := append([]byte{chapMD5DigestLen}, bytes.Repeat([]byte{0x5A}, chapMD5DigestLen)...)
	return lcpFrame(proto, CHAPCodeResponse, id, append(data, name...))
}

// emittedAuthRequests empties events and returns the authentication requests it
// held, in order.
func emittedAuthRequests(events <-chan AuthEvent) []EventAuthRequest {
	var requests []EventAuthRequest
	for len(events) > 0 {
		if request, ok := (<-events).(EventAuthRequest); ok {
			requests = append(requests, request)
		}
	}
	return requests
}

// requireProtocolRejects checks that the frames of rec from index first on open
// with one LCP Protocol-Reject for each value of protos, in that order, and that
// each names its value.
func requireProtocolRejects(t *testing.T, rec *frameRecorder, first int, protos ...uint16) {
	t.Helper()
	written := decodeFrames(t, rec)
	if len(written) < first+len(protos) {
		t.Fatalf("the session wrote %d frames, want %d and then %d Protocol-Rejects: %+v", len(written), first, len(protos), written)
	}
	for i, proto := range protos {
		answer := written[first+i]
		if answer.Proto != 0xC021 {
			t.Fatalf("Protocol %#04x was answered under %#04x, want LCP", proto, answer.Proto)
		}
		if answer.Pkt.Code != LCPProtocolReject {
			t.Fatalf("Protocol %#04x drew %s, want Protocol-Reject", proto, LCPCodeName(answer.Pkt.Code))
		}
		if got := rejectedProtocol(t, answer.Pkt); got != proto {
			t.Fatalf("Rejected-Protocol = %#04x, want %#04x", got, proto)
		}
	}
}

// TestRFC1661ServerAuthenticationReadsNoNonCompliantProtocol gives each wait of
// the server's authentication phase the packet it waits for, under the two
// values that differ from the Protocol of that packet by one parity bit, and
// then under the Protocol itself. The same packet under 0x80FD, a legal Protocol
// the server does not support, goes first, and the values that break a rule must
// get the answer it gets.
//
// That answer is a Protocol-Reject. RFC 1661 gives two answers for this phase,
// in Sections 3.5 and 5.7, and the gap RFC1661-3.5-4 holds that conflict.
//
// In the first two cases every frame is queued before the phase starts and
// differs in its Identifier or its Name. The one request the session reports
// then says which frame started the authentication, and no time is involved. In
// the third case the channel is unbuffered, so each send returns only once the
// session took the frame, and the decision is given after the last one.
//
// RFC 1661 Section 2: "Frames received which don't comply with these rules MUST
// be treated as having an unrecognized Protocol."
//
// VALIDATES: RFC 1661 Section 2, both parity rules, on what runPAPAuthPhase,
// waitCHAPLike and serveFrameAwaitingDecision read.
// PREVENTS: a wait that masks a bit of the Protocol field, and so authenticates
// a subscriber from a packet that is neither PAP nor CHAP.
//
// RFC requirement: RFC1661-2-1 negative -- in the server's authentication
// phase, a PAP Authenticate-Request under Protocol 0xC022 or 0xC123 and a
// CHAP-MD5 Response under 0xC222 or 0xC323 start no authentication, and the
// same packet under 0xC023 or 0xC223 starts one. Those four values draw the
// answer that the legal, unsupported Protocol 0x80FD draws, one Protocol-Reject
// that names the value. They draw it too while the decision on a PAP request is
// awaited, when a packet under 0xC023 or 0xC223 draws nothing.
func TestRFC1661ServerAuthenticationReadsNoNonCompliantProtocol(t *testing.T) {
	t.Run("pap-wait", func(t *testing.T) {
		s, rec, _ := newRFC1661Session(LCPStateOpened)
		events := make(chan AuthEvent, 16)
		s.authEventsOut = events
		stopReplies := replyNextAuthRequest(t, s, authResponseMsg{accept: true})
		s.framesIn = papPhaseQueue(
			papRequestUnder(0x80FD, 0x50),
			papRequestUnder(0xC022, 0x51),
			papRequestUnder(0xC123, 0x52),
			papRequestUnder(0xC023, 0x53),
		)
		authenticated := s.runPAPAuthPhase()
		stopReplies()

		requests := emittedAuthRequests(events)
		if len(requests) != 1 {
			t.Fatalf("four Authenticate-Requests, one under PAP, started %d authentications, want 1", len(requests))
		}
		if got := requests[0].Identifier; got != 0x53 {
			t.Fatalf("the Authenticate-Request with Identifier %#02x started the authentication, want 0x53, the one under Protocol 0xc023", got)
		}
		if !authenticated {
			t.Fatal("the Authenticate-Request under Protocol 0xc023 did not authenticate")
		}
		requireProtocolRejects(t, rec, 0, 0x80FD, 0xC022, 0xC123)
	})

	t.Run("chap-wait", func(t *testing.T) {
		s, rec, _ := newRFC1661Session(LCPStateOpened)
		events := make(chan AuthEvent, 16)
		s.authEventsOut = events
		// One Challenge: every Response below answers its Identifier.
		s.chapIdentifier = 0x60
		s.chapRestart = time.Hour
		stopReplies := replyNextAuthRequest(t, s, authResponseMsg{accept: true})
		s.framesIn = papPhaseQueue(
			chapResponseUnder(0x80FD, 0x61, "unsupported"),
			chapResponseUnder(0xC222, 0x61, "low-octet-even"),
			chapResponseUnder(0xC323, 0x61, "high-octet-odd"),
			chapResponseUnder(0xC223, 0x61, "compliant"),
		)
		authenticated := s.runCHAPAuthPhase()
		stopReplies()

		requests := emittedAuthRequests(events)
		if len(requests) != 1 {
			t.Fatalf("four Responses, one under CHAP, started %d authentications, want 1", len(requests))
		}
		if got := requests[0].Username; got != "compliant" {
			t.Fatalf("the Response of %q started the authentication, want the one under Protocol 0xc223", got)
		}
		if !authenticated {
			t.Fatal("the Response under Protocol 0xc223 did not authenticate")
		}
		// The Challenge is the first frame.
		requireProtocolRejects(t, rec, 1, 0x80FD, 0xC222, 0xC323)
	})

	t.Run("decision-wait", func(t *testing.T) {
		s, rec, _ := newRFC1661Session(LCPStateOpened)
		events := make(chan AuthEvent, 16)
		s.authEventsOut = events
		frames := make(chan []byte)
		s.framesIn = frames
		stop, ended := make(chan struct{}), make(chan struct{})
		s.sessStop = stop
		authenticated := false
		go func() {
			defer close(ended)
			authenticated = s.runPAPAuthPhase()
		}()
		t.Cleanup(func() {
			close(stop)
			<-ended
		})
		deliver := func(frame []byte) {
			t.Helper()
			buf := getFrameBuf()
			n := copy(buf, frame)
			select {
			case frames <- buf[:n]:
			case <-ended:
				t.Fatalf("the authentication phase ended before it read % x", frame)
			case <-time.After(authProtocolTestBound):
				t.Fatalf("the session did not read % x", frame)
			}
		}

		deliver(papRequestUnder(0xC023, 0x53))
		var request EventAuthRequest
		select {
		case event := <-events:
			reported, ok := event.(EventAuthRequest)
			if !ok {
				t.Fatalf("first auth event %T, want EventAuthRequest", event)
			}
			request = reported
		case <-time.After(authProtocolTestBound):
			t.Fatal("the Authenticate-Request under Protocol 0xc023 started no authentication")
		}

		rejected := []uint16{0x80FD, 0xC022, 0xC123, 0xC222, 0xC323}
		deliver(papRequestUnder(rejected[0], 0x50))
		deliver(papRequestUnder(rejected[1], 0x54))
		deliver(papRequestUnder(rejected[2], 0x55))
		deliver(chapResponseUnder(rejected[3], 0x56, "low-octet-even"))
		deliver(chapResponseUnder(rejected[4], 0x57, "high-octet-odd"))
		deliver(papRequestUnder(0xC023, 0x58))
		deliver(chapResponseUnder(0xC223, 0x59, "compliant"))
		answerAuthRequestForTest(t, request, authResponseMsg{accept: true})
		select {
		case <-ended:
		case <-time.After(authProtocolTestBound):
			t.Fatal("the decision did not end the authentication phase")
		}
		if !authenticated {
			t.Fatal("the accepted Authenticate-Request did not authenticate")
		}

		// PAP and CHAP are dropped in silence here, so a value taken for either
		// shows as a missing Protocol-Reject.
		written := decodeFrames(t, rec)
		if len(written) != len(rejected)+1 {
			t.Fatalf("the session wrote %d frames, want %d Protocol-Rejects and the Authenticate-Ack: %+v", len(written), len(rejected), written)
		}
		requireProtocolRejects(t, rec, 0, rejected...)
		ack := written[len(rejected)]
		if ack.Proto != 0xC023 {
			t.Fatalf("the last frame is written under %#04x, want PAP", ack.Proto)
		}
		if ack.Pkt.Code != PAPAuthenticateAck {
			t.Fatalf("the last frame has Code %d, want Authenticate-Ack", ack.Pkt.Code)
		}
		if ack.Pkt.Identifier != 0x53 {
			t.Fatalf("the Authenticate-Ack has Identifier %#02x, want 0x53, the first request's", ack.Pkt.Identifier)
		}
	})
}
