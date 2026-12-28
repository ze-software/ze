# Spec: fib-nexthop-objects-vpp-metric -- Linux nexthop objects and VRF-independent FIB parity

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Owner-separated nexthop groups, kernel/VPP parity, VPP blackhole drops, and VPP backup handling extend the existing rich-route path independently of VRFs. |
| RFC gaps | - |
| Depends | - |
| Phase | 5/5 |
| Handoff | - |
| Updated | 2026-12-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition

| Date | Checked at | Verdict |
|---|---|---|
| 2026-12-27 | `d054c75b69` | REWORK |
| Evidence — skeleton structure | `plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md` (`Status: skeleton`): missing `Required Reading` citations, `Current Behavior` source readings, `Design documents`, `Data Flow`, `Changed-Wire Census`, `Subsystems changed`, checklists, and `Design presentation`. |
| Evidence — AC-4 (Linux nexthop objects) | Still unimplemented: `internal/plugins/fib/kernel/nexthop_linux.go` (`buildRichRoute`, `buildMultiPath`) emits inline `RTA_MULTIPATH` (`[]*netlink.NexthopInfo`) on ECMP routes, and `vendor/github.com/vishvananda/netlink` v1.3.1 lacks `RTM_NEWNEXTHOP` / `RTA_NH_ID` helpers. Meanwhile `golang.org/x/sys/unix` (`ztypes_linux.go`, `zerrors_linux.go`) already defines `Nhmsg`, `RTM_NEWNEXTHOP`, `RTM_NEWNEXTHOPBUCKET`, `NHA_*`, and `internal/core/routewatch/maintable_linux.go` + `internal/plugins/kernel/kernel_integration_linux_test.go` already construct raw `RTM_NEWNEXTHOP` / `RTA_NH_ID = 30` netlink requests. |
| Evidence — AC-8 (metric preservation) | Already implemented at HEAD: `internal/plugins/fib/kernel/richroute.go` (`routePriority(r.Distance, r.Metric)`) + `backend_linux.go` (`listZeRoutes`) + `nexthop_linux.go` (`buildRichRoute`) preserve administrative distance precedence over raw metric (`distance_priority_test.go` proves it), while `internal/plugins/fib/vpp/backend.go` (`toFibPath`) keeps `FibPath.Weight` strictly separate from `r.Metric` (dropped bogus weight mapping). Only dedicated AC-8 test names (`TestKernelMetric` + VPP metric-independence test) remain to be recorded. |
| Evidence — AC-11 (VPP blackhole drop) | Dataplane encoding already exists at HEAD: `internal/plugins/fib/vpp/backend.go` (`routeTypeToVPP`, `addRichRoute`) maps `RouteTypeBlackhole` to `FIB_API_PATH_TYPE_DROP` and `internal/plugins/fib/vpp/tables.go` (`vppChangeOf`) strips `Labels`/`SRv6SID`/`PathMTU` on discard. Missing: `decodeFIBPath` in `internal/test/cli/cmd_vpp_stub.go` does not log path `type`, and `test/vpp/vpp-blackhole-drop.ci` + its fixture do not exist (`features/rfc-7999-blackhole.md` Scope gap). |
| Evidence — AC-10 (kernel/VPP parity) | Missing deliverable: `test/plugin/fib-kernel-vpp-parity.ci` and its driver fixture do not exist (`features/route-installation.md` Scope gap). |
| Evidence — AC-12 (VPP LFA/TI-LFA backup) | Still unimplemented: `hasRichFields`, `changeToRichRoute` (`internal/plugins/fib/vpp/fibvpp.go`) and `vppRichRoute`, `addRichRoute` (`internal/plugins/fib/vpp/backend.go`) ignore `Backup`. Owner ruling `3b485fdeef` (2026-12-27) settled C-2 as (a): program backup natively in VPP via `fib_types.FibPath.Preference` (`fib_api_path_decode` -> `fib_path_list_mk_lb` selects lowest preference, falling back automatically when primary paths go unresolved), replacing stale C-2 (b) warning references in skeleton checklist rows. |

This spec started on 2026-10-08 as a VRF-independent split of `spec-fib-depth` and absorbed VPP backup handling (`AC-12`) from `plan/release/fixes/spec-fib-lfa-backup-takeover.md` on 2026-11-28. At commit `d054c75b69`, two items (AC-8 metric preservation and AC-11 wire encoding) already exist in producing packages, while AC-4 (kernel ECMP nexthop objects), AC-10 (`fib-kernel-vpp-parity.ci`), AC-11 end-to-end functional proof (`vpp-blackhole-drop.ci`), and AC-12 (native VPP `FibPath.Preference` backup installation) remain unbuilt. Owner decision C-2 = (a) on 2026-12-27 (`3b485fdeef`) settled the VPP backup mechanism on `FibPath.Preference` (`uint8`, supported by vendored `fib_types.ba.go` and VPP v26.06 `src/vnet/fib/fib_api.c` / `fib_path_list.c`) and retired the provisional C-2 (b) warning-only fallback still mentioned in two skeleton rows. Reworking the design reconciles all five ACs against today's `main`, adds the missing `Design documents`, `Changed-Wire Census`, and `Existing Mechanisms` contracts, and leaves code untouched for implementation.

## Task

Split out of `spec-fib-depth` by the owner on 2026-10-08.

-> Decision (owner, 2026-10-08; decoupled 2026-12-21): The table-addressed FIB contract (`AC-9`, `AC-13`, `locrib` outer map, forked-plugin route RPCs, `sysrib` publication gate, and per-table FIB ownership) moved into `spec-vrf-2-route-tables` (Phase 2) so `spec-vrf.md` does not wait on unrelated Linux nexthop objects or VPP LFA/TI-LFA backup (C-2). This spec keeps only the **VRF-independent** FIB items:

- AC-4 (Linux nexthop objects)
- AC-8 (kernel `RTA_PRIORITY` preserves `routePriority(r.Distance, r.Metric)` in `nexthop_linux.go`, not raw `metric`; VPP `FibPath.Weight` is ECMP load-sharing ratio, not route metric, so the bogus path-weight mapping is dropped)
- AC-10 (kernel/VPP parity)
- AC-11 (VPP blackhole drop)
- AC-12 (VPP LFA/TI-LFA backup -- C-2 settled as (a) by owner decision on 2026-12-27: program the backup path natively in VPP using `FibPath.Preference` after verifying VPP v26.06 behavior)

1. **Linux nexthop objects (AC-4).** The kernel backend's `buildRichRoute` (`internal/plugins/fib/kernel/`) emits per-route `MultiPath` for an ECMP change. The requirement is a Linux nexthop group (`RTM_NEWNEXTHOP` / `NHA_GROUP`) with `rtprotZE` ownership, with the route pointing at the group ID (`RTA_NH_ID`). Existing per-route multipath does not prove it.
2. **Route metric preservation (AC-8).** The kernel backend sets `RTA_PRIORITY` from `routePriority(r.Distance, r.Metric)` in `internal/plugins/fib/kernel/richroute.go` / `nexthop_linux.go` (administrative distance takes precedence over metric). VPP's `FibPath.Weight` controls **ECMP load-sharing ratio**, NOT route metric, so `addRichRoute` (`internal/plugins/fib/vpp/backend.go`) keeps explicit path weight strictly separate from `r.Metric`.
3. **Kernel/VPP parity (AC-10) & VPP blackhole drop (AC-11).** Prove through end-to-end `.ci` functional tests (`test/plugin/fib-kernel-vpp-parity.ci` and `test/vpp/vpp-blackhole-drop.ci`) that both backends install identical effective route sets for the same RIB selection and that RFC 7999 BLACKHOLE routes become `FIB_API_PATH_TYPE_DROP` routes in VPP, closing the post-release scope gaps in `features/route-installation.md` and `features/rfc-7999-blackhole.md`.
4. **Native VPP LFA/TI-LFA backup (AC-12).** Extend `fib-vpp` so `BestChangeEntry.Backup` (including TI-LFA repair label stacks) is cloned and table-mapped in `vppChangeOf`, routed through `addRichRoute` rather than plain/MPLS single-path helpers, and encoded alongside primary path(s) in `ip_route_add_del_v2` using `FibPath.Preference` (`0` primary, `1` backup) so VPP switches to the backup in the data plane when primary fails with zero steady-state load-sharing.

## Related

| Spec | Relation |
|------|----------|
| `spec-fib-depth` | Closed parent; keeps non-VRF/non-nexthop FIB criteria |
| `spec-vrf-2-route-tables` | Owns the table-addressed FIB contract (former AC-9 / AC-13) moved out on 2026-12-21 |
| `plan/release/fixes/spec-fib-lfa-backup-takeover.md` | Release kernel LFA/TI-LFA backup rewrite spec (`buildRichRoute` keeps kernel backup on Ze rewrites without NH objects) |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform-wide process boundary, EventBus, and compile-tag rules
  → Constraint: `internal/plugins/fib/kernel` and `internal/plugins/fib/vpp` must communicate only across `(system-rib, best-change)` / `DirectBridge` and keep `ze_vpp`-gated VPP code isolated behind `ze_vpp`.
- [ ] `internal/plugins/fib/README.md` and `docs/architecture/fib/README.md` - FIB writer plugin boundaries and architecture index
  → Constraint: `fib-kernel` runs in-process only (`RunsInProcessOnly`) and neither FIB plugin owns route arbitration (`locrib`/`sysrib` own selection).
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - `ze-fib-vpp` FIB source (`0x10`), stale-route sweep, table mapping (`254 -> fib.vpp.table-id`, `1000..1999`), and `route_failure` tracking
  → Decision: All VPP IP routes, ECMP groups, drops, and backup-bearing routes install via `govppBackend.addRichRoute` -> `routeSource.sendRoute` (`ip_route_add_del_v2`, `IsMultipath: false`) so `ze-fib-vpp` ownership and atomic full path-list replacement hold.
- [ ] `docs/architecture/fib/fib-depth-4-srv6.md` - SRv6 vs MPLS vs plain IP precedence and ECMP per-member encapsulation
  → Constraint: On both kernel ECMP nexthop objects and VPP `FibPath` slices, each member retains its own encapsulation (`NHA_ENCAP` / `LabelStack`) while `SRv6SID` routes keep existing SRv6 headend precedence on kernel and `srv6Backend` steering on VPP.
- [ ] `docs/architecture/core-design.md` - Administrative distance priority (`RTA_PRIORITY`), protocol 250 ownership, stale sweep, and flush
  → Constraint: Kernel nexthop objects and nexthop groups MUST carry `rtprotZE` (`Nhmsg.Protocol = 250`), preserve `replaceOwnedRoute` foreign-protocol refusal, and be swept/flushed cleanly without leaving orphaned groups or members.
- [ ] `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` - OSPF LFA/TI-LFA fast-reroute architecture and `Design decisions` (2026-12-04)
  → Decision: Kernel LFA backup takeover stays on direct route rewrites without forcing all routes onto nexthop objects; only ECMP changes (`len(ECMPPaths) > 0`) use kernel nexthop groups in `fib-kernel`, while `fib-vpp` consumes `BestChangeEntry.Backup` directly.
- [ ] `docs/research/vpp-deployment-reference.md` - VPP v26.06 GoVPP lifecycle and FIB source rules
  → Constraint: VPP binary API calls bind inside `ze_vpp` and follow pinned VPP v26.06 `fib_types.api` / `fib_api_path_decode` semantics (`FibPath.Preference`).
- [ ] `docs/architecture/linux-limitations.md` - Linux kernel / library limitation conventions
  → Constraint: `github.com/vishvananda/netlink` v1.3.1 lacks `RTM_NEWNEXTHOP`/`RTA_NH_ID`, which `fib-kernel` handles directly using `golang.org/x/sys/unix` (`Nhmsg`, `RTM_NEWNEXTHOP`, `NHA_*`) and `nl.NewNetlinkRequest` matching `internal/core/routewatch/maintable_linux.go` (no `LL-` block claimed).
- [ ] `features/route-installation.md` and `features/rfc-7999-blackhole.md` - Scope gaps pointing to AC-10 and AC-11
  → Constraint: Completion of AC-10 and AC-11 satisfies those declared VPP Scope gaps and requires updating both feature declarations.

### RFC Summaries
- [ ] `standards/rfc/short/rfc5286.md` - Basic Specification for IP Fast Reroute: Loop-Free Alternates
  → Constraint: Backup next hops protect primary paths only and MUST NOT load-share traffic in steady state when primary path is up.
- [ ] `standards/rfc/short/rfc7999.md` - BLACKHOLE Community
  → Constraint: Authorized BLACKHOLE routes produce a discard/drop route (`FIB_API_PATH_TYPE_DROP` on VPP), while unauthorized prefixes stay `FIB_API_PATH_TYPE_NORMAL`.
- [ ] `standards/rfc/short/rfc3032.md` - MPLS Label Stack Encoding (§2.4.3 Uniform TTL)
  → Constraint: Any TI-LFA repair label stack carried on `Backup[i].Labels` MUST use uniform-mode encoding via `applyPathLabels` (`uniformLabels`).

