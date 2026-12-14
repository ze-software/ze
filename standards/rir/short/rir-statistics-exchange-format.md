# RIR Statistics Exchange Format

## Meta

| Field | Value |
|-------|-------|
| Spec | RIR Statistics Exchange Format |
| Title | RIR Statistics Exchange Format |
| Author | Regional Internet Registries |
| Status | File format published by the RIRs |
| Authoritative URL | https://ftp.ripe.net/pub/stats/ripencc/RIR-Statistics-Exchange-Format.txt |
| Source revision | RIPE NCC copy dated 2022-11-03, SHA-256 e8214a639607ccbb8e57d8c4b0b1373fd676b9201b9a09ed4507d9d6af87d12c |
| Enrolment | backlog |
| Enrolment reason | Design input for post-release country groups. The publisher obligations still need a full extraction walk. The reader is unimplemented. |
| Implementation | ze |
| Implementation reason | The address-group owner will parse downloaded statistics. |
| Support | - |
| Aggregate | management |
| Aggregate tier | optional |
| Use cases | - |
| Optional use cases | - |

## Reader contract

Sections 3.1 and 3.2 describe comments, a single version header and per-type
summaries. Compare the advertised totals against all records before filtering.
Use the registry field to check the selected feed. The serial is opaque.

Sections 3.3 and 3.4 define pipe-separated registry, country, resource type,
starting value, extent, date and status, followed by extension fields.
The extended record adds an opaque identifier which need not persist.
The country describes the holder's legal base. The address user can be
elsewhere. AP, EU and UK can occur alongside ISO country codes, and the
country field can be empty on `available` and `reserved` records.

For an IPv4 record the extent counts addresses, including ranges that cannot
be expressed by one prefix. For IPv6 it gives a prefix length. Allocated
and assigned records describe delegations. Ignore AS numbers for IP matching.
Section 7 describes a companion MD5 file. Check the digest over the original
bytes for transfer consistency. Authenticate the remote connection separately.

## Compliance Checklist

The following field definitions are quoted from section 3.3 for the reader.
The publisher produces the files. Ze consumes them.

- [ ] [RIR-STATISTICS-EXCHANGE-FORMAT-3.3-1] [INFO] This count does not have to represent a CIDR range. (§3.3)
- [ ] [RIR-STATISTICS-EXCHANGE-FORMAT-3.3-2] [INFO] In the case of an IPv6 address the value will be the CIDR prefix length from the 'first address' value of <start>. (§3.3)
