# Spec: ipsec-12-esn -- Extended Sequence Numbers (ESN) for ESP Child SAs

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | New ESN configuration, negotiation modes and 64-bit dataplane support remain optional; existing non-ESN response refusal belongs to the closed release-fix sibling. |
| Depends | spec-ipsec-0-umbrella (native IKEv2 engine, XFRM/VPP dataplane); spec-ipsec-esp-selection-refusal (existing receive-path correctness, closed 2026-11-09) |
| Phase | - |
| Updated | 2026-12-27 |
| Design tier | development tier |
| Implementation tier | development tier |

Depends note: `spec-ipsec-0-umbrella` is marked skeleton, but the substance this spec depends on -- the native IKEv2 engine, multi-proposal ESP negotiation, Child SA rekey, XFRM/VPP dataplane, vendored `govpp/binapi/ipsec` + `ipsec_types`, and the strongSwan 6.1.0 interop harness -- is on `main` (`internal/component/ike/{engine,dataplane,crypto,wire,ipsec,cmd}`, `internal/le/interoplab/ipsec`). `spec-ipsec-esp-selection-refusal` closed 2026-11-09 with `acceptedESPESNConsistent` (`internal/component/ike/engine/initiator.go`) and `TestInitiatorParseAgreedESN` (`internal/component/ike/engine/rfc7296_esn_test.go`).

## Release ownership split (2026-10-22)

The complete design and dated amendments are preserved. This table records implementation and proof ownership across the closed release-fix sibling and this spec.

| Original obligation | Owning spec |
|---------------------|-------------|
| AC-6b on the existing non-ESN offer: reject missing, multiple, unknown or unoffered ESN selections before Child SA installation; the outstanding missing-transform refusal and evidence in the August amendment | `spec-ipsec-esp-selection-refusal`, closed 2026-11-09: `acceptedESPESNConsistent` (`internal/component/ike/engine/initiator.go`) requires exactly one ESN transform matching the offered value, proven by `TestInitiatorParseAgreedESN` (`internal/component/ike/engine/rfc7296_esn_test.go`) |
| AC-1..AC-6, AC-7/7b, AC-8/8b, AC-9..AC-11; AC-6b extended to the new `required` and `optional` offers | This spec |
| Existing-selection refusal (`RFC7296-2.7-1`, `RFC7296-3.3.6-3`, `RFC4303-2.2.1-2`) and existing strongSwan scenarios (`esn-extended-only-refused`, `esn-both-offered`) | Landed on `main`; this spec MUST preserve them green while extending to `optional` and `required` |
| New ESN config, negotiated state, emission, responder selection, Child SA rekey, XFRM/VPP ESN flag plumbing, CLI readback, vendorpatch, new strongSwan interop scenarios and documentation | This spec |

The old Failure Routing suggestion to default a malformed response to No-ESN remains superseded by the refusal rule: any missing, duplicate, unknown, or unoffered ESN selection in SAr2 terminates the exchange before Child SA installation.

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file (`plan/post-release/features/spec-ipsec-12-esn.md`)
2. `ai/rules/planning.md`, `ai/rules/rfc-compliance.md`, `ai/rules/config.md`
3. `standards/rfc/short/rfc7296.md` (Sections 2.7, 3.3.2, 3.3.3, 3.3.6) and `standards/rfc/short/rfc4303.md` (Sections 2.2.1, 3.3.3)
4. Source files: `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang`, `internal/component/ike/ipsec/{types,config}.go`, `internal/component/ike/engine/{initiator,esp_answer,responder,responder_eap,auth,fsm,sa,child,create_child,rekey,reconcile}.go`, `internal/component/ike/dataplane/{dataplane,xfrm_linux,vpp,vpp_readback}.go`, `internal/component/ike/cmd/{show_ipsec,show_dataplane}.go`, `vendor/github.com/vishvananda/netlink/xfrm_state_linux.go`, `vendor/go.fd.io/govpp/binapi/ipsec_types/ipsec_types.ba.go`, `internal/le/vendorpatch/netlink_xfrm_patch_test.go`, `internal/le/interoplab/ipsec/checkers.go`

## Task

Add Extended Sequence Number (ESN) support to Ze's native IKEv2/IPsec implementation. ESN (RFC 7296 Transform Type 5; 64-bit anti-replay sequence space per RFC 4303 Section 3.3.3) extends the ESP anti-replay counter from 32 to 64 bits, which is required for high-throughput Child SAs that would otherwise exhaust the 32-bit sequence space and force frequent rekeying.

Deliver four connected surfaces:
1. **Config surface** -- a per-proposal `esn` leaf (`required` | `optional` | `disabled`, default `disabled`) on both `esp-group/proposal` and `ike-group/proposal`, using a shared `typedef esn-mode` with distinct leaf descriptions (required by `./le yang duplicates check`) and vocabulary registration in `TestVocabularyMatchesModel`. Changes to a proposal's `esn` value mark affected peers changed in `IPsecConfig.Changed` as well as in `peerConfigChanged` during live reconciliation.
2. **Negotiation (initial IKE_AUTH, CREATE_CHILD_SA new Child SA, and Child SA rekey)** -- emit and parse the ESN transform (Transform Type 5, value 0 = No Extended Sequence Numbers, value 1 = Extended Sequence Numbers) per configured proposal mode (`disabled` = `[0]`, `required` = `[1]`, `optional` = `[0, 1]`), select an agreed ESN value as responder (preferring ESN when both sides permit both), echo exactly one chosen ESN transform in SAr2 via `espAnswerWire`, and verify as initiator that SAr2 selected exactly one offered ESN value before installing any Child SA.
3. **Dataplane (XFRM + VPP parity)** -- carry negotiated `ESN bool` on `ChildSA` and `dataplane.SAParams`; set `netlink.XfrmState.ESN` on both inbound and outbound Linux XFRM states (lifting the `vishvananda/netlink` outbound zero-replay-window guard via an audited vendor patch `netlink-xfrm-11-state-esn-outbound-zero-window.patch` so Linux 6.10+ `XFRM_SA_DIR_OUT` with `ReplayWindow == 0` installs with `XFRM_STATE_ESN` + `XFRMA_REPLAY_ESN_VAL`), and set `ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN` in `vppSAFlags` on VPP (`IpsecSadEntryAddDelV3`).
4. **Operational readback** -- decode `ESN` in `SAInfo` (XFRM `ListSAs` -> `saInfoFromState` already reads `state.ESN` via `netlink-xfrm-01`; VPP `saInfoFromVPP` decodes `IPSEC_API_SAD_FLAG_USE_ESN`), propagate `ChildESN` on `PeerInfo` (`internal/component/ike/engine/reconcile.go` `PeerSession.Info()`), and display `esn` in `show vpn ipsec` (`internal/component/ike/cmd/show_ipsec.go` `saToMap`) and `show vpn ipsec dataplane sa`.

