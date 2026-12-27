# Spec: ipsec-vpp-dataplane-readback

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | VPP IPsec activation/readback is an additional backend capability; retain the recorded permission to release XFRM-only and existing safe refusals. |
| Scope | protocol, cli |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Owner | IKE component, VPP dataplane readback |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Implement VPP Security Association Database (SAD) and Security Policy Database
(SPD) enumeration behind `Dataplane.ListSAs` and `Dataplane.ListPolicies`.
The existing public inspection commands (`show vpn ipsec dataplane sa`, its
`spi` selector, `show vpn ipsec dataplane policy`, `show vpn ipsec dataplane
drift`) and their consumers (`show vpn ipsec` counters, `ObserveDataplane` /
health drift, and `ze_ipsec_dataplane_*` metrics) must report what VPP holds.
Install-time bookkeeping cannot supply that answer.

This spec owns the VPP readback feature inherited from the inspection spec's
2026-08-02 deferral row (`spec-ipsec-dataplane-inspection`, under
`Work Inherited From a Deferral Row`).

### Requested Outcome

| ID | Condition | Required outcome |
|----|-----------|------------------|
| O-1 | VPP holds SAs and policies | `ListSAs` and `ListPolicies` enumerate VPP state, including entries Ze did not install; an empty result means the completed read found no matching entries. |
| O-2 | Operator runs `show vpn ipsec dataplane sa` (with optional `spi`) or `show vpn ipsec dataplane policy` | Existing public commands and structured output expose the VPP records through the shared handlers. |
| O-3 | Drift, health, SA counters, and dataplane metrics consume VPP readback | Each reports measured state or explicit unknown/error state; missing records, failed observations, and measured zero remain distinct. |
| O-4 | VPP reply contains key material | Only algorithm metadata and key lengths enter public records; key bytes never reach command output, JSON, logs, error text, or diagnostic artifacts. |
| O-5 | VPP cannot supply a field or requested filter | Report unsupported or unknown semantics explicitly; never invent zero counters, unlimited lifetimes, interface IDs, ownership, or timestamps. |
| O-6 | VPP connection, dump, or required counter read fails | Preserve the failure; never publish partial enumeration as a complete successful table or retain stale clean metrics. |
| O-7 | Foreign policies contain ranges or dispositions outside Ze's install subset | Preserve their meaning or return a truthful unsupported result; never widen selectors, substitute an action, or silently omit entries. |
| O-8 | SAs change during rekey or external removal | Preserve the shared observation contract and identity-qualified joins; a policy referencing an absent SA remains visible independently of the SAD. |

## Ownership and Inherited Work

| Boundary | Ownership |
|----------|-----------|
| VPP SAD/SPD enumeration, record conversion, VPP `/net/ipsec/sa` stats read, and readback consumers | This spec |
| XFRM inspection and its proof | The existing inspection work, documented in `docs/architecture/ike/ipsec-dataplane-inspection.md` |
| Operator selection of the IPsec backend | `plan/post-release/features/spec-ipsec-dataplane-selector.md` |
| Supplying the VPP policy interface and correcting the resulting rekey lifecycle | `spec-ipsec-vpp-policy-interface` (closed) |
| Real-VPP dual-form ESP reception proof | `spec-ipsec-vpp-dual-form-proof` (closed) |

The related specs retain their scope. XFRM output semantics, XFRM installation
behavior, and `vppBackend.SACountersSupported()` volume-lifetime refusal remain
unchanged. This spec adds no new command namespace and does not replace the
IKE engine's belief view.

## Required Reading

- [ ] `ai/doors/system.md`
  → Constraint: Keep `ze_vpp` compile-tag boundaries intact; never import `internal/le` from product code; shared commands keep one handler and answer through `plugin.Map` + `command.ApplyPipes`.
- [ ] `internal/component/ike/README.md` and `docs/architecture/ike/README.md`
  → Constraint: `internal/component/ike/dataplane` stays ungated outside `ze_ike`, with VPP files gated under `ze_vpp`.
- [ ] `internal/component/vpp/README.md` and `docs/architecture/vpp-host-tuning.md`
  → Constraint: All VPP stats-segment reads MUST go through the process-witness-verified, generation-bound `runtimeStats` lease (`internal/component/vpp`), never by opening an unpinned socket.
