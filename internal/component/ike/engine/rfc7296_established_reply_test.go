// Design: docs/architecture/ike/ipsec-9-ikev2-eap-nat.md -- where the response to a request on an established SA goes
// Related: rfc7296_handshake_reply_test.go -- the same rule before the SA is established
// Related: rfc7296_reply_port_test.go -- the first request of an SA, whose source Ze adopts
// Related: rfc7296_dynamic_update_test.go -- what moves the stored endpoint

package engine

import (
	"bytes"
	"net"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// erpRig is an established IKE SA of Ze with two sockets of its peer. stored is the
// endpoint the SA holds, because Ze answered first there. source is where the next
// request comes from.
type erpRig struct {
	peer, sa               *SA
	ze, stored, source     *transport.UDPTransport
	storedAddr, sourceAddr *net.UDPAddr
	// deliver hands one datagram to the function that receives it for this SA.
	deliver func(raw []byte, from *net.UDPAddr)
	// first is the request Ze answered at stored, and answer is that response.
	first, answer []byte
}

// erpSockets opens the three sockets of a rig.
func erpSockets(t *testing.T) *erpRig {
	t.Helper()
	r := &erpRig{
		ze:     mbTransport(t, "127.0.0.1:0", false),
		stored: mbTransport(t, "127.0.0.1:0", false),
		source: mbTransport(t, "127.0.0.1:0", false),
	}
	r.storedAddr, r.sourceAddr = nttPeerAddr(t, r.stored), nttPeerAddr(t, r.source)
	return r
}

// packet is raw as Ze's own socket hands it over when it came from the address from.
func (r *erpRig) packet(t *testing.T, raw []byte, from *net.UDPAddr) transport.Packet {
	t.Helper()
	return transport.Packet{Data: raw, RemoteAddr: from, LocalAddr: nttPeerAddr(t, r.ze)}
}

// settle delivers request from stored, reads its response there, and requires stored to
// be the endpoint the SA holds afterwards.
func (r *erpRig) settle(t *testing.T, request []byte) {
	t.Helper()
	r.first = request
	r.deliver(request, r.storedAddr)
	r.answer = rtxRecv(t, r.stored)
	if r.answer == nil {
		t.Fatal("setup: the first request drew no response")
	}
	if r.sa.peerEndpoint == nil || !sameUDPEndpoint(r.sa.peerEndpoint, r.storedAddr) {
		t.Fatalf("setup: the SA stores the endpoint %v, want %v", r.sa.peerEndpoint, r.storedAddr)
	}
}

// liveness is the peer's empty INFORMATIONAL request at the next expected Message ID.
func (r *erpRig) liveness(t *testing.T) []byte {
	t.Helper()
	return mbInformational(t, r.peer, r.sa.ExpectedMsgID, false, nil)
}

// unsupported is a request of the peer that authenticates and carries one unknown critical
// payload, so Ze refuses it before it handles it. The refusal keeps the SA, where
// INVALID_SYNTAX, the other answer to a request that does not parse, would end it.
func (r *erpRig) unsupported(t *testing.T) []byte {
	t.Helper()
	return errInnerChainRequest(t, r.peer, r.sa.ExpectedMsgID, 200, ucritPayload(true))
}

// wantAtSource reads the response to request at the address the request came from, and
// answers it. A cached response is also compared byte for byte.
func (r *erpRig) wantAtSource(t *testing.T, request, cached []byte) []byte {
	t.Helper()
	got := rtxRecv(t, r.source)
	if got == nil {
		t.Fatalf("no response reached %v, the address and port the request came from", r.sourceAddr)
	}
	want, hdr := parseMsg(t, request).Header, parseMsg(t, got).Header
	if hdr.Flags&wire.FlagResponse == 0 {
		t.Errorf("the datagram at the source of the request is not a response (flags %#x)", hdr.Flags)
	}
	if hdr.MessageID != want.MessageID {
		t.Errorf("the response carries Message ID %d, want the request's %d", hdr.MessageID, want.MessageID)
	}
	lcyDecrypt(t, r.peer, got)
	if cached != nil && !bytes.Equal(got, cached) {
		t.Error("the response to a repeated request is not the cached one")
	}
	return got
}

// wantSilence requires that Ze wrote nothing to the socket at since it was last read. Ze's
// own socket writes a sentinel there, which must be the first datagram.
func (r *erpRig) wantSilence(t *testing.T, at *transport.UDPTransport, what string) {
	t.Helper()
	if got := imiDrain(t, at, r.ze, nttPeerAddr(t, at), what); len(got) != 0 {
		t.Errorf("%s: %d datagrams went to %v, want none", what, len(got), at.LocalAddr())
	}
}

// wantStored requires the SA to still hold the endpoint it held before.
func (r *erpRig) wantStored(t *testing.T) {
	t.Helper()
	if !sameUDPEndpoint(r.sa.peerEndpoint, r.storedAddr) {
		t.Errorf("the stored endpoint moved to %v, want it kept at %v", r.sa.peerEndpoint, r.storedAddr)
	}
}

// erpOwned is an SA its owner loop runs. MOBIKE is off and Ze is not behind a NAT.
func erpOwned(t *testing.T) *erpRig {
	t.Helper()
	ini, resp, ps := establishPSK(t)
	r := erpSockets(t)
	r.peer, r.sa = ini, resp
	resp.PeerCfg.LocalAddress = nttPeerAddr(t, r.ze).IP.String()
	resp.bindSockets(r.ze, nil)
	r.deliver = func(raw []byte, from *net.UDPAddr) {
		ps.handleOwnedInbound(resp, r.packet(t, raw, from), r.ze, nil, slogutil.DiscardLogger())
	}
	r.settle(t, r.liveness(t))
	return r
}

// erpHeld is a successor SA held beside the owned one, without a Child SA.
func erpHeld(t *testing.T) *erpRig {
	t.Helper()
	_, _, gw, held, table := heldInitiatorSuccessor(t)
	r := erpSockets(t)
	r.peer, r.sa = gw, held
	// The endpoint is stored by hand, so that the setup does not rest on the adoption that
	// some tests of this rig check.
	held.peerEndpoint = copyUDPAddr(r.storedAddr)
	r.deliver = func(raw []byte, from *net.UDPAddr) {
		handleInbound(held, r.packet(t, raw, from), table, r.ze, slogutil.DiscardLogger())
	}
	r.settle(t, r.liveness(t))
	return r
}

// erpNotAdopted is an SA whose IKE_AUTH Ze just answered, before an owner loop runs it.
// first is that IKE_AUTH request.
func erpNotAdopted(t *testing.T) *erpRig {
	t.Helper()
	p := maSAInitPair(t, maAuth(nil, nil), maAuth(nil, nil))
	setActivePeers(map[string]*PeerSession{"ze": p.ps})
	t.Cleanup(func() { setActivePeers(nil) })
	r := erpSockets(t)
	r.peer, r.sa = p.ini, p.resp
	r.deliver = func(raw []byte, from *net.UDPAddr) {
		handleInbound(p.resp, r.packet(t, raw, from), p.table, r.ze, p.log)
	}
	r.settle(t, p.ini.LastSentMsg)
	if r.sa.State != StateEstablished {
		t.Fatalf("setup: the SA is %v after IKE_AUTH, want established", r.sa.State)
	}
	return r
}

// erpCase is one request from a source that is not the stored endpoint.
type erpCase struct {
	name string
	rig  func(t *testing.T) *erpRig
	// request prepares the SA and answers the request, with the cached response when the
	// request is a repeat.
	request func(t *testing.T, r *erpRig) (raw, cached []byte)
	// refused says that the response is UNSUPPORTED_CRITICAL_PAYLOAD.
	refused bool
	// mayMove says that RFC 7296 Section 2.23 asks Ze to store the source: "SHOULD store
	// this as the new address and port combination for the SA". No test then pins the
	// stored endpoint.
	mayMove bool
}

// erpRepeat is the request Ze answered at stored.
func erpRepeat(_ *testing.T, r *erpRig) (raw, cached []byte) {
	return r.first, r.answer
}

// erpUnsupported is a new request that Ze refuses.
func erpUnsupported(t *testing.T, r *erpRig) (raw, cached []byte) {
	t.Helper()
	return r.unsupported(t), nil
}

// erpRepeatUnsupported has Ze refuse a request at stored, and repeats it.
func erpRepeatUnsupported(t *testing.T, r *erpRig) (raw, cached []byte) {
	t.Helper()
	raw = r.unsupported(t)
	r.deliver(raw, r.storedAddr)
	cached = rtxRecv(t, r.stored)
	if cached == nil {
		t.Fatal("setup: the request with an unsupported critical payload drew no response")
	}
	return raw, cached
}

// erpOwnedCases are the requests on an owned SA that Ze answers before it takes their
// source as the peer's new endpoint, or without taking it.
func erpOwnedCases() []erpCase {
	return []erpCase{
		{name: "a repeated request", rig: erpOwned, request: erpRepeat},
		{
			name: "a new request while Ze is behind a NAT", rig: erpOwned,
			request: func(t *testing.T, r *erpRig) (raw, cached []byte) {
				r.sa.BehindNAT = true
				return r.liveness(t), nil
			},
		},
		{name: "a refused request", rig: erpOwned, request: erpUnsupported, refused: true, mayMove: true},
		{
			name: "a refused request with MOBIKE", rig: erpOwned,
			request: func(t *testing.T, r *erpRig) (raw, cached []byte) {
				r.sa.mobike.enabled = true
				return erpUnsupported(t, r)
			},
			refused: true,
		},
		{name: "a repeated request that was refused", rig: erpOwned, request: erpRepeatUnsupported, refused: true},
	}
}

// VALIDATES: AC-13. On an established SA, the response to a request goes to the address
// and port the request came from, also when Ze does not take that source as the peer's
// new endpoint. A repeat draws the cached response and is not run again.
// PREVENTS: a peer whose NAT gave it a new port waiting for an answer that went to the
// old one, until it gives the tunnel up.
//
// METHOD: Ze answers one request at the stored endpoint. The next one comes from another
// port, and its response is read at the socket bound to that port. The held successor
// answers a repeat through another function than the owned SA, so it has a case too.
//
// RFC requirement: RFC7296-2.11-2 positive -- RFC 7296 Section 2.11: an implementation
// "MUST respond to the address and port from which the request was received." On an
// owned SA, a response that decrypts under the SA and carries the request's Message ID is
// read at the port the request came from, which is not the stored endpoint: for a repeated
// request, for a new request while Ze is behind a NAT, for a new request refused for an
// unsupported critical payload, without and with MOBIKE, and, without MOBIKE, for the repeat
// of such a request. On a held successor, that is shown for the repeat of such a refused
// request alone. The response to each refused request is UNSUPPORTED_CRITICAL_PAYLOAD.
func TestRFC7296EstablishedResponseFollowsTheRequest(t *testing.T) {
	cases := append(erpOwnedCases(), erpCase{
		name: "a repeated request that was refused, on a held successor", rig: erpHeld,
		request: erpRepeatUnsupported, refused: true,
	})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.rig(t)
			raw, cached := tc.request(t, r)
			expected := r.sa.ExpectedMsgID
			r.deliver(raw, r.sourceAddr)
			got := r.wantAtSource(t, raw, cached)
			if tc.refused {
				types := errNotifyIn(t, r.peer, got)
				if len(types) != 1 || types[0] != wire.NotifyUnsupportedCriticalPayload {
					t.Errorf("the response carries the notifies %v, want UNSUPPORTED_CRITICAL_PAYLOAD alone", types)
				}
			}
			if cached != nil && r.sa.ExpectedMsgID != expected {
				t.Errorf("the repeated request moved the expected Message ID from %d to %d, so Ze ran it again",
					expected, r.sa.ExpectedMsgID)
			}
		})
	}
}

