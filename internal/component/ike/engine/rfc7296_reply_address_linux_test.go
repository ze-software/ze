// Design: docs/architecture/ike/ipsec-9-ikev2-eap-nat.md -- NAT traversal, reply to the observed endpoint
// Related: rfc7296_reply_port_test.go -- the same rule where the two endpoints differ by port
// Related: rfc7296_natt_test.go -- nttNATTLink, the loopback link the first test uses
// Related: rfc7296_handshake_reply_test.go -- hrpRig, and the same rule where the endpoints differ by port
// Related: rfc7296_established_reply_test.go -- erpForgedRepeat, and the forged repeat from another port
//
// This is a Linux file because Linux answers on the whole of 127.0.0.0/8 with no
// configuration. macOS answers on 127.0.0.1 alone.

//go:build linux

package engine

import (
	"bytes"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: the response to a request goes to the ADDRESS the request came from when
// the configured peer has another address and the same port.
// PREVENTS: a responder that takes the observed port and keeps the configured address. A
// test whose two endpoints share one address stays green for it.
//
// RFC requirement: RFC7296-2.11-2 negative -- RFC 7296 Section 2.11: an implementation "MUST
// respond to the address and port from which the request was received." The peer is
// configured at 127.0.0.2 and its request comes from 127.0.0.1, with one port for both. The
// socket bound at the configured address and port receives no response: the first datagram it
// reads is the one the test sends there after Ze has handled the request. A response to the
// request is read at its source.
func TestRFC7296ReplyGoesToTheRequestAddressNotTheConfiguredOne(t *testing.T) {
	log := slogutil.DiscardLogger()
	ini, resp, ps := establishPSK(t)
	// requester is bound on 127.0.0.1, and the link makes its port the configured one.
	requester, ikeTr, _ := nttNATTLink(t, resp)
	source := nttPeerAddr(t, requester)

	configured := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2), Port: source.Port}
	configuredConn, err := net.ListenUDP("udp4", configured)
	if err != nil {
		t.Fatalf("listen at the configured address %v: %v", configured, err)
	}
	t.Cleanup(func() { _ = configuredConn.Close() }) //nolint:errcheck // the socket dies with the test

	resp.PeerCfg.RemoteAddress = configured.IP.String()
	if got := resp.remoteUDPAddr(); got == nil || !sameUDPEndpoint(got, configured) {
		t.Fatalf("setup: the SA would send to %v before the request, want the configured %v", got, configured)
	}
	resp.bindSockets(ikeTr, nil)

	msgID := resp.ExpectedMsgID
	req := rtxIKEDelete(t, ini, msgID)
	ps.handleOwnedInbound(resp, transport.Packet{Data: req, RemoteAddr: source}, ikeTr, nil, log)

	// The response left before handleOwnedInbound returned. The sentinel leaves from the
	// same socket after it, so a response sent to this address is read first.
	if err := ikeTr.Send(rtxSentinel, configured); err != nil {
		t.Fatalf("send the sentinel to the configured address: %v", err)
	}
	if err := configuredConn.SetReadDeadline(time.Now().Add(rtxArrive)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	buf := make([]byte, 65535)
	n, _, err := configuredConn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("the sentinel never arrived at the configured address: %v", err)
	}
	if !bytes.Equal(buf[:n], rtxSentinel) {
		t.Fatalf("a %d-octet datagram went to the configured address %v, and the request came from %v",
			n, configured, source)
	}

	// Control: Ze did answer this request, so the silence above is not an absent response.
	raw := rtxRecv(t, requester)
	if raw == nil {
		t.Fatalf("no response reached %v, the address the request came from", source)
	}
	msg := parseMsg(t, raw)
	if msg.Header.Flags&wire.FlagResponse == 0 {
		t.Errorf("the datagram at the request's source is not a response (flags %#x)", msg.Header.Flags)
	}
	if msg.Header.MessageID != msgID {
		t.Errorf("the response carries Message ID %d, want the request's %d", msg.Header.MessageID, msgID)
	}
}

