# Firewall Architecture

Parent: [Architecture Documentation](../README.md)

The firewall subsystem translates operator configuration and plugin-owned filter rules into dataplane packet filters and NAT rules. This document is the primary architecture reference for both `internal/component/firewall` (the backend-agnostic engine, model, and multi-owner table registry) and `internal/plugins/firewall` (the Linux nftables and VPP backend plugins).

## Component vs. backend-plugin boundary

Ze splits the firewall along dependency direction so neither the firewall engine nor any table producer imports a dataplane backend directly:

- **`internal/component/firewall` (component)** owns the abstract data model (`Table`, `Chain`, `Term`, `Match`, `Action`, `Set`, `Flowtable`), the YANG schema (`yang/`), configuration parsing (`ParseFirewallConfig`), and verify-time validation (`ValidateTables`, `validate_nft_nat.go`). It also owns the 5-stage plugin engine (`runEngine`), the multi-owner table registry (`RegisterTables`, `ApplyAll`, `FlushAllTables`), table reservations (`MustReserveTableNames`), commit observers, and applied-state snapshots (`LastApplied`). Packet tracing (`EvaluatePacket`), drift auditing (`AuditTables`), sourced and dynamic `policy address-group` consumption (`sourced_reader.go`, `sourced_group.go`, `dynamic_group.go`), and firewall-scoped plugins (`plugins/irr`, `plugins/wireguard`) live here.
- **`internal/plugins/firewall` (backend plugins)** holds concrete `firewall.Backend` implementations under `internal/plugins/firewall/nft` (Linux nftables, registered as `"kernel"`) and `vpp` (VPP ACL, NAT44-ED, and classify tables, registered as `"vpp"` behind the `ze_vpp` build tag). The first release ships the Linux kernel nftables dataplane; the VPP backend works behind `ze_vpp` and is not supported in the first release.

Each backend registers its factory and optional verifier from `init()` in its own `register.go`, discovered via the generated composition root `internal/component/plugin/all/`.
<!-- source: internal/component/firewall/model.go -- Table, Chain, Term, Match, MatchFIBType, Action, Set, Flowtable -->
<!-- source: internal/component/firewall/register.go -- init -->
<!-- source: internal/component/firewall/plugins/wireguard/yang/ze-firewall-wireguard-conf.yang -- augment /iface:interface/iface:wireguard -->
<!-- source: internal/plugins/firewall/nft/register.go -- backendName, init -->
<!-- source: internal/plugins/firewall/vpp/register.go -- init -->

## Engine lifecycle and configuration pipeline

The `firewall` plugin owns two YANG config roots: `firewall` and `system conntrack`. Owning `system conntrack` starts the engine even without a `firewall {}` block so conntrack helper tables (`ze_conntrack_helpers`, `ze_conntrack_helpers_ip`) participate in the same verify, apply, and rollback transactions. The registration sets `HoldsBoot: true` because the firewall is an essential service, declares an optional dependency and `ConfigNeed` on `vpp` when `firewall backend vpp` is selected, and publishes `global-options` leaves (`all-ping`, `syn-cookies`, `source-validation`, and related settings) as sysctl defaults over the EventBus.
<!-- source: internal/component/firewall/register.go -- init, firewallSends -->
<!-- source: internal/component/firewall/engine.go -- runEngine, configureAtStart, emitGlobalOptionsSysctlDefaults -->
<!-- source: internal/component/firewall/conntrack_helpers.go -- conntrackHelperTableInet, conntrackHelperTableIP -->

Configuration parsing (`ParseFirewallConfig`) maps YANG JSON into abstract `[]Table` values, prefixes table names with `ze_`, and resolves prefixes (`address_list.go`) and protocols (`protocol.go`). It lowers `dynamic` address groups and `add-to-group` actions through `_ze_dyn_` helper chains (`dynamic_group.go`). It also synthesizes IPv6 twin terms (`expandProvidedTermV6`) for plugin-provided IPv4 sets (`provided_sets.go`). Verification (`VerifyConfig`, `parseAndVerifyFirewallSections`) runs `ValidateTables`, NAT placement checks (`validate_nft_nat.go`), reserved-name checks (`refuseReservedTableNames`), and `RunVerifier`. `ValidateTables` checks single-table dynamic-group ownership, writer presence, companion actions, and the 16-frame jump-stack limit. On reload, `OnConfigApply` wraps apply in an `sdk.Journal` so a failed apply rolls back to the previous tables.
<!-- source: internal/component/firewall/config.go -- ParseFirewallConfig, parseTableWithDatasets, expandProvidedTermV6 -->
<!-- source: internal/component/firewall/dynamic_group.go -- parseDynamicPacketSet, parseAddToGroupAction, buildTermWithDynamicHelpers, validateDynamicSingleTable, validateDynamicTableWriters, validateTableJumpDepth -->
<!-- source: internal/component/firewall/validate.go -- ValidateTables, validateMatch, validateFIBType, validateTCPFlags, validateAction -->
<!-- source: internal/component/firewall/validate_nft_nat.go -- validateNftNATBaseChain, validateNftNATAction, validateNftNATPlacement -->
<!-- source: internal/component/firewall/protocol.go -- ianaProtocolNumbers -->
<!-- source: internal/component/firewall/provided_sets.go -- providedSetOwners -->
<!-- source: internal/component/firewall/address_list.go -- ParseAddressList -->

