# GeoDNS Plugin (`internal/plugins/geodns`)

Owns Ze's authoritative GeoDNS plugin (`service geodns`): zone and geo-targeted record configuration, config transactions, source matching and answer selection over `internal/core/dnsserver`, `show geodns` inspection, metrics, doctor checks, and its config/command YANG schemas. Does not own the shared DNS server harness (`internal/core/dnsserver/`) or recursive LAN resolution (`internal/plugins/dnsresolver/`).

## Primary design document (read first)

- `docs/architecture/dns/geodns.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries, config transactions, and gates |
| `docs/architecture/dns/server-harness.md` | Shared `dnsserver` authoritative server harness and listener wiring |
| `docs/architecture/dns/secure-transports.md` | TLS/DoT/DoH listener configuration shared across DNS plugins |
| `docs/architecture/pki/tls-listeners.md` | Certificate resolution and TLS listener rules |
| `docs/architecture/config/transaction-protocol.md` | Five-stage verify, apply, and rollback config transaction semantics |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check and diagnostic code registration |
| `ai/digests/dns-services.md` | Traced code flow across Ze's DNS services |
| `standards/rfc/short/rfc1035.md` | Authoritative DNS message structure and record semantics |
| `ai/rules/plugins.md` | Pure plugin declarations and process-boundary rules |

## Packages here

- `.` -- Authoritative GeoDNS plugin (`geodns`): config parsing and transactions, zone/record matching, source selection, DNS server wiring, state tracking, `show geodns` handlers, metrics, and doctor checks.
- `yang` -- Embedded compiled YANG schemas (`ze-geodns-conf.yang`, `ze-geodns-cmd.yang`) for configuration and operational commands.
