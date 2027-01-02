# EAP authentication and NAT traversal

Site-to-site peers authenticate with a pre-shared key or with X.509. A road
warrior client uses the IKEv2 client built into its operating system, and those
default to EAP. NAT traversal is the other half: without it an IPsec tunnel
fails whenever either peer sits behind a NAT device.

<!-- source: internal/core/eap/eap.go -- Session, Method, MethodResult, Packet, Session.PeerID, Session.PeerIDs -->
<!-- source: internal/core/eap/eap_mschapv2.go -- EAP-MSCHAPv2 method -->
<!-- source: internal/core/eap/eap_md5challenge.go -- EAP MD5-Challenge method -->
<!-- source: internal/core/eap/eap_tls.go -- tlsMethod, tlsFragmenter, exportEAPTLSKeys, eapTLSPeerName -->
<!-- source: internal/core/eap/identity.go -- AllowedIdentity, ServerIdentity, ParseAllowedIdentity, ParseServerIdentity, IsUnambiguousFQDN, extractCertificateIdentities, certificatePrimaryID, authorizePeerCertificate, verifyServerCertificate -->
<!-- source: internal/component/ike/transport/nat.go -- NATDetectionHash, DetectNAT, AddNonESPMarker, StripNonESPMarker -->
<!-- source: internal/component/ike/transport/keepalive.go -- Keepalive -->
<!-- source: internal/component/ike/engine/eap_auth.go -- computeEAPAuth, eapAuthSecret, computeAuthFromSharedSecret, verifyAuthFromSharedSecret, newEAPSession -->
<!-- source: internal/component/ike/ipsec/validate.go -- IsEAPMode, IsEAPPasswordMode -->

## RFC obligations carried by this code

- RFC 3748 defines the EAP framework: the packet format, the identity exchange,
  and the request and response alternation. The framework tests are tagged
  against it.
- RFC 3748 Section 5 states: "All EAP implementations MUST support Types 1-4,
  which are defined in this document, and SHOULD support Type 254." Ze supports
  Type 1 (Identity), Type 2 (Notification), Type 3 (Nak) and Type 4
  (MD5-Challenge). Type 4 carried an authorized deviation dated 2026-08-30.
  Thomas withdrew that authorization on 2026-09-01 and ordered Type 4
  implemented. The withdrawal is recorded in
  `plan/journal/gate-excludes-part-of-its-population.md`.
- The withdrawn deviation rested on RFC 7296 Section 2.16: "EAP methods that do
  not establish a shared key SHOULD NOT be used, as they are subject to a number
  of man-in-the-middle attacks". That sentence governs USE. It discharges no
  obligation to SUPPORT the Type. Section 5.4 applies the MD5-Challenge
  requirement to an authenticator that authenticates peers locally, and ze's
  authenticator does that.
- Type 4 is SELECTABLE, by `authentication { mode eap-md5 }` (2026-09-01). It is
  never a default and no other mode reaches it. `eapMethodType`
  (`internal/component/ike/engine/eap_auth.go`) is the one place a mode becomes a
  method Type. The authenticator, the peer and the warning all read it.
  `warnKeylessEAPModes` writes that warning once for each configuration that
  adopts a keyless method. Section 2.16 states a SHOULD NOT rather than a MUST
  NOT, so the choice is the operator's. The warning is what ze owes them.
- MD5-Challenge and MS-CHAPv2 both authenticate on one configured password.
  `ipsec.IsEAPPasswordMode` (`internal/component/ike/ipsec/validate.go`) is the
  one place that fact is declared. Five layers read it:

  | Layer | What it does with the answer |
  |-------|------------------------------|
  | `parseEAPUser` (`ipsec/config.go`) | reads the eap-user `password` leaf |
  | `parseAuthConfig` (`ipsec/config.go`) | reads the peer `pre-shared-secret` leaf |
  | `ValidateRemoteAccess` (`ipsec/validate.go`) | refuses an empty credential |
  | `eapMethodConfig` (`responder_eap.go`) | builds the authenticator's method |
  | `startEAPExchange` (`fsm.go`) | builds the peer's session |

  Each layer held its own copy of the list until 2026-09-01. A further password
  method then needed five edits, and one missed edit failed in silence.
- The AUTH payloads of an MD5-Challenge exchange come from SK_pi and SK_pr, not
  from an MSK. RFC 7296 Section 2.16: "If EAP methods that do not generate a
  shared key are used, the AUTH payloads in messages 7 and 8 MUST be generated
  using SK_pi and SK_pr, respectively." `eapAuthSecret` (`eap_auth.go`) asks the
  method through `eap.TypeDerivesKey` rather than reading the MSK array, because
  an all-zero MSK is also what a failed derivation leaves behind.
- RFC 3748 Section 7.10 asks a key-deriving method for two keys: "an EAP method
  supporting key derivation MUST export a Master Session Key (MSK) of at least 64
  octets, and an Extended Master Session Key (EMSK) of at least 64 octets."
  `exportEAPTLSKeys` (`internal/core/eap/eap_tls.go`) exports both for EAP-TLS. It
  asks the TLS exporter for the whole 128-octet Key_Material and cuts it where RFC
  5216 Section 2.3 cuts it, `MSK = Key_Material(0,63)` and `EMSK =
  Key_Material(64,127)`; RFC 9190 Section 2.3 keeps that split for TLS 1.3 and
  changes only the label and the context.
