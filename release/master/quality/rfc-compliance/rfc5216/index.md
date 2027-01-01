# RFC 5216 - The EAP-TLS Authentication Protocol

EAP-TLS (EAP inside IKEv2). Every requirement listed for RFC 5216, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 35 | of 47 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 4 | of 47 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 47 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 47 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 98 | 98 of 116 tests linked to requirements, 18 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 5 | of 47 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 43 | of 47 mandatory requirements reviewed | 2 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 47 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 47 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 3 | of 47 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 47 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 47 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 47 | of 54 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 47 mandatory requirements: they add up to 47. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

A color names what the measure MEANS, not how well Ze scores on it. Green is a good outcome at any value, red is a bad one, and neither a population nor a scope count is an outcome, so both take no color. The number under the label is what says how far Ze has got. An outlined card with no colored edge, under Totals, is a total the other cards are counted against, not a measure.

| Card | Tone here | Why that color |
|---|---|---|
| Out of scope | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Tested both ways | ok | green at every value: a test pair is the outcome this gate exists to produce, and the count under the label is what says how far Ze has got |
| One polarity plus reason | ok | green at every value: where no counter-case exists, one polarity IS the complete answer, and a recorded reason is what the gate demands beside it |
| One polarity, unexcused | ok | green at zero, RED above it: one test direction is missing without a recorded reason |
| Partial test coverage | ok | green at zero, RED above it: testing one clause does not verify the whole requirement |
| Declared gap or no test | bad | green at zero, RED above it: a binding obligation that nothing shows Ze meets is owed, whether or not a reason is stated |
| Not applicable | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Met below Ze | neutral | no color: an obligation met below Ze is neither a test Ze wrote nor work Ze owes, and the two green counts above are what says how much Ze's own tests verify |
| Optional feature declined | neutral | no color: an obligation whose condition Ze never meets is neither an achievement nor a failure. The absent FEATURE is disclosed on the RFC's own status row, as an implementation gap a later scope decision can revisit |
| Linux cannot do this | neutral | neutral at every value: an evidenced platform limit is neither test verification nor a scope exemption |
| Tests shown to detect a fault | ok | green at every value: these tests have been shown to detect a deliberate fault. This card counts individual tests separately, so its total cannot be added to the requirement counts above |
| Audit verdicts | bad | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | EAP-TLS (EAP inside IKEv2) |
| Automatic checks | Included |
| Requirements | 54 |
| Mandatory requirements (MUST level) | 47 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 6 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 116 |
| Tests linked to requirements | 116 |
| Recorded audit verdicts | 43 |
| Fault test records | 98 |
| Summary | `standards/rfc/short/rfc5216.md` |
| Requirement table | `standards/rfc/requirements/rfc5216.md` |
| RFC text | `standards/rfc/full/rfc5216.txt` |

## Automatic checks

Included in automatic checks: EAP-TLS (RFC 5216, EAP inside IKEv2): 52 rows, 47 of them MUST-level. 11 are MET in both polarities (fragmentation, L-bit, mutual-auth handshake, and all seven Section 2.1.3 termination MUSTs: EAP-Failure answers a peer TLS alert, the authenticator waits for the peer reply after its own alert, that reply is answered with EAP-Failure, the authenticator sends its change_cipher_spec and Finished closing flight before it concludes, the peer replies to the authenticator before it terminates, the peer answers the closing flight with a no-data EAP-Response, and the authenticator answers that with EAP-Success), and 5 carry a single-polarity positive proof (reserved flags, TLS>=1.0 both sides, no cipher-leak, MSK label); no compression (RFC5216-2.4-3) is met by Go's crypto/tls and not by Ze, and tests read it in both polarities; and SAN-first Peer-Id/Server-Id extraction plus mutual certificate identity authorization under RFC 2818 Section 3.1 (RFC5216-5.2-1, RFC5216-5.3-2, RFC5216-5.3-3) are proven in both polarities in `internal/core/eap/rfc5216_identity_test.go` since 2026-11-27. RFC5216-2.4-5, the mandatory TLS_RSA_WITH_3DES_EDE_CBC_SHA ciphersuite, is a gap. The 2026-09-21 extraction walk added 27 MUST-level rows (Sections 2.1.1, 2.1.2, 2.1.5, 2.4-7, 3, 5.2, and 5.3); the remaining Section 5.2 certificate-profile rows (5.2-2..4) and TLS 1.0 (2.4-7) remain open gaps tracked in their own specs. The same walk corrected RFC5216-5.3-1 from MUST to SHOULD, which is the level Section 5.3 states for RFC 3280 path validation, and moved the section reference of RFC5216-2.4-1 and RFC5216-2.4-2 to Section 2.1.1, where the two TLS version sentences are written. Handshake harness enabled by the eap deadlock+cert-validation fix (commit 0816c2b74)

## Published support status

**Area:** EAP-TLS (EAP inside IKEv2)

**Test verification:** 42 of 47 MUST proven

**Evidence:** unit 39, os 3

