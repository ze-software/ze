# Spec: vrf-4e-1-plugin-by-instance -- a running plugin is found by its network instance and its name

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`). This is child 4e-1 of Phase 4: BGP (4e-2), OSPF (4f) and IS-IS (4g) in an instance need two copies of one plugin, which it builds. An operator sees a change only with a third-party plugin that says that it can run once for each instance. |
| RFC gaps | - |
| Depends | spec-vrf-4a-instance-base-and-static |
| Phase | 4e-1 |
| Handoff | - |
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 4e-1 of `plan/post-release/features/spec-vrf-4-protocols-and-services.md`, called "the parent" below. The parent holds the contracts (K-n), the proposals (P-n), the choices (C-n) and the criteria of the phase. Where this spec cites one of them, it says "parent".

Today a running plugin is found by its name. After this child it is found by two values: its network instance and its name. So one plugin can run once in the default instance and once in the instance `red`, with the same name, and neither copy sees the peers, the routes, the commands or the reports of the other one.

This child builds what parent K-4, K-5, K-6, K-13, K-15 and K-18 give to 4e-1, and the part of parent K-19 (3) that says who gets the question of the planner. It builds each row of the parent's `### Places that find a plugin by its name` and `### Changed-Wire Census` whose child is 4e-1. It does not put BGP into an instance: 4e-2 does that. Until a routing protocol runs in a network instance, a plugin that needs it is refused in a named one (AC-31). 4e-2 lifts that refusal for BGP, 4f for OSPF and 4g for IS-IS, each with the first block of its protocol in an instance.

From Phase 9 on, a third-party plugin with its own YANG can run a second time on a router of an operator. So this child also builds what that operator needs, and nothing is half visible: the instance in the lists of plugins and reports, the instance label on the metrics of a plugin, `request network instance red plugin restart <name>`, and the instance form in each fix that Ze prints about a plugin (AC-27). They are ready before the first second copy can start.

A **copy** below is one running process of a plugin that serves one network instance. A **shared plugin** is one that makes no statement about instances, so it runs once for the router. The **statement** is the declaration of parent K-15.

## Required Reading

### Architecture Docs

- [ ] `plan/post-release/features/spec-vrf-4-protocols-and-services.md` - the contracts, the places table and the census
  → Constraint: it governs. This child refines it. Where the code contradicts it, `### Where the code contradicts the parent` says so
- [ ] `docs/architecture/api/process-protocol.md` - the five stages, the tiers, the filters, the capabilities, the token
  → Constraint: the Stage 1 answer names the plugin, and an unknown key of Stage 1 is refused
- [ ] `docs/architecture/plugin/plugin-system.md` - the registration, the claims, the start and the stop
  → Decision: a claim holds in one instance
- [ ] `docs/architecture/config/transaction-protocol.md` and `docs/architecture/config/apply-ordering.md` - participants, operations and the second between two protocols
  → Decision: a participant is a pair, and the wait counts steps
- [ ] `docs/architecture/api/architecture.md` - the bus and its participants
  → Constraint: a participant of the bus is named by its configuration path. No reader splits that name
- [ ] `docs/architecture/hub-architecture.md` - the order of the protocols at a start
  → Constraint: one second between the starts of two successive protocols
- [ ] `docs/architecture/config/yang-config-design.md` - groupings
  → Constraint: a structure that is needed in two places is one grouping
- [ ] `internal/component/plugin/README.md`, `pkg/plugin/README.md`, `internal/core/README.md`, `internal/component/bgp/README.md`, `internal/core/bgp/README.md` - the borders of the components
  → Constraint: the plugin component does not import BGP, and `internal/core` imports no component

## Current Behavior (MANDATORY)

**Source files read:** (this child changes them)
- [ ] `internal/component/plugin/process/manager.go` - `ProcessManager` holds one configuration for each name, and the maps of processes, restarts, disabled and stopped plugins have the name as key. `StartMore` replaces the held configuration of a name
- [ ] `internal/component/plugin/server/server.go` - `filterProcessIn` and `runningFilterProcessIn` find the process of a filter reference: first by registration, then by the name of a foreign endpoint. `refuseAmbiguousRegistration` refuses two processes of one registration that declare filters
- [ ] `internal/component/plugin/coordinator.go` - one coordinator. `AttachReactor` refuses a second BGP reactor
- [ ] `internal/component/plugin/server/subscribe.go` - the subscriptions have the process itself as key, so a copy has its own ones already. `processNamed` and `declaredUnattached` compare a name
- [ ] `internal/component/plugin/server/reload_tx.go`, `config_tx_bridge.go` - a participant is a name. 4a gave each section, each diff and each operation the instance of its block
- [ ] `internal/component/config/transaction/orchestrator.go`, `solver.go`, `executor.go`, `orchestrator_budget.go` - the answers are matched by name, `tierFn` gets names, and `routingOwnerGroups` sorts by distance and owner name
- [ ] `internal/component/plugin/server/routing_activate.go` - the start sorts the protocols by distance and name, and waits one second before each one after the first
- [ ] `internal/core/bgp/ribevents/validation.go`, `recovery.go`, `gate_remote.go`, `flowspec.go` - one pointer for the process holds the receive gate, the selecting RIB, the FlowSpec lookup and the longest deferral
- [ ] `internal/component/bgp/importobserve/receive.go` - one observer for the process, and a second one is refused
- [ ] `internal/core/report/report.go` - an active warning has source, code and subject as key
- [ ] `internal/component/bgp/reactor/session.go`, `reactor.go` - two buffer pools for the process. Each reactor puts a new budget into both, and later writes its own need over the one before
- [ ] `internal/core/networkinstance/ref.go` - the `Ref` of 4a holds a name and a routing table, and its zero value is the default instance
- [ ] `internal/core/statestore/permissions.go` - a plugin is granted its keys by name, and `RegisterPluginKeyInstance` grants one concrete key
- [ ] `internal/component/plugin/server/dispatch.go` - `cleanupProcess` runs at the end of every process. It removes the commands, the pending requests and the subscriptions by process, and everything else by name. `emitParticipantExit` tells the bus the name of the endpoint that ended, and no instance
- [ ] `internal/component/bgp/reactor/register_process_replacement.go` - at the end and at the replacement of any process, the one reactor gets the name. A replaced name makes it repeat the state "up" of its peers and ask them for a route refresh
- [ ] `internal/component/config/plugin_verify.go`, `loader.go` - `verifyTree` calls `refuseUnresolvableDependencies` for a commit and for `ze config validate`. A start does not go through it: `ReadConfigForStart` ends in `finalizeConfigLoad`, which resolves the dependencies with `ExpandDependencies`

**Behavior to preserve:**
- Each name, message, command, metric, log line, report and wait of a router of today, with or without instances
- A plugin that a third party wrote runs with no edit
- `static` stays one process that serves every instance, and so does `redistribute`
- Two blocks that run one compiled-in plugin without filters stay allowed, as today
- A crash of one plugin follows its failure policy as today

**Behavior to change:** inside Ze, each lookup of a running plugin names an instance. On a router with no third-party plugin that has the statement, an operator sees no change (AC-20), also after Phase 13, when the BGP plugins of Ze have it. Where a third-party plugin has it, the operator sees one process for each instance that uses the plugin, and Ze names the instance of each (AC-27).

### Where the code contradicts the parent

Rows 1 to 4 say how this child reads the parent beside the code. Rows 5 to 8 moved work or added a rule: their second column is the parent as it was before, and it says the same as this child now.

