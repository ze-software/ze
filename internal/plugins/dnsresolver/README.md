# LAN DNS Resolver Plugin (`internal/plugins/dnsresolver`)

Owns Ze's `service dns-resolver` plugin: recursive and forwarding LAN DNS resolution over `internal/core/dnsserver`, caching, rate limiting, source access lists, DHCP/local record ingestion, `show dns-resolver` inspection, metrics, doctor checks, and its config/command YANG schemas. Does not own the shared DNS server harness (`internal/core/dnsserver/`) or authoritative GeoDNS/AS112 plugins (`internal/plugins/geodns/`, `internal/plugins/as112/`).

## Primary design document (read first)

- `docs/architecture/dns/lan-resolver.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries, config transactions, and gates |
| `docs/architecture/dns/server-harness.md` | Shared `dnsserver` listener, recursive handler, and source-access harness |
| `docs/architecture/dns/secure-transports.md` | DoT/DoH upstream and listener transport details |
| `docs/architecture/config/transaction-protocol.md` | Five-stage verify, apply, and rollback config transaction semantics |
| `docs/architecture/config/yang-config-design.md` | YANG config modeling and listener/source-access schemas |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check and diagnostic code registration |
| `docs/guide/dns-resolver.md` | Operator configuration and `show dns-resolver` behavior |
| `ai/digests/dns-services.md` | Traced code flow across Ze's DNS services |
| `standards/rfc/short/rfc1035.md` | DNS wire format, message handling, and caching requirements |
| `ai/rules/plugins.md` | Pure plugin declarations and process-boundary rules |

## Packages here

- `.` -- LAN DNS resolver plugin (`dns-resolver`): config parsing and transactions, recursive/forwarding/passthrough resolution, cache, rate limiter, source ACLs, DHCP lease record publisher, listener state, `show` handlers, metrics, and doctor checks.
- `yang` -- Embedded compiled YANG schemas (`ze-dns-resolver-conf.yang`, `ze-dns-resolver-cmd.yang`) for configuration and operational commands.
