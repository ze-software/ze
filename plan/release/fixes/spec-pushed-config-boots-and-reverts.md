# Spec: pushed-config-boots-and-reverts

| Field | Value |
|-------|-------|
| Status | design |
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
  → Constraint: a durable version precedes its pointer. An operator's bytes stage through `ImportConfig` or `RestoreConfig`, and never through `StageMachineCandidate`
- [ ] `docs/architecture/core-design.md` - section 21 and `## Design decisions`
  → Decision: when a start refuses the text, Ze runs the last configuration that ran, and leaves the refused text untouched
- [ ] `docs/architecture/plugin/plugin-system.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/zefs-format.md`, `docs/architecture/bgp/README.md`, `docs/architecture/le-tooling.md` - the pages of the packages that lose or gain a line
  → Constraint: the module set is fixed when the first full parse keeps it, so a file that declares an external plugin is judged by the boot alone

**Key insights:**
- `cmdStart` reads the inbox before `hub.Run` ends the work a stopped daemon left. A pointer written there is refused by a leftover candidate, or undone by `recoverConfirmWindow`.
- `storage.ImportConfig` already does what the inbox needs. It is the offline `ze data import`.

## Current Behavior

**Source files read:**
- [ ] `cmd/ze/pushed_config.go` - `checkPushedConfig` writes the text to `file/active/<name>` and moves no pointer. It ignores every read error. `writeConfigActiveHash` hashes that entry
- [ ] `cmd/ze/health_revert.go` - `HealthRevert` writes the previous text to the same entry when a BGP session closes
- [ ] `cmd/ze/ze_core_start.go` - `cmdStart` calls both on an unmanaged stored start that is not running an earlier configuration
- [ ] `cmd/ze/hub/main.go` - `run` ends an interrupted filter restore, file commit and confirmed commit, reads the configuration, then clears a stale candidate
- [ ] `cmd/ze/hub/config_source.go` - `recordBootConfig` records the version that ran as the recovery version, after Ze serves
- [ ] `internal/component/config/storage/pointer.go` - reads follow the active pointer, and the entry only when no pointer exists
- [ ] `internal/component/config/storage/import_config.go` - `ImportConfig` stages and promotes under one hold of the config lock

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
| Offline import | `internal/component/config/storage/import_config.go` `ImportConfig` | Makes a text the active version, and the previous one the rollback | Extends: the inbox becomes a caller. It is the only publication this spec uses |
| Judgment before the boot | `cmd/ze/pushed_config.go` `judgeConfigBeforeBoot` | Validates a text, or leaves it to the boot | Extends: used as it is |
| Start from an earlier configuration | `cmd/ze/ze_core_start_recovery.go` `execRescueOrReport`, `internal/component/config/storage/recovery.go` | Runs the last configuration that ran when a start refuses the text | Extends: a pushed file the boot refuses takes this path, like any stored text |
| Undo of a refused text | `cmd/ze/hub/declared_plugins.go` `ConfigRefused` | A caller undoes its write when the boot refuses the text. While it is set, no earlier configuration runs | Does not apply to the inbox any more: it makes Ze exit 1, which the decision of 2026-12-24 in `core-design.md` forbids. The managed first start keeps it |
| Steps that cmd/ze hands to the hub | `cmd/ze/hub/rescue.go` `ConfigRescue` | A package variable, set before `Run` | Extends: the import is handed over the same way |
| File-commit intent | `cmd/ze/hub/config_source.go` `recoverFileCommit` | Completes a write to the store and to a file Ze owns | Does not apply: here the file is only consumed, so taking it by rename is enough |
| Confirmed-commit window | `internal/component/config/confirm/confirm.go` `Window` | Reverts a commit nobody confirmed | Does not apply: the ruling wants no undo. The import runs after a leftover window is reverted |
| Health monitor | `cmd/ze/health_revert.go` `HealthRevert` | Writes an entry nothing reads | Replaces with nothing: deleted |
| Test-build seam | `cmd/ze/register_store_zetest.go` | A private `ze.test.*` key that only the `zetest` build registers | Extends: one more file of this kind names the inbox path |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/hub-architecture.md` | Starting from an earlier accepted configuration | primary page of `cmd/ze` | "The refused text remains untouched." | agrees | A pushed text the boot refuses stays the active version |
| `docs/architecture/storage-backends.md` | Version pointers and recovery | the publication used | "A durable version precedes its pointer." | agrees | The import uses `ImportConfig` and writes no version pointer of its own but the recovery one, through its existing writer |
| `docs/architecture/hub-architecture.md` | What the daemon does at start | primary page of `cmd/ze` | "edge fetches on first boot are judged by boot, and a refusal there undoes" | departs | For the inbox, a refusal undoes nothing and Ze runs the earlier configuration. The sentence stays true for the managed first start |
| `docs/architecture/appliance/device-config.md` | Legacy boot inbox | page of `cmd/ze/pushed_config.go` | "Invalid input is logged and the inbox file is deleted." | departs | The file is kept as `.refused`. This is the design's choice, not a word of the ruling |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "The startup hash is stored at" | departs | Nothing reads the hash. The key goes |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/health_revert.go` | "The monitor writes the previous legacy entry, then the seed fallback" | departs | The ruling removes the monitor |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/health_revert.go` | "The boot monitor lasts 30 seconds" | departs | The ruling removes the monitor |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "The inbox lives at" | agrees | Same path |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "Validation goes through the normal config load" | agrees | `judgeConfigBeforeBoot` and the boot, as today |
| `docs/architecture/appliance/device-config.md` | Decisions | page of `cmd/ze/pushed_config.go` | "The pushed-config check runs on every boot, not only on an appliance" | agrees | A rename and a read that find no file are the fast path |
| `docs/architecture/appliance/README.md` | Build-Tag Split and Field Compatibility | the `/perm/ze/` path | "contract. Any change to a `/perm/ze/` path, a ZeFS key written by the image," | agrees | The inbox path is unchanged and two names are added beside it. The image writes none of the three removed keys |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | governing standard of `cmd/ze/hub` | "[RFC7950-8.1-2] [MUST] The running configuration datastore MUST always be valid. (Section 8.1)" | agrees | A file is judged before it becomes the active version, or by the boot before any of it runs |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH" | agrees | The import ends before any service starts |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order" | agrees | No start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP" | agrees | No start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | No start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "govern configuration apply order on boot, recovery and live commits" | agrees | The normal boot applies the pushed text |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence" | agrees | No apply order changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "a command that parses a config starts each declared external program in query mode" | agrees | The import runs no program. The boot runs the declared ones |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | No plugin process changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records" | agrees | The import is no restore of a backup |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the selected configuration" | agrees | Nothing is live yet. An interrupted restore is finished before the import |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "Ze executes itself once and runs the last configuration that ran on this router whole" | agrees | A pushed text the boot refuses takes this path. Before, `ConfigRefused` made Ze exit 1. On a first start no version has run, and the row then has Ze exit 1. C-1 asks Thomas about that one case |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | A refused text is never run in part |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes" | agrees | A refused file leaves the stored configuration running, and a first start has one to go back to |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | The boot judges the pushed text by the same rule |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold for the additional services only" | agrees | No service changes how it holds the boot |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | No plugin declaration changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | No plugin failure handling changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | It is kept, for a pushed text too |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No commit changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Superseded for the start by the row above. The import adds no verdict |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "Ze runs the last configuration that ran on this router instead of exiting 1" | agrees | A pushed text the boot refuses does the same |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address" | agrees | The import contacts no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "is set on each server, not once for the service" | agrees | No setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server" | agrees | The import contacts no server |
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
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses" | agrees | The import resolves no name |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | No name resolution changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard" | agrees | No name resolution changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "with an address group: a list fed by DNS names" | agrees | No policy group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | Ze writes no state in a loose file: the renamed file is the operator's own |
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

`cmdStart` hands the import to the hub in place of the call it makes today. The
hub runs it in `run`, after `recoverConfirmWindow` and before `ReadConfigSource`.
At that point the interrupted work of the last daemon is finished, and nothing has
read the configuration of this start.

1. Take the file: rename `config-pushed.conf` to `config-pushed.conf.taken`. This replaces a leftover, because a newer file wins. With no inbox file, a leftover `.taken` file is the input.
2. Read the taken file and the active version. When the texts are equal, go to step 6.
3. Judge the text with `judgeConfigBeforeBoot`. Its fallback argument is the active version, and no longer the legacy entry. A refused text ends here: the file becomes `config-pushed.conf.refused`, and Ze starts from the stored configuration.
4. Clear a stale candidate. When no recovery version is recorded and the active version can be read, record that version as active and as recovery (`EnsureActiveVersion`, `RecordActiveAsRecovery`).
5. Call `storage.ImportConfig`. When it returns, the version, the rollback pointer and the active pointer are durable.
6. Remove the taken file and sync its folder. The boot waits for this step. When it fails, Ze reports it and goes on, because the file is already the active version (R-5).
7. `ReadConfigSource` reads the active version, and the boot runs it.

The recovery version of step 4 exists for the first start from an image, and it
waits for C-1. Nothing has run yet, so without it a refusal inside the boot has no
configuration to go back to, and the device has no network.

### A stop between two steps

| Ze or the machine stops | Next start |
|-------------------------|------------|
| Before the rename | Finds the inbox file and imports it |
| After the rename, before the active pointer is durable | Finds the taken file, clears the half-made candidate and imports it |
| After the active pointer is durable, before the removal is durable | Finds the taken file, sees that its text is the active version, removes it and runs it. No second version is made |
| After the removal is durable | Finds no file and runs the active version. Any commit came after this point, so none is undone |

A file that Ze cannot rename is not imported. It would otherwise run again at each
start and undo later commits.

### What refuses a file, and what runs

| Refused by | This start runs | The next start runs | The operator's copy |
|------------|-----------------|---------------------|---------------------|
| Taking or reading the file (permission, disk) | The stored configuration | It tries the file again | Stays where it is, and the message names the path |
| `judgeConfigBeforeBoot`: syntax, schema, validation | The stored configuration | The stored configuration | `/perm/ze/config-pushed.conf.refused` |
| The store, in step 4 or 5 | The stored configuration | It tries the file again | `/perm/ze/config-pushed.conf.taken` |
| The boot refuses the text. Only the boot can judge a file that declares an external plugin | The last configuration that ran, or on a first start the one the file replaced, reported as `doctor-config-rescue` | The boot judges the pushed text again and does the same, until the operator corrects it | It is the active version in the store |
| The boot, because an external plugin did not declare itself and the text uses its section, or because the host lacks something | Nothing: Ze exits 1, as for every stored configuration | The pushed text, once more | It is the active version in the store |

In the last two rows a corrected file in the inbox replaces the refused text at
the next start, because the import comes before the boot judges anything.

Deletion of a refused file, as today, is wrong: the operator can have no other
copy. Leaving it in the inbox is wrong too: a later Ze could accept it and undo
months of commits. The `.refused` file holds the last refused text only.

### Messages

Each one is an operator error on stderr, and one log line with the code
`doctor-config-push-not-applied`, because the console of an appliance shows the log
and not stderr.

| Case | Problem | Why | Fix |
|------|---------|-----|-----|
| Refused text | the configuration in `/perm/ze/config-pushed.conf` was not used, with the reason of the validator | Ze runs the configuration it already had. The refused file is now `/perm/ze/config-pushed.conf.refused` | `ze config validate /perm/ze/config-pushed.conf.refused` |
| Cannot take or read | Ze could not take the file, with the path and the cause | a file Ze cannot remove would run again at each start and undo later commits | `ls -l /perm/ze` |
| Store refused | the configuration was not stored, with the cause | Ze runs the configuration it already had, and tries the file again at the next start | `ze data check` |
| Not removed after the import | the file runs now, and could not be removed | it would run again at the next start | `rm /perm/ze/config-pushed.conf.taken` |

A used file gives one line on stderr and in the log at information level: the
file is now the active configuration, and it was removed from the inbox.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `cmd/ze` to `cmd/ze/hub` | A package variable set before `Run`, called once at most | No |
| Operator's file to the store | `storage.ImportConfig` under the config lock | No |

### Changed-Wire Census

**Search evidence:** `grep -rIlE` over the whole checkout, with no filter on the file type, without `.git`, `tmp`, `bin`, `node_modules` and the ignored files, for `config-pushed`, the three key texts, `config-active-hash`, `HealthRevert`, `HealthPeerCallback` and the three `KeyConfig` names. Positive control: it finds the writers in `cmd/ze/pushed_config.go` and `cmd/ze/health_revert.go`. Every hit is Go or Markdown: no shell, Python, YANG or `.ci` file names any of them.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `/perm/ze/config-pushed.conf` | writer | An operator or a provisioning system, outside the repository | `docs/architecture/appliance/device-config.md` "Decisions" | Preserved: same path and same format |
| `/perm/ze/config-pushed.conf` | reader | `cmd/ze/pushed_config.go` `checkPushedConfig` | `readPushedConfig` | Changed: the file is taken, imported and removed |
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
- `run` in `cmd/ze/hub/main.go` - calls the handed step between `recoverConfirmWindow` and `ReadConfigSource`
- `storage.ImportConfig` - publishes the text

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
| A-1 | An image holds no active pointer before its first start | `internal/appliance/cmd_assemble.go` writes the template and no pointer | Step 4 finds a pointer and records it as recovery, so the design holds | `TestPushedConfigFirstStart` | unvalidated |
| A-2 | Nothing between the start of `run` and the import builds a value that keeps the module set | The recoveries read and write store keys only | A pushed external plugin could not publish its module | `pushed-config-external-plugin.ci` | unvalidated |
| A-3 | The user Ze runs as can rename a file in `/perm/ze` on an appliance | The live store needs write access to its folder, and the store of an appliance is there | The file is reported and not imported | `TestPushedConfigNotTaken` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The power fails between the pointer and the removal, and an operator changes the stored configuration offline before Ze starts again. The file is then imported over that change | The start says that it used a pushed file | Accepted: an appliance starts Ze when it boots. The change stays in the history as the rollback version |
| R-2 | A pushed file names an external plugin whose program is missing and uses its section. Ze exits 1 at each start | `doctor-plugin-schema-undeclared` | The rule of every stored configuration (`core-design.md`, 2026-12-24: a plugin that fails while it starts still stops startup). A corrected file in the inbox replaces the text |
| R-3 | On a first start, the report about the earlier configuration says that it ran on this router, and it was only stored there | The wording of `doctor-config-rescue` | Part of C-1 |
| R-5 | The rename works and the later removal fails, for example on a disk error. The next start imports the file again, over any commit made meanwhile | The message "could not be removed", with the `rm` command | The rename in the same folder is the test that Ze can remove the file. A disk error after it is reported and not guarded against |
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
| `plan/post-release/features/spec-install-9-cloud-init.md` | Its reader is `checkPushedConfig` in `cmd/ze/pushed_config.go`: the import takes, imports and removes the file. Step 11 sends SIGHUP so that Ze takes the file, but only a start reads the inbox, so the agent must restart Ze. That is wrong today too. Its `cloud-init-done` marker stays necessary: without it, the agent would write the file at each boot, and each boot would undo later commits |
| `plan/post-release/features/spec-doctor-coverage-11-hub-engine.md` | AC-30 and AC-31 lose their subject, with their two codes and the rows for `health_revert.go`. AC-29 loses `config-active-hash`, its fix must name the `.refused` file, and its code exists already as an event. The mechanism row, the source list, the wire row, the planned tests and phase P5 name the monitor or the three keys |

## Wiring Test

The `.ci` files name another inbox with `ze.test.config.pushed.path`. Only a new
`zetest` file in `cmd/ze` registers that key, as a private key, so a shipped Ze
neither reads it nor lists it. The two other file names follow from that path. In
shipped code the path stays one unexported value with no setter.

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with a file in the inbox and an active version | → | the import, `storage.ImportConfig` | `test/reload/pushed-config-runs-once.ci` |
| `ze start` with a refused file | → | the import, `judgeConfigBeforeBoot` | `test/reload/pushed-config-refused.ci` |
| `ze start` with a file that declares an external plugin | → | the import, `execRescueOrReport` | `test/reload/pushed-config-external-plugin.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A valid file in the inbox, on a device with an active version | `show config running` shows the pushed text, it is the active version, and the inbox folder holds none of the three file names | The previous version, in the history as the rollback |
| AC-2 | A valid file on a first start, with no active pointer | Ze runs the pushed text, and the configuration made from the template is a version in the history | That version, as rollback |
| AC-3 | After AC-1, an operator commits a change and restarts Ze | Ze runs the operator's change | The pushed version in the history |
| AC-4 | Ze stops at each row of "A stop between two steps" | The next start runs the pushed text and leaves one version of it in the history | None: the file is used up |
| AC-5 | A file with a syntax, schema or validation error | Ze runs the stored configuration. The file is at `.refused` with its bytes unchanged, and stderr and the log give the reason, that path and the validate command | The `.refused` file, because it can be the only copy |
| AC-6 | A file that Ze cannot take or read | Ze runs the stored configuration, and stderr and the log name the path and the cause | The file where it was, for the next start |
| AC-7 | A file that declares an external plugin and holds a value the boot refuses | The same command goes on to run the configuration that ran before, `ze show doctor` reports `doctor-config-rescue`, and the pushed text is still the active version | The refused text, for the operator to correct |
| AC-8 | AC-7 on a first start | Ze runs the configuration made from the template | As AC-7 |
| AC-9 | After AC-7, a corrected file in the inbox and a restart | Ze runs the corrected file, and `ze show doctor` reports a normal start | The refused version in the history |
| AC-10 | A confirmed commit was still open when Ze stopped, and the inbox holds a valid file | Ze reverts the open commit, then runs the pushed file | The reverted text in the history |
| AC-11 | A managed start, a start with an explicit file, or a start that runs an earlier configuration, with a file in the inbox | Ze runs what it runs without the file, and the file stays in the inbox | The file, for the next start that reads the inbox |