// VALIDATES: AC-12. The response to an IKE_AUTH goes to the ADDRESS the request came from
// when the configured peer has another address and the same port.
// PREVENTS: an IKE_AUTH response that keeps the configured address, which a peer whose NAT
// gave it another address after IKE_SA_INIT never hears.
//
// METHOD: IKE_SA_INIT comes from the configured address, because Ze finds the peer by it.
// IKE_AUTH names its SA by SPI, so it can come from another address.
//
// RFC requirement: RFC7296-2.11-2 negative -- RFC 7296 Section 2.11: an implementation "MUST
// respond to the address and port from which the request was received." The peer is
// configured at 127.0.0.2, and its IKE_AUTH comes from 127.0.0.1, with one port for both.
// The socket bound at the configured address and port receives no IKE_AUTH response: the
// first datagram it reads is the one the test sends there after Ze has handled the request.
// The response is read at the source of the request.
func TestRFC7296AuthResponseDoesNotReachTheConfiguredAddress(t *testing.T) {
	admitWithoutCookieChallenge(t)
	psk := maAuth(nil, nil)
	r := hrpStart(t, net.IPv4(127, 0, 0, 2).String(), testIKEGroup(), psk, psk)
	// The link makes the port of r.loopback the configured one.
	source := nttPeerAddr(t, r.loopback)
	configured := mbTransport(t, "127.0.0.2:"+strconv.Itoa(source.Port), false)
	configuredAddr := nttPeerAddr(t, configured)

	auth := r.authRequest(t, configured)
	sa := r.ps.getSA()
	if got := sa.remoteUDPAddr(); got == nil || !sameUDPEndpoint(got, configuredAddr) {
		t.Fatalf("setup: the SA would send to %v before IKE_AUTH, want the configured %v", got, configuredAddr)
	}

	r.deliver(t, auth, source)
	if got := imiDrain(t, configured, r.ze, configuredAddr, "IKE_AUTH from another address"); len(got) != 0 {
		t.Errorf("%d datagrams went to the configured address %v, and the IKE_AUTH came from %v",
			len(got), configuredAddr, source)
	}

	// Control: Ze did answer this request, so the silence above is not an absent response.
	hrpResponse(t, r.loopback, wire.ExchangeIKEAuth, 1)
	if sa.State != StateEstablished {
		t.Errorf("the SA is %v after IKE_AUTH, want established", sa.State)
	}
}

// VALIDATES: AC-13. A forged repeat from another ADDRESS with the port of the stored endpoint
// draws nothing, moves nothing and counts one unauthenticated drop. The genuine repeat from
// that address is answered there.
// PREVENTS: a Ze that compares the two ports alone. Both are 4500 when the victim runs IKE
// behind a NAT too, so one captured header would aim the cached response at it.
//
// METHOD: erpForgedRepeat, as in the test for another port, on each SA that answers a repeat.
//
// RFC requirement: RFC7296-2.1-3 negative -- RFC 7296 Section 2.1: "The responder MUST never
// retransmit a response unless it receives a retransmission of the request." A datagram that
// is the answered request but for one octet of its checksum, from another address than the
// stored endpoint and from the same port, is not that retransmission: Ze sends the cached
// response neither to that address nor to the stored endpoint, and counts one unauthenticated
// drop. This holds on an owned SA, on a held successor, and on an SA its owner loop has not
// adopted yet. The unaltered request from that address draws the cached response there.
func TestRFC7296ForgedRepeatFromAnotherAddressDrawsNothing(t *testing.T) {
	for _, tc := range []struct {
		name string
		rig  func(t *testing.T) *erpRig
	}{
		{"an owned SA", erpOwned},
		{"a held successor", erpHeld},
		{"an SA the owner loop has not adopted", erpNotAdopted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.rig(t)
			r.source = mbTransport(t, "127.0.0.2:"+strconv.Itoa(r.storedAddr.Port), false)
			r.sourceAddr = nttPeerAddr(t, r.source)
			erpForgedRepeat(t, r)
		})
	}
}

// anyAddress gives the rig a socket of Ze that is bound to every address, as Ze's NAT-T
// socket is when its peers share it, and returns where the peer sends. The address is not the
// configured one and not the one the kernel takes for a datagram to 127.0.0.1.
func (r *hrpRig) anyAddress(t *testing.T) *net.UDPAddr {
	t.Helper()
	r.ze = mbTransport(t, "0.0.0.0:0", false)
	return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2), Port: nttPort(t, r.ze)}
}

// hrpFrom reads the response at source and requires dest as its source address and port.
func hrpFrom(t *testing.T, source *transport.UDPTransport, dest *net.UDPAddr) []byte {
	t.Helper()
	answer := mbReceive(t, source)
	if answer.RemoteAddr == nil {
		t.Fatal("the response has no source address")
	}
	if !sameUDPEndpoint(answer.RemoteAddr, dest) {
		t.Errorf("the response came from %v, and the request was sent to %v", answer.RemoteAddr, dest)
	}
	return answer.Data
}

