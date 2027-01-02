# Config Transaction Protocol

<!-- source: pkg/ze/eventbus.go -- EventBus interface -->
<!-- source: internal/component/config/transaction/orchestrator.go -- TxCoordinator state machine -->
<!-- source: internal/component/config/transaction/topics.go -- config namespace event types -->
<!-- source: internal/component/plugin/server/engine_event_gateway.go -- ConfigEventGateway adapter -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext acceptance and restoration -->
<!-- source: cmd/ze/hub/config_source.go -- explicit-file publication and recovery -->

Ze uses a stream-based transaction protocol for config changes. All phases (verify,
apply, rollback) are namespaced stream events delivered through the engine's event
system. Plugins subscribe to the event types they care about in the `config` namespace
and react. The engine orchestrates deadlines and ack collection but does not direct
individual plugins beyond publishing events.

---

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| A commit or a reload that fails leaves everything as it was, so everything is checked before anything is changed. Thomas said (typed): "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required". The rest of this row is the main session's reading, not his words: the rule holds for the kernel, VPP and every plugin, a plugin that the commit starts included; a check has no side effect, so a further pass is added where one pass cannot see everything; and a failure during the apply is undone to the same state | A plugin that programs the kernel, VPP or the network with a candidate that another plugin has not checked yet, its own startup included; a refused commit that leaves a rule, a route, an address or a listener behind; a check that changes state; an apply that starts early because one pass of checks could not see a fault | plan/records/ruling-refused-commit-changes-nothing.md | 2027-01-01 |
| A commit succeeds only when its work is done. When one part cannot be done, Ze refuses the whole commit, puts everything back, and says what failed, so that the operator can take that part out, commit the rest, and try that part again. Thomas was asked what a commit of a VRRP group does when the group cannot start yet: accept it and report the group that waits, refuse it, or only check first that VPP is connected. He was told that Ze accepts it today, and the main session recommended that. He answered: "We can never ever accept a commit and not do the work. That would be absolutely stupid because people expect the outcome to be there because the commit succeeded", and "we should refuse everything all back and then explain what failed so the customer can remove what failed, commit what work and try again with the section we failed. That's the only acceptable way we can do something" | A commit that succeeds and leaves a part of its work waiting, with a warning or a doctor finding in the place of a refusal; a refusal that does not name each part that failed. A network card that is missing at the commit was settled the other way before | plan/records/ruling-a-commit-succeeds-only-when-its-work-is-done.md | 2027-01-02 |
| Plugins apply a configuration change in the order they depend on each other, and undo it in the reverse order. A plugin starts to apply only after the plugins it depends on have finished. Plugins that do not depend on each other can apply at the same time. This is the design of 2026-04-07. On 2027-01-01 Thomas ordered (typed): "Put your design back where it should be and let's make sure that we have code, we follow the design". The wording of the order is the one of the page of 2026-04-07, shortened by the main session | An apply ordered by plugin name, or by anything that ignores the dependencies; a plugin that applies before one it depends on has finished; taking this order out of the page because the code does not follow it | plan/records/ruling-plugins-apply-in-dependency-order.md, 4c17ad0b34 | 2026-04-07 |
| The 2027-01-02 row above ("A commit succeeds only when its work is done") keeps one exception: a commit with a missing network card is accepted, provided the commit's own answer names the missing card. Asked whether a missing network card stays the one exception to the rule, with recommendation "Yes, when the commit's own answer names the card", Thomas answered "ok". | Refusing a commit solely because a configured network card is not present; accepting a commit with a missing network card without naming the card in the commit's own answer; adding any other exception to "a commit succeeds only when its work is done" | plan/records/ruling-missing-network-card-exception.md | 2027-01-02 |
| The 2026-04-07 row above ("Plugins apply a configuration change in the order they depend on each other") keeps two exceptions for routing-dependent plugins: BGP filters keep applying before BGP so a restarted session uses the updated filter from the first route, and the other kept plugins that depend on a routing protocol stay before it for now until moved individually. Asked both questions with "Yes" recommended for each, Thomas answered "ok". | Moving BGP filters after BGP in config apply order; blocking apply-order work on moving the remaining non-filter routing-dependent plugins without separate per-plugin design and tests | plan/records/ruling-apply-order-routing-exceptions.md | 2027-01-02 |

## 1. Design Principles

| Principle | Rationale |
|-----------|-----------|
| Stream-native | Config transactions use the same `(namespace, event-type)` pub/sub backbone as all other cross-component coordination (interface events, RIB changes, BGP events). No separate RPC path, no separate bus. |
| Plugin autonomy | Plugins decide what they need. A plugin that depends on an interface being created waits for both the apply event and the interface event. The engine does not manage per-plugin dependency graphs at runtime. |
| Plugin-estimated timeouts | Plugins declare verify and apply budgets at registration, update them after each transaction. The engine bounds a phase with the SUM of those budgets, because nothing in a phase runs concurrently. No mid-transaction negotiation. |
| Rollback is an event | The engine emits a single rollback event when any plugin's apply fails or times out. All plugins that already applied undo via their journals. The engine drains rollback acks in reverse dependency-tier order. |
| Acceptance follows publication | The hub promotes a candidate after runtime reload succeeds. Publication failure returns an error and triggers an attempted runtime restoration. |

---

## 2. Transaction Phases

A config transaction has three runtime phases. Each phase emits stream events in the
`config` namespace with a shared transaction ID. Plugins subscribe to event types in
the `config` namespace to participate.

### Phase 1: Verify

The engine emits a per-plugin verify event. Every plugin that owns affected config
roots validates the candidate config against its constraints. Verification is
non-destructive: no state changes, no side effects.

| Step | Actor | Event |
|------|-------|-------|
| 1 | Engine | Emits `(config, verify-<plugin>)` per plugin with transaction ID and that plugin's filtered diffs. The event type is registered dynamically per plugin name. |
| 2 | Plugin | Validates its portion. Emits `(config, verify-ok)` including an estimated apply duration, or `(config, verify-failed)` with a reason. |
| 3 | Engine | Collects acks. Every plugin must ack positively. A single `verify-failed` or a missing ack (timeout) fails the entire verify phase. Engine emits `(config, verify-abort)` and the transaction ends. |
| 4 | Engine | Adds up the budgets of every participant, because they apply one after another. This becomes the deadline in each `(config, apply-<plugin>)` event. |

Participation in config transactions is opt-in via two separate declarations
in Stage 1 of the 5-stage startup protocol:

| Declaration | Meaning |
|-------------|---------|
| `ConfigRoots` | Plugin owns these config roots (schema authority, validation) |
| `WantsConfig` | Plugin wants to receive diffs for these config roots during transactions |

A plugin that owns config (`ConfigRoots`) implicitly receives diffs for its own
roots. `WantsConfig` lets a plugin request diffs for roots owned by other plugins.
The plugin receives configuration values it can use to make decisions. The
engine removes daemon-only subtrees from both sides before computing plugin
diffs. A reader of `pki` sees named PKI entries and a reader of `pki/local-ca`
receives no section.
<!-- source: internal/component/config/plugin_config_view.go -- DiffConfigViews -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- restoreReload, reloadConfigSections -->

A plugin declares `WantsConfig` for any root it needs to read, regardless of
ownership. This is how cross-plugin dependencies are expressed: the DHCP plugin
reads interface config to know which interfaces to serve on; the route-reflector
reads BGP config to know the peer topology.

Examples:

| Plugin | `ConfigRoots` | `WantsConfig` | Reads | Role |
|--------|--------------|--------------|-------|------|
| iface | `["interface"]` | - | own config | Owns and applies interface config |
| BGP | `["bgp"]` | - | own config | Owns and applies BGP config |
| DHCP | `["dhcp"]` | `["interface"]` | own + iface | Reads interface config to bind DHCP to interfaces |
| route-reflector | - | `["bgp"]` | bgp | Recalculates when BGP peers change |
| metrics-exporter | - | `["bgp", "interface"]` | bgp + iface | Updates labels on config change |
| NLRI codec | - | - | nothing | Pure protocol, no config involvement |

Plugins with neither declaration do not receive transaction events.

A plugin's registry entry can also declare `ConfigReads`, the roots its
verifier reads without owning them (`docs/architecture/plugin/plugin-system.md`).
The server joins those roots into the roots it delivers to the plugin when the
plugin registers, so `ConfigReads` is the one declaration and the SDK's
`WantsConfig` does not repeat it. Static and BGP read `bfd` this way, and
`bgp-rpki` reads `pki`. The server resolves the registry entry through the plugin's compiled
registration identity, never the operator's endpoint alias or transport:
`bus { endpoint rpki { internal bgp-rpki; } }` (whether `in-daemon` or with
`process separate;`) runs under endpoint name `rpki` with registration identity
`bgp-rpki`, so its `pki` section still arrives. A foreign `external` endpoint
gets nothing from the compiled registry even where it shares a compiled-in
plugin's name: `bus { endpoint bgp-rpki { external { run "/opt/x"; } } }` names
another program, so it is not handed the `pki` section the compiled-in
`bgp-rpki` reads. Identity and transport are separate (`PluginConfig.RunsExternalProgram`
guards the lookup). The recovery of a removed plugin finds its roots the same
way.

A read root is delivered and never owned. In the transaction the server lists a
plugin's `ConfigReads` as the participant's `WantsConfig` and the rest of its
roots as its `ConfigRoots`. Verify and the section apply deliver both, so a
reader is verified whenever a root it reads changes. The operation coverage
guard (`checkOperationRootCoverage`) counts only `ConfigRoots`: BGP decomposes
root `bgp` into operations, and a commit that defines a profile and points a
peer at it in one go leaves the `bfd` root to the bfd plugin rather than
aborting with "plugin bgp, root bfd".

A read root can still reach the reader's apply, and that is deliberate. The
rule is per transaction: a reader that owns at least one operation in the
transaction gets no apply for its read roots, and a reader that owns none gets
its coarse section apply, carrying every root it was delivered, read roots
included. `bgp-rpki` needs this: its `OnConfigApply` is what puts a verified
`pki` change into use, so a verify-only read root would leave a certificate
change checked and never applied. BGP takes a `bfd`-only edit the same way,
since it decomposes nothing when root `bgp` did not change and no address a
peer binds moves. A plugin's apply
must therefore accept a delivery whose only changed root is one it reads.

Because a read root gates a commit to the reader's own roots, the startup
config gets the same check. Static, OSPF, and BGP run their BFD profile check in
`OnConfigure`, so a route, an interface, or a peer naming a profile the `bfd` section does not
define stops the daemon at boot. Without it the config would boot, and every
later commit that reached the plugin, a `bfd`-only edit or an unrelated
interface edit included, would be refused for a profile it never touched.

A reader checks a relation across roots, such as a BGP peer or a static
next-hop naming a profile under `bfd`. So on a SIGHUP reload a plugin with
`ConfigReads` receives every root it holds, whole, as soon as any one of them
changed. A `bgp` edit then carries the `bfd` section to check against, and a
`bfd`-only edit reaches BGP, with the `bgp` section, so deleting a profile a
peer still names is refused. A plugin without `ConfigReads` receives only the
roots that changed. For every plugin, a root that changed and left the tree is
delivered as an empty section (`{}`), which is its deletion; a root that did not
change and is absent is not delivered at all. **Parser trap:** a section parser
that returns `(nil, nil)` for an empty body treats a removed root as "no change"
and leaves stale kernel or runtime state behind. Always distinguish an absent
root from an empty `{}` root (as `sdk.ConfigTx` does).

A root with `*`, `network/instance/*/<block>`, has one section for each network
instance, and each instance changes alone. A plugin without `ConfigReads` receives
the instances whose block, table or interfaces changed. One with `ConfigReads`
receives every instance to verify, and applies those that changed. The coverage
guard compares root and instance, so an operation for one instance does not cover
the change of another.
<!-- source: internal/component/config/declared_root.go -- DeclaredRootEntries -->
<!-- source: internal/component/plugin/server/reload_tx.go -- declaredDiffSections -->
<!-- test: internal/component/plugin/server/instance_delivery_test.go TestInstanceReaderReceivesEveryInstance -->
<!-- test: internal/component/config/transaction/instance_section_test.go TestCoverageIsCheckedForEachInstance -->
<!-- source: internal/component/plugin/server/startup.go -- joinConfigReads -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- reloadConfigSections -->
<!-- source: internal/component/plugin/server/startup.go -- registryConfigReads -->
<!-- source: internal/component/plugin/server/startup.go -- registryRow -->
<!-- source: internal/component/plugin/types.go -- PluginConfig.RunsExternalProgram -->
<!-- source: internal/component/plugin/server/reload_tx.go -- buildTxInputs -->
<!-- source: internal/component/config/transaction/orchestrator.go -- checkOperationRootCoverage -->

An external endpoint can request a section whose values depend on another
root. For example, changing the addresses in a group can change the meaning
of an unchanged `@noc` token. On commit and SIGHUP, the engine uses the
endpoint's held schema to compare the answers from the running and candidate
trees. A change to an unrelated group leaves those answers unchanged. An
inferred read gives the endpoint no claim on the dependency and sends none
of its raw configuration.

The engine sends section verify only to participants with a matching change.
Each sees the candidate sections and must answer exactly once. An endpoint
with a changed projection receives its own section even when the raw edit
affected only the dependency. Apply carries one diff per affected root and
network instance. Its `resolved` field replaces the complete set of answers for that root,
alongside any raw `added`, `removed` or `changed` fields. Removing the root
sends `{}` as the verify data and `[]` as the replacement answers. Other
participants see only their own changes. A participant without a matching
change can still receive operation events. An edit to inactive members can
leave a changed leaf absent in both visible trees. Its owner still receives
an empty section so it can verify the change without seeing private data.

An unresolved reference refuses the transaction before apply. Apply waits
for every section verifier to accept. If a later step rejects the reload,
the engine uses the same schema with the two trees reversed, so a section
owner receives its previous data and answers together.
<!-- source: internal/component/config/plugin_verify.go -- BuildEndpointDiffs, BuildReloadSections -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- reloadConfigSections, restoreReload -->
<!-- source: internal/component/config/transaction/orchestrator.go -- Participant.FilterDiffs -->
<!-- test: internal/component/plugin/server/reload_projection_test.go TestExternalProjectionTransition -->
<!-- test: internal/component/plugin/server/reload_projection_test.go TestProjectionCompensation -->

A section verify answer may also replace its plugin's OPEN capabilities.
The bridge stages each answer without changing the live injector. Once all
section verifiers have answered, including those retaining their current
declarations, it checks the complete candidate against the unchanged owners.
This permits one transaction to transfer a capability between plugins: two
candidate owners declaring the same capability code with identical payload
bytes deduplicate cleanly on the wire, while differing values of one capability
code toward one peer are refused before any apply naming both endpoints, the
capability, the two values, and the fix. The verifier set uses the
same participant diff filter as the coordinator, so an operation-only
participant cannot leave this check waiting or cause it to be skipped.
The first apply publishes the complete capability candidate atomically;
rollback restores the previous complete set through the same injector boundary.
<!-- source: internal/component/config/transaction/orchestrator.go -- Participant.FilterDiffs, runVerify -->
<!-- source: internal/component/plugin/server/config_tx_capabilities.go -- stageVerifiedCapabilities, installStagedCapabilities, restoreCapabilities -->

The engine emits per-plugin verify and apply event types (`verify-<plugin>`,
`apply-<plugin>`), filtered by declared roots, not a single broadcast with the
full config. Each plugin subscribes only to its own event type and receives the
union of its `ConfigRoots` and `WantsConfig` roots. A DHCP plugin declaring
`ConfigRoots: ["dhcp"]` and `WantsConfig: ["interface"]` receives diffs for both
`dhcp` and `iface`, but never sees `bgp` or `telemetry` config.

