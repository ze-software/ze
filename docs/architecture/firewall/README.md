# Firewall Architecture

Parent: [Architecture Documentation](../README.md)

The firewall subsystem translates operator configuration and plugin-owned filter rules into dataplane packet filters and NAT rules. This document is the primary architecture reference for both `internal/component/firewall` (the backend-agnostic engine, model, and multi-owner table registry) and `internal/plugins/firewall` (the Linux nftables and VPP backend plugins).

## Component vs. backend-plugin boundary

Ze splits the firewall along dependency direction so neither the firewall engine nor any table producer imports a dataplane backend directly:

- **`internal/component/firewall` (component)** owns the abstract data model (`Table`, `Chain`, `Term`, `Match`, `Action`, `Set`, `Flowtable`), the YANG schema (`yang/`), configuration parsing (`ParseFirewallConfig`), and verify-time validation (`ValidateTables`, `validate_nft_nat.go`). It also owns the 5-stage plugin engine (`runEngine`), the multi-owner table registry (`RegisterTables`, `ApplyAll`, `FlushAllTables`), table reservations (`MustReserveTableNames`), commit observers, and applied-state snapshots (`LastApplied`). Packet tracing (`EvaluatePacket`), drift auditing (`AuditTables`), sourced and dynamic `policy address-group` consumption (`sourced_reader.go`, `sourced_group.go`, `dynamic_group.go`), and firewall-scoped plugins (`plugins/irr`, `plugins/wireguard`) live here.
- **`internal/plugins/firewall` (backend plugins)** holds concrete `firewall.Backend` implementations under `internal/plugins/firewall/nft` (Linux nftables, registered as `"kernel"`) and `vpp` (VPP ACL, NAT44-ED, and classify tables, registered as `"vpp"` behind the `ze_vpp` build tag). Both the Linux kernel nftables dataplane and the VPP dataplane are supported in the first release.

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

Configuration parsing (`ParseFirewallConfig`) maps YANG JSON into abstract `[]Table` values, prefixes table names with `ze_`, and resolves prefixes (`address_list.go`) and protocols (`protocol.go`). It lowers `dynamic` address groups and `add-to-group` actions through `_ze_dyn_` helper chains (`dynamic_group.go`). It also synthesizes IPv6 twin terms (`expandProvidedTermV6`) for plugin-provided IPv4 sets (`provided_sets.go`). Verification (`VerifyConfig`, `parseAndVerifyFirewallSections`) runs `ValidateTables`, NAT placement checks (`validate_nft_nat.go`), reserved-name checks (`refuseReservedTableNames`), and `RunVerifier`. `ValidateTables` checks single-table dynamic-group ownership, writer presence, companion actions, and the 16-frame jump-stack limit.

On reload, `OnConfigApply` keeps one undo function for the transaction. The rollback of an accepted commit puts back the backend, the tables, the sourced-group reader, the flush option and the global options. When the previous backend does not load, the rollback answers that error and still puts the rest back.

The registry gets the engine's new tables only when the apply succeeds, so a reconcile of another owner never brings refused ones in, not even while the apply runs. A first commit that fails also unloads the backend that it loaded, unless that backend holds a table of another owner. The flush option and the global options change only after a successful apply. What follows depends on what the dataplane can hold:

| The apply failed with | The dataplane holds | `OnConfigApply` |
|-----------------------|---------------------|-----------------|
| `ErrApplyUnconfirmed`: the answer was lost | The previous tables or the new ones | Applies the previous tables once |
| `sdk.ErrRunningConfigLost` | Neither for certain | Leaves the repair to the rollback of the transaction |
| Any other error, after the commit switched the backend | Nothing certain in the previous backend | Loads the previous backend and applies the previous tables once |
| Any other error | The previous tables | Returns the error, and applies nothing |

When the second apply fails too, the error carries `sdk.ErrRunningConfigLost`, and the rollback of the transaction applies the previous tables again. A plain refusal gets no second apply because the registry can hold a table of another owner that the backend refuses. The second apply would fail on it, and report a firewall that still filters as lost.

