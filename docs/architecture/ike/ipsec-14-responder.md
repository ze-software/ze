# The IKE responder role

Ze was initiator-only. The responder loop blocked on the stop channel, the
dispatcher dropped any packet with no SA table entry, and `connection-type
respond` was a silent black hole. The root cause was that message DIRECTION was
hardcoded to the initiator seat: the SK encrypt and decrypt keys, the key
derivation nonce order, the AUTH octets, and the ESP key roles.

## Direction is three concerns, not one

Generalizing "the SK crypto is the only hardcoded-direction piece" is not
enough. Three more sites depend on the role:

| Concern | Producer | Role rule |
|---------|----------|-----------|
| SK send and receive keys | `skSendEncKey`, `skRecvEncKey` | the initiator sends under SK_ei |
| Key derivation input order | `initiatorNonce`, `responderNonce` | absolute Ni then Nr, never Local then Remote |
| AUTH signed octets | `computeSignedOctets` | each party signs with its own ID |
| ESP KEYMAT halves | `ChildSA.LocalIsInitiator` | send and receive halves swap by role |

All four reduce to Remote and Local when the SA is the initiator, so an
initiator SA stays byte identical.

MOBIKE has a separate role. RFC 4555 Section 1.3 defines its initiator as the peer
that started the first IKE SA, across subsequent IKE rekeys. `mobike.originalInitiator`
therefore survives a rekey that reverses `SA.IsInitiator`. Only that original peer
selects the MOBIKE address pair. The responder replies at the observed request
tuple, then validates return routability before migrating an explicitly requested
Child SA path.

<!-- source: internal/component/ike/engine/mobike.go -- mobikeState, acceptMobikeUpdate, handleMobikeResponse -->
<!-- source: internal/component/ike/engine/sa.go -- inheritSendPath -->

`installChildSA` marks the dataplane busy for the length of its kernel writes,
so a read that spans an install answers unknown rather than naming a
half-installed pair as drift. It clears the child's removing flag once the pair
is in place.

Both responder paths adopt the initiator's authenticated endpoint before
`buildAuthResponse` runs: `handleAuthRequest` once AUTH verifies, and
`handleResponderEAP` once the final AUTH-from-MSK verifies. The Child SA takes
its UDP encapsulation ports from that endpoint (`childEncapPorts`).

`buildAuthResponse` finishes AUTH, certificate payloads and response encryption
before installing the Child. An encoding failure therefore leaves an existing
Child's states and policy templates unchanged, including a tuple already moved
by MOBIKE. The response's negotiated inbound SPI is reused by the installation.

A Child SA that cannot be built after the initiator's AUTH verified (no
acceptable ESP proposal, TS_UNACCEPTABLE, a missing or zero SAi2 SPI, a refused
install, no authenticated endpoint to take a UDP encapsulation port from) does not end the IKE SA (RFC 7296 Sections 2.21.2 and 1.3.1).
`buildChildlessAuthResponse` answers IDr, CERT when X.509, AUTH and the error
notify, and `finishResponderEstablish` establishes the IKE SA with a nil Child
SA. A parallel re-initiation that ends this way is held in the second slot and
not adopted: `finishResponderEstablish` signals supersede only once the
successor's Child SA is installed, so the old IKE SA and its Child SA keep the
session. While it is held, the dispatch path answers the peer's requests on it
under `childLifecycleMu` (`handleHeldSuccessorInbound`): a CREATE_CHILD_SA for a
new Child SA is installed, staged as `pendingChild`, and signals supersede, as an
IKE_AUTH Child SA would; a liveness probe gets an empty INFORMATIONAL; a Delete
of the successor ends it alone and frees the half-open gate; a Child SA rekey
draws CHILD_SA_NOT_FOUND and an IKE SA rekey TEMPORARY_FAILURE (RFC 7296 Section
2.25). Once its Child SA is staged, its messages wait for the adoption, and the
peer's retransmission reaches the adopted SA's owner loop.
When the old owner loop ends with the successor still childless,
`resolvePendingAfterOwnerLoop` (a `respond` peer) or `adoptPeerStartedSuccessor`
(an `initiate` peer) deletes it (`retireHeldSuccessor`) rather than promote a
session with no tunnel. A successor whose Child SA install fails is answered with
the same refusal before anything is sent, so the peer holds no half of that pair.
The EAP path defers a refusal found on its first IKE_AUTH to the final one.

The peer's reauthentication can cross a replacement Ze started for the same
session: Ze's own IKE SA rekey, or Ze's reconnect after it declared the old SA
dead. RFC 7296 Section 2.8.3 gives reauthentication no special support, so the
winner follows strongSwan, which always keeps the successor it started: the
successor the peer started wins, whatever order the two complete in, and Ze
deletes the replacement it started. `recordCrossing` notes the successor in the
second slot when the owner's SA becomes a Ze-started replacement (an IKE SA rekey
whose new SA Ze initiates, or the reconnect's handshake), and
`relinquishToSuccessor` sends that replacement a Delete when the same successor
supersedes; the IKE SA the peer reauthenticated is the peer's to delete. A
supersede that arrives while Ze's IKE SA rekey is unanswered waits for the answer,
bounded by the rekey's retransmit budget, so a replacement the answer creates is
deleted rather than left to the peer. A half-open successor survives the end of
the owner loop and the reconnect: `adoptPeerStartedSuccessor` keeps it, the
cycle-end removal of the SATable spares it, its IKE_AUTH stages its Child SA and
signals supersede with no owner loop running, the reconnect's owner loop keeps
that signal, and a cycle that starts with a ready successor adopts it without
dialing. The reaper at the top of each `initiate` cycle drops one the peer
abandoned.

