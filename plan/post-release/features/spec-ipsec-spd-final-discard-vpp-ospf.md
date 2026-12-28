# Spec: ipsec-spd-final-discard-vpp-ospf

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | RFC 4301 Section 4.4.1 asks every SPD for a final DISCARD entry. Ze installs one in each XFRM SPD the IKE engine owns, and in no other SPD: the VPP SPDs and the kernel SPD that holds the OSPFv3 RFC 4552 manual-key entries carry none. The requirement is a SHOULD of an RFC Ze implements, and the VPP IPsec backend is itself post-release (`spec-ipsec-vpp-policy-interface` and `spec-ipsec-dataplane-selector`, both post-release; first release ships Linux kernel XFRM only), so the work is owed after the first release. |
| RFC gaps | RFC4301-4.4.1-3, RFC4301-5.2-1, RFC4301-5.2-9 |
| Depends | `spec-ipsec-spd-selection` (closed — XFRM node-wide and per-interface final entries; design in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`); `spec-ipsec-vpp-policy-interface` (closed `f894fbe1dd` — bound VPP's one SPD to `vpn ipsec interface` with patches `0106`/`0109`); `spec-ipsec-dataplane-selector` (closed `5abcd40596` — `BackendCapabilities` and `vpn ipsec backend vpp`) |
| Disposition | REWORK against HEAD (`71c1a08846`, baseline `3b485fdeef`, checked `2026-12-27`): `spec-ipsec-vpp-policy-interface` (`f894fbe1dd`) and `spec-ipsec-dataplane-selector` (`5abcd40596`) both closed since skeleton creation (adding `register_vpp.go` static `BackendCapabilities`, `SetPolicyInterface` WAN IKE bypasses, `PolicyRoleTunnelEncapBypass`, `apply.go` deferred startup & `retryPolicyInterface`, and patches `0109`/`0110`), while owner rulings (`3b485fdeef`, 2026-12-27) settled both open scope choices (OSPFv3 proto-89 per-interface DISCARD and VPP bound-SPD honoring `unmatched`). Reworked onto concrete code changes, validated `A-1`..`A-4` facts, and complete `## Design documents`. |
| Phase | 4/4 |
| Handoff | - |
| Updated | 2026-12-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition

| Item | Detail |
|---|---|
| Date | 2026-12-27 |
| Checked at | 71c1a08846 (baseline `3b485fdeef`, 2026-12-27) |
| Verdict | REWORK |
| Target state | Core targets (`vpp_policy.go`, `unmatched.go`, `unmatched_xfrm_interface.go`, `ipsec_install.go`, `dataplane.go`, `policy_role.go`) all exist at `HEAD`. Since the skeleton, `spec-ipsec-vpp-policy-interface` (`f894fbe1dd`) and `spec-ipsec-dataplane-selector` (`5abcd40596`) closed: `vpp_policy.go` now implements `SetPolicyInterface` with explicit WAN IKE UDP 500/4500 bypasses (`syncWANIKEBypass`), `ensureTunnelEncapBypass`, and `vpp_readback.go`; `register_vpp.go` declares static `BackendCapabilities{PolicyInterfaceRequired: true, CatchAllUnavailable: true}`; `apply.go` adds `applyPolicyInterface` and `retryPolicyInterface`; `third_party/vpp-patches-v26.06/` adds patches `0109` (inbound BYPASS/DISCARD L4 match) and `0110` (copy-DF IPv4 checksum). |
| Problem status | Unsolved at `HEAD`: `vppBackend.CatchAllSupported()` still returns `ErrNoNodeWideSPD`, `register_vpp.go` keeps `CatchAllUnavailable: true`, and `ipsec_install.go` installs only `buildIPsecPolicies` PROTECT entries with no `PolicyRoleOSPFCatchAll` DISCARD entry. `RFC4301-4.4.1-3` remains `{partial}` and `RFC4301-5.2-1` / `RFC4301-5.2-9` still carry both paths in `{gap}`. |
| Owner rulings & assumptions | Owner decisions (`3b485fdeef`, 2026-12-27) resolved both open design choices (`R-1` proto-89 per-interface OSPF DISCARD; VPP `unmatched discard`/`bypass` on the bound WAN SPD). Assumptions `A-1`..`A-4` are validated directly by VPP v26.06 `## Facts` (`ipsec-8-ikev2-child-xfrm.md`), `policy_final.go`, and `xfrm_linux.go`. |
| Code pitfalls found | Three adjustments are required beyond the skeleton: (1) `vppPriority(math.MaxUint32)` previously clamped `PriorityUnmatched` to `-math.MaxInt32` (`-2147483647`), tying with operator `order 2147483647` (under VPP patch `0109`, DISCARD wins ties), so `PriorityUnmatched` must map to `math.MinInt32` (`-2147483648`); (2) `placeXFRMInterfaceEntries` (`unmatched_xfrm_interface.go`) uses `catchAllUnsupported(dp) != nil` to skip VPP XFRM interface logic, so it must also check `dp.RequiresPolicyInterface()` once VPP's `CatchAllSupported()` returns `nil`; (3) `sharedPolicyKey` (`ipsec_shared.go`) keys by `(dir, ifindex)` only, so multi-instance OSPF interfaces would alias DISCARD and PROTECT without `role` in `sharedPolicyKey`, and `ospfIPsecPolicy` must match template-free `DISCARD` selectors directly (`Action == SPActionDiscard`, `Priority == PriorityUnmatched`, `UpperProto == 89`, `IfIndex > 0`, `IfID == 0`, `::/0 -> ::/0`) because template-free policies return `ReqID == 0`, `Mode == 0`, and `Role == PolicyRoleUnspecified` across restarts. |

The skeleton's goal remains live and post-release, while intervening closures (`f894fbe1dd`, `5abcd40596`, `3b485fdeef`) reshaped the VPP SPD lifecycle, capability checks, and leftover cleanup paths. Reworking the spec onto these current entry points makes the design directly implementable without disturbing `engine`'s existing XFRM path or `ospf`'s RFC 5838 multi-instance sharing.

## Task

RFC 4301 Section 4.4.1: "Every SPD SHOULD have a nominal, final entry that
matches anything that is otherwise unmatched, and discards it." Section 5.2
restates it: "Every SPD SHOULD have a nominal, final entry that catches
anything that is otherwise unmatched, and discards it. This ensures that
non-IPsec-protected traffic that arrives and does not match any SPD-I entry
will be discarded."

An independent RFC audit found the row `RFC4301-4.4.1-3` met only for the XFRM
SPDs the IKE engine installs: the node-wide SPD at if_id 0 and the SPD of each
XFRM interface a peer binds with `vti bind` (`unmatched_xfrm_interface.go`). The
row now carries `{partial: tested "a nominal, final entry ..."; gap "Every SPD"; ...}`
in `standards/rfc/short/rfc4301.md`. Two kinds of SPD remain without a final entry:

1. **The VPP bound-interface SPD.** The VPP backend creates one SPD and binds
   it to `vpn ipsec interface` (`SetPolicyInterface`). `vppBackend.CatchAllSupported()`
   returns `ErrNoNodeWideSPD` and `register_vpp.go` sets `CatchAllUnavailable: true`,
   so `installUnmatched` installs no final entry and `unmatched discard` is refused
   at verify (`verifyUnmatchedEnforceable` / `verifyStaticBackendCapabilities`).
   Per owner decision (`3b485fdeef`, 2026-12-27), VPP's bound-interface SPD honors
   the `unmatched` leaf (`unmatched bypass` installs BYPASS so non-IPsec WAN traffic
   passes; `unmatched discard` installs DISCARD and is accepted at verify).
2. **The kernel SPD holding the OSPFv3 RFC 4552 manual-key entries.** The OSPF
   plugin installs per-interface protocol 89 transport PROTECT entries (`IfIndex` =
   interface ifindex) with no final entry beneath them, active without `vpn ipsec`
   and after the IKE engine releases its SPD. Per owner decision (`3b485fdeef`,
   2026-12-27), the final DISCARD entry for OSPFv3 manual keying is scoped to the
   configured OSPFv3 interface and upper-layer protocol 89 (`::/0`, proto 89, `IfIndex`),
   installed first and removed last so unauthenticated OSPFv3 traffic is discarded
   on that interface without blocking non-OSPF cleartext traffic.

The goal: every SPD Ze installs entries into carries a nominal final entry through
the mechanism that already serves XFRM SPDs, `RFC4301-4.4.1-3` becomes whole
(both polarities on both VPP and OSPF SPDs with mutation discrimination records
via `./le rfc record`), and both paths are closed in `RFC4301-5.2-1` and `RFC4301-5.2-9`.

## Required Reading

### Architecture Docs
- [x] `ai/doors/system.md` - platform contracts, `ze_vpp` build gating, and component isolation
- [x] `docs/architecture/ike/README.md` - IKEv2/IPsec package layout and `ze_ike` / ungated `dataplane` seam
- [x] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - node-wide and per-interface catch-alls, install/release order, VPP patches `0106`/`0109`, and `## Facts`
- [x] `docs/architecture/ike/ipsec-3-data-model.md` - SPD entry roles (`dataplane.PolicyRole`) and backend selector model
- [x] `docs/architecture/ospf/README.md` and `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` - OSPFv3 RFC 4552 manual SA/policy lifecycle, `sharedIPsecDataplane`, and leftover cleanup
- [x] `docs/guide/ipsec.md`, `docs/guide/vpp.md` - `unmatched` leaf and VPP IPsec capability limits
- [x] `third_party/vpp-patches-v26.06/README.md` - patched VPP `v26.06` inbound cleartext and L4 BYPASS/DISCARD matching guarantees

### RFC Summaries (Scope: protocol)
- [x] `standards/rfc/short/rfc4301.md` - `RFC4301-4.4.1-3` (`{partial}`), `RFC4301-5.2-1`, and `RFC4301-5.2-9` (`{gap}`)
- [x] `standards/rfc/short/rfc4552.md` - OSPFv3 manual-key SPD selectors and §6 interface-based selection

**Key insights:**
- XFRM has one SPD per `if_id`, VPP has one backend SPD bound to `vpn ipsec interface` (`RequiresForwardPolicy() == false`), and OSPFv3 manual keying keeps an interface-scoped proto-89 SPD at `if_id 0` (`IfIndex` = interface ifindex).
- Because Linux XFRM keys SPD entries by `(src, dst, dir, upperProto, srcPort, dstPort, ifIndex, ifID)`, an OSPF catch-all `{::/0, ::/0, proto 89, ifindex N, PriorityUnmatched}` never collides with IKE's node-wide catch-all `{::/0, ::/0, proto 0, ifindex 0}` and survives IKE absence, reloads, and `releaseSPD` intact.

## Current Behavior (MANDATORY)

**Source files read directly at `HEAD` (`71c1a08846`):**
- `internal/component/ike/dataplane/vpp_policy.go`: `vppBackend.CatchAllSupported()` returns `ErrNoNodeWideSPD`; `vppBackend.InstallPolicy` calls `vppPolicyInterface` (which binds VPP's single SPD to `vpn ipsec interface` and ensures WAN IKE UDP 500/4500 bypasses); `vppSPDSelector` refuses `SADirFwd` and maps `p.Priority` through `vppPriority`, which clamps `math.MaxUint32` (`PriorityUnmatched`) to `-math.MaxInt32` (`-2147483647`), tying with operator `order 2147483647`; `recordedEntry` matches template-free entries by full struct equality (`held == probe`, comparing `Priority` and `Policy` too).
- `internal/component/ike/dataplane/register_vpp.go`: registers VPP static `BackendCapabilities` with `CatchAllUnavailable: true`.
- `internal/component/ike/dataplane/vpp_readback.go`: `policyInfoFromVPP` converts VPP priority by `-int(entry.Priority)` (mapping `-math.MaxInt32` -> `2147483647`, not `PriorityUnmatched`).
- `internal/component/ike/dataplane/dataplane.go`, `policy_role.go`, `policy_final.go`, `policy_owner.go`: `policyOwners` already holds `yieldFinal` / `reinstateFinal` / `Displaced` for `PolicyRoleCatchAll` and `PolicyRoleInterfaceCatchAll`, while `PolicyRoleOSPF` protects are owned entries and no `PolicyRoleOSPFCatchAll` exists.
- `internal/component/ike/engine/unmatched.go`, `unmatched_xfrm_interface.go`, `apply.go`, `config_verify_commit.go`: `installUnmatchedEntries` emits all three `unmatchedDirections` unless `forwardDefaultInstaller` handles FWD, while `removeUnmatched` checks only `usesDefault && p.Dir == SADirFwd` (neither checks `!dp.RequiresForwardPolicy()`); `verifyUnmatchedEnforceable` and `verifyStaticBackendCapabilities` refuse `unmatched discard` on VPP; `placeXFRMInterfaceEntries` (`unmatched_xfrm_interface.go`) calls `catchAllUnsupported(dp)` (`noIfIDSPD`) to skip `PolicyRoleInterfaceCatchAll` on VPP (`planXFRMInterfaceEntries` takes `cfg` only and does not read `dp`); `applyPolicyInterface` binds WAN before `assertUnmatched` runs, and `retryPolicyInterface` retries only `spdRefused` (not refused catch-alls).
- `internal/plugins/ospf/ipsec_install.go`, `ipsec_shared.go`: `buildIPsecPolicies` builds Out/In/Fwd `PROTECT` entries (`::/0`, proto 89, `IfIndex`, `Role: PolicyRoleOSPF`, `Priority: 0`) with no final DISCARD entry beneath them; `sharedIPsecDataplane` keys `policies` by `(dir, ifindex)` without `role`, and `ospfIPsecPolicy` matches leftovers exclusively by `SPActionProtect` + `hasOSPFMarks(ReqID, Mode)` (`0x054F0000..0x054FFFFF`, `ModeTransport`), which excludes template-free `DISCARD` entries (`ReqID == 0`, `Mode == 0`).

**Behavior to preserve:**
- XFRM node-wide (`if_id 0`) and per-`vti` interface catch-alls, their install-first / release-last invariants, `forwardDefaultInstaller` behavior, and all existing `RFC4301-4.4.1-3` tagged tests and discrimination records.
- Non-IPsec OSPFv3 interfaces and non-OSPF cleartext traffic on an OSPFv3-IPsec interface remain unaffected (`IfIndex` + proto-89 scope).
- Non-zero kernel `SPParams.IfIndex` (`vppRefuseKernelIfIndex`) continues to be refused on VPP (`R-2` guard until OSPF supports VPP).

**Behavior to change:**
- VPP backend declares catch-all support (`CatchAllSupported() == nil`, `CatchAllUnavailable: false`), accepts `unmatched discard` at static verify, commit, reload, and start, and installs IN+OUT catch-all entries (`DISCARD` or `BYPASS`) on its bound WAN SPD first at apply and removes them last on `releaseSPD`.
- OSPFv3 manual-key installer installs `{::/0, ::/0, proto 89, ifindex}` `SPActionDiscard` (`PriorityUnmatched`, `PolicyRoleOSPFCatchAll`) across Out/In/Fwd before OSPF SAs and `PROTECT` policies and removes it last, refcounted and leftover-swept independently of `PROTECT` in `sharedIPsecDataplane`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where | What it does today | This spec |
|---|---|---|---|
| Node-wide catch-all | `internal/component/ike/engine/unmatched.go` (`installUnmatched`, `removeUnmatched`, `unmatchedPolicies`) | Installs if_id 0 final entries for both families (`PriorityUnmatched`); skips BYPASS on `ErrNoNodeWideSPD`; refuses `unmatched discard` via `verifyUnmatchedEnforceable` | **extends**: skips `SADirFwd` when `!dp.RequiresForwardPolicy()` so VPP receives IN+OUT for both families, accepts `unmatched discard` on VPP, and passes the applied action (or matches by selector) on `removeUnmatched` |
| Bound-interface VPP SPD | `internal/component/ike/dataplane/vpp_policy.go` (`SetPolicyInterface`, `ensureSPD`, `vppPriority`, `recordedEntry`), `register_vpp.go` | Binds VPP's single SPD to `vpn ipsec interface`, installs WAN IKE bypasses, returns `ErrNoNodeWideSPD`, sets `CatchAllUnavailable: true`, clamps `-p` to `-2147483647` | **extends**: returns `CatchAllSupported() == nil` (`CatchAllUnavailable: false`), maps `PriorityUnmatched` to `math.MinInt32` (`-2147483648`), and matches template-free `recordedEntry` by selector so upsert/removal handles `DISCARD`/`BYPASS` cleanly |
| XFRM `if_id` SPD helper | `internal/component/ike/engine/unmatched_xfrm_interface.go` (`placeXFRMInterfaceEntries`) | Uses `catchAllUnsupported(dp)` (`noIfIDSPD`) to skip `PolicyRoleInterfaceCatchAll` and log `warnNoInterfaceCatchAll` on VPP | **extends**: checks `dp.RequiresPolicyInterface() \|\| catchAllUnsupported(dp) != nil` in `placeXFRMInterfaceEntries` so VPP continues skipping XFRM `if_id` entries without warnings once `CatchAllSupported()` returns `nil` |
| Policy final-entry ledger | `internal/component/ike/dataplane/policy_role.go`, `policy_final.go`, `policy_owner.go` | Holds displaced final entry when a wildcard PROTECT overwrites an identical kernel selector (`yieldFinal` / `reinstateFinal` / `Displaced`), limited to `PolicyRoleCatchAll` and `PolicyRoleInterfaceCatchAll` | **extends**: adds `PolicyRoleOSPFCatchAll` (`"ospf-catch-all"`) and admits it in `finalEntry(p)` (without adding it to `catchAllYieldsToICMPErrorCheck`, because OSPF is proto 89, not ICMP) |
| OSPFv3 manual-key installer & shared ledger | `internal/plugins/ospf/ipsec_install.go`, `ipsec_shared.go` | Installs Out/In/Fwd proto-89 PROTECT policies per interface with `(dir, ifindex)` key in `sharedIPsecDataplane` and `hasOSPFMarks` (`SPActionProtect`) leftover cleanup | **extends**: adds `buildIPsecCatchAll(ifindex)` installed first and removed last, adds `role` to `sharedPolicyKey` for independent multi-instance refcounting, and extends `ospfIPsecPolicy` to match orphaned `SPActionDiscard` (`PriorityUnmatched`, proto 89, `IfIndex > 0`, `IfID == 0`, `::/0 -> ::/0`) alongside `SPActionProtect` |
| Exact or refuse engine apply | `internal/component/ike/engine/apply.go` (`applyConfigLocked`, `retryPolicyInterface`) | Binds WAN interface, installs catch-all, retries refused `spdRefused` on late WAN bind | **extends**: skips/clears catch-all cleanly on `dp.RequiresPolicyInterface() && isEmptyIPsecConfig(cfg)` and retries `unmatchedRefused` BEFORE `retryRefusedSPDPolicies` when a late WAN binds |

## Subsystems changed

- `internal/component/ike/dataplane` -- enable `CatchAllSupported() == nil` and `CatchAllUnavailable: false` on VPP, map `PriorityUnmatched` to `math.MinInt32` (and read back `math.MinInt32` -> `PriorityUnmatched`), match template-free `recordedEntry` by selector, add `PolicyRoleOSPFCatchAll` to `policy_role.go` / `policy_final.go`, update VPP capability tests, and add RFC 4301 4.4.1-3 tests
- `internal/component/ike/engine` -- skip `SADirFwd` in `unmatched.go` (`installUnmatchedEntries` and `removeUnmatched`) when `!dp.RequiresForwardPolicy()`, guard `placeXFRMInterfaceEntries` with `dp.RequiresPolicyInterface()`, handle empty VPP config & late-WAN `unmatchedRefused` retry in `apply.go`, update capability/selector tests, and add VPP catch-all unit tests
- `internal/plugins/ospf` -- build `buildIPsecCatchAll` (`PolicyRoleOSPFCatchAll`, proto 89, `IfIndex`, `SPActionDiscard`, `PriorityUnmatched`), install before SAs/PROTECT and remove last, key `sharedPolicyKey` with `role`, extend `ospfIPsecPolicy` (`removeLeftoverPoliciesLocked`) to match template-free OSPF `DISCARD` selectors directly (`Priority == PriorityUnmatched`, proto 89, `IfIndex > 0`, `IfID == 0`, `::/0 -> ::/0`), and add unit + Linux XFRM integration tests
- `internal/le/test/deployment` -- extend `vppevidencecleartext.go` (`runCleartextProbe`) to verify VPP `unmatched discard` drops unmatched inbound cleartext while `unmatched bypass` passes it cleanly

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | A change under `pkg/` is a change to a published contract. | agrees | Preserved: no `pkg/` contract changes; work stays under `internal/component/ike`, `internal/plugins/ospf`, and `internal/le/test/deployment`. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | primary design doc of `internal/component/ike/dataplane` and `engine` | VPP has no node-wide SPD (`CatchAllSupported` returns | departs | Departs: VPP's `CatchAllSupported()` returns `nil` (`CatchAllUnavailable: false`) for its bound WAN SPD while skipping `SADirFwd` (`!RequiresForwardPolicy()`) and XFRM `if_id` entries (`placeXFRMInterfaceEntries` checks `RequiresPolicyInterface()`). |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | primary design doc of `internal/component/ike/engine` | A backend whose `CatchAllSupported` answers | departs | Departs: `placeXFRMInterfaceEntries` checks `dp.RequiresPolicyInterface() || catchAllUnsupported(dp) != nil` so VPP continues skipping XFRM `if_id` entries cleanly once `CatchAllSupported()` returns `nil`. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | primary design doc of `internal/component/ike/engine` and `ospf` | OSPFv3 RFC 4552 manual keying (`internal/plugins/ospf/ipsec_install.go`) | departs | Departs: OSPFv3 RFC 4552 manual keying installs its own per-interface proto-89 `PolicyRoleOSPFCatchAll` final `DISCARD` entry first and removes it last, still outside IKE's `releaseSPD`. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Decisions | anchored to `internal/component/ike/dataplane/vpp_policy.go` | On VPP, the inbound cleartext verdict comes from a patch to VPP that Ze | agrees | Relied on: patches `0106` and `0109` evaluate inbound BYPASS and DISCARD entries (priority order, DISCARD wins ties) on the bound WAN SPD. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | v26.06 upstream inbound cleartext behavior (A-1) | In upstream VPP v26.06, `ipsec4-input-feature` and `ipsec6-input-feature` inspect only ESP, AH, and UDP ports 500 and 4500, forwarding every other cleartext packet unjudged; policy-mode `esp_decrypt.c` re-injects decrypted inner packets onto `ip4-unicast` with the WAN RX `sw_if_index` unchanged and no decrypted buffer flag. | agrees | Followed: confirms that under patch `0106`/`0109`, only an explicit `DISCARD` catch-all entry drops unmatched inbound cleartext on the bound VPP WAN SPD. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | v26.06 outbound unmatched behavior (A-1) | In VPP v26.06 policy-mode SPD (`esp_encrypt.c`, `ipsec_output.c`), `esp4-encrypt` and `esp6-encrypt` encapsulate outbound tunnel packets and forward via `ort->dpo` onto the WAN interface. Those packets re-enter `ipsec4-output-feature` or `ipsec6-output-feature` with no skip flag. Without an outbound `(local/32 -> remote/32, proto=ESP/AH)` BYPASS entry, VPP drops every encrypted tunnel packet with `IPSec policy (no match)`. | agrees | Followed: confirms VPP outbound drops unmatched packets unless `unmatched bypass` installs an explicit outbound BYPASS catch-all entry. |
| `docs/guide/ipsec.md` | Configuration | user guide documenting VPP `unmatched` leaf | `vpn ipsec unmatched bypass` must be set (VPP has no node-wide catch-all SPD). | departs | Departs: both `unmatched discard` and `unmatched bypass` are accepted on VPP and installed on the bound WAN SPD (`IN` and `OUT`). |
| `docs/guide/vpp.md` | IPsec on VPP | user guide documenting VPP IPsec capability limits | and reload (`vpn ipsec interface`, `unmatched bypass`, per-peer | departs | Departs: lifts the `unmatched bypass`-only restriction from VPP IPsec once VPP catch-all support and live cleartext proof land. |
| `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` | Decisions | design doc of `internal/plugins/ospf/ipsec_install.go` | Three interface-scoped protocol-89 policies | departs | Departs: widens per-interface proto-89 XFRM installation to place `PolicyRoleOSPFCatchAll` DISCARD beneath those three PROTECT policies, refcounted independently by `role`. |
| `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` | Decisions | design doc of `internal/plugins/ospf/ipsec_shared.go` | A policy of OSPF protects, sits in no socket, and has the whole selector | departs | Departs: template-free `PolicyRoleOSPFCatchAll` `DISCARD` policies carry `ReqID == 0`, `Mode == 0`, and `Role == PolicyRoleUnspecified` across restarts, so `ospfIPsecPolicy` sweeps them by exact selector (`Action == SPActionDiscard && Priority == PriorityUnmatched && UpperProto == 89 && IfIndex > 0 && IfID == 0 && ::/0 -> ::/0`) alongside `hasOSPFMarks` `PROTECT` entries. |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | derived governing standard (`RFC4301-4.4.1-3`) | [RFC4301-4.4.1-3] [SHOULD] Every SPD SHOULD have a nominal, final entry that matches anything that is otherwise unmatched, and discards it. (§4.4.1) | agrees | Followed directly: installs final entries on both remaining SPDs (VPP bound WAN SPD and OSPFv3 proto-89 interface SPD) and removes `{partial}` once both-polarity discrimination records pass. |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | derived governing standard (`RFC4301-5.2-1`) | [RFC4301-5.2-1] [MUST] Since the SPD-I is just a part of the SPD, if a packet that is looked up in the SPD-I cannot be matched to an entry there, then the packet MUST be discarded. (§4.4.1) | agrees | Followed directly: closes both the VPP and OSPFv3 `{gap}` paths named in `RFC4301-5.2-1` (and `RFC4301-5.2-9`). |
| `standards/rfc/short/rfc4552.md` | Compliance Checklist | derived governing standard (`RFC4552-6-2`) | [RFC4552-6-2] [MUST] The implementation MUST support multiple SPDs with an SPD selection function that provides an ability to choose a specific SPD based on interface. (§6) | agrees | Followed: scopes the OSPFv3 RFC 4552 final DISCARD entry by `IfIndex` and protocol 89 per interface so non-OSPF traffic and plain OSPF interfaces stay unaffected. |
| `docs/architecture/le-tooling.md` | Design decisions | the primary design document of internal/le/test/deployment (internal/le/README.md)): owes a row, a verdict on each of its decision rows | for each release. Project pages showcase | agrees | Preserved: real VPP `v26.06` cleartext probing runs in `internal/le/test/deployment` cleanly separated from `ze`. |
| `docs/architecture/le-tooling.md` | Design decisions | the primary design document of internal/le/test/deployment (internal/le/README.md)): owes a row, a verdict on each of its decision rows | Use the feature catalogue for discovery, | agrees | Preserved: real VPP `v26.06` cleartext probing runs in `internal/le/test/deployment` cleanly separated from `ze`. |
| `docs/architecture/le-tooling.md` | Design decisions | the primary design document of internal/le/test/deployment (internal/le/README.md)): owes a row, a verdict on each of its decision rows | Validate rendered examples using the checkout's | agrees | Preserved: real VPP `v26.06` cleartext probing runs in `internal/le/test/deployment` cleanly separated from `ze`. |
| `docs/architecture/le-tooling.md` | Design decisions | the primary design document of internal/le/test/deployment (internal/le/README.md)): owes a row, a verdict on each of its decision rows | For Codex CLI, use the in-process | agrees | Preserved: real VPP `v26.06` cleartext probing runs in `internal/le/test/deployment` cleanly separated from `ze`. |
| `docs/architecture/le-tooling.md` | Design decisions | the primary design document of internal/le/test/deployment (internal/le/README.md)): owes a row, a verdict on each of its decision rows | contains no tool that loads Ze. | agrees | Preserved: real VPP `v26.06` cleartext probing runs in `internal/le/test/deployment` cleanly separated from `ze`. |
| `docs/architecture/le-tooling.md` | Design decisions | the primary design document of internal/le/test/deployment (internal/le/README.md)): owes a row, a verdict on each of its decision rows | hands the building of an appliance | agrees | Preserved: real VPP `v26.06` cleartext probing runs in `internal/le/test/deployment` cleanly separated from `ze`. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to internal/component/ike/dataplane/espform_fastpath_gate_linux.go; anchored to internal/component/ike/dataplane/vpp_policy.go (+120 more) | Each Docker interop suite and scenario | agrees | Followed: Docker/QEMU interop (`ospf-ipsec-frr`, `ospf-ipsec-ah-frr`) keeps its scoped kernel capabilities unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to internal/component/ike/dataplane/espform_fastpath_gate_linux.go; anchored to internal/component/ike/dataplane/vpp_policy.go (+120 more) | End the historical 4.2 api-flow comparison | agrees | Followed: Docker/QEMU interop (`ospf-ipsec-frr`, `ospf-ipsec-ah-frr`) keeps its scoped kernel capabilities unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to internal/component/ike/dataplane/espform_fastpath_gate_linux.go; anchored to internal/component/ike/dataplane/vpp_policy.go (+120 more) | Repair the scoped VPN helper startup | agrees | Followed: Docker/QEMU interop (`ospf-ipsec-frr`, `ospf-ipsec-ah-frr`) keeps its scoped kernel capabilities unchanged. |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | anchored to internal/component/ike/dataplane/espform_firewall_linux.go; anchored to internal/component/ike/dataplane/espform_state.go (+135 more) | plugin) runs inside the daemon only, | agrees | Preserved: the `ike` plugin continues running inside the daemon only (`RunsInProcessOnly`), where `unmatched` and `apply.go` operate. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | we should use/store the hash of | agrees | Preserved: no YANG schema nodes change (`unmatched`, `backend`, `interface` leaves already exist in `ze-ipsec-conf.yang`). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | A fresh download generates the built-in | agrees | Preserved: no YANG schema nodes change (`unmatched`, `backend`, `interface` leaves already exist in `ze-ipsec-conf.yang`). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | The interactive CLI and config editor | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | The settings a client gives feature | agrees | Preserved: no YANG schema nodes change (`unmatched`, `backend`, `interface` leaves already exist in `ze-ipsec-conf.yang`). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Move them together with BGP BFD | agrees | Preserved: no YANG schema nodes change (`unmatched`, `backend`, `interface` leaves already exist in `ze-ipsec-conf.yang`). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | BFD client grammar across BGP, OSPFv2/OSPFv3, | agrees | Preserved: no YANG schema nodes change (`unmatched`, `backend`, `interface` leaves already exist in `ze-ipsec-conf.yang`). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | A session editor (SSH, attached console) | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | The adoption offer is by identity | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | permission, the one typing the same | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Only the sessions of the same | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | The config editor's session verbs are | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | The allow and deny source lists | agrees | Unchanged by this spec: service outbound source-address and socket source-list checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | WireGuard, whose socket the kernel holds, | agrees | Unchanged by this spec: WireGuard kernel-firewall allow/deny lists are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | is Ze's one named list of | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Refuse the commit: a deny, drop | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | may stand alone in any address | agrees | Unchanged by this spec: service `allow-from`/`deny-from` prefix ACL evaluation is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | A deny, drop or reject rule | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | The row above that begins "One | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Every named definition a config references | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | An address group names each source | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | A list may name a defined | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Keep `address-group` with `cidr`, `port-group` with | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | A nonempty group with no address | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | The longest matching prefix wins across | agrees | Unchanged by this spec: service `allow-from`/`deny-from` prefix ACL evaluation is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Equal-length matches on both service lists | agrees | Unchanged by this spec: service `allow-from`/`deny-from` prefix ACL evaluation is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | A management access change that would | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | root against data-plane pruning at startup. | agrees | Preserved: `policy` root pruning protection at startup stays unchanged alongside `vpn ipsec` start-up doctor reporting. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Investigate chained set lookups and XFRM | agrees | Preserved: local IPsec bypass/discard policies remain flat XFRM rules independent of OSPF proto-89 and VPP bound-SPD catch-alls. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | An address group has at most | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | accepts HTTP and HTTPS without a | agrees | Unchanged by this spec: `policy address-group url` HTTP/HTTPS fetching is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | modifier for the complement of membership. | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Refuse inversion on an empty placeholder | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | The 2026-12-12 row above is narrowed | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | { address-pair-group <name> { pair <id> | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | as a 6th mutually exclusive firewall-augmented | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | The two 2026-12-18 rows above are | agrees | Unchanged by this spec: `policy` group types (`cidr`, `dns`, `country`, `dynamic`, `external`) and firewall rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | When the same YANG structure or | agrees | Preserved: no YANG schema nodes change (`unmatched`, `backend`, `interface` leaves already exist in `ze-ipsec-conf.yang`). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | for the fixed MSS in firewall | agrees | Unchanged by this spec: `tcp-mss` and `key-chain` YANG leaf names are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Every service that contacts a configured | agrees | Unchanged by this spec: service outbound source-address and socket source-list checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | The source address of the row | agrees | Unchanged by this spec: service outbound source-address and socket source-list checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Ze has no built-in server. It | agrees | Unchanged by this spec: external DNS/whois explicit server config and CLI completion are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | An IPsec peer that Ze connects | agrees | Preserved: IPsec `local-address` (`auto` / explicit IP) validation stays intact alongside VPP `unmatched` acceptance. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Completion lists the well-known public DNS | agrees | Unchanged by this spec: external DNS/whois explicit server config and CLI completion are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | On a service that binds its | agrees | Unchanged by this spec: service outbound source-address and socket source-list checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | root protection row above stands with | agrees | Preserved: `policy` root pruning protection at startup stays unchanged alongside `vpn ipsec` start-up doctor reporting. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | The shared draft of the session | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Pending changes carry no numbers: a | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | When Ze cannot tell what the | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | An entry renamed, saved, and renamed | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | When you delete an entry in | agrees | Preserved: YANG schema modularity and validation invariants stay intact. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | clears a shared draft that Ze | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | confirms a discard that Ze stopped. | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/ike/engine/config.go; anchored to internal/component/ike/engine/register.go): owes a row, a verdict on each of its decision rows | Resuming a session that clashes with | agrees | Unchanged by this spec: CLI editor keybindings, session adoption, draft replay, discard/resume verbs, and lockout checks are untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/component/ike/engine/inertness_test.go; anchored to internal/component/ike/engine/register.go (+2 more) | Every engine operation names the message | agrees | Preserved: five-stage plugin startup, RPC framing, and OSPF `ipsec_install` in-process `dataplane` seam stay intact. |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/component/ike/engine/inertness_test.go; anchored to internal/component/ike/engine/register.go (+2 more) | Engine-to-plugin event delivery never drops events | agrees | Preserved: five-stage plugin startup, RPC framing, and OSPF `ipsec_install` in-process `dataplane` seam stay intact. |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/component/ike/engine/inertness_test.go; anchored to internal/component/ike/engine/register.go (+2 more) | At boot, a plugin that only | agrees | Preserved: five-stage plugin startup, RPC framing, and OSPF `ipsec_install` in-process `dataplane` seam stay intact. |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/component/ike/engine/inertness_test.go; anchored to internal/component/ike/engine/register.go (+2 more) | Narrow exception to the 2026-11-23 bus-filter | agrees | Preserved: five-stage plugin startup, RPC framing, and OSPF `ipsec_install` in-process `dataplane` seam stay intact. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | A commit fails when it configures | agrees | Preserved: core component registration and kernel/VPP boundaries remain intact. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | A configuration that holds such a | agrees | Preserved: `vpn ipsec` dataplane selector (`kernel`/`vpp`), mismatch checks, boot/startup rules, and rescue config are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | The VPP firewall verifier, not a | agrees | Preserved: VPP firewall verifier remains separate from VPP IPsec SPD entries (`ipsec` never writes firewall ACLs). |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | Every data-plane selector names the plane | agrees | Preserved: `vpn ipsec` dataplane selector (`kernel`/`vpp`), mismatch checks, boot/startup rules, and rescue config are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | BGP egress next-hop rewriting belongs exclusively | agrees | Unchanged by this spec: BGP export next-hop chains and implied-filter rules do not intersect VPP or OSPF SPD catch-alls. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | Egress export chains configure next-hop rewriting | agrees | Unchanged by this spec: BGP export next-hop chains and implied-filter rules do not intersect VPP or OSPF SPD catch-alls. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | are BGP engine steps compiled into | agrees | Unchanged by this spec: BGP export next-hop chains and implied-filter rules do not intersect VPP or OSPF SPD catch-alls. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | Within an export chain, explicit next-hop | agrees | Unchanged by this spec: BGP export next-hop chains and implied-filter rules do not intersect VPP or OSPF SPD catch-alls. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | <name> { rule <name> { set | agrees | Unchanged by this spec: BGP export next-hop chains and implied-filter rules do not intersect VPP or OSPF SPD catch-alls. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | applies only to forwarded routes and | agrees | Unchanged by this spec: BGP export next-hop chains and implied-filter rules do not intersect VPP or OSPF SPD catch-alls. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | Every automatic filter-chain member Ze inserts | agrees | Unchanged by this spec: BGP export next-hop chains and implied-filter rules do not intersect VPP or OSPF SPD catch-alls. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | Ze always starts. The configuration of | agrees | Preserved: core component registration and kernel/VPP boundaries remain intact. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | The rule of 2026-11-23 above, that | agrees | Preserved: `vpn ipsec` dataplane selector (`kernel`/`vpp`), mismatch checks, boot/startup rules, and rescue config are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | The two rows of 2026-11-26 above | agrees | Preserved: `vpn ipsec` dataplane selector (`kernel`/`vpp`), mismatch checks, boot/startup rules, and rescue config are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | Each plugin registers its own implied | agrees | Preserved: `vpn ipsec` dataplane selector (`kernel`/`vpp`), mismatch checks, boot/startup rules, and rescue config are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | fails at boot, ze keeps only | agrees | Preserved: `vpn ipsec` dataplane selector (`kernel`/`vpp`), mismatch checks, boot/startup rules, and rescue config are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | Keep existing plugin failure handling. This | agrees | Preserved: core component registration and kernel/VPP boundaries remain intact. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | reaches the peers without the reactor | agrees | Unchanged by this spec: BGP reactor locking, peer retries, and watchdog routes are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | The two reactor commands that write | agrees | Unchanged by this spec: BGP reactor locking, peer retries, and watchdog routes are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | An incomplete BGP peer definition, an | agrees | Unchanged by this spec: BGP reactor locking, peer retries, and watchdog routes are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | An accepted configuration commit retries every | agrees | Preserved: core component registration and kernel/VPP boundaries remain intact. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | are leaf-lists, so the config editor | agrees | Unchanged by this spec: firewall leaf-lists, policy address groups, shared router-id warnings, and LLGR handling are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | Table-0 MPLS ingress pushes flow through | agrees | Unchanged by this spec: Table-0 MPLS arbitration and LDP decoration do not intersect IPsec/OSPF SPD catch-alls. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | promises: every authorization store the configuration | agrees | Unchanged by this spec: built-in `admin` and `read-only` authorization profiles are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | A BGP prefix-list entry may name | agrees | Unchanged by this spec: firewall leaf-lists, policy address groups, shared router-id warnings, and LLGR handling are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | Ze accepts by default a second | agrees | Unchanged by this spec: firewall leaf-lists, policy address groups, shared router-id warnings, and LLGR handling are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | Ze never starts with a policy | agrees | Preserved: `vpn ipsec` dataplane selector (`kernel`/`vpp`), mismatch checks, boot/startup rules, and rescue config are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | The two 2026-11-26 and 2026-11-29 rows | agrees | Preserved: `vpn ipsec` dataplane selector (`kernel`/`vpp`), mismatch checks, boot/startup rules, and rescue config are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to internal/component/ike/engine/inventory.go; anchored to internal/component/ike/engine/probe.go (+26 more) | By default a long-lived stale route | agrees | Unchanged by this spec: firewall leaf-lists, policy address groups, shared router-id warnings, and LLGR handling are untouched. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to internal/component/ike/engine/register_firewall_observer.go; the // Design: page of internal/component/ike/engine/register_tables.go (+1 more) | Static policy groups hold values without | agrees | Unchanged by this spec: nftables kernel table ownership and address-group rules stay separate from IPsec XFRM/VPP SPDs. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to internal/component/ike/engine/register_firewall_observer.go; the // Design: page of internal/component/ike/engine/register_tables.go (+1 more) | All firewall tables referencing a dynamic | agrees | Unchanged by this spec: nftables kernel table ownership and address-group rules stay separate from IPsec XFRM/VPP SPDs. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to internal/component/ike/engine/register_firewall_observer.go; the // Design: page of internal/component/ike/engine/register_tables.go (+1 more) | Refresh the shared expiry of a | agrees | Unchanged by this spec: nftables kernel table ownership and address-group rules stay separate from IPsec XFRM/VPP SPDs. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to internal/component/ike/engine/register_firewall_observer.go; the // Design: page of internal/component/ike/engine/register_tables.go (+1 more) | The 2026-12-13 cross-table row above is | agrees | Unchanged by this spec: nftables kernel table ownership and address-group rules stay separate from IPsec XFRM/VPP SPDs. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to internal/component/ike/engine/register_firewall_observer.go; the // Design: page of internal/component/ike/engine/register_tables.go (+1 more) | group entries and remaining timeouts across | agrees | Preserved: VPP IPsec `releaseSPD` and OSPFv3 `uninstallLocked` remove their SPD catch-alls last on clean shutdown while never touching foreign state. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | anchored to internal/plugins/ospf/afstrategy_v6.go; the // Design: page of internal/plugins/ospf/rfc8665_tilfa_duplicate_test.go (+11 more) | When a primary link fails, fib-kernel | agrees | Unchanged by this spec: OSPF TI-LFA backup calculation and FIB metrics are unaffected by OSPFv3 proto-89 SPD catch-all entries. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | anchored to internal/plugins/ospf/afstrategy_v6.go; the // Design: page of internal/plugins/ospf/rfc8665_tilfa_duplicate_test.go (+11 more) | Fast-reroute metrics are split by layer: | agrees | Unchanged by this spec: OSPF TI-LFA backup calculation and FIB metrics are unaffected by OSPFv3 proto-89 SPD catch-all entries. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | the // Design: page of internal/plugins/ospf/afstrategy_v6_tag_test.go; anchored to internal/plugins/ospf/show_rib_provider.go (+2 more) | Thomas said (voice-transcribed): "The RIB code | agrees | Unchanged by this spec: Loc-RIB sharding and family parity across external plugins are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | The pipe wins: a command path | agrees | Unchanged by this spec: operational command pipe grammar, `| limit` typing, and table rendering stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | answer of the command before it. | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | When BGP graceful restart is enabled, | agrees | Unchanged by this spec: BGP graceful-restart marker storage does not affect IPsec or OSPFv3 catch-all entries. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | output, a record holding scalar keys | agrees | Unchanged by this spec: operational command pipe grammar, `| limit` typing, and table rendering stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | and `show bgp family` are retired | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | MTU, MAC address, and interface/IP migration | agrees | Unchanged by this spec: interface admin state, MTU, and MAC remain declarative through config commit. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | stay: they change the machine's state | agrees | Unchanged by this spec: interface admin state, MTU, and MAC remain declarative through config commit. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | Each operational subject owns one rich, | agrees | Unchanged by this spec: operational command pipe grammar, `| limit` typing, and table rendering stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | are standard pipe commands across subjects. | agrees | Unchanged by this spec: operational command pipe grammar, `| limit` typing, and table rendering stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | fits the terminal horizontally. Ze uses | agrees | Unchanged by this spec: operational command pipe grammar, `| limit` typing, and table rendering stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | Identity-keyed maps no longer exist in | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | peer-row commands: Carry both fields with | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | Uniform route payload shape and pipe | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | keys declares one default selector: one | agrees | Unchanged by this spec: operational command pipe grammar, `| limit` typing, and table rendering stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | When the one word typed after | agrees | Unchanged by this spec: operational command pipe grammar, `| limit` typing, and table rendering stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | A word left over after a | agrees | Unchanged by this spec: operational command pipe grammar, `| limit` typing, and table rendering stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | Every command declares, for each of | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | key has the BGP address family | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | Before the first release Ze owes | agrees | Unchanged by this spec: no CLI command spelling changes (`show vpn ipsec dataplane policy` adds ``ospf-catch-all`` via `PolicyRole.String()`). |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | A command may not register a | agrees | Unchanged by this spec: operational command pipe grammar, `| limit` typing, and table rendering stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | A configured object whose name is | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | is an IP form and only | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | is pre-processing: it narrows the command's | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | The BGP peers are their own | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | answers the peer rows themselves, a | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | answers the BGP summary as the | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | the state cell of each peer | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | as the peer rows do under | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | Every operational JSON key and every | agrees | Unchanged by this spec: operational command pipe grammar, `| limit` typing, and table rendering stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | The key still accepts peer selectors, | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | Thomas said (voice-transcribed) “we also want | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | selects peers in remote AS 65001. | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | selects a configured name only. A | agrees | Unchanged by this spec: BGP and RIB operational command paths, row schemas, and table layouts are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/plugins/ospf/cmd_pipes.go; the // Design: page of internal/plugins/ospf/limit_kinds.go (+4 more) | A named commit holds announcements through | agrees | Unchanged by this spec: `request commit announce` and `send bgp` semantics are untouched. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | anchored to internal/plugins/ospf/register.go; the // Design: page of internal/plugins/ospf/register_interface_use.go (+5 more) | The token-position rule for operational commands | agrees | Unchanged by this spec: CLI token-position rules and BGP command paths are untouched. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | anchored to internal/plugins/ospf/register.go; the // Design: page of internal/plugins/ospf/register_interface_use.go (+5 more) | The BGP Egress Peer Engineering and | agrees | Unchanged by this spec: CLI token-position rules and BGP command paths are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/plugins/ospf/register.go; anchored to internal/plugins/ospf/yang/ze-ospf-conf.yang): owes a row, a verdict on each of its decision rows | The short form at the edge | agrees | Unchanged by this spec: hierarchical config display, dynamic-group overlap checks, and `-f` guards are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/plugins/ospf/register.go; anchored to internal/plugins/ospf/yang/ze-ospf-conf.yang): owes a row, a verdict on each of its decision rows | A list the printer groups into | agrees | Unchanged by this spec: hierarchical config display, dynamic-group overlap checks, and `-f` guards are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/plugins/ospf/register.go; anchored to internal/plugins/ospf/yang/ze-ospf-conf.yang): owes a row, a verdict on each of its decision rows | A validation hint whose line is | agrees | Unchanged by this spec: hierarchical config display, dynamic-group overlap checks, and `-f` guards are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/plugins/ospf/register.go; anchored to internal/plugins/ospf/yang/ze-ospf-conf.yang): owes a row, a verdict on each of its decision rows | A deactivated list entry never shares | agrees | Unchanged by this spec: hierarchical config display, dynamic-group overlap checks, and `-f` guards are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/plugins/ospf/register.go; anchored to internal/plugins/ospf/yang/ze-ospf-conf.yang): owes a row, a verdict on each of its decision rows | refuses a config name the folder's | agrees | Unchanged by this spec: hierarchical config display, dynamic-group overlap checks, and `-f` guards are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/plugins/ospf/register.go; anchored to internal/plugins/ospf/yang/ze-ospf-conf.yang): owes a row, a verdict on each of its decision rows | of a BGP peer, a group | agrees | Unchanged by this spec: hierarchical config display, dynamic-group overlap checks, and `-f` guards are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/plugins/ospf/register.go; anchored to internal/plugins/ospf/yang/ze-ospf-conf.yang): owes a row, a verdict on each of its decision rows | A BGP configuration where the address | agrees | Unchanged by this spec: hierarchical config display, dynamic-group overlap checks, and `-f` guards are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/plugins/ospf/register.go; anchored to internal/plugins/ospf/yang/ze-ospf-conf.yang): owes a row, a verdict on each of its decision rows | A duplicate watchdog route, or a | agrees | Unchanged by this spec: hierarchical config display, dynamic-group overlap checks, and `-f` guards are untouched. |