## 🧪 TDD Test Plan

### Unit Tests
All are in `cmd/ze`, on a temporary inbox folder and store, unless the row says otherwise.

| Test | Validates | Status |
|------|-----------|--------|
| `TestPushedConfigBecomesTheActiveVersion` | AC-1 | |
| `TestPushedConfigFirstStart` | AC-2, and the recovery version of AC-8 | |
| `TestPushedConfigInterrupted`, one case for each row | AC-4 | |
| `TestPushedConfigRefusedKeepsTheFile` | AC-5 | |
| `TestPushedConfigNotTaken`, one case each for the rename and the read | AC-6 | |
| `TestPushedConfigNotReadByOtherStarts` | AC-11 | |
| `TestImportRunsAfterTheConfirmWindow`, in `cmd/ze/hub` | AC-10 | |

### Functional Tests
Each needs `option=storage:value=disk`.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `pushed-config-runs-once` | `test/reload/pushed-config-runs-once.ci` | Push a file, restart, commit a change, restart again (AC-1, AC-3) | |
| `pushed-config-refused` | `test/reload/pushed-config-refused.ci` | Push a file with an error (AC-5) | |
| `pushed-config-external-plugin` | `test/reload/pushed-config-external-plugin.ci` | Push a file that only the boot can refuse, then a corrected one (AC-7, AC-9) | |

