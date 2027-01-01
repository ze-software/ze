# Spec: pushed-config-boots-and-reverts

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P1 |
| Subsystem | appliance |
| Release reason | A configuration file an operator puts in the boot inbox is reported as used and is not run, and its automatic revert changes nothing the daemon reads |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

An operator or a provisioning system puts a configuration in the boot inbox,
`/perm/ze/config-pushed.conf`, and starts Ze. Ze says that it uses the file. On
every start after the first one, it runs the stored configuration instead. When
a BGP session closes in the first 30 seconds, Ze logs that it reverted the
configuration, and that revert changes neither what runs nor what the next start
runs.

The goal is that Ze runs a valid pushed file once and removes it, so a later
commit on the device stays, and that Ze refuses any other file with its reason
and keeps the operator's copy. There is no health monitor and no automatic undo
(`plan/records/ruling-pushed-config-runs-once.md`).

A pushed file gets one try. Ze starts with its text and does not change the stored
configuration until it serves. Then the text becomes the active version. When that
start ends earlier, for any reason, the next start keeps the file aside and runs the
stored configuration. So a bad file costs one start.

The cost: a valid file whose first start is cut, for example by a power failure, is
set aside too, and must be pushed again. Ze keeps the file, says how to use it again,
and runs what it ran before.

## Required Reading

- [ ] `plan/records/ruling-pushed-config-runs-once.md` - the ruling this design carries out
  → Decision: a valid file runs once and is removed. No monitor and no automatic undo
- [ ] `ai/doors/system.md` - platform contracts
  → Constraint: `pkg/zefs` is public API, so a removed key is a change of a published contract, made with its pages
- [ ] `cmd/ze/README.md`, `docs/architecture/hub-architecture.md` - the start, and "Starting from an earlier accepted configuration"
  → Constraint: a start that runs an earlier configuration skips the inbox and changes no stored text
- [ ] `docs/architecture/appliance/device-config.md` - the inbox
  → Constraint: a pushed file passes the same validation as any other configuration
- [ ] `docs/architecture/storage-backends.md` - "Version pointers and recovery"
  → Constraint: a durable version precedes its pointer. `StageMachineCandidate` is for a writer no operator decides, and the boot record is one of them: it publishes the text of an explicit file, which an operator wrote too
- [ ] `docs/architecture/storage-backends.md` - "The boot record"
  → Constraint: while the record is pending, a read of the configuration answers the text Ze runs, and every configuration write waits. A record that never started refuses the write
- [ ] `docs/architecture/core-design.md` - section 21 and `## Design decisions`
  → Decision: when a start refuses the text of its configuration, Ze executes itself once and goes on with a configuration that works. It does not exit 1 while one is there. A plugin that fails while it starts still stops the start
- [ ] `docs/architecture/plugin/plugin-system.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/zefs-format.md`, `docs/architecture/bgp/README.md`, `docs/architecture/le-tooling.md` - the pages of the packages that lose or gain a line
  → Constraint: the module set is fixed when the first full parse keeps it, so a file that declares an external plugin is judged by the boot alone

**Key insights:**
- `cmdStart` reads the inbox before `hub.Run` ends the work a stopped daemon left. The file must be taken after that work, or the revert of an open confirmed commit comes after the choice.
- The boot record already makes the text of an explicit file the active version once Ze serves, and every commit waits for it. A pushed file needs the same step and no other publication.
- A `.taken` file that a start finds is the whole memory of the try. Only a file that this start renamed itself ever boots, so no failure gives a second try.

## Current Behavior

**Source files read:**
- [ ] `cmd/ze/pushed_config.go` - `checkPushedConfig` writes the text to `file/active/<name>` and moves no pointer. It ignores every read error. `writeConfigActiveHash` hashes that entry
- [ ] `cmd/ze/health_revert.go` - `HealthRevert` writes the previous text to the same entry when a BGP session closes
- [ ] `cmd/ze/ze_core_start.go` - `cmdStart` calls both on an unmanaged stored start that is not running an earlier configuration
- [ ] `cmd/ze/hub/main.go` - `run` ends an interrupted filter restore, file commit and confirmed commit, reads the configuration, then clears a stale candidate
- [ ] `cmd/ze/hub/config_source.go` - `recordBootConfig` runs once Ze serves. It calls `initializeConfigSource`, then records the version that ran as the recovery version
- [ ] `cmd/ze/hub/main_evolve.go`, `cmd/ze/hub/local_ca.go` - `applyEvolutions` and `recoverBootConfig` publish a changed text before Ze serves
- [ ] `cmd/ze/ze_core_start_recovery.go` - `execRescueOrReport` executes Ze again after the store is closed
- [ ] `internal/component/config/storage/boot_record.go` - `BootRecord` answers reads with the text that runs, and holds writes back
- [ ] `internal/component/config/storage/pointer.go` - reads follow the active pointer, and the entry only when no pointer exists. `EnsureActiveVersion` changes nothing when a pointer exists
- [ ] `internal/component/config/storage/import_config.go` - `ImportConfig` publishes at once, before anything ran the text

How a text that is not the active version boots today:

| Start | What Ze runs | What becomes of the stored configuration |
|-------|--------------|------------------------------------------|
| An explicit file | The bytes of the file | The boot record compares the file with the active version, stages it with `StageMachineCandidate` and promotes it, once Ze serves |
| The first start of a managed device | The fetched text, which `cacheFirstConfig` stored before the boot | Written before the boot, and removed by `ConfigRefused` |
| The start from an earlier configuration | The recovery version | Unchanged. No boot record is armed |

A pushed file can use the first path: the text is in memory, and the same branch of
`initializeConfigSource` publishes it. For a stored start that function takes the
other branch, `EnsureActiveVersion`.

| State at the start | Runs today | Next start today |
|--------------------|------------|------------------|
| No active pointer: the first start from an image | The pushed file | The pushed file |
| An active pointer: every later start | The stored version | The stored version |

A valid file stays in the inbox, so each start reports it again.

**Behavior to preserve:**
- A managed start, a start with an explicit file and a start that runs an earlier configuration do not read the inbox.
- The first start still makes a configuration from the template or from discovery before it reads the inbox.
- `judgeConfigBeforeBoot` gives no full verdict when an external plugin is declared.
- `hub.ConfigRefused` stays for the first configuration a managed device fetches.