// VALIDATES: AC-13. The stored endpoint receives no response to a request that came from
// another port. It also stays the stored endpoint where RFC 7296 does not ask Ze to move it.
// PREVENTS: a response sent to both endpoints, and a fix that answers the source by storing
// it, for a repeat, behind a NAT or with MOBIKE.
//
// METHOD: Ze writes a sentinel to the stored endpoint after the request was handled, from
// the same socket. The sentinel is the first datagram read there. The response is then
// read at the source, so the silence is not an absent response. A new refused request
// without MOBIKE is a validated packet, and Section 2.23 says that Ze SHOULD store its
// source, so that case says nothing about the stored endpoint afterwards.
//
// RFC requirement: RFC7296-2.11-2 negative -- RFC 7296 Section 2.11: an implementation
// "MUST respond to the address and port from which the request was received." On an
// owned SA, the endpoint the SA stored when the request arrived reads no response to a
// request that came from another port: for a repeated request, for a new request while Ze is
// behind a NAT, for a new request refused for an unsupported critical payload, without and
// with MOBIKE, and, without MOBIKE, for the repeat of such a request. In every case but the
// new refused request without MOBIKE, the SA still stores that endpoint afterwards.
func TestRFC7296EstablishedResponseIsNotSentToTheStoredEndpoint(t *testing.T) {
	for _, tc := range erpOwnedCases() {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.rig(t)
			raw, cached := tc.request(t, r)
			r.deliver(raw, r.sourceAddr)
			r.wantSilence(t, r.stored, "the stored endpoint")
			if !tc.mayMove {
				r.wantStored(t)
			}
			// Control: Ze did answer this request.
			r.wantAtSource(t, raw, cached)
		})
	}
}

