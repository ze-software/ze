// Design: docs/architecture/ike/ipsec-9-ikev2-eap-nat.md -- NAT traversal, dynamic address update
// Related: rfc7296_natt_test.go -- the NAT link fixture and the unauthenticated-packet negative
// Related: rfc7296_established_reply_test.go -- erpRig, the SA with two sockets of its peer

package engine

import (
	"net"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// dynDeliver drives one authenticated, empty INFORMATIONAL request (a liveness check)
// into the established responder as though it arrived from source. The request sits at
// the responder's expected Message ID, so it clears both the integrity check and the
// window, which are what make it a "validated packet" in RFC 7296 Section 2.23.
func dynDeliver(t *testing.T, ini, resp *SA, ps *PeerSession, ikeTr *transport.UDPTransport, source *net.UDPAddr) {
	t.Helper()
	raw, err := buildEncryptedMessageEx(ini, nil, resp.ExpectedMsgID, wire.ExchangeInformational, initiatorFlag(ini))
	if err != nil {
		t.Fatalf("build INFORMATIONAL request: %v", err)
	}
	pkt := transport.Packet{Data: raw, RemoteAddr: source}
	ps.handleOwnedInbound(resp, pkt, ikeTr, nil, slogutil.DiscardLogger())
}

// dynEstablish returns an established initiator/responder pair whose responder owns a
// bound port-500 socket, ready for dynDeliver.
func dynEstablish(t *testing.T) (ini, resp *SA, ps *PeerSession, ikeTr *transport.UDPTransport) {
	t.Helper()
	ini, resp, ps = establishPSK(t)
	_, ikeTr, _ = nttNATTLink(t, resp)
	resp.bindSockets(ikeTr, nil)
	return ini, resp, ps, ikeTr
}

// dynListen binds a loopback socket on an ephemeral port, standing for the peer's new
// endpoint, and returns it with its address.
func dynListen(t *testing.T) (*net.UDPConn, *net.UDPAddr) {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() }) //nolint:errcheck // the socket dies with the test
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("local address %v is not UDP", conn.LocalAddr())
	}
	return conn, addr
}

// VALIDATES: once the SA holds an endpoint, a validated packet from a DIFFERENT address and
// port moves it. The new pair is stored on the SA, every later send resolves to it, and the
// datagram answering that packet is read on the new endpoint's socket.
// PREVENTS: an SA that keeps sending to the endpoint a NAT mapping dropped, so the tunnel
// dies although the peer is alive and authenticated.
//
// RFC requirement: RFC7296-2.23-13 positive -- RFC 7296 Section 2.23: a host "that is not
// behind a NAT, SHOULD send all packets (including retransmission packets) to the IP address
// and port in the validated packet, and SHOULD store this as the new address and port
// combination for the SA". The responder is not behind a NAT and runs no MOBIKE; after a
// validated request from 127.0.0.1:34567 and a second from a new loopback port, the stored
// endpoint and remoteUDPAddr (the address every send and retransmission reads) are the new
// pair, and the response is received on it.
func TestRFC7296ValidatedPacketFromANewEndpointMovesTheSA(t *testing.T) {
	ini, resp, ps, ikeTr := dynEstablish(t)
	if resp.BehindNAT {
		t.Fatal("setup: the responder believes it is behind a NAT, so the row does not apply")
	}
	if resp.mobike.enabled {
		t.Fatal("setup: MOBIKE is enabled, so the row does not apply")
	}

	first := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: nttOddPort}
	dynDeliver(t, ini, resp, ps, ikeTr, first)
	if resp.peerEndpoint == nil || !sameUDPEndpoint(resp.peerEndpoint, first) {
		t.Fatalf("setup: stored endpoint %v after the first validated packet, want %v", resp.peerEndpoint, first)
	}

	conn, moved := dynListen(t)
	dynDeliver(t, ini, resp, ps, ikeTr, moved)

	if resp.peerEndpoint == nil || !sameUDPEndpoint(resp.peerEndpoint, moved) {
		t.Errorf("stored endpoint %v after a validated packet from %v, want the new pair", resp.peerEndpoint, moved)
	}
	if got := resp.remoteUDPAddr(); got == nil || !sameUDPEndpoint(got, moved) {
		t.Errorf("remoteUDPAddr() = %v, want %v: later sends and retransmissions would miss the peer", got, moved)
	}
	if err := conn.SetReadDeadline(time.Now().Add(rtxArrive)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	buf := make([]byte, 65535)
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no datagram reached the new endpoint: %v", err)
	}
	if msg := parseMsg(t, buf[:n]); msg.Header.Flags&wire.FlagResponse == 0 {
		t.Errorf("the datagram on the new endpoint is not a response (flags %#x)", msg.Header.Flags)
	}
}