## Data Flow (MANDATORY)

### Entry Point
1. `vpn ipsec` config verify / apply (`internal/component/ike/engine/config_verify_commit.go`, `apply.go`) -> `internal/component/ike/engine/unmatched.go` -> `internal/component/ike/dataplane/vpp_policy.go`.
2. OSPFv3 interface open / link-down / restart leftover sweep (`internal/plugins/ospf/ipsec_install.go`, `ipsec_shared.go`) -> `internal/component/ike/dataplane/xfrm_linux.go` (`policyOwners`).

### Transformation Path
1. **VPP `unmatched` path:**
   - Static verify (`verifyStaticBackendCapabilities`) and live commit (`verifyUnmatchedEnforceable`) read `CatchAllUnavailable: false` / `CatchAllSupported() == nil` and accept both `unmatched discard` and `unmatched bypass` when `vpn ipsec interface` is set (still guarding `refuseImplicitDiscard` when unset).
   - `applyConfigLocked` binds `vpn ipsec interface` via `applyPolicyInterface`, skips catch-all on empty config (`RequiresPolicyInterface() && isEmptyIPsecConfig(cfg)`), then runs `assertUnmatched` BEFORE `reconcileSPDPolicies` and peer reconciliation.
   - `installUnmatchedEntries` skips `SADirFwd` when `!dp.RequiresForwardPolicy()`, calling `dp.InstallPolicy` for IPv4 IN, IPv4 OUT, IPv6 IN, and IPv6 OUT at `PriorityUnmatched` (converted by `vppPriority` to `math.MinInt32 = -2147483648`, strictly below max operator `order 2147483647` -> `-2147483647`).
   - On late WAN resolution at startup (`retryPolicyInterface`), after `SetPolicyInterface` succeeds, the engine re-runs `assertUnmatched` BEFORE `retryRefusedSPDPolicies`.
   - On `releaseSPD`, child and operator entries remove first; if `warnSPDLeft` is empty, `removeUnmatched` passes the selector-matched template-free removal (`vppSameSPDSelector`) in IN/OUT for VPP BEFORE `ClearPolicyInterface` / `Close`.