- [ ] `docs/architecture/ike/ipsec-dataplane-inspection.md`
  → Constraint: Failed reads remain errors (never empty tables); `show vpn ipsec` emits null counters with `counters-known: false` on failed or changing observations; drift is compared one-way by destination-qualified `SAIdentity`; Prometheus gauges clear every series when read fails.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`
  → Constraint: VPP `ipsec_sa_v5_dump` carries `anti_replay_window_size` (whereas `replay_window` on v3/v4/v5 is a 64-bit bitmap) and `stat_index` into `/net/ipsec/sa`; `ipsec_spd_interface_dump` emits 0-based `spd_index` rather than `spd_id`; VPP inbound SPD entries store packet destination in `Local` and source in `Remote`; VPP priority sign is negated relative to Ze.
- [ ] `docs/research/vpp-deployment-reference.md`
  → Constraint: VPP stats connections pin the API peer witness before mapping shared memory (`connectStats`), and retired API generations are refused on every read.
- [ ] `internal/le/README.md`, `docs/architecture/le-tooling.md`, and `docs/architecture/testing/interop.md`
  → Constraint: Real-VPP proof extends `./le test deployment vpp scenario ipsec` (`internal/le/test/deployment/vppevidencerun.go`) and its `ze_vpp && integration` test binary rather than creating a parallel VPP container.

**Key insights:**
- VPP v26.06 `ipsec_sa_v5_dump` (`send_ipsec_sa_v5_details`, `src/vnet/ipsec/ipsec_api.c`) is present in both pinned VPP v26.06 (`c3200b88dc`) and vendored GoVPP v0.13.0 (`vendor/go.fd.io/govpp/binapi/ipsec/ipsec.ba.go`). Unlike v3 (whose `ReplayWindow` is a 64-bit sliding bitmap), v5 carries `Entry.AntiReplayWindowSize` directly alongside `StatIndex` into `/net/ipsec/sa` (`vlib_combined_counter_main_t ipsec_sa_counters`).
- `processStatsConnection` (`internal/component/vpp/process_transport.go`) already opens and pins `*statsclient.StatsClient` to the VPP API peer witness; retaining that `adapter.StatsAPI` handle inside `processStatsConnection` allows `runtimeStats` to read `^/net/ipsec/sa$` under its mutex and generation fence with zero new sockets or mmaps.
- VPP has no XFRM `if_id` (`SAInfo.IfID` stays `0`, `ListSAs(ifID != 0)` returns `ErrNotSupported`), no hard byte/packet limits (`SAInfo.LimitsUnknown = true` -> null in JSON/table rather than `0`), and no add/use timestamps (`AddedAt`/`UsedAt` zero -> empty string).
- VPP SPD entries store inclusive IP and port ranges (`IpsecSpdEntry`) and four actions (`BYPASS`, `DISCARD`, `PROTECT`, `RESOLVE`). Exact CIDR prefixes and exact/any ports map onto `PolicyInfo.Src`/`Dst`/`SrcPort`/`DstPort`; non-CIDR foreign IP ranges, non-exact/non-any port ranges, and `RESOLVE` are preserved losslessly via `PolicyInfo.SrcRange`/`DstRange`/`SrcPortRange`/`DstPortRange` and `SPActionResolve` so foreign entries are never widened, substituted, or silently omitted.

## Current Behavior

Source inspection on 2026-12-27 established:

| Producer | Verified behavior |
|----------|-------------------|
| `internal/component/ike/dataplane/vpp.go`, `vppBackend.ListSAs` | Returns `nil, ErrNotSupported` without enumerating VPP's SAD. |
| `internal/component/ike/dataplane/vpp_policy.go`, `vppBackend.ListPolicies` | Returns `nil, ErrNotSupported` without enumerating VPP's SPDs. |
| `internal/component/ike/dataplane/vpp.go`, `firstFreeSadID`, `sadPresent` | Already send `IpsecSaV3Dump` over `b.ch` under `b.mu` to read SAD IDs. |
| `internal/component/ike/dataplane/vpp_policy.go`, `spdIDs`, `spdEntryPresent` | Already send `IpsecSpdsDump` and `IpsecSpdDump` over `b.ch` under `b.mu`. `b.spdEntries` and `b.ikeBypass` track installed `IpsecSpdEntryV2` structs, without storing `SPParams.Owner` or `SPParams.Role`. |
| `internal/component/ike/dataplane/dataplane.go`, `SAInfo`, `PolicyInfo` | `SAInfo` carries scalar `BytesCurrent`, `PacketsCurrent`, `BytesHard`, `PacketsHard` without availability flags for missing counters or absent limits, and `PolicyInfo` carries `*net.IPNet` and `PortMatch` without non-CIDR / non-masked range fields or `SPActionResolve`. |
| `internal/component/ike/dataplane/policy_role.go`, `PolicyInfo.SPDName` | Checks `IfID == 0` before `SPDInterface`, so a VPP entry with `IfID == 0` would always render `"node"` instead of its bound VPP interface or VPP SPD ID. |
| `internal/component/ike/cmd/show_dataplane.go`, `saInfoRow`, `policyInfoRow`, `dataplaneReadError` | `saInfoRow` emits `BytesHard`/`PacketsHard` directly as `0`; `policyInfoRow` emits `prefixString`/`portString`; `dataplaneReadError` passes non-`ErrNotRegistered`/`ErrNotSupported` errors to `engine.XFRMRequestCause` (which classifies Linux netlink errnos). |
| `internal/component/ike/cmd/show_ipsec.go`, `readSADCounters`, `addChildCounters` | Joins SA counters by `SAIdentity` (`SPI, Dst, Proto, IfID`) via `ObserveDataplane()`; emits null counters and `counters-known: false` on failed observation. |
| `internal/component/ike/engine/health_drift.go`, `ObserveDataplane`, `driftingPeersFrom` | Compares peer belief (`ChildInID`, `ChildOutID`) against `ListSAs(0)` with generation/writer fencing; clears or marks unknown on any `ListSAs` error. |
| `internal/component/ike/engine/metrics.go`, `publishDataplaneGauges` | Publishes `ze_ipsec_dataplane_sa_count{if_id}` and `ze_ipsec_dataplane_drift{peer}` from `ObserveDataplane()`, clearing both families on error. |
| `internal/component/vpp/stats_conn.go`, `process_transport.go`, `runtime_stats.go`, `runtime_stats_counters.go` | Connects to VPP's stats segment with pinned API-peer witness (`connectStats`), wraps `*core.StatsConnection` in `processStatsConnection`, and exposes generation-bound `InterfaceCountersForGeneration` through `runtimeStats`. Does not yet retain the `adapter.StatsAPI` handle or expose `/net/ipsec/sa` combined counters. |

**Behavior to preserve:**
- Every XFRM `ListSAs`, `ListPolicies`, `show vpn ipsec dataplane sa/policy/drift`, `show vpn ipsec`, health drift, and Prometheus metric output remains byte-identical on Linux XFRM.
- `noopDataplane.ListSAs` and `noopDataplane.ListPolicies` continue to return `ErrNotSupported`.
- `vppBackend.SACountersSupported()` continues to return `ErrNotSupported` (volume-lifetime enforcement on VPP is out of scope here).
- No key bytes (`CryptoKey.Data`, `IntegrityKey.Data`) ever enter `SAInfo`, command responses, JSON, logs, or errors.

**Behavior to change:**
- `internal/component/vpp` retains the pinned `adapter.StatsAPI` client on `processStatsConnection` and exposes generation-bound `IPsecSACountersForGeneration(owner *Connector, generation uint64) ([]CombinedCounter, error)` reading `^/net/ipsec/sa$` across all VPP worker threads.
- `vppBackend.ListSAs` enumerates VPP's SAD via `IpsecSaV5Dump` + `IPsecSACountersForGeneration` (refusing `ifID != 0` with `ErrNotSupported`, failing closed on generation change or stats failure, zeroing key buffers immediately after reading key lengths, setting `LimitsUnknown: true`, `OptionsRead` true only for tunnel-mode SAs, and `IfID: 0`).
- `vppBackend.ListPolicies` enumerates every VPP SPD (Ze's, foreign, and unbound) via `IpsecSpdsDump` + `IpsecSpdDump(SpdID, ~0)` + SAD enrichment for PROTECT entries (preserving policies whose SA is absent), inverting VPP direction/priority/protocol/ranges, preserving non-CIDR IP ranges, non-exact/non-any port ranges, and `RESOLVE` without widening or substitution, and joining Ze-recorded `Owner` and `Role` metadata.
- `show_dataplane.go`, `show_ipsec.go`, and `policy_role.go` honor `SAInfo.CountersUnknown`, `SAInfo.LimitsUnknown`, `PolicyInfo.SPDLabel`, `PolicyInfo.SrcRange`/`DstRange`/`SrcPortRange`/`DstPortRange`, and `SPActionResolve`, and format VPP read failures cleanly without falsely blaming Linux XFRM netlink.

### Research Questions Resolved

| ID | Question | Resolution (verified against VPP v26.06 `c3200b88dc` & Ze source) |
|----|----------|-------------------------------------------------------------------|
| Q-1 | Field availability vs measured zero | `SAInfo` gains `CountersUnknown bool` and `LimitsUnknown bool` (default `false` so all existing XFRM & fake-backend callers stay unchanged). VPP reads live packets/bytes from `/net/ipsec/sa` via generation-bound `vpp.IPsecSACountersForGeneration` using `StatIndex`; if the stats read fails or `StatIndex` is out of range, `ListSAs` fails closed (O-6). VPP sets `LimitsUnknown: true` so `show vpn ipsec dataplane sa` emits `bytes-hard: null, packets-hard: null` instead of `0`. `AddedAt`/`UsedAt` remain zero time (rendered `""`). `sadCounters.lookup` also rejects `CountersUnknown`. |
| Q-2 | Dump messages, CRCs, and filter semantics | `IpsecSaV5Dump` (`ipsec_sa_v5_dump` -> `IpsecSaV5Details` carrying `IpsecSadEntryV4.AntiReplayWindowSize` and `StatIndex`), `IpsecSpdsDump` (all SPDs), and `IpsecSpdDump{SpdID: id, SaID: math.MaxUint32}` (`sa_id == ~0` enumerates every policy in `spd_id` across all `ipsec_spd_policy_type_t` buckets, `vl_api_ipsec_spd_dump_t_handler` in `src/vnet/ipsec/ipsec_api.c`). Live CRC/reply compatibility on `ze-vpp-deployment` is verified by `TestVPPRealCleartextProbe` (A-1). |
| Q-3 | SPD entries, foreign/unbound SPDs, and interface bindings | `IpsecSpdsDump` enumerates every SPD in VPP including foreign and unbound SPDs; `IpsecSpdDump` runs once per sorted `spd_id`. Because VPP v26.06 `IpsecSpdInterfaceDump` emits 0-based `im->spds` pool `spd_index` rather than `spd_id` (`ipsec-8-ikev2-child-xfrm.md` Facts row 10), Ze labels its own bound SPD (`b.spdID`) with `b.policyIface` (and `IfIndex: int(b.policySwIfIndex)`) and labels foreign/unbound SPDs `"vpp-spd-<spd_id>"` (`IfIndex: 0`), via `PolicyInfo.SPDLabel` (checked before `IfID == 0` in `SPDName()`). |
| Q-4 | Arbitrary VPP address and port ranges | `vppRangeToCIDR` converts exact single-CIDR inclusive `[start, stop]` ranges (including `/32`, `/128`, `/0`) to `*net.IPNet`, and preserves any non-CIDR inclusive range verbatim in `PolicyInfo.SrcRange`/`DstRange` (`"<start>-<stop>"`). `vppPortRangeToMatch` maps `0..65535` to `AnyPortMatch()`, `p..p` to `ExactPortMatch(p)`, and any other inclusive range to `PolicyInfo.SrcPortRange`/`DstPortRange` (`"<start>-<stop>"`). `IPSEC_API_SPD_ACTION_RESOLVE` maps to `SPActionResolve` (`"resolve"`). Inverted ranges (`start > stop`), mismatched address families, or unknown action enums return an error. |
| Q-5 | VPP SAD field semantics | `Proto`: ESP=50, AH=51 (unknown -> error). `Dir`: `IS_INBOUND` -> `SADirIn`, else `SADirOut`. `Mode`: `IS_TUNNEL` -> `ModeTunnel` (`Src`/`Dst` from `Entry.Tunnel`, `OptionsRead: true` inverting `ENCAP_COPY_DF`/`ENCAP_COPY_DSCP`/`Dscp` with `ICMPErrorCheck: false`); unset -> `ModeTransport` (`Src`/`Dst` nil, `OptionsRead: false`). `Encryption`/`Integrity`: exact inverse of `vppCryptoAlg`/`vppIntegAlg` (`aes-gcm-128`, `aes-gcm-256`, `chacha20-poly1305`, `aes-cbc-128`, `aes-cbc-256`, `3des-cbc`, `null` / `hmac-sha1-96`, `hmac-sha256-128`, `hmac-sha384-192`, `hmac-sha512-256`, `""` for `NONE`); key bits from `Length * 8`; `Data` zeroed immediately. `ReplayWindow`: `Entry.AntiReplayWindowSize` when `USE_ANTI_REPLAY` is set, else `0`. `ReqID`: `0` (VPP has no reqid). |
| Q-6 | VPP identities, `ifID` filter, drift, ownership, and metrics | `SAInfo.IfID` and `PolicyInfo.IfID` stay `0` on VPP (never `SadID` or `SwIfIndex`). `ListSAs(ifID != 0)` returns `ErrNotSupported`. `SAIdentity{SPI, Dst, Proto, IfID: 0}` joins engine belief, drift, and `show vpn ipsec` counters across `sad_id`/`stat_index` reuse and restart. `ze_ipsec_dataplane_sa_count{if_id="0"}` reports total VPP SAs and clears on any read error. |
| Q-7 | Concurrency, disconnects, generation fencing, and incomplete dumps | `vppBackend.mu` serializes all multi-request dumps on `b.ch` against `InstallSA`/`RemoveSA`/`InstallPolicy`/`Close`, and is released before calling `vpp.IPsecSACountersForGeneration` (preventing lock-order cycles with `runtimeStats.mu`). Generation (`b.conn.ConnectionGeneration()`) is checked before the API dump and inside/after the stats read; any mismatch, transport error, or incomplete stream fails closed with an error. `ObserveDataplane()` additionally wraps `ListSAs(0)` with the engine's generation/writer fence. |
| Q-8 | Dependency order and end-to-end proof | No dependency on `spec-ipsec-dataplane-selector` is required to prove the public handlers: unit tests drive `handleShowVPNIPsecDataplaneSA`, `handleShowVPNIPsecDataplanePolicy`, `handleShowVPNIPsecDataplaneDrift`, `readSADCounters`, `ObserveDataplane`, and `publishDataplaneGauges` over a real `vppBackend` (backed by a fake GoVPP channel + stats hook), and a live real-VPP v26.06 integration test (`TestVPPRealCleartextProbe` invoked by `./le test deployment vpp scenario ipsec`) installs Ze + foreign SAs and SPDs (including non-CIDR ranges and an orphan PROTECT referencing an absent SA), injects real ESP packets to increment `/net/ipsec/sa`, and asserts `ListSAs`, `ListPolicies`, and the public command handlers match `vppctl show ipsec sa` / `show ipsec spd` with zero key bytes in JSON output. |

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Generation-bound VPP runtime stats lease | `internal/component/vpp/runtime_stats.go`, `runtime_stats_counters.go` `InterfaceCountersForGeneration`, `stats_conn.go` `connectStats`, `process_transport.go` `processStatsConnection` | Pins `statsclient.StatsClient` to the VPP API process witness and exposes generation-checked interface counters under `runtimeStats.mu` | Extends: retains the pinned `adapter.StatsAPI` on `processStatsConnection` and adds `IPsecSACountersForGeneration` reading `^/net/ipsec/sa$` under the same lease and generation fence |
| VPP IPsec backend SAD/SPD dump & state tracking | `internal/component/ike/dataplane/vpp.go` `vppBackend`, `firstFreeSadID`, `sadPresent`; `vpp_policy.go` `spdIDs`, `spdEntryPresent`, `spdEntries`, `ikeBypass` | Serializes GoVPP multi-request dumps under `b.mu` and tracks installed SAs/SPD entries | Extends: adds `ListSAs` (`IpsecSaV5Dump` + `/net/ipsec/sa`), `ListPolicies` (`IpsecSpdsDump` + `IpsecSpdDump` + SAD enrichment), and `spdMeta` recording `Owner`/`Role`/`ReqID` alongside `b.spdEntries` |
| Shared dataplane inspection types and SPD naming | `internal/component/ike/dataplane/dataplane.go` `SAInfo`, `PolicyInfo`, `SPAction`; `policy_role.go` `PolicyInfo.SPDName` | Holds normalized SAD/SPD records read by CLI, health, and metrics | Extends: adds `CountersUnknown`, `LimitsUnknown` on `SAInfo`; `SPDLabel`, `SrcRange`, `DstRange`, `SrcPortRange`, `DstPortRange` on `PolicyInfo`; `SPActionResolve` on `SPAction` |
| Shared public dataplane commands and counter joins | `internal/component/ike/cmd/show_dataplane.go` `handleShowVPNIPsecDataplaneSA`, `handleShowVPNIPsecDataplanePolicy`, `handleShowVPNIPsecDataplaneDrift`, `saInfoRow`, `policyInfoRow`, `dataplaneReadError`; `show_ipsec.go` `sadCounters.lookup` | Exposes `ListSAs(0)` and `ListPolicies()` through registered RPC handlers and joins counters in `show vpn ipsec` | Extends: renders null for unknown counters/limits, renders non-CIDR/non-masked ranges and `resolve`, and formats non-XFRM read failures without blaming Linux netlink |
| Generation-fenced drift and Prometheus gauges | `internal/component/ike/engine/health_drift.go` `ObserveDataplane`; `metrics.go` `publishDataplaneGauges` | Compares engine belief against `ListSAs(0)` by `SAIdentity` and clears gauges on failure | Does not apply as a code change: automatically consumes `vppBackend.ListSAs(0)` through `SAIdentity{SPI, Dst, Proto, IfID: 0}`; proven by new tests against `vppBackend` |
| Real-VPP `ipsec` deployment scenario | `internal/le/test/deployment/vppevidencerun.go` `runIPsec`; `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go` `TestVPPRealCleartextProbe` | Runs real patched VPP v26.06 with GoVPP API + `/run/vpp/stats.sock` and packet-generator ESP decryption | Extends: verifies live `vppBackend.ListSAs` (including non-zero `/net/ipsec/sa` packet/byte counters after ESP decryption) and `ListPolicies` (Ze + foreign SPDs, non-CIDR range, absent-SA PROTECT, zero key leakage) against real VPP v26.06 |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| docs/architecture/vpp-host-tuning.md | Design decisions | primary design doc of `internal/component/vpp` | "When Ze does not believe the host has enough resources for VPP to remain stable, it warns and still starts VPP." | agrees | Readback touches no VPP host-resource admission or startup warning check. |
| docs/architecture/le-tooling.md | Design decisions | primary design doc of `internal/le/test/deployment` | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each release." | agrees | Changes no documentation release publishing layout. |
| docs/architecture/le-tooling.md | Design decisions | primary design doc of `internal/le/test/deployment` | "Use the feature catalogue for discovery, a primary operator guide for instructions and the feature inventory for evidence." | agrees | Adds no parallel setup instructions; VPP IPsec stays unselectable until its selector spec lands. |
| docs/architecture/le-tooling.md | Design decisions | primary design doc of `internal/le/test/deployment` | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | Adds no rendered website config example or validation bypass. |
| docs/architecture/le-tooling.md | Design decisions | primary design doc of `internal/le/test/deployment` | "For Codex CLI, use the in-process adapter and verified reads. Keep one check chain with zero duplicated policy." | agrees | Touches no Codex CLI hook adapter or policy check. |
| docs/architecture/le-tooling.md | Design decisions | primary design doc of `internal/le/test/deployment` | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | Real-VPP readback proof runs in a `ze_vpp && integration` test binary started by `le`, never linking Ze into `le`. |
| docs/architecture/le-tooling.md | Design decisions | primary design doc of `internal/le/test/deployment` | "`le` hands the building of an appliance image to `ze-host`." | agrees | Touches no appliance image builder or `ze-host` boundary. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may terminate and restart it" | agrees | Readback uses the existing managed VPP connector and adds no unmanaged VPP mode. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly, as it does with the embedded runtime" | agrees | Leaves VPP process management and restart mechanisms unchanged. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read the state it configured, Ze continues from where it is" | agrees | `ListSAs` and `ListPolicies` support reading live VPP IPsec state and fence by connection generation. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | Leaves VPP crash reflection and IGP/BGP update paths untouched. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "One timer: the alive test and the loss declaration use the same time, and a probe missed inside it is not a loss." | agrees | Touches no VPP liveness timer or loss-declaration window. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "As soon as a loss is declared, Ze makes sure the process is terminal (kill through the retained pidfd, then wait for the exit proof), then restarts and reconfigures VPP." | agrees | Readback uses the existing pidfd-verified stats lease and never kills or restarts VPP. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback of what it installed (interfaces, LCP pairs, owned routes, PPPoE sessions) matches" | agrees | Preserves pidfd-proven process identity and generation fencing across stats and API reads. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's model, so IGP and BGP react) only when neither recovery form succeeds" | agrees | Touches no VPP restart route-withdrawal timing. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings, so it detects the settings and adapts." | agrees | Touches no systemd unit handling. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Two limits. The alive test and the loss declaration use the same time: a probe missed inside it is not a loss, and a failed alive test is the loss declaration." | agrees | Leaves VPP failure-detection and reconnect-and-verify timers unchanged. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Form (1) adopts on the presence of data" | agrees | Readback performs read-only inspection and does not block VPP adoption. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery." | agrees | Touches no recovery deadline or crash-loop limit. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | Touches no post-withdrawal retry backoff. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model while Ze recovers." | agrees | Leaves VPP-backed interface state and protocol timers untouched. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed" | agrees | Uses the existing connector/stats pidfd witness without adding unit-based refusals. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it." | agrees | Changes no packaging or VPP bundle installation layout. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Ze starts only its own VPP, the one installed with Ze. When Ze finds no VPP in its own folder it starts none" | agrees | Does not launch VPP or add any `/usr/bin/vpp` fallback. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Every Ze patch is ported to VPP version 26, and that one version is used everywhere." | agrees | Targets and validates against pinned VPP v26.06 (`c3200b88dc`) exclusively. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out." | agrees | Changes no appliance image assembly or settings. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "nFPM stays the tool that assembles the package, the package follows Debian Policy, and the APT and DNF repository comes after the first release." | agrees | Changes no packaging tool or repository delivery. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | Spec lives under `plan/post-release/features/` and leaves first-release XFRM-only behavior unchanged. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Ze starts VPP only in a way that it controls: it spawns the process itself, which the appliance needs, or it drives a systemd unit, which a Linux server needs." | agrees | Adds no uncontrolled VPP start path. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Who starts VPP and which VPP runs are two questions. Ze controls how VPP runs and starts, and may delegate the starting to systemd." | agrees | Leaves VPP start delegation and binary-origin policy unchanged. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files, so one file is deployed." | agrees | Changes no embedded VPP extraction or hash verification. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Adds no fallback to another VPP binary or silently to Linux XFRM. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "A DEB, an RPM and every other package carry the same single `ze` program, with VPP inside it, and the install steps of the package set up the system." | agrees | Changes no package layout or install steps. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "Ze does not work with a VPP that is not its own: it reports it and does not use it." | agrees | Readback uses only the connector/stats lease already accepted by VPP management. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "The time between two tries to start VPP doubles, up to a maximum that is not long." | agrees | Touches no VPP restart backoff timing. |
| docs/research/vpp-deployment-reference.md | Design decisions | `// Design:` of `internal/component/vpp/*` | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait." | agrees | Touches no crash-recovery hold-down wait. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Reuses existing `show vpn ipsec dataplane sa/policy/drift` and `\| limit spi` with no new subcommands. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Handlers return `plugin.Map` and delegate all pipe stages to `command.ApplyPipes`. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Touches no BGP graceful-restart marker or storage. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "a record holding scalar keys beside a nested list renders its scalar key-value block above and each nested list full-width below under its key heading" | agrees | Keeps existing `plugin.Map` structure rendered uniformly by `command.ApplyPipes`. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Touches no BGP command paths. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | Adds no interface mutation commands. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they change the machine's state directly, in place of the Unix commands." | agrees | Leaves shell `ze interface` commands untouched. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "Each operational subject owns one rich, logically nested data tree. Its bare default prints what an operator needs with no pipe." | agrees | Keeps `show vpn ipsec dataplane sa/policy/drift` and `show vpn ipsec` as single structured data trees. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "Generic row filtering and shaping follow a simpler Nushell-inspired set:" | agrees | Adds no ad-hoc pipe names; all existing generic pipes work over returned row arrays. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "Ze uses horizontal columns when they fit and switches to transposed layout (items across the top, fields down the left) or stacked vertical blocks when columns overflow." | agrees | Uses shared renderer with unchanged structured JSON/YAML shapes. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze. Every operational answer uses lists of rows carrying identity fields" | agrees | `show vpn ipsec dataplane sa` and `policy` return lists of rows, never identity-keyed maps. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | Touches no `show bgp` peer-row fields. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "Uniform route payload shape and pipe lookup: every BGP route row," | agrees | Touches no BGP route payload shape. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "The plugin declares it where it registers its pipe filters. One word typed after the command is the value of that selector" | agrees | Keeps `show vpn ipsec dataplane sa`'s existing registered default `spi` selector in dispatcher. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "When the one word typed after a command names a view that command registers (one of its pipe operations or pipe aliases), Ze runs that view" | agrees | Adds no custom view-word handling outside the shared dispatcher. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher with a problem, a why and a fix." | agrees | Leaves leftover-word refusal to the dispatcher; handlers parse no extra positional words. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "the type of the key's value, and has its default key: a word typed after the command is the value of that default key, judged by that key's type." | agrees | Preserves `ipsec-spi` typed value kind on `show vpn ipsec dataplane sa`'s `spi` limit key. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "has the BGP address family as its type (the `address-family` value kind), the value is a registered BGP address-family name only" | agrees | Touches no BGP address-family limit key. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Adds no retired-spelling shim or alias. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Registers no new views or child commands. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "A configured object whose name is the word of a child command, below a command that selects that object" | agrees | Adds no child command or reserved-name list. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "The one word typed after `show bgp rib` is an IP form and only an IP form, as on other routers" | agrees | Touches no `show bgp rib` or `show rib` selector. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "it narrows the command's own data, in the daemon or the plugin, before the command answers." | agrees | Preserves pre-processing `limit` vs post-processing `where` pipeline ordering. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Touches no `show bgp peer` command layout. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Touches no `show bgp peer` answer shape. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Touches no BGP summary view. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "the session state name when the session is not established, in lower case as Ze's `state` field writes it" | agrees | Touches no BGP summary state cell formatting. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "names the configured peer in `name`, not `peer`, as the peer rows do under the second 2026-12-14 row above." | agrees | Touches no BGP peer history rows. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`) with no abbreviations outside standard protocol acronyms" | agrees | Keeps all existing lowercase `kebab-case` JSON keys and table headings on `show vpn ipsec dataplane sa/policy/drift` and `show vpn ipsec`. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means" | agrees | Touches no `show bgp peer` limit keys. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "we also want to be able to filter per the destination ip (ip)" | agrees | Touches no `show bgp peer` IP filter. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "selects peers in remote AS 65001." | agrees | Touches no `show bgp peer` ASN filter. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "On `show bgp peer`, `name` selects a configured name only. A remote address, list or address pattern belongs to `ip`." | agrees | Touches no `show bgp peer` selector rules. |
| docs/architecture/api/commands.md | Design decisions | `// Design:` of `internal/component/vpp/register_show.go` & `internal/component/ike/cmd/*` | "A named commit holds announcements through its own action, `request commit announce <name> peer <selector> text <update text>`." | agrees | Touches no BGP commit-announce action. |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | anchored to `internal/component/vpp/register_startup_feature.go` | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules: a live VPP that Ze cannot adopt is killed and restarted" | agrees | Touches no PPPoE lifecycle or VPP recovery flow; readback fails closed on generation change. |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | anchored to `internal/component/vpp/register_startup_feature.go` | "When Ze adopts the VPP, retained owners are read back by exact identity over the new connection of the same pidfd-proven process, and cleaned there (option C)" | agrees | Uses the same pidfd-proven, generation-bound connector/stats lease for IPsec readback. |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | anchored to `internal/component/vpp/register_startup_feature.go` | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process whose full readback matches (option C) keeps the sessions." | agrees | Touches no PPPoE adoption timer or session retention. |
| docs/architecture/l2tp/bng-5-pppoe.md | Design decisions | anchored to `internal/component/vpp/register_startup_feature.go` | "D-1 (a VPP API loss with the process alive) resolves on the VPP lifecycle's two recovery forms." | agrees | Touches no PPPoE recovery forms. |
| docs/architecture/testing/interop.md | Design decisions | anchored to `internal/component/ike/dataplane/vpp_policy.go` & `internal/le/test/deployment/*` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Extends `./le test deployment vpp scenario ipsec` without widening unrelated suites' kernel capability checks. |
| docs/architecture/testing/interop.md | Design decisions | anchored to `internal/component/ike/dataplane/vpp_policy.go` & `internal/le/test/deployment/*` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Touches no ExaBGP 4.2 api-flow fixture or comparator. |
| docs/architecture/testing/interop.md | Design decisions | anchored to `internal/component/ike/dataplane/vpp_policy.go` & `internal/le/test/deployment/*` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Touches no ExaBGP VPN helper test. |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Design decisions | anchored to `internal/component/ike/dataplane/*` & `internal/component/ike/cmd/*` | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now, and a process of its own" | agrees | Keeps `ike` in-process so `show vpn ipsec dataplane *`, `ObserveDataplane`, and metrics reach `vppBackend` directly. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Preserves VPP data-plane mismatch validation and adds no kernel-only assumption to VPP readback. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Touches no startup/commit/reload mismatch verifier. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Touches no VPP firewall verifier or YANG annotations. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Adds no backend selector or implementation-named plane value. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`)." | agrees | Touches no BGP export filter or next-hop rewriting. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | Touches no BGP policy chain authoring forms. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Touches no BGP engine next-hop steps. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Touches no BGP export-chain folding. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Touches no BGP next-hop address handling. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Touches no BGP next-hop:auto forwarding rules. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head)" | agrees | Touches no BGP implied-filter seam. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Readback runs only on inspection/stats queries and never blocks daemon start. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Touches no startup mismatch handling. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Touches no boot-holding essential-service rules. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Touches no plugin mandatory declarations. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Touches no management-plane boot fallback. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above. Configuration apply order is independent of process startup." | agrees | Keeps existing plugin failure handling and configuration apply ordering unchanged. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Touches no BGP reactor locks or subscribers. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`) choose their peers under the lock, release it, and then write." | agrees | Mirrors the same lock-discipline principle in `vppBackend`: release `b.mu` before calling `vpp.IPsecSACountersForGeneration`. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Touches no BGP peer startup or doctor checks. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Touches no BGP neighbor commit retry. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall YANG schema. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Touches no MPLS or `sysrib` routing paths. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Touches no authorization profiles. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | Touches no BGP prefix-lists or address groups. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | Touches no BGP router-id handling. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | Touches no policy-route startup or rescue path. |
| docs/architecture/core-design.md | Design decisions | `// Design:` of `internal/le/test/deployment/actions.go` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Touches no startup config-rescue path. |
| docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md | Facts | `// Design:` of `internal/component/ike/dataplane/*` | "In VPP v26.06, `ipsec_spd_interface_dump` (`vl_api_ipsec_spd_interface_dump_t_handler`) emits each bound interface's 0-based `im->spds` pool index (`spd_index`), not the user-assigned `spd_id` (`ipsec_spd_dump` resolves `spd_id` through `im->spd_index_by_spd_id`)." | agrees | `ListPolicies` labels Ze's bound SPD (`b.spdID`) with `b.policyIface` and foreign/unbound SPDs `"vpp-spd-<spd_id>"` rather than matching `spd_index` as `spd_id`. |
| docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md | Facts | `// Design:` of `internal/component/ike/dataplane/*` | "In VPP v26.06, `ipsec_sa_v5_dump` (`send_ipsec_sa_v5_details`) walks every SA and emits `entry` (`ipsec_sad_entry_v4`, including `anti_replay_window_size` from `irt->anti_replay_window_size`, whereas `replay_window` on v3/v4/v5 is the 64-bit sliding bitmap `ipsec_sa_anti_replay_get_64b_window(irt)`), encodes `entry.tunnel` only when `IS_TUNNEL` is set, and emits `stat_index` indexing the combined counter vector `/net/ipsec/sa` (`vlib_combined_counter_main_t ipsec_sa_counters`, zeroed per SA on creation); `ipsec_spds_dump` walks every SPD's `spd_id`, and `ipsec_spd_dump` emits every entry of a given `spd_id` across all `ipsec_spd_policy_type_t` buckets when `sa_id == ~0` (`0xffffffff`)." | agrees | `ListSAs` uses `IpsecSaV5Dump` for `AntiReplayWindowSize`, tunnel-only `entry.tunnel`, and `StatIndex` into `/net/ipsec/sa`; `ListPolicies` uses `IpsecSpdsDump` + `IpsecSpdDump(spdID, ~0)`. |
| docs/architecture/ike/ipsec-dataplane-inspection.md | IPsec Dataplane Inspection | anchored to `internal/component/ike/dataplane/*` & `internal/component/ike/cmd/show_dataplane.go` | "`PolicyInfo.Action` reports all three dispositions of RFC 4301 Section 4.4.1." | departs | Extends `PolicyInfo.Action` with `SPActionResolve` (`"resolve"`) so foreign VPP SPD entries with VPP's `RESOLVE` action are preserved truthfully rather than substituted or silently omitted; XFRM rows remain the three RFC 4301 dispositions. Phase 4 updates this page. |
| docs/architecture/ike/ipsec-dataplane-inspection.md | Decision: a failed read is an error, never an empty table | anchored to `internal/component/ike/dataplane/*` & `internal/component/ike/cmd/show_dataplane.go` | "The causes are distinct and an operator acts differently on each, so each one gets its own message and none of them collapses into an empty result." | agrees | VPP API, stats, bounds, and generation failures return explicit errors (never empty tables or fabricated zeros) and name the VPP cause rather than Linux XFRM netlink. |
| docs/architecture/ike/ipsec-dataplane-inspection.md | Decision: drift is compared in one direction only | anchored to `internal/component/ike/dataplane/*` & `internal/component/ike/cmd/show_dataplane.go` | "Drift is an SA the engine counts as installed that the kernel SAD does not hold." | agrees | `ObserveDataplane` compares engine belief against `vppBackend.ListSAs(0)` one-way by `SAIdentity{SPI, Dst, Proto, IfID: 0}` with generation/writer fencing. |
| docs/architecture/ike/ipsec-dataplane-inspection.md | Decision: a gauge with no readable kernel publishes no series | anchored to `internal/component/ike/dataplane/*` & `internal/component/ike/cmd/show_dataplane.go` | "A dataplane nobody could read publishes NO series, and every series an earlier pass published is deleted." | agrees | `publishDataplaneGauges` publishes `ze_ipsec_dataplane_sa_count{if_id="0"}` and `ze_ipsec_dataplane_drift{peer}` on VPP readback success and clears both families on any error. |
| docs/architecture/ike/ipsec-dataplane-inspection.md | Decision: the counters come from the kernel | anchored to `internal/component/ike/dataplane/*` & `internal/component/ike/cmd/show_dataplane.go` | "`BytesHard` and `PacketsHard` are the lifetime ceilings, and zero means no limit." | departs | VPP `ipsec_sa_t` holds no byte/packet lifetime ceilings; adding `SAInfo.LimitsUnknown` (and `CountersUnknown`) emits `null` for `bytes-hard`/`packets-hard` on VPP instead of `0` (which means "unlimited" on XFRM) and reads live VPP counters from `/net/ipsec/sa`. XFRM keeps `LimitsUnknown: false` and `0` for unlimited. Phase 4 updates this page. |
| docs/architecture/ike/ipsec-dataplane-inspection.md | Decision: the per-SA options come from the kernel too | anchored to `internal/component/ike/dataplane/*` & `internal/component/ike/cmd/show_dataplane.go` | "They are read back, never taken from the peer's config (configured group settings are never reported as negotiated or installed state, because reading config instead of the kernel hides what the dataplane actually enforces)." | agrees | `ListSAs` decodes `Options` from VPP's returned `entry.tunnel` flags/DSCP (`OptionsRead: true` for tunnel SAs, `false` for transport SAs), never from peer config. |
| docs/architecture/ike/ipsec-dataplane-inspection.md | Decision: a policy says whether ze owns it | anchored to `internal/component/ike/dataplane/*` & `internal/component/ike/cmd/show_dataplane.go` | "The policy command reports `src-port` and `dst-port` as `any` for a zero mask, or as a decimal port for mask `0xffff`, including `0` for exact port zero. Partial masks use `<decimal-port>/0x<four-lowercase-hex-digits>`, such as `4608/0xff00`." | departs | Extends `PolicyInfo` and `policyInfoRow` so foreign VPP SPD entries with non-CIDR address ranges (`SrcRange`/`DstRange`) or non-exact/non-any port ranges (`SrcPortRange`/`DstPortRange`) render verbatim as `"<start>-<stop>"` rather than being widened or dropped; XFRM rows remain byte-identical. Phase 4 updates this page. |
| docs/architecture/ike/ipsec-dataplane-inspection.md | Decision: a policy names its SPD and its role | anchored to `internal/component/ike/dataplane/*` & `internal/component/ike/cmd/show_dataplane.go` | "`node` for if_id 0; the bound XFRM interface's name for an if_id Ze bound an interface to; `if-id <n>` for an if_id no bound interface has; `socket` for a per-socket policy, which overrides every SPD for its one socket" | departs | VPP has no node-wide SPD and no XFRM `if_id` (`IfID == 0` on every VPP row); adding `PolicyInfo.SPDLabel` lets `SPDName()` render Ze's bound VPP WAN interface name (for `b.spdID`) or `"vpp-spd-<spd_id>"` (for foreign/unbound VPP SPDs) instead of `"node"`. XFRM leaves `SPDLabel` empty and stays byte-identical. Phase 4 updates this page. |
| standards/rfc/short/rfc4301.md | Compliance Checklist | README reference `standards/rfc/short/rfc4301.md` & RFC tags in `internal/component/ike/dataplane/*` | "[RFC4301-4.4.1-7] [MUST] For every IPsec implementation, there MUST be a management interface that allows a user or system administrator to manage the SPD (§4.4.1)" | agrees | `vppBackend.ListPolicies` exposes every VPP SPD entry losslessly through `show vpn ipsec dataplane policy`. |
| standards/rfc/short/rfc4301.md | Compliance Checklist | README reference `standards/rfc/short/rfc4301.md` & RFC tags in `internal/component/ike/dataplane/*` | "[RFC4301-4.4.2.1-1] [MUST] Security Parameter Index (SPI): a 32-bit value selected by the receiving end of an SA to uniquely identify the SA. (§4.4.2.1)" | agrees | `vppBackend.ListSAs` reads back each SA's SPI and destination-qualified `SAIdentity{SPI, Dst, Proto, IfID: 0}` without conflating VPP `SadID` or `SwIfIndex`. |

