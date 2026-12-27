# Spec: vrf-8a-l3vpn-dataplane -- MPLS L3VPN dataplane on Linux kernel and VPP

| Field | Value |
|-------|-------|
| Status | verification |
| Scope | plugin |
| Priority | P3 |
| Subsystem | mpls |
| Release reason | MPLS L3VPN is post-release (`spec-vrf-0-umbrella.md`); Phase 8a delivers label-pop-into-VRF and `[transport, vpn]` label stacking ahead of the Phase 8b PE control plane. |
| RFC gaps | - |
| Depends | spec-vrf-4-protocols-and-services.md |
| Phase | 8a |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition

- **Verdict:** `REWORK`
- **Baseline:** `355b54a912 (2026-12-21)` -> current `HEAD` `329680202a`
- **Summary of drift:** Multi-label MPLS push into Linux VRF tables `1000..1999` and VPP VRF IP tables (`vppTableOf` + `vppChangeOf` + `addMPLSRoute` + `dumpPushForwarding` + `fib-vrf-table.ci` / `vpp-fib-vrf-table.ci`) has already landed on `main`. The skeleton named only `internal/plugins/fib/kernel/` and `internal/plugins/fib/vpp/mpls.go`; completing Phase 8a without touching files owned by concurrent VRF specs requires five subsystem scopes:
  1. `internal/core/mplsfib`: `validateEntryKey` currently rejects `OpPop` when `TableID != 0`. It must allow `OpPop` with `TableID` in `networkinstance.DefaultTableID` (`254`) or a valid VRF table (`1000..1999`) when `!NextHop.IsValid()`, while keeping `OpSwap` restricted to `TableID == 0` and keeping table `0` pushes refused.
  2. `internal/component/sysrib`: `nhResolver.Resolve` (`nhresolver.go`) and `resolveMember` (`sysrib.go`) resolve VRF recursive paths using `gatewayTable(table, path.NextHopTableID)` (`254`) without collecting table-0 transport labels (`path.Labels` or LDP FEC bindings via `ldpLookup`), stacking `[transport, vpn]`, or cascading LDP binding changes to VRF dependents in `ldp_binding.go`.
  3. `internal/plugins/fib/kernel`: `handleMPLSEntry` checks RSVP bypass table marks (`0x5a000000/0xffff0000`) on ALL `TableID != 0` entries (rejecting `OpPop` with `TableID` in `1000..1999`), and `netlinkBackend.addMPLSSwap` hardcodes `lo` when `!nextHop.IsValid()`.
  4. `internal/component/mpls`: `forwarding_linux.go` does not resolve `RTA_OIF` `*netlink.Vrf` links back to `Entry.TableID` on VRF `OpPop` routes.
  5. `internal/plugins/fib/vpp`: `govppMPLSBackend.addLabelRoutes` (`mpls.go`) unconditionally overwrites `r.ipTableID = b.tableID`, `addLabelEntryLocked` (`mplsentry.go`) never sets `ipTableID` (or `hasIPTable`) on `OpPop` entries, and `dumpLabelForwarding` (`mplsforwarding.go`) does not report `TableID` when an explicit `pop` path carries `MrPaths[0].TableID` in `iprule.VRFTables`.

## Task

Phase 8a child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Owns the MPLS L3VPN dataplane forwarding primitives on both Linux kernel and VPP ahead of the Phase 8b PE control plane (`spec-vrf-8b-l3vpn-pe.md`), strictly within these disjoint boundaries:

1. **Ingress label-pop-into-VRF (`(mpls-fib, entry)` `OpPop` with `TableID`):**
   - Accept `mplsfib.Entry` `OpPop` with `!NextHop.IsValid()` and `TableID` in `{0, 254, 1000..1999}` (`networkinstance.ValidateRouteTable(e.TableID) == nil` when `TableID != 0`), representing per-VRF DEAG label pop into that Linux kernel VRF routing table or VPP VRF IP table. Keep `OpSwap` restricted to `TableID == 0`.
   - **Linux kernel (`internal/plugins/fib/kernel` + `internal/component/mpls`):** scope RSVP bypass context-table checks (`0x5a000000/0xffff0000`) to `OpPush` only, resolve the target `*netlink.Vrf` master device (`vrf.Table == popTableID`, fail closed if 0 or >1 matches) as `LinkIndex` for VRF `OpPop` (keeping `lo` for table `0`/`254`), and map `*netlink.Vrf` `LinkIndex` back to `Entry.TableID` in `show mpls forwarding`.
   - **VPP (`internal/plugins/fib/vpp`):** when `e.TableID != 0`, translate `e.TableID` via `vppTableOf(e.TableID, f.srv6TableID)` into VPP `ipTableID` (`TableID == 0` leaves `hasIPTable: false` so `addLabelRoutes` keeps `b.tableID` = `f.ipTableID`, avoiding `ValidateRouteTable(0)` refusal), pass `hasIPTable: true` on `labelRoute`, preserve explicit `r.ipTableID` in `govppMPLSBackend.addLabelRoutes` (no unconditional overwrite by `b.tableID`), and report VRF `TableID` on DEAG `pop` routes in `dumpLabelForwarding`.
2. **Egress `[transport, vpn]` two-label stacking (`internal/component/sysrib` -> `(system-rib, best-change)`):**
   - When a VRF route (`table != DefaultTableID`) carries imposed VPN labels (`len(path.Labels) > 0`) and resolves its recursive next hop in `gatewayTable(table, path.NextHopTableID) == networkinstance.DefaultTableID` (`254`), collect underlay transport labels in table `254` (table-254 labeled routes stripped of implicit null `3`, or LDP FEC bindings via `ldpLabelForNextHop` for `protocolLDPDecoratable` ordinary unicast hops), stack `[transport..., vpn...]` outermost-first, enforce `mplsfib.MaxLabelStack` (warning + dropping unusable member rather than truncating), and cascade LDP binding add/change/withdraw events to dependent VRF routes.

