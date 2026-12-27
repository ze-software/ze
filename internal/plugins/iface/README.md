# Interface Backend and Companion Plugins (`internal/plugins/iface`)

Owns the concrete dataplane backends and link-local protocol companion plugins for `internal/component/iface`: the Linux `"kernel"` backend over rtnetlink (`internal/plugins/iface/netlink`), the GoVPP `"vpp"` backend (`vpp`, behind `ze_vpp`), the DHCPv4/DHCPv6 client plugin (`dhcp`), and the IPv6 Router Advertisement sender plugin (`ra`). Does not own the backend-agnostic interface model, logical name resolver, or config/CLI engine (`internal/component/iface/`).

## Primary design document (read first)

- `docs/architecture/iface/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `docs/architecture/iface/management.md` | Interface lifecycle, backend seam, SLAAC, and YANG configuration model |
| `docs/architecture/iface/logical-name-resolution.md` | Logical-to-kernel interface mapping contract |
| `docs/architecture/iface/netlink-monitor.md` | Kernel link, address, and neighbor watch event streams |
| `docs/architecture/iface/vlan-qos-map.md` | Ingress/egress 802.1p PCP to priority mapping in Linux netlink |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Reserved firewall tables registered by `internal/plugins/iface/netlink` (`register_tables.go`, RPF) |
| `docs/architecture/firewall/backend-command-dispatch.md` | Backend-dispatched `show` and health checks for `vpp` |
| `docs/architecture/mpls/mpls-kernel.md` | Per-interface MPLS input enablement across kernel and VPP |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capability probes and doctor diagnostic codes |
| `docs/features/interfaces.md` | Supported interface kinds, DHCP client, RA sender, and WireGuard behavior |
| `ai/digests/iface.md` | Traced interface apply and backend wiring flow |
| `ai/digests/vpp-dataplane.md` | GoVPP binary API and LCP wiring for `iface/vpp` |
| `ai/rules/platform-linux.md` | Linux netlink code, `!linux` stubs, and QEMU integration test markers |

## Packages here

- `dhcp` -- `iface-dhcp` plugin: Linux DHCPv4 DORA and DHCPv6 SARR client workers, lease lifecycle, resolver DNS publication, and doctor checks.
- `internal/plugins/iface/netlink` -- `"kernel"` `iface.Backend` implementation over Linux netlink: link/bridge/macvlan/tunnel/wireguard/xfrm/PPP/access management, address/neighbor/link monitors, counters, mirrors, RPF firewall tables, SLAAC, MPLS input, `show` handlers, and doctor/kernelcap checks.
- `ra` -- `iface-ra` plugin: IPv6 Router Advertisement sender, timers, Router Solicitation responder, metrics, and doctor checks.
- `vpp` -- `"vpp"` `iface.Backend` implementation (`ze_vpp`-gated, post-release): GoVPP interface/LCP/mirror/MTU/neighbor/RPF/tunnel/VXLAN/WireGuard/MPLS/IPv6-DAD management, WireGuard config validator, `show`, health, and doctor checks.
- `vpp/binapi/ip6_dad` -- GoVPP `binapi-generator v0.13.0` generated bindings for VPP v26.06 core `ip6_dad.api` v1.0.0 (`source: core/ip6_dad.api.json`, Apache-2.0 matching `go.fd.io/govpp`).
- `vpp/yang` -- Embedded compiled YANG command schema (`ze-vpp-cmd.yang`) for VPP operational commands.