- Section 7.10 then confines the second key: "The EMSK is reserved for future use
  and MUST remain on the EAP peer and EAP server where it is derived; it MUST NOT
  be transported to, or shared with, additional parties, or used to derive any
  other keys." So the EMSK is an unexported field of `Session` and of
  `PeerSession`, `MethodResult` carries it in an unexported field and `PeerResult`
  carries it not at all, there is no accessor beside `Session.MSK`, and `Close`
  erases it. Go's visibility rule is the confinement: the IKEv2 carrier is in
  another package, so publishing the EMSK takes an edit inside
  `internal/core/eap`.
- EAP-MSCHAPv2 exports an EMSK too, and ze defines the derivation because no
  document does: draft-kamath-pppext-eap-mschapv2-02 Section 1 routes key
  derivation to RFC 3079, and neither writes the word EMSK. Nothing compares the
  value, because Section 7.10 says "The EMSK is not shared with the authenticator
  or any other third party" and Section 7.2.1 says "Use of the EMSK is reserved",
  so the key never reaches the wire and no interop rests on it.
- What DOES constrain it is Section 7.10's separation rule: "an attacker
  recovering the MSK or EMSK MUST NOT be able to recover the other quantity with
  a level of effort less than brute force." So `deriveEMSK`
  (`internal/core/eap/mschapv2.go`) does NOT derive the EMSK from the MSK. Both
  descend from the RFC 3079 Section 3 MPPE master key as siblings: the MSK by the
  two truncated SHA-1 MPPE keys, the EMSK by `HKDF-Expand(SHA-256, MasterKey,
  label, 64)`. Reaching either key from the other means inverting a one-way
  function to get back to the master key. Splitting the existing 64-octet MSK in
  two was not an option: Section 7.10 needs 64 octets on each side.
- RFC 3748 Section 5.2 makes the peer answer a Notification Request with a
  Notification Response, and forbids a Nak in answer to one. A Notification is
  not an error indication, so the peer state and every method field stay
  unchanged across it.
- RFC 3748 Section 5.3.1 makes the peer answer a Request for an authentication
  Type it does not run (4-253 and 255) with a Nak naming the Type it does run.
- RFC 3748 Section 5.7 sends a peer that cannot interpret an Expanded Type to
  Section 5.3.1, so a Type-254 Request draws the legacy Nak. Ze reads the Type
  octet of such a Request and nothing else of it, and composes no Expanded Nak.
- RFC 3748 Section 2.1 closes the Nak: "A peer MUST NOT send a Nak (legacy or
  expanded) in reply to a Request after an initial non-Nak Response has been
  sent."
- RFC 5216 Section 2.1.1: "If the EAP server sent a certificate_request
  message in the preceding EAP-Request packet, then unless the peer is
  configured for privacy (see Section 2.1.4) the peer MUST send, in addition,
  certificate and certificate_verify messages." Ze as EAP-TLS peer has no
  privacy mode, so it always sends its configured certificate. It answers
  through `GetClientCertificate`, never `tls.Config.Certificates`: crypto/tls
  picks from `Certificates` only a certificate whose issuer the
  certificate_request names, and otherwise sends an empty certificate_list and
  no certificate_verify. Whether the issuer is trusted is the authenticator's
  Section 5.3 decision, taken on the certificate it receives.
- RFC 5216 Section 2.1.3 requires a fatal alert to be delivered to the peer
  before the exchange ends. See the trap on two-round producers below.
- RFC 5216 Section 5.2 binds Peer-Id and Server-Id to `subjectAltName` whenever
  OID `2.5.29.17` is present. `extractCertificateIdentities`
  (`internal/core/eap/identity.go`) walks `subjectAltName` in wire order
  (`rfc822Name`, `dNSName`, `uniformResourceIdentifier`, `iPAddress`, and UPN
  `otherName` OID `1.3.6.1.4.1.311.20.2.3`). It never falls back to Subject CN
  or Subject DN when that extension exists. Only when `subjectAltName` is absent
  does it read the last Common Name RDN in `Subject.Names`, or a non-empty
  Subject DN for explicit `*` alone. `eapTLSPeerName`, `Session.PeerID` /
  `Session.PeerIDs`, and `PeerSession.ServerID` / `PeerSession.ServerIDs` all
  read from this extractor.
- RFC 5216 Section 5.3 requires both roles to validate that the certificate
  identities are appropriate and authorized for EAP-TLS, and RFC 9190 Section
  5.7 requires authorization policies to be enforced on resumed sessions too.
  `newTLSMethod` refuses an empty `AllowedIdentities` list or `*` mixed with
  other entries, compiles rules through `ParseAllowedIdentity` (exact DNS,
  single-label leftmost DNS wildcard `*.a.b`, exact NAI, `@realm` with at least
  two labels, exact IP matched strictly against `iPAddress` SAN, exact URI, or
  explicit lone `*`), and invokes `authorizePeerCertificate` inside both
  `VerifyConnection` callbacks (covering full and resumed TLS 1.3 handshakes).
  An unauthorized client draws a fatal `bad_certificate` alert delivered via
  `MethodResult.FinalRequest` and recorded in `Session.err` on the same round.
  The unauthenticated `EAP-Response/Identity` (`Session.Identity()`) is never
  consulted for authorization (RFC 9190 Section 2.2).