**Behavior to change:**
- The second row of the table, the file that stays, the refused file that is deleted, and the monitor.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Boot record | `cmd/ze/hub/config_source.go` `recordBootConfig`, `initializeConfigSource`; `internal/component/config/storage/boot_record.go` `BootRecord` | Once Ze serves, makes the text of an explicit file the active version, and the previous one the rollback. Commits wait for it | Extends: a pushed text takes the branch of the explicit file, and the record then removes the taken file. It is the only publication this spec uses |
| Offline import | `internal/component/config/storage/import_config.go` `ImportConfig` | Makes a text the active version before anything ran it | Does not apply: a text that cannot boot would be the active version, and something would have to put the previous one back |
| Judgment before the boot | `cmd/ze/pushed_config.go` `judgeConfigBeforeBoot` | Validates a text, or leaves it to the boot | Extends: for a pushed file it calls `infra.ReadConfigToStore` in place of `config.LoadConfig`. That is `config.ReadConfig`, which makes the checks of `LoadConfig` and publishes nothing, and then four checks that `ze config validate` makes too: two services on one address and port, what the in-process plugin verifiers refuse, the BGP peers, and an MCP, gNMI or looking glass listener that Ze would not open as written. It asks for the private key of a named certificate of each looking glass that is on, an open one too. `LoadConfig` publishes the `environment` and `system log` settings of the text before its last refusals. The boot publishes them itself, from the text it runs |
| Load of a start | `cmd/ze/hub/main.go` `runYANGConfig`; `internal/component/config/loader.go` `ReadConfigForStart` | Leaves an invalid service block and a data-plane mismatch out, and Ze starts with the rest. A BGP peer with no remote AS, or one of two services on one port, then stays down | Does not apply to a try, which loads with `infra.ReadConfigToStore`: the text becomes the active version, and the stored configuration is there to run when it is refused. The stored configuration and an explicit file keep `ReadConfigForStart` |
| Recovery version | `cmd/ze/hub/rescue.go` `recordRecoveryIfSettled` | Names the version that ran, once Ze serves | Extends nothing: the boot record moves it to the pushed version, as for any text that ran |
| Self-execution after a refused text | `cmd/ze/hub/rescue.go` `ConfigRescue`, `cmd/ze/ze_core_start_recovery.go` `execRescueOrReport` | When the boot refuses the text, Ze stops its services, closes the store and executes itself with a mark. The new process runs the recovery version and refuses commits | Extends: for a pushed text it executes itself without the mark. The new process is an ordinary start, which finds the `.taken` file and runs the stored configuration. With the mark it would skip the inbox and report that Ze refused the stored configuration, which is false. It does the same for each refusal of the text that "When the try fails" lists, also where a start with another text exits 1 or goes on without the service |
| A plugin that fails while Ze starts | `internal/component/plugin/server/startup.go` `runPluginStartup`, `runPluginPhase`; `internal/component/plugin/server/startup_optional.go` `optionalOnlyStartups` | A plugin that the configuration needs, because the text names it or a hard dependency reaches it, ends each start when it fails, whatever its `FatalOnConfigError` says. A plugin that only an optional dependency loads is left out, unless its own registration ends the start | Extends nothing there: no file of that package changes. `runYANGConfig` reads the error of the failed start. When it holds an `*rpc.RPCCallError`, the plugin answered that it refuses its configuration. That is a refusal of the pushed text, and Ze goes on with the stored configuration in the same start. A plugin that dies or does not answer leaves no such error, and Ze exits 1 |
| Undo of a refused text | `cmd/ze/hub/declared_plugins.go` `ConfigRefused` | A caller undoes its write when the boot refuses the text. While it is set, Ze does not execute itself | Does not apply to the inbox any more: nothing was written, so there is nothing to undo. The managed first start keeps it |
| Restart command by who started Ze | `internal/core/privilege/membership.go` `RestartRemedy` | Answers the restart command for the systemd unit, or the steps for a start by hand | Extends: the messages use it, and `ze signal restart` where `ze.gokrazy.enabled` is set |
| Steps that cmd/ze hands to the hub | `cmd/ze/hub/rescue.go` `ConfigRescue` | A package variable, set before `Run` | Extends: the step that takes the file is handed over the same way |
| File-commit intent | `cmd/ze/hub/config_source.go` `recoverFileCommit` | Completes a write to the store and to a file Ze owns | Does not apply: here the file is only consumed, so taking it by rename is enough |
| Confirmed-commit window | `internal/component/config/confirm/confirm.go` `Window` | Reverts a commit nobody confirmed | Does not apply: a try publishes nothing before Ze serves, so there is nothing to revert. The file is taken after a leftover window is reverted |
| Health monitor | `cmd/ze/health_revert.go` `HealthRevert` | Writes an entry nothing reads | Replaces with nothing: deleted |
| Test-build seam | `cmd/ze/register_store_zetest.go` | A private `ze.test.*` key that only the `zetest` build registers | Extends: one more file of this kind names the inbox path |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/hub-architecture.md` | Starting from an earlier accepted configuration | primary page of `cmd/ze` | "The refused text remains untouched." | agrees | A refused pushed text is kept with its bytes unchanged, in the `.refused` file |
| `docs/architecture/hub-architecture.md` | Starting from an earlier accepted configuration | primary page of `cmd/ze` | "the launcher executes the binary without the mark" | agrees | The section gives a refused pushed text its own way back: the new process is an ordinary start, which keeps the file as `.refused`, runs the stored configuration and accepts commits. This work added that paragraph. The restart with the mark, described above it, stays for the stored configuration and an explicit file |
| `docs/architecture/storage-backends.md` | Version pointers and recovery | the publication used | "A durable version precedes its pointer." | agrees | The boot record stages and promotes with the existing functions, and writes no pointer of its own |
| `docs/architecture/storage-backends.md` | The boot record | the mechanism this spec extends | "file a crash before the record costs the try: the next start sets the file aside" | agrees | The section says this of a pushed file, and that the stored configuration then runs. This work added that paragraph. The sentence above it, "A crash between serving and the record loses nothing", stays true for the stored configuration and an explicit file |
| `docs/architecture/hub-architecture.md` | What the daemon does at start | primary page of `cmd/ze` | "A pushed text is not stored before Ze serves" | agrees | The boot record is the only step of the start that publishes a pushed text, so a refusal has nothing to undo. R-8 names the one accepted exception, an operator's `commit confirmed` during the try. This work replaced the old sentence, which had a refusal undo a pushed file. The managed first start still undoes its cached text |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "Ze keeps a refused file as" | agrees | The file is kept as `.refused`. This work replaced the old statement, which had the file deleted. Keeping it is the design's choice, not a word of the ruling |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "The name of the file says that it had its try" | agrees | The `.taken` name is the whole memory of the try, and no key in the store repeats it. The startup hash, which the page listed here before this work, goes with its key, because nothing reads it |
| `docs/architecture/appliance/device-config.md` | When the try fails | page of `cmd/ze/pushed_config.go` | "a later end of Ze is no failed try and the text stays" | agrees | Once Ze serves with the text, nothing puts the previous one back. This work replaced the two old statements on the 30 second monitor and on what it wrote. The ruling removes the monitor |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision of 2026-12-31 | "A valid pushed file runs once and is removed" | agrees | Once the file's text is the active version, the file is removed. No file gets a second try unless the operator puts it back, so a later commit stays. The design has no monitor and no automatic undo. The row does not name two cases in which a valid file can end as `.refused` and not as the active version: its start is cut before Ze serves (R-1), or the store refuses the boot record (AC-15). Both are the design's choice, not a word of the ruling |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision of 2026-12-31 | "Ze runs with a fault only when it has nothing better to run. A pushed file with one faulty service is refused whole, and the stored configuration runs. A start with the stored configuration keeps the rule of 2026-11-26 in `../core-design.md`: it leaves out the faulty service and runs the others." | departs | In two cases. The first is a REST, gRPC or MCP listener whose text names no credential. The text gets its try. If the way Ze is started supplies no secret and no user either, the listener stays down and is reported, the text becomes the active version, and a commit that keeps the fault is refused. The row forbids that. The reason for the exception: the text alone does not say that this is a fault, because the users and secrets of the daemon are not known when the text is judged. Everything else follows the row. The load and the start refuse a pushed text whole for a fault in one service, and the start with a stored configuration does not change. A listener that cannot open its address, or a listen variable that Ze cannot read, is no fault of the text. The second is a plugin that only an optional dependency loads, and that fails or refuses its configuration. Ze leaves it out on a pushed file as on each start, by Thomas's ruling of 2026-11-28 (`plan/records/ruling-optional-plugin-boot-failure.md`), and the text becomes the active version. A reload that does not need the plugin left out runs without it (`docs/architecture/api/process-protocol.md`, "Tier-Ordered Startup"), so later commits are not refused for that reason. A commit that needs it, because it starts a plugin that pulls it or writes its section, starts it as a required plugin, and is refused if it fails again. No pushed file that meets this case is known. The cell of the page names it, so that nobody builds a rule against the decision of 2026-11-28 |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "The inbox lives at" | agrees | Same path |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "Validation goes through the normal config load" | agrees | `judgeConfigBeforeBoot` and the load of a try both call `infra.ReadConfigToStore`, which adds checks to the normal load and refuses a text whole |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "The pushed-config check runs on every boot, not only on an appliance" | agrees | A rename and a read that find no file are the fast path |
| `docs/architecture/appliance/README.md` | Build-Tag Split and Field Compatibility | the `/perm/ze/` path | "contract. Any change to a `/perm/ze/` path, a ZeFS key written by the image," | agrees | The inbox path is unchanged and two names are added beside it. The image writes none of the three removed keys |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | governing standard of `cmd/ze/hub` | "[RFC7950-8.1-2] [MUST] The running configuration datastore MUST always be valid. (Section 8.1)" | agrees | A text becomes the active version only after `infra.ReadConfigToStore` accepted it whole, before the boot or in it, and Ze serves with it. That load leaves no block out. It makes the checks of `config.ReadConfig`, and refuses two services on one address and port, what the in-process plugin verifiers refuse, a BGP peer that `ze config validate` refuses, and an MCP, gNMI or looking glass listener that Ze would not open as written, such as one off loopback that takes a password without TLS. The gNMI listener is judged with the settings that the environment of Ze supplies, as the start and a commit judge it. It also refuses a looking glass whose named certificate has no private key. The start then refuses what the load does not see: a web server or a managed listener whose certificate has no private key, and a configuration that a plugin it needs refuses. The load does not ask whether a REST, gRPC or MCP listener has a credential, which depends on the users of the running daemon and not on the text alone: such a listener stays down. R-8 is the one exception to "serves with it": an operator's `commit confirmed` during the try, and a kill before Ze serves. The requirement holds there too, because that text already passed the same load |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Facts | a fact "Who starts Ze again" rests on | "The pinned runtime's `supervise` starts a program that ended as a new process, except after status 0 or status 125, which both stop it. It waits 1 second before each new start and sets no limit on the number of starts. When the last restart request on its web page carried `supervise=once`, the next end of the program is final, whatever its status. It builds the environment from the one configured for the program, or from its own when none is configured, and adds `HOME`, and `PATH` and `USER` when they are not set. The first start also gets `GOKRAZY_FIRST_START`. Nothing that the ended process had set in its own environment reaches the new one." | agrees | A start with a pushed text that fails exits 1, or 2 after a crash that Ze caught, so gokrazy starts Ze again |
| `docs/research/vpp-deployment-reference.md` | Facts | a fact "Who starts Ze again" rests on | "systemd defaults: `RestartSec=` 100 ms, `StartLimitIntervalSec=` 10 s, `StartLimitBurst=` 5. Automatic restarts count toward the start limit. At the limit the unit is failed with Result `start-limit-hit`, and a start fails until the window passes or the unit is reset. A reset clears the limit and sets `NRestarts` to zero." | agrees | The unit of Ze waits 5 seconds between two starts, so the limit is not reached |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH" | agrees | The file is taken before any service starts |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order" | agrees | No start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP" | agrees | No start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | No start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "govern configuration apply order on boot, recovery and live commits" | agrees | The normal boot applies the pushed text |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence" | agrees | No apply order changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "a command that parses a config starts each declared external program in query mode" | agrees | The judgment before the boot runs no program. The boot runs the declared ones |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | No plugin process changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records" | agrees | A pushed file is no restore of a backup |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the selected configuration" | agrees | Nothing is live yet. An interrupted restore is finished before the file is taken |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "Ze executes itself once and runs the last configuration that ran on this router whole" | agrees | The row is about a refused stored configuration. It forbids an exit 1 while a configuration that works is there. For a refused pushed text that configuration is the stored one, so Ze executes itself once and runs it, on a first start too. A refusal that depends on the host, or that comes after the load, is no exception for a pushed text: "When the try fails" lists them. A plugin that the configuration needs, and that answers that it refuses it, gives a verdict on the text, so that counts as a refusal of the text. A plugin that dies or does not answer gives none, and still ends the start with exit 1 where it did before, as the row says. Nothing is reported under `doctor-config-rescue`, because Ze then runs the configuration that is stored. When Ze refuses the stored text as well, the row applies to it as before. The refused text is kept with its bytes unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | A refused text is never run in part |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it. One exception, for the text of a pushed file: a fault in one service refuses that text whole, and Ze runs the stored configuration, which is there to run (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). The wording of this exception is the main session's, not Thomas's." | departs | For a pushed text only. A fault in one service refuses the text whole, where the row leaves out that service alone, and Ze runs the stored configuration. A plugin that the configuration needs is no part of this departure: when it fails, it ends the start of any text. The record of the question put to Thomas on 2026-12-31 gives the rule: "A pushed file is refused whole for a fault that a commit refuses, and the stored configuration runs" (`plan/records/ruling-pushed-config-runs-once.md`). The reason of the row is kept: the router stays reachable. For the stored configuration and an explicit file the row holds unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch. One exception, for the text of a pushed file: such a mismatch refuses that text whole, by the verdict of a commit, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). The wording of this exception is the main session's, not Thomas's." | departs | For a pushed text only. A mismatch refuses the text whole, by the verdict of a commit, where the row leaves the feature off, and Ze runs the stored configuration: "A pushed file is refused whole for a fault that a commit refuses, and the stored configuration runs" (`plan/records/ruling-pushed-config-runs-once.md`). For the stored configuration and an explicit file the row holds unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold for the additional services only" | agrees | The row forbids a start in service without an essential service. No start gains that. A pushed text that an additional service refuses does not run at all |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | No plugin declaration changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | Superseded by the row of 2026-12-14. This work adds no such mode |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | The row forbids new declarations and a management-only recovery mode, and this work adds neither. Which plugin ends a start does not change, for a pushed text too: one that the configuration needs does, and one that only an optional dependency loads is left out. What follows such an end changes for a pushed text only. When the plugin answered that it refuses its configuration, Ze goes on with the stored configuration in the same start, in place of exit 1. When it died or did not answer, Ze exits 1 as before, and the next start runs the stored configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No commit changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Superseded for the start by the row of 2026-11-26 above. A pushed text gets the one verdict that a commit gives, and no new one |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No verifier changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No filter changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No filter changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into" | agrees | No filter changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | No filter changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No filter changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No filter changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No filter changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | The removed observer took no reactor lock, and no other observer changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | No reactor command changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers. Ze remains in service when the BGP engine itself is running. One exception, for the text of a pushed file: a peer that the load of that text refuses makes Ze refuse the text whole, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`)." | departs | For a pushed text only. A peer that the load finds faulty refuses the text whole, where the row runs the other peers, and Ze runs the stored configuration. The question put to Thomas on 2026-12-31 used this case, ten good peers and one with no remote AS, and its record says: "A pushed file is refused whole for a fault that a commit refuses, and the stored configuration runs" (`plan/records/ruling-pushed-config-runs-once.md`). What the row forbids does not happen: it is no BGP boot failure, and no peer is left out silently. Where the load accepts the text and the boot finds such a peer, the row holds. For the stored configuration and an explicit file it holds unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | No commit changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No schema changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in" | agrees | No profile changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | No filter changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session" | agrees | No session rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld" | agrees | No route changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "Ze runs the last configuration that ran on this router instead of exiting 1" | agrees | For a refused pushed text, Ze runs the stored configuration in place of an exit 1 |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | A file at boot has no session. The ruling of 2026-12-31 wants no undo for it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire" | agrees | Nothing of a pushed text is pruned: a data-plane mismatch or an invalid definition refuses it whole |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | No setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "offers adoption when it opens" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "the one typing the same changes needs" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule" | agrees | The validation used is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "may stand alone in any address list and means nobody" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject rule whose own address list is the literal" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "modifier for the complement of membership" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Refuse inversion on an empty placeholder" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "is narrowed under the Linux" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "2-tuples stay separate from unary" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "for the fixed MSS in firewall and policy routing rules" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "is set on each server, not once for the service" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server" | agrees | No service changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | No completion changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "keeps the full text of every saved change" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no numbers" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell what the operator meant" | agrees | No editor changes. The text the file replaces stays in the history |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved, and renamed again" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an entry in which a colleague had saved an edit" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "clears a shared draft that Ze cannot read" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "confirms a discard that Ze stopped" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that clashes with the current one" | agrees | No editor changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment variable, precedence is strictly" | agrees | A shipped Ze gains no variable. The test key is private and exists in the `zetest` build only |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own configuration blocks" | agrees | No setting is added |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "The precedence order in the first 2026-12-24 row above is superseded" | agrees | No precedence changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "selects which configuration file Ze uses by default" | agrees | The inbox does not select the configuration file |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | No logging setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under" | agrees | No logging setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "supports multiple syslog hosts" | agrees | No logging setting changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | The bytes of the file are stored as they are |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block" | agrees | No printed form changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | No editor changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key" | agrees | The parser used is unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name the folder's store holds as a stored config" | agrees | No editor changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "The password of a configured peer is always bound to the peer's own address" | agrees | No BGP setting changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single peer is inside" | agrees | The rule is unchanged. The load of a pushed text asks the BGP engine about the peers of its `bgp` block, as `ze config validate` does, and that check applies the rule |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know, in the configuration `ze start` reads leaves down only the peers that route reaches, and each one is reported. Ze runs every other peer. A commit that holds such a route is still refused. One exception, for the text of a pushed file: such a route refuses that text whole, as it refuses a commit, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`)." | departs | For a pushed text only. Such a route refuses the text whole, as it refuses a commit, where the row runs every other peer, and Ze runs the stored configuration: "A pushed file is refused whole for a fault that a commit refuses, and the stored configuration runs" (`plan/records/ruling-pushed-config-runs-once.md`). For the stored configuration and an explicit file the row holds unchanged |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR" | agrees | No release name changes |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-17 | "R in YY.WW.DR is the build's number within its UTC day" | agrees | No release name changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | No reload changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Allow first provisioning and later edits from the device" | agrees | A managed device does not read the inbox |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together" | agrees | No fleet interface changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose the following rule for Resource high at reconnect" | agrees | No fleet interface changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "When a critical alarm becomes visible again" | agrees | No fleet interface changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "For Force complete on a staged rollout" | agrees | No fleet interface changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Add the device Alarms tab" | agrees | No fleet interface changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | No build tag changes |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "For a declared device that has never connected" | agrees | No alarm changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | No install layout changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | No install layout changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher" | agrees | No unit changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other" | agrees | No install changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | No command changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh" | agrees | No install changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run" | agrees | A file that this user cannot take is reported, and Ze starts |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | No install layout changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "On vendor Linux kernels, the generated ze.service unit" | agrees | No unit changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-30 | "VPP is supported in the first release" | agrees | No VPP changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged" | agrees | No command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | No setting changes |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "key that declares a value check completes its value" | agrees | No completion changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage" | agrees | The marker is not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list" | agrees | No output changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "are retired into" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "MTU, MAC address, and interface/IP migration are declarative" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "they change the machine's state directly, in place of the Unix commands" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | No output changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist" | agrees | No output changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No output changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | No output changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "keys declares one default selector" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names a view" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "Every command declares, for each of its" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the value is a registered BGP address-family name only" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility" | agrees | The removed keys get no reader and no conversion |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the session state name when the session is not established" | agrees | No output changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | No output changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading" | agrees | No output changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "The key still accepts peer selectors" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects a configured name only" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | No command changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | No configuration display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | The removed observer was a Go callback, not a participant |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant replaces the destinations" | agrees | No bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address a participant" | agrees | No bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | No bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default" | agrees | No bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No listener changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "give no access to a caller that did not log in" | agrees | No listener changes. The check of a pushed text does not ask for the credential of an API listener. The start keeps such a listener down and reports it, as for any other text |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution" | agrees | No bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit" | agrees | No route changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | No bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "commits its recorded changes (delta against its starting configuration)" | agrees | No API session is open before Ze serves |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events" | agrees | No event delivery changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails, and ze starts without it under `doctor-plugin-stopped`; a written block, a hard dependency, a `fatal` policy and every reload stay fail-closed. One exception, for the text of a pushed file: when such a plugin answers that it refuses its configuration, that text is refused whole and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`)" | departs | From the exception alone, which this departure withdraws. Commit `655cdb47f5` of this work added it to the cell, for a start setting that this work removes again, because the independent review found no pushed file that needs it. After the approval the page states the decision of 2026-11-28 alone again, and that decision holds for a pushed text too: a plugin that only an optional dependency loads is left out when it fails, also when it refuses its configuration, and Ze runs with the text |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No plugin grant changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "is a dependent gate of" | agrees | No build tag changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on" | agrees | No build tag changes. `zetest` is a test tag |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "the code should only import subsystem/plugin which are used" | agrees | No component gains an import of another one, and `cmd/ze` loses one. `infra.ReadConfigToStore` reaches the checks of the BGP peers through the functions that the BGP engine registers in `internal/component/config/infra` |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes" | agrees | No RIB changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit" | agrees | No RIB changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | No interop test changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | No interop test changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race" | agrees | No interop test changes |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only" | agrees | No update changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "server that stops answering is handled as Nokia SR OS handles it" | agrees | No login changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-31 | "Nothing goes to a TACACS+ server for a command that no operator gave" | agrees | Taking the file dispatches no command |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in" | agrees | No listener changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass" | agrees | No web changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie" | agrees | No web changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication" | agrees | No web changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | No web changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential to the web UI" | agrees | No web changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No web changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No web changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No web changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "The daemon's own web editor passes on the audit text of a discard" | agrees | No web changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "writes an audit row, forced or not" | agrees | No web changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting. A web server whose certificate name does not resolve is not started. The looking glass is judged one `server` entry at a time: an entry that says `tls true` with no certificate to present stays down, every entry that asks for TLS stays down when the named certificate does not resolve, and the other entries serve. Each is reported with its fix by an error line in the log under a doctor code and by `ze doctor`. A reload whose config cannot be served stays refused. This supersedes the start half of the row of 2026-11-23 above, which says a `tls true` entry "is refused at start": at start that entry stays down and the others serve, and at reload the config is still refused. Thomas's words, as voice-transcribed: "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; "reload stay refused"; "Should only that endpoint stay down while the others serve: yes". One exception, for the text of a pushed file: a web server, a looking glass or a managed listener of the plugin hub whose certificate cannot be presented refuses that text whole, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). The wording of this exception is the main session's, not Thomas's." | departs | For a pushed text only. A certificate that cannot be presented refuses the text whole, as at a reload, where the row leaves the web server or that entry down alone. The load finds it for a looking glass, open or with a login. The start finds it for a web server and for the managed listener of the plugin hub, before a service runs. Ze then runs the stored configuration: "A pushed file is refused whole for a fault that a commit refuses, and the stored configuration runs" (`plan/records/ruling-pushed-config-runs-once.md`). For the stored configuration and an explicit file it holds unchanged |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "answers on every listener the operator configures, HTTP or HTTPS" | agrees | No listener changes |
| `docs/architecture/appliance/ota-push.md` | Design decisions | decision of 2026-12-31 | "An appliance that has accepted an update refuses another one" | agrees | No image update changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk" | agrees | A file on the persistent partition survives an update as before |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-28 | "The ext4 format of the persistent partition carries metadata checksums" | agrees | No partition changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "installs the A/B layout" | agrees | No partition changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "An installer never reformats the persistent partition" | agrees | No installer changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-18 | "The partition table of an appliance disk is grown in an order" | agrees | No partition changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-20 | "The appliance persistent partition (/perm) is formatted at image build" | agrees | No partition changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | No drift check changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "rather than presence-only" | agrees | No drift check changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name per dataplane owner" | agrees | No drift check changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses" | agrees | No name resolution changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | No name resolution changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard" | agrees | No name resolution changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "with an address group: a list fed by DNS names" | agrees | No policy group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | The row is about a log that Ze writes. Here Ze writes no file: the name of the operator's own file says that Ze took it, because a rename does both in one step. A key in the store beside the file could disagree with it after a power failure |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "rule must declare an explicit disposition" | agrees | No policy route changes |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "then remove order from policy route once insert is done" | agrees | No policy route changes |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the interfaces it listens on" | agrees | No service changes |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | decision of 2026-12-29 | "A configuration that no parser reads is shown with what follows a secret keyword hidden" | agrees | The row is about showing a configuration, and no message shows the file. A message can quote a refused word. Five malformed files with a password in them, tried with `ze config validate` on 2026-12-31 (an extra word after it in block, `set` and `connection md5` form, an open quote, a misspelled leaf name), were each refused with the place of the error and without the password. Two other mistakes do show it, because the refusal quotes the word that stands where a setting name belongs: a password written in that place ("unknown field in user: hunter2"), and the part of an unquoted password after a `;` ("unknown field in user: secret2"). Both were run with `ze config validate` on 2026-12-31. Every command that reads a configuration in block form quotes that word, and this work does not change it |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time" | agrees | No route changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-29 | "When next-hop self resolves to an IPv6 address" | agrees | No route changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until its list is downloaded" | agrees | No filter changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval" | agrees | No filter changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening" | agrees | A session that closes changes no configuration any more |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No route changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement" | agrees | No route changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | No peer changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused" | agrees | No commit changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop an established session" | agrees | No peer changes |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "runs inside the daemon only, for now" | agrees | No IPsec changes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks" | agrees | No route changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | No route changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row" | agrees | No route changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement" | agrees | No route changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Toward an IBGP neighbour without LLGR" | agrees | No route changes |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD and FRR for a private-ASN OTC" | agrees | No route changes |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | No BGP setting changes |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "warns when a container's writable layer or volume reaches 90%" | agrees | No container changes |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "For a container's writable layer near its cap" | agrees | No container changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | No route changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | No output changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No bus changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "UPDATE delivery at Stage 5" | agrees | No event delivery changes |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision of 2026-09-18 | "we should treat process creating routes like peers when looking at the EOR marker." | agrees | No peer changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry." | agrees | No policy group changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | No policy group changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | No policy group changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed" | agrees | No policy group changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "group entries and remaining timeouts across unrelated firewall reloads" | agrees | No policy group changes |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Publish development documentation under" | agrees | No website changes |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Use the feature catalogue for discovery" | agrees | No website changes |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-21 | "Validate rendered examples using the checkout's daemon" | agrees | No website changes |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-14 | "For Codex CLI, use the in-process adapter" | agrees | No hook changes |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-26 | "are separate programs, and" | agrees | The allowlist entry is a path and a reason. `le` loads no Ze code for it |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-26 | "hands the building of an appliance image to" | agrees | No image build changes |
| `docs/architecture/le-tooling.md` | Design decisions | decision of 2026-12-31 | "When a child spec closes, a page corrected in a commit of its own umbrella" | agrees | This spec has no umbrella |

## Data Flow

### Entry Point
- The text of `/perm/ze/config-pushed.conf`, on an unmanaged start from the store.

### Transformation Path

Three names are in one folder, `/perm/ze`:

| Name | Meaning |
|------|---------|
| `config-pushed.conf` | The inbox. A new file, not tried yet |
| `config-pushed.conf.taken` | Ze took this file for one try |
| `config-pushed.conf.refused` | Ze did not keep this file. It holds the last one only, and Ze never reads it |

`cmdStart` hands the step that takes the file to the hub, in place of the call it
makes today. The hub runs it in `run`, after `ReadConfigSource` and
`clearStaleCandidateOnBoot`. The interrupted work of the last daemon is finished
then, and the stored configuration is known to be readable. When it is not readable,
Ze stops as today, and the inbox file stays where it is.

1. Settle an earlier try. When a `.taken` file is there, compare it with the stored configuration that `ReadConfigSource` answered, which is the active version, or the configuration of the image on a first start:
   - The same text: the try succeeded, and Ze stopped before the removal. Remove the file.
   - Another text, or a file that cannot be read: the try did not succeed. Rename the file to `.refused` and say so.
2. Take the inbox file: rename it to `.taken`, and sync the folder. Without the sync, a power failure could bring the inbox name back and give the file a second try.
3. Read the taken file, and judge it with `judgeConfigBeforeBoot`. Its fallback argument is the stored configuration, and no longer the legacy entry. A refused text, or a file with no setting in it, becomes `.refused`. A text equal to the stored configuration needs no try: remove the file.
4. Give the pushed text to `runYANGConfig` in place of the stored one. This start is now a try. Nothing in the store has changed.
5. When Ze serves, the boot record does these steps in this order, before any commit can run:
   1. It makes the pushed text, byte for byte, the active version. The version it replaces becomes the rollback. On a first start, with no active pointer, that is the configuration of the image.
   2. It removes the `.taken` file and syncs the folder.
   3. When a schema evolution changed the text, it makes the changed text the next version.
   4. It records the recovery version, as today.

One rule holds for every failure: Ze boots only a file that this start renamed
itself. When a rename, a removal or a sync of step 1, 2 or 3 fails, Ze reports it,
takes no file, and runs the stored configuration.

### What a try changes in the start

| Code | An ordinary start | A try |
|------|-------------------|-------|
| The load of the text | `ReadConfigForStart`: an invalid service block or a data-plane mismatch is left out and reported, and Ze starts with the rest. A BGP peer with no remote AS, or one of two services on one port, stays down, and so does a listener that takes a password off loopback without TLS, or a looking glass whose certificate has no private key | `infra.ReadConfigToStore`, which refuses the text whole for each of these faults (MCP, gNMI and looking glass for the listener), and also for two peers with one address and for a fault that an in-process plugin verifier finds. It judges the gNMI listener with the settings that the environment of Ze supplies, such as its certificate, as the start and a commit do. A REST, gRPC or MCP listener whose text names no credential is not refused there, because the users and secrets of the daemon are not known yet: it stays down and is reported, as in an ordinary start |
| The certificate of the web server and of the managed listener of the plugin hub, checked after the load and before a service runs | Without a private key, that service stays down and is reported, and Ze runs | The start refuses the text |
| A plugin that the configuration needs, and that answers that it refuses its configuration | Ends the start with exit 1 | Ends the try, and counts as a refusal of the text: Ze goes on with the stored configuration in the same start |
| A plugin that the configuration needs, and that dies or does not answer | Ends the start with exit 1 | The same. It gives no verdict on the text, and the next start runs the stored configuration |
| A plugin that only an optional dependency loads, and that fails | Is left out and reported, and Ze runs, unless its own registration ends the start | The same |
| `applyEvolutions` | Publishes the changed text before Ze serves. A start that left out a service block publishes none | Does not run. `evolvePushedTry` changes the text in memory only, and step 5 publishes it. A try leaves out no block |
| `recoverBootConfig` | Replaces a text of a newer Ze with an older version | Does not run. The text is refused |
| Reads of the configuration, from the point where the record is armed | The stored text, which is the text that runs | The pushed text, which is the text that runs. `DeferBootRecord` gives this without a change |
| Configuration writes before the record ends | Wait | Wait. When the try fails, the record never starts and each waiting write is refused. No change is needed |
| `initializeConfigSource`, called by the record | `EnsureActiveVersion`, which does nothing when a pointer exists | The branch of an explicit file: compare, `StageMachineCandidate`, `PromoteCandidate` |
| A refused text | `ConfigRescue` with the mark. Five refusals end the start with exit 1: a verdict about the host, a missing kernel feature, a `pki` block that cannot be read or loaded, a daemon user that Ze cannot change to, and plugin hub access lists that cannot be built. So does a plugin that the configuration needs, when it refuses its configuration | Self-execution without the mark, below, for all of these too |

### When the try fails

The stored configuration is unchanged, so nothing is put back. Only the way to the
start with the stored configuration differs:

| What ends the try | What happens |
|-------------------|--------------|
| The check before the boot refuses the text, for whatever reason, so the try does not begin. A verdict about the host and not about the text (`diagnostic.IsHostVerdict`) counts here as any other refusal | Ze keeps the file as `.refused`, and the same start goes on with the stored configuration |
| The boot refuses the text, for example for an invalid value, an invalid service block, two services on one port, a BGP peer with no remote AS, a listener that takes a password off loopback without TLS or a data-plane mismatch. Only the boot can judge a file that declares an external plugin. Five refusals that end the start of any other text with exit 1 count here too, because the stored configuration is there to run: a verdict about the host, such as a container on a Ze that is not root, a kernel feature that this host lacks, a `pki` block that cannot be read or loaded, a daemon user that Ze cannot change to, and plugin hub access lists that cannot be built. Two faults that only the start finds count too: a web server or a managed listener of the plugin hub whose certificate has no private key, and a plugin that the configuration needs, when it answers that it refuses its configuration | Ze stops its services, closes the store and executes itself once, without the mark. The new process finds the `.taken` file, keeps it as `.refused` and runs the stored configuration. It is the same command and the same process number |
| Another failure before Ze serves: a plugin that does not declare itself, dies or does not answer, where that ends the start of any other text too, a cleanup that failed, a stop signal that waits when the text is refused, a self-execution that failed | Ze exits 1. The next start does the same as the new process above |
| A crash, a kill, a power failure | The next start does the same |

A second try cannot follow, because the new start finds `.taken` and not the inbox
name. If Ze refuses the stored configuration too, that start runs the last
configuration that ran, as today.

A stop that an operator asks for during the start does not end the try: Ze finishes
the start, waits until the text is stored, and then stops. A forced stop before that
costs the file its try. When the record still runs at the end of the stop, Ze prints
that it waits for it. That line offers Ctrl+C to force the stop, and says that the next
start can then run the configuration before the pushed one and keep the file as
`.refused`.

### Who starts Ze again

| Ze was started by | After exit 1 | Source |
|-------------------|--------------|--------|
| gokrazy, on an appliance | A new process after 1 second, with no limit on the number of starts. Only the statuses 0 and 125 are final. One exception: after a restart request with `supervise=once` on the gokrazy page, the next end is final | The Facts row on `supervise` in `gokrazy-build-pins.md` |
| The systemd unit of Ze | A new process after 5 seconds: `Restart=on-failure` and `RestartSec=5`. The unit has no `RestartPreventExitStatus`. It sets no start limit, so the default of systemd applies, 5 starts in 10 seconds. Starts that are 5 seconds apart do not reach it | `BuildUnitFile` in `internal/plugins/systemd/unit.go` |
| An operator, by hand | Nobody starts it. The message gives the command | "Messages" below |

### A stop between two steps

An ordinary stop waits for the record. The rows are for a stop that does not wait: a
forced stop, a crash, a kill or a power failure.

| Ze or the machine stops | Next start |
|-------------------------|------------|
| Before the rename to `.taken` is durable | Finds the inbox file and takes it. Nothing has run it yet |
| After that, before the active pointer is durable | Finds `.taken` with a text that is not the active version. Keeps it as `.refused`, clears a half-made candidate and runs the stored configuration |
| After the active pointer is durable, before the removal is durable | Finds `.taken` with the text of the active version. Removes it and runs the active version |
| After the removal is durable | Finds no file. Commits begin after this point, so none is undone |

### When a file operation or the store fails

| What fails | This start | A later start |
|------------|------------|---------------|
| The rename to `.taken` (permission, read-only disk) | Runs the stored configuration. The file stays in the inbox | Tries the rename again. The file never ran, so this is no second try |
| The sync after that rename | Runs the stored configuration, and renames the file to `.refused` | Runs the stored configuration |
| The rename to `.refused` | Runs the stored configuration. No new file is taken while `.taken` is there | The same. `.taken` never boots |
| The removal of `.taken` after the text became the active version | Goes on with the pushed text, and commits are possible | Removes the file, or, when a commit changed the active version, renames it to `.refused`. It never boots |
| The store refuses the pushed text in step 5 | Goes on with the pushed text, and refuses every commit, as today for a boot record that failed. `.taken` stays | Runs the version the active pointer names. When the pointer had moved, that is the pushed text and the file is removed. If not, the file becomes `.refused` |
| The store refuses the text that an evolution changed, after it took the pushed text | Goes on, and refuses every commit. `.taken` is gone | Runs the pushed text, and changes it again as any ordinary start does |

Deletion of a refused file, as today, is wrong: the operator can have no other
copy. Leaving it in the inbox is wrong too: a later Ze could accept it and undo
months of commits.

### What the other surfaces say

| Moment | `show config running`, `ze doctor`, the history |
|--------|--------------------------------------------------|
| During the try, before the record is armed | No command is served |
| From there until the record ends | `show config running` answers the pushed text, because that is what runs. The history gains the version when the record ends |
| After a try that succeeded | The pushed text is the active version, and the version before it is the rollback |
| After a refusal | The stored configuration, with no trace of the file in the history. `ze show doctor` reports `doctor-config-push-not-applied` in the start that set the file aside, as a recent event. The event is in the memory of that Ze, so it ends when Ze restarts, or when 256 newer error events push it out. The local `ze doctor` does not read events. AC-29 of `spec-doctor-coverage-11-hub-engine.md` owns a lasting row for a push of an earlier start |

### Messages

Each one is an operator error on stderr and one log line with its code, because the
console of an appliance shows the log and not stderr. `F` is
`/perm/ze/config-pushed.conf`, and `<name>` is the name of the stored configuration.
The messages print both in full.

A refusal that can name its setting is given by that setting and the line, and not by
the refused value, because the value can be a secret. Any other refusal of the check
before the boot is printed whole, and it can quote the file. `ze config validate`
prints every refusal of a text whole, so the fix of a refused file starts with that
command. It accepts a file with no setting in it, and the message gives that reason
itself. When the boot refuses the text, the start prints its own error line first, as
for any configuration. That line gives the refusal whole, the value included.

| Case | Problem | Why | Fix | Code |
|------|---------|-----|-----|------|
| Refused before the boot | the configuration in `F` was not used, with the reason, or with the setting and the line when the refusal names a setting | Ze runs the configuration it already had. The file is now `F.refused` | `ze config validate F.refused`, correct what it reports, then use it again | `doctor-config-push-not-applied` |
| A `.taken` file is found | Ze did not keep the configuration in `F` | an earlier start took the file and ended before Ze stored the configuration, or could not remove the file. Ze gives a file one try, so it runs the configuration it already had. The file is now `F.refused` | `ze config validate F.refused`, correct what it reports, then use it again | `doctor-config-push-not-applied` |
| The boot refuses the text | Ze refused the configuration in `F`, with the line and the setting when the refusal names them | Ze starts again now with the configuration it already had, and keeps the file as `F.refused` | `ze config validate F.refused`, correct what it reports, then use it again | `doctor-config-push-not-applied` |
| Ze exits before it serves | Ze did not start with the configuration in `F`. The failure is on the lines above | the next start runs the configuration that Ze already had, and keeps the file as `F.refused`. A supervisor starts Ze again by itself | `ze start` | `doctor-config-push-not-applied` |
| The file cannot be read, or the folder cannot be synced | Ze could not use the file from `F`, with the cause | Ze runs the configuration it already had. The file is now `F.refused` | copy the file to `F` again, readable by the user Ze runs as, then restart Ze | `doctor-config-push-not-applied` |
| The file cannot be taken | Ze could not move `F`, with the cause | a file that Ze cannot move would run at each start and undo later commits. Ze runs the configuration it already had | `ze config import --name <name> F && rm F` | `doctor-config-push-not-applied` |
| `.taken` cannot be removed or renamed | Ze could not clear `F.taken`, with the cause | the file never runs again, but Ze takes no new file while it is there | `rm F.taken` | `doctor-config-push-not-cleared` |
| The store refuses the text after Ze serves | the message of a boot record that failed, as today, and: the next start runs the configuration that is stored | commits are refused until then, as today | `ze data check`, restart Ze, then use `F.refused` again if it is there | `doctor-store-integrity`, as today |

"Use it again" is the command `mv F.refused F` and the restart of Ze:
`ze signal restart` where `ze.gokrazy.enabled` is set, and the words of
`privilege.RestartRemedy` elsewhere. Only the operator gives a file a second try.

`NoRescueError` is not printed for a try. It speaks of the stored configuration, and
Ze did not refuse that one.

A file that Ze used gives one line on stderr and in the log at information level: the
file is now the active configuration, and it was removed from the inbox.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `cmd/ze` to `cmd/ze/hub` | A package variable set before `Run`, called once at most | No |
| Operator's file to the store | The boot record, with `StageMachineCandidate` and `PromoteCandidate`, before a commit can take the config lock | No |

### Changed-Wire Census

**Search evidence:** `grep -rIlE` over the whole checkout, with no filter on the file type, without `.git`, `tmp`, `bin`, `node_modules` and the ignored files, for `config-pushed`, the three key texts, `config-active-hash`, `HealthRevert`, `HealthPeerCallback` and the three `KeyConfig` names. Positive control: it finds the writers in `cmd/ze/pushed_config.go` and `cmd/ze/health_revert.go`. Every hit is Go or Markdown: no shell, Python, YANG or `.ci` file names any of them.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `/perm/ze/config-pushed.conf` | writer | An operator or a provisioning system, outside the repository | `docs/architecture/appliance/device-config.md` "Decisions" | Preserved: same path and same format |
| `/perm/ze/config-pushed.conf` | reader | `cmd/ze/pushed_config.go` `checkPushedConfig` | `readPushedConfig` | Changed: the file is taken, tried and removed |
| `meta/config/active-hash` | writer | `cmd/ze/pushed_config.go` `writeConfigActiveHash` | `KeyConfigActiveHash` | Removed. The fleet status has a field of the same name that does not come from this key |
| `meta/config/active-hash` | reader | None in the product. `cmd/ze/pushed_config_test.go` `TestConfigActiveHashWritten` | The same search | Removed with the test |
| `meta/config/last-known-good-pushed` | writer | `cmd/ze/health_revert.go` `HealthRevert.onHealthy` | `KeyConfigLastGoodPushed` | Removed |
| `meta/config/last-known-good-pushed` | reader | None in the product. `cmd/ze/health_revert_test.go` | The same search | Removed with the tests |
| `meta/config/health-revert-previous` | writer | `cmd/ze/health_revert.go` `HealthRevert.Start` | `KeyConfigPreviousActive` | Removed |
| `meta/config/health-revert-previous` | reader | `cmd/ze/health_revert.go` `HealthRevert.revert` | The same file | Removed |

A store that already holds one of the three keys keeps it, and nothing reads it.

`meta/config/last-known-good` is a fourth key and stays:
`internal/appliance/cmd_assemble.go` writes it when an image is built. That file
reads none of the four.

### Integration Points
- `run` in `cmd/ze/hub/main.go` - calls the handed step after `clearStaleCandidateOnBoot`
- `recordBootConfig` in `cmd/ze/hub/config_source.go` - publishes the text and removes the taken file
- `runOwnedDaemonStore` in `cmd/ze/ze_core_start_recovery.go` - executes Ze again, or prints the next command

### What goes with the monitor

| Item | Disposition |
|------|-------------|
| `HealthRevert`, `cmd/ze/health_revert.go` | Deleted |
| `hub.PeerLifecycleCallback` and its use in `runYANGConfig` | Deleted: the monitor was its one user |
| `registry.BGPBootstrap.HealthPeerCallback` and its reader in `internal/component/bgp/config/register.go` | Deleted |
| `registry.PeerLifecycleCallback`, `AddPeerLifecycleCallback` | Kept: the MRT plugin uses them through `registry.SetMRTPeerCallback`. Only the comment that names the monitor changes |
| `revertPushedConfig`, `writeConfigActiveHash` | Deleted |
| `KeyConfigActiveHash`, `KeyConfigLastGoodPushed`, `KeyConfigPreviousActive` | Deleted |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An image holds no active pointer before its first start | `internal/appliance/cmd_assemble.go` writes the template and no pointer | The record finds a pointer, and the version it names becomes the rollback, so the design holds | Code read on 2026-12-31: none of the keys that `cmd_assemble.go` writes is an active pointer, and on a first start `bootstrapConfigFromTemplate` writes the entry `file/active/<name>` alone. `TestPushedConfigFirstStart` starts from that state and passes on macOS. It builds no image | confirmed |
| A-2 | Nothing between the start of `run` and the try builds a value that keeps the module set | The recoveries read and write store keys only | A pushed external plugin could not publish its module | `pushed-config-external-plugin.ci`, which passed on Linux on 2026-12-31 at commit `3cbc081d9f`, with the four other functional tests: its plugin declares a YANG module, and Ze serves with the corrected file. Code read on 2026-12-31: no step between the start of `run` and the try calls `KeepsModuleSet`. No test covers a start that first finishes interrupted work | confirmed |
| A-3 | The user Ze runs as can rename a file in `/perm/ze` on an appliance | The live store needs write access to its folder, and the store of an appliance is there | The file is reported and not tried | Code read on 2026-12-31: the store of an appliance is `/perm/ze/database`, and `installBytes` in `internal/component/config/storage/tree.go` publishes each key by a rename out of a staging file made in `/perm/ze` itself. So a Ze that cannot rename there cannot store its boot record or a commit. `./le test qemu appliance-ota` starts such an appliance, commits a configuration and finds it after a reboot. It passed on 2026-12-31. No appliance was started with a file in the inbox. `TestPushedConfigNotTaken` covers the case where the rename fails | confirmed |
| A-5 | Nothing but `applyEvolutions` and `recoverBootConfig` writes the configuration between the taking of the file and the boot record | The callers of `initializeConfigSource`, `publishRecoveredConfig` and `StageMachineCandidate`, read on 2026-12-31. Every other version writer takes the config lock, which waits for the record. The record that `commit confirmed` saves first does not wait: R-8 | A failed try would leave its text in the store | `TestPushedConfigLeavesTheStoreUntilItServes`, which passes on macOS. It compares every configuration key after an evolution, up to the registration of the subsystems, and after the refusal of a newer release. For the rest of the start, the callers were read again on 2026-12-31: a try calls neither function. The other writers take the config lock first, except the web server, which writes only when no configuration exists | confirmed |
| A-4 | gokrazy and the systemd unit of Ze start Ze again after exit 1 | "Who starts Ze again" | A device whose pushed file cannot boot stays without Ze until someone starts it | Both sources read on 2026-12-31, and `TestUnitFileIntentionalRestartPolicy` for the unit. Nothing was run | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A valid file loses its try to a power failure, a kill or a passing fault of the host, such as a plugin that is slow to start | The message "Ze did not keep the configuration in" | Accepted: this is the cost of one try. The device runs a configuration that worked, the file is kept, and the message says how to use it again |
| R-2 | Ze serves with the pushed text and fails later. The text is the active version by then, so it stays | The last-stop record, and `ze doctor` | Accepted: the ruling wants a pushed file to stay as a normal commit does. `ze config rollback` goes back |
| R-3 | The removal of `.taken` fails after the text became the active version, and a commit follows. The next start says that Ze did not keep the file, although it ran | The code `doctor-config-push-not-cleared` before it | The message names both causes, so it is true here too. Nothing runs again, and the commit stays |
| R-5 | A try that fails leaves runtime state, such as a certificate authority that Ze made for an external plugin | The key `meta/ca/cert` | Accepted: it is no configuration. The next start with the default authority uses the same pair |
| R-7 | After the next restart, or after 256 newer error events, `ze show doctor` says nothing about a file that an earlier start refused | The event in `ze show doctor` until then, and the message and the log line of the start | Accepted here: a lasting row is AC-29 of `spec-doctor-coverage-11-hub-engine.md` |
| R-8 | An operator types `commit confirmed` during a try, before Ze serves, and Ze is killed before it serves. The saved record names the pushed text as the one to go back to, so the next start makes it the active version | None | Accepted: it needs a login, that command and a kill inside the few seconds of one start. A text that cannot boot can then fail at every start until `ze config rollback`. `ze config rollback` goes back |
| R-9 | A plugin refuses the pushed text after the interfaces took it. The start with the stored configuration corrects the interfaces that it names. What the file changed on another interface, such as an address, can stay until the machine restarts | The refusal names the plugin | Accepted: the stored configuration runs, and `docs/architecture/appliance/device-config.md`, "When the try fails", states the limit |
| R-4 | Another session has uncommitted edits in `cmd/ze/hub/main.go` and `cmd/ze/hub/doctor_codes.go` | `git status` | Commit whole files that compile, as `ai/rules/git-safety.md` says |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An appliance boots a configuration its operator did not choose |
| How is it reverted? | Single commit revert |
| Who else touches this path? | The two specs below |

### Other specs that this work makes wrong

They are listed here and not edited by this spec. The text of each correction goes on the page
`plan/handover/2026-12-30-close-the-old-handovers.md`, and "Work Not Done" names the two specs.

| Spec | What becomes wrong |
|------|--------------------|
| `plan/post-release/features/spec-install-9-cloud-init.md` | Its reader is `checkPushedConfig` in `cmd/ze/pushed_config.go`: a start takes the file, tries it once and removes it. Step 11 sends SIGHUP so that Ze takes the file, but only a start reads the inbox, so the agent must restart Ze. That is wrong today too. Its `cloud-init-done` marker stays necessary: without it, the agent would write the file at each boot, and each boot would undo later commits |
| `plan/post-release/features/spec-doctor-coverage-11-hub-engine.md` | AC-30 and AC-31 lose their subject, with their two codes and the rows for `health_revert.go`. AC-29 loses `config-active-hash`, its fix must name the `.refused` file, its code exists already as an event, and it can read the `.refused` file in place of a push outcome key. The mechanism row, the source list, the wire row, the planned tests and phase P5 name the monitor or the three keys |

## Wiring Test

The `.ci` files name another inbox with `ze.test.config.pushed.path`. Only a new
`zetest` file in `cmd/ze` registers that key, as a private key, so a shipped Ze
neither reads it nor lists it. The two other file names follow from that path. In
shipped code the path stays one unexported value with no setter.

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with a file in the inbox and an active version | → | the step that takes the file, `recordBootConfig` | `test/reload/pushed-config-runs-once.ci` |
| `ze start` with a refused file | → | the step that takes the file, `judgeConfigBeforeBoot` | `test/reload/pushed-config-refused.ci` |
| `ze start` with a file that declares an external plugin | → | `runYANGConfig`, `execAfterRefusedTry` | `test/reload/pushed-config-external-plugin.ci` |
| `ze start` with a file that declares an external plugin and holds an invalid service block | → | `runYANGConfig`, the load of a try with `infra.ReadConfigToStore` | `test/reload/pushed-config-invalid-service.ci` |
| `ze start` with a file that declares an external plugin and holds two services on one port | → | `runYANGConfig`, `infra.ReadConfigToStore`, `config.RefuseListenerConflict` | `test/reload/pushed-config-port-conflict.ci` |
| `ze start` with a file that a built-in plugin refuses | → | `runYANGConfig`, its case for an `*rpc.RPCCallError` | `test/reload/pushed-config-plugin-refuses.ci` |
| `ze start` with a file whose external plugin does not exist | → | `runOwnedDaemonStore` | `test/reload/pushed-config-plugin-missing.ci` |
| `ze start` after a start with a pushed file was killed | → | the step that settles an earlier try | `test/reload/pushed-config-start-killed.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A valid file in the inbox, on a device with an active version | `show config running` shows the pushed text, it is the active version, and the inbox folder holds none of the three file names | The previous version, in the history as the rollback |
| AC-2 | A valid file on a first start, with no active pointer | Ze runs the pushed text, and the configuration made from the template is a version in the history | That version, as rollback |
| AC-3 | After AC-1, an operator commits a change and restarts Ze | Ze runs the operator's change | The pushed version in the history |
| AC-4 | Ze stops at each row of "A stop between two steps" | The next start does what the row says. In each case one of two texts runs and is the active version: the pushed text, or the text that was stored. After that start neither the inbox file nor the `.taken` file is there | The `.refused` file in the second row. One more history entry with the pushed text after a stop inside the record: no pointer names it |
| AC-5 | A file with a syntax, schema or validation error, two services on one port, a BGP peer with no remote AS, two BGP peers with one address, an MCP, gNMI or looking glass listener that takes a password off loopback without TLS, an MCP certificate without its key, a looking glass, open or with a login, whose named certificate has no private key, a fault that only an in-process plugin verifier finds, or no setting in it. The gNMI listener is judged with the settings that the environment of Ze supplies: a file whose certificate comes from there has no fault. A REST, gRPC or MCP listener whose text names no credential is no such fault: that file gets its try | Ze runs the stored configuration in the same start. The file is at `.refused` with its bytes unchanged, and stderr and the log give the reason, or the setting and the line when the refusal names a setting. They also give that path and the fix of "Messages", which starts with `ze config validate`, the command that prints the whole refusal. `ze show doctor` reports `doctor-config-push-not-applied` in that start | The `.refused` file, because it can be the only copy |
| AC-6 | Each of the first four rows of "When a file operation or the store fails", and a file that Ze cannot read | Ze runs what the row says, and stderr and the log name the path and the cause. After a commit and a restart, Ze runs the commit | The file, under the name the row says. When a rename to `.taken` works again, Ze tries the file, because it never ran |
| AC-7 | On a device where a configuration has run, a file that declares an external plugin and holds a value the boot refuses, an invalid service block, a data-plane mismatch, or one of the other faults of AC-5. The same for a file, with such a plugin or without, that needs what this host cannot run or a kernel feature it lacks, or that holds a `pki` block that cannot be read or loaded, a daemon user that Ze cannot change to, plugin hub access lists that cannot be built, or a web server or managed listener whose certificate has no private key. The same for a file that a plugin which the configuration needs refuses in its handshake. A plugin that dies or does not answer is AC-12. A plugin that only an optional dependency loads is left out when it fails, as on each start, and is no fault of the file | The same command goes on to run the stored configuration, and no service runs with the file. After a refusal by a plugin, R-9 says what can stay of the file on an interface. Stderr and the log give the refusal, and the line and the setting when the refusal names them. `ze show doctor` reports `doctor-config-push-not-applied` and not `doctor-config-rescue`, and a commit is accepted | The file at `.refused`, for the operator to correct |
| AC-8 | The file of AC-7 on a new device, where no configuration has run | The same command goes on to run the configuration of the image. `NoRescueError` is not printed | The file at `.refused` |
| AC-9 | After AC-7, the operator corrects the file, puts it in the inbox and restarts Ze | Ze runs the corrected file, and it is the active version | The version it replaced, as the rollback |
| AC-10 | A confirmed commit was still open when Ze stopped, and the inbox holds a valid file | Ze reverts the open commit, then runs the pushed file | The reverted text in the history |
| AC-11 | A managed start, a start with an explicit file, or a start that runs an earlier configuration, with a file in the inbox | Ze runs what it runs without the file, and the file stays in the inbox | The file, for the next start that reads the inbox |
| AC-12 | A file that uses the section of an external plugin whose program does not exist, and the same for a start that is killed before Ze serves | Ze exits 1 and prints `ze start` as the fix. The killed start prints nothing. The next start runs the stored configuration, keeps the file as `.refused` and says so. A third start says nothing about the file | The file at `.refused` |
| AC-13 | A pushed text that a schema evolution changes, and a text of a newer Ze that the boot refuses | Until Ze serves, the store holds no version and no pointer that was not there before. Once Ze serves, the changed text is the active version, and the pushed text is in the history with its bytes unchanged. The text of the newer Ze is refused as in AC-7, and no older version replaces it | The pushed text, as the rollback of its changed form |
| AC-14 | A refused file that sets `environment` or `system log` values | The stored configuration runs with its own values for those settings | The refused text, at `.refused` |
| AC-15 | The store refuses the boot record of a pushed text | Ze goes on with the pushed text, and refuses each commit. The error has the code `doctor-store-integrity` and says that the next start runs the stored configuration. When the active pointer had moved, the next start runs the pushed text and removes the file | The `.taken` file, until the next start |
| AC-16 | A pushed text that Ze served with, and a later end of Ze with a non-zero status | The next start runs the pushed text | The previous version, as the rollback. It is not made active, because the ruling wants no undo |
| AC-17 | A start with a good file, with a refused file, and with no file | No start writes `meta/config/active-hash`, `meta/config/last-known-good-pushed` or `meta/config/health-revert-previous` | A key that an earlier Ze wrote stays in the store, and nothing reads it |