**Key insights:**
- Vendored `github.com/vishvananda/netlink` v1.3.1 has no nexthop-object functions, whereas `golang.org/x/sys/unix` already exports `Nhmsg`, `SizeofNhmsg`, `RTM_NEWNEXTHOP`, `RTM_NEWNEXTHOPBUCKET`, and `NHA_ID`/`NHA_GROUP`/`NHA_GROUP_TYPE`/`NHA_OIF`/`NHA_GATEWAY`/`NHA_ENCAP_TYPE`/`NHA_ENCAP`, and `internal/core/routewatch/maintable_linux.go` already defines `attrNexthopID = 30`.
- Kernel `remove_nexthop` cascades and deletes routes pointing to a deleted group ID, and refuses `RTM_DELNEXTHOP` with `EBUSY` if a member nexthop ID is still referenced by a group. Deletion ordering is strictly: route first, then unreferenced group, then unreferenced members.
- AC-8 is already implemented correctly on both backends (`routePriority` on kernel; independent `Weight` on VPP); test names and explicit assertions for AC-8 must still be verified under `TestKernelMetric` and `fibvpp_test.go`.
- In VPP v26.06 (`fib_api_path_decode` + `fib_path_list_mk_lb`), lower `FibPath.Preference` (`0`) strictly outranks higher `Preference` (`1`) with zero steady-state ECMP across different preference values; when every preference-`0` primary path becomes unresolved in VPP, `fib_path_list_mk_lb` automatically compiles preference-`1` backup paths into the load-balance DPO without control-plane rewrite.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/fib/kernel/nexthop_linux.go` - `buildRichRoute` builds `route.MultiPath` via `buildMultiPath` for `len(r.ECMPPaths) > 0`; `addRichRoute` / `replaceRichRoute` use `n.handle.RouteAdd` / `n.replaceOwnedRoute`; `Priority` is set from `routePriority(r.Distance, r.Metric)`.
- [ ] `internal/plugins/fib/kernel/backend_linux.go` - `netlinkBackend` wraps `*netlink.Handle`; `replaceOwnedRoute` checks protocol 250 ownership via `RouteListFiltered` and deletes superseded slots; `listZeRoutes` reads `RTPROT_ZE` routes across all tables.
- [ ] `internal/plugins/fib/kernel/richroute.go` - Defines `RichRoute` (including `Distance`, `Metric`, `ECMPPaths`, `Backup`) and `routePriority(distance, metric)`.
- [ ] `internal/plugins/fib/kernel/fibkernel.go` - `hasRichFields`, `changeToRichRoute`, `programRouteLocked`, `flushRoutes` (`flushOneLocked`), and `startupSweep`.
- [ ] `internal/plugins/fib/kernel/backend_replay_linux.go` - `reassertRichRoute` skips IPv6 and runs `RouteProbeIPv4` + `RouteChange` directly on `netlink.Route`.
- [ ] `internal/plugins/fib/vpp/backend.go` - `vppRichRoute` lacks `Backup`; `govppBackend.addRichRoute` maps discard types to `FIB_API_PATH_TYPE_DROP` / `UNREACH` / `PROHIBIT` (`Weight: 1`) and `ECMPPaths` / primary path via `toFibPath` (leaving `Preference` 0 and keeping `Weight` independent of `Metric`).
- [ ] `internal/plugins/fib/vpp/fibvpp.go` - `hasRichFields` ignores `len(c.Backup) > 0`; `changeToRichRoute` drops `c.Backup`; `vppChange.singlePathPush()` returns `true` for single labeled paths even if `len(c.Backup) > 0` (routing them to `processMPLSChange` instead of `addRichRoute`).
- [ ] `internal/plugins/fib/vpp/tables.go` - `vppChangeOf` clears `Labels`, `SRv6SID`, `PathMTU` for discards and maps `TableID`/`NextHopTableID`/`ECMPPaths[i].NextHopTableID`, but does not clone or table-map `Backup`.
- [ ] `internal/test/cli/cmd_vpp_stub.go` - `decodeFIBPath` logs `"next_hop"`, `"weight"`, and `"labels"` from wire bytes, omitting `preference` (offset 13) and `type` (offsets 14..18).

**Behavior to preserve:**
- Administrative distance priority precedence (`routePriority(r.Distance, r.Metric)`) and protocol 250 route ownership / foreign-protocol `EEXIST` refusal / superseded-slot cleanup in `fib-kernel`.
- Single-path routes, discard routes (`RTN_BLACKHOLE`, `RTN_UNREACHABLE`, `RTN_PROHIBIT`), `nextTableEncap`, `SEG6Encap`, `MPLSEncap`, and kernel LFA rewrite behavior on direct `netlink.Route` installs (no universal NH-object wrapping of non-ECMP routes).
- `fib-vpp` `ze-fib-vpp` source (`0x10`), atomic full-path replacement (`IsMultipath: false`), table mapping (`254 -> fib.vpp.table-id`, `1000..1999`), discard sanitization, and `FibPath.Weight` independence from `r.Metric`.

**Behavior to change:**
- `internal/plugins/fib/kernel`: ECMP changes (`len(r.ECMPPaths) > 0` yielding 2+ forwarding targets) allocate and reference-count `rtprotZE`-owned Linux member nexthop objects + a multipath nexthop group via raw `NETLINK_ROUTE` (`RTM_NEWNEXTHOP`), pointing the route at the group via `RTA_NH_ID`, with strict teardown ordering in replace, delete, `sweepStale`, and `flushRoutes`.
- `internal/plugins/fib/vpp`: Propagate `Backup` (`vppChangeOf` table-mapping + discard stripping, `hasRichFields`, `singlePathPush`, `changeToRichRoute`, `vppRichRoute`), and encode valid backup paths in `addRichRoute` with `FibPath.Preference = 1` (primary/ECMP `Preference = 0`) and uniform-mode repair labels when present.
- `internal/test/cli` + tests: Log `preference` and `type` in `decodeFIBPath`; add `TestKernelMetric`, `TestKernelNexhopGroup` (unit + Linux netns integration), `TestFibVPPBackupHandling`, `TestVPPFibBackupFailoverDeployment` (live VPP v26.06), `test/plugin/fib-kernel-vpp-parity.ci`, `test/vpp/vpp-blackhole-drop.ci`, and `test/vpp/vpp-fib-lfa-backup.ci`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Kernel rich-route translation & install | `internal/plugins/fib/kernel/nexthop_linux.go` (`buildRichRoute`, `buildMultiPath`, `addRichRoute`, `replaceRichRoute`) & `richroute.go` (`routePriority`) | Builds direct `netlink.Route` with inline `MultiPath` for ECMP and sets `RTA_PRIORITY = routePriority(Distance, Metric)` | Extends: keeps `routePriority` and single-path/discard building intact; replaces ECMP `MultiPath` emission with `rtprotZE` Linux nexthop group (`RTA_NH_ID`) creation and raw netlink route write |
| Kernel ownership & stale/flush lifecycle | `internal/plugins/fib/kernel/backend_linux.go` (`replaceOwnedRoute`, `delOwnedRoute`, `listZeRoutes`) & `fibkernel.go` (`startupSweep`, `flushRoutes`) | Lists, sweeps, replaces, and flushes protocol-250 routes while preserving foreign routes | Extends: keeps foreign-protocol `EEXIST` guard; adds protocol-250 nexthop object/group dump, startup stale sweep, and strict route-before-group-before-member release on delete and flush |
| Kernel replay fast-path | `internal/plugins/fib/kernel/backend_replay_linux.go` (`reassertOwnedRoute`, `reassertRichRoute`) | Reasserts IPv4 direct netlink routes via `RouteProbeIPv4` + `RouteChange` without `CREATE` | Does not apply for ECMP NH-ID routes: `netlink.Route` lacks `RTA_NH_ID`, so `reassertRichRoute` returns `(false, nil)` when `len(r.ECMPPaths) > 0`, letting `replaceRichRoute` verify/reattach the NH group |
| Netlink raw `RTA_NH_ID` / `Nhmsg` convention | `internal/core/routewatch/maintable_linux.go` (`attrNexthopID = 30`, `RTNLGRP_NEXTHOP`) & `internal/plugins/kernel/kernel_integration_linux_test.go` (`nexthopRequest`) | Parses `RTA_NH_ID` on route dumps and builds raw `unix.Nhmsg` + `RTM_NEWNEXTHOP` requests via `nl.NewNetlinkRequest` | Extends / follows same convention inside `fibkernel` (`RTA_NH_ID = 30` and `unix.Nhmsg`/`nl.RtAttr` serialization) instead of adding an out-of-scope vendor fork patch |
| Kernel FRR backup suppression report | `internal/plugins/fib/kernel/backup_report.go` (`trackBackupLocked`, `reportBackupsLocked`) | Suppresses `Backup` on Linux (kernel has no standby member) and raises `doctor-fib-backup-not-programmed` | Does not apply on `fib-vpp`: per `3b485fdeef` C-2 = (a), VPP programs backups natively with `FibPath.Preference`, so kernel backup reporting stays untouched on `fib-kernel` |
| VPP change table normalization | `internal/plugins/fib/vpp/tables.go` (`vppChangeOf`, `lookupTableOf`) | Clones/maps `TableID`, `NextHopTableID`, and `ECMPPaths`; strips encap on discards | Extends: clones and maps `Backup[i].NextHopTableID`, and clears `c.Backup = nil` for discard routes (`RouteType.Discards()`) |
| VPP rich route & discard translation | `internal/plugins/fib/vpp/fibvpp.go` (`hasRichFields`, `changeToRichRoute`, `singlePathPush`) & `backend.go` (`addRichRoute`, `routeTypeToVPP`, `toFibPath`) | Sends `IPRouteAddDelV2` under `ze-fib-vpp` (`IsMultipath: false`), handles `FIB_API_PATH_TYPE_DROP`, explicit `Weight` | Extends: routes backup-carrying changes (including single labeled paths with `Backup`) through `addRichRoute`, emitting `Preference = 0` on primary paths and `Preference = 1` on `Backup` paths |
| VPP stub wire decoder | `internal/test/cli/cmd_vpp_stub.go` (`decodeIPRoute`, `decodeFIBPath`) | Logs `next_hop`, `weight`, and `labels` per `fib_path` | Extends: decodes and logs `preference` (offset 13) and `type` (offsets 14..18) so `vpp-blackhole-drop.ci` and `vpp-fib-lfa-backup.ci` assert exact VPP wire fields |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Reach another unit through the boundary that survives a process split:" | agrees | Preserved: `fib-kernel` and `fib-vpp` subscribe solely to `(system-rib, best-change)` and `(mpls-fib, entry)` over the EventBus with no direct cross-component calls. |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door covering internal/plugins/fib/vpp | "Always-on code MUST NOT import a gated package." | agrees | Preserved: all VPP FIB route, blackhole, and `FibPath.Preference` backup logic stays isolated behind the `ze_vpp` build tag in `internal/plugins/fib/vpp`. |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The mark: a VPP FIB source of fib-vpp's own | the // Design: page of internal/plugins/fib/vpp/routesource.go | "every IP route, labeled pushes included, under a source of its own named" | agrees | Preserved: AC-11 drops and AC-12 primary+backup paths are sent through `routeSource.sendRoute` (`ip_route_add_del_v2`) under `ze-fib-vpp`. |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The VPP table of each route table | the // Design: page of internal/plugins/fib/vpp/tables.go | "It is one add under" | agrees | Preserved: `addRichRoute` emits one `ip_route_add_del_v2` with `IsMultipath: false`, atomically replacing the source's full primary+backup path list. |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | Facts | the // Design: page of internal/plugins/fib/vpp/backend.go | "GoVPP's binding of VPP's FIB path carries a table id (`FibPath.TableID`, wire name `table_id`)." | agrees | Relied on: primary, ECMP, and `Backup` paths continue using `SwIfIndex = ~0` with `TableID` mapped via `vppChangeOf`/`lookupTableOf` when no interface is named. |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Kernel backend | anchored to internal/plugins/fib/kernel/nexthop_linux.go | "For ECMP, each next hop carries its own encapsulation rather than inheriting a route-level label stack." | agrees | Preserved: each kernel ECMP member nexthop object carries its own `NHA_ENCAP` (`MPLSEncap`, `SEG6Encap`, or `nextTableEncap`) independently. |
| `docs/architecture/linux-limitations.md` | What belongs here | anchored to internal/plugins/fib/kernel/nexthop_linux.go | "Left out: a gap whose fix lies in Ze's code with the kernel as it is" | agrees | Preserved: `vishvananda/netlink` v1.3.1 lacks `RTM_NEWNEXTHOP`/`RTA_NH_ID`, which `fib-kernel` implements directly via `unix.Nhmsg` + raw netlink without claiming a kernel block. |
| `standards/rfc/short/rfc3032.md` | Compliance Checklist | RFC requirement tag in internal/plugins/fib/kernel/rfc3032_push_ttl_linux_test.go; internal/plugins/fib/vpp/rfc3032_mplsentry_test.go | "[RFC3032-2.4.3-1] [MUST] When an IP packet is first labeled, the TTL field of the label stack entry MUST BE set to the value of the IP TTL field. (S2.4.3)" | agrees | Preserved: AC-4 per-member `NHA_ENCAP` MPLS stacks and AC-12 TI-LFA backup repair stacks (`applyPathLabels` / `uniformLabels`) both impose uniform-mode label TTLs. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/aggregate_discard_integration_linux_test.go | "The RIB owes no order" | agrees | Unchanged by this spec: FIB tests (including `fib-kernel-vpp-parity.ci`) assert per-prefix state convergence rather than inter-prefix wire ordering. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "A commit fails when it" | agrees | Preserved: commit-time backend compatibility checks stay intact; `fib kernel` beside `fib vpp` remains valid and parity testing uses separate `kernel` vs `vpp` runs. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "A configuration that holds such" | agrees | Preserved: daemon startup/commit/reload backend parity verdict stays uniform. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "The VPP firewall verifier, not" | agrees | Preserved: VPP firewall capability verification and `flow-offload` refusal are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "Every data-plane selector names the" | agrees | Preserved: `interface backend`, `fib kernel`, and `fib vpp` continue naming `kernel` and `vpp` directly. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "BGP egress next-hop rewriting belongs" | agrees | Preserved: BGP egress next-hop rewriting and implied filter-chain behavior are untouched by FIB programming. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "Egress export chains configure next-hop" | agrees | Preserved: BGP egress next-hop rewriting and implied filter-chain behavior are untouched by FIB programming. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "are BGP engine steps compiled" | agrees | Preserved: BGP egress next-hop rewriting and implied filter-chain behavior are untouched by FIB programming. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "Within an export chain, explicit" | agrees | Preserved: BGP egress next-hop rewriting and implied filter-chain behavior are untouched by FIB programming. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "policy { statement <name> { rule <name> { set" | agrees | Preserved: BGP egress next-hop rewriting and implied filter-chain behavior are untouched by FIB programming. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "applies only to forwarded routes" | agrees | Preserved: BGP egress next-hop rewriting and implied filter-chain behavior are untouched by FIB programming. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "Every automatic filter-chain member Ze" | agrees | Preserved: BGP egress next-hop rewriting and implied filter-chain behavior are untouched by FIB programming. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "Ze always starts. The configuration" | agrees | Preserved: Ze daemon boot, essential-service hold-boot, and rescue-config fallback behavior are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "The rule of 2026-11-23 above," | agrees | Preserved: commit-time backend compatibility checks stay intact; `fib kernel` beside `fib vpp` remains valid and parity testing uses separate `kernel` vs `vpp` runs. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "The two rows of 2026-11-26" | agrees | Preserved: Ze daemon boot, essential-service hold-boot, and rescue-config fallback behavior are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "Each plugin registers its own" | agrees | Preserved: Ze daemon boot, essential-service hold-boot, and rescue-config fallback behavior are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "fails at boot, ze keeps" | agrees | Preserved: Ze daemon boot, essential-service hold-boot, and rescue-config fallback behavior are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "Keep existing plugin failure handling." | agrees | Preserved: Ze daemon boot, essential-service hold-boot, and rescue-config fallback behavior are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "reaches the peers without the" | agrees | Preserved: BGP reactor locking, peer retry lifecycle, shared router-id defaults, and LLGR stale withholding are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "The two reactor commands that" | agrees | Preserved: BGP reactor locking, peer retry lifecycle, shared router-id defaults, and LLGR stale withholding are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "An incomplete BGP peer definition," | agrees | Preserved: BGP reactor locking, peer retry lifecycle, shared router-id defaults, and LLGR stale withholding are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "An accepted configuration commit retries" | agrees | Preserved: BGP reactor locking, peer retry lifecycle, shared router-id defaults, and LLGR stale withholding are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "are leaf-lists, so the config" | agrees | Preserved: firewall address leaf-list editing and validation are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "Table-0 MPLS ingress pushes flow" | agrees | Preserved: labeled table-0 pushes still enter `fib-kernel` / `fib-vpp` via `sysrib`; AC-4 encodes per-member `NHA_ENCAP` MPLS stacks and AC-12 routes single labeled paths carrying `Backup` through `addRichRoute`. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "promises: every authorization store the" | agrees | Preserved: built-in authorization profiles are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "A BGP prefix-list entry may" | agrees | Preserved: policy prefix-list `@group` expansion is untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "Ze accepts by default a" | agrees | Preserved: BGP reactor locking, peer retry lifecycle, shared router-id defaults, and LLGR stale withholding are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "Ze never starts with a" | agrees | Preserved: Ze daemon boot, essential-service hold-boot, and rescue-config fallback behavior are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "The two 2026-11-26 and 2026-11-29" | agrees | Preserved: Ze daemon boot, essential-service hold-boot, and rescue-config fallback behavior are untouched. |
| `docs/architecture/core-design.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_journal_fixes_linux_test.go; the // Design: page of internal/plugins/fib/kernel/backend_linux.go; anchored to internal/plugins/fib/kernel/backend_linux.go (+45 more) | "By default a long-lived stale" | agrees | Preserved: BGP reactor locking, peer retry lifecycle, shared router-id defaults, and LLGR stale withholding are untouched. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/backend_scope_integration_linux_test.go; the // Design: page of internal/plugins/fib/kernel/ecmp_labels_integration_linux_test.go; anchored to internal/plugins/fib/kernel/fibwithhold_integration_linux_test.go (+4 more) | "The RIB code the reactor" | agrees | Preserved: `fib-kernel` and `fib-vpp` consume existing `(system-rib, best-change)` families compiled from the same commit without adding new families. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "The pipe wins: a command" | agrees | Preserved: `show fib kernel`, `show fib vpp`, and `show rib` preserve Ze's single-subject tree, view/selector dispatch, pipe typing/grammar, lowercase kebab-case JSON keys, and table formatting. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "A pipe operation works on the answer of the command before it." | agrees | Preserved: `show fib kernel`, `show fib vpp`, and `show rib` preserve Ze's single-subject tree, view/selector dispatch, pipe typing/grammar, lowercase kebab-case JSON keys, and table formatting. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "When BGP graceful restart is" | agrees | Preserved: BGP graceful-restart marker storage reservation is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "output, a record holding scalar" | agrees | Preserved: `show fib kernel`, `show fib vpp`, and `show rib` preserve Ze's single-subject tree, view/selector dispatch, pipe typing/grammar, lowercase kebab-case JSON keys, and table formatting. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "'s declared pipes away from" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "MTU, MAC address, and interface/IP" | agrees | Preserved: declarative interface configuration and shell `ze interface` verbs are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "stay: they change the machine's" | agrees | Preserved: declarative interface configuration and shell `ze interface` verbs are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "Each operational subject owns one" | agrees | Preserved: `show fib kernel`, `show fib vpp`, and `show rib` preserve Ze's single-subject tree, view/selector dispatch, pipe typing/grammar, lowercase kebab-case JSON keys, and table formatting. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "are standard pipe commands across" | agrees | Preserved: `show fib kernel`, `show fib vpp`, and `show rib` preserve Ze's single-subject tree, view/selector dispatch, pipe typing/grammar, lowercase kebab-case JSON keys, and table formatting. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "fits the terminal horizontally. Ze" | agrees | Preserved: `show fib kernel`, `show fib vpp`, and `show rib` preserve Ze's single-subject tree, view/selector dispatch, pipe typing/grammar, lowercase kebab-case JSON keys, and table formatting. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "Identity-keyed maps no longer exist" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "field names across all five" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "Uniform route payload shape and" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "keys declares one default selector:" | agrees | Preserved: `show fib kernel`, `show fib vpp`, and `show rib` preserve Ze's single-subject tree, view/selector dispatch, pipe typing/grammar, lowercase kebab-case JSON keys, and table formatting. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "When the one word typed" | agrees | Preserved: `show fib kernel`, `show fib vpp`, and `show rib` preserve Ze's single-subject tree, view/selector dispatch, pipe typing/grammar, lowercase kebab-case JSON keys, and table formatting. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "A word left over after" | agrees | Preserved: `show fib kernel`, `show fib vpp`, and `show rib` preserve Ze's single-subject tree, view/selector dispatch, pipe typing/grammar, lowercase kebab-case JSON keys, and table formatting. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "Every command declares, for each" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "key has the BGP address" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "Before the first release Ze" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "A command may not register" | agrees | Preserved: `show fib kernel`, `show fib vpp`, and `show rib` preserve Ze's single-subject tree, view/selector dispatch, pipe typing/grammar, lowercase kebab-case JSON keys, and table formatting. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "A configured object whose name" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "The one word typed after" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "is pre-processing: it narrows the" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "The BGP peers are their" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "answers the peer rows themselves," | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "answers the BGP summary as" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "the state cell of each" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "names the configured peer in" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "Every operational JSON key and" | agrees | Preserved: `show fib kernel`, `show fib vpp`, and `show rib` preserve Ze's single-subject tree, view/selector dispatch, pipe typing/grammar, lowercase kebab-case JSON keys, and table formatting. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | ". The key still accepts" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "Thomas said (voice-transcribed) “we also" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "selects peers in remote AS" | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "selects a configured name only." | agrees | Preserved: BGP CLI command structure, pipe typing, and operational payload formatting are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/cmd_show.go; the // Design: page of internal/plugins/fib/vpp/register_shapes.go (+1 more) | "A named commit holds announcements" | agrees | Unchanged by this spec: `request commit announce` and `send bgp` behavior are untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/events/events.go; the // Design: page of internal/plugins/fib/kernel/inertness_test.go | "Every engine operation names the" | agrees | Preserved: internal EventBus topics `(system-rib, best-change)` and test fixtures keep existing plugin process-protocol contracts. |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/events/events.go; the // Design: page of internal/plugins/fib/kernel/inertness_test.go | "Engine-to-plugin event delivery never drops" | agrees | Preserved: EventBus best-change delivery remains lossless; neither `fib-kernel` nor `fib-vpp` drops incoming batches. |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/events/events.go; the // Design: page of internal/plugins/fib/kernel/inertness_test.go | "At boot, a plugin that" | agrees | Preserved: optional-dependency boot failure handling in the plugin manager is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/plugins/fib/kernel/events/events.go; the // Design: page of internal/plugins/fib/kernel/inertness_test.go | "Narrow exception to the 2026-11-23" | agrees | Preserved: `AllowsASSetOrigination` and ExaBGP process grants are unrelated to FIB dataplane programming. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | anchored to internal/plugins/fib/kernel/nexthop_linux.go | "When a primary link fails," | agrees | Preserved: `fib-kernel` continues direct per-route LFA/TI-LFA backup rewrites without moving single-path or protected kernel routes onto nexthop objects (only ECMP routes in AC-4 use NH groups). |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | anchored to internal/plugins/fib/kernel/nexthop_linux.go | "Fast-reroute metrics are split by" | agrees | Preserved: OSPF keeps `ze_ospf_fast_reroute_backups_computed` and no reverse FIB-to-OSPF backup metric event is added. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Ze refuses to run VPP" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Ze knows how to manage and restart an external VPP:" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "After a failure, when the VPP process is alive," | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "When VPP could have crashed or stopped forwarding," | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "One timer: the alive test" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "As soon as a loss is declared," | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "has exactly two forms. (1)" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Blackholing during the restart is accepted." | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "systemd configuration: Ze cannot be" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Two limits. The alive test" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Form (1) adopts on the" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "A recovery deadline and a" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "After a withdrawal Ze keeps" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "The VPP loss itself triggers" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Ze's own VPP build is always installed with Ze:" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Ze starts only its own" | agrees | Preserved: VPP v26.06 remains the sole target VPP release (`FibPath.Preference` and `FIB_API_PATH_TYPE_DROP` use existing v26.06 binary APIs with no new VPP patch or packaging change). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Every Ze patch is ported" | agrees | Preserved: VPP v26.06 remains the sole target VPP release (`FibPath.Preference` and `FIB_API_PATH_TYPE_DROP` use existing v26.06 binary APIs with no new VPP patch or packaging change). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Every appliance image carries Ze's" | agrees | Preserved: VPP v26.06 remains the sole target VPP release (`FibPath.Preference` and `FIB_API_PATH_TYPE_DROP` use existing v26.06 binary APIs with no new VPP patch or packaging change). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "means this: nFPM stays the" | agrees | Preserved: VPP v26.06 remains the sole target VPP release (`FibPath.Preference` and `FIB_API_PATH_TYPE_DROP` use existing v26.06 binary APIs with no new VPP patch or packaging change). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "VPP is post-release. The first" | agrees | Preserved: this spec lives under `plan/post-release/features/` and holds zero first-release gates (`ai/META-DECISIONS.md` Goal and scope). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Ze starts VPP only in" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Who starts VPP and which" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "On a Linux server the" | agrees | Preserved: VPP v26.06 remains the sole target VPP release (`FibPath.Preference` and `FIB_API_PATH_TYPE_DROP` use existing v26.06 binary APIs with no new VPP patch or packaging change). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Without Ze's own VPP, Ze" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "A DEB, an RPM and" | agrees | Preserved: VPP v26.06 remains the sole target VPP release (`FibPath.Preference` and `FIB_API_PATH_TYPE_DROP` use existing v26.06 binary APIs with no new VPP patch or packaging change). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "Ze does not work with" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "The time between two tries" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/plugins/fib/vpp/backend.go; the // Design: page of internal/plugins/fib/vpp/fibvpp.go; the // Design: page of internal/plugins/fib/vpp/l3vpn_deployment_integration_linux_test.go (+3 more) | "After a withdrawal for repeated" | agrees | Preserved: VPP lifecycle supervision, pidfd monitoring, recovery timers, and restart/withdrawal policy in the `vpp` component are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to internal/test/cli/cmd_web.go | "The proposed alarm defaults apply" | agrees | Unchanged by this spec: fleet UI alarm defaults, reconnect semantics, rollout controls, device alarms tab, and `ze_fleet_ui` build gating are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to internal/test/cli/cmd_web.go | "Thomas chose the following rule" | agrees | Unchanged by this spec: fleet UI alarm defaults, reconnect semantics, rollout controls, device alarms tab, and `ze_fleet_ui` build gating are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to internal/test/cli/cmd_web.go | "When a critical alarm becomes" | agrees | Unchanged by this spec: fleet UI alarm defaults, reconnect semantics, rollout controls, device alarms tab, and `ze_fleet_ui` build gating are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to internal/test/cli/cmd_web.go | "For Force complete on a" | agrees | Unchanged by this spec: fleet UI alarm defaults, reconnect semantics, rollout controls, device alarms tab, and `ze_fleet_ui` build gating are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to internal/test/cli/cmd_web.go | "Thomas chose “Add the device" | agrees | Unchanged by this spec: fleet UI alarm defaults, reconnect semantics, rollout controls, device alarms tab, and `ze_fleet_ui` build gating are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to internal/test/cli/cmd_web.go | "Do not build the fleet" | agrees | Unchanged by this spec: fleet UI alarm defaults, reconnect semantics, rollout controls, device alarms tab, and `ze_fleet_ui` build gating are untouched. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- EventBus topic `(system-rib, best-change)` carrying `*sysribevents.BestChangeBatch` (`Action`, `Prefix`, `NextHop`, `Interface`, `OnLink`, `Weight`, `Protocol`, `Labels`, `PathMTU`, `RouteType`, `Distance`, `Metric`, `TableID`, `NextHopTableID`, `SRv6SID`, `ECMPPaths`, `Backup`).

