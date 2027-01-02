# RFC 9190 - EAP-TLS 1.3: Using the Extensible Authentication Protocol with TLS 1.3

No entry in the public support list. Every requirement listed for RFC 9190, the tests linked to it, and their recorded reviews. This summary is excluded from automatic compliance checks.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 30 | of 53 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 2 | of 53 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 53 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Tests shown to detect a fault | 126 | 126 of 134 tests linked to requirements, 8 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Partial test coverage | 1 | of 53 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 9 | of 53 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 53 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 53 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 11 | of 53 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 53 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 53 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level), not checked | 53 | of 96 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements listed in this summary. This RFC is excluded from automatic checks (backlog), so these requirements are not checked. The counts above show what the summary records. |

The 9 counts marked as a part above are the whole of the 53 mandatory requirements: they add up to 53. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

A color names what the measure MEANS, not how well Ze scores on it. Green is a good outcome at any value, red is a bad one, and neither a population nor a scope count is an outcome, so both take no color. The number under the label is what says how far Ze has got. An outlined card with no colored edge, under Totals, is a total the other cards are counted against, not a measure.

| Card | Tone here | Why that color |
|---|---|---|
| Out of scope | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Tested both ways | ok | green at every value: a test pair is the outcome this gate exists to produce, and the count under the label is what says how far Ze has got |
| One polarity plus reason | ok | green at every value: where no counter-case exists, one polarity IS the complete answer, and a recorded reason is what the gate demands beside it |
| One polarity, unexcused | ok | green at zero, RED above it: one test direction is missing without a recorded reason |
| Partial test coverage | bad | green at zero, RED above it: testing one clause does not verify the whole requirement |
| Declared gap or no test | bad | green at zero, RED above it: a binding obligation that nothing shows Ze meets is owed, whether or not a reason is stated |
| Not applicable | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Met below Ze | neutral | no color: an obligation met below Ze is neither a test Ze wrote nor work Ze owes, and the two green counts above are what says how much Ze's own tests verify |
| Optional feature declined | neutral | no color: an obligation whose condition Ze never meets is neither an achievement nor a failure. The absent FEATURE is disclosed on the RFC's own status row, as an implementation gap a later scope decision can revisit |
| Linux cannot do this | neutral | neutral at every value: an evidenced platform limit is neither test verification nor a scope exemption |
| Tests shown to detect a fault | ok | green at every value: these tests have been shown to detect a deliberate fault. This card counts individual tests separately, so its total cannot be added to the requirement counts above |
| Audit verdicts | warn | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level), not checked | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | No entry in the public support list |
| Automatic checks | Excluded (backlog) |
| Requirements | 96 |
| Mandatory requirements (MUST level), not checked | 53 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 6 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 3 |
| Nightly-only evidence | 0 |
| Test tags | 134 |
| Tests linked to requirements | 134 |
| Recorded audit verdicts | 0 |
| Fault test records | 126 |
| Summary | `standards/rfc/short/rfc9190.md` |
| Requirement table | `standards/rfc/requirements/rfc9190.md` |
| RFC text | `standards/rfc/full/rfc9190.txt` |

## Automatic checks

Excluded from automatic checks (backlog, the requirements have not been extracted from the document yet; this is work owed rather than a decision): EAP-TLS 1.3: Using EAP with TLS 1.3. Summary written 2026-08-01, extraction sign-off walked 2026-09-08 (standards/rfc/extraction/rfc9190.json, 52 sites in 36 sections, register prose, 48 mapped and 4 excluded). It declares 52 MUST-level obligations over 20 sections. It is NOT enrolled because 33 of them are not proven in both polarities: 26 carry no tagged test at all and 7 carry a positive only. Measured 2026-09-08 by counting `RFC requirement: RFC9190-<id> <polarity>` tags under internal/, test/, cmd/ and pkg/ against the gated rows of this checklist. Enrolment demands every gated MUST proven in both polarities or annotated, and annotating is the conformance judgement ai/rules/rfc-compliance.md reserves to the owner; the owner ruling of 2026-08-01 chose to implement the features and enrol with everything proven, so an annotation needs a later ruling of his. The one of 2026-12-30 marks ten rows `{lower-layer}` (`plan/records/ruling-library-and-kernel-decided-rfc-rows.md`), in addition to RFC9190-2.5-2, which carries that annotation and is not one of the ten. WHAT IS BUILT AND PROVEN, all in both polarities. Section 2.3 key derivation: exportEAPTLSKeys (internal/core/eap/eap_tls.go) selects the exporter label EXPORTER_EAP_TLS_Key_Material and the EAP Type octet as context whenever the negotiated version is TLS 1.3, asks for the 128-octet length on every version, and cuts the result into MSK = Key_Material(0, 63) and EMSK = Key_Material(64, 127), and test/interop-ipsec/scenarios/eap-tls13 exercises that path against strongSwan. Section 2.5 protected success indication, both roles: tlsMethod.indicateSuccess (same file) writes the encrypted TLS record carrying application data 0x00 in the round that completes the handshake, and PeerSession.requireSuccessIndication (internal/core/eap/peer_indication.go) refuses the EAP-Success without it; scenario responder-eap-tls13 proves the server half against strongSwan, which logs `missing protected success indication for EAP-TLS with TLS 1.3` when the write is reverted. The peer half is STRICTER than the published RFC, which addresses Section 2.5 only to the server, so no requirement id covers it and its tests carry no RFC requirement tag. Section 2.1.2 and 2.1.3 resumption, both roles: Resumption (internal/core/eap/resumption.go) owns the ticket keys and the client cache per peering, and serverChainCheck.rebuildResumedChains (internal/core/eap/peer_chain.go) rebuilds the chain crypto/tls skips on a resumed handshake so the Section 5.4 check still runs. ALL FIVE Section 5.4 requirements are built as of 2026-09-08: checkChainRevocation (internal/core/eap/revocation.go) walks every certificate on each chain except the trust anchor on both roles (5.4-1), newTLSMethod staples the operator's ocsp-response (5.4-2), checkStapledChainStatus (internal/core/eap/ocsp.go) refuses a CertificateEntry with no valid status while certificate-status-request is set (5.4-3), and startServerCertRecheck (internal/component/ike/engine/postauth_revocation.go) re-checks the chain over https once the Child SA is up, refusing an http responder URL before any connection opens (5.4-4 and 5.4-5). Section 5.10-1 is proven by sixteen tagged units in internal/core/eap/rfc9190_attack_mitigation_test.go over the RFC 7457 Section 2 attacks. THE TWO OBLIGATIONS THAT WERE UNMET IN CODE ARE MET AND PROVEN AS OF 2026-09-08. RFC9190-2.1.9-1, the MUST NOT to set the L bit in an unfragmented message: tlsFragmenter.nextFragment (internal/core/eap/eap_tls.go) is the one producer of outbound EAP-TLS TypeData on both roles, and it now declares a length only where the first fragment is not also the last, so a message that fits in one fragment leaves as a bare flags octet with its TLS data at offset 1. RFC9190-2.1.9-2, the receive half of the same sentence, is proven beside it over tlsFragmenter.reassemble, which takes an unfragmented message with the L bit and without it. RFC9190-1-1, the Section 1 MUST to limit the maximum TLS version to 1.3 unless the administrator enables a later one: newTLSMethod (eap_tls.go) and PeerSession.tlsClientConfig (internal/core/eap/peer.go) each set MaxVersion to tls.VersionTLS13, and ze exposes no leaf that raises that ceiling, so the exception has nothing to switch on. RFC9190-1-1 was added to this checklist by the 2026-09-08 extraction walk, which found the summary had missed it.

## Published support status

No entry in the public support list, so its summary declares `| Support | - |` and docs/features/rfc-status.md carries no row for RFC 9190.

## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 30 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 20 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 3 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 1 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level), not checked** | **53** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (30):** [`RFC9190-1-1`](#rfc9190-1-1), [`RFC9190-2.1-8`](#rfc9190-2.1-8), [`RFC9190-2.1.1-1`](#rfc9190-2.1.1-1), [`RFC9190-2.1.1-2`](#rfc9190-2.1.1-2), [`RFC9190-2.1.2-1`](#rfc9190-2.1.2-1), [`RFC9190-2.1.3-1`](#rfc9190-2.1.3-1), [`RFC9190-2.1.4-1`](#rfc9190-2.1.4-1), [`RFC9190-2.1.4-2`](#rfc9190-2.1.4-2), [`RFC9190-2.1.4-3`](#rfc9190-2.1.4-3), [`RFC9190-2.1.8-1`](#rfc9190-2.1.8-1), [`RFC9190-2.1.8-2`](#rfc9190-2.1.8-2), [`RFC9190-2.1.8-3`](#rfc9190-2.1.8-3), [`RFC9190-2.1.8-4`](#rfc9190-2.1.8-4), [`RFC9190-2.1.9-1`](#rfc9190-2.1.9-1), [`RFC9190-2.1.9-2`](#rfc9190-2.1.9-2), [`RFC9190-2.3-2`](#rfc9190-2.3-2), [`RFC9190-2.3-3`](#rfc9190-2.3-3), [`RFC9190-2.4-1`](#rfc9190-2.4-1), [`RFC9190-2.5-1`](#rfc9190-2.5-1), [`RFC9190-5.4-1`](#rfc9190-5.4-1), [`RFC9190-5.4-2`](#rfc9190-5.4-2), [`RFC9190-5.4-3`](#rfc9190-5.4-3), [`RFC9190-5.4-4`](#rfc9190-5.4-4), [`RFC9190-5.4-5`](#rfc9190-5.4-5), [`RFC9190-5.7-1`](#rfc9190-5.7-1), [`RFC9190-5.7-2`](#rfc9190-5.7-2), [`RFC9190-5.7-3`](#rfc9190-5.7-3), [`RFC9190-5.7-4`](#rfc9190-5.7-4), [`RFC9190-5.7-5`](#rfc9190-5.7-5), [`RFC9190-5.7-6`](#rfc9190-5.7-6)