// VALIDATES: AC-12. With MOBIKE, and on a held successor, Ze keeps the stored endpoint
// and still answers a request where it came from.
// PREVENTS: sendRaw reading the stored endpoint for a response when Ze refused to adopt
// the source.
//
// METHOD: in each case Ze refuses to adopt the source, which the unchanged endpoint
// shows, so adoption cannot be what sends the response there. The held successor has two
// cases because handleHeldSuccessorInbound records the source itself.
//
// RFC requirement: RFC7296-2.11-2 positive -- RFC 7296 Section 2.11: an implementation
// "MUST respond to the address and port from which the request was received." Where Ze
// does not adopt the source of a request, the response is read at the port the request
// came from and the stored endpoint stays: the repeat of a request with MOBIKE, a liveness
// request on a held successor with MOBIKE, and one on a held successor while Ze is behind
// a NAT.
func TestRFC7296UnadoptedSourceStillGetsTheResponse(t *testing.T) {
	for _, tc := range []erpCase{
		{
			name: "a repeated request with MOBIKE", rig: erpOwned,
			request: func(t *testing.T, r *erpRig) (raw, cached []byte) {
				r.sa.mobike.enabled = true
				return erpRepeat(t, r)
			},
		},
		{
			name: "a liveness request on a held successor with MOBIKE", rig: erpHeld,
			request: func(t *testing.T, r *erpRig) (raw, cached []byte) {
				r.sa.mobike.enabled = true
				return r.liveness(t), nil
			},
		},
		{
			name: "a liveness request on a held successor behind a NAT", rig: erpHeld,
			request: func(t *testing.T, r *erpRig) (raw, cached []byte) {
				r.sa.BehindNAT = true
				return r.liveness(t), nil
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.rig(t)
			raw, cached := tc.request(t, r)
			r.deliver(raw, r.sourceAddr)
			r.wantAtSource(t, raw, cached)
			r.wantSilence(t, r.stored, "the stored endpoint")
			r.wantStored(t)
		})
	}
}

