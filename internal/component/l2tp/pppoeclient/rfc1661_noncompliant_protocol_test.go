// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the packets the client reads.
// Related: session.go -- negotiateLCP, runClientAuth and runIPCP, three of the receive loops.
// Related: network_phase.go -- keepaliveLoop; lcp_opened.go -- receiveStopping.
// Related: rfc1661_protocol_values_test.go -- the send side of the same requirement.
// RFC 1661 Section 2 -- see standards/rfc/short/rfc1661.md.
//
// Each receive loop of the client reads the Protocol field for itself, so each
// gets a Protocol that breaks a parity rule of RFC 1661 Section 2. The value is
// one bit away from the Protocol whose packet that loop answers.

package pppoeclient

import (
	"encoding/binary"
	"testing"
	"testing/synctest"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// receiveLoop runs one production receive loop of the client until it ends.
type receiveLoop func(w *connectedExchange, s *connectedSession, stop <-chan struct{}) error

// loopEnd says how a receive loop ended. err is valid once closed is closed.
type loopEnd struct {
	closed chan struct{}
	err    error
}

// driveReceiveLoop runs loop in a fake-time bubble and hands the connection to
// script, then stops the loop and joins it.
func driveReceiveLoop(t *testing.T, loop receiveLoop, script func(t *testing.T, w *connectedExchange, end *loopEnd)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := newConnectedExchange()
		s, _ := w.session(t)
		stop := make(chan struct{})
		end := &loopEnd{closed: make(chan struct{})}
		defer func() {
			close(stop)
			<-end.closed
		}()
		go func() {
			defer close(end.closed)
			end.err = loop(w, s, stop)
		}()
		script(t, w, end)
	})
}

func lcpNegotiationLoop(w *connectedExchange, s *connectedSession, stop <-chan struct{}) error {
	var buf [ppp.MaxFrameBufLen]byte
	_, err := negotiateLCP(w, s.reader, buf[:], s.cfg, clientMagic, nil, stop, slogutil.DiscardLogger(), &s.lcpIdentifier)
	return err
}

// authenticationLoop is runClientAuth on a link whose LCP negotiated authProto.
func authenticationLoop(authProto uint16) receiveLoop {
	return func(w *connectedExchange, s *connectedSession, stop <-chan struct{}) error {
		var buf [ppp.MaxFrameBufLen]byte
		lcp := lcpResult{authProto: authProto, peerMRU: s.current.peerMRU, identifier: &s.lcpIdentifier}
		return runClientAuth(w, s.reader, buf[:], lcp, s.cfg, s.current.magic, stop, slogutil.DiscardLogger(), new(uint8))
	}
}

func ipcpLoop(w *connectedExchange, s *connectedSession, stop <-chan struct{}) error {
	var buf [ppp.MaxFrameBufLen]byte
	_, err := runIPCP(w, s.reader, buf[:], s.current.magic, s.current.peerMRU, nil, &s.ipcpIdentifier, stop,
		slogutil.DiscardLogger(), &s.ipcpCodeRejectID, ipcpRun{lcpIdentifier: &s.lcpIdentifier})
	return err
}

func networkLoop(_ *connectedExchange, s *connectedSession, stop <-chan struct{}) error {
	keepaliveLoop(s, make(chan struct{}), stop, slogutil.DiscardLogger())
	return nil
}

// soleReply returns the frame the client wrote for the packet it was just sent
// under Protocol sent, and fails unless it wrote exactly one.
func soleReply(t *testing.T, w *connectedExchange, sent uint16) []byte {
	t.Helper()
	synctest.Wait()
	if got := len(w.writes); got != 1 {
		t.Fatalf("a packet under Protocol %#04x drew %d frames, want 1", sent, got)
	}
	reply := <-w.writes
	if len(reply) < 6 {
		t.Fatalf("a packet under Protocol %#04x drew the short frame % x", sent, reply)
	}
	return reply
}

