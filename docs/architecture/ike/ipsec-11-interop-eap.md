# EAP as the IKE initiator

Ze drives EAP-MSCHAPv2 and EAP-TLS from the initiator seat, against an
authenticator such as strongSwan. The responder half is described in
`docs/architecture/ike/ipsec-14-responder.md`.

<!-- source: internal/core/eap/peer.go -- PeerSession, NewPeerSession, NewPeerSessionTLS, Process, PeerSession.ServerID, PeerSession.ServerIDs -->
<!-- source: internal/core/eap/identity.go -- ParseServerIdentity, IsUnambiguousFQDN, verifyServerCertificate -->
<!-- source: internal/component/ike/engine/fsm.go -- startEAPExchange, handleEAPResponse, buildPeerTLSConfig -->
<!-- source: internal/component/ike/engine/auth.go -- buildAuthRequest, buildEAPResponse, buildEAPAuthMessage -->
<!-- source: internal/component/ike/engine/eap_auth.go -- computeEAPAuth, eapAuthSecret -->
<!-- source: internal/core/eap/client_chain.go -- clientChainVerifier, parseIntermediateCAs -->

## RFC obligations carried by this code

- RFC 7296 Section 2.16 requires the initiator to omit the AUTH payload from the
  first IKE_AUTH request when it wants to use EAP. Omitting AUTH is the signal
  of EAP willingness. `buildAuthRequest` always included AUTH before this, so
  the EAP path needed a conditional.
- RFC 7296 Section 2.16 requires the initiator to verify the responder's AUTH
  payload BEFORE it processes any EAP request. Without that order a rogue server
  harvests credentials. `handleAuthResponse` verifies the server AUTH first,
  then creates the EAP session.
- RFC 7296 Section 2.3 governs the message ID, which must increment across the
  EAP round trips inside the same IKE_AUTH exchange.
- RFC 2759 Section 5 requires the peer to verify the authenticator response in
  the MS-CHAPv2 Success packet, and to end the session when that response is
  missing or incorrect. This is the mutual half of MS-CHAPv2: only a party that
  knows the password hash can produce the S= value.
- RFC 9190 Section 5.4 requires that "when EAP-TLS is used with TLS 1.3, the
  revocation status of all the certificates in the certificate chains MUST be
  checked (except the trust anchor)". The obligation binds both roles, so one
  function serves both: `checkChainRevocation` runs from the authenticator's
  `tls.Config.VerifyConnection` and from the peer's.
- RFC 9190 Section 5.4 also requires that "EAP-TLS servers supporting TLS 1.3
  MUST implement Certificate Status Requests (OCSP stapling)". The response an
  operator writes under `pki certificate <name> ocsp-response` is what Ze answers
  one with, and a certificate carrying none answers with no status, which RFC 6066
  Section 8 permits.
- RFC 9190 Section 5.4 binds a peer that uses Certificate Status Requests to
  check a chain: "it MUST treat a CertificateEntry (but not the trust anchor)
  without a valid CertificateStatus extension as invalid and abort the handshake
  with an appropriate alert". The `certificate-status-request` leaf is what makes
  Ze such a peer, and it is false by default.
- RFC 9190 Section 5.4 requires an EAP-TLS peer to "support checking for
  certificate revocation after authentication completes and network connectivity
  is available", and to "use a secure transport" for it. That check runs after the
  Child SA is installed, over https. RFC 5216 Section 5.4 asks for the same thing
  with no TLS version attached.