| # | The parent says | The code has | What this child does |
|---|-----------------|--------------|----------------------|
| 1 | The owner of an operation gets the instance beside it (census). The own block of one instance in the request to decompose is 4e-1, on the field that came with 4a | 4a landed a field `network-instance` on the request and on the operation. On an operation it is the instance of the block and not of the owner: `static` is shared, and owns an operation of `red` | The owner gets a value of its own, `owner-instance`, which the engine fills. The field of 4a keeps its meaning |
| 2 | No configuration can start a second BGP before 4e-2, and a third-party plugin with YANG of its own can have two copies from 4e-1 on (K-15) | True. But such a plugin can depend on a routing protocol. The copy of `red` would then ask for a BGP plugin in `red`, or attach to the OSPF or the IS-IS of the default instance, because those two are one process each | The copies start only in Phase 9, when every lookup knows the instance. One that needs BGP, OSPF or IS-IS is refused by name until 4e-2, 4f or 4g (`### A copy that needs a routing protocol`) |
| 3 | The SDK function `InstanceName` gives the name | True, and the word misleads now | The instance has a function of its own, `NetworkInstance`, and the comment of `InstanceName` says that it is the name of the process |
| 4 | `RegisterBatchValidator` is a holder that takes one value for each instance | The RPC already goes to the plugin that registered the command. The pointer serves callers in the same process only | The RPC asks in the instance of its caller from Phase 6 on. The pointer moves into the holder of each instance in Phase 12 |
| 5 | 4e-2 has the instance in the output about plugins and reports, the label of the `ze_plugin_*` metrics, the restart command of `red`, and the printed fixes | By row 2, an operator can have a second copy from Phase 9 on | Moved from 4e-2 to Phases 8 and 9 here. What only BGP prints or measures stays in 4e-2 |
| 6 | 4e-2 has three changes: a copy is asked to decompose its own block of its own instance (K-19 (3)), the departure from "own root alone", and "a reload stops a plugin only when", judged for each instance | A copy cannot commit or stop without them | Moved from 4e-2 to Phases 5 and 9 here. The disturbed addresses of an instance in that request stay in 4e-2 |
| 7 | Nothing says what the default copy of an external plugin does when only `red` uses the plugin | It would put its filters, claims and capabilities into the default instance | `### When an instance uses a plugin` |
| 8 | The holders are those of `ribevents`, `bridge.go`, `importobserve` and the package variables that R-2 finds | More functions set or clear one value for the process, such as `SetOriginValidator` | `### One decision for each holder` has the search and a decision for each |

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Key of a configuration section | `pkg/plugin/rpc/section_key.go`, `SectionKey` | Root and instance of one block | Extends: the block of `red` goes to the copy of `red` with it |
| Instance with its routing table | `internal/core/networkinstance/ref.go`, `Ref` | Name and table, and the zero value is the default instance | Does not apply as the key: a caller that forgets it would get the default instance, and a changed table would change the key |
| Command form of an instance | `internal/component/plugin/server/instance_command.go` | `show network instance red ...` reaches a command that supports an instance | Extends: the command goes to the copy of that instance |
| Value for each table | `internal/core/rib/policy/rpki.go`, `PublishLocalOriginAS` | One value for each routing table | The same shape for the BGP holders, with the instance as key |
| Subscriptions by process | `internal/component/plugin/server/subscribe.go`, `SubscriptionManager` | The process pointer is the key | Kept. Only the filters and the scope of an event change |
| Graph of the dependencies | `internal/component/plugin/registry/registry.go`, `TopologicalGraphTiers` | Tiers of any graph of labels | Extends: the label becomes the pair |
| Refusal of a second endpoint | `internal/component/plugin/server/server.go`, `refuseAmbiguousRegistration` | Refuses a second process with filters | Extends: asks inside one instance |
| Restart and failure policy | `internal/component/plugin/server/restart.go`, `failure_policy.go` | One controller for each name | Extends: one for each pair |
| Clean-up at the end of a process | `internal/component/plugin/server/rpc_register.go`, `RegisterProcessCleanup`; `register_engine_op.go`, `RegisterProcessGenerationCleanup`, `RegisterProcessGenerationReady` | The first gives a hook the name, the other two give it the process | Extends: the first gives the pair. The other two stay, and each hook reads the pair of its process |
| Refusal of a dependency that cannot be met | `internal/component/config/plugin_verify.go`, `refuseUnresolvableDependencies`; `loader.go`, `finalizeConfigLoad` | Refuses the text of a configuration, at a commit and at a start | Extends: both ask one more question (`### A copy that needs a routing protocol`) |
| Start from an earlier configuration | `docs/architecture/hub-architecture.md`, "Starting from an earlier accepted configuration" | A start whose text is refused runs the last configuration that ran | Used as it is |
| Test plugins | `internal/test/plugins`, linked by `cmd/ze/plugins_zetest.go` | Plugins that only a test binary has | Extends with one plugin that makes the statement |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/apply-ordering.md` | Management and routing | `internal/component/config/transaction` | "distinct routing owners. The first routing owner starts immediately. Each later" | departs | The second is between two steps, and a step is one protocol at one distance (parent K-13) |
| `docs/architecture/config/apply-ordering.md` | Management and routing | `internal/component/config/transaction` | "in Phase 5a and sort routing protocol groups in Phase 5b by ascending" | departs | Distance, then protocol, then owner, so a step is never cut in two |
| `docs/architecture/config/apply-ordering.md` | Management and routing | `internal/component/config/transaction` | "its configured `rib distance` priority (using `rib distance ebgp` when any eBGP" | departs | Each BGP set looks at its own peers |
| `docs/architecture/config/apply-ordering.md` | The pipeline | `internal/component/config/transaction` | "staggering distinct Phase 5b routing owners), then `Commit`." | departs | The stagger is between steps |
| `docs/architecture/config/apply-ordering.md` | A decomposer that plans from further roots | `internal/component/config/transaction` | "message carries the plugin's own root. The `sysctl` and `interface` decomposers" | departs | A copy is asked about its own block of its own instance (parent K-19 (3)) |
| `docs/architecture/config/transaction-protocol.md` | Zone 2 to Zone 3 management hook and Phase 5b routing stagger | `internal/component/config/transaction` | "`OperationExecutor.Execute` spaces distinct routing owners by" | departs | It spaces the steps |
| `docs/architecture/config/transaction-protocol.md` | Decomposition ownership | `internal/component/config/transaction` | "grouped by owner in ascending `(RoutingPriority, ownerName)` order. A non-routing" | departs | Distance, then protocol, then owner |
| `docs/architecture/config/transaction-protocol.md` | Decomposition ownership | `internal/component/config/transaction` | "carries its own root alone." | departs | The own root, or the own block of one instance |
| `docs/architecture/config/transaction-protocol.md` | Estimate Lifecycle | `internal/component/config/transaction` | "`RoutingStaggerAllowance` (`computeApplyDeadline`), which adds `(routingOwners - 1) * routingStagger`" | departs | It counts the steps |
| `docs/architecture/config/transaction-protocol.md` | 5. Plugin Load/Unload During Reload | `internal/component/config/transaction` | "Plugin participates in transaction (cleans up during apply), stopped **after** `(config, committed)`" | departs | Judged for each instance, on the copy of that instance |
| `docs/architecture/config/transaction-protocol.md` | Phase 1: Verify | `internal/component/config/transaction` | "Emits `(config, verify-<plugin>)` per plugin with transaction ID and that plugin's filtered diffs." | departs | One event for each copy, with the instance as a value. The names of the events stay (parent K-18) |
| `docs/architecture/config/transaction-protocol.md` | Event Payloads | `internal/component/config/transaction` | "Plugin name (used by the engine to demultiplex acks)" | departs | The engine matches an answer by the instance and the name |
| `docs/architecture/config/transaction-protocol.md` | Operation types and the constraint rule registry | `internal/component/config/transaction` | "Plugin name responsible for apply/rollback" | departs | The plugin and its instance, as two values |
| `docs/architecture/hub-architecture.md` | Current implementation | `cmd/ze/hub` | "key and sends `routing-activate` in ascending `(distance, name)` order with" | departs | Distance, then protocol, then name, and one second between two steps |
| `docs/architecture/plugin/plugin-system.md` | Boot stage partitioning and routing activation | `internal/component/plugin` | "(`OnRoutingActivate`) in ascending `(distance, name)` order with a one-second" | departs | The same change |
| `docs/architecture/plugin/plugin-system.md` | Exclusive role claims | `internal/component/plugin` | "A claim is daemon-wide and delivery is per-peer, so the engine retracts a claim" | departs | A claim holds in the instance of the plugin that makes it |
| `docs/architecture/plugin/plugin-system.md` | Exclusive role claims | `internal/component/plugin` | "It unions the claims of the whole startup set and delivers them on every plugin's stage-2 configure callback" | departs | A copy gets the claims of its own instance |
| `docs/architecture/plugin/plugin-system.md` | External reference projection and failure attribution | `internal/component/plugin` | "the plugin is asked about its own root alone" | departs | A copy is asked about its own block of its own instance |
| `docs/architecture/plugin/plugin-system.md` | Two commands on the plugin noun | `internal/component/plugin` | "transaction's participants pass none because a running process is matched by" | departs | The caller gives the implementation and the instance of each participant, because two copies have one name |
| `docs/architecture/plugin/plugin-system.md` | Dependencies | `internal/component/plugin` | "A dependency a plugin declares at Stage 1 is checked against the plugins the" | departs | Against those of its own instance and the shared ones |
| `docs/architecture/plugin/plugin-system.md` | Dependencies | `internal/component/plugin` | "ordering edge. When several selected aliases run the same prerequisite, every" | departs | Every one in the instance of the copy, and every shared one |
| `docs/architecture/plugin/plugin-system.md` | Startup phases and callbacks | `internal/component/plugin` | "parse: boot runs `config.FirstPass`, starts each declared external process once" | departs | Once for the parse, as today. That process is the default copy. A copy for a named instance starts later |
| `docs/architecture/plugin/plugin-system.md` | Startup phases and callbacks | `internal/component/plugin` | "process is never forked twice. External plugin declarations and their modules" | departs | A plugin with the statement runs once for each instance that uses it, and each copy must declare the same |
| `docs/architecture/plugin/plugin-system.md` | Session-ready reports | `internal/component/plugin` | "uses its configured process name. While a server lookup is installed," | departs | It uses the instance and the name |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin` | "A reload that removes one of them stops the plugin only when the new config holds none of its roots" | departs | Judged for each instance |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin` | "Config roots the plugin reads but does not own." | departs | The table of the fields gets the statement |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "`rib distance` order with a one-second start-to-start stagger. Once initial" | departs | The second is between two steps |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "second endpoint running the same plugin, when the plugin declares filters or" | departs | The refusal holds inside one instance |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "two candidate owners claiming the same code and selector are refused before" | departs | The refusal holds inside one instance |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "Each configured name has one restart controller through process replacement," | departs | Each pair has one |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "Only the current process for that configured name resumes output and receives" | departs | The current process for that pair |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "per-name restart controller, the reservations and order a failure-policy restart" | departs | A controller for each pair. A restart of `red` reserves nothing of the default instance |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "stopped and joined within its stop bound (`StopJoinBound`), name-keyed" | departs | The key is the pair |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "cleanup removes what is keyed by the plugin's name, and each later restart of" | departs | It removes what has the pair as key, so the entries of the other copy stay |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "`request plugin restart <name>` starts a configured plugin" | departs | It starts the copy of the default instance |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "`CapabilityInjector` and records its name in `openPolicyOwedRecord`" | departs | It records the pair |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "The Stage 1 answer also carries `plugin-name`: the configured instance name" | departs | It also has `network-instance`. The page calls the other one the name of the process |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "The engine holds the declaration for every OPEN. A config-verify answer may" | departs | For every OPEN of the instance of the copy |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "reaches the process running the plugin whatever its endpoint is called. A" | departs | The process that runs it in the instance of the peer |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "duplicates within a plugin or across running plugins. On `show system drift` and" | departs | Two copies that declare the same are no duplicate |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "`StartAfter`): a `dependencies` entry must name a plugin this daemon runs or" | departs | A plugin that runs in the instance of the copy, or a shared one |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "by registration identity as well as endpoint name, so the edge holds whether a" | departs | The match runs over the copies of the same instance and the shared plugins |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "registry: a second provider of one command and protocol (the first owner keeps" | departs | The copies of one plugin are one owner |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "and an alias on the EXACT same command path that carries it. The two populations" | departs | A copy that declares the same alias is no clash |
| `docs/architecture/api/process-protocol.md` | Tier-Ordered Startup | `internal/component/plugin` | "or consumer retains its ordering. Each edge expands to every selected alias of" | departs | To every alias in the instance of the copy, and to the shared plugins |
| `docs/architecture/api/process-protocol.md` | Tier-Ordered Startup | `internal/component/plugin` | "this same process-label graph." | departs | One graph as today, and its label is the pair |
| `docs/architecture/api/process-protocol.md` | Tier-Ordered Startup | `internal/component/plugin` | "accepted config was built on the older one. The configured-name check that keeps a reload from starting" | departs | The check asks for the pair |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | `internal/component/plugin` | "neither. The server's `CaptureSourcePolicyOwners(names)` examines the selected" | departs | The caller also states its instance |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | `internal/component/plugin` | "with ties broken by process name, and refuses a" | departs | The order and the refusal are for the owners of one instance |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | `internal/component/plugin` | "`config-operation-decompose` carries both sides of the one root it asks about. A" | departs | Of the one root, or of the own block of one instance |
| `docs/architecture/api/process-protocol.md` | Plugin to Engine | `internal/component/plugin` | "Inject route to peers" | departs | To the peers of the set of the calling copy, or of the set that a shared caller names |
| `docs/architecture/api/process-protocol.md` | Forked route install (`route-install` / `route-remove`) | `internal/component/plugin` | "The engine sends each complete batch to the process that registered" | departs | To the copy in the instance of the caller |
| `docs/architecture/api/process-protocol.md` | Forked route install (`route-install` / `route-remove`) | `internal/component/plugin` | "The configured process name may be an alias. Command registration refuses a" | departs | The refusal of a second owner holds inside one instance |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | `internal/component/plugin` | "then inserts the member into the import or export list of every peer whose" | departs | Of every such peer in the instance of the copy |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | `internal/component/plugin` | "while any peer meets the config condition, the member lands on every peer's export list" | departs | Both the peers and the condition are of one instance |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | `internal/component/plugin` | "the member goes on every peer's export list while one peer meets it. LLGR's" | departs | The same change |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | `internal/component/plugin` | "declares a role, every destination runs its source export-set decision," | departs | Every destination of that instance |
| `docs/architecture/api/process-protocol.md` | OPEN Validation | `internal/component/plugin` | "`wants-validate-open` makes the process an OPEN observer for every peer, not" | departs | For every peer of its instance |
| `docs/architecture/api/process-protocol.md` | Mode 2: Subprocess (TLS connect-back) | `internal/component/plugin` | "4. Engine validates token matches the per-plugin token generated for that name (name binding prevents impersonation)" | departs | The token is made for the pair, and says which copy connects |
| `docs/architecture/api/process-protocol.md` | A refused connect-back | `internal/component/plugin` | "`bus endpoint` name), a token that is not the one bound to the claimed" | departs | Bound to the claimed name in one instance |
| `docs/architecture/api/process-protocol.md` | External Plugins (TLS connect-back) | `internal/component/plugin` | "registers the waiter for the plugin's name (`ExpectPlugin`)" | departs | For the pair |
| `docs/architecture/api/process-protocol.md` | External Plugins (TLS connect-back) | `internal/component/plugin` | "5. Engine authenticates: per-plugin token lookup by name (constant-time comparison), name binding enforced" | departs | It compares the token with the one of each copy of that name, each in constant time |
| `docs/architecture/api/process-protocol.md` | Subscription Namespace | `internal/component/plugin` | "selects all peers, and an empty list also selects all peers. A" | departs | All peers of the instance of the subscriber, unless it asks for every instance |
| `docs/architecture/api/process-protocol.md` | Export filter definition change | `internal/component/bgp` | "the message (`bgpBusReceives`). The reactor's engine subscriber" | departs | The subscriber of the reactor in the instance of the copy that emits |
| `docs/architecture/api/process-protocol.md` | Peer readiness change | `internal/component/bgp` | "The reactor's subscriber runs inside the emit. It leaves one wake for each named" | departs | The same change |
| `docs/architecture/api/process-protocol.md` | Plugin problems | `internal/component/plugin` | "The engine names the source itself, from the plugin's configured name, so a" | departs | From the pair |
| `docs/architecture/api/process-protocol.md` | Persistent runtime state | `internal/component/plugin` | "and no other instance of the pattern. A plugin whose key names the plugin itself takes it" | departs | A copy in a named instance gets the key with its instance in it. The key of today stays |
| `docs/architecture/api/process-protocol.md` | Owned interface devices and firewall table contribution | `internal/component/plugin` | "(`metrics-publish`, `report-issue`, `release-cached`) remain keyed on the" | departs | On the pair |
| `docs/architecture/api/process-protocol.md` | Interactive command session RPC messages | `internal/component/plugin` | "`EndPluginSessions(proc.Name())`, terminating every active session owned by" | departs | It ends the sessions of that copy |
| `docs/architecture/api/process-protocol.md` | Family Registration (Stage 1) | `internal/component/plugin` | "- Only ONE plugin can register for a family+mode combination" | departs | The copies of one plugin are one owner when they declare the same |
| `docs/architecture/api/process-protocol.md` | Family Registration (Stage 1) | `internal/component/plugin` | "- Families declared with `decode` are automatically advertised in OPEN" | departs | In the OPEN messages of the instance of the copy |
| `docs/architecture/api/process-protocol.md` | Automatic OPEN Capability Injection | `internal/component/plugin` | "**Auto-loading plugins:** When a family is configured but no plugin has claimed it," | departs | No plugin of that instance |
| `docs/architecture/api/process-protocol.md` | Original local output across process and Peer lifetimes | `internal/component/plugin` | "the participant-exit notice (`emitParticipantExit`): an operator-written" | departs | The notice also has the instance of the process that ended, absent for the default one. When it is sent does not change |
| `docs/architecture/api/process-protocol.md` | Mode 1: In-Process (goroutine + net.Pipe + DirectBridge) | `internal/component/plugin` | "alongside the existing name-only cleanup hooks." | departs | Those hooks get the instance and the name |
| `docs/architecture/api/process-protocol.md` | Shutdown | `internal/component/plugin` | "emits no `bus:participant-exit`. The BGP engine seals and joins the plugin's" | agrees | The stop of the whole router sends no notice, for no copy |
| `docs/architecture/exabgp-bridge.md` | Script exit, respawn, and route ownership | `internal/component/bgp` | "that endpoint upon receiving the generic bus participant-exit lifecycle" | departs | `bgp-watchdog` forgets the routes of that endpoint in the instance that the notice names |
| `docs/architecture/exabgp-bridge.md` | What the bridge refuses, and what it keeps | `internal/component/bgp` | "the BGP engine withdraws the endpoint's originated routes, and `bgp-watchdog` reacts to the generic" | agrees | A script serves the default instance, and its notice has the bytes of today |
| `docs/architecture/bgp/replay-cursor.md` | The decisions | `internal/component/bgp` | "The hook is now available to any command package that needs per-process cleanup." | departs | The hook gets the instance and the name, and a cursor has both in its key |
| `docs/architecture/plugin/plugin-relationships.md` | Cross-Plugin Bus Dependencies | `internal/core/locatororigin` | "clears entries if a forked source exits abruptly" | departs | It clears the entries of that source in its own instance |
| `docs/architecture/hub-architecture.md` | Starting from an earlier accepted configuration | `internal/component/config` | "module schema, load/parse/validation failure including policy routes, invalid" | agrees | The refusal of AC-31 is a validation failure of the text, so a start takes this path |
| `docs/architecture/api/architecture.md` | The model | `internal/component/plugin` | "that declares one node is the singleton participant at that path, and a" | departs | One participant for each instance, at the path of its engine set (parent K-18) |
| `docs/architecture/api/commands.md` | Event Subscription Commands | `internal/component/plugin` | "# All peers, state changes" | departs | All peers of the instance of the subscriber |
| `docs/architecture/api/ipc_protocol.md` | Subscription Commands | `internal/component/plugin` | "# all peers, both directions" | departs | The same change |
| `docs/architecture/core-design.md` | 1. System Architecture | `internal/component/plugin` | "BGP integrates via `SetReactor` for `ReactorLifecycle` delegation" | departs | One coordinator scope for each instance. The function is `AttachReactor`: the page has a wrong name today |
| `docs/architecture/core-design.md` | 15. Operational Report Bus | `internal/core/report` | "keyed by `(Source, Code, Subject)`" | departs | The instance is part of the key and of `ClearSource` |
| `docs/architecture/forward-congestion-pool.md` | Total Pool Budget | `internal/component/bgp` | "The combined byte budget (`ze.fwd.pool.maxbytes`) is set to" | departs | The budget is the sum of what all BGP sets need |
| `docs/architecture/irr-owner.md` | Who may touch which key | `internal/core/statestore` | "`meta/irr-interest/bgp-filter-irr` alone (`RegisterPluginKeyInstance`)" | departs | The copy of a named instance writes a record of its own |
| `docs/architecture/irr-owner.md` | Stored keys and notices | `internal/core/statestore` | "The AS-SETs and ASNs the consumer enforces." | departs | One record for each copy, and the notice names the copy |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `internal/component/bgp` | "2. The pass then writes the interest key `meta/irr-interest/bgp-filter-irr`" | departs | Each copy writes its own record. The key of the default instance stays |
| `docs/architecture/bgp/filter-irr.md` | Constraints | `internal/component/bgp` | "`meta/irr-interest/bgp-filter-irr` alone (`register.go`," | departs | The grant of a copy covers its own key only |
| `docs/architecture/meta/role.md` | Ordering | `internal/component/bgp` | "`bgp-role:otc-egress` is inserted at the head of every peer's export list" | departs | Of every peer of the instance of that copy |
| `docs/architecture/doctor-and-health-checks.md` | Plugin registration and delivery checks | `internal/component/plugin` | "panics, the enricher failures per plugin name (cleared with the plugin's" | departs | Per instance and name |
| `standards/rfc/short/rfc9234.md` | Compliance Checklist | `internal/component/bgp` | "[RFC9234-4.1-1] [MUST] If the BGP Role is locally configured, the eBGP speaker MUST advertise the BGP Role Capability in the BGP OPEN message. (S4.1)" | agrees | The role of a peer comes from the copy of its own instance, so one address with two roles gives two right OPEN messages (AC-17) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin` | "a command that parses a config starts each declared external program in query mode" | agrees | The statement is part of the declaration that query mode reads |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "we should use/store the hash of the yang we pre-compiled" | agrees | The BGP modules with groupings go through the same cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "A fresh download generates the built-in YANG cache on its first build." | agrees | Git gets the YANG source, and no generated file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "The interactive CLI and config editor follow shell key conventions" | agrees | No key changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "The settings a client gives feature X" | agrees | Each module keeps its own leaves. A grouping of BGP holds no leaf of BFD |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | The augment and its gate stay |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Standardize all BFD clients on the BGP form" | agrees | The form stays |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "offers adoption when it opens" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "The adoption offer is by identity (account and origin)." | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Adopting requires the `config set` permission" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "The config editor's session verbs are verb first" | agrees | No session verb changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "is Ze's one named list of addresses and prefixes" | agrees | `policy` is a shared plugin, so each copy uses the one list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "may stand alone in any address list and means nobody" | agrees | No list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "is accepted and blocks nobody: writing `none` is explicit" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Every named definition a config references by `@name` lives under `policy`" | agrees | `policy` stays one for the router |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "An address group names each source of its members by the form of its entries" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "A list may name a defined empty group alongside other members." | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "A nonempty group with no address of the table’s family is refused" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Equal-length matches on both service lists deny access." | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | The check stays. Its rollback uses the participants by pair |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | `policy` is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Investigate chained set lookups and XFRM marks" | agrees | IPsec is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "An address group has at most one membership source" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "beside `address-group`, `port-group`, `interface-group`, `mark-group` and `mac-group`, referenced as" | agrees | The row is superseded, and no group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "The two 2026-12-18 rows above are superseded" | agrees | No group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "factor it into a reusable grouping or typedef and reach it through YANG import" | agrees | Phase 14 does this for BGP. A-2 is the part that is not proven yet |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "for IS-IS and OSPF key references" | agrees | Their YANG changes in 4f and 4g |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Every service that contacts a configured server states the source address of its packets" | agrees | No service changes. A leaf of BGP keeps its place in the grouping |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "The source address of the row above is set on each server, not once for the service" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Ze has no built-in server." | agrees | No server is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "Completion lists the well-known public DNS servers" | agrees | No completion changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "On a service that binds its own listeners" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/transaction` | "row above stands with the earlier-configuration start path: startup never cuts or prunes `policy`" | agrees | `policy` is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start interfaces first, then configured SSH independently of BGP" | agrees | The order of these parts stays |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | The distance is still the first thing that orders them (AC-15) |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start configured SSH without waiting for VPP firewall programming." | agrees | SSH does not change |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | One second between two protocols. The sets of one protocol at one distance start together (parent P-10) |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Measure one second between the beginnings of successive protocol applies." | agrees | The sets of one protocol at one distance are one apply (parent P-10) |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "when any eBGP peer is configured, and by `rib distance ibgp`" | agrees | Each set reads its own peers (parent P-10) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "Every engine operation names the message it carries or `none` with a reason" | agrees | No operation is added. Requests of today get new fields |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Each copy has its own queue with that rule |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "a plugin that only an optional dependency edge loads" | agrees | The rule holds in each instance: an optional plugin can be left out in one and run in the other |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "mints one internal, non-wire boolean grant" | agrees | An ExaBGP script makes no statement, so it serves the default instance |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin` | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Fleet does not change |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin` | "An authorized operator can commit the first or a later version of a declared device" | agrees | Fleet does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "modifies an existing config line (such as inserting automatic members into a" | agrees | The view stays. A copy inserts members in its own instance |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "Everything on the bus is a participant named by its configuration path." | agrees | The participant of a copy is `network instance red bgp`, and the instance is also a value of its own (parent K-18). In each instance that uses the plugin, its registration runs with nothing written on the bus, as today. In an instance that does not use it, the plugin is no participant. This holds only for a plugin with the statement, and C-2 asks Thomas for the rule |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "replaces the destinations its messages have by registration" | agrees | The rule holds for the participant of a copy |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "limits who may address a participant. Absent means everybody" | agrees | Everybody in the event scope of one set (parent K-5) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "exist on every participant: absent means everything declared, empty means nothing" | agrees | The rule holds for the participant of a copy |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "compile into one filter per participant" | agrees | A copy is a participant of its own, so it has one filter |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "The bus does not arbitrate between participants" | agrees | The scope separates messages, and gives nobody a priority |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "One display shows every registered default beside what the operator wrote" | agrees | The display does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | Login is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No setting is added |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "goes to a destination peer on the direct rail" | agrees | The rail runs inside one set |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "The dissemination role graph is compiled once per input generation" | agrees | One graph for each set, compiled once for each generation |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "commits its recorded changes (delta against its starting configuration)" | agrees | The commit of an API session does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "The pipe wins: a command path names the subject and stops" | agrees | No command path changes. `request plugin restart` gets the instance form of 4a, and pipes work on it as before |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A pipe operation works on the answer of the command before it." | agrees | Pipes do not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "reserve storage for its restart marker before it is needed" | agrees | The marker does not change here. 4e-2 gives it more sets |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "a record holding scalar keys beside a nested list renders" | agrees | The renderers do not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` command" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Each operational subject owns one rich, logically nested data tree." | agrees | A copy answers the same tree for its instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "are standard pipe commands across subjects" | agrees | Pipes do not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "fits the terminal horizontally" | agrees | The renderers do not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Identity-keyed maps no longer exist in" | agrees | No answer changes its shape. The row of a copy of a named instance has one more key, `network-instance` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Carry both fields with distinct meanings on all five commands" | agrees | No answer changes its shape. The row of a copy of a named instance has one more key, `network-instance` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Uniform route payload shape and pipe lookup" | agrees | No answer changes its shape. The row of a copy of a named instance has one more key, `network-instance` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "keys declares one default selector" | agrees | The declaration of a command stays, and each copy makes the same one |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "When the one word typed after a command names a view that command registers" | agrees | The rewrite does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A word left over after a command's declared grammar" | agrees | The refusal does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "a word typed after the command is the value of that default key, judged by that key's type" | agrees | The grammar does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "the value is a registered BGP address-family name only" | agrees | The grammar does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No spelling changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "whose name is the name of one of that command's child commands" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A configured object whose name is the word of a child command" | agrees | The warning does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "is an IP form and only an IP form, as on other routers" | agrees | The grammar does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "is pre-processing: it narrows the command's own data" | agrees | A copy narrows its own data |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "The BGP peers are their own subject, `show bgp peer`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "form: the session state name when the session is not established" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The one new key is `network-instance`, the word that 4a uses in JSON |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "On `show bgp peer`, the default key is `name`." | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "matching one remote IPv4 or IPv6 address" | agrees | The match runs in the peers of one set, where an address is unique |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "selects peers in remote AS 65001" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "selects a configured name only. A remote address, list or address pattern belongs to `ip`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A named commit holds announcements through its own action" | agrees | Such a commit belongs to one BGP set: its cursors are state of the copy (Phase 13) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "An install of Ze that is not a package lives under /usr/local" | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The launcher runs the latest installed version" | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "Old versions are kept: installing a version removes no other." | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The version commands take the spelling the CLI grammar requires" | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "There is no install.sh." | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "Ze does not require root to run." | agrees | A copy needs no other right than the first one |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "A first-release version directory holds ze alone" | agrees | `fakecopy` is in a test binary only |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Installation does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP" | agrees | The check stays |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "by one verdict that is the same at each" | agrees | The check stays |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The firewall does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Each set has the same chain |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Each set has the same chain |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`)" | agrees | Each set has the same chain |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "use standard last-write-wins folding" | agrees | Each set has the same chain |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Each set has the same chain |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Each set has the same chain |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Every automatic filter-chain member Ze inserts" | agrees | The answer is for the instance of the peer, and its form stays |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | The refusal of AC-31 is about the text of the configuration, so the row of 2026-12-24 below rules the start: Ze runs the last configuration that ran. The commit is refused as a whole, as this row says of a reload |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "is superseded for the start: ze starts, that feature stays off" | agrees | That row is about a data plane that does not fit. AC-31 is no such mismatch, and leaves no feature off |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No essential service is left out or cut down: a start with the refused text of AC-31 runs a whole earlier configuration |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Each plugin registers its own implied entry in" | agrees | Superseded on 2026-12-14. No such entry is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "ze keeps only the management plane running" | agrees | Superseded on 2026-12-14. No such mode is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Keep existing plugin failure handling." | agrees | The policy of a plugin applies to each of its copies (AC-4) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "reaches the peers without the reactor lock" | agrees | Each reactor publishes its own peer list |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Each reactor has its own lock |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "is reported for the affected peers. Ze remains in service" | agrees | The report names the instance of the peer |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "An accepted configuration commit retries every BGP neighbour" | agrees | Each reactor retries its own peers |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The lists do not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Table-0 MPLS ingress pushes flow through" | agrees | MPLS is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | The profiles do not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "A BGP prefix-list entry may name an address group" | agrees | Prefix lists are one for the router, and each copy reads them |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | The comparison runs inside one set |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "Ze never starts with a policy route" | agrees | Policy routes are not touched |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "rows above stand with the earlier-configuration start path: a service that fails a post-parse check" | agrees | The refusal of AC-31 is refused text in the sense of this row. A start runs the last configuration that ran, and exits 1 only when none is recorded or that one is refused too. The path itself does not change |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/plugin` | "runs inside the daemon only, for now" | agrees | IPsec is not touched, and makes no statement |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin` | "The short form at the edge of the tree is a screen display only." | agrees | The printer does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin` | "A list the printer groups into one multi-entry block" | agrees | The printer does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin` | "A validation hint whose line is the line that opens a context" | agrees | The view does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin` | "A deactivated list entry never shares its key with another entry of the same list." | agrees | An inactive block is not in the tree that a plugin gets, so it starts no copy |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin` | "refuses a config name the folder's store holds as a stored config" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp` | "The password of a configured peer is always bound to the peer's own address" | agrees | The binding does not change. 4e-2 gives a peer its socket in an instance |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp` | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | The check runs on the block of one set (parent K-5) |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/plugin` | "Every registered environment setting automatically exposes a matching command-line option" | agrees | No setting is added |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/plugin` | "Configuration settings remain in their own configuration blocks" | agrees | No setting is added |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/plugin` | "precedence is strictly (1) command-line option, (2) environment variable, (3) configuration" | agrees | No setting is added |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/plugin` | "selects which configuration file Ze uses by default" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/plugin` | "Ze writes logs to a bounded in-memory buffer accessible from the CLI" | agrees | The outputs and the settings of the log do not change. A line about a copy of a named instance has one more attribute |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/plugin` | "organized by output type (`stderr`, `stdout`, `kmsg`, `syslog`), with per-subsystem overrides" | agrees | The outputs and the settings of the log do not change. A line about a copy of a named instance has one more attribute |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/plugin` | "supports multiple syslog hosts (each with its own address or hostname and `source-address`)" | agrees | The outputs and the settings of the log do not change. A line about a copy of a named instance has one more attribute |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/plugin` | "After the configured offline grace period from declaration" | agrees | Fleet does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "answers a route refresh the way ExaBGP does" | agrees | A script serves the default instance, as today |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | It makes no statement, so it follows the rule of each such plugin |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "UPDATE delivery at Stage 5 `ready` using Ze's positional wire grammar" | agrees | The text of an event of the default instance keeps its bytes (AC-14, AC-20) |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/plugin` | "The RIB owes no order between different prefixes it sends together" | agrees | No order changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "Static policy groups hold values without per-entry expiry." | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "restrict each `dynamic` address group to at most one firewall table" | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | The firewall does not change |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin` | "The token-position rule for operational commands stays unchanged." | agrees | No command changes its words |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin` | "configuration paths are `bgp epe` and `bgp ls-export`" | agrees | Both paths stay, and both plugins make no statement here |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/plugin` | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/plugin` | "Every shipped optional feature is default-on and compile-out-able" | agrees | Nothing optional is added. The pair is part of the core |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/plugin` | "Replace `firewall domain-group` with an address group" | agrees | No group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/plugin` | "Move the bounded change log for sourced address groups" | agrees | No group changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | Each set keeps the record of its own peers |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp` | "The BGP RIB resolves next hops against directly connected networks" | agrees | Not changed. The RIB gets the table of its instance in 4e-2 |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/plugin` | "key that declares a value check completes its value from that declaration" | agrees | Completion does not change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | The web interface does not change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin` | "Login form + session cookie (matching the web UI)" | agrees | The web interface does not change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | The web interface does not change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin` | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | The rights do not change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin` | "is sent to the login page and returned to the page it asked for after login" | agrees | The web interface does not change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin` | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | The web interface does not change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin` | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | The web interface does not change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The web interface does not change |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `internal/component/plugin` | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | Login is not touched |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | Each copy of `role` does the same |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/component/plugin` | "The RIB code the reactor code are based on the same commit compile" | agrees | Each copy is of the build that runs |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin` | "`ze init` claims every discovered device by default" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin` | "`ze init --confirm` takes only an explicit answer" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin` | "no `request interface` mutation command" | agrees | No interface command is added |
| `docs/architecture/mcp/overview.md` | Design decisions | `internal/component/plugin` | "MCP gives no access to a caller that did not log in." | agrees | Login is not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin` | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin` | "A certificate that cannot be presented never stops ze from starting." | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | No listener changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp` | "A peer filtered by IRR does not start until its list is downloaded." | agrees | Each copy holds back the peers of its own instance |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp` | "Lists refresh at the configured interval." | agrees | The one owner of the lists serves every copy |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/plugin` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | The one resolver stays |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/plugin` | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | The CLI does not change |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/plugin` | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | The CLI does not change |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | The building of an UPDATE does not change |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp` | "is a same-session write that carries the stored sent receipt" | agrees | The receipts belong to a session, and their numbers stay unique in the router |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp` | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | The containers do not change |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp` | "Preserve LLGR_STALE on every further advertisement of a route" | agrees | The same code runs in each copy |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp` | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | The same code runs in each copy, with the egress state in the copy |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/bgp` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Restore does not change. It finds the owners of a filter in the instance of the reactor |
| `docs/architecture/storage-backends.md` | Design decisions | `cmd/ze/hub` | "Hold affected BGP evaluations while the firewall switches the complete rules and sets." | agrees | The hold stays, for the reactor that it is asked for |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/bgp` | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | None is added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "runs the first flip immediately, then coalesces bursts" | agrees | Each reactor does it for its own peers |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "is the candidate family toward the peer whose answer changed" | agrees | Each reactor does it for its own peers |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "A peer's link scope is published by the watch fan-out" | agrees | Each reactor does it for its own peers |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "A commit that removes an address BGP uses is refused" | agrees | Not touched. 4e-2 extends it to an instance (parent K-19 (6)) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "The loss of its local address does not stop an established session" | agrees | Not touched. 4e-2 extends it to an instance (parent K-19 (7)) |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp` | "checks only the kernel capabilities it actually requires" | agrees | No scenario is added |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp` | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Not touched |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `cmd/ze/hub` | "An enabled image server names the interfaces it listens on" | agrees | Not touched |
| `docs/architecture/config/system-update.md` | Design decisions | `cmd/ze/hub` | "A Ze release is named YY.WW.DR" | agrees | Not touched |
| `docs/architecture/config/system-update.md` | Design decisions | `cmd/ze/hub` | "R in YY.WW.DR is the build's number within its UTC day" | agrees | Not touched |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux only. The appliance is immutable infrastructure." | agrees | The update of Ze is not touched |
| `docs/features/dns-resolver.md` | Design decisions | `internal/component/config` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | The one resolver stays, and serves each copy |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "The proposed alarm defaults apply together." | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Show a new alarm only if fresh samples qualify." | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "When a critical alarm becomes visible again after its cause clears" | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Leave unstarted devices on their prior version" | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Add the device Alarms tab" | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Do not build the fleet interface in ze by default" | agrees | Fleet does not change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point

- The configuration tree, at a start and at a commit. What the operator writes below `network instance red` says which plugins `red` uses (`### When an instance uses a plugin`)
- The Stage 1 declaration of a plugin, compiled in or external, with or without the statement
- `request network instance red plugin restart <name>`
- For BGP there is no entry point yet. A test gives the plugin server the block of `red`