After a second apply, the error of the commit says whether the previous rules are active. When a filter restore is in progress, it says that they wait for its end.
<!-- source: internal/component/firewall/engine.go -- keptTablesAfterRefusal, answerRefusedApply -->
<!-- source: internal/component/firewall/answer.go -- CauseOf, JoinPutBackFailure, AnswerPutBack -->
<!-- test: internal/component/firewall/engine_put_back_test.go TestRollbackRestoresTablesWhenPreviousBackendDoesNotLoad, TestAnswerAfterAPutBackTellsWhatIsActive, TestAnswerOfARefusedSwitchTellsQueuedFromApplied -->
<!-- source: internal/component/firewall/sourced_reader.go -- sourcedReader.applyAndInstallVerifiedConfig, sourcedReader.rollbackAndRestoreSnapshot -->
<!-- test: internal/component/firewall/engine_failed_apply_test.go TestFailedApplyPutsThePreviousTablesBack -->
<!-- test: internal/component/firewall/engine_refused_commit_test.go TestCommitRefusedForAnotherOwnersTableKeepsTheFirewall, TestCommitWithALostAnswerAppliesThePreviousTables, TestCommitThatCannotBeUndoneIsRepairedByTheRollback, TestRefusedBackendSwitchLoadsThePreviousBackend, TestRollbackOfAnAcceptedCommitPutsTheOptionsBack, TestRefusedCommitIsNeverSeenByAnotherOwner, TestRefusedCommitSendsNoOptions, TestCommitToABackendThatDoesNotLoadChangesNothing, TestCommitLoadsTheBackendItNames, TestFirstCommitThatDoesNotStand -->
<!-- test: internal/component/firewall/engine_deleted_block_linux_test.go TestCommitThatDeletesTheFirewallBlock -->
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

`ApplyAll` enforces a single-writer contract behind `reconcileMu`, the outermost firewall lock (`reconcileMu -> tableRegistry.mu -> backendsMu -> backend-internal`). Serializing snapshot creation and `Backend.Apply` together prevents stale snapshots from landing out of order and relieves backends from supporting concurrent `Apply` calls. Every backend MUST bound each dataplane round-trip to a deadline clamped to `MaxBackendDeadline` (`60s`), reporting an unanswered accepted request as `ErrKernelTimeout`. `observeApply` records reconcile latency (`ze_firewall_apply_duration_seconds`, labeled by `result` in `ok`, `queued`, `timeout`, `error`, or `panic`, whose highest finite bucket derives from `MaxBackendDeadline`) and timeouts (`ze_firewall_apply_timeout_total`), and logs timeouts even when telemetry is disabled.

An error of `Apply` MUST say what the dataplane holds. `ErrBackendNotReady` means the dataplane is not connected yet and nothing was sent; the registry queues the tables, leaves `LastApplied` unchanged, raises `doctor-firewall-pending`, and returns `ReconcileQueued` with `LastQueuedReason() == QueuedNotConnected` (recorded under `result="queued"` rather than as an error or timeout). A plain error means the tables from before the call, so a backend that applies in steps undoes its partial work first. A change that was sent and got no answer wraps `ErrApplyUnconfirmed`. A failed undo wraps `sdk.ErrRunningConfigLost`. `ErrKernelTimeout` alone does not say that a change was sent: the kernel backend also returns it when the table list timed out.
<!-- source: internal/component/firewall/backend.go -- MaxBackendDeadline, ErrKernelTimeout, ErrApplyUnconfirmed, ErrBackendNotReady, Backend -->
<!-- test: internal/plugins/firewall/nft/unconfirmed_linux_test.go TestNftApplyReportsAnUnconfirmedBatch -->

`LoadBackend` and `CloseBackend` wait for an apply in progress. They take the same lock, so a backend switch never closes the backend that another owner applies through. A backend factory, a `Backend` method and a `CommitObserver` MUST NOT call them.
<!-- source: internal/component/firewall/registry.go -- reconcileMu, ApplyAll, applyPass -->
<!-- test: internal/component/firewall/backend_switch_test.go TestBackendIsClosedOnlyWithTheWriter -->
<!-- source: internal/component/firewall/metrics.go -- observeApply, bindMetrics, applyDurationBuckets -->

## Backends

### Linux nftables backend (`internal/plugins/firewall/nft`)

The `"kernel"` backend (`package firewallnft`) lowers abstract tables to `google/nftables` expressions and commits every reconcile in a single atomic Linux netlink `Flush()` batch:

- **Ownership and ordering:** `Apply` lists kernel tables, deletes owned `ze_*` tables (`shouldDeleteTable`), and runs one-shot legacy cleanup (`isLegacyTable`). Existing tables that hold surviving stateful (`SetFlagDynamic` or `SetFlagExternal`) sets are not deleted whole. Instead, `applyTableInPlace` flushes existing chains with `Conn.FlushChain`, replaces changed chains and non-surviving sets, and preserves surviving stateful sets in one atomic netlink batch (refusing unexpected incompatible pre-existing external kernel sets instead of wiping them). Within each table, `Set` objects precede `Chain` objects so `MatchInSet` resolves set IDs. Every `Chain` precedes its rules so forward `jump` and `goto` targets exist first.
- **Expression lowering and counters:** `lower_linux.go` maps `Match` and `Action` values onto nftables register operations using scratch register `r1`. `lowerFIBTypeMatch` lowers `MatchFIBType` to `expr.Fib` (`ResultADDRTYPE: true`) compared against 4-byte native-endian `uint32` `unix.RTN_*` values (single compare or anonymous constant set lookup). `lowerAddToGroup` lowers `add-to-group` to `expr.Dynset` (`unix.NFT_DYNSET_OP_UPDATE`) in a separate `_ze_dyn_` helper rule ahead of the verdict rule. Full-set saturation therefore never skips `accept`, `drop`, or `reject`. `lowerInputNetworkInstance`, `lowerOutputNetworkInstance`, `lowerInputInterfaceBranches`, and `lowerMatchInSetBranches` lower `network-instance` and post-L3MDEV `input-interface` matches using `meta iifname`, `meta oifname`, `meta sdifname` (`nftMetaSDIFNAME = 34`), and positive-guard twin rules (`meta iifname != { <VRF masters> }` + `meta iifname` alongside `meta iifkind == "vrf"` + `meta sdifname`, never emitting `iifkind != "vrf"`). `lowerSetCtZone` lowers `SetCtZone` (`ze_vrf_conntrack`) to a 16-bit native-endian `expr.Immediate` + `expr.Ct{Key: expr.CtKeyZONE, SourceRegister: true}` with 1-byte `NFTA_CT_DIRECTION`. Each operator rule receives an anonymous `Counter` expression and stores its term name in `Rule.UserData`; split rules sharing a term name sum into one term counter (`mergeRuleCounters`, with `_ze_dyn_` target deduplication in `collectChainCounters`). Synthetic `_ze_dyn_` dispatch and insertion rules set `Term.SuppressCounter` so `addChainRules` omits duplicate counters and counts each matched packet once.
- **Safety and deadlines:** `refuseHostNetnsFirewall` (`host_netns_guard_linux.go`) fails closed if the functional-test netns harness signals isolation (`ZE_TEST_NETNS_HOST`) while the process still sits in the host network namespace. `deadline_linux.go` bounds every netlink dial with `ze.firewall.nft.netlink-timeout` (default `10s`, clamped to `[1s, MaxBackendDeadline]`) and scales transient batch socket buffers for large rulesets.
- **Readback, restore, and commands:** `readback_linux.go` reconstructs table, chain, set, flowtable, and term-name shells from the kernel. It filters synthetic `_ze_dyn_` helper chains and collapses consecutive split rules sharing `Rule.UserData` (`isConsecutiveSplitTerm`) so `ListTables` aligns with `LastApplied` for `AuditTables` and drift checks. It decodes `Set.Size`, `Set.Timeout`, and `SetElement.Expires`, and serves live `ReadDynamicSetElements` and `readLiveSetFromKernel` queries. `restore_linux.go` runs atomic filter-input replacement with receipt verification and updates tables carrying surviving stateful (`SetFlagDynamic` or `SetFlagExternal`) sets in place. `cmd_show.go` serves `show firewall ruleset` and `show firewall group` with live dynamic and external set readback. `health.go` registers the health check around `AuditTables`, `kernelcap_linux.go` checks `CONFIG_NF_TABLES`, `CONFIG_NFT_FLOW_OFFLOAD`, `CONFIG_NFT_TPROXY`, `CONFIG_NFT_SOCKET`, `firewall-fib-inet` (`CONFIG_NFT_FIB_INET`, modules `nft_fib_ipv4`, `nft_fib_ipv6`, and `nft_fib_inet`, codes `doctor-firewall-fib-inet-unavailable` and `doctor-firewall-fib-inet-unknown`), and `firewall-conntrack-zones` (`CONFIG_NF_CONNTRACK_ZONES`, codes `doctor-firewall-conntrack-zones-unavailable` and `doctor-firewall-conntrack-zones-unknown`, enrolled in `register_kernelcap_linux.go`), and non-Linux builds compile a stub (`backend_other.go`).
<!-- source: internal/plugins/firewall/nft/firewallnft.go -- package firewallnft -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- backend.Apply, backend.shouldDeleteTable, nftBatch.applyTable, nftBatch.applyTableInPlace, nftBatch.addChainRules, backend.GetCounters, collectChainCounters -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerFamily, lowerHook, lowerChainType, lowerSet, lowerFIBTypeMatch, lowerAddToGroup, lowerInputNetworkInstance, lowerOutputNetworkInstance, lowerInputInterfaceBranches, lowerSetCtZone, nftMetaSDIFNAME -->
<!-- source: internal/plugins/firewall/nft/readback_linux.go -- backend.readTables, raiseTableChains, raiseRule, backend.ReadDynamicSetElements, backend.readLiveSetFromKernel, raiseKernelSet -->
<!-- source: internal/plugins/firewall/nft/restore_linux.go -- backend.PrepareTableRestore, stageNftRestoreBatchInPlace -->
<!-- source: internal/plugins/firewall/nft/cmd_show.go -- handleShowFirewallRuleset, handleShowFirewallGroup -->
<!-- source: internal/plugins/firewall/nft/deadline_linux.go -- netlinkTimeout, withNetlinkDeadline -->
<!-- source: internal/plugins/firewall/nft/host_netns_guard_linux.go -- refuseHostNetnsFirewall -->
<!-- source: internal/plugins/firewall/nft/backend_other.go -- newBackend -->
<!-- source: internal/plugins/firewall/nft/kernelcap_linux.go -- firewallKernelCapabilities, firewallFIBInetInUse, firewallFIBInetProbe, firewallConntrackZonesInUse -->
<!-- source: internal/plugins/firewall/nft/register_kernelcap_linux.go -- init -->
<!-- source: internal/component/firewall/conntrack_zones.go -- BuildVRFConntrackTables -->
<!-- test: internal/plugins/firewall/nft/network_instance_lower_linux_test.go TestNetworkInstanceMatchLowering, TestInputInterfaceSdifnameAndTwinRules, TestLowerSetCtZone, TestReadbackAndCounterDedupForTwinRules -->
<!-- test: internal/plugins/firewall/nft/network_instance_integration_linux_test.go TestNetworkInstanceFirewallEndToEndNetNS, TestVRFConntrackZonesCollisionNetNS -->

