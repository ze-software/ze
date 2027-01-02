# Spec: refused-commit-changes-nothing-1-apply-order

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A commit that fails while it is applied is undone in no order, so a plugin can go back onto the backend of the refused commit. The owner ruled on 2027-01-01 that a commit that fails leaves everything as it was. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Every statement about the code was read on 2027-01-01 or 2027-01-02. Nothing was run.

## Task

Two rulings of 2027-01-01 ask for this work.

1. A plugin that a commit starts programs the kernel before the running plugins have checked the commit. Thomas was asked whether to write the spec for a proposal that ends this. He answered (typed, `plan/records/ruling-refused-commit-changes-nothing.md`):

> "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required"

2. He was shown that his design of 2026-04-07 had been taken out of the page by a later commit, with no record that he was asked. In that design, plugins apply in the order of their dependencies and undo in the reverse order. He answered (typed, `plan/records/ruling-plugins-apply-in-dependency-order.md`):

> "Put your design back where it should be and let's make sure that we have code, we follow the design which was implemented and was there initially until some one decided he knew better than me."

This spec builds that order for the plugins that apply whole sections, and the undo that the first ruling needs. What is left of his design after it is under "Known Limitations".

`copp` is the plugin of the block `control-plane-protection`. Its rules go into the firewall, and only the firewall of the kernel accepts them.

| Defect | Producing function | What happens |
|---|---|---|
| Plugins that apply whole sections apply in the order of their names | `participantsWithoutOperations` (`internal/component/config/transaction/orchestrator.go`) sorts the names | A commit turns VPP on and moves the firewall to it. `firewall` applies before `vpp`, so VPP does not run yet. The rules wait, and Ze accepts the commit before VPP has said whether it takes them |
| The undo has no order | `subscribeRollback` (`internal/component/plugin/server/config_tx_bridge.go`) sends `config-rollback` in the order of the participant list. `collectRollbackAcks` then reads the answers by tier, when every undo has already run | A commit removes `control-plane-protection`, moves the firewall to VPP, and fails in `ospf`. `copp` can go back before `firewall`. Its rules then go to VPP, which refuses them |
| A broken plugin restarts too late | `handleRollbackAck`, called by `collectRollbackAcks` (`orchestrator.go`), restarts each plugin whose undo failed while it reads the answers, when every undo has already run | In the same commit, `copp` has already gone back, or failed to, when a broken `firewall` restarts under it |
| The stop of plugins can find no order | `stopOrderGraph` (`internal/component/plugin/server/reload_dataplane_writer.go`) adds an edge from each plugin that needs the data plane to the FIB writer. The FIB writer starts after `network-instance`, which depends on `static`, `ospf` and `isis` (`registry.AddConfigNeed`) | A commit removes the network instances and `static`, and no other protocol runs, so the FIB writer leaves too. The three form a cycle, and `stopCollectedProcesses` answers an error and stops none of them. Read, not run |

Goal: plugins that apply whole sections apply in one order ("One order"). First come the plugins that the commit stops and that nothing else needs, then the others by their dependencies, then the routing protocols, and last what the commit stops and a kept plugin used. After a failure they go back in the reverse of that order, one at a time. A plugin that cannot go back restarts before the next one goes back.

Not in this spec:
- Plugins whose undo puts nothing back. This spec asks them to go back in their place in the order, and they keep what they applied. LDP is one (`plan/release/fixes/spec-ldp-follows-a-commit.md`). `ddos-local` (`pendingConfig.rollback` in `internal/plugins/ddos/local/register.go`) and `ntp` are others: their undo only drops the config that waits for its apply, and no spec owns them ("Known Limitations"). `vrrp` currently applies its groups in `groupKeeper.applyCommit` after acceptance (`plan/release/fixes/spec-vrrp-follows-a-commit.md`), so its undo only drops pending config too; after Thomas's 2027-01-02 ruling (`plan/records/ruling-a-commit-succeeds-only-when-its-work-is-done.md`), `spec-vrrp-follows-a-commit.md` will be redesigned after this spec lands so VRRP starts its groups inside the commit, undoes them on rollback, and fails the commit on refusal.
- VRRP in a commit that moves its interface to another device, such as one that takes VPP away. While VRRP still applies in `groupKeeper.applyCommit` after acceptance, it runs after VPP has stopped; when `plan/release/fixes/spec-vrrp-follows-a-commit.md` is redesigned after this spec lands to start its groups inside the commit and fail the commit on refusal, it will own VRRP across that transition ("Known Limitations").
- A commit that the hub rejects after every plugin accepted it. Its way back is the work of `plan/release/fixes/spec-refused-commit-changes-nothing-3-start-on-the-running-config.md`, and stays as it is today ("Known Limitations").

## Required Reading

- [ ] `docs/architecture/config/transaction-protocol.md` - "Design decisions", phases, rollback, "Apply order" of section 3, dependency waiting
  → Decision: a plugin applies after every plugin it depends on has finished, and goes back before them. Plugins that do not depend on each other can apply at the same time. This spec departs from it in four cases ("Documents departed from").
  → Constraint: a plugin marked broken restarts before the plugins it depends on go back ("CodeBroken restarts happen between tiers"). The page of 2026-04-07 (`4c17ad0b34`) has the same sentence.
  → Constraint: a handler whose apply fails undoes its own part before it answers. The SDK calls `OnConfigRollback` only for an apply that was accepted, or that answered `sdk.ErrRunningConfigLost`.
- [ ] `docs/architecture/config/apply-ordering.md` - where a section apply sits
  → Constraint: interfaces, management, section applies, then routing by distance. This spec orders the section applies among themselves. Of the plugins that leave, some apply as the first sections, and the others after routing.
- [ ] `docs/architecture/plugin/plugin-system.md` - "Dependencies"
  → Decision: the graph of `Dependencies`, `OptionalDependencies` and `StartAfter`, with the labels of the processes, already orders starts and stops.
- [ ] `docs/architecture/config/yang-config-design.md` - "Design decisions"
  → Constraint: no config word, no check and no editor behavior changes.
- [ ] `docs/architecture/firewall/README.md` - "Multi-owner table registry and ownership rules", "Engine lifecycle and configuration pipeline"
  → Constraint: each apply of the firewall checks the tables of every plugin together. So rules that the new backend refuses have to leave before the firewall moves to it.

## Current Behavior

**Source files read:**
- [ ] `internal/component/config/transaction/orchestrator.go` - `operationNodes`, `participantsWithoutOperations`, `rollBackWithin`, `collectRollbackAcks`, `tierFn`
- [ ] `internal/component/config/transaction/solver.go` - `placeZone3Nodes` puts the section nodes of routing protocols after the others. It keeps the order in which the others arrive, itself or through `appendSectionNodes` when no protocol routes
- [ ] `internal/component/config/transaction/executor.go` - `Execute` applies one node at a time, `applySection`, `rollbackApplied`
- [ ] `internal/component/plugin/server/config_tx_bridge.go` - `subscribePhase`, `subscribeRollback`, `dispatchRollback`
- [ ] `internal/component/plugin/server/reload.go` - `affected` follows `AllProcesses`
- [ ] `internal/component/plugin/server/reload_compensation.go` and `internal/component/plugin/server/reload_recovery_schedule.go` - `restoreReload` first starts the plugins that the rejected commit had stopped (`runRecoverySchedule`), on the earlier config. It runs a transaction only after that, and returns before it when a start fails
- [ ] `internal/component/plugin/server/startup.go` - `selectedPluginGraph`
- [ ] `internal/component/vpp/operation.go` - `decomposeVPPOperations`: VPP applies by its section, except when a running VPP has to restart. Then it applies as `apply-vpp-startup`, before the interfaces
- [ ] `internal/component/vpp/startup_lifecycle.go` and `internal/component/vpp/vpp.go` - `Install` stops VPP and waits for its manager. When Ze starts VPP itself, the last step of that manager (`runWithOps`, `unbindAll`) gives the cards back to Linux, so they are back when the apply of `vpp` answers. `Install` records the settings that it applied last (`setActiveVPPSettings`). They do not say whether Ze stopped a VPP ("What leaves after VPP has stopped")
- [ ] `internal/component/vpp/stopforcommit.go`, `internal/plugins/systemd/vppunit.go` and `internal/plugins/systemd/vppcard.sh` - when systemd runs VPP, its unit gives the cards back: `ExecStopPost` runs the card helper as root, and `cmd_stop` of the helper binds each card to its earlier driver. `stopVPPUnit` waits until the unit has ended (`awaitVPPUnitEnd`), which is after `ExecStopPost`. So here too the cards are back when the apply of `vpp` answers. A card that the helper cannot give back stays with `vfio-pci`. The unit then ends as failed, `vppUnitEnded` takes that as ended, and the commit goes on, as today
- [ ] `internal/plugins/static/inject.go` and `internal/plugins/static/locrib.go` - `applyRoutesLocked` skips a route whose next hop names an interface that is not there (`checkNextHopResolvable`), until the next apply
- [ ] `internal/component/ike/dataplane/vpp.go` - `newVPPBackend` fails when VPP does not run
- [ ] `internal/plugins/firewall/vpp/verify.go` and `internal/plugins/firewall/vpp/classify.go` - `verifyAction` refuses `counter`, and `soleLimit` refuses a limit that matches what is over its rate
- [ ] `internal/component/plugin/server/reload_dataplane_writer.go` - `collectReloadStopProcesses` and `keepRequiredProcesses` say what a commit stops, and `stopOrderGraph` orders it
- [ ] `internal/component/firewall/engine.go` - `resolveReloadBackend`, the apply and its undo, and `configureAfterFlush`, which gives the tables of the other plugins back after a restart of the firewall
- [ ] `internal/component/iface/config_apply.go`, `internal/component/iface/restored.go` and `internal/component/iface/register.go` - the owed apply, the four reasons that set it, who hears its end, and `vppWaits`
- [ ] `internal/component/iface/backend_switch.go` and `internal/component/iface/instance_undo.go` - `switchBack`, the undo of a commit that changed the backend. It applies the earlier config measured against itself, and tells no follower
- [ ] `internal/plugins/fib/vpp/register.go`, `internal/plugins/static/restored.go`, `internal/component/ike/dataplane/vpp_restored.go`, `internal/plugins/vrrp/vpp/driver.go` and `internal/component/l2tp/plugins/pppoe-vpp/lifecycle.go` - what each follower of the interfaces does when it is told
- [ ] `internal/component/traffic/register.go`, `internal/component/traffic/reapply.go` and `internal/component/traffic/leave.go` - what a commit, a start and a reapply do with each error of the backend
- [ ] `internal/plugins/traffic/vpp/backend_linux.go` and `internal/plugins/traffic/vpp/restored_linux.go` - `applyAll` refuses a missing interface, and the backend hears when the interfaces are back

**Behavior to preserve:**
- For the plugins that are kept or that arrive: the section applies come between management and the routing protocols, and one second lies between two routing protocols
- One `config-rollback` for each participant, and the `Rollback:` lines of the answer
- A commit that removes `control-plane-protection` and moves the firewall to VPP is accepted, as today

