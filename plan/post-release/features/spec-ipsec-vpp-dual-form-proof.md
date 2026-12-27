# Spec: ipsec-vpp-dual-form-proof

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Real-VPP dual-form evidence gates optional operator-selectable VPP, not shipped XFRM. Thomas brought this spec into the first release on 2026-11-20 (his decision 2) and reversed that the same day by ruling "plan/release/fixes/spec-ipsec-vpp-policy-interface.md will be done after the release": this spec depends on that one, so it returns to post-release with it. VPP IPsec is not a first-release feature; no operator can select VPP before `plan/post-release/features/spec-ipsec-dataplane-selector.md` lands, so the XFRM-only release stands. |
| RFC gaps | - |
| Depends | spec-ipsec-vpp-policy-interface (closed) |
| Phase | 2/3 |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Moved on 2026-11-20 from `plan/post-release/features/spec-ipsec-vpp-dual-form-proof.md`
into `plan/release/validation/`, by Thomas's decision 2 of that day, and returned
here the same day by his ruling "plan/release/fixes/spec-ipsec-vpp-policy-interface.md
will be done after the release", because this spec depends on that one.
`spec-ipsec-vpp-policy-interface` closed on 2026-12-27 (`e24a067fea`), unblocking
this spec.

## Task

Own AC-5 split from `plan/post-release/features/spec-ipsec-esp-dual-form-receive.md`,
including its VPP A-6/AC-6 assumption evidence, R-4 policy dependency, Phase 4
VPP capability handling, and real-VPP harness extension. The parent retains
all XFRM evidence, Stories 1..3, throughput R-1, A-7 bookkeeping, durable
Design links, and ledger regeneration. Its complete original design, test
proposals, provenance, and dated findings remain the historical record;
VPP passages there are non-owning references to this child.

The production dataplane is XFRM. `plan/post-release/features/spec-ipsec-dataplane-selector.md`
records that VPP is unavailable to operators and must not become selectable
before the policy-interface and real-ESP prerequisites hold. Its real-VPP proof
prerequisite names this owner; SA installation and read-back do not clear it.

Goal: prove live on real VPP v26.06 (`./le test deployment vpp scenario ipsec`,
patched `ze-vpp-deployment` carrying patches `0106` and `0109`) that ONE
policy-mode inbound tunnel-mode SA installed by Ze's `vppBackend` receives and
decrypts BOTH bare ESP (IP protocol 50) and RFC 3948 UDP-4500 encapsulated ESP
(IP protocol 17, destination port 4500, both non-zero and zero UDP checksums,
and NAT-mapped source ports) with verified per-SA decryption counters, shared
anti-replay enforcement across wire forms, and coexistence with UDP 4500 IKE
traffic, for BOTH engine inbound SA configurations (`UDPEncap: false` and
`UDPEncap: true`); and replace the withdrawn unverified comment in `vpp.go` and
the architecture docs with the verified source reading and live measurement.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide boundaries, `ze`/`le` separation, and `ze_vpp` compile-tag discipline
  → Constraint: shipped `ze` never links `internal/le`, and `internal/le` reaches Ze's VPP dataplane only by executing the compiled `ze_vpp && integration` test binary inside the VPP container
- [ ] `internal/component/ike/README.md` and `docs/architecture/ike/README.md` - IKE component boundary and `ze_vpp` gating on `internal/component/ike/dataplane`
  → Constraint: `internal/component/ike/dataplane` remains ungated outside `ze_ike`; VPP code stays behind `//go:build ze_vpp`
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - "Both ESP forms on one inbound state", "Facts", and "Decisions"
  → Decision: `installChildDataplane` sets `SAParams.AcceptBothESPForms = true` on every inbound Child SA, with `UDPEncap = false` when no NAT and port 500, and `UDPEncap = true` (`UDPEncapSPort`, `UDPEncapDPort`) when NAT detected or port floated to 4500; VPP must prove both configurations
  → Constraint: `vppUnsupportedSA` already refuses `Mode != ModeTunnel`; transport-mode VPP decryption reads fixed `irt->udp_sz` in `esp_decrypt_post_crypto` (`esp_decrypt.c`) and stays refused
- [ ] `internal/le/README.md`, `docs/architecture/le-tooling.md`, and `internal/test/README.md` - `le` deployment harness and `internal/test/vppcleartext` shared probe definitions
  → Constraint: shared SA/SPD constants live once in `internal/test/vppcleartext` so `TestVPPRealCleartextProbe` and `vppevidencecleartext.go` cannot drift
