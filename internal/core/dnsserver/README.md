# Shared DNS Server Harness (`internal/core/dnsserver`)

Provides the shared DNS listener manager (UDP, TCP, DoT, DoH), enforced `Authoritative` and `Recursive` answer-shaping wrappers, TSIG/TKEY transaction-security passthrough, EDNS0 client-subnet extraction, freebind socket configuration, per-listener TCP connection capping, panic containment, and longest-prefix CIDR matching for DNS plugins (`geodns`, `as112`, `dnsresolver`). Does not own plugin YANG schemas, zone data, or upstream forwarding logic (`internal/plugins/geodns/`, `internal/plugins/as112/`, `internal/plugins/dnsresolver/`).

## Primary design document (read first)

`docs/architecture/dns/server-harness.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/architecture/dns/secure-transports.md` | DoT (RFC 7858) and DoH (RFC 8484) listener reconciliation, ports, and TLS material loading |
| `docs/architecture/dns/README.md` | Index of DNS service architecture documents |
| `docs/architecture/dns/as112.md` | AS112 authoritative consumer of `Authoritative` and `BindPolicy` |
| `docs/architecture/dns/geodns.md` | GeoDNS authoritative consumer of `ClientIP`, `EchoSubnet`, and `Matcher` |
| `docs/architecture/dns/lan-resolver.md` | LAN recursive resolver consumer of `Recursive`, `PassThrough`, and `TCPConnMax` |
| `docs/architecture/pki/tls-listeners.md` | Shared TLS listener certificate checks and reload policy |
| `docs/architecture/config/transaction-protocol.md` | `BindStrict` rollback and `ErrPreviousListenersLost` transaction semantics |
| `standards/rfc/short/rfc1035.md` | DNS header bits (AA, RA, RCODE) enforced by the wrappers |
| `standards/rfc/short/rfc4035.md` | DNSSEC CD/AD header bit handling |
| `standards/rfc/short/rfc5625.md` | DNS proxy TSIG/TKEY passthrough and truncation rules |
| `standards/rfc/short/rfc6891.md` | EDNS0 OPT validation, UDP buffer size, and BADVERS rules |
| `standards/rfc/short/rfc7871.md` | EDNS0 Client Subnet parsing and scope echo rules |

## Packages here

- `internal/core/dnsserver` — Root package implementing listener lifecycle (`manager.go`, `secure.go`, `ports.go`, `tlsmaterial.go`, `certcheck.go`, `connlimit.go`, `freebind_*.go`), enforced query wrappers and passthrough (`handler.go`, `recursive.go`, `signed.go`, `guard.go`, `metrics.go`), and client-IP / CIDR matching (`client.go`, `matcher.go`).
