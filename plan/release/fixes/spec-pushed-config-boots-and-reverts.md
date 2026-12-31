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
| Judgment before the boot | `cmd/ze/pushed_config.go` `judgeConfigBeforeBoot` | Validates a text, or leaves it to the boot | Extends: it calls `config.ReadConfig` in place of `config.LoadConfig`. Both run `loadConfig` with the same checks, and only `LoadConfig` publishes the `environment` and `system log` settings of the text, before its last refusals. The boot publishes them itself, from the text it runs |
| Recovery version | `cmd/ze/hub/rescue.go` `recordRecoveryIfSettled` | Names the version that ran, once Ze serves | Extends nothing: the boot record moves it to the pushed version, as for any text that ran |
| Self-execution after a refused text | `cmd/ze/hub/rescue.go` `ConfigRescue`, `cmd/ze/ze_core_start_recovery.go` `execRescueOrReport` | When the boot refuses the text, Ze stops its services, closes the store and executes itself with a mark. The new process runs the recovery version and refuses commits | Extends: for a pushed text it executes itself without the mark. The new process is an ordinary start, which finds the `.taken` file and runs the stored configuration. With the mark it would skip the inbox and report that Ze refused the stored configuration, which is false |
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
| `docs/architecture/hub-architecture.md` | Starting from an earlier accepted configuration | primary page of `cmd/ze` | "The launcher executes the running" | departs | For a pushed text the launcher executes the binary without the mark, and the new process runs the stored configuration as an ordinary start. With a stored text nothing changes |
| `docs/architecture/storage-backends.md` | Version pointers and recovery | the publication used | "A durable version precedes its pointer." | agrees | The boot record stages and promotes with the existing functions, and writes no pointer of its own |
| `docs/architecture/storage-backends.md` | The boot record | the mechanism this spec extends | "A crash between serving and the record loses nothing" | departs | For a pushed file, such a crash costs the try: the next start sets the file aside and runs the stored configuration. The file is kept. For the stored configuration and an explicit file the sentence stays true |
| `docs/architecture/hub-architecture.md` | What the daemon does at start | primary page of `cmd/ze` | "A pushed text is not stored before Ze serves" | agrees | The boot record is the only step of the start that publishes a pushed text, so a refusal has nothing to undo. R-8 names the one accepted exception, an operator's `commit confirmed` during the try. This work replaced the old sentence, which had a refusal undo a pushed file. The managed first start still undoes its cached text |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "Ze keeps a refused file as" | agrees | The file is kept as `.refused`. This work replaced the old statement, which had the file deleted. Keeping it is the design's choice, not a word of the ruling |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "The name of the file says that it had its try" | agrees | The `.taken` name is the whole memory of the try, and no key in the store repeats it. The startup hash, which the page listed here before this work, goes with its key, because nothing reads it |
| `docs/architecture/appliance/device-config.md` | When the try fails | page of `cmd/ze/pushed_config.go` | "a later end of Ze is no failed try and the text stays" | agrees | Once Ze serves with the text, nothing puts the previous one back. This work replaced the two old statements on the 30 second monitor and on what it wrote. The ruling removes the monitor |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision of 2026-12-31 | "A valid pushed file runs once and is removed" | agrees | Once the file's text is the active version, the file is removed. No file gets a second try unless the operator puts it back, so a later commit stays. The design has no monitor and no automatic undo. The row does not name two cases in which a valid file can end as `.refused` and not as the active version: its start is cut before Ze serves (R-1), or the store refuses the boot record (AC-15). Both are the design's choice, not a word of the ruling |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "The inbox lives at" | agrees | Same path |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "Validation goes through the normal config load" | agrees | `judgeConfigBeforeBoot` and the boot, as today |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "The pushed-config check runs on every boot, not only on an appliance" | agrees | A rename and a read that find no file are the fast path |
| `docs/architecture/appliance/README.md` | Build-Tag Split and Field Compatibility | the `/perm/ze/` path | "contract. Any change to a `/perm/ze/` path, a ZeFS key written by the image," | agrees | The inbox path is unchanged and two names are added beside it. The image writes none of the three removed keys |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | governing standard of `cmd/ze/hub` | "[RFC7950-8.1-2] [MUST] The running configuration datastore MUST always be valid. (Section 8.1)" | agrees | A text becomes the active version only after Ze accepted it and serves with it |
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
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "Ze executes itself once and runs the last configuration that ran on this router whole" | agrees | The row is about a refused stored configuration. It forbids an exit 1 while a configuration that works is there. For a refused pushed text that configuration is the stored one, so Ze executes itself once and runs it, on a first start too. Nothing is reported under `doctor-config-rescue`, because Ze then runs the configuration that is stored. When Ze refuses the stored text as well, the row applies to it as before. The refused text is kept with its bytes unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | A refused text is never run in part |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes" | agrees | The boot leaves out a service of the pushed text by the same rule. When the boot refuses the text whole, Ze runs the stored configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | The boot judges the pushed text by the same rule |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold for the additional services only" | agrees | No service changes how it holds the boot |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | No plugin declaration changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | No plugin failure handling changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | It is kept: Ze still exits 1 when a plugin fails while it starts. The next start runs the stored configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No commit changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Superseded for the start by the row above. This spec adds no verdict |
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
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family" | agrees | The boot reports these for a pushed text as for any other |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | No commit changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No schema changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in" | agrees | No profile changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | No filter changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session" | agrees | No session rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld" | agrees | No route changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "Ze runs the last configuration that ran on this router instead of exiting 1" | agrees | For a refused pushed text, Ze runs the stored configuration in place of an exit 1 |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | A file at boot has no session. The ruling of 2026-12-31 wants no undo for it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire" | agrees | The boot judges the pushed text by the same rule |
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
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single peer is inside" | agrees | The validation used is unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route of an address family" | agrees | The boot judges the pushed text by the same rule |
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
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "give no access to a caller that did not log in" | agrees | No listener changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution" | agrees | No bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit" | agrees | No route changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | No bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "commits its recorded changes (delta against its starting configuration)" | agrees | No API session is open before Ze serves |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events" | agrees | No event delivery changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | The boot applies this to a pushed text as to any other |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No plugin grant changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "is a dependent gate of" | agrees | No build tag changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on" | agrees | No build tag changes. `zetest` is a test tag |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "the code should only import subsystem/plugin which are used" | agrees | No import is added across components, and `cmd/ze` loses one |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes" | agrees | No RIB changes |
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
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting" | agrees | The boot applies this to a pushed text as to any other |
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
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | decision of 2026-12-29 | "A configuration that no parser reads is shown with what follows a secret keyword hidden" | agrees | The messages print the reason and the path, and never the text of the file |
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
| `applyEvolutions` | Publishes the changed text before Ze serves | Changes the text in memory only. Step 5 publishes it. A start that left out a service block publishes no evolution, as today |
| `recoverBootConfig` | Replaces a text of a newer Ze with an older version | Does not run. The text is refused |
| Reads of the configuration, from the point where the record is armed | The stored text, which is the text that runs | The pushed text, which is the text that runs. `DeferBootRecord` gives this without a change |
| Configuration writes before the record ends | Wait | Wait. When the try fails, the record never starts and each waiting write is refused. No change is needed |
| `initializeConfigSource`, called by the record | `EnsureActiveVersion`, which does nothing when a pointer exists | The branch of an explicit file: compare, `StageMachineCandidate`, `PromoteCandidate` |
| A refused text | `ConfigRescue` with the mark | Self-execution without the mark, below |