## 🧪 TDD Test Plan

### Unit Tests
All are in `cmd/ze`, on a temporary inbox folder and store, unless the row says otherwise.

| Test | Validates | Status |
|------|-----------|--------|
| `TestPushedConfigBecomesTheActiveVersion` | AC-1 | |
| `TestPushedConfigFirstStart` | AC-2 | |
| `TestPushedConfigInterrupted`, one case for each row | AC-4 | |
| `TestPushedConfigRefusedKeepsTheFile`, one case each for a malformed file, an empty file, a file of comments alone, two services on one port, a peer without its remote AS, two peers with one address, an MCP listener with a secret, a gNMI listener and a looking glass with a login, each off loopback without TLS, an MCP certificate without its key, and a fault only a plugin sees | AC-5 | |
| `TestPushedConfigMissingCredentialGetsItsTry` | AC-5, the listener that is left to the start | |
| `TestPushedConfigReadsTheEnvironmentOfZe` | AC-5, a gNMI certificate that the environment of Ze names | |
| `TestPushedConfigRefusedByTheHostStartsAgain`, in `cmd/ze/hub` | AC-7, a verdict about the host | |
| `TestPushedConfigNeedsAKernelFeature`, in `cmd/ze/hub` | AC-7, a kernel feature that this host lacks | |
| `TestPushedConfigHoldsAnExpiredCertificate`, in `cmd/ze/hub` | AC-7, an expired certificate. A plugin verifier refuses it at the load, so the test does not reach the load of the certificate store | |
| `TestPushedConfigNamesADaemonUser`, in `cmd/ze/hub` | AC-7, a daemon user on a Ze that runs as root | |
| `TestPushedConfigLeavesAServiceDown`, in `cmd/ze/hub` | AC-7, a web certificate with no private key | |
| `TestPushedConfigLeavesTheManagedListenerDown`, in `cmd/ze/hub` | AC-7, a managed listener whose certificate has no private key | |
| `TestReadConfigToStoreRefusesALookingGlassWithoutAKey`, in `internal/component/config/infra` | AC-5, a looking glass certificate with no private key | |
| `TestPushedConfigNotTaken`, one case for each of the first four rows of the table, and one for a file that cannot be read | AC-6 | |
| `TestPushedConfigRefusedAtBootRunsTheStoredOne`, on a first start, with the self-execution replaced: the environment has no mark | AC-8 | |
| `TestPushedConfigMessages`, one case for each row of "Messages", with its code | "Messages" | |
| `TestPushedConfigLeavesTheStoreUntilItServes`, in `cmd/ze/hub`, one case for an evolution and one for a newer release | AC-13 | |
| `TestJudgeConfigBeforeBootPublishesNothing` | AC-14 | |
| `TestPushedConfigRecordFails`, in `cmd/ze/hub`, one case before the active pointer moved and one after | AC-15 | |
| `TestPushedConfigNotReadByOtherStarts` | AC-11 | |
| `TestPushedConfigTakenAfterTheConfirmWindow`, in `cmd/ze/hub` | AC-10 | |
| `TestStartWritesNoRemovedKey`, one case each for a good file, a refused file and no file. It names the three keys by their text | AC-17 | |

