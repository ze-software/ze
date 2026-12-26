# Spec: fixit-vpp-vlan-promiscuous

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "we do not have the time to complete VPP before the release"; `ai/META-DECISIONS.md`, Goal and scope): the first release ships the kernel dataplane and does not present VPP as supported, so this VPP work no longer holds it. It stays owed before VPP is announced as supported. The AC-1 promiscuous-mode premise is now proven false at pinned VPP v26.06 and dropped; remaining work is strengthening and running the real-VPP v26.06 deployment proofs (and their red-without-repair discrimination runs) for the already-landed AC-2..AC-5 repairs. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This spec started from VyOS T9018 (`vpp: Auto-enable promiscuous mode for
interfaces with VLANs`) with the unverified premise (AC-1) that VPP drops
802.1Q VLAN-tagged frames unless the parent interface is placed in promiscuous
mode. Research at pinned VPP v26.06 (`c3200b88dc46bd380f00a49ca3392a102cc1980b`)
and live real-VPP testing (`bgp-session`, commit `d698e5f00f`) proved that
premise false: `ethernet-input` (`eth_input_tag_lookup`) demultiplexes 802.1Q
and 802.1ad frames without consulting `ETHERNET_INTERFACE_FLAG_ACCEPT_ALL`, new
VLAN sub-interfaces drop frames only while admin down (`ETHERNET_ERROR_DOWN`,
which Ze already clears by setting VLANs admin up), `sw_interface_set_promisc`
fails with `-1` (`~0`) on AF_PACKET, loopback, and bond parents whose
`cb.flag_change` is NULL, and DPDK SR-IOV VFs with `.program_vlans = 1` already
program `rte_eth_dev_vlan_filter` automatically in `dpdk_subif_add_del_function`
while DPDK physical PFs leave `RTE_ETH_RX_OFFLOAD_VLAN_FILTER` disabled. AC-1
is therefore dropped and its verified fact is recorded in
`docs/research/vpp-deployment-reference.md`.

Four real defects discovered while investigating VPP VLAN and interface
lifecycle behavior (AC-2..AC-5) already have their product fixes and model-based
unit tests landed on `main`:

1. **AC-2 (VLAN QoS maps added by reload):** `internal/plugins/iface/vpp/qos_vlan.go`
   (`installVLANQoS`, `clearNewVLANQoS`) unifies VLAN QoS create and reload so
   `QosRecordEnableDisable`, `QosEgressMapUpdate`, and `QosMarkEnableDisable`
   are programmed together and stale marks/maps on reused indexes are cleared
   (unit-tested in `qos_vlan_state_test.go`).
2. **AC-3 and AC-4 (VLAN and dummy deletion ordering and kind dispatch):**
   `internal/plugins/iface/vpp/delete.go` (`DeleteInterface`, `deleteSubif`,
   `deleteLoopback`), `internal/plugins/iface/vpp/query.go` (`vppInterfaceType`),
   and `internal/component/iface/config_apply.go` (`pruneOrder`) list created
   VLANs and dummies under Ze-manageable types, delete VLANs before their parent,
   and call `delete_subif` before `delete_loopback` so deleting a VLAN never
   deletes its parent loopback (unit-tested in `delete_test.go` and
   `config_test.go`).
3. **AC-5 (LCP host-TAP MPLS preservation and pre-delete MPLS release):**
   `internal/plugins/iface/vpp/lcp_taps.go` (`lcpHostTAPs`),
   `internal/plugins/iface/vpp/mplsinput.go` (`ReplaceMPLSInput`), and
   `internal/plugins/iface/vpp/delete.go` (`releaseInputFeatures` before
   `removePairs`) stop Ze from disabling MPLS input on LCP host TAPs during
   subsequent commits and clear MPLS input before removing an LCP pair so VPP
   zeros the TAP's enable count before its `sw_if_index` returns to the free
   pool (unit-tested in `lcp_taps_test.go` and `delete_test.go`).

Goal of this design: close the proof gap on real VPP v26.06. Today the existing
`vpp-iface` scenarios inspect VPP CLI tables only: `vlan-qos-reload` creates a
dummy VLAN and captures no Ethernet frame, `interface-delete` gives `gone0` only
one VLAN (never proving a surviving sibling VLAN or removing a parent while a
child VLAN is still configured), and nothing proves live `0x8847` MPLS packet
forwarding across an LCP TAP or across a reused deleted TAP `sw_if_index`. This
spec strengthens the real-VPP deployment proofs under
`internal/le/test/deployment` to assert wire-level PCP rewriting (AC-2),
two-VLAN deletion and parent-with-child pruning (AC-3, AC-4), and live `0x8847`
forwarding across LCP TAP preservation and explicit TAP-index reuse (AC-5), and
executes both red-without-repair and green-with-repair runs against pinned VPP
v26.06 (`ze-vpp-deployment:latest`).

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress.
     Capture what you learned as -> Decision: / -> Constraint: annotations, which
     survive compaction; track reading progress in the session state file. -->

### Architecture Docs
- [ ] `ai/doors/system.md` - platform registration, compile-tag, and `ze`/`le` boundaries
  → Decision: `internal/le` may link product code for testing, while shipped `ze` never links `internal/le`.
  → Constraint: keep all new proof code inside `internal/le/test/deployment` without introducing reverse imports or hardcoded feature switches.
- [ ] `internal/plugins/iface/README.md` and `internal/component/iface/README.md` - interface backend boundary and lifecycle
  → Decision: VPP backend stays behind `ze_vpp` in `internal/plugins/iface/vpp`; generic prune ordering lives in `internal/component/iface`.
  → Constraint: product fixes for AC-2..AC-5 are already in place; deployment proofs exercise them through a real `ze` daemon binary.
- [ ] `docs/architecture/iface/vlan-qos-map.md` - VLAN 802.1p QoS map contract and wire-proof trap
  → Decision: reading kernel or VPP state back does not prove wire PCP rewriting; raw Ethernet bytes (`TPID 0x8100`, `PCP = TCI >> 13`) must be decoded directly rather than parsing `tcpdump` text.
  → Constraint: assert non-identity mapping (`PCP 5 -> PCP 3`) against a directly created control VLAN, then confirm removal returns `PCP 0`.
- [ ] `docs/research/vpp-deployment-reference.md` - pinned VPP v26.06 facts and VPP lifecycle decisions
  → Decision: VPP is post-release and all Ze VPP work targets pinned VPP v26.06 (`ze-vpp-deployment:latest`).
  → Constraint: cite the verified VPP v26.06 VLAN-demux Fact row verbatim in `## Design documents` to justify dropping AC-1.
- [ ] `docs/architecture/testing/interop.md` - real-VPP deployment proof architecture (`vpp-iface`) and scenario contracts
  → Decision: `vpp-iface` declares `KernelCapabilitiesNone` for pure-userspace VPP scenarios, selects scenarios via `ZE_VPP_IFACE_SCENARIO`, and stops at the first failure with bounded evidence and container cleanup.
  → Constraint: update the `vpp-iface` paragraphs of `docs/architecture/testing/interop.md` in the same diff when `vlan-qos-reload`, `interface-delete`, and the standalone MPLS/TAP-reuse proof change.
- [ ] `docs/architecture/le-tooling.md` - `le` command, package-path, and testing rules
  → Decision: `le` areas keep one command engine and register via `leroot`.
  → Constraint: preserve `./le test deployment vpp-iface` CLI contract and `VPPIfaceReport` JSON/text payload shape.

