# Spec: pre-upgrade-config-validation

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P1 |
| Subsystem | appliance |
| Release reason | A new release that refuses syntax or validator rules accepted by the running release breaks startup when no earlier accepted configuration works or exists; validating the active configuration with the staged binary before publishing and restarting catches the refusal while the old release keeps serving |
| RFC gaps | - |
| Depends | - |
| Phase | 3/3 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

When Ze upgrades to a newer release that refuses a value or syntax the previous
release accepted (for example, removing a deprecated leaf such as BGP
`connection md5 ip` or tightening a custom validator), restarting straight into
the new binary causes `ze start` to refuse both the current configuration and
any recorded earlier configuration. Without Option B (a management-only half-up
mode, which Thomas withdrew on 2026-12-14 and declined again on 2026-12-24),
the router exits with status 1 and requires console access.

**Goal.** Validate the router's active configuration against the **new** release
before self-update publishes the new version directory or restarts into it,
matching Junos `request system software add` validation. Also add a `--local`
flag to `ze config validate` so a staged binary always validates using its own
compiled schema and local external-plugin declare mode instead of forwarding
the check to the running old daemon over SSH. Print pre-restart validation
guidance for manual `ze install release` and document bastion pre-validation
with `--testboot` for gokrazy appliances.

**Separation of concerns.** This spec covers *static configuration refusal*
before a release activates. It does not simulate live routing, next-hop
resolution, or convergence (which are runtime regressions handled by
`commit confirmed` and A/B `--testboot`). It does not change what `ze start`
does when a boot configuration is refused (`spec-start-from-an-accepted-configuration.md`).

**Post-release migration compatibility.** When `migration.Evolution` steps are
registered after the first release, configs that parse cleanly and only need
post-parse evolution still pass `ze config validate`, so the upgrade proceeds
and `applyEvolutions` rewrites them on boot. Syntax-breaking changes that
require `ze config migrate` fail `ze config validate` with the registered
relocated-container or retired-leaf fix line, blocking the restart safely
until migrated.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/appliance/self-update.md` - archive staging, verification, restart flow
  → Constraint: `stageVersionDirectory` validates `<staging>/ze version` before atomic rename to `<zeHome>/<release>`; config validation runs immediately after that check and before rename, removing `stagingDir` on refusal.
- [ ] `docs/architecture/config/system-update.md` - backend selection, update history, doctor codes
  → Constraint: doctor diagnostic codes for update lifecycle register in `internal/component/config/system/register_doctor_codes.go` via `diagnostic.Register` and `diagnostic.RegisterEventCode`.
- [ ] `docs/architecture/config/yang-config-design.md` - `ze config validate` routing and external-plugin declare mode
  → Constraint: `judgeConfigWithContext` forwards configs declaring external plugins to the running daemon over SSH first, so a staged binary MUST skip SSH forwarding (`--local`) to avoid validating against the old daemon's schema.
- [ ] `docs/architecture/appliance/ota-push.md` - gokrazy A/B image push and `--testboot`
  → Constraint: gokrazy appliances are immutable; pre-upgrade validation happens on the bastion before `ze appliance push` alongside `--testboot`.
- [ ] `docs/architecture/cli/plugin-modes.md` - versioned layout and launcher script
  → Constraint: `launcher.sh` does not modify or replace existing versions; it only prints the pre-restart validation line after placing a new release.
- [ ] `docs/architecture/config/syntax.md` - schema evolution and migration infrastructure
  → Constraint: `migration.Evolution` runs after parse, so future evolutions pass pre-upgrade validation while breaking syntax changes fail with migration hints.

**Key insights:**
- `stageVersionDirectory` already executes `<staging>/ze version` with `ZE_VERSION` stripped and a 10-second timeout; reusing that exact subprocess pattern keeps the design minimal.
- `ze config validate -` already reads configuration bytes from stdin, so stored configs can be validated with zero store-lock contention against the running daemon.
- `cmd/ze/hub/main_system.go` constructs the update backend inside `startBackend`; passing the active config authority path, a read-only bytes supplier for stored configs, `configDir`, and recorded `--plugin` flags through `system.BackendOptions` keeps `internal/component/config/system` free of hub coupling.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/config/system/selfupdate_archive.go` - `stageVersionDirectory` extracts into `.staging-<release>-*`, validates the binary file, runs `defaultVerifyStagedBinary` (`<staging>/ze version`), and immediately renames to `<zeHome>/<release>` with no config check.
- [ ] `internal/component/config/system/selfupdate.go` - `selfUpdater` holds `verifyBinaryFunc` and records `UpdateEvent` results (`success`, `failed-signature`, `failed-download`, `failed-checksum`, `failed-stage`, `blocked-minimum-version`).
- [ ] `internal/component/config/system/selfupdate_shared.go` - defines `UpdateEvent` and `ExtendedUpdateStatus`.
- [ ] `internal/component/config/system/backend.go` - `BackendOptions` carries `GokrazySocketPath` and `IdentityStore` from hub to backend factory.
- [ ] `internal/component/config/system/backend_ze_distro.go` - `newZeBackend` constructs `selfUpdater` without any config authority or validator hook.
- [ ] `internal/component/config/system/register_doctor_codes.go` - registers update-related doctor codes (`doctor-update-signature-invalid`, `doctor-update-history-persist-failed`, `self-update`).
- [ ] `cmd/ze/hub/main_system.go` - `startBackend` constructs `system.NewBackend` without passing config path, stored-config reader, config directory, or CLI `--plugin` flags.
- [ ] `internal/component/config/cli/cmd_validate.go` - `cmdValidate` accepts `-v`, `-q`, `--pending`, `--limit`, `--user`, and supports `-` for stdin; always routes through `judgeConfigWithContext`.
- [ ] `internal/component/config/cli/validate_route.go` - `judgeConfigWithContext` asks the running daemon over SSH when `question.needsDaemon` is true, falling back to local `runValidationUnansweredWithContext` only when no daemon answers.
- [ ] `internal/core/installlayout/launcher.sh` - `handle_install_release` verifies the release signature and calls `place_release` without telling the operator to validate their configuration with the new release before restarting.

**Behavior to preserve:**
- Signature, target (OS/arch/flavor), version ordering, `minimum-version`, size cap, SHA-256 download check, re-hash before unpack, and archive member safety rules.
- `ze config validate` default behavior (asking the running daemon first for external-plugin configs when `--local` is not passed).
- `package-managed` and `gokrazy-ab` backend behavior and refusals.
- Existing `UpdateEvent` history ring (20 entries, persisted under `meta/config/update-history`).