- [ ] `docs/architecture/testing/interop.md` - "Real VPP IPsec, cleartext, and AC-10 inbound proof (`ipsec`)" and "Design decisions"
  → Decision: the real-VPP `ipsec` scenario runs `TestVPPRealCleartextProbe` on `pg1` bound through `SetPolicyInterface` (`IfIndex: 0`) and injects frames via VPP's packet generator, reading `show trace` and `show errors`
  → Constraint: every packet-generator stream name must be unique and at most 16 characters (`vppPGStreamNameMax`) so `show packet-generator` does not truncate it

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc7296.md` - rows `RFC7296-2.23-10` and `RFC7296-2.23-11`
  → Constraint: when NAT-T is supported, all devices MUST receive and process both UDP-encapsulated ESP and bare ESP at any time on one inbound SA, and MUST process UDP-encapsulated ESP even when no NAT was detected
- [ ] `standards/rfc/short/rfc3948.md` - Sections 2.1, 2.2, 2.3 (UDP-encapsulated ESP, non-ESP marker, NAT keepalive, zero vs non-zero UDP checksum)
  → Constraint: RFC 3948 Section 2.1 states receivers MUST NOT depend on a zero IPv4 UDP checksum; both non-zero and zero UDP checksums must decrypt on the inbound SA

### Upstream VPP v26.06 Source Verification (A-6)
- [ ] FD.io VPP v26.06 (`c3200b88dc46bd380f00a49ca3392a102cc1980b`) + Ze patches `0106` and `0109`: `src/vnet/ipsec/ipsec_input.c`, `src/vnet/ipsec/esp_decrypt.c`, `src/vnet/ipsec/ipsec_sa.c`, `src/vnet/ipsec/ipsec_format.c`, `src/vnet/ipsec/ipsec_sa.h`
  → Constraint: in `ipsec4_input_node` (and `ipsec6_input_node`) with patch `0109`, bare ESP (`proto 50`) sets `esp0 = ip0 + l3_len` and UDP-4500 ESP (`proto 17`, `dst_port == 4500`, non-zero SPI) classifies `IPSEC_INPUT_UDP_ESP` and sets `esp0 = udp0 + 8`. Both call `ipsec_esp_packet_process`, match `IPSEC_SPD_POLICY_IP4_INBOUND_PROTECT` by `(spi, da, sa)` without checking `IPSEC_SA_FLAG_UDP_ENCAP` or `is_udp`, and call `vlib_buffer_advance(b[0], (u8 *) esp0 - (u8 *) ip0)` so `esp4-decrypt` always starts at `esp0`. In tunnel mode (`!irt->is_transport`), `esp_decrypt_post_crypto` never reads `irt->udp_sz` (unlike transport mode in `esp_decrypt_post_crypto`). `format_ipsec_sa` (`ipsec_format.c`) prints `inbound seq %lu`, `tx/rx:[packets:%Ld bytes:%Ld]`, and `SA replayed packet:[packets:%Ld]` (from `foreach_ipsec_sa_err` in `ipsec_sa.h`) for `show ipsec sa <index>`.

### Related Specs
- [ ] `plan/post-release/features/spec-ipsec-esp-dual-form-receive.md` - parent: AC-5's origin, 2026-09-05 "MEASURE IT" owner ruling
  → Constraint: a refusal does not substitute for live measurement; A-6 must be resolved by real same-SA decryption counters on real VPP
- [ ] `spec-ipsec-vpp-policy-interface` (closed `e24a067fea`) - prerequisite: named WAN SPD binding (`SetPolicyInterface`), `IfIndex: 0` policies, patches `0106` and `0109`
  → Constraint: all real-VPP probes bind via named WAN interface (`ZE_VPP_IPSEC_INTERFACE`) and install policies with `IfIndex: 0`

**Key insights:**
- The August 2026 source reading was withdrawn because it cited `ipsec_tun_in.c` (tunnel-protect mode), which Ze's policy-mode VPP backend does not use.
- Reading VPP v26.06 policy-mode `ipsec_input.c` (with patch `0109`) + `esp_decrypt.c` shows policy-mode tunnel-mode SAs are encapsulation-agnostic on receive: `ipsec_esp_packet_process` matches `(spi, da, sa)` and advances past outer IP + optional 8-byte UDP-4500 header before `esp4-decrypt`, and tunnel-mode `esp_decrypt_post_crypto` never reads `irt->udp_sz`.
- `show ipsec sa <index>` prints per-SA `tx/rx:[packets:N bytes:B]`, `inbound seq S`, and `SA replayed packet:[packets:R]`, giving a direct, non-vacuous VPP-side oracle proving BOTH wire forms decrypted through the EXACT SAME inbound SA and share one anti-replay window.
- Because `child.go` sets `AcceptBothESPForms: true` on BOTH `UDPEncap: false` (no NAT, port 500) and `UDPEncap: true` (NAT or port-4500 float) inbound SAs, and `ipsec_sa_add_and_lock` (`ipsec_sa.c`) registers UDP port 4500 via `ipsec_register_udp_port` when `IPSEC_SA_FLAG_UDP_ENCAP` is set on an inbound SA, the live proof must verify BOTH SA variants and confirm UDP-4500 IKE/keepalive packets still pass `ipsec4-input-feature` when an `IPSEC_SA_FLAG_UDP_ENCAP` inbound SA is present.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-27)
- [ ] `internal/test/vppcleartext/vppcleartext.go` - declares one inbound tunnel-mode SA (`SPI = 0x45450001`, `TunnelRemote = 100.64.46.1`, `Host = 100.64.45.1`, AES-256-GCM key/salt) and the cleartext/AC-10 probe prefixes
- [ ] `internal/component/ike/dataplane/dataplane.go` - defines `SAParams.AcceptBothESPForms`, `SAParams.UDPEncap`, `SPParams`, and `ErrNotSupported`
- [ ] `internal/component/ike/dataplane/vpp.go` - `InstallSA` passes `AcceptBothESPForms` through with a withdrawn comment stating dual-form reception on VPP is unverified; `vppUnsupportedSA` refuses non-tunnel modes (`Mode != ModeTunnel`)
- [ ] `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go` - `TestVPPRealCleartextProbe` resolves `ZE_VPP_IPSEC_INTERFACE` via `SetPolicyInterface` and installs one inbound tunnel-mode SA (`UDPEncap: false`, `AcceptBothESPForms` unset) and its PROTECT policy with `IfIndex: 0`
- [ ] `internal/le/test/deployment/vppevidencerun.go` - `(*VPP).runIPsec` runs `TestVPPRealDataplaneInstalls` and then calls `v.runCleartextProbe`
- [ ] `internal/le/test/deployment/vppevidencecleartext.go` - `runCleartextProbe` sends 14 frames including ONE bare-ESP decrypted frame (`probe-esp-decrypted`, seq=1) via `decryptedProbePacket`; sends no UDP-4500 encrypted ESP frame against an installed SA, never checks per-SA `show ipsec sa <index>` packet/seq/replay counters, and tests no `UDPEncap: true` inbound SA
- [ ] `internal/le/test/deployment/vppevidencecleartext_test.go` and `vppevidencecleartext_proof_test.go` - unit tests for `vppErrorCount`, `traceFate`, `cleartextProbePacket`, `judgeCleartextFrame`, `decryptedProbePacket`, and stream name lengths

**Behavior to preserve:**
- All existing 14 `vppevidencecleartext.go` frames (cleartext PROTECT/DISCARD/BYPASS, AC-9 reversed ESP, AC-10 SA-less ESP/AH/UDP-4500/IKE/transit priority-tie checks) and all `TestVPPRealDataplaneInstalls` checks in `runIPsec`.
- The red discrimination property on upstream `ligato/vpp-base:26.06-release`.
- All XFRM dual-form reception behavior and tests owned by `plan/post-release/features/spec-ipsec-esp-dual-form-receive.md`.
- `vppUnsupportedSA` refusing transport mode (`Mode != ModeTunnel`), explicit `Sel`, `Scope`, `IfID != 0`, and `ICMPErrorCheck`.

**Behavior to change:**
- `internal/test/vppcleartext`: add constants for a second inbound tunnel-mode SA configured with `UDPEncap: true` (`UDPEncapSPI`, `UDPEncapProtect`, `UDPEncapTunnelRemote`).
- `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go`: set `AcceptBothESPForms: true` on the primary inbound SA (`UDPEncap: false`) and install the second inbound SA (`AcceptBothESPForms: true`, `UDPEncap: true`, `UDPEncapSPort: 4500`, `UDPEncapDPort: 4500`) plus its inbound PROTECT policy (`IfIndex: 0`).
- `internal/component/ike/dataplane/vpp.go`: replace the withdrawn unverified comment on `SAParams.AcceptBothESPForms` with the verified VPP v26.06 source mechanism (`ipsec_input.c` + `esp_decrypt.c`), live proof citation, and explicit note that dual-form reception holds for tunnel mode while transport mode remains refused by `vppUnsupportedSA`.
- `internal/le/test/deployment/vppevidencecleartext.go`: extend the real-VPP probe with bare + UDP-4500 (non-zero checksum NAT-mapped source port + zero checksum RFC 3948) decryption on SA #1 (`UDPEncap: false`), cross-form anti-replay rejection on SA #1, UDP-4500 + bare decryption on SA #2 (`UDPEncap: true`), and explicit per-SA `show ipsec sa <index>` counter (`tx/rx:[packets:N]`, `inbound seq S`, `SA replayed packet:[packets:R]`) assertions before and after each frame.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Real-VPP IPsec cleartext & decrypt probe | `internal/le/test/deployment/vppevidencecleartext.go` (`runCleartextProbe`, `traceCleartextFrame`, `decryptedProbePacket`, `judgeCleartextFrame`) | Installs one inbound SA on named `pg1` and injects 14 pcap frames through VPP's packet generator, asserting `show trace` fate and `show errors` counts | Extends: adds UDP-4500 encrypted ESP builder, sequence/SPI parameterization, SA #2 (`UDPEncap: true`), cross-form replay frame, and `show ipsec sa <index>` per-SA packet/seq/replay counter assertions |
| Shared VPP cleartext probe constants | `internal/test/vppcleartext/vppcleartext.go` (`SPI`, `Host`, `TunnelRemote`, `Protect`, `Key`) | Single source of truth shared by `TestVPPRealCleartextProbe` and `vppevidencecleartext.go` | Extends: adds SA #2 constants (`UDPEncapSPI`, `UDPEncapTunnelRemote`, `UDPEncapProtect`) in the same package |
| Real-VPP cleartext GoVPP installer | `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go` (`TestVPPRealCleartextProbe`) | Resolves named `pg1` via `SetPolicyInterface` and installs SA #1 + inbound SPD entries with `IfIndex: 0` | Extends: sets `AcceptBothESPForms: true` on SA #1 and installs SA #2 (`UDPEncap: true`, `AcceptBothESPForms: true`) + its PROTECT policy with `IfIndex: 0` |
| VPP SA installation and mode guard | `internal/component/ike/dataplane/vpp.go` (`vppBackend.InstallSA`, `vppUnsupportedSA`, `vppSAFlags`) | Installs tunnel-mode SAs with optional `IPSEC_API_SAD_FLAG_UDP_ENCAP`, refuses transport mode, carries withdrawn comment on `AcceptBothESPForms` | Extends: replaces the withdrawn `AcceptBothESPForms` comment with the verified VPP v26.06 policy-mode tunnel measurement and transport-mode guard note; no new capability refusal needed because VPP v26.06 tunnel mode natively decrypts both forms |
| XFRM dual-form receive path | `internal/component/ike/dataplane/espform_linux.go` (`espFormReceiver`), `plan/post-release/features/spec-ipsec-esp-dual-form-receive.md` | Re-presents bare ESP via TCX / `ze-espform` TUN for Linux XFRM's one-form-per-state limit | Does not apply: VPP v26.06 policy-mode tunnel SAs decrypt both forms natively inside `ipsec4-input-feature` -> `esp4-decrypt`; XFRM remains owned by the parent spec |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | system door; `internal/le/test/deployment`, `internal/component/ike/dataplane` | "Shipped `ze` never links `internal/le` or `internal/test/fixture/...`." | agrees | Product package `internal/component/ike/dataplane` imports only `internal/test/vppcleartext` in its `_test.go` integration test and never imports `internal/le`; `internal/le/test/deployment` runs the compiled test binary inside Docker. |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` and source anchors on `internal/le/test/deployment/vppevidencerun.go`, `vppevidencecleartext.go` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Extending `runCleartextProbe` inside `runIPsec` adds no unrelated kernel capability check to VPP or any other Docker interop suite. |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` and source anchors on `internal/le/test/deployment/vppevidencerun.go`, `vppevidencecleartext.go` | "End the historical 4.2 api-flow comparison when the first route has been added back" | agrees | ExaBGP 4.2 historical comparison is untouched by this VPP IPsec deployment proof. |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` and source anchors on `internal/le/test/deployment/vppevidencerun.go`, `vppevidencecleartext.go` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Historical VPN helper startup race is untouched by this VPP IPsec deployment proof. |
| `docs/architecture/testing/interop.md` | Real VPP IPsec, cleartext, and AC-10 inbound proof (`ipsec`) | `// Design:` on `vppevidencecleartext.go`, `vppevidencerun.go` | "The `ipsec` scenario then runs the inbound packet proof on `pg1`" | agrees | The dual-form measurement extends `runCleartextProbe` on `pg1` and updates this section's proof table in the same change. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "Publish development documentation under `release/master/`" | agrees | No website publication build or release path is changed. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "Use the feature catalogue for discovery, a primary operator guide for instructions" | agrees | No feature catalogue card or operator guide is duplicated. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "Validate rendered examples using the checkout's daemon and the CLI parser" | agrees | No rendered website configuration example is modified. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Codex CLI hook adapter is untouched. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | `internal/le/test/deployment` does not import `internal/component/ike/dataplane`; it executes the compiled `ze_vpp && integration` test binary in the container. |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/README.md` primary design doc | "`le` hands the building of an appliance image to `ze-host`." | agrees | Appliance image building is untouched. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Both ESP forms on one inbound state | `// Design:` on `internal/component/ike/dataplane/vpp.go` | "`installChildDataplane` sets `SAParams.AcceptBothESPForms` on every inbound Child SA state." | agrees | Both probe SAs set `AcceptBothESPForms: true` (one with `UDPEncap: false` and one with `UDPEncap: true`), matching both inbound configurations `installChildDataplane` produces, and this page gains the verified VPP v26.06 Fact row and VPP dual-form note. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `// Design:` on `internal/component/ike/dataplane/vpp.go` | "In VPP v26.06, `ipsec_input_policy_match` matches inbound tunnel-mode PROTECT entries by `(spi, da, sa)` in `ip4_inbound_tun_protect_policies` (each referencing one `sa_id`), `ipsec_spd_entry_add_del_v2` matches an SPD entry by its entire struct content rather than upserting by selector, and `ipsec_sad_entry_del` can return `retval == 0` while an SPD entry still references the SA." | agrees | Confirms inbound tunnel-mode PROTECT lookup keys only on `(spi, da, sa)` and not wire encapsulation form, so both bare ESP and UDP-4500 ESP reach the same `sa_id`. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `// Design:` on `internal/component/ike/dataplane/vpp.go` | "In VPP v26.06, `ipsec_set_interface_spd` stores one `spd_index` per `sw_if_index` in `im->spd_index_by_sw_if_index` (so one SPD may bind to multiple interfaces), refuses an add on an interface that already holds an SPD with `VNET_API_ERROR_SYSCALL_ERROR_2`, and enables `ipsec4/6-output-feature` on `ip4/6-output` (egress interface) and `ipsec4/6-input-feature` on `ip4/6-unicast` (receiving interface)." | agrees | Confirms `ipsec4-input-feature` runs on `ip4-unicast` before `ip4-lookup`/`udp-local`, so inbound UDP-4500 ESP and IKE bypass run before `ipsec_register_udp_port`'s `udp-local` registration. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `// Design:` on `internal/component/ike/dataplane/vpp.go` | "In VPP v26.06 policy-mode SPD (`ipsec4_input_node` / `ipsec6_input_node` with Ze patch `0109`), both bare ESP (`proto 50`, `esp0 = ip0 + l3_len`) and UDP-4500 ESP (`proto 17`, `dst_port == 4500`, non-zero SPI, `esp0 = udp0 + 8`) enter `ipsec_esp_packet_process`, match `IPSEC_SPD_POLICY_IP4_INBOUND_PROTECT` (or IPv6) by `(spi, da, sa)` without checking `IPSEC_SA_FLAG_UDP_ENCAP` or `is_udp`, and call `vlib_buffer_advance(b[0], (u8 *) esp0 - (u8 *) ip0)` before `esp4-decrypt`/`esp6-decrypt`; in `esp_decrypt_post_crypto`, tunnel mode (`!irt->is_transport`) never reads `irt->udp_sz` (whereas transport mode reads fixed `irt->udp_sz`); `ipsec_sa_add_and_lock` registers UDP port 4500 in `udp-local` (after `ip4-lookup`) when `IPSEC_SA_FLAG_UDP_ENCAP` is set on an inbound SA; and `format_ipsec_sa` prints `tx/rx:[packets:%Ld bytes:%Ld]`, `inbound seq %lu`, and `SA replayed packet:[packets:%Ld]` (`foreach_ipsec_sa_err`) for `show ipsec sa <index>`." | agrees | Directly grounds A-6, A-8, A-9, tunnel-mode dual-form decryption, transport-mode refusal retention, and the `show ipsec sa <index>` counter parser; Phase 3 updates the fact's status row with the live real-VPP run output. |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | source anchors on `internal/component/ike/dataplane/espform_firewall_linux.go`, `espform_state.go` | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now" | agrees | This spec keeps `ike` in-process only and adds no separate-process engine entrypoint. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No mixed kernel/VPP config validation changes; VPP IPsec remains behind the private test override. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Startup/commit/reload/validate mismatch verdict logic is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | VPP firewall verifier and `ze:backend` annotations are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | No new data-plane selector or `ze:backend` value is added. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP export policy is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | BGP policy statements are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | BGP built-in chain steps are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | BGP export-chain folding is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | BGP next-hop address handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | BGP trailing `next-hop:auto` is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps" | agrees | Implied filter-chain display is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Daemon startup resilience is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Startup mismatch reporting is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Essential-service boot handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Plugin mandatory declarations are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Boot failure handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Existing plugin failure handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | BGP reactor locking is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | BGP reactor session writes are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | BGP peer validation is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP reload retry is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Firewall schema is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | MPLS/sysrib routing is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Authorization profiles are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | BGP prefix-lists are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | BGP router-id handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | Startup policy-route rescue is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` on `internal/le/test/deployment/actions.go`, `register.go` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Startup config rescue is untouched. |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | Protocol contract (`RFC7296-2.23-10`) | "[RFC7296-2.23-10] [MUST] If Network Address Translation Traversal (NAT-T) is supported (that is, if NAT_DETECTION_*_IP payloads were exchanged during IKE_SA_INIT), all devices MUST be able to receive and process both UDP-encapsulated ESP and non-UDP-encapsulated ESP packets at any time. (§2.23)" | agrees | Proved on real VPP v26.06 for both inbound SA variants (`UDPEncap: false` and `UDPEncap: true`), with bare ESP and UDP-4500 ESP decrypting through the same SA and sharing one anti-replay window. |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | Protocol contract (`RFC7296-2.23-11`) | "[RFC7296-2.23-11] [MUST] Implementations MUST process received UDP-encapsulated ESP packets even when no NAT was detected (§2.23)" | agrees | Proved on real VPP v26.06 by SA #1 (`UDPEncap: false`, no NAT) decrypting both non-zero-checksum and zero-checksum UDP-4500 ESP frames on the same SA that decrypted bare ESP. |
| `standards/rfc/short/rfc3948.md` | Compliance Checklist | Protocol contract (`RFC3948-2.1-4`) | "[RFC3948-2.1-4] [MUST NOT] receivers MUST NOT depend on the UDP checksum being a zero value (S2.1)" | agrees | Proved on real VPP v26.06 by injecting both a non-zero UDP checksum frame (seq=2) and a zero UDP checksum frame (seq=3) on SA #1 and asserting both decrypt and deliver. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le test deployment vpp scenario ipsec` -> `(*VPP).runIPsec` (`internal/le/test/deployment/vppevidencerun.go`) -> `(*VPP).runCleartextProbe` (`vppevidencecleartext.go`).