### Transformation Path

1. The server reads which plugins make the statement, from the registry and from the Stage 1 declaration of the external ones
2. For each instance it asks which of these plugins the instance uses, and makes a list of pairs. A plugin with no statement gives one pair, in the default instance. An external plugin always has its default pair, and the list says whether that pair serves or only declares
3. A dependency of a copy becomes an edge to the pair of the same instance when the target makes the statement, and to the one shared process when it does not. The third case is a refusal: a copy of a named instance that needs BGP, OSPF or IS-IS makes Ze refuse the text of the configuration, so no process of that instance starts, until that protocol runs in an instance (`### A copy that needs a routing protocol`)
4. The processes start in the tiers of this graph. Each one has its own connection, and an external one its own token
5. The Stage 1 answer gives the copy its name and its instance
6. The declarations of the copy (filters, capabilities, commands, claims) go into the part of its instance
7. A commit asks and applies by pair. The block of `red` goes to the copy of `red`, and to no other
8. A reactor, a command or a plugin that looks for a plugin uses the instance that it has itself
9. When a copy ends, or is replaced, or sends a message, only its own instance is reached (`### What the end, the start or a message of a process reaches`)

### Boundaries Crossed

| Boundary | How | Verified |
|----------|-----|----------|
| Engine to plugin, Stage 1 answer | JSON field `network-instance`, absent for the default instance | No |
| Plugin to engine, `declare-registration` | JSON fields `per-instance`, and `every-instance` on an entry of `receives` | No |
| Plugin to engine, `update-route` | JSON field `network-instance`. The engine compares it with the process | No |
| Engine to plugin, BGP events | Typed field, JSON field and text word, absent for the default instance | No |
| Engine to plugin, commit events | JSON field for the instance of the copy, absent for the default instance | No |
| Engine to plugin and to the BGP reactor, `bus:participant-exit` | Field `network-instance` of the instance that the ended process served, absent for the default instance | No |
| BGP reactor to BGP plugins in one process | One holder for each instance, resolved once | No |

### Changed-Wire Census

The rows with child 4e-1 in the parent's `### Changed-Wire Census` hold here with their carriers and are not copied. This table has only what differs from them, or what they leave open.

**Search evidence:** `rg` over the whole tree without `plan/`, `docs/` and `tmp/`, for `declare-registration`, `update-route` and `subscribe-events`, and over `pkg/plugin/rpc/types.go` for `owner-instance`, `per-instance` and `every-instance`. Positive control: the search finds the writer `pkg/plugin/sdk/sdk.go` and the reader `internal/component/plugin/server/dispatch_registry.go`. It also finds writers that are not Go: a plugin in Python inside `test/plugin/filter-wire-python-plugin.ci`, and plugins in shell inside tests such as `test/plugin/plugin-declarations-external.ci` and `test/plugin/plugin-conformance-declare.ci`. The three new keys are not in `types.go`.

For the event that a process ended: `rg` for `participant-exit`, `ParticipantExitEvent` and `BusParticipantExit` over `internal`, `pkg` and `test`. Positive control: it finds the one writer, `emitParticipantExit`, and the two readers in the table below.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `declare-registration` request | writer | `pkg/plugin/rpc/declaration.go`, `DeclareRegistrationInput`; `pkg/plugin/sdk/sdk.go` | The SDK encodes the struct | New key `per-instance`, true or absent (C-1) |
| `declare-registration` request | reader | `internal/component/plugin/declarations.go`; `internal/core/ipc/yang/ze-plugin-engine.yang` | An unknown key is refused, so an older Ze refuses a plugin with the statement and names the key | Reads the key |
| `declare-registration` request | writer | The scripts inside `test/plugin/filter-wire-python-plugin.ci`, `plugin-declarations-external.ci`, `plugin-conformance-declare.ci` and the other `.ci` files that the search finds | They write the JSON themselves | Preserved: none has the statement, and they show that such a plugin works as before |
| `receives` entry and `subscribe-events` | writer | `pkg/plugin/rpc/types.go`, `MessageReceiveDecl`, `SubscribeEventsInput` | Parent K-5 (5) gives the meaning and no name | New key `every-instance`, true or absent (C-1) |
| `receives` entry and `subscribe-events` | reader | `internal/component/plugin/server/dispatch_registry.go`, `opSubscribeEvents`; `dispatch.go`, `registerSubscriptions` | They make the subscription of the process | Read the key, and refuse it from a copy |
| Event `bus:participant-exit` | writer | `internal/core/events/events.go`, `ParticipantExitEvent`; `internal/component/plugin/server/dispatch.go`, `emitParticipantExit` | The payload has the type, the endpoint and the participant, and no instance | New key `network-instance`, absent for the default instance, so its bytes stay those of today. The event has the scope of the instance of the ended process |
| Event `bus:participant-exit` | reader | `internal/component/bgp/plugins/watchdog/watchdog.go`, `parseParticipantExitEvent`, `handleParticipantExit` | It forgets the routes of the owner with that name | Reads the key, and compares the instance and the name. An owner has the instance of the command that gave the route |
| Event `bus:participant-exit` | reader | `internal/component/bgp/reactor/reactor.go`, `subscribeReplayFenceExit` | It releases the fences that this name holds on every peer | Releases them only when the event is of the instance of the reactor |
| Event `bus:participant-exit` | reader | A third-party plugin that declares the event in `receives`, outside the repository | It gets each event as JSON | Preserved: with no `every-instance` it gets the events of the default instance only, with the bytes of today |
| Operation of a commit | writer | `internal/component/plugin/server/reload_tx.go`, `operationPlace.sign` | It signs an operation with the instance of the block since 4a | It also writes `owner-instance`. A plugin that fills it with another instance is refused, as for the field of 4a |
| Operation of a commit | reader | `internal/component/config/transaction/orchestrator.go`, `checkOperationRootCoverage`; `solver.go`, `routingOwnerGroups` | They find the owner by name | They use the pair. `network-instance` keeps its meaning |
| Request to decompose | writer | `internal/component/plugin/server/reload_tx.go`, `decomposePlace`; `config_tx_bridge.go` | It asks each participant about each place | It asks a copy about the places of its own instance only (parent K-19 (3)). Which addresses are in the request for `red` is 4e-2 |
| Request to decompose | reader | `pkg/plugin/sdk/sdk_callbacks.go`, the decompose callback of a plugin | It has the instance of its sections since 4a | Preserved: the message does not change, and a copy gets fewer of them |
| Kept state of a plugin | writer | `internal/component/bgp/plugins/filter_irr/register.go`, under the grant of `internal/core/statestore/permissions.go` | The grant is by the name of the plugin | The key of today for the default instance. A copy of `red` is granted a key that has the instance as one more part. No record of today moves |
| Kept state of a plugin | reader | `internal/component/resolve/irr/store`, the owner of the lists | It reads each interest record | Reads the longer key too |
| Rows about plugins and reports in an answer (`show system subsystem list`, `show warnings`, `show errors`, `show doctor`) | writer | `internal/component/plugin/server/system.go`, `SystemSubsystemListResponse`; `internal/core/report/report.go`; `internal/component/doctor/cmd/show.go` | They name a plugin or a source, and no instance | New key `network-instance`, absent for the default instance and for a shared plugin |
| Rows about plugins and reports in an answer (`show system subsystem list`, `show warnings`, `show errors`, `show doctor`) | reader | `internal/component/cmd/show/show.go`, the columns of the list; `internal/component/plugin/server/support_modules.go`, the support bundle | They print the keys that are there | The column shows when a row has the key |
| Series of the `ze_plugin_*` metrics | writer | `internal/component/plugin/process/manager.go`, `SetMetricsRegistry`; `internal/component/plugin/server/dispatch_metrics.go` | One label, `plugin` | The label `network_instance`, on the routers that `### What an operator sees of a copy` names |
| Series of the `ze_plugin_*` metrics | reader | A Prometheus server or a dashboard of an operator, outside the repository; `docs/features/plugins.md` lists the series | They select by `plugin` | A query on a router of today gives the same series. The page gets the label |