**Explicit Non-Goals (Disjoint Boundaries):** No BGP L3VPN `1/128` or `2/128` control plane (Phase 8b); no new VPP `ip_table` lifecycle or LCP bindings (`spec-vrf.md`); no `next-table` / policyroute leakage (`spec-vrf-6-redistribution.md`); no edits to `internal/test/cli/cmd_vpp_stub*.go` (`spec-finish-vpp-stub`) or `4c`.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/mpls/mpls-kernel.md` - Linux MPLS forwarding, context tables, VPP label ownership
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - VPP route and label ownership
- [ ] `docs/architecture/rib/unified-locrib.md` - System-RIB `nhResolver` and LDP label decoration
- [ ] `docs/research/vpp-deployment-reference.md` - VPP v26.06 FIB table / MPLS API facts

### RFC Summaries
- [ ] `standards/rfc/short/rfc3032.md` - MPLS label stack encoding and egress label pop protocol identification
- [ ] `standards/rfc/short/rfc4364.md` - BGP/MPLS IP VPNs forwarding model (`[transport, vpn]` push and VRF DEAG pop)

## Current Behavior

**Source files read:**
- `internal/core/mplsfib/label.go`: `validateEntryKey` refuses `OpPop` whenever `e.TableID != 0` (`"mpls-fib: swap/pop require table zero"`).
- `internal/component/sysrib/nhresolver.go`, `sysrib.go`, `ldp_binding.go`: `nhResolver.Resolve` walks table-254 recursive hops without collecting transport labels; `resolveMember` replaces implicit null `3` on `path.Labels` directly without prepending transport labels; `applyLabelBindings` notifies only `table == 254` routes.
- `internal/plugins/fib/kernel/mplsentry.go`, `mplsentry_linux.go`: `handleMPLSEntry` enforces `0x5a000000/0xffff0000` context-table marks on ALL `e.TableID != 0` entries; `netlinkBackend.addMPLSSwap` assigns `LinkIndex = lo` for every invalid `nextHop`.
- `internal/component/mpls/forwarding_linux.go`: `dumpMPLSRoutes` reports `TableID` only on `AF_INET`/`AF_INET6` push routes via `appendPushEntries`, leaving VRF `AF_MPLS` pop `TableID` nil.
- `internal/plugins/fib/vpp/mpls.go`, `mplsentry.go`, `mplsforwarding.go`: `addLabelRoutes` unconditionally sets `r.ipTableID = b.tableID`; `addLabelEntryLocked` never sets `ipTableID` on `OpPop`; `dumpLabelForwarding` does not populate `TableID` on VRF DEAG `pop` routes.

**Behavior to preserve:**
- Table-0 IP pushes continue flowing through `sysrib` (`OpPush` with `TableID == 0` stays refused in `mplsfib`).
- `OpSwap` stays strictly in global MPLS space (`TableID == 0`); RSVP bypass `OpPush` stays confined to `0x5a000000/0xffff0000`.
- Default-table (`0`/`254`) `OpPop` keeps using `lo` in Linux and `f.ipTableID` in VPP, with `TableID == nil` in default-table forwarding output.
- Already-landed VRF push plumbing (`buildRichRoute`, `addMPLSRoute`, `vppTableOf`/`vppChangeOf`, `dumpPushForwarding`) stays intact.

**Behavior to change:**
- `mplsfib.validateEntryKey` accepts `OpPop` with valid VRF/default `TableID` (`254`, `1000..1999`) when `!NextHop.IsValid()`.
- `sysrib` collects table-254 transport labels (labeled routes or LDP FEC bindings), stacks `[transport, vpn]` outermost-first on VRF cross-table routes, enforces `MaxLabelStack`, and cascades LDP changes to VRF dependents.
- `fib-kernel` installs VRF `OpPop` onto the owning `*netlink.Vrf` `l3mdev` (fail-closed if missing/ambiguous) and `component/mpls` reads `TableID` back.
- `fib-vpp` preserves per-instance `labelRoute.ipTableID` (`hasIPTable`) mapped via `vppTableOf(e.TableID)` and reports VRF `TableID` in `dumpLabelForwarding`.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|---|---|---|---|
| `mplsfib.validateEntryKey` | `internal/core/mplsfib/label.go::validateEntryKey` | Rejects all `OpSwap`/`OpPop` with `TableID != 0` | Extends: splits `OpPop` to permit `!NextHop.IsValid()` + `networkinstance.ValidateRouteTable(TableID) == nil`, keeping `OpSwap` at `0` |
| `sysrib.nhResolver` & `resolveMember` | `internal/component/sysrib/{nhresolver.go,sysrib.go,ldp_binding.go}` | Cross-table VRF NH resolution without underlay transport label collection or LDP VRF cascade | Extends: adds `ResolveWithTransport`, `[transport, vpn]` stacking in `resolveMemberWithLDP`, `MaxLabelStack` guard, and LDP cascade to VRF dependents |
| `fib-kernel` MPLS entry & netlink backend | `internal/plugins/fib/kernel/{mplsentry.go,mplsentry_linux.go}` | Requires `0x5a000000` bypass mark for all `TableID != 0`; uses `lo` for all unaddressed pops | Extends: scopes bypass mark check to `OpPush`; resolves `*netlink.Vrf` `LinkIndex` in `addMPLSSwap` for VRF `OpPop` |
| `component/mpls` forwarding reader | `internal/component/mpls/forwarding_linux.go::dumpMPLSRoutes` | Sets `TableID` only on push routes (`appendPushEntries`) | Extends: maps `*netlink.Vrf` `LinkIndex` -> `Entry.TableID` on `AF_MPLS` VRF `OpPop` routes |
| `fib-vpp` MPLS label writer & dump | `internal/plugins/fib/vpp/{mpls.go,mplsentry.go,mplsforwarding.go}` | `addLabelRoutes` overwrites `r.ipTableID = b.tableID`; `addLabelEntryLocked` leaves `ipTableID` `0` | Extends: adds `hasIPTable bool` on `labelRoute`, maps `e.TableID` via `vppTableOf`, and reports VRF `TableID` on DEAG `pop` in `dumpLabelForwarding` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads; covers all 5 `## Subsystems changed` directories | "A command is declared once and reaches every interface." | agrees | Uses existing `show mpls forwarding` command schema and event schemas (`Entry.TableID`, `Labels`) with no duplicate command definitions. |
| `docs/architecture/mpls/mpls-kernel.md` | Label entries on VPP | `internal/core/mplsfib`, `internal/plugins/fib/kernel`, `internal/component/mpls`, `internal/plugins/fib/vpp` | "It programs MPLS table 0, the label space every MPLS-enabled VPP interface looks up" | agrees | MPLS table 0 stays the single global MPLS lookup table on VPP. |
| `docs/architecture/mpls/mpls-kernel.md` | Constraint: strict reverse path filtering drops an egress pop | `internal/plugins/fib/kernel/mplsentry_linux.go` | "An egress pop with no next hop is an `AF_MPLS` route out of `lo`, so Linux puts the popped IPv4 packet back into IP receive on `lo`." | departs | VRF egress `OpPop` (`TableID` in `1000..1999`) installs out of `*netlink.Vrf` (`l3mdev`) rather than `lo`; default-table (`0`/`254`) egress pop keeps `lo`. Phase 5 updates this section. |
| `docs/architecture/mpls/mpls-kernel.md` | Label entries on VPP | `internal/plugins/fib/vpp/mpls.go`, `mplsentry.go` | "VPP looks the next hop of such a path up in the IP table the path names, so a swap and a pop via N name the one `fib.vpp.table-id` names, as an egress pop does. Label entries belong to the default network instance, whose routes are there." | departs | VRF egress `OpPop` (`TableID` in `1000..1999`) sets `FibPath.TableID` to `vppTableOf(e.TableID, srv6TableID)` via `hasIPTable: true`, while `TableID == 0` pops keep `fib.vpp.table-id`. Phase 5 updates this section. |
| `docs/architecture/mpls/mpls-kernel.md` | Operator surface | `internal/component/mpls/forwarding_linux.go`, `internal/plugins/fib/vpp/mplsforwarding.go` | "Swap and pop rows carry no `table-id`: their label is looked up in the one kernel label table." | departs | `show mpls forwarding` reports `table-id` on VRF `OpPop` rows on both Linux (`*netlink.Vrf` table) and VPP (`MrPaths[0].TableID` in `iprule.VRFTables`). Phase 5 updates this section. |
| `docs/architecture/mpls/mpls-kernel.md` | Facts | `internal/plugins/fib/kernel/mplsentry_linux.go` | "Linux `AF_MPLS` pop routes whose `RTA_OIF` resolves to a VRF master device (`*netlink.Vrf`) strip the bottom MPLS label and perform IPv4/IPv6 FIB lookup in that VRF routing table, whereas `lo` egress pops look up in the main routing table." | agrees | `fib-kernel` installs VRF `OpPop` (`TableID` in `1000..1999`) onto the target `*netlink.Vrf` interface index; settled by `TestMPLSIntegration_L3VPN` and `ni-l3vpn-dataplane.ci` on Ze Linux kernel `7.4.0-ze`. |
| `docs/architecture/mpls/mpls-kernel.md` | Facts | `internal/plugins/fib/vpp/mpls.go` | "In VPP v26.06 (`mpls_route_add_del`), an EOS=1 MPLS `pop` route whose unicast `FibPath` carries `SwIfIndex = ~0`, `NLabels = 1` (`implicitNullLabel` 3), and `FibPath.TableID = vrfIPTable` acts as a DEAG lookup path that pops the VPN label and routes the inner IPv4/IPv6 packet in VPP IP table `vrfIPTable` when that table exists." | agrees | `fib-vpp` installs VRF `OpPop` with `hasIPTable: true` and `ipTableID = vppTableOf(e.TableID)`; settled by live VPP `v26.06` deployment test and `vpp-ni-l3vpn-dataplane.ci` on `Rex Claude`. |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/sysrib/{nhresolver.go,sysrib.go,ldp_binding.go}` | "A route of another table gets no LDP label, and neither does a path whose next hop is looked up in another table, because the LDP session and its peers' addresses belong to the main table." | departs | For cross-table VRF L3VPN routes (`table != 254`, `len(path.Labels) > 0`, `gatewayTable == 254`), `sysrib` collects table-254 LDP transport labels via `ResolveWithTransport` to stack `[transport..., vpn...]` outermost-first and cascades table-254 LDP changes to VRF dependents (`unlabeled` non-main routes still receive no direct LDP label). Phase 5 updates this section. |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | Facts | `internal/plugins/fib/vpp` `// Design:` and `// source:` | "GoVPP's binding of VPP's FIB path carries a table id (`FibPath.TableID`, wire name `table_id`)." | agrees | `fib-vpp` writes the mapped VRF `ipTableID` into `FibPath.TableID` on `labelPath` for VRF DEAG pop lookup (`SwIfIndex = ~0`). |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | Facts | `internal/plugins/fib/vpp` `// Design:` and `// source:` | "VPP looks a path's next hop up in the IP table the path's `table_id` names only when the path names no interface (`sw_if_index` is all ones), and it refuses a table it does not hold. A path that names an interface leaves by that interface, and VPP does not consult its `table_id`." | agrees | `labelPath` sets `SwIfIndex = noInterface` (`^uint32(0)`) so VPP consults `FibPath.TableID` for VRF lookup on EOS=1 DEAG pops, and `delLabelRoutes` deletes by label/EOS without needing the IP table to remain. |
| `docs/research/vpp-deployment-reference.md` | Facts | `internal/plugins/fib/vpp/mpls.go` | "In VPP v26.06 (`src/vnet/interface_api.c`, `src/vnet/ip/ip_api.c`, `/usr/include/vnet/error.h`), `vl_api_sw_interface_set_table_t_handler` calls `ip_table_bind`, returning `VNET_API_ERROR_NO_SUCH_FIB` when the target table does not exist and `VNET_API_ERROR_ADDRESS_FOUND_FOR_INTERFACE` (`-114`) when `foreach_ip_interface_address` finds any IP address already on the interface before calling `fib_table_bind`/`mfib_table_bind`; `vl_api_ip_table_add_del_t_handler` creates (`ip_table_create`, `is_api=1`, `create_mfib=1`) or deletes (`ip_table_delete`) an IPv4 or IPv6 FIB table." | agrees | `fib-vpp` relies on VPP IP tables already created for configured VRF tables (`ip_table_add_del` / `vppTableOf`) when terminating MPLS labels into VRF IP lookup. |
| `standards/rfc/short/rfc3032.md` | Compliance Checklist | derived governing standard for `internal/plugins/fib/{kernel,vpp}` and `internal/core/mplsfib` (`RFC3032-2.2-1`) | "[RFC3032-2.2-1] [MUST] This means that the identity of the network layer protocol must be inferable from the value of the label which is popped from the bottom of the stack, possibly along with the contents of the network layer header itself. (S2.2)" | agrees | Linux VRF `l3mdev` pop and VPP DEAG `pop` route both identify the inner IPv4/IPv6 header at bottom-of-stack (`eos=1` sets `MrEosProto` from FEC/IP header); Phase 5 tests prove live packet delivery. |
| `standards/rfc/short/rfc4364.md` | Compliance Checklist | RFC summary for BGP/MPLS IP VPNs (`internal/component/sysrib`, `internal/plugins/fib/`) | "[RFC4364-4.3.2-1] [MUST] To ensure interoperability among systems that implement this VPN architecture using MPLS label switched paths as the tunneling technology, all such systems MUST support Label Distribution Protocol (LDP) [MPLS-LDP]. (§4.3.2)" | agrees | `sysrib` consumes LDP bindings (`ldpLabelForNextHop`) to stack `[ldp_transport, vpn]` outermost-first on egress VRF routes and cascades LDP changes to VRF dependents. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | primary design doc of internal/component/sysrib (2026-12-16) | "The RIB code the reactor code are based on the same commit c" | agrees | L3VPN stacking stays inside built-in sysrib without external-plugin family decode changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to internal/core/mplsfib/events.go and internal/component/sysrib/events/events.go (2026-11-23) | "with a reason, and a plugin identity is authorized by a prof" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to internal/core/mplsfib/events.go and internal/component/sysrib/events/events.go (2026-11-25) | "Engine-to-plugin event delivery never drops events on queue" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to internal/core/mplsfib/events.go and internal/component/sysrib/events/events.go (2026-11-28) | "At boot, a plugin that only an optional dependency edge load" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to internal/core/mplsfib/events.go and internal/component/sysrib/events/events.go (2026-12-06) | "external endpoint, so only migrated ExaBGP scripts may origi" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-08-21) | "The pipe wins: a command path names the subject and stops; s" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-11-30) | "keys and views join the command's on that line and no other" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-01) | "When BGP graceful restart is enabled, reserve storage for it" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-06) | "output, a record holding scalar keys beside a nested list re" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-08) | "'s declared pipes away from sibling" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-06) | "), MTU, MAC address, and interface/IP migration are declarat" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-08) | "stay: they change the machine's state directly, in place of" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-07) | "Each operational subject owns one rich, logically nested dat" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-07) | "are standard pipe commands across subjects. Server-side inde" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-07) | ") fits the terminal horizontally. Ze uses horizontal columns" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-08) | "or anywhere in Ze. Every operational answer uses lists of ro" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-11-24) | "peer-row commands: Carry both fields with distinct meanings" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-17) | ") nested attribute lookup. Amended 2026-12-17 by spec-show-r" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-09) | "key types). The plugin declares it where it registers its pi" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-09) | "and each gives the same answer as its pipe form. The word is" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-09) | "groups: the dispatcher recognises a modifier group's words f" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-10) | "keys, the type of the key's value, and has its default key" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-10) | "are accepted nowhere and named by no message (the 2026-12-13" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-13) | "Before the first release Ze owes no backward compatibility t" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-10) | "A command may not register a view (a pipe operation or a pip" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-11) | "runs the RIB command. It is a warning and never a refusal: t" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-12) | "is an IP form and only an IP form, as on other routers, wher" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-12) | "limit family ipv4/unicast .. the status output would be pass" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-14) | "itself becomes a branch whose words are only its child subje" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-14) | "answers the whole BGP data (the speaker figures and the rest" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-14) | "on Junos, IOS XR, EOS, FRR and the others): the speaker head" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-14) | "when it is established, that peer's active, received, accept" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-15) | "as the peer rows do under the second 2026-12-14 row above. S" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-17) | "and offline CLI tables) print those exact keys rather than r" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-19) | "This supersedes the key spelling in the two 2026-12-14 decis" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-19) | "matching one remote IPv4 or IPv6 address. A peer must match" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-19) | "This clarifies the first decision of this date. Thomas said" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-19) | "selects a configured name only. A remote address, list or ad" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/api/commands.md` | Design decisions | Design page of internal/component/sysrib/cmd_show.go and internal/component/mpls/show_forwarding.go (2026-12-21) | "This is an agent's design, made under Thomas's order to fix" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-23) | "A commit fails when it configures a feature that programs on" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-23) | "A configuration that holds such a mismatch is refused at dae" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-23) | "The VPP firewall verifier, not a YANG annotation, decides wh" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-23) | "annotation names are the same word. A second implementation" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-23) | "I would think that all the rewrite should be in the prefix e" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-04) | "policy { statement <name> { rule <name> { when { ... } set {" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-23) | "Option A: Built-in BGP engine step appended at config compil" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-23) | "Option A: Provenance check on raw overrides (like MED): skip" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-04) | "are refused on import chains at config load. Selected by Tho" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-23) | "Option A: Trailing next-hop:auto applies to forwarded routes" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-23) | "displays every extra chain member alongside the operator's w" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-26) | "entry with no certificate to present, and a looking-glass ad" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-26) | "(voice-transcribed). The reason is the one of the row above" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-29) | "The two rows of 2026-11-26 above hold for the additional ser" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-30) | "is accepted, with a doctor warning about the risk. Each esse" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-30) | "with its fixes; a commit of the corrected config brings ze i" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-14) | "Keep existing plugin failure handling. This supersedes both" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-30) | "A peer added after the load is safe: it starts with its wate" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-18) | ") choose their peers under the lock, release it, and then wr" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-01) | "An incomplete BGP peer definition, an undecodable peer famil" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-01) | "An accepted configuration commit retries every BGP neighbour" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-04) | "), and a single member is still written bare. This was chose" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-11-28) | ") when the resolved next hop matches the advertising peer (R" | agrees | VRF [transport, vpn] stacking extends sysrib alongside table-0 LDP/RSVP/SR flows while VRF OpPop stays on (mpls-fib, entry). |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-09) | "may name them with no definition. An operator profile with t" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-11) | "bounds, or matches its exact length when neither is set, and" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-22) | "which names both neighbors and the fix. Approved by Thomas i" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-23) | ") left out because its configuration was refused, and refusi" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-24) | "The two 2026-11-26 and 2026-11-29 rows above stand with the" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/core-design.md` | Design decisions | Design page of core/plugin/fib architecture (2026-12-27) | "By default a long-lived stale route is to be withheld from e" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/core/mplsfib and internal/component/sysrib (2026-12-04) | "the web config view), the hierarchical printer drops the bra" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/core/mplsfib and internal/component/sysrib (2026-12-04) | "A list the printer groups into one multi-entry block prints" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/core/mplsfib and internal/component/sysrib (2026-12-05) | "draws the hint on its line. Thomas was asked what the view u" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/core/mplsfib and internal/component/sysrib (2026-12-05) | "and the editor and every other door refuse the command that" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/core/mplsfib and internal/component/sysrib (2026-12-08) | "which edits the stored config through the daemon. A loose fi" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/core/mplsfib and internal/component/sysrib (2026-12-18) | "which bound the password to another address, is removed befo" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/core/mplsfib and internal/component/sysrib (2026-12-23) | "The reason is that a peer Ze does not run was otherwise admi" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/core/mplsfib and internal/component/sysrib (2026-12-25) | "reads leaves down only the peers that route reaches, and eac" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/cli/command-completion.md` | Design decisions | anchored to internal/component/sysrib/cmd_show.go (2026-12-10) | "enumerates the registered families. A key that declares no v" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | anchored to internal/component/sysrib (2026-12-04) | "The RIB owes no order between different prefixes it sends to" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/sysrib/register.go (2026-12-13) | "Start interfaces first, then configured SSH independently of" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/sysrib/register.go (2026-12-13) | "Start eligible routing protocols in ascending order of confi" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/sysrib/register.go (2026-12-13) | "Start configured SSH without waiting for VPP firewall progra" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/sysrib/register.go (2026-12-13) | "Stagger eligible routing protocol starts by one second, star" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/sysrib/register.go (2026-12-14) | "The three ordering decisions of 2026-12-13 govern configurat" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/sysrib/register.go (2026-12-14) | "Order BGP in the routing configuration apply sequence by" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | anchored to internal/plugins/fib/kernel/mplsentry.go (2026-12-04) | "When a primary link fails, fib-kernel itself rewrites each p" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | anchored to internal/plugins/fib/kernel/mplsentry.go (2026-12-04) | "), and fib-kernel reports the backups it holds armed and the" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "Ze refuses to run VPP unmanaged. When VPP is external, the o" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "Ze knows how to manage and restart an external VPP: through" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "After a failure, when the VPP process is alive, forwarding c" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "When VPP could have crashed or stopped forwarding, Ze reflec" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "One timer: the alive test and the loss declaration use the s" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "As soon as a loss is declared, Ze makes sure the process is" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "has exactly two forms. (1) Inside the single timer Ze reconn" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "Blackholing during the restart is accepted. Routes are withd" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "systemd configuration: Ze cannot be sure that an OS update w" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "Two limits. The alive test and the loss declaration use the" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "). Inside the reconnect-and-verify limit, the same pidfd-pro" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "A recovery deadline and a crash-loop limit (N restarts insid" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "After a withdrawal Ze keeps retrying recovery with a growing" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "The VPP loss itself triggers no withdrawal: no VPP-backed in" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-23) | "We should report but not refuse if the customers have change" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-28) | "Ze's own VPP build is always installed with Ze: no installat" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-28) | "Ze starts only its own VPP, the one installed with Ze. When" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-28) | "Every Ze patch is ported to VPP version 26, and that one ver" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-28) | "Every appliance image carries Ze's VPP, test images included" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-28) | "changes, (A) nFPM stays, the package follows Debian Policy f" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-11-28) | "VPP is post-release. The first release ships the Linux kerne" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-12-24) | "Ze starts VPP only in a way that it controls: it spawns the" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-12-24) | "Who starts VPP and which VPP runs are two questions. Ze cont" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-12-24) | "program carries Ze's VPP and the hashes of its files, so one" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-12-24) | "Without Ze's own VPP, Ze refuses to run the VPP backend. In" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-12-24) | "On Debian or RPM or all other things we want to keep the sam" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-12-24) | "We changed the requirement because the patching situation of" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-12-24) | "The time between two tries to start VPP doubles, up to a max" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Design page of internal/plugins/fib/vpp/mpls.go (2026-12-24) | "After a withdrawal for repeated crashes, the VPP-backed inte" | agrees | Preserved unchanged: L3VPN dataplane adds MPLS VRF pop and [transport, vpn] stacking only. |

## Data Flow

### Entry Point
- `(mpls-fib, entry)` (`mplsfib.Batch` / `mplsfib.Entry` with `OpPop`, optional `TableID`, invalid `NextHop`, `FEC` identifying IPv4/IPv6 inner family).
- `(system-rib, best-change)` / `locrib.Path` (`Labels []uint32`, `NextHop`, `NextHopTableID`).

### Transformation Path
1. **Ingress VPN label pop-into-VRF:** `mplsfib.ValidateEntry` validates `OpPop` (`TableID == 0 || networkinstance.ValidateRouteTable(TableID) == nil`, `!NextHop.IsValid()`, `InLabel <= MaxLabel`) -> `fib-kernel` resolves `*netlink.Vrf` `LinkIndex` for VRF `TableID` (`lo` for `0`/`254`) and installs `AF_MPLS` pop route; `fib-vpp` maps `vppTableOf(e.TableID, f.srv6TableID)` -> `labelRoute{ipTableID, hasIPTable: true}` -> `MplsRouteAddDel` (`MrTableID: 0`, `SwIfIndex: ~0`, `FibPath.TableID: ipTableID`).
2. **Egress `[transport, vpn]` stacking:** VRF route in `sysrib` (`Labels: [vpn]`, `NextHopTableID: 254`) triggers `nhResolver.ResolveWithTransport(path.NextHop, s.ldpLabelForNextHop)` against table `254`, collecting table-254 labeled routes or LDP FEC labels outermost-first -> `resolveMemberWithLDP` strips `3` from `path.Labels` and prepends `TransportLabels` -> emits `(system-rib, best-change)` in VRF `TableID` with `Labels: [transport..., vpn...]` -> existing Linux `buildRichRoute`/`buildMPLSEncap` or VPP `addMPLSRoute` installs multi-label push in VRF table.
3. **Readback:** `component/mpls/forwarding_linux.go` maps `AF_MPLS` pop `LinkIndex` via `*netlink.Vrf` table map to `ForwardingEntry.TableID`; `fib/vpp/mplsforwarding.go` maps VPP DEAG `pop` `MrPaths[0].TableID` in `iprule.VRFTables` to `ForwardingEntry.TableID`.

### Boundaries Crossed
| Boundary | How | Verified |
|---|---|---|
| MPLS producer <-> `mplsfib` <-> `fib-kernel` / `fib-vpp` | Existing `(mpls-fib, entry)` JSON/EventBus event (`Entry.TableID` already on wire) | Verified (`TestMPLSIntegration_L3VPN`, `TestVPPL3VPNDeployment`, `ni-l3vpn-dataplane.ci`, `vpp-ni-l3vpn-dataplane.ci`) |
| Loc-RIB / LDP <-> `sysrib` <-> `fib-kernel` / `fib-vpp` | Existing `(system-rib, best-change)` (`Labels []uint32` and `TableID` already on wire) | Verified (`TestL3VPNStacking`, `ni-l3vpn-dataplane.ci`, `vpp-ni-l3vpn-dataplane.ci`) |

### Changed-Wire Census

No wire format, field, or JSON/RPC schema changes.

**Search evidence:** Searched `internal/core/mplsfib/events.go` (`Entry.TableID uint32`), `internal/component/sysrib/events/events.go` (`BestChangeEntry.Labels []uint32`, `TableID uint32`), and `internal/component/mpls/show_forwarding.go` (`ForwardingEntry.TableID *uint32`); every field carried by `(mpls-fib, entry)`, `(system-rib, best-change)`, and `show mpls forwarding` already exists unchanged on the wire and across all producers and consumers.

### Integration Points
- `internal/core/networkinstance/registry.go::ValidateRouteTable` - validates VRF `TableID` (`254` or `1000..1999`)
- `internal/core/iprule` (`VRFTables.Contains`) - filters VRF table IDs in forwarding dump
- `internal/plugins/fib/vpp/tables.go::vppTableOf` - translates route table IDs (`254` -> `srv6TableID`, `1000..1999` -> `table`)

### Architectural Verification
| Check | Holds? | Evidence |
|---|---|---|
| No bypassed layers | Yes | Table-0 pushes remain in `sysrib`; `OpPop` VRF entries use existing `(mpls-fib, entry)` validation + FIB writers |
| No unintended coupling | Yes | `mplsfib` validates against `internal/core/networkinstance` (both `internal/core`); `sysrib` keeps single evaluator |
| No duplicated functionality | Yes | Reuses `imposedLabels`, `ldpLabelForNextHop`, `nhResolver.chainCovered`, `vppTableOf`, and `iprule.VRFTables` |
| Zero-copy preserved where applicable | N/A | Dataplane route control path; clones label slice only when prepending transport labels |
| Registration over hardcoding, outbound | Yes | No new plugins, families, or switch dispatch on VRF names; VRF lookup uses table IDs |
| Registration over hardcoding, inbound | Yes | No hardcoded VRF names or tables; resolves `*netlink.Vrf` dynamically via netlink and `vppTableOf` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|---|---|---|---|---|---|
| A-1 | Linux kernel `7.4.0-ze` supports `AF_MPLS` `OpPop` with `RTA_OIF` pointing to a `*netlink.Vrf` `l3mdev` master interface for both IPv4 and IPv6 inner packets | `docs/architecture/mpls/mpls-kernel.md` + Linux `net/mpls/af_mpls.c` l3mdev pop | Kernel drops or loops inner packets on VRF `l3mdev` | `TestMPLSIntegration_L3VPN` (`1.18s`) + `ni-l3vpn-dataplane.ci` (`12.7s`, 80/80 stress) on `Rex Claude` (`7.4.0-ze`) | confirmed |
| A-2 | Linux VRF egress push (`buildRichRoute` + `buildMPLSEncap` in table `1000..1999`) stacks 2+ labels onto the wire cleanly | Already landed `test/plugin/fib-vrf-table.ci` & `nexthop_linux.go` | Packet leaves with 1 label or fails netlink install | `TestMPLSIntegration_L3VPN` + `ni-l3vpn-dataplane.ci` (`80/80` QEMU stress) on `Rex Claude` | confirmed |
| A-3 | VPP `v26.06` `MplsRouteAddDel` with `MrTableID: 0`, `MrEos: 1`, `SwIfIndex: ~0`, `FibPath.TableID: vppTableID`, `NLabels: 1` (`implicitNullLabel`) terminates packets directly in VPP VRF IP table `vppTableID` | `docs/architecture/fib/fib-vpp-route-ownership.md` Facts + `mpls.go::labelPath` | VPP rejects API call or routes in table 0 | `TestVPPL3VPNDeployment` (`9.14s` on live VPP `v26.06`) + `vpp-ni-l3vpn-dataplane.ci` (`4.6s`, `80/80` stress) on `Rex Claude` | confirmed |
| A-4 | Importing `internal/core/networkinstance` from `internal/core/mplsfib` introduces no cycle or core-layer violation | `internal/core/README.md` + `networkinstance` imports | Core layer test fails | `./le test unit pkg path ./internal/core/mplsfib/` + `./le arch tier check` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|---|---|---|---|
| R-1 | Concurrent VRF specs editing VPP tables or stub files | Merge conflict or dirty overlap | Strictly stay out of `tables.go` IP-table creation, `spec-vrf-6-redistribution.md`, `4c`, and `cmd_vpp_stub*.go` |
| R-2 | Stale VRF `[transport, vpn]` label after LDP FEC change | Old transport label left in VRF route | `applyLabelBindings` walks `r.covered(254, fec, nil)` dependents and cascades recompute |
| R-3 | VPP DEAG `pop` with IPv4 vs IPv6 FEC sharing one label or needing pre-created VRF IP table | Live VPP `MplsRouteAddDel` error | Test live against VPP `v26.06` on `Rex Claude`; fail closed and surface API error |

## Blast Radius

| Question | Answer |
|---|---|
| What breaks if this is wrong? | MPLS L3VPN traffic misroutes into default table `254`/`0`, pushes wrong label stack, or fails `AF_MPLS` install |
| How is it reverted? | Each phase commits independently; reverting Phase 1-4 restores prior `mplsfib`/`sysrib`/`fib` behavior cleanly |
| Who else touches this path? | Phase 8b (`spec-vrf-8b-l3vpn-pe.md`) will consume these exact `(mpls-fib, entry)` and `sysrib` primitives |

## Wiring Test

| Entry Point | -> | Feature Code | Test |
|---|---|---|---|
| `(mpls-fib, entry)` VRF `OpPop` batch | -> | `mplsfib.ValidateEntry` -> `fib-kernel.handleMPLSEntry` / `fib-vpp.addLabelEntryLocked` | `TestMPLSIntegration_L3VPN`, `ni-l3vpn-dataplane`, `vpp-ni-l3vpn-dataplane` |
| `locrib` VRF route + table-254 transport / LDP binding | -> | `sysrib.resolveMemberWithLDP` + `applyLabelBindings` -> `fib-kernel` / `fib-vpp` multi-label push | `TestL3VPNStacking` (`l3vpn_stack_test.go`), `ni-l3vpn-dataplane` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|---|---|---|---|
| AC-1 | Ingress MPLS packet with VRF VPN label on Linux kernel; egress VRF IP packet with `[transport, vpn]` | Kernel pops VPN label into target VRF `*netlink.Vrf` table (`1000..1999`), delivers inner IPv4/IPv6 packet, reports `table-id` in `show mpls forwarding`, and VRF egress pushes `[transport, vpn]` | None — every L3VPN dataplane packet must traverse the configured VRF table and label stack |
| AC-2 | `sysrib` VRF route (`table != 254`, `Labels: [vpn]`) whose NH resolves in table `254` over LDP or labeled transport | Emits `[transport..., vpn...]` outermost-first on `(system-rib, best-change)`, updates on LDP add/change/withdraw, and rejects stacks exceeding `mplsfib.MaxLabelStack` | Implicit-null `3` on transport is stripped (PHP), leaving `[vpn]` alone as RFC 3032 requires |
| AC-3 | `OpPop` with VRF `TableID` on VPP (`fib-vpp`) | `govppMPLSBackend` preserves per-instance `ipTableID = vppTableOf(e.TableID, srv6TableID)` (`hasIPTable: true`), terminates VPN label in VPP VRF IP table `vppTableOf(e.TableID)` on VPP `v26.06`, and reports `TableID` in `dumpLabelForwarding` | Non-VRF default pops (`TableID == 0`/`254`) continue using `f.ipTableID` with `TableID == nil` in readback |
| AC-4 | Invalid `OpPop` (`TableID != 0` + valid `NextHop`, or invalid `TableID` `7`/`999`/`2000`, or missing VRF device) | Refused cleanly by `mplsfib.validateEntryKey` and `fib-kernel.resolveVRFDevice` without falling back to `lo` | None — fail-closed prevents accidental VRF-to-default traffic leakage |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|---|---|---|
| 1 | Programs VRF pop label + VRF `[transport, vpn]` egress route on Linux kernel | `mplsfib` -> `fib-kernel` `*netlink.Vrf` pop + `sysrib` `[transport, vpn]` -> Linux `AF_MPLS` + `component/mpls` readback | `ni-l3vpn-dataplane` (`test/plugin/ni-l3vpn-dataplane.ci`) |
| 2 | Programs VRF pop label + VRF `[transport, vpn]` egress route on VPP | `mplsfib` -> `fib-vpp` `vppTableOf` DEAG `pop` (`hasIPTable: true`) + `sysrib` -> VPP `MplsRouteAddDel` -> `dumpLabelForwarding` | `vpp-ni-l3vpn-dataplane` (`test/vpp/vpp-ni-l3vpn-dataplane.ci`) |

## TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|---|---|---|
| `TestValidateEntryKeyVRFPop` (`internal/core/mplsfib/label_test.go`) | AC-4: accepts `OpPop` `TableID` `{254, 1000, 1999}` with invalid `NextHop`; rejects valid `NextHop`, invalid tables, `OpSwap` with `TableID != 0` | pass |
| `TestL3VPNStacking` (`internal/component/sysrib/l3vpn_stack_test.go`) | AC-2: `[transport, vpn]` stacking via labeled route & LDP, PHP `3` strip, multi-hop ordering, `>MaxLabelStack` drop, dynamic LDP cascade | pass |
| `TestKernelL3VPNPop` (`internal/plugins/fib/kernel/l3vpn_test.go`) | AC-1/AC-4: accepts VRF `OpPop` without `0x5a000000` mark, enforces mark on `OpPush`, threads `popTableID`, fails closed if VRF missing | pass |
| `TestDumpMPLSRoutesVRFPopTableID` (`internal/component/mpls/forwarding_linux_test.go`) | AC-1: maps `*netlink.Vrf` `LinkIndex` to `Entry.TableID` on pop rows | pass |
| `TestVPPL3VPNLabelRoute` (`internal/plugins/fib/vpp/l3vpn_test.go`) | AC-3: `hasIPTable` preservation, `vppTableOf` mapping, `dumpLabelForwarding` VRF `TableID` | pass |

### Boundary Tests
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|---|---|---|---|---|
| `Entry.TableID` on VRF `OpPop` | `1000..1999` (plus `0`, `254`) | `1999` | `999` | `2000` |
| Stacked `Labels` length | `1..mplsfib.MaxLabelStack` | `MaxLabelStack` | `0` | `MaxLabelStack + 1` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|---|---|---|---|
| `ni-l3vpn-dataplane` | `test/plugin/ni-l3vpn-dataplane.ci` | AC-1/AC-2 (`option=needs-linux`): VRF + kernel MPLS pop-into-VRF (`table-id`) + `[transport, vpn]` VRF egress forwarding | pass |
| `vpp-ni-l3vpn-dataplane` | `test/vpp/vpp-ni-l3vpn-dataplane.ci` | AC-3: VRF + VPP MPLS pop into per-instance `ipTableID` + `show mpls forwarding` `table-id` + `[transport, vpn]` VRF push | pass |

## Subsystems changed

- `internal/core/mplsfib` -- Allow `OpPop` with valid VRF/default `TableID` and invalid `NextHop` while preserving `OpSwap` (`TableID == 0`) and table-0 push refusals.
- `internal/component/sysrib` -- Collect table-254 transport labels (labeled routes and LDP FEC bindings) for cross-table VRF recursive routes, stack `[transport, vpn]` outermost-first, enforce `MaxLabelStack`, and cascade LDP binding changes to VRF dependents.
- `internal/plugins/fib/kernel` -- Scope RSVP bypass context-table checks to `OpPush`, pass `popTableID` to `addMPLSSwap`, and resolve `*netlink.Vrf` `LinkIndex` for VRF `OpPop`.
- `internal/component/mpls` -- Map `*netlink.Vrf` `LinkIndex` to `Entry.TableID` on `AF_MPLS` pop routes in forwarding readback.
- `internal/plugins/fib/vpp` -- Preserve per-instance `labelRoute.ipTableID` via `hasIPTable`, map `e.TableID` via `vppTableOf` on `OpPop`, and populate `TableID` on VRF DEAG pop entries in `dumpLabelForwarding`.

### Integration Checklist

| Integration Point | Applies? | File / reason |
|---|---|---|
| YANG schema (new RPCs/config) | No | Phase 8a changes internal dataplane forwarding only; BGP L3VPN YANG/config belongs to Phase 8b |
| YANG validation constraints | No | No new config leaves |
| YANG custom validators | No | No new config leaves |
| CLI commands/flags | No | Reuses existing `show mpls forwarding` |
| CLI grammar (keyword before value) | No | No new CLI command |
| Editor autocomplete | No | No new config leaves |
| Functional test for new RPC/API | Yes | `test/plugin/ni-l3vpn-dataplane.ci` and `test/vpp/vpp-ni-l3vpn-dataplane.ci` |
| Pipe completeness | No | Existing `show mpls forwarding` already uses pipe pipeline |
| Env var registration | No | No new env vars |
| Doctor check for runtime dependencies | No | Uses existing kernel MPLS / VRF device capabilities |
| Doctor code per problem class | No | Refusals and runtime errors use existing `mpls-fib` / `fib-kernel` / `fib-vpp` error paths |
| Prometheus counters/metrics | No | Reuses existing MPLS/FIB counters |
| BGP family surface | No | BGP AFI/SAFI `1/128` and `2/128` belong to Phase 8b |

### Documentation Update Checklist

| # | Question | Applies? | File to update |
|---|---|---|---|
| 1 | New user-facing feature, or feature scope changed? | No | `features/` updated on Phase 8b when control plane exposes L3VPN to operators |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | `ForwardingEntry.TableID` already exists |
| 5 | Plugin added/changed? | No | No new plugin |
| 6 | Has a user guide page? | Yes | Verify `docs/guide/mpls.md` against `OpPop` VRF `table-id` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | `Entry.TableID` already present |
| 9 | RFC behavior implemented/changed/proven? | Yes | `standards/rfc/short/rfc3032.md` & `standards/rfc/short/rfc4364.md` |
| 10 | Test infrastructure changed? | No | None |
| 11 | Comparison page affected? | No | Controlled in Phase 8b |
| 12 | Internal architecture changed? | Yes | `docs/architecture/mpls/mpls-kernel.md`, `docs/architecture/fib/fib-vpp-route-ownership.md`, `docs/architecture/rib/unified-locrib.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin/command/capability changed? | No | None |
| 16 | Changed source files referenced by doc anchors? | Yes | Phase 5 checks `./le spec citation anchors` and updates `mpls-kernel.md`, `fib-vpp-route-ownership.md`, `unified-locrib.md` |
| 17 | Existing docs show examples for this area? | Yes | `docs/architecture/mpls/mpls-kernel.md` updated in Phase 5 |

