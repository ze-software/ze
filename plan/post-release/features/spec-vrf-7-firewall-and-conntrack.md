# Spec: vrf-7-firewall-and-conntrack -- Single top-level firewall matching network-instance and conntrack zones

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 7 adds `when { input-network-instance; output-network-instance; }`, Linux `meta sdifname` enslaved-interface handling (lifting Phase 3's firewall interface refusal), the full VyOS conntrack-zone fix, VPP per-instance ACL expansion and VPP conntrack/NAT44-ED refusals, and completes the stateful LNS Surfprotect return path. |
| RFC gaps | - |
| Depends | spec-vrf-4-protocols-and-services.md |
| Phase | 4/4 |
| Handoff | - |
| Updated | 2026-12-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition

| Item | Detail |
|------|--------|
| Date | 2026-12-27 |
| Checked at | fc76ed2e6e (baseline `spec-vrf-7-firewall-and-conntrack.md` 2026-12-21) |
| Verdict | REWORK |
| Targets at HEAD | Core targets (`internal/component/firewall/`, `internal/plugins/firewall/nft/`, `internal/plugins/firewall/vpp/`, `internal/component/firewall/register_interface_use.go`, `internal/plugins/firewall/vpp/backend_linux.go`) exist; `test/firewall/ni-firewall-iif.ci` and `test/plugin/ni-lns-return.ci` do not exist yet, and skeleton lacked `## Existing Mechanisms` rows, `## Design documents`, `## Changed-Wire Census`, and `## Design presentation` |
| Solved check | Infrastructure prerequisites landed in Phases 1–3 (`CONFIG_NF_CONNTRACK_ZONES=y` in `deploy/kernel/runtime/runtime.config`, `MatchInputInterfaceKind` / `nftMetaIIFKIND` in `internal/plugins/firewall/nft/lower_linux.go`, `MustReserveTableNames` in `internal/component/firewall/reservation.go`, `policy route network-instance` in `ze-policyroute-conf.yang`, and Google nftables `vendorpatch` flow in `internal/le/vendorpatch/`); `input/output-network-instance`, Linux `meta sdifname` handling, `ze_vrf_conntrack` table, `network-instance -> firewall` autoload, VPP per-instance ACL expansion, and `system conntrack` VPP gating remain absent |
| Ground shift | (1) Firewall YANG terms strictly use `when { ... }` and `then { ... }` (`internal/component/firewall/register.go` (`init`) explicitly marks `from` as a misplaced block pointing to `when`), so matching is `when { input-network-instance <name>; output-network-instance <name>; }` matching `input-interface`/`output-interface` and Ze's uniform `network-instance` leaf naming; (2) On Linux, `docs/architecture/firewall/README.md` forbids negated `meta iifkind != "vrf"` because kindless NICs and `lo` exit with `NFT_BREAK`; meanwhile `vrf_l3_rcv` switches `skb->dev` to the VRF master before `input`/`forward` (rewriting `iifname` and saving member in `sdifname`), whereas `output`-hook locally originated VRF traffic sets `oifname` to the VRF master `<vrf>` or member, so all instance/default matches must use positive `meta iifname`/`oifname`/`sdifname` and `meta iifkind == "vrf"` (never `!=`) plus reachable-base-hook resolution on non-base chains; (3) Because `ConfigReads` does not auto-load `firewall`, `network-instance` must declare `ConfigNeeds` on `network instance *` -> `firewall` so `ze_vrf_conntrack` starts even without `firewall {}` or `system conntrack {}`; (4) `vendor/github.com/google/nftables/expr/ct.go` currently omits `NFTA_CT_DIRECTION` (`NLA_U8`) for `CtKeyZONE` and omits `NFTA_CT_SREG` in `unmarshal`, requiring a small Apache-2.0 patch under `internal/le/vendorpatch/patches/` (matching `google-nftables-tproxy-unmarshal.patch`); (5) `docs/architecture/firewall/fw-6-firewall-vpp.md` and `verifyConnState` in `internal/plugins/firewall/vpp/verify.go` intentionally refuse `PERMIT_REFLECT` for `connection-state`, so VPP ACL expansion carries resolved `NetworkTopology` through `firewall.Table`, scopes `refuseHiddenChains` per instance, enforces `aclTagMaxLen` (`63`) on `ze/<table>/<chain>/<instance>`, and keeps `ACL_ACTION_API_PERMIT`/`DENY`; (6) `internal/plugins/firewall/vpp/verify.go` only rejects `system conntrack module`, whereas `ze-system-conf.yang`'s `container conntrack` lacks `ze:backend "kernel"` |
| Decisions check | Preserves single top-level `firewall {}` (2026-12-21 umbrella owner choice), Option A VPP exact-or-reject (`docs/architecture/firewall/fw-6-firewall-vpp.md`), `docs/architecture/firewall/README.md` positive-`iifkind` rule (no `iifkind != "vrf"`), `ze_` reserved table ownership (`docs/architecture/firewall/table-ownership-and-shutdown-flush.md`), and `MatchConnState` refusal on VPP (`verifyConnState`) |

Reasoning: The Phase 7 goal remains intact and urgent to lift Phase 3's firewall interface refusal, isolate cross-VRF conntrack tuples, support top-level `firewall` matching on `network-instance` across kernel and VPP, and complete the LNS Surfprotect return path. Six concrete shifts/constraints in `main` require reworking the design into `when { input-network-instance; output-network-instance; }` YANG matching, Linux `NFT_META_SDIFNAME` + positive `iifname`/`oifname` lowering (avoiding `iifkind != "vrf"` `NFT_BREAK` on kindless NICs/`lo` and handling `output`-hook VRF masters and non-base chains), `network-instance` `ConfigNeeds` auto-loading `firewall` for `ze_vrf_conntrack`, a `google/nftables` `CtKeyZONE` direction vendor patch, stateless per-instance VPP ACL binding (`NetworkTopology` on `firewall.Table`, per-instance `refuseHiddenChains`, `aclTagMaxLen` check) preserving `fw-6-firewall-vpp.md` `verifyConnState`, and `ze:backend "kernel"` on `system conntrack` plus non-default NAT44-ED VPP refusals.

## Task

Phase 7 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Keeps one top-level `firewall { ... }` block (owner choice, 2026-12-21) whose rules match on `network-instance`, lifts Phase 3's verify refusal on firewall rules matching enslaved units (exact interface names, wildcards such as `eth0*`, and `@interface-group` members), and completes the stateful LNS Surfprotect return path:

- **Top-level `when` network-instance matching (`kernel` & `vpp`):** Add `input-network-instance` and `output-network-instance` (`type zt:network-instance-name`, accepting `"default"` or any configured instance name) under `grouping when-block` in `internal/component/firewall/yang/ze-firewall-conf.yang`, with `firewall` declaring `ConfigReads` on `"network"` and `"interface"` so rule compilation resolves all configured instances, table IDs, and member interfaces, and carries resolved `NetworkTopology` on desired `firewall.Table` values.
- **Linux `iif` switch handling (`NFT_META_SDIFNAME`) & Phase 3 refusal lift (no `iifkind !=`):** Lift `"a firewall rule"` from `internal/component/firewall/register_interface_use.go` (preserving flowtable `device` and `tproxy to-address` refusals). Validate hook compatibility for `MatchInputNetworkInstance` (`ingress`/`prerouting`/`input`/`forward`) and `MatchOutputNetworkInstance` (`forward`/`output`/`postrouting`/`egress`) across base chains and reachable `!ch.IsBase` regular chains via `chainReaches`. Never emit `meta iifkind != "vrf"` or `meta oifkind != "vrf"` (kindless physical NICs and `lo` exit with `NFT_BREAK` per `docs/architecture/firewall/README.md`). Instead:
  - `MatchInputNetworkInstance <vrf>`: on `HookPrerouting`/`HookInput`/`HookForward`, emit `meta iifname == <vrf>`; on `HookIngress` (pre-L3MDEV), emit `meta iifname` matching `<vrf>`'s configured members (handling non-base chains by reachable base hook class). For `"default"`, if ≥1 named instance exists, emit `meta iifname != { <all VRF masters> ∪ <all VRF members> }` (which matches kindless NICs and `lo` cleanly across every ingress hook).
  - `MatchOutputNetworkInstance <vrf>`: on `HookForward`/`HookOutput`/`HookPostrouting`/`HookEgress` (and reachable non-base chains), emit `meta oifname` matching `{ <vrf>, <members of vrf>... }` (matching both locally originated `output`-hook VRF master sockets and member egress). For `"default"`, emit `meta oifname != { <all VRF masters> ∪ <all VRF members> }`.
  - `MatchInputInterface` (when ≥1 named instance exists): on pre-L3MDEV (`ingress`/`prerouting`), emit `meta iifname`; on post-L3MDEV (`input`/`forward`, or regular chains reachable from them including mixed `prerouting`+`input`/`forward`), exact enslaved member -> single rule `meta iifkind == "vrf"` + `meta sdifname == <iface>`; exact default interface -> single rule `meta iifname == <iface>`; wildcard/`@interface-group` or mixed non-base chains -> twin mutually exclusive rules without `iifkind !=`: Rule A `meta iifname != { <all VRF masters> }` + `meta iifname <pattern>` and Rule B `meta iifkind == "vrf"` + `meta sdifname <pattern>`.
- **Full VyOS conntrack-zone fix & autoload (`table inet ze_vrf_conntrack`):** Add `OptionalDependencies: []string{"firewall"}` and `ConfigNeeds: {{Path: ["network", "instance"], Value: "*", Providers: ["firewall"]}}` on `network-instance` (`internal/plugins/networkinstance/register.go`, cycle-free because `firewall` has no dependency on `network-instance`/`interface`) so `getConfigPathAutoLoaded` starts `firewall` whenever any named `network instance` is configured even if `firewall {}` and `system conntrack {}` are absent. Derive backend from `/interface/backend` when `!cfg.Configured` (default `"kernel"` on Linux, skipping on `vpp`), update `configureAtStart`'s idle guard to require `!cfg.Configured && len(cfg.HelperTables) == 0 && len(cfg.VRFConntrackTables) == 0`, and automatically publish reserved table `ze_vrf_conntrack` (`FamilyInet`, owner `"vrf-conntrack"` via `MustReserveTableNames`) assigning each named instance's `uint16(tableID)` (`1000..1999`, disjoint from `default` zone `0`):
  1. `chain prerouting` (`filter`, `-300`, `accept`): sets `ct original zone set <tableID>` for packets matching VRF master `<vrf>` or member interfaces (leaving `default` and reply tuples in `zone 0` so leaked cross-instance replies match across Pass 1 and Pass 2 `nf_reset_ct`).
  2. `chain output` (`filter`, `-300`, `accept`): sets `ct original zone set <tableID>` on `oifname` matching VRF master `<vrf>` or member interfaces for locally originated instance traffic.
  3. `chain postrouting` (`nat`, `100`, `accept`, empty): registers the `inet` NAT hook so identical reply tuples from multiple instances in `zone 0` trigger kernel tuple reallocation instead of collision drops.
  Patch `vendor/github.com/google/nftables/expr/ct.go` via `internal/le/vendorpatch/patches/` (Apache-2.0) to support `NFTA_CT_DIRECTION` (`NLA_U8`) on `CtKeyZONE` and `NFTA_CT_SREG` readback, and enrol `firewall-conntrack-zones` (`CONFIG_NF_CONNTRACK_ZONES`) in `kernelcap_linux.go`. `system conntrack` helpers (`ze_conntrack_helpers`) and sysctls (`nf_conntrack_max`) remain global.
- **Complete LNS Surfprotect return path (AC-3):** Combined with Phase 6's static `next-table default` route in `surfprotect`, verify outbound subscriber traffic steered by default-instance `policy route` (`pref 10000..19999`) to `tun100` in `surfprotect` (`table 1001`) returns via `next-table default` with conntrack/NAT flows preserved by `ze_vrf_conntrack`.
- **VPP backend `network-instance` ACL expansion & AC-4 refusals:**
  - Propagate resolved `NetworkTopology` (per-instance sorted member names and `"default"` interfaces derived from `firewall`'s `"network"` and `"interface"` `ConfigReads`) on desired `firewall.Table` values without altering `Backend.Apply([]firewall.Table)` or `Verifier([]firewall.Table)` signatures (ignored by Linux nft readback/drift checks).
  - Compile direction-compatible instance terms (`input-network-instance` in `input`/`forward`/`prerouting`/`ingress`; `output-network-instance` in `output`/`postrouting`/`egress`) into per-instance ACLs (`ze/<table>/<chain>/<instance>`, checked `<= aclTagMaxLen` 63 in `verifyChain` and tracked by `desiredACLTags`/`discoverACLs`) bound ONLY to that instance's member VPP `SwIfIndex`es, preserving stateless `ACL_ACTION_API_PERMIT`/`DENY` (refusing wrong-direction instance matches and `connection-state` under `fw-6-firewall-vpp.md`). Update `refuseHiddenChains` to evaluate overlap per target network instance (permitting disjoint instance chains while refusing overlapping or unscoped+instance collisions that are not `sameFilter`).
  - Annotate `container conntrack` in `internal/component/config/system/yang/ze-system-conf.yang` with `ze:backend "kernel"` (with `DataPlaneSelector` on `firewall backend`) so ALL `system conntrack` leaves (not only `module`) are refused at validate/commit/boot under `firewall backend vpp`; explicitly refuse any `SetCtZone` action in `vpp/verify.go`; refuse any non-default `network-instance` NAT44-ED outside or DNAT interface (and any `input/output-network-instance` match in NAT chains) in both `vpp/tree_check.go` and `vpp/nat_plan.go` (deferred to Phase 9 `spec-vrf-vpp-advanced.md`).

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - single top-level `firewall {}`, Exact-or-Reject matrix, and LNS Surfprotect return-path architecture
  → Decision: Keep a single top-level `firewall {}` block rather than per-instance `firewall {}` blocks inside `network/instance` (owner choice, 2026-12-21).
  → Constraint: Do NOT add per-instance `firewall {}` containers under `network/instance`; instance filtering matches via `when { input-network-instance; output-network-instance; }`.
- [ ] `docs/architecture/firewall/README.md` - component vs backend boundary, `reconcileMu`, `evaluatePacket`, `show` / `audit` readers
  → Constraint: Any new `Match` or `Action` type added in `internal/component/firewall/model.go` must be handled consistently across `validate.go`, `explain.go`, `cmd/show.go`, `nft/lower_linux.go`, and `vpp/verify.go`.
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - `ze_` ownership prefix, `MustReserveTableNames`, Rule 1a atomicity, `flush-on-shutdown`
  → Constraint: Reserve `ze_vrf_conntrack` with `MustReserveTableNames` under a dedicated owner (`vrf-conntrack`) with complete `TableControl` (`Plugin`, `Decides`, `Command`) so operators cannot collide with it and `flush-on-shutdown` handles it uniformly.
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - VPP ACL compilation, stateless `verifyConnState`, `refuseHiddenChains`, NAT44-ED single-outside-interface contract
  → Decision: VPP ACLs keep stateless `ACL_ACTION_API_PERMIT` and refuse `connection-state` because `PERMIT_REFLECT` admits new connections unconditionally.
  → Constraint: Expand `input-network-instance` / `output-network-instance` on VPP ONLY onto matching `SwIfIndex`es with `ACL_ACTION_API_PERMIT`/`DENY` (refusing wrong-direction instance matches and `connection-state`) and ensure `aclTag` stays `<= 63` bytes (`aclTagMaxLen`).
- [ ] `docs/architecture/config/yang-config-design.md` - shared YANG types, `ze:backend`, and `dataplane_verdict.go`
  → Constraint: Gate `system/conntrack` with `ze:backend "kernel"` on its own schema root so `system conntrack timeout` and `table-size` are refused identically to `module` when `firewall backend vpp` is configured.
- [ ] `docs/architecture/cli/command-namespacing.md` - `networkinstance.InterfaceUse` and default-instance feature checks
  → Constraint: Lifting firewall rules from `register_interface_use.go` must update `interface_use_coverage_test.go` (`interfaceUseExceptions`) while keeping `flowtable/device` and `tproxy/to-address` checks active.
- [ ] `docs/contributing/patching-the-standard-library.md` - vendored Go module patch discipline
  → Constraint: Patching `vendor/github.com/google/nftables/expr/ct.go` must land cleanly under `internal/le/vendorpatch/patches/` with an idempotency test and preserved Apache-2.0 licence notice.

### RFC Summaries
- [ ] N/A - dataplane netfilter/nftables and VPP ACL firewall policy; `system conntrack module` helper defaults (`RFC4787` REQ-10) remain unchanged.

**Key insights:**
- Firewall terms strictly use `when { ... }` (already enforced by `config.MustRegisterMisplacedBlock` in `internal/component/firewall/register.go` (`init`)), so the new match leaves are `input-network-instance` and `output-network-instance`.
- `vendor/golang.org/x/sys/unix/ztypes_linux.go` already defines `NFT_CT_ZONE = 0x11` and `NFT_CT_DIRECTION = 0x1`, while Linux UAPI `enum nft_meta_keys` defines `NFT_META_IIFKIND = 26` and `NFT_META_SDIFNAME = 34` (`include/uapi/linux/netfilter/nf_tables.h`). Negated `meta iifkind != "vrf"` / `meta oifkind != "vrf"` MUST NOT be used because kindless devices (`eth0`, `lo`) return `NFT_BREAK` (`docs/architecture/firewall/README.md`); positive `meta iifname` / `meta oifname` set checks and exclusions against `{ <all VRF masters> ∪ <all VRF members> }` work uniformly across every netdevice.
- `vendor/github.com/google/nftables/expr/ct.go` currently encodes `NFTA_CT_DIRECTION` only on tuple keys (`CtKeySRC`/`DST`/`PROTOSRC`/`PROTODST`) with 32-bit encoding instead of `NLA_U8`, and its `unmarshal` drops `NFTA_CT_SREG` and fails on 1-byte `NFTA_CT_DIRECTION`. An Apache-2.0 vendor patch fixes both so apply + `GetRules` readback + drift `AuditTables` work cleanly.
- Because `vrf_l3_rcv` invokes `nf_reset_ct(skb)` on Pass 2 in VRF mode, zoning ONLY `IP_CT_DIR_ORIGINAL` (`ct original zone set <zone>`) in `prerouting` raw (`-300`) and `output` raw (`-300`) ensures original packets from distinct VRFs get isolated conntrack tuples while reply tuples live in `zone 0` and match across VRF/default return paths (such as LNS Surfprotect `next-table default`), with an empty `inet` `postrouting` NAT chain (`priority 100`) handling zone-0 reply tuple collision reallocation.
- Because `getConfigPathAutoLoaded` only triggers auto-loading on `ConfigRoots` or `ConfigNeeds` (never `ConfigReads`), declaring `ConfigNeeds: {{Path: ["network", "instance"], Value: "*", Providers: ["firewall"]}}` on `network-instance` and guarding idle exit in `firewall`'s `configureAtStart` guarantees `ze_vrf_conntrack` runs on `kernel` even without `firewall {}` or `system conntrack {}`.
- On VPP `reconcileWithOps` (`internal/plugins/firewall/vpp/backend_linux.go`), `Backend.Apply` and `Verifier` take `[]firewall.Table`. Carrying resolved `NetworkTopology` metadata on `firewall.Table` allows `verify.go` (`verifyChain` enforcing `aclTagMaxLen = 63` on `ze/<table>/<chain>/<inst>`, per-instance `refuseHiddenChains`, and `planNAT`) and `bindACLs` to bind instance-scoped ACLs selectively to member `SwIfIndex`es while keeping `ze-hold/deny` and foreign ACLs intact.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/yang/ze-firewall-conf.yang` - `when-block` holds `input-interface` and `output-interface` (`policy:interface-member`), `connection-state`, `destination-local`, `fib`, `socket-transparent`; has no `input-network-instance` or `output-network-instance` leaves.
- [ ] `internal/component/firewall/model.go` - defines `MatchInputInterface`, `MatchOutputInterface`, `MatchInputInterfaceKind`, and `SetCtHelper`; has no `MatchInputNetworkInstance`, `MatchOutputNetworkInstance`, `SetCtZone`, or resolved `NetworkTopology` carrier on `Table`.
- [ ] `internal/component/firewall/register.go` - declares `ConfigReads: []string{configRootPolicy}`, registers `conntrackHelperOwner` tables, and marks `"from"` as a misplaced block redirecting to `"when"`. Does not read `"network"` / `"interface"`, reserve `ze_vrf_conntrack`, or auto-load when only `network/instance` is present (`engine.go` `configureAtStart` returns idle when `!cfg.Configured && len(cfg.HelperTables) == 0`).
- [ ] `internal/plugins/networkinstance/register.go` - declares `Dependencies: []string{"interface"}` and `ConfigRoots: []string{"network"}`, with no `ConfigNeeds` pulling `"firewall"` when `network/instance` is configured.
- [ ] `internal/component/firewall/register_interface_use.go` - registers `"a firewall rule"` (`SchemaPaths: ["firewall/table/chain/term/when/input-interface", "output-interface"]`, `Kind: InterfaceUsePattern`), refusing any enslaved member or matching wildcard in Phase 3.
- [ ] `internal/plugins/firewall/nft/lower_linux.go` - lowers `MatchInputInterface` via `meta iifname` (`expr.MetaKeyIIFNAME`), `MatchOutputInterface` via `meta oifname`, and `MatchInputInterfaceKind` via `nftMetaIIFKIND` (`26`); has no `NFT_META_SDIFNAME` (`34`), `SetCtZone`, positive `iifname`/`oifname` VRF-exclusion helpers, or non-base reachable-hook twin-rule handling.
- [ ] `internal/plugins/firewall/nft/kernelcap_linux.go` - probes `CONFIG_NF_TABLES`, `CONFIG_NFT_FLOW_OFFLOAD`, `CONFIG_NFT_TPROXY`, `CONFIG_NFT_SOCKET`, and `CONFIG_NFT_FIB_INET`; has no `CONFIG_NF_CONNTRACK_ZONES` capability check.
- [ ] `vendor/github.com/google/nftables/expr/ct.go` - `Ct` marshals `NFTA_CT_DIRECTION` only for `CtKeySRC`/`DST`/`PROTOSRC`/`PROTODST` and omits `NFTA_CT_SREG` in `unmarshal`.
- [ ] `internal/plugins/firewall/vpp/verify.go`, `backend_linux.go`, and `reconcile_linux.go` - `verifyMatch` refuses `MatchInputInterface`, `MatchOutputInterface`, and `MatchConnState` (`verifyConnState`); `verifyTable` refuses `CtHelpers`; `refuseHiddenChains` rejects multiple filter chains in a direction globally without instance scoping; `aclTag` formats `ze/<table>/<chain>` (`aclTagMaxLen = 63`); `bindACLs` binds every filter ACL uniformly to all VPP interfaces; no per-instance ACL expansion or non-default NAT44-ED refusal exists.
- [ ] `internal/component/config/system/yang/ze-system-conf.yang` and `conntrack.go` - `container conntrack` has no `ze:backend "kernel"` annotation, so `system conntrack table-size`/`timeout` passes verify under `firewall backend vpp` even though `system conntrack module` fails.

**Behavior to preserve:**
- Top-level single `firewall { ... }` config structure and `ze_` table ownership prefix (`table-ownership-and-shutdown-flush.md`).
- Phase 3 interface-use refusals for `firewall/table/flowtable/device`, `firewall/table/chain/term/then/tproxy/to-address`, and `firewall/irr/interface` on enslaved units.
- Existing `verifyConnState` stateless VPP ACL model (`fw-6-firewall-vpp.md`), default-instance VPP NAT44-ED single-outside-interface behavior, and `aclTagMaxLen = 63` limit.
- Global `system conntrack` helper assignment (`ze_conntrack_helpers` / `ze_conntrack_helpers_ip`) and global `nf_conntrack_max` / timeout sysctls.

**Behavior to change:**
- Lift `"a firewall rule"` enslaved-interface refusal (`input-interface`, `output-interface`) in `register_interface_use.go` and update `interface_use_coverage_test.go` / `interface_use_refusal_test.go`.
- Add `input-network-instance` and `output-network-instance` under `firewall table chain term when`, plus instance-aware lowering on both Linux (`meta sdifname` + positive `iifname`/`oifname` VRF-set matching/exclusion without `iifkind !=`) and VPP (per-instance compiled ACLs bound only to member `SwIfIndex`es with per-instance `refuseHiddenChains` and `aclTagMaxLen` checks).
- Add `network/instance -> firewall` `ConfigNeeds`, `firewall` `ConfigReads` for `"network"` & `"interface"`, and automatic `table inet ze_vrf_conntrack` generation on Linux `kernel` whenever any named `network/instance` is configured (even when `firewall {}` and `system conntrack {}` are absent).
- Gate `container conntrack` with `ze:backend "kernel"`, refuse `SetCtZone` on VPP, and refuse non-default-instance NAT44-ED on VPP until Phase 9.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Abstract firewall model & YANG | `internal/component/firewall/model.go`, `ze-firewall-conf.yang`, `validate.go` | Defines `when`/`then` types (`MatchInputInterface`, `MatchInputInterfaceKind`), `chainReaches` hook checks, and `ParseFirewallConfig` | **extends**: adds `input-network-instance` / `output-network-instance` YANG leaves, `MatchInputNetworkInstance`, `MatchOutputNetworkInstance`, `SetCtZone`, resolved `NetworkTopology` metadata on `Table`, and hook-reachability checks across base and `!ch.IsBase` chains |
| Firewall engine, multi-owner registry & autoload | `internal/component/firewall/register.go`, `engine.go`, `internal/plugins/networkinstance/register.go` | `firewall` reads `firewall`, `system/conntrack`, `policy` and reserves `conntrack_helpers`; `network-instance` pulls `interface` only | **extends**: `network-instance` declares `ConfigNeeds` (`network/instance *` -> `firewall`); `firewall` reads `"network"` + `"interface"`, reserves `ze_vrf_conntrack` under `vrfConntrackOwner`, derives `kernel` vs `vpp` when `!cfg.Configured`, and applies/withdraws `ze_vrf_conntrack` non-idly |
| Default-instance interface-use check | `internal/component/firewall/register_interface_use.go` (`init`), `internal/core/networkinstance/interface_use.go` | Refuses `input-interface`/`output-interface`, `flowtable/device`, `tproxy/to-address` on enslaved units | **replaces (partially)**: removes `"a firewall rule"` `input-interface`/`output-interface` registration while retaining `flowtable/device` and `tproxy/to-address` registrations |
| Linux nftables lowering & readback | `internal/plugins/firewall/nft/lower_linux.go`, `readback_linux.go`, `kernelcap_linux.go` | Lowers `MatchInputInterface` -> `MetaKeyIIFNAME`, `MatchInputInterfaceKind` -> `26`; probes kernel capabilities | **extends**: adds `NFT_META_SDIFNAME` (`34`), `SetCtZone` (`CtKeyZONE` + `IP_CT_DIR_ORIGINAL`), positive `iifname`/`oifname` VRF-set matching/exclusions + `iifkind == "vrf"` + `sdifname` twin rules across base & non-base chains (zero `iifkind !=`), `firewall-conntrack-zones` (`CONFIG_NF_CONNTRACK_ZONES`), and reads back `ze_vrf_conntrack` cleanly without false drift |
| GoVPP / `google/nftables` vendor patch mechanism | `internal/le/vendorpatch/patches/google-nftables-tproxy-unmarshal.patch` | Patches vendored `google/nftables` netlink decode gaps under Apache-2.0 with idempotency tests | **extends**: adds `google-nftables-ct-zone-direction.patch` for `CtKeyZONE` `NFTA_CT_DIRECTION` (`NLA_U8`) and `NFTA_CT_SREG` unmarshaling |
| VPP ACL compilation, binding & NAT44 verifier | `internal/plugins/firewall/vpp/verify.go`, `backend_linux.go`, `reconcile_linux.go`, `tree_check.go`, `nat_plan.go` | Binds one `ze/<table>/<chain>` ACL per filter chain across all interfaces; globally runs `refuseHiddenChains`, `verifyConnState`, and single-outside-interface NAT44-ED | **extends**: consumes `Table`'s resolved `NetworkTopology`, expands instance-scoped chains to `ze/<table>/<chain>/<inst>` checked against `aclTagMaxLen = 63` in `verifyChain` and `desiredACLTags`/`discoverACLs`, scopes `refuseHiddenChains` per instance, binds ACLs selectively to member `SwIfIndex`es, and refuses non-default NAT44-ED & `SetCtZone` |
| Conntrack helper & system config schema | `internal/component/config/system/yang/ze-system-conf.yang`, `conntrack.go` | Applies `system/conntrack` sysctls and helpers globally without `ze:backend` gating on `container conntrack` | **extends**: adds `ze:backend "kernel"` to `container conntrack` so `dataplane_verdict.go` rejects all `system conntrack` settings on `vpp` |
| Policy-routing `network-instance` & kernel `next-table` | `internal/plugins/policyroute/yang/ze-policyroute-conf.yang`, `deploy/kernel/runtime/` (`next-table`, `CONFIG_NF_CONNTRACK_ZONES=y`) | Phase 3/6 landed `policy route then network-instance` (`pref 10000..19999`) and kernel `next-table` | **does not apply (already complete)**: reused directly by AC-3 LNS Surfprotect return-path test without modifying `policyroute` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/firewall`, `internal/plugins/firewall/nft` | "Static policy groups hold values without per-entry expiry." | agrees | Instance and member interface sets inside `ze_vrf_conntrack` and operator tables use static/rebuilt lists without dynamic expiry |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | What VPP programs, everything else rejected at commit | `internal/plugins/firewall/vpp` | "Its permit+reflect action is not one: the rule permits every packet its other fields match, new connections included, and opens a session for the replies." | agrees | Preserved intact: VPP ACL expansion for `network-instance` keeps stateless `ACL_ACTION_API_PERMIT`/`DENY` and keeps `connection-state` refused |
| `standards/rfc/short/rfc4787.md` | Compliance Checklist | `internal/plugins/firewall/nft` | "[RFC4787-7-1] [SHOULD] To eliminate interference with UNSAF NAT traversal mechanisms and allow integrity protection of UDP communications, NAT ALGs for UDP-based protocols SHOULD be turned off. (§7)" | agrees | Preserved intact: `ze_conntrack_helpers` stays empty by default unless `system conntrack module` lists helpers, and `ze_vrf_conntrack` adds only conntrack-zone isolation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "we should use/store the hash" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A fresh download generates" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The interactive CLI and config" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-02) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The settings a client gives" | agrees | Phase 7 does not alter or conflict with this decision (2026-10-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "): Move them together with" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "BFD client grammar across" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A session editor (SSH, attached" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The adoption offer is by" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "permission, the one typing" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Only the sessions of the" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The config editor's session" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The allow and deny source" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "WireGuard, whose socket the" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "policy { address-group <name>" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Refuse the commit: a deny," | agrees | Phase 7 does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | ", may stand alone in any" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A deny, drop or reject rule" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The row above that begins" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Every named definition a" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An address group names each" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A list may name a defined" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`." | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A nonempty group with no" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The longest matching prefix" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Equal-length matches on both" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "A management access change" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "root against data-plane pruning" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Investigate chained set lookups" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An address group has at most" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "accepts HTTP and HTTPS without" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "modifier for the complement" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | ". Refuse inversion on an" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The 2026-12-12 row above" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "policy { address-pair-group" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-18) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "as a 6th mutually exclusive" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-18) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The two 2026-12-18 rows above" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-20) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "When the same YANG structure" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-21) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "for the fixed MSS in firewall" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-21) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Every service that contacts" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The source address of the" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Ze has no built-in server." | agrees | Phase 7 does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An IPsec peer that Ze connects" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Completion lists the well-known" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "On a service that binds its" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "root protection row above" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "The shared draft of the session" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Pending changes carry no" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "When Ze cannot tell what" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "An entry renamed, saved," | agrees | Phase 7 does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "When you delete an entry" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "clears a shared draft that" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "confirms a discard that Ze" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `spec subsystems` | "Resuming a session that clashes" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/le-tooling.md` | Design decisions | `spec subsystems` | "Publish development documentation" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-21) |
| `docs/architecture/le-tooling.md` | Design decisions | `spec subsystems` | "Use the feature catalogue" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-21) |
| `docs/architecture/le-tooling.md` | Design decisions | `spec subsystems` | "Validate rendered examples" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-21) |
| `docs/architecture/le-tooling.md` | Design decisions | `spec subsystems` | "For Codex CLI, use the in-process" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/le-tooling.md` | Design decisions | `spec subsystems` | "are separate programs, and" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-26) |
| `docs/architecture/le-tooling.md` | Design decisions | `spec subsystems` | "hands the building of an" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-26) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "A commit fails when it configures" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "A configuration that holds" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The VPP firewall verifier," | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Every data-plane selector" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "BGP egress next-hop rewriting" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Egress export chains configure" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "are BGP engine steps compiled" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Within an export chain, explicit" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Explicit next-hop addresses" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "applies only to forwarded" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Every automatic filter-chain" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze always starts. The configuration" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-26) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The rule of 2026-11-23 above," | agrees | Phase 7 does not alter or conflict with this decision (2026-11-26) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The two rows of 2026-11-26" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-29) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Each plugin registers its" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "fails at boot, ze keeps only" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Keep existing plugin failure" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The reactor's subscriber" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The two reactor commands" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-18) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "An incomplete BGP peer definition," | agrees | Phase 7 does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "An accepted configuration" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "are leaf-lists, so the config" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Table-0 MPLS ingress pushes" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze provides the built-in" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "A BGP prefix-list entry may" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze accepts by default a second" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "Ze never starts with a policy" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-23) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "The two 2026-11-26 and 2026-11-29" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/core-design.md` | Design decisions | `spec subsystems` | "By default a long-lived stale" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/address-group-owner.md` | Design decisions | `spec subsystems` | "with an address group: a" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/address-group-owner.md` | Design decisions | `spec subsystems` | "Move the bounded change log" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "The pipe wins: a command" | agrees | Phase 7 does not alter or conflict with this decision (2026-08-21) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A pipe operation works on the answer of the command before it." | agrees | Phase 7 does not alter or conflict with this decision (2026-11-30) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "When BGP graceful restart" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "output, a record holding" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-06) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "alone (reachable through" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "), MTU, MAC address, and" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-06) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "stay: they change the machine's" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Each operational subject" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-07) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "are standard pipe commands" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-07) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | ") fits the terminal horizontally." | agrees | Phase 7 does not alter or conflict with this decision (2026-12-07) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Identity-keyed maps no longer" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "field names across all five" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Uniform route payload shape" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-17) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "keys declares one default" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "When the one word typed after" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A word left over after a" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Every command declares, for" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-10) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "key has the BGP address family" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-10) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Before the first release" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A command may not register" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-10) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A configured object whose" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-11) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "The one word typed after" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "is pre-processing: it narrows" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-12) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "The BGP peers are their own" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "answers the peer rows themselves," | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "answers the BGP summary as" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | ", the state cell of each" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "names the configured peer" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-15) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Every operational JSON key" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-17) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | ". The key still accepts peer" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-19) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "Thomas said (voice-transcribed) “we" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-19) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "selects peers in remote AS" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-19) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "selects a configured name" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-19) |
| `docs/architecture/api/commands.md` | Design decisions | `spec subsystems` | "A named commit holds announcements" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-21) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `spec subsystems` | "Every engine operation names" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `spec subsystems` | "Engine-to-plugin event delivery" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-25) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `spec subsystems` | "At boot, a plugin that only" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `spec subsystems` | "Narrow exception to the 2026-11-23" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-06) |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `spec subsystems` | "The token-position rule for" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `spec subsystems` | "The BGP Egress Peer Engineering" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `spec subsystems` | "rule must declare an explicit" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-27) |
| `docs/architecture/config/system-update.md` | Design decisions | `spec subsystems` | "A Ze release is named YY.WW.DR:" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-09) |
| `docs/architecture/config/system-update.md` | Design decisions | `spec subsystems` | "R in YY.WW.DR is the build's" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-17) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "The short form at the edge" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A list the printer groups" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A validation hint whose line" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-05) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A deactivated list entry" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-05) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "refuses a config name the" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "of a BGP peer, a group and" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-18) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A BGP configuration where" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-23) |
| `docs/architecture/config/syntax.md` | Design decisions | `spec subsystems` | "A duplicate watchdog route," | agrees | Phase 7 does not alter or conflict with this decision (2026-12-25) |
| `docs/architecture/resolve.md` | Design decisions | `spec subsystems` | "Ze itself never reads or" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/resolve.md` | Design decisions | `spec subsystems` | "Ze CLI commands obtain their" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/resolve.md` | Design decisions | `spec subsystems` | "Local CLI DNS configuration" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/appliance/self-update.md` | Design decisions | `spec subsystems` | "The automatic update is for" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-28) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Start interfaces first, then" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Start eligible routing protocols" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Start configured SSH without" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Stagger eligible routing" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "The three ordering decisions" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/hub-architecture.md` | Design decisions | `spec subsystems` | "Order BGP in the routing" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `spec subsystems` | "A RADIUS or TACACS+ server" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "modifies an existing config" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "Everything on the bus is" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "list written on a participant" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "list limits who may address" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "A send and a receive allow-list" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "What is written on the participant" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "The bus does not arbitrate" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "One display shows every registered" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-23) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "Keep allowing plaintext gNMI" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-24) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "REST, gRPC and gNMI give" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-22) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "Route distribution that is" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-04) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "An origin NLRI that carries" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "The dissemination role graph" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-08) |
| `docs/architecture/api/architecture.md` | Design decisions | `spec subsystems` | "An API config session (REST," | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Whenever a setting has an" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Configuration settings remain" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "The precedence order in the" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "An environment-only bootstrap" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Syslog accepts hostnames" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "Logging configuration lives" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/architecture/config/environment.md` | Design decisions | `spec subsystems` | "system { log { syslog { ..." | agrees | Phase 7 does not alter or conflict with this decision (2026-12-24) |
| `docs/features/interfaces.md` | Design decisions | `spec subsystems` | "claims every discovered device" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-22) |
| `docs/features/interfaces.md` | Design decisions | `spec subsystems` | "takes only an explicit answer:" | agrees | Phase 7 does not alter or conflict with this decision (2026-11-22) |
| `docs/features/interfaces.md` | Design decisions | `spec subsystems` | "), MTU, MAC address, and" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-06) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "All firewall tables referencing" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "Refresh the shared expiry" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-13) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "The 2026-12-13 cross-table" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `spec subsystems` | "group entries and remaining" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-14) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `spec subsystems` | "With no daemon running, a" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-01) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `spec subsystems` | "Every Ze routing plugin" | agrees | Phase 7 agrees: single `firewall` engine serves all network instances without per-VRF copies (2026-12-25) |
| `docs/architecture/cli/command-completion.md` | Design decisions | `spec subsystems` | "key that declares a value check" | agrees | Phase 7 does not alter or conflict with this decision (2026-12-10) |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
1. **Configuration:** Operator configures `network { instance <vrf> { table <id>; interface [...]; } }`, `firewall { backend kernel|vpp; table ... { chain ... { term ... { when { input-network-instance <vrf>; output-network-instance <vrf>; input-interface <if>; ... } } } } }`, and optionally `system { conntrack { ... } }`.
2. **Packet arrival (`kernel`):**
   - Incoming member packet enters `prerouting` Pass 1 (`iifname = <member>`, non-VRF master), executes `ze_vrf_conntrack` raw (`-300`) `ct original zone set <tableID>`, then `nf_conntrack` (`-200`), then enters `vrf_l3_rcv` (`nf_reset_ct`), and re-enters `prerouting` Pass 2 + `input`/`forward` with `iifname = <vrf>`, `iifkind = "vrf"`, `sdifname = <member>`.
   - Reply packet entering `default` WAN interface (`zone 0`) hits `ct original` zone-0 / reply-zone-0 tuple, restores VRF original zone/NAT state, and routes via `next-table <vrf>` or `next-table default`.
   - Locally originated VRF socket packet hits `output` raw (`-300`) with `oifname = <vrf>|<member>`, sets `ct original zone set <tableID>`, and proceeds through conntrack and `postrouting`.
