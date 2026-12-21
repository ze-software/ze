// Design: docs/architecture/ike/ipsec-9-ikev2-eap-nat.md -- EAP-TLS over TLS 1.3
// RFC: standards/rfc/short/rfc9190.md -- EAP-TLS 1.3, protected success result indication (Section 2.5)
//
// RFC 9190 Section 2.5 adds one packet to a successful EAP-TLS 1.3 conversation
// that RFC 5216 never had:
//
//	"When an EAP-TLS server has successfully processed the TLS client Finished
//	and sent its last handshake message (Finished or a post-handshake message),
//	it sends an encrypted TLS record with application data 0x00.  The encrypted
//	TLS record with application data 0x00 is a protected success result
//	indication, as defined in [RFC3748].  After sending an EAP-Request that
//	contains the protected success result indication, the EAP-TLS server must
//	not send any more EAP-Requests and may only send an EAP-Success.  The
//	EAP-TLS server MUST NOT send an encrypted TLS record with application data
//	0x00 before it has successfully processed the client Finished and sent its
//	last handshake message."
//
// rfc5216_success_flight_test.go pins the TLS 1.2 closing flight, which this
// section replaces on TLS 1.3. This file pins the TLS 1.3 one.
//
// MEASURED DISCRIMINATION, 2026-08-12: with tlsMethod.indicateSuccess forced to
// return nothing, TestEAPTLS13SendsProtectedSuccessIndication and
// TestEAPTLSIssuesNoUnredeemableSessionTicket both FAIL. The two
// negative-polarity tests stay green, which is the shape of every assertion
// about an ABSENCE and is stated on each of them rather than papered over
// (ai/rules/interop-and-goal-validation.md, "Prove the test discriminates").
//
// VALIDATES: the authenticator's last EAP-Request carries one encrypted record
// whose plaintext is the single octet 0x00, the peer answers it with a no-data
// EAP-Response, EAP-Success follows, and the exchange still yields one identical
// non-zero MSK on both sides.
// PREVENTS: the authenticator concluding with a bare EAP-Success (which
// strongSwan's EAP-TLS client refuses: eap_tls.c get_msk returns FAILED and logs
// "missing protected success indication for EAP-TLS with TLS 1.3"), sending the
// indication on a round before the client Finished was accepted, sending it at
// all on TLS 1.2, and issuing a NewSessionTicket no session could ever redeem.

package eap

import (
	"crypto/tls"
	"testing"
	"time"
)

// eapTLS13Rounds bounds a conversation whose length RFC 9190 Section 2.5 fixes.
//
// MEASURED 2026-08-12 with this file's PKI: the authenticator sends 7 packets on
// TLS 1.3 (Start, two handshake flights, the indication, EAP-Success) and 6 on
// TLS 1.2. The remaining slack absorbs the extra fragments a larger certificate
// chain would add, and nothing more: a regression that adds a ROUND trips this
// cap and reddens the test, where the 40 the RFC 5216 flight tests use would
// absorb it silently.
const eapTLS13Rounds = 12

// eapTLSAppDataRecords reports how many of a packet's TLS records carry the
// application_data content type. It answers -1 when the packet is not a
// complete, unfragmented TLS message, so "no records" and "not a message this
// helper can read" never look the same.
func eapTLSAppDataRecords(p *Packet) int {
	if p == nil || p.Code != CodeRequest || p.Type != TypeTLS {
		return 0
	}
	types := tlsRecordContentTypes(p.TypeData)
	if types == nil {
		return -1
	}
	n := 0
	for _, ct := range types {
		if ct == tlsRecordApplicationData {
			n++
		}
	}
	return n
}