**Behavior to change:**
- `stageVersionDirectory` validates the daemon's active configuration using the staged binary (`--local`) right after `defaultVerifyStagedBinary` and before `os.Rename`.
- `ze config validate` gains `--local` to skip daemon SSH forwarding and always validate in the invoked binary's own process (running external plugins in declare mode).
- Refused pre-upgrade validation removes `stagingDir`, skips publication and restart, records `failed-config-incompatible`, and raises `doctor-update-config-incompatible` with a redacted diagnostic and fix.
- `launcher.sh` prints the exact `ZE_VERSION=<release> ze config validate --local <config>` line after `place_release`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Staged binary self-check | `internal/component/config/system/selfupdate_archive.go` `defaultVerifyStagedBinary` | Runs `<staging>/ze version` with `ZE_VERSION` removed and a 10-second timeout before atomic rename | Extends: adds `defaultValidateStagedConfig` right after the version check in `stageVersionDirectory`, reusing the same env stripping, staging cleanup, and timeout shape |
| Update backend options | `internal/component/config/system/backend.go` `BackendOptions` | Passes runtime-only hub options (`GokrazySocketPath`, `IdentityStore`) to the backend factory | Extends: carries optional config authority (file path or read-only bytes supplier), `ConfigDir`, and `CLIPlugins` |
| Config validator CLI | `internal/component/config/cli/cmd_validate.go` `cmdValidate`; `validate_route.go` `judgeConfigWithContext` | Validates file or stdin (`-`); forwards external-plugin configs to the running daemon over SSH first | Extends: adds `--local` so `<staging>/ze` always judges with its own schema and local declare mode |
| Self-update history and report bus | `internal/component/config/system/selfupdate.go` `recordEvent`; `register_doctor_codes.go` | Persists 20 `UpdateEvent` rows and raises update warnings under registered doctor codes | Extends: adds `failed-config-incompatible` result and `doctor-update-config-incompatible` code |
| Versioned launcher install | `internal/core/installlayout/launcher.sh` `handle_install_release` | Verifies archive signature and places `<prefix>/lib/ze/<release>/` | Extends: prints the pre-restart validation command after `place_release` |
| Boot-time downgrade recovery | `internal/component/config/stamp.go` `RecoverConfig` | Recovers from a newer-stamped config after downgrade | Does not apply: this spec validates before upgrading to a newer release |
| Boot-time rescue | `plan/release/fixes/spec-start-from-an-accepted-configuration.md` | Runs the last accepted version when `ze start` refuses the current text | Does not apply: complements it by catching breaking upgrades before restart |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/appliance/self-update.md` | Decisions | `internal/component/config/system/selfupdate_archive.go` | "verified by running `<staging>/ze version`" | agrees | `defaultValidateStagedConfig` runs right after the version check and removes `stagingDir` before rename on failure |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only" | agrees | Validation runs inside the Linux `ze-self-update` backend only; appliances stay immutable |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR" | agrees | Not touched |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-17 | "R in YY.WW.DR is the build's number within its UTC day" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BGP BFD leaves" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across BGP" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "may stand alone in any address list and means nobody" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "whose own address list is the literal" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the table’s family" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source among" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "beside `address-group`, `port-group`, `interface-group`, `mark-group` and `mac-group`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Add `external` as a 6th mutually exclusive" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on each server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | `--local` runs the staged binary directly in offline declare mode so external plugin schemas are checked by the new release without contacting the old daemon |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | the governing standard of a valid configuration | "[RFC7950-8.1-2] [MUST] The running configuration datastore MUST always be valid." | agrees | Pre-upgrade validation verifies the active config against the staged release before activation |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13" | agrees | Not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a" | agrees | Pre-upgrade validation runs the same ze config validate verdict via --local |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of" | agrees | Pre-upgrade validation does not change daemon start behavior |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling. This" | agrees | Keeps existing plugin failure handling; adds no management-only mode |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`)" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy" | agrees | Complements boot-time rescue by blocking incompatible upgrades before restart |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Does not change daemon start or rescue behavior; blocks incompatible release staging before restart |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "`ze config edit -f` refuses a" | agrees | Not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer," | agrees | Pre-upgrade validation catches removed leaves such as connection md5 ip before restart |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address" | agrees | Not touched |
| `docs/features/dns-resolver.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses" | agrees | Not touched |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS" | agrees | Pre-upgrade validation reads local config only and never queries host DNS |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | Not touched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "When `\| implied` modifies an existing" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled" | agrees | Not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "An API config session (REST, gRPC," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "In `\| text` and `\| table` output," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "`\| status` and `\| summary` are" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Human rendering (`\| text` and `\| table`) fits" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "`peer` vs `address` field names across" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "Every command that has `\| limit`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "Every command declares, for each of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "On `show bgp` and `show bgp rib`, whose" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "The one word typed after `show bgp rib` is" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "`\| limit` is pre-processing: it narrows" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp peer` answers the peer" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp \| summary` answers the" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "In `\| text` and `\| table`," | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of `show bgp peer \| history` names" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the default" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "Thomas said (voice-transcribed) “we also want" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `\| limit asn 65001` selects" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `name` selects" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public" | agrees | Not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the" | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved" | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage" | agrees | Not touched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside" | agrees | Not touched |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "A keyed `\| limit` key that" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate" | agrees | Not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning and" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment" | agrees | Adds no new env var setting; only strips existing ZE_VERSION when invoking the staged binary |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own configuration blocks" | agrees | Not touched; adds no config leaf or env override |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "The precedence order in the first 2026-12-24 row above is superseded" | agrees | Not touched; adds no env var or CLI option precedence change |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable" | agrees | Not touched; adds no bootstrap config-file env var |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under `system { log { ... } }`" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "`system { log { syslog { ... } } }` supports multiple syslog hosts" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup" | agrees | Not touched |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented" | agrees | Not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "In `open` mode the RFC 8522" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together." | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose the following rule for" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "When a critical alarm becomes visible" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "For Force complete on a staged" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Add the device Alarms" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface" | agrees | Not touched |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is" | agrees | launcher.sh keeps the versioned layout and prints a pre-restart validation line only |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh. The Linux" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to" | agrees | Staged validation runs as the daemon user with no root requirement |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "On vendor Linux kernels, the generated" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path" | agrees | Complements earlier-configuration start path by validating before upgrade restart |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `selfUpdater.stageVersionDirectory` (triggered by automatic `auto-apply` inside maintenance window or manual `update system firmware apply`).
- `ze config validate --local <file|- >` (invoked by `defaultValidateStagedConfig` or directly by an operator/CI pre-upgrade check).

