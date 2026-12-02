// Design: docs/architecture/ike/ipsec-14-responder.md -- IKE responder EAP authenticator
// Related: ts_narrow.go -- the narrowing this path shares with buildAuthResponse
// RFC: standards/rfc/short/rfc7296.md -- EAP in IKE_AUTH (Section 2.16)

package engine

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"

	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/component/ike/wire"
	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/eap"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// pemBlockCertificate is the PEM block type of an X.509 certificate
// (RFC 7468 Section 5). It is what a peer's TLS stack looks for when it parses
// the chain ze hands it, so the spelling is fixed by that RFC.
const pemBlockCertificate = "CERTIFICATE"

// eapMethodConfig builds the EAP method configuration (server side) from the peer's
// auth config: the MSCHAPv2 shared password, or the EAP-TLS server certificate chain.
func eapMethodConfig(sa *SA) (eap.MethodConfig, error) {
	// A password method reads the one configured secret. MD5-Challenge hashes it
	// with the challenge it issues (RFC 1994 Section 4.1), and MS-CHAPv2 hashes it
	// into the NT password hash. An empty value therefore authenticates every peer,
	// and is refused here rather than at the compare. ipsec.IsEAPPasswordMode
	// (ipsec/validate.go) is the one declaration of which modes carry one.
	if ipsec.IsEAPPasswordMode(sa.PeerCfg.Auth.Mode) {
		if sa.PeerCfg.Auth.PSK == "" {
			return eap.MethodConfig{}, fmt.Errorf("ike: %s requires a password", sa.PeerCfg.Auth.Mode)
		}
		return eap.MethodConfig{Password: sa.PeerCfg.Auth.PSK}, nil
	}
	if sa.PeerCfg.Auth.Mode == ipsec.AuthEAPTLS {
		return eapTLSServerConfig(sa)
	}
	return eap.MethodConfig{}, fmt.Errorf("ike: auth mode %s is not EAP", sa.PeerCfg.Auth.Mode)
}