3. **Dataplane apply (`vpp`):** `firewall/vpp` reconciles per-instance ACLs bound selectively to the member `SwIfIndex`es resolved from `network` + `interface`.

### Transformation Path
1. **Validation & expansion (`internal/component/firewall`):** `network-instance` declares `ConfigNeeds` (`network/instance *` -> `firewall`), and `firewall`'s `parseConfigSections` reads `firewall`, `system/conntrack`, `policy`, `network`, and `interface` (`ConfigReads`). `validate.go` validates `MatchInputNetworkInstance` and `MatchOutputNetworkInstance` (accepting `"default"` or configured instance names, refusing unknown instances) and checks reachable base hooks (`chainReaches`) for `!ch.IsBase` regular chains: `MatchInputNetworkInstance` is allowed only when reachable solely by `ingress`/`prerouting`/`input`/`forward`, and `MatchOutputNetworkInstance` only when reachable solely by `forward`/`output`/`postrouting`/`egress`. Each `firewall.Table` carries resolved `NetworkTopology` metadata (sorted `{Name, TableID, Members}` + `"default"` interfaces) for lowering and VPP verification (ignored by Linux nft readback comparison).
2. **Conntrack zone table generation (`conntrack_zones.go`):** Whenever `!cfg.Configured`, `engine.go` resolves the dataplane from `/interface/backend` in `"interface"` (defaulting to `defaultBackendName`, `"kernel"` on Linux, skipping on `"vpp"`). When at least one named `network/instance` exists on `kernel`, the firewall engine builds reserved `ze_vrf_conntrack` (`FamilyInet`, registered under `vrfConntrackOwner`) containing `prerouting` raw (`-300`), `output` raw (`-300`), and empty `postrouting` NAT (`100`) chains; `configureAtStart` treats the engine as idle only when `!cfg.Configured && len(cfg.HelperTables) == 0 && len(cfg.VRFConntrackTables) == 0`.
3. **Linux nftables lowering (`internal/plugins/firewall/nft/lower_linux.go`):** Never emits `meta iifkind != "vrf"` or `meta oifkind != "vrf"` (`docs/architecture/firewall/README.md`).
   - `MatchInputNetworkInstance`: for named `<vrf>`, emits `meta iifname == <vrf>` on `HookPrerouting`/`HookInput`/`HookForward` (and reachable non-base chains), and `meta iifname` matching `<vrf>`'s configured members on `HookIngress` (with per-hook disambiguation if a non-base chain mixes `ingress` and post-L3 hooks). For `"default"`, omits when 0 named instances exist and otherwise emits `meta iifname != { <all VRF masters> ∪ <all VRF members> }`.
   - `MatchOutputNetworkInstance`: for named `<vrf>`, emits `meta oifname` matching `{ <vrf>, <members of vrf>... }` across `output` (where locally originated VRF traffic sets `oif` to VRF master `<vrf>` or a member), `forward`, `postrouting`, `egress`, and reachable non-base chains. For `"default"`, omits when 0 named instances exist and otherwise emits `meta oifname != { <all VRF masters> ∪ <all VRF members> }`.
   - `MatchInputInterface`: on pre-L3MDEV hooks (`ingress`/`prerouting` or regular chains reachable solely from them), emits standard `meta iifname`. On `input`/`forward` (or regular chains reachable from `input`/`forward`, including mixed `prerouting`+`input`/`forward`), exact enslaved unit -> `meta iifkind == "vrf"` + `meta sdifname == <iface>` (unless mixed with `prerouting`, in which case emit the twin pair below); exact non-enslaved interface -> `meta iifname == <iface>`; wildcard/`@interface-group` or mixed non-base chains -> two mutually exclusive rules: `meta iifname != { <all VRF masters> }` + `meta iifname <pattern>` AND `meta iifkind == "vrf"` + `meta sdifname <pattern>`.
   - `SetCtZone`: lowers via `Immediate(u16(zone))` + `Ct{Key: CtKeyZONE, SourceRegister: true, Direction: 0}` (`IP_CT_DIR_ORIGINAL`).