<!-- source: internal/component/ike/engine/responder.go -- buildAuthResponse, buildChildlessAuthResponse, finishResponderEstablish -->
<!-- source: internal/component/ike/engine/responder_eap.go -- startResponderEAP -->
<!-- source: internal/component/ike/engine/fsm.go -- resolvePendingAfterOwnerLoop -->
<!-- source: internal/component/ike/engine/reauth_receive.go -- adoptPeerStartedSuccessor, retireHeldSuccessor, recordCrossing, relinquishToSuccessor -->
<!-- source: internal/component/ike/engine/established.go -- maintainSA -->
<!-- source: internal/component/ike/engine/held_successor.go -- handleHeldSuccessorInbound, answerHeldSuccessorCreateChild, answerHeldSuccessorInformational -->

A parallel authenticated handshake installs its Child before publishing
`pendingChild`. Those operations share `childLifecycleMu` with established-owner
dataplane changes, cleanup and promotion. The lifecycle lock is acquired before
the short-lived session data lock. Checking `pendingChild` without that boundary
would miss a handshake still installing its policies.

Publishing the pending Child transfers shared policy templates to it. A late
COOKIE2 answer on the retiring IKE SA cannot migrate those templates away from
the pending Child's states. Cleanup removes the old states while retaining the
pending policies, then promotion adopts the matching pair.
Late Child rekey requests receive a cached `TEMPORARY_FAILURE`, rather than
installing over the pending templates. A response to the retiring SA's own
outstanding Child rekey releases that exchange and sends an IKE Delete; this
also closes any replacement Child the peer has already installed. IKE rekey
responses keep their existing completion path, which installs no Child state.

<!-- source: internal/component/ike/engine/reconcile.go -- PeerSession.childLifecycleMu -->
<!-- source: internal/component/ike/engine/responder.go -- handleResponderInbound, finishResponderEstablish -->
<!-- source: internal/component/ike/engine/established.go -- cleanupChild, cleanupPendingSA -->
<!-- source: internal/component/ike/engine/fsm.go -- resolvePendingAfterOwnerLoop -->
<!-- source: internal/component/ike/engine/inbound.go -- handleCreateChildSAOwned -->

<!-- source: internal/component/ike/engine/auth.go -- computeSignedOctets, skSendEncKey, skRecvEncKey -->
<!-- source: internal/component/ike/engine/sa.go -- initiatorNonce, responderNonce -->
<!-- source: internal/component/ike/engine/child.go -- ChildSA, installChildSA -->

**A partial generalization compiles and passes same-role tests while silently
corrupting the other role.** When a hardcoded direction is generalized, every
role-dependent site has to move at once: send keys, receive keys, the key
derivation input order for both nonces and SPIs, and the downstream key-role
assignment.

## RFC obligations carried by this code

- RFC 7296 Section 2.15 requires the initiator's signed octets to carry Nr and
  the responder's signed octets to carry Ni, each party signing with its own ID.
  The earlier code appended Remote then Local nonces and picked the ID by
  `!isInitiator`. Both invert for a responder SA.
- RFC 7296 Section 2.7 and Section 3.3 require the SA payload of a response to
  carry exactly one proposal. The responder echoed the whole ESP group in SAr2
  and keyed the first child from proposal 0. `selectResponderESP` negotiates one
  proposal and narrows the SA's ESP group.
- Responder ESP matching negotiates Transform Type 5 (ESN) per proposal through
  `matchOfferedESPWithESN`, `espProposalMatchESN`, and `esnNegotiate`. When both
  peers permit `[0, 1]`, `esnNegotiate` prefers ESN (`1`). `selectResponderESP`
  stores the agreed value in `SA.ChildESN`, which survives EAP rounds through
  `startResponderEAP`, and `espAnswerWire` echoes that single ESN transform in
  SAr2.

<!-- source: internal/component/ike/engine/responder.go -- selectResponderESP, matchOfferedESP, matchOfferedESPWithESN, espProposalMatchESN, esnNegotiate, buildAuthResponse -->
<!-- source: internal/component/ike/engine/esp_answer.go -- espAnswerWire -->
<!-- source: internal/component/ike/engine/sa.go -- SA.ChildESN -->