- RFC 5216 Section 5.3 asks the EAP-TLS server for path validation "including
  the ability to retrieve intermediate certificates that may be necessary to
  validate the peer certificate", and names the alternative for a server that
  cannot: "it will need to be pre-configured with the necessary intermediate
  certificates". Ze takes the alternative. The `intermediate-certificate` list
  of an `eap-tls` peer names PKI `ca` entries, and the authenticator adds them to
  the intermediates the client sent, never to the roots. crypto/tls cannot take
  such a pool, because it builds the client's intermediates from the certificate
  message alone, so with a list configured `newTLSMethod` sets `ClientAuth` to
  `RequireAnyClientCert` and `clientChainVerifier.verify` path-validates the
  chain in `VerifyConnection`, then hands the paths it built to
  `checkChainRevocation`. With no list, crypto/tls verifies as before and keeps
  choosing its own alerts. Each listed entry's `crl` joins the authenticator's
  revocation lists, because on TLS 1.3 it answers for the leaf the intermediate
  issued. Ze performs no Authority Information Access fetch, so the retrieval
  the SHOULD asks for is not met: RFC5216-5.3-5 is a gap in the ledger, and the
  configured list is the fallback, not the retrieval.
- RFC 9190 Section 2.1.3 leaves resumption to each end: "It is up to the EAP-TLS
  peer to use resumption". The peer offers a ticket when its peering carries a
  resumption store, which is what the `session-resumption` leaf decides.
- RFC 5216 Section 2.1.1 binds the authenticator on TLS 1.2: "If the peer's
  sessionId is null or unrecognized by the server, the server MUST choose the
  sessionId to establish a new session." Ze runs a TLS 1.2 handshake with
  session tickets off (`tls12WithoutTickets`, through `GetConfigForClient`), so
  it issues and redeems no TLS 1.2 ticket, and the patched `crypto/tls` then
  chooses a 32-octet session_id for the full-handshake server_hello
  (`docs/contributing/patching-the-standard-library.md`).
<!-- source: internal/core/eap/eap_tls.go -- tls12WithoutTickets, newTLSMethod -->
- RFC 9190 Section 5.7 caps how long a peer keeps what a resumption needs at
  604800 seconds, "regardless of the PSK or ticket lifetime". `eap.Resumption`
  drops a stored ticket at that age on both `Put` and `Get`.
- RFC 9190 Section 2.1.8 forbids the identity in the clear: "A client supporting
  TLS 1.3 MUST NOT send its username (or any other permanent identifiers) in
  cleartext in the Identity Response". `anonymousNAI` derives what the peer sends
  instead, and the same section makes the result a Network Access Identifier that
  the grammar of RFC 7542 Section 2.2 accepts.
- RFC 9190 Section 2.1.7 names the peer's own certificate as a source of the
  realm: "When the client certificate contains an NAI as subject name or
  alternative subject name, an anonymous NAI SHOULD be derived from the NAI in
  the certificate". `naiSource` reads it when the configured identity carries no
  realm.
- RFC 5216 Section 5.3 requires the EAP-TLS peer to authorize the
  authenticator's certificate identity under RFC 2818 Section 3.1.
  `startTLSClient` refuses an empty or malformed `PeerTLSConfig.ServerIdentity`.
  It compiles the value through `ParseServerIdentity` (IP literal, DNS name, or
  exact `user@realm` NAI) and passes it to `serverChainCheck.verifyConnection`.
  Keeping `InsecureSkipVerify: true` and an empty `tls.Config.ServerName` avoids
  cleartext SNI and keeps RFC 2818 Section 3.1 CN fallback (when OID
  `2.5.29.17` is absent) and `rfc822Name` matching. `verifyServerCertificate`
  enforces IP-to-`iPAddress`-SAN separation, ASCII case folding, and leftmost
  `*.a.b` wildcards after `rebuildResumedChains`, CRL, and OCSP checks on full
  and resumed TLS 1.3 sessions. Verified identities publish atomically for
  `PeerSession.ServerID` and `PeerSession.ServerIDs`.

## Decisions

**The peer module is separate from the server module.** `eap/peer.go` handles
initiator-side dispatch. `eap/eap.go` stays the authenticator side. Keeping them
apart is what let the responder role reuse the server session unchanged.

**One test PKI is shared across scenarios.** Both EAP-MSCHAPv2 and EAP-TLS need
strongSwan to present a server certificate, so a single PKI directory with a
generation script serves every scenario.

**`StateEAPInProgress` is an explicit SA state.** `handleInbound` routes on it,
so the multi-round EAP loop is a state rather than a flag.