// VALIDATES: AC-13. The response leaves from the socket the request arrived on, also when
// the SA itself sends from the other one.
// PREVENTS: a response from port 4500 to a request the peer sent to port 500. A NAT
// between them has no binding for that pair, and drops it.
//
// METHOD: the first request arrives on the NAT-T socket, so the SA sends from there. The
// next one comes from the same peer and arrives on the plain socket. Both sockets have one
// address, so the source port tells them apart.
//
// SCOPE: the port half of the rule. A response with the right port and another source
// address is not reached here.
//
// RFC requirement: RFC7296-2.11-3 positive -- RFC 7296 Section 2.11: "It MUST specify the
// address and port at which the request was received as the source address and port in the
// response." On an established SA that sends from the NAT-T socket, a new request and a
// repeated one that arrive on the plain IKE socket are each answered from the plain
// socket's port, without the non-ESP marker.
func TestRFC7296EstablishedResponseLeavesFromTheArrivalSocket(t *testing.T) {
	for _, tc := range []struct {
		name   string
		repeat bool
	}{{"a new request", false}, {"a repeated request", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ini, resp, ps := establishPSK(t)
			peer := mbTransport(t, "127.0.0.1:0", false)
			ikeTr := mbTransport(t, "127.0.0.1:0", false)
			nattTr := mbTransport(t, "127.0.0.1:0", true)
			from := nttPeerAddr(t, peer)
			resp.PeerCfg.LocalAddress = from.IP.String()
			resp.bindSockets(ikeTr, nattTr)
			arrive := func(raw []byte, on *transport.UDPTransport) {
				ps.handleOwnedInbound(resp, transport.Packet{
					Data: raw, RemoteAddr: from, LocalAddr: nttPeerAddr(t, on), NATT: on.IsNATT(),
				}, ikeTr, nil, slogutil.DiscardLogger())
			}

			request := mbInformational(t, ini, resp.ExpectedMsgID, false, nil)
			arrive(request, nattTr)
			if port, _ := nttSourcePortOf(t, peer); port != nttPort(t, nattTr) {
				t.Fatalf("setup: the first response left from port %d, want the NAT-T socket's %d", port, nttPort(t, nattTr))
			}
			if own, _ := resp.sendPath(ikeTr); own != nattTr {
				t.Fatal("setup: the SA does not send from the NAT-T socket, so there is no wrong socket to take")
			}

			if !tc.repeat {
				request = mbInformational(t, ini, resp.ExpectedMsgID, false, nil)
			}
			arrive(request, ikeTr)
			port, data := nttSourcePortOf(t, peer)
			if want := nttPort(t, ikeTr); port != want {
				t.Errorf("the response left from port %d, and the request arrived on port %d", port, want)
			}
			if bytes.HasPrefix(data, make([]byte, transport.NonESPMarkerLen)) {
				t.Fatal("the response to a request on the plain socket carries the non-ESP marker")
			}
			mbResponse(t, ini, data, parseMsg(t, request).Header.MessageID)
		})
	}
}

