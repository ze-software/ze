// Design: docs/architecture/l2tp/bng-5-pppoe.md -- RFC 1661 conformance coverage
// Related: rfc1661_clauses_test.go -- the receive side of the same requirement
//
// Reads the Protocol field of frames that the writers of session_run.go, pap.go,
// chap.go and ncp.go put on the channel. The PPPoE client has writers of its
// own: pppoeclient/rfc1661_protocol_values_test.go reads those.

package ppp

import (
	"net"
	"testing"
)

// requireProtocolValue fails unless got obeys both parity rules of RFC 1661
// Section 2 and is want, the value assigned to the protocol of packet. The
// parity rules come first, so a value that breaks one is reported as that.
func requireProtocolValue(t *testing.T, packet string, got, want uint16) {
	t.Helper()
	if got&0x0001 == 0 {
		t.Fatalf("%s written under Protocol %#04x, whose least significant octet is even", packet, got)
	}
	if got&0x0100 != 0 {
		t.Fatalf("%s written under Protocol %#04x, whose most significant octet is odd", packet, got)
	}
	if got != want {
		t.Fatalf("%s written under Protocol %#04x, want %#04x", packet, got, want)
	}
}

// requireRecordedProtocol checks that rec holds one frame for each entry of
// codes, in that order, and that each is written under Protocol want.
func requireRecordedProtocol(t *testing.T, rec *frameRecorder, packet string, want uint16, codes ...uint8) {
	t.Helper()
	frames := decodeFrames(t, rec)
	if len(frames) != len(codes) {
		t.Fatalf("%s: wrote %d frames, want %d", packet, len(frames), len(codes))
	}
	for i, code := range codes {
		requireProtocolValue(t, packet, frames[i].Proto, want)
		if frames[i].Pkt.Code != code {
			t.Fatalf("%s: frame %d has Code %d, want %d", packet, i, frames[i].Pkt.Code, code)
		}
	}
}

// TestRFC1661ServerWritesCompliantProtocolValues makes the session write at
// least one frame of each protocol it speaks and reads the Protocol field off
// the recorded octets. The expected values are literals, so a wrong constant in
// frame.go fails as a wrong argument at a call of WriteFrame does.
//
// The session writes no IPv4 or IPv6 packet, so neither value is here. The
// kernel, or VPP, writes the Protocol field of a packet it forwards. On a VPP
// PPPoE session Ze itself writes 0x0057, for Router Advertisements and DHCPv6
// replies: pppoe/dataplane/vpp/rfc1661_ipv6_protocol_test.go reads that value.
//
// VALIDATES: RFC 1661 Section 2, both parity rules on what the session sends.
// PREVENTS: a writer of pap.go, chap.go or ncp.go that puts an illegal Protocol
// on the wire while the LCP writers stay correct.
//
// RFC requirement: RFC1661-2-1 positive -- the LCP, IPCP and IPv6CP
// Configure-Request, both PAP Authenticate-Ack (the first answer and the answer
// to a repeated request), the CHAP-MD5 Challenge and the CHAP Success that the
// server session writes each carry a Protocol value whose least significant
// octet is odd and whose most significant octet is even.
func TestRFC1661ServerWritesCompliantProtocolValues(t *testing.T) {
	t.Run("LCP", func(t *testing.T) {
		s, rec, _ := newRFC1661Session(LCPStateReqSent)
		if !s.sendConfigureRequest() {
			t.Fatal("the LCP Configure-Request was not sent")
		}
		requireRecordedProtocol(t, rec, "LCP Configure-Request", 0xC021, LCPConfigureRequest)
	})

	t.Run("PAP", func(t *testing.T) {
		s, rec := authenticatedPAPSession(t, true, LCPStateOpened)
		if term := s.handleFrame(papAuthRequestFrame()); term {
			t.Fatal("a repeated Authenticate-Request ended the session")
		}
		requireRecordedProtocol(t, rec, "PAP Authenticate-Ack", 0xC023, PAPAuthenticateAck, PAPAuthenticateAck)
	})

	t.Run("CHAP", func(t *testing.T) {
		peerEnd, driverEnd := net.Pipe()
		defer closeConn(peerEnd)
		s, _ := newAuthTestSession(driverEnd)
		replyNextAuthRequest(t, s, authResponseMsg{accept: true})
		handlerDone := make(chan bool, 1)
		go func() { handlerDone <- s.runCHAPAuthPhase() }()

		proto, challenge := readPeerFrame(t, peerEnd)
		requireProtocolValue(t, "CHAP Challenge", proto, 0xC223)
		identifier, _ := challengeOf(t, challenge)
		writeCHAPMD5Response(t, peerEnd, identifier, 0x11)

		proto, success := readPeerFrame(t, peerEnd)
		requireProtocolValue(t, "CHAP Success", proto, 0xC223)
		if success[0] != CHAPCodeSuccess {
			t.Fatalf("CHAP reply has Code %d, want Success", success[0])
		}
		if !<-handlerDone {
			t.Fatal("the accepted CHAP login failed")
		}
	})

	t.Run("IPCP", func(t *testing.T) {
		s, rec, _ := newRFC1661Session(LCPStateOpened)
		s.localIPv4 = ipcpTestLocal
		if !s.sendNCPConfigureRequest(AddressFamilyIPv4) {
			t.Fatal("the IPCP Configure-Request was not sent")
		}
		requireRecordedProtocol(t, rec, "IPCP Configure-Request", 0x8021, LCPConfigureRequest)
	})

	t.Run("IPv6CP", func(t *testing.T) {
		s, rec, _ := newRFC1661Session(LCPStateOpened)
		if !s.sendNCPConfigureRequest(AddressFamilyIPv6) {
			t.Fatal("the IPv6CP Configure-Request was not sent")
		}
		requireRecordedProtocol(t, rec, "IPv6CP Configure-Request", 0x8057, LCPConfigureRequest)
	})
}