// eapTLSServerConfig loads the EAP-TLS server certificate, key, and CA from the PKI
// store as PEM for the EAP-TLS authenticator.
func eapTLSServerConfig(sa *SA) (eap.MethodConfig, error) {
	certName := sa.PeerCfg.Auth.Certificate
	if certName == "" {
		return eap.MethodConfig{}, errNoCertificate
	}
	entry := pki.GetCertificate(certName)
	if entry == nil || entry.PrivateKey == nil {
		return eap.MethodConfig{}, fmt.Errorf("ike: EAP-TLS server certificate %q not found or has no private key", certName)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(entry.PrivateKey)
	if err != nil {
		return eap.MethodConfig{}, fmt.Errorf("ike: marshal EAP-TLS server key: %w", err)
	}
	cfg := eap.MethodConfig{
		ServerCertPEM: pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: entry.Raw}),
		ServerKeyPEM:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),

		// RFC 9190 Section 5.4: "EAP-TLS servers supporting TLS 1.3 MUST
		// implement Certificate Status Requests (OCSP stapling)". The response
		// the operator configured on this certificate is what ze answers one
		// with, and an entry holding none answers with no status, which RFC 6066
		// Section 8 permits (newTLSMethod, eap/eap_tls.go).
		//
		// It is read from the certificate entry rather than from the peer,
		// because the response is ABOUT that certificate: every peer ze presents
		// this certificate to gets the same one.
		OCSPStaple: entry.RawOCSPResponse,
	}
	// RFC 5216 Section 5.3: "Since the EAP-TLS server is typically connected to
	// the Internet, it SHOULD support validating the peer certificate using
	// RFC 3280 [RFC3280] compliant path validation, including the ability to
	// retrieve intermediate certificates that may be necessary to validate the
	// peer certificate."
	// Ze makes the path validation mandatory. It does not retrieve intermediates
	// (RFC5216-5.3-5 is a gap); it completes the chain from the configured
	// intermediate list instead, the fallback the same section names.
	// The authenticator validates the client chain against this trust anchor and has
	// no other means to do so. Refuse rather than proceed without one: newTLSMethod
	// validates every client chain against whatever pool it is given (through
	// crypto/tls, or through clientChainVerifier when intermediates are configured),
	// and an empty pool rejects every client with an opaque "certificate signed by
	// unknown authority" that names neither the peer nor the CA that failed to load.
	// Denying while saying nothing is the failure this guards (ai/rules/evidence.md).
	caName := sa.PeerCfg.Auth.CACertificate
	if caName == "" {
		return eap.MethodConfig{}, fmt.Errorf(
			"ike: EAP-TLS peer %q requires a ca-certificate to validate the client chain (RFC 5216 Section 5.3)",
			sa.PeerName)
	}
	ca := pki.GetCA(caName)
	if ca == nil {
		return eap.MethodConfig{}, fmt.Errorf(
			"ike: EAP-TLS ca-certificate %q not found in PKI store (peer %q)", caName, sa.PeerName)
	}
	cfg.CACertPEM = pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: ca.Raw})

	// RFC 9190 Section 5.4: "When EAP-TLS is used with TLS 1.3, the revocation
	// status of all the certificates in the certificate chains MUST be checked
	// (except the trust anchor)." The lists this CA published are the
	// authenticator's means of doing so, and a CA that holds none leaves the
	// answer nil, which refuses a TLS 1.3 client rather than admitting one whose
	// status nobody read (eap.checkChainRevocation).
	cfg.CRLPEM = ca.CRLPEM()

	// RFC 5216 Section 5.3: "Where the EAP-TLS server is unable to retrieve
	// intermediate certificates, either it will need to be pre-configured with
	// the necessary intermediate certificates to complete path validation or it
	// will rely on the EAP-TLS peer to provide this information". The
	// intermediate-certificate list is that pre-configuration: the EAP core adds
	// it to path validation beside what the client sends, never to the roots
	// (eap.MethodConfig.IntermediateCertPEM). Config verify refused a name that
	// is missing or not a CA (ipsec.ValidateIntermediateRefs); a name the live
	// store lost since is refused here rather than validated without.
	for _, name := range sa.PeerCfg.Auth.Intermediates() {
		inter := pki.GetCA(name)
		if inter == nil {
			return eap.MethodConfig{}, fmt.Errorf(
				"ike: EAP-TLS intermediate-certificate %q not found in PKI store (peer %q)", name, sa.PeerName)
		}
		cfg.IntermediateCertPEM = append(cfg.IntermediateCertPEM,
			pem.EncodeToMemory(&pem.Block{Type: pemBlockCertificate, Bytes: inter.Raw})...)
		// The lists this intermediate publishes answer for the client
		// certificates it issued, which RFC 9190 Section 5.4 makes the
		// authenticator check on TLS 1.3. Without them a leaf-only client under
		// this intermediate would be refused as uncheckable.
		cfg.CRLPEM = append(cfg.CRLPEM, inter.CRLPEM()...)
	}

	// RFC 9190 Section 2.1.2: "the EAP-TLS server MUST send one or more
	// post-handshake NewSessionTicket messages ... in the initial
	// authentication." The ticket is encrypted under a key that belongs to the
	// PEERING and not to this exchange, so the store the peer session holds is
	// what makes the ticket redeemable on the next authentication
	// (resumptionFor, resumption.go).
	//
	// An SA that reached here with no store is a wiring defect, never an
	// operator error, and it is refused rather than papered over with a
	// per-exchange key: that key would issue a conformant-looking ticket nothing
	// could ever redeem (ai/rules/principles.md).
	if sa.Resumption == nil {
		return eap.MethodConfig{}, fmt.Errorf(
			"ike: EAP-TLS peer %q has no session resumption state, so the RFC 9190 Section 2.1.2 session ticket would be unredeemable",
			sa.PeerName)
	}
	cfg.Resumption = sa.Resumption
	// RFC 5216 Section 5.3: "Once a TLS session is established, EAP-TLS peer and
	// server implementations MUST validate that the identities represented in the
	// certificate are appropriate and authorized for use with EAP-TLS."
	// Config validation (ipsec.ValidateEAPTLSIdentities) refuses an empty list at
	// commit, validate, and reload; this check is the runtime fail-closed backstop
	// for a daemon started from an unvalidated config file.
	allowed := sa.PeerCfg.Auth.AllowedIdentities()
	if len(allowed) == 0 {
		var problem, fix textbuf.Buffer
		problem.Str("ike: EAP-TLS peer ").Quoted(sa.PeerName).Str(" has no allowed-identities configured")
		fix.Str("set vpn ipsec site-to-site peer ").Str(sa.PeerName).Str(" authentication allowed-identities <identity>")
		return eap.MethodConfig{}, opererr.New(
			problem.String(),
			"RFC 5216 Section 5.3 requires an EAP-TLS authenticator to authorize client certificate identities rather than accepting any certificate signed by ca-certificate",
			fix.String(),
		)
	}
	cfg.AllowedIdentities = slices.Clone(allowed)
	return cfg, nil
}