### Integration Points

- `registry.Registration` and `DeclareRegistrationInput` - the statement, one meaning for both
- `ProcessManager` - each lookup takes the pair, or a scope and a registration name
- `Coordinator` - one scope for each instance, with one BGP reactor in it
- `transaction.Participant` - the participant is the pair, and the caller gives the implementation for the order of a rollback
- `transaction.OperationDecomposerFor` - a decomposer in the daemon stays one function for each root. It gets one block, and the engine writes the owner: the copy of that instance, or the shared plugin
- `ribevents` and its like - the state is reached through a holder of one instance

### Architectural Verification

| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | A copy starts through the same five stages |
| No unintended coupling (components stay isolated) | Yes | The pair type is a leaf in `internal/core` and imports nothing of Ze but the error package. The plugin component learns no word of BGP |
| No duplicated functionality (extends existing, does not recreate) | Yes | One process manager, one graph, one injector. The pair replaces the name in them |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No payload is copied for a copy. AC-21 measures it |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared type | Yes | The statement is one field of each registration. No list of plugins that run for each instance exists |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was checked | Yes | Checked: the boot stages, the optional plugins, the claims, the failure policy, the doctor checks of plugins. All read the registry |


## Risks & Assumptions

### Assumptions

| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A compiled-in plugin can run twice in one process once its state is not in package variables (parent A-1) | `RunEngine` gets its own connection | 4e-2, 4f and 4g need a process for each instance, and Phases 2 to 15 are designed again | Phase 1, before any other phase: `TestRoleRunsTwiceInOneProcess`, with the real `bgp-role`. Then `TestTwoCopiesOfOneNameBothHandshake` for the engine, and `TestTwoBGPSetsShareNoState` for all of BGP | unvalidated |
| A-2 | The BGP modules can move their blocks into groupings with no second copy of the YANG (parent A-5) | `static-routes` does it | The YANG compiler needs work first | `TestBGPBlockCompilesUnderAnInstance`, then `./le yang duplicates check` | unvalidated |
| A-3 | The path of an UPDATE needs no lookup that it does not have today | An external filter costs one lookup for each call (`runningFilterProcessIn`). `destination_marker.go` and `authenticatedOrdinaryOwner` also look up a process, and how often they run for an UPDATE was not measured | A reactor keeps a pointer to the process, and drops it when the process ends | The benchmarks of AC-21, before and after | unvalidated |
| A-4 | A second copy of a compiled-in plugin declares the same as the first | The declaration comes from the registration | The second copy is refused and says what differs (AC-19) | `TestSecondCopyDeclaresTheSame` | unvalidated |
| A-5 | Ze knows the declarations of the external plugins before it makes the `ze_plugin_*` metrics, so it can choose their labels once | The boot parse starts each external process before the plugin server exists. The order of the two calls was not read | The metrics are made after the parse, or the label is there on each router and AC-20 names that change | `TestPluginMetricsNameTheInstance` | unvalidated |

### Risks

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A caller writes the default instance by reflex, because the compiler asked for a value | A route or a report of `red` shows up in the default instance | `TestDefaultScopeCallersAreNamed` holds the list of the files that may name the default instance. No file of a reactor or of a BGP plugin is on it at the end of Phase 13 |
| R-2 | A package variable of a BGP plugin is missed (parent R-2) | Two peers `192.0.2.2` share a value | `TestPerInstancePluginsHoldNoState` reads the source of each plugin with the statement, and refuses a package variable that is not on a list with a reason |
| R-3 | Phase 3 changes many test files, and an expectation changes among them | A test edit that is more than the form of a call | The edits are made by a program. The rest of the difference is read by `ze-test-judge` |
| R-4 | A shared plugin waits for a copy that never comes | A start that stops at a tier | A shared plugin that depends on a plugin with the statement waits for the default copy only, and `TestTwoCopiesOfOneNameBothHandshake` has the case |
| R-5 | Another session edits the same files, because Phase 3 reaches some 260 of them | A conflict in the shared checkout | Phase 3 is one commit, made in one go when no other session has edits in the plugin server |
| R-6 | A copy that ends clears a holder that its successor already filled | The gate is absent after a restart, and unjudged routes go out | Each registration gives back a value that clears its own entry only, as `RecoveryOwner.Close` does today. `RegisterValidationOwner` with no lookup clears whatever is there, and changes to this form. So does `SetOriginValidator` with nil |
| R-7 | A default copy that nothing uses acts in the default instance | A peer of the default instance gets a filter, a claim or a capability that only `red` asked for | One function gives the processes that serve an instance, and each reader uses it. `TestUnusedDefaultCopyDoesNothing` has a case for each effect |
| R-8 | A holder of one value was missed, or a new one is added later | The end of a copy of `red` changes the default instance | `TestBGPHoldersAreOnePerInstance` repeats the search of `### One decision for each holder` on the source, and refuses a holder that has no decision |
| R-9 | A hook, a subscriber or an operation that finds a process by name was missed, or a new one is added later | A restart in `red` changes a session, a gate or a route of the default instance | `TestProcessReachesItsInstanceOnly` repeats the search of `### What the end, the start or a message of a process reaches` on the source, and refuses a place that has no row |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Everything that finds a plugin: filters, capabilities in an OPEN, commands, commits. Live BGP sessions of a router of today depend on it, which is why each phase before the copies start keeps one copy of each plugin |
| How is it reverted? | One revert for each phase, the last one first. No configuration changes, and no stored record moves |
| Who else touches this path? | 4e-2, 4f and 4g of the parent build on it. 4b, 4c and 4d use no copy |

## Wiring Test (MANDATORY -- NOT deferrable)

The test plugin is new: `internal/test/plugins/fakecopy`. It makes the statement, has a block `fakecopy` with one leaf `word` at the top level and the same block below `network instance`, answers `show fakecopy` with its instance and its word, and depends on one plugin with the statement and on one shared one. The same code is also built as a program of its own, for the external case.

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A configuration with `fakecopy` at the top level and in `red`, compiled in | → | the start of a copy for each instance, and the Stage 1 answer | `TestTwoCopiesOfOneNameBothHandshake`, `test/plugin/plugin-copy-internal.ci` |
| The same configuration, with the plugin as an external process | → | the token of each copy, and the same start | `TestTwoCopiesOfOneNameBothHandshake`, `test/plugin/plugin-copy-external.ci` |
| A commit that changes the word of `red`, then its undo | → | the participant by pair | `test/reload/plugin-copy-commit-undo.ci` |
| The copy of `red` crashes | → | the restart controller of the pair | `test/plugin/plugin-copy-restart.ci` |
| `show network instance red fakecopy` | → | the command owner in one instance | `test/plugin/plugin-copy-internal.ci` |
| `request network instance red plugin restart fakecopy` | → | the restart of one pair, and the printed fix that names it | `test/plugin/plugin-copy-restart.ci` |
| `show system subsystem list`, `show warnings`, `show doctor` and the metrics, with a copy in `red` | → | the instance in each output | `test/plugin/plugin-copy-external.ci` |
| An external plugin that only has a filter, named in a chain of the default instance and then in none | → | the rule that says which instance uses it | `test/plugin/plugin-copy-filter-only.ci` |
| A block in `red` of an external plugin that depends on `bgp` or on `ospf` | → | the refusal of a copy that needs a routing protocol, at a commit and at both kinds of start | `test/plugin/plugin-copy-needs-protocol.ci` |
| The copy of `red` crashes while the default copy holds a watchdog route | → | the instance in the event that a process ended, and the scope of each clean-up | `test/plugin/plugin-copy-restart.ci`, `TestProcessReachesItsInstanceOnly` |
| A BGP set for `red` that a test gives to the plugin server | → | the coordinator scope, the holders, the capabilities | `TestTwoBGPSetsShareNoState`, `TestPluginCopyPerInstance` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A router starts with `fakecopy` at the top level and in `red`, compiled in, then as an external process | Two copies run with one name. The Stage 1 answer of the copy of `red` has `network-instance` with the value `red`, and the answer of the other one has no such field. Each waits for the provider of its own instance and for the shared one, and for no other | None: both copies are wanted |
| AC-2 | A commit changes the word in `red` only | The copy of `red` verifies and applies. The copy of the default instance gets no event | None: no other participant has a change |
| AC-3 | A commit adds the block to `red`, and is then undone | The commit starts the copy of `red`, and the undo stops it. The process of the default instance is the same one before, between and after | The default copy, because its block did not change |
| AC-4 | The copy of `red` crashes, and is started again. In a second case a test restarts it on request. Before that, the default copy gave a route to a watchdog, holds the fence on the live forwards of a peer, has a cursor of `update text`, an enricher, an open session, an installed route, a locator origin and a warning | Only the copy of `red` restarts. The restart count, the stop record and the failure policy are those of the pair. The commands, filters, claims and routes of the default copy stay, and so does each thing in the first column. No peer of the default instance gets a route refresh, and no process gets its state "up" again | The entries of the default copy, because it did not end |
| AC-5 | `show fakecopy`, then `show network instance red fakecopy` | Each answers with the word of its own instance. The two copies are no conflict of one command | None: each form has one answer |
| AC-6 | Code makes a key with a name and no instance, or uses the zero value of the scope or of the key | The first does not compile. The second is refused with an error that says that the instance is not stated, in each lookup and in each start. It never means the default instance | None: no caller needs an unstated instance |
| AC-7 | A plugin without the statement declares a block that `red` has, as `static` does | One process, which gets the block of every instance as today | The one process, because it is shared |
| AC-8 | An external plugin with the statement is configured, and only `red` has its block | The process that the boot starts is the default copy. It gives the declaration, and does nothing in the default instance (AC-25). One more process serves `red`. When `red` loses the block, only the second one stops. When a commit adds the block to the default instance, the default copy serves it with no new process, and stops serving when the commit is undone | The default copy runs with nothing to do. Without it Ze does not know the declaration |
| AC-9 | A plugin runs in the default instance only, and a lookup asks for it in `red`: a filter, a capability, a command, a validator, a claim | "Not found", and the message names `red`. The default copy is never the answer | The same lookup in the default instance finds it as today |
| AC-10 | A second endpoint of one external plugin with filters is added, once in the default instance and once in `red` | It is refused at Stage 1, and names both endpoints. The message of the default instance is the one of today. The other one also names `red` | The first endpoint keeps running, as today |
| AC-11 | Two copies with one name are in one commit, and the copy of `red` refuses | The commit is refused, and the message names `red`. An answer of `red` never counts for the default copy. A block of `red` that no copy applies fails the check of the coverage. The undo runs in the reverse order of the dependencies, for both instances | None: the whole commit is undone |
| AC-12 | An external copy of `red` connects with its token, then somebody connects with that token and the claim to be the default copy | The first is accepted as `red`. The token decides who connects, so the second can only be `red` again, and is refused when that copy is there | The connection of the first one stays |
| AC-13 | A copy sends `update-route` with no instance, with its own and with another one. A shared plugin sends it with `red`, with none, and with an instance that has no BGP | The copy reaches its own set twice, and is refused the third time. The shared plugin reaches `red`, then the default set, and is refused by name the third time | None: each request has one target or is refused |
| AC-14 | A peer `192.0.2.2` in both instances changes its state. One shared plugin does not ask for every instance, another one does, and a copy asks for it | The first gets the event of the default instance only. The second gets both, and the one of `red` names it in the typed, the JSON and the text form. The copy is refused at Stage 1 | None: each event has the receivers that asked |
| AC-15 | A start and a commit with the BGP of ten instances at one distance and one OSPF | The ten start with no wait between them, and the OSPF one second after. The time that the commit gets counts two steps | With one engine of each protocol, the waits are those of today |
| AC-16 | Parent AC-38, in a test | As in the parent: two entries, and the one of `red` names `red`. After the recovery the entry of the default instance is still there | The entries of the default instance, because its peer did not recover |
| AC-17 | Parent AC-34 (a) to (d) and AC-35 (a), in a test that gives the plugin server the block of `red` | As in the parent: both sessions come up, and each OPEN has the role and the restart time of its own instance | The operator cannot do it before 4e-2 |
| AC-18 | A second reactor with peers starts, adds a peer, and stops | The budget of the BGP buffers is the sum of the needs of both, with the headroom and the lowest size counted once. It follows each of the three changes | The buffers in use stay counted, because a peer still holds them |
| AC-19 | A second copy declares other families, commands or filters than the first | It is refused at Stage 1, and the message says what differs | The first copy keeps running |
| AC-20 | Parent AC-35 (b): the configurations of today, with no instance and with instances that have static routes | Each name, message, metric, log line, report, command and wait is as before | Everything of today, because no configuration of today asks for a copy |
| AC-21 | The benchmarks of the forwarding path run before Phase 3 and after Phase 15 | The number of allocations and of bytes for each operation is the same, and no lookup is added for an UPDATE. The time for each operation is not slower in a comparison of ten runs | A lookup of an external filter compares two words in place of one |
| AC-22 | A YANG module of a test puts the BGP block below an instance | It compiles, with one grouping for each block and no second copy. The top-level block accepts the same configurations as before | None: one source of each block |
| AC-23 | The IRR filter runs in both instances and asks for different lists | Two records. The default copy writes the key of today, and the copy of `red` can write its own key only. The owner keeps both lists | The record of today keeps its key, so nothing has to be converted |
| AC-24 | The receive gate is on in `red` and off in the default instance, and the copy that owns the gate of `red` ends | Routes of the default instance pass as with no gate, before and after. The state of `red` is what the default instance has today when its gate owner ends. The end of one copy leaves the holder of the other one | FlowSpec, MRT and DNS holders stay one, for the reasons in `### One decision for each holder` |
| AC-25 | An external plugin with the statement declares a filter, an insertion with the scope `any-peer`, a claim, a capability, the check of an OPEN, peer events, a decode family, `signals-session-ready` with `fences-live-forwards`, and a dissemination. Only `red` uses it, in a test that gives the plugin server the block of `red`. The default instance has two peers, and neither has a `family` block | In the default instance, each of the nine has no effect: no chain has the filter or the member, the claim is not held, no OPEN has the capability or waits for the check, and the process gets no event. The delivery graph has no participant for the copy, so the OPEN of each peer has the families of today, the live forwards of each peer start without a report of the copy, and the copy is no source or target of a dissemination. A route that the default copy sends or installs, an event that it emits, a command that it sends and a route that it puts on a wire are refused, and the refusal says that the default instance does not use the plugin. In `red`, each of the nine reaches the part of `red`: the lookup, the chain, the injector, the claims and the delivery graph of that scope have it. That is what Phase 9 proves. What a running BGP of `red` does with them is AC-17 and AC-24, in Phases 12 and 15 | The process of the default copy, its declaration, and its answer to a command in the default form |
| AC-26 | One case for each row of the table in `### When an instance uses a plugin`, for the default instance and for `red`: a block; a filter in a chain, with no block; an endpoint in the `bus` block of a peer; a word of a peer that an insertion asks for; a copy of the same instance that depends on it; a plugin that waits for nothing. Then the line that the case is about is removed | Each instance uses the plugin exactly when its own configuration has the line, and stops using it in the commit that removes the line. What `red` writes never changes the answer for the default instance | The last case: it runs in the default instance with nothing written, as each plugin does today |
| AC-27 | An external plugin with the statement runs in the default instance and in `red`. The copy of `red` raises a warning, then crashes until its policy stops it. The operator uses `show system subsystem list`, `show warnings`, `show errors`, `show doctor`, a support bundle and the metrics, and then `request network instance red plugin restart <name>` | Each output has both copies, and names `red` for its own. The commands of a copy are counted for that copy. Each fix that Ze prints about the copy of `red` is `ze request network instance red plugin restart <name>`, and it starts that copy only. Its completion offers the copies of `red`. The rows and fixes of the default copy have no instance | None |
| AC-28 | Routing protocols whose engines are external: two endpoints of one protocol at one distance, an endpoint with another name than its plugin, and one endpoint with a copy in the default instance and in `red`. A start and a commit | The two endpoints start one second apart, in the order of their names, as today. The endpoint with another name is ordered by its own name, as today. The two copies of one endpoint start with no wait between them. The time that the commit gets counts the same steps as the waits | With no instance, each order and each wait is the one of today |
| AC-29 | The real `bgp-role` runs twice in one test process, on two connections, before Phase 2 starts. The peer `192.0.2.2` has another role in each | Both pass the five stages. A filter call, the check of an OPEN and a commit on one connection use the state of that run only. When one run ends, the other one answers as before | None |
| AC-30 | `bgp-rpki` runs in the default instance and in `red`, in a test that gives the plugin server the block of `red`. Then the copy of `red` loses its cache servers, and later ends | A route of the default instance that its validator calls invalid stays invalid, before and after. A route of `red` is judged by the validator of `red`, and is not validated when `red` has none. No other row of `### One decision for each holder` changes for the default instance | The validator of the default instance |
| AC-31 | A third-party plugin with the statement has its block in `red`. It depends (a) on `bgp`, (b) on a BGP plugin, (c) on `ospf`, (d) on `isis`, (e) on a plugin that depends on one of these, (f) on one of these as an optional dependency only. Each is tried in a commit, at a start of a router that ran another configuration before, and at a start of a router that ran none. Then the plugins of (a), (c) and (d) have their block in the default instance only | (a) to (e) are refused as text, before any process of `red` starts. The commit is refused. The first start runs the earlier configuration, and `show doctor` has `doctor-config-rescue` with the refusal in it. The second start prints the refusal and exits 1. The message names the plugin and `red`, says which of BGP, OSPF and IS-IS the plugin needs and that this protocol does not run in a network instance yet, and gives the command that removes the block. After the refused commit, the default instance keeps its processes and sessions. (f) The copy of `red` starts, with no edge to a protocol. In the default instance each plugin runs as today | The same plugin in the default instance, because the protocol runs there. 4e-2 lifts the refusal for BGP, 4f for OSPF and 4g for IS-IS |
| AC-32 | The copy of `red` emits the event of the validation gate and the one of the FlowSpec gate, each with "on" and with "off", a changed filter definition, the readiness of a peer and a locator snapshot. It sends `update-route`, a cached forward, `inject-wire-route`, `route-metrics`, a route for the main table, and `request bgp watchdog give` | The gates, the peers, the filters and the locator origins of the default instance do not change. Each request is refused, and the refusal names `red` | None |
| AC-33 | An external plugin with the statement and the policy `fatal`, which only `red` uses. Its default copy exits, then fails after Stage 1 of a start. Then the copy of `red` exits | Ze keeps running after the first two, and `show doctor` has the stopped default copy with its restart command. The third stops Ze, as the policy says today | The policy of the copy that serves |