// readPeerPlaintext answers the application data the peer DECRYPTED out of the
// authenticator's closing EAP-Request, under the session's real traffic keys.
//
// It reads PeerSession.indication rather than calling Read on the peer's
// tls.Conn, because the peer's own reader has already consumed the record:
// consumePostHandshakeRecords (peer.go) drives that Read, which is what lets
// crypto/tls process the RFC 9190 Section 2.1.2 NewSessionTicket in the same
// flight. A second Read from here would park forever on an empty transport.
//
// The value is still the plaintext the peer's TLS engine produced. Nothing in
// the test decrypts anything itself, so an authenticator that sent no record, or
// a record with other contents, still fails the caller's assertion.
func readPeerPlaintext(t *testing.T, peer *PeerSession) []byte {
	t.Helper()
	seen := peer.indication.Load()
	if seen == nil {
		t.Fatal("the peer's TLS engine produced no plaintext: the authenticator sent no application data record")
		return nil
	}
	return *seen
}

// driveRejectedEAPTLS13 drives the real authenticator against the real peer over
// a session pinned to TLS 1.3, until the authenticator refuses the peer, and
// returns the authenticator and the MethodResult that carried the refusal.
//
// It drives tlsMethod directly rather than through driveEAPTLSFlight, because
// the refusal direction of Section 2.5 is NOT readable from the wire: on TLS 1.3
// the fatal alert is sealed under the handshake keys and travels under the same
// application_data content type the indication does, so counting record content
// types cannot tell the two apart. The authenticator's own one-shot flag can,
// and nothing but indicateSuccess writes it.
//
// The version pin touches only this method's own tls.Config copy. No production
// default moves, and MinVersion stays TLS 1.2 everywhere else.
func driveRejectedEAPTLS13(t *testing.T, cfg MethodConfig, peer *PeerSession) (*tlsMethod, MethodResult) {
	t.Helper()

	method, err := newTLSMethod(cfg)
	if err != nil {
		t.Fatalf("newTLSMethod: %v", err)
	}
	method.tlsConfig.MinVersion = tls.VersionTLS13
	method.tlsConfig.MaxVersion = tls.VersionTLS13
	t.Cleanup(func() {
		method.Close()
		peer.Close()
	})

	req := method.Start(1)
	for i := range eapTLS13Rounds {
		pres := peer.Process(req)
		if pres.Err != nil {
			t.Fatalf("round %d: the peer failed before the authenticator refused it (%v); this test needs the AUTHENTICATOR to be the side that refuses", i+1, pres.Err)
		}
		if pres.Response == nil {
			t.Fatalf("round %d: the peer stopped answering before the refusal", i+1)
		}

		mres := method.Process(pres.Response)
		if mres.Done {
			t.Fatalf("round %d: the authenticator completed a handshake it was meant to refuse", i+1)
		}
		if mres.Err != nil {
			return method, mres
		}
		if mres.Response == nil {
			t.Fatalf("round %d: the authenticator sent nothing at all", i+1)
		}
		req = mres.Response
	}
	t.Fatalf("the authenticator never refused the peer within %d rounds", eapTLS13Rounds)
	return nil, MethodResult{}
}