// computeServerAuth computes the responder's own AUTH for the EAP first message
// from a long-term public-key credential. It does not use the EAP MSK, which is
// not yet derived. The sole caller is startResponderEAP, so every call here is
// part of an EAP exchange.
//
// RFC 7296 Section 2.16 says EAP methods "MUST be used in conjunction with a
// public-key-signature-based authentication of the responder to the initiator".
// A pre-shared key is not a public-key signature. There is therefore no PSK
// fallback here, and the guard denies instead (ai/rules/evidence.md).
//
// The removed fall-through to computePSKAuth signed the responder AUTH with the
// same secret that eap-mschapv2 hands the user as a password. It also left the
// initiator no signature to verify. ValidatePKIRefs (ipsec/validate.go) rejects
// such a peer at config time, and this check is the runtime backstop.
func computeServerAuth(sa *SA) (*wire.PayloadAUTH, error) {
	if sa.PeerCfg.Auth.Certificate == "" {
		return nil, fmt.Errorf(
			"ike: EAP peer %q (auth mode %s) has no certificate, so the responder cannot sign its AUTH. "+
				"Set authentication certificate to a PKI store name (RFC 7296 Section 2.16)",
			sa.PeerName, sa.PeerCfg.Auth.Mode)
	}
	return computeX509Auth(sa)
}

// eapToWire converts an eap.Packet to a wire EAP payload. eap.Packet.Encode()
// produces [code][id][len][type][data] (or just [code][id][0][4] for
// Success/Failure), and wire.PayloadEAP carries everything after the 4-byte header.
func eapToWire(p *eap.Packet) *wire.PayloadEAP {
	enc := p.Encode()
	return &wire.PayloadEAP{
		Code:       enc[0],
		Identifier: enc[1],
		EAPData:    append([]byte(nil), enc[4:]...),
	}
}