2. **OSPFv3 manual-key path:**
   - In `ipsecInstaller.installLocked`, after `protectSocket` locks out unauthenticated packets on the socket, `buildIPsecCatchAll(ifindex)` installs 3 XFRM policies (`SADirOut`, `SADirIn`, `SADirFwd`, `Src: ::/0`, `Dst: ::/0`, `UpperProto: 89`, `IfIndex: ifindex`, `Action: SPActionDiscard`, `Priority: PriorityUnmatched`, `Role: PolicyRoleOSPFCatchAll`).
   - `installLocked` next installs the interface SAs, then installs `buildIPsecPolicies` (`PROTECT`, `Priority: 0`, `Role: PolicyRoleOSPF`). Because XFRM identifies policies by `(src, dst, dir, upperProto, srcPort, dstPort, ifIndex, ifID)`, `policyOwners.claim` permits `PolicyRoleOSPF` PROTECT (`Priority: 0`) to upsert in kernel while preserving `PolicyRoleOSPFCatchAll` DISCARD inside `policyOwners.finals` (and labeling `PolicyInfo.Displaced` on readback).
   - On `uninstallLocked`, `buildIPsecPolicies` PROTECT removes first (`policyOwners.reinstateFinal` atomically reinstates DISCARD in a single `XfrmPolicyUpdate` so there is zero gap), SAs remove second, and `rec.catchAll` (`PolicyRoleOSPFCatchAll`) removes LAST.
   - Multi-instance OSPFv3 interfaces (`sharedIPsecDataplane`) refcount PROTECT and DISCARD independently (`sharedPolicyKey{dir, ifindex, role}`), and startup `removeLeftoverPoliciesLocked` (`ospfIPsecPolicy`) sweeps orphaned OSPF catch-all entries across restarts by matching template-free XFRM readback (`Action == SPActionDiscard && Priority == PriorityUnmatched && UpperProto == 89 && IfIndex > 0 && IfID == 0 && ::/0 -> ::/0`, since `ReqID == 0`, `Mode == 0`, and `Role == PolicyRoleUnspecified` across restarts).

