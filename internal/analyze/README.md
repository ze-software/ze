# MRT Analysis Tools (`internal/analyze`)

Offline BGP and MRT dump analysis commands behind `./le analyze`: format conversion, AS_PATH suffix-sharing measurement, path-attribute and community statistics, UPDATE density analysis, record filtering, BMP export, and dump downloads. Low-level RFC 6396 MRT record parsing and encoding live in `internal/mrt/`, and live daemon MRT dumping lives in `internal/plugins/mrt/`.

## Primary design document (read first)

`docs/architecture/mrt.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries, registration, and package placement rules |
| `docs/architecture/mrt.md` | MRT architecture across offline analysis, wire codecs, and daemon dumping |
| `docs/architecture/update-density-analysis.md` | UPDATE density metrics and corpus methodology |
| `docs/architecture/pool-architecture.md` | Attribute deduplication context motivating AS_PATH and attribute analyses |
| `standards/rfc/short/rfc6396.md` | RFC 6396 MRT record types and per-record AS width rules |
| `standards/rfc/short/rfc6793.md` | 4-octet ASN (`AS4_PATH`) rules for MRT records |
| `ai/rules/go-standards.md` | Ze Go conventions, error handling, and logging rules |

## Packages here

- `.` (`package analyze`) — Offline MRT dump conversion, filtering, statistics, AS_PATH/community/attribute analysis, BMP export, and `./le analyze` subcommand dispatch.
