// Design: docs/architecture/ike/ipsec-14-responder.md -- the responder's answers before the SA is established
// Related: rfc7296_established_reply_test.go -- the same rule on an established SA
// Related: rfc7296_reply_address_linux_test.go -- the endpoint that differs by address

package engine

import (
	"bytes"
	"net"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// hrpRig is an initiator that has built its IKE_SA_INIT, and the session of the `respond`
// peer that is to answer it. loopback is bound on 127.0.0.1, at the port Ze takes for the
// configured peer.
type hrpRig struct {
	ps              *PeerSession
	ini             *SA
	iniTable, table *SATable
	loopback, ze    *transport.UDPTransport
}

// hrpStart builds the rig for a peer configured at peerIP. offer is what the initiator
// proposes, and Ze accepts testIKEGroup.
func hrpStart(t *testing.T, peerIP string, offer ipsec.IKEGroup, iniAuth, respAuth ipsec.AuthConfig) *hrpRig {
	t.Helper()
	r := &hrpRig{iniTable: NewSATable(), table: NewSATable()}
	r.loopback, r.ze = rtxPeerLink(t)
	zeIP := nttPeerAddr(t, r.ze).IP.String()
	iniPeer, _ := autPeers(iniAuth)
	_, respPeer := autPeers(respAuth)
	iniPeer.LocalAddress, iniPeer.RemoteAddress = peerIP, zeIP
	respPeer.LocalAddress, respPeer.RemoteAddress = zeIP, peerIP

	ini, err := newInitiatorSA("ze", iniPeer, offer, testESPGroup())
	if err != nil {
		t.Fatalf("newInitiatorSA: %v", err)
	}
	r.iniTable.Insert(ini)
	ini.InitiatorSAInitMsg = buildSAInitRequest(ini, offer)
	ini.State = StateSAInitSent
	r.ini = ini
	r.ps = &PeerSession{peerName: "ze", peerCfg: respPeer, ikeGroup: testIKEGroup(), espGroup: testESPGroup()}
	setActivePeers(map[string]*PeerSession{"ze": r.ps})
	t.Cleanup(func() { setActivePeers(nil) })
	return r
}

// hrpMapped opens the socket a NAT stands for: the configured address, and another port.
func hrpMapped(t *testing.T) (*transport.UDPTransport, *net.UDPAddr) {
	t.Helper()
	source := mbTransport(t, "127.0.0.1:0", false)
	return source, nttPeerAddr(t, source)
}

// deliver hands raw to Ze as a datagram that came from the address from.
func (r *hrpRig) deliver(t *testing.T, raw []byte, from *net.UDPAddr) {
	t.Helper()
	r.dispatch(t, transport.Packet{Data: raw, RemoteAddr: from, LocalAddr: nttPeerAddr(t, r.ze)})
}

// dispatch hands pkt to Ze as the dispatch goroutine does: an IKE_SA_INIT that names no SA
// goes through the admission of a configured peer, and the rest goes to the SA.
func (r *hrpRig) dispatch(t *testing.T, pkt transport.Packet) {
	t.Helper()
	if sa := r.ps.getSA(); sa != nil {
		handleInbound(sa, pkt, r.table, r.ze, slogutil.DiscardLogger())
		return
	}
	if !tryResponderSAInit(pkt, r.ini.InitiatorSPI, [8]byte{}, r.table, r.ze, slogutil.DiscardLogger()) {
		t.Fatalf("Ze did not take the IKE_SA_INIT from %v", pkt.RemoteAddr)
	}
}

// receive hands raw to Ze through deliverDatagram, where both receive loops of Ze hand over
// a datagram. That function finds the SA itself, by the SPIs of the header.
func (r *hrpRig) receive(t *testing.T, raw []byte, from *net.UDPAddr) {
	t.Helper()
	pkt := transport.Packet{Data: raw, RemoteAddr: from, LocalAddr: nttPeerAddr(t, r.ze)}
	limiter := newOutboundNotifyLimiter(unprotectedNotifyRate, unprotectedNotifyBurst)
	deliverDatagram(pkt, [8]byte(raw[0:8]), [8]byte(raw[8:16]), false, r.table, r.ze, limiter, slogutil.DiscardLogger())
}

// translatedAuth is an IKE_AUTH request of the initiator that says no NAT is on the path:
// its NO_NATS_ALLOWED names the configured address and port. From any other source, Ze
// refuses it with UNEXPECTED_NAT_DETECTED before it reads the rest.
func (r *hrpRig) translatedAuth(t *testing.T) []byte {
	t.Helper()
	tuple := mbNoNATs(nttPeerAddr(t, r.loopback), nttPeerAddr(t, r.ze))
	raw, err := buildEncryptedMessageEx(r.ini,
		[]wire.PayloadEntry{mbNotify(wire.NotifyNoNATsAllowed, tuple)}, 1, wire.ExchangeIKEAuth, initiatorFlag(r.ini))
	if err != nil {
		t.Fatalf("build the IKE_AUTH request: %v", err)
	}
	return raw
}

// initiatorReads gives the initiator Ze's latest response and answers its next request.
// It reads the response from the SA and not from a socket, so a response that went to the
// wrong place fails its own case alone.
func (r *hrpRig) initiatorReads(t *testing.T) []byte {
	t.Helper()
	sa := r.ps.getSA()
	if sa == nil {
		t.Fatal("setup: Ze created no SA for the IKE_SA_INIT")
	}
	handleInbound(r.ini, transport.Packet{Data: sa.LastSentMsg}, r.iniTable, nil, slogutil.DiscardLogger())
	if r.ini.State == StateDead {
		t.Fatal("setup: the initiator refused Ze's response")
	}
	return r.ini.LastSentMsg
}

// authRequest runs IKE_SA_INIT from the address of source, reads its response there, and
// answers the initiator's first IKE_AUTH request.
func (r *hrpRig) authRequest(t *testing.T, source *transport.UDPTransport) []byte {
	t.Helper()
	r.deliver(t, r.ini.InitiatorSAInitMsg, nttPeerAddr(t, source))
	hrpResponse(t, source, wire.ExchangeIKESAInit, 0)
	return r.initiatorReads(t)
}

// hrpResponse reads, at a socket, the response to the request of exchange and msgID.
func hrpResponse(t *testing.T, at *transport.UDPTransport, exchange uint8, msgID uint32) []byte {
	t.Helper()
	raw := rtxRecv(t, at)
	if raw == nil {
		t.Fatalf("no response reached %v, the address and port the request came from", at.LocalAddr())
	}
	hdr := parseMsg(t, raw).Header
	if hdr.Flags&wire.FlagResponse == 0 {
		t.Errorf("the datagram at the source of the request is not a response (flags %#x)", hdr.Flags)
	}
	if hdr.ExchangeType != exchange || hdr.MessageID != msgID {
		t.Errorf("the response is exchange %d with Message ID %d, want exchange %d with %d",
			hdr.ExchangeType, hdr.MessageID, exchange, msgID)
	}
	return raw
}

// ask delivers raw from a port no earlier request came from, and reads its response there.
func (r *hrpRig) ask(t *testing.T, raw []byte, exchange uint8, msgID uint32) []byte {
	t.Helper()
	source, from := hrpMapped(t)
	r.deliver(t, raw, from)
	return hrpResponse(t, source, exchange, msgID)
}

// VALIDATES: AC-12. During the handshake, each of the responses below goes to the address
// and port its own request came from.
// PREVENTS: one of the places the responder answers from reading the configured endpoint,
// which a peer behind a NAT never hears.
//
// METHOD: the peer is configured at 127.0.0.1 with one port. Every request comes from a
// port of its own at that address, as from a NAT that maps each one anew, so the source of
// this request is not the source of an earlier one. An IKE_SA_INIT enters through
// tryResponderSAInit, which finds the peer by its address. Each response is read at the
// socket its request came from.
//
// RFC requirement: RFC7296-2.11-2 positive -- RFC 7296 Section 2.11: an implementation
// "MUST respond to the address and port from which the request was received." A responder
// whose peer is configured at another port answers at the port this request came from,
// where no earlier request came from, with each of these responses: the COOKIE challenge, the refusal of an IKE_SA_INIT, the
// IKE_SA_INIT response, its repeat, the IKE_AUTH response, its repeat, the refusal of an
// IKE_AUTH with AUTHENTICATION_FAILED and with UNEXPECTED_NAT_DETECTED, the first EAP
// request, a later EAP round, and each of two authentication rounds.
func TestRFC7296HandshakeResponsesReachTheRequestSource(t *testing.T) {
	peerIP := net.IPv4(127, 0, 0, 1).String()
	psk := maAuth(nil, nil)

	t.Run("COOKIE challenge", func(t *testing.T) {
		resetCookieSecret(t)
		withCookieThreshold(t, 0)
		r := hrpStart(t, peerIP, testIKEGroup(), psk, psk)
		got := r.ask(t, r.ini.InitiatorSAInitMsg, wire.ExchangeIKESAInit, 0)
		if notifyOf(parseMsg(t, got).Payloads, wire.NotifyCookie) == nil {
			t.Error("the response carries no COOKIE, so this is not the challenge")
		}
	})

	t.Run("IKE_SA_INIT refusal", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		offer := testIKEGroup()
		offer.Proposals[0].Hash = ipsec.HashSHA512
		r := hrpStart(t, peerIP, offer, psk, psk)
		got := r.ask(t, r.ini.InitiatorSAInitMsg, wire.ExchangeIKESAInit, 0)
		if notifyOf(parseMsg(t, got).Payloads, wire.NotifyNoProposalChosen) == nil {
			t.Error("the response carries no NO_PROPOSAL_CHOSEN, so this is not the refusal")
		}
	})

	t.Run("pre-shared key", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		r := hrpStart(t, peerIP, testIKEGroup(), psk, psk)
		t.Run("IKE_SA_INIT response", func(t *testing.T) {
			r.ask(t, r.ini.InitiatorSAInitMsg, wire.ExchangeIKESAInit, 0)
		})
		auth := r.initiatorReads(t)
		sa := r.ps.getSA()
		if configured := sa.remoteUDPAddr(); configured == nil || !sameUDPEndpoint(configured, nttPeerAddr(t, r.loopback)) {
			t.Fatalf("setup: the SA would send to %v, want the configured %v", configured, r.loopback.LocalAddr())
		}
		sent := bytes.Clone(sa.LastSentMsg)
		t.Run("repeated IKE_SA_INIT", func(t *testing.T) {
			got := r.ask(t, r.ini.InitiatorSAInitMsg, wire.ExchangeIKESAInit, 0)
			if !bytes.Equal(got, sent) {
				t.Error("the response to the repeated IKE_SA_INIT is not the first one")
			}
		})
		t.Run("IKE_AUTH response", func(t *testing.T) {
			r.ask(t, auth, wire.ExchangeIKEAuth, 1)
		})
		if sa.State != StateEstablished {
			t.Fatalf("the SA is %v after IKE_AUTH, want established", sa.State)
		}
		sent = bytes.Clone(sa.LastSentMsg)
		t.Run("repeated IKE_AUTH", func(t *testing.T) {
			got := r.ask(t, auth, wire.ExchangeIKEAuth, 1)
			if !bytes.Equal(got, sent) {
				t.Error("the response to the repeated IKE_AUTH is not the first one")
			}
		})
	})

	t.Run("IKE_AUTH refusal", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		other := maAuth(nil, nil)
		other.PSK = "another-secret"
		r := hrpStart(t, peerIP, testIKEGroup(), psk, other)
		first, _ := hrpMapped(t)
		got := r.ask(t, r.authRequest(t, first), wire.ExchangeIKEAuth, 1)
		if types := errNotifyIn(t, r.ini, got); len(types) != 1 || types[0] != wire.NotifyAuthenticationFailed {
			t.Errorf("the response carries the notifies %v, want AUTHENTICATION_FAILED alone", types)
		}
	})

	t.Run("IKE_AUTH refusal for a translated address", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		r := hrpStart(t, peerIP, testIKEGroup(), psk, psk)
		first, _ := hrpMapped(t)
		r.authRequest(t, first)
		got := r.ask(t, r.translatedAuth(t), wire.ExchangeIKEAuth, 1)
		if types := errNotifyIn(t, r.ini, got); len(types) != 1 || types[0] != wire.NotifyUnexpectedNATDetected {
			t.Errorf("the response carries the notifies %v, want UNEXPECTED_NAT_DETECTED alone", types)
		}
	})

	t.Run("EAP", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		autLoadPKI(t)
		auth := ipsec.AuthConfig{
			Mode: ipsec.AuthEAPMSCHAPv2, PSK: "eap-pass", Certificate: autCertName, CACertificate: autCAName,
		}
		r := hrpStart(t, peerIP, testIKEGroup(), auth, auth)
		first, _ := hrpMapped(t)
		opening := eaprtxReadRequest(t, r.ini, r.ask(t, r.authRequest(t, first), wire.ExchangeIKEAuth, 1))
		later := eaprtxReadRequest(t, r.ini, r.ask(t, r.initiatorReads(t), wire.ExchangeIKEAuth, 2))
		if later.Identifier == opening.Identifier {
			t.Error("the second response repeats the first EAP request, so it is not a later round")
		}
	})

	t.Run("first of two authentication rounds", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		r := hrpStart(t, peerIP, testIKEGroup(), maAuth(maIniLocal(), nil), maAuth(nil, maRespRemote()))
		first, _ := hrpMapped(t)
		r.ask(t, r.authRequest(t, first), wire.ExchangeIKEAuth, 1)
		if got := r.ps.getSA().State; got != StateAuthReceived {
			t.Errorf("the SA is %v after the first round, want it to wait for the second", got)
		}
	})

	t.Run("second of two authentication rounds", func(t *testing.T) {
		admitWithoutCookieChallenge(t)
		r := hrpStart(t, peerIP, testIKEGroup(), maAuth(maIniLocal(), nil), maAuth(nil, maRespRemote()))
		first, firstAddr := hrpMapped(t)
		r.deliver(t, r.authRequest(t, first), firstAddr)
		if got := r.ps.getSA().State; got != StateAuthReceived {
			t.Fatalf("setup: the SA is %v after the first round, want it to wait for the second", got)
		}
		r.ask(t, r.initiatorReads(t), wire.ExchangeIKEAuth, 2)
		if got := r.ps.getSA().State; got != StateEstablished {
			t.Errorf("the SA is %v after the second round, want established", got)
		}
	})
}