### Transformation Path
1. **`fib-kernel` AC-4 / AC-8 path:** `fibKernel.processEvent` -> `changeToRichRoute` -> `addRichRoute` / `replaceRichRoute` / `delRichRoute`. For non-ECMP or discard routes (`len(ECMPPaths) == 0` or `RouteType.Discards()`), `buildRichRoute` emits a standard `netlink.Route` with `Priority = routePriority(Distance, Metric)`. For ECMP routes (`len(buildMultiPathTargets) >= 2`), a nexthop manager (`nexthopManager`) resolves each member's target `(Family, Ifindex, Gateway, OnLink, Encap)` -> canonical key -> acquires/reuses a `rtprotZE` Linux member nexthop ID via `RTM_NEWNEXTHOP`, acquires/reuses a `rtprotZE` `NEXTHOP_GRP_TYPE_MPATH` group ID (`{id, weight}` pairs), installs/replaces the route via raw `RTM_NEWROUTE` carrying `RTA_DST`, `RTA_TABLE`, `RTA_PRIORITY = routePriority(Distance, Metric)`, `RTA_NH_ID = 30`, `RTPROT_ZE` (preserving foreign-protocol refusal in `replaceOwnedRoute` and cleaning superseded priorities), and decrements/frees unreferenced old groups BEFORE unreferenced old members on replace, withdraw, startup sweep, or flush.
2. **`fib-vpp` AC-8 / AC-11 / AC-12 path:** `fibVPP.processEvent` -> `vppChangeOf` (maps `TableID`, `NextHopTableID`, `ECMPPaths`, and `Backup`; clears `Labels`/`SRv6SID`/`PathMTU`/`Backup` on discards) -> `applyChange` (`singlePathPush` returns `false` when `len(Backup) > 0`; `hasRichFields` returns `true` when `len(Backup) > 0`) -> `govppBackend.addRichRoute`:
   - If discard (`DROP`/`UNREACH`/`PROHIBIT`), emits 1 path `{Type: pathType, Weight: 1}` (AC-11).
   - Otherwise builds all primary/ECMP paths (`Preference = 0`, explicit `Weight` independent of `Metric`, own `Labels`), requires >=1 primary path, then appends each valid `r.Backup` member (`toFibPath` with `Preference = 1`, `applyPathLabels` if `Backup[i].Labels` non-empty) and sends one `ip_route_add_del_v2` (`IsAdd: true`, `IsMultipath: false`, `Src: ze-fib-vpp`) via `routeSource.sendRoute` (AC-8, AC-12).
3. **GoVPP stub & CLI/fixture observability:** `cmd_vpp_stub.go` receives raw `ip_route_add_del_v2` frames, `vppStubRouteTable` stores full `fib_types.FibPath` structs verbatim, and `decodeFIBPath` writes `preference` and `type` alongside `next_hop`, `weight`, and `labels` to the JSONL stub log.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `sysrib` -> `fib-kernel` / `fib-vpp` | EventBus `(system-rib, best-change)` JSON / typed payload (unchanged schema) | Yes (existing wire contract preserved) |
| `fib-kernel` <-> Linux kernel (`NETLINK_ROUTE`) | Raw `RTM_NEWNEXTHOP` / `RTM_DELNEXTHOP` / `RTM_GETNEXTHOP` (`unix.Nhmsg`, `NHA_*`) and raw `RTM_NEWROUTE` (`RTA_NH_ID = 30`) | No (unit fake + Linux QEMU netns integration pending) |
| `fib-vpp` <-> VPP / `vpp_stub` (`GoVPP`) | Existing `ip_route_add_del_v2` carrying `fib_types.FibPath.Type` (`DROP`) and `FibPath.Preference` (`0`/`1`) | No (`fibvpp_test.go`, `.ci`, and VPP v26.06 live proof pending) |

### Changed-Wire Census