// askAt sends raw to dest from a port of its own, hands Ze the packet its socket read, and
// reads the response to the request of exchange and msgID.
func (r *hrpRig) askAt(t *testing.T, dest *net.UDPAddr, raw []byte, exchange uint8, msgID uint32) []byte {
	t.Helper()
	source, _ := hrpMapped(t)
	if err := source.Send(raw, dest); err != nil {
		t.Fatalf("send the request to %v: %v", dest, err)
	}
	pkt := mbReceive(t, r.ze)
	mbEndpoint(t, pkt.LocalAddr, dest)
	r.dispatch(t, pkt)
	got := hrpFrom(t, source, dest)
	hdr := parseMsg(t, got).Header
	if hdr.Flags&wire.FlagResponse == 0 || hdr.ExchangeType != exchange || hdr.MessageID != msgID {
		t.Errorf("read exchange %d, Message ID %d, flags %#x, want the response to exchange %d with %d",
			hdr.ExchangeType, hdr.MessageID, hdr.Flags, exchange, msgID)
	}
	return got
}

// VALIDATES: during the handshake, each response leaves from the address the request was
// sent to, when Ze's socket is bound to every address.
// PREVENTS: a responder on a router with several addresses whose answers leave from the one
// the kernel's route picks. A NAT drops them, and so does a peer that checks the source.
//
// METHOD: every request crosses a real socket to 127.0.0.2. The peer is at 127.0.0.1, so a
// response with no source of its own leaves from 127.0.0.1, which is also the configured
// local address. The packet Ze's socket read is the one it handles, so the arrival address
// comes from the kernel and not from the test.
//
// RFC requirement: RFC7296-2.11-3 positive -- RFC 7296 Section 2.11: "It MUST specify the
// address and port at which the request was received as the source address and port in the
// response." Ze's socket is bound to 0.0.0.0, and each request is sent to 127.0.0.2. Each of
// these responses has 127.0.0.2 and the port of that socket as its source: the COOKIE
// challenge, the refusal of an IKE_SA_INIT, the IKE_SA_INIT response, its repeat, the IKE_AUTH
// response, its repeat, the refusal of an IKE_AUTH with AUTHENTICATION_FAILED and with
// UNEXPECTED_NAT_DETECTED, the first EAP request, a later EAP round, and each of two
// authentication rounds.
func TestRFC7296HandshakeResponsesLeaveFromTheRequestDestination(t *testing.T) {
	peerIP := net.IPv4(127, 0, 0, 1).String()
	psk := maAuth(nil, nil)
	const saInit, auth = wire.ExchangeIKESAInit, wire.ExchangeIKEAuth

	t.Run("COOKIE challenge", func(t *testing.T) {
		resetCookieSecret(t)
		withCookieThreshold(t, 0)
		r := hrpStart(t, peerIP, testIKEGroup(), psk, psk)
		got := r.askAt(t, r.anyAddress(t), r.ini.InitiatorSAInitMsg, saInit, 0)
		if notifyOf(parseMsg(t, got).Payloads, wire.NotifyCookie) == nil {
			t.Error("the response carries no COOKIE, so this is not the challenge")
		}
	})

	t.Run("IKE_SA_INIT refusal", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		offer := testIKEGroup()
		offer.Proposals[0].Hash = ipsec.HashSHA512
		r := hrpStart(t, peerIP, offer, psk, psk)
		got := r.askAt(t, r.anyAddress(t), r.ini.InitiatorSAInitMsg, saInit, 0)
		if notifyOf(parseMsg(t, got).Payloads, wire.NotifyNoProposalChosen) == nil {
			t.Error("the response carries no NO_PROPOSAL_CHOSEN, so this is not the refusal")
		}
	})

	t.Run("pre-shared key", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		r := hrpStart(t, peerIP, testIKEGroup(), psk, psk)
		dest := r.anyAddress(t)
		t.Run("IKE_SA_INIT response", func(t *testing.T) {
			r.askAt(t, dest, r.ini.InitiatorSAInitMsg, saInit, 0)
		})
		request := r.initiatorReads(t)
		t.Run("repeated IKE_SA_INIT", func(t *testing.T) {
			r.askAt(t, dest, r.ini.InitiatorSAInitMsg, saInit, 0)
		})
		t.Run("IKE_AUTH response", func(t *testing.T) { r.askAt(t, dest, request, auth, 1) })
		if got := r.ps.getSA().State; got != StateEstablished {
			t.Fatalf("the SA is %v after IKE_AUTH, want established", got)
		}
		t.Run("repeated IKE_AUTH", func(t *testing.T) { r.askAt(t, dest, request, auth, 1) })
	})

	t.Run("IKE_AUTH refusal", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		other := maAuth(nil, nil)
		other.PSK = "another-secret"
		r := hrpStart(t, peerIP, testIKEGroup(), psk, other)
		dest := r.anyAddress(t)
		r.askAt(t, dest, r.ini.InitiatorSAInitMsg, saInit, 0)
		got := r.askAt(t, dest, r.initiatorReads(t), auth, 1)
		if types := errNotifyIn(t, r.ini, got); len(types) != 1 || types[0] != wire.NotifyAuthenticationFailed {
			t.Errorf("the response carries the notifies %v, want AUTHENTICATION_FAILED alone", types)
		}
	})

	t.Run("IKE_AUTH refusal for a translated address", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		r := hrpStart(t, peerIP, testIKEGroup(), psk, psk)
		dest := r.anyAddress(t)
		r.askAt(t, dest, r.ini.InitiatorSAInitMsg, saInit, 0)
		r.initiatorReads(t)
		got := r.askAt(t, dest, r.translatedAuth(t), auth, 1)
		if types := errNotifyIn(t, r.ini, got); len(types) != 1 || types[0] != wire.NotifyUnexpectedNATDetected {
			t.Errorf("the response carries the notifies %v, want UNEXPECTED_NAT_DETECTED alone", types)
		}
	})

	t.Run("EAP", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		autLoadPKI(t)
		eapAuth := ipsec.AuthConfig{
			Mode: ipsec.AuthEAPMSCHAPv2, PSK: "eap-pass", Certificate: autCertName, CACertificate: autCAName,
		}
		r := hrpStart(t, peerIP, testIKEGroup(), eapAuth, eapAuth)
		dest := r.anyAddress(t)
		r.askAt(t, dest, r.ini.InitiatorSAInitMsg, saInit, 0)
		opening := eaprtxReadRequest(t, r.ini, r.askAt(t, dest, r.initiatorReads(t), auth, 1))
		later := eaprtxReadRequest(t, r.ini, r.askAt(t, dest, r.initiatorReads(t), auth, 2))
		if later.Identifier == opening.Identifier {
			t.Error("the second response repeats the first EAP request, so it is not a later round")
		}
	})

	t.Run("two authentication rounds", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		r := hrpStart(t, peerIP, testIKEGroup(), maAuth(maIniLocal(), nil), maAuth(nil, maRespRemote()))
		dest := r.anyAddress(t)
		r.askAt(t, dest, r.ini.InitiatorSAInitMsg, saInit, 0)
		r.askAt(t, dest, r.initiatorReads(t), auth, 1)
		if got := r.ps.getSA().State; got != StateAuthReceived {
			t.Fatalf("the SA is %v after the first round, want it to wait for the second", got)
		}
		r.askAt(t, dest, r.initiatorReads(t), auth, 2)
		if got := r.ps.getSA().State; got != StateEstablished {
			t.Errorf("the SA is %v after the second round, want established", got)
		}
	})
}