### Transformation Path
1. `runCleartextProbe` creates `pg1` (`100.64.45.1/24`) in the running patched VPP v26.06 container (`ze-vpp-deployment`, carrying patches `0106` and `0109`).
2. `runCleartextProbe` executes the compiled `ze_vpp && integration` test binary `TestVPPRealCleartextProbe` with `ZE_VPP_IPSEC_INTERFACE=pg1`.
3. `TestVPPRealCleartextProbe` resolves `pg1` via live `iface.ResolveVPPIndex` in `SetPolicyInterface`, binds Ze's SPD to `pg1`, and installs two inbound tunnel-mode AES-256-GCM SAs (`SPI = 0x45450001` with `UDPEncap: false, AcceptBothESPForms: true`; `SPI = 0x45450002` with `UDPEncap: true, UDPEncapSPort: 4500, UDPEncapDPort: 4500, AcceptBothESPForms: true`) plus their `IfIndex: 0` inbound PROTECT policies and the existing cleartext/AC-10 entries.
4. `runCleartextProbe` resolves each SA's VPP runtime index from `show ipsec sa`, snapshots per-SA `tx/rx:[packets:N]`, `inbound seq S`, and `SA replayed packet:[packets:R]` via `show ipsec sa <index>`, builds real AES-256-GCM bare ESP and RFC 3948 UDP-4500 ESP frames into `.pcap` files, and injects each frame into `pg1` via VPP's `packet-generator`.
5. Inside VPP, `ethernet-input` -> `ip4-input` -> `ipsec4-input-feature` classifies bare ESP (`proto 50`) and UDP-4500 ESP (`proto 17`, `dst_port 4500`, non-zero SPI), matches the inbound PROTECT entry by `(spi, da, sa)`, advances the buffer to `esp0`, hands the packet to `esp4-decrypt` (updating the shared anti-replay window and `ipsec_sa_counters`), marks the decrypted inner IPv4 packet with `VNET_BUFFER_F_IPSEC_DECRYPTED`, and re-injects it through `ip4-input-no-checksum` -> `ipsec4-input-feature` -> `ip4-lookup` -> `ip4-local`.
6. After each frame, `runCleartextProbe` reads `show trace`, `show errors`, and `show ipsec sa <index>` and fails unless the fate, `ipsec4-input-feature` rule counts, and per-SA packet/seq/replay counter deltas match the owed values.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `internal/le/test/deployment` -> `TestVPPRealCleartextProbe` | Container exec with env vars `ZE_VPP_IPSEC_API_SOCKET`, `ZE_VPP_IPSEC_INTERFACE`; stdout `ze-vpp-cleartext:` lines | Yes |
| `vppBackend` -> VPP v26.06 daemon | GoVPP binary API over `/run/vpp/api.sock` (`IpsecSadEntryAddDelV3`, `IpsecSpdEntryAddDelV2`, `IpsecInterfaceAddDelSpd`) | Yes |
| `runCleartextProbe` -> VPP v26.06 daemon | `.pcap` mounted at `/work`, `vppctl packet-generator`, `show trace`, `show errors`, `show ipsec sa <index>` | Yes |