**Search evidence:** Searched `internal/` and `vendor/` via `grep -rn` for `MultiPath`, `RTM_NEWNEXTHOP`, `RTA_NH_ID`, `NHA_`, `routePriority`, `Backup`, `Preference`, `FIB_API_PATH_TYPE_DROP`, and `decodeIPRoute` (`cmd_vpp_stub*.go`, `routewatch/maintable_linux.go`, `held_routes_message_linux.go`, `kernel_integration_linux_test.go`, `plugins/fib/kernel/`, `plugins/fib/vpp/`, `test/fixture/`). Positive controls: found `internal/core/routewatch/maintable_linux.go` (`attrNexthopID = 30` reader), `internal/plugins/kernel/kernel_integration_linux_test.go` (`nexthopRequest` writer/test), `internal/plugins/iface/netlink/held_routes_message_linux.go` (`attrNexthopID`), `vendor/go.fd.io/govpp/binapi/fib_types/fib_types.ba.go` (`FibPath.Preference`), and `internal/test/cli/cmd_vpp_stub.go` (`decodeFIBPath`). No Python/shell writers or readers touch `NHA_*` or `FibPath.Preference`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `(system-rib, best-change)` | writer | `internal/component/sysrib/` (`routeViewAuthority.publish`, `routeViewOutput.withdraw`) & `internal/component/sysrib/events/events.go` (`BestChangeBatch.MarshalJSON`) | Already emits `Distance`, `Metric`, `RouteType`, `Weight`, `ECMPPaths`, `Backup` | Preserve unchanged: schema already carries all fields needed by AC-4..AC-12 |
| `(system-rib, best-change)` | reader | `internal/plugins/fib/kernel/fibkernel.go`, `internal/plugins/fib/vpp/fibvpp.go`, `internal/plugins/fib/dummy/`, `internal/plugins/fib/p4/`, external plugins | `fibkernel` already consumes all fields; `fibvpp` skips `Backup` | Change `fibvpp.go`/`tables.go` to read `Backup`; preserve JSON wire compatibility for all other consumers |
| Linux rtnetlink `RTM_NEWNEXTHOP` / `RTM_DELNEXTHOP` / `RTA_NH_ID` | writer | `internal/plugins/fib/kernel/` (`nexthop_linux.go`, new nexthop object manager) & test helper `internal/plugins/kernel/kernel_integration_linux_test.go` (`nexthopRequest`) | `fib-kernel` currently writes `RTA_MULTIPATH` for ECMP; no production `RTM_NEWNEXTHOP` writer exists | Change `fib-kernel` ECMP path to write `RTM_NEWNEXTHOP` objects + groups and `RTA_NH_ID = 30` routes; preserve `RTPROT_ZE` (250) and `RTA_PRIORITY` |
| Linux rtnetlink `RTM_NEWNEXTHOP` / `RTM_DELNEXTHOP` / `RTA_NH_ID` | reader | Linux kernel `net/ipv4/nexthop.c`, `internal/core/routewatch/maintable_linux.go` (`parseRoute`), `internal/plugins/iface/netlink/held_routes_message_linux.go` | Both Ze readers already decode `attrNexthopID = 30`; `routewatch` already subscribes to `RTNLGRP_NEXTHOP` | Preserve existing Ze readers unchanged; verify kernel dumps `RTM_GETNEXTHOP` and cascades cleanly |
| GoVPP `ip_route_add_del_v2` (`fib_types.FibPath`) | writer | `internal/plugins/fib/vpp/backend.go` (`addRichRoute`, `toFibPath`), `mpls.go` (`addMPLSRoute`) | `Preference` defaults to `0` (`uint8`); `Type` already emits `FIB_API_PATH_TYPE_DROP` | Change `addRichRoute` to emit `Preference = 1` on `Backup` paths (`Preference = 0` on primaries) and keep `Weight` independent of `Metric` |
| GoVPP `ip_route_add_del_v2` (`fib_types.FibPath`) | reader | External VPP v26.06 (`src/vnet/fib/fib_api.c` `fib_api_path_decode`) & `internal/test/cli/cmd_vpp_stub.go` (`decodeFIBPath`) & `cmd_vpp_stub_routes.go` (`mutateRouteV2`, `lookupV2`) | Stub stores full `FibPath` in memory, but `decodeFIBPath` logs only `next_hop`, `weight`, `labels`; external VPP v26.06 decodes `preference` and `type` natively | Change `decodeFIBPath` to also log `preference` (offset 13) and `type` (offset 14..18); VPP v26.06 reader needs no change |