<!-- source: internal/component/ike/engine/sa.go -- SAState, SAState.String -->

**The peer's ticket cache belongs to ONE peering, and that is a security
requirement.** `Conn.clientSessionCacheKey` keys on `ServerName` and falls back
to the transport's remote address when there is none. Ze leaves `ServerName`
empty (verifying `PeerTLSConfig.ServerIdentity` inside
`serverChainCheck.verifyConnection` instead, so no cleartext SNI is emitted and
RFC 2818 Section 3.1 CN fallback and `rfc822Name` SANs still work), and
`eapTLSTransport.RemoteAddr` answers the constant `"eap"`. Every EAP-TLS
connection in the process therefore files its ticket under one key, so a cache
shared between peerings would offer one authenticator's ticket, with its
cached certificate chain, on another's session. The engine looks the store up by
peer name and rebuilds it whenever the peer's authentication config changes.

<!-- source: internal/core/eap/resumption.go -- Resumption, Resumption.ClientCache -->
<!-- source: internal/component/ike/engine/resumption.go -- resumptionFor, forgetResumption -->

**The anonymous NAI is derived in the EAP-TLS constructor, not at the send
site.** `NewPeerSessionTLS` is the one way an EAP-TLS peer session exists, so
deriving it there leaves no caller that can reach the Identity Response with the
configured `local-id` still in it. The send site would need to ask which method
this session runs, and that question is already answered by which constructor was
called: `NewPeerSession` carries the identity unchanged, because RFC 9190 governs
EAP-TLS alone and a password method puts its own username inside the method
exchange.

Two shapes come out. An identity with a realm loses its username and keeps the
realm, which is the construction Section 2.1.8 RECOMMENDS and the realm is what
routes the exchange. An identity with no realm, or with one the RFC 7542 grammar
refuses, becomes the fixed username `anonymous`, which the same paragraph allows.
The obligation binds a client that SUPPORTS TLS 1.3 rather than one that
negotiated it, and that is the only reading this code could act on: the Identity
Response leaves before any ClientHello, so no negotiated version exists yet.

**The realm comes from the peer's certificate when the configured identity has
none.** RFC 9190 Section 2.1.7 asks for it: "When the client certificate contains
an NAI as subject name or alternative subject name, an anonymous NAI SHOULD be
derived from the NAI in the certificate". A deployment whose `local-id` is an
FQDN would otherwise send the bare `anonymous`, which no realm routes, and
Section 2.1.3 says resumption is then likely impossible.

`naiSource` chooses the source and `anonymousNAI` still decides what is sent, so
a realm read out of a certificate arrives with its username already dropped.
Three certificate fields are read, in this order.

| Source | Why |
|--------|-----|
| subjectAltName rfc822Name | the form Section 2.1.7 names itself, "an identity such as an email address, which is already in NAI format" |
| subjectAltName otherName userPrincipalName | what an enterprise CA writes on an 802.1X client certificate. It holds `user@domain`, so it is an NAI as an alternative subject name |
| subject commonName | the "subject name" half of the same sentence. It is last, because RFC 5280 Section 4.2.1.6 makes the extension the place a name of a defined form is bound, while a common name is free text |

A dNSName is read from none of them, and that is the grammar's decision rather
than a gap. It carries no `@`, so RFC 7542 Section 2.2 reads `example.com` as a
utf8-username. Deriving `@example.com` from it would invent a realm the issuer
never asserted, and passing it on would put a permanent identifier on the wire.

The configured identity wins wherever it carries a realm, because that is the
realm the operator says the deployment routes on, and Section 2.1.3 asks for the
same realm again on a resumption. Certificate material that does not parse
yields no candidate and no error: the material is judged again by
`tls.X509KeyPair` when the handshake starts, which is where a load failure can
name the configuration, and the constructor runs before any handshake exists.

<!-- source: internal/core/eap/nai.go -- anonymousNAI, naiSource, certificateNAIs, validNAI -->