// RFC requirement: RFC7296-2.23-13 negative -- the row binds a host "that does not support
// other methods of recovery such as IKEv2 Mobility and Multihoming (MOBIKE) [MOBIKE], and that
// is not behind a NAT". A responder behind a NAT, and one running MOBIKE, each receive the
// same validated packet from a new endpoint and keep the stored one: the dynamic update is
// not applied outside the hosts the sentence names.
func TestRFC7296ValidatedPacketDoesNotMoveTheSAOutsideTheRow(t *testing.T) {
	for _, tc := range []struct {
		name  string
		apply func(*SA)
	}{
		{"behind a NAT", func(sa *SA) { sa.BehindNAT = true }},
		{"MOBIKE", func(sa *SA) { sa.mobike.enabled = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ini, resp, ps, ikeTr := dynEstablish(t)
			first := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: nttOddPort}
			dynDeliver(t, ini, resp, ps, ikeTr, first)
			if resp.peerEndpoint == nil || !sameUDPEndpoint(resp.peerEndpoint, first) {
				t.Fatalf("setup: stored endpoint %v, want %v", resp.peerEndpoint, first)
			}

			tc.apply(resp)
			_, moved := dynListen(t)
			dynDeliver(t, ini, resp, ps, ikeTr, moved)

			if resp.peerEndpoint == nil || !sameUDPEndpoint(resp.peerEndpoint, first) {
				t.Errorf("stored endpoint %v after a validated packet from %v, want it kept at %v",
					resp.peerEndpoint, moved, first)
			}
		})
	}
}

// wantMoved requires the SA to hold the source as its endpoint, and its next sends to
// resolve to it.
func (r *erpRig) wantMoved(t *testing.T) {
	t.Helper()
	if !sameUDPEndpoint(r.sa.peerEndpoint, r.sourceAddr) {
		t.Errorf("stored endpoint %v after a validated packet from %v, want the new pair", r.sa.peerEndpoint, r.sourceAddr)
	}
	if got := r.sa.remoteUDPAddr(); got == nil || !sameUDPEndpoint(got, r.sourceAddr) {
		t.Errorf("remoteUDPAddr() = %v, want %v: later sends would miss the peer", got, r.sourceAddr)
	}
}

// probe has Ze send a liveness request of its own, reads it at the socket at, and returns
// the peer's answer.
func (r *erpRig) probe(t *testing.T, at *transport.UDPTransport) []byte {
	t.Helper()
	sendDPD(r.sa, r.ze, &dpdState{}, slogutil.DiscardLogger())
	raw := rtxRecv(t, at)
	if raw == nil {
		t.Fatalf("no liveness request of Ze reached %v", at.LocalAddr())
	}
	mbProbeRequest(t, r.peer, raw)
	return mbInformational(t, r.peer, parseMsg(t, raw).Header.MessageID, true, nil)
}

// wantOwnRequestMoved requires the next request of Ze's own to reach the source, and not
// the endpoint stored before.
func (r *erpRig) wantOwnRequestMoved(t *testing.T) {
	t.Helper()
	r.probe(t, r.source)
	r.wantSilence(t, r.stored, "the endpoint stored before the move")
}

// VALIDATES: a validated request on a held successor moves the endpoint that SA holds, also
// when Ze refuses the request.
// PREVENTS: a successor adopted later with the endpoint its peer has left.
//
// METHOD: the successor stores one endpoint. The next request comes from another port. Ze
// sends no request of its own on a held successor, so the test reads the endpoint those
// requests would take.
//
// RFC requirement: RFC7296-2.23-13 positive -- RFC 7296 Section 2.23: a host "that is not
// behind a NAT, SHOULD send all packets (including retransmission packets) to the IP address
// and port in the validated packet, and SHOULD store this as the new address and port
// combination for the SA". On a held successor, without MOBIKE and not behind a NAT, a
// liveness request from another port, and a request from there that Ze refuses for an
// unsupported critical payload, each leave that port as the stored endpoint and as
// remoteUDPAddr, the address every later send reads.
func TestRFC7296ValidatedPacketMovesAHeldSuccessor(t *testing.T) {
	for _, tc := range []struct {
		name    string
		request func(r *erpRig, t *testing.T) []byte
		// notifies are the notify types the response carries.
		notifies []uint16
	}{
		{"a liveness request", (*erpRig).liveness, nil},
		{"a refused request", (*erpRig).unsupported, []uint16{wire.NotifyUnsupportedCriticalPayload}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := erpHeld(t)
			raw := tc.request(r, t)
			r.deliver(raw, r.sourceAddr)
			if got := errNotifyIn(t, r.peer, r.wantAtSource(t, raw, nil)); !slices.Equal(got, tc.notifies) {
				t.Errorf("the response carries the notifies %v, want %v", got, tc.notifies)
			}
			r.wantMoved(t)
		})
	}
}