### Integration Points
- `internal/plugins/fib/kernel/backend_linux.go` (`netlinkBackend`, `replaceOwnedRoute`, `listZeRoutes`, `close`) + `fibkernel.go` (`startupSweep`, `flushRoutes`) - coordinate nexthop object/group lifecycle and stale cleanup alongside routes.
- `internal/plugins/fib/vpp/fibvpp.go` + `tables.go` + `backend.go` - extend `vppChangeOf`, `hasRichFields`, `singlePathPush`, `changeToRichRoute`, `vppRichRoute`, and `addRichRoute`.
- `internal/test/cli/cmd_vpp_stub.go` (`decodeFIBPath`) - log `preference` and `type` in stub JSONL output for `.ci` assertions.
- `internal/test/fixture/` + `test/plugin/` + `test/vpp/` - register and execute `fib-kernel-vpp-parity.ci`, `vpp-blackhole-drop.ci`, `vpp-fib-lfa-backup.ci`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Both `fib-kernel` and `fib-vpp` remain pure subscribers to `(system-rib, best-change)` and program dataplane state solely inside their own backend plugins |
| No unintended coupling (components stay isolated) | Yes | Nexthop objects stay internal to `fib-kernel`; `FibPath.Preference` stays internal to `fib-vpp` (guarded by `ze_vpp`); no sysrib/OSPF/BGP API changes |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `buildRichRoute` / `replaceOwnedRoute` / `startupSweep` in `fib-kernel` and `vppChangeOf` / `addRichRoute` / `routeSource.sendRoute` in `fib-vpp` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Only slices (`Backup`) with `next-hop-table-id` mutations are cloned inside `vppChangeOf`, matching `ECMPPaths`; netlink request serialization reuses flat byte buffers |
| Registration over hardcoding, outbound | Yes | Only new test fixtures register in `internal/test/fixture/register_*.go` via existing `init()` registration; no core switch/factory changes |
| Registration over hardcoding, inbound | Yes | Searched `internal/plugins/fib/` and `internal/test/fixture/`: no central table/switch learns AC-4..AC-12 except fixture `Register` calls matching existing `vpp-fib-ecmp` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Linux kernel on target appliance and CI/QEMU runners supports `RTM_NEWNEXTHOP`, `NHA_GROUP` (`NEXTHOP_GRP_TYPE_MPATH`), `NHA_OIF`, `NHA_GATEWAY`, `NHA_ENCAP`, and `RTA_NH_ID` (Linux >= 5.3; Ze ships 6.18 / 7.4). | `internal/core/routewatch/maintable_linux.go` (`RTNLGRP_NEXTHOP`, `attrNexthopID = 30`) and `internal/plugins/kernel/kernel_integration_linux_test.go` (`TestIntegration_KernelImporterFollowsANexthopObjectDeleted`) already pass on Ze's Linux kernel. | Nexthop object creation fails with `EOPNOTSUPP`; would need capability/doctor error instead of silent fallback. | Linux netns integration test `TestKernelNexhopGroupIntegration` | confirmed |
| A-2 | Linux `nexthop` objects accept `NHA_ENCAP` (MPLS/SEG6/next-table) only when `NHA_OIF` (or `NHA_BLACKHOLE`) is set, and allow `NHMsg.Family = AF_INET6` (`NHA_GATEWAY`) on member objects used by an IPv4 route's `RTA_NH_ID` group. | Linux `net/ipv4/nexthop.c` `nh_validate_gw` requires `NHA_OIF` on non-blackhole nexthops and validates gateway family against `nhm_family`. | Gateway-only ECMP member (without explicit `Interface`) fails `EINVAL` if `NHA_OIF` is omitted, or RFC 5549/8950 IPv4-via-IPv6 fails if `Family != AF_INET6`. | `RouteGetWithOptions` `NHA_OIF` resolution + IPv4-via-IPv6 integration case in `TestKernelNexhopGroupIntegration` | confirmed |
| A-3 | In VPP v26.06 (`src/vnet/fib/fib_api.c`, `fib_path_list.c`), passing primary path(s) with `FibPath.Preference = 0` and `Backup` path(s) with `FibPath.Preference = 1` in one `ip_route_add_del_v2` (`IsMultipath: false`) causes VPP to forward 100% via preference-0 primary path(s) while primary link/adjacency is up, and automatically switch forwarding to preference-1 backup path(s) when primary goes down without any API rewrite. | Pinned VPP v26.06 `fib_types.api` + `fib_api_path_decode` (`out->frp_preference = in->preference`) + `fib_path_list_mk_lb` + owner ruling `3b485fdeef` (2026-12-27). | Backup could load-share in steady state or fail to activate on interface down, requiring explicit VPP patch or different API flags. | Live VPP v26.06 proof `TestVPPFibBackupFailoverDeployment` on `ze-vpp-deployment:latest` | confirmed |
| A-4 | On a kernel ECMP route where one member has a gateway without an interface and `NHA_OIF` is resolvable via `RouteGetWithOptions`, transient unresolvability of a gateway before connected routes settle belongs in `fib-kernel`'s existing pending retry queue (`pendingChanges`). | `internal/plugins/fib/kernel/fibkernel.go` retries failed route installs with exponential backoff + replay reconciliation. | Route could permanently fail instead of converging once connected/underlay route installs. | Unit test for `RouteGetWithOptions` miss + retry in `TestKernelNexhopGroup` | confirmed |
| A-5 | `vpp-blackhole-drop.ci` can verify `FIB_API_PATH_TYPE_DROP` through the existing VPP GoVPP stub once `decodeFIBPath` logs `"type"`, and live VPP v26.06 drop behavior is consistent with `TestVPPL3VPNDataplane` / `vpp-fib-route` patterns. | `internal/test/cli/cmd_vpp_stub.go` (`decodeIPRoute` / `decodeFIBPath`) and `internal/plugins/fib/vpp/backend.go` (`FIB_API_PATH_TYPE_DROP`). | Would need live VPP drop test in addition to stub test if VPP rejects `FIB_API_PATH_TYPE_DROP` for any address family or VRF table. | `test/vpp/vpp-blackhole-drop.ci` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Linux kernel cascade-deletes active routes if a nexthop group ID is deleted while still referenced by `RTA_NH_ID`, or rejects `RTM_DELNEXTHOP` with `EBUSY` if a member is still in a group. | Missing routes after ECMP update/withdraw or `EBUSY` logs in `fib-kernel`. | Reference-count member and group IDs inside `nexthopManager`; strictly apply order: install/replace route -> remove old route's group ref (delete group if refcount 0) -> remove old group's member refs (delete members if refcount 0); on failure, undo newly acquired objects in reverse order (route, group, members). |
| R-2 | Leftover `rtprotZE` nexthop groups/members from a crashed Ze process collide with new allocated IDs or leak permanently in kernel. | Existing NH IDs remain in `ip nexthop show` after Ze restart, or `EEXIST` on `RTM_NEWNEXTHOP`. | Allocate new IDs above `0x40000000` (avoiding low operator-configured IDs); dump `RTM_GETNEXTHOP` on startup, skip any foreign/existing ID in allocator, mark `rtprotZE` objects stale, claim ones reused during replay, and sweep un-claimed stale groups BEFORE stale members after `sweepDelay` (and on `flushRoutes`). |
| R-3 | `fib-kernel` external-change watcher (`listZeRoutes`, `recoverMissingRoutes`, `reassertRichRoute`) misreads an `RTA_NH_ID` ECMP route as having 0/1 next hops or clobbers it via `RouteChange` without `RTA_NH_ID`. | `degraded` false positives or ECMP collapsed to single path after replay. | Resolve `attrNexthopID` in `listZeRoutes` (reading cached/dumped group member count so `nextHops` reflects real ECMP width), return `(false, nil)` from `reassertRichRoute` for `len(r.ECMPPaths) > 0` so replay goes via `replaceOwnedRoute` + `RTA_NH_ID`, and keep foreign-protocol slot checks intact. |
| R-4 | A single-path labeled route carrying an LFA/TI-LFA `Backup` (`len(Labels) > 0` and `len(Backup) > 0`) would be hijacked by `isSinglePathMPLS` -> `processMPLSChange` -> `addMPLSRoute`, silently dropping the backup path. | `TestFibVPPBackupHandling` shows `addMPLSRoute` called instead of `addRichRoute` when both `Labels` and `Backup` are set. | Update `vppChange.singlePathPush()` in `internal/plugins/fib/vpp/fibvpp.go` to return `false` when `len(c.Backup) > 0` so `applyChange` routes it to `addRichRoute` (which already applies `applyPathLabels` on primary paths and `Backup` paths). |
| R-5 | An unordered primary-vs-backup route or mixed `RouteTypeBlackhole` with `Backup` causes VPP to misprogram drop or backup preference. | Non-`DROP` blackhole path or non-zero preference on primary path in `TestFibVPPBackupHandling`. | Strip `c.Backup = nil` inside `vppChangeOf` when `c.RouteType.Discards()`, and require at least one valid primary path before appending `Preference = 1` backup paths in `addRichRoute`. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Kernel ECMP routes could fail install (`EINVAL`/`EBUSY`) or lose routes on group deletion (R-1); single-path labeled routes with TI-LFA backup could lose backup protection on VPP (R-4); VPP primary/backup preference bug could load-share onto a backup loop. |
| How is it reverted? | Single commit revert restores inline `RTA_MULTIPATH` on kernel and primary-only encoding on VPP with zero persistent schema or config changes. |
| Who else touches this path? | `spec-vrf-5-dynamic.md` (graceful drain/reload across network instances) and `spec-fib-depth` / `spec-fib-lfa-backup-takeover` already landed on `internal/plugins/fib/`. No other live spec edits `fib/kernel/nexthop_linux.go` or `fib/vpp/fibvpp.go`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `fibKernel.processEvent` (`ECMPPaths` non-empty) | → | `buildRichRoute` / `nexthopManager` `RTM_NEWNEXTHOP` + `RTM_NEWROUTE` (`RTA_NH_ID`) | `TestKernelNexhopGroup` |
| `fibKernel.processEvent` (`Distance` / `Metric` set) | → | `buildRichRoute` (`routePriority(r.Distance, r.Metric)`) | `TestKernelMetric` |
| `fibVPP.processEvent` (`BestChangeEntry.Backup` set) | → | `vppChangeOf` -> `addRichRoute` (`FibPath.Preference = 1`) | `TestFibVPPBackupHandling`, `TestVPPFibBackupFailoverDeployment` |
| `bgp-rib` -> `sysrib` -> `fib-kernel` / `fib-vpp` | → | Parity across `interface backend kernel` & `interface backend vpp` | `fib-kernel-vpp-parity` (`test/plugin/fib-kernel-vpp-parity.ci`) |
| `bgp` `blackhole` honor -> `sysrib` -> `fib-vpp` | → | `routeTypeToVPP` (`FIB_API_PATH_TYPE_DROP`) -> stub log | `vpp-blackhole-drop` (`test/vpp/vpp-blackhole-drop.ci`) |
| `ospf` `fast-reroute` -> `sysrib` -> `fib-vpp` | → | `FibPath.Preference` primary=0 + backup=1 -> stub log | `vpp-fib-lfa-backup` (`test/vpp/vpp-fib-lfa-backup.ci`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-4 | ECMP change (`len(ECMPPaths) > 0` yielding 2+ distinct targets) emitted to `fib-kernel` | `fib-kernel` creates `rtprotZE`-marked Linux nexthop member objects and a `NEXTHOP_GRP_TYPE_MPATH` nexthop group via `RTM_NEWNEXTHOP`, installs/replaces the route with `RTA_NH_ID` pointing at that group ID (carrying `RTA_PRIORITY = routePriority(Distance, Metric)` and NO `RTA_MULTIPATH`/`RTA_GATEWAY`/`RTA_OIF`), and releases obsolete groups before obsolete members on replace, withdraw, stale sweep, and flush (`TestKernelNexhopGroup`, `TestKernelNexhopGroupIntegration`). | Single-path routes, discard routes (`RTN_*`), and kernel LFA backup rewrites (`ospf-ext-6-ti-lfa.md` Decision of 2026-12-04) stay direct netlink routes without nexthop objects because moving every route onto nexthop objects is explicitly forbidden. |
| AC-8 | `BestChangeEntry` with `Distance` and/or `Metric` set delivered to `fib-kernel` and `fib-vpp` | Kernel sets `RTA_PRIORITY = routePriority(r.Distance, r.Metric)` on both direct and `RTA_NH_ID` ECMP routes (administrative distance takes precedence over raw metric; never overwrites non-zero distance with metric). VPP `addRichRoute` / `toFibPath` preserves `Weight` (`defaultWeight()` or explicit ECMP ratio) strictly independent of `r.Metric` (`TestKernelMetric`, `TestFibVPPMetricDoesNotChangePathWeight`). | Direct `RichRoute` callers with `Distance == 0` preserve explicit `Metric` on kernel as `routePriority` already defines; unweighted VPP paths normalize `Weight == 0` to `1` per VPP ECMP semantics. |
| AC-10 | Same RIB route selection (unicast IPv4/IPv6, ECMP, blackhole, withdrawal) run under `interface backend kernel` and `interface backend vpp` | Both `fib-kernel` and `fib-vpp` program matching prefix/next-hop/ECMP/drop state (`test/plugin/fib-kernel-vpp-parity.ci` exits 0 confirming identical effective route sets across backends). | Backend-specific representations differ by platform (`RTA_NH_ID`/kernel proto 250 on Linux vs `ip_route_add_del_v2` / `ze-fib-vpp` on VPP); parity holds over effective forwarding destinations, ECMP sets, and drop vs unicast disposition. |
| AC-11 | Route honored as RFC 7999 BLACKHOLE (`RouteTypeBlackhole`) under `interface backend vpp` | `vppChangeOf` clears `Labels`/`SRv6SID`/`PathMTU`/`Backup` and `addRichRoute` programs `FIB_API_PATH_TYPE_DROP` (`Weight: 1`) into VPP; `test/vpp/vpp-blackhole-drop.ci` proves covered honored prefix installs `FIB_API_PATH_TYPE_DROP`. | A prefix from the same peer NOT covered by `blackhole prefixes` stays programmed as `FIB_API_PATH_TYPE_NORMAL`, enforcing RFC 7999 Section 3.3 selective blackholing. |
| AC-12 | Route carrying `BestChangeEntry.Backup` (OSPF LFA or TI-LFA backup, including single-path labeled routes with repair labels) delivered to `fib-vpp` | Under C-2 = (a), `vppChangeOf` clones and table-maps `Backup`, `singlePathPush`/`hasRichFields`/`changeToRichRoute` route it through `addRichRoute`, and VPP receives primary/ECMP path(s) with `FibPath.Preference = 0` beside valid `Backup` path(s) with `FibPath.Preference = 1` (and uniform-mode `Labels` when present). Steady-state traffic uses primary path(s) only; link/adjacency failure of primary shifts traffic in VPP onto backup with zero control-plane rewrite (`TestFibVPPBackupHandling`, `test/vpp/vpp-fib-lfa-backup.ci`, `TestVPPFibBackupFailoverDeployment`). | `RouteType.Discards()` routes strip `Backup` in `vppChangeOf` so a blackhole never retains a forwarding backup path; `fib-kernel` keeps suppressing `Backup` per `ospf-ext-6-ti-lfa.md` Decision of 2026-12-04. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs ECMP routing on Linux kernel (`fib-kernel`) | `bgp`/`ospf`/`sysrib` -> `BestChangeEntry` (`ECMPPaths`) -> `fib-kernel` `nexthopManager` -> `RTM_NEWNEXTHOP` group + `RTA_NH_ID` route -> Linux FIB | `TestKernelNexhopGroupIntegration` |
| 2 | Uses same RIB selection on Linux kernel and VPP | `fakefib`/`bgp` -> `sysrib` -> `fib-kernel` & `fib-vpp` (`vpp_stub`) -> parity observer verifies matching installed sets | `test/plugin/fib-kernel-vpp-parity.ci` |
| 3 | Honors RFC 7999 BLACKHOLE community on VPP | `peer` announces tagged prefix -> `bgp-rib` authorizes -> `sysrib` -> `fib-vpp` -> `IPRouteAddDelV2` (`FIB_API_PATH_TYPE_DROP`) | `test/vpp/vpp-blackhole-drop.ci` |
| 4 | Enables OSPF `fast-reroute` (LFA/TI-LFA) with VPP dataplane | `ospf` SPF LFA -> `sysrib` (`Backup`) -> `fib-vpp` (`Preference: 0` primary + `Preference: 1` backup) -> VPP dataplane failover | `test/vpp/vpp-fib-lfa-backup.ci` & `TestVPPFibBackupFailoverDeployment` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestKernelNexhopGroup` (`internal/plugins/fib/kernel/fibkernel_test.go`) | AC-4: ECMP route builds member NHs + MPATH group (`rtprotZE`), installs `RTA_NH_ID`, deletes route before group before members, avoids stale foreign IDs, handles failure rollback and unresolvable gateway retry | |
| `TestKernelNexhopGroupIntegration` (`internal/plugins/fib/kernel/nexthop_group_integration_linux_test.go`) | AC-4: Real Linux netns proves `RTM_NEWNEXTHOP` group creation, `RTA_NH_ID` route lookup, MPLS/IPv4-via-IPv6 members, group update with zero cascade drop, and zero leaked `rtprotZE` NHs after withdraw & flush | |
| `TestKernelMetric` (`internal/plugins/fib/kernel/fibkernel_test.go`) | AC-8: Kernel `RTA_PRIORITY` preserves `routePriority(Distance, Metric)` across direct and `RTA_NH_ID` ECMP routes | |
| `TestFibVPPMetricDoesNotChangePathWeight` (`internal/plugins/fib/vpp/fibvpp_test.go`) | AC-8: Varying `BestChangeEntry.Metric` leaves `FibPath.Weight` unchanged (`defaultWeight()` or explicit ECMP weight) | |
| `TestFibVPPBackupHandling` (`internal/plugins/fib/vpp/fibvpp_test.go`) | AC-12: `vppChangeOf` table-maps `Backup` and strips on discard; `singlePathPush` allows labeled+backup through `addRichRoute`; primary/ECMP get `Preference = 0`, backups get `Preference = 1` + uniform repair labels | |
| `TestVPPFibBackupFailoverDeployment` (`internal/plugins/fib/vpp/backup_deployment_integration_linux_test.go`) | AC-12: Live VPP v26.06 (`ze-vpp-deployment:latest`) proves steady-state traffic takes `Preference=0` primary only and auto-switches to `Preference=1` backup on primary link down with no control-plane rewrite | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Metric (`uint32`) | 0-4294967295 | 4294967295 | N/A (uint32) | Bounded on Linux `maxNetlinkInt` (`nexthop_linux.go`) |
| Linux NH ID (`uint32`) | `0x40000000..0xffffffff` | `0xffffffff` | `< 0x40000000` (skips operator/low IDs) | N/A (`uint32`) |
| `FibPath.Preference` (`uint8`) | 0 (`primary`) - 1 (`backup`) | 255 | N/A (`uint8`) | N/A (`uint8`) |
| ECMP + Backup path count (`NPaths`) | 1-255 (`uint8`) | 255 | 0 (refused) | >255 (error from `routeSource.sendRoute`) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fib-kernel-vpp-parity` | `test/plugin/fib-kernel-vpp-parity.ci` | AC-10: `needs-linux:caps=net-admin` test compares installed routes for identical RIB selection across `kernel` and `vpp` (stub) backends | |
| `vpp-blackhole-drop` | `test/vpp/vpp-blackhole-drop.ci` | AC-11: Authorized BLACKHOLE prefix produces `FIB_API_PATH_TYPE_DROP`; unauthorized survivor prefix stays `FIB_API_PATH_TYPE_NORMAL` | |
| `vpp-fib-lfa-backup` | `test/vpp/vpp-fib-lfa-backup.ci` | AC-12: OSPF `fast-reroute` on VPP programs `preference=0` primary + `preference=1` backup path via `fib-vpp` into `vpp_stub` | |

### Interop Tests (Scope: protocol)
N-A: AC-4, AC-8, AC-10, AC-11, and AC-12 change local FIB dataplane programming only and introduce no BGP/OSPF/IS-IS wire format changes (RFC 7999 and RFC 5286 control-plane interop already exist in `bgp-rfc7999-blackhole-frr` and OSPF LFA unit suites; live VPP dataplane failover is proved by `TestVPPFibBackupFailoverDeployment`).

## Subsystems changed
- `internal/plugins/fib/kernel` - Linux `rtprotZE` nexthop object/group manager, `RTA_NH_ID` route programming, startup stale sweep, flush, `listZeRoutes` NH-group width resolution, and `TestKernelMetric` / `TestKernelNexhopGroup` tests.
- `internal/plugins/fib/vpp` - `vppChangeOf` `Backup` cloning/table-mapping and discard stripping, `singlePathPush` / `hasRichFields` / `changeToRichRoute` / `vppRichRoute` backup support, `FibPath.Preference` (`0` primary, `1` backup) encoding in `addRichRoute`, metric-weight independence test, `TestFibVPPBackupHandling`, and live VPP backup failover integration test.
- `internal/test/cli` - `decodeFIBPath` logging of `"preference"` and `"type"` fields for VPP stub JSONL log assertions.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No new YANG nodes; reuses `interface backend`, `fib { kernel / vpp }`, `bgp blackhole`, and `ospf fast-reroute` |
| YANG validation constraints | N-A | No new YANG leaves added |
| YANG custom validators | N-A | No new YANG validators required |
| CLI commands/flags | N-A | Existing `show fib kernel`, `show fib vpp`, `show rib` suffice; no new CLI verbs |
| CLI grammar (keyword before value) | N-A | No new CLI grammar added |
| Editor autocomplete | N-A | No new schema nodes or dynamic completers |
| Functional test for new RPC/API | Yes | `test/plugin/fib-kernel-vpp-parity.ci`, `test/vpp/vpp-blackhole-drop.ci`, `test/vpp/vpp-fib-lfa-backup.ci` |
| Pipe completeness | N-A | No CLI output commands added or modified |
| Env var registration | N-A | No new `ze.*` environment variables introduced |
| Doctor check for runtime dependencies | N-A | Uses existing `NETLINK_ROUTE` socket (`fib-kernel`) and GoVPP socket (`fib-vpp`); no new kernel module, file path, socket, binary, or port (`reportCodeFIBSyncFailure` / `codeRouteFailed` handle runtime failures) |
| Doctor code per problem class | N-A | Failed netlink NH/route installs use existing `reportCodeFIBSyncFailure`; failed VPP installs use existing `codeRouteFailed`; note `doctor-fib-backup-not-programmed` remains scoped to `fib-kernel` only (VPP programs backups natively under C-2 = (a)) |
| Prometheus counters/metrics | N-A | Existing `fib-kernel` and `fib-vpp` route install/error counters track all programmed routes uniformly |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP SAFI, capability, or path attribute added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/route-installation.md` (AC-10 parity proof), `features/rfc-7999-blackhole.md` (AC-11 drop proof); both currently `experimental` (`partial` scope) per `./le feature report` |
| 2 | Config syntax changed? | No | Verified against `ze-fib-conf.yang`, `ze-fib-vpp-conf.yang`, `ze-ospf-conf.yang` -- no syntax change |
| 3 | CLI command added/changed? | No | Existing `show fib kernel` / `show fib vpp` unchanged |
| 4 | API/RPC added/changed? | No | `(system-rib, best-change)` contract unchanged |
| 5 | Plugin added/changed? | Yes | Existing plugins `fib-kernel` and `fib-vpp` extended (`docs/guide/vpp.md`, `docs/guide/configuration.md`) |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`, `docs/guide/configuration.md` (`fast-reroute` section mentions VPP native backup support while kernel stays unprogrammed; parity/blackhole VPP notes) |
| 7 | Wire format changed? | No | Internal Linux netlink (`RTA_NH_ID`/`RTM_NEWNEXTHOP`) and existing GoVPP `FibPath` fields; no BGP/OSPF wire format change |
| 8 | Plugin SDK/protocol changed? | No | No `pkg/plugin/` SDK or external process-protocol change |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc5286.md` & `standards/rfc/short/rfc7999.md` (update prose/test references for VPP native LFA backup and VPP BLACKHOLE proof where cited; check `./le rfc check`) |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` if fixture/stub capabilities list `decodeFIBPath` `preference`/`type` fields or new VPP `.ci` tests |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | Check `website/compare/igp.md` (references `fib-kernel` `backup_report.go`) and `website/compare/bgp/operations.md` / `nos.md` for accurate distinction between kernel and VPP |
| 12 | Internal architecture changed? | Yes | `docs/architecture/fib/fib-vpp-route-ownership.md`, `docs/architecture/fib/README.md`, `docs/architecture/core-design.md` (kernel NH-group anchor), `docs/research/vpp-deployment-reference.md` (`FibPath.Preference` `## Facts`) |
| 13 | Route metadata keys added/changed? | No | Existing `forwarding-action` / `Backup` metadata unchanged |
| 14 | Prometheus counters added/changed? | No | No new metrics added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new plugins, event topics, commands, or capabilities added (only test fixtures under `internal/test/fixture`) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Check `./le spec citation anchors spec plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md` across every phase and update affected anchors (`core-design.md`, `fib-vpp-route-ownership.md`, `docs/guide/vpp.md`, `features/*.md`, `website/compare/*.md`) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `docs/guide/configuration.md` `fast-reroute` text and `docs/guide/vpp.md` route table against updated VPP backup behavior |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/route-installation.md`, `features/rfc-7999-blackhole.md` | Scope gaps declare AC-10 and AC-11 as unimplemented/untested; `Real-path tests` omits `fib-kernel-vpp-parity.ci` and `vpp-blackhole-drop.ci` | Phase 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md`, `docs/guide/configuration.md` | `docs/guide/configuration.md` `fast-reroute` states backup is not yet programmed (true on kernel, now supported on VPP); `docs/guide/vpp.md` lacks VPP LFA/TI-LFA `Preference` backup behavior and blackhole/parity test notes | Phase 5 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: ./le doc pages list path` found only `website/faq/faq.md` via general `fibKernel` symbol; grep confirmed no nexthop-object or VPP preference claims | Unaffected | N-A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/compare/igp.md`, `website/compare/bgp/operations.md`, `website/compare/nos.md` | `igp.md` cites `reportBackupsLocked` (kernel only); check whether comparison wording needs clarification that VPP carries native backup paths while kernel does not | Phase 5 |
| Wiki (`grep -il "fib\|vpp\|blackhole" ../wiki/*.md`) | `../wiki/` (`0` tracked files linked to `fib/kernel` or `fib/vpp` per `./le doc pages list`) | Synced separately if any `docs/guide/` edits are mirrored | wiki sync |

## Design presentation

### What changes

1. **Linux nexthop objects for ECMP (`fib-kernel`):** Equal-cost multipath routes (`len(ECMPPaths) > 0`) stop installing inline `RTA_MULTIPATH` lists and instead program reusable `rtprotZE` Linux nexthop member objects and a `NEXTHOP_GRP_TYPE_MPATH` nexthop group referenced by the route via `RTA_NH_ID`.
2. **Metric preservation (`fib-kernel` & `fib-vpp`):** Verified and permanently regression-tested via `TestKernelMetric` (kernel `RTA_PRIORITY = routePriority(Distance, Metric)`) and `TestFibVPPMetricDoesNotChangePathWeight` (VPP `Weight` unaffected by `Metric`).
3. **VPP native LFA/TI-LFA backups (`fib-vpp`):** Routes with `BestChangeEntry.Backup` program both primary/ECMP paths (`FibPath.Preference = 0`) and backup paths (`FibPath.Preference = 1`, with uniform repair labels when present) in VPP so traffic stays on primary paths in steady state and switches in VPP data plane when the primary path goes down.
4. **End-to-end functional & live VPP proof:** New tests prove kernel/VPP route parity (`fib-kernel-vpp-parity.ci`), RFC 7999 BLACKHOLE drop enforcement on VPP (`vpp-blackhole-drop.ci`), VPP LFA/TI-LFA programming (`vpp-fib-lfa-backup.ci`), and real VPP v26.06 failover (`TestVPPFibBackupFailoverDeployment`).

### Before and after

1. **Linux ECMP route in `ip route show` / `ip nexthop show`:**
   - Before: `10.20.0.0/24 proto 250 metric 20 nexthop via 10.0.0.11 dev eth0 nexthop via 10.0.0.12 dev eth1` (inline `RTA_MULTIPATH` on every route, no nexthop objects).
   - After: `ip nexthop show`: member IDs `id <N> via 10.0.0.11 dev eth0 proto 250`, `id <N+1> via 10.0.0.12 dev eth1 proto 250`, group `id <G> group <N>/<N+1> proto 250`; `ip route show`: `10.20.0.0/24 nhid <G> proto 250 metric 20`.
2. **OSPF LFA/TI-LFA backup route on VPP:**
   - Before: `fib-vpp` ignores `BestChangeEntry.Backup`; `ip_route_add_del_v2` contains only primary path (`n_paths = 1`), leaving traffic dropped until OSPF SPF reconverges.
   - After: `ip_route_add_del_v2` installs `n_paths = 2`: primary path (`preference: 0`) and backup path (`preference: 1`, with TI-LFA uniform repair labels when supplied); VPP `fib_path_list_mk_lb` forwards exclusively over primary while primary is resolved and fails over automatically in dataplane when primary goes down.
3. **VPP BLACKHOLE functional proof (`vpp-blackhole-drop.ci`):**
   - Before: No end-to-end test in `test/vpp/` drives BGP `blackhole` honor through `sysrib` into `fib-vpp` and inspects `FIB_API_PATH_TYPE_DROP`.
   - After: `vpp-blackhole-drop.ci` confirms covered blackhole prefix emits `type: FIB_API_PATH_TYPE_DROP` while non-covered prefix from the same peer emits `type: FIB_API_PATH_TYPE_NORMAL`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Forking `vendor/github.com/vishvananda/netlink` to add `NexthopAdd`/`NexthopDel` | Requires third-party vendor fork maintenance (`META-DECISIONS-SITUATIONAL.md` Third-party dependencies) when raw `unix.Nhmsg` + `nl.NewNetlinkRequest` is already Ze's established pattern (`maintable_linux.go`, `kernel_integration_linux_test.go`). |
| Moving single-path kernel routes and LFA rewrites onto nexthop objects too | Explicitly forbidden by `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` Decision of 2026-12-04 (`Moving every route onto next-hop objects as part of this work`); keeping non-ECMP routes direct preserves existing behavior cleanly. |
| C-2 (b) warning-only + `doctor-fib-vpp-backup-not-programmed` on VPP | Rejected by Thomas on 2026-12-27 (`3b485fdeef`): VPP natively supports `FibPath.Preference`, so C-2 = (a) programs the backup directly instead of dropping it with a warning. |
| Encoding VPP backup paths with lower `FibPath.Weight` at the same `Preference` | Rejected: weight controls ECMP load-sharing ratio and leaks steady-state traffic onto the backup path (violating RFC 5286 and `ospf-ext-6-ti-lfa.md`). |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-2 | How should `fib-vpp` handle `BestChangeEntry.Backup` (LFA / TI-LFA)? | (a) Program backup path natively in VPP using `FibPath.Preference`; (b) Log warning and skip like kernel | Decided by Thomas on 2026-12-27 (`3b485fdeef`): **(a)** -- native VPP `FibPath.Preference` (`0` primary, `1` backup), proven on live VPP v26.06 |

## Implementation Steps

### Phase 1: Kernel Nexthop Object Manager, `RTA_NH_ID` & Metric Verification (`internal/plugins/fib/kernel`)
Landed in `0126588634` (`fib(kernel): program ECMP routes via rtprotZE nexthop objects`), `73d985c3e0`, `6222291b87`, `4d6afe06e1`, `1dff63d23f`, `81a808f2d8`, `eb3f8888d8`, `a4e445a471`, `cc0ced1147`:
- [ ] Add `nexthop_object_linux.go`: define `rtprotZE` NH member & MPATH group keys, high ID allocator (`0x40000000+`), `RTM_GETNEXTHOP` startup dump (skip foreign IDs, track stale `rtprotZE` groups/members), `RTM_NEWNEXTHOP` / `RTM_DELNEXTHOP` serialization (`unix.Nhmsg`, `NHA_ID`, `NHA_OIF`, `NHA_GATEWAY`, `NHA_ENCAP_TYPE`/`NHA_ENCAP`, `NHA_GROUP`, `NHA_GROUP_TYPE`, `RTNH_F_ONLINK`), `RouteGetWithOptions` `NHA_OIF` resolution for gateway-only members, reference-counted group/member acquire & strict ordered release (`route` -> `group` -> `members`), rollback on failure, and ordered `sweepStale` / `flushRoutes` cleanup.
- [ ] Integrate `nexthopManager` into `nexthop_linux.go` / `backend_linux.go` / `fibkernel.go` / `backend_replay_linux.go` for `len(targets) >= 2` ECMP routes (while keeping single-path, discard, and LFA backup rewrites direct), preserving `routePriority(Distance, Metric)`, foreign-protocol slot collision refusal (`EEXIST`), superseded-priority cleanup, and `listZeRoutes` ECMP hop counting via `RTA_NH_ID`.
- [ ] Add `TestKernelMetric` and `TestKernelNexhopGroup` (`internal/plugins/fib/kernel/fibkernel_test.go`) plus `TestKernelNexhopGroupIntegration` (`internal/plugins/fib/kernel/nexthop_group_integration_linux_test.go`), and run unit + Linux netns integration tests to verify FAIL -> PASS (local `./internal/plugins/fib/kernel/` PASS; `Rex Claude` `./internal/plugins/fib/kernel/` unit + netns integration PASS across `TestKernelNexhopGroup`, `TestKernelNexhopGroupIntegration`, `TestKernelReplay*`, `TestFIB*`, `TestKernelSRv6DistanceChangeRetiresOldPriority`).

### Phase 2: VPP Native LFA/TI-LFA Backup (`FibPath.Preference`) & Metric Verification (`internal/plugins/fib/vpp`)
Landed in `faf6f50c24` (`fib(vpp): encode LFA/TI-LFA backup paths with FibPath.Preference`):
- [ ] Update `tables.go` (`vppChangeOf` clones and table-maps `Backup`, strips `c.Backup = nil` on discards), `fibvpp.go` (`hasRichFields`, `changeToRichRoute`, `singlePathPush` returns `false` when `len(Backup) > 0`), and `backend.go` (`vppRichRoute.Backup`, `richRouteOp`, `fibPathPreferencePrimary = 0` on primary/ECMP paths and `fibPathPreferenceBackup = 1` on valid `Backup` paths with uniform-mode `applyPathLabels` repair stacks).
- [ ] Add `TestFibVPPMetricDoesNotChangePathWeight` and `TestFibVPPBackupHandling` (`internal/plugins/fib/vpp/fibvpp_test.go`), verified PASS (`./le test unit pkg path ./internal/plugins/fib/vpp/`).

### Phase 3: Stub Wire Logging & End-to-End `.ci` Proofs (`internal/test/cli`, `internal/test/fixture`, `test/plugin`, `test/vpp`)
Landed in `9ad843d0f6` (`test(vpp-stub): decode FibPath preference and type in route logs`), `590dd36b2e` (`test(fixture): add VPP blackhole, LFA backup, and FIB parity fixtures`), and `476b9ab5bf` (`docs(fib): promote VPP/parity .ci tests and update Phase 5 docs`):
- [ ] Update `decodeFIBPath` in `internal/test/cli/cmd_vpp_stub.go` to log `"preference"` and `"type"` alongside `"next_hop"`, `"weight"`, and `"labels"`, and add unit test in `cmd_vpp_stub_test.go` (`TestVPPStubDecodesMultipathIPRouteV2` & `TestVPPStubDecodesFIBPathPreferenceAndType` PASS on `Rex Claude`).
- [ ] Implement & register test drivers/observers and `.ci` suites for `test/plugin/fib-kernel-vpp-parity.ci` (AC-10), `test/vpp/vpp-blackhole-drop.ci` (AC-11), and `test/vpp/vpp-fib-lfa-backup.ci` (AC-12); proved all 3 on Linux (`Rex Claude`) 1x PASS (`4.2s`, `4.3s`, `5.5s`) and 80/80 `stress-repro` PASS (`not reproduced in 80 invocation(s) under load` with `burners=64`).

### Phase 4: Live VPP v26.06 Backup Failover Proof (`Rex Claude`)
Landed in `faf6f50c24` and verified at `cc0ced1147`:
- [ ] Add `TestVPPFibBackupFailoverDeployment` in `internal/plugins/fib/vpp/backup_deployment_integration_linux_test.go` against `ze-vpp-deployment:latest` (`vpp v26.06-release`), proving steady-state forwarding uses `pref=0` primary (`10.10.1.2 pg1`, resolved) only, shifts automatically to `pref=1` backup (`10.10.2.2 pg2`) when `pg1` loses `oper-flags:resolved` on admin-down, and fails back to `pg1` on admin-up without control-plane rewrite (`PASS`, `13.52s`, package `14.653s`).

### Phase 5: Feature Declarations, Docs & Spec Citation Verification
Landed in `476b9ab5bf`:
- [ ] Update `docs/research/vpp-deployment-reference.md` (`## Facts` entry from `TestVPPFibBackupFailoverDeployment`), `docs/architecture/fib/fib-vpp-route-ownership.md` + `README.md`, `docs/architecture/core-design.md`, `docs/guide/vpp.md`, `docs/guide/configuration.md`, `docs/functional-tests.md`, `features/route-installation.md` (`Scope: complete`), and `features/rfc-7999-blackhole.md` (`Scope: complete`); resealed shifted `rfc1195` (`RFC1195-4.4-1`, `RFC1195-4.5-1`) audit records.
- [ ] Run `./le doc consistency`, `./le doc check links/retired-commands/hierarchy`, `./le feature report` (`route-installation` and `rfc-7999-blackhole` both `complete`, zero warnings).

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC (`AC-4`, `AC-8`, `AC-10`, `AC-11`, `AC-12`) has implementation at `file:line` and green tests |
| Feature completeness | Every End-to-End User Story has a passing `.ci` / integration test (`fib-kernel-vpp-parity`, `vpp-blackhole-drop`, `vpp-fib-lfa-backup`, `TestKernelNexhopGroupIntegration`, `TestVPPFibBackupFailoverDeployment`) |
| Ordering & teardown safety | `fib-kernel` ALWAYS removes/replaces referencing route BEFORE deleting an unreferenced group, and deletes group BEFORE deleting unreferenced members; startup sweep and flush enforce the same order |
| VPP preference isolation | `singlePathPush` never steals labeled primary routes that carry `Backup`; `vppChangeOf` clears `Backup` on discard routes; `Weight` stays untouched by `Metric` |
| Data flow | `fib-kernel` and `fib-vpp` keep all state inside `(system-rib, best-change)` subscriber boundaries (`ze_vpp` tag intact) |
| Operator errors and doctor codes | Netlink failures surface actionable errors without silent downgrade to `RTA_MULTIPATH`; existing `reportCodeFIBSyncFailure` / `codeRouteFailed` remain accurate |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Kernel nexthop objects + ECMP groups (`AC-4`) | `grep -rn "RTM_NEWNEXTHOP\|attrNexthopID" internal/plugins/fib/kernel/` & `TestKernelNexhopGroup` / `TestKernelNexhopGroupIntegration` PASS |
| Metric & priority preservation (`AC-8`) | `TestKernelMetric` & `TestFibVPPMetricDoesNotChangePathWeight` PASS |
| Kernel/VPP parity functional proof (`AC-10`) | `./le test plugin fib-kernel-vpp-parity` PASS on Linux |
| VPP blackhole drop proof (`AC-11`) | `./le test vpp vpp-blackhole-drop` PASS |
| Native VPP LFA/TI-LFA `FibPath.Preference` backup (`AC-12`) | `TestFibVPPBackupHandling`, `./le test vpp vpp-fib-lfa-backup`, and live VPP v26.06 `TestVPPFibBackupFailoverDeployment` PASS |
| Scope gaps closed in feature declarations | `grep -rn "AC-10\|AC-11" features/` clean and `./le feature report` confirms |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Privilege | Nexthop object creation (`RTM_NEWNEXTHOP`) requires `CAP_NET_ADMIN` (already held by `fib-kernel`) |
| Input validation & bounds | Bound netlink NH weights/counts (`<= MaxECMPPaths`), validate prefix/table bounds (`maxNetlinkInt`), validate TI-LFA backup labels via `applyPathLabels` (`mplsfib.ValidateOutLabels`) and route `NPaths <= 255` |
| Cross-owner isolation | `rtprotZE` (`Nhmsg.Protocol = 250`) ensures startup sweep and flush never delete operator or kernel nexthop objects; foreign route protocol check (`EEXIST`) stays intact |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation or build-tag error (`!ze_vpp` vs `ze_vpp`) | Fix in the phase that introduced it |
| Kernel netlink `EINVAL`/`EBUSY` in integration test | Check `Nhmsg` header fields, `NHA_OIF` resolution, and route -> group -> member teardown order |
| Live VPP v26.06 fails over unexpectedly or load-shares across `Preference` 0 & 1 | Re-read VPP v26.06 `fib_path_list_mk_lb`; return to DESIGN if VPP patch or API adjustment is needed |
| Functional `.ci` test fails | Fix fixture/config/assertion without relaxing positive behavior or survivor checks |

## Design Insights
- Separating kernel NH object IDs above `0x40000000` plus dumping existing objects on startup guarantees zero collision with low user-defined `ip nexthop add id <n>` IDs.
- Because `BestChangeEntry.Backup` can accompany a single labeled primary path (TI-LFA or LFA over SR-MPLS), `singlePathPush()` must defer to `addRichRoute` when `len(Backup) > 0` so backup paths are never silently discarded.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Program ECMP routes via raw `unix.Nhmsg` + `nl.NewNetlinkRequest` inside `fib-kernel` | Forking `github.com/vishvananda/netlink` or keeping `RTA_MULTIPATH` | Matches existing Ze pattern (`maintable_linux.go`, `kernel_integration_linux_test.go`), avoids third-party vendor fork drift, and delivers real kernel nexthop group sharing |
| Keep single-path, discard, and kernel LFA backup rewrites off nexthop objects | Wrapping every kernel route in an NH object | Obeys `ospf-ext-6-ti-lfa.md` Decision of 2026-12-04 and keeps non-ECMP complexity minimal |
| Encode `Backup` on VPP via `FibPath.Preference` (`0` primary, `1` backup) — Owner ruling C-2 = (a) | Dropping backup with a doctor warning (b) or unequal `Weight` | Provides true sub-50ms VPP data-plane failover in `fib_path_list_mk_lb` with zero steady-state load sharing |

## Known Limitations
- Kernel LFA/TI-LFA backup activation stays on `fib-kernel`'s direct route rewrite path (per `ospf-ext-6-ti-lfa.md` Decision of 2026-12-04 and `plan/release/fixes/spec-fib-lfa-backup-takeover.md`); AC-12 here governs VPP only.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "Doctor check" when a runtime dependency is added

### Goal Gates (MUST pass)
- [ ] AC-4, AC-8, AC-10, AC-11, AC-12 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted unit, integration, `.ci`, and live VPP tests pass in the main checkout (or `Rex Claude` for Linux/VPP; no `./le verify`)
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] `## Review Gate` runs 1 and 2 clean via `/ze-review` and recorded via `internal/le/spec/review.go`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests (`fib-kernel-vpp-parity`, `vpp-blackhole-drop`, `vpp-fib-lfa-backup`) and live VPP proof (`TestVPPFibBackupFailoverDeployment`)

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (`internal/plugins/fib/kernel`, commits `0126588634`, `73d985c3e0`, `6222291b87`, `4d6afe06e1`, `1dff63d23f`, `81a808f2d8`, `eb3f8888d8`, `a4e445a471`, `cc0ced1147`):** Added `nexthopManager` and `rawNexthopNetlinkOps` in `internal/plugins/fib/kernel/nexthop_object_linux.go` to allocate and reference-count `rtprotZE` Linux member nexthop objects (`NHA_OIF` via `iface.ResolveLinuxIndex` or `RouteGetWithOptions`, IPv4-via-IPv6 `AF_INET6`, `RTNH_F_ONLINK`, and nested `NHA_ENCAP`) and `NEXTHOP_GRP_TYPE_MPATH` groups above `0x40000000`. Wired ECMP routes (`len(specs) >= 2`) to `RTM_NEWROUTE` carrying `RTA_NH_ID = 30` and `RTA_PRIORITY = routePriority(Distance, Metric)`, keeping single-path, discard, and kernel LFA backup rewrites direct, enforcing strict route -> group -> member teardown order on replace, withdraw, startup sweep, and flush, and resolving `RTA_NH_ID` member counts/dead status in `listZeRoutes`. Updated Linux kernel ECMP integration tests via `nexthop_helpers_linux_test.go` to verify `RTA_NH_ID` and `RTM_GETNEXTHOP` groups.
- **Phase 2 & 4 (`internal/plugins/fib/vpp`, commit `faf6f50c24`):** Extended `vppChangeOf` (`tables.go`) to clone and table-map `Backup` and clear `Backup` on discards, updated `singlePathPush`/`hasRichFields`/`changeToRichRoute` (`fibvpp.go`) so backup-bearing routes (including single labeled paths) route to `addRichRoute`, and updated `govppBackend.addRichRoute` / `buildRichFibPath` (`backend.go`) to encode primary/ECMP paths at `FibPath.Preference = 0` and valid `Backup` paths at `FibPath.Preference = 1` with uniform repair labels while keeping `Weight` independent of `Metric`. Added unit tests (`TestFibVPPMetricDoesNotChangePathWeight`, `TestFibVPPBackupHandling`) and live VPP v26.06 failover integration proof (`TestVPPFibBackupFailoverDeployment`).
- **Phase 3 & 5 (`internal/test/cli`, `internal/test/fixture`, `test/`, docs, commits `9ad843d0f6`, `590dd36b2e`, `476b9ab5bf`, plus closure commit):** Extended `decodeFIBPath`/`decodeIPRoute` (`cmd_vpp_stub.go`) to log `"preference"` and `"type"`, added unit tests (`TestVPPStubDecodesFIBPathPreferenceAndType`), implemented and registered fixtures and promoted `.ci` functional tests (`test/plugin/fib-kernel-vpp-parity.ci`, `test/vpp/vpp-blackhole-drop.ci`, `test/vpp/vpp-fib-lfa-backup.ci`), cleared `AC-10` and `AC-11` scope gaps in `features/route-installation.md` and `features/rfc-7999-blackhole.md`, and updated architecture, user guides, comparison, and RFC summary docs.

