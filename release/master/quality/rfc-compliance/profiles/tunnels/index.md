# Tunnels

Technology profile. IP-in-IP, GRE, and IPv6 transition tunnels. The RFCs grouped under tunnels, showing mandatory requirement coverage and overall coverage for the group and each RFC.

[All profiles](../) · [All RFCs](../../)

Figures as of the last build, read from [data/rfc/profiles/tunnels.json](../../../../../../data/rfc/profiles/tunnels.json) and [data/rfc/index.json](../../../../../../data/rfc/index.json).

## Figures

- **MUST bar**: Ze verified 1, OS verified 24, Tests awaiting verification 1, Not built 35
- **Overview bar**: Ze MUST verified 1, OS verified 24, Tests awaiting verification 1, Not assessed 64, Not built 35

| Figure | Rows |
|---|---|
| RFCs | 5 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 61 |
| MUST rows kept (the MUST bar) | 61 |
| Ze verified | 1 |
| OS verified | 24 |
| Tests awaiting verification | 1 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 35 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 64 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 64 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

## Tree

The RFCs are listed with the standards they build on first. An RFC appears one level after the highest level of its dependencies; RFCs that refer back to each other share a level. Each RFC has the same two coverage bars as the group above. An RFC whose requirement list has not been reviewed shows "requirements not reviewed" instead of a bar.

### Level 3

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 2003](../../rfc2003/) | IP Encapsulation within IP | Not built 13 | Not assessed 24, Not built 13 |
| [RFC 2784](../../rfc2784/) | Generic Routing Encapsulation (GRE) | Not built 11 | Not assessed 2, Not built 11 |
| [RFC 4213](../../rfc4213/) | Basic Transition Mechanisms for IPv6 Hosts and Routers | Ze verified 1, OS verified 17, Not built 5 | Ze MUST verified 1, OS verified 17, Not assessed 24, Not built 5 |

### Level 5

| RFC | Title | MUST bar | Overview bar |
|---|---|---|---|
| [RFC 2473](../../rfc2473/) | Generic Packet Tunneling in IPv6 Specification | OS verified 7, Tests awaiting verification 1, Not built 3 | OS verified 7, Tests awaiting verification 1, Not assessed 10, Not built 3 |
| [RFC 2890](../../rfc2890/) | Key and Sequence Number Extensions to GRE | Not built 3 | Not assessed 4, Not built 3 |