## Traps this code exists to avoid

**A resumed session skips every certificate check unless the peer rebuilds the
chain.** Go hands a resumed client no server Certificate message and calls
`VerifyPeerCertificate` never, so `serverChainCheck.chains` is empty; and
`Conn.loadSession` skips its own cached-chain sweep because this peer sets
`InsecureSkipVerify`. `serverChainCheck.rebuildResumedChains` is therefore the
ONLY thing that revalidates the cached chain on this role. It rebuilds from
`ConnectionState.PeerCertificates` at the CURRENT time and hands the result to
the Section 5.4 revocation gate. Reading `ConnectionState.VerifiedChains` instead
would answer nothing, because `InsecureSkipVerify` stops crypto/tls filling that
field on a full ze handshake too.

<!-- source: internal/core/eap/peer_chain.go -- serverChainCheck.verifyConnection, serverChainCheck.rebuildResumedChains -->

**A peer that stops reading after the handshake stores no ticket.** A
NewSessionTicket is a post-handshake message, and Go processes one only from
inside `Conn.Read`. `PeerSession.consumePostHandshakeRecords` is the reader that
keeps running after `HandshakeContext` returns. It also decrypts the RFC 9190
Section 2.5 indication and reports it in `PeerResult.Indication` for the
operator's log line.

<!-- source: internal/core/eap/peer.go -- PeerSession.runTLSClient -->
<!-- source: internal/core/eap/peer_indication.go -- PeerSession.consumePostHandshakeRecords -->

**On TLS 1.3 the peer REQUIRES that indication.** `requireSuccessIndication`
runs on the EAP-Success round and refuses the exchange unless the application
data it accumulated is exactly one octet equal to `0x00`. The version test reads
the NEGOTIATED version, so a TLS 1.2 exchange, which RFC 5216 governs and where
no indication exists, is untouched. Three outcomes are kept apart rather than
collapsed into one silence: an authenticator that sent nothing, a post-handshake
read that failed, and application data with the wrong value each carry their own
message.

This is STRICTER than the published RFC. Section 2.5 addresses its procedure to
the EAP-TLS server, and errata 7577, which proposes a peer-side requirement, is
in state Reported rather than Verified. Ze takes the position anyway, on the
section's own sentence that the keying material "can be made available to lower
layers and the authenticator after the authenticated success result indication
has been sent or received": an EAP-Success is unprotected, so without the
indication nothing protected says the authenticator succeeded, and the MSK feeds
the IKEv2 AUTH payload. strongSwan's charon takes the same position on its peer
half, which is what makes the strict reading interoperable.

<!-- source: internal/core/eap/peer_indication.go -- PeerSession.requireSuccessIndication -->

**EAP-TLS fragment reassembly needs a bound.** The reassembly buffer and the
peer-side buffered total are both capped. An unbounded reassembler is a memory
exhaustion path an unauthenticated peer can drive.

Reassembly also refuses a malformed fragment train, on the authenticator and
the peer alike. A first fragment with M set and L clear is refused before any
of its octets are buffered, because RFC 5216 Section 3 says L "MUST be set for
the first fragment of a fragmented TLS message". A fragment that carries the
total past the declared TLS Message Length is refused, and so is a train that
ends with fewer octets than declared. None of these reaches crypto/tls.

<!-- source: internal/core/eap/eap_tls.go -- tlsFragmenter.reassemble, eapTLSMaxReassembly, eapTLSMaxPeerBuffered -->

**A trust anchor must be checked, not assumed.** The peer verifies the server
chain against the configured roots through an explicit callback.
`serverChainCheck` holds chain building, revocation checks, and RFC 2818
Section 3.1 server identity verification together. The two crypto/tls callbacks
see different halves of what the checks need. `verifyPeerCertificate` builds
the chain while `InsecureSkipVerify` keeps `ServerName` empty. `verifyConnection`
reads the negotiated version (RFC 9190 Section 5.4) and checks revocation, OCSP
stapling, and `PeerTLSConfig.ServerIdentity` on both full and resumed sessions.