**Behavior to change:**
- The order of the section applies, of each `config-rollback`, of the restart of broken plugins, and of the stop of plugins
- What the VPP backend of `traffic` answers for a missing interface while the interfaces wait for VPP, and the text of that warning
- When VPP stops in a commit that removes `vpp` or sets `vpp enabled false`
- What the VPP backends of the firewall and of `traffic` answer when they have to take everything out of a VPP that Ze has stopped
- What the interface component does when the undo of a commit goes back to VPP: it makes all its interfaces when VPP has started again, and tells its followers

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The startup graph | `internal/component/plugin/server/startup.go` `selectedPluginGraph`; `registry.PluginGraph`; `registry.TopologicalGraphTiers` | Orders starts, and the stop of the daemon. The stop of the plugins that a reload removes uses it with one more edge, from each plugin that needs the data plane to the FIB writer (`stopOrderGraph`) | Extends: one function makes the list for the section applies, their undo and the stop of the plugins that leave. It replaces `stopOrderGraph`, and keeps its edge where that edge closes no cycle ("The graph") |
| The order by name | `internal/component/config/transaction/orchestrator.go` `participantsWithoutOperations` | Sorts the names | Replaced. The name decides only where no dependency does |
| The tiers of the rollback answers | The same file, `tierFn`, `collectRollbackAcks` | Looks the names of the processes up as registration names, and waits by tier | Replaced: `tierFn` is deleted, and the undo walks the list of the server. A second order could disagree with the first |
| `Produces` and `Consumes` | `docs/architecture/config/transaction-protocol.md`, "Derived edges: produces and consumes" | Orders operations by the resources they declare | Does not apply: a section apply names no resource, and `Dependencies` already says that `fib-vpp` needs `vpp` |
| The way back of a rejected reload | `internal/component/plugin/server/reload_compensation.go` `restoreReload`, `restoreOriginalJournals` | Starts the plugins that the rejected commit stopped, on the earlier config. Then it runs a transaction from the new config to the old one | Does not apply: what goes wrong there goes wrong before that transaction, and child 3 owns it ("Known Limitations"). The transaction gets a list from the same function as any other |
| Restart of a broken plugin | `internal/component/config/transaction/orchestrator.go` `handleRollbackAck` | Restarts it between two tiers of answers, when every undo has already run | Reused: the next plugin now goes back after it, so the restart comes before its dependencies go back, as the design says |
| What a commit stops | `internal/component/plugin/server/reload_dataplane_writer.go` `collectReloadStopProcesses`, `keepRequiredProcesses` | Names the plugins that no section and no kept plugin needs. A kept plugin keeps what it names in `Dependencies`, the FIB writer excepted | Reused: its answer says which plugins leave |
| The groups of the solver | `internal/component/config/transaction/solver.go` `placeZone3Nodes` | Puts the sections that do not route first, and then one group for each distance | Extends: one more group at the end, for the last part of the list |
| The wait for a VPP that is not connected | `internal/component/iface/config_apply.go` `applyConfig`, `applyIsOwed`, `oweFullApply`, `oweLatePortApply`; `internal/component/iface/restored.go` `FollowDataplaneRestored`; `internal/component/traffic/reapply.go` `ReapplyBackend`, `raisePendingTraffic`; `internal/component/traffic/backend.go` `ErrBackendNotReady` | The interfaces wait for VPP, and `traffic` applies again when they are there. Until then it warns that VPP is not connected | Extends, for the cure of R-7: `traffic` can ask whether the interfaces wait, and the warning has a second reason |
| The operation of `vpp` | `internal/component/vpp/operation.go` `decomposeVPPOperations`, `vppOperationDecls` | `vpp` says by an operation that a running VPP has to restart before the interfaces apply | Extends, for R-5: a second operation says that VPP stops |
| The settings of the VPP that Ze runs | `internal/component/vpp/show_status.go` `setActiveVPPSettings`, `getActiveVPPSettings` | Tell `show vpp` what the last apply of `vpp` asked for | Extends, for R-9: `vpp` also records that Ze has stopped VPP, and the VPP backends of the firewall and of `traffic` can ask for that. The settings alone do not answer it |
| The way back to the earlier backend | `internal/component/iface/backend_switch.go` `switchBack`, `leaveBackend`; `internal/component/iface/commit_step.go` `dataplaneEpoch`; `internal/component/iface/config_apply.go` `oweFullApply`; `internal/component/iface/restored.go` `notifyDataplaneRestored` | The undo of a commit that changed the backend applies the earlier config to the backend before. A restart of VPP makes every interface again and tells the followers, but only while the config is on VPP | Extends, for R-11: the way back does both too, when VPP has started again in between |
| A reload that brings an earlier config back | `internal/component/config/transaction` `ReloadOrigin` | Says why a reload runs: an operator, a rejected commit, or the end of a confirm window | Reused, for a graph with a cycle ("The undo") |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-01 | "A commit or a reload that fails leaves everything as it was, so everything is checked before anything is changed. Thomas said (typed): "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required". The rest of this row is the main session's reading, not his words: the rule holds for the kernel, VPP and every plugin, a plugin that the commit starts included; a check has no side effect, so a further pass is added where one pass cannot see everything; and a failure during the apply is undone to the same state" | departs | The new order makes VPP refuse a return that works today: one that moves the firewall back to VPP while the DDoS protection, or `anomaly shape`, still has a rule in it (R-3). The rejected commit then stays in part. It is under "Documents departed from". For the rest, this spec does one part of the decision: when a plugin fails while it applies, all are asked to go back, in the reverse order. Two parts stay as they are today, and child 3 does them: a plugin that the commit starts acts before the checks, and a commit that the hub rejects after every plugin accepted it can stay in part. Some plugins put nothing back when they are asked ("Known Limitations") |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2026-04-07 | "Plugins apply a configuration change in the order they depend on each other, and undo it in the reverse order. A plugin starts to apply only after the plugins it depends on have finished. Plugins that do not depend on each other can apply at the same time. This is the design of 2026-04-07. On 2027-01-01 Thomas ordered (typed): "Put your design back where it should be and let's make sure that we have code, we follow the design". The wording of the order is the one of the page of 2026-04-07, shortened by the main session" | departs | The plugins that are kept or arrive apply dependencies first, and every undo is the reverse. Four groups apply before something they depend on, which the decision forbids: BGP filters before BGP, other kept plugins before the routing protocol they depend on, plugins that the commit stops ("One order"), and what lets go of a VPP that the commit takes away. All four are under "Documents departed from" |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-02 | "A commit succeeds only when its work is done. When one part cannot be done, Ze refuses the whole commit, puts everything back, and says what failed, so that the operator can take that part out, commit the rest, and try that part again. Thomas was asked what a commit of a VRRP group does when the group cannot start yet: accept it and report the group that waits, refuse it, or only check first that VPP is connected. He was told that Ze accepts it today, and the main session recommended that. He answered: "We can never ever accept a commit and not do the work. That would be absolutely stupid because people expect the outcome to be there because the commit succeeded", and "we should refuse everything all back and then explain what failed so the customer can remove what failed, commit what work and try again with the section we failed. That's the only acceptable way we can do something"" | departs | R-7 preserves today's pre-existing `ErrBackendNotReady` wait for `traffic` while `interface` waits for VPP startup (when a commit turns VPP on and limits a VPP interface such as `uplink.100` that `interface` has not created yet, `traffic` accepts and warns with `doctor-traffic-pending` until the interface appears instead of refusing the commit; already recorded as open in `plan/records/ruling-a-commit-succeeds-only-when-its-work-is-done.md`). See "Documents departed from" |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-02 | "keeps one exception: a commit with a missing network card is accepted, provided the commit's own answer names the missing card." | agrees | Missing-card behavior is unchanged by apply order |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-02 | "keeps two exceptions for routing-dependent plugins: BGP filters keep applying before BGP" | agrees | BGP filters and the other kept plugins that depend on a routing protocol stay before it in part 2, as Thomas approved on 2027-01-02 (`plan/records/ruling-apply-order-routing-exceptions.md`) |
| `docs/architecture/config/transaction-protocol.md` | Apply order | `internal/component/config/transaction` | "(`registry.TopologicalTiers`). Plugins in tier 0 have no dependencies in the" | agrees | Part 2 of the list comes from the three kinds of edge that this function reads. The server makes the list, because it knows which registration each process runs |
| `docs/architecture/config/transaction-protocol.md` | Apply order | `internal/component/config/transaction` | "sections by participant name. So the deadline above is the sum of all budgets." | agrees | The sections get the order of the list. One node still applies at a time, so the deadline stays the sum |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | `internal/component/config/transaction` | "The engine does not manage per-plugin dependency graphs at runtime." | departs | The engine orders the section applies by the graph it already has for starts and stops |
| `docs/architecture/config/transaction-protocol.md` | Phase 2: Apply | `internal/component/config/transaction` | "the engine does not track inter-plugin" | departs | The same |
| `docs/architecture/config/transaction-protocol.md` | Phase 3: Rollback (conditional) | `internal/component/config/transaction` | "Drains rollback acks in reverse dependency-tier order" | agrees | The undo of a plugin now also starts only when the plugins that depend on it have answered |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | `internal/component/config/transaction` | "The engine drains rollback acks in reverse dependency-tier order." | agrees | The same |
| `docs/architecture/config/transaction-protocol.md` | Phase 3: Rollback (conditional) | `internal/component/config/transaction` | "CodeBroken restarts happen between tiers so a plugin marked broken is" | agrees | It becomes true: today every undo has run before the first restart |
| `docs/architecture/config/transaction-protocol.md` | 14. Failure Modes | `internal/component/config/transaction` | "Engine restarts plugin once via 5-stage protocol between rollback tiers." | agrees | The same |
| `docs/architecture/config/transaction-protocol.md` | Rollback ordering | `internal/component/config/transaction` | "Rollback acks are collected in reverse" | agrees | The undo runs in that order too. Operations still go back before sections |
| `docs/architecture/config/transaction-protocol.md` | 9. Dependency Waiting | `internal/component/config/transaction` | "The order in which plugins apply comes from their dependencies (section 3," | agrees | This spec builds it for sections. A plugin can still wait for an event of another one |
| `docs/architecture/config/transaction-protocol.md` | Decomposition ownership | `internal/component/config/transaction` | "operations complete. Today it orders them by participant name, which departs from the" | agrees | The code stops departing from the design, and the sentence goes |
| `docs/architecture/config/apply-ordering.md` | The decisions | `internal/component/config/transaction` | "Two coarse nodes are ordered against each other by their dependencies: a plugin" | agrees | `vpp` applies before `firewall`. The four groups that do not follow it are the departure from the row of 2026-04-07. The name decides only where no dependency does |
| `docs/architecture/plugin/plugin-system.md` | Dependencies | `internal/component/plugin/server` | "drives cycle preflight, phase promotion, per-phase handshakes, and reverse-order" | agrees | The same graph, with one more use |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | What is kept or arrives keeps its place around routing. Only plugins that the commit stops move, before or behind it, and they start nothing |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | The same |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | The protocols that are kept or arrive keep that order. One that leaves starts nothing, and applies before or after them |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | What Ze does with a plugin that fails does not change, only when it restarts one. `vpp`, which declares an operation today, gets a second one. No other plugin has to declare anything |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve." | agrees | After a failed apply the running services get back what they served. A rejection after the last apply is the work of child 3 |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "the code should only import subsystem/plugin which are used" | agrees | The transaction package is given the order, and drops its use of the registry. The VPP backend of `traffic` asks the interface component whether it waits, which is a state of that component and not its config |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2027-01-01 | "A Ze that runs as root on its own store refuses a change that sets" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP" | agrees | Management applies before the section applies, as today |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by" | agrees | The second stays between the protocols that are kept or arrive. One that leaves does not start, so it waits for none |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply" | agrees | The distance of BGP does not change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | The order is one for each process, and no process is added |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses" | agrees | The daemon runs in every path of this spec |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | It is about a boot, which does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops" | agrees | Event delivery does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | No grant changes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | The dependency stays |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Its process does not change |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2027-01-01 | "The traffic of a configured tunnel goes through" | agrees | What IPsec applies does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | How the firewall applies does not change, only when |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed" | agrees | No set changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2027-01-01 | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | What IPsec applies does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Requiring new declarations or a management-only recovery mode for policy groups, source lists or configuration ordering." | agrees | The order comes from declarations that exist. `vpp` declares an operation today, and gets a second one. No other plugin has to declare anything |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature" | agrees | The general checks give that refusal first, as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is" | agrees | The verdict does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation," | agrees | The verifier does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes`" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | The subscriber and its list do not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's" | agrees | The reactor lock is used as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable" | agrees | How BGP reads its peers does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every" | agrees | An accepted commit does what it does today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | No config word changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib`" | agrees | LDP gives its labels away as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only`" | agrees | No permission changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address" | agrees | No config word changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose" | agrees | Session admission does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "The two 2026-11-26 and 2026-11-29 rows above" | agrees | It is about a boot, which does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be" | agrees | No route advertisement changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving" | agrees | The hub step that does it does not change |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning and later" | agrees | A pushed config takes the path of a commit, as today |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "Every `policy route` rule must declare an explicit" | agrees | No config word changes |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "then remove order from policy route once insert" | agrees | No config word changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until" | agrees | The wait comes after the activation, as today |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval. A" | agrees | The refresh does not change |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision of 2026-09-18 | "we should treat process creating routes like" | agrees | The End-of-RIB marker does not change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time" | agrees | No route path changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-29 | "When next-hop self resolves to an IPv6 address" | agrees | No route path changes |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD and FRR for a private-ASN" | agrees | No message changes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes" | agrees | No message changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit compile" | agrees | No address family changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "`fib-kernel` `AF_MPLS` and `fib-vpp` (IP + MPLS)" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2027-01-02 | "Automatic and general drift sweeps run periodically" | agrees | The drift check does not change |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`:" | agrees | No build tag changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on" | agrees | No build tag changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved" | agrees | What a restore reads does not change |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the" | agrees | The firewall switches its rules in the cutover of the restore, as today |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside" | agrees | The marker does not change |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering" | agrees | No login changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-31 | "Nothing goes to a TACACS+ server for a command" | agrees | No login changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "An object that exists has every metric of its" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "Every metric of Ze's own has one form:" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The Netdata-compatible metrics keep the names" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The first row above is narrowed for a feature" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The name from the configuration says which BGP peer" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "A label holds only values that Ze or its configuration lists." | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "beside a total, because Prometheus works it out" | agrees | No metric changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address" | agrees | No address group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address" | agrees | No address group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2027-01-02 | "When a downloaded address list (URL, DNS, country, or IRR) has no stored data at startup or after a clear" | agrees | Address-group cold-start handling is unchanged by apply order |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route" | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint" | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip" | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`)" | agrees | The bridge does not change |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf`" | agrees | No name lookup changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from" | agrees | No name lookup changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard" | agrees | No name lookup changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands" | agrees | No command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state" | agrees | No config word changes |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "key that declares a value check completes" | agrees | No command changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "modifies an existing config line (such as" | agrees | No display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant replaces the destinations" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address a participant" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants:" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside" | agrees | No display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No login and no listener of the API changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller" | agrees | No login and no listener of the API changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit" | agrees | No message to a peer changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once" | agrees | The graph and its compile do not change |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "An API config session (REST, gRPC, gNMI) commits" | agrees | The session gives the same candidate to the same reload |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve" | agrees | The restart marker does not change |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "MAC address, and interface/IP migration are declarative" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "they change the machine's state directly, in place of the Unix commands" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Ze uses horizontal columns when they fit" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup:" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "The plugin declares it where it registers its pipe filters" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "You should have a default key for each limit for each command" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "it is judged by that type's check, the address-family registry lookup" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form, as on other routers" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp peer` answers the peer rows themselves," | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the default key is `name`." | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "matching one remote IPv4 or IPv6 address" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `name` selects a configured" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its" | agrees | It is about route announcements, and no config commit |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | The gate comes before the first apply, as today |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across BGP, OSPFv2/OSPFv3," | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission," | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first:" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service" | agrees | Who checks a list does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers" | agrees | The firewall still enforces the list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "One keyword, `none`, may stand alone in any" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject rule whose own address" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group`" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the table’s" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "root against data-plane pruning at startup" | agrees | It is about a boot, which does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group `url` accepts HTTP and HTTPS" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier for" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`invert yes` applies to `cidr`, `dns`, `url`," | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "2-tuples stay separate from unary" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS in firewall" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server. It contacts no outside" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "stands with the earlier-configuration start path: startup never cuts" | agrees | It is about a boot, which does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "The shared draft of the session editor keeps" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no numbers: a change is" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell what the operator meant," | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved, and renamed again shows" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an entry in which a colleague" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "clears a shared draft that Ze cannot read" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "confirms a discard that Ze stopped" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that clashes with the current" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2027-01-01 | "exchanges heartbeats over the SSH connection of the session" | agrees | Its rollback is a reload to the earlier config, which gets the same order. The one return that VPP refuses is a departure from the decision on a commit that fails, and stands there |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "`ze config edit -f` refuses a config name the" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer, a group and" | agrees | No config word changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route" | agrees | It is about a boot, which does not change |
| `docs/architecture/traffic/fw-7-traffic-vpp.md` | Recording config on a missing connection | `internal/component/traffic` | "When VPP is not connected at the start of `Apply`, the VPP backend returns" | agrees | That case stays. The same error gains a second case: VPP is connected, and the interface is still to come |
| `docs/architecture/traffic/fw-7-traffic-vpp.md` | An interface that cannot be served | `internal/component/traffic` | "Such an interface fails a commit as a whole. It fails no start of Ze, no undo and" | departs | A commit is accepted while the interfaces wait for VPP. An interface that is missing while nothing waits still fails it |
| `docs/architecture/traffic/fw-7-traffic-vpp.md` | Leaving the backend | `internal/component/traffic` | "none: not connected, no reply in time, or a broken connection" | departs | The page reports limits that can still be in VPP in each of these cases. When Ze itself has stopped VPP, none can be there, and Ze reports none |
| `docs/architecture/iface/management.md` | A config apply places the interfaces around the creation of the devices | `internal/component/iface` | "before, applies the previous config to it, and drops the undo of every other operation." | agrees | It stays so. When VPP has started again since the commit, that apply makes every interface, and the followers are told after it |
| `docs/features/interfaces.md` | VPP (opt-in, via GoVPP) | `internal/component/iface` | "each is applied again once this pass has ended, even when it failed, because the" | agrees | The same now holds after an undo that went back to VPP |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default" | agrees | `ze init` does not change |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer" | agrees | `ze init` does not change |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "MAC address, and interface/IP migration are declarative" | agrees | No command changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | No route advertisement changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs" | agrees | No route advertisement changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement" | agrees | No route advertisement changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | What BGP reads of an interface does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused." | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop an established session." | agrees | How BGP follows an address does not change |
| `docs/architecture/iface/logical-name-resolution.md` | Design decisions | decision of 2027-01-01 | "The factory MAC address identifies a network card, and a name never does" | agrees | How Ze finds a card does not change |
| `docs/architecture/iface/logical-name-resolution.md` | Design decisions | decision of 2027-01-01 | "A protocol names an interface that the configuration declares" | agrees | No name of the operating system is accepted in a new place |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged." | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external VPP" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued" | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration use the same time" | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "has exactly two forms. (1) Inside the single timer" | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted. Routes are withdrawn" | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "systemd configuration: Ze cannot be sure that an OS update" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test and the loss declaration use the same time" | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data" | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery." | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal" | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze's own VPP started outside `ze-vpp@<release>.service`" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "Ze's own VPP build is always shipped with Ze" | agrees | What Ze ships does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP, the one installed with Ze." | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26" | agrees | No patch of VPP changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "asked whether every image carries VPP, test images included" | agrees | What Ze ships does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | What Ze ships does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release. The first release ships the Linux kernel data plane" | agrees | The page says that this row no longer holds. This spec covers VPP and the kernel |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze starts VPP only in a way that it controls" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Who starts VPP and which VPP runs are two questions." | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "On a Linux server the `ze` program carries Ze's VPP" | agrees | What Ze ships does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | What Ze ships does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze does not work with a VPP that is not its own" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The time between two tries to start VPP doubles" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up" | agrees | How Ze recovers a VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "Ze detects how to start VPP, and no configuration setting chooses it." | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "When a new Ze finds the VPP that an older Ze release started" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "Every appliance image carries Ze's VPP unless its appliance.json says" | agrees | What Ze ships does not change |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the interfaces it listens on" | agrees | The interfaces it listens on do not change |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | No message to a peer changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "is a same-session write that carries the stored sent receipt" | agrees | No message to a peer changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement" | agrees | No message to a peer changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "suppresses standard communities, the Section 4.6 NO_EXPORT" | agrees | No message to a peer changes |
| `docs/architecture/l2tp/bng-1-radius-attributes.md` | Design decisions | decision of 2026-12-30 | "RADIUS Access-Accept and CoA select a named subscriber rate policy" | agrees | The limits of a session do not change. Only the kernel backend holds them |
| `standards/rfc/short/rfc8907.md` | Compliance Checklist | `internal/component/plugin/server` | "[RFC8907-8.3-2] [MUST] Start and stop records for the same event MUST have matching task_id argument values. (§8.3, Accounting Arguments)" | agrees | The command that commits is accounted once, as today. The order of the applies inside it writes no record |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | decision of 2026-11-23 | "When Ze does not believe the host has enough resources for VPP to remain stable, it warns and still starts VPP." | agrees | How Ze starts VPP does not change |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "Ze starts VPP directly from the bytes in the ze binary." | agrees | How Ze starts VPP does not change |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "A preloaded wrapper answers the file calls of a program that starts from memory" | agrees | How Ze starts VPP does not change |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "A build of Ze without VPP needs no C compiler" | agrees | No build changes |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2027-01-01 | "VPP stops when Ze stops, with systemd too." | agrees | A stop of Ze does not change. This spec moves only the stop of VPP inside a commit |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "One program is on the disk, `ze`." | agrees | What Ze ships does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | How Ze recovers a VPP does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | How Ze recovers a VPP does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process" | agrees | How Ze recovers a VPP does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-11-23 | "D-1 (a VPP API loss with the process alive) resolves on the VPP lifecycle's two recovery forms." | agrees | How Ze recovers a VPP does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-12-30 | "E-1 (unknown-outcome PPPoE session creation during a Form 1 reconnect)" | agrees | How Ze recovers a VPP does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | decision of 2026-12-30 | "C-1 (configured subscriber rate for PPPoE on VPP and kernel)" | agrees | No config word changes |

## Design

### One order

One commit has one list of plugins. The server makes it and gives it to the coordinator. A plugin is **kept** when it runs before the commit and after it.

| Part | Which plugins | Order inside | Why there |
|---|---|---|---|
| 1. First | The ones that the commit stops, when no kept plugin depends on them | Dependents first | They let go before anything they stand on changes. `copp` takes its rules out of the kernel before the firewall moves to VPP |
| 2. | The kept ones and the new ones that are no routing protocol | Dependencies first | A plugin builds on what is there |
| 3. | The routing protocols that are kept or new | By distance, as today | The order of 2026-12-13 |
| 4. Last | The other ones that the commit stops | Dependents first | A kept plugin lets go of them first. OSPF takes its routes out of the FIB writer before that one leaves |

A plugin that the commit stops is in part 4 also when a plugin of part 4 depends on it. Plugins that the dependencies do not order go by name. A routing protocol is a plugin with a distance (`RoutingDistance`), so `ldp` is in part 2.

| What | How |
|---|---|
| The applies of whole sections | Forwards through the list, one plugin at a time |
| `config-rollback` | Backwards through the same list, one plugin at a time. The next plugin goes back only when this one has answered |
| The restart of a plugin whose undo failed | When it has answered, before the next plugin goes back. So a broken `firewall` is on the kernel again before `copp` puts its rules back |
| The stop after an accepted commit | Part 1, then part 4 |

**Who is in the list.** Every participant of the transaction. The apply passes over the ones that apply by operations in this commit, such as `interface` or a running `bgp`: their operations keep their own place. The undo passes over none of them, because each participant gets `config-rollback`. The operations themselves are undone before all of this, as today. A plugin that Ze starts only after the transaction (`deferredAutoLoad`) is no participant.

Interfaces and SSH apply before the first section, as today. So a plugin of part 1 that stands on an interface lets go after the operations of that interface.

**Whose order it is.** The list is the main session's reading of two decisions of Thomas: his design of 2026-04-07 (build in the order of the dependencies, undo in the reverse order) and his order of 2026-12-13 (interfaces, then SSH, then the routing protocols by distance). He has not seen the places of part 1 and part 4 yet. They are shown to him under "Documents departed from".

**What the commit stops.** `collectReloadStopProcesses` says it. It is not each plugin whose block goes: a `firewall` block that goes while `copp` is kept does not stop the firewall, because `copp` needs it. So that firewall is in part 2. Two cases need a word:

| Case | Its place |
|---|---|
| The operator wrote the plugin under `bus { endpoint }`, and its block goes | Ze does not stop it, but it lets go all the same. It counts as leaving in the list, unless a kept plugin names it in `Dependencies`. The stop leaves it alone |
| `vpp`, when the commit removes its block or sets `enabled false` | VPP stops. What the commit moves away from VPP has to let go first, and a routing protocol has to find the cards in Linux. So `vpp` applies both changes by an operation, behind part 1 and part 2 and before part 3 ("A commit that takes VPP away"). Its place in the list, part 4 or part 2, then only says when it gets `config-rollback` and when the plugin stops |

#### The graph

A plugin depends on every plugin that its registration names in `Dependencies`, `OptionalDependencies` or `StartAfter`, the providers that another plugin adds with `registry.AddConfigNeed` included. The graph holds all the running plugins, and the list then keeps the participants. So `firewall` applies after `sysctl` also in a commit that leaves the `vpp` between them alone. What leaves is judged by the plugins that ran before the commit: a new plugin never used it.

There is one more edge, from each plugin that needs the data plane to each FIB writer, as `stopOrderGraph` has it. It cannot count everywhere. Each FIB writer starts after `network-instance`, which depends on `static`, `ospf` and `isis`, and each of these needs the data plane. With all edges, a router that has a network instance and one of these protocols has a cycle. So:

| For | The edge to the FIB writer | The `StartAfter` of the FIB writer |
|---|---|---|
| Part 2 | Counts for the plugins of part 2 alone, `ldp` and `bgp-epe`. The routing protocols come after part 2 anyway | Counts |
| What leaves: which part, and the order inside | Counts for all | Does not count. The writer reads `network-instance` and `bgp-rib` when it starts, and needs neither to let go |

A script read the registrations on 2027-01-01 and built both graphs with every plugin in them. Neither has a cycle. `TestEveryRegistrationHasAnOrder` keeps it so.

**There is always a list.** Each part is ordered by a graph with no cycle, and each plugin is in one part. A leaving plugin always comes before the leaving ones that it depends on, because nothing in part 4 depends on part 1. One wish can stay open: a plugin of part 4 that stands on a kept one lets go after that one has changed. Nothing can order that. When the kept A uses the leaving B, and B stands on the kept C, then C comes before A, A before B, and B would have to come before C.

| Plugin of part 4, and who keeps it there | It stands on | What happens when that changes first |
|---|---|---|
| `firewall`, by `bgp`, `vrrp` or `network-instance` | `vpp` | When the commit takes VPP away, VPP stops first, and the rules go with it. Without a cure Ze then reports rules that wait for VPP ("What leaves after VPP has stopped") |
| `traffic`, by `l2tp-shaper` | `vpp` | The same, with limits that Ze reports as left behind |
| `fib-vpp`, by a protocol | `vpp`, `rib` | Nothing. Its apply only stores its settings, and it stops after the commit, when VPP has stopped today too |
| `bfd`, by `static` | `interface` | The interfaces apply by operations, before every section, as today. BFD ends its sessions only when the commit is accepted |
| `static`, `ospf` or `isis`, by `network-instance`, `routing-table` or `bgp-ls-export` | The FIB writer, `rib`, `interface` | They withdraw their routes through what the new config has. The writer that leaves comes after them |

No plugin of this table keeps rules in the firewall. The ones that do are `copp`, `ddos-local`, `anomaly-shape`, `policy-routes`, `ike`, `vrrp`, `flowspec-firewall`, `firewall-irr`, `firewall-wireguard` and `container`. Nothing depends on any of them, so they always leave in part 1. BGP has rules there too (`internal/component/gtsm`), and so has the kernel backend of the interfaces. Both act by operations, which keep their own place.

**Commits that were followed through the list:**

| The commit | The list |
|---|---|
| Removes `control-plane-protection`, moves the firewall to VPP | `copp`, `firewall`. When the commit turns VPP on: `copp`, `vpp`, `firewall` |
| Removes `vpp`, or sets `enabled false`, and moves the firewall to the kernel | `firewall`, then VPP stops |
| Removes `vpp` and the firewall | `firewall`, then VPP stops. On a router with BGP: VPP stops, then `firewall` |
| Moves the firewall, with `ddos-local` or `anomaly-shape` kept | `firewall`, then that plugin. Today the names put that plugin first |
| The same, and removes that plugin | That plugin, `firewall` |
| Removes `vpp`, and moves the routes to the kernel, with `static` | `rib`, `fib-kernel`, then VPP stops, `static`, `fib-vpp` |
| Removes the last plugin that needs `rib`, and `rib` | The FIB writer, `rib` |
| Removes `bfd`, and BFD from a static route | `static`, `bfd` |

#### How the coordinator places the parts

`placeZone3Nodes` has one group for the sections that do not route, and then one for each distance. Part 1 and part 2 are the first group, in the order of the list. Part 4 is one more group after the last one.

| What changes | Why |
|---|---|
| A participant says its part | This wins over its distance. Without it, a protocol that leaves applies at its distance |
| A commit without a routing protocol gets the same last group | Today such a commit applies every section before the operations that start something |
| A protocol that leaves waits no second, and `RoutingStaggerAllowance` does not count it | The second between two protocols gives the first one time to install its routes |

#### Exception: kept plugins that depend on a routing protocol

They stay in part 2, before it, as today. By the design of 2026-04-07 they would apply after it. By the order of 2026-12-13 the routing protocols come last, and the decision row of 2026-12-14 says that this holds for live commits. These are all of them:

| Plugins | Why they stay before |
|---|---|
| BGP filters: `bgp-filter-community`, `bgp-filter-irr`, `bgp-filter-family`, `bgp-filter-path-asn`, `bgp-filter-remove-private-as` | No session runs with the old filter (question 1) |
| On `bgp`: `bgp-role`, `bgp-rpki`, `bgp-rpki-decorator`, `bgp-gr`, `bgp-hostname`, `bgp-llnh`, `bgp-route-refresh`, `bgp-softver`, `bgp-watchdog`, `bgp-healthcheck`, `ddos-flowspec`, `redistribute-orchestrator`, and `as112` through the last one | None. This is unfinished (question 2) |
| On `isis` and `ospf`: `bgp-ls-export`. On `static`, `isis`, `ospf` and `bgp`: `network-instance`. On `static`: `routing-table` | None. This is unfinished (question 2) |

The FIB writers depend on the protocols too, through `network-instance`. They have to be first, because the protocols send them their routes. The other pairs that do not follow their dependencies are under "Known Limitations".

#### The undo

**How the undo waits.** There is one `rollback` event, as today. The bridge sends one `config-rollback` at a time, and emits the answer, which reaches the coordinator inside the same call, because an engine event runs in the goroutine of its emitter (`dispatchEngineEvent`). Today the coordinator only stores the answer there (`trySendRollbackAck`), and handles it when the whole `rollback` event has returned. It changes to handle the answer there, the restart included. So the bridge sends the next `config-rollback` only after that. `collectRollbackAcks` then only finds the plugins that did not answer. All of this stays under the one rollback deadline. The comment of `SubscribeConfigEvent` (`internal/component/config/transaction/gateway.go`) says that a handler "must not block on external I/O". It is not true of the bridge today, and this makes it untrue of the coordinator too, so phase 2 corrects it.

This is the undo of a commit that fails while it is applied. The way back of a commit that the hub rejects later begins with starts, before any list, and this spec does not change it ("Known Limitations").

**When the graph has a cycle after all.** It gives no order. A startup refuses a cycle in the registrations earlier, and `TestEveryRegistrationHasAnOrder` covers the edge to the FIB writer, so the case needs a defect of Ze.

| What runs | What Ze does |
|---|---|
| A commit or a reload of an operator | Refuses it before its checks. Nothing has changed, and the error names the plugins of the cycle |
| The return to an earlier config: after a rejected commit, or at the end of a confirm window (`ReloadOrigin`) | Goes on in the order of the names, and logs the cycle. Without the return, the router stays on a config that nobody accepted |

### A commit that turns VPP on

A commit adds `vpp`, moves the interfaces to it, and limits the traffic of an interface that Ze itself makes in VPP, such as the VLAN `uplink.100`. Read in the code, not run:

| Step | Today | With the list and no cure |
|---|---|---|
| Interface operations | They come first. VPP does not run, because Ze started the plugin `vpp` on the running config (`startsOnRunning`), and that has no `vpp`. The apply is accepted, and the interfaces wait for VPP (`applyConfig`, "owed") | The same |
| `traffic` | Its name comes before `vpp`. VPP is not connected, so `traffic` accepts, and waits | It comes after `vpp`. VPP is connected, and does not have `uplink.100` |
| `vpp` | It starts VPP, and answers when VPP is ready | It has done that already |
| Answer to the operator | Accepted. After the commit Ze makes the interfaces (`vppWaits`), and then `traffic` sets its limits | Refused, because `uplink.100` is not present in VPP |

So the list alone makes Ze refuse a commit that it accepts today. It does not happen with a port that VPP drives itself, because VPP has that port from its start. It does not happen in the firewall, which puts its rules on the interfaces that VPP has, and on a new one when it comes.

The cure keeps the answer of today. While the interfaces wait for VPP, the VPP backend of `traffic` takes a missing interface as still to come. The commit is then accepted as it is for a VPP that is not connected, and `traffic` sets its limits after the commit (`ReapplyBackend`). An interface that is missing while nothing waits still fails the commit.

**How the backend asks.** The backend imports the interface component already, and registers there to hear when the interfaces are back (`iface.FollowDataplaneRestored`, called in `internal/plugins/traffic/vpp/restored_linux.go`). The registration gives it a `RestoreFollower`, and this follower gains one question: do the interfaces wait for VPP. So only a plugin that hears the end of the wait can ask, and the interface component names no plugin. `interface` and `traffic` both run inside the daemon only (`RunsInProcessOnly`), so the question reaches the state that it is about.

| What exists | Used for the answer |
|---|---|
| The owed apply of the interfaces (`owedApply`, read by `applyIsOwed`) | Yes. The interface step of the same commit records it, and another plugin can read it safely. Its answer depends on why it is set, as the next table says |
| `vppWaits` | No. It belongs to the running engine of `interface`, and is true only when VPP connected while the commit was open |
| `MissingInterfaceError` | No. It fails a commit, and a start or a reapply leaves the interface out and says that it does not exist (`applyPresent`) |
| `ErrBackendNotReady` | Yes, as the answer of the backend. `traffic` already records the config, accepts, and warns. Today the error means that VPP is not connected. It gains this second case, with the name of the interface |

| Why an apply is owed | Do the interfaces wait for VPP |
|---|---|
| A start or a commit came when VPP was not connected (`applyConfig`) | Yes |
| VPP restarted, and Ze makes its interfaces again (`oweFullApply`) | Yes |
| A card that the config names appeared late, and Ze sets up what is on it (`oweLatePortApply`) | Yes, until that is done. `traffic` hears the end, as in the two cases above (`reconcileOnVPPConnected`). A card that has not appeared owes nothing, so the answer is no |
| The undo of a refused commit is not over (`refused`) | No |
| VPP refused the apply, and it stays owed | No. It gains a mark for this |

The backend asks first, and then lists the interfaces of VPP, because the wait can end between the two. When an interface is missing and the answer was yes, it says so before it changes anything in VPP. So all the limits of the config wait together, the ones on other interfaces included, as they do today.

**What the operator sees.** The warning that exists for limits that are not in VPP yet, `doctor-traffic-pending`, with the true reason. `raisePendingTraffic` says "because vpp is not connected" today. For an interface that is still to come, the log, `ze show warnings` and `ze show doctor` say:

```
the committed traffic control configuration is not in vpp, because Ze has not made interface uplink.100 in vpp yet. Ze applies it when the interfaces are in vpp. Until then, vpp keeps the limits that it has.
fix: ze show doctor
```

The command shows the fault when Ze cannot make the interface. When several interfaces are missing, the message names the first one by name. The registered description of the code gains the second reason too.

The warning goes when the limits are in VPP. When VPP refuses the interfaces after the commit, the wait is over as well: `traffic` sets the other limits, and the warning gives way to `doctor-traffic-interface-missing`, beside the one of the interfaces (`doctor-iface-vpp-restore`). That is so today.

### A commit that takes VPP away

A commit removes the `vpp` block, or keeps it and sets `enabled false`, and moves the interfaces, the firewall, IPsec and `traffic control` to the kernel. The list alone puts the stop of VPP in a wrong place in both cases:

| The commit | Where the list alone puts `vpp` | What goes wrong |
|---|---|---|
| Sets `enabled false` | Part 2, before what depends on it | The firewall, IPsec and `traffic` have to leave a VPP that is gone. And the undo fails: `ike` goes back to VPP before `vpp` has started it again, and `newVPPBackend` refuses that |
| Removes `vpp` | Part 4, after the routing protocols | A static route over a card of VPP applies while VPP still has the card. With `vpp lcp enabled`, which is the default, Linux then has a TAP device with the name of the interface. `static` takes the route over the TAP, and the TAP goes when VPP stops |

So VPP stops between the two: behind part 1 and part 2, and before the routing protocols. The cards are back in Linux before that step answers, when Ze runs VPP itself and when systemd does. `static` then finds the real card, as today.

The engine cannot give `vpp` that place by itself, because it reads no setting of a plugin. `vpp` says it, by the mechanism that it uses for a restart of VPP: `decomposeVPPOperations` answers one operation when VPP is enabled in the running config, and the new config has `enabled false` or no `vpp`. Today it answers none for either.

| Step | What happens |
|---|---|
| Apply | The interfaces leave VPP by their operations. The sections of part 1 and part 2 apply, and what was on VPP lets go of it. Then VPP stops and gives the cards back. Then the routing protocols apply, and then part 4 |
| Undo | Operations go back before every section, so VPP runs again first, and it is empty. Then the interfaces go back to it, and then the sections. What the interfaces owe to the plugins that have no undo is in "When such a commit fails" |

Three things give the operation that place:

1. It says that it modifies something. An operation that says it destroys something would run before the interfaces.
2. It declares a resource of its own, as `bgp` does with a neighbor, so `placeZone3Nodes` puts it behind the sections that do not route. Without a resource, the solver would take it for an address and put it before them.
3. It waits for the operations of the interfaces.

No routing protocol needs VPP to let go: what it had in VPP goes with VPP. Today VPP stops before them too, because every section that does not route comes before routing. The operation runs the same apply as the section of `vpp` does today (`cfgTx.Apply`), so what the stop itself does is unchanged.

`vrrp` applies after `vpp` today, because of its name. No other plugin of part 2 was found that does. With this spec it applies before VPP stops, and that changes nothing: its apply only keeps the new groups (`groupKeeper.applyCommit`, `internal/plugins/vrrp/groupkeeper.go`). Its worker builds them when Ze has accepted the commit, when VPP has stopped and the card is back.

A commit that removes the `vpp` block is accepted since 0755b01eae. Before it, `parseStartupSections` (`internal/component/vpp/startup_feature.go`) refused the empty section that Ze sends for a removed block, so only `enabled false` took VPP away.

Whether Ze sets up the card itself when it comes back is the work of `plan/release/fixes/spec-iface-apply-on-device-appear.md`. Today that waits for the next commit.

#### What leaves after VPP has stopped

A router runs BGP, and a commit removes `vpp` and the `firewall` block. BGP starts after the firewall, so the firewall is in part 4, and VPP has stopped before it applies. No rule is left: the rules went with VPP. But the VPP backend answers that VPP is not connected, as it does for a VPP that is still to start. Ze then keeps the removal for later, and warns with `doctor-firewall-pending` that it applies the firewall when VPP connects. No VPP comes, and by reading nothing takes the warning away until Ze restarts. Today the firewall applies before `vpp`, because of its name, and there is no warning.

`traffic`, kept in part 4 by `l2tp-shaper`, reports `doctor-traffic-left-behind` in the same way: limits that can still be in VPP, when VPP has stopped.

The cure is the same in both backends. When an apply asks for nothing to be left in VPP, and Ze itself has stopped VPP because the config has none, the apply succeeds: nothing is there. The `vpp` component says whether that is so. A VPP that is only not connected gets the answer of today, because it can still hold rules. So does an apply that still has rules or limits for VPP.

The settings that `setActiveVPPSettings` records do not say that Ze has stopped VPP. So `vpp` records it beside them:

| What `vpp` knows | What it says |
|---|---|
| `Install` applied settings with VPP disabled, the settings before had it enabled, and the stop of that VPP gave no error | Ze has stopped VPP. It says so until a manager starts VPP again, or `vppLifecycle.Stop` runs |
| The settings say disabled, and no such `Install` ran. When Ze starts with VPP disabled, a VPP of an earlier Ze can still run, because `vppStopFor` stops none at a start | Unknown |
| The settings are nil: `vppLifecycle.Stop` has run, or nothing has started | Unknown |

"Unknown" gets the answer of today.

#### When such a commit fails

A router keeps BGP. A commit removes `vpp` and the `firewall` block, moves the interfaces to the kernel, and changes `ospf`, which fails. The firewall is in part 4 and has not applied, so the SDK runs no undo of it. But its rules went with VPP, and the undo starts an empty VPP. The same holds for the limits of `traffic`, when `l2tp-shaper` keeps it in part 4.

A plugin that puts something on the interfaces of VPP follows the interface component (`FollowDataplaneRestored`): it applies again when that one tells it that the interfaces are there. By reading, the undo goes like this:

| Step | What happens | Without a cure |
|---|---|---|
| 1 | VPP runs again. The config in force of the interface component is still the refused one, on the kernel (`applyPendingConfig` stored it). So the component makes no interface (`reconcileOnVPPEvent`), and tells its followers all the same (`settleVPPReconnect`) | This signal is too early. VPP has its cards, and none of the interfaces that Ze makes |
| 2 | The interface component goes back to VPP (`switchBack`), watches it, and makes its interfaces there | It compares the earlier config with itself. So a tunnel or a WireGuard interface counts as there, and is not made. A later step of the same apply does not find it, and the undo fails. Nothing starts the monitor of the backend that it loads, because step 1 used up the connect event |
| 3 | It tells its followers, now that the interfaces are there | It tells nobody. At the end of the commit it does, but only when links wait for the firewall (`hasWaitingLinks`). So with no firewall on VPP, a limit on `uplink.100` stays away until a later commit |
| 4 | Each follower gives VPP the running config again (for the firewall and `traffic`: `ReapplyBackend`) | |

Today the interfaces go back before VPP runs. Their apply is then owed, and when VPP comes it makes everything and tells the followers. The new order takes that away, so this spec has to give it back.

**The cure is in `switchBack`:**

1. When VPP has started again since the commit applied, `switchBack` applies the earlier config as at a start, where nothing is there yet. Ze does the same after any restart of VPP (`oweFullApply`). The component counts the restarts already (`dataplaneEpoch`), but not while its config is on the kernel. It now counts those too, and the undo compares the count with the one from when the commit applied.
2. When it went back to VPP, it tells the followers after that apply, also when VPP refused an interface, as after any restart. While the apply is owed it tells nobody, because the end of an owed apply does. The early signal of step 1 does not count as this one.
3. **Done in 3421b10ce0.** Ze watches the interfaces of the backend that it goes back to. `backendFor` loads a backend for a commit and for its undo through `takeBackend` (`internal/component/iface/backend_switch.go`). That one ends the monitor of the old backend before the switch, and starts the monitor of the active one after it (`watchLinksOf`). When VPP does not answer yet, the connect event starts the monitor, as after any restart. Any other failure gives `doctor-iface-monitor` and does not fail the commit.

**The third point also cured a fault of an accepted commit.** Before it, only a start of Ze and a new connection to VPP started the monitor. So after a commit that moved the interfaces between the kernel and VPP, Ze heard no link that went up or down, until VPP connected again or Ze restarted. Under the new order VPP connects before the undo of the interfaces, so without this point the undo would leave Ze deaf too.

| Question | Answer |
|---|---|
| Why there | Each return to the backend before goes through it: the undo of an interface step that was accepted, and the way back of one that failed (`leaveBackend`). `OnConfigComplete` comes later, and would need a mark that says what happened |
| Can it tell them twice | Yes, and it does no harm. A follower keeps one request at most, and each run gives VPP the whole running config |
| Does it wait for a follower under `operationMu` | No. It leaves a message that does not block (`nonBlockingNotify`), and each follower works on its own worker |
| What does the firewall or `traffic` do while it still has the refused config | Nothing: its reapply compares the backend. Its own undo comes after the interfaces, and brings its config back |

**What each follower needs:**

| Follower | What the early signal does | What the second one does |
|---|---|---|
| The firewall | Its rules go on the interfaces that VPP has | They go on all |
| `traffic` | It leaves `uplink.100` out, and warns with `doctor-traffic-interface-missing` | It sets the limit, and the warning goes |
| `fib-vpp` | It opens its writer and sends every route again. A route over an interface that is not there is lost | It does the same again (`restartWithMode`), and the interface is there |
| `static`, for the routes of a routing table of their own. The others go through `fib-vpp` | Nothing, when it had applied the refused config: its undo comes after the interfaces. Otherwise it skips a route over an interface that is not there | It tries each route again, the skipped ones too (`reinstallAfterVPPRestart`) |
| `ike` | Nothing. It applied before VPP stopped, so it has nothing on VPP then. Its undo opens VPP after the interfaces | Nothing, and it could not cure it: `onDataplaneRestored` does nothing at a second signal of the same connection. So `ike` needs its place before the stop of VPP |
| `vrrp` on VPP | Nothing that lasts. It keeps the groups of the config that Ze accepted last. One whose interface is not there fails | It applies its groups again (`reapplyAfterRestore`). Without it, its worker does when the undo has ended, and repeats |
| PPPoE access | It fails on the interface that is not there, and tries again by itself after a wait that grows (`runLifecycleWorker`) | Nothing more |

The answer of the commit does not wait for the followers. So rules and limits can come back after the operator has the answer. When VPP refuses them, Ze warns with `doctor-firewall-reapply` or `doctor-traffic-reapply`, as today. AC-16 tests both.

## Data Flow

### Entry Point
- Each path that reaches `reloadConfig`: a commit from any client, SIGHUP, `request reload`, and the end of a confirm window

### Transformation Path
1. `reloadConfig` starts the new plugins and collects the affected ones. It asks which plugins the commit stops, and the order function makes the list
2. The coordinator verifies, applies operations and management, and then the sections forwards through the list, with the routing protocols as part 3. When the commit takes VPP away, VPP stops right before part 3
3. After a failure: the operations are undone, and `config-rollback` goes backwards through the list, one plugin at a time. A broken plugin restarts before the next one goes back
4. After an accepted commit Ze stops the plugins of part 1 and then those of part 4, in the order in which they applied

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | `config-apply`, `config-rollback`: the same messages in another order | No |

### Changed-Wire Census

No wire changes. `SendConfigApply` and `SendConfigRollback` keep their fields, and only the order of the calls moves.

### Integration Points
- `buildTxInputsWithDeferred` (`internal/component/plugin/server/reload_tx.go`) - builds the participant list of every transaction
- `collectReloadStopProcesses` (`internal/component/plugin/server/reload_dataplane_writer.go`) - says which plugins leave. Today `reloadConfig` asks it before the new plugins start, and after the transaction. For the list it asks once more, when they have started

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The solver keeps the order in which it gets the section nodes of plugins that do not route | `kahnSort` takes the nodes that are ready in the order they come, these nodes have no edge, and `placeZone3Nodes` walks the sorted list, with a routing protocol in the commit or without | `TestSectionAppliesKeepTheOrderTheyAreGiven`, both cases | unvalidated |
| A-2 | Nothing else reads `tierFn` | A search of `internal/` found `collectRollbackAcks` and its tests | The package test | unvalidated |
| A-3 | The plugins that leave are the same when the list is made and after the transaction | `collectReloadStopProcesses` gets the same inputs, and the new plugins have started both times | `TestStopFollowsTheOrderOfTheApplies` | unvalidated |
| A-4 | No plugin needs the `StartAfter` of a FIB writer when the writer leaves | The registrations of `fib-kernel` and `fib-vpp` say that the writer reads `network-instance` and `bgp-rib` as it starts. What the writers do at their stop was read for `fib-vpp` alone | AC-9 and AC-11, with both writers | unvalidated |
| R-1 | A pair of plugins worked only because of its names | A reload suite turns red | The pair lacks an edge in its registration. Add the edge | open |
| R-2 | The process of a participant is gone when the undo runs | The answer names the plugin as broken, as today | Its place in the list stays, so the others keep their order | open |
| R-3 | A kept plugin has rules in the firewall that the new backend refuses, and takes them out in the same commit that moves the firewall. It is in part 2, so it comes after the firewall. Today the names put `ddos-local` and `anomaly-shape` before it, so Ze accepts such a commit today | It happens. VPP refuses every rule of both: they count what they drop, and `verifyAction` refuses `counter`. The commit is refused, and the error names the table. A container network is no such case. Its bridge is still there when the interfaces move to VPP, and the VPP backend of the interfaces refuses such a bridge (`CreateOwnedBridge`). So the interface step fails before any section applies, today too. And `firewall backend vpp` beside `interface backend kernel` is refused before any apply (`evaluateSecondarySelectors` in the config component) | The operator makes two commits: the rules, then the move. Both plugins have rules only while an attack or an anomaly runs. When such a plugin leaves, it is in part 1, and the commit works. A return to an earlier config can be such a commit too, and nobody can split it. That departs from the decision of 2027-01-01 on a commit that fails. Thomas is shown it under "Documents departed from", and "Known Limitations" has the details | open |
| R-4 | A plugin leaves first, and a kept one still uses it without naming it in its registration | A kept plugin logs a loss while the commit applies | The pair lacks an edge. Add `StartAfter`. `bfd` was read for this, because OSPF and BGP use it and do not name it: it ends its sessions only when the commit is accepted (`committedConfig`) | open |
| R-5 | A commit takes VPP away. With `enabled false`, part 2 would stop VPP before `firewall`, `ike` and `traffic` let go, and would start it after they go back. When the block goes, part 4 would stop it after `static` has taken a route over its TAP | The undo of `ike` fails, because VPP does not run. A static route over a card of VPP is lost | VPP stops by one operation in both cases ("A commit that takes VPP away"), AC-3, AC-13 and AC-14 | open |
| R-6 | A restart takes time from the one rollback deadline, and the plugins that go back after it get less | The `Rollback:` lines name plugins that did not answer in time | The deadline is three times the apply budget, and 90 seconds without one. A plugin past it is restarted, as today | open |
| R-7 | The list makes Ze refuse a commit that turns VPP on and limits the traffic of an interface that Ze makes there | `traffic` names an interface that is not present in VPP | The cure in "A commit that turns VPP on", and AC-12 | open |
| R-8 | A kept or new plugin takes something that a leaving plugin of part 4 still holds, such as a port. What a plugin of part 1 holds is free by then. Today the names decide. No real pair was found, and not every plugin was searched | The commit is refused, and the error names the address that is in use | The operator makes two commits: the removal, then the new address | open |
| R-9 | The firewall or `traffic` leaves after VPP has stopped, and Ze warns about rules or limits that no VPP holds | `doctor-firewall-pending` or `doctor-traffic-left-behind` after a commit that removes `vpp` | The cure in "What leaves after VPP has stopped", AC-3. Nil settings and a start with VPP disabled count as unknown | open |
| R-10 | `vrrp` applies before VPP stops, and not after it as today. So it meets the TAP of its interface, or no device, and nothing but a later commit makes its group again on the card | A group that is configured is not in `show vrrp` after a commit that takes VPP away. `ze doctor` shows `doctor-vrrp-group-waiting` | Cured by spec-vrrp-follows-a-commit: VRRP builds its groups when the commit has ended. `TestVRRPFollowsTheCardBackToLinux` (`internal/le/test/deployment`) proves it on a real VPP, with the order of today ("Known Limitations") | closed |
| R-11 | A commit that takes VPP away fails, and the undo starts VPP before the interfaces go back to it. The followers of the interfaces are told too early, and then not again. A tunnel or a WireGuard interface is not made, and the undo fails. Nothing watches the interfaces of VPP any more | `doctor-traffic-interface-missing` names an interface that exists. A link of VPP goes down and no event comes. Or the `Rollback:` lines name `interface` | The cure in "When such a commit fails", and AC-16 | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `reloadConfig` with two plugins, one a dependency of the other | → | the order function, the coordinator and the bridge | `TestReloadAppliesDependencyFirstAndUndoesItLast` |
| A commit that removes `control-plane-protection` and moves the firewall to VPP, in a running Ze | → | the order function and the groups of the solver | `test/plugin/commit-moves-firewall-and-removes-copp.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A commit changes the sections of `sysctl`, `vpp` and `firewall`, and VPP does not have to restart. Then the same with `vpp` unchanged | They get `config-apply` in that order, which is not the one of their names. In the second case `sysctl` still comes before `firewall` | Plugins with no dependency between them keep the order of their names, because nothing else orders them |
| AC-2 | Commit A removes `control-plane-protection`, and moves the interfaces and the firewall from the kernel to VPP. It does so with `copp` started by its block, and again with `copp` written under `bus { endpoint }` | `copp` applies before `firewall`. The commit is accepted, and the operator's firewall is in VPP. Neither the kernel nor VPP has a table of `copp` | The tables of the operator, because the new config has them |
| AC-3 | Commit B removes `vpp`, and moves the interfaces and the firewall to the kernel. Commit C does the same and removes the firewall, on a router without BGP and on one with BGP | In commit B, and in commit C without BGP, `firewall` applies while VPP runs, and then VPP stops. In commit C with BGP, VPP stops, and then `firewall` applies. Each commit is accepted, and none leaves `doctor-firewall-pending` | In commit B the firewall and its tables in the kernel, because the new config has them |
| AC-4 | Commit A also changes `ospf`, and the apply of `ospf` fails | `config-rollback` reaches `firewall`, and reaches `copp` only when `firewall` has answered. The kernel then has the tables of both from before the commit | Tables that the commit did not touch |
| AC-5 | The same, and the undo of `firewall` and of `copp` both answer that they are broken. Then the same with a broken plugin that the commit had started | `firewall` restarts before `copp` gets its `config-rollback`. Then `copp` restarts. The tables of both are those from before the commit. A plugin that the commit started restarts in its place, and stops when the rollback is over, as today | None: both restart with the config that this transaction starts from |
| AC-7 | A plugin runs under another process name than its registration | It has the same place in the list, for the apply and for the undo | None: the name of a process is no reason for another place |
| AC-8 | A commit changes the BGP community filter, and a neighbor that uses it | The filter applies before the neighbor changes | The sessions of the other neighbors, because the commit did not change them |
| AC-9 | A commit changes `ospf`, and the new config chooses another FIB writer. The router has a network instance, and the two writers are `fib-kernel` and `fib-vpp`, in both directions | The new writer applies before `ospf`, and the one that leaves after it. When the commit removes `vpp` too, VPP stops between the new writer and `ospf` | The routes of `ospf`, in the new writer |
| AC-10 | A commit removes `ospf`, which no kept plugin depends on, and changes `static` and `isis`. Then the same with a kept `bgp ls-export` | `ospf` applies first, with no second of its own. `static` and `isis` follow by distance, one second apart. In the second case `ospf` is the last one | The routes of `static` and `isis`, because both are kept |
| AC-11 | A router with a network instance and static routes has no other routing protocol. A commit removes both | The commit is accepted. Ze stops `network-instance`, `static` and the FIB writer, in that order | The routes that the kernel makes for the addresses of the interfaces, because no FIB writer made them |
| AC-12 | The commit of "A commit that turns VPP on", with a limit on `uplink.100`. Then the same with a limit on an interface that the config does not have. Then, when no interface waits for VPP, a commit with a limit on an interface that VPP does not have | The first is accepted, and VPP has the limit on `uplink.100` when Ze has made the interface. `doctor-traffic-pending` names `uplink.100` until the limit is in VPP, and goes then. The second is accepted as today, and when the other interfaces are there, `doctor-traffic-interface-missing` takes the place of that warning. The third is refused, and the error names the interface | In the third commit the limits from before, because it was refused. None in the others: VPP did not run before |
| AC-13 | The firewall, IPsec and `traffic control` are on VPP, with a limit on `uplink`, a card of VPP. A commit sets `vpp enabled false`, moves the three and the interfaces to the kernel, deletes the limit on `uplink`, and sets one on the bridge `office`, which it makes in Linux. Then the same with a change of `ospf` that fails | In the first, the three let go while VPP runs, and VPP stops before `ospf` applies. The commit is accepted, Linux has the limit on `office`, and Ze reports no `doctor-traffic-left-behind`. In the second, VPP runs again before the three go back to it, and each has in VPP what it had before | In the first, the plugin `vpp`, because its block stays. A limit that stays on a card of VPP is under "Known Limitations" |
| AC-14 | VPP drives the card of `uplink`, with `vpp lcp enabled`. A commit removes `vpp`, moves the interfaces to the kernel, and adds a static route with `uplink` as its next hop | VPP stops before `static` applies. The commit is accepted, and no `doctor-static-route-skipped` names the route. When the card of `uplink` is up, Linux has the route over it, with no other commit | None: nothing that VPP held stays |
| AC-15 | The dependencies form a cycle. An operator commits. Then Ze returns to an earlier config | The commit is refused before its checks, and the error names the plugins of the cycle. The return runs | After the refused commit, everything from before it |
| AC-16 | Three commits on a router with BGP. Each removes `vpp`, moves the interfaces to the kernel, and changes `ospf`, whose apply fails. Ze makes the VLAN `uplink.100` and a WireGuard interface in VPP. (1) The commit also removes the firewall, which is on VPP. (2) No firewall is on VPP. The commit also removes `traffic control`, which limits `uplink.100`, and `l2tp-shaper` is kept. (3) The same as (2), with a firewall on VPP that the commit moves to the kernel | Each commit is refused. VPP runs again, and has `uplink.100` and the WireGuard interface. With no other commit, VPP then has the rules of the firewall in (1) and (3), and the limit on `uplink.100` in (2) and (3). They can come after the answer of the commit. No `doctor-traffic-interface-missing` stays. Ze hears when a link of VPP goes down, and the next commit that adds an address to `uplink.100` is accepted. The same two hold after an accepted commit that moves the interfaces from the kernel to VPP | The tables and limits from before the commit, because it was refused |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestReloadAppliesDependencyFirstAndUndoesItLast` (`internal/component/plugin/server`) | AC-1, AC-4, AC-7 through a real reload with recording plugins | |
| `TestRemovedPluginsApplyFirstOrLast` (`internal/component/plugin/server`) | The order of AC-2, AC-3, AC-9, AC-10 and AC-11 as cases, a removed `bfd` with a kept static route, and a `firewall` block that goes while `copp` is kept: the firewall is in part 2 | |
| `TestStopFollowsTheOrderOfTheApplies` (`internal/component/plugin/server`) | AC-3, AC-11 and A-3: Ze stops part 1 and then part 4, in the order in which they applied. AC-11 is red today, because the three form a cycle | |
| `TestEveryRegistrationHasAnOrder` (`internal/component/plugin/all`) | Both graphs of "The graph", with every registration in them, have no cycle | |
| `TestLeavingProtocolWaitsNoSecond` (`internal/component/config/transaction`) | AC-10: the stagger and its allowance, and a commit without another routing protocol | |
| `TestBGPFilterAppliesBeforeItsNeighbor` (`internal/component/plugin/server`) | AC-8 | |
| `TestVPPStopsBetweenWhatIsOnItAndRouting` (`internal/component/plugin/all`) | AC-3, AC-13 and AC-14, with `ike`, the firewall, `traffic` and `static`: the trace of the apply and of the undo, for `enabled false` and for a removed block | |
| `TestTakingVPPAwayIsOneOperation` (`internal/component/vpp`) | AC-13 and AC-14: the same operation for `enabled false` and for a removed block, none when VPP was not enabled before, and its place with and without a routing protocol in the commit | |
| `TestEmptyApplySucceedsWhenZeStoppedVPP` (`internal/plugins/firewall/vpp` and `internal/plugins/traffic/vpp`) | AC-3 and R-9: an apply of nothing succeeds when Ze has stopped VPP. It answers as today for a VPP that is only not connected, and when rules or limits are left | |
| `TestOnlyAStopByACommitSaysThatVPPIsStopped` (`internal/component/vpp`) | R-9: each row of the table in "What leaves after VPP has stopped" as a case: nil settings, a start with VPP disabled, a commit that stops VPP, and a VPP that starts again after it | |
| `TestWhatHasNotAppliedComesBackWithVPP` (`internal/component/plugin/all`) | AC-16, the three cases, with the real engine of `interface` and the real VPP backends over the VPP of `internal/test/vppstub`. A fake engine that signals after the interfaces would stay green without the cure. The test reads what VPP has: the interfaces, the rules, the limit. It waits for that state, and not for a time. It is shown red three times: without the call that tells the followers, with the earlier config compared with itself, and without the monitor | |
| `TestBackendOfACommitIsWatched` (`internal/component/iface`) | AC-16: the monitor runs after an accepted change of the backend in each direction, after its undo, and after `leaveBackend`. A backend that is not ready does not fail the commit | It is there since 3421b10ce0, and drives `backendFor`: a switch, one that fails, a backend that is not ready, and a monitor that does not start. The undo and `leaveBackend` have no case of their own yet |
| `TestReturnToVPPTellsTheFollowers` (`internal/component/iface`) | R-11: `switchBack` after a restart of VPP and without one, from an undo and from `leaveBackend`. Every interface is there when a follower runs. An apply that is owed tells at its end only, and a return to the kernel tells nobody | |
| `TestCycleRefusesACommitAndNotAReturn` (`internal/component/plugin/server`) | AC-15 | |
| `TestInterfacesSayWhetherTheyWaitForVPP` (`internal/component/iface`) | AC-12: each row of the table of reasons as a case, and a VPP that connects while the commit is open | |
| `TestMissingInterfaceIsStillToComeWhileTheInterfacesWait` (`internal/plugins/traffic/vpp`) | AC-12: the answer of the backend with and without the wait, and no change in VPP. `TestApplyNamesAMissingInterface` stays as it is | |
| `TestLimitWaitsForAnInterfaceThatIsStillToCome` (`internal/component/traffic`) | AC-12, the three cases: the answer of the commit, the text of the warning, and its end | |
| `TestSectionAppliesKeepTheOrderTheyAreGiven` (`internal/component/config/transaction`) | A-1 | |
| `TestBrokenPluginRestartsBeforeTheNextOneGoesBack` (`internal/component/plugin/server`) | AC-5, through a real reload: the trace of undo and restart, and the plugin that the commit started (`autoStopPluginNames`). Red today, because every undo comes first | |

`TestOrchestratorRollbackReverseTier` replaces `tierFn` to state the order. It changes to give a list in the same order to the coordinator, and keeps its assertion, with the approval of `ze-test-judge`.

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `commit-moves-firewall-and-removes-copp` | `test/plugin/commit-moves-firewall-and-removes-copp.ci` | AC-2. It needs a VPP, so it runs where the other tests with VPP run | |

## Subsystems changed
- `internal/component/plugin/server` - the order function, its list for the transaction and for the stop, and `config-rollback` sent to one plugin at a time
- `internal/component/config/transaction` - applies forwards through the list it is given, with a last group for part 4; undoes backwards, and restarts a broken plugin before the next one goes back
- `internal/component/iface` - answers whether the interfaces wait for VPP. After an undo that goes back to VPP, makes every interface again when VPP has started again, and tells its followers. A commit that changes the backend, and its undo, start the monitor of the backend that they load
- `internal/component/traffic` - the warning for limits that are not in VPP yet says why
- `internal/plugins/traffic/vpp` - asks that question before it refuses a missing interface, and has nothing to take out of a VPP that Ze has stopped
- `internal/plugins/firewall/vpp` - has nothing to take out of a VPP that Ze has stopped
- `internal/component/vpp` - says by an operation that a commit takes VPP away, and answers whether Ze has stopped VPP

### Integration Checklist
- [ ] YANG, CLI grammar, doctor check, metrics: N-A, no config word, command, dependency or state is added

### Documentation Update Checklist
- [ ] `docs/architecture/config/transaction-protocol.md`, in the commit that changes the order: the sentences of the `departs` rows (sections 1 and 2). In "Apply order" of section 3: the three kinds of edge, the four parts of the list, the exceptions with the dates of both decisions, and "The code does not do this yet", which becomes what "Known Limitations" says here. In "Decomposition ownership" of section 15, the sentence that the code orders by name. The decision rows of 2026-04-07 and 2027-01-01 change only as Thomas answers
- [ ] `docs/architecture/config/apply-ordering.md`, "The decisions": "The code does not do this yet", and the last group of `placeZone3Nodes`
- [ ] `docs/architecture/traffic/fw-7-traffic-vpp.md`, "Recording config on a missing connection" and "An interface that cannot be served": a limit on an interface that is still to come (R-7). In "Leaving the backend": a VPP that Ze has stopped has nothing left behind (R-9)
- [ ] `docs/architecture/firewall/README.md`, "Backend abstraction, concurrency, and deadlines": the same for `ErrBackendNotReady` (R-9)
- [ ] `docs/guide/traffic-control.md` ("VPP Backend: Operational Notes", "Failure Modes") and `docs/guide/vpp.md` (the table of doctor codes): the second reason of `doctor-traffic-pending`
- [ ] `docs/architecture/iface/management.md`, "A config apply places the interfaces around the creation of the devices": what `switchBack` does when VPP has started again, and that it tells the followers (R-11). The comments of `switchBack`, `notifyDataplaneRestored` and `FollowDataplaneRestored` say when followers are told
- [ ] `docs/features/interfaces.md`, "VPP (opt-in, via GoVPP)": the followers apply again after such an undo too (R-11)
- [ ] `docs/architecture/plugin/plugin-system.md`, "Dependencies": the order of a stop, and where the edge to the FIB writer counts
- [ ] `docs/architecture/vpp-direct-start.md`: when VPP stops in a commit that takes it away. The comment of `decomposeVPPOperations` says that a removal stays unchanged
- [ ] `./le spec citation anchors spec <path>` at the start of the phase

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | none: no capability is added | nothing known |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/traffic-control.md` and `docs/guide/vpp.md` | Both say that `doctor-traffic-pending` means a VPP that is not connected |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | not searched yet: phase 2 searches them for `doctor-traffic-pending` | nothing known |
| Comparison (`docs/comparison.md`, `website/compare/`) | none: a correction | nothing known |
| Wiki, updated by the wiki sync | follows `docs/` | nothing known |