### Transformation Path
1. Hub passes active config authority (`ConfigFilePath` for explicit file, or `ReadConfigBytes` read-only supplier for stored config), `ConfigDir`, and recorded `CLIPlugins` via `system.BackendOptions` when constructing `zeBackend` (`cmd/ze/hub/main_system.go`).
2. After `stageVersionDirectory` finishes archive extraction, file checks, and `defaultVerifyStagedBinary` (`<staging>/ze version`), it calls `validateConfigFunc(ctx, stagedBin, expectedRelease)`.
3. `defaultValidateStagedConfig` runs `<staging>/ze [--plugin <name>...] config validate --local <file-or-stdin>` with `ZE_VERSION` removed, `cmd.Dir = configDir`, and a bounded timeout (15 seconds).
4. For an explicit file it passes the file path; for a stored config it reads the active configuration bytes read-only via the hub-supplied callback and pipes them to stdin (`-`), taking no store write lock. For stdin-launched daemons with no persistent source, validation skips cleanly.
5. `cmdValidate` sees `--local`, skips `askDaemonValidation`, and calls `runValidationWithContext` directly inside the staged binary (which starts any declared external plugins in query/declare mode only).
6. If exit code is 0: `stageVersionDirectory` clears any prior `doctor-update-config-incompatible` warning and proceeds to `os.Rename(stagingDir, destDir)`.
7. If exit code is non-zero or the subprocess times out: `stageVersionDirectory` keeps `committed = false` so `defer os.RemoveAll(stagingDir)` deletes the staging directory, records `failed-config-incompatible` in `UpdateEvent` history, raises `doctor-update-config-incompatible` on the report bus naming the target release, redacted refusal line/path, and fix, and returns an `*opererr.Error` so the running release continues serving unchanged.
8. On manual `ze install release`, `launcher.sh` prints the exact `ZE_VERSION=<release> ze config validate --local <config>` line right after `place_release`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Running daemon ↔ staged `ze` binary | Subprocess exec with `ZE_VERSION` stripped, optional stdin config bytes, bounded timeout, combined output redacted before surfacing | No |
| Hub ↔ `internal/component/config/system` | `system.BackendOptions` fields and optional read-only bytes supplier (no hub import from `system`) | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/config/system/` and `internal/component/config/cli/` for `UpdateEvent`, `BackendOptions`, `defaultVerifyStagedBinary`, `cmdValidate`, and `judgeConfigWithContext`. No network wire protocol, BGP message, or plugin IPC RPC changes. One CLI flag (`--local`) and one `UpdateEvent.Result` string value (`failed-config-incompatible`) are added.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `meta/config/update-history` `UpdateEvent.Result` | Writer: `selfUpdater.recordEvent`. Reader: `show system update history` | `internal/component/config/system/selfupdate.go` `recordEvent`, `selfupdate_shared.go` `UpdateEvent` | Existing string field holds `failed-signature`, `failed-download`, `failed-checksum`, `failed-stage`, `blocked-minimum-version` | Additive new value `failed-config-incompatible`; existing events stay readable unchanged |
| `ze config validate --local` CLI flag | Writer/Caller: `defaultValidateStagedConfig` and operators. Reader: `cmdValidate` | `internal/component/config/cli/cmd_validate.go` `cmdValidate` | Existing `flag.FlagSet` in `cmdValidate` | Additive opt-in flag; omitting `--local` preserves SSH daemon forwarding |

### Integration Points
- `stageVersionDirectory` (`internal/component/config/system/selfupdate_archive.go`) — calls `validateConfigFunc` right after `verifyBinaryFunc`.
- `startBackend` (`cmd/ze/hub/main_system.go`) — populates `system.BackendOptions` with config authority, `ConfigDir`, and `CLIPlugins`.
- `cmdValidate` (`internal/component/config/cli/cmd_validate.go`) — adds `--local` and skips `askDaemonValidation` when set.
- `register_doctor_codes.go` (`internal/component/config/system/`) — registers `doctor-update-config-incompatible` in both `doctorDiagnosticCodes` and `doctorEventCodes`.
- `handle_install_release` (`internal/core/installlayout/launcher.sh`) — prints pre-restart validation line after `place_release`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Staged binary uses its own `ze config validate --local` entrypoint, reusing all YANG, custom validator, and declare-mode checks |
| No unintended coupling (components stay isolated) | Yes | `system` receives a narrow `BackendOptions` callback and never imports `cmd/ze/hub` or `config/storage` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `stageVersionDirectory`, `BackendOptions`, `cmdValidate`, and `recordEvent` |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Update staging runs rarely and never touches packet or UPDATE paths |
| Registration over hardcoding, outbound | Yes | `doctor-update-config-incompatible` registers via `diagnostic.Register` and `diagnostic.RegisterEventCode` in `register_doctor_codes.go` |
| Registration over hardcoding, inbound | Yes | No central switch learns `failed-config-incompatible` or `--local`; `UpdateEvent.Result` is rendered directly |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Running `<staging>/ze --plugin ... config validate --local -` with `cmd.Dir = configDir` reads no lock held by the running daemon | `internal/component/config/cli/cmd_validate.go` `localStdinLGStoreProbe` opens read-only only | Validation times out or fails on lock contention | Unit test with live store and `defaultValidateStagedConfig` | confirmed |
| A-2 | Passing `--local` prevents the staged binary from contacting the old daemon over SSH for configs declaring external plugins | `internal/component/config/cli/validate_route.go` `judgeConfigWithContext` | Staged binary validates against the old release's schema and misses breaking changes | `TestValidateLocalSkipsDaemonAsk` | confirmed |
| A-3 | Redacting combined output through `redact.URL` and dropping quoted/value tokens on refused lines prevents secrets from leaking into history, logs, or doctor findings | `internal/core/redact/redact.go` | Secret value appears in `doctor-update-config-incompatible` | `TestStagedConfigValidationRedactsSecrets` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Running a pre-existing config that has an already-excluded optional service block blocks self-update until fixed | `doctor-update-config-incompatible` names that block | Intentional under strict validation: operator fixes the block or explicitly validates before upgrading |
| R-2 | Staged binary validation hangs when an external plugin misbehaves in declare mode | 15s context timeout fires | `exec.CommandContext` terminates the staged binary, deletes `stagingDir`, and records `failed-config-incompatible` |
| R-3 | Older release archives being tested lack `--local` | Unknown flag exit code from staged binary | Check `defaultValidateStagedConfig` runs strictly against new releases built with `--local`; unit tests inject fake binaries |
| R-4 | `manualApply` previously checked `failed-stage` for every `stageVersionDirectory` error | History event shows generic `failed-stage` instead of `failed-config-incompatible` | Return a typed sentinel error (`errConfigIncompatible`) from `validateConfigFunc` so `attemptStage` and `manualApply` record `failed-config-incompatible` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A legitimate upgrade is blocked and stays on the running release (fail-safe), or a broken upgrade proceeds as it does today |
| How is it reverted? | Single commit revert; `UpdateEvent.Result` strings stay valid |
| Who else touches this path? | `cmd/ze/hub/main_system.go`, `internal/component/config/system/`, `internal/component/config/cli/`, `internal/core/installlayout/launcher.sh` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `selfUpdater.stageVersionDirectory` with refusing validator binary | → | `defaultValidateStagedConfig` aborts staging, deletes `stagingDir`, records `failed-config-incompatible`, raises `doctor-update-config-incompatible` | `TestStageVersionDirectoryBlocksIncompatibleConfig` |
| `ze config validate --local <file>` with external plugin declared | → | `judgeConfigWithContext` bypasses `askDaemonValidation` and judges locally | `TestValidateLocalSkipsDaemonAsk` |
| `cmd/ze/hub` `startBackend` | → | populates `system.BackendOptions` config authority fields | `TestStartBackendPassesConfigAuthority` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `stageVersionDirectory` stages a release whose `config validate --local` exits 0 | `stagingDir` is renamed to `<zeHome>/<release>`, any prior `doctor-update-config-incompatible` warning is cleared, and `success` is recorded | None |
| AC-2 | `stageVersionDirectory` stages a release whose `config validate --local` exits non-zero (e.g., removed `connection md5 ip` or invalid `policy route`) | `stagingDir` is removed, `<zeHome>/<release>` is not created, the running version keeps serving, `failed-config-incompatible` is recorded in update history, and `doctor-update-config-incompatible` is raised with the refusal line/path and fix | Existing installed releases remain untouched |
| AC-3 | Stored configuration (`ConfigSourceStored`) is active during self-update | `defaultValidateStagedConfig` reads the active configuration bytes read-only and pipes them via stdin (`-`) with `cmd.Dir = configDir` and `ZE_VERSION` removed, taking no store write lock | None |
| AC-4 | Daemon started with `--plugin` flags or an explicit file path | `defaultValidateStagedConfig` forwards each `--plugin <name>` before `config validate --local` and passes the explicit file path | None |
| AC-5 | `ze config validate --local` runs on a config declaring an external plugin while a daemon is reachable | `askDaemonValidation` is never called; validation runs in-process using the invoked binary's own schema and local declare mode | Omitting `--local` keeps existing SSH daemon-first behavior |
| AC-6 | Validation failure output contains URLs with credentials or sensitive values | Doctor finding and log message redact credentials and bound message length cleanly; no secret value is emitted | None |
| AC-7 | Manual `ze install release` finishes `place_release` | `launcher.sh` prints the exact command `ZE_VERSION=<release> ze config validate --local <config>` to run before restarting the service | Does not block offline/bootstrap installs that have no config yet |
| AC-8 | Previous release had `doctor-update-config-incompatible` raised, then operator fixes config and retry passes | The warning is cleared and the new release stages normally | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `update system firmware apply` toward a release that removed `connection md5 ip` | `manualApply` -> `stageVersionDirectory` -> `defaultVerifyStagedBinary` -> `defaultValidateStagedConfig` -> abort, delete staging, `failed-config-incompatible`, `doctor-update-config-incompatible` | `TestStageVersionDirectoryBlocksIncompatibleConfig` |
| 2 | Fixes the offending line and retries `update system firmware apply` | `stageVersionDirectory` -> validation exits 0 -> warning cleared -> atomic rename to `<zeHome>/<release>` | `TestStageVersionDirectoryClearsWarningOnPass` |
| 3 | Runs `ze config validate --local router.conf` before restarting a manually installed release | `cmdValidate` (`--local`) -> local schema + declare mode -> exit 0 or 1 with exact line and fix | `TestValidateLocalSkipsDaemonAsk` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestStageVersionDirectoryBlocksIncompatibleConfig` | AC-2: removes `stagingDir`, refuses publish, returns `errConfigIncompatible` | |
| `TestStageVersionDirectoryClearsWarningOnPass` | AC-1, AC-8: publishes release and clears prior warning | |
| `TestDefaultValidateStagedConfigStoredStdin` | AC-3: pipes bytes to `-`, sets `cmd.Dir`, strips `ZE_VERSION` | |
| `TestDefaultValidateStagedConfigForwardsPlugins` | AC-4: passes `--plugin` flags and explicit file path | |
| `TestDefaultValidateStagedConfigTimeout` | R-2: bounded context timeout aborts staging cleanly | |
| `TestStagedConfigValidationRedactsSecrets` | AC-6: secret/credential redaction in refusal diagnostic | |
| `TestValidateLocalSkipsDaemonAsk` | AC-5: `--local` never invokes `daemonAsk` | |
| `TestStartBackendPassesConfigAuthority` | Wiring: `cmd/ze/hub` forwards authority, `ConfigDir`, `CLIPlugins` | |
| `TestLauncherPrintsPreRestartValidate` | AC-7: `launcher.sh` prints `ZE_VERSION=<release> ze config validate --local` after `place_release` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `validateConfigTimeout` | 15s fixed | 15s | N/A (fixed constant) | N/A (fixed constant) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `self-update-config-incompatible` | `test/plugin/self-update-config-incompatible.ci` | Self-update validates against the staged release and refuses a breaking upgrade without restarting | |