### Public Pages

Operators see no new config syntax or CLI command in Phase 8a (dataplane prerequisite ahead of Phase 8b control plane); `docs/guide/mpls.md`, `standards/rfc/short/rfc3032.md`, `standards/rfc/short/rfc4364.md`, and architecture docs (`docs/architecture/mpls/mpls-kernel.md`, `docs/architecture/fib/fib-vpp-route-ownership.md`, `docs/architecture/rib/unified-locrib.md`) are checked and updated in Phase 5.

## Design presentation

### What changes

On both Linux kernel and VPP, Ze can now terminate MPLS VPN labels directly into a VRF routing table (`OpPop` with `TableID` in `254` or `1000..1999`) and push two-label `[transport, vpn]` stacks for cross-table VRF routes whose next hop resolves over an MPLS transport LSP (static/RSVP/SR-OSPF or LDP) in table `254`.

### Before and after

1. **Before:** `mplsfib.validateEntryKey` and `fib-kernel` refused `OpPop` with `TableID=1000`, `fib-kernel` popped every unaddressed label into `lo`, `fib-vpp` overwrote `labelRoute.ipTableID` with default table `0`, and `show mpls forwarding` omitted `table-id` on VRF pops. **After:** `OpPop` with `TableID=1000` installs onto `*netlink.Vrf` (`l3mdev`) on Linux and VPP IP table `1000` (`FibPath.TableID`) on VPP, and `show mpls forwarding` reports `"table-id": 1000`.
2. **Before:** `sysrib` resolved a VRF route's recursive table-254 next hop to `(DirectNH, Interface)` while discarding table-254 transport labels, installing only `[vpn]` even over an LDP/RSVP/SR-MPLS core. **After:** `sysrib` stacks `[transport..., vpn...]` outermost-first and updates VRF routes whenever table-254 LDP bindings change or withdraw.