### Bugs Found/Fixed
- `rawNexthopNetlinkOps` originally emitted `unix.Nhmsg` via `AddRawData` and assumed Linux omitted compat `RTA_MULTIPATH` on `RTA_NH_ID` dumps; fixed `nhMsgData` serialization ordering and `nexthop_compat_mode=1` test assertions in `4d6afe06e1` (`TestKernelNexhopGroupIntegration`, `TestKernelNexhopGroup`).
- `rawNexthopNetlinkOps` opened default process-namespace sockets instead of the backend's active netns socket; fixed via `nl.GetNetlinkSocketAt(netns.None(), netns.None(), unix.NETLINK_ROUTE)` and `close()` in `1dff63d23f` (`TestKernelNexhopGroupIntegration`).
- `NHA_ENCAP` omitted `unix.NLA_F_NESTED` for MPLS/SEG6 nexthop members and `reassertRichRoute` needed ECMP fallback test coverage; fixed in `eb3f8888d8` (`TestFIBLabeledReplaceEnablesTheLabelSpace`, `TestKernelReplayUnchangedRoute`).
- Superseded ECMP priority deletion passed `RouteListFiltered` entries carrying compat `MultiPath`/`Gw`; fixed to build a clean `{Dst, Table, Priority, Protocol, Tos}` delete request in `a4e445a471` (`TestKernelNexhopGroup`, `TestKernelSRv6DistanceChangeRetiresOldPriority`).
- Closure documentation audit fixed stale LFA-backup gap descriptions in `standards/rfc/short/rfc5286.md` (`RFC5286-x-6`), `standards/rfc/short/rfc7999.md`, `docs/guide/ospf.md`, `docs/guide/vpp.md`, `docs/comparison.md`, `website/compare/igp.md`, and `docs/functional-tests.md` (`vpp-fib-lfa-backup` description).