## Subsystems changed
- `internal/component/config/system` - add config-authority fields on `BackendOptions`, `validateConfigFunc` / `defaultValidateStagedConfig` in `stageVersionDirectory`, `failed-config-incompatible` history result, and `doctor-update-config-incompatible` doctor code
- `internal/component/config/cli` - add `--local` flag to `ze config validate` bypassing SSH daemon forwarding
- `cmd/ze/hub` - pass active config authority, `ConfigDir`, and recorded `CLIPlugins` to `system.NewBackend`
- `internal/core/installlayout` - print pre-restart `ZE_VERSION=<release> ze config validate --local` guidance in `launcher.sh`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new config leaves or RPCs |
| YANG validation constraints | No | No new leaves |
| YANG custom validators | No | Reuses existing validators inside staged binary |
| CLI commands/flags | Yes | `--local` flag on `ze config validate` (`internal/component/config/cli/cmd_validate.go`) |
| CLI grammar (keyword before value) | N-A | Standard boolean flag matching `-v`, `-q`, `--pending` |
| Editor autocomplete | N-A | Shell-level CLI flag only |
| Functional test for new RPC/API | Yes | `test/plugin/self-update-config-incompatible.ci` |
| Pipe completeness | N-A | Exit-code/text validation command unchanged |
| Env var registration | No | Strips existing `ZE_VERSION` only |
| Doctor check for runtime dependencies | No | No new runtime dependency |
| Doctor code per problem class | Yes | `doctor-update-config-incompatible` in `internal/component/config/system/register_doctor_codes.go` (report-bus warning cleared on successful validation) |
| Prometheus counters/metrics | No | Existing update history and doctor warning surface the event |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/self-update.md` |
| 2 | Config syntax changed? | No | No syntax change |
| 3 | CLI command added/changed? | Yes | `docs/guide/configuration.md` (`ze config validate --local`) |
| 4 | API/RPC added/changed? | No | No API/RPC change |
| 5 | Plugin added/changed? | No | No plugin change |
| 6 | Has a user guide page? | Yes | `docs/guide/self-update.md`, `docs/guide/operations.md` |
| 7 | Wire format changed? | No | No wire change |
| 8 | Plugin SDK/protocol changed? | No | No SDK/protocol change |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC change |
| 10 | Test infrastructure changed? | No | No harness change |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Searched `docs/comparison.md` and `website/compare/` for self-update pre-validation; none listed |
| 12 | Internal architecture changed? | Yes | `docs/architecture/appliance/self-update.md`, `docs/architecture/appliance/ota-push.md`, `docs/architecture/config/system-update.md` |
| 13 | Route metadata keys added/changed? | No | No metadata change |
| 14 | Prometheus counters added/changed? | No | No metric change |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Only a CLI flag and a doctor code |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked via `./le spec citation anchors spec plan/release/fixes/spec-pre-upgrade-config-validation.md` during implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/self-update.md` troubleshooting table and workflow steps |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/self-update.md` | Missing pre-upgrade config validation step before publishing a staged release | 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/self-update.md`, `docs/guide/operations.md`, `docs/guide/configuration.md` | Missing `failed-config-incompatible`, `doctor-update-config-incompatible`, `--local`, and pre-restart validation guidance | 3 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: searched `website/` for `self-update` and `firmware apply` | No website-only self-update page contradicts this | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: no pre-upgrade validation cell exists today | No false claim to correct | - |
| Wiki (`grep -il "self-update\|firmware apply\|upgrade" ../wiki/*.md`) | none: no `../wiki` checkout present | - | wiki sync |

## Design presentation

### What changes

Before self-update activates a newly downloaded release, it asks the staged new
binary to validate the router's active configuration using `--local` (never
delegating back to the running old daemon). If the new release refuses the
configuration, Ze removes the staging directory, records
`failed-config-incompatible` in update history, raises
`doctor-update-config-incompatible` with the redacted refusal and fix, and keeps
the old release running untouched. Manual `ze install release` prints the
matching pre-restart validation command.

### Before and after

1. Self-update onto a newer release (`26.52.10`) that removed BGP `connection md5 ip`.

   Before: Ze downloads, checks `<staging>/ze version`, renames `26.52.10` into
   place, restarts, and exits 1 at boot on line 31. The router goes offline.

   After: Ze stays up on the old release with full routing, firewall, and SSH.
   `show system update history` shows `failed-config-incompatible`, and
   `ze show doctor` reports:

   ```text
   error: update to 26.52.10 blocked: the new release refused /etc/ze/router.conf at line 31: unknown field in md5: ip
     running version unchanged; staging directory removed and no restart performed
   fix: correct the reported line (or run ze config migrate), then retry update system firmware apply
   ```