<!-- source: internal/core/eap/peer.go -- answerCertificateRequest, tlsClientConfig -->
- RFC 2759 Section 6 defines the MS-CHAPv2 Failure packet. A refused
  NT-Response is answered with it, carrying `E=691`, `R=0`, a fresh 32-digit
  `C=` challenge, `V=3` and `M=`, and the exchange ends behind that packet.
- RFC 2759 Section 9 gives the MS-CHAPv2 test vectors. The magic constants are
  used WITHOUT the trailing null byte. The RFC's C declarations size the arrays
  at 39 and then give 40 initializers, which is a defect in the RFC text.
  hostapd and strongSwan both exclude the null, and including it fails interop.
- RFC 1320 defines MD4, which MS-CHAPv2 needs for the NT password hash.

<!-- source: internal/core/eap/mschapv2.go -- ntPasswordHash, GenerateNTResponse, GenerateAuthenticatorResponse, DeriveMSK -->
<!-- source: internal/core/eap/md4.go -- md4Sum -->

## The two packets the framework composes

Type 2 and Type 3 are answered by the framework rather than by a method, so
`PeerSession.handleRequest` builds both packets and no method sees the Request.

A Notification Response is five octets and carries no Type-Data. RFC 3748
Section 5.2: "A Response MUST be sent in reply to the Request with a Type field
of 2 (Notification).  The Type-Data field of the Response is zero octets in
length."

| Offset | Bytes | Field | Value |
|--------|-------|-------|-------|
| 0 | 1 | Code | 2 (Response) |
| 1 | 1 | Identifier | The Notification Request's Identifier |
| 2 | 2 | Length | 5 |
| 4 | 1 | Type | 2 (Notification) |

A legacy Nak is six octets and names one desired Type. RFC 3748 Section 5.3.1:
"The Type-Data field of the Nak Response (Type 3) MUST contain one or more
octets indicating the desired authentication Type(s), one octet per Type, or the
value zero (0) to indicate no proposed alternative."

| Offset | Bytes | Field | Value |
|--------|-------|-------|-------|
| 0 | 1 | Code | 2 (Response) |
| 1 | 1 | Identifier | The refused Request's Identifier |
| 2 | 2 | Length | 6 |
| 4 | 1 | Type | 3 (Nak) |
| 5 | 1 | Desired Type | 26 for EAP-MSCHAPv2, 13 for EAP-TLS |

The desired octet is the configured method and is never the zero. Zero means "no
proposed alternative", and ze always holds the method the operator configured,
so naming it turns a refusal into the negotiation the section intends. A
Type-254 Request draws this same packet.

<!-- source: internal/core/eap/peer.go -- handleRequest, notificationResponse, nakResponse, naks -->
<!-- source: internal/core/eap/eap.go -- TypeNotification, TypeNAK, typeAuthenticationLow, typeAuthenticationHigh -->

## Decisions

**MD4 is implemented here, not taken from a dependency.** Go removed
`crypto/md4` from the standard library and from `x/crypto`. The implementation
is short and is checked against the RFC 1320 test vectors. Any protocol that
needs MD4, MS-CHAPv2 and NTLM among them, has to bring its own.

**EAP session state is stored on the SA as `any`.** Importing the eap package
into the engine package would create an import cycle.

The EAP session and MS-CHAPv2 method assign their private phases locally, so
an unnamed phase is an internal defect and their dispatch switches panic with
`BUG:`. Completed phases remain explicit: the session returns no packet, and
the MS-CHAPv2 method returns `ErrMethodFailed`. Received EAP codes and method
data still pass through the existing packet validation and refusal paths.

**The Request Type decides the outcome before any method sees the packet.**
`PeerSession.handleRequest` produces four outcomes: a Notification Response, a
legacy Nak, a method dispatch, or a silent discard. Three of the four belong to
the framework rather than to a method. A router that sent every Type into the
method first, which this did until 2026-09-01, gave all four situations one
answer: an error that killed the IKE SA. Each method now reads its own opcode or
flags, because the Type is settled above it.

**The peer can Nak until it answers a method Request.** `methodCommitted` is RFC
3748 Section 2.1's "initial non-Nak Response", and the Identity Response does not
set it. Section 5.4 describes a Nak sent in answer to the Request that follows
the Identity Response, so a boundary that counted the Identity Response would
make the Section 5.3.1 Nak unreachable in every conversation ze can have. The
flag is set when the method ANSWERS a Request, not when one arrives, because a
method that discarded or failed has sent nothing. After the commitment an
authentication Request is discarded rather than refused with a Nak.

**The authenticator records what a Nak asked for.** `Session.nakRefused` writes
the desired Types and the offered Type into `Session.err` before it sends the
EAP-Failure. RFC 3748 Section 4.2 gives an EAP-Failure a Code, an Identifier and
a Length and no field for a reason, so those octets are the only word the peer
gets about why. Discarding them, which this did until 2026-09-01, left an
operator reading "authentication failed" with no way to learn that the far end
wanted a method ze does not run.

