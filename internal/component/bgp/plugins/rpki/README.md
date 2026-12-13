# BGP RPKI Validation Plugin (`internal/component/bgp/plugins/rpki`)

Owns the `bgp-rpki` plugin: RPKI-to-Router (RTR, RFC 8210 / 8210bis) TCP/TLS cache sessions, VRP (ROA), router-key, and ASPA table storage and expiry, RFC 6811 origin validation and ASPA path verification, per-peer validation actions and blackhole handling, validation-change event emission, operational `show`/`clear` commands, and config/runtime doctor checks. Does not own Adj-RIB-In raw route storage (`internal/component/bgp/plugins/adj_rib_in/`), PKI certificate storage (`internal/component/pki/`), or `update-rpki` event merging (`internal/component/bgp/plugins/rpki_decorator/`).

## Primary design document (read first)

`docs/architecture/plugin/rib-storage-design.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/guide/rpki.md` | Operator configuration, RTR cache groups, TLS, origin/ASPA validation actions, and CLI commands |
| `docs/architecture/plugin/plugin-system.md` | `ConfigReads` (`pki`), registration declarations, and Stage 1 runtime doctor checks |
| `docs/architecture/plugin/plugin-relationships.md` | Dependency on `bgp-adj-rib-in`, config transaction handling, and data-flow chain |
| `docs/architecture/api/commands.md` | `show bgp rpki` and `clear bgp rpki` command declarations and pipe shapes |
| `docs/architecture/doctor-and-health-checks.md` | Config and runtime doctor checks (`bgp-rpki-runtime`, table cap, and cache-down diagnostics) |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `ai/doors/bgp-plugins.md` | BGP plugin boundaries, process-split rules, traps, and verification gates |
| `standards/rfc/short/rfc6811.md` | BGP Prefix Origin Validation requirements |
| `standards/rfc/short/rfc8210.md` | The Resource Public Key Infrastructure (RPKI) to Router Protocol, Version 1 |
| `standards/rfc/short/draft-ietf-sidrops-8210bis.md` | RTR Version 2 and ASPA PDU extensions |
| `standards/rfc/short/draft-ietf-sidrops-aspa-verification.md` | BGP AS_PATH Verification Based on Autonomous System Provider Authorization (ASPA) |

## Packages here

- `.` — `bgp-rpki` plugin runtime, RTR protocol sessions and TLS transport, ROA/ASPA caches and trackers, origin/ASPA validation, event emission, CLI commands, and doctor checks.
- `yang` — Embedded compiled YANG schema for `bgp rpki` configuration and operational commands.