// requireReply checks that the sole reply to a packet sent under Protocol proto
// with Identifier id is a packet of the same Protocol and Identifier with Code
// code.
func requireReply(t *testing.T, w *connectedExchange, proto uint16, code, id uint8) {
	t.Helper()
	reply := soleReply(t, w, proto)
	if got := binary.BigEndian.Uint16(reply); got != proto {
		t.Fatalf("a packet under Protocol %#04x was answered under %#04x", proto, got)
	}
	if reply[2] != code {
		t.Fatalf("a packet under Protocol %#04x was answered with Code %d, want %d", proto, reply[2], code)
	}
	if reply[3] != id {
		t.Fatalf("the answer under Protocol %#04x has Identifier %#02x, want %#02x", proto, reply[3], id)
	}
}

// requireProtocolReject checks that the sole reply to an Echo-Request sent
// under Protocol sent is an LCP Protocol-Reject that names sent.
func requireProtocolReject(t *testing.T, w *connectedExchange, sent uint16) {
	t.Helper()
	reply := soleReply(t, w, sent)
	if got := binary.BigEndian.Uint16(reply); got != 0xC021 {
		t.Fatalf("an Echo-Request under Protocol %#04x was answered under %#04x, want LCP", sent, got)
	}
	if reply[2] == ppp.LCPEchoReply {
		t.Fatalf("an Echo-Request under Protocol %#04x was read as LCP and drew an Echo-Reply", sent)
	}
	if reply[2] != ppp.LCPProtocolReject {
		t.Fatalf("an Echo-Request under Protocol %#04x drew Code %d, want Protocol-Reject", sent, reply[2])
	}
	if len(reply) < 8 {
		t.Fatalf("the Protocol-Reject % x has no Rejected-Protocol", reply)
	}
	if got := binary.BigEndian.Uint16(reply[6:]); got != sent {
		t.Fatalf("Rejected-Protocol = %#04x, want %#04x", got, sent)
	}
}

// TestRFC1661ClientRejectsNonCompliantProtocols sends an LCP Echo-Request under
// a Protocol that breaks each parity rule to both loops that run while LCP is
// Opened and the Authentication phase is over. Then it sends the same packet
// under the LCP Protocol.
//
// RFC 1661 Section 2: "Frames received which don't comply with these rules MUST
// be treated as having an unrecognized Protocol." Section 5.7 says what an
// unrecognized Protocol is owed in Opened: a Protocol-Reject.
//
// VALIDATES: RFC 1661 Section 2, both parity rules, on what runIPCP and
// keepaliveLoop read.
// PREVENTS: a client loop that masks a bit of the Protocol field, and so reads
// 0xC020 or 0xC121 as LCP while the server session rejects it.
//
// RFC requirement: RFC1661-2-1 negative -- while the PPPoE client negotiates
// IPCP (runIPCP), and in its network phase (keepaliveLoop), an LCP Echo-Request
// received under Protocol 0xC020 or 0xC121 draws exactly one frame, an LCP
// Protocol-Reject whose Rejected-Protocol is that value. The same packet under
// 0xC021 draws exactly one frame, the Echo-Reply.
func TestRFC1661ClientRejectsNonCompliantProtocols(t *testing.T) {
	for _, phase := range []struct {
		name string
		loop receiveLoop
		// opens is set when the loop first writes an IPCP Configure-Request.
		opens bool
	}{
		{name: "ipcp", loop: ipcpLoop, opens: true},
		{name: "network", loop: networkLoop},
	} {
		t.Run(phase.name, func(t *testing.T) {
			driveReceiveLoop(t, phase.loop, func(t *testing.T, w *connectedExchange, _ *loopEnd) {
				if phase.opens {
					w.take(t, ppp.ProtoIPCP, ppp.LCPConfigureRequest)
				}
				for _, proto := range []uint16{0xC020, 0xC121} {
					w.frames <- readFrame{data: exchangeFrame(proto, ppp.LCPEchoRequest, 0x31, magicData(0))}
					requireProtocolReject(t, w, proto)
				}
				w.frames <- readFrame{data: exchangeFrame(0xC021, ppp.LCPEchoRequest, 0x32, magicData(0))}
				requireReply(t, w, 0xC021, ppp.LCPEchoReply, 0x32)
			})
		})
	}
}