// hrpHalfOpen is a rig whose IKE_SA_INIT Ze answered, with that response. The request came
// from first, and it entered through receive.
func hrpHalfOpen(t *testing.T) (r *hrpRig, first *transport.UDPTransport, answer []byte) {
	t.Helper()
	admitWithoutCookieChallenge(t)
	psk := maAuth(nil, nil)
	r = hrpStart(t, net.IPv4(127, 0, 0, 1).String(), testIKEGroup(), psk, psk)
	first, firstAddr := hrpMapped(t)
	r.receive(t, r.ini.InitiatorSAInitMsg, firstAddr)
	return r, first, hrpResponse(t, first, wire.ExchangeIKESAInit, 0)
}

// VALIDATES: the same IKE_SA_INIT again draws the same response again, and opens no second SA.
// PREVENTS: a comparison with the stored request that refuses the repeat of a peer whose
// first response was lost. That peer could then never finish its handshake.
//
// METHOD: both copies enter through deliverDatagram. The second one comes from another
// port, because a repeat has to be the same from the IKE header on and not in its UDP header.
//
// RFC requirement: RFC7296-2.1-3 positive -- RFC 7296 Section 2.1: "The responder MUST never
// retransmit a response unless it receives a retransmission of the request." The octets of
// the IKE_SA_INIT that opened a half-open SA, received again from another port, draw the
// first IKE_SA_INIT response there, byte for byte. Ze still holds one SA.
func TestRFC7296RepeatedSAInitDrawsTheSameResponse(t *testing.T) {
	r, _, answer := hrpHalfOpen(t)
	source, from := hrpMapped(t)
	r.receive(t, r.ini.InitiatorSAInitMsg, from)
	if got := hrpResponse(t, source, wire.ExchangeIKESAInit, 0); !bytes.Equal(got, answer) {
		t.Error("the response to the repeated IKE_SA_INIT is not the first one")
	}
	if got := r.table.Len(); got != 1 {
		t.Errorf("Ze holds %d SAs after the repeat, want 1", got)
	}
}

