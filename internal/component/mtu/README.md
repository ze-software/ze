# Path MTU Diagnostic (internal/component/mtu)

Owns the read-only `show mtu` path-MTU diagnostic command (`show mtu [host <address>] [exhaustive]`), its `environment { mtu { reference-address ...; } }` YANG configuration leaf, per-tunnel encapsulation overhead arithmetic, binary PMTU search over `internal/core/probe`, IKE probe confirmation via `internal/core/ikeprobe`, tunnel sizing verdicts, and local fragmentation doctor check. Does not own low-level ICMP probe sockets (`internal/core/probe`), the IKE engine (`internal/component/ike`), or interface programming (`internal/component/iface`).

## Primary design document (read first)

- `docs/architecture/diagnostics/path-mtu.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/forwarding.md` | Dataplane boundaries, interface snapshots, and diagnostic traps |
| `docs/architecture/diagnostics/active-probes.md` | Shared `internal/core/probe` ICMP sockets, DF modes, and error-queue draining |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration and diagnostic code metadata |
| `docs/architecture/api/commands.md` | YANG RPC registration, command grammar, and structured answer shapes |
| `ai/digests/ipsec-ike.md` | IPsec tunnel inventory and IKE probe seam used for tunnel sizing |
| `ai/rules/cli.md` | CLI grammar, keyword-before-value rules, and pipe handling |
| `ai/rules/config.md` | YANG schema and configuration leaf rules |

## Packages here

- `cmd` -- `show mtu` handler, encapsulation overhead calculation, binary PMTU search, tunnel verdicts, underlay advice, and fragmentation doctor check
- `yang` -- Embedded and registered YANG modules for `show mtu` commands (`ze-mtu-cmd`) and `environment mtu` configuration (`ze-mtu-conf`)