### Boundaries Crossed
| Boundary | How | Verified |
|---|---|---|
| OSPF plugin -> `ike/dataplane` | `ipsecDataplane` interface (`InstallPolicy` / `RemovePolicyParams`); OSPF never imports `ike/engine` | Yes (compile-time package split) |
| Dataplane -> VPP | GoVPP `IpsecSpdEntryAddDelV2` / `IpsecSpdDump` on `b.spdID` bound to `vpn ipsec interface` | Yes (`ipsec-8-ikev2-child-xfrm.md` `## Facts`) |
| Dataplane -> Kernel XFRM | Netlink `XfrmPolicyUpdate` / `XfrmPolicyDel` gated by `policyOwners` | Yes (`xfrm_linux.go`, `policy_final.go`) |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/ike/` (`IpsecSpdEntryAddDelV2`, `XfrmPolicyUpdate`, `PolicyRole`, `policyRoleNames`, `ListPolicies`, `Displaced`) and `internal/plugins/ospf/` (`buildIPsecPolicies`, `ipsecDataplane`) across producers, CLI renderers (`cmd/show_dataplane.go`), and callers. No wire format, GoVPP `.ba.go` struct, Linux netlink attribute, YANG schema, or external RPC message changes: VPP `IpsecSpdEntryV2` (`Priority: int32`), Linux `netlink.XfrmPolicy`, and `PolicyInfo` JSON (`Role` string via `PolicyRole.String()`, rendered by `cmd/show_dataplane.go`) already transport every field unchanged; only one internal enum value (`PolicyRoleOSPFCatchAll` -> `"ospf-catch-all"`) is added to the closed Go table `policyRoleNames`.

| Wire | Role (writer / reader) | Carrier | Source evidence | Disposition |
|---|---|---|---|---|
| VPP `ipsec_spd_entry_add_del_v2` / `ipsec_spd_dump` | writer / reader | `internal/component/ike/dataplane/vpp_policy.go`, `vpp_readback.go` <-> `src/vnet/ipsec/ipsec_api.c` (VPP v26.06) | Existing `ipsec_types.IpsecSpdEntryV2` (`Priority: int32`, `Policy: BYPASS\|DISCARD`); no struct change | Preserved unchanged; maps `PriorityUnmatched` <-> `math.MinInt32` |
| Linux `XFRM_MSG_UPDPOLICY` / `XFRM_MSG_DELPOLICY` | writer / reader | `internal/component/ike/dataplane/xfrm_linux.go` <-> `net/xfrm/xfrm_user.c` (Linux v7.3) | Existing `netlink.XfrmPolicy` (`Proto: 89`, `Ifindex`, `Action: BLOCK`, `Priority: PriorityUnmatched`) | Preserved unchanged |
| `show vpn ipsec dataplane policy` JSON (`PolicyInfo.Role` / `Displaced`) | writer | `internal/component/ike/dataplane/policy_role.go` (`policyRoleNames`) | Additive enum entry `PolicyRoleOSPFCatchAll` (`"ospf-catch-all"`); `DisplacedFinalEntry` fields unchanged | Backwards-compatible additive enum string |
| `show vpn ipsec dataplane policy` JSON (`PolicyInfo.Role` / `Displaced`) | reader | `internal/component/ike/cmd/show_dataplane.go` (`dp.ListPolicies()`, `p.Displaced.Role.String()`) & CLI/API JSON callers | Renders `PolicyInfo.Role` and `Displaced.Role.String()` verbatim | Preserved unchanged |

### Architectural Verification
| Check | Holds? | Evidence |
|---|---|---|
| No bypassed layers | Yes | VPP catch-all uses `installUnmatched` / `removeUnmatched` -> `InstallPolicy`; OSPF catch-all uses `ipsecDataplane.InstallPolicy` / `RemovePolicyParams` -> `xfrmBackend`. |
| No unintended coupling | Yes | `internal/plugins/ospf` never imports `ike/engine`; `PolicyRoleOSPFCatchAll` lives cleanly in ungated `ike/dataplane`. |
| No duplicated functionality | Yes | Reuses `spdCatchAllEntries` (engine) and `policyOwners.yieldFinal` / `reinstateFinal` (XFRM ledger). |
| Exact or refuse | Yes | Invalid catch-all dispositions still fail; non-zero kernel `IfIndex` still refused on VPP (`vppRefuseKernelIfIndex`). |

## Key Insights

- `vppPriority(math.MaxUint32)` today returns `-2147483647`, tying with operator `order 2147483647`. Because VPP patch `0109` resolves equal priorities by preferring DISCARD over BYPASS, mapping `PriorityUnmatched` (`p > math.MaxInt32`) to `math.MinInt32` (`-2147483648`) is mandatory so operator `order 2147483647` BYPASS rules strictly outrank `unmatched discard`.
- XFRM holds at most one policy per `(selector, direction, ifIndex, ifID)`, regardless of priority. Because OSPF's catch-all carries `Role: PolicyRoleOSPFCatchAll` (`finalEntry == true`), adding it to `policy_final.go` gives atomic install-and-reinstate transitions with zero cleartext race window and accurate `PolicyInfo.Displaced` reporting automatically.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validation |
|---|---|---|---|---|
| A-1 | On VPP v26.06 with patches `0106`/`0109`, unmatched outbound traffic drops (`IPSec policy (no match)`) and unmatched non-ESP/AH/IKE inbound cleartext passes unless an explicit final entry (`DISCARD` or `BYPASS`) is present | Verified in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` `## Facts` lines 23–28 & 31 and `third_party/vpp-patches-v26.06/README.md` | Traffic behavior differs under `unmatched discard` | Live `ze-vpp-deployment` probe in `vppevidencecleartext.go` (`TestVPPRealCleartextProbe`) |
| A-2 | VPP orders SPD chains by descending `int32` priority; mapping `PriorityUnmatched` to `math.MinInt32` (`-2147483648`) ranks strictly below all valid operator `order` (`1..2147483647` -> `-1..-2147483647`) | Measured VPP SPD priority sorting in `vpp_policy.go` (`vppPriority` comment) & `ipsec-8-ikev2-child-xfrm.md` | Operator `order 2147483647` ties catch-all | `TestVPPPriorityUnmatchedRanksBelowMaxOperatorOrder` + `vpp_policy.go` / `vpp_readback.go` unit tests |
| A-3 | An OSPF proto-89 per-interface catch-all `{::/0, ::/0, proto 89, ifindex N, if_id 0}` is disjoint from IKE's node-wide catch-all `{::/0, ::/0, proto 0, ifindex 0, if_id 0}` and survives IKE release | Verified in `internal/component/ike/dataplane/policy_owner.go` (`policyKey`) and `xfrm_linux.go` | XFRM collides across `upperProto` / `ifIndex` | `TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease` on Linux netns |
| A-4 | OSPF PROTECT policies (`Priority: 0`) strictly outrank `PriorityUnmatched` and trigger `policyOwners.yieldFinal` / `reinstateFinal` when sharing the `(proto 89, ifindex)` selector | Verified in `internal/plugins/ospf/ipsec_install.go` (`buildIPsecPolicies`) & `policy_final.go` | PROTECT fails `claim` or removes DISCARD on teardown | `TestRFC4301OSPFv3FinalSPDEntryInstalledFirstRemovedLast` + Linux XFRM integration test |