// hrpOtherNonce is the IKE_SA_INIT of the rig with one octet of its nonce changed.
func hrpOtherNonce(t *testing.T, r *hrpRig) []byte {
	t.Helper()
	raw := bytes.Clone(r.ini.InitiatorSAInitMsg)
	at := bytes.Index(raw, r.ini.LocalNonce)
	if at < 0 {
		t.Fatal("setup: the IKE_SA_INIT does not hold the initiator's nonce")
	}
	raw[at] ^= 0xff
	return raw
}

// hrpBareHeader is an IKE_SA_INIT request of 28 octets, with the initiator SPI of the rig.
func hrpBareHeader(_ *testing.T, r *hrpRig) []byte {
	return ntfRequest(r.ini.InitiatorSPI, [8]byte{}, wire.ExchangeIKESAInit, 0, false)
}

// VALIDATES: an IKE_SA_INIT that is not the one a half-open SA answered draws nothing, also
// when it carries the SPIs of that SA.
// PREVENTS: a header of 28 octets with a known SPI drawing the whole IKE_SA_INIT response to
// an address its sender chose, and a second initiator reading a response to another nonce.
//
// METHOD: each request enters through deliverDatagram from a port of its own. Ze's own
// socket then writes a sentinel to that port and to the port of the first request, and the
// sentinel is the first datagram read there. The intact repeat from the same port is the
// control: it is answered. One octet of the nonce is all that tells the two apart in the
// first two cases. A request without a responder SPI is judged where Ze looks for its SA. One
// with the responder SPI of the SA reaches that SA, which judges it.
//
// RFC requirement: RFC7296-2.1-3 negative -- RFC 7296 Section 2.1: "The responder MUST never
// retransmit a response unless it receives a retransmission of the request." An IKE_SA_INIT
// request with the initiator SPI of a half-open SA and another nonce, and a bare IKE_SA_INIT
// header with that SPI, are not that retransmission. Each draws no datagram at the port it
// came from, and none at the port of the first request, with a responder SPI of zero and with
// the responder SPI of the SA. The half-open SA stays, and the first request repeated from
// the same port then draws the first response.
func TestRFC7296AnotherSAInitWithTheSameSPIDrawsNothing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		build   func(t *testing.T, r *hrpRig) []byte
		bothSPI bool
	}{
		{"another nonce", hrpOtherNonce, false},
		{"another nonce, with both SPIs of the SA", hrpOtherNonce, true},
		{"a bare header", hrpBareHeader, false},
		{"a bare header, with both SPIs of the SA", hrpBareHeader, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, first, answer := hrpHalfOpen(t)
			sa := r.ps.getSA()
			raw := tc.build(t, r)
			if tc.bothSPI {
				copy(raw[8:16], sa.ResponderSPI[:])
			}
			source, from := hrpMapped(t)
			r.receive(t, raw, from)
			if got := imiDrain(t, source, r.ze, from, tc.name); len(got) != 0 {
				t.Errorf("%s: %d datagrams went to its source %v, want none", tc.name, len(got), from)
			}
			if got := imiDrain(t, first, r.ze, nttPeerAddr(t, first), tc.name); len(got) != 0 {
				t.Errorf("%s: %d datagrams went to the source of the first request, want none", tc.name, len(got))
			}
			if r.ps.getSA() != sa || sa.State != StateSAInitReceived {
				t.Errorf("%s: the half-open SA did not stay as it was (state %v)", tc.name, sa.State)
			}

			r.receive(t, r.ini.InitiatorSAInitMsg, from)
			if got := hrpResponse(t, source, wire.ExchangeIKESAInit, 0); !bytes.Equal(got, answer) {
				t.Error("control: the intact repeat did not draw the first response")
			}
		})
	}
}