**Key insights:**
- AC-1 is false at VPP v26.06: calling `sw_interface_set_promisc` on AF_PACKET, loopback, or bond parents fails with `-1` (`~0`), and VLANs already forward once set admin up.
- All product code for AC-2..AC-5 is already on `main` and unit-tested; the only missing work is strengthening the real-VPP deployment proofs and running the red-without-repair / green-with-repair discrimination matrix on VPP v26.06.
- Because VPP frees deleted `sw_if_index` entries onto a LIFO pool (and `DeleteInterface` removes the LCP pair's TAP before deleting the parent interface), the AC-5 reuse proof must explicitly assert `new.sw_if_index == oldGoneTapIndex` and fail as vacuous if VPP assigns any other index.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/iface/vpp/qos_vlan.go` - `UpdateVLANQoSMap`, `installVLANQoS`, `clearNewVLANQoS`, `switchVLANQoSRecord`, `vlanQoSRecordEnabled`, `installVLANQoSMark`, `removeVLANQoSMark` already unify create and reload QoS programming on VPP and clear stale marks on reused indexes.
- [ ] `internal/plugins/iface/vpp/delete.go` - `DeleteInterface`, `removePairs`, `deleteByKind`, `deleteSubif`, `deleteLoopback`, and `releaseInputFeatures` already turn off MPLS input and IPv4 uRPF on the leaving interface and its sub-interfaces before removing LCP pairs, and attempt `delete_subif` before `delete_loopback`.
- [ ] `internal/plugins/iface/vpp/lcp_taps.go` and `internal/plugins/iface/vpp/mplsinput.go` - `lcpHostTAPs` enumerates LCP host TAP indexes via `lcp_itf_pair_get_v2`, and `ReplaceMPLSInput` skips them so subsequent commits leave VPP-synced MPLS input enabled on LCP TAPs.
- [ ] `internal/plugins/iface/vpp/query.go` - `vppInterfaceType` maps VPP loopbacks and VLAN sub-interfaces to Ze-manageable types (`dummy`, `vlan`).
- [ ] `internal/component/iface/config_apply.go` - `pruneOrder` returns removed VLANs before their parent interfaces so deleting a parent with configured VLANs deletes children first.
- [ ] `internal/le/test/deployment/vppifaceqos.go` - `proveVLANQoSReload` runs in the shared VPP container on a `dummy qos0` VLAN `q100`, reloads identity maps (`3->3`, `5->5`, then `3->3`, then empty), and checks `show qos record`/`mark`/`egress map` without forwarding or capturing any Ethernet frame.
- [ ] `internal/le/test/deployment/vppifacedelete.go` - `proveInterfaceDelete` gives `gone0` only ONE VLAN (`v200`), deletes `v200`, then deletes `gone0` alone, then adds `added0` and checks `show interface features` (never checking a surviving second VLAN `v201`, never deleting `gone0` while `v201` is still configured, never checking `gone0`'s IPv4 address `10.97.1.1/24` survives VLAN deletion, and never forwarding real `0x8847` frames or verifying TAP-index reuse on AF_PACKET).
- [ ] `internal/le/test/deployment/vppifacescenarios.go`, `vppiface.go`, `vppifacebgp.go`, `vppifacebgplab.go` - drive the shared `vppScenarios` table (8 entries) and the standalone per-VPP `bgpScenarios` table (11 entries), selectable via `ZE_VPP_IFACE_SCENARIO` and reported through `VPPIfaceReport`.
- [ ] `internal/le/test/deployment/vppevidencempls.go` and `internal/plugins/iface/netlink/vlanqoslab_tci_test.go` - hold raw `0x8847` MPLS Ethernet frame construction (`mplsPopFrame`, `ipv4HeaderChecksum`) and raw `0x8100` 802.1Q TCI construction/decoding (`buildTaggedFrame`, `decodeTCI`).

**Behavior to preserve:**
- All already-landed product fixes in `internal/plugins/iface/vpp` and `internal/component/iface` and their existing unit tests (`qos_vlan_state_test.go`, `delete_test.go`, `lcp_taps_test.go`, `config_test.go`).
- `./le test deployment vpp-iface` CLI contract, `ZE_VPP_IFACE_SCENARIO` comma-separated scenario selection and refusal of unknown names, `VPPIfaceReport` JSON/text structure, `KernelCapabilitiesNone` for pure-userspace VPP proofs, and strict container cleanup.
- All other scenarios in `vppScenarios` (`ipv4-urpf`, `gre-tunnel`, `span-mirror`, `wireguard`, `lcp-pair`, `ze-restart`) and `bgpScenarios` (`bgp-*`).

**Behavior to change:**
- Drop AC-1 (promiscuous mode on VLAN parents) based on the verified VPP v26.06 Fact recorded in `docs/research/vpp-deployment-reference.md`.
- Promote/extend `vlan-qos-reload` in `internal/le/test/deployment` to a standalone veth/AF_PACKET real-VPP scenario with two peer network namespaces (`in` and `out`), VLANs `in.100` and `out.200`, non-identity QoS maps (`PCP 5 -> priority 5 -> PCP 3`) attached via reload, raw 802.1Q frame capture/decode comparison against a directly created control VLAN, and map-removal verification returning `PCP=0`.
- Extend `interface-delete` in `internal/le/test/deployment/vppifacedelete.go` so `gone0` carries TWO VLANs (`v200` and `v201`) plus `10.97.1.1/24`: Stage 1 removes `v200` alone and asserts `gone0` keeps its index and `10.97.1.1/24` while `v201` keeps its index and LCP pair; Stage 2 removes `gone0` while `v201` is still configured so `pruneOrder` deletes both cleanly; Stage 3 keeps the `added0` reused-index uRPF/MPLS check.
- Add a standalone veth/AF_PACKET + LCP real-VPP proof scenario (`mpls-tap-reuse`) in `internal/le/test/deployment` proving live `0x8847` forwarding from `keep0`'s Linux TAP out `keep0`'s peer veth across two commits changing/deleting `gone0`, and proving explicit `new.sw_if_index == oldGoneTapIndex` reuse with live incoming `0x8847` forwarding on `new` out `keep0`'s peer veth.
- Execute red-without-repair and green-with-repair discrimination runs against pinned VPP v26.06 (`ze-vpp-deployment:latest`) during implementation.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `vpp-iface` deployment proof harness and scenario selector | `internal/le/test/deployment/vppiface.go` `vppIface.Run`, `vppifacescenarios.go` `vppScenarios`, `vppifacebgp.go` `selectVPPIfaceScenarios` | Runs shared-container and per-scenario standalone VPP proofs against `ze-vpp-deployment:latest`, selectable via `ZE_VPP_IFACE_SCENARIO`, with bounded evidence and container cleanup | extends: keeps `vpp-iface`, `ZE_VPP_IFACE_SCENARIO`, and `VPPIfaceReport`; promotes `vlan-qos-reload` and adds `mpls-tap-reuse` as standalone veth/AF_PACKET scenarios and strengthens `interface-delete` |
| In-container reloadable Ze daemon harness | `internal/le/test/deployment/vppifacereload.go` `startReloadable`, `reloadConfig` | Starts one `ze start` process in a private config dir inside the VPP container and triggers live SIGHUP config reloads against the same running VPP instance | extends: drives all multi-stage reload proofs in `vlan-qos-reload`, `interface-delete`, and `mpls-tap-reuse` |
| VPP VLAN QoS backend | `internal/plugins/iface/vpp/qos_vlan.go` `UpdateVLANQoSMap`, `installVLANQoS`, `clearNewVLANQoS` | Programs QoS record, egress map, and mark uniformly on create and reload, and clears stale marks on reused indexes | does not apply: already landed and unit-tested (`qos_vlan_state_test.go`); verified live and via red-without-repair by `vlan-qos-reload` |
| VPP deletion, type mapping, and prune ordering | `internal/plugins/iface/vpp/delete.go` `DeleteInterface`, `query.go` `vppInterfaceType`, `internal/component/iface/config_apply.go` `pruneOrder` | Maps VPP dummies and VLANs to manageable types, prunes VLANs before parents, and calls `delete_subif` before `delete_loopback` | does not apply: already landed and unit-tested (`delete_test.go`, `config_test.go`); verified live and via red-without-repair by `interface-delete` |
| VPP LCP host-TAP skip and pre-delete MPLS release | `internal/plugins/iface/vpp/lcp_taps.go` `lcpHostTAPs`, `mplsinput.go` `ReplaceMPLSInput`, `delete.go` `releaseInputFeatures` | Skips LCP host TAPs during MPLS reconciliation and turns off MPLS input before removing LCP pairs | does not apply: already landed and unit-tested (`lcp_taps_test.go`, `delete_test.go`); verified live and via red-without-repair by `mpls-tap-reuse` |
| Raw 802.1Q TCI and MPLS `0x8847` frame encoding/decoding | `internal/plugins/iface/netlink/vlanqoslab_tci_test.go` `buildTaggedFrame`, `decodeTCI`; `internal/le/test/deployment/vppevidencempls.go` `mplsPopFrame`, `ipv4HeaderChecksum` | Constructs and decodes raw Ethernet 802.1Q frames (`0x8100`, `PCP = TCI >> 13`) and `0x8847` MPLS frames without parsing `tcpdump` text | extends: reuses the exact raw byte encoding/decoding contract in the standalone VPP wire-probe helpers |
| VPP deployment fact ledger | `docs/research/vpp-deployment-reference.md` `## Facts` | Records verified VPP v26.06 source and measurement facts for design citations | extends: adds the verified VPP v26.06 VLAN-demux / promiscuous-mode Fact row settling AC-1 |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/research/vpp-deployment-reference.md` | Facts | `docs/research` | "In VPP v26.06, `ethernet-input` (`eth_input_tag_lookup`) demultiplexes 802.1Q and 802.1ad VLAN frames without consulting `ETHERNET_INTERFACE_FLAG_ACCEPT_ALL` (promiscuous mode); new VLAN sub-interfaces start admin down and drop frames with `ETHERNET_ERROR_DOWN` until set up. `sw_interface_set_promisc` calls `ethernet_set_flags`, which clears `ETHERNET_INTERFACE_FLAG_STATUS_L3` and calls `ei->cb.flag_change`; AF_PACKET, loopback, and bond parents leave `cb.flag_change` NULL so `sw_interface_set_promisc` fails with `-1` (`~0`) on them. For DPDK SR-IOV VF drivers with `.program_vlans = 1`, `dpdk_subif_add_del_function` programs `rte_eth_dev_vlan_filter` automatically on VLAN sub-interface create and delete, and DPDK physical PFs do not enable `RTE_ETH_RX_OFFLOAD_VLAN_FILTER`." | agrees | Directly settles AC-1 as false and justifies adding no `sw_interface_set_promisc` call to `internal/plugins/iface/vpp`. |
| `docs/architecture/iface/vlan-qos-map.md` | Trap: kernel state is not wire behavior | manual (design constraint for AC-2) | "The capture side decodes the tag from raw bytes rather than parsing tcpdump text: TPID `0x8100` at octet 12, then `TCI = PCP(3) | DEI(1) | VID(12)`, so `PCP = TCI >> 13`." | agrees | AC-2's standalone `vlan-qos-reload` proof decodes captured raw Ethernet bytes directly on `out` and unit-tests its decoder over all PCP values plus invalid/untagged frames. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Standalone VPP scenarios in `vpp-iface` declare `KernelCapabilitiesNone` (pure userspace VPP + veth/AF_PACKET + TAP), never blocking on unrelated host kernel capabilities. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Unchanged; this spec touches only `vpp-iface` deployment proofs and leaves all ExaBGP 4.2 comparison checks untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/test/deployment` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Unchanged; this spec does not touch ExaBGP VPN fixtures. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each release." | agrees | Unchanged; this spec changes no website build or documentation publication paths. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "Use the feature catalogue for discovery, a primary operator guide for instructions and the feature inventory for evidence." | agrees | Unchanged; this spec updates `docs/research/vpp-deployment-reference.md` and `docs/architecture/testing/interop.md` without duplicating operator guides. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | Unchanged; this spec introduces no website or guide config examples. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Unchanged; this spec touches no Codex CLI hook adapter. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | All `vpp-iface` proof configs run `interface { backend vpp; }` with VPP-compatible features only. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | Unchanged; no start/commit/reload mismatch handling changes. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Unchanged; no firewall verifier or YANG annotations change. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | All proof configurations use `backend vpp`. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Unchanged; this spec touches no BGP next-hop rewriting. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Unchanged; this spec touches no export policy chains. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Unchanged; this spec touches no BGP engine filter steps. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Unchanged; this spec touches no BGP export folding. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4" | agrees | Unchanged; this spec touches no BGP policy statements. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Unchanged; this spec touches no BGP route origination. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions`" | agrees | Unchanged; this spec touches no implied filter display. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Unchanged; this spec touches no daemon startup refusal policy. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Unchanged; this spec touches no start-time mismatch handling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services" | agrees | Unchanged; this spec touches no essential-service boot gating. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Unchanged; this spec touches no plugin mandatory registrations. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Unchanged; this spec touches no boot recovery mode. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Unchanged; existing plugin failure handling stays intact. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Unchanged; this spec touches no BGP reactor locking. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | Unchanged; this spec touches no BGP reactor commands. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Unchanged; this spec touches no BGP peer failure reporting. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Unchanged; this spec touches no BGP peer reload. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Unchanged; this spec touches no firewall YANG schema. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Unchanged; AC-5's VPP MPLS forwarding routes are configured directly via VPP MPLS table 0 / static paths to exercise interface MPLS input enablement without bypassing `sysrib`. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Unchanged; this spec touches no authorization profiles. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | Unchanged; this spec touches no BGP prefix-lists. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | Unchanged; this spec touches no BGP router-id validation. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | Unchanged; this spec touches no policy-route startup rescue. |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/test/deployment` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Unchanged; this spec touches no startup rescue path. |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | `docs/research` | "The rate of a subscriber has one setting for every backend." | agrees | Unchanged; this spec touches no subscriber rate settings. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may terminate and restart it" | agrees | Unchanged; `vpp-iface` uses `external true` only in its isolated test containers as existing scenarios already do. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly" | agrees | Unchanged; this spec touches no VPP process supervision. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read the state it configured, Ze continues from where it is" | agrees | Unchanged; this spec touches no VPP failure recovery. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | Unchanged; this spec touches no VPP crash reflection. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "One timer: the alive test and the loss declaration use the same time" | agrees | Unchanged; this spec touches no VPP liveness timers. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | Unchanged; this spec touches no VPP termination sequence. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback of what it installed" | agrees | Unchanged; this spec touches no VPP recovery state machine. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Blackholing during the restart is accepted." | agrees | Unchanged; this spec touches no VPP restart withdrawal policy. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings" | agrees | Unchanged; this spec touches no systemd unit inspection. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Two limits. The alive test and the loss declaration use the same time" | agrees | Unchanged; this spec touches no VPP reconnect limits. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Form (1) adopts on the presence of data" | agrees | Unchanged; this spec touches no VPP adoption logic. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery." | agrees | Unchanged; this spec touches no VPP crash-loop bounds. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | Unchanged; this spec touches no VPP recovery backoff. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model while Ze recovers." | agrees | Unchanged; this spec touches no VPP loss withdrawal. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported" | agrees | Unchanged; this spec touches no pidfd unit reporting. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it." | agrees | Unchanged; proofs run against Ze's own `ze-vpp-deployment:latest` build. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Ze starts only its own VPP, the one installed with Ze." | agrees | Unchanged; this spec touches no VPP binary discovery. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Every Ze patch is ported to VPP version 26, and that one version is used everywhere." | agrees | All proofs and the verified VLAN-demux fact target pinned VPP v26.06 (`c3200b88dc46bd380f00a49ca3392a102cc1980b`, `ze-vpp-deployment:latest`). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Every appliance image carries Ze's VPP, test images included" | agrees | Unchanged; this spec touches no appliance image builds. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "nFPM stays the tool that assembles the package, the package follows Debian Policy, and the APT and DNF repository comes after the first release." | agrees | Unchanged; this spec touches no packaging. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | Spec stays under `plan/post-release/features/` (`Subsystem: vpp`, `Priority: P3`) and holds no first-release gate. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Ze starts VPP only in a way that it controls" | agrees | Unchanged; this spec touches no VPP process launch mechanism. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Who starts VPP and which VPP runs are two questions." | agrees | Unchanged; this spec touches no VPP systemd management. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files" | agrees | Unchanged; this spec touches no VPP binary extraction. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Unchanged; this spec touches no VPP presence checks. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "A DEB, an RPM and every other package carry the same single `ze` program, with VPP inside it" | agrees | Unchanged; this spec touches no Linux packaging. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "Ze does not work with a VPP that is not its own: it reports it and does not use it." | agrees | Unchanged; proofs run against Ze's own VPP v26.06 image. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "The time between two tries to start VPP doubles, up to a maximum that is not long." | agrees | Unchanged; this spec touches no VPP restart backoff. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `docs/research` | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait." | agrees | Unchanged; this spec touches no VPP crash-loop recovery. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Operator or CI invokes `./le test deployment vpp-iface` (optionally scoped via `ZE_VPP_IFACE_SCENARIO=vlan-qos-reload,interface-delete,mpls-tap-reuse`).
- Inside each VPP container, a cross-compiled `ze-linux-<arch>` binary loads staged `ze.conf` files and reloads them via `SIGHUP` (`startReloadable` / `reloadConfig`), driving GoVPP binary-API requests over `/run/vpp/api.sock`.

### Transformation Path
1. **AC-2 (`vlan-qos-reload`, standalone veth/AF_PACKET VPP container):** Container creates two peer network namespaces (`in` and `out`) connected to VPP via veth pairs attached through `af_packet_plugin.so` (`host-veth-in`, `host-veth-out`). Ze starts with `in.100` (`vlan-id 100`) and `out.200` (`vlan-id 200`) without QoS maps (plus a control pair `ctrl-in.101`/`ctrl-out.201` created directly with `ingress-qos-map 5 { priority 5; }` and `egress-qos-map 5 { pcp 3; }`). Stage 1 reloads Ze to attach `ingress-qos-map 5 { priority 5; }` on `in.100` and `egress-qos-map 5 { pcp 3; }` on `out.200`. A raw Ethernet injector in netns `in` sends an IPv4 frame tagged `VID=100, PCP=5` routed across VPP out `out.200`; a raw AF_PACKET capture in netns `out` decodes TPID `0x8100` and `TCI` bytes directly and asserts `VID=200, PCP=3` matching the control pair. Stage 2 reloads Ze removing both maps, verifies `show qos record`, `show qos mark`, and `show qos egress map` hold no entries for `in.100`/`out.200`, and verifies a new injected `VID=100, PCP=5` frame leaves `out` with `VID=200, PCP=0`.
2. **AC-3 + AC-4 (`interface-delete`, shared VPP container):** Ze starts with `gone0` (`10.97.1.1/24`, `rpf-check strict`, `mpls { enabled true }`, VLANs `v200` and `v201`), `kept0` (`mpls { enabled true }`), and `plain0`. Stage 1 reloads removing `v200` alone and checks `show interface`, `show interface addr`, `show lcp`, and `show interface features`: `gone0` retains its `sw_if_index` and `10.97.1.1/24`, `v201` retains its `sw_if_index` and LCP pair, and `v200` plus its LCP pair are gone. Stage 2 reloads removing `gone0` while `v201` was still under it (`pruneOrder` deletes `gone0.201` before `gone0`) and verifies both `gone0`, `v201`, and all their LCP pairs/TAPs are gone. Stage 3 adds `added0`, asserts it reuses `gone0`'s released `sw_if_index`, and verifies `ip4-rx-urpf-strict` is present and `mpls-not-enabled` is absent.
3. **AC-5 (`mpls-tap-reuse`, standalone veth/AF_PACKET + LCP VPP container):** Container creates veth pairs for `keep0` (peer netns `keep-peer`) and `new0` (peer netns `new-peer`) attached via `af_packet_plugin.so` (`host-keep`, `host-new`), with `linux_cp_plugin.so` and `linux_nl_plugin.so` enabled. Ze starts with `ethernet keep0 { os-name host-keep; unit default { mpls { enabled true } } }` and `dummy gone0 { unit default { mpls { enabled true } } }`, plus an MPLS forwarding route in VPP table 0 delivering labeled traffic out `host-keep` toward `keep-peer`. Stage 1 runs two reloads that modify and then delete `gone0` without touching `keep0`; after both commits, a raw `0x8847` labeled Ethernet frame sent from Linux through `keep0`'s LCP TAP is captured on `keep-peer`'s veth. Stage 2 records `oldGoneTapIndex` before deleting `gone0`, then creates `host-new` (consuming any intermediate top-of-pool index if needed so VPP assigns `host-new` the exact freed `oldGoneTapIndex`), explicitly asserts `host-new`'s `sw_if_index == oldGoneTapIndex`, reloads Ze to enable `mpls { enabled true }` on `new0`, injects a raw `0x8847` frame on `new-peer`'s veth, and captures the forwarded (popped/swapped) frame on `keep-peer`'s veth.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `le` host driver ↔ Docker VPP container | `interoplab.Docker` container exec (`vppctl`, `ip netns exec`, raw packet probe) and bind-mounted `/src`, `/run/vpp` | No |
| Ze daemon (`iface/vpp`) ↔ VPP v26.06 | GoVPP Unix-socket binary API (`/run/vpp/api.sock`) for QoS, sub-interface/loopback delete, LCP pair dump/delete, MPLS input, uRPF | No |
| VPP dataplane ↔ Peer Linux namespaces (`in`, `out`, `keep-peer`, `new-peer`) | AF_PACKET on veth pairs carrying raw `0x8100` VLAN and `0x8847` MPLS Ethernet frames, plus Linux LCP TAP for `keep0` | No |

### Changed-Wire Census

No wire format, YANG schema, GoVPP binary-API layout, RPC envelope, or JSON
report schema changes in this spec. All product GoVPP calls for AC-2..AC-5 are
already landed on `main`, and this spec modifies only the deployment test
harness (`internal/le/test/deployment`) and the research fact ledger
(`docs/research/vpp-deployment-reference.md`).

**Search evidence:** Inspected `internal/le/test/deployment/vppifacereport.go` (`VPPIfaceReport`, `ScenarioResult`), `vppifacescenarios.go` (`vppScenarios`), `vppifaceqos.go`, `vppifacedelete.go`, and `internal/plugins/iface/vpp/{qos_vlan,delete,lcp_taps,mplsinput,query}.go`; `VPPIfaceReport` JSON fields and all Ze/VPP binary-API messages remain unchanged.

### Integration Points
- `internal/le/test/deployment/vppiface.go` (`vppIface.Run`, `proveShared`) and `vppifacebgp.go` (`selectVPPIfaceScenarios`, `vppIfaceSelection`) - dispatches shared and standalone scenarios selected by `ZE_VPP_IFACE_SCENARIO` and collects every verdict into `VPPIfaceReport`.
- `internal/le/test/deployment/vppifacereload.go` (`startReloadable`, `reloadConfig`) - drives live SIGHUP reloads inside each scenario's container.
- `internal/le/test/deployment/vppevidencempls.go` (`mplsPopFrame`, `ipv4HeaderChecksum`) and `internal/plugins/iface/netlink/vlanqoslab_tci_test.go` (`buildTaggedFrame`, `decodeTCI`) - raw Ethernet wire framing conventions (`0x8100` TCI and `0x8847` MPLS).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every proof drives the real cross-compiled `ze` daemon binary through `ze start` and SIGHUP reloads into real VPP v26.06 over GoVPP; wire assertions inject and capture raw Ethernet frames on peer Linux namespaces. |
| No unintended coupling (components stay isolated) | Yes | All edits stay inside `internal/le/test/deployment` and `docs/research`; shipped `ze` links nothing from `internal/le`. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends existing `vpp-iface`, `selectVPPIfaceScenarios`, `startReloadable`/`reloadConfig`, and `VPPIfaceReport` instead of adding a new `./le` command or second VPP runner. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Test harness only; no hot-path packet or BGP wire buffer code is modified. |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new `./le` command or plugin registration is added; standalone scenarios register in `vpp-iface`'s scenario tables, from which `selectVPPIfaceScenarios` and `VPPInterfaceFeatures()` derive automatically. |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/le/test/deployment/` for `vlan-qos-reload`, `interface-delete`, and `VPPInterfaceFeatures`: `vppiface_test.go` (`TestEveryScenarioNamesAFileAProbeAndANeedle`, `TestOnlyTheGatedScenarioEnablesLCP`) and `selectVPPIfaceScenarios` derive scenario lists directly from the scenario slices, and `VPPInterfaceFeatures()` derives from the same slice. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | VPP v26.06 `ze-vpp-deployment:latest` ships `af_packet_plugin.so`, `linux_cp_plugin.so`, `linux_nl_plugin.so`, `urpf_plugin.so`, and `tap_plugin.so` and forwards 802.1Q VLAN and `0x8847` MPLS frames over AF_PACKET veth interfaces inside Docker containers with `NET_ADMIN` and `/dev/net/tun` + `/dev/vhost-net`. | `internal/le/test/deployment/vppiface.go` `containerSpec`, `internal/le/test/deployment/vpppppoe/plan.go`, `docs/research/vpp-deployment-reference.md` | Standalone veth/AF_PACKET scenarios would need an extra plugin enable line or container cap (`SYS_ADMIN` for `ip netns`). | Live run of `ZE_VPP_IFACE_SCENARIO=vlan-qos-reload,interface-delete,mpls-tap-reuse ./le test deployment vpp-iface` on `ze-vpp-deployment:latest` | unvalidated |
| A-2 | In VPP v26.06, deleting `gone0` releases `gone0.tap`'s `sw_if_index` before `gone0.phy`'s onto VPP's LIFO `sw_if_index` free pool, so allocating one slot to consume `gone0.phy`'s index (or deleting `gone0`'s LCP pair cleanly) causes the next `create host-interface` to receive `oldGoneTapIndex` deterministically. | `internal/plugins/iface/vpp/delete.go` `DeleteInterface` (`removePairs` then `deleteByKind`); `docs/research/vpp-deployment-reference.md` `## Facts` (`vnet_delete_sw_interface` pool reuse) | `host-new` could receive `oldGonePhyIndex` instead of `oldGoneTapIndex`, triggering the explicit non-vacuity failure. | Live run of `mpls-tap-reuse` asserting `new.sw_if_index == oldGoneTapIndex` | unvalidated |
| A-3 | All four landed product fixes (AC-2..AC-5) work on real VPP v26.06 without hidden binapi or graph-node surprises that the mock unit tests missed. | `internal/plugins/iface/vpp/qos_vlan_state_test.go`, `delete_test.go`, `lcp_taps_test.go` | A real-VPP failure exposes a product defect that must be fixed in `internal/plugins/iface/vpp` (and re-tested) before closing. | Live green runs plus red-without-repair discrimination runs on `ze-vpp-deployment:latest` | unvalidated |
| A-4 | The `ze-vpp-deployment:latest` image either has a raw-socket/packet tool or can run a tiny Go Linux probe binary cross-compiled alongside `ze-linux-<arch>` under `/src/tmp/evidence/bin/` to inject and capture raw `0x8100`/`0x8847` frames in peer namespaces without Python or `tcpdump` text parsing. | `docs/architecture/iface/vlan-qos-map.md` ("decodes the tag from raw bytes rather than parsing tcpdump text") and `internal/le/test/deployment/vppiface.go` (`/src` mount) | Relying on container-installed tools that are absent or text-only would violate the raw-byte decode rule. | Inspect container tools or compile a small Linux AF_PACKET helper executed via `ip netns exec` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Moving `vlan-qos-reload` out of `vppScenarios` or adding `mpls-tap-reuse` breaks unit tests in `vppiface_test.go` or `vppifacebgp_test.go` that pin scenario counts or `VPPInterfaceFeatures()` membership. | `./le test unit pkg path ./internal/le/test/deployment/` fails on `TestEveryScenarioNamesAFileAProbeAndANeedle` or `TestOnlyTheGatedScenarioEnablesLCP`. | Update the scenario-table unit tests in the same edit and keep `VPPInterfaceFeatures()` returning every registered `vpp-iface` feature name. |
| R-2 | Creating Linux network namespaces (`ip netns add in`, `ip netns add out`) inside a container without `SYS_ADMIN` fails with `EPERM`. | Container setup fails before VPP starts with `mount --make-rslave` or `unshare` permission error. | Grant `SYS_ADMIN` only to the standalone containers that run `ip netns` (matching `bgpLab.router` when `namedNetns` is true in `vppifacebgplab.go`), or use separate peer containers connected by moved veths like `bgpLab.moveCable` (which needs only `NET_ADMIN`). |
| R-3 | AF_PACKET receive/transmit on a veth pair strips or offloads 802.1Q tags in Linux unless VLAN TX/RX offload is off or raw AF_PACKET `ETH_P_ALL` reads `tpacket` / disables offloads. | Captured frame on `out` lacks `0x8100` TPID despite VPP egressing a tagged frame. | Turn off VLAN TX/RX offload on the veth ends (`ethtool -K <veth> txvlan off rxvlan off` or raw socket reading `tpacket2`/`tpacket3` auxdata + payload) and verify the control VLAN created directly with maps captures `VID=200, PCP=3` before trusting any negative result. |
| R-4 | A live VPP v26.06 run reveals a real bug in one of the landed product fixes (`qos_vlan.go`, `delete.go`, `lcp_taps.go`, `mplsinput.go`). | Green run fails on real VPP even with all repairs in place. | Stop, diagnose the real VPP behavior via `show trace` / `show interface features` / `show qos`, widen `## Subsystems changed` only if product code needs a fix (re-judging if scope changes), and fix the producer before closing. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Nothing in the shipped `ze` binary (`internal/le/test/deployment` is development test tooling only, never linked into shipped `ze`). A broken test scenario causes `./le test deployment vpp-iface` to fail or report a false pass. |
| How is it reverted? | Single commit revert of the `internal/le/test/deployment` and `docs/research/vpp-deployment-reference.md` changes; zero runtime or config migration impact. |
| Who else touches this path? | Other post-release VPP deployment specs modifying `internal/le/test/deployment/vppiface*.go` or adding `## Facts` rows to `docs/research/vpp-deployment-reference.md`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ZE_VPP_IFACE_SCENARIO=vlan-qos-reload ./le test deployment vpp-iface` | → | `vppIface.Run` → standalone `vlan-qos-reload` runner → `ze` reload → `ifacevpp.UpdateVLANQoSMap` (`installVLANQoS`) | `TestVPPIfaceSelectionIncludesStandaloneProofs` (unit wiring) + live `ZE_VPP_IFACE_SCENARIO=vlan-qos-reload ./le test deployment vpp-iface` |
| `ZE_VPP_IFACE_SCENARIO=interface-delete ./le test deployment vpp-iface` | → | `vppIface.Run` → `proveInterfaceDelete` → `ze` reload → `iface.pruneOrder` + `ifacevpp.DeleteInterface` (`deleteSubif`, `deleteLoopback`) | `TestDeletionStagesCoverTwoVLANsAndParentPrune` (unit wiring) + live `ZE_VPP_IFACE_SCENARIO=interface-delete ./le test deployment vpp-iface` |
| `ZE_VPP_IFACE_SCENARIO=mpls-tap-reuse ./le test deployment vpp-iface` | → | `vppIface.Run` → standalone `mpls-tap-reuse` runner → `ze` reload → `ifacevpp.ReplaceMPLSInput` (`lcpHostTAPs`) + `ifacevpp.DeleteInterface` (`releaseInputFeatures` before `removePairs`) | `TestVPPIfaceSelectionIncludesStandaloneProofs` (unit wiring) + live `ZE_VPP_IFACE_SCENARIO=mpls-tap-reuse ./le test deployment vpp-iface` |

## Acceptance Criteria

<!-- AC-1 was dropped on 2026-12-25 after pinned VPP v26.06 source verification
     and live `bgp-session` proof showed VPP does not require promiscuous mode
     for 802.1Q/802.1ad VLAN demultiplexing (cited in `## Design documents`).
     Original AC-2..AC-5 IDs are preserved so owned journal rows and historical
     notes remain aligned. -->

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-2 | On real VPP v26.06 (`vlan-qos-reload` standalone veth/AF_PACKET topology with peer netns `in` and `out`, VLANs `in.100` and `out.200`), Ze creates both VLANs without QoS maps, reloads to attach `ingress-qos-map 5 { priority 5; }` on `in.100` and `egress-qos-map 5 { pcp 3; }` on `out.200`, and later reloads removing both maps | After the first reload, an IPv4 packet injected on `in` tagged `VID=100, PCP=5` is captured as raw Ethernet bytes on `out` with `VID=200, PCP=3` matching a control VLAN created directly with those maps, and VPP reports the VLAN record, egress row, and mark on the unchanged sub-interface indexes. After the second reload, `show qos record`, `show qos mark`, and `show qos egress map` hold no entries for those VLANs and an injected `VID=100, PCP=5` frame leaves `out` with `VID=200, PCP=0`. Reverting the `qos_record_enable_disable` reload fix makes the test fail. | Control VLAN QoS entries created solely to provide the directly-created reference frame remain present only until the control stage finishes (or live in their own sub-phase); no QoS record, mark, or egress map survives on `in.100` or `out.200` after the removal reload. |
| AC-3 | On real VPP v26.06 (`interface-delete`), Ze starts with dummy `gone0` carrying `10.97.1.1/24` and two VLANs (`v200`, `v201`); Stage 1 removes `v200` alone, and Stage 2 removes `gone0` while `v201` is still configured under `gone0` | Both reloads commit and succeed: after Stage 1, `v200` and its LCP pair are absent from VPP while `gone0` and `v201` remain; after Stage 2, `gone0`, `v201`, and both their LCP pairs and TAPs are absent from VPP (`pruneOrder` deletes `v201` before `gone0`), and Stage 3's `added0` reuses `gone0`'s freed index with `ip4-rx-urpf-strict` enabled and `mpls-not-enabled` absent. Reverting the `vppInterfaceType` or `pruneOrder` repairs makes the test fail. | Unrelated interfaces `kept0` and `plain0` (plus VPP's built-in `local0`) remain intact throughout every stage because the commits do not modify them. |
| AC-4 | On real VPP v26.06 (`interface-delete` Stage 1), Ze removes `v200` alone from dummy `gone0` which carries `10.97.1.1/24` and two VLANs (`v200` and `v201`) | `gone0` retains its exact original VPP `sw_if_index` and IPv4 address `10.97.1.1/24` (observed in `show interface` and `show interface addr`), `v201` retains its exact original VPP `sw_if_index` and LCP pair, and `v200` plus its LCP pair are absent from VPP. Reverting `deleteSubif`-before-`deleteLoopback` makes the test fail by deleting `gone0` and `v201`. | `gone0` (with `10.97.1.1/24`), `v201`, `kept0`, and `plain0` remain present because only `v200` left the configuration. |
| AC-5 | On real VPP v26.06 (`mpls-tap-reuse` standalone veth/AF_PACKET + LCP topology), `keep0` (AF_PACKET + LCP TAP + `mpls { enabled true }`) and `gone0` (LCP TAP + `mpls { enabled true }`) are configured; two commits modify and delete `gone0`, freeing `gone0.tap`'s `sw_if_index` (`oldGoneTapIndex`), and a new AF_PACKET interface `new0` with `mpls { enabled true }` is created on `oldGoneTapIndex` | After both commits touching `gone0`, a Linux-originated `0x8847` frame transmitted on `keep0`'s Linux TAP is forwarded by VPP and captured on `keep0`'s peer veth. After deleting `gone0` and creating `new0`, the scenario explicitly asserts `new0.sw_if_index == oldGoneTapIndex`, injects an incoming `0x8847` frame on `new0`'s peer veth, and captures the forwarded (popped/swapped) frame on `keep0`'s peer veth. Reverting `lcpHostTAPs` skip makes the `keep0` TAP frame fail; reverting pre-pair-delete MPLS release makes the `new0` reused-index frame fail. | `keep0`, its LCP TAP, and VPP's `local0` remain present after `gone0` is deleted because only `gone0` left the configuration; `gone0` and its LCP TAP do not survive. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Adds 802.1p ingress and egress QoS maps to existing VPP VLAN sub-interfaces via config reload, then later removes them | `ze.conf` reload → `iface` apply → `ifacevpp.UpdateVLANQoSMap` (`installVLANQoS`) → GoVPP `QosRecordEnableDisable` + `QosEgressMapUpdate` + `QosMarkEnableDisable` → VPP `vlan-qos-record` / `vlan-qos-mark` wire tag rewrite | `ZE_VPP_IFACE_SCENARIO=vlan-qos-reload ./le test deployment vpp-iface` |
| 2 | Removes one VLAN from a VPP dummy carrying two VLANs and an IPv4 address, then removes the dummy with its remaining VLAN | `ze.conf` reload → `iface.pruneOrder` → `ifacevpp.DeleteInterface` (`releaseInputFeatures` → `removePairs` → `deleteSubif` / `deleteLoopback`) → VPP sub-interface and loopback removal | `ZE_VPP_IFACE_SCENARIO=interface-delete ./le test deployment vpp-iface` |
| 3 | Runs MPLS over LCP-paired VPP interfaces across reloads that change and delete other MPLS-enabled interfaces, then brings up a new MPLS interface on VPP's reused TAP index | `ze.conf` reload → `ifacevpp.DeleteInterface` (`releaseInputFeatures` before `removePairs`) + `ifacevpp.ReplaceMPLSInput` (`lcpHostTAPs` skip) → VPP `mpls-input` forwarding of `0x8847` frames from Linux TAP and peer veth | `ZE_VPP_IFACE_SCENARIO=mpls-tap-reuse ./le test deployment vpp-iface` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestVPPVLANQoSMapsAddedLaterMatchACreate`, `TestVPPVLANQoSOnAReusedIndex`, `TestVPPVLANQoSFailedReloadKeepsTheRecord` (`internal/plugins/iface/vpp/qos_vlan_state_test.go`) | Already landed: AC-2 product behavior against VPP QoS state model | |
| `TestVPPDeleteVLANKeepsItsLoopbackParent`, `TestVPPReusedIndexGetsItsInputFeatures`, `TestVPPDeleteReleasesTheTAPOfItsPair`, `TestVPPListsWhatZeCreatesByItsKind` (`internal/plugins/iface/vpp/delete_test.go`) and `TestPruneOrder` (`internal/component/iface/config_test.go`) | Already landed: AC-3, AC-4, AC-5 deletion and prune ordering against VPP state model | |
| `TestVPPReplaceMPLSInputLeavesLCPTAPs`, `TestVPPReplaceMPLSInputRefusesUnreadLCPPairs`, `TestLCPHostTAPsResumesAPausedDump` (`internal/plugins/iface/vpp/lcp_taps_test.go`) | Already landed: AC-5 LCP host-TAP skip during MPLS reconciliation | |
| `TestVPPIfaceSelectionIncludesStandaloneProofs` (`internal/le/test/deployment/vppiface_test.go` / `vppifacebgp_test.go`) | `selectVPPIfaceScenarios` and `VPPInterfaceFeatures()` wire `vlan-qos-reload`, `interface-delete`, and `mpls-tap-reuse` cleanly and reject unknown names | |
| `TestVLANQoSWireFrameDecodeAndBuild` (`internal/le/test/deployment/vppifaceqos_test.go`) | Raw `0x8100` TCI frame builder/decoder over all 8 PCP values (0..7), VID boundaries (1, 100, 200, 4094), untagged frames, and truncated frames | |
| `TestDeletionStagesCoverTwoVLANsAndParentPrune` (`internal/le/test/deployment/vppifacedelete_test.go`) | `interface-delete` stages configure `v200` + `v201` + `10.97.1.1/24`, remove `v200` alone in Stage 1, remove `gone0` with `v201` in Stage 2, and parse `show interface addr` reliably (rejecting missing or wrong addresses) | |
| `TestMPLSTAPReuseFrameAndIndexMatch` (`internal/le/test/deployment/vppifacempls_test.go`) | Raw `0x8847` MPLS frame builder/matcher and strict `new.sw_if_index == oldGoneTapIndex` check (fails when indexes differ or interface is missing) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| 802.1Q PCP in raw frame decoder (`vppifaceqos_test.go`) | 0-7 | 7 | N/A (uint8) | 8 (rejected by builder / masked check) |
| 802.1Q VID in raw frame decoder (`vppifaceqos_test.go`) | 1-4094 | 4094 | 0 (rejected) | 4095 (rejected) |
| Minimum 802.1Q Ethernet frame length in raw decoder | >= 18 octets | 18 | 17 (rejected) | N/A |
| MPLS 20-bit label in `0x8847` test frame builder | 16-1048575 | 1048575 | 15 (reserved) | 1048576 (overflows 20 bits) |

### Functional Tests
<!-- N-A for new .ci files: VPP dataplane behavior cannot run in the unit/.ci
     sandbox without a real VPP v26.06 daemon. End-to-end real-daemon proof is
     carried by `./le test deployment vpp-iface` below. -->
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-iface` (`vlan-qos-reload`, `interface-delete`, `mpls-tap-reuse`) | `internal/le/test/deployment/` (`./le test deployment vpp-iface`) | Full `ze` binary started and SIGHUP-reloaded against real VPP v26.06 in Docker containers proving AC-2 wire PCP rewrite, AC-3/AC-4 two-VLAN and parent deletion, and AC-5 live `0x8847` forwarding across LCP TAP preservation and explicit TAP-index reuse | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `vlan-qos-reload` | `internal/le/test/deployment/` (`./le test deployment vpp-iface`) | Real VPP v26.06 (`ze-vpp-deployment:latest`) + Linux peer netns `in`/`out` | Wire-level 802.1p PCP 5 -> 3 rewrite after reload matches directly created control VLAN, returns to PCP 0 after map removal, and goes RED without the `qos_record_enable_disable` reload fix | |
| `interface-delete` | `internal/le/test/deployment/` (`./le test deployment vpp-iface`) | Real VPP v26.06 (`ze-vpp-deployment:latest`) | Removing `v200` preserves `gone0` index + `10.97.1.1/24` and `v201` index + LCP pair; removing `gone0` with `v201` succeeds via `pruneOrder`; `added0` reuses `gone0`'s index; goes RED without the landed repairs | |
| `mpls-tap-reuse` | `internal/le/test/deployment/` (`./le test deployment vpp-iface`) | Real VPP v26.06 (`ze-vpp-deployment:latest`) + Linux LCP TAP and peer veths | Linux-originated `0x8847` on `keep0` TAP forwards out `keep0` peer veth after two commits touching `gone0`; new AF_PACKET interface on `oldGoneTapIndex` forwards incoming `0x8847` out `keep0` peer veth; goes RED without either half of the AC-5 repair | |

## Subsystems changed
- `internal/le/test/deployment` -- strengthen `vlan-qos-reload` (standalone veth/AF_PACKET wire PCP proof against control VLAN), strengthen `interface-delete` (two VLANs `v200`/`v201` + `10.97.1.1/24` survival + parent-with-child deletion), add standalone `mpls-tap-reuse` (live `0x8847` forwarding across LCP TAP preservation and explicit TAP-index reuse), and add unit tests for frame encode/decode, `show interface addr` parsing, and scenario wiring
- `docs/research` -- add the verified VPP v26.06 VLAN-demux / promiscuous-mode Fact row to `docs/research/vpp-deployment-reference.md` settling AC-1

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new config leaves or RPCs; proofs use existing `interface { backend vpp; }` YANG schema (`ingress-qos-map`, `egress-qos-map`, `vlan-id`, `mpls`, `rpf-check`). |
| YANG validation constraints | No | No YANG schema changes. |
| YANG custom validators | No | No YANG schema changes. |
| CLI commands/flags | No | Reuses existing `./le test deployment vpp-iface` and `ZE_VPP_IFACE_SCENARIO` selector. |
| CLI grammar (keyword before value) | No | No new CLI commands or flags. |
| Editor autocomplete | No | No YANG or CLI command additions. |
| Functional test for new RPC/API | N-A | No new RPC or API surface; real-VPP deployment proof runs through `./le test deployment vpp-iface`. |
| Pipe completeness | No | Existing `VPPIfaceReport` already flows through `le`'s shared renderer (`| json`, `| yaml`, `| table`). |
| Env var registration | No | Reuses already-registered `ze.vpp.iface.scenario` (`ZE_VPP_IFACE_SCENARIO`) in `vppifacebgp.go`. |
| Doctor check for runtime dependencies | No | No new runtime dependency in `ze`; test harness uses existing VPP plugin probes and `KernelCapabilitiesNone`. |
| Doctor code per problem class | No | No new `ze` warning, refusal, or report-bus problem class. |
| Prometheus counters/metrics | No | No new metrics in `ze`. |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP address family or capability change. |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | `features/interfaces.md` already lists VPP as post-release and cites `./le test deployment vpp-iface`; no feature maturity level changes. |
| 2 | Config syntax changed? | No | No config syntax changes. |
| 3 | CLI command added/changed? | No | `./le test deployment vpp-iface` syntax is unchanged. |
| 4 | API/RPC added/changed? | No | No API or RPC changes. |
| 5 | Plugin added/changed? | No | Product fixes in `internal/plugins/iface/vpp` are already landed and documented in `docs/architecture/iface/vlan-qos-map.md`. |
| 6 | Has a user guide page? | No | `docs/guide/vpp.md` mentions `vpp-iface` generally without enumerating individual QoS/delete/MPLS sub-stages; verified via grep. |
| 7 | Wire format changed? | No | No wire format changes. |
| 8 | Plugin SDK/protocol changed? | No | No SDK or process-protocol changes. |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC requirement rows or RFC-tagged tests change. |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` (update the `vpp-iface` `vlan-qos-reload` and `interface-delete` paragraphs and describe `mpls-tap-reuse` when the implementation changes `vppifaceqos.go`, `vppifacedelete.go`, and `vppifacescenarios.go`). `docs/functional-tests.md` describes `./le test deployment vpp-iface` at high level only and stays accurate. |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | No router comparison claims change (VPP stays post-release). |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md` (`## Facts`: add verified VPP v26.06 VLAN-demux / promiscuous-mode Fact row settling AC-1). `docs/architecture/iface/vlan-qos-map.md` already accurately describes `installVLANQoS`, `clearNewVLANQoS`, and `releaseInputFeatures`. |
| 13 | Route metadata keys added/changed? | No | No route metadata keys change. |
| 14 | Prometheus counters added/changed? | No | No counters change. |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No plugin inventory changes. |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Grepped `docs/`, `features/`, `website/` for `internal/le/test/deployment` and `docs/research/vpp-deployment-reference`: `docs/architecture/testing/interop.md` anchors `vppifaceqos.go` (`proveVLANQoSReload`, `awaitVLANQoS`, `qosVLANRow`) and `vppifacedelete.go` (`proveInterfaceDelete`, `keptUnchanged`, `indexReused`) and must be updated in the implementation diff when those proofs expand; `docs/guide/vpp.md`, `docs/functional-tests.md`, `docs/guide/appliance.md`, `docs/guide/docker.md`, `docs/labs/*`, `features/*`, and `website/labs/*` anchor other files or performance/hardware tables unaffected by this change. |
| 17 | Existing docs show config/CLI/API examples for this area? | No | Verified `docs/architecture/testing/interop.md` `ZE_VPP_IFACE_SCENARIO=... ./le test deployment vpp-iface` example stays valid. |

### Public Pages (BLOCKING when an operator sees the change)

Operators see no change to the shipped `ze` binary, CLI, configuration syntax,
or feature support level (VPP remains post-release, all product fixes for
AC-2..AC-5 are already on `main`, and this spec updates only internal
deployment test proofs and the `docs/research/vpp-deployment-reference.md` fact
ledger).

## Design presentation

### What changes

AC-1 (enabling promiscuous mode on VPP VLAN parents) is dropped because pinned
VPP v26.06 source (`ethernet-input`, `ethernet_set_flags`, `af_packet`,
`bonding`, `dpdk`) and live `bgp-session` evidence prove VPP demultiplexes
802.1Q/802.1ad VLANs without promiscuous mode, and calling
`sw_interface_set_promisc` fails on AF_PACKET, loopback, and bond parents. That
verified fact is recorded in `docs/research/vpp-deployment-reference.md`.

With the product fixes for AC-2..AC-5 already landed and unit-tested on `main`,
this work strengthens the real-VPP v26.06 deployment proofs under
`./le test deployment vpp-iface` so every acceptance criterion is proven by
real wire traffic and live VPP state rather than CLI readback alone, and runs
red-without-repair and green-with-repair discrimination checks against
`ze-vpp-deployment:latest`:

1. `vlan-qos-reload` moves to a standalone veth/AF_PACKET VPP topology (`in`
   and `out` peer namespaces, VLANs `in.100` and `out.200`) and asserts raw
   802.1Q byte capture (`VID=200, PCP=3`) after reloading non-identity maps
   (`PCP 5 -> priority 5 -> PCP 3`) matching a directly created control VLAN,
   then `PCP=0` and empty VPP QoS tables after map removal.
2. `interface-delete` gives `gone0` two VLANs (`v200` and `v201`) plus
   `10.97.1.1/24`, proving Stage 1 removes `v200` alone without losing `gone0`'s
   index, `10.97.1.1/24`, or `v201`'s index/LCP pair, and Stage 2 removes
   `gone0` while `v201` is still configured (`pruneOrder`), followed by Stage 3's
   `added0` reused-index check.
3. A new standalone veth/AF_PACKET + LCP scenario (`mpls-tap-reuse`) proves
   Linux-originated `0x8847` frames on `keep0`'s TAP forward out `keep0`'s peer
   veth across two commits modifying/deleting `gone0`, and proves a newly
   created AF_PACKET interface on `gone0.tap`'s explicitly verified freed index
   (`new.sw_if_index == oldGoneTapIndex`) forwards incoming `0x8847` frames out
   `keep0`'s peer veth.

### Before and after

1. **AC-1 (VPP VLAN promiscuous mode):**
   - Before: `spec-fixit-vpp-vlan-promiscuous` carried an unverified premise proposing `sw_interface_set_promisc` on every VPP VLAN parent, with no verified fact in `docs/research/vpp-deployment-reference.md`.
   - After: `docs/research/vpp-deployment-reference.md` records the verified VPP v26.06 fact explaining why `ethernet-input` demultiplexes VLANs without promiscuous mode and why `sw_interface_set_promisc` fails on AF_PACKET/loopback/bond; AC-1 is dropped cleanly and no broken promiscuous call is added.

2. **AC-2 (`ZE_VPP_IFACE_SCENARIO=vlan-qos-reload ./le test deployment vpp-iface`):**
   - Before: runs in the shared VPP container on `dummy qos0` VLAN 100, reloads identity maps (`3->3`, `5->5`), and checks `show qos record`/`mark`/`egress map` with zero Ethernet packets sent or captured.
   - After: runs in a standalone veth/AF_PACKET VPP container (`in`/`out` namespaces, `in.100`/`out.200`), reloads `ingress-qos-map 5 { priority 5; }` and `egress-qos-map 5 { pcp 3; }`, injects IPv4 `VID=100, PCP=5` on `in`, decodes raw `0x8100` bytes on `out` asserting `VID=200, PCP=3` matches a control VLAN created directly with those maps, then removes both maps and asserts empty VPP QoS tables and `VID=200, PCP=0` on the wire.

3. **AC-3 and AC-4 (`ZE_VPP_IFACE_SCENARIO=interface-delete ./le test deployment vpp-iface`):**
   - Before: `gone0` holds only `v200`; Stage 1 deletes `v200` and checks `gone0`'s index (not `10.97.1.1/24` and no sibling VLAN); Stage 2 deletes `gone0` only after `v200` is already gone (never exercising `pruneOrder` with a live child VLAN).
   - After: `gone0` holds `10.97.1.1/24` plus `v200` and `v201`; Stage 1 removes `v200` alone and asserts `gone0` keeps its index and `10.97.1.1/24`, `v201` keeps its index and LCP pair, and `v200` + its pair are gone; Stage 2 removes `gone0` while `v201` is still configured and asserts both `gone0`, `v201`, and their pairs/TAPs are gone; Stage 3 asserts `added0` reuses `gone0`'s index with uRPF and MPLS enabled.

4. **AC-5 (`ZE_VPP_IFACE_SCENARIO=mpls-tap-reuse ./le test deployment vpp-iface`):**
   - Before: only `show interface features` on dummy interfaces was checked in `interface-delete`, with zero live `0x8847` frames transmitted and no check that a new interface reuses a deleted LCP TAP's `sw_if_index`.
   - After: standalone AF_PACKET + LCP VPP container sends real Linux-originated `0x8847` frames on `keep0`'s TAP across two commits touching `gone0` and observes them on `keep0`'s peer veth, then deletes `gone0`, explicitly asserts `new.sw_if_index == oldGoneTapIndex`, injects `0x8847` on `new`'s peer veth, and observes the forwarded frame on `keep0`'s peer veth.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Implement `sw_interface_set_promisc` anyway "just in case" | Proven harmful at VPP v26.06: clears `ETHERNET_INTERFACE_FLAG_STATUS_L3` and fails with `-1` (`~0`) on AF_PACKET, loopback, and bond parents whose `cb.flag_change` is NULL, while DPDK VFs already program hardware VLAN filters automatically. |
| Keep `vlan-qos-reload` and AC-5 as CLI-only `show qos` / `show interface features` checks | Violates `docs/architecture/iface/vlan-qos-map.md` ("kernel state is not wire behavior") and `ai/rules/interop-and-goal-validation.md`: CLI readback alone does not prove actual packet PCP rewriting or live `0x8847` forwarding across TAP and reused indexes. |
| Parse `tcpdump -e` text output to check PCP or MPLS labels | Fragile and explicitly rejected by `docs/architecture/iface/vlan-qos-map.md`; decoding raw `0x8100` TCI (`PCP = TCI >> 13`) and `0x8847` bytes in Go with unit tests prevents bit-shift bugs. |
| Add a new `./le test deployment` subcommand for these proofs | Duplicates `vpp-iface` container setup, daemon cross-compile, `ZE_VPP_IFACE_SCENARIO` selection, and `VPPIfaceReport` reporting; extending `vpp-iface` keeps one command surface. |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | None: AC-1 is settled by verified VPP v26.06 source and live `bgp-session` proof, and AC-2..AC-5 are already landed on `main` and need only real-VPP deployment proof strengthening and discrimination runs. | (a) Proceed with the strengthened `vpp-iface` proofs and red/green discrimination runs on VPP v26.06; (b) Keep CLI-only `vpp-iface` checks | (pending presentation / away-from-keyboard check) |

## Implementation Steps

1. **Phase 1: Wiring (MANDATORY FIRST)** -- wire standalone veth/AF_PACKET scenario dispatch in `internal/le/test/deployment` (`vppifacescenarios.go`, `vppiface.go`, `vppifacebgp.go`) so `ZE_VPP_IFACE_SCENARIO` selects `vlan-qos-reload`, `interface-delete`, and `mpls-tap-reuse`, and `VPPInterfaceFeatures()` exposes all of them.
   - Tests: `TestVPPIfaceSelectionIncludesStandaloneProofs`, `TestEveryScenarioNamesAFileAProbeAndANeedle`, `TestOnlyTheGatedScenarioEnablesLCP`
   - Verify: unit tests fail before wiring and pass once scenario dispatch and feature reporting are connected.
2. **Phase 2: Raw Ethernet frame & VPP output parser unit tests + helpers** -- implement and unit-test raw `0x8100` TCI encode/decode (`PCP = TCI >> 13`, `VID = TCI & 0x0FFF`), raw `0x8847` MPLS frame encode/match, `show interface addr` address-survival parsing, and strict `new.sw_if_index == oldGoneTapIndex` verification helpers, plus the container-executed raw-socket probe helper (if needed alongside `ze-linux-<arch>`).
   - Tests: `TestVLANQoSWireFrameDecodeAndBuild`, `TestDeletionStagesCoverTwoVLANsAndParentPrune`, `TestMPLSTAPReuseFrameAndIndexMatch`
   - Verify: unit tests fail on stub helpers, pass once implemented, and pass `./le test unit pkg path ./internal/le/test/deployment/`.
3. **Phase 3: Strengthen `vlan-qos-reload` (AC-2), `interface-delete` (AC-3/AC-4), and add `mpls-tap-reuse` (AC-5) + update `docs/architecture/testing/interop.md`** -- implement the three real-VPP proofs in `internal/le/test/deployment` (`vppifaceqos.go`, `vppifacedelete.go`, new `vppifacempls.go` / standalone lab helpers) and update the `vpp-iface` description in `docs/architecture/testing/interop.md` in the same diff.
   - Tests: `./le test unit pkg path ./internal/le/test/deployment/`, `./le doc check all`
   - Verify: unit tests and doc checks pass cleanly.
4. **Phase 4: Real-VPP v26.06 green runs and red-without-repair discrimination runs (main thread)** -- run `ZE_VPP_IFACE_SCENARIO=vlan-qos-reload,interface-delete,mpls-tap-reuse ./le test deployment vpp-iface` against `ze-vpp-deployment:latest` and record green output. Then temporarily revert each repair one at a time (in main thread only, restoring immediately after each check), rebuild `ze-linux-<arch>`, confirm RED with concrete failure evidence, restore, and confirm GREEN:
   - AC-2 red check: omit `QosRecordEnableDisable` on reload in `UpdateVLANQoSMap` -> `vlan-qos-reload` fails (`PCP=0` on wire, empty `show qos record`).
   - AC-3 red check: revert `vppInterfaceType` / `pruneOrder` -> `interface-delete` fails (VLAN/dummy not deleted or parent-with-child commit fails).
   - AC-4 red check: revert `deleteSubif`-before-`deleteLoopback` -> `interface-delete` Stage 1 fails (`gone0` deleted with `v200`).
   - AC-5 red checks: (a) remove `lcpHostTAPs` skip in `ReplaceMPLSInput` -> `keep0` TAP `0x8847` frame dropped after commits; (b) move `releaseInputFeatures` after `removePairs` (or omit it) -> `new0` on `oldGoneTapIndex` drops incoming `0x8847` frame.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-2..AC-5 has both a real-VPP green proof and a recorded red-without-repair discrimination run on VPP v26.06; AC-1 is explicitly closed by the cited verified Fact row |
| Feature completeness | Every user story reaches the real `ze` daemon binary via `ze start` and SIGHUP reload against real VPP v26.06 |
| Correctness | AC-2 decodes raw `0x8100` bytes (`PCP = TCI >> 13`) rather than parsing `tcpdump` text, and compares against a directly created control VLAN; AC-3/AC-4 assert `10.97.1.1/24` and `v201` survival before parent-with-child removal; AC-5 asserts `new.sw_if_index == oldGoneTapIndex` explicitly and fails if VPP assigns another index |
| Naming | Scenario names (`vlan-qos-reload`, `interface-delete`, `mpls-tap-reuse`) match `selectVPPIfaceScenarios`, `VPPInterfaceFeatures()`, and `docs/architecture/testing/interop.md` |
| Data flow | No product code imports `internal/le`; every container created by a standalone scenario is deterministically removed on pass, fail, or cancellation |
| Operator errors and doctor codes | Unknown `ZE_VPP_IFACE_SCENARIO` names continue returning an `opererr` listing valid scenario names and the exact invocation fix |
| Rule: `ai/rules/interop-and-goal-validation.md` | Every real-VPP proof is observed RED when its repair is reverted and GREEN when restored |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Verified VPP v26.06 VLAN-demux Fact row in `docs/research/vpp-deployment-reference.md` | `./le doc check all` and `./le spec design check spec plan/post-release/features/spec-fixit-vpp-vlan-promiscuous.md` |
| Strengthened `vlan-qos-reload`, `interface-delete`, and standalone `mpls-tap-reuse` proofs + unit tests in `internal/le/test/deployment/` | `./le test unit pkg path ./internal/le/test/deployment/` and `./le go lint run scope "./internal/le/test/deployment"` |
| Updated `vpp-iface` proof documentation in `docs/architecture/testing/interop.md` | `./le doc check all` |
| Live green and red-without-repair discrimination runs on VPP v26.06 (`ze-vpp-deployment:latest`) | `ZE_VPP_IFACE_SCENARIO=vlan-qos-reload,interface-delete,mpls-tap-reuse ./le test deployment vpp-iface` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Container privilege minimization | No `--privileged` flag; only `NET_ADMIN` (plus `SYS_ADMIN` strictly where `ip netns` requires it, matching `bgpLab.router`), `/dev/net/tun`, and `/dev/vhost-net`, with deferred removal on every exit path |
| Bounded evidence and secret safety | All container logs and CLI outputs pass through `tailLines` (`LogTailLines`); no host paths or credentials leak into scratch configs or reports |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior and inspect VPP `show trace` / `show interface features`. If product code has a real VPP defect -> widen scope and fix producer |
| Lint failure | Fix inline. If architectural -> DESIGN |
| Functional / deployment test fails | Check the AC: wrong test setup -> IMPLEMENT, real VPP defect -> fix producer and re-run |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- VPP v26.06 `ethernet-input` demultiplexes 802.1Q/802.1ad frames without promiscuous mode (`eth_input_tag_lookup`), and `sw_interface_set_promisc` fails with `-1` on AF_PACKET, loopback, and bond parents; setting new VLAN sub-interfaces admin up (already landed in `d698e5f00f`) is the real requirement.
- VPP allocates `sw_if_index` from a LIFO free pool; because `DeleteInterface` removes the LCP pair (freeing `gone0.tap`) before deleting the parent interface (freeing `gone0.phy`), AC-5's `mpls-tap-reuse` scenario must account for LIFO order and explicitly assert `new.sw_if_index == oldGoneTapIndex`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `guard-added-to-one-half-of-a-pair` | 2026-12-22 | AC-2: iface vpp backend, `UpdateVLANQoSMap` never turns the QoS record on |
| `identifier-reused-after-its-owner-is-gone` | 2026-12-22 | AC-5: iface vpp backend, `ReplaceMPLSInput` and the host TAP of an LCP pair |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Drop AC-1 (promiscuous mode on VPP VLAN parents) and cite verified VPP v26.06 Fact | Send `sw_interface_set_promisc` unconditionally or only on DPDK parents | Pinned VPP v26.06 source proves `ethernet-input` ignores promiscuous mode for VLAN demux, `sw_interface_set_promisc` fails with `-1` on AF_PACKET/loopback/bond, and DPDK SR-IOV VFs already program `rte_eth_dev_vlan_filter` automatically. |
| Promote `vlan-qos-reload` and add `mpls-tap-reuse` as standalone veth/AF_PACKET scenarios inside `vpp-iface` | Keep CLI-only checks in the shared container, or create a separate `./le` command | Wire-level raw Ethernet capture (`0x8100` PCP and `0x8847` MPLS) requires isolated veth/AF_PACKET topologies without disturbing shared-container pool index assumptions, while staying under the single `./le test deployment vpp-iface` surface. |
| Decode raw `0x8100` TCI and `0x8847` Ethernet bytes directly in Go | Parse `tcpdump` text output | Follows `docs/architecture/iface/vlan-qos-map.md` and allows deterministic unit testing of TCI bit-shifts and MPLS label matching. |

## Known Limitations
- Hardware DPDK SR-IOV VF VLAN filter programming (`dpdk_subif_add_del_function` calling `rte_eth_dev_vlan_filter`) is verified by pinned VPP v26.06 source inspection rather than physical SR-IOV NIC hardware in Docker.
- VPP itself remains post-release and unsupported in the first release (`ai/META-DECISIONS.md`, Goal and scope).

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
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-2..AC-5 all demonstrated on real VPP v26.06 (AC-1 dropped on verified VPP v26.06 Fact)
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/le/test/deployment/`, `./le doc check all`, and `ZE_VPP_IFACE_SCENARIO=vlan-qos-reload,interface-delete,mpls-tap-reuse ./le test deployment vpp-iface` (green and red-without-repair). No agent runs any `./le verify` command
- [ ] Product code already integrated on `main` (`internal/plugins/iface/vpp`, `internal/component/iface`), and deployment proofs integrated in `internal/le/test/deployment`
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL without repairs (paste output)
- [ ] Tests PASS with repairs (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Deployment real-VPP tests for end-to-end behavior (`./le test deployment vpp-iface`)
- [ ] Interop / real-VPP discrimination runs completed

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-fixit-vpp-vlan-promiscuous.md` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Design and AC-1 settlement (`6404709977`):** Recorded the verified VPP v26.06 VLAN-demux and per-driver promiscuous-mode Fact row in `docs/research/vpp-deployment-reference.md` proving `ethernet-input` (`eth_input_tag_lookup`) demultiplexes 802.1Q/802.1ad frames without `ETHERNET_INTERFACE_FLAG_ACCEPT_ALL` and `sw_interface_set_promisc` fails with `-1` on AF_PACKET, loopback, and bond parents; dropped AC-1 cleanly.
- **Strengthened real-VPP v26.06 deployment proofs (`f5056052e1`):**
  - Promoted `vlan-qos-reload` (AC-2) to a standalone veth/AF_PACKET proof (`internal/le/test/deployment/vppifacestandalone.go`, `vppifaceqos.go`, `vppiface_wire_probe_integration_linux_test.go`) comparing raw `0x8100` TCI wire capture (`VID=200, PCP=3`) after reload against a directly created control VLAN (`v101`/`v201`), then verifying empty QoS tables and `PCP=0` after removal.
  - Expanded `interface-delete` (AC-3, AC-4) in `internal/le/test/deployment/vppifacedelete.go` so `gone0` holds `10.97.1.1/24` and two VLANs (`v200`, `v201`), proving Stage 1 deletes `v200` while preserving `gone0` (index + `10.97.1.1/24`) and sibling `v201` (index + LCP pair), Stage 2 deletes `gone0` while `v201` is still configured (`pruneOrder`), and Stage 3 verifies `added0` reuses `gone0`'s index with strict uRPF and MPLS input active.
  - Added standalone `mpls-tap-reuse` (AC-5) in `internal/le/test/deployment/vppifacempls.go` proving live Linux-originated `0x8847` forwarding from `keep0`'s LCP TAP across commits modifying and deleting `gone0`, and proving incoming `0x8847` forwarding (label 400 -> 401) on `new0` reusing `gone0.tap`'s verified `oldGoneTapIndex` (`verifyReusedTAPIndex`).
  - Added unit tests `TestVPPIfaceSelectionIncludesStandaloneProofs`, `TestVLANQoSWireFrameDecodeAndBuild`, `TestDeletionStagesCoverTwoVLANsAndParentPrune`, and `TestMPLSTAPReuseFrameAndIndexMatch`, updated `internal/test/fixture/ui_fixture_le_evidence_vpp_answers.go` to use `VPPSharedInterfaceFeatures`, and updated `docs/architecture/testing/interop.md`.
- **Live VPP v26.06 defect fixes (`7c6f7d73fe`, `17ed74f658`):** Fixed three real VPP v26.06 defects uncovered during live Phase 4 runs (listed under Bugs Found/Fixed below) and verified all 3 scenarios green plus 5/5 stress runs on `interface-delete` and all 5 red-without-repair discrimination runs on Linux `claude` at `17ed74f658`.

### Bugs Found/Fixed
- **VPP v26.06 4-bit `(PCP << 1) | DEI` VLAN QoS egress map encoding (`7c6f7d73fe`):** `internal/plugins/iface/vpp/qos_vlan.go` (`installVLANQoSMark`) previously wrote 3-bit `row.Outputs[prio] = byte(pcp)`, leaving slot `prio<<1` at `0` so live VPP emitted `PCP=0` (`8100 00c9`) on the wire. Fixed to write both DEI slots (`prio<<1 -> pcp<<1` and `prio<<1|1 -> pcp<<1|1`, preserving DEI), covered by `TestVPPUpdateVLANQoSMapEmptyEgressDisablesMark`, `TestVPPUpdateVLANQoSMapSerialised`, `TestVPPVLANQoSMapsAddedLaterMatchACreate`, and live `vlan-qos-reload`, with verified Fact row in `docs/research/vpp-deployment-reference.md` and updated `docs/architecture/iface/vlan-qos-map.md`.
- **Late native VPP interface discovery on reload (`7c6f7d73fe`):** `internal/plugins/iface/vpp/query.go` (`ListInterfaces`, `learnLateNative`) previously failed to learn newly appeared non-Ze-tagged VPP interfaces (such as hotplugged or late-created `host-veth-new` in `mpls-tap-reuse`), causing `resolveIndex` to fail on reload. Fixed by calling `learnLateNative` (skipping `local0`, nameless, and Ze-tagged devices), covered by `TestVPPListInterfacesLearnsLateNativeInterface` and live `mpls-tap-reuse`.
- **Shared-container writable `/proc/sys/net` sysctl grant (`7c6f7d73fe`):** Added typed `WritableNetSysctl` on `interoplab.DetachedContainer` (`internal/le/interoplab/container.go`) and enabled it on `vppIface.containerSpec` (`internal/le/test/deployment/vppiface.go`) so VLAN LCP pairs can write `accept_ra=0` while staying confined under `ze-lab-net-sysctl` when AppArmor applies, covered by `TestRunDetachedWritableNetSysctlAppliesSecurityArguments`, `TestTheVPPContainerMountsTheTreeAndTheScratch`, and `TestVPPDeploymentContainerRunsWithoutPrivilege`.
- **VPP v26.06 `lcp-auto-subint` VLAN resurrection race on delete (`17ed74f658`):** In VPP v26.06 with `lcp-auto-subint` and `linux_nl_plugin.so`, `lcp_itf_pair_delete_by_index` removes a VLAN pair before `rtnl_link_delete`, emitting `RTM_NEWLINK` (down) before `RTM_DELLINK`; when VPP's batched 50 ms `linux-nl` loop drained `RTM_NEWLINK` after `DeleteSubif`, `lcp_router_link_add` recreated a zombie down VLAN and new LCP pair. Fixed in `internal/plugins/iface/vpp/host_side.go` (`quiesceVLANPairHost`, `waitVLANAdminDown`, `removePair`, `restorePair`), `delete.go`, and `host_netns*.go` (`downHostDevice`, `hostDeviceDown`) by bringing the Linux VLAN device down while its pair still exists and waiting for `ADMIN_UP` to clear before pair delete, covered by `TestVPPDeleteVLANQuiescesHostSideBeforePairDelete`, 6/6 consecutive `interface-delete` runs, and a verified Fact row in `docs/research/vpp-deployment-reference.md`.

### Documentation Updates
- `docs/research/vpp-deployment-reference.md` (`## Facts`, commits `6404709977`, `7c6f7d73fe`, `17ed74f658`): added three verified VPP v26.06 Fact rows (VLAN demux / promiscuous behavior, 4-bit `(PCP << 1) | DEI` VLAN QoS map encoding, and `lcp-auto-subint` VLAN delete quiescing) citing pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` and Ze producing symbols (`installVLANQoSMark`, `quiesceVLANPairHost`, `proveSession`, `proveVLANQoSReload`).
- `docs/architecture/testing/interop.md` (commit `f5056052e1`): updated the `vpp-iface` descriptions of `vlan-qos-reload`, `interface-delete`, and `mpls-tap-reuse` with source anchors (`vppifaceqos.go -- standaloneLab.proveVLANQoSReload, buildVLANQoSFrame, decodeVLAN8021Q, qosVLANRow`, `vppifacestandalone.go -- standaloneLab.plan, standaloneLab.captureAndSendWireFrame`, `vppifacedelete.go -- vppIface.proveInterfaceDelete, deleteProof.keptUnchanged, deleteProof.indexReused, vppInterfaceAddrs`, `vppifacempls.go -- standaloneLab.proveMPLSTAPReuse, buildMPLSFrame, decodeMPLSFrame, verifyReusedTAPIndex`).
- `docs/architecture/iface/vlan-qos-map.md` (commit `7c6f7d73fe`): updated the VPP backend paragraph to document 4-bit `(PCP << 1) | DEI` encoding across both DEI slots (`<!-- source: internal/plugins/iface/vpp/qos_vlan.go -- UpdateVLANQoSMap, installVLANQoS, clearNewVLANQoS -->`).
- `website/changes/fragments/fixit-vpp-vlan-promiscuous.md` (Commit A): added closure news fragment covering the three VPP v26.06 dataplane fixes (`feature: interfaces`, `pages: docs/research/vpp-deployment-reference.md, docs/architecture/testing/interop.md`, `checked: docs/features/interfaces.md, docs/guide/pppoe.md`, `found-by: interop`).
- `./le doc check all`: zero issues in any file touched by this spec (source anchors clean on all touched files; pre-existing unrelated drift in `docs/guide/dataplane-features.md`, two pre-existing unrelated source anchors in `docs/functional-tests.md` (`KernelSuite.argv`) and `docs/guide/configuration.md` (`bindListeners`), two pre-existing unrelated journal `CAPTURE UNRESOLVED` lines, and sandbox `operation not permitted` on `../wiki` and `../gh-pages`).
- Public pages: `docs/research/vpp-deployment-reference.md` and `docs/architecture/testing/interop.md` updated in commits `6404709977`, `f5056052e1`, `7c6f7d73fe`, and `17ed74f658`; `docs/features/interfaces.md` and `docs/guide/pppoe.md` read against the changes and confirmed accurate (`checked:` in fragment); `git grep` across `docs/`, `features/`, and `website/` (excluding `website/blog/` and `website/changes/`) found no other public or comparison page contradicted by these changes.
- Wiki pages left behind: `../wiki` could not be stat'd inside the subagent sandbox (`operation not permitted`); `./le doc pages list spec fixit-vpp-vlan-promiscuous` is listed in the main thread's `Owed commands` to report any behind wiki pages before Commit A/B land.

### Deviations from Plan
- **Broken assumption A-3 (product fixes needed under `internal/plugins/iface/vpp` and `internal/le/interoplab`):** The design assumed the already-landed AC-2..AC-5 product fixes would pass on real VPP v26.06 without product edits. Live wire and reload runs uncovered three real VPP v26.06 defects (4-bit `(PCP << 1) | DEI` VLAN QoS map encoding, late native interface learning in `ListInterfaces`, and `lcp-auto-subint` VLAN resurrection race on delete) plus the missing `WritableNetSysctl` grant on `vppIface.containerSpec`. Following Risk R-4 ("fix the producer before closing"), all four were fixed cleanly in `7c6f7d73fe` and `17ed74f658` with regression unit tests and verified Fact rows.
- **Standalone peer isolation (Risk R-2):** Instead of `ip netns` requiring `SYS_ADMIN`, `standaloneLab.plan` (`vppifacestandalone.go`) uses two peer containers connected by moved veth pairs (matching `bgpLab.moveCable`), requiring `NET_ADMIN` only and zero `SYS_ADMIN` or `--privileged`.
- **News fragment instead of `no-news`:** Because commits `7c6f7d73fe` and `17ed74f658` fixed three real VPP dataplane bugs in `internal/plugins/iface/vpp/`, closure carries `website/changes/fragments/fixit-vpp-vlan-promiscuous.md` rather than `no-news`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-3 assumed all four landed AC-2..AC-5 product fixes worked on real VPP v26.06 because mock unit tests passed. | Live VPP v26.06 wire and deletion runs exposed three real product bugs: `QosEgressMapRow` keys/emits 4-bit `(PCP << 1) \| DEI` (`src/vnet/ethernet/packet.h`, `ethernet_vlan_header_get_priority_net_order`), `ListInterfaces` did not learn late native VPP interfaces into `nameMap`, and `lcp_itf_pair_delete_by_index` under `lcp-auto-subint` triggered `linux-nl` VLAN resurrection via `RTM_NEWLINK` (down). | Live Phase 4 runs of `ZE_VPP_IFACE_SCENARIO=vlan-qos-reload,interface-delete,mpls-tap-reuse ./le test deployment vpp-iface` on `ze-vpp-deployment:latest`. | Fixed all three producers (`7c6f7d73fe`, `17ed74f658`), added regression unit tests, updated `docs/architecture/iface/vlan-qos-map.md`, and recorded verified Fact rows in `docs/research/vpp-deployment-reference.md`. |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Settle AC-1 (VPP VLAN promiscuous premise) and drop if false | Done | `docs/research/vpp-deployment-reference.md` `## Facts` (`6404709977`) | Proven false at pinned VPP v26.06 (`c3200b88dc46bd380f00a49ca3392a102cc1980b`) and live `bgp-session` (`d698e5f00f`); AC-1 dropped. |
| Strengthen `vlan-qos-reload` to wire-level raw `0x8100` PCP capture against control VLAN (AC-2) | Done | `internal/le/test/deployment/vppifaceqos.go` (`proveVLANQoSReload`, `decodeVLAN8021Q`), `vppifacestandalone.go`, `vppiface_wire_probe_integration_linux_test.go`, `internal/plugins/iface/vpp/qos_vlan.go` (`installVLANQoSMark`) | Also fixed real VPP v26.06 4-bit `(PCP << 1) \| DEI` bug (`7c6f7d73fe`). |
| Expand `interface-delete` to two VLANs (`v200`, `v201`), `10.97.1.1/24` survival, and parent-with-child `pruneOrder` (AC-3, AC-4) | Done | `internal/le/test/deployment/vppifacedelete.go` (`proveInterfaceDelete`, `vppInterfaceAddrs`), `internal/plugins/iface/vpp/host_side.go` (`quiesceVLANPairHost`) | Also fixed real VPP v26.06 `lcp-auto-subint` VLAN resurrection race (`17ed74f658`) and `WritableNetSysctl` (`7c6f7d73fe`). |
| Add standalone `mpls-tap-reuse` proving live `0x8847` forwarding across LCP TAP preservation and strict `oldGoneTapIndex` reuse (AC-5) | Done | `internal/le/test/deployment/vppifacempls.go` (`proveMPLSTAPReuse`, `verifyReusedTAPIndex`), `internal/plugins/iface/vpp/query.go` (`learnLateNative`) | Also fixed late native VPP interface discovery (`7c6f7d73fe`). |
| Execute green and red-without-repair discrimination runs on pinned VPP v26.06 | Done | Linux `claude` runs at `17ed74f658` (`ze-vpp-deployment:latest`) | 3/3 green, 6/6 `interface-delete` stress runs, 5/5 red-without-repair discrimination runs confirmed. |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-2 | Done | `ZE_VPP_IFACE_SCENARIO=vlan-qos-reload ./le test deployment vpp-iface` (PASS at `17ed74f658`) + red-without-repair omitting `QosRecordEnableDisable` on reload (FAIL: `ingress VLAN record missing on host-veth-in.100`) and before 4-bit shift (FAIL: `captured VID=201 PCP=0, want PCP=3`) | Unit tests: `TestVLANQoSWireFrameDecodeAndBuild`, `TestVPPVLANQoSMapsAddedLaterMatchACreate`, `TestVPPUpdateVLANQoSMapEmptyEgressDisablesMark`. |
| AC-3 | Done | `ZE_VPP_IFACE_SCENARIO=interface-delete ./le test deployment vpp-iface` (6/6 PASS at `17ed74f658`) + red-without-repair reverting `vppInterfaceType` `IF_API_TYPE_SUB` -> `d.Type.String()` (FAIL: `VPP still has the VLAN loop0.200`) | Unit tests: `TestDeletionStagesCoverTwoVLANsAndParentPrune`, `TestVPPListsWhatZeCreatesByItsKind`, `TestPruneOrder`, `TestVPPDeleteVLANQuiescesHostSideBeforePairDelete`. |
| AC-4 | Done | `ZE_VPP_IFACE_SCENARIO=interface-delete ./le test deployment vpp-iface` Stage 1 (6/6 PASS at `17ed74f658`) + red-without-repair calling `deleteLoopback` before `deleteSubif` (FAIL: `deleting VLAN loop0.200 took its parent loop0 with it`) | Verified `gone0` keeps exact `sw_if_index` and `10.97.1.1/24` and `v201` keeps exact `sw_if_index` and LCP pair. |
| AC-5 | Done | `ZE_VPP_IFACE_SCENARIO=mpls-tap-reuse ./le test deployment vpp-iface` (PASS at `17ed74f658`) + red-without-repair omitting `lcpHostTAPs` skip (FAIL: `capture ze-mpls-tap-commit1 on peer-keep0: no matching frame arrived`) + red-without-repair omitting `releaseInputFeatures` (FAIL: `capture ze-mpls-reuse-new0 on peer-keep0: no matching frame arrived` on exact reused `sw_if_index=3`) | Unit tests: `TestMPLSTAPReuseFrameAndIndexMatch`, `TestVPPReplaceMPLSInputLeavesLCPTAPs`, `TestVPPListInterfacesLearnsLateNativeInterface`. |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestVPPVLANQoSMapsAddedLaterMatchACreate`, `TestVPPVLANQoSOnAReusedIndex`, `TestVPPVLANQoSFailedReloadKeepsTheRecord` | Done | `internal/plugins/iface/vpp/qos_vlan_state_test.go` | Updated for 4-bit `(PCP << 1) \| DEI` in `7c6f7d73fe`; PASS on Linux `claude`. |
| `TestVPPDeleteVLANKeepsItsLoopbackParent`, `TestVPPReusedIndexGetsItsInputFeatures`, `TestVPPDeleteReleasesTheTAPOfItsPair`, `TestVPPListsWhatZeCreatesByItsKind`, `TestPruneOrder` | Done | `internal/plugins/iface/vpp/delete_test.go`, `internal/component/iface/config_test.go` | Plus new `TestVPPDeleteVLANQuiescesHostSideBeforePairDelete` (`17ed74f658`); PASS. |
| `TestVPPReplaceMPLSInputLeavesLCPTAPs`, `TestVPPReplaceMPLSInputRefusesUnreadLCPPairs`, `TestLCPHostTAPsResumesAPausedDump` | Done | `internal/plugins/iface/vpp/lcp_taps_test.go` | PASS. |
| `TestVPPIfaceSelectionIncludesStandaloneProofs` | Done | `internal/le/test/deployment/vppiface_test.go` | Exact name match; PASS. |
| `TestVLANQoSWireFrameDecodeAndBuild` | Done | `internal/le/test/deployment/vppifaceqos_test.go` | Exact name match; covers all 8 PCPs, VID boundaries, 17/18-byte frames, auxdata; PASS. |
| `TestDeletionStagesCoverTwoVLANsAndParentPrune` | Done | `internal/le/test/deployment/vppifacedelete_test.go` | Exact name match; covers 2 VLANs, `10.97.1.1/24`, `pruneOrder`, `vppInterfaceHasAddr`; PASS. |
| `TestMPLSTAPReuseFrameAndIndexMatch` | Done | `internal/le/test/deployment/vppifacempls_test.go` | Exact name match; covers MPLS bounds and strict `verifyReusedTAPIndex`; PASS. |
| `TestVPPListInterfacesLearnsLateNativeInterface`, `TestRunDetachedWritableNetSysctlAppliesSecurityArguments`, `TestVPPDeleteVLANQuiescesHostSideBeforePairDelete` | Done | `internal/plugins/iface/vpp/apply_test.go`, `internal/le/interoplab/container_test.go`, `internal/plugins/iface/vpp/delete_test.go` | Regression unit tests added for the 3 bugs uncovered during Phase 4 live VPP runs; PASS. |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/le/test/deployment/{vppiface,vppiface_test,vppiface_wire_probe_integration_linux_test,vppifacebgp,vppifacebgp_test,vppifacebgplab,vppifacebgptunnel,vppifacedelete,vppifacedelete_test,vppifacempls,vppifacempls_test,vppifaceqos,vppifaceqos_test,vppifacescenarios,vppifacestandalone,dockerfixture_test,privilege_test}.go` | Done | Landed in `f5056052e1` and `7c6f7d73fe`. |
| `docs/research/vpp-deployment-reference.md` | Done | Three verified VPP v26.06 Fact rows landed in `6404709977`, `7c6f7d73fe`, and `17ed74f658`. |
| `docs/architecture/testing/interop.md` | Done | Updated in `f5056052e1`. |
| `internal/test/fixture/ui_fixture_le_evidence_vpp_answers.go` | Done | Aligned shared-container stub via `VPPSharedInterfaceFeatures` in `f5056052e1`. |
| `internal/plugins/iface/vpp/{qos_vlan,qos_vlan_state_test,query,apply_test,delete,delete_test,host_netns,host_netns_linux,host_netns_other,host_side}.go` + `docs/architecture/iface/vlan-qos-map.md` | Changed | Added under Risk R-4 / broken A-3 to fix the three real VPP v26.06 product bugs (`7c6f7d73fe`, `17ed74f658`). |
| `internal/le/interoplab/{container,container_test}.go` | Changed | Added typed `WritableNetSysctl` grant for `vppIface.containerSpec` (`7c6f7d73fe`). |
| `plan/journal/{guard-added-to-one-half-of-a-pair,identifier-reused-after-its-owner-is-gone}.md`, `plan/post-release/features/spec-vpp-slaac-tap-premise.md`, `website/changes/fragments/fixit-vpp-vlan-promiscuous.md` | Done | Closure bookkeeping, citer cleanup, and news fragment carried in Commit A. |

### Audit Summary
- **Total items:** 19 (5 task requirements, 4 active ACs + AC-1 settled false, 8 test groups, 7 file groups)
- **Done:** 17
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (product fixes under `internal/plugins/iface/vpp` and `WritableNetSysctl` under `internal/le/interoplab` required by broken A-3 / Risk R-4, recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Settle AC-1 promiscuous-mode premise on VPP v26.06 and drop if false | Upstream source verification + live VPP v26.06 proof | Verified Fact row in `docs/research/vpp-deployment-reference.md` citing pinned VPP v26.06 `c3200b88dc46bd380f00a49ca3392a102cc1980b` (`eth_input_tag_lookup`, `ethernet_set_flags`, `af_packet`, `bonding`, `dpdk_subif_add_del_function`) + live `bgp-session` VLAN forwarding without promiscuous mode (`d698e5f00f`). |
| AC-2: Wire-level 802.1Q PCP rewrite after reload matches directly created control VLAN and returns PCP 0 on removal | Real VPP v26.06 deployment proof + red-without-repair | Green (`17ed74f658`, `ZE_VPP_IFACE_SCENARIO=interface-delete,vlan-qos-reload,mpls-tap-reuse ./le test deployment vpp-iface`): `OK: real VPP rewrote 802.1Q PCP 5 -> 3 on the wire after a reload attached QoS maps (matching a directly created control VLAN), and returned PCP 0 with empty VPP QoS tables after map removal`. Red-without-repair (omit `QosRecordEnableDisable` on reload): FAIL `reload attached QoS maps: ingress VLAN record missing on host-veth-in.100:`; before `7c6f7d73fe` 4-bit shift: FAIL `captured VID=201 PCP=0, want PCP=3`. |
| AC-3 & AC-4: Two-VLAN deletion preserves parent index + `10.97.1.1/24` + sibling `v201`, parent-with-child deletion succeeds via `pruneOrder`, and `added0` reuses released index | Real VPP v26.06 deployment proof + 6/6 stress + red-without-repair | Green (`17ed74f658`, 6/6 runs including 5 consecutive stress runs): `OK: real VPP deleted v200 keeping gone0 (with 10.97.1.1/24) and v201 intact, then deleted gone0 with v201 and both LCP pairs, and the next interface on the released index checks sources and accepts labeled frames`. AC-3 red (revert `vppInterfaceType`): FAIL `VLAN v200 deleted: VPP still has the VLAN loop0.200`. AC-4 red (`deleteLoopback` before `deleteSubif`): FAIL `VLAN v200 deleted: deleting VLAN loop0.200 took its parent loop0 with it`. |
| AC-5: Live `0x8847` MPLS forwarding survives on `keep0`'s LCP TAP across commits touching `gone0`, and incoming `0x8847` forwards on `new0` reusing `oldGoneTapIndex` | Real VPP v26.06 deployment proof + dual red-without-repair | Green (`17ed74f658`): `OK: real VPP forwarded Linux-originated 0x8847 frames from keep0's LCP TAP across commits touching gone0, and forwarded incoming 0x8847 frames on a new AF_PACKET interface reusing gone0's freed TAP sw_if_index`. AC-5a red (omit `lcpHostTAPs` skip): FAIL `capture ze-mpls-tap-commit1 on peer-keep0: no matching frame arrived`. AC-5b red (omit `releaseInputFeatures`): FAIL on exact reused `sw_if_index=3` `capture ze-mpls-reuse-new0 on peer-keep0: no matching frame arrived`. |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | AC-1 was proven false at pinned VPP v26.06 and dropped on verified Fact (`docs/research/vpp-deployment-reference.md`); AC-2..AC-5 and all three uncovered VPP v26.06 defects are implemented, unit-tested, and proven green and red-without-repair on real VPP v26.06. | none |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/fixit-vpp-vlan-promiscuous-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | `review_gate: OK (30 code files, clean, hashes match tmp/review/fixit-vpp-vlan-promiscuous-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases, style+design-docs+removed-behavior, spec-completeness |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE (2 NOTEs: `code-1` `quiesceVLANPairHost` external-only state where Linux is UP while VPP is already DOWN is implausible under `lcp-sync`; `doc-1` `../wiki` unreadable in sandbox, checked by main thread's `./le doc pages list`) | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/le/test/deployment/vppifacestandalone.go` | Yes | `ls -1`: `internal/le/test/deployment/vppifacestandalone.go` |
| `internal/le/test/deployment/vppifacempls.go` | Yes | `ls -1`: `internal/le/test/deployment/vppifacempls.go` |
| `internal/le/test/deployment/vppifacempls_test.go` | Yes | `ls -1`: `internal/le/test/deployment/vppifacempls_test.go` |
| `internal/le/test/deployment/vppiface_wire_probe_integration_linux_test.go` | Yes | `ls -1`: `internal/le/test/deployment/vppiface_wire_probe_integration_linux_test.go` |
| `website/changes/fragments/fixit-vpp-vlan-promiscuous.md` | Yes | `ls -1`: `website/changes/fragments/fixit-vpp-vlan-promiscuous.md` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-2 | Reload attaches QoS maps rewriting PCP 5->3 matching control VLAN and removal returns PCP 0 + empty tables | `internal/plugins/iface/vpp/qos_vlan.go` (`installVLANQoS`, `installVLANQoSMark` 4-bit `prio<<1`/`pcp<<1`), `internal/le/test/deployment/vppifaceqos.go` (`proveVLANQoSReload`, `decodeVLAN8021Q`); `./le go style check` OK; Linux `claude` `17ed74f658` green PASS + red-without-repair FAIL. |
| AC-3 | Deleting `v200` removes it and its pair; deleting `gone0` with `v201` succeeds via `pruneOrder`; `added0` reuses `gone0`'s index | `internal/plugins/iface/vpp/delete.go` (`DeleteInterface`), `host_side.go` (`quiesceVLANPairHost`), `internal/le/test/deployment/vppifacedelete.go` (`proveInterfaceDelete`); Linux `claude` `17ed74f658` 6/6 PASS + red-without-repair FAIL (`VPP still has the VLAN loop0.200`). |
| AC-4 | Deleting `v200` preserves `gone0` index + `10.97.1.1/24` and sibling `v201` index + LCP pair | `internal/plugins/iface/vpp/delete.go` (`deleteSubif` before `deleteLoopback`), `internal/le/test/deployment/vppifacedelete.go` (`vlanDeleted`, `vppInterfaceAddrs`); Linux `claude` `17ed74f658` 6/6 PASS + red-without-repair FAIL (`deleting VLAN loop0.200 took its parent loop0 with it`). |
| AC-5 | Live `0x8847` forwarding survives on `keep0` TAP across commits touching `gone0` and works on `new0` reusing `oldGoneTapIndex` | `internal/plugins/iface/vpp/lcp_taps.go` (`lcpHostTAPs`), `delete.go` (`releaseInputFeatures` before `removePairs`), `query.go` (`learnLateNative`), `internal/le/test/deployment/vppifacempls.go` (`proveMPLSTAPReuse`, `verifyReusedTAPIndex`); Linux `claude` `17ed74f658` green PASS + both red-without-repair FAILs (`no matching frame arrived`). |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ZE_VPP_IFACE_SCENARIO=vlan-qos-reload ./le test deployment vpp-iface` | N-A (real-VPP Docker deployment proof; unit wiring in `vppiface_test.go`, `TestVPPIfaceSelectionIncludesStandaloneProofs`) | Verified: `vppIface.Run` (`vppiface.go`) -> `prepareStandaloneProbe` + `proveStandaloneScenarios` (`vppifacestandalone.go`) -> `standaloneLab.proveVLANQoSReload` (`vppifaceqos.go`); PASS at `17ed74f658`. |
| `ZE_VPP_IFACE_SCENARIO=interface-delete ./le test deployment vpp-iface` | N-A (real-VPP Docker deployment proof; unit wiring in `vppifacedelete_test.go`, `TestDeletionStagesCoverTwoVLANsAndParentPrune`) | Verified: `vppIface.Run` -> `proveShared` -> `vppIface.proveInterfaceDelete` (`vppifacedelete.go`); 6/6 PASS at `17ed74f658`. |
| `ZE_VPP_IFACE_SCENARIO=mpls-tap-reuse ./le test deployment vpp-iface` | N-A (real-VPP Docker deployment proof; unit wiring in `vppiface_test.go`, `TestVPPIfaceSelectionIncludesStandaloneProofs`) | Verified: `vppIface.Run` -> `proveStandaloneScenarios` -> `standaloneLab.proveMPLSTAPReuse` (`vppifacempls.go`); PASS at `17ed74f658`. |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Live `ZE_VPP_IFACE_SCENARIO=interface-delete,vlan-qos-reload,mpls-tap-reuse ./le test deployment vpp-iface` on `ze-vpp-deployment:latest` (`vpp v26.06-release`) ran `af_packet_plugin.so`, `linux_cp_plugin.so`, `linux_nl_plugin.so`, `urpf_plugin.so`, and `tap_plugin.so` and forwarded 802.1Q and `0x8847` frames with `NET_ADMIN`, `/dev/net/tun`, `/dev/vhost-net`, and `WritableNetSysctl` (zero `--privileged`, zero `SYS_ADMIN`). |
| A-2 | confirmed | Live `mpls-tap-reuse` created `host-veth-new` via `createHostOnFreedTAPIndex` and passed `verifyReusedTAPIndex` on exact `oldGoneTapIndex` (`sw_if_index=3`). |
| A-3 | broken | Live VPP v26.06 runs exposed three real product bugs in `internal/plugins/iface/vpp` (4-bit `(PCP << 1) \| DEI` egress map encoding, late native interface learning in `ListInterfaces`, and `lcp-auto-subint` VLAN resurrection race on delete) plus missing `WritableNetSysctl` on `vppIface.containerSpec`. Fixed in `7c6f7d73fe` and `17ed74f658`; logged in Mistake Log and Deviations. |
| A-4 | confirmed | `prepareStandaloneProbe` cross-compiled `TestVPPIfaceWireProbe` (`vppiface_wire_probe_integration_linux_test.go`) under `tmp/evidence/bin/` and ran raw AF_PACKET `SOCK_RAW` + `PACKET_AUXDATA` capture/send inside the peer and VPP containers with no Python or `tcpdump` text parsing. |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Test infrastructure (`docs/architecture/testing/interop.md`) | Updated in `f5056052e1`; source anchors `vppifaceqos.go`, `vppifacestandalone.go`, `vppifacedelete.go`, `vppifacempls.go` verified by `./le doc check all` (0 errors on touched files). | Yes |
| Internal architecture (`docs/research/vpp-deployment-reference.md`, `docs/architecture/iface/vlan-qos-map.md`) | Three verified VPP v26.06 Fact rows added (`6404709977`, `7c6f7d73fe`, `17ed74f658`); `vlan-qos-map.md` updated for 4-bit `(PCP << 1) \| DEI` (`7c6f7d73fe`); `./le doc check all` source anchors verified clean. | Yes |
| Public & comparison pages (`features/interfaces.md`, `docs/features/interfaces.md`, `docs/guide/pppoe.md`, `website/compare/nos.md`) | Read `docs/features/interfaces.md`, `docs/guide/pppoe.md`, and `docs/guide/vpp.md` against the changes; `git grep` across `docs/`, `features/`, `website/` (excluding `blog/` and `changes/`) found zero contradicted pages; `website/changes/fragments/fixit-vpp-vlan-promiscuous.md` records `pages:` and `checked:`. | Yes |
| Config syntax / CLI / API / RPC / RFC / plugins / metrics (No categories) | `git diff-tree` over `f5056052e1`, `7c6f7d73fe`, `17ed74f658` touches zero YANG files, zero CLI/RPC command registrations, zero RFC summaries/tags, and zero Prometheus metrics; `./le repo check` passed. | Yes |
