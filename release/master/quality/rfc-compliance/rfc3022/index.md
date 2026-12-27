# RFC 3022 - Traditional IP Network Address Translator (Traditional NAT)

No entry in the public support list. Every requirement listed for RFC 3022, the tests linked to it, and their recorded reviews. This summary is excluded from automatic compliance checks.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 0 | of 0 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 0 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 0 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 0 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 0 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 0 | 0 of 0 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |
| Audit verdicts | 0 | of 0 mandatory requirements reviewed | 0 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 0 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 0 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 0 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 0 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 0 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level), not checked | 0 | of 0 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements listed in this summary. This RFC is excluded from automatic checks (non-normative), so these requirements are not checked. The counts above show what the summary records. |

No card above is a part of a population, so there is nothing to add up.

A color names what the measure MEANS, not how well Ze scores on it. Green is a good outcome at any value, red is a bad one, and neither a population nor a scope count is an outcome, so both take no color. The number under the label is what says how far Ze has got. An outlined card with no colored edge, under Totals, is a total the other cards are counted against, not a measure.

| Card | Tone here | Why that color |
|---|---|---|
| Out of scope | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Tested both ways | ok | green at every value: a test pair is the outcome this gate exists to produce, and the count under the label is what says how far Ze has got |
| One polarity plus reason | ok | green at every value: where no counter-case exists, one polarity IS the complete answer, and a recorded reason is what the gate demands beside it |
| One polarity, unexcused | ok | green at zero, RED above it: one test direction is missing without a recorded reason |
| Partial test coverage | ok | green at zero, RED above it: testing one clause does not verify the whole requirement |
| Declared gap or no test | ok | green at zero, RED above it: a binding obligation that nothing shows Ze meets is owed, whether or not a reason is stated |
| Not applicable | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Met below Ze | neutral | no color: an obligation met below Ze is neither a test Ze wrote nor work Ze owes, and the two green counts above are what says how much Ze's own tests verify |
| Optional feature declined | neutral | no color: an obligation whose condition Ze never meets is neither an achievement nor a failure. The absent FEATURE is disclosed on the RFC's own status row, as an implementation gap a later scope decision can revisit |
| Linux cannot do this | neutral | neutral at every value: an evidenced platform limit is neither test verification nor a scope exemption |
| Tests shown to detect a fault | ok | green at every value: these tests have been shown to detect a deliberate fault. This card counts individual tests separately, so its total cannot be added to the requirement counts above |
| Audit verdicts | ok | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level), not checked | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | No entry in the public support list |
| Automatic checks | Excluded (non-normative) |
| Requirements | 0 |
| Mandatory requirements (MUST level), not checked | 0 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 0 |
| Tests linked to requirements | 0 |
| Recorded audit verdicts | 0 |
| Fault test records | 0 |
| Summary | `standards/rfc/short/rfc3022.md` |
| Requirement table | no requirements are listed, so no table is generated |
| RFC text | `standards/rfc/full/rfc3022.txt` |

## Automatic checks

Excluded from automatic checks (non-normative, the document imposes no MUST-level obligation on an implementation, so there is nothing to gate): Traditional IP Network Address Translator, published with IETF category Informational. The text carries no RFC 2119 key-words section and a capitalised MUST / MUST NOT / SHALL / SHALL NOT / REQUIRED / SHOULD / MAY scan over standards/rfc/full/rfc3022.txt finds zero keywords. Its lowercase "must" sentences describe how the Basic NAT and NAPT operations it defines rewrite a packet; the normative NAT behavioral requirements are stated by RFC 4787 (UDP) and RFC 5382 (TCP), which carry their own summaries.

## Published support status

No entry in the public support list, so its summary declares `| Support | - |` and docs/features/rfc-status.md carries no row for RFC 3022.

## Coverage

RFC 3022 lists no mandatory requirements for these checks, so nothing is counted here.

## Figures

- **MUST bar**: no rows
- **Overview bar**: no rows

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 0 |
| MUST rows kept (the MUST bar) | 0 |
| Ze verified | 0 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 0 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 0 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 0 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc3022.json](../../../../../data/rfc/rfc3022.json).

## Requirements

RFC 3022 lists no requirements, so no requirement table is generated.

## Gaps and untested MUSTs

RFC 3022 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

