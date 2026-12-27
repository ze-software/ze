# Spec: ipsec-vpp-policy-interface

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Thomas ruled on 2026-11-20, reversing that day's placement of this spec in the release: "plan/release/fixes/spec-ipsec-vpp-policy-interface.md will be done after the release". VPP IPsec is not a first-release feature. An operator SPD entry (`vpn ipsec policy`) on the VPP dataplane is still accepted and never installed (`vppPolicyInterface` refuses its interface index 0 and `reconcileSPDPolicies` reads that refusal as a platform with no dataplane), but no operator can select the VPP backend before `plan/post-release/features/spec-ipsec-dataplane-selector.md` lands: VPP is reachable only through the private test override `ze.test.ike.dataplane`. So the XFRM-only release stands, and this work is owed after it. The work done while the spec was in release scope stays done and is recorded below: the rulings (the WAN interface leaf, 3a found unworkable, B the VPP patch 0106), the first-task measurement, the inbound-reversal fix (AC-9, `50c7c86321`), and the patch with its real-VPP proof (`584dd88aa0`, evidence in the C-4 table, `755dfadb62`) |
| RFC gaps | - |
| Depends | - |
| Phase | 6/6 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Moved on 2026-11-20 from `plan/post-release/features/spec-ipsec-vpp-policy-interface.md`
into release scope (`plan/release/fixes/`), and returned here the same day by
Thomas's ruling "plan/release/fixes/spec-ipsec-vpp-policy-interface.md will be
done after the release". Status stays `design`: Thomas approved the interface
source only (Thomas's rulings, below); the rest of the design still goes to him
whole.

`spec-fixit-vpp-ipsec-inoperable` closed on 2026-08-10 with real-VPP SA
install/read-back evidence. That prerequisite is fulfilled. This spec owns the
interface an SPD binds to, the installation of IKE Child SA policies and operator
SPD entries on VPP, and the policy and rekey correctness that installation makes
reachable.

**Decided by Thomas on 2026-11-20 (C-2, his decision 2), then reversed the same
day:** decision 2 brought the real-VPP ESP proof
(`plan/post-release/features/spec-ipsec-vpp-dual-form-proof.md`) and the operator
dataplane selector (`plan/post-release/features/spec-ipsec-dataplane-selector.md`)
into the first release, following his ruling 3a on the first task's finding (1).
His later ruling, "plan/release/fixes/spec-ipsec-vpp-policy-interface.md will be
done after the release", returned this spec to post-release, and both of those
specs with it, because both depend on this one. VPP IPsec is not a first-release
feature, and the XFRM-only release stands. The design rulings below are unchanged.

## Task

**Nothing tells the VPP IPsec backend which VPP interface its SPD applies to, so
no IKE-produced policy and no operator SPD entry is installed on that backend.
Give the interface a source: the existing `vpn ipsec interface` leaf.**

VPP has no node-wide security policy database. A policy lives in an SPD, and an
SPD takes effect only on the interfaces it is bound to (`ipsec_interface_add_del_spd`).
`vppPolicyInterface` (`internal/component/ike/dataplane/vpp_policy.go`) therefore
refuses `SPParams.IfIndex` 0, which is correct: sw_if_index 0 is a real VPP
interface, so reading an unset field as "any" would program the wrong one.

`childPolicies`, `childPairPolicy`, and `childInstalledPolicies`
(`internal/component/ike/engine/child.go`) leave the field at its zero value,
and so does every operator SPD entry `reconcileSPDPolicies`
(`internal/component/ike/engine/spd_policy.go`) installs. So every IKE Child SA
policy is refused by that backend, and every operator entry is refused and
silently dropped (`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "SPD
dispositions").

The refusal is right. The gap is that nothing supplies the interface.

## Thomas's rulings

| Date | Ruling, his words in quotes | What it fixes here |
|------|-----------------------------|--------------------|
| 2026-11-20 | (5a) "An operator SPD entry on VPP binds to every interface Ze's SPD is attached to" | An operator entry shares the SPD Child SA policies use, with the node-wide meaning it has on XFRM |
| 2026-11-20 | Decision 7: "Pull the post-release spec forward" | Operator entries on VPP are installed, not refused. Its placement of this spec in release scope was reversed the same day (the last row) |
| 2026-11-20 | "reuse the existing IPsec WAN interface leaf" | On VPP the one Ze SPD is bound to the interface `vpn ipsec interface` names, resolved with `iface.ResolveVPPIndex`; Child SA policies and operator entries both land in it. XFRM is unchanged: `SPParams.IfIndex` stays 0 there |
| 2026-11-20 | Decision 3, answer "3a" | On VPP, RFC 4301 Section 5.2 inbound processing (cleartext matching an inbound PROTECT or DISCARD entry is discarded) is met by Ze itself: Ze derives an inbound ACL on the IPsec WAN interface (the `vpn ipsec interface` leaf, the interface Ze's one VPP SPD binds to) from the inbound PROTECT and DISCARD entries, because real VPP v26.06 forwards such cleartext (first task outcome). The ACL needs one owner shared with the VPP firewall backend, a composition still to be presented. **Found unworkable as stated on 2026-11-20; alternatives with Thomas (C-4)**: in SPD mode the decrypted inner packet re-enters `ip4-unicast` on the WAN interface with its RX interface unchanged and no decrypted flag (`esp_decrypt.c`, v26.06), so an input ACL denying the PROTECT selectors also drops decrypted tunnel traffic |
| 2026-11-20 | C-4, answer "B" to the option: "Patch VPP, one more next to the 14 Ze already carries. Decryption marks the packet; IPsec input then judges unmarked cleartext against the SPD: drop on protect or discard, pass on bypass. This is RFC 4301's own model, done where VPP actually knows what was decrypted." | Supersedes 3a's ACL (kept above as history). AC-8's mechanism is a VPP patch Ze carries: `third_party/vpp-patches-v26.06/0106-ipsec-judge-unprotected-inbound-traffic.patch` (Apache-2.0, VPP v26.06). The policy-mode decrypt nodes set `VNET_BUFFER_F_IPSEC_DECRYPTED`; `ipsec4/6-input-feature` read and clear it, pass a marked packet, and judge an unmarked non-ESP/AH/IKE packet over BYPASS, DISCARD and the PROTECT selectors by priority: PROTECT or DISCARD drop (counted), BYPASS passes, no match passes (Ze's catch-all is its own entry). Earlier rulings kept: one Ze SPD per VPP backend on the `vpn ipsec interface` WAN; the VPP firewall stays the only owner of interface ACLs, so no IPsec ACL is written |
| 2026-11-20 | Decision 2, following from 3a | `spec-ipsec-vpp-dual-form-proof` and `spec-ipsec-dataplane-selector` came into the first release (C-2). Reversed the same day (the next row) |
| 2026-11-20 | "plan/release/fixes/spec-ipsec-vpp-policy-interface.md will be done after the release" | Reverses the release placement of decisions 7 and 2: this spec returns to `plan/post-release/features/`, and the ESP dual-form proof and the dataplane selector, which depend on it, return with it. VPP IPsec is not a first-release feature; operators cannot select VPP before the selector lands, so the XFRM-only release stands. The design rulings above and the work done under them stay |

Alternatives Thomas rejected for the interface source:

| Alternative | Why he set it aside |
|-------------|---------------------|
| A per-Child-SA route lookup toward the peer (`iface.RouteLookup`) | It handles several WANs, but the SPD moves whenever routing changes |
| strongSwan's VPP plugin approach: bind to the interface holding the local address, exact match | It breaks when the local address is on a loopback |

Alternatives Thomas rejected for inbound cleartext on VPP (decision 3):

| Alternative | Why he set it aside |
|-------------|---------------------|
| (b) Keep VPP IPsec unselectable until such enforcement exists | He chose to build the enforcement (3a, then B). Its release placement was reversed later that day; VPP stays unselectable until the selector lands, after the release |
| (c) VPP route-based mode (an ipip tunnel with `tunnel protect`) | It brings no RFC 4301 inbound policy either |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform door: a backend that cannot apply a config exactly refuses it at verify; registration over hardcoding; `ze_ike` and `ze_vpp` compile-tag boundaries
  → Constraint: an unresolvable interface is refused, never guessed; no VPP-specific field or branch in shared engine/config types
- [ ] `internal/component/ike/README.md` - `ike/dataplane` is an ungated seam OSPF also uses, so a change to `SPParams` reaches OSPF's RFC 4552 installer; `engine` runs inside the daemon only (`RunsInProcessOnly`)
  → Constraint: OSPF hands a kernel ifindex to `SPParams.IfIndex`; VPP must keep refusing non-zero `SPParams.IfIndex`
- [ ] `internal/component/vpp/README.md` and `docs/architecture/vpp-host-tuning.md` - `ze_vpp` feature gate, VPP supervision, and VPP host-side decisions
  → Constraint: VPP dataplane code stays behind `ze_vpp`; host-resource warnings stay non-blocking
- [ ] `internal/le/README.md` and `docs/architecture/le-tooling.md` - `le` and `ze` are separate programs; deployment runners live under `internal/le/test/deployment`
  → Constraint: deployment evidence runs invoke compiled probes/binaries rather than linking Ze's product composition root into `le`
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - `## Design decisions` (2026-12-18 `RunsInProcessOnly` ruling) and "Following a dynamic WAN address"
  → Decision: the `ike` plugin runs inside the daemon only; the dynamic WAN address worker uses signals as triggers and the interface resolver as the truth
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - `## Facts` (four verified VPP v26.06 rows), "Decisions" (5a, the WAN-interface ruling, and C-4 option B patch `0106`), "SPD dispositions" (the VPP column and the silent drop), "Policy ownership"
  → Decision: an operator SPD entry on VPP binds to every interface Ze's SPD is attached to; on VPP that SPD is bound to the WAN leaf's interface; inbound cleartext on VPP is judged by VPP patch `0106`
  → Constraint: XFRM keeps a node-wide SPD with `SPParams.IfIndex` 0 for IKE policies; `CatchAllSupported` stays `ErrNoNodeWideSPD` here
- [ ] `docs/architecture/testing/interop.md` - `## Design decisions` and the real-VPP deployment proof
  → Constraint: keep the real-VPP IPsec and cleartext probes self-contained and scoped to VPP capabilities
- [ ] `ai/rules/protocol.md` - exact-or-reject for a backend that applies operator config
- [ ] `ai/rules/config.md` - the interface comes from an existing YANG leaf; no new leaf

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md` - Sections 4.4.1 (SPD), 5.1, and 5.2 (`RFC4301-4.4.1-2`, `RFC4301-5.2-4`, `RFC4301-5.2-7`, `RFC4301-5.2-8`)
  → Constraint: SPD consultation covers all traffic crossing the IPsec boundary (cleartext and IKE included); IKE requires an explicit BYPASS entry in the SPD; unmatched inbound ESP/AH must be discarded; inbound cleartext matching BYPASS/DISCARD/PROTECT is judged by the SPD
- [ ] `standards/rfc/short/rfc3948.md` - Sections 2.1 and 2.3 (`RFC3948-2.1-1`, `RFC3948-2.3-2`)
  → Constraint: ESP SPI is never zero and NAT-T keepalives are a single `0xff` octet, which lets VPP's UDP 4500 classifier distinguish IKE/keepalive from ESP-in-UDP
- [ ] `standards/rfc/short/rfc7296.md` - Sections 2.8 / 2.8.1 and 2.23 (`RFC7296-2.8.1-1`, `RFC7296-2.23-3`, `RFC7296-2.23-12`)
  → Constraint: during make-before-break Child SA rekey, both the old and new inbound SAs must remain eligible to receive packets until the old SA is deleted; on UDP 4500, four zero octets mark IKE while a non-zero SPI marks ESP-in-UDP

**Key insights:**
- The leaf exists, the resolver exists, the bind exists (`ensureSPD`); what is missing is the path from the leaf to the bind, a VPP reading of index 0 that is not "refuse", IKE BYPASS installation at WAN SPD bind before any PROTECT entry exists, AC-5 rekey/upsert handling, and AC-10 inbound L4 matching for BYPASS/DISCARD.
- `SPParams.IfIndex` is read by XFRM as `sel.ifindex` and copied into the SA state scope (`childStateScope`, `engine/child_scope.go`), so the VPP interface must not travel in it.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-26)
- [ ] `internal/component/ike/dataplane/vpp_policy.go` - `InstallPolicy` calls `vppPolicyInterface`, which refuses `IfIndex` 0 or out of u32 range with `ErrNotSupported`; `ensureSPD` creates one SPD per backend and binds it to each `swIfIndex` once (`b.spdBound`); `undoSPD` and `unbindSPD` undo a bind; `vppICMPSelectorError` refuses all non-TCP/UDP/SCTP constrained selectors (ICMP type/code, UDP-Lite ports, MH Type) with `ErrSAOptionRefused`; `ensureIKEBypass` / `vppIKEBypassEntries` install four IKE UDP 500/4500 bypass entries per PROTECT entry's local endpoint and note that this spec owes IKE bypass installation at WAN SPD bind when an operator BYPASS/DISCARD binds the SPD before any PROTECT entry exists; `CatchAllSupported` returns `ErrNoNodeWideSPD` (kept for `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md`)
- [ ] `internal/component/ike/dataplane/vpp.go` - `vppBackend` holds `spdID`, `spdBound`, `spdEntries`, `sadIDs`, `ikeBypass`, `protectLocal`; `RemoveSA` and `removeInstalled` (the AC-5 leak); the `RemoveSA` comment names this spec at a path that no longer exists
- [ ] `internal/component/ike/dataplane/dataplane.go` - the `Dataplane` interface; `SPParams.IfIndex` comment: the index of the forwarding plane the backend programs; IKE leaves 0; "Three refusals keep that inert today" (an under-count, see below); `SASelector.IfIndex` is the selector's kernel index
- [ ] `internal/component/ike/dataplane/xfrm_linux.go`, `internal/component/ike/dataplane/noop.go` - `xfrmBackend.InstallPolicy` upserts every policy; `noopDataplane` accepts every call as a test-only no-op
- [ ] `internal/component/ike/engine/child_scope.go` - `childStateScope` copies each policy's `IfIndex` into the SA's `SASelector`
- [ ] `internal/component/ike/engine/unmatched_xfrm_interface.go` - `xfrmInterfaceExemptions` sets `IfIndex: facts.ifIndex`, the kernel index `readXFRMInterface` reads with `iface.ResolveForBackend("kernel", name)` and `b.KernelIndex()`
- [ ] `internal/component/ike/engine/register.go` - declares `RunsInProcessOnly: true` (2026-12-18 decision) and `DataPlaneFeatures` with `Planes: []string{"kernel"}` (full `interface backend vpp` admission waits for `plan/post-release/features/spec-ipsec-dataplane-selector.md`, while `ze.test.ike.dataplane=vpp` stays the override here); `runEngine` loads the dataplane (`dataplane.Load(ikeDataplaneName())`) and resolves the leaf's first IPv4 address through `iface.Addresses`, after `iface.EnsureBackend`
- [ ] `internal/component/ike/engine/config_verify_commit.go` - `verifyIPsecCommit` is the plugin's `OnConfigVerify` callback and owns every commit-time dataplane refusal (`verifyUnmatchedEnforceable`, `verifyPeerSAOptions`, `verifyVolumeLifetimes`, `verifyForwardBypass`)
- [ ] `internal/component/ike/engine/apply.go` - `applyConfig` resolves `cfg.Interface` first (refusing a reload whose interface holds no IPv4 address when `local-address auto` peers depend on it) and reconciles the catch-all, bound XFRM interface entries, and operator SPD policies
- [ ] `internal/component/ike/engine/dynamic_wan.go` - the address worker re-reads the interface on address and create events; `readInterfaceAddr` answers an absent interface as "no address, wait"
- [ ] `internal/component/ike/engine/testport.go` - `ikeDataplaneName`: production loads `xfrm`; VPP is reachable only through `ze.test.ike.dataplane`
- [ ] `internal/component/iface/resolve.go` - `ResolveVPPIndex(name)` resolves atomically through `ResolveForBackend("vpp", name)` and `binding.VPPIndex()`, refusing unless the active iface backend is `vpp` (naming the active backend) and refusing 0 (`local0`) or invalid indexes
- [ ] `internal/plugins/fib/vpp/backend.go` (`toFibPath`), `internal/plugins/static/backend_vpp_linux.go` (`resolveVPPSwIfIndex`) - both resolve an interface name with `iface.ResolveVPPIndex`
- [ ] `internal/component/ike/engine/spd_policy.go`, `internal/component/ike/engine/child.go`, `internal/component/ike/engine/inner_selectors.go` - `reconcileSPDPolicies` and `installSPDPoliciesAtStart` return with nothing installed and no error when `isXFRMUnsupported` answers true (which it does for any `ErrNotSupported`, while `ErrSAOptionRefused` is never swallowed); `childPolicies`, `childPairPolicy`, and `childInstalledPolicies` leave `IfIndex` 0; `rollbackChildPolicies` (`child.go`) and `adoptStrandedLocked` (`inner_selectors.go`) also assume upsert
- [ ] `internal/component/ike/engine/unmatched.go` - `unmatchedPolicies` and `installUnmatchedEntries` skip the BYPASS catch-all when `CatchAllSupported` returns `ErrNoNodeWideSPD` (VPP catch-all remains owned by `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md`)
- [ ] `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` - the `interface` leaf (WAN interface; commit accepts a name the host does not carry yet); the `icmp-type` leaf under `policy` carries the note that the VPP dataplane installs no operator SPD entry and compares no ICMP type or code
- [ ] `internal/le/test/deployment/vppevidencerun.go`, `internal/le/test/deployment/vppevidencecleartext.go`, `internal/component/ike/dataplane/vpp_real_integration_test.go`, `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go` - `runIPsec` (`TestVPPRealDataplaneInstalls`) and `runCleartextProbe` (`TestVPPRealCleartextProbe`) both pass a hand-set index to the probe as `ZE_VPP_IPSEC_SW_IF_INDEX`
- [ ] `third_party/vpp-patches-v26.06/README.md` - carries `0106` (AC-8), `0107` (DPDK MTU), and `0108` (linux-cp netlink dump), so AC-10 amends `0106` or adds `0109`

**Behavior to preserve:**
- XFRM: every IKE policy and SA state carries interface index 0 and the policies stay byte-identical; the OSPF RFC 4552 installer keeps its kernel ifindex scoping; `xfrmInterfaceExemptions` keeps its kernel index
- VPP keeps refusing a non-zero `SPParams.IfIndex`, which today only a kernel index fills
- The `interface` leaf keeps its current meaning on both dataplanes (local address, IKE socket bind, dynamic WAN)

**Behavior to change:**
- On VPP, the SPD is bound to the leaf's interface, and Child SA policies and operator entries are installed in it
- An operator entry VPP cannot install fails the commit instead of being dropped silently

## Corrected facts

The post-release text of this spec carried two facts the tree contradicts.

| Stale statement | What the tree says |
|-----------------|--------------------|
| `buildIPsecPolicies` is "the one producer of a non-zero `IfIndex` in the tree" (the same claim stands in the `vppPolicyInterface` comment, `vpp_policy.go`) | `xfrmInterfaceExemptions` (`engine/unmatched_xfrm_interface.go`) also sets one, the kernel index of a bound xfrm interface. Both are kernel indexes. The `vppPolicyInterface` comment is corrected on the first edit of that file |
| The evidence run is under `internal/le/deployment/` | It is `internal/le/test/deployment/vppevidencerun.go` (`runIPsec`) |

The `SPParams.IfIndex` comment (`dataplane.go`) and the `RemoveSA` comment
(`vpp.go`) also name this spec at `plan/spec-ipsec-vpp-policy-interface.md`, a
path that no longer exists; the first edit of each points it at
`plan/post-release/features/spec-ipsec-vpp-policy-interface.md`.

## First task: measure cleartext inbound on a bound interface

**This is the first task, before any code, because its answer can invalidate the
design.**

VPP's `ipsec4-input-feature` (`src/vnet/ipsec/ipsec_input.c`, VPP master, read
on 2026-11-20) examines only ESP, AH and UDP 500 and 4500. Any other packet
increments `unprocessed` and passes. So plain cleartext arriving on an interface
Ze's SPD is bound to may never be tested against an inbound BYPASS or DISCARD
entry, and an operator `direction in` DISCARD would then drop nothing.

RFC 4301 Section 5.2 makes inbound processing apply to every packet arriving on a
protected interface, cleartext included. This must be measured on a real VPP at
the version the lab runs: bind an SPD carrying an inbound DISCARD for a cleartext
flow to an interface, send that flow, and read the interface counters and the
SPD entry's match counter.

| Result | What follows |
|--------|--------------|
| The cleartext packet is dropped by the DISCARD entry | The design stands; the measurement becomes AC-8's test |
| The packet passes, counted as `unprocessed` | The design cannot meet 5a for inbound cleartext. Stop and take it back to Thomas with the measurement: it is a design problem, not an implementation detail |

### Outcome of the first task (measured 2026-11-20)

Measured on real VPP v26.06 (x86 server, docker-lab on Ze's kernel), `./le test
deployment vpp` at commit `aba3cec65b`, by `TestVPPRealCleartextProbe`
(`internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go`) and
`internal/le/test/deployment/vppevidencecleartext.go`. The counters are those of
`ipsec4-input-feature`, verbatim:

| # | Frame | Matching entry | VPP's verdict | Counters |
|---|-------|----------------|---------------|----------|
| 1 | cleartext ICMP `100.64.46.10` -> `100.64.45.1` | inbound PROTECT `100.64.46.0/24` | FORWARDED | 'policy match' 0, 'bypass' 0, 'discard' 0, 'not matched' 1 |
| 2 | cleartext ICMP from `100.64.47.10` | inbound DISCARD `100.64.47.0/24` | FORWARDED | same counters as 1 |
| 3 | cleartext ICMP from `100.64.48.10` | inbound BYPASS `100.64.48.0/24` | FORWARDED | same counters as 1 |
| 4 | ESP, unknown SPI, `100.64.47.10` -> `100.64.45.1` (the orientation the engine writes an inbound selector: Src is the remote range) | inbound DISCARD `100.64.47.0/24` | dropped | 'discard' 0, 'not matched' 1 |
| 5 | ESP `100.64.45.10` -> `100.64.47.1` (the pair exchanged) | inbound DISCARD, only with the pair exchanged | dropped | 'discard' 1, 'not matched' 0 |

Two findings follow.

1. **Confirmed: VPP's inbound SPD never judges cleartext.** Frames 1 to 3 were
   forwarded unjudged whatever entry they matched, so RFC 4301 Section 5.2 step 3b
   ("If there is a match and the packet is to be discarded or bypassed, do so." and
   "If there is no match, discard the traffic.") is unmet on VPP in policy mode. This
   is the second row of the table above: the design cannot meet 5a for inbound
   cleartext, and AC-8 is not met by design. **Pending Thomas's ruling**; nothing in
   this spec decides it, and no work proceeds on AC-6's inbound half or AC-8 until he
   rules. **Ruled 2026-11-20, no longer pending:** Thomas answered decision 3 with
   "3a": Ze meets Section 5.2 for inbound cleartext itself, through an inbound ACL it
   derives on the IPsec WAN interface from the inbound PROTECT and DISCARD entries
   (Thomas's rulings). The same day that ACL was found unworkable as stated (it would
   also drop decrypted tunnel traffic, see the rulings row), and Thomas decided C-4
   option "B": VPP patch `0106-ipsec-judge-unprotected-inbound-traffic.patch`, built
   and proven live at `584dd88aa0` (see the C-4 table below).
2. **Defect found in passing: the VPP backend installed every inbound SPD entry
   address-reversed.** Frames 4 and 5 show it: VPP's inbound lookup compares the
   packet's destination with the entry's local range, and `vppSPDSelector`
   (`internal/component/ike/dataplane/vpp_policy.go`) wrote `SPParams.Src` and
   `SrcPort` into the local side for both directions, while the engine writes an
   inbound policy with Src on the remote side (`childPairPolicy`,
   `internal/component/ike/engine/child.go`). Small, and related to the work in
   hand, so it is fixed here (AC-9, "Found in passing" below).

The same run also showed an unrelated red: the scenario `fib` reported "real VPP
FIB route not observed" (a BGP-learned route installed through `fib-vpp` is not in
`show ip fib`). It was not investigated. This work did not cause it: that scenario
does not touch `pg1` or IPsec.

## Found in passing: inbound SPD entries address-reversed on VPP

| Item | Detail |
|------|--------|
| Defect | `vppSPDSelector` mapped `SPParams.Src`/`SrcPort` to VPP's local side for an inbound policy too, so an inbound BYPASS or DISCARD matched the traffic flowing the other way and missed the traffic it was written for (outcome, frames 4 and 5) |
| Fix | An inbound (`SADirIn`) policy maps `Dst`/`DstPort` to the local range and port and `Src`/`SrcPort` to the remote ones; outbound is unchanged. `recordedEntry` builds its probe through `vppSPDSelector`, and `PolicyDeleteCommand` and `Close` send back the recorded entry, so install, removal, the vppctl delete command and teardown agree. Landed in `50c7c86321` |
| Unit test | `TestVPPInstallPolicyInboundSides` (`internal/component/ike/dataplane/rfc7296_vpp_message_test.go`): the inbound entry's local side is Dst and port 53, its remote side Src and port 5000, the delete command and the removal name the same entry, and the outbound control keeps Src local |
| Real-VPP evidence | the next `./le test deployment vpp` run: `probe-esp-discard` counts 'discard' 1, `probe-esp-discard-reversed` counts 'discard' 0 |

## Decided design item: the inbound cleartext mechanism on VPP (C-4)

**Decided 2026-11-20: Thomas answered "B", a VPP patch (Thomas's rulings).** The
paragraphs below record why 3a's ACL was set aside and stay as history; the ACL
constraint in them no longer binds, because no IPsec ACL is written.

| Item | State |
|------|-------|
| Patch | `third_party/vpp-patches-v26.06/0106-ipsec-judge-unprotected-inbound-traffic.patch`, against VPP v26.06 `c3200b88dc`; applies with zero fuzz to the pristine release (checked 2026-11-20) and reproduces the edited sources. Compiled in the image build of 2026-11-20 |
| Image | `ze-vpp-deployment`, built only by `./le build vpp deployment` (`internal/le/build/vpp/deployment.go`), kept in le's image cache; `./le test deployment vpp` loads it (`readyImage`, `internal/le/test/deployment/vppiface.go`, through `interoplab.(*Docker).LoadCached`) and refuses on a cold cache naming the build command |
| AC-8 proof | The cleartext probe is now a proof (`judgeCleartextFrame`, `internal/le/test/deployment/vppevidencecleartext.go`): PROTECT and DISCARD frames owed dropped, BYPASS forwarded, each under its own counter, and `probe-esp-decrypted`, ESP the probe's SA decrypts (`decryptedProbePacket`), owed delivery with `IPSec decrypted packet` 1 |
| Evidence (2026-11-20, x86 server, docker-lab on Ze's kernel docker-53c57c37, commit 584dd88aa0) | `./le build vpp deployment` compiled the patched v26.06 and cached `ze-vpp-deployment` (lab-exit 0). `./le test deployment vpp` on it: PROTECT cleartext dropped, DISCARD cleartext dropped ('discard' 1), BYPASS cleartext forwarded ('bypass' 1), both ESP discard checks as AC-9 requires, and `probe-esp-decrypted` forwarded with 'policy match' 1: green for every IPsec check. Discrimination, the same run with `ZE_VPP_DOCKER_IMAGE=ligato/vpp-base:26.06-release`: red at `probe-cleartext-protect` ("real VPP forwarded cleartext ICMP echo ... matches the inbound PROTECT entry"). The `fib` scenario stayed red in both runs, unrelated ("real VPP FIB route not observed") |
| Still owed | an RFC 4301 Section 5.2 tag on the proof, recorded by `./le rfc record` |
| Not covered by the patch | fast-path SPDs, IPv6 extension headers, tunnel-protect SAs, a decrypted packet that leaves the unicast arc, RFC 4301 Section 5.2 step 4's inner-selector check (`third_party/vpp-patches-v26.06/README.md`) |

Historical context (before C-4 was decided "B" on 2026-11-20): ruling 3a
put an inbound ACL, derived from the inbound PROTECT and DISCARD entries, on the
interface `vpn ipsec interface` names. On 2026-11-20 that was found unworkable as
stated: in VPP's SPD mode the packet ESP decryption yields re-enters `ip4-unicast`
on the WAN interface with its RX interface unchanged and no decrypted flag
(`esp_decrypt.c`, v26.06), so an input ACL denying a PROTECT selector drops the
decrypted tunnel traffic too, which AC-8 forbids. Thomas therefore chose option B
(VPP patch `0106`) instead of any ACL; the VPP firewall backend
(`internal/plugins/firewall/vpp`) remains the sole owner of VPP interface ACLs
(`ACLInterfaceSetACLList`, `docs/architecture/firewall/fw-6-firewall-vpp.md`).

Where it lives, and why: this spec, not a new child. VPP patch `0106` (and its
AC-10 extension) exists to meet AC-8 and AC-10, which this spec owns, so
splitting the mechanism off would separate acceptance criteria from the spec
that owns them; `ai/META-DECISIONS.md` asks for the existing spec to be amended
first. Because Thomas chose option B instead of an ACL, there is no VPP
firewall-side scope.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The IPsec WAN interface leaf | `ze-ipsec-conf.yang` `vpn ipsec interface`; `resolveInterfaceAddr` (`engine/register.go`); `dynamic_wan.go` | Names the WAN; its first IPv4 address is the local address of peers that name none; Ze follows the address | Extends: by Thomas's ruling the same leaf names the interface Ze's VPP SPD is bound to. No new leaf |
| The VPP interface resolver | `iface.ResolveVPPIndex` (`internal/component/iface/resolve.go`) | Turns a logical interface name into a VPP sw_if_index, refusing when the active iface backend is not `vpp` | Extends (reused as is): the VPP IPsec backend resolves the leaf's name with it, as `fib/vpp` and `static` do |
| The VPP SPD bind | `ensureSPD`, `undoSPD`, `unbindSPD`, `b.spdBound` (`dataplane/vpp_policy.go`) | Creates the backend's one SPD and binds it to each interface a policy names | Extends: the bound interface comes from the leaf, once per backend, instead of from each policy; a leaf change unbinds the old interface and binds the new one |
| The VPP SPD/SA lifecycle | `vppBackend.InstallPolicy`, `RemoveSA`, `recordedEntry`, `b.spdEntries`, `b.sadIDs` (`internal/component/ike/dataplane/vpp.go`, `vpp_policy.go`) | Appends every installed SPD entry to `b.spdEntries` without upserting by selector; `RemoveSA` calls `deleteSAD` while a retired Child SA's PROTECT entry still references it and drops the identity from `b.sadIDs` on retval 0 | Extends (AC-5 / C-3): upserts outbound and template-free (BYPASS/DISCARD) entries by selector, keeps inbound PROTECT entries coexistent per `(selector, SaID)` during make-before-break rekey (`RFC7296-2.8.1-1`), and ensures retired PROTECT entries referencing a removed SA are deleted before `deleteSAD` (with deletion verified) |
| The VPP IKE BYPASS installer | `ensureIKEBypass`, `vppIKEBypassEntries`, `releaseIKEBypass` (`dataplane/vpp_policy.go`) | Installs four UDP 500/4500 bypass entries per PROTECT entry's local endpoint; comments note an SPD bound by BYPASS/DISCARD before any PROTECT entry drops peer IKE | Extends: installs the IKE UDP 500/4500 bypass entries for the WAN interface's local endpoint when Ze's SPD is bound to the WAN interface (even before any PROTECT entry exists), updates them on WAN move/rebind, and relies on AC-10 so non-IKE ESP/AH cannot match them |
| The index-0 refusal | `vppPolicyInterface` (`dataplane/vpp_policy.go`) | Refuses every policy with `IfIndex` 0 | Replaces its reading of 0: on VPP, 0 means "Ze's SPD", installed on the leaf's interface, and is refused only when no interface resolves. A non-zero index (a kernel index today) stays refused |
| The shared selector interface | `SPParams.IfIndex`, `SASelector.IfIndex` (`dataplane/dataplane.go`); `childStateScope` (`engine/child_scope.go`) | XFRM's `sel.ifindex`, copied into the SA state scope | Does not apply: the VPP interface never travels in it, so XFRM policies and states stay byte-identical (AC-2) |
| The operator SPD reconcile | `reconcileSPDPolicies`, `installSPDPoliciesAtStart` (`engine/spd_policy.go`), `isXFRMUnsupported` (`engine/child.go`) | Reads any `ErrNotSupported` install answer as "no dataplane" and accepts the commit (`ErrSAOptionRefused` already refuses) | Extends: once VPP installs operator entries, a VPP refusal of an entry fails the apply as AC-14 of `spec-rfc4301-architecture-gaps` already does for XFRM, and at start follows that spec's start-up rule |
| The commit-time dataplane verifier | `verifyIPsecCommit` (`engine/config_verify_commit.go`), `verifyPeerSAOptions`, `verifyVolumeLifetimes`, `verifyUnmatchedEnforceable` | Refuses VPP-unsupported options (`icmp-error-check`, `df-bit set`, volume lifetimes, `unmatched discard`) at commit naming the fix | Extends: a VPP dataplane with no `vpn ipsec interface` is refused at commit in `verifyIPsecCommit` the same way (AC-3) |
| The VPP catch-all refusal | `CatchAllSupported` (`dataplane/vpp_policy.go`), `installUnmatchedEntries` (`engine/unmatched.go`) | VPP answers `ErrNoNodeWideSPD`, so `unmatchedPolicies` is not installed on VPP | Does not apply: `CatchAllSupported()` remains owned by `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md`; this spec does not place `unmatchedPolicies` in the bound VPP SPD |
| The start-up rule for SPD install failures | `installUnmatchedAtStart` (`engine/unmatched.go`), `assertUnmatched` (`engine/apply.go`); doctor `ipsec-spd-install` | At start, install what it can, log at Error, report through doctor; a reload refuses | Extends: an SPD bind that fails at start (interface absent, already holding another SPD) follows the same rule |
| The dynamic WAN worker | `startAddressWorker`, `readInterfaceAddr` (`engine/dynamic_wan.go`) | Re-reads the leaf's interface on address and create events; an absent interface means "wait" | Extends: the same event retries a bind that failed because the interface was absent |
| The real-VPP evidence run | `runIPsec` (`internal/le/test/deployment/vppevidencerun.go`), `runCleartextProbe` (`internal/le/test/deployment/vppevidencecleartext.go`) | Programs a real VPP from a hand-set `ZE_VPP_IPSEC_SW_IF_INDEX` in both probes | Extends: both probes name the interface by the leaf and let the backend resolve it (AC-4), and the cleartext/ESP probe verifies AC-10 |
| The VPP firewall ACL writer | `internal/plugins/firewall/vpp` (`docs/architecture/firewall/fw-6-firewall-vpp.md`) | Merges ze-owned ACLs into an interface's vector and writes it whole with `ACLInterfaceSetACLList`, preserving foreign ACLs | Does not apply (C-4 decided "B", 2026-11-20): VPP patch `0106` judges inbound cleartext inside VPP's IPsec input node, so IPsec writes no interface ACL |
| VPP patch `0106` | `third_party/vpp-patches-v26.06/0106-ipsec-judge-unprotected-inbound-traffic.patch` | Marks policy-mode decrypted packets with `VNET_BUFFER_F_IPSEC_DECRYPTED` and judges unmarked inbound cleartext against inbound BYPASS, DISCARD, and PROTECT selectors in `ipsec4/6-input-feature` (AC-8, landed `584dd88aa0`) | Extends (AC-10): amends `0106` (or adds `0109`, since `0107`/`0108` are allocated) so inbound BYPASS/DISCARD call `ipsec_input_policy_l4_match` in priority order with RFC 3948 UDP 4500 classification and are excluded from `ipsec4_in_spd_hash_tbl` |
| The cleartext probe | `TestVPPRealCleartextProbe` (`dataplane/vpp_real_cleartext_integration_test.go`), `internal/le/test/deployment/vppevidencecleartext.go` | Proves AC-8 on `ze-vpp-deployment` (green at `584dd88aa0`; `probe-esp-discard` red on unknown-SPI ESP to `vppcleartext.Host` until AC-10) | Extends: adopts named-interface resolution (AC-4) and proves AC-10 once inbound BYPASS/DISCARD honor protocol and L4 ports |

## Design

### The proposed carrier: the VPP backend resolves the leaf itself

Thomas's ruling leaves open how the interface reaches VPP. The choice proposed
here: **the engine hands the backend the leaf's interface NAME once per apply,
through a backend-level call every backend answers, and the VPP backend resolves
it with `iface.ResolveVPPIndex` and binds its one SPD there.** Every policy keeps
`SPParams.IfIndex` 0, and the VPP backend reads 0 as "the SPD bound to the WAN
interface".

| Reason | Grounded in |
|--------|-------------|
| The interface is one fact per backend, not per policy: Ze has one SPD (`b.spdID`) and the ruling binds it to one interface. A per-policy field would copy the same value onto every policy, a second declaration of one fact (`ai/rules/principles.md`) | `ensureSPD` creates one SPD per backend |
| `SPParams.IfIndex` cannot carry it: XFRM reads it as `sel.ifindex`, and `childStateScope` copies it into the SA state scope | `dataplane.go`, `child_scope.go` |
| A VPP-only field in `SPParams` would make the engine name the VPP backend to fill it, and the engine cannot resolve a VPP index on XFRM anyway: `ResolveVPPIndex` refuses unless the iface backend is `vpp`. Only the VPP backend knows it programs a VPP index space | `iface/resolve.go`; system door, "The core knows nothing, and everything registers" |
| The name, not an index, crosses the seam, so the XFRM backend answers "node-wide, nothing to bind" and OSPF, which never makes the call, is unaffected | `internal/component/ike/README.md`, `ike/dataplane` is shared with OSPF |
| Resolution at install time follows a WAN that appears after Ze, as the leaf already promises: the bind is attempted when a policy is installed, refused naming the interface while it is absent, and retried on the dynamic WAN worker's events | YANG `interface` description; `dynamic_wan.go` |
| Operator entries and Child SA policies both carry `IfIndex` 0, so both land in the one bound WAN SPD with no per-producer change (`CatchAllSupported()` remains `ErrNoNodeWideSPD` here; `unmatchedPolicies` on VPP stays owned by `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md`) | `childPolicies`, `childPairPolicy`, `childInstalledPolicies`, `reconcileSPDPolicies`, `CatchAllSupported` |

**IKE BYPASS entries at WAN SPD bind (`RFC4301-5.2-4`).** Once VPP binds an SPD
to the WAN interface—even for an operator `vpn ipsec policy` BYPASS or DISCARD
entry installed before any PROTECT entry exists—VPP's inbound SPD drops peer
IKE packets on UDP 500 and 4500 unless explicit BYPASS entries match them
(`ensureIKEBypass` / `vppIKEBypassEntries`, `vpp_policy.go`). Binding the WAN
SPD from `vpn ipsec interface` therefore installs the IKE UDP 500/4500 BYPASS
entries for the WAN interface's local IKE endpoint(s) at SPD bind, refreshes
them when the WAN address or interface moves, and pairs them with AC-10 so
non-IKE ESP and AH packets cannot match them.

The interface-name call is a mandatory method on `Dataplane` every backend
answers (XFRM and noop return a documented no-op). Both alternatives—a VPP-only
`SPParams` field and an optional capability interface found by type
assertion—are already ruled out by standing architecture rules
(`ai/rules/principles.md`, `ai/doors/system.md`; see `### Alternatives set
aside`), so C-1 is settled and not an open choice for Thomas.

The `iface` resolver is called in the daemon process, as `resolveInterfaceAddr`
and `readXFRMInterface` already do. By Thomas's 2026-12-18 decision,
`engine/register.go` declares `RunsInProcessOnly: true`, so the IKE engine runs
inside the daemon only and shares the daemon's `iface` resolver. `register.go`
also keeps `DataPlaneFeatures` at `Planes: []string{"kernel"}` until
`plan/post-release/features/spec-ipsec-dataplane-selector.md` admits
`interface backend vpp`; `ze.test.ike.dataplane=vpp` stays the override here.
Running with `ze.test.ike.dataplane=vpp` while the active `iface` backend is
`kernel` causes `ResolveVPPIndex` to refuse loudly naming `"kernel"` (R-5).

### VPP inbound L4 matching for BYPASS and DISCARD (AC-10)

Verified from pinned VPP v26.06 (`c3200b88dc46bd380f00a49ca3392a102cc1980b`,
`src/vnet/ipsec/ipsec_input.c` and `src/vnet/ipsec/ipsec_spd_fp_lookup.h`,
recorded in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `## Facts`):

- Amend `third_party/vpp-patches-v26.06/0106-ipsec-judge-unprotected-inbound-traffic.patch`
  (or add `0109`, since `0107` and `0108` are already allocated in
  `third_party/vpp-patches-v26.06/`).
- In `ipsec_input_policy_match` and `ipsec6_input_policy_match`, evaluate
  inbound BYPASS and DISCARD entries through `ipsec_input_policy_l4_match` so
  protocol and L4 port ranges are compared, and decide BYPASS versus DISCARD by
  priority (higher priority wins, DISCARD wins ties) rather than fixed
  BYPASS-before-DISCARD order. Transit ESP and AH not addressed to Ze then still
  match operator BYPASS/DISCARD entries in operator priority order.
- Classify RFC 3948 UDP port 4500 packets consistently in both IPv4 and IPv6
  input nodes: UDP length 9 with payload byte `0xff` (NAT-T keepalive) or UDP
  length at least 12 with a zero 4-byte non-ESP marker classifies as protocol
  UDP destination port 4500 (`ports_known = 1`); UDP length at least 12 with a
  non-zero 4-byte SPI classifies as `IP_PROTOCOL_IPSEC_ESP` with
  `ports_known = 0`; UDP port 500 classifies as protocol UDP destination port
  500 (`ports_known = 1`).
- Exclude BYPASS and DISCARD lookups from `ipsec4_in_spd_hash_tbl`, which keys
  only on `(sa, da, policy_type)` with no protocol, ports, or SPI.
- Fast-path SPDs (`single_rule_in_match_5tuple` in `ipsec_spd_fp_lookup.h`)
  remain unsupported and unconfigured by Ze (documented in
  `third_party/vpp-patches-v26.06/README.md`).

### VPP SPD facts the design relies on

Read from VPP source on 2026-11-20; re-checked at the lab's VPP version during
the first task.

| Fact | Consequence |
|------|-------------|
| The outbound SPD lookup uses the egress interface of the routed cleartext | Outbound policies apply to traffic routed out of the WAN interface, which is where tunnel traffic leaves |
| The inbound lookup uses the receiving interface | Inbound ESP and cleartext are judged on the WAN interface they arrive on |
| One SPD may be bound to several interfaces | A later multi-WAN extension can bind more interfaces without a second SPD |
| An interface already holding an SPD refuses a second bind (`VNET_API_ERROR_SYSCALL_ERROR_2`) | A WAN carrying another SPD (configured outside Ze) is refused with the interface named (AC-7) |
| `ipsec4-input-feature` examines only ESP, AH and UDP 500 and 4500 | The first task's risk |

## Design documents

Derived by `./le spec design documents spec plan/post-release/features/spec-ipsec-vpp-policy-interface.md`
on 2026-12-26 from `## Subsystems changed`, covering every derived decision row,
the four verified VPP v26.06 `## Facts` rows this design relies on, and the
governing RFC 3948, RFC 4301, and RFC 7296 checklist requirements.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the system door | "A backend that cannot apply a config exactly refuses it at verify." | agrees | An unset leaf on VPP is refused at commit in `verifyIPsecCommit`, an unresolvable interface is refused at install, and a selector VPP cannot match is refused rather than dropped |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Decisions | `// Design:` header of `engine/child_scope.go`; Thomas's 5a ruling | "An operator SPD entry on VPP binds to every interface Ze's SPD is attached to." | agrees | Operator entries are installed in Ze's one VPP SPD, bound to the WAN leaf's interface |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Decisions | Thomas's interface ruling, 2026-11-20 | "On VPP, Ze's one SPD is bound to the interface `vpn ipsec interface` names." | agrees | This spec builds it |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | page this spec modifies | "That is an open defect, not a design." | agrees | This spec fixes that defect; the paragraph is rewritten when it lands |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | verified VPP v26.06 source and live measurement | "In upstream VPP v26.06, `ipsec4-input-feature` and `ipsec6-input-feature` inspect only ESP, AH, and UDP ports 500 and 4500, forwarding every other cleartext packet unjudged; policy-mode `esp_decrypt.c` re-injects decrypted inner packets onto `ip4-unicast` with the WAN RX `sw_if_index` unchanged and no decrypted buffer flag." | agrees | Explains why ruling 3a's ACL was unworkable and why C-4 option B (VPP patch `0106`, marking decrypted packets with `VNET_BUFFER_F_IPSEC_DECRYPTED` and judging unmarked cleartext in IPsec input) is the AC-8 mechanism |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | verified VPP v26.06 source (`ipsec_input.c`, `ipsec_spd_fp_lookup.h`) | "In upstream VPP v26.06, `ipsec_input_policy_match` and `ipsec6_input_policy_match` ignore protocol and L4 ports on inbound BYPASS and DISCARD entries and evaluate BYPASS before DISCARD regardless of priority; `ipsec4_in_spd_hash_tbl` keys only on `(sa, da, policy_type)` without protocol, ports, or SPI; and fast-path `single_rule_in_match_5tuple` omits protocol and ports." | agrees | Drives AC-10: amend `0106` (or add `0109`) so inbound BYPASS/DISCARD call `ipsec_input_policy_l4_match` in priority order with RFC 3948 UDP 4500 classification, exclude BYPASS/DISCARD from `ipsec4_in_spd_hash_tbl`, and document fast-path SPDs as unsupported and unconfigured |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | verified VPP v26.06 source (`ipsec_input.c`) and `vpp.go` measurement | "In VPP v26.06, `ipsec_input_policy_match` matches inbound tunnel-mode PROTECT entries by `(spi, da, sa)` in `ip4_inbound_tun_protect_policies` (each referencing one `sa_id`), `ipsec_spd_entry_add_del_v2` matches an SPD entry by its entire struct content rather than upserting by selector, and `ipsec_sad_entry_del` can return `retval == 0` while an SPD entry still references the SA." | agrees | Drives AC-5 and C-3: outbound and template-free entries upsert by selector, inbound PROTECT entries coexist per `(selector, SaID)` during make-before-break rekey, and `RemoveSA` removes referencing PROTECT entries before `deleteSAD` and verifies deletion |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | verified VPP v26.06 source (`ipsec_spd.c`, `ipsec_output.c`) | "In VPP v26.06, `ipsec_set_interface_spd` stores one `spd_index` per `sw_if_index` in `im->spd_index_by_sw_if_index` (so one SPD may bind to multiple interfaces), refuses an add on an interface that already holds an SPD with `VNET_API_ERROR_SYSCALL_ERROR_2`, and enables `ipsec4/6-output-feature` on `ip4/6-output` (egress interface) and `ipsec4/6-input-feature` on `ip4/6-unicast` (receiving interface)." | agrees | Grounds `### VPP SPD facts the design relies on` and AC-7: outbound policies run on the egress WAN interface, inbound policies run on the receiving WAN interface, one SPD can later span multiple WANs, and binding an interface that already holds an SPD fails with `VNET_API_ERROR_SYSCALL_ERROR_2` and is reported |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Following a dynamic WAN address | `// Design:` header of `engine/apply.go`, `engine/dynamic_wan.go`, `engine/register.go` | "A signal is a trigger and `resolveInterfaceAddrFn` is the truth, so a burst costs one read." | agrees | A bind refused while the WAN is absent is retried on the same worker's trigger, and the resolver stays the truth; the worker gains no second source |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `// Design:` header of `engine/register.go`, `engine/apply.go`, `engine/dynamic_wan.go` | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now" | agrees | `register.go` keeps `RunsInProcessOnly: true`, so `ResolveVPPIndex` runs inside the daemon process and no separate-process engine handler is added |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` header of `internal/le/test/deployment/vppevidencerun.go` and `vppevidencecleartext.go` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The VPP IPsec and cleartext/AC-10 probes run under `./le test deployment vpp` and add no unrelated kernel-capability check to other suites |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` header of `internal/le/test/deployment/vppevidencerun.go` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Unchanged: this spec touches only VPP IPsec deployment probes, not ExaBGP 4.2 historical comparators |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` header of `internal/le/test/deployment/vppevidencerun.go` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Unchanged: this spec touches only VPP IPsec deployment probes, not ExaBGP VPN fixtures |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/test/deployment` (`internal/le/README.md`) | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each release." | agrees | This spec touches no website build or documentation versioning |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/test/deployment` (`internal/le/README.md`) | "Use the feature catalogue for discovery, a primary operator guide for instructions and the feature inventory for evidence." | agrees | Operator documentation updates land in `docs/guide/ipsec.md` without duplicating instructions in feature pages |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/test/deployment` (`internal/le/README.md`) | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | This spec preserves all site config-example validation checks |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/test/deployment` (`internal/le/README.md`) | "For Codex CLI, use the in-process adapter and verified reads." | agrees | This spec touches no Codex CLI hook adapter |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/test/deployment` (`internal/le/README.md`) | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | The VPP deployment runner invokes compiled test probes and `vppctl` in the container without linking Ze's product composition root into `le` |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/test/deployment` (`internal/le/README.md`) | "`le` hands the building of an appliance image to `ze-host`." | agrees | This spec touches no appliance image builder; only VPP deployment probes change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `// Design:` header of `internal/component/ike/engine/source_guard.go` | "Static policy groups hold values without per-entry expiry." | agrees | Operator SPD policies keep consuming static `policy address-group` members without per-entry expiry |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `// Design:` header of `internal/component/ike/engine/source_guard.go` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | This spec touches no firewall table sets or dynamic policy groups |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `// Design:` header of `internal/component/ike/engine/source_guard.go` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | This spec touches no dynamic policy group expiry paths |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `// Design:` header of `internal/component/ike/engine/source_guard.go` | "restrict each `dynamic` address group to at most one firewall table, keeping Ze's 1:1 kernel table model." | agrees | This spec touches no firewall tables and writes no VPP interface ACL (C-4 option B) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `// Design:` header of `internal/component/ike/engine/source_guard.go` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | This spec touches no firewall reload or dynamic set preservation logic |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` header of `internal/component/ike/engine/inertness_test.go` | "Every engine operation names the message it carries or `none` with a reason" | agrees | This spec adds no plugin RPC or bus operation; the WAN interface name crosses the in-process engine-to-dataplane seam |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` header of `internal/component/ike/engine/inertness_test.go` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | This spec does not alter engine-to-plugin event delivery |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` header of `internal/component/ike/engine/inertness_test.go` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | This spec changes no plugin boot dependency handling |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` header of `internal/component/ike/engine/inertness_test.go` | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | This spec touches no ExaBGP process grant or wire protocol |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "use/store the hash of the yang we pre-compiled and check against it" | agrees | Any YANG description edit in `ze-ipsec-conf.yang` stays inside the existing hash-verified schema build |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "A fresh download generates the built-in YANG cache on its first build." | agrees | This spec checks in no generated YANG cache artifacts |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays" | agrees | This spec changes no interactive CLI or editor keybindings |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | This spec adds no cross-feature YANG leaf; it reuses the existing `vpn ipsec interface` leaf |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | This spec touches no BGP or BFD YANG modules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Standardize all BFD clients on the BGP form" | agrees | This spec touches no BFD client grammar |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | This spec touches no config-editor session adoption behavior |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "The adoption offer is by identity (account and origin)." | agrees | This spec touches no config-editor session adoption behavior |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Adopting requires the `config set` permission, the one typing the same changes needs" | agrees | This spec touches no session adoption permissions |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Only the sessions of the same user and the same origin are offered for adoption or can be adopted." | agrees | This spec touches no session adoption scoping |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "The config editor's session verbs are verb first: `show sessions` lists the editing sessions" | agrees | This spec adds or changes no config-editor session verbs |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "The allow and deny source lists of a service are checked by the service itself" | agrees | This spec touches no service allow/deny source lists |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | This spec touches no WireGuard configuration or firewall rules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | Operator SPD entries on VPP continue reading prefixes from `EffectivePairs` derived through the shared `policy address-group` type |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | Commit validation of empty address groups in operator SPD entries is preserved unchanged on VPP |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Inert `none` SPD entries continue projecting zero policies on VPP as on XFRM |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Preserved unchanged by `SPDPolicy.EffectivePairs` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "is superseded where it refuses a blocking rule naming a group that holds `none`: a deny, drop or reject rule that names an address group holding `none` is accepted" | agrees | Preserved unchanged by `SPDPolicy.EffectivePairs` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own" | agrees | This spec introduces no named definition outside `policy` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "An address group names each source of its members by the form of its entries: `cidr [ ... ]`" | agrees | This spec touches no `policy address-group` member-source schema |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "A list may name a defined empty group alongside other members." | agrees | Preserved unchanged in policy-group resolution |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`" | agrees | This spec touches no `policy` group list names |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "A nonempty group with no address" | agrees | Family-compatibility validation in `parseSPDPolicy` stays unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | This spec touches no service allow/deny prefix matching |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Equal-length matches on both service lists deny access." | agrees | This spec touches no service allow/deny tie-breaking |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | This spec touches no confirmed-commit lockout guard |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | This spec changes no startup policy-root protection |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies." | agrees | VPP operator SPD reconciliation projects the same already-validated `EffectivePairs` without imposing a smaller limit |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | This spec touches no address-group source schema |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | This spec touches no address-group URL source |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | This spec touches no address-group inversion syntax |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | This spec touches no address-group inversion rules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "refuse `invert yes` on `dynamic` address groups at commit, while keeping `invert yes` on `cidr`, `dns`, `url` and `country`." | agrees | This spec preserves dynamic-group inversion validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Correlated `(source, destination)` 2-tuples stay separate from unary `address-group`" | agrees | This spec touches no pair-group schema |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Add `external` as a 6th mutually exclusive firewall-augmented membership source" | agrees | This spec touches no `external` address-group source |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "remove `address-pair-group`, `source-destination-address`, PIPAPO concatenated pair lowering/readback" | agrees | This spec touches no address-pair-group or PIPAPO firewall code |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "factor it into a reusable grouping or typedef and reach it through YANG import" | agrees | This spec defines no duplicate YANG statements; it edits only existing leaf descriptions in `ze-ipsec-conf.yang` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules, and `key-chain` for IS-IS and OSPF key references." | agrees | This spec touches no firewall MSS or routing key-chain leaves |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Every service that contacts a configured server states the source address of its packets" | agrees | This spec keeps explicit source-address requirements intact |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "The source address of the row above is set on each server, not once for the service" | agrees | This spec changes no per-server source-address rule |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Ze has no built-in server. It contacts no outside service" | agrees | This spec adds no built-in external server or default endpoint |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "An IPsec peer that Ze connects to follows the source address rule of a server: its `local-address` is an IP address or `auto`" | agrees | `vpn ipsec interface` keeps supplying the address only for peers that explicitly set `local-address auto` (and `respond` peers), while also naming VPP's bound WAN interface |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "Completion lists the well-known public DNS servers (Google, Cloudflare and others)" | agrees | This spec touches no DNS or whois completion tables |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "outbound `source-address` also accepts `listener` to send from the listener's binding address without duplicating it" | agrees | This spec keeps IPsec peer `local-address` on `ip` or `auto` without changing listener-backed service rules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/ike/engine/config.go` and `register.go` | "startup never cuts or prunes `policy`. When data-plane pruning or a post-parse refusal inside a policy route rejects startup configuration text" | agrees | This spec does not alter startup config-rescue or `policy` root handling |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/inventory.go`, `probe.go`, `register.go` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | `engine/register.go` keeps `DataPlaneFeatures` `Planes: []string{"kernel"}` until `spec-ipsec-dataplane-selector.md` lands; this spec only completes VPP SPD policy wiring reachable via `ze.test.ike.dataplane=vpp` |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Preserved (as superseded for start by the 2026-11-26 row below); this spec changes no data-plane mismatch gate |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | This spec touches no firewall YANG annotations or VPP firewall verifier rules |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | `iface.ResolveVPPIndex` checks plane name `"vpp"` and `readXFRMInterface` checks `"kernel"`; this spec adds no implementation-named selector |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | This spec touches no BGP next-hop configuration |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | This spec touches no BGP policy chains |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | This spec touches no BGP policy chains |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | This spec touches no BGP export chain folding |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains." | agrees | This spec touches no BGP next-hop profiles |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | This spec touches no BGP route origination |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason" | agrees | This spec touches no BGP implied-filter seam |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Matches AC-3 and AC-7: an unresolvable WAN interface or refused VPP SPD bind at startup logs at Error and reports via `ze doctor` rather than refusing startup, while reloads refuse |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix." | agrees | Preserved: `register.go` keeps `DataPlaneFeatures` unchanged until `spec-ipsec-dataplane-selector.md` |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services" | agrees | `ike` remains an additional service block (`vpn/ipsec`), not a boot-holding essential service |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Superseded by the 2026-12-14 row below; this spec adds no mandatory plugin declaration |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Superseded by the 2026-12-14 row below; this spec adds no management-only recovery mode |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | This spec keeps existing `ike` plugin failure handling and startup reporting unchanged |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | This spec touches no BGP reactor code |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`) choose their peers under the lock" | agrees | This spec touches no BGP reactor commands |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | This spec touches no BGP peer definitions |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | This spec touches no BGP commit retry logic |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | This spec touches no firewall term schema |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | This spec touches no MPLS or RIB paths |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | This spec touches no authorization profiles |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | This spec touches no BGP prefix-lists |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | This spec touches no BGP router-id handling |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | This spec touches no policy-route startup behavior |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/ike/engine/register.go` | "When startup refuses the configuration text itself (including a refused value inside an additional or essential service, or a missing group in a policy route), Ze executes itself once and runs the last configuration that ran on this router whole" | agrees | This spec preserves config-rescue startup semantics; runtime VPP SPD bind refusals follow the startup log/doctor rule |
| `standards/rfc/short/rfc3948.md` | Compliance Checklist | derived standard of `internal/component/ike/dataplane` and `engine` | "[RFC3948-2.1-1] [MUST NOT] The SPI field in the ESP header MUST NOT be a zero value. (S2.1)" | agrees | AC-10 uses this invariant in `ipsec4/6-input-feature` to classify UDP 4500 packets with length >= 12 and a non-zero 4-byte SPI as `IP_PROTOCOL_IPSEC_ESP` (`ports_known = 0`), while zero 4-byte non-ESP markers classify as IKE UDP port 4500 |
| `standards/rfc/short/rfc3948.md` | Compliance Checklist | derived standard of `internal/component/ike/dataplane` and `engine` | "[RFC3948-2.3-2] [MUST] The sender MUST use a one-octet-long payload with the value 0xFF. (S2.3)" | agrees | AC-10 classifies UDP 4500 packets with UDP length 9 and payload byte `0xff` as NAT-T keepalives on UDP port 4500 (`ports_known = 1`) in both IPv4 and IPv6 input nodes so IKE BYPASS matches them |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | derived standard of `internal/component/ike/dataplane` and `engine` | "[RFC4301-4.4.1-2] [MUST] The SPD, or relevant caches, must be consulted during the processing of all traffic (inbound and outbound), including traffic not protected by IPsec, that traverses the IPsec boundary. This includes IPsec management traffic such as IKE. (§4.4.1)" | agrees | Binding Ze's VPP SPD to `vpn ipsec interface` with patch `0106` (AC-8) and AC-10 makes VPP consult the SPD for inbound and outbound traffic on the WAN interface, including unprotected cleartext and IKE |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | derived standard of `internal/component/ike/dataplane` and `engine` | "[RFC4301-5.2-4] [MUST] IKE traffic MUST have an explicit BYPASS entry in the SPD (§5.2)" | agrees | `ensureIKEBypass` / `vppIKEBypassEntries` install explicit UDP 500 and 4500 BYPASS entries at WAN SPD bind (including before any PROTECT entry exists, AC-6) and AC-10 keeps them scoped to UDP 500/4500 IKE traffic |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | derived standard of `internal/component/ike/dataplane` and `engine` | "[RFC4301-5.2-7] [MUST] In either case (unicast or multicast), if there is no match, discard the traffic. (§5.2)" | agrees | AC-10 fixes VPP's inbound BYPASS/DISCARD L4 matching so SA-less ESP and AH addressed to Ze no longer match IKE BYPASS entries and are discarded inside `ipsec4/6-input-feature` |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | derived standard of `internal/component/ike/dataplane` and `engine` | "[RFC4301-5.2-8] [MUST] If the packet is not addressed to the device or is addressed to this device and is not AH or ESP, look up the packet header in the (appropriate) SPD-I cache. If there is a match and the packet is to be discarded or bypassed, do so. (§5.2)" | agrees | AC-8 (patch `0106`, proven live at `584dd88aa0`) and AC-10 judge unmarked inbound cleartext and transit packets against inbound BYPASS, DISCARD, and PROTECT entries by priority with L4 matching |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | derived standard of `internal/component/ike/dataplane` and `engine` | "[RFC7296-2.8.1-1] [MUST] When there are two SAs eligible to receive packets, a node MUST accept incoming packets through either SA (§2.8.1)" | agrees | AC-5 and C-3 keep inbound tunnel PROTECT entries coexistent per `(selector, SaID)` during make-before-break Child SA rekey so packets arriving on either SPI are decrypted until the retired SA is removed |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | derived standard of `internal/component/ike/dataplane` and `engine` | "[RFC7296-2.23-3] [MUST] To tunnel IKE packets over UDP port 4500, the IKE header has four octets of zeros prepended and the result immediately follows the UDP header. (§2.23)" | agrees | AC-10 classifies UDP 4500 packets with UDP length >= 12 and a zero 4-byte non-ESP marker as IKE on UDP port 4500 (`ports_known = 1`) in both IPv4 and IPv6 input nodes so Ze's IKE BYPASS entries pass them to Ze's IKE sockets |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | derived standard of `internal/component/ike/dataplane` and `engine` | "[RFC7296-2.23-12] [MUST] To tunnel ESP packets over UDP port 4500, the ESP header immediately follows the UDP header. Since the first four octets of the ESP header contain the SPI, and the SPI cannot validly be zero, it is always possible to distinguish ESP and IKE messages. (§2.23)" | agrees | AC-10 classifies UDP 4500 packets with UDP length >= 12 and a non-zero 4-byte SPI as `IP_PROTOCOL_IPSEC_ESP` (`ports_known = 0`) so SA-less ESP-in-UDP cannot match IKE UDP 4500 BYPASS entries |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config: `set vpn ipsec interface <name>`, and `vpn ipsec policy` entries, on a daemon whose IKE dataplane is VPP (today only through `ze.test.ike.dataplane=vpp`)

### Transformation Path
1. `verifyIPsecCommit` (`engine/config_verify_commit.go`) refuses a VPP dataplane without `vpn ipsec interface` at commit (and continues refusing unsupported options and constrained non-TCP/UDP/SCTP selectors). `applyConfig` (`engine/apply.go`) reads `cfg.Interface` and hands the name to the loaded backend
2. The VPP backend records the name; on the next install (or WAN bind) it resolves the name with `iface.ResolveVPPIndex`, binds its one SPD (`ensureSPD`), unbinds any previously bound interface the leaf no longer names, and installs the WAN interface's IKE UDP 500/4500 BYPASS entries (`ensureIKEBypass` / `vppIKEBypassEntries`) at SPD bind even before any PROTECT entry exists
3. `childPolicies` / `childPairPolicy` / `childInstalledPolicies` (`engine/child.go`) and `reconcileSPDPolicies` (`engine/spd_policy.go`) produce policies with `IfIndex` 0; `InstallPolicy` places each in the bound WAN SPD (`unmatchedPolicies` is not placed here; `CatchAllSupported()` remains owned by `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md`)
4. VPP classifies outbound traffic on the egress WAN interface and inbound traffic (ESP, AH, IKE, and unmarked cleartext under patch `0106` / AC-10) on the receiving WAN interface

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine to dataplane backend | `Dataplane.RequiresPolicyInterface` and `SetPolicyInterface(name)`; `InstallPolicy` with `IfIndex` 0 | Yes (`TestVPPChildSAPolicyLandsInTheWANSPD`, `TestPolicyInterfaceApplyStartupReloadAndDynamicWAN`) |
| Dataplane to iface | `iface.ResolveVPPIndex` and `iface.Addresses` (`vpp_policy.go`) | Yes (`TestVPPSPDBindsToTheIPsecWANInterface`, live real-VPP `TestVPPRealDataplaneInstalls` and `TestVPPRealCleartextProbe`) |
| Dataplane to VPP | `ipsec_interface_add_del_spd`, `ipsec_spd_entry_add_del_v2`, `ipsec_spd_dump`, `ipsec_sa_v3_dump` (GoVPP binary API) | Yes (live real-VPP v26.06 `./le test deployment vpp scenario ipsec`, `E2=0` at `fdc5a7388f`) |

### Changed-Wire Census

**Search evidence:** scope `internal/component/ike/`, `internal/plugins/ospf/`, `internal/le/test/deployment/`; terms `IpsecInterfaceAddDelSpd`, `IpsecSpdEntryAddDelV2`, `IfIndex`, `ZE_VPP_IPSEC_SW_IF_INDEX`; positive control `ensureSPD` (found, `vpp_policy.go`). No config syntax, plugin protocol or peer-visible wire changes: the leaf exists, and the IKE and ESP bytes are unchanged. The one changed wire is the VPP binary API traffic Ze sends.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| VPP `ipsec_interface_add_del_spd` | writer | `ensureSPD`, `unbindSPD` (`dataplane/vpp_policy.go`) | sends `IpsecInterfaceAddDelSpd` with the bound sw_if_index | change: the index comes from the leaf, and a leaf change sends an unbind then a bind |
| VPP `ipsec_interface_add_del_spd` | reader | VPP's SPD interface bind (VPP source) | the bind refuses an interface already holding an SPD | preserve; the refusal is reported (AC-7) |
| VPP `ipsec_spd_entry_add_del_v2` | writer | `InstallPolicy`, `spdEntry` (`dataplane/vpp_policy.go`) | now reached by IKE and operator policies | change: entries reach VPP; rekey replacement per AC-5 |
| VPP `ipsec_spd_entry_add_del_v2` | reader | VPP's SPD (VPP source) | matches an entry by its whole content | preserve |
| `ZE_VPP_IPSEC_SW_IF_INDEX` | writer | `runIPsec` (`internal/le/test/deployment/vppevidencerun.go`) and `runCleartextProbe` (`internal/le/test/deployment/vppevidencecleartext.go`) | both probes pass a hand-set VPP interface index | replace: both runs name the interface instead (AC-4) |
| `ZE_VPP_IPSEC_SW_IF_INDEX` | reader | `TestVPPRealDataplaneInstalls` (`internal/component/ike/dataplane/vpp_real_integration_test.go`) and `TestVPPRealCleartextProbe` (`internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go`) | both tests read the hand-set index from `ZE_VPP_IPSEC_SW_IF_INDEX` | replace with the interface name |

### Integration Points
- `verifyIPsecCommit` (`engine/config_verify_commit.go`) - refuses a VPP dataplane with no `vpn ipsec interface` at commit
- `applyConfig` and the dynamic WAN worker - hand the leaf's name to the backend, retry a bind the interface's absence refused, and keep WAN IKE BYPASS entries aligned with the bound interface
- `reconcileSPDPolicies`, `installSPDPoliciesAtStart` - a VPP refusal of an operator entry fails the apply, or at start is logged and reported
- Doctor `ipsec-spd-install` and `ipsec-interface` - report a bind that failed at start

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The name flows config to engine to backend to VPP; no engine call reaches VPP directly |
| No unintended coupling (components stay isolated) | Yes | The engine names no backend; the VPP backend calls `iface`, as the engine's `resolveInterfaceAddr` already does |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses the leaf, `ResolveVPPIndex`, `ensureSPD` and the dynamic WAN worker (Existing Mechanisms) |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane path only; no per-packet work |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The interface is a method every registered backend answers, not a VPP field in `SPParams` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | No new name is introduced; searched `dataplane.Register` callers and `ikeDataplaneName` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | VPP's inbound SPD judges cleartext arriving on a bound interface | RFC 4301 Section 5.2; contradicted by a read of `ipsec_input.c` | 5a cannot be met for inbound cleartext; back to Thomas | First task, a real-VPP measurement | broken (measured 2026-11-20; Thomas ruled 3a, found unworkable as stated, then decided C-4 option B: VPP patch `0106`, proven live at `584dd88aa0`; AC-10 extends it to inbound BYPASS/DISCARD L4 matching) |
| A-2 | Ze is the only writer of an SPD on the WAN interface | the appliance runs Ze's VPP | a bind is refused | AC-7's test against a pre-bound interface | confirmed (`TestVPPSPDBindsToTheIPsecWANInterface` proves `VNET_API_ERROR_SYSCALL_ERROR_2` returns `opererr` wrapping `ErrPolicyInterfaceSPDConflict` naming the interface while preserving the prior binding; `TestPolicyInterfaceApplyStartupReloadAndDynamicWAN` proves reload refuses and startup logs/reports `doctor-ipsec-spd-interface-conflict`) |
| A-3 | `iface.ResolveVPPIndex` answers in the IKE engine's process | `engine/register.go` declares `RunsInProcessOnly: true`; `fib/vpp` and `static` call `ResolveVPPIndex`; `resolveInterfaceAddr` calls `iface.Addresses` in the daemon | the backend must get the index another way | a unit test with the vpp iface backend loaded, and the real-VPP run | confirmed (live on real VPP v26.06 at `fdc5a7388f`: `TestVPPRealDataplaneInstalls` resolved `loop0` -> `sw_if_index 1` and `loop1` via live `iface.ResolveVPPIndex` through `internal/plugins/iface/vpp`, and `TestVPPRealCleartextProbe` resolved `pg1` -> `sw_if_index 3`) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Cleartext inbound is never tested against the SPD (first task) | `unprocessed` counter rises, the DISCARD entry's counter does not | Measured 2026-11-20; resolved by C-4 option B (`0106-ipsec-judge-unprotected-inbound-traffic.patch`, proven live at `584dd88aa0`); AC-10 closes the remaining inbound BYPASS/DISCARD L4 matching gap |
| R-2 | A WAN created after Ze has no sw_if_index at first install | the bind is refused with the interface named | Retry on the dynamic WAN worker's events, as peers already wait |
| R-3 | A leaf change on reload leaves the SPD bound to the old interface | VPP's interface dump shows both | Unbind the old interface in the same apply (AC-7) |
| R-4 | Making operator entries effective on VPP exposes the rekey and upsert defects this spec owns | duplicate SPD entries after a rekey | AC-5 and the owned journal rows |
| R-5 | Running with `ze.test.ike.dataplane=vpp` while the active `iface` backend is `kernel` (`register.go` has `RunsInProcessOnly: true` and `DataPlaneFeatures` `Planes: ["kernel"]`; full `interface backend vpp` admission waits for `spec-ipsec-dataplane-selector.md`) | `ResolveVPPIndex` refuses, naming the active `"kernel"` backend | The refusal is loud by construction (`iface.ResolveForBackend("vpp", name)`), stopping any kernel ifindex from reaching VPP; unit tests and the real-VPP run load the `vpp` iface backend |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | VPP only, reachable through the test override: policies installed on the wrong interface, or operator entries that do not decide traffic. XFRM is untouched |
| How is it reverted? | A single commit revert; no config migration, because the leaf already exists |
| Who else touches this path? | `spec-rfc4301-architecture-gaps` (decision 5a, operator entries), `spec-ipsec-vpp-dual-form-proof`, `spec-ipsec-dataplane-selector`, `spec-ipsec-vpp-dataplane-readback`, `spec-ipsec-spd-final-discard-vpp-ospf`, the OSPF RFC 4552 installer |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `vpn ipsec interface` committed on a VPP dataplane | → | the backend-level interface call, `ensureSPD` | `TestVPPSPDBindsToTheIPsecWANInterface` |
| A `vpn ipsec policy` entry committed on a VPP dataplane | → | `reconcileSPDPolicies`, `InstallPolicy` | `TestVPPOperatorEntryLandsInTheWANSPD` |
| A Child SA established on a VPP dataplane | → | `childPolicies`, `childInstalledPolicies`, `InstallPolicy` | `TestVPPChildSAPolicyLandsInTheWANSPD` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `vpn ipsec interface <wan>` is set, the VPP dataplane is loaded, and an IKE Child SA is established | every policy of the Child SA is installed in Ze's one VPP SPD, and that SPD is bound to the sw_if_index `iface.ResolveVPPIndex` returns for `<wan>`, read back from VPP's SPD interface dump | VPP lets one SPD bind to several interfaces; Ze binds only the leaf's interface, by Thomas's ruling |
| AC-2 | The same configuration on the XFRM dataplane | the installed XFRM policies and SA states carry interface index 0 and are byte-identical to today's, read back from the kernel | OSPF's RFC 4552 kernel ifindex and `xfrmInterfaceExemptions`' kernel index keep their non-zero values, which they carry today |
| AC-3 | The VPP dataplane with no `vpn ipsec interface`, or with an interface `iface.ResolveVPPIndex` cannot resolve | with no leaf, `verifyIPsecCommit` (`engine/config_verify_commit.go`) refuses the commit, naming the VPP dataplane's need and the fix `set vpn ipsec interface <name>`; with a leaf naming an interface that is absent or not a VPP interface (including when the active `iface` backend is `kernel`), the install is refused naming the interface, the active backend if mismatched, and what would have been programmed (the SPD and its entries), and the message names `show interface` to find a VPP interface name. At start both follow the start-up rule: logged at Error and reported by `ze doctor` with the same fix | A leaf naming an interface the host does not carry yet is accepted at commit, as the leaf already promises for a late WAN; its SPD is bound when the interface appears |
| AC-4 | The real-VPP evidence runs (`runIPsec` in `internal/le/test/deployment/vppevidencerun.go` driving `TestVPPRealDataplaneInstalls`, and `runCleartextProbe` in `internal/le/test/deployment/vppevidencecleartext.go` driving `TestVPPRealCleartextProbe`) | both runs drive IKE-shaped policies with `IfIndex` 0 and a named WAN interface, and VPP's dump shows the SPD bound to that interface | The hand-set `ZE_VPP_IPSEC_SW_IF_INDEX` path is removed from both runs and both probes, not kept beside the new one (`ai/rules/no-layering.md`) |
| AC-5 | A Child SA rekey over the VPP backend | outbound and template-free (BYPASS/DISCARD) policies upsert cleanly on selector match, inbound PROTECT entries coexist per `(selector, SaID)` while both SAs are eligible during make-before-break rekey (`RFC7296-2.8.1-1`), and once the retired Child SA is removed ONE SPD entry per direction names the live SA while the retired entry AND the retired SA are gone: from VPP, from `b.spdEntries`, and from `b.sadIDs`. A delete VPP reports retval 0 for while keeping the object is not read as success. Proven against a real VPP | None: a retired entry or SA that survives teardown is the leak this criterion exists for |
| AC-6 | A `vpn ipsec policy` entry (bypass or discard) committed on the VPP dataplane with the leaf set, including before any Child SA PROTECT entry exists | the entry is installed in the same WAN SPD as Child SA policies, at its order, and decides matching traffic on the WAN interface; binding the WAN SPD installs the IKE UDP 500/4500 BYPASS entries (`ensureIKEBypass` / `vppIKEBypassEntries`, `RFC4301-5.2-4`) so peer IKE still crosses the bound WAN interface even before any PROTECT entry exists; an entry VPP cannot express exactly (any non-TCP/UDP/SCTP constrained selector, including ICMP type or code, UDP-Lite ports, and Mobility Header type, which `vppICMPSelectorError` refuses with `ErrSAOptionRefused`) is refused with the entry named and its fix; an install VPP refuses fails the apply as AC-14 of `spec-rfc4301-architecture-gaps` requires | Inbound cleartext on VPP is judged by Ze's VPP patch `0106` (C-4 decided "B", proven live at `584dd88aa0`, AC-8), and inbound BYPASS/DISCARD protocol/port matching is enforced by AC-10; VPP catch-all entries (`unmatchedPolicies` / `CatchAllSupported`) remain out of scope here and owned by `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md` |
| AC-7 | The leaf changes on reload from `<a>` to `<b>`, or `<b>` already holds an SPD Ze did not bind | on a change the SPD is unbound from `<a>` and bound to `<b>` in the same apply, read back from VPP; a bind VPP refuses because `<b>` holds another SPD fails the apply naming `<b>` and the cause, and at start is logged and reported by doctor | None |
| AC-8 | On a real VPP with `vpn ipsec interface <wan>` set, cleartext arrives on `<wan>` matching an inbound PROTECT entry, an inbound DISCARD entry, and an inbound BYPASS entry; ESP and IKE (UDP 500 and 4500) for a live Child SA arrive on the same interface | cleartext matching the inbound PROTECT or DISCARD entry is dropped, read from VPP's counters; cleartext matching the inbound BYPASS is delivered; ESP and IKE keep reaching the SPD and the IKE sockets, unaffected; traffic the Child SA decrypts is delivered, unaffected | None. Mechanism (C-4, decided "B"): Ze's VPP patch `0106-ipsec-judge-unprotected-inbound-traffic.patch` in the image the run boots. Proven by the cleartext proof of `./le test deployment vpp` on `ze-vpp-deployment` (green 2026-11-20, C-4 table); upstream VPP's own verdict (forwarded unjudged, measured 2026-11-20) does not meet it and is the proof's red |
| AC-9 | An inbound (`SADirIn`) policy installed on the VPP backend (found in passing, 2026-11-20) | the SPD entry's local range and port are the policy's `Dst` and `DstPort`, its remote range and port `Src` and `SrcPort`; an outbound policy keeps `Src` local; removal, the vppctl delete command and `Close` send back that same entry; on a real VPP an inbound DISCARD counts 'discard' for ESP from its remote range (`probe-esp-discard`) and not for the exchanged pair (`probe-esp-discard-reversed`) | None |
| AC-10 | On a real VPP with `vpn ipsec interface <wan>` set and a PROTECT entry (or WAN SPD bind) whose local tunnel end is `vppcleartext.Host` (100.64.45.1), so the backend's IKE BYPASS entries (`vppIKEBypassEntries`) are installed for it: SA-less ESP and AH arrive addressed to 100.64.45.1, ESP with a live SPI arrives from an unauthorized source, UDP 500 and RFC 3948 UDP 4500 IKE/keepalive/ESP-in-UDP arrive on `<wan>`, and transit ESP/AH not addressed to Ze crosses `<wan>` (found 2026-11-20, `escape-hatch-scoped-wider-than-its-justification.md`) | the SA-less ESP and AH are dropped inside VPP's SPD node (`ipsec4-input-feature`, and `ipsec6-input-feature` for IPv6), counted, with `'IPSec policy bypass'` at 0 (`RFC4301-5.2-7`); IKE on UDP 500 and RFC 3948 UDP 4500 (len 9 `0xff` keepalive, or len >= 12 with zero 4-byte non-ESP marker, classified as UDP port 4500 with `ports_known = 1`; len >= 12 with non-zero 4-byte SPI classified as `IP_PROTOCOL_IPSEC_ESP` with `ports_known = 0`; IPv6 parity) still reaches Ze's IKE sockets; transit ESP/AH not addressed to Ze still matches operator BYPASS/DISCARD by priority (higher priority wins, DISCARD wins ties, instead of fixed BYPASS-before-DISCARD order); and traffic a Child SA decrypts is still delivered. Mechanism: amend `0106-ipsec-judge-unprotected-inbound-traffic.patch` (or add `0109`, since `0107`/`0108` are allocated) so inbound BYPASS/DISCARD in `ipsec_input_policy_match` and `ipsec6_input_policy_match` call `ipsec_input_policy_l4_match`, and exclude BYPASS/DISCARD lookups from `ipsec4_in_spd_hash_tbl` (which keys only on `(sa, da, policy_type)` without protocol, ports, or SPI). Proven by `./le test deployment vpp` (`probe-esp-discard` targeting `vppcleartext.Host` plus IKE UDP 500/4500 checks; red on today's image where `'IPSec policy bypass'` passes SA-less ESP). The comment on `vppIKEBypassEntries` and its paragraph in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` update with the fix | Fast-path SPDs (`single_rule_in_match_5tuple` in `ipsec_spd_fp_lookup.h`) remain unsupported and unconfigured by Ze (`third_party/vpp-patches-v26.06/README.md`). No other survivor: SA-less ESP/AH addressed to Ze must never pass under IKE BYPASS entries |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Sets `vpn ipsec interface` and brings up a site-to-site tunnel on VPP | config, `applyConfig`, backend bind, `InstallPolicy`, VPP SPD | the real-VPP evidence run (AC-4) |
| 2 | Adds a `vpn ipsec policy` discard on VPP | config, `reconcileSPDPolicies`, `InstallPolicy`, VPP SPD | `TestVPPOperatorEntryLandsInTheWANSPD`, and the first task's measurement |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestVPPSPDBindsToTheIPsecWANInterface` | `internal/component/ike/dataplane/vpp_policy_test.go` | AC-1, AC-7: bind, rebind | not written |
| `TestVPPOperatorEntryLandsInTheWANSPD` | `internal/component/ike/dataplane/vpp_policy_test.go` | AC-6 | not written |
| `TestVPPChildSAPolicyLandsInTheWANSPD` | `internal/component/ike/engine/` | AC-1 from the engine | not written |
| `TestVPPWithoutIPsecInterfaceRefusedAtCommit` | `internal/component/ike/engine/` | AC-3 | not written |
| `TestXFRMPoliciesKeepInterfaceIndexZero` | `internal/component/ike/dataplane/` | AC-2 | not written |
| `TestVPPInstallPolicyInboundSides` | `internal/component/ike/dataplane/rfc7296_vpp_message_test.go` | AC-9 | written 2026-11-20, landed in `50c7c86321` |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| resolved sw_if_index | 1 to 4294967295 | 4294967295 | 0 (refused by `ResolveVPPIndex`) | N/A (u32) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-vpp-without-interface-refused` | `test/parse/ipsec-vpp-without-interface-refused.ci` | commit on a VPP dataplane with no `vpn ipsec interface` is refused with the fix | not written |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| the real-VPP IPsec evidence run | `internal/le/test/deployment/` | real VPP | AC-1, AC-4, AC-5, AC-6, AC-8, AC-10 on VPP itself | not written |

## Subsystems changed
- `internal/component/ike/dataplane` - mandatory backend-level interface call on `Dataplane` with XFRM/noop documented no-ops; VPP `vppPolicyInterface` reading index 0 as the bound WAN SPD resolved via `iface.ResolveVPPIndex`; WAN SPD bind/rebind and IKE UDP 500/4500 bypass installation at SPD bind; AC-5 rekey/upsert and `RemoveSA` PROTECT cleanup; stale `SPParams.IfIndex`, `vppPolicyInterface`, and `RemoveSA` comments fixed; AC-9 inbound side mapping (landed in `50c7c86321`)
- `internal/component/ike/engine` - commit-time refusal in `verifyIPsecCommit` (`config_verify_commit.go`) when VPP has no `vpn ipsec interface`; `applyConfig` and the dynamic WAN worker handing the leaf name to the backend and retrying a refused bind; making VPP operator SPD refusals fail apply (and log/doctor at start); Child SA rekey/rollback coordination for AC-5
- `internal/component/ike/ipsec/yang` - update `interface` and `icmp-type` descriptions in `ze-ipsec-conf.yang` once VPP installs operator SPD entries on the bound WAN SPD
- `internal/le/test/deployment` - replace hand-set `ZE_VPP_IPSEC_SW_IF_INDEX` with named WAN interface resolution in both `runIPsec` and `runCleartextProbe` (AC-4), and extend the deployment proof for AC-10
- `third_party` - amend `0106-ipsec-judge-unprotected-inbound-traffic.patch` (or add `0109`) in `third_party/vpp-patches-v26.06/` and update its `README.md` so inbound BYPASS/DISCARD honor protocol and L4 ports per AC-10

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | the leaf exists; only descriptions change |
| YANG validation constraints | No | no new leaf |
| YANG custom validators | No | the refusal is a commit verify in the engine |
| CLI commands/flags | No | none |
| CLI grammar (keyword before value) | N-A | no command added |
| Editor autocomplete | N-A | existing leaf |
| Functional test for new RPC/API | N-A | no RPC |
| Pipe completeness | N-A | no output |
| Env var registration | No | `ze.test.ike.dataplane` exists |
| Doctor check for runtime dependencies | Yes | the VPP SPD bind: `ipsec-spd-install` reports a bind refused at start |
| Doctor code per problem class | Yes | unresolvable WAN interface on VPP; interface already holding an SPD |
| Prometheus counters/metrics | No | none |
| BGP family surface (new SAFI / capability / attribute) | N-A | not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | VPP stays behind the test override |
| 2 | Config syntax changed? | No | descriptions only |
| 3 | CLI command added/changed? | No | none |
| 4 | API/RPC added/changed? | No | none |
| 5 | Plugin added/changed? | No | none |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md` |
| 7 | Wire format changed? | No | IKE and ESP unchanged |
| 8 | Plugin SDK/protocol changed? | No | none |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4301.md` rows for SPD processing on VPP, once measured |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`, the VPP evidence run |
| 11 | Affects daemon comparison? | No | none |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` |
| 13 | Route metadata keys added/changed? | No | none |
| 14 | Prometheus counters added/changed? | No | none |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | none |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | derived by `./le spec citation anchors spec plan/post-release/features/spec-ipsec-vpp-policy-interface.md` before implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/ipsec.md` |

### Public Pages

| Surface | Pages | Action / Search |
|---------|-------|-----------------|
| `features/` | `features/ikev2-engine.md`, `features/ipsec-data-model.md` | Checked against diff: neither claims VPP IPsec is operator-selectable; VPP stays behind private test override `ze.test.ike.dataplane=vpp` until `spec-ipsec-dataplane-selector` lands |
| `docs/guide/` | `docs/guide/ipsec.md` | Updated in `c9203176c1` (lines 1858-1875, 3248-3256) for VPP WAN SPD binding, operator SPD installation, and ICMP selector refusal |
| `website/` | none | Grep `website/` for `ipsec`/`VPP` confirms no website page claims VPP IPsec behavior changed; `no-news` carried on Commit B |
| `docs/comparison.md` | none | Grep `docs/comparison.md` confirms no VPP IPsec row contradicted |
| `../wiki/` | `ipsec.md` | Left behind until next wiki sync (follows edited `docs/guide/ipsec.md`; confirmed by `./le doc pages list spec ipsec-vpp-policy-interface`) |

## Owed on the first touch of `dataplane.go`: the `SPParams.IfIndex` comment under-counts

The comment on `SPParams.IfIndex` (`internal/component/ike/dataplane/dataplane.go`) says
"Three refusals keep that inert today" and names them: the `SADirFwd` direction refusal
in `spdEntry`, the transport-mode refusal in `vppProtectMode` (both `vpp_policy.go`), and
the unset-`Dir` refusal in `vppUnsupportedSA` (`vpp.go`).

**There is a fourth on the same path.** `buildIPsecPolicies`
(`internal/plugins/ospf/ipsec_install.go`) sets no `SAID`, and `SPActionProtect` is the
zero value of `SPParams.Action`, so every OSPF policy reaches `spdEntry` as a PROTECT
policy with `SAID` 0, which `spdEntry` refuses. It is reached only after
`vppProtectMode`, so widening the mode refusal alone still leaves it closed.

The comment's point survives: the count is an under-count, not a false claim. Correct the
count, and the path of this spec it names, on the first edit of that file.

## What this spec makes reachable: the rekey policy leak, and the SA under it

**Building this turns a latent defect live, so it is in scope here and it is not a
separate find.** No IKE policy reaches the VPP backend today, so no IKE rekey does
either. Supplying the interface removes exactly that block.

`xfrmBackend.InstallPolicy` (`internal/component/ike/dataplane/xfrm_linux.go`) UPSERTS
with `XfrmPolicyUpdate`, and `removeChildSAExcept` and `rollbackChildPolicies`
(`internal/component/ike/engine/child.go`), plus `adoptStrandedLocked`
(`internal/component/ike/engine/inner_selectors.go`) and `reconcileSPDPolicies`
(`internal/component/ike/engine/spd_policy.go`), are built on that behaviour: a
make-before-break rekey holds ONE shared policy per direction on XFRM, so it passes
`dropPolicy=false` and never sends the retired child's policy back to the dataplane.

The VPP backend does not upsert. `InstallPolicy`
(`internal/component/ike/dataplane/vpp_policy.go`) sends `ipsec_spd_entry_add_del_v2` with
`IsAdd` true and appends the entry to `b.spdEntries`. VPP matches an SPD entry by its
whole content, and a replacement child's entry differs in `SaID`: a rekey carries a new
SPI (RFC 7296 Section 2.8), which is a new `saIdentity` and a new SAD id (`allocSadID`,
`vpp.go`). So one rekey would leave VPP holding two entries per direction, and the retired
one would stay in `b.spdEntries` and in VPP until `Close`, naming a retired SA whose
reference VPP is still counting. At the same time, RFC 7296 Section 2.8.1 (`RFC7296-2.8.1-1`)
requires accepting incoming packets through either SA while both are eligible during
make-before-break rekey, and VPP matches inbound tunnel PROTECT entries by `(spi, da, sa)`
in `ip4_inbound_tun_protect_policies` (each referencing one `sa_id`), so deleting the old
inbound PROTECT entry at new-SA install time would drop in-flight packets on the old SPI
before the peer switches.

**The retired SA is leaked past `Close`, which is worse than the entry.** Found on
2026-08-10 by reading the whole chain. `removeChildSAOutgoing` and
`removeChildSAIncoming` (`internal/component/ike/engine/child.go`) call
`RemovePolicyParams` only when `dropPolicy` is true, and call `RemoveSA` unconditionally.
On a rekey the retired SA's PROTECT entry therefore still holds VPP's reference when
`RemoveSA` runs, `deleteSAD` returns retval 0 with the SA still installed (the behavior
`removeInstalled` measured on VPP v26.06), and `RemoveSA` drops the identity from
`b.sadIDs` on that success. `removeInstalled` iterates `b.sadIDs` for its SA deletes, so
the retired identity is no longer in the population it walks and no delete is ever sent.
The SA lives until VPP restarts. Recorded in
`plan/journal/false-synchronization-claim.md`.

Two shapes answer AC-5 while respecting `RFC7296-2.8.1-1`, and choosing between them is
part of this spec's design work (C-3): upsert outbound and template-free entries inside
VPP `InstallPolicy` while keeping inbound PROTECT entries coexistent per `(selector, SaID)`
and having `RemoveSA` delete recorded PROTECT entries referencing that `sadID` before
`deleteSAD` (and verify deletion), or add an engine-level `ReplacePolicy(old, new)` /
per-SA teardown call both backends honor while VPP still upserts template-free operator
entries.

## Design presentation

### What changes

On the VPP dataplane, Ze binds its one SPD to the interface `vpn ipsec interface`
names, and installs every Child SA policy and every operator SPD entry there. A VPP
dataplane with no such leaf is refused at commit with the command that fixes it, and
an operator entry VPP cannot install fails the commit instead of being dropped. XFRM
behaves exactly as today.

### Before and after

1. An operator commits a `vpn ipsec policy` discard entry on VPP. Before: the commit succeeds and nothing is installed. After: the entry is in the SPD bound to the WAN interface (its readback belongs to `plan/post-release/features/spec-ipsec-vpp-dataplane-readback.md`).
2. An operator brings up a tunnel on VPP with `vpn ipsec interface` unset. Before: the Child SA's policies are refused at install with "VPP has no node-wide SPD". After: the commit is refused and names `set vpn ipsec interface <name>`.
3. An operator moves `vpn ipsec interface` from one VPP interface to another. Before: not reachable. After: the SPD moves with the leaf in the same apply.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Per-Child-SA route lookup toward the peer (`iface.RouteLookup`) | Rejected by Thomas: the SPD moves with routing |
| Bind to the interface holding the local address (strongSwan's VPP plugin) | Rejected by Thomas: breaks with the address on a loopback |
| Carry the VPP index in `SPParams.IfIndex` | XFRM reads it as `sel.ifindex` and `childStateScope` copies it into the SA state scope, so XFRM would change |
| A VPP-only field in `SPParams`, filled by the engine | One fact copied onto every policy; the engine would have to name the VPP backend, and `ResolveVPPIndex` refuses on a non-VPP iface backend |
| An optional backend interface found by type assertion | A failed assertion disables the binding with no log line |
| Refuse operator entries on VPP (decision 7 option b) | Thomas chose to build the interface model instead; his later ruling moved that work after the release without changing the choice |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | How the interface reaches the VPP backend | Mandatory method on `Dataplane` every backend answers (XFRM and noop return a documented no-op). Both a VPP-only `SPParams` field and an optional capability interface found by type assertion violate standing architecture rules (`ai/rules/principles.md`, `ai/doors/system.md`; see `### Alternatives set aside`) | settled by standing architecture rules |
| C-2 | Whether `spec-ipsec-vpp-dual-form-proof` and `spec-ipsec-dataplane-selector` also come into release scope | (a) both stay post-release; (b) one or both come forward | DECIDED 2026-11-20 (his decision 2): both came into the first release. REVERSED the same day by "plan/release/fixes/spec-ipsec-vpp-policy-interface.md will be done after the release": this spec and both of them are in `plan/post-release/features/` |
| C-4 | The mechanism that drops inbound cleartext matching an inbound PROTECT or DISCARD entry on VPP (AC-8) | Ruled 3a (an inbound ACL derived on the WAN interface, one owner shared with the VPP firewall backend); found unworkable as stated on 2026-11-20 (it also drops decrypted tunnel traffic, `esp_decrypt.c` v26.06); B, a VPP patch: decryption marks the packet, IPsec input judges unmarked cleartext | DECIDED 2026-11-20: B (Thomas's rulings) |
| C-3 | The two AC-5 shapes (respecting `RFC7296-2.8.1-1`, since VPP matches inbound tunnel PROTECT entries by `(spi, da, sa)`) | (a) recommended: inside VPP `InstallPolicy`, upsert-by-selector for outbound and template-free (BYPASS/DISCARD) entries (add new, delete old — fixing operator edits, `rollbackChildPolicies`, outbound rekey, and `adoptStrandedLocked`), while keeping inbound PROTECT entries coexistent per `(selector, SaID)` during make-before-break rekey and having `RemoveSA` delete recorded PROTECT entries referencing that `sadID` before `deleteSAD` (and verify deletion); (b) an engine-level `ReplacePolicy(old, new)` / per-SA teardown call both backends honor, while VPP still upserts template-free operator entries | DECIDED 2026-12-26: (a) ("approved, C-3 (a)") |

## Implementation Steps

1. **Phase: First task, the cleartext inbound measurement** -- completed 2026-11-20 on real VPP v26.06 (`aba3cec65b`); Thomas decided C-4 option B (`0106`, proven live at `584dd88aa0`) and AC-9 landed in `50c7c86321`
2. **Phase: Wiring** -- the backend-level interface call, the engine handing it the leaf, the commit refusal in `verifyIPsecCommit`, and IKE UDP 500/4500 bypass at WAN SPD bind
   - Tests: `TestVPPSPDBindsToTheIPsecWANInterface`, `TestVPPWithoutIPsecInterfaceRefusedAtCommit`
   - Subsystems: `internal/component/ike/dataplane`, `internal/component/ike/engine`
   - Verify: tests fail, then pass
3. **Phase: Policies and operator entries** -- index 0 lands in the bound SPD; an operator refusal fails the apply; `ze-ipsec-conf.yang` descriptions updated
   - Tests: `TestVPPChildSAPolicyLandsInTheWANSPD`, `TestVPPOperatorEntryLandsInTheWANSPD`, `TestXFRMPoliciesKeepInterfaceIndexZero`
   - Subsystems: `internal/component/ike/dataplane`, `internal/component/ike/engine`, `internal/component/ike/ipsec/yang`
   - Verify: tests fail, then pass
4. **Phase: Rekey and the owned journal rows** -- AC-5 (per C-3 decision)
   - Subsystems: `internal/component/ike/dataplane`, `internal/component/ike/engine`
   - Verify: the rekey unit tests fail, then pass
5. **Phase: Real-VPP evidence (AC-4, AC-5, AC-6)** -- replace `ZE_VPP_IPSEC_SW_IF_INDEX` with named WAN interface resolution in both probes
   - Subsystems: `internal/le/test/deployment`, `internal/component/ike/dataplane`
   - Verify: the run's SPD and interface dumps
6. **Phase: AC-8 and AC-10 on the patched VPP** -- AC-8 patch, image, and proof landed 2026-11-20 (`584dd88aa0`); AC-10 amends `0106` (or adds `0109`) for inbound BYPASS/DISCARD L4 matching, RFC 3948 UDP 4500 classification, priority order, and `ipsec4_in_spd_hash_tbl` exclusion
   - Subsystems: `third_party`, `internal/le/test/deployment`, `internal/component/ike/dataplane`
   - Verify: `./le build vpp deployment` compiles the patched VPP; `./le test deployment vpp` passes the cleartext proof and `probe-esp-discard` / IKE UDP 500/4500 checks on `ze-vpp-deployment` and fails on `ligato/vpp-base:26.06-release`
   - Follow-up: an RFC 4301 Section 5.2 tag on the proof, through `./le rfc record`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file and symbol |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | XFRM policies and states byte-identical; OSPF's kernel index still refused on VPP |
| Naming | The backend-level call names an interface, not a VPP index |
| Data flow | The engine never names the VPP backend; only the VPP backend calls `ResolveVPPIndex` |
| Operator errors and doctor codes | The unset-leaf refusal and the bind refusals name their fix and doctor code |
| Rule: `ai/rules/no-layering.md` | The hand-set evidence index is removed from both probes, not kept beside the leaf path |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| SPD bound to the WAN leaf on VPP | the real-VPP run's SPD interface dump |
| Operator entries installed on VPP | the real-VPP run's SPD dump |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail open | An unresolvable interface or a refused bind must not leave traffic unjudged while the commit reports success; SA-less ESP/AH must never match IKE BYPASS entries (AC-10) |
| Input validation | The leaf's name is resolved, never parsed as an index |

### Failure Routing
| Failure | Route To |
|---------|----------|
| The first task shows cleartext is not judged | Happened 2026-11-20: Thomas ruled 3a, found unworkable as stated, then decided C-4 option B (VPP patch `0106`, proven live at `584dd88aa0`); AC-10 extends the patch for inbound BYPASS/DISCARD L4 matching |
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The silent drop of operator entries on VPP was the release reason while this spec was in release scope, and it comes from `isXFRMUnsupported` reading any `ErrNotSupported` as "no dataplane": a refusal that exists for a real platform limit also swallows a refusal that means "this backend lacks an input".

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `upsert-assumed-across-backends.md` | 2026-10-26 | `adoptStrandedLocked` assumes XFRM upsert; VPP keeps the old SPD entry |
| `upsert-assumed-across-backends.md` | 2026-10-26 | `recordedEntry` refuses identical duplicate or orphaned SPD entries forever |
| `upsert-assumed-across-backends.md` | 2026-10-26 | VPP fast-path delete of an absent entry fails, so the retry stays stranded |
| `identifier-reused-after-its-owner-is-gone.md` | 2026-10-26 | `liveSADID` resolves a new SA that reused a removed SA's identity |
| `false-synchronization-claim.md` | 2026-08-10 | VPP `RemoveSA` on a rekey leaks the retired SA past `Close` (AC-5) |
| `escape-hatch-scoped-wider-than-its-justification.md` | 2026-11-20 | VPP's inbound matcher ignores protocol and ports, so the IKE BYPASS entries pass SA-less ESP/AH to the tunnel end (AC-10) |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The SPD binds to the `vpn ipsec interface` leaf (Thomas, 2026-11-20) | route lookup per Child SA; interface holding the local address | His ruling; see "Thomas's rulings" |
| The interface name crosses the seam once per backend via a mandatory method on `Dataplane`, and the VPP backend resolves it | VPP-only `SPParams` field; the shared `IfIndex`; optional capability interface found by type assertion | Design, "The proposed carrier"; settled by standing architecture rules (`ai/rules/principles.md`, `ai/doors/system.md`) |

## Known Limitations

- One WAN interface. Several WANs would bind the one SPD to several interfaces, which VPP allows; nothing in this design prevents it, and no request for it exists.
- VPP stays reachable only through `ze.test.ike.dataplane` until `plan/post-release/features/spec-ipsec-dataplane-selector.md` lands, which also needs the ESP proof of `plan/post-release/features/spec-ipsec-vpp-dual-form-proof.md` (C-2: both post-release with this spec, by Thomas's ruling of 2026-11-20).

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Sections 4.4.1, 5.1, 5.2 | VPP dataplane with `vpn ipsec interface` set: outbound and inbound traffic on the WAN interface are judged against Ze's SPD, operator entries included | XFRM node-wide SPD; OSPF interface-scoped policies on XFRM | AC-1, AC-6, AC-8 tests | AC-2's XFRM byte-identity test |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names feature-code directories, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-10 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/ike/dataplane/` (with the `ze_vpp` tag the toolchain supplies), `./le test unit pkg path ./internal/component/ike/engine/`, `./le test functional parse` for the new `.ci`, and the real-VPP IPsec evidence run
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-ipsec-vpp-policy-interface.md` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- **VPP v26.06 patch `0109` (AC-10, `5ffe78c429`):** Added `third_party/vpp-patches-v26.06/0109-ipsec-inbound-bypass-discard-l4-match.patch` and documented it in `third_party/vpp-patches-v26.06/README.md` so `ipsec_input_policy_match` and `ipsec6_input_policy_match` enforce `ipsec_input_policy_l4_match` on inbound BYPASS/DISCARD in priority order (DISCARD wins ties), classify RFC 3948 / RFC 7296 §2.23 UDP 4500 packets (len 9 `0xff` keepalive and zero 4-byte marker as IKE UDP 4500 with `ports_known = 1`; non-zero 4-byte SPI as `IP_PROTOCOL_IPSEC_ESP` with `ports_known = 0`; truncated/malformed dropped with bounds checks before every read), exclude BYPASS/DISCARD from `ipsec4_in_spd_hash_tbl`, and give IPv6 AH/counter parity.
- **Wiring & WAN SPD bind/rebind (AC-1, AC-3, AC-6, AC-7, `c9cca22c24`):** Added mandatory `RequiresPolicyInterface() bool` and `SetPolicyInterface(name string) error` to `Dataplane` (`internal/component/ike/dataplane/dataplane.go`), `ErrPolicyInterfaceUnresolvable` / `ErrPolicyInterfaceSPDConflict` sentinels, `MarkPolicyInterfaceRequired` / `BackendRequiresPolicyInterface` registry metadata (`register_vpp.go`), XFRM/noop/recording documented no-ops, VPP WAN SPD bind/rebind (`b` bound before `a` unbound, preserving `a` on `VNET_API_ERROR_SYSCALL_ERROR_2` conflict) + pre-PROTECT WAN IKE UDP 500/4500 bypass (`SetPolicyInterface`, `addWANIKEBypass`, `syncWANIKEBypass`, `vpp_policy.go`), commit/validate refusal (`verifyPolicyInterface`, `verifyPolicyInterfaceNamed`, `config_verify_commit.go`, `config.go`), startup log+doctor / reload refusal (`applyPolicyInterface`, `retryPolicyInterface`, `apply.go`, `dynamic_wan.go`), and registered doctor codes `doctor-ipsec-spd-interface-unresolvable` and `doctor-ipsec-spd-interface-conflict` (`register_doctor_codes.go`, `doctor_spd_install.go`, `docs/architecture/doctor-and-health-checks.md`).
- **Index-0 WAN routing & operator SPD enforcement (AC-1, AC-2, AC-3, AC-6, `c9203176c1`):** Switched `vppPolicyInterface` to route `SPParams.IfIndex == 0` to `b.policySwIfIndex` (with lazy resolution for a late WAN and `opererr` refusal naming `set vpn ipsec interface <name>` when unset) while `vppRefuseKernelIfIndex` refuses any non-zero kernel index upfront (`ErrNotSupported`); added `spdPlatformUnavailable` (`spd_policy.go`) and updated `isXFRMUnsupported` (`child.go`) so VPP operator SPD refusals fail reload and log/report via `ipsec-spd-install` at startup with `retryRefusedSPDPolicies` recovery (`apply.go`); updated `ze-ipsec-conf.yang` descriptions, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, and `docs/guide/ipsec.md`.
- **AC-5 / C-3 (a) rekey upsert, verified `RemoveSA`, and 5 journal rows (`ba67b479b1`):** Implemented add-before-delete selector upsert in `installSPDEntry`/`installProtectEntry` (`supersededSPDEntries`, `deleteSupersededSPDEntries`) for outbound and template-free entries while keeping live inbound PROTECT entries coexistent per `(selector, SaID)` (`RFC7296-2.8.1-1`), updated `RemoveSA` (`vpp.go`) to delete referencing PROTECT entries before `deleteSADAndVerify` (`IpsecSaV3Dump` verification via `sadPresent`), rewrote `recordedEntry` + `spdOrigin` + `isLiveSADID` for duplicates/orphans/SA-identity reuse, added `removeRecordedSPDEntry` + `spdEntryPresent` (`IpsecSpdDump`) fallback on absent-entry deletes, added `vpp_rekey_test.go`, and aligned 7 pre-C-3-(a) non-RFC tests with independent `ze-test-judge` approvals (`ba67b479b1`, `3f7b49f18b`).
- **Real-VPP deployment proofs & promoted `.ci` (AC-4, AC-5, AC-6, AC-7, AC-8, AC-9, AC-10, `deb831be16`, `3f7b49f18b`, `fdc5a7388f`):** Removed `ZE_VPP_IPSEC_SW_IF_INDEX` from `vppevidencerun.go`, `vppevidencecleartext.go`, `vpp_real_integration_test.go`, and `vpp_real_cleartext_integration_test.go` in favor of named WAN resolution via live `iface.ResolveVPPIndex` and `IfIndex: 0`; verified pre-PROTECT IKE bypass, operator BYPASS/DISCARD, `loop0 <-> loop1` WAN rebind, make-before-break Child SA rekey, zero-orphan `Close()`, and all 14 live AC-8/AC-9/AC-10 packet frames on patched `ze-vpp-deployment` (`E2=0`) with red discrimination on upstream `ligato/vpp-base:26.06-release` (`E3=1`); promoted `test/parse/ipsec-vpp-without-interface-refused.ci` after 80/80 stress-repro pass.

### Bugs Found/Fixed
- **Inbound SPD address reversal (AC-9, `50c7c86321`):** `vppSPDSelector` wrote `Src`/`SrcPort` to local for both directions; fixed inbound to write `Dst`/`DstPort` to local and `Src`/`SrcPort` to remote (`TestVPPInstallPolicyInboundSides`, `probe-esp-discard` / `probe-esp-discard-reversed`).
- **VPP inbound cleartext unjudged (AC-8, `584dd88aa0`):** Upstream VPP v26.06 forwarded non-ESP/AH/IKE cleartext unjudged; fixed via patch `0106-ipsec-judge-unprotected-inbound-traffic.patch` (`TestVPPRealCleartextProbe`).
- **VPP inbound BYPASS/DISCARD ignored L4 protocol/ports (AC-10, `5ffe78c429`):** Upstream VPP matched SA-less ESP/AH against IKE UDP 500/4500 bypass entries and favored BYPASS over DISCARD regardless of priority; fixed via patch `0109-ipsec-inbound-bypass-discard-l4-match.patch` (`TestVPPRealCleartextProbe` 8 AC-10 frames).
- **VPP `ipsec_spd_interface_dump` emits 0-based pool `spd_index` (`3f7b49f18b`, `fdc5a7388f`):** `realVPPSPDIfaceBindings` and `realVPPAssertSPDBoundOnly` compared user `spd_id` against pool `spd_index` and merged unrelated SPDs; fixed to scope by bound `spd_index` alongside `realVPPHoldsSPD` and documented the fact in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`## Facts`).
- **Six owned journal rows fixed:** `upsert-assumed-across-backends.md` (3 rows), `identifier-reused-after-its-owner-is-gone.md` (2026-10-26), `false-synchronization-claim.md` (2026-08-10), and `escape-hatch-scoped-wider-than-its-justification.md` (2026-11-20), all marked `fixed:` in Commit A.

### Documentation Updates
- `docs/architecture/doctor-and-health-checks.md` (`c9cca22c24`): added `doctor-ipsec-spd-interface-unresolvable` and `doctor-ipsec-spd-interface-conflict` (`<!-- source: internal/component/ike/engine/doctor_spd_install.go -- spdInstallCheckDecl, answerSPDInstall, recordSPDReconcile -->`).
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`c9203176c1`, `ba67b479b1`, `3f7b49f18b`, Commit A): added VPP v26.06 `## Facts` rows (including `ipsec_spd_interface_dump` `spd_index`), updated "Decisions", "SPD dispositions", `recordedEntry`/`RemoveSA`/upsert, and patch `0109` paragraphs with source anchors (`vppPolicyInterface`, `SetPolicyInterface`, `ensureIKEBypass`, `verifyPolicyInterface`, `applyPolicyInterface`, `reconcileSPDPolicies`, `installSPDPoliciesAtStart`, `spdPlatformUnavailable`, `isXFRMUnsupported`, `realVPPSPDIfaceBindings`) and cleared all 6 spec-path citations.
- `docs/guide/ipsec.md` (`c9203176c1`): updated VPP operator SPD, ICMP selector refusal, and `vpn ipsec interface` WAN SPD binding paragraphs (`<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppPolicyInterface -->`).
- `docs/architecture/testing/interop.md` (`deb831be16`): updated "Real VPP IPsec, cleartext, and AC-10 inbound proof (`ipsec`)" with all 14 probe frames and source anchors (`runIPsec`, `prepareIPsecInterfaces`, `parseIPsecProbeExtended`, `TestVPPRealDataplaneInstalls`, `runCleartextProbe`, `vppAC10ProbeFrames`, `TestVPPRealCleartextProbe`).
- `third_party/vpp-patches-v26.06/README.md` (`5ffe78c429`): documented patch `0109` and fast-path SPD exclusion.
- `standards/rfc/short/rfc4301.md` (Commit A): updated stale `vppPolicyInterface` prose (`RFC4301-4.4.1-2`, `RFC4301-4.4.1-3`, `RFC4301-5.2-1`, `RFC4301-5.2-9`); ran `./le rfc update` (no generated delta).
- `./le doc check all`: 0 failures in any file owned by this spec (YANG commands 589/589, Command Usage 0 errors, Command Help Shape 6087/6087, Source anchors 0 stale in `ike/`/`vpp/`/`deployment/`, Digest anchors 3238/3238; sandbox denied reading sibling `../wiki` and `../gh-pages`, and 2 unrelated foreign journal `CAPTURE UNRESOLVED` lines exist outside our files).
- Public pages: `docs/guide/ipsec.md` updated in `c9203176c1`; `features/ikev2-engine.md` and `features/ipsec-data-model.md` verified unchanged (VPP stays behind `ze.test.ike.dataplane=vpp`); `website/` and `docs/comparison.md` grep found no contradicted claims; `no-news` on Commit B.
- Wiki pages left behind until next wiki sync: `ipsec.md` (follows edited `docs/guide/ipsec.md`).

### Deviations from Plan
- **A-1 broken (2026-11-20):** Upstream VPP v26.06 forwarded inbound cleartext unjudged; Thomas ruled 3a (found unworkable because decrypted packets re-enter `ip4-unicast` unmarked), then decided C-4 option B (`0106-ipsec-judge-unprotected-inbound-traffic.patch`), extended by patch `0109` for AC-10 (chosen as separate `0109` rather than amending `0106` so `0106..0108` stay cleanly separated).
- **Pre-C-3-(a) non-RFC unit test alignment:** Seven existing VPP dataplane unit tests (`ba67b479b1`: 6 tests; `3f7b49f18b`: `TestVPPInstallSASameSPIDifferentPeers`) explicitly asserted pre-C-3-(a) outbound duplicate coexistence or `RemoveSA` leaving PROTECT entries behind; each was reviewed and approved by an independent `ze-test-judge` agent (`Weakening-approved:` commit trailers).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-1 assumed VPP's inbound SPD judges cleartext arriving on a bound interface (RFC 4301 §5.2) | Upstream VPP v26.06 `ipsec4/6-input-feature` inspects only ESP, AH, and UDP 500/4500, forwarding other cleartext unjudged, and policy-mode `esp_decrypt.c` re-injects decrypted inner packets unmarked | First task live measurement on real VPP v26.06 (`aba3cec65b`) | Thomas decided C-4 option B: VPP patch `0106` (`584dd88aa0`) + patch `0109` (`5ffe78c429`, AC-10), proven live on `ze-vpp-deployment` and red on upstream VPP |
| approach | First live run of Phase 5 assumed `ipsec_spd_interface_dump` emits user `spd_id` | VPP v26.06 `vl_api_ipsec_spd_interface_dump_t_handler` emits 0-based `im->spds` pool `spd_index` rather than `spd_id` | Live `./le test deployment vpp scenario ipsec` run on Rex Claude | Fixed `realVPPSPDIfaceBindings` and `realVPPAssertSPDBoundOnly` (`3f7b49f18b`, `fdc5a7388f`) and recorded the verified Fact row in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Give VPP SPD interface a source from `vpn ipsec interface` resolved via `iface.ResolveVPPIndex` | Done | `internal/component/ike/dataplane/vpp_policy.go:SetPolicyInterface`, `vppPolicyInterface`; `internal/component/ike/engine/apply.go:applyPolicyInterface` | Tested in unit + live real VPP (`loop0`, `loop1`, `pg1`) |
| Install IKE Child SA policies (`IfIndex: 0`) in bound WAN SPD while refusing non-zero kernel indexes | Done | `internal/component/ike/dataplane/vpp_policy.go:vppRefuseKernelIfIndex`, `vppPolicyInterface`, `InstallPolicy` | `IfIndex != 0` refused with `ErrNotSupported`; `IfIndex == 0` routed to `b.policySwIfIndex` |
| Install operator `vpn ipsec policy` entries in bound WAN SPD and fail apply on VPP refusals | Done | `internal/component/ike/engine/spd_policy.go:spdPlatformUnavailable`, `reconcileSPDPolicies`, `installSPDPoliciesAtStart`; `internal/component/ike/engine/child.go:isXFRMUnsupported` | Startup logs/reports via `ipsec-spd-install` and retries on late WAN (`retryRefusedSPDPolicies`) |
| Preserve XFRM byte-identical policies and OSPF kernel `IfIndex` | Done | `internal/component/ike/dataplane/xfrm_linux.go:SetPolicyInterface`, `RequiresPolicyInterface`; `internal/component/ike/dataplane/dataplane_test.go:TestXFRMPoliciesKeepInterfaceIndexZero` | XFRM `SetPolicyInterface` is documented no-op |
| Resolve AC-5 rekey/upsert and `RemoveSA` leak (C-3 (a)) | Done | `internal/component/ike/dataplane/vpp.go:RemoveSA`, `deleteSADAndVerify`, `sadPresent`; `internal/component/ike/dataplane/vpp_policy.go:supersededSPDEntries`, `recordedEntry`, `removeRecordedSPDEntry` | 6 unit tests in `vpp_rekey_test.go` + live real-VPP rekey proof |
| Judge inbound cleartext (AC-8), inbound orientation (AC-9), and inbound BYPASS/DISCARD L4 match (AC-10) | Done | `third_party/vpp-patches-v26.06/0106-ipsec-judge-unprotected-inbound-traffic.patch`, `0109-ipsec-inbound-bypass-discard-l4-match.patch`; `internal/component/ike/dataplane/vpp_policy.go:vppSPDSelector` | All 14 live packet frames PASS on `ze-vpp-deployment`; red discrimination on upstream VPP |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestVPPSPDBindsToTheIPsecWANInterface`, `TestVPPChildSAPolicyLandsInTheWANSPD`, live `TestVPPRealDataplaneInstalls` (`fdc5a7388f`) | `SetPolicyInterface` + `vppPolicyInterface` resolve `vpn ipsec interface` via `iface.ResolveVPPIndex` and bind SPD |
| AC-2 | Done | `TestXFRMPoliciesKeepInterfaceIndexZero` (`dataplane_test.go`), `TestXFRMPolicyFromParamsKeepsInterfaceIndexZero` (`xfrm_linux_test.go`), `TestVPPChildSAPolicyLandsInTheWANSPD` | XFRM IKE/operator policies keep `IfIndex: 0`; OSPF & `xfrmInterfaceExemptions` keep non-zero kernel indexes |
| AC-3 | Done | `TestVPPWithoutIPsecInterfaceRefusedAtCommit`, `TestPolicyInterfaceApplyStartupReloadAndDynamicWAN`, `TestVPPInstallPolicyWithoutInterfaceRefused`, `TestVPPSPDBindsToTheIPsecWANInterface`, `test/parse/ipsec-vpp-without-interface-refused.ci` | Commit/validate refuses unset leaf with `set vpn ipsec interface <name>`, accepts late WAN, install refuses absent/kernel mismatch naming `show interface`, startup logs + reports doctor |
| AC-4 | Done | Live `./le test deployment vpp scenario ipsec` (`fdc5a7388f`, `E2=0`): `TestVPPRealDataplaneInstalls` (`loop0` -> `sw_if_index 1`) and `TestVPPRealCleartextProbe` (`pg1` -> `sw_if_index 3`) | `ZE_VPP_IPSEC_SW_IF_INDEX` completely removed from `vppevidencerun.go`, `vppevidencecleartext.go`, `vpp_real_integration_test.go`, `vpp_real_cleartext_integration_test.go` |
| AC-5 | Done | `vpp_rekey_test.go` (6 tests) + live `TestVPPRealDataplaneInstalls` (`fdc5a7388f`) | Outbound/template-free upsert, inbound `RFC7296-2.8.1-1` coexistence, `RemoveSA` PROTECT cleanup + `IpsecSaV3Dump` verification, 0 leaks past `Close()` |
| AC-6 | Done | `TestVPPOperatorEntryLandsInTheWANSPD`, `TestVPPOperatorSPDRefusalsFailApply`, live `TestVPPRealDataplaneInstalls` + `TestVPPRealCleartextProbe` (`fdc5a7388f`) | Pre-PROTECT 4 IKE UDP 500/4500 bypass + operator BYPASS/DISCARD in WAN SPD; constrained ICMP/UDP-Lite/MH refused with `ErrSAOptionRefused`; VPP refusals fail reload and log/doctor at startup |
| AC-7 | Done | `TestVPPSPDBindsToTheIPsecWANInterface`, `TestPolicyInterfaceApplyStartupReloadAndDynamicWAN`, live `TestVPPRealDataplaneInstalls` (`loop0 <-> loop1` rebind) | Rebinds `a` -> `b` in one apply; pre-bound `VNET_API_ERROR_SYSCALL_ERROR_2` fails naming `b` preserving `a`; startup reports `doctor-ipsec-spd-interface-conflict` |
| AC-8 | Done | Live `TestVPPRealCleartextProbe` (`fdc5a7388f`, `E2=0`; upstream red discrimination `E3=1` at `probe-cleartext-protect`) | Patch `0106`: PROTECT/DISCARD cleartext dropped, BYPASS forwarded, `probe-esp-decrypted` forwarded (`IPSec decrypted packet` 1) |
| AC-9 | Done | `TestVPPInstallPolicyInboundSides` (`50c7c86321`) + live `TestVPPRealCleartextProbe` (`probe-esp-discard` `'IPSec policy discard' 1`, `probe-esp-discard-reversed` `'IPSec policy not matched' 1`) | Inbound `vppSPDSelector` maps `Dst`/`DstPort` to local and `Src`/`SrcPort` to remote |
| AC-10 | Done | `./le build vpp deployment` (`5ffe78c429`, `BUILD_0109_EXIT=0`) + live `TestVPPRealCleartextProbe` (`fdc5a7388f`, all 8 AC-10 frames PASS) | Patch `0109`: SA-less ESP, AH, and UDP 4500 non-zero-SPI ESP dropped (`bypass 0`); IKE UDP 500, UDP 4500 `0xff` keepalive, and UDP 4500 zero-marker IKE forwarded (`bypass 1`); transit ESP BYPASS forwarded and equal-priority DISCARD beats BYPASS |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestVPPSPDBindsToTheIPsecWANInterface` | Done | `internal/component/ike/dataplane/vpp_policy_test.go` | PASS on Linux (`3f7b49f18b`) |
| `TestVPPOperatorEntryLandsInTheWANSPD` | Done | `internal/component/ike/dataplane/vpp_policy_test.go` | PASS on Linux (`3f7b49f18b`) |
| `TestVPPChildSAPolicyLandsInTheWANSPD` | Done | `internal/component/ike/engine/policy_interface_test.go` | PASS on Linux (`3f7b49f18b`) |
| `TestVPPWithoutIPsecInterfaceRefusedAtCommit` | Done | `internal/component/ike/engine/policy_interface_test.go` | PASS on Linux (`3f7b49f18b`) |
| `TestXFRMPoliciesKeepInterfaceIndexZero` | Done | `internal/component/ike/dataplane/dataplane_test.go` (+ Linux `TestXFRMPolicyFromParamsKeepsInterfaceIndexZero` in `xfrm_linux_test.go`) | PASS on Linux (`3f7b49f18b`) |
| `TestVPPInstallPolicyInboundSides` | Done | `internal/component/ike/dataplane/rfc7296_vpp_message_test.go` | PASS on Linux (`3f7b49f18b`) |
| Numeric boundary `sw_if_index` (`0`, `1..MaxUint32`, `MaxUint32`) | Done | `internal/component/ike/dataplane/vpp_policy_test.go` (`TestVPPSPDBindsToTheIPsecWANInterface`) | Refuses `0`, accepts `MaxUint32`, refuses numeric string parsing |
| `ipsec-vpp-without-interface-refused` | Done | `test/parse/ipsec-vpp-without-interface-refused.ci` | 80/80 stress-repro PASS (64 burners, 16 parallel) + promoted `./le test functional parse` `364/620 PASS` (`fdc5a7388f`) |
| Real-VPP IPsec evidence run (`ipsec` scenario) | Done | `internal/le/test/deployment/vppevidencerun.go`, `vppevidencecleartext.go`, `vpp_real_integration_test.go`, `vpp_real_cleartext_integration_test.go` | Live VPP v26.06 `E2=0` ALL GREEN + upstream red discrimination `E3=1` (`fdc5a7388f`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/ike/dataplane/*` | Done | `dataplane.go`, `register_vpp.go`, `vpp.go`, `vpp_policy.go`, `xfrm_linux.go`, `xfrm_other.go`, `noop.go`, `recording_zetest.go`, tests (`vpp_policy_test.go`, `vpp_rekey_test.go`, `vpp_real_*_integration_test.go`, etc.) |
| `internal/component/ike/engine/*` | Done | `apply.go`, `child.go`, `config.go`, `config_verify_commit.go`, `doctor_spd_install.go`, `dynamic_wan.go`, `register_doctor_codes.go`, `spd_policy.go`, `policy_interface_test.go`, mock updates |
| `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` | Done | Description updates only (`interface`, `icmp-type`) |
| `internal/le/test/deployment/vppevidencerun.go`, `vppevidencecleartext.go` | Done | Named WAN interface resolution + 8 AC-10 live packet probes |
| `third_party/vpp-patches-v26.06/0109-ipsec-inbound-bypass-discard-l4-match.patch`, `README.md` | Done | Patch `0109` zero-fuzz apply, `-Werror` build, live real-VPP verified |
| `test/parse/ipsec-vpp-without-interface-refused.ci` | Done | Promoted after 80/80 stress-repro pass |
| `internal/component/ike/cmd/show_dataplane_test.go`, `internal/plugins/ospf/ipsec_install_test.go` | Done | Test-only mock updates for new mandatory `Dataplane` methods |
| `docs/architecture/{doctor-and-health-checks,ike/ipsec-8-ikev2-child-xfrm,testing/interop}.md`, `docs/guide/ipsec.md`, `standards/rfc/short/rfc4301.md` | Done | All updated with verified source anchors |
| `plan/journal/{upsert-assumed-across-backends,identifier-reused-after-its-owner-is-gone,false-synchronization-claim,escape-hatch-scoped-wider-than-its-justification}.md` | Done | All 6 owned rows marked `fixed:` |

### Audit Summary
- **Total items:** 10 ACs, 6 Task requirements, 9 TDD plan items, 6 owned journal rows
- **Done:** 31 / 31
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (A-1 broken -> C-4 option B patches `0106` + `0109`; 7 pre-C-3-(a) non-RFC test alignments with independent `ze-test-judge` approvals)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Bind VPP's one SPD to the WAN interface `vpn ipsec interface` names, resolved via `iface.ResolveVPPIndex` | Real-VPP deployment proof + unit tests | Live `./le test deployment vpp scenario ipsec` at `fdc5a7388f` (`E2=0`): `TestVPPRealDataplaneInstalls` resolved `loop0` -> `sw_if_index 1` and rebound `loop0 <-> loop1`; `TestVPPRealCleartextProbe` resolved `pg1` -> `sw_if_index 3`; unit `TestVPPSPDBindsToTheIPsecWANInterface` PASS |
| Install IKE Child SA policies and operator `vpn ipsec policy` entries in the bound WAN SPD, refusing unset leaf and VPP refusals without silently dropping | Functional `.ci` + unit + real-VPP proof | Promoted `test/parse/ipsec-vpp-without-interface-refused.ci` (`364/620 PASS`, 80/80 stress-repro PASS); `TestVPPWithoutIPsecInterfaceRefusedAtCommit`, `TestVPPChildSAPolicyLandsInTheWANSPD`, `TestVPPOperatorEntryLandsInTheWANSPD`, `TestVPPOperatorSPDRefusalsFailApply` PASS; live `TestVPPRealDataplaneInstalls` verified pre-PROTECT IKE bypass + operator BYPASS/DISCARD |
| Preserve XFRM byte-identical `IfIndex: 0` and refuse non-zero kernel indexes on VPP | Unit tests (portable + Linux) | `TestXFRMPoliciesKeepInterfaceIndexZero`, Linux `TestXFRMPolicyFromParamsKeepsInterfaceIndexZero`, `TestVPPInstallPolicyWithoutInterfaceRefused` PASS (`3f7b49f18b`) |
| Make-before-break Child SA rekey without SPD duplicates or retired SA leaks (AC-5 / C-3 (a)) | Unit tests + real-VPP deployment proof | `vpp_rekey_test.go` (6/6 PASS at `3f7b49f18b`) + live `TestVPPRealDataplaneInstalls` (`fdc5a7388f`, `E2=0`): outbound PROTECT upsert, inbound coexistence, `RemoveSA` retirement, 0 orphans after `Close()` |
| Judge inbound cleartext (AC-8), inbound orientation (AC-9), and inbound BYPASS/DISCARD L4 matching + RFC 3948 UDP 4500 classification (AC-10) on VPP | Real-VPP live packet proof + red discrimination | `./le build vpp deployment` (`5ffe78c429`, `BUILD_0109_EXIT=0`); `./le test deployment vpp scenario ipsec` (`fdc5a7388f`, `E2=0`): all 14 live packet frames PASS on `ze-vpp-deployment`; upstream `ZE_VPP_DOCKER_IMAGE=ligato/vpp-base:26.06-release` fails cleanly (`E3=1`) at `probe-cleartext-protect` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Operator-selectable VPP IPsec dataplane (`interface backend vpp` admission / YANG selector) | Explicitly out of scope; VPP stays behind `ze.test.ike.dataplane=vpp` per Thomas's 2026-11-20 ruling | `plan/post-release/features/spec-ipsec-dataplane-selector.md` |
| VPP SPD final DISCARD catch-all (`CatchAllSupported`) and OSPF VPP support | Explicitly out of scope; `CatchAllSupported()` remains `ErrNoNodeWideSPD` here | `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md` |
| Public VPP SAD/SPD readback (`ListSAs`/`ListPolicies`) | Explicitly out of scope | `plan/post-release/features/spec-ipsec-vpp-dataplane-readback.md` |
| Real-VPP dual-form ESP receive measurement | Explicitly out of scope | `plan/post-release/features/spec-ipsec-vpp-dual-form-proof.md` |
| RFC 4301 §5.2 tag + `./le rfc record` on the VPP cleartext proof (`TestVPPRealCleartextProbe`) | Follow-up note under Phase 6; `standards/rfc/short/rfc4301.md` keeps `RFC4301-4.4.1-2` `{gap}` disclosing the untagged VPP proof until VPP catch-all and full VPP RFC proof land | `plan/post-release/features/spec-ipsec-spd-final-discard-vpp-ospf.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/ipsec-vpp-policy-interface-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | `review_gate: OK (1 code files, clean, hashes match tmp/review/ipsec-vpp-policy-interface-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md)` (all 40 spec code/test/schema/patch files pinned in artifact) |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases+allocation, design-documents+style(7q)+rfc-compliance+spec-completeness |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| close-1 | NOTE | Wiki page `ipsec.md` follows edited `docs/guide/ipsec.md` and waits for the next wiki sync | `../wiki/ipsec.md` | Reported in closure summary per `ai/rules/documentation.md` (wiki sync owns that edit) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/ike/dataplane/vpp_policy_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 25120 27 Dec 00:14 internal/component/ike/dataplane/vpp_policy_test.go` |
| `internal/component/ike/dataplane/vpp_rekey_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 26705 27 Dec 00:17 internal/component/ike/dataplane/vpp_rekey_test.go` |
| `internal/component/ike/engine/policy_interface_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 22274 26 Dec 23:56 internal/component/ike/engine/policy_interface_test.go` |
| `test/parse/ipsec-vpp-without-interface-refused.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2166 27 Dec 01:01 test/parse/ipsec-vpp-without-interface-refused.ci` (`cmp -s` against `HEAD`: `IDENTICAL`) |
| `third_party/vpp-patches-v26.06/0109-ipsec-inbound-bypass-discard-l4-match.patch` | Yes | `-rw-r--r--@ 1 thomas staff 46646 26 Dec 23:32 third_party/vpp-patches-v26.06/0109-ipsec-inbound-bypass-discard-l4-match.patch` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Child SA policies land in Ze's VPP SPD bound to `vpn ipsec interface` resolved via `iface.ResolveVPPIndex` | `vpp_policy.go:SetPolicyInterface`, `vppPolicyInterface`; Linux unit `TestVPPSPDBindsToTheIPsecWANInterface` & `TestVPPChildSAPolicyLandsInTheWANSPD` PASS (`3f7b49f18b`); live VPP v26.06 `TestVPPRealDataplaneInstalls` resolved `loop0` -> `sw_if_index 1` (`fdc5a7388f`, `E2=0`) |
| AC-2 | XFRM policies and SA states keep `IfIndex: 0` byte-identical; OSPF & `xfrmInterfaceExemptions` keep non-zero kernel indexes | `xfrm_linux.go:SetPolicyInterface` returns `nil`; `TestXFRMPoliciesKeepInterfaceIndexZero` & Linux `TestXFRMPolicyFromParamsKeepsInterfaceIndexZero` PASS (`3f7b49f18b`) |
| AC-3 | VPP without `vpn ipsec interface` refused at commit/validate with `set vpn ipsec interface <name>`, late WAN accepted, unresolvable/wrong-backend refused naming `show interface`, startup logs + doctor | `config_verify_commit.go:verifyPolicyInterface`, `config.go:validateIPsecSections`, `apply.go:applyPolicyInterface`; `test/parse/ipsec-vpp-without-interface-refused.ci` 80/80 stress-repro PASS & `364/620 PASS` (`fdc5a7388f`); `TestVPPWithoutIPsecInterfaceRefusedAtCommit`, `TestPolicyInterfaceApplyStartupReloadAndDynamicWAN` PASS (`3f7b49f18b`) |
| AC-4 | Both real-VPP evidence probes drop `ZE_VPP_IPSEC_SW_IF_INDEX` and drive `IfIndex: 0` via named WAN resolution | `git grep ZE_VPP_IPSEC_SW_IF_INDEX internal/` returns 0 hits in `vppevidencerun.go`, `vppevidencecleartext.go`, `vpp_real_*_integration_test.go`; live `TestVPPRealDataplaneInstalls` (`loop0`) & `TestVPPRealCleartextProbe` (`pg1`) PASS (`fdc5a7388f`, `E2=0`) |
| AC-5 | Child SA rekey upserts outbound/template-free, keeps inbound PROTECT coexistent (`RFC7296-2.8.1-1`), `RemoveSA` deletes referencing PROTECT & verifies via `IpsecSaV3Dump`, zero leaks | `vpp.go:RemoveSA`, `deleteSADAndVerify`; `vpp_policy.go:supersededSPDEntries`, `recordedEntry`, `removeRecordedSPDEntry`; `vpp_rekey_test.go` 6/6 PASS (`3f7b49f18b`); live `TestVPPRealDataplaneInstalls` rekey + `Close()` 0 orphans (`fdc5a7388f`, `E2=0`) |
| AC-6 | Operator `vpn ipsec policy` BYPASS/DISCARD install in bound WAN SPD with pre-PROTECT IKE UDP 500/4500 bypass; constrained ICMP/UDP-Lite/MH refused (`ErrSAOptionRefused`); VPP refusals fail reload and log/doctor at start | `vpp_policy.go:ensureIKEBypass`, `vppICMPSelectorError`; `spd_policy.go:spdPlatformUnavailable`; `TestVPPOperatorEntryLandsInTheWANSPD`, `TestVPPOperatorSPDRefusalsFailApply` PASS (`3f7b49f18b`); live `TestVPPRealDataplaneInstalls` pre-PROTECT IKE bypass + operator BYPASS/DISCARD PASS (`fdc5a7388f`, `E2=0`) |
| AC-7 | WAN leaf change rebinds `<a>` -> `<b>` in one apply; pre-bound `<b>` (`SYSCALL_ERROR_2`) fails naming `<b>` preserving `<a>` and reports `doctor-ipsec-spd-interface-conflict` at start | `vpp_policy.go:SetPolicyInterface`, `vppSPDBindError`; `TestVPPSPDBindsToTheIPsecWANInterface`, `TestPolicyInterfaceApplyStartupReloadAndDynamicWAN` PASS (`3f7b49f18b`); live `TestVPPRealDataplaneInstalls` `loop0 <-> loop1` rebind PASS (`fdc5a7388f`, `E2=0`) |
| AC-8 | Real VPP judges inbound cleartext against PROTECT/DISCARD/BYPASS while delivering decrypted ESP | Patch `0106`; live `TestVPPRealCleartextProbe` (`fdc5a7388f`, `E2=0`): PROTECT dropped (`IPSec cleartext matched protect` 1), DISCARD dropped (`IPSec policy discard` 1), BYPASS forwarded (`IPSec policy bypass` 1), `probe-esp-decrypted` forwarded (`IPSec decrypted packet` 1); upstream `ligato/vpp-base:26.06-release` red (`E3=1`) at `probe-cleartext-protect` |
| AC-9 | Inbound SPD entries map `Dst`/`DstPort` to local and `Src`/`SrcPort` to remote | `vpp_policy.go:vppSPDSelector`; `TestVPPInstallPolicyInboundSides` PASS (`3f7b49f18b`); live `probe-esp-discard` (`IPSec policy discard` 1) & `probe-esp-discard-reversed` (`IPSec policy not matched` 1) PASS (`fdc5a7388f`, `E2=0`) |
| AC-10 | Inbound BYPASS/DISCARD match protocol and L4 ports in priority order (DISCARD wins ties), classify RFC 3948 UDP 4500 packets, and exclude BYPASS/DISCARD from `ipsec4_in_spd_hash_tbl` | Patch `0109` (`5ffe78c429`, `./le build vpp deployment` `BUILD_0109_EXIT=0`); live `TestVPPRealCleartextProbe` (`fdc5a7388f`, `E2=0`): SA-less ESP, AH, and UDP 4500 non-zero-SPI ESP dropped (`bypass 0`, `not matched 1`); UDP 500 IKE, UDP 4500 `0xff` keepalive, and UDP 4500 zero-marker IKE forwarded (`bypass 1`); transit ESP BYPASS forwarded and equal-priority DISCARD beats BYPASS (`IPSec policy discard` 1) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze config validate` with `ze_test_ike_dataplane=vpp` and unset vs set `vpn ipsec interface` | `test/parse/ipsec-vpp-without-interface-refused.ci` | Yes: read file; seq=1 asserts exit 1 containing `vpn ipsec interface` and `set vpn ipsec interface <name>`, seq=2 asserts exit 0 (`configuration valid`) with `interface wan0`; 80/80 stress-repro PASS + `./le test functional parse` `364/620 PASS` (`fdc5a7388f`) |
| `vpn ipsec interface` -> `SetPolicyInterface` -> `ensureSPD` (WAN bind/rebind) | `internal/component/ike/dataplane/vpp_policy_test.go` (`TestVPPSPDBindsToTheIPsecWANInterface`) + live `TestVPPRealDataplaneInstalls` | Yes: unit + live VPP v26.06 `E2=0` (`fdc5a7388f`) |
| `vpn ipsec policy` -> `reconcileSPDPolicies` -> `InstallPolicy` | `internal/component/ike/dataplane/vpp_policy_test.go` (`TestVPPOperatorEntryLandsInTheWANSPD`) + `engine/policy_interface_test.go` (`TestVPPOperatorSPDRefusalsFailApply`) + live `TestVPPRealDataplaneInstalls` | Yes: unit + live VPP v26.06 `E2=0` (`fdc5a7388f`) |
| Child SA established -> `childPolicies` / `childInstalledPolicies` -> `InstallPolicy` | `internal/component/ike/engine/policy_interface_test.go` (`TestVPPChildSAPolicyLandsInTheWANSPD`) + live `TestVPPRealDataplaneInstalls` | Yes: unit + live VPP v26.06 `E2=0` (`fdc5a7388f`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | broken | Measured 2026-11-20 on real VPP v26.06 (`aba3cec65b`): upstream VPP forwarded inbound cleartext unjudged. Resolved via Thomas's C-4 option B (`0106-ipsec-judge-unprotected-inbound-traffic.patch`) + AC-10 (`0109-ipsec-inbound-bypass-discard-l4-match.patch`), proven live (`E2=0` at `fdc5a7388f`, upstream red `E3=1`). Recorded in Mistake Log and Deviations |
| A-2 | confirmed | `TestVPPSPDBindsToTheIPsecWANInterface` proves pre-bound `VNET_API_ERROR_SYSCALL_ERROR_2` returns `opererr` wrapping `ErrPolicyInterfaceSPDConflict` naming the interface and preserving the prior binding; `TestPolicyInterfaceApplyStartupReloadAndDynamicWAN` proves reload refuses and startup logs/reports `doctor-ipsec-spd-interface-conflict` |
| A-3 | confirmed | Live on real VPP v26.06 (`fdc5a7388f`, `E2=0`): `TestVPPRealDataplaneInstalls` resolved `loop0` -> `sw_if_index 1` and `loop1`, and `TestVPPRealCleartextProbe` resolved `pg1` -> `sw_if_index 3` through live `iface.ResolveVPPIndex` backed by `internal/plugins/iface/vpp` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature list (category 1, No) | `features/ikev2-engine.md`, `features/ipsec-data-model.md` read: VPP stays behind private test override `ze.test.ike.dataplane=vpp` until `spec-ipsec-dataplane-selector` lands | Yes |
| User guide & config examples (categories 6 & 17, Yes) | `docs/guide/ipsec.md` updated in `c9203176c1` (lines 1858-1875, 3248-3256) with `<!-- source: internal/component/ike/dataplane/vpp_policy.go -- vppPolicyInterface -->`; wiki page `ipsec.md` noted as waiting for next wiki sync | Yes |
| RFC compliance (category 9, Yes) | `standards/rfc/short/rfc4301.md` updated in Commit A for `vppPolicyInterface` / `SetPolicyInterface` / VPP patches `0106`+`0109`; `./le rfc update` clean; zero RFC-tagged tests modified | Yes |
| Test infrastructure (category 10, Yes) | `docs/architecture/testing/interop.md` updated in `deb831be16` (lines 1132-1250) with all 14 probe frames and verified source anchors | Yes |
| Internal architecture & doctor checks (categories 12 & 16, Yes) | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`c9203176c1`, `ba67b479b1`, `3f7b49f18b`, Commit A), `docs/architecture/doctor-and-health-checks.md` (`c9cca22c24`), and `third_party/vpp-patches-v26.06/README.md` (`5ffe78c429`) updated; `./le doc check all` reports 0 stale anchors in any spec file | Yes |
| Config syntax / CLI / API / Plugin / Wire / Comparison / Metrics (categories 2-5, 7-8, 11, 13-15, No) | `ze-ipsec-conf.yang` changed descriptions only (`c9203176c1`); `git grep` over `docs/comparison.md` and `website/` confirms no contradicted claim; `no-news` carried on Commit B naming `ze-ipsec-conf` and changed Go packages | Yes |