<!-- source: internal/core/eap/peer.go -- handleRequest, commitMethod, methodCommitted -->
<!-- source: internal/core/eap/eap.go -- Session.nakRefused, nakRefusal -->

**An EAP message whose Length exceeds its octets is discarded, and the IKE SA
lives.** RFC 3748 Section 4 states: "A message with the Length field set to a
value larger than the number of received octets MUST be silently discarded."
`PayloadEAP.ReadFrom` returns `wire.ErrEAPLengthExceedsData` for that case, not
`ErrTruncated`. The three handlers that parse an IKE_AUTH chain carrying EAP
(`handleAuthResponse`, `handleEAPResponse`, `handleResponderEAP`) ask
`eapMessageDiscarded` first. On a match they drop the IKE message and change
nothing: no state, no Message ID, no timer, no notification. RFC 7296 Section
3.10.1 INVALID_SYNTAX answers a malformed IKE message, and this is malformed EAP
contents. Until 2026-09-29 the parse error set `StateDead`, so one bad EAP Length
ended the IKE SA.

**An unprotected IKE_AUTH response is dropped, and the half-open SA lives.**
RFC 7296 Section 2.21.4 states: "A peer receiving such an unprotected Notify
payload MUST NOT respond and MUST NOT change the state of any existing SAs."
`handleAuthResponse` and `handleEAPResponse` open every IKE_AUTH response through
`openProtected`, which drops one that carries no SK payload, such as the
INVALID_IKE_SPI a node that lost the SPIs sends, and one whose integrity check or
AEAD tag fails, sends nothing, and counts it under
`ze_ipsec_error_notify_suppressed_total{reason="handshake-unauthenticated"}`. RFC
7296 Section 2.4 covers the second kind: an endpoint "MUST NOT conclude that the
other endpoint has failed based on ... IKE messages that arrive without
cryptographic protection". The SA keeps its state and its retransmission schedule
in the first exchange, the RFC 4739 second exchange and each EAP round. Until
2026-10-11 a response with no SK payload set `StateDead`, and until 2026-11-11 so
did one whose checksum failed, so one forged datagram carrying the two SPIs ended
an initiator's handshake. `TestErrUnprotectedNotifyLeavesHalfOpenSA` delivers the
bytes `sendInvalidIKESPI` writes through `routeInbound`, and
`rfc7296_unprotected_response_test.go` delivers forged responses in each state.

<!-- source: internal/component/ike/engine/fsm.go -- handleAuthResponse, handleEAPResponse -->
<!-- source: internal/component/ike/engine/protected_input.go -- openProtected -->
<!-- source: internal/component/ike/engine/eap_auth.go -- eapMessageDiscarded -->
<!-- source: internal/component/ike/wire/payload_eap.go -- ErrEAPLengthExceedsData -->

**Code admission precedes exchange state and the peer's round budget.** RFC 3748
Section 4 requires both roles to discard undefined Codes. Sections 2.2 and 2.3
route Request, Success and Failure to the peer, and Response to the
authenticator. An authenticator session therefore discards Request, Success and
Failure instead of answering them with Failure; a peer session discards Response.
These packets change no identifier, method state, keys or round count. More than
twenty such packets cannot exhaust the peer's twenty-round exchange budget.
Defined packets addressed to the receiving role still undergo the existing
method, state and round-limit checks.
During an active IKE EAP exchange, `handleEAPResponse` returns on a discard
before resetting the retransmission deadline or retry count. Ignored Codes
therefore cannot keep postponing the outstanding IKE request.

`rfc3748_eap_discard_admission_test.go` drives both encrypted IKE receive entry points,
holds back each legitimate packet while delivering ignored Codes, then requires
the same exchange to derive matching MSKs and produce a verifiable final AUTH.
`rfc3748_role_budget_test.go` also snapshots the library's private state and
method across each discarded packet. These are regression tests, not evidence
of a run against an independent peer.

<!-- source: internal/core/eap/eap.go -- Session.Process -->
<!-- source: internal/core/eap/peer.go -- PeerSession.Process -->
<!-- source: internal/component/ike/engine/rfc3748_eap_discard_admission_test.go -- TestEngineDiscardedEAPCodesPreserveExchange -->

**EAP-TLS runs Go's `crypto/tls` over a custom `net.Conn`.** The transport pipes
TLS records through EAP request and response packets. Implementing TLS again was
rejected.

**Virtual IP leases come from one engine-wide registry, never from a pool.** A
`Pool` is an immutable descriptor: its IPv4 and IPv6 ranges and the DNS servers
sent with a lease. Every lease is taken through `Registry.Acquire`, which keys
each live lease by its full address, so two pools, or one pool rebuilt on a
reload, can never hand one address to two peers (RFC 3948 Section 5.1). The
registry lives as long as the engine; a pool edit replaces the descriptor and
leaves live leases held until their IKE SA releases them.

An owner (the peer) holds at most one address per pool and family. A second
`Acquire` for the same slot returns the same lease with one more holder, which
is what reauthentication and a parallel re-initiation need. Otherwise the
order is: the requested address when it is a free host address of the range
(for IPv6 outside the prefix, its interface identifier placed inside the
prefix); the owner's last released address while it is still free; the next
free address after a rotating per-pool cursor, so a just-released address is
not handed to someone else while another is free. Only the requested family is
leased. `Release` drops one holder and frees the address at the last one; a
release the registry did not grant returns `ErrNotAllocated`. A lease a pool
edit moved off its slot is not remembered as the owner's last address when it is
released: the slot already holds its in-range successor, whose own release is the
one remembered. `NewPool` refuses
an IPv4 prefix outside /8 to /30 and an IPv6 prefix outside /48 to /126, and an
IPv6 pool hands out at most 65535 host identifiers, so every scan is bounded.