RFC 3022 has no requirements included in automatic checks, linked to tests, or reviewed, so there is no test evidence to show.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-10-26 |
| Register | prose |
| Source | standards/rfc/full/rfc3022.txt |
| Source fingerprint | bb959214751a52fb |
| Record | standards/rfc/extraction/rfc3022.json |
| Mapped sentences | 0 |
| Declined as scope | 18 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 2 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `2.1` | not stated | 0 | reviewed | not stated |
| `2.2` | not stated | 1 | reviewed | not stated |
| `3.0` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 0 | reviewed | not stated |
| `3.2` | not stated | 0 | reviewed | not stated |
| `3.3` | not stated | 0 | reviewed | not stated |
| `4.0` | not stated | 0 | reviewed | not stated |
| `4.1` | not stated | 7 | reviewed | not stated |
| `4.2` | not stated | 1 | reviewed | not stated |
| `4.3` | not stated | 2 | reviewed | not stated |
| `4.4` | not stated | 1 | reviewed | not stated |
| `4.5` | not stated | 0 | reviewed | not stated |
| `4.6` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `5.1` | not stated | 1 | reviewed | not stated |
| `5.2` | not stated | 0 | reviewed | not stated |
| `5.3` | not stated | 0 | reviewed | not stated |
| `5.4` | not stated | 0 | reviewed | not stated |
| `6.0` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 0 | reviewed | not stated |
| `6.2` | not stated | 2 | reviewed | not stated |
| `6.3` | not stated | 0 | reviewed | not stated |
| `7.0` | not stated | 0 | reviewed | not stated |
| `8.0` | not stated | 1 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | Whenever external topology changes with time, address assignment for nodes within the local domain must also change to reflect the external changes. |
| `1:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | Applications requiring ALG intervention must not have their payload encoded, as doing that would effectively disables the ALG, unless the ALG has the key to decrypt the payload. |
| `2.2:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | In this setup, only TCP/UDP sessions are allowed and must originate from the local network. |
| `4.1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | In Basic NAT model, the IP header of every packet must be modified. |
| `4.1:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | For TCP ([TCP]) and UDP ([UDP]) sessions, modifications must include update of checksum in the TCP/UDP headers. |
| `4.1:3` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | As for ICMP Query packets ([ICMP]), no further changes in ICMP header are required as the checksum in ICMP header does not cover IP addresses. |
| `4.1:4` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | For TCP/UDP sessions, modifications must be extended to include translation of TU port (source TU port for outbound packets and destination TU port for inbound packets) in the TCP/UDP header. |
| `4.1:5` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | ICMP header in ICMP Query packets must also be modified to replace the query ID and ICMP header checksum. |
| `4.1:6` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | Private host query ID must be translated into assigned ID on the outbound and the exact reverse on the inbound. |
| `4.1:7` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | ICMP header checksum must be corrected to account for Query ID translation. |
| `4.2:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | The algorithm below is applicable only for even offsets (i.e., optr below must be at an even offset from start of header) and even lengths (i.e., olen and nlen below must be even). |
| `4.3:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | In order for NAT to be transparent to end-host, the IP address of the IP header embedded within the payload of ICMP-Error message must be modified, the checksum field of the embedded IP header must be modified, and lastly, the ICMP header checksum must also be modified to reflect changes to payload. |
| `4.3:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | Lastly, the IP header of the ICMP packet must also be modified. |
| `4.4:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | For NAPT setup, however, the translations must be extended to include the TCP port octets (in ASCII) following the address octets. |
| `5.1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | Any given address must either be a private address or a global address. |
| `6.2:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | NAT must be enabled only on border routers of a stub domain. |
| `6.2:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 3022 is Informational and declares no RFC 2119 conventions; this lowercase 'must' describes how the Basic NAT or NAPT operation the document defines rewrites a packet or where it is deployed. The normative NAT behavioral requirements are stated by RFC 4787 and RFC 5382. | Responding to ARP requests for the NAT mapped global addresses with its own MAC address is a must in such a situation with Basic NAT setup. |
| `8.0:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Full Copyright Statement boilerplate of the Internet Society, about copying the document; no obligation on a NAT. | However, this document itself may not be modified in any way, such as by removing the copyright notice or references to the Internet Society or other Internet organizations, except as needed for the purpose of developing Internet standards in which case the procedures for copyrights defined in the Internet Standards process must be followed, or as required to translate it into languages other than English. |

## Superseded

No document obsoletes RFC 3022, so its obligations are stated where they were written.