### VPP backend (`internal/plugins/firewall/vpp`)

The `"vpp"` backend (`package firewallvpp`, compiled behind `ze_vpp`) translates filter chains to VPP ACLs (including per-`network-instance` ACL expansion). It also lowers per-`network-instance` IPv4 NAT chains (one outside interface per instance across `default` VRF `0` and named instances `1000..1999`) to VPP NAT44-ED with VRF-scoped ownership records (`ze-nat/outside` and `ze-nat/pool`). It lowers `limit-rate` to VPP policers behind classify tables. It refuses `mark-set` because VPP has no packet mark, and refuses every `limit-rate` that VPP would apply differently.

One shared NAT planner (`planNAT`), a whole-tree masquerade-address check (`verifyVPPNATTree`), and an interface role provider (`interfaceRoleUsages`) enforce exact NAT44-ED forms at commit. The backend registers a commit-time `Verifier` (`verify.go`) that rejects unsupported matches and actions under exact-or-reject. It bounds GoVPP binary-API calls via `ze.firewall.vpp.reply-timeout` (`timeout_linux.go`, clamped to `[1s, MaxBackendDeadline]`, wrapping `core.ErrReplyTimeout` as `ErrKernelTimeout`). See [fw-6-firewall-vpp.md](fw-6-firewall-vpp.md) for full details.
<!-- source: internal/plugins/firewall/vpp/firewallvpp.go -- package firewallvpp -->
<!-- source: internal/plugins/firewall/vpp/timeout_linux.go -- vppReplyTimeout, newGovppOps, asDataplaneTimeout -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- Verify -->
<!-- source: internal/plugins/firewall/vpp/nat_plan.go -- planNAT -->
<!-- source: internal/plugins/firewall/vpp/tree_check.go -- verifyVPPNATTree -->
<!-- source: internal/plugins/firewall/vpp/interface_roles.go -- interfaceRoleUsages -->

## Multi-owner table registry and ownership rules

