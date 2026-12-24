# Management

Technology profile. Configuration modeling and management protocols. The RFCs grouped under management, showing mandatory requirement coverage and overall coverage for the group and each RFC.

[All profiles](../) · [All RFCs](../../)

Figures as of the last build, read from [data/rfc/profiles/management.json](../../../../../../data/rfc/profiles/management.json) and [data/rfc/index.json](../../../../../../data/rfc/index.json).

## Figures

- **MUST bar**: Ze verified 63, Not built 69
- **Overview bar**: Ze MUST verified 63, Not owed 4, Not assessed 30, Not built 69

| Figure | Rows |
|---|---|
| RFCs | 6 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 136 |
| MUST rows kept (the MUST bar) | 132 |
| Ze verified | 63 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 69 |
| MUST rows not owed | 4 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 4 |
| SHOULD / MAY rows | 30 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 30 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

## Tree

The RFCs are listed with the standards they build on first. An RFC appears one level after the highest level of its dependencies; RFCs that refer back to each other share a level. Each RFC has the same two coverage bars as the group above. An RFC whose requirement list has not been reviewed shows "requirements not reviewed" instead of a bar.

### Level 0

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 7950](../../rfc7950/) | The YANG 1.1 Data Modeling Language | Ze verified 37, Not built 54 | Ze MUST verified 37, Not built 54 |
| [OPENCONFIG-GNMI-AUTHENTICATION](../../openconfig-gnmi-authentication/) | gNMI Authentication and Encryption | Ze verified 15, Not built 5 | Ze MUST verified 15, Not assessed 3, Not built 5 |

### Level 2

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 5905](../../rfc5905/) (cycle with rfc1034, rfc1035, rfc1122, rfc1123, rfc1191, rfc1195, rfc1332, rfc1350, rfc1812, rfc2131, rfc2132, rfc4291, rfc4443, rfc4861, rfc8200, rfc8201, rfc9293) | Network Time Protocol Version 4: Protocol and Algorithms Specification | Ze verified 1, Not built 7 | Ze MUST verified 1, Not assessed 6, Not built 7 |

### Level 4

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 6585](../../rfc6585/) | Additional HTTP Status Codes | Ze verified 1, Not built 3 | Ze MUST verified 1, Not assessed 8, Not built 3 |
| [RFC 7235](../../rfc7235/) | Hypertext Transfer Protocol (HTTP/1.1): Authentication | Ze verified 3 | Ze MUST verified 3, Not owed 4, Not assessed 8 |
| [RFC 7617](../../rfc7617/) | The 'Basic' HTTP Authentication Scheme | Ze verified 6 | Ze MUST verified 6, Not assessed 5 |

## Optional (not counted)

RFCs of this aggregate listed as optional, each declared by the Aggregate tier row of its own summary. They count in none of the figures above until the owner brings one into scope by deleting that row. Their own bars and figures follow.

- **MUST bar**: requirements not reviewed
- **Overview bar**: requirements not reviewed

| Figure | Rows |
|---|---|
| RFCs | 2 |
| Requirements not reviewed | 2 |
| Mandatory requirements complete | not complete |
| MUST rows | requirements not reviewed |
| MUST rows kept (the MUST bar) | requirements not reviewed |
| Ze verified | requirements not reviewed |
| OS verified | requirements not reviewed |
| Tests awaiting verification | requirements not reviewed |
| OS testing gap | requirements not reviewed |
| Exclusion unchecked | requirements not reviewed |
| Not assessed | requirements not reviewed |
| Not built | requirements not reviewed |
| MUST rows not owed | requirements not reviewed |
| MUST not owed: feature-declined | requirements not reviewed |
| MUST not owed: linux-limit | requirements not reviewed |
| MUST not owed: not-applicable | requirements not reviewed |
| SHOULD / MAY rows | requirements not reviewed |
| SHOULD verified | requirements not reviewed |
| SHOULD OS verified | requirements not reviewed |
| SHOULD OS testing gap | requirements not reviewed |
| SHOULD not owed | requirements not reviewed |
| SHOULD not owed: feature-declined | requirements not reviewed |
| SHOULD not owed: linux-limit | requirements not reviewed |
| SHOULD not owed: not-applicable | requirements not reviewed |
| SHOULD tests awaiting verification | requirements not reviewed |
| SHOULD exclusion unchecked | requirements not reviewed |
| SHOULD not assessed | requirements not reviewed |
| SHOULD not built | requirements not reviewed |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 9110](../../rfc9110/) (cycle with rfc5280, rfc9111) | HTTP Semantics | requirements not reviewed | requirements not reviewed |
| [RFC 9111](../../rfc9111/) (cycle with rfc5280, rfc9110) | HTTP Caching | requirements not reviewed | requirements not reviewed |