## Design presentation

### What changes

This builds the apply order of the design of 2026-04-07, with the order of 2026-12-13 inside it. A commit has one list of plugins, in four parts:

1. What the commit removes and nothing else needs. It lets go first.
2. What is kept or new, each plugin after the ones it builds on.
3. The routing protocols, by distance, as today.
4. What the commit removes and something kept was using. It goes last.

VPP has a place of its own when a commit takes it away: between 2 and 3.

When the commit fails, Ze walks the list backwards, one plugin at a time. A plugin that cannot go back restarts before the next one goes back.

Plugins that do not depend on each other could apply at the same time. That is not built here ("Known Limitations").

### Before and after

1. **The firewall goes to VPP, and the control-plane protection goes away.** VPP refuses that protection, so an operator has to do both in one commit:

```
delete control-plane-protection
set interface backend vpp
set firewall backend vpp
```

   The commit also changes `ospf`, and `ospf` fails:

```
before   apply: copp > firewall > ospf fails     undo: no fixed order. When copp is first, its rules go to VPP, which refuses them
after    apply: copp > firewall > ospf fails     undo: firewall > copp. The firewall is on the kernel again, and copp puts its rules back there
```

   The apply does not change. Today it is right because "copp" comes before "firewall" in the alphabet.

2. **The firewall leaves VPP, and VPP goes away.** The commit also changes `ospf`:

```
delete vpp
set interface backend kernel
set firewall backend kernel
```

```
before   apply: firewall > VPP stops > ospf      undo: no fixed order between VPP and the firewall
after    apply: firewall > VPP stops > ospf      undo: VPP runs again > ospf > firewall
```

   The apply does not change. Today it is right because "firewall" comes before "vpp" in the alphabet. The firewall takes its rules out while VPP runs. Then VPP stops, and the network cards that it had are back in Linux before a routing protocol looks for them. It is the same when the commit says `set vpp enabled false` in place of `delete vpp`.

3. **A commit turns VPP on and moves the firewall to it.** Before: `firewall` applies before `vpp`, so Ze accepts the commit before VPP has the rules. After: VPP runs first, and the answer to the operator says whether it took them.

How the pieces fit:

```
registrations + which plugins the commit stops
        |
   server: one list
        |
        |   1. leave first    2. kept or new             3. routing               4. leave last
        |   copp           >  sysctl > vpp > firewall >  static > ospf > bgp   >  fib-kernel
        |
   coordinator   apply   >>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>>
                 undo    <<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<<  a restart before the next undo
   server        stop, after an accepted commit:  part 1, then part 4
```

### Alternatives set aside
- All that leaves goes last. Then the firewall moves to VPP while `copp` still has its rules, and VPP refuses the commit that Ze accepts today.
- All that leaves goes first. Then a FIB writer leaves before the protocols whose routes it holds.
- Dependencies first for the plugins that leave too, as the words of the decision row say. Then a FIB writer leaves before the protocols that leave with it have taken their routes back.
- VPP stops last, as the other plugins that something kept was using. Then a static route over a card of VPP applies to the TAP that Linux has in its place, and is lost when VPP stops.
- Resources that one plugin produces and another consumes: they repeat in a second place what `Dependencies` says.
- A stage number for each plugin: a central list that each new plugin has to fit into.
- The edge to the FIB writer in every part, as the stop has it today. A router with a network instance and `static`, `ospf` or `isis` then has a cycle, and no order.
- Restarts after the last undo, dependencies first. The design restarts a broken plugin before the plugins it depends on go back.

