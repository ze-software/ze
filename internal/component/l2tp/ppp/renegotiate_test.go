package ppp

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
)

// renegotiationSession builds a lifecycle session authenticating with method,
// with IPCP enabled when ipv4 is set and IPv6CP disabled.
func renegotiationSession(t *testing.T, method AuthMethod, ipv4 bool) (*pppSession, chan Event, chan AuthEvent, chan IPEvent, *fakeBackend) {
	t.Helper()
	s, _, events := newRFC1661Session(LCPStateInitial)
	s.configuredAuthMethod = method
	s.authTimeout = 20 * time.Second
	s.ipTimeout = 20 * time.Second
	s.echoInterval = time.Hour
	s.disableIPCP = !ipv4
	backend, ok := testHandleFor(s).backend.(*fakeBackend)
	if !ok {
		t.Fatalf("session backend is %T, want *fakeBackend", testHandleFor(s).backend)
	}
	auth := make(chan AuthEvent, 16)
	ips := make(chan IPEvent, 4)
	s.authEventsOut = auth
	s.ipEventsOut = ips
	return s, events, auth, ips, backend
}

// openRenegotiationLCP opens LCP and returns Ze's first Configure-Request.
func openRenegotiationLCP(t *testing.T, peer net.Conn) LCPPacket {
	t.Helper()
	request := readLifecyclePacket(t, peer, ProtoLCP, LCPConfigureRequest)
	writeLifecyclePacket(t, peer, ProtoLCP, LCPConfigureAck, request.Identifier, request.Data)
	writeLifecyclePacket(t, peer, ProtoLCP, LCPConfigureRequest, 0x31, nil)
	readLifecyclePacket(t, peer, ProtoLCP, LCPConfigureAck)
	return request
}

// authenticateRenegotiationSession completes the first authentication round
// as alice, consumes the round's success notice, and returns its CHAP
// Challenge (zero for no authentication). Draining the notice leaves the
// auth channel holding only what a later round emits.
func authenticateRenegotiationSession(t *testing.T, peer net.Conn, auth <-chan AuthEvent, method AuthMethod) LCPPacket {
	t.Helper()
	if method == AuthMethodNone {
		select {
		case ev := <-auth:
			req, ok := ev.(EventAuthRequest)
			if !ok {
				t.Fatalf("first auth event = %T, want EventAuthRequest", ev)
			}
			answerAuthRequestForTest(t, req, authResponseMsg{accept: true})
		case <-time.After(5 * time.Second):
			t.Fatal("no authentication request for the first round")
		}
		awaitRenegotiationAuthSuccess(t, auth)
		return LCPPacket{}
	}
	if method == AuthMethodPAP {
		authenticateRenegotiationPAP(t, peer, auth)
		awaitRenegotiationAuthSuccess(t, auth)
		return LCPPacket{}
	}
	challenge := readLifecyclePacket(t, peer, ProtoCHAP, CHAPCodeChallenge)
	answerLifecycleChallenge(t, peer, auth, method, challenge, true)
	awaitRenegotiationAuthSuccess(t, auth)
	return challenge
}

// authenticateRenegotiationPAP sends a PAP Authenticate-Request for alice, has
// the handler accept it and reads Ze's Authenticate-Ack. Ze writes nothing
// before a PAP request, so the test first waits for the session to block in
// its PAP phase: the request then reaches that phase rather than the frame
// dispatcher, which discards PAP outside it.
func authenticateRenegotiationPAP(t *testing.T, peer net.Conn, auth <-chan AuthEvent) {
	t.Helper()
	synctest.Wait()
	request := []byte{5, 'a', 'l', 'i', 'c', 'e', 6, 's', 'e', 'c', 'r', 'e', 't'}
	writeLifecyclePacket(t, peer, ProtoPAP, PAPAuthenticateRequest, 0x5a, request)
	select {
	case ev := <-auth:
		req, ok := ev.(EventAuthRequest)
		if !ok || req.Method != AuthMethodPAP {
			t.Fatalf("auth event = %+v, want a PAP EventAuthRequest", ev)
		}
		answerAuthRequestForTest(t, req, authResponseMsg{accept: true})
	case <-time.After(5 * time.Second):
		t.Fatal("authentication handler never received the PAP request")
	}
	readLifecyclePacket(t, peer, ProtoPAP, PAPAuthenticateAck)
}

// renegotiationAuthCases are the two methods whose renegotiation the
// authentication tests drive, with the Authentication-Protocol option data
// each one's first Configure-Request carries.
var renegotiationAuthCases = []struct {
	name   string
	method AuthMethod
	option []byte
}{
	{"chap-md5", AuthMethodCHAPMD5, []byte{0xc2, 0x23, chapAlgorithmMD5}},
	{"pap", AuthMethodPAP, []byte{0xc0, 0x23}},
}

// awaitRenegotiationAuthSuccess consumes the success notice an accepted
// round emits after its reply (eventAuthSuccess).
func awaitRenegotiationAuthSuccess(t *testing.T, auth <-chan AuthEvent) {
	t.Helper()
	select {
	case ev := <-auth:
		if _, ok := ev.(eventAuthSuccess); !ok {
			t.Fatalf("auth event after an accepted round = %T, want its success notice", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an accepted round emitted no success notice")
	}
}

// openRenegotiationIPCP answers the address request and opens IPCP on
// 192.0.2.1 / 192.0.2.2.
func openRenegotiationIPCP(t *testing.T, peer net.Conn, ips <-chan IPEvent) {
	t.Helper()
	request, _ := pendingLifecycleNCP(t, peer, ips, AddressFamilyIPv4)
	writeLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureAck, request.Identifier, request.Data)
}

// renegotiateLCP sends a peer Configure-Request on an Opened link, acks Ze's
// new Configure-Request, and returns it.
func renegotiateLCP(t *testing.T, peer net.Conn) LCPPacket {
	t.Helper()
	request := restartLifecycleLCP(t, peer)
	writeLifecyclePacket(t, peer, ProtoLCP, LCPConfigureAck, request.Identifier, request.Data)
	return request
}

// renegotiationEventsUntil returns the first event of type T and the events
// before it. A session-down before T fails the test unless T is that event.
func renegotiationEventsUntil[T Event](t *testing.T, events <-chan Event) (T, []Event) {
	t.Helper()
	var seen []Event
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-events:
			if want, ok := ev.(T); ok {
				return want, seen
			}
			if down, ok := ev.(EventSessionDown); ok {
				t.Fatalf("session went down: %+v", down)
			}
			seen = append(seen, ev)
		case <-deadline:
			var zero T
			t.Fatalf("no %T reached the transport; saw %+v", zero, seen)
			return zero, seen
		}
	}
}

// renegotiationAuthOption answers the Authentication-Protocol option data of
// an LCP Configure-Request, and false when it names none.
func renegotiationAuthOption(t *testing.T, request LCPPacket) ([]byte, bool) {
	t.Helper()
	opts, err := ParseLCPOptions(request.Data)
	if err != nil {
		t.Fatalf("parse Configure-Request options %x: %v", request.Data, err)
	}
	return lookupOption(opts, LCPOptAuthProto)
}