## Subsystems changed

- `internal/component/vpp` - retain the pinned `adapter.StatsAPI` client on `processStatsConnection` and expose generation-bound `IPsecSACountersForGeneration` reading `^/net/ipsec/sa$` across all VPP workers
- `internal/component/ike/dataplane` - add availability/range/action fields on `SAInfo`/`PolicyInfo`/`SPAction`, `SPDLabel` on `PolicyInfo.SPDName`, and implement `vppBackend.ListSAs` and `vppBackend.ListPolicies` with key-buffer zeroing, metadata tracking, and unit + real-VPP integration tests
- `internal/component/ike/cmd` - honor `SAInfo.CountersUnknown`/`LimitsUnknown`, `PolicyInfo` range fields and `SPActionResolve`, and non-XFRM dataplane error wording in `show_dataplane.go` and `show_ipsec.go`
- `internal/le/test/deployment` - extend the real-VPP `ipsec` scenario (`runIPsec` / `runCleartextProbe`) to verify live VPP SAD/SPD readback and non-zero `/net/ipsec/sa` counters after real ESP decryption

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Public commands: `show vpn ipsec dataplane sa [spi]`, `show vpn ipsec dataplane policy`, `show vpn ipsec dataplane drift`, `show vpn ipsec` (`internal/component/ike/cmd/`).
- Background consumers: `checkIPsecHealth` (`internal/component/ike/engine/health.go`) and `IPsecMetrics.Update` (`internal/component/ike/engine/metrics.go`) via `ObserveDataplane()`.

### Transformation Path
1. Caller invokes `dp.ListSAs(0)` (directly or via `ObserveDataplane()`) or `dp.ListPolicies()`.
2. On `vppBackend.ListSAs`:
   - Rejects `ifID != 0` with `ErrNotSupported`.
   - Captures VPP API `generation` from `b.conn.ConnectionGeneration()`.
   - Under `b.mu`, sends `IpsecSaV5Dump{}` on `b.ch`, collects raw metadata records (including `StatIndex`), and immediately zeroes `CryptoKey.Data` and `IntegrityKey.Data` on every reply.
   - Releases `b.mu`; if any SAs were returned, reads `/net/ipsec/sa` combined counters for `(b.conn, generation)` via `vpp.IPsecSACountersForGeneration` (which holds `runtimeStats.mu`, checks `closed` and `checkGeneration()`, calls `raw.DumpStats("^/net/ipsec/sa$")`, and sums across all worker threads).
   - Verifies `generation` unchanged and `StatIndex` within bounds for every SA; attaches `BytesCurrent`/`PacketsCurrent`, sets `LimitsUnknown: true`, `IfID: 0`, and returns `[]SAInfo`.
3. On `vppBackend.ListPolicies`:
   - Captures `generation`; under `b.mu`, dumps all SPD IDs (`IpsecSpdsDump`), dumps SAD metadata (`IpsecSaV5Dump`, zeroing keys) for PROTECT enrichment, and for each sorted `spd_id` sends `IpsecSpdDump{SpdID: id, SaID: ^uint32(0)}`.
   - Inverts direction (swapping local/remote on inbound), priority sign, protocol `255 -> 0`, address ranges (`vppRangeToCIDR`), port ranges (`vppPortRangeToMatch`), and action (`PROTECT`/`BYPASS`/`DISCARD`/`RESOLVE`).
   - Joins Ze metadata (`b.spdMeta`, `b.ikeBypass`) for `Owner`/`OwnerKnown`/`Role`/`ReqID`, labels Ze's bound SPD with `b.policyIface` (and `IfIndex: int(b.policySwIfIndex)`) and foreign/unbound SPDs with `"vpp-spd-<id>"`, and enriches PROTECT entries with `TunnelSrc`/`TunnelDst`/`Mode` when the referenced SA exists (preserving the policy with nil endpoints and unknown mode when absent).
   - Verifies `generation` unchanged and returns `[]PolicyInfo`.
4. `show_dataplane.go` sorts SAs by SPI, maps `SAInfo`/`PolicyInfo` into `plugin.Map` (emitting `null` for unknown counters/limits, verbatim range strings for non-CIDR/non-masked ranges, `"resolve"` for `SPActionResolve`), and renders via `command.ApplyPipes`. `ObserveDataplane` / `show_ipsec.go` / `metrics.go` join by `SAIdentity{SPI, Dst, Proto, IfID: 0}` and treat any error as unknown.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `ike/cmd` & `ike/engine` -> `ike/dataplane` | In-process `Dataplane` interface (`ListSAs`, `ListPolicies`) | Yes |
| `ike/dataplane` (`ze_vpp`) -> VPP binary API | GoVPP `api.Channel` (`IpsecSaV5Dump`, `IpsecSpdsDump`, `IpsecSpdDump`) | Yes |
| `ike/dataplane` (`ze_vpp`) -> `internal/component/vpp` -> VPP stats segment | `vpp.IPsecSACountersForGeneration` -> `runtimeStats` -> pinned `statsclient.StatsClient.DumpStats("^/net/ipsec/sa$")` | Yes |