The removal of the monitor has no test: its revert never changed what ran, so a
test of a closed session would pass before the change too. Each `.ci` file starts as
a draft in `test/draft/reload/`.

### Existing tests that change

An independent agent on `ze-test-judge` approves each row.

| Test | Change | Reason |
|------|--------|--------|
| `TestAutoRevertOnRuntimeFailure`, `TestHealthCheckPassesWithoutFlap`, `TestRevertFallsBackToSeedConfig`, `TestHealthMonitorEndsWithTheHub` (`cmd/ze/health_revert_test.go`) | Deleted with the file | They test the monitor the ruling removes |
| `TestConfigActiveHashWritten` (`cmd/ze/pushed_config_test.go`) | Deleted | The key goes. Nothing read it |
| `TestBootWithValidPushedConfig` | Replaced by `TestPushedConfigBecomesTheActiveVersion` | It asserts the entry that no start reads when a pointer exists |
| `TestBootWithInvalidPushedConfigFallsBack` | Replaced by `TestPushedConfigRefusedKeepsTheFile` | It asserts that the refused file is deleted |
| `TestCheckPushedConfigRemoveError` | Replaced by `TestPushedConfigNotTaken` | The failing call is now the rename. The stored configuration still boots |
| `TestBootWithSeedConfigOnly` | Calls the new function, same assertion | The function it calls goes |
| `TestRescueLeavesStoreUnchanged` (`cmd/ze/hub/rescue_store_test.go`) | Loses the write of `KeyConfigLastGoodPushed` | The key goes. The comparison of the whole store stays |
| `TestBootstrapRoundTrip` (`internal/component/plugin/coordinator_test.go`) | Loses the `HealthPeerCallback` field and its fake | The field goes. Every other field is still compared |

