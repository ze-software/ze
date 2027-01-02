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

// deliver hands raw to Ze as the dispatch goroutine does: an IKE_SA_INIT that names no SA
// goes through the admission of a configured peer, and the rest goes to the SA.
func (r *hrpRig) deliver(t *testing.T, raw []byte, from *net.UDPAddr) {
	t.Helper()
	pkt := transport.Packet{Data: raw, RemoteAddr: from, LocalAddr: nttPeerAddr(t, r.ze)}
	if sa := r.ps.getSA(); sa != nil {
		handleInbound(sa, pkt, r.table, r.ze, slogutil.DiscardLogger())
		return
	}
	if !tryResponderSAInit(pkt, r.ini.InitiatorSPI, [8]byte{}, r.table, r.ze, slogutil.DiscardLogger()) {
		t.Fatalf("Ze did not take the IKE_SA_INIT from %v", from)
	}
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
// IKE_AUTH, the first EAP request, a later EAP round, and the first of two authentication
// rounds.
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
}