<!-- source: internal/core/eap/peer.go -- PeerTLSConfig -->
<!-- source: internal/core/eap/peer_chain.go -- serverChainCheck -->

**A chain nobody can answer for is refused, not admitted.** On TLS 1.3 an end
holding no revocation list performs no check, and an unchecked chain is what the
Section 5.4 MUST forbids, so the handshake fails with a message naming the
remedy. A list that revokes nothing is a real answer and completes the session.
The two states are kept apart all the way from the config: `CACertEntry.CRLPEM`
answers nil for a CA with no list. TLS 1.2 is governed by RFC 5216 Section 5.4
instead, which asks only that the implementation "MUST support the use of
Certificate Revocation Lists (CRLs)", so a TLS 1.2 session with no list
completes.

**A list Ze cannot fully read answers nothing.** RFC 5280 Section 5.2: "If a CRL
contains a critical extension that the application cannot process, then the
application MUST NOT use that CRL to determine the status of certificates."
Section 5.3 says the same of a critical entry extension. crypto/x509 keeps every
CRL and entry extension with its critical flag and judges none of them, so
`crlSet.currentListFrom` skips a list that carries any critical CRL extension
(a delta CRL indicator, an issuing distribution point) or any critical entry
extension, and the refusal names the extension's OID. Ze processes none of
them, and Section 5.2.5 allows the status of a certificate the list does not
name to be treated as unknown. Unknown is the stale-list case: under a
configured source the chain is refused unless another current list from the
same issuer answers. A non-critical extension Ze does not know is ignored.
strongSwan is narrower: its `x509_crl.c` `parse` reads the delta CRL
indicator itself and refuses a list with any other critical extension it does
not handle (an issuing distribution point among them) while
`x509.enforce_critical` is on, its default.