These stay as they are: `TestLastKnownGoodHashVerification`,
`TestJudgeConfigBeforeBootHandsLoadConfigThePlugins`, the tests of `ConfigRefused` in
`cmd/ze/hub/rescue_test.go`, the tests of `internal/appliance/cmd_assemble_lkg_test.go`,
and `TestConfigWriteDoesNotDropStateKey`, which uses the text of a removed key as a
plain key name.

## Subsystems changed

- `cmd/ze` - the import replaces the write of the legacy entry, the monitor goes, and a test-build file names another inbox
- `cmd/ze/hub` - the step that runs the import, the event code, the removed callback, and the comments of `ConfigRefused` that name a pushed file
- `internal/component/plugin/registry` - the monitor's bootstrap field goes, and one comment changes
- `internal/component/bgp/config` - the reader of that field goes
- `internal/component/config/storage` - one comment that names `writeConfigActiveHash`
- `pkg/zefs` - three keys go, and the description of the recovery key covers the first start
- `internal/le/arch/fspersistence` - one allowlist entry, because the import renames a file that an operator owns

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG, CLI, completion, pipes | N-A | No setting and no command changes |
| Env var registration | Yes | One private key, in the `zetest` build only |
| Functional test | Yes | The three `.ci` files above |
| Doctor check for runtime dependencies | No | The inbox is optional. A start without it is normal |
| Doctor code per problem class | Yes | `doctor-config-push-not-applied`, an event code of `cmd/ze/hub`, on each `Warn` line. A text the boot refuses keeps `doctor-config-rescue`. The `ze doctor` row of a past push is AC-29 of `spec-doctor-coverage-11-hub-engine.md` |
| Prometheus | N-A | It happens once, before Ze serves |

