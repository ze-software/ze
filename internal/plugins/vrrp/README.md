# VRRP First-Hop Redundancy Plugin (`internal/plugins/vrrp`)

Owns the VRRP system plugin implementing VRRPv3 (RFC 9568, default for IPv4 and IPv6) and opt-in VRRPv2 (RFC 3768, IPv4, kernel backend): configuration diffing, pluggable backend registration seam (`backend.go`), pure wire packet codec and validation (`packet`), pure deterministic per-group state machine (`fsm`), Linux raw proto-112 socket transport with gratuitous ARP and unsolicited NA (`transport`), macvlan virtual-MAC dataplane and nftables accept/backup/owner filters, compound-gated native VPP `vrrp_plugin.so` backend (`vpp`, compiled under `ze_vrrp && ze_vpp`), `show vrrp` handlers, telemetry, doctor checks, and YANG schemas. Does not own the interface component (`internal/component/iface`) or firewall backend lowering (`internal/plugins/firewall`).

## Primary design document (read first)

- `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and YANG config transaction contracts |
| `docs/architecture/vrrp/README.md` | Index of VRRP architecture documents |
| `docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md` | RFC-strict macvlan virtual MACs, floating-IP ownership, and accept/backup/owner filters |
| `docs/architecture/iface/logical-name-resolution.md` | Resolving configured interface names to Linux devices |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Process-local firewall table registration (`ze_` prefix) for VRRP nftables filters |
| `docs/architecture/linux-limitations.md` | Linux kernel constraints affecting proxy ARP, owner filtering, and macvlan VMACs |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration and diagnostic codes |
| `docs/architecture/api/commands.md` | `show vrrp` command registration, YANG RPC contracts, and answer shapes |
| `docs/architecture/testing/interop.md` | VRRP interop testing and red/green discrimination requirements |
| `docs/guide/vrrp.md` | Operator VRRP configuration, failover, and show output reference |
| `standards/rfc/short/rfc9568.md` | VRRPv3 (IPv4 and IPv6) protocol and FSM requirements |
| `standards/rfc/short/rfc3768.md` | VRRPv2 (opt-in IPv4) protocol and keepalived interop requirements |
| `ai/rules/rfc-compliance.md` | RFC quotes, wire diagrams, and discrimination-record obligations |
| `ai/rules/performance.md` | Zero-allocation `WriteTo(buf, off) int` wire codec contract in `packet/` |
| `ai/rules/platform-linux.md` | Linux raw-socket/macvlan code and non-Linux stubs |

## Packages here

- `.` -- VRRP plugin registration, the groups of the accepted commit and the worker that runs them (`groupkeeper.go`) and follows their network cards (`cardwatch.go`), instance lifecycle engine, macvlan dataplane wiring, nftables accept/backup/owner filters and the worker that publishes a refused one again, proxy ARP, solicited-node multicast, `show vrrp` handlers, telemetry, and doctor checks.
- `fsm` -- Pure, deterministic, single-threaded per-group VRRP state machine (events in, ordered actions out) and timer arithmetic.
- `packet` -- Zero-allocation VRRPv3/VRRPv2 Advertisement wire codec, checksum calculation, and ordered receive-validation ladder.
- `transport` -- Raw IP protocol 112 socket backend, gratuitous ARP, unsolicited Neighbor Advertisement, counters, metrics, panic guard, and raw-socket doctor check.
- `vpp` -- Compound-gated (`ze_vrrp && ze_vpp`) native VPP `vrrp_plugin.so` backend: exact-or-reject verifier, pure `binapi/vrrp` translator, startup feature (`doctor-vpp-vrrp-plugin`), `RoleFeature` provider, scripted `vrrpOps` reconciler with restart replay, `VrrpVrEvent` state/metric bridge, and `VrrpVrDump` show/statistics readback.
- `yang` -- Embeds and registers the compiled `ze-vrrp-cmd` and `ze-vrrp-conf` YANG schema modules.