**Both roles filter the chains Verify built before they read one.**
`certpath.Conforming` drops the chains that break the RFC 5280 path rules
crypto/x509 leaves out. It runs in `verifyPeerCertificate` and
`rebuildResumedChains` on the peer, and on the authenticator in
`clientChainVerifier.verify` or, with no configured intermediates, in
`VerifyConnection` over the chains crypto/tls verified. The revocation, stapling
and identity checks see only what is left. `currentListFrom` also asks
`certpath.CheckCRLIssuer`, so a list is not read when the key usage of its issuer
does not set cRLSign (`docs/architecture/pki/pki-store.md`, "Certification path
rules"). An authenticator whose `intermediate-certificate` list holds a CA with a
key usage extension that sets no bit is refused before any exchange
(`parseIntermediateCAs`), and each refusal of that list ends with its fix. The https request of the later status check applies the
same path rules to the responder's chain (`ocspClient`).

<!-- source: internal/core/certpath/certpath.go -- Conforming, CheckCRLIssuer, EmptyKeyUsage -->
<!-- source: internal/component/ike/engine/postauth_revocation.go -- ocspClient -->
<!-- test: internal/core/eap/rfc5280_path_rules_test.go -->

**IKE certificate authentication uses the same judge.**
`VerifyChainsNotRevoked` is the entry point the IKE engine calls for a peer
chain, over the lists of every `pki ca` entry on that chain
(`ipsec-6-ikev2-crypto.md`, "Peer certificate validation"). `checkChain` speaks
for no protocol, and the EAP-TLS caller adds its own `eap-tls:` prefix and its
RFC 9190 Section 5.4 reference. Both go in front, because the refusal can end
with the line of its fix.

<!-- source: internal/core/eap/revocation.go -- crlSet, parseCRLs, checkChainRevocation, VerifyChainsNotRevoked, crlSet.checkChain, crlSet.currentListFrom, revocationEntry -->
<!-- source: internal/component/ike/engine/responder_eap.go -- eapTLSServerConfig -->

**One judge decides what an OCSP response says, whatever brought it.** A stapled
response arrives inside the handshake and a fetched one arrives after it, and
both are put to `CheckCertificateStatus`. It requires four things together: the
issuer signed the response, or a responder that issuer delegated to by the OCSP
signing extended key usage RFC 6960 Section 4.2.2.2 names; the response answers
about this certificate's serial number; it speaks for now, so a `thisUpdate`
ahead of the clock and a passed `nextUpdate` are both refused, exactly as a CRL's
`nextUpdate` is; and the status is good, because "revoked" and "unknown" are both
statements that the certificate cannot be relied on.

<!-- source: internal/core/eap/ocsp.go -- CheckCertificateStatus, delegatedOCSPSigner -->

**A status a peer cannot READ is treated as a status that is not there.** Under
`certificate-status-request` the peer refuses any CertificateEntry except the
trust anchor whose CertificateStatus is not valid, and Go surfaces the stapled
status of the LEAF entry alone: `unmarshalCertificate`
(`crypto/tls/handshake_messages.go`) skips the extensions of every later entry,
because "this library only supports OCSP and SCT for leaf certificates". RFC 8446
Section 4.4.2.1 lets a conformant server answer for the whole chain, so an
intermediate below the trust anchor is an entry whose status exists on the wire
and not in Ze's hands. Section 5.4's own sentence decides it: an entry without a
valid status is invalid, and "not sent" and "not visible" are the same bytes to
this role. A deployment that turns the leaf on therefore needs its authenticator
certificate signed directly by the trust anchor. What would lift that is a
crypto/tls that exposes each entry's extensions, and nothing in Ze can.

<!-- source: internal/core/eap/ocsp.go -- checkStapledChainStatus, checkStapledChain -->

**The later revocation check belongs to the engine, because it needs the tunnel
the EAP exchange was run to obtain.** RFC 9190 Section 5.4 asks the peer to check
again "after authentication completes and network connectivity is available", and
the EAP-TLS peer has no network of its own. `runEstablished` starts the check
after the Child SA is installed and its routes are announced, so the ordering is
the requirement rather than a convenience, and the check must not hold the SA up
because the SA is what gives it a network. It reads the chain the handshake
accepted (`PeerSession.ServerChains`), asks each certificate's own responder over
https, and reports one of three outcomes: a revocation closes the SA through the
owner loop, a good answer is logged, and an answer nobody gave leaves the SA up
with a warning. The https requirement is Section 5.4's "An EAP peer MUST use a
secure transport", and a certificate naming an http responder is refused before
any connection opens.

<!-- source: internal/component/ike/engine/postauth_revocation.go -- startServerCertRecheck, checkServerChainStatus, fetchCertificateStatus, ocspClient -->
<!-- source: internal/core/eap/peer_chain.go -- PeerSession.ServerChains -->

**A round-trip cap keeps a broken authenticator from looping forever.**

<!-- source: internal/core/eap/peer.go -- maxEAPRounds -->

**An MS-CHAPv2 Success packet is a claim, not a proof.** The peer recomputes the
Authenticator Response from the Authenticator Challenge and the NT-Response it
retained, compares it with the S= value in constant time, and ends the session
on every other shape, the packet with no Message included. A peer that only
checks that 40 characters parse as hexadecimal authenticates against any
responder at all.

<!-- source: internal/core/eap/peer.go -- handleMSCHAPv2Success, parseAuthenticatorResponse -->

**An EAP-Success is a claim too, and the peer reads it only after the method
conversation concluded.** RFC 3748 Section 4.2 makes the peer discard a Success
sent before that point, so a rogue authenticator cannot skip the method by
answering "Success" first. `PeerSession.Process` switched on the Code before it
read the state until 2026-09-01, and a Success arriving at the identity round
returned `Done` with an all-zero MSK. Two packets share that guard: a Failure
arriving after both ends indicated success is dropped as well, and a Code
outside 1-4 is dropped by the peer and by the authenticator.

A discard is not an error. `handleEAPResponse` (`internal/component/ike/engine`)
puts the SA in `StateDead` for any non-nil `PeerResult.Err`, so a discard that
reported one would trade the bypass above for a denial of service: one forged
packet would end the exchange. The SA stays in `StateEAPInProgress`. Undefined
Codes and wrong-role Responses are discarded before the round counter, so a
flood of those packets cannot spend the termination budget. Defined packets
addressed to the peer still count toward `maxEAPRounds`, including those
discarded by a later method or state check. The carrier's retransmission budget
remains the bound when no usable reply arrives.

**The silence is owed to the authenticator, not to the operator.** The drop is
`PeerResult.Discarded`, a field rather than the absence of the other three
outcomes, because dropping a packet and falling out of a branch nobody wrote
look identical on the wire: each sends nothing and each ends no exchange. The
caller logs `ike: EAP packet discarded` with the Code, so an operator whose peer
is being fed forged EAP-Success packets learns it.

<!-- source: internal/core/eap/peer.go -- PeerSession.Process, peerStateMethodDone, peerDiscard -->
<!-- source: internal/core/eap/eap.go -- Session.Process -->

## Proof

`test/interop-ipsec/scenarios` carries `eap-mschapv2` and `eap-tls`, with
Ze as the initiator and strongSwan as the authenticator. The MS-CHAPv2 and MD4
primitives worked against strongSwan on the first run; what interop found was
elsewhere. See `docs/architecture/ike/rfcgate-1b-rfc7296-pilot.md` for the five
defects that a same-implementation suite could not see.

`responder-eap-tls13-leaf-only-client` puts Ze in the authenticator seat
against a strongSwan client whose certificate an intermediate CA issued and
whose certificate message carries the leaf alone; it establishes only through
the `intermediate-certificate` list.

For Code-admission changes, run both `eap-mschapv2` and
`responder-eap-mschapv2` through
`IPSEC_INTEROP_SCENARIO=<scenario> ./le test integration interop-ipsec`.
The initiator checker requires established IKE and Child SAs and strongSwan
XFRM state; when Ze has XFRM state it also checks tunnel traffic. The responder
checker requires establishment, terminates the first SA, then drops replies and
requires strongSwan to retransmit and establish again without Ze reprocessing
the duplicate. These cover legitimate EAP exchanges with Ze in each role.
`eap-tls13` and `responder-eap-tls13` require TLS-method establishment and XFRM
state on both ends. The initiator scenario also requires tunnel traffic; the
responder scenario checks strongSwan's protected success indication.

<!-- source: internal/le/test/integration/gates.go -- ipsec.interop.scenario -->
<!-- source: internal/le/interoplab/ipsec/checkers.go -- checkEAPMSCHAPv2, checkResponderEAPMSCHAPv2, checkEAPTLS13, checkResponderEAPTLS13 -->

These stock strongSwan scenarios do not inject undefined or wrong-role EAP
Codes. The adversarial regression is
`TestEngineDiscardedEAPCodesPreserveExchange`, which drives Ze's encrypted IKE
entry points and completes authentication after more than twenty ignored
packets per round. It is not an interop result and must not be reported as one.
Record the real scenario runs separately from this regression; neither a run
nor a full RFC conformance verdict follows from adding the tests.

<!-- source: internal/component/ike/engine/rfc3748_eap_discard_admission_test.go -- TestEngineDiscardedEAPCodesPreserveExchange -->

`eap-tls` runs against a STOCK strongSwan, which lands on TLS 1.2 and
negotiates no RFC 7627 extended master secret. Ze cannot derive the RFC 5216
Section 2.3 MSK there, so the scenario asserts the refusal rather than a tunnel:
the TLS handshake and every EAP-TLS fragment complete, ze logs one line naming
the peer, the negotiated version, RFC 7627 and the three remedies, and neither
end installs an XFRM SA. `eap-tls13` is the same exchange with
`charon.tls.version_max = 1.3` on the same image, and it carries the ESP
data-plane assertions.

**No strongSwan scenario can observe ze's anonymous NAI, and that is a property
of charon.** Its EAP-TLS server looks the peer certificate up BY the EAP
identity: `process_cert_verify` (strongSwan 5.9.14 `src/libtls/tls_server.c`)
calls `tls_find_public_key` with `this->peer`, and `load_method`
(`src/libcharon/sa/ikev2/authenticators/eap_authenticator.c`) sets `this->peer`
to the EAP-Response/Identity whenever `eap_id` is `%any`. RFC 9190 Section 2.1.8
forbids a TLS 1.3 client from putting a permanent identifier there, so no
anonymous NAI of any shape can name the certificate, and charon answered `no
trusted certificate found for 'anonymous' to verify TLS peer`. RFC 9190
Section 2.2 permits the policy: the Identity Response "is not authenticated by
EAP-TLS", and a server MAY reject a conversation whose identity does not match
its policy. Both scenarios therefore name `eap_id = ze-test-client`, which keys
that lookup on the configuration. charon then takes the
"using configured EAP-Identity" branch and sends no EAP-Request/Identity at all.
`anonymousNAI` is proven by `rfc9190_nai_test.go` and its discrimination
records, not by the lab.

`eap-nak-method-negotiation` puts strongSwan in front of ze offering an
authentication Type ze does not run. It proves one thing: strongSwan reads ze's
Type-3 Nak as a Nak rather than as a malformed Response. The scenario waits for
`initiating EAP_MD5 method`, which is charon offering Type 4, then for
`EAP/RES/NAK`, which is charon's own summary of the Response it decoded. Neither
end then installs an XFRM SA.

The scenario proves nothing about the Type the Nak asks for. The strongSwan
image includes no `eap-dynamic` plugin, which is the only charon plugin that
answers a received Nak by offering another method. So charon ends the exchange
instead of switching method. Two other tests prove the desired-Type octet.
`rfc3748_nak_test.go` `TestNakNamesTheConfiguredMethod` reads it from the
encoded Response. `test/ipsec/ipsec-eap-nak-unacceptable-type.ci` reads it from
ze's own authenticator, which logs `the peer refused type 13 with a Nak asking
for type 26`.

`responder-eap-tls13-revoked-client` is `responder-eap-tls13` with one file
changed: the CRL ze holds for the trusted CA lists the strongSwan client
certificate's serial number. Ze is the EAP-TLS SERVER in both, the client
certificate is valid and issued by that CA in both, and the sibling scenario
establishes with the same material. So the refusal this one asserts can only be
the revocation check. Ze logs the certificate, its serial number, the CA that
withdrew it and RFC 9190 Section 5.4, and neither end installs an XFRM SA.

Ze writes that line on the round that sends the fatal TLS alert, which is what
makes it readable here at all. charon abandons the exchange after the alert
rather than answering it, so the EAP-Failure round never happens, and a refusal
reported there would leave ze saying nothing but the 30s handshake timeout. The
scenario asserts both accounts: charon's, which is ze's wire output read by
another implementation, and ze's own, which is what an operator has.

`responder-eap-tls13-unauthorized-client` changes one line of
`responder-eap-tls13`: `allowed-identities` requires `other-client.example.com`
instead of charon's `DNS:swan-eap-client` leaf. `eap-tls13-unauthorized-server`
changes one line of `eap-tls13`: `server-identity` requires
`other-server.example.com` instead of charon's `IP:172.28.0.3` leaf. Both
scenarios assert charon logs `received fatal TLS alert 'bad certificate'` and
`EAP_TLS method failed`. They also assert Ze logs the SAN identity refusal and
neither end installs an SA or XFRM state.

<!-- source: internal/core/eap/eap_tls.go -- exportEAPTLSKeys, eapTLS12ExportRefused -->
<!-- source: internal/core/eap/peer.go -- naks, nakResponse -->
<!-- source: internal/le/interoplab/ipsec/checkers.go -- checkEAPNakMethodNegotiation, eapNakFacts, checkResponderEAPTLS13RevokedClient, checkResponderEAPTLS13UnauthorizedClient, checkEAPTLS13UnauthorizedServer -->