**Unmet:** RFC5216-2.4-5, RFC5216-2.4-7, RFC5216-5.2-2, RFC5216-5.2-3, RFC5216-5.2-4, RFC5216-5.3-5


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 35 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 12 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **47** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (35):** [`RFC5216-3-1`](#rfc5216-3-1), [`RFC5216-2.4-4`](#rfc5216-2.4-4), [`RFC5216-2.1.1-1`](#rfc5216-2.1.1-1), [`RFC5216-2.1.1-2`](#rfc5216-2.1.1-2), [`RFC5216-2.1.5-1`](#rfc5216-2.1.5-1), [`RFC5216-5.4-1`](#rfc5216-5.4-1), [`RFC5216-5.4-2`](#rfc5216-5.4-2), [`RFC5216-2.1.3-1`](#rfc5216-2.1.3-1), [`RFC5216-2.1.3-3`](#rfc5216-2.1.3-3), [`RFC5216-2.1.3-4`](#rfc5216-2.1.3-4), [`RFC5216-2.1.3-5`](#rfc5216-2.1.3-5), [`RFC5216-2.1.3-6`](#rfc5216-2.1.3-6), [`RFC5216-2.1.3-7`](#rfc5216-2.1.3-7), [`RFC5216-2.1.3-8`](#rfc5216-2.1.3-8), [`RFC5216-2.1.1-3`](#rfc5216-2.1.1-3), [`RFC5216-2.1.1-4`](#rfc5216-2.1.1-4), [`RFC5216-2.1.1-5`](#rfc5216-2.1.1-5), [`RFC5216-2.1.1-6`](#rfc5216-2.1.1-6), [`RFC5216-2.1.1-8`](#rfc5216-2.1.1-8), [`RFC5216-2.1.1-9`](#rfc5216-2.1.1-9), [`RFC5216-2.1.1-10`](#rfc5216-2.1.1-10), [`RFC5216-2.1.2-1`](#rfc5216-2.1.2-1), [`RFC5216-2.1.5-2`](#rfc5216-2.1.5-2), [`RFC5216-2.1.5-3`](#rfc5216-2.1.5-3), [`RFC5216-2.1.5-4`](#rfc5216-2.1.5-4), [`RFC5216-2.1.5-5`](#rfc5216-2.1.5-5), [`RFC5216-2.1.5-6`](#rfc5216-2.1.5-6), [`RFC5216-2.1.5-7`](#rfc5216-2.1.5-7), [`RFC5216-3-3`](#rfc5216-3-3), [`RFC5216-3-4`](#rfc5216-3-4), [`RFC5216-3-5`](#rfc5216-3-5), [`RFC5216-3-6`](#rfc5216-3-6), [`RFC5216-5.2-1`](#rfc5216-5.2-1), [`RFC5216-5.3-2`](#rfc5216-5.3-2), [`RFC5216-5.3-3`](#rfc5216-5.3-3)

**Annotated (including scoped evidence) (12):** [`RFC5216-3-2`](#rfc5216-3-2), [`RFC5216-2.4-1`](#rfc5216-2.4-1), [`RFC5216-2.4-2`](#rfc5216-2.4-2), [`RFC5216-2.4-3`](#rfc5216-2.4-3), [`RFC5216-2.4-5`](#rfc5216-2.4-5), [`RFC5216-2.3-1`](#rfc5216-2.3-1), [`RFC5216-2.1.1-7`](#rfc5216-2.1.1-7), [`RFC5216-2.4-7`](#rfc5216-2.4-7), [`RFC5216-5.2-2`](#rfc5216-5.2-2), [`RFC5216-5.2-3`](#rfc5216-5.2-3), [`RFC5216-5.2-4`](#rfc5216-5.2-4), [`RFC5216-5.2-5`](#rfc5216-5.2-5)

## Figures

- **MUST bar**: Ze verified 39, OS verified 3, Not built 5
- **Overview bar**: Ze MUST verified 39, OS verified 3, SHOULD verified 2, Not assessed 4, Not built 6

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 47 |
| MUST rows kept (the MUST bar) | 47 |
| Ze verified | 39 |
| OS verified | 3 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 5 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 7 |
| SHOULD verified | 2 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 4 |
| SHOULD not built | 1 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc5216.json](../../../../../data/rfc/rfc5216.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC5216-3-1` | The L bit (length included) is set to indicate the presence of the four-octet TLS Message Length field, and MUST be set for the first fragment of a fragmented TLS message or set of messages. (§3, Flags) | MUST | 3 | **positive:** `unit/verify` [`TestTLSFragmenterFirstFragmentHasLength`](https://github.com/ze-software/ze/blob/main/internal/core/eap/peer_test.go#L395). **negative:** `unit/verify` [`TestRFC5216FirstFragmentWithoutLengthIsRefused`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_reassembly_refusal_test.go#L55). **negative:** `unit/verify` [`TestTLSFragmenterMiddleAndLastFragmentsHaveNoLength`](https://github.com/ze-software/ze/blob/main/internal/core/eap/peer_test.go#L475) |
| `RFC5216-3-2` | Implementations of this specification MUST set the reserved bits to zero (§3, Flags) | MUST | 3 | **positive:** `unit/verify` [`TestTLSFragmentReservedFlagBitsAreZero`](https://github.com/ze-software/ze/blob/main/internal/core/eap/peer_test.go#L495). **negative:** no negative test. **{single-polarity}:** the flags byte is assembled only from L/M in nextFragment (and S alone in Start), so no code path can set reserved bits 3-7 and only the positive assertion is reachable (internal/core/eap/eap_tls.go:106, :190) |
| `RFC5216-2.4-1` | The version offered by the peer MUST correspond to TLS v1.0 or later. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestEAPTLSMutualAuthHandshakeSucceeds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L373). **positive:** `unit/verify` [`TestRFC5216BothRolesInstallAVersionFloor`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_clause_test.go#L24). **negative:** no negative test. **{single-polarity}:** the peer's tls.Config forces MinVersion TLS 1.2, so its ClientHello always offers at least TLS 1.0 and no path can offer lower (internal/core/eap/peer.go:334) |
| `RFC5216-2.4-2` | The version offered by the server MUST correspond to TLS v1.0 or later. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestEAPTLSMutualAuthHandshakeSucceeds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L377). **positive:** `unit/verify` [`TestRFC5216BothRolesInstallAVersionFloor`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_clause_test.go#L39). **negative:** no negative test. **{single-polarity}:** the server's tls.Config forces MinVersion TLS 1.2, so any ServerHello it emits is at least TLS 1.0 and it never negotiates lower (internal/core/eap/eap_tls.go:167) |
| `RFC5216-2.4-3` | However, during the EAP-TLS conversation the EAP peer and server MUST NOT request or negotiate compression. (§2.4) | MUST NOT | 2.4 | **positive:** `unit/verify` [`TestRFC5216NeitherSideNegotiatesCompression`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L301). **negative:** `unit/verify` [`TestRFC5216ServerRefusesTheCompressionAPeerOffers`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L316). **{lower-layer}:** Go's TLS library, go:crypto/tls; internal/core/eap/peer.go::PeerSession.tlsClientConfig and internal/core/eap/eap_tls.go::newTLSMethod each build the tls.Config the library runs on. It has no compression setting, and no Ze line requests or selects a method. The library's client offers the null method alone and refuses a ServerHello that selects another, and its server selects null in every ServerHello it sends. internal/core/eap/rfc5216_flight_content_test.go (TestRFC5216NeitherSideNegotiatesCompression) reads both hellos of a real EAP-TLS handshake, and TestRFC5216ServerRefusesTheCompressionAPeerOffers offers DEFLATE before null and gets null. Both tests run TLS 1.2; under TLS 1.3 the library refuses any offer but null alone. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC5216-2.4-4` | Since the ciphersuite negotiated within EAP-TLS applies only to the EAP conversation, TLS ciphersuite negotiation MUST NOT be used to negotiate the ciphersuites used to secure data. (§2.4) | MUST NOT | 2.4 | **positive:** `unit/verify` [`TestRFC5216DataCipherComesFromTheESPProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc5216_data_cipher_test.go#L91). **negative:** `unit/verify` [`TestRFC5216TLSSessionDoesNotChooseTheDataCipher`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc5216_data_cipher_test.go#L113) |
| `RFC5216-2.4-5` | To ensure interoperability, EAP-TLS peers and servers MUST support the TLS [RFC4346] mandatory-to-implement ciphersuite: TLS_RSA_WITH_3DES_EDE_CBC_SHA (§2.4) | MUST | 2.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the server sets no CipherSuites and requires TLS 1.2+, so it inherits Go's secure defaults which classify 3DES as insecure and do not enable TLS_RSA_WITH_3DES_EDE_CBC_SHA, leaving the RFC's mandatory-to-implement ciphersuite unavailable (internal/core/eap/eap_tls.go:163, peer.go:330) |
| `RFC5216-2.1.1-1` | If the EAP server sent a certificate_request message in the preceding EAP-Request packet, then unless the peer is configured for privacy (see Section 2.1.4) the peer MUST send, in addition, certificate and certificate_verify messages. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestEAPTLSMutualAuthHandshakeSucceeds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L359). **positive:** `unit/verify` [`TestRFC5216PeerFlightAnswersTheCertificateRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L278). **positive:** `unit/verify` [`TestRFC5216PeerSendsItsCertificateWhateverTheRequestNames`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_peer_certificate_test.go#L31). **negative:** `unit/verify` [`TestEAPTLSAuthenticatorRequiresClientCert`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L482). **negative:** `unit/verify` [`TestRFC5216AuthenticatorRefusesAPeerThatSendsNoCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_certless_peer_test.go#L35) |
| `RFC5216-2.1.1-2` | The EAP-TLS conversation will then begin, with the peer sending an EAP-Response packet with EAP-Type=EAP-TLS. The data field of that packet will encapsulate one or more TLS records in TLS record layer format, containing a TLS client_hello handshake message. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestEAPTLSPeerFirstResponseCarriesClientHello`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_flight_test.go#L89). **negative:** `unit/verify` [`TestEAPTLSPeerStalledClientFailsRatherThanAcknowledging`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_flight_test.go#L233) |
| `RFC5216-2.1.5-1` | As a result, an EAP-TLS implementation MUST provide its own support for fragmentation and reassembly. (§2.1.5) | MUST | 2.1.5 | **positive:** `unit/verify` [`TestTLSFragmenterRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/core/eap/peer_test.go#L348). **negative:** `unit/verify` [`TestRFC5216ReassemblyLongerThanDeclaredIsRefused`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_reassembly_refusal_test.go#L89). **negative:** `unit/verify` [`TestRFC5216ReassemblyShorterThanDeclaredIsRefused`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_reassembly_refusal_test.go#L118). **negative:** `unit/verify` [`TestTLSReassemblyRejectsOversized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/peer_test.go#L444) |
| `RFC5216-5.3-1` | Since the EAP-TLS server is typically connected to the Internet, it SHOULD support validating the peer certificate using RFC 3280 [RFC3280] compliant path validation (§5.3) | SHOULD | 5.3 | **positive:** `unit/verify` [`TestEAPTLSMutualAuthHandshakeSucceeds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L365). **negative:** `unit/verify` [`TestEAPTLSServerRejectsUntrustedClientChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L511) |
| `RFC5216-5.3-4` | Therefore, the EAP-TLS server SHOULD provide its entire certificate chain minus the root to facilitate certificate validation by the peer. The EAP-TLS peer SHOULD support validating the server certificate using RFC 3280 [RFC3280] compliant path validation. (§5.3) | SHOULD | 5.3 | **positive:** `unit/verify` [`TestEAPTLSMutualAuthHandshakeSucceeds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L369). **positive:** `unit/verify` [`TestRFC5216ServerSendsItsChainWithoutTheRoot`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L241). **positive:** `unit/verify` [`TestRFC5216ServerSendsItsIntermediateButNotTheRoot`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_server_chain_test.go#L81). **negative:** `unit/verify` [`TestEAPTLSPeerRejectsUntrustedServerChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L558). **negative:** `unit/verify` [`TestEAPTLSPeerWithoutCARefusesToStart`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L600). **negative:** `unit/verify` [`TestRFC5216PeerRefusesAServerChainMissingItsIntermediate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_server_chain_test.go#L113) |
| `RFC5216-5.3-5` | including the ability to retrieve intermediate certificates that may be necessary to validate the peer certificate. (§5.3) | SHOULD | 5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the authenticator performs no Authority Information Access caIssuers retrieval (RFC 3280 Section 4.2.2.1), so it does not retrieve an intermediate the peer left out; it implements only the fallback the next paragraph names for a server unable to retrieve, pre-configuration through the intermediate-certificate list (clientChainVerifier, internal/core/eap/client_chain.go); the four intermediate-pool tests that claimed this row prove only that fallback, and their tags were taken off after the independent audit of 2026-10-18 found the claim wider than the assertions |
| `RFC5216-5.4-1` | EAP-TLS peer and server implementations MUST support the use of Certificate Revocation Lists (CRLs); for details, see Section 3.3 of [RFC3280]. (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestEAPTLS12RefusesARevokedClientCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L355). **positive:** `unit/verify` [`TestRFC5216PeerRefusesARevokedServerCertificateOverTLS12`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L597). **negative:** `unit/verify` [`TestEAPTLS12CompletesWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L386) |
| `RFC5216-5.4-2` | peer implementations MUST also support checking for certificate revocation after authentication completes and network connectivity is available (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestEAPTLS12PeerKeepsTheChainItAcceptedForTheLaterCheck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L396). **positive:** `unit/verify` [`TestPostAuthenticationCheckClosesTheSAWhenTheResponderReportsRevoked`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L255). **negative:** `unit/verify` [`TestEAPTLSPeerPublishesNoChainWhenTheHandshakeRefusedIt`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L416). **negative:** `unit/verify` [`TestPostAuthenticationCheckLeavesTheSAUpWhenTheResponderReportsGood`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L285) |
| `RFC5216-2.1.3-1` | The EAP Server MUST reply with an EAP-Failure packet since server authentication failure is a terminal condition. (§2.1.3) | MUST | 2.1.3 | **positive:** `unit/verify` [`TestRFC5216ServerRepliesEAPFailureToPeerAlert`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_termination_test.go#L119). **negative:** `unit/verify` [`TestRFC5216ServerSendsNoEAPFailureWhenBothSidesAuthenticate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_termination_test.go#L204) |
| `RFC5216-2.1.3-3` | To ensure that the peer receives the TLS alert message, the EAP server MUST wait for the peer to reply with an EAP-Response packet. (§2.1.3) | MUST | 2.1.3 | **positive:** `unit/verify` [`TestEAPTLSAuthenticatorSendsTheAlertBeforeItReportsTheFailure`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_alert_flight_test.go#L95). **negative:** `unit/verify` [`TestEAPTLSAuthenticatorReportsTheFailureWithNoAlertToSend`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_alert_flight_test.go#L361) |
| `RFC5216-2.1.3-4` | it MAY contain an EAP-Response packet with EAP-Type=EAP-TLS and no data, in which case the EAP-Server MUST send an EAP-Failure packet and terminate the conversation. (§2.1.3) | MUST | 2.1.3 | **positive:** `unit/verify` [`TestEAPTLSAuthenticatorSendsTheAlertBeforeItReportsTheFailure`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_alert_flight_test.go#L101). **positive:** `unit/verify` [`TestEAPTLSSessionPutsTheAlertOnTheWireBeforeEAPFailure`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_alert_flight_test.go#L208). **positive:** `unit/verify` [`TestRFC5216AuthenticatorEndsTheConversationAfterItsFailure`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L559). **negative:** `unit/verify` [`TestRFC5216ServerSendsNoEAPFailureWhenBothSidesAuthenticate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_termination_test.go#L209) |
| `RFC5216-2.1.3-5` | If the peer authenticates successfully, the EAP server MUST respond with an EAP-Request packet with EAP-Type=EAP-TLS, which includes, in the case of a new TLS session, one or more TLS records containing TLS change_cipher_spec and finished handshake messages. (§2.1.3) | MUST | 2.1.3 | **positive:** `unit/verify` [`TestRFC5216SuccessfulTerminationSendsFlightAckThenSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L244). **negative:** `unit/verify` [`TestRFC5216NoClosingFlightOrSuccessWhenThePeerIsRejected`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L362) |
| `RFC5216-2.1.3-6` | To ensure that the EAP Server receives the TLS alert message, the peer MUST wait for the EAP Server to reply before terminating the conversation. (§2.1.3) | MUST | 2.1.3 | **positive:** `unit/verify` [`TestRFC5216PeerRepliesBeforeItTerminates`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_peer_wait_test.go#L41). **negative:** `unit/verify` [`TestRFC5216PeerDoesNotWaitWhenItSentNothing`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_peer_wait_test.go#L170) |
| `RFC5216-2.1.3-7` | If the EAP server authenticates successfully, the peer MUST send an EAP-Response packet of EAP-Type=EAP-TLS, and no data. (§2.1.3) | MUST | 2.1.3 | **positive:** `unit/verify` [`TestRFC5216SuccessfulTerminationSendsFlightAckThenSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L252). **negative:** `unit/verify` [`TestRFC5216PeerSendsItsAlertRatherThanTheNoDataResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L416) |
| `RFC5216-2.1.3-8` | The EAP Server then MUST respond with an EAP-Success message. (§2.1.3) | MUST | 2.1.3 | **positive:** `unit/verify` [`TestRFC5216SuccessfulTerminationSendsFlightAckThenSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L257). **negative:** `unit/verify` [`TestRFC5216NoClosingFlightOrSuccessWhenThePeerIsRejected`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L368) |
| `RFC5216-2.3-1` | Key_Material = TLS-PRF-128(master_secret, "client EAP encryption", client.random \|\| server.random) MSK = Key_Material(0,63) EMSK = Key_Material(64,127) (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC3748EAPTLSExportsASixtyFourOctetEMSK`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L153). **positive:** `unit/verify` [`TestRFC5216MSKIsTheExportUnderTheRFCLabel`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_msk_label_test.go#L114). **negative:** no negative test. **{single-polarity}:** both server and peer export the 64-octet MSK via ExportKeyingMaterial with the exact RFC label 'client EAP encryption', the only key the IKEv2 lower layer consumes (internal/core/eap/eap_tls.go:268, peer.go:381) |
| `RFC5216-2.1.1-3` | Once having received the peer's Identity, the EAP server MUST respond with an EAP-TLS/Start packet, which is an EAP-Request packet with EAP-Type=EAP-TLS, the Start (S) bit set, and no data. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestRFC5216StartAnswersTheIdentityResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L71). **negative:** `unit/verify` [`TestRFC5216NoStartBeforeTheIdentityIsReceived`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L103) |
| `RFC5216-2.1.1-4` | If the peer's sessionId is null or unrecognized by the server, the server MUST choose the sessionId to establish a new session. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestRFC5216TLS12FullHandshakeServerHelloSessionID`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_session_id_test.go#L160). **positive:** `unit/verify` [`TestRFC5216TLS12NullSessionIDServerChooses`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_session_id_test.go#L267). **negative:** `unit/verify` [`TestRFC5216TLS12FullHandshakeServerHelloSessionID`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_session_id_test.go#L167) |
| `RFC5216-2.1.1-5` | If the session matches the peer's, then the ciphersuite MUST match the one negotiated during the handshake protocol execution that established the session. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestRFC5216ResumedFlightsCarryOnlyChangeCipherSpecAndFinished`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L524). **positive:** `unit/verify` [`TestRFC5216TLSConfigBothRolesInstallWhatTheFlightsCarry`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L36). **negative:** `unit/verify` [`TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L88) |
| `RFC5216-2.1.1-6` | If the EAP server is not resuming a previously established session, then it MUST include a TLS server_certificate handshake message, and a server_hello_done handshake message MUST be the last handshake message encapsulated in this EAP-Request packet. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestRFC5216ServerFlightCarriesItsCertificateAndEndsWithServerHelloDone`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L197). **positive:** `unit/verify` [`TestRFC5216TLSConfigBothRolesInstallWhatTheFlightsCarry`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L37). **negative:** `unit/verify` [`TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L89) |
| `RFC5216-2.1.1-7` | The certificate message contains a public key certificate chain for either a key exchange public key (such as an RSA or Diffie-Hellman key exchange public key) or a signature public key (such as an RSA or Digital Signature Standard (DSS) signature public key). In the latter case, a TLS server_key_exchange handshake message MUST also be included to allow the key exchange to take place. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestRFC5216SignatureCertificateBringsAServerKeyExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_server_key_exchange_test.go#L63). **negative:** no negative test. **{lower-layer}:** Go crypto/tls, go:crypto/tls; internal/core/eap/eap_tls.go::newTLSMethod sets no CipherSuites, so in a TLS 1.2 handshake the default ECDHE suites of crypto/tls decide that a server_key_exchange is written and no value Ze writes chooses it; a TLS 1.3 handshake carries no such message and RFC 9190 governs it |
| `RFC5216-2.1.1-8` | If the peer supports EAP-TLS and is configured to use it, it MUST respond to the EAP-Request with an EAP-Response packet of EAP- Type=EAP-TLS. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestRFC5216ConfiguredPeerAnswersEAPTLSWithEAPTLS`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L133). **negative:** `unit/verify` [`TestRFC5216PeerNotConfiguredForEAPTLSDoesNotAnswerWithEAPTLS`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L166) |
| `RFC5216-2.1.1-9` | If the preceding server_hello message sent by the EAP server in the preceding EAP-Request packet did not indicate the resumption of a previous session, the data field of this packet MUST encapsulate one or more TLS records containing a TLS client_key_exchange, change_cipher_spec, and finished messages. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestRFC5216PeerFlightAnswersTheCertificateRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L282). **positive:** `unit/verify` [`TestRFC5216TLSConfigBothRolesInstallWhatTheFlightsCarry`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L38). **negative:** `unit/verify` [`TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L90) |
| `RFC5216-2.1.1-10` | If the preceding server_hello message sent by the EAP server in the preceding EAP-Request packet indicated the resumption of a previous session, then the peer MUST send only the change_cipher_spec and finished handshake messages. (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestRFC5216ResumedFlightsCarryOnlyChangeCipherSpecAndFinished`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L520). **positive:** `unit/verify` [`TestRFC5216TLSConfigBothRolesInstallWhatTheFlightsCarry`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L39). **negative:** `unit/verify` [`TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L91) |
| `RFC5216-2.1.2-1` | If the EAP server is resuming a previously established session, then it MUST include only a TLS change_cipher_spec message and a TLS finished handshake message after the server_hello message. (§2.1.2) | MUST | 2.1.2 | **positive:** `unit/verify` [`TestRFC5216AuthenticatorAnswersATLS12TicketWithAFullHandshake`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L492). **positive:** `unit/verify` [`TestRFC5216TLSConfigBothRolesInstallWhatTheFlightsCarry`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L40). **negative:** `unit/verify` [`TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L92) |
| `RFC5216-2.1.5-2` | When an EAP-TLS peer receives an EAP-Request packet with the M bit set, it MUST respond with an EAP-Response with EAP-Type=EAP-TLS and no data. (§2.1.5) | MUST | 2.1.5 | **positive:** `unit/verify` [`TestRFC5216PeerAcksEachServerFragmentWithNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L201). **negative:** `unit/verify` [`TestRFC5216PeerAcksEachServerFragmentWithNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L207) |
| `RFC5216-2.1.5-3` | The EAP server MUST wait until it receives the EAP-Response before sending another fragment. (§2.1.5) | MUST | 2.1.5 | **positive:** `unit/verify` [`TestRFC5216ServerSendsTheNextFragmentOnlyInAnswerToTheAck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L243). **negative:** `unit/verify` [`TestRFC5216ServerSendsTheNextFragmentOnlyInAnswerToTheAck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L249) |
| `RFC5216-2.1.5-4` | In order to prevent errors in processing of fragments, the EAP server MUST increment the Identifier field for each fragment contained within an EAP-Request, and the peer MUST include this Identifier value in the fragment ACK contained within the EAP-Response. (§2.1.5) | MUST | 2.1.5 | **positive:** `unit/verify` [`TestRFC5216ServerFragmentIdentifiersIncrementAndTheAckEchoesThem`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L275). **negative:** `unit/verify` [`TestRFC5216ServerFragmentIdentifiersIncrementAndTheAckEchoesThem`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L281) |
| `RFC5216-2.1.5-5` | Similarly, when the EAP server receives an EAP-Response with the M bit set, it MUST respond with an EAP-Request with EAP-Type=EAP-TLS and no data. (§2.1.5) | MUST | 2.1.5 | **positive:** `unit/verify` [`TestRFC5216ServerAcksEachPeerFragmentWithNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L308). **negative:** `unit/verify` [`TestRFC5216ServerAcksEachPeerFragmentWithNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L314) |
| `RFC5216-2.1.5-6` | The EAP peer MUST wait until it receives the EAP-Request before sending another fragment. (§2.1.5) | MUST | 2.1.5 | **positive:** `unit/verify` [`TestRFC5216PeerSendsTheNextFragmentOnlyInAnswerToTheAck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L351). **negative:** `unit/verify` [`TestRFC5216PeerSendsTheNextFragmentOnlyInAnswerToTheAck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L357) |
| `RFC5216-2.1.5-7` | In order to prevent errors in the processing of fragments, the EAP server MUST increment the Identifier value for each fragment ACK contained within an EAP-Request, and the peer MUST include this Identifier value in the subsequent fragment contained within an EAP- Response. (§2.1.5) | MUST | 2.1.5 | **positive:** `unit/verify` [`TestRFC5216ServerAckIdentifiersIncrementAndTheNextFragmentEchoesThem`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L384). **negative:** `unit/verify` [`TestRFC5216ServerAckIdentifiersIncrementAndTheNextFragmentEchoesThem`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L390) |
| `RFC5216-2.4-7` | EAP-TLS implementations MUST support TLS v1.0. (§2.4) | MUST | 2.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** both roles set MinVersion TLS 1.2 and RFC 8996 forbids TLS 1.0, so the owner decides which document governs; plan/proposals/spec-eap-tls-tls10.md |
| `RFC5216-3-3` | The Identifier field MUST be changed on each Request packet. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC5216IdentifierChangesOnEveryRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L187). **negative:** `unit/verify` [`TestRFC5216IdentifierChangesOnEveryRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L191) |
| `RFC5216-3-4` | Octets outside the range of the Length field should be treated as Data Link Layer padding and MUST be ignored on reception. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC5216PaddingPastTheLengthIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L228). **negative:** `unit/verify` [`TestRFC5216PaddingPastTheLengthIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L233) |
| `RFC5216-3-5` | Implementations of this specification MUST set the reserved bits to zero, and MUST ignore them on reception. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC5216ReservedFlagBitsAreIgnoredOnReception`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L272). **positive:** `unit/verify` [`TestRFC5216SendersWriteZeroReservedFlagBits`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L402). **negative:** `unit/verify` [`TestRFC5216ReservedFlagBitsAreIgnoredOnReception`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L277) |
| `RFC5216-3-6` | The Identifier field is one octet and MUST match the Identifier field from the corresponding request. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC5216ResponseIdentifierMatchesTheRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L349). **negative:** `unit/verify` [`TestRFC5216ResponseIdentifierIsCopiedNotCounted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L374) |
| `RFC5216-5.2-1` | Where the subjectAltName field is present in the peer or server certificate, the Peer-Id or Server-Id MUST be set to the contents of the subjectAltName. (§5.2) | MUST | 5.2 | **positive:** `unit/verify` [`TestRFC5216AllowedIdentitiesMatchingMatrix`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L398). **positive:** `unit/verify` [`TestRFC5216IdentityIsTakenFromTheSANAndAuthorized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L196). **negative:** `unit/verify` [`TestRFC5216IdentityIsTakenFromTheSANAndAuthorized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L199) |
| `RFC5216-5.2-2` | If subject naming information is present only in the subjectAltName extension of a peer or server certificate, then the subject field MUST be an empty sequence and the subjectAltName extension MUST be critical. (§5.2) | MUST | 5.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no verifier refuses an empty-subject leaf whose subjectAltName is not critical; plan/post-release/features/spec-eap-tls-certificate-profile.md |
| `RFC5216-5.2-3` | Conforming implementations generating new certificates with Network Access Identifiers (NAIs) MUST use the rfc822Name in the subject alternative name field to describe such identities. (§5.2) | MUST | 5.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no Ze issuer takes an NAI to write as an rfc822Name; plan/post-release/features/spec-eap-tls-certificate-profile.md |
| `RFC5216-5.2-4` | The use of the subject name field to contain an emailAddress Relative Distinguished Name (RDN) is deprecated, and MUST NOT be used. (§5.2) | MUST NOT | 5.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no verifier refuses a subject carrying an emailAddress RDN; plan/post-release/features/spec-eap-tls-certificate-profile.md |
| `RFC5216-5.2-5` | Where it is non-empty, the subject name field MUST contain an X.500 distinguished name (DN). (§5.2) | MUST | 5.2 | **positive:** `unit/verify` [`TestRFC5280DistinguishedNamesUseAPermittedStringType`](https://github.com/ze-software/ze/blob/main/internal/component/pki/rfc5280_issued_encoding_test.go#L503). **negative:** no negative test. **{lower-layer}:** Go crypto/x509, go:crypto/x509; internal/component/pki/ca.go::generateRoot issues every subject as a pkix.Name and x509.ParseCertificate accepts no other encoding, so no value Ze writes can make a non-empty subject anything but a distinguished name |
| `RFC5216-5.3-2` | Once a TLS session is established, EAP-TLS peer and server implementations MUST validate that the identities represented in the certificate are appropriate and authorized for use with EAP-TLS. (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC5216AllowedIdentitiesMatchingMatrix`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L401). **positive:** `unit/verify` [`TestRFC5216IdentityIsTakenFromTheSANAndAuthorized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L202). **positive:** `unit/verify` [`TestRFC5216ResumedSessionReverifiesPeerAndServerIdentity`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L715). **negative:** `unit/verify` [`TestRFC5216AllowedIdentitiesMatchingMatrix`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L404). **negative:** `unit/verify` [`TestRFC5216FailClosedWhenIdentityPolicyUnset`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L821). **negative:** `unit/verify` [`TestRFC5216IdentityIsTakenFromTheSANAndAuthorized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L204). **negative:** `unit/verify` [`TestRFC5216ResumedSessionReverifiesPeerAndServerIdentity`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L718) |
| `RFC5216-5.3-3` | When performing this comparison, implementations MUST follow the validation rules specified in Section 3.1 of [RFC2818]. (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestRFC5216ServerIdentityRFC2818Rules`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L588). **negative:** `unit/verify` [`TestRFC5216FailClosedWhenIdentityPolicyUnset`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L823). **negative:** `unit/verify` [`TestRFC5216IdentityIsTakenFromTheSANAndAuthorized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L206). **negative:** `unit/verify` [`TestRFC5216ResumedSessionReverifiesPeerAndServerIdentity`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L720). **negative:** `unit/verify` [`TestRFC5216ServerIdentityRFC2818Rules`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L592) |
| `RFC5216-5.4-3` | EAP-TLS peer and server implementations SHOULD also support the Online Certificate Status Protocol (OCSP) (§5.4) | SHOULD | 5.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC5216-5.4-4` | EAP-TLS peers and servers SHOULD implement Certificate Status Request messages (§5.4) | SHOULD | 5.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC5216-2.4-6` | EAP-TLS peers and servers SHOULD also support and be able to negotiate the following TLS ciphersuites: TLS_RSA_WITH_RC4_128_SHA [RFC4346] TLS_RSA_WITH_AES_128_CBC_SHA [RFC3268] (§2.4) | SHOULD | 2.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC5216-2.1.3-2` | in which case the EAP server MAY allow the EAP-TLS conversation to be restarted, or it MAY contain an EAP-Response packet with EAP-Type=EAP-TLS and no data, in which case the EAP-Server MUST send an EAP-Failure packet and terminate the conversation. It is up to the EAP server whether to allow restarts, and if so, how many times the conversation can be restarted. An EAP Server implementing restart capability SHOULD impose a per-peer limit on the number of restarts, so as to protect against denial-of-service attacks. (§2.1.3) | MAY | 2.1.3 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC5216-2.4-5`](#rfc5216-2.4-5) To ensure interoperability, EAP-TLS peers and servers MUST support the TLS [RFC4346] mandatory-to-implement ciphersuite: TLS_RSA_WITH_3DES_EDE_CBC_SHA (§2.4) | {gap}, no test | the server sets no CipherSuites and requires TLS 1.2+, so it inherits Go's secure defaults which classify 3DES as insecure and do not enable TLS_RSA_WITH_3DES_EDE_CBC_SHA, leaving the RFC's mandatory-to-implement ciphersuite unavailable (internal/core/eap/eap_tls.go:163, peer.go:330) |
| [`RFC5216-5.3-5`](#rfc5216-5.3-5) including the ability to retrieve intermediate certificates that may be necessary to validate the peer certificate. (§5.3) | {gap} | the authenticator performs no Authority Information Access caIssuers retrieval (RFC 3280 Section 4.2.2.1), so it does not retrieve an intermediate the peer left out; it implements only the fallback the next paragraph names for a server unable to retrieve, pre-configuration through the intermediate-certificate list (clientChainVerifier, internal/core/eap/client_chain.go); the four intermediate-pool tests that claimed this row prove only that fallback, and their tags were taken off after the independent audit of 2026-10-18 found the claim wider than the assertions |
| [`RFC5216-2.4-7`](#rfc5216-2.4-7) EAP-TLS implementations MUST support TLS v1.0. (§2.4) | {gap}, no test | both roles set MinVersion TLS 1.2 and RFC 8996 forbids TLS 1.0, so the owner decides which document governs; plan/proposals/spec-eap-tls-tls10.md |
| [`RFC5216-5.2-2`](#rfc5216-5.2-2) If subject naming information is present only in the subjectAltName extension of a peer or server certificate, then the subject field MUST be an empty sequence and the subjectAltName extension MUST be critical. (§5.2) | {gap}, no test | no verifier refuses an empty-subject leaf whose subjectAltName is not critical; plan/post-release/features/spec-eap-tls-certificate-profile.md |
| [`RFC5216-5.2-3`](#rfc5216-5.2-3) Conforming implementations generating new certificates with Network Access Identifiers (NAIs) MUST use the rfc822Name in the subject alternative name field to describe such identities. (§5.2) | {gap}, no test | no Ze issuer takes an NAI to write as an rfc822Name; plan/post-release/features/spec-eap-tls-certificate-profile.md |
| [`RFC5216-5.2-4`](#rfc5216-5.2-4) The use of the subject name field to contain an emailAddress Relative Distinguished Name (RDN) is deprecated, and MUST NOT be used. (§5.2) | {gap}, no test | no verifier refuses a subject carrying an emailAddress RDN; plan/post-release/features/spec-eap-tls-certificate-profile.md |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC5216-3-1`](#rfc5216-3-1)

The L bit (length included) is set to indicate the presence of the four-octet TLS Message Length field, and MUST be set for the first fragment of a fragmented TLS message or set of messages. (§3, Flags)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-01 (owner ruling 5, ruling 2 reading). Positive TestTLSFragmenterFirstFragmentHasLength: Ze's first fragment of a multi-fragment message carries L, M and the exact 4-octet TLS Message Length (2000). Negative TestRFC5216FirstFragmentWithoutLengthIsRefused (new, D-8 fix in reassemble): the peer's handleTLSRequest refuses a first fragment with M set and L clear, isolated from a clean state, with an error naming the L bit, no fragment ACK and 0 octets buffered; the same payload with L+M is ACKed as control. Producer checked: the guard fires only when no message is in progress (inExpected 0, inBuf empty), so middle fragments of an L-opened train and unfragmented messages without L pass; shared by authenticator Process and peer. TestTLSFragmenterMiddleAndLastFragmentsHaveNoLength stays tagged negative as supplementary: its prose now states L-only-on-first is Ze's choice, not an RFC ban. All three units hold observed-red revert records.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTLSFragmenterMiddleAndLastFragmentsHaveNoLength`](https://github.com/ze-software/ze/blob/main/internal/core/eap/peer_test.go#L475) | unit/verify | mutant, verified |
| negative | [`TestRFC5216FirstFragmentWithoutLengthIsRefused`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_reassembly_refusal_test.go#L55) | unit/verify | mutant, verified |
| positive | [`TestTLSFragmenterFirstFragmentHasLength`](https://github.com/ze-software/ze/blob/main/internal/core/eap/peer_test.go#L395) | unit/verify | mutant, verified |

### [`RFC5216-3-2`](#rfc5216-3-2)

Implementations of this specification MUST set the reserved bits to zero (§3, Flags)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Single-polarity positive. Forbidden: an emitted flags octet with any of bits 3-7 set. TestTLSFragmentReservedFlagBitsAreZero fatals if the S constant or any flags octet nextFragment produces for first (L+M), middle (M), last and single-fragment (L) sends intersects 0x1F. The only other flags octet sent is the literal 0x00 ACK.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestTLSFragmentReservedFlagBitsAreZero`](https://github.com/ze-software/ze/blob/main/internal/core/eap/peer_test.go#L495) | unit/verify | mutant, verified |

### [`RFC5216-2.4-1`](#rfc5216-2.4-1)

The version offered by the peer MUST correspond to TLS v1.0 or later. (§2.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 620df35fb5. RFC 5216 Section 2.1.1: 'The version offered by the peer MUST correspond to TLS v1.0 or later.' The verdict it replaces leaned on a negotiated version of at least TLS 1.0, which no crypto/tls session can fail. TestEAPTLSMutualAuthHandshakeSucceeds now reads supported_versions from the ClientHello Ze's peer sent, requires at least one version, and refuses any below TLS 1.2, which is stricter than the RFC, so an offer below TLS 1.0 cannot pass. TestRFC5216BothRolesInstallAVersionFloor pins MinVersion TLS 1.2 on the peer's config. Both recorded mutants lower that floor and go red. {single-polarity: positive} holds: this is an offer Ze makes, and one MinVersion literal decides it.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC5216BothRolesInstallAVersionFloor`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_clause_test.go#L24) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSMutualAuthHandshakeSucceeds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L373) | unit/verify | mutant, verified |

### [`RFC5216-2.4-2`](#rfc5216-2.4-2)

The version offered by the server MUST correspond to TLS v1.0 or later. (§2.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 620df35fb5. RFC 5216 Section 2.1.1: 'The version offered by the server MUST correspond to TLS v1.0 or later.' The old check, a negotiated version of at least TLS 1.0, could not fail. TestEAPTLSMutualAuthHandshakeSucceeds now replays the peer's own ClientHello at a fresh authenticator and requires a handshake record, then the same octets with every offered version rewritten to TLS 1.1 and requires an alert. The two hellos differ in the versions alone, so the refusal is the floor's. TestRFC5216BothRolesInstallAVersionFloor pins MinVersion TLS 1.2. A server that answered TLS 1.1 goes red, which is stricter than the RFC; crypto/tls has no version below TLS 1.0 to answer with. {single-polarity: positive} holds.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC5216BothRolesInstallAVersionFloor`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_clause_test.go#L39) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSMutualAuthHandshakeSucceeds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L377) | unit/verify | mutant, verified |

### [`RFC5216-2.4-3`](#rfc5216-2.4-3)

However, during the EAP-TLS conversation the EAP peer and server MUST NOT request or negotiate compression. (§2.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-30 (independent auditor) because the row became {lower-layer: go:crypto/tls}. RFC 5216 Section 2.4 forbids the peer to request compression and the server to negotiate it. Read in go1.27.5 crypto/tls: tls.Config has no compression field; makeClientHello offers compressionNone alone; the TLS 1.2 and TLS 1.3 clients refuse a ServerHello with another method; every ServerHello the server builds carries compressionNone. Ze's crypto/tls patch adds a session_id to doFullHandshake and touches no compression. So the library decides the row on the tls.Config that PeerSession.tlsClientConfig and newTLSMethod build, and the kind fits. The positive test is the proof: TestRFC5216NeitherSideNegotiatesCompression drives a full EAP-TLS exchange through both functions and reads the wire: the ClientHello lists [0] and the ServerHello selects 0. The negative also holds: TestRFC5216ServerRefusesTheCompressionAPeerOffers sends a ClientHello listing [1, 0] and reads a ServerHello selecting 0. Both exchanges are capped at TLS 1.2 on the server; under TLS 1.3 crypto/tls refuses a ClientHello listing anything but [0] instead of selecting null. The negative's mutant record overwrites the compression octet in Ze's relay (tlsMethod.Process) after the library chose null. It shows the test reads the octet on the wire. It does not show Ze choosing a method.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216ServerRefusesTheCompressionAPeerOffers`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L316) | unit/verify | mutant, verified |
| positive | [`TestRFC5216NeitherSideNegotiatesCompression`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L301) | unit/verify | revert, verified |

### [`RFC5216-2.4-4`](#rfc5216-2.4-4)

Since the ciphersuite negotiated within EAP-TLS applies only to the EAP conversation, TLS ciphersuite negotiation MUST NOT be used to negotiate the ciphersuites used to secure data. (§2.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 620df35fb5 removed this tag from TestEAPTLSMutualAuthHandshakeSucceeds. The removal is right: that body reaches no data cipher, and a 64-octet MSK says nothing about one. RFC 5216 Section 2.4 is held by two units in internal/component/ike/engine/rfc5216_data_cipher_test.go that install a Child SA through createFirstChildSA on an IKE SA holding a completed EAP-TLS 1.3 session. Positive: the installed ESP is the proposal's aes256/sha256, not an AEAD, which no TLS 1.3 suite names. Negative: one TLS session and two ESP proposals install two different transform sets, each the proposal's. The recorded mutants choose the transforms from the presence of the EAP session and go red. Scope: the first Child SA; a rekeyed one is not driven here.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216TLSSessionDoesNotChooseTheDataCipher`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc5216_data_cipher_test.go#L113) | unit/verify | mutant, verified |
| positive | [`TestRFC5216DataCipherComesFromTheESPProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc5216_data_cipher_test.go#L91) | unit/verify | mutant, verified |

### [`RFC5216-2.4-5`](#rfc5216-2.4-5)

To ensure interoperability, EAP-TLS peers and servers MUST support the TLS [RFC4346] mandatory-to-implement ciphersuite: TLS_RSA_WITH_3DES_EDE_CBC_SHA (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5216-2.4-5, so there is no linked test.

### [`RFC5216-2.1.1-1`](#rfc5216-2.1.1-1)

If the EAP server sent a certificate_request message in the preceding EAP-Request packet, then unless the peer is configured for privacy (see Section 2.1.4) the peer MUST send, in addition, certificate and certificate_verify messages. (§2.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 620df35fb5. RFC 5216 Section 2.1.1: after a certificate_request the peer MUST send certificate and certificate_verify. TestRFC5216PeerFlightAnswersTheCertificateRequest reads the TLS 1.2 peer flight off the wire and requires exactly certificate, client_key_exchange, certificate_verify; TestRFC5216PeerSendsItsCertificateWhateverTheRequestNames requires the configured DER and a certificate_verify when the request names another CA, the input under which stock crypto/tls sends an empty list. TestEAPTLSMutualAuthHandshakeSucceeds changed (versions, dropped tags); its claim here, both ends hold the other's certificate, is asserted as before. Negative: TestRFC5216AuthenticatorRefusesAPeerThatSendsNoCertificate shows the empty certificate_list on the wire and requires no EAP-Success, no completed handshake and a refusal that is not a verification failure. TestEAPTLSAuthenticatorRequiresClientCert reads ClientAuth and ClientCAs only and adds little. Ze has no Section 2.1.4 privacy mode, so the 'unless' never applies.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216AuthenticatorRefusesAPeerThatSendsNoCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_certless_peer_test.go#L35) | unit/verify | mutant, verified |
| negative | [`TestEAPTLSAuthenticatorRequiresClientCert`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L482) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSMutualAuthHandshakeSucceeds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L359) | unit/verify | mutant, verified |
| positive | [`TestRFC5216PeerFlightAnswersTheCertificateRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L278) | unit/verify | mutant, verified |
| positive | [`TestRFC5216PeerSendsItsCertificateWhateverTheRequestNames`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_peer_certificate_test.go#L31) | unit/verify | mutant, verified |

### [`RFC5216-2.1.1-2`](#rfc5216-2.1.1-2)

The EAP-TLS conversation will then begin, with the peer sending an EAP-Response packet with EAP-Type=EAP-TLS. The data field of that packet will encapsulate one or more TLS records in TLS record layer format, containing a TLS client_hello handshake message. (§2.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-27 independently against RFC 5216 Section 2.1.1 (rfc/full/rfc5216.txt). TestEAPTLSPeerFirstResponseCarriesClientHello only added ServerIdentity="eap-tls-server" so startTLSClient passes the Section 5.3 constructor guard; it still asserts CodeResponse, TypeTLS, and a TLS handshake record carrying client_hello in answer to EAP-TLS Start. TestEAPTLSPeerStalledClientFailsRatherThanAcknowledging is unchanged and still rejects an empty Response with errTLSClientStalled. Verdict stands: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLSPeerStalledClientFailsRatherThanAcknowledging`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_flight_test.go#L233) | unit/verify | not verified |
| positive | [`TestEAPTLSPeerFirstResponseCarriesClientHello`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_flight_test.go#L89) | unit/verify | mutant, verified |

### [`RFC5216-2.1.5-1`](#rfc5216-2.1.5-1)

As a result, an EAP-TLS implementation MUST provide its own support for fragmentation and reassembly. (§2.1.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-01 (owner ruling 5). Positive TestTLSFragmenterRoundTrip: a 3000-octet message is split into >=3 fragments and reassembled byte-for-byte. Negatives (inconsistent reassembly is refused): TestRFC5216ReassemblyLongerThanDeclaredIsRefused declares 30, sends 20+20, and the overrunning fragment is refused with 'exceeds declared length', no answer, buffer keeps the 20-octet prefix; TestRFC5216ReassemblyShorterThanDeclaredIsRefused declares 3000 and ends at 1524 (M clear), refused naming '1524 of 3000', no answer, not drained to crypto/tls. Both drive the peer's handleTLSRequest; the authenticator shares reassemble/reassemblyComplete. TestTLSReassemblyRejectsOversized (cap) stays as a supplementary DoS bound. All four units hold observed-red revert records.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTLSReassemblyRejectsOversized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/peer_test.go#L444) | unit/verify | mutant, verified |
| negative | [`TestRFC5216ReassemblyLongerThanDeclaredIsRefused`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_reassembly_refusal_test.go#L89) | unit/verify | mutant, verified |
| negative | [`TestRFC5216ReassemblyShorterThanDeclaredIsRefused`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_reassembly_refusal_test.go#L118) | unit/verify | mutant, verified |
| positive | [`TestTLSFragmenterRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/core/eap/peer_test.go#L348) | unit/verify | mutant, verified |

### [`RFC5216-5.3-1`](#rfc5216-5.3-1)

Since the EAP-TLS server is typically connected to the Internet, it SHOULD support validating the peer certificate using RFC 3280 [RFC3280] compliant path validation (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 620df35fb5. RFC 5216 Section 5.3, SHOULD: the server supports RFC 3280 path validation of the peer certificate. The retrieval clause of the same sentence is RFC5216-5.3-5, a gap. Positive: TestEAPTLSMutualAuthHandshakeSucceeds reaches EAP-Success with a client chain under the configured anchor, and goes red when that anchor leaves the pool. Its changes concern the TLS version and two dropped tags, not this claim. Negative: TestEAPTLSServerRejectsUntrustedClientChain sends a certificate from another CA and requires no EAP-Success, no completed handshake, and a CertificateVerificationError wrapping UnknownAuthorityError over the very DER the peer sent, so identity authorization cannot be what refused it. Ze's part is to demand the chain and install the anchor; crypto/x509 runs the RFC 3280 path rules.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLSServerRejectsUntrustedClientChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L511) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSMutualAuthHandshakeSucceeds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L365) | unit/verify | mutant, verified |

### [`RFC5216-5.3-4`](#rfc5216-5.3-4)

Therefore, the EAP-TLS server SHOULD provide its entire certificate chain minus the root to facilitate certificate validation by the peer. The EAP-TLS peer SHOULD support validating the server certificate using RFC 3280 [RFC3280] compliant path validation. (§5.3)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Re-judged 2026-12-29 (independent auditor), downgraded. RFC 5216 Section 5.3: 'the EAP-TLS server SHOULD provide its entire certificate chain minus the root'. Every tagged unit stays green while Ze does not do this in production. The chain units (TestRFC5216ServerSendsItsIntermediateButNotTheRoot, TestRFC5216ServerSendsItsChainWithoutTheRoot) put the chain into eap.MethodConfig.ServerCertPEM by hand. The only production producer of that field, eapTLSServerConfig (internal/component/ike/engine/responder_eap.go), encodes entry.Raw alone and drops pki.CertificateEntry.RawIntermediates, so an operator whose server certificate comes from an intermediate CA sends the leaf by itself: the very flight TestRFC5216PeerRefusesAServerChainMissingItsIntermediate shows a root-only peer refusing. The IKE CERT payloads do send the chain (localCertChain). The peer half stays proven: an untrusted CA and a missing intermediate each give UnknownAuthorityError, and a peer with no anchor does not start. Missing proof: an engine test that stores a PKI certificate entry with one intermediate, builds the config through eapTLSServerConfig, runs the EAP-TLS 1.2 exchange, and requires the server's certificate message to carry leaf then intermediate and not the root. It is red until eapTLSServerConfig is fixed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLSPeerRejectsUntrustedServerChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L558) | unit/verify | mutant, verified |
| negative | [`TestEAPTLSPeerWithoutCARefusesToStart`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L600) | unit/verify | mutant, verified |
| negative | [`TestRFC5216PeerRefusesAServerChainMissingItsIntermediate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_server_chain_test.go#L113) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSMutualAuthHandshakeSucceeds`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_handshake_test.go#L369) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ServerSendsItsChainWithoutTheRoot`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L241) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ServerSendsItsIntermediateButNotTheRoot`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_server_chain_test.go#L81) | unit/verify | mutant, verified |

### [`RFC5216-5.3-5`](#rfc5216-5.3-5)

including the ability to retrieve intermediate certificates that may be necessary to validate the peer certificate. (§5.3)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Re-judged 2026-12-21 (independent judge) against RFC 5216 Section 5.3 in standards/rfc/full/rfc5216.txt: the server 'SHOULD support validating the peer certificate using RFC 3280 [RFC3280] compliant path validation, including the ability to retrieve intermediate certificates that may be necessary to validate the peer certificate.' Ze retrieves none. internal/core/eap/client_chain.go::verify builds the path from the configured intermediates and the ones the client sent, and nothing else; internal/core/eap/eap_tls.go::newTLSMethod installs it when intermediates are configured and leaves the chain to crypto/tls otherwise. No Go file under internal, cmd or pkg reads an Authority Information Access caIssuers address, and the IKE hash-and-URL fetch does not feed the EAP chain. What changed under this verdict is that both callbacks now pass the verified chains through certpath.Conforming, which drops chains that break an RFC 5280 path rule. It fetches nothing and builds no path, so it neither meets nor worsens this row. The section's fallback for a server unable to retrieve (pre-configuration, or the peer's handshake) is what Ze does. No test carries this id, and the intermediate-pool tests say they prove no retrieval. The gap annotation is accurate.

No test carries RFC5216-5.3-5, so there is no linked test.

### [`RFC5216-5.4-1`](#rfc5216-5.4-1)

EAP-TLS peer and server implementations MUST support the use of Certificate Revocation Lists (CRLs); for details, see Section 3.3 of [RFC3280]. (§5.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-12 (independent auditor) after 37dbe54095, where the authenticator with resumption on installs redeemTLS13Only (resumption.go), which refuses every TLS 1.2 ticket. This unit is byte-identical; the file around it changed. Its helpers (tls12Exchange, fullTLS12Flights) gained a tune argument passed as nil to driveTunedEAPTLSFlight, which driveEAPTLSFlight itself calls with nil, and fresh stores offer no ticket, so the producer change never runs here. Verdict stands. Server half: a CRL revoking the client certificate refuses the TLS 1.2 exchange, a CRL naming nobody completes. Peer half (new, TestRFC5216PeerRefusesARevokedServerCertificateOverTLS12): a peer CRL revoking the authenticator certificate over TLS 1.2 gives a peer error, no EAP-Success, no MSK; isolated by TestEAPTLS12CompletesWithAnUnrevokedChain, where the peer holds a CRL that revokes nothing and completes. Every tagged unit carries a record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS12CompletesWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L386) | unit/verify | mutant, verified |
| positive | [`TestRFC5216PeerRefusesARevokedServerCertificateOverTLS12`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L597) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS12RefusesARevokedClientCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L355) | unit/verify | mutant, verified |

### [`RFC5216-5.4-2`](#rfc5216-5.4-2)

peer implementations MUST also support checking for certificate revocation after authentication completes and network connectivity is available (§5.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a peer with no revocation check after authentication. TestPostAuthenticationCheckClosesTheSAWhenTheResponderReportsRevoked fatals if startServerCertRecheck (called from established.go after the exchange) starts no check or reports no verdict when the OCSP responder says revoked; TestPostAuthenticationCheckLeavesTheSAUpWhenTheResponderReportsGood fatals on any verdict when it says good. The eap units prove the accepted TLS 1.2 chain is kept for the check and none is published on a refused handshake. The first unit's name claims the SA closes; it asserts only the verdict.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPostAuthenticationCheckLeavesTheSAUpWhenTheResponderReportsGood`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L285) | unit/verify | mutant, verified |
| negative | [`TestEAPTLSPeerPublishesNoChainWhenTheHandshakeRefusedIt`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L416) | unit/verify | mutant, verified |
| positive | [`TestPostAuthenticationCheckClosesTheSAWhenTheResponderReportsRevoked`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L255) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS12PeerKeepsTheChainItAcceptedForTheLaterCheck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L396) | unit/verify | mutant, verified |

### [`RFC5216-2.1.3-1`](#rfc5216-2.1.3-1)

The EAP Server MUST reply with an EAP-Failure packet since server authentication failure is a terminal condition. (§2.1.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-27 independently against RFC 5216 Section 2.1.3 (rfc/full/rfc5216.txt): "The EAP Server MUST reply with an EAP-Failure packet since server authentication failure is a terminal condition." TestRFC5216ServerRepliesEAPFailureToPeerAlert and TestRFC5216ServerSendsNoEAPFailureWhenBothSidesAuthenticate only added AllowedIdentities=["eap-tls-client"] and ServerIdentity="eap-tls-server". The positive still triggers peer-side chain verification failure (asserting "verification failed" in peerErr), sends a fatal TLS alert, and requires failureAt == alertAt+1 with no EAP-Success; the negative still completes mutual auth with EAP-Success and no EAP-Failure. Verdict stands: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216ServerSendsNoEAPFailureWhenBothSidesAuthenticate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_termination_test.go#L204) | unit/verify | not verified |
| positive | [`TestRFC5216ServerRepliesEAPFailureToPeerAlert`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_termination_test.go#L119) | unit/verify | mutant, verified |

### [`RFC5216-2.1.3-3`](#rfc5216-2.1.3-3)

To ensure that the peer receives the TLS alert message, the EAP server MUST wait for the peer to reply with an EAP-Response packet. (§2.1.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: the server concluding (EAP-Failure) on the round it sends its alert, instead of waiting for the peer's Response. alertFlight fatals if the round that records the cause carries CodeFailure, TestEAPTLSAuthenticatorSendsTheAlertBeforeItReportsTheFailure errors unless that round is an EAP-Request with a TLS alert record, and only the later Response draws the Failure. Negative: TestEAPTLSAuthenticatorReportsTheFailureWithNoAlertToSend fatals if a failure with no alert to send reports no error, so the wait is bound to an alert.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLSAuthenticatorReportsTheFailureWithNoAlertToSend`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_alert_flight_test.go#L361) | unit/verify | not verified |
| positive | [`TestEAPTLSAuthenticatorSendsTheAlertBeforeItReportsTheFailure`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_alert_flight_test.go#L95) | unit/verify | mutant, verified |

### [`RFC5216-2.1.3-4`](#rfc5216-2.1.3-4)

it MAY contain an EAP-Response packet with EAP-Type=EAP-TLS and no data, in which case the EAP-Server MUST send an EAP-Failure packet and terminate the conversation. (§2.1.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-27 independently against RFC 5216 Section 2.1.3 (rfc/full/rfc5216.txt). Only TestRFC5216ServerSendsNoEAPFailureWhenBothSidesAuthenticate changed, adding ServerIdentity="eap-tls-server" (and serverConfig added AllowedIdentities=["eap-tls-client"]). The three positive alert-flight units are unchanged and still prove the no-data Response after the server alert draws EAP-Failure and ends the conversation; the control negative still reaches EAP-Success with no EAP-Failure. Verdict stands: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216ServerSendsNoEAPFailureWhenBothSidesAuthenticate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_termination_test.go#L209) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSAuthenticatorSendsTheAlertBeforeItReportsTheFailure`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_alert_flight_test.go#L101) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSSessionPutsTheAlertOnTheWireBeforeEAPFailure`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_eap_tls_alert_flight_test.go#L208) | unit/verify | mutant, verified |
| positive | [`TestRFC5216AuthenticatorEndsTheConversationAfterItsFailure`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L559) | unit/verify | mutant, verified |

### [`RFC5216-2.1.3-5`](#rfc5216-2.1.3-5)

If the peer authenticates successfully, the EAP server MUST respond with an EAP-Request packet with EAP-Type=EAP-TLS, which includes, in the case of a new TLS session, one or more TLS records containing TLS change_cipher_spec and finished handshake messages. (§2.1.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. In the successful new TLS 1.2 session, the server-side handshake completion pins the outgoing closing flight independently of EAP-Success. The observed EAP-TLS Request must carry both a ChangeCipherSpec record and a handshake record, and both peers complete authentication with matching exported keys. The rejected-certificate fixture forbids the closing flight, exercising RFC 5216 section 2.1.3.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216NoClosingFlightOrSuccessWhenThePeerIsRejected`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L362) | unit/verify | not verified |
| positive | [`TestRFC5216SuccessfulTerminationSendsFlightAckThenSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L244) | unit/verify | mutant, verified |

### [`RFC5216-2.1.3-6`](#rfc5216-2.1.3-6)

To ensure that the EAP Server receives the TLS alert message, the peer MUST wait for the EAP Server to reply before terminating the conversation. (§2.1.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-27 independently against RFC 5216 Section 2.1.3 (rfc/full/rfc5216.txt): "To ensure that the EAP Server receives the TLS alert message, the peer MUST wait for the EAP Server to reply before terminating the conversation." TestRFC5216PeerRepliesBeforeItTerminates only added AllowedIdentities=["eap-tls-client"] and ServerIdentity="eap-tls-server"; it still asserts the rejecting round returns the alert Response with nil Err and parked pendingErr, receives CodeFailure from the server, and only then reports the chain verification error. TestRFC5216PeerDoesNotWaitWhenItSentNothing is unchanged and still fails immediately with errNoPeerTrustAnchor (which precedes the ServerIdentity check) and nil pendingErr. Verdict stands: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216PeerDoesNotWaitWhenItSentNothing`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_peer_wait_test.go#L170) | unit/verify | not verified |
| positive | [`TestRFC5216PeerRepliesBeforeItTerminates`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_peer_wait_test.go#L41) | unit/verify | mutant, verified |

### [`RFC5216-2.1.3-7`](#rfc5216-2.1.3-7)

If the EAP server authenticates successfully, the peer MUST send an EAP-Response packet of EAP-Type=EAP-TLS, and no data. (§2.1.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. RFC 5216 section 2.1.3 requires an empty EAP-TLS Response on successful authentication of the server. The test anchors the closing flight to server TLS completion and checks the peer's response at that point, including its code, type, emptiness and matching identifier. The untrusted-server fixture checks for a TLS alert in place of the empty success response.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216PeerSendsItsAlertRatherThanTheNoDataResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L416) | unit/verify | not verified |
| positive | [`TestRFC5216SuccessfulTerminationSendsFlightAckThenSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L252) | unit/verify | mutant, verified |

### [`RFC5216-2.1.3-8`](#rfc5216-2.1.3-8)

The EAP Server then MUST respond with an EAP-Success message. (§2.1.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The first EAP-Success must follow the closing flight and the peer's empty EAP-TLS acknowledgement in the successful exchange. The test identifies the closing flight independently of the success index and checks the next outgoing packet. The untrusted-peer case forbids EAP-Success, exercising RFC 5216 section 2.1.3.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216NoClosingFlightOrSuccessWhenThePeerIsRejected`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L368) | unit/verify | not verified |
| positive | [`TestRFC5216SuccessfulTerminationSendsFlightAckThenSuccess`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_success_flight_test.go#L257) | unit/verify | mutant, verified |

### [`RFC5216-2.3-1`](#rfc5216-2.3-1)

Key_Material = TLS-PRF-128(master_secret, "client EAP encryption", client.random || server.random) MSK = Key_Material(0,63) EMSK = Key_Material(64,127) (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 620df35fb5 removed this tag from TestEAPTLSMutualAuthHandshakeSucceeds. The removal is right: that session is TLS 1.3, where RFC 9190 replaces the derivation, and its body compares no label. RFC 5216 Section 2.3 is held by the two remaining units, both on a session pinned to TLS 1.2 and both computing the expected octets from the literal 'client EAP encryption'. TestRFC5216MSKIsTheExportUnderTheRFCLabel: each side's MSK equals the first 64 octets of its own TLS export, and a control label gives other octets. TestRFC3748EAPTLSExportsASixtyFourOctetEMSK: the authenticator's MSK is octets 0-63 and its EMSK octets 64-127 of the 128-octet export, and the peer's EMSK equals it. A wrong label, a swapped split or a context argument goes red; the PRF and the random order are crypto/tls's exporter. {single-polarity: positive} holds: the derivation is fixed and refuses no input.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC3748EAPTLSExportsASixtyFourOctetEMSK`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc3748_emsk_test.go#L153) | unit/verify | mutant, verified |
| positive | [`TestRFC5216MSKIsTheExportUnderTheRFCLabel`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_msk_label_test.go#L114) | unit/verify | mutant, verified |

### [`RFC5216-2.1.1-3`](#rfc5216-2.1.1-3)

Once having received the peer's Identity, the EAP server MUST respond with an EAP-TLS/Start packet, which is an EAP-Request packet with EAP-Type=EAP-TLS, the Start (S) bit set, and no data. (§2.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: after the Identity the server sends anything but a Request of Type 13 with only the S flag, or sends a Start before an Identity. TestRFC5216StartAnswersTheIdentityResponse fatals on Code != CodeRequest, Type != TypeTLS, or TypeData != {S}; TestRFC5216NoStartBeforeTheIdentityIsReceived fatals if Begin opens with an EAP-TLS packet or a stale Identity Response draws any packet.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216NoStartBeforeTheIdentityIsReceived`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L103) | unit/verify | mutant, verified |
| positive | [`TestRFC5216StartAnswersTheIdentityResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L71) | unit/verify | mutant, verified |

### [`RFC5216-2.1.1-4`](#rfc5216-2.1.1-4)

If the peer's sessionId is null or unrecognized by the server, the server MUST choose the sessionId to establish a new session. (§2.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 620df35fb5. RFC 5216 Section 2.1.1: 'If the peer's sessionId is null or unrecognized by the server, the server MUST choose the sessionId to establish a new session.' Producer: the patched doFullHandshake writes 32 random octets when no ticket is issued, and tls12WithoutTickets makes every TLS 1.2 handshake one that issues none. NULL half: TestRFC5216TLS12NullSessionIDServerChooses empties the session_id, replays the hello at two fresh authenticators and requires 32 octets each time, and two different ids. UNRECOGNIZED half: TestRFC5216TLS12FullHandshakeServerHelloSessionID requires 32 octets that differ from the client's. The new subtest offers a TLS 1.2 ticket sealed under Ze's own keys beside a non-empty session_id, checks both are in the ClientHello, and requires no echo: the one input under which crypto/tls echoes the client's id, so the negative can now fail through Ze's own code. Records are route mutant on tls12WithoutTickets for all three covers. Limit: the null-id ClientHello carries the SessionTicket extension; the same hello without it is not sent.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216TLS12FullHandshakeServerHelloSessionID`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_session_id_test.go#L167) | unit/verify | mutant, verified |
| positive | [`TestRFC5216TLS12FullHandshakeServerHelloSessionID`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_session_id_test.go#L160) | unit/verify | mutant, verified |
| positive | [`TestRFC5216TLS12NullSessionIDServerChooses`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_session_id_test.go#L267) | unit/verify | mutant, verified |

### [`RFC5216-2.1.1-5`](#rfc5216-2.1.1-5)

If the session matches the peer's, then the ciphersuite MUST match the one negotiated during the handshake protocol execution that established the session. (§2.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-14 (independent auditor) after 56e67411be, where the authenticator's GetConfigForClient (eap_tls.go) answers every handshake negotiatesTLS13 classifies as TLS 1.2 with tls12WithoutTickets, so ze issues no TLS 1.2 ticket, while UnwrapSession redeemTLS13Only/refuseResumption (resumption.go) still refuses a TLS 1.2 session. Section 2.1.1 'If the session matches the peer's, then the ciphersuite MUST match' binds the resuming server. TestRFC5216ResumedFlightsCarryOnlyChangeCipherSpecAndFinished mints and resumes a TLS 1.2 session on a stock-resumption TEST server (stockTLS12Resumption) only to give the peer a live ticket encrypted under ze's own ticket keys; the suite-equality check there is a harness check on that test server and proves nothing about ze. The ze assertion is the last attempt, run with ze's unmodified authenticator config (tune nil): offered that ticket it does not resume and answers a full handshake (certificate, no change_cipher_spec). Ze therefore never matches a TLS 1.2 session, so no matched-session ciphersuite arises, and any TLS 1.2 resumption goes red. The test-server ticket does not weaken this: the subject of the assertion is ze's own authenticator and the input is the strongest one (a ticket ze's keys decrypt). Negative TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights: UnwrapSession answers no session at TLS 1.2 (on and off) and redeems at TLS 1.3, so the refusal is not vacuous.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L88) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ResumedFlightsCarryOnlyChangeCipherSpecAndFinished`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L524) | unit/verify | mutant, verified |
| positive | [`TestRFC5216TLSConfigBothRolesInstallWhatTheFlightsCarry`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L36) | unit/verify | mutant, verified |

### [`RFC5216-2.1.1-6`](#rfc5216-2.1.1-6)

If the EAP server is not resuming a previously established session, then it MUST include a TLS server_certificate handshake message, and a server_hello_done handshake message MUST be the last handshake message encapsulated in this EAP-Request packet. (§2.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 620df35fb5. RFC 5216 Section 2.1.1, two obligations. Both are read off the wire in TestRFC5216ServerFlightCarriesItsCertificateAndEndsWithServerHelloDone: the TLS 1.2 flight opens with server_hello, carries a certificate message whose first entry is the configured leaf, ends with server_hello_done, and holds no change_cipher_spec after it. The flight is now judged before the exchange must complete, so a server that sends no certificate goes red for that reason and not through the peer's refusal. TestRFC5216TLSConfigBothRolesInstallWhatTheFlightsCarry pins one installed certificate. Negative: TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights builds no authenticator from a certificate that does not parse; it bounds the certificate half on Ze's configuration, not a received flight without a certificate. Scope: TLS 1.2, the version that has server_hello_done; Ze resumes no TLS 1.2 session, so every TLS 1.2 handshake is the full one.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L89) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ServerFlightCarriesItsCertificateAndEndsWithServerHelloDone`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L197) | unit/verify | mutant, verified |
| positive | [`TestRFC5216TLSConfigBothRolesInstallWhatTheFlightsCarry`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L37) | unit/verify | mutant, verified |

### [`RFC5216-2.1.1-7`](#rfc5216-2.1.1-7)

The certificate message contains a public key certificate chain for either a key exchange public key (such as an RSA or Diffie-Hellman key exchange public key) or a signature public key (such as an RSA or Digital Signature Standard (DSS) signature public key). In the latter case, a TLS server_key_exchange handshake message MUST also be included to allow the key exchange to take place. (§2.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC5216SignatureCertificateBringsAServerKeyExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_server_key_exchange_test.go#L63) | unit/verify | not verified |

### [`RFC5216-2.1.1-8`](#rfc5216-2.1.1-8)

If the peer supports EAP-TLS and is configured to use it, it MUST respond to the EAP-Request with an EAP-Response packet of EAP- Type=EAP-TLS. (§2.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a peer configured for EAP-TLS answering the EAP-TLS Request with anything but an EAP-TLS Response (a Nak, another type). TestRFC5216ConfiguredPeerAnswersEAPTLSWithEAPTLS fatals on Code != CodeResponse or Type != TypeTLS and on TypeData without a handshake record. Negative for the condition: TestRFC5216PeerNotConfiguredForEAPTLSDoesNotAnswerWithEAPTLS fatals if an MS-CHAPv2 peer answers with Type 13 and wantLegacyNak requires the Nak.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216PeerNotConfiguredForEAPTLSDoesNotAnswerWithEAPTLS`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L166) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ConfiguredPeerAnswersEAPTLSWithEAPTLS`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L133) | unit/verify | mutant, verified |

### [`RFC5216-2.1.1-9`](#rfc5216-2.1.1-9)

If the preceding server_hello message sent by the EAP server in the preceding EAP-Request packet did not indicate the resumption of a previous session, the data field of this packet MUST encapsulate one or more TLS records containing a TLS client_key_exchange, change_cipher_spec, and finished messages. (§2.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-14 (independent auditor) after 56e67411be, where the authenticator's GetConfigForClient (eap_tls.go) answers every handshake negotiatesTLS13 classifies as TLS 1.2 with tls12WithoutTickets, so ze issues no TLS 1.2 ticket, while UnwrapSession redeemTLS13Only/refuseResumption (resumption.go) still refuses a TLS 1.2 session. Units changed only by withdrawal of the 2.1.1-4 tag lines. TestRFC5216PeerFlightAnswersTheCertificateRequest requires ze's peer, after a non-resuming server_hello, to send certificate, client_key_exchange, certificate_verify, then change_cipher_spec and exactly one sealed handshake record (finished). The config negative (no session cache with resumption off) is weaker but the positive asserts the exact flight.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L90) | unit/verify | mutant, verified |
| positive | [`TestRFC5216PeerFlightAnswersTheCertificateRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L282) | unit/verify | mutant, verified |
| positive | [`TestRFC5216TLSConfigBothRolesInstallWhatTheFlightsCarry`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L38) | unit/verify | mutant, verified |

### [`RFC5216-2.1.1-10`](#rfc5216-2.1.1-10)

If the preceding server_hello message sent by the EAP server in the preceding EAP-Request packet indicated the resumption of a previous session, then the peer MUST send only the change_cipher_spec and finished handshake messages. (§2.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-14 (independent auditor) after 56e67411be, where the authenticator's GetConfigForClient (eap_tls.go) answers every handshake negotiatesTLS13 classifies as TLS 1.2 with tls12WithoutTickets, so ze issues no TLS 1.2 ticket, while UnwrapSession redeemTLS13Only/refuseResumption (resumption.go) still refuses a TLS 1.2 session. The obligation binds ze's PEER. TestRFC5216ResumedFlightsCarryOnlyChangeCipherSpecAndFinished resumes against a TEST server (stockTLS12Resumption: ze's config with GetConfigForClient and UnwrapSession removed, i.e. stock crypto/tls), which is the counterpart, not the subject, and is needed because ze's authenticator never resumes TLS 1.2. It requires peer.Resumed() and that ze's peer answers the resuming server_hello with no plaintext handshake message, change_cipher_spec and one sealed record. A peer that sent client_key_exchange or certificate goes red. The test server does not weaken the proof of ze's own behaviour.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L91) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ResumedFlightsCarryOnlyChangeCipherSpecAndFinished`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L520) | unit/verify | mutant, verified |
| positive | [`TestRFC5216TLSConfigBothRolesInstallWhatTheFlightsCarry`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L39) | unit/verify | mutant, verified |

### [`RFC5216-2.1.2-1`](#rfc5216-2.1.2-1)

If the EAP server is resuming a previously established session, then it MUST include only a TLS change_cipher_spec message and a TLS finished handshake message after the server_hello message. (§2.1.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-14 (independent auditor) after 56e67411be, where the authenticator's GetConfigForClient (eap_tls.go) answers every handshake negotiatesTLS13 classifies as TLS 1.2 with tls12WithoutTickets, so ze issues no TLS 1.2 ticket, while UnwrapSession redeemTLS13Only/refuseResumption (resumption.go) still refuses a TLS 1.2 session. Section 2.1.2: 'If the EAP server is resuming a previously established session, then it MUST include only a TLS change_cipher_spec message and a TLS finished handshake message after the server_hello message.' TestRFC5216AuthenticatorAnswersATLS12TicketWithAFullHandshake mints the TLS 1.2 ticket on a TEST server (issueTLS12Tickets: ze's config with GetConfigForClient removed, same Resumption store and ticket keys) because ze issues none, then offers it to ze's unmodified authenticator (tune nil); ticketedTLS12Attempt fails unless the ClientHello really offers the ticket. Ze must not resume and its flight must be the full one (certificate, server_hello_done last, no change_cipher_spec). The precondition 'is resuming' therefore never holds for TLS 1.2 in ze, and any TLS 1.2 resumption goes red. The minted ticket is a fixture input, not the subject, so the test still proves ze's own behaviour; it proves compliance by non-resumption, not the resumed flight's content (TLS 1.3 resumption is RFC 9190's). Negative: UnwrapSession refuses TLS 1.2 on and off and redeems TLS 1.3.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216TLSConfigRefusesWhatWouldBreakTheFlights`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L92) | unit/verify | mutant, verified |
| positive | [`TestRFC5216AuthenticatorAnswersATLS12TicketWithAFullHandshake`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L492) | unit/verify | mutant, verified |
| positive | [`TestRFC5216TLSConfigBothRolesInstallWhatTheFlightsCarry`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_tls_config_test.go#L40) | unit/verify | mutant, verified |

### [`RFC5216-2.1.5-2`](#rfc5216-2.1.5-2)

When an EAP-TLS peer receives an EAP-Request packet with the M bit set, it MUST respond with an EAP-Response with EAP-Type=EAP-TLS and no data. (§2.1.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: the peer answering an M-set Request with data or with anything but an EAP-TLS Response. TestRFC5216PeerAcksEachServerFragmentWithNoData errors unless every M-set Request is answered by bareEAPTLSResponse, and errors if the last fragment (M clear) draws the no-data ACK instead of the TLS flight; driveFragmentedFlight fatals unless both sides fragment and the MSKs match.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216PeerAcksEachServerFragmentWithNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L207) | unit/verify | mutant, verified |
| positive | [`TestRFC5216PeerAcksEachServerFragmentWithNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L201) | unit/verify | mutant, verified |

### [`RFC5216-2.1.5-3`](#rfc5216-2.1.5-3)

The EAP server MUST wait until it receives the EAP-Response before sending another fragment. (§2.1.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: the server sending another fragment before the ACK for the current one arrives. driveFragmentedFlight feeds a Response carrying the previous Identifier after every server fragment and fatals if it draws any packet or moves outOffset; TestRFC5216ServerSendsTheNextFragmentOnlyInAnswerToTheAck fatals unless the packet after each fragment is the continuation Request carrying data with neither S nor L.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216ServerSendsTheNextFragmentOnlyInAnswerToTheAck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L249) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ServerSendsTheNextFragmentOnlyInAnswerToTheAck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L243) | unit/verify | mutant, verified |

### [`RFC5216-2.1.5-4`](#rfc5216-2.1.5-4)

In order to prevent errors in processing of fragments, the EAP server MUST increment the Identifier field for each fragment contained within an EAP-Request, and the peer MUST include this Identifier value in the fragment ACK contained within the EAP-Response. (§2.1.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Clause 1 forbidden: a fragment Request whose Identifier is not the previous plus one; TestRFC5216ServerFragmentIdentifiersIncrementAndTheAckEchoesThem errors on req.Identifier != prev+1. Clause 2 forbidden: an ACK carrying another Identifier; the same test errors on ack.Identifier != req.Identifier, and driveFragmentedFlight fatals if a stale-Identifier ACK draws a packet.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216ServerFragmentIdentifiersIncrementAndTheAckEchoesThem`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L281) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ServerFragmentIdentifiersIncrementAndTheAckEchoesThem`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L275) | unit/verify | mutant, verified |

### [`RFC5216-2.1.5-5`](#rfc5216-2.1.5-5)

Similarly, when the EAP server receives an EAP-Response with the M bit set, it MUST respond with an EAP-Request with EAP-Type=EAP-TLS and no data. (§2.1.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: the server answering an M-set Response with data or with a non-EAP-TLS Request. TestRFC5216ServerAcksEachPeerFragmentWithNoData errors unless each M-set Response is followed by a Request of Type 13 with TypeData exactly 0x00, and errors if the peer's last fragment is answered with an ACK instead of the closing flight.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216ServerAcksEachPeerFragmentWithNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L314) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ServerAcksEachPeerFragmentWithNoData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L308) | unit/verify | mutant, verified |

### [`RFC5216-2.1.5-6`](#rfc5216-2.1.5-6)

The EAP peer MUST wait until it receives the EAP-Request before sending another fragment. (§2.1.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: the peer sending its next fragment before an EAP-Request arrives. driveFragmentedFlight feeds the peer an undefined-Code packet after each of its fragments and fatals if probe.Response != nil or peer.outOffset moves; TestRFC5216PeerSendsTheNextFragmentOnlyInAnswerToTheAck fatals unless the packet after each fragment is a continuation Response carrying TLS data without L.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216PeerSendsTheNextFragmentOnlyInAnswerToTheAck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L357) | unit/verify | mutant, verified |
| positive | [`TestRFC5216PeerSendsTheNextFragmentOnlyInAnswerToTheAck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L351) | unit/verify | mutant, verified |

### [`RFC5216-2.1.5-7`](#rfc5216-2.1.5-7)

In order to prevent errors in the processing of fragments, the EAP server MUST increment the Identifier value for each fragment ACK contained within an EAP-Request, and the peer MUST include this Identifier value in the subsequent fragment contained within an EAP- Response. (§2.1.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Clause 1 forbidden: an ACK Identifier that is not the previous Request plus one; TestRFC5216ServerAckIdentifiersIncrementAndTheNextFragmentEchoesThem errors on ack.Identifier != serverSent[i].Identifier+1. Clause 2 forbidden: the peer fragment after an ACK carries another Identifier; the same test errors on next.Identifier != ack.Identifier, and driveFragmentedFlight fatals if the authenticator accepts a fragment re-numbered with a stale Identifier.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216ServerAckIdentifiersIncrementAndTheNextFragmentEchoesThem`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L390) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ServerAckIdentifiersIncrementAndTheNextFragmentEchoesThem`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_fragment_ack_test.go#L384) | unit/verify | mutant, verified |

### [`RFC5216-2.4-7`](#rfc5216-2.4-7)

EAP-TLS implementations MUST support TLS v1.0. (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5216-2.4-7, so there is no linked test.

### [`RFC5216-3-3`](#rfc5216-3-3)

The Identifier field MUST be changed on each Request packet. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a Request that repeats the Identifier of the packet before it. TestRFC5216IdentifierChangesOnEveryRequest errors on cur.Identifier == prev.Identifier for every Request of a full TLS 1.2 conversation and fatals if fewer than 3 Requests ran; the negative pins that EAP-Success (not a Request) repeats the answered Identifier.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216IdentifierChangesOnEveryRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L191) | unit/verify | mutant, verified |
| positive | [`TestRFC5216IdentifierChangesOnEveryRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L187) | unit/verify | mutant, verified |

### [`RFC5216-3-4`](#rfc5216-3-4)

Octets outside the range of the Length field should be treated as Data Link Layer padding and MUST be ignored on reception. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: octets past the Length field read as packet data. TestRFC5216PaddingPastTheLengthIsIgnored decodes a packet with seven padding octets shaped like flags and a TLS record header and errors if TypeData differs from the unpadded TypeData, if its length exceeds Length less 5, or if the padding bytes appear inside TypeData; the unpadded decode is the positive.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216PaddingPastTheLengthIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L233) | unit/verify | mutant, verified |
| positive | [`TestRFC5216PaddingPastTheLengthIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L228) | unit/verify | mutant, verified |

### [`RFC5216-3-5`](#rfc5216-3-5)

Implementations of this specification MUST set the reserved bits to zero, and MUST ignore them on reception. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-12 (independent auditor) after 37dbe54095, where the authenticator with resumption on installs redeemTLS13Only (resumption.go), which refuses every TLS 1.2 ticket. This unit is byte-identical; the file around it changed. Its helpers (tls12Exchange, fullTLS12Flights) gained a tune argument passed as nil to driveTunedEAPTLSFlight, which driveEAPTLSFlight itself calls with nil, and fresh stores offer no ticket, so the producer change never runs here. Verdict stands. Set clause: TestRFC5216SendersWriteZeroReservedFlagBits reads the flags octet of every EAP-TLS packet both roles sent in a full TLS 1.2 conversation and fails on any of bits 0x1f. Reception clause: all five reserved bits set on a Start and on a whole client_hello are ignored by peer and authenticator. Every tagged unit carries a record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216ReservedFlagBitsAreIgnoredOnReception`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L277) | unit/verify | mutant, verified |
| positive | [`TestRFC5216SendersWriteZeroReservedFlagBits`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_content_test.go#L402) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ReservedFlagBitsAreIgnoredOnReception`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L272) | unit/verify | mutant, verified |

### [`RFC5216-3-6`](#rfc5216-3-6)

The Identifier field is one octet and MUST match the Identifier field from the corresponding request. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a Response whose Identifier differs from the Request it answers. TestRFC5216ResponseIdentifierMatchesTheRequest errors on res.Identifier != serverSent[i].Identifier over a full conversation; TestRFC5216ResponseIdentifierIsCopiedNotCounted fatals if Requests 0x80 then 0x05 are not answered 0x80 then 0x05, which refuses a peer that counts its own Identifiers.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216ResponseIdentifierIsCopiedNotCounted`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L374) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ResponseIdentifierMatchesTheRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_flight_rules_test.go#L349) | unit/verify | mutant, verified |

### [`RFC5216-5.2-1`](#rfc5216-5.2-1)

Where the subjectAltName field is present in the peer or server certificate, the Peer-Id or Server-Id MUST be set to the contents of the subjectAltName. (§5.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-11-27 independently against RFC 5216 Section 5.2 (rfc/full/rfc5216.txt): "Where the subjectAltName field is present in the peer or server certificate, the Peer-Id or Server-Id MUST be set to the contents of the subjectAltName." Verified producing code (identity.go::extractCertificateIdentities, certificatePrimaryID, eap_tls.go::authorizeClient/peerID/peerIDs, peer_chain.go::verifyConnection/primaryServerID/verifiedServerIDs) and tagged tests in rfc5216_identity_test.go. Positive: TestRFC5216IdentityIsTakenFromTheSANAndAuthorized builds server and client certs with distinct CNs and explicit wire-order SANs across all 5 supported types (URI, IP, rfc822Name, dNSName, UPN otherName) and asserts Session.PeerID/PeerIDs, PeerSession.ServerID/ServerIDs, and eapTLSPeerName match the wire-order SANs rather than Subject CN; TestRFC5216AllowedIdentitiesMatchingMatrix exercises each SAN type and SAN-absent CN/DN fallback. Negative: TestRFC5216IdentityIsTakenFromTheSANAndAuthorized proves matching Subject CN never authorizes a client or server cert with an unauthorized SAN (error names the extracted SAN), and a SAN extension containing only an unsupported registeredID GeneralName never falls back to Subject CN even under wildcard "*". Both roles and polarities are isolated and would fail on non-compliance.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216IdentityIsTakenFromTheSANAndAuthorized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L199) | unit/verify | mutant, verified |
| positive | [`TestRFC5216AllowedIdentitiesMatchingMatrix`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L398) | unit/verify | not verified |
| positive | [`TestRFC5216IdentityIsTakenFromTheSANAndAuthorized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L196) | unit/verify | mutant, verified |

### [`RFC5216-5.2-2`](#rfc5216-5.2-2)

If subject naming information is present only in the subjectAltName extension of a peer or server certificate, then the subject field MUST be an empty sequence and the subjectAltName extension MUST be critical. (§5.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5216-5.2-2, so there is no linked test.

### [`RFC5216-5.2-3`](#rfc5216-5.2-3)

Conforming implementations generating new certificates with Network Access Identifiers (NAIs) MUST use the rfc822Name in the subject alternative name field to describe such identities. (§5.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5216-5.2-3, so there is no linked test.

### [`RFC5216-5.2-4`](#rfc5216-5.2-4)

The use of the subject name field to contain an emailAddress Relative Distinguished Name (RDN) is deprecated, and MUST NOT be used. (§5.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5216-5.2-4, so there is no linked test.

### [`RFC5216-5.2-5`](#rfc5216-5.2-5)

Where it is non-empty, the subject name field MUST contain an X.500 distinguished name (DN). (§5.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC5280DistinguishedNamesUseAPermittedStringType`](https://github.com/ze-software/ze/blob/main/internal/component/pki/rfc5280_issued_encoding_test.go#L503) | unit/verify | not verified |

### [`RFC5216-5.3-2`](#rfc5216-5.3-2)

Once a TLS session is established, EAP-TLS peer and server implementations MUST validate that the identities represented in the certificate are appropriate and authorized for use with EAP-TLS. (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-11-27 independently against RFC 5216 Section 5.3 (rfc/full/rfc5216.txt): "Once a TLS session is established, EAP-TLS peer and server implementations MUST validate that the identities represented in the certificate are appropriate and authorized for use with EAP-TLS." Verified producing code (identity.go::authorizePeerCertificate/verifyServerCertificate, eap_tls.go::newTLSMethod/authorizeClient, peer.go::startTLSClient, peer_chain.go::verifyPeerCertificate/verifyConnection, responder_eap.go::eapTLSServerConfig, fsm.go::buildPeerTLSConfig) and all 4 tagged tests in rfc5216_identity_test.go. Positive: authorized client and server SANs succeed on full handshakes across exact DNS, single-label DNS wildcard, exact NAI, NAI realm, exact IPv4/IPv6, exact URI, and explicit lone "*" (TestRFC5216IdentityIsTakenFromTheSANAndAuthorized, TestRFC5216AllowedIdentitiesMatchingMatrix) and on resumed TLS 1.3 sessions (TestRFC5216ResumedSessionReverifiesPeerAndServerIdentity). Negative: valid CA-signed certs with unauthorized SAN (despite matching CN), multi-label/apex wildcards, bare @realm, IP-in-dNSName/CN, URI case mismatch or URI-in-CN, Unicode Kelvin-sign U+212A folding, empty Subject, spoofed unauthenticated EAP-Response/Identity, wrong EKU (ServerAuth-only client cert), narrowed AllowedIdentities on a resumed TLS 1.3 session, and unset/mixed-wildcard AllowedIdentities are all refused. Covers both roles, full and resumed sessions, and EKU appropriateness.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216AllowedIdentitiesMatchingMatrix`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L404) | unit/verify | not verified |
| negative | [`TestRFC5216FailClosedWhenIdentityPolicyUnset`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L821) | unit/verify | not verified |
| negative | [`TestRFC5216IdentityIsTakenFromTheSANAndAuthorized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L204) | unit/verify | mutant, verified |
| negative | [`TestRFC5216ResumedSessionReverifiesPeerAndServerIdentity`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L718) | unit/verify | not verified |
| positive | [`TestRFC5216AllowedIdentitiesMatchingMatrix`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L401) | unit/verify | not verified |
| positive | [`TestRFC5216IdentityIsTakenFromTheSANAndAuthorized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L202) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ResumedSessionReverifiesPeerAndServerIdentity`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L715) | unit/verify | not verified |

### [`RFC5216-5.3-3`](#rfc5216-5.3-3)

When performing this comparison, implementations MUST follow the validation rules specified in Section 3.1 of [RFC2818]. (§5.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judged 2026-11-27 independently against RFC 5216 Section 5.3 (rfc/full/rfc5216.txt): "When performing this comparison, implementations MUST follow the validation rules specified in Section 3.1 of [RFC2818]." Verified producing code (identity.go::verifyServerCertificate/serverIdentityMatches/matchSingleLabelWildcard/mostSpecificCommonName, peer.go::startTLSClient, peer_chain.go::verifyConnection) and all 4 tagged tests in rfc5216_identity_test.go. Positive (TestRFC5216ServerIdentityRFC2818Rules): exact ASCII case-insensitive DNS SAN, leftmost single-label wildcard *.example.com, exact IPv4/IPv6 against iPAddress SAN, exact NAI against rfc822Name SAN, and most-specific (last) Subject CN fallback only when no SAN extension exists. Negative (TestRFC5216ServerIdentityRFC2818Rules, TestRFC5216IdentityIsTakenFromTheSANAndAuthorized, TestRFC5216ResumedSessionReverifiesPeerAndServerIdentity, TestRFC5216FailClosedWhenIdentityPolicyUnset): refuses mismatched SAN despite matching CN, multi-label and apex matches against *.example.com, single-label *.com and partial/inner wildcards (v*.example.com, a.*.example.com), IP literal against dNSName or CN, CN when any SAN extension exists (even IP-only), earlier non-most-specific CN, ClientAuth-only EKU on server cert, updated ServerIdentity on a resumed TLS 1.3 session, and empty/wildcard ServerIdentity at startTLSClient. Cleanly isolated across all cases.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5216FailClosedWhenIdentityPolicyUnset`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L823) | unit/verify | not verified |
| negative | [`TestRFC5216IdentityIsTakenFromTheSANAndAuthorized`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L206) | unit/verify | not verified |
| negative | [`TestRFC5216ResumedSessionReverifiesPeerAndServerIdentity`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L720) | unit/verify | not verified |
| negative | [`TestRFC5216ServerIdentityRFC2818Rules`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L592) | unit/verify | mutant, verified |
| positive | [`TestRFC5216ServerIdentityRFC2818Rules`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_identity_test.go#L588) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc5216.txt |
| Source fingerprint | fbadcfb857b6d879 |
| Record | standards/rfc/extraction/rfc5216.json |
| Mapped sentences | 45 |
| Declined as scope | 8 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `1.2` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `2.1` | not stated | 0 | reviewed | not stated |
| `2.1.1` | not stated | 11 | reviewed | not stated |
| `2.1.2` | not stated | 1 | reviewed | not stated |
| `2.1.3` | not stated | 7 | reviewed | not stated |
| `2.1.4` | not stated | 5 | reviewed | not stated |
| `2.1.5` | not stated | 8 | reviewed | not stated |
| `2.2` | not stated | 0 | reviewed | not stated |
| `2.3` | not stated | 0 | reviewed | not stated |
| `2.4` | not stated | 4 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 4 | reviewed | not stated |
| `3.2` | not stated | 4 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `5.1` | not stated | 0 | reviewed | not stated |
| `5.2` | not stated | 5 | reviewed | not stated |
| `5.3` | not stated | 2 | reviewed | not stated |
| `5.4` | not stated | 2 | reviewed | not stated |
| `5.5` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 0 | reviewed | not stated |
| `6.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `2.1.4:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Section 2.1.4 makes privacy optional: "EAP-TLS peer and server implementations MAY support privacy." Ze declined it: internal/core/eap carries no privacy mode, no anonymous-NAI identity path and no empty-certificate-list handling, so every obligation this sentence conditions on supporting or being configured for privacy is out of scope. | In order to avoid disclosing the peer username, an EAP-TLS peer configured for privacy MUST negotiate a TLS ciphersuite supporting confidentiality and MUST provide a client certificate list containing no entries in response to the initial certificate_request from the EAP-TLS server. |
| `2.1.4:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Section 2.1.4 makes privacy optional: "EAP-TLS peer and server implementations MAY support privacy." Ze declined it: internal/core/eap carries no privacy mode, no anonymous-NAI identity path and no empty-certificate-list handling, so every obligation this sentence conditions on supporting or being configured for privacy is out of scope. | An EAP-TLS server supporting privacy MUST NOT treat a certificate list containing no entries as a terminal condition; instead, it MUST bring up the TLS session and then send a hello_request. |
| `2.1.4:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Section 2.1.4 makes privacy optional: "EAP-TLS peer and server implementations MAY support privacy." Ze declined it: internal/core/eap carries no privacy mode, no anonymous-NAI identity path and no empty-certificate-list handling, so every obligation this sentence conditions on supporting or being configured for privacy is out of scope. | An EAP-TLS peer supporting privacy MUST provide a certificate list containing at least one entry in response to the subsequent certificate_request sent by the server. |
| `2.1.4:4` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Section 2.1.4 makes privacy optional: "EAP-TLS peer and server implementations MAY support privacy." Ze declined it: internal/core/eap carries no privacy mode, no anonymous-NAI identity path and no empty-certificate-list handling, so every obligation this sentence conditions on supporting or being configured for privacy is out of scope. | If the EAP-TLS server supporting privacy does not receive a client certificate in response to the subsequent certificate_request, then it MUST abort the session. |
| `2.1.4:5` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | Section 2.1.4 makes privacy optional: "EAP-TLS peer and server implementations MAY support privacy." Ze declined it: internal/core/eap carries no privacy mode, no anonymous-NAI identity path and no empty-certificate-list handling, so every obligation this sentence conditions on supporting or being configured for privacy is out of scope. | EAP-TLS servers supporting privacy MUST request a client certificate, and MUST be able to accept a client certificate offered by the EAP-TLS peer, in order to preserve interoperability with EAP- TLS peers that do not support privacy. |
| `2.1.5:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 2.1.5 restates the L-flag obligation that Section 3.1 states for the Request packet and RFC5216-3-1 already maps. | The L flag is set to indicate the presence of the four-octet TLS Message Length field, and MUST be set for the first fragment of a fragmented TLS message or set of messages. |
| `3.2:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 3.2 repeats the Section 3.1 sentence about octets outside the Length field word for word; RFC5216-3-4 maps it. | Octets outside the range of the Length field should be treated as Data Link Layer padding and MUST be ignored on reception. |
| `3.2:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 3.2 repeats the Section 3.1 L-bit sentence word for word; RFC5216-3-1 maps it. | The L bit (length included) is set to indicate the presence of the four-octet TLS Message Length field, and MUST be set for the first fragment of a fragmented TLS message or set of messages. |

## Superseded

No document obsoletes RFC 5216, so its obligations are stated where they were written.