### Risks
| ID | Risk | Early signal | Mitigation |
|---|---|---|---|
| R-1 | `removeUnmatched` sends `SPActionBypass` to delete a previously installed `SPActionDiscard` on VPP (`vpp_policy.go` compares full struct including `Policy` action) | `releaseSPD` logs VPP delete error on teardown under `unmatched discard` | In `vppBackend.recordedEntry`, match template-free entries by selector (`vppSameSPDSelector`), or have `engine.removeUnmatched` send the last applied action; do both so `recordedEntry` and engine stay consistent |
| R-2 | Empty `vpn ipsec {}` config on VPP attempts `installUnmatched` with no `vpn ipsec interface` set | `applyConfigLocked` fails when removing/omitting `vpn ipsec` on VPP | Skip/tear down VPP catch-all cleanly when `dp.RequiresPolicyInterface() && isEmptyIPsecConfig(cfg)` (`apply.go`) |
| R-3 | Enabling `CatchAllSupported() == nil` causes `placeXFRMInterfaceEntries` to treat VPP as having XFRM `if_id` SPDs and log `warnNoInterfaceCatchAll` / run `vti` logic | `placeXFRMInterfaceEntries` sees `catchAllUnsupported(dp) == nil` on VPP | Guard `placeXFRMInterfaceEntries` with `noIfIDSPD := dp.RequiresPolicyInterface() \|\| catchAllUnsupported(dp) != nil` (skipping `PolicyRoleInterfaceCatchAll` cleanly without warning when `RequiresPolicyInterface()`) |
| R-4 | Multiple OSPFv3 instances on one interface refcount PROTECT and DISCARD in one `sharedPolicyKey{dir, ifindex}` slot, or `ospfIPsecPolicy` misses template-free DISCARD leftovers (`ReqID == 0, Mode == 0`) on restart | Second instance clobbers/deletes active DISCARD or leftover `DISCARD` remains after kill | Add `role dataplane.PolicyRole` to `sharedPolicyKey`, and in `ospfIPsecPolicy` match template-free `Action == SPActionDiscard && Priority == PriorityUnmatched && UpperProto == 89 && IfIndex > 0 && IfID == 0 && ::/0 -> ::/0` alongside `hasOSPFMarks` PROTECT policies |

## Blast Radius

| Question | Answer |
|---|---|
| What breaks if this is wrong? | VPP WAN traffic dropped unexpectedly on empty/mis-ordered config, or OSPFv3 proto-89 DISCARD missing/orphaned across instance reloads. |
| How is it reverted? | Single commit revert (`71c1a08846`+ baseline untouched); `pkg/` unchanged. |
| Who else touches this path? | `internal/component/ike/{dataplane,engine}` and `internal/plugins/ospf`; VPP backend remains gated behind `ze_vpp` (post-release). |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|---|---|---|---|
| `vpn ipsec unmatched discard \| bypass` on VPP | → | `applyConfigLocked` -> `installUnmatched` -> `vppBackend.InstallPolicy` | `TestVPPUnmatchedDiscardAcceptedAtVerifyAndApplied`, `test/ipsec/ipsec-vpp-unmatched-discard.ci`, live `TestVPPRealCleartextProbe` |
| OSPFv3 interface `ipsec` manual key | → | `ipsecInstaller.installLocked` -> `buildIPsecCatchAll` -> `xfrmBackend` + `policyOwners` | `TestRFC4301OSPFv3FinalSPDEntryInstalledFirstRemovedLast`, `TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease`, `test/ospfv3/ospfv3-ipsec-config.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|---|---|---|---|
| AC-1 | VPP backend, `vpn ipsec` active with `interface <wan>` | The bound VPP SPD holds IN+OUT final entries (`PriorityUnmatched` -> `math.MinInt32`) for both IPv4 and IPv6, installed before operator/Child entries and removed last on `releaseSPD`; `ListPolicies` reports them with `PolicyRoleCatchAll` and `Priority == int(PriorityUnmatched)` | No `SADirFwd` entry on VPP (`!dp.RequiresForwardPolicy()`) |
| AC-2 | VPP backend, `unmatched discard` | Accepted cleanly by `ze config validate`, commit, reload, and start (`verifyUnmatchedEnforceable`, `verifyStaticBackendCapabilities`), and `TestVPPBackendCapabilitiesStatic` verifies `CatchAllUnavailable == false` | `unmatched bypass` remains accepted and installs BYPASS on the bound VPP SPD |
| AC-3 | Live VPP `v26.06` (`ze-vpp-deployment`), unmatched packet hitting bound WAN SPD | Under `unmatched discard`, unmatched inbound cleartext is dropped by VPP (`IPSec policy discard`); under `unmatched bypass`, non-IPsec WAN cleartext passes | Empty `vpn ipsec {}` config on VPP installs no SPD and leaves no orphan catch-all |
| AC-4 | OSPFv3 RFC 4552 manual keys on interface `ethN`, no `vpn ipsec` block | XFRM holds Out/In/Fwd proto-89 `PolicyRoleOSPFCatchAll` DISCARD entries scoped to `ethN`'s `IfIndex` (`PriorityUnmatched`), installed before SAs/PROTECT and removed last; non-OSPF traffic on `ethN` and plain OSPF interfaces stay unaffected | Cleartext traffic outside `(IfIndex, proto 89)` per owner ruling (`3b485fdeef`) |
| AC-5 | OSPFv3 manual keys + `vpn ipsec` active, then IKE releases (`releaseSPD`) or multi-instance OSPF shares `ethN` | OSPF proto-89 final DISCARD entry persists across IKE `releaseSPD` and stays refcounted (`sharedPolicyKey` with `role`) until the last OSPFv3 instance closes `ethN`; orphaned `PolicyRoleOSPFCatchAll` entries from a prior killed Ze are swept on startup | None |
| AC-6 | Clean shutdown (`releaseSPD`, `Close`, OSPFv3 `onInterfaceDown`) or rollback | Zero Ze final catch-all entries remain in VPP or kernel XFRM | None |
| AC-7 | `standards/rfc/short/rfc4301.md` & RFC tests | `RFC4301-4.4.1-3` has `{partial}` removed with positive + negative tagged tests and `./le rfc record` discrimination proofs across XFRM, VPP, and OSPF SPDs; both paths removed from `RFC4301-5.2-1` and `RFC4301-5.2-9` `{gap}` text (`./le rfc check` green) | Only the pre-existing `unmatched bypass` / start-up-failure operator-choice clause in `5.2-1` / `5.2-9` stays as written |

## End-to-End User Stories

1. **VPP operator enabling default-deny IPsec:** Configures `interface backend vpp`, `vpn ipsec backend vpp`, `vpn ipsec interface wan0`, and `vpn ipsec unmatched discard`; commit succeeds without error, VPP SPD drops unmatched inbound packets on `wan0`, and `show vpn ipsec dataplane policy` lists the IN/OUT `catch-all` entries.
2. **OSPFv3 manual-key operator:** Configures `protocols ospf ipv6 interface eth0 ipsec ...` without any `vpn ipsec` block; FRR `ospf6d` adjacency reaches Full, kernel XFRM holds the `ospf` PROTECT + displaced `ospf-catch-all` DISCARD entries on `eth0` proto 89, non-OSPF traffic on `eth0` continues uninterrupted, and shutting down OSPF leaves zero leaked XFRM policies.

## 🧪 TDD Test Plan

### Unit Tests
| Test | File/Package | Validates | Status |
|---|---|---|---|
| `TestVPPPriorityUnmatchedRanksBelowMaxOperatorOrder` | `internal/component/ike/dataplane` | AC-1 (`PriorityUnmatched` -> `math.MinInt32`, readback `int(PriorityUnmatched)`) | |
| `TestRFC4301VPPFinalSPDEntryHonorsUnmatchedLeaf` | `internal/component/ike/dataplane` | AC-1, AC-7 (RFC4301-4.4.1-3 positive VPP `DISCARD`/`BYPASS` catch-all install + selector removal) | |
| `TestRFC4301VPPFinalSPDEntryRefusesInvalidDisposition` | `internal/component/ike/dataplane` | AC-7 (RFC4301-4.4.1-3 negative VPP invalid disposition refused before VPP write) | |
| `TestVPPBackendCapabilitiesStatic` (updated) | `internal/component/ike/dataplane` | AC-2 (`CatchAllUnavailable == false`) | |
| `TestVPPUnmatchedDiscardAcceptedAtVerifyAndApplied` | `internal/component/ike/engine` | AC-1, AC-2 (commit verify accepts `unmatched discard`, `installUnmatched` sends IN+OUT without FWD) | |
| `TestVPPFinalEntryInstalledFirstRemovedLastAndEmptyConfigCleanup` | `internal/component/ike/engine` | AC-1, AC-6 (`placeXFRMInterfaceEntries` skipped on `RequiresPolicyInterface`, `removeUnmatched` skips `SADirFwd`, late-WAN retry, empty-config teardown) | |
| `TestRFC4301OSPFv3FinalSPDEntryInstalledFirstRemovedLast` | `internal/plugins/ospf` | AC-4, AC-7 (RFC4301-4.4.1-3 positive OSPF proto-89 DISCARD installed first, removed last) | |
| `TestRFC4301OSPFv3FinalSPDEntryRefusesFailedCatchAll` | `internal/plugins/ospf` | AC-7 (RFC4301-4.4.1-3 negative OSPF keeps interface down without PROTECT if DISCARD fails) | |
| `TestOSPFv3SharedDataplaneRefcountsCatchAllAndSweepsLeftovers` | `internal/plugins/ospf` | AC-5, AC-6 (`sharedPolicyKey` with `role` + `removeLeftoverPoliciesLocked` for `PolicyRoleOSPFCatchAll`) | |

### Functional & Integration Tests
| Test | Location | End-User Scenario | Status |
|---|---|---|---|
| Daemon VPP `unmatched discard` config & reload proof | `test/ipsec/ipsec-vpp-unmatched-discard.ci`, `test/ipsec/ipsec-dataplane-selector-novpp.ci`, `test/ipsec/ipsec-unmatched-default-discard-said-at-start.ci` | AC-1, AC-2: end-to-end daemon verify/commit under `vpn ipsec backend vpp` with `unmatched discard` | |
| Daemon OSPFv3 manual-key IPsec proof | `test/ospfv3/ospfv3-ipsec-config.ci`, `test/ospfv3/ospfv3-ipsec-doctor.ci` | AC-4: end-to-end OSPFv3 manual-key daemon config, status, and teardown | |
| `TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease` | `internal/plugins/ospf/rfc4301_ospf_final_entry_integration_linux_test.go` | AC-4, AC-5, AC-6: Linux netns XFRM readback verifying PROTECT + displaced `PolicyRoleOSPFCatchAll`, survival across IKE `releaseSPD`, non-OSPF traffic pass, and clean teardown | |
| `TestVPPRealCleartextProbe` (`runCleartextProbe` extension) | `internal/le/test/deployment/vppevidencecleartext.go` | AC-3: live VPP `v26.06` verifies `unmatched discard` drops unmatched inbound cleartext while `unmatched bypass` passes it | |
| Scoped Linux integration & CI suites | `./le test integration pkg path ./internal/component/ike/dataplane`, `./le test integration pkg path ./internal/plugins/ospf`, `./le test ci ipsec`, `./le test ci ospfv3` | AC-1..AC-6 on Linux kernel | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|---|---|---|---|---|
| `ospf-ipsec-frr` and `ospf-ipsec-ah-frr` | `test/interop/scenarios/` | FRR `ospf6d` | Manual-key ESP/AH OSPFv3 adjacency forms and keeps clean XFRM SPD with `PolicyRoleOSPFCatchAll` | |

## Integration Checklist

| Surface | Applicable | File / Reason |
|---|---|---|
| YANG schema & validation | Yes | No YANG grammar change; static & commit verify in `register_vpp.go`, `config_verify_commit.go`, `unmatched.go` updated to accept `unmatched discard` on `vpp` |
| CLI grammar & help | N-A | Existing `vpn ipsec unmatched` and `show vpn ipsec dataplane policy` (`PolicyRole.String()` renders `"ospf-catch-all"` + `Displaced` automatically) |
| CLI completion | N-A | No new verbs or keys |
| Functional & RFC tests | Yes | `test/ipsec/ipsec-vpp-unmatched-discard.ci`, `test/ospfv3/ospfv3-ipsec-config.ci`, unit/integration tests above, `./le rfc record` discrimination records for `RFC4301-4.4.1-3`, and live VPP `ze-vpp-deployment` proof |
| Environment variables | N-A | None |
| Doctor check & diagnostic codes | Yes | `answerSPDInstall` (`doctor-ipsec-spd-catch-all-missing`) and `codeOSPFv3IPsecEntryLeft` continue reporting refused VPP catch-all or stuck OSPF catch-all cleanly |
| Prometheus metrics | Yes | Existing `ze_ospfv3_ipsec_*` policy counters remain `1` for `in`/`out`/`fwd` per protected interface |
| RFC compliance (`standards/rfc/`) | Yes | Remove `{partial}` from `RFC4301-4.4.1-3`, narrow `RFC4301-5.2-1` and `RFC4301-5.2-9`, record discrimination mutants (`./le rfc record`), run `./le rfc check` |

## Documentation Update Checklist

| # | Document | Applicable | File / Phase / Reason |
|---|---|---|---|
| 1 | Architecture docs | Yes | Done in `696a90b448` (`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `ipsec-3-data-model.md`, `ipsec-dataplane-inspection.md`, `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md`) + `docs/architecture/testing/interop.md` (5 `probe-catchall-*` rows added in Closure Commit A2) |
| 2 | User guides | Yes | Done in `696a90b448` (`docs/guide/ipsec.md`, `docs/guide/vpp.md`) + `docs/guide/ospf.md` (3 `ospf-catch-all` DISCARD entries documented in Closure Commit A2); `docs/guide/dataplane-features.md` owed `./le doc yang-contract update` in main thread before Commit A2 |
| 3 | RFC summaries | Yes | Done in `696a90b448` (`standards/rfc/short/rfc4301.md` `RFC4301-4.4.1-3`, `5.2-1`, `5.2-9`, plus `RFC4301-4.4.1-3` audit/discrimination records) |
| 4 | Source anchors | Yes | Verified via `./le doc check all` (all source anchors pass; only `docs/guide/dataplane-features.md` generator drift + sandboxed `../wiki`/`../gh-pages`) and `./le spec citation check` (0 warnings for `spec-ipsec-spd-final-discard-vpp-ospf`) |