### Functional Tests
Each needs `option=storage:value=disk`.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `pushed-config-runs-once` | `test/reload/pushed-config-runs-once.ci` | Push a file, restart, kill Ze and start it again, commit a change, restart again (AC-1, AC-3, AC-16) | |
| `pushed-config-refused` | `test/reload/pushed-config-refused.ci` | Push a file with an error (AC-5) | |
| `pushed-config-external-plugin` | `test/reload/pushed-config-external-plugin.ci` | Push a file that only the boot can refuse, then a corrected one (AC-7, AC-9) | |
| `pushed-config-invalid-service` | `test/reload/pushed-config-invalid-service.ci` | Push a file that declares an external plugin and holds an invalid authorization profile, which a stored configuration would start with (AC-5, AC-7) | |
| `pushed-config-port-conflict` | `test/reload/pushed-config-port-conflict.ci` | Push a file that declares an external plugin and gives the web and SSH servers one address and port. A stored configuration like that would start with one of them down (AC-5, AC-7) | |
| `pushed-config-plugin-refuses` | `test/reload/pushed-config-plugin-refuses.ci` | Push a file with an sFlow collector and no agent address, which only a plugin refuses. The file declares no external plugin (AC-7) | |
| `pushed-config-plugin-missing` | `test/reload/pushed-config-plugin-missing.ci` | Push a file whose external plugin does not exist, then start Ze again (AC-12) | |
| `pushed-config-start-killed` | `test/reload/pushed-config-start-killed.ci` | Push a file whose external plugin never declares itself, kill Ze while it waits for the plugin, then start Ze twice (AC-12) | |