### Documents departed from

There are seven. Three are from decisions of Thomas, two from sentences of the traffic control page, and two from sentences of the transaction page.

**The first is from the decision of 2026-04-07**, his design of the order:

- The BGP filters, and the other plugins that use a routing protocol, are questions 1 and 2 below (settled as exceptions by Thomas on 2027-01-02, `plan/records/ruling-apply-order-routing-exceptions.md`).
- Where a plugin goes that the commit removes is the main session's reading of his design, and not his words. His design builds in the order of the dependencies and undoes in the reverse order. A removal is an undo, so the plugin lets go before what it stands on. When something kept was using the plugin, that one has to let go first, so the plugin goes last. In example 1 the control-plane protection goes first. The plugin that writes the routes goes last: OSPF takes its routes out of it before. VPP is a case of its own, in example 2: it stops after what the commit moves away from it, and before the routing protocols, because they need its network cards back in Linux.

**The second is from the decision of 2027-01-01**, that a commit that fails leaves everything as it was. His design of the order causes it. It begins with a commit that Ze accepts today and then refuses. A router blocks an attack, and one commit ends the blocking and moves the firewall to VPP:

```
set ddos local response-level alert
set interface backend vpp
set firewall backend vpp
```

Today the DDoS protection takes its rule out first, because "ddos-local" comes before "firewall" in the alphabet. By the design, the firewall moves first, because the protection is built on it. VPP cannot hold that rule, so Ze refuses the commit, names the rule, and changes nothing. The operator commits the first line alone, and then the other two. It is the same for a rule of `anomaly shape`. Without an active rule, and when the whole block is deleted, one commit is enough. So far nothing departs: the refused commit changed nothing.