### Changed-Wire Census

No external wire protocol, YANG schema, RPC wire method name, or JSON key name is added or removed. The existing JSON keys of `show vpn ipsec dataplane sa` (`bytes`, `packets`, `bytes-hard`, `packets-hard`) may now carry JSON `null` when a backend sets `CountersUnknown` or `LimitsUnknown` (matching the existing nullable contract of `df-bit`, `dscp-map`, `icmp-error-check` in `saInfoToMap` and `bytes-in`/`packets-in` in `show_ipsec.go`), and `show vpn ipsec dataplane policy` may carry inclusive range strings (`"<start>-<stop>"`) in `src`/`dst`/`src-port`/`dst-port` and `"resolve"` in `action` for foreign VPP SPD entries outside Ze's install subset.

**Search evidence:** Searched `internal/component/ike/cmd/`, `internal/component/ike/engine/`, `internal/component/ike/dataplane/`, `internal/component/command/`, and `test/ipsec/` for `show-vpn-ipsec-dataplane-sa`, `show-vpn-ipsec-dataplane-policy`, `bytes-hard`, `packets-hard`, `saInfoToMap`, `policyInfoToMap`, `ListSAs`, and `ListPolicies`. Positive control: `handleShowVPNIPsecDataplaneSA` and `handleShowVPNIPsecDataplanePolicy` (`internal/component/ike/cmd/show_dataplane.go`) are the sole RPC writers, `command.ApplyPipes` (`internal/component/command/`) renders `plugin.Map` to CLI/SSH/REST/gRPC/MCP/web consumers, and `readSADCounters` (`show_ipsec.go`), `ObserveDataplane` (`health_drift.go`), and `publishDataplaneGauges` (`metrics.go`) are the sole in-process readers of `ListSAs`. No shell or Python script parses VPP `show vpn ipsec dataplane` output.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol) | Source evidence | Migration or preservation disposition |
|------|------------------------|-------------------------------------------|-----------------|---------------------------------------|
| `ze-ike:show-vpn-ipsec-dataplane-sa` JSON/table | writer | `internal/component/ike/cmd/show_dataplane.go` (`handleShowVPNIPsecDataplaneSA`, `saInfoToMap`, `saInfoRow`) | Maps `SAInfo` fields to `plugin.Map` | Preserve XFRM output byte-identically (`CountersUnknown: false`, `LimitsUnknown: false`); emit `null` on VPP for absent limits (`LimitsUnknown: true`) or unknown counters |
| `ze-ike:show-vpn-ipsec-dataplane-sa` JSON/table | reader | `internal/component/command/` (`ApplyPipes`), `test/ipsec/` `.ci` tests, and CLI/REST/gRPC/MCP/web API clients | Generic `plugin.Map` rendering already handles `nil` as JSON `null` / empty cell (used by `df-bit`, `dscp-map`, `icmp-error-check`) | Preserve unchanged; existing XFRM `.ci` assertions stay byte-identical |
| `ze-ike:show-vpn-ipsec-dataplane-policy` JSON/table | writer | `internal/component/ike/cmd/show_dataplane.go` (`handleShowVPNIPsecDataplanePolicy`, `policyInfoToMap`, `policyInfoRow`) | Maps `PolicyInfo` fields to `plugin.Map` | Preserve XFRM output byte-identically; render `SrcRange`/`DstRange`/`SrcPortRange`/`DstPortRange` and `SPActionResolve` when populated by VPP |
| `ze-ike:show-vpn-ipsec-dataplane-policy` JSON/table | reader | `internal/component/command/` (`ApplyPipes`), `test/ipsec/dataplane-policy-spd-role.ci`, and CLI/REST/gRPC/MCP/web API clients | Reads `src`, `dst`, `src-port`, `dst-port`, `action`, `spd`, `role`, `owner` strings | Preserve unchanged; XFRM rows unchanged, VPP foreign entries carry explicit range strings and `"resolve"` |
| `ze-ike:show-vpn-ipsec` child SA counters | writer | `internal/component/ike/cmd/show_ipsec.go` (`readSADCounters`, `sadCounters.lookup`, `addChildCounters`) | Joins `ObserveDataplane().SAs` by `SAIdentity` | Preserve null + `counters-known: false` on error; also treat `SAInfo.CountersUnknown` as unknown (`ok = false`) |
| `ze-ike:show-vpn-ipsec` child SA counters | reader | `internal/component/command/` (`ApplyPipes`) and CLI/REST/gRPC/MCP/web API clients | Already handles nullable `bytes-in`/`packets-in`/`bytes-out`/`packets-out` with `counters-known` | Preserve unchanged |
| `ze_ipsec_dataplane_sa_count` / `ze_ipsec_dataplane_drift` | writer | `internal/component/ike/engine/metrics.go` (`publishDataplaneGauges`, `clearDataplaneGauges`) | Consumes `ObserveDataplane()` | Preserve unchanged: VPP `SAInfo.IfID == 0` publishes under `if_id="0"` and clears both families on any read error |
| `ze_ipsec_dataplane_sa_count` / `ze_ipsec_dataplane_drift` | reader | Prometheus scrapers and `internal/component/ike/engine/metrics_test.go` | Reads `GaugeVec` series `{if_id}` and `{peer}` | Preserve unchanged |