### Changed-Wire Census

No product wire format, IPC message, RPC schema, config schema, or GoVPP binary API message changes. This spec extends only the real-VPP deployment proof harness and updates documentation/comments in `vpp.go`.

**Search evidence:** Searched `internal/test/vppcleartext/`, `internal/le/test/deployment/vppevidencecleartext*.go`, and `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go` for `vppcleartext.ReportPrefix`, `ze-vpp-cleartext:`, `vppcleartext.SPI`, and `TestVPPRealCleartextProbe`. Positive control: `vppcleartext.ReportPrefix` is written only by `TestVPPRealCleartextProbe` (`vpp_real_cleartext_integration_test.go`) and read only by `parseCleartextProbe` and `parseCleartextSwIfIndex` (`vppevidencecleartext.go`); neither key changes format. No shell, Python, or external-language carrier reads `ze-vpp-cleartext:` or `vppcleartext` constants.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `ze-vpp-cleartext:` stdout report (`spd-id`, `sw-if-index`) | writer | `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go` (`TestVPPRealCleartextProbe`) | `fmt.Printf` using `vppcleartext.ReportPrefix` for `spd-id=` and `sw-if-index=` | Preserve unchanged; SA runtime indices are resolved directly from VPP `show ipsec sa` by SPI |
| `ze-vpp-cleartext:` stdout report (`spd-id`, `sw-if-index`) | reader | `internal/le/test/deployment/vppevidencecleartext.go` (`parseCleartextProbe`, `parseCleartextSwIfIndex`) | Scans `vppcleartext.ReportPrefix` lines; unit-tested in `vppevidencecleartext_test.go` | Preserve unchanged |