But Ze itself can have to make that change, when it goes back to an earlier config. Then nobody can make two commits. The firewall of a router is on VPP, and the protection only watches. An operator changes both:

```
set ddos local response-level enforce
set interface backend kernel
set firewall backend kernel
```

An attack runs, and the protection puts its rule into the kernel. Now Ze has to go back. The firewall moves to VPP first, the rule is still there, and VPP refuses it. There are two ways to get there:

| The operator ends the three lines with | Why Ze goes back | Today | After this spec |
|---|---|---|---|
| `commit confirmed 600`, and does not accept | The 600 seconds are over | The earlier config is back | The new config stays, whole, and Ze reports `doctor-commit-window-stuck`. Ze tries the return eight times, over about two minutes. Each try moves the interfaces to VPP, then the firewall refuses, and the interfaces move back to the kernel. So each try disturbs the traffic of the router. After the eighth, somebody has to type `commit abort`, and it works only when the rule is gone |
| `commit` | Every plugin has accepted the commit, and then Ze rejects it, for example because it cannot store the config | The earlier config is back | The answer says that the return is not complete. The interfaces are on VPP again, and the firewall and the protection are still those of the rejected commit. So the rules of the firewall are in the kernel, and VPP forwards without them. Ze does not try again by itself: somebody has to commit or reload again, and the return works only when the rule is gone |