### Integration Points
- `internal/component/vpp/stats_conn.go` (`connectStats`), `process_transport.go` (`processStatsConnection`), `runtime_stats.go` (`runtimeStats`), and a new `runtime_stats_ipsec.go` (`IPsecSACountersForGeneration`).
- `internal/component/ike/dataplane/vpp.go`, `vpp_policy.go`, and a new `vpp_readback.go` implementing `ListSAs` and `ListPolicies`.
- `internal/component/ike/cmd/show_dataplane.go`, `show_ipsec.go`.
- `internal/le/test/deployment/vppevidencecleartext.go` / `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Public CLI/API/metrics/health all read through `Dataplane.ListSAs` and `Dataplane.ListPolicies`; VPP stats read goes through `internal/component/vpp`'s process-witness-verified, generation-bound `runtimeStats` lease. |
| No unintended coupling (components stay isolated) | Yes | `internal/component/ike/dataplane` (`ze_vpp`) already imports `internal/component/vpp`; `internal/component/vpp` gains no import of `ike`. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `processStatsConnection`/`runtimeStats`, `vppBackend`, `SAInfo`/`PolicyInfo`, `show_dataplane.go`, and the existing real-VPP `ipsec` scenario. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane readback path only; no packet-plane hot path changes; key slices are zeroed in place via `clear`. |
| Registration over hardcoding, outbound | Yes | Uses existing registered `ze-ike:show-vpn-ipsec-dataplane-*` RPCs and `vpp` dataplane registration; no new switch or central list. |
| Registration over hardcoding, inbound | Yes | Searched `internal/component/ike/cmd/` and `internal/component/ike/dataplane/`; no new command name, backend name, or scenario name is introduced. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|------------|---------------------------------|----------|--------------|--------|
| A-1 | VPP v26.06 (`ze-vpp-deployment`) accepts vendored GoVPP v0.13.0 `IpsecSaV5Dump` (`ipsec_sa_v5_dump`), `IpsecSpdsDump`, and `IpsecSpdDump` CRCs and returns `IpsecSaV5Details` with valid `AntiReplayWindowSize` and `StatIndex` | Read `src/vnet/ipsec/ipsec.api` (`ipsec_sa_v5_details`) and `src/vnet/ipsec/ipsec_api.c` (`send_ipsec_sa_v5_details`) at pinned `c3200b88dc` and matching types in `vendor/go.fd.io/govpp/binapi/ipsec/ipsec.ba.go` | If `ipsec_sa_v5_dump` CRC differs on v26.06, fall back to `IpsecSaV3Dump` and mark `ReplayWindowUnknown: true` (never emitting bitmap as size) | Live real-VPP v26.06 run on `Rex Claude` (`./le test deployment vpp scenario ipsec`, commit `c510cdaa10`, `E_VPP_GREEN=0`, `TestVPPRealReadbackProbe`: `readback-ok sas=5 policies=21 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144`) | confirmed |
| A-2 | VPP v26.06 exports `/net/ipsec/sa` in `/run/vpp/stats.sock` as `adapter.CombinedCounterStat` indexed by `IpsecSaV5Details.StatIndex`, and `statsclient.StatsClient.DumpStats("^/net/ipsec/sa$")` reads exact packet and byte counts matching `vppctl show ipsec sa` after ESP decryption | Read `src/vnet/ipsec/ipsec_sa.c` (`ipsec_sa_counters`, `.stat_segment_name = "/net/ipsec/sa"`) and `vendor/go.fd.io/govpp/adapter/stats_api.go` (`CombinedCounterStat`, `ReduceCombinedCounterStatIndex`) | If `/net/ipsec/sa` is absent or differently typed on live v26.06, diagnose exact stat entry name/type in `DumpStats` and adjust | Live real-VPP v26.06 run on `Rex Claude` (`./le test deployment vpp scenario ipsec`, commit `c510cdaa10`, `probe-readback`: `readback-ok sas=5 policies=21 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144`, untouched foreign SA `0`/`0`) | confirmed |
| A-3 | `ze-vpp-deployment` starts VPP with `statseg { socket-name /run/vpp/stats.sock }` accessible to `TestVPPRealReadbackProbe` when `VPPManager` connects | Verified `internal/le/test/deployment/vppifacescenarios.go` (`vppIfaceVPPConfig`), `vppevidencescenarios.go`, and `vpp_real_integration_test.go` (`connectRealVPP`, `SocketPath: "/run/vpp/stats.sock"`) | Configure `statseg` socket in the `ipsec` evidence VPP container startup if missing | Live `./le test deployment vpp scenario ipsec` run on `Rex Claude` (commit `c510cdaa10`, `E_VPP_GREEN=0`, `readback-ok sas=5 policies=21 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|-----------------------|
| R-1 | Successful enumeration turns absent counters or absent limits into fabricated zero values | `bytes-hard: 0` or `bytes: 0` when stats segment failed or is absent | Fail `ListSAs` when stats read fails or `StatIndex` is out of bounds; set `LimitsUnknown: true` on VPP so `show_dataplane.go` emits `null` for `bytes-hard`/`packets-hard`; unit-test both |
| R-2 | Partial SPD read hides foreign or unbound SPDs | Only `b.spdID` dumped, omitting foreign SPDs | Always iterate every `spd_id` returned by `IpsecSpdsDump` in sorted order; prove with a foreign SPD and unbound SPD on real VPP |
| R-3 | Decoded VPP key bytes escape into `SAInfo`, JSON, logs, or errors | Key hex/bytes appear in serialized `show` output or error text | Copy only `Length * 8`, immediately `clear(details.Entry.CryptoKey.Data)` and `clear(details.Entry.IntegrityKey.Data)`, never format `details` in errors, and assert key bytes are absent in serialized output |
| R-4 | XFRM-shaped identity collides or misattributes counters on `sad_id`/`stat_index` reuse | Same-SPI SAs to different destinations or rekeyed SAs mix counters | Keep `SAInfo.IfID = 0` (never `SadID` or `SwIfIndex`), join strictly by `SAIdentity{SPI, Dst, Proto, IfID: 0}`, and unit-test same-SPI different-dst and `sad_id`/`stat_index` reuse |
| R-5 | Lock-order cycle between `vppBackend.mu` and `runtimeStats.mu` | Deadlock under `-race` during concurrent `InstallSA` and `ListSAs` | Release `vppBackend.mu` after collecting GoVPP API replies and BEFORE calling `vpp.IPsecSACountersForGeneration`, re-checking VPP connection generation across the read |
| R-6 | Non-XFRM VPP read error rendered with Linux netlink cause (`CAP_NET_ADMIN` / `CONFIG_XFRM_USER`) | Operator sees misleading XFRM fix on a VPP socket error | Detect non-XFRM errors or VPP backend error sentinel in `dataplaneReadError` so VPP API/stats errors print their real VPP cause and fix |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | VPP IPsec inspection commands (`show vpn ipsec dataplane sa/policy/drift`), `show vpn ipsec` counters, IPsec health drift, and `ze_ipsec_dataplane_*` metrics on VPP; XFRM readback if `SAInfo`/`PolicyInfo`/`SPDName` defaults regress |
| How is it reverted? | Single commit revert; no schema or config migration |
| Who else touches this path? | `plan/post-release/features/spec-ipsec-dataplane-selector.md` (downstream operator selector) and `internal/component/vpp` telemetry (`runtime_stats.go`) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show vpn ipsec dataplane sa` (and `\| limit spi`) via `handleShowVPNIPsecDataplaneSA` | → | `vppBackend.ListSAs` -> `IpsecSaV5Dump` + `vpp.IPsecSACountersForGeneration` | `TestShowDataplaneVPPReadbackSA` (`internal/component/ike/cmd/show_dataplane_vpp_test.go`) |
| `show vpn ipsec dataplane policy` via `handleShowVPNIPsecDataplanePolicy` | → | `vppBackend.ListPolicies` -> `IpsecSpdsDump` + `IpsecSpdDump` | `TestShowDataplaneVPPReadbackPolicy` (`internal/component/ike/cmd/show_dataplane_vpp_test.go`) |
| `show vpn ipsec dataplane drift`, `show vpn ipsec` counters, `ObserveDataplane`, `publishDataplaneGauges` | → | `vppBackend.ListSAs(0)` + `SAIdentity` join | `TestShowDataplaneVPPDriftAndCounters` (`internal/component/ike/cmd/show_dataplane_vpp_test.go`) + `TestMetricsVPPReadback` (`internal/component/ike/engine/metrics_vpp_test.go`) |
| Real VPP v26.06 live SAD/SPD + `/net/ipsec/sa` stats | → | `vppBackend.ListSAs` & `ListPolicies` + `vpp.IPsecSACountersForGeneration` | `TestVPPRealCleartextProbe` (`internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go`) driven by `./le test deployment vpp scenario ipsec` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | VPP holds Ze-installed SAs and foreign SAs (including both `SADirIn` and `SADirOut`, AEAD and CBC+HMAC, same SPI to two distinct destinations), with `/net/ipsec/sa` stats available | `vppBackend.ListSAs(0)` returns every SA VPP holds (Ze and foreign) with accurate SPI, Src/Dst, `IfID: 0`, Proto, Mode, Dir, canonical Encryption/Integrity names and key bit lengths, `ReplayWindow` size (not bitmap), `OptionsRead`/`Options` for tunnel-mode SAs (`OptionsRead: false` for transport-mode SAs), live packet/byte counters from `/net/ipsec/sa`, `LimitsUnknown: true`, and zero `AddedAt`/`UsedAt`. An empty VPP SAD returns an empty slice and `nil` error. | Transport-mode SAs carry `OptionsRead: false` and nil `Src`/`Dst` because VPP `send_ipsec_sa_v5_details` encodes `entry.tunnel` only when `IS_TUNNEL` is set. |
| AC-2 | `vppBackend.ListSAs(ifID)` called with `ifID != 0` | Returns `nil` and an error wrapping `ErrNotSupported` naming that VPP has no XFRM `if_id` filter; never ignores the filter or treats `ifID` as `SadID` or `SwIfIndex`. | None. |
| AC-3 | VPP holds Ze-installed policies (Child SA, operator, IKE bypass) on Ze's bound SPD, plus foreign SPD entries (in Ze's SPD and in a separate foreign/unbound SPD), including a non-CIDR IP range (`10.0.0.1-10.0.0.5`), a non-exact/non-any port range (`1000-2000`), a `RESOLVE` entry, and a PROTECT entry referencing an absent `sa_id` | `vppBackend.ListPolicies()` returns EVERY entry across EVERY SPD VPP holds: Ze entries carry their recorded `Owner`/`OwnerKnown`/`Role` and bound WAN interface `SPDName()`, foreign/unbound SPDs carry `"vpp-spd-<id>"` and `OwnerKnown: false`/`Role: PolicyRoleUnspecified`, inbound local/remote and priority sign and `255 -> 0` protocol are inverted accurately, non-CIDR IP and port ranges are preserved verbatim without widening, `RESOLVE` renders `"resolve"`, and the PROTECT entry referencing an absent SA remains present with nil tunnel endpoints and unknown mode. | Policies whose referenced SA is absent in VPP report nil `TunnelSrc`/`TunnelDst` and `Mode: 0` (`unknown`) because VPP SPD entries store only `sa_id`. |
| AC-4 | Public handlers `show vpn ipsec dataplane sa` (all and `\| limit spi <spi>`), `show vpn ipsec dataplane policy`, `show vpn ipsec dataplane drift`, `show vpn ipsec`, `checkIPsecHealth`, and `IPsecMetrics.Update` run against `vppBackend` | `show vpn ipsec dataplane sa` renders sorted VPP SA rows with `bytes`/`packets` populated and `bytes-hard: null`, `packets-hard: null`; `show vpn ipsec dataplane policy` renders VPP SPD rows including foreign ranges and `"resolve"`; `show vpn ipsec`, drift, health, and `ze_ipsec_dataplane_*` join by `SAIdentity{SPI, Dst, Proto, IfID: 0}` across `sad_id`/`stat_index` reuse. | None. |
| AC-5 | VPP SAD reply carries encryption and integrity key bytes | `CryptoKey.Data` and `IntegrityKey.Data` are zeroed in place immediately after reading `Length`; zero key bytes appear in `SAInfo`, serialized `show vpn ipsec dataplane sa \| json`, logs, or error text. | None. |
| AC-6 | VPP binary-API dump fails, returns malformed/inverted range or unknown protocol/action, VPP connection generation changes mid-read, `/net/ipsec/sa` stats read fails, or an SA's `StatIndex` is out of bounds | `ListSAs` / `ListPolicies` return an explicit error (never partial rows and never fabricated zero counters); `show vpn ipsec dataplane sa/policy/drift` return `StatusError` naming the VPP cause (never blaming Linux `CAP_NET_ADMIN`/`CONFIG_XFRM_USER`); `show vpn ipsec` keeps engine belief with null counters and `counters-known: false`; `publishDataplaneGauges` clears both `ze_ipsec_dataplane_*` gauge families. | None. |
| AC-7 | Live real VPP v26.06 (`./le test deployment vpp scenario ipsec` on `Rex Claude`) with Ze SAs + foreign SA + foreign SPD + non-CIDR range + absent-SA PROTECT + real decrypted ESP frames | `vppBackend.ListSAs(0)` returns all installed SAs with non-zero packet and byte counters from `/net/ipsec/sa` matching `vppctl show ipsec sa` after ESP decryption (and zero on untouched SAs), `vppBackend.ListPolicies()` returns Ze + foreign entries across multiple SPDs with non-CIDR range and absent-SA PROTECT intact, and serialized `handleShowVPNIPsecDataplaneSA` JSON contains zero key bytes. | None. |
| AC-8 | Existing Linux XFRM readback tests (`internal/component/ike/dataplane`, `internal/component/ike/cmd`, `internal/component/ike/engine`) | Every existing XFRM SA, policy, drift, `show vpn ipsec`, and metric test passes unchanged with byte-identical XFRM semantics. | None. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `show vpn ipsec dataplane sa` and `show vpn ipsec dataplane sa \| limit spi <spi>` on VPP | RPC `ze-ike:show-vpn-ipsec-dataplane-sa` -> `handleShowVPNIPsecDataplaneSA` -> `vppBackend.ListSAs(0)` -> `IpsecSaV5Dump` + `vpp.IPsecSACountersForGeneration` | `TestShowDataplaneVPPReadbackSA` + live `TestVPPRealCleartextProbe` |
| 2 | Runs `show vpn ipsec dataplane policy` on VPP with Ze and foreign SPDs | RPC `ze-ike:show-vpn-ipsec-dataplane-policy` -> `handleShowVPNIPsecDataplanePolicy` -> `vppBackend.ListPolicies()` -> `IpsecSpdsDump` + `IpsecSpdDump` | `TestShowDataplaneVPPReadbackPolicy` + live `TestVPPRealCleartextProbe` |
| 3 | Runs `show vpn ipsec`, `show vpn ipsec dataplane drift`, health check, and metrics scrape on VPP (including during stats/API failure) | `ObserveDataplane()` -> `vppBackend.ListSAs(0)` -> `SAIdentity` join / fail-closed clear | `TestShowDataplaneVPPDriftAndCounters` + `TestMetricsVPPReadback` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestIPsecSACountersForGeneration` (`internal/component/vpp/runtime_stats_ipsec_test.go`) | Reduces multi-worker `CombinedCounterStat` for `/net/ipsec/sa`, refuses missing/wrong-type stat entry, retired generation, closed lease, and wrong API owner | PASS |
| `TestVPPListSAsMapsFieldsAndCounters` (`internal/component/ike/dataplane/vpp_readback_test.go`) | AC-1, AC-2, AC-5: maps `IpsecSaV5Details` (AEAD/CBC, in/out, tunnel/transport, `AntiReplayWindowSize`, tunnel DF/DSCP options, `LimitsUnknown: true`, `IfID: 0`), attaches `/net/ipsec/sa` counters, zeroes key bytes, refuses `ifID != 0`, handles empty SAD | PASS |
| `TestVPPListSAsFailsClosedOnErrors` (`internal/component/ike/dataplane/vpp_readback_test.go`) | AC-6: API dump error, stats error, out-of-bounds `StatIndex`, generation change mid-read, unknown proto | PASS |
| `TestVPPListPoliciesMapsAllSPDsAndForeignRanges` (`internal/component/ike/dataplane/vpp_readback_test.go`) | AC-3, AC-6: enumerates Ze + foreign + unbound SPDs, joins `Owner`/`Role`/`SPDLabel`, inverts inbound local/remote + priority + proto `255 -> 0`, preserves non-CIDR IP ranges, non-exact port ranges, `RESOLVE`, and absent-SA PROTECT; rejects inverted ranges / family mismatch / unknown action | PASS |
| `TestVPPRangeToCIDRAndPortRangeBoundary` (`internal/component/ike/dataplane/vpp_readback_test.go`) | Boundary tests for IPv4/IPv6 CIDR vs non-CIDR ranges (`/0`, `/32`, `/128`, adjacent non-aligned, inverted) and port ranges (`0..65535`, `0..0`, `65535..65535`, `1000..2000`, inverted) | PASS |
| `TestShowDataplaneVPPReadbackSA` & `TestShowDataplaneVPPReadbackPolicy` & `TestShowDataplaneVPPDriftAndCounters` (`internal/component/ike/cmd/show_dataplane_vpp_test.go`) | AC-4, AC-5, AC-6: full public handlers over `vppBackend`, SPI filter, null limits/counters, zero key leakage in JSON, VPP error text without XFRM netlink causes, `sad_id`/`stat_index` reuse survival | PASS |
| `TestMetricsVPPReadback` (`internal/component/ike/engine/metrics_vpp_test.go`) | AC-4, AC-6: `publishDataplaneGauges` publishes `if_id="0"` SA count and peer drift on VPP readback success and clears both families on VPP readback failure | PASS |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `ListSAs(ifID)` filter on VPP | `0` only | `0` | N/A (`uint32`) | `1` (returns `ErrNotSupported`) |
| `StatIndex` lookup in `/net/ipsec/sa` | `0 .. len(counters)-1` | `len(counters)-1` | N/A (`uint32`) | `len(counters)` (returns error) |
| Port range `[start, stop]` | `0 <= start <= stop <= 65535` | `65535` | `start > stop` (returns error) | N/A (`uint16`) |
| IPv4 / IPv6 address range `[start, stop]` | `start <= stop`, same AF | `255.255.255.255` / `ffff::ffff` | `start > stop` or mixed AF (returns error) | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestVPPRealReadbackProbe` (`probe-readback` in `runCleartextProbe`) | `internal/component/ike/dataplane/vpp_real_readback_integration_test.go` + `./le test deployment vpp scenario ipsec` | Live real VPP v26.06 SAD/SPD readback, `/net/ipsec/sa` live counters after real ESP decryption (`readback-ok sas=5 policies=21 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144`), foreign SA/SPD, IPv4 + IPv6 non-CIDR ranges, TCP port range, foreign linked PROTECT, and zero key leakage. Live VPP v26.06 `ipsec_add_del_policy` enforces `ipsec_sa_find_and_lock` (-11) on absent-SA `PROTECT` add and returns `UNIMPLEMENTED` (-9) on `RESOLVE` add; absent-SA `PROTECT` resilience and `RESOLVE` decoding remain unit-tested in `TestVPPListPoliciesMapsAllSPDsAndForeignRanges` | PASS |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ipsec` (`./le test deployment vpp scenario ipsec`) | `internal/le/test/deployment/` | Real patched VPP v26.06 (`ze-vpp-deployment`) | End-to-end GoVPP `IpsecSaV5Dump`, `IpsecSpdsDump`, `IpsecSpdDump`, and `/net/ipsec/sa` stats-segment readback against live VPP v26.06 (`E_VPP_GREEN=0` at commit `c510cdaa10`, `probe-readback`: `readback-ok sas=5 policies=21 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144`) | PASS |

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Uses existing `ze-ike:show-vpn-ipsec-dataplane-*` RPCs and `ze-ike:show-vpn-ipsec`; no new YANG leaf or RPC |
| YANG validation constraints | No | No YANG changes |
| YANG custom validators | No | No YANG validators added |
| CLI commands/flags | No | Existing `show vpn ipsec dataplane sa/policy/drift` and `show vpn ipsec` commands |
| CLI grammar (keyword before value) | N-A | No new CLI grammar |
| Editor autocomplete | No | No config leaves added |
| Functional test for new RPC/API | No | Existing RPCs tested via `show_dataplane_vpp_test.go` and real-VPP `ipsec` deployment scenario |
| Pipe completeness | No | Existing `command.ApplyPipes` handles `plugin.Map` unchanged |
| Env var registration | No | No new env vars |
| Doctor check for runtime dependencies | No | Reuses existing `vpp` `runtimeStats` doctor check (`codeDoctorVPPStats`) |
| Doctor code per problem class | No | No new doctor problem class; stats unavailability already raises `codeDoctorVPPStats` |
| Prometheus counters/metrics | No | Uses existing `ze_ipsec_dataplane_sa_count` and `ze_ipsec_dataplane_drift` |
| BGP family surface (new SAFI / capability / attribute) | N-A | IPsec VPP readback, not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | VPP IPsec remains unselectable by operators until `plan/post-release/features/spec-ipsec-dataplane-selector.md` lands; checked `features/ikev2-engine.md` and `features/ipsec-mobike.md` |
| 2 | Config syntax changed? | No | No config syntax changes |
| 3 | CLI command added/changed? | No | No CLI command name/argument changes |
| 4 | API/RPC added/changed? | No | Existing RPC methods; nullable `bytes-hard`/`packets-hard` and foreign range strings documented in `docs/architecture/ike/ipsec-dataplane-inspection.md` |
| 5 | Plugin added/changed? | No | No new plugin |
| 6 | Has a user guide page? | No | `docs/guide/ipsec.md` and `docs/guide/vpp.md` keep VPP IPsec unselectable until `spec-ipsec-dataplane-selector`; check both for any stale statement saying VPP `ListSAs`/`ListPolicies` refuse |
| 7 | Wire format changed? | No | No protocol wire format changes |
| 8 | Plugin SDK/protocol changed? | No | No `pkg/` changes |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Inspection readback of RFC 4301 SAD/SPD; no new RFC requirement row changes |
| 10 | Test infrastructure changed? | No | Real-VPP deployment proof is documented in `docs/architecture/testing/interop.md` (row 12) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | VPP IPsec remains unselectable by operators |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-dataplane-inspection.md` (VPP readback, `/net/ipsec/sa` stats, nullable limits/counters, foreign ranges, `SPDLabel`), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`## Facts` row 12 live status), and `docs/architecture/testing/interop.md` (real-VPP readback check) |
| 13 | Route metadata keys added/changed? | No | Not BGP/RIB metadata |
| 14 | Prometheus counters added/changed? | No | Same two gauges (`ze_ipsec_dataplane_sa_count`, `ze_ipsec_dataplane_drift`) |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registry changes |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/ike/ipsec-dataplane-inspection.md` anchors `vpp.go -- ListSAs`, `vpp_policy.go -- ListPolicies`, `show_dataplane.go -- saInfoToMap, policyInfoToMap`; updated in Phase 4 |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No syntax change to CLI examples |

### Public Pages (BLOCKING when an operator sees the change)

Operators see no change yet: VPP IPsec remains unselectable until `plan/post-release/features/spec-ipsec-dataplane-selector.md` lands (`no-news` at closure; `docs/guide/ipsec.md` and `docs/guide/vpp.md` checked against source at implementation and closure).

## Design presentation

### What changes

This spec implements `vppBackend.ListSAs` and `vppBackend.ListPolicies` so the
existing public IPsec inspection commands (`show vpn ipsec dataplane sa`,
`show vpn ipsec dataplane policy`, `show vpn ipsec dataplane drift`,
`show vpn ipsec`) and their health/metrics consumers report what VPP actually
holds rather than refusing with `ErrNotSupported`.

1. **VPP stats-segment `/net/ipsec/sa` reader (`internal/component/vpp`):**
   `processStatsConnection` retains its already-pinned `adapter.StatsAPI`
   client alongside `*core.StatsConnection`, and `runtimeStats` exposes
   generation-bound `IPsecSACountersForGeneration(owner, generation)` which
   reads `^/net/ipsec/sa$` under `runtimeStats.mu` and sums per-worker
   `CombinedCounterStat` vectors.
2. **VPP SAD readback (`vppBackend.ListSAs`):**
   Refuses `ifID != 0` with `ErrNotSupported`. Under `b.mu`, enumerates every
   SA via `IpsecSaV5Dump`, decodes metadata (canonical algorithms, key bit
   lengths, `AntiReplayWindowSize`, direction, mode, tunnel DF/DSCP options),
   and immediately zeroes `CryptoKey.Data` and `IntegrityKey.Data` in place.
   After releasing `b.mu`, joins live packet/byte counters from
   `IPsecSACountersForGeneration` by `StatIndex`, verifies connection
   generation did not change, marks `LimitsUnknown: true` (VPP has no hard
   byte/packet ceilings), and keeps `IfID: 0`. Any API, stats, bounds, or
   generation failure returns an error.
3. **VPP SPD readback (`vppBackend.ListPolicies`):**
   Enumerates every VPP SPD via `IpsecSpdsDump` + `IpsecSpdDump(spdID, ~0)`
   (Ze's, foreign, and unbound SPDs), enriches PROTECT entries with tunnel
   endpoints/mode from a SAD dump without dropping policies whose SA is absent,
   inverts VPP's inbound local/remote swap, priority sign, and protocol `255 ->
   0`, preserves non-CIDR IP ranges, non-exact/non-any port ranges, and
   `RESOLVE` losslessly, labels Ze's bound SPD with `b.policyIface` and
   foreign/unbound SPDs with `"vpp-spd-<id>"`, and joins Ze's recorded
   `Owner`/`Role`/`ReqID` metadata.
4. **Shared consumers & real-VPP proof:**
   `show_dataplane.go` emits `null` when `CountersUnknown` or `LimitsUnknown`
   is true, renders non-CIDR/non-masked ranges and `"resolve"`, and avoids
   blaming Linux XFRM netlink on VPP read failures. `show_ipsec.go` honors
   `CountersUnknown`. Live `./le test deployment vpp scenario ipsec` proves
   `ListSAs` (with live non-zero `/net/ipsec/sa` counters after real ESP
   decryption) and `ListPolicies` (Ze + foreign SPDs, non-CIDR range, absent-SA
   PROTECT, zero key bytes) on real VPP v26.06.

### Before and after

1. **Before:** `show vpn ipsec dataplane sa` and `show vpn ipsec dataplane policy` on VPP return `ErrNotSupported`; `show vpn ipsec` reports `counters-known: false` and null counters; health drift is unknown and `ze_ipsec_dataplane_*` gauges publish no series.
   **After:** `show vpn ipsec dataplane sa` returns every SA VPP holds with live `/net/ipsec/sa` packet and byte counts, true anti-replay window size, tunnel options, `bytes-hard: null`, `packets-hard: null`, and zero key bytes; `show vpn ipsec dataplane policy` returns every entry across every VPP SPD (including foreign non-CIDR ranges, `resolve`, and orphan PROTECT entries); drift, `show vpn ipsec` counters, and `ze_ipsec_dataplane_*` gauges work natively on VPP while failing closed whenever VPP API or stats fail.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Use `IpsecSaV3Dump` and report `ReplayWindow` as window size | VPP v26.06 `send_ipsec_sa_v3_details` populates `replay_window` with the 64-bit sliding bitmap `ipsec_sa_anti_replay_get_64b_window(irt)`, not the window size. `IpsecSaV5Dump` is already in vendored GoVPP v0.13.0 and carries `AntiReplayWindowSize`. |
| Open a second unpinned `statsclient.NewStatsClient` inside `ike/dataplane` | Bypasses `internal/component/vpp`'s process-witness verification and generation fence (`connectStats` / `runtimeStats`), violating `docs/research/vpp-deployment-reference.md` and duplicating shared-memory mappings. |
| Reject or widen non-CIDR foreign VPP SPD ranges into supernet CIDRs | Widening alters security policy meaning (violating O-7), and rejecting the whole dump would hide Ze's own live policies whenever a foreign VPP client installs an arbitrary IP/port range. Preserving verbatim range strings in `PolicyInfo` is lossless. |
| Return `0` counters when VPP stats segment is unavailable | Violates O-5, O-6, and `docs/architecture/ike/ipsec-dataplane-inspection.md`: fabricated zero counters look indistinguishable from an idle SA. Failing closed preserves truth across CLI, health, and metrics. |

### Documents departed from

Four prose sections of `docs/architecture/ike/ipsec-dataplane-inspection.md`
(all written when XFRM was the only readback backend; zero `## Design decisions`
rows are departed from) are extended for VPP readback while keeping Linux XFRM
output byte-identical. Phase 4 updates `docs/architecture/ike/ipsec-dataplane-inspection.md`
in the same change set:

1. **`docs/architecture/ike/ipsec-dataplane-inspection.md` — `IPsec Dataplane Inspection` (`PolicyInfo.Action`):**
   - **Before:** `PolicyInfo.Action` reports only the three RFC 4301 Section 4.4.1 dispositions (`protect`, `bypass`, `discard`), and VPP returns `ErrNotSupported`.
   - **After:** Adds `SPActionResolve` (`"resolve"`) so foreign VPP SPD entries carrying VPP's `RESOLVE` action are reported truthfully rather than substituted or silently omitted; XFRM rows remain the three RFC 4301 dispositions.
2. **`docs/architecture/ike/ipsec-dataplane-inspection.md` — `Decision: the counters come from the kernel`:**
   - **Before:** Counters come only from the Linux kernel, and `bytes-hard`/`packets-hard` are always scalar integers where `0` means no limit.
   - **After:** VPP reads live counters from VPP's `/net/ipsec/sa` stats segment (`IPsecSACountersForGeneration`) and sets `LimitsUnknown: true` so `bytes-hard` and `packets-hard` render `null` on VPP (where `ipsec_sa_t` holds no lifetime limits) instead of fabricating `0` ("unlimited"); XFRM remains unchanged (`0` for unlimited).
3. **`docs/architecture/ike/ipsec-dataplane-inspection.md` — `Decision: a policy says whether ze owns it`:**
   - **Before:** `src`/`dst` render only CIDR prefixes or `"any"`, and `src-port`/`dst-port` render only `"any"`, a decimal port, or `<port>/0x<mask>`.
   - **After:** Foreign VPP SPD entries whose inclusive address or port ranges cannot be represented as one CIDR or exact/any port render verbatim as `"<start>-<stop>"` (`SrcRange`/`DstRange`/`SrcPortRange`/`DstPortRange`) without widening or dropping; XFRM rows remain unchanged.
4. **`docs/architecture/ike/ipsec-dataplane-inspection.md` — `Decision: a policy names its SPD and its role`:**
   - **Before:** `SPDName()` maps every `IfID == 0` entry to `"node"`.
   - **After:** `PolicyInfo.SPDLabel` takes precedence over `IfID == 0` so VPP entries (which have no XFRM `if_id` and no node-wide SPD) report Ze's bound WAN interface name (for Ze's SPD) or `"vpp-spd-<spd_id>"` (for foreign/unbound VPP SPDs); XFRM leaves `SPDLabel` empty and stays unchanged.

### Choices for Thomas

none — every representation, fail-closed, process-witness, and lossless-readback requirement is settled by the approved scope (`O-1`..`O-8` above), `docs/architecture/ike/ipsec-dataplane-inspection.md`, `docs/research/vpp-deployment-reference.md`, and VPP v26.06 source (`c3200b88dc`), with zero departures from any `## Design decisions` row.

## Implementation Steps

1. **Phase 1: VPP `/net/ipsec/sa` generation-bound stats reader (MANDATORY FIRST)**
   - Tests: `TestIPsecSACountersForGeneration` (`internal/component/vpp/runtime_stats_ipsec_test.go`)
   - Subsystems: `internal/component/vpp`
   - Verify: retain `adapter.StatsAPI` on `processStatsConnection`, add `IPsecSACountersForGeneration` in `runtime_stats_ipsec.go`, prove multi-worker reduction and fail-closed on missing entry / wrong type / retired generation / closed lease
2. **Phase 2: Shared `SAInfo`/`PolicyInfo` extensions and `vppBackend.ListSAs` + `ListPolicies`**
   - Tests: `TestVPPListSAsMapsFieldsAndCounters`, `TestVPPListSAsFailsClosedOnErrors`, `TestVPPListPoliciesMapsAllSPDsAndForeignRanges`, `TestVPPRangeToCIDRAndPortRangeBoundary` (`internal/component/ike/dataplane/vpp_readback_test.go`)
   - Subsystems: `internal/component/ike/dataplane`
   - Verify: extend `SAInfo`/`PolicyInfo`/`SPAction`/`PolicyInfo.SPDName`, track `spdMeta` in `vpp_policy.go`/`vpp.go`, implement `ListSAs` and `ListPolicies` in `vpp_readback.go` with key zeroing, generation fencing, and lossless range/action conversion
3. **Phase 3: Public command handlers, counter joins, drift, and metrics tests**
   - Tests: `TestShowDataplaneVPPReadbackSA`, `TestShowDataplaneVPPReadbackPolicy`, `TestShowDataplaneVPPDriftAndCounters` (`internal/component/ike/cmd/show_dataplane_vpp_test.go`), `TestMetricsVPPReadback` (`internal/component/ike/engine/metrics_vpp_test.go`)
   - Subsystems: `internal/component/ike/cmd`, `internal/component/ike/engine` (tests only)
   - Verify: update `show_dataplane.go` (`saInfoRow`, `policyInfoRow`, `policyActionName`, `dataplaneReadError`) and `show_ipsec.go` (`sadCounters.lookup`), confirm all existing XFRM tests stay green and byte-identical
4. **Phase 4: Live real-VPP v26.06 readback proof and documentation updates**
   - Tests: live `./le test deployment vpp scenario ipsec` on `Rex Claude` (patched green + upstream red discrimination)
   - Subsystems: `internal/component/ike/dataplane`, `internal/le/test/deployment`, `docs/architecture/ike/ipsec-dataplane-inspection.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/testing/interop.md`
   - Verify: extend `TestVPPRealCleartextProbe` + `runCleartextProbe` to verify live `ListSAs(0)` (including non-zero `/net/ipsec/sa` packet/byte counts after ESP decryption and foreign SA) and `ListPolicies()` (Ze + foreign SPDs, non-CIDR range, absent-SA PROTECT, zero key leakage), resolve A-1..A-3 with live output, and update architecture docs

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-8 each backed by producing symbols, unit tests, and live real-VPP output |
| Security (O-4, R-3) | Key buffers zeroed immediately in `vpp_readback.go`; zero key bytes in `SAInfo`, JSON, logs, or errors |
| Truthfulness (O-5, O-6, O-7) | No fabricated zero counters or limits, no widened foreign ranges, no substituted actions, no partial results on error, no `SadID`/`SwIfIndex` in `IfID` |
| Concurrency (Q-7, R-5) | `b.mu` never held across `vpp.IPsecSACountersForGeneration`; generation verified before and after reads |
| XFRM preservation (AC-8) | All existing XFRM readback tests pass unchanged |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Generation-bound `/net/ipsec/sa` stats reader | `./le test unit pkg path ./internal/component/vpp/` (PASS on macOS `-race` and Linux `-race`) |
| `vppBackend.ListSAs` and `vppBackend.ListPolicies` | `./le test unit pkg path ./internal/component/ike/dataplane/` + `go test -race -tags ze_vpp ./internal/component/ike/dataplane/` (PASS on macOS and Linux) |
| Public handlers (`show_dataplane.go`, `show_ipsec.go`) and metrics VPP coverage | `./le test unit pkg path ./internal/component/ike/cmd/` + `./le test unit pkg path ./internal/component/ike/engine/` (PASS on macOS `-race` and Linux `-race`) |
| Live real-VPP v26.06 readback proof | `./le test deployment vpp scenario ipsec` on `Rex Claude` at `c510cdaa10` (`E_VPP_GREEN=0`: `readback-ok sas=5 policies=21 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144`; upstream `E_VPP_RED=1`) |
| Architecture docs updated | `./le doc check all` (zero findings on spec files; `./le doc ste check`: `OK -- no habit grew in 3 changed document(s)`) |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Key material leakage (O-4, R-3) | Verified: `dumpRawSAs` and `dumpSADLinksLocked` (`internal/component/ike/dataplane/vpp_readback.go`) call `clear(details.Entry.CryptoKey.Data)` and `clear(details.Entry.IntegrityKey.Data)` before every branch/return; proven in `TestVPPListSAsMapsFieldsAndCounters`, `TestVPPListSAsFailsClosedOnErrors`, `TestShowDataplaneVPPReadbackSA`, and live `TestVPPRealReadbackProbe` (`assertReadbackNoKeyLeak`) |
| Untrusted VPP reply bounds | Verified: `saInfoFromVPP` rejects `cryptoKeyLen > 128`, `integKeyLen > 128`, unknown proto/crypto/integ enums, and `dscp > 63`; `ListSAs` rejects `uint64(statIdx) >= uint64(len(counters))`; `vppRangeToCIDR` and `vppPortRangeToMatch` reject inverted ranges, mixed/unknown AFs, and unknown SPD actions |
| Stats segment process custody | Verified: `IPsecSACountersForGeneration` (`internal/component/vpp/runtime_stats_ipsec.go`) routes exclusively through `statsForGeneration` + `runtimeStats.mu` + `checkGeneration()` (which verifies both API generation and pidfd stats process witness) before and after `DumpStats("^/net/ipsec/sa$")` |
| Fail-closed on partial/error read | Verified: any API stream error, decode error, stats error, missing/duplicate/wrong-type `/net/ipsec/sa` stat, out-of-bounds `StatIndex`, or mid-read generation change returns `nil, err` wrapping `ErrVPPRead` (never a partial slice or fabricated zero) |

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (`e19cee69ea`) — Generation-bound VPP `/net/ipsec/sa` stats reader:**
  - Retained the already-pinned `adapter.StatsAPI` handle on `processStatsConnection` (`internal/component/vpp/stats_conn.go`, `process_transport.go`, `DumpStats`).
  - Added `CombinedCounter`, `rawStatsDumper`, `IPsecSACountersForGeneration`, `runtimeStats.ipsecSACounters`, and `reduceCombinedCounters` (`internal/component/vpp/runtime_stats_ipsec.go`) summing per-worker `CombinedCounterStat` vectors for `^/net/ipsec/sa$` under `runtimeStats.mu` with before/after `checkGeneration()` enforcement.
  - Added unit suite `TestIPsecSACountersForGeneration` (`internal/component/vpp/runtime_stats_ipsec_test.go`).
- **Phase 2 (`372a25a89e`) — Shared dataplane inspection extensions and `vppBackend.ListSAs` / `ListPolicies`:**
  - Extended `SAInfo` with `CountersUnknown` and `LimitsUnknown`, `PolicyInfo` with `SrcRange`, `DstRange`, `SrcPortRange`, `DstPortRange`, and `SPDLabel`, `SPAction` with `SPActionResolve`, and added `ErrVPPRead` and shared `encAlgNull` (`internal/component/ike/dataplane/dataplane.go`).
  - Updated `PolicyInfo.SPDName` (`policy_role.go`) so `SPDLabel` precedes `IfID == 0` (leaving `PerSocket` first and XFRM byte-identical); rejected `SPActionResolve` on XFRM and VPP install paths (`xfrm_linux.go`, `xfrm_forward_default_linux.go`, `vpp_policy.go`).
  - Tracked Ze's installation metadata (`vppSPDEntryMeta`, `b.spdMeta`, cleaned on `forgetSPDEntry`/`Close`) in `vpp.go` and `vpp_policy.go`.
  - Implemented `vppBackend.ListSAs` (`IpsecSaV5Dump` + `vpp.IPsecSACountersForGeneration` with `b.mu` released across stats, immediate `clear()` key zeroing, `IfID: 0`, `LimitsUnknown: true`, `ifID != 0` refused with `ErrNotSupported`) and `vppBackend.ListPolicies` (`IpsecSpdsDump` + `IpsecSaV5Dump` + `IpsecSpdDump(id, ~0)` across all SPDs, lossless `vppRangeToCIDR` and `vppPortRangeToMatch`, `SPActionResolve`, absent-SA `PROTECT` retention, metadata join) in `internal/component/ike/dataplane/vpp_readback.go`.
  - Added unit suites `TestVPPListSAsMapsFieldsAndCounters`, `TestVPPListSAsFailsClosedOnErrors`, `TestVPPListPoliciesMapsAllSPDsAndForeignRanges`, and `TestVPPRangeToCIDRAndPortRangeBoundary` (`vpp_readback_test.go`).
- **Phase 3 (`c2eb3c86f4`) — Public command handlers, counter joins, drift, and metrics tests:**
  - Updated `show_dataplane.go` (`saInfoRow`, `policyInfoToMap`, `policyInfoRow`, `prefixOrRangeString`, `portOrRangeString`, `policyActionName`, `dataplaneReadError`) to render `null` for `CountersUnknown`/`LimitsUnknown`, render verbatim ranges and `"resolve"`, and format `ErrVPPRead` with VPP cause/fix without invoking Linux XFRM netlink classification.
  - Updated `show_ipsec.go` (`sadCounters.lookup`, `sadCounters.countersUnknown`, `addChildCounters`) so `CountersUnknown` renders null counters and `counters-known: false`, and handled `SPActionResolve` in `spdActionName` (`internal/component/ike/engine/spd_policy.go`).
  - Added `TestShowDataplaneVPPReadbackSA`, `TestShowDataplaneVPPReadbackPolicy`, `TestShowDataplaneVPPDriftAndCounters` (`show_dataplane_vpp_test.go`), and `TestMetricsVPPReadback` (`metrics_vpp_test.go`).
- **Phase 4a (`2efcd361cb`, `03d3e9971b`, `c510cdaa10`) — Live real-VPP v26.06 readback proof:**
  - Added `TestVPPRealReadbackProbe` (`internal/component/ike/dataplane/vpp_real_readback_integration_test.go`) and wired `runReadbackProbe` / `parseReadbackProbe` into `runCleartextProbe` (`internal/le/test/deployment/vppevidencecleartext.go`) under `./le test deployment vpp scenario ipsec`.
  - Verified live on `Rex Claude` at `c510cdaa10` (`E_VPP_GREEN=0`: `readback-ok sas=5 policies=21 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144`; upstream `ligato/vpp-base:26.06-release` `E_VPP_RED=1`).
- **Phase 4b (`aaea30445e` + closure doc fix) — Architecture documentation & citer cleanup:**
  - Updated `docs/architecture/ike/ipsec-dataplane-inspection.md` (all four departed sections + VPP readback sources), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`## Facts` rows and the VPP backend readback summary paragraph), and `docs/architecture/testing/interop.md` (`probe-readback` row and anchors).
  - Updated `plan/post-release/features/spec-ike-dpd-demand-driven.md` (Demand-driven DPD background and Blast Radius) to clear live file-path citations before spec removal.