The removal of the monitor has no test: its revert never changed what ran, so a
test of a closed session would pass before the change too. Each `.ci` file starts as
a draft in `test/draft/reload/`.

### Existing tests that change

An independent agent on `ze-test-judge` approves each row.

| Test | Change | Reason |
|------|--------|--------|
| `TestAutoRevertOnRuntimeFailure`, `TestHealthCheckPassesWithoutFlap`, `TestRevertFallsBackToSeedConfig`, `TestHealthMonitorEndsWithTheHub` (`cmd/ze/health_revert_test.go`) | Deleted with the file | They test the monitor the ruling removes |
| `TestConfigActiveHashWritten` (`cmd/ze/pushed_config_test.go`) | Replaced by `TestStartWritesNoRemovedKey` | The key goes. Nothing read it |
| `TestBootWithValidPushedConfig` | Replaced by `TestPushedConfigBecomesTheActiveVersion` | It asserts the entry that no start reads when a pointer exists |
| `TestBootWithInvalidPushedConfigFallsBack` | Replaced by `TestPushedConfigRefusedKeepsTheFile` | It asserts that the refused file is deleted |
| `TestCheckPushedConfigRemoveError` | Replaced by `TestPushedConfigNotTaken` | The failing call is now the rename. The stored configuration still boots |
| `TestBootWithSeedConfigOnly` | Calls the new function, same assertion | The function it calls goes |
| `TestRescueLeavesStoreUnchanged` (`cmd/ze/hub/rescue_store_test.go`) | Writes `zefs.KeyConfigLastKnownGood.Pattern` in place of the removed `KeyConfigLastGoodPushed` | The key goes. The comparison of the whole store stays |
| `TestBootstrapRoundTrip` (`internal/component/plugin/coordinator_test.go`) | Loses the `HealthPeerCallback` field and its fake | The field goes. Every other field is still compared |

These keep their assertions. The comments of the second one name `config.LoadConfig` and
change to `config.ReadConfig`, and its calls hand that load to `judgeConfigBeforeBoot`,
which now takes the load to use as an argument: `TestLastKnownGoodHashVerification`,
`TestJudgeConfigBeforeBootHandsLoadConfigThePlugins`, the tests of `ConfigRefused` in
`cmd/ze/hub/rescue_test.go`, the tests of `internal/appliance/cmd_assemble_lkg_test.go`,
and `TestConfigWriteDoesNotDropStateKey`, which uses the text of a removed key as a
plain key name.

## Subsystems changed

- `cmd/ze` - the step that takes the file replaces the write of the legacy entry, the launcher executes Ze again without the mark after a refused try, the judgment before the boot publishes nothing, the monitor goes, and a test-build file names another inbox
- `cmd/ze/hub` - the start gets the pushed text, its load leaves no block of that text out, the evolution and the downgrade recovery publish nothing during a try, the boot record publishes the text and removes the file, two event codes, the removed callback, a refusal of the text that starts Ze again when the text is a pushed one, also where another text exits 1 or runs without the service, and the comments of `ConfigRefused` that name a pushed file
- `internal/component/plugin/registry` - the monitor's bootstrap field goes, and two comments change: the one that names the monitor, and the one of `FatalOnConfigError`
- `internal/component/bgp/config` - the reader of that field goes
- `internal/component/config` - the listener conflict check of a reload gets a name that other packages can call, `RefuseListenerConflict`
- `internal/component/config/infra` - `ReadConfigToStore`, the load of a text that becomes the active version, here because this package can ask the BGP engine about its peers. One comment changes too: where a pushed file with a bad authorization profile is refused
- `internal/component/config/storage` - comments only: the callers of `StageMachineCandidate`, and the one that names `writeConfigActiveHash`
- `pkg/zefs` - three keys go
- `internal/le/arch/fspersistence` - one allowlist entry, because Ze renames a file that an operator owns

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG, CLI, completion, pipes | N-A | No setting and no command changes |
| Env var registration | Yes | One private key, in the `zetest` build only |
| Functional test | Yes | The eight `.ci` files above |
| Doctor check for runtime dependencies | No | The inbox is optional. A start without it is normal |
| Doctor code per problem class | Yes | Two event codes of `cmd/ze/hub`, registered with `diagnostic.RegisterEventCode` and raised on the report bus, so the recent-events check shows them in `ze show doctor` until Ze restarts or 256 newer error events push them out. The event text is fixed and holds no value of the file. `doctor-config-push-not-applied`: Ze did not keep the file. `doctor-config-push-not-cleared`: the `.taken` file could not be removed or renamed. A boot record that fails keeps `doctor-store-integrity`. A lasting row for a push of an earlier start is AC-29 of `spec-doctor-coverage-11-hub-engine.md` |
| Prometheus | N-A | It happens once, before Ze serves |

### Documentation Update Checklist
- [x] `docs/architecture/appliance/device-config.md` - the three file names, the one try, the steps after a stop, and what the load of a pushed text refuses. The monitor and the three keys go
- [x] `docs/architecture/core-design.md` section 21 - the inbox paragraph
- [x] `docs/architecture/hub-architecture.md` - the two places that name `checkPushedConfig`, `HealthRevert` and the undo of a pushed file. The self-execution without the mark is added to "Starting from an earlier accepted configuration"
- [x] `docs/architecture/appliance/remote-operations.md` - the sentence about the boot monitor
- [x] `docs/architecture/appliance/README.md`, `cmd/ze/README.md` - the index lines "legacy boot inbox" and "health revert"
- [x] `docs/architecture/storage-backends.md` "The boot record" - the record of a pushed text, and what a crash before it costs
- [x] `docs/functional-tests.md` - the test key
- [x] The ruling as a row of `## Design decisions` in `docs/architecture/appliance/device-config.md`
- [x] The texts of "What each page will say" for the first five rows, in `655cdb47f5`
- [x] The "It forbids" cell of the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, in `a2f8da164f`
- [x] The entry of `FatalOnConfigError` in `docs/architecture/plugin/plugin-system.md`, the same field in `docs/architecture/api/architecture.md`, and the paragraph on a plugin that refuses in `docs/architecture/appliance/device-config.md`, in `c6a92fcebe`
- [x] The Decision cell of 2026-11-28 in `docs/architecture/api/process-protocol.md`, in `a2f8da164f`

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | none: `grep -rn "config-pushed" features` | |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/appliance.md` | The inbox paragraph and "Boot-time pushed-file monitor" |
| Website-only | none: `grep -rn "config-pushed\|last-known-good-pushed" website` finds one published change note, which stays as written | |
| Comparison | `website/compare/nos.md`, from `website/data/comparisons/nos.json` | The "Rollback/revert" row said that Ze has a health revert and linked `cmd/ze/health_revert.go`. The first search missed it, because the row names neither the path nor a key |
| Wiki, updated by the wiki sync | `../wiki/appliance.md` | The paragraph on stored startup |

## Design presentation

### What changes

A configuration file copied to `/perm/ze/config-pushed.conf` gets one try at the next
start of Ze. Ze starts with it, and the stored configuration does not change until Ze
serves. Then the file becomes the active configuration and is removed, and the
previous configuration is in the history. A commit made afterwards stays.

When the try does not get that far, for any reason, Ze runs the configuration it
already had, and keeps the file as `config-pushed.conf.refused`. There is no second
try, so a bad file costs one start. A valid file whose first start is cut by a power
failure is kept in the same way, and must be pushed again. The 30 second monitor and
its revert are removed.

| Step of the start | Before | After |
|-------------------|--------|-------|
| `cmdStart` | writes the file to an entry, starts the monitor | hands the step that takes the file to the hub |
| `hub.Run`, after it read the stored configuration | runs the stored configuration | renames the file to `.taken`, judges it, and runs its text from memory |
| The boot record, once Ze serves | changes nothing when an active version exists | makes the text the active version, then removes `.taken`. Commits wait for it |
| The next start, when `.taken` is still there | - | renames it to `.refused`, and runs the stored configuration |

### Before and after

1. A valid file on a running appliance.
   - Before: Ze prints `config: using pushed config from /perm/ze/config-pushed.conf`, runs the old configuration, and prints the same line at each start.
   - After: Ze runs the file, and says once that it is the active configuration and was removed from the inbox.
2. A file with an error.
   - Before: `warning: pushed config invalid, ignoring`, the reason, and the file is deleted.
   - After: Ze runs the configuration it had. It prints the reason, or the line and the setting, then the path `/perm/ze/config-pushed.conf.refused`, the `ze config validate` command that prints the whole reason, and the command that puts the corrected file back in the inbox.
3. A BGP session closes 10 seconds after the start.
   - Before: the log says that Ze reverted the configuration, and it did not.
   - After: the pushed configuration stays. The operator goes back with `ze config rollback`.
4. A file that declares an external plugin and holds a bad value, which only the boot can see.
   - Before: on a first start, Ze deletes the file and stops, and the next start runs the configuration of the image. On any later start the file never runs, and Ze says that it uses it.
   - After: Ze names the line and the setting, starts again by itself in the same command, and runs the configuration it had. The file is `config-pushed.conf.refused`.
5. A file that uses the section of an external plugin whose program is not on the device.
   - Before: as in 4.
   - After: Ze says which plugin failed and stops with exit 1. The appliance or systemd starts it again, and it runs the configuration it had. After a start by hand, the message ends with `fix: ze start`.
6. The power fails while Ze starts with a valid file.
   - Before: on a first start the file runs at the next start. On any later start it never runs.
   - After: the next start runs the configuration it had, says that it did not keep the file, and gives the command that uses it again.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Make the text the active version before the boot (`storage.ImportConfig`), and put the previous version back when the start fails | A crash or a power failure leaves nobody to put it back, and Ze then fails at every start. It also needs a second store handle and a rule that says whether the text ever ran |
| Try the file again after a crash or a power failure, with a count of the tries | A file that crashes Ze or the machine costs more starts, and the count is one more thing to store and to clear. Ze cannot tell a power failure from a crash that the file caused |
| Exit 1 after every failed try, and never execute Ze again | The decision of 2026-12-24 forbids an exit 1 on a refused text while a configuration that works is there. A start by hand would also need a second command |
| Execute Ze again after every failed try, a failed plugin included | The decision of 2026-12-24 says that a plugin which fails while it starts still stops the start |
| Use the mark of the earlier configuration for the self-execution | Ze would skip the inbox, report that it refused the stored configuration, and refuse commits. None of that is true here |
| Take the file in `cmdStart`, where it is read today | The hub reverts an open confirmed commit after that, and judges the text against the wrong stored configuration |
| Load a try as a start loads the stored configuration, and leave out an invalid service block, a BGP peer with no remote AS or one of two services on one port | A text that a commit refuses would become the active version, and Ze would refuse each later commit that keeps the fault. The tolerant start keeps the router reachable, and here the stored configuration does that |
| Make each refusal by a plugin end the start of a pushed text, also from a plugin that only an optional dependency loads | This work built it as a start setting and removes it. The independent review found no pushed file that needs it: a plugin that the configuration needs ends the start without it. It also did harm: an ad-hoc plugin session that refused its configuration before the start was complete could end the try of a valid file |
| Remove the file without taking it first | When the removal fails, or the power, each start runs the file again and undoes later commits |

### Documents departed from

Seven rows depart. Six of them depart for a pushed text only. In five of these a start
leaves out the part with the fault and runs the rest. The rule for a pushed text is that
Ze runs with a fault only when it has nothing better to run. The sixth is the row of that
rule itself, the second row of 2026-12-31 in
`docs/architecture/appliance/device-config.md`, which has two exceptions. The six decisions
stay for the stored configuration and an explicit file. The pages of the first five hold the
texts of "What each page will say" since commit `655cdb47f5`. The cell of `device-config.md`
changes after the approval of this design, as the one of `process-protocol.md` does.

The seventh, the row on the optional plugin, departs from an exception alone. The same
commit added that exception, and this design takes it back, so the decision of 2026-11-28
holds for a pushed text too. Its page changes after the approval of this design. No word
of Thomas changes.

| Page, section and row | Before: the row applied to a pushed file | After |
|-----------------------|------------------------------------------|-------|
| `docs/architecture/core-design.md`, "Design decisions", 2026-11-26, "Ze always starts" | A file with an invalid authorization profile, or with the web and SSH servers on one port, runs without that service and becomes the active configuration. Ze then refuses each commit that keeps the fault | Ze refuses the file whole with the reason, runs the configuration it had, and keeps the file as `.refused` |
| `docs/architecture/core-design.md`, "Design decisions", 2026-11-26, the data-plane mismatch | A file with a feature that programs only the Linux kernel, while the interfaces run on VPP, runs with that feature off and becomes the active configuration | The same as above |
| `docs/architecture/core-design.md`, "Design decisions", 2026-12-01, the incomplete BGP peer | A file with ten good BGP peers and one with no remote AS runs the ten and becomes the active configuration | The same as above. The ten peers of the file do not start, and the peers of the stored configuration do |
| `docs/architecture/config/syntax.md`, "Design decisions", 2026-12-25, the watchdog route | A file with a duplicate watchdog route leaves down the peers that the route reaches, runs the others and becomes the active configuration | The same as above |
| `docs/architecture/pki/tls-listeners.md`, "Design decisions", 2026-11-26, the certificate | A file whose looking glass or web server names a certificate with no private key runs without it and becomes the active configuration | The same as above |
| `docs/architecture/api/process-protocol.md`, "Design decisions", 2026-11-28, the optional plugin | With the exception that the row holds now, a file that such a plugin refuses is refused whole, and Ze runs the configuration it had | Ze leaves the plugin out, as on each start, reports it, and runs with the file. The exception goes from the page |
| `docs/architecture/appliance/device-config.md`, "Design decisions", 2026-12-31, the faulty service | A file with an MCP listener and no secret in its text is refused, also when Ze is started with `--mcp-secret`. A file is refused whole when such an optional plugin refuses its configuration | The file gets its try. With no credential from anywhere, the listener stays down and is reported. Ze leaves the plugin out, reports it, and runs with the file |

#### What each page will say

The first five texts stand at the end of the Decision cell of their row, and nothing else
in the row changed. The sixth replaces the whole Decision cell of its row: it is the cell
as it was before commit `655cdb47f5`. The seventh is the "It forbids" cell of its row. The
last one is no row: it is the entry of `FatalOnConfigError`, which names no pushed file.

| Page and row | Text |
|--------------|------|
| `docs/architecture/core-design.md`, 2026-11-26, "Ze always starts" | "One exception, for the text of a pushed file: a fault in one service refuses that text whole, and Ze runs the stored configuration, which is there to run (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). The wording of this exception is the main session's, not Thomas's." |
| `docs/architecture/core-design.md`, 2026-11-26, the data-plane mismatch | "One exception, for the text of a pushed file: such a mismatch refuses that text whole, by the verdict of a commit, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). The wording of this exception is the main session's, not Thomas's." |
| `docs/architecture/core-design.md`, 2026-12-01, the incomplete BGP peer | "One exception, for the text of a pushed file: a peer that the load of that text refuses makes Ze refuse the text whole, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`)." |
| `docs/architecture/config/syntax.md`, 2026-12-25, the watchdog route | "One exception, for the text of a pushed file: such a route refuses that text whole, as it refuses a commit, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`)." |
| `docs/architecture/pki/tls-listeners.md`, 2026-11-26, the certificate | "One exception, for the text of a pushed file: a web server, a looking glass or a managed listener of the plugin hub whose certificate cannot be presented refuses that text whole, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). The wording of this exception is the main session's, not Thomas's." |
| `docs/architecture/api/process-protocol.md`, 2026-11-28, the optional plugin | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails, and ze starts without it under `doctor-plugin-stopped`; a written block, a hard dependency, a `fatal` policy and every reload stay fail-closed" |
| `docs/architecture/appliance/device-config.md`, the second row of 2026-12-31, "It forbids" | "Making a pushed file the active configuration when a commit of the same text is refused, with two exceptions. The first is a REST, gRPC or MCP listener whose text names no credential. The text alone does not say that this is a fault, because the credential can come from the way Ze is started. Without one, the listener stays down and is reported. The second is a plugin that only an optional dependency loads, and that fails or refuses its configuration. The file does not name that plugin, so Ze leaves it out and reports it, as at each start (the row of 2026-11-28 in `docs/architecture/api/process-protocol.md`, `## Design decisions`). Leaving a service out of a pushed file and running the rest. Refusing a stored configuration whole for one faulty service. The wording of this row is the main session's, not Thomas's: `plan/records/ruling-pushed-config-runs-once.md` holds his words." |
| `docs/architecture/plugin/plugin-system.md`, the entry of `FatalOnConfigError` | "The plugin REFUSING its configuration ends the start also when Ze could run without the plugin, because only an optional dependency loads it. A plugin that the configuration names, or that such a plugin needs, ends the start when it fails, whatever this field says (`optionalOnlyStartups`, `internal/component/plugin/server/startup_optional.go`). A failure to DELIVER the configuration (a closed connection, a timeout, a canceled context) is not a refusal, and this field does not count it (`isConfigRefusal`, `internal/component/plugin/server/startup.go`)" |

