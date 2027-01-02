# Spec: commit-return-is-never-refused

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P0 |
| Subsystem | config-cli |
| Release reason | `commit confirmed` is the way back for an operator who cuts himself off. Today a router that started with a fault in one service does not come back |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Ze starts with a configuration that has a fault in one service: it leaves that service out and reports it. An operator corrects something with `commit confirmed` and loses his connection. The time runs out, and Ze brings the earlier configuration back. It loads and checks that configuration as if it were a new one, so the same fault refuses it. Ze tries eight times in about two minutes, reports `doctor-commit-window-stuck`, and keeps the trial. The router stays out of reach.

A commit that fails late has the same hole. A plugin can refuse the configuration from before the commit. The way back then stays pending, each later commit first tries it again, and no commit works until Ze restarts.

**The rule of this spec: a return to an earlier configuration is judged as a start, not as a commit.** What a start leaves out or reports, a return leaves out or reports, in the log and in `ze doctor`.

**The name of this spec promises more than it does.** Four things still stop a return:
1. A configuration that a start itself would refuse.
2. A dataplane that cannot apply it.
3. A fault in `vpn ipsec`, while the trial runs IPsec. Without this exception the traffic of the tunnels could leave in the clear. See "IPsec that a return would leave out".
4. A plugin of somebody else that refuses at `config-verify` what its own start accepts. This holds for a commit that fails late too. See Known Limitations.

**Proven on 2 January 2027 through the real daemon:** `test/draft/plugin/commit-confirmed-returns-to-a-started-config.ci` is red at its second `has 1.2.3.4`, because the router-id stays 5.6.7.8. Its control `commit-confirmed-returns-control.ci`, the same without the `web` block, is green in the same run.

### Every way back

| Way | Today | After |
|-----|-------|-------|
| `commit confirmed` runs out, `commit abort`, `commit monitored`, the web editor | A reload with the cause `revert`. Can be refused | Judged as a start, with the exceptions 3 and 4 |
| A commit that fails late, one of the fleet hub included | The cause `rejected`. Runs no loader and no check of the engine, but a plugin can refuse | Judged as a start, with the exception 4. It loads nothing, so it leaves nothing out |
| A restart with an open window | Goes back before the configuration is read, so it is a start already | No change |
| `rollback`, `ze signal reload`, a configuration that the fleet hub pushes | Somebody chose it: a new commit, refused whole | No change |
| A filter restore | Its own path | Not in this spec |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/transaction-protocol.md` - the causes of a reload, and the way back of a commit that fails late
  → Constraint: everything is checked before anything is changed. A return skips only the checks that a start does not have
- [ ] `docs/architecture/core-design.md` - what a start leaves out, and what it refuses
  → Decision: "Ze always starts" (2026-11-26) keeps the strict reload. This spec asks for one exception, the return
- [ ] `docs/architecture/api/process-protocol.md` - `config-verify` and its `origin`
  → Constraint: the key is optional on the wire, so a plugin that does not know it goes on working
- [ ] `docs/architecture/hub-architecture.md` - what the hub checks and applies around the plugins
  → Constraint: interfaces, then SSH, then routing, on a return too
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - how the engine ends
  → Constraint: the traffic of a configured tunnel goes through the tunnel or is dropped

**Key insights:**
- Five places refuse a return, one after the other: the loader of the hub, the checks of the hub, the verifiers of the engine, the BGP loaders that read the file again, and the plugins. "The way of the proof test" lists them. A late failure meets only the plugins
- The reload already knows that it is a return (`ReloadOrigin.Cause`), and the interfaces and BGP already act on it. The loaders and `config-verify` do not get it
- At least two plugins on `main` refuse at `config-verify` what their own start accepts: `ike` and, since 659fecd46f, `firewall`

## Current Behavior (MANDATORY)

**Source files read:** (at 659fecd46f)
- [ ] `internal/component/config/loader.go` - `LoadConfigForStart` leaves out a service block with a fault and a feature that does not fit the dataplane. `LoadReloadConfig` refuses the whole text for both, and for two services on one port
  → Constraint: `LoadReloadConfig` also keeps the password verifiers and leaves the syslog outputs alone. A return needs both
  → Constraint: a load that publishes nothing (`ReadConfigForStart`) skips the overrides of the environment too, so a return cannot use it
- [ ] `cmd/ze/hub/main_reload.go` - `parseReloadConfigText` calls `LoadReloadConfig` for every cause, because `load()` gets no context. `runReloadContext` has the context, and then runs the checks of the table below
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig` gives the verifiers no previous tree on a return, and still runs `RunCandidateVerifiers`, `reactor.VerifyConfig` and `VerifyPluginConfigMapTransition`
- [ ] `internal/component/plugin/server/reload_compensation.go` - `restoreReload` sends `config-verify` with the earlier configuration, and `retryReloadCompensation` runs first in each later reload
- [ ] `internal/component/config/transaction/reload_origin.go` - the causes `revert` and `rejected`
- [ ] `pkg/plugin/rpc/types.go` - `VerifyOrigin` says who commits and from where, and not that this is a return
- [ ] `internal/component/ike/engine/config_verify_commit.go` - `verifyIPsecCommit`. Its clear case is `refuseImplicitDiscard`: Ze starts without the leaf `unmatched`, a trial sets `unmatched bypass`, and the return "turns on the discard without saying so"
- [ ] `internal/component/ike/engine/engine_end.go` - `rulesAtEnd` takes the rules out when the daemon says `removed`, and keeps them at a restart and a failure
- [ ] `internal/component/firewall/engine.go` - a commit refuses a pattern that matches none of the packets of a selected interface, and a start loads the rules and reports it
- [ ] `cmd/ze/hub/daemon_user.go` - `verifyDaemonUser` lets the user pass that the start ignored
- [ ] `internal/component/engine/engine.go` - `BeginTrialReload` leaves an optional subsystem down on a revert when it was down before the trial
- [ ] `internal/component/bgp/config/loader_create.go` (418-510) - `createReloadFunc` and `createInstanceFileReloadFunc` read the staged file again and call `LoadConfig`, which refuses the whole text for one fault, on a return too. They ask `ran` only after that load, for the peers that cannot be used
  → Constraint: `LoadConfig` also publishes the syslog outputs and hashes the passwords again. The load of a return leaves the syslog outputs alone
- [ ] `internal/component/bgp/reactor/reactor_api.go` (1243-1375, 1904-1912) - `VerifyConfig` and `peerDiffCount` load the peers through `loadPeersFullOrTree`. On a router with a configuration file that is the file, and not the tree that the hub loaded, so a fault in any service refuses the return here. `VerifyConfig` then checks the dissemination, the size of the OPEN, the created peers and the import policy
- [ ] `internal/component/bgp/reactor/operation.go` (45-112, 634-700) - to add or modify a peer, in the default instance or a named one, reads the file, and so does the reconcile of the default instance. The reconcile of a named instance reads the tree of its operation, and to remove a peer reads no configuration. Nothing in these ranges asks whether this is a return
- [ ] `internal/component/bgp/reactor/source_policy_relax.go` (56-150) - refuses a looser import policy for an established session without Route Refresh, for a configured and a dynamic peer. It does not ask whether this is a return. A change that restarts the session passes
- [ ] `internal/component/vpp/register.go` (122-185) - `config-verify` checks the settings, the start method, the start from memory, and whether the running VPP can be stopped when the configuration needs another one. No check in this range asks whether this is a return. A configuration without VPP, or with VPP disabled, skips the two checks of the start