Multiple components and plugins program rules into the shared firewall backend without overwriting one another. An in-process owner that registers and applies calls `ApplyTables(owner, tables)`, which does both under one hold of the lock. `RegisterTables` followed by `ApplyAll` leaves a refused set in the registry, where every later reconcile fails on it. [Rule 1a](table-ownership-and-shutdown-flush.md#rule-1a-one-call-changes-a-set-and-applies-it) lists what the registry holds after each answer. A plugin that refuses its commit after any error calls `ReplaceTables`, which then leaves the registry as it was. [Tables that got no verdict](table-ownership-and-shutdown-flush.md#tables-that-got-no-verdict) and are refused later do not block another owner. Ze puts their owner back on its last accepted tables, and raises `doctor-firewall-late-refusal`.

Forked plugins compiled into `ze` that have reserved table names contribute tables through the daemon's contribution RPC (`contribution.go`, `register_contribution.go`), which validates and reconciles them under the calling process's registration identity and withdraws them on process exit.

`ApplyAll` merges tables sharing `(Name, Family)` across owners (`mergeSameNameTables`, allowing `firewall-irr` to attach sets to operator tables; sourced `policy address-group` sets are lowered directly by the firewall from stored datasets owned by `address-group`), holds back any table referencing an unprovided set (`dropTablesMissingAProvidedSet`), autoloads the OS default backend if a producer registers tables without a `firewall {}` block, runs the active backend's verifier on the merged set, notifies registered `CommitObserver` callbacks around `Backend.Apply`, and publishes a deep-copied snapshot to `StoreLastApplied`. Full ownership, reservation, legacy-sweep, restore, and `flush-on-shutdown` rules live in [table-ownership-and-shutdown-flush.md](table-ownership-and-shutdown-flush.md).

`Reconcile` does the same work and also says what became of the tables, and `ApplyTables` gives the same answer. The answer is `ReconcileApplied` when the dataplane holds them, and `ReconcileQueued` when nothing reached the dataplane yet for one of two reasons reported by `LastQueuedReason`: `QueuedRestore` (a filter restore owns the writer) or `QueuedNotConnected` (the backend answered `ErrBackendNotReady` because VPP is not connected). An error comes with `ReconcileUnspecified`. `ApplyAll` is `Reconcile` without the answer, so it returns nil for queued tables. An owner that changes other dataplane state after its tables, such as policy routing with its rules and routes, must read that answer, from `Reconcile` or `ApplyTables`, and any reader reporting queued tables queries `LastQueuedReason` so operators see the actual reason.
<!-- source: internal/component/firewall/registry.go -- RegisterTables, ApplyTables, ReplaceTables, ApplyAll, Reconcile, ReconcileResult, QueuedReason, LastQueuedReason, FlushAllTables, mergeSameNameTables, dropTablesMissingAProvidedSet -->
<!-- test: internal/component/firewall/reconcile_result_test.go TestReconcileAnswersQueuedDuringRestore -->
<!-- test: internal/component/firewall/not_ready_test.go TestNotReadyBackendQueuesTheTables, TestQueuedTextsNameTheReason -->
<!-- source: internal/component/firewall/contribution.go -- replaceContributedTables, refuseOwnerWithoutReservation, refuseUnreservedContribution -->
<!-- source: internal/component/firewall/accessor.go -- StoreLastApplied, LastApplied, ActiveBackendName -->

A dataplane can restart and lose its tables while Ze keeps running. Its backend then calls `ReapplyBackend` with the name it registered under. That is one more reconcile of every owner's tables behind `reconcileMu`, and it does nothing when another backend is active. A failure is logged and raised as `doctor-firewall-reapply`, and the next reconcile that succeeds clears it.

When a caller needs its own failure finding instead of the VPP-restart finding, it calls `ReapplyBackendWithCause` with a `ReapplyCause`. The VPP backend uses `ReapplyBackend` after a VPP restart and `ReapplyBackendWithCause` after `interface/created` and `interface/up` NAT events (raising `doctor-firewall-vpp-nat-reapply`). The firewall engine uses `ReapplyBackendWithCause` when an interface has [another device](#the-rules-are-loaded-again-when-a-device-changes). `clearReapplyFailure` withdraws all tracked findings at the next successful apply.
<!-- source: internal/component/firewall/reapply.go -- ReapplyBackend, ReapplyBackendWithCause, ReapplyCause, ReapplyFinding, clearReapplyFailure -->
<!-- source: internal/plugins/firewall/vpp/restored_linux.go -- followRestoredInterfaces -->
<!-- source: internal/plugins/firewall/vpp/nat_events_linux.go -- followNATInterfaceEvents, natEventFollower -->

## The device of an interface

A table of the configuration names an interface as the operator did, and a dataplane knows the device. `Table.ConfiguredNames` marks such a table. Its owner sets it: the parser for every table of the `firewall` block, `BuildVRFConntrackTables` for the conntrack zones, and the IRR plugin for its bindings. Every other owner writes devices, and a contributed section does too, so those tables have no mark and are written as they are.

`bindTables` gives each marked table a `Binding`: the device of each interface that the table names. It runs once in each pass, on the merged copy, before the verifier and the backend (`applyMerged`), and in `TableRestore.Prepare` for a live restore. The registry keeps the tables unbound, so each pass asks again.

| `resolveDevice` answers | The binding has | The rule |
|---|---|---|
| A device | That device | Takes its packets |
| The name itself | The name | Takes the packets of the device with that name |
| `ErrInterfaceNotFound` | No device | Stays at its place and matches nothing |
| Any other error: several cards with one MAC address, or interfaces that cannot be read | The device that a running table has for the name, or none | Stays as it was, and `doctor-firewall-interface-device` says so |

On the kernel `resolveDevice` is `iface.ResolveDevice`. On VPP it asks VPP for each interface (`iface.ResolveForBackend`), for three reasons. An interface with no selector has a name there that VPP chose, such as `ipip0` for the tunnel `branch`. `iface.ResolveDevice` hides the error for such a name and answers the name. And it answers from a cache that a deletion by Ze does not clear, because VPP then sends no event. So a tunnel that a commit deletes has no device, and its NAT does not go to the next tunnel that VPP calls `ipip0`. An interface that VPP has not made yet has none either: NAT on it is pending under its configured name, and the event of its creation loads the rules again. When the interfaces that Ze manages are not those of VPP, a name with no selector is its own device, and the backend looks for it in VPP.

One call of `bindTables` asks for 10 seconds at most, checked before each question, because every other load waits for it. The names that are left are answered as in the last row. A pass that the dataplane refuses binds again without the unanswered tables of other owners, and it can do both once more to put the previous tables back. So a pass calls it four times at most, for 40 seconds, and the last answer of each call comes on top.

The last row raises one finding for each interface on the report bus and in the log, after the pass released the lock. It names the cause and the fix for it: several cards with one MAC address, interfaces that cannot be read, or the 10 seconds that are spent. It describes the tables that the dataplane holds, so a pass that is refused or queued changes no finding. It is raised once while it lasts, and it goes when a pass or a look finds the device, or when no rule names the interface. The tables that the dataplane took have a number (`loadCount`), so a report about older tables changes nothing.

The model keeps the name of the configuration, so the groups, the trace and the web page print it. `show firewall ruleset` prints it for the members of an interface group, and prints no interface for a rule. `Table.OnDevices` answers the table as the kernel backend writes it. An absent card leaves a set, a flowtable and the members of an instance. Its single match compares with `/`, which Linux refuses as a device name. An empty name would match a packet with no input device, such as one that the router sends. A name that no entry declares is its own device, and a pattern such as `ppp*` is compared with the names of the kernel.

A flowtable also needs its device to exist, because Linux before v6.16 refuses it otherwise. The pass asks `iface.GetLink`, and keeps the kernel index in the binding. A device that does not exist is left out. When one goes, the kernel takes it out by itself, so the pass keeps the index, marks it gone, and the table compares equal. A table that is written for another reason forgets the index. The device that comes back writes the table, whatever its index is.

A member of a network instance is in the binding of a table only when a match of the table reads the members, so a change of its card writes no other table. VPP reads the members of every table.

With the kernel backend, the check of a commit refuses a pattern that fits the name of an interface with a `mac match` or an `os-name`, or of its VLAN. The pattern would match no packet of it. The refusal gives the commands for an interface group. A start loads such a rule with the others and raises `doctor-firewall-interface-pattern`, because a router with no firewall is worse than a rule that matches nothing. The check compares with the config that runs, so a commit that leaves such a rule and the interfaces it fits as they were is not refused for it. The way back from a trial that corrects the rule is still refused, because the check then sees a rule that the trial does not have (spec-commit-return-is-never-refused, AC-6).
<!-- source: internal/component/firewall/binding.go -- bindTables, resolveDevice, bindingEqual, Table.InterfaceDevice, Table.OnDevices, BoundDevice, AbsentDevice -->
<!-- source: internal/component/firewall/binding_report.go -- deviceDoubts.report, doubtCause -->
<!-- source: internal/component/firewall/validate_interface_pattern.go -- refuseSelectedPatterns, reportSelectedPatterns -->
<!-- source: internal/component/firewall/register_contribution.go -- parseContribution -->
<!-- test: internal/component/firewall/binding_test.go TestTableIsBoundOnceForEachOwner, TestVPPIsAskedForEachInterface, TestInterfaceThatIsGoneLosesItsDevice, TestUnknownDeviceIsAFinding, TestEachCauseHasItsFix, TestFlowtableFollowsTheLifeOfADevice, TestDeviceBackWithItsIndexIsWritten, TestOnDevicesWritesEveryForm, TestBindingHasOneTimeBudget, TestPatternOverASelectedInterfaceIsRefused -->
<!-- test: internal/component/firewall/plugins/irr/interface_leaves_test.go TestEveryFirewallLeafFollowsItsInterface -->
<!-- test: internal/plugins/firewall/nft/binding_integration_linux_test.go TestBoundNamesReachTheKernelRule, TestNewDeviceKeepsLearnedEntries -->

### The rules are loaded again when a device changes

The firewall engine has one worker (`deviceWorker`), which starts with it and ends with it. It looks at the devices of the running tables:

| It looks | Why |
|---|---|
| After `created`, `up` and `down` of an interface | A card came, got another name, or went. A device that is deleted comes as `down` |
| At the end of each commit that the firewall took part in, accepted or refused | The firewall can have applied before the interface component published the selectors of the commit. A refused commit has published the old ones again by then |
| Every 5 seconds | The resolver drops what it knew at the same event, and can do so after the look. The interface component hears of the end of a commit after the firewall |

A look is `bindTables` on a slice of its own that holds the tables of `LastApplied`. It asks without `reconcileMu`, so no load and no commit waits for its questions. When every interface has the device that it had, the look writes nothing. When one differs, it runs one pass of every owner's tables with `ReapplyBackendWithCause`, which binds again. Only the tables whose binding changed are written. A look that an event starts comes at least 1 second after the one before it (`deviceLookRest`), so a router where thousands of sessions connect again does not look without a pause.

When a flowtable device goes, the look also runs a pass, and the backend finds every table equal and writes nothing. The pass records in the binding that the device is gone. So its return is a difference also when it comes back with the index that it had, as a card does that went to another namespace and back. A PPPoE session that drops and returns costs one write, at its return.

A look also reports what it could not tell, because those rules run. A second card with the MAC address of `uplink` therefore raises `doctor-firewall-interface-device` when it comes, and not at the next commit.

The worker does not look while tables are queued (`LastQueuedReason`), behind a filter restore or for a VPP that is not connected. The pass that ends the queue binds them. Every answer ends the queue, a refusal by the verifier or the dataplane included.

It does not look either while a `SettlingBackend` says that its interfaces are not settled. VPP loses its interfaces when it restarts, and until the interface component has made them again, one that cannot be found says nothing ([after a VPP restart](fw-6-firewall-vpp.md#after-a-vpp-restart)).

When a load fails, the worker raises `doctor-firewall-reapply` with the interface as its subject. What it does next depends on what the dataplane holds (`heldRules`, from the contract of `Backend.Apply`):

| The load failed with | The dataplane holds | The next try | The finding goes |
|---|---|---|---|
| A plain error | The tables of before | After 30 seconds, or at once for another device | At the next pass that succeeds, or when the interface has the device of before again |
| No answer (`IsMissingAnswer`) | The tables of before, or the new ones | The same, and also when the interface has the device of before again | At the next pass that succeeds |
| `sdk.ErrRunningConfigLost` | Neither for certain | At the next look, which comes within 1 second the first time | At the next pass that succeeds |

A plain refusal after one of the last two rows settles nothing, because it leaves what was there. Any pass that succeeds does, also one of another owner. The log has one line while the failure stays the same.

The end of a commit comes through the one `OnConfigComplete` handler that the firewall has, beside the end of a restore (`registerRestore`). It wakes the worker for every transaction, at once and without the pause that an event waits for, and does not match its identifier: it releases nothing that a newer transaction holds.

The engine tells the worker to end before it flushes its tables, and waits for it after. A look in progress can read the interfaces for seconds, and the flush MUST NOT wait for that. A load that such a look still starts applies what the registry holds then, and does nothing once the backend is closed.
<!-- source: internal/component/firewall/device_worker.go -- deviceWorker, deviceLookInterval, deviceLookRest, refusedLoadTicks, heldRules, refusedLoadProblem -->
<!-- source: internal/component/firewall/backend.go -- SettlingBackend -->
<!-- source: internal/component/firewall/sourced_restore.go -- sourcedReader.registerRestore -->
<!-- source: internal/component/firewall/reapply.go -- ReapplyBackendWithCause, withdrawReapplyFinding -->
<!-- test: internal/component/firewall/device_worker_test.go TestFirewallLooksAtDevicesAgain, TestLookLoadsOnceForASessionThatReturns, TestRefusedLoadIsAFindingAndIsTriedAgain, TestRefusalEndsWithTheDeviceOfBefore, TestUnsettledLoadIsTriedAgainWithTheDeviceOfBefore, TestLookWritesADeviceThatIsBackWithItsIndex, TestLookReportsWhatItCannotTell, TestNoLookWhileTablesAreQueued, TestLookAfterTheQueueEndedWithARefusal, TestNoLookBeforeTheInterfacesAreRestored, TestDeviceWorkerWakes, TestStopDoesNotWaitForALook, TestEndOfACommitLoadsTheRules -->

## Marks reserved for Ze's routing

With the kernel backend, the check of the configured tables refuses a `mark-set` that can give a packet a mark of `0x50000` to `0x5ffff` (policy routing) or `0x5a000000` to `0x5a00ffff` (the MPLS bypass). A routing rule reads the mark whichever chain wrote it, so the check covers every chain, and it does not depend on a policy. It reads the firewall config only: `ze_pr` sets such marks on purpose and comes in through the registry. The ranges and the test of a value and mask are in `internal/core/iprule`.
<!-- source: internal/component/firewall/validate_mark.go -- refuseZeMarkSets -->
<!-- source: internal/component/firewall/engine.go -- validateConfiguredFirewallTables -->
<!-- source: internal/core/iprule/marks.go -- ZeMarkRanges, ReservedMark, FreeMarkBitsText -->
<!-- test: internal/component/firewall/validate_mark_test.go TestMarkSetRefusedInZeRanges -->

## Match on the kind of the input device

`MatchInputInterfaceKind` matches the kind of the device a packet arrives on, such as `vrf`. Only Ze's own tables use it, and the config has no word for it. The nftables backend lowers it to `meta iifkind`. The Go libraries have no name for this key, so `lower_linux.go` declares its number. A device with no kind matches no value, so a rule for every other kind follows one that takes this kind out.

Each reader of a match knows it: validation accepts a kind of 1 to 15 bytes, the text form and the web page show it in words, the trace reports it as `unevaluated`, and the VPP verifier refuses it. The drift check and the audit count chains and terms and read no match.
<!-- source: internal/component/firewall/model.go -- MatchInputInterfaceKind -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- nftMetaIIFKIND, lowerMatch -->
<!-- test: internal/component/firewall/input_kind_match_test.go TestInputKindMatchReaders -->
<!-- test: internal/plugins/firewall/nft/input_kind_match_linux_test.go TestInputKindMatchReaders, TestNftIntegrationInputInterfaceKind -->

## Inspection, tracing, and diagnostics

- **Snapshot and CLI formatting:** `LastApplied()` exposes a deep-copied `[]Table` snapshot so show handlers and audits never race live config updates. `internal/component/firewall/cmd/show.go` formats tables and counters for text output, and `internal/component/firewall/cli/` provides the local `ze firewall` subcommand.
- **Offline packet trace:** `EvaluatePacket` (`explain.go`) evaluates a synthetic `TraceQuery` against applied tables (bounded at `maxTraceDepth = 16` for jump/goto chains) and serves the `show firewall trace` (`ze-firewall:show-trace`) RPC (`cmd_trace.go`).
- **Drift and readiness checks:** `AuditTables` (`audit.go`) compares `LastApplied()` against `Backend.ListTables()` for health checks, `drift.go` implements read-only drift reporting, `doctor_contribution.go` reports failed contributed-table restores, and `doctor_overlap.go` flags overlapping elements in configured interval sets. A backend whose `ListTables` answers its own record MUST implement `RecordOnlyBackend`, as the VPP backend does. The drift check then answers `unavailable` with the reason the backend gives, because it would compare Ze's record with itself. `AuditTables` does not read this declaration, so on VPP it compares the record with itself and finds nothing.
<!-- source: internal/component/firewall/backend.go -- RecordOnlyBackend -->
<!-- test: internal/component/firewall/drift_test.go TestFirewallDriftRecordOnlyBackendUnavailable -->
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
