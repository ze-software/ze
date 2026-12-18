# Core BGP Wire and Vocabularies (`internal/core/bgp`)

Pure BGP wire codecs, buffer-first writers, capability/attribute/NLRI registries, encoding contexts, and shared vocabularies with no configuration lifecycle and no imports from `internal/component/`. Always-on consumers (MRT, `sysrib`, FIB backends, CLI/config tooling) import these leaf packages even when `internal/component/bgp` compiles out without `ze_bgp`.

## Primary design document (read first)

- `docs/architecture/wire/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `ai/digests/wire-and-pools.md` | Wire encoding, buffer ownership, and hot-path allocation rules |
| `docs/architecture/wire/attributes.md` | Path attribute wire layouts, `RegisterName`/`FlagsSpec`, and AS4_PATH rules |
| `docs/architecture/wire/capabilities.md` | RFC 5492 OPEN capability wire layouts and mode enforcement |
| `docs/architecture/wire/messages.md` | BGP message header and message-type wire layouts |
| `docs/architecture/wire/nlri.md` | NLRI wire parsing, encoding, ADD-PATH path IDs, and family route identity |
| `docs/architecture/wire/buffer-writer.md` | Zero-allocation `WriteTo(buf, off) int` buffer-writing contract |
| `docs/architecture/encoding-context.md` | Per-direction `EncodingContext` and interned `ContextID` compatibility checks |
| `docs/architecture/buffer-architecture.md` | Caller-owned pooled buffers and deliberate-copy triggers |
| `docs/architecture/rib/unified-locrib.md` | Per-family NLRI splitting consumed by Loc-RIB and engine alike |
| `docs/architecture/plugin/rib-storage-design.md` | RIB event, source-policy ledger, and AS-path match contracts |
| `ai/patterns/bgp-family.md` | Registration pattern for new address families, attributes, and capabilities |
| `ai/rules/performance.md` | Zero-allocation hot-path encoding rules |
| `ai/rules/rfc-compliance.md` | RFC MUST/MUST NOT comments and wire-format diagrams |

## Packages here

- `asn` — RFC 5396 AS number textual notations (`asplain`, `asdot`, `asdot+`) parsing and formatting.
- `aspathmatch` — Shared AS-path pattern and regexp matcher grammar and evaluation for `show rib bgp`.
- `attribute` — BGP path attribute codes, `FlagsSpec` registration, wire codecs, AS4 reconciliation, communities, and MP_REACH next-hop profiles.
- `attrmatch` — Shared COMMUNITIES membership and ORIGIN matching predicates for `show rib bgp`.
- `busparticipant` — BGP peer and group bus-participant YANG schema path declarations.
- `capability` — RFC 5492 BGP OPEN capability parsing, encoding, and session negotiation.
- `configop` — Configuration operation labels owned by the BGP config root.
- `context` — Directional `EncodingContext` and interned `ContextID` registry for wire compatibility checks.
- `doctorcode` — BGP doctor codes one BGP package registers and another reports.
- `events` — BGP event namespace and event-type string constants.
- `fsmstate` — RFC 4271/4273 BGP FSM state vocabulary shared with always-on consumers.
- `msgtype` — RFC 4271 BGP message-type codes shared with always-on consumers (such as MRT).
- `nlri` — `NLRI` wire interface, ADD-PATH path-ID helpers, Route Distinguisher framing, and iterators.
- `nlri/bgpls` — BGP-LS attribute TLV type code constants (RFC 9552 / RFC 7752 / RFC 9085 / RFC 9514).
- `nlri/flowspec` — RFC 8955 FlowSpec packet-filter precedence comparison.
- `nlri/nlrisplit` — Per-family NLRI wire framing splitters and canonical route-identity keys (`GetPrefixKey`, `PrefixKeyFunc`).
- `nlri/nlrisyntax` — Registry of per-family RFC 7606 Section 5.3 NLRI syntax validators.
- `nlri/nlritype` — Registry of per-family RFC 7606 Section 5.4 typed-NLRI route-type recognizers.
- `ribevents` — RIB replay, recovery, gate, and FlowSpec event contracts shared across plugins and engine.
- `routeaction` — Typed route-action vocabulary shared with `sysrib` and FIB backends.
- `sourcepolicy` — Source-policy transaction ledger shared by RIB and Adj-RIB-In owners.
- `wire` — Zero-allocation `BufWriter`, `CheckedBufWriter`, and `SessionBuffer` wire writers.