### Bugs Found/Fixed
- Live VPP v26.06 probe iteration (`03d3e9971b`, `c510cdaa10`): live VPP `ipsec_add_del_policy` enforces `ipsec_sa_find_and_lock` (-11) on absent-SA `PROTECT` add and returns `VNET_API_ERROR_UNIMPLEMENTED` (-9) on `RESOLVE` add; recorded as a verified VPP v26.06 fact in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, replaced the live probe's foreign entries with linked foreign `PROTECT` + inbound IPv6 non-CIDR `DISCARD`, and kept absent-SA `PROTECT` and `RESOLVE` decoding proven in unit tests (`TestVPPListPoliciesMapsAllSPDsAndForeignRanges`).
- Closure Step 4 documentation audit: found stale claim and moved anchors in `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (VPP backend summary paragraph before `## Vendored netlink library patch`) still claiming VPP `ListSAs`/`ListPolicies` return `ErrNotSupported`; repaired in this closure commit.

### Documentation Updates
- `docs/architecture/ike/ipsec-dataplane-inspection.md` (`aaea30445e`): updated overview, `SPActionResolve`, `ErrVPPRead`, `/net/ipsec/sa` stats and `LimitsUnknown`/`CountersUnknown`, VPP tunnel options, non-CIDR/port ranges, and `SPDLabel` (`<!-- source: internal/component/ike/dataplane/vpp_readback.go -- ListSAs, ListPolicies, dumpRawSAs, saInfoFromVPP, vppTunnelOptionsFromVPP, vppSPDActionFromVPP, vppRangeToCIDR, vppPortRangeToMatch, policyInfoFromVPP, vppForeignSPDLabel -->`, `<!-- source: internal/component/vpp/runtime_stats_ipsec.go -- IPsecSACountersForGeneration -->`, `<!-- source: internal/component/ike/dataplane/vpp_real_readback_integration_test.go -- TestVPPRealReadbackProbe -->`, `<!-- source: internal/component/ike/dataplane/dataplane.go -- ErrVPPRead, SPActionResolve -->`, `<!-- source: internal/component/ike/cmd/show_dataplane.go -- prefixOrRangeString, portOrRangeString, policyActionName, saInfoRow -->`).
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`df14138143`, `aaea30445e`, closure commit A): verified `## Facts` rows for `ipsec_sa_v5_dump`/`/net/ipsec/sa` and `ipsec_add_del_policy`, and updated VPP readback summary + anchors (`<!-- source: internal/component/ike/dataplane/vpp.go -- firstFreeSadID -->`, `<!-- source: internal/component/ike/dataplane/vpp_readback.go -- ListSAs, ListPolicies -->`, `<!-- source: internal/component/vpp/runtime_stats_ipsec.go -- IPsecSACountersForGeneration -->`).
- `docs/architecture/testing/interop.md` (`aaea30445e`): added `probe-readback` row and anchors (`<!-- source: internal/le/test/deployment/vppevidencecleartext.go -- runReadbackProbe, parseReadbackProbe -->`, `<!-- source: internal/component/ike/dataplane/vpp_real_readback_integration_test.go -- TestVPPRealReadbackProbe -->`).
- `./le doc check all`: zero findings in any spec-touched doc (only pre-existing sandbox `../wiki` & `../gh-pages` stat permission errors and two unrelated `plan/journal/` capture entries).
- `./le doc ste check` on the 3 updated docs (run by main thread): `ste check: OK -- no habit grew in 3 changed document(s)`.
- Public pages: `no-news` applies — `docs/guide/ipsec.md`, `docs/guide/vpp.md`, `docs/guide/dataplane-features.md`, `docs/comparison.md`, `features/ikev2-engine.md`, `features/ipsec-mobike.md`, and `website/` were searched (`git grep`) and read against source; VPP IPsec remains unselectable by operators until `plan/post-release/features/spec-ipsec-dataplane-selector.md` lands, and Linux XFRM command output is byte-identical. Wiki check owed to main thread (`./le doc pages list spec ipsec-vpp-dataplane-readback` outside sandbox); none of the edited pages are operator guides synced to wiki.