- RFC 7296 Section 2.7 also requires the accepted suite to contain "exactly one
  transform of each type included in the proposal". A peer may offer an AEAD
  cipher with INTEG NONE, or name the Diffie-Hellman group NONE, and Ze's own
  encoding leaves both types out. `noneOffered` records which types the accepted
  ESP proposal offered as NONE, and `espAnswerWire` puts one NONE transform in the
  answer for each, on IKE_AUTH, on a new Child SA and on a Child SA rekey. The
  IKE_AUTH record is on the SA (`childNoneOffered`), because the final EAP
  IKE_AUTH carries no offer. A type the peer left out stays out, and an exchange
  that runs a group answers the group alone. Ze's own offers never send NONE: an
  offer leaves out INTEG for an AEAD cipher and leaves out Diffie-Hellman for an
  exchange that runs no group (RFC 7296 Sections 1.2 and 3.3).
- The same rule governs the IKE SA. `chosenIKEProposalToWire` answers an AEAD
  proposal with no INTEG transform when the peer sent none, and with one INTEG
  NONE when the peer named it, in the IKE_SA_INIT response and in the response to
  an IKE SA rekey. Both offers negotiate the same suite, so
  `IKEProposal.IntegrityOffered` carries the difference from the wire proposal to
  the answer.
- RFC 7296 Section 1.2 says the SA payloads of IKE_AUTH "cannot contain Transform
  Type 4 (Diffie-Hellman group) with any value other than NONE."
  `selectResponderESP` passes over an SAi2 proposal that names only real groups
  and tries the next one. With none left the peer gets NO_PROPOSAL_CHOSEN and the
  IKE SA stays. A proposal that omits the type, offers NONE, or offers NONE beside
  a group is still selected.
- Each proposal carries its own SPI (RFC 7296 Section 3.3.1). When Ze answers
  IKE_AUTH, EAP included, a new Child SA or a Child SA rekey, it sends ESP on the
  SPI of the proposal it accepted (`espProposalSPI`), whatever position that
  proposal has. An IKE SA rekey follows the same rule: the new IKE SA takes the
  peer SPI of the accepted proposal (`acceptIKERekeyOffer`).
- A proposal without a usable SPI (none, the wrong size, or 0) is unacceptable, and
  Ze goes on to the next one, in every exchange (`withUsableESPSPI`,
  `acceptIKERekeyOffer`). With none left the peer gets NO_PROPOSAL_CHOSEN and the
  IKE SA stays. An offer in which no proposal has a usable SPI is malformed:
  CREATE_CHILD_SA answers INVALID_SYNTAX, which ends the IKE SA, and IKE_AUTH
  answers NO_PROPOSAL_CHOSEN, which keeps it.
- An IKE SA is built only from a proposal for protocol IKE, in IKE_SA_INIT and in
  a rekey. A proposal for another protocol is passed over (`wireProposalsToIKE`).
- An IKE SA proposal carrying a Transform Type outside `{ENCR, PRF, INTEG*, D-H}` —
  including Transform Type 5 (`ESN`), which RFC 7296 Section 3.3.2 assigns to AH and
  ESP only — is refused as unacceptable (`TransformTypeUnderstoodIKE`,
  `ikeProposalComplete` returning `ErrTransformTypeNotUnderstood` wrapping
  `ErrNoProposalChosen`), while subsequent clean proposals in the same SA payload are
  still evaluated (RFC 7296 Sections 3.3.3 and 3.3.6). When every offered IKE proposal
  is refused, `handleSAInitRequest` logs the refusal error and answers
  `NO_PROPOSAL_CHOSEN`.
- An offer that holds a proposal numbered 0 is refused whole, in every exchange,
  although another of its proposals is good. RFC 7296 Section 3.3.1 numbers the first
  proposal 1 and each later one a step higher, so no valid offer has a 0. IKE_AUTH and
  CREATE_CHILD_SA answer NO_PROPOSAL_CHOSEN and the IKE SA stays
  (`offerHoldsNumberZero`). IKE_SA_INIT checks the whole sequence and ends the
  handshake with no answer (`ValidateOfferNumbering`).
- A peer that offers a real integrity algorithm beside INTEG NONE for an AEAD
  cipher breaks RFC 7296 Section 3.3, RFC 7634 Section 4 and RFC 5282 Section 8.
  Those rules bind the sender and none asks the receiver to refuse, so Ze selects
  NONE and answers it. An AEAD offer whose only integrity algorithm is a real one
  is refused.