<!-- source: internal/core/eap/pool.go -- Pool, NewPool, Registry, Acquire, Release, HeldIn -->

**NAT detection hashes compare in constant time.** The comparison is not
security sensitive, because a SHA-1 NAT detection hash is public. The
constant-time form is what the rest of this codebase uses, so it is what this
uses.

## Traps this code exists to avoid

**MD4 round-function rotation indexes by the loop counter.** Using the word
index from the permutation table produces a hash that is wrong and looks
plausible.

**A hash length mismatch reads as "NAT present".** `DetectNAT` first took an
8-byte array for the received hash. NAT detection hashes are 20-byte SHA-1, so
every comparison failed and every peer looked NATed. The parameter is a slice.

**EAP-TLS is asynchronous by construction.** TLS runs in a goroutine that reads
and writes through the transport, so the transport needs mutex-protected buffers
and a notification channel.

**A result type with two fields whose consumer branches on one silently loses
the other.** `MethodResult` carries a response and an error. `Session.handleMethod`
tests the error first and answers with a failure packet. A fix that set BOTH
looked complete and put nothing on the wire: the EAP-TLS fatal alert that RFC
5216 Section 2.1.3 exists to deliver was dropped for two commits. Ze as EAP PEER
needs the mirror of the same fix, because the authenticator waits for a reply
that the peer was discarding.

**A method's last word has its own field, `MethodResult.FinalRequest`.** The
paragraph above is why: a packet returned in `Response` beside a non-nil `Err`
is discarded. `FinalRequest` is read first, it fails the exchange as it goes
out, and it obliges `Err` to be set beside it. Both methods that owe a refused
peer a packet use it: MS-CHAPv2 for the Failure packet RFC 2759 Section 6
defines, and EAP-TLS for the fatal alert of RFC 5216 Section 2.1.3.

**The cause is recorded on the round it is COMPUTED, never on the round after.**
EAP-TLS parked its certificate failure on a field the next round read, and that
next round is the one Section 2.1.3 makes the server wait for. The peer decides
whether it ever arrives: strongSwan abandons the exchange after ze's alert, so
ze's whole account of a revoked client certificate was the 30s handshake timeout,
and a refused certificate read exactly like a dead network. `FinalRequest` closed
it, because `Session.finalRequest` writes `Session.err` as the last word goes out.
`handleResponderEAP` (`internal/component/ike/engine`) reads that error on every
round and writes `ike: EAP authentication failed` on the round it first appears,
which is one line for one refusal whether or not the peer answers.

**A refusal still costs two rounds, and the lower layer is why.** RFC 3748
Section 4.2 makes the authenticator send an EAP-Failure after a failure result
indication, "regardless of the response from the peer", and RFC 7296 Section 2.16
gives each IKE_AUTH message one EAP payload. So the MS-CHAPv2 Failure packet and
the EAP-Failure cannot share a round. The authenticator parks in `stateLastWord`
and answers whatever comes back with the EAP-Failure; the peer acknowledges the
Failure packet with the OpCode alone so that round exists, and reports the E=
error code when the EAP-Failure arrives. A peer that ended the conversation on
the Failure packet would leave the authenticator no round to meet Section 4.2 in.

**The peer answers the closing round before it judges it.** On TLS 1.3 the
authenticator's last EAP-Request carries the RFC 9190 Section 2.5 protected
success result indication, and `readAndSendTLS` answers it with the no-data
EAP-Response step 4 asks for whatever the record held. The verdict is taken one
round later, on the EAP-Success, because RFC 5216 Section 2.1.3 makes the
authenticator wait for that response before it may conclude: a peer that refused
on the spot would leave the wait unsatisfied, which is the same reply-first
discipline `pendingErr` exists for. What the verdict requires is in
`ipsec-11-interop-eap.md`.

<!-- source: internal/core/eap/peer.go -- PeerSession.readAndSendTLS -->
<!-- source: internal/core/eap/peer_indication.go -- PeerSession.requireSuccessIndication -->

<!-- source: internal/core/eap/eap.go -- MethodResult, Session.handleMethod, Session.failure -->
<!-- source: internal/core/eap/eap_tls.go -- tlsMethod.Process, tlsMethod.Close -->
<!-- source: internal/core/eap/peer.go -- PeerSession.handleTLSRequest, readAndSendTLS -->
<!-- source: internal/component/ike/engine/responder_eap.go -- handleResponderEAP -->

## NAT traversal

When NAT is detected, the SA carries the flag and the child install sets the UDP
encapsulation attribute on the XFRM SA, which is what puts ESP inside UDP. The
flag propagates to child creation without a second decision.