The design departed from the statements below too. This work corrected their pages in
commit `3cbc081d9f`:

| Page and section | It said before this work | It says now |
|------------------|--------------------------|-------------|
| `docs/architecture/hub-architecture.md`, "What the daemon does at start" | Of a pushed config and of the config a managed edge fetches: "a refusal there undoes their application through `hub.ConfigRefused` and ends the process" | "A pushed text is not stored before Ze serves, so there is nothing to undo: Ze executes itself once and runs the stored configuration". The undo stays for the managed edge |
| `docs/architecture/hub-architecture.md`, "Starting from an earlier accepted configuration" | Only the restart with the mark, for every refused text | That restart "is the way back from the stored configuration and from an explicit file". For a pushed file "the launcher executes the binary without the mark" |
| `docs/architecture/storage-backends.md`, "The boot record" | "A crash between serving and the record loses nothing", with no exception | The sentence stays, and the section adds the pushed file: "For such a file a crash before the record costs the try" |
| `docs/architecture/appliance/device-config.md`, "Legacy boot inbox", now "Boot inbox" | "Invalid input is logged and the inbox file is deleted." | The section lists `config-pushed.conf.refused`: "Ze did not keep this file. It holds the last one only, and Ze never reads it" |
| `docs/architecture/appliance/device-config.md`, "Decisions" | "The startup hash is stored at `meta/config/active-hash`", "The monitor writes the previous legacy entry, then the seed fallback" and "The boot monitor lasts 30 seconds" | The three rows are gone. The ruling of 2026-12-31 removes the monitor. The hash went because nothing read it |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | What a pushed file with one faulty service does. The example was a file with ten good BGP peers and one with no remote AS | (a) recommended: refuse the whole file, run the previous stored configuration, and keep the file with the reason; (b) run the file without the faulty part, make it the active configuration, and refuse later commits until the fault is fixed | Thomas answered on 2026-12-31 (typed): "the rule should be that we want the best possible software. So what do you believe our rule should be?" The main session answered (a), with this rule: Ze runs with a fault only when it has nothing better to run. Thomas then wrote (typed): "we should fix it". The wording of the rule, and the reading of "we should fix it" as a go-ahead for (a), are the main session's (`plan/records/ruling-pushed-config-runs-once.md`) |

The earlier choice about a first start is gone: Ze runs the configuration of the image in
the same command, and no report says that it ran before.

## Implementation Steps

1. **Phase: wiring** - the test key, the step in `run`, and the `.ci` files, which fail.
2. **Phase: one try** - the unit tests, then the step that takes the file, the start without publication, the boot record, the self-execution without the mark, the messages and the two event codes. `checkPushedConfig`, `revertPushedConfig` and `writeConfigActiveHash` go first.
3. **Phase: monitor** - delete the items of "What goes with the monitor", with their tests.
4. **Phase: pages** - each page above changes in the phase that makes it wrong. This phase checks that none is left.

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| A valid file runs once, becomes the active version and is removed (AC-1, AC-2, AC-3, AC-16) | `pushed-config-runs-once.ci`, `TestPushedConfigBecomesTheActiveVersion`, `TestPushedConfigFirstStart` |
| A stop at each step leaves one of the two texts running and no second try (AC-4, AC-12) | `TestPushedConfigInterrupted`, `pushed-config-start-killed.ci`, `pushed-config-plugin-missing.ci` |
| A refused file is kept byte for byte, with its reason and fix (AC-5, AC-6) | `pushed-config-refused.ci`, `TestPushedConfigRefusedKeepsTheFile`, `TestPushedConfigNotTaken`, `TestPushedConfigMessages` |
| A text only the boot can refuse makes Ze start again without the mark (AC-7, AC-8, AC-9) | `pushed-config-external-plugin.ci`, `pushed-config-invalid-service.ci`, `pushed-config-port-conflict.ci`, `pushed-config-plugin-refuses.ci`, `TestPushedConfigRefusedAtBootRunsTheStoredOne`, `TestPushedConfigRefusedByTheHostStartsAgain`, `TestPushedConfigNeedsAKernelFeature`, `TestPushedConfigNamesADaemonUser`, `TestPushedConfigLeavesAServiceDown`, `TestPushedConfigLeavesTheManagedListenerDown` |
| The file is taken after an open confirmed commit is reverted (AC-10) | `TestPushedConfigTakenAfterTheConfirmWindow` |
| Managed, explicit-file and earlier-configuration starts leave the inbox alone (AC-11) | `TestPushedConfigNotReadByOtherStarts` |
| Nothing is stored before Ze serves, and a store that refuses the record is reported (AC-13, AC-15) | `TestPushedConfigLeavesTheStoreUntilItServes`, `TestPushedConfigRecordFails` |
| The check before the boot publishes no setting (AC-14) | `TestJudgeConfigBeforeBootPublishesNothing` |
| The monitor and its three keys are gone (AC-17) | `TestStartWritesNoRemovedKey`; `git grep` for each name that "What goes with the monitor" deletes finds no product code. Tests still hold the key texts |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | The text passes `infra.ReadConfigToStore` before the boot, and again as the load of the boot. When the file, the stored configuration or the command line declares an external plugin, the boot's load alone gives the full verdict. That load leaves no block out, and refuses a listener conflict, a refusal of an in-process plugin verifier, a refused or incomplete BGP peer, and an MCP, gNMI or looking glass listener that takes a password off loopback without TLS. A REST, gRPC or MCP listener whose text names no credential passes it, and the start keeps that listener down |
| Change between check and use | `take` reads the new file once, after the rename. The bytes that were judged are the bytes that the start parses and the boot record stores |
| Path | The inbox path is one unexported value. Only a `zetest` build can name another |
| Repeated failure | A file that crashes Ze costs one start: a `.taken` file never boots. R-8 is the accepted exception |
| Information leakage | A refusal that names its setting leaves the value out. Any other refusal, and the boot's own error line, can quote a word of the file. Events hold fixed text |
| Privilege | Ze does not check the owner or the mode of the file, so the folder is the guard. The image makes `/perm/ze` mode 0700 and owned by root, the user gokrazy runs Ze as. Who can write there can already change the store in it |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-17 all demonstrated
- [x] Wiring Test table complete
- [ ] The scoped tests pass in the main checkout: `./le test unit pkg path cmd/ze/`, `./le test unit pkg path cmd/ze/hub/`, `./le test unit pkg path internal/component/plugin/`, `./le test unit pkg path internal/component/bgp/config/`, `./le test unit pkg path internal/component/config/`, `./le test unit pkg path internal/component/config/infra/`, `./le test unit pkg path internal/component/config/storage/`, `./le test unit pkg path pkg/zefs/`, `./le test unit pkg path internal/le/arch/fspersistence/`, `./le test functional reload`. The eight `pushed-config-*` tests of that suite count here. The other reds of the suite are outside this work, and "Other runs" below names them
- [x] Each changed test has the approval of an independent judge
- [x] Every A-N confirmed or broken

### TDD
- [x] Tests written
- [ ] Tests FAIL
- [ ] Tests PASS

## Implementation Summary

The main session ran every command whose result is given here.
The closing agent read the tests and the code.

### What Was Implemented
- `cmd/ze/pushed_inbox.go`: a start takes the file of the inbox for one try, and settles the file of an earlier one.
- `cmd/ze/hub/pushed_try.go`: the hub runs the text from memory. The boot record makes it the active version and removes the file.
- `cmd/ze/ze_core_start_recovery.go`: Ze executes itself without the mark after the boot refused a pushed text, and reports a start that ended before it served.
- `cmd/ze/pushed_inbox_report.go`: the messages, the log lines and two event codes.
- `internal/component/config/infra/store_text.go`: `ReadConfigToStore`, the load of a pushed text, before the boot and in it.
- The monitor, its peer callback, its bootstrap field and the three store keys are deleted.
- Commits: `3cbc081d9f` (the work), `05b8ab5736` (a comment), `13ed7414db` (fixes of the review), `20747487b9` (a test helper), `c302894d29` (the strict load of a try), `43d385d0d5` (the listener conflict and the plugin verifiers), `4026604bd0` (the BGP peers), `54dc0a044d` (the listeners without TLS, and the verdict about the host), `e83e4d0e37` (a finding with no reason, the environment of Ze for gNMI, and the missing kernel feature), `c15526ae0c` (the certificate block, the daemon user and the access lists of the plugin hub), `e1ebe76bf9` (the daemon user, at the first check), `e81c063810` (a page correction), `363ba2c460` (the certificate of the web server and of an open looking glass), `b10a88d86e` (a plugin that refuses its configuration, and the certificate of the managed listener), `8fe9d0b61e` (a page: what a refused file can leave on an interface), `b1dd1148d8` (this spec, with the design approved before the start setting was removed), `655cdb47f5` (the exceptions of a pushed file on six pages), `8510b5aa9b` and `4b4b064f00` (`pushed-config-plugin-refuses.ci`), `2b7c1d0461` (a nil check), `c6a92fcebe` (the start setting is removed, and the comment and the pages on `FatalOnConfigError` are corrected), `6f3311aaa6` (this spec, with the approved design), `a2f8da164f` (the cells of `process-protocol.md` and `device-config.md`).

### Bugs Found/Fixed
- A forced stop during the record of a pushed file promised that the next start records it. `TestStopDuringPushedRecordSaysWhatForcingCosts`.
- A refusal that names its setting gave no reason and no way to read it. `TestPushedConfigReasonHoldsNoValue` and `TestPushedConfigMessages`.
- A pushed file that declares an external plugin was loaded with the lenient load of a start, so a file that a commit refuses could become the active version. Fixed in `c302894d29`. `pushed-config-invalid-service.ci`.
- The strict load did not refuse two services on one port, a fault that only a plugin verifier finds, or a BGP peer that is incomplete or has the address of another. Such a file became the active version, and Ze refused every later commit that kept the fault. Fixed in `43d385d0d5` and `4026604bd0`. `pushed-config-port-conflict.ci` and four cases of `TestPushedConfigRefusedKeepsTheFile`.
- The load accepted an MCP, gNMI or looking glass listener that takes a password off loopback without TLS. It stayed down, and Ze refused later commits. Fixed in `54dc0a044d`. Three cases of `TestPushedConfigRefusedKeepsTheFile`, which fail without the check.
- A verdict of the boot about the host ended the start of a pushed file with exit 1, and after a start by hand nobody starts Ze again. Fixed in `54dc0a044d`. `TestPushedConfigRefusedByTheHostStartsAgain`.
- `54dc0a044d` made two files worse. An MCP certificate without its key ended the start with a panic, and a gNMI listener was refused for a certificate that the environment of Ze supplies. Fixed in `e83e4d0e37`. One more case of `TestPushedConfigRefusedKeepsTheFile`, and `TestPushedConfigReadsTheEnvironmentOfZe`.
- Four more refusals ended the start of a pushed file with exit 1. The missing kernel feature is fixed in `e83e4d0e37`, with `TestPushedConfigNeedsAKernelFeature`. The certificate block and the access lists of the plugin hub are fixed in `c15526ae0c`, and no test reaches those lines. The daemon user is fixed in `c15526ae0c` and, for a Ze that runs as root, in `e1ebe76bf9`, with `TestPushedConfigNamesADaemonUser`.
- A web server, or an open looking glass, whose certificate has no private key stayed down, and the file became the active version. Fixed in `363ba2c460`. `TestPushedConfigLeavesAServiceDown` and `TestReadConfigToStoreRefusesALookingGlassWithoutAKey`.
- A file that a plugin which the configuration needs refuses in its handshake ended the start with exit 1, and after a start by hand nobody starts Ze again. It did not become the active version: this section first said that it did, and that was wrong. Fixed in `b10a88d86e`. `pushed-config-plugin-refuses.ci`.
- The managed listener of the plugin hub stayed down for a certificate with no private key, and the file became the active version. Fixed in `b10a88d86e`. `TestPushedConfigLeavesTheManagedListenerDown`.
- `b10a88d86e` also added a start setting that made each refusal by a plugin end the start of a pushed text. No pushed file needs it, and an ad-hoc plugin session that refused its configuration before the start was complete could end the try of a valid file. `c6a92fcebe` removes the setting and its test.
- That setting was read without a check that the server has a configuration, so a refusal in the ad-hoc session tests ended in a nil pointer panic. The daemon always passes a configuration, so no running Ze could meet it. Found on Linux at `b10a88d86e`, and fixed in `2b7c1d0461`.
- `pushed-config-plugin-refuses.ci` failed on Linux at `b10a88d86e`: SSH opens there before the plugin gives its verdict, so the SSH server of the try answered and the test took it for the stored configuration. `8510b5aa9b` gave the pushed file another port, and the test failed again, because `ready=` takes `$PORT2` literally. In `4b4b064f00` the pushed file has no SSH server. Ze did the right thing in each of these runs.

### Documentation Updates
- Every page of the "Documentation Update Checklist" changed in `3cbc081d9f`, and `device-config.md` and `storage-backends.md` again in `13ed7414db`. `c302894d29`, `43d385d0d5`, `4026604bd0`, `54dc0a044d` and `e83e4d0e37` changed `device-config.md` with the load. `e1ebe76bf9`, `e81c063810`, `363ba2c460`, `b10a88d86e` and `8fe9d0b61e` changed the same page with the later refusals. `c15526ae0c` changed no page. `655cdb47f5` put the exceptions of a pushed file on six pages. `c6a92fcebe` corrected `plugin-system.md`, `device-config.md` and `docs/architecture/api/architecture.md`. After the approval, `a2f8da164f` put back the cell of `process-protocol.md` and changed the "It forbids" cell of `device-config.md`.
- Public pages: `docs/guide/appliance.md` and `website/data/comparisons/nos.json`, both in `3cbc081d9f`. `features/config-rescue.md` is corrected by this closure.
- `git grep -l config-pushed` names no other user page. `git grep` for each deleted name finds tests, audits and specs only.
- Read against the change and still right: `docs/guide/operations.md` and `website/use-cases/fleet-management/index.md`.
- `./le doc check all` fails on generated pages only: the pages of single commands in `../gh-pages` and the command catalogue of `../wiki`. No command changes here. One run also named `ai/PACKAGE-MAP.md`, a generated file, as absent; the run before it resolved every anchor.
- Wiki page left behind until the next wiki sync: `../wiki/appliance.md`, the paragraph on stored startup.