<!-- source: internal/component/ike/engine/esp_answer.go -- noneOffered, espAnswerWire, espProposalSPI, offersESPSPI, offerHoldsNumberZero, withUsableESPSPI -->
<!-- source: internal/component/ike/engine/initiator.go -- wireProposalsToIKE -->
<!-- source: internal/component/ike/engine/responder.go -- chosenIKEProposalToWire, selectResponderESP, selectAuthChildSA -->
<!-- source: internal/component/ike/engine/create_child.go -- selectNewChildESP -->
<!-- source: internal/component/ike/engine/rekey.go -- respondChildRekey, acceptIKERekeyOffer, ikeSPIFromSA -->
<!-- test: internal/component/ike/engine/accepted_proposal_refusal_test.go -- TestResponderPassesOverAProposalWithoutAUsableSPI, TestIKERekeyPassesOverAProposalWithSPIZero, TestIKEOfferPassesOverAnotherProtocol -->
<!-- test: internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go -- TestResponderRefusesIKESAProposalWithESN, TestResponderIKERekeyRefusesProposalWithESN -->
<!-- source: internal/component/ike/crypto/proposal.go -- IKEProposal.IntegrityOffered -->
<!-- test: internal/component/ike/engine/accepted_proposal_test.go -- TestIKEAnswerNamesIntegrityOnlyWhenOffered, TestIKEAuthPassesOverAProposalWithOnlyARealGroup, TestResponderSendsOnTheAcceptedProposalSPI, TestIKERekeyUsesTheAcceptedProposalSPI, TestIKERekeyRefusesAnOfferWithNoUsableProposal -->
<!-- test: internal/component/ike/engine/rfc7296_none_answer_test.go -- TestRFC7296AnswerCarriesEachTypeOfferedAsNone, TestAEADOfferWithIntegrityBesideNoneSelectsNone -->

- RFC 9190 Section 2.1.2 requires the EAP-TLS server to send one or more
  post-handshake NewSessionTicket messages in the initial authentication. The
  purpose clause ("To enable resumption") is not an antecedent a server escapes
  by declining resumption (owner ruling, 2026-09-05), so ze issues a ticket
  whatever the `session-resumption` leaf says.
- RFC 9190 Section 2.1.3 permits the server to require a full handshake instead.
  That is what `session-resumption false` does, and it refuses by answering no
  session from `tls.Config.UnwrapSession`, which crypto/tls turns into a full
  handshake. Refusing from `VerifyConnection` would send a fatal alert where
  Section 5.7 asks for the full handshake.
- RFC 5216 Section 2.1.2 allows only change_cipher_spec and finished after a
  resuming TLS 1.2 server_hello, and crypto/tls always sends a NewSessionTicket
  there. So with `session-resumption true` the authenticator still answers no
  session for a TLS 1.2 ticket, and only a TLS 1.3 ticket resumes (owner
  ruling, 2026-09-29).

<!-- source: internal/core/eap/resumption.go -- authenticatorTickets.redeemTLS13Only -->

## Decisions

**The responder holds the Child SA offer across RFC 4739 rounds.** When the
first IKE_AUTH request verifies and a second exchange follows,
`answerFirstAuthExchange` sends IDr, CERT and AUTH of round 1 (plus
ANOTHER_AUTH_FOLLOWS when Ze has a round of its own), keeps SAi2, TSi and TSr
on the SA and moves it to `StateAuthReceived`. `handleResponderInbound` replays
the cached response for a retransmitted first request and hands the next one to
`handleResponderAuthRound`, which verifies the initiator's round, adopts the
endpoint, and answers through `buildFinalAuthResponse` with Ze's round 2 and the
Child SA half. The half-open reaper covers the new state as it covers the EAP
one. MULTIPLE_AUTH_SUPPORTED goes in the IKE_SA_INIT response only for a peer
that configures a second round.

<!-- source: internal/component/ike/engine/multiple_auth.go -- answerFirstAuthExchange, handleResponderAuthRound -->
<!-- source: internal/component/ike/engine/responder.go -- handleResponderInbound, handleAuthRequest, buildFinalAuthResponse -->

**The session-ticket key belongs to the PEERING, not to the EAP exchange.**
`newTLSMethod` builds a fresh `tls.Config` per EAP session and Go keys ticket
encryption on the Config instance, so a per-session key issues tickets nothing
can ever redeem. The engine holds one `eap.Resumption` per configured peer,
keyed by peer name, and `eapTLSServerConfig` REFUSES an SA that reached it
without one rather than falling back to that dead key.

The store outlives the peer session on purpose. `clear vpn ipsec sa all` destroys
every session and rebuilds it, so a store held on the session alone would be
discarded by the operator command most likely to be followed by a second
authentication. It is discarded when the peer leaves the config, and rebuilt
whenever the peer's authentication config changes: a resumed handshake presents
no certificate, so an operator who replaces the certificate, the CA, the
revocation lists, `allowed-identities`, or `server-identity` must not have the
old decision carried past the edit (RFC 9190 Section 5.7).

The key ROTATES. `Config.SetSessionTicketKeys` turns Go's own rotation off, so
`Resumption.TicketKeys` reproduces its schedule, minting a new encryption key
every 24 hours and keeping a retired one for 7 days. No key outlives the tickets
it protects, because crypto/tls refuses a ticket older than the same 7 days.

**The authenticator forwards `allowed-identities` and fails closed when unset.**
`eapTLSServerConfig` copies `sa.PeerCfg.Auth.AllowedIdentities()` into
`eap.MethodConfig.AllowedIdentities` and refuses the handshake with an
`opererr.Error` if the list is empty (a runtime fail-closed backstop for daemons
started from an unvalidated config file, mirrored by `checkIPsecEAPTLSIdentity`
under `doctor-ipsec-eap-tls-identity`). On EAP-TLS completion, `handleResponderEAP`
passes `sess.PeerID()` (RFC 5216 Section 5.2 SAN-first identity) to
`recordEAPTLSAuthentication`, which logs `peer-id` on responder SAs and
`server-id` on initiator SAs beside `peer` and `resumed`.