// startResponderEAP begins the EAP authenticator exchange after receiving the
// initiator's first IKE_AUTH (IDi, no AUTH). RFC 7296 Section 2.16: the responder
// authenticates itself (long-term credential), then sends the first EAP-Request.
// SAi2/TS are stashed on the SA for the final IKE_AUTH that carries SAr2/TSi/TSr.
func (ps *PeerSession) startResponderEAP(sa *SA, msgID uint32, remoteSAi2 *wire.PayloadSA, tsi, tsr *wire.PayloadTS, tr *transport.UDPTransport, remote *net.UDPAddr, log *slog.Logger) {
	if remoteSAi2 != nil {
		if outSPI, err := espSPIFromSA(remoteSAi2); err == nil {
			sa.ChildOutboundSPI = outSPI
		}
	}
	// RFC 7296 Section 2.9: the EAP path is the SECOND responder producer of traffic
	// selectors, and it stashes them here for the final IKE_AUTH that carries SAr2. It
	// narrows through the same entry point as buildAuthResponse, so an EAP peer gets the
	// same policy a PSK or X.509 peer gets. Skipping it here would leave EAP answering
	// with the old wildcard while the direct path narrowed.
	//
	// A refusal here is kept, not acted on: the initiator has not authenticated yet,
	// and the final IKE_AUTH answers it beside AUTH and keeps the IKE SA
	// (selectAuthChildSA, buildChildlessAuthResponse). RFC 7296 Section 2.21.2.
	//
	// A pool-bound peer is the exception: its inner selector is the lease, which is
	// granted only after authentication, so its proposal is kept and narrowed in the
	// final IKE_AUTH (selectAuthChildSA). RFC 3948 Section 5.1
	if sa.PeerCfg.VirtualIPPoolName() != "" {
		sa.eapTSi, sa.eapTSr = tsi, tsr
	} else if tsi != nil && tsr != nil {
		if err := narrowChildSelectors(sa, tsi, tsr, nil); err != nil {
			log.Warn("ike: no acceptable traffic selector from initiator", "peer", sa.PeerName, "error", err)
			sa.eapChildRefusal = err
		}
	}

	// Negotiate the ESP proposal now (narrows sa.ESPGroup); the final IKE_AUTH after
	// EAP success reuses the narrowed group to build SAr2 and install the Child SA.
	if sa.eapChildRefusal == nil {
		if err := selectResponderESP(sa, remoteSAi2); err != nil {
			log.Warn("ike: no acceptable ESP proposal from initiator", "peer", sa.PeerName, "error", err)
			sa.eapChildRefusal = err
		}
	}

	config, err := eapMethodConfig(sa)
	if err != nil {
		log.Warn("ike: EAP method config failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	sess, err := newEAPSession(sa.PeerCfg.Auth.Mode, config)
	if err != nil {
		log.Warn("ike: create EAP session failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	sa.EAPSession = sess

	// RFC 7296 Section 2.16: the responder authenticates with its own long-term
	// credential (certificate/PSK) in this first message, not from the not-yet-known
	// EAP MSK.
	serverAuth, err := computeServerAuth(sa)
	if err != nil {
		log.Warn("ike: responder EAP server AUTH failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	first := sess.Begin()

	inner := make([]wire.PayloadEntry, 0, 4)
	inner = append(inner, wire.PayloadEntry{Payload: buildIDPayload(sa, false)})
	if sa.PeerCfg.Auth.Certificate != "" {
		certPayloads, cErr := buildCertPayloads(sa)
		if cErr != nil {
			log.Warn("ike: responder EAP certificate payloads failed",
				"peer", sa.PeerName, "error", cErr)
			sa.State = StateDead
			return
		}
		inner = append(inner, certPayloads...)
	}
	inner = append(inner,
		wire.PayloadEntry{Payload: serverAuth},
		wire.PayloadEntry{Payload: eapToWire(first)},
	)

	resp, err := buildEncryptedMessageEx(sa, inner, msgID, wire.ExchangeIKEAuth, wire.FlagResponse)
	if err != nil {
		log.Warn("ike: build EAP first response failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	cacheResponse(sa, msgID, resp)
	sa.LastSentMsg = resp
	// RFC 7296 Section 2.11: the reply goes back to the address and port the request
	// came from, on the socket it arrived on. The initiator has NOT authenticated
	// yet, so nothing is stored on the SA here.
	if err := sendReplyFrom(tr, resp, sa.replyLocal, remote); err != nil {
		log.Warn("ike: send EAP first response failed", "peer", sa.PeerName, "error", err)
	}
	sa.State = StateEAPInProgress
	log.Debug("ike: responder EAP started", "peer", sa.PeerName)
}

// handleResponderEAP drives one EAP round (or the concluding AUTH-from-MSK) on an
// inbound IKE_AUTH while StateEAPInProgress. RFC 7296 Section 2.16.
func (ps *PeerSession) handleResponderEAP(sa *SA, msg *wire.Message, rawMsg []byte, tr *transport.UDPTransport, remote *net.UDPAddr, log *slog.Logger) {
	// RFC 7296 Section 2.4: an EAP round that does not decrypt ends nothing, so the
	// peer's next genuine round still finds the exchange where it left it.
	inner, dropped, err := openProtected(sa, msg, rawMsg, suppressedUnauthenticatedHandshake, log)
	if dropped {
		return
	}
	// RFC 3748 Section 4: the EAP Response is discarded and the exchange waits.
	if eapMessageDiscarded(err) {
		log.Warn("ike: EAP packet discarded", "peer", sa.PeerName, "error", err)
		return
	}
	if err != nil {
		// Authenticated (errInnerParse), so the payloads are the peer's own and the handshake ends.
		log.Warn("ike: EAP round authenticated but its payloads do not parse, handshake ended", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}

	var eapPayload *wire.PayloadEAP
	var authPayload *wire.PayloadAUTH
	var cps []*wire.PayloadCP
	for i := range inner {
		switch p := inner[i].Payload.(type) {
		case *wire.PayloadEAP:
			eapPayload = p
		case *wire.PayloadAUTH:
			authPayload = p
		case *wire.PayloadCP:
			cps = append(cps, p)
		}
	}
	// A CFG_REQUEST the first IKE_AUTH did not carry is accepted from the final one,
	// which is the message the CFG_REPLY answers (RFC 7296 Section 2.19).
	if authPayload != nil && sa.cpRequest == nil {
		sa.cpRequest = decideCPRequest(cps)
	}

	// After EAP-Success the initiator sends its AUTH derived from the MSK, with no
	// EAP payload. Verify it and send our final IKE_AUTH (AUTH-from-MSK + SAr2).
	if authPayload != nil {
		if err := verifyRemoteAuth(sa, authPayload); err != nil {
			log.Warn("ike: EAP AUTH-from-MSK verification failed", "peer", sa.PeerName, "error", err)
			ps.sendAuthFailed(sa, msg.Header.MessageID, tr, remote, log)
			sa.State = StateDead
			return
		}
		// RFC 4739 Section 2.1: "The IKE_AUTH phase is considered successful only if
		// all the individual authentication exchanges complete successfully." Commit
		// refuses a second round on an EAP peer, so an initiator that announces one
		// here asks for a round nobody configured, and is refused.
		if err := sa.settleAnotherAuth(notifyOf(inner, wire.NotifyAnotherAuthFollows) != nil); err != nil {
			log.Warn("ike: EAP AUTH-from-MSK request refused", "peer", sa.PeerName, "error", err)
			ps.sendAuthFailed(sa, msg.Header.MessageID, tr, remote, log)
			sa.State = StateDead
			return
		}
		// The initiator authenticated, so its endpoint is adopted HERE, before
		// buildAuthResponse builds and installs the first Child SA, exactly as
		// handleAuthRequest does on the non-EAP path. The Child SA takes its UDP
		// encapsulation ports from this endpoint (childEncapPorts), and adopting only in
		// finishResponderEstablish would build it with no endpoint at all.
		// RFC 3948 Section 2.1
		sa.adoptAuthenticatedEndpoint(remote, tr.IsNATT(), log)
		resp, child, err := ps.buildAuthResponse(sa, msg.Header.MessageID, nil, nil, nil, true, log)
		if err != nil {
			log.Warn("ike: EAP final response build failed", "peer", sa.PeerName, "error", err)
			sa.State = StateDead
			return
		}
		ps.finishResponderEstablish(sa, msg.Header.MessageID, resp, child, tr, remote, log)
		return
	}

	if eapPayload == nil {
		log.Warn("ike: EAP round missing EAP payload", "peer", sa.PeerName)
		sa.State = StateDead
		return
	}

	sess, ok := sa.EAPSession.(*eap.Session)
	if !ok || sess == nil {
		log.Warn("ike: no EAP authenticator session", "peer", sa.PeerName)
		sa.State = StateDead
		return
	}

	// The cause the session held before this round, which an earlier round has
	// already written to the log. Nothing else calls Process for a responder
	// session, so reading it here is what keeps one refusal to one line.
	announced := sess.Err()

	next := sess.Process(wireEAPToPacket(eapPayload))
	if next == nil {
		if sess.Succeeded() {
			sa.EAPMSK = sess.MSK()
			recordEAPTLSAuthentication(sa, sess.Resumed(), sess.PeerID(), log)
		}
		return
	}
	if next.Code == eap.CodeSuccess {
		sa.EAPMSK = sess.MSK()
		recordEAPTLSAuthentication(sa, sess.Resumed(), sess.PeerID(), log)
	}
	ps.sendResponderEAP(sa, msg.Header.MessageID, next, tr, remote, log)

	// One account per refusal, written on the round the session RECORDS the cause.
	//
	// A method that owes a refused peer a last word records it while it sends that
	// EAP-Request (MethodResult.FinalRequest, internal/core/eap), one round before
	// the EAP-Failure. RFC 5216 Section 2.1.3 makes the server wait for the peer's
	// reply in between, and the peer decides whether that reply ever comes:
	// strongSwan abandons an EAP-TLS exchange after ze's fatal alert. Logging under
	// next.Code == CodeFailure alone therefore left every EAP-TLS certificate
	// refusal unreported, and the operator read the 30s handshake timeout and
	// nothing else
	// (plan/journal/diagnosis-parked-until-a-round-the-peer-may-never-send.md).
	//
	// An EAP-Failure packet carries no reason of its own (RFC 3748 Section 4.2,
	// requirement RFC3748-4.2-2: Code, Identifier and Length, no Type field), so
	// the session's cause is the only account there is. The initiator half logs its
	// equivalent in handleEAPResponse (fsm.go).
	//
	// The comparison is by VALUE and not by presence, and Session.nakUnexpected is
	// why: it records a cause on a round that discards the peer's packet and
	// returns nothing, so no line is written there. One forbidden Nak would
	// otherwise leave a cause standing on the session for the rest of the
	// exchange, and silence the report of the certificate refusal that follows it.
	switch cause := sess.Err(); {
	case cause != nil && !errors.Is(cause, announced):
		log.Warn("ike: EAP authentication failed", "peer", sa.PeerName, "error", cause)
	case cause == nil && next.Code == eap.CodeFailure:
		log.Warn("ike: EAP authentication failed", "peer", sa.PeerName)
	}

	if next.Code == eap.CodeFailure {
		sa.State = StateDead
	}
}

// sendResponderEAP builds and sends an SK-encrypted IKE_AUTH response carrying a
// single EAP payload (an EAP-Request, EAP-Success, or EAP-Failure).
func (ps *PeerSession) sendResponderEAP(sa *SA, msgID uint32, pkt *eap.Packet, tr *transport.UDPTransport, remote *net.UDPAddr, log *slog.Logger) {
	inner := []wire.PayloadEntry{{Payload: eapToWire(pkt)}}
	resp, err := buildEncryptedMessageEx(sa, inner, msgID, wire.ExchangeIKEAuth, wire.FlagResponse)
	if err != nil {
		log.Warn("ike: build EAP response failed", "peer", sa.PeerName, "error", err)
		sa.State = StateDead
		return
	}
	cacheResponse(sa, msgID, resp)
	sa.LastSentMsg = resp
	// RFC 7296 Section 2.11: an EAP round is answered on its arrival socket, to its
	// observed source. The peer authenticates only at the end of the EAP exchange.
	if err := sendReplyFrom(tr, resp, sa.replyLocal, remote); err != nil {
		log.Warn("ike: send EAP response failed", "peer", sa.PeerName, "error", err)
	}
}