// readLCPUntil reads frames, skipping every other packet, until an LCP packet
// of code arrives.
func readLCPUntil(t *testing.T, peer net.Conn, code uint8) LCPPacket {
	t.Helper()
	buf := make([]byte, MaxFrameBufLen)
	for range 64 {
		if err := peer.SetReadDeadline(time.Now().Add(60 * time.Second)); err != nil {
			t.Fatal(err)
		}
		n, err := peer.Read(buf)
		if err != nil {
			t.Fatalf("reading for LCP code %d: %v", code, err)
		}
		proto, payload, _, err := ParseFrame(buf[:n])
		if err != nil {
			t.Fatal(err)
		}
		if proto != ProtoLCP {
			continue
		}
		pkt, err := ParseLCPPacket(payload)
		if err != nil {
			t.Fatal(err)
		}
		if pkt.Code == code {
			return pkt
		}
	}
	t.Fatalf("LCP code %d never arrived", code)
	return LCPPacket{}
}

// answerChallengeAs answers challenge with User-Name name, has the handler
// accept it, and reads Ze's reply, which must carry wantCode.
func answerChallengeAs(t *testing.T, peer net.Conn, auth <-chan AuthEvent, challenge LCPPacket, name string, wantCode uint8) {
	t.Helper()
	value := bytes.Repeat([]byte{0x33}, chapMD5DigestLen)
	data := append([]byte{byte(len(value))}, value...)
	data = append(data, name...)
	writeLifecyclePacket(t, peer, ProtoCHAP, CHAPCodeResponse, challenge.Identifier, data)
	select {
	case ev := <-auth:
		req, ok := ev.(EventAuthRequest)
		if !ok {
			t.Fatalf("auth event = %T, want EventAuthRequest", ev)
		}
		answerAuthRequestForTest(t, req, authResponseMsg{accept: true})
	case <-time.After(5 * time.Second):
		t.Fatal("authentication handler never received the response")
	}
	readLifecyclePacket(t, peer, ProtoCHAP, wantCode)
}

// VALIDATES: AC-6 -- a second entry into Opened of an established session
// emits EventSessionParamsChanged with the session's MTU, never a second
// EventSessionUp, and sends no EventLCPDown.
// PREVENTS: the transports re-running session activation on renegotiation.
//
// RFC requirement: RFC1661-4.3-1 positive -- a peer Configure-Request on the
// Opened link of an established session is answered at once with Ze's own
// Configure-Request and a Configure-Ack echoing its Identifier 0x42, and once
// the peer acks Ze's request the renegotiated session reports
// EventSessionParamsChanged with the MTU of its EventSessionUp and does not go
// down.
func TestRenegotiationEmitsParamsChangedNotSessionUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, events, auth, _, _ := renegotiationSession(t, AuthMethodNone, false)
		peer := runLifecycleSession(t, s)
		openRenegotiationLCP(t, peer)
		authenticateRenegotiationSession(t, peer, auth, AuthMethodNone)
		up, _ := renegotiationEventsUntil[EventSessionUp](t, events)

		renegotiateLCP(t, peer)
		changed, before := renegotiationEventsUntil[EventSessionParamsChanged](t, events)
		for _, ev := range before {
			switch ev.(type) {
			case EventSessionUp, EventLCPDown:
				t.Fatalf("renegotiation published %T", ev)
			}
		}
		if changed.MTU != up.MTU {
			t.Fatalf("EventSessionParamsChanged MTU = %d, want the session's %d", changed.MTU, up.MTU)
		}
		if changed.Control != up.Control {
			t.Fatal("EventSessionParamsChanged names another worker than EventSessionUp")
		}
		synctest.Wait()
		for len(events) > 0 {
			if ev, ok := (<-events).(EventSessionUp); ok {
				t.Fatalf("second EventSessionUp after renegotiation: %+v", ev)
			}
		}
	})
}

// VALIDATES: AC-17 -- the first Configure-Request of a CHAP-MD5 or a PAP
// session names its Authentication-Protocol, and Ze's renegotiated one on the
// established session names none (RFC 1661 Section 3.5).
// PREVENTS: an Access-Request per renegotiation (D-6).
//
// RFC requirement: RFC1334-2-1 positive -- a PAP session's first
// Configure-Request names PAP (c023), and the Configure-Request Ze sends when
// the established session renegotiates LCP names no Authentication-Protocol,
// so the renegotiated link asks for no PAP exchange; a CHAP-MD5 session's
// renegotiated request names none either.
//
// RFC requirement: RFC1661-3.5-1 negative -- an established CHAP-MD5 or PAP
// session without periodic re-authentication desires no further
// authentication, and the Configure-Request of its renegotiated Link
// Establishment carries no Authentication-Protocol option, while its first
// one named the configured protocol.
func TestRenegotiationConfigureRequestOmitsAuthProtocol(t *testing.T) {
	for _, tc := range renegotiationAuthCases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, events, auth, _, _ := renegotiationSession(t, tc.method, false)
				peer := runLifecycleSession(t, s)
				first := openRenegotiationLCP(t, peer)
				if data, ok := renegotiationAuthOption(t, first); !ok || !bytes.Equal(data, tc.option) {
					t.Fatalf("first Configure-Request Authentication-Protocol = %x (present %v), want %x", data, ok, tc.option)
				}
				authenticateRenegotiationSession(t, peer, auth, tc.method)
				renegotiationEventsUntil[EventSessionUp](t, events)

				renegotiated := renegotiateLCP(t, peer)
				if data, ok := renegotiationAuthOption(t, renegotiated); ok {
					t.Fatalf("renegotiated Configure-Request names Authentication-Protocol %x", data)
				}
				renegotiationEventsUntil[EventSessionParamsChanged](t, events)
			})
		})
	}
}

// VALIDATES: AC-17 -- the renegotiated EventLCPUp of an established CHAP
// session reports the method the session authenticated with, although its
// Configure-Request named none: the reactor shows that value as the session's
// auth-method, and the session keeps that admission.
// PREVENTS: `show l2tp session` reporting "none" for an authenticated
// subscriber after a renegotiation (EventLCPUp carrying configuredAuthMethod).
func TestRenegotiationLCPUpReportsAdmittedAuthMethod(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, events, auth, _, _ := renegotiationSession(t, AuthMethodCHAPMD5, false)
		peer := runLifecycleSession(t, s)
		openRenegotiationLCP(t, peer)
		authenticateRenegotiationSession(t, peer, auth, AuthMethodCHAPMD5)
		renegotiationEventsUntil[EventSessionUp](t, events)

		renegotiateLCP(t, peer)
		opened, _ := renegotiationEventsUntil[EventLCPUp](t, events)
		if opened.NegotiatedAuthMethod != AuthMethodCHAPMD5 {
			t.Fatalf("renegotiated EventLCPUp auth method = %s, want the admitted chap-md5", opened.NegotiatedAuthMethod)
		}
		renegotiationEventsUntil[EventSessionParamsChanged](t, events)
	})
}