2. Manual `ze install release ze_26.52.10_linux_amd64.tar.gz`.

   After `place_release`:

   ```text
   To validate your configuration before restarting:
     ZE_VERSION=<release> ze config validate --local <config-file>
   ```

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Validate after restart with Option B management-only mode | Thomas withdrew management-only mode on 2026-12-14 and declined Option B; it cannot safely run routing or solve unclosed braces |
| Rely on running daemon SSH forwarding inside `ze config validate` | Queries the *old* daemon's schema for external plugins instead of the *new* release's schema |
| Skip validation on stored configs | Would leave appliance/stored-config hosts unprotected against breaking upgrades |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Validation strictness | (a) strict `ze config validate --local` (recommended, blocks until fixed); (b) start-mode exclusions | Strict (a) — simplest, zero new validation mode, catches every refusal |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `BackendOptions` config-authority fields, `validateConfigFunc` seam on `selfUpdater`, `--local` flag on `cmdValidate`, and failing wiring tests
   - Tests: `TestStageVersionDirectoryBlocksIncompatibleConfig`, `TestValidateLocalSkipsDaemonAsk`, `TestStartBackendPassesConfigAuthority`
   - Verify: entry points exist; tests fail while stub does not block or bypass daemon ask
2. **Phase: Validation, doctor code, and launcher guidance** -- implement `defaultValidateStagedConfig`, secret redaction, `failed-config-incompatible`, `doctor-update-config-incompatible`, `launcher.sh` post-install guidance, and remaining unit/functional tests
   - Tests: all unit tests in TDD Plan + `test/plugin/self-update-config-incompatible.ci`
   - Verify: tests pass, scoped lint clean
3. **Phase: Docs** -- update `features/self-update.md`, `docs/architecture/appliance/self-update.md`, `docs/architecture/appliance/ota-push.md`, `docs/architecture/config/system-update.md`, `docs/guide/self-update.md`, `docs/guide/operations.md`, `docs/guide/configuration.md`
   - Verify: `./le doc check all` passes

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-8 has an implementation at file:line |
| Feature completeness | Self-update, manual install, and `--local` CLI all wired end to end |
| Correctness | Staged binary NEVER calls the running old daemon over SSH (`--local` passed); `stagingDir` deleted on failure |
| Naming | Doctor code `doctor-update-config-incompatible` and history result `failed-config-incompatible` match everywhere |
| Data flow | Stored configs validated via stdin read-only with no store write lock |
| Operator errors and doctor codes | Failure returns `*opererr.Error` with fix on last line; report-bus raise and clear use `codeUpdateConfigIncompatible` |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Pre-upgrade check in `stageVersionDirectory` | `TestStageVersionDirectoryBlocksIncompatibleConfig` and `TestStageVersionDirectoryClearsWarningOnPass` |
| `--local` flag in `ze config validate` | `TestValidateLocalSkipsDaemonAsk` |
| Doctor code `doctor-update-config-incompatible` | Registered in `register_doctor_codes.go`, checked in unit test |
| Launcher pre-restart line | `TestLauncherPrintsPreRestartValidate` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Secret leakage | Refusal output redacted with `redact.URL` and value-bearing tails stripped before logging/doctor/history |
| Lock / DoS | Bounded 15s timeout on staged validation subprocess; stdin read-only takes no store lock |
| Env leakage | `ZE_VERSION` stripped before running staged binary |
| Symlink / staging safety | Runs strictly after `extractReleaseArchive` and `validateStagedBinaryFile` |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read Current Behavior; fix root cause at owning layer |
| Lint failure | Fix inline |
| Functional test fails | Check AC vs code and fix producing layer |
| 3 fix attempts failed | STOP and report all 3 approaches |

## Design Insights
- Caught in `internal/component/config/cli/validate_route.go` (`judgeConfigWithContext`): `ze config validate` forwards external-plugin configs to the running daemon over SSH before trying local declare mode, which is why `--local` is mandatory for staged-binary validation.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Add `--local` to `ze config validate` | Rely on default `ze config validate` | Default forwards external-plugin configs to the *old* running daemon over SSH |
| Strict validation before rename | `--for-start` excluding optional blocks | Simplest and catches every config refusal before restart |
| Pipe stored config bytes via stdin `-` | Point staged binary at live store directory | Avoids store lock contention with the running daemon |

## Known Limitations
- Manual package-managed upgrades (`apt`/`dnf`/`brew`) and appliance pushes where the operator skips pre-validation still hit boot-time Option A if no accepted `recovery` config exists.
- Pre-existing invalid optional service blocks cause strict validation to hold the upgrade until fixed.
- Does not detect runtime routing regressions after a valid config starts (covered by `commit confirmed` and A/B `--testboot`).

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
- [ ] AC-1..AC-8 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted tests pass, run in main checkout by main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled
- [ ] Critical Review passes and `ai/rules/quality.md` satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: no protocol change)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/release/fixes/spec-pre-upgrade-config-validation.md` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- Added `--local` to `ze config validate` (`internal/component/config/cli/cmd_validate.go`, `internal/component/config/cli/register_inspection_flags.go`, `internal/component/config/cli/validate_route.go` `judgeConfigWithLocal`) so an invoked release binary always validates using its own compiled schema and local external-plugin declare mode instead of forwarding to the running daemon over SSH (`askDaemonValidation`).
- Added `ConfigFilePath`, `ReadConfigBytes`, `ConfigDir`, and `CLIPlugins` fields to `system.BackendOptions` (`internal/component/config/system/backend.go`) and wired `cmd/ze/hub/main_system.go` (`setUpdateConfigAuthority`, `startBackend`) and `cmd/ze/hub/main.go` (`runYANGConfig`) to forward active config authority (using `configstorage.ReadAuthorityConfig` for stored configs so rescue overlays are never substituted).
- Added `validateConfigFunc` / `defaultValidateStagedConfig` in `internal/component/config/system/selfupdate_archive.go` right after `defaultVerifyStagedBinary` and before `os.Rename(stagingDir, destDir)`. Runs `<staging>/ze [--plugin <name>...] config validate --local <file|->` with `ZE_VERSION` removed, `cmd.Dir = configDir`, and a 15-second timeout (`validateConfigTimeout`). On failure or timeout, `summarizeConfigRefusal` strips control chars and redacts secrets before bounding length, removes `stagingDir`, raises `doctor-update-config-incompatible` on the report bus, and returns `*opererr.Error` wrapping `errConfigIncompatible`. On pass, clears any prior `doctor-update-config-incompatible` warning and publishes the directory.
- Added `updateResultConfigIncompatible = "failed-config-incompatible"` in `internal/component/config/system/selfupdate.go` (`attemptStage`, `manualApply`) and registered `doctor-update-config-incompatible` in `internal/component/config/system/register_doctor_codes.go` (`doctorDiagnosticCodes`, `doctorEventCodes`).
- Updated `internal/core/installlayout/launcher.sh` (`handle_install_release`) to print `ZE_VERSION=$ze_new ze config validate --local <config-file>` after `place_release`.
- Added unit tests (`TestStartBackendPassesConfigAuthority`, `TestValidateLocalSkipsDaemonAsk`, `TestLauncherPrintsPreRestartValidate`, and 8 tests in `internal/component/config/system/selfupdate_validate_test.go`), fixture mode `plugin/self-update-scenario config-incompatible` (`internal/test/fixture/selfupdate_signed.go`), and promoted `test/plugin/self-update-config-incompatible.ci`.

### Bugs Found/Fixed
- Distro lint findings in `9d3cd0a199`: inverted negated check in `defaultValidateStagedConfig` (`selfupdate_archive.go`), `rangeValCopy` in `findUpdateConfigWarning`, and `string(gotStdin) != string(wantBytes)` replaced with `bytes.Equal` in `selfupdate_validate_test.go`.
- Closure review found 4 missing `## Design documents` decision rows added on 2026-12-24 on `yang-config-design.md`, `core-design.md`, and `environment.md`; added as `agrees` rows above.
- Closure review refreshed `Doc review` in `features/self-update.md` to `2026-12-24` to match the `docs/guide/self-update.md` edit from `26f675b652`.