### Integration Points
- `(*VPP).runIPsec` (`internal/le/test/deployment/vppevidencerun.go`) calls `(*VPP).runCleartextProbe` (`vppevidencecleartext.go`), which is dispatched by `scenarioRuns` (`vppevidence.go`).
- `TestVPPRealCleartextProbe` (`internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go`) shares SA/prefix constants from `internal/test/vppcleartext`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Both SAs and PROTECT policies are installed through `vppBackend.InstallSA` / `InstallPolicy` (`IfIndex: 0`) on a WAN interface resolved through `SetPolicyInterface` (`iface.ResolveVPPIndex`), and frames enter VPP on `pg1` through `ethernet-input` -> `ip4-input` -> `ipsec4-input-feature` -> `esp4-decrypt`. |
| No unintended coupling (components stay isolated) | Yes | `internal/le/test/deployment` never imports `internal/component/ike/dataplane`; both share only the leaf constants package `internal/test/vppcleartext`. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `runCleartextProbe` and `decryptedProbePacket` in `vppevidencecleartext.go` instead of creating a parallel VPP container or scenario. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Test-only pcap frame builders use fixed stack arrays (`[vppDecryptedUDPFrameLen]byte`); no product hot path changes. |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new command, plugin, or core switch case is added; runs inside the existing registered `ipsec` scenario of `scenarioRuns`. |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/le/test/deployment/vppevidence*.go` for `VPPScenarioIPsec` and `vppCleartextProbeFrames`; no new scenario name is introduced, so `scenarioRuns`, CLI help, and completion stay unchanged. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|------------|---------------------------------|----------|--------------|--------|
| A-6 | VPP v26.06 policy-mode tunnel-mode inbound SA decrypts both bare ESP and UDP-4500 encapsulated ESP on the exact same SA (for both `UDPEncap: false` and `UDPEncap: true` installs) and enforces one shared anti-replay window | Read VPP v26.06 `c3200b88dc` `src/vnet/ipsec/ipsec_input.c` (with patch `0109`), `esp_decrypt_post_crypto` (`esp_decrypt.c`), and `ipsec_sa_add_and_lock` (`ipsec_sa.c`) on 2026-12-27 | If either variant fails to decrypt both forms or drops IKE UDP 4500, diagnose VPP trace and either patch VPP or add a named verify-time refusal per AC-5 | Live run of `./le test deployment vpp scenario ipsec` on patched `ze-vpp-deployment` (`Rex Claude`), reading `show trace`, `show errors`, and `show ipsec sa <index>` | unvalidated |
| A-8 | Installing an inbound SA with `IPSEC_API_SAD_FLAG_UDP_ENCAP` (`UDPEncap: true`, `UDPDstPort: 4500`) does not interfere with `ipsec4-input-feature` bypassing UDP-4500 IKE and NAT-T keepalive frames on `pg1` | `ipsec_sa_add_and_lock` (`ipsec_sa.c`) registers UDP 4500 in `udp-local` (after `ip4-lookup`), whereas `ipsec4-input-feature` runs on `ip4-unicast` before `ip4-lookup` | If `ipsec_register_udp_port` hijacks IKE packets in `ip4-local` or breaks `probe-ike-udp4500-*`, record exact trace and address in `vpp.go` or patch | Live run of `probe-ike-udp4500-keepalive` and `probe-ike-udp4500-nonesp` with SA #2 (`UDPEncap: true`) already installed | unvalidated |
| A-9 | VPP v26.06 `show ipsec sa <index>` prints `tx/rx:[packets:N bytes:B]`, `inbound seq S`, and `SA replayed packet:[packets:R]` matching `format_ipsec_sa` (`src/vnet/ipsec/ipsec_format.c`) | Read `format_ipsec_sa` (`ipsec_format.c`) and `foreach_ipsec_sa_err` (`ipsec_sa.h`) at `c3200b88dc` | Parser fails loudly instead of matching; adjust parser to exact live `vppctl` format | Unit tests in `vppevidencecleartext_proof_test.go` + live `vppctl show ipsec sa <index>` output in `./le test deployment vpp scenario ipsec` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Packet-generator stream name exceeds 16 chars and `pgGenerated` never sees count 1 | `TestCleartextProbeStreamNamesFitShowPacketGenerator` fails in unit tests before container run | Extend `TestCleartextProbeStreamNamesFitShowPacketGenerator` to iterate ALL probe frame slices (`vppCleartextProbeFrames`, `vppAC10ProbeFrames`, `vppDualFormProbeFrames`) |
| R-2 | Cross-form replay frame drops in `esp4-decrypt`, so it passes `ipsec4-input-feature` only ONCE (not twice like decrypted frames) and leaves `IPSec decrypted packet` at 0 | Trace shows `ipsec4-input-feature -> esp4-decrypt -> error-drop`; `received() == 1` | Model replay expectation explicitly (`expectReplay: true`, `received() == 1`, `fate: vppTraceFateDropped`, `IPSec policy match == 1`, `IPSec decrypted packet == 0`, and SA replay counter delta `+1`) |
| R-3 | Outer IPv4/UDP lengths or UDP checksum calculation is off on UDP-4500 ESP frames, causing `ip4-input` to drop before `ipsec4-input-feature` | Unit test fails or `ipsec4-input-feature` counts 0 received | Add unit tests verifying outer IPv4 header checksum, UDP length, UDP checksum (both valid non-zero and `0x0000`), and AES-256-GCM AEAD opening of every dual-form frame |
| R-4 | Adding a second inbound SA on `pg1` changes `show ipsec all` or `vppCleartextProbeFrames` expectations | Existing checks in `runCleartextProbe` fail | Give SA #2 its own non-overlapping prefix (`100.64.52.0/24`), tunnel remote (`100.64.52.1`), and SPI (`0x45450002`), and check `show ipsec sa` by explicit SPI |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Only the real-VPP `ipsec` deployment evidence scenario (`./le test deployment vpp scenario ipsec`) and its unit tests; zero production XFRM or operator-selectable behavior changes |
| How is it reverted? | Single commit revert; no config or wire migration |
| Who else touches this path? | `plan/post-release/features/spec-ipsec-dataplane-selector.md` depends on this spec closing; `plan/post-release/features/spec-ipsec-esp-dual-form-receive.md` is the parent spec |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le test deployment vpp scenario ipsec` | → | `(*VPP).runIPsec` -> `(*VPP).runCleartextProbe` -> `TestVPPRealCleartextProbe` + `traceCleartextFrame` + `readVPPSACounters` | `TestVPPEvidenceScenariosIncludeIPsec` (`vppevidence_test.go`) + `TestDualFormProbePacketsAreValidAndDecryptable` (`vppevidencecleartext_proof_test.go`) + live `./le test deployment vpp scenario ipsec` |
| `vppBackend.InstallSA` with `AcceptBothESPForms: true` (`UDPEncap: false` and `UDPEncap: true`) | → | `vppBackend.InstallSA` + VPP `ipsec4-input-feature` / `esp4-decrypt` | `TestVPPRealCleartextProbe` (`vpp_real_cleartext_integration_test.go`) driven by `runCleartextProbe` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Primary inbound tunnel-mode SA (`SPI = 0x45450001`, `AcceptBothESPForms: true`, `UDPEncap: false`) installed on real VPP v26.06 via `vppBackend.InstallSA` + `InstallPolicy` (`IfIndex: 0`) on named WAN `pg1`; send bare ESP (seq=1), UDP-4500 ESP with non-zero UDP checksum and NAT-mapped source port 54321 (seq=2), and UDP-4500 ESP with zero UDP checksum (seq=3) | All three frames match `IPSec policy match = 1` and `IPSec decrypted packet = 1`, reach `ip4-lookup` in `show trace`, and advance THAT SAME SA's `show ipsec sa <index>` counters monotonically (`packets` 0 -> 1 -> 2 -> 3, `inbound seq` 0 -> 1 -> 2 -> 3) | None; every valid frame in either wire form must decrypt on the same SA |
| AC-2 | Cross-form replay on SA #1 (`SPI = 0x45450001`): send UDP-4500 ESP carrying seq=1 after bare ESP seq=1 was already decrypted | `ipsec4-input-feature` matches PROTECT (`IPSec policy match = 1`, `IPSec decrypted packet = 0`), `esp4-decrypt` drops the frame (`error-drop` in `show trace`), and `show ipsec sa <index>` increments `SA replayed packet` by +1 while `inbound seq` stays 3 | None; cross-form replay must never bypass the SA's shared anti-replay window |
| AC-3 | Second inbound tunnel-mode SA (`SPI = 0x45450002`, `AcceptBothESPForms: true`, `UDPEncap: true`, `UDPEncapSPort: 4500`, `UDPEncapDPort: 4500`) installed on the same `pg1` SPD; send UDP-4500 ESP (seq=1) then bare ESP (seq=2), plus existing UDP-4500 IKE keepalive and non-ESP-marker frames | Both ESP frames decrypt and reach `ip4-lookup` on SA #2 (`packets` 0 -> 1 -> 2, `inbound seq` 0 -> 1 -> 2), and UDP-4500 IKE keepalive and IKE frames still pass `ipsec4-input-feature` (`IPSec policy bypass = 1`) | None; both `child.go` inbound SA configurations must decrypt both forms without breaking IKE bypass |
| AC-4 | Unknown-SPI controls (`probe-esp-unmatched`, `probe-esp-udp4500-unmatched`) and upstream VPP image (`ZE_VPP_DOCKER_IMAGE=ligato/vpp-base:26.06-release`) | Unknown-SPI frames drop (`IPSec policy not matched = 1`, `match = 0`, `bypass = 0`) without advancing either SA's counters; upstream image fails the scenario (red discrimination preserved) | None; proves counters and verdicts are non-vacuous |
| AC-5 | Documentation and source comments (`internal/component/ike/dataplane/vpp.go`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/testing/interop.md`) | The withdrawn unverified `AcceptBothESPForms` comment in `vpp.go` is replaced with the verified VPP v26.06 source & live-run citation (noting tunnel-mode support and `vppUnsupportedSA` transport refusal); `ipsec-8-ikev2-child-xfrm.md` carries the verified VPP v26.06 `## Facts` row and VPP dual-form note; `interop.md` documents the new dual-form checks; A-6/A-8/A-9 are resolved with pasted live output | Transport mode stays refused by `vppUnsupportedSA` (VPP transport-mode `esp_decrypt_post_crypto` uses fixed `irt->udp_sz` and is not implemented by `vppBackend`) |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `./le test deployment vpp scenario ipsec` to verify VPP IPsec dual-form ESP reception before exposing the VPP dataplane selector | `./le test deployment vpp` -> `runIPsec` -> `runCleartextProbe` -> `TestVPPRealCleartextProbe` (`SetPolicyInterface`, `InstallSA`, `InstallPolicy`) -> VPP `ipsec4-input-feature` -> `esp4-decrypt` -> `show ipsec sa <index>` | `./le test deployment vpp scenario ipsec` (patched green, upstream red) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseVPPSACountersReadsPacketsSeqAndReplay` (`internal/le/test/deployment/vppevidencecleartext_proof_test.go`) | Parses VPP v26.06 `show ipsec sa <index>` `tx/rx:[packets:N bytes:B]`, `inbound seq S`, and `SA replayed packet:[packets:R]`; rejects missing/malformed lines | |
| `TestDualFormProbePacketsAreValidAndDecryptable` (`internal/le/test/deployment/vppevidencecleartext_proof_test.go`) | Verifies bare ESP, UDP-4500 non-zero-checksum (NAT src port 54321), UDP-4500 zero-checksum, and SA #2 frames have valid IPv4/UDP headers, checksums, SPI, seq, and AES-256-GCM ciphertexts | |
| `TestJudgeDualFormFrameChecksCountersAndReplay` (`internal/le/test/deployment/vppevidencecleartext_proof_test.go`) | Verifies `judgeCleartextFrame` + SA counter delta checker rejects unchanged SA packet counter, wrong seq, missing replay increment, or forwarded replay | |
| `TestCleartextProbeStreamNamesFitShowPacketGenerator` (`internal/le/test/deployment/vppevidencecleartext_test.go`) | Extended across all probe frame slices (`vppCleartextProbeFrames`, `vppAC10ProbeFrames`, `vppDualFormProbeFrames`) for uniqueness and `<= 16` char length | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Packet-generator stream name length | 1-16 chars | 16 | 0 | 17 |
| ESP sequence number | 1-4294967295 | 4294967295 | 0 | N/A (`uint32`) |
| UDP encapsulation checksum (IPv4) | 0 (omitted per RFC 3948 §2.1) or 1-65535 (computed) | 65535 | N/A (`uint16`) | N/A (`uint16`) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-vpp-without-interface-refused` | `test/parse/ipsec-vpp-without-interface-refused.ci` | Existing daemon-path VPP IPsec policy-interface refusal preserved unchanged | |
| `ipsec-sa-installed` | `test/ipsec/ipsec-sa-installed.ci` | Existing daemon-path IPsec SA install preserved unchanged | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ipsec` (`./le test deployment vpp scenario ipsec`) | `internal/le/test/deployment/` | Real patched VPP v26.06 (`ze-vpp-deployment`) + red control on upstream `ligato/vpp-base:26.06-release` | Both bare ESP and UDP-4500 ESP decrypt on the exact same inbound SA (both `UDPEncap: false` and `UDPEncap: true`), share one anti-replay window, and coexist with IKE UDP 4500 | |

## Subsystems changed
- `internal/test/vppcleartext` - declare second inbound tunnel-mode SA constants (`UDPEncapSPI`, `UDPEncapTunnelRemote`, `UDPEncapProtect`) for `UDPEncap: true` dual-form proof
- `internal/component/ike/dataplane` - set `AcceptBothESPForms: true` on SA #1 and install SA #2 (`UDPEncap: true`) in `TestVPPRealCleartextProbe`; replace withdrawn `AcceptBothESPForms` comment in `vpp.go` with verified VPP v26.06 measurement
- `internal/le/test/deployment` - extend `runCleartextProbe` with bare + UDP-4500 (non-zero and zero checksum) same-SA decryption frames, cross-form anti-replay frame, SA #2 (`UDPEncap: true`) frames, per-SA `show ipsec sa <index>` counter assertions, and unit tests

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No config or RPC schema changes |
| YANG validation constraints | No | No YANG leaves added or changed |
| YANG custom validators | No | No YANG validators added or changed |
| CLI commands/flags | No | Uses existing `./le test deployment vpp scenario ipsec` |
| CLI grammar (keyword before value) | N-A | No CLI grammar changes |
| Editor autocomplete | No | No config leaves added |
| Functional test for new RPC/API | No | No new RPC/API |
| Pipe completeness | N-A | No new command output surface |
| Env var registration | No | Reuses existing `ZE_VPP_IPSEC_API_SOCKET` and `ZE_VPP_IPSEC_INTERFACE` |
| Doctor check for runtime dependencies | No | No new runtime dependency added |
| Doctor code per problem class | No | No new refusal, `Warn`/`Error` log line, or report-bus event added |
| Prometheus counters/metrics | No | No new metrics |
| BGP family surface (new SAFI / capability / attribute) | N-A | IPsec VPP validation, not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | VPP IPsec remains unselectable by operators until `spec-ipsec-dataplane-selector` lands; checked `features/ikev2-engine.md` and `features/ipsec-mobike.md` |
| 2 | Config syntax changed? | No | No config syntax changes |
| 3 | CLI command added/changed? | No | No CLI command changes |
| 4 | API/RPC added/changed? | No | No API/RPC changes |
| 5 | Plugin added/changed? | No | No plugin added or changed |
| 6 | Has a user guide page? | No | Operator-facing `docs/guide/ipsec.md` and `docs/guide/vpp.md` are unaffected because VPP IPsec remains unselectable until `spec-ipsec-dataplane-selector` |
| 7 | Wire format changed? | No | No Ze wire encoder/decoder changes |
| 8 | Plugin SDK/protocol changed? | No | No `pkg/` changes |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc3948.md` (`RFC3948-2.1-4` `{gap}` text updated to remove the stale claim that VPP UDP-encapsulated ESP receipt is unverified while preserving the Linux socket gap; `./le rfc update` clean). `RFC7296-2.23-10` and `RFC7296-2.23-11` remain gated on existing XFRM tags and parent spec. |
| 10 | Test infrastructure changed? | No | `docs/functional-tests.md` describes `.ci` suites; real-VPP deployment scenarios are documented in `docs/architecture/testing/interop.md` (row 12) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | VPP IPsec is still behind the private test override; comparison pages remain accurate |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`## Facts` + `## Both ESP forms on one inbound state`) and `docs/architecture/testing/interop.md` (`## Real VPP IPsec, cleartext, and AC-10 inbound proof`) |
| 13 | Route metadata keys added/changed? | No | Not BGP/RIB metadata |
| 14 | Prometheus counters added/changed? | No | No Prometheus counters |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registry changes |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived from `./le doc pages list`: `docs/architecture/testing/interop.md` (updated in Phase 3), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (updated in Phase 3); `website/labs/vpp-dataplane/index.html`, `docs/architecture/traffic/followup-vpp-traffic.md`, `docs/architecture/traffic/fw-7-traffic-vpp.md`, and `docs/guide/vpp.md` anchor unrelated functions (`runIPv4FIB`, `runFirewall`, `runTrafficInterface`, `startEvidenceDaemon`) and remain unaffected |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No config/CLI/API syntax changes |

### Public Pages (BLOCKING when an operator sees the change)

Operators see no change: this spec adds real-VPP packet-plane proof to `./le test deployment vpp scenario ipsec` and updates internal architecture documentation and code comments; production XFRM is unchanged and VPP IPsec remains unselectable until `plan/post-release/features/spec-ipsec-dataplane-selector.md` lands (`no-news` at closure).

## Design presentation

### What changes

This spec completes the real-VPP dual-form ESP reception proof split out of
`spec-ipsec-esp-dual-form-receive.md` (AC-5 / A-6). It extends the existing
`runCleartextProbe` harness inside `./le test deployment vpp scenario ipsec`
and `TestVPPRealCleartextProbe` so that real VPP v26.06 (`ze-vpp-deployment`)
installs both inbound tunnel-mode SA variants Ze's IKE engine produces
(`AcceptBothESPForms: true` with `UDPEncap: false`, and `AcceptBothESPForms:
true` with `UDPEncap: true, UDPEncapSPort: 4500, UDPEncapDPort: 4500`) on
named WAN `pg1` (`IfIndex: 0`), injects real AES-256-GCM bare ESP and RFC 3948
UDP-4500 ESP frames (both non-zero checksum with NAT-mapped source port and
zero checksum), verifies cross-form anti-replay rejection, and asserts per-SA
`show ipsec sa <index>` packet, sequence, and replay counter transitions
alongside `show trace` and `show errors`. It replaces the withdrawn unverified
`AcceptBothESPForms` comment in `vpp.go` and updates
`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` and
`docs/architecture/testing/interop.md` with the verified VPP v26.06 evidence.

### Before and after

1. **Before:** `TestVPPRealCleartextProbe` installs one inbound SA (`UDPEncap: false`, `AcceptBothESPForms` unset) and `runCleartextProbe` injects only one bare-ESP frame (`probe-esp-decrypted`, seq=1) without reading per-SA decryption counters. `vpp.go` carries a withdrawn comment stating dual-form reception on VPP is unverified, blocking `spec-ipsec-dataplane-selector`.
   **After:** `runCleartextProbe` verifies six additional real-VPP dual-form checks across both `UDPEncap: false` and `UDPEncap: true` inbound SAs (bare ESP, UDP-4500 non-zero checksum NAT source port, UDP-4500 zero checksum, cross-form anti-replay drop, and UDP-4500 IKE coexistence), asserting exact `show ipsec sa <index>` `tx/rx:[packets:N]`, `inbound seq S`, and `SA replayed packet:[packets:R]` deltas. `vpp.go` and `ipsec-8-ikev2-child-xfrm.md` cite the verified measurement, clearing the real-VPP ESP prerequisite of `spec-ipsec-dataplane-selector`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Refuse `AcceptBothESPForms` in `vppBackend` at verify/install time | Directly contradicts the 2026-09-05 owner ruling ("MEASURE IT", refusal does not substitute for measurement) and VPP v26.06 policy-mode tunnel source shows VPP natively decrypts both forms on one inbound SA. |
| Build a separate `ipsec-dual-form` VPP deployment scenario with its own container/interface setup | Duplicates `runCleartextProbe` and `TestVPPRealCleartextProbe` (which already bind `pg1` via `SetPolicyInterface` and run AES-256-GCM decrypt probes), violating the Existing Mechanisms rule. |
| Check only `ipsec4-input-feature` `show errors` without reading `show ipsec sa <index>` | `show errors` is a node-global counter and would not prove that BOTH wire forms decrypted on the EXACT SAME inbound SA or updated its single anti-replay window. |

### Documents departed from

none

### Choices for Thomas

none — the 2026-09-05 owner ruling ("MEASURE IT") and VPP v26.06 policy-mode source (`ipsec_input.c` + `esp_decrypt.c`) settle every design choice, and no design document is departed from.

## Implementation Steps

1. **Phase 1: Wiring and shared constants (MANDATORY FIRST)**
   - Tests: `TestParseVPPSACountersReadsPacketsSeqAndReplay`, `TestDualFormProbePacketsAreValidAndDecryptable`, `TestJudgeDualFormFrameChecksCountersAndReplay`, `TestCleartextProbeStreamNamesFitShowPacketGenerator`
   - Subsystems: `internal/test/vppcleartext`, `internal/le/test/deployment`
   - Verify: add SA #2 constants in `internal/test/vppcleartext`, write failing unit tests in `internal/le/test/deployment/vppevidencecleartext_proof_test.go` and `vppevidencecleartext_test.go`, then wire the SA counter parser, dual-form packet builder, and counter/replay judge so unit tests pass
2. **Phase 2: Real-VPP dual-form probe installer and harness**
   - Tests: unit tests in `internal/le/test/deployment/` + `internal/component/ike/dataplane/` + live `./le test deployment vpp scenario ipsec` on `Rex Claude` (both patched green and upstream red discrimination)
   - Subsystems: `internal/component/ike/dataplane`, `internal/le/test/deployment`
   - Verify: update `TestVPPRealCleartextProbe` (`AcceptBothESPForms: true` on SA #1 + SA #2 `UDPEncap: true`), wire `runCleartextProbe` to run all dual-form frames with per-SA `show ipsec sa <index>` assertions, prove live green on patched `ze-vpp-deployment` and red on upstream `ligato/vpp-base:26.06-release`
3. **Phase 3: Verified comments, RFC note, and architecture docs**
   - Tests: `./le rfc update`, `./le doc check all`
   - Subsystems: `internal/component/ike/dataplane`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/testing/interop.md`, `standards/rfc/short/rfc3948.md`
   - Verify: replace the withdrawn `AcceptBothESPForms` comment in `vpp.go`, update the VPP v26.06 `## Facts` row status with live output and add the VPP dual-form note in `ipsec-8-ikev2-child-xfrm.md`, update the `ipsec` proof table in `interop.md`, update `RFC3948-2.1-4`'s `{gap}` note in `standards/rfc/short/rfc3948.md` (keeping the Linux socket gap), and mark A-6/A-8/A-9 `confirmed`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-5 each map to concrete code, unit tests, and live real-VPP output |
| Feature completeness | Both `UDPEncap: false` and `UDPEncap: true` inbound SA variants are installed via `vppBackend` with `IfIndex: 0` and proven on real VPP |
| Correctness | Per-SA `show ipsec sa <index>` `tx/rx:[packets:N]`, `inbound seq S`, and `SA replayed packet:[packets:R]` deltas are asserted per frame (not only global `show errors`) |
| Naming | Every packet-generator stream name is unique and `<= 16` chars (`vppPGStreamNameMax`) |
| Data flow | `internal/le/test/deployment` never imports `internal/component/ike/dataplane`; shared constants live only in `internal/test/vppcleartext` |
| Operator errors and doctor codes | N-A: no operator-facing error path or doctor check is added or changed |
| Rule: `ai/rules/evidence.md` | Every VPP behavior claim in `vpp.go` and `ipsec-8-ikev2-child-xfrm.md` cites both pinned VPP v26.06 source (`c3200b88dc`) and the live `TestVPPRealCleartextProbe` / `runCleartextProbe` measurement |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| SA #2 constants declared once in `internal/test/vppcleartext` | `grep -n "UDPEncapSPI" internal/test/vppcleartext/vppcleartext.go` |
| `TestVPPRealCleartextProbe` installs both `UDPEncap: false` and `UDPEncap: true` inbound SAs with `AcceptBothESPForms: true` | `grep -n "AcceptBothESPForms" internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go` |
| `vppevidencecleartext.go` proves bare ESP, UDP-4500 non-zero/zero checksum ESP, cross-form replay, and per-SA counters | `./le test unit pkg path ./internal/le/test/deployment/` + live `./le test deployment vpp scenario ipsec` |
| Red discrimination preserved on upstream VPP v26.06 | `ZE_VPP_DOCKER_IMAGE=ligato/vpp-base:26.06-release ./le test deployment vpp scenario ipsec` fails |
| Withdrawn `AcceptBothESPForms` comment replaced in `vpp.go` and docs updated | `grep -n "UNVERIFIED" internal/component/ike/dataplane/vpp.go` returns no `AcceptBothESPForms` hit; `./le doc check all` passes |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Anti-replay across wire forms | Cross-form replay (`probe-esp-cross-form-replay`: UDP-4500 seq=1 after bare ESP seq=1) must be dropped by `esp4-decrypt` with `SA replayed packet` incremented and zero inner delivery |
| Input validation on probe packet builders | Fixed-length buffer bounds checks (`len(packet)`) prevent silent truncation or invalid UDP/IPv4 checksums |
| Fail closed on unknown SPIs | Unknown-SPI bare ESP and UDP-4500 ESP drop without touching either installed SA's counters |
| Transport-mode safety | `vppUnsupportedSA` continues refusing `Mode != ModeTunnel`, preventing VPP transport mode's fixed `irt->udp_sz` (`esp_decrypt_post_crypto`) from breaking dual-form reception |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Unit test fails on packet format or counter parse | Fix builder/parser in `vppevidencecleartext.go` |
| Live VPP fails to decrypt either wire form on either SA variant | Inspect live `vppctl show trace` + `show errors` + `show ipsec sa`; diagnose VPP root cause before changing code |
| Live VPP fails IKE UDP 4500 coexistence when `UDPEncap: true` SA is installed | Inspect live `show trace` on `probe-ike-udp4500-*`; diagnose `ipsec_register_udp_port` interaction |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Extend `runCleartextProbe` and `TestVPPRealCleartextProbe` on `pg1` to test both `UDPEncap: false` and `UDPEncap: true` inbound SAs with per-SA `show ipsec sa <index>` counters | Separate deployment scenario; global `show errors` only; verify-time refusal | Reuses existing named-WAN `pg1` probe, directly satisfies the 2026-09-05 "MEASURE IT" ruling, and proves both `child.go` inbound SA shapes decrypt both wire forms through one SA with one shared anti-replay window |

## Known Limitations
- Covers tunnel-mode inbound SAs only, matching what `vppBackend` implements (`vppUnsupportedSA` refuses `Mode != ModeTunnel`); transport-mode VPP support (where `esp_decrypt_post_crypto` assumes fixed `irt->udp_sz`) is out of scope and remains refused.
- Covers IPv4 outer headers on `pg1`, matching the existing real-VPP cleartext/AC-10 proof harness; IPv6 policy-mode input shares `ipsec_input_classify_udp` and `ipsec6_esp_packet_process` (`vlib_buffer_advance` to `esp0`, tunnel-mode `esp_decrypt_post_crypto`).
- Operator-facing backend selection stays owned by `plan/post-release/features/spec-ipsec-dataplane-selector.md`.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 7296 Section 2.23 (`RFC7296-2.23-10`, `RFC7296-2.23-11`) | Receive and process both bare ESP and UDP-4500 encapsulated ESP at any time on one inbound SA, including when no NAT was detected (`UDPEncap: false`) | Inbound SAs installed with `UDPEncap: true` (`IPSEC_API_SAD_FLAG_UDP_ENCAP`) also accept both forms while keeping UDP-4500 IKE bypass intact | `runCleartextProbe` SA #1 (`probe-esp-decrypted`, `probe-esp-udp4500-decrypted`, `probe-esp-udp4500-zero-csum`, `probe-esp-cross-form-replay`) | `runCleartextProbe` SA #2 (`probe-esp-udpencap-udp4500`, `probe-esp-udpencap-bare`, `probe-ike-udp4500-keepalive`, `probe-ike-udp4500-nonesp`) |
| RFC 3948 Section 2.1 (`RFC3948-2.1-4`) | Receivers MUST NOT depend on a zero IPv4 UDP checksum for UDP-encapsulated ESP | Zero UDP checksum (SHOULD transmit) remains accepted | `probe-esp-udp4500-decrypted` (non-zero UDP checksum, NAT source port 54321) | `probe-esp-udp4500-zero-csum` (zero UDP checksum) |

## Decisions and scheduling preserved

The 2026-08-29 withdrawal left AC-5 unresolved. The 2026-09-05 ruling is
MEASURE IT, not a choice between measurement and refusal. The 2026-11-20 ruling
(decision 2) placed this spec in the first release; Thomas reversed that the same
day ("plan/release/fixes/spec-ipsec-vpp-policy-interface.md will be done after
the release"), so it is post-release again. `spec-ipsec-vpp-policy-interface`
closed on 2026-12-27 (`e24a067fea`), clearing this spec's dependency and enabling
execution under Thomas's standing VPP set completion order.

The parent's original Phase 4 refusal-only test proposals and all checklist
references to VPP are governed by that September ruling. No RFC artifact,
verdict, evidence status, or tagged-test authorization is changed by this work.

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
- [ ] Integration Checklist and Documentation Update Checklist complete

### Goal Gates (MUST pass)
- [ ] AC-1..AC-5 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Scoped unit tests (`./le test unit pkg path ./internal/le/test/deployment/`, `./le test unit pkg path ./internal/component/ike/dataplane/`) and live real-VPP run (`./le test deployment vpp scenario ipsec`, patched green + upstream red) pass
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests verified
- [ ] Real-VPP deployment proof passed (patched green, upstream red)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `./le spec review record`
- [ ] **Commit A:** code + tests + docs + edited spec + citers cleared
- [ ] **Commit B:** `remove plan/post-release/features/spec-ipsec-vpp-dual-form-proof.md` only