### When the try fails

The stored configuration is unchanged, so nothing is put back. Only the way to the
next start differs:

| What ends the try | What happens |
|-------------------|--------------|
| The boot refuses the text. Only the boot can judge a file that declares an external plugin | Ze stops its services, closes the store and executes itself once, without the mark. The new process finds the `.taken` file, keeps it as `.refused` and runs the stored configuration. It is the same command and the same process number |
| Another failure before Ze serves: a plugin that does not declare itself or fails while it starts, a missing kernel feature, a cleanup that failed, a stop signal that waits when the text is refused, a self-execution that failed | Ze exits 1. The next start does the same as the new process above |
| A crash, a kill, a power failure | The next start does the same |

A second try cannot follow, because the new start finds `.taken` and not the inbox
name. If Ze refuses the stored configuration too, that start runs the last
configuration that ran, as today.

A stop that an operator asks for during the start does not end the try: Ze finishes
the start, waits for the record, and then stops.

### Who starts Ze again

| Ze was started by | After exit 1 | Source |
|-------------------|--------------|--------|
| gokrazy, on an appliance | A new process after 1 second, with no limit on the number of starts. Only the statuses 0 and 125 are final. One exception: after a restart request with `supervise=once` on the gokrazy page, the next end is final | The Facts row on `supervise` in `gokrazy-build-pins.md` |
| The systemd unit of Ze | A new process after 5 seconds: `Restart=on-failure` and `RestartSec=5`. The unit has no `RestartPreventExitStatus`. It sets no start limit, so the default of systemd applies, 5 starts in 10 seconds. Starts that are 5 seconds apart do not reach it | `BuildUnitFile` in `internal/plugins/systemd/unit.go` |
| An operator, by hand | Nobody starts it. The message gives the command | "Messages" below |