// TestEAPTLS13SendsProtectedSuccessIndication drives a mutually authenticated
// EAP-TLS conversation over TLS 1.3 and asserts the three closing packets RFC
// 9190 Section 2.5 owes, in order.
//
// RFC requirement: RFC9190-2.5-1 positive -- the EAP-Request immediately before
// EAP-Success carries exactly one TLS record, that record's content type is
// application_data, and the peer's own tls.Conn decrypts its plaintext to the
// single octet 0x00. The peer answers it with an EAP-Response of
// EAP-Type=EAP-TLS carrying no data (step 4), and the authenticator sends no
// further EAP-Request: the next and last packet it sends is EAP-Success
// (step 3).
//
// RFC requirement: RFC9190-2.5-2 positive -- the first EAP-Request from which the
// peer decrypts application data is the one immediately before EAP-Success, and
// the authenticator had completed its TLS handshake before it sent that request.
//
// The peer's decrypted data is read, not the record content type: a TLS 1.3
// handshake record is sealed under the same application_data type, so a count of
// that type cannot tell the server's own flight from an early indication.
func TestEAPTLS13SendsProtectedSuccessIndication(t *testing.T) {
	pki := newEAPTLSPKI(t)
	peer := NewPeerSessionTLS("eap-tls-client", &PeerTLSConfig{
		CertPEM:        pki.clientCertPEM,
		KeyPEM:         pki.clientKeyPEM,
		CACertPEM:      pki.trustedCAPEM,
		CRLPEM:         pki.trustedCRLPEM,
		ServerIdentity: "eap-tls-server",
	})

	fl := driveEAPTLSFlight(t, pki.serverConfig(), peer, tls.VersionTLS13, eapTLS13Rounds)

	if fl.peerErr != nil {
		t.Fatalf("the peer failed a handshake both sides should accept: %v", fl.peerErr)
	}
	if fl.successAt < 1 {
		t.Fatalf("no EAP-Success after a data packet: successAt=%d over %d packets", fl.successAt, len(fl.serverSent))
	}

	// Step 3: EAP-Success is the LAST thing the authenticator sends. Anything
	// after it would break the "no more EAP-Requests" clause.
	if fl.successAt != len(fl.serverSent)-1 {
		t.Fatalf("the authenticator sent %d more packet(s) after EAP-Success", len(fl.serverSent)-1-fl.successAt)
	}

	// Step 2: the packet before EAP-Success is the indication.
	indication := fl.serverSent[fl.successAt-1]
	switch n := eapTLSAppDataRecords(indication); n {
	case -1:
		// A fragment, or a packet with no length prefix at all. With the
		// indication missing, the packet in this position is the fragmented
		// handshake flight that completed the exchange, so this is the branch a
		// bare-EAP-Success regression lands in.
		t.Fatalf("the packet before EAP-Success is not a complete unfragmented TLS message (%d octets, flags %#02x): "+
			"the authenticator concluded without the RFC 9190 Section 2.5 indication",
			len(indication.TypeData), indication.TypeData[0])
	case 1:
		// Exactly one record, which is what RFC9190-2.5-1 asks for and what
		// SessionTicketsDisabled in newTLSMethod keeps true.
	default:
		t.Fatalf("the packet before EAP-Success carries %d application_data records, want 1", n)
	}

	// RFC9190-2.5-2: the peer decrypted application data from no earlier packet,
	// and the authenticator's handshake was complete when it sent this one.
	if fl.indicationAt != fl.successAt-1 {
		t.Fatalf("the peer first decrypted application data from server packet %d, want %d, the packet before EAP-Success", fl.indicationAt, fl.successAt-1)
	}
	if fl.serverFinishedAt < 0 {
		t.Fatal("the authenticator never completed its TLS handshake")
	}
	if fl.indicationAt < fl.serverFinishedAt {
		t.Fatalf("server packet %d carried the indication, and the authenticator completed its TLS handshake only before packet %d", fl.indicationAt, fl.serverFinishedAt)
	}

	// Step 4: the peer answers the indication with the no-data EAP-Response.
	// peerSent[i] answers serverSent[i]: driveEAPTLSFlight appends one packet
	// from each side per round.
	if len(fl.peerSent) <= fl.successAt-1 {
		t.Fatalf("the peer sent %d packets, so it never answered the indication at index %d", len(fl.peerSent), fl.successAt-1)
	}
	if answer := fl.peerSent[fl.successAt-1]; !bareEAPTLSResponse(answer) {
		t.Fatalf("the peer answered the indication with TypeData=% x, want the bare flags octet", answer.TypeData)
	}

	// The record really carries application data 0x00, decrypted under the
	// session's traffic keys. The content type alone does not prove this: every
	// TLS 1.3 post-handshake message travels under the same outer type.
	if plain := readPeerPlaintext(t, peer); len(plain) != 1 || plain[0] != 0x00 {
		t.Fatalf("the indication's plaintext is % x, want the single octet 00", plain)
	}

	// The exchange still authenticates. A "success indication" that broke the
	// keys would be worse than none.
	var zero [64]byte
	if fl.peerMSK == zero || fl.serverMSK == zero {
		t.Fatalf("an MSK is all zero: peer=%v server=%v", fl.peerMSK == zero, fl.serverMSK == zero)
	}
	if fl.peerMSK != fl.serverMSK {
		t.Fatalf("MSK mismatch:\n peer=  %x\n server=%x", fl.peerMSK, fl.serverMSK)
	}
}