### Alternatives set aside

| Alternative | Why set aside |
|---|---|
| Create per-VRF MPLS label tables (`MPLS table 1000`) | Both Linux `AF_MPLS` and VPP L3VPN per-VRF VPN labels allocate from the single global label space (table 0) and demultiplex by VPN label directly into VRF IP lookup (`docs/architecture/mpls/mpls-kernel.md`). |
| Compute `[transport, vpn]` in `fib-kernel` / `fib-vpp` separately | Violates single-evaluator rule in `unified-locrib.md`; duplicating recursive NH + LDP lookup across two FIB writers would diverge between Linux and VPP. |

### Documents departed from

1. **`docs/architecture/mpls/mpls-kernel.md`**
   - `Constraint: strict reverse path filtering drops an egress pop`: Before: every egress pop with no next hop was an `AF_MPLS` route out of `lo`. After: VRF egress `OpPop` (`1000..1999`) points `LinkIndex` to the owning `*netlink.Vrf` `l3mdev`, while default-table (`0`/`254`) egress pop keeps `lo`. Phase 5 updates this section.
   - `Label entries on VPP`: Before: every swap and pop in MPLS table 0 named `fib.vpp.table-id` and belonged to the default network instance. After: VRF `OpPop` (`1000..1999`) sets `FibPath.TableID` to `vppTableOf(e.TableID, srv6TableID)` (`hasIPTable: true`), while `TableID == 0` stays on `fib.vpp.table-id`. Phase 5 updates this section.
   - `Operator surface`: Before: swap and pop rows carried no `table-id`. After: VRF `OpPop` rows carry `table-id` on both Linux (`*netlink.Vrf` table) and VPP (`MrPaths[0].TableID` in `iprule.VRFTables`). Phase 5 updates this section.