### A stop between two steps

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
The messages print both in full. No message prints a value from the file.

| Case | Problem | Why | Fix | Code |
|------|---------|-----|-----|------|
| Refused before the boot | the configuration in `F` was not used, with the reason of the validator | Ze runs the configuration it already had. The file is now `F.refused` | correct `F.refused`, then use it again | `doctor-config-push-not-applied` |
| A `.taken` file is found | Ze did not keep the configuration in `F` | an earlier start took the file and ended before Ze served with it, or could not remove it. Ze gives a file one try, so it runs the configuration it already had. The file is now `F.refused` | `ze config validate F.refused`, correct what it reports, then use it again | `doctor-config-push-not-applied` |
| The boot refuses the text | Ze refused the configuration in `F`, with the line and the setting when the refusal names them | Ze starts again now with the configuration it already had, and keeps the file as `F.refused` | the same | `doctor-config-push-not-applied` |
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
| A-1 | An image holds no active pointer before its first start | `internal/appliance/cmd_assemble.go` writes the template and no pointer | The record finds a pointer, and the version it names becomes the rollback, so the design holds | `TestPushedConfigFirstStart` | unvalidated |
| A-2 | Nothing between the start of `run` and the try builds a value that keeps the module set | The recoveries read and write store keys only | A pushed external plugin could not publish its module | `pushed-config-external-plugin.ci` | unvalidated |
| A-3 | The user Ze runs as can rename a file in `/perm/ze` on an appliance | The live store needs write access to its folder, and the store of an appliance is there | The file is reported and not tried | `TestPushedConfigNotTaken` | unvalidated |
| A-5 | Nothing but `applyEvolutions` and `recoverBootConfig` writes the configuration between the taking of the file and the boot record | The callers of `initializeConfigSource`, `publishRecoveredConfig` and `StageMachineCandidate`, read on 2026-12-31. Every other version writer takes the config lock, which waits for the record. The record that `commit confirmed` saves first does not wait: R-8 | A failed try would leave its text in the store | `TestPushedConfigLeavesTheStoreUntilItServes` | unvalidated |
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
| R-4 | Another session has uncommitted edits in `cmd/ze/hub/main.go` and `cmd/ze/hub/doctor_codes.go` | `git status` | Commit whole files that compile, as `ai/rules/git-safety.md` says |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An appliance boots a configuration its operator did not choose |
| How is it reverted? | Single commit revert |
| Who else touches this path? | The two specs below |

### Other specs that this work makes wrong