**What the hub refuses, and whether a return can meet it.** A trial passed the same checks against the same running servers, so it cannot have changed what they protect.

| Refusal of `runReloadContext` or its loader | Can a return meet it? | Result |
|---------------------------------------------|-----------------------|--------|
| Other external plugins are declared, another local CA, another `rib to` of a running endpoint | No. The trial was refused if it changed one | No change |
| Other login settings of a running looking glass or gNMI server | No, for the same reason | No change |
| A kernel capability is missing | Only when the kernel changed after the start. The start has the same check | Stays a refusal |
| The `pki` block cannot be prepared | Not compared with the start | Phase 4 compares it |
| Two services on one port | Yes. A start leaves the service down | Phase 4 |
| A web certificate that does not resolve | No after phase 1: the block is left out before this check | Phase 1 |
| A looking glass certificate or transport | Yes. A start leaves the entry down | Phase 4 |
| The next-hop names of the looking glass | Yes. A start serves without them and reports it | Phase 4 |
| A source access list that does not parse | Yes | Phase 4 |
| A managed listener that cannot be prepared | Yes | Phase 4 |

**Behavior to preserve:**
- A commit, `ze signal reload` and `ze config validate` refuse what they refuse today, with the same words
- The stored text of the earlier configuration comes back byte for byte, with the service that Ze leaves out
- A return that the dataplane refuses: eight tries, `doctor-commit-window-stuck`, and a restart that goes back