### Deviations from Plan
- The fix of a refused file starts with `ze config validate` on the kept file. The first design gave the reason alone.
- A try gets the strict load (`infra.ReadConfigToStore`), and not the load of an ordinary start. The design first let the boot judge a pushed file as a stored one.
- The design approved in `b1dd1148d8` held a start setting, `ServerConfig.RefusedConfigEndsStart`, that made each refusal by a plugin end the start of a pushed text. It is removed, and the decision of 2026-11-28 on the optional plugin holds for a pushed text too.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | The design let the boot judge a pushed file as it judges a stored one | A start leaves an invalid service block out and goes on, so a file that a commit refuses could become the active version | The design judge, on 2026-12-31, during the closure | A try gets the strict load: `c302894d29` |
| assumption | The strict load, `config.ReadConfig`, was taken to refuse all that a commit refuses | A commit also refuses a listener conflict, what the plugin verifiers refuse, an incomplete BGP peer, and a listener that takes a password off loopback without TLS | The closing agent and the independent review, in three steps | `43d385d0d5`, `4026604bd0` and `54dc0a044d`, with a test for each fault |
| assumption | A refusal about the host was left to end the start with exit 1, as for a stored configuration | The stored configuration is there to run, and after a start by hand nobody starts Ze again | After Thomas's answer on the pushed file with one faulty service, then the independent review | `54dc0a044d`, `e83e4d0e37`, `c15526ae0c` and `e1ebe76bf9` |
| assumption | The load was taken to find every fault of the text | A certificate with no private key and a plugin's own refusal are known only once the start runs | The design judge for the web certificate, then the independent review, asked for every fault that a commit refuses | `363ba2c460` and `b10a88d86e`, with a test for each |
| assumption | A plugin that refuses a pushed file was taken to be left out, so that the file became the active version, and a start setting was added against that | A plugin that the configuration needs ends every start when it fails. Only one that an optional dependency alone loads is left out, and no pushed file was found that makes such a plugin refuse | The independent review, in Run 11 | The setting is removed: `c6a92fcebe` |
| approach | A break put in on purpose was counted as red in the Linux runs at `c15526ae0c` and `b10a88d86e` | The break, "break-unit", never compiled, so its red proved nothing | Found after those runs | Redone on macOS with a break that compiles: `TestPushedConfigRefusedKeepsTheFile` is red with it and green without |
| approach | The new listener check passed a finding with no reason to `opererr.New`, and judged gNMI from the text alone | `opererr.New` panics on an empty part, and the start and a commit read the environment of Ze too | The independent review of `54dc0a044d` | Corrected in `e83e4d0e37`, with a test for each |
| approach | The first search for public pages used the path and the keys only | The comparison page described the monitor in other words, "health revert" | A second search, during the implementation | `website/data/comparisons/nos.json` corrected in `3cbc081d9f` |
| approach | The line that offers a forced stop was left as it is for an explicit file | A pushed file loses its one try by a forced stop | The independent review | Corrected in `13ed7414db`, with a test |
| approach | `features/config-rescue.md` was not updated with the code | A refused pushed file runs the stored configuration, and not the recovery version | The documentation step of the closure | Corrected by this closure |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Ze runs a valid pushed file once and removes it | Done | `pushedInbox.take`, `PushedTry.Record` | |
| A later commit on the device stays | Done | `pushedInbox.clear`, `PushedTry.publish` | Commits wait for the record |
| Ze refuses any other file with its reason and keeps the operator's copy | Done | `infra.ReadConfigToStore`, `pushedInbox.refuse`, `pushedInbox.setAside`, `execAfterRefusedTry` | |
| No health monitor and no automatic undo | Done | `cmd/ze/health_revert.go` is deleted | |
| A start that ends before it serves costs the file its try | Done | `pushedInbox.settleEarlierTry` | |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `pushed-config-runs-once.ci`, `TestPushedConfigBecomesTheActiveVersion` | |
| AC-2 | Done | `TestPushedConfigFirstStart` | |
| AC-3 | Done | `pushed-config-runs-once.ci`, `TestPushedConfigBecomesTheActiveVersion` | |
| AC-4 | Done | `TestPushedConfigInterrupted`, `pushed-config-start-killed.ci` | |
| AC-5 | Done | `pushed-config-refused.ci`, `TestPushedConfigRefusedKeepsTheFile`, `TestPushedConfigReasonHoldsNoValue`, `TestPushedConfigMissingCredentialGetsItsTry`, `TestPushedConfigReadsTheEnvironmentOfZe`, `TestReadConfigToStoreRefusesALookingGlassWithoutAKey` | |
| AC-6 | Done | `TestPushedConfigNotTaken` | The commit that follows is tested in three of the five cases. In the two others no test makes a commit |
| AC-7 | Done | `pushed-config-external-plugin.ci`, `pushed-config-invalid-service.ci`, `pushed-config-port-conflict.ci`, `pushed-config-plugin-refuses.ci`, `TestPushedConfigRefusedByTheHostStartsAgain`, `TestPushedConfigNeedsAKernelFeature`, `TestPushedConfigHoldsAnExpiredCertificate`, `TestPushedConfigNamesADaemonUser`, `TestPushedConfigLeavesAServiceDown`, `TestPushedConfigLeavesTheManagedListenerDown` | No test reaches the lines for a `pki` block that the hub itself refuses, nor for the access lists of the plugin hub. The four `.ci` files go through the boot. The faults of BGP peers and of listeners without TLS, and the fault of a plugin verifier, are tested in the check before the boot, which uses the same function |
| AC-8 | Done | `TestPushedConfigRefusedAtBootRunsTheStoredOne` | |
| AC-9 | Done | `pushed-config-external-plugin.ci` | |
| AC-10 | Done | `TestPushedConfigTakenAfterTheConfirmWindow` | |
| AC-11 | Done | `TestPushedConfigNotReadByOtherStarts` | |
| AC-12 | Done | `pushed-config-plugin-missing.ci`, `pushed-config-start-killed.ci` | |
| AC-13 | Done | `TestPushedConfigLeavesTheStoreUntilItServes` | |
| AC-14 | Done | `TestJudgeConfigBeforeBootPublishesNothing` | The text of the test is an accepted one: the check publishes nothing for any text |
| AC-15 | Done | `TestPushedConfigRecordFails`, `TestPushedConfigMessages` | |
| AC-16 | Done | `pushed-config-runs-once.ci`, `TestPushedConfigMessages` | The end is a kill |
| AC-17 | Done | `TestStartWritesNoRemovedKey` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Ten of the thirteen unit tests | Done | `cmd/ze/pushed_inbox_test.go` | Every name as planned |
| `TestPushedConfigLeavesTheStoreUntilItServes`, `TestPushedConfigRecordFails`, `TestPushedConfigTakenAfterTheConfirmWindow` | Done | `cmd/ze/hub/pushed_try_test.go` | |
| `TestPushedConfigEmptyBesideExternalPlugin`, `TestPushedConfigReasonHoldsNoValue`, `TestPushedInboxEmptyFolder` | Done | `cmd/ze/pushed_inbox_test.go` | Not planned |
| `TestStopDuringPushedRecordSaysWhatForcingCosts` | Done | `cmd/ze/hub/config_source_stop_test.go` | Not planned |
| `TestPushedConfigMissingCredentialGetsItsTry` | Done | `cmd/ze/pushed_inbox_test.go` | Came with `54dc0a044d` |
| `TestPushedConfigReadsTheEnvironmentOfZe` | Done | `cmd/ze/pushed_inbox_test.go` | Came with `e83e4d0e37` |
| `TestPushedConfigRefusedByTheHostStartsAgain` | Done | `cmd/ze/hub/pushed_try_test.go` | Came with `54dc0a044d` |
| `TestPushedConfigNeedsAKernelFeature`, `TestPushedConfigHoldsAnExpiredCertificate` | Done | `cmd/ze/hub/pushed_refusal_test.go` | The first came with `e83e4d0e37`, and `c15526ae0c` moved it to this file and added the second |
| `TestPushedConfigNamesADaemonUser`, `TestPushedConfigLeavesAServiceDown`, `TestPushedConfigLeavesTheManagedListenerDown` | Done | `cmd/ze/hub/pushed_refusal_test.go` | Came with `e1ebe76bf9`, `363ba2c460` and `b10a88d86e` |
| `TestReadConfigToStoreRefusesALookingGlassWithoutAKey` | Done | `internal/component/config/infra/store_text_test.go` | Came with `363ba2c460` |
| `TestConfigRefusalEndsTheStartOfAPushedText` | Removed | `internal/component/plugin/server/startup_config_refusal_test.go` | Came with `b10a88d86e`, and went with the start setting that it tested, in `c6a92fcebe`. The independent test judge approved the removal |
| The eight functional tests | Done | `test/reload/pushed-config-*.ci` | `pushed-config-invalid-service` and `pushed-config-port-conflict` came with the strict load, and `pushed-config-plugin-refuses` with `b10a88d86e` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| The directories of "Subsystems changed" | Done | `git show --name-only` of the commits of this work names no Go file outside them, other than tests and `internal/component/plugin/server`. `b10a88d86e` and `2b7c1d0461` changed that package, and `c6a92fcebe` takes both changes back: the package is as it was before `b10a88d86e`. The other files are tests, pages, fragments and this spec |

### Audit Summary
- **Total items:** 5 requirements, 17 criteria
- **Done:** 22
- **Partial:** none
- **Skipped:** none
- **Changed:** 1 of the 22, the load of a try, recorded in Deviations

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| A valid file runs once on a device that has an active version, and a later commit stays | functional | `pushed-config-runs-once.ci`: four real starts. The pushed host name runs, the three names are gone, the text still runs after a kill, and the committed host name runs after the next restart. Red on Linux when `takePushedConfig` answers the stored text |
| A refused file is kept with its reason, and the device runs what it ran | functional | `pushed-config-refused.ci`: the same start serves the stored configuration, `cmp` finds the bytes unchanged, and `show doctor` names the code. Red on Linux when the file is deleted in place of renamed |
| A file that only the boot can refuse does not stop the device | functional | `pushed-config-external-plugin.ci` for a value that no load accepts. Red on Linux without the `Pushed` branch of `runDaemonStore`. `pushed-config-invalid-service.ci` for a service block that an ordinary start leaves out. Red on macOS before `c302894d29`, green with it. `pushed-config-port-conflict.ci` for two services on one port. On Linux at `43d385d0d5` and at `4026604bd0` both files are green, `pushed-config-invalid-service.ci` is red with the lenient load put back, and `pushed-config-port-conflict.ci` is red without the conflict check. `pushed-config-plugin-refuses.ci` for a file that only a built-in plugin refuses: it fails on the code before `b10a88d86e`, where Ze exits 1, and passes on macOS with it and at `4b4b064f00`. On Linux at `4b4b064f00` and at `c6a92fcebe` it passes five times of five alone, and is red with the return in `runYANGConfig` broken |
| A bad file costs one start | functional | `pushed-config-plugin-missing.ci` and `pushed-config-start-killed.ci`: the second start runs the stored configuration, and the third says nothing. Red on Linux when `settleEarlierTry` answers true at once |
| No monitor and none of its keys | unit, with a real start | `TestStartWritesNoRemovedKey` starts Ze with a good file, a refused file and no file. Red in the three cases, on macOS, with the write of the hash put back |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| A lasting `ze doctor` row for a file that an earlier start refused | The event ends with the Ze that raised it. The design left the row to the spec that owns this doctor check | `plan/post-release/features/spec-doctor-coverage-11-hub-engine.md`, AC-29 |
| The correction of the parts of that spec that name the monitor, `checkPushedConfig` or the three removed keys | That spec owns its correction, and this one does not edit it. "Other specs that this work makes wrong" says what is wrong. The note with the text is on the page `plan/handover/2026-12-30-close-the-old-handovers.md` | `plan/post-release/features/spec-doctor-coverage-11-hub-engine.md` |
| The correction of the parts of the cloud-init spec that send SIGHUP to have the file read, or name `checkPushedConfig` | The same: that spec owns it, and the note is on the same page | `plan/post-release/features/spec-install-9-cloud-init.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/pushed-config-boots-and-reverts-5ca80469-2242-42ac-a481-7680055d0b37.md`, verdict clean, 11 rounds, 48 files. Thomas recorded it from his own terminal on 2027-01-01, with his yes to eleven rounds |
| `./le spec review check` | OK, run by `./le commit create` over every commit of this spec |
| Rounds | 11. Run 10, the closing review, accepted the work. Run 11 accepted the commits after it, with one ISSUE: nothing needs the start setting. `c6a92fcebe` removes it |
| Reviewer lenses used | logic and wiring, security and edge cases, removed behaviour, tests, documentation, style |

### Run 1
An independent reviewer read `3cbc081d9f`: 0 BLOCKER, 2 ISSUE, 4 NOTE. Three of the
NOTEs were fixed too. The fourth was accepted: a killed process cannot print, so no test
requires its silence.

### Run 2
The same reviewer read `13ed7414db` and found `code-1` and `code-2` resolved: 0 BLOCKER, 0 ISSUE.

### Run 3
The review of `c302894d29` found `code-3`: the listener conflict and the plugin
verifiers. 0 BLOCKER, 1 ISSUE. The closing agent had found it too.

### Run 4
The review of `43d385d0d5` found the rest of `code-3`: the BGP peers. 0 BLOCKER, 1 ISSUE.

### Run 5
The review of `4026604bd0` accepted it.

### Run 6
The review of `54dc0a044d` found `code-4` and `code-5`: 1 BLOCKER, 1 ISSUE.

### Run 7
The review of `e83e4d0e37` accepted it: 0 BLOCKER, 0 ISSUE. It recommended that the other
refusals that end the start after the load take the way of the missing kernel feature.
`c15526ae0c` does that. The agent that wrote these sections then found `code-6`.

### Run 8
The review accepted `c15526ae0c` and `e1ebe76bf9`, which fixes `code-6`. It found a wrong
advice on `device-config.md`, corrected in `e81c063810`. The design judge then refused the
design and found `design-2`, fixed in `363ba2c460`.

### Run 9
The reviewer was asked for every fault of a text that a commit refuses and a pushed file
still got through. It named the two of `code-7`, fixed in `b10a88d86e`.

### Run 10
The verdict: "Independent closing review of 3cbc081d9f, 05b8ab5736, 13ed7414db, 20747487b9,
c302894d29, 43d385d0d5, 4026604bd0, 54dc0a044d, e83e4d0e37, c15526ae0c, e1ebe76bf9,
e81c063810, 363ba2c460 and b10a88d86e: accepted. No BLOCKER and no ISSUE is open. AC-1 to
AC-17 are met by the code and covered by tests." The review read the code and ran no test.

It accepted these as they are:

- An API listener whose text names no credential.
- A sysctl key that conntrack manages. Ze refuses it at the next commit.
- A VPP queue count above the maximum of the kernel driver. The boot refuses it.
- A plugin that dies or does not answer, and a late failure of the host: exit 1.
- `commit confirmed` during the try, and then a kill (R-8).
- What the try changed on an interface that the stored configuration does not name (R-9).

### Run 11
The reviewer accepted `655cdb47f5`, `8510b5aa9b`, `2b7c1d0461` and `4b4b064f00`: 0 BLOCKER,
1 ISSUE. No pushed file needs the start setting `ServerConfig.RefusedConfigEndsStart`,
because a plugin that the configuration needs ends every start when it fails.
`c6a92fcebe` removes the setting.

The closing gate then asked for two test commits that no review had named. The same
reviewer read them: "57e3ee87e8 and f9811e1b3a reviewed independently: accepted, no BLOCKER
and no ISSUE."