They are listed here and not edited by this spec.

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
| `ze start` with a file that declares an external plugin | → | `runYANGConfig`, `execRescueOrReport` | `test/reload/pushed-config-external-plugin.ci` |
| `ze start` with a file whose external plugin does not exist | → | `runOwnedDaemonStore` | `test/reload/pushed-config-plugin-missing.ci` |
| `ze start` after a start with a pushed file was killed | → | the step that settles an earlier try | `test/reload/pushed-config-start-killed.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A valid file in the inbox, on a device with an active version | `show config running` shows the pushed text, it is the active version, and the inbox folder holds none of the three file names | The previous version, in the history as the rollback |
| AC-2 | A valid file on a first start, with no active pointer | Ze runs the pushed text, and the configuration made from the template is a version in the history | That version, as rollback |
| AC-3 | After AC-1, an operator commits a change and restarts Ze | Ze runs the operator's change | The pushed version in the history |
| AC-4 | Ze stops at each row of "A stop between two steps" | The next start does what the row says. In each case one of two texts runs and is the active version: the pushed text, or the text that was stored. After that start neither the inbox file nor the `.taken` file is there | The `.refused` file in the second row. One more history entry with the pushed text after a stop inside the record: no pointer names it |
| AC-5 | A file with a syntax, schema or validation error, or with no setting in it | Ze runs the stored configuration in the same start. The file is at `.refused` with its bytes unchanged, and stderr and the log give the reason, that path and the fix of "Messages". `ze show doctor` reports `doctor-config-push-not-applied` in that start | The `.refused` file, because it can be the only copy |
| AC-6 | Each of the first four rows of "When a file operation or the store fails", and a file that Ze cannot read | Ze runs what the row says, and stderr and the log name the path and the cause. After a commit and a restart, Ze runs the commit | The file, under the name the row says. When a rename to `.taken` works again, Ze tries the file, because it never ran |
| AC-7 | A file that declares an external plugin and holds a value the boot refuses, on a device where a configuration has run | The same command goes on to run the stored configuration. Stderr and the log give the line and the setting that Ze refused. `ze show doctor` reports `doctor-config-push-not-applied` and not `doctor-config-rescue`, and a commit is accepted | The file at `.refused`, for the operator to correct |
| AC-8 | The file of AC-7 on a new device, where no configuration has run | The same command goes on to run the configuration of the image. `NoRescueError` is not printed | The file at `.refused` |
| AC-9 | After AC-7, the operator corrects the file, puts it in the inbox and restarts Ze | Ze runs the corrected file, and it is the active version | The version it replaced, as the rollback |
| AC-10 | A confirmed commit was still open when Ze stopped, and the inbox holds a valid file | Ze reverts the open commit, then runs the pushed file | The reverted text in the history |
| AC-11 | A managed start, a start with an explicit file, or a start that runs an earlier configuration, with a file in the inbox | Ze runs what it runs without the file, and the file stays in the inbox | The file, for the next start that reads the inbox |
| AC-12 | A file that uses the section of an external plugin whose program does not exist, and the same for a start that is killed before Ze serves | Ze exits 1 and prints `ze start` as the fix. The killed start prints nothing. The next start runs the stored configuration, keeps the file as `.refused` and says so. A third start says nothing about the file | The file at `.refused` |
| AC-13 | A pushed text that a schema evolution changes, and a text of a newer Ze that the boot refuses | Until Ze serves, the store holds no version and no pointer that was not there before. Once Ze serves, the changed text is the active version, and the pushed text is in the history with its bytes unchanged. The text of the newer Ze is refused as in AC-7, and no older version replaces it | The pushed text, as the rollback of its changed form. A start that left out a service block saves no evolution, as today |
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
| `TestPushedConfigRefusedKeepsTheFile`, one case for an empty file | AC-5 | |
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
change to `config.ReadConfig`: `TestLastKnownGoodHashVerification`,
`TestJudgeConfigBeforeBootHandsLoadConfigThePlugins`, the tests of `ConfigRefused` in
`cmd/ze/hub/rescue_test.go`, the tests of `internal/appliance/cmd_assemble_lkg_test.go`,
and `TestConfigWriteDoesNotDropStateKey`, which uses the text of a removed key as a
plain key name.

## Subsystems changed

- `cmd/ze` - the step that takes the file replaces the write of the legacy entry, the launcher executes Ze again without the mark after a refused try, the judgment before the boot publishes nothing, the monitor goes, and a test-build file names another inbox
- `cmd/ze/hub` - the start gets the pushed text, the evolution and the downgrade recovery publish nothing during a try, the boot record publishes the text and removes the file, two event codes, the removed callback, and the comments of `ConfigRefused` that name a pushed file
- `internal/component/plugin/registry` - the monitor's bootstrap field goes, and one comment changes
- `internal/component/bgp/config` - the reader of that field goes
- `internal/component/config/storage` - comments only: the callers of `StageMachineCandidate`, and the one that names `writeConfigActiveHash`
- `pkg/zefs` - three keys go
- `internal/le/arch/fspersistence` - one allowlist entry, because Ze renames a file that an operator owns

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG, CLI, completion, pipes | N-A | No setting and no command changes |
| Env var registration | Yes | One private key, in the `zetest` build only |
| Functional test | Yes | The five `.ci` files above |
| Doctor check for runtime dependencies | No | The inbox is optional. A start without it is normal |
| Doctor code per problem class | Yes | Two event codes of `cmd/ze/hub`, registered with `diagnostic.RegisterEventCode` and raised on the report bus, so the recent-events check shows them in `ze show doctor` until Ze restarts or 256 newer error events push them out. The event text is fixed and holds no value of the file. `doctor-config-push-not-applied`: Ze did not keep the file. `doctor-config-push-not-cleared`: the `.taken` file could not be removed or renamed. A boot record that fails keeps `doctor-store-integrity`. A lasting row for a push of an earlier start is AC-29 of `spec-doctor-coverage-11-hub-engine.md` |
| Prometheus | N-A | It happens once, before Ze serves |

### Documentation Update Checklist
- [ ] `docs/architecture/appliance/device-config.md` - the three file names, the one try, the steps after a stop. The monitor and the three keys go
- [ ] `docs/architecture/core-design.md` section 21 - the inbox paragraph
- [ ] `docs/architecture/hub-architecture.md` - the two places that name `checkPushedConfig`, `HealthRevert` and the undo of a pushed file. The self-execution without the mark is added to "Starting from an earlier accepted configuration"
- [ ] `docs/architecture/appliance/remote-operations.md` - the sentence about the boot monitor
- [ ] `docs/architecture/appliance/README.md`, `cmd/ze/README.md` - the index lines "legacy boot inbox" and "health revert"
- [ ] `docs/architecture/storage-backends.md` "The boot record" - the record of a pushed text, and what a crash before it costs
- [ ] `docs/functional-tests.md` - the test key
- [ ] The ruling as a row of `## Design decisions` in `docs/architecture/appliance/device-config.md`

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
   - After: Ze runs the configuration it had. It prints the reason, the path `/perm/ze/config-pushed.conf.refused`, and the command that puts the corrected file back in the inbox.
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
| Remove the file without taking it first | When the removal fails, or the power, each start runs the file again and undoes later commits |