// VALIDATES: AC-17 -- authentication runs once per logical session: the
// renegotiation of an established CHAP-MD5 or PAP session runs no
// authentication round and emits no EventAuthRequest. A CHAP Challenge would
// block the session on the pipe, and a PAP round would wait for a request the
// peer never sends, so EventSessionParamsChanged arriving proves neither ran.
// PREVENTS: a second RADIUS Access-Request on renegotiation (R-6).
//
// RFC requirement: RFC1334-2-1 positive -- after an established PAP session
// (and a CHAP-MD5 one) renegotiates LCP, EventSessionParamsChanged arrives
// with no authentication event emitted and no PAP request awaited, so no PAP
// exchange runs after the initial link establishment.
func TestRenegotiationDoesNotRerunAuth(t *testing.T) {
	for _, tc := range renegotiationAuthCases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, events, auth, _, _ := renegotiationSession(t, tc.method, false)
				peer := runLifecycleSession(t, s)
				openRenegotiationLCP(t, peer)
				authenticateRenegotiationSession(t, peer, auth, tc.method)
				renegotiationEventsUntil[EventSessionUp](t, events)

				renegotiateLCP(t, peer)
				renegotiationEventsUntil[EventSessionParamsChanged](t, events)
				synctest.Wait()
				if len(auth) != 0 {
					t.Fatalf("renegotiation emitted %d authentication events, want none", len(auth))
				}
			})
		})
	}
}

// VALIDATES: AC-17 survivor -- LCP leaving Opened during the first
// authentication of a CHAP-MD5 or PAP session keeps today's path:
// EventLCPDown, the same Authentication-Protocol requested again, a fresh
// authentication, then the one EventSessionUp.
// PREVENTS: the latch admitting a session that never authenticated.
//
// RFC requirement: RFC1334-2-1 negative -- an LCP renegotiation during a PAP
// session's first authentication, before the session was established, is
// still its initial link establishment: Ze's renegotiated Configure-Request
// names PAP (c023) again, a fresh PAP Authenticate-Request is accepted on the
// reopened link, and EventSessionUp follows EventLCPDown; a CHAP-MD5 session
// does the same with a fresh Challenge.
//
// RFC requirement: RFC1661-3.4-2 positive -- a Configure-Request received in
// the Authentication phase returns the link to Link Establishment: Ze answers
// with a new Configure-Request and a Configure-Ack, emits EventLCPDown, and
// runs a fresh authentication round once the peer has acked that request.
func TestRenegotiationBeforeEstablishmentRerunsAuth(t *testing.T) {
	for _, tc := range renegotiationAuthCases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				renegotiateBeforeEstablishment(t, tc.method, tc.option)
			})
		})
	}
}

// renegotiateBeforeEstablishment drives one TestRenegotiationBeforeEstablishmentRerunsAuth
// case: a renegotiation during the first authentication with method, whose
// Authentication-Protocol option data is option.
func renegotiateBeforeEstablishment(t *testing.T, method AuthMethod, option []byte) {
	t.Helper()
	s, events, auth, _, _ := renegotiationSession(t, method, false)
	peer := runLifecycleSession(t, s)
	openRenegotiationLCP(t, peer)
	if method == AuthMethodPAP {
		// Ze writes nothing in its PAP phase: wait until the session
		// blocks there for the peer's request.
		synctest.Wait()
	} else {
		readLifecyclePacket(t, peer, ProtoCHAP, CHAPCodeChallenge)
	}

	renegotiated := renegotiateLCP(t, peer)
	if data, ok := renegotiationAuthOption(t, renegotiated); !ok || !bytes.Equal(data, option) {
		t.Fatalf("renegotiation before establishment requested Authentication-Protocol %x (present %v), want %x", data, ok, option)
	}
	if method == AuthMethodPAP {
		authenticateRenegotiationPAP(t, peer, auth)
	} else {
		fresh := readLifecyclePacket(t, peer, ProtoCHAP, CHAPCodeChallenge)
		answerLifecycleChallenge(t, peer, auth, method, fresh, true)
	}
	_, before := renegotiationEventsUntil[EventSessionUp](t, events)
	lcpDown := false
	for _, ev := range before {
		if _, ok := ev.(EventLCPDown); ok {
			lcpDown = true
		}
		if _, ok := ev.(EventSessionParamsChanged); ok {
			t.Fatal("a session not yet established reported a parameter change")
		}
	}
	if !lcpDown {
		t.Fatal("LCP leaving Opened before establishment sent no EventLCPDown")
	}
}

// VALIDATES: AC-25 -- with reauthInterval set on a CHAP-MD5 session, Ze's
// renegotiated Configure-Request names CHAP-MD5, a fresh Challenge with a new
// Identifier runs before the NCP phase, and the session reports a parameter
// change rather than a second session-up.
// PREVENTS: one Configure-Request letting a peer escape re-authentication.
//
// RFC requirement: RFC1661-3.5-1 positive -- under periodic
// re-authentication an established CHAP-MD5 session desires that the peer
// authenticate again, so the Configure-Request of its renegotiated Link
// Establishment requests CHAP-MD5 (c22305), and a fresh Challenge follows once
// LCP reopens.
func TestRenegotiationUnderReauthKeepsAuthProtocol(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, events, auth, _, _ := renegotiationSession(t, AuthMethodCHAPMD5, false)
		s.reauthInterval = time.Hour
		peer := runLifecycleSession(t, s)
		openRenegotiationLCP(t, peer)
		initial := authenticateRenegotiationSession(t, peer, auth, AuthMethodCHAPMD5)
		renegotiationEventsUntil[EventSessionUp](t, events)

		renegotiated := renegotiateLCP(t, peer)
		if data, ok := renegotiationAuthOption(t, renegotiated); !ok || !bytes.Equal(data, []byte{0xc2, 0x23, chapAlgorithmMD5}) {
			t.Fatalf("renegotiated Authentication-Protocol = %x (present %v), want c22305", data, ok)
		}
		fresh := readLifecyclePacket(t, peer, ProtoCHAP, CHAPCodeChallenge)
		if fresh.Identifier == initial.Identifier {
			t.Fatal("the renegotiation round reused the initial Challenge Identifier")
		}
		answerLifecycleChallenge(t, peer, auth, AuthMethodCHAPMD5, fresh, true)
		_, before := renegotiationEventsUntil[EventSessionParamsChanged](t, events)
		for _, ev := range before {
			if _, ok := ev.(EventSessionUp); ok {
				t.Fatal("the renegotiation round published a second EventSessionUp")
			}
		}
	})
}

// VALIDATES: AC-25 survivor -- under periodic re-authentication a rejected
// renegotiation round, and a peer Nak or Reject of the Authentication-Protocol,
// end the session.
// PREVENTS: a renegotiated link carrying on unauthenticated.
func TestRenegotiationReauthRefusedEndsSession(t *testing.T) {
	for _, refusal := range []string{"rejected-round", "nak", "reject"} {
		t.Run(refusal, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, events, auth, _, _ := renegotiationSession(t, AuthMethodCHAPMD5, false)
				s.reauthInterval = time.Hour
				peer := runLifecycleSession(t, s)
				openRenegotiationLCP(t, peer)
				authenticateRenegotiationSession(t, peer, auth, AuthMethodCHAPMD5)
				renegotiationEventsUntil[EventSessionUp](t, events)

				if refusal == "rejected-round" {
					renegotiateLCP(t, peer)
					fresh := readLifecyclePacket(t, peer, ProtoCHAP, CHAPCodeChallenge)
					answerLifecycleChallenge(t, peer, auth, AuthMethodCHAPMD5, fresh, false)
					if down := awaitLifecycleDown(t, events); down.Cause != l2tpevents.TerminateCauseNASError {
						t.Fatalf("rejected round ended for cause %v, want NAS Error", down.Cause)
					}
					return
				}
				request := restartLifecycleLCP(t, peer)
				code := LCPConfigureNak
				option := authOption(authProtoPAP)
				if refusal == "reject" {
					code = LCPConfigureReject
					option = authOption(authProtoCHAP, chapAlgorithmMD5)
				}
				writeLifecyclePacket(t, peer, ProtoLCP, code, request.Identifier, optStream(option))
				terminate := readLCPUntil(t, peer, LCPTerminateRequest)
				writeLifecyclePacket(t, peer, ProtoLCP, LCPTerminateAck, terminate.Identifier, nil)
				if down := awaitLifecycleDown(t, events); down.Cause != l2tpevents.TerminateCauseNASRequest {
					t.Fatalf("refused Authentication-Protocol ended for cause %v, want NAS Request", down.Cause)
				}
			})
		})
	}
}