## Public Pages

| Page | Updated in | Why |
|---|---|---|
| `docs/guide/ipsec.md` | `696a90b448` (Commit A) | Lift `unmatched bypass` restriction on VPP (`Configuration` & `Traffic no entry matches`), document `ospf-catch-all` policy role |
| `docs/guide/vpp.md` | `696a90b448` (Commit A) | Document bound WAN SPD `catch-all` (`unmatched discard` default or `unmatched bypass`) in `IPsec on VPP` |
| `docs/guide/ospf.md` | Closure Commit A2 | Document 3 `ospf-catch-all` `DISCARD` entries installed beneath the 3 protocol-89 `PROTECT` policies on OSPFv3 IPsec interfaces |
| `docs/architecture/testing/interop.md` | Closure Commit A2 | Document the 5 `probe-catchall-*` checks and anchors in the `runCleartextProbe` table |
| `docs/guide/dataplane-features.md` | Owed before Commit A2 | `./le doc yang-contract update` flagged by `./le doc check all` (prose checked manually; generator run owed to main thread) |

## Design presentation

### What changes
1. **VPP bound-interface catch-all:** Flip `CatchAllSupported()` -> `nil` and `CatchAllUnavailable: false`, map `PriorityUnmatched` -> `math.MinInt32`, skip `SADirFwd` on backends with `!RequiresForwardPolicy()`, guard `placeXFRMInterfaceEntries` with `RequiresPolicyInterface()`, match template-free deletes by selector in `recordedEntry`, and handle empty-config / late-WAN retries in `apply.go`.
2. **OSPFv3 proto-89 catch-all:** Add `PolicyRoleOSPFCatchAll` to `policy_role.go` and `policy_final.go`; install `{::/0, ::/0, proto 89, ifindex, SPActionDiscard, PriorityUnmatched}` first and remove last in `ipsec_install.go`; include `role` in `sharedPolicyKey` and extend `ospfIPsecPolicy` (`removeLeftoverPoliciesLocked`) to sweep orphaned template-free proto-89 `DISCARD` policies across restarts.
3. **Proofs, RFC closure & docs:** Add `test/ipsec/ipsec-vpp-unmatched-discard.ci`, unit, Linux XFRM integration, and live `ze-vpp-deployment` tests; record `RFC4301-4.4.1-3` positive/negative discrimination records (`./le rfc record`), close `{partial}` / `{gap}` notes in `standards/rfc/short/rfc4301.md`, and update IPsec/OSPF/VPP docs.

### Before and after
- **Before:** VPP `unmatched discard` is refused at validate, commit, reload, and start, installing no final SPD entry; OSPFv3 RFC 4552 manual keying installs only `PROTECT` entries with no final DISCARD entry beneath them when no `vpn ipsec` block runs.
- **After:** VPP honors `unmatched discard` and `unmatched bypass` on its bound WAN SPD (`IN`+`OUT` at `math.MinInt32`), OSPFv3 installs a proto-89 per-interface `DISCARD` catch-all beneath its `PROTECT` entries (atomic swap via `policyOwners` and independent refcounting), and `RFC4301-4.4.1-3` is wholly met and tested.

### Alternatives set aside
- **Node-wide DISCARD (`proto 0, ifindex 0`) for OSPFv3 alone:** Rejected by owner ruling (`3b485fdeef`, 2026-12-27) because OSPFv3 manual keying without `vpn ipsec` would drop all cleartext traffic on the router.
- **Keeping `PriorityUnmatched` clamped at `-2147483647`:** Rejected because operator `order 2147483647` ties at `-2147483647` and loses to `DISCARD` under VPP patch `0109`.

### Documents departed from

1. **`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`SPD dispositions` & `Decisions`):**
   - **Before:** `"VPP has no node-wide SPD (CatchAllSupported returns dataplane.ErrNoNodeWideSPD), so it installs no node-wide catch-all yet. config verify refuses unmatched discard when the loaded backend's CatchAllSupported (dataplane.CatchAllInstaller) says no..."`, `"A backend whose CatchAllSupported answers dataplane.ErrNoNodeWideSPD (VPP) keeps no if_id SPD and gets no interface catch-all."`, and `"This lifetime is the IKE engine's SPD only: OSPFv3 RFC 4552 manual keying (internal/plugins/ospf/ipsec_install.go) installs its own SAs and transport policies with no catch-all, and they are not released by the IKE engine."`
   - **After:** VPP's `CatchAllSupported()` returns `nil` (`CatchAllUnavailable: false`) for its bound WAN SPD (still skipping `SADirFwd` and XFRM `if_id` entries via `RequiresForwardPolicy()` and `placeXFRMInterfaceEntries`'s `RequiresPolicyInterface()` guard), accepting both `unmatched discard` and `unmatched bypass` while continuing to enforce the `vpn ipsec interface` binding and start-up doctor reporting; OSPFv3 RFC 4552 manual keying installs its own per-interface proto-89 `PolicyRoleOSPFCatchAll` final `DISCARD` entry managed independently of IKE's `releaseSPD`.
2. **`docs/guide/ipsec.md` (`Configuration`) and `docs/guide/vpp.md` (`IPsec on VPP`):**
   - **Before:** `vpn ipsec unmatched bypass must be set (VPP has no node-wide catch-all SPD).` and `unmatched bypass` listed as a required capability limit under `vpn ipsec backend vpp`.
   - **After:** Both `unmatched discard` (default, subject to `refuseImplicitDiscard` bypass safety) and `unmatched bypass` are accepted on VPP and enforced on the bound WAN SPD (`IN` and `OUT`).
3. **`docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` (`Decisions`) and `standards/rfc/short/rfc4301.md` (`Compliance Checklist`):**
   - **Before:** `"Three interface-scoped protocol-89 policies: out, in and forward, each with source and destination ::/0."` (no catch-all beneath them); `"A leftover is known by marks that no other part of Ze sets... A policy of OSPF protects, sits in no socket, and has the whole selector that buildIPsecPolicies makes"` (`SPActionProtect` + `hasOSPFMarks(ReqID, Mode)`); `RFC4301-4.4.1-3` carries `{partial}` and `RFC4301-5.2-1` / `5.2-9` list VPP and OSPF as open `{gap}` paths.
   - **After:** OSPFv3 manual keying installs `{::/0, ::/0, proto 89, ifindex}` `SPActionDiscard` first (`PolicyRoleOSPFCatchAll`, `PriorityUnmatched`) and removes it last via `policyOwners` (`yieldFinal` / `reinstateFinal`); `sharedIPsecDataplane` keys `policies` with `role` for multi-instance refcounting; `ospfIPsecPolicy` sweeps orphaned template-free `DISCARD` entries (`Action == SPActionDiscard && Priority == PriorityUnmatched && UpperProto == 89 && IfIndex > 0 && IfID == 0 && ::/0 -> ::/0`, since kernel readback across restarts reports `ReqID == 0`, `Mode == 0`, `Role == PolicyRoleUnspecified`); `RFC4301-4.4.1-3` is whole with VPP + OSPF + XFRM records, and both paths are closed in `5.2-1` / `5.2-9`.

### Choices for Thomas
None — both design choices (`R-1` OSPFv3 proto-89 per-interface DISCARD scope and VPP honoring `unmatched`) were already decided by Thomas on `2026-12-27` (`3b485fdeef`).

## Implementation Steps

### Phase 1: Dataplane & Policy Ledger (`internal/component/ike/dataplane`)
- [x] Add `PolicyRoleOSPFCatchAll` (`"ospf-catch-all"`) to `policy_role.go` and admit it in `policy_final.go` (`finalEntry`), keeping `catchAllYieldsToICMPErrorCheck` limited to `PolicyRoleCatchAll`/`PolicyRoleInterfaceCatchAll`
- [x] In `vpp_policy.go`, `vpp_readback.go`, and `register_vpp.go`: set `CatchAllSupported()` -> `nil` and `CatchAllUnavailable: false`; map `PriorityUnmatched` (`p > math.MaxInt32`) <-> `math.MinInt32`; match template-free entries by `vppSameSPDSelector` in `recordedEntry`
- [x] Update `vpp_capabilities_test.go` and add unit tests (`TestVPPPriorityUnmatchedRanksBelowMaxOperatorOrder`, `TestRFC4301VPPFinalSPDEntryHonorsUnmatchedLeaf`, `TestRFC4301VPPFinalSPDEntryRefusesInvalidDisposition`)

### Phase 2: IKE Engine Catch-All on VPP (`internal/component/ike/engine`)
- [x] Update `unmatched.go` (`installUnmatchedEntries` and `removeUnmatched` skip `SADirFwd` when `!dp.RequiresForwardPolicy()`), `unmatched_xfrm_interface.go` (`placeXFRMInterfaceEntries` checks `dp.RequiresPolicyInterface()`), and `apply.go` (empty-config cleanup + late-WAN `unmatchedRefused` retry in `retryPolicyInterface`)
- [x] Update `backend_selector*_test.go` and add `TestVPPUnmatchedDiscardAcceptedAtVerifyAndApplied`, `TestVPPFinalEntryInstalledFirstRemovedLastAndEmptyConfigCleanup`, and `test/ipsec/ipsec-vpp-unmatched-discard.ci`

### Phase 3: OSPFv3 Proto-89 Final DISCARD (`internal/plugins/ospf`)
- [x] Add `buildIPsecCatchAll(ifindex)` (`PolicyRoleOSPFCatchAll`, `SPActionDiscard`, `PriorityUnmatched`, `UpperProto: 89`, Out/In/Fwd) installed first after `protectSocket` and removed last in `uninstallLocked`
- [x] Extend `sharedPolicyKey` with `role` and update `ospfIPsecPolicy` (`removeLeftoverPoliciesLocked`) to match template-free OSPF `DISCARD` selectors directly (`Action == SPActionDiscard && Priority == PriorityUnmatched && UpperProto == 89 && IfIndex > 0 && IfID == 0 && ::/0 -> ::/0`) alongside `SPActionProtect` + `hasOSPFMarks`
- [x] Pass `TestRFC4301OSPFv3FinalSPDEntryInstalledFirstRemovedLast`, `TestRFC4301OSPFv3FinalSPDEntryRefusesFailedCatchAll`, `TestOSPFv3SharedDataplaneRefcountsCatchAllAndSweepsLeftovers`, `TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease`, `test/ospfv3/ospfv3-ipsec-config.ci`, and `ospf-ipsec-frr` / `ospf-ipsec-ah-frr` interop

### Phase 4: Live VPP `v26.06` Proof, RFC Records, and Documentation
- [x] Run `TestVPPRealCleartextProbe` and `TestVPPRealCleartextCatchAllProbe` (`internal/le/test/deployment/vppevidencecleartext.go`) verifying VPP `unmatched discard` drops unmatched inbound cleartext and `unmatched bypass` passes it (`ze-vpp-deployment`)
- [x] Run `./le rfc record` on all new `RFC4301-4.4.1-3` tags, update `standards/rfc/short/rfc4301.md` (`RFC4301-4.4.1-3`, `5.2-1`, `5.2-9`), verify `./le rfc check`, and update `ipsec-8-ikev2-child-xfrm.md`, `ipsec-3-data-model.md`, `ipsec-dataplane-inspection.md`, `ospf-ext-16-ipsec-auth.md`, `docs/guide/{ipsec,vpp,ospf}.md`, `docs/architecture/testing/interop.md`

## Design Insights

- Mapping `PriorityUnmatched` (`0x80000000`) -> `math.MinInt32` (`-2147483648`) at the VPP boundary preserves strict ordering below max operator order `2147483647` (`-2147483647`) without altering VPP's `i32` SPD priority field or colliding with equal-priority discard-wins rules under VPP patch `0109`.
- Keying `sharedIPsecDataplane.policies` by `(ifindex, proto, src, dst, dir, role)` prevents `PolicyRoleOSPFCatchAll` and `PolicyRoleOSPF` (identical `::/0 -> ::/0` proto 89 selectors) from sharing a refcount slot and prematurely removing the DISCARD barrier while PROTECT is still held, and matching leftover kernel `DISCARD` entries by selector/priority/ifindex survives kernel `ReqID`/`Mode` erasure on restart.

## Known Limitations

- OSPF RFC 4552 manual-keyed IPsec remains Linux kernel XFRM-only (`defaultDataplaneSource`); VPP OSPF continues rejecting/disabling `ospf` manual-key XFRM ifindices via `vppRefuseKernelIfIndex`.

## RFC Documentation (Scope: protocol)
- [x] Quote RFC 4301 Section 4.4.1 above `buildIPsecCatchAll` and each new catch-all path, and name the section at callers (`ai/rules/rfc-compliance.md`).

## Checklist

### Pre-Spec Verification (before the design is presented)
- [x] A-1 to A-4 validated against `ipsec-8-ikev2-child-xfrm.md` `## Facts` & producing code
- [x] Existing Mechanisms re-checked against HEAD (`71c1a08846`)

### Goal Gates (MUST pass)
- [x] Every AC has its test
- [x] `RFC4301-4.4.1-3` whole, both polarities across XFRM, VPP, and OSPF SPDs, records verified via `./le rfc check`

### TDD
- [x] Tests written & verified FAIL -> PASS
- [x] Scoped unit & integration suites pass (`internal/component/ike/dataplane`, `internal/component/ike/engine`, `internal/plugins/ospf`, `internal/le/test/deployment`)
- [x] Live VPP `ze-vpp-deployment` proof passes on Linux (`Rex Claude`)
- [x] Interop `ospf-ipsec-frr` / `ospf-ipsec-ah-frr` pass (`./le test integration interop`)

---

## Implementation Summary