The `esn` leaf on `ike-group/proposal` is accepted for configuration symmetry and stored on `IKEProposal`, but is inert on the wire: ESN is an ESP/AH-only transform and MUST NOT appear in an IKE SA proposal (RFC 7296 Section 3.3.2).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` -- single platform door: external contracts, YANG/CLI/dataplane boundaries, vendorpatch discipline
- [ ] `internal/component/ike/README.md` -- IKE component ownership, package boundaries, design-doc map
- [ ] `docs/architecture/ike/ipsec-3-data-model.md` -- typed IPsec config model between YANG and engine
  -> Constraint: YANG enums map to typed Go enums with canonical name table, `Parse*`, `String()`, and `TestVocabularyMatchesModel` parity; zero value MUST equal `disabled`.
- [ ] `docs/architecture/ike/ipsec-6-ikev2-crypto.md` -- IKE/ESP transform registry and proposal negotiation
  -> Constraint: `crypto.MandatoryTransformTypesESP` defines ENCR and ESN as mandatory Transform Types for ESP (RFC 7296 Section 3.3.3).
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` -- native IKEv2 state machine above wire and crypto
  -> Constraint: engine is backend-agnostic; ESN travels through `dataplane.SAParams`, never a backend-specific side channel.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` -- XFRM Child SA lifecycle, Linux 6.10+ `XFRM_SA_DIR_OUT` direction attribute and `ReplayWindow == 0` outbound rule
  -> Constraint: inbound SAs install with `ReplayWin: 64` and `SADirIn`; outbound SAs install with `ReplayWin: 0` and `SADirOut`, because Linux 6.10+ rejects nonzero `replay_window` on `XFRM_SA_DIR_OUT`. Both directions MUST carry `XFRM_STATE_ESN` and `XFRMA_REPLAY_ESN_VAL` when ESN is negotiated.
- [ ] `docs/architecture/ike/ipsec-10-cli-diag.md` -- `show vpn ipsec` operational readback
- [ ] `docs/architecture/ike/ipsec-13-rekey-wire.md` -- Child SA rekey and `CREATE_CHILD_SA` wire exchanges
  -> Constraint: Child SA rekey and new-child creation negotiate ESP proposals afresh through `wireESPOffer`, `verifyAcceptedOffer`, `selectNewChildESP`, and `respondChildRekey`, so ESN negotiation and `ChildSA.ESN` propagation MUST cover all three Child SA paths (initial IKE_AUTH, new Child SA, and Child SA rekey).
- [ ] `docs/architecture/ike/ipsec-14-responder.md` -- responder IKE_AUTH and EAP Child SA paths
  -> Constraint: responder EAP calls `selectResponderESP` during `startResponderEAP` and consumes the stashed result later in `buildAuthResponse`, so negotiated `ChildESN` MUST be stored on `SA` alongside `ChildProposalNum` and `childNoneOffered`.
- [ ] `docs/architecture/ike/ipsec-dataplane-inspection.md` -- `show vpn ipsec dataplane sa` readback from XFRM and VPP
- [ ] `docs/architecture/testing/interop.md` -- strongSwan 6.1.0 interop lab architecture and scenario naming
- [ ] `docs/architecture/testing/ci-format.md` -- `.ci` test file format and Tmpfs validation rules
- [ ] `docs/architecture/le-tooling.md` -- vendorpatch series pinning and interop runner rules
- [ ] `docs/architecture/config/yang-config-design.md` -- YANG grouping/typedef reuse and duplicate-definition guard

### RFC Summaries (MUST for protocol work)
- [ ] `standards/rfc/short/rfc7296.md` Sections 2.7, 3.3.2, 3.3.3, 3.3.6 -- Transform Type 5 (ESN)
  -> Constraint: ESN transform IDs: `0` = No Extended Sequence Numbers, `1` = Extended Sequence Numbers. Every AH/ESP proposal MUST contain at least one ESN transform. To offer a choice, include both `0` and `1` in one proposal; the responder MUST select exactly one.
  -> Constraint: ESN transform MUST NOT appear in an IKE SA proposal (`TransformTypeESN` is invalid for Protocol IKE).
  -> Constraint: Initiator MUST check that the accepted offer in SAr2 is consistent with one of its offered proposals (including the ESN transform) and MUST terminate the exchange before Child SA installation if not.
- [ ] `standards/rfc/short/rfc4303.md` Sections 2.2.1, 3.3.3 -- 64-bit Extended Sequence Numbers and anti-replay
  -> Constraint: Only the low-order 32 bits are transmitted on the wire; the high-order 32 bits are maintained locally and covered by the ICV. Both peers MUST agree on ESN use or ICV verification / anti-replay fails on every packet.

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "The command registry and its declared answer shapes, the YANG schema, the JSON format" | agrees | ESN adds an opt-in YANG leaf defaulting to `disabled`, an additive `esn` field on existing `show` DTOs, and zero breaking changes under `pkg/`. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | the dataplane readback fact this design relies on | "In VPP v26.06, `ipsec_sa_v5_dump` (`send_ipsec_sa_v5_details`) walks every SA and emits `entry` (`ipsec_sad_entry_v4`, including `anti_replay_window_size` from `irt->anti_replay_window_size`, whereas `replay_window` on v3/v4/v5 is the 64-bit sliding bitmap `ipsec_sa_anti_replay_get_64b_window(irt)`), encodes `entry.tunnel` only when `IS_TUNNEL` is set, and emits `stat_index` indexing the combined counter vector `/net/ipsec/sa` (`vlib_combined_counter_main_t ipsec_sa_counters`, zeroed per SA on creation); `ipsec_spds_dump` walks every SPD's `spd_id`, and `ipsec_spd_dump` emits every entry of a given `spd_id` across all `ipsec_spd_policy_type_t` buckets when `sa_id == ~0` (`0xffffffff`)." | agrees | VPP readback (`saInfoFromVPP`) reads `entry.Flags` directly from `ipsec_sa_v5_details` to decode `IPSEC_API_SAD_FLAG_USE_ESN` without altering the dump or counter walk. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | the Linux v7.3 outbound XFRM ESN fact this design relies on (A-1) | "On Linux v7.3, `verify_replay` (`net/xfrm/xfrm_user.c`) requires `XFRMA_REPLAY_ESN_VAL` with `p->replay_window == 0` whenever `XFRM_STATE_ESN` is set. For `XFRM_SA_DIR_OUT`, `verify_replay` requires `rs->replay_window == 0`, `rs->bmp_len == 0`, `rs->seq == 0`, and `rs->seq_hi == 0`. `xfrm_init_replay` (`net/xfrm/xfrm_replay.c`) refuses `replay_window == 0` only when `!x->dir \|\| x->dir == XFRM_SA_DIR_IN` and accepts `XFRM_SA_DIR_OUT` with `XFRM_REPLAY_MODE_ESN`." | agrees | Outbound XFRM SAs keep `ReplayWin: 0` on `SADirOut`; `netlink-xfrm-11-state-esn-outbound-zero-window.patch` lifts `vishvananda/netlink`'s zero-window check for `XFRM_SA_DIR_OUT` so `writeReplayEsn(0)` emits the exact 24-byte `XFRMA_REPLAY_ESN_VAL` Linux v7.3 requires. |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | the VPP v26.06 `USE_ESN` fact this design relies on (A-2) | "In VPP v26.06, `ipsec_sa_flags_decode` and `ipsec_sad_flags_encode` (`src/vnet/ipsec/ipsec_types_api.c`) map `IPSEC_API_SAD_FLAG_USE_ESN` (`0x01`) directly to `IPSEC_SA_FLAG_USE_ESN`. `ipsec_sa_add_and_lock` (`src/vnet/ipsec/ipsec_sa.c`) selects `m->esn_alg` when `USE_ESN` is set and does not require `USE_ANTI_REPLAY`. `ipsec_sa_init_runtime` sets `irt->use_esn` on inbound and `ort->cached.use_esn` and `ort->cached.integ_add_seq_hi` on outbound." | agrees | `vppSAFlags` ORs `IPSEC_API_SAD_FLAG_USE_ESN` on both inbound and outbound SAs (with `USE_ANTI_REPLAY` only when `ReplayWin > 0`), and `saInfoFromVPP` decodes `IPSEC_API_SAD_FLAG_USE_ESN` into `SAInfo.ESN`. |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | RFC requirement: direct governing standard (`internal/component/ike/engine`) | "[RFC7296-2.7-1] [MUST] The responder MUST accept a single proposal or reject them all and return an error. The error is given in a notification of type NO_PROPOSAL_CHOSEN. Each IPsec protocol proposal contains one or more transforms. Each transform contains a Transform Type. The accepted cryptographic suite MUST contain exactly one transform of each type included in the proposal. (§2.7)" | agrees | Responder `matchOfferedESP` + `esnNegotiate` selects one compatible proposal or returns `ErrNoProposalChosen`, and `espAnswerWire` echoes exactly one chosen ESN transform (`0` or `1`). |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | RFC requirement: direct governing standard (`internal/component/ike/engine`) | "[RFC7296-3.3.2-1] [MUST] An SA payload proposing the establishment of an SA has the following mandatory and optional Transform Types. A compliant implementation MUST understand all mandatory and optional types for each protocol it supports (though it need not accept proposals with unacceptable suites). A proposal MAY omit the optional types if the only value for them it will accept is NONE. Protocol Mandatory Types Optional Types --------------------------------------------------- IKE ENCR, PRF, INTEG*, D-H (§3.3.3)" | agrees | Transform Type 5 (ESN) is valid for AH and ESP only and never emitted in IKE SA proposals (`wireIKEOffer`, AC-9); ESP proposals carry mandatory ENCR and ESN with RFC 7296 Section 3.3.2 IDs `0` (No ESN) and `1` (ESN), offering `[0]` for `disabled`, `[1]` for `required`, and two ESN transforms `[0, 1]` for `optional`. |
| `standards/rfc/full/rfc7296.txt` | 3.3.2.  Transform Substructure | RFC 7296 Section 3.3.2 Transform Type 5 IDs and two-transform offer semantics (`internal/component/ike/engine`) | "No Extended Sequence Numbers 0 Extended Sequence Numbers 1 Note that an initiator who supports ESNs will usually include two ESN" | agrees | `espProposalWire` / `wireESPOffer` uses Transform Type 5 ID `0` (No ESN) for `disabled`, ID `1` (ESN) alone for `required` (normal sequence numbers unacceptable), and both `0` and `1` in one proposal for `optional`, while `wireIKEOffer` emits zero Transform Type 5 entries (AH and ESP only). |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | RFC requirement: direct governing standard (`internal/component/ike/engine`) | "[RFC7296-3.3.3-1] [MUST] A compliant implementation MUST understand all mandatory and optional types for each protocol it supports (§3.3.3)" | agrees | ESP proposals require ENCR and ESN (`MandatoryTransformTypesESP`); IKE proposals carry zero ESN transforms (`TransformTypeUnderstoodIKE`). |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | RFC requirement: direct governing standard (`internal/component/ike/engine`) | "[RFC7296-3.3.6-3] [MUST] The initiator of an exchange MUST check that the accepted offer is consistent with one of its proposals, and if not MUST terminate the exchange (§3.3.6)" | agrees | Initiator `verifyAcceptedOffer` + `acceptedESPESNConsistent` refuses any SAr2 whose ESN transform is missing, duplicated, unknown, or unoffered across initial IKE_AUTH, new Child SA, and Child SA rekey. |
| `standards/rfc/short/rfc4303.md` | Compliance Checklist | RFC requirement: direct governing standard (`internal/component/ike/dataplane`) | "[RFC4303-2.2.1-1] [SHOULD] To support high-speed IPsec implementations, Extended Sequence Numbers (ESNs) SHOULD be implemented, as an extension to the current, 32-bit sequence number field. (§2.2.1)" | agrees | Implements 64-bit ESN across both Linux XFRM (`XFRM_STATE_ESN` + `XFRMA_REPLAY_ESN_VAL`) and VPP (`IPSEC_API_SAD_FLAG_USE_ESN`) dataplanes. |
| `standards/rfc/short/rfc4303.md` | Compliance Checklist | RFC requirement: direct governing standard (`internal/component/ike/engine`) | "[RFC4303-2.2.1-2] [MUST] Use of an ESN MUST be negotiated by an SA management protocol. (§2.2.1)" | agrees | Dataplane `SAParams.ESN` derives strictly from the negotiated IKEv2 Transform Type 5 value, never from raw local config. |
| `standards/rfc/short/rfc4303.md` | Compliance Checklist | RFC requirement: Section 3.3.3 sequence number / ESN generation (`internal/component/ike/dataplane`) | "[RFC4303-3.3.3-1] [MUST] The sender's counter is initialized to 0 when an SA is established. The sender increments the sequence number (or ESN) counter for this SA and inserts the low-order 32 bits of the value into the Sequence Number field. Thus, the first packet sent using a given SA will contain a sequence number of 1. (§3.3.3)" | agrees | Both Linux XFRM (`XFRMA_REPLAY_ESN_VAL` with `seq=0`, `seq_hi=0`) and VPP (`ipsec_sa_init_runtime` setting `ort->cached.use_esn` and `ort->cached.integ_add_seq_hi`) initialize the 64-bit ESN counter at 0, transmit only the low-order 32 bits, and include the un-transmitted high-order 32 bits in the ICV computation, so both peers must agree on ESN via negotiation and interop tests assert bidirectional packet delivery. |
| `standards/rfc/short/rfc4303.md` | Compliance Checklist | RFC requirement: Section 3.4.3 anti-replay integrity prerequisite (`internal/component/ike/dataplane`) | "[RFC4303-3.4.3-2] [MUST NOT] This service MUST NOT be enabled unless the ESP integrity service also is enabled for the SA, because otherwise the Sequence Number field has not been integrity protected. (§3.4.3)" | agrees | Existing ESP negotiation enforces non-NULL confidentiality or integrity (AEAD or HMAC integrity) on every Child SA, so 64-bit ESN and anti-replay are never enabled on an unprotected ESP SA. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each release." | agrees | No site release path or publication layout is altered by ESN. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Use the feature catalogue for discovery, a primary operator guide for instructions and the feature inventory for evidence." | agrees | ESN updates `features/ipsec-*.md` and `docs/guide/ipsec.md` in line with this split. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | New ESN config examples are validated by `test/parse/ipsec-esn-config.ci` and the checkout's parser. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-14 | "For Codex CLI, use the in-process adapter and verified reads." | agrees | ESN does not touch Codex CLI adapters or check chains. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-26 | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | `internal/le/interoplab/ipsec` runs `ze` in Docker containers and `internal/le/vendorpatch` tests patch text; neither loads Ze component code into `le`. |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-26 | "`le` hands the building of an appliance image to `ze-host`." | agrees | ESN makes no change to appliance image building or `le`'s shared toolbox boundary. |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now" | agrees | ESN runs inside the in-daemon `ike` component and keeps `show vpn ipsec` seeing every installed ESN Child SA. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled and check against it" | agrees | `ze-ipsec-conf.yang` edits participate in normal YANG hash checking and regeneration. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | Only `ze-ipsec-conf.yang` source is edited; no generated YANG cache file is committed. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | ESN adds no CLI keybindings or editor quit behavior. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | `esn` belongs natively to IPsec and lives in `ze-ipsec-conf.yang`, not in another feature's module. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD" | agrees | ESN does not touch BGP or BFD YANG modules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | ESN does not touch BFD client grammar. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | ESN does not touch config editor session adoption. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and origin)." | agrees | ESN does not touch session adoption identity matching. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission, the one typing the same changes needs" | agrees | ESN adds no new permission string. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | ESN does not touch cross-user or cross-origin session handling. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first: `show sessions`" | agrees | ESN does not touch config editor session verbs. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | ESN does not touch service allow/deny source lists. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | ESN does not touch WireGuard configuration or firewall merging. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | ESN adds no address list or prefix-matching leaf. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | ESN does not touch address-group commit validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | ESN enum uses `disabled`, `optional`, `required` and does not touch address lists. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted" | agrees | ESN does not touch firewall or service address lists. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | ESN does not touch address-group blocking rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | ESN introduces no `@name` definition or registry. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form of its entries" | agrees | ESN does not touch `policy address-group` member sources. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members." | agrees | ESN does not touch empty-group list composition. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`" | agrees | ESN does not touch `policy` group schemas. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | ESN does not touch address-family validation on firewall tables. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | ESN does not touch service ACL prefix matching. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access." | agrees | ESN does not touch service ACL tie-breaking. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | ESN does not touch management-access lockout protection. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | ESN does not touch `policy` root startup pruning. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies." | agrees | ESN touches Child SA sequence-number flags only and leaves local SPD bypass/discard policy expansion untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | ESN does not touch `policy address-group` membership sources. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | ESN does not touch `policy address-group` URL fetching. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | ESN does not touch address-group inversion. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | ESN does not touch `invert yes` validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "refuse `invert yes` on `dynamic` address groups at commit, while keeping `invert yes` on `cidr`, `dns`, `url` and `country`." | agrees | ESN does not touch dynamic address-group inversion. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Correlated `(source, destination)` 2-tuples stay separate from unary `address-group`" | agrees | ESN does not touch address-pair groups. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Add `external` as a 6th mutually exclusive firewall-augmented membership source" | agrees | ESN does not touch external address-group sources. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "remove `address-pair-group`, `source-destination-address`, PIPAPO concatenated pair lowering/readback" | agrees | ESN does not touch firewall pair sets or `external` groups. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef" | agrees | `ze-ipsec-conf.yang` factors `typedef esn-mode` once and references it from both `esp-group/proposal/esn` and `ike-group/proposal/esn` with distinct leaf descriptions. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules, and `key-chain` for IS-IS and OSPF key references." | agrees | ESN adds only `esn` on IPsec proposals and does not touch MSS or key-chain leaves. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address of its packets: an IP address, or `auto`" | agrees | ESN preserves mandatory `local-address` on IPsec peers and adds no server endpoint. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on each server, not once for the service" | agrees | ESN does not touch per-server `source-address` rules. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server. It contacts no outside service, a DNS or whois server for example" | agrees | ESN contacts only configured IPsec peers; no built-in external server exists. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule of a server: its `local-address` is an IP address or `auto`" | agrees | All new ESN interop/functional configs and existing validation keep explicit `local-address` (`<ip>` or `auto`) mandatory on initiating IPsec peers. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers (Google, Cloudflare and others)" | agrees | ESN does not touch DNS/whois completion tables. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "outbound `source-address` also accepts `listener` to send from the listener's binding address" | agrees | ESN does not touch `source-address listener` or `source-listener`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path" | agrees | ESN does not touch `policy` startup protection or rescue startup. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged." | agrees | ESN surfaces readback as an additive field inside existing `show vpn ipsec` and `show vpn ipsec dataplane sa`, adding no new command path. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | ESN does not touch BGP EPE or link-state exporter paths. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason" | agrees | ESN adds no engine bus operation or external plugin filter profile. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | ESN does not touch event bus delivery semantics. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | ESN does not alter plugin boot dependency policy. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant" | agrees | ESN does not touch ExaBGP `AS_SET` origination grants. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | ESN implements full XFRM + VPP dataplane parity (`state.ESN` on XFRM and `IPSEC_API_SAD_FLAG_USE_ESN` on VPP), so ESN works on both `kernel` and `vpp` planes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | ESN creates no kernel-only/VPP-only mismatch because both backends implement ESN. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | ESN does not touch VPP firewall annotations or verifiers. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | ESN introduces no new data-plane selector word; it follows existing `kernel` and `vpp` backends. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | ESN does not touch BGP next-hop rewriting. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | ESN does not touch BGP policy chains. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | ESN does not touch BGP engine filter steps. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | ESN does not touch BGP export-chain provenance checks. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | ESN does not touch BGP next-hop addresses. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | ESN does not touch BGP route forwarding. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | ESN does not insert implied filter-chain members. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | ESN adds no startup abort; invalid YANG enum values follow existing config parse/rescue handling. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix." | agrees | ESN supports both `kernel` and `vpp`, creating no backend mismatch at start. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | ESN does not alter essential-service boot rules. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | ESN does not touch plugin mandatory registrations. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | ESN does not touch boot failure management-plane fallback. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | ESN preserves existing plugin failure handling. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | ESN does not touch the BGP reactor or its lock model. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | ESN does not touch BGP reactor commands. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | ESN does not touch BGP peer startup reporting. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Analogously for IPsec, `IPsecConfig.Changed` + `peerConfigChanged` reconcile only peers whose effective ESP/IKE group (including `esn`) changed. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | ESN does not touch firewall terms. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | ESN does not touch MPLS FIB or `sysrib`. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | ESN does not touch authorization profiles. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | ESN does not touch BGP prefix lists. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | ESN does not touch BGP router-id handling. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | ESN does not touch policy routes or startup rescue. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | ESN does not alter startup configuration rescue behavior. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | New strongSwan ESN scenarios inherit only the IPsec interop suite's existing XFRM kernel capabilities. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | ESN does not touch ExaBGP 4.2 api-flow comparison. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | ESN scenarios reuse the existing IPsec interop helper without reintroducing startup races. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry." | agrees | ESN touches only IPsec SA/SP state, not firewall sets. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | ESN does not touch firewall tables or dynamic sets. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | ESN does not touch dynamic set expiry. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "restrict each `dynamic` address group to at most one firewall table, keeping Ze's 1:1 kernel table model." | agrees | ESN does not touch firewall table scoping. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | ESN does not touch firewall reload behavior. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default, including the ones another program owns." | agrees | ESN does not touch `ze init` device discovery. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer" | agrees | ESN does not touch `ze init --confirm` prompts. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | ESN is purely declarative under `vpn ipsec` config and adds no `request interface` mutation command or RPC. |

## Current Behavior (MANDATORY)

**Source files verified on `main` (2026-12-27):**
- [ ] `internal/component/ike/crypto/transform.go` -- `TransformTypeESN` (`TransformType = 5`) already defined.
- [ ] `internal/component/ike/crypto/proposal.go` -- `MandatoryTransformTypesESP` already requires ENCR and ESN; `TransformTypeUnderstoodESP` admits ESN; `TransformTypeUnderstoodIKE` refuses ESN.
- [ ] `internal/component/ike/wire/payload_sa.go` -- `TransformTypeESN` (`uint8 = 5`); `Proposal.Transforms` supports multiple same-type transforms in order.
- [ ] `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` -- `esp-group/proposal` and `ike-group/proposal` have no `esn` leaf and no `typedef esn-mode`.
- [ ] `internal/component/ike/ipsec/types.go` -- `ESPProposal` and `IKEProposal` have no `ESN` field. `ESPGroup.Equal` and `IKEGroup.Equal` use `reflect.DeepEqual`, so adding `ESN ESNMode` is picked up there automatically. **Gap discovered for AC-10:** `IPsecConfig.Changed` currently compares only `oldPeer.Equal(newPeer)` (which checks group names on `SiteToSitePeer`, not the resolved `ESPGroups` / `IKEGroups` contents), whereas `peerConfigChanged` in `internal/component/ike/engine/reconcile.go` already compares resolved groups. `IPsecConfig.Changed` MUST also compare resolved `ESPGroups` and `IKEGroups` for each peer (site-to-site and remote-access) so changing a proposal's `esn` leaf marks every affected peer changed. `SiteToSitePeer` stays under gocritic's 288-byte `hugeParam` threshold (`types_size_test.go`) because `ESN` lives on `ESPProposal` / `IKEProposal`.
- [ ] `internal/component/ike/ipsec/config.go` -- `parseESPProposal` and `parseIKEProposal` read proposal leaves via `t.Get`; no `esn` parsing yet.
- [ ] `internal/component/ike/ipsec/yang_vocabulary_test.go` -- `TestVocabularyMatchesModel` enforces parity between every YANG enum leaf and its Go vocabulary slice; both new `esn` leaves MUST be registered against `esnModeNames`.
- [ ] `internal/component/ike/engine/initiator.go` -- **Multi-proposal ESP negotiation is active on `main`** (superseding the old `Proposals[0]` limitation): `espProposalWire` emits `espESNNotExtended` (`uint16 = 0`) on every proposal built by `wireESPOffer`. `wireIKEOffer` emits zero ESN transforms. `verifyAcceptedOffer` calls `acceptedESPESNConsistent`, which currently accepts only `espESNNotExtended` (`0`) and enforces exactly one ESN transform (landed 2026-11-09 in `spec-ipsec-esp-selection-refusal`); `acceptedOffer` does not yet carry `ESPESN bool`, and `espConfigForAccepted` matches `(enc, integ)` without checking ESN.
- [ ] `internal/component/ike/engine/esp_answer.go` -- `espAnswerWire` builds the responder's single-proposal SAr2 answer for initial IKE_AUTH, new Child SA, and Child SA rekey, hardcoding `espESNNotExtended`. It MUST accept `useESN bool` and emit exactly one ESN transform (`0` or `1`).
- [ ] `internal/component/ike/engine/responder.go` -- `selectResponderESP` -> `matchOfferedESP` -> `espProposalMatches` currently accepts only offers containing `espESNNotExtended` (`0`), refusing ESN-only (`[1]`) offers (landed 2026-08-29 as AC-7b). `buildAuthResponse` calls `espAnswerWire` using `sa.ChildProposalNum` and `sa.childNoneOffered`.
- [ ] `internal/component/ike/engine/responder_eap.go` -- `startResponderEAP` calls `selectResponderESP` on the first EAP IKE_AUTH and stashes the result on `SA` for the final `buildAuthResponse`.
- [ ] `internal/component/ike/engine/fsm.go`, `create_child.go`, `rekey.go` -- all three Child SA flows (`handleAuthResponse`, `applyChildCreateResponse`, `applyChildRekeyResponse`) verify SAr2 via `verifyAcceptedOffer`, while responder new-child (`selectNewChildESP` in `create_child.go`) and responder rekey (`respondChildRekey` in `rekey.go`) select ESP proposals via `matchOfferedESP` and answer via `espAnswerWire`.
- [ ] `internal/component/ike/engine/sa.go` -- `SA` stores `ChildProposalNum`, `ChildInboundSPI`, `ChildOutboundSPI`, `NegotiatedTSi`, `NegotiatedTSr`, `childNoneOffered`; needs `ChildESN bool`.
- [ ] `internal/component/ike/engine/child.go` -- `ChildSA` has no `ESN` field. `installChildDataplane` installs inbound SA with `Dir: dataplane.SADirIn, ReplayWin: 64` and outbound SA with `Dir: dataplane.SADirOut, ReplayWin: 0`, neither carrying `ESN`.
- [ ] `internal/component/ike/dataplane/dataplane.go` -- `SAParams` has no `ESN` field; `SAInfo` carries readback metadata for `ListSAs` and needs `ESN bool`.
- [ ] `internal/component/ike/dataplane/xfrm_linux.go` -- `xfrmStateFromParams` enforces `p.ReplayWin == 0` when `p.Dir == SADirOut` (Linux 6.10+ requirement) and never sets `state.ESN`. `ListSAs` -> `saInfoFromState` already reads `state.ESN` back from netlink thanks to `netlink-xfrm-01-state-readback-esn-replay.patch`, and `TestXFRMMigrationPreservesLiveKernelState` (`xfrm_migrate_integration_linux_test.go`) already proves MOBIKE atomic migration preserves ESN states.
- [ ] `vendor/github.com/vishvananda/netlink/xfrm_state_linux.go` -- **Critical finding settling A-1 & R-2:** `xfrmStateAddOrUpdate` checks `if state.ESN` with `state.ReplayWindow == 0` and returns `"ESN flag set without ReplayWindow"` BEFORE encoding `XFRMA_REPLAY_ESN_VAL`, even though `writeReplayEsn(0)` already emits the valid 24-byte `XFRMA_REPLAY_ESN_VAL` with `BmpLen: 0, ReplayWindow: 0` required for outbound Linux 6.10+ `XFRM_SA_DIR_OUT` ESN states. Setting `state.ESN = true` on `SADirOut` (`ReplayWindow == 0`) fails inside `vishvananda/netlink` without a vendor patch.
- [ ] `internal/component/ike/dataplane/vpp.go` and `vpp_readback.go` -- **Already migrated to vendored `govpp/binapi/ipsec` + `ipsec_types` (retiring old hand-rolled struct Risk R-1):** `vpp.go` builds `ipsec.IpsecSadEntryAddDelV3` with `Flags: vppSAFlags(p)`. `vendor/go.fd.io/govpp/binapi/ipsec_types/ipsec_types.ba.go` defines `IPSEC_API_SAD_FLAG_USE_ESN = 1` and `IPSEC_API_SAD_FLAG_USE_ANTI_REPLAY = 2`. `vppSAFlags` currently sets only `USE_ANTI_REPLAY` (when `ReplayWin > 0`) and tunnel/UDP flags, never `USE_ESN`; `saInfoFromVPP` (`vpp_readback.go`) does not yet decode `IPSEC_API_SAD_FLAG_USE_ESN`.
- [ ] `internal/component/ike/engine/reconcile.go`, `internal/component/ike/cmd/show_ipsec.go`, and `internal/component/ike/cmd/show_dataplane.go` -- `PeerInfo` / `PeerSession.Info()` (in `reconcile.go`, consumed by `saToMap` in `show_ipsec.go`) and `show vpn ipsec dataplane sa` (`SAInfo` in `show_dataplane.go`) do not yet display `esn`.
- [ ] `internal/le/interoplab/ipsec/checkers.go` and `test/interop-ipsec/scenarios/` -- strongSwan 6.1.0 lab already runs `esn-extended-only-refused` and `esn-both-offered` (both testing default `esn` disabled, backing `RFC7296-2.7-1`).