### Documentation Updates
- `docs/architecture/appliance/self-update.md` (`26f675b652`): documented `defaultValidateStagedConfig`, `--local`, `failed-config-incompatible`, `doctor-update-config-incompatible`, `summarizeConfigRefusal`, and source anchors.
- `docs/architecture/appliance/ota-push.md` (`26f675b652`): documented bastion pre-upgrade `ZE_VERSION=<release> ze config validate --local <config-file>` alongside `--testboot` with source anchors.
- `docs/architecture/config/system-update.md` (`26f675b652`): documented `BackendOptions` config-authority fields, `failed-config-incompatible`, and `doctor-update-config-incompatible` with source anchors.
- `docs/guide/configuration.md` (`26f675b652`): documented `ze config validate --local` with source anchors.
- `docs/guide/operations.md` (`26f675b652`): documented post-install validation command and `doctor-update-config-incompatible` troubleshooting with source anchors.
- `docs/guide/self-update.md` (`26f675b652`): updated step 4, manual install guidance, and troubleshooting table with source anchors.
- `features/self-update.md` (`26f675b652`, `ca00a92acb`, and closure commit): added `defaultValidateStagedConfig`, `test/plugin/self-update-config-incompatible.ci`, unit tests, and refreshed `Doc review` to `2026-12-24`.
- `./le doc index check`: 0 issues in any file of this spec (1 unrelated pre-existing anchor `KernelSuite.argv` in `docs/functional-tests.md`).
- Public pages: `features/self-update.md` (`26f675b652`, `ca00a92acb`, closure), `docs/guide/self-update.md` (`26f675b652`), `docs/guide/operations.md` (`26f675b652`), `docs/guide/configuration.md` (`26f675b652`); `website/` search found `website/compare/nos.md` and `website/compare/bgp.md` citing changed files, both read and listed under `checked` in `website/changes/fragments/pre-upgrade-config-validation.md`; `docs/comparison.md` search for `self-update|firmware apply` returned 0 hits.
- Wiki pages left behind until the next wiki sync: `self-update` (`website/data/wiki.json`, no `../wiki` checkout present).