// erpForgedRepeat sends a forged repeat of the request Ze answered from the source, then
// the genuine repeat from there. The forgery is that request with the last octet of its
// checksum flipped, so it has the right SPIs, the cached Message ID and an Encrypted
// payload. The genuine repeat is the fence: it differs in that one octet.
func erpForgedRepeat(t *testing.T, r *erpRig) {
	t.Helper()
	before := r.sa.unauthenticatedDropCount()
	r.deliver(unprotTampered(r.first), r.sourceAddr)
	r.wantSilence(t, r.source, "a forged repeat, at the source it claims")
	r.wantSilence(t, r.stored, "a forged repeat, at the stored endpoint")
	if got := r.sa.unauthenticatedDropCount() - before; got != 1 {
		t.Errorf("a forged repeat raised the unauthenticated drop count by %d, want 1", got)
	}
	r.wantStored(t)

	r.deliver(r.first, r.sourceAddr)
	r.wantAtSource(t, r.first, r.answer)
	r.wantStored(t)
	if got := r.sa.unauthenticatedDropCount() - before; got != 1 {
		t.Errorf("the drop count rose by %d after the genuine repeat, want it kept at 1", got)
	}
}

// VALIDATES: AC-13. A forged repeat from another port draws nothing, moves nothing and
// counts one unauthenticated drop. The genuine repeat from that port is answered there.
// PREVENTS: one captured header aiming the cached response at a victim.
//
// METHOD: erpForgedRepeat, on each SA that answers a repeat. The source has the address of
// the stored endpoint and another port. The Linux file has the source with another address.
//
// RFC requirement: RFC7296-2.1-3 negative -- RFC 7296 Section 2.1: "The responder MUST never
// retransmit a response unless it receives a retransmission of the request." A datagram that
// is the answered request but for one octet of its checksum, from another port than the
// stored endpoint, is not that retransmission: Ze sends the cached response neither to that
// port nor to the stored endpoint, and counts one unauthenticated drop. This holds on an
// owned SA, on a held successor, and on an SA its owner loop has not adopted yet. The
// unaltered request from that port draws the cached response there.
func TestRFC7296ForgedRepeatFromAnotherSourceDrawsNothing(t *testing.T) {
	t.Run("an owned SA", func(t *testing.T) { erpForgedRepeat(t, erpOwned(t)) })
	t.Run("a held successor", func(t *testing.T) { erpForgedRepeat(t, erpHeld(t)) })
	t.Run("an SA the owner loop has not adopted", func(t *testing.T) { erpForgedRepeat(t, erpNotAdopted(t)) })
}
