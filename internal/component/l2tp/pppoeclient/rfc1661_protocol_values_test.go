// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the packets the client sends.
// Related: session.go -- the LCP, PAP, CHAP and IPCP writers under test.
// Related: ipv6cp_client.go -- the IPv6CP writer under test.
// RFC 1661 Section 2 -- see standards/rfc/short/rfc1661.md.

package pppoeclient

import (
	"encoding/binary"
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// requireOneProtocolFrame checks that the client wrote one frame, that its
// Protocol field obeys both parity rules of RFC 1661 Section 2, and that it is
// packet: Protocol want, Code code. The parity rules come first, so a value
// that breaks one is reported as that.
func requireOneProtocolFrame(t *testing.T, frames [][]byte, packet string, want uint16, code uint8) {
	t.Helper()
	if len(frames) != 1 {
		t.Fatalf("%s: the client wrote %d frames, want 1", packet, len(frames))
	}
	if len(frames[0]) < 3 {
		t.Fatalf("%s: short frame % x", packet, frames[0])
	}
	got := binary.BigEndian.Uint16(frames[0])
	if got&0x0001 == 0 {
		t.Fatalf("%s written under Protocol %#04x, whose least significant octet is even", packet, got)
	}
	if got&0x0100 != 0 {
		t.Fatalf("%s written under Protocol %#04x, whose most significant octet is odd", packet, got)
	}
	if got != want {
		t.Fatalf("%s written under Protocol %#04x, want %#04x", packet, got, want)
	}
	if frames[0][2] != code {
		t.Fatalf("%s has Code %d, want %d", packet, frames[0][2], code)
	}
}

// TestRFC1661ClientWritesCompliantProtocolValues makes the PPPoE client write
// one frame of each protocol it speaks and reads the Protocol field off the
// recorded octets. The expected values are literals, so a wrong constant in
// ppp/frame.go fails as a wrong argument at a call of WriteFrame does.
//
// The client attaches its session to a PPP unit of the Linux kernel and has no
// VPP dataplane. The kernel writes the Protocol field of IPv4 and IPv6 packets
// there, so the client transmits neither value. The PPPoE server differs on VPP:
// pppoe/dataplane/vpp/rfc1661_ipv6_protocol_test.go reads the 0x0057 it writes.
//
// VALIDATES: RFC 1661 Section 2, both parity rules on what the client sends.
// PREVENTS: a client writer that puts an illegal Protocol on the wire while
// the writers of the ppp package stay correct.
//
// RFC requirement: RFC1661-2-1 positive -- the LCP, IPCP and IPv6CP
// Configure-Request, the PAP Authenticate-Request and the CHAP Response that
// the PPPoE client writes each carry a Protocol value whose least significant
// octet is odd and whose most significant octet is even.
func TestRFC1661ClientWritesCompliantProtocolValues(t *testing.T) {
	logger := slogutil.DiscardLogger()

	// authenticate runs the client's authentication phase over the frames the
	// access concentrator sends, and returns what the client wrote.
	authenticate := func(t *testing.T, proto uint16, server ...readFrame) [][]byte {
		t.Helper()
		w := &recordingRWC{}
		frames := make(chan readFrame, len(server))
		for _, frame := range server {
			frames <- frame
		}
		buf := make([]byte, ppp.MaxFrameBufLen)
		cfg := sessionConfig{username: "alice", password: "secret"}
		if err := runClientAuth(w, testFrameReader(t, frames, nil), buf, lcpResult{authProto: proto}, cfg,
			0x01020304, make(chan struct{}), logger, new(uint8)); err != nil {
			t.Fatalf("authentication failed: %v", err)
		}
		return w.snapshot()
	}

	t.Run("LCP", func(t *testing.T) {
		w := &frameLog{}
		if _, err := sendLCPConfigRequest(w, make([]byte, ppp.MaxFrameBufLen), 1, 1492, 0x01020304, logger); err != nil {
			t.Fatal(err)
		}
		requireOneProtocolFrame(t, w.snapshot(), "LCP Configure-Request", 0xC021, ppp.LCPConfigureRequest)
	})

	t.Run("PAP", func(t *testing.T) {
		written := authenticate(t, ppp.ProtoPAP,
			readFrame{data: papReplyFrame(t, ppp.PAPAuthenticateAck, 1, "")})
		requireOneProtocolFrame(t, written, "PAP Authenticate-Request", 0xC023, ppp.PAPAuthenticateRequest)
	})

	t.Run("CHAP", func(t *testing.T) {
		written := authenticate(t, ppp.ProtoCHAP,
			chapChallengeFrame(42, []byte{4, 1, 2, 3, 4}),
			readFrame{data: chapReplyFrame(t, ppp.CHAPCodeSuccess, 42, "")})
		requireOneProtocolFrame(t, written, "CHAP Response", 0xC223, ppp.CHAPCodeResponse)
	})

	t.Run("IPCP", func(t *testing.T) {
		w := &frameLog{}
		if _, err := sendIPCPRequest(w, make([]byte, ppp.MaxFrameBufLen), 1, ipcpInitialRequest()); err != nil {
			t.Fatal(err)
		}
		requireOneProtocolFrame(t, w.snapshot(), "IPCP Configure-Request", 0x8021, ppp.LCPConfigureRequest)
	})

	t.Run("IPv6CP", func(t *testing.T) {
		_, w, _ := startedIPv6CP(t)
		requireOneProtocolFrame(t, w.frames, "IPv6CP Configure-Request", 0x8057, ppp.LCPConfigureRequest)
	})
}