### What turns each criterion red

| AC | Test | The line whose removal turns it red |
|----|------|-------------------------------------|
| AC-1 | `TestTwoCopiesOfOneNameBothHandshake`, `plugin-copy-internal`, `plugin-copy-external` | The loop over the instances in the function that lists the pairs to start, and the assignment of the instance in the Stage 1 answer |
| AC-2 | `TestCommitParticipantIsInstanceAndName`, `plugin-copy-commit-undo` | The comparison of the instance in the bridge that delivers a commit event |
| AC-3 | `plugin-copy-commit-undo` | The stop of a pair whose instance lost the block |
| AC-4 | `plugin-copy-restart`, `TestCopyRestartsAlone`, `TestProcessReachesItsInstanceOnly` | The scope in the key of the restart controller, the instance in the event that a process ended, and the scope of the reactor that each hook asks for, one case each |
| AC-5 | `plugin-copy-internal` | The scope in the lookup of a command owner |
| AC-6 | `TestUnstatedInstanceIsRefused` | The check for the zero value in the constructor and in each lookup of the manager |
| AC-7 | `TestPluginWithoutInstanceSupportRefused` | The condition on the statement in the function that lists the pairs |
| AC-8 | `TestExternalPluginOnlyInRed` | The unconditional default pair of an external plugin |
| AC-9 | `TestPluginLookupsAskAnInstance` | The scope argument of each lookup, one case each |
| AC-10 | `TestSecondEndpointInOneInstanceRefused` | The refusal in `refuseAmbiguousRegistration` |
| AC-11 | `TestCommitParticipantIsInstanceAndName`, `TestRollbackOrderWithTwoCopies` | The instance in the match of an answer, and the implementation that the caller gives to `tierFn` |
| AC-12 | `TestTokenSaysWhichCopyConnects` | The pair in the map of tokens |
| AC-13 | `TestUpdateRouteReachesItsInstance` | The comparison of the field with the instance of the process |
| AC-14 | `TestSharedPluginAsksForEveryInstance` | The filter on the scope of the event, and the refusal for a copy |
| AC-15 | `TestRoutingApplyOrderWithInstances` | The comparison of the step, in place of the owner, before the wait |
| AC-16 | `TestReportNamesItsInstance` | The instance in `warningKey` |
| AC-17 | `TestPluginCopyPerInstance`, `TestTwoBGPSetsShareNoState`, `TestPerInstanceProtocolPluginNames` | The scope in the injector of capabilities, and the coordinator scope of `red` |
| AC-18 | `TestBufferBudgetIsSumOfSets` | The sum over the reactors, and the removal of the part of a reactor that stops |
| AC-19 | `TestSecondCopyDeclaresTheSame` | The comparison with the declaration of the first copy |
| AC-20 | `TestDefaultInstanceKeepsItsBytes`, and the suites that exist | The omission of the field for the default instance |
| AC-21 | `TestPluginLookupDoesNotAllocate`, and the benchmarks in `### Measured cost` | The key is a value of two strings. A key that is joined into one string allocates |
| AC-22 | `TestBGPBlockCompilesUnderAnInstance` | The `uses` of a grouping at the top level |
| AC-23 | `TestIRRInterestPerInstance` | The instance in the key that is granted to the copy |
| AC-24 | `TestBGPHoldersAreOnePerInstance` | The scope in the lookup of the holder, and the comparison in its close |
| AC-25 | `TestUnusedDefaultCopyDoesNothing` | The test for "serves" in the one function that gives the processes of an instance |
| AC-26 | `TestInstanceUsesPlugin`, `plugin-copy-filter-only` | One condition of the rule for each case |
| AC-27 | `TestPrintedCommandNamesInstance`, `TestPluginMetricsNameTheInstance`, `plugin-copy-external`, `plugin-copy-restart` | The instance in each output, and the support for an instance in the declaration of the restart command |
| AC-28 | `TestExternalProtocolSteps` | The name in the step, beside the distance |
| AC-29 | `TestRoleRunsTwiceInOneProcess` | The state of `role` as a field of its run, in place of a package variable |
| AC-30 | `TestBGPHoldersAreOnePerInstance`, the case of the origin validator | The instance in the lookup of the validator, and the comparison in its close |
| AC-31 | `TestCopyThatNeedsProtocolRefused`, `plugin-copy-needs-protocol` | The check of the mark in the function that lists the pairs of a configuration, the walk over the dependencies of a dependency, the mark in the registration of each protocol, and the call from `refuseUnresolvableDependencies` and from `finalizeConfigLoad`, one case each |
| AC-32 | `TestProcessReachesItsInstanceOnly` | The scope of the event in the match of a subscriber of the engine, and the scope of the caller in each operation |
| AC-33 | `TestUnusedDefaultCopyDoesNothing`, the case of the failure policy | The question "does this pair serve" before `stopDaemonForPlugin` |

## End-to-End User Stories

The users of this child are the author of an external plugin, and the operator of a router that runs such a plugin in a VRF.

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Writes a plugin with `per-instance`, and configures its block in `red` | configuration, list of pairs, start, Stage 1 answer, configuration of the block | `plugin-copy-external` |
| 2 | Runs a plugin of today, with no edit, on a router with instances | declaration without the statement, one pair, events of the default instance | `TestPluginWithoutInstanceSupportRefused`, and the external plugin tests that exist, such as `filter-wire-python-plugin` |
| 3 | Writes one plugin that watches the peers of every instance | `every-instance` in `receives`, one process, events with the field | `TestSharedPluginAsksForEveryInstance` |
| 4 | Operator: sees that the copy of `red` is down, and starts it again with the fix that Ze prints | the failure of one pair, `show doctor`, the restart command in the instance form | `plugin-copy-restart` |
| 5 | Operator: reads which plugins run, and for which VRF | the list, the reports and the metrics with the instance | `plugin-copy-external` |


## 🧪 TDD Test Plan

### Unit Tests

The tests that the parent names keep the parent's text. Only what this child adds is written here.

| Test | Validates | Status |
|------|-----------|--------|
| `TestTwoCopiesOfOneNameBothHandshake` | AC-1, and the parent's text | |
| `TestUnstatedInstanceIsRefused` | AC-6: the zero scope, the zero key, a scope with an empty name, and a field on the wire that is present and empty | |
| `TestDefaultScopeCallersAreNamed` | R-1: the files that name the default instance | |
| `TestPluginLookupsAskAnInstance` | AC-9: one case for each row of the parent's places table that changes, and the order of the peer events | |
| `TestPluginWithoutInstanceSupportRefused` | AC-7: the part of 4e-1, compiled in and external | |
| `TestExternalPluginOnlyInRed` | AC-8 | |
| `TestCopyRestartsAlone` | AC-4: on request, and after a crash in the middle of Stage 1. With a BGP reactor in the default instance, whose default copy has given a watchdog route and holds a replay fence: after each end of the copy of `red`, the route is still announced, the fence still holds, and no peer got a route refresh. The same steps on the default copy withdraw the route and release the fence, so a test that sees nothing cannot pass | |
| `TestProcessReachesItsInstanceOnly` | AC-4, AC-32, R-9: one case for each row of the table of places that has a phase, and the search on the source. Each phase adds the cases of its rows | |
| `TestSecondEndpointInOneInstanceRefused` | AC-10 | |
| `TestSecondCopyDeclaresTheSame` | AC-19 | |
| `TestTokenSaysWhichCopyConnects` | AC-12 | |
| `TestCommitParticipantIsInstanceAndName` | AC-2, AC-11, and the request to decompose, which holds the block of one instance | |
| `TestRollbackOrderWithTwoCopies` | AC-11: the order of the rollback answers | |
| `TestUpdateRouteReachesItsInstance` | AC-13 | |
| `TestSharedPluginAsksForEveryInstance` | AC-14 | |
| `TestRoutingApplyOrderWithInstances` | AC-15, the BGP part | |
| `TestReportNamesItsInstance` | AC-16 | |
| `TestBufferBudgetIsSumOfSets` | AC-18 | |
| `TestBGPHoldersAreOnePerInstance` | AC-24: one case for each row of `### One decision for each holder` | |
| `TestPerInstancePluginsHoldNoState` | R-2 | |
| `TestTwoBGPSetsShareNoState` | AC-17 | |
| `TestPluginCopyPerInstance` | AC-17, in the daemon and forked | |
| `TestPerInstanceProtocolPluginNames` | AC-17: the pair stays two values in a message, a log line and a report | |
| `TestIRRInterestPerInstance` | AC-23 | |
| `TestDefaultInstanceKeepsItsBytes` | AC-20: the Stage 1 answer, `update-route`, a commit event and its answer, and a peer event in three forms, compared with bytes recorded before Phase 1 | |
| `TestPluginLookupDoesNotAllocate` | AC-21: a lookup by pair, found and not found | |
| `TestBGPBlockCompilesUnderAnInstance` | AC-22 | |
| `TestRoleRunsTwiceInOneProcess` | AC-29, A-1: the first proof, in Phase 1 | |
| `TestUnusedDefaultCopyDoesNothing` | AC-25: one case each for the filter, the `any-peer` insertion, the claim, the capability, the check of an OPEN, the event, the families in the OPEN of a peer with no `family` block, the live forwards of a peer that wait for no report, and the dissemination. A tenth case has a route that the copy sends or installs. An eleventh has the source policy and an enricher. A twelfth sends each operation of the engine, by connection and by bridge, and compares the answer with the table of operations, with `emit-event`, `dispatch-command` and `inject-wire-route` by name. A thirteenth is AC-33. Each of the first eleven also proves that the declaration reaches the part of `red`, so an empty answer cannot pass | |
| `TestInstanceUsesPlugin` | AC-26: one case for each row of the rule | |
| `TestPrintedCommandNamesInstance` | AC-27: each producer of a fix about a plugin, for a copy of `red`, a default copy and a shared plugin. 4e-2 adds the producers of BGP | |
| `TestPluginMetricsNameTheInstance` | AC-27, AC-20: the label with an external program that has the statement, and the series of today without one. A written endpoint of a Ze plugin that has the statement, compiled in and forked, gives the series of today too | |
| `TestCopyThatNeedsProtocolRefused` | AC-31: the six cases, in a commit, in `ReadConfigForStart` and in `ze config validate` without a daemon, with one message in the three and the name of the protocol in it. It also reads the registry: `bgp`, each plugin of BGP, `ospf` and `isis` have the mark | |
| `TestExternalProtocolSteps` | AC-28: the start, the commit, and the three places that count the steps | |

### Boundary Tests (numeric inputs)

N-A: this child adds no numeric input. The budget of the buffers is computed, and `TestBufferBudgetIsSumOfSets` has the case with no peer and the case below the lowest size.

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `plugin-copy-internal` | `test/plugin/plugin-copy-internal.ci` | One compiled-in plugin in two instances, and its command in both forms | |
| `plugin-copy-external` | `test/plugin/plugin-copy-external.ci` | The same with a program that connects back. The operator reads both copies, with their instance, in the list, the reports, the doctor and the metrics | |
| `plugin-copy-restart` | `test/plugin/plugin-copy-restart.ci` | The copy of `red` crashes and stays down. The operator starts it with the printed command, and the other one keeps its process | |
| `plugin-copy-filter-only` | `test/plugin/plugin-copy-filter-only.ci` | A plugin with a filter and no block works for the peers whose chain names it, and does nothing when no chain does | |
| `plugin-copy-commit-undo` | `test/reload/plugin-copy-commit-undo.ci` | A commit that adds and changes `red`, and its undo | |
| `plugin-copy-needs-protocol` | `test/plugin/plugin-copy-needs-protocol.ci` | A program that depends on `bgp`, then one that depends on `ospf`, has a block in `red`. Each commit is refused with the name of its protocol, and the printed command removes the block. Then the block is written into the file by hand: a start of a router that ran another configuration runs that one, with `doctor-config-rescue`, and a start of a router that ran none exits 1 | |

### Interop Tests (Scope: protocol)

N-A: no message to a neighbor changes. The interop scenarios that exist show it for AC-20.

## Subsystems changed

- `internal/core/instancekey` - new: the scope and the pair, with the one place that reads and writes the default instance on a wire
- `internal/component/plugin` - each lookup by pair, the list of pairs to start, the graph of the start and the stop, the coordinator scope, the claims, the declarations, the tokens
- `internal/component/config` - the refusal of a copy that needs a routing protocol, for a commit and for a start
- `internal/component/config/transaction` - participants by pair, the owner of an operation, the order of a rollback, the steps of the routing protocols
- `internal/component/bgp` - the state of one set in place of the state of the process, the buffer budget, the holders, the groupings of the YANG, the statement of each plugin, the hooks at the end and the replacement of a process, the owners in the watchdog, the cursors
- `internal/core/events` - the instance in the event that a process ended
- `internal/core/bgp/ribevents` - one holder for each instance
- `internal/core/report` - the instance in the key of an entry, and in the output
- `internal/core/rib/policy` - the origin validator of each instance
- `internal/core/source` - the instance in the key of a peer
- `internal/core/locatororigin` - the instance in the key of a source
- `internal/component/cmd/show` - the column of the instance in the list of plugins
- `internal/component/doctor` - the instance in a finding and in a printed fix
- `internal/core/statestore` - the grant of a key that has an instance
- `internal/core/ipc/yang` - the new fields of the RPCs
- `pkg/plugin` - the statement, the Stage 1 answer, `every-instance`, the instance of `update-route` and of an event, the holders of `bridge.go`
- `cmd/ze/hub` - the owners of a filter restore, found in the instance of the reactor

### Integration Checklist

| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/core/ipc/yang/ze-plugin-engine.yang` gets the fields. The BGP modules move into groupings and accept the same configurations |
| YANG validation constraints | Yes | `network-instance` in an RPC has the type of the name of an instance |
| YANG custom validators | No | No new configuration |
| CLI commands/flags | Yes | `request plugin restart` states that it supports an instance, so it gets the form `request network instance red plugin restart <name>` of 4a |
| CLI grammar (keyword before value) | Yes | The form is the one of 4a. No new word |
| Editor autocomplete | Yes | After the instance form, the completion offers the copies of that instance |
| Functional test for new RPC/API | Yes | The six `.ci` files above |
| Pipe completeness | Yes | `show system subsystem list` gets one key. The generic pipes work on it, and `plugin-copy-external` uses one |
| Env var registration | N-A | No leaf under `environment/` |
| Doctor check for runtime dependencies | No | No new file, socket or port. An external copy uses the listener of today |
| Doctor code per problem class | No | The problems are those of today, such as a second endpoint or a plugin that is down. The instance is a value of the finding. The refusal of AC-31 is the error of a commit. At a start, Ze runs an earlier configuration and reports it with the code that exists, `doctor-config-rescue` |
| Prometheus counters/metrics | Yes | The label `network_instance` of parent P-5 on the `ze_plugin_*` metrics and on the metrics that an external program with the statement publishes. `### What an operator sees of a copy` says on which router. The metrics of the BGP engine get it in 4e-2 |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP family |

### Documentation Update Checklist (BLOCKING)

| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md`: a third-party plugin can run in an instance |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/cli.md`: the restart in the instance form, and the instance in the list of plugins |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`, `docs/architecture/api/ipc_protocol.md`: `peer *` means the peers of the instance of the subscriber, and a row of the list of plugins has its instance |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/plugins.md` |
| 7 | Wire format changed? | No | No packet changes |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `ai/rules/plugins.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`, the part about test plugins: `fakecopy` |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | BGP in a VRF is 4e-2 |
| 12 | Internal architecture changed? | Yes | The pages in `### Documents departed from` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | Yes | `docs/features/plugins.md`, `docs/plugin-development/metrics.md`: the label `network_instance` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | `fakecopy` is in a test binary only |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors` lists them in each phase |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The Stage 1 examples in `docs/plugin-development/protocol.md` |

### Public Pages (BLOCKING when an operator sees the change)

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md` | It does not say that a third-party plugin can run in an instance | 9 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/plugins.md` | A name is no longer enough to say which process is meant, for a plugin with the statement. The page does not say when an instance uses a plugin. It also does not say that a plugin that needs BGP, OSPF or IS-IS is refused in one until that protocol runs there, and what a start does with such a configuration. "`ze request plugin restart <name>` starts any configured down plugin again" | 9 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/features/plugins.md` | "A claim holds for the daemon", and the table of the `ze_plugin_*` metrics has one label | 9 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/command-reference.md`, `docs/guide/cli.md` | The row of `show system subsystem list` has no instance, and "`request plugin restart` offers every configured plugin" | 9 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/operational-reports.md`, `docs/guide/health-checks.md` | A report or a finding of a plugin names no instance, and its fix has no instance form | 9 |
| Plugin authors (`docs/plugin-development/`) | `docs/plugin-development/metrics.md` | A metric of a plugin with the statement has the label `network_instance` | 9 |
| Plugin authors (`docs/plugin-development/`) | `docs/plugin-development/protocol.md` | The two new keys, the new field of the answer, of `update-route` and of an event, and "empty = all peers", which means the peers of one instance | 9 |
| Plugin authors (`docs/plugin-development/`) | `docs/plugin-development/README.md` | "The token is bound to the plugin name" | 9 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: nothing that they describe changes | Nothing | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: BGP in a VRF comes with 4e-2 | Nothing | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | The wiki page that follows `docs/plugin-development/` | It follows the pages above | wiki sync |


## Design presentation

### What changes

Inside Ze, a plugin can now run twice: once for the default network instance and once for a VRF such as `red`. Each copy has its own peers, filters, capabilities, commands and reports. A plugin gets a second copy only when its author said that it can have one. No plugin of a third party says so today. The BGP plugins of Ze will say it at the end of this child, but no configuration can use a second copy of them yet. So nothing changes in what you type or read on a router of today. BGP uses this in the next child, 4e-2, and then you can write `bgp` in a VRF.

A plugin that somebody else wrote can use it before BGP does, with a block of its own in `red`. Then you see both copies, and you can restart each one. A plugin that needs BGP, OSPF or IS-IS cannot do that yet: Ze refuses its block in `red`, and says which protocol does not run in a network instance yet.

### What an operator sees of a copy

`guard` is an external plugin with the statement, and `red` uses it:

```
ze show system subsystem list
name    network-instance  stage    running  command-count  declares-only
guard                     running  yes      1              true
guard   red               running  no       0

ze show doctor
plugin guard of network instance red stopped
fix: ze request network instance red plugin restart guard
```

| Output | For the copy of `red` | For the default copy and a shared plugin |
|--------|-----------------------|------------------------------------------|
| `show system subsystem list` | A row of its own with `network-instance`, and the count of its own commands | The row of today. The default copy of an external plugin that the default instance does not use also has the key `declares-only`, and no other row has it |
| `show warnings`, `show errors`, `show doctor`, the support bundle | The entry has `network-instance` | The entry of today |
| Each fix that names a plugin | `ze request network instance red plugin restart <name>` | `ze request plugin restart <name>` |
| Metrics | The label `network_instance` has the value `red` | The label has the value `default`, as parent P-5 says. The label exists only on a router whose configuration has an external endpoint that runs a program of a third party with the statement (`RunsExternalProgram`). A written endpoint of a Ze plugin, compiled in or in a process of its own, does not bring the label, also when that plugin has the statement. External endpoints are fixed until Ze restarts, so the labels of a series do not change while Ze runs (A-5). On each other router the series are those of today. 4e-2 puts the label on every router |

A fix that only BGP prints, such as `update bgp peer 192.0.2.2 prefix`, and the metrics of the BGP engine get the instance in 4e-2, because no BGP of a VRF can run before it.

### What the author of an external plugin writes

A plugin that wants one copy for each VRF says so in its first message to Ze. With the Go SDK it is one field of the registration. On the wire it is one key, `per-instance`:

```
{"per-instance": true, "filters": [ ... ]}
```

Ze answers the copy of `red` with its name and its instance. The copy of the default instance gets the answer of today:

```
{"plugin-name": "guard", "network-instance": "red"}
{"plugin-name": "guard"}
```

The rest of the program stays as it is. The copy of `red` gets the configuration, the events and the commands of `red`, and its routes go to the peers of `red`. It cannot name another instance.

A plugin that wants to watch every VRF from one process does not write `per-instance`. It writes `every-instance` where it says which events it wants, and each event of a VRF then has the name of the VRF in it.

A plugin that writes neither runs as today, and sees the peers of the default instance only.

### Before and after

```
before                              after

  name -> process                    (instance, name) -> process

  "role" -> role                     (default, "role") -> role, copy 1
                                     (red,     "role") -> role, copy 2
  "static" -> static                 (default, "static") -> static, shared

  peer in red asks for "role"        peer in red asks for (red, "role")
      -> the only one                    -> copy 2, or "not found in red"
```

### Who depends on whom

The dependency of a copy goes to the copy of the same instance. When the other plugin has no statement, it goes to the one shared process.

```
  default:  bgp <- rib <- role          red:  bgp <- rib <- role
             \                                 \
              +------------> policy <-----------+      (shared)
```

### The pair

The pair is a new small type in `internal/core/instancekey`. It has two parts: a scope, which is the default instance or a named one, and the name of the plugin. Both are private to the package, and one constructor makes a pair out of a scope and a name.

- A caller that gives a name alone does not compile.
- A scope that nobody filled is not the default instance. It means "not stated", and each lookup refuses it.
- The default instance must be written out. A test holds the list of the files that may do so.
- An absent field on the wire means the default instance, as the parent says. One function of this package reads it, so the rule exists once. A field that is present and empty is refused.

The type holds no routing table. The table of an instance can change in a commit, and the key of a running plugin must not change with it.

### When an instance uses a plugin

This rule is for a plugin with the statement. It is the recommended option of C-2. An instance uses the plugin when its own configuration has at least one of these lines:

| # | The operator writes, in that instance | Example |
|---|---------------------------------------|---------|
| 1 | A block at a path that the plugin declared as its own | `guard { word a; }` |
| 2 | The name of one of its filters in a chain, or its endpoint in the `bus` block of a peer | `import [ guard:check ]` |
| 3 | On a peer, the words that one of its insertions asks for (its `config` condition) | `role customer` |
| 4 | Something that makes another plugin run there which depends on it. A plugin that needs a routing protocol does not run in `red` before that protocol does, so it brings no plugin there | In the default instance today, and in `red` with 4e-2: the RIB for `bgp-rs` |

A plugin that declares nothing of rows 1 to 3 waits for no line of an operator. It may only listen to events, or have a member that a fact of a session inserts. The default instance always uses it, as today, and `red` uses it by row 4, or when a peer of `red` names its endpoint (row 2).

- The answer for an instance comes from the configuration of that instance alone. What `red` writes never starts or stops anything in the default instance.
- So a plugin with only a filter has a copy in `red` when a chain of `red` names the filter, as parent AC-34 does. Nobody writes a list of instances.
- A plugin with no statement is not touched by this rule. It runs as today.
- For a plugin of Ze with the statement, compiled in or in a process of its own, the default instance uses it in each case where Ze runs it today: a written endpoint, a block, a dependency, and also a configured family that it decodes. An instance that configures such a family uses the plugin too.

**The default copy of an external plugin.** Ze starts each external plugin at boot, before it can read the whole configuration, because the plugin brings a part of the schema. That first process is always the copy of the default instance. When the default instance does not use the plugin, this copy only declares: it gives the declaration, answers a command in the default form, and does nothing else. A compiled-in plugin does not need this: Ze knows its declaration without running it, so it runs only where it is used.

**The one place that enforces it.** The list of pairs says for each pair "serves" or "only declares". The process manager has one function that gives the processes that serve an instance, and one that gives every process. The first is the only way to a filter, an insertion, a claim, a capability, the check of an OPEN, the receivers of an event and a participant of the delivery graph. The second is for the list of plugins, the restart, the failure policy and the stop.

| What the copy declared or does | Reader that must use the first function |
|--------------------------------|------------------------------------------|
| Filter | `filterProcessIn`, `runningFilterProcessIn`, `refuseAmbiguousRegistration`, `RuntimeFilterDeclarations` |
| Insertion, also with `any-peer` | `thirdPartyFilterInsertions`, `RuntimeFilterInsertions` |
| Claim | `advertisedClaimants`, `UnheldRoles` |
| Capability | The delivery at Stage 3 to `CapabilityInjector` |
| Check of an OPEN | `askOpenValidators` |
| Event | `registerSubscriptions`, at Stage 5 and for `subscribe-events` |
| Participant of the delivery graph | `busEndpointInputsWithTree`. It has three loops: the processes, the plugins of the configuration, and the endpoints of the `bus` block. Each one leaves out a pair that only declares, because the second or the third would else add again what the first left out |
| Families in the OPEN of a peer with no `family` block | `getPluginFamilies`, which asks the graph for the plugins of the peer |
| Session-ready report and the fence on live forwards | `sessionReplayDeclarations`, for the plugins that the graph gives to the peer |
| Dissemination | The graph. `revokeRemovedSourceGrants`, the one caller of `revokePeerOwner`, tries every process when the graph of before has none for the peer. It takes grants away and gives none, so it tries every process of the instance of the peer, also a copy that only declares: such a copy may still hold a grant from the time when it served |
| Source policy | `CaptureSourcePolicyOwners`: the copy is never an owner in the default instance |
| Enricher | `registerProxyEnrichers`: the copy adds nothing to an answer of the default instance |
| A request that the copy sends to the engine | The one check before the operation runs, in the table below. It refuses, and says that the default instance does not use the plugin |

**What such a copy may ask the engine.** Each operation of the engine states whether it acts on the caller's own records only. One check at the dispatch of the operations reads that, for a process that connects back and for a plugin in the daemon (the bridge). An operation that states nothing is refused.

| Operation | Answer to a copy that only declares |
|-----------|--------------------------------------|
| Its kept state, its own metrics, `report-issue`, `set-exit-disposition`, `cancel-request`, the end of a subscription, the output of a command that it answers | Runs, as for each plugin |
| `emit-event`, `dispatch-command`, `dispatch-command-args`, `inject-wire-route`, `update-route`, the install, the removal and the metrics of a route, the relay and the selection of routes, `batch-validate`, and every other one | Refused: "plugin guard cannot do this: the default network instance does not use it", with the lines of the table above as the fix |
| `subscribe-events` | Accepted and kept, and no event is delivered until the default instance uses the plugin |

**When such a copy fails.** It cannot stop Ze. For a pair that only declares, the failure policy `fatal` has the effect of `ignore`, in each place that asks `stopDaemonForPlugin`: an exit, a removal, a start after Stage 1, and two copies that declare different things after a restart. The stop is recorded, and `ze show doctor` shows it with the restart as its fix. A commit that makes the default instance use the plugin starts it. Two cases stay as today: a program that fails in the parse at the start, because Ze then has no schema and no list of pairs, and a copy of `red`, to which the policy applies as the author wrote it.

The rows of the first table but the last are readers or deliveries, so a copy that only declares needs no message of its own. Its other declarations (families as words of the configuration, commands, pipes, aliases) stay known, because the router has them once for all copies. The answer is made again in each commit, with the new configuration, and holds from the point where that commit starts or stops plugins. When the default instance begins to use the plugin, the declarations go in as after a start, and the peers that they concern get the notice of changed declarations of today. When it no longer uses it, they go out as after a stop, and the process stays. What the copy did while it served goes too: rows 2 to 9 and 12 to 14 of `### What the end, the start or a message of a process reaches` run for that pair, the notice `bus:participant-exit` included, under the same `on-exit` setting as at an exit. Its commands and its schema stay. `TestUnusedDefaultCopyDoesNothing` has the case of a copy that served, gave a watchdog route and installed a route, and then only declares. An undo brings the old answer back. The fix in the refusal of an operation names the lines of an operator that make the default instance use the plugin.

### A copy that needs a routing protocol

BGP, OSPF and IS-IS run in the default instance only until 4e-2, 4f and 4g. From Phase 9 on, Ze refuses the text of a configuration in which a copy of a named instance needs one of them. Its plugin needs a protocol when it depends on `bgp`, on a plugin of BGP, on `ospf` or on `isis`, by itself or through another dependency. Without the refusal, the copy of `red` would attach to the engine of the default instance, or wait for a BGP plugin that `red` cannot have.

```
Plugin guard cannot run in network instance red: it needs BGP (bgp-rib),
and BGP does not run in a network instance yet.
fix: delete network instance red guard

Plugin probe cannot run in network instance red: it needs OSPF (ospf),
and OSPF does not run in a network instance yet.
fix: delete network instance red probe
```

| Where the text is judged | What happens | Which function asks |
|--------------------------|--------------|---------------------|
| A commit in an editor or over an API, a reload, `ze config validate` | Refused as a whole, and what runs stays as it is | `verifyTree`, in `refuseUnresolvableDependencies` |
| A start, with a configuration that ran before | Ze runs that earlier configuration, and `ze show doctor` has the finding `doctor-config-rescue` with the message above. The refused text stays in its file | `finalizeConfigLoad`, beside `ExpandDependencies`. Its error is a load failure, which starts the path of 2026-12-24 in `core-design.md` |
| A start with no such configuration, or when that one is refused too | Ze prints the message and exits 1 | The same |

- Both callers ask one function, which gets the declarations of the external plugins. At a start Ze has them, because each program declares before the full parse. That early declaration (`EarlyDeclaration`) gets the dependencies and the statement as two more fields. Without a daemon, `ze config validate` reads them in query mode, as it does the schema.
- A start meets such a text when a person edits the file by hand, or when a new version of the program adds the dependency. A commit never stores one.
- No plugin is left out so that the rest can run. The block may be what filters traffic in `red`, and an earlier configuration that is whole is the ruled answer to refused text.
- The engine knows no name of a protocol here. `bgp`, each plugin of BGP, `ospf` and `isis` have one mark in their registration, which says that they run in the default instance only for now, and gives the name of the protocol for the message. The function that lists the pairs of a configuration follows the dependencies and refuses at the first mark. Only a plugin compiled into Ze can have the mark.
- The mark stays when a BGP plugin gets the statement in Phase 13. So no BGP copy starts in `red` through a configuration in this child, and no configuration that one phase accepts is refused by the next one.
- An optional dependency on a protocol refuses nothing. The copy of `red` gets no edge, and never one to the engine of the default instance.
- The tests with two BGP sets, or with two copies of a BGP plugin, give the plugin server the pairs themselves, so they do not pass this check.
- 4e-2 removes the marks of BGP with the first `bgp` block in an instance, 4f the mark of `ospf`, and 4g the mark of `isis`. Each one lifts the refusal for its own protocol, in any order.

### What the end, the start or a message of a process reaches

A third-party plugin can have a copy in `red` from Phase 9 on. So whatever such a copy can touch is fixed by Phase 9, or refused by name. This table has every place that the search found.

**The search**, without tests, on 2026-12-24. "The engine" is `internal/component/plugin/server`, `internal/component/plugin/process`, `internal/component/plugin/*.go`, `internal/component/bgp/reactor`, `internal/component/bgp/server` and `cmd/ze/hub`.

| # | `rg` for | Over | Positive control |
|---|----------|------|------------------|
| 1 | `RegisterProcessCleanup\(\|RegisterProcessGenerationCleanup\(\|RegisterProcessGenerationReady\(` | `internal`, `cmd`, `pkg` | `clearProcessCursors` |
| 2 | Each statement of `cleanupProcess` | `dispatch.go` | `emitParticipantExit` |
| 3 | `SubscribeEngineEvent\(\|\.Subscribe\(` | `internal`, `cmd` | `subscribeReplayFenceExit` |
| 4 | `\.Name\(\)` on a process, and `EndpointPath\(` | The engine | `withdrawPluginRoutes` |
| 5 | `map\[string\]\|sync\.Map` | The engine, and `internal/component/bgp/plugins/cmd`, `internal/component/bgp/config` | `cursors`, `pendingExternal` |
| 6 | Each row of the table of engine operations, and `RegisterEngineOp\(` | `internal` | `inject-wire-route` |
| 7 | `CounterVec\(\|GaugeVec\(\|HistogramVec\(` with a label `plugin`, `process` or `endpoint` | The engine | `ze_route_install_rpc_total` |