// VALIDATES: AC-26 -- a periodic round and a renegotiation round accepted for
// another User-Name end the session with a CHAP Failure; a periodic round for
// the same User-Name keeps it up.
// PREVENTS: an accepted name replacing the established subscriber (R-12).
func TestReauthRefusesIdentityChange(t *testing.T) {
	for _, round := range []string{"periodic-same", "periodic-other", "renegotiation-other"} {
		t.Run(round, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, events, auth, _, _ := renegotiationSession(t, AuthMethodCHAPMD5, false)
				s.reauthInterval = time.Second
				if round == "renegotiation-other" {
					s.reauthInterval = time.Hour
				}
				peer := runLifecycleSession(t, s)
				openRenegotiationLCP(t, peer)
				authenticateRenegotiationSession(t, peer, auth, AuthMethodCHAPMD5)
				renegotiationEventsUntil[EventSessionUp](t, events)
				if round == "renegotiation-other" {
					renegotiateLCP(t, peer)
				}
				challenge := readLifecyclePacket(t, peer, ProtoCHAP, CHAPCodeChallenge)
				if round == "periodic-same" {
					answerChallengeAs(t, peer, auth, challenge, "alice", CHAPCodeSuccess)
					// The session stays up: the next periodic round arrives.
					readLifecyclePacket(t, peer, ProtoCHAP, CHAPCodeChallenge)
					synctest.Wait()
					for len(events) > 0 {
						if down, ok := (<-events).(EventSessionDown); ok {
							t.Fatalf("same-name round ended the session: %+v", down)
						}
					}
					return
				}
				answerChallengeAs(t, peer, auth, challenge, "bob", CHAPCodeFailure)
				if down := awaitLifecycleDown(t, events); down.Cause != l2tpevents.TerminateCauseNASError {
					t.Fatalf("identity change ended for cause %v, want NAS Error", down.Cause)
				}
			})
		})
	}
}

// VALIDATES: AC-17, R-9, AC-6 -- an established session's renegotiation
// releases IPv4 on its network lifetime, restarts IPCP from Initial with no
// new address request, reassigns the kept addresses on the same lifetime and
// username, and programs pppN again (SetMTU, AddAddressP2P).
// PREVENTS: a second pool allocation, a new network lifetime, or a reopen
// that never reaches the dataplane (TestRenegotiationStillProgramsDataplane).
//
// RFC requirement: RFC1661-3.4-2 positive -- a Configure-Request received in
// the Network-Layer Protocol phase of an established session returns the link
// to Link Establishment: Ze answers with its new Configure-Request and a
// Configure-Ack, IPv4 is released on the session's network lifetime with no
// EventLCPDown, and IPCP starts again with Ze's own Configure-Request.
//
// RFC requirement: RFC1661-3.6-1 positive -- once the renegotiated LCP has
// reopened, IPv4 is configured again by IPCP: Ze sends an IPCP
// Configure-Request without asking the address handler again, acks the
// peer's IPCP Configure-Request, and on the peer's Configure-Ack reassigns
// 192.0.2.1/192.0.2.2 on the kept network lifetime.
func TestRenegotiationRestartsNCPOnKeptAddress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, events, auth, ips, backend := renegotiationSession(t, AuthMethodNone, true)
		peer := runLifecycleSession(t, s)
		openRenegotiationLCP(t, peer)
		authenticateRenegotiationSession(t, peer, auth, AuthMethodNone)
		openRenegotiationIPCP(t, peer, ips)
		first, _ := renegotiationEventsUntil[EventSessionIPAssigned](t, events)
		renegotiationEventsUntil[EventSessionUp](t, events)
		mtuCalls := len(backend.MTUCalls())

		renegotiateLCP(t, peer)
		released, before := renegotiationEventsUntil[EventSessionIPReleased](t, events)
		for _, ev := range before {
			if _, ok := ev.(EventLCPDown); ok {
				t.Fatal("renegotiation of an established session sent EventLCPDown")
			}
		}
		if released.Family != AddressFamilyIPv4 || released.NetworkLifetime != first.NetworkLifetime {
			t.Fatalf("release = %+v, want IPv4 on lifetime %v", released, first.NetworkLifetime)
		}
		request := readLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureRequest)
		if len(ips) != 0 {
			t.Fatal("renegotiated IPCP asked the address handler again")
		}
		peerData := []byte{IPCPOptIPAddress, 6, 192, 0, 2, 2}
		writeLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureRequest, 0x61, peerData)
		readLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureAck)
		writeLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureAck, request.Identifier, request.Data)

		again, _ := renegotiationEventsUntil[EventSessionIPAssigned](t, events)
		if again.NetworkLifetime != first.NetworkLifetime {
			t.Fatalf("reassignment lifetime = %v, want the kept %v", again.NetworkLifetime, first.NetworkLifetime)
		}
		if again.Local != netip.MustParseAddr("192.0.2.1") || again.Peer != netip.MustParseAddr("192.0.2.2") {
			t.Fatalf("reassignment = %v/%v, want the kept 192.0.2.1/192.0.2.2", again.Local, again.Peer)
		}
		if again.Username != first.Username {
			t.Fatalf("reassignment username = %q, want %q", again.Username, first.Username)
		}
		renegotiationEventsUntil[EventSessionParamsChanged](t, events)
		if calls := backend.P2PCalls(); len(calls) != 2 || calls[1].peer != "192.0.2.2/32" {
			t.Fatalf("AddAddressP2P calls = %+v, want the kept pair programmed again", calls)
		}
		if len(backend.MTUCalls()) <= mtuCalls {
			t.Fatal("renegotiation did not set the pppN MTU again")
		}
	})
}

// renegotiatedMRU is the MRU the peer's renegotiation Configure-Request asks
// for in TestRenegotiationStillProgramsDataplane: below the 1500 its first
// request left by omitting the option (RFC 1661 Section 6.1), and above the
// IPv4 minimum, so Ze acks it.
const renegotiatedMRU = 1400