// answeredPacket is a packet a receive loop answers when it arrives under
// Protocol proto: Code code with Data data draws Code reply. unsupported is a
// legal Protocol the client does not support, which gets the packet too; zero
// sends none.
type answeredPacket struct {
	proto       uint16
	unsupported uint16
	code        uint8
	data        []byte
	reply       uint8
}

// requireAnswerUnderItsOwnProtocolOnly sends packet under the two values that
// differ from its Protocol by one parity bit, after packet.unsupported when that
// is set, and requires that none draws a frame. Then it sends packet under its
// own Protocol. That answer is the fence: the loop read every earlier frame
// first, and it was able to answer.
func requireAnswerUnderItsOwnProtocolOnly(t *testing.T, w *connectedExchange, packet answeredPacket) {
	t.Helper()
	others := []uint16{packet.proto ^ 0x0001, packet.proto ^ 0x0100}
	if packet.unsupported != 0 {
		others = append([]uint16{packet.unsupported}, others...)
	}
	id := uint8(0x51)
	for _, other := range others {
		w.frames <- readFrame{data: exchangeFrame(other, packet.code, id, packet.data)}
		synctest.Wait()
		if len(w.writes) != 0 {
			t.Fatalf("a packet under Protocol %#04x, which is not %#04x, drew % x, want silence", other, packet.proto, <-w.writes)
		}
		id++
	}
	w.frames <- readFrame{data: exchangeFrame(packet.proto, packet.code, id, packet.data)}
	requireReply(t, w, packet.proto, packet.reply, id)
}

// requireVerdictUnderItsOwnProtocolOnly sends the packet that ends a successful
// authentication under the legal, unsupported Protocol 0x80FD and under the two
// values that differ from proto by one parity bit. After each it requires that
// runClientAuth has not returned, because a verdict draws no frame. Under proto
// the packet must end the authentication without an error.
func requireVerdictUnderItsOwnProtocolOnly(t *testing.T, w *connectedExchange, end *loopEnd, proto uint16, code, id uint8, data []byte) {
	t.Helper()
	for _, other := range []uint16{0x80FD, proto ^ 0x0001, proto ^ 0x0100} {
		w.frames <- readFrame{data: exchangeFrame(other, code, id, data)}
		w.quiet(t)
		if workerEnded(end.closed) {
			t.Fatalf("a verdict under Protocol %#04x, which is not %#04x, ended the authentication: %v", other, proto, end.err)
		}
	}
	w.frames <- readFrame{data: exchangeFrame(proto, code, id, data)}
	w.quiet(t)
	if !workerEnded(end.closed) {
		t.Fatalf("the verdict under Protocol %#04x did not end the authentication", proto)
	}
	if end.err != nil {
		t.Fatalf("the verdict under Protocol %#04x failed the authentication: %v", proto, end.err)
	}
}