2. **`docs/architecture/rib/unified-locrib.md`**
   - `The decisions` (`LDP label-binding decoration in sysrib`): Before: a route of another table or whose next hop looked up in another table received no LDP label. After: cross-table VRF labeled routes (`len(path.Labels) > 0`, `gatewayTable == 254`) collect table-254 LDP/transport labels to push `[transport..., vpn...]` outermost-first and recompute on table-254 LDP binding changes (unlabeled VRF routes remain undecorated). Phase 5 updates this section.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|---|---|---|
| - | Cited unverified Fact (`docs/architecture/mpls/mpls-kernel.md`, `## Facts`): "Linux `AF_MPLS` pop routes whose `RTA_OIF` resolves to a VRF master device (`*netlink.Vrf`) strip the bottom MPLS label and perform IPv4/IPv6 FIB lookup in that VRF routing table, whereas `lo` egress pops look up in the main routing table." | Settled by live `TestMPLSIntegration_L3VPN` and `ni-l3vpn-dataplane.ci` against Ze Linux kernel `7.4.0-ze` in Phase 3 and Phase 5 (not an open owner choice). | - |
| - | Cited unverified Fact (`docs/architecture/mpls/mpls-kernel.md`, `## Facts`): "In VPP v26.06 (`mpls_route_add_del`), an EOS=1 MPLS `pop` route whose unicast `FibPath` carries `SwIfIndex = ~0`, `NLabels = 1` (`implicitNullLabel` 3), and `FibPath.TableID = vrfIPTable` acts as a DEAG lookup path that pops the VPN label and routes the inner IPv4/IPv6 packet in VPP IP table `vrfIPTable` when that table exists." | Settled by live VPP `v26.06` deployment API/packet test and `vpp-ni-l3vpn-dataplane.ci` on `Rex Claude` in Phase 4 and Phase 5 (not an open owner choice). | - |