// VALIDATES: AC-6 -- an established session whose peer renegotiates LCP with
// a smaller MRU (1400, where its first request named none and so meant 1500)
// reprograms pppN through activateNetwork: SetMTU runs again with 1400,
// EventSessionParamsChanged reports 1400, and AddAddressP2P programs the kept
// 192.0.2.1/192.0.2.2 pair again.
// PREVENTS: a renegotiation that reopens the session on the MTU of its first
// activation, or that reassigns the kept address without putting it back on
// pppN (A-3: PPP itself applies the parameters a renegotiation changes).
func TestRenegotiationStillProgramsDataplane(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, events, auth, ips, backend := renegotiationSession(t, AuthMethodNone, true)
		peer := runLifecycleSession(t, s)
		openRenegotiationLCP(t, peer)
		authenticateRenegotiationSession(t, peer, auth, AuthMethodNone)
		openRenegotiationIPCP(t, peer, ips)
		renegotiationEventsUntil[EventSessionIPAssigned](t, events)
		up, _ := renegotiationEventsUntil[EventSessionUp](t, events)
		if up.MTU != MaxFrameLen {
			t.Fatalf("first EventSessionUp MTU = %d, want the default %d", up.MTU, MaxFrameLen)
		}
		firstMTU := backend.MTUCalls()
		if len(firstMTU) != 1 || firstMTU[0].mtu != MaxFrameLen {
			t.Fatalf("SetMTU calls at first activation = %+v, want one of %d", firstMTU, MaxFrameLen)
		}

		mruOption := []byte{LCPOptMRU, 4, 0, 0}
		binary.BigEndian.PutUint16(mruOption[2:], renegotiatedMRU)
		writeLifecyclePacket(t, peer, ProtoLCP, LCPConfigureRequest, 0x42, mruOption)
		lcp := readLifecyclePacket(t, peer, ProtoLCP, LCPConfigureRequest)
		ack := readLifecyclePacket(t, peer, ProtoLCP, LCPConfigureAck)
		if ack.Identifier != 0x42 || !bytes.Equal(ack.Data, mruOption) {
			t.Fatalf("Configure-Ack = id %d data %x, want id 66 echoing MRU option %x", ack.Identifier, ack.Data, mruOption)
		}
		writeLifecyclePacket(t, peer, ProtoLCP, LCPConfigureAck, lcp.Identifier, lcp.Data)

		renegotiationEventsUntil[EventSessionIPReleased](t, events)
		request := readLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureRequest)
		peerData := []byte{IPCPOptIPAddress, 6, 192, 0, 2, 2}
		writeLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureRequest, 0x61, peerData)
		readLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureAck)
		writeLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureAck, request.Identifier, request.Data)
		renegotiationEventsUntil[EventSessionIPAssigned](t, events)

		changed, _ := renegotiationEventsUntil[EventSessionParamsChanged](t, events)
		if changed.MTU != renegotiatedMRU {
			t.Fatalf("EventSessionParamsChanged MTU = %d, want the renegotiated %d", changed.MTU, renegotiatedMRU)
		}
		mtus := backend.MTUCalls()
		if len(mtus) != 2 || mtus[1].mtu != renegotiatedMRU {
			t.Fatalf("SetMTU calls = %+v, want the renegotiated %d set on pppN after the first %d", mtus, renegotiatedMRU, MaxFrameLen)
		}
		if mtus[1].name != mtus[0].name {
			t.Fatalf("renegotiated SetMTU on %q, want the session's %q", mtus[1].name, mtus[0].name)
		}
		p2p := backend.P2PCalls()
		if len(p2p) != 2 {
			t.Fatalf("AddAddressP2P calls = %+v, want the kept pair programmed again", p2p)
		}
		if p2p[1] != p2p[0] || p2p[1].peer != "192.0.2.2/32" {
			t.Fatalf("renegotiated AddAddressP2P = %+v, want the first %+v on 192.0.2.2/32", p2p[1], p2p[0])
		}
	})
}

// VALIDATES: AC-17 survivor -- an established session whose renegotiated
// NCPs open nothing within the no-NCP bound sends an LCP Terminate-Request
// and ends with Idle Timeout, because the session was up.
// PREVENTS: a renegotiated session failing as a negotiation error.
func TestRenegotiationNCPFailureEndsIdleTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, events, auth, ips, _ := renegotiationSession(t, AuthMethodNone, true)
		// The no-NCP bound is the session's ipTimeout (noNCPTimeout).
		s.ipTimeout = 2 * time.Second
		peer := runLifecycleSession(t, s)
		openRenegotiationLCP(t, peer)
		authenticateRenegotiationSession(t, peer, auth, AuthMethodNone)
		openRenegotiationIPCP(t, peer, ips)
		renegotiationEventsUntil[EventSessionUp](t, events)

		renegotiateLCP(t, peer)
		terminate := readLCPUntil(t, peer, LCPTerminateRequest)
		writeLifecyclePacket(t, peer, ProtoLCP, LCPTerminateAck, terminate.Identifier, nil)
		down, _ := renegotiationEventsUntil[EventSessionDown](t, events)
		if down.Cause != l2tpevents.TerminateCauseIdleTimeout {
			t.Fatalf("renegotiated session with no NCP ended for cause %v, want Idle Timeout", down.Cause)
		}
	})
}

// renegotiateIntoLinkEstablishment establishes a session with no
// authentication and IPCP open on 192.0.2.1/192.0.2.2, then sends a peer
// Configure-Request on the Opened link and reads Ze's Configure-Request and
// Configure-Ack. LCP is left in Ack-Sent, so the link is back in Link
// Establishment until the peer acks the returned request.
func renegotiateIntoLinkEstablishment(t *testing.T) (net.Conn, chan Event, LCPPacket) {
	t.Helper()
	s, events, auth, ips, _ := renegotiationSession(t, AuthMethodNone, true)
	peer := runLifecycleSession(t, s)
	openRenegotiationLCP(t, peer)
	authenticateRenegotiationSession(t, peer, auth, AuthMethodNone)
	openRenegotiationIPCP(t, peer, ips)
	renegotiationEventsUntil[EventSessionUp](t, events)
	return peer, events, restartLifecycleLCP(t, peer)
}

// writeLifecycleFrame writes one PPP frame of proto carrying info.
func writeLifecycleFrame(t *testing.T, peer net.Conn, proto uint16, info []byte) {
	t.Helper()
	frame := make([]byte, MaxFrameBufLen)
	n := WriteFrame(frame, 0, proto, info)
	if err := peer.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := peer.Write(frame[:n]); err != nil {
		t.Fatalf("writing protocol %#x: %v", proto, err)
	}
}

// writeRenegotiationNonLCPFrames writes one frame of every protocol class the
// frame dispatcher handles other than LCP: IPCP and IPv6CP Configure-Requests,
// an IPv4 and an IPv6 datagram, a CHAP Response, a PAP Authenticate-Request,
// and a CCP Configure-Request, CCP being a protocol Ze does not support.
func writeRenegotiationNonLCPFrames(t *testing.T, peer net.Conn) {
	t.Helper()
	writeLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureRequest, 0x62, []byte{IPCPOptIPAddress, 6, 192, 0, 2, 2})
	writeLifecyclePacket(t, peer, ProtoIPv6CP, LCPConfigureRequest, 0x63, nil)
	writeLifecycleFrame(t, peer, ProtoIPv4, bytes.Repeat([]byte{0x45}, 40))
	writeLifecycleFrame(t, peer, ProtoIPv6, bytes.Repeat([]byte{0x60}, 40))
	response := append([]byte{chapMD5DigestLen}, bytes.Repeat([]byte{0x33}, chapMD5DigestLen)...)
	writeLifecyclePacket(t, peer, ProtoCHAP, CHAPCodeResponse, 0x64, append(response, "alice"...))
	writeLifecyclePacket(t, peer, ProtoPAP, PAPAuthenticateRequest, 0x65, []byte{5, 'a', 'l', 'i', 'c', 'e', 6, 's', 'e', 'c', 'r', 'e', 't'})
	writeLifecyclePacket(t, peer, ProtoCCP, LCPConfigureRequest, 0x66, nil)
}