// VALIDATES: a request that authenticates and does not parse moves the endpoint, as any
// other validated request does.
// PREVENTS: a peer with one payload Ze does not support being probed at the address a NAT
// took from it.
//
// METHOD: the request carries an unknown critical payload, because Ze keeps the SA after it
// refuses one. The repeat of the request then comes from the old endpoint, as a replay does.
//
// RFC requirement: RFC7296-2.23-13 positive -- RFC 7296 Section 2.23 gives the trigger as "a
// packet whose integrity protection validates, but has a different port, address, or both
// from the one that was associated with the SA in the validated packet." On an owned SA,
// without MOBIKE and not behind a NAT, a request with a good checksum and an unsupported
// critical payload, from another port, draws UNSUPPORTED_CRITICAL_PAYLOAD and leaves that
// port as the stored endpoint. Ze's next liveness request is read there and not at the old
// endpoint. A repeat of the refused request from the old endpoint does not move it back.
func TestRFC7296RefusedRequestMovesTheEndpoint(t *testing.T) {
	r := erpOwned(t)
	raw := r.unsupported(t)
	r.deliver(raw, r.sourceAddr)
	types := errNotifyIn(t, r.peer, r.wantAtSource(t, raw, nil))
	if len(types) != 1 || types[0] != wire.NotifyUnsupportedCriticalPayload {
		t.Errorf("the response carries the notifies %v, want UNSUPPORTED_CRITICAL_PAYLOAD alone", types)
	}
	r.wantMoved(t)
	r.wantOwnRequestMoved(t)

	r.deliver(raw, r.storedAddr)
	if rtxRecv(t, r.stored) == nil {
		t.Error("the repeat of the refused request drew no response")
	}
	r.wantMoved(t)
}

// VALIDATES: the answer to a liveness request of Ze moves the endpoint.
// PREVENTS: a peer whose NAT changed its port keeping the old one in Ze for as long as it
// answers and sends no request of its own.
//
// RFC requirement: RFC7296-2.23-13 positive -- RFC 7296 Section 2.23: a host "that is not
// behind a NAT, SHOULD send all packets (including retransmission packets) to the IP address
// and port in the validated packet, and SHOULD store this as the new address and port
// combination for the SA". On an owned SA, without MOBIKE and not behind a NAT, the
// authenticated answer to Ze's outstanding liveness request comes from another port. That
// port is then the stored endpoint, and Ze's next liveness request is read there and not at
// the old endpoint.
func TestRFC7296LivenessAnswerMovesTheEndpoint(t *testing.T) {
	r := erpOwned(t)
	answer := r.probe(t, r.stored)
	r.deliver(answer, r.sourceAddr)
	r.wantMoved(t)
	r.wantOwnRequestMoved(t)
}

// VALIDATES: an answer Ze has already taken moves no endpoint when it comes again.
// PREVENTS: one recorded answer turning an SA to an address the sender of the replay chose.
//
// METHOD: the peer's answer arrives from the stored endpoint and ends the request. The same
// octets then come from another port, first with no request outstanding and then while a later
// one is. They still pass the integrity check, so only the Message ID refuses them.
//
// RFC requirement: RFC7296-2.23-13 negative -- RFC 7296 Section 2.23: "dynamic address update
// should only be done in response to a new packet; otherwise, an attacker can revert the
// addresses with old replayed packets." On an owned SA, without MOBIKE and not behind a NAT,
// the answer to a liveness request that Ze has already taken, received again from another
// port, leaves the stored endpoint and remoteUDPAddr where they were. That holds with no
// request outstanding and while a later liveness request is.
func TestRFC7296ReplayedAnswerDoesNotMoveTheEndpoint(t *testing.T) {
	r := erpOwned(t)
	answer := r.probe(t, r.stored)
	r.deliver(answer, r.storedAddr)
	if r.sa.requestOutstanding {
		t.Fatal("setup: the answer did not end the liveness request, so its repeat is not a replay")
	}
	check := func(when string) {
		t.Helper()
		drops := r.sa.unauthenticatedDropCount()
		r.deliver(answer, r.sourceAddr)
		if got := r.sa.unauthenticatedDropCount(); got != drops {
			t.Errorf("%s: the replay failed its integrity check, so another check refused it", when)
		}
		r.wantStored(t)
		if got := r.sa.remoteUDPAddr(); got == nil || !sameUDPEndpoint(got, r.storedAddr) {
			t.Errorf("%s: Ze would send to %v after a replayed answer, want %v", when, got, r.storedAddr)
		}
	}
	check("no request outstanding")
	r.probe(t, r.stored)
	check("a later request outstanding")
}