## Backend abstraction, concurrency, and deadlines

All dataplane operations go through the `firewall.Backend` interface (`Apply`, `ListTables`, `GetCounters`, `Close`). `LoadBackend` instantiates the selected backend (defaulting to `"kernel"` on Linux in `default_linux.go`, and empty on non-Linux in `default_other.go` so firewall configuration rejects under exact-or-reject).
<!-- source: internal/component/firewall/backend.go -- Backend, RegisterBackend, LoadBackend, GetBackend, CloseBackend -->
<!-- source: internal/component/firewall/default_linux.go -- defaultBackendName -->
<!-- source: internal/component/firewall/default_other.go -- defaultBackendName -->

`ApplyAll` enforces a single-writer contract behind `reconcileMu`, the outermost firewall lock (`reconcileMu -> tableRegistry.mu -> backendsMu -> backend-internal`). Serializing snapshot creation and `Backend.Apply` together prevents stale snapshots from landing out of order and relieves backends from supporting concurrent `Apply` calls. Every backend MUST bound each dataplane round-trip to a deadline clamped to `MaxBackendDeadline` (`60s`), reporting an unanswered accepted request as `ErrKernelTimeout`. `observeApply` records reconcile latency (`ze_firewall_apply_duration_seconds`, whose highest finite bucket derives from `MaxBackendDeadline`) and timeouts (`ze_firewall_apply_timeout_total`), and logs timeouts even when telemetry is disabled.
<!-- source: internal/component/firewall/backend.go -- MaxBackendDeadline, ErrKernelTimeout -->
<!-- source: internal/component/firewall/registry.go -- reconcileMu, ApplyAll, applyAll -->
<!-- source: internal/component/firewall/metrics.go -- observeApply, bindMetrics, applyDurationBuckets -->

## Backends

### Linux nftables backend (`internal/plugins/firewall/nft`)

The `"kernel"` backend (`package firewallnft`) lowers abstract tables to `google/nftables` expressions and commits every reconcile in a single atomic Linux netlink `Flush()` batch:

- **Ownership and ordering:** `Apply` lists kernel tables, deletes owned `ze_*` tables (`shouldDeleteTable`), and runs one-shot legacy cleanup (`isLegacyTable`). Existing tables that hold surviving stateful (`SetFlagDynamic` or `SetFlagExternal`) sets are not deleted whole. Instead, `applyTableInPlace` flushes existing chains with `Conn.FlushChain`, replaces changed chains and non-surviving sets, and preserves surviving stateful sets in one atomic netlink batch (refusing unexpected incompatible pre-existing external kernel sets instead of wiping them). Within each table, `Set` objects precede `Chain` objects so `MatchInSet` resolves set IDs. Every `Chain` precedes its rules so forward `jump` and `goto` targets exist first.
- **Expression lowering and counters:** `lower_linux.go` maps `Match` and `Action` values onto nftables register operations using scratch register `r1`. `lowerFIBTypeMatch` lowers `MatchFIBType` to `expr.Fib` (`ResultADDRTYPE: true`) compared against 4-byte native-endian `uint32` `unix.RTN_*` values (single compare or anonymous constant set lookup). Concatenated address-pair sets (`SetTypeIPv4Pair`/`SetTypeIPv6Pair`) lower to PIPAPO interval sets (`Concatenation: true`, `Constant: false`, inclusive `[Key, KeyEnd]` elements) matched via `NFT_REG32_00`/`NFT_REG32_01` (IPv4) or `NFT_REG_1`/`NFT_REG_2` (IPv6) loads in `lowerPairSetLookup`. `lowerAddToGroup` lowers `add-to-group` to `expr.Dynset` (`unix.NFT_DYNSET_OP_UPDATE`) in a separate `_ze_dyn_` helper rule ahead of the verdict rule. Full-set saturation therefore never skips `accept`, `drop`, or `reject`. Each operator rule receives an anonymous `Counter` expression and stores its term name in `Rule.UserData`. Synthetic `_ze_dyn_` dispatch and insertion rules set `Term.SuppressCounter` so `addChainRules` omits duplicate counters and counts each matched packet once.
- **Safety and deadlines:** `refuseHostNetnsFirewall` (`host_netns_guard_linux.go`) fails closed if the functional-test netns harness signals isolation (`ZE_TEST_NETNS_HOST`) while the process still sits in the host network namespace. `deadline_linux.go` bounds every netlink dial with `ze.firewall.nft.netlink-timeout` (default `10s`, clamped to `[1s, MaxBackendDeadline]`) and scales transient batch socket buffers for large rulesets.
- **Readback, restore, and commands:** `readback_linux.go` reconstructs table, chain, set, flowtable, pair lookup matches (`raiseRule`), and term-name shells from the kernel. It filters synthetic `_ze_dyn_` helper chains so `ListTables` aligns with `LastApplied` for `AuditTables` and drift checks. It decodes concatenated pair sets (`PairElements`), `Set.Size`, `Set.Timeout`, and `SetElement.Expires`, and serves live `ReadDynamicSetElements` and `readLiveSetFromKernel` queries. `restore_linux.go` runs atomic filter-input replacement with receipt verification and updates tables carrying surviving stateful (`SetFlagDynamic` or `SetFlagExternal`) sets in place. `cmd_show.go` serves `show firewall ruleset` and `show firewall group` with live dynamic and external set readback. `health.go` registers the health check around `AuditTables`, `kernelcap_linux.go` checks `CONFIG_NF_TABLES`, `CONFIG_NFT_FLOW_OFFLOAD`, `CONFIG_NFT_TPROXY`, `CONFIG_NFT_SOCKET`, behavioral `firewall-concat-interval` (PIPAPO concatenated interval sets under `CONFIG_NF_TABLES`, codes `doctor-firewall-concat-interval-unavailable` and `doctor-firewall-concat-interval-unknown`), and `firewall-fib-inet` (`CONFIG_NFT_FIB_INET`, modules `nft_fib_ipv4`, `nft_fib_ipv6`, and `nft_fib_inet`, codes `doctor-firewall-fib-inet-unavailable` and `doctor-firewall-fib-inet-unknown`), and non-Linux builds compile a stub (`backend_other.go`).
<!-- source: internal/plugins/firewall/nft/firewallnft.go -- package firewallnft -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- backend.Apply, backend.shouldDeleteTable, nftBatch.applyTable, nftBatch.applyTableInPlace, nftBatch.addChainRules, backend.GetCounters -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerFamily, lowerHook, lowerChainType, lowerSet, lowerFIBTypeMatch, lowerPairSetLookup, lowerAddToGroup -->
<!-- source: internal/plugins/firewall/nft/readback_linux.go -- backend.readTables, raiseTableChains, raiseRule, backend.ReadDynamicSetElements, backend.readLiveSetFromKernel, raiseKernelSet -->
<!-- source: internal/plugins/firewall/nft/restore_linux.go -- backend.PrepareTableRestore, stageNftRestoreBatchInPlace -->
<!-- source: internal/plugins/firewall/nft/cmd_show.go -- handleShowFirewallRuleset, handleShowFirewallGroup -->
<!-- source: internal/plugins/firewall/nft/deadline_linux.go -- netlinkTimeout, withNetlinkDeadline -->
<!-- source: internal/plugins/firewall/nft/host_netns_guard_linux.go -- refuseHostNetnsFirewall -->
<!-- source: internal/plugins/firewall/nft/backend_other.go -- newBackend -->
<!-- source: internal/plugins/firewall/nft/kernelcap_linux.go -- firewallKernelCapabilities, firewallFIBInetInUse, firewallFIBInetProbe -->

### VPP backend (`internal/plugins/firewall/vpp`)

The `"vpp"` backend (`package firewallvpp`, gated by `ze_vpp`; works, post-release and not supported in the first release) translates filter chains to VPP ACLs, NAT chains to NAT44-ED state, and `set-mark`/`limit` actions to VPP classify tables. It registers a commit-time `Verifier` (`verify.go`) rejecting every unsupported match or action under exact-or-reject, and bounds GoVPP binary-API calls via `ze.firewall.vpp.reply-timeout` (`timeout_linux.go`, clamped to `[1s, MaxBackendDeadline]`, wrapping `core.ErrReplyTimeout` as `ErrKernelTimeout`). See [fw-6-firewall-vpp.md](fw-6-firewall-vpp.md) for full details.
<!-- source: internal/plugins/firewall/vpp/firewallvpp.go -- package firewallvpp -->
<!-- source: internal/plugins/firewall/vpp/timeout_linux.go -- vppReplyTimeout, newGovppOps, asDataplaneTimeout -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- Verify -->