<!-- source: internal/core/eap/resumption.go -- Resumption.TicketKeys, resumptionKeyRotation -->
<!-- source: internal/component/ike/engine/resumption.go -- resumptionFor, resumptionStates, recordEAPTLSAuthentication -->
<!-- source: internal/component/ike/engine/responder_eap.go -- eapTLSServerConfig, handleResponderEAP -->
<!-- source: internal/component/ike/engine/doctor_eap_tls_identity.go -- checkIPsecEAPTLSIdentity -->

**The authenticator answers a Certificate Status Request with what the operator
configured, and with nothing else.** RFC 9190 Section 5.4 requires an EAP-TLS
server on TLS 1.3 to implement Certificate Status Requests, and crypto/tls owns
the extension mechanics: it sends the response in the leaf CertificateEntry when
the client asked for one. What `eapTLSServerConfig` supplies is that response,
read from the `ocsp-response` leaf of the pki certificate this peer presents,
because the response is about that CERTIFICATE rather than about this peering.
An entry holding none answers with no status, which RFC 6066 Section 8 permits,
and the peer then checks the chain against the CA's `crl`. Nothing here judges
the response: RFC 6960 Section 3.2 makes that the relying party's job, and ze
does it as a peer (`eap.CheckCertificateStatus`).

**Resumption is one operator setting for both roles.** The `session-resumption`
leaf sits in the peer's `authentication` container, defaults to true, and gates
accepting a resumed TLS 1.3 session as the authenticator (a TLS 1.2 session is
never accepted) and offering a ticket as the peer. It never gates issuing one. `parseSessionResumption` writes the default
rather than leaving it to the Go zero value, because `config.Tree.Get` answers
"absent" for a leaf the operator never set.

Whether an authentication resumed is reported in one log line per exchange and
in `ze_ipsec_eap_tls_resumption_hits_total` and
`ze_ipsec_eap_tls_resumption_misses_total`, both labelled by peer. Nothing else
reports it: no CLI command prints `DidResume`, and `show vpn ipsec` carries no
EAP field.

<!-- source: internal/component/ike/ipsec/config_auth_policy.go -- parseSessionResumption -->
<!-- source: internal/component/ike/engine/resumption.go -- recordEAPTLSAuthentication -->
<!-- source: internal/component/ike/engine/metrics.go -- countEAPTLSAuthentication -->

**Mirror the initiator FSM.** The responder SA is created by the dispatch
goroutine on an unsolicited IKE_SA_INIT request from a peer configured to
respond, advanced inline on that goroutine, and adopted into the owner loop by a
polling `runResponder` at establishment. The rejected alternative was to run the
handshake in the owner loop. Mirroring keeps one concurrency model. The SA
handoff is guarded by `setSA` and `getSA`, and one handshake per peer is
enforced by a busy flag.

<!-- source: internal/component/ike/engine/register.go -- tryResponderSAInit, matchResponderPeer -->
<!-- source: internal/component/ike/engine/responder.go -- handleResponderInbound, handleSAInitRequest, handleAuthRequest -->
<!-- source: internal/component/ike/engine/reconcile.go -- setSA, getSA -->

**Reuse the EAP server.** `eap.Session` was implemented and unit tested with no
callers. The responder wires it through `newEAPSession`. The responder
authenticates itself with its long-term credential in the first IKE_AUTH, runs
EAP, then exchanges an MSK-derived AUTH.

<!-- source: internal/component/ike/engine/eap_auth.go -- newEAPSession, eapAuthSecret, computeEAPAuth -->
<!-- source: internal/component/ike/engine/responder_eap.go -- computeServerAuth, startResponderEAP, handleResponderEAP -->

**Responder child install is asymmetric.** The responder installs the first
Child SA inside `handleAuthRequest`, because it must reply with SAr2 and TSr.
`runEstablished` therefore adopts the existing child for a responder SA instead
of calling `createFirstChildSA`.

**The responder substitutes transport-mode selector addresses before its policy
lookup.** RFC 7296 Section 2.23.1: "the server should first check that the
initiator requested transport mode, and then do address substitution on the
Traffic Selectors", after which "the server does SPD lookup based on those new
Traffic Selectors". In Ze the policy match inside `narrowChildSelectorsIn` IS that
SPD lookup, so `substituteResponderSelectors` runs immediately above it. Ze decides
from its configuration whether it accepts the request before that lookup
(`decideResponderTransportMode`), so the substitution runs only when the decided
mode is transport; a declined request narrows the real selectors, the tunnel-mode
outcome the section gives for an SPD entry that "does not allow transport mode".