### Documentation Updates
- Architecture docs updated with anchors: `docs/architecture/core-design.md` (`internal/plugins/fib/kernel/nexthop_object_linux.go`, `addECMPNexthopRoute`), `docs/architecture/fib/README.md` (`nexthopManager`, `buildMultiPathTargets`, `reassertRichRoute`, `TestKernelNexhopGroupIntegration`), `docs/architecture/fib/fib-depth-4-srv6.md` (`nexthop_object_linux.go`), `docs/architecture/fib/fib-vpp-route-ownership.md` (`addRichRoute`, `singlePathPush`, `TestFibVPPMetricDoesNotChangePathWeight`, `TestFibVPPBackupHandling`), `docs/research/vpp-deployment-reference.md` (`## Facts` live VPP v26.06 `TestVPPFibBackupFailoverDeployment`), `docs/functional-tests.md` (`vppBlackholeDropDriver`, `vppFIBLFABackupDriver`, `runKernelParityRun`).
- RFC summaries updated: `standards/rfc/short/rfc5286.md` (`RFC5286-x-6`, `Scope for Ze`, `Enrolment reason` updated for `fib-vpp` native backup failover while `fib-kernel` stays primary-only and neither has a §4.1 timer) and `standards/rfc/short/rfc7999.md` (`Implementation reason` notes VPP `FIB_API_PATH_TYPE_DROP`).
- Public pages (`### Public Pages` + news fragment):
  - Feature declarations: `features/route-installation.md` (`Scope: complete`, `476b9ab5bf`), `features/rfc-7999-blackhole.md` (`Scope: complete`, `476b9ab5bf`).
  - User docs: `docs/guide/configuration.md` (`faf6f50c24`), `docs/guide/vpp.md` (`faf6f50c24` + closure commit), `docs/guide/ospf.md` (closure commit), `docs/research/vpp-deployment-reference.md` (`476b9ab5bf`).
  - Comparison: `website/compare/igp.md` and `docs/comparison.md` (closure commit).
  - Checked (read against code and accurate): `website/faq/faq.md`, `website/labs/vpp-dataplane/index.html`, `website/compare/bgp/operations.md`, `website/compare/nos.md`.
  - Wiki: `../wiki/` holds 0 tracked files tied to `fib/kernel` or `fib/vpp` (`./le doc pages list` blocked by sandbox on `../wiki/.git`; wiki sync follows `docs/` on next update report).
- `./le doc check all`: listed in Owed commands for main thread verification (`./le repo check` exited with 0 findings on all spec-touched files).

### Deviations from Plan
- Raw `nl.NetlinkRequest` calls in `nexthop_object_linux.go` were bound to a namespace-scoped netlink socket on `rawNexthopNetlinkOps` (`1dff63d23f`) instead of the package-global socket so `userns.Enter` tests and monitor workers in non-default network namespaces operate in the backend's namespace.
- Seven Linux integration tests (`ownership_integration_linux_test.go`, `route_recovery_integration_linux_test.go`, `labelspace_install_integration_linux_test.go`, `rfc1195_onlink_integration_linux_test.go`, `crossfamily_integration_linux_test.go`, `srv6_pertable_integration_linux_test.go`, `backend_replay_integration_linux_test.go`) required `ze-test-judge` approvals (`RFC-approved:` / `Weakening-approved:`) to decode `RTA_NH_ID` + `RTM_GETNEXTHOP` and allow Linux `nexthop_compat_mode=1` synthesized `MultiPath` readback alongside `RTA_NH_ID`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | `nexthop_object_linux.go` initially added `Nhmsg` with `AddRawData` and integration tests asserted empty `RTA_MULTIPATH` on `RTA_NH_ID` route dumps | `nl.NetlinkRequest` serializes `AddData` structs before `AddRawData`, and Linux `nexthop_compat_mode=1` synthesizes compat `MultiPath` on `RTM_GETROUTE` dumps | Linux netns run (`4d6afe06e1`) | Switched to `nhMsgData` (`AddData`) and updated tests under `ze-test-judge` approval |
| approach | `rawNexthopNetlinkOps` initially called `nl.NewNetlinkRequest` (process namespace) and omitted `unix.NLA_F_NESTED` on `NHA_ENCAP` | `userns.Enter` tests run inside a namespace handle, and Linux requires `NLA_F_NESTED` on `NHA_ENCAP` | Linux integration runs (`1dff63d23f`, `eb3f8888d8`) | Bound persistent socket in `newRawNexthopNetlinkOps` and set `unix.NHA_ENCAP\|unix.NLA_F_NESTED` |
| approach | Closure review found stale Linux-only backup/drop claims in `rfc5286.md`, `rfc7999.md`, `ospf.md`, `igp.md`, and inaccurate `vpp-fib-lfa-backup` withdrawal wording in `functional-tests.md` | `fib-vpp` now programs backups via `FibPath.Preference` and drops via `FIB_API_PATH_TYPE_DROP`, and `vpp-fib-lfa-backup.ci` checks atomic 2-path -> 1-path update | `/ze-close` Step 4 documentation audit | Repaired all six doc files in Commit A2 |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Linux nexthop objects (`AC-4`) | Done | `internal/plugins/fib/kernel/nexthop_object_linux.go` (`nexthopManager`, `addECMPNexthopRoute`, `replaceECMPNexthopRoute`, `rawNexthopNetlinkOps`), `nexthop_linux.go` (`addRichRoute`, `delRichRoute`, `replaceRichRoute`), `backend_linux.go` (`listZeRoutes`), `backend_replay_linux.go` (`reassertRichRoute`), `fibkernel.go` (`flushRoutes`, `startupSweep`, `sweepStale`) | `rtprotZE` NH members + MPATH groups (`RTA_NH_ID = 30`), strict teardown order, sweep, flush |
| Route metric preservation (`AC-8`) | Done | `internal/plugins/fib/kernel/richroute.go` (`routePriority`), `internal/plugins/fib/vpp/backend.go` (`govppBackend.addRichRoute`, `buildRichFibPath`) | `RTA_PRIORITY = routePriority(Distance, Metric)` on kernel; `FibPath.Weight` untouched by `Metric` on VPP |
| Kernel/VPP parity (`AC-10`) | Done | `internal/test/fixture/fib_kernel_vpp_parity_fixture.go` (`fibKernelVPPParityDriver`, `assertParityTablesEqual`), `fib_kernel_vpp_parity_linux.go` (`runKernelParityRun`), `test/plugin/fib-kernel-vpp-parity.ci` | Proves matching effective forwarding across unicast, weighted ECMP, blackhole, withdrawal, and flush |
| VPP blackhole drop (`AC-11`) | Done | `internal/plugins/fib/vpp/backend.go` (`govppBackend.addRichRoute`), `tables.go` (`vppChangeOf`), `internal/test/cli/cmd_vpp_stub.go` (`decodeFIBPath`), `test/vpp/vpp-blackhole-drop.ci` | Covered prefix emits `FIB_API_PATH_TYPE_DROP`, uncovered stays `FIB_API_PATH_TYPE_NORMAL` |
| Native VPP LFA/TI-LFA backup (`AC-12`, C-2a) | Done | `internal/plugins/fib/vpp/tables.go` (`vppChangeOf`, `mapPathTables`), `fibvpp.go` (`singlePathPush`, `hasRichFields`, `changeToRichRoute`), `backend.go` (`addRichRoute`, `buildRichFibPath`), `test/vpp/vpp-fib-lfa-backup.ci` | `Preference = 0` primary, `Preference = 1` backup + uniform repair labels, live VPP v26.06 failover |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-4 | Done | `TestKernelNexhopGroup` (`nexthop_object_linux_test.go`), `TestKernelNexhopGroupIntegration` (`nexthop_group_integration_linux_test.go`), plus updated `TestFIB*` / `TestKernel*` Linux integration suite | PASS on local Mac (unit) and `Rex Claude` (Linux unit + integration) |
| AC-8 | Done | `TestKernelMetric` (`fibkernel_test.go`), `TestKernelMetricNexthopPriority` (`nexthop_object_linux_test.go`), `TestFibVPPMetricDoesNotChangePathWeight` (`fibvpp_test.go`) | PASS on local Mac and `Rex Claude` |
| AC-10 | Done | `test/plugin/fib-kernel-vpp-parity.ci` (`internal/test/fixture/fib_kernel_vpp_parity_fixture.go`) | 1x PASS (`5.5s`) and 80/80 `stress-repro` PASS on `Rex Claude` |
| AC-11 | Done | `TestVPPStubDecodesFIBPathPreferenceAndType` (`cmd_vpp_stub_test.go`), `test/vpp/vpp-blackhole-drop.ci` (`vpp_blackhole_drop_fixture.go`) | 1x PASS (`4.2s`) and 80/80 `stress-repro` (`burners=64, parallel=16`) PASS on `Rex Claude` |
| AC-12 | Done | `TestFibVPPBackupHandling` (`fibvpp_test.go`), `test/vpp/vpp-fib-lfa-backup.ci` (`vpp_fib_lfa_backup_fixture.go`), `TestVPPFibBackupFailoverDeployment` (`backup_deployment_integration_linux_test.go`) | Stub 1x PASS (`4.3s`) + 80/80 `stress-repro` PASS; live VPP v26.06 failover PASS (`13.52s`) on `Rex Claude` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestKernelNexhopGroup` | Done | `internal/plugins/fib/kernel/nexthop_object_linux_test.go` (`TestKernelNexhopGroup`) | PASS (`1.151s` on `Rex Claude` at `cc0ced1147`) |
| `TestKernelNexhopGroupIntegration` | Done | `internal/plugins/fib/kernel/nexthop_group_integration_linux_test.go` (`TestKernelNexhopGroupIntegration`) | PASS (`eb3f8888d8` on `Rex Claude`) |
| `TestKernelMetric` / `TestKernelMetricNexthopPriority` | Done | `internal/plugins/fib/kernel/fibkernel_test.go` (`TestKernelMetric`), `nexthop_object_linux_test.go` (`TestKernelMetricNexthopPriority`) | PASS (`2.074s` Mac, `58.977s` Linux full pkg) |
| `TestFibVPPMetricDoesNotChangePathWeight` | Done | `internal/plugins/fib/vpp/fibvpp_test.go` (`TestFibVPPMetricDoesNotChangePathWeight`) | PASS (`16.2s` Mac full pkg) |
| `TestFibVPPBackupHandling` | Done | `internal/plugins/fib/vpp/fibvpp_test.go` (`TestFibVPPBackupHandling`) | PASS (`16.2s` Mac full pkg) |
| `TestVPPFibBackupFailoverDeployment` | Done | `internal/plugins/fib/vpp/backup_deployment_integration_linux_test.go` (`TestVPPFibBackupFailoverDeployment`) | PASS (`13.52s` live VPP v26.06 on `Rex Claude`) |
| `TestVPPStubDecodesFIBPathPreferenceAndType` | Done | `internal/test/cli/cmd_vpp_stub_test.go` (`TestVPPStubDecodesFIBPathPreferenceAndType`) | PASS (`1.688s` on `Rex Claude`) |
| `fib-kernel-vpp-parity` | Done | `test/plugin/fib-kernel-vpp-parity.ci` | 1x PASS (`5.5s`) + 80/80 `stress-repro` PASS on `Rex Claude` |
| `vpp-blackhole-drop` | Done | `test/vpp/vpp-blackhole-drop.ci` | 1x PASS (`4.2s`) + 80/80 `stress-repro` PASS on `Rex Claude` |
| `vpp-fib-lfa-backup` | Done | `test/vpp/vpp-fib-lfa-backup.ci` | 1x PASS (`4.3s`) + 80/80 `stress-repro` PASS on `Rex Claude` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/fib/kernel/*` (`nexthop_object_linux.go`, `nexthop_linux.go`, `backend*.go`, `fibkernel*.go`, `*_linux_test.go`) | Done | Landed in `0126588634`..`cc0ced1147` |
| `internal/plugins/fib/vpp/*` (`tables.go`, `fibvpp.go`, `backend.go`, `fibvpp_test.go`, `backup_deployment_integration_linux_test.go`) | Done | Landed in `faf6f50c24` |
| `internal/test/cli/cmd_vpp_stub.go` & `cmd_vpp_stub_test.go` | Done | Landed in `9ad843d0f6` |
| `internal/test/fixture/*` & `test/{plugin,vpp}/*.ci` | Done | Landed in `590dd36b2e`, `4d6afe06e1`, `476b9ab5bf` |
| `features/*.md`, `docs/**`, `standards/rfc/**`, `website/**` | Done | Landed in `faf6f50c24`, `0126588634`, `476b9ab5bf`, and Commit A2 |