The encapsulation ports come from the IKE SA, never from a constant (RFC 3948
Section 2.1: "the Source Port and Destination Port MUST be the same as that used
by IKE traffic,"). `childEncapPorts` answers them for every Child SA, the first
one of IKE_AUTH, a CREATE_CHILD_SA one and a rekeyed one alike: the remote port is
the peer's authenticated IKE endpoint, so a peer whose NAT maps UDP 4500 to port Y
receives ESP on Y, and the local port is the port of the NAT-T socket this node
sends IKE from (under MOBIKE, its current local path). A rekeyed Child SA reads
them again rather than copying the retired pair's (RFC 4555 Section 3.3). A peer
port of 500 that a NAT chose is followed; this node's own port is never 500
(RFC 7296 Section 2.23). With no authenticated endpoint there is no port to
follow, so the Child SA is refused and nothing is installed: a responder answers
without the Child SA, and an initiator that already has the peer's answer sends
an INFORMATIONAL Delete for the pair and keeps the IKE SA. The EAP responder
adopts the endpoint once the final AUTH-from-MSK verifies, before it builds the
Child SA, as the non-EAP responder does before `buildAuthResponse`.

A tunnel-mode Child SA also takes its tunnel remote address from the IKE SA once
the peer's endpoint is authenticated (`peerTunnelAddress`), so a CREATE_CHILD_SA or
a rekey after the peer moved sends ESP where IKE now goes. A MOBIKE SA is not
given it on rekey: its address moves by UPDATE_SA_ADDRESSES and the migration,
after the return routability check (RFC 4555 Section 3.7). `installChildSA` refuses
a Child SA that needs encapsulation and reached it with a zero port, before anything
is installed.

<!-- source: internal/component/ike/engine/create_child.go -- childEncapPorts, takeEncapPorts, peerTunnelAddress, takePeerTunnelAddress -->
<!-- source: internal/component/ike/engine/child.go -- installChildSA -->
<!-- source: internal/component/ike/engine/responder_eap.go -- handleResponderEAP -->

### The rebind: a NAT that moves the peer after establishment

A NAT can re-map the peer to a new public port, or a new address, after the IKE SA
is up: its binding times out on a quiet tunnel, or it restarts. The peer's next
authenticated, in-window message (on a quiet tunnel, its DPD or its answer to
Ze's) then arrives from the new endpoint.
With MOBIKE not negotiated and this node not behind a NAT,
`adoptAuthenticatedEndpoint` adopts it (RFC 7296 Section 2.23: such a node
"SHOULD send all packets (including retransmission packets) to the IP address and
port in the validated packet,") and reports the move. The installed Child SAs
still encapsulate to the old endpoint, so `rebindChildSAs` moves them, deciding
once for the IKE SA:

| Case | What happens | Log line |
|------|--------------|----------|
| The installed pair is transport mode, and the peer changed address (not only port) | The IKE SA closes: a transport-mode Child SA's selectors name the IKE SA's address pair (RFC 7296 Section 2.23.1), so neither a migration nor a rekey can follow the peer. It is set up again only with the configured remote address (the initiator redials it, and the responder accepts only it), so a peer that keeps its new address needs that address configured | Warn, "a transport-mode Child SA cannot follow it, so the IKE SA is closed", ending with `set vpn ipsec site-to-site peer <name> remote-address <new address>` |
| Tunnel mode, the pair encapsulates ESP in UDP, and the dataplane can migrate (`childMigrationAvailable`, the predicate MOBIKE negotiation uses) | The current pair and a distinct superseded pair are migrated in place to the new endpoint, from the NAT-T socket's port, keeping their SPIs, keys and replay state | Info, "Child SAs migrated to the new address and port" |
| Transport mode with the address unchanged, a tunnel-mode pair on a peer configured for transport mode (`reason` "the peer is configured for transport mode"), a pair that does not encapsulate ESP in UDP (a migration would encapsulate it), a dataplane without a `TunnelMigrator` (VPP, a kernel without `XFRM_MSG_MIGRATE_STATE`), or a parallel IKE SA setting up a pending child | A Child SA rekey is owed; the owner tick raises it beside the soft lifetime, so a hold defers it and never drops it. The rekeyed child takes the IKE SA's ports and, in tunnel mode, its peer address (`takePeerTunnelAddress`), so it lands on the new endpoint | Info, "Child SA cannot be migrated here, so it is rekeyed", with `reason` |
| The migration failed with any error but `ErrTunnelMigrationLost` | The old endpoints stand (the `TunnelMigrator` contract), and the rekey is owed as above | Info, "migrating the Child SA failed and the old endpoints stay in place" |
| The migration lost the tunnel | The IKE SA closes and is set up again, as a MOBIKE SA does: lost keys are never reinstalled | Error, naming `ze doctor` |

The owed rekey clears when a rekeyed Child SA installs, whichever side started the
rekey, and when a pending child is promoted, since that child took its ports from
its own IKE SA. Reaping a pending SA that never authenticated keeps the old pair,
so the owed rekey stays due. A move with MOBIKE negotiated, or while this node is
behind a NAT, adopts nothing and moves nothing. The rule follows strongSwan's
charon: in 5.9.14 `update_hosts` (`src/libcharon/sa/ike_sa.c`) calls
`child_sa->update` for every Child SA and, when that answers `NOT_SUPPORTED`,
`rekey_child_sa`; outside a forced (MOBIKE) update it adopts a new remote only
when the peer is behind a NAT (`COND_NAT_THERE`), the case in which this node is
not (read 2026-10-21).

Adoption decides where Ze's own requests and ESP go. It does not decide where a
response goes. RFC 7296 Section 2.11: an implementation "MUST respond to the address
and port from which the request was received." On an established SA Ze sends every
response to the source of its request, from the address and port the request arrived
on, also when it does not adopt that source. Ze answers two kinds of request without
an adoption:

- a repeated request, such as the one a peer sends from its new port because the
  answer to the first one went to a binding the NAT has lost
- a new request while this node is behind a NAT, or with MOBIKE

A message moves the endpoint when it passed its integrity check and is new. RFC 7296
Section 2.23: "dynamic address update should only be done in response to a new packet;
otherwise, an attacker can revert the addresses with old replayed packets." The Message
ID says which message is new:

| Message that passed its integrity check | Moves the endpoint | Why |
|-----------------------------------------|--------------------|-----|
| A request at the next expected Message ID | Yes | It is new |
| The same, when its payloads do not parse and the SA stays | Yes, once Ze has answered it | The RFC asks for a good checksum, not for payloads Ze understands. A request Ze could not answer stays expected, so a replay of it would pass too |
| The answer to a request of Ze's own that is still outstanding | Yes | The first copy ends the request, so a replay finds none outstanding |
| The same, when the endpoint moved after Ze sent the request | No | The answer can have left before the peer moved, and would turn the SA back (`followPeer`) |
| A repeat, or any other message outside the window | No | It can be a replay |
| An answer to a rekey whose payloads do not parse | No | The rekey stays pending, so a replay of that answer would pass too |

`handleOwnedInbound` records the source, the arrival address and the arrival socket
while it handles the request, and `sendRaw` reads that tuple for a message with the
Response flag. A request of Ze's own, INVALID_MESSAGE_ID included, goes to the stored
endpoint.

A repeat draws the cached response and is not run again, so it moves no endpoint and no
Child SA. A repeat from the stored endpoint is answered without a decrypt. One from
any other source must authenticate first. Without that check, a forger who saw one
header could have the cached response sent to a victim. A repeat that fails the check
draws nothing and counts one unauthenticated drop. `replayCachedResponse` holds the
same check for a held successor, for an SA its owner loop has not adopted yet, and
for a repeat during EAP or between two authentication rounds. Without MOBIKE no
endpoint is stored at that time, so every such repeat must authenticate. With MOBIKE,
Ze has stored the source of the first IKE_AUTH, and it answers a repeat from there
without the check. That is harmless, because that source came from a message that
decrypted. An attacker who replays a whole captured request from a false address still
draws the cached response, and the limit on repeats (`cachedReplayAllowed`) bounds how
often. With MOBIKE, every repeat on an
owned SA authenticates, and one whose payloads do not parse draws nothing, because Ze
cannot check its `NO_NATS_ALLOWED`.

<!-- source: internal/component/ike/engine/inbound.go -- handleOwnedInbound, followPeer -->
<!-- source: internal/component/ike/engine/held_successor.go -- handleHeldSuccessorInbound -->
<!-- source: internal/component/ike/engine/established.go -- sendRaw -->
<!-- source: internal/component/ike/engine/responder.go -- replayCachedResponse -->
<!-- source: internal/component/ike/engine/rebind.go -- rebindChildSAs -->
<!-- source: internal/component/ike/engine/sa.go -- adoptAuthenticatedEndpoint -->
<!-- source: internal/component/ike/engine/established.go -- serviceChildRekeyTrigger -->
<!-- source: internal/component/ike/engine/mobike.go -- childMigrationAvailable, migrateMobikeChild -->

The peer's `nat-traversal` policy separates capability from permission. `allow`
is the existing default. `prohibit` retains NAT detection but rejects translation
before establishment or MOBIKE migration. Its address-updating requests carry
`NO_NATS_ALLOWED`; the receiver checks the complete protected tuple against
packet metadata. Merely opening UDP 4500 or exchanging NAT detection hashes does
not cancel an explicit prohibition.

<!-- source: internal/component/ike/engine/udpencap.go -- UDP encapsulation readiness -->
<!-- source: internal/component/ike/transport/encap_linux.go -- UDP encapsulation of ESP on Linux -->
<!-- source: internal/component/ike/dataplane/dataplane.go -- SAParams UDP encapsulation fields -->

## The two IKE sockets

`UDPTransport` (`internal/component/ike/transport/udp.go`) is one UDP socket
with a read loop. The engine opens two: the plain one on port 500 and the
NAT-T one on port 4500 (`NewUDPTransport`, `NewNATTTransport`). Each socket
knows its own role at construction (`IsNATT`) and stamps it on every inbound
`Packet.NATT`, so no handler infers the role from a port number, which reads
wrong under the `ze.test.ike.port` override. RFC 7296 Section 2.23: "The UDP
payload of all packets containing IKE messages sent on port 4500 MUST begin
with the prefix of four zeros", so a sender holding the NAT-T socket frames
its message with the non-ESP marker of RFC 3948 Section 2.2
(`AddNonESPMarker`) and the read loop strips it. Both sockets are IPv4
(`net.ListenUDP("udp4")`), so the socket options below are the IPv4 ones.

On a migration-capable backend, the NAT-T listener binds the wildcard so it can
receive traffic after an address disappears. `Packet.LocalAddr` is the actual
destination from packet-info ancillary data, not `0.0.0.0`. `SendFrom` and `SendDF`
select the SA's source through the same ancillary data. A supplied local port must
match the socket's bound port; the source address must match a concretely bound
socket. This also keeps non-MOBIKE peers on their configured source when they
share the wildcard listener.

All writes hold the transport's lock across the write, so no two datagrams from
different SAs interleave on the socket. The NAT keepalive uses `SendFrom` with
the SA's local source. `Conn()` exists for the socket option `EnableESPInUDP`
sets; nothing writes through it.

| Write | DF policy | Use |
|-------|-----------|-----|
| `Send` | the kernel default (`IP_PMTUDISC_WANT`: DF set on a datagram that fits the cached path MTU, fragmented otherwise) | callers without an explicit source |
| `SendFrom` | the kernel default | ordinary IKE messages and NAT keepalives, with an explicit local source |
| `SendDF` | one `probe.DFMode` for that datagram: `DFHonorCache` is `IP_PMTUDISC_DO`, `DFBypassCache` is `IP_PMTUDISC_PROBE`, `DFOff` is `IP_PMTUDISC_DONT` | the padded path probe (`docs/architecture/diagnostics/path-mtu.md`): the first copy with DF, the retransmission with DF clear |

`SendDF` sets `IP_MTU_DISCOVER` on the socket through `probe.WithDFMode`
(`docs/architecture/diagnostics/active-probes.md`), writes, and restores the
value the socket held before, on every exit path including a refused write.
The option is socket-wide, which is why `Send` and `SendFrom` take the same lock:
a datagram from another SA that left while the option was toggled
would carry the probe's DF setting. `TestDFSendRestoresSocketMode` reads the
option back after each mode, and `TestPlainSendNeverLeavesUnderTheProbeOption`
(`udp_df_integration_linux_test.go`) builds three network namespaces on the
privileged integration path. Its 8 MiB capture buffer uses `SO_RCVBUFFORCE`,
which needs `CAP_NET_ADMIN` in the initial user namespace; `userns.Enter`
cannot supply it. It races plain sends against DF-off sends and reads every
datagram's DF bit from the router's AF_PACKET capture. The separate oversized
send/error-queue test uses `Enter` without a capture buffer. Off Linux `SendDF` answers
`probe.ErrDFUnsupported` and writes nothing (`udp_other.go`).

Both sockets carry `IP_RECVERR` from creation (`probe.EnableErrorQueue`), so
a router's Fragmentation Needed for a DF datagram, and the kernel's own
`EMSGSIZE` for a send larger than its cached path MTU, are queued on the
socket's error queue rather than dropped. The read loop, on a read error that
is not the close, drains the queue with `probe.DrainErrorQueue` and delivers
each `EMSGSIZE` entry on `Refusals()` as a `SizeRefusal`: the peer the datagram
was sent to (`Peer`, address and port, the entry's own destination), the
reported next-hop MTU under `Outcome`, the router as `Offender`, `Local` for
a cache refusal, and which socket it arrived on (`NATT`). The engine matches
`Peer` against the SA that holds a probe; the socket is shared by every SA,
and the destination is the one thing the kernel records per refused datagram.
Every established SA's owner loop reads the one channel, so an entry reaches
one of them: an entry another SA's loop read is dropped there, and the probe
it was about is repeated with DF clear at the retransmit timer instead
(`handleSizeRefusal`, `engine/probe.go`).
A `Local` entry carries the address and port 0, because the kernel fills it
from the socket's connected port, so the engine learns a local refusal from
`SendDF`'s own `EMSGSIZE` and reads the event as confirmation. An entry that is
not a size refusal (a port unreachable, a host unreachable) is logged at Debug
and dropped. The channel holds `refusalQueueDepth` (16) entries; an entry that
finds it full is dropped with a log line, because the read loop must return to
the socket and the engine's retransmit timer carries the DF-clear copy in any
case. `TestOversizedDFSendQueuesRefusalForThePeer` proves the router's
refusal and the local one against a clamped Linux router.

`IP_RECVERR` has one side effect the transport absorbs. With it set, the
kernel hands an ICMP error about an EARLIER datagram to the next send on the
socket as that send's failure (`net/core/sock.c sock_alloc_send_pskb` returns
the pending `sk_err` before it allocates), and that datagram is never sent.
Without the option an unconnected UDP socket drops the error, which is why
`Send` never failed this way before. So every failed write first drains the
queue: entries found mean the error was a report about earlier traffic, now
delivered on `Refusals`, and the write is made once more; none found means the
error is about this write; a `LOCAL` entry found means this write was refused
by the cache, and a second attempt would draw the same answer.
`TestSendSurvivesAnErrorQueuedForAnEarlierDatagram` drives it on loopback.

<!-- source: internal/component/ike/transport/udp.go -- UDPTransport, Send, SendFrom, SendDF, Run, SizeRefusal, Refusals -->
<!-- source: internal/component/ike/transport/udp_linux.go -- installErrorQueue, writeWithDF, drainErrorQueue -->
<!-- source: internal/component/ike/transport/udp_other.go -- the non-Linux stubs -->