// VALIDATES: the INVALID_IKE_SPI answer leaves from the address the request was sent to, when
// Ze's socket is bound to every address.
// PREVENTS: a peer that holds an SA Ze has lost not hearing so from a router with several
// addresses, and waiting for its own liveness check to fail.
//
// METHOD: as in the test for the handshake, with a request that names an SA Ze does not hold
// and an empty SA table. It runs on the plain socket and on the NAT-T one.
//
// RFC requirement: RFC7296-2.11-3 positive -- RFC 7296 Section 2.11: "It MUST specify the
// address and port at which the request was received as the source address and port in the
// response." Ze's socket is bound to 0.0.0.0. A request that names an IKE SA Ze does not hold
// is sent to 127.0.0.2, and its INVALID_IKE_SPI response has 127.0.0.2 and the port of that
// socket as its source, on the plain IKE socket and on the NAT-T socket.
func TestRFC7296OutOfSAResponseLeavesFromTheRequestDestination(t *testing.T) {
	for _, tc := range []struct {
		name string
		natt bool
	}{{"the IKE socket", false}, {"the NAT-T socket", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ze := mbTransport(t, "0.0.0.0:0", tc.natt)
			source := mbTransport(t, "127.0.0.1:0", tc.natt)
			dest := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2), Port: nttPort(t, ze)}
			ispi, rspi := ntfSPI(0x12), ntfSPI(0x92)
			raw := ntfRequest(ispi, rspi, wire.ExchangeInformational, 7, false)
			if tc.natt {
				raw = transport.AddNonESPMarker(raw)
			}
			if err := source.Send(raw, dest); err != nil {
				t.Fatalf("send the request to %v: %v", dest, err)
			}
			pkt := mbReceive(t, ze)
			mbEndpoint(t, pkt.LocalAddr, dest)
			limiter := newOutboundNotifyLimiter(unprotectedNotifyRate, unprotectedNotifyBurst)
			deliverDatagram(pkt, ispi, rspi, tc.natt, NewSATable(), ze, limiter, slogutil.DiscardLogger())

			answer := parseMsg(t, hrpFrom(t, source, dest))
			if answer.Header.Flags&wire.FlagResponse == 0 {
				t.Errorf("the datagram is not a response (flags %#x)", answer.Header.Flags)
			}
			if notifyOf(answer.Payloads, wire.NotifyInvalidIKESPI) == nil {
				t.Error("the response carries no INVALID_IKE_SPI")
			}
		})
	}
}