// VALIDATES: RFC 1661 Section 3.4 on a renegotiation -- while an established
// session's renegotiated LCP is in Ack-Sent, Ze answers none of the non-LCP
// frames writeRenegotiationNonLCPFrames sends: once the peer acks Ze's
// Configure-Request, the first frame Ze writes is its own IPCP
// Configure-Request, and IPCP then reopens on the kept addresses with the
// session up.
// PREVENTS: an early NCP packet, an authentication packet or an unsupported
// protocol being answered before LCP reopens.
//
// RFC requirement: RFC1661-3.4-1 positive -- an IPCP and an IPv6CP
// Configure-Request, an IPv4 and an IPv6 datagram, a CHAP Response, a PAP
// Authenticate-Request and a CCP Configure-Request received while the
// renegotiated LCP is in Ack-Sent draw no reply: after the peer's
// Configure-Ack the first frame Ze writes is its own IPCP Configure-Request,
// and the session reaches EventSessionParamsChanged without going down.
func TestRenegotiationDiscardsNonLCPPackets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		peer, events, request := renegotiateIntoLinkEstablishment(t)
		writeRenegotiationNonLCPFrames(t, peer)
		writeLifecyclePacket(t, peer, ProtoLCP, LCPConfigureAck, request.Identifier, request.Data)

		ipcp := readLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureRequest)
		writeLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureRequest, 0x61, []byte{IPCPOptIPAddress, 6, 192, 0, 2, 2})
		readLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureAck)
		writeLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureAck, ipcp.Identifier, ipcp.Data)
		renegotiationEventsUntil[EventSessionParamsChanged](t, events)
	})
}

// VALIDATES: the discard of RFC 1661 Section 3.4 is bound to Link
// Establishment -- once the renegotiated LCP is Opened again, the CCP
// Configure-Request TestRenegotiationDiscardsNonLCPPackets sends unanswered
// draws an LCP Protocol-Reject naming 0x80fd.
// PREVENTS: a discard that keeps dropping a protocol after LCP reopens.
//
// RFC requirement: RFC1661-3.4-1 negative -- outside Link Establishment a
// non-LCP packet is not discarded: after the renegotiated LCP reopens and
// IPCP has sent its Configure-Request, a CCP Configure-Request is answered
// with an LCP Protocol-Reject whose Rejected-Protocol is 0x80fd.
func TestRenegotiationReopenedLinkRejectsUnsupportedProtocol(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		peer, _, request := renegotiateIntoLinkEstablishment(t)
		writeLifecyclePacket(t, peer, ProtoLCP, LCPConfigureAck, request.Identifier, request.Data)
		readLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureRequest)

		writeLifecyclePacket(t, peer, ProtoCCP, LCPConfigureRequest, 0x66, nil)
		reject := readLCPUntil(t, peer, LCPProtocolReject)
		if len(reject.Data) < 2 || binary.BigEndian.Uint16(reject.Data[:2]) != ProtoCCP {
			t.Fatalf("Protocol-Reject data = %x, want Rejected-Protocol 80fd", reject.Data)
		}
	})
}

// peerSelectionRecorder records the reservations a peer-negotiated
// (0xFFFFFFFF) session admits and releases. Safe for concurrent use: the
// session goroutine calls it while the test reads it.
type peerSelectionRecorder struct {
	mu       sync.Mutex
	admitted []netip.Addr
	releases int
}

func (r *peerSelectionRecorder) admit(addr netip.Addr) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.admitted = append(r.admitted, addr)
	return true
}

func (r *peerSelectionRecorder) release() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.releases++
}

func (r *peerSelectionRecorder) snapshot() ([]netip.Addr, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.admitted), r.releases
}

// openPeerSelectedIPCP acks Ze's IPCP Configure-Request, proposes chosen as
// the peer's own address, reads Ze's Configure-Ack and returns the
// assignment that follows.
func openPeerSelectedIPCP(t *testing.T, peer net.Conn, events <-chan Event, chosen netip.Addr) EventSessionIPAssigned {
	t.Helper()
	request := readLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureRequest)
	writeLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureAck, request.Identifier, request.Data)
	octets := chosen.As4()
	writeLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureRequest, 0x61, append([]byte{IPCPOptIPAddress, 6}, octets[:]...))
	readLifecyclePacket(t, peer, ProtoIPCP, LCPConfigureAck)
	assigned, _ := renegotiationEventsUntil[EventSessionIPAssigned](t, events)
	return assigned
}

// VALIDATES: AC-6 survivor -- a peer-negotiated (0xFFFFFFFF) session whose
// peer proposes another usable address when IPCP reopens after an LCP
// renegotiation gets that address admitted and reassigned on the kept network
// lifetime and programmed on pppN, replacing the reservation as an Opened
// IPCP renegotiation does: no reservation is released while the session
// lives.
// PREVENTS: a renegotiated peer-negotiated session refused its new address,
// or one that drops its reservation and takes a new network lifetime.
func TestRenegotiationPeerNegotiatedAddressChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, events, auth, ips, backend := renegotiationSession(t, AuthMethodNone, true)
		recorder := &peerSelectionRecorder{}
		peer := runLifecycleSession(t, s)
		openRenegotiationLCP(t, peer)
		authenticateRenegotiationSession(t, peer, auth, AuthMethodNone)
		select {
		case ev := <-ips:
			req, ok := ev.(EventIPRequest)
			if !ok || req.Family != AddressFamilyIPv4 {
				t.Fatalf("address request = %+v, want IPv4", ev)
			}
			answerIPRequestForTest(t, req, ipResponseMsg{
				accept: true, family: AddressFamilyIPv4,
				local: netip.MustParseAddr("192.0.2.1"), peerNegotiated: true,
				checkPeerIPv4:   func(netip.Addr) bool { return true },
				admitPeerIPv4:   recorder.admit,
				releasePeerIPv4: recorder.release,
			})
		case <-time.After(5 * time.Second):
			t.Fatal("IPCP never requested an address")
		}
		initial := netip.MustParseAddr("192.0.2.50")
		first := openPeerSelectedIPCP(t, peer, events, initial)
		if first.Peer != initial {
			t.Fatalf("first assignment peer = %v, want the peer's %v", first.Peer, initial)
		}
		renegotiationEventsUntil[EventSessionUp](t, events)

		renegotiateLCP(t, peer)
		renegotiationEventsUntil[EventSessionIPReleased](t, events)
		chosen := netip.MustParseAddr("192.0.2.60")
		again := openPeerSelectedIPCP(t, peer, events, chosen)
		if again.Peer != chosen {
			t.Fatalf("reassignment peer = %v, want the newly proposed %v", again.Peer, chosen)
		}
		if again.NetworkLifetime != first.NetworkLifetime {
			t.Fatalf("reassignment lifetime = %v, want the kept %v", again.NetworkLifetime, first.NetworkLifetime)
		}
		renegotiationEventsUntil[EventSessionParamsChanged](t, events)
		admitted, releases := recorder.snapshot()
		if !slices.Equal(admitted, []netip.Addr{initial, chosen}) {
			t.Fatalf("admitted reservations = %v, want %v then %v", admitted, initial, chosen)
		}
		if releases != 0 {
			t.Fatalf("the live session released its reservation %d times, want none", releases)
		}
		calls := backend.P2PCalls()
		if len(calls) != 2 || calls[1].peer != "192.0.2.60/32" {
			t.Fatalf("AddAddressP2P calls = %+v, want the new peer address programmed", calls)
		}
	})
}

