# Interfaces (`internal/component/iface`)

Owns Ze's backend-agnostic interface management engine: YANG configuration parsing and validation, logical-to-kernel interface name resolution, plugin-owned address registry, neighbor and link state, netlink event streaming, offload and VLAN QoS map configuration, offline `ze iface` CLI commands, and daemon interface RPC handlers. Does not own the Linux netlink or VPP dataplane backend implementations (`internal/plugins/iface/`).

## Primary design document (read first)

- `docs/architecture/iface/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/forwarding.md` | Dataplane boundaries, exact-or-reject validation, and interface traps |
| `docs/architecture/iface/management.md` | Interface lifecycle, backend seam, and YANG configuration model |
| `docs/architecture/iface/logical-name-resolution.md` | Mapping Ze logical interface names to kernel device names |
| `docs/architecture/iface/netlink-monitor.md` | Streaming kernel link, address, and route events (`monitor system netlink`) |
| `docs/architecture/iface/offload.md` | Per-interface ethtool offloads and RPS/RFS software packet steering |
| `docs/architecture/iface/vlan-qos-map.md` | Ingress and egress 802.1p PCP to kernel priority mapping on VLAN units |
| `docs/features/interfaces.md` | Supported interface kinds, plugin-owned address registry, and operator behavior |
| `docs/architecture/l2tp/cpe-1-pppoe-client.md` | PPPoE client interface kind integration with `iface` |
| `ai/digests/iface.md` | End-to-end interface config apply, resolution, and backend flow |
| `ai/rules/config.md` | YANG schema and config validation rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Interface data model, backend registry, logical name resolver, plugin-owned address registry, config validation/apply, neighbor table, and netlink event handling |
| `cli` | Local `ze iface` CLI subcommands (`addr`, link, and interface inspection utilities) |
| `cmd` | Daemon RPC handlers for `show interface`, `clear interface`, and interface operational commands |
| `yang` | Embeds and registers the interface configuration and operational command YANG modules |