## Implementation Steps

1. **Phase 1: `internal/core/mplsfib` VRF `OpPop` admission** -- update `validateEntryKey` + verify `events.go`/`forwarding.go` + add unit tests (`label_test.go`).
2. **Phase 2: `internal/component/sysrib` `[transport, vpn]` stacking** -- add `TransportLabels` / `ResolveWithTransport` in `nhresolver.go`, stack in `resolveMemberWithLDP`, cascade LDP changes to VRF dependents in `ldp_binding.go`, and add unit tests (`l3vpn_stack_test.go`).
3. **Phase 3: `internal/plugins/fib/kernel` + `internal/component/mpls`** -- restrict `0x5a000000` check to `OpPush`, resolve `*netlink.Vrf` `l3mdev` in `addMPLSSwap`, report VRF `TableID` in `forwarding_linux.go`, and add unit + live kernel integration tests.
4. **Phase 4: `internal/plugins/fib/vpp`** -- preserve `hasIPTable` in `addLabelRoutes`, set `vppTableOf(e.TableID, ...)` in `addLabelEntryLocked`, report VRF `TableID` in `dumpLabelForwarding`, and add unit + live VPP `v26.06` tests.
5. **Phase 5: Docs, draft `.ci` tests, Linux + VPP live proofs, stress & `/ze-close`** -- update docs, draft & stress `ni-l3vpn-dataplane.ci` and `vpp-ni-l3vpn-dataplane.ci` 80x on `Rex Claude`, promote, and complete independent `/ze-close`.

### Critical Review Checklist

| Check | What to verify for this spec |
|---|---|
| Fail-closed VRF pop | `fib-kernel` refuses `OpPop` when zero or multiple `*netlink.Vrf` devices own `popTableID` (never falls back to `lo`) |
| Stack order & bound | `sysrib` orders `[outermost_transport..., vpn...]` and rejects stacks `> mplsfib.MaxLabelStack` with a structured warning |
| `hasIPTable` isolation | `fib-vpp` `addLabelRoutes` never overwrites an explicitly set `labelRoute.ipTableID`, and default pops still get `b.tableID` |
| Disjointness | Zero edits to `cmd_vpp_stub*.go`, `4c`, `spec-vrf.md`, or `spec-vrf-6-redistribution.md` |

### Deliverables Checklist

| Deliverable | Verification method |
|---|---|
| Unit tests across all 5 packages | `./le test unit pkg path ./internal/core/mplsfib/`, `./internal/component/sysrib/`, `./internal/plugins/fib/kernel/`, `./internal/component/mpls/`, `./internal/plugins/fib/vpp/` |
| Live Linux kernel VRF pop & 2-label push | `TestMPLSIntegration_L3VPN` on `Rex Claude` (`7.4.0-ze`) |
| Live VPP `v26.06` VRF DEAG pop proof | Live non-root `ze-vpp-deployment` VPP test + `vpp-ni-l3vpn-dataplane.ci` on `Rex Claude` |
| Promoted functional tests (80x stressed) | `test/plugin/ni-l3vpn-dataplane.ci`, `test/vpp/vpp-ni-l3vpn-dataplane.ci` |

### Security Review Checklist

| Check | What to look for |
|---|---|
| VRF isolation fail-closed | Never silently fall back to `lo` / default table 0/254 when target VRF device or table is absent (`fib-kernel` & `mplsfib`) |
| Label bounds | Reject 20-bit overflow (`> MaxLabel`), Implicit NULL (`3`) on outgoing wire stacks, and `> MaxLabelStack` depth |

## Checklist
- [x] Phase 1: `internal/core/mplsfib` VRF `OpPop` validation + unit tests pass
- [x] Phase 2: `internal/component/sysrib` `[transport, vpn]` stacking + LDP cascade + unit tests pass
- [x] Phase 3: `internal/plugins/fib/kernel` + `internal/component/mpls` VRF pop + `table-id` dump + Linux kernel integration test pass
- [x] Phase 4: `internal/plugins/fib/vpp` per-instance `ipTableID` (`hasIPTable`) + `table-id` dump + VPP unit & live VPP `v26.06` proof pass
- [x] Phase 5: Docs updated, `.ci` tests promoted after 80x Linux stress, `/ze-close` complete

---

## Implementation Summary

### What Was Implemented
- **`internal/core/mplsfib` (`f2aa34426f`)**: Updated `validateEntryKey` in `internal/core/mplsfib/label.go` (plus `events.go`, `forwarding.go`) so `OpPop` with `!NextHop.IsValid()` accepts `TableID == 0` or `networkinstance.ValidateRouteTable(e.TableID) == nil` (`254`, `1000..1999`), while `OpSwap` stays restricted to `TableID == 0` and table `0` pushes remain refused.
- **`internal/component/sysrib` (`f2aa34426f`)**: Added `TransportLabels` / `ResolveWithTransport` in `internal/component/sysrib/nhresolver.go`, updated `resolveMemberWithLDP` in `sysrib.go` to collect table-254 transport labels (labeled transport routes or LDP bindings) and stack `[transport..., vpn...]` outermost-first within `mplsfib.MaxLabelStack`, and updated `applyLabelBindings` in `ldp_binding.go` to cascade LDP binding add/change/withdraw events to VRF dependents.
- **`internal/plugins/fib/kernel` & `internal/component/mpls` (`a569643825`)**: Scoped RSVP bypass context-table mark (`0x5a000000/0xffff0000`) checks to `OpPush` in `internal/plugins/fib/kernel/mplsentry.go`, resolved target `*netlink.Vrf` `l3mdev` (`vrf.Table == popTableID`, fail-closed on 0 or >1 matches) in `mplsentry_linux.go` / `backend_linux.go`, and mapped `*netlink.Vrf` `LinkIndex` to `Entry.TableID` on pop rows in `internal/component/mpls/forwarding_linux.go`.
- **`internal/plugins/fib/vpp` (`f7111cadf8`, `bcbf7acbdb`, `7b18004cd3`)**: Preserved explicit `labelRoute.ipTableID` via `hasIPTable` in `internal/plugins/fib/vpp/mpls.go`, mapped `e.TableID != 0` via `vppTableOf(e.TableID, f.srv6TableID)` in `mplsentry.go`, reported VRF `TableID` on DEAG `pop` paths in `mplsforwarding.go`, and added unit + live VPP `v26.06` deployment verification in `l3vpn_test.go` and `l3vpn_deployment_integration_linux_test.go`.
- **Functional Test Fixtures & Promoted `.ci` Suites (`ad2ff738e4`, `ecad3b6e8c`, `7b18004cd3`, `8e5214a7c8`)**: Added `l3vpn_dataplane_fixture*` and `vpp_l3vpn_dataplane_fixture.go` under `internal/test/fixture/` and promoted `test/plugin/ni-l3vpn-dataplane.ci` and `test/vpp/vpp-ni-l3vpn-dataplane.ci` after 80x stress on `Rex Claude`.

### Bugs Found/Fixed
- Unused `fmt` import in VPP Linux integration test (`internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go`) fixed in `bcbf7acbdb`.
- Functional fixture pop delivery diagnostic (`l3vpnEmitVRFPop` `delivered` reporting + VPP trace diagnostics) fixed in `ecad3b6e8c` (`ni-l3vpn-dataplane.ci` + `vpp-ni-l3vpn-dataplane.ci` pass 80/80).
- `TestVPPL3VPNDeployment` VPP interface-index assertion in `internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go` aligned with `tables_test.go` (`testVPPIfaceIndices`) and `vppL3VPNCorePG` device in `7b18004cd3`.
- Four 32-bit `strconv.ParseUint(..., 10, 32)` / `ParseInt(..., 10, 32)` calls parsing `table-id`/`pop-label`/`label1`/`label2` in `internal/test/fixture/l3vpn_dataplane_fixture.go` added to `internal/le/repo/numberparse-allowlist.txt` during closure after `./le repo check` flagged them.

### Documentation Updates
- Updated source anchors and verified behaviour in `docs/architecture/mpls/mpls-kernel.md` (with both `## Facts` entries moved from `unverified:` to `verified:` after live `7.4.0-ze` and VPP `v26.06` proofs), `docs/architecture/rib/unified-locrib.md`, `docs/architecture/fib/fib-vpp-route-ownership.md`, and `docs/guide/mpls.md` (`ad2ff738e4`, `8e5214a7c8`).
- Checked `./le doc check all`: 0 findings on all `vrf-8a-l3vpn-dataplane` docs and anchors (`wiki` and `website` command-catalog sections blocked by sandbox `operation not permitted` on `../wiki/` and `../gh-pages/`; listed in `Owed commands`).
- Public pages & fragments (`./le doc pages list spec vrf-8a-l3vpn-dataplane` also blocked in sandbox by `stat .../wiki/.git: operation not permitted`, traced via `git grep` + `docreach`): updated `Doc review` on `features/mpls-ldp-rsvp-te.md` to `2026-12-27` (checked `docs/guide/rsvp-te.md` unchanged), added `website/changes/fragments/vrf-8a-l3vpn-dataplane.md` with `pages: docs/guide/mpls.md`, `compare: none: ...`, and `checked: docs/guide/rsvp-te.md, website/compare/bgp/operations.md, website/compare/bgp/selection.md, website/compare/nos.md` (all read and verified accurate).
- Wiki pages: deferred to next wiki sync (`../wiki/` outside sandbox; `Owed commands` includes `./le doc pages list spec vrf-8a-l3vpn-dataplane` on main thread).