**Behavior to preserve:**
- Default (no `esn` configured, zero value `ESNDisabled`) MUST produce byte-identical wire output to today: one ESN transform (`ID = 0`) per ESP proposal, No-ESN Child SAs, and zero ESN transforms in IKE SA proposals.
- Existing refusal evidence (`TestInitiatorParseAgreedESN`, `RFC7296-2.7-1`, `RFC7296-3.3.6-3`, `RFC4303-2.2.1-2`, `esn-extended-only-refused`, `esn-both-offered`) MUST remain green.
- Existing multi-proposal ESP negotiation, AEAD/non-AEAD transform construction, EAP responder Child SA stashing, Child SA rekey, and MOBIKE XFRM migration MUST continue working unchanged for both ESN and non-ESN SAs.

**Behavior to change:**
- Add `typedef esn-mode` (`disabled`, `optional`, `required`) and `leaf esn` to both `esp-group/proposal` and `ike-group/proposal` (distinct descriptions).
- Fix `IPsecConfig.Changed` to compare resolved `ESPGroups` and `IKEGroups` so a proposal `esn` change marks affected peers changed (AC-10).
- Emit ESN transforms per proposal `ESN` mode in `espProposalWire` (`disabled` = `[0]`, `required` = `[1]`, `optional` = `[0, 1]`).
- Negotiate ESN per matched proposal in `matchOfferedESP` / `espProposalMatches` (preferring ESN when both local and peer allow `[0, 1]`), echo the single chosen ESN transform in `espAnswerWire`, and verify the accepted ESN transform against the exact offered proposal in `verifyAcceptedOffer` / `acceptedESPESNConsistent` / `espConfigForAccepted` across initial IKE_AUTH, new Child SA, and Child SA rekey.
- Propagate negotiated `ESN` from `SA.ChildESN` / `acceptedOffer.ESPESN` -> `ChildSA.ESN` -> `dataplane.SAParams.ESN` (inbound and outbound) -> XFRM (`state.ESN` + `netlink-xfrm-11` for outbound `ReplayWindow == 0`) and VPP (`IPSEC_API_SAD_FLAG_USE_ESN`).
- Surface `esn` in `SAInfo` (VPP + XFRM readback), `PeerInfo.ChildESN`, `show vpn ipsec`, and `show vpn ipsec dataplane sa`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|---------------------------------------------------------------------|
| Transform Type 5 constants | `internal/component/ike/crypto/transform.go` `TransformTypeESN`; `internal/component/ike/wire/payload_sa.go` `TransformTypeESN` | Name the ESN transform type at the crypto and wire layers | Extends: add `espESNExtended` (`uint16 = 1`) beside `espESNNotExtended` (`uint16 = 0`) and reuse `TransformTypeESN` |
| ESP offer wire builder | `internal/component/ike/engine/initiator.go` `espESNNotExtended`, `espProposalWire`, `wireESPOffer`, `wireIKEOffer` | `wireESPOffer` emits every configured ESP proposal with one ESN transform (`0`); `wireIKEOffer` emits zero ESN transforms | Extends: `wireESPOffer` / `espProposalWire` emits `[0]`, `[1]`, or `[0, 1]` from each proposal's `ESNMode`; `wireIKEOffer` stays ESN-free |
| ESP answer wire builder | `internal/component/ike/engine/esp_answer.go` `espAnswerWire` | Builds single-proposal SAr2 with hardcoded `espESNNotExtended` | Extends: takes negotiated `useESN bool` and emits exactly one ESN transform (`0` or `1`) |
| Initiator accepted-offer ESN check | `internal/component/ike/engine/initiator.go` `acceptedESPESNConsistent`, `verifyAcceptedOffer`, `espConfigForAccepted` (called from `fsm.go`, `create_child.go`, `rekey.go`) | Enforces exactly one ESN transform matching `0` before Child SA install | Extends: checks the accepted ESN transform against the offered proposal's allowed ESN values and returns `acceptedOffer.ESPESN` |
| Responder ESP proposal selection | `internal/component/ike/engine/responder.go` `selectResponderESP`, `matchOfferedESP`, `espProposalMatches`; `create_child.go` `selectNewChildESP`; `rekey.go` `respondChildRekey`; `responder_eap.go` `startResponderEAP` | Matches peer ESP proposals against local `ESPGroup.Proposals`, accepting only ESN `0` | Extends: adds pure `esnNegotiate` helper (prefer `1` when both offer `[0, 1]`, reject disjoint modes) and records negotiated `ESN` alongside matched proposal |
| Proposal negotiation refusals | `internal/component/ike/crypto/proposal.go` `ErrNoProposalChosen` family | Names each `NO_PROPOSAL_CHOSEN` reason | Extends: ESN incompatibility on responder returns `ErrNoProposalChosen` |
| Child SA dataplane install & readback | `internal/component/ike/dataplane/dataplane.go` `SAParams`, `SAInfo`; `xfrm_linux.go` `InstallSA`, `xfrmStateFromParams`, `ListSAs`, `saInfoFromState`; `vpp.go` `InstallSA`, `vppSAFlags`; `vpp_readback.go` `saInfoFromVPP` | Installs SAs without ESN; XFRM readback already decodes `state.ESN` via `netlink-xfrm-01` | Extends: adds `SAParams.ESN` and `SAInfo.ESN`, sets `state.ESN` (XFRM) and `IPSEC_API_SAD_FLAG_USE_ESN` (VPP), maps `state.ESN` in `saInfoFromState`, and decodes `USE_ESN` in `saInfoFromVPP` |
| Vendor netlink XFRM patch series | `internal/le/vendorpatch/netlink_xfrm_patch_test.go` `netlinkXFRMSeries`; `vendor/github.com/vishvananda/netlink/xfrm_state_linux.go` `xfrmStateAddOrUpdate` | Maintains audited netlink XFRM patches (`01`..`10`); currently blocks `ESN=true` with `ReplayWindow==0` | Extends: adds `netlink-xfrm-11-state-esn-outbound-zero-window.patch` permitting `ESN=true` + `ReplayWindow==0` on `XFRM_SA_DIR_OUT` |
| ESP/IKE config model & vocabulary gate | `internal/component/ike/ipsec/types.go` `ESPProposal`, `IKEProposal`, `IPsecConfig.Changed`; `config.go`; `yang/ze-ipsec-conf.yang`; `yang_vocabulary_test.go` `TestVocabularyMatchesModel` | Models proposals without `esn`; `IPsecConfig.Changed` compares only peer group names | Extends: adds `ESNMode`, `esn` leaves, vocabulary entries, and resolved-group comparison in `IPsecConfig.Changed` |
| Operational `show vpn ipsec` surface | `internal/component/ike/engine/reconcile.go` `PeerInfo`, `PeerSession.Info`; `internal/component/ike/cmd/show_ipsec.go` `saToMap`; `internal/component/ike/cmd/show_dataplane.go` | Displays IKE/Child SA and dataplane SA state without `esn` | Extends: exposes `PeerInfo.ChildESN` (populated by `PeerSession.Info()`, rendered by `saToMap`) and `SAInfo.ESN` in text and JSON output |
| strongSwan 6.1.0 interop lab | `internal/le/interoplab/ipsec/checkers.go`; `test/interop-ipsec/scenarios/esn-{extended-only-refused,both-offered}/` | Proves default non-ESN refusal and fallback against strongSwan 6.1.0 | Extends: preserves both existing scenarios and adds `esn-required-strongswan`, `esn-optional-fallback`, `esn-optional-prefer-strongswan` |

## Data Flow (MANDATORY)

### Entry Point
- Operator config: `vpn ipsec esp-group <g> proposal <n> esn <required|optional|disabled>` (and inert `vpn ipsec ike-group <g> proposal <n> esn <required|optional|disabled>`). Entry format: YANG enum string (default `disabled`).

### Transformation Path
1. Config tree -> `parseESPProposal` / `parseIKEProposal` (`internal/component/ike/ipsec/config.go`) -> `ESPProposal.ESN` / `IKEProposal.ESN` (`ESNMode`, zero value = `ESNDisabled`). `IPsecConfig.Changed` (`types.go`) and `peerConfigChanged` (`reconcile.go`) detect any proposal `ESN` change and trigger SA reconciliation.
2. Initiator offer (initial IKE_AUTH, new Child SA, Child SA rekey): `buildChildSAPayloads` / `wireESPOffer` -> `espProposalWire` (`initiator.go`) emits ESN transforms per proposal mode: `disabled` = `[0]`, `required` = `[1]`, `optional` = `[0, 1]`. `wireIKEOffer` emits zero ESN transforms regardless of `IKEProposal.ESN`.
3. Responder selection (initial IKE_AUTH via `selectResponderESP` / `startResponderEAP`, new Child SA via `selectNewChildESP`, Child SA rekey via `respondChildRekey`): `matchOfferedESP` / `espProposalMatches` (`responder.go`) calls `esnNegotiate(localProp.ESN, offeredESNs)`. Policy matrix:
   - `disabled`: accepts `0` -> `false`; rejects `[1]` (`ErrNoProposalChosen`, preserving AC-7b).
   - `required`: accepts `1` -> `true`; rejects `[0]` (`ErrNoProposalChosen`).
   - `optional`: if `1` offered -> `true` (prefer ESN); else if `0` offered -> `false`; else rejects (`ErrNoProposalChosen`).
   Responder stores negotiated `ESN` on `SA.ChildESN` (for IKE_AUTH/EAP) or local child-creation/rekey state and emits exactly one chosen ESN transform (`0` or `1`) in SAr2 via `espAnswerWire` (`esp_answer.go`).
4. Initiator acceptance (`handleAuthResponse` in `fsm.go`, `applyChildCreateResponse` in `create_child.go`, `applyChildRekeyResponse` in `rekey.go`): `verifyAcceptedOffer` (`initiator.go`) calls `acceptedESPESNConsistent` against the exact offered proposal's ESN mode. Missing, duplicate, unknown (`not 0/1`), or unoffered ESN selection fails verification and terminates the exchange before any Child SA is installed (AC-6b). Valid selection records `acceptedOffer.ESPESN` and matches the local proposal in `espConfigForAccepted`.
5. Child SA creation & install: `createFirstChildSA`, new Child SA install, and Child SA rekey populate `ChildSA.ESN` from the negotiated value (never raw local config) and copy `ChildSA.ESN` into both inbound (`SADirIn`, `ReplayWin: 64`) and outbound (`SADirOut`, `ReplayWin: 0`) `dataplane.SAParams.ESN` in `installChildDataplane` (`child.go`).
6. Dataplane installation:
   - Linux XFRM (`xfrm_linux.go` `xfrmStateFromParams`): sets `state.ESN = p.ESN`. For inbound (`ReplayWin: 64`), `vishvananda/netlink` sends `XFRM_STATE_ESN` + `XFRMA_REPLAY_ESN_VAL(ReplayWindow=64)`. For outbound (`SADirOut`, `ReplayWin: 0`), `netlink-xfrm-11-state-esn-outbound-zero-window.patch` allows `state.ESN = true` with `ReplayWindow == 0` when `SADir == XFRM_SA_DIR_OUT`, emitting `XFRM_STATE_ESN` + `XFRMA_REPLAY_ESN_VAL(BmpLen=0, ReplayWindow=0)`.
   - VPP (`vpp.go` `vppSAFlags`): ORs `ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN` when `p.ESN` is true (both inbound and outbound) in `IpsecSadEntryAddDelV3`.
7. Operational readback: XFRM `ListSAs` -> `saInfoFromState` (`xfrm_linux.go`) maps `state.ESN` into `SAInfo.ESN`; VPP `saInfoFromVPP` (`vpp_readback.go`) decodes `entry.Flags&IPSEC_API_SAD_FLAG_USE_ESN != 0` into `SAInfo.ESN`; `PeerSession.Info()` (`internal/component/ike/engine/reconcile.go`) populates `PeerInfo.ChildESN`, rendered by `saToMap` in `show vpn ipsec` (`internal/component/ike/cmd/show_ipsec.go`) alongside `SAInfo.ESN` in `show vpn ipsec dataplane sa` (`internal/component/ike/cmd/show_dataplane.go`).

### Changed-Wire Census

