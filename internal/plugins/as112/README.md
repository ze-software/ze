# AS112 Anycast DNS Sink (internal/plugins/as112)

Owns Ze's AS112 anycast DNS sink plugin serving RFC 7534/7535 reverse-DNS and `EMPTY.AS112.ARPA` zones over the shared DNS server harness, including configuration transactions, healthcheck and `show as112` commands, metrics, doctor checks, redistribution producer events (`events`), and YANG schemas (`yang`). Does not own the generic DNS server harness (`internal/core/dnsserver`) or BGP route origination (`internal/component/bgp`).

## Primary design document (read first)

- `docs/architecture/dns/as112.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement, SDK transaction lifecycle, and verification gates |
| `ai/digests/dns-services.md` | Traced flow across DNS plugins and the shared DNS server harness |
| `docs/architecture/dns/server-harness.md` | Shared DNS listener, query dispatch, and response shaping harness |
| `docs/architecture/bgp/as112-coordination.md` | AS112 covering-prefix redistribution and BGP coordination rules |
| `docs/architecture/config/transaction-protocol.md` | Verify, apply, and rollback transaction contract for plugin config |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check and diagnostic code registration conventions |
| `docs/guide/as112.md` | Operator-facing AS112 configuration, healthcheck, and status commands |
| `ai/rules/plugins.md` | Plugin self-containment, declaration, and process-boundary obligations |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | AS112 plugin lifecycle, config transactions, RFC 7534/7535 zone synthesis, DNS query server, healthcheck, `show as112`, metrics, doctor checks, and redistribution wiring |
| `events` | Leaf redistribute producer identity (`ProtocolID`), fixed AS112 covering prefixes, and typed `as112:route-change` EventBus handle |
| `yang` | Embeds and registers the AS112 command and configuration YANG schema modules |
