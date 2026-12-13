# MRT Wire Codec & Reader/Writer (`internal/mrt`)

Reads, decodes, formats, and encodes RFC 6396 MRT (Multi-Threaded Routing Toolkit) routing-information records, including BGP4MP and TABLE_DUMP_V2 messages, path attributes, and RFC 8050 Add-Path encodings. Offline MRT analysis subcommands live in `internal/analyze/`, and live daemon MRT dumping lives in `internal/plugins/mrt/`.

## Primary design document (read first)

`docs/architecture/mrt.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries, registration rules, and RFC precedence |
| `docs/architecture/mrt.md` | MRT wire format, directional OPEN evidence, and offline/online split |
| `docs/architecture/wire/attributes.md` | BGP path-attribute wire layouts decoded by `bgp_attribute.go` |
| `standards/rfc/short/rfc6396.md` | RFC 6396 MRT record types, AS width rules, and MP_REACH constraints |
| `standards/rfc/short/rfc6793.md` | 4-octet ASN (`AS4_PATH`, `AS4_AGGREGATOR`) handling in MRT records |
| `standards/rfc/short/rfc8050.md` | MRT Add-Path (`_ADDPATH`) record-type extensions |
| `ai/rules/rfc-compliance.md` | RFC MUST/MUST NOT comments and wire-format conformance rules |
| `ai/rules/go-standards.md` | Ze Go conventions and error handling |

## Packages here

- `.` (`package mrt`) — RFC 6396 MRT record reader and writer, BGP message and path-attribute decoders, encoder, formatter, and geo/context helpers.