### Audit Summary
- **Total items:** 25 (5 requirements, 5 ACs, 10 TDD tests, 5 file groups)
- **Done:** 25
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (documented in Deviations from Plan)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| 1. Linux nexthop objects (`AC-4`) | Unit + Linux netns integration | `TestKernelNexhopGroup` (`1.151s` PASS) & `TestKernelNexhopGroupIntegration` (`12.602s` suite PASS on `Rex Claude`) prove `rtprotZE` NH members + `NEXTHOP_GRP_TYPE_MPATH` group creation, `RTA_NH_ID` route programming, strict teardown ordering, IPv4-via-IPv6 & MPLS `NHA_ENCAP`, and zero leaked NHs on withdraw/flush |
| 2. Route metric preservation (`AC-8`) | Unit tests | `TestKernelMetric`, `TestKernelMetricNexthopPriority` (`internal/plugins/fib/kernel/` PASS `2.074s` Mac / `58.977s` Linux) and `TestFibVPPMetricDoesNotChangePathWeight` (`internal/plugins/fib/vpp/` PASS `16.2s`) prove kernel `RTA_PRIORITY = routePriority(Distance, Metric)` and VPP `Weight` independence |
| 3. Kernel/VPP parity (`AC-10`) & VPP blackhole drop (`AC-11`) | End-to-end `.ci` functional + stress tests | `test/plugin/fib-kernel-vpp-parity.ci` (`unshare -Urn`: 1x PASS `5.5s`, 80/80 `stress-repro` PASS) proves identical effective forwarding across `kernel` & `vpp`; `test/vpp/vpp-blackhole-drop.ci` (1x PASS `4.2s`, 80/80 `stress-repro` PASS) proves `FIB_API_PATH_TYPE_DROP` vs `FIB_API_PATH_TYPE_NORMAL`; `features/route-installation.md` & `features/rfc-7999-blackhole.md` `Scope: complete` |
| 4. Native VPP LFA/TI-LFA backup (`AC-12`) | Unit + `.ci` functional + live VPP v26.06 integration | `TestFibVPPBackupHandling` (PASS), `test/vpp/vpp-fib-lfa-backup.ci` (1x PASS `4.3s`, 80/80 `stress-repro` PASS), and `TestVPPFibBackupFailoverDeployment` (PASS `13.52s` against `ze-vpp-deployment:latest` `vpp v26.06-release`: `pref=0` `pg1` steady-state, auto-failover to `pref=1` `pg2` on `pg1` down, failback on `pg1` up with zero route rewrite) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — all VRF-independent items (`AC-4`, `AC-8`, `AC-10`, `AC-11`, `AC-12`) landed; table-addressed FIB items (`AC-9`, `AC-13`) and Linux kernel LFA takeover / RFC 5286 §4.1 hold-down stay in their separate pre-existing specs | Split before implementation (`spec-vrf-2-route-tables` closed; `spec-fib-lfa-backup-takeover` owns Linux LFA takeover and RFC 5286 §4.1) | `plan/release/fixes/spec-fib-lfa-backup-takeover.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/fib-nexthop-objects-vpp-metric-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` (recorded via `./le spec review record`) |
| `./le spec review check` | clean (`36 code files`, 48 total files pinned) |
| Rounds | 1 (inline `/ze-close` Review Gate: `/ze-review` + `/ze-review-spec` + Design documents lens + 7-question Go style pass) |
| Reviewer lenses used | wiring+lifecycle, security+bounds, logic+protocol, design-documents, ze-go-style, spec-completeness, documentation |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | `standards/rfc/short/rfc5286.md` (`RFC5286-x-6`, `Scope for Ze`, `Enrolment reason`), `standards/rfc/short/rfc7999.md`, `docs/guide/ospf.md`, `docs/guide/vpp.md`, `docs/comparison.md`, and `website/compare/igp.md` still described LFA backup / drop handling as kernel-only without `fib-vpp`'s native `FibPath.Preference` / `FIB_API_PATH_TYPE_DROP` behavior; `docs/functional-tests.md` stated `vpp-fib-lfa-backup.ci` withdrew paths together instead of atomic 2-path -> 1-path replacement | Listed doc files | Commit A2 documentation updates (`standards/rfc/short/rfc5286.md`, `rfc7999.md`, `docs/guide/{ospf,vpp}.md`, `docs/functional-tests.md`, `docs/comparison.md`, `website/compare/igp.md`) |
| cite-1 | ISSUE | `spec-sdwan-0-umbrella.md`, `spec-sdwan-3-policy-and-paths.md`, and `spec-fib-lfa-backup-takeover.md` cited `plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md`, which Commit B removes | `plan/post-release/features/spec-sdwan-{0-umbrella,3-policy-and-paths}.md`, `plan/release/fixes/spec-fib-lfa-backup-takeover.md` | Repointed to `docs/architecture/fib/{README,fib-vpp-route-ownership}.md` and bare stem `spec-fib-nexthop-objects-vpp-metric` |

**NOTEs (no fix required):**
- `nexthop_object_linux.go` (`resolveGatewayIfindex`): passes `options.VrfName` only on `RouteGetWithOptions` error when `iprule.VRFTables.Contains(lookupTable)`, which is harmless on VRF-independent routes and when `sysrib` populates `Interface`.
- `./le repo check` and `./le test weakened check base faf6f50c24~1` reported only unrelated sibling uncommitted changes in the shared checkout (`0` findings in `spec-fib-nexthop-objects-vpp-metric` files).

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/fib/kernel/nexthop_object_linux.go` + `nexthop_object_linux_test.go` + `nexthop_group_integration_linux_test.go` + `nexthop_helpers_linux_test.go` | Yes | `ls -la`: `44380B`, `25489B`, `9168B`, `8821B` |
| `internal/plugins/fib/vpp/backup_deployment_integration_linux_test.go` | Yes | `ls -la`: `15114B` |
| `internal/test/fixture/{register_vpp_blackhole_drop,vpp_blackhole_drop_fixture,register_vpp_fib_lfa_backup,vpp_fib_lfa_backup_fixture,register_fib_kernel_vpp_parity,fib_kernel_vpp_parity_fixture,fib_kernel_vpp_parity_linux,fib_kernel_vpp_parity_other}.go` | Yes | `ls -la`: all 8 files present (`381B`..`13418B`) |
| `test/plugin/fib-kernel-vpp-parity.ci`, `test/vpp/vpp-blackhole-drop.ci`, `test/vpp/vpp-fib-lfa-backup.ci` | Yes | `ls -la`: `1925B`, `2496B`, `1853B` |
| `website/changes/fragments/fib-nexthop-objects-vpp-metric.md` | Yes | Created in Commit A2 (`spec: fib-nexthop-objects-vpp-metric`, `topic: Kernel`, `feature: route-installation`) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-4 | `fib-kernel` creates `rtprotZE` NH members + `MPATH` group (`RTA_NH_ID = 30`) & ordered teardown | `rg`: `addECMPNexthopRoute` (`nexthop_object_linux.go`), `replaceECMPNexthopRoute` (`nexthop_object_linux.go`), `TestKernelNexhopGroup` (PASS `1.151s`), `TestKernelNexhopGroupIntegration` (PASS) |
| AC-8 | Kernel `RTA_PRIORITY = routePriority(Distance, Metric)`; VPP `Weight` independent of `Metric` | `rg`: `routePriority` (`richroute.go`), `TestKernelMetric` (`fibkernel_test.go` PASS), `TestFibVPPMetricDoesNotChangePathWeight` (`fibvpp_test.go` PASS) |
| AC-10 | Kernel & VPP install identical effective route sets | `test/plugin/fib-kernel-vpp-parity.ci` + `fib_kernel_vpp_parity_linux.go` (`1x PASS 5.5s`, `80/80 stress-repro PASS` on `Rex Claude`) |
| AC-11 | VPP programs honored BLACKHOLE as `FIB_API_PATH_TYPE_DROP`, survivor as `NORMAL` | `backend.go` (`addRichRoute`), `cmd_vpp_stub.go` (`decodeFIBPath`), `TestVPPStubDecodesFIBPathPreferenceAndType` (`1.688s` PASS), `test/vpp/vpp-blackhole-drop.ci` (`1x PASS 4.2s`, `80/80 stress-repro PASS`) |
| AC-12 | VPP programs primary `Preference=0` + backup `Preference=1` (+ labels) and fails over live | `tables.go` (`vppChangeOf`), `fibvpp.go` (`singlePathPush`), `backend.go` (`addRichRoute`), `TestFibVPPBackupHandling` (PASS), `test/vpp/vpp-fib-lfa-backup.ci` (`1x PASS 4.3s`, `80/80` PASS), `TestVPPFibBackupFailoverDeployment` (`13.52s` PASS live VPP v26.06) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `bgp-rib` / `static` -> `sysrib` -> `fib-kernel` & `fib-vpp` | `test/plugin/fib-kernel-vpp-parity.ci` | Yes (inspected `fib_kernel_vpp_parity_fixture.go` & `fib_kernel_vpp_parity_linux.go`; 1x & 80/80 PASS on `Rex Claude`) |
| `bgp` `blackhole` honor -> `sysrib` -> `fib-vpp` -> `vpp_stub` | `test/vpp/vpp-blackhole-drop.ci` | Yes (inspected `vpp_blackhole_drop_fixture.go`; 1x & 80/80 PASS on `Rex Claude`) |
| `sysrib` (`Backup`) -> `fib-vpp` -> `vpp_stub` | `test/vpp/vpp-fib-lfa-backup.ci` | Yes (inspected `vpp_fib_lfa_backup_fixture.go`; 1x & 80/80 PASS on `Rex Claude`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestKernelNexhopGroupIntegration` (`nexthop_group_integration_linux_test.go`) passed against Linux netns on `Rex Claude` |
| A-2 | confirmed | `TestKernelNexhopGroupIntegration` (`10.200.0.0/24` gateway-only + IPv4-via-IPv6 + MPLS `NHA_ENCAP`) passed on `Rex Claude` |
| A-3 | confirmed | `TestVPPFibBackupFailoverDeployment` (`backup_deployment_integration_linux_test.go`) passed `13.52s` live on `ze-vpp-deployment:latest` (`vpp v26.06-release`) |
| A-4 | confirmed | `TestKernelNexhopGroup` (`nexthop_object_linux_test.go`) unit-proved `RouteGetWithOptions` miss + pending retry convergence |
| A-5 | confirmed | `test/vpp/vpp-blackhole-drop.ci` proved `FIB_API_PATH_TYPE_DROP` / `FIB_API_PATH_TYPE_NORMAL` via `decodeFIBPath` (`1x` & `80/80` PASS) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature declarations (`features/route-installation.md`, `features/rfc-7999-blackhole.md`) | `Scope: complete`, anchors `nexthop_object_linux.go`, `backend.go`, `vpp-blackhole-drop.ci`, `fib-kernel-vpp-parity.ci`, `vpp-fib-lfa-backup.ci` verified against code | Yes |
| Architecture (`docs/architecture/core-design.md`, `docs/architecture/fib/{README,fib-depth-4-srv6,fib-vpp-route-ownership}.md`, `docs/research/vpp-deployment-reference.md`) | Source anchors verified against `nexthop_object_linux.go`, `backend_replay_linux.go`, `backend.go`, `fibvpp.go`, `tables.go`, `backup_deployment_integration_linux_test.go` | Yes |
| User guides (`docs/guide/{configuration,vpp,ospf}.md`, `docs/functional-tests.md`) | Verified `fast-reroute` & `vpp-3` & `vpp-fib-lfa-backup` claims match `backend.go`, `fibvpp.go`, `vpp_fib_lfa_backup_fixture.go` | Yes |
| RFC summaries (`standards/rfc/short/{rfc5286,rfc7999}.md`) & Comparisons (`docs/comparison.md`, `website/compare/{igp,bgp/operations,nos}.md`) | Verified `RFC5286-x-6` distinguishes `fib-kernel` vs `fib-vpp`, `rfc7999.md` notes VPP `DROP`, and `website/compare/igp.md` + `docs/comparison.md` match | Yes |
| Public website pages checked (`website/faq/faq.md`, `website/labs/vpp-dataplane/index.html`) | Read source & anchors (`fibkernel.go`, `backend.go`); both remain accurate | Yes |
