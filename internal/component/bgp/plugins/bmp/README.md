# BGP BMP Plugin (`internal/component/bgp/plugins/bmp`)

Owns the `bgp-bmp` plugin (gated by `ze_bgp` and `ze_bmp`): BGP Monitoring Protocol sender and receiver wire framing (RFC 7854, RFC 8671, RFC 9069), pre-policy/post-policy/Loc-RIB monitoring feeds, collector drain queues, `show bmp` command views, the `bmp` protocol provider on `show rib` (`show rib bmp`, `show rib | limit protocol bmp`, engine-side hidden RPC `request bmp rib provider-query`), and runtime doctor checks. Does not own BGP session state (`internal/component/bgp/reactor/`) or Loc-RIB best-path election (`internal/component/bgp/plugins/rib/`).

## Primary design document (read first)

`docs/architecture/plugin/plugin-relationships.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin event dispatch |
| `docs/architecture/plugin/plugin-system.md` | Registration fields, config roots/reads, and process boundary rules |
| `docs/architecture/plugin/feature-gates.md` | Dependent `ze_bgp && ze_bmp` compile-out gate rules |
| `docs/architecture/api/commands.md` | `show bmp` command contract, views, and pipe operations |
| `docs/architecture/cli/output-and-pipes.md` | Structured output and pipe rendering for `show bmp` |
| `docs/architecture/config/environment.md` | Environment variables (`txqueue` limits) |
| `docs/architecture/doctor-and-health-checks.md` | Collector/Loc-RIB identity doctor checks and diagnostic codes |
| `docs/guide/bmp.md` | Operator configuration, monitoring modes, and receiver/sender behavior |
| `docs/plugin-development/metrics.md` | Plugin Prometheus metrics registration |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc7854.md` | Core BGP Monitoring Protocol (BMP) message and TLV specification |
| `standards/rfc/short/rfc8671.md` | BMP Adj-RIB-Out monitoring support |
| `standards/rfc/short/rfc9069.md` | BMP Loc-RIB monitoring support |

## Packages here

- `.` — `bgp-bmp` plugin runtime, BMP wire headers/messages/TLVs, sender and receiver loops, Loc-RIB monitoring, `show bmp` handlers, the `bmp` protocol provider on `show rib`, metrics, and doctor checks.
- `yang` — Embedded compiled YANG schema modules for BMP sender, receiver, and show commands.
