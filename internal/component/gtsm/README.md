# GTSM (internal/component/gtsm)

Owns the Linux kernel state required for RFC 5082 Generalized TTL Security Mechanism (GTSM) beyond socket options: per-peer host routes carrying `RTAX_HOPLIMIT` for related ICMP error transmit, the `ze_gtsm` nftables input table for IPv4 related ICMP and pre-accept TCP SYN receive checks, and the `gtsm-kernel-state` doctor check. Does not own per-socket `IP_TTL`/`IP_MINTTL` options (`internal/core/network/ttl_linux.go`) or BGP peer configuration parsing (`internal/component/bgp/reactor/gtsm.go`).

## Primary design document (read first)

- `docs/architecture/gtsm.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and component-boundary contracts |
| `standards/rfc/short/rfc5082.md` | Normative RFC 5082 MUST/MUST NOT requirements, pitfall notes, and Linux kernel behavior |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | `ze_gtsm` table reservation (Rule 2b) and shared registry reconciliation |
| `docs/architecture/doctor-and-health-checks.md` | Post-config doctor check registration and diagnostic code metadata |
| `ai/patterns/registration.md` | Doctor check and data-plane feature registration patterns |
| `ai/rules/rfc-compliance.md` | RFC compliance, comment quoting, and discrimination rules |
| `ai/rules/platform-linux.md` | Linux-only code over netlink and integration test markers |

## Packages here

- `.` (`internal/component/gtsm`) -- `SetPeers` reconciler, `SetFilter` (the same rules before the BGP listeners open, with the host routes left to `SetPeers`), `ze_gtsm` table builder and reservation, Linux `RTAX_HOPLIMIT` host-route installer/stub (an unchanged peer keeps its route when another peer joins or leaves), kernel data-plane feature declaration, and `gtsm-kernel-state` doctor check