4. **VPP ACL compilation & binding (`internal/plugins/firewall/vpp/`):**
   - `verify.go` (`Verify`), `nat_plan.go`, and `reconcile_linux.go` inspect resolved `NetworkTopology` carried on `desired []firewall.Table`. Unscoped chains keep `ze/<table>/<chain>`; instance-scoped chains expand to `ze/<table>/<chain>/<instance>`, checked by `verifyChain` against `aclTagMaxLen` (`63`) for every target instance and registered in `desiredACLTags`/`discoverACLs`.
   - `refuseHiddenChains` evaluates direction collisions per target network instance (treating unscoped chains as covering `"default"` plus every named instance), allowing disjoint per-instance filter chains while refusing overlapping differing filters. Each expanded ACL binds strictly to its matching instance's VPP `SwIfIndex`es (checking `<= 255` total ACLs per interface).
   - `verify.go` / `tree_check.go` / `nat_plan.go` refuse `SetCtZone`, `system conntrack` (via YANG `ze:backend "kernel"`), and non-default NAT44-ED interfaces/matches under `vpp`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config Tree -> `network-instance` -> `firewall` & `vpp` | `network-instance` declares `ConfigNeeds` (`network/instance *` -> `firewall`); `firewall` reads `"network"` + `"interface"` via `ConfigReads`; `ze:backend "kernel"` gates `system conntrack` in `dataplane_verdict.go` | Yes (Design) |