So the end of the attack alone is not enough. The rule has to be gone, and somebody has to act, except when one of the eight tries comes after the rule has gone. A restart of Ze ends both too. This was read in the code, and not run.

It is rare. One commit has to change the protection and move the firewall off VPP, a rule has to be active at the moment of the return, and there has to be a return. For the second way, the rule has to come in the seconds between the apply and the rejection, and the rejection needs a fault of its own, such as a full disk.

No cheap cure was found:

- A check cannot help. It can refuse the commit of an operator, but a return that is refused leaves the same router.
- The protection before the firewall, as the names have it today, breaks the other direction: a commit that starts the blocking and leaves VPP would put the new rule into VPP. The protection would have to apply twice, to let go before the firewall and to build after it.
- An operation that takes the rule out first comes close. But operations go back before every section, so its undo would put the rule into VPP, which refuses it.
- A firewall that leaves out what VPP refuses would accept rules that do not act.

So it needs a plugin that applies in two steps, and one undo order for operations and sections. That is a design of its own, and no spec owns it ("Known Limitations").

**The third and the fourth** are from no decision of Thomas. They are two sentences of the traffic control page, and each gains one case.

**The fifth and the sixth** are sentences that stood on the page of 2026-04-07 too, beside the order that it gives. The decision row of that date settles them. They are about a plugin that waits for an event of another one, such as an interface that appears. Read alone they deny the order, so they change.

**The seventh** is from the decision of 2027-01-02 ("A commit succeeds only when its work is done"): R-7 preserves today's pre-existing `ErrBackendNotReady` wait for `traffic` while `interface` waits for VPP startup. When a commit turns VPP on and configures limits on an interface such as `uplink.100` that `interface` has not made in VPP yet, `traffic` accepts the commit and raises `doctor-traffic-pending` until the interface appears, rather than refusing the commit. That pre-existing wait is already recorded as open in `plan/records/ruling-a-commit-succeeds-only-when-its-work-is-done.md`.

| Page and section | Before | After |
|---|---|---|
| `docs/architecture/config/transaction-protocol.md`, Design decisions, 2026-04-07 | "A plugin starts to apply only after the plugins it depends on have finished", without exception | The same, with four exceptions. (1) BGP filters apply before BGP. (2) The other kept plugins that depend on a routing protocol apply before it until somebody moves them. (3) A plugin that the commit removes lets go before the plugins it depends on, as in an undo. It goes first, and last when a kept plugin was using it. (4) When the commit takes VPP away, VPP stops after what moves away from it, and before the routing protocols |
| The same page, Design decisions, 2027-01-01 | "A commit or a reload that fails leaves everything as it was", without exception | The same, with one exception. A return that moves the firewall back to VPP fails while the DDoS protection or `anomaly shape` has a rule that VPP refuses. At the end of a confirm window the new config then stays whole. After a late rejection a part of it stays |
| The same page, Design decisions, 2027-01-02 ("A commit succeeds only when its work is done") | A commit succeeds only when its work is done; if one part cannot be done yet, the whole commit is refused | Preserves today's pre-existing `ErrBackendNotReady` wait (already recorded as open in `plan/records/ruling-a-commit-succeeds-only-when-its-work-is-done.md`): when a commit turns VPP on and `interface` waits for VPP startup, `traffic` accepts a limit on a pending VPP interface such as `uplink.100` and warns with `doctor-traffic-pending` until the interface appears |
| `docs/architecture/config/transaction-protocol.md`, 1. Design Principles | "The engine does not manage per-plugin dependency graphs at runtime." | The engine applies and undoes sections in the order of the dependencies. It does not wait for an event on behalf of a plugin |
| The same page, Phase 2: Apply | The engine "does not track inter-plugin dependencies during apply" | A plugin applies after the plugins that its registration names. It can still wait for an event |
| `docs/architecture/traffic/fw-7-traffic-vpp.md`, An interface that cannot be served | An interface that does not exist "fails a commit as a whole" | The same, except while the interfaces wait for VPP. The commit is then accepted, with a warning until the limits are in VPP |
| The same page, Leaving the backend | A VPP that is not connected can still hold limits, and Ze reports them as left behind | The same, except when Ze itself has stopped VPP. Nothing is left then, and Ze reports nothing |