### What Was Implemented
- **Dataplane & VPP Bound-WAN Catch-All (`internal/component/ike/dataplane/`):**
  - Added `PolicyRoleOSPFCatchAll` (`"ospf-catch-all"`) in `policy_role.go` and permitted it in `finalEntry` (`policy_final.go`), keeping `catchAllYieldsToICMPErrorCheck` scoped to `PolicyRoleCatchAll` and `PolicyRoleInterfaceCatchAll`.
  - Flipped `CatchAllUnavailable: false` (`register_vpp.go`, `init()`) and `CatchAllSupported()` -> `nil` (`vpp_policy.go`), mapped `PriorityUnmatched` (`0x80000000`) <-> `math.MinInt32` in `vppPolicyPriority` / `priorityFromVPP` (`vpp_policy.go`, `vpp_readback.go`), matched template-free policies by `vppSameSPDSelector` in `recordedEntry`, and enforced `vppRefuseKernelIfIndex` (`IfIndex == 0` for VPP WAN SPD entries).
- **IKE Engine Catch-All on Bound-Interface Backends (`internal/component/ike/engine/`):**
  - Updated `installUnmatchedEntries` and `removeUnmatched` in `unmatched.go` with `omitsCatchAllForward` (`!dp.RequiresForwardPolicy()`) so VPP skips the redundant `SADirFwd` entry and installs `IN` + `OUT` `DISCARD`/`BYPASS` catch-all policies on the bound WAN SPD.
  - Guarded `placeXFRMInterfaceEntries` (`unmatched_xfrm_interface.go`) behind `!dp.RequiresPolicyInterface()` and updated `apply.go` (`applyConfigLocked` empty-config catch-all teardown on `RequiresPolicyInterface()` backends and `retryPolicyInterface` asserting unmatched + retrying refused SPD policies when the WAN interface appears).
- **OSPFv3 RFC 4552 Per-Interface Protocol-89 DISCARD (`internal/plugins/ospf/`):**
  - Added `buildIPsecCatchAll` (`ipsec_install.go`) installing three interface-scoped protocol-89 `PolicyRoleOSPFCatchAll` `SPActionDiscard` policies (`out`, `in`, `fwd`) at `PriorityUnmatched` first beneath `PolicyRoleOSPF` `PROTECT` policies (`installLocked`) and removing `PROTECT` -> SAs -> `ospf-catch-all` last (`uninstallLocked`, `removeLocked`).
  - Added `role` to `sharedPolicyKey` (`ipsec_shared.go`) so multi-AF OSPFv3 instances refcount `PolicyRoleOSPF` and `PolicyRoleOSPFCatchAll` separately on overlapping `::/0` proto-89 selectors, and extended `ospfIPsecPolicy` / `removeLeftoverPoliciesLocked` to recognize template-free leftover OSPF `DISCARD` entries (`Action == SPActionDiscard && Priority == PriorityUnmatched && UpperProto == 89 && IfIndex > 0 && IfID == 0 && ::/0 -> ::/0`).
- **Live VPP Probe, Tests, RFC Records, and News Fragment:**
  - Extended `internal/le/test/deployment/vppevidencecleartext.go` (`runCatchAllProbe`) and `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go` (`TestVPPRealCleartextCatchAllProbe`) plus unit checks in `vppevidencecleartext_test.go` and `vppevidencecleartext_proof_test.go`.
  - Added `internal/component/ike/dataplane/policy_final_test.go`, `rfc4301_final_entry_vpp_test.go`, `vpp_policy_test.go`, `internal/component/ike/engine/vpp_unmatched_test.go`, `internal/plugins/ospf/rfc4301_ospf_final_entry_test.go`, `rfc4301_ospf_final_entry_integration_linux_test.go`, and `test/ipsec/ipsec-vpp-unmatched-discard.ci`; updated `standards/rfc/short/rfc4301.md` and RFC audit/discrimination JSONs.
  - Added `website/changes/fragments/ipsec-spd-final-discard-vpp-ospf.md`.

### Bugs Found/Fixed
- Closure documentation/feature audit after `696a90b448` found three doc gaps and four stale `Doc review` dates:
  1. `docs/guide/ospf.md` (`OSPFv3 IPsec (RFC 4552)`) still stated three XFRM policies (`out`, `in`, `forward`) without naming the three `ospf-catch-all` `DISCARD` entries beneath them (fixed in Closure Commit A2).
  2. `docs/architecture/testing/interop.md` (`runCleartextProbe` table) lacked the 5 new `probe-catchall-*` rows (`probe-catchall-discard-install`, `probe-catchall-discard`, `probe-catchall-bypass-install`, `probe-catchall-bypass`, `probe-catchall-remove`) and updated anchors (fixed in Closure Commit A2).
  3. `features/ikev2-engine.md`, `features/ospf.md`, `features/ipsec-data-model.md`, and `features/ipsec-cli-and-diagnostics.md` carried `2026-12-27` `Doc review` rows older than `2026-12-28` changes to `docs/guide/ipsec.md` and `docs/guide/ospf.md` (renewed in Closure Commit A2; `test/ipsec/ipsec-vpp-unmatched-discard.ci` added to `features/ikev2-engine.md`).
  4. `docs/guide/dataplane-features.md` flagged by `./le doc check all` (`./le doc yang-contract update` queued as an owed command for main thread before Commit A2).

### Documentation Updates
- **Commit `696a90b448`:** Updated `docs/architecture/ike/ipsec-3-data-model.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/ike/ipsec-dataplane-inspection.md`, `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md`, `docs/guide/ipsec.md`, `docs/guide/vpp.md`, and `standards/rfc/short/rfc4301.md`.
- **Closure Commit A2:** Updated `docs/guide/ospf.md` (`buildIPsecInterfaceSAs`, `onNeighborSeen`, `buildIPsecPolicies`, `buildIPsecCatchAll`, `installLocked`, `uninstallLocked`), `docs/architecture/testing/interop.md` (`runCatchAllProbe`, `runCatchAllProbeStage`, `parseCatchAllStageProbe`, `vppCatchAllProbeFrames`, `TestVPPRealCleartextCatchAllProbe`), `features/ikev2-engine.md`, `features/ospf.md`, `features/ipsec-data-model.md`, `features/ipsec-cli-and-diagnostics.md`, and created `website/changes/fragments/ipsec-spd-final-discard-vpp-ospf.md`.
- **`./le doc check all`:** Links, anchors, rules, digests, hierarchy, coverage, and 589 YANG-command refs passed; reported only `docs/guide/dataplane-features.md` (`./le doc yang-contract update`, queued in Owed commands) and sandboxed `../wiki`/`../gh-pages` external checkout EPERM.
- **Public pages (`### Public Pages` & fragment `checked:`):** `docs/guide/ipsec.md` and `docs/guide/vpp.md` updated in `696a90b448`; `docs/guide/ospf.md` and `docs/architecture/testing/interop.md` updated in Closure Commit A2; `docs/guide/dataplane-features.md` owed `./le doc yang-contract update` before Commit A2; `website/compare/nos/security.md`, `website/compare/igp/ospf.md`, and `website/use-cases/site-to-site-vpn/index.md` verified unchanged and listed under `checked:` in `website/changes/fragments/ipsec-spd-final-discard-vpp-ospf.md`.
- **Wiki sync left behind (`../wiki` is outside the workspace sandbox so `../wiki/.git` cannot be stated here):** Follow-up pages in `wiki/` mirroring updated guides (`wiki/guide-ipsec.md`, `wiki/guide-vpp.md`, `wiki/guide-ospf.md`, `wiki/architecture-testing-interop.md`, `wiki/guide-dataplane-features.md` if published there) should be synced on the next wiki sync.

### Deviations from Plan
- None in implementation design or ACs. Two originally missing test/doc items (`TestVPPRealCleartextCatchAllProbe` stage runner and `docs/guide/ospf.md` / `docs/architecture/testing/interop.md` / `features/*.md` updates) were completed between Commit `696a90b448` and Closure Commit A2 without changing the approved design digest.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | No broken design assumption or code deviation occurred during implementation or closure. | All A-1..A-4 assumptions held against HEAD and live VPP `v26.06-release` / Linux XFRM / FRR interop. | Verified via `./le spec review` and live `Rex Claude` runs. | Closure doc/feature updates applied cleanly in Commit A2. |

## Deliverables Checklist

| Deliverable | Status | Location | Notes |
|---|---|---|---|
| VPP bound-WAN catch-all (`PolicyRoleCatchAll`, `CatchAllUnavailable: false`, `PriorityUnmatched <-> math.MinInt32`) | Done | `internal/component/ike/dataplane/vpp_policy.go`, `vpp_readback.go`, `register_vpp.go`, `engine/unmatched.go`, `engine/apply.go` | Landed in `696a90b448` |
| OSPFv3 RFC 4552 proto-89 `PolicyRoleOSPFCatchAll` final `DISCARD` (`installLocked` first, `uninstallLocked` last, refcount & leftover sweep) | Done | `internal/component/ike/dataplane/policy_role.go`, `policy_final.go`, `internal/plugins/ospf/ipsec_install.go`, `ipsec_shared.go` | Landed in `696a90b448` |
| Unit, Linux XFRM integration, CI, and live VPP cleartext catch-all proof | Done | `policy_final_test.go`, `rfc4301_final_entry_vpp_test.go`, `vpp_policy_test.go`, `vpp_unmatched_test.go`, `rfc4301_ospf_final_entry*.go`, `vppevidencecleartext*.go`, `vpp_real_cleartext_integration_test.go`, `test/ipsec/ipsec-vpp-unmatched-discard.ci` | Verified local + live `Rex Claude` (`vpp v26.06-release` + `ospf-ipsec-frr` / `ospf-ipsec-ah-frr`) |
| RFC 4301 whole record & discrimination evidence | Done | `standards/rfc/short/rfc4301.md`, `standards/rfc/audit/rfc4301/RFC4301-4.4.1-3.json`, `standards/rfc/discrimination/rfc4301/RFC4301-4.4.1-3.json` | Landed in `696a90b448`, `./le rfc check` clean |
| Docs, features, and release-notes fragment | Done | `docs/guide/{ipsec,vpp,ospf}.md`, `docs/architecture/{ike,ospf,testing}/*.md`, `features/{ikev2-engine,ospf,ipsec-data-model,ipsec-cli-and-diagnostics}.md`, `website/changes/fragments/ipsec-spd-final-discard-vpp-ospf.md` | `dataplane-features.md` `./le doc yang-contract update` owed before Commit A2 |

## Security Review Checklist

| Concern | Check | Result |
|---|---|---|
| Fail-closed SPD default on VPP (`unmatched discard`) | `PriorityUnmatched` (`0x80000000`) -> `math.MinInt32` (`-2147483648`), strictly lower priority than max operator `order` (`-2147483647`), matching both `IN` and `OUT` on bound WAN SPD | Verified (`TestVPPPriorityUnmatchedRanksBelowMaxOperatorOrder`, `TestRFC4301VPPFinalSPDEntryHonorsUnmatchedLeaf`, `TestVPPRealCleartextCatchAllProbe`) |
| Fail-closed ordering on OSPFv3 IPsec install/teardown | `protectSocket` -> `PolicyRoleOSPFCatchAll` `DISCARD` -> SAs -> `PolicyRoleOSPF` `PROTECT`; teardown deletes `PROTECT` (preserving `DISCARD` via `policyOwners.reinstateFinal`) -> SAs -> `ospf-catch-all` last | Verified (`TestRFC4301OSPFv3FinalSPDEntryInstalledFirstRemovedLast`, `TestRFC4301OSPFv3FinalSPDEntryRefusesFailedCatchAll`, `TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease`) |
| Cross-subsystem isolation (OSPFv3 vs IKE `releaseSPD`) & kernel ifindex isolation in VPP | `PolicyRoleOSPFCatchAll` excluded from IKE `releaseSPD`; `vppRefuseKernelIfIndex` rejects `IfIndex != 0` with `ErrNotSupported`; `unmatched_xfrm_interface.go` skips XFRM `if_id` catch-all on `RequiresPolicyInterface()` | Verified (`TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease`, `vpp_policy_test.go`, `vpp_unmatched_test.go`) |
| Unauthenticated / peer-reachable input boundary | No peer-reachable `panic()`; malformed or unmatched inbound VPP cleartext hits `PolicyRoleCatchAll` `DISCARD` (`IPSec policy discard`); operator `recordedEntry` deletes only match template-free entries by `vppSameSPDSelector` | Verified (`TestVPPRealCleartextCatchAllProbe`, code audit of `vpp_policy.go`) |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|---|---|---|---|
| VPP bound-WAN SPD catch-all (`CatchAllUnavailable: false`, `CatchAllSupported() -> nil`, `IN`+`OUT` without `FWD`, `PriorityUnmatched <-> math.MinInt32`) | Done | `internal/component/ike/dataplane/register_vpp.go`, `init()`; `vpp_policy.go`, `CatchAllSupported()`; `engine/unmatched.go`, `installUnmatchedEntries()` | Tested in unit, CI, and live `vpp v26.06` |
| OSPFv3 RFC 4552 per-interface proto-89 `PolicyRoleOSPFCatchAll` final `DISCARD` (`installLocked` first, `uninstallLocked` last, refcounted & leftover-swept) | Done | `internal/component/ike/dataplane/policy_role.go`, `PolicyRoleOSPFCatchAll`; `policy_final.go`, `finalEntry()`; `internal/plugins/ospf/ipsec_install.go`, `buildIPsecCatchAll()`, `installLocked()`, `uninstallLocked()`; `ipsec_shared.go`, `sharedPolicyKey` | Tested in unit, XFRM integration, and FRR interop |
| Close `RFC4301-4.4.1-3`, update `RFC4301-5.2-1` / `5.2-9`, record discrimination evidence | Done | `standards/rfc/short/rfc4301.md`, `standards/rfc/audit/rfc4301/RFC4301-4.4.1-3.json`, `standards/rfc/discrimination/rfc4301/RFC4301-4.4.1-3.json` | Verified via `./le rfc check` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|---|---|---|---|
| AC-1 | Done | `TestRFC4301VPPFinalSPDEntryHonorsUnmatchedLeaf`, `TestVPPPriorityUnmatchedRanksBelowMaxOperatorOrder`, `TestVPPRealCleartextCatchAllProbe` (`probe-catchall-discard-install`, `probe-catchall-discard`), `test/ipsec/ipsec-vpp-unmatched-discard.ci` | `DISCARD` at `math.MinInt32` on bound WAN SPD |
| AC-2 | Done | `TestVPPUnmatchedDiscardAcceptedAtVerifyAndApplied`, `TestVPPFinalEntryInstalledFirstRemovedLastAndEmptyConfigCleanup`, `test/ipsec/ipsec-vpp-unmatched-discard.ci`, `test/ipsec/ipsec-dataplane-selector.ci` | Static verify, reload apply, late-WAN retry, empty-config cleanup |
| AC-3 | Done | `TestVPPRealCleartextCatchAllProbe` (`probe-catchall-bypass*` after `probe-catchall-discard*`), `TestRFC4301VPPFinalSPDEntryHonorsUnmatchedLeaf`, `TestRFC4301VPPFinalSPDEntryRefusesInvalidDisposition` | Upsert to `BYPASS` forwards identical packet; `PROTECT`/`TRAP` refused |
| AC-4 | Done | `TestRFC4301OSPFv3FinalSPDEntryInstalledFirstRemovedLast`, `TestRFC4301OSPFv3FinalSPDEntryRefusesFailedCatchAll`, `TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease`, `ospf-ipsec-frr`, `ospf-ipsec-ah-frr` | Proto-89 `PolicyRoleOSPFCatchAll` `DISCARD` installed first, removed last, survives IKE release |
| AC-5 | Done | `TestOSPFv3SharedDataplaneRefcountsCatchAllAndSweepsLeftovers`, `internal/plugins/ospf/ipsec_shared.go` (`sharedPolicyKey`), `ipsec_install.go` (`ospfIPsecPolicy`) | Distinct refcounts by role; sweeps template-free leftover DISCARD entries |
| AC-6 | Done | `standards/rfc/short/rfc4301.md` (`RFC4301-4.4.1-3` YES), `standards/rfc/discrimination/rfc4301/RFC4301-4.4.1-3.json`, `standards/rfc/audit/rfc4301/RFC4301-4.4.1-3.json` | Both polarities recorded across XFRM, VPP, and OSPF SPDs |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|---|---|---|---|
| `TestVPPPriorityUnmatchedRanksBelowMaxOperatorOrder`, `TestRFC4301VPPFinalSPDEntryHonorsUnmatchedLeaf`, `TestRFC4301VPPFinalSPDEntryRefusesInvalidDisposition`, `TestPolicyFinalIncludesOSPFCatchAll` | Done | `internal/component/ike/dataplane/rfc4301_final_entry_vpp_test.go`, `policy_final_test.go`, `vpp_policy_test.go`, `vpp_capabilities_test.go` | Passed in `./internal/component/ike/dataplane/` |
| `TestVPPUnmatchedDiscardAcceptedAtVerifyAndApplied`, `TestVPPFinalEntryInstalledFirstRemovedLastAndEmptyConfigCleanup` | Done | `internal/component/ike/engine/vpp_unmatched_test.go`, `backend_selector_vpp_test.go`, `policy_interface_test.go` | Passed in `./internal/component/ike/engine/` |
| `TestRFC4301OSPFv3FinalSPDEntryInstalledFirstRemovedLast`, `...RefusesFailedCatchAll`, `TestOSPFv3SharedDataplaneRefcountsCatchAllAndSweepsLeftovers`, `TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease` | Done | `internal/plugins/ospf/rfc4301_ospf_final_entry_test.go`, `rfc4301_ospf_final_entry_integration_linux_test.go`, `ipsec_install_test.go`, `ipsec_leftover_test.go`, `ipsec_reload_test.go`, `rfc4552_barrier_test.go`, `rfc5838_ipsec_order_test.go` | Passed locally & on `Rex Claude` |
| `TestVPPRealCleartextCatchAllProbe`, `TestJudgeCatchAllProbeFrames`, `TestParseCatchAllStageProbe`, `TestCatchAllProbePacketsAreValidICMPDatagrams` | Done | `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go`, `internal/le/test/deployment/vppevidencecleartext_test.go`, `vppevidencecleartext_proof_test.go` | Passed live on `Rex Claude` (`vpp v26.06-release`) |
| `test/ipsec/ipsec-vpp-unmatched-discard.ci`, `test/ipsec/ipsec-dataplane-selector.ci`, `test/ospfv3/ospfv3-ipsec-config.ci`, `test/ospfv3/ospfv3-ipsec-doctor.ci` | Done | `test/ipsec/`, `test/ospfv3/` | Passed (plus 80x stress on `ipsec-vpp-unmatched-discard.ci`) |