### Deviations from Plan
- Added `internal/plugins/fib/vpp/tables_test.go` (`testVPPIfaceIndices`) in `7b18004cd3` so the VPP deployment test cleanly allocates deterministic VPP interface indices alongside the new `l3vpn_dataplane_fixture` helpers in `internal/test/fixture/`.
- Cleared closing-spec citation references in `plan/post-release/features/spec-bgp-evpn-instance-route-targets.md` and `plan/post-release/features/spec-vrf-8b-l3vpn-pe.md`, updated `features/mpls-ldp-rsvp-te.md` (`Doc review: 2026-12-27`), created `website/changes/fragments/vrf-8a-l3vpn-dataplane.md`, and added `internal/test/fixture/l3vpn_dataplane_fixture.go` to `internal/le/repo/numberparse-allowlist.txt` during `/ze-close`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `internal/test/fixture/l3vpn_dataplane_fixture.go` used 32-bit `strconv.ParseUint`/`ParseInt` calls without registering them in `numberparse-allowlist.txt`, and `docs/guide/mpls.md` was modified without bumping `features/mpls-ldp-rsvp-te.md` `Doc review` or creating a fragment. | `./le repo check` requires non-ASN `32`-bit numeric parses to be allowlisted, and `docreach` / `newsowed` require `Doc review` renewal + a change fragment whenever a feature's `Docs` page changes. | `./le repo check` and `internal/le/commit/newsowed.go` inspection during `/ze-close`. | Added `4 internal/test/fixture/l3vpn_dataplane_fixture.go` to `numberparse-allowlist.txt`, bumped `Doc review` on `features/mpls-ldp-rsvp-te.md`, and wrote `website/changes/fragments/vrf-8a-l3vpn-dataplane.md`. |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|---|---|---|---|
| `mplsfib.validateEntryKey` admits VRF/default `OpPop` (`0`, `254`, `1000..1999`, `!NextHop.IsValid()`) and preserves `OpSwap` (`TableID == 0`) & table-0 push refusal | Done | `internal/core/mplsfib/label.go` (`validateEntryKey`) | Checked in `f2aa34426f`; unit-tested in `label_test.go` |
| `fib-kernel` scopes `0x5a000000` check to `OpPush` and resolves `*netlink.Vrf` `LinkIndex` fail-closed on VRF `OpPop` | Done | `internal/plugins/fib/kernel/mplsentry.go`, `mplsentry_linux.go`, `backend_linux.go` | Checked in `a569643825`; never falls back to `lo` |
| `component/mpls` maps `*netlink.Vrf` `LinkIndex` back to `Entry.TableID` in `show mpls forwarding` | Done | `internal/component/mpls/forwarding_linux.go` | Checked in `a569643825`; tested in `forwarding_linux_test.go` |
| `fib-vpp` translates `e.TableID != 0` via `vppTableOf`, sets `hasIPTable: true`, preserves `labelRoute.ipTableID`, reports `TableID` on VRF DEAG pop | Done | `internal/plugins/fib/vpp/mpls.go`, `mplsentry.go`, `mplsforwarding.go` | Checked in `f7111cadf8`; unit + live VPP `v26.06` proved |
| `sysrib` collects table-254 transport labels (labeled routes & LDP bindings), stacks `[transport..., vpn...]`, enforces `MaxLabelStack`, cascades LDP changes | Done | `internal/component/sysrib/nhresolver.go`, `sysrib.go`, `ldp_binding.go` | Checked in `f2aa34426f`; tested in `l3vpn_stack_test.go` |
| Disjoint boundaries respected (no Phase 8b BGP `1/128`/`2/128`, no `cmd_vpp_stub*`, `4c`, `spec-vrf.md`, or `spec-vrf-6-redistribution.md`) | Done | `git log --name-only` over all 8 `Spec-work: vrf-8a-l3vpn-dataplane` commits | Confirmed zero touches to excluded files |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|---|---|---|---|
| AC-1 | Done | `TestKernelL3VPNPop`, `TestDumpMPLSRoutesVRFPopTableID`, `TestMPLSIntegration_L3VPN` (`1.18s`), `test/plugin/ni-l3vpn-dataplane.ci` (`12.7s`, `80/80` QEMU stress) | Verified on `Rex Claude` (`7.4.0-ze`) |
| AC-2 | Done | `TestL3VPNStacking` (`internal/component/sysrib/l3vpn_stack_test.go`), `ni-l3vpn-dataplane.ci` | Verifies `[transport, vpn]` order, PHP `3` strip, `>MaxLabelStack` drop, LDP cascade |
| AC-3 | Done | `TestVPPL3VPNLabelRoute` (`internal/plugins/fib/vpp/l3vpn_test.go`), `TestVPPL3VPNDeployment` (`9.14s`), `test/vpp/vpp-ni-l3vpn-dataplane.ci` (`4.6s`, `80/80` stress) | Verified on live VPP `v26.06` (`Rex Claude`) |
| AC-4 | Done | `TestValidateEntryKeyVRFPop` (`internal/core/mplsfib/label_test.go`), `TestKernelL3VPNPop` (`internal/plugins/fib/kernel/l3vpn_test.go`) | Rejects invalid tables/next-hops and missing/duplicate VRF devices without `lo` fallback |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|---|---|---|---|
| `TestValidateEntryKeyVRFPop` | Done | `internal/core/mplsfib/label_test.go` | Boundary + negative cases covered |
| `TestL3VPNStacking` | Done | `internal/component/sysrib/l3vpn_stack_test.go` | Transport route, LDP binding, PHP, >MaxLabelStack, LDP cascade |
| `TestKernelL3VPNPop` | Done | `internal/plugins/fib/kernel/l3vpn_test.go` | `OpPop` mark skip + `OpPush` mark enforcement + fail-closed VRF lookup |
| `TestDumpMPLSRoutesVRFPopTableID` | Done | `internal/component/mpls/forwarding_linux_test.go` | Readback `Entry.TableID` on `*netlink.Vrf` pop |
| `TestVPPL3VPNLabelRoute` | Done | `internal/plugins/fib/vpp/l3vpn_test.go` | `hasIPTable`, `vppTableOf`, `dumpLabelForwarding` |
| `ni-l3vpn-dataplane` | Done | `test/plugin/ni-l3vpn-dataplane.ci` | Live Linux `7.4.0-ze` 80/80 QEMU stress passed |
| `vpp-ni-l3vpn-dataplane` | Done | `test/vpp/vpp-ni-l3vpn-dataplane.ci` | Live VPP `v26.06` 80/80 `stress-repro` passed |

### Files from Plan
| File | Status | Notes |
|---|---|---|
| `internal/core/mplsfib/{events.go,forwarding.go,label.go,label_test.go}` | Done | Phase 1 (`f2aa34426f`) |
| `internal/component/sysrib/{l3vpn_stack_test.go,ldp_binding.go,nhresolver.go,projection_lpm_test.go,projection_resolver_test.go,sysrib.go}` | Done | Phase 2 (`f2aa34426f`) |
| `internal/component/mpls/{forwarding_linux.go,forwarding_linux_test.go}` | Done | Phase 3 (`a569643825`) |
| `internal/plugins/fib/kernel/{backend_linux.go,l3vpn_integration_linux_test.go,l3vpn_linux_test.go,l3vpn_test.go,mplsapply_test.go,mplsentry.go,mplsentry_linux.go,mplsowner_test.go,rfc3032_mplsentry_test.go}` | Done | Phase 3 (`a569643825`) |
| `internal/plugins/fib/vpp/{l3vpn_deployment_integration_linux_test.go,l3vpn_test.go,mpls.go,mplsentry.go,mplsforwarding.go,tables_test.go}` | Done | Phase 4 (`f7111cadf8`, `bcbf7acbdb`, `7b18004cd3`) |
| `internal/test/fixture/{register_l3vpn_dataplane.go,l3vpn_dataplane_fixture.go,l3vpn_dataplane_fixture_linux.go,l3vpn_dataplane_fixture_other.go,vpp_l3vpn_dataplane_fixture.go}` | Done | Phase 5 (`ad2ff738e4`, `ecad3b6e8c`, `7b18004cd3`) |
| `test/{plugin/ni-l3vpn-dataplane.ci,vpp/vpp-ni-l3vpn-dataplane.ci}` | Done | Phase 5 (`8e5214a7c8`) |
| `docs/architecture/{mpls/mpls-kernel.md,rib/unified-locrib.md,fib/fib-vpp-route-ownership.md}`, `docs/guide/mpls.md` | Done | Phase 5 (`ad2ff738e4`, `8e5214a7c8`) |
| `features/mpls-ldp-rsvp-te.md`, `website/changes/fragments/vrf-8a-l3vpn-dataplane.md`, `internal/le/repo/numberparse-allowlist.txt` | Done | Added/updated in `/ze-close` Commit A |