**Search evidence:** Searched `internal/component/ike/`, `vendor/github.com/vishvananda/netlink/`, `vendor/go.fd.io/govpp/binapi/ipsec_types/`, `internal/le/interoplab/ipsec/`, and `test/` for `TransformTypeESN`, `espESNNotExtended`, `acceptedESPESNConsistent`, `espAnswerWire`, `XFRM_STATE_ESN`, `IPSEC_API_SAD_FLAG_USE_ESN`, `PeerInfo`, and `SAInfo`. Positive controls confirmed: `espProposalWire` and `acceptedESPESNConsistent` (`internal/component/ike/engine/initiator.go`), `espAnswerWire` (`internal/component/ike/engine/esp_answer.go`), `xfrmStateAddOrUpdate` (`vendor/github.com/vishvananda/netlink/xfrm_state_linux.go`), and `vppSAFlags` (`internal/component/ike/dataplane/vpp.go`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| IKEv2 SA payload (Transform Type 5) | writer | `internal/component/ike/engine/initiator.go` `espProposalWire` | Emits `wire.Transform{Type: TransformTypeESN, ID: ...}` inside `PayloadSA.WriteTo` | Change: emit `[0]`, `[1]`, or `[0, 1]` from proposal `ESNMode` (default `[0]` byte-identical); proven by `TestBuildWireESPProposalsESN` |
| IKEv2 SA payload (Transform Type 5) | writer | `internal/component/ike/engine/esp_answer.go` `espAnswerWire` | Emits responder SAr2 single ESN transform inside `PayloadSA.WriteTo` | Change: accept `useESN bool` and emit single `0` or `1`; proven by `TestESPAnswerWireESN` |
| IKEv2 SA payload (Transform Type 5) | reader | `internal/component/ike/engine/initiator.go` `acceptedESPESNConsistent`, `verifyAcceptedOffer` | Parses SAr2 `TransformTypeESN` transforms across `fsm.go`, `create_child.go`, `rekey.go` | Change: accept single offered `0`/`1`, refuse missing/duplicate/unknown/unoffered; proven by `TestInitiatorParseAgreedESN` |
| IKEv2 SA payload (Transform Type 5) | reader | `internal/component/ike/engine/responder.go` `espProposalMatches`, `matchOfferedESP` | Parses SAi2 `TransformTypeESN` across `selectResponderESP`, `startResponderEAP`, `selectNewChildESP`, `respondChildRekey` | Change: call `esnNegotiate` per matched proposal; proven by `TestESNNegotiate` |
| IKEv2 SA payload (Transform Type 5) | reader | External peer: strongSwan 6.1.0 (`charon` / `swanctl.conf`) | `test/interop-ipsec/Dockerfile.strongswan` and `test/interop-ipsec/scenarios/esn-*/swanctl.conf` | Preserve existing `esn-extended-only-refused` & `esn-both-offered`; prove new `esn-required-strongswan`, `esn-optional-fallback`, `esn-optional-prefer-strongswan` |
| Linux NETLINK_XFRM XFRM_MSG_NEWSA / XFRM_MSG_GETSA | writer | `internal/component/ike/dataplane/xfrm_linux.go` `xfrmStateFromParams` + `vendor/github.com/vishvananda/netlink/xfrm_state_linux.go` `xfrmStateAddOrUpdate` | Encodes `XFRM_STATE_ESN` and `XFRMA_REPLAY_ESN_VAL` via `writeReplayEsn` | Change: set `state.ESN = p.ESN` and apply `netlink-xfrm-11` for outbound `ReplayWindow == 0`; proven by `TestXFRMESNInstallAndReadback` |
| Linux NETLINK_XFRM XFRM_MSG_NEWSA / XFRM_MSG_GETSA | reader | `internal/component/ike/dataplane/xfrm_linux.go` `ListSAs`, `saInfoFromState` + `vendor/github.com/vishvananda/netlink/xfrm_state_linux.go` `xfrmStateFromXfrmUsersaInfo` (`netlink-xfrm-01`) + Linux `7.3.0-ze` kernel `verify_replay` / `xfrm_init_replay` | Decodes `msg.Flags & XFRM_STATE_ESN` into `state.ESN` -> `saInfoFromState` -> `SAInfo.ESN` | Preserve `netlink-xfrm-01` decode; map `state.ESN` in `saInfoFromState`; proven by `TestXFRMESNInstallAndReadback` |
| VPP binary API ipsec_sad_entry_add_del_v3 / ipsec_sa_v5_dump | writer | `internal/component/ike/dataplane/vpp.go` `vppSAFlags`, `InstallSA` | Encodes `IpsecSadEntryAddDelV3.Entry.Flags` with `ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN` | Change: OR `IPSEC_API_SAD_FLAG_USE_ESN` when `p.ESN` is true; proven by `TestVPPSAEntryESNFlag` + `./le test deployment vpp` |
| VPP binary API ipsec_sad_entry_add_del_v3 / ipsec_sa_v5_dump | reader | `internal/component/ike/dataplane/vpp_readback.go` `saInfoFromVPP` + external VPP v26.06 `ipsec_sa_add_and_lock` | Decodes `IpsecSaV5Details.Entry.Flags` into `SAInfo.ESN` | Change: decode `entry.Flags & IPSEC_API_SAD_FLAG_USE_ESN != 0`; proven by `TestVPPSAReadbackESNFlag` + `./le test deployment vpp` |
| Show CLI / API JSON (show vpn ipsec, show vpn ipsec dataplane sa) | writer | `internal/component/ike/engine/reconcile.go` `PeerInfo`, `PeerSession.Info`; `internal/component/ike/cmd/show_ipsec.go` `saToMap`; `internal/component/ike/cmd/show_dataplane.go` `SAInfo` | Emits text and JSON fields for Child SA and dataplane SA readback | Change (additive field `esn` / `child-sa.esn`); existing fields preserved; proven by `TestShowIPsecESN` and `test/ipsec/*.ci` |
| Show CLI / API JSON (show vpn ipsec, show vpn ipsec dataplane sa) | reader | `internal/component/ike/cmd/show_ipsec_test.go`, `test/ipsec/ipsec-sa-show.ci`, `test/ipsec/ipsec-show-dataplane-kernel.ci`, and operators / JSON clients | Parses CLI text and JSON envelopes of `show vpn ipsec` and `show vpn ipsec dataplane sa` | Preserve backward compatibility via additive `esn` field; extend tests to assert `esn` reporting |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config tree <-> ipsec types | `t.Get("esn")` -> `ParseESNMode` | [ ] |
| Engine <-> wire (SA payload) | ESN `wire.Transform` in `Proposal.Transforms` (offer + answer) | [ ] |
| Engine <-> dataplane | `SAParams.ESN bool` / `SAInfo.ESN bool` | [ ] |
| Dataplane <-> Linux kernel | `netlink.XfrmState.ESN` + `XFRMA_REPLAY_ESN_VAL` (`SADirIn` + `SADirOut`) | [ ] |
| Dataplane <-> VPP | `ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN` on `IpsecSadEntryAddDelV3` / `IpsecSaV5Details` | [ ] |
| Engine / dataplane <-> CLI show | `PeerInfo.ChildESN` and `SAInfo.ESN` | [ ] |

### Integration Points
- `espProposalWire` (`initiator.go`) and `espAnswerWire` (`esp_answer.go`) separate multi-transform OFFERS from single-transform ANSWERS cleanly.
- `verifyAcceptedOffer` (`initiator.go`) serves initial IKE_AUTH (`fsm.go`), new Child SA (`create_child.go`), and Child SA rekey (`rekey.go`).
- `matchOfferedESP` (`responder.go`) serves initial IKE_AUTH / EAP (`responder.go`, `responder_eap.go`), new Child SA (`create_child.go`), and Child SA rekey (`rekey.go`).
- `dataplane.SAParams` and `dataplane.SAInfo` carry `ESN bool` for both XFRM and VPP backends.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | ESN flows config (`ipsec`) -> engine negotiation (`ike/engine`) -> `dataplane.SAParams` -> backend (`xfrm_linux.go` / `vpp.go`); readback flows backend -> `SAInfo` / `PeerInfo` -> `ike/cmd`. |
| No unintended coupling (components stay isolated) | Yes | Backends read only `SAParams.ESN`; engine never inspects backend type; no cross-component import added. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends single `espProposalWire`, `espAnswerWire`, `acceptedESPESNConsistent`, `matchOfferedESP`, `xfrmStateFromParams`, and `vppSAFlags`. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Reuses `wire.Transform` / `PayloadSA.WriteTo` buffer-first path with no extra copy buffers. |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new command, plugin, or core-package switch is added; ESN lives solely inside `internal/component/ike/` and `internal/le/` tooling. |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Editor completion derives automatically from `typedef esn-mode` in `ze-ipsec-conf.yang`; `TestVocabularyMatchesModel` verifies parity with `esnModeNames`; searched `internal/component/ike/` and `internal/component/config/` and no hard-coded completion table lists ESP proposal leaves. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Linux `7.3.0-ze` accepts `XFRM_MSG_NEWSA` with `XFRM_STATE_ESN` + `XFRMA_REPLAY_ESN_VAL(BmpLen=0, ReplayWindow=0)` on `XFRM_SA_DIR_OUT` once `netlink-xfrm-11` lifts `vishvananda/netlink`'s `ReplayWindow == 0` guard | Upstream Linux v7.3 source verified (`net/xfrm/xfrm_user.c` `verify_replay`, `net/xfrm/xfrm_replay.c` `xfrm_init_replay`, recorded in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` `## Facts`); `vendor/github.com/vishvananda/netlink/xfrm_state_linux.go` (`xfrmStateAddOrUpdate` + `writeReplayEsn`) | Outbound ESN SA install returns `EINVAL` from kernel `verify_replay` / `xfrm_init_replay` | Runtime execution proof: Linux netns integration test `TestXFRMESNInstallAndReadback` + strongSwan `esn-required-strongswan` | unvalidated |
| A-2 | VPP v26.06 accepts `IPSEC_API_SAD_FLAG_USE_ESN` (`1`) on outbound SAs without `IPSEC_API_SAD_FLAG_USE_ANTI_REPLAY` (`2`) and computes 64-bit ESN ICVs interoperably | Upstream VPP v26.06 source verified (`src/vnet/ipsec/ipsec_sa.c` `ipsec_sa_add_and_lock` + `ipsec_sa_init_runtime`, `src/vnet/ipsec/ipsec_types_api.c` `ipsec_sa_flags_decode` + `ipsec_sad_flags_encode`, recorded in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` `## Facts`); `vendor/go.fd.io/govpp/binapi/ipsec_types/ipsec_types.ba.go` | VPP rejects outbound ESN SA or drops packets on ICV mismatch | Runtime execution proof: live VPP v26.06 deployment test (`./le test deployment vpp`) installing and reading back ESN SA | unvalidated |
| A-3 | Multi-proposal ESP negotiation is already active on `main` (`wireESPOffer`, `matchOfferedESP`, `verifyAcceptedOffer`), retiring the old `Proposals[0]` limitation | Code read of `initiator.go`, `responder.go`, `create_child.go`, `rekey.go` | N/A -- confirmed on HEAD | Code read verified 2026-12-27 | confirmed |
| A-4 | strongSwan 6.1.0 includes Transform Type 5 (ESN) and selects exactly one value on both `esn=yes` and `esn=no` configurations | RFC 7296 Section 3.3.2; existing passing `esn-extended-only-refused` and `esn-both-offered` scenarios | `optional` or `required` interop fails | strongSwan 6.1.0 interop: `esn-required-strongswan`, `esn-optional-fallback`, `esn-optional-prefer-strongswan` | unvalidated |
| A-5 | Wire encoder emits two ESN transforms (`0` and `1`) in one proposal and strongSwan 6.1.0 accepts it | `internal/component/ike/wire/payload_sa.go` (`Proposal.WriteTo`) | `optional` offer rejected by peer | `TestBuildWireESPProposalsESN` + `esn-optional-fallback` + `esn-optional-prefer-strongswan` | unvalidated |
| A-6 | Changing a proposal's `esn` leaf marks affected peers changed in `IPsecConfig.Changed` as well as `peerConfigChanged` | Code read of `ipsec/types.go` (`IPsecConfig.Changed`) revealed it currently checks only group names; fix is in scope for AC-10 | Reload skips SA reinstall when only proposal `esn` changes | `TestConfigChangedESN` in `internal/component/ike/ipsec/types_test.go` + `reconcile` test | confirmed (gap identified, fix planned) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | (Retired: hand-rolled VPP struct hazard is gone because `govpp/binapi/ipsec` + `ipsec_types` are vendored.) Residual VPP risk: VPP may require specific flag combinations on outbound ESN SAs | Live VPP `IpsecSadEntryAddDelV3` returns nonzero retval or readback omits `USE_ESN` | Verify live against VPP v26.06 in deployment test and assert both `InstallSA` retval == 0 and `ListSAs` readback `ESN == true` |
| R-2 | Outbound XFRM ESN state with `ReplayWindow == 0` is blocked today by `vishvananda/netlink` `xfrmStateAddOrUpdate` (`"ESN flag set without ReplayWindow"`), while Linux 6.10+ forbids `ReplayWindow > 0` on `XFRM_SA_DIR_OUT` | Unit/netns XFRM install fails before netlink send or kernel returns `EINVAL` | Land `netlink-xfrm-11-state-esn-outbound-zero-window.patch` permitting `ESN=true` with `ReplayWindow==0` on `XFRM_SA_DIR_OUT`, pin in `netlinkXFRMSeries`, and verify on Linux `7.3.0-ze` netns (`TestXFRMESNInstallAndReadback`) and strongSwan `esn-required-strongswan` |
| R-3 | Peer echoes zero, multiple, unknown, or unoffered ESN transforms in SAr2 (especially under `optional` or during Child SA rekey) | `verifyAcceptedOffer` fails to reject malformed SAr2 | Extend `acceptedESPESNConsistent` across IKE_AUTH, new Child SA, and Child SA rekey to check against the exact offered proposal's allowed ESN set; refuse before Child SA installation (zero fallback to No-ESN) |
| R-4 | ESN mismatch installed silently (one side 64-bit ESN, other 32-bit) -> ICV mismatch drops every packet | Tunnel shows Established but ping fails with `XfrmInStateProtoError` | Derive `ChildSA.ESN` and `SAParams.ESN` strictly from the negotiated wire transform, never from raw local config; interop scenarios assert bidirectional traffic passes |
| R-5 | Inert `ike-group/proposal esn` leaf confuses operators or triggers `./le yang duplicates check` | Duplicate YANG leaf failure or operator support confusion | Use distinct descriptions on `esp-group/proposal/esn` vs `ike-group/proposal/esn` (referencing shared `typedef esn-mode`), document child-SA-only scope in `docs/guide/ipsec.md`, prove zero ESN transforms in IKE SA via AC-9 |
| R-6 | Child SA rekey or EAP responder path drops negotiated ESN and reverts to No-ESN | Initial tunnel passes traffic, but traffic fails after rekey or on EAP peers | Plumb negotiated `ESN` through `SA.ChildESN` (shared by `selectResponderESP` and `startResponderEAP`), `selectNewChildESP`, `respondChildRekey`, `applyChildCreateResponse`, and `applyChildRekeyResponse`; cover all three paths with unit tests |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | If default `ESNDisabled` wire emission regressed, existing non-ESN IKEv2 peers would fail Child SA negotiation; if negotiated ESN disagreed with installed dataplane SAs, ESP packets on ESN tunnels would fail ICV verification and drop silently; if `netlink-xfrm-11` broke XFRM state encoding, outbound Linux XFRM installs would fail. |
| How is it reverted? | Single commit revert (purely additive `esn` leaf defaulting to `disabled`, additive `show` field, and isolated vendorpatch `netlink-xfrm-11`); existing configs without `esn` are unaffected. |
| Who else touches this path? | `internal/component/ike/` (engine, dataplane, ipsec, cmd), `internal/le/vendorpatch` (`netlinkXFRMSeries`), and `internal/le/interoplab/ipsec` (strongSwan interop suite). |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `vpn ipsec esp-group g proposal 1 esn required` in config | → | `parseESPProposal` sets `ESN=ESNRequired` -> `espProposalWire` emits ESN `ID=1` -> `installChildDataplane` -> `SAParams.ESN=true` -> `xfrmStateFromParams` (`state.ESN=true`, `netlink-xfrm-11`) -> kernel XFRM inbound + outbound `flag esn` | `TestXFRMESNInstallAndReadback` (Linux netns in `internal/component/ike/dataplane/`) + `test/parse/ipsec-esn-config.ci` |
| `vpn ipsec esp-group g proposal 1 esn required` against strongSwan 6.1.0 (`esn=yes`) | → | full IKE_AUTH ESN negotiation -> `ChildSA.ESN=true` -> kernel XFRM ESN SAs on both ends -> bidirectional ESP traffic | strongSwan interop scenario `esn-required-strongswan` (`internal/le/interoplab/ipsec/`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `esp-group/proposal` with `esn required` (and absent `esn`) | `ESPProposal.ESN == ESNRequired` after parse; absent leaf parses to `ESNDisabled` (zero value); invalid value rejected by YANG/parser | none: only the three YANG enum values (`disabled`, `optional`, `required`) are valid ESN modes |
| AC-2 | `ike-group/proposal` with `esn required` | `IKEProposal.ESN == ESNRequired` after parse (stored for symmetry, inert on the wire) | none: only the three YANG enum values are valid on `ike-group/proposal` |
| AC-3 | ESP proposal `esn disabled` (or unset) | `wireESPOffer` emits exactly one ESN transform with value `0` (byte-identical to current output) | none: `disabled` permits only No-ESN (`0`) so default wire bytes stay identical |
| AC-4 | ESP proposal `esn required` | `wireESPOffer` emits exactly one ESN transform with value `1` | none: `required` forbids offering No-ESN (`0`) |
| AC-5 | ESP proposal `esn optional` | `wireESPOffer` emits two ESN transforms, values `0` and `1`, in one proposal | both `0` and `1` are permitted in the offer because `optional` allows the responder to choose either |
| AC-6 | Initiator receives SAr2 selecting one ESN transform value `1` that it offered (initial IKE_AUTH, new Child SA, or Child SA rekey) | Agreed ESN stored (`SA.ChildESN` / `acceptedOffer.ESPESN`); `ChildSA.ESN == true`; both inbound and outbound `SAParams.ESN == true` | none: once SAr2 selects `1`, both Child SA directions must enable ESN |
| AC-6b | SAr2 carries zero or multiple ESN transforms, or an unknown or unoffered ESN value (across `disabled`, `required`, and `optional` offers, on initial IKE_AUTH, new Child SA, and Child SA rekey) | Exchange fails closed with refusal error before Child SA installation, returning an error and leaving zero Child SAs installed | none: RFC 7296 Sections 2.7 and 3.3.6 forbid installing a Child SA from an inconsistent or incomplete SAr2 |
| AC-7 | Responder receives SAi2 offering `[0, 1]`, local policy `optional` (initial IKE_AUTH, EAP, new Child SA, or Child SA rekey) | Selects value `1` (prefer ESN), echoes a single ESN transform value `1` via `espAnswerWire`, installs Child SA with `ESN == true` | value `0` remains permitted only when the initiator offered `[0]` alone (covered by `esn-optional-fallback`) |
| AC-7b | Responder local policy `disabled` and peer offers only value `1` (or responder `required` and peer offers only value `0`) | Responder rejects the proposal with `ErrNoProposalChosen` / `NO_PROPOSAL_CHOSEN` and installs zero Child SAs; existing `esn-extended-only-refused` and `esn-both-offered` scenarios stay green | none: disjoint ESN modes have no valid intersection under RFC 7296 Section 2.7 |
| AC-8 | `installChildDataplane` with `ChildSA.ESN == true` (XFRM backend) | `netlink.XfrmState.ESN == true` for both inbound (`SADirIn`, `ReplayWin: 64`) and outbound (`SADirOut`, `ReplayWin: 0`, via `netlink-xfrm-11`); Linux netns readback returns `SAInfo.ESN == true` on both directions | none: mismatched ESN between inbound and outbound breaks 64-bit ICV verification |
| AC-8b | `installChildDataplane` with `ChildSA.ESN == true` (VPP backend) | `vppSAFlags` sets `ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN` on `IpsecSadEntryAddDelV3` for inbound and outbound SAs; `saInfoFromVPP` decodes `SAInfo.ESN == true` | none: both VPP SA directions must carry `IPSEC_API_SAD_FLAG_USE_ESN` when negotiated |
| AC-9 | Any `ike-group/proposal esn` value (`disabled`, `optional`, `required`) | `wireIKEOffer` emits only the configured ENCR, PRF, INTEG, and DH transforms and zero ESN transforms (RFC 7296 Section 3.3.2) | none: RFC 7296 Section 3.3.2 restricts Transform Type 5 to AH and ESP proposals |
| AC-10 | Changing a proposal's `esn` value in config | `IPsecConfig.Changed` lists every affected peer and `peerConfigChanged` triggers SA reinstall | unaffected peers referencing unchanged ESP/IKE groups remain untouched and are not churned |
| AC-11 | ESN `required` end-to-end vs strongSwan 6.1.0 with `esn=yes`, plus `optional` fallback (`esn=no`) and `optional` prefer (`esn=yes` / both) | Tunnel establishes with agreed ESN and bidirectional ESP traffic passes across all three new strongSwan scenarios | existing `esn-extended-only-refused` and `esn-both-offered` scenarios continue passing on default `disabled` config |

## End-to-End User Stories (MANDATORY for new features)

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `vpn ipsec esp-group g proposal 1 esn required` and brings up a site-to-site tunnel | config -> `parseESPProposal` -> `espProposalWire(ID=1)` -> IKE_AUTH -> `installChildDataplane` -> `xfrmStateFromParams(ESN=true)` -> kernel XFRM inbound + outbound `flag esn` | `TestXFRMESNInstallAndReadback` + `test/parse/ipsec-esn-config.ci` |
| 2 | Peers with strongSwan 6.1.0 configured with `esn=yes` (and with `optional` against both `esn=no` and `esn=yes`) | IKE_AUTH ESN negotiation -> agreed ESN -> ESP SA on both ends -> bidirectional traffic | strongSwan interop `esn-required-strongswan`, `esn-optional-fallback`, `esn-optional-prefer-strongswan` |
| 3 | Runs `show vpn ipsec` and `show vpn ipsec dataplane sa` on an ESN tunnel | `PeerInfo.ChildESN` and `SAInfo.ESN` (XFRM + VPP readback) -> CLI text and JSON output report `esn` enabled | `TestShowIPsecESN`, `test/ipsec/ipsec-sa-show.ci`, `test/ipsec/ipsec-show-dataplane-kernel.ci` |

## TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseESNMode` | enum <-> string roundtrip; unknown -> false; zero value = `ESNDisabled` (AC-1) | |
| `TestParseESPProposalESN` | `esn` leaf parsed; absent -> `ESNDisabled` (AC-1) | |
| `TestParseIKEProposalESN` | `esn` leaf parsed into `IKEProposal` (AC-2) | |
| `TestVocabularyMatchesModel` (extended) | both `esn` YANG leaves match `esnModeNames` | |
| `TestConfigChangedESN` | `esn` change on an ESP or IKE proposal marks affected peers changed in `IPsecConfig.Changed` (AC-10) | |
| `TestBuildWireESPProposalsESN` | `disabled` -> `[0]`, `required` -> `[1]`, `optional` -> `[0, 1]` (AC-3, AC-4, AC-5) | |
| `TestBuildWireIKEProposalsNoESN` | IKE proposals carry zero ESN transforms for every `ESNMode` (AC-9) | |
| `TestESPAnswerWireESN` | `espAnswerWire` emits exactly one ESN transform (`0` or `1`) matching `useESN` (AC-7) | |
| `TestESNNegotiate` | pure `esnNegotiate` matrix across `{disabled, optional, required}` x `{[0], [1], [0,1], [2], []}` plus responder `selectResponderESP`, `selectNewChildESP`, `respondChildRekey`, and `startResponderEAP` (AC-7, AC-7b) | |
| `TestInitiatorParseAgreedESN` (extended) | accepts exactly one offered ESN value and refuses missing, duplicate, unknown, and unoffered selections across `disabled`, `required`, and `optional` offers on initial IKE_AUTH, new Child SA, and Child SA rekey (AC-6, AC-6b, R-3) | |
| `TestChildRekeyPreservesNegotiatedESN` | Child SA rekey negotiates ESN per proposal and installs `SAParams.ESN` matching agreed value (AC-6, AC-7, R-6) | |
| `TestInstallChildSAESNFlag` | fake dataplane captures `SAParams.ESN` on both inbound (`SADirIn`) and outbound (`SADirOut`) SAs (AC-6, AC-8) | |
| `TestVPPSAEntryESNFlag` & `TestVPPSAReadbackESNFlag` | `vppSAFlags` sets `IPSEC_API_SAD_FLAG_USE_ESN` when `p.ESN` is true (in+out); `saInfoFromVPP` decodes `SAInfo.ESN` (AC-8b) | |
| `TestNetlinkXFRMPatchesApplyCleanly` (extended) | `netlink-xfrm-11-state-esn-outbound-zero-window.patch` pinned in `netlinkXFRMSeries` (R-2) | |
| `TestShowIPsecESN` | `show vpn ipsec` and `show vpn ipsec dataplane sa` render `esn` in text and JSON (User Story 3) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `esn` leaf | enum `{disabled, optional, required}` | N/A (enum, not numeric) | rejected non-enum string | rejected non-enum string |
| ESN transform ID (Transform Type 5) | `{0, 1}`, constrained by actual offer | `1` (when offered) | N/A (uint16 unsigned) | `>= 2` or unoffered `{0, 1}` value refuses the exchange; never defaults to `0` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestXFRMESNInstallAndReadback` | `internal/component/ike/dataplane/xfrm_esn_integration_linux_test.go` | Linux netns (`root`): installs inbound (`SADirIn`, `ReplayWin: 64`, `ESN: true`) and outbound (`SADirOut`, `ReplayWin: 0`, `ESN: true`) SAs and verifies `ListSAs` reports `ESN == true` on both, plus default `ESN: false` regression (AC-8, A-1, R-2) | |
| `ipsec-esn-config` | `test/parse/ipsec-esn-config.ci` | `esn` leaf accepted on both `esp-group` and `ike-group` proposals (`disabled`, `optional`, `required`); invalid enum rejected | |
| `ipsec-sa-show` & `ipsec-show-dataplane-kernel` | `test/ipsec/ipsec-sa-show.ci`, `test/ipsec/ipsec-show-dataplane-kernel.ci` | verifies `esn` field present in `show vpn ipsec` and `show vpn ipsec dataplane sa` output | |
| Live VPP deployment proof | `./le test deployment vpp` | validates A-2 against VPP v26.06: outbound + inbound ESN SA install returns 0 and readback reports `USE_ESN` | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `esn-extended-only-refused` (existing, preserve) | `test/interop-ipsec/scenarios/esn-extended-only-refused/` | strongSwan 6.1.0 | Default (`esn` omitted/`disabled`) refuses ESN-only peer (`RFC7296-2.7-1`, AC-7b) | |
| `esn-both-offered` (existing, preserve) | `test/interop-ipsec/scenarios/esn-both-offered/` | strongSwan 6.1.0 | Default (`esn` omitted/`disabled`) selects No-ESN when peer offers both (`RFC7296-2.7-1`) | |
| `esn-required-strongswan` (new) | `test/interop-ipsec/scenarios/esn-required-strongswan/` | strongSwan 6.1.0 (`esn=yes`) | Ze `esn required` negotiates ESN, installs XFRM ESN SAs, passes bidirectional ESP traffic (AC-11, R-4) | |
| `esn-optional-fallback` (new) | `test/interop-ipsec/scenarios/esn-optional-fallback/` | strongSwan 6.1.0 (`esn=no`) | Ze `esn optional` explicitly negotiates No-ESN from its `[0, 1]` offer and passes traffic (AC-5, AC-11) | |
| `esn-optional-prefer-strongswan` (new) | `test/interop-ipsec/scenarios/esn-optional-prefer-strongswan/` | strongSwan 6.1.0 (`esn=yes` / both) | Ze `esn optional` prefers ESN (`1`) over No-ESN (`0`), installs XFRM ESN SAs, and passes bidirectional ESP traffic (AC-7, AC-11) | |

## Subsystems changed

- `internal/component/ike/ipsec` - YANG `typedef esn-mode` and `leaf esn` on `esp-group/proposal` and `ike-group/proposal` (distinct descriptions), `ESNMode` enum + parsing, `TestVocabularyMatchesModel` parity rows, and resolved-group comparison in `IPsecConfig.Changed`
- `internal/component/ike/engine` - ESN offer emission (`espProposalWire`), single-transform answer (`espAnswerWire`), pure `esnNegotiate` responder selection, initiator SAr2 verification (`verifyAcceptedOffer` / `acceptedESPESNConsistent` / `espConfigForAccepted`), and `SA.ChildESN` -> `ChildSA.ESN` -> `SAParams.ESN` plumbing across initial IKE_AUTH, EAP, new Child SA, and Child SA rekey
- `internal/component/ike/dataplane` - `SAParams.ESN`, `SAInfo.ESN`, XFRM `state.ESN = p.ESN` + `saInfoFromState` readback + Linux netns `TestXFRMESNInstallAndReadback`, VPP `IPSEC_API_SAD_FLAG_USE_ESN` in `vppSAFlags` and `saInfoFromVPP` readback
- `internal/component/ike/cmd` - surface `PeerInfo.ChildESN` (`saToMap` in `show vpn ipsec`) and `SAInfo.ESN` (`show vpn ipsec dataplane sa`) in text and JSON output
- `internal/le/vendorpatch` - add and pin `netlink-xfrm-11-state-esn-outbound-zero-window.patch` in `netlinkXFRMSeries`
- `vendor/github.com/vishvananda/netlink` - apply `netlink-xfrm-11` permitting `state.ESN` with `ReplayWindow == 0` on `XFRM_SA_DIR_OUT`
- `internal/le/interoplab/ipsec` - register checkers for `esn-required-strongswan`, `esn-optional-fallback`, and `esn-optional-prefer-strongswan` while keeping `esn-extended-only-refused` and `esn-both-offered` green

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang` (`typedef esn-mode`, `leaf esn` on both proposal lists) |
| YANG validation constraints | Yes | Native YANG enumeration (`disabled`, `optional`, `required`) with `default "disabled"` and `TestVocabularyMatchesModel` parity |
| YANG custom validators | No | Native YANG enumeration constrains every valid value; no cross-leaf validator needed |
| CLI commands/flags | Yes | `internal/component/ike/cmd/` (`show vpn ipsec` and `show vpn ipsec dataplane sa` gain additive `esn` field; no new verb) |
| CLI grammar (keyword before value) | N-A | No new CLI verb or flag added; existing `show vpn ipsec` grammar unchanged |
| Editor autocomplete | Yes | Provided automatically by YANG `typedef esn-mode` enumeration |
| Functional test for new RPC/API | Yes | `test/parse/ipsec-esn-config.ci`, `test/ipsec/ipsec-sa-show.ci`, `test/ipsec/ipsec-show-dataplane-kernel.ci`, `TestXFRMESNInstallAndReadback`, strongSwan interop, live VPP proof |
| Pipe completeness | Yes | Existing `show vpn ipsec` and `show vpn ipsec dataplane sa` already route output through `ApplyPipes` / JSON formatting; additive `esn` field flows through the same DTOs |
| Env var registration | No | ESN is configured in YANG under `vpn ipsec`, not under `environment/` |
| Doctor check for runtime dependencies | No | No new external binary, path, socket, or kernel module; uses existing kernel XFRM and VPP IPsec APIs |
| Doctor code per problem class | No | Proposal mismatch uses existing `NO_PROPOSAL_CHOSEN` protocol refusal and config enum mismatch uses existing YANG parse error; no new doctor problem class |
| Prometheus counters/metrics | No | Existing Child SA counters cover ESN SAs without adding per-SA label cardinality |
| BGP family surface (new SAFI / capability / attribute) | N-A | IPsec/IKEv2 feature; does not touch BGP families |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ipsec-data-model.md`, `features/ikev2-engine.md`, `features/ipsec-cli-and-diagnostics.md`, `features/ipsec-interop-testing.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/ipsec.md` (`esp-group/proposal/esn`, `ike-group/proposal/esn` inert note); `docs/guide/configuration.md` checked (IPsec details live in `docs/guide/ipsec.md`) |
| 3 | CLI command added/changed? | Yes | `docs/architecture/ike/ipsec-10-cli-diag.md` (`show vpn ipsec` `esn`), `docs/architecture/ike/ipsec-dataplane-inspection.md` (`show vpn ipsec dataplane sa` `esn`), and `docs/guide/command-reference.md` (`show vpn ipsec` `child-sa.esn` and `show vpn ipsec dataplane sa` `esn` field list; repaired in closure) |
| 4 | API/RPC added/changed? | No | Additive `esn` field on existing `show` DTOs (`PeerInfo`, `SAInfo`); no new RPC or endpoint in `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | No | IPsec lives in `internal/component/ike/`, not `internal/plugins/`; `docs/guide/plugins.md` unaffected |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md` (document `esn` modes, inert IKE proposal leaf, fail-closed SAr2 verification, and `show` output) |
| 7 | Wire format changed? | Yes | `docs/architecture/ike/ipsec-7-ikev2-engine.md` and `docs/architecture/ike/ipsec-13-rekey-wire.md` (Transform Type 5 offer/answer across IKE_AUTH, new child, rekey) |
| 8 | Plugin SDK/protocol changed? | No | No change to `pkg/plugin/`, `pkg/ze/`, or process protocol (`docs/architecture/api/process-protocol.md` unaffected) |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc7296.md`, `standards/rfc/short/rfc4303.md`, `standards/rfc/requirements/rfc7296.md`, `standards/rfc/requirements/rfc4303.md`, and generated `docs/features/rfc-status.md` |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` (document the three new strongSwan ESN scenarios alongside existing two); `docs/functional-tests.md` unaffected (no new test suite) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Grepped `docs/comparison.md` and `website/compare/`: zero ESN comparison rows exist (`website/compare/nos/security.md` covers IPsec generically without ESN) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-3-data-model.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (outbound ESN `ReplayWindow == 0` + `netlink-xfrm-11`, VPP `USE_ESN`), `docs/architecture/ike/ipsec-13-rekey-wire.md`, `docs/architecture/ike/ipsec-14-responder.md` |
| 13 | Route metadata keys added/changed? | No | No BGP/RIB route metadata keys touched (`docs/architecture/meta/` unaffected) |
| 14 | Prometheus counters added/changed? | No | No new metrics or labels (`docs/plugin-development/metrics.md` unaffected) |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new registered plugin, event, command, or capability (`docs/plugin-overview.md`, `docs/features/plugins.md`, `docs/guide/status.md` unaffected) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived via `./le spec citation anchors spec plan/post-release/features/spec-ipsec-12-esn.md` (29 mentioned, 14 declared under subsystems). Pages updated in Phase 5: `docs/config-reference.md`, `docs/contributing/patching-the-standard-library.md` (for `netlink-xfrm-11`), `docs/architecture/linux-limitations.md`, `docs/guide/vpp.md`, `docs/guide/production-diagnostics.md`, and the `docs/architecture/ike/ipsec-*` pages named in Rows 3/7/12. Unaffected (ESN does not change their subject): `docs/DESIGN.md`, `docs/architecture/appliance/gokrazy-build-pins.md`, `docs/architecture/appliance/kernel-profiles.md`, `docs/architecture/container/runtime.md`, `docs/architecture/decisions/001-pull-model-metrics.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/ike/ipsec-9-ikev2-eap-nat.md`, `docs/architecture/ike/ipsec-11-interop-eap.md`, `docs/architecture/ike/rfcgate-1b-rfc7296-pilot.md`, `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md`, `docs/architecture/testing/qemu-integration.md`, `docs/architecture/traffic/traffic-usage.md`, `docs/architecture/cli/command-verbs.md`, `docs/architecture/cli/output-and-pipes.md`, `docs/features/formatting.md`, `docs/guide/appliance.md`, `docs/guide/firewall.md`, `docs/guide/migrating-from-vyos.md`, `docs/guide/monitoring.md`, `docs/guide/policy-routing.md`, `docs/guide/redistribution.md`, `docs/guide/traffic-usage.md`, `features/ipsec-eap-authentication.md`, `features/ipsec-mobike.md`, `features/ipsec-nat-traversal.md`, `features/policy-address-group.md`, `plan/post-release/features/spec-ipsec-esp-dual-form-receive.md`. |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/ipsec.md`, `docs/architecture/ike/ipsec-10-cli-diag.md`, `docs/architecture/ike/ipsec-dataplane-inspection.md` (verify proposal and `show` examples match new `esn` leaf and readback field) |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ipsec-data-model.md`, `features/ikev2-engine.md`, `features/ipsec-cli-and-diagnostics.md`, `features/ipsec-interop-testing.md` | Missing ESN proposal leaf, ESN negotiation (`optional`/`required`), `show` ESN field, and new strongSwan ESN interop scenarios | Phase 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md`, `docs/guide/command-reference.md`, `docs/architecture/testing/interop.md` | Missing `esn` proposal syntax (`disabled`/`optional`/`required`), inert `ike-group` note, `show` `esn` fields, and strongSwan ESN interop scenarios (`docs/guide/ipsec.md` and `interop.md` updated in `3058e612cc`; `command-reference.md` repaired in closure; `docs/features/rfc-status.md` unchanged after `./le rfc update`) | Phase 5 + closure |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -in "ipsec|ikev2|\besn\b" website/use-cases/ website/faq/ website/labs/ website/guides/` (`website/use-cases/site-to-site-vpn/index.md` and `website/labs/ipsec-interop/index.html` read in full and verified accurate under `checked:`) | None; no website page makes a claim contradicted by adding opt-in ESN | checked |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -in "ipsec|ikev2|\besn\b" docs/comparison.md website/compare/` (`website/compare/nos/security.md` read in full and verified accurate under `checked:`) | None; no comparison page lists ESN | checked |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `ipsec.md` (follows `docs/guide/ipsec.md`, reported by `./le doc pages list spec ipsec-12-esn`) | Left behind until the next `/ze-doc-update` wiki sync (not edited in this repo) | wiki sync |

## Design presentation

### What changes
Operators gain per-proposal Extended Sequence Number (ESN) configuration (`esn disabled | optional | required`, default `disabled`) on `esp-group/proposal` and (for config symmetry, inert on the wire) `ike-group/proposal`. Ze's native IKEv2 engine negotiates 64-bit ESN via RFC 7296 Transform Type 5 across initial IKE_AUTH, EAP, new Child SA creation, and Child SA rekey, keeping default `disabled` wire bytes identical and refusing malformed or unoffered SAr2 ESN selections before Child SA installation. Both dataplanes gain ESN parity: Linux XFRM installs inbound (`ReplayWin: 64`) and outbound (`ReplayWin: 0`, via audited `netlink-xfrm-11-state-esn-outbound-zero-window.patch`) ESN states, and VPP sets and reads back `IPSEC_API_SAD_FLAG_USE_ESN` via the vendored govpp bindings. `IPsecConfig.Changed` detects proposal `esn` changes for peer SA reinstall, `show vpn ipsec` and `show vpn ipsec dataplane sa` display ESN state, and strongSwan 6.1.0 interop proves `required`, `optional` fallback, and `optional` prefer-ESN with bidirectional traffic alongside the two existing refusal/default scenarios.

### Before and after
1. **Configuration & reload:** Before, `esp-group/proposal` and `ike-group/proposal` rejected `esn`, and `IPsecConfig.Changed` compared only group names on peers. After, `esn disabled | optional | required` parses via shared `typedef esn-mode` (default `disabled`), and changing `esn` on a proposal marks affected peers changed so their Child SAs reinstall.
2. **IKEv2 wire negotiation:** Before, `espProposalWire` and `espAnswerWire` hardcoded Transform Type 5 value `0` (No ESN) and `espProposalMatches` rejected ESN-only `[1]` offers. After, `espProposalWire` emits `[0]`, `[1]`, or `[0, 1]` per proposal, `matchOfferedESP` negotiates ESN (preferring `1` when both permit both), `espAnswerWire` echoes the single chosen ESN transform, and `verifyAcceptedOffer` enforces exact offer consistency across IKE_AUTH, new Child SA, and Child SA rekey while IKE SA proposals remain ESN-free.
3. **Linux XFRM & VPP dataplane:** Before, `SAParams` had no `ESN` field, `xfrmStateAddOrUpdate` failed on outbound `ESN=true` with `ReplayWindow == 0`, and VPP never set or decoded `IPSEC_API_SAD_FLAG_USE_ESN`. After, `ChildSA.ESN` drives `SAParams.ESN` on both directions; Linux XFRM installs and reads back `flag esn` on inbound and outbound SAs via `netlink-xfrm-11` and `netlink-xfrm-01`; VPP sets and reads back `IPSEC_API_SAD_FLAG_USE_ESN`.
4. **Operational inspection & strongSwan interop:** Before, `show vpn ipsec` and `show vpn ipsec dataplane sa` omitted ESN, and strongSwan interop tested only default No-ESN refusal/selection. After, both `show` commands report `esn` in text and JSON, and strongSwan 6.1.0 interop runs five ESN scenarios including live ESN traffic.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| String-encoded proposal names (such as `aes256gcm-esn`) instead of a structured `esn` leaf | RFC 7296 models ESN as an orthogonal Transform Type 5 and Ze builds proposals structurally (original owner decision). |
| Rejecting or omitting `esn` on `ike-group/proposal` | Owner chose config symmetry across both proposal types; keeping it stored and inert with explicit docs and AC-9 preserves that decision while honoring RFC 7296 Section 3.3.2. |
| XFRM first, VPP in a follow-up spec | Owner chose full dataplane parity in one spec; `govpp/binapi/ipsec` and `ipsec_types` are already vendored on `main`. |
| Passing nonzero `ReplayWindow` on outbound XFRM SAs to bypass `vishvananda/netlink`'s `ReplayWindow == 0` guard | Linux 6.10+ `verify_newsa_info` refuses nonzero `replay_window` on `XFRM_SA_DIR_OUT`; fixing the library guard via audited `netlink-xfrm-11` is the clean root-cause fix. |
| Defaulting malformed SAr2 ESN answers to No-ESN | Superseded by the 2026-08-29 / `spec-ipsec-esp-selection-refusal` rule; malformed or unoffered SAr2 ESN answers must terminate the exchange before Child SA installation. |

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

### Implementation Phases
1. **Phase 1: Config surface & change detection (`internal/component/ike/ipsec`, `test/parse/ipsec-esn-config.ci`)** -- add `typedef esn-mode`, `leaf esn` on both proposal lists (distinct descriptions), `ESNMode` enum + parsing, `TestVocabularyMatchesModel` rows, and resolved-group comparison in `IPsecConfig.Changed`. Verify with `./le test unit pkg path internal/component/ike/ipsec` and `./le yang duplicates check`.
2. **Phase 2: Wire emission & full ESN negotiation (`internal/component/ike/engine`)** -- update `espProposalWire` / `wireESPOffer` (offer), `espAnswerWire` (answer), `esnNegotiate`, `espProposalMatches`, `matchOfferedESP`, `selectResponderESP`, `startResponderEAP`, `selectNewChildESP`, `respondChildRekey`, `verifyAcceptedOffer`, `acceptedESPESNConsistent`, `espConfigForAccepted`, `SA.ChildESN`, and `ChildSA.ESN` across IKE_AUTH, EAP, new Child SA, and Child SA rekey. Keep `wireIKEOffer` ESN-free and all existing `rfc7296_esn_test.go` cases green. Verify with `./le test unit pkg path internal/component/ike/engine`.
3. **Phase 3: Dataplane XFRM + VPP + vendor patch (`internal/component/ike/dataplane`, `internal/le/vendorpatch`, `vendor/github.com/vishvananda/netlink`)** -- add `SAParams.ESN`, `SAInfo.ESN`, `netlink-xfrm-11-state-esn-outbound-zero-window.patch` (pinned in `netlinkXFRMSeries`), `xfrmStateFromParams` `state.ESN = p.ESN`, `vppSAFlags` `IPSEC_API_SAD_FLAG_USE_ESN`, and `saInfoFromVPP` readback. Add `TestXFRMESNInstallAndReadback` and VPP unit tests. Verify with `./le test unit pkg path internal/component/ike/dataplane`, `./le test unit pkg path internal/le/vendorpatch`, Linux netns XFRM test, and live VPP deployment test (`./le test deployment vpp`).
4. **Phase 4: Operational `show` surface (`internal/component/ike/cmd`)** -- plumb `PeerInfo.ChildESN` and `SAInfo.ESN` into `show vpn ipsec` and `show vpn ipsec dataplane sa` (text + JSON), with unit tests and `.ci` coverage. Verify with `./le test unit pkg path internal/component/ike/cmd` and scoped `.ci` tests.
5. **Phase 5: strongSwan 6.1.0 interop & RFC/doc updates (`internal/le/interoplab/ipsec`, `test/interop-ipsec/scenarios/`, `docs/`, `features/`, `standards/rfc/`)** -- add `esn-required-strongswan`, `esn-optional-fallback`, and `esn-optional-prefer-strongswan`, verify all five ESN scenarios against strongSwan 6.1.0, add RFC comments (`// RFC 7296 Section 3.3.2`, `// RFC 4303 Section 3.3.3`), record RFC evidence, and update docs/features.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-11 (including AC-6b, AC-7b, AC-8b) has implementation and passing scoped test evidence |
| Correctness | Default path byte-identical to pre-change (AC-3); dataplane flag derives strictly from negotiated wire transform (R-4); rekey and EAP paths preserve negotiated ESN (R-6) |
| RFC compliance | IKE proposals carry zero ESN transforms (AC-9); ESN transform IDs `0`/`1` enforced; malformed SAr2 refused before Child SA install (AC-6b) |
| Naming | YANG `esn-mode` lowercase enum; Go `ESNMode` matches existing enum conventions; behavioral interop scenario names without numeric prefixes |
| Data flow | ESN flows config -> engine negotiation -> `SAParams` -> backend; readback flows backend -> `SAInfo` / `PeerInfo` -> `show` |
| Vendor patch hygiene | `netlink-xfrm-11-state-esn-outbound-zero-window.patch` applies cleanly and is pinned in `netlinkXFRMSeries` |
| Rule: no-workarounds | Outbound XFRM ESN fixed at root cause in netlink patch rather than weakening Linux 6.10+ `ReplayWindow == 0` invariant |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `esn` leaf on both proposal lists + `typedef esn-mode` | `./le yang duplicates check` and `./le test unit pkg path internal/component/ike/ipsec` |
| ESN emission & negotiation (IKE_AUTH, EAP, new child, rekey) | `./le test unit pkg path internal/component/ike/engine` |
| XFRM inbound + outbound ESN install and readback | Linux netns run of `TestXFRMESNInstallAndReadback` + `./le test unit pkg path internal/le/vendorpatch` |
| VPP `USE_ESN` install and readback | `./le test unit pkg path internal/component/ike/dataplane` + live VPP proof (`./le test deployment vpp`) |
| `show vpn ipsec` & `show vpn ipsec dataplane sa` ESN display | `./le test unit pkg path internal/component/ike/cmd` + `test/ipsec/ipsec-sa-show.ci` + `test/ipsec/ipsec-show-dataplane-kernel.ci` |
| strongSwan 6.1.0 interop (all 5 ESN scenarios) | strongSwan interop runner for `esn-extended-only-refused`, `esn-both-offered`, `esn-required-strongswan`, `esn-optional-fallback`, `esn-optional-prefer-strongswan` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | `esn` constrained by YANG enum; unknown/unoffered/missing/duplicate ESN transforms in SAr2 terminate exchange before Child SA install |
| Negotiation integrity | Agreed ESN derives strictly from verified peer selection matching an offered proposal (never raw local config), preventing silent ICV blackholing |
| No key/material leak | ESN is a boolean flag; no new key or secret handling |
| Resource bounds | At most two ESN transforms emitted per ESP proposal; existing `MaxNestingDepth` bounds inbound proposals |

### Failure Routing
| Failure | Route To |
|---------|----------|
| VPP `IpsecSadEntryAddDelV3` returns nonzero retval with `USE_ESN` | R-1 / A-2: inspect VPP v26.06 `ipsec_sa_add_and_lock` flags validation on outbound vs inbound SA |
| Linux netns `XfrmStateAdd` fails on outbound ESN state | R-2 / A-1: inspect `netlink-xfrm-11` `XFRMA_REPLAY_ESN_VAL` encoding against Linux `7.3.0-ze` `verify_newsa_info` |
| strongSwan interop fails on `optional` or `required` | R-3 / R-4: capture IKEv2 SAi2/SAr2 wire payloads and `ip xfrm state` / `swanctl --list-sas` on both peers |
| 3 fix attempts fail | STOP, report exact error and evidence, ask user |

## Design Insights
- Separating `espProposalWire` (multi-transform offers) from `espAnswerWire` (single-transform answers) matches RFC 7296 Section 2.7 cleanly across initial IKE_AUTH, new Child SA, and Child SA rekey.
- Linux 6.10+ `XFRM_SA_DIR_OUT` enforces `replay_window == 0` while `vishvananda/netlink` currently rejects `ESN == true` with `ReplayWindow == 0`; fixing that exact guard in an audited vendor patch (`netlink-xfrm-11`) resolves A-1/R-2 cleanly without compromising anti-replay semantics.
- The 32->64 bit ESN sequence extension participates directly in the ESP ICV; therefore the dataplane flag MUST always reflect the negotiated wire transform rather than local config intent.

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Emit a single ESN transform for `disabled` (`[0]`) / `required` (`[1]`) and two transforms (`[0, 1]`) for `optional` | String-encoded proposal names | Native RFC 7296 Transform Type 5 mechanism; structural and backend-agnostic (original owner decision) |
| `esn` leaf on `ike-group/proposal` is stored and inert | Reject non-disabled IKE `esn` at validation, or omit IKE leaf | Owner chose config symmetry across both proposal types; RFC 7296 forbids ESN in IKE SA proposals, enforced by AC-9 and documented |
| Both XFRM and VPP in one spec, using vendored `govpp/binapi/ipsec` + `ipsec_types` | XFRM first, VPP follow-up; or hand-rolled VPP structs | Owner chose full backend parity; vendored govpp bindings already landed on `main` |
| Negotiate ESN per matched proposal across IKE_AUTH, EAP, new Child SA, and Child SA rekey | Read only `Proposals[0].ESN` | Multi-proposal ESP negotiation and Child SA rekey are live on `main`; matching per proposal avoids drift |
| Lift `vishvananda/netlink` outbound zero-replay-window ESN guard via audited `netlink-xfrm-11` patch | Pass nonzero `ReplayWindow` on outbound SA | Linux 6.10+ forbids nonzero `replay_window` on `XFRM_SA_DIR_OUT`; patching the library guard preserves kernel compatibility |

## Known Limitations
- `esn` on `ike-group/proposal` has no protocol effect: ESN (Transform Type 5) is valid only in AH/ESP proposals (RFC 7296 Section 3.3.2). The leaf is accepted and stored for configuration symmetry only; IKE SA proposals never carry an ESN transform (AC-9).
- IKEv1 is out of scope; ESN here is IKEv2/ESP only.

## RFC Documentation
Add above enforcing code:
- `// RFC 7296 Section 3.3.2: Transform Type 5 (ESN); value 0 = No ESN, value 1 = ESN.`
- `// RFC 7296 Section 3.3.2: ESN transform MUST NOT appear in an IKE SA proposal.`
- `// RFC 4303 Section 3.3.3: 64-bit extended sequence number; high-order 32 bits not transmitted.`

## Checklist
### Goal Gates (MUST pass)
- [ ] AC-1..AC-11, including AC-6b, AC-7b and AC-8b, all demonstrated
- [ ] End-to-End User Stories: every story has a working path and a passing test
- [ ] Wiring Test table complete -- every row has a concrete test name
- [ ] `/ze-review` gate clean (0 BLOCKER, 0 ISSUE)
- [ ] Scoped unit, Linux netns XFRM, live VPP, `.ci`, and strongSwan 6.1.0 interop tests pass
- [ ] Feature code integrated (`internal/*`)
- [ ] Documentation Update Checklist answered Yes/No with source evidence
- [ ] Risks & Assumptions: every A-N confirmed or broken; surviving risks copied to Executive Summary

### Quality Gates (SHOULD pass)
- [ ] RFC constraint comments added and evidence recorded via `./le rfc record`
- [ ] `./le go lint run` clean on every edited package
- [ ] `./le yang duplicates check` passes

### Design
- [ ] No premature abstraction
- [ ] No speculative features
- [ ] Single responsibility per component
- [ ] Explicit > implicit behavior
- [ ] Minimal coupling

### TDD
- [x] Tests written (red -> green)
- [x] Boundary tests for enum and ESN transform values
- [x] Linux netns XFRM integration test and live VPP proof
- [x] strongSwan 6.1.0 interop scenarios (all 5 ESN scenarios green)

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (`e0f57bb6cc`) — Config model & change detection (`internal/component/ike/ipsec`, `test/parse/ipsec-esn-config.ci`):** Added shared `typedef esn-mode` (`disabled`, `optional`, `required`) and `leaf esn` (default `"disabled"`) with distinct descriptions on both `esp-group/proposal` and `ike-group/proposal` (`ze-ipsec-conf.yang`). Added `ESNMode` (`ESNDisabled = 0`, `ESNOptional`, `ESNRequired`), `esnModeNames`, `ESNMode.String`, `ParseESNMode`, `ESPProposal.ESN`, `IKEProposal.ESN`, and resolved-group comparison (`espGroupChanged`, `ikeGroupChanged`) in `IPsecConfig.Changed` (`types.go`, `config.go`). Registered both leaves in `TestVocabularyMatchesModel` (`yang_vocabulary_test.go`) and added `TestParseESNMode`, `TestConfigChangedESN`, `TestParseESPProposalESN`, `TestParseIKEProposalESN`, and `test/parse/ipsec-esn-config.ci`.
- **Phase 2 (`2b540551a2`) — IKEv2 wire emission & negotiation (`internal/component/ike/engine`):** Added `espESNExtended` (`1`) beside `espESNNotExtended` (`0`) in `initiator.go`. Updated `espProposalWire` to emit `[0]` (`ESNDisabled`), `[1]` (`ESNRequired`), or `[0, 1]` (`ESNOptional`) and refuse unrecognized modes, keeping `wireIKEOffer` ESN-free per RFC 7296 Section 3.3.2. Updated `espAnswerWire` (`esp_answer.go`) to pin Transform Type 5 to the single negotiated value (`0` or `1`). Added pure `esnNegotiate`, `matchOfferedESPWithESN`, and `espProposalMatchESN` (`responder.go`) preferring ESN when both sides permit `[0, 1]`. Updated `verifyAcceptedOffer`, `parseAcceptedESPESN`, `esnModeAllows`, `acceptedESPESNConsistent`, and `espConfigForAccepted` (`initiator.go`) to refuse missing, duplicate, unknown, or unoffered ESN selections before install across initial IKE_AUTH, new Child SA, and Child SA rekey. Plumbed `SA.ChildESN` -> `ChildSA.ESN` -> inbound and outbound `dataplane.SAParams.ESN` across `fsm.go`, `responder.go`, `responder_eap.go`, `create_child.go`, `rekey.go`, `child.go`, and `PeerInfo.ChildESN` (`reconcile.go`). Added `esn_negotiation_test.go`.
- **Phase 3 (`f56d05c11b`) — XFRM & VPP dataplane parity + vendorpatch (`internal/component/ike/dataplane`, `internal/le/vendorpatch`, `vendor/github.com/vishvananda/netlink`):** Added `SAParams.ESN` and `SAInfo.ESN` (`dataplane.go`). Wired `state.ESN = p.ESN` in `xfrmStateFromParams` and `ESN: s.ESN` in `saInfoFromState` (`xfrm_linux.go`). Landed and pinned `netlink-xfrm-11-state-esn-outbound-zero-window.patch` (`xfrmStateApplyESN` in `vendor/github.com/vishvananda/netlink/xfrm_state_linux.go`, `netlink_xfrm_patch_test.go`) permitting `XFRM_STATE_ESN` with `ReplayWindow == 0` on `XFRM_SA_DIR_OUT` per Linux v7.3 `verify_replay`/`xfrm_init_replay`. Wired `ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN` in `vppSAFlags` (`vpp.go`) and readback decode in `saInfoFromVPP` (`vpp_readback.go`). Added `TestXFRMESNInstallAndReadback` (`xfrm_esn_integration_linux_test.go`), `TestXFRMStateFromParamsESN`, `TestSAInfoFromStateESN`, `TestVPPSAEntryESNFlag`, `TestVPPSAReadbackESNFlag`, `realVPPESNInstallAndReadback` (`vpp_real_integration_test.go`), and `TestXfrmStateESNOutboundZeroWindow`.
- **Phase 4 (`a8e0d89a7f`) — Operational `show` surface (`internal/component/ike/cmd`):** Added `jsonKeyESN = "esn"` to `saToMap` (`show_ipsec.go`, under `child-sa`) and `saInfoRow` / `cmdShowVPNIPsecDataplaneSA` column order after `replay-window` (`show_dataplane.go`), with unit tests `TestShowIPsecESN` and `TestShowDataplaneSARendersESN`.
- **Phase 5a (`e653d1443c`) — strongSwan 6.1.0 interop (`internal/le/interoplab/ipsec`, `test/interop-ipsec/scenarios/`):** Added `esn-required-strongswan`, `esn-optional-fallback`, and `esn-optional-prefer-strongswan` scenarios and checkers (`esn.go`, `esn_test.go`, `checkers.go`, `helpers.go`) proving bidirectional `ip xfrm state` `flag esn`, strongSwan `swanctl --list-sas` `ESN` token, encrypted traffic, and live Ze `show vpn ipsec | json` + `show vpn ipsec dataplane sa | json` `esn` readback while preserving `esn-extended-only-refused` and `esn-both-offered`.
- **Phase 5b & RFC re-audits (`3058e612cc`, `757ba11733`, Commit A):** Updated `docs/guide/ipsec.md`, `docs/guide/command-reference.md` (closure), `docs/architecture/ike/ipsec-{3,7,8,10,13,14,dataplane-inspection}.md`, `docs/architecture/testing/interop.md`, and 4 `features/ipsec-*.md` declarations; recorded live Linux/VPP/strongSwan proofs in `ipsec-8-ikev2-child-xfrm.md` `## Facts`; re-audited all 11 func-scoped RFC audit verdicts; updated `standards/rfc/short/rfc4302.md` (`RFC4302-2.5.1-1` gap prose) and cleared all tracked citers to this spec; added news fragment `website/changes/fragments/ipsec-12-esn.md`.

### Bugs Found/Fixed
- `IPsecConfig.Changed` (`internal/component/ike/ipsec/types.go`) previously compared only group names on `SiteToSitePeer` and `RemoteAccessConfig`, missing edits inside a referenced `ESPGroup` or `IKEGroup` (such as a proposal's `esn` mode). Fixed with `espGroupChanged`/`ikeGroupChanged` and covered by `TestConfigChangedESN` (`types_test.go`).
- `vishvananda/netlink` `xfrmStateAddOrUpdate` previously rejected `ESN == true` whenever `ReplayWindow == 0`, blocking Linux 6.10+ outbound `XFRM_SA_DIR_OUT` ESN SAs. Fixed at root cause via `netlink-xfrm-11-state-esn-outbound-zero-window.patch` (`xfrmStateApplyESN`) and covered by `TestXfrmStateESNOutboundZeroWindow` + live Linux `7.3.0-ze` `TestXFRMESNInstallAndReadback`.

### Documentation Updates
- Updated in `3058e612cc` and `757ba11733`: `docs/guide/ipsec.md` (`<!-- source: internal/component/ike/ipsec/yang/ze-ipsec-conf.yang -- typedef esn-mode, esp-group proposal esn -->`, `parseESPProposal`, `wireIKEOffer`, `espProposalWire`, `verifyAcceptedOffer`, `acceptedESPESNConsistent`, `installChildDataplane`, `saToMap`, `saInfoRow`), `docs/architecture/ike/ipsec-3-data-model.md`, `ipsec-7-ikev2-engine.md`, `ipsec-8-ikev2-child-xfrm.md` (including live proof `## Facts`), `ipsec-10-cli-diag.md`, `ipsec-13-rekey-wire.md`, `ipsec-14-responder.md`, `ipsec-dataplane-inspection.md`, `docs/architecture/testing/interop.md`, and `features/{ikev2-engine,ipsec-data-model,ipsec-cli-and-diagnostics,ipsec-interop-testing}.md` (all `Doc review` renewed `2026-12-27`).
- Updated in Commit A: `docs/guide/command-reference.md` (added `child-sa.esn` and `dataplane sa` `esn` with `<!-- source: internal/component/ike/cmd/show_ipsec.go -- virtualIPText, saToMap -->`), `standards/rfc/short/rfc4302.md` (`RFC4302-2.5.1-1` gap text updated + `./le rfc update` run with zero diff on `docs/features/rfc-status.md`), `website/changes/fragments/ipsec-12-esn.md`, and repointed citers `spec-ike-post-quantum.md` and `spec-ike-responder-refuses-esn-in-ike-sa-proposal.md`.
- `./le doc check all`: 0 failures in any file touched by `spec-ipsec-12-esn` (the only failures in the shared checkout are an unrelated dirty anchor in `docs/guide/configuration.md` pointing to `listen_override.go` and two pre-existing journal `CAPTURE UNRESOLVED` lines). `./le doc ste check file` passed on all 13 Phase 5b files and `docs/guide/command-reference.md`.
- Public pages (`website/changes/fragments/ipsec-12-esn.md`): `feature: ikev2-engine`; `pages: docs/guide/ipsec.md, docs/guide/command-reference.md, docs/architecture/testing/interop.md`; `compare: none: no comparison page lists ESN`; `checked: website/compare/nos/security.md, website/labs/ipsec-interop/index.html, website/use-cases/site-to-site-vpn/index.md` (plus `docs/guide/configuration.md`, `docs/guide/policy-routing.md`, and the 9 `policy-address-group` guides checked against the change with zero stale claims).
- Wiki pages left behind until the next `/ze-doc-update` wiki sync: `ipsec.md` (follows `docs/guide/ipsec.md`, per `./le doc pages list spec ipsec-12-esn`).

### Deviations from Plan
- **Test naming in TDD Plan:** Initiator ESN mode tests were added in `TestInitiatorParseAgreedESNModes` (`esn_negotiation_test.go`) alongside the preserved RFC-tagged `TestInitiatorParseAgreedESN` (`rfc7296_esn_test.go`, untouched so zero RFC proof records staled). Responder and Child SA rekey ESN coverage live in `TestResponderNegotiatesESN` (covering IKE_AUTH, EAP stashing, new Child SA, and Child SA rekey) and `TestInstallChildSAESNFlag` (covering initial Child SA + full initiator->responder->initiator Child SA rekey). Dataplane `show` tests were split cleanly into `TestShowIPsecESN` (`show_ipsec_test.go`) and `TestShowDataplaneSARendersESN` (`show_dataplane_test.go`). Vendor patch pinning extends `TestNetlinkXFRMPatchApplied` (the actual test name in `netlink_xfrm_patch_test.go`).
- **Live `show` ESN end-to-end assertions:** Existing `test/ipsec/ipsec-sa-show.ci` and `test/ipsec/ipsec-show-dataplane-kernel.ci` remained green untouched; live daemon `show vpn ipsec | json` (`child-sa.esn`) and `show vpn ipsec dataplane sa | json` (`esn`) assertions for both `true` and `false` run inside all three strongSwan ESN interop checkers (`requireZeChildESN` and `requireZeDataplaneESN` in `internal/le/interoplab/ipsec/esn.go`) as well as unit tests `TestShowIPsecESN` and `TestShowDataplaneSARendersESN`.
- **Row 16 unchanged pages:** `docs/config-reference.md`, `docs/contributing/patching-the-standard-library.md`, `docs/architecture/linux-limitations.md`, `docs/guide/vpp.md`, and `docs/guide/production-diagnostics.md` were checked against source and needed no edits (none enumerated `netlink-xfrm-01..10` or made any ESN-contradicting claim; `linux-limitations.md` delegates the netlink patch list to `ipsec-8-ikev2-child-xfrm.md`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 5b updated `docs/guide/ipsec.md` and `docs/architecture/ike/ipsec-dataplane-inspection.md` for `esn` readback but left `docs/guide/command-reference.md` listing `show vpn ipsec dataplane sa` fields without `esn` | `docs/guide/command-reference.md` is an owed published page whose `show vpn ipsec dataplane sa` paragraph enumerates the SA columns (`replay window, byte and packet counters`) | `/ze-close` Step 4 public-pages audit of `docs/guide/command-reference.md` | Repaired `docs/guide/command-reference.md` in Commit A (`child-sa.esn` and `esn` column) and listed it under `pages:` in `website/changes/fragments/ipsec-12-esn.md` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. Config surface (`typedef esn-mode`, `leaf esn` on ESP & IKE proposals, `IPsecConfig.Changed`, vocabulary parity) | Done | `internal/component/ike/ipsec/yang/ze-ipsec-conf.yang`, `types.go`, `config.go`, `yang_vocabulary_test.go` | Shared typedef, distinct leaf descriptions, resolved-group diff |
| 2. Wire negotiation (initial IKE_AUTH, EAP, new Child SA, Child SA rekey, fail-closed SAr2, IKE ESN-free) | Done | `internal/component/ike/engine/{initiator,esp_answer,responder,fsm,sa,child,create_child,rekey}.go` | Default `[0]` byte-identical; `optional` prefers `1` |
| 3. Dataplane XFRM + VPP parity + `netlink-xfrm-11` | Done | `internal/component/ike/dataplane/{dataplane,xfrm_linux,vpp,vpp_readback}.go`, `vendor/github.com/vishvananda/netlink/xfrm_state_linux.go`, `internal/le/vendorpatch/` | Proven live on Linux `7.3.0-ze` netns and patched VPP v26.06 |
| 4. Operational readback (`show vpn ipsec`, `show vpn ipsec dataplane sa`) | Done | `internal/component/ike/engine/reconcile.go`, `internal/component/ike/cmd/{show_ipsec,show_dataplane}.go` | Additive `child-sa.esn` and `esn` column/JSON key |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestParseESNMode`, `TestParseESPProposalESN`, `TestVocabularyMatchesModel`, `test/parse/ipsec-esn-config.ci` | `disabled`/`optional`/`required`, zero=`ESNDisabled`, invalid refused |
| AC-2 | Done | `TestParseIKEProposalESN`, `TestVocabularyMatchesModel`, `test/parse/ipsec-esn-config.ci` | Stored on `IKEProposal.ESN`, inert on wire |
| AC-3 | Done | `TestBuildWireESPProposalsESN` (`disabled`), existing `rfc7296_esn_test.go`, `esn-both-offered` | Emits single ESN transform ID `0` |
| AC-4 | Done | `TestBuildWireESPProposalsESN` (`required`), `esn-required-strongswan` | Emits single ESN transform ID `1` |
| AC-5 | Done | `TestBuildWireESPProposalsESN` (`optional`), `esn-optional-fallback`, `esn-optional-prefer-strongswan` | Emits `[0, 1]` in one proposal |
| AC-6 | Done | `TestInitiatorParseAgreedESNModes`, `TestInstallChildSAESNFlag` | Initial IKE_AUTH, new Child SA, and Child SA rekey plumb `SAParams.ESN` in+out |
| AC-6b | Done | `TestInitiatorParseAgreedESN`, `TestInitiatorParseAgreedESNModes` (incl. `create-child` and `child-rekey` refusal subtests) | Missing/duplicate/unknown/unoffered/cross-mixed ESN refused with `errAcceptedOfferESN`, 0 SAs installed |
| AC-7 | Done | `TestESNNegotiate`, `TestESPAnswerWireESN`, `TestResponderNegotiatesESN` (IKE_AUTH, EAP, new-child, rekey), `esn-optional-prefer-strongswan` | Prefers `1` over `[0, 1]`, echoes single transform |
| AC-7b | Done | `TestESNNegotiate`, `TestResponderNegotiatesESN`, `esn-extended-only-refused`, `esn-both-offered` | Disjoint ESN modes return `ErrNoProposalChosen`, 0 Child SAs installed |
| AC-8 | Done | `TestXFRMStateFromParamsESN`, `TestSAInfoFromStateESN`, `TestXfrmStateESNOutboundZeroWindow`, `TestNetlinkXFRMPatchApplied`, live `TestXFRMESNInstallAndReadback` | Inbound (`ReplayWin: 64`) and outbound (`ReplayWin: 0`) `flag esn` installed and read back |
| AC-8b | Done | `TestVPPSAEntryESNFlag`, `TestVPPSAReadbackESNFlag`, live VPP v26.06 `realVPPESNInstallAndReadback` | `IPSEC_API_SAD_FLAG_USE_ESN` installed and read back on both directions |
| AC-9 | Done | `TestBuildWireIKEProposalsNoESN` (`disabled`, `optional`, `required`) | `wireIKEOffer` emits zero Transform Type 5 entries |
| AC-10 | Done | `TestConfigChangedESN` (`ipsec/types_test.go`), `peerConfigChanged` (`engine/reconcile.go`) | Proposal `esn` edits mark affected peers changed; unaffected peers untouched |
| AC-11 | Done | Live strongSwan 6.1.0 interop: `esn-required-strongswan`, `esn-optional-fallback`, `esn-optional-prefer-strongswan`, `esn-extended-only-refused`, `esn-both-offered` | All 5 scenarios PASS with bidirectional ESP traffic and CLI/XFRM readback |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestParseESNMode` | Done | `internal/component/ike/ipsec/types_test.go` | PASS |
| `TestParseESPProposalESN` | Done | `internal/component/ike/ipsec/config_test.go` | PASS |
| `TestParseIKEProposalESN` | Done | `internal/component/ike/ipsec/config_test.go` | PASS |
| `TestVocabularyMatchesModel` | Done | `internal/component/ike/ipsec/yang_vocabulary_test.go` | Extended for both `esn` leaves; PASS |
| `TestConfigChangedESN` | Done | `internal/component/ike/ipsec/types_test.go` | PASS |
| `TestBuildWireESPProposalsESN` | Done | `internal/component/ike/engine/esn_negotiation_test.go` | PASS |
| `TestBuildWireIKEProposalsNoESN` | Done | `internal/component/ike/engine/esn_negotiation_test.go` | PASS |
| `TestESPAnswerWireESN` | Done | `internal/component/ike/engine/esn_negotiation_test.go` | PASS |
| `TestESNNegotiate` + `TestResponderNegotiatesESN` | Done | `internal/component/ike/engine/esn_negotiation_test.go` | Covers pure matrix + IKE_AUTH/EAP/new-child/rekey; PASS |
| `TestInitiatorParseAgreedESN` + `TestInitiatorParseAgreedESNModes` | Done | `internal/component/ike/engine/rfc7296_esn_test.go`, `esn_negotiation_test.go` | Preserved RFC test + added full mode/rekey/new-child tests; PASS |
| `TestInstallChildSAESNFlag` (incl. rekey) | Done | `internal/component/ike/engine/esn_negotiation_test.go` | Covers initial + rekey ESN + `PeerSession.Info().ChildESN`; PASS |
| `TestVPPSAEntryESNFlag` & `TestVPPSAReadbackESNFlag` | Done | `internal/component/ike/dataplane/vpp_sa_flags_test.go`, `vpp_readback_test.go` | PASS |
| `TestNetlinkXFRMPatchApplied` (plan: `TestNetlinkXFRMPatchesApplyCleanly`) | Done | `internal/le/vendorpatch/netlink_xfrm_patch_test.go` | Extended `netlinkXFRMSeries` with `netlink-xfrm-11`; PASS |
| `TestShowIPsecESN` & `TestShowDataplaneSARendersESN` | Done | `internal/component/ike/cmd/show_ipsec_test.go`, `show_dataplane_test.go` | PASS |
| `TestXFRMESNInstallAndReadback` | Done | `internal/component/ike/dataplane/xfrm_esn_integration_linux_test.go` | PASS on Linux `7.3.0-ze` netns (87.0s) |
| `ipsec-esn-config` | Done | `test/parse/ipsec-esn-config.ci` | 5/5 PASS under `stress-repro` |
| Live VPP deployment proof (`realVPPESNInstallAndReadback`) | Done | `internal/component/ike/dataplane/vpp_real_integration_test.go` | PASS on live VPP v26.06 (`readback-ok sas=5 policies=22`) |
| 5 strongSwan 6.1.0 ESN interop scenarios | Done | `test/interop-ipsec/scenarios/esn-*/`, `internal/le/interoplab/ipsec/esn.go` | 5/5 PASS live on `Rex Claude` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/ike/ipsec/{yang/ze-ipsec-conf.yang,types.go,config.go,*_test.go}` | Done | Landed in `e0f57bb6cc` |
| `internal/component/ike/engine/{initiator,esp_answer,responder,fsm,sa,child,create_child,rekey,reconcile}.go`, `esn_negotiation_test.go` | Done | Landed in `2b540551a2` (marker cleanup `757ba11733`) |
| `internal/component/ike/dataplane/{dataplane,xfrm_linux,vpp,vpp_readback}.go`, `*_test.go` | Done | Landed in `f56d05c11b` |
| `internal/le/vendorpatch/{netlink_xfrm_patch_test.go,patches/netlink-xfrm-11-state-esn-outbound-zero-window.patch}` & `vendor/github.com/vishvananda/netlink/xfrm_state_*` | Done | Landed in `f56d05c11b` |
| `internal/component/ike/cmd/{show_ipsec,show_dataplane}*.go` | Done | Landed in `a8e0d89a7f` |
| `internal/le/interoplab/ipsec/{checkers,helpers,esn,esn_test}.go` & `test/interop-ipsec/scenarios/esn-*/` | Done | Landed in `e653d1443c` |
| `test/parse/ipsec-esn-config.ci` | Done | Landed in `e0f57bb6cc` |
| Docs, features, RFC re-audits, news fragment | Done | Landed in `3058e612cc`, `757ba11733`, and Commit A |

### Audit Summary
- **Total items:** 36 (4 task requirements, 14 ACs, 18 test deliverables)
- **Done:** 36
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 naming/location adjustments recorded in Deviations from Plan (zero scope loss)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| 1. Config surface (`esn` on ESP & IKE proposals, YANG enum, `IPsecConfig.Changed`) | functional `.ci` + unit | `test/parse/ipsec-esn-config.ci` (5/5 PASS under `stress-repro`), `./le doc yang-contract help-shape` PASS, `internal/component/ike/ipsec` (`TestParseESNMode`, `TestParseESPProposalESN`, `TestParseIKEProposalESN`, `TestVocabularyMatchesModel`, `TestConfigChangedESN`) PASS (14.1s) |
| 2. IKEv2 ESN negotiation across initial IKE_AUTH, EAP, new Child SA, and Child SA rekey (fail-closed SAr2, IKE ESN-free) | unit (`-race`) + strongSwan interop | `internal/component/ike/engine` full suite `-race` PASS (130.7s: `TestBuildWireESPProposalsESN`, `TestBuildWireIKEProposalsNoESN`, `TestESPAnswerWireESN`, `TestESNNegotiate`, `TestInitiatorParseAgreedESN`, `TestInitiatorParseAgreedESNModes`, `TestResponderNegotiatesESN`, `TestInstallChildSAESNFlag`) + 5/5 strongSwan 6.1.0 interop scenarios PASS |
| 3. XFRM & VPP dataplane ESN parity + outbound zero-window Linux 6.10+ install | Linux netns integration + live VPP v26.06 deployment + vendorpatch | Linux `7.3.0-ze` netns `TestXFRMESNInstallAndReadback` PASS (87.0s, inbound `ReplayWin=64` + outbound `ReplayWin=0` `ESN=true` readback); `./le test unit pkg vendor-patches` PASS (47.0s); live VPP v26.06 `./le test deployment vpp scenario ipsec` (`realVPPESNInstallAndReadback`) PASS (`readback-ok sas=5 policies=22 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144`) |
| 4. Operational readback (`show vpn ipsec`, `show vpn ipsec dataplane sa`) & strongSwan interop | unit + live strongSwan interop CLI checks | `internal/component/ike/cmd` (`TestShowIPsecESN`, `TestShowDataplaneSARendersESN`) PASS (10.3s); live strongSwan 6.1.0 `esn-required-strongswan` (41s), `esn-optional-fallback` (49s), `esn-optional-prefer-strongswan` (1m12s), `esn-extended-only-refused` (17s), `esn-both-offered` (29s) all PASS with `requireZeChildESN` and `requireZeDataplaneESN` verifying live `child-sa.esn` and `dataplane sa` `esn` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope items completed | none |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/ipsec-12-esn-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | `review_gate: OK (38 code files, clean, hashes match tmp/review/ipsec-12-esn-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md)` |
| Rounds | 1 |
| Reviewer lenses used | 3 independent inline lenses in fresh closer context: (1) Logic + Wiring + RFC 7296/4303/4301 compliance, (2) Security + Edge Cases + Ze Go Style 7-question pass, (3) Spec Completeness + 97 Design-Documents verdicts + Public Pages audit |

### Run 1 (independent `/ze-close` reviewer)
- Automated pre-checks: `./le spec design check` (`ready to present`, RC=0); `./le test weakened check base 4ecb261411~1` (clean over 34 changed test files, RC=0); `./le repo check` (0 issues in any `spec-ipsec-12-esn` file); `./le doc check all` (0 issues in any `spec-ipsec-12-esn` file).
- Style pass (`docs/contributing/ze-go-style.md` 7 questions): ran across all changed Go files — 0 peer-reachable `panic()`, all loops bounded, concept-named identifiers, no new goroutines/lifecycles, zero-value `ESNDisabled` matches YANG default with explicit refusing `default:` in every `ESNMode` switch, minimal return types.
- Code/RFC/Security findings: **0 BLOCKER, 0 ISSUE, 0 NOTE**.
- Documentation gap found & repaired inline (Mistake Log row 1): `docs/guide/command-reference.md` omitted `esn` in the `show vpn ipsec dataplane sa` field list and `child-sa.esn` note; repaired in Commit A (`./le doc ste check file` PASS).

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE (doc) | `show vpn ipsec dataplane sa` field list omitted `esn` on owed page | `docs/guide/command-reference.md` | Updated `show vpn ipsec` and `show vpn ipsec dataplane sa` descriptions in Commit A |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/parse/ipsec-esn-config.ci` | Yes | `-rw-r--r--@ 3677 27 Dec 13:33 test/parse/ipsec-esn-config.ci` |
| `internal/component/ike/engine/esn_negotiation_test.go` | Yes | `-rw-r--r--@ 24757 27 Dec 14:38 internal/component/ike/engine/esn_negotiation_test.go` |
| `internal/component/ike/dataplane/xfrm_esn_integration_linux_test.go` | Yes | `-rw-r--r--@ 4082 27 Dec 13:35 internal/component/ike/dataplane/xfrm_esn_integration_linux_test.go` |
| `internal/le/vendorpatch/patches/netlink-xfrm-11-state-esn-outbound-zero-window.patch` | Yes | `-rw-r--r--@ 7839 27 Dec 13:32 internal/le/vendorpatch/patches/netlink-xfrm-11-state-esn-outbound-zero-window.patch` |
| `vendor/github.com/vishvananda/netlink/xfrm_state_esn_outbound_linux_test.go` | Yes | `-rw-r--r--@ 3731 27 Dec 13:32 vendor/github.com/vishvananda/netlink/xfrm_state_esn_outbound_linux_test.go` |
| `internal/le/interoplab/ipsec/esn.go` & `esn_test.go` | Yes | `-rw-r--r--@ 9815 esn.go`, `-rw-r--r--@ 14792 esn_test.go` |
| `test/interop-ipsec/scenarios/esn-{required-strongswan,optional-fallback,optional-prefer-strongswan}/{ze.conf,swanctl.conf}` | Yes | All 6 scenario files present (`644..1253` bytes, verified via `ls -la`) |
| `website/changes/fragments/ipsec-12-esn.md` | Yes | `-rw-r--r--@ 1892 27 Dec 14:53 website/changes/fragments/ipsec-12-esn.md` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `esp-group/proposal/esn` parses `disabled`/`optional`/`required`, absent -> `ESNDisabled`, invalid refused | Source verified: `ze-ipsec-conf.yang` `typedef esn-mode`, `ipsec/config.go` `parseESPProposal`, `ipsec/types.go` `ParseESNMode`; `internal/component/ike/ipsec` PASS (14.1s), `test/parse/ipsec-esn-config.ci` 5/5 PASS |
| AC-2 | `ike-group/proposal/esn` parses and stores on `IKEProposal.ESN` | Source verified: `ipsec/config.go` `parseIKEProposal`, `ipsec/types.go` `IKEProposal.ESN`; `TestParseIKEProposalESN` & `test/parse/ipsec-esn-config.ci` PASS |
| AC-3 | `disabled` emits `[0]` byte-identical | Source verified: `engine/initiator.go` `espProposalWire` `case ipsec.ESNDisabled`; `TestBuildWireESPProposalsESN` & `esn-both-offered` PASS |
| AC-4 | `required` emits `[1]` | Source verified: `engine/initiator.go` `espProposalWire` `case ipsec.ESNRequired`; `TestBuildWireESPProposalsESN` & `esn-required-strongswan` PASS |
| AC-5 | `optional` emits `[0, 1]` | Source verified: `engine/initiator.go` `espProposalWire` `case ipsec.ESNOptional`; `TestBuildWireESPProposalsESN` & `esn-optional-fallback` PASS |
| AC-6 | Accepted `1` propagates to `SA.ChildESN`, `ChildSA.ESN`, and inbound+outbound `SAParams.ESN` | Source verified: `fsm.go` `handleAuthResponse`, `create_child.go` `applyChildCreateResponse`, `rekey.go` `applyChildRekeyResponse`, `child.go` `installChildDataplane`; `TestInstallChildSAESNFlag` PASS |
| AC-6b | Missing/duplicate/unknown/unoffered ESN in SAr2 refused before install | Source verified: `engine/initiator.go` `parseAcceptedESPESN`, `acceptedESPESNConsistent`, `espConfigForAccepted`, `verifyAcceptedOffer` + `answeredESPSPI` enforcing 1 proposal; `TestInitiatorParseAgreedESN` & `TestInitiatorParseAgreedESNModes` PASS |
| AC-7 | Responder `optional` prefers `1` on `[0, 1]` across IKE_AUTH, EAP, new child, rekey | Source verified: `engine/responder.go` `esnNegotiate`, `selectResponderESP`, `responder_eap.go` `startResponderEAP`, `create_child.go` `selectNewChildESP`, `rekey.go` `respondChildRekey`, `esp_answer.go` `espAnswerWire`; `TestESNNegotiate`, `TestResponderNegotiatesESN`, `esn-optional-prefer-strongswan` PASS |
| AC-7b | Disjoint ESN modes refused with `ErrNoProposalChosen` | Source verified: `engine/responder.go` `esnNegotiate`, `espProposalMatchESN`; `TestResponderNegotiatesESN`, `esn-extended-only-refused` (17s), `esn-both-offered` (29s) PASS |
| AC-8 | XFRM installs and reads back inbound (`ReplayWin: 64`) & outbound (`ReplayWin: 0`) `ESN: true` | Source verified: `dataplane/xfrm_linux.go` `xfrmStateFromParams` & `saInfoFromState`, `vendor/github.com/vishvananda/netlink/xfrm_state_linux.go` `xfrmStateApplyESN`; Linux `7.3.0-ze` netns `TestXFRMESNInstallAndReadback` PASS (87.0s) |
| AC-8b | VPP sets `IPSEC_API_SAD_FLAG_USE_ESN` and reads back `SAInfo.ESN` | Source verified: `dataplane/vpp.go` `vppSAFlags`, `dataplane/vpp_readback.go` `saInfoFromVPP`; `TestVPPSAEntryESNFlag`, `TestVPPSAReadbackESNFlag`, live VPP v26.06 `realVPPESNInstallAndReadback` PASS |
| AC-9 | IKE proposals carry zero ESN transforms for every `ESNMode` | Source verified: `engine/initiator.go` `wireIKEOffer`; `TestBuildWireIKEProposalsNoESN` PASS |
| AC-10 | Proposal `esn` change marks affected peers changed | Source verified: `ipsec/types.go` `IPsecConfig.Changed` (`espGroupChanged`, `ikeGroupChanged`), `engine/reconcile.go` `peerConfigChanged`; `TestConfigChangedESN` PASS |
| AC-11 | strongSwan 6.1.0 ESN interop passes end-to-end with traffic | Source verified: `internal/le/interoplab/ipsec/esn.go` & `test/interop-ipsec/scenarios/esn-*/`; all 5 scenarios PASS live on `Rex Claude` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze config validate` with `esp-group`/`ike-group` `proposal esn` (`disabled`/`optional`/`required` + invalid enum refusal) | `test/parse/ipsec-esn-config.ci` | Read in full: seq=1 accepts all 3 modes on both proposal lists, seq=2/3 refuse `yes`/`enable` with `config-yang-enum`; 5/5 PASS under `stress-repro` |
| `show vpn ipsec` & `show vpn ipsec dataplane sa` reachability | `test/ipsec/ipsec-sa-show.ci`, `test/ipsec/ipsec-show-dataplane-kernel.ci` | Read in full; unprivileged `test/ipsec/*-show.ci` 4/4 PASS (1.2s), live `esn` readback verified end-to-end in `esn-required-strongswan`, `esn-optional-fallback`, and `esn-optional-prefer-strongswan` (`requireZeChildESN` + `requireZeDataplaneESN`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Live Linux `7.3.0-ze` netns `TestXFRMESNInstallAndReadback` PASS (87.0s) and strongSwan `esn-required-strongswan` PASS (41s) prove Linux `7.3.0-ze` accepts outbound `XFRM_SA_DIR_OUT` with `XFRM_STATE_ESN` + `XFRMA_REPLAY_ESN_VAL(BmpLen=0, ReplayWindow=0)` via `netlink-xfrm-11` (`xfrmStateApplyESN`) |
| A-2 | confirmed | Live VPP v26.06 `./le test deployment vpp scenario ipsec` (`realVPPESNInstallAndReadback`) PASS (`readback-ok sas=5 policies=22 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144`) confirms `IPSEC_API_SAD_FLAG_USE_ESN` installs and reads back on outbound SAs without `USE_ANTI_REPLAY` |
| A-3 | confirmed | Multi-proposal ESP negotiation verified active on `main` (`wireESPOffer`, `matchOfferedESPWithESN`, `verifyAcceptedOffer`) |
| A-4 | confirmed | All 5 strongSwan 6.1.0 ESN interop scenarios PASS live on `Rex Claude` (`esn-extended-only-refused`, `esn-both-offered`, `esn-required-strongswan`, `esn-optional-fallback`, `esn-optional-prefer-strongswan`) |
| A-5 | confirmed | `TestBuildWireESPProposalsESN` (`optional` -> `[0, 1]`) plus live `esn-optional-fallback` (49s) and `esn-optional-prefer-strongswan` (1m12s) prove strongSwan 6.1.0 accepts two ESN transforms in one proposal |
| A-6 | confirmed | Fixed `IPsecConfig.Changed` (`ipsec/types.go` `espGroupChanged`, `ikeGroupChanged`) alongside existing `peerConfigChanged` (`engine/reconcile.go`); verified by `TestConfigChangedESN` PASS |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature declarations (`features/ipsec-{data-model,cli-and-diagnostics,interop-testing}.md`, `features/ikev2-engine.md`) | Read all 4 in full; `Doc review` renewed `2026-12-27`, anchors match producing symbols (`3058e612cc`) | Yes |
| User guide (`docs/guide/ipsec.md`, `docs/guide/command-reference.md`) | Verified `esn` syntax, inert IKE note, fail-closed SAr2, `child-sa.esn`, and `dataplane sa` `esn` against `ze-ipsec-conf.yang`, `initiator.go`, `show_ipsec.go`, `show_dataplane.go`; STE check PASS | Yes |
| Architecture & interop docs (`docs/architecture/ike/ipsec-{3,7,8,10,13,14,dataplane-inspection}.md`, `docs/architecture/testing/interop.md`) | Verified against Phase 1-5a code diffs and live `## Facts` (`3058e612cc`, `757ba11733`); STE check PASS | Yes |
| RFC summaries (`standards/rfc/short/rfc4302.md`, `rfc4303.md`, `rfc7296.md`, 11 re-audits) | Updated `RFC4302-2.5.1-1` gap prose and cleared spec path; ran `./le rfc update` (clean); 11 func-scoped re-audits landed in `757ba11733` | Yes |
| Owed unchanged public pages (`website/compare/nos/security.md`, `website/labs/ipsec-interop/index.html`, `website/use-cases/site-to-site-vpn/index.md`, plus `docs/guide/configuration.md`, `docs/guide/policy-routing.md`) | Read each against the change; zero stale or contradicted claims; owed website/comparison pages listed under `checked:` in `website/changes/fragments/ipsec-12-esn.md`; wiki follower `ipsec.md` reported | Yes |
| No comparison/SDK/plugin/metrics/API updates required | Grepped `docs/comparison.md`, `website/compare/`, `pkg/`, `internal/plugins/`; zero ESN rows or cross-package surfaces touched | Yes |