// TestEAPTLS13RefusedClientGetsNoSuccessIndication drives a TLS 1.3 exchange the
// authenticator refuses, and asserts no protected success indication is sent.
//
// RFC requirement: RFC9190-2.5-2 negative -- when the client's chain does not
// verify, the authenticator leaves its handshake-complete flag unset, the flag
// Process reads before it writes the indication, and the peer decrypts no
// application data from the EAP-Request that carries the fatal alert.
//
// crypto/tls holds the second half by itself: tls.Conn.Write returns the error
// of the failed handshake, so no break of Ze's code can put the record there.
//
// RFC requirement: RFC9190-2.5-1 negative -- the procedure's precondition
// ("successfully processed the TLS client Finished") does not hold, so the
// procedure does not run.
//
// THIS TEST ASSERTS AN ABSENCE, so deleting the indication leaves it green. That
// is inherent, not an oversight (ai/rules/interop-and-goal-validation.md). What
// it discriminates against is the opposite defect: a write not gated on
// m.handshaked, which would set the flag on the alert round. The two assertions
// before the absence keep it from being vacuous about the SCENARIO -- they
// require the exchange to have reached the refusal at all.
func TestEAPTLS13RefusedClientGetsNoSuccessIndication(t *testing.T) {
	pki := newEAPTLSPKI(t)
	peer := NewPeerSessionTLS("rogue-client", &PeerTLSConfig{
		CertPEM:        pki.untrustedClientCertPEM,
		KeyPEM:         pki.untrustedClientKeyPEM,
		CACertPEM:      pki.trustedCAPEM,
		CRLPEM:         pki.trustedCRLPEM,
		ServerIdentity: "eap-tls-server",
	})

	method, refusal := driveRejectedEAPTLS13(t, pki.serverConfig(), peer)

	if refusal.FinalRequest == nil {
		t.Fatal("the exchange ended without the authenticator's fatal TLS alert, so it never reached the round a broken server would have indicated success on")
	}
	if method.handshaked.Load() {
		t.Fatal("the authenticator marked the handshake complete for a client chain it refused")
	}
	if method.successIndicated {
		t.Fatal("the authenticator sent the RFC 9190 Section 2.5 protected success indication to a client it refused")
	}

	// What the refused peer reads off the wire: the alert, and nothing else.
	peer.Process(refusal.FinalRequest)
	if peer.indicationErr.Load() == nil {
		t.Fatal("the peer did not read the authenticator's fatal TLS alert, so the next check would prove nothing")
	}
	if seen := peer.indication.Load(); seen != nil {
		t.Fatalf("the refused peer decrypted application data % x", *seen)
	}
}