**Behavior to change:** a return that only the rules of a commit refuse goes through.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The load of a start | `internal/component/config/loader.go`, `LoadConfigForStart`, `excludeInvalidServiceBlocks` | Leaves out what cannot be served and records it | Extends: a return loads with the same exclusions, and no second list of them exists |
| The cause of a reload | `internal/component/config/transaction/reload_origin.go`, `ReloadOrigin` | Tells the interfaces that this is a return | Extends: the loader, the checks of the engine, `config-verify` and the hub read the same value |
| The return of BGP | `internal/component/plugin/server/reload_compensation.go`, `beginConfigReturn`; `internal/component/bgp/reactor/reload_tree.go`, `LoadsWhatRan` | The BGP engine accepts an earlier configuration that it refuses in a commit | Extends: its rule becomes the rule of Ze, and it also chooses the load of the BGP loaders |
| The BGP loaders that read the file again on a reload | `internal/component/bgp/config/loader_create.go`, `createReloadFunc` and `createInstanceFileReloadFunc` | Each loads the staged file with the strict rules of a commit, on a return too | Extends: a return makes both load with the exclusions of a start, and `ran`, which they have already, says that it is a return. A commit keeps the strict rules |
| The registration of a service block | `internal/component/config/service_blocks.go`, `RegisterServiceBlock` | Says which blocks a start may leave out | Extends: a block can say that to take it away lets traffic out in the clear. `ike` says so |
| A closed block | `internal/component/config/service_blocks.go`, `RegisterClosedBlock` | Keeps a block with a fault in the tree, because its reader does nothing with it | Does not apply: the IPsec engine cannot run on a block with a fault |
| How the IPsec engine ends | `internal/component/ike/engine/engine_end.go`, `rulesAtEnd` | Keeps the rules at a restart and a failure, and takes them out when `vpn ipsec` is deleted | Does not apply: see "IPsec that a return would leave out" |
| No previous tree on a return | `internal/component/plugin/server/reload.go`, `reloadConfig` | The verifiers run, and compare with nothing | Replaces: they do not run on a return |
| The origin of a commit | `pkg/plugin/rpc/types.go`, `VerifyOrigin` | Goes to each plugin with `config-verify` and `config-operation-verify` | Extends: one key |
| Broken plugin recovery | `docs/architecture/config/transaction-protocol.md`, "Broken Plugin Recovery" | Starts a plugin again, once, with the whole configuration at Stage 2 | Does not apply: a plugin that refuses is not broken, and the restart that exists gives it the running configuration, which is the trial |
| The report of a service that is down | `cmd/ze/hub/service_not_started.go`, `doctor-service-not-started` | Reports what a start left out | Extends: a return reports there too, and replaces what the start reported |
| The revert of an optional subsystem | `internal/component/engine/engine.go`, `BeginTrialReload` | Leaves PPPoE down on a revert, when it was down before the trial | Extends: phase 4 applies the same rule to the services of the hub |
| The earlier configuration at a start | `docs/architecture/hub-architecture.md`, "Starting from an earlier accepted configuration" | Runs when a start refuses the text | Does not apply: a return has its earlier configuration already |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it. One exception, for the text of a pushed file: a fault in one service refuses that text whole, and Ze runs the stored configuration, which is there to run (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). The wording of this exception is the main session's, not Thomas's." | departs | A return is a reload, and this spec makes it the exception. The reason of the row is the reason of the exception: the operator must reach the box. C-1 |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch. One exception, for the text of a pushed file: such a mismatch refuses that text whole, by the verdict of a commit, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). The wording of this exception is the main session's, not Thomas's." | departs | On a return the feature stays off and is reported, as at a start. C-1 |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting. A web server whose certificate name does not resolve is not started. The looking glass is judged one `server` entry at a time: an entry that says `tls true` with no certificate to present stays down, every entry that asks for TLS stays down when the named certificate does not resolve, and the other entries serve. Each is reported with its fix by an error line in the log under a doctor code and by `ze doctor`. A reload whose config cannot be served stays refused. This supersedes the start half of the row of 2026-11-23 above, which says a `tls true` entry "is refused at start": at start that entry stays down and the others serve, and at reload the config is still refused. Thomas's words, as voice-transcribed: "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; "reload stay refused"; "Should only that endpoint stay down while the others serve: yes". One exception, for the text of a pushed file: a web server, a looking glass or a managed listener of the plugin hub whose certificate cannot be presented refuses that text whole, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). The wording of this exception is the main session's, not Thomas's." | departs | The same exception, for the listeners. C-1 |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-01 | "A commit or a reload that fails leaves everything as it was, so everything is checked before anything is changed. Thomas said (typed): "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required". The rest of this row is the main session's reading, not his words: the rule holds for the kernel, VPP and every plugin, a plugin that the commit starts included; a check has no side effect, so a further pass is added where one pass cannot see everything; and a failure during the apply is undone to the same state" | departs | A return skips the checks that only a commit has, because its configuration ran before. Each check that a start has too still comes before the first change. The purpose of the row stays: a return is what puts things back as they were. C-1 |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails, and ze starts without it under `doctor-plugin-stopped`; a written block, a hard dependency, a `fatal` policy and every reload stay fail-closed" | agrees | A return drops no plugin. One that refuses stops the return |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2026-04-07 | "Plugins apply a configuration change in the order they depend on each other" | agrees | A return keeps the order of a reload |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | The row above superseded it for the start, and the departure of the return is recorded there. Commit, reload and validate keep the one verdict |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold the boot" | agrees | A return leaves out what a start may leave out. No essential service registers a block for that, and a refusal starts no plugin again |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | No restart, no new declaration and no recovery mode |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "essential services are still never left out or cut down" | agrees | A return loads as a start does. A policy route with a fault is never left out, so it stops the return |
| `docs/architecture/core-design.md` | Design decisions | decision of 2027-01-01 | "goes through the tunnel, or Ze drops it" | agrees | A return that would leave out `vpn ipsec` while IPsec runs is refused, so no rule of a tunnel goes. What a boot does with such a fault is a defect, and spec-ipsec-holds-at-a-boot owns it (AC-2) |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision of 2026-12-31 | "Ze runs with a fault only when it has nothing better to run." | agrees | On a return Ze has nothing better: nobody confirmed the trial |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "requires a confirmed commit with automatic rollback" | agrees | This spec makes that rollback work |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | The load of a return is the load of a start, so the protection holds |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2027-01-01 | "the same interval and loss limit decide its rollback" | agrees | `commit monitored` ends in the same return |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A commit that holds such a route is still refused." | agrees | On a return only the peers of the route stay down, as at a start |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "govern configuration apply order on boot, recovery and live commits" | agrees | A return keeps the order |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2027-01-01 | "ignores the setting and reports it" | agrees | So does a return to it |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused." | agrees | A commit, yes. A return is the "another way" of the same row, and Ze handles it. Today the check already compares a return with nothing |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No new operation |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2027-01-01 | "never leaves in the clear" | agrees | As the row of `core-design.md` |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | A return installs the earlier certificate in the same way |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "never to read that component's config" | agrees | The cause travels in the context and in the message |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process" | agrees | A return starts and stops the process only where a commit would |
| `docs/architecture/iface/logical-name-resolution.md` | Design decisions | decision of 2027-01-01 | "is refused, with the `mac match` command to enter" | agrees | What a start does with such an entry, a return does |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2027-01-01 | "no setting is added to it" | agrees | No setting is added at all |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "never its whole candidate snapshot" | agrees | A return is no commit of a session |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "default-on and compile-out-able" | agrees | No feature is added. A build without `ze_ike` compiles |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | No interop suite is added |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "refuse the restore before publication" | agrees | A filter restore keeps its path |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "refuse to start Looking Glass unless auth-mode" | agrees | It stays down on a return too |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in." | agrees | A listener with no credential stays down on a return |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "Ze refuses the configuration when it names none" | agrees | Such a server never serves. On a return it stays down, as at a start |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "must declare an explicit disposition" | agrees | A rule without one stops a start, so it stops a return |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries" | agrees | The firewall is never started again, so its learned entries stay |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "via SDK `StatePut`" | agrees | A plugin that is started again keeps its stored state |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "does not start until its list is downloaded" | agrees | A return waits for the list as a start does |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision of 2026-09-18 | "We will not wait for peers to have sent us EOR for sending ours." | agrees | The return of BGP does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2027-01-01 | "Drift is checked periodically" | agrees | After a return the intended state is the earlier one |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "declarative through configuration editing and `commit`" | agrees | No command is added |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "completes its value from that declaration" | agrees | No key is added to a command |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "stays unchanged" | agrees | No command is added |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-31 | "a command that no operator gave" | agrees | A return that time starts sends nothing to a server |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "never reads or uses `resolv.conf` at runtime" | agrees | A return reads no file of the system |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "as a dependency its own registration declares" | agrees | A return loads the dependencies that a start loads |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop" | agrees | No message is built in another way |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a" | agrees | No route is rebuilt in another way |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further" | agrees | No attribute is touched |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Toward an IBGP neighbour without LLGR" | agrees | No attribute is touched |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful" | agrees | No syntax changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "the families implemented are the same in both side" | agrees | No family is touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "owes no order between different prefixes" | agrees | No order of routes is added |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Accepted routes incur no work" | agrees | No path of a route is touched |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "is never rewritten or stripped" | agrees | No attribute is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "is an ordinary bus endpoint" | agrees | It gets the treatment of any other plugin |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | decision of 2026-12-29 | "is shown with what follows a secret keyword hidden" | agrees | The reports of a return use the text of a start |
| `docs/architecture/appliance/ota-push.md` | Design decisions | decision of 2026-12-31 | "refuses another one until it reboots" | agrees | Updates are not touched |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only." | agrees | Updates are not touched |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR" | agrees | Updates are not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2027-01-01 | "VPP stops when Ze stops" | agrees | No start or stop of VPP is added |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | No alarm is added |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | The fleet interface is not touched |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "has every metric of its kind, always" | agrees | No metric is added |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC4301-5-1] [MUST] If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded (§5)" | agrees | The return to a configuration with the discard puts that discard back |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it" | agrees | A commit still fails. The return is in the departure above |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not" | agrees | What VPP cannot do, its start refuses too |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs" | agrees | Filters are not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop" | agrees | Filters are not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged`" | agrees | Filters are not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit" | agrees | Filters are not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "{ statement <name> { rule <name> { set" | agrees | Filters are not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only" | agrees | Filters are not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze" | agrees | Filters are not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own" | agrees | Superseded on 2026-12-14. No `mandatory` value is read or added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory`" | agrees | Superseded on 2026-12-14. No management-only mode is added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | The lock of the reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that" | agrees | The lock of the reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition," | agrees | On a return such a peer stays down and is reported, as BGP does today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries" | agrees | The plan of a return in BGP does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and" | agrees | No syntax changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow" | agrees | No route is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin`" | agrees | Profiles are not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may" | agrees | Filters are not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a" | agrees | Sessions are not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a" | agrees | A return never leaves a policy route out either |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale" | agrees | No route is touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured" | agrees | A return keeps this order |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in" | agrees | A return keeps this order |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting" | agrees | SSH waits for nothing new |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts" | agrees | A return keeps the gap of one second |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing" | agrees | A return keeps this order |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve" | agrees | A return does what a restart with the same configuration does |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass" | agrees | Phase 4 takes the certificate through the same function |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "In `open` mode the RFC" | agrees | The transport of an entry does not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops" | agrees | Events are not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23" | agrees | A script that is started again is spawned in the same way, with the same grant |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a" | agrees | A return always has a daemon |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike`" | agrees | It stays in the daemon |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local" | agrees | A peer whose address a return takes away becomes dormant |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening" | agrees | No route is touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement" | agrees | No route is touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface" | agrees | No route is touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is" | agrees | BGP is not touched |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision of 2026-12-31 | "A valid pushed file runs" | agrees | A pushed file is not a return |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning" | agrees | The fleet web pages are not touched |
| `docs/architecture/iface/logical-name-resolution.md` | Design decisions | decision of 2027-01-01 | "A protocol names an interface" | agrees | A return adds no name |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values" | agrees | Groups are not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a" | agrees | Groups are not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of" | agrees | Groups are not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above" | agrees | Groups are not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an" | agrees | Groups are not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore," | agrees | A filter restore keeps its path |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker" | agrees | The marker is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie" | agrees | Logins are not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under" | agrees | Logins are not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC" | agrees | Logins are not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no" | agrees | Logins are not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and" | agrees | No name changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a" | agrees | An entry that needs TLS and has no certificate stays down |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows" | agrees | The same |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "The daemon's own web editor" | agrees | A return discards no pending change |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "`discard session <id>` writes an" | agrees | A return discards no pending change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the" | agrees | The stored text comes back as it was |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups" | agrees | The stored text comes back as it was |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line" | agrees | The editor is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never" | agrees | The parser is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "`ze config edit -f` refuses" | agrees | The editor is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP" | agrees | No syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the" | agrees | A start refuses it too, so a return cannot bring it |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an" | agrees | A return applies the overrides as a reload does |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their" | agrees | No setting is added |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "The precedence order in the" | agrees | A return applies the overrides as a reload does |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable (with" | agrees | The file does not change |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well" | agrees | A return leaves the syslog outputs alone |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under `system { log { ... } }`" | agrees | A return leaves the syslog outputs alone |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "`system { log { syslog { ... } } }` supports" | agrees | A return leaves the syslog outputs alone |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "modifies an existing config line" | agrees | No display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered" | agrees | No display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on" | agrees | A return opens no listener that a start keeps down |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give" | agrees | A listener with no credential stays down on a return |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not" | agrees | No route is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries" | agrees | No route is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is" | agrees | The bus is not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "pipe operation works on the answer of the command before it." | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is" | agrees | A return restarts no daemon |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "output, a record holding scalar" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family`" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`," | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally. Ze" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "`peer` vs `address` field names" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "keys declares one default selector:" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "Every command declares, for each" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "On `show bgp` and `show bgp rib`," | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "The one word typed after" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp peer` answers the" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "table`, the state cell of each peer of `show" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "names the configured peer in" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and" | agrees | The key `return` is one plain word |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "Thomas said (voice-transcribed) “we also" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `name`" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements" | agrees | That is a commit of routes, not of a configuration |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering" | agrees | No syntax changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their" | agrees | No lookup is added |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives" | agrees | No lookup is added |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow" | agrees | No interop test changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper" | agrees | No interop test changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate" | agrees | No gate changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server" | agrees | Logins are not touched |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-17 | "R in YY.WW.DR is the" | agrees | Updates are not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval" | agrees | Drift checks are not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "`fib-kernel` `AF_MPLS` and `fib-vpp` (IP" | agrees | Drift checks are not touched |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one" | agrees | Drift checks are not touched |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "remove order from policy route" | agrees | The stored order comes back |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured" | agrees | Lists are not touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-29 | "When next-hop self resolves to" | agrees | No route is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable`" | agrees | No route is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for" | agrees | The bridge is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated" | agrees | No route is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | The bridge is not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "Ze starts VPP directly from" | agrees | The start of VPP is not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "A preloaded wrapper answers the" | agrees | The start of VPP is not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "A build of Ze without" | agrees | The build is not touched |
| `docs/architecture/vpp-direct-start.md` | Design decisions | decision of 2026-12-31 | "One program is on the" | agrees | The build is not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply" | agrees | The fleet interface is not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose the following rule" | agrees | The fleet interface is not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "When a critical alarm becomes" | agrees | The fleet interface is not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "For Force complete on a" | agrees | The fleet interface is not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Add the device" | agrees | The fleet interface is not touched |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "Every metric of Ze's own" | agrees | No metric is added |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The Netdata-compatible metrics keep the" | agrees | No metric is added |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The first row above is" | agrees | No metric is added |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The name from the configuration" | agrees | No metric is added |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "A label holds only values" | agrees | No metric is added |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "beside a total, because Prometheus" | agrees | No metric is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "The 2026-12-12 `policy` root protection" | agrees | `policy` is never pruned on a return. The earlier configuration is the one that returns |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny," | agrees | A commit, yes. On a return, what a start does with such a rule decides |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a" | agrees | A service without its source address stays down or stops the return, as at a start |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the" | agrees | The same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server." | agrees | A return contacts only what the configuration names |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze" | agrees | On a return such a peer gets what it gets at a start |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public" | agrees | Completion is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds" | agrees | No syntax changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash" | agrees | No schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the" | agrees | No schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives" | agrees | No schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BGP BFD leaves (`strict`, `hold-down`," | agrees | No schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across BGP," | agrees | No schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached" | agrees | Pending changes are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by" | agrees | Pending changes are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set`" | agrees | Pending changes are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the" | agrees | Pending changes are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs" | agrees | The editor is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source" | agrees | The service checks its lists itself. One whose lists do not parse stays down on a return |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel" | agrees | The firewall keeps them |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "`policy { address-group <name> }`" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "One keyword, `none`, may stand" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The row above that begins" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group`" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and" | agrees | No limit is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group `url` accepts" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes`" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`invert yes` applies to `cidr`," | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "{ address-pair-group <name> { pair" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Add `external` as a 6th" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above" | agrees | Groups are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure" | agrees | No schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed" | agrees | No schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "The shared draft of the" | agrees | Pending changes are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no numbers:" | agrees | Pending changes are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell what" | agrees | A return asks nothing, because nobody is there. Its meaning is clear |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved, and" | agrees | Pending changes are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an entry" | agrees | Pending changes are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "`discard saved all` clears a" | agrees | Pending changes are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "`discard force <path>` confirms a" | agrees | Pending changes are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that clashes" | agrees | Pending changes are not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The commit window ends without `commit accept`, or `commit abort` is typed: a reload with the cause `revert`
- The hub gives up a reload after the plugins applied it: `restoreReload`, with the cause `rejected`

### Transformation Path
1. The hub puts the cause into the context, as today, and now gives it to the loader as well
2. The loader reads the earlier text with the exclusions of a start, and with the password verifiers and the syslog outputs of a reload
3. The hub gives the set of left-out blocks to each reader that a start gives it to, and this set replaces the one of the start: the report, the resolver of the listeners, the mark of SSH, the archive, the metrics listener, and the record of what the start left out. A later commit that is accepted empties it. In phase 4 the hub also judges its own services one by one: one that cannot be served goes down and is reported
4. The engine does not run the candidate verifiers, the in-process verifiers or `reactor.VerifyConfig`
5. `config-verify` goes to each plugin, because a plugin prepares its apply there. The message says that this is a return. The BGP operations read the file again with the exclusions of a start
6. A plugin that still refuses stops the return
7. The plugins apply, and the earlier configuration is in force

### The way of the proof test

The first configuration has a web server with the certificate `no-such-cert`. The trial has no web block and another router-id. Read at 659fecd46f, not run.

| # | Place | Today | After phase 1 |
|---|-------|-------|---------------|
| 1 | The window ends, stages the earlier text, and starts a reload with the cause `revert` | Passes | Passes |
| 2 | `parseReloadConfigText`: the external plugins and the local CA | Passes, nothing of them changed | Passes |
| 3 | `LoadReloadConfig` in the hub | **Refuses** `no-such-cert` | Leaves the web block out |
| 4 | The checks of `runReloadContext`: ports, kernel, `rib to`, login settings, `pki`, source access, looking glass, web certificate, managed listener | Not reached | Pass: the tree has SSH on one port and no web block |
| 5 | The candidate verifiers of the engine | Not reached | Pass on the tree without the block |
| 6 | `reactor.VerifyConfig`, which reads the file through `createReloadFunc` | Not reached, would **refuse** | Passes: the loader leaves the block out |
| 7 | The in-process verifiers of the plugins | Not reached | Pass on the tree without the block |
| 8 | The BGP plugin: the count for its time budget, and the verify and the apply of its operations, which read the file | Not reached, would **refuse** | Pass, by the same loader |
| 9 | `ApplyConfigDiff` and the running tree | Not reached | The router-id is 1.2.3.4 again |
| 10 | The listeners and the archive | Not reached | No web server was started, so none is moved |
| 11 | The staged text becomes the stored one, as it is | Not reached | The file has `1.2.3.4` and `no-such-cert` |
| 12 | The report, and the end of the window | Not reached | `doctor-service-not-started`, once |

With the loader of the hub alone, the test stays red at place 6, with "reactor config verify: parse config". Phase 2 skips place 6, but place 8 stays, so the BGP loaders belong to phase 1.

### IPsec that a return would leave out

`vpn ipsec` is a service block, so a start leaves the whole block out for one fault in it. Ze starts that way, a trial corrects the fault, and the tunnels come up. A return that leaves the block out again would take the rules of the running tunnels away, and their traffic could leave in the clear.

**The rules cannot simply stay. Read in the code:**
1. The daemon has no word for "left out". The plugin gets `vpn` as an empty block in `config-verify` and `config-apply`, which stops every peer, and after that the `bye` with the reason `removed`. Both say that the operator deleted IPsec, and `rulesAtEnd` then takes the rules out.
2. To keep them needs a new word in both messages, and a second path through the apply of the engine.
3. The rules that stay would be those of the trial, and no engine would run. A trial with `unmatched discard` would go on dropping the operator's own traffic after the return.
4. When the operator then deletes `vpn ipsec`, the running configuration does not have the block. Nothing changes, no engine starts, and nobody takes the rules out.

**So such a return is refused, as today.** The condition: the load leaves the block out, and the running configuration has it, or the plugin that serves the block runs. The registration of the block says that to take it away lets traffic out in the clear, so neither the hub nor the loader names IPsec.

**Does the running configuration hold the trial at that moment? Read in the code:**
1. Yes, at the first try and at each retry after a refusal. `diskConfigLoaders` asks `GetConfigTree` again at each load, and a reload calls `SetConfigTree` only after everything applied. A return that is refused before that leaves the trial there.
2. No, after a return that applied, failed late, and could not be undone. The earlier configuration is there until `retryReloadCompensation`, which runs after the loader. The answer is still right: that return passed this check before, so it kept the block, or the trial did not have it.
3. No, when a defect in Ze stopped the apply of the trial. The window opens all the same, and the tree from before the trial can still be there while the engine has the tunnels up. The second half of the condition is for this case.

Phase 1 reads whether that plugin can run without its block. If it can, the second half asks it for its tunnels.

| What | Result |
|------|--------|
| The tunnels and the rules | The trial runs whole. Each tunnel keeps its SA, and no rule changes |
| The operator | `doctor-commit-window-stuck` names the fault in `vpn ipsec` and its fix. He stays cut off if the trial cut him off |
| The next commit | As after each return that failed: every commit is refused, except `commit confirmed <seconds> force` of the same user. `docs/guide/config-editor.md`, "Commit Confirmed", says how to end the window |
| A restart of Ze | Goes back to the earlier configuration, without IPsec. After a planned restart the old rules stay and drop. After a boot of the machine the traffic leaves in the clear: that is a defect of the start, and spec-ipsec-holds-at-a-boot owns it (its AC-2) |
| A trial without `vpn ipsec` | The return goes through. No rule is in force that it could take away |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Hub to loader | The cause of the reload | No |
| Reactor to BGP loader | `ran`, which the loaders have already | No |
| Engine to plugin | The key `return` in the `origin` of `config-verify` and `config-operation-verify` | No |

### Changed-Wire Census

The `origin` of both callbacks gets one key, `return`: a boolean, left out when it is false. It says that the configuration ran before and that Ze goes back to it. A plugin MUST NOT refuse such a configuration for a rule that its own start does not have.

**Search evidence:** `VerifyOrigin`, `config-verify` and `config-operation-verify` in `internal`, `pkg`, `cmd`, `test` and `docs`, every language. Control: the key `session-route`, whose writer is `ToVerifyOrigin` and whose reader is `SessionRouteFor`. No shell or Python file decodes `origin`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `origin` | writer | `internal/core/sourceaccess/commit_guard.go`, `ToVerifyOrigin` | Builds the origin of a commit | Preserved: a commit never carries the key |
| `origin` | writer | `internal/component/plugin/server/reload_tx.go` and `verify_only.go`, `SetVerifyOrigin` | They give an origin to the coordinator | `reload_tx.go` sets the key from `ReloadOrigin`. A verify alone is never a return |
| `origin` | writer | `internal/component/config/transaction/orchestrator.go`, `executor.go`, and `cloneVerifyOrigin` | Carry it to both callbacks | The copy carries the key |
| `origin` | writer | `internal/component/plugin/server/config_tx_bridge.go`; `internal/component/plugin/ipc/rpc.go`, `SendConfigVerifyWithOrigin` | Encode it for a plugin | Preserved |
| `origin` | reader | `pkg/plugin/sdk`, `OnConfigVerifyWithContext` | Decodes it in Go | Preserved: the type is an alias |
| `origin` | reader | `internal/component/ike/engine/register.go`; `internal/component/firewall/engine.go` | The first ignores it, the second reads it for its warnings | Both read the key |
| `origin` | reader | `internal/plugins/static`, `policyroute`, `ospf`, `isis`, `internal/component/iface`, `bgp/plugin`, `vpp` | Read it for the warning about the route of the session | Preserved. A return had no origin until now, and has one with this key alone: R-2 |
| `origin` | reader | A plugin of somebody else, in any language | `docs/plugin-development/protocol.md` | Ignores a key that it does not know |

### Integration Points
- `confirm_window.go` and `restoreReload` - already set the cause. They do not change

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | A return keeps the way of a reload |
| No unintended coupling (components stay isolated) | Yes | One value, no import |
| No duplicated functionality (extends existing, does not recreate) | Yes | One load for a return, which the hub and the BGP loaders share |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No path of a packet |
| Registration over hardcoding, outbound | Yes | The hub names no plugin. What IPsec needs is in its registration |
| Registration over hardcoding, inbound | Yes | No list learns a name |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No plugin with `HoldsBoot` refuses at `config-verify` what its start accepts, once `firewall` reads the key | `static`, `firewall`, `wireguard` and `policy` have it. `firewall` broke the assumption with 659fecd46f | That plugin stops a return | Phase 2 reads the checks of all four, and the test of each difference is red first | unvalidated |
| A-2 | After `ike`, `firewall` and BGP (phase 3), no plugin of Ze refuses more than its start | `vpp` was read: its checks of the start method and of the start from memory are the ones that `runConfiguredVPP` makes, and there VPP does not come up. `refuseUnstoppableVPP` asks whether the running VPP can be stopped, so it is a dataplane that cannot apply. None of the three needs the key. Only the permission to signal the systemd unit was not followed to the start. The other plugins were searched and not compared | One more plugin needs the key, and until then it stops the return | Phase 2 reads each `OnConfigVerify` beside its `OnConfigure` | unvalidated |
| A-3 | `ze doctor` reports what the skipped checks of the engine find | `ValidateSemantics` runs them | A fault comes back with no report | `TestReturnReportsWhatACommitRefuses` | unvalidated |
| A-4 | The web editor ends its window in the daemon | Not traced | A way back without the fix | Phase 1 reads the path | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The rules of a start reach an ordinary reload | The suites of refused reloads are red | The loader takes the cause from one place, and AC-4 compares both |
| R-2 | A plugin that had no origin on a return takes an origin with one key for a session, and warns | A risk warning in the answer of a return | The engine never stops a return for a warning |
| R-3 | The environment opens a listener of a service that the return leaves out, because a reload resolves listeners without the left-out blocks | A port that is open after a return and not after the start | The resolver gets the set. AC-10 sets the listen variable |
| R-4 | A fault that appears after the start stops the return, for example an interface that is gone | `doctor-commit-window-stuck` | As today. This spec promises nothing for a dataplane that refuses |
| R-5 | The return of AC-8 restarts more sessions than the one that needs it | A session of another peer goes down | The peer is judged alone, as the check of today does |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A router that goes back runs without a service that it could serve, or a bad commit is accepted (R-1) |
| How is it reverted? | One commit for each phase. No stored data and no syntax changes |
| Who else touches this path? | spec-refused-commit-changes-nothing-1 waits for this spec, and changes the order of the apply. Its AC-15, where a cycle stops a commit and not a return, has the same rule. spec-ipsec-tunnel-traffic-never-in-clear adds refusals to `ike`, and waits for phase 2. spec-ipsec-holds-at-a-boot owns what a start does with the tunnels of a block that it leaves out |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `commit confirmed 5` in an SSH session, and no answer | → | the load of a return, in the hub and in BGP | `test/draft/plugin/commit-confirmed-returns-to-a-started-config.ci` (written, red today), with `commit-confirmed-returns-control.ci` (written, green today) |
| The same on a router with IPsec | → | `verifyIPsecCommit` with the key | `test/draft/ipsec/ipsec-confirmed-returns-to-the-implicit-discard.ci` |
| A commit that fails late | → | `restoreReload` and a check that only a commit has | `TestRejectedCommitReturnsPastACheckOfACommit` |
| The same timeout, with a BGP session that has no Route Refresh | → | the import policy of a return | `test/draft/plugin/commit-confirmed-returns-import-policy.ci` |
| The same timeout, with a looking glass that has no certificate | → | the services of the hub | `test/draft/plugin/commit-confirmed-returns-looking-glass-down.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Ze started with a web certificate that does not exist. An operator deletes the web block and changes the router-id with `commit confirmed 5`, and does not answer. And the same with a BGP peer in a named network instance | The earlier router-id is in the daemon and in the file within one try. The file has the web block again | The web server stays down, because nothing can serve it. That is its state from before |
| AC-2 | The same | `ze doctor` names the web server once, with `doctor-service-not-started` and its fix, as after the start, and the log names it again | None: the operator must see what Ze left out |
| AC-3 | The same with `commit abort` in place of the timeout | The same result, and the answer of `commit abort` says that the earlier configuration is back | As AC-1 |
| AC-4 | The text of AC-1 comes by `commit now`, `ze signal reload` or `ze config validate` | Each refuses it with the message of today, and the router goes on with what it runs | The running configuration, because nobody chose to go back |
| AC-5 | Ze started with `vpn ipsec` and no `unmatched` leaf. `unmatched bypass` is committed with `commit confirmed 5` and not confirmed | The discard is in the kernel again, and a tunnel that the trial left alone keeps its SA | None: every rule of the trial is replaced |
| AC-6 | Ze started with the firewall pattern `up*` beside an interface with a `mac match`. The correction is committed with `commit confirmed 5` and not confirmed | All tables of the earlier configuration are loaded, and `doctor-firewall-interface-pattern` names the rule | The rule that matches nothing, because it ran before |
| AC-7 | Each configuration of AC-5 and AC-6, and a commit that fails after the plugins applied it | The earlier configuration is in force, the answer names the failure of the commit, and the next commit works | As AC-5 and AC-6 |
| AC-8 | An established external BGP session has no Route Refresh. A trial takes the import policy of that peer away, so its routes are rejected (RFC 8212 Section 3). It is not confirmed | The import policy is back, this one session restarts, and its routes are accepted again. The same change in a commit is refused as today | That one session drops, because only a new session sends the routes again. Every other session stays |
| AC-9 | Ze started without IPsec, because `vpn ipsec` has a fault. A trial corrects it, the tunnels come up, and it is not confirmed | The return is refused. Each tunnel keeps its SA, no rule of a tunnel goes, and `doctor-commit-window-stuck` names the fault and its fix. When the trial has no `vpn ipsec`, the return goes through | The trial, because without its rules the traffic of the tunnels could leave in the clear |
| AC-10 | AC-1 with the environment variable set that gives the web server its address | No port of the web server is open after the return. A later commit that corrects the certificate is accepted and ends the report | None: a return opens nothing that the start kept down |
| AC-11 | A plugin of somebody else ignores the key and refuses the return at `config-verify` | The return stops, the plugin keeps running, and `doctor-commit-window-stuck` names it | The trial, as today. Known Limitations says why |
| AC-12 | Ze started with a looking glass that has one entry with `tls true` and no certificate, and one plain entry. The correction is not confirmed | The plain entry serves, the other one is down and reported, and the earlier router-id is back | The entry that is down, as after the start |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Loses his connection in a `commit confirmed`, waits, and logs in again | window, hub, loaders, engine, plugins | `commit-confirmed-returns-to-a-started-config.ci` |
| 2 | Makes a commit after one that failed late | hub, `restoreReload`, plugins | `TestRejectedCommitReturnsPastACheckOfACommit` |
| 3 | Reads in `ze doctor` what the router left out when it went back | hub, report bus, doctor | `commit-confirmed-returns-looking-glass-down.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestReturnLoadsAsAStart` (`cmd/ze/hub`) | AC-1, AC-4: one text, each cause | |
| `TestReturnKeepsThePasswordVerifiers` (`internal/component/config`) | A return hashes no password again in the load of the hub | |
| `TestReturnReadsTheFileAsAStart` (`internal/component/bgp/config`) | AC-1: both BGP loaders. They refuse the same text when `ran` answers no, and both apply the overrides of the environment | |
| `TestReturnReplacesTheLeftOutSet` (`cmd/ze/hub`) | AC-2, AC-10: each reader gets the set, and the web server is reported once | |
| `TestReturnThatWouldTakeTunnelRulesAwayIsRefused` (`cmd/ze/hub`) | AC-9, both trials, with a block that a test registers | |
| `TestReturnRunsNoCheckOfACommit` (`internal/component/plugin/server`) | Each of the three checks of the engine, both causes. Replaces `TestCandidateVerifiersOnReturnGetNoPrevious`, and needs the test judge | |
| `TestReturnReportsWhatACommitRefuses` (`internal/component/config`) | A-3 | |
| `TestReturnReachesEachPlugin` (`internal/component/plugin/server`) | The key in both callbacks, both causes, in process and forked. A commit has no key | |
| `TestReturnIsNotHeldByARiskWarning` (`internal/component/config/transaction`) | R-2 | |
| `TestReturnAcceptsTheImplicitDiscard` (`internal/component/ike/engine`) | AC-5, AC-7. The same sections in a commit are refused | |
| `TestReturnAcceptsAPatternThatAStartLoads` (`internal/component/firewall`) | AC-6, AC-7 | |
| `TestRejectedCommitReturnsPastACheckOfACommit` (`internal/component/plugin/server`) | AC-7, and the next commit | |
| `TestReturnStopsAtAPluginThatRefuses` (`internal/component/plugin/server`) | AC-11, in process and forked | |
| `TestReturnRestartsTheSessionItCannotRelax` (`internal/component/bgp/reactor`) | AC-8, R-5: a configured peer, a dynamic peer, and a commit that is refused | |

### Boundary Tests (numeric inputs)
None: the work takes no number.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `commit-confirmed-returns-to-a-started-config` | `test/draft/plugin/`, then `test/plugin/` | AC-1, AC-2 | red today |
| `commit-confirmed-returns-control` | `test/draft/plugin/`, then `test/plugin/` | The control | green today |
| `commit-abort-returns-to-a-started-config` | `test/plugin/` | AC-3 | |
| `commit-confirmed-returns-web-stays-closed` | `test/plugin/` | AC-10 | |
| `ipsec-return-keeps-the-tunnel-rules` | `test/ipsec/`, Linux | AC-9 | |
| `ipsec-confirmed-returns-to-the-implicit-discard` | `test/ipsec/`, Linux. Copied from the draft `ipsec-hold-confirmed-comes-back.ci`, without `unmatched bypass` in the first configuration | AC-5 | |
| `commit-confirmed-returns-import-policy` | `test/plugin/` | AC-8 | |
| `commit-confirmed-returns-looking-glass-down` | `test/plugin/` | AC-12 | |

## Subsystems changed
- `internal/component/config` - a load for a return: the exclusions of a start, the passwords and the environment of a reload. A service block can say that to take it away lets traffic out in the clear
- `internal/component/config/transaction` - the key goes with the origin, and a warning never stops a return
- `internal/component/plugin/server` - a return runs no check that only a commit owes
- `internal/component/bgp/config` - on a return, the two loaders that read the file again leave out what a start leaves out
- `internal/component/bgp/reactor` - a return that loosens an import policy restarts the one session that cannot take it live
- `internal/component/ike/engine` - on a return, what its start accepts is reported and not refused. Its registration says what happens without the block
- `internal/component/firewall` - the same as the first sentence of `ike`, for the pattern of an interface
- `pkg/plugin/rpc` - the key `return`
- `cmd/ze/hub` - the cause reaches the loader, what was left out is reported, and a service that cannot be served goes down

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No setting |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | No | No command |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | Yes | The functional tests above |
| Pipe completeness | N-A | No answer changes |
| Env var registration | No | No setting |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | No new code. `doctor-service-not-started`, `doctor-dataplane-mismatch`, `doctor-firewall-interface-pattern`, the codes of `ike` at its start, and `doctor-commit-window-stuck`, each inside the daemon |
| Prometheus counters/metrics | No | No metric changes |
| BGP family surface (new SAFI / capability / attribute) | N-A | No family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/configuration.md`, phase 1 |
| 2 | Config syntax changed? | No | |
| 3 | CLI command added/changed? | No | |
| 4 | API/RPC added/changed? | No | |
| 5 | Plugin added/changed? | No | |
| 6 | Has a user guide page? | Yes | Public Pages |
| 7 | Wire format changed? | No | |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/plugin-development/handlers.md`, phase 2 |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | RFC 8212 Section 3 on a return: `standards/rfc/short/rfc8212.md`, phase 3 |
| 10 | Test infrastructure changed? | No | |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | The comparison says that `commit confirmed` exists, and this makes it true in each case |
| 12 | Internal architecture changed? | Yes | `docs/architecture/config/transaction-protocol.md`, each phase |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors` in each phase |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No example changes |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/configuration.md` | Does not say what a return leaves out | 1 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/config-editor.md`, "Commit Confirmed" | "A running service can refuse the revert" gets narrower in each phase | 1 to 4 |
| User documentation | `docs/guide/health-checks.md` | `doctor-service-not-started` is "left out at start", and now on a return too | 1 |
| User documentation | `docs/guide/ipsec.md`, `docs/guide/firewall.md` | What a return does with a configuration that a commit refuses | 2 |
| User documentation | `docs/guide/configuration.md`, `docs/guide/web-interface.md` | They name the start alone for a service that stays down | 1 and 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/appliance-lifecycle/index.md` | It promises that a change which locks out management goes back. Correct after phase 1, so read and not changed | 1 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: `grep -i revert docs/comparison.md website/compare/nos/management.md` | Nothing | |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `configuration.md`, `web-ui.md`, `firewall.md` | They follow `docs/` | wiki sync |

## Design presentation

### What changes

When Ze goes back to an earlier configuration, it treats it as it does at a start. A service with a fault stays down and is reported, and everything else comes back. Two cases stay refused: a fault in `vpn ipsec` while the trial runs IPsec, and a plugin of somebody else that refuses.

```
window ends ---> hub ---> loader (rules of a start) ---> engine (no check of a commit)
                           |                                |
                           | leaves out running IPsec       v
                           v                             plugins: config-verify, return
                        refused, the trial stays            ^   BGP reads the file (rules of a start)
commit fails late ------------------------------------------+
```

### Before and after

1. **`commit confirmed` on a router that started with a wrong certificate name.** Before: the time runs out, the log says `the revert of a commit failed: retrying` with `no-such-cert`, and the trial stays. After: the earlier configuration is back after the first try, and `ze doctor` shows `doctor-service-not-started` for the web server.
2. **`unmatched bypass` as a trial on a router with IPsec.** Before: "turns on the SPD catch-all DISCARD without saying so", and the trial stays. After: the discard is back.
3. **A commit that fails late.** Before: each later commit fails until Ze restarts, when a plugin of Ze refuses the way back. After: the next commit works.
4. **A trial that took an import policy away from a BGP peer without Route Refresh.** Before: the return is refused. After: the policy is back, and that one session restarts.
5. **What a plugin author sees.** Before, `config-verify` of a return has no `origin`. After, it has `"origin": {"return": true}`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Ze restarts itself when a return is refused | It covers each case, and drops every session, also after an ordinary commit that fails |
| Ze starts a plugin again when it refuses a return | Only a plugin of somebody else would need it. The restart that exists gives it the trial and not the earlier configuration, and the tries of a return reach the limit of restarts, which turns the plugin off |
| The rules of IPsec stay when a return leaves the block out | See "IPsec that a return would leave out" |
| The BGP loaders take the tree of the hub in place of the file | The file route keeps the optional schemas that the start chose, and a commit uses it too. To replace it is a work of its own |
| No `config-verify` on a return | The plugin prepares its apply there, so nothing would be applied |
| The engine ignores the refusal of a plugin and goes on | That plugin silently keeps the trial |
| A correction in `ike` alone | The loader refuses before `ike` is asked, and each new check opens the hole again |

### Documents departed from

- `docs/architecture/core-design.md`, Design decisions, 2026-11-26, "Ze always starts": "A reload whose config cannot be served stays refused as a whole". After: the same, and "a return to an earlier configuration is the exception: it leaves the service out and reports it".
- `docs/architecture/core-design.md`, Design decisions, 2026-11-26, the mismatch of dataplanes: "A commit, a reload and `ze config validate` still refuse such a configuration". After: the same exception.
- `docs/architecture/pki/tls-listeners.md`, Design decisions, 2026-11-26: "A reload whose config cannot be served stays refused." After: the same exception.
- `docs/architecture/config/transaction-protocol.md`, Design decisions, 2027-01-01: "everything is checked before anything is changed". After: a commit and a reload as before. A return gets the checks of a start, before anything is changed.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The question below. It covers the four departures | (a) yes, recommended; (b) no | Put to him on 2 January 2027, no answer yet |

> You decided that a reload with a fault in one service is refused whole ("reload stay refused"), and that everything is checked before anything is changed. Should going back to the earlier configuration be an exception?
>
> Example: your router started with a wrong web certificate name, so Ze runs without the web server and reports it. You try a change with `commit confirmed 60` and lose your connection. Today Ze refuses to go back because of that certificate, and you stay locked out until someone restarts it.
>
> **(a) Yes (recommended).** When a `commit confirmed` runs out, you type `commit abort`, or a commit fails late, Ze treats the earlier configuration as it does at a start. What cannot run stays off and is reported in `ze doctor`: a web server, a looking glass address, or a feature that does not work with VPP. Everything else comes back. The firewall is never left out. The cost: a service that your trial had repaired goes off again.
>
> **(b) No.** The router stays on the change that you did not confirm, until a restart.
>
> A commit, `ze signal reload` and `rollback` stay as strict as today in both cases.

## Implementation Steps

Each phase is useful by itself, lands by itself, and corrects its pages in the same diff.

1. **Phase: the loaders** -- the load of a return, in the hub and in the two BGP loaders, the set of left-out blocks for each reader, and the refusal that keeps the rules of IPsec. This phase is the wiring: the test exists and is red. Size: medium, `config`, `bgp/config`, `cmd/ze/hub`, and one registration in `ike/engine`
   - Tests: `commit-confirmed-returns-to-a-started-config`, its control, `commit-abort-returns-to-a-started-config`, `commit-confirmed-returns-web-stays-closed`, `ipsec-return-keeps-the-tunnel-rules`, and the unit tests of AC-1, AC-2, AC-4, AC-9 and AC-10
   - Verify: the first test turns green, and the control and the suites of refused reloads stay green. "The way of the proof test" names each place. What the hub refuses by itself (ports, looking glass, source access) stays refused until phase 4
2. **Phase: the engine, the key, `ike` and `firewall`** -- first read each `OnConfigVerify` beside its `OnConfigure` (A-1, A-2), then the engine, the key and the plugins. Size: medium, `plugin/server`, `config/transaction`, `pkg/plugin/rpc`, `ike/engine`, `firewall`
   - `reactor.VerifyConfig` loads the file without a refusal since phase 1. What is left in it are the owners of the dissemination, the size of the OPEN, the created peers inside a range, and the import policy. The engine no longer calls it on a return. The operations of the BGP plugin judge most of this again before they apply. The reconcile of the default instance does not check the size of the OPEN, and the one of a named instance does not check the created peers. So phase 2 compares each of them with the start of BGP
   - Tests: the unit tests of AC-5 to AC-7 and AC-11, `ipsec-confirmed-returns-to-the-implicit-discard`
   - Verify: a check that the start of a plugin has too stays a refusal. One that only a commit has becomes the warning of the start
3. **Phase: the import policy of BGP** -- on a return, a peer whose import policy gets looser and whose session has no Route Refresh is replaced, which restarts that session. Size: small, `bgp/reactor`. The refusal is asked three times, in `VerifyConfig`, in the verify of the operation and in its apply, and no one of them knows of a return
   - Tests: the unit test of AC-8, `commit-confirmed-returns-import-policy`
   - Verify: a commit is refused as today. RFC 8212 Section 3 holds at each moment, because the routes that were rejected come again in the new session
4. **Phase: the services of the hub** -- ports, looking glass and its next-hop names, source access and managed listeners: down and reported. First compare the `pki` check with the start. Size: medium, `cmd/ze/hub`
   - Tests: `commit-confirmed-returns-looking-glass-down`
   - Verify: the sentence of `config-editor.md` names only the four things of the Task that stop a return

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Both causes reach each place that can refuse them |
| Correctness | No path but `revert` and `rejected` gets the rules of a start |
| Naming | `return` in the JSON, and no other word for it in the pages |
| Data flow | The cause is read from `ReloadOrigin`. BGP learns of it through `beginConfigReturn`, as today, and no third flag says the same |
| Operator errors and doctor codes | Each refusal that a return skips has a report with its fix |
| Rule: `no-layering` | The `previous = nil` of `reloadConfig` is gone |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The first test and its control are in `test/plugin/` and green | `./le test bgp plugin --pattern commit-confirmed-returns` |
| The key is in the protocol pages | `grep -n "return" docs/plugin-development/protocol.md` beside `origin` |
| Four decision rows name the exception | `./le spec design check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| A way around the checks | No client, plugin or file can set the cause. Only the window and the late failure do |
| A service that opens wider | A service without its list or its login stays down on a return, also when the environment gives it an address (AC-10) |
| The firewall | It is never stopped and never without its tables |
| The tunnels | No return takes the rules of a running IPsec away (AC-9) |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Test fails before `has 5.6.7.8` | The trial itself failed: correct the test |
| The first test is red with "reactor config verify: parse config" | A BGP loader still reads with the strict rules |
| A suite of refused reloads is red | R-1: the cause is read in the wrong place |
| A plugin with `HoldsBoot` refuses a return | A-1: that plugin reads the key in phase 2 |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- A check that is added to a commit and not to a start opens this hole again. 659fecd46f did that for the firewall on the day of this design. The protocol pages must say it where they describe `config-verify`

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The engine skips its checks on a return | Each verifier learns of the return | One place, and a new verifier cannot open the hole again |
| A plugin gets a key, and its check is not skipped | No `config-verify` | The apply needs what the plugin prepares there |
| The hub and the BGP loaders share one load for a return | Each BGP loader calls the load of a start | The load of a start also replaces the syslog outputs. The load of the hub leaves them alone on a reload. The two BGP loaders do not today, because they call `LoadConfig` |
| A return that would take the rules of a running IPsec away is refused | The rules stay without an engine | No new word in the protocol, and no rules of a trial that nobody can take out |

## Known Limitations
- A plugin of somebody else that refuses at `config-verify` what its own start accepts still stops the return, and `doctor-commit-window-stuck` names it. The protocol page tells its author to read `return`
- A router that started without IPsec because of a fault does not come back from a trial that repaired IPsec. After the eighth try Ze waits, and the window stays open. A restart goes back to the earlier configuration, without IPsec. The user who made the commit can also run `commit accept`, which keeps the trial. His `commit abort` tries once more and is refused for the same fault, as long as the trial runs IPsec. No new commit ends the window
- A dataplane that refuses the earlier configuration still stops the return: R-3 of spec-refused-commit-changes-nothing-1-apply-order
- A filter restore keeps its own path

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-12 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Integration and Documentation checklists answered with evidence
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script