// VALIDATES: a second initiator that chose the SPI of an established SA is served, and a
// late repeat of the IKE_SA_INIT that opened that SA draws nothing.
// PREVENTS: a lookup by initiator SPI alone. It gave the second initiator's request to the
// first one's SA, which dropped it, for as long as that SA lived.
//
// RFC 7296 Section 2.1: "It is not sufficient to use the initiator's SPI and/or IP address to
// differentiate between these three cases because two different peers behind a single NAT
// could choose the same initiator SPI. Instead, a robust responder will do the IKE SA lookup
// using the whole packet, its hash, or the Ni payload."
//
// METHOD: the first initiator completes its handshake, and the session then holds its SA as
// the owner loop does. The second one has the same address and the same initiator SPI. Its
// IKE_SA_INIT and its IKE_AUTH enter through deliverDatagram, and each response is read at
// the port that request came from.
//
// SCOPE: one address is one configured peer, and a peer has one half-open handshake at a
// time. A second initiator at that address is therefore served once the first is done.
func TestRFC7296SecondInitiatorWithTheSameSPIIsServed(t *testing.T) {
	r, first, _ := hrpHalfOpen(t)
	firstAddr := nttPeerAddr(t, first)
	r.receive(t, r.initiatorReads(t), firstAddr)
	hrpResponse(t, first, wire.ExchangeIKEAuth, 1)
	owned := r.ps.getSA()
	if owned.State != StateEstablished {
		t.Fatalf("setup: the first SA is %v, want established", owned.State)
	}
	// What runResponder and the owner loop do when they adopt the SA.
	r.ps.supersede = make(chan struct{}, 1)
	r.ps.responderBusy.Store(false)
	r.ps.ownedSA.Store(owned)

	other, err := newInitiatorSA("ze", r.ini.PeerCfg, testIKEGroup(), testESPGroup())
	if err != nil {
		t.Fatalf("newInitiatorSA: %v", err)
	}
	other.InitiatorSPI = r.ini.InitiatorSPI
	otherTable := NewSATable()
	otherTable.Insert(other)
	other.InitiatorSAInitMsg = buildSAInitRequest(other, testIKEGroup())
	other.State = StateSAInitSent

	source, from := hrpMapped(t)
	r.receive(t, other.InitiatorSAInitMsg, from)
	answer := hrpResponse(t, source, wire.ExchangeIKESAInit, 0)
	hdr := parseMsg(t, answer).Header
	if hdr.InitiatorSPI != other.InitiatorSPI || hdr.ResponderSPI == owned.ResponderSPI {
		t.Errorf("the response names the SPIs %x and %x, want the initiator's %x and not the first SA's %x",
			hdr.InitiatorSPI, hdr.ResponderSPI, other.InitiatorSPI, owned.ResponderSPI)
	}

	// Two SAs now share the initiator SPI, and each repeat belongs to one of them.
	r.receive(t, other.InitiatorSAInitMsg, from)
	if got := hrpResponse(t, source, wire.ExchangeIKESAInit, 0); !bytes.Equal(got, answer) {
		t.Error("the repeat of the second initiator's IKE_SA_INIT did not draw its own response")
	}
	r.receive(t, r.ini.InitiatorSAInitMsg, firstAddr)
	if got := imiDrain(t, first, r.ze, firstAddr, "a late repeat"); len(got) != 0 {
		t.Errorf("a repeat of the IKE_SA_INIT of an established SA drew %d datagrams, want none", len(got))
	}

	handleInbound(other, transport.Packet{Data: answer}, otherTable, nil, slogutil.DiscardLogger())
	r.receive(t, other.LastSentMsg, from)
	hrpResponse(t, source, wire.ExchangeIKEAuth, 1)
	second := r.ps.getPendingSA()
	if second == nil || second.State != StateEstablished {
		t.Fatal("the second initiator's IKE_AUTH did not establish an SA")
	}
	if r.ps.getSA() != owned || owned.State != StateEstablished {
		t.Error("the second initiator's handshake changed the first SA")
	}
}