### Choices for Thomas

**Question 1: a BGP filter and the neighbor that uses it.** Your design of April says that a plugin changes only after the plugins it needs. A BGP filter needs BGP. So by your design BGP changes first, and then the filter. A router runs this. It is an excerpt: the addresses and the AS numbers of `paris` are left out.

```
bgp {
	community {
		standard from-paris { value 65000:100; }
	}
	peer paris {
		filter {
			import { filters [ bgp-filter-community:ingress ]; final accept; }
			ingress { community { tag from-paris; } }
		}
	}
}
```

One commit changes `value` to `65000:200`, and changes the address of `paris`, so that its session starts again.

- Today: the filter changes, then BGP. The new session marks its routes with `65000:200` from the first one.
- By the design without an exception: BGP changes, then the filter. For a moment the new session marks routes with `65000:100`.

May the BGP filters change before BGP, as an exception? These are the filters for communities, IRR, families, AS numbers in a path and private AS numbers.

**Question 2: the other plugins that use a routing protocol.** By your design they change after that protocol. Today they change before it. We found nothing that goes wrong, and have not moved them. That is unfinished work, and not a reason to leave them. A router redistributes BGP into OSPF:

```
redistribute {
	destination ospf { import bgp; }
}
```

One commit adds this, and adds the neighbor `paris`.

- Today, and with yes: the redistribution changes, then BGP gets `paris`.
- By the design: BGP gets `paris`, then the redistribution changes.

The router ends the same way. These plugins are meant:

| What they need | The plugins |
|---|---|
| BGP | `bgp-role`, `bgp-rpki`, `bgp-rpki-decorator`, `bgp-gr`, `bgp-hostname`, `bgp-llnh`, `bgp-route-refresh`, `bgp-softver`, `bgp-watchdog`, `bgp-healthcheck`, `ddos-flowspec`, `redistribute-orchestrator` and, through it, `as112` |
| OSPF and IS-IS | `bgp-ls-export` |
| Static routes, OSPF, IS-IS and BGP | `network-instance` |
| Static routes | `routing-table` |

`bgp-role` and `bgp-rpki` also decide what a session accepts. So who moves them has to ask question 1 for them first.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| 1 | May the BGP filters change before BGP? | Yes (recommended): no session runs with the old filter, and the page names the exception. No: they change after BGP | "ok" on 2027-01-02 (`plan/records/ruling-apply-order-routing-exceptions.md`) |
| 2 | May the other plugins stay where they are for now? | Yes (recommended): the page says that this part is unfinished, and "Known Limitations" keeps it. No: this spec moves them too, each with a test | "ok" on 2027-01-02 (`plan/records/ruling-apply-order-routing-exceptions.md`) |

## Implementation Steps

1. **Phase: Wiring** -- `TestReloadAppliesDependencyFirstAndUndoesItLast` and `test/plugin/commit-moves-firewall-and-removes-copp.ci`. The first is red. The second passes today because of the names, so it is shown red with all that leaves put last
2. **Phase: order** -- the order function, its list through the coordinator and the bridge, the last group for part 4, `tierFn` deleted, the comment of `SubscribeConfigEvent`, what Ze does with a cycle, the cures of R-5, R-7, R-9 and R-11, the pages. R-11 lands with R-5, because the operation of R-5 is what starts VPP before the interfaces go back

## Known Limitations

**A commit that is rejected late.** An operator removes the control-plane protection and moves the firewall to VPP in one commit. Every plugin accepts it. Then the hub rejects it, for example because it cannot store the config.

| | What the operator has |
|---|---|
| Today | The router stays on VPP, with no control-plane protection, and the answer says that the return is not complete. To go back, Ze first starts the protection again with the earlier config. The firewall is still on VPP, which refuses those rules. Ze stops there, before it moves the firewall back |
| After this spec | The same. This spec orders what a commit applies, and the failure comes before that |
| After `plan/release/fixes/spec-refused-commit-changes-nothing-3-start-on-the-running-config.md` | The firewall is on the kernel again, with the protection. That spec owns the case, because the cure is a plugin that does not act when it starts |

By reading: `restoreReload` calls `restoreOriginalJournals`, whose `runRecoverySchedule` starts the plugin, and it returns before `runTxCoordinator`.

**A return that VPP refuses (R-3).** The DDoS protection only watches, and the firewall is on VPP. An operator types `commit confirmed` for a change that lets the protection block attacks, and moves the interfaces and the firewall to the kernel. An attack runs when the window ends. The earlier config moves the firewall to VPP while the protection still has its rule, and VPP refuses the rule.

| What brings the earlier config back | What stays on the router |
|---|---|
| The end of a confirm window | The newer config: the firewall on the kernel, with the rule. Ze keeps the window open, tries eight times over about two minutes (`defaultRevertRetry`), and reports `doctor-commit-window-stuck`. Each try moves the interfaces to VPP and back, because they apply before the firewall refuses, so it disturbs the traffic. A try works when the attack is over and the rule is gone. After the last try somebody has to type `commit abort` or `commit accept`. A restart of Ze starts on the earlier config |
| A commit that the hub rejects late | The answer says that the return is not complete. `restoreReload` first undoes the operations of the interfaces, so they are on VPP again. Then the sections go back, and VPP refuses the firewall. The firewall stays on the kernel with the rule, and VPP forwards without the rules of the firewall. Ze does not try again by itself. The next reload tries the return again first (`retryReloadCompensation`), so somebody has to commit or reload once more, after the rule has gone |

It takes a commit that changes both settings, and an attack at the moment of the return. Today the names let such a return pass. It departs from the decision of 2027-01-01, and "Documents departed from" says why no cheap cure was found. No spec owns it.

**A VRRP group and a commit that takes VPP away (R-10).** VPP drives the card of `uplink`, and a VRRP group runs on it. One commit removes `vpp` and moves the interfaces to the kernel. The group runs on the card when that commit has ended, and no second commit is needed. `spec-vrrp-follows-a-commit` did this work: VRRP currently builds its groups in `groupKeeper.applyCommit` after acceptance (`internal/plugins/vrrp/groupkeeper.go`), when VPP has stopped, so it meets no TAP in either order. The group is away from the stop of VPP until then. `TestVRRPFollowsTheCardBackToLinux` (`internal/le/test/deployment`) proves it with the order of today. It runs again when this spec has changed the order. After Thomas's 2027-01-02 ruling (`plan/records/ruling-a-commit-succeeds-only-when-its-work-is-done.md`), `plan/release/fixes/spec-vrrp-follows-a-commit.md` will be redesigned after this spec lands so VRRP starts its groups inside the commit and fails the commit on refusal.

**A limit on a card of VPP.** A router limits the traffic of `uplink`, a card that VPP drives. One commit switches VPP off and moves the limit to the kernel. `traffic control` applies before VPP stops, and Linux does not have the card yet. With `vpp lcp enabled`, which is the default, the limit goes on the TAP of `uplink`, and goes with it when VPP stops. Without it, the commit is refused, because the interface does not exist. It is so today too. The operator makes two commits. First VPP goes off, without the limit:

```
delete traffic control
set vpp enabled false
set interface backend kernel
set firewall backend kernel
commit
```

Then Linux has the card, and the limit goes on it:

```
set traffic control interface uplink qdisc type htb
set traffic control interface uplink qdisc class fast rate 10mbit
commit
```

No spec owns the limit that is accepted and then goes with the TAP. `plan/release/fixes/spec-iface-apply-on-device-appear.md` sets up the card when it comes back, and does not name the limits of `traffic control`.

**An undo that puts nothing back.** LDP has its own spec. The undo of these two only drops the config that waits for its apply, and the SDK calls it only when that config was applied already. So they stay on the refused commit, as today:

| Plugin | What stays after a commit that another plugin refused | Producing function |
|---|---|---|
| `ddos-local` | The commit sets `response-level alert`, and the apply takes the rule of a running attack out. The attack is not blocked any more, and Ze only reports it | `pendingConfig.rollback`, `internal/plugins/ddos/local/register.go` |
| `ntp` | The time servers of the refused commit | The `OnConfigRollback` handler, `internal/plugins/ntp/register.go` |

VRRP currently applies only after an accepted commit (`groupKeeper.applyCommit`), so a refused one leaves nothing of it; after Thomas's 2027-01-02 ruling (`plan/records/ruling-a-commit-succeeds-only-when-its-work-is-done.md`), `plan/release/fixes/spec-vrrp-follows-a-commit.md` will be redesigned after this spec lands so VRRP starts its groups inside the commit, undoes them on rollback, and fails the commit on refusal. No spec owns `ddos-local` and `ntp`. They need one, for all plugins that do this: `ddos-flowspec` has the same undo, and `ddos-flowtriq`, `ddos-observe`, `anomaly-detect`, `anomaly-observe` and `traffic-usage` have one that does nothing. What these six apply was not read.

An external program is placed by its name alone, as if it depended on nothing: the order does not read the dependencies of its Stage 1 declaration.

The design of 2026-04-07 is not finished by this spec. These parts are left, and no spec owns them yet.

| Part of the design | What the code does after this spec | What stands in the way, and what it takes |
|---|---|---|
| Plugins that do not depend on each other can apply at the same time | One plugin applies at a time | See below |
| A plugin applies after the ones it depends on: kept plugins that depend on a routing protocol, the BGP filters excepted | They apply before it (question 2 names them) | Nothing was found that needs them moved, and nobody looked at each of them. It takes a group after each protocol, and a test for each plugin |
| The same: `interface`, which applies by operations | It depends on `sysctl` and on `vpp`, and its operations run before their sections. Only a restart of VPP comes before it (`apply-vpp-startup`), and when a commit switches VPP off it has to come first. When a commit turns VPP on and puts interfaces on it, the commit is accepted, and the interfaces appear after it. When Ze then cannot make one, the operator gets a warning in `ze doctor`, and no refused commit. It is so today too | Thomas put interfaces first on 2026-12-13. The start of VPP would have to become an operation too. SSH would then wait for it, which he decided against on the same day, so that is a design of its own |
| A plugin that leaves lets go after the ones that depend on it: a `bgp` that leaves | BGP removes its neighbors by operations, which run before every section. So it acts before the plugins that depend on it | Each of them would have to apply its removal by operations too |
| The undo runs in the reverse order: operations | Every operation goes back before every section (`rollbackApplied`). After a restart of VPP, VPP goes back before the `firewall` that is on it | A section can need an interface that the undo of an operation makes again (`docs/architecture/config/apply-ordering.md`, "The decisions"). One undo order for both needs a place for each section between the operations, as `planRecoverySchedule` gives to a plugin that restarts |

What stands in the way of applies at the same time, read in the code. A tier is a set of plugins of one part that do not depend on each other:

1. The bridge asks the plugin inside the emit of the coordinator. `dispatchEngineEvent` runs each handler in the goroutine of its emitter, one after the other, and `subscribePhase` makes the call to the plugin in that handler. So the emit of an apply returns only when the plugin has answered. The bridge needs a worker for each plugin of a tier.
2. `OperationExecutor.Execute` walks one list and waits for each node. `applySection` waits for one plugin, because its filter for answers holds one name (`ackFilter`). It has to send a whole tier and wait for all its answers.
3. When one plugin of a tier fails, others can still be applying. The undo has to wait for them, as section 2 of `docs/architecture/config/transaction-protocol.md` asks of a plugin that gets a rollback while it applies.
4. The deadline is the sum of all budgets for reason 1 (commit `5d49ea61c1`). It becomes the sum over the tiers of the largest budget in each (`computeSequentialDeadline`), and not before: with it, a commit whose plugins still apply one after the other would fail while it works.
5. Two plugins of one tier can need each other without an edge, and one at a time hides that. Each such pair has to be found, and gets its edge.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: the package tests and the lint of each directory of `## Subsystems changed`, `./le test functional reload`, and the functional test above
- [ ] Every A-N confirmed or broken
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