The deadline is plugin-decided but engine-enforced. Plugins know their workload
after inspecting the diffs during verify. The engine adds up what every
participant declared and enforces the total as the transaction deadline.

### Verify origin, structured warnings, verify-only, and risk gate

Section and operation verify events (`VerifyEvent`, `ConfigOperationVerifyEvent`)
carry an optional `origin` (`*rpc.VerifyOrigin`) holding the committing session's
trusted socket identity (`surface`, `remote-addr`, `local-addr`,
`local-verified`, `confirmed`, `supports-confirm`, `force`) and optional
hub-resolved `session-route` (`egress-interface`, `vrf`, `route-prefix`,
`route-protocol`, `next-hop`). `ApplyEvent` bytes are unchanged when `origin`
is omitted (`omitempty`).

The hub looks the route up in the network instance of the listener that accepted
the session, and `vrf` names that instance. `vrf` is absent for the default one. An
instance that the running configuration does not have gives no route, and the hub
never looks in the table of another instance.

`route-protocol` is the protocol that owns the route: `static`, `ospf`, `isis`,
`bgp`. The data plane cannot tell it, because each route that the system RIB
selected carries the mark of the FIB writer (`ze-fib` in `show route lookup`). So
the hub asks the Loc-RIB of that table which protocol the selected path of the
prefix came from. A route leaked from another instance, or one that an earlier run
of Ze left in the data plane, has no known owner.

An absent `route-protocol` means that the owner is unknown, not that nobody owns the
route. A check then judges the change as if the route were its own. A check MUST use
`VerifyOrigin.SessionRouteFor`, which applies this rule, and not compare
`route-protocol` itself. OSPF, IS-IS, BGP and static judge the configuration of the
instance that `vrf` names.

Every other absent field is unknown too. After a lookup that failed, `session-route` is
absent, or holds `vrf` alone. A check then judges everything that can carry the session,
and not only what it can match:

| Check | Absent field | What it judges |
|-------|--------------|----------------|
| OSPF | `egress-interface` | Each interface that is enabled and not passive, and each area |
| IS-IS | `egress-interface` | Each interface that is enabled and not passive |
| BGP | `next-hop`, or one that is the address of no peer | Each peer, the groups they are in, and each dynamic group |
| static | `route-prefix` | Each route that covers `remote-addr` |

The conditions are those for a known interface or peer. The warning names the OSPF or
IS-IS interface, or the BGP peer, and says that it may carry the session. An area gives
one warning, however many interfaces it has.

BGP judges the peer at three levels: the bgp level, its group and the peer itself. At each
one, every setting counts except those known to be harmless, such as a description or a new
`update` block (`bgpRiskIgnored`), and except the blocks of the bgp level that a plugin owns,
such as `healthcheck` and `bmp` (`bgpRiskLevel`). So a setting that the schema of BGP itself
gains later is judged too.
A peer of a dynamic group is judged by its group. A warning never holds a configured value.

A session in a network instance can use a route that the instance imported from a VPN peer
of the default one. The Loc-RIB path then looks its next hop up in the default table. BGP
judges each default peer with an `mpls-vpn` family in that case, and when it cannot tell.

Static also warns about a new route that covers `remote-addr` and is at least as specific
as `route-prefix`, whatever protocol owns the route now.

These changes give no warning:

- a change to the route that resolves the next hop of the session's route, such as the OSPF
  route under an iBGP one
- a change to another peer, when the next hop is the address of a peer that did not give
  the route. BGP takes that peer for the one that did
- a change inside a filter that the peer names, or to the route targets of the instance.
  BGP judges its own configuration alone
- a change to a block under `bgp` that a plugin owns, such as a `healthcheck` that withdraws
  the prefix to which the session's answers come
- a change in another network instance from which the route is leaked
- a new BGP peer that later sends a better route, or a change to a static route that does not
  carry the session yet, such as a lower `distance` or a next hop that now works
- the first static route of a router that had none, because the commit starts the static
  plugin and does not ask it to verify
<!-- source: internal/plugins/ospf/verify_risk.go -- appendOSPFPossibleEgressRiskWarnings -->
<!-- source: internal/plugins/isis/verify_risk.go -- appendISISPossibleEgressRiskWarnings -->
<!-- source: internal/component/bgp/plugin/verify_risk.go -- checkBGPRiskWarnings -->
<!-- source: internal/plugins/static/verify_risk.go -- routeCoversSession -->
<!-- test: internal/plugins/ospf/verify_risk_owner_test.go TestOSPFRiskWithoutEgressJudgesEachInterface -->
<!-- test: internal/plugins/isis/verify_risk_owner_test.go TestISISRiskWithoutEgressJudgesEachCircuit -->
<!-- source: internal/component/bgp/plugin/verify_risk.go -- bgpRouteMayBeImported -->
<!-- source: internal/plugins/static/verify_risk.go -- newStaticRouteRiskWarnings -->
<!-- source: internal/component/plugin/server/reload.go -- appendDeferredRoutingNames -->
<!-- test: internal/component/bgp/plugin/verify_risk_test.go TestBGPRiskJudgesEachLevelOfThePeer -->
<!-- test: internal/component/bgp/plugin/verify_risk_owner_test.go TestBGPRiskWithoutRouteJudgesEachPeer, TestBGPRiskJudgesTheGiverOfAnImportedRoute -->
<!-- test: internal/plugins/static/verify_risk_owner_test.go TestStaticRiskJudgesTheSessionInstance, TestStaticRiskWarnsOfANewRouteThatTakesOver -->
<!-- source: internal/component/iface/verify_risk.go -- ResolveSessionRoute, resolveInstanceSessionRouteWith, selectedRouteOwner -->
<!-- source: cmd/ze/hub/verify_origin.go -- resolveVerifyOriginWith -->
<!-- source: pkg/plugin/rpc/session_route.go -- VerifyOrigin.SessionRouteFor -->
<!-- test: internal/component/iface/verify_risk_owner_test.go TestSessionRouteNamesOwningProtocol, TestSessionRouteIsThatOfTheSessionInstance -->
<!-- test: cmd/ze/hub/verify_origin_test.go TestHubResolvesRouteInSessionInstance -->
<!-- test: pkg/plugin/rpc/session_route_test.go TestSessionRouteForJudgesUnknownOwner -->

Plugins opt in via `sdk.Plugin.OnConfigVerifyWithContext` and
`sdk.Plugin.OnConfigOperationVerifyWithContext` to inspect `origin` and return
optional structured `warnings` (`code`, `severity`, `subject`, `message`,
`fix`) on `VerifyAck`, `ConfigOperationVerifyAck`, and `TxResult.Warnings`
(sorted deterministically by plugin, code, subject, and message). Legacy
`OnConfigVerify` and `OnConfigOperationVerify` handlers ignore `origin` and
emit zero warnings. `composeCapabilityVerify` preserves `warnings` when
attaching candidate OPEN capabilities.

- `TxCoordinator.VerifyOnly` runs section verification and (when an operation
  planner is installed) operation verification without applying or mutating
  state. It emits `EventVerifyAbort` directly (reason `"verify-only"`) without
  calling `publishAbort`, so staged OPEN capabilities are discarded and no
  `reportCodeCommitAborted` error is raised on `ze show errors`.
- In `TxCoordinator.Execute`, at the Phase 1 to Phase 2 boundary (after both
  section verify and operation verify complete), any warning with severity
  `"risk"` (unknown severities are logged and treated as `"info"`) blocks a
  plain remote commit (`origin == nil`, or `!LocalVerified && !(Confirmed &&
  SupportsConfirm) && !Force`). The coordinator emits `EventVerifyAbort` directly and returns
  `StateAborted` with an `*opererr.Error` listing each risk warning and fix
  (`commit confirmed <seconds>` or `commit now force`). `"info"` warnings alone
  do not block. Direct ACL/VRF lockouts checked by
  `sourceaccess.CheckCommitLockout` ignore `Force` and remain hard-gated on
  `commit confirmed`.
- `commit monitored <seconds>` sets `force` on its origin and leaves `confirmed`
  unset. It passes the risk gate, because its heartbeats answer what a risk warning
  asks. The lockout guard still refuses it, because that guard knows before the
  apply that the new login would fail. The editor does not treat the command as
  forced: validation warnings and conflicts stop it as they stop `commit now`.
  When a Ze defect stops its apply, the window reverts it in the same request. One case
  escapes: a panic in the transaction coordinator itself, after some plugins applied. The
  running tree then still equals the rollback, so the revert finds nothing to undo until Ze
  restarts.
  <!-- source: internal/component/config/confirm/monitored.go -- Window.tryMonitored -->
  <!-- source: internal/component/cli/model_commands_commit.go -- runCommitSession -->
  <!-- test: internal/component/cli/commit_monitored_window_test.go TestMonitoredOriginPassesRiskNotLockout -->
<!-- source: pkg/plugin/rpc/types.go -- VerifyOrigin, SessionRoute, VerifyWarning -->
<!-- source: pkg/plugin/sdk/config_verify_context.go -- OnConfigVerifyWithContext, OnConfigOperationVerifyWithContext -->
<!-- source: internal/component/config/transaction/verify_risk.go -- TxCoordinator.VerifyOnly, TxCoordinator.checkRiskGate, TxCoordinator.emitVerifyAbort -->
<!-- source: internal/component/plugin/server/verify_origin.go -- WithVerifyOrigin, verifyOriginFrom -->
<!-- test: internal/component/config/transaction/verify_risk_test.go TestVerifyOnlyDiscardsStagedCapabilities -->
<!-- test: internal/component/config/transaction/verify_risk_test.go TestExecuteGatesRiskWarnings -->

### Phase 2: Apply

After all verifications pass, the engine emits the per-plugin apply event. The
config file is NOT written yet -- it stays unchanged until all plugins confirm.
Plugins apply their changes from the candidate diffs. A plugin MAY keep its change in
this phase instead, and apply it when the commit is accepted ("Completion"). VRRP does:
other routers see what a virtual router does, and no undo takes back a resignation. Such a
plugin can no longer refuse the commit, so it repeats what failed and reports it.
<!-- source: internal/plugins/vrrp/groupkeeper.go -- registerGroupHandlers -->

| Step | Actor | Event |
|------|-------|-------|
| 1 | Engine | Emits `(config, apply-<plugin>)` per plugin with transaction ID and diffs (config file unchanged). |
| 2 | Plugin | Applies changes. May produce side-effect events (interface creation, listener start, etc.) on other namespaces. |
| 3 | Plugin | Emits `(config, apply-ok)` when done, including updated verify and apply budgets. |
| 4 | Plugin (failure) | Emits `(config, apply-failed)` -- triggers rollback for all participants. |

Plugins may depend on side-effect events from other plugins before completing their
apply. For example, a DHCP plugin that binds to an interface waits for both its
`apply-dhcp` event and the `(interface, created)` event before it acts. The plugin
manages this dependency internally; the engine does not track inter-plugin
dependencies during apply.

