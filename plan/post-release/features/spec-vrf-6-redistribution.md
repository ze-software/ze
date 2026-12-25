# Spec: vrf-6-redistribution -- Cross-instance route leaking and static next-table

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 6 adds cross-instance leaking and static `next-table` routing after Phase 4 protocols run per instance. |
| RFC gaps | - |
| Depends | spec-vrf-4-protocols-and-services.md |
| Phase | 6 |
| Handoff | - |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 6 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Lifts Phase 1's verify refusal on nested `import` blocks inside `network { instance }`:

- **Cross-instance EventBus leaking:** per-family (IPv4/IPv6) import policy carrying explicit wire `TableID` and `NextHopTableID` (`254` = `default`, `0` = inherit owning `TableID`; `fib-vpp` maps `254` to the VPP table that `fib vpp table-id` names, 0 by default). Explicit table-tagged EventBus messages (never topic-prefix matching).
- **In-process BGP-to-BGP VRF leaking (Option B2):** under the 2026-12-25 single-process ruling (`plan/records/ruling-vrf-single-process-protocols.md`), BGP-to-BGP VRF leaking runs directly in-process inside the single VRF-aware `bgp-rib`, sharing `attrpool.Handle`s across VRF tables so leaked routes keep full BGP path attributes with zero attribute-byte copying.
- **Kernel routes of other tables (AC-5):** a route that another program puts in the kernel table of an instance is imported as a route of that instance. Until this phase Ze imports the main table's routes only, because nothing can use the others before redistribution runs per instance. Thomas agreed to this on 2026-12-22: choice C-4 of `spec-vrf-2-route-tables`.
- **Static `next-table <instance>`:** native VPP table-lookup `FibPath` (`SwIfIndex = ~0`, zero next-hop, `FibPath.TableID = targetTable`) and Ze kernel `lwtunnel` patch (`deploy/kernel/runtime/patches/`, refused on stock distro kernels). Direct self-loops (`X -> X`) and exact-same-prefix cycles are refused at verify. **Overlapping two-way `next-table` routes** (e.g., `red` `0.0.0.0/0 -> default` and `default` `10.1.0.0/24 -> red`) are allowed, protected by the runtime recursion depth cap and mandatory non-deferrable bounce-drop tests.
- **LNS Surfprotect return-path routing half:** installs `next-table default` for subscriber pool prefixes inside `surfprotect` (`table 1001`). Full end-to-end stateful/NAT LNS return completes in Phase 7 (`spec-vrf-7-firewall-and-conntrack.md`) once the full VyOS conntrack-zone fix lands.

- **`policy route ... then { network-instance <name>; }`:** a packet that a policy matches is routed by the table of the instance it names. It moved here from Phase 4: option (a) of choice C-5 in `spec-vrf-4-protocols-and-services.md`, taken at the recommended option while Thomas is away. It is not his ruling, and he can reverse it. The design of this spec writes its criteria.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - leaking, `next-table`, and LNS return-path constraint
- [ ] `plan/records/ruling-vrf-single-process-protocols.md` - Option B2 single VRF-aware `bgp-rib` ruling
- [ ] `spec-vrf-2-route-tables` - wire `TableID`/`NextHopTableID` contract

### RFC Summaries
- [ ] N/A - local cross-table route leaking.

## Current Behavior

**Source files read:**
- [x] `internal/component/sysrib/route_view_output.go` - `routeViewValidateOutputEntry` accepts the main table and the tables of network instances, and refuses an entry that names no table
- [x] `internal/plugins/fib/vpp/backend.go` - `addRichRoute` refuses a forwarding route whose paths name no next hop and no device
- [x] `internal/plugins/kernel/kernel.go` - `handleRouteEvent` ignores a kernel route of every table but main, because an announcement of the importer names no table