| # | Place | It finds the process today by | Decision | Phase |
|---|-------|-------------------------------|----------|-------|
| | **At the end of a process** | | | |
| 1 | Commands, pending requests, subscriptions | The process itself | Right already | - |
| 2 | Interactive sessions, and who may open one (`EndPluginSessions`, `UnregisterDynamicPluginInteractive`) | Name | The pair | 6 |
| 3 | Consumers of the UPDATE cache (`Coordinator.cacheConsumers`, `UnregisterCacheConsumer`, the last answers in the cache) | Name, in the one reactor | One list for each coordinator scope | 8 |
| 4 | Routes that a plugin installed (`withdrawPluginRoutes`, `installedByPlugin`) | Name | The pair. A copy installs and removes a route in the table of its own instance only, and another table is refused | 6 |
| 5 | Its reports, their rate and their windows (`report.ClearSource`, `forgetPluginReports`) | Name | The pair | 8 |
| 6 | `bus:participant-exit`, read by the watchdog (`forgetOwner`) | Name | The event has the instance and its scope. An owner of a watchdog route is the pair | 7 |
| 7 | `bus:participant-exit`, read by the reactor (`releaseReplayFenceOwner`) | Name | A reactor hears the end of a process of its own instance only | 7 |
| 8 | Cursors of `update text` (`clearProcessCursors`) | Beginning of a text that starts with the name | The key is the pair and the peer. Nothing compares the beginning of a text | 6 |
| 9 | Enrichers of an answer and their failures (`unregisterProxyEnrichers`) | Name | The pair | 6 |
| 10 | Configuration roots of an external plugin (`forgetExternalConfigRoots`) | Name | The pair. A root stays known while one copy has it | 6 |
| 11 | Stop records and the clean-up that comes late (`lateCleanupOwed`) | Name | The pair | 3 |
| 12 | Source leases and originated routes (`sourceGenerationCleanup`) | The process, but in the one reactor | The reactor of the instance of the process. With none, nothing is done | 8 |
| 13 | Origins of locators (`locatorOriginGenerationCleanup`) | Name | The pair | 7 |
| 14 | Who was told that a peer is up (`processEnded`) | Name, in the one reactor | The reactor of the instance of the process | 8 |
| 15 | Views of routes, contributed firewall tables, owned devices | The process itself, and a grant of a plugin compiled into Ze | Right already. A registration with such a grant and with the statement is refused at `init` | 9 |
| | **At the start or the replacement of a process** | | | |
| 16 | Originated routes that are sent again (`originGenerationReady`) | Name, in the one reactor | The reactor of the instance of the process | 8 |
| 17 | The state "up" that is repeated, and the route refresh to each peer (`processReplaced`) | Name, in the one reactor | The same. Without it, a restart in `red` would ask the peers of the default instance for all their routes | 8 |
| 18 | Filters that wait for their process (`pendingExternal`) | Name in the Stage 1 declaration | The pair, so the declaration of `red` never takes what waits for the default copy | 6 |
| 19 | Notice that the declarations of a peer changed (`SetPeerDeclarationsChanged`) | Nothing: the one reactor gets it | One for each coordinator scope | 8 |
| 20 | Who a peer waits for, and who answered (`pluginReadiness`, `apiSyncSignalled`) | Name, in one reactor | The name stays. A reactor knows the processes that serve its instance only, and there a name is unique | 8 |
| 21 | Processes, restarts, stops, delivery counts (`ProcessManager`), restart controllers | Name | The pair | 3 |
| 22 | Tokens and waiting connections, loaded plugins, claims, start order | Name | The pair | 4 |
| 23 | Participants of a commit, their answers, removals and undo | Name | The pair | 5 |
| 24 | Capabilities, filters, families, `openPolicyOwed` | Name | The pair, and copies that declare the same are one owner | 6 |
| | **When a message comes from a process** | | | |
| 25 | The sender of a request (`plugin.Sender`, `SameIssuer`) | Name | The pair, so two copies are two senders | 3 |
| 26 | `emit-event`, with a subscriber in the engine: the validation gate, the FlowSpec gate, a changed filter definition, the readiness of a peer, a locator snapshot, learned DNS servers, the link state | Nothing: a subscriber gets the event of every process | An event of a copy has the scope of the copy. A subscriber in the engine gets the scope of the default instance, which has the shared plugins too, unless it states another one. So no event of `red` turns a gate of the default instance on or off | 7 |
| 27 | The same, for the answers of a commit (`config_tx_bridge.go`) | Name in the answer | This subscriber states that it wants every scope, and matches the pair | 5, 7 |
| 28 | The command that a gate event names | The one owner of the command | The owner in the instance of the reactor that asks | 6 |
| 29 | `dispatch-command`, `dispatch-command-args`, `batch-validate` | The one owner of the command | The owner in the instance of the caller, or the shared one. No owner is a refusal that names `red` (parent K-7) | 6 |
| 30 | `update-route` | The one reactor | The reactor of the instance (AC-13) | 7 |
| 31 | Cached forward and release, relay and selection of routes, the refresh of a selection, source leases | The one reactor | The reactor of the instance of the caller. With none, refused: BGP does not run in `red` | 8 |
| 32 | `inject-wire-route`, `route-metrics` | Nothing: one injector and the main table | Refused by name for a copy of a named instance until 4e-2 gives both the table | 7 |
| 33 | Kept state (`state-get` and the others) | A grant by name | A key with the instance in it. Only a plugin compiled into Ze has a grant | 6 |
| 34 | `metrics-publish`, and the series of `ze_plugin_*` and `ze_route_install_rpc_total` | Name | The pair in Phase 6, the label in Phase 9 | 6, 9 |
| 35 | `report-issue` | Name | The pair, as row 5 | 8 |
| 36 | `set-exit-disposition`, `cancel-request`, the output of a command | The process itself | Right already | - |
| 37 | `resolve-dns` | Nothing | Right already: the router has one resolver | - |
| | **What Ze says or does about a process** | | | |
| 38 | Log lines about a plugin | Name | `network-instance` beside `plugin`, for a named instance only | 9 |
| 39 | Findings, questions of the doctor to a plugin, printed fixes, the support bundle | Name | The pair (`### What an operator sees of a copy`) | 9 |
| 40 | The stop of Ze for a plugin with the policy `fatal` (`stopDaemonForPlugin`) | Name | The pair, and never for a pair that only declares | 9 |

`TestProcessReachesItsInstanceOnly` has a case for each row with a phase. Phase 9 cannot end before each row is green, and no row has a later phase. The test also does searches 1, 3, 6 and 7 again on the source, and refuses a hook, a subscriber, an operation or a label that no row has. What is left for Phases 11 to 13 are values that only the BGP code of Ze writes (`### One decision for each holder`).

### The steps of the routing protocols

Parent K-13 orders by distance, then protocol, then owner. The protocol of an owner is the name in its pair. Nothing else is looked up, because an external plugin declares a distance and no protocol. A step is a distance and a name, and inside a step the default instance comes first, then the others by name.

| Case | Order and wait |
|------|----------------|
| No instance | Distance, then name, and one second between two owners: exactly today, because each owner is a step |
| Two endpoints of one protocol, such as `ospf-a` and `ospf-b` | Two names, so two steps, one second apart, as today |
| An endpoint `edge` that runs the plugin `ospf` | Its name is `edge`, and it is ordered by that name, as today |
| The endpoint `edge` with a copy in `red` | One name, so one step, and no wait between the two |
| `ospf` in the default instance, and an endpoint `edge` that runs OSPF for `red` only | Two steps. The wait is longer than it must be, and never too short |

Three places count or wait, and they use the same step: `OperationExecutor.Execute`, `RoutingStaggerAllowance`, and `ReloadRoutingStaggerAllowance`, which gives the hub the time for a reload. The start in `activateRoutingProcesses` is the fourth reader (AC-28).

### One decision for each holder

These values are one for the process today.

**The search**, over `internal/core`, `internal/component/bgp` and `pkg/plugin/rpc`, without tests, on 2026-12-24:

| # | What it looks for | Positive control |
|---|-------------------|------------------|
| 1 | Exported functions whose name begins with `Set`, `Register`, `Clear`, `Publish`, `Note`, `Apply`, `Configure`, `Record`, `Subscribe` or `Install`, and their calls in BGP outside `init` | `SetOriginValidator`, called by `bgp-rpki` when it ends and when it has no cache server |
| 2 | Package variables that a function other than `init` changes | `originValidator`, `upstreamASNs` |
| 3 | Objects of a package that are changed through their methods, which searches 1 and 2 do not see | `locatororigin.ClearSource`, `source.DefaultRegistry` |

`TestBGPHoldersAreOnePerInstance` does the three searches again on the source, and refuses a holder that is not in its list. Phase 12 repeats them before its first change.

A row with Phase 12 or 13 can wait until after Phase 9 for one reason: only the BGP code of Ze writes the value, and the mark of `### A copy that needs a routing protocol` keeps each copy of that code out of `red` until 4e-2. A value that the end, the start or a message of any other process can change has an earlier phase, the one of its row in `### What the end, the start or a message of a process reaches`. "-" means that nothing changes in this child.

| Holder | Decision | Phase |
|--------|----------|-------|
| Receive gate, validation states, gate command, selecting RIB for a recovery, and the two "logged once" marks (`ribevents`) | One for each instance. The events that switch the gates have a scope from Phase 7 on | 12 |
| Longest deferral of a selection (`ribevents`) | One for each instance. The FIB, which is shared, uses the longest of them | 12 |
| FlowSpec lookup and redirect (`ribevents`) | One, of the default instance, under parent C-1 (a). The RIB of a named instance registers none. The reactor of `red` never asks the provider of the default instance: it gets the answer that Ze gives today when no RIB has registered, and a FlowSpec route of `red` is refused | 12 |
| Observer before import (`importobserve`) | One for each instance | 12 |
| Event bus for End-of-RIB (`internal/component/bgp/server`) | Moves into the dispatcher, which each reactor has already | 12 |
| Batch validator (`bridge.go`) | One for each instance. The RPC of an external plugin does not use it, and asks in its own instance from Phase 6 on | 12 |
| Route injector (`bridge.go`) | Stays one here, and a copy of a named instance is refused from Phase 7 on. 4e-2 gives it the table | 7 |
| DNS resolver (`bridge.go`) | One. The router has one resolver | - |
| Notice that the declarations of a peer changed (registry) | One for each coordinator scope | 8 |
| MRT callbacks and the RIB dump | One, of the default instance (parent P-14). A named instance calls none of them | 12 |
| Buffer pools of BGP | One pair of pools with one budget. The budget is the sum of what each reactor needs, and each reactor changes its own part | 11 |
| Origin validator of RPKI (`internal/core/rib/policy`, `SetOriginValidator`) | One for each instance. The BGP chain uses the one of its reactor. A route of redistribution or of the Loc-RIB has a table, and its table gives the instance, as for `PublishLocalOriginAS`. With no validator in that instance the route is not validated, and no other instance is asked. The registration gives back a value that clears its own entry only. Today the end of any copy clears the one value, and the default instance then accepts invalid routes. Only `bgp-rpki` sets it, and it runs in no named instance before 4e-2 | 12 |
| Identity of a source (`internal/core/source`, `DefaultRegistry.RegisterPeer`) | One registry, and the instance is in the key beside the address. Today two peers `192.0.2.2` would share one identity, and the second would replace the AS of the first. Only a peer registers itself, and nothing clears it when a process ends | 12 |
| Origin of a locator (`internal/core/locatororigin`, `ApplySnapshot`, `ClearSource`) | One index, and its key is the instance and the name of the source. A clear names both. Today the key is the name of the process, so the end of a copy in `red` would remove the entries of the default instance. The instance of a snapshot is the scope of its event. The BGP of an instance reads its own part. 4g fills the part of `red` | 7 |
| Notation of AS numbers (`internal/core/bgp/asn`, `ConfigureFromBGP`, `Record`) | One for the router, because it says how Ze prints a number. Only the BGP of the default instance sets it. The set of `red` never writes it. 4e-2 says what the leaf does in `red` | 12 |
| Commit manager of the named commits (`SetCommitManager`) and the registry of announced routes (`cmd/announce`) | One for each coordinator scope. Today the registry keeps the first reactor for good | 12 |
| Filters of external plugins that wait for their process (`internal/component/bgp/config`, `pendingExternal`) | One list, and its key is the pair | 6 |
| Cursors of `update text` (`cmd/update`, `cursors`) | One map, and its key is the pair and the peer | 6 |
| Limit of the log lines of MUP (`nlri/mup`, `warnLimiter`) | One, and its key is the instance and the peer | 12 |
| Ring of bad packets (`internal/core/badpacket`) | One. An entry has the instance beside the address of the peer | 12 |
| Owners of the routes in `bgp-watchdog` | The plugin makes no statement here, and runs once. An owner is the pair | 7 |
| Peers that `show doctor` reads (`doctorReactors`) | One set, which holds several reactors already | - |
| GTSM rules (`gtsmPublisher`) | One. Parent K-16 changes it in 4e-2, and no reactor of `red` can start before that on a router | - |
| Metrics, loggers, families, codecs, handlers of attributes, encoding contexts, `locrib.Default`, and what the hub sets once at a start | One. They are filled at `init` or by the hub, or their key is the content or the table, so no engine or copy replaces the value of another | - |
| Clocks and counters for identities of messages, sessions and receipts | One. A number that is unique in the router is also unique in an instance | - |
| Attribute pools, codec tables, buffers that are used again | One. They hold no state of an engine | - |
| State in the packages of `role`, `gr`, `rib`, `rpki`, `filter_community`, `filter_family`, `filter_path_asn`, `filter_remove_private_as`, `cmd/update` without its cursors, `cmd/announce` | Moves into the copy, before the plugin makes the statement | 13, and 1 for `role` |
| BMP and EPE state | Stays one, and these plugins make no statement here. 4e-2 decides what they do for an instance | - |

A holder is found once, when a reactor or a copy starts, and is then kept as a pointer. A holder stays until Ze ends, so a pointer to it is never stale. It is a few words in size, and there is one for each name of an instance that had BGP.

### Reports

The report bus gets the instance as a fourth part of its key. The functions of today stay for the parts of the router that belong to no instance. A BGP set or a copy uses a reporter that was made with its scope. A test refuses the plain functions in `internal/component/bgp`. `ClearSource` for a plugin names the pair, so the end of a copy clears the reports of that copy only. `show warnings`, `show errors` and `show doctor` show the instance of an entry that has one, and an entry of the default instance looks as it does today.

### Measured cost

No lookup is added on the path of an UPDATE. A reactor keeps the pointer to its holder, so the read of the gate is the same single atomic load as today. An external filter costs one lookup for each call today, and it still does.

| Benchmark | What it shows |
|-----------|---------------|
| `BenchmarkReactorForwardRS` | An UPDATE from a client to the others, through the gate |
| `BenchmarkForwardDirect` | The direct path |
| `BenchmarkBusDelivery` | The delivery to a plugin. Its test asserts zero allocations already |
| `BenchmarkFilterDispatch_ZeroAlloc` | The call of a filter in the daemon |
| `BenchmarkStructuredPath`, `BenchmarkJSONPath` | The writing of an event, with the new field absent |

They run before Phase 3 and after Phase 15, ten times each. The numbers go into this spec.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| One name that holds both, such as `red/role` | Parent K-4 forbids it. Each reader would have to split it, and an endpoint can have any name |
| The `Ref` of 4a as the first part of the pair | Its zero value is the default instance, so a caller that forgets the instance gets the wrong copy in silence. It also holds the table |
| A process manager and a plugin server for each instance | It separates everything at once. But the shared plugins, the one commit, the one start order and the one stop order would each need a bridge between the servers |
| One process that serves all instances, with the instance on each message | Each plugin of BGP would have to separate its state by itself, and a plugin of today would mix two peers with one address |
| Every plugin gets a copy for each instance | `static`, `policy` and the interface component own things of the router, and two of them would write the same thing twice |
| A copy starts as soon as Phase 3 is done | Lookups that do not know the instance yet would find two processes. A third party can already start a copy with its own YANG |

### How we know that nothing changes

- The suites that exist run after each phase, with no edit of what they expect (AC-20). Phase 3 changes the form of calls in tests, and a program makes these edits
- `TestDefaultInstanceKeepsItsBytes` compares each changed message with bytes that were recorded before the first change
- Until Phase 9 no second copy can start, so each lookup has one answer, as today
- Before Phase 9 the key `per-instance` does not exist. Stage 1 refuses an unknown key and names it, so a plugin that has the statement too early is refused, and is never run as if it had not said it. `every-instance` comes with Phase 7, which acts on it
- From Phase 9 on only `fakecopy` and a third-party plugin with the statement can have a second copy through a configuration. The BGP plugins get the statement in Phase 13, and their mark keeps them in the default instance (AC-31). No plugin of a third party has the statement today, because it is new. When one has it, the operator sees each copy (AC-27)
- A router with instances and static routes runs the `ni-static` tests that exist

### Documents departed from

The parent has one row for each statement, and says what replaces it. This child changes these pages in the phase given here.