### Audit Summary
- **Total items:** 26 (6 requirements, 4 ACs, 7 tests, 9 file groups)
- **Done:** 26
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (scope stayed intact; `tables_test.go` + closure bookkeeping files added cleanly)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|---|---|---|
| Kernel MPLS VRF `OpPop` (`1000..1999`), `table-id` readback, and `[transport, vpn]` egress forwarding | Live Linux `7.4.0-ze` integration + `.ci` functional test (`Rex Claude`) | `TestMPLSIntegration_L3VPN` (`--- PASS: TestMPLSIntegration_L3VPN (1.18s)`); `test/plugin/ni-l3vpn-dataplane.ci` (`12.7s`, `stress: iterations=80 completed=80 executed=80`, `ALL PHASES PASSED`) |
| VPP MPLS VRF DEAG `OpPop` (`hasIPTable`, `vppTableOf`), `table-id` readback, and `[transport, vpn]` egress forwarding | Live VPP `v26.06` deployment proof + `.ci` functional test (`Rex Claude`) | `TestVPPL3VPNDeployment` (`--- PASS: TestVPPL3VPNDeployment (9.14s)`); `test/vpp/vpp-ni-l3vpn-dataplane.ci` (`4.6s`, `not reproduced in 80 invocation(s) under load`) |
| Cross-table `sysrib` `[transport, vpn]` stacking, PHP `3` strip, `MaxLabelStack` bound, LDP dynamic cascade | Unit tests | `TestL3VPNStacking` (`internal/component/sysrib/l3vpn_stack_test.go`) + `./internal/component/sysrib/` `TestL3VPNStacking\|TestLDP\|TestNHResolver\|TestProjection` (`exit 0`, `6.460s` on `Rex Claude`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|---|---|---|
| None (Phase 8b BGP `1/128` / `2/128` PE control plane is an explicit non-goal of Phase 8a) | Phase 8a scoped exclusively to L3VPN dataplane primitives ahead of Phase 8b | `plan/post-release/features/spec-vrf-8b-l3vpn-pe.md` |

## Review Gate

| Field | Value |
|---|---|
| Artifact | `tmp/review/vrf-8a-l3vpn-dataplane-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` |
| `./le spec review check` | `review_gate: OK (34 code files, clean, hashes match tmp/review/vrf-8a-l3vpn-dataplane-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md)` |
| Rounds | 2 |
| Reviewer lenses used | logic+wiring, security+edge-cases, RFC/protocol+style+docs |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| repo-1 | ISSUE | 4 32-bit `strconv.ParseUint`/`ParseInt` calls missing from `numberparse-allowlist.txt` | `internal/test/fixture/l3vpn_dataplane_fixture.go` | Added `4 internal/test/fixture/l3vpn_dataplane_fixture.go` to `internal/le/repo/numberparse-allowlist.txt` (`./le repo check` clear on all `vrf-8a` files) |

### Fixes applied
- `test/vpp/vpp-ni-l3vpn-dataplane.ci`: Added `option=needs-linux` (and `# Requires option=needs-linux` comment referencing `internal/component/vpp/process_peer_other.go::captureProcessWitness`) so non-Linux hosts cleanly skip instead of failing on `SO_PEERPIDFD` / `pidfs`, matching `test/vpp/vpp-fault-injection.ci` and `test/vpp/vpp-fib-withdraw.ci`.
- `internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go`: Inverted `if r.entry.FEC == pushPrefix.String()` -> `if r.entry.FEC != pushPrefix.String() { continue }` in `TestVPPL3VPNDeployment` to clear `gocritic` `nestingReduce` without changing loop or assertion semantics.
- Commit A carries all 8 uncommitted closure & post-Run-1 files: `features/mpls-ldp-rsvp-te.md`, `internal/le/repo/numberparse-allowlist.txt`, `internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go`, `plan/post-release/features/spec-bgp-evpn-instance-route-targets.md`, `plan/post-release/features/spec-vrf-8a-l3vpn-dataplane.md`, `plan/post-release/features/spec-vrf-8b-l3vpn-pe.md`, `test/vpp/vpp-ni-l3vpn-dataplane.ci`, and `website/changes/fragments/vrf-8a-l3vpn-dataplane.md`.

### Run 2
- **Verdict:** `CLEAN` (`0 BLOCKER`, `0 ISSUE`, `0 NOTE`).
- **Scope verified:** `test/vpp/vpp-ni-l3vpn-dataplane.ci` (all `cmd=`, `expect=`, `reject=`, and `option=timeout:value=90s` unchanged; `option=needs-linux` matches `process_peer_other.go::captureProcessWitness` and sibling VPP `.ci` tests), `internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go` (`TestVPPL3VPNDeployment` lines 343-355 preserve all `foundPush` and `assert`/`require` checks; `./le go style check path` returned `go style: OK`), `./le repo check` (0 findings on all `vrf-8a` files; 29 unrelated pre-existing findings), `./le test weakened check base origin/main` (0 findings on `vrf-8a` files; 1 unrelated finding in `internal/component/web/editor_routes_test.go`), and `./le spec review check` (`review_gate: OK (34 code files, clean, hashes match tmp/review/vrf-8a-l3vpn-dataplane-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md)` across all 35 Run 1 files).

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|---|---|---|
| Phase 1-4 added Go & test files + Phase 5 fixtures + `.ci` tests + Commit A files | Yes | `ls -l` output observed during `/ze-close`: `internal/core/mplsfib/{events.go,forwarding.go,label.go,label_test.go}`, `internal/component/sysrib/l3vpn_stack_test.go`, `internal/component/mpls/{forwarding_linux.go,forwarding_linux_test.go}`, `internal/plugins/fib/kernel/{l3vpn_integration_linux_test.go,l3vpn_linux_test.go,l3vpn_test.go}`, `internal/plugins/fib/vpp/{l3vpn_deployment_integration_linux_test.go,l3vpn_test.go}`, `internal/test/fixture/{l3vpn_dataplane_fixture.go,l3vpn_dataplane_fixture_linux.go,l3vpn_dataplane_fixture_other.go,register_l3vpn_dataplane.go,vpp_l3vpn_dataplane_fixture.go}`, `test/plugin/ni-l3vpn-dataplane.ci` (3759 B), `test/vpp/vpp-ni-l3vpn-dataplane.ci` (2455 B), `website/changes/fragments/vrf-8a-l3vpn-dataplane.md` (1569 B), `features/mpls-ldp-rsvp-te.md` (6322 B), `internal/le/repo/numberparse-allowlist.txt` (12535 B) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|---|---|---|
| AC-1 | Linux VRF `OpPop` (`*netlink.Vrf` `LinkIndex`, `table-id` dump) and `[transport, vpn]` push | Inspected `a569643825` (`mplsentry_linux.go`, `forwarding_linux.go`); `TestMPLSIntegration_L3VPN` (`1.18s`) + `test/plugin/ni-l3vpn-dataplane.ci` (`80/80` QEMU stress) on `Rex Claude` |
| AC-2 | `sysrib` `[transport..., vpn...]` stacking, PHP strip, `MaxLabelStack`, LDP cascade | Inspected `f2aa34426f` (`nhresolver.go::ResolveWithTransport`, `sysrib.go::resolveMemberWithLDP`, `ldp_binding.go::applyLabelBindings`); `TestL3VPNStacking` passed on `Rex Claude` |
| AC-3 | VPP `OpPop` `hasIPTable` preservation, `vppTableOf`, DEAG pop `TableID` dump | Inspected `f7111cadf8`, `7b18004cd3` (`mpls.go`, `mplsentry.go`, `mplsforwarding.go`); `TestVPPL3VPNDeployment` (`9.14s`) + `test/vpp/vpp-ni-l3vpn-dataplane.ci` (`80/80` stress) on `Rex Claude` |
| AC-4 | Fail-closed rejection on invalid VRF `OpPop` / missing VRF device | Inspected `label.go::validateEntryKey` (`f2aa34426f`) and `mplsentry_linux.go::resolveVRFDevice` (`a569643825`); `./internal/core/mplsfib/` + `./internal/plugins/fib/kernel/` passed on `Rex Claude` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|---|---|---|
| `(mpls-fib, entry)` + `sysrib` `[transport, vpn]` -> `fib-kernel` `*netlink.Vrf` + `show mpls forwarding` | `test/plugin/ni-l3vpn-dataplane.ci` | Read `test/plugin/ni-l3vpn-dataplane.ci` (106 lines): wires `network { instance }` VRF, `mpls-fib` VRF `OpPop`, `system-rib` `[transport, vpn]`, `show mpls forwarding` `table-id`, and `ping` across Linux VRFs; 80/80 stressed on `Rex Claude` |
| `(mpls-fib, entry)` + `sysrib` `[transport, vpn]` -> `fib-vpp` `vppTableOf` + `show mpls forwarding` | `test/vpp/vpp-ni-l3vpn-dataplane.ci` | Read `test/vpp/vpp-ni-l3vpn-dataplane.ci` (36 lines): configures `vrf-1000` (`table-id 1000`), injects VRF pop (`table-id 1000`) & `[transport, vpn]` push, and asserts `table-id: 1000` in `show mpls forwarding`; 80/80 stressed on `Rex Claude` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|---|---|---|
| A-1 | confirmed | `TestMPLSIntegration_L3VPN` (`1.18s`) + `test/plugin/ni-l3vpn-dataplane.ci` (`80/80` QEMU stress) on `Rex Claude` (`7.4.0-ze`) |
| A-2 | confirmed | `TestMPLSIntegration_L3VPN` + `test/plugin/ni-l3vpn-dataplane.ci` (`80/80` QEMU stress) on `Rex Claude` |
| A-3 | confirmed | `TestVPPL3VPNDeployment` (`9.14s`) + `test/vpp/vpp-ni-l3vpn-dataplane.ci` (`80/80` stress) on `Rex Claude` (VPP `v26.06`) |
| A-4 | confirmed | `internal/core/mplsfib` & `internal/core/networkinstance` both under `internal/core/`; `./internal/core/mplsfib/` passed on `Rex Claude` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---|---|---|
| `docs/architecture/mpls/mpls-kernel.md` (Linux `*netlink.Vrf` `OpPop`, VPP `hasIPTable`, `## Facts` `verified:`) | Matches `mplsentry_linux.go`, `mpls.go`, `mplsentry.go`, `mplsforwarding.go`, live Linux `7.4.0-ze` & VPP `v26.06` proofs; `./le doc check all` clean | Yes |
| `docs/architecture/rib/unified-locrib.md` (`[transport, vpn]` stacking & LDP cascade) | Matches `nhresolver.go`, `sysrib.go`, `ldp_binding.go`; `./le doc check all` clean | Yes |
| `docs/architecture/fib/fib-vpp-route-ownership.md`, `docs/guide/mpls.md`, `features/mpls-ldp-rsvp-te.md` (`Doc review: 2026-12-27`), `website/changes/fragments/vrf-8a-l3vpn-dataplane.md` | Checked against `mpls.go`, `mplsentry.go`, `mplsforwarding.go`, `docs/guide/rsvp-te.md`, `website/compare/{bgp/operations.md,bgp/selection.md,nos.md}` | Yes |