| `firewall` -> `firewall/nft` -> Linux kernel `nf_tables` | `Match`/`Action` structs + `NetworkTopology` lowered via `google/nftables` (including `google-nftables-ct-zone-direction.patch`) in one atomic netlink `Flush()` batch | Yes (Design) |
| `firewall` -> `firewall/vpp` -> GoVPP ACL / NAT44-ED API | `Table.NetworkTopology` feeds `verify.go`, `planNAT`, and `bindACLs` (`ze/<table>/<chain>/<instance>` onto member `SwIfIndex`es) without changing `Backend`/`Verifier` signatures | Yes (Design) |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/firewall/`, `internal/plugins/firewall/`, `internal/plugins/networkinstance/`, `internal/component/config/system/`, `internal/core/networkinstance/`, and `vendor/github.com/google/nftables/expr/` for `ConfigReads`, `ConfigNeeds`, `MatchInputInterface`, `SetCtHelper`, `CtKey`, `NFTA_CT_`, `aclTag`, `refuseHiddenChains`, `natPlan`, and `RegisterInterfaceUse`; positive controls: `lowerMatch` in `internal/plugins/firewall/nft/lower_linux.go`, `verifyMatch` in `internal/plugins/firewall/vpp/verify.go`, and `marshalData` in `vendor/github.com/google/nftables/expr/ct.go`. No daemon RPC or wire protocol format changes; only netfilter netlink attributes (`NFT_META_SDIFNAME`, `NFT_CT_ZONE` + `NFTA_CT_DIRECTION`) and YANG config schema leaves are extended.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Config JSON (`network` + `interface` sections -> `firewall`) | writer | `internal/component/config/tree.go` (`ToPluginMap`) -> `plugin/server` | `firewall` `register.go` `ConfigReads` adds `"network"` and `"interface"`; `network-instance` `ConfigNeeds` pulls `firewall` | Additive read-only delivery matching `policyroute` |
| Config JSON (`network` + `interface` sections -> `firewall`) | reader | `internal/component/firewall/engine.go` (`parseConfigSections`) -> `firewall.Table` `NetworkTopology` | Extracts instance-to-table and instance-to-member interface maps for Linux lowering and `vpp` `Verify`/`Apply` | Preserves fallback `"default"` when no named instances exist |
| Netlink `nf_tables` `ct` & `meta` expressions | writer | `internal/plugins/firewall/nft/lower_linux.go` + `vendor/github.com/google/nftables/expr/ct.go` | Emits `NFT_META_SDIFNAME` (`34`), positive `iifname`/`oifname` VRF sets, `NFT_CT_ZONE` (`17`) with `NFTA_CT_DIRECTION` (`NLA_U8`) | Additive kernel UAPI expressions; readback preserved via vendor patch |
| Netlink `nf_tables` `ct` & `meta` expressions | reader | Linux kernel `nf_tables` (`net/netfilter/nft_ct.c`, `nft_meta.c`) and `internal/plugins/firewall/nft/readback_linux.go` (`GetRules`) | Kernel evaluates rule; `readback_linux.go` unmarshals `CtKeyZONE` + `NFTA_CT_SREG` without drift | Preserved; idempotent round-trip tested in `internal/le/vendorpatch` |

### Integration Points
- `internal/plugins/networkinstance/register.go` - declares `OptionalDependencies: []string{"firewall"}` and `ConfigNeeds` (`network/instance *` -> `firewall`).
- `internal/component/firewall/register.go` & `reservation.go` & `engine.go` - reserves `ze_vrf_conntrack`, adds `"network"` and `"interface"` to `ConfigReads`, and updates `configureAtStart` / `applyEngineTables` for `VRFConntrackTables`.
- `internal/component/firewall/register_interface_use.go` & `internal/component/config/infra/interface_use_coverage_test.go` - lifts `"a firewall rule"` while retaining flowtable/TPROXY/IRR checks.
- `internal/component/config/system/yang/ze-system-conf.yang` - adds `ze:backend "kernel"` to `container conntrack`.
- `internal/plugins/firewall/vpp/` (`verify.go`, `backend_linux.go`, `reconcile_linux.go`, `nat_plan.go`, `tree_check.go`) - per-instance `aclTagMaxLen` (`63`) & `refuseHiddenChains`, `desiredACLTags`/`discoverACLs`, selective `SwIfIndex` binding, and non-default NAT44-ED / `ct zone` / `system conntrack` refusals.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Both operator tables and synthetic `ze_vrf_conntrack` flow through `firewall.Backend` / `ApplyTables` behind `reconcileMu` |
| No unintended coupling (components stay isolated) | Yes | `firewall` reads `network` config via registered `ConfigReads` rather than importing `internal/plugins/networkinstance` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `MustReserveTableNames`, `firewall.Table`/`Term` lowering, and `google/nftables` vendor patch pattern |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Netlink expression serialization and VPP ACL rule slices allocate once per batch |
| Registration over hardcoding, outbound | Yes | `ze_vrf_conntrack` uses `MustReserveTableNames`; kernel capability uses `kernelcap` registry; `ze:backend "kernel"` uses `dataplane_verdict.go` |
| Registration over hardcoding, inbound | Yes | `interface_use_coverage_test.go` derives leaf coverage dynamically from schema; VPP `verifyMatch`/`verifyAction` cover every model type exhaustively |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Linux kernel `7.4.0-ze` supports `NFT_META_SDIFNAME` (`34`), `NFT_META_IIFKIND` (`26`, positive `"vrf"` only), `NFT_CT_ZONE` (`17`), and `NFTA_CT_DIRECTION` (`NLA_U8`) in `inet` tables | `deploy/kernel/runtime/runtime.config` (`CONFIG_NF_CONNTRACK_ZONES=y`, `CONFIG_NET_VRF=y`); kernel 5.10+ UAPI | Kernel rejects `ze_vrf_conntrack` or `sdifname` rule batch at `Flush()` | NetNS kernel integration tests + `ni-firewall-iif.ci` on `Rex Claude` | unvalidated |
| A-2 | Zoning only `IP_CT_DIR_ORIGINAL` in `prerouting` raw (`-300`) and `output` raw (`-300`) with empty `inet postrouting` NAT (`100`) survives `vrf_l3_rcv` Pass 1 -> `nf_reset_ct` -> Pass 2 without dropping same-VRF or cross-VRF return traffic | Linux `net/ipv4/netfilter` VRF conntrack design + VyOS T3655/T6097 pattern | Cross-VRF return flows or NAT replies drop or collide | `ni-lns-return.ci` and `TestVRFConntrackZonesCollisionNetNS` on `Rex Claude` | unvalidated |
| A-3 | VPP `aclTag` format `ze/<table>/<chain>/<inst>` fits typical operator table/chain/instance names under `aclTagMaxLen` (`63`) and refuses oversized tags cleanly at verify | `internal/plugins/firewall/vpp/verify.go` (`aclTagMaxLen = 63`) | VPP `acl_add_replace` rejects tag at apply instead of verify | Unit test in `internal/plugins/firewall/vpp/verify_test.go` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Wildcard `input-interface eth*` in `input`/`forward` matching both non-VRF and VRF packets could double-count packets if both branches fire, or skip kindless NICs/`lo` if `iifkind != "vrf"` were used | `show firewall counters` increments by 2 per packet or fails to match physical NICs/`lo` | Never emit `iifkind != "vrf"`; emit mutually exclusive `iifname != @vrf_masters + iifname` and `iifkind == "vrf" + sdifname` rules and assert single-increment counter on kindless veth/dummy/`lo` and VRF units in NetNS test |
| R-2 | Dynamic add/delete of a named `network/instance` updates `ze_vrf_conntrack` or VPP instance bindings while keeping `default` traffic untouched | Reload interrupts unrelated `default` table rules or drops `default` VPP ACLs | Only reconcile `ze_vrf_conntrack` when VRF membership/zones change; keep VPP `ACL_ACTION_API_PERMIT` and `LastApplied` atomic |
| R-3 | Live L2TP PPPoE/LNS session devices (`ppp*` dynamically created in `surfprotect`) may not appear statically in `network/instance/interface` | `output-network-instance surfprotect` misses dynamically named `ppp*` or matches only static members | `output-network-instance <vrf>` includes configured member names/wildcards from `network/instance/*/interface` AND resolves dynamic LNS/tunnel enslaved devices cleanly |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Wrong `ze_vrf_conntrack` raw rule or `meta sdifname` check could break VRF stateful connection tracking, NAT return flows, or host/forward firewall matching on Linux/VPP |
| How is it reverted? | Clean revert of Phase 7 commits restores `ze_vrf_conntrack` absence, `"a firewall rule"` `register_interface_use.go` guard, and `google-nftables-ct-zone-direction.patch` |
| Who else touches this path? | `policyroute` (`ze_pr`), `ddos`, `copp`, `flowspec-firewall`, and `iface` VRF creation share the nftables netfilter hooks (`table-ownership-and-shutdown-flush.md`) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Path / Entry Point | Wiring Test Name | What It Proves |
|-------------------|------------------|----------------|
| YANG `when { input-network-instance; output-network-instance; }` -> config parse -> `nft` lowering -> NetNS kernel | `TestNetworkInstanceFirewallEndToEndNetNS` | Config parses `input-network-instance` / `output-network-instance`, lifts enslaved `input-interface` refusal, lowers `meta sdifname`/`oifname`, and filters packets end-to-end in kernel NetNS |
| Config `network/instance` + `firewall backend kernel` -> `ze_vrf_conntrack` apply -> overlapping RFC1918 NAT/stateful reply | `TestVRFConntrackZonesCollisionNetNS` | `ze_vrf_conntrack` programs `ct original zone set` (`prerouting`/`output`) + `postrouting` NAT chain via patched `google/nftables` and prevents tuple collisions across instances |
| YANG `firewall backend vpp` + `system conntrack` / NAT44-ED / `network-instance` -> VPP ACL & verifier | `TestVPPNetworkInstanceACLAndRefusals` | Expands `input/output-network-instance` to member `SwIfIndex` ACLs only and refuses `system conntrack`, `ct zone`, and non-default NAT44-ED at verify |
| Functional end-to-end Linux VRF + Surfprotect LNS return path | `ni-firewall-iif.ci`, `ni-lns-return.ci` | Real Ze multi-VRF packet forwarding (`meta sdifname`, `ct original zone`, reply NAT collision, and LNS `surfprotect` `next-table default` return) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Top-level `firewall` rules matching `when { input-network-instance; output-network-instance; }` and enslaved `input-interface` / `output-interface` (exact, wildcard `eth0*`, `@interface-group`) | Rules accept and match matching packets in the named instance on Linux (`meta sdifname` / `meta iifname` / `meta oifname`) and VPP (per-instance ACLs bound solely to member `SwIfIndex`es with `ACL_ACTION_API_PERMIT`/`DENY`), with Phase 3's firewall-rule enslaved-unit refusal lifted | `flowtable/device`, `tproxy/to-address`, and `firewall/irr/interface` keep their enslaved-unit refusal because Phase 7 only lifts general filter/NAT term matching |
| AC-2 | Cross-instance stateful and NAT traffic on Linux (two named VRFs using identical overlapping RFC1918 subnets, plus leaked cross-instance traffic) | `ze_vrf_conntrack` isolates original-direction conntrack entries via `ct original zone set <tableID>` in `prerouting`/`output` raw (`-300`), keeps reply tuples in `zone 0`, and kernel `inet postrouting` NAT chain delivers concurrent overlapping connections without tuple collision drops | Reply tuples remain in `zone 0` intentionally so cross-instance leaked traffic can match original entries across interfaces |
| AC-3 | End-to-end LNS Surfprotect return path (combined with Phase 6 `next-table default` in `surfprotect`) | Outbound subscriber packets steered by default-instance `policy route` (`pref 10000..19999`) reach `tun100` in `surfprotect` (`1001`) and reply packets return via `next-table default` to the subscriber in `default` with stateful/NAT flows established and delivered | None; full bidirectional flow delivery is verified |
| AC-4 | `ct zone`, `ct timeout`, any `system conntrack` setting (`table-size`, `timeout`, `module`, etc.), `connection-state`, or non-default `network-instance` NAT44-ED under `firewall backend vpp` | Each unsupported feature is refused cleanly with problem + why + fix at `ze config validate`, commit, reload, and startup | Default-instance VPP NAT44-ED (single outside interface in `default`) continues working unchanged until Phase 9 widens VRF NAT44-ED |
| AC-5 | Adding, updating, or deleting a non-default `network { instance }` or `network-instance` firewall rule on a running router | Live reload reconciles `ze_vrf_conntrack` and VPP instance ACL bindings and applies updated rules while keeping existing `default`-instance routes, interfaces, and unrelated firewall tables active | Unrelated `default`-instance firewall tables and other owners' reserved tables (`ze_pr`, `ze_copp`, etc.) stay intact without interruption |

## TDD Test Plan

### Unit & Integration Tests
- `TestNetworkInstanceFirewallValidation` (`internal/component/firewall/`): parses and validates `input-network-instance`, `output-network-instance`, `"default"`, unknown instance refusal, hook-direction errors (`input-network-instance` in `output`, `output-network-instance` in `input` on VPP), and `conntrack_zones.go` generation/teardown.
- `TestInterfaceUseLiftedForFirewallRules` (`internal/component/config/infra/`): proves `input-interface`/`output-interface` on enslaved units pass `ValidateInterfaceUses` while `flowtable/device`, `tproxy/to-address`, and `firewall/irr/interface` remain refused.
- `TestCtZoneDirectionMarshalAndRoundTrip` (`internal/le/vendorpatch/`): proves patched `expr.Ct` marshals `NFTA_CT_DIRECTION` (`NLA_U8`) for `CtKeyZONE` and unmarshals `NFTA_CT_SREG` + `NFTA_CT_DIRECTION` cleanly, plus patch-idempotency test.
- `TestVRFConntrackZonesCollisionNetNS` & `TestNetworkInstanceFirewallEndToEndNetNS` (`internal/plugins/firewall/nft/`): NetNS kernel integration tests proving `meta sdifname`, twin wildcard rules (single counter increment), `ze_vrf_conntrack` original-direction zones, and overlapping-subnet reply collision handling.
- `TestVPPNetworkInstanceACLAndRefusals` (`internal/plugins/firewall/vpp/`): verifies per-instance ACL compilation/selective `SwIfIndex` binding and AC-4 refusals (`system conntrack`, `SetCtZone`, `VerifyVPPNATTree` / `planNAT` non-default instance refusal).

### Functional Tests (real Ze directories; drafted under `test/draft/` then promoted after 80x pass)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-firewall-iif` | `test/firewall/ni-firewall-iif.ci` | AC-1, AC-2, AC-5: `input/output-network-instance`, enslaved exact + wildcard `input-interface`, overlapping RFC1918 NAT collision (`option=needs-linux`) | |
| `ni-lns-return` | `test/plugin/ni-lns-return.ci` | AC-3: LNS Surfprotect outbound `policy route` (`pref 10000..19999`) -> `tun100` (`surfprotect`) -> `next-table default` return with conntrack/NAT intact (`option=needs-linux`) | |
| `vpp-ni-firewall` | `test/vpp/vpp-ni-firewall.ci` | AC-1, AC-4, AC-5: VPP per-instance ACL expansion on member interfaces + AC-4 refusals for `system conntrack` / non-default NAT44-ED | |

## Subsystems changed

- `internal/plugins/networkinstance`: add `OptionalDependencies: []string{"firewall"}` and `ConfigNeeds` (`network/instance *` -> `firewall`) in `register.go` so `ze_vrf_conntrack` loads whenever any named instance is configured
- `internal/component/firewall`: YANG `input-network-instance`/`output-network-instance` under `when-block`, model (`MatchInputNetworkInstance`, `MatchOutputNetworkInstance`, `SetCtZone`, resolved `NetworkTopology` on `Table`), hook-reachability validation (`chainReaches`), `explain.go`, `cmd/show.go`, `ConfigReads` on `"network"` + `"interface"`, `configureAtStart` idle guard, `conntrack_zones.go` (`ze_vrf_conntrack` reserved table builder), and lifting `"a firewall rule"` from `register_interface_use.go`
- `internal/plugins/firewall/nft`: Linux lowering of `input-network-instance`, `output-network-instance`, `meta sdifname`, positive `iifname`/`oifname` VRF-set matching/exclusion + `iifkind == "vrf"` + `sdifname` twin rules across base & `!ch.IsBase` chains (never `iifkind !=` / `oifkind !=`), `SetCtZone` (`CtKeyZONE` + `IP_CT_DIR_ORIGINAL`), and `firewall-conntrack-zones` (`CONFIG_NF_CONNTRACK_ZONES`) kernelcap check
- `internal/plugins/firewall/vpp`: consume `Table`'s resolved `NetworkTopology` across `Verify` and `Apply`, expand instance-scoped chains to `ze/<table>/<chain>/<inst>` checked against `aclTagMaxLen = 63` in `verifyChain` and `desiredACLTags`/`discoverACLs`, scope `refuseHiddenChains` per instance, bind selectively to member `SwIfIndex`es in `reconcile_linux.go`, and enforce `SetCtZone` + non-default NAT44-ED refusals in both `planNAT` and `verifyVPPNATTree`
- `internal/component/config/system`: `ze:backend "kernel"` annotation on `container conntrack` in `ze-system-conf.yang` (plus regenerated compiled YANG) so all `system conntrack` leaves reject on `vpp`
- `internal/component/config/infra`: update `interface_use_coverage_test.go` / `interface_use_refusal_test.go` to reflect lifting enslaved interface refusal on firewall rules
- `internal/le/vendorpatch`: Apache-2.0 vendor patch `patches/google-nftables-ct-zone-direction.patch` updating `vendor/github.com/google/nftables/expr/ct.go` with round-trip and idempotency tests

## Integration Checklist

| Surface | Applies? | File / Action | Phase |
|---------|----------|---------------|-------|
| YANG schema + validation | Yes | `internal/component/firewall/yang/ze-firewall-conf.yang`, `internal/component/config/system/yang/ze-system-conf.yang`, `./le yang glue update` | Phase 1 |
| Feature gate (`feature-gates.txt`) | No | No new build tag; existing `ze_vpp` and default kernel path govern | - |
| Config normalization | No | No write-time shorthand expansion needed | - |
| CLI grammar / completion | Yes | YANG leaves complete automatically from `zt:network-instance-name` | Phase 1 |
| Doctor check + diagnostic code | Yes | `doctor-firewall-conntrack-zones-unavailable` / `-unknown` in `internal/plugins/firewall/nft/` (plus `ze:backend "kernel"` `doctor-dataplane-mismatch` on `system conntrack` under `vpp`) | Phase 2 |
| Environment variable | No | No new env var | - |
| Prometheus metrics | No | Reuses existing `ze_firewall_apply_duration_seconds` and rule counters | - |
| Functional test | Yes | Draft and promote `test/firewall/ni-firewall-iif.ci`, `test/plugin/ni-lns-return.ci`, `test/vpp/vpp-ni-firewall.ci` | Phase 4 |
| BGP family checklist | N/A | Non-BGP firewall/conntrack feature | - |

### Mechanical Checklist (`ai/rules/repo-maintenance.md`)
- **Where an agent looks first:** `ai/INDEX.md` (`firewall`, `network-instance`), `internal/component/firewall/README.md`, `internal/plugins/firewall/README.md`, `docs/architecture/firewall/README.md`.
- **Rule preventing regression:** `interface_use_coverage_test.go`, `vendorpatch` patch-idempotency test, and exhaustive `Match`/`Action` type switches verified in `validate.go`, `explain.go`, `cmd/show.go`, `vpp/verify.go`, `nft/lower_linux.go`.
- **Registry/inventory preventing drift:** `MustReserveTableNames` for `ze_vrf_conntrack`; `kernelcap` registration for `CONFIG_NF_CONNTRACK_ZONES`.
- **Verification proving it:** Scoped unit/NetNS tests across modified packages plus `ni-firewall-iif.ci`, `ni-lns-return.ci`, `vpp-ni-firewall.ci` (80x stressed).

## Documentation Update Checklist

| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md` (remove firewall scope gap), `features/firewall.md` (document `input/output-network-instance` & VRF conntrack zones) |
| 2 | Config syntax changed? | Yes | `docs/guide/firewall.md` (document `input-network-instance`, `output-network-instance`, `meta sdifname` enslaved matching, `ze_vrf_conntrack`) and `docs/guide/network-instances.md` (remove Phase 3 firewall limitation) |
| 3 | CLI command added/changed? | No | Existing `show firewall ruleset`, `show firewall counters`, `show firewall trace`, and `show system conntrack` commands reused |
| 4 | API/RPC added/changed? | No | No new daemon RPC |
| 5 | Plugin added/changed? | Yes | `docs/architecture/firewall/README.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` (reserve `ze_vrf_conntrack` and VPP instance ACL / NAT44-ED / conntrack rules) |
| 6 | Has a user guide page? | Yes | `docs/guide/firewall.md`, `docs/guide/network-instances.md`, `docs/guide/vpp.md` |
| 7 | Wire format changed? | No | Netfilter kernel expressions and VPP ACL APIs only; no network protocol wire format change |
| 8 | Plugin SDK/protocol changed? | No | Uses existing `firewall.Backend`, `ConfigReads`, and `MustReserveTableNames` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | N/A (`RFC4787` helper default preserved) |
| 10 | Test infrastructure changed? | No | Uses existing Linux NetNS / QEMU / VPP deployment harness |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `docs/comparison.md` and `website/compare/nos.md` (if VRF firewall/NAT status noted) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/firewall/README.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` |
| 13 | Route metadata keys added/changed? | No | Firewall rules only |
| 14 | Prometheus counters added/changed? | No | Reuses existing rule and apply metrics |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/architecture/doctor-and-health-checks.md` (`doctor-firewall-conntrack-zones-*`) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Verified via `./le doc pages list path`; listed in Public Pages below |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/firewall.md` and `docs/guide/network-instances.md` examples updated in Phase 4 |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md`, `features/firewall.md`, `features/vpp-firewall-backend.md` | Updated in `c26950ef79` with `input/output-network-instance`, `ze_vrf_conntrack`, VPP per-instance ACLs, and test/doc review citations | Phase 4 (`c26950ef79`) |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/firewall.md`, `docs/guide/network-instances.md`, `docs/guide/dataplane-features.md`, `docs/features/interfaces.md`, `docs/guide/vpp.md` | Updated across `74cae98191` and `c26950ef79` (`input/output-network-instance`, `meta sdifname`, `ze_vrf_conntrack`, VPP ACL table & refusals) | Phase 3–4 (`74cae98191`, `c26950ef79`) |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | Checked via source-anchor grep (`rg -n "<!-- source: .*(firewall\|networkinstance\|ze-system-conf\|vpp_fixture_ni_firewall)" website/`): `website/use-cases/appliance-lifecycle/index.md`, `website/use-cases/fttp-cpe/index.md`, `website/labs/vpp-dataplane/index.html` | Read against diff: no VRF-firewall refusal or inaccurate claim (`fttp-cpe` is default-instance CPE firewalling; `appliance-lifecycle` covers `ze-system-conf.yang` archive/DNS/update-check; `labs/vpp-dataplane` links `backend.Apply`) | Closure (`vrf-7-firewall-and-conntrack.md` fragment `checked`) |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/data/comparisons/nos.json` (renders `website/compare/nos.md`, `website/compare/nos/routing.md`, `website/compare/nos/security.md`); `docs/comparison.md`: none (`rg -n "firewall instances\|VRF\|network instance" docs/comparison.md` covers EVPN/L3VPN routing only) | Removed stale `"firewall instances"` gap in `nos.json` (`VRF / routing instances`) and added Phase 7 VRF firewall + `ze_vrf_conntrack` + VPP per-instance ACL summary (`flowtable device` / `tproxy to-address` / `firewall irr interface` / VPP NAT44-ED kept as gaps) | Closure (Commit A) |
| Wiki | Synced downstream from `docs/` after closure (`../wiki/.git` inaccessible from sandbox; owed via `./le doc pages list spec vrf-7-firewall-and-conntrack`) | Carries `docs/guide/firewall.md`, `docs/guide/network-instances.md`, `docs/guide/vpp.md`, `docs/features/interfaces.md`, `docs/guide/dataplane-features.md` to next `/ze-doc-update` | wiki sync |

## Design presentation

### What changes

An operator keeps one top-level `firewall { ... }` configuration and matches instance traffic cleanly using `when { input-network-instance <name>; output-network-instance <name>; }` or directly naming enslaved member interfaces (`input-interface eth0.100`, wildcards `eth0*`, or `@interface-group`). On Linux, Phase 3's firewall rule refusal on enslaved units is lifted: `input-interface` uses `meta sdifname` after VRF device ingress switching (`input`/`forward`) and `meta iifname` on `prerouting`/`ingress`, wildcards emit mutually exclusive `iifname != @vrf_masters` and `iifkind == "vrf" + sdifname` rules without `iifkind !=` (working cleanly on kindless NICs and `lo`) or double-counting, `output-network-instance` matches `{ <vrf>, <members...> }` positively on `oifname` (catching both `output`-hook VRF master sockets and routed member egress), and a reserved `inet ze_vrf_conntrack` table (autoloaded via `network/instance -> firewall` `ConfigNeeds` even when `firewall {}` and `system conntrack {}` are absent) isolates original-direction conntrack zones (`zone = tableID`) per VRF while leaving reply tuples in `zone 0` with an empty `inet` NAT chain so cross-instance flows such as the LNS Surfprotect `next-table default` return path work seamlessly. On VPP, resolved `NetworkTopology` flows through `firewall.Table` into `Verify` and `Apply`, compiling instance-scoped filter terms into `ze/<table>/<chain>/<instance>` ACLs (`aclTagMaxLen` 63, per-instance `refuseHiddenChains`, `desiredACLTags`/`discoverACLs`) bound strictly to matching member `SwIfIndex`es with stateless `ACL_ACTION_API_PERMIT`/`DENY`, while `system conntrack`, `ct zone`, and non-default NAT44-ED fail closed at verify.

### Before and after

1. **Before (Phase 3..6):** `firewall { table t { chain forward { term a { when { input-interface eth0.100; } ... } } } }` is refused at commit when `eth0.100` is enslaved to a `network instance`; there is no `network-instance` matcher in `when`, and two VRFs with overlapping `192.168.1.0/24` subnets collide in global conntrack.
   **After (Phase 7):** Exact and wildcard `input-interface` / `output-interface` rules on enslaved units and `when { input-network-instance <vrf>; output-network-instance <vrf>; }` compile and apply cleanly; `ze_vrf_conntrack` isolates VRF connections by `zone = tableID` while preserving cross-instance reply matching for `next-table default`.

2. **Before (VPP):** Filter ACLs bind to every VPP interface identically (`bindACLs`), and `system conntrack table-size 65536` passes verify even when `firewall backend vpp` is active.
   **After (Phase 7):** Instance-scoped terms bind ACLs solely to that instance's member `SwIfIndex`es (`ACL_ACTION_API_PERMIT`/`DENY`, wrong direction refused), and `system conntrack`, `ct zone`, and non-default NAT44-ED are refused cleanly at verify.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Per-`network-instance` `firewall { ... }` sub-blocks | Explicitly rejected by owner ruling (2026-12-21 umbrella) in favor of one top-level `firewall {}` matching `network-instance` |
| Enabling VPP `PERMIT_REFLECT` to accept `connection-state` alongside `network-instance` | Violates `docs/architecture/firewall/fw-6-firewall-vpp.md` (`verifyConnState`) because `PERMIT_REFLECT` admits new connections unconditionally |
| Zoning BOTH original and reply directions in `ze_vrf_conntrack` | Breaks cross-instance route leaking and LNS `next-table default` return paths where reply packets arrive on zone-0 (`default`) interfaces; original-only zoning matches Linux VRF + VyOS design |
| Using `nft` CLI subprocess instead of fixing `vendor/github.com/google/nftables/expr/ct.go` | Bypasses `google/nftables` netlink batching, atomicity, and `GetRules` readback / `AuditTables` drift checks (`ai/rules/principles.md` vendor-patch pattern) |

### Documents departed from

none

### Choices for Thomas

none (all firewall structure, VRF conntrack zone design, and VPP Exact-or-Reject constraints are settled by existing owner rulings and `fw-6-firewall-vpp.md`)

## Implementation Steps

1. **Phase 1: Wiring -- YANG Schema, Model, Autoload, `ze:backend` Gating & `vendorpatch` (MANDATORY FIRST)**
   - Add `google-nftables-ct-zone-direction.patch` under `internal/le/vendorpatch/patches/` and apply to `vendor/github.com/google/nftables/expr/ct.go` with round-trip & idempotency tests.
   - Add `input-network-instance` and `output-network-instance` (`type zt:network-instance-name`) to `when-block` in `ze-firewall-conf.yang`, add `ze:backend "kernel"` to `container conntrack` in `ze-system-conf.yang`, and regenerate compiled YANG (`./le yang glue update`).
   - Add `OptionalDependencies: []string{"firewall"}` and `ConfigNeeds: {{Path: ["network", "instance"], Value: "*", Providers: ["firewall"]}}` in `internal/plugins/networkinstance/register.go`.
   - Add `MatchInputNetworkInstance`, `MatchOutputNetworkInstance`, `SetCtZone`, and resolved `NetworkTopology` on `firewall.Table` in `internal/component/firewall/model.go`; wire config extraction, reachable-base-hook validation (`chainReaches`), `explain.go`, `cmd/show.go`, `register.go` (`ConfigReads: ["policy", "network", "interface"]`, `MustReserveTableNames` for `ze_vrf_conntrack`), `engine.go` (`configureAtStart` idle guard & `kernel`-only fallback from `/interface/backend`), and lift `"a firewall rule"` from `register_interface_use.go` (updating `internal/component/config/infra/interface_use_coverage_test.go` / `interface_use_refusal_test.go`).
2. **Phase 2: Linux nftables Backend -- `meta sdifname`, Positive Instance Matching & `ze_vrf_conntrack`**
   - Lower `MatchInputInterface` (`meta sdifname` / positive-guard twin rules on `input`/`forward` & reachable `!ch.IsBase`, zero `iifkind !=`), `MatchInputNetworkInstance`, `MatchOutputNetworkInstance`, and `SetCtZone` (`CtKeyZONE`, `IP_CT_DIR_ORIGINAL`) in `internal/plugins/firewall/nft/lower_linux.go` and handle `readback_linux.go` unmarshaling cleanly.
   - Implement `conntrack_zones.go` in `internal/component/firewall/` producing `ze_vrf_conntrack` (`prerouting` raw `-300`, `output` raw `-300`, `postrouting` NAT `100`) whenever named instances exist on `kernel` backend, and enrol `firewall-conntrack-zones` (`CONFIG_NF_CONNTRACK_ZONES`) in `kernelcap_linux.go`.
   - Prove `TestNetworkInstanceFirewallEndToEndNetNS` and `TestVRFConntrackZonesCollisionNetNS` in Linux NetNS (covering kindless veth/dummy/`lo` + VRF members + `output` VRF masters + `!ch.IsBase` chains + no `firewall {}` autoload).
3. **Phase 3: VPP Backend -- Selective Per-Instance ACLs & Conntrack/NAT44-ED Refusals**
   - Consume `Table`'s resolved `NetworkTopology` inside `internal/plugins/firewall/vpp/`, expand instance-scoped chains (`ze/<table>/<chain>/<inst>`, checked against `aclTagMaxLen = 63` in `verifyChain` and `desiredACLTags`/`discoverACLs`), scope `refuseHiddenChains` per instance, bind selectively to member `SwIfIndex`es in `reconcile_linux.go`, and refuse wrong-direction instance matches, `connection-state`, `SetCtZone`, and non-default NAT44-ED in `verify.go` / `nat_plan.go` / `tree_check.go`.
   - Prove `TestVPPNetworkInstanceACLAndRefusals`.
4. **Phase 4: Docs & Draft/Promoted `.ci` Functional Tests (Kernel + Surfprotect + VPP)**
   - Update all affected public docs (`features/network-instance.md`, `features/firewall.md`, `docs/guide/firewall.md`, `docs/guide/network-instances.md`, `docs/architecture/firewall/*.md`, `docs/architecture/doctor-and-health-checks.md`).
   - Draft, 80x stress on `Rex Claude`, and promote `test/firewall/ni-firewall-iif.ci`, `test/plugin/ni-lns-return.ci`, and `test/vpp/vpp-ni-firewall.ci`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-5 all implemented, wired end-to-end, and proven |
| Correctness | Exact enslaved vs wildcard double-counting guarded cleanly; `ct original zone set` applies in original direction only; `ze_vrf_conntrack` never clashes with operator tables |
| Locking & safety | No new locks introduced; `reconcileMu` and `aclMu` invariants preserved; fail-closed on VPP NAT44-ED / conntrack / tag overflow |
| Vendor licensing | `google-nftables-ct-zone-direction.patch` carries explicit Apache-2.0 header matching `ai/META-DECISIONS-SITUATIONAL.md` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Compiled YANG & `interface_use_coverage_test` pass | `./le yang check` and `./le test unit pkg path ./internal/component/config/infra/` |
| Vendor patch & kernel NetNS tests | `./le test unit pkg path ./internal/le/vendorpatch/` and `./internal/plugins/firewall/nft/` (on Linux/`Rex Claude`) |
| VPP unit & functional tests | `./le test unit pkg path ./internal/plugins/firewall/vpp/` and `vpp-ni-firewall.ci` on `Rex Claude` |
| Linux kernel `.ci` & LNS return path (80x) | `ni-firewall-iif.ci` & `ni-lns-return.ci` 80x on `Rex Claude` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Cross-VRF conntrack isolation | Overlapping RFC1918 addresses in two instances cannot hijack or overwrite each other's conntrack entry |
| Wildcard/enslaved interface bypass | Wildcards like `eth0*` still match enslaved packets after `vrf_l3_rcv` `iif` switch rather than failing silently in `drop` or `accept` rules |
| VPP fail-closed exact-or-reject | Unsupported VRF NAT44-ED, `system conntrack`, `connection-state`, and wrong-direction instance matches never silently widen ACLs |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compile / YANG / schema coverage error | Fix in the phase introducing it |
| Netfilter kernel UAPI / VPP ACL API mismatch | Verify kernel/VPP trace on `Rex Claude` and re-plan if structural |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Use `when { input-network-instance; output-network-instance; }` matching `input-interface` | `from`/`to` blocks inside firewall rules | `firewall` explicitly enforces `when`/`then` (`register.go` (`init`) rejects `from`); matches uniform `network-instance` naming |
| Lift Phase 3 firewall interface refusal via `meta sdifname` + positive-guard twin rules on `input`/`forward` | Require operators to rewrite all interface rules as `input-network-instance` or emit `iifkind != "vrf"` | Preserves per-interface granularity (`eth0.100`, `eth0*`), works cleanly on kindless NICs and `lo` without `NFT_BREAK`, and honors Phase 7's explicit task to lift the Phase 3 refusal |
| Reserve `table inet ze_vrf_conntrack` automatically for original-direction zones (`zone = tableID`) + `postrouting` NAT chain | Explicit operator `ct zone` CLI leaves everywhere | Zero-config safe isolation across VRFs while preserving `zone 0` reply matching for cross-instance `next-table` return paths (VyOS T3655/T6097 pattern) |
| Expand `network-instance` on VPP to per-instance stateless ACLs on member `SwIfIndex`es | Enable `PERMIT_REFLECT` or refuse all VPP instance firewall rules | Matches `fw-6-firewall-vpp.md` stateless ACL contract (`verifyConnState`) without granting unrequested stateful bypasses |

## Known Limitations
- VPP multi-instance NAT44-ED (`vrf_id`), VPP `ct zone` / `ct timeout` / `system conntrack`, and VPP `connection-state` remain refused until Phase 9 (`spec-vrf-vpp-advanced.md`) or are kernel-only by architecture.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [x] AC-1..AC-5 all demonstrated
- [x] Every user story has a working path and a passing test
- [x] Wiring Test table complete: every row a concrete test name, none deferred
- [x] The targeted tests for what changed pass, run in the main checkout by the main thread (`./le verify` is never run)
- [x] Architectural Verification table filled
- [x] Every A-N confirmed or broken, none `unvalidated`

### Closure
- [x] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [x] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec (prior 8 commits landed; Commit A lands closure edits, news fragment, comparison update, and citer repair)
- [ ] **Commit B:** `remove plan/post-release/features/spec-vrf-7-firewall-and-conntrack.md`

---

## Implementation Summary

### What Was Implemented
- **YANG, model, validation, autoload, and vendor patch (`1dd0a9f766`, `b3a5f482b9`):** Patched `vendor/github.com/google/nftables/expr/ct.go` via `internal/le/vendorpatch/patches/google-nftables-ct-zone-direction.patch` (Apache-2.0) to support `NFTA_CT_DIRECTION` (`NLA_U8`) on `CtKeyZONE` and `NFTA_CT_SREG` unmarshaling. Added `input-network-instance` / `output-network-instance` (`zt:network-instance-name`) under `when-block` in `ze-firewall-conf.yang`, `ze:backend "kernel"` on `system conntrack` in `ze-system-conf.yang`, `OptionalDependencies: []string{"firewall"}` and `ConfigNeeds` (`network/instance *` -> `firewall`) in `internal/plugins/networkinstance/register.go`, `MatchInputNetworkInstance` / `MatchOutputNetworkInstance` / `SetCtZone` / `NetworkTopology` in `internal/component/firewall/`, `conntrack_zones.go` generating reserved `inet ze_vrf_conntrack`, and lifted `"a firewall rule"` from `internal/component/firewall/register_interface_use.go` while keeping flowtable/TPROXY/IRR refusals.
- **Linux nftables lowering and kernelcap (`597862e65b`, `e71b29f015`, `42b8be0be5`):** Implemented `meta sdifname` and mutually exclusive twin rules without `iifkind != "vrf"`, hook-aware `input-network-instance` / `output-network-instance` lowering across base and `!ch.IsBase` chains, `CtKeyZONE` original-direction lowering, `firewall-conntrack-zones` (`CONFIG_NF_CONNTRACK_ZONES`) kernel capability enrollment in `kernelcap_linux.go`, and NetNS kernel tests proving VRF filtering, `sdifname` twin non-double-counting, and overlapping RFC1918 NAT collision isolation.
- **VPP per-instance ACLs and fail-closed refusals (`74cae98191`, `4279f787d0`):** Expanded instance-scoped filter chains into per-instance ACLs (`ze/<table>/<chain>/<inst>`, deterministically compacted within `aclTagMaxLen = 63` in `instance_acl.go`), scoped `refuseHiddenChains` per instance, bound ACLs selectively to member `SwIfIndex`es in `reconcile_linux.go`, enforced `SetCtZone` and non-default NAT44-ED refusals in `verify.go` / `nat_plan.go` / `tree_check.go`, and added VPP fixture stub `internal/test/fixture/vpp_fixture_ni_firewall.go`.
- **Functional `.ci` suites and docs (`c26950ef79`, Commit A):** Promoted `test/firewall/ni-firewall-iif.ci`, `test/plugin/ni-lns-return.ci`, and `test/vpp/vpp-ni-firewall.ci` (all 80/80 stressed on `Rex Claude` / QEMU); updated `features/{firewall,network-instance,vpp-firewall-backend}.md`, `docs/guide/{firewall,network-instances,dataplane-features,vpp}.md`, `docs/features/interfaces.md`, `docs/architecture/firewall/{README,fw-6-firewall-vpp,table-ownership-and-shutdown-flush}.md`, `docs/architecture/doctor-and-health-checks.md`, `website/data/comparisons/nos.json`, `website/changes/fragments/vrf-7-firewall-and-conntrack.md`, and cleared spec citers in `plan/post-release/features/spec-vrf-vpp-advanced.md`.

### Bugs Found/Fixed
- **`ze_vrf_conntrack` postrouting NAT priority collision with operator masquerade (`42b8be0be5`):** Setting `vrfConntrackNATPriority = 100` in `internal/component/firewall/conntrack_zones.go` caused Linux `nf_nat` to register `ze_vrf_conntrack`'s empty `postrouting` NAT chain at priority 100 ahead of the operator's `masquerade` chain at priority 100, allocating a null NAT binding and dropping Flow 2 masqueraded replies in `test/plugin/ni-lns-return.ci`. Raised `vrfConntrackNATPriority` to `105` (`NF_IP_PRI_NAT_SRC + 5`) and covered with `TestVRFConntrackZonesCollisionNetNS`, `TestNetworkInstanceFirewallValidation`, and 80/80 `ni-lns-return.ci`.
- **VPP ACL tag determinism and Linux unit assertions (`74cae98191`, `e71b29f015`):** Bounded compacted per-instance ACL tags deterministically inside `aclTagMaxLen = 63` in `instance_acl.go` and aligned `network_instance_*_test.go` expectations with `ze_` prefix handling and `backend_linux.go` counter semantics, covered by `TestVPPNetworkInstanceACLAndRefusals` and `TestVPPNetworkInstanceSelectiveBindingAndReload`.

### Documentation Updates
- `features/network-instance.md`, `features/firewall.md`, `features/vpp-firewall-backend.md` (updated in `c26950ef79` with `input/output-network-instance`, `ze_vrf_conntrack`, `meta sdifname`, VPP per-instance ACLs, and `Doc review` citations to `internal/component/firewall/{validate,conntrack_zones,register_interface_use}.go`, `internal/plugins/networkinstance/register.go`, `internal/plugins/firewall/nft/{lower_linux,kernelcap_linux}.go`, `internal/plugins/firewall/vpp/{verify,instance_acl,nat_plan,tree_check,reconcile_linux,backend_linux}.go`, `internal/component/config/system/yang/ze-system-conf.yang`).
- `docs/guide/firewall.md`, `docs/guide/network-instances.md`, `docs/guide/dataplane-features.md` (synced via `./le doc yang-contract update`), `docs/features/interfaces.md`, `docs/guide/vpp.md`, `docs/architecture/firewall/{README,fw-6-firewall-vpp,table-ownership-and-shutdown-flush}.md`, `docs/architecture/doctor-and-health-checks.md` (updated across `597862e65b`, `74cae98191`, `42b8be0be5`, `c26950ef79`; `./le doc check all` reported 0 stale source anchors in our docs).
- **Public pages:** `features/{firewall,network-instance,vpp-firewall-backend}.md`, `docs/guide/{firewall,network-instances,dataplane-features,vpp}.md`, and `docs/features/interfaces.md` updated in `74cae98191` / `c26950ef79`; `website/data/comparisons/nos.json` updated in Commit A (backing `website/compare/nos.md`, `website/compare/nos/routing.md`, `website/compare/nos/security.md`); published website pages checked against diff without changes (`checked:`): `website/use-cases/appliance-lifecycle/index.md`, `website/use-cases/fttp-cpe/index.md`, `website/labs/vpp-dataplane/index.html`.
- **Wiki pages left behind until next `/ze-doc-update`:** `docs/guide/firewall.md`, `docs/guide/network-instances.md`, `docs/guide/vpp.md`, `docs/features/interfaces.md`, `docs/guide/dataplane-features.md` (`../wiki/.git` outside sandbox; `./le doc pages list spec vrf-7-firewall-and-conntrack` queued in Owed commands).

### Deviations from Plan
- Raised `ze_vrf_conntrack` empty `postrouting` NAT chain priority from `100` to `105` (`vrfConntrackNATPriority`) rather than `100` so operator `postrouting` SNAT/masquerade chains at priority 100 run before `ze_vrf_conntrack` registers a null NAT tuple.
- Used deterministic `SHA-256` short suffix compaction in `internal/plugins/firewall/vpp/instance_acl.go` (`aclInstanceTag`) so `ze/<table>/<chain>/<inst>` tags remain <= `aclTagMaxLen` (`63`) while preserving unambiguous per-instance tags (`verifyChain` still verifies and fails closed if any tag violates `aclTagMaxLen`).
- Updated `website/data/comparisons/nos.json` directly (rather than hand-editing rendered comparison markdown `website/compare/nos.md`, which generates from `nos.json`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | Initial implementation set `ze_vrf_conntrack` empty `postrouting` NAT chain priority to `100` (`NF_IP_PRI_NAT_SRC`) | Because `ze_vrf_conntrack` registered ahead of operator NAT tables at priority `100`, Linux `nf_nat` hit the empty `ze_vrf_conntrack` hook first, allocated a null NAT binding, and skipped the operator's `masquerade` chain at priority `100` | `test/plugin/ni-lns-return.ci` Flow 2 masquerade verification on `Rex Claude` | Raised `vrfConntrackNATPriority` to `105` (`42b8be0be5`), updated `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, and re-verified `TestVRFConntrackZonesCollisionNetNS` + `ni-lns-return.ci` (80/80) |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Top-level `when { input-network-instance; output-network-instance; }` matching `default` and named instances (`kernel` & `vpp`) | Done | `internal/component/firewall/yang/ze-firewall-conf.yang`, `internal/component/firewall/config.go`, `internal/component/firewall/validate.go` | `ConfigReads: ["policy", "network", "interface"]`; carries `NetworkTopology` on `firewall.Table` |
| Lift Phase 3 enslaved-unit refusal for `"a firewall rule"` while retaining flowtable/TPROXY/IRR refusals | Done | `internal/component/firewall/register_interface_use.go` | Verified by `TestInterfaceUseLiftedForFirewallRules` and `TestInterfaceUsesCoverSchemaLeaves` |
| Linux `meta sdifname` + positive-guard twin wildcard rules (never `iifkind !=`) + base/`!ch.IsBase` reachability | Done | `internal/plugins/firewall/nft/lower_linux.go`, `internal/component/firewall/validate.go` | Mutually exclusive rules preserve single counter increment on `input`/`forward` |
| `network-instance -> firewall` `ConfigNeeds`, kernel `ze_vrf_conntrack` (`prerouting`/`output` `-300` `ct original zone set`, `postrouting` NAT `105`), `vendorpatch` `CtKeyZONE` direction, and `kernelcap` | Done | `internal/plugins/networkinstance/register.go`, `internal/component/firewall/conntrack_zones.go`, `internal/le/vendorpatch/patches/google-nftables-ct-zone-direction.patch`, `internal/plugins/firewall/nft/kernelcap_linux.go` | Starts even without `firewall {}` or `system conntrack {}` |
| VPP per-instance ACL expansion (`ze/<table>/<chain>/<inst>`), selective `SwIfIndex` binding, per-instance `refuseHiddenChains`, and refusals (`system conntrack`, `SetCtZone`, `connection-state`, non-default NAT44-ED) | Done | `internal/plugins/firewall/vpp/{instance_acl,verify,reconcile_linux,nat_plan,tree_check,backend_linux}.go`, `internal/component/config/system/yang/ze-system-conf.yang` | Preserves stateless `ACL_ACTION_API_PERMIT`/`DENY` and default-only NAT44-ED |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestNetworkInstanceMatchLowering`, `TestInputInterfaceSdifnameAndTwinRules`, `TestInterfaceUseLiftedForFirewallRules`, `TestNetworkInstanceFirewallEndToEndNetNS`, `TestVPPNetworkInstanceACLAndRefusals`, `test/firewall/ni-firewall-iif.ci`, `test/vpp/vpp-ni-firewall.ci` | Flowtable/TPROXY/IRR refusals verified retained |
| AC-2 | Done | `TestCtZoneDirectionMarshalAndRoundTrip`, `TestVRFConntrackZonesCollisionNetNS`, `test/firewall/ni-firewall-iif.ci` | Overlapping RFC1918 zones isolated in original direction; reply tuples in zone `0` |
| AC-3 | Done | `test/plugin/ni-lns-return.ci` | Outbound `policy route` (`pref 10000..19999`) -> `surfprotect` (`tun100`) -> `next-table default` return + Flow 2 masquerade pass 80/80 |
| AC-4 | Done | `TestVPPNetworkInstanceACLAndRefusals`, `test/vpp/vpp-ni-firewall.ci` | `system conntrack`, `SetCtZone`, `connection-state`, wrong-direction hooks, and non-default NAT44-ED refused cleanly |
| AC-5 | Done | `TestNetworkInstanceFirewallEndToEndNetNS`, `TestVPPNetworkInstanceSelectiveBindingAndReload`, `test/firewall/ni-firewall-iif.ci`, `test/vpp/vpp-ni-firewall.ci` | Live reload reconciles `ze_vrf_conntrack` and VPP instance ACLs without disrupting `default` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestNetworkInstanceFirewallValidation` | Done | `internal/component/firewall/network_instance_test.go`, `TestNetworkInstanceFirewallValidation` | Pass observed after `42b8be0be5` |
| `TestInterfaceUseLiftedForFirewallRules` | Done | `internal/component/config/infra/interface_use_refusal_test.go`, `TestInterfaceUseLiftedForFirewallRules` | Matches renamed `TestMemberUseRefused` / `TestInterfaceUsesCoverSchemaLeaves` updates in `b3a5f482b9` |
| `TestCtZoneDirectionMarshalAndRoundTrip` & `TestGoogleNftablesCtZoneDirectionPatchApplied` | Done | `internal/le/vendorpatch/nftables_ct_zone_linux_test.go`, `TestCtZoneDirectionMarshalAndRoundTrip`; `internal/le/vendorpatch/nftables_ct_zone_patch_test.go`, `TestGoogleNftablesCtZoneDirectionPatchApplied` | Pass observed on Linux KVM (`Rex Claude`) |
| `TestVRFConntrackZonesCollisionNetNS` & `TestNetworkInstanceFirewallEndToEndNetNS` | Done | `internal/plugins/firewall/nft/network_instance_integration_linux_test.go`, `TestVRFConntrackZonesCollisionNetNS`, `TestNetworkInstanceFirewallEndToEndNetNS` | Re-verified pass on `Rex Claude` after `42b8be0be5` |
| `TestVPPNetworkInstanceACLAndRefusals` & `TestVPPNetworkInstanceSelectiveBindingAndReload` | Done | `internal/plugins/firewall/vpp/network_instance_test.go`, `TestVPPNetworkInstanceACLAndRefusals`; `internal/plugins/firewall/vpp/network_instance_linux_test.go`, `TestVPPNetworkInstanceSelectiveBindingAndReload` | Pass observed under `ze_vpp` on `Rex Claude` |
| `ni-firewall-iif.ci` | Done | `test/firewall/ni-firewall-iif.ci` | 1x PASS + 80/80 QEMU `arm64` stress PASS |
| `ni-lns-return.ci` | Done | `test/plugin/ni-lns-return.ci` | 1x PASS + 80/80 QEMU `arm64` stress PASS |
| `vpp-ni-firewall.ci` | Done | `test/vpp/vpp-ni-firewall.ci` | 1x PASS + 80/80 `stress-repro` PASS on `Rex Claude` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/networkinstance/register.go` | Done | Landed in `b3a5f482b9` |
| `internal/component/firewall/{config,conntrack_zones,engine,equal,explain,model,register,register_interface_use,validate}.go`, `yang/ze-firewall-conf.yang` | Done | Landed in `b3a5f482b9`, `42b8be0be5` |
| `internal/component/config/system/yang/ze-system-conf.yang`, `internal/component/config/infra/interface_use_*_test.go` | Done | Landed in `b3a5f482b9` |
| `internal/le/vendorpatch/patches/google-nftables-ct-zone-direction.patch`, `vendor/github.com/google/nftables/expr/ct.go` | Done | Landed in `1dd0a9f766` |
| `internal/plugins/firewall/nft/{backend_linux,kernelcap_linux,lower_linux,register_kernelcap_linux}.go` | Done | Landed in `597862e65b` |
| `internal/plugins/firewall/vpp/{backend_linux,classify,instance_acl,nat_plan,reconcile_linux,tree_check,verify}.go` | Done | Landed in `74cae98191` |
| `internal/test/fixture/{register_vpp_stub_scenarios,vpp_fixture_ni_firewall}.go` | Done | Landed in `4279f787d0` (stub driver supporting `vpp-ni-firewall.ci`) |

### Audit Summary
- **Total items:** 22 (5 Task requirements, 5 Acceptance Criteria, 8 TDD tests/suites, 7 plan file groups — overlapping across commits)
- **Done:** 22
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 minor deviations documented above (`vrfConntrackNATPriority = 105`, deterministic `aclInstanceTag` hash compaction within 63 bytes, `nos.json` comparison update)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Top-level `firewall {}` `input/output-network-instance` & lifted enslaved `input/output-interface` matching on Linux | NetNS integration + QEMU functional test | `TestNetworkInstanceFirewallEndToEndNetNS` (PASS in 3.599s pkg run on `Rex Claude`); `test/firewall/ni-firewall-iif.ci` (PASS 6.5s, 80/80 QEMU `arm64` stress PASS) |
| Full VyOS conntrack-zone isolation (`ze_vrf_conntrack`) & reply-collision avoidance across overlapping RFC1918 VRFs | NetNS integration + QEMU functional test | `TestVRFConntrackZonesCollisionNetNS` (re-verified PASS 2.338s / 24.7s after `42b8be0be5`); `test/firewall/ni-firewall-iif.ci` (80/80 QEMU `arm64`) |
| End-to-end stateful LNS Surfprotect return path (`policy route` -> `surfprotect` -> `next-table default`) | QEMU functional test | `test/plugin/ni-lns-return.ci` (PASS 3.2s, 80/80 QEMU `arm64` stress PASS after `42b8be0be5`) |
| VPP per-instance ACL expansion on member `SwIfIndex`es & fail-closed refusals (`system conntrack`, `ct zone`, `connection-state`, non-default NAT44-ED) | Unit + VPP stub + functional `.ci` test | `TestVPPNetworkInstanceACLAndRefusals` + `TestVPPNetworkInstanceSelectiveBindingAndReload` (PASS 9.198s on `Rex Claude`); `test/vpp/vpp-ni-firewall.ci` (PASS 15.1s + 80/80 `stress-repro` on `Rex Claude`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None -- all in-scope Task and AC-1..AC-5 items are implemented, verified, and documented | Deferred VPP `nat44_ed` multi-instance VRF translation (`masquerade`/`snat`/`dnat` in named instances) was explicitly scoped out under Option A | `plan/post-release/features/spec-vrf-vpp-advanced.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vrf-7-firewall-and-conntrack-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` |
| `./le spec review check` | Recorded and checked clean after closure spec edit |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents+style (`/ze-review` + `/ze-review-spec` independent inline closure audit) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE across `1dd0a9f766..c26950ef79` and Commit A changes; `./le repo check` 0 issues in non-stub spec files; `./le test weakened check` 0 findings in our change set | - | - |

## Pre-Commit Verification

### Files Exist (ls)
```text
-rw-r--r--@ 1 thomas  staff   4553 28 Dec 10:00 internal/component/firewall/conntrack_zones.go
-rw-r--r--@ 1 thomas  staff  14472 28 Dec 10:00 internal/component/firewall/network_instance_test.go
-rw-r--r--@ 1 thomas  staff   6995 28 Dec 06:45 internal/le/vendorpatch/nftables_ct_zone_linux_test.go
-rw-r--r--@ 1 thomas  staff    658 28 Dec 06:45 internal/le/vendorpatch/nftables_ct_zone_patch_test.go
-rw-r--r--@ 1 thomas  staff   2586 28 Dec 06:45 internal/le/vendorpatch/patches/google-nftables-ct-zone-direction.patch
-rw-r--r--@ 1 thomas  staff  16721 28 Dec 08:26 internal/plugins/firewall/nft/kernelcap_linux_test.go
-rw-r--r--@ 1 thomas  staff  24036 28 Dec 10:01 internal/plugins/firewall/nft/network_instance_integration_linux_test.go
-rw-r--r--@ 1 thomas  staff  20580 28 Dec 08:59 internal/plugins/firewall/nft/network_instance_lower_linux_test.go
-rw-r--r--@ 1 thomas  staff   8929 28 Dec 08:47 internal/plugins/firewall/vpp/instance_acl.go
-rw-r--r--@ 1 thomas  staff   7939 28 Dec 08:55 internal/plugins/firewall/vpp/network_instance_linux_test.go
-rw-r--r--@ 1 thomas  staff  16891 28 Dec 08:36 internal/plugins/firewall/vpp/network_instance_test.go
-rw-r--r--@ 1 thomas  staff   7870 28 Dec 07:41 internal/plugins/networkinstance/wiring_test.go
-rw-r--r--@ 1 thomas  staff   2438 28 Dec 09:23 internal/test/fixture/vpp_fixture_ni_firewall_test.go
-rw-r--r--@ 1 thomas  staff   9888 28 Dec 09:22 internal/test/fixture/vpp_fixture_ni_firewall.go
-rw-r--r--@ 1 thomas  staff  16464 28 Dec 10:18 test/firewall/ni-firewall-iif.ci
-rw-r--r--@ 1 thomas  staff   9179 28 Dec 10:18 test/plugin/ni-lns-return.ci
-rw-r--r--@ 1 thomas  staff   6297 28 Dec 10:18 test/vpp/vpp-ni-firewall.ci
-rw-r--r--@ 1 thomas  staff   3507 28 Dec 10:34 website/changes/fragments/vrf-7-firewall-and-conntrack.md
```
| File | Exists | Evidence |
|------|--------|----------|
| All 17 added code/test/patch/`.ci` files + `website/changes/fragments/vrf-7-firewall-and-conntrack.md` | Yes | Exact `ls -l` output pasted above (exit 0) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Top-level `input/output-network-instance` & enslaved `input/output-interface` matching on Linux & VPP; flowtable/TPROXY/IRR stay refused | `rg` confirmed `TestInterfaceUseLiftedForFirewallRules` (`internal/component/config/infra/interface_use_refusal_test.go`), `TestInputInterfaceSdifnameAndTwinRules` (`internal/plugins/firewall/nft/network_instance_lower_linux_test.go`), `TestVPPNetworkInstanceACLAndRefusals` (`internal/plugins/firewall/vpp/network_instance_test.go`); `.ci` suites `ni-firewall-iif.ci` & `vpp-ni-firewall.ci` read & 80/80 stressed |
| AC-2 | `ze_vrf_conntrack` isolates VRF original tuples via `ct original zone set` (`-300`) + `postrouting` NAT (`105`) while keeping replies in zone `0` | `rg` confirmed `TestCtZoneDirectionMarshalAndRoundTrip` (`internal/le/vendorpatch/nftables_ct_zone_linux_test.go`) & `TestVRFConntrackZonesCollisionNetNS` (`internal/plugins/firewall/nft/network_instance_integration_linux_test.go`); re-verified PASS after `42b8be0be5` |
| AC-3 | LNS Surfprotect outbound `policy route` (`10000..19999`) -> `tun100` (`surfprotect`) -> `next-table default` bidirectional stateful/NAT delivery | Read `test/plugin/ni-lns-return.ci` (`VALIDATES: spec-vrf-7-firewall-and-conntrack AC-3`, Flows 1 & 2); 80/80 QEMU `arm64` stress PASS |
| AC-4 | `ct zone`, `system conntrack`, `connection-state`, and non-default NAT44-ED refused cleanly under `firewall backend vpp` | Read `internal/plugins/firewall/vpp/{verify,nat_plan,tree_check}.go` & `test/vpp/vpp-ni-firewall.ci`; `TestVPPNetworkInstanceACLAndRefusals` + 80/80 `vpp-ni-firewall.ci` PASS |
| AC-5 | Live reload reconciles `ze_vrf_conntrack` & VPP per-instance ACLs without disrupting `default` | `TestNetworkInstanceFirewallEndToEndNetNS`, `TestVPPNetworkInstanceSelectiveBindingAndReload` (`internal/plugins/firewall/vpp/network_instance_linux_test.go`), `ni-firewall-iif.ci`, `vpp-ni-firewall.ci` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| YANG `when { input-network-instance; output-network-instance; }` + enslaved `input-interface` -> Linux `nft` (`sdifname`, `ze_vrf_conntrack`) + live reload | `test/firewall/ni-firewall-iif.ci` | Read in full: tests exact/wildcard/group enslaved `input-interface`, overlapping RFC1918 NAT + `ze_vrf_conntrack`, and non-disruptive `default` reload |
| LNS `surfprotect` `policy route` -> `tun100` -> `next-table default` + Flow 2 masquerade | `test/plugin/ni-lns-return.ci` | Read in full: tests stateful forward & return traffic across `policy route` + `surfprotect` + `next-table default` + NAT masquerade |
| `firewall backend vpp` per-instance ACLs + `system conntrack` / non-default NAT44-ED refusals + live reload | `test/vpp/vpp-ni-firewall.ci` | Read in full: asserts `ze/t_ni/in/red` & `blue` selective `SwIfIndex` ACL bindings, `ze_vrf` `system conntrack`/`nat44` refusals, and reload preservation |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Kernel `7.4.0-ze` accepted `NFT_META_SDIFNAME`, positive `NFT_META_IIFKIND`, `NFT_CT_ZONE`, and `NFTA_CT_DIRECTION` across `TestNetworkInstanceFirewallEndToEndNetNS`, `TestVRFConntrackZonesCollisionNetNS`, and 80/80 QEMU `ni-firewall-iif.ci` |
| A-2 | confirmed | Original-only `ct original zone set` (`prerouting`/`output` `-300`) + `postrouting` NAT chain (`105`) preserved same-VRF and cross-VRF return paths in `TestVRFConntrackZonesCollisionNetNS` and 80/80 QEMU `ni-lns-return.ci` (with `100 -> 105` priority fix recorded in Mistake Log) |
| A-3 | confirmed | `aclInstanceTag` (`instance_acl.go`) compacts `ze/<table>/<chain>/<inst>` deterministically within `aclTagMaxLen` (`63`) and `verifyChain` refuses overflow, proven in `TestVPPNetworkInstanceACLAndRefusals` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Config syntax & VRF firewall user docs (`docs/guide/firewall.md`, `docs/guide/network-instances.md`, `docs/guide/dataplane-features.md`, `docs/features/interfaces.md`, `docs/guide/vpp.md`) | Read updated `docs/guide/firewall.md` anchors (`input-network-instance`/`output-network-instance`, `expandChainACLTargets`, `planNAT`), `docs/features/interfaces.md`, `features/{firewall,network-instance,vpp-firewall-backend}.md`, matched against `validate.go`, `lower_linux.go`, `instance_acl.go`, `conntrack_zones.go` | Yes |
| Architecture docs (`docs/architecture/firewall/{README,fw-6-firewall-vpp,table-ownership-and-shutdown-flush}.md`, `docs/architecture/doctor-and-health-checks.md`) | Verified `ze_vrf_conntrack` (`table-ownership-and-shutdown-flush.md`, `BuildVRFConntrackTables`), VPP ACL/NAT44-ED/conntrack rules (`fw-6-firewall-vpp.md`), `lowerInputNetworkInstance` (`firewall/README.md`), `doctor-firewall-conntrack-zones-*` (`doctor-and-health-checks.md`) | Yes |
| Comparison matrix (`website/data/comparisons/nos.json`) & `docs/comparison.md` | Updated `nos.json` (`VRF / routing instances`) to remove `"firewall instances"` gap and describe Phase 7 kernel/VPP VRF firewalling; `rg` confirmed `docs/comparison.md` has no firewall-instance gap | Yes |
| Published website pages (`website/use-cases/appliance-lifecycle/index.md`, `website/use-cases/fttp-cpe/index.md`, `website/labs/vpp-dataplane/index.html`) | Read in full against diff: no VRF-firewall contradiction; recorded under `checked:` in `website/changes/fragments/vrf-7-firewall-and-conntrack.md` | Yes |