// TestRFC1661ClientIgnoresNonCompliantProtocols covers the loops in which the
// client discards a packet whose Protocol it does not know. RFC 1661 asks for
// that in Link Establishment (Section 3.4) and Link Termination (Section 3.7).
// For the Authentication phase its Sections 3.5 and 5.7 give two answers, and
// the gap RFC1661-3.5-4 holds that conflict. So the authentication cases also
// send the packet under 0x80FD, a legal Protocol the client does not support,
// and require the same answer for it as for the values that break a rule.
//
// Each loop gets the packet it answers under the two values that differ from
// the Protocol of that packet by one parity bit, and then under the Protocol
// itself.
//
// VALIDATES: RFC 1661 Section 2, both parity rules, on what negotiateLCP,
// runClientAuth and receiveStopping read.
// PREVENTS: a loop that masks a bit of the Protocol field and so answers 0xC020
// as LCP, or takes an Authenticate-Ack under 0xC123 for the verdict of PAP.
//
// RFC requirement: RFC1661-2-1 negative -- the PPPoE client writes nothing for
// a packet whose Protocol differs by one parity bit from the value that makes
// it answer, and answers the same packet under that value. The packets are a
// Configure-Request while LCP negotiates, an Echo-Request and a CHAP Challenge
// during authentication, and a Terminate-Request after the client acknowledged
// one. The values are 0xC020 and 0xC121 for LCP, and 0xC222 and 0xC323 for
// CHAP. A PAP Authenticate-Ack under 0xC022 or 0xC123 and a CHAP Success under
// 0xC222 or 0xC323 do not end the authentication, and under 0xC023 and 0xC223
// they do. During authentication, each of these packets under the legal,
// unsupported Protocol 0x80FD gets the same treatment as under those values.
func TestRFC1661ClientIgnoresNonCompliantProtocols(t *testing.T) {
	t.Run("lcp-negotiation", func(t *testing.T) {
		driveReceiveLoop(t, lcpNegotiationLoop, func(t *testing.T, w *connectedExchange, _ *loopEnd) {
			w.take(t, ppp.ProtoLCP, ppp.LCPConfigureRequest)
			requireAnswerUnderItsOwnProtocolOnly(t, w, answeredPacket{
				proto: 0xC021, code: ppp.LCPConfigureRequest, data: exchangePeerOptions(0), reply: ppp.LCPConfigureAck,
			})
		})
	})

	t.Run("authentication-chap", func(t *testing.T) {
		driveReceiveLoop(t, authenticationLoop(ppp.ProtoCHAP), func(t *testing.T, w *connectedExchange, _ *loopEnd) {
			requireAnswerUnderItsOwnProtocolOnly(t, w, answeredPacket{
				proto: 0xC223, unsupported: 0x80FD, code: ppp.CHAPCodeChallenge, data: []byte{4, 1, 2, 3, 4}, reply: ppp.CHAPCodeResponse,
			})
		})
	})

	t.Run("authentication-chap-success", func(t *testing.T) {
		driveReceiveLoop(t, authenticationLoop(ppp.ProtoCHAP), func(t *testing.T, w *connectedExchange, end *loopEnd) {
			w.send(ppp.ProtoCHAP, ppp.CHAPCodeChallenge, 0x41, []byte{4, 1, 2, 3, 4})
			w.take(t, ppp.ProtoCHAP, ppp.CHAPCodeResponse)
			requireVerdictUnderItsOwnProtocolOnly(t, w, end, 0xC223, ppp.CHAPCodeSuccess, 0x41, nil)
		})
	})

	t.Run("authentication-lcp", func(t *testing.T) {
		driveReceiveLoop(t, authenticationLoop(ppp.ProtoCHAP), func(t *testing.T, w *connectedExchange, _ *loopEnd) {
			requireAnswerUnderItsOwnProtocolOnly(t, w, answeredPacket{
				proto: 0xC021, unsupported: 0x80FD, code: ppp.LCPEchoRequest, data: magicData(0), reply: ppp.LCPEchoReply,
			})
		})
	})

	t.Run("authentication-pap", func(t *testing.T) {
		driveReceiveLoop(t, authenticationLoop(ppp.ProtoPAP), func(t *testing.T, w *connectedExchange, end *loopEnd) {
			request := w.take(t, ppp.ProtoPAP, ppp.PAPAuthenticateRequest)
			requireVerdictUnderItsOwnProtocolOnly(t, w, end, 0xC023, ppp.PAPAuthenticateAck, request[3], []byte{0})
		})
	})

	t.Run("termination", func(t *testing.T) {
		driveReceiveLoop(t, networkLoop, func(t *testing.T, w *connectedExchange, _ *loopEnd) {
			w.send(ppp.ProtoLCP, ppp.LCPTerminateRequest, 0x50, nil)
			w.take(t, ppp.ProtoLCP, ppp.LCPTerminateAck)
			requireAnswerUnderItsOwnProtocolOnly(t, w, answeredPacket{
				proto: 0xC021, code: ppp.LCPTerminateRequest, reply: ppp.LCPTerminateAck,
			})
		})
	})
}