### Deviations from Plan
- `cmd/ze/hub/main_system.go` reads stored configs via `configstorage.ReadAuthorityConfig` (instead of reading rescue overlays), matching `spec-start-from-an-accepted-configuration` so pre-upgrade validation judges the authoritative stored config.
- `selfUpdater` passes `BackendOptions` whole to `newSelfUpdater` instead of passing `identity.Storage` alone.
- `test/plugin/self-update-config-incompatible.ci` is verified against a stubbed refusing binary inside a signed release archive via `plugin/self-update-scenario config-incompatible`, exercising real hub wiring, live download, staging, history persistence, and `show doctor` over SSH.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `26f675b652` initially had 3 minor distro-lint findings (`defaultValidateStagedConfig` negated branch, `rangeValCopy` in test helper, string conversion in `bytes.Equal` check) | Distro lint flagged all three on `claude` | Main thread distro lint run | Fixed in `9d3cd0a199`; distro lint now reports 0 issues |
| approach | `## Design documents` missed 4 decision rows added on 2026-12-24 on pages already in the table | `yang-config-design.md`, `core-design.md`, and `environment.md` received 4 new rows from concurrent specs | `./le spec design check` during closure | Added all 4 `agrees` rows in closure commit |
| approach | `features/self-update.md` `Doc review` stayed at `2026-12-03` after `26f675b652` edited `docs/guide/self-update.md` | Editing a feature's `Docs` page owes a renewed `Doc review` | Closure review | Renewed `Doc review` to `2026-12-24` in closure commit |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Validate active config against staged release before rename/restart | Done | `internal/component/config/system/selfupdate_archive.go` `stageVersionDirectory`, `defaultValidateStagedConfig` | Runs right after `defaultVerifyStagedBinary` and before `os.Rename` |
| Add `--local` flag to `ze config validate` | Done | `internal/component/config/cli/cmd_validate.go` `cmdValidate`, `internal/component/config/cli/validate_route.go` `judgeConfigWithLocal` | Also registered in `register_inspection_flags.go` |
| Print pre-restart validation guidance on manual `ze install release` | Done | `internal/core/installlayout/launcher.sh` `handle_install_release` | Prints `ZE_VERSION=$ze_new ze config validate --local <config-file>` |
| Document bastion pre-validation with `--testboot` for gokrazy | Done | `docs/architecture/appliance/ota-push.md` | Notes immutable appliances run `--local` on bastion before push |
| Keep post-release `migration.Evolution` compatible | Done | `internal/component/config/cli/validate_route.go` `judgeConfigWithLocal` | Reuses standard `runValidationWithContext` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestStageVersionDirectoryClearsWarningOnPass` | Renames `stagingDir` to `<zeHome>/<release>`, clears warning |
| AC-2 | Done | `TestStageVersionDirectoryBlocksIncompatibleConfig`, `TestDoctorUpdateConfigIncompatibleRegistered`, `test/plugin/self-update-config-incompatible.ci` | Removes `stagingDir`, records `failed-config-incompatible`, raises `doctor-update-config-incompatible` |
| AC-3 | Done | `TestDefaultValidateStagedConfigStoredStdin` | Pipes bytes to `-`, sets `cmd.Dir`, strips `ZE_VERSION` |
| AC-4 | Done | `TestDefaultValidateStagedConfigForwardsPlugins` | Forwards `--plugin` flags and explicit file path |
| AC-5 | Done | `TestValidateLocalSkipsDaemonAsk`, `test/plugin/self-update-config-incompatible.ci` | `--local` bypasses `askDaemonValidation` |
| AC-6 | Done | `TestStagedConfigValidationRedactsSecrets` | Redacts URLs, quoted secrets, keyword values, password hashes, PEMs, bounds length |
| AC-7 | Done | `TestLauncherPrintsPreRestartValidate` | Checks header and exact `ZE_VERSION=26.49.41 ze config validate --local <config-file>` |
| AC-8 | Done | `TestStageVersionDirectoryClearsWarningOnPass` | Pre-raises warning, confirms cleared on passing validation |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestStageVersionDirectoryBlocksIncompatibleConfig` | Done | `internal/component/config/system/selfupdate_validate_test.go` | PASS (`ze_core ze_distro`, `9d3cd0a199`) |
| `TestStageVersionDirectoryClearsWarningOnPass` | Done | `internal/component/config/system/selfupdate_validate_test.go` | PASS (`ze_core ze_distro`, `9d3cd0a199`) |
| `TestDefaultValidateStagedConfigStoredStdin` | Done | `internal/component/config/system/selfupdate_validate_test.go` | PASS (`ze_core ze_distro`, `9d3cd0a199`) |
| `TestDefaultValidateStagedConfigForwardsPlugins` | Done | `internal/component/config/system/selfupdate_validate_test.go` | PASS (`ze_core ze_distro`, `9d3cd0a199`) |
| `TestDefaultValidateStagedConfigTimeout` | Done | `internal/component/config/system/selfupdate_validate_test.go` | PASS (`ze_core ze_distro`, `9d3cd0a199`) |
| `TestStagedConfigValidationRedactsSecrets` | Done | `internal/component/config/system/selfupdate_validate_test.go` | PASS (`ze_core ze_distro`, `9d3cd0a199`) |
| `TestAttemptStageAndManualApplyRecordConfigIncompatible` | Done | `internal/component/config/system/selfupdate_validate_test.go` | PASS (`ze_core ze_distro`, `9d3cd0a199`) |
| `TestDoctorUpdateConfigIncompatibleRegistered` | Done | `internal/component/config/system/selfupdate_validate_test.go` | PASS (`ze_core ze_distro`, `9d3cd0a199`) |
| `TestValidateLocalSkipsDaemonAsk` | Done | `internal/component/config/cli/validate_local_test.go` | PASS |
| `TestStartBackendPassesConfigAuthority` | Done | `cmd/ze/hub/main_system_update_test.go` | PASS (`claude`, `5fa7777631`) |
| `TestLauncherPrintsPreRestartValidate` | Done | `internal/core/installlayout/launcher_release_test.go` | PASS (`claude`, `5fa7777631`) |
| `test/plugin/self-update-config-incompatible.ci` | Done | `test/plugin/self-update-config-incompatible.ci` | PASS 1/1 (4.1s) and 80/80 `stress-repro` (Mac) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/config/system/` | Done | `backend.go`, `backend_ze_distro.go`, `register_doctor_codes.go`, `selfupdate.go`, `selfupdate_archive.go`, tests |
| `internal/component/config/cli/` | Done | `cmd_validate.go`, `register_inspection_flags.go`, `validate_route.go`, `validate_local_test.go` |
| `cmd/ze/hub/` | Done | `main.go`, `main_system.go`, `main_system_update_test.go` |
| `internal/core/installlayout/` | Done | `launcher.sh`, `launcher_release_test.go` |
| `internal/test/fixture/selfupdate_signed.go` | Done | Added `config-incompatible` scenario mode |
| `test/plugin/self-update-config-incompatible.ci` | Done | Promoted in `ca00a92acb` |
| Docs & feature declaration | Done | Updated in `26f675b652`, `ca00a92acb`, and closure commit |

### Audit Summary
- **Total items:** 25 requirements/ACs/tests/file groups
- **Done:** 25
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (3 minor plan refinements noted under Deviations from Plan)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Refuse breaking release before publishing or restarting | Functional test + unit tests | `test/plugin/self-update-config-incompatible.ci` PASS 1/1 (4.1s) and 80/80 under `stress-repro` (Mac); `TestStageVersionDirectoryBlocksIncompatibleConfig` and `TestAttemptStageAndManualApplyRecordConfigIncompatible` PASS (`claude`, `ze_core ze_distro` at `9d3cd0a199`) |
| Allow compatible release and clear prior refusal warning | Unit test | `TestStageVersionDirectoryClearsWarningOnPass` PASS (`claude`, `ze_core ze_distro` at `9d3cd0a199`) |
| Skip SSH daemon forwarding with `ze config validate --local` | Unit test + functional test | `TestValidateLocalSkipsDaemonAsk` asserts `recorder.calls == 0`, `result.Queried == ["acme"]`, and `requireNotStarted`; `self-update-config-incompatible.ci` rejects `missing --local` |
| Validate stored configs read-only with no store write lock and forward `--plugin` flags | Unit tests | `TestDefaultValidateStagedConfigStoredStdin`, `TestDefaultValidateStagedConfigForwardsPlugins`, `TestStartBackendPassesConfigAuthority` PASS |
| Print pre-restart validation line on manual `ze install release` | Unit test | `TestLauncherPrintsPreRestartValidate` PASS (`claude`, `5fa7777631`) |
| Document bastion pre-validation for gokrazy appliances | Doc update | `docs/architecture/appliance/ota-push.md` updated in `26f675b652` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — all in-scope items of Task and AC-1..AC-8 are implemented and verified | N/A | N/A (boot-time rescue for unvalidated/manual upgrades is owned by `plan/release/fixes/spec-start-from-an-accepted-configuration.md`) |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/pre-upgrade-config-validation-b3c570af-5a51-419f-96f8-f53c7d670455.md` (98 files, verdict=clean) |
| `./le spec review check` | PASS (re-pinned after recording artifact path) |
| Rounds | 2 (Spec 2 Run 1: independent closure review; Spec 1 Run 1 + Run 2 `638b2345-2f36-4d57-88fc-7ab71cbebb59` covering all 8 `Spec-work: pre-upgrade-config-validation` commits including `f077c1e2a6`) |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents, style pass (`ze-go-style.md`), spec completeness (`/ze-review-spec`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| spec-1 | ISSUE | 4 decision rows added on 2026-12-24 on `yang-config-design.md`, `core-design.md`, and `environment.md` were missing from `## Design documents` | `plan/release/fixes/spec-pre-upgrade-config-validation.md` | Added all 4 `agrees` rows; independent `ze-design-judge` (`e425c2f4-1114-4926-aa0e-e63109c76edb`) approved digest `3fc2aa8abee4` |
| doc-1 | ISSUE | `features/self-update.md` `Doc review` remained `2026-12-03` after `26f675b652` edited `docs/guide/self-update.md` | `features/self-update.md`, `Doc review` row | Renewed `Doc review` to `2026-12-24` in closure edit |
| gate-1 | BLOCKER | `./le spec design check` reported digest mismatch (`a6b8a2cb69bc` -> `3fc2aa8abee4`) | `plan/release/fixes/spec-pre-upgrade-config-validation.md`, `## Design documents` | Cleared by independent `ze-design-judge` (`e425c2f4-1114-4926-aa0e-e63109c76edb`); `./le spec design check` exits 0 (`ready to present`) |
| gate-2 | BLOCKER | `SpecWorkPopulation` spans all 8 commits carrying `Spec-work: pre-upgrade-config-validation` (`288ae261ab`, `5fa7777631`, `724ea8a29a`, `26f675b652`, `ca00a92acb`, `9d3cd0a199`, `286f51434e`, `f077c1e2a6`), with foreign uncommitted edits on shared files | `git log --grep='Spec-work: pre-upgrade-config-validation'` | Cleared by independent CLEAN reviews across all 8 commits (Spec 2 Run 1 + Spec 1 Run 1 + Spec 1 Run 2 `638b2345-2f36-4d57-88fc-7ab71cbebb59`), `./le spec review record` pinning clean/owned files via `file` and foreign-dirty files via `blob`/`mode` from `HEAD`, and `./le rfc check` on `claude` (0 issues in Spec 1 or Spec 2; `RFC7950-8.3.3-2` is unrelated `validator.go::sectionErrors`) |

### Notes (non-blocking)
- `code-1` (NOTE): `defaultValidateStagedConfig` uses `exec.CommandContext` without `cmd.WaitDelay` (matching `defaultVerifyStagedBinary` and spec R-2); a hung grandchild holding inherited stdout/stderr could delay return past 15s.
- `code-2` (NOTE): `cmd/ze/hub/main_system.go` grew from 952 to 1023 lines (max 1000); `cmd_validate.go` (1164->1169), `selfupdate.go` (1194->1223), and `selfupdate_signed.go` (1355->1538) were already over 1000 lines before `26f675b652`. Left unsplit at closure (`main_system.go` and `cmd_validate.go` also carry foreign edits in the shared checkout).
- `doc-2` (NOTE): `docs/architecture/appliance/self-update.md` `Design decisions` row 1 cites retired `plan/release/delivery/spec-release-build.md` (pre-existing).
- `doc-3` (NOTE): `docs/functional-tests.md` has a pre-existing stale anchor `KernelSuite.argv`; unrelated to this spec.
- `wiki-1` (NOTE): wiki page `self-update` (`website/data/wiki.json`) lags until the next wiki sync (no `../wiki` checkout present).

### Style pass (`docs/contributing/ze-go-style.md`)
- Ran on all Go files in `26f675b652` and `9d3cd0a199`: no peer-reachable `panic()` (the single `panic` in `setUpdateConfigAuthority` is an unreachable internal enum default, matching `BUG:`), loops and validation timeout (`15s`) and summary length (`512` bytes) are bounded, names state concepts cleanly, no duplicated value or unstated lifecycle pair, `defaultValidateStagedConfig` and `judgeConfigWithLocal` return narrow types (`error` and `*validationResult`).

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `cmd/ze/hub/main_system_update_test.go` | Yes | `ls -la`: 4584 bytes |
| `internal/component/config/cli/validate_local_test.go` | Yes | `ls -la`: 1372 bytes |
| `internal/component/config/system/selfupdate_validate_test.go` | Yes | `ls -la`: 16924 bytes |
| `internal/core/installlayout/launcher_release_test.go` | Yes | `ls -la`: 14196 bytes |
| `internal/test/fixture/selfupdate_signed.go` | Yes | `ls -la`: 54506 bytes |
| `test/plugin/self-update-config-incompatible.ci` | Yes | `ls -la`: 1209 bytes |
| `website/changes/fragments/pre-upgrade-config-validation.md` | Yes | Created in closure edit |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Pass publishes release and clears warning | `internal/component/config/system/selfupdate_archive.go` `defaultValidateStagedConfig` calls `report.ClearWarning`; `TestStageVersionDirectoryClearsWarningOnPass` PASS (`9d3cd0a199`) |
| AC-2 | Refusal deletes staging, records `failed-config-incompatible`, raises `doctor-update-config-incompatible` | `selfupdate_archive.go` `configIncompatibleError`, `selfupdate.go` `attemptStage`/`manualApply`; `TestStageVersionDirectoryBlocksIncompatibleConfig` and `test/plugin/self-update-config-incompatible.ci` PASS |
| AC-3 | Stored config piped read-only via stdin `-` with `ZE_VERSION` stripped and `cmd.Dir` set | `cmd/ze/hub/main_system.go` `setUpdateConfigAuthority` uses `ReadAuthorityConfig`; `TestDefaultValidateStagedConfigStoredStdin` PASS (`9d3cd0a199`) |
| AC-4 | Forwards `--plugin` flags and explicit file path | `selfupdate_archive.go` `defaultValidateStagedConfig`; `TestDefaultValidateStagedConfigForwardsPlugins` PASS (`9d3cd0a199`) |
| AC-5 | `--local` bypasses SSH daemon ask | `internal/component/config/cli/validate_route.go` `judgeConfigWithLocal`; `TestValidateLocalSkipsDaemonAsk` PASS |
| AC-6 | Redacts credentials and bounds summary length | `selfupdate_archive.go` `summarizeConfigRefusal`; `TestStagedConfigValidationRedactsSecrets` PASS (`9d3cd0a199`) |
| AC-7 | `launcher.sh` prints pre-restart validation line | `internal/core/installlayout/launcher.sh` `handle_install_release`; `TestLauncherPrintsPreRestartValidate` PASS (`5fa7777631`) |
| AC-8 | Passing retry clears prior warning | `TestStageVersionDirectoryClearsWarningOnPass` pre-raises warning and verifies removal (`9d3cd0a199`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `selfUpdater.stageVersionDirectory` -> `defaultValidateStagedConfig` -> `failed-config-incompatible` + `doctor-update-config-incompatible` | `test/plugin/self-update-config-incompatible.ci` | Yes: invokes `le test fixture plugin/self-update-scenario config-incompatible`, asserts `OK: self-update config-incompatible`, `failed-config-incompatible`, and `doctor-update-config-incompatible` (PASS 1/1 and 80/80 `stress-repro`) |
| `ze config validate --local` -> `judgeConfigWithLocal` bypasses `askDaemonValidation` | `test/plugin/self-update-config-incompatible.ci` + `validate_local_test.go` | Yes: fixture rejects any invocation missing `--local`; `TestValidateLocalSkipsDaemonAsk` asserts `recorder.calls == 0` |
| `cmd/ze/hub` `startBackend` -> `system.BackendOptions` | `test/plugin/self-update-config-incompatible.ci` + `main_system_update_test.go` | Yes: live daemon receives config authority and invokes staged binary; `TestStartBackendPassesConfigAuthority` PASS |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestDefaultValidateStagedConfigStoredStdin` (`9d3cd0a199`) and `self-update-config-incompatible.ci` (80/80 `stress-repro`) verify read-only stdin validation without store write-lock contention |
| A-2 | confirmed | `TestValidateLocalSkipsDaemonAsk` asserts `recorder.calls == 0`, `result.Queried == ["acme"]`, and `requireNotStarted` |
| A-3 | confirmed | `TestStagedConfigValidationRedactsSecrets` confirms URL userinfo, quoted secrets, keyword values, password hashes, and PEM keys are replaced with `redact.Placeholder` and bounded to 512 bytes |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `features/self-update.md` | Updated in `26f675b652`, `ca00a92acb`, and `Doc review` renewed to `2026-12-24` | Yes |
| `docs/architecture/appliance/self-update.md` | Updated in `26f675b652`; anchors point to `selfupdate.go`, `selfupdate_archive.go`, `register_doctor_codes.go`, `validate_route.go` | Yes |
| `docs/architecture/appliance/ota-push.md` | Updated in `26f675b652`; anchors point to `validate_route.go` and `backend_gokrazy.go` | Yes |
| `docs/architecture/config/system-update.md` | Updated in `26f675b652`; anchors point to `backend.go`, `register_doctor_codes.go`, `main_system.go` | Yes |
| `docs/guide/self-update.md`, `docs/guide/operations.md`, `docs/guide/configuration.md` | Updated in `26f675b652` with source anchors | Yes |
| `website/compare/nos.md`, `website/compare/bgp.md` | Read lines 350-420 and 370-410; remain accurate; listed under `checked` in news fragment | Yes |
| `docs/comparison.md` | `git grep -n 'self-update\|firmware apply' docs/comparison.md` returned 0 hits | Yes |
| `./le doc index check` | 0 issues in Spec 2 files (1 pre-existing unrelated anchor `KernelSuite.argv` in `docs/functional-tests.md`) | Yes |
| `./le spec design check` | All 4 newly added 2026-12-24 decision rows added as `agrees` | Yes |
| `./le repo check` | 0 issues in Spec 2 files (41 unrelated issues in other packages) | Yes |