The verdict it reads is on the SA before any selector arrives: `detectResponderNAT`
runs during IKE_SA_INIT and writes `PeerBehindNAT` on a NAT_DETECTION_SOURCE_IP
mismatch and `BehindNAT` on a NAT_DETECTION_DESTINATION_IP mismatch. The observed
remote address it substitutes into TSi is `sa.peerEndpoint`, and on the EAP path
that is still nil when the first IKE_AUTH narrows, so it falls back to the
configured remote address. The two are the same address on this role:
`matchResponderPeer` accepts an unsolicited IKE_SA_INIT only from a source equal
to `remote-address`, so a peer behind a NAT is configured with its post-NAT
address.

Without this a conforming client behind a NAT proposes its pre-NAT address, the
policy naming the observed address intersects it nowhere, and the responder answers
TS_UNACCEPTABLE to every such client. `real-nat-transport-ze-responder` is the
scenario that measures it.

<!-- source: internal/component/ike/engine/ts_nat_substitute.go -- substituteResponderSelectors, observedRemoteAddress -->
<!-- source: internal/component/ike/engine/responder.go -- detectResponderNAT -->

**IKE rekey responder makes before breaking.** `respondIKERekey` derives the new
IKE SA with the peer as the rekey initiator, replies under the OLD keys, holds
the new SA pending, and swaps when the peer's INFORMATIONAL Delete of the old SA
arrives.

The pending slot MUST be empty once the owner loop that filled it has returned.
`runEstablished` releases it in the same deferred call that releases
`ps.pendingRekey`. The session outlives the SA -- `ps.run` loops `runOnce` on one
`PeerSession` per peer -- so a swap the peer never confirmed would otherwise keep
its `SK_*` material past the close of its connection, which RFC 7296 Section 2.12
forbids, and the next reconnect cycle would promote it: the swap branch keys on
the slot being occupied, never on which cycle filled it.

<!-- source: internal/component/ike/engine/rekey.go -- respondIKERekey, applyIKERekeyResponse -->
<!-- source: internal/component/ike/engine/reconcile.go -- setPendingIKESwap -->
<!-- source: internal/component/ike/engine/established.go -- runEstablished teardown defer -->

**A pool-bound peer's inner address is granted after authentication, and every
Child SA of that IKE SA names it.** A `respond` peer whose `virtual-ip-pool` leaf
names a pool must send a CFG_REQUEST in IKE_AUTH (RFC 7296 Section 2.19).
`decideCPRequest` reads the one CP payload of type Request through a handler
table, so an unknown attribute type is ignored and SUPPORTED_ATTRIBUTES lists
exactly the table's types. `assignVirtualIP` leases from the engine-wide registry
after AUTH verifies: a request with no address attribute refuses the Child half
with FAILED_CP_REQUIRED, and a pool that cannot serve the family with
INTERNAL_ADDRESS_FAILURE (Section 3.15.4). Both keep the IKE SA. The CFG_REPLY
carries the address, the netmask only beside an IPv4 address, the pool's DNS
servers of each leased family, and an empty APPLICATION_VERSION when asked. It
goes before SAr2 (Section 2.19), in the final IKE_AUTH of an EAP exchange and in
the childless response too.

A Child SA request Ze itself sends on that IKE SA, a rekey or a new Child SA,
proposes the peer's side as its lease host inside each configured remote prefix
that contains it, or against Ze's wildcard when no selector is configured
(`proposeLeasedChildTSPayloadsChecked`, called from `proposeChildTSPayloads`), and
records that as the ceiling. `recordInitiatorSelectorsIn`, which reads the
answer to every rekey and new Child SA request, then calls
`answerNamesOnlyLeases`, which refuses an answer whose peer side is the pool
prefix, the wildcard or anything else but a lease host, before the ceiling
check, so the configured-policy fallback ceiling cannot admit it either. A
pool-bound peer that asks for transport mode is declined
(`decideResponderTransportMode`) and answered in tunnel mode: the decision returns
tunnel, and that returned mode is the gate of the narrowing, so no transport-mode
substitution or single-address filter runs for the declined request.

<!-- source: internal/component/ike/engine/cp.go -- proposeLeasedChildTSPayloadsChecked, answerNamesOnlyLeases -->
<!-- source: internal/component/ike/engine/transport_mode.go -- decideResponderTransportMode -->

`substituteVirtualIP` narrows the peer's proposed inner selector to the lease
in `narrowChildSelectorsIn`, before the policy match, so the SPD lookup judges the
leased address and two peers proposing the same address get two distinct
selectors (RFC 3948 Section 5.1). It keeps the lease only for a proposed TSi
that contains it, of the same family read from the mask length, and drops the
others: RFC 7296 Section 2.9 lets the answer be only "some subset of the
initiator's proposal". A proposal with no selector containing the lease draws
TS_UNACCEPTABLE, as strongSwan answers it. A strongSwan client proposes
0.0.0.0/0 before it knows its address, which contains any lease. A
CREATE_CHILD_SA or a rekey of the same IKE SA narrows the same way, so the rekey
floor check judges a proposal that covers the floor. A bound peer declines
transport mode.