### Deviations from Plan
- Separated the live real-VPP readback test into its own `ze_vpp && integration` test `TestVPPRealReadbackProbe` (`internal/component/ike/dataplane/vpp_real_readback_integration_test.go`) invoked from `runCleartextProbe` via `runReadbackProbe`, rather than growing `TestVPPRealCleartextProbe` inline, so readback runs cleanly after real ESP decryption has already incremented `/net/ipsec/sa` counters.
- Because live VPP v26.06 `ipsec_add_del_policy` enforces `ipsec_sa_find_and_lock` (-11) on absent-SA `PROTECT` add and returns `UNIMPLEMENTED` (-9) on `RESOLVE` add, the live probe verifies linked foreign `PROTECT`, IPv4 non-CIDR + TCP port range `BYPASS`, and inbound IPv6 non-CIDR `DISCARD`, while absent-SA `PROTECT` and `RESOLVE` readback decoding remain covered by unit test `TestVPPListPoliciesMapsAllSPDsAndForeignRanges`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 4b updated `ipsec-dataplane-inspection.md` and `ipsec-8-ikev2-child-xfrm.md` Facts table, leaving the earlier VPP backend summary paragraph in `ipsec-8-ikev2-child-xfrm.md` stating VPP `ListSAs`/`ListPolicies` return `ErrNotSupported` with stale anchors to `vpp.go`/`vpp_policy.go` | `ListSAs` and `ListPolicies` now live in `vpp_readback.go` and implement VPP SAD/SPD readback | Closure Step 4 `git grep` for `source:` anchors pointing at changed files | Repaired `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` VPP readback summary and source anchors in closure Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| O-1: Enumerate all VPP SAs and policies (Ze + foreign), empty slice on empty VPP | Done | `internal/component/ike/dataplane/vpp_readback.go`, `ListSAs`, `ListPolicies` | Verified by unit tests and live VPP v26.06 (`sas=5 policies=21`) |
| O-2: Shared public commands (`show vpn ipsec dataplane sa` + `spi`, `policy`) expose VPP records | Done | `internal/component/ike/cmd/show_dataplane.go`, `handleShowVPNIPsecDataplaneSA`, `handleShowVPNIPsecDataplanePolicy`, `saInfoRow`, `policyInfoRow` | Verified by `TestShowDataplaneVPPReadbackSA` and `TestShowDataplaneVPPReadbackPolicy` |
| O-3: Drift, health, SA counters, and metrics consume VPP readback with distinct missing/error/zero states | Done | `internal/component/ike/cmd/show_ipsec.go`, `sadCounters.lookup`, `addChildCounters`; `internal/component/ike/engine/health_drift.go`, `ObserveDataplane`; `metrics.go`, `publishDataplaneGauges` | Verified by `TestShowDataplaneVPPDriftAndCounters` and `TestMetricsVPPReadback` |
| O-4: Key material never reaches public records, JSON, logs, or errors | Done | `internal/component/ike/dataplane/vpp_readback.go`, `dumpRawSAs`, `dumpSADLinksLocked` | Immediate `clear()` on every reply; verified in unit tests and live `assertReadbackNoKeyLeak` |
| O-5: Explicit unsupported/unknown semantics; never invent zeros, limits, ifIDs, ownership, or timestamps | Done | `internal/component/ike/dataplane/vpp_readback.go`, `ListSAs`, `saInfoFromVPP`; `show_dataplane.go`, `saInfoRow` | `ifID != 0` -> `ErrNotSupported`; `LimitsUnknown: true` -> `null`; `IfID: 0`; zero timestamps -> `""` |
| O-6: Preserve API/dump/stats/generation failures; never partial table or stale clean metrics | Done | `internal/component/vpp/runtime_stats_ipsec.go`, `IPsecSACountersForGeneration`; `vpp_readback.go`, `ListSAs`, `ListPolicies`; `show_dataplane.go`, `dataplaneReadError` | All error paths return `nil, err` wrapping `ErrVPPRead`; gauges clear all series |
| O-7: Losslessly preserve foreign ranges and `RESOLVE` without widening, substituting, or omitting | Done | `internal/component/ike/dataplane/vpp_readback.go`, `vppRangeToCIDR`, `vppPortRangeToMatch`, `vppSPDActionFromVPP` | Non-CIDR IPv4/IPv6 ranges, port ranges, and `SPActionResolve` preserved verbatim |
| O-8: Preserve observation contract, `SAIdentity` joins across rekey/reuse, and absent-SA `PROTECT` visibility | Done | `internal/component/ike/dataplane/vpp_readback.go`, `policyInfoFromVPP`; `show_dataplane_vpp_test.go`, `TestShowDataplaneVPPDriftAndCounters` | `SAIdentity{SPI, Dst, Proto, IfID: 0}` joins across reuse; absent-SA `PROTECT` retained |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestVPPListSAsMapsFieldsAndCounters`, `TestVPPRealReadbackProbe` | Ze + foreign SAs, AEAD/CBC+HMAC, in/out, tunnel/transport, `AntiReplayWindowSize`, tunnel options, `/net/ipsec/sa` counters, `LimitsUnknown: true`, `IfID: 0`, empty SAD |
| AC-2 | Done | `TestVPPListSAsMapsFieldsAndCounters`, `TestVPPRealReadbackProbe` (`ListSAs(1)`) | Returns `nil, ErrNotSupported` |
| AC-3 | Done | `TestVPPListPoliciesMapsAllSPDsAndForeignRanges`, `TestVPPRangeToCIDRAndPortRangeBoundary`, `TestVPPRealReadbackProbe` | All SPDs enumerated, metadata joined, inbound/priority/proto inverted, non-CIDR IPv4/IPv6 + port ranges + `RESOLVE` + absent-SA `PROTECT` preserved |
| AC-4 | Done | `TestShowDataplaneVPPReadbackSA`, `TestShowDataplaneVPPReadbackPolicy`, `TestShowDataplaneVPPDriftAndCounters`, `TestMetricsVPPReadback` | All public handlers, `\| limit spi`, drift, `show vpn ipsec` counters, and `ze_ipsec_dataplane_*` gauges verified |
| AC-5 | Done | `TestVPPListSAsMapsFieldsAndCounters`, `TestVPPListSAsFailsClosedOnErrors`, `TestShowDataplaneVPPReadbackSA`, `TestVPPRealReadbackProbe` (`assertReadbackNoKeyLeak`) | Key buffers zeroed in place; zero key bytes in `SAInfo` or JSON |
| AC-6 | Done | `TestIPsecSACountersForGeneration`, `TestVPPListSAsFailsClosedOnErrors`, `TestVPPListPoliciesMapsAllSPDsAndForeignRanges`, `TestShowDataplaneVPPReadbackSA`, `TestShowDataplaneVPPReadbackPolicy`, `TestShowDataplaneVPPDriftAndCounters`, `TestMetricsVPPReadback` | Fail-closed on all API/stats/bounds/decode/generation errors; `ErrVPPRead` renders VPP fix, not Linux XFRM netlink |
| AC-7 | Done | `./le test deployment vpp scenario ipsec` on `Rex Claude` at `c510cdaa10` (`E_VPP_GREEN=0`, `E_VPP_RED=1`) | Live VPP v26.06: `readback-ok sas=5 policies=21 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144` |
| AC-8 | Done | Existing XFRM tests in `internal/component/ike/{dataplane,cmd,engine}` (PASS on macOS and Linux `-race`) | XFRM readback semantics and output remain byte-identical |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestIPsecSACountersForGeneration` | Done | `internal/component/vpp/runtime_stats_ipsec_test.go`, `TestIPsecSACountersForGeneration` | PASS (macOS + Linux `-race`) |
| `TestVPPListSAsMapsFieldsAndCounters` | Done | `internal/component/ike/dataplane/vpp_readback_test.go`, `TestVPPListSAsMapsFieldsAndCounters` | PASS (`-tags ze_vpp`, macOS + Linux `-race`) |
| `TestVPPListSAsFailsClosedOnErrors` | Done | `internal/component/ike/dataplane/vpp_readback_test.go`, `TestVPPListSAsFailsClosedOnErrors` | PASS (`-tags ze_vpp`, macOS + Linux `-race`) |
| `TestVPPListPoliciesMapsAllSPDsAndForeignRanges` | Done | `internal/component/ike/dataplane/vpp_readback_test.go`, `TestVPPListPoliciesMapsAllSPDsAndForeignRanges` | PASS (`-tags ze_vpp`, macOS + Linux `-race`) |
| `TestVPPRangeToCIDRAndPortRangeBoundary` | Done | `internal/component/ike/dataplane/vpp_readback_test.go`, `TestVPPRangeToCIDRAndPortRangeBoundary` | PASS (`-tags ze_vpp`, macOS + Linux `-race`) |
| `TestShowDataplaneVPPReadbackSA` | Done | `internal/component/ike/cmd/show_dataplane_vpp_test.go`, `TestShowDataplaneVPPReadbackSA` | PASS (macOS + Linux `-race`) |
| `TestShowDataplaneVPPReadbackPolicy` | Done | `internal/component/ike/cmd/show_dataplane_vpp_test.go`, `TestShowDataplaneVPPReadbackPolicy` | PASS (macOS + Linux `-race`) |
| `TestShowDataplaneVPPDriftAndCounters` | Done | `internal/component/ike/cmd/show_dataplane_vpp_test.go`, `TestShowDataplaneVPPDriftAndCounters` | PASS (macOS + Linux `-race`) |
| `TestMetricsVPPReadback` | Done | `internal/component/ike/engine/metrics_vpp_test.go`, `TestMetricsVPPReadback` | PASS (macOS + Linux `-race`) |
| `TestVPPRealReadbackProbe` | Done | `internal/component/ike/dataplane/vpp_real_readback_integration_test.go`, `TestVPPRealReadbackProbe` | PASS live on `Rex Claude` (`E_VPP_GREEN=0`, `E_VPP_RED=1`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/vpp/process_transport.go` | Done | Retained `raw adapter.StatsAPI` and added `DumpStats` (`e19cee69ea`) |
| `internal/component/vpp/stats_conn.go` | Done | Stored pinned `client` in `processStatsConnection.raw` (`e19cee69ea`) |
| `internal/component/vpp/runtime_stats.go` | Done | Added `// Related: runtime_stats_ipsec.go` header (`e19cee69ea`) |
| `internal/component/vpp/runtime_stats_ipsec.go` | Done | Generation-bound `/net/ipsec/sa` counter reader (`e19cee69ea`) |
| `internal/component/vpp/runtime_stats_ipsec_test.go` | Done | Unit tests for `IPsecSACountersForGeneration` (`e19cee69ea`) |
| `internal/component/ike/dataplane/dataplane.go` | Done | `ErrVPPRead`, `SPActionResolve`, `CountersUnknown`, `LimitsUnknown`, range/label fields (`372a25a89e`) |
| `internal/component/ike/dataplane/policy_role.go` | Done | `SPDLabel` precedence in `PolicyInfo.SPDName` (`372a25a89e`) |
| `internal/component/ike/dataplane/vpp.go` | Done | `vppSPDEntryMeta`, `spdMeta`, test hooks (`372a25a89e`) |
| `internal/component/ike/dataplane/vpp_policy.go` | Done | `vppSPDEntryMetaFor`, `spdMeta` recording/cleanup, `SPActionResolve` refusal (`372a25a89e`) |
| `internal/component/ike/dataplane/vpp_readback.go` | Done | `ListSAs`, `ListPolicies`, range/port/option/algorithm converters (`372a25a89e`) |
| `internal/component/ike/dataplane/vpp_readback_test.go` | Done | Full VPP readback unit & boundary tests (`372a25a89e`) |
| `internal/component/ike/dataplane/xfrm_forward_default_linux.go` | Done | Explicit `SPActionResolve` refusal (`372a25a89e`) |
| `internal/component/ike/dataplane/xfrm_linux.go` | Done | Explicit `SPActionResolve` refusal and `encAlgNull` reuse (`372a25a89e`) |
| `internal/component/ike/cmd/show_dataplane.go` | Done | Nullable counters/limits, range strings, `"resolve"`, `ErrVPPRead` (`c2eb3c86f4`) |
| `internal/component/ike/cmd/show_dataplane_vpp_test.go` | Done | VPP handler/drift/counter unit tests (`c2eb3c86f4`) |
| `internal/component/ike/cmd/show_ipsec.go` | Done | `CountersUnknown` handling in `sadCounters` / `addChildCounters` (`c2eb3c86f4`) |
| `internal/component/ike/engine/spd_policy.go` | Done | `SPActionResolve` case in `spdActionName` (`c2eb3c86f4`) |
| `internal/component/ike/engine/metrics_vpp_test.go` | Done | VPP dataplane gauge unit tests (`c2eb3c86f4`) |
| `internal/component/ike/dataplane/vpp_real_readback_integration_test.go` | Done | Live real-VPP v26.06 readback probe (`2efcd361cb`, `03d3e9971b`, `c510cdaa10`) |
| `internal/le/test/deployment/vppevidencecleartext.go` | Done | `runReadbackProbe` & `parseReadbackProbe` in `runCleartextProbe` (`2efcd361cb`) |
| `docs/architecture/ike/ipsec-dataplane-inspection.md` | Done | VPP readback contract and all 4 departed sections (`aaea30445e`) |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Done | Verified Facts rows + VPP readback summary and anchors (`df14138143`, `aaea30445e`, closure Commit A) |
| `docs/architecture/testing/interop.md` | Done | `probe-readback` row and source anchors (`aaea30445e`) |

### Audit Summary
- **Total items:** 49 (8 Task outcomes + 8 ACs + 10 TDD tests + 23 files)
- **Done:** 49
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (live probe separated into `TestVPPRealReadbackProbe`; absent-SA `PROTECT`/`RESOLVE` tested in unit tests due to VPP v26.06 API enforcement on add; both recorded in Deviations from Plan)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| O-1: Enumerate VPP SAD and SPD (Ze + foreign, empty slice on empty) | Unit tests + Live real-VPP v26.06 interop | `TestVPPListSAsMapsFieldsAndCounters`, `TestVPPListPoliciesMapsAllSPDsAndForeignRanges` PASS (`-race -tags ze_vpp`); live `Rex Claude` `./le test deployment vpp scenario ipsec` at `c510cdaa10` (`E_VPP_GREEN=0`: `readback-ok sas=5 policies=21 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144`; upstream `E_VPP_RED=1`) |
| O-2: Public commands (`show vpn ipsec dataplane sa [spi]`, `policy`) expose VPP records | Unit tests over public RPC handlers | `TestShowDataplaneVPPReadbackSA` and `TestShowDataplaneVPPReadbackPolicy` PASS (`-race`, macOS + Linux) |
| O-3: Drift, health, SA counters, and Prometheus gauges consume VPP readback cleanly | Unit tests over `ObserveDataplane`, `show vpn ipsec`, `IPsecMetrics.Update` | `TestShowDataplaneVPPDriftAndCounters` and `TestMetricsVPPReadback` PASS (`-race`, macOS + Linux) |
| O-4: Zero key material reaches public records, JSON, logs, or errors | Unit tests + Live real-VPP JSON inspection | `TestVPPListSAsMapsFieldsAndCounters`, `TestVPPListSAsFailsClosedOnErrors`, `TestShowDataplaneVPPReadbackSA`, and live `TestVPPRealReadbackProbe` (`assertReadbackNoKeyLeak`) PASS |
| O-5: Explicit unsupported/unknown semantics (no fabricated zeros, limits, ifIDs, ownership, timestamps) | Unit tests + Live real-VPP v26.06 | `ListSAs(1)` returns `ErrNotSupported` (unit + live); `LimitsUnknown: true` emits `null` in `TestShowDataplaneVPPReadbackSA`; `CountersUnknown: true` emits `null` and `counters-known: false` |
| O-6: Fail closed on API, dump, stats, bounds, or generation failure | Unit tests | `TestIPsecSACountersForGeneration`, `TestVPPListSAsFailsClosedOnErrors`, `TestVPPListPoliciesMapsAllSPDsAndForeignRanges`, `TestShowDataplaneVPPReadbackSA`, `TestShowDataplaneVPPReadbackPolicy`, `TestShowDataplaneVPPDriftAndCounters`, `TestMetricsVPPReadback` PASS |
| O-7: Lossless foreign non-CIDR IP ranges, port ranges, and `RESOLVE` | Boundary/unit tests + Live real-VPP v26.06 | `TestVPPRangeToCIDRAndPortRangeBoundary`, `TestVPPListPoliciesMapsAllSPDsAndForeignRanges`, and live `TestVPPRealReadbackProbe` (IPv4 `10.0.0.1-10.0.0.5`, TCP `1000-2000`, IPv6 `2001:db8::1-2001:db8::5`) PASS |
| O-8: Preserve observation contract, `SAIdentity` joins across rekey/reuse, absent-SA `PROTECT` visibility | Unit tests | `TestShowDataplaneVPPDriftAndCounters` (same SPI to distinct destinations, rekey + reuse) and `TestVPPListPoliciesMapsAllSPDsAndForeignRanges` (orphan `PROTECT` sa_id 999 retained) PASS |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — all in-scope items (O-1..O-8, AC-1..AC-8) are implemented and verified. Operator selection of VPP IPsec and volume-lifetime enforcement on VPP were explicitly out of scope per `Ownership and Inherited Work`. | Out of scope for this spec | `plan/post-release/features/spec-ipsec-dataplane-selector.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/ipsec-vpp-dataplane-readback-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | `review_gate: OK (20 code files, clean, hashes match tmp/review/ipsec-vpp-dataplane-readback-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md)` |
| Rounds | 1 |
| Reviewer lenses used | logic+concurrency+edge-cases+removed-behavior, wiring+spec-completeness+design-documents+docs, security+allocation-safety+go-style-7-questions |

### Run 1
| # | Severity | Finding | Location |
|---|----------|---------|----------|
| doc-1 | ISSUE (repaired in closure Step 4) | Stale paragraph and moved source anchors claimed VPP `ListSAs`/`ListPolicies` still return `ErrNotSupported` and anchored them in `vpp.go`/`vpp_policy.go` | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, VPP backend summary before `## Vendored netlink library patch` |
| note-1 | NOTE | Live VPP v26.06 refuses absent-SA `PROTECT` (-11) and `RESOLVE` (-9) adds, so those two decode paths are covered in unit tests while live VPP verifies linked `PROTECT`, IPv4/IPv6 non-CIDR ranges, port range, and live `/net/ipsec/sa` counters | `internal/component/ike/dataplane/vpp_real_readback_integration_test.go`, `TestVPPRealReadbackProbe` |
| note-2 | NOTE | Go style pass (7 questions) and `./le go style check` ran across all 15 non-test Go files: 0 `panic()` reachable from a peer, all loops/bounds checked, names/lifecycles/types/returns clean (`go style: OK` on all 15 files) | All 20 touched Go files |

### Fixes applied
| # | Root cause | Fix |
|---|------------|-----|
| doc-1 | Phase 4b updated `ipsec-8-ikev2-child-xfrm.md` Facts table without updating the earlier VPP readback summary paragraph | Updated `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` VPP readback summary to document `vpp_readback.go` (`ListSAs`, `ListPolicies`) and `runtime_stats_ipsec.go` (`IPsecSACountersForGeneration`) with accurate source anchors |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | Stale VPP `ErrNotSupported` paragraph and moved source anchors | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Closure Commit A (`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/vpp/runtime_stats_ipsec.go` | Yes | `-rw-r--r--@ 1 thomas staff 3187 27 Dec 03:43 internal/component/vpp/runtime_stats_ipsec.go` (matches `HEAD` byte-for-byte) |
| `internal/component/vpp/runtime_stats_ipsec_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 10088 27 Dec 03:47 internal/component/vpp/runtime_stats_ipsec_test.go` (matches `HEAD` byte-for-byte) |
| `internal/component/ike/dataplane/vpp_readback.go` | Yes | `-rw-r--r--@ 1 thomas staff 24041 27 Dec 03:57 internal/component/ike/dataplane/vpp_readback.go` (matches `HEAD` byte-for-byte) |
| `internal/component/ike/dataplane/vpp_readback_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 43136 27 Dec 03:57 internal/component/ike/dataplane/vpp_readback_test.go` (matches `HEAD` byte-for-byte) |
| `internal/component/ike/dataplane/vpp_real_readback_integration_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 25505 27 Dec 04:42 internal/component/ike/dataplane/vpp_real_readback_integration_test.go` (matches `HEAD` byte-for-byte) |
| `internal/component/ike/cmd/show_dataplane_vpp_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 23165 27 Dec 04:10 internal/component/ike/cmd/show_dataplane_vpp_test.go` (matches `HEAD` byte-for-byte) |
| `internal/component/ike/engine/metrics_vpp_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 4627 27 Dec 04:05 internal/component/ike/engine/metrics_vpp_test.go` (matches `HEAD` byte-for-byte) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `vppBackend.ListSAs(0)` returns all Ze + foreign SAs with live `/net/ipsec/sa` counters, `LimitsUnknown: true`, `IfID: 0`, `AntiReplayWindowSize`, tunnel options | `vpp_readback.go`, `ListSAs`, `saInfoFromVPP`; `TestVPPListSAsMapsFieldsAndCounters` PASS (`-race -tags ze_vpp`); live `TestVPPRealReadbackProbe` PASS (`sas=5`, `sa1=3/216`, `sa2=2/144`, `foreign=0/0`) |
| AC-2 | `vppBackend.ListSAs(ifID != 0)` refuses with `ErrNotSupported` | `vpp_readback.go`, `ListSAs`; `TestVPPListSAsMapsFieldsAndCounters` and live `TestVPPRealReadbackProbe` (`ListSAs(1)`) PASS |
| AC-3 | `vppBackend.ListPolicies()` enumerates all SPDs losslessly (Ze metadata, foreign SPDs, non-CIDR IPv4/IPv6 ranges, port ranges, `RESOLVE`, absent-SA `PROTECT`) | `vpp_readback.go`, `ListPolicies`, `policyInfoFromVPP`, `vppRangeToCIDR`, `vppPortRangeToMatch`; `TestVPPListPoliciesMapsAllSPDsAndForeignRanges` and `TestVPPRangeToCIDRAndPortRangeBoundary` PASS; live `TestVPPRealReadbackProbe` (`policies=21`) PASS |
| AC-4 | Public handlers, `show vpn ipsec`, drift, health, and metrics consume VPP readback cleanly | `show_dataplane.go`, `show_ipsec.go`, `metrics.go`; `TestShowDataplaneVPPReadbackSA`, `TestShowDataplaneVPPReadbackPolicy`, `TestShowDataplaneVPPDriftAndCounters`, `TestMetricsVPPReadback` PASS (`-race`) |
| AC-5 | Zero key material leaks into `SAInfo`, JSON, logs, or errors | `vpp_readback.go`, `dumpRawSAs`, `dumpSADLinksLocked` (`clear`); `TestVPPListSAsMapsFieldsAndCounters`, `TestVPPListSAsFailsClosedOnErrors`, `TestShowDataplaneVPPReadbackSA`, live `assertReadbackNoKeyLeak` PASS |
| AC-6 | Fail closed on API, stats, bounds, decode, or generation errors; VPP error wording without Linux netlink causes | `runtime_stats_ipsec.go`, `IPsecSACountersForGeneration`; `vpp_readback.go`, `ListSAs`, `ListPolicies`; `show_dataplane.go`, `dataplaneReadError`; `TestIPsecSACountersForGeneration`, `TestVPPListSAsFailsClosedOnErrors`, `TestShowDataplaneVPPReadbackSA`, `TestShowDataplaneVPPReadbackPolicy`, `TestShowDataplaneVPPDriftAndCounters`, `TestMetricsVPPReadback` PASS |
| AC-7 | Live real VPP v26.06 readback proof (patched green, upstream red) | `Rex Claude` run `vpp-readback-3` at `c510cdaa10`: `SUMMARY: E_VPP_GREEN=0 E_VPP_RED=1 E_UNIT=0`; `readback-ok sas=5 policies=21 sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144` |
| AC-8 | Existing Linux XFRM readback tests pass unchanged | Scoped `-race` runs on `internal/component/ike/{dataplane,cmd,engine}` PASS on both macOS and Linux (`E_UNIT=0`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show vpn ipsec dataplane sa` (`\| limit spi`) -> `handleShowVPNIPsecDataplaneSA` -> `vppBackend.ListSAs` -> `vpp.IPsecSACountersForGeneration` | N/A (VPP IPsec unselectable in `.ci` until `spec-ipsec-dataplane-selector`; wired via `TestShowDataplaneVPPReadbackSA` + live `./le test deployment vpp scenario ipsec`) | Yes — read `show_dataplane_vpp_test.go`, `vpp_readback.go`, `vpp_real_readback_integration_test.go`, `vppevidencecleartext.go`; live `E_VPP_GREEN=0` |
| `show vpn ipsec dataplane policy` -> `handleShowVPNIPsecDataplanePolicy` -> `vppBackend.ListPolicies` | Same (`TestShowDataplaneVPPReadbackPolicy` + live `TestVPPRealReadbackProbe`) | Yes — read `show_dataplane_vpp_test.go`, `vpp_readback.go`, `vpp_real_readback_integration_test.go` |
| `show vpn ipsec dataplane drift`, `show vpn ipsec`, `ObserveDataplane`, `publishDataplaneGauges` -> `vppBackend.ListSAs(0)` | Same (`TestShowDataplaneVPPDriftAndCounters` + `TestMetricsVPPReadback`) | Yes — read `show_dataplane_vpp_test.go`, `metrics_vpp_test.go`, `show_ipsec.go`, `health_drift.go`, `metrics.go` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Live real-VPP v26.06 run on `Rex Claude` (`./le test deployment vpp scenario ipsec`, commit `c510cdaa10`, `E_VPP_GREEN=0`): `IpsecSaV5Dump`, `IpsecSpdsDump`, and `IpsecSpdDump` accepted by VPP v26.06 with `AntiReplayWindowSize == 64` and valid `StatIndex` (`readback-ok sas=5 policies=21`) |
| A-2 | confirmed | Live real-VPP v26.06 run on `Rex Claude` (`c510cdaa10`, `probe-readback`): `IPsecSACountersForGeneration` read exact `/net/ipsec/sa` counts matching `vppctl show ipsec sa` (`sa1-packets=3 sa1-bytes=216 sa2-packets=2 sa2-bytes=144`, untouched foreign SA `0/0`) |
| A-3 | confirmed | Live real-VPP v26.06 run on `Rex Claude` (`c510cdaa10`): `ze-vpp-deployment` exposed `/run/vpp/stats.sock` pinned via `VPPManager` / `runtimeStats` (`waitRealVPPStatsProvider` succeeded and `ListSAs(0)` read live counters) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Architecture: `docs/architecture/ike/ipsec-dataplane-inspection.md` | Read in full against `vpp_readback.go`, `runtime_stats_ipsec.go`, `dataplane.go`, `policy_role.go`, `show_dataplane.go`, `show_ipsec.go`; all 4 departed sections updated with source anchors (`aaea30445e`) | Yes |
| Architecture: `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Read `## Facts` and VPP backend summary against `vpp.go`, `vpp_readback.go`, `runtime_stats_ipsec.go`; repaired stale `ErrNotSupported` paragraph and moved anchors in closure Commit A | Yes |
| Test infrastructure: `docs/architecture/testing/interop.md` | Read `probe-readback` row and anchors against `vppevidencecleartext.go` (`runReadbackProbe`, `parseReadbackProbe`) and `vpp_real_readback_integration_test.go` (`TestVPPRealReadbackProbe`) (`aaea30445e`) | Yes |
| Operator guides & feature declarations (`docs/guide/ipsec.md`, `docs/guide/vpp.md`, `docs/guide/dataplane-features.md`, `docs/comparison.md`, `features/ikev2-engine.md`, `features/ipsec-mobike.md`, `website/`) | `git grep` + source read confirmed VPP IPsec stays unselectable until `spec-ipsec-dataplane-selector.md` and no guide/feature claim became wrong (`no-news`) | Yes |
| Citers of closed spec | `git grep -n spec-ipsec-vpp-dataplane-readback`: cleared live paths in `plan/post-release/features/spec-ike-dpd-demand-driven.md`; zero live file-path citations remain | Yes |