// renegotiateCounterReceiptLCP sends a peer Configure-Request on the
// established counter-receipt session, waits for the IPv4 release on the kept
// network lifetime, and reads Ze's Configure-Request and Configure-Ack,
// leaving Ze's request unanswered.
func renegotiateCounterReceiptLCP(t *testing.T, fixture *counterReceiptFixture) LCPPacket {
	t.Helper()
	options := buildOptionStream([]LCPOption{mruOpt(1500), magicOpt(proxyTransmitPeerMagic)})
	writeLifecyclePacket(t, fixture.peer, ProtoLCP, LCPConfigureRequest, 0x52, options)
	released, _ := renegotiationEventsUntil[EventSessionIPReleased](t, fixture.driver.EventsOut())
	if released.NetworkLifetime != fixture.assignment.NetworkLifetime {
		t.Fatalf("release lifetime = %v, want the kept %v", released.NetworkLifetime, fixture.assignment.NetworkLifetime)
	}
	request := readLifecyclePacket(t, fixture.peer, ProtoLCP, LCPConfigureRequest)
	readLifecyclePacket(t, fixture.peer, ProtoLCP, LCPConfigureAck)
	return request
}

// VALIDATES: R-16, AC-24 -- an established session's LCP renegotiation
// leaves its network counter receipt open: no terminal read happens then, the
// reassignment carries the original baseline on the same network lifetime,
// and the terminal sample read when the session ends measures the whole
// lifetime from that baseline, the renegotiation's both sides included.
// PREVENTS: a renegotiation finishing the receipt, so the Stop reports only
// the traffic before it.
func TestRenegotiationKeepsCounterReceiptOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		owner := &counterReceiptOwner{}
		fixture := admitCounterReceipt(t, nil, 231, owner)
		fixture.assignment.Acknowledge()
		awaitLifecycleUp(t, fixture.driver.EventsOut())

		request := renegotiateCounterReceiptLCP(t, &fixture)
		synctest.Wait()
		if _, ready := fixture.receipt.TerminalSnapshot(); ready {
			t.Fatal("the renegotiation finished the network's counter receipt")
		}
		if reads := owner.reads.Load(); reads != 1 {
			t.Fatalf("counter reads after the renegotiation = %d, want only the baseline", reads)
		}
		writeLifecyclePacket(t, fixture.peer, ProtoLCP, LCPConfigureAck, request.Identifier, request.Data)
		renegotiationEventsUntil[EventLCPUp](t, fixture.driver.EventsOut())
		ipcp := readLifecyclePacket(t, fixture.peer, ProtoIPCP, LCPConfigureRequest)
		writeLifecyclePacket(t, fixture.peer, ProtoIPCP, LCPConfigureRequest, 0x62, []byte{IPCPOptIPAddress, 6, 192, 0, 2, 2})
		readLifecyclePacket(t, fixture.peer, ProtoIPCP, LCPConfigureAck)
		writeLifecyclePacket(t, fixture.peer, ProtoIPCP, LCPConfigureAck, ipcp.Identifier, ipcp.Data)
		again, _ := renegotiationEventsUntil[EventSessionIPAssigned](t, fixture.driver.EventsOut())
		if again.NetworkLifetime != fixture.assignment.NetworkLifetime {
			t.Fatalf("reassignment lifetime = %v, want the kept %v", again.NetworkLifetime, fixture.assignment.NetworkLifetime)
		}
		baseline, err := again.BaselineCounters.Counters()
		if err != nil {
			t.Fatal(err)
		}
		if baseline != (l2tpevents.TrafficTotals{RxBytes: 100, TxBytes: 300, RxPackets: 7, TxPackets: 11}) {
			t.Fatalf("reassignment baseline = %+v, want the network's original one", baseline)
		}
		again.Acknowledge()
		renegotiationEventsUntil[EventSessionParamsChanged](t, fixture.driver.EventsOut())
		if _, ready := fixture.receipt.TerminalSnapshot(); ready {
			t.Fatal("the reopened network's counter receipt is already finished")
		}
		if !fixture.assignment.Control.Cancel() {
			t.Fatal("original cancellation failed")
		}
		requireReceiptTotals(t, fixture.receipt)
	})
}

// VALIDATES: the session ending while its LCP renegotiation keeps the
// channel disconnected ends the network with no second Disconnect: the
// renegotiation's disconnect was that epoch's one, and the terminal sample is
// still measured.
// PREVENTS: a second PPPIOCDISCONN-equivalent call on a detached owner, which
// a backend answering an error would turn into unavailable Stop counters.
func TestRenegotiationEndedBeforeReopenDisconnectsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		owner := &counterReceiptOwner{}
		fixture := admitCounterReceipt(t, nil, 232, owner)
		fixture.assignment.Acknowledge()
		awaitLifecycleUp(t, fixture.driver.EventsOut())

		renegotiateCounterReceiptLCP(t, &fixture)
		synctest.Wait()
		if got := owner.disconnects.Load(); got != 1 {
			t.Fatalf("renegotiation Disconnect calls = %d, want one", got)
		}
		if !fixture.assignment.Control.Cancel() {
			t.Fatal("original cancellation failed")
		}
		requireReceiptTotals(t, fixture.receipt)
		if got := owner.disconnects.Load(); got != 1 {
			t.Fatalf("session ended mid-renegotiation: Disconnect calls = %d, want one", got)
		}
	})
}

// renegotiateAdmittedL2TPSession establishes an L2TP-birth session whose
// first round assigned an accounting-claimed admission binding, checks its
// channel forwards, renegotiates LCP, reopens IPCP on the kept addresses and
// returns the admission receipt, the first assignment and the reassignment,
// the last unacknowledged.
func renegotiateAdmittedL2TPSession(t *testing.T) (*l2tpBirthProducerSession, AuthAdmissionReceipt, EventSessionIPAssigned, EventSessionIPAssigned) {
	t.Helper()
	session, request := startAuthAdmissionDriver(t)
	approval, err := request.ClaimAccountingAssignment()
	if err != nil {
		t.Fatal(err)
	}
	receipt := request.AccountingAdmission()
	acceptAuthAdmissionRequest(t, session, request)
	first := prepareAuthAdmissionIPCP(t, session)
	if !approval.Approve(first.Birth, first.NetworkLifetime) {
		t.Fatal("the accounting owner could not approve the first assignment")
	}
	first.Acknowledge()
	session.requireUp(t)
	if !session.channelConnected(t) {
		t.Fatal("the established session's channel is not connected")
	}

	options := buildOptionStream([]LCPOption{mruOpt(1500), magicOpt(proxyTransmitPeerMagic)})
	writeLifecyclePacket(t, session.peer, ProtoLCP, LCPConfigureRequest, 0x53, options)
	released, _ := renegotiationEventsUntil[EventSessionIPReleased](t, session.driver.EventsOut())
	if released.Birth != session.birth || released.NetworkLifetime != first.NetworkLifetime {
		t.Fatalf("release = %+v, want IPv4 of birth %v on lifetime %v", released, session.birth, first.NetworkLifetime)
	}
	lcp := readLifecyclePacket(t, session.peer, ProtoLCP, LCPConfigureRequest)
	readLifecyclePacket(t, session.peer, ProtoLCP, LCPConfigureAck)
	writeLifecyclePacket(t, session.peer, ProtoLCP, LCPConfigureAck, lcp.Identifier, lcp.Data)
	renegotiationEventsUntil[EventLCPUp](t, session.driver.EventsOut())
	exchange := &ncpTestDriver{driver: session.driver, peer: session.peer}
	exchange.completeIPCP(t)
	again, _ := renegotiationEventsUntil[EventSessionIPAssigned](t, session.driver.EventsOut())
	select {
	case event := <-session.driver.AuthEventsOut():
		t.Fatalf("the renegotiation authenticated again: %T", event)
	case event := <-session.driver.IPEventsOut():
		t.Fatalf("the renegotiation asked for a new address: %T", event)
	default:
	}
	return session, receipt, first, again
}