After the policy match and the transport single-address filter, and before
`closedSubset` cuts the answer, a tunnel-mode exchange passes the cross-peer
inner-selector guard (`dropForeignInnerOverlaps`, RFC 3948 Section 5.1). Each
narrowed pair is built as the outbound policy it would install and compared
with every live Child SA pair of another peer; a pair one packet could match
together with one of them is dropped, unless the operator configured the remote
half of both and gave the two peers different `policy-priority` values
(`operatorOrdered`). The remaining pairs keep their order, so the initiator's first
choice leads when it is free (RFC 7296 Section 2.9), and an answer with nothing
left is TS_UNACCEPTABLE, whose error names both peers, both pairs and the fix.
Because two sessions can both pass this read-only filter, `installChildSA`
repeats the check and records atomically before any dataplane call; every
responder installs before it answers, so a lost race still reaches the peer as
TS_UNACCEPTABLE, and the IKE SA is kept. A pool-bound peer's lease is recorded
like any other pair, so a lease and an unbound peer's live address cannot
coexist, whichever came second is refused.

The lease lives as long as the IKE SA or its rekeyed successors (Section
3.15.1). `forgetKeys` releases it, and `adoptRekeyedIKESA`, the one swap site
of both rekey directions, moves it to the successor before the retired SA
forgets its keys, so a rekey neither releases nor re-acquires. A peer that does
not reach this code, an unbound one, gets no CP in its response, as before. An
INFORMATIONAL CFG_REQUEST also gets no CP: Section 2.20 allows "no CP payload"
as the decline of a version request.

<!-- source: internal/component/ike/engine/cp.go -- decideCPRequest, cpHandlers, assignVirtualIP, buildCFGReply, substituteVirtualIP, moveVirtualIP -->
<!-- source: internal/component/ike/engine/ts_narrow.go -- narrowChildSelectors, narrowChildSelectorsIn -->
<!-- source: internal/component/ike/engine/established.go -- adoptRekeyedIKESA -->
<!-- source: internal/component/ike/engine/transport_mode.go -- decideResponderTransportMode -->

## Traps this code exists to avoid

**A new responder role needs a half-open timeout.** A peer that sends
IKE_SA_INIT, receives the response, then abandons before IKE_AUTH left the SA
stuck: the busy flag pinned true and every later IKE_SA_INIT from that peer was
dropped, including its restarted reconnect. That is a permanent per-peer wedge
and a one-packet denial of service. The initiator self-heals through its
retransmission budget; the responder had no equivalent. `reapStaleHandshake`
tears the SA down after 30 seconds. It must re-check the established state
first, because the dispatch goroutine can complete the handshake between the
state switch and the reap, which would orphan a just-established tunnel and leak
its Child SA.

<!-- source: internal/component/ike/engine/fsm.go -- runResponder, reapStaleHandshake -->

**An IKE_AUTH that does not decrypt must not end the handshake.** Before the
handshake authenticates, `handleAuthRequest` (the first IKE_AUTH) and
`handleResponderEAP` (each EAP round) set `StateDead` on any error from
`decryptAndParse`, and `handleResponderAuthRound` (the RFC 4739 second exchange)
kept the SA but wrote a WARN line for each one and counted nothing. Both SPIs and
the Message ID travel in the clear, so one datagram built from an observed header
ended the handshake of a peer that had done nothing wrong, or wrote one line to the
operator's log, against RFC 7296 Section 2.4: "Since IKE is designed to operate in
spite of DoS attacks from the network, an endpoint MUST NOT conclude that the other
endpoint has failed based on any routing information (e.g., ICMP messages) or IKE
messages that arrive without cryptographic protection (e.g., Notify messages
complaining about unknown SPIs)." The initiator had the same defect:
`handleAuthResponse` (the first IKE_AUTH response and each response of the RFC
4739 second exchange) and `handleEAPResponse` (each EAP round) ended the handshake
on a response that did not decrypt, so `runInitiator` returned `errSADead` into a
reconnect backoff. All five handlers now open the message through `openProtected`
(`protected_input.go`). It takes the first Encrypted payload, and refuses a message
in which any outer payload follows it: RFC 7296 Section 3.14 makes it the last
payload, `wire.Message.ReadFrom` walks on past it, and a payload after it lies outside
the associated data RFC 5282 Section 5.1 authenticates. A message that has no
Encrypted payload, has one that is not last, or fails its integrity check or AEAD tag,
is dropped there: counted under
`ze_ipsec_error_notify_suppressed_total{reason="handshake-unauthenticated"}` in
either role, logged at debug as `ike: unauthenticated message dropped, SA kept`,
nothing sent, and the SA untouched, so the peer's next genuine message finds the
exchange where it was. On the initiator that includes the retransmit schedule:
`runInitiator` resends the same request at the time it already had, and gives up
with `errTimeout` after the usual count when only forgeries arrive.