| Page | The page says | After this child | Phase |
|------|---------------|------------------|-------|
| `docs/architecture/api/process-protocol.md` | A process, its restart controller, its token, its clean-up, its state and its reports are found by name | By instance and name | 9 |
| `docs/architecture/api/process-protocol.md` | The notice that a participant ended has its endpoint, and one kind of clean-up hook gets a name | The notice has the instance too, and the hook gets the instance and the name | 9 |
| `docs/architecture/exabgp-bridge.md` | `bgp-watchdog` forgets the routes of the endpoint that ended | Those of that endpoint in the instance of the notice | 9 |
| `docs/architecture/bgp/replay-cursor.md` | The clean-up hook is there for any command package | It gets the instance and the name, and a cursor has both in its key | 9 |
| `docs/architecture/plugin/plugin-relationships.md` | The entries of a locator source go when the source exits | Those of the source in its own instance | 9 |
| `docs/architecture/api/process-protocol.md` | A second endpoint, a second owner of a capability, a family, a provider or an alias is refused, for the whole router | The refusal holds in one instance, and copies that declare the same are one owner | 9 |
| `docs/architecture/api/process-protocol.md` | A filter, an insertion, an OPEN check, a notice and `update-route` reach the peers of the router | They reach the peers of one instance | 9 |
| `docs/architecture/api/process-protocol.md` | A tier waits for every alias of a provider | For those of its own instance and the shared ones | 9 |
| `docs/architecture/api/process-protocol.md` | Protocols start one second apart, in the order of the distance | One second between two steps | 10 |
| `docs/architecture/plugin/plugin-system.md` | "A claim is daemon-wide", and dependencies and session reports use the plugins of the router | A claim holds in one instance, and so do the others | 9 |
| `docs/architecture/plugin/plugin-system.md` | An external process starts once, and "is never forked twice" | It starts once for the parse. With the statement it has one more process for each instance that uses it | 9 |
| `docs/architecture/plugin/plugin-system.md` | The participants of a commit are matched by name alone, and a plugin is asked about its own root | The caller gives the implementation and the instance, and a copy is asked about its own block | 9 |
| `docs/architecture/plugin/plugin-system.md` | Protocols activate by distance and name | By step | 10 |
| `docs/architecture/hub-architecture.md` | Protocols activate "in ascending `(distance, name)` order" | By distance, protocol and name, with one second between two steps | 10 |
| `docs/architecture/config/apply-ordering.md` | One second between two owners, and groups by distance and owner | One second between two steps, and groups by distance, protocol and owner. Each BGP set looks at its own peers | 10 |
| `docs/architecture/config/transaction-protocol.md` | An event, an answer and an operation name the plugin, and a request carries the own root | They also have the instance of the plugin, and a copy gets the own block of its instance | 9 |
| `docs/architecture/config/transaction-protocol.md` | The time for a commit counts the owners | It counts the steps | 10 |
| `docs/architecture/api/architecture.md` | A plugin that declares one node is one participant | One participant for each instance | 9 |
| `docs/architecture/api/commands.md` | "All peers" of a subscription | All peers of the instance of the subscriber | 9 |
| `docs/architecture/api/ipc_protocol.md` | The same | The same | 9 |
| `docs/architecture/core-design.md` | BGP joins with one reactor, and a report has three parts in its key | One coordinator scope for each instance. The instance is the fourth part of the key | 8 |
| `docs/architecture/forward-congestion-pool.md` | The budget is the need of the peers of one reactor | It is the sum of the needs of all BGP sets | 11 |
| `docs/architecture/irr-owner.md` | The IRR filter writes one record | One record for each copy | 13 |
| `docs/architecture/bgp/filter-irr.md` | The same | The same | 13 |
| `docs/architecture/meta/role.md` | The member of `role` goes on every export list | On those of the instance of the copy | 15 |
| `docs/architecture/doctor-and-health-checks.md` | Failures are held for each plugin name | For each instance and name | 9 |
| `docs/architecture/plugin/plugin-system.md` | A reload stops a plugin "only when the new config holds none of its roots" | Judged for each instance, on the copy of that instance | 9 |
| `docs/architecture/plugin/plugin-system.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/config/apply-ordering.md` | A request to decompose carries the plugin's "own root alone" | The own root, or the own block of one instance with the name of that instance | 9 |
| `docs/architecture/api/process-protocol.md`, `docs/architecture/api/commands.md`, `docs/architecture/core-design.md`, `docs/architecture/doctor-and-health-checks.md` | The fix for a plugin is `ze request plugin restart <name>` | For a copy of `red`, `ze request network instance red plugin restart <name>` | 9 |
| `docs/architecture/api/commands.md`, `docs/architecture/api/ipc_protocol.md` | A row of `show system subsystem list` has a name, a stage, a command count and a process | The row of a copy of a named instance also has the instance | 9 |
| `docs/architecture/cli/command-completion.md` | "`request plugin restart` offers every configured plugin" | Those of the default instance and the shared ones. The instance form offers the copies of its instance | 9 |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-2 | When does an instance use a plugin that can run once for each instance? No ruling of yours settles it. Your row of 2026-11-23, "with nothing written that registration is what runs", is near: it speaks of the bus, and was made before instances | (a) An instance uses it when its own configuration names it: a block, a filter in a chain, its endpoint on a peer, or a word that it adds to a peer. A plugin that waits for no such line runs in the default instance as today (recommended: the operator writes nothing new, and `red` cannot change the default instance); (b) a new list on the endpoint, such as `network-instance [ default red ]`: clear to read, but one more line to keep in step, and Ze must refuse a chain in `blue` that the list does not have; (c) the default instance always uses it, and `red` by (a): the plugin that only `red` wants then also filters and claims in the default instance | |
| C-1 | The two words that the author of an external plugin writes. They stay for a long time, because other people use them | (a) `per-instance` for "run me once in each instance that uses me", and `every-instance` for "give me the events of all of them" (recommended: each is a short answer to one question); (b) one key `network-instances` with the values `own-copy` and `all-events`, which cannot be written together by mistake, but is on another level than the list of the events | |


## Implementation Steps

Each phase is one commit or more, compiles, and leaves `main` working. The size is the number of files, estimated from searches on 2026-12-24.

| Phase | Size |
|-------|------|
| 1 Wiring, and `role` twice in one process | about 30 files, 20 of them new |
| 2 The pair | 4 files |
| 3 Processes by pair | about 55 source files and 205 test files, mechanical |
| 4 Loaded plugins, claims, graph, tokens. Until Phase 9 the graph is told that no plugin has the statement | about 20 files |
| 5 Commit, with the own block of the own instance for a copy | about 15 files |
| 6 Declarations, and what a name owns | about 35 files |
| 7 Events and `update-route` | about 30 files |
| 8 Coordinator scope, the hooks of the reactor, and reports | about 95 files, small edits |
| 9 Copies start, and an operator sees them | about 50 files and the pages, and one line for the mark in about 40 registrations |
| 10 Steps of the protocols | 10 files |
| 11 Buffers | about 10 files |
| 12 BGP holders | about 35 files |
| 13 State of the BGP plugins | about 35 files |
| 14 YANG groupings | 22 modules |
| 15 Two BGP sets | about 10 files |

1. **Phase: Wiring (MANDATORY FIRST), and the proof of A-1** -- `fakecopy`; the six `.ci` files as drafts; the recorded bytes and the first run of the benchmarks. Then the state of `role` moves from the package into the run of the plugin, and a test runs the real `bgp-role` twice in one process, on two connections
   - Tests: `TestTwoCopiesOfOneNameBothHandshake`, `TestDefaultInstanceKeepsItsBytes`, `TestRoleRunsTwiceInOneProcess`
   - Verify: the first test is red, because one copy starts and not two. It lands in Phase 9, when it is green. What lands here is `fakecopy` with its default copy and without the statement, `role` with its state in the run, and the other two tests, which are green. The test for unknown keys of Stage 1 has a case that refuses `per-instance` by name
   - Stop: if `TestRoleRunsTwiceInOneProcess` cannot be made green, A-1 is false. No later phase starts, and the design goes back to one process for each instance
2. **Phase: the pair** -- `internal/core/instancekey`, with the reading and the writing of the default instance
   - Tests: `TestUnstatedInstanceIsRefused` for the type
   - Verify: the package imports nothing of Ze but the error package
3. **Phase: processes by pair** -- the maps and lookups of `ProcessManager` and of its stop records, the restart controllers, the sender of a request, the argument of a `RegisterProcessCleanup` hook, and each caller. A caller that has no instance yet names the default one
   - Tests: `TestPluginLookupDoesNotAllocate`, `TestDefaultScopeCallersAreNamed`, `TestUnstatedInstanceIsRefused` for the manager
   - Verify: the suites of today are green, and the edits of tests are only the form of a call
4. **Phase: what is loaded, and in which order** -- the loaded set, the claims, the graph of the start and of the stop, the boot stages, the check for a cycle, the token of a copy
   - Tests: `TestTokenSaysWhichCopyConnects`, the cases of `TestPluginLookupsAskAnInstance` for these rows
   - Verify: a start with today's configurations has the same order
5. **Phase: a commit by pair** -- the participants, the events and their answers, the owner of an operation, the coverage, the order of a rollback, the request of the planner
   - Tests: `TestCommitParticipantIsInstanceAndName`, `TestRollbackOrderWithTwoCopies`
   - Verify: the names of the events are those of today
6. **Phase: what a plugin declares** -- filters, insertions, capabilities, the check of an OPEN, commands, families and the other declarations, the routes that a plugin installed, the owners of a source policy, the kept state, the series of the metrics, `cmd/ze/hub/filter_restore.go`; then what else a name owns until its process ends: the cursors of `update text`, the enrichers, the sessions, the configuration roots, the filters that wait
   - Tests: `TestSecondEndpointInOneInstanceRefused`, `TestSecondCopyDeclaresTheSame`, more cases of `TestPluginLookupsAskAnInstance`, the rows of this phase in `TestProcessReachesItsInstanceOnly`
   - Verify: no holder of a declaration has a name alone as key, and no `RegisterProcessCleanup` hook drops the instance that it gets
7. **Phase: events and `update-route`** -- the instance of an event in three forms, `every-instance`, the instance of `update-route`; the scope of an event that a plugin emits, and the scope of a subscriber in the engine; the instance in the event that a process ended, with the watchdog and the fences that read it; the origins of locators; the refusal of `inject-wire-route` and `route-metrics` from a copy
   - Tests: `TestSharedPluginAsksForEveryInstance`, `TestUpdateRouteReachesItsInstance`, the rows of this phase in `TestProcessReachesItsInstanceOnly`
   - Verify: `TestDefaultInstanceKeepsItsBytes` stays green, also for the event that a process ended
8. **Phase: one coordinator scope for each instance, and the reports** -- the reactor, the cache consumers, the notice of changed declarations; the four hooks of the reactor at the end and the replacement of a process, and the operations that use the one reactor; the key of the report bus, the reporter of a scope, and the instance in `show warnings`, `show errors` and `show doctor`
   - Tests: the cases for the coordinator in `TestPluginLookupsAskAnInstance`, `TestReportNamesItsInstance`
   - Verify: a second reactor in one scope is refused as today, and `show warnings` has the bytes of today
9. **Phase: the copies start, and an operator sees them** -- in this order: the instance in the list of plugins, in the support bundle, in the metrics and in each printed fix about a plugin; the restart command in the instance form with its completion; the rule of `### When an instance uses a plugin` with its one function, the delivery graph included, the check before each operation and the failure of a copy that only declares; the instance in a log line; the mark and the refusal of `### A copy that needs a routing protocol`, for a commit and for a start; then the statement `per-instance` in the registry, in the SDK and in the RPC, with the list of pairs, the start, the stop, the reload, the undo, the restart and the failure of one copy; the pages. The statement is the last commit of the code, so no copy can start before the rest is there
   - Tests: `TestTwoCopiesOfOneNameBothHandshake`, `TestExternalPluginOnlyInRed`, `TestUnusedDefaultCopyDoesNothing`, `TestInstanceUsesPlugin`, `TestPluginWithoutInstanceSupportRefused`, `TestCopyRestartsAlone`, `TestPrintedCommandNamesInstance`, `TestPluginMetricsNameTheInstance`, `TestCopyThatNeedsProtocolRefused`, `TestProcessReachesItsInstanceOnly` whole, and the six `.ci` files, which leave the drafts
   - Verify: each test of two copies was red before this phase. Before the commit with the statement, each row of the table of places is green, so no copy can start while one is open
10. **Phase: the steps of the routing protocols** -- at a start, in a commit, and in the time that the hub gives a reload
    - Tests: `TestRoutingApplyOrderWithInstances`, `TestExternalProtocolSteps`
    - Verify: the tests of the apply order that exist are green with no edit of their expectations
11. **Phase: the buffers** -- the budget as the sum of the parts
    - Tests: `TestBufferBudgetIsSumOfSets`
    - Verify: with one reactor, the budget is the one of today
12. **Phase: the BGP holders** -- each row of `### One decision for each holder` that says "one for each instance"
    - Tests: `TestBGPHoldersAreOnePerInstance`
    - Verify: no function of `ribevents` reads a gate without a holder
13. **Phase: the state of the BGP plugins** -- the package variables move into the copy, plugin by plugin, and each plugin then makes the statement; the record of the IRR filter. Two copies of a BGP plugin run in a test that gives the plugin server the pairs, and never through a configuration, because the mark of Phase 9 stays
    - Tests: `TestPerInstancePluginsHoldNoState`, `TestIRRInterestPerInstance`; `TestCopyThatNeedsProtocolRefused` and `TestPluginMetricsNameTheInstance` stay green with the new statements
    - Verify: no file of a reactor or of a BGP plugin is left on the list of R-1
14. **Phase: the YANG of BGP in groupings** -- the top level uses them
    - Tests: `TestBGPBlockCompilesUnderAnInstance`
    - Verify: `./le yang duplicates check`, and the parse suite with no edit
15. **Phase: two BGP sets** -- the whole of AC-17, the second run of the benchmarks, the pages that are left
    - Tests: `TestTwoBGPSetsShareNoState`, `TestPluginCopyPerInstance`, `TestPerInstanceProtocolPluginNames`
    - Verify: the numbers of AC-21 are in this spec

Phases 10, 11 and 14 need nothing after Phase 9, and can run beside 12 and 13.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line, and every 4e-1 row of the parent's two tables has a phase |
| Feature completeness | The five user stories work: three of a plugin author, two of an operator |
| Correctness | "Not found" in `red` never becomes the default copy |
| Naming | `network-instance` on the wire, "network instance red" in a sentence, and the name of the plugin stays the name |
| Data flow | Each lookup gets the scope from the one who asks, and never reads it out of a name |
| Operator errors and doctor codes | A refusal names the instance only when it is a named one, so the messages of today keep their text |
| Rule: default instance | It is written out where it is meant, and `TestDefaultScopeCallersAreNamed` has the file |
| Rule: the end of a copy | Each clean-up names the pair, and clears only what that copy registered |
| Rule: tests | No expectation of a test that existed changed |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| The pair | `go doc` of `internal/core/instancekey` shows no exported field |
| No lookup by name alone | A search for the lookups of `ProcessManager` finds no parameter that is a plain name without a scope |
| Copies of one plugin | `plugin-copy-internal`, `plugin-copy-external` |
| Two BGP sets | `TestTwoBGPSetsShareNoState` |
| No cost | The numbers of the benchmarks before and after |
| The pages | Each row of `### Documents departed from` changed in its phase |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Separation of instances | A copy of `red` cannot send a route, a command, an answer of a commit or a report for another instance |
| Token | Each external copy has its own random token. The token of `red` never opens the place of the default copy |
| Fail closed | When the RIB or the gate of `red` is absent, the routes of `red` get the answer that the default instance gives today in the same case. They are never judged by the default instance |
| Rights | The filter of commands of an endpoint applies to each of its copies |
| Resource use | A plugin has one process for each instance that uses it. The operator writes the instances, so no neighbor can make a process |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The zero value decides whether a missing instance is an error or the wrong copy. The type of 4a chose the default instance, which is right for a read of a table and wrong for a key.
- The copies have to start late. Each phase before that has one process for each name, so it can be tested with the suites of today.
- An owner and a block can be in different instances: `static` is shared, and owns the routes of `red`. So an operation needs both values.

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| A pair with private fields, and a zero value that is refused | The `Ref` of 4a; one joined name | "The pair" above |
| A dependency goes to the own instance or to the shared process, and a dependency on a protocol that does not run in an instance yet is refused | Fall back to the default copy | Parent K-5 (1): no other instance is tried. `ospf` and `isis` are one process each until 4f and 4g, and serve the default instance only (AC-31) |
| The boot process of an external plugin is the default copy | Stop it when only `red` uses the plugin | The parent's row about "starts each declared external process once" settles it |
| One function gives the processes that serve an instance, and it leaves out a copy that only declares | A check in each reader of a declaration | A reader that forgets the check would put a filter of `red` on the peers of the default instance (AC-25) |
| The protocol of a step is the name in the pair | A new statement of the protocol for an external plugin, or a lookup of the implementation | Without an instance, the order and the waits are exactly those of today (AC-28) |
| A subscriber in the engine gets the default instance unless it states another scope | A check in each subscriber | A subscriber that forgets it would act on an event of `red` (AC-32) |
| A copy that needs a routing protocol makes the text refused, and a start runs the last configuration that ran | Leave out that copy alone, and start the rest | The ruling of 2026-12-24 for refused text. The copy may be what filters the traffic of `red` (AC-31) |
| The holders are found once and kept | A lookup by scope on each read | No lookup for an UPDATE |
| The copies start in Phase 9 | Start the copies first | A lookup that does not know the instance would find two processes. The parts that an operator needs come before the statement in the same phase |
| The state of `role` moves in Phase 1, and that of the other BGP plugins in Phase 13 | All of them in Phase 13 | A-1 is proven with a real plugin before the phases that need it |

## Known Limitations

- No operator can use a copy of a Ze plugin before 4e-2. That is the plan of the parent. A copy of a third-party plugin can run from Phase 9 on, when it needs none of BGP, OSPF and IS-IS (AC-31).
- The RIB of a named instance has no table of its own before 4e-2, so the tests look at the state inside a set.
- What only BGP prints or measures does not name the instance before 4e-2. No BGP of a named instance can run on a router before that.
- An external plugin that no instance uses still has its default process, because Ze needs the declaration.
- A copy of a named instance cannot send `inject-wire-route` or `route-metrics` before 4e-2, because both know the main table only.

## RFC Documentation (Scope: protocol)

N-A: no RFC behavior changes.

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
- [ ] AC-1..AC-33 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, `./le test functional plugin`, `./le test functional reload` and `./le test functional parse`. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit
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
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-26 |
| Checked at | `9d6f1a7174` |
| Verdict | SUPERSEDED |
| Ruling | `plan/records/ruling-vrf-single-process-protocols.md` (owner Option B2 ruling of 2026-12-25) |
| Unwind completed | `spec-vrf-4e-0-unwind-plugin-copies.md` closed at `9d6f1a7174` (removed the Option A `instancekey` package, `fakecopy`, and all six Option A plugin-copy commits) |
| Replacement | `plan/post-release/features/spec-vrf-4e-1-bgp-vrf-foundation.md` (Option B2 single-process multi-VRF BGP foundation) |

Option A (per-VRF copies of built-in routing plugins) was superseded by Option B2 (`plan/records/ruling-vrf-single-process-protocols.md`), and all six Option A plugin-copy commits were unwound by `spec-vrf-4e-0-unwind-plugin-copies.md` at `9d6f1a7174`. The spec's status is cleared from `in-progress` to `design` with verdict `SUPERSEDED` so it no longer holds a WIP slot.