// VALIDATES: R-9, A-6 -- an L2TP session's renegotiated IPCP reopens through
// the admission binding its first round assigned: the reassignment keeps the
// birth, the worker and the network lifetime, the transport acknowledgement
// alone completes it (the accounting owner is asked for no new approval), the
// session reports a parameter change, and the binding still resolves to the
// first assignment's network.
// PREVENTS: the reopen refused with ErrRequestExpired, held for an approval
// nobody gives, or started on a new network lifetime.
func TestRenegotiationReopensL2TPAdmissionOnKeptBinding(t *testing.T) {
	session, receipt, first, again := renegotiateAdmittedL2TPSession(t)
	if again.Birth != session.birth || again.Control != session.control {
		t.Fatal("the reassignment changed the original birth or worker")
	}
	if again.NetworkLifetime != first.NetworkLifetime {
		t.Fatalf("reassignment lifetime = %v, want the kept %v", again.NetworkLifetime, first.NetworkLifetime)
	}
	again.Acknowledge()
	changed, _ := renegotiationEventsUntil[EventSessionParamsChanged](t, session.driver.EventsOut())
	if changed.Birth != session.birth || changed.Control != session.control {
		t.Fatal("the parameter change changed the original birth or worker")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	assigned, err := receipt.Assignment(ctx)
	if err != nil {
		t.Fatalf("the kept admission binding no longer resolves: %v", err)
	}
	if assigned.NetworkLifetime != first.NetworkLifetime {
		t.Fatalf("admission resolves lifetime %v, want the first %v", assigned.NetworkLifetime, first.NetworkLifetime)
	}
	// The renegotiation acknowledged the peer's new Magic-Number, so the
	// live link answers an Echo-Request carrying that value (RFC 1661
	// Section 5.8); handleLCPPacket discards one carrying the proxy
	// lifetime's 0xCAFEBABE, which is no longer the peer's.
	assertProxyTransmitEcho(t, &ncpTestDriver{peer: session.peer}, proxyTransmitPeerMagic)
}

// VALIDATES: AC-17 -- a renegotiated family's forwarding resumes only once
// the transport acknowledged its reassignment: while the reassignment waits,
// the channel the renegotiation disconnected stays disconnected, and the
// acknowledgement connects it before the parameter change is published.
// PREVENTS: the reopen forwarding traffic for an address the transport has
// not yet published.
func TestRenegotiationForwardingWaitsForAcknowledgement(t *testing.T) {
	session, _, _, again := renegotiateAdmittedL2TPSession(t)
	if session.channelConnected(t) {
		t.Fatal("the renegotiated channel forwards before the transport acknowledged its reassignment")
	}
	again.Acknowledge()
	renegotiationEventsUntil[EventSessionParamsChanged](t, session.driver.EventsOut())
	if !session.channelConnected(t) {
		t.Fatal("the acknowledged reassignment did not connect the channel")
	}
}

// VALIDATES: AC-17, R-8 -- an established L2TP session's LCP renegotiation
// withdraws its Framed-Routes newest first with the IPv4 release on the kept
// network lifetime, sends no LCP-down, and installs the same routes again
// through its interface once IPCP reopens and the reassignment, which still
// carries the admitted profile, is acknowledged.
// PREVENTS: Framed-Routes lost for the rest of the session after a
// renegotiation, or kept in the kernel while the family is down.
func TestRenegotiationReinstallsFramedRoutes(t *testing.T) {
	backend := &fakeBackend{requireAdminUp: true}
	driver := NewProductionDriver(discardLogger())
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	start, peer := framedRouteLeaseStart(t, 34, backend)
	t.Cleanup(func() { closeConn(peer); driver.Stop() })
	driver.SessionsIn() <- start
	openLifecycleLCP(t, peer)
	request := readFramedRouteAuthRequest(t, driver, peer)
	if err := request.StageFramedRoutes(framedRouteProfile); err != nil {
		t.Fatal(err)
	}
	first := awaitFramedRouteAssignment(t, driver, peer, request)
	first.Acknowledge()
	awaitLifecycleUp(t, driver.EventsOut())

	writeLifecyclePacket(t, peer, ProtoLCP, LCPConfigureRequest, 0x43, nil)
	released, before := renegotiationEventsUntil[EventSessionIPReleased](t, driver.EventsOut())
	for _, ev := range before {
		if _, ok := ev.(EventLCPDown); ok {
			t.Fatal("renegotiation of an established session sent EventLCPDown")
		}
	}
	if released.NetworkLifetime != first.NetworkLifetime {
		t.Fatalf("release lifetime = %v, want the kept %v", released.NetworkLifetime, first.NetworkLifetime)
	}
	newestFirst := []routeCall{framedRouteWant[1], framedRouteWant[0]}
	if got := backend.RouteRemoveCalls(); !slices.Equal(got, newestFirst) {
		t.Fatalf("routes withdrawn with the release = %+v, want newest first %+v", got, newestFirst)
	}
	lcp := readLifecyclePacket(t, peer, ProtoLCP, LCPConfigureRequest)
	readLifecyclePacket(t, peer, ProtoLCP, LCPConfigureAck)
	writeLifecyclePacket(t, peer, ProtoLCP, LCPConfigureAck, lcp.Identifier, lcp.Data)
	renegotiationEventsUntil[EventLCPUp](t, driver.EventsOut())
	exchange := &ncpTestDriver{driver: driver, peer: peer}
	exchange.completeIPCP(t)
	again, _ := renegotiationEventsUntil[EventSessionIPAssigned](t, driver.EventsOut())
	if !slices.Equal(again.FramedRoutes, framedRouteProfile) {
		t.Errorf("reassignment routes = %+v, want the admitted profile", again.FramedRoutes)
	}
	if got := backend.RouteAddCalls(); !slices.Equal(got, framedRouteWant) {
		t.Fatalf("routes added before the reassignment was acknowledged = %+v, want only the first installation", got)
	}
	again.Acknowledge()
	renegotiationEventsUntil[EventSessionParamsChanged](t, driver.EventsOut())
	want := slices.Concat(framedRouteWant, framedRouteWant)
	if got := backend.RouteAddCalls(); !slices.Equal(got, want) {
		t.Fatalf("routes after the reopen = %+v, want the profile installed again %+v", got, want)
	}
}