A failure after the integrity check passed is the peer's own message and keeps the
reaction each handler had: an inner payload chain that does not parse, including one
that holds an Encrypted payload (RFC 7296 Section 3.1: "an Encrypted payload MUST NOT
contain another Encrypted payload"), and, for a
CBC cipher, a Padding, Pad Length or block alignment that is wrong, since the
checksum covers them (RFC 7296 Section 3.14). `decryptSKPayload` marks the second
kind with `errInnerParse`, and `openProtected` marks the first with `errInnerChain`,
which wraps `errInnerParse`: the one decrypt failure that is evidence about the
peer. The responder's three handlers, the first IKE_AUTH response and each EAP
round end the handshake on either. The RFC 4739 second exchange on the initiator
keeps the SA on a padding failure and ends it on a chain that does not parse, as it
did before the opener moved. The established-SA sites (`handleOwnedInbound` in
`inbound.go`, `handleHeldSuccessorInbound` in `held_successor.go`) open through the
same `openProtected`, so `decryptSKPayload` has that one caller. Their drops count
under `established-unauthenticated`, or under the two reasons they kept,
`invalid-msgid-unauthenticated` for an out-of-window request and
`held-successor-decrypt-failed` on the held successor.
On an established SA the same mark is what lets `respondInnerParseError` answer
with INVALID_SYNTAX. During IKE_AUTH the handshake ends with no answer, an open
gap against RFC 7296 Section 2.21.2
(`plan/journal/silent-fall-through.md`, 2026-11-10).

Nothing the drop does refreshes `CreatedAt`, so the half-open reaper above still
ends a handshake that only forgeries keep busy, and the inbound token bucket in
`dispatchInbound` bounds how often the drop runs (RFC 7296 Section 2.4:
"Implementations MUST limit the rate at which they take actions based on
unprotected messages.").

<!-- source: internal/component/ike/engine/protected_input.go -- openProtected, protectedPayload, dropUnauthenticated -->
<!-- source: internal/component/ike/engine/fsm.go -- handleAuthResponse, handleEAPResponse -->
<!-- source: internal/component/ike/engine/multiple_auth.go -- handleResponderAuthRound -->
<!-- source: internal/component/ike/engine/auth.go -- decryptSKPayload -->
<!-- source: internal/component/ike/engine/responder_eap.go -- handleResponderEAP -->

**An IP literal identity must be ID_IPV4_ADDR, not ID_FQDN.** `buildIDPayload`
always emitted ID_FQDN. Initiator scenarios masked it because the peer had no
identity constraint. A constrained peer rejects the responder IDr.
`encodeIKEID` picks the address type. Only an interop run found this: the
in-process tests use a non-IP peer name and passed either way.

<!-- source: internal/component/ike/engine/auth.go -- buildIDPayload, encodeIKEID -->

**An unlocked read of a mutable SA.** Making the peer session's SA mutable from
the dispatch goroutine left `TerminateAllSAs`, `TerminatePeerSA` and the
reconcile stop path reading it unlocked. `Stop()` joins the session goroutine,
not dispatch. Every reader goes through `getSA`. Both terminate functions
advance the dataplane generation while they hold `peersMu`, so a kernel read
that spans a teardown answers unknown rather than drift.

<!-- source: internal/component/ike/engine/register.go -- TerminateAllSAs, TerminatePeerSA -->

**A superseded pending swap leaks keys.** A peer that re-initiates an IKE rekey
before deleting the old SA orphans the first new SA's keys. `setPendingIKESwap`
clears the superseded keys.

## Proof

`test/interop-ipsec/scenarios` carries `responder-psk` and
`responder-ike-rekey` against strongSwan 5.9.14. The deterministic,
host-independent proof is the in-process end-to-end handshake: both peers' last
sent message is driven into the other through `handleInbound`, for a full PSK
handshake, a full EAP-MSCHAPv2 handshake and an IKE rekey. Interop against a
real peer catches what a self-consistent implementation cannot, which here was
the identity type constraint.

`responder-eap-survives-unprotected-auth` proves the unauthenticated-input drop
against strongSwan as the EAP-MSCHAPv2 client. After a control exchange, it holds
Ze's answers back so Ze waits mid-EAP, injects forged IKE_AUTH requests under the
live SPIs, checks that
`ze_ipsec_error_notify_suppressed_total{reason="handshake-unauthenticated"}`
rose once per forgery, then releases the hold and requires charon's
retransmission to complete the exchange and pass traffic.

`ike-proposal-esn-refused` (plus `test/ipsec/ike-proposal-esn-refused.ci` using the
`ipsec/ike-esn-offer` relay) proves literal RFC 7296 Sections 3.3.2, 3.3.3, and 3.3.6
Transform Type 5 (`ESN`) refusal on IKE SA proposals: strongSwan `6.1.0` (`ze-esn-only`,
with `EXTENDED_SEQUENCE_NUMBERS` encoded on `PROTO_IKE`) is refused with
`NO_PROPOSAL_CHOSEN` and Ze logs `ErrTransformTypeNotUnderstood`, while
`ze-esn-fallback` (Proposal 1 ESN followed by clean Proposal 2) establishes on Proposal 2
and passes bidirectional ESP traffic.

<!-- source: internal/le/interoplab/ipsec/unprotected_eap.go -- checkResponderEAPSurvivesUnprotectedAuth -->
<!-- source: internal/le/interoplab/ipsec/ike_esn_refused.go -- checkIKEProposalESNRefused -->