// VALIDATES: an answer that arrives after a newer request of the peer moves nothing.
// PREVENTS: a delayed answer turning the SA, and its Child SAs, back to the port a NAT has
// taken from the peer.
//
// METHOD: Ze sends a request, and the peer's answer to it is held back. The peer then sends a
// request from another port, and Ze takes that port. The answer arrives from the old port,
// with its request still outstanding, so it is authenticated, is its first copy and ends the
// request. The first case takes the path of an INFORMATIONAL answer, for a request that no
// message of the peer retires, as one retires a liveness request. The second takes the path of
// a rekey answer, and reads the ports of the Child SA that answer installs.
//
// RFC 7296 Section 2.23 speaks of "a new packet" and of "old replayed packets". This answer is
// old and no replay, which that section does not settle, so no tag claims it.
func TestRFC7296LateAnswerDoesNotMoveTheEndpointBack(t *testing.T) {
	t.Run("the answer to an INFORMATIONAL request", func(t *testing.T) {
		r := erpOwned(t)
		r.deliver(mbInformational(t, r.peer, r.sa.ExpectedMsgID+5, false, nil), r.storedAddr)
		raw := rtxRecv(t, r.stored)
		if raw == nil {
			t.Fatal("setup: an out-of-window request drew no INVALID_MESSAGE_ID request")
		}
		hdr := parseMsg(t, raw).Header
		if hdr.Flags&wire.FlagResponse != 0 {
			t.Fatal("setup: Ze sent a response, want a request of its own")
		}
		late := mbInformational(t, r.peer, hdr.MessageID, true, nil)

		request := r.liveness(t)
		r.deliver(request, r.sourceAddr)
		r.wantAtSource(t, request, nil)
		r.wantMoved(t)
		if !r.sa.requestOutstanding {
			t.Fatal("setup: Ze's request is no longer outstanding, so its answer would be refused as a replay")
		}

		r.deliver(late, r.storedAddr)
		if r.sa.requestOutstanding {
			t.Error("the late answer did not end the request it answers")
		}
		r.wantMoved(t)
		r.wantOwnRequestMoved(t)
	})

	t.Run("the answer to a Child SA rekey", func(t *testing.T) {
		f := rbOwner(t, rbOptions{})
		f.ps.rebindRekeyOwed = true
		f.tick()
		req := mbReceive(t, f.peerTr)
		late, _, err := respondChildRekey(f.peer, mbDecrypt(t, f.peer, req.Data), f.peerChild,
			parseMsg(t, req.Data).Header.MessageID, nil, slogutil.DiscardLogger())
		if err != nil {
			t.Fatalf("peer answers the Child SA rekey: %v", err)
		}

		f.dpd(t, f.movedTr, false)
		moved := nttPeerAddr(t, f.movedTr)
		if !sameUDPEndpoint(f.local.peerEndpoint, moved) {
			t.Fatalf("setup: stored endpoint %v after the peer moved, want %v", f.local.peerEndpoint, moved)
		}
		f.ps.handleOwnedInbound(f.local, transport.Packet{
			Data: late, RemoteAddr: nttPeerAddr(t, f.peerTr), LocalAddr: nttPeerAddr(t, f.myTr), NATT: true,
		}, f.myTr, f.dp, f.log)
		if !sameUDPEndpoint(f.local.peerEndpoint, moved) {
			t.Errorf("stored endpoint %v after a late rekey answer, want it kept at %v", f.local.peerEndpoint, moved)
		}
		f.wantReplacementOnMovedPort(t)
	})
}