## Multi-owner table registry and ownership rules

Multiple components and plugins program rules into the shared firewall backend without overwriting one another. Each in-process owner calls `RegisterTables(owner, tables)` followed by `ApplyAll()`. Forked plugins compiled into `ze` that have reserved table names contribute tables through the daemon's contribution RPC (`contribution.go`, `register_contribution.go`), which validates and reconciles them under the calling process's registration identity and withdraws them on process exit.

`ApplyAll` merges tables sharing `(Name, Family)` across owners (`mergeSameNameTables`, allowing `firewall-irr` to attach sets to operator tables; sourced `policy address-group` sets are lowered directly by the firewall from stored datasets owned by `address-group`), holds back any table referencing an unprovided set (`dropTablesMissingAProvidedSet`), autoloads the OS default backend if a producer registers tables without a `firewall {}` block, runs the active backend's verifier on the merged set, notifies registered `CommitObserver` callbacks around `Backend.Apply`, and publishes a deep-copied snapshot to `StoreLastApplied`. Full ownership, reservation, legacy-sweep, restore, and `flush-on-shutdown` rules live in [table-ownership-and-shutdown-flush.md](table-ownership-and-shutdown-flush.md).
<!-- source: internal/component/firewall/registry.go -- RegisterTables, ApplyAll, FlushAllTables, mergeSameNameTables, dropTablesMissingAProvidedSet -->
<!-- source: internal/component/firewall/contribution.go -- replaceContributedTables, refuseOwnerWithoutReservation, refuseUnreservedContribution -->
<!-- source: internal/component/firewall/accessor.go -- StoreLastApplied, LastApplied, ActiveBackendName -->

## Inspection, tracing, and diagnostics

- **Snapshot and CLI formatting:** `LastApplied()` exposes a deep-copied `[]Table` snapshot so show handlers and audits never race live config updates. `internal/component/firewall/cmd/show.go` formats tables and counters for text output, and `internal/component/firewall/cli/` provides the local `ze firewall` subcommand.
- **Offline packet trace:** `EvaluatePacket` (`explain.go`) evaluates a synthetic `TraceQuery` against applied tables (bounded at `maxTraceDepth = 16` for jump/goto chains) and serves the `show firewall trace` (`ze-firewall:show-trace`) RPC (`cmd_trace.go`).
- **Drift and readiness checks:** `AuditTables` (`audit.go`) compares `LastApplied()` against `Backend.ListTables()` for health checks, `drift.go` implements read-only drift reporting, `doctor_contribution.go` reports failed contributed-table restores, and `doctor_overlap.go` flags overlapping elements in configured interval sets.
<!-- source: internal/component/firewall/accessor.go -- LastApplied -->
<!-- source: internal/component/firewall/cmd/show.go -- FormatTables, FormatCounters, formatFIBType, formatTCPFlagsMatch -->
<!-- source: internal/component/firewall/cli/main.go -- Run -->
<!-- source: internal/component/firewall/explain.go -- EvaluatePacket, TraceQuery, TraceResult -->
<!-- source: internal/component/firewall/cmd_trace.go -- handleShowFirewallTrace -->
<!-- source: internal/component/firewall/audit.go -- AuditTables -->
<!-- source: internal/component/firewall/drift.go -- drift check -->
<!-- source: internal/component/firewall/doctor_overlap.go -- interval-set overlap check -->

## Specialized documents

| Document | Summary |
|----------|---------|
| [backend-command-dispatch.md](backend-command-dispatch.md) | Backend-dispatched firewall and dataplane health checks |
| [address-group-owner.md](../address-group-owner.md) | Sourced policy address groups (`url`, `dns`, and `country`), stored datasets, and firewall follow |
| [firewall-domain-group.md](firewall-domain-group.md) | Superseded stub preserving the 2026-12-11 domain-group decision and RIR feed facts |
| [firewall-irr.md](firewall-irr.md) | Matching traffic by ASN or AS-SET with fail-closed IRR prefix lists |
| [fw-6-firewall-vpp.md](fw-6-firewall-vpp.md) | VPP ACL firewall backend registered beside the kernel backend |
| [table-ownership-and-shutdown-flush.md](table-ownership-and-shutdown-flush.md) | Shared registry of firewall table and set ownership and shutdown flush |