**Annotated (including scoped evidence) (20):** [`RFC9190-2.1-2`](#rfc9190-2.1-2), [`RFC9190-2.1-3`](#rfc9190-2.1-3), [`RFC9190-2.1-4`](#rfc9190-2.1-4), [`RFC9190-2.1-5`](#rfc9190-2.1-5), [`RFC9190-2.1-6`](#rfc9190-2.1-6), [`RFC9190-2.1-7`](#rfc9190-2.1-7), [`RFC9190-2.1.2-2`](#rfc9190-2.1.2-2), [`RFC9190-2.1.2-3`](#rfc9190-2.1.2-3), [`RFC9190-2.1.2-4`](#rfc9190-2.1.2-4), [`RFC9190-2.1.3-2`](#rfc9190-2.1.3-2), [`RFC9190-2.3-1`](#rfc9190-2.3-1), [`RFC9190-2.3-4`](#rfc9190-2.3-4), [`RFC9190-2.4-2`](#rfc9190-2.4-2), [`RFC9190-2.5-2`](#rfc9190-2.5-2), [`RFC9190-5.6-1`](#rfc9190-5.6-1), [`RFC9190-5.6-2`](#rfc9190-5.6-2), [`RFC9190-5.8-1`](#rfc9190-5.8-1), [`RFC9190-5.8-2`](#rfc9190-5.8-2), [`RFC9190-5.8-3`](#rfc9190-5.8-3), [`RFC9190-5.10-1`](#rfc9190-5.10-1)

**No test and no annotation (3):** [`RFC9190-2.2-1`](#rfc9190-2.2-1), [`RFC9190-5.6-3`](#rfc9190-5.6-3), [`RFC9190-5.6-4`](#rfc9190-5.6-4)

**Partial test coverage (subset of annotated; zero whole-requirement credit) (1):** [`RFC9190-2.3-1`](#rfc9190-2.3-1)

## Figures

- **MUST bar**: Ze verified 32, OS verified 11, Not assessed 3, Not built 7
- **Overview bar**: Ze MUST verified 32, OS verified 11, SHOULD verified 2, Not assessed 44, Not built 7

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 53 |
| MUST rows kept (the MUST bar) | 53 |
| Ze verified | 32 |
| OS verified | 11 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 3 |
| Not built | 7 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 43 |
| SHOULD verified | 2 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 41 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc9190.json](../../../../../data/rfc/rfc9190.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC9190-1-1` | Therefore, implementations MUST limit the maximum TLS version they use to 1.3, unless later versions are explicitly enabled by the administrator. (§1) | MUST | 1 | **positive:** `unit/verify` [`TestEAPTLSCapsBothRolesAtTLS13`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_version_cap_test.go#L52). **negative:** `unit/verify` [`TestEAPTLSVersionCapLeavesTLS12Reachable`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_version_cap_test.go#L111) |
| `RFC9190-2.1-2` | * Early Data MUST NOT be used in EAP-TLS. (§2.1) | MUST NOT | 2.1 | **positive:** `unit/verify` [`TestEAPTLS13PeerClientHelloOffersNoEarlyDataOrPostHandshakeAuth`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L154). **negative:** `unit/verify` [`TestEAPTLS13AuthenticatorRefusesAClientHelloOfferingEarlyData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L430). **{lower-layer}:** Go's TLS library, go:crypto/tls; internal/core/eap/peer.go::PeerSession.tlsClientConfig and internal/core/eap/eap_tls.go::newTLSMethod build the tls.Config instances over stream transport without QUIC, so Go crypto/tls never emits ClientHello early_data on the peer while the server refusal of ClientHello early_data is covered by TestEAPTLS13AuthenticatorRefusesAClientHelloOfferingEarlyData; internal/core/eap/rfc9190_handshake_rules_test.go::TestEAPTLS13PeerClientHelloOffersNoEarlyDataOrPostHandshakeAuth reads the peer ClientHello directly. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC9190-2.1-3` | EAP-TLS servers MUST NOT send an early_data extension (§2.1) | MUST NOT | 2.1 | **positive:** `unit/verify` [`TestEAPTLS13AuthenticatorConfigSendsNoEarlyDataOrPostHandshakeRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L317). **negative:** no negative test. **{lower-layer}:** Go's TLS library, go:crypto/tls; internal/core/eap/eap_tls.go::newTLSMethod builds the tls.Config over EAP-TLS stream transport, and Go crypto/tls writes early_data into EncryptedExtensions only on QUIC connections; internal/core/eap/rfc9190_tls_layer_test.go::TestEAPTLS13AuthenticatorConfigSendsNoEarlyDataOrPostHandshakeRequest verifies the server EncryptedExtensions contains no early_data. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC9190-2.1-4` | clients MUST NOT send an EndOfEarlyData message (§2.1) | MUST NOT | 2.1 | **positive:** `unit/verify` [`TestEAPTLS13PeerClientHelloOffersNoEarlyDataOrPostHandshakeAuth`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L158). **negative:** no negative test. **{lower-layer}:** Go's TLS library, go:crypto/tls; internal/core/eap/peer.go::PeerSession.tlsClientConfig builds the peer tls.Config over stream transport with no QUIC or early data, so Go crypto/tls never sends EndOfEarlyData; internal/core/eap/rfc9190_handshake_rules_test.go::TestEAPTLS13PeerClientHelloOffersNoEarlyDataOrPostHandshakeAuth verifies the peer ClientHello and handshake messages directly. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC9190-2.1-5` | Post-handshake authentication MUST NOT be used in EAP-TLS (§2.1) | MUST NOT | 2.1 | **positive:** `unit/verify` [`TestEAPTLS13AuthenticatorConfigSendsNoEarlyDataOrPostHandshakeRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L321). **negative:** no negative test. **{single-polarity}:** Go crypto/tls performs this: it has no post-handshake authentication in either role, so no input to ze yields the exchange a negative would need; the positive asserts the in-handshake client-certificate demand internal/core/eap/eap_tls.go::newTLSMethod installs and decrypts the records after the server Finished; owner decision 2026-10-11, "Test Ze's TLS config + name Go TLS" |
| `RFC9190-2.1-6` | Clients MUST NOT send a "post_handshake_auth" extension (§2.1) | MUST NOT | 2.1 | **positive:** `unit/verify` [`TestEAPTLS13PeerClientHelloOffersNoEarlyDataOrPostHandshakeAuth`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L163). **negative:** no negative test. **{lower-layer}:** Go's TLS library, go:crypto/tls; internal/core/eap/peer.go::PeerSession.tlsClientConfig builds the peer tls.Config without any post-handshake auth toggle because Go crypto/tls client has no post_handshake_auth extension to emit; internal/core/eap/rfc9190_handshake_rules_test.go::TestEAPTLS13PeerClientHelloOffersNoEarlyDataOrPostHandshakeAuth inspects the ClientHello directly. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC9190-2.1-7` | Servers MUST NOT request post-handshake client authentication (§2.1) | MUST NOT | 2.1 | **positive:** `unit/verify` [`TestEAPTLS13AuthenticatorConfigSendsNoEarlyDataOrPostHandshakeRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L326). **negative:** no negative test. **{single-polarity}:** Go crypto/tls performs this: its server has no post-handshake CertificateRequest, so no input to the authenticator built by internal/core/eap/eap_tls.go::newTLSMethod yields one for a negative; the positive decrypts every record after the server Finished; owner decision 2026-10-11, "Test Ze's TLS config + name Go TLS" |
| `RFC9190-2.1-8` | When EAP-TLS is used with TLS version 1.3, the formatting and processing of the TLS handshake SHALL be done as specified in version 1.3 of TLS. (§2.1) | SHALL | 2.1 | **positive:** `unit/verify` [`TestEAPTLS13EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L316). **negative:** `unit/verify` [`TestEAPTLS12EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L354) |
| `RFC9190-2.1.1-1` | The EAP-TLS server MUST authenticate with a certificate (§2.1.1) | MUST | 2.1.1 | **positive:** `unit/verify` [`TestEAPTLS13AuthenticatorAuthenticatesWithItsCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L215). **negative:** `unit/verify` [`TestEAPTLSAuthenticatorWithoutACertificateIsRefused`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L241) |
| `RFC9190-2.1.1-2` | Pre-Shared Key (PSK) authentication SHALL NOT be used except for resumption. (§2.1.1) | SHALL NOT | 2.1.1 | **positive:** `unit/verify` [`TestEAPTLS13PSKIsUsedToResumeATicketTheAuthenticatorIssued`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L612). **negative:** `unit/verify` [`TestEAPTLS13PSKTheAuthenticatorDidNotIssueIsNotUsed`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L642) |
| `RFC9190-2.1.2-1` | To enable resumption when using EAP-TLS with TLS 1.3, the EAP-TLS server MUST send one or more post-handshake NewSessionTicket messages (each associated with a PSK, a PSK identity, a ticket lifetime, and other parameters) in the initial authentication. (§2.1.2) | MUST | 2.1.2 | **positive:** `unit/verify` [`TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L106). **negative:** `unit/verify` [`TestEAPTLS13IssuesNoTicketToAClientThatOffersNoPSKMode`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L60). **negative:** `unit/verify` [`TestEAPTLS13ResumptionOffRunsAFullHandshakeAndStillIssuesATicket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L356) |
| `RFC9190-2.1.2-2` | Note that TLS 1.3 [RFC8446] limits the ticket lifetime to a maximum of 604800 seconds (7 days) and EAP-TLS servers MUST respect this upper limit when issuing tickets. (§2.1.2) | MUST | 2.1.2 | **positive:** `unit/verify` [`TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L111). **negative:** no negative test. **{lower-layer}:** Go's TLS library, go:crypto/tls; internal/core/eap/resumption.go::Resumption.TicketKeys supplies [32]byte session ticket encryption keys to internal/core/eap/eap_tls.go::newTLSMethod, and Go crypto/tls Conn.sendSessionTicket fixes the advertised ticket lifetime at maxSessionTicketLifetime (7 days) with no configurable lifetime knob; internal/core/eap/rfc9190_resumption_test.go::TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems verifies the issued ticket lifetime directly. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC9190-2.1.2-3` | The NewSessionTicket message MUST NOT include an "early_data" extension (§2.1.2) | MUST NOT | 2.1.2 | **positive:** `unit/verify` [`TestEAPTLS13AuthenticatorConfigSendsNoEarlyDataOrPostHandshakeRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L330). **positive:** `unit/verify` [`TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L118). **negative:** no negative test. **{lower-layer}:** Go's TLS library, go:crypto/tls; internal/core/eap/resumption.go::Resumption.TicketKeys and internal/core/eap/eap_tls.go::newTLSMethod run the authenticator over stream transport, and Go crypto/tls omits early_data from NewSessionTicket outside QUIC; TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems and TestEAPTLS13AuthenticatorConfigSendsNoEarlyDataOrPostHandshakeRequest inspect the issued tickets directly. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC9190-2.1.2-4` | If the "early_data" extension is received, then it MUST be ignored (§2.1.2) | MUST | 2.1.2 | **positive:** `unit/verify` [`TestEAPTLS13PeerOffersNoEarlyDataFromATicketThatPermitsIt`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L459). **negative:** no negative test. **{lower-layer}:** Go's TLS library, go:crypto/tls; internal/core/eap/peer.go::PeerSession.tlsClientConfig builds the peer tls.Config over EAP-TLS stream transport, and Go crypto/tls ignores ticket early_data outside QUIC and never offers 0-RTT; internal/core/eap/rfc9190_tls_layer_test.go::TestEAPTLS13PeerOffersNoEarlyDataFromATicketThatPermitsIt verifies the peer behavior directly. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC9190-2.1.3-1` | When EAP-TLS is used with TLS version 1.3, EAP-TLS SHALL use a resumption mechanism compatible with version 1.3 of TLS. (§2.1.3) | SHALL | 2.1.3 | **positive:** `unit/verify` [`TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L122). **negative:** `unit/verify` [`TestEAPTLS13ResumptionOffRunsAFullHandshakeAndStillIssuesATicket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L361) |
| `RFC9190-2.1.3-2` | The "psk_dh_ke" key exchange mode MUST be used for resumption unless the deployment has a local requirement to allow configuration of other mechanisms (§2.1.3) | MUST | 2.1.3 | **positive:** `unit/verify` [`TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L126). **positive:** `unit/verify` [`TestEAPTLS13PeerClientHelloOffersNoEarlyDataOrPostHandshakeAuth`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L167). **negative:** `unit/verify` [`TestEAPTLS13IssuesNoTicketToAClientThatOffersNoPSKMode`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L66). **{lower-layer}:** Go's TLS library, go:crypto/tls; internal/core/eap/peer.go::PeerSession.tlsClientConfig and internal/core/eap/eap_tls.go::newTLSMethod configure TLS 1.3 resumption on Go crypto/tls, which emits psk_dhe_ke in ClientHello psk_key_exchange_modes and refuses to issue NewSessionTicket when a client offers only psk_ke, while TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems also verifies Ze's redeemTLS13Only guard directly. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC9190-2.1.4-1` | If the EAP-TLS peer authenticates successfully, the EAP-TLS server MUST send an EAP-Request packet with EAP-Type=EAP-TLS containing TLS records conforming to the version of TLS used (§2.1.4) | MUST | 2.1.4 | **positive:** `unit/verify` [`TestEAPTLS13EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L304). **negative:** `unit/verify` [`TestEAPTLS12EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L344) |
| `RFC9190-2.1.4-2` | If the EAP-TLS server authenticates successfully, the EAP-TLS peer MUST send an EAP-Response message with EAP-Type=EAP-TLS containing TLS records conforming to the version of TLS used (§2.1.4) | MUST | 2.1.4 | **positive:** `unit/verify` [`TestEAPTLS13EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L310). **negative:** `unit/verify` [`TestEAPTLS12EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L350) |
| `RFC9190-2.1.4-3` | Whenever an implementation encounters a fatal error condition, it MUST send an appropriate TLS Error alert (§2.1.4) | MUST | 2.1.4 | **positive:** `unit/verify` [`TestEAPTLS13FatalErrorSendsATLSAlert`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L386). **negative:** `unit/verify` [`TestEAPTLS13CompletedExchangeCarriesNoAlert`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L465) |
| `RFC9190-2.1.8-1` | EAP-TLS peer and server implementations supporting TLS 1.3 MUST support anonymous Network Access Identifiers (§2.1.8) | MUST | 2.1.8 | **positive:** `unit/verify` [`TestEAPTLS13AuthenticatorAcceptsAnAnonymousNAI`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L259). **negative:** `unit/verify` [`TestEAPTLS13AuthenticatorRefusesAnAnonymousPeerWithARevokedCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cached_authorization_test.go#L24) |
| `RFC9190-2.1.8-2` | A client supporting TLS 1.3 MUST NOT send its username (or any other permanent identifiers) in cleartext in the Identity Response (or any message used instead of the Identity Response). (§2.1.8) | MUST NOT | 2.1.8 | **positive:** `unit/verify` [`TestEAPTLS13PeerSendsAnAnonymousNAIAndKeepsTheRealm`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L70). **positive:** `unit/verify` [`TestEAPTLSPeerDropsTheUsernameTheCertificateCarries`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cert_nai_test.go#L375). **negative:** `unit/verify` [`TestEAPMSCHAPv2PeerSendsItsConfiguredIdentity`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L237) |
| `RFC9190-2.1.8-3` | Note that the NAI MUST be a UTF-8 string as defined by the grammar in Section 2.2 of [RFC7542]. (§2.1.8) | MUST | 2.1.8 | **positive:** `unit/verify` [`TestEAPTLSPeerAnonymizesEveryConfiguredIdentity`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L131). **negative:** `unit/verify` [`TestNAIGrammarMatchesRFC7542Section22`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L182) |
| `RFC9190-2.1.8-4` | When EAP-TLS is used with TLS version 1.3, the EAP-TLS peer and EAP-TLS server SHALL follow the processing specified by version 1.3 of TLS. (§2.1.8) | SHALL | 2.1.8 | **positive:** `unit/verify` [`TestEAPTLS13AuthenticatorTreatsAnEmptyCertificateListAsTerminal`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L362). **negative:** `unit/verify` [`TestEAPTLS13PeerHoldingACertificateSendsIt`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L518) |
| `RFC9190-2.1.9-1` | Implementations MUST NOT set the L bit in unfragmented messages (§2.1.9) | MUST NOT | 2.1.9 | **positive:** `unit/verify` [`TestEAPTLSKeepsTheLengthBitOnAFragmentedMessage`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_fragmentation_test.go#L147). **negative:** `unit/verify` [`TestEAPTLSSetsNoLengthBitOnAnUnfragmentedMessage`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_fragmentation_test.go#L73) |
| `RFC9190-2.1.9-2` | they MUST accept unfragmented messages with and without the L bit set (§2.1.9) | MUST | 2.1.9 | **positive:** `unit/verify` [`TestEAPTLSAcceptsAnUnfragmentedMessageWithAndWithoutTheLengthBit`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_fragmentation_test.go#L204). **negative:** `unit/verify` [`TestEAPTLSRefusesAnUnfragmentedMessageThatContradictsItself`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_fragmentation_test.go#L246) |
| `RFC9190-2.2-1` | Unauthenticated information MUST NOT be used for accounting purposes or to give authorization (§2.2) | MUST NOT | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.3-1` | When EAP-TLS is used with TLS version 1.3, the Key_Material and Method-Id SHALL be derived from the exporter_secret using the TLS exporter interface [RFC5705] (for TLS 1.3, this is defined in Section 7.5 of [RFC8446]). (§2.3) | SHALL | 2.3 | **positive:** `unit/verify` [`TestRFC9190MSKIsTheExportUnderTheRFCLabel`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_msk_label_test.go#L160). **negative:** `unit/verify` [`TestRFC9190MSKIsNotThePreTLS13Derivation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_msk_label_test.go#L210). **{partial}:** tested "Key_Material"; gap "Method-Id"; Ze derives Key_Material from the TLS exporter and cuts the MSK and EMSK from it, while no non-test code exports EXPORTER_EAP_TLS_Method-Id, so the Method-Id half is the gap RFC9190-2.3-4 records at internal/core/eap/eap_tls.go::exportEAPTLSKeys. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. not reviewed: no reviewer has checked whether these tests enforce the requirement |
| `RFC9190-2.3-2` | Note that the key derivation MUST use the length values given above. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC9190KeyMaterialIsOneFullLengthExport`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L555). **negative:** `unit/verify` [`TestRFC9190KeysAreNotAShorterExport`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L583) |
| `RFC9190-2.3-3` | If an implementation intends to use only a part of the output of the TLS-Exporter function, then it MUST ask for the full output and then only use the desired part. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC9190KeyMaterialIsOneFullLengthExport`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L560). **negative:** `unit/verify` [`TestRFC9190KeysAreNotAShorterExport`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L587) |
| `RFC9190-2.3-4` | Method-Id = TLS-Exporter("EXPORTER_EAP_TLS_Method-Id", Type, 64) Session-Id = Type \|\| Method-Id (§2.3) | SHALL | 2.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** split 2026-10-11 from RFC9190-2.3-1, whose SHALL names Key_Material and Method-Id together; Ze derives only Key_Material (internal/core/eap/eap_tls.go::exportEAPTLSKeys), and no non-test code exports EXPORTER_EAP_TLS_Method-Id or builds a Session-Id; implementing it needs the owner's scope |
| `RFC9190-2.4-1` | When EAP-TLS is used with TLS version 1.3, the EAP-TLS peers and EAP- TLS servers MUST comply with the compliance requirements (mandatory- to-implement cipher suites, signature algorithms, key exchange algorithms, extensions, etc.) defined in Section 9 of [RFC8446]. (§2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestEAPTLS13BothRolesMeetTheRFC8446MandatoryToImplementSet`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cipher_suites_test.go#L203). **negative:** `unit/verify` [`TestEAPTLS13AuthenticatorAbortsAClientHelloWithoutSignatureAlgorithms`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cipher_suites_test.go#L248) |
| `RFC9190-2.4-2` | In EAP-TLS with TLS 1.3, only cipher suites with confidentiality SHALL be supported (§2.4) | SHALL | 2.4 | **positive:** `unit/verify` [`TestEAPTLS13PeerOffersOnlySuitesWithConfidentiality`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cipher_suites_test.go#L50). **negative:** `unit/verify` [`TestEAPTLSAuthenticatorRefusesSuitesWithoutConfidentiality`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cipher_suites_test.go#L109). **{lower-layer}:** Go's TLS library, go:crypto/tls; internal/core/eap/peer.go::PeerSession.tlsClientConfig builds the peer tls.Config on Go crypto/tls, which unconditionally advertises its confidential TLS 1.3 cipher suites with no null-encryption suite available while authenticator-side enforcement is covered by TestEAPTLSAuthenticatorRefusesSuitesWithoutConfidentiality; internal/core/eap/rfc9190_cipher_suites_test.go::TestEAPTLS13PeerOffersOnlySuitesWithConfidentiality reads the ClientHello cipher suites directly. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC9190-2.5-1` | To provide a protected success result indication and to decrease the uncertainty for the EAP-TLS peer, the following procedure MUST be followed: When an EAP-TLS server has successfully processed the TLS client Finished and sent its last handshake message (Finished or a post- handshake message), it sends an encrypted TLS record with application data 0x00. The encrypted TLS record with application data 0x00 is a protected success result indication, as defined in [RFC3748]. After sending an EAP-Request that contains the protected success result indication, the EAP-TLS server must not send any more EAP-Requests and may only send an EAP-Success. (§2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestEAPTLS13ResumedExchangeStillSendsTheSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L398). **positive:** `unit/verify` [`TestEAPTLS13SendsProtectedSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_test.go#L156). **negative:** `unit/verify` [`TestEAPTLS12SendsNoProtectedSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_test.go#L310). **negative:** `unit/verify` [`TestEAPTLS13RefusedClientGetsNoSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_test.go#L265). **positive:** `interop/nightly` [`checkResponderEAPTLS13`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L602). **negative:** `interop/nightly` [`checkResponderEAPTLS13`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L608) |
| `RFC9190-2.5-2` | The EAP-TLS server MUST NOT send an encrypted TLS record with application data 0x00 before it has successfully processed the client Finished and sent its last handshake message (§2.5) | MUST NOT | 2.5 | **positive:** `unit/verify` [`TestEAPTLS13SendsProtectedSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_test.go#L164). **negative:** `unit/verify` [`TestEAPTLS13RefusedClientGetsNoSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_test.go#L257). **{lower-layer}:** Go crypto/tls server connection (Conn.Write in conn.go sends nothing until the handshake is complete, which a TLS 1.3 server records only after readClientFinished, and refuses after a failed handshake), go:crypto/tls; internal/core/eap/eap_tls.go::indicateSuccess writes the indication only through Conn.Write, and ze's own handshaked flag only keeps that call from blocking on a handshake still running, so no value ze writes decides when the record can leave |
| `RFC9190-5.4-1` | When EAP-TLS is used with TLS 1.3, the revocation status of all the certificates in the certificate chains MUST be checked (except the trust anchor). (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestEAPTLS13ExceptsTheTrustAnchorFromRevocation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L266). **positive:** `unit/verify` [`TestEAPTLS13RefusesARevokedClientCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L53). **positive:** `unit/verify` [`TestEAPTLS13RefusesARevokedIntermediate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L163). **positive:** `unit/verify` [`TestEAPTLS13RefusesARevokedServerCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L129). **positive:** `unit/verify` [`TestEAPTLS13RefusesAStaleRevocationList`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L237). **positive:** `unit/verify` [`TestEAPTLS13RefusesAnUncheckableChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L208). **negative:** `unit/verify` [`TestEAPTLS12CompletesWithNoRevocationList`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L325). **negative:** `unit/verify` [`TestEAPTLS13CompletesWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L299). **negative:** `unit/verify` [`TestEAPTLS13ResumptionStillNeedsARevocationSource`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L221). **positive:** `interop/nightly` [`checkResponderEAPTLS13RevokedClient`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L645) |
| `RFC9190-5.4-2` | EAP-TLS servers supporting TLS 1.3 MUST implement Certificate Status Requests (OCSP stapling) as specified in [RFC6066] and Section 4.4.2.1 of [RFC8446]. (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestEAPTLS13StaplesTheConfiguredOCSPResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L163). **negative:** `unit/verify` [`TestEAPTLS13StaplesNothingWhenTheCertificateCarriesNoResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L198) |
| `RFC9190-5.4-3` | When an EAP-TLS peer uses Certificate Status Requests to check the revocation status of the EAP-TLS server's certificate chain, it MUST treat a CertificateEntry (but not the trust anchor) without a valid CertificateStatus extension as invalid and abort the handshake with an appropriate alert. (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestCertificateStatusRefusesAResponseAboutAnotherCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L502). **positive:** `unit/verify` [`TestCertificateStatusRefusesAResponseDatedAhead`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L481). **positive:** `unit/verify` [`TestCertificateStatusRefusesAnExpiredResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L460). **positive:** `unit/verify` [`TestCertificateStatusRefusesAnUndelegatedResponder`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L540). **positive:** `unit/verify` [`TestCertificateStatusRefusesAnUnknownStatus`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L520). **positive:** `unit/verify` [`TestEAPTLS13PeerRefusesARevokedStapledStatus`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L282). **positive:** `unit/verify` [`TestEAPTLS13PeerRefusesAnAuthenticatorThatStaplesNothing`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L221). **positive:** `unit/verify` [`TestEAPTLS13PeerRefusesAnIntermediateItCannotReadTheStatusOf`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L334). **positive:** `unit/verify` [`TestStapledChainStatusRefusesAnEmptyChainSet`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L596). **negative:** `unit/verify` [`TestCertificateStatusAcceptsADelegatedResponder`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L562). **negative:** `unit/verify` [`TestEAPTLS13PeerCompletesWithAValidStapledStatus`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L252). **negative:** `unit/verify` [`TestEAPTLS13PeerWithoutTheStatusLeafAcceptsAnAuthenticatorThatStaplesNothing`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L312). **negative:** `unit/verify` [`TestStapledChainStatusExceptsTheTrustAnchor`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L581) |
| `RFC9190-5.4-4` | EAP-TLS peer implementations MUST also support checking for certificate revocation after authentication completes and network connectivity is available (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestEAPTLS13PeerKeepsTheChainItAcceptedForTheLaterCheck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L377). **positive:** `unit/verify` [`TestPostAuthenticationCheckClosesTheSAWhenTheResponderReportsRevoked`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L250). **negative:** `unit/verify` [`TestPostAuthenticationCheckLeavesTheSAUpWhenTheResponderReportsGood`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L280) |
| `RFC9190-5.4-5` | An EAP peer MUST use a secure transport to verify the revocation status of the server certificate (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestPostAuthenticationCheckRefusesAnInsecureResponderURL`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L325). **negative:** `unit/verify` [`TestPostAuthenticationCheckReadsAnHTTPSResponder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L350) |
| `RFC9190-5.6-1` | When peer authentication is not used, EAP-TLS server implementations MUST take care to limit network access appropriately for unauthenticated peers (§5.6) | MUST | 5.6 | **positive:** no positive test. **negative:** no negative test. **{gap}:** RFC 9190 Section 5.6 binds the server only when peer authentication is not used. ze always requires a client certificate: internal/core/eap/eap_tls.go::newTLSMethod sets ClientAuth to RequireAndVerifyClientCert, or to RequireAnyClientCert with clientChainVerifier verifying the chain when intermediates are configured, and the operator has no leaf that lowers it. Classifying this conditional obligation is the owner's, and no decision is recorded, so it stays a gap |
| `RFC9190-5.6-2` | implementations MUST use resumption with caution to ensure that a resumed session is not granted more privilege than was intended for the original session (§5.6) | MUST | 5.6 | **positive:** no positive test. **negative:** no negative test. **{gap}:** RFC 9190 Section 5.6 binds the server only when peer authentication is not used. ze always requires a client certificate: internal/core/eap/eap_tls.go::newTLSMethod sets ClientAuth to RequireAndVerifyClientCert, or to RequireAnyClientCert with clientChainVerifier verifying the chain when intermediates are configured, and the operator has no leaf that lowers it. Classifying this conditional obligation is the owner's, and no decision is recorded, so it stays a gap; resumption authorization itself is held by RFC9190-5.7-1 and RFC9190-5.7-2 |
| `RFC9190-5.6-3` | Authorization and accounting MUST be based on authenticated information such as information in the certificate or the PSK identity and cached data provisioned for resumption as described in Section 5.7. (§5.6) | MUST | 5.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.6-4` | Note that the requirements for Network Access Identifiers (NAIs) specified in Section 4 of [RFC7542] still apply and MUST be followed. (§5.6) | MUST | 5.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.7-1` | Authorization during resumption MUST be based on such cached data. (§5.7) | MUST | 5.7 | **positive:** `unit/verify` [`TestEAPTLS13ResumptionRefusesARevokedAuthenticatorChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L194). **positive:** `unit/verify` [`TestEAPTLS13ResumptionRefusesARevokedClientChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L236). **negative:** `unit/verify` [`TestEAPTLS13CompletesAResumptionWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L287). **negative:** `unit/verify` [`TestEAPTLS13TicketIsNotRedeemableUnderAnotherPeeringsKey`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L96) |
| `RFC9190-5.7-2` | Any security policies for authorization MUST be followed also for resumption (§5.7) | MUST | 5.7 | **positive:** `unit/verify` [`TestEAPTLS13PeerRefusesAResumptionItCannotRebuildAChainFor`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L258). **positive:** `unit/verify` [`TestEAPTLS13ResumptionRefusesARevokedAuthenticatorChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L184). **negative:** `unit/verify` [`TestEAPTLS13CompletesAResumptionWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L280). **negative:** `unit/verify` [`TestEAPTLS13RefusesAResumptionAgainstAReplacedTrustAnchor`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L188) |
| `RFC9190-5.7-3` | The EAP-TLS server or EAP client MUST cache data during the initial full handshake sufficient to allow authorization decisions to be made during resumption (§5.7) | MUST | 5.7 | **positive:** `unit/verify` [`TestEAPTLS13ResumptionRefusesARevokedClientChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L241). **negative:** `unit/verify` [`TestEAPTLS13ResumptionAuthorizesOnTheCachedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cached_authorization_test.go#L54) |
| `RFC9190-5.7-4` | If cached data cannot be retrieved securely, resumption MUST NOT be done (§5.7) | MUST NOT | 5.7 | **positive:** `unit/verify` [`TestEAPTLS13TicketIsNotRedeemableUnderAnotherPeeringsKey`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L101). **negative:** `unit/verify` [`TestEAPTLS13CompletesAResumptionWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L293) |
| `RFC9190-5.7-5` | As suggested in [RFC8446], EAP-TLS peers MUST NOT store resumption PSKs or tickets (and associated cached data) for longer than 604800 seconds (7 days) regardless of the PSK or ticket lifetime. (§5.7) | MUST NOT | 5.7 | **positive:** `unit/verify` [`TestEAPTLSPeerDropsAStoredTicketAtTheSection57Ceiling`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L314). **negative:** `unit/verify` [`TestEAPTLS13RefusesATicketPastTheSection57Lifetime`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L131). **negative:** `unit/verify` [`TestEAPTLSPeerDropsAStoredTicketAtTheSection57Ceiling`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L319) |
| `RFC9190-5.7-6` | If any authorization, accounting, or policy decisions were made with information that has changed between the initial full handshake and resumption, and if change may lead to a different decision, such decisions MUST be reevaluated. (§5.7) | MUST | 5.7 | **positive:** `unit/verify` [`TestEAPTLS13RefusesAResumptionWhoseCachedCertificateExpired`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L155). **positive:** `unit/verify` [`TestEAPTLS13ResumptionRefusesARevokedAuthenticatorChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L189). **negative:** `unit/verify` [`TestEAPTLS13CompletesAResumptionWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L284) |
| `RFC9190-5.8-1` | If anonymous NAIs are not used, the privacy-friendly identifiers need to be generated with care. The identities MUST be generated in a cryptographically secure way so that it is computationally infeasible for an attacker to differentiate two identities belonging to the same user from two identities belonging to different users in the same realm. (§5.8) | MUST | 5.8 | **positive:** no positive test. **negative:** no negative test. **{gap}:** RFC 9190 Section 5.8 binds the peer only if anonymous NAIs are not used. ze always sends one: internal/core/eap/nai.go::anonymousNAI answers @realm, or the fixed username anonymous when the identity carries no valid realm. Classifying this conditional obligation is the owner's, and no decision is recorded, so it stays a gap |
| `RFC9190-5.8-2` | Note that the privacy-friendly usernames also MUST NOT include substrings that can be used to relate the identity to a specific user. (§5.8) | MUST NOT | 5.8 | **positive:** no positive test. **negative:** no negative test. **{gap}:** RFC 9190 Section 5.8 binds the peer only if anonymous NAIs are not used. ze always sends one: internal/core/eap/nai.go::anonymousNAI answers @realm, or the fixed username anonymous when the identity carries no valid realm. Classifying this conditional obligation is the owner's, and no decision is recorded, so it stays a gap |
| `RFC9190-5.8-3` | Similarly, privacy-friendly usernames MUST NOT be formed by a fixed mapping that stays the same across multiple different authentications. (§5.8) | MUST NOT | 5.8 | **positive:** no positive test. **negative:** no negative test. **{gap}:** RFC 9190 Section 5.8 binds the peer only if anonymous NAIs are not used. ze always sends one: internal/core/eap/nai.go::anonymousNAI answers @realm, or the fixed username anonymous when the identity carries no valid realm. Classifying this conditional obligation is the owner's, and no decision is recorded, so it stays a gap |
| `RFC9190-5.10-1` | EAP-TLS implementations MUST mitigate known attacks (§5.10) | MUST | 5.10 | **positive:** `unit/verify` [`TestRFC9190MitigationCarriesNoServerName`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L862). **positive:** `unit/verify` [`TestRFC9190MitigationNegotiatesAnAEADSuite`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L681). **positive:** `unit/verify` [`TestRFC9190MitigationNegotiatesEphemeralKeyExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L617). **positive:** `unit/verify` [`TestRFC9190MitigationNegotiatesTLS12OrAbove`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L433). **positive:** `unit/verify` [`TestRFC9190MitigationOffersExtendedMasterSecret`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L553). **positive:** `unit/verify` [`TestRFC9190MitigationOffersOnlyNullCompression`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L745). **positive:** `unit/verify` [`TestRFC9190MitigationOffersSecureRenegotiationInfo`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L575). **positive:** `unit/verify` [`TestRFC9190MitigationUsesANamedGroup`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L798). **negative:** `unit/verify` [`TestRFC9190MitigationDropsBytesPipelinedBehindTheStart`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L954). **negative:** `unit/verify` [`TestRFC9190MitigationOffersNoFiniteFieldDHGroup`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L832). **negative:** `unit/verify` [`TestRFC9190MitigationOffersNoPostHandshakeAuthentication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L596). **negative:** `unit/verify` [`TestRFC9190MitigationOffersNoRC4Suite`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L716). **negative:** `unit/verify` [`TestRFC9190MitigationOffersNoStaticRSAKeyExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L659). **negative:** `unit/verify` [`TestRFC9190MitigationRefusesACompressingClientHello`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L769). **negative:** `unit/verify` [`TestRFC9190MitigationRefusesAMethodDowngrade`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L900). **negative:** `unit/verify` [`TestRFC9190MitigationRefusesTLS11`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L476). **{lower-layer}:** Go's TLS library, go:crypto/tls; internal/core/eap/peer.go::PeerSession.startTLSClient and internal/core/eap/eap_tls.go::newTLSMethod drive the TLS 1.2/1.3 handshakes through Go crypto/tls, which enforces extended_master_secret, renegotiation_info, null-only compression, named ECDHE groups, and no post-handshake auth with no Ze knobs while Ze-enforced version/suite/method-downgrade mitigations keep their mutant records in internal/core/eap/rfc9190_attack_mitigation_test.go. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC9190-2.1-1` | Implementations SHOULD NOT send this message (§2.1) | SHOULD NOT | 2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.1-3` | SHOULD require the EAP-TLS peer to authenticate with a certificate (§2.1.1) | SHOULD | 2.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.3-3` | the EAP-TLS peer SHOULD supply a "key_share" extension when attempting resumption (§2.1.3) | SHOULD | 2.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.3-4` | EAP-TLS peers and EAP-TLS servers SHOULD follow the client tracking preventions in Appendix C.4 of [RFC8446]. (§2.1.3) | SHOULD | 2.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.3-5` | it is RECOMMENDED that the EAP-TLS peer use resumption if it has a valid ticket that has not been used before. (§2.1.3) | RECOMMENDED | 2.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.3-6` | it is RECOMMENDED that the EAP-TLS server accept resumption if the ticket that was issued is still valid. (§2.1.3) | RECOMMENDED | 2.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.3-7` | It is RECOMMENDED to use Network Access Identifiers (NAIs) with the same realm during resumption and the original full handshake. (§2.1.3) | RECOMMENDED | 2.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.3-8` | When NAI reuse can be done without privacy implications, it is RECOMMENDED to use the same NAI in the resumption as was used in the original full handshake (§2.1.3) | RECOMMENDED | 2.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.7-1` | When the client certificate contains an NAI as subject name or alternative subject name, an anonymous NAI SHOULD be derived from the NAI in the certificate (§2.1.7) | SHOULD | 2.1.7 | **positive:** `unit/verify` [`TestEAPTLS13PeerDerivesItsRealmFromTheCertificateNAI`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cert_nai_test.go#L169). **positive:** `unit/verify` [`TestEAPTLSPeerConfigCarriesTheCertificateTheNAIIsDerivedFrom`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_nai_wiring_test.go#L63). **positive:** `unit/verify` [`TestEAPTLSPeerDerivesTheRealmFromEveryNAIBearingCertificateField`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cert_nai_test.go#L216). **negative:** `unit/verify` [`TestEAPTLSPeerKeepsTheAnonymousFallbackWhenNoCertificateNAIIsUsable`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cert_nai_test.go#L286). **negative:** `unit/verify` [`TestEAPTLSPeerPrefersTheConfiguredRealmOverTheCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cert_nai_test.go#L352) |
| `RFC9190-2.1.7-2` | It is RECOMMENDED to use anonymous NAIs [RFC7542] in the Identity Response as such identities are routable and privacy-friendly. (§2.1.7) | RECOMMENDED | 2.1.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.7-3` | opaque blobs are allowed by [RFC3748], such identities are NOT RECOMMENDED as they are not routable (§2.1.7) | NOT RECOMMENDED | 2.1.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.8-5` | Following [RFC7542], it is RECOMMENDED to omit the username (i.e., the NAI is @realm) (§2.1.8) | RECOMMENDED | 2.1.8 | **positive:** `unit/verify` [`TestEAPTLS13PeerSendsTheFixedUsernameWhenTheIdentityHasNoRealm`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L100). **negative:** no negative test |
| `RFC9190-2.1.9-3` | To avoid fragmentation, it is RECOMMENDED to keep the sizes of EAP-TLS peer, EAP-TLS server, and trust anchor certificates small and the length of the certificate chains short. (§2.1.9) | RECOMMENDED | 2.1.9 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.9-4` | In addition, it is RECOMMENDED to use mechanisms that reduce the sizes of Certificate messages. (§2.1.9) | RECOMMENDED | 2.1.9 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.2-2` | EAP peer implementations SHOULD allow for the configuration of one or more trusted root certificates (CA certificate) to authenticate the server certificate and one or more server names to match against the SubjectAltName (SAN) extension in the server certificate. (§2.2) | SHOULD | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.2-3` | The process of configuring a root CA certificate and a server name is non-trivial; therefore, automated methods of provisioning are RECOMMENDED. (§2.2) | RECOMMENDED | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.5-3` | TLS Error alerts SHOULD be considered a failure result indication (§2.5) | SHOULD | 2.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.4-6` | An EAP peer implementation SHOULD NOT trust the network (and any services) until it has verified the revocation status of the server certificate after receiving network connectivity. (§5.4) | SHOULD NOT | 5.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.4-7` | An EAP peer SHOULD NOT send any other traffic before revocation checking for the server certificate is complete (§5.4) | SHOULD NOT | 5.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.4-8` | It is RECOMMENDED that EAP-TLS peers and EAP-TLS servers use OCSP stapling for verifying the status of the EAP-TLS server's certificate chain (§5.4) | RECOMMENDED | 5.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.7-7` | Therefore, systems that expect to perform accounting for the session SHOULD cache an identifier that can be used in subsequent accounting. (§5.7) | SHOULD | 5.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.7-8` | If a safe decision is not possible, EAP-TLS servers SHOULD reject the resumption and continue with a full handshake (§5.7) | SHOULD | 5.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.7-9` | It is RECOMMENDED that authorization, accounting, and policy decisions are reevaluated based on the information given in the resumption (§5.7) | RECOMMENDED | 5.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.8-4` | EAP-TLS peers SHOULD use record padding; see Section 5.4 of [RFC8446] to reduce information leakage of certificate sizes. (§5.8) | SHOULD | 5.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.8-5` | This implies that an EAP-TLS peer SHOULD NOT continue the EAP authentication attempt if a TLS 1.2 EAP-TLS server sends an EAP-TLS/Request with a TLS alert message in response to an empty certificate message from the peer. (§5.8) | SHOULD NOT | 5.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.8-6` | Therefore, it is RECOMMENDED for EAP-TLS peers to not use EAP-TLS with TLS 1.2 and static RSA-based cipher suites without privacy. (§5.8) | RECOMMENDED | 5.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.11-1` | Along with making sure that appropriate authorization information is available and used during resumption, using different certificates and resumption caches for different protocols is RECOMMENDED to help keep different protocol usages separate. (§5.11) | RECOMMENDED | 5.11 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.1-4` | a TLS implementation MAY not allow the EAP-TLS layer to control in which order things are sent (§2.1.1) | MAY | 2.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.1-5` | Note that a TLS implementation MAY not allow the EAP-TLS layer to control in which order things are sent and the application data MAY therefore be sent before a NewSessionTicket. (§2.1.1) | MAY | 2.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.3-9` | However, the EAP-TLS server MAY choose to require a full handshake. (§2.1.3) | MAY | 2.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.1.8-6` | the EAP-TLS server MAY treat an empty certificate_list as a terminal condition. (§2.1.8) | MAY | 2.1.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.2-4` | The authenticator and the EAP-TLS server MAY examine the identity presented in EAP-Response/Identity for purposes such as routing and EAP method selection (§2.2) | MAY | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.2-5` | EAP-TLS servers MAY reject conversations if the identity does not match their policy (§2.2) | MAY | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.2-6` | In the absence of a trusted root CA certificate (user configured or system-wide), EAP peers MAY implement a trust on first use (TOFU) mechanism where the peer trusts and stores the server certificate during the first connection attempt. (§2.2) | MAY | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-2.4-3` | While EAP-TLS does not protect any application data except for the 0x00 byte that serves as protected success indication, the negotiated cipher suites and algorithms MAY be used to secure data as done in other TLS-based EAP methods. (§2.4) | MAY | 2.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.5-1` | Protected failure result indications provide integrity and replay protection but MAY be unauthenticated (§5.5) | MAY | 5.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.6-5` | EAP-TLS servers MAY reject conversations based on non-EAP information provided by the encapsulating protocol (§5.6) | MAY | 5.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.6-6` | EAP peer implementations MAY allow binding the configured acceptable SAN to a specific CA (or CAs) that should have issued the server certificate to prevent attacks from rogue or compromised CAs. (§5.6) | MAY | 5.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.7-10` | The EAP-TLS peer and EAP-TLS server MAY perform fresh revocation checks on the cached certificate data (§5.7) | MAY | 5.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.7-11` | If the cached revocation data is not sufficiently current, the EAP-TLS peer or EAP-TLS server MAY force a full TLS handshake (§5.7) | MAY | 5.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.7-12` | The EAP- TLS peer MAY delete them earlier based on local policy. (§5.7) | MAY | 5.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.7-13` | The cached data MAY also be removed on the EAP-TLS server or EAP-TLS peer if any certificate in the certificate chain has been revoked or has expired (§5.7) | MAY | 5.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9190-5.7-14` | EAP-TLS servers MAY reject resumption where the information supplied during resumption does not match the information supplied during the original authentication (§5.7) | MAY | 5.7 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC9190-2.2-1`](#rfc9190-2.2-1) Unauthenticated information MUST NOT be used for accounting purposes or to give authorization (§2.2) | no test | no test carries this requirement id |
| [`RFC9190-2.3-1`](#rfc9190-2.3-1) When EAP-TLS is used with TLS version 1.3, the Key_Material and Method-Id SHALL be derived from the exporter_secret using the TLS exporter interface [RFC5705] (for TLS 1.3, this is defined in Section 7.5 of [RFC8446]). (§2.3) | {partial}, Partial test coverage | tested "Key_Material"; gap "Method-Id"; Ze derives Key_Material from the TLS exporter and cuts the MSK and EMSK from it, while no non-test code exports EXPORTER_EAP_TLS_Method-Id, so the Method-Id half is the gap RFC9190-2.3-4 records at internal/core/eap/eap_tls.go::exportEAPTLSKeys |
| [`RFC9190-2.3-4`](#rfc9190-2.3-4) Method-Id = TLS-Exporter("EXPORTER_EAP_TLS_Method-Id", Type, 64) Session-Id = Type \|\| Method-Id (§2.3) | {gap}, no test | split 2026-10-11 from RFC9190-2.3-1, whose SHALL names Key_Material and Method-Id together; Ze derives only Key_Material (internal/core/eap/eap_tls.go::exportEAPTLSKeys), and no non-test code exports EXPORTER_EAP_TLS_Method-Id or builds a Session-Id; implementing it needs the owner's scope |
| [`RFC9190-5.6-1`](#rfc9190-5.6-1) When peer authentication is not used, EAP-TLS server implementations MUST take care to limit network access appropriately for unauthenticated peers (§5.6) | {gap}, no test | RFC 9190 Section 5.6 binds the server only when peer authentication is not used. ze always requires a client certificate: internal/core/eap/eap_tls.go::newTLSMethod sets ClientAuth to RequireAndVerifyClientCert, or to RequireAnyClientCert with clientChainVerifier verifying the chain when intermediates are configured, and the operator has no leaf that lowers it. Classifying this conditional obligation is the owner's, and no decision is recorded, so it stays a gap |
| [`RFC9190-5.6-2`](#rfc9190-5.6-2) implementations MUST use resumption with caution to ensure that a resumed session is not granted more privilege than was intended for the original session (§5.6) | {gap}, no test | RFC 9190 Section 5.6 binds the server only when peer authentication is not used. ze always requires a client certificate: internal/core/eap/eap_tls.go::newTLSMethod sets ClientAuth to RequireAndVerifyClientCert, or to RequireAnyClientCert with clientChainVerifier verifying the chain when intermediates are configured, and the operator has no leaf that lowers it. Classifying this conditional obligation is the owner's, and no decision is recorded, so it stays a gap; resumption authorization itself is held by RFC9190-5.7-1 and RFC9190-5.7-2 |
| [`RFC9190-5.6-3`](#rfc9190-5.6-3) Authorization and accounting MUST be based on authenticated information such as information in the certificate or the PSK identity and cached data provisioned for resumption as described in Section 5.7. (§5.6) | no test | no test carries this requirement id |
| [`RFC9190-5.6-4`](#rfc9190-5.6-4) Note that the requirements for Network Access Identifiers (NAIs) specified in Section 4 of [RFC7542] still apply and MUST be followed. (§5.6) | no test | no test carries this requirement id |
| [`RFC9190-5.8-1`](#rfc9190-5.8-1) If anonymous NAIs are not used, the privacy-friendly identifiers need to be generated with care. The identities MUST be generated in a cryptographically secure way so that it is computationally infeasible for an attacker to differentiate two identities belonging to the same user from two identities belonging to different users in the same realm. (§5.8) | {gap}, no test | RFC 9190 Section 5.8 binds the peer only if anonymous NAIs are not used. ze always sends one: internal/core/eap/nai.go::anonymousNAI answers @realm, or the fixed username anonymous when the identity carries no valid realm. Classifying this conditional obligation is the owner's, and no decision is recorded, so it stays a gap |
| [`RFC9190-5.8-2`](#rfc9190-5.8-2) Note that the privacy-friendly usernames also MUST NOT include substrings that can be used to relate the identity to a specific user. (§5.8) | {gap}, no test | RFC 9190 Section 5.8 binds the peer only if anonymous NAIs are not used. ze always sends one: internal/core/eap/nai.go::anonymousNAI answers @realm, or the fixed username anonymous when the identity carries no valid realm. Classifying this conditional obligation is the owner's, and no decision is recorded, so it stays a gap |
| [`RFC9190-5.8-3`](#rfc9190-5.8-3) Similarly, privacy-friendly usernames MUST NOT be formed by a fixed mapping that stays the same across multiple different authentications. (§5.8) | {gap}, no test | RFC 9190 Section 5.8 binds the peer only if anonymous NAIs are not used. ze always sends one: internal/core/eap/nai.go::anonymousNAI answers @realm, or the fixed username anonymous when the identity carries no valid realm. Classifying this conditional obligation is the owner's, and no decision is recorded, so it stays a gap |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC9190-1-1`](#rfc9190-1-1)

Therefore, implementations MUST limit the maximum TLS version they use to 1.3, unless later versions are explicitly enabled by the administrator. (§1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLSVersionCapLeavesTLS12Reachable`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_version_cap_test.go#L111) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSCapsBothRolesAtTLS13`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_version_cap_test.go#L52) | unit/verify | mutant, verified |

### [`RFC9190-2.1-2`](#rfc9190-2.1-2)

* Early Data MUST NOT be used in EAP-TLS. (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13AuthenticatorRefusesAClientHelloOfferingEarlyData`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L430) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13PeerClientHelloOffersNoEarlyDataOrPostHandshakeAuth`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L154) | unit/verify | revert, verified |

### [`RFC9190-2.1-3`](#rfc9190-2.1-3)

EAP-TLS servers MUST NOT send an early_data extension (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestEAPTLS13AuthenticatorConfigSendsNoEarlyDataOrPostHandshakeRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L317) | unit/verify | revert, verified |

### [`RFC9190-2.1-4`](#rfc9190-2.1-4)

clients MUST NOT send an EndOfEarlyData message (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestEAPTLS13PeerClientHelloOffersNoEarlyDataOrPostHandshakeAuth`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L158) | unit/verify | revert, verified |

### [`RFC9190-2.1-5`](#rfc9190-2.1-5)

Post-handshake authentication MUST NOT be used in EAP-TLS (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestEAPTLS13AuthenticatorConfigSendsNoEarlyDataOrPostHandshakeRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L321) | unit/verify | mutant, verified |

### [`RFC9190-2.1-6`](#rfc9190-2.1-6)

Clients MUST NOT send a "post_handshake_auth" extension (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestEAPTLS13PeerClientHelloOffersNoEarlyDataOrPostHandshakeAuth`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L163) | unit/verify | revert, verified |

### [`RFC9190-2.1-7`](#rfc9190-2.1-7)

Servers MUST NOT request post-handshake client authentication (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestEAPTLS13AuthenticatorConfigSendsNoEarlyDataOrPostHandshakeRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L326) | unit/verify | mutant, verified |

### [`RFC9190-2.1-8`](#rfc9190-2.1-8)

When EAP-TLS is used with TLS version 1.3, the formatting and processing of the TLS handshake SHALL be done as specified in version 1.3 of TLS. (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS12EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L354) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L316) | unit/verify | mutant, verified |

### [`RFC9190-2.1.1-1`](#rfc9190-2.1.1-1)

The EAP-TLS server MUST authenticate with a certificate (§2.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLSAuthenticatorWithoutACertificateIsRefused`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L241) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13AuthenticatorAuthenticatesWithItsCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L215) | unit/verify | mutant, verified |

### [`RFC9190-2.1.1-2`](#rfc9190-2.1.1-2)

Pre-Shared Key (PSK) authentication SHALL NOT be used except for resumption. (§2.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13PSKTheAuthenticatorDidNotIssueIsNotUsed`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L642) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13PSKIsUsedToResumeATicketTheAuthenticatorIssued`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L612) | unit/verify | mutant, verified |

### [`RFC9190-2.1.2-1`](#rfc9190-2.1.2-1)

To enable resumption when using EAP-TLS with TLS 1.3, the EAP-TLS server MUST send one or more post-handshake NewSessionTicket messages (each associated with a PSK, a PSK identity, a ticket lifetime, and other parameters) in the initial authentication. (§2.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13IssuesNoTicketToAClientThatOffersNoPSKMode`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L60) | unit/verify | mutant, verified |
| negative | [`TestEAPTLS13ResumptionOffRunsAFullHandshakeAndStillIssuesATicket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L356) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L106) | unit/verify | mutant, verified |

### [`RFC9190-2.1.2-2`](#rfc9190-2.1.2-2)

Note that TLS 1.3 [RFC8446] limits the ticket lifetime to a maximum of 604800 seconds (7 days) and EAP-TLS servers MUST respect this upper limit when issuing tickets. (§2.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L111) | unit/verify | revert, verified |

### [`RFC9190-2.1.2-3`](#rfc9190-2.1.2-3)

The NewSessionTicket message MUST NOT include an "early_data" extension (§2.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L118) | unit/verify | revert, verified |
| positive | [`TestEAPTLS13AuthenticatorConfigSendsNoEarlyDataOrPostHandshakeRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L330) | unit/verify | revert, verified |

### [`RFC9190-2.1.2-4`](#rfc9190-2.1.2-4)

If the "early_data" extension is received, then it MUST be ignored (§2.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestEAPTLS13PeerOffersNoEarlyDataFromATicketThatPermitsIt`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L459) | unit/verify | revert, verified |

### [`RFC9190-2.1.3-1`](#rfc9190-2.1.3-1)

When EAP-TLS is used with TLS version 1.3, EAP-TLS SHALL use a resumption mechanism compatible with version 1.3 of TLS. (§2.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13ResumptionOffRunsAFullHandshakeAndStillIssuesATicket`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L361) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L122) | unit/verify | mutant, verified |

### [`RFC9190-2.1.3-2`](#rfc9190-2.1.3-2)

The "psk_dh_ke" key exchange mode MUST be used for resumption unless the deployment has a local requirement to allow configuration of other mechanisms (§2.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13IssuesNoTicketToAClientThatOffersNoPSKMode`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L66) | unit/verify | revert, verified |
| positive | [`TestEAPTLS13PeerClientHelloOffersNoEarlyDataOrPostHandshakeAuth`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L167) | unit/verify | revert, verified |
| positive | [`TestEAPTLS13IssuesASessionTicketTheNextExchangeRedeems`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L126) | unit/verify | mutant, verified |

### [`RFC9190-2.1.4-1`](#rfc9190-2.1.4-1)

If the EAP-TLS peer authenticates successfully, the EAP-TLS server MUST send an EAP-Request packet with EAP-Type=EAP-TLS containing TLS records conforming to the version of TLS used (§2.1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS12EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L344) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L304) | unit/verify | mutant, verified |

### [`RFC9190-2.1.4-2`](#rfc9190-2.1.4-2)

If the EAP-TLS server authenticates successfully, the EAP-TLS peer MUST send an EAP-Response message with EAP-Type=EAP-TLS containing TLS records conforming to the version of TLS used (§2.1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS12EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L350) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13EachEndAnswersWithRecordsOfTheNegotiatedVersion`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L310) | unit/verify | mutant, verified |

### [`RFC9190-2.1.4-3`](#rfc9190-2.1.4-3)

Whenever an implementation encounters a fatal error condition, it MUST send an appropriate TLS Error alert (§2.1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13CompletedExchangeCarriesNoAlert`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L465) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13FatalErrorSendsATLSAlert`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L386) | unit/verify | mutant, verified |

### [`RFC9190-2.1.8-1`](#rfc9190-2.1.8-1)

EAP-TLS peer and server implementations supporting TLS 1.3 MUST support anonymous Network Access Identifiers (§2.1.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13AuthenticatorRefusesAnAnonymousPeerWithARevokedCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cached_authorization_test.go#L24) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13AuthenticatorAcceptsAnAnonymousNAI`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L259) | unit/verify | mutant, verified |

### [`RFC9190-2.1.8-2`](#rfc9190-2.1.8-2)

A client supporting TLS 1.3 MUST NOT send its username (or any other permanent identifiers) in cleartext in the Identity Response (or any message used instead of the Identity Response). (§2.1.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPMSCHAPv2PeerSendsItsConfiguredIdentity`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L237) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSPeerDropsTheUsernameTheCertificateCarries`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cert_nai_test.go#L375) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13PeerSendsAnAnonymousNAIAndKeepsTheRealm`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L70) | unit/verify | mutant, verified |

### [`RFC9190-2.1.8-3`](#rfc9190-2.1.8-3)

Note that the NAI MUST be a UTF-8 string as defined by the grammar in Section 2.2 of [RFC7542]. (§2.1.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNAIGrammarMatchesRFC7542Section22`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L182) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSPeerAnonymizesEveryConfiguredIdentity`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L131) | unit/verify | mutant, verified |

### [`RFC9190-2.1.8-4`](#rfc9190-2.1.8-4)

When EAP-TLS is used with TLS version 1.3, the EAP-TLS peer and EAP-TLS server SHALL follow the processing specified by version 1.3 of TLS. (§2.1.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13PeerHoldingACertificateSendsIt`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_tls_layer_test.go#L518) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13AuthenticatorTreatsAnEmptyCertificateListAsTerminal`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L362) | unit/verify | mutant, verified |

### [`RFC9190-2.1.9-1`](#rfc9190-2.1.9-1)

Implementations MUST NOT set the L bit in unfragmented messages (§2.1.9)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLSSetsNoLengthBitOnAnUnfragmentedMessage`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_fragmentation_test.go#L73) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSKeepsTheLengthBitOnAFragmentedMessage`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_fragmentation_test.go#L147) | unit/verify | mutant, verified |

### [`RFC9190-2.1.9-2`](#rfc9190-2.1.9-2)

they MUST accept unfragmented messages with and without the L bit set (§2.1.9)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLSRefusesAnUnfragmentedMessageThatContradictsItself`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_fragmentation_test.go#L246) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSAcceptsAnUnfragmentedMessageWithAndWithoutTheLengthBit`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_fragmentation_test.go#L204) | unit/verify | mutant, verified |

### [`RFC9190-2.2-1`](#rfc9190-2.2-1)

Unauthenticated information MUST NOT be used for accounting purposes or to give authorization (§2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9190-2.2-1, so there is no linked test.

### [`RFC9190-2.3-1`](#rfc9190-2.3-1)

When EAP-TLS is used with TLS version 1.3, the Key_Material and Method-Id SHALL be derived from the exporter_secret using the TLS exporter interface [RFC5705] (for TLS 1.3, this is defined in Section 7.5 of [RFC8446]). (§2.3)

Records cover only part of this requirement: tested "Key_Material"; gap "Method-Id"; Ze derives Key_Material from the TLS exporter and cuts the MSK and EMSK from it, while no non-test code exports EXPORTER_EAP_TLS_Method-Id, so the Method-Id half is the gap RFC9190-2.3-4 records at internal/core/eap/eap_tls.go::exportEAPTLSKeys; they do not verify the whole requirement.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9190MSKIsNotThePreTLS13Derivation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_msk_label_test.go#L210) | unit/verify | mutant, verified |
| positive | [`TestRFC9190MSKIsTheExportUnderTheRFCLabel`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc5216_msk_label_test.go#L160) | unit/verify | mutant, verified |

### [`RFC9190-2.3-2`](#rfc9190-2.3-2)

Note that the key derivation MUST use the length values given above. (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9190KeysAreNotAShorterExport`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L583) | unit/verify | mutant, verified |
| positive | [`TestRFC9190KeyMaterialIsOneFullLengthExport`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L555) | unit/verify | mutant, verified |

### [`RFC9190-2.3-3`](#rfc9190-2.3-3)

If an implementation intends to use only a part of the output of the TLS-Exporter function, then it MUST ask for the full output and then only use the desired part. (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9190KeysAreNotAShorterExport`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L587) | unit/verify | mutant, verified |
| positive | [`TestRFC9190KeyMaterialIsOneFullLengthExport`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_handshake_rules_test.go#L560) | unit/verify | mutant, verified |

### [`RFC9190-2.3-4`](#rfc9190-2.3-4)

Method-Id = TLS-Exporter("EXPORTER_EAP_TLS_Method-Id", Type, 64) Session-Id = Type || Method-Id (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9190-2.3-4, so there is no linked test.

### [`RFC9190-2.4-1`](#rfc9190-2.4-1)

When EAP-TLS is used with TLS version 1.3, the EAP-TLS peers and EAP- TLS servers MUST comply with the compliance requirements (mandatory- to-implement cipher suites, signature algorithms, key exchange algorithms, extensions, etc.) defined in Section 9 of [RFC8446]. (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13AuthenticatorAbortsAClientHelloWithoutSignatureAlgorithms`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cipher_suites_test.go#L248) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13BothRolesMeetTheRFC8446MandatoryToImplementSet`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cipher_suites_test.go#L203) | unit/verify | mutant, verified |

### [`RFC9190-2.4-2`](#rfc9190-2.4-2)

In EAP-TLS with TLS 1.3, only cipher suites with confidentiality SHALL be supported (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLSAuthenticatorRefusesSuitesWithoutConfidentiality`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cipher_suites_test.go#L109) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13PeerOffersOnlySuitesWithConfidentiality`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cipher_suites_test.go#L50) | unit/verify | revert, verified |

### [`RFC9190-2.5-1`](#rfc9190-2.5-1)

To provide a protected success result indication and to decrease the uncertainty for the EAP-TLS peer, the following procedure MUST be followed: When an EAP-TLS server has successfully processed the TLS client Finished and sent its last handshake message (Finished or a post- handshake message), it sends an encrypted TLS record with application data 0x00. The encrypted TLS record with application data 0x00 is a protected success result indication, as defined in [RFC3748]. After sending an EAP-Request that contains the protected success result indication, the EAP-TLS server must not send any more EAP-Requests and may only send an EAP-Success. (§2.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS12SendsNoProtectedSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_test.go#L310) | unit/verify | not verified |
| negative | [`TestEAPTLS13RefusedClientGetsNoSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_test.go#L265) | unit/verify | not verified |
| negative | [`checkResponderEAPTLS13`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L608) | interop/nightly | not verified |
| positive | [`TestEAPTLS13ResumedExchangeStillSendsTheSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L398) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13SendsProtectedSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_test.go#L156) | unit/verify | not verified |
| positive | [`checkResponderEAPTLS13`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L602) | interop/nightly | not verified |

### [`RFC9190-2.5-2`](#rfc9190-2.5-2)

The EAP-TLS server MUST NOT send an encrypted TLS record with application data 0x00 before it has successfully processed the client Finished and sent its last handshake message (§2.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13RefusedClientGetsNoSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_test.go#L257) | unit/verify | not verified |
| positive | [`TestEAPTLS13SendsProtectedSuccessIndication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_test.go#L164) | unit/verify | not verified |

### [`RFC9190-5.4-1`](#rfc9190-5.4-1)

When EAP-TLS is used with TLS 1.3, the revocation status of all the certificates in the certificate chains MUST be checked (except the trust anchor). (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13ResumptionStillNeedsARevocationSource`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L221) | unit/verify | mutant, verified |
| negative | [`TestEAPTLS12CompletesWithNoRevocationList`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L325) | unit/verify | mutant, verified |
| negative | [`TestEAPTLS13CompletesWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L299) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13ExceptsTheTrustAnchorFromRevocation`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L266) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13RefusesARevokedClientCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L53) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13RefusesARevokedIntermediate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L163) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13RefusesARevokedServerCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L129) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13RefusesAStaleRevocationList`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L237) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13RefusesAnUncheckableChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_revocation_test.go#L208) | unit/verify | mutant, verified |
| positive | [`checkResponderEAPTLS13RevokedClient`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L645) | interop/nightly | not verified |

### [`RFC9190-5.4-2`](#rfc9190-5.4-2)

EAP-TLS servers supporting TLS 1.3 MUST implement Certificate Status Requests (OCSP stapling) as specified in [RFC6066] and Section 4.4.2.1 of [RFC8446]. (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13StaplesNothingWhenTheCertificateCarriesNoResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L198) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13StaplesTheConfiguredOCSPResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L163) | unit/verify | mutant, verified |

### [`RFC9190-5.4-3`](#rfc9190-5.4-3)

When an EAP-TLS peer uses Certificate Status Requests to check the revocation status of the EAP-TLS server's certificate chain, it MUST treat a CertificateEntry (but not the trust anchor) without a valid CertificateStatus extension as invalid and abort the handshake with an appropriate alert. (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCertificateStatusAcceptsADelegatedResponder`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L562) | unit/verify | mutant, verified |
| negative | [`TestEAPTLS13PeerCompletesWithAValidStapledStatus`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L252) | unit/verify | mutant, verified |
| negative | [`TestEAPTLS13PeerWithoutTheStatusLeafAcceptsAnAuthenticatorThatStaplesNothing`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L312) | unit/verify | mutant, verified |
| negative | [`TestStapledChainStatusExceptsTheTrustAnchor`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L581) | unit/verify | mutant, verified |
| positive | [`TestCertificateStatusRefusesAResponseAboutAnotherCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L502) | unit/verify | mutant, verified |
| positive | [`TestCertificateStatusRefusesAResponseDatedAhead`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L481) | unit/verify | mutant, verified |
| positive | [`TestCertificateStatusRefusesAnExpiredResponse`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L460) | unit/verify | mutant, verified |
| positive | [`TestCertificateStatusRefusesAnUndelegatedResponder`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L540) | unit/verify | mutant, verified |
| positive | [`TestCertificateStatusRefusesAnUnknownStatus`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L520) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13PeerRefusesARevokedStapledStatus`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L282) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13PeerRefusesAnAuthenticatorThatStaplesNothing`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L221) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13PeerRefusesAnIntermediateItCannotReadTheStatusOf`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L334) | unit/verify | mutant, verified |
| positive | [`TestStapledChainStatusRefusesAnEmptyChainSet`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L596) | unit/verify | mutant, verified |

### [`RFC9190-5.4-4`](#rfc9190-5.4-4)

EAP-TLS peer implementations MUST also support checking for certificate revocation after authentication completes and network connectivity is available (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPostAuthenticationCheckLeavesTheSAUpWhenTheResponderReportsGood`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L280) | unit/verify | mutant, verified |
| positive | [`TestPostAuthenticationCheckClosesTheSAWhenTheResponderReportsRevoked`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L250) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13PeerKeepsTheChainItAcceptedForTheLaterCheck`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_ocsp_test.go#L377) | unit/verify | mutant, verified |

### [`RFC9190-5.4-5`](#rfc9190-5.4-5)

An EAP peer MUST use a secure transport to verify the revocation status of the server certificate (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPostAuthenticationCheckReadsAnHTTPSResponder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L350) | unit/verify | mutant, verified |
| positive | [`TestPostAuthenticationCheckRefusesAnInsecureResponderURL`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_postauth_test.go#L325) | unit/verify | mutant, verified |

### [`RFC9190-5.6-1`](#rfc9190-5.6-1)

When peer authentication is not used, EAP-TLS server implementations MUST take care to limit network access appropriately for unauthenticated peers (§5.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9190-5.6-1, so there is no linked test.

### [`RFC9190-5.6-2`](#rfc9190-5.6-2)

implementations MUST use resumption with caution to ensure that a resumed session is not granted more privilege than was intended for the original session (§5.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9190-5.6-2, so there is no linked test.

### [`RFC9190-5.6-3`](#rfc9190-5.6-3)

Authorization and accounting MUST be based on authenticated information such as information in the certificate or the PSK identity and cached data provisioned for resumption as described in Section 5.7. (§5.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9190-5.6-3, so there is no linked test.

### [`RFC9190-5.6-4`](#rfc9190-5.6-4)

Note that the requirements for Network Access Identifiers (NAIs) specified in Section 4 of [RFC7542] still apply and MUST be followed. (§5.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9190-5.6-4, so there is no linked test.

### [`RFC9190-5.7-1`](#rfc9190-5.7-1)

Authorization during resumption MUST be based on such cached data. (§5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13TicketIsNotRedeemableUnderAnotherPeeringsKey`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L96) | unit/verify | mutant, verified |
| negative | [`TestEAPTLS13CompletesAResumptionWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L287) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13ResumptionRefusesARevokedAuthenticatorChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L194) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13ResumptionRefusesARevokedClientChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L236) | unit/verify | mutant, verified |

### [`RFC9190-5.7-2`](#rfc9190-5.7-2)

Any security policies for authorization MUST be followed also for resumption (§5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13RefusesAResumptionAgainstAReplacedTrustAnchor`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L188) | unit/verify | mutant, verified |
| negative | [`TestEAPTLS13CompletesAResumptionWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L280) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13PeerRefusesAResumptionItCannotRebuildAChainFor`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L258) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13ResumptionRefusesARevokedAuthenticatorChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L184) | unit/verify | mutant, verified |

### [`RFC9190-5.7-3`](#rfc9190-5.7-3)

The EAP-TLS server or EAP client MUST cache data during the initial full handshake sufficient to allow authorization decisions to be made during resumption (§5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13ResumptionAuthorizesOnTheCachedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cached_authorization_test.go#L54) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13ResumptionRefusesARevokedClientChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L241) | unit/verify | mutant, verified |

### [`RFC9190-5.7-4`](#rfc9190-5.7-4)

If cached data cannot be retrieved securely, resumption MUST NOT be done (§5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13CompletesAResumptionWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L293) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13TicketIsNotRedeemableUnderAnotherPeeringsKey`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L101) | unit/verify | mutant, verified |

### [`RFC9190-5.7-5`](#rfc9190-5.7-5)

As suggested in [RFC8446], EAP-TLS peers MUST NOT store resumption PSKs or tickets (and associated cached data) for longer than 604800 seconds (7 days) regardless of the PSK or ticket lifetime. (§5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13RefusesATicketPastTheSection57Lifetime`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L131) | unit/verify | mutant, verified |
| negative | [`TestEAPTLSPeerDropsAStoredTicketAtTheSection57Ceiling`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L319) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSPeerDropsAStoredTicketAtTheSection57Ceiling`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L314) | unit/verify | mutant, verified |

### [`RFC9190-5.7-6`](#rfc9190-5.7-6)

If any authorization, accounting, or policy decisions were made with information that has changed between the initial full handshake and resumption, and if change may lead to a different decision, such decisions MUST be reevaluated. (§5.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLS13CompletesAResumptionWithAnUnrevokedChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L284) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13RefusesAResumptionWhoseCachedCertificateExpired`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_refusal_test.go#L155) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13ResumptionRefusesARevokedAuthenticatorChain`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_resumption_test.go#L189) | unit/verify | mutant, verified |

### [`RFC9190-5.8-1`](#rfc9190-5.8-1)

If anonymous NAIs are not used, the privacy-friendly identifiers need to be generated with care. The identities MUST be generated in a cryptographically secure way so that it is computationally infeasible for an attacker to differentiate two identities belonging to the same user from two identities belonging to different users in the same realm. (§5.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9190-5.8-1, so there is no linked test.

### [`RFC9190-5.8-2`](#rfc9190-5.8-2)

Note that the privacy-friendly usernames also MUST NOT include substrings that can be used to relate the identity to a specific user. (§5.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9190-5.8-2, so there is no linked test.

### [`RFC9190-5.8-3`](#rfc9190-5.8-3)

Similarly, privacy-friendly usernames MUST NOT be formed by a fixed mapping that stays the same across multiple different authentications. (§5.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9190-5.8-3, so there is no linked test.

### [`RFC9190-5.10-1`](#rfc9190-5.10-1)

EAP-TLS implementations MUST mitigate known attacks (§5.10)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9190MitigationDropsBytesPipelinedBehindTheStart`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L954) | unit/verify | mutant, verified |
| negative | [`TestRFC9190MitigationOffersNoFiniteFieldDHGroup`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L832) | unit/verify | revert, verified |
| negative | [`TestRFC9190MitigationOffersNoPostHandshakeAuthentication`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L596) | unit/verify | revert, verified |
| negative | [`TestRFC9190MitigationOffersNoRC4Suite`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L716) | unit/verify | mutant, verified |
| negative | [`TestRFC9190MitigationOffersNoStaticRSAKeyExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L659) | unit/verify | mutant, verified |
| negative | [`TestRFC9190MitigationRefusesACompressingClientHello`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L769) | unit/verify | revert, verified |
| negative | [`TestRFC9190MitigationRefusesAMethodDowngrade`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L900) | unit/verify | mutant, verified |
| negative | [`TestRFC9190MitigationRefusesTLS11`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L476) | unit/verify | mutant, verified |
| positive | [`TestRFC9190MitigationCarriesNoServerName`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L862) | unit/verify | mutant, verified |
| positive | [`TestRFC9190MitigationNegotiatesAnAEADSuite`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L681) | unit/verify | mutant, verified |
| positive | [`TestRFC9190MitigationNegotiatesEphemeralKeyExchange`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L617) | unit/verify | revert, verified |
| positive | [`TestRFC9190MitigationNegotiatesTLS12OrAbove`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L433) | unit/verify | mutant, verified |
| positive | [`TestRFC9190MitigationOffersExtendedMasterSecret`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L553) | unit/verify | revert, verified |
| positive | [`TestRFC9190MitigationOffersOnlyNullCompression`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L745) | unit/verify | revert, verified |
| positive | [`TestRFC9190MitigationOffersSecureRenegotiationInfo`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L575) | unit/verify | revert, verified |
| positive | [`TestRFC9190MitigationUsesANamedGroup`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_attack_mitigation_test.go#L798) | unit/verify | revert, verified |

### [`RFC9190-2.1.7-1`](#rfc9190-2.1.7-1)

When the client certificate contains an NAI as subject name or alternative subject name, an anonymous NAI SHOULD be derived from the NAI in the certificate (§2.1.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPTLSPeerKeepsTheAnonymousFallbackWhenNoCertificateNAIIsUsable`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cert_nai_test.go#L286) | unit/verify | mutant, verified |
| negative | [`TestEAPTLSPeerPrefersTheConfiguredRealmOverTheCertificate`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cert_nai_test.go#L352) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSPeerConfigCarriesTheCertificateTheNAIIsDerivedFrom`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc9190_nai_wiring_test.go#L63) | unit/verify | mutant, verified |
| positive | [`TestEAPTLS13PeerDerivesItsRealmFromTheCertificateNAI`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cert_nai_test.go#L169) | unit/verify | mutant, verified |
| positive | [`TestEAPTLSPeerDerivesTheRealmFromEveryNAIBearingCertificateField`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_cert_nai_test.go#L216) | unit/verify | mutant, verified |

### [`RFC9190-2.1.8-5`](#rfc9190-2.1.8-5)

Following [RFC7542], it is RECOMMENDED to omit the username (i.e., the NAI is @realm) (§2.1.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestEAPTLS13PeerSendsTheFixedUsernameWhenTheIdentityHasNoRealm`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc9190_nai_test.go#L100) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-implement phase agent, plan/spec-ipsec-rfc9190.md step 6, RFC 9190 walk |
| Signed off | 2026-09-08 |
| Register | prose |
| Source | standards/rfc/full/rfc9190.txt |
| Source fingerprint | be7b2c2e7aeee4a9 |
| Record | standards/rfc/extraction/rfc9190.json |
| Mapped sentences | 48 |
| Declined as scope | 4 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 1 | skipped (front-matter) | Title block, Stream and RFC number, Abstract, Status of This Memo and Copyright Notice. Its one site is the IETF Trust Revised BSD License sentence, excluded below. |
| `1` | not stated | 1 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `2.1` | not stated | 5 | reviewed | not stated |
| `2.1.1` | not stated | 2 | reviewed | not stated |
| `2.1.2` | not stated | 4 | reviewed | not stated |
| `2.1.3` | not stated | 3 | reviewed | not stated |
| `2.1.4` | not stated | 3 | reviewed | not stated |
| `2.1.5` | not stated | 0 | reviewed | not stated |
| `2.1.6` | not stated | 0 | reviewed | not stated |
| `2.1.7` | not stated | 0 | reviewed | not stated |
| `2.1.8` | not stated | 4 | reviewed | not stated |
| `2.1.9` | not stated | 1 | reviewed | not stated |
| `2.2` | not stated | 1 | reviewed | not stated |
| `2.3` | not stated | 3 | reviewed | Row RFC9190-2.3-4 (split 2026-10-11 from RFC9190-2.3-1, whose site 2.3:1 carries the SHALL) quotes the Method-Id and Session-Id definitions, which carry no keyword of their own; it is a gap row. |
| `2.4` | not stated | 2 | reviewed | not stated |
| `2.5` | not stated | 3 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `4` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. Records that IANA has added EXPORTER_EAP_TLS_Key_Material and EXPORTER_EAP_TLS_Method-Id to the TLS Exporter Labels registry of RFC 5705. The registry action binds IANA; the obligation to USE those labels is Section 2.3's and is mapped at site 2.3:1. |
| `5` | not stated | 0 | reviewed | not stated |
| `5.1` | not stated | 0 | reviewed | not stated |
| `5.2` | not stated | 0 | reviewed | not stated |
| `5.3` | not stated | 0 | reviewed | not stated |
| `5.4` | not stated | 5 | reviewed | not stated |
| `5.5` | not stated | 0 | reviewed | not stated |
| `5.6` | not stated | 3 | reviewed | not stated |
| `5.7` | not stated | 7 | reviewed | not stated |
| `5.8` | not stated | 3 | reviewed | not stated |
| `5.9` | not stated | 0 | reviewed | not stated |
| `5.10` | not stated | 1 | reviewed | not stated |
| `5.11` | not stated | 0 | reviewed | not stated |
| `6` | References | 0 | skipped (references) | References. A heading over the two lists below it. |
| `6.1` | Normative References | 0 | skipped (references) | Normative References. Citation entries only. |
| `6.2` | Informative references | 0 | skipped (references) | Informative references. Citation entries only. |
| `A` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `front:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | IETF Trust boilerplate the splitter did not strip. The sentence binds a person who extracts Code Components from the document into other software and tells them to carry the Revised BSD License text. It directs no EAP-TLS peer and no EAP-TLS server and describes no protocol behavior. Its 'must' is lowercase, so it is raised only by the case-insensitive modal scan the 'prose' register uses. | Code Components extracted from this document must include Revised BSD License text as described in Section 4.e of the Trust Legal Provisions and are provided without warranty as described in the Revised BSD License. |
| `2.1.3:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Indicative. It describes what FOLLOWS when a server exercises the MAY in the preceding sentence ('However, the EAP-TLS server MAY choose to require a full handshake'), which is declared as RFC9190-2.1.3-9: the negotiation proceeds as a new authentication and the resumption attempt is ignored. It directs no behavior of its own and states no obligation level. Its 'is required' is what the case-insensitive modal scan of the 'prose' register raised, not a keyword. | In the case a full handshake is required, the negotiation proceeds as if the session was a new authentication, and the resumption attempt is ignored. |
| `2.5:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Step 3 of the very procedure site 2.5:1 makes mandatory: after the EAP-Request carrying the indication, no more EAP-Requests and only an EAP-Success. Its 'must not' and 'may' are lowercase, so they set no level of their own and the level is the MUST at the head of the procedure. It restates an obligation RFC9190-2.5-1 already carries, which site 2.5:1 maps. | After sending an EAP-Request that contains the protected success result indication, the EAP-TLS server must not send any more EAP-Requests and may only send an EAP-Success. |
| `5.7:5` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Indicative rationale, not an obligation. It explains WHY the preceding requirements also cover a server that expects accounting: accounting must be tied to an authenticated identity, resumption supplies none, so accounting is impossible without the cached data. The obligation the paragraph reaches is the SHOULD in the sentence AFTER it, declared as RFC9190-5.7-7 and unsourced on this section. Its 'must' is lowercase and was raised only by the case-insensitive modal scan. | Since accounting must be tied to an authenticated identity, and resumption does not supply such an identity, accounting is impossible without access to cached data. |

## Superseded

No document obsoletes RFC 9190, so its obligations are stated where they were written.
