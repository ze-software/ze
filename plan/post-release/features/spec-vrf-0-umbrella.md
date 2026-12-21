# Spec: vrf-0 -- VRF as first-class organising principle (Umbrella)

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Full VRF isolation is not yet offered; the August correction refuses the formerly silent schema-only leaf, so that old defect is not deferred again. |
| Depends | - |
| Phase | - |
| Updated | 2026-12-21 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file (you're reading it now)
2. `.claude/rules/planning.md` -- workflow rules
3. `internal/component/bgp/reactor/reactor.go` -- Reactor struct and constructor
4. `internal/component/bgp/plugins/rib/rib.go` -- RIB plugin
5. `internal/component/plugin/server/` -- plugin server and hub
6. `internal/component/plugin/inprocess.go` -- plugin runner (per-VRF spawning)
7. `internal/component/iface/register.go` -- component registration pattern
8. `internal/plugins/fib/kernel/register.go` -- FIB plugin pattern
9. Child specs: `spec-vrf-1-*` through `spec-vrf-N-*`

## Task

Make VRF the organising principle of ze across both the Linux kernel dataplane and the VPP
dataplane (both post-release per `ai/META-DECISIONS.md`). Every component (BGP, interfaces,
firewall, static routes, SSH, NTP, etc.) runs inside a VRF. The default VRF (internal table ID 0;
Linux `RT_TABLE_MAIN` 254, VPP built-in table 0) is implicit: top-level config elements belong to
it without a wrapper. Additional VRFs are declared explicitly. Each VRF spawns its own set of
component instances as separate plugin processes, while VPP deployments share the single VPP
supervisor (`internal/component/vpp`) and its single `"ze-fib-vpp"` FIB source across all VRFs.

This is the architectural foundation for replacing VyOS on the Exa LNS, where the Surfprotect
content filter runs in a separate routing domain (table 100) with its own tunnel interface
and default route, while BGP peering and subscriber routing happen in the default VRF.

### Design Decisions (agreed with user)

| Decision | Detail |
|----------|--------|
| VRF is a full stack | Each VRF gets its own BGP, interfaces, firewall, RIB, fibkernel, services. Not just a RIB namespace |
| Universal abstraction | The current global stack is the implicit default VRF (table 254). Named VRFs are additional instances. Ze can run VRF-only with no non-VRF path |
| Process model | One plugin process per component per VRF. Each gets its own RunEngine call with VRF-scoped config via existing SDK. Easier to understand and debug than shared-process multi-VRF state |
| Implicit default VRF | Top-level config elements (no vrf wrapper) belong to vrf default (table 254). Backwards compatible. Engine wraps top-level config in synthetic vrf default internally |
| Plugin naming | Colon-separated: `bgp:vrf-red`, `fib-kernel:vrf-blue` |
| Lifecycle | Config at startup + dynamic create/delete at runtime |
| CLI surface | `show vrf <name> <command>` -- VRF intercepts, extracts name, forwards to the correct instance |
| YANG wrapping | VRF plugin takes the YANG schemas of its child modules and wraps them in `vrf <name> { ... }`. Default VRF keeps unwrapped YANG |
| Hub instantiation | Each VRF gets its own hub instance. VRF plugin is a hub-of-hubs |
| RIB independence | RIB code works unchanged -- it connects to whichever hub it is given. With VRF plugin: per-VRF hub. Without: global hub directly |
| Kernel VRF devices | Non-default VRFs get `ip link add <name> type vrf table <N>`. Default VRF has no device (table 254 is always available) |
| Service socket binding | Services use SO_BINDTODEVICE to bind listeners/dialers to VRF device. Default VRF: no binding needed |
| Policy routing | Cross-VRF mechanism. Lives outside VRF hierarchy. nftables marks + ip rules steer flows between VRFs |
| Route redistribution | Cross-VRF EventBus subscriptions. Redistribution plugin bridges source VRF topics to destination VRF sysRIB |
| EventBus scoping | Topics gain VRF name segment: `rib/best-change/<vrf-name>/bgp`. Prefix matching still works. Cross-VRF subscription natural |
| VRF context delivery | Via config fields (vrf.name, vrf.table, vrf.device, vrf.zone), not SDK API changes. Components read from config. Components that don't care ignore the fields |
| Firewall table prefix | Non-default VRFs use `ze_<vrf>_` prefix. Default VRF keeps `ze_` for backwards compatibility |
| Conntrack zones | Each VRF gets a conntrack zone ID (uint16). The firewall generates `ct zone set <N>` rules in the raw/prerouting chain for interfaces bound to that VRF. Default VRF uses zone 0. This gives per-VRF connection tracking isolation (same 5-tuple in two VRFs tracked independently) without network namespaces or veth overhead. Conntrack helpers and nf_conntrack_max remain global (system-level). Per-VRF timeout overrides use nftables `ct timeout` objects assigned per chain |
| Dual-dataplane table ID mapping | Default VRF is internal table ID 0 (Linux `RT_TABLE_MAIN` 254 with no l3mdev device; VPP built-in IPv4/IPv6 table 0, never created or deleted). Named VRF `<name>` with Ze table ID `N` (`N != 0`) maps 1:1 to a Linux l3mdev VRF device (`netlink.Vrf` with `Table: N`) on `kernel` and to both a VPP IPv4 table `N` and a VPP IPv6 table `N` (`ip_table_add_del` with `IsIP6: false` and `IsIP6: true`) on `vpp`. Phase 2/3 design reconciles `internal/core/iprule` `VRFTables` (`1000..1999`) with `routing { table }` IDs so one table ID registry serves both backends |
| Single shared VPP daemon and FIB source | Under `vpp`, per-VRF control-plane stacks share the single VPP supervisor (`internal/component/vpp`). `fib-vpp` MUST keep the single shared `"ze-fib-vpp"` VPP FIB source and MUST NOT call `fib_source_add` per VRF (VPP allocates at most 255 source IDs and never frees them over its lifetime); route ownership and stale sweeping are scoped strictly by `(table, prefix)`. `firewall/vpp` scopes ACL tags per VRF (`ze/ze_<vrf>_<table>/<chain>`) so per-VRF orphan cleanup never removes another VRF's ACLs, and sets `VrfID = vrf.table` on NAT44-ED operations |
| Table-addressed FIB contract | Every `(system-rib, best-change)` add, update, and withdraw carries the owning VRF's explicit `TableID` (and optional `NextHopTableID` for cross-VRF leaks). Neither `fib-kernel` nor `fib-vpp` infers the route table from egress `Interface`/`SwIfIndex` or guesses an omitted table on withdraw. End-to-end production and consumption of `TableID`, `NextHopTableID`, per-`(table, prefix)` ownership, `FibPath.TableID`, and table-scoped VPP stale sweeping are owned by `plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md` (AC-9) |
| Cross-VRF route leaking (Phase 7) | Control-plane leaking uses cross-VRF EventBus redistribution with per-family (IPv4 and IPv6) import policy. Kernel installs leaked routes with explicit resolved gateway plus egress device, and Phase 2 installs high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` in every non-default Linux VRF table so misses never fall through to `main`. VPP installs leaked routes with explicit `FibPath.TableID = sourceVRFTableID` (`NextHopTableID`) and explicit egress `SwIfIndex` (or `~0` for recursive resolution in the source table); VPP tables already carry a built-in default drop entry (`FIB_SOURCE_DEFAULT_ROUTE`) so misses never fall through to table 0 |
| Static `next-table <vrf>` (owner choice, 2026-12-20) | Supported on both backends with no silent approximation (`ip rule` and `dev <vrf-dev>` workarounds are forbidden). VPP uses a native table-lookup `FibPath` (`SwIfIndex = ~0`, zero next-hop address, `FibPath.TableID = targetVRFTableID`, family derived from destination prefix). Linux uses a dedicated ~300-500 line kernel patch in Ze's own kernel (self-contained `lwtunnel` action carrying target table ID, bounded recursion depth, and route-cache invalidation on table change), a matching `vishvananda/netlink` patch, and a runtime kernel-capability check that refuses `next-table` cleanly on stock distribution kernels lacking the patch. Both backends enforce verify-time self-loop and multi-VRF cycle rejection plus bounded lookup depth |
| Real-hop inter-VRF stitching (owner choice, 2026-12-21) | Supported on both backends via a new dataplane-neutral `interface cross-connect <name>` (`ze:backend "kernel vpp"`) carrying a `list port` with `min-elements 2` and `max-elements 2`. Each `port <name>` is an operator-chosen interface name carrying standard `interface-l2` and `interface-unit` config (VRF, IPv4/IPv6 addresses, optional `vlan-id` units for multiplexing multiple VRF links on one cable, MTU, ACLs). Putting both ports inside one `cross-connect` block prevents mismatched or half-deleted pairs and deletes both ends atomically when the block leaves config; existing kernel-only `interface veth` stays untouched for container/host uses. Lowers to Linux `veth` pairs on `kernel` and VPP `pipe` pairs (`pipe_create` / `pipe_delete`, vendoring VPP's `pipe` GoVPP binary API in a standalone dependency commit) on `vpp`. Both give a real Layer-3 boundary with TTL decrement, per-interface ACL/firewall enforcement, NAT boundaries, and local inter-VRF BGP/IGP peering. For 3+ VRFs over a shared L2 segment (matching Juniper Junos `lt-` + `bridge-domain` and Nokia SR OS `port-xc` + `vpls`, where each bridge/VPLS keeps a 1:1 native L3 gateway rule), `list bridge` is widened to `ze:backend "kernel vpp"` and `cross-connect` port names register as `configured-interface` targets so an unaddressed `port` of each VRF's `cross-connect` joins `bridge { member [ ... ]; }` |
| Service socket binding on VPP (owner choice, 2026-12-20) | Under `interface backend vpp`, VRFs hosting Linux control-plane services (SSH, web UI, REST, gRPC, gNMI, MCP, LG, Prometheus, BGP, NTP, syslog) mirror onto a matching Linux l3mdev VRF device (same table ID) for their LCP TAP shadow interfaces, with host-side `fib-kernel` beside `fib-vpp` (permitted by the 2026-11-23 decision in `docs/architecture/core-design.md`) so `vrfnet` `SO_BINDTODEVICE` works identically on both backends. Config verify refuses any VRF-bound host service or listener under `interface backend vpp` whenever LCP is disabled on that VRF (and until LCP-VRF mirroring is implemented), never silently binding in the default host table |

### Exact-or-Reject Matrix on VPP

Every Linux-only VRF mechanism either maps to a native VPP equivalent or is refused at config verify (and `ze config validate`) under `vpp`. No mechanism silently falls back to the default table or approximates behavior.

| Mechanism | Linux Kernel Behavior | VPP Equivalent or Verify-Time Refusal | Owning Phase / Spec |
|-----------|----------------------|----------------------------------------|---------------------|
| `nftables ct zone set`, per-VRF `ct timeout`, `system conntrack` | Raw/prerouting `ct zone set <N>` and per-chain `ct timeout` objects; global conntrack helpers and `nf_conntrack_max` | Refused at verify under `firewall backend vpp` / `interface backend vpp` (VPP has no netfilter conntrack, helpers, or ALGs). Ordinary VRFs without explicit conntrack-zone or `ct timeout` config remain valid: VPP provides per-VRF stateful isolation natively through per-interface ACL `PERMIT_REFLECT`, VRF-prefixed ACL tags, and `VrfID`-scoped NAT44-ED | Phase 8 (`spec-vrf-8-conntrack-zones.md`) |
| `SO_BINDTODEVICE` on host services and management listeners | Binds listener/dialer sockets directly to the Linux l3mdev VRF device; default VRF binds nothing | Supported when LCP is enabled on the VRF by mirroring the VRF onto a matching Linux l3mdev VRF device (same table ID) for LCP TAP shadow interfaces and running host-side `fib-kernel` beside `fib-vpp`. Refused at verify under `interface backend vpp` whenever LCP is disabled on that VRF (and until LCP-VRF mirroring is implemented); `vrf default` stays accepted | Phase 5 (`spec-vrf-5-services.md`, `spec-vrf-management-listeners.md`) |
| `policy route` (including `then { vrf <name> }`) and `routing rule` (fwmark + `ip rule`) | `ze_pr` nftables packet marking plus Linux `ip rule` table selection | Refused at verify under `interface backend vpp` by the existing `DataPlaneFeature` declarations (`Planes: ["kernel"]` in `internal/plugins/policyroute/register.go` and `internal/plugins/routingtable/register.go`) until a VPP ABF (`abf_policy_add_del` / `abf_itf_attach_add_del`) backend exists | Phase 1 / Phase 9 umbrella policy-routing integration |
| WireGuard `fwmark` table selection | `wgctrl` fwmark on outer encapsulated UDP paired with `ip rule` | Refused at verify under `interface backend vpp` (`ze:backend "kernel"` on `leaf fwmark` in `ze-iface-conf.yang` plus defense-in-depth refusal in `internal/plugins/iface/vpp/wireguard.go`). VPP separates inner and outer tables natively via `sw_interface_set_table` (inner overlay VRF) and `WireguardPeer.TableID` (outer underlay table), matching GRE `OuterTableID`, IPIP `TableID`, and VXLAN `EncapVrfID` | Phase 2 (`spec-vrf.md`) |
| Static `next-table <vrf>` | Dedicated ~300-500 line Ze kernel patch (self-contained `lwtunnel` action with bounded recursion depth and route-cache invalidation) plus `vishvananda/netlink` patch and runtime kernel-capability check; refused cleanly on stock distribution kernels lacking the patch (no `ip rule` or `dev <vrf-dev>` approximation) | Native VPP table-lookup `FibPath` (`SwIfIndex = ~0`, zero next-hop address, `FibPath.TableID = targetVRFTableID`, family derived from destination prefix) with verify-time cycle detection and bounded lookup depth | Phase 2 / Phase 7 (`spec-vrf.md`, `spec-vrf-7-redistribution.md`, `spec-fib-nexthop-objects-vpp-metric.md`) |
| Real-hop inter-VRF stitching | Linux `veth` pairs lowered from `interface cross-connect` (`port` x 2), plus Linux `bridge` (`interface bridge`) for 3+ VRFs; existing `interface veth` untouched | VPP `pipe` pairs (`pipe_create` / `pipe_delete`, vendored GoVPP `pipe` API) lowered from `interface cross-connect` (`port` x 2), plus VPP bridge domains (`interface bridge` widened to `kernel vpp`) for 3+ VRFs | Phase 2 (`spec-vrf.md`) |

### Scope

**In Scope:**

| Area | Description |
|------|-------------|
| Reactor multi-instance | Instantiate reactor N times in the same process (analysis shows all global state is safe to share) |
| Hub multi-instance | Hub and ProcessManager support multiple independent instances with derived plugin names |
| VRF orchestrator | Component that creates/destroys per-VRF stacks (all components spawned per VRF) |
| VRF config | YANG schema for VRF definition. Implicit default VRF for top-level config |
| VRF kernel devices | `ip link add type vrf table N`, interface master binding, sysctl |
| VRF CLI | `show vrf <name> <command>` routing, VRF-aware command dispatch |
| Dynamic lifecycle | Runtime VRF create/delete with graceful drain and cleanup |
| Metrics scoping | Per-VRF metric labels (vrf="default", vrf="surfprotect") |
| Service socket binding | SO_BINDTODEVICE for SSH, HTTPS API, NTP, syslog per VRF |
| Cross-VRF route leaking | Route redistribution between VRF sysRIB instances via EventBus |
| Policy routing integration | `then { vrf <name> }` resolves to VRF table, fwmark + ip rule |
| Conntrack zone isolation | Per-VRF conntrack zones via nftables `ct zone set`. Firewall generates zone rules automatically from VRF context |

**Out of Scope:**

| Area | Reason |
|------|--------|
| Route-target based VRF assignment | Moved to phase 9 (2026-11-08). No owner decision declined it, and RFC 4364 is enrolled with its PE obligations owed (`standards/rfc/short/rfc4364.md`), so it is a gap with an owner, not an exclusion |
| MPLS/VPNv4 label distribution | Moved to phase 9 (2026-11-08). The original reason, "requires MPLS infrastructure", no longer holds: Ze has LDP, RSVP-TE and `(mpls-fib, entry)` label programming, and already encodes VPN-IPv4/IPv6 with RD, label and RT |
| Per-subscriber VRFs (BNG) | Future, requires L2TP completion |

### Child Specs

| Phase | Spec | Scope | Depends |
|-------|------|-------|---------|
| 1 | `spec-vrf-1-hub-multi.md` | Hub and ProcessManager support multiple instances. Colon-separated naming (`bgp:vrf-red`). Plugin startup per hub | - |
| 2 | `spec-vrf.md` | Existing device and interface-membership child for both backends: Linux VRF master creation, high-metric unreachable default guard, per-unit binding, per-VRF sysctl, and WireGuard fwmark on `kernel`; VPP IPv4/IPv6 table lifecycle (`ip_table_add_del`), interface/subinterface binding and make-before-break rebinding (`sw_interface_set_table`), inner-vs-outer WireGuard/tunnel table separation with verify-time `fwmark` refusal, and LCP TAP VRF mirroring on `vpp`; `interface cross-connect` (`port` x 2, lowered to Linux `veth` on `kernel` and VPP `pipe` on `vpp`) and `interface bridge` widened to `kernel vpp` for 3+-VRF stitching; plus Ze's kernel `next-table` patch requirement | vrf-1 |
| 3 | `spec-vrf-3-orchestrator.md` | VRF orchestrator: config parsing, implicit default VRF, per-VRF component spawning via existing plugin machinery (inprocess.go), shared VPP supervisor and single `"ze-fib-vpp"` FIB source invariant across VRFs, lifecycle management | `spec-vrf.md` |
| 4 | `spec-vrf-4-yang-cli.md` | YANG wrapping (`vrf <name> { ... }`), CLI command routing (`show vrf <name> ...`), VRF-aware dispatch | vrf-3 |
| 5 | `spec-vrf-5-services.md` | VRF-aware service sockets. SO_BINDTODEVICE helper in internal/core/vrfnet/. SSH, HTTPS, NTP, syslog VRF binding. On VPP, uses mirrored Linux l3mdev VRF devices for LCP TAP shadows and refuses non-default VRF service binding when LCP is absent. Management listener config, validation, and VPP/LCP rules are owned by `spec-vrf-management-listeners.md` | vrf-3 |
| 6 | `spec-vrf-6-dynamic.md` | Runtime VRF create/delete. Graceful drain. Hot reconfiguration (including VPP make-before-break route withdrawal, interface detach/delete, and `ip_table_add_del` deletion ordering) | vrf-4 |
| 7 | `spec-vrf-7-redistribution.md` | Route redistribution between VRFs. Import/export policy (per-family IPv4 and IPv6). Cross-VRF EventBus subscriptions programming explicit resolved nexthop + egress device on kernel and explicit `FibPath.TableID` (`NextHopTableID`) + `SwIfIndex` on VPP; static `next-table <vrf>` cycle/depth verification across VPP native table-lookup paths and Ze's patched Linux kernel | vrf-3 |
| 8 | `spec-vrf-8-conntrack-zones.md` | Per-VRF conntrack zone assignment on kernel (`ct zone set` in raw/prerouting, per-VRF `ct timeout` objects; depends on `spec-cpe-4` for helpers and table-size). On VPP, verify-time refusal for explicit conntrack zones, `ct timeout`, and `system conntrack`; ordinary VRFs rely on VPP ACL `PERMIT_REFLECT` and `VrfID`-scoped NAT44-ED | vrf-3, cpe-4 |
| 9 | `spec-vrf-9-l3vpn.md` | BGP/MPLS IP VPN PE (RFC 4364): per-VRF RD, Route-Target import and export (an `import`, `export` or `both` form, the last written as both lists), VPN label allocation and the pop-into-VRF entry (per-VRF `labelRoute.ipTableID` on VPP, not the single `f.ipTableID`), VRF route export to VPN-IPv4/IPv6 and import back by RT with an import policy, the PE MUSTs `standards/rfc/short/rfc4364.md` lists as owed, and VPN re-origination between two domains (VyOS T9338 `l3vpn-multi-domain-switching`). Interop against FRR as the remote PE on both kernel and VPP | vrf-3, vrf-7 |

`plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md` (AC-9) is the
single owner of the table-addressed FIB contract (`BestChangeEntry.TableID` and
`NextHopTableID` on add, update, and withdraw; per-`(table, prefix)` ownership in
`fib-kernel` and `fib-vpp`; `FibPath.TableID` resolution table in `fib-vpp` and
`static/vpp`; and single `"ze-fib-vpp"` FIB source with table-scoped stale
sweeping). No VRF child spec duplicates that work.

Phase 7 owes, beyond the row above (VyOS T9410, T9345): an import policy per
address family on a leak, IPv6 as well as IPv4 (FRR `route-map vrf import`
under `ipv6-unicast`), and a refusal at verify of an address family a named VRF
does not carry.

`plan/post-release/features/spec-vrf.md` is the live owner of phase 2; `spec-vrf-2-device.md` was a
proposed filename, not a second deliverable. The other child filenames remain
planned work packages until created. The device child's route-isolation and
WireGuard criteria require the table and policy-routing integration owned by
this umbrella. Service binding remains phase 5, and cross-VRF redistribution
remains phase 7. Those boundaries do not reduce the device child's acceptance
criteria or authorize a second VRF architecture.

Note: Reactor multi-instance was analyzed and requires no code changes -- all global state is safe to share across VRF instances. The reactor is already instantiable N times.

Phases are strictly ordered within dependencies. Independent specs (5, 7) can proceed in parallel after their dependencies.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/process-protocol.md` - the plugin communication protocol and process lifecycle
- [ ] `docs/features/interfaces.md` - interface management through the netlink socket, with no iproute2 shell-outs
- [ ] `docs/architecture/core-design.md` -- overall architecture, reactor, plugin model
  --> Constraint: reactor is the central event loop; plugins connect via hub
- [ ] `ai/rules/plugins.md` -- plugin registration, 5-stage protocol, proximity principle
  --> Constraint: registration via `init()` in `register.go`, blank import is only coupling
- [ ] `ai/rules/goroutine-lifecycle.md` -- goroutine patterns
  --> Constraint: long-lived workers only, no per-event goroutines in hot paths
- [ ] `internal/component/plugin/inprocess.go` -- plugin runner
  --> Constraint: creates net.Conn pair, calls RunEngine(conn). VRF orchestrator reuses this
- [ ] `internal/core/events/bus.go` -- EventBus
  --> Constraint: topic-based pub/sub with prefix matching
- [ ] `internal/plugins/fib/kernel/backend_linux.go` -- route programming
  --> Constraint: `buildRichRoute` in `nexthop_linux.go` already consumes a supplied TableID; sysrib's `fibChange` does not produce it. Per-VRF route identity and TableID production are shared with `plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md`, which took them over from `spec-fib-depth` on 2026-10-08.
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` -- single `"ze-fib-vpp"` VPP FIB source and stale IP route sweep
  --> Constraint: VPP never frees FIB source IDs (max 255), so all VRFs share the one `"ze-fib-vpp"` source and scope sweeps by owned table(s)
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` -- VPP ACL, NAT44-ED, classify lowering, and commit-time rejection matrix
  --> Constraint: ACL tags (`ze/<table>/<chain>`, 64-byte cap) must include VRF identity so per-VRF reconciliation does not sweep another VRF's ACLs; NAT44-ED is IPv4-only and `vrf_id`-scoped; conntrack helpers and `ct zone` are refused
- [ ] `docs/research/vpp-deployment-reference.md` -- VPP supervisor, GoVPP binary API, and Linux Control Plane (LCP)
  --> Constraint: LCP TAP shadows live in the host namespace and are the control-plane entry for VRF-bound Linux sockets on VPP
- [ ] `docs/architecture/static-routes.md` -- static routes, routing-table registry, and VPP static backend
  --> Constraint: `static/vpp` uses `IPRouteAddDel` with `b.tableID` and leaves `FibPath.TableID` at 0 today; `toFibPath` derives family from route prefix when next-hop is empty
- [ ] `docs/architecture/policyroute/policy-routing.md` -- `ze_pr` nftables marking and kernel `ip rule` ranges
  --> Constraint: `policy route` and `routing rule` declare `Planes: ["kernel"]` and refuse under VPP; VRF table IDs must stay disjoint from `PolicyRouteAutoTables` (2000..2999) and `IPsecSourceGuardTables` (3000..3999)
- [ ] `internal/plugins/iface/vpp/`, `internal/plugins/fib/vpp/`, `internal/plugins/firewall/vpp/` -- existing VPP backends inspected for table/VRF readiness and exact-or-reject gaps
- [ ] `vendor/github.com/vishvananda/netlink/link.go` -- VRF device creation
  --> Constraint: netlink.Vrf{Table: N} for VRF device type
- [ ] `vendor/github.com/vishvananda/netlink/rule.go` -- ip rule management
  --> Constraint: Rule struct with Priority, Table, Mark, IifName fields
- [ ] `plan/spec-static-routes.md` -- static routes with table ID (forward-compatible)
- [ ] `plan/spec-policy-routing.md` -- cross-VRF flow steering (fwmark + ip rule)

### RFC Summaries (MUST for protocol work)
- [ ] `standards/rfc/short/rfc4364.md` -- BGP/MPLS IP VPNs (L3VPN)
  --> Constraint: VRF is per-PE, route distinguisher makes routes unique across VRFs
- [ ] `standards/rfc/short/rfc4271.md` -- BGP-4: session management, UPDATE processing
  --> Constraint: each BGP session belongs to exactly one routing context

**Key insights:**
- VRF is a universal abstraction -- the current ze without VRF is equivalent to a single unnamed VRF (table 254)
- Each VRF spawns separate plugin instances via the existing SDK/inprocess machinery
- The VRF orchestrator is a hub-of-hubs, not a data-plane component
- Cross-VRF route leaking uses EventBus (all VRFs share the same process and Bus)
- Linux VRF: `ip link add type vrf table N`, `ip link set iface master vrfdev`, `SO_BINDTODEVICE`
- Default VRF (table 254) needs no VRF device -- sockets and routes use main table naturally
- Policy routing is inherently cross-VRF: nftables marks packets, ip rules steer to VRF tables

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/reactor/reactor.go` -- Reactor struct, `New()` constructor, event loop
- [ ] `internal/component/bgp/reactor/session.go` -- global `bufMuxStd`, `bufMuxExt` buffer pools
- [ ] `internal/component/bgp/reactor/forward_pool.go` -- global `fwdWriteDeadlineNs` atomic
- [ ] `internal/component/bgp/reactor/forward_build.go` -- global `modBufPool` sync.Pool
- [ ] `internal/component/bgp/reactor/received_update.go` -- global `msgIDCounter` atomic
- [ ] `internal/component/bgp/plugins/rib/rib.go` -- RIBManager, RunRIBPlugin entry point
- [ ] `internal/component/bgp/plugins/rib/register.go` -- RIB plugin registration
- [ ] `internal/component/plugin/server/hub.go` -- Hub, SchemaRegistry, command routing
- [ ] `internal/component/plugin/process/manager.go` -- ProcessManager, `map[string]*Process`
- [ ] `internal/component/hub/hub.go` -- Orchestrator, `NewOrchestrator()` <!-- doc-links: ignore (the orchestrator runtime was deleted in 8d92e9fab; the daemon entry point is runYANGConfig in cmd/ze/hub/main.go) -->

**Behavior to preserve:**
- Single-instance Ze works exactly as today (unnamed default VRF)
- RIB plugin code unchanged -- connects to whichever hub it receives
- Plugin 5-stage startup protocol unchanged per hub instance
- DirectBridge zero-copy event delivery unchanged
- All existing config, CLI, YANG unchanged for non-VRF deployments

**Behavior to change:**
- Reactor global state (buffer pools, counters, deadlines) moved to per-instance
- ProcessManager supports derived plugin names (`bgp-rib:vrf-red`)
- Hub instantiable as independent instances with separate plugin sets
- New VRF plugin orchestrates per-VRF stack lifecycle
- CLI gains `vrf <name>` prefix for VRF-scoped commands
- YANG schemas wrapped in `vrf <name> {}` container for named VRFs

## Existing Mechanisms

Added 2026-11-08 with the L3VPN and route-leak gap below; the rows name what
exists today, and each child spec refines its own.

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| VPN-IPv4/IPv6 NLRI codec | `internal/component/bgp/plugins/nlri/vpn` | Encodes and decodes SAFI 128 with RD, label and Route-Target | Extends (phase 9): the PE imports and exports VRF routes through it |
| VPN route reflection | `internal/component/bgp/plugins/rr` | Reflects VPN routes | Unchanged: a PE is a client of it |
| MPLS label programming | `internal/core/mplsfib` `(mpls-fib, entry)`, `fib-kernel` | LDP and RSVP-TE install labels | Extends (phase 9): VPN labels and the VRF lookup they pop into |
| System RIB and FIB import gate | `internal/component/sysrib`, `fibimport.go` | One system RIB, main table | Extends (phases 3 and 7): one per VRF, and the import path between them |
| Interface `vrf` leaf | `internal/component/iface`, `spec-vrf.md` | Refused as unimplemented | Replaced by phase 2 |
| Redistribution bus | `internal/core/redistevents` | Moves routes between protocols with import rules | Extends (phase 7): a VRF import is a redistribution with a per-family policy |
| VPP interface backend | `internal/plugins/iface/vpp` (`ifacevpp.go`, `fib.go`, `lcp.go`, `tunnel.go`, `vxlan.go`, `wireguard.go`) | GoVPP interfaces, LCP TAP shadows, GRE/IPIP/VXLAN/WireGuard; `CreateBridge` / `BridgeAddPort` already implemented while `list bridge` is `ze:backend "kernel"`; `CreateVeth` refused; `fib.go` hardcodes table 0; tunnel/WireGuard underlay table fields left at 0 | Extends (phase 2): IPv4/IPv6 `ip_table_add_del`, `sw_interface_set_table`, tunnel/WireGuard underlay table IDs, `fwmark` refusal, LCP VRF mirroring, `interface cross-connect` (`pipe_create` / `pipe_delete` on VPP), and `list bridge` widened to `kernel vpp` |
| VPP FIB writer | `internal/plugins/fib/vpp` (`fibvpp.go`, `backend.go`, `routesource.go`, `mpls.go`, `srv6_state.go`) | Single `"ze-fib-vpp"` FIB source; `ip_route_add_del_v2`; sweeps all IP tables; `srv6RouteKey` is `(prefix, table)` while `mplsInstalled` is prefix-only; `FibPath.TableID` left 0; `labelRoute.ipTableID` fixed to `f.ipTableID` | Extends (`spec-fib-nexthop-objects-vpp-metric.md` AC-9 and phase 9): keep single source, scope sweep to owned table(s), key all maps by `(table, prefix)`, set `FibPath.TableID`, and set per-VRF pop `ipTableID` |
| VPP firewall backend | `internal/plugins/firewall/vpp` (`verify.go`, `backend_linux.go`, `nat_linux.go`) | ACL `ze/<table>/<chain>` (64-byte cap), `PERMIT_REFLECT`, NAT44-ED; refuses conntrack helpers | Extends (phases 3, 8): VRF-scoped ACL tags, `VrfID = vrf.table` on NAT44-ED, verify-time refusal of explicit `ct zone` and `ct timeout` |
| VPP static backend | `internal/plugins/static/vpp` (`backend.go`) | Direct `IPRouteAddDel` in `b.tableID`; `FibPath.TableID` left 0 | Extends (phase 7, `spec-fib-nexthop-objects-vpp-metric.md` AC-9): `FibPath.TableID` for intra-VRF resolution and native `next-table` table-lookup paths |
| Data-plane verdict gate | `internal/component/config/dataplane_verdict.go` | Evaluates `DataPlaneFeature` (`policy route`, `routing rule` already declare `Planes: ["kernel"]`) | Reused: refuses kernel-only VRF mechanisms under `interface backend vpp` at verify and validate |

## Data Flow (MANDATORY)

### Entry Points

| Entry | Format | VRF impact |
|-------|--------|------------|
| BGP wire (TCP) | Binary BGP messages | Per-VRF reactor has own TCP listeners, own peer set |
| CLI command | Text (`show vrf red rib status`) | VRF plugin extracts name, routes to correct instance |
| Config file | YANG-modeled tree | VRF block contains nested peer/RIB/interface config |
| Plugin events | JSON/structured events over DirectBridge | Per-VRF hub delivers events to per-VRF plugins only |
| Runtime API | `vrf add red` / `vrf delete red` | VRF plugin creates/destroys stacks dynamically |

### Transformation Path

1. Config parse: `vrf <name> { bgp { peer { ... } } }` extracted per VRF
2. VRF plugin receives per-VRF config blocks
3. VRF plugin creates per-VRF hub + reactor + RIB plugin instances
4. Each reactor starts its own TCP listeners, manages its own peers
5. Each reactor's events flow to its own hub, delivered to its own RIB instance
6. CLI commands with `vrf <name>` prefix routed to the correct VRF's command handlers

### Boundaries Crossed

| Boundary | How | Verified |
|----------|-----|----------|
| Config -> VRF plugin | VRF config block extracted by config parser | [ ] |
| VRF plugin -> per-VRF reactor | VRF plugin calls reactor constructor with per-VRF config | [ ] |
| VRF plugin -> per-VRF hub | VRF plugin creates hub, passes to reactor/plugins | [ ] |
| CLI -> VRF plugin -> per-VRF handler | Command dispatch strips VRF prefix, forwards remainder | [ ] |
| Cross-VRF (future) | Goroutine-safe channel or function call between RIB instances | [ ] |

### Integration Points
- `Reactor.New()` -- must accept hub reference instead of assuming global
- `ProcessManager` -- must support derived names and multiple instances
- CLI dispatch -- must recognize `vrf <name>` prefix and route accordingly
- Config parser -- must support `vrf { ... }` blocks containing nested config
- YANG schema registry -- must support per-VRF schema wrapping

### Architectural Verification
- [ ] No bypassed layers (VRF routes through hub, not direct cross-VRF calls)
- [ ] No unintended coupling (VRF instances share only the process, not state)
- [ ] No duplicated functionality (VRF reuses existing reactor, RIB, hub code)
- [ ] Zero-copy preserved (per-VRF DirectBridge, per-VRF buffer pools)

## Reactor Global State Analysis

The following global state in `internal/component/bgp/reactor/` was analyzed for VRF multi-instance support. This is the scope of `spec-vrf-1-reactor-multi.md`.

### All Global State Is Safe to Share

| Global | File | Type | Reason |
|--------|------|------|--------|
| `bufMuxStd` | `session.go` | Pool + budget | Same process, same memory, global budget is correct |
| `bufMuxExt` | `session.go` | Pool + budget | Same as above |
| `modBufPool` | `forward_build.go` | `sync.Pool` | Stateless buffer pool, no contention concern |
| `fwdWriteDeadlineNs` | `forward_pool.go` | `atomic.Int64` | Global tuning knob, not per-VRF |
| `msgIDCounter` | `received_update.go` | `atomic.Uint64` | Monotonic process-wide sequence number, non-contiguous IDs per VRF is fine |
| Loggers | Various | Lazy loggers | Read-only, safe to share |
| Error sentinels | Various | `var Err*` | Read-only, safe to share |

### Already Per-Instance (no change needed)

| Component | Status |
|-----------|--------|
| `Reactor.peers` map | Per-instance |
| `Reactor.listeners` map | Per-instance |
| `Reactor.fwdPool` | Per-instance |
| `Reactor.recentUpdates` | Per-instance |
| `Reactor.eventDispatcher` | Per-instance |
| `Reactor.config` | Per-instance (injected) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| Config with `vrf red { bgp { peer { ... } } }` | -> | VRF plugin creates reactor+RIB for VRF red | `test/plugin/vrf-basic.ci` |
| `show vrf red rib status` CLI command | -> | VRF dispatches to red's RIB handler | `test/plugin/vrf-cli.ci` |
| BGP UPDATE on VRF red's peer | -> | VRF red's reactor processes, delivers to VRF red's RIB | `test/plugin/vrf-update.ci` |
| `vrf add blue` runtime command | -> | VRF plugin creates new stack dynamically | `test/plugin/vrf-dynamic.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Reactor constructed twice in same process | Both instances operate independently, no shared mutable state |
| AC-2 | Config with two named VRFs | Two independent component stacks running (each with own plugins) |
| AC-3 | Config with no VRF block | Ze operates exactly as today (implicit default VRF, table 254) |
| AC-4 | `show vrf surfprotect route` | Command reaches surfprotect's sysRIB, returns surfprotect's routes only |
| AC-5 | `show route` (no VRF prefix) | Command reaches default sysRIB (backwards compatible) |
| AC-6 | BGP UPDATE on default VRF peer | Processed by default reactor, stored in default RIB only |
| AC-7 | Static route in surfprotect VRF | Route programmed in table 100, not table 254 |
| AC-8 | `vrf add green` at runtime | VRF device created, components spawned, ready for config |
| AC-9 | `vrf delete surfprotect` at runtime | Child plugins stopped, routes cleaned, VRF device deleted |
| AC-10 | VRF orchestrator wraps child YANG | `vrf surfprotect { interface { ... } }` appears in schema |
| AC-11 | Two VRFs with same peer IP on different ports | No conflict -- each reactor has own VRF-bound listener |
| AC-12 | Metrics from VRF surfprotect | Labeled with vrf="surfprotect", distinguishable from default |
| AC-13 | SSH configured in default VRF only | SSH listens without SO_BINDTODEVICE, not reachable from other VRFs |
| AC-14 | SSH configured inside vrf management | SSH listener bound to management VRF device |
| AC-15 | Policy routing with `vrf surfprotect` action | Resolves to table 100, fwmark + ip rule created |
| AC-16 | fibkernel in surfprotect VRF | Programs routes with Table=100 in netlink calls |
| AC-17 | Config reload adds a VRF | VRF device created, components spawned |
| AC-18 | Config reload removes a VRF | Components stopped, kernel state cleaned, VRF device deleted |
| AC-19 | Implicit default + explicit VRF coexist | Top-level config in default VRF, explicit VRF runs in parallel |
| AC-20 | VRF surfprotect has no BGP config | No BGP instance spawned for surfprotect (only components with config) |
| AC-21 | Two VRFs with overlapping 5-tuples | Connections tracked independently via conntrack zones (zone 0 vs zone 100) |
| AC-22 | VRF context includes zone ID | `vrf.zone` field present in config delivered to firewall component |
| AC-23 | Firewall generates ct zone rules | raw/prerouting chain contains `ct zone set <N>` for each VRF's interfaces |
| AC-24 | VRF `blue` imports from VRF `red` with an import policy that permits 10.1.0.0/16 only, IPv4 and IPv6 each with their own policy | Only the permitted prefixes appear in `blue`'s table, per family; a policy change re-evaluates without a restart (phase 7) |
| AC-25 | VRF with RD and RT `both 65000:1` | Exported VPN routes carry RT 65000:1, and VPN routes carrying it are imported (phase 9) |
| AC-26 | Ze as PE against an FRR PE over an LDP core | CE routes cross the VPN in both directions and traffic is label-switched into the right VRF table; interop proven red with the VRF import reverted (phase 9) |
| AC-27 | A CE attaches an RT it is not allowed to use | The PE filters or strips it as RFC 4364 Section 4.3.1 requires (phase 9) |
| AC-28 | Named VRF created, interface/subinterface rebound across VRFs with addresses present, and VRF deleted under `interface backend vpp` | VPP creates both IPv4 and IPv6 tables (`ip_table_add_del`) before `sw_interface_set_table`, removes addresses before rebinding and re-adds them after, and withdraws Ze routes and detaches/deletes interfaces before deleting tables (phase 2, phase 6) |
| AC-29 | Table-addressed FIB contract across `sysrib`, `fib-kernel`, and `fib-vpp` | Every add, update, and withdraw carries explicit `BestChangeEntry.TableID`; owned state is keyed by `(table, prefix)`; `fib-vpp` keeps the single `"ze-fib-vpp"` FIB source with table-scoped stale sweeping; `FibPath.TableID` holds the resolution table (owned by `spec-fib-nexthop-objects-vpp-metric.md` AC-9) |
| AC-30 | Cross-VRF control-plane route leak (IPv4 and IPv6) on both backends | Kernel installs leaked routes with explicit resolved gateway plus egress device and keeps high-metric unreachable defaults in non-default VRF tables; VPP installs leaked routes with explicit `FibPath.TableID` (`NextHopTableID`) and `SwIfIndex` (or `~0`) and relies on its built-in default drop (phase 7) |
| AC-31 | Static `next-table <vrf>` route leak, self-loop/cycle config, and stock-kernel check | Forwarded natively on VPP (`FibPath.TableID = target`, `SwIfIndex = ~0`, zero next-hop) and on Ze's patched Linux kernel (`lwtunnel` action with bounded depth and cache invalidation); self-loops and multi-VRF cycles are refused at verify on both; stock distribution kernels lacking the patch refuse cleanly via kernel capability check with zero `ip rule` / `dev <vrf-dev>` approximation |
| AC-32 | Real-hop inter-VRF stitching configured via `interface cross-connect` (2-VRF direct, VLAN-multiplexed, or 3+-VRF via `interface bridge`) | Linux creates `veth` pairs (plus Linux `bridge` for 3+ VRFs) on `kernel`; VPP creates paired `pipe` interfaces (`pipe_create` / `pipe_delete`, plus VPP bridge domains for 3+ VRFs) on `vpp`; both decrement TTL and allow per-interface ACL/firewall, NAT boundaries, and local inter-VRF peering, delete both ports atomically when removed, refuse port count != 2 or colliding port names at verify, and leave existing kernel `interface veth` unchanged (phase 2) |
| AC-33 | VPP exact-or-reject for Linux-only VRF mechanisms and native tunnel table separation | Under `vpp`, verify refuses `policy route` (`then { vrf }`), `routing rule`, explicit Linux conntrack zones / `ct timeout` / `system conntrack`, and WireGuard `fwmark`; VPP WireGuard/GRE/IPIP/VXLAN separate inner VRF (`sw_interface_set_table`) from outer underlay table (`WireguardPeer.TableID`, `OuterTableID`, `TableID`, `EncapVrfID`) |
| AC-34 | VRF-bound host services and management listeners under `interface backend vpp` | With LCP enabled on the VRF, Ze mirrors the VRF onto a matching Linux l3mdev VRF device for LCP TAP shadows (`SO_BINDTODEVICE` plus host-side `fib-kernel` beside `fib-vpp`); when LCP is disabled on that VRF (or before LCP-VRF mirroring is implemented), config verify refuses the listener/service rather than binding in the default host table (phase 5, `spec-vrf-management-listeners.md`) |
| AC-35 | VPP L3VPN PE (Phase 9) against an FRR remote PE | VPN label pop routes target the VRF's VPP IPv4/IPv6 table (`labelRoute.ipTableID`, not a single global `f.ipTableID`); CE routes and label-switched traffic cross in both directions and interop is proven red with VRF import reverted |

## Open Questions

| # | Question | Options | Status |
|---|----------|---------|--------|
| Q1 | Peer-to-VRF mapping model | Config-based (one peer = one VRF), route-target (one peer feeds multiple VRFs via RT communities), or both | Config-based first. Route-targets: phase 9, not out of scope (corrected 2026-11-08: the earlier answer had no owner decision behind it) |
| Q2 | ~~Process model~~ | ~~Goroutine-based shared state vs separate plugin instances~~ | **Resolved:** one process per component per VRF. Easier to understand and debug |
| Q3 | ~~Implicit default~~ | ~~Explicit wrapper required vs top-level = default~~ | **Resolved:** implicit default. Top-level config belongs to vrf default (table 254). Can change later to explicit-only |
| Q4 | ~~Service socket binding~~ | ~~SO_BINDTODEVICE vs tcp_l3mdev_accept vs multiple listeners~~ | **Resolved:** SO_BINDTODEVICE. Per-socket, per-service, no global sysctl |
| Q5 | ~~VRF-specific sysctl~~ | ~~Per-VRF `net.ipv4.conf.<vrfdev>.forwarding` etc. managed by sysctl plugin or VRF orchestrator?~~ | **Resolved:** sysctl plugin with VRF context. Per-VRF device keys (e.g. `net.ipv4.conf.<vrfdev>.forwarding`) go through sysctl plugin as profile defaults keyed by VRF device name. Global conntrack sysctl (nf_conntrack_max, timeouts) stays under `system conntrack` (spec-cpe-4), not per-VRF |
| Q6 | EventBus per-VRF vs shared | Separate Bus per VRF (stronger isolation) vs shared Bus with topic scoping (simpler cross-VRF) | Leaning shared Bus with VRF-scoped topics |
| Q7 | ~~Conntrack isolation model~~ | ~~Network namespaces (full isolation) vs VRF devices (no conntrack isolation) vs conntrack zones (middle ground)~~ | **Resolved:** conntrack zones. Each VRF gets a zone ID (uint16). Firewall generates `ct zone set <N>` in raw/prerouting for VRF-bound interfaces. Gives per-VRF connection tracking isolation without namespace overhead. Helpers and nf_conntrack_max remain global. Per-VRF timeout overrides via nftables `ct timeout` objects. Full namespace isolation is out of scope but not architecturally blocked |

## Per-VRF Component Spawning

The VRF orchestrator spawns plugin instances using existing inprocess.go machinery.
Each component gets its own RunEngine call with VRF-scoped config:

```
VRF Orchestrator
│
├── vrf "default" (table 254, zone 0, no VRF device)
│   ├── spawn("bgp",        config=bgp_subtree,     vrf={name:"default", table:254, device:"", zone:0})
│   ├── spawn("interface",   config=iface_subtree,   vrf={name:"default", table:254, device:"", zone:0})
│   ├── spawn("firewall",    config=fw_subtree,      vrf={name:"default", table:254, device:"", zone:0})
│   ├── spawn("fib-kernel",  config=fib_subtree,     vrf={name:"default", table:254, device:"", zone:0})
│   ├── spawn("rib",         config=rib_subtree,     vrf={name:"default", table:254, device:"", zone:0})
│   ├── spawn("ssh",         config=ssh_subtree,     vrf={name:"default", table:254, device:"", zone:0})
│   └── spawn("ntp",         config=ntp_subtree,     vrf={name:"default", table:254, device:"", zone:0})
│
├── vrf "surfprotect" (table 100, zone 100, device "surfprotect")
│   ├── spawn("interface",    config=iface_subtree,  vrf={name:"surfprotect", table:100, device:"surfprotect", zone:100})
│   ├── spawn("staticroute",  config=static_subtree, vrf={name:"surfprotect", table:100, device:"surfprotect", zone:100})
│   └── spawn("fib-kernel",   config=fib_subtree,    vrf={name:"surfprotect", table:100, device:"surfprotect", zone:100})
│
└── cross-VRF (no VRF context, orchestrator-level)
    ├── policy routing (nftables + ip rules, steers flows between VRFs)
    └── route redistribution (EventBus cross-VRF subscriptions)
```

VRF context is delivered as config fields, not SDK API changes:

```json
{
    "vrf": { "name": "surfprotect", "table": 100, "device": "surfprotect", "zone": 100 },
    "interface": { "tun100": { ... } },
    "static": { ... }
}
```

Components read vrf.table or vrf.device from config. Components that don't need VRF
awareness ignore these fields. No SDK changes needed.

### Per-VRF component behaviour

| Component | VRF context usage |
|-----------|-------------------|
| **fibkernel** | Route.Table = vrf.table in netlink calls; owned state keyed by `(table, prefix)` (AC-9) |
| **fib-vpp** | Single shared `"ze-fib-vpp"` FIB source across all VRFs; `IPRouteV2.TableID = vrf.table`; `FibPath.TableID = NextHopTableID` (default `vrf.table`); owned IP/MPLS/SRv6 state keyed by `(table, prefix)`; stale sweep scoped to owned table(s); per-VRF `labelRoute.ipTableID` for Phase 9 L3VPN pop |
| **sysRIB** | Publishes to `rib/best-change/<vrf.name>/...` with explicit `BestChangeEntry.TableID` on every add, update, and withdraw (plus `NextHopTableID` for leaks) |
| **BGP** | Binds TCP sessions via SO_BINDTODEVICE(vrf.device) if non-default (mirrored Linux l3mdev VRF device for LCP TAP shadows on VPP) |
| **interfaces (kernel)** | Calls `ip link set <iface> master <vrf.device>` for non-default VRF; installs high-metric `unreachable 0.0.0.0/0` and `unreachable ::/0` in non-default tables; creates `veth` pairs for `interface cross-connect` (`port` x 2) and Linux `bridge` for 3+-VRF stitching (existing `interface veth` unchanged) |
| **interfaces (VPP)** | Creates/deletes IPv4+IPv6 tables (`ip_table_add_del`), binds/rebinds units and VLAN subinterfaces (`sw_interface_set_table`, removing addresses before rebind), separates tunnel/WireGuard inner VRF from outer underlay table ID, refuses WireGuard `fwmark`, mirrors VRFs onto Linux l3mdev devices for LCP TAP shadows, creates VPP `pipe` pairs for `interface cross-connect` (`port` x 2) and VPP bridge domains for `interface bridge` 3+-VRF stitching |
| **firewall (kernel)** | Table prefix `ze_<vrf.name>_` for non-default, `ze_` for default. Generates `ct zone set <vrf.zone>` in raw/prerouting for VRF-bound interfaces |
| **firewall (VPP)** | ACL tag `ze/ze_<vrf.name>_<table>/<chain>` (64-byte cap enforced at verify); `VrfID = vrf.table` on NAT44-ED bindings; refuses explicit `ct zone`, `ct timeout`, and `system conntrack` |
| **static routes (kernel)** | Route.Table = vrf.table; `next-table <vrf>` via Ze kernel `lwtunnel` patch (refused on stock distro kernels without capability) |
| **static routes (VPP)** | `IPRouteAddDel` in `vrf.table`; `FibPath.TableID` for intra-VRF resolution and native `next-table <vrf>` lookup paths (`SwIfIndex = ~0`, zero next-hop) |
| **SSH** | SO_BINDTODEVICE(vrf.device) on listener |
| **HTTPS API** | SO_BINDTODEVICE(vrf.device) on listener |
| **NTP** | SO_BINDTODEVICE(vrf.device) on dialer |
| **Prometheus** | Localhost (VRF-independent) or per-VRF |

### EventBus topic scoping

| Today | VRF-aware |
|-------|-----------|
| rib/best-change/bgp | rib/best-change/default/bgp |
| rib/replay-request | rib/replay-request/default |
| iface/created | iface/created/default |

VRF name inserted as path segment. Prefix matching still works:
- `rib/best-change/default/` catches all protocols in default VRF
- `rib/best-change/` catches all VRFs (useful for redistribution)

### VRF-aware socket helper

Shared utility in internal/core/vrfnet/:

```
vrfnet.Listen(ctx, vrfDevice, network, address) (net.Listener, error)
vrfnet.Dial(ctx, vrfDevice, network, address) (net.Conn, error)
```

Default VRF (empty device string): normal socket, no binding.
Non-default VRF: applies SO_BINDTODEVICE before connect/listen.

## Config Syntax

### Implicit default VRF (backwards compatible)

Top-level config belongs to vrf default (table 254). No wrapper needed:

```
bgp {
    router-id 82.219.0.154
    local { as 30740 }
    ...
}
interface eth0 { address 82.219.41.88/28; mtu 9000; }
interface lo { address 82.219.0.154/32; }
firewall { table wan { ... } }
ssh { listen-address 82.219.0.154; port 21982; }
ntp { server 82.219.4.30; server 82.219.4.31; }
```

### Explicit additional VRF

```
vrf surfprotect {
    table 100
    interface tun100 {
        encapsulation gre
        remote 82.219.26.116
        source-address 82.219.7.254
        mtu 8000
    }
    static {
        route 0.0.0.0/0 { interface tun100; }
    }
}
```

### Cross-VRF policy routing

Policy routing lives at top level, steering flows between VRFs:

```
policy {
    route surfprotect {
        interface "l2tp*"
        rule surfprotect-tcp {
            from { destination-port 80,443; protocol tcp; }
            then { vrf surfprotect; }  # resolves to table 100
        }
    }
}
```

### Route redistribution (future)

```
redistribute {
    from management to default {
        match { prefix-list mgmt-prefixes; }
    }
}
```

## Forward Compatibility of Phase 1 Specs

Phase 1 introduces a `routing-table` registry plugin (`spec-gap-2`) that maps names to kernel table IDs.
When VRF is implemented, the `routing-table` section stays: each VRF name must match a `routing-table` entry,
so the table ID lives in one place. The VRF orchestrator reads `routing-table` to get the table ID for each VRF.

| Phase 1 spec | VRF transition |
|---|---|
| spec-fw-8-lns-gaps | Firewall reactor receives VRF context in config. ze_ prefix unchanged for default VRF |
| spec-gap-2 routing-table | Kept as-is. VRF name must match a routing-table entry. `vrf surfprotect { ... }` requires `routing-table { surfprotect { id 100 } }`. Single source of name-to-table-ID mapping |
| spec-gap-2 static routes | Static routes already use named tables via registry. Inside a VRF, the `table` wrapper is implicit (VRF context provides the table name). Backend unchanged |
| spec-policy-routing | then { table 100 } becomes then { vrf surfprotect }. Resolves via routing-table registry. Same table, same fwmark + ip rule |

| spec-cpe-4 conntrack helpers | Global conntrack config (helpers, table-size, default timeouts) under `system conntrack`. Stays global when VRF is implemented: helpers are kernel modules (global), nf_conntrack_max is per-netns (global in Ze's single-netns model). Per-VRF conntrack isolation added later via conntrack zones (spec-vrf-8), per-VRF timeout overrides via nftables `ct timeout` objects in the firewall spec |

No Phase 1 work needs to be redone when VRF is implemented.

## Implementation Phases (full roadmap)

| Phase | Scope | Depends on | Blocks LNS? |
|-------|-------|------------|-------------|
| **Phase 1** (now) | Static routes with table ID, policy routing with fwmark, firewall gaps | Nothing | Yes |
| **Phase 2** | Hub multi-instance (spec-vrf-1) | Phase 1 | No |
| **Phase 3** | VRF device support in iface (`spec-vrf.md`) | Phase 2 | No |
| **Phase 4** | VRF orchestrator (spec-vrf-3) | Phase 3 | No |
| **Phase 5** | YANG/CLI VRF-aware dispatch (spec-vrf-4) | Phase 4 | No |
| **Phase 6** | VRF-aware services (spec-vrf-5) | Phase 4 | No |
| **Phase 7** | Dynamic VRF create/delete (spec-vrf-6) | Phase 5 | No |
| **Phase 8** | Route redistribution (spec-vrf-7) | Phase 4 | No |
| **Phase 9** | `vrf <name>` sugar in policy routing | Phase 4 | No |
| **Phase 10** | Conntrack zone isolation (spec-vrf-8) | Phase 4 + cpe-4 | No |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| (none at umbrella level -- tests live in the child specs vrf-1..vrf-8) | per child spec | hub multi-instance, VRF devices, orchestrator lifecycle, YANG/CLI dispatch, socket binding, dynamic create/delete, redistribution, conntrack zones | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| vrf-basic | `test/plugin/vrf-basic.ci` | Config with `vrf red { bgp { ... } }` spawns a per-VRF stack | |
| vrf-cli | `test/plugin/vrf-cli.ci` | `show vrf red rib status` reaches VRF red's RIB handler | |
| vrf-update | `test/plugin/vrf-update.ci` | BGP UPDATE on VRF red's peer lands in red's RIB only | |
| vrf-dynamic | `test/plugin/vrf-dynamic.ci` | `vrf add blue` creates a new stack at runtime | |
| vrf-leak-isolation | `test/qemu/vrf-leak-isolation.ci` | Kernel cross-VRF IPv4/IPv6 leak with unreachable default guard (no fallthrough to main) | |
| vrf-next-table-kernel | `test/qemu/vrf-next-table-kernel.ci` | Ze patched kernel `next-table <vrf>` LPM, cycle/depth drop, and stock-kernel capability refusal | |
| vpp-vrf-table-isolation | `test/vpp/vpp-vrf-table-isolation.ci` | VPP IPv4/IPv6 table create/bind/rebind-with-addresses/teardown and default drop isolation | |
| vpp-vrf-leak-and-next-table | `test/vpp/vpp-vrf-leak-and-next-table.ci` | VPP control-plane route leak (`FibPath.TableID` + `SwIfIndex`) and static `next-table <vrf>` loop/depth protection | |
| vrf-cross-connect | `test/qemu/vrf-cross-connect.ci` | Kernel `interface cross-connect` (2-VRF direct and 3-VRF via `interface bridge`) TTL decrement, ACL boundary, peering, and atomic teardown | |
| vpp-vrf-pipe-stitching | `test/vpp/vpp-vrf-pipe-stitching.ci` | VPP `interface cross-connect` (`pipe` pair: 2-VRF direct and 3-VRF via `interface bridge`) real-hop inter-VRF TTL decrement, ACL boundary, peering, and atomic teardown | |
| vpp-vrf-exact-or-reject | `test/vpp/vpp-vrf-exact-or-reject.ci` | Verify-time refusals on VPP for `policy route`, `routing rule`, `ct zone`/`ct timeout`/`system conntrack`, and WireGuard `fwmark` | |
| vpp-vrf-lcp-services | `test/vpp/vpp-vrf-lcp-services.ci` | VPP LCP TAP mirroring into Linux l3mdev VRF device (`SO_BINDTODEVICE` + `fib-kernel` beside `fib-vpp`) and refusal when LCP absent | |

### Interop Tests (MANDATORY for protocol features)
Per-VRF BGP is the existing BGP wire behavior scoped to an instance; the umbrella
changes no wire format. The child spec that touches session binding (vrf-5) re-runs
the existing BGP interop scenarios against a VRF-bound listener to prove no change.
Phase 7 (cross-VRF leaking) and Phase 9 (L3VPN PE, `spec-vrf-9-l3vpn.md`) run FRR
interop scenarios on both the Linux kernel backend and the VPP backend (verifying
per-VRF `labelRoute.ipTableID` egress pop on VPP and proving each test red with
VRF import reverted).

## Files to Modify

Umbrella scope; the detailed per-file lists live in the child specs.

- `internal/component/plugin/server/hub.go` - hub instantiable as independent instances (vrf-1)
- `internal/component/plugin/process/manager.go` - derived plugin names (`bgp:vrf-red`) and multiple instances (vrf-1)
- `internal/component/hub/hub.go` - orchestrator support for per-VRF hubs (vrf-1, vrf-3) <!-- doc-links: ignore (the orchestrator runtime was deleted in 8d92e9fab; the daemon entry point is runYANGConfig in cmd/ze/hub/main.go) -->
- `internal/component/iface/register.go` - VRF device creation and interface master binding entry (`spec-vrf.md`)
- `internal/component/sysrib/fibimport.go` and `internal/plugins/fib/kernel/nexthop_linux.go` - per-VRF TableID production and existing backend consumption (`spec-vrf.md`, coordinated with `plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md`)
- `internal/component/bgp/reactor/reactor.go` - constructor accepts a hub reference (vrf-3; the global-state analysis above shows no other reactor change is needed)

## Implementation Steps

The umbrella is implemented by executing the child specs in the dependency order of
the "Implementation Phases (full roadmap)" table below; each child follows the
standard TDD cycle (write test, fail, implement, pass) inside its own spec.

### /implement Stage Mapping
| /implement Stage | Spec Section |
|------------------|--------------|
| 1. Read spec | This file + the child spec being implemented |
| 2. Audit | Child Files / TDD sections |
| 3. Wiring phase | Wiring Test table (this file) + child wiring tables |
| 4. Implement (TDD) | Child implementation phases |
| 5-13 | Per child spec |
| 14. Present summary + close | Roll up child summaries into the umbrella learned summary at final closure |

### Implementation Phases
1. **vrf-1 hub multi-instance** - hub/ProcessManager multiple instances, colon naming; failing instantiation test first, then implement
2. **VRF devices (`spec-vrf.md`)** - `ip link add type vrf table N`, master binding, per-VRF sysctl
3. **vrf-3 orchestrator** - implicit default VRF, per-VRF component spawning, lifecycle
4. **vrf-4 YANG/CLI** - schema wrapping, `show vrf <name>` dispatch
5. **vrf-5 services / vrf-7 redistribution** - in parallel after vrf-3
6. **vrf-6 dynamic lifecycle / vrf-8 conntrack zones** - final hardening

### Failure Routing
| Failure | Route To |
|---------|----------|
| Child gate red | Fix in the owning child spec |
| Behavior mismatch with this umbrella's decisions | Re-read the Design Decisions table; update the child, not the invariant |
| 3 fix attempts fail | STOP. Report all 3 approaches. Ask user. |

## Design Insights

- All reactor globals are safe to share: pools, budgets, deadlines, message ID counter. Same process, same memory, no isolation needed.
- The reactor is already multi-instance ready. No refactoring needed -- just instantiate it N times.
- One process per component per VRF is simpler to understand and debug than shared-process multi-VRF state. Each plugin instance runs through the standard SDK 5-stage protocol.
- VRF deletion must carefully stop all child plugin instances, clean up kernel state (routes, rules, VRF device), and drain EventBus subscriptions.
- YANG wrapping is the key CLI enabler -- it makes VRF-scoped commands appear naturally in the schema tree without modifying any child module's YANG.
- The implicit default VRF is the key to backwards compatibility. Existing configs are valid VRF configs. Migration cost is zero.
- Policy routing and route redistribution are inherently cross-VRF. They sit outside the VRF hierarchy, operating on the seams between routing domains.
- SO_BINDTODEVICE is the right mechanism for service VRF binding: per-socket, per-service, no global sysctl changes.
- For the LNS, the surfprotect VRF needs no services (no SSH, no BGP). Only interfaces, static routes, and fibkernel. The VRF orchestrator only spawns the components that have config in that VRF block.
- Conntrack zones (uint16) give per-VRF connection tracking isolation without network namespaces. The firewall assigns `ct zone set <N>` in raw/prerouting for each VRF's interfaces. This means the same 5-tuple in two VRFs is tracked as two independent connections. Zone 0 is the default VRF. Zone ID can default to the routing table ID (both uint, both per-VRF, natural 1:1 mapping) or be explicitly configured.
- Conntrack helpers (modprobe) and nf_conntrack_max are global (per-netns, and Ze uses one netns). They belong under `system conntrack`, not per-VRF. Per-VRF timeout overrides are possible via nftables `ct timeout` objects assigned per firewall chain, which is a firewall feature, not a system config feature.
- Network namespaces remain an option for hard isolation if the market demands it (regulatory, multi-tenant). The architecture does not block this: a future `vrf <name> { isolation namespace; }` could switch the backend from VRF device to netns. But the process model implications are significant (separate sockets, separate conntrack, separate sysctl) and would be a separate design effort.

## Review Gate

<!-- BLOCKING (ai/rules/planning.md Review Gate). Filled by /ze-implement's /ze-review gate: -->
<!-- the final review before closure, run AFTER the inline critical/security/doc reviews, over the complete diff. -->
<!-- Every BLOCKER and ISSUE (severity > NOTE) must be fixed, then re-run /ze-review. -->
<!-- Loop until the review returns 0 BLOCKER/0 ISSUE (only NOTEs, or nothing). Paste the final clean run. -->
<!-- NOTE-only findings do not block — record them and proceed. -->

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|
|   | BLOCKER / ISSUE / NOTE | [what /ze-review reported] | file:line | fixed in <commit/line> / deferred (id) / acknowledged |

### Fixes applied
- [short bullet per BLOCKER/ISSUE, naming the file and change]

### Run 2+ (re-runs until clean)
<!-- Add a new block per re-run. Final run MUST show zero BLOCKER/ISSUE. -->
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Final status
- [ ] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [ ] All NOTEs recorded above (or explicitly "none")

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-35 all demonstrated (across the child specs vrf-1..vrf-9 and `spec-fib-nexthop-objects-vpp-metric.md` AC-9)
- [ ] Wiring Test table complete -- every row has a concrete `.ci` test, none deferred
- [ ] `./le verify worktree` passes (lint + all ze tests) after each child lands
- [ ] Feature code integrated (`internal/*`) and reachable from the config/CLI entry points
- [ ] Backwards compatibility proven: config with no VRF block behaves exactly as today (AC-3)

### TDD
<!-- Umbrella owns no executable code; these items are satisfied per child spec
     (vrf-1..vrf-8), each pasting its own failing/passing output. -->
- [ ] Tests written (per child spec)
- [ ] Tests FAIL (paste output in each child)
- [ ] Tests PASS (paste output in each child)
- [ ] Functional tests for end-to-end behavior (`test/plugin/vrf-*.ci`)

### Completion (BLOCKING -- before final umbrella closure)
- [ ] All child specs closed
- [ ] Write learned summary to `plan/learned/NNN-vrf-0-umbrella.md`
- [ ] Two-commit closure per `ai/rules/planning.md`