// TestEAPTLS12SendsNoProtectedSuccessIndication caps the authenticator at TLS
// 1.2 and asserts the RFC 9190 procedure does not run there.
//
// RFC requirement: RFC9190-2.5-1 negative -- Section 2.5 "only applies to TLS
// 1.3". On a TLS 1.2 session the authenticator concludes with the RFC 5216
// Section 2.1.3 flight and EAP-Success, and sends no application data at all, so
// an RFC 5216 peer that would refuse an unexpected record still interoperates.
//
// This is the guard on the version test in tlsMethod.indicateSuccess reading the
// NEGOTIATED version rather than tlsConfig.MinVersion, which is TLS 1.2 in every
// session including the TLS 1.3 ones. Flip that test to MinVersion and this
// reddens; delete the indication entirely and it stays green, which is what an
// absence assertion does.
func TestEAPTLS12SendsNoProtectedSuccessIndication(t *testing.T) {
	pki := newEAPTLSPKI(t)
	peer := NewPeerSessionTLS("eap-tls-client", &PeerTLSConfig{
		CertPEM:        pki.clientCertPEM,
		KeyPEM:         pki.clientKeyPEM,
		CACertPEM:      pki.trustedCAPEM,
		CRLPEM:         pki.trustedCRLPEM,
		ServerIdentity: "eap-tls-server",
	})

	fl := driveEAPTLSFlight(t, pki.serverConfig(), peer, tls.VersionTLS12, eapTLS13Rounds)

	if fl.peerErr != nil {
		t.Fatalf("the peer failed a TLS 1.2 handshake both sides should accept: %v", fl.peerErr)
	}
	if fl.successAt < 0 {
		t.Fatalf("the authenticator never sent EAP-Success across %d packets", len(fl.serverSent))
	}
	for i, p := range fl.serverSent {
		if n := eapTLSAppDataRecords(p); n > 0 {
			t.Fatalf("server packet %d carries %d application_data record(s) on a TLS 1.2 session", i, n)
		}
	}

	var zero [64]byte
	if fl.peerMSK == zero || fl.peerMSK != fl.serverMSK {
		t.Fatalf("the TLS 1.2 MSK changed: peer=%x server=%x", fl.peerMSK, fl.serverMSK)
	}
}

// TestEAPTLS13TicketAndIndicationShareOneEAPRequest asserts the RFC 9190
// Section 2.1.2 NewSessionTicket and the Section 2.5 protected success
// indication leave in the SAME EAP-Request, so resumption costs the conversation
// no round.
//
// It replaces TestEAPTLSIssuesNoUnredeemableSessionTicket, which asserted that
// the authenticator minted no ticket at all. That test pinned
// SessionTicketsDisabled in newTLSMethod, and Thomas ruled on 2026-09-05 that
// Section 2.1.2's purpose clause is not an antecedent a server escapes by
// declining resumption: issuing the ticket is a MUST, so the old assertion
// pinned a non-conformance (plan/spec-ipsec-rfc9190.md, OWNER RULING).
//
// VALIDATES: with a peer that offers psk_key_exchange_modes, the closing
// EAP-Request carries two application_data records -- the encrypted
// NewSessionTicket and the indication -- and EAP-Success still follows it
// immediately, so the packet count is what Figure 2 draws.
// PREVENTS: the ticket being emitted on a round of its own, which would add an
// EAP-Request after the indication and break step 3 of Section 2.5 ("must not
// send any more EAP-Requests"), and an exchange whose ticket never leaves.
func TestEAPTLS13TicketAndIndicationShareOneEAPRequest(t *testing.T) {
	pki := newEAPTLSPKI(t)
	peer := NewPeerSessionTLS("eap-tls-client", pki.resumptionPeerConfig(NewResumption(time.Now, true)))
	fl := driveEAPTLSFlight(t, pki.serverConfigResuming(NewResumption(time.Now, true)), peer, tls.VersionTLS13, eapTLS13Rounds)

	if fl.peerErr != nil {
		t.Fatalf("the peer failed a handshake both sides should accept: %v", fl.peerErr)
	}
	if fl.successAt < 1 {
		t.Fatalf("no EAP-Success after a data packet: successAt=%d", fl.successAt)
	}
	// Step 3 of Section 2.5: EAP-Success is the last thing the authenticator
	// sends, so the ticket cannot have taken a round of its own after it.
	if fl.successAt != len(fl.serverSent)-1 {
		t.Fatalf("the authenticator sent %d more packet(s) after EAP-Success", len(fl.serverSent)-1-fl.successAt)
	}
	closing := fl.serverSent[fl.successAt-1]
	if n := eapTLSAppDataRecords(closing); n != 2 {
		t.Fatalf("the closing EAP-Request carries %d application_data records, want 2: the NewSessionTicket and the indication", n)
	}
}