Phase 2 (`spec-vrf-2-route-tables`) gives each route its own table, and the table its next hop is resolved in. It does not deliver static `next-table`, a route that names a table and no next hop: its Task leaves that path to this spec. So Phase 6 adds the import policy and the `next-table` path, from the configuration to the FIB writers. For the Linux kernel patch, see "Existing Mechanisms".

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Wire `NextHopTableID` | Phase 2 (`spec-vrf-2-route-tables`) | `254` = `default`, `0` = inherit | Reused by cross-instance import leaking |
| Static `next-table` in the FIB writers | `fib-vpp`, `fib-kernel` | Nothing: neither writer has such a route today, and Phase 2 adds none | Adds it, with the static configuration and the cycle validation |
| Kernel patch for `next-table` | `deploy/kernel/runtime/patches/` | Absent | Needs it on Linux, and adds it. Thomas moved the patch here from Phase 3 on 2026-12-22 (choice C-1 of `spec-vrf-3-linux-instances.md`), because this is the first phase with a user for it |
| Kernel route importer | `internal/plugins/kernel/kernel.go` (`handleRouteEvent`) | Announces a foreign kernel route by its prefix alone; from Phase 2, main-table routes only | Extends: it also announces the routes of each instance's table, and the announcement names the table |
| Single VRF-aware `bgp-rib` and `attrpool.Handle` | `internal/component/bgp/plugins/rib/`, `internal/component/bgp/attrpool/handle.go` (Option B2, `plan/records/ruling-vrf-single-process-protocols.md`) | Phase 4 runs one VRF-aware `bgp-rib` process holding per-VRF tables backed by shared `attrpool` handles | Extends: BGP-to-BGP VRF leaking runs directly in-process inside `bgp-rib`, sharing `attrpool.Handle`s with full BGP path attributes across VRF tables |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Route leaked from `default` into `red` | Carries `NextHopTableID = 254` (`fib-vpp` maps it to the main table's VPP table), resolves next hop in `default`, and respects per-family import policy |
| AC-2 | Direct self-loop (`X -> X`) or exact-same-prefix `next-table` cycle | Refused at config verify |
| AC-3 | Overlapping two-way `next-table` (`red` `0.0.0.0/0 -> default`, `default` `10.1.0.0/24 -> red`) | Accepted at verify; unmatched bouncing packet drops cleanly at runtime depth cap on both Ze's patched kernel and VPP |
| AC-4 | `surfprotect` static `next-table default` for subscriber pool | Installs in table `1001` (stateful end-to-end return test completes in Phase 7) |
| AC-5 | `red` has table `1001`, and redistributes kernel routes. Another program adds `10.7.0.0/16` to kernel table `1001` and to table `main`, each with its own next hop, then removes the one in `1001`. It also adds `10.8.0.0/16` to a table that no instance has | The redistribution of `red` gets the table `1001` route and its removal, and that of `default` keeps the `main` route throughout. Neither sees the other's next hop. `10.8.0.0/16` is not imported |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestNextTableCycleValidation` | `internal/plugins/static/validate_test.go` | AC-2, AC-3 | |
| `TestKernelImporterNamesInstanceTable` | `internal/plugins/kernel/kernel_test.go` | AC-5 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-leak-isolation` | `test/plugin/ni-leak-isolation.ci` | AC-1 (`option=needs-linux`) | |
| `ni-kernel-import` | `test/plugin/ni-kernel-import.ci` | AC-5 (`option=needs-linux`) | |
| `vpp-ni-leak-next-table` | `test/vpp/vpp-ni-leak-next-table.ci` | AC-1, AC-3 on VPP | |
| `ni-next-table-bounce-drop` | `test/plugin/ni-next-table-bounce-drop.ci` | AC-3 mandatory non-deferrable (`option=needs-linux`) | |
| `vpp-next-table-bounce-drop` | `test/vpp/vpp-next-table-bounce-drop.ci` | AC-3 mandatory non-deferrable on VPP | |

## Files to Modify
- Cross-instance import policy wiring and `internal/plugins/static/` `next-table` validation/lowering

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] Unit and functional tests pass, including both mandatory bounce-drop tests
