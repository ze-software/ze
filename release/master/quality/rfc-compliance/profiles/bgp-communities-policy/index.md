# BGP communities and policy

Technology profile. BGP communities, route leak prevention, and policy signalling. The RFCs grouped under bgp-communities-policy, showing mandatory requirement coverage and overall coverage for the group and each RFC.

[All profiles](../) · [All RFCs](../../)

Figures as of the last build, read from [data/rfc/profiles/bgp-communities-policy.json](../../../../../../data/rfc/profiles/bgp-communities-policy.json) and [data/rfc/index.json](../../../../../../data/rfc/index.json).

## Figures

- **MUST bar**: Ze verified 44, Not built 2
- **Overview bar**: Ze MUST verified 44, SHOULD verified 4, Not owed 3, Tests awaiting verification 2, Not assessed 30, Not built 3

| Figure | Rows |
|---|---|
| RFCs | 11 |
| Requirements not reviewed | 1 |
| Mandatory requirements complete | not complete |
| MUST rows | 49 |
| MUST rows kept (the MUST bar) | 46 |
| Ze verified | 44 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 2 |
| MUST rows not owed | 3 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 3 |
| SHOULD / MAY rows | 37 |
| SHOULD verified | 4 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 2 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 30 |
| SHOULD not built | 1 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

## Tree

The RFCs are listed with the standards they build on first. An RFC appears one level after the highest level of its dependencies; RFCs that refer back to each other share a level. Each RFC has the same two coverage bars as the group above. An RFC whose requirement list has not been reviewed shows "requirements not reviewed" instead of a bar.

### Level 0

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 3882](../../rfc3882/) | Configuring BGP to Block Denial-of-Service Attacks | no rows | no rows |

### Level 1

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 5635](../../rfc5635/) | Remote Triggered Black Hole Filtering with Unicast Reverse Path Forwarding (uRPF) | no rows | Not assessed 1 |

### Level 4

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 1997](../../rfc1997/) | BGP Communities Attribute | Ze verified 5 | Ze MUST verified 5, Not assessed 4 |

### Level 5

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 3765](../../rfc3765/) | NOPEER Community for Border Gateway Protocol (BGP) Route Scope Control | no rows | Not assessed 2 |
| [RFC 4360](../../rfc4360/) | BGP Extended Communities Attribute | Ze verified 3 | Ze MUST verified 3, Not owed 2, Tests awaiting verification 1, Not assessed 2, Not built 1 |

### Level 6

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 5701](../../rfc5701/) | IPv6 Address Specific BGP Extended Community Attribute | Ze verified 4 | Ze MUST verified 4, Tests awaiting verification 1, Not assessed 1 |

### Level 8

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 7611](../../rfc7611/) | BGP ACCEPT_OWN Community Attribute | Ze verified 5 | Ze MUST verified 5, Not assessed 3 |
| [RFC 7999](../../rfc7999/) | BLACKHOLE Community | Ze verified 4 | Ze MUST verified 4, SHOULD verified 3, Not assessed 9 |
| [RFC 8092](../../rfc8092/) | BGP Large Communities Attribute | Ze verified 7 | Ze MUST verified 7, Not assessed 4 |
| [RFC 9234](../../rfc9234/) | Route Leak Prevention and Detection Using Roles in UPDATE and OPEN Messages | Ze verified 16, Not built 2 | Ze MUST verified 16, SHOULD verified 1, Not owed 1, Not assessed 4, Not built 2 |

### Level 9

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 8195](../../rfc8195/) | Use of BGP Large Communities | requirements not reviewed | requirements not reviewed |