### Documents departed from

| Page | It says today | It says after this work |
|------|---------------|-------------------------|
| `docs/architecture/hub-architecture.md`, "What the daemon does at start" | A pushed file the boot refuses is undone, and Ze stops | A pushed text is not applied before Ze serves, so there is nothing to undo. When the boot refuses the text, Ze executes itself once and runs the stored configuration. A managed first start is as before |
| `docs/architecture/hub-architecture.md`, "Starting from an earlier accepted configuration" | After a refused text, Ze executes itself with a mark and runs the last configuration that ran | The same for the stored configuration and an explicit file. For a pushed text Ze executes itself without the mark, and the new process runs the stored configuration as an ordinary start |
| `docs/architecture/storage-backends.md`, "The boot record" | A crash between serving and the record loses nothing | The same for the stored configuration and an explicit file. For a pushed file it costs the try: the file is kept, and the operator puts it in the inbox again |
| `docs/architecture/appliance/device-config.md`, "Legacy boot inbox" | A refused file is deleted | A refused file is kept as `/perm/ze/config-pushed.conf.refused` |
| `docs/architecture/appliance/device-config.md`, "Decisions" | A startup hash, a monitor that writes the previous configuration, and its 30 seconds | The three rows go, by the ruling of 2026-12-31 |

### Choices for Thomas

None. The earlier choice about a first start is gone: Ze runs the configuration of the
image in the same command, and no report says that it ran before.

## Implementation Steps

1. **Phase: wiring** - the test key, the step in `run`, and the five `.ci` files, which fail.
2. **Phase: one try** - the unit tests, then the step that takes the file, the start without publication, the boot record, the self-execution without the mark, the messages and the two event codes. `checkPushedConfig`, `revertPushedConfig` and `writeConfigActiveHash` go first.
3. **Phase: monitor** - delete the items of "What goes with the monitor", with their tests.
4. **Phase: pages** - each page above changes in the phase that makes it wrong. This phase checks that none is left.

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-17 all demonstrated
- [ ] Wiring Test table complete
- [ ] The scoped tests pass in the main checkout: `./le test unit pkg path cmd/ze/`, `./le test unit pkg path cmd/ze/hub/`, `./le test unit pkg path internal/component/plugin/`, `./le test unit pkg path internal/component/bgp/config/`, `./le test unit pkg path internal/component/config/storage/`, `./le test unit pkg path pkg/zefs/`, `./le test unit pkg path internal/le/arch/fspersistence/`, `./le test functional reload`
- [ ] Each changed test has the approval of an independent judge
- [ ] Every A-N confirmed or broken

### TDD
- [ ] Tests written
- [ ] Tests FAIL
- [ ] Tests PASS
</content>
</invoke>