### Documentation Update Checklist
- [ ] `docs/architecture/appliance/device-config.md` - the inbox, the refused file, the steps after a stop. The monitor and the three keys go
- [ ] `docs/architecture/core-design.md` section 21 - the inbox paragraph
- [ ] `docs/architecture/hub-architecture.md` - the two places that name `checkPushedConfig`, `HealthRevert` and the undo of a pushed file
- [ ] `docs/architecture/appliance/remote-operations.md` - the sentence about the boot monitor
- [ ] `docs/architecture/appliance/README.md`, `cmd/ze/README.md` - the index lines "legacy boot inbox" and "health revert"
- [ ] `docs/architecture/storage-backends.md` - the inbox as a caller of `ImportConfig`, and the recovery version of a first start
- [ ] `docs/functional-tests.md` - the test key
- [ ] The ruling as a row of `## Design decisions` in `docs/architecture/appliance/device-config.md`

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | none: `grep -rn "config-pushed" features` | |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/appliance.md` | The inbox paragraph and "Boot-time pushed-file monitor" |
| Website-only | none: `grep -rn "config-pushed\|last-known-good-pushed" website` finds one published change note, which stays as written | |
| Comparison | none: the same search | |
| Wiki, updated by the wiki sync | `../wiki/appliance.md` | The paragraph on stored startup |

## Design presentation

### What changes

A configuration file copied to `/perm/ze/config-pushed.conf` runs at the next start
of Ze, once. Ze makes it the active configuration, removes the file, and keeps the
previous configuration in the history. A commit made afterwards stays. Ze refuses a
file with an error, says why, and keeps it beside the inbox for the operator. The
30 second monitor and its revert are removed.

| Step of the start | Before | After |
|-------------------|--------|-------|
| `cmdStart` | writes the file to an entry, starts the monitor | hands the import to the hub |
| `hub.Run`, after the recoveries | - | takes the file, judges it, `storage.ImportConfig`, removes it |
| `hub.Run`, reads the configuration | the old active version | the pushed version |

### Before and after

1. A valid file on a running appliance.
   - Before: Ze prints `config: using pushed config from /perm/ze/config-pushed.conf`, runs the old configuration, and prints the same line at each start.
   - After: Ze runs the file, and says once that it is the active configuration and was removed from the inbox.
2. A file with an error.
   - Before: `warning: pushed config invalid, ignoring`, the reason, and the file is deleted.
   - After: the reason, the configuration that runs, and `fix: ze config validate /perm/ze/config-pushed.conf.refused`.
3. A BGP session closes 10 seconds after the start.
   - Before: the log says that Ze reverted the configuration, and it did not.
   - After: the pushed configuration stays. The operator goes back with `ze config rollback`.
4. A file that declares an external plugin and holds a bad value.
   - Before: on a first start Ze stops, and the next start runs the previous configuration.
   - After: Ze runs the earlier configuration at once, and `ze doctor` says so.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Import in `cmdStart`, where the file is read today | The hub reverts an open confirmed commit after that, and would write over the pushed version. A leftover candidate would refuse the import |
| Publish through `publishRecoveredConfig` | It stages through the entry for writers no operator decides. An operator wrote this file |
| Keep `ConfigRefused` for the inbox: put the previous version back and exit 1 | The decision of 2026-12-24 runs an earlier configuration in place of an exit. It would also hide the refusals that do not call it, such as a failed schema evolution |
| Remove the file without taking it first | When the removal fails, each start imports the file again and undoes later commits |
| Record the hash of the last imported file in the store | One more key that must be cleared, or a second push of the same text is ignored |

### Documents departed from

| Page | It says today | It says after this work |
|------|---------------|-------------------------|
| `docs/architecture/hub-architecture.md`, "What the daemon does at start" | A pushed file the boot refuses is undone, and Ze stops | Ze runs the earlier configuration, as the decision of 2026-12-24 in `core-design.md` says. A managed first start is as before |
| `docs/architecture/appliance/device-config.md`, "Legacy boot inbox" | A refused file is deleted | A refused file is kept as `/perm/ze/config-pushed.conf.refused` |
| `docs/architecture/appliance/device-config.md`, "Decisions" | A startup hash, a monitor that writes the previous configuration, and its 30 seconds | The three rows go, by the ruling of 2026-12-31 |

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | A new appliance starts for the first time with a pushed file, and only the boot can see that the file is wrong. Does Ze run the configuration built into the image? | (a) Yes, recommended: the device keeps its network, so the operator can correct the file. The report then says that this configuration ran before, although it was only stored. (b) No: Ze stops, as the decision of 2026-12-24 says when nothing has run yet. Then step 4 loses its recovery version, and AC-8 goes | |

## Implementation Steps

1. **Phase: wiring** - the test key, the step in `run`, and the three `.ci` files, which fail.
2. **Phase: import** - the unit tests, then the import, its messages and the event code. `checkPushedConfig`, `revertPushedConfig` and `writeConfigActiveHash` go first.
3. **Phase: monitor** - delete the items of "What goes with the monitor", with their tests.
4. **Phase: pages** - each page above changes in the phase that makes it wrong. This phase checks that none is left.

## Checklist

### Goal Gates (MUST pass)
- [ ] C-1 answered, and AC-1..AC-11 all demonstrated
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