A side-effect event an engine subscriber consumes is acted on before the
plugin's emit returns, because the engine runs its subscribers inside the emit.
A plugin that emits such an event from its apply or rollback handler, before it
answers, therefore acknowledges only after the subscriber acted. The BGP export
filters rely on it: each emits `bgp:filter-definition-changed` from its
installer, and the reactor raises the matching peers' export watermarks before
the filter's `apply-ok` or `rollback-ok`. A failed emit makes the installer put
the previous definition back and answer the error, so the apply fails and the
transaction rolls back (`docs/architecture/api/process-protocol.md`, "Export
filter definition change"). A plugin process observer of the same event is
only queued at that point, so its handling grants nothing to the acknowledgment.
<!-- source: internal/component/bgp/filterapi/definition_notice.go -- DefinitionPublisher.Publish -->
<!-- source: internal/component/plugin/server/dispatch.go -- deliverEventCapturedInInstance, dispatchEngineEvent -->

If a plugin receives `(config, rollback)` while still applying, it finishes the
in-progress apply and immediately undoes it.

### Phase 3: Rollback (conditional)

Triggered when any plugin emits `apply-failed` or when the apply deadline
expires without all plugins completing.

| Step | Actor | Event |
|------|-------|-------|
| 1 | Engine | Emits `(config, rollback)` with transaction ID (triggered by `apply-failed` or timeout). |
| 2 | Engine | Drains rollback acks in reverse dependency-tier order: highest-tier plugins (dependents) first, then lower tiers (dependencies). |
| 3 | Plugins that applied | Undo changes via journal, emit `(config, rollback-ok)`. |
| 4 | Plugins that had not started | Skip apply, emit `(config, rollback-ok)` with code `ok`. |

The bridge sends `config-rollback` to every participant, so the SDK decides
which of them owes an undo. It runs the plugin's `OnConfigRollback` handler only
while an apply that plugin accepted is still open: `config-apply` success opens
it, and `config-committed` or `config-rollback` closes it. A participant that
never applied in the failed transaction, or whose own apply failed, gets a
no-op. Without that gate the handler replayed the journal it kept from the
last apply, which belonged to the previous, committed transaction, and
restored the state from two commits back. A handler whose apply fails MUST
therefore undo its own partial work before it returns the error, and a handler
that accepts an apply without changing anything MUST drop the undo set it kept
from an earlier apply, because the gate opens on every accepted apply. The one
exception is an apply that could not undo its partial work: it returns an
error wrapping `sdk.ErrRunningConfigLost`, which opens the gate too, so the
rollback reaches the handler. The handler repairs the state or answers an
error, which the bridge acks `CodeBroken`, and the orchestrator restarts the
plugin. OSPF's apply is such a handler: when its engines cannot be put back to
the running config, its error is the operator error `sdk.RunningConfigLost`
builds, whose first step sends the operator to `ze doctor` (or `ze init`) for
the runtime state store an engine reads before it starts.
<!-- source: pkg/plugin/sdk/config_tx_gate.go -- configTxGate -->
<!-- source: internal/plugins/ospf/state.go -- runningEnginesLost, runningStateFix -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigApply, OnConfigRollback, configApplyCallback -->

A plugin whose whole config is one parsed value takes the transaction from
`sdk.ConfigTx` rather than writing the four handlers. The plugin supplies a
side-effect-free parse of its sections (which reports whether the delivery
carried its root at all) and an install; `ConfigTx.Register` binds Stage 2
configure and the verify, apply and rollback callbacks. Verify holds the parsed
candidate, apply refuses with `ErrConfigApplyUnverified` when no accepted
verify of the same transaction preceded it, installs nothing when the
candidate is absent or deeply equal to the running config (so a shared-root
edit outside the plugin's subtree restarts nothing), and otherwise installs it
and keeps the replaced config, which rollback installs back. Both no-change
answers drop the undo set, as the contract above requires. An install that
fails MUST leave the running config as it was; one that cannot (a listener of
the running config could not be bound again: the DNS installers, dhcpserver,
tftpserver and imageserver) wraps `ErrRunningConfigLost`,
which leaves the transaction broken. After a failed apply, rollback installs
its running config again. After an accepted apply, rollback retries the prior
config it saved, retaining that target if the undo fails. An undo that itself
loses running state also marks the transaction broken: if restart is refused,
a later apply of the same parsed candidate must install it again. A retried
rollback still targets the prior config, and only a successful install clears
this broken state. Until then apply skips its equal-config comparison. A
commit of the running config does not reach that apply: it has no diff, so the
reload stops at "no changes" before any transaction. The repair is the
rollback itself, or the restart that follows it. A lost-listener error says so:
it is the operator error `sdk.RunningConfigLost` builds, whose why
(`sdk.RunningConfigLostWhy`) names what the engine does next and whose fix
names the operator's repair, one first step of the plugin's own
(`sdk.RunningConfigLostListenerFix` for a listener) then the daemon restart
(`sdk.RunningConfigLostRestart()`). The operator frees the port and, for a
listener a restarted plugin could not bind, stops the whole daemon and starts
it again by the routes of `sdk.RestartSteps()`, one per line, which restarts
every protocol and drops every session. Those routes are evaluated per call:
the route for this process (`privilege.RestartRemedy`, which names `sudo
systemctl restart ze` only when the process runs under `ze.service`), then the
appliance route. The error claims neither rollback
outcome, because the operator reads it only after the rollback ran. No command restarts one plugin, and
`ze signal restart` is not a route: a ze no unit started stays stopped after it.
<!-- source: pkg/plugin/sdk/config_tx.go -- ConfigTx, RunningConfigLost, RunningConfigLostWhy, RunningConfigLostListenerFix, RunningConfigLostRestart -->
<!-- source: pkg/plugin/sdk/restart_text.go -- RestartSteps, restartRoutes, applianceRestartRoute -->

Only the engine emits `(config, rollback)`. A failing plugin emits
`(config, apply-failed)`; the engine reacts by emitting `rollback`. This ensures
a single source of truth -- no duplicate rollback events from multiple sources.

Rollback ack collection follows reverse dependency-tier order, computed via
`registry.TopologicalTiers`. Plugins in the deepest tier (most dependents) ack
first; the engine waits for the entire tier to ack before moving to the previous
tier. CodeBroken restarts happen between tiers so a plugin marked broken is
restarted before its dependencies start tearing down state. Within a tier, acks
are processed in arrival order (same-tier plugins are independent).

Rollback deadline is 3x the apply deadline (90 seconds when no apply deadline
was computed). It is ONE bound for the whole rollback. On the operation path the
undo of the decomposed operations and the section restore that follows it share
it, so the restore gets what the undo left and never a fresh interval. The
`rollback` event carries the instant it ends (`deadline-ms`), and the bridge
ends its `config-rollback` RPCs at that instant, because the publish returns
only after those RPCs have. A plugin whose RPC ended that way is acked
`CodeBroken` by the bridge and restarted; a plugin with no ack at all when the
bound ends is not restarted: the engine stops waiting and names it in the
rollback outcome below.

A rollback runs detached from the context that started it. An ordinary end of
that context, a caller's cancel or its own expired deadline, is often the very
reason the rollback runs, and the daemon that keeps running must still be told
to undo the change. A shutdown is the one cancellation that ends a rollback
("Shutdown while a transaction runs").
<!-- source: internal/component/config/transaction/rollback_context.go -- RollbackContext, canceledByShutdown -->
<!-- source: internal/component/config/transaction/orchestrator.go -- rollBackWithin, restoreSectionsAfterOperationUndo, drainArrivedRollbackAcks -->
<!-- source: internal/component/plugin/server/config_tx_bridge.go -- rollbackRPCCtx -->

The engine then tells the operator what the rollback left running. The error a
rolled-back reload answers is the apply failure followed by one line per
plugin, each starting with `Rollback:`. A line names, in participant order,
each plugin that answered `CodeBroken`, with what became of it: the engine
restarted it; the restart was refused before it could stop the old process (the
respawn limit, a disabled plugin, a stopping daemon, no such plugin), without
claiming whether that process still runs; the restart failed after the old process
stopped, so it is not running; or the engine had no restart function, so only
the plugin's log says what it runs. A line also names each plugin that did not
ack in time. When every plugin acked `CodeOK`, one `Rollback:` line says that
every plugin put its running config back.
<!-- source: internal/component/config/transaction/orchestrator.go -- rollBackWithin, rollbackOutcome, brokenRollbackLine, handleRollbackAck -->
<!-- source: internal/component/plugin/server/reload_tx.go -- restartPluginReplacementMode, respawnRefused -->

A refused restart can follow a plugin's exit. Check its current `running` state
with `ze show system subsystem list` and read its log lines before retrying the
reload. The refusal alone does not establish whether the plugin is running.
<!-- source: internal/component/cmd/show/system.go -- handleShowSystemSubsystemList -->
<!-- source: internal/component/config/transaction/orchestrator.go -- ErrRestartRefused, brokenRollbackLine -->

### Completion

After all plugins ack (apply-ok or rollback-ok), the engine emits the
finalization events:

| Outcome | Action | Event |
|---------|--------|-------|
| All plugins applied | Engine emits `(config, committed)`; `config-committed` closes the SDK's section-apply rollback gate. Operation owners retain their undo. The hub promotes the staged candidate, then waits for declared `config-complete` callbacks before reporting acceptance. | `(config, accepted)` remains the notification for existing retirement consumers, not a completion receipt. |
| Runtime applied, pointer promotion fails | The hub replays original operation journals in reverse applied order before reconstructing section-owned services that depend on that infrastructure. It returns publication and compensation errors together. | A durable explicit-file intent preserves unfinished publication for recovery. |
| Rollback occurred | Config file untouched, engine emits `(config, rolled-back)`. | File still matches pre-transaction runtime. |

A plugin that applies on the receipt finds its commit by the transaction ID. The apply
carries none, and `config-committed` or `config-rollback` gives it before the next apply
can start. The receipts of two commits can arrive in both orders, because a second commit
can apply after the first released the transaction lock and before its receipt is sent.
An accepted commit also ends each one before it, because it was built on their result. No
receipt comes for a refused commit that Ze could not undo, until the next reload does the undo
again (`retryReloadCompensation`). Such a plugin waits until then, with no time limit, and says so.
<!-- source: internal/component/plugin/server/reload_compensation.go -- restoreReload, retryReloadCompensation -->
<!-- source: internal/plugins/vrrp/groupkeeper.go -- commitApplied, commitUndone, endCommit -->
<!-- test: internal/plugins/vrrp/groupkeeper_test.go -- TestVRRPReceiptsOfTwoCommits -->

Plugin apply completes the coordinator's transaction. The production hub still
runs subsystem reload and durable publication before it accepts the configuration.
CLI, web, API, SIGHUP, and managed pushes write an immutable version and set
`meta/config/<name>/candidate`. The hub reads that candidate and promotes it only
after the full runtime reload succeeds. If publication fails, the hub attempts
to restore the previous runtime and returns the error.

The server scopes acceptance to the whole reload through `DeferReloadAcceptance`,
which returns `func(bool) error`. The caller MUST call it with `true` only after
listener migration and durable candidate publication succeed, and MUST collect
the error from rejection on earlier exits. A standalone `Server.ReloadConfig`
or `ReloadFromDisk` accepts at return and returns completion failures too.
Rejecting a scope that never entered the transaction lock itself completes it
at once: a SIGHUP reload refused with `ErrReloadInProgress`, a reload that
failed before it ran, or a restoring scope that runs under its parent's lock.
Such a scope owns no compensation and no removal, so it does not wait for
another transaction's lock, and a queued SIGHUP sees shutdown begin while
another transaction still holds the lock.
<!-- source: internal/component/plugin/server/reload.go -- setCancel -->
<!-- source: internal/component/plugin/server/reload_tx.go -- finishWithLock -->

A reload retains the joined schema for the whole acceptance scope.
Configure and restore use the endpoint's plan from that schema to build
a section from the selected snapshot. Compensation retains the same
generation when it rebuilds the previous sections.
<!-- source: internal/component/plugin/server/reload_tx.go -- DeferReloadAcceptance, schemaForReload -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- restoreReload -->
<!-- source: internal/component/plugin/server/startup_removal.go -- restoreRemovedPlugin -->
<!-- source: internal/component/plugin/server/restore_reload.go -- operations -->
<!-- test: internal/component/plugin/server/startup_projection_test.go TestRestoreOperationProjection -->

An input-bearing config restore enrolls the saved record's owners even when
the candidate config map is unchanged. Each owner verifies its candidate
section against the isolated saved view. Apply prepares reversible state and
fences refresh publication. The coordinator verifies the complete firewall
replacement, then holds affected BGP import admission before sending the
firewall batch. Owner Commit installs the prepared state during that hold.
The hub confirms the active stamp and waits for the captured owners to
acknowledge completion before reopening import admission. If the result
outlasts the available BGP hold, the affected sessions stop and their
replacements remain gated until the same restore settles.
<!-- source: internal/component/plugin/server/restore_reload.go -- ReloadConfigWithFilterRestore, restoreCutover -->
<!-- source: internal/component/config/transaction/orchestrator.go -- runOperationPath -->
<!-- source: cmd/ze/hub/filter_restore.go -- liveFilterRestore.cutover, liveFilterRestore.complete -->

Native daemon owners register `ConfigPrepare` from their own `register.go` init
through `RegisterConfigPreparation`, under the shared startup seal. Preparation
runs under transaction exclusion before the no-change shortcut, using the full
active candidate with private inactive-intent metadata removed. Callbacks MUST
not mutate or retain candidate maps or reenter reload, and MUST join bounded
work and honor cancellation. A callback may return no preparation when its
owner is unaffected. A failed preparation rejects the attempt and aborts values
already prepared for that attempt; earlier successful attempts in the same
outer scope retain their values.

The original `DeferReloadAcceptance` scope retains these values until its
caller decides. Each receives `Complete(ctx, accepted)` exactly once: true after
publication, including when plugin finalization reports a failure, or false
when the scope is rejected, including when runtime compensation fails. In that
case `ConfigRestorationIncomplete(ctx)` tells the native owner the live
population can still contain rejected changes. Failed inverse operations,
unrecovered section owners, failed capability restoration and missing rejection
receipts carry that outcome even before an outer compensation record exists.
`ConfigRuntimeReconciled(ctx)` distinguishes a retried outer restoration at
preparation and a successfully applied runtime tree at acceptance. An accepted
no-change reload supplies neither by itself. A native
owner MUST select its prepared value on true and be safe for concurrent
completion of distinct values. Per-server generations increase during serialized
preparation; an owner comparing generations MUST compare accepted generations,
so a later failed attempt cannot suppress an earlier accepted value, and a late
older acceptance cannot replace a newer accepted value. Completing a newer
scope does not decide an earlier scope's native preparation. Startup attachment
remains the native owner's responsibility; preparation is a reload boundary.
<!-- source: internal/component/plugin/server/config_prepare.go -- ConfigPrepare, prepareConfig, completeConfigPreparations, ConfigRestorationIncomplete, ConfigRuntimeReconciled -->
<!-- source: internal/component/plugin/server/reload_tx.go -- finishWithLock -->

`OnConfigComplete` declares `config-completion` at Stage 1. For each committed
transaction, the server captures its participant processes, callback connections
and actual applied operation order. Completion never looks up a replacement
process and sends it the old transaction. Its request carries `transaction-id`,
`accepted` and an absolute `deadline-ms`; its receipt must echo the transaction
and decision and say `status: ok`. Both DirectBridge and the external RPC path
wait for the handler to return. Queue admission is not a receipt. The server
checks the captured process and connection both before dispatch and after a
successful callback: an in-flight replacement invalidates that receipt rather
than certifying the successor or redirecting the old transaction to it.

Operation commit is reversible. BGP and interface owners keep their journals
through later owners' commit callbacks and outer publication. `AbortReload`
replays original operation tokens before reconstructing section-owned services,
so their infrastructure is restored before they restart. Reconstruction keeps
the full inverse diff, but skips decomposition of two kinds of root of the
retained operation owners: one the owner declares with `Decompose`, and one
whose registered decomposer answered operations of that owner in the commit.
Operations the caller put in, such as those of a filter restore, do not count.
Those roots have already been undone from their original journals. Acknowledged removed owners have no live original journal, so they
are restarted from the old configuration. One server-owned schedule
interleaves those restarts with the retained owners' original inverses
(`reload_recovery_schedule.go`). The complete set of removed owners to restart
is selected before anything runs, with no dependency expansion later. The
retained inverses keep their exact reverse batch and operation order, each
identified by transaction, captured owner lifetime and operation position. A
removed owner starts after the last inverse of every retained owner it depends
on (Dependencies, OptionalDependencies or StartAfter, read through the startup
graph), and before the first inverse of every retained owner that depends on
it. Between those bounds it takes the coarse-node placement the solver uses:
after the last inverse that can restore addressing, before the first binder an
inverse brings back. A dependency cycle that passes through a removed owner,
or a removed owner that must start both after and before the fixed undo order
allows, is refused before any restart or inverse runs; the refusal names the
plugins and tells the operator to restart the daemon. A cycle of retained
owners alone is not refused: they are not started, and the undo order already
fixes theirs. Restarts and inverses share one rollback deadline, and
the startup handshakes themselves end with it. The schedule holds the scope's
completion gate through its recovery startups and inverses, so a newer scope's
acceptance, or a retry of this compensation, can wait up to the 90-second
completion budget behind them. Remaining coarse section
restoration still follows every original inverse. Removed owners remain
eligible for normal reconstruction. This is not a general exemption from
operation declaration validation, nor a fresh inverse BGP/interface transaction.
Operation undo runs in reverse actual apply order and attempts earlier inverses
even after one fails. A sent inverse consumes its journal whatever its answer:
a retry reports the recorded failure and never sends it again, while an
inverse that was never sent (the deadline ended first, or its event could not
be built or emitted) stays owed and stops the schedule, so the retry keeps
reverse apply order. A session-bound source lifecycle MUST retain admission,
epochs and pins through both infrastructure undo and section restoration, and
MUST restore source eligibility only after old-filter restoration is
acknowledged; generic operation undo does not provide that source barrier.
Its budget is fresh (three times the transaction apply budget, or
90 seconds without one), not the expired apply deadline, and the operation undo
and the section restore after it share that one budget. Whole-reload
compensation and completion use bounded 90-second intervals tied to the captured
server lifetime. A session-bound source transaction MUST cap the whole reload,
including later participants and publication, by its reserved work deadline,
and compensation/completion by its hard deadline. A fresh generic budget is not
permission to extend either source bound.

After the accepted decision, failed cleanup is returned as **candidate is active
but config finalization failed**, naming the owner. Neither a deferred rejection
nor duplicate completion can turn that decision into rollback. Repeated scope
completion returns the recorded result once available; a concurrent wait is
bounded too. Accepting an older scope does not wait for a newer tentative
transaction to release the transaction lock. An unexpected owner/connection loss is
an error; an explicitly removed, acknowledged process uses normal teardown and
configuration restoration, never an old callback into its successor.

The server also retains the latest section-changing transaction per participant.
An unrelated root change or successful no-diff retry accepts pending unchanged
participants. Acceptance emits one notification per distinct transaction ID in
that snapshot. Consumers MUST avoid retiring newer tentative state when an older
completion arrives, and honor earlier acceptance if newer tentative work rolls
back. These notifications remain independent of declared completion receipts.

RADIUS accounting uses this boundary because detaching its sessions cannot be
undone by replaying configuration. `(config, committed)` releases its rollback
journal but keeps the accounting lifetime intact until matching acceptance.
Its plugin shutdown separately retires that lifetime and joins cleanup before
restart. `MarkReloadProcessed` remains an observation fence and emits no event.
<!-- source: internal/component/plugin/server/reload_tx.go -- DeferReloadAcceptance, recordReloadTransaction -->
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- runPlugin -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- restoreReload -->
<!-- source: internal/component/plugin/server/reload_recovery_schedule.go -- restoreOriginalJournals, planRecoverySchedule, runRecoverySchedule -->
<!-- source: internal/component/config/transaction/executor.go -- RollbackDriver -->
<!-- source: internal/component/plugin/ipc/rpc.go -- SendConfigComplete -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigComplete -->

`(config, applied)` and `(config, rolled-back)` are informational events for
observers (monitoring, web UI refresh, logging). `applied` says the transaction
committed, not that the config was saved: the coordinator writes no file. The hub
publishes the candidate after the whole reload is accepted, and a publication
that fails restores the previous runtime and refuses the commit ("Runtime
applied, pointer promotion fails" above).
<!-- source: internal/component/config/transaction/orchestrator.go -- publishApplied -->
<!-- source: cmd/ze/hub/main_reload.go -- promoteReloadCandidate -->

### Persistence Pointers

The production commit path stores versioned configs and moves named pointers:

| Pointer | Meaning |
|---------|---------|
| `meta/config/<name>/active` | Timestamp of the config version that boot and runtime consider active |
| `meta/config/<name>/candidate` | Transient timestamp staged for the current commit attempt |
| `meta/config/<name>/rollback` | Previous active timestamp after a successful promotion |
| `meta/config/<name>/recovery` | Operator-selected known-good timestamp for future recovery commands |

Promotion records `rollback` before publishing `active`, updates the active
mirror, then clears `candidate`. A rejected reload clears only uncommitted
candidate state. Durable explicit-file intent retains its candidate for recovery.
Boot first recovers that intent, refusing an external edit that conflicts with it.
It then clears stale candidates without deleting referenced versions.
An explicit-file boot reads the named file and records its active version.
A store-only boot reads the active pointer.

---

## 3. Timeout

Both verify and apply deadlines are computed from plugin estimates. The commit
phase of the operation path has a bound of its own, described under "The commit
bound" below.

### Estimate Lifecycle

Plugins provide timeout estimates at registration and update them after each
transaction phase. The engine always uses the latest values.

| When | Plugin provides | Engine uses for |
|------|----------------|-----------------|
| Stage 1 registration | Initial verify budget + initial apply budget | First transaction |
| After each verify response | Updated apply budget (based on actual diffs) | This transaction's apply deadline |
| After each apply response | Updated verify budget + updated apply budget | Nothing. The coordinator is built for one transaction and is discarded with it |

The engine-side bridge fills both budget fields of an ack from the plugin's own
registration (`registrationVerifyBudget` and `registrationApplyBudget`,
`config_tx_bridge.go`), which is where the coordinator already read them at
`buildTxInputs`. An apply ack therefore writes back the value that is already
installed, and the verify ack is the one that matters: it lands before the
apply deadline is computed.

Plugins estimate only their own work, and the engine adds those estimates up:

- Base apply deadline = `sum_p(budget(p))` over the participants of this transaction (`computeBaseApplyDeadline`)
- A participant that declares no budget adds nothing
- A participant set that declares nothing at all takes a 30-second default
- Total apply deadline = base apply deadline + `RoutingStaggerAllowance` (`computeApplyDeadline`), which adds `(routingBuckets - 1) * routingStagger` for distinct `(owner, distance)` routing buckets (multiple VRFs sharing one `(owner, distance)` bucket add zero extra stagger)

The sum is what a phase can cost, because a phase reaches its participants one
at a time. An engine handler runs inside the emitter's goroutine and the bridge
performs the plugin RPC inside that handler, so a publish returns only after
the plugin has answered. The ordered path then applies one node at a time, and
every node carries the one absolute instant the phase computed, which the
bridge turns into each RPC's context deadline.

Example: bgp (10s), rib (5s) and fib-kernel (3s) apply in turn, so the base
apply deadline is 18s. A deadline of `max(10, 5, 3)` would abort the transaction
while fib-kernel was still applying correctly. When two routing protocols both
have diffs under the default one-second stagger, `RoutingStaggerAllowance` adds
1s so the stagger never steals time from plugin execution.

The cost of the sum is the time a hung plugin takes to be noticed, and it grows
with the participant count. That is the trade the engine takes: a late abort of
a broken reload, against a false abort of a working one. The rollback deadline
(`computeRollbackDeadline`) is three times the unstaggered base apply deadline
(90s default) because rollback runs with zero stagger.
<!-- source: internal/component/config/transaction/orchestrator_budget.go -- RoutingStaggerAllowance, computeBaseApplyDeadline, computeApplyDeadline, computeRollbackDeadline -->

Every participant is in the sum, including one that joined with no diff. A
plugin that declares a decomposition joins every reload
(`appendDecomposingPlugins`), receives no verify and no section apply, and
still receives one per-operation apply for each operation it emits, under the
same absolute instant. The binder the apply order is written for is that
participant: its own config did not change and it stops and starts a session
anyway. What the sum over-counts is a decomposing plugin that emits nothing
this time, which no reading of the participants can tell before the planner has
run, and the over-count only lengthens the wait for a plugin that has hung.

### Apply order

Plugins apply in the order of their dependencies ("Design decisions" above). The
engine derives tiers from the `Dependencies` field of each registration
(`registry.TopologicalTiers`). Plugins in tier 0 have no dependencies in the
participant set; tier `k` plugins depend (transitively) on plugins in tiers
`0..k-1`. Plugins within a tier can run concurrently. Tiers are serialized: tier
`k+1` can only start after tier `k` finishes. The undo runs through the tiers in
the reverse order.

Example: bgp (tier 0) and rib (tier 0) can apply at the same time. fib-kernel
(tier 1) depends on rib, and starts when both have finished.

**The code does not do this yet.** It applies one node at a time, and orders the
sections by participant name. So the deadline above is the sum of all budgets.
When the tiers run, it is the sum over the tiers of the largest budget in each.

### The commit bound

On the operation path the per-owner `operation-commit` round runs after the
last apply was acknowledged, and it gets an interval of its own: as long as the
apply deadline, starting when the commit round starts. The `operation-commit`
event carries that instant as its `deadline-ms`.

No plugin declares a commit budget. The apply budget is each owner's own
estimate of its heaviest step, and the commit round reaches the same owners one
at a time, so the same sum bounds it. The commit round does not run under the
apply deadline itself: it then had only what apply left over, and an apply that
finished just inside its budget timed out its commit acknowledgements, which
rolled back a transaction every participant had applied. A transaction on the
operation path can therefore take the verify deadline, then the apply deadline
twice, and on a failure the rollback deadline after that. The caller's own
context still caps the verify, apply and commit phases.
<!-- source: internal/component/config/transaction/orchestrator.go -- runOperationPath -->

### Self-Correcting Feedback

A plugin starts with a guess at registration. After seeing real diffs during
verify, it refines the apply estimate. After completing apply (or rollback),
it updates both estimates for next time.

If a plugin underestimates and times out, the engine emits `(config, rollback)`.
The plugin's rollback ack includes a code (e.g., `timeout`). The engine forwards
this to the caller. On retry, the plugin provides a higher estimate based on
what it learned.

There is no mid-transaction extension mechanism. The feedback loop operates
between transactions, not within one.

---

## 4. Stream Events

All events live in the `config` namespace. Payloads are JSON. The transaction ID
ties all events in a transaction together.

Plugins that reuse a tree-based parser reconstruct their delivered section with
`config.TreeFromPluginMap`. It accepts the native `ToPluginMap` result and its
JSON-decoded form, retaining leaf-list token boundaries and the `@list` entry
order. An absent order stays absent, and malformed order is refused rather than
substituted with Go map iteration order. The wire format does not distinguish a
container containing only objects from a keyed list, so those objects expose
both tree views to the schema-specific parser.
The order array is a sibling of the list. Inside a list with a delivered
order, or a single entry, a key such as `@noc` names an entry object.
It remains distinct from an entry named `noc` in the same list.
<!-- test: internal/component/config/plugin_map_test.go TestTreeFromPluginMapReferenceKeys -->
<!-- test: internal/component/config/plugin_map_test.go TestTreeFromPluginMapMalformedOrder -->

The wire shape also cannot distinguish a scalar string from a singleton
leaf-list. Both views retain the complete token.
<!-- source: internal/component/config/plugin_map.go -- TreeFromPluginMap -->

### Event Types in the `config` Namespace

| Event type | Direction | Purpose |
|------------|-----------|---------|
| `verify-<plugin>` | Engine -> plugin | Validate candidate. Per-plugin variants registered dynamically when each plugin starts. |
| `verify-ok` | Plugin -> engine | Verification passed. Includes apply budget estimate. |
| `verify-failed` | Plugin -> engine | Verification rejected. Includes failure reason. |
| `verify-abort` | Engine -> plugins | Verification phase failed, all plugins stop. |
| `apply-<plugin>` | Engine -> plugin | Apply the changes. Per-plugin variants registered dynamically. |
| `apply-ok` | Plugin -> engine | Apply succeeded. Includes updated verify and apply budgets. |
| `apply-failed` | Plugin -> engine | Apply failed, triggers rollback. |
| `rollback` | Engine -> plugins | Undo applied changes. |
| `rollback-ok` | Plugin -> engine | Rollback complete with status code. |
| `committed` | Engine -> plugins | Close section-apply rollback gates through `config-committed`; operation owners retain undo until whole-reload acceptance. |
| `accepted` | Engine -> plugins | Whole-reload notification carrying the committed transaction ID. Declared completion owners have already returned their cleanup receipts. |
| `applied` | Engine -> observers | Transaction committed (emitted after `committed`). Not a save receipt: publication follows the whole reload. |
| `rolled-back` | Engine -> observers | Transaction rolled back. |
| `trial-ended` | Daemon -> observers | A `commit confirmed` window is over: accepted, reverted, or its first commit failed. The payload is `{"trial":N}`, the number that `ReloadOrigin.Trial` had. |
<!-- source: internal/component/plugin/server/reload_tx.go -- completeBatches, finishWithLock -->
<!-- source: internal/component/plugin/server/config_tx_bridge.go -- subscribeCommitted -->

The per-plugin event types `verify-<name>` and `apply-<name>` are registered in
the engine's event registry when each plugin starts. The orchestrator subscribes
to the broadcast ack types (`verify-ok`, `apply-ok`, etc.) and demultiplexes by
the `Plugin` field in each ack payload.

The constants for these event types live in
`internal/component/config/transaction/topics.go`, which re-exports the
`internal/component/plugin` constants `EventConfigVerify`, `EventConfigVerifyOK`,
etc. The helpers `EventVerifyFor(name)` and `EventApplyFor(name)` build the
per-plugin variants. Reserved plugin names (`ok`, `failed`, `abort`) are
rejected at registration to prevent collision with the broadcast event types.

### Event Payloads

The Go types for these payloads live in
`internal/component/config/transaction/types.go` (`VerifyEvent`, `ApplyEvent`,
`VerifyAck`, `ApplyAck`, `RollbackEvent`, `RollbackAck`, `CommittedEvent`,
`AppliedEvent`).

**`(config, verify-<plugin>)`**

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| TransactionID | `transaction-id` | string | Transaction ID (unique per commit) |
| Diffs | `diffs` | array of `DiffSection` | Per-root diffs filtered to this plugin's declared roots |
| DeadlineMS | `deadline-ms` | int64 | Verify deadline as Unix milliseconds |

**`(config, verify-ok)`**

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| TransactionID | `transaction-id` | string | Transaction ID |
| Plugin | `plugin` | string | Plugin name (used by the engine to demultiplex acks) |
| Status | `status` | string | `ok` |
| ApplyBudgetSecs | `apply-budget-secs` | int | Estimated apply time for this transaction in seconds (capped at 600) |

**`(config, verify-failed)`**

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| TransactionID | `transaction-id` | string | Transaction ID |
| Plugin | `plugin` | string | Plugin name |
| Status | `status` | string | `error` |
| Error | `error` | string | Failure reason |

**`(config, apply-<plugin>)`**

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| TransactionID | `transaction-id` | string | Transaction ID |
| Diffs | `diffs` | array of `DiffSection` | Per-root diffs |
| DeadlineMS | `deadline-ms` | int64 | Apply deadline as Unix milliseconds |

**`(config, apply-ok)`**

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| TransactionID | `transaction-id` | string | Transaction ID |
| Plugin | `plugin` | string | Plugin name |
| Status | `status` | string | `ok` |
| VerifyBudgetSecs | `verify-budget-secs` | int | Updated verify budget for next transaction |
| ApplyBudgetSecs | `apply-budget-secs` | int | Updated apply budget for next transaction |

**`(config, apply-failed)`**

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| TransactionID | `transaction-id` | string | Transaction ID |
| Plugin | `plugin` | string | Plugin name |
| Status | `status` | string | `error` or `broken` |
| Error | `error` | string | Failure reason |

**`(config, rollback)`**

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| TransactionID | `transaction-id` | string | Transaction ID |
| Reason | `reason` | string | What triggered rollback (plugin failure or timeout) |
| DeadlineMS | `deadline-ms` | int64 | The instant the whole rollback ends, as Unix milliseconds. The bridge ends its `config-rollback` RPCs at it |

**`(config, rollback-ok)`**

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| TransactionID | `transaction-id` | string | Transaction ID |
| Plugin | `plugin` | string | Plugin name |
| Code | `code` | string | Rollback result code (see Failure Codes below) |

**`(config, committed)`**

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| TransactionID | `transaction-id` | string | Transaction ID |

**`(config, applied)`**

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| TransactionID | `transaction-id` | string | Transaction ID |

**`(config, rolled-back)`**

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| TransactionID | `transaction-id` | string | Transaction ID |

---

## 5. Plugin Load/Unload During Reload

When a config change adds or removes config roots, plugins must be loaded or
stopped. This happens outside the transaction, not inside it.

Optional plugin schemas retain the CLI selection used at startup. The loaded
configuration owns that selector list, and both the hub's reload loader and
the reactor's file-backed loader pass it to the same loader for each candidate. Removing and restoring a config
root therefore does not make its selected schema disappear. Unselected optional
schemas remain unavailable. The process record (`RecordCommandLinePlugins` in
`internal/component/config/declared_schemas.go`) is a second holder of the
command-line selector list, written once by the `ze` dispatcher, read by the
verdict's selection function beside the loader's parameter, and serving the
doors that hold no list.
<!-- source: internal/component/config/loader.go -- LoadConfigResult, LoadConfig -->
<!-- source: internal/component/config/declared_schemas.go -- RecordCommandLinePlugins, CommandLinePlugins -->
<!-- source: cmd/ze/ze_core_dispatch.go -- zeDispatch -->
<!-- source: internal/component/bgp/config/loader.go -- CreateReactor -->
<!-- source: internal/component/bgp/config/loader_create.go -- createReloadFunc -->

| Change | When | Why |
|--------|------|-----|
| New config root added (e.g., `rib {}`) | Plugin loaded via 5-stage protocol **before** transaction starts | Plugin must be running to participate in verify |
| Config root removed (e.g., `bgp {}` deleted) | Plugin participates in transaction (cleans up during apply), stopped **after** `(config, committed)` | Plugin needs to shut down resources cleanly via journal |

Before `restartDownPluginsForReload` or `autoLoadForReload` starts any plugin
for a held-down or newly added config root, `Server.reloadConfig` evaluates
`config.VerifyPluginConfigMapTransition(previous, newTree)`. If in-process
verifiers or registered candidate verifiers refuse the candidate (for example,
an invalid `traffic` backend or an unresolvable dependency), `reloadConfig`
raises `doctor-config-reload-refused` and returns the refusal without starting
any plugin process (`internal/component/plugin/server/reload.go -- reloadConfig`).
<!-- source: internal/component/plugin/server/reload.go -- reloadConfig -->
<!-- test: internal/component/plugin/server/reload_test.go TestReloadConfigVerifiesNewlyAddedRootBeforeAutoLoad -->

On rollback of a removal: the plugin rolled back its cleanup (resources restored).
It stays running. The config root was never actually removed (file not written).

On rollback of an addition: the rollback of the transaction takes back what the
new plugin made, and the engine then stops the plugin. No second transaction runs.
A plugin whose changes are operations started on the running config
([apply-ordering.md](apply-ordering.md)), so all that it made has an
operation with an undo. When another plugin of the same reload does not start, it
made nothing. A plugin that applies whole sections started on the candidate, and
releases what it holds when it stops. An undo that fails, or that does not answer
before the rollback deadline, makes the rollback incomplete, and the error names
the operation.

A commit rejected after its transaction committed is undone from the journals of
the same operations (`restoreReload`), so it too leaves what was there before,
within the limits that
[apply-ordering.md](apply-ordering.md#phases-2-and-5-for-bgp) gives for the
`interface` root. When the process of the plugin was replaced meanwhile, its
journals are gone, and Ze plans the way back from the two configs. The end of a
`commit confirmed` window is a new reload, planned in the same way. Both plans
are told that they bring an earlier config back (`DecomposeRequest.Origin`), so
the `interface` root leaves what the commits took over from the system
([a config that comes back](apply-ordering.md#a-config-that-comes-back)).
<!-- source: internal/component/plugin/server/reload_compensation.go -- restoreReload -->

The engine asks a plugin that plans its own operations with a deadline of
30 seconds, in every transaction. A plugin that does not answer refuses the
commit, or makes the undo of a rejected one incomplete.
<!-- source: internal/component/plugin/server/reload_started.go -- startsOnRunning -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- restoreReload -->
<!-- source: internal/component/plugin/server/reload_tx.go -- decomposeRoot, decomposeBudget -->
<!-- test: internal/component/plugin/server/reload_started_test.go TestReloadRefusedKeepsAnObjectThatWasThereBefore -->
<!-- test: internal/component/plugin/server/reload_started_test.go TestReloadRejectedAfterCommitRemovesTheObjectsOfAStartedPlugin -->
<!-- test: internal/component/plugin/server/reload_started_test.go TestReloadWhoseStartupFailsLeavesNoObject -->
<!-- test: internal/component/plugin/server/reload_started_test.go TestReloadWhoseUndoFailsNamesWhatIsLeft -->
<!-- test: internal/component/plugin/server/reload_started_test.go TestPlanGivesUpOnAPluginThatDoesNotAnswer -->

---

## 6. Transaction Exclusion

Only one config transaction can be active at a time. While a transaction is in
progress (from the first `(config, verify-<plugin>)` emit until `(config, applied)`
or `(config, rolled-back)`), all other config operations are refused.

| Rejected operation | Response |
|--------------------|----------|
| CLI `commit` | Error: transaction in progress (tx ID, initiator) |
| API `ConfigCommit` | Error: transaction in progress |
| SIGHUP reload | Queued until current transaction completes |
| Editor `set`/`delete` | Allowed (candidate editing is independent of commit) |

The engine holds a transaction lock acquired at the start of verify and released
when the final `applied` or `rolled-back` is emitted. The lock carries the
transaction ID and initiator for diagnostics.

SIGHUP is queued rather than rejected because the user expects reload to happen.
When the current transaction ends, with success or failure, the queued SIGHUP
runs once and reads the config source again. A second SIGHUP that arrives while
one is queued joins it (only the latest config matters). A queued SIGHUP does not
run after shutdown began.

Live plugin removal is also provisional until the outer reload accepts it.
`OnBye` must return successful cleanup before a dependency can stop. A callback
refusal or the 500 ms acknowledgement deadline rejects the reload without closing
a live pending callback or its dependencies. A plugin's `OnBye` therefore does
only what fits inside that deadline: it bounds any state write below it and
waits for no worker. `ntp` saves the last-known time under a 400 ms budget,
signals its sync worker and joins it after `Run` returns; `ddos-detect` cancels
its detector, which ends a periodic baseline save still waiting on the store,
and saves the final baseline under the same budget. A state write issued from
the bye callback does not wait on the SDK's callback loop: its answer arrives
on the connection's own read loop, or is the return of a direct call for a
plugin in the daemon.
<!-- source: internal/plugins/ntp/register.go -- leaveNTPWorker, byeSaveBudget -->
<!-- source: internal/plugins/ddos/detect/register.go -- byeSaveBudget -->
<!-- source: internal/plugins/ddos/detect/detector.go -- savePeriodicBaseline, stopContext --> If other participants already
committed, the server runs an inverse transaction and restores reactor state under
the existing exclusion before returning the removal error. An outer rejection
also compensates its applied tree; it does not replay a candidate the hub already
undid or replace a newer successful reload. A rejected child restores its
predecessor's ownership; an already-rejected predecessor then unwinds too.
The compensation applies the prior tree itself: ApplyConfigDiff loads the tree
it is handed, never the configuration file, because the hub clears the rejected
candidate only after the compensation, and a file read answers that candidate
first.
Failed compensation remains actionable. A subsequent reload retries it before
checking for a diff, and completed participant or reactor phases are not
replayed. The prior tree is published only after compensation succeeds.
Compensation also gives back the peers `create bgp peer` built that the rejected
tree took over by declaring them. The reactor's created-peer marks are recorded
with the prior tree, and the restore marks those peers again before the reactor
reconciles against the prior configuration and again after it sets the prior tree,
so the next reload whose candidate does not declare them keeps them. A rejected
tree that declared a created peer's address under another name took the peer
over by replacing it: the reconcile removes the operator's peer, which the prior
file does not declare, and the second restore rebuilds the created peer from its
entry in the prior tree, through the builder `create bgp peer` uses, and marks
it. The reconcile cannot rebuild it: the rejected tree declared its address, so
the running tree recorded as the prior one never carried it (`ReloadRunning`).
A prior tree that keeps a created peer's entry, because the rejected tree
declared its name, has the reconcile compare that entry's pipeline-built
settings with the running created peer. There is one builder: `create bgp
peer` adds its entry to a copy of the running configuration and builds it
through the same pipeline a reload uses, so the created peer carries the YANG
defaults and the inherited bgp-level policy a configured peer carries, and a
created peer the rejected reload never touched is neither swapped nor
restarted by the restore.

An earlier configuration always comes back. The server tells the reactor for the
length of a revert, an abort and a compensation (`beginConfigReturn`), so what
the reactor refuses in a commit does not hold the return: a peer `create bgp
peer` built inside a range that comes back is removed instead, and stays removed
([syntax](syntax.md#a-single-peer-and-a-dynamic-groups-range)).
A peer that lacks a setting, which the start left down, goes down again: the plan
stops the session that a later commit gave it, and starts none
(`leaveOutPeersLeftDown`).
<!-- source: internal/component/bgp/plugin/operation.go -- leaveOutPeersLeftDown -->
<!-- source: internal/component/bgp/reactor/reload_tree.go -- LoadsWhatRan -->
<!-- test: internal/component/bgp/plugin/operation_incomplete_return_test.go TestPlanOfAReturnLeavesAnIncompletePeerDown -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- restoreReload, beginConfigReturn -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- createdPeerFromRunning -->
<!-- source: internal/component/bgp/reactor/reload_tree.go -- loadPeersFromConfig -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- RestoreCreatedPeers -->

A late callback completion waits for the outer scope to finish, then uses the same
transaction exclusion to reconcile against the current committed tree. An
acknowledged removal can be restored after outer rejection. A disconnected or
panicked source that declared fatal failure stops the daemon before its manager
slot is retired; recovery cannot replace it while shutdown is pending. A failed
nonfatal source is joined and replaced with its required dependencies. A live
source whose cleanup failed receives its committed
configuration again. The first recovery attempt does not depend on another
reload. Failed restoration keeps its ownership record, and the next explicit
reload retries it before applying new configuration. Replacement startup receives
the recovery target's sections even if failed compensation left the candidate
published. Failed recovery startup is reported to its owner, not treated as an
ordinary fatal startup; unrelated startup and runtime failures keep their policy.
<!-- source: internal/component/plugin/server/startup_removal.go -- notifyPluginRemoval, recoverPluginRemoval, restoreRemovedPlugin -->
<!-- source: internal/component/plugin/server/failure_policy.go -- applyRemovalFailurePolicy, stopDaemonOnRemovalFailure -->
<!-- source: internal/component/plugin/server/reload_tx.go -- reloadAcceptance -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- recordReloadCompensation, compensateReload -->

### Shutdown while a transaction runs

The transaction owns the plugin connections. The daemon MUST NOT close them
under a running transaction. A closed connection is indistinguishable from a
crashed plugin, so the orchestrator reads a shutdown as a wave of crashes. It
then elects a rollback and restarts plugins the same shutdown is about to kill.

Shutdown therefore cancels the transaction and waits for it. It also names the
reason: the cancellation CAUSE is `transaction.ErrShutdown`. A transaction
canceled with that cause emits no abort and no rollback, because there is no
running system left to restore. Its completion owners still get
`config-complete(false)` for it (`completeShutdown`), bounded by the same
3 seconds, so a participant holding state across the transaction, such as a
paused BGP session, releases it rather than waiting for its own hold.

The wait is bounded at 3 seconds. After that the connections close anyway: a
shutdown that hangs on a stuck reload is worse than the log noise the wait
removes.

Any OTHER cancellation still rolls back. A reload that exceeds its own
30-second deadline leaves participants half-applied inside a daemon that keeps
running, and that daemon must be told to undo the change.

A shutdown also ends a rollback that is already running. The rollback event is
out by then, so the transaction cannot take it back, and what stops is the rest:
the wait for acknowledgements, the `config-rollback` and operation-rollback
RPCs still in flight, the inverses not yet sent, and the section restore. No
plugin that answered `CodeBroken` is restarted, including one whose answer and
the shutdown arrive together, because the daemon is about to stop it. The
transaction then ends as a shutdown abort (`ErrShutdown`), not as a rollback
with an outcome, and its completion owners get `config-complete(false)` as
above. Without this a stop waited the whole rollback bound, three times the
apply budget, on a plugin that never acknowledged.

A context keeps the cause of its FIRST cancellation, so the cause alone cannot
carry a shutdown to a rollback that an expired reload deadline started. The
owner of a transaction therefore opens a shutdown scope
(`transaction.WithShutdownScope`), a second context carried as a value that
only its cancel function ends, and the rollback context watches both. Three
owners open one: the server for each reload, whose cancel function `Stop`
calls with `ErrShutdown`, the hub for its SIGHUP reload worker, and the hub's
reload gate for each commit-driven reload it admits. The hub cancels the
SIGHUP worker with `ErrShutdown` when its 3-second stop wait runs out, because
every cancel of that worker is a daemon stop.

A commit-driven reload (an SSH upload, a web or API commit, `request reload`,
a managed commit, the revert of a confirmed commit) runs on a request
goroutine, and the stop waits for it before the server stops, so the server's
own `Stop` comes too late to cancel it. The reload gate is its owner. Every
such operation enters the gate before it reads or writes the config source,
and the gate hands it the context it runs under: the caller's context inside a
shutdown scope whose cancel function the gate keeps until the operation
returns. At stop the hub stops the confirmed-commit window and closes the gate,
and waits for both. The wait has the SIGHUP worker's bound: an operation still
running after 3 seconds is stood down, which means the gate refuses every
later operation and ends each scope it holds with `ErrShutdown`. The
transaction under it then ends as a shutdown abort, whether it was applying or
rolling back, and the hub waits for the operation to return before it goes on,
because the operation still borrows the store.

The caller's own context stays ordinary. A request client that goes away
cancels the reload, which starts a rollback, and that rollback runs to its own
bound in a daemon that keeps running: the caller's cancel ends no scope.

The caller of a stood-down operation is answered with an operator error: the
configuration change was interrupted because ze is stopping, it may not be
saved, and the fix is to check the running configuration after the restart
(`show config running`) and commit again if the change is missing. The answer
claims neither outcome, because the stop can arrive before the plugins applied
the change or while the hub publishes it. An operation that arrives after the
gate closed is refused before it starts (`daemon is shutting down; config
reload refused`).
<!-- source: internal/component/config/transaction/rollback_context.go -- WithShutdownScope, RollbackContext -->
<!-- source: internal/component/config/transaction/orchestrator.go -- handleRollbackAck, collectRollbackAcks -->
<!-- source: internal/component/config/transaction/executor.go -- rollbackApplied -->
<!-- source: internal/component/plugin/server/reload.go -- reloadConfig, stopTransaction -->
<!-- source: cmd/ze/hub/main_reload.go -- awaitReloadWorker, reloadGate, fenceCommitReloads, stoodDownAnswer -->
<!-- source: cmd/ze/hub/config_upload.go -- Reload, Commit, Upload -->

---

## 7. Apply Journal

Plugins should not each reimplement change tracking for rollback. The SDK provides
a journal library that records applied changes and can replay them in reverse.

### Purpose

During apply, a plugin records each state change in the journal. On rollback, the
journal replays the undo operations in reverse order. On `(config, committed)`, the
journal is discarded -- the changes are permanent.

### Lifecycle

| Event | Journal action |
|-------|----------------|
| `(config, apply-<plugin>)` received | Plugin creates a journal for this transaction ID |
| Plugin applies a change | Plugin records the change and its undo operation |
| `(config, apply-ok)` emitted | Journal stays open, waiting for finalization |
| `(config, committed)` received | Journal discarded -- changes are permanent |
| `(config, rollback)` received | Journal replayed in reverse, then discarded |

A plugin keeps its journal in its own closure, and the SDK cannot reach it to
discard it. The SDK instead decides whether the plugin's rollback handler runs
at all: only for an apply it accepted that `config-committed` has not closed
(Phase 3). The journal kept from a committed apply is therefore never replayed,
and the next accepted apply replaces it, or drops it when that apply changes
nothing.

This section gate does not govern operation journals. A declared completion
owner MUST retain those journals after `config-operation-commit`, undo only the
original transaction on `config-operation-rollback`, and discard retained undo
on matching accepted `config-complete`. BGP and interface operation callbacks
implement that lifetime. Rejected completion follows successful original undo;
it is not permission to discard an unplayed journal.
<!-- source: internal/component/bgp/plugin/register.go -- runBGPEngine -->
<!-- source: internal/component/iface/register.go -- runEngine -->
<!-- source: pkg/plugin/sdk/config_tx_gate.go -- configTxGate -->

### SDK Interface

The journal is a helper in the plugin SDK. Plugins that do not need rollback
support can ignore it.

| Method | Description |
|--------|-------------|
| `NewJournal(tx)` | Create a journal for a transaction |
| `journal.Record(apply, undo)` | Record an applied action and its reverse |
| `journal.Rollback()` | Execute all undo operations in reverse order |
| `journal.Discard()` | Drop the journal (changes are permanent) |

The `apply` and `undo` arguments are functions. `Record` calls `apply` immediately
and stores `undo` for potential rollback. If `apply` fails, `undo` is not stored
and the error propagates -- the plugin emits `(config, apply-failed)`.

### Example: Interface plugin

1. Journal created on `(config, apply-iface)`
2. Create bridge office: `Record(createOffice, deleteOffice)`
3. Assign IP 10.0.0.1: `Record(addAddr, removeAddr)`
4. Emit `(config, apply-ok)`
5a. `(config, committed)` arrives: journal discarded, office + IP are permanent
5b. `(config, rollback)` arrives: journal replays `removeAddr` then `deleteOffice`

---

## 8. Transaction Finalization

After all plugins ack, the engine emits the inner-transaction finalization event.
Section journals use this signal; retained operation journals wait for whole-reload completion.

| Outcome | Event | Journal action |
|---------|-------|----------------|
| All applied | `(config, committed)` | Close section rollback gates; retain operation undo until `config-complete` |
| Rollback completed | `(config, rolled-back)` | Journal already replayed during rollback |

`committed` is distinct from `applied`. The difference:

| Event | Audience | Purpose |
|-------|----------|---------|
| `(config, committed)` | Transaction participants (plugins) | Close section rollback gates; retain operation journals |
| `(config, applied)` | Observers (web UI, monitoring) | Informational notification |

The engine emits `committed` first, then `applied` to observers. Neither proves
whole-reload acceptance. An operation owner retains its journal until its
matching accepted `config-complete` callback, after durable publication.
<!-- source: internal/component/config/transaction/orchestrator.go -- runOperationPath -->
<!-- source: internal/component/plugin/server/reload_tx.go -- completeBatches -->

---

## 9. Dependency Waiting

Plugins that depend on side effects from other plugins handle this internally
during the apply phase: they subscribe to whatever side-effect events they need.
The order in which plugins apply comes from their dependencies (section 3,
"Apply order"). The engine does not wait for a side effect on behalf of a plugin.

**Pattern:** A plugin subscribes to both its own `(config, apply-<self>)` event
and the side-effect events it depends on. It only finishes its apply when both
have arrived for the same transaction.

### Example: DHCP binding to a new interface

1. Engine emits `(config, apply-iface)` and `(config, apply-dhcp)` -- iface plugin and DHCP plugin both receive their own apply event
2. Iface plugin creates the interface, emits `(interface, created)`
3. DHCP plugin sees its `apply-dhcp` but waits for `(interface, created)` for its target interface
4. `(interface, created)` arrives -- DHCP binds to the interface, emits `(config, apply-ok)`

### Example: BGP binding to a new local address

1. Engine emits `(config, apply-iface)` and `(config, apply-bgp)` -- iface plugin and BGP reactor both receive their own apply event
2. Iface plugin assigns the IP in the kernel, and emits `(interface, addr-added)` for its other consumers
3. BGP does not wait on the bus: its own watch of the kernel address table sees the address and starts the listener, outside the transaction (`docs/architecture/bgp/interface-event-reactions.md`)

### Rollback during dependency wait

If `(config, rollback)` arrives while a plugin is waiting for a dependency event:

- The plugin cancels its wait
- Emits `(config, rollback-ok)` with code `ok` (nothing was applied, nothing to undo)

---

## 10. Inter-System Event Flow

This table shows all events that cross system boundaries during a config transaction.
Systems that produce side-effect events during apply are listed with their outputs.

### Transaction Events (`config` namespace)

| Event | Producer | Consumers | Purpose |
|-------|----------|-----------|---------|
| `(config, verify-<plugin>)` | Engine | One specific plugin | Validate candidate |
| `(config, verify-ok)` | Plugin | Engine | Verification passed |
| `(config, verify-failed)` | Plugin | Engine | Verification rejected |
| `(config, verify-abort)` | Engine | All plugins | Stop verification |
| `(config, apply-<plugin>)` | Engine | One specific plugin | Apply changes |
| `(config, apply-ok)` | Plugin | Engine | Apply succeeded |
| `(config, apply-failed)` | Plugin | Engine | Apply failed |
| `(config, rollback)` | Engine | All plugins that received apply | Undo changes |
| `(config, rollback-ok)` | Plugin | Engine | Rollback complete |
| `(config, committed)` | Engine | All plugins | Close section rollback gates; keep operation undo |
| `(config, applied)` | Engine | Observers (web UI, monitoring, logging) | Transaction committed |
| `(config, rolled-back)` | Engine | Observers | Transaction rolled back |
<!-- source: internal/component/config/transaction/topics.go -- transaction event constants -->
<!-- source: internal/component/plugin/server/reload_tx.go -- finishWithLock -->

### Side-Effect Events (produced during apply)

These are existing stream events that plugins emit as a consequence of applying
config changes. Other plugins may depend on them before completing their own apply.

| Event | Producer | Consumers | When |
|-------|----------|-----------|------|
| `(interface, created)` | iface | DHCP, BGP, telemetry | New interface configured |
| `(interface, down)` | iface | DHCP, BGP | Interface removed or brought down |
| `(interface, addr-added)` | iface | OSPF, unnumbered donor, connected routes | IP address assigned. BGP reads the kernel address table itself |
| `(interface, addr-removed)` | iface | OSPF, unnumbered donor, connected routes | IP address removed |
| `(interface, instance-addr-added)` | iface | Unnumbered donor, connected routes | IP address assigned to an interface of a named network instance |
| `(interface, instance-addr-removed)` | iface | Unnumbered donor, connected routes | Such an address removed, or its interface moved |
| `(interface, dhcp-acquired)` | ifacedhcp | BGP, DNS | DHCP lease obtained |
| `(bgp, listener-ready)` | BGP | iface migrate, operation settlement | BGP listener bound to address (carries optional `network-instance`, omitted for `default`) |
| `(bgp, state)` | BGP | RIB, monitoring | Peer state change after config apply |

### Event Flow Diagram

```
Caller (Web UI / API / SIGHUP)
  |
  | commit(timeout)
  v
Engine ----(config, verify-iface)-----> [iface]
Engine ----(config, verify-bgp)-------> [bgp]
Engine ----(config, verify-rib)----> [rib]
Engine ----(config, verify-dhcp)------> [dhcp]
  |   <---(config, verify-ok)---- [iface]
  |   <---(config, verify-ok)---- [bgp]
  |   <---(config, verify-ok)---- [rib]
  |   <---(config, verify-ok)---- [dhcp]
  |
Engine ----(config, apply-iface)------> [iface]
Engine ----(config, apply-bgp)--------> [bgp]
Engine ----(config, apply-rib)-----> [rib]
Engine ----(config, apply-dhcp)-------> [dhcp]
  |                              |
  |                              +--(interface, created)----> [dhcp]
  |                              |
  |   <---(config, apply-ok)---- [iface]
  |   <---(config, apply-ok)---- [dhcp]   (after interface/created)
  |   <---(config, apply-ok)---- [bgp]
  |   <---(config, apply-ok)---- [rib]
  |
  |
Engine ----(config, committed)--> [iface] [bgp] [rib] [dhcp]   (section gates close)
  |
Engine ----(config, applied)----> [web-ui] [monitoring] [logging]
  |
  | promote candidate pointer (after subsystem reload succeeds)
  |
Engine <--- config-complete ----> declared completion owners (cleanup receipt)
  |
Engine ----(config, accepted)---> existing retirement consumers
  |
  v
Caller: commit succeeded after active pointer promotion and cleanup receipts
```
<!-- source: internal/component/config/transaction/orchestrator.go -- runOperationPath -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->
<!-- source: internal/component/plugin/server/reload_tx.go -- finishWithLock -->

---

## 11. Relationship to Existing Systems

### Current Config Reload (replaced)

The current reload flow in `plugin/server/reload.go` uses direct RPC calls for
verify and apply. The transaction protocol replaces this with namespaced stream
events delivered through the engine's existing pub/sub fan-out:

| Current (RPC) | New (Stream) |
|---------------|--------------|
| `ConfigVerify(sections)` RPC per plugin | `(config, verify-<plugin>)` per-plugin event |
| `ConfigApply(diffs)` RPC per plugin | `(config, apply-<plugin>)` per-plugin event |
| No rollback | `(config, rollback)` broadcast event with reverse-tier ack collection |
| Engine tracks affected plugins | Engine emits per-plugin event types; each plugin subscribes only to its own |

### API Engine (spec-api-0-umbrella)

REST config sessions stage a candidate version, call the hub reload hook, and
close the session only after the hook succeeds. The API gets
verify/apply/rollback through the same hub path as web, CLI, SIGHUP, and managed
pushes.

### Plugin SDK

The SDK exposes transaction participation through callbacks:

| Callback | Phase | Required |
|----------|-------|----------|
| `OnConfigVerify` | Verify | Yes for all participants. Returns estimated apply duration. |
| `OnConfigApply` | Apply | Yes for all participants. A participant with nothing to apply calls `DeclareAppliesNothing(reason)` instead: its apply is accepted, and a debug line names it, its roots and the reason. A participant with neither refuses at config-verify, so the reload aborts before any apply. |
| `OnConfigRollback` | Rollback | Optional (plugins that can undo) |
| `OnConfigCommitted` | Completion | Optional (plugins that defer a step a rollback could not undo until the commit) |

`OnConfigCommitted` runs under the same gate as `OnConfigRollback`: only while
an apply this plugin accepted is open, so never for a transaction the plugin did
not apply in, never after a rollback, and once per commit. The BFD plugin uses
it to stop its loops on a disable only once nothing can roll the disable back
(`docs/architecture/bfd.md`).
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigCommitted -->
<!-- source: pkg/plugin/sdk/config_tx_gate.go -- committed -->

Plugins that do not implement `OnConfigRollback` cannot undo. If such a plugin's
apply succeeds but another plugin triggers rollback, the engine logs a warning.
The active pointer is not promoted on rollback; it remains the source of truth
for the last accepted runtime state.

At Stage 1, the plugin sends `sdk.Registration` with the roots it reads and
its initial time estimates. A compiled-in plugin declares its owned roots in
`registry.Registration.ConfigRoots`; that ownership is not a Stage 1 field.

| Declaration | Go field | Effect |
|-------------|----------|--------|
| Owned config roots | `registry.Registration.ConfigRoots` | The daemon loads the owner and delivers changes to those roots |
| `wants-config` | `sdk.Registration.WantsConfig` | Plugin receives the named config roots |
| `verify-budget` | `sdk.Registration.VerifyBudget` | Initial verify estimate in seconds |
| `apply-budget` | `sdk.Registration.ApplyBudget` | Initial apply estimate in seconds |
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput -->
<!-- source: internal/component/plugin/registry/registry.go -- Registration.ConfigRoots -->

---

## 12. Failure Codes

Plugins report a code in `(config, rollback-ok)` to tell the engine what happened.
The engine forwards this to the caller.

| Code | System state | Meaning | Caller action |
|------|-------------|---------|---------------|
| `ok` | Known good | Clean rollback, no issues | Retry if desired |
| `timeout` | Known good | Ran out of time, rollback was clean | Retry (plugin will estimate higher) |
| `transient` | Known good | Temporary condition (resource busy, dependency not ready) | Retry (may work without changes) |
| `error` | Known good | Real failure, rollback was clean | Investigate, fix config, retry |
| `broken` | Unknown | Rollback could not fully complete, plugin state is inconsistent | Engine restarts plugin (see below) |

Everything except `broken` means the system is in a known good state after rollback.
`broken` means the plugin couldn't undo cleanly.

---

## 13. Recovery

### Broken Plugin Recovery

See [Plugin failure decisions](../core-design.md#plugin-failure-decisions) for how Ze reports a failed recovery restart.

When a plugin reports `broken`, the engine automatically restarts it once.
<!-- source: internal/component/config/transaction/orchestrator.go -- handleRollbackAck -->
<!-- source: internal/component/config/transaction/orchestrator_test.go -- TestOrchestratorBrokenRecovery -->
<!-- test: internal/component/config/transaction/orchestrator_test.go TestOrchestratorBrokenRecovery -->

1. Engine kills the plugin process
2. Engine respawns the plugin
3. 5-stage startup protocol runs
4. Plugin receives full config in Stage 2, applies from clean slate
5. If the plugin comes up healthy: recovery complete

If the plugin reports `broken` again after restart, the engine stops it and logs
an error. No restart loop. An operator must investigate and use a command to
force restart after fixing the underlying issue.

A restarted plugin applies its roots from the configuration the daemon selected.
An explicit-file boot uses the named file; a store-only boot uses the active
pointer. Boot recovers durable publication intent before stale-candidate cleanup.

Configure selection is scoped to the actual process and connection. A newly
enabled runtime receives the complete candidate; compensation receives the
existing undo owner's `before` map, while an ordinary respawn receives current
running configuration. Merely receiving a candidate does not grant recovery's
fatal-startup exemption. The scope covers the handshake and its failure-policy
checks, or the committed Configure callback that resumes a refused removal.

A startup can publish runtime configuration before ordinary verify/apply.
The reload therefore reads the running tree before auto-load starts, not after
successful apply, and the existing reload acceptance owner takes the original map
as soon as auto-load has moved that tree. A failure during activation or a later
verification refusal restores that map through the same compensation owner and
inverse-settlement machinery. A reload refused before anything moved or applied
owns no compensation: it never touches the reactor, so the running tree stays
the one it found.

Auto-load runs under the reload's own context. A handshake that context ended,
through the reload's budget, a shutdown or a request client going away, is the
reload's refusal rather than the plugin's failure, so a `fatal` plugin's handshake
ending that way does not stop the daemon. Nor does a sibling's failure in the same
tier, such as a plugin refusing the operator's config: a connected `fatal` plugin
aborted at the barrier for it has not failed, so the reload is refused and the
daemon runs on. A `fatal` plugin that crashed or refused during the same reload
still stops the daemon, including one that died while it waited at the barrier.

These excuses belong to the reload's transaction, which is what its acceptance
scope on the context marks. Boot carries no such scope and has no prior state to
keep, so there a `fatal` plugin that did not reach running stops ze, including one
a sibling aborted at the barrier.
<!-- source: internal/component/plugin/server/startup.go -- runPluginPhaseWithin, stageTransition -->
<!-- source: internal/component/plugin/server/startup_removal.go -- restoreRemovedPlugin -->
<!-- source: internal/component/plugin/server/reload.go -- reloadConfig -->
<!-- source: internal/component/plugin/server/failure_policy.go -- stopDaemonOnStartupFailure, reloadOwnsStartup, startupEndedOutsidePlugin -->

---

## 14. Failure Modes

| Failure | Engine behavior |
|---------|-----------------|
| Plugin crashes during verify | Treat as `verify-failed`. Abort transaction. |
| Plugin crashes during apply | Treat as `apply-failed`. Emit `rollback`. |
| Plugin does not respond before deadline | Emit `rollback`. Log timeout. |
| Rollback callback fails | Log error, continue rollback ack drain for other plugins. |
| Multiple plugins fail simultaneously | First failure triggers rollback. Subsequent failures are logged. |
| Plugin receives rollback before starting apply | Skip apply, emit `(config, rollback-ok)` with code `ok`. |
| Candidate promotion fails (after apply) | The hub attempts to restore the previous runtime and returns an operator error saying the change could not be saved, with its cause and `ze doctor` as the fix. Durable explicit-file publication intent is retained for recovery. |
| Concurrent commit attempted | Rejected with error. SIGHUP queued instead of rejected. |
| Engine crashes during transaction | Boot recovers durable explicit-file publication intent before selecting the source. Stale candidate cleanup preserves referenced versions. Plugins reconcile stale apply journals at startup. |
| Plugin exceeds rollback deadline (3x apply) | Its rollback RPC ends at the deadline and the bridge acks it `broken`, so the engine restarts it. A plugin with no ack at all is named in the rollback outcome and not restarted. |
| Daemon stops during a rollback | The rollback ends at once: no further wait, inverse or section restore, and no `broken` plugin is restarted. The transaction ends as a shutdown abort. |
| Daemon stops during a commit-driven reload | The stop waits 3 seconds for it, then stands it down through the reload gate: the transaction ends as a shutdown abort, applying or rolling back, and the committing caller is answered that the stop interrupted the change ("Shutdown while a transaction runs"). |
| Plugin reports `broken` | Engine restarts plugin once via 5-stage protocol between rollback tiers. Second `broken` stops the plugin. |

---

## 15. Operation Graph Extension

<!-- source: internal/component/config/transaction/operation.go -- operation types, registries -->
<!-- source: internal/component/config/transaction/depgraph.go -- graph construction from constraint rules -->
<!-- source: internal/component/config/transaction/solver.go -- topological sort and coarse-node placement -->
<!-- source: internal/component/config/transaction/executor.go -- ordered execution with settlement -->
<!-- source: internal/component/iface/operation.go -- iface decomposer and constraint/settlement rules -->
<!-- source: internal/component/bgp/plugin/operation.go -- BGP decomposer and constraint rules -->

The stream-based transaction protocol (sections 1-14) applies config diffs as a
single broadcast per plugin. This works when plugins can independently apply their
portion of the diff. It breaks when operations span plugins and have ordering
constraints: a BGP peer cannot bind to an address that the iface plugin has not
yet assigned, and an IP swap between two interfaces creates a circular dependency
between remove-old and add-new.

The operation graph extension adds a secondary apply path that decomposes
full-config diffs into typed atomic operations, orders them via a constraint
graph, and executes them one at a time with inter-operation settlement.

### When the operation path activates

The operation path runs whenever an operation planner is installed, and it
carries every participant with a diff. Two conditions decide it:

1. **Full-config verify succeeds.** Phase 1 (section 2) runs exactly as before.
   Every plugin validates the candidate config. Verify-failed or timeout aborts
   the transaction before the operation path is considered.

2. **An operation planner is registered.** The orchestrator holds an optional
   `OperationPlanner` set via `TxCoordinator.SetOperationPlanner`. `reloadConfig`
   always installs one (`runTxCoordinator`, `reload_tx.go`), so the unordered
   Phase 2 apply is the path of a coordinator built without a planner.

The planner calls each registered `OperationDecomposer` for the affected config
roots. Where that first pass takes an address off the host, it calls them a
second time with the set of disturbed addresses. The second pass reaches every
root that decomposes, not only the roots with a diff. A binder whose address
moves has no diff of its own
(`docs/architecture/config/apply-ordering.md`, "Phases 2 and 5, for BGP").
Both passes also ask a decomposer that named a further root at registration
when that root changed (`docs/architecture/config/apply-ordering.md`, "A
decomposer that plans from further roots").

A root with no decomposer, and a root whose decomposer declines the diff,
produce no operations, and their participants are covered a second way:
`operationNodes` synthesizes one COARSE NODE per participant that has diffs and
owns no operation. The graph therefore holds a node for every participant, which
is what makes the ordering unconditional. The path used to be abandoned for the
whole transaction as soon as one participant could not be decomposed, and the
operations that WERE ordered lost their order with it.

A coarse node is applied through the participant's section apply event, so the
plugin answers `config-apply`, the callback every plugin implements. It owes no
per-operation verify (Phase 1 verified its whole candidate config) and no
per-operation commit or rollback: the broadcast `committed` and `rollback`
events reach it, as they always did.

```
orchestrator.go: Execute(ctx, diffs)
  |
  | Phase 1: full-config verify (unchanged)
  |
  +-- no planner --> Phase 2: full-diff apply (runApply)
  |
  +-- planner    --> operationPlanner(ctx, OperationPlanRequest{diffs})
                     |   \-- calls OperationDecomposerFor(root) per affected root
                     | operationNodes(ops, diffs)
                     |   \-- one coarse node per uncovered participant
                     | runOperationPath(ctx, nodes, diffs)
                        |
                        | BuildOperationGraph(nodes, ConstraintRules())
                        | TopologicalSort(graph)
                        | executor.Verify(ctx, sorted)    // decomposed operations only
                        | executor.Execute(ctx, sorted)   // per-op apply + settlement,
                        |                                 // section apply for a coarse node
                        | executor.Commit(ctx, sorted)    // decomposed owners only
```

### Operation types and the constraint rule registry

An operation is a typed, self-describing value (`ConfigOperation` in
`pkg/plugin/rpc/types.go`). Every operation carries:

| Field | Purpose |
|-------|---------|
| `ID` | Unique within a transaction (e.g., `interface-add-address-office-10.0.0.1_24`) |
| `Root` | Config root that owns this operation (`interface`, `bgp`, ...) |
| `Owner` | Plugin name responsible for apply/rollback |
| `Type` | The emitting component's own label for the operation. Free text: no engine package compares it |
| `Verb` | `create`, `destroy` or `modify`. What the operation does to its target |
| `Target` | `ResourceRef`: kind, name, interface, address, peer, port, prefix, next-hop |
| `Produces` | The resources this operation makes available to other operations |
| `Consumes` | The resources this operation needs another operation to have produced |
| `Params` | `ConfigOperationParams`: operation-specific values and config payloads |

The engine orders an operation by its `Verb` and its target's `ResourceKind`.
Those two are the whole ordering vocabulary:

| Verb | Meaning | Example |
|------|---------|---------|
| `create` | The target resource does not exist yet and will after this operation | Assign 10.0.0.1/24 to office |
| `destroy` | The target resource exists and will not after this operation | Stop BGP peer "upstream" |
| `modify` | The target resource exists on both sides and changes in place | Update a peer's settings |

An operation that declares no verb is REFUSED at planning, and the transaction
aborts naming the plugin, the root and the operation id. It is never read as
`modify`: a default would give a create the dependencies of a change in place.
<!-- source: internal/component/config/transaction/operation.go -- ValidateOperations -->

The `Type` label is the emitting component's own word for the work, carried
unchanged to the owner that applies it. There is no list of labels here and
none in `pkg/plugin/rpc/types.go`: a shared list is a central enumeration a new
root would edit, which is what held the ordering to two roots. `interface`
spells its labels in `internal/component/iface/operation.go`, and `bgp` spells
its own in `internal/core/bgp/configop`, which its decomposer and its reactor
share.
<!-- source: internal/component/iface/operation.go -- the interface root's labels -->
<!-- source: internal/core/bgp/configop/configop.go -- the bgp root's labels -->

One label is the engine's own, `section-apply`, and it names the coarse node the
orchestrator synthesizes for a participant that owns no operation. A plugin that
returns it is refused.

#### Derived edges: produces and consumes

Most ordering edges are DERIVED. Every operation declares the resources it owns
in `Produces` and the resources it needs another operation to have made in
`Consumes`, and the graph builder pairs the two declarations over one resource
identity.

| Verb of the operation | Edge it earns |
|-----------------------|---------------|
| `create` | It runs BEFORE every operation that consumes what it produces, excluding a `destroy` consumer, which needs the resource to still exist rather than to have just been created |
| `destroy` | Every `destroy` that consumes the resource runs BEFORE it, and it runs BEFORE every `create` and `modify` that consumes the resource, so a consumer starts in the world the destroy leaves rather than the one it is taking away |
| `modify` | None of its own. It consumes, so it lands after the create of what it binds |

Two entries name one resource when their identities are equal. A resource is
identified by its kind, the one value that names it (an interface by its name,
a peer by its name, an address by its IP), and its `NetworkInstance` when set.
The prefix length is no part of an address's name, and neither is the interface
carrying it, because a peer declares the address it binds without knowing which
device holds it. Named-instance address and BGP peer `ResourceRef` entries
carry `NetworkInstance` (`omitempty`, absent for `default`), so derived edges
and disturbed-address propagation (`DisturbedAddressesInInstance`) never cross
VRF boundaries while default-instance identities remain unchanged. A kind no
constant names is identified the same way, so a config root can declare a
resource the engine never heard of.

An entry that names no resource matches NOTHING. `ValidateOperations` refuses an
operation carrying one, and the graph index leaves it out, because an entry read
as "any resource" would order a hostile plugin against the whole transaction.
<!-- source: internal/component/config/transaction/depgraph.go -- addDerivedEdges, resourceIdentity -->

So a config root joins the ordering by declaring what its operations produce and
consume. It registers nothing centrally, and it never spells another root's
operation labels. The nine constraint rules that stated a produce and consume
fact by hand are deleted, and the iface and bgp declarations reproduce the edges
they made.

#### Constraint rules

A constraint rule states what a produce and consume pair CANNOT: a fact about
two operations over DIFFERENT resources, or the place of an operation that
targets no resource. `iface` registers five, and no other component registers
one.

A rule matches a pair of operations via selectors (type + resource kind) and a
relation (how their resources are connected). When both selectors match and the
relation holds, the graph builder adds an edge `before -> after`.

| Field | Purpose |
|-------|---------|
| `ID` | Unique rule identifier (e.g., `iface-remove-address-before-add-address`) |
| `Before` | `OperationSelector{Type, ResourceKind}` matching the operation that must run first |
| `After` | `OperationSelector{Type, ResourceKind}` matching the operation that must run second |
| `Relation` | How the two operations' resources relate (see below) |

Resource relations:

| Relation | Meaning |
|----------|---------|
| (empty) | Any pair of matching operations |

A relation saying "both target the same resource" is not here. One operation
produces what another consumes, and the two operations DECLARE that themselves,
and the graph derives that edge. `same-interface` and `same-address` are gone
with the rules that were their only users, and `RegisterConstraintRule` refuses
a rule that names a relation this package does not know, rather than registering
one that would match nothing.

Rules are registered via `RegisterConstraintRule` in component `init()` functions.
The five in the codebase:

| Rule ID | Before | After | Relation | What it states |
|---------|--------|-------|----------|----------------|
| `iface-remove-address-before-add-address` | `remove-address/address` | `add-address/address` | (empty) | Every address the commit removes leaves the host before any address the commit adds arrives: phases 3 and 4 of the requirement |
| `interface-add-address-before-configure` | `add-address/address` | `configure-interfaces` | (empty) | The configure operation applies the end state of the whole root, so it runs once every operation that moves one resource has run |
| `interface-remove-address-before-configure` | `remove-address/address` | `configure-interfaces` | (empty) | The same |
| `interface-add-interface-before-configure` | `add-interface/interface` | `configure-interfaces` | (empty) | The same |
| `interface-remove-interface-before-configure` | `remove-interface/interface` | `configure-interfaces` | (empty) | The same |

Rules are sorted by ID before graph construction for deterministic edge ordering.

### Decomposition ownership

Decomposition is component-owned, not centralized. Each component that knows how
to break its config root into atomic operations registers a decomposer via
`RegisterOperationDecomposer(root, fn, further...)` in its `init()`. The planner
calls `OperationDecomposerFor(root)` per affected root and collects the results.
`further` names the other roots the decomposer plans from. A root is affected
when it changed, and also when a further root of its decomposer changed. The
decomposer is then asked once, with an empty diff when its own root did not
change.

| Component | Config root | Decomposer | What it emits | What it declares |
|-----------|------------|------------|---------------|------------------|
| iface | `interface` | `decomposeIfaceOperations` | `add-interface`, `remove-interface`, `add-address`, `remove-address` per managed interface and IP | an interface operation produces the interface; an address operation produces the address and consumes the interface |
| bgp | `bgp` | `decomposeBGPOperations` | `add-peer`, `remove-peer`, `modify-peer` per changed peer, plus a remove and an add for each peer bound to a disturbed address, plus one `reconcile-peers` for what those leave changed (peers, bgp-level leaves, group levels, dynamic groups) | a peer operation produces the peer and consumes the local address it binds; a peer that lets the kernel pick its source consumes every disturbed address, and nothing where none is disturbed; `reconcile-peers` consumes every peer the other operations produce and the local address of each peer it moves |

A decomposer receives a `DecomposeRequest`. It carries the transaction ID, the
config root name, the active and candidate JSON for that root, the diff, and the
addresses this commit takes off the host. `Further` adds the active and
candidate JSON of each further root. `Origin` says why the reload runs: it
applies a config that the operator chose, it ends a `commit confirmed` window
with the earlier config, or it restores the config before a rejected commit. It
also has the number of the open window, or 0. Only an in-process decomposer gets
it: the message to an external one has no key for it. The daemon-only subtree rule applies
to all these root values and the diff. The decomposer
returns a slice of `ConfigOperation` values. Each operation carries
its `Owner` field so the executor knows which plugin to contact for apply and
rollback.
<!-- source: internal/component/plugin/server/reload_tx.go -- buildTxInputs, marshalOperationRoot -->

An external decomposer cannot name further roots: its `config-operations` entry
has no key for them, Stage 1 refuses a key Ze does not know, and its message
carries its own root alone.
<!-- source: pkg/plugin/rpc/declaration.go -- DecodeDeclaration -->

An external decomposer receives the active section with its previous
`resolved` answers and the candidate section with its replacement answers.
The server uses the same schema for both snapshots. If only the answers
change, the section data stays identical and the diff carries the root and
the replacement answers. Other owners of that root see only their own
changes. If an owner supplies operations for any root, those operations
must also cover each owned root whose answers changed. The coordinator
refuses an incomplete plan before apply.
<!-- source: internal/component/plugin/server/reload_tx.go -- decomposeRoots, decomposeRoot -->
<!-- source: internal/component/plugin/server/config_tx_bridge.go -- subscribeOperationDecompose -->
<!-- test: internal/component/plugin/server/reload_projection_operation_test.go TestProjectedOperationSnapshots -->
<!-- test: internal/component/plugin/server/reload_projection_operation_test.go TestProjectionOperationCoverage -->

Decomposers are selective: `decomposeIfaceOperations` returns nil unless the diff
touches addresses or managed interface types. `decomposeBGPOperations` returns nil
unless the diff touches the peer section or this commit disturbs an address. A participant a decomposer produced no
operation for is carried by one coarse `section-apply` node, so it takes the
ordered path with everything else and is applied through the `config-apply`
callback it already implements.

A participant that owns operations gets no `section-apply` node, so its
decomposer covers the whole diff or a change is never applied. BGP's
per-peer operations name only the peers whose own body changed, or whose
import layer changed through a group or the bgp level. Another group's
hold-time in the same commit names no peer of theirs, and a bgp-level leaf
(`router-id`) or a dynamic group (a group-level template with no static peer)
names no peer at all, so `bgpResidualOperation` appends one `reconcile-peers`
operation whenever the bgp root with its static peer bodies taken out differs
on the two sides (`bgpPeerlessSkeletonChanged`: the bgp level, each group's
own leaves, the groups), however many peers the other operations cover, or
whenever a peer no other operation names resolves to different settings
(its bgp level, group name, group leaves and body, compared by
`collectBGPEffectivePeers`). It carries the candidate bgp root and consumes
every peer the other operations produce, so the graph runs it after them and
the peers they already moved are left as they are. The reactor applies it as a
full peer reconcile (globals, then dynamic groups, then peers) under the
operation's own journal, so the executor's per-operation rollback undoes it
with the rest of the commit. A diff whose only changes are peer bodies, each
named by a per-peer operation, carries no `reconcile-peers`.
<!-- source: internal/component/bgp/plugin/operation.go -- bgpResidualOperation, collectBGPEffectivePeers, bgpPeerlessSkeletonChanged -->
<!-- source: internal/component/bgp/reactor/operation.go -- ApplyConfigOperation -->
<!-- source: internal/core/bgp/configop/configop.go -- ReconcilePeers -->

Components that do not register a decomposer (DNS, telemetry, DHCP, OSPF, IS-IS,
static, RSVP-TE) are each one coarse node. Each `Participant` can declare
`IsRouting` and `RoutingPriority` (populated from `rib distance` by the server's
`buildTxInputs`, checked with `HasRoutingPriority`). `placeZone3Nodes` places
non-routing coarse nodes and decomposed starts in Phase 5a once Zone 2 address
operations complete. Today it orders them by participant name, which departs from the
design (section 3, "Apply order"). It then places Phase 5b routing nodes
grouped by owner in ascending `(RoutingPriority, ownerName)` order. A non-routing
operation that depends on a routing one, directly or through others, runs in the
group of the last routing owner it waits for (`zone3Groups`). An operation
that declares no resource kind counts as addressing, so Zone 3 nodes wait for
it. Each coarse node is ordered against the operations the other roots emit,
and not within itself.
<!-- source: internal/component/config/transaction/orchestrator.go -- Participant, Participant.HasRoutingPriority -->
<!-- source: internal/component/config/transaction/solver.go -- RoutingPrioritiesFromParticipants, TopologicalSortWithPriorities, placeZone3Nodes, verifyEdgeOrder, sectionNodePosition -->

### Graph construction and topological sort

`BuildOperationGraph` (in `depgraph.go`) takes the flat operation list and the
sorted constraint rules, and adds a directed edge two ways. It matches every
operation pair against every rule, and adds an edge when both selectors match
and the resource relation holds. It then pairs every `Produces` entry with every
`Consumes` entry naming the same resource, and adds the edge the two verbs ask
for. Duplicate edges (same from/to pair) are suppressed, whichever way produced
them.

`TopologicalSortWithPriorities` (and `TopologicalSort` when no routing
priorities apply, in `solver.go`) runs Kahn's algorithm on the graph, places
Zone 3 nodes into Phase 5a and Phase 5b, and validates edges with
`verifyEdgeOrder`. If all operations are emitted, the sort is complete. If some
operations remain, the graph holds a cycle and the transaction aborts with
`ErrOperationCycle`.

#### Zone 2 to Zone 3 management hook and Phase 5b routing stagger

`ManagementBoundaryIndex` computes the exact index after all Zone 1 stops and
Zone 2 addressing operations and before the first Zone 3 node. During
`OperationExecutor.Execute`, when the coordinator configured a
`ManagementApplyHook` (`TxCoordinator.SetManagementApplyHook`), the executor
invokes that hook once at `ManagementBoundaryIndex`. If the hook succeeds, it
returns an optional undo callback that the executor preserves on
`TxResult.ManagementUndo` so reload publication failure can also revert
management state. If the hook fails, the transaction rolls back Zone 1 and
Zone 2 immediately and skips every Zone 3 node.

Once execution enters Phase 5b (`RoutingBoundaryIndexWithInstances` and
onward), `OperationExecutor.Execute` spaces distinct `(owner, distance)`
routing buckets by `DefaultRoutingStagger` (1 second, configurable through
`SetRoutingStagger` and timed through `clock.Clock` via `SetClock`). The first
routing bucket starts immediately. Each subsequent distinct `(owner, distance)`
bucket waits only for the remaining part of the stagger interval measured from
the previous bucket's start timestamp. Multiple operations or VRFs sharing one
`(owner, distance)` bucket incur zero intra-bucket stagger. For newly
auto-loaded multi-VRF routing owners spanning multiple distance buckets,
`operationNodes` synthesizes one `SectionApplyBucketNode` per bucket and
passes its sorted `network-instances` to `RoutingActivateInstanceHook`
(passing `nil` so `routing-activate` sends exact `{}` on default and
single-bucket routers).
<!-- source: internal/component/config/transaction/orchestrator.go -- TxCoordinator.SetManagementApplyHook, TxCoordinator.SetRoutingActivateInstanceHooks, TxCoordinator.SetClock, TxCoordinator.SetRoutingStagger, TxResult -->
<!-- source: internal/component/config/transaction/solver.go -- RoutingBucket, InstanceRoutingPriorities, ManagementBoundaryIndex, RoutingBoundaryIndex, RoutingBoundaryIndexWithInstances -->
<!-- source: internal/component/config/transaction/executor.go -- DefaultRoutingStagger, ManagementApplyHook, OperationExecutor.Execute, OperationExecutor.ManagementUndo, waitRoutingStagger -->
<!-- test: internal/component/config/transaction/vrf_transaction_test.go TestPerVRFRoutingDistanceOrdering -->

#### Cycle detection

The owner's requirement is `docs/architecture/config/apply-ordering.md`, and
the solver implements it: the addresses a commit disturbs are removed with the
binder stopped and added again before it starts.

Address operations formed cycles until 2026-09-11. An IP swap (office and lab
trade 10.0.0.1 and 10.0.0.2) drew two rule edges for each address, one from the
uniqueness rule and one from a make-before-break rule that held the new address
on an interface until the old one left, and the four closed a cycle. The solver
relaxed it by dropping the cross-interface edges, which left both addresses on
the host for the duration of the swap.

That was make-before-break, and the requirement asks for the opposite order
(`apply-ordering.md`, "The five phases"). The rule is deleted, so a swap now
carries one destroy and one create for each address with a single edge between
them, and the graph has no cycle to break.

Nothing relaxes a cycle now. `TopologicalSort` answers `ErrOperationCycle` for
any graph Kahn's algorithm cannot finish, and the transaction aborts before
anything is applied.
<!-- source: internal/component/config/transaction/solver.go -- TopologicalSort -->

### Per-operation execution with settlement

The `OperationExecutor` (in `executor.go`) applies sorted operations sequentially
through per-plugin event callbacks. For each operation the sequence is:

1. **Arm settlement waiters** before emitting the apply event. For each
   `SettlementRule` matching the operation, the executor subscribes to the
   readiness event (namespace + event type + resource filter).

2. **Emit apply event** to the operation's owner plugin via
   `(config, operation-apply-<owner>)`.

3. **Wait for apply ack.** The owner responds with `operation-apply-ok` or
   `operation-apply-failed`.

4. **Wait for settlement.** Each armed waiter blocks until the matching readiness
   event arrives or the settlement timeout expires.

5. **Proceed to next operation** only after all settlement waiters for the
   current operation are satisfied.

#### Settlement waiter protocol

Settlement rules are registered as data via `RegisterSettlementRule`. Each rule
declares:

| Field | Purpose |
|-------|---------|
| `ID` | Unique rule identifier |
| `Operation` | `OperationSelector` matching which operations require this settlement |
| `Readiness` | `ConfigOperationReadiness{Namespace, EventType, Resource}` -- the event that signals completion |
| `ResourceFrom` | Which operation field supplies the resource value to match (`address`, `interface`, `peer`) |
| `Timeout` | Maximum wait time (capped at 60 seconds) |

The executor arms waiters before emitting the apply event so that readiness
events arriving during the apply callback are not missed. Each waiter subscribes
to the readiness event's namespace and event type via `gateway.SubscribeEvent`.
The waiter's callback checks both that the event payload carries the expected
`network-instance` (absent for `default`, matching `op.NetworkInstance` for
named instances) and that it contains the expected resource value (matched
against known keys: `resource`, `address`, `name`, `interface`, `peer` in the
payload JSON), so `(bgp, listener-ready)` wakes only the matching instance's
operation.
<!-- source: internal/component/config/transaction/executor.go -- armSettlementWaiters, payloadMatchesInInstance, payloadNetworkInstance -->
<!-- test: internal/component/config/transaction/vrf_transaction_test.go TestDisturbedAddressStaysInItsInstance -->

Examples from the codebase:

| Rule ID | Operation | Readiness event | Resource from | Timeout |
|---------|-----------|----------------|---------------|---------|
| `iface-add-address-settles-addr-added` | `add-address/address` | `(interface, addr-added)` | `address` | 5s |
| `iface-add-interface-settles-created` | `add-interface/interface` | `(interface, created)` | `interface` | 5s |
| `bgp-add-peer-settles-listener-ready` | `add-peer/peer` | `(bgp, listener-ready)` | `address` | 10s |

If a settlement timeout fires, the executor treats the operation as failed and
begins rollback.

### Operation verify phase

Before applying any operations, the executor runs a per-operation verify pass
over the DECOMPOSED operations. A coarse node is skipped: Phase 1 verified the
whole candidate config for its participant, and that participant registered no
`config-operation-verify` callback to ask again with.

For each operation in sorted order, it emits
`(config, operation-verify-<owner>)` and waits for `operation-verify-ok` or
`operation-verify-failed`. A single failure aborts the transaction. This is
separate from the full-config verify in Phase 1: Phase 1 validates the overall
candidate config, while operation verify validates each atomic operation in the
context of the execution order.

### Rollback ordering

When an operation apply, management hook, or settlement fails, the executor
rolls back all previously applied changes in reverse order with zero stagger:

1. **Per-operation reverse rollback and management undo.** Starting from the
   most recent applied operation, `rollbackApplied` undoes Zone 3 decomposed
   operations, invokes the management hook undo callback at the Zone 2 to
   Zone 3 boundary if the hook succeeded, and then undoes Zone 1 and Zone 2
   operations. For each decomposed operation, the executor emits
   `(config, operation-rollback-<owner>)` and waits for `operation-rollback-ok`
   or `operation-rollback-failed`.

2. **Broadcast full-config rollback.** After per-operation rollback completes,
   the orchestrator emits the standard `(config, rollback)` broadcast (section 2,
   Phase 3) so that all transaction participants can undo through their
   journals. This undoes coarse section nodes.

3. **Reverse-tier ack collection.** Rollback acks are collected in reverse
   dependency-tier order, as described in section 2.

This rollback order ensures that routing and binder changes undo first,
management changes revert ahead of Zone 2 address undo, and coarse journal
rollbacks restore remaining state.
<!-- source: internal/component/config/transaction/executor.go -- rollbackApplied -->

### Operation commit

After all operations execute and settle successfully, the executor sends a commit
event per unique owner via `(config, operation-commit-<owner>)`. Owners MUST
retain their original per-operation journals through this reversible commit and
the later whole-reload decision. The orchestrator then emits the standard
`(config, committed)` broadcast. Matching accepted `config-complete`, not inner
commit, permits journal release.

BGP's operation commit can refuse: when a modify-peer operation removed an
Established session's last accepting import policy, the commit checks that
session's admission budget and refuses once it is spent, so the executor rolls
the operation back. BGP's `config-complete` finalizes that import invalidation
on the source-policy owners before it discards the journal, and on rejection
settles any invalidation the journal did not undo. Either way the session's
paused input resumes, and only then: an undone invalidation keeps input paused
until this receipt. A transaction the orchestrator rolls back itself (an
operation apply failure, a refused operation commit) also sends its completion
owners `config-complete` with `accepted` false, once `Execute` has returned,
which is after the operation undo and the section restore (`completeRolledBack`
in `reload_tx.go`) (`docs/architecture/behavior/peer-lifecycle.md`,
"In-place import invalidation").

<!-- source: internal/component/bgp/plugin/register.go -- OnConfigOperationCommit, OnConfigComplete -->
<!-- source: internal/component/bgp/plugin/operation.go -- bgpOperationJournal, commitBGPOperations, completeBGPSourcePolicy -->

### Operation event types

All operation events live in the `config` namespace alongside the existing
transaction events. They are defined in
`internal/component/config/transaction/events/events.go`.

| Event type | Direction | Purpose |
|------------|-----------|---------|
| `operation-decompose-<plugin>` | Engine -> plugin | Decompose a root diff into operations |
| `operation-decompose-ok` | Plugin -> engine | Decomposition succeeded, includes operations |
| `operation-decompose-failed` | Plugin -> engine | Decomposition rejected |
| `operation-verify-<plugin>` | Engine -> plugin | Verify one operation before mutation |
| `operation-verify-ok` | Plugin -> engine | Operation verification passed |
| `operation-verify-failed` | Plugin -> engine | Operation verification rejected |
| `operation-apply-<plugin>` | Engine -> plugin | Apply one operation |
| `operation-apply-ok` | Plugin -> engine | Operation applied successfully |
| `operation-apply-failed` | Plugin -> engine | Operation apply failed |
| `operation-rollback-<plugin>` | Engine -> plugin | Roll back one or more operations |
| `operation-rollback-ok` | Plugin -> engine | Operation rollback succeeded |
| `operation-rollback-failed` | Plugin -> engine | Operation rollback failed |
| `operation-commit-<plugin>` | Engine -> plugin | Commit operations while retaining original undo until whole-reload completion |
| `operation-commit-ok` | Plugin -> engine | Operation commit succeeded |
| `operation-commit-failed` | Plugin -> engine | Operation commit failed |

### Plugin SDK callbacks

The SDK exposes operation callbacks and an acknowledged whole-reload completion
callback alongside the existing section transaction callbacks:

| SDK method | RPC name | Phase | Required |
|------------|----------|-------|----------|
| `OnConfigOperationDecompose` | `config-operation-decompose` | Planning | Only for decomposer plugins |
| `OnConfigOperationVerify` | `config-operation-verify` | Per-operation verify | Only for operation owners |
| `OnConfigOperationApply` | `config-operation-apply` | Per-operation apply | Only for operation owners |
| `OnConfigOperationRollback` | `config-operation-rollback` | Per-operation rollback | Only for operation owners |
| `OnConfigOperationCommit` | `config-operation-commit` | Per-operation commit | Only for operation owners |
| `OnConfigComplete` | `config-complete` | Whole-reload acceptance or completed original abort | Owners retaining operation undo through publication |
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- operation callbacks, OnConfigComplete -->

Plugins declare operation support in Stage 1 of the 5-stage startup protocol
via `ConfigOperations` in their registration, which lists the config roots
and operation types they handle.
`OnConfigComplete` automatically declares Stage-1 `config-completion` support.
<!-- source: pkg/plugin/sdk/sdk.go -- Plugin.Run -->

### Integration with existing phases

The operation graph extension does not replace the existing transaction protocol.
It is the apply path a coordinator with a planner takes, and the columns below
say what each phase does with and without one:

| Phase | No planner | Planner installed |
|-------|-----------|-------------------|
| Verify (Phase 1) | Full-config verify, all plugins | Identical -- unchanged |
| Plan | Skipped | Planner calls decomposers, then one coarse node per uncovered participant |
| Operation verify | Skipped | Per-operation verify in sorted order, decomposed operations only |
| Apply (Phase 2) | Full-diff broadcast to all plugins | Per-operation apply in sorted order with settlement; a coarse node takes the participant's section apply |
| Commit | `(config, committed)` broadcast | Per-owner `operation-commit` for decomposed owners, then `(config, committed)` broadcast |
| Rollback (Phase 3) | `(config, rollback)` broadcast | Undo original decomposed operations in reverse applied order, then restore dependent coarse sections; both use the fresh bounded rollback context, preserving inverse and section failures |
| Inner result | `(config, applied)` or `(config, rolled-back)` | Same result notifications; successful operation journals remain reversible |
| Whole-reload acceptance | Existing retirement notifications | Acknowledged `config-complete` for declared owners, then existing retirement notifications |
<!-- source: internal/component/config/transaction/orchestrator.go -- runOperationPath -->
<!-- source: internal/component/plugin/server/reload_tx.go -- completeBatches -->

Transaction exclusion (section 6), section journals (section 7), persistence
pointers (section 2), failure codes (section 12), and recovery (section 13) still
apply. Whole-reload acceptance (section 2) owns operation-journal finalization;
an operation commit alone is not irreversible.
<!-- source: internal/component/plugin/server/reload_tx.go -- finishWithLock -->