### Files from Plan
| File | Status | Notes |
|---|---|---|
| Production & test Go files under `internal/component/ike/dataplane`, `internal/component/ike/engine`, `internal/plugins/ospf`, `internal/le/test/deployment` | Done | All landed in `696a90b448` (79 files) |
| CI files (`test/ipsec/ipsec-vpp-unmatched-discard.ci`, `ipsec-dataplane-selector.ci`), RFC short/audit/discrimination files, architecture/user docs | Done | `696a90b448` + `docs/guide/ospf.md`, `docs/architecture/testing/interop.md`, `features/*.md`, `website/changes/fragments/ipsec-spd-final-discard-vpp-ospf.md` in Commit A2 |

### Audit Summary
- **Total items:** 19 deliverables/tests/docs rows across 4 phases
- **Done:** 19
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (`docs/guide/dataplane-features.md` `./le doc yang-contract update` queued for main thread before Commit A2)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|---|---|---|
| VPP bound-WAN SPD enforces final `DISCARD` (`unmatched discard`) and `BYPASS` (`unmatched bypass`) at lowest priority `math.MinInt32` | Live VPP `v26.06-release` packet-generator deployment probe + unit/CI | `Rex Claude` `./le test deployment vpp scenario ipsec`: `TestVPPRealCleartextCatchAllProbe` passed `probe-catchall-discard-install`, `probe-catchall-discard` (dropped, `IPSec policy discard 1`), `probe-catchall-bypass-install`, `probe-catchall-bypass` (forwarded, `IPSec policy bypass 1`), `probe-catchall-remove`; `test/ipsec/ipsec-vpp-unmatched-discard.ci` passed (+ 80x stress). |
| OSPFv3 RFC 4552 manual-keyed IPsec installs interface-scoped proto-89 `PolicyRoleOSPFCatchAll` `DISCARD` first and removes last, surviving IKE release | Linux kernel XFRM integration + FRR interop | `Rex Claude` `TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease` (`PASS 0.117s`), `TestXFRM*\|TestRFC4301*` (`PASS 32.284s`), `INTEROP_SCENARIO=ospf-ipsec-frr ./le test integration interop` (`pass 3m1s`), `INTEROP_SCENARIO=ospf-ipsec-ah-frr` (`pass 2m36s`). |
| `RFC4301-4.4.1-3` whole across XFRM, VPP, and OSPFv3 with positive & negative discrimination | RFC ledger & mutation check | `./le rfc check` clean on touched stems/files; `standards/rfc/short/rfc4301.md` `RFC4301-4.4.1-3` updated to whole (`YES`), discrimination record recorded at `standards/rfc/discrimination/rfc4301/RFC4301-4.4.1-3.json`. |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|---|---|---|
| Close remaining non-VPP/non-OSPFv3 `{gap}` clauses in `RFC4301-5.2-1` and `RFC4301-5.2-9` (`unmatched bypass` explicit option and owner ruling 5c startup catch-all refusal window) | Both VPP bound-WAN SPD and OSPFv3 RFC 4552 manual-key gaps in `RFC4301-5.2-1` and `RFC4301-5.2-9` (plus whole `RFC4301-4.4.1-3`) were closed by `696a90b448`; the two remaining operational windows stem from prior owner rulings (`2026-10-20` and `2026-11-20` 5c) outside VPP/OSPFv3 final-entry scope (`./le doc yang-contract update` for `docs/guide/dataplane-features.md` also ran cleanly). | `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf-spd-i-gaps.md` |

## Review Gate

| Field | Value |
|---|---|
| Artifact | `tmp/review/ipsec-spd-final-discard-vpp-ospf-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` |
| `./le spec review check` | `clean` (87 files, verdict=clean, rounds=1) |
| Rounds | 1 (CLEAN) |
| Reviewer lenses used | Independent closure review across `696a90b448~1..696a90b448` + Commit A2 docs/fragment (`/ze-review` + `/ze-review-spec` + `ze-go-style.md` 7 questions + Security Review + Deliverables + Doc/Feature Review) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | NOTE | `docs/guide/ospf.md` table under `OSPFv3 IPsec (RFC 4552)` omitted the 3 `ospf-catch-all` `DISCARD` entries installed beneath the 3 `PROTECT` policies and `buildIPsecCatchAll`/`uninstallLocked` anchors | `docs/guide/ospf.md` (`OSPFv3 IPsec (RFC 4552)`) | Updated table + source anchor in Closure Commit A2 |
| doc-2 | NOTE | `docs/architecture/testing/interop.md` `runCleartextProbe` table omitted the 5 `probe-catchall-*` checks and `TestVPPRealCleartextCatchAllProbe` anchors | `docs/architecture/testing/interop.md` (`runCleartextProbe`) | Added 5 rows + anchors in Closure Commit A2 |
| doc-3 | NOTE | `features/ikev2-engine.md`, `features/ospf.md`, `features/ipsec-data-model.md`, and `features/ipsec-cli-and-diagnostics.md` `Doc review` dates (`2026-12-27`) preceded `2026-12-28` doc edits and `ipsec-vpp-unmatched-discard.ci` was unlisted | `features/*.md` | Renewed `Doc review` to `2026-12-28` + added `.ci` and description summaries in Closure Commit A2 |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|---|---|---|
| New test, CI, discrimination, and fragment files | Yes | `ls -la`: `internal/component/ike/dataplane/policy_final_test.go` (24049 B), `rfc4301_final_entry_vpp_test.go` (7832 B), `vpp_policy_test.go` (28318 B), `internal/component/ike/engine/vpp_unmatched_test.go` (15391 B), `internal/le/test/deployment/vppevidencecleartext_proof_test.go` (32663 B), `vppevidencecleartext_test.go` (10531 B), `internal/plugins/ospf/rfc4301_ospf_final_entry_integration_linux_test.go` (7560 B), `rfc4301_ospf_final_entry_test.go` (12851 B), `standards/rfc/discrimination/rfc4301/RFC4301-4.4.1-3.json` (6361 B), `test/ipsec/ipsec-vpp-unmatched-discard.ci` (4858 B), `test/ospfv3/ospfv3-ipsec-config.ci` (4157 B), `website/changes/fragments/ipsec-spd-final-discard-vpp-ospf.md` (3711 B) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|---|---|---|
| AC-1..AC-3 | VPP `CatchAllUnavailable: false`, `CatchAllSupported() -> nil`, `PriorityUnmatched <-> math.MinInt32`, `omitsCatchAllForward`, live `DISCARD` drop + `BYPASS` upsert | Verified in `register_vpp.go` (`init()`), `vpp_policy.go` (`CatchAllSupported()`), `unmatched.go` (`omitsCatchAllForward()`), `TestVPPRealCleartextCatchAllProbe` (`Rex Claude` `vpp v26.06`), unit suites (`dataplane`, `engine`), and `test/ipsec/ipsec-vpp-unmatched-discard.ci` |
| AC-4..AC-5 | `PolicyRoleOSPFCatchAll` installed first, removed last, survives IKE `releaseSPD`, refcounted by role & swept on restart | Verified in `policy_role.go` (`PolicyRoleOSPFCatchAll`), `policy_final.go` (`finalEntry()`), `ipsec_install.go` (`buildIPsecCatchAll()`, `installLocked()`, `uninstallLocked()`), `ipsec_shared.go` (`sharedPolicyKey`), `TestRFC4301OSPFv3ManualKeyFinalEntrySurvivesIKERelease` (`0.117s`), `TestXFRM*\|TestRFC4301*` (`32.284s`), `ospf-ipsec-frr` (`3m1s`), `ospf-ipsec-ah-frr` (`2m36s`) |
| AC-6 | `RFC4301-4.4.1-3` whole + discrimination records | Verified in `standards/rfc/short/rfc4301.md`, `standards/rfc/discrimination/rfc4301/RFC4301-4.4.1-3.json`, `standards/rfc/audit/rfc4301/RFC4301-4.4.1-3.json`, `./le rfc tree` (`rfc4301`: `MUST not owed 0`, `SHOULD 3`), `./le rfc check` clean on `696a90b448` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|---|---|---|
| `ze config validate` (`ze_vpp` + `ze_ike`) | `test/ipsec/ipsec-vpp-unmatched-discard.ci` | Read full file: runs 5 `ze config validate -` checks (`explicit discard`, `default discard`, `bypass` exit 0; missing `interface`, cross-plane `kernel`/`vpp` exit 1); passed + 80x stress on `696a90b448` |
| `ze config validate` (`vpn ipsec backend` selector) | `test/ipsec/ipsec-dataplane-selector.ci` | Read `696a90b448` diff & assertions: `vpn ipsec backend vpp` with `unmatched discard` and `interface wan0` accepted (`exit=0`) while missing `interface` / cross-plane / `noop` / `bogus` refused |
| `ze config validate` (OSPFv3 IPsec) | `test/ospfv3/ospfv3-ipsec-config.ci` | Read full file: validates RFC 4552 OSPFv3 `ipsec` blocks (`esp`, `esp+aes256`) and rejects invalid AH confidentiality / key lengths / IPv4; backed live by `ospf-ipsec-frr` and `ospf-ipsec-ah-frr` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|---|---|---|
| A-1 | Verified | `vpp_policy.go`: `vppPolicyPriority(PriorityUnmatched)` maps `> math.MaxInt32` -> `math.MinInt32`; `order 2147483647` maps to `-2147483647` (`>-2147483648`) |
| A-2 | Verified | `unmatched.go`: `omitsCatchAllForward` skips `SADirFwd` when `!dp.RequiresForwardPolicy()` |
| A-3 | Verified | `policy_role.go` (`PolicyRoleOSPFCatchAll`), `policy_final.go` (`finalEntry`), `ipsec_shared.go` (`sharedPolicyKey`), `ipsec_install.go` (`buildIPsecCatchAll`, `ospfIPsecPolicy`) |
| A-4 | Verified | `register_vpp.go` (`CatchAllUnavailable: false`), `vpp_policy.go` (`CatchAllSupported() -> nil`), `unmatched.go`, `apply.go` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---|---|---|
| Architecture docs (`ipsec-3-data-model.md`, `ipsec-8-ikev2-child-xfrm.md`, `ipsec-dataplane-inspection.md`, `ospf-ext-16-ipsec-auth.md`, `testing/interop.md`) | Read `696a90b448` diffs + updated `testing/interop.md` (`probe-catchall-*` rows & anchors); `./le doc check all` anchor checks passed | Yes |
| User guides (`ipsec.md`, `vpp.md`, `ospf.md`, `dataplane-features.md`) & `features/*.md` | Updated `ospf.md` (`ospf-catch-all` entries + anchors) & renewed `Doc review` (`2026-12-28`) in `features/{ikev2-engine,ospf,ipsec-data-model,ipsec-cli-and-diagnostics}.md`; `dataplane-features.md` `./le doc yang-contract update` queued for main thread | Yes |
| News fragment (`website/changes/fragments/ipsec-spd-final-discard-vpp-ospf.md`) | Created with `spec`, `topic: IPsec`, `feature: ikev2-engine`, `found-by: rfc-check`, `pages`, `compare`, `checked`, and all 6 required headings | Yes |