The round corrects the verdict of Run 9 on one half of `code-7`. Before `b10a88d86e`, a file
that such a plugin refused gave exit 1. It did not become the active version.

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | The line that offers a forced stop promised a record that a pushed file does not get | `awaitBootRecordAtStop` in `cmd/ze/hub/config_source.go` | `13ed7414db` |
| code-2 | ISSUE | A refusal that names its setting gave the operator no reason and no way to read it | `pushedCorrect` in `cmd/ze/pushed_inbox_report.go` | `13ed7414db` |
| design-1 | ISSUE | A pushed file with an external plugin and an invalid service block could become the active version | `runYANGConfig` in `cmd/ze/hub/main.go` | `c302894d29` |
| code-3 | ISSUE | The strict load left out checks that a commit makes: the listener conflict, the plugin verifiers and the BGP peers. A file with such a fault became the active version, and Ze refused every later commit that kept it | `judgeConfigBeforeBoot` in `cmd/ze/pushed_config.go`, `runYANGConfig` in `cmd/ze/hub/main.go` | `43d385d0d5`, `4026604bd0`, and `54dc0a044d` for the listeners without TLS |
| code-4, code-5 | 1 BLOCKER, 1 ISSUE | A finding with no reason, such as an MCP certificate without its key, ended the start with a panic. gNMI was judged from the text alone, so a file was refused for what the environment of Ze supplies | `firstError` and `refuseOpenListeners` in `internal/component/config/infra/store_text.go` | `e83e4d0e37` |
| code-6 | Not judged by the reviewer | A pushed text that names a daemon user Ze cannot change to ends a start as root with exit 1. The first check of the user returns before the one that `c15526ae0c` changed | `runYANGConfig` in `cmd/ze/hub/main.go`, the check after `FirstPass` | `e1ebe76bf9` |
| design-2 | Not recorded here | A web server, or an open looking glass, whose certificate has no private key stayed down, and the file became the active version | `runYANGConfig` in `cmd/ze/hub/main.go`, `ReadConfigToStore` in `internal/component/config/infra/store_text.go` | `363ba2c460` |
| code-7 | Not recorded here | A file whose managed listener has a certificate with no private key became the active version. A file that a plugin which the configuration needs refuses in its handshake ended the start with exit 1. The finding first said that this file became the active version too, which Run 11 corrects | `runYANGConfig` in `cmd/ze/hub/main.go` | `b10a88d86e` |
| Run 11 | ISSUE | No pushed file needs the start setting that `b10a88d86e` added, and it could end the try of a valid file | `deliverConfigRPCWithRefresh` in `internal/component/plugin/server/startup.go`, `runYANGConfig` in `cmd/ze/hub/main.go` | `c6a92fcebe` |
| Design judge, after Run 11 | The design was refused | The text for the second 2026-12-31 row of `device-config.md` named one exception, and the design has two: a plugin that only an optional dependency loads is left out of a pushed file too | "What each page will say" and the verdict on that row, in this spec | Resolved in this spec, in the words that the judge gave, and approved (`6f3311aaa6`). The cell of the page: `a2f8da164f` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `cmd/ze/pushed_inbox.go` | Yes | `ls -l`: 8.1K |
| `cmd/ze/pushed_inbox_report.go` | Yes | `ls -l`: 8.5K |
| `cmd/ze/pushed_inbox_test.go` | Yes | `ls -l`: 33K |
| `internal/component/config/infra/store_text.go` | Yes | `ls -l`: 5.0K |
| `internal/component/config/infra/store_text_test.go` | Yes | `ls -l`: 1.9K |
| `cmd/ze/register_pushed_path_zetest.go` | Yes | `ls -l`: 843 bytes |
| `cmd/ze/hub/pushed_try.go` | Yes | `ls -l`: 4.3K |
| `cmd/ze/hub/pushed_try_test.go` | Yes | `ls -l`: 9.6K |
| `cmd/ze/hub/pushed_refusal_test.go` | Yes | `ls -l`: 5.5K |
| `cmd/ze/hub/register_pushed_config.go` | Yes | `ls -l`: 744 bytes |
| `test/reload/pushed-config-runs-once.ci` | Yes | `ls -l`: 3.4K |
| `test/reload/pushed-config-refused.ci` | Yes | `ls -l`: 2.8K |
| `test/reload/pushed-config-external-plugin.ci` | Yes | `ls -l`: 4.0K |
| `test/reload/pushed-config-plugin-missing.ci` | Yes | `ls -l`: 3.0K |
| `test/reload/pushed-config-start-killed.ci` | Yes | `ls -l`: 2.9K |
| `test/reload/pushed-config-invalid-service.ci` | Yes | `ls -l`: 2.8K |
| `test/reload/pushed-config-port-conflict.ci` | Yes | `ls -l`: 2.7K |
| `test/reload/pushed-config-plugin-refuses.ci` | Yes | `ls -l`: 2.1K |
| `website/changes/fragments/pushed-config-boots-and-reverts.md` | Yes | `ls -l`: 1.5K |
| `cmd/ze/health_revert.go` | No, deleted | `ls`: no such file |

### AC Verified (grep/test)
All runs are of the main session on 2026-12-31. "Linux" is the Linux server at
`3cbc081d9f`, from the committed code alone: the five functional tests, and the unit
tests of each package the work changes, pass there. The one exception is
`internal/component/config/infra`: `TestServerFixLinesStateSource` and
`TestEveryProductionLoggerIsRegisteredInStartupCatalog` fail there about files that
this work does not touch. At that commit its only change in the package was a comment.
"macOS" is the run at `13ed7414db`: the five functional tests, and the unit tests of the
messages, the stop and the inbox, pass. The load of a pushed text changed after both
runs.

On Linux at `43d385d0d5` and at `4026604bd0` the seven functional tests pass. At
`54dc0a044d` the seven functional tests, `TestPushedConfigRefusedKeepsTheFile`,
`TestPushedConfigMissingCredentialGetsItsTry` and
`TestPushedConfigRefusedByTheHostStartsAgain` pass on macOS. On Linux at `c15526ae0c` the seven functional tests of that commit pass, and
so do the unit tests of `cmd/ze`, `cmd/ze/hub`, `internal/component/config` and
`internal/component/config/infra`. On macOS the eight functional tests pass with the code
of `b10a88d86e`. The messages of `e83e4d0e37` and of the later code commits give the other
runs of those commits. The runs on Linux at `b10a88d86e` and `8510b5aa9b` found the panic
and the two faults of `pushed-config-plugin-refuses.ci` that "Bugs Found/Fixed" lists. On
Linux at `2b7c1d0461` the whole packages `internal/component/plugin/server` and
`cmd/ze/hub` pass. On macOS the eight functional tests pass at `4b4b064f00`. On
Linux at `4b4b064f00` and at `c6a92fcebe`, `pushed-config-plugin-refuses.ci` passes five
times of five alone, the eight functional tests pass together, and that test is red with
the return in `runYANGConfig` broken. On Linux at `c6a92fcebe` the whole
packages `internal/component/plugin/server` and `cmd/ze/hub` pass, the second in 680 seconds.

Red unit tests in these runs, none of them a test of this work:

- Four tests of `internal/component/plugin/server` on macOS, with "no backend configured": they need an interface backend, which macOS lacks. They pass on Linux at `2b7c1d0461`.
- `TestArchiveGenerationStopDrainsManualReader`, on Linux at `43d385d0d5`, and `TestInfraSSHOwnerDrainsBeforeStoreCloseOnDaemonShutdown`, on Linux at `c302894d29`: each failed once under load, and passed three times alone.
- `TestSSHConfigUploadInvalidPreservesState`, on Linux at `4026604bd0`: it reported a race once. `TestSSHConfigUpload` passed in four repeats at `c15526ae0c`. The cause is not known.
- `TestLocalCommandDaemonMatchesLocal`, on Linux at `c302894d29`: it fails now and then on a warning line that is rate limited.
- `TestServerFixLinesStateSource`, on Linux at `4026604bd0` and on macOS before and after it. `ad47567e1c`, outside this spec, changed that test since.
- `TestStartKeepsRefusedListenerDown`, on macOS before and after `4026604bd0`.

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | The file runs, is active and is gone | `pushed-config-runs-once.ci` steps 5 to 10, Linux and macOS |
| AC-2 | The configuration of the image is the rollback | `TestPushedConfigFirstStart`, Linux and macOS |
| AC-3 | The commit stays | `pushed-config-runs-once.ci` steps 14 to 17, Linux and macOS |
| AC-4 | One of the two texts runs after each stop | `TestPushedConfigInterrupted`, five cases, Linux and macOS |
| AC-5 | The refused file is kept, with the reason, the fix and the event | `pushed-config-refused.ci` steps 6 to 11, Linux and macOS. `TestPushedConfigRefusedKeepsTheFile`, ten cases, and `TestPushedConfigMissingCredentialGetsItsTry`, macOS at `54dc0a044d`. The eleventh case and `TestPushedConfigReadsTheEnvironmentOfZe` fail on the code before `e83e4d0e37`, as its message says. `TestReadConfigToStoreRefusesALookingGlassWithoutAKey` finds no error without its check, as the message of `363ba2c460` says |
| AC-6 | A file operation that fails never gives a second run | `TestPushedConfigNotTaken`, five cases, Linux and macOS |
| AC-7 | The same command serves the stored configuration, without the mark | `pushed-config-external-plugin.ci` steps 6 to 11, Linux and macOS. `pushed-config-invalid-service.ci` and `pushed-config-port-conflict.ci` steps 6 to 9, Linux at `4026604bd0` and macOS at `54dc0a044d`. `TestPushedConfigRefusedByTheHostStartsAgain`, macOS at `54dc0a044d`. `TestPushedConfigNeedsAKernelFeature` fails without its call, as the message of `c15526ae0c` says. `TestPushedConfigNamesADaemonUser`, `TestPushedConfigLeavesAServiceDown` and `TestPushedConfigLeavesTheManagedListenerDown` are each red without their check, as the messages of `e1ebe76bf9`, `363ba2c460` and `b10a88d86e` say. `pushed-config-plugin-refuses.ci`, macOS at `4b4b064f00`, and Linux at `4b4b064f00` and `c6a92fcebe`. Not shown by a test: a `pki` block that the hub itself refuses, and the access lists of the plugin hub |
| AC-8 | The configuration of the image runs, and `NoRescueError` is not printed | `TestPushedConfigRefusedAtBootRunsTheStoredOne`, Linux and macOS |
| AC-9 | The corrected file runs | `pushed-config-external-plugin.ci` steps 13 to 15, Linux and macOS |
| AC-10 | The open commit is reverted first | `TestPushedConfigTakenAfterTheConfirmWindow`, Linux |
| AC-11 | Three kinds of start leave the inbox alone | `TestPushedConfigNotReadByOtherStarts`, Linux, and macOS at `20747487b9` |
| AC-12 | Exit 1 and `ze start`, then the stored configuration, then silence | `pushed-config-plugin-missing.ci` and `pushed-config-start-killed.ci`, Linux and macOS |
| AC-13 | Nothing is stored before Ze serves | `TestPushedConfigLeavesTheStoreUntilItServes`, two cases, Linux |
| AC-14 | The check publishes no setting | `TestJudgeConfigBeforeBootPublishesNothing`, Linux |
| AC-15 | A record that fails is reported and refuses each commit | `TestPushedConfigRecordFails`, two cases, Linux |
| AC-16 | A later end of Ze keeps the text | `pushed-config-runs-once.ci` steps 11 to 13, Linux and macOS |
| AC-17 | No start writes a removed key | `TestStartWritesNoRemovedKey`, three cases, Linux, and macOS at `20747487b9` |

Other runs:

- Load: 16 rounds of the five functional tests under pressure on macOS, with no failure.
- Lint: on Linux at `3cbc081d9f` it named one line of this work, in the test helper. `20747487b9` replaces that line, and lint on macOS then names no line of this work. On Linux at `c302894d29`, `43d385d0d5`, `4026604bd0` and `c15526ae0c` it names two lines, neither of them of this work: the loop over `schemaless` in `runYANGConfig` (`cmd/ze/hub/main.go`) and the parameter `in` of `registerMgmtAuthReloaders` (`cmd/ze/hub/mgmt_auth_reload.go`).
- `./le arch doctor-coverage check` and `./le arch operator-error check` pass.
- The whole reload suite on Linux: 66 of 244 failed under its budget of 600 seconds on a loaded host, 60 of them cut off. Each of the 66 was then run alone: 60 pass. The six others also fail at the commit before this work. Two of them, `bgp-role-export-reload` and `ssh-survives-bgp-lifecycle`, pass on Linux since `57e3ee87e8` and `f9811e1b3a`, outside this spec. `boot-bgp-ibgp-distance-order`, `boot-management-before-routing` and `live-commit-management-before-routing` are still red there: their fixture raises log levels with variables that Ze no longer recognises, so the lines they wait for are never written. The sixth, `mgmt-guard-reload-refuses-nonloopback`, is an open journal row of 2026-08-12.
- On Linux at `c15526ae0c`, which covers `54dc0a044d` and `e83e4d0e37` too, two breaks put in on purpose are each red. The third, "break-unit", never compiled there, nor at `b10a88d86e`, so it proved nothing. It was redone on macOS with a break that compiles: `TestPushedConfigRefusedKeepsTheFile` is red with it and green without.
- Lint of `internal/component/plugin/server` on Linux at `2b7c1d0461`, and of it and `internal/component/plugin/registry` at `c6a92fcebe`, is clean.
- `./le spec design check` fails on the row of `process-protocol.md` alone: `a2f8da164f` put the cell of the page back after the approval of digest fb98b90d1346, as the judge said it would.
- The macOS build of `cmd/ze/hub` was red at the end of 2026-12-31 through `internal/component/vpp/startfiles.go`, another session's unfinished work.
- A gap found on the way, and not of this work: a plugin that only an address family loads can fail at a start, and Ze runs on without it. It is on the page `plan/handover/2026-12-30-close-the-old-handovers.md`.

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze start` with a file in the inbox and an active version | `test/reload/pushed-config-runs-once.ci` | Read: a first real start makes the active version, then the file is copied and Ze starts |
| `ze start` with a refused file | `test/reload/pushed-config-refused.ci` | Read: the file has a rule that the check before the boot refuses |
| `ze start` with a file that declares an external plugin | `test/reload/pushed-config-external-plugin.ci` | Read: `doctor-config-rescue` must be absent, and a commit must be accepted |
| `ze start` with a file that declares an external plugin and holds an invalid service block | `test/reload/pushed-config-invalid-service.ci` | Read: the plugin works, so the profile alone refuses the text, and `good-router` must run |
| `ze start` with a file that declares an external plugin and holds two services on one port | `test/reload/pushed-config-port-conflict.ci` | Read: the plugin works, the refusal must name the shared endpoint, and `good-router` must run |
| `ze start` with a file that a built-in plugin refuses | `test/reload/pushed-config-plugin-refuses.ci` | Read: the file declares no external plugin, `good-router` must run, and `cmp` must find the bytes unchanged |
| `ze start` with a file whose external plugin does not exist | `test/reload/pushed-config-plugin-missing.ci` | Read: exit 1 and the fix are required |
| `ze start` after a start with a pushed file was killed | `test/reload/pushed-config-start-killed.ci` | Read: the kill waits for the line that says the try began |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | The code read, and `TestPushedConfigFirstStart` |
| A-2 | confirmed | `pushed-config-external-plugin.ci` on Linux: the plugin publishes its module |
| A-3 | confirmed | The code read, and `./le test qemu appliance-ota` for a commit in the same folder |
| A-4 | confirmed | Both sources read, and `TestUnitFileIntentionalRestartPolicy` |
| A-5 | confirmed | `TestPushedConfigLeavesTheStoreUntilItServes`, and the callers read |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `device-config.md`: the names, the steps, the failures and the codes | `pushedInbox.take`, `settleEarlierTry`, `PushedTry.Record`, `reportPushed`, `infra.ReadConfigToStore`, `newRescueRequest`, `runYANGConfig`, `optionalOnlyStartups` | Yes, at `c6a92fcebe` |
| `core-design.md` section 21 | `pushedInbox.take`, `PushedTry.Record` | Yes |
| `hub-architecture.md`, two places | `execAfterRefusedTry`, `takePushedConfig` | Yes |
| `storage-backends.md`, "The boot record" | `publishBootText`, `awaitBootRecordAtStop` | Yes |
| `remote-operations.md`, `appliance/README.md`, `cmd/ze/README.md` | The monitor is gone | Yes |
| `docs/functional-tests.md`: the test key | `testPushedPathKey` | Yes |
| `docs/guide/appliance.md`: the inbox | `pushedInbox.take`, `pushedCorrect` | Yes |
| Configuration syntax, CLI, API, plugin SDK, wire format, RFC | No YANG, command, RPC or codec file is in the commits of this work | None owed |
| Doctor check for a runtime dependency | The inbox is optional. Both codes are registered in `cmd/ze/hub/register_pushed_config.go` | None owed |
| `plugin-system.md` and `api/architecture.md`: `FatalOnConfigError` | `optionalOnlyStartups`, `configRefusalIsFatal` | Yes, at `c6a92fcebe` |
| `process-protocol.md`, the row of 2026-11-28, and `device-config.md`, the second row of 2026-12-31 | `optionalOnlyStartups`, `runYANGConfig` | Yes, at `a2f8da164f` |
