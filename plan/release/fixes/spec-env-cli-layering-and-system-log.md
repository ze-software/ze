# Spec: env-cli-layering-and-system-log

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Ze's environment/CLI/config precedence is inverted from operator expectation, flags are hand-wired per setting, normal settings have to move into `environment { ... }` to gain env overrides, unknown `ze.*` variables fail silently, and logging sits under `environment { log { ... } }` with internal subsystem names (`bgp.reactor.*`, `hub.*`), a broken `default "stdout"` destination, no multi-host syslog, no pending-syslog memory buffer, and ExaBGP log-topic compatibility that Ze does not want. Configuration shapes and subsystem names can change cleanly without conversion shims only before the first release |
| RFC gaps | - |
| Depends | `spec-outbound-source-address-explicit` (for the `source-address` type and shared dialer/helper; this spec supersedes its temporary `ze.log.source-address` `env > config` / no-CLI-flag departure). `plan/release/fixes/spec-names-never-through-resolv-conf.md` depends on this spec for `system { log { syslog { host ... } } }`, the bounded pending-syslog buffer, and DNS resolution of syslog hostnames through Ze's own DNS client |
| Phase | 5/5 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Today Ze's environment, command-line, and configuration layering has five gaps
that mislead operators and block `plan/release/fixes/spec-names-never-through-resolv-conf.md`:

1. **Precedence and CLI flags.** Registered environment settings give OS env
   priority over CLI options in most paths (`ApplyEnvConfig`, `ApplyLogConfig`,
   `ze.log.*`), flags are hand-wired one by one in `cmd/ze/ze_core_dispatch.go`,
   and there is no default config file selector (`ze.config.file` /
   `--config-file`) beside `ze.config.dir`.
2. **Config-path overrides and boot-time validation.** A normal config leaf
   cannot be overridden from the environment unless someone moves it under
   `environment { ... }` and adds an entry to `envPlumbingTable`. Nothing scans
   all `ze.*` / `ZE_*` variables at startup to warn about unrecognized,
   invalid, non-overridable, or overlapping keys (such as dotted and underscore
   spellings set together, or canonical and alias keys set together).
3. **Logging placement and structure.** Logging lives under
   `environment { log { ... } }` with `ze:allow-unknown-fields` on both `log`
   and `log/syslog` (so typos are silently accepted as subsystem names), a
   broken `default "stdout"` on `environment/log/destination`, a single syslog
   destination, no configurable pending-syslog memory buffer for early boot or
   collector outages, and a flat `backend` leaf that mixes unrelated output
   settings.
4. **Subsystem naming and catalog.** Operator-facing logger names expose
   internal implementation words (`bgp.reactor`, `bgp.reactor.session`,
   `bgp.reactor.peer`, `bgp.reactor.cache`, `bgp.reactor.forward`, `hub.*`),
   split DNS/resolution and update loggers across inconsistent roots, diverge
   between in-process plugins (`CanonicalSubsystemName`, hyphens to dots) and
   external/registered plugin loggers (`PluginLogger(reg.Name, level)`, raw
   hyphens), and rely on a stale 26-entry hardcoded `subsystemDescriptions` map
   in `internal/core/slogutil`.
5. **ExaBGP log compatibility.** `internal/exabgp/topics` and log-topic/log-env
   handling in `internal/exabgp/migration/env.go` still carry ExaBGP logging
   compatibility mapping that Thomas dropped.

This spec puts all eight 2026-12-24 rulings into one coherent design:

| # | Ruling record | Owner direction |
|---|---------------|-----------------|
| 1 | `plan/records/ruling-cli-dns-from-local-config.md` | CLI DNS reads local Ze configuration (`system { name-server ...; }`), never host DNS (runtime wiring stays in `spec-names-never-through-resolv-conf.md`) |
| 2 | `plan/records/ruling-env-cli-config-precedence.md` | Automatic matching CLI option for every registered env setting (precedence row superseded by #4) |
| 3 | `plan/records/ruling-env-config-path-override.md` | Normal settings stay in their own config blocks; `ze.<config-path>` overrides them (dot or underscore, dot > underscore); `environment { ... }` holds only env-only/daemon-bootstrap settings; boot-time scan warns on invalid/unrecognized `ze.*` / `ZE_*` keys |
| 4 | `plan/records/ruling-cli-over-env-precedence-and-overlap-logging.md` | Supersedes #2's precedence: `CLI > env > config > default`; `WARN` on overlapping env keys for the same setting (dot still wins over underscore); `INFO` (never `WARN`) on normal cross-layer overrides |
| 5 | `plan/records/ruling-cli-standard-ze-conf-and-config-file-env.md` | Local CLI DNS uses standard `ze.conf`; env-only default config file selector (`ze.config.file`) beside `ze.config.dir` with automatic `--config-file`, no leaf in the config file |
| 6 | `plan/records/ruling-syslog-memory-buffer-flush.md` | Bounded, configurable in-memory buffer accessible via CLI while syslog is offline (early boot before DNS or outage), flushing on online and rotating under memory pressure; setting lives outside `environment { ... }` |
| 7 | `plan/records/ruling-system-log-block-and-subsystem-names.md` | Logging moves to `system { log { ... } }` with output-type sub-blocks (`stderr`, `stdout`, `kmsg`, `syslog`), `subsystem`, and `buffer`; drop internal words like `reactor` (`bgp.reactor.session` -> `bgp.session`) |
| 8 | `plan/records/ruling-syslog-multiple-hosts-no-exabgp-log-compat.md` | Multiple syslog hosts under `system { log { syslog { ... } } }`, each with its own destination and `source-address`; drop ExaBGP compatibility for logging and log-subsystem naming |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform boundaries, process boundary for plugins, compile-out gates, and registration invariants
  -> Constraint: external plugins cross a process boundary; subsystem naming and env propagation via `env.ShellSafe` must match for internal and forked plugins alike
- [ ] `docs/architecture/module-tiers.md` - tier dependency rules for `internal/core`, `internal/component`, `internal/plugins`, and `cmd/ze`
  -> Constraint: `internal/core/env` and `internal/core/slogutil` cannot import `internal/component/config`; schema-aware `ze.<config-path>` resolution and boot-time validation connect above them via registration or calls from `internal/component/config` and `cmd/ze`
- [ ] `docs/architecture/config/environment.md` - env registry, dot-over-underscore precedence, `InvalidValues`, `ShellSafe`, and all 2026-12-24 decision rows
  -> Decision: `CLI > env > config > default`, automatic CLI options, `ze.<config-path>` overrides, overlap `WARN` vs cross-layer `INFO`, `ze.config.file`, `system { log { ... } }`, multi-host syslog, bounded buffer, no ExaBGP log compat
- [ ] `docs/architecture/config/environment-block.md` - current `environment { ... }` container and `log` plumbing
  -> Constraint: `environment { log { ... } }` moves to `system { log { ... } }`; `environment { ... }` retains only truly env-only / daemon-bootstrap settings
- [ ] `docs/architecture/config/yang-config-design.md` - YANG modeling rules, reusable groupings, `source-address`, and Option A decision rows
  -> Constraint: `source-address` on syslog hosts uses `<ip | auto>` (`zt:source-address`); Option A (`listener` / `source-listener`) applies only to `service dns-resolver`, `environment mcp`, and `l2tp auth radius`
- [ ] `docs/architecture/config/syntax.md` - grouped multi-entry list syntax, `ze:allow-unknown-fields`, and unknown-key suggestions
  -> Constraint: replacing `ze:allow-unknown-fields` with keyed `subsystem` lists gives both compact syntax (`bgp info;`) and typo refusal via `suggest.Command`
- [ ] `docs/architecture/cli/command-namespacing.md` - command grammar vs pipe operator vs process `--flag` register
  -> Constraint: automatic GNU `--<kebab>` options belong strictly to the process-option register on `cmd/ze`, never to YANG nodes or daemon command RPCs
- [ ] `docs/architecture/hub-architecture.md` - daemon startup sequence, config load, and `PublishEnvironment`
  -> Constraint: boot-time `ze.*` / `ZE_*` scan runs once the full schema and subsystem catalog are linked, before services dial or accept traffic
- [ ] `docs/architecture/plugin/plugin-system.md` - in-process vs forked plugin execution and logger configuration
  -> Constraint: one plugin always logs under one dot-separated subsystem name whether internal or forked
- [ ] `docs/architecture/api/process-protocol.md` - forked plugin startup and `ZE_LOG_*` / `ShellSafe` environment passing
  -> Constraint: `env.ShellSafe` carries canonical `ZE_*` spellings across `/bin/sh -c` for both registered keys and `ze.<config-path>` overrides
- [ ] `docs/architecture/diagnostics/production-diagnostics.md` - severity-split `LogRing` and `show log recent`
  -> Constraint: extend the existing `LogRing` rather than adding a parallel ring buffer
- [ ] `docs/architecture/diagnostics/crash-capture.md` - early stderr redirect and `crashlog` reading `ze.log.destination`
  -> Constraint: `crashlog` runs before config load, so it reads bootstrap `ze.log.destination` and `ze.log.source-address`
- [ ] `docs/architecture/resolve.md` - local config DNS ruling and `system name-server`
  -> Constraint: standard `ze.conf` holds `system { name-server ...; }`; DNS lookups for syslog hostnames wait for `spec-names-never-through-resolv-conf.md`
- [ ] `docs/architecture/exabgp-bridge.md` - ExaBGP compatibility boundary
  -> Constraint: keep `exabgp.api.ack` and `exabgp.api.version`, remove ExaBGP log-topic/log-env compatibility
- [ ] `docs/architecture/core-design.md` - Ze always starts, modular registration, section 19 import rules
  -> Constraint: a single unreachable syslog host never stops `ze start`; records buffer and rotate cleanly
- [ ] `docs/architecture/system-architecture.md` - unified `cmd/ze` binary dispatch

### Sibling Specs
- [ ] `spec-outbound-source-address-explicit` - provides `zt:source-address` (`<ip | auto>`), `zt:listener-source-address` (Option A on three listener services only), and `ze.log.source-address`
  -> Decision: this spec supersedes the sibling's temporary departure keeping `ze.log.source-address` at `env > config` with no CLI flag
- [ ] `plan/release/fixes/spec-names-never-through-resolv-conf.md` - depends on this spec
  -> Constraint: wires DNS resolution of syslog hostnames (in `system log syslog host` and `ze.log.destination`) through Ze's own DNS client once available, never via `/etc/resolv.conf`

**Key insights:**
- `internal/component/hub/yang/ze-hub-conf.yang` carries the only two uses of `ze:allow-unknown-fields` in the entire repository (`log` and `log/syslog`). Replacing both with keyed `subsystem` lists eliminates `ze:allow-unknown-fields` from logging completely.
- `internal/exabgp/topics` has only one importer in the entire repository: `internal/exabgp/migration/env.go`.
- `internal/core/env/env.go` already captures `StartupEnviron()` at package init before any `Get()` clears `Secret` keys from `/proc/<pid>/environ`, so the boot-time `ze.*` / `ZE_*` scanner should inspect `env.StartupEnviron()` directly.
- `internal/core/slogutil/slogutil.go` registers subsystem names lazily inside `Logger()` and `LazyLogger()`. A lazy logger that has not fired yet is invisible to a boot-time `ze.*` / `ZE_*` scanner, so the subsystem catalog must be populated at `init()` time.
- `internal/component/plugin/inprocess.go` passes `CanonicalSubsystemName(name)` (hyphens to dots) to `ConfigureEngineLogger`, whereas plugin `register.go` files call `slogutil.PluginLogger(reg.Name, level)` with raw hyphenated names (`bgp-gr`, `rsvp-te`, `bgp-filter-community`). That produces two spellings for one plugin.
- `internal/core/slogutil/syslog.go` currently supports local syslog, Unix socket paths starting with `/`, and a single UDP `host:port` destination; `ze-hub-conf.yang` still carries `default "stdout"` on `destination`, which is not a valid syslog address.
- `ze.log.source-address` does not yet exist in the code (`spec-outbound-source-address-explicit.md` is at Phase 1/8).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/core/env/env.go` - captures `StartupEnviron()` at package init; case-insensitive, separator-agnostic lookup (`normalize` folds `.`, `_`, `-` to `_`); `effectiveValues` gives dotted spellings precedence over non-dotted ones; `ShellSafe` converts `ze.*` to `ZE_*`; `Set` removes conflicting OS spellings; `Unset` removes all spellings of a key and its aliases; no CLI layer above env; no overlap tracking; no raw-environ `ze.*` scanner
- [ ] `internal/core/env/registry.go` - `EnvEntry` holds `Key`, `Type`, `Default`, `Description`, `Private`, `Secret`, `Aliases`, `Deprecated`; `MustRegister` populates `registered`, `aliases`, `prefixes`, and `spellings`; no CLI flag metadata
- [ ] `internal/core/env/invalid.go` - `InvalidValues()` records unparsable typed reads, out-of-range values, and unread registered entries failing `Type` parsing; ignores unregistered `ze.*` / `ZE_*` keys and overlapping spellings
- [ ] `internal/core/paths/paths.go` - registers `ze.config.dir` and `ze.data.dir`; no `ze.config.file`
- [ ] `internal/core/resolve/resolve.go` - `StoreDir` reads `ze.config.dir`; `DefaultConfig` reads `meta/instance/name` from the store and falls back to `ze.conf`; no `ze.config.file` override
- [ ] `internal/core/envcatalog/catalog.go` - merges `env.Entries()` with `slogutil.Subsystems()` for `ze env` listing and completion; does not include overridable YANG config paths or CLI flag names
- [ ] `internal/core/diagnostic/codes_plugin_infra.go` - defines `CodeDoctorEnvInvalidValue` (`doctor-env-invalid-value`)
- [ ] `internal/component/doctor/checks_env_values.go` - `env-values` runtime doctor check turns `env.InvalidValues()` into `doctor-env-invalid-value` warnings
- [ ] `internal/component/config/environment.go` - registers hub, BGP, web, MCP, API, gNMI, looking-glass, gokrazy, reactor, chaos, forward-pool, and RS env vars
- [ ] `internal/component/config/apply_env.go` - `envPlumbingTable` maps `environment/<section>/<option>` leaves to `ze.*` keys; `ApplyEnvConfig` skips any leaf when `env.Get(key)` is non-empty (`env > config`, logs only at `Debug`)
- [ ] `internal/component/config/environment_extract.go` - `ExtractEnvironment` extracts `environment` leaves and one nested level using `extractSections` (`constants.go`)
- [ ] `internal/component/config/constants.go` - `extractSections` includes `"lo" + "g"`
- [ ] `internal/component/config/loader.go` - `PublishEnvironment` calls `slogutil.ApplyLogConfig` and `ApplyEnvConfig` after validation
- [ ] `internal/component/config/register_syslog_zone.go` - registers `InterfaceUse` on `environment/log/destination`
- [ ] `internal/component/config/claims/allowlist.json` - lists `environment/log` as hub-owned
- [ ] `internal/component/config/env/env.go` - registers prefix `ze.bgp.<section>.<option>` as a private helper wrapper
- [ ] `internal/component/config/log_backend_yang_test.go` - pins `environment/log/backend` and `environment/log/syslog/facility` enums to `slogutil.BackendNames()` and `slogutil.FacilityNames()`
- [ ] `internal/component/config/rfc7950_schema_defaults_test.go` - asserts `environment/log/level` default `"INFO"` and `environment/log/destination` default `"stdout"`
- [ ] `internal/component/config/cli/config_environment.go` - `ze config validate --limit environment` reports `env.InvalidValues()`
- [ ] `internal/component/config/system/yang/ze-system-conf.yang` - defines `container system` with `host`, `domain`, `name-server`, `dns-source`, `dns`, `peeringdb`, `rir`, `tuning`, `crash-dump`, `console`, `conntrack`, `update-check`, `commit-revisions`, `archive`; no `log` container
- [ ] `internal/component/config/system/system.go` - extracts `SystemConfig` without logging settings
- [ ] `internal/component/hub/yang/ze-hub-conf.yang` - defines `environment/log` with `level` (default `"INFO"`), `backend`, `destination` (default `"stdout"`), `syslog` (`facility` + `ze:allow-unknown-fields`), `relay`, `color`, and top-level `ze:allow-unknown-fields`
- [ ] `internal/core/slogutil/slogutil.go` - registers `ze.log`, `ze.log.<subsystem>`, `ze.log.backend`, `ze.log.destination`, `ze.log.relay`; holds hardcoded 26-entry `subsystemDescriptions` map; `ApplyLogConfig` maps `environment/log` keys at `env > config` with no `INFO` override log; `PluginLogger` uses raw `subsystem` arg without hyphen-to-dot normalization
- [ ] `internal/core/slogutil/syslog.go` - registers `ze.log.syslog.facility` and `ze.log.syslog.<subsystem>`; dials a single local, Unix-socket, or UDP address using Go's `log/syslog` with no `source-address` and falls back to stderr on dial failure
- [ ] `internal/core/slogutil/color.go` - registers `ze.log.color`; `NO_COLOR` and `TERM=dumb` override `ze.log.color` and TTY detection
- [ ] `internal/core/slogutil/ring.go` - severity-split `LogRing` (`defaultLogRingCapacity = 512`, `defaultFaultRingCapacity = 256`), no byte-memory cap, no pending-syslog cursor or flush
- [ ] `internal/core/crashlog/crashlog.go`, `internal/core/crashlog/stderr.go`, `internal/core/crashlog/seed.go` - `crashlog.go` reads `ze.log.destination` before config loads and `seed.go` (`InitSeed`) reads `ze.log.destination` (passing `""` for source address into `redirectStderr`); dials Go's `log/syslog` with no `source-address`
- [ ] `internal/component/plugin/inprocess.go` - `CanonicalSubsystemName` replaces `-` with `.` for internal plugins only
- [ ] `internal/component/plugin/cli/cli.go` - external plugin `--log-level` defaults to `"disabled"`, passed into `slogutil.PluginLogger(reg.Name, level)`
- [ ] `internal/plugins/log/yang/ze-log-cmd.yang`, `internal/plugins/log/cmd/handlers.go` - defines `show log levels`, `show log recent`, and `request log level`; example references `bgp.reactor`
- [ ] `internal/exabgp/topics/topics.go` - maps 12 ExaBGP boolean log topics onto Ze subsystem strings (`bgp.reactor`, `bgp.wire`, `plugin.bgp-rib`, etc.); sole importer is `internal/exabgp/migration/env.go`
- [ ] `internal/exabgp/migration/env.go` - converts ExaBGP `log.*` topic booleans, `log.level`, and `log.destination` into `environment { log { ... } }`
- [ ] `internal/component/cli/completer.go` - comment on `backendRoots` notes `environment/log/backend` as a closed enum distinct from open component backends
- [ ] `cmd/ze/dispatch.go`, `cmd/ze/ze_core_dispatch.go`, `cmd/ze/ze_core_start.go` - `zeParseGlobalFlags` hand-wires 17 flags (`-f`, `--server`, `--name`, `--token`, `--connect-timeout`, `-d`/`--debug`, `--plugin`, `--pprof`, `--chaos-seed`, `--chaos-rate`, `--mcp`, `--mcp-token`, `--web`, `--insecure-web`, `--web-only`, `--color`, `--no-color`); does not derive flags from `env.AllEntries()`; `--mcp-token` (`ze_core_start.go`, `flagStartMCPToken`; `ze_core_dispatch.go`, `zeParseGlobalFlags`) duplicates `ze.mcp.secret` under the banned `token` spelling; `ze.managed.token` (`ze_core_dispatch.go`, `MustRegister`) is registered without `Secret: true`
- [ ] `cmd/ze/hub/main.go` - calls `zeconfig.PublishEnvironment(loadResult.Tree)` after validation and before starting services; no boot-time `ze.*` / `ZE_*` unknown/overlap scan

**Behavior to preserve:**
- Case-insensitive, separator-agnostic lookup in `internal/core/env` (dots, underscores, and hyphens fold to one key; dotted spelling wins over non-dotted spelling when both occur).
- `env.ShellSafe` converting `ze.*` keys to uppercase `ZE_*` shell identifiers for forked plugins launched through `/bin/sh -c`.
- `env.Secret` clearing from OS environment on first `Get()` and withholding values from `InvalidValues()`, doctor rows, and logs.
- `NO_COLOR` and `TERM=dumb` overriding `color` settings on terminal outputs (`stderr`, `stdout`).
- Severity-split `LogRing` guarantee: high-volume `debug` and `info` bursts cannot evict `warn` and `error` fault entries prematurely.
- `show log recent` pipe operators (`| limit level`, `| limit component`, `| limit plugin`, `| limit operation`, `| first`).
- `exabgp.api.ack` and `exabgp.api.version` compatibility in the ExaBGP bridge and migration (only ExaBGP *logging* compatibility is dropped).
- `ze start` always starting when a remote syslog host is unreachable or unresolved at boot.
- `zt:source-address` (`<ip | auto>`) on outbound-only services; Option A (`listener` / `source-listener`) remains restricted to `service dns-resolver`, `environment mcp`, and `l2tp auth radius`.
- Existing `ze.config.dir` resolution relative to the binary layout when unset, and `meta/instance/name` config file resolution when `ze.config.file` is unset.

**Behavior to change:**
- **Precedence:** every setting with an env var follows `CLI > env > config > default` (reversing today's `env > config` / `env > CLI` gaps).
- **Automatic CLI flags:** every registered env setting automatically exposes a GNU `--<kebab>` process option derived from its `EnvEntry`, parsed in `cmd/ze` without hand-wiring per setting.
- **Config-path env overrides:** any scalar leaf or list entry with sub-leaves in its own config block can be overridden via `ze.<config-path>` (dot or underscore, dot > underscore). `environment { ... }` stops receiving normal config leaves.
- **Default config file selector:** `ze.config.file` (with automatic `--config-file`) selects the default config file beside `ze.config.dir`, with no leaf inside the config file itself.
- **Boot-time env scan & logging:** startup scans `env.StartupEnviron()` for all `ze.*` / `ZE_*` variables; `WARN` + `ze doctor` finding for invalid, unrecognized, non-overridable, or overlapping keys (dot still wins over underscore); `INFO` (never `WARN`) for normal cross-layer overrides (`CLI` over `env`/`config`, `env` over `config`).
- **Logging config move:** `environment { log { ... } }` is deleted and replaced by `system { log { ... } }` with `level`, `relay`, keyed `subsystem`, configurable `buffer`, and output-type sub-blocks (`stderr`, `stdout`, `kmsg`, `syslog`), dropping `ze:allow-unknown-fields` and `default "stdout"` on destination.
- **Multi-host syslog + bounded buffer:** `system { log { syslog { ... } } }` supports multiple `host` entries (each with `address`/`hostname`, optional `port`, mandatory `source-address <ip | auto>`, optional `facility`), optional `local` and `socket` entries (no `source-address`), and buffers records in a bounded, CLI-accessible in-memory buffer while offline, flushing when online and rotating under memory pressure.
- **`ze.log.source-address` integration:** integrates `ze.log.source-address` beside `ze.log.destination` under the new `CLI > env > config > default` precedence and automatic CLI flags (`--log-source-address`, `--log-destination`), superseding the temporary departure in `spec-outbound-source-address-explicit.md`.
- **Clean subsystem names & self-registering catalog:** drop `reactor` from `bgp.reactor*` (`bgp`, `bgp.session`, `bgp.peer`, `bgp.cache`, `bgp.forward`), collapse `hub.<feature>` into `<feature>` and `daemon`, consolidate DNS/resolution and update roots, unify in-process and external plugin logger names to dot-separated canonical form, and replace the hardcoded 26-entry `subsystemDescriptions` map with a self-registering `init()` catalog.
- **Drop ExaBGP logging compatibility:** delete `internal/exabgp/topics` and remove ExaBGP log-topic/log-env compatibility handling in `internal/exabgp/migration`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Centralized env registry and lookup | `internal/core/env/env.go`, `internal/core/env/registry.go` (`MustRegister`, `Get`, `StartupEnviron`, `Unset`, `effectiveValues`, `ShellSafe`) | Captures `StartupEnviron()` before secret clearing; normalizes `.`, `_`, `-` to `_`; dotted wins over non-dotted; rewrites `ze.*` to `ZE_*` for shells | Extends: adds a CLI-override layer (`SetCLI` / `CLI > env > config > default`), records overlapping inherited spellings from `StartupEnviron()` and cross-layer overrides, adds raw-environ `ze.*` / `ZE_*` scanner, and carries optional `CLIAliases` metadata for existing short flags |
| Invalid env tracking and doctor check | `internal/core/env/invalid.go` (`InvalidValues`), `internal/component/doctor/checks_env_values.go` (`envValuesCheck`) | Reports unparsable and out-of-range registered env keys as `doctor-env-invalid-value` | Extends: surfaces unrecognized, non-overridable, and overlapping `ze.*` / `ZE_*` findings alongside invalid values in `ze doctor` and `ze config validate --limit environment` |
| Binary/config path resolution | `internal/core/paths/paths.go` (`ze.config.dir`, `DefaultConfigDir`), `internal/core/resolve/resolve.go` (`StoreDir`, `DefaultConfig`) | Resolves config directory via `ze.config.dir` or binary layout, and config filename via `meta/instance/name` or `ze.conf` | Extends: registers `ze.config.file` in `paths` and honors it (after explicit `-f` / positional file, before `meta/instance/name` and `ze.conf`) in `resolve.DefaultConfig` |
| Env completion catalog | `internal/core/envcatalog/catalog.go` (`VisibleEntries`, `LookupLogSubsystem`) | Merges `env.Entries()` and `slogutil.Subsystems()` | Extends: reads the self-registering subsystem catalog and includes YANG-derived `ze.<config-path>` keys and derived `--<kebab>` option names |
| Environment plumbing table | `internal/component/config/apply_env.go` (`envPlumbingTable`, `ApplyEnvConfig`) | Maps `environment/<section>/<option>` leaves to `ze.*` keys at `env > config` | Replaces for config-path overrides and logging: logging moves to `system/log` extractor, and general config leaves resolve via schema-driven `ze.<config-path>` lookup rather than adding rows to `envPlumbingTable` (`envPlumbingTable` remains only for truly env-only bootstrap settings still living under `environment { ... }`) |
| `ze:allow-unknown-fields` parser extension | `internal/component/hub/yang/ze-hub-conf.yang` (`log`, `log/syslog`) | Accepts arbitrary undeclared keys inside `log` and `log/syslog`, silently accepting typos | Replaces: keyed `subsystem` lists validated and completed from the self-registering subsystem catalog replace both uses (no logging node uses `ze:allow-unknown-fields`) |
| Severity-split log ring | `internal/core/slogutil/ring.go` (`LogRing`, `GlobalLogRing`) | Fixed-count 512 general / 256 fault circular buffer backing `show log recent` | Extends: adds configurable `max-entries` and `max-memory` bounds, oldest-first rotation under memory pressure (non-fault before fault), dropped-record counters, and per-syslog-host pending cursor / flush-on-online |
| Single-target syslog handler | `internal/core/slogutil/syslog.go` (`newSyslogHandler`, `severityHandler`) | Dials one local, Unix socket, or UDP address using `log/syslog` with no `source-address` and falls back to stderr | Replaces: multi-sink syslog dispatcher supporting `local`, `socket`, and multiple `host` entries with per-host `source-address <ip | auto>`, optional per-host `facility`, and buffered replay via `LogRing` |
| Crashlog stderr relay | `internal/core/crashlog/crashlog.go`, `internal/core/crashlog/stderr.go` | Reads `ze.log.destination` before config loads and dials `log/syslog` with no `source-address` | Extends: reads `ze.log.source-address` alongside `ze.log.destination` under `CLI > env > default` and drops silent OS-chosen source on remote syslog |
| Hardcoded subsystem description map | `internal/core/slogutil/slogutil.go` (`subsystemDescriptions`, `registerSubsystem`) | 26-entry static map plus lazy runtime registration inside `Logger()` / `LazyLogger()` | Replaces: self-registering `init()` catalog (`slogutil.RegisterSubsystem`) that every logger, plugin, `show log levels`, completer, validator, and boot scanner read |
| In-process vs external plugin logger naming | `internal/component/plugin/inprocess.go` (`CanonicalSubsystemName`), `internal/core/slogutil/slogutil.go` (`PluginLogger`) | Internal plugins convert hyphens to dots; `PluginLogger` keeps raw hyphenated `reg.Name` | Replaces: canonical dot-separated normalization inside one shared helper used by both internal runners and `PluginLogger` |
| Hand-wired global flag parser | `cmd/ze/ze_core_dispatch.go` (`zeParseGlobalFlags`) | Switches over 17 hardcoded flags | Extends/Replaces per-env flag cases: generic GNU `--<kebab>` derivation walks `env.AllEntries()` and binds values into `env`'s CLI layer before env/config read; retains non-env command options (`-f`, `--plugin`, `--web-only`, `--version`/`-V`, `--help`/`-h`, `-d`/`--debug`) |
| `InterfaceUse` syslog zone check | `internal/component/config/register_syslog_zone.go` | Checks `environment/log/destination` for named-instance link-local zone | Extends: checks every `system/log/syslog/host` entry (and `ze.log.destination` if configured) |
| ExaBGP log-topic mapping | `internal/exabgp/topics/topics.go`, `internal/exabgp/migration/env.go` | Maps ExaBGP `log.*` topics, `log.level`, and `log.destination` into `environment { log { ... } }` | Replaces/Deletes: removes `internal/exabgp/topics` and ExaBGP log-topic/log-env compatibility handling in `migration/env.go` |
| `source-address` shared grouping and dialer | `internal/component/config/yang/coreyang/ze-types.yang` (`source-address`), `spec-outbound-source-address-explicit.md` | Mandatory `<ip | auto>` grouping and parsed source value | Uses unchanged on `system/log/syslog/host`; does not apply Option A (`listener` / `source-listener`) to syslog |
| Config `ze:validate` + `CompleteFn` + `suggest.Command` | `internal/component/config/retired.go`, `internal/core/suggest/suggest.go` | Validates values and offers closest valid key | Uses unchanged for `system/log/subsystem` and `system/log/syslog/subsystem` plus boot-time unknown `ze.*` suggestions |
| `le doc wiring` log-subsystem check | `internal/le/doc/wiring/checks.go` | Checks `.ci` tests setting `ze.log.<subsystem>` against registered loggers | Extends: reads renamed subsystem catalog so `.ci` drift is caught |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| docs/architecture/config/environment.md | Design decisions | config | "Whenever a setting has an environment variable, precedence is strictly: (1) environment variable, (2) command-line option, (3) configuration (then default, if any). Every registered environment setting automatically exposes a matching command-line option derived from its name rather than wiring flags one by one. In Thomas's words (voice-transcribed, 2026-12-24; "common lag" for "command-line", "he should" for "it should"): "Having a common lag argument to override it is a good idea. It should be first environment, second command line, third configuration. Make a rule of that layering of how a user can change settings when it's an environment. All environments should probably lead to an automatic command line option matching it automatically. Yes, he should and make a rule of it so that it's always the case when we have one."" | departs | Superseded by the third 2026-12-24 row (`ruling-cli-over-env-precedence-and-overlap-logging.md`): this design uses `CLI > env > config > default` (section 1, AC-1) while keeping automatic matching GNU `--<kebab>` CLI options for every registered environment setting (AC-2) |
| docs/architecture/config/environment.md | Design decisions | config | "Configuration settings remain in their own configuration blocks rather than being placed under" | agrees | Normal settings stay in their own config blocks (`system { log { ... } }`, `system { dns { ... } }`), `ze.<config-path>` overrides accept dot and underscore with dot winning (section 2, AC-3, AC-4, AC-5), and startup scans `env.StartupEnviron()` warning on invalid, unrecognized, and non-overridable keys (section 4, AC-7) |
| docs/architecture/config/environment.md | Design decisions | config | "The precedence order in the first 2026-12-24 row above is superseded: precedence is strictly (1)" | agrees | Section 1 enforces `CLI > env > config > default` with auto-derived GNU `--<kebab>` options; section 4 logs `WARN` + `doctor-env-key-overlap` on overlapping env keys (dot still beats underscore) and `INFO` only on normal cross-layer overrides (AC-1, AC-3, AC-4) |
| docs/architecture/config/environment.md | Design decisions | config | "An environment-only bootstrap variable (with its automatic matching command-line option under" | agrees | Section 3 registers `ze.config.file` beside `ze.config.dir` with automatic `--config-file` under `CLI > env` precedence and no leaf inside the config file (AC-6) |
| docs/architecture/config/environment.md | Design decisions | config | "Syslog accepts hostnames as well as addresses (resolving them through Ze's own DNS client once" | agrees | Section 5 keeps hostnames valid on `system log syslog host` (DNS wiring deferred to `spec-names-never-through-resolv-conf.md`, zero new `/etc/resolv.conf` reads), extends `LogRing` with configurable `max-entries` / `max-memory` outside `environment { ... }`, exposes pending entries via `show log recent \| limit state pending`, flushes on online, and rotates under memory pressure (AC-11) |
| docs/architecture/config/environment.md | Design decisions | config | "Logging configuration lives under `system { log { ... } }` (outside `environment { ... }`), organized by" | agrees | Section 5 moves logging to `system { log { ... } }` with `stderr`, `stdout`, `kmsg`, `syslog`, keyed `subsystem`, and `buffer`; section 7 drops `reactor` from `bgp.reactor*` (`bgp`, `bgp.session`, `bgp.peer`, `bgp.cache`, `bgp.forward`) and collapses `hub.*` (AC-9, AC-10, AC-12). Note: Row 7 (`ruling-syslog-multiple-hosts-no-exabgp-log-compat.md`) supersedes this row's ExaBGP-migration parenthetical, so ExaBGP log compatibility is dropped rather than mapped (section 8, AC-14) |
| docs/architecture/config/environment.md | Design decisions | config | "`system { log { syslog { ... } } }` supports multiple syslog hosts (each with its own address or" | agrees | Section 5 supports multiple `syslog host` entries each with its own address/hostname and `source-address <ip \| auto>`; section 8 deletes `internal/exabgp/topics` and drops ExaBGP log-topic/log-env compatibility (AC-9, AC-14) |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed" | agrees | Changing `ze-system-conf.yang` and `ze-hub-conf.yang` updates the YANG source hash so stale caches are never reused |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and" | agrees | No generated YANG cache is hand-edited or committed; builds regenerate from updated `.yang` sources |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays or" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD into BFD's" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD clients on the BGP" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "A session editor (SSH, attached console) offers adoption when it opens: it lists the other sessions of" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The adoption offer is by identity (account and origin). It does not check whether the earlier session's" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Adopting requires the `config set` permission, the one typing the same changes needs; a user whose" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Only the sessions of the same user and the same origin are offered for adoption or can be adopted. In" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The config editor's session verbs are verb first: `show sessions` lists the editing sessions that hold" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The allow and deny source lists of a service are checked by the service itself, on the connection or" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists, and the firewall" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes. Every config leaf" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "One keyword, `none`, may stand alone in any address list and means nobody: `allow-from [ none ]` admits" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The row above that begins "One keyword, `none`" is superseded where it refuses a blocking rule naming a" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "An address group names each source of its members by the form of its entries: `cidr [ ... ]` holds" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "A list may name a defined empty group alongside other members. With" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The longest matching prefix wins across service `allow-from` and `deny-from`. A host allow overrides a" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Equal-length matches on both service lists deny access. This applies to literals and expanded groups" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "A management access change that would lock out the committing session requires a confirmed commit with" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Protect the entire `policy` root against data-plane pruning at startup. Refuse startup if that pruning" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "An address group `url` accepts HTTP and HTTPS without a scheme warning. HTTPS verifies the certificate" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Use the group-level `invert yes` modifier for the complement of membership. The default is ordinary" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`. Refuse inversion on an empty" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic`" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }`" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Add `external` as a 6th mutually exclusive firewall-augmented membership source (" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or" | agrees | `system log syslog host` reuses `zt:source-address` and shared level/facility typedefs via YANG import instead of redefining them |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules, and `key-chain` for IS-IS and OSPF" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Every service that contacts a configured server states the source address of its packets: an IP address" | agrees | Every `system log syslog host` entry requires mandatory `source-address` (`<ip \| auto>`); `ze.log.source-address` accepts `<ip \| auto>` only (AC-8, AC-9) |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "The source address of the row above is set on each server, not once for the service, and it is required" | agrees | `source-address` lives on each `syslog host` entry (not once on `syslog`), and is absent on `local` and `socket` (AC-9) |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Ze has no built-in server. It contacts no outside service, a DNS or whois server for example, that the" | agrees | No default remote syslog host is built in; Ze contacts only explicitly configured collectors |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "An IPsec peer that Ze connects to follows the source address rule of a server: its `local-address` is an" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "Completion lists the well-known public DNS servers (Google, Cloudflare and others) and the known whois" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/yang-config-design.md | Design decisions | config | "On a service that binds its own listeners (`service dns-resolver`, `environment mcp`" | agrees | Syslog is outbound-only and keeps `<ip \| auto>`; Option A (`listener` / `source-listener`) remains restricted to `service dns-resolver`, `environment mcp`, and `l2tp auth radius` (AC-8) |
| docs/architecture/hub-architecture.md | Design decisions | hub | "Start interfaces first, then configured SSH independently of BGP, then routing protocols in routing" | agrees | Startup service order is unchanged; boot-time env scan runs after schema load and before services start |
| docs/architecture/hub-architecture.md | Design decisions | hub | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/hub-architecture.md | Design decisions | hub | "Start configured SSH without waiting for VPP firewall programming. Enforce service access rules from the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/hub-architecture.md | Design decisions | hub | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/hub-architecture.md | Design decisions | hub | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/hub-architecture.md | Design decisions | hub | "Order BGP in the routing configuration apply sequence by `rib distance ebgp` (default 20) when any eBGP" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/plugin/plugin-system.md | Design decisions | plugin | "With no daemon running, a command that parses a config starts each declared external program in query" | agrees | External plugin query-mode validation is unchanged; plugin logger naming normalizes hyphens to dots in both modes (AC-13) |
| docs/architecture/exabgp-bridge.md | Design decisions | exabgp | "A peer with `rib from disable` answers a route refresh the way ExaBGP does: Ze re-sends the routes the" | agrees | Route-refresh behavior is unchanged; only ExaBGP logging compatibility is dropped (AC-14) |
| docs/architecture/exabgp-bridge.md | Design decisions | exabgp | "Use the 5.0 format for API 4 neighbor inspection." | agrees | API 4 neighbor inspection format is unchanged; `exabgp.api.ack` and `exabgp.api.version` stay preserved |
| docs/architecture/exabgp-bridge.md | Design decisions | exabgp | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the" | agrees | ExaBGP wrapper endpoint design is unchanged; `internal/exabgp/topics` and log-env mapping are deleted (AC-14) |
| docs/architecture/exabgp-bridge.md | Design decisions | exabgp | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP" | agrees | Bus-level route handling for migrated scripts is unchanged |
| docs/architecture/exabgp-bridge.md | Design decisions | exabgp | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | Wrapper UPDATE wire format is unchanged |
| docs/architecture/le-tooling.md | Design decisions | le | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/le-tooling.md | Design decisions | le | "Use the feature catalogue for discovery, a primary operator guide for instructions and the feature" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/le-tooling.md | Design decisions | le | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles. Use the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/le-tooling.md | Design decisions | le | "For Codex CLI, use the in-process adapter and verified reads. Keep one check chain with zero duplicated" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/web-interface.md | Design decisions | web | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/web-interface.md | Design decisions | web | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/web-interface.md | Design decisions | web | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/web-interface.md | Design decisions | web | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/web-interface.md | Design decisions | web | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/web-interface.md | Design decisions | web | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret` on" | agrees | `--mcp-token` (`cmd/ze/ze_core_start.go`, `flagStartMCPToken`; `cmd/ze/ze_core_dispatch.go`, `zeParseGlobalFlags`) is removed outright and replaced by auto-derived `--mcp-secret` matching `ze.mcp.secret`, never kept as a `CLIAliases` alias (section 1, Choice `C-1`). The other 7 short aliases in `C-1` are not `auth-mode=secret` surfaces (`--token` is `ze.managed.token`, the managed-mode hub client auth token) |
| docs/architecture/web-interface.md | Design decisions | web | "The looking glass is a public service that needs neither TLS nor authentication. In `open` mode it" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/web-interface.md | Design decisions | web | "The RFC 8522 API follows the same rule as the rest of the looking glass: in `open` mode it answers on" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a" | agrees | An unreachable syslog host, unknown `ze.*` var, or overlapping env var never stops `ze start`; logs buffer and warnings go to `WARN` and `ze doctor` (AC-7, AC-11) |
| docs/architecture/core-design.md | Design decisions | core | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which" | agrees | Essential-service startup behavior is unchanged; syslog failure never blocks startup |
| docs/architecture/core-design.md | Design decisions | core | "Each plugin registers its own implied entry in `plugin { mandatory { } }`. The operator's explicit value" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`)" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "An accepted configuration commit retries every BGP neighbour whose effective definition requires" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model rather than" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Ze provides the built-in `admin` and `read-only` authorization profiles that" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/core-design.md | Design decisions | core | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused, and" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/testing/interop.md | Design decisions | interop | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/testing/interop.md | Design decisions | interop | "End the historical 4.2 api-flow comparison when the first route has been added back after its" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/testing/interop.md | Design decisions | interop | "Repair the scoped VPN helper startup race in spec #4. Thomas chose “Fix it within #4”." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe" | agrees | `show log recent` keeps the subject before pipes and adds `\| limit state pending` and `\| limit host <addr>` after the pipe (AC-11) |
| docs/architecture/api/commands.md | Design decisions | api | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it" | agrees | Pending-syslog filtering narrows `show log recent` rows via `\| limit` and never mutates state |
| docs/architecture/api/commands.md | Design decisions | api | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed. If Ze" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "`show bgp peer` and `show bgp family` are retired into `show bgp` (`\| limit peer <sel>`" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they change the machine's state" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "Each operational subject owns one rich, logically nested data tree. Its bare default prints what an" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "`\| status` and `\| summary` are standard pipe commands across subjects. Server-side indexed narrowing" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally. Ze uses horizontal columns" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze. Every operational answer uses" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "`peer` vs `address` field names across all five `show bgp` peer-row commands: Carry both fields with" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "Uniform route payload shape and pipe lookup: every BGP route row, `\| best` included, is one row (the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "Every command that has `\| limit` keys declares one default selector: one of its `\| limit` keys, or a" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "When the one word typed after a command names a view that command registers (one of its pipe operations" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "A word left over after a command's declared grammar, and after the view-word or default-selector" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "Every command declares, for each of its `\| limit` keys, the type of the key's value, and has its" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "Before the first release Ze owes no backward compatibility to its own earlier command spellings. A word" | agrees | Follows pre-release no-compat rule: `environment/log`, `ze.log.backend`, `bgp.reactor*`, and `internal/exabgp/topics` are replaced outright without shims |
| docs/architecture/api/commands.md | Design decisions | api | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "A configured object whose name is the word of a child command, below a command that selects that object" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "The one word typed after `show bgp rib` is an IP form and only an IP form, as on other routers, where" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "The BGP peers are their own subject, `show bgp peer`, singular as every command is: one word after it is" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "`show bgp peer` answers the peer rows themselves, a list, not the overview record, so pipes act on the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does (" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "A transition row of `show bgp peer \| history` names the configured peer in `name`, not `peer`, as the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase" | agrees | New JSON keys (`pending-count`, `dropped-count`, `state`, `host`) are lowercase kebab-case; auto-derived CLI flags are process options, not JSON keys |
| docs/architecture/api/commands.md | Design decisions | api | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "Thomas said (voice-transcribed) “we also want to be able to filter per the destination ip (ip)”. The" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001. `\| limit name as65001` and" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "On `show bgp peer`, `name` selects a configured name only. A remote address, list or address pattern" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/commands.md | Design decisions | api | "A named commit holds announcements through its own action" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/process-protocol.md | Design decisions | plugin/process | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is" | agrees | Engine event/profile contract is unchanged; forked plugins keep canonical dot-separated subsystem names via `env.ShellSafe` (AC-13) |
| docs/architecture/api/process-protocol.md | Design decisions | plugin/process | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/process-protocol.md | Design decisions | plugin/process | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped" | agrees | Optional-dependency failure handling is unchanged; boot env scan runs cleanly for all linked plugins |
| docs/architecture/api/process-protocol.md | Design decisions | plugin/process | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "When `\| implied` modifies an existing config line (such as inserting automatic members into a" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "Everything on the bus is a participant named by its configuration path. A participant registers the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "A `send > to` list written on a participant replaces the destinations its messages have by registration" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "What is written on the participant and what is written in the `bus` section compile into one filter per" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "One display shows every registered default beside what the operator wrote, the defaults a written list" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "REST, gRPC and gNMI give no access to a caller that did not log in, on loopback too, as MCP does not." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "An origin NLRI that carries an explicit `path-information` (Path Identifier 0 included) goes to a" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "The dissemination role graph is compiled once per input generation (the published node set, the central" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/api/architecture.md | Design decisions | api | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/syntax.md | Design decisions | config | "The short form at the edge of the tree is a screen display only. On a screen an operator reads (the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/syntax.md | Design decisions | config | "A list the printer groups into one multi-entry block prints its entry on the list's own line, on a" | agrees | Keyed `system log subsystem` and `system log syslog subsystem` lists render via grouped multi-entry block syntax (`bgp info; bgp.peer debug;`) (AC-9) |
| docs/architecture/config/syntax.md | Design decisions | config | "A validation hint whose line is the line that opens a context (`peer edge {`, for a missing mandatory" | agrees | Misspelled subsystem names fail validation with the line/key and closest match from `suggest.Command` (AC-10) |
| docs/architecture/config/syntax.md | Design decisions | config | "A deactivated list entry never shares its key with another entry of the same list. Every entry is" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/syntax.md | Design decisions | config | "`ze config edit -f` refuses a config name the folder's store holds as a stored config, before the editor" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/syntax.md | Design decisions | config | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone. The password of a" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/syntax.md | Design decisions | config | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/storage-backends.md | Design decisions | storage | "Configuration restore uses the active saved filter records in an existing backup. If a required record" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/storage-backends.md | Design decisions | storage | "During a live configuration restore, stage the selected configuration with its filter inputs. Hold" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/storage-backends.md | Design decisions | storage | "Keep the BGP graceful-restart marker beside the database: a private host-local record the storage owner" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/ike/ipsec-7-ikev2-engine.md | Design decisions | ike | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now, and a process of its own" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/cli/command-completion.md | Design decisions | cli | "A keyed `\| limit` key that declares a value check completes its value from that declaration: the check" | agrees | `system/log/subsystem` and `system/log/syslog/subsystem` complete registered subsystem names from `slogutil`'s catalog (AC-10) |
| docs/architecture/fleet-config.md | Design decisions | managed | "A reload that changes the certificate a serving hub's managed listener presents installs it on the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/fleet-config.md | Design decisions | managed | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”. An authorized" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/cli/command-namespacing.md | Design decisions | cli | "The token-position rule for operational commands stays unchanged. BGP family selection folds from" | agrees | Operational command token-position rules are unchanged; derived GNU `--<kebab>` flags are process options parsed before any verb |
| docs/architecture/cli/command-namespacing.md | Design decisions | cli | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and" | agrees | BGP EPE and link-state exporter config paths are untouched |
| docs/architecture/plugin/feature-gates.md | Design decisions | plugin | "`ze_exabgp` is a dependent gate of `ze_bgp`: the ExaBGP plugin and its `ze exabgp` dispatch root are" | agrees | `ze_exabgp` gating is unchanged; deleting `internal/exabgp/topics` removes an ungated leaf |
| docs/architecture/plugin/feature-gates.md | Design decisions | plugin | "Every shipped optional feature is default-on and compile-out-able: it lives in `feature-gates.txt` under" | agrees | No feature gate is changed or removed; subsystem catalog registers from linked `init()` registrations |
| docs/architecture/pki/tls-listeners.md | Design decisions | pki | "The looking glass may serve plain HTTP, because what it publishes is public, and one looking glass" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/pki/tls-listeners.md | Design decisions | pki | "The web and looking glass use the shared `listenerTLSMaterial` precedence. The approved Fleet reload" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/pki/tls-listeners.md | Design decisions | pki | "A certificate that cannot be presented never stops ze from starting. A web server whose certificate name" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/pki/tls-listeners.md | Design decisions | pki | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/route-selection.md | Design decisions | bgp | "The BGP RIB resolves next hops against directly connected networks without the operator writing a" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/fleet-alarms.md | Design decisions | managed | "For a declared device that has never connected, Thomas chose “After the configured offline grace period" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/mcp/overview.md | Design decisions | mcp | "MCP gives no access to a caller that did not log in. Thomas said (transcribed): "MCP without a login" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/address-group-owner.md | Design decisions | policy | "Replace `firewall domain-group` with an address group: a list fed by DNS names becomes a member source" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/address-group-owner.md | Design decisions | policy | "Move the bounded change log for sourced address groups from" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/rib/unified-locrib.md | Design decisions | rib | "Thomas said (voice-transcribed): "The RIB code the reactor code are based on the same commit compile and" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/aaa-tacacs.md | Design decisions | aaa | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it, with nothing to" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/provisioning/image-server.md | Design decisions | provisioning | "An enabled image server names the interfaces it listens on, one or several, and Ze refuses the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/system-update.md | Design decisions | update | "A Ze release is named YY.WW.DR: the two-digit ISO 8601 week-numbering year, the two-digit ISO week, the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/system-update.md | Design decisions | update | "R in YY.WW.DR is the build's number within its UTC day, and the day's nightlies (named nightly-YY.WW.DR)" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/features/dns-resolver.md | Design decisions | resolve | "Ze itself never reads or uses `resolv.conf` on any platform: it obtains DNS servers exclusively from" | agrees | No `/etc/resolv.conf` read is introduced; syslog hostname resolution through Ze's DNS client waits for `spec-names-never-through-resolv-conf.md` |
| docs/architecture/resolve.md | Design decisions | resolve | "Ze itself never reads or uses `resolv.conf` on any platform: it obtains DNS servers exclusively from" | agrees | This spec adds no `/etc/resolv.conf` reader; syslog hostname resolution waits for `spec-names-never-through-resolv-conf.md` |
| docs/architecture/resolve.md | Design decisions | resolve | "Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from the host's DNS" | agrees | CLI DNS configuration stays in local Ze config; runtime wiring remains in `spec-names-never-through-resolv-conf.md` |
| docs/architecture/resolve.md | Design decisions | resolve | "Local CLI DNS configuration lives in the standard `ze.conf` (using `system { name-server ...; }`), not" | agrees | Standard `ze.conf` holds `system { name-server ...; }`; `ze.config.file` selects the default config file beside `ze.config.dir` with no client-only DNS file (AC-6) |
| docs/architecture/appliance/self-update.md | Design decisions | appliance | "The automatic update is for Linux only. The appliance is immutable infrastructure. In Thomas's words" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/cli/plugin-modes.md | Design decisions | cli | "An install of Ze that is not a package lives under /usr/local, as the Filesystem Hierarchy Standard" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/cli/plugin-modes.md | Design decisions | cli | "The launcher runs the latest installed version, unless an environment variable set in the shell that" | agrees | Launcher version-selection env var is outside `ze.config.file` and unaffected |
| docs/architecture/cli/plugin-modes.md | Design decisions | cli | "The systemd unit that ze install systemd writes runs the launcher. In Thomas's words" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/cli/plugin-modes.md | Design decisions | cli | "Old versions are kept: installing a version removes no other. The ze script provides the uninstall, as" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/cli/plugin-modes.md | Design decisions | cli | "The version commands take the spelling the CLI grammar requires (ai/rules/cli.md), with no exception for" | agrees | Version command grammar is untouched; auto-derived `--<kebab>` options are process options only |
| docs/architecture/cli/plugin-modes.md | Design decisions | cli | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed, so" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/cli/plugin-modes.md | Design decisions | cli | "Ze does not require root to run. It runs as the ze user, provided the capabilities its programs need are" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/cli/plugin-modes.md | Design decisions | cli | "A first-release version directory holds ze alone: the VPP folder beside ze (/usr/lib/ze/<release>/vpp/" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/cli/plugin-modes.md | Design decisions | cli | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/plugin/rib-storage-design.md | Design decisions | rib | "The RIB owes no order between different prefixes it sends together: selected output to one destination" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | firewall | "Static policy groups hold values without per-entry expiry. This applies when policy groups replace" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | firewall | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | firewall | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | firewall | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/firewall/table-ownership-and-shutdown-flush.md | Design decisions | firewall | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads via" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/bgp/structural-forwarding.md | Design decisions | bgp | "Record the exact count, latest reason and time for each peer and route refusal class. Update these" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/meta/role.md | Design decisions | bgp | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge: the route is withheld, and an" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/features/interfaces.md | Design decisions | iface | "`ze init` claims every discovered device by default, including the ones another program owns." | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/features/interfaces.md | Design decisions | iface | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`. Anything else, an empty line" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/features/interfaces.md | Design decisions | iface | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/bgp/filter-irr.md | Design decisions | bgp | "A peer filtered by IRR does not start until its list is downloaded. On a listen range, where the AS" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/bgp/filter-irr.md | Design decisions | bgp | "Lists refresh at the configured interval. A refresh that fails keeps the stored list, and only raises a" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/update-building.md | Design decisions | bgp | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/update-building.md | Design decisions | bgp | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write that carries the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | bgp | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support. This supersedes the dampening" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | bgp | "Interface and neighbor change re-advertisement runs the first flip immediately, then coalesces bursts" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | bgp | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/bgp/interface-event-reactions.md | Design decisions | bgp | "A peer's link scope is published by the watch fan-out, the configuration reload and the establishment" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/guide/graceful-restart.md | Design decisions | bgp/gr | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/guide/graceful-restart.md | Design decisions | bgp/gr | "Preserve LLGR_STALE on every further advertisement of a route whose received COMMUNITIES carries it" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/guide/graceful-restart.md | Design decisions | bgp/gr | "Toward an IBGP neighbour without LLGR whose `send-community` suppresses standard communities, the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/fleet-interface.md | Design decisions | managed | "The proposed alarm defaults apply together. A missing relay grant stays visible while the device is" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/fleet-interface.md | Design decisions | managed | "Thomas chose the following rule for Resource high at reconnect. “End the old occurrence. Show a new" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/fleet-interface.md | Design decisions | managed | "When a critical alarm becomes visible again after its cause clears, show its toast to an authorized" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/fleet-interface.md | Design decisions | managed | "For Force complete on a staged rollout, Thomas chose “Leave unstarted devices on their prior" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/fleet-interface.md | Design decisions | managed | "Thomas chose “Add the device Alarms tab”. The post-release device page offers the same authorized alarm" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/fleet-interface.md | Design decisions | managed | "Do not build the fleet interface in ze by default; build it in zem (and zem-demo), keeping ze_fleet_ui" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/appliance/on-device-installer.md | Design decisions | appliance | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/appliance/on-device-installer.md | Design decisions | appliance | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`), so a" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/appliance/on-device-installer.md | Design decisions | appliance | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout: a boot partition, two" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/appliance/on-device-installer.md | Design decisions | appliance | "An installer never reformats the persistent partition without telling the operator first. When the" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/appliance/on-device-installer.md | Design decisions | appliance | "The partition table of an appliance disk is grown in an order that leaves the kernel a table to read" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/appliance/on-device-installer.md | Design decisions | appliance | "The appliance persistent partition (/perm) is formatted at image build on the build host (mkfs.ext4" | agrees | Not touched; outside env/CLI layering, `system log`, subsystem naming, and ExaBGP log compatibility |
| docs/architecture/config/environment-block.md | TL;DR | config | "Priority: **OS env > config block > YANG default**." | departs | Precedence flips to `CLI > env > config > default` (section 1), `environment/log` and `environment/log/syslog` are deleted and replaced by `system { log { ... } }` (section 5), and normal settings leave `environment { ... }` for `ze.<config-path>` overrides (section 2) |
| docs/guide/logging.md | Priority Order | config | "Most specific wins, environment beats config:" | departs | Config moves from `environment { log { ... } }` to `system { log { ... } }` with output sub-blocks and keyed `subsystem` lists, CLI overrides env (`CLI > env > config > default`), and `bgp.reactor*` / `hub.*` subsystem names are renamed (sections 1, 5, 7) |
| docs/architecture/cli/command-namespacing.md | Which register a token belongs to | cli | "Does it change how this process STARTS, before any command exists? Which config, daemon, credentials, plugins, listener or colors" | agrees | Every auto-derived GNU `--<kebab>` option is a Process option parsed before any command runs (section 1, AC-2); daemon RPCs and YANG schemas still carry zero `--flag` options. Note: the stale additive prose paragraph at lines 384-388 (saying only `--version`/`-V`/`--help`/`-h` exist) should be updated in Phase 5 alongside `ai/rules/cli.md` |
| ai/rules/cli.md | CLI Grammar: Keywords Before Values | cli | "`--version`/`-V` and `--help`/`-h` are the only global options." | departs | Process-option register automatically derives GNU `--<kebab>` options for every registered `env.EnvEntry` (section 1, AC-2); daemon commands and YANG schemas still carry zero `--flag` options |
| standards/rfc/short/rfc7950.md | Compliance Checklist | config | "[RFC7950-7.6.4-2] [MUST] The value of the "default" statement MUST be valid according to the type specified in the leaf's "type" statement." | agrees | Removing `default "stdout"` from `environment/log/destination` (moving logging to `system/log`) and aligning `system/log/level` default `warn` with runtime `DefaultLevel` keep every default valid for its leaf type and purpose |
| standards/rfc/short/rfc7950.md | Compliance Checklist | config | "[RFC7950-7.6.5-3] [MUST] Otherwise, the leaf MUST exist if the ancestor node exists in the data tree. (§7.6.5)" | agrees | `system/log/syslog/host` is a `list` ancestor (neither a non-presence container nor a `case`), so mandatory `source-address` must exist on every configured `syslog host` entry |
| docs/architecture/config/environment.md | Facts | config | "The syslog client of Go 1.27.5's standard library, `log/syslog`, takes no source address: `Dial` receives a network, a remote address, a priority and a tag, and the connection is opened with `net.Dial`, which lets the operating system choose the local address." | agrees | Multi-host remote syslog (section 5) and `ze.log.source-address` (section 6) cannot rely on Go's `log/syslog.Dial`; remote `host` entries bind through a `net.Dialer` carrying the explicit `source-address` (or `auto`) instead of letting `log/syslog.Dial` pick the source silently (AC-8, AC-9) |
| docs/architecture/config/environment.md | Facts | config | "Given an empty network, `log/syslog` of Go 1.27.5 never reaches a remote address: it does not use the address it was given. On Unix systems it tries a `unixgram` socket, then a `unix` one, each at `/dev/log`, `/var/run/syslog` and `/var/run/log` in that order, and keeps the first that opens. When none opens, `Dial` returns an error." | agrees | Section 5 separates `syslog/local` (local Unix socket probe, no `source-address`), `syslog/socket` (explicit socket path, no `source-address`), and `syslog/host` (explicit remote network + address + mandatory `source-address`), so an empty network is never passed for a remote collector (AC-9) |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
1. **Command-line argv** in `cmd/ze/ze_core_dispatch.go` (`zeParseGlobalFlags`): GNU `--<kebab>` options automatically derived from every `env.EnvEntry`, plus non-env CLI options (`-f`, `--plugin`, `--web-only`, `-d`/`--debug`, `--version`/`-V`, `--extended-version`, `--help`/`-h`).
2. **Inherited OS environment** (`env.StartupEnviron()`): registered keys (`ze.*`, `exabgp.api.*`), bootstrap keys (`ze.config.dir`, `ze.config.file`, `ze.log.destination`, `ze.log.source-address`), log shorthand keys (`ze.log`, `ze.log.relay`, `ze.log.<subsystem>`), and schema-driven config-path overrides (`ze.<config-path>`).
3. **Configuration file / store** (`ze.conf`, or the file selected by `-f` / `--config-file` / `ze.config.file` / `meta/instance/name`): `system { log { ... } }`, `system { name-server ...; }`, and every other YANG config block.
4. **Runtime commands** (`internal/plugins/log/cmd`): `show log levels`, `show log recent` (with optional pending-syslog filter), `request log level <subsystem> <level>`, `ze doctor`, and `ze config validate --limit environment`.

### Transformation Path
1. **Pre-config bootstrap (`dispatchMain` -> `zeSetup` -> `zeParseGlobalFlags`):**
   - Walk `env.AllEntries()` to build the GNU long-option table (plus `--no-<kebab>` for `TypeBool` and any declared `CLIAliases`).
   - Parse argv options before operands (stopping at `--` or first non-option operand, and rejecting dash-leading values). Record each supplied option in `env`'s CLI layer (highest precedence). Warn on stderr (without echoing the value) if a `Secret: true` key is passed via argv.
   - `crashlog.Init()` reads `ze.log.destination` and `ze.log.source-address` through `env.Get` (so CLI overrides env).
2. **Environment scan & overlap detection (`env.ScanInherited`):**
   - Inspect `env.StartupEnviron()` entries matching prefix `ze.` / `ZE_` (normalized prefix `ze_`) and any non-`ze.` registered keys (`exabgp.api.*`).
   - Group entries that normalize to the same canonical key (or share canonical + alias). When two or more distinct variable names set the same setting, record an overlap finding (`WARN` + doctor code) naming all spellings and which won (dot beats non-dot; canonical beats alias; last entry wins among ties).
   - Defer classifying non-registered `ze.*` keys until step 3 when the linked YANG schema and `slogutil` subsystem catalog are both available, so valid `ze.<config-path>` and `ze.log.<subsystem>` keys are not falsely flagged before schemas load.
3. **Config file selection (`internal/core/resolve`):**
   - Explicit `-f <file>` or `ze start <file>` wins over `--config-file`, which wins over `ze.config.file`, which wins over `meta/instance/name` in the store, which wins over `ze.conf`.
   - `ze.config.file` is env-only (with automatic `--config-file`) and has no leaf in the config file.
4. **Config load, `ze.<config-path>` overlay, and validation (`internal/component/config`):**
   - Parse and validate the config file against the full linked YANG schema (including `system { log { ... } }`).
   - Resolve every deferred `ze.*` / `ZE_*` key against: (a) registered `env.EnvEntry` keys/aliases, (b) `slogutil`'s self-registering subsystem catalog (for `ze.log.<subsystem>` and `ze.log.syslog.subsystem.<subsystem>`), and (c) the linked YANG config tree (`ze.<config-path>`).
   - For each valid `ze.<config-path>` key:
     - Scalar leaves (`string`, `bool`, integers, `duration`, `enum`) validate through the existing YANG leaf validator and overlay the parsed tree value (CLI > env > config > default).
     - Leaf-lists accept comma-separated elements validated per member.
     - Lists with sub-leaves (such as `system name-server` and `system log syslog host`) accept structured entry syntax parsed through the existing config entry parser (exact grammar proposed in **Design Details** below, with Choice `C-3` for Thomas), so IPv4, IPv6, dotted hostnames, and multiple entries remain shell-safe and unambiguous.
   - Any `ze.*` / `ZE_*` key matching none of (a)-(c), failing YANG type/range validation, or targeting a `config false` / non-overridable path records a structured finding emitted at `WARN` at boot and reported by `ze doctor` (with closest valid match via `suggest.Command` and exact fix command).
   - Whenever a higher layer replaces a value set in a lower layer (`CLI` over `env`, `CLI` over `config`, `env` over `config`), emit an `INFO` log line naming the setting and layers (omitting values for `Secret: true` keys), never a `WARN` and never a doctor finding.
5. **Logging activation (`system/log` -> `internal/core/slogutil`):**
   - Extract `system { log { ... } }` after `CLI > env > config > default` overlay.
   - Apply `level`, `relay`, `subsystem` levels, `buffer` bounds (`max-entries`, `max-memory`), and per-output-type configurations (`stderr`, `stdout`, `kmsg`, `syslog`).
   - Configure the singleton `LogRing` with the resolved bounds and attach one pending cursor per configured syslog host.
   - Start syslog writers for `local`, `socket`, and each `host`:
     - If a collector is immediately reachable (e.g. IP literal or local socket), flush buffered records in chronological order.
     - If unreachable or waiting on DNS (`spec-names-never-through-resolv-conf.md`), keep writing to `LogRing` and retry with bounded backoff; flush once online; if memory/entry limits fill while offline, rotate oldest non-fault entries first (then oldest fault entries) and increment the dropped counter exposed in `show log recent`.
   - Export effective env settings to forked plugins through `env.ShellSafe` so external plugins observe the same `CLI > env > config` values and canonical dot-separated subsystem name.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator argv -> `internal/core/env` | Generic GNU `--<kebab>` parser derived from `env.AllEntries()` writing into the CLI override layer | No |
| OS environment -> `internal/core/env` -> `internal/component/config` | `env.StartupEnviron()` scan + schema-driven `ze.<config-path>` resolver | No |
| `internal/component/config` -> `internal/core/slogutil` | Extracted `system/log` settings struct (no `environment/log` env-var round-trip for non-bootstrap settings) | No |
| Daemon -> forked plugin (`internal/component/plugin/process`) | `env.ShellSafe` carrying `ZE_*` spellings + canonical dot-separated subsystem name | No |
| CLI/API/MCP/REST/gRPC/SSH -> `internal/plugins/log/cmd` | Shared command registry (`show log levels`, `show log recent`, `request log level`) reading `slogutil` catalog and `LogRing` | No |
| Daemon -> `ze doctor` (`internal/component/doctor`) | Diagnostic codes for invalid, unrecognized, non-overridable, and overlapping `ze.*` / `ZE_*` env vars | No |

### Design Details (No Code)

#### 1. Precedence and Automatic GNU `--<kebab>` CLI Options

Effective value resolution for every setting that has an environment variable:

| Priority | Layer | Source | Log when overriding lower layer |
|----------|-------|--------|---------------------------------|
| 1 (highest) | CLI | `--<kebab>` (or `--no-<kebab>` / registered `CLIAliases`) | `INFO` (names setting, winning layer, overridden layer; redacts `Secret`) |
| 2 | Environment | OS `ze.<path>` / `ZE_<PATH>` (dot beats underscore; canonical beats alias) | `INFO` over config; `WARN` + doctor finding when two env keys overlap |
| 3 | Configuration | YANG leaf in its own block (e.g. `system { log { level ... } }`) | None (normal baseline) |
| 4 (lowest) | Default | YANG default or `EnvEntry.Default` | None |

Automatic flag name derivation rule (one shared function in `internal/core/env`):

| `EnvEntry.Key` | Derived GNU long option | Notes |
|----------------|-------------------------|-------|
| `ze.<a.b.c>` | `--<a-b-c>` | Strip leading `ze.`, lowercase, replace `.` and `_` with `-` |
| `ze.config.dir` | `--config-dir` | Existing key |
| `ze.config.file` | `--config-file` | New env-only default config file selector |
| `ze.log.destination` | `--log-destination` | Supersedes sibling spec's no-flag departure |
| `ze.log.source-address` | `--log-source-address` | Supersedes sibling spec's no-flag departure |
| `ze.flight-recorder` | `--flight-recorder` / `--no-flight-recorder` | `TypeBool` also accepts `--<kebab>=<bool>` |
| `exabgp.api.ack` | `--exabgp-api-ack` / `--no-exabgp-api-ack` | Non-`ze.` keys keep their prefix |
| `ze.log.<subsystem>` (pattern) | Derived dynamically from `slogutil.RegisteredSubsystems()` (see Choice `C-4`) | Prefix pattern entries with `<...>` cannot enumerate statically without the subsystem catalog |

Safety rules:
- `MustRegister` panics at startup if two entries derive the same `--<kebab>` flag name or collide with a reserved universal/dispatch flag (`--help`, `--version`, `--extended-version`, `--plugin`, `--web-only`, `--debug`, `--file`).
- `--mcp-token` (`cmd/ze/ze_core_start.go`, `flagStartMCPToken`; `cmd/ze/ze_core_dispatch.go`, `zeParseGlobalFlags`) is removed outright and replaced by auto-derived `--mcp-secret` (matching `ze.mcp.secret`); no alias accepts `--mcp-token` (`docs/architecture/web-interface.md` row 6).
- GNU syntax enforced: `--flag value`, `--flag=value`, no single-dash long flags (`-help` stays invalid cluster), dash-leading values refused, options before operands (stopping at `--` or first non-option operand).
- Passing a `Secret: true` option on argv prints a warning on stderr noting that command-line arguments are visible to other local users via process listings, recommends the env var or config instead, and never echoes the secret value.
- Precedence alignment with `ai/rules/cli.md`: these options are **process options** (parsed before any verb runs, controlling how `ze` starts). They never enter YANG schemas or reach daemon RPCs.

#### 2. `ze.<config-path>` Overrides (Scalars, Leaf-Lists, and Lists with Sub-Leaves)

Every writable (`config true`) YANG leaf stays in its own config block. An
operator overrides it from the environment by prepending `ze.` to its schema
path (dot or underscore separators accepted; dot wins over underscore).

| Config node kind | Example config | Environment override | Notes |
|------------------|----------------|----------------------|-------|
| Scalar leaf | `system { dns { timeout 10; } }` | `ze.system.dns.timeout=5` or `ZE_SYSTEM_DNS_TIMEOUT=5` | Validated by the YANG leaf validator; invalid value warns + doctor finding |
| Leaf-list | `system { ... }` | `ze.system.<leaf>=a,b,c` | Comma-separated members, each validated by the YANG leaf validator |
| Presence flag / empty | `system { conntrack { accounting; } }` | `ze.system.conntrack.accounting=true` | Boolean spelling removes/adds presence |
| List with sub-leaves (dotted/IPv6 keys) | `system { name-server 192.0.2.53 { source-address 192.0.2.1; } }` | `ze.system.name-server="192.0.2.53 source-address 192.0.2.1, 2001:db8::53 source-address auto"` | Comma-separated entry specs parsed through the existing config entry parser (no custom grammar); POSIX shell-safe via `ZE_SYSTEM_NAME_SERVER`; works immediately for `ze.system.log.syslog.host` and for `ze.system.name-server` once `spec-outbound-source-address-explicit.md` Phase 4 converts `leaf-list name-server` (`ze-system-conf.yang`) into a `list` with sub-leaves (see Choice `C-3`) |
| Keyed subsystem map | `system { log { subsystem { bgp.peer debug; } } }` | `ze.log.bgp.peer=debug` or `ze.system.log.subsystem.bgp.peer=debug` | Setting both triggers an overlap `WARN` naming both keys and which won |
| Non-overridable / `config false` | `show ...` or unknown path | `ze.system.bogus=1` | `WARN` at boot + doctor finding with closest valid key (`suggest.Command`) |

#### 3. Default Config File Selector (`ze.config.file`)

| Field | Value |
|-------|-------|
| Key | `ze.config.file` (registered in `internal/core/paths` beside `ze.config.dir`) |
| Type | `string` |
| Automatic CLI option | `--config-file` |
| YANG leaf | None (bootstrap value read before opening the config file) |
| Precedence | `-f` / positional `ze start <file>` -> `--config-file` -> `ze.config.file` -> store `meta/instance/name` -> `ze.conf` |
| Relative path | Resolved inside `DefaultConfigDir()` (from `--config-dir` / `ze.config.dir` / binary layout); absolute path used as written |

#### 4. Boot-Time `ze.*` / `ZE_*` Scan and Diagnostics

| Finding class | Severity / channel | Doctor code | Message content |
|---------------|--------------------|-------------|-----------------|
| Unparsable or out-of-range value | `WARN` + `ze doctor` + `ze config validate --limit environment` | `doctor-env-invalid-value` (existing) | Key, value (omitted if secret), expected type/range, value used, exact export fix |
| Unrecognized `ze.*` / `ZE_*` key (matches no `EnvEntry`, no subsystem, no YANG path) | `WARN` + `ze doctor` | `doctor-env-unknown-key` (new) | Key name, reason it has no effect, closest valid key (`suggest.Command`) if any, exact unset/replace fix |
| Non-overridable `ze.*` / `ZE_*` key (`config false`, container without value, or path requiring restart-less exclusion) | `WARN` + `ze doctor` | `doctor-env-non-overridable` (new) | Key name, why it cannot override a setting, exact alternative (config or command) |
| Overlapping env keys for the same setting (dot + underscore, canonical + alias, or `ze.log.<subsys>` + `ze.system.log.subsystem.<subsys>`) | `WARN` + `ze doctor` | `doctor-env-key-overlap` (new) | Both variable names, which one won and why (dot > underscore; canonical > alias), exact unset command for the shadowed key |
| Normal cross-layer override (`CLI > env`, `CLI > config`, `env > config`) | `INFO` log line only | None (not a fault) | Setting name, winning layer, overridden layer, winning value (omitted if secret) |

Note: `ze.log=warn` and `ze.log.bgp=debug` are parent and child specificity
levels, NOT overlaps, so they emit no warning.

#### 5. `system { log { ... } }` Schema (Replacing `environment { log { ... } }`)

`container log` is removed from `internal/component/hub/yang/ze-hub-conf.yang`
(deleting both `ze:allow-unknown-fields` directives) and declared under
`container system` in `internal/component/config/system/yang/ze-system-conf.yang`.

| Path under `system/log` | Kind | Type / Bounds | Default | Purpose |
|-------------------------|------|---------------|---------|---------|
| `level` | leaf | enum (`disabled`, `debug`, `info`, `warn`, `err`) | `warn` | Base log level for all subsystems (aligns YANG default with runtime `DefaultLevel`, fixing today's mismatch between YANG `"INFO"` and runtime `warn`) |
| `relay` | leaf | enum (`disabled`, `debug`, `info`, `warn`, `err`) | `warn` | Minimum level relayed from forked plugin stderr |
| `subsystem` | list (key `name`) | `name`: string validated + completed from `slogutil` catalog; `level`: level enum | empty | Per-subsystem level overrides; grouped multi-entry block prints `bgp info; bgp.peer debug;`; refuses typos with `suggest.Command` |
| `buffer/max-entries` | leaf | `uint32` (`64..1048576`) | `4096` | Total record cap for the in-memory log ring / pending-syslog buffer (split into general and fault sub-rings so info/debug bursts cannot evict faults) |
| `buffer/max-memory` | leaf | `uint64` (`65536..268435456`) | `8388608` | Total byte budget (8 MiB default) across buffered records; when exceeded while syslog is offline, rotates oldest non-fault records first, then oldest fault records |
| `stderr/enabled` | leaf | `boolean` | `true` | Emit logs to standard error |
| `stderr/color` | leaf | enum (`auto`, `true`, `false`) | `auto` | Color mode for stderr (`NO_COLOR` and `TERM=dumb` still override to off) |
| `stdout/enabled` | leaf | `boolean` | `false` | Emit logs to standard output |
| `stdout/color` | leaf | enum (`auto`, `true`, `false`) | `auto` | Color mode for stdout (`NO_COLOR` and `TERM=dumb` still override to off) |
| `kmsg/enabled` | leaf | `boolean` | `false` | Emit logs to `/dev/kmsg` on Linux (falls back to stderr with warning if unopenable) |
| `syslog/enabled` | leaf | `boolean` | `false` | Enable syslog output |
| `syslog/facility` | leaf | facility enum (`auth`..`local7`) | `daemon` | Default facility for all syslog outputs and subsystems |
| `syslog/subsystem` | list (key `name`) | `name`: validated + completed from `slogutil` catalog; `facility`: facility enum | empty | Per-subsystem facility overrides; grouped block prints `bgp local7;`; refuses typos |
| `syslog/local` | presence container | - | absent | Send to local syslog daemon (no `source-address`) |
| `syslog/socket` | list (key `path`) | absolute Unix socket path | empty | Send to one or more Unix socket paths (no `source-address`) |
| `syslog/host` | list (key `address`) | IP address or hostname | empty | Remote syslog collectors; multiple entries allowed |
| `syslog/host/port` | leaf | `zt:port` (`1..65535`) | `514` | Collector UDP port |
| `syslog/host/source-address` | leaf (`uses zt:source-address`) | `<ip | auto>`, mandatory | none | Explicit local source IP or `auto`; no Option A (`listener` / `source-listener`) |
| `syslog/host/facility` | leaf | facility enum | inherits `syslog/facility` | Optional per-host facility override |

Sample configuration (text, not code):

```text
system {
    log {
        level warn;
        relay warn;
        buffer {
            max-entries 4096;
            max-memory 8388608;
        }
        subsystem {
            bgp info;
            bgp.peer debug;
            daemon info;
        }
        stderr {
            enabled true;
            color auto;
        }
        stdout {
            enabled false;
            color auto;
        }
        kmsg {
            enabled false;
        }
        syslog {
            enabled true;
            facility daemon;
            subsystem {
                bgp local7;
            }
            socket "/dev/log";
            host 192.0.2.100 {
                port 514;
                source-address 192.0.2.1;
            }
            host log.example.net {
                port 514;
                source-address auto;
                facility local6;
            }
        }
    }
}
```

Pending-syslog buffer behavior:
- Extends `internal/core/slogutil/ring.go` (`LogRing`) rather than creating a second buffer.
- Tracks an approximate byte size per stored `LogEntry` (timestamp, level, component, message, immutable JSON attributes) and enforces both `max-entries` and `max-memory`.
- Maintains one monotonic sequence cursor per configured syslog destination (`local`, each `socket`, each `host`).
- While a host is offline (DNS unavailable, dial failure, write error), records accumulate in `LogRing` and are retried with bounded exponential backoff. When the host comes online, buffered records newer than its cursor flush in chronological order.
- Under memory pressure or entry cap while offline, oldest non-fault entries (`debug`, `info`) rotate out before oldest fault entries (`warn`, `error`), incrementing `dropped-count` per host whose cursor fell behind the evicted sequence.
- Accessible via `show log recent` with new `| limit state pending` and `| limit host <address-or-socket>` keys, returning `pending-count` and `dropped-count` summary fields alongside rows.
- DNS resolution of `syslog/host` hostnames (and `ze.log.destination` hostnames) is wired by `plan/release/fixes/spec-names-never-through-resolv-conf.md`, which depends on this spec. Until that spec wires Ze's DNS client into the syslog dialer, hostname collectors buffer in memory without calling `/etc/resolv.conf` directly in any new code added here.

#### 6. Integration of `ze.log.source-address`, `ze.log.destination`, and `ze.log.color`

- Both `ze.log.destination` (CLI `--log-destination`) and `ze.log.source-address` (CLI `--log-source-address`) remain registered env keys for early-boot `crashlog` (`crashlog.go` and `seed.go`, `InitSeed`, passing the resolved source address instead of `""` into `redirectStderr`) and single-destination bootstrap override.
- `ze.log.color` (`internal/core/slogutil/color.go`, `MustRegister`, auto-derived `--log-color` / `--no-log-color`, plus `--color` / `--no-color` alias under Choice `C-1`) remains registered as the process-level terminal-color override for both `system/log/stderr/color` and `system/log/stdout/color` under `CLI > env > config > default`; `NO_COLOR` and `TERM=dumb` still force color off on terminals.
- This spec **supersedes** the temporary departure in `spec-outbound-source-address-explicit`: both keys obey `CLI > env > config > default`, expose automatic GNU CLI flags, warn on overlapping env spellings, and log `INFO` on cross-layer overrides.
- `ze.log.source-address` accepts `<ip | auto>` only (never `listener` / `source-listener`). Option A remains restricted to `service dns-resolver`, `environment mcp`, and `l2tp auth radius`.
- Removing `default "stdout"` from `environment/log/destination` (along with removing `environment/log` itself) fixes the broken default where `"stdout"` was treated as a UDP syslog hostname.

#### 7. Clean Operator-Facing Subsystem Names and Self-Registering Catalog

Self-registering catalog in `internal/core/slogutil`:
- Replace the stale 26-entry `subsystemDescriptions` map with `slogutil.RegisterSubsystem(name, description)` called at `init()` (or from a package-level logger constructor called during `init()`, such as `LazyLoggerWithDesc(name, description)`).
- Every subsystem registers its name and one-line operator description before `main()` finishes `init()`.
- Consumers derived from this single catalog: `show log levels`, `request log level` validation and completion, `system log subsystem` and `system log syslog subsystem` YANG validation and completion, `envcatalog.VisibleEntries` / `LookupLogSubsystem`, boot-time unknown-`ze.log.*` scanner, and `./le doc wiring`.

Canonical subsystem renames:

| Old name(s) | New canonical name | Reason |
|-------------|-------------------|--------|
| `bgp.reactor` | `bgp` | Drop internal word `reactor` |
| `bgp.reactor.session` | `bgp.session` | Drop internal word `reactor` |
| `bgp.reactor.peer` | `bgp.peer` | Drop internal word `reactor` |
| `bgp.reactor.cache` | `bgp.cache` | Drop internal word `reactor` |
| `bgp.reactor.forward` | `bgp.forward` | Drop internal word `reactor` |
| `hub` | `daemon` | Rename daemon lifecycle root (`cmd/ze/hub/main.go`, `confirm_window.go`, `main_system.go`, `signal_announce.go`) |
| `hub.evolve` | `daemon.startup` | Startup schema evolution (`cmd/ze/hub/main.go`) |
| `hub.infra` | `daemon.startup` | Startup management/SSH infrastructure setup (`cmd/ze/hub/infra_setup.go`) |
| `hub.reload` | `daemon.reload` | Live config reload and restore diagnostics (`cmd/ze/hub/main_reload.go`, `register_restore_doctor.go`) |
| `hub.listener` | `daemon.reload` | Live listener migration/rollback (`cmd/ze/hub/listener_migrate.go`) |
| `hub.services` | `daemon.services` | Daemon service registry startup/shutdown (`cmd/ze/hub/service_registry.go`) |
| `hub.managed` | `daemon.managed` | Managed-mode hub client (`cmd/ze/hub/managed.go`, `managed_owner.go`, `internal/component/managed/client.go`) |
| `hub.managed-server` | `daemon.managed.server` | Managed-mode hub server (`cmd/ze/hub/managed_server.go`, `internal/component/plugin/server/managed_serve.go`) |
| `hub.config` | `config` | Join existing `config` root (`cmd/ze/hub/config_source.go`, `main.go`, `register_boot_record_hold_zetest.go`) |
| `hub.session` | `cli.session` | Interactive SSH/CLI session model factory (`cmd/ze/hub/session_factory.go`), grouped under `cli` |
| `hub.aaa`, `hub.api`, `hub.audit`, `hub.bng`, `hub.cli`, `hub.gnmi`, `hub.mcp`, `hub.ssh`, `hub.web`, `hub.web.auth` | `aaa`, `api`, `audit`, `bng`, `cli`, `gnmi`, `mcp`, `ssh`, `web`, `web.auth` | Collapse `hub.<feature>` into `<feature>` so one feature logs under one root (all in `cmd/ze/hub/`) |
| `dns`, `dns.server`, `resolv`, `resolve`, `resolve.irr`, `resolve.irr.store` | `dns`, `dns.server`, `dns.resolv` (and `resolve.irr`, `resolve.irr.store` consolidated cleanly under `dns.*` / `resolve.*` — see Choice `C-5`) | Consolidate DNS/resolution roots so `ze.log.dns=debug` covers DNS and resolv |
| `update-check`, `self-update` | `update.check`, `update.apply` | Consolidate update loggers under one `update` root |
| `bgp-gr`, `bgp-filter-community`, `rsvp-te`, etc. (via `PluginLogger(reg.Name, level)`) | `bgp.gr`, `bgp.filter.community`, `rsvp.te`, etc. (normalized once inside shared helper) | Unify in-process (`CanonicalSubsystemName`) and external (`PluginLogger`) plugin logger names |

Test-only `hub.*` loggers in `cmd/ze/hub/*_test.go` follow the same rule (`hub.aaa.test` -> `aaa.test`, `hub.ssh.test` -> `ssh.test`, `hub.ssh.bootstrap-key-test` -> `ssh.bootstrap-key-test`, `hub.upload-test` -> `ssh.upload-test`).

Non-logging `"bgp.reactor"` identifiers stay as-is (outside logging subsystem renaming):
- Debug profile module name `"bgp.reactor"` (`internal/component/debug/yang/register.go`, `ValidateFlag` comment; `internal/plugins/debug/`; `internal/component/bgp/yang/debug_register_test.go`) — separate operator surface; renaming debug profiles belongs in its own change if desired.
- Report bus source constant `reportSourceBGPReactor = "bgp.reactor"` (`internal/component/bgp/reactor/send_permission.go`, `reportSourceBGPReactor`) — belongs to `show errors` / report bus naming, not logging subsystem naming.

#### 8. Drop ExaBGP Logging Compatibility

- Delete package `internal/exabgp/topics` (`internal/exabgp/topics/topics.go`).
- Remove the `internal/exabgp/topics` import, `envTopicToSubsystem`, `isEnvLogTopic`, `log.level`, `log.destination`, and merged `environment { log { ... } }` output in `internal/exabgp/migration/env.go`.
- Treat ExaBGP `log.*` keys in `ze exabgp migrate --env` as dropped/unsupported keys with `# <key> = <value> -- no longer supported` comments (no ExaBGP log-topic or log-env mapping shims).
- Preserve `exabgp.api.ack` and `exabgp.api.version` completely untouched (those belong to the ExaBGP process API, not logging).

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `cmd/`, `pkg/`, and `test/` with `git grep` for `internal/exabgp/topics`, `TopicToSubsystem`, `CanonicalSubsystemName`, `subsystemDescriptions`, `PluginLogger`, `ze.log.destination`, `ze.log.backend`, `ze.log.color`, `ze.log.syslog`, `environment log`, `environment/log`, `ze:allow-unknown-fields`, `CodeDoctorEnvInvalidValue`, and `DefaultConfig(`. Positive controls matched `internal/exabgp/migration/env.go` (sole importer of `topics`), `internal/component/hub/yang/ze-hub-conf.yang` (only two uses of `ze:allow-unknown-fields`), `internal/component/plugin/inprocess.go` (`CanonicalSubsystemName`), `internal/core/crashlog/crashlog.go` (`ze.log.destination`), and `internal/plugins/log/cmd/handlers.go` (`show log recent`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Process argv (`--<kebab>`) | writer | Operators, systemd units, `test/` `.ci` tests, `internal/le/interoplab/` | `cmd/ze/ze_core_dispatch.go` (`zeParseGlobalFlags`) | Change: derive GNU `--<kebab>` from `env.AllEntries()`; handle existing short flags per Choice `C-1` |
| Process argv (`--<kebab>`) | reader | `cmd/ze/ze_core_dispatch.go` (`zeParseGlobalFlags`) -> `internal/core/env` CLI layer | `zeParseGlobalFlags` reads flags before `zeDispatch` | Change: replace per-env switch arms with generic registry-driven GNU parser |
| OS env (`ze.*`, `ZE_*`, `exabgp.api.*`) | writer | Operators, systemd units, `env.ShellSafe` (`internal/core/env/env.go`), `internal/le/interoplab/` | `env.Set`, `env.ShellSafe`, `process.go` (`startExternal`) | Change: carry canonical `ZE_*` spellings for registered keys, subsystem keys, and `ze.<config-path>` overrides; add `ze.config.file` and `ze.log.source-address` |
| OS env (`ze.*`, `ZE_*`, `exabgp.api.*`) | reader | `internal/core/env` (`Get`, `ScanInherited`), `internal/component/config` (`ze.<config-path>` resolver), `internal/core/crashlog`, `internal/core/slogutil` | `ensureCache`, `effectiveValues`, `crashlog.Init`, `slogutil.getLogEnv` | Change: layer CLI above env, record overlaps (`WARN`), log cross-layer overrides (`INFO`), scan unknown/non-overridable keys (`WARN` + doctor) |
| Config YANG (`environment/log` -> `system/log`) | writer | Operator config files, `ze config set`, `cmd/ze/hub` tests, `internal/appliance/*_test.go`, `test/` `.ci` files, `test/web/edit-enum-field.wb` | `git grep "environment log\|environment/log"` returned 70+ hits across `cmd/`, `internal/`, `test/` | Change: remove `environment/log` outright (pre-release, no compat shim) and update every in-repo config/test/fixture to `system { log { ... } }` |
| Config YANG (`environment/log` -> `system/log`) | reader | `internal/component/config` (`PublishEnvironment`, `register_syslog_zone.go`), `internal/component/config/system`, `internal/core/slogutil`, `internal/component/cli/completer.go` | `extractSections`, `ApplyLogConfig`, `syslogZoneUses` | Change: move schema to `ze-system-conf.yang`, replace `ze:allow-unknown-fields` with keyed `subsystem` lists, remove `default "stdout"` |
| Syslog wire protocol (RFC 3164/5424) | writer | `internal/core/slogutil/syslog.go` (`newSyslogHandler`), `internal/core/crashlog/stderr.go` | `syslog.Dial(network, raddr, ...)` | Change: multi-host dispatcher with per-host `source-address <ip | auto>`, optional per-host `facility`, and buffered flush from `LogRing` |
| Syslog wire protocol (RFC 3164/5424) | reader | External syslog collectors (outside repository) | External UDP/socket collectors | Preserve wire format and severity/facility priority encoding; add explicit source IP binding and multi-host fan-out |
| Log JSON / RPC | writer | `internal/plugins/log/cmd/handlers.go` (`handleLogLevels`, `handleLogRecent`, `handleLogSet`) | `ze-log-cmd.yang`, `RPCs()` | Change: emit renamed canonical subsystem names and add optional `pending-count` / `dropped-count` summary fields and `| limit state pending` / `| limit host` |
| Log JSON / RPC | reader | SSH/CLI/Web/REST/gRPC/MCP clients, `internal/le/interoplab/bgp/check_peer_stops_reading.go` | `git grep "bgp\.reactor\.peer"` found `check_peer_stops_reading.go` asserting `subsystem=bgp.reactor.peer` | Change: update in-repo readers and tests to `bgp.peer` and new subsystem names |
| External plugin stderr / `ZE_LOG` | writer | Forked plugin binaries via `slogutil.PluginLogger(reg.Name, level)` | `internal/component/plugin/cli/cli.go`, 50+ `register.go` files calling `PluginLogger` | Change: normalize `subsystem` hyphens to dots inside `PluginLogger` / shared helper |
| External plugin stderr / `ZE_LOG` | reader | `internal/component/plugin/process/process.go` (`stderrLogger`), operators, interop checkers | `stderrLogger` relays plugin stderr under `plugin.relay` | Preserve relay framing; relayed `subsystem=` attribute now matches in-process dot-separated name |
| ExaBGP INI env file | writer | External ExaBGP operators and test fixtures under `test/exabgp-compat/` | ExaBGP INI `[exabgp.*]` files passed to `ze exabgp migrate --env` | Preserve file input format; `log.*` entries are no longer converted into Ze logging config |
| ExaBGP INI env file | reader | `internal/exabgp/migration/env.go` (`ParseExaBGPEnv`, `MapEnvToZe`) | `internal/exabgp/topics/topics.go` imported solely by `migration/env.go` | Change: remove `topics` package and ExaBGP log-topic/log-env mapping; emit `# <key> = <value> -- no longer supported` for `log.*` |

### Integration Points
- `internal/core/env.MustRegister` / `EnvEntry` - extended with optional `CLIAliases` and flag-derivation helper; `SetCLI` feeds the highest-precedence layer.
- `internal/core/paths` / `internal/core/resolve.DefaultConfig` - reads `ze.config.file` (after explicit `-f` / positional path, before `meta/instance/name` and `ze.conf`).
- `internal/core/slogutil.RegisterSubsystem` / `LazyLogger` / `PluginLogger` - single `init()`-populated catalog and canonical dot-separated naming.
- `internal/core/slogutil.LogRing` - configurable `max-entries` / `max-memory` bounds, fault-preserving rotation, per-host pending cursors.
- `internal/component/config` (`PublishEnvironment`, `ze.<config-path>` resolver, `register_syslog_zone.go`) - overlays `ze.<config-path>` values onto parsed tree under `CLI > env > config > default` and checks every `system/log/syslog/host` entry for named-instance zones.
- `internal/component/doctor` / `internal/core/diagnostic` - registers `doctor-env-unknown-key`, `doctor-env-non-overridable`, and `doctor-env-key-overlap` beside `doctor-env-invalid-value`.
- `internal/plugins/log/cmd` - serves renamed subsystem catalog and pending-syslog buffer views through the shared command registry.
- `cmd/ze/ze_core_dispatch.go` / `cmd/ze/hub/main.go` - generic GNU `--<kebab>` parser, boot-time env scan after full schema load, and `hub.*` logger renames.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | Verify at implementation: argv -> `env` CLI layer -> `env` lookup -> `config` overlay -> `slogutil` handlers; no handler reads `os.Args` or `os.Getenv` directly |
| No unintended coupling (components stay isolated) | No | Verify at implementation: `internal/core/env` and `internal/core/slogutil` import no `internal/component/*` package (`./le arch tier check`) |
| No duplicated functionality (extends existing, does not recreate) | No | Verify at implementation: extends `LogRing`, `env.Registry`, `env.InvalidValues`, `suggest.Command`, and `zt:source-address`; removes `envPlumbingTable` log entries, `subsystemDescriptions`, `ze:allow-unknown-fields` on logging, and `internal/exabgp/topics` |
| Zero-copy preserved where applicable (refs, not copies) | No | Verify at implementation: logging buffer stores immutable JSON attributes once per record, shared across multi-host syslog cursors without copying per host |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | Verify at implementation: CLI flags derive automatically from `env.MustRegister`; `ze.<config-path>` derives automatically from the linked YANG schema; subsystems register via `slogutil.RegisterSubsystem` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | Verify at implementation: `zeParseGlobalFlags` switch, `subsystemDescriptions` map, `extractSections` `"lo"+"g"` entry, `claims/allowlist.json` `environment/log` entry, and `internal/exabgp/topics.TopicToSubsystem` are replaced/removed rather than extended by hand |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No external caller outside this repository depends on `internal/exabgp/topics` | `internal/` is unimportable externally; `git grep` shows `internal/exabgp/migration/env.go` is the sole importer | Would require updating any missed in-repo importer | `git grep internal/exabgp/topics` | confirmed |
| A-2 | Removing `ze:allow-unknown-fields` from `log` and `log/syslog` affects no non-logging config block | `git grep ze:allow-unknown-fields` matched only lines 182 and 206 of `ze-hub-conf.yang` | Another block would fail parsing if removed from the parser itself; this spec keeps parser support untouched unless Thomas asks to remove it | `git grep ze:allow-unknown-fields` | confirmed |
| A-3 | Every subsystem logger used by a daemon or compiled-in plugin can register its name and description at `init()` time | All compiled-in components/plugins register in `init()` via `internal/component/plugin/all`; core loggers are package vars | A logger constructed with a dynamic runtime name would warn as unknown when set via `ze.log.<name>` | `TestEveryProductionLoggerIsRegisteredInStartupCatalog` (`internal/component/config/infra/system_log_subsystem_catalog_test.go`) AST-walks all production `slogutil.Logger`/`LazyLogger`/`PluginLogger` call sites and proves every name is in the `init()` catalog | confirmed |
| A-4 | `spec-outbound-source-address-explicit.md` lands `zt:source-address` and `internal/core/network`'s parsed `SourceAddress` type before or with this spec | `ze-types.yang` already defines `source-address` (lines 245-315) | Phase 5 cannot bind `source-address` on syslog hosts without the parsed source helper | Check `internal/core/network` and `ze-types.yang` at Phase 1 start | confirmed |
| A-5 | No `env.EnvEntry` key pair in the full `ze` binary collides when normalized to GNU `--<kebab>` | `env.MustRegister` already panics on normalized separator collisions (`claimSpellings`) | Colliding key or reserved flag would panic at startup and must be renamed or resolved before landing | `TestAllRegisteredEnvEntriesDeriveUniqueCLIFlags` (`cmd/ze/cli_auto_flags_test.go`) registers the full `cmd/ze` graph and proves every derived `--<kebab>` and `CLIAliases` entry is unique and free of reserved-flag collisions | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Moving `environment/log` to `system/log` breaks 70+ test fixtures, `.ci` tests, `test/web/edit-enum-field.wb`, and interop checkers (`check_peer_stops_reading.go` checks `bgp.reactor.peer`) | Test failures or `ze config validate` refusing `environment log` | Grep and convert every in-repo config, test, and checker in the same phase that replaces `environment/log` and renames subsystems |
| R-2 | Boot-time unknown-`ze.*` scanner falsely warns on valid keys set for a plugin compiled out of a custom build tag or for `ze.test.*` / `ze.chaos.*` harness vars | Spurious `WARN` / `doctor-env-unknown-key` lines during normal runs or tests | Populate catalog from all linked `init()` registrations; allow `le.` harness vars untouched (scanner only inspects `ze.`/`ZE_` and registered non-`ze.` keys); compile-out-gated keys naturally warn when unset feature has no effect, matching Thomas's ruling that operators must know an override did nothing |
| R-3 | Passing `Secret: true` values via auto-derived CLI flags (`--mcp-secret`, `--api-server-token`) exposes credentials in `/proc/<pid>/cmdline` and shell history | Security review finding | Emit an immediate stderr warning naming the flag (never the value) recommending env var or config; never include the value in `INFO` override logs or error echoes; confirm in Choice `C-2` |
| R-4 | Pending-syslog buffer grows unboundedly or evicts critical boot faults during a long collector outage | High RSS or missing early `ERROR` lines in `show log recent` | Enforce both `max-entries` and `max-memory` caps with fault-preserving rotation (evict oldest `debug`/`info` before `warn`/`error`), and track `dropped-count` per host |
| R-5 | Existing `ze` tests and scripts invoke `--server`, `--name`, `--token`, `--connect-timeout`, `--chaos-seed`, `--chaos-rate`, `--color`, `--no-color` | Failing CLI tests after switching to derived `--<kebab>` flags | Keep short spellings via `EnvEntry.CLIAliases` or update all callers atomically once Thomas answers Choice `C-1` |
| R-6 | List-entry `ze.<config-path>` syntax ambiguity for IPv6 addresses (colons) and dotted IPv4/hostnames (`192.0.2.53`, `log.example.net`) | Parser cannot tell key segments from field names or fails under POSIX shells | Use structured comma-separated entry syntax on `ze.<list-path>` parsed by the existing config entry parser (Choice `C-3`), never splitting IP/hostname keys on dots or colons |
| R-7 | `crashlog` runs before config load and therefore cannot resolve `system { log { syslog { host ... } } }` or `ze.system.log.*` before parsing the config file | Missing early crash syslog forwarding | Keep `ze.log.destination` and `ze.log.source-address` as bootstrap env/CLI keys read by `crashlog.Init()`, and flush `LogRing` to `system/log/syslog` hosts once config loads and hosts come online |
| R-8 | `ze.log.backend` removal breaks `.ci` or unit tests setting `ZE_LOG_BACKEND` | Unknown-key warning + fallback to `stderr` | Convert all in-repo callers/tests to `ze.system.log.<output>.enabled` in the same change (pre-release, no compat shim) |
| R-9 | `ai/rules/cli.md` states "`--version`/`-V` and `--help`/`-h` are the only global options." and `docs/architecture/cli/command-namespacing.md` says nothing else joins that set, creating apparent tension with automatic GNU `--<kebab>` process options | Review flags new CLI options against `ai/rules/cli.md` | Process options sit outside command grammar and YANG per `docs/architecture/cli/command-namespacing.md`; update both docs in the same work (Phase 5) to reflect Thomas's 2026-12-24 ruling |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Daemon startup could reject valid config files, mis-apply precedence on `ze.user`/`ze.mcp.secret`/`ze.log.*`, emit noisy false warnings in `ze doctor`, lose early boot logs, or drop syslog forwarding |
| How is it reverted? | Single phase-grouped revert before release; no on-disk binary format changes (`zefs` keys unchanged; only config file syntax `environment log` -> `system log` changes, and nobody runs `main` in production yet) |
| Who else touches this path? | `spec-outbound-source-address-explicit` (currently in-progress, shares `ze-types.yang`, `ze.log.source-address`, and `register_syslog_zone.go`), `plan/release/fixes/spec-names-never-through-resolv-conf.md` (depends on this spec for syslog host DNS resolution and pending-syslog buffer), and all plugins calling `slogutil.PluginLogger` or `slogutil.Logger` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `ze --config-file alt.conf --log-destination 192.0.2.100:514 --log-source-address 192.0.2.1 start` | -> | `zeParseGlobalFlags` -> `env.SetCLI` -> `resolve.DefaultConfig` / `crashlog.Init` | `TestCLIAutoDerivedFlagsOverrideEnvAndConfig` |
| `ZE_SYSTEM_DNS_TIMEOUT=9` + `ze.system.dns.timeout=5` + `system { dns { timeout 10; } }` | -> | `env.ScanInherited` -> `config.ApplyConfigPathOverrides` | `TestConfigPathOverrideDotBeatsUnderscoreAndWarnsOverlap` |
| `ZE_SYSTEM_BOGUS=1` and `ze.log.no_such_sub=debug` at `ze start` | -> | `config.ScanEnvironmentFindings` -> `doctor` `env-values` / unknown-key check | `TestBootEnvScanWarnsAndDoctorReportsUnknownAndNonOverridable` |
| `system { log { syslog { enabled true; host 192.0.2.100 { source-address 192.0.2.1; } host log.example.net { source-address auto; } } } }` | -> | `system/log` extractor -> `slogutil` multi-host syslog + `LogRing` pending cursor | `TestSystemLogMultiHostSyslogBuffersAndFlushesOnOnline` |
| `system { log { subsystem { bgp.reactor debug; } } }` | -> | `ze-system-conf` validator against `slogutil` catalog | `TestSystemLogSubsystemRejectsTypoAndRemovedReactorName` |
| Forked plugin invoked with `--log-level disabled` and `ZE_LOG_BGP_GR=debug` | -> | `slogutil.PluginLogger` canonicalization + `env.ShellSafe` | `TestPluginLoggerMatchesInternalCanonicalSubsystemName` |
| `ze exabgp migrate --env exabgp.env` containing `[exabgp.log] packets = true` | -> | `internal/exabgp/migration/env.go` | `TestMigrateEnvDropsExaBGPLogCompatibility` |
| `ze show log recent \| limit state pending` | -> | `internal/plugins/log/cmd/handlers.go` -> `slogutil.GlobalLogRing` | `TestShowLogRecentPendingBufferAndRotation` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Registered `env.EnvEntry` key `K` is set simultaneously via config file, OS env var, and auto-derived GNU `--<kebab>` CLI option | Effective value equals the CLI value; when CLI is absent and OS env is set, effective value equals OS env; when both are absent, effective value equals config; when all three are absent, effective value equals default | Non-env flags (`-f`, `--plugin`, `--web-only`, `--version`, `--help`, `-d`/`--debug`) keep their command-line behavior because they are not backed by a single `EnvEntry` |
| AC-2 | Any new `env.MustRegister` entry added in a test package (without editing `cmd/ze/ze_core_dispatch.go`) | `ze` flag parser automatically accepts `--<kebab> <value>` and `--<kebab>=<value>` (plus `--no-<kebab>` for `TypeBool`) and applies it at CLI precedence | Keys containing `<...>` template markers (prefix patterns) expand from their backing registry (`slogutil` catalog) or remain env-only where open-ended; `MustRegister` panics on flag-name collision |
| AC-3 | `ze.system.dns.timeout=5` in OS env with `system { dns { timeout 10; } }` in config, and no CLI flag | Effective DNS timeout is `5`, and one `INFO` log line records that env `ze.system.dns.timeout` overrode config `system dns timeout`; zero `WARN` lines and zero doctor findings are emitted | None; normal cross-layer overrides must never raise `WARN` or doctor findings |
| AC-4 | Both `ze.system.dns.timeout=5` and `ZE_SYSTEM_DNS_TIMEOUT=9` (or canonical + alias) are set in OS env | Effective value is `5` (dotted wins over underscore; canonical wins over alias), one `WARN` log line names both keys and which won, and `ze doctor` reports `doctor-env-key-overlap` with the exact `unset` command | Parent + child log keys (`ze.log=warn` and `ze.log.bgp=debug`) are specificity levels, not overlaps, and emit no warning |
| AC-5 | `ze.system.name-server="192.0.2.53 source-address 192.0.2.1"` (or `ZE_SYSTEM_NAME_SERVER=...`) is set in OS env (once `spec-outbound-source-address-explicit.md` Phase 4 converts `leaf-list name-server` in `ze-system-conf.yang` into a `list` with sub-leaves; applies immediately to `ze.system.log.syslog.host`) | Parsed through the existing config entry parser into list entries with sub-leaves (`source-address 192.0.2.1`), preserving IPv4, IPv6, and multiple comma-separated entries; invalid entries emit `WARN` and `doctor-env-invalid-value` (while `system name-server` remains a `leaf-list`, comma-separated IP strings validate as leaf-list members) | Exact delimiter syntax follows Choice `C-3` once approved by Thomas |
| AC-6 | `ze.config.file=custom.conf` is set in OS env with no `-f` or `--config-file`; then `--config-file cli.conf` is also passed | First run loads `custom.conf` from `DefaultConfigDir()`; second run loads `cli.conf` and logs `INFO` that CLI overrode env; `ze-system-conf.yang` and `ze-hub-conf.yang` declare no config-file selector leaf | Explicit `-f` / `ze start <path>` still wins over `--config-file` |
| AC-7 | `ZE_SYSTEM_DOES_NOT_EXIST=1`, `ze.log.nonexistent=debug`, and a `config false` path override are set at `ze start` | Startup logs one `WARN` per offending variable naming the key, why it has no effect, and the closest valid key or fix; `ze doctor` reports `doctor-env-unknown-key` or `doctor-env-non-overridable` for each; daemon still starts | `le.*` harness variables are outside `ze.*` / `ZE_*` and are not flagged |
| AC-8 | `ze.log.source-address=192.0.2.1` and `ze.log.destination=192.0.2.100:514` with `--log-source-address=192.0.2.2` | Both keys expose automatic GNU CLI flags `--log-source-address` and `--log-destination`; effective source is `192.0.2.2` (CLI > env > config); `crashlog` uses that source IP when dialing; `source-address` accepts `<ip | auto>` only | Option A (`listener` / `source-listener`) stays limited to `service dns-resolver`, `environment mcp`, and `l2tp auth radius` |
| AC-9 | Config file writes `system { log { level info; relay warn; buffer { max-entries 2048; max-memory 4194304; } subsystem { bgp.peer debug; } stderr { enabled true; color false; } stdout { enabled false; } kmsg { enabled false; } syslog { enabled true; facility daemon; subsystem { bgp local7; } socket "/dev/log"; host 192.0.2.100 { port 514; source-address 192.0.2.1; } host 192.0.2.101 { source-address auto; } } } }` | Config validates, commits, applies every output independently, binds each syslog host from its own `source-address`, and prints back via grouped multi-entry `subsystem` blocks; `environment { log { ... } }` is refused as an unknown field | `NO_COLOR` and `TERM=dumb` still disable terminal color even when `stderr/color` is `true` |
| AC-10 | Config file writes `system { log { subsystem { bgp.reator debug; } } }` or `system { log { syslog { subsystem { bgp.reator local7; } } } }` | Commit and `ze config validate` refuse the key, suggest the closest registered subsystem (`did you mean bgp?`), and completion enumerates registered subsystems from `slogutil` | None; `ze:allow-unknown-fields` is gone from logging |
| AC-11 | Remote syslog host is unreachable at startup, 100 entries (including 5 `warn`/`error` faults) log while offline, and later the collector accepts connections | Entries stay accessible via `ze show log recent | limit state pending | limit host <addr>` while offline; once online, all buffered entries flush in chronological order; when `max-entries` or `max-memory` is exceeded while offline, oldest `debug`/`info` entries rotate out before `warn`/`error` entries and `dropped-count` increments | Hostname resolution through Ze's DNS client waits for `spec-names-never-through-resolv-conf.md`, which depends on this spec |
| AC-12 | `ze show log levels` and `ze env list` run on the daemon | Every BGP reactor logger appears as `bgp`, `bgp.session`, `bgp.peer`, `bgp.cache`, `bgp.forward`; hub loggers appear as `daemon.*` or `<feature>`; update loggers appear as `update.check`/`update.apply`; DNS loggers are consolidated; every entry carries a description from the self-registering catalog | External/test plugin loggers compiled out by build tags are absent from builds that omit them |
| AC-13 | A plugin whose registry name contains a hyphen (e.g. `bgp-gr`, `rsvp-te`) runs both in-process and as a forked external process | Both modes emit `subsystem=bgp.gr` / `subsystem=rsvp.te` (dot-separated), respond to `ze.log.bgp.gr=debug` / `ZE_LOG_BGP_GR=debug`, and appear once in `show log levels` | None |
| AC-14 | `ze exabgp migrate --env <file>` runs on an ExaBGP env file containing `[exabgp.log]` (`packets = true`, `level = debug`, `destination = host:192.0.2.100`) and `[exabgp.api]` (`ack = false`, `version = 6`) | `log.*` entries emit `# log.<key> = <value> -- no longer supported` comments and no `environment log` or `system log` block; `api.ack` and `api.version` still migrate cleanly; package `internal/exabgp/topics` does not exist | Non-logging ExaBGP migration behavior (`daemon`, `bgp`, `api`) stays unchanged |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|---------------------|-----------------------|
| 1 | Starts `ze --config-file /etc/ze/edge.conf --log-destination 192.0.2.100:514 --log-source-address 192.0.2.1 start` | `zeParseGlobalFlags` -> `env.SetCLI` -> `resolve.DefaultConfig` -> `crashlog.Init` -> `hub.Run` | `TestCLIAutoDerivedFlagsOverrideEnvAndConfig` |
| 2 | Sets `ZE_SYSTEM_DNS_TIMEOUT=8` while `ze.conf` sets `system { dns { timeout 5; } }`, then passes `--system-dns-timeout 3` | argv -> `env` CLI layer -> `config.ApplyConfigPathOverrides` -> `INFO` log -> effective timeout `3` | `TestConfigPathOverridePrecedenceAndInfoLogging` |
| 3 | Exports both `ze.system.dns.timeout=5` and `ZE_SYSTEM_DNS_TIMEOUT=9` plus `ze.system.typo=1`, starts `ze`, and runs `ze show doctor` | `env.ScanInherited` -> `config.ScanEnvironmentFindings` -> boot `WARN` -> `doctor` check | `TestBootEnvScanWarnsAndDoctorReportsUnknownAndNonOverridable` |
| 4 | Configures two remote syslog collectors (`192.0.2.100` from `192.0.2.1` and `192.0.2.101` from `auto`) with `buffer { max-entries 2048; max-memory 4194304; }`, watches pending logs while collector 2 is down, brings collector 2 up | `ze-system-conf` -> `slogutil` multi-host handler + `LogRing` cursors -> `show log recent | limit state pending` -> flush | `TestSystemLogMultiHostSyslogBuffersAndFlushesOnOnline` |
| 5 | Mistypes `bgp.reator debug;` in `system { log { subsystem { ... } } }` during edit | `ze-system-conf` validator against `slogutil` catalog -> refusal with `did you mean bgp?` | `TestSystemLogSubsystemRejectsTypoAndRemovedReactorName` |
| 6 | Runs `ze show log levels` and toggles `request log level bgp.peer debug` | `internal/plugins/log/cmd` -> `slogutil` catalog & `levelRegistry` | `TestShowLogLevelsAndRenamedSubsystems` |
| 7 | Migrates an old ExaBGP env file with `ze exabgp migrate --env exabgp.env` | `internal/exabgp/migration/env.go` | `TestMigrateEnvDropsExaBGPLogCompatibility` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestCLIAutoDerivedFlagsOverrideEnvAndConfig` | AC-1, AC-2: auto-derived GNU `--<kebab>` and `--no-<kebab>` flags, `CLI > env > config > default`, dash-leading value refusal, `INFO` cross-layer log | |
| `TestCLIFlagDerivationCollisionPanics` | AC-2: colliding derived names or reserved flag collision panics in `MustRegister` | |
| `TestCLISecretFlagWarnsWithoutEchoingValue` | AC-1, R-3: passing `Secret: true` flag warns on stderr without printing the secret | |
| `TestEnvOverlapWarnsDotBeatsUnderscoreAndCanonicalBeatsAlias` | AC-4: overlapping keys emit `WARN`, dot wins over underscore, canonical wins over alias, parent/child log keys do not warn | |
| `TestConfigPathOverrideDotBeatsUnderscoreAndWarnsOverlap` | AC-3, AC-4: scalar, leaf-list, and presence overrides via `ze.<config-path>`, `INFO` override log | |
| `TestConfigPathOverrideListWithSubLeaves` | AC-5: `ze.system.name-server` and `ze.system.log.syslog.host` with IPv4, IPv6, multiple entries, and `source-address` | |
| `TestDefaultConfigFileEnvAndCLIOverride` | AC-6: `-f` > `--config-file` > `ze.config.file` > `meta/instance/name` > `ze.conf` | |
| `TestBootEnvScanWarnsAndDoctorReportsUnknownAndNonOverridable` | AC-7: unknown key suggestion, `config false` refusal, doctor codes, `le.*` ignored | |
| `TestCrashlogAndLogSourceAddressPrecedence` | AC-8: `ze.log.source-address` and `ze.log.destination` under `CLI > env > default`, `<ip | auto>` only | |
| `TestSystemLogSchemaReplacesEnvironmentLogAndAllowUnknown` | AC-9, AC-10: `system/log` validates cleanly, `environment/log` refused, `ze:allow-unknown-fields` removed from logging, `default "stdout"` gone | |
| `TestSystemLogSubsystemRejectsTypoAndRemovedReactorName` | AC-10, AC-12: catalog validation refuses typos and `bgp.reactor*`, suggests closest registered name | |
| `TestSystemLogMultiHostSyslogBuffersAndFlushesOnOnline` | AC-9, AC-11: two collectors with distinct `source-address`, offline buffering, chronological flush when online | |
| `TestShowLogRecentPendingBufferAndRotation` | AC-11: `max-entries` and `max-memory` enforcement, non-fault evicted before fault, `dropped-count` and `pending-count` accurate | |
| `TestShowLogLevelsAndRenamedSubsystems` | AC-12: catalog populated at `init()`, renamed `bgp*`/`daemon*`/`update.*`/`dns*` names, descriptions present | |
| `TestPluginLoggerMatchesInternalCanonicalSubsystemName` | AC-13: hyphenated plugin names normalize to dot-separated form in both internal and external modes | |
| `TestMigrateEnvDropsExaBGPLogCompatibility` | AC-14: `log.*` emits unsupported comments, `api.ack`/`api.version` still migrate | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `system/log/buffer/max-entries` | `64..1048576` | `64`, `1048576` | `63` | `1048577` |
| `system/log/buffer/max-memory` | `65536..268435456` | `65536`, `268435456` | `65535` | `268435457` |
| `system/log/syslog/host/port` | `1..65535` | `1`, `65535` | `0` | `65536` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `cli-auto-flags-and-precedence` | `test/cli/cli-auto-flags-and-precedence.ci` | `ze --config-file ... --log-level ...` overrides env and `system { log { ... } }`, emits `INFO` override log | |
| `env-scan-overlap-and-unknown` | `test/cli/env-scan-overlap-and-unknown.ci` | Overlapping `ze.*`/`ZE_*` and unknown key produce boot `WARN` and `ze show doctor` findings | |
| `system-log-config-and-typo-refusal` | `test/parse/system-log-config-and-typo-refusal.ci` | Valid `system { log { ... } }` accepted; `environment { log { ... } }` and misspelled subsystem refused with suggestion | |
| `log-color-config` | `test/parse/log-color-config.ci` | Updated from `environment log color` to `system log stderr color` | |
| `cli-completion-system-log` | `test/ui/cli-completion-env-log.ci` | Updated to `system/log` and `system/log/subsystem`, verifying completion offers registered subsystems | |
| `system-log-multi-host-syslog` | `test/plugin/system-log-multi-host-syslog.ci` | Two collectors receive logs from configured sources; offline collector flushes pending buffer from `show log recent` when brought online | |
| `exabgp-migrate-drops-log-topics` | `test/exabgp-compat/exabgp-migrate-drops-log-topics.ci` | `ze exabgp migrate --env` emits unsupported comments for `log.*` while keeping `api.ack` and `api.version` | |

### Interop Tests (Scope: protocol)
N-A: this spec changes configuration layering, CLI option derivation, and Ze's local/syslog logging configuration. No BGP/OSPF/IS-IS/L2TP wire protocol changes; syslog wire framing stays standard RFC 3164/5424 via Go's writer adapted for source-address binding and multi-host fan-out.

## Subsystems changed
- `internal/core/env` - CLI override layer (`CLI > env > config > default`), automatic GNU `--<kebab>` derivation, overlap tracking, raw-environ `ze.*` / `ZE_*` scanner, and optional `CLIAliases`
- `internal/core/paths` - register `ze.config.file` beside `ze.config.dir`
- `internal/core/resolve` - honor `ze.config.file` / `--config-file` before `meta/instance/name` and `ze.conf`
- `internal/core/envcatalog` - include catalog-registered subsystems, overridable YANG config paths, and derived `--<kebab>` flag names
- `internal/core/diagnostic` - register `doctor-env-unknown-key`, `doctor-env-non-overridable`, and `doctor-env-key-overlap`
- `internal/core/slogutil` - self-registering `init()` subsystem catalog, canonical dot-separated plugin naming, bounded fault-preserving `LogRing` with per-host pending cursors, multi-host syslog sink with `source-address <ip | auto>`, output-type config structs, and `ze.log.source-address` registration
- `internal/core/crashlog` - read `ze.log.source-address` beside `ze.log.destination` under `CLI > env > default`
- `internal/component/config` - schema-driven `ze.<config-path>` resolver (scalars, leaf-lists, lists with sub-leaves), boot-time env scan integration, remove `"lo"+"g"` from `extractSections` and `environment/log` from `claims/allowlist.json`, update `register_syslog_zone.go` for `system/log/syslog/host`
- `internal/component/config/system` - add `system { log { ... } }` to `ze-system-conf.yang`, extractor, validators, and subsystem completion
- `internal/component/hub` - remove `container log` (and both `ze:allow-unknown-fields` directives) from `ze-hub-conf.yang`
- `internal/component/doctor` - report unknown, non-overridable, and overlapping `ze.*` / `ZE_*` variables in `env-values` / env doctor checks
- `internal/component/plugin` - unify `CanonicalSubsystemName` with `slogutil.PluginLogger`
- `internal/component/cli` - update `completer.go` comment referencing `environment/log`
- `internal/component/bgp/reactor` - rename `bgp.reactor*` logger names to `bgp`, `bgp.session`, `bgp.peer`, `bgp.cache`, `bgp.forward`
- `internal/plugins/log` - update `show log levels`, `show log recent` (`| limit state pending`, `| limit host`, `pending-count`, `dropped-count`), and `request log level` for the catalog and renamed subsystems
- `internal/exabgp/topics` - delete package
- `internal/exabgp/migration` - remove ExaBGP log-topic and log-env compatibility mapping
- `cmd/ze` - generic registry-driven GNU `--<kebab>` parser in `zeParseGlobalFlags`, boot-time env scan in `hub`, and `hub.*` logger renames
- `internal/le/doc/wiring` - align `ze.log.<subsystem>` check with the renamed subsystem catalog

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/config/system/yang/ze-system-conf.yang` (add `system/log`), `internal/component/hub/yang/ze-hub-conf.yang` (remove `environment/log`) |
| YANG validation constraints | Yes | `range` on `buffer/max-entries`, `buffer/max-memory`, `syslog/host/port`; enums on `level`, `relay`, `color`, `facility`; `zt:source-address` on `syslog/host/source-address` |
| YANG custom validators | Yes | `ze:validate` + `CompleteFn` on `system/log/subsystem/name` and `system/log/syslog/subsystem/name` backed by `slogutil`'s catalog (replaces `ze:allow-unknown-fields`) |
| CLI commands/flags | Yes | `cmd/ze/ze_core_dispatch.go` (auto-derived GNU `--<kebab>` options), `internal/plugins/log/cmd` (`show log recent` pending view) |
| CLI grammar (keyword before value) | Yes | New `--<kebab>` flags are process options only (before any verb), never YANG leaves or daemon RPC flags; `show log recent` uses `| limit state pending` and `| limit host <addr>` per `ai/rules/cli.md` |
| Editor autocomplete | Yes | Dynamic `CompleteFn` for `system/log/subsystem` and `system/log/syslog/subsystem` from `slogutil` catalog; enum completion automatic |
| Functional test for new RPC/API | Yes | `test/plugin/system-log-multi-host-syslog.ci` and `test/cli/cli-auto-flags-and-precedence.ci` |
| Pipe completeness | Yes | `show log recent` keeps `ApplyPipes` and declares `state` and `host` in `logRecentLimitKeys` / `RegisterPipeFilters` |
| Env var registration | Yes | `ze.config.file` (`internal/core/paths`), `ze.log.source-address` (`internal/core/slogutil`); removes `ze.log.backend` |
| Doctor check for runtime dependencies | Yes | `internal/core/diagnostic/codes_plugin_infra.go` and `internal/component/doctor/checks_env_values.go` register `doctor-env-unknown-key`, `doctor-env-non-overridable`, `doctor-env-key-overlap` |
| Doctor code per problem class | Yes | Each problem class in section 4 maps 1:1 to a doctor code with `Fix`; normal cross-layer overrides log at `INFO` with no doctor code |
| Prometheus counters/metrics | No | Pending and dropped log counts are exposed via `show log recent`; adding Prometheus counters is not requested |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP wire family, capability, or attribute changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/configuration.md` (if it references `environment log` or env precedence) |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md`, `docs/architecture/config/environment-block.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/architecture/cli/command-namespacing.md`, `ai/rules/cli.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` (`show log recent` `| limit state pending` / `| limit host` and renamed subsystem names) |
| 5 | Plugin added/changed? | No | No plugins added or removed; logger name unification only |
| 6 | Has a user guide page? | Yes | `docs/guide/logging.md`, `docs/guide/environment-variables.md`, `docs/guide/operations.md`, `docs/guide/cli.md`, `docs/guide/quickstart.md` |
| 7 | Wire format changed? | No | No BGP/protocol wire format changes |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` (canonical dot-separated plugin logger name) |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No protocol RFC changes |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`, `docs/architecture/testing/ci-format.md` (update `environment log` examples) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Check `website/data/comparisons/nos.json` for any `environment log` or `bgp.reactor` wording |
| 12 | Internal architecture changed? | Yes | `docs/architecture/config/environment.md`, `docs/architecture/diagnostics/production-diagnostics.md`, `docs/architecture/diagnostics/crash-capture.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/exabgp-bridge.md` |
| 13 | Route metadata keys added/changed? | No | Not touched |
| 14 | Prometheus counters added/changed? | No | Not touched |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Existing log commands keep their paths |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Update anchors moved from `ze-hub-conf.yang` to `ze-system-conf.yang`, `subsystemDescriptions` to `RegisterSubsystem`, and deleted `internal/exabgp/topics` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Replace all `environment { log { ... } }`, `ze.log.backend`, `bgp.reactor*`, and `hub.*` examples |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/configuration.md` | Any `environment log` or `env > config` precedence statement | Phase 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/logging.md`, `docs/guide/environment-variables.md`, `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/guide/cli.md`, `docs/guide/operations.md`, `docs/guide/quickstart.md`, `docs/guide/debugging-tools.md`, `docs/guide/lifecycle.md`, `docs/guide/appliance.md`, `docs/guide/fleet-config.md`, `docs/guide/bgp-policy.md`, `docs/guide/mpls.md`, `docs/functional-tests.md` | `environment { log { ... } }`, `env > CLI > config`, missing `--config-file`/`ze.config.file`, old `bgp.reactor*`/`hub.*` names, single syslog host, missing pending buffer | Phases 2-5 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/quality/functional-ci.md`, `website/quality/verify-debugging.md` | Any `environment log` or `ze.log.bgp.reactor` examples (from `git grep`) | Phase 5 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.json`) | `website/data/comparisons/nos.json` | Verify no stale `environment log` or ExaBGP log-compat claim | Phase 5 |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | Wiki pages following `docs/guide/logging.md`, `docs/guide/configuration.md`, `docs/guide/environment-variables.md` | Behind until next `/ze-doc-update` sync | wiki sync |

## Design presentation

### What changes

Every setting that has an environment variable now obeys one strict order —
command-line option first, environment variable second, configuration file
third, default last — and automatically gets a GNU `--<kebab>` option derived
from its name without hand-wiring flags one by one. Normal configuration
settings stay in their own blocks and accept `ze.<config-path>` environment
overrides (with dot winning over underscore), while `ze.config.file` (and
`--config-file`) picks the default configuration file beside `ze.config.dir`.
At startup Ze scans every `ze.*` / `ZE_*` variable, warns (and reports in
`ze doctor`) on invalid, unrecognized, non-overridable, or overlapping keys,
and logs normal cross-layer overrides at `INFO` level only. Logging moves from
`environment { log { ... } }` to `system { log { ... } }` with per-output
sub-blocks, a keyed `subsystem` list validated against a self-registering
catalog, multi-host syslog with per-host `source-address <ip | auto>`, a
bounded CLI-accessible pending-syslog memory buffer, clean subsystem names
without `reactor` or `hub.`, unified dot-separated plugin logger names, and no
ExaBGP log-topic compatibility.

### Before and after

1. **Precedence and automatic CLI options**
   - Before: `ZE_LOG=warn ze --debug start` had inconsistent hand-wired flags and `env > config` / `env > CLI` rules; new env keys had no CLI flag until someone edited `zeParseGlobalFlags`.
   - After: `ze --system-dns-timeout 3 start` overrides `ZE_SYSTEM_DNS_TIMEOUT=8` and `system { dns { timeout 5; } }`, logging one `INFO` line naming the override and zero warnings.

2. **Default config file selector**
   - Before: only `ze.config.dir` existed; selecting a different default filename required changing `meta/instance/name` or passing `-f`.
   - After: `ZE_CONFIG_FILE=edge.conf ze start` loads `edge.conf` from `DefaultConfigDir()`, and `ze --config-file other.conf start` overrides it. There is no leaf for it inside the config file.

3. **Overlap warnings vs invalid/unknown keys**
   - Before: setting both `ze.system.dns.timeout=5` and `ZE_SYSTEM_DNS_TIMEOUT=9` silently picked `5`; setting `ze.system.typo=1` did nothing and said nothing.
   - After: overlapping spellings still let dot win (`5`), emit one `WARN` naming both keys, and add a `doctor-env-key-overlap` row; `ze.system.typo=1` emits `WARN` and `doctor-env-unknown-key` suggesting the closest valid key.

4. **Logging configuration and multi-host syslog**
   - Before: `environment { log { level INFO; backend syslog; destination "stdout"; bgp.reator debug; } }` accepted typos silently, defaulted `destination` to `"stdout"`, and allowed one syslog collector with no `source-address` and no pending buffer.
   - After: `system { log { level warn; buffer { max-entries 4096; max-memory 8388608; } subsystem { bgp.peer debug; } stderr { enabled true; color auto; } syslog { enabled true; host 192.0.2.100 { source-address 192.0.2.1; } host log.example.net { source-address auto; } } } }` validates subsystem names, rejects typos with suggestions, buffers logs while syslog is offline (viewable via `ze show log recent | limit state pending`), and flushes when online.

5. **Subsystem names and ExaBGP log migration**
   - Before: `bgp.reactor.session`, `hub.reload`, hyphenated external `bgp-gr` vs dotted internal `bgp.gr`, stale 26-entry `subsystemDescriptions` map, and `internal/exabgp/topics` mapping ExaBGP `log.*` keys into `environment { log { ... } }`.
   - After: `bgp.session`, `daemon.reload`, `bgp.gr` everywhere, self-registering `init()` catalog, and `ze exabgp migrate --env` prints `# log.<key> = <value> -- no longer supported`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `env > CLI > config` | Explicitly superseded by Thomas in `plan/records/ruling-cli-over-env-precedence-and-overlap-logging.md` |
| Hand-wire one flag per new `EnvEntry` | Violates Thomas's automatic CLI option rule and guarantees drift whenever a new env var is added |
| Move normal config settings into `environment { ... }` to expose env vars | Explicitly rejected in `plan/records/ruling-env-config-path-override.md`; `environment { ... }` holds only env-only/daemon-bootstrap settings |
| Keep `ze:allow-unknown-fields` on `system/log` and `system/log/syslog` | Silently accepts misspelled subsystem names like `bgp.reator` and gives no completion |
| Add a second standalone ring buffer for pending syslog entries | Duplicates `internal/core/slogutil/ring.go` (`LogRing`) and doubles memory use; extending `LogRing` with byte budget and per-host cursors keeps one buffer |
| Keep `ze.log.source-address` at `env > config` with no CLI flag | Superseded temporary departure from `spec-outbound-source-address-explicit.md` |
| Apply Option A (`source-address listener` / `source-listener`) to syslog | Option A applies only to `service dns-resolver`, `environment mcp`, and `l2tp auth radius`; syslog is outbound-only with `<ip | auto>` |
| Preserve `internal/exabgp/topics` and ExaBGP log-env compatibility | Explicitly dropped in `plan/records/ruling-syslog-multiple-hosts-no-exabgp-log-compat.md` |

### Documents departed from

1. **`docs/architecture/config/environment.md`, `Design decisions` (row 1, superseded by row 3)**
   - Verbatim statement: "Whenever a setting has an environment variable, precedence is strictly: (1) environment variable, (2) command-line option, (3) configuration (then default, if any). Every registered environment setting automatically exposes a matching command-line option derived from its name rather than wiring flags one by one. In Thomas's words (voice-transcribed, 2026-12-24; "common lag" for "command-line", "he should" for "it should"): "Having a common lag argument to override it is a good idea. It should be first environment, second command line, third configuration. Make a rule of that layering of how a user can change settings when it's an environment. All environments should probably lead to an automatic command line option matching it automatically. Yes, he should and make a rule of it so that it's always the case when we have one.""
   - Before: `ZE_SYSTEM_DNS_TIMEOUT=8 ze --system-dns-timeout 3 start` gives `8` (env beats CLI).
   - After: `ZE_SYSTEM_DNS_TIMEOUT=8 ze --system-dns-timeout 3 start` gives `3` (CLI beats env, matching `plan/records/ruling-cli-over-env-precedence-and-overlap-logging.md`), logging one `INFO` line and zero warnings. Automatic matching CLI options remain required.

2. **`docs/architecture/config/environment-block.md`, `TL;DR`**
   - Verbatim statement: "Priority: **OS env > config block > YANG default**." (and `Sections` rows for `log` and `log.syslog` under `environment { ... }`).
   - Before: `environment { log { backend syslog; destination "stdout"; bgp.reactor debug; } }` with OS env beating CLI and config.
   - After: `system { log { subsystem { bgp debug; } stderr { enabled true; color auto; } syslog { enabled true; host 192.0.2.100 { source-address 192.0.2.1; } } } }` with `CLI > env > config > default`; `environment/log` and `ze.log.backend` are removed outright.

3. **`docs/guide/logging.md`, `Priority Order`**
   - Verbatim statement: "Most specific wins, environment beats config:" (and `environment { log { bgp.reactor debug } }` examples).
   - Before: Operators configure `environment { log { level warn; bgp.reactor debug; } }` and `ZE_LOG_BGP_REACTOR_PEER=debug`; CLI options cannot override env vars.
   - After: Operators configure `system { log { level warn; subsystem { bgp debug; } } }`, set `ZE_LOG_BGP_PEER=debug`, or pass `--log-bgp-peer debug` (CLI > env > config > default).

4. **`ai/rules/cli.md`, `CLI Grammar: Keywords Before Values`**
   - Verbatim statement: "`--version`/`-V` and `--help`/`-h` are the only global options."
   - Before: Documented as a closed 4-flag global register (matching the stale prose note under `## Design decisions` in `docs/architecture/cli/command-namespacing.md`).
   - After: Process options include the automatically derived GNU `--<kebab>` options for registered `env.EnvEntry` keys under `CLI > env > config > default`; daemon/YANG commands and rendering flags remain flag-free.

5. **`docs/architecture/cli/command-namespacing.md`, prose note under `## Design decisions` (cannot sit as a `departs` row in `## Design documents` because `internal/le/spec/design/check.go`, `departedDecisionProblems`, requires `Design decisions` `departs` rows to quote a `| Decision |` table cell whole, and this note sits outside the table)**
   - Verbatim statement: "**`--version`, `-V`, `--help` and `-h` are the one exception, and they are additive.** Every Unix program answers them. A person meeting `ze` types one before any help exists to say otherwise. `ze version` and `ze help` stay the canonical commands. The four spellings answer beside them, and nothing else joins the set."
   - Before: States nothing else joins `--version`, `-V`, `--help`, and `-h` (contradicting `command-namespacing.md`'s own `Which register a token belongs to` table and `cmd/ze/ze_core_dispatch.go`'s 17 existing flags).
   - After: Updated in Phase 5 alongside `ai/rules/cli.md` to recognize auto-derived GNU `--<kebab>` process options for registered `env.EnvEntry` keys while keeping daemon/YANG commands and rendering flags flag-free.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Existing 7 non-banned hand-wired flag spellings (`--server`, `--name`, `--token`, `--connect-timeout`, `--chaos-seed`, `--chaos-rate`, `--color`/`--no-color`) vs derived `--<kebab>` names (`--managed-server`, `--managed-name`, `--managed-token`, `--managed-connect-timeout`, `--bgp-chaos-seed`, `--bgp-chaos-rate`, `--log-color`/`--no-log-color`); note `--mcp-token` (`cmd/ze/ze_core_start.go`, `flagStartMCPToken`; `cmd/ze/ze_core_dispatch.go`, `zeParseGlobalFlags`) is **removed outright** and replaced by `--mcp-secret` (never aliased, per `docs/architecture/web-interface.md` row 6), and `--token` is `ze.managed.token` (managed hub client, not an `auth-mode=secret` surface) | (a) Keep those 7 existing short spellings as declared `CLIAliases` on their `EnvEntry` so existing tests/scripts keep working beside the derived names (recommended); (b) delete those 7 old spellings and convert all callers/tests to the derived names | Approved (2026-12-24): (a) ("ok") |
| C-2 | Auto-derived CLI flags for the 10 production `Secret: true` keys (`ze.appliance.passphrase` -> `--appliance-passphrase`, `ze.chaos.mcp.token` -> `--chaos-mcp-token`, `ze.ssh.password` -> `--ssh-password`, `ze.mcp.secret` -> `--mcp-secret`, `ze.api-server.token` -> `--api-server-token`, `ze.gnmi.secret` -> `--gnmi-secret`, `ze.gnmi.tls.key` -> `--gnmi-tls-key`, `ze.looking-glass.secret` -> `--looking-glass-secret`, plus `Private: true` keys `ze.plugin.hub.token` -> `--plugin-hub-token` and `ze.removal.report` -> `--removal-report`); note `ze.managed.token` (`cmd/ze/ze_core_dispatch.go`, `MustRegister`) is **not** marked `Secret: true` today — recommend marking it `Secret: true` in Phase 2 | (a) Derive them automatically per Thomas's ruling (`ruling-env-cli-config-precedence.md` / `ruling-cli-over-env-precedence-and-overlap-logging.md`), print an immediate stderr warning about process-list visibility without echoing the value, and never log the value (recommended); (b) omit CLI flags for `Secret: true` keys and print why (**requires owner-approved departure from those rulings**) | Approved (2026-12-24): (a) ("ok") |
| C-3 | `ze.<list-path>` env override syntax for lists with sub-leaves and IPv6/dotted keys (`system name-server`, `system log syslog host`) | (a) Structured comma-separated entry syntax on `ze.<list-path>` parsed through the existing config entry parser, e.g. `ZE_SYSTEM_NAME_SERVER="192.0.2.53 source-address auto, 2001:db8::53 source-address auto"` (recommended — POSIX shell-safe and handles IPv6/dotted keys unambiguously); (b) right-anchored dotted path segments (`ze.system.name-server.<key>.<leaf>`) for simple keys plus (a) for IPv6/dotted keys | Approved (2026-12-24): (a) ("ok") |
| C-4 | Automatic CLI flags for `ze.log.<subsystem>` pattern entries | (a) Derive `--log-<subsystem>` dynamically from `slogutil`'s self-registering catalog so `ze --log-bgp-peer debug start` works automatically, keeping every registered env setting backed by a CLI flag per `ruling-env-cli-config-precedence.md` / `ruling-cli-over-env-precedence-and-overlap-logging.md` (recommended); (b) expose only fixed registered keys as CLI flags and leave per-subsystem overrides to `ze.log.<subsystem>` / `system log subsystem` (**requires owner-approved departure from those rulings**) | Approved (2026-12-24): (a) ("ok") |
| C-5 | Consolidation of `resolv`, `resolve`, `resolve.irr`, `resolve.irr.store` alongside `dns` and `dns.server` | (a) Keep `dns`, `dns.server`, `dns.resolv` for DNS/resolv.conf writing and `resolve.irr`, `resolve.irr.store` for non-DNS IRR resolution (recommended); (b) fold IRR under `dns.*` too | Approved (2026-12-24): (a) ("ok") |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `env` CLI override layer + derived flag helper + overlap/scan structs, `ze.config.file` registration, `slogutil.RegisterSubsystem` catalog + `ze.log.source-address` registration, new diagnostic codes, and `system/log` YANG skeleton (while removing `environment/log`), plus failing wiring tests from the Wiring Test table.
   - Tests: `TestCLIAutoDerivedFlagsOverrideEnvAndConfig`, `TestCLIFlagDerivationCollisionPanics`, `TestSystemLogSchemaReplacesEnvironmentLogAndAllowUnknown`, `TestMigrateEnvDropsExaBGPLogCompatibility`
   - Verify: entry points exist and compile cleanly; wiring tests fail on stub behavior before implementation.
2. **Phase: Precedence, Auto-Derived GNU Flags, `ze.config.file`, and Boot-Time Scanner** -- implement `SetCLI` (`CLI > env > config > default`), automatic GNU `--<kebab>` / `--no-<kebab>` parsing in `cmd/ze/ze_core_dispatch.go`, remove `--mcp-token` (`ze_core_start.go`, `flagStartMCPToken`; `ze_core_dispatch.go`, `zeParseGlobalFlags`) in favor of `--mcp-secret` (no alias), mark `ze.managed.token` (`ze_core_dispatch.go`, `MustRegister`) `Secret: true`, secret-flag stderr warning, `resolve.DefaultConfig` honoring `ze.config.file`, overlap detection (`WARN` + `doctor-env-key-overlap`), cross-layer `INFO` logging, schema-driven `ze.<config-path>` resolver (scalars, leaf-lists, lists with sub-leaves), and boot-time scan + doctor checks (`doctor-env-unknown-key`, `doctor-env-non-overridable`). Remove `"lo"+"g"` from `extractSections` and `environment/log` from `claims/allowlist.json`.
   - Tests: `TestCLISecretFlagWarnsWithoutEchoingValue`, `TestEnvOverlapWarnsDotBeatsUnderscoreAndCanonicalBeatsAlias`, `TestConfigPathOverrideDotBeatsUnderscoreAndWarnsOverlap`, `TestConfigPathOverrideListWithSubLeaves`, `TestDefaultConfigFileEnvAndCLIOverride`, `TestBootEnvScanWarnsAndDoctorReportsUnknownAndNonOverridable`
   - Verify: unit tests fail then pass; `ze doctor` reports all four env problem classes and zero warnings for normal cross-layer overrides.
3. **Phase: `system { log { ... } }`, Multi-Host Syslog, Pending Buffer, and `ze.log.source-address`** -- finish `system/log` extractor, subsystem `ze:validate` + `CompleteFn` (no `ze:allow-unknown-fields`), update `register_syslog_zone.go`, remove `default "stdout"` and `ze.log.backend`, extend `LogRing` with `max-entries`/`max-memory`, fault-preserving rotation, and per-host pending cursors, implement multi-host syslog sink with `source-address <ip | auto>`, integrate `ze.log.source-address` in `crashlog` (`crashlog.go` and `seed.go`) under `CLI > env > default`, map `ze.log.color` as process-level override for `stderr/color` and `stdout/color`, and expose `| limit state pending` / `| limit host` + `pending-count` / `dropped-count` in `show log recent`.
   - Tests: `TestCrashlogAndLogSourceAddressPrecedence`, `TestSystemLogMultiHostSyslogBuffersAndFlushesOnOnline`, `TestShowLogRecentPendingBufferAndRotation`
   - Verify: unit tests and `test/parse/system-log-config-and-typo-refusal.ci` / `test/plugin/system-log-multi-host-syslog.ci` pass.
4. **Phase: Subsystem Renames, Self-Registering Catalog, and Plugin Logger Unification** -- register every logger at `init()` with a description, delete `subsystemDescriptions`, rename `bgp.reactor*` -> `bgp*`, `hub.*` -> `daemon*` / `<feature>`, `update-check`/`self-update` -> `update.check`/`update.apply`, consolidate DNS/resolv roots, unify `CanonicalSubsystemName` and `PluginLogger` dot-separated normalization, and update all in-repo configs, `.ci` tests, `test/web/edit-enum-field.wb`, `internal/le/doc/wiring`, and `internal/le/interoplab/bgp/check_peer_stops_reading.go`.
   - Tests: `TestSystemLogSubsystemRejectsTypoAndRemovedReactorName`, `TestShowLogLevelsAndRenamedSubsystems`, `TestPluginLoggerMatchesInternalCanonicalSubsystemName`
   - Verify: `show log levels` and `ze env list` show clean, described names with no `reactor` or `hub.` prefix.
5. **Phase: Drop ExaBGP Log Compatibility and Update Docs** -- delete `internal/exabgp/topics`, remove ExaBGP log-topic/log-env handling in `internal/exabgp/migration/env.go` while keeping `api.ack` and `api.version`, and update all public docs/anchors listed in `### Public Pages` and `Documentation Update Checklist` (including `ai/rules/cli.md`).
   - Tests: `TestMigrateEnvDropsExaBGPLogCompatibility`, `test/exabgp-compat/exabgp-migrate-drops-log-topics.ci`
   - Verify: `git grep internal/exabgp/topics` returns nothing; `./le doc check all` clean (run by main thread).

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-14 has an implementation and test |
| Feature completeness | Every user story reaches its real entry point (`cmd/ze`, `config`, `slogutil`, `doctor`, `log` commands, `exabgp migrate`) |
| Correctness | `CLI > env > config > default` holds everywhere; dot beats underscore; overlap emits `WARN` + doctor code; cross-layer override emits `INFO` only |
| Naming | Derived GNU options are lowercase `--<kebab>`; JSON keys are kebab-case; subsystem names drop `reactor` and `hub.` and use dots for both internal and external plugins |
| Data flow | `internal/core/env` and `internal/core/slogutil` import no `internal/component/*` package; no log setting uses `ze:allow-unknown-fields` |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line; `doctor-env-unknown-key`, `doctor-env-non-overridable`, and `doctor-env-key-overlap` carry `Fix` and match boot `WARN` lines |
| Rule: `ai/rules/no-layering.md` | `environment/log`, `ze.log.backend`, `default "stdout"`, `subsystemDescriptions`, and `internal/exabgp/topics` are deleted rather than kept beside their replacements |
| Rule: `ai/rules/config.md` | Normal config settings stay in their own blocks; `ze.config.file` has no config-file leaf; `ze:help` and `description` declared on every new YANG node |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Auto-derived GNU `--<kebab>` CLI parser with `CLI > env > config > default` | `go test ./internal/core/env/... ./cmd/ze/...` |
| `ze.config.file` and `--config-file` | `go test ./internal/core/paths/... ./internal/core/resolve/...` |
| `ze.<config-path>` resolver + boot scan + 3 new doctor codes | `go test ./internal/component/config/... ./internal/component/doctor/... ./internal/core/diagnostic/...` |
| `system { log { ... } }` with multi-host syslog and bounded buffer; `environment/log` deleted | `git grep "environment/log" -- internal/ cmd/ test/` returns zero active references; `go test ./internal/component/config/system/... ./internal/core/slogutil/... ./internal/plugins/log/...` |
| Self-registering subsystem catalog + clean names + unified plugin logger | `git grep "subsystemDescriptions\|bgp\.reactor" -- internal/ cmd/` returns zero active logger references |
| `internal/exabgp/topics` deleted | `test ! -d internal/exabgp/topics && git grep internal/exabgp/topics` returns empty |
| Public docs updated | `./le doc check all` (main thread) |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Secret exposure in argv | Auto-derived CLI flags for `Secret: true` keys warn on stderr without echoing the value and never appear in `INFO` override logs, `InvalidValues`, or `ze doctor` |
| Secret clearing from OS env | `env.Get` still clears `Secret: true` keys from `/proc/<pid>/environ`; `env.StartupEnviron()` and `ze config validate --limit environment` peek without printing secret values |
| Unbounded memory DoS via offline syslog | `buffer/max-entries` and `buffer/max-memory` enforce hard upper bounds and rotate cleanly when syslog never comes online |
| Dash-leading option injection | GNU parser refuses dash-leading values and stops options at `--` or first non-option operand |
| Named network-instance isolation | `register_syslog_zone.go` refuses any `system/log/syslog/host` link-local zone belonging to a named network instance |
| Arbitrary path via `ze.config.file` | Respect existing file-open permissions and `config.ResolveConfigPath` directory-traversal checks; do not bypass store freeze or privilege drop |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read source in Current Behavior; if misunderstood -> RESEARCH |
| Lint failure | Fix inline; if architectural -> DESIGN |
| Functional test fails | Check AC: wrong AC -> DESIGN, correct AC -> IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- `internal/component/hub/yang/ze-hub-conf.yang` holds the only two `ze:allow-unknown-fields` directives in the repository (`log` and `log/syslog`).
- `internal/exabgp/topics` is imported solely by `internal/exabgp/migration/env.go`.
- `internal/core/env/env.go` already captures `StartupEnviron()` at package init before any `Get()` clears `Secret` keys.
- `internal/core/slogutil/slogutil.go` registers subsystems lazily in `Logger()`/`LazyLogger()`, which would cause false boot-time unknown-key warnings unless switched to `init()` registration.
- `ze.log.source-address` is specified in `spec-outbound-source-address-explicit` (currently Phase 1/8) and is not yet present in source.
- `internal/component/plugin/inprocess.go` (`CanonicalSubsystemName`) converts hyphens to dots for internal plugins, while `slogutil.PluginLogger` keeps raw hyphenated `reg.Name` strings — causing one plugin to have two logger names depending on execution mode.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| `CLI > env > config > default` with auto-derived GNU `--<kebab>` flags | `env > CLI > config`, hand-wired per-setting flags | Owner ruling `ruling-cli-over-env-precedence-and-overlap-logging.md` |
| `WARN` + doctor code on overlapping env keys; `INFO` only on normal cross-layer overrides | Silent dot-wins, warning on CLI-overrides-env | Owner ruling `ruling-cli-over-env-precedence-and-overlap-logging.md` |
| `ze.config.file` env-only beside `ze.config.dir` with `--config-file`, no YANG leaf | Config-file leaf inside `ze.conf`, separate `cli.conf` | Owner ruling `ruling-cli-standard-ze-conf-and-config-file-env.md` |
| `system { log { ... } }` with output sub-blocks, keyed `subsystem` lists, `buffer`, multi-host `syslog` | Keep `environment { log { ... } }`, keep `ze:allow-unknown-fields`, single syslog host | Owner rulings `ruling-syslog-memory-buffer-flush.md`, `ruling-system-log-block-and-subsystem-names.md`, `ruling-syslog-multiple-hosts-no-exabgp-log-compat.md` |
| Extend `LogRing` with byte cap, fault-preserving rotation, and per-host cursors | Separate pending-syslog buffer | Reuses existing `show log recent` ring without doubling memory or adding duplicate code |
| Self-registering `init()` subsystem catalog replacing `subsystemDescriptions` | Expanding hardcoded map | Single source of truth for `show log levels`, validation, completion, `envcatalog`, and boot-time scanner (`ai/rules/principles.md`) |
| Drop `internal/exabgp/topics` and ExaBGP log-env compatibility | Keep topic translation for `ze exabgp migrate` | Owner ruling `ruling-syslog-multiple-hosts-no-exabgp-log-compat.md` |
| Supersede temporary `ze.log.source-address` departure in `spec-outbound-source-address-explicit.md` | Keep separate `env > config` rule for `ze.log.source-address` | One consistent rule across all registered env settings |

## Known Limitations
- DNS hostname resolution for `system log syslog host <hostname>` and `ze.log.destination` through Ze's own DNS client (never `/etc/resolv.conf`) is implemented by `plan/release/fixes/spec-names-never-through-resolv-conf.md`, which depends on this spec.
- Local CLI DNS configuration bootstrap from host DNS (importing into standard `ze.conf`) is owned by `plan/release/fixes/spec-names-never-through-resolv-conf.md` (this spec provides `ze.config.file` / `--config-file` and `ze.system.name-server` override support that it builds on).
- Option A (`source-address listener` / `source-listener`) applies only to `service dns-resolver`, `environment mcp`, and `l2tp auth radius` (owned by `spec-outbound-source-address-explicit`), not to syslog.
- Default `buffer/max-entries` (`4096`) and `buffer/max-memory` (`8388608` bytes = 8 MiB) are agent-selected initial bounds inside the schema ranges and can be adjusted during review.

## RFC Documentation (Scope: protocol)
N-A: `Scope` is `config`, not `protocol`. Syslog framing keeps Go's standard syslog priority/severity encoding (`RFC 3164` / `RFC 5424` compatible collector input), and `environment/log/destination` removing `default "stdout"` aligns with `RFC 7950 Section 7.6.4` (default value when absent).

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
- [ ] Required Reading carries `-> Decision:` / `-> Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test (N-A when Scope is tooling or docs, which delete that section)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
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

---

## Implementation Summary

### What Was Implemented
- **Precedence & auto-derived GNU CLI flags (`internal/core/env/cli_layer.go`, `env.go`, `registry.go`, `cmd/ze/ze_core_dispatch.go`, `ze_core_start.go`, `ze_core_usage.go`):** Added highest-precedence CLI override layer (`CLI > env > config > default`), automatic `--<kebab>` / `--no-<kebab>` derivation from `env.AllEntries()` plus dynamic `--log-<subsystem>` (including dot-separated parent prefixes) from `slogutil.RegisteredSubsystems()`, declared `CLIAliases` for the 7 approved non-banned short flags (`--server`, `--name`, `--token`, `--connect-timeout`, `--chaos-seed`, `--chaos-rate`, `--color`/`--no-color`), removed `--mcp-token` outright in favor of `--mcp-secret`, marked `ze.managed.token` `Secret: true`, added stderr warning on `Secret: true` argv usage without echoing values, enforced GNU option syntax (no single-dash long options, refuse dash-leading values, stop at `--`/first operand), and logged cross-layer overrides at `INFO` only.
- **Default config file selector (`internal/core/paths/paths.go`, `internal/core/resolve/resolve.go`):** Registered env-only `ze.config.file` (`--config-file`) with no YANG leaf, honoring `-f`/positional > `--config-file` > `ze.config.file` > `meta/instance/name` > `ze.conf`.
- **Schema-driven `ze.<config-path>` overrides & boot-time env scan (`internal/component/config/config_path_override.go`, `apply_env.go`, `environment.go`, `loader.go`, `internal/core/diagnostic/codes_plugin_infra.go`, `internal/component/doctor/checks_env_values.go`):** Implemented `ApplyConfigPathOverrides` and `ScanEnvironmentFindings` covering scalar leaves, leaf-lists, presence flags, and comma-separated list-with-sub-leaves syntax (`ze.system.log.syslog.host`, `ze.system.name-server`); propagated winning `system/log/*` config-path/CLI overrides into the active `env` layer; registered `doctor-env-unknown-key`, `doctor-env-non-overridable`, and `doctor-env-key-overlap`; emitted `WARN` + doctor code on unknown/non-overridable/overlapping env keys (dotted beats underscore, canonical beats alias).
- **`system { log { ... } }` replacing `environment { log { ... } }` (`internal/component/config/system/yang/ze-system-conf.yang`, `internal/component/hub/yang/ze-hub-conf.yang`, `internal/component/config/system_log.go`, `register_syslog_zone.go`, `validators_register.go`, `internal/component/config/claims/allowlist.json`, `internal/core/slogutil/system_config.go`, `syslog.go`, `ring.go`, `slogutil.go`, `color.go`, `internal/core/crashlog/`):** Removed `environment/log`, both `ze:allow-unknown-fields` directives, `ze.log.backend`, and `default "stdout"`; added `system/log` with `level`, `relay`, keyed `subsystem` list, `buffer/{max-entries,max-memory}`, `stderr`, `stdout`, `kmsg`, and `syslog` (`local`, `socket`, multi-host `host` with mandatory `source-address <ip | auto>` and optional per-host `facility`); extended `LogRing` with byte cap, fault-preserving rotation, and per-host pending cursors; implemented multi-host syslog dispatcher with retry/flush and clean `StopSyslogDispatcher()` shutdown; registered `ze.log.source-address` and wired it into `crashlog` under `CLI > env > default`; exposed `| limit state pending`, `| limit host`, `pending-count`, and `dropped-count` in `show log recent`.
- **Self-registering subsystem catalog, canonical renames, and unified plugin logger (`internal/core/slogutil/register.go`, `slogutil.go`, `internal/component/plugin/inprocess.go`, `registry/registry.go`, `internal/component/bgp/reactor/`, `cmd/ze/hub/`, `internal/plugins/log/cmd/`, `internal/le/doc/wiring/`):** Replaced the hardcoded `subsystemDescriptions` map with `init()` `RegisterSubsystem` / `LazyLoggerWithDesc`; renamed `bgp.reactor*` -> `bgp*`, `hub.*` -> `daemon.*`/`<feature>`, `update-check`/`self-update` -> `update.check`/`update.apply`, consolidated `dns`/`dns.server`/`dns.resolv` and `resolve.irr*`; unified `CanonicalSubsystemName` and `PluginLogger` dot-separated normalization; converted all in-repo configs, `.ci`/`.wb` tests, appliance configs, and interop checkers.
- **Drop ExaBGP logging compatibility (`internal/exabgp/migration/env.go`, `remove internal/exabgp/topics/topics.go`, `feature-gates.txt`):** Deleted `internal/exabgp/topics` (queued via Commit A `remove`) and changed `ze exabgp migrate --env` to emit `# log.<key> = <value> -- no longer supported` while keeping `api.ack` and `api.version`.

### Bugs Found/Fixed
- **Review Gate Run 1 `code-1` (BLOCKER):** `cmd/ze/hub/main.go` (`runYANGConfig`) called `PublishEnvironment` before `ApplyConfigPathOverrides` without re-publishing, so `ze.system.log.*` / `--system-log-*` overrides had no effect on `ze start`. Fixed by re-calling `zeconfig.PublishEnvironment(loadResult.Tree)` right after `ApplyConfigPathOverrides`; covered by `TestCLISystemLogLevelAndDottedOverrideBeatUnderscoreShortEnv` (`internal/component/config/config_path_override_test.go`).
- **Review Gate Run 1 `code-2` (BLOCKER):** `internal/component/config/config_path_override.go` wrote `system/log/*` overrides only to `Tree`, allowing OS env `ZE_LOG` to beat CLI `--system-log-level` and dotted `ze.system.log.level`. Fixed via `linkedEnvKeyForConfigPath` + `propagateWinningConfigPathToEnv`; covered by `TestCLISystemLogLevelAndDottedOverrideBeatUnderscoreShortEnv`.
- **Review Gate Run 1 `code-3` (ISSUE):** `cmd/ze/hub/main.go` (`runYANGConfig`) never called `defer slogutil.StopSyslogDispatcher()`. Fixed by adding the deferred cleanup on daemon exit.
- **Review Gate Run 1 `code-4` (ISSUE):** `cmd/ze/ze_core_dispatch.go` (`addLogSubsystemFlags`) only derived `--log-<leaf>` and missed parent prefixes such as `--log-bgp-filter`. Fixed by deriving every dot-separated prefix; covered by `TestParentPrefixLogSubsystemCLIFlag` (`cmd/ze/cli_auto_flags_test.go`).
- **Review Gate Run 1 `code-5` (ISSUE):** Cleaned up 3 stale comments mentioning removed `ze.log.backend`, removed dead exported symbols (`LookupEntry`, `CLIOverrides`, `ScanEnviron`, `WritePriority`), unexported package-internal helpers (`clearCrossLayerOverrides`, `logSubsystemValidator`, `isKnownSubsystem`, `flushNow`, and `ring.go` cursor methods), and updated 3 doc source anchors (`docs/architecture/config/environment.md`, `docs/guide/logging.md`, `docs/architecture/diagnostics/production-diagnostics.md`).

### Documentation Updates
- **Departed pages updated (all 4 + Note 5):** `docs/architecture/config/environment.md`, `docs/architecture/config/environment-block.md`, `docs/guide/logging.md`, `ai/rules/cli.md` (and `ai/rules/points/cli/...`), plus `docs/architecture/cli/command-namespacing.md` Note 5 (already landed on HEAD in `e494c93d32` alongside `docs/architecture/config/syntax.md`).
- **Architecture, guide, and rule docs updated:** `docs/architecture/{aaa-tacacs,api/commands,api/process-protocol,config/yang-config-design,diagnostics/crash-capture,diagnostics/production-diagnostics,doctor-and-health-checks,exabgp-bridge,mcp/overview,testing/ci-format,testing/interop,wire/messages}.md`, `docs/contributing/mcp-client-verification.md`, `docs/exabgp/exabgp-migration.md`, `docs/features/ai-first.md`, `docs/functional-tests.md`, `docs/guide/{appliance,authentication,bgp-policy,cli,command-reference,configuration,debugging-tools,environment-variables,fleet-config,health-checks,lifecycle,logging,mcp/overview,mcp/remote-access,mpls,operations,quickstart}.md`, `ai/rules/go-standards.md`, `internal/exabgp/README.md`, `website/quality/{functional-ci,verify-debugging}.md`.
- **`./le doc check all`:** 35 rules fresh and round-trip identical, 588 YANG commands validated, 4979 config nodes valid help shape, 3242 digest anchors resolve (two expected transient notices until rebuild/commit: `catalog.go` `show log levels` column-orders needs rebuilt `./le`, and `internal/exabgp/topics` stays on disk until Commit A `remove`).
- **Public pages & fragment (`website/changes/fragments/env-cli-layering-and-system-log.md`):**
  - `feature: configuration` (`features/configuration.md` -> `docs/features/configuration.md`, verified still accurate -> `checked`).
  - `pages:` lists all 23 published `docs/` and `website/` pages updated in Commit A.
  - `compare: none: website/compare/bgp.md and website/compare/nos.md remain accurate against their 2026-12-21 snapshot` (verified `newSyslogHandler` anchor still resolves in `internal/core/slogutil/syslog.go`).
  - `checked: docs/features/configuration.md, website/compare/bgp.md, website/compare/nos.md, website/project/index.md, website/quality/quality.md, website/use-cases/appliance-lifecycle/index.md, website/use-cases/exabgp-migration/index.md, website/use-cases/fleet-management/index.md` (every page read against the change).
- **Wiki pages:** Pages following `docs/guide/{logging,configuration,environment-variables,appliance,operations,debugging-tools,command-reference}.md` remain behind until the next `/ze-doc-update` wiki sync (live `wiki=` printed by `./le commit create` in the main thread; `../wiki` is outside the subagent sandbox).

### Deviations from Plan
- **Functional test suite directories:** The spec's Functional Tests table named `test/cli/{cli-auto-flags-and-precedence,env-scan-overlap-and-unknown}.ci` and `test/exabgp-compat/exabgp-migrate-drops-log-topics.ci`, neither of which is a registered functional suite directory in `internal/le/test/functional/suites.go`. Those three tests were placed in the actual suites `test/ui/cli-auto-flags-and-precedence.ci`, `test/ui/env-scan-overlap-and-unknown.ci`, and `test/parse/exabgp-migrate-drops-log-topics.ci`.
- **Two docs already committed on HEAD:** `docs/architecture/cli/command-namespacing.md` (Note 5) and `docs/architecture/config/syntax.md` (`system log syslog host`) were already committed to `main` in `e494c93d32` while sharing the checkout and match our Phase 5 edits on HEAD.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `cmd/ze/hub/main.go` ran `PublishEnvironment` before `ApplyConfigPathOverrides`, so `ze.system.log.*` / `--system-log-*` had no effect on `ze start` | `PublishEnvironment` must run again after `ApplyConfigPathOverrides` mutates `loadResult.Tree` | Review Gate Run 1 (`code-1`) | Added `zeconfig.PublishEnvironment(loadResult.Tree)` after `ApplyConfigPathOverrides` and regression test |
| approach | `config_path_override.go` wrote `system/log/*` overrides only to `Tree`, allowing OS env `ZE_LOG` to override CLI `--system-log-level` and dotted `ze.system.log.level` | `slogutil.applyLogSetting` checks `env` ahead of config tree, so winning `system/log/*` config-path overrides must also propagate into the `env` CLI/env layer | Review Gate Run 1 (`code-2`) | Added `linkedEnvKeyForConfigPath` + `propagateWinningConfigPathToEnv` and regression test |
| approach | `addLogSubsystemFlags` in `cmd/ze/ze_core_dispatch.go` derived only leaf `--log-<subsystem>` flags | Dot-separated parent prefixes like `--log-bgp-filter` are also valid subsystem filters | Review Gate Run 1 (`code-4`) | Derived every dot-separated parent prefix in `addLogSubsystemFlags` and added `TestParentPrefixLogSubsystemCLIFlag` |
| approach | `cmd/ze/hub/main.go` did not defer `slogutil.StopSyslogDispatcher()` on exit | Background syslog dispatcher goroutine should be stopped cleanly on daemon shutdown | Review Gate Run 1 (`code-3`) + `./le repo check` | Added `defer slogutil.StopSyslogDispatcher()` in `runYANGConfig` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. Precedence (`CLI > env > config > default`), auto-derived GNU `--<kebab>` CLI flags, `ze.config.file` / `--config-file` | Done | `internal/core/env/cli_layer.go`, `env.go`, `cmd/ze/ze_core_dispatch.go`, `internal/core/paths/paths.go`, `internal/core/resolve/resolve.go` | Includes `--no-<kebab>`, 7 `CLIAliases`, `--mcp-token` removal, secret warning |
| 2. Schema-driven `ze.<config-path>` overrides & boot-time `ze.*`/`ZE_*` scan + 3 doctor codes | Done | `internal/component/config/config_path_override.go`, `internal/component/doctor/checks_env_values.go`, `internal/core/diagnostic/codes_plugin_infra.go`, `cmd/ze/hub/main.go` | Scalars, leaf-lists, presence flags, list-with-sub-leaves; `WARN` + doctor on unknown/non-overridable/overlap; `INFO` on cross-layer |
| 3. `system { log { ... } }` replacing `environment { log { ... } }`, multi-host syslog, bounded pending buffer | Done | `internal/component/config/system/yang/ze-system-conf.yang`, `internal/component/hub/yang/ze-hub-conf.yang`, `internal/component/config/system_log.go`, `internal/core/slogutil/{system_config,syslog,ring}.go`, `internal/plugins/log/cmd/handlers.go` | Removed `environment/log`, `ze:allow-unknown-fields`, `ze.log.backend`, `default "stdout"` |
| 4. Self-registering subsystem catalog, clean names, unified dot-separated plugin logger | Done | `internal/core/slogutil/{register,slogutil}.go`, `internal/component/plugin/{inprocess,registry/registry}.go`, `internal/component/bgp/reactor/`, `cmd/ze/hub/` | Deleted `subsystemDescriptions`; AST test enforces A-3 |
| 5. Drop ExaBGP logging compatibility & `internal/exabgp/topics` | Done | `internal/exabgp/migration/env.go`, `internal/exabgp/topics/topics.go` (Commit A `remove`) | `api.ack` and `api.version` preserved |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestCLIAutoDerivedFlagsOverrideEnvAndConfig`, `TestCLISystemLogLevelAndDottedOverrideBeatUnderscoreShortEnv`, `test/ui/cli-auto-flags-and-precedence.ci` | `CLI > env > config > default` across registered env keys and `system/log/*` |
| AC-2 | Done | `TestCLIAutoDerivedFlagsOverrideEnvAndConfig`, `TestCLIFlagDerivationCollisionPanics`, `TestAllRegisteredEnvEntriesDeriveUniqueCLIFlags`, `TestParentPrefixLogSubsystemCLIFlag` | Automatic `--<kebab>`, `--no-<kebab>`, dynamic `--log-<subsystem>`, collision panic |
| AC-3 | Done | `TestConfigPathOverrideDotBeatsUnderscoreAndWarnsOverlap`, `test/ui/cli-auto-flags-and-precedence.ci` | `ze.system.dns.timeout` overrides config with `INFO` log, zero `WARN`/doctor |
| AC-4 | Done | `TestEnvOverlapWarnsDotBeatsUnderscoreAndCanonicalBeatsAlias`, `TestConfigPathOverrideDotBeatsUnderscoreAndWarnsOverlap`, `test/ui/env-scan-overlap-and-unknown.ci` | Dot > underscore, canonical > alias, `WARN` + `doctor-env-key-overlap`; parent/child not overlap |
| AC-5 | Done | `TestConfigPathOverrideListWithSubLeaves` (`internal/component/config/config_path_override_test.go`) | Comma-separated structured list entries for `ze.system.log.syslog.host` and `ze.system.name-server` |
| AC-6 | Done | `TestDefaultConfigFileEnvAndCLIOverride` (`internal/core/resolve/config_file_test.go`), `test/ui/cli-auto-flags-and-precedence.ci` | `-f` > `--config-file` > `ze.config.file` > `meta/instance/name` > `ze.conf`; no YANG leaf |
| AC-7 | Done | `TestBootEnvScanWarnsAndDoctorReportsUnknownAndNonOverridable` (`internal/component/doctor/env_scan_doctor_test.go`), `test/ui/env-scan-overlap-and-unknown.ci` | `doctor-env-unknown-key`, `doctor-env-non-overridable`, suggestions, `le.*` ignored |
| AC-8 | Done | `TestCrashlogAndLogSourceAddressPrecedence` (`internal/core/crashlog/source_precedence_test.go`) | `--log-source-address`, `--log-destination`, `CLI > env > default`, `<ip | auto>` only |
| AC-9 | Done | `TestSystemLogSchemaReplacesEnvironmentLogAndAllowUnknown`, `TestSystemLogMultiHostSyslogBuffersAndFlushesOnOnline`, `test/parse/system-log-config-and-typo-refusal.ci`, `test/plugin/system-log-multi-host-syslog.ci` | Full `system/log` tree, multi-host syslog, `environment/log` refused |
| AC-10 | Done | `TestSystemLogSubsystemRejectsTypoAndRemovedReactorName`, `test/parse/system-log-config-and-typo-refusal.ci`, `test/ui/cli-completion-env-log.ci` | Refuses `bgp.reator` / `bgp.reactor` with `did you mean`, completion from catalog |
| AC-11 | Done | `TestSystemLogMultiHostSyslogBuffersAndFlushesOnOnline`, `TestShowLogRecentPendingBufferAndRotation`, `test/plugin/system-log-multi-host-syslog.ci` | Offline buffering, fault-preserving rotation, `show log recent | limit state pending | limit host` |
| AC-12 | Done | `TestShowLogLevelsAndRenamedSubsystems`, `TestEveryProductionLoggerIsRegisteredInStartupCatalog`, `test/ui/cli-env-get-log-subsystem.ci` | `bgp*`, `daemon*`, `update.*`, `dns*` names with descriptions from `init()` catalog |
| AC-13 | Done | `TestPluginLoggerMatchesInternalCanonicalSubsystemName` (`internal/core/slogutil/plugin_logger_canonical_test.go`) | Unified dot-separated canonical names in both in-process and external plugin modes |
| AC-14 | Done | `TestMigrateEnvDropsExaBGPLogCompatibility` (`internal/exabgp/migration/env_log_drop_wiring_test.go`), `test/parse/exabgp-migrate-drops-log-topics.ci` | `log.*` emits unsupported comments; `api.ack`/`api.version` kept; `internal/exabgp/topics` removed |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestCLIAutoDerivedFlagsOverrideEnvAndConfig` | Done | `cmd/ze/cli_auto_flags_wiring_test.go` | Verified in main thread |
| `TestCLIFlagDerivationCollisionPanics` | Done | `internal/core/env/cli_flags_wiring_test.go` | Verified in main thread |
| `TestCLISecretFlagWarnsWithoutEchoingValue` | Done | `cmd/ze/cli_auto_flags_test.go` | Verified in main thread |
| `TestEnvOverlapWarnsDotBeatsUnderscoreAndCanonicalBeatsAlias` | Done | `internal/core/env/cli_layer_test.go` | Verified in main thread |
| `TestConfigPathOverrideDotBeatsUnderscoreAndWarnsOverlap` | Done | `internal/component/config/config_path_override_test.go` | Verified in main thread |
| `TestConfigPathOverrideListWithSubLeaves` | Done | `internal/component/config/config_path_override_test.go` | Verified in main thread |
| `TestDefaultConfigFileEnvAndCLIOverride` | Done | `internal/core/resolve/config_file_test.go` | Verified in main thread |
| `TestBootEnvScanWarnsAndDoctorReportsUnknownAndNonOverridable` | Done | `internal/component/doctor/env_scan_doctor_test.go` | Verified in main thread |
| `TestCrashlogAndLogSourceAddressPrecedence` | Done | `internal/core/crashlog/source_precedence_test.go` | Verified in main thread |
| `TestSystemLogSchemaReplacesEnvironmentLogAndAllowUnknown` | Done | `internal/component/config/infra/system_log_schema_wiring_test.go` | Verified in main thread |
| `TestSystemLogSubsystemRejectsTypoAndRemovedReactorName` | Done | `internal/component/config/infra/system_log_subsystem_catalog_test.go` | Verified in main thread |
| `TestSystemLogMultiHostSyslogBuffersAndFlushesOnOnline` | Done | `internal/core/slogutil/syslog_multihost_test.go` | Verified in main thread |
| `TestShowLogRecentPendingBufferAndRotation` | Done | `internal/plugins/log/cmd/pending_buffer_test.go` | Verified in main thread |
| `TestShowLogLevelsAndRenamedSubsystems` | Done | `internal/plugins/log/cmd/levels_catalog_test.go` | Verified in main thread |
| `TestPluginLoggerMatchesInternalCanonicalSubsystemName` | Done | `internal/core/slogutil/plugin_logger_canonical_test.go` | Verified in main thread |
| `TestMigrateEnvDropsExaBGPLogCompatibility` | Done | `internal/exabgp/migration/env_log_drop_wiring_test.go` | Verified in main thread |
| Boundary tests (`max-entries` 63/64/1048576/1048577, `max-memory` 65535/65536/268435456/268435457, `port` 0/1/65535/65536) | Done | `internal/component/config/infra/system_log_schema_wiring_test.go` | Verified in main thread |
| Run 1 & Run 2 fix regression tests (`TestCLISystemLogLevelAndDottedOverrideBeatUnderscoreShortEnv` incl. non-overlapping `ZE_SYSTEM_LOG_LEVEL` & `ZE_BGP_OPENWAIT` overlap subtests, `TestParentPrefixLogSubsystemCLIFlag`) | Done | `internal/component/config/config_path_override_test.go`, `cmd/ze/cli_auto_flags_test.go` | Verified PASS in main thread |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/env/{cli_layer,env,registry,invalid}.go` | Done | CLI layer, auto-derivation, overlap tracking, startup scan |
| `internal/core/paths/paths.go`, `internal/core/resolve/resolve.go` | Done | `ze.config.file` registration and precedence |
| `internal/core/envcatalog/catalog.go`, `internal/core/diagnostic/codes_plugin_infra.go` | Done | Catalog integration and 3 new doctor codes |
| `internal/core/slogutil/{register,system_config,slogutil,syslog,ring,color,debug}.go`, `internal/core/crashlog/` | Done | Self-registering catalog, multi-host syslog, bounded pending `LogRing`, `ze.log.source-address` |
| `internal/component/config/{config_path_override,system_log,apply_env,environment,loader,register_syslog_zone,validators_register}.go`, `system/yang/ze-system-conf.yang`, `hub/yang/ze-hub-conf.yang` | Done | `system/log` schema, `ze.<config-path>` overlay, `environment/log` removed |
| `internal/component/doctor/checks_env_values.go`, `internal/component/plugin/{inprocess,registry/registry}.go`, `internal/plugins/log/cmd/{handlers,register}.go`, `internal/plugins/log/yang/ze-log-cmd.yang` | Done | Doctor checks, unified plugin logger, log commands |
| `internal/exabgp/migration/env.go`, `internal/exabgp/topics/topics.go` (removed) | Done | ExaBGP log compatibility dropped; `topics.go` removed in Commit A |
| `cmd/ze/{ze_core_dispatch,ze_core_start,ze_core_usage,dispatch}.go`, `cmd/ze/hub/` | Done | Generic GNU flag parser, boot scan, `hub.*` renames, `PublishEnvironment` ordering, `StopSyslogDispatcher` |
| Functional `.ci` tests (`test/ui/{cli-auto-flags-and-precedence,env-scan-overlap-and-unknown,cli-completion-env-log}.ci`, `test/parse/{system-log-config-and-typo-refusal,log-color-config,exabgp-migrate-drops-log-topics}.ci`, `test/plugin/system-log-multi-host-syslog.ci`) | Changed (suite paths) | Placed in registered suites `test/ui/` and `test/parse/` (see Deviations) |

### Audit Summary
- **Total items:** 47 (5 Task goals + 14 ACs + 18 TDD/boundary/regression test groups + 10 file groups)
- **Done:** 46
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (functional test suite directory paths recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| 1. Strict `CLI > env > config > default` precedence, auto-derived GNU `--<kebab>` options, and `ze.config.file` / `--config-file` | Unit + functional `.ci` | `TestCLIAutoDerivedFlagsOverrideEnvAndConfig`, `TestAllRegisteredEnvEntriesDeriveUniqueCLIFlags`, `TestDefaultConfigFileEnvAndCLIOverride`, `TestCLISystemLogLevelAndDottedOverrideBeatUnderscoreShortEnv`, `test/ui/cli-auto-flags-and-precedence.ci` |
| 2. Schema-driven `ze.<config-path>` overrides and boot-time scan with `WARN` + 3 doctor codes (`INFO` on normal cross-layer overrides) | Unit + functional `.ci` | `TestConfigPathOverrideDotBeatsUnderscoreAndWarnsOverlap`, `TestConfigPathOverrideListWithSubLeaves`, `TestBootEnvScanWarnsAndDoctorReportsUnknownAndNonOverridable`, `test/ui/env-scan-overlap-and-unknown.ci` |
| 3. `system { log { ... } }` replacing `environment { log { ... } }`, multi-host syslog with `source-address <ip \| auto>`, and bounded pending buffer | Unit + functional `.ci` | `TestSystemLogSchemaReplacesEnvironmentLogAndAllowUnknown`, `TestSystemLogMultiHostSyslogBuffersAndFlushesOnOnline`, `TestShowLogRecentPendingBufferAndRotation`, `test/parse/system-log-config-and-typo-refusal.ci`, `test/plugin/system-log-multi-host-syslog.ci` |
| 4. Self-registering subsystem catalog, clean operator-facing names (`bgp*`, `daemon*`, `update.*`, `dns*`), unified dot-separated plugin logger | Unit + AST scan + functional `.ci` | `TestEveryProductionLoggerIsRegisteredInStartupCatalog`, `TestShowLogLevelsAndRenamedSubsystems`, `TestPluginLoggerMatchesInternalCanonicalSubsystemName`, `test/ui/cli-completion-env-log.ci`, `test/ui/cli-env-get-log-subsystem.ci` |
| 5. Drop ExaBGP logging compatibility and delete `internal/exabgp/topics` | Unit + functional `.ci` + grep | `TestMigrateEnvDropsExaBGPLogCompatibility`, `test/parse/exabgp-migrate-drops-log-topics.ci`, `git grep internal/exabgp/topics -- internal/ cmd/` returns 0 matches |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| DNS hostname resolution for `system log syslog host <hostname>` and `ze.log.destination` through Ze's own DNS client (never `/etc/resolv.conf`) | Explicitly out of scope for this spec per `## Known Limitations`; this spec provides the `system/log/syslog/host` schema and bounded pending buffer that the DNS spec builds on | `plan/release/fixes/spec-names-never-through-resolv-conf.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/env-cli-layering-and-system-log-e1135a79-645d-4d21-b594-51ad762000b7.md` (497 files, `verdict=clean`) |
| `./le spec review check` | `review_gate: OK (429 code files, clean, hashes match tmp/review/env-cli-layering-and-system-log-e1135a79-645d-4d21-b594-51ad762000b7.md)` |
| Rounds | 5 |
| Reviewer lenses used | logic+wiring, design-documents, security+edge-cases, ze-style, spec-completeness (`/ze-review` + `/ze-review-spec`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | BLOCKER | `runYANGConfig` called `zeconfig.PublishEnvironment(loadResult.Tree)` before `zeconfig.ApplyConfigPathOverrides(loadResult.Tree, nil)` and never re-published, so `ze.system.log.*` / `--system-log-*` overrides did not take effect on `ze start` | `cmd/ze/hub/main.go`, `runYANGConfig` | Added `zeconfig.PublishEnvironment(loadResult.Tree)` immediately after `ApplyConfigPathOverrides`; added `TestCLISystemLogLevelAndDottedOverrideBeatUnderscoreShortEnv` |
| code-2 | BLOCKER | `classifyAndApplySchemaNode` / `applyLogSubsystemToTree` wrote `system/log/*` overrides only to `Tree`, allowing OS env `ZE_LOG` to override CLI `--system-log-level` (AC-1) and dotted `ze.system.log.level` (AC-4) | `internal/component/config/config_path_override.go`, `classifyAndApplySchemaNode` | Added `linkedEnvKeyForConfigPath` and `propagateWinningConfigPathToEnv` so winning `system/log/*` overrides update the `env` CLI/env layer; covered by `TestCLISystemLogLevelAndDottedOverrideBeatUnderscoreShortEnv` |
| code-3 | ISSUE | `runYANGConfig` never deferred `slogutil.StopSyslogDispatcher()` on daemon exit | `cmd/ze/hub/main.go`, `runYANGConfig` | Added `defer slogutil.StopSyslogDispatcher()` in `runYANGConfig` |
| code-4 | ISSUE | `addLogSubsystemFlags` derived only leaf `--log-<subsystem>` flags and omitted dot-separated parent prefixes (e.g. `--log-bgp-filter`) | `cmd/ze/ze_core_dispatch.go`, `addLogSubsystemFlags` | Looped `parts[:i]` in `addLogSubsystemFlags`; added `TestParentPrefixLogSubsystemCLIFlag` (`cmd/ze/cli_auto_flags_test.go`) |
| code-5 | ISSUE | Stale `ze.log.backend` comments, dead exported symbols (`LookupEntry`, `CLIOverrides`, `ScanEnviron`, `WritePriority`), over-exported package-internal helpers (`clearCrossLayerOverrides`, `logSubsystemValidator`, `isKnownSubsystem`, `flushNow`, `ring.go` cursor methods), and 3 doc source anchors referencing removed/unexported names | `internal/core/env/{registry,cli_layer}.go`, `internal/core/slogutil/{slogutil,syslog,ring}.go`, `internal/component/config/{system_log,validators_register}.go`, `internal/test/runner/{runner_exec,runner_validate}.go`, `docs/{architecture/config/environment,guide/logging,architecture/diagnostics/production-diagnostics}.md` | Cleaned comments, removed dead exports, unexported internal helpers, updated `ring_memory_test.go` / `syslog_multihost_test.go` and the 3 doc anchors; `./le go style check` clean |

### Run 2
| # | Severity | Finding | Location |
|---|----------|---------|----------|
| code-1 | BLOCKER | Premature `zeconfig.PublishEnvironment(loadResult.Tree)` in `runYANGConfig` ran before `ApplyConfigPathOverrides`, writing pre-override `ze.log` / `environment/*` values into `env` so subsequent `ApplyConfigPathOverrides` + `PublishEnvironment` could not overwrite them | `cmd/ze/hub/main.go`, `runYANGConfig` |
| code-2 | BLOCKER | `detectRegisteredLogPathOverlaps` only checked the 3 `system/log` pairs and missed `envPlumbingTable` (`ze.bgp.openwait` <-> `ze.environment.bgp.openwait`, `ze.user` <-> `ze.environment.daemon.user`, etc.); `propagateWinningConfigPathToEnv` also gated env-layer propagation on `beatShorthand` instead of propagating any non-shadowed env override | `internal/component/config/config_path_override.go`, `detectRegisteredLogPathOverlaps`, `propagateWinningConfigPathToEnv` |
| code-5 | ISSUE | Unexporting `logSubsystemValidator` broke `TestSystemLogSchemaReplacesEnvironmentLogAndAllowUnknown` (`internal/component/config/infra/system_log_schema_wiring_test.go`); `docs/architecture/config/environment.md` still cited removed `claimSpellings` instead of `validateSpellings`/`recordSpellings` | `internal/component/config/{system_log,validators_register}.go`, `docs/architecture/config/environment.md` |
| r2-1 | ISSUE | News fragment named nonexistent `--config`/`--log-level` hand-wired flags, omitted `stdout`, claimed nonexistent `transport`/per-host `level` on `system log syslog host`, and attributed pending syslog stats to `show log levels` instead of `show log recent` | `website/changes/fragments/env-cli-layering-and-system-log.md` |

### Fixes applied (after Run 2)
| # | Severity | Fix | Location |
|---|----------|-----|----------|
| code-1 | BLOCKER | Removed premature `zeconfig.PublishEnvironment(loadResult.Tree)` before `applyEvolutions`; root-drop check now reads `privilege.DropConfigFromEnv()` and falls back to `zeconfig.ExtractEnvironment(loadResult.Tree)["daemon"]["user"]` without mutating `env`/`slogutil`, so `PublishEnvironment` runs once after `ApplyConfigPathOverrides` | `cmd/ze/hub/main.go`, `runYANGConfig` |
| code-2 | BLOCKER | Generalized `detectRegisteredConfigPathOverlaps` to check both the 3 `system/log` pairs and every `envPlumbingTable` mapping via shared `envPlumbingConfigKey`; simplified `propagateWinningConfigPathToEnv` so non-shadowed CLI and registered OS env config-path overrides always propagate to their linked shorthand key; added regression tests for non-overlapping `ZE_SYSTEM_LOG_LEVEL=debug` and `ZE_BGP_OPENWAIT=60` + `ze.environment.bgp.openwait=30` | `internal/component/config/{config_path_override,config_path_override_test}.go` |
| code-5 | ISSUE | Re-exported `LogSubsystemValidator` (updating `validators_register.go` and `docs/guide/logging.md` anchor) so `system_log_schema_wiring_test.go` compiles; updated `docs/architecture/config/environment.md` and `internal/core/env/registry.go` comment from `claimSpellings` to `validateSpellings`/`recordSpellings` | `internal/component/config/{system_log,validators_register}.go`, `internal/core/env/registry.go`, `docs/architecture/config/environment.md`, `docs/guide/logging.md` |
| r2-1 | ISSUE | Fixed all 4 news fragment inaccuracies: `-f` and `-d`/`--debug`, all 4 output containers (`stderr`, `stdout`, `kmsg`, `syslog`), exact `system log syslog host` leaves (`address`, `port`, mandatory `source-address`, optional `facility`), and exact `show log levels` vs `show log recent` contracts | `website/changes/fragments/env-cli-layering-and-system-log.md` |

### Run 3
Independent `ze-read` reviewer (`c986e0d9-cde0-404f-a625-1ea302da9b63`) verified all Run 2 fixes (`code-1`, `code-2`, `code-5`, `r2-1`) against producing code, tests, docs, and news fragment: **CLEAN — 0 BLOCKER, 0 ISSUE, 0 NOTE**. Scoped unit tests, lint (0 issues on macOS and `GOOS=linux`), and all promoted/updated `.ci` functional tests passed in the main thread.

### Run 4 & Run 5
Commit-gate checks surfaced 25 sites across 13 Go files (1 `operator-error` refusal in `internal/plugins/log/cmd/handlers.go`, 6 `error-inventory` stderr prints in `cmd/ze` and `cmd/ze/hub/main.go`, 17 renamed-logger `doctor-coverage` sites) plus 2 stale RFC9234-4.1 discrimination records (`RFC9234-4.1-1.json`, `RFC9234-4.1-2.json`, re-recorded by the main thread). Independent `ze-read` reviewer (`c986e0d9-cde0-404f-a625-1ea302da9b63`) Run 4 flagged 1 ISSUE (`r4-1`: `opererr.Wrap` in `cmd/ze/hub/main.go` passed `bootUsersErr.Error()` as `why`), fixed to static prose (`"Ze could not load local authentication accounts for startup"`), and verified **Run 5: CLEAN — 0 BLOCKER, 0 ISSUE**. Scoped unit tests (`internal/plugins/log/cmd`, `cmd/ze`, `internal/component/config/system`, `cmd/ze/hub`) and lint passed in the main thread.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `cmd/ze/cli_auto_flags_test.go`, `cmd/ze/cli_auto_flags_wiring_test.go` | Yes | `ls -1` verified on 2026-12-25 |
| `internal/core/env/{cli_layer.go,cli_layer_test.go,cli_flags_wiring_test.go}` | Yes | `ls -1` verified on 2026-12-25 |
| `internal/core/resolve/config_file_test.go`, `internal/core/crashlog/source_precedence_test.go` | Yes | `ls -1` verified on 2026-12-25 |
| `internal/core/slogutil/{register.go,system_config.go,ring_memory_test.go,syslog_multihost_test.go,plugin_logger_canonical_test.go}` | Yes | `ls -1` verified on 2026-12-25 |
| `internal/component/config/{config_path_override.go,config_path_override_test.go,system_log.go}`, `internal/component/config/infra/{system_log_schema_wiring_test.go,system_log_subsystem_catalog_test.go}` | Yes | `ls -1` verified on 2026-12-25 |
| `internal/component/doctor/env_scan_doctor_test.go`, `internal/component/resolve/dns/register.go`, `internal/plugins/log/cmd/{levels_catalog_test.go,pending_buffer_test.go}`, `internal/exabgp/migration/env_log_drop_wiring_test.go` | Yes | `ls -1` verified on 2026-12-25 |
| `test/ui/{cli-auto-flags-and-precedence,env-scan-overlap-and-unknown,cli-completion-env-log}.ci`, `test/parse/{system-log-config-and-typo-refusal,log-color-config,exabgp-migrate-drops-log-topics}.ci`, `test/plugin/system-log-multi-host-syslog.ci` | Yes | `ls -1` verified on 2026-12-25 |
| `website/changes/fragments/env-cli-layering-and-system-log.md` | Yes | `ls -1` verified on 2026-12-25 |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-2 | Auto-derived GNU `--<kebab>` flags and `CLI > env > config > default` | `cmd/ze/cli_auto_flags_wiring_test.go`, `cmd/ze/cli_auto_flags_test.go`, `internal/core/env/cli_flags_wiring_test.go`, `internal/component/config/config_path_override_test.go`, `test/ui/cli-auto-flags-and-precedence.ci` (main thread PASS) |
| AC-3..AC-5 | `ze.<config-path>` scalars/leaf-lists/lists-with-sub-leaves, `INFO` cross-layer, `WARN` + doctor overlap | `internal/core/env/cli_layer_test.go`, `internal/component/config/config_path_override_test.go`, `test/ui/env-scan-overlap-and-unknown.ci` (main thread PASS) |
| AC-6..AC-8 | `ze.config.file` / `--config-file`, boot scan unknown/non-overridable doctor codes, `ze.log.source-address` | `internal/core/resolve/config_file_test.go`, `internal/component/doctor/env_scan_doctor_test.go`, `internal/core/crashlog/source_precedence_test.go` (main thread PASS) |
| AC-9..AC-11 | `system/log` schema, `environment/log` + `ze:allow-unknown-fields` + `default "stdout"` removed, typo refusal, multi-host syslog & pending buffer | `git grep` confirms 0 active `ze:allow-unknown-fields` in hub/system YANG, 0 `default "stdout"`, 0 active `environment/log` schema nodes; `system_log_schema_wiring_test.go`, `syslog_multihost_test.go`, `pending_buffer_test.go`, `test/parse/system-log-config-and-typo-refusal.ci`, `test/plugin/system-log-multi-host-syslog.ci` (main thread PASS) |
| AC-12..AC-13 | Self-registering catalog, clean subsystem names, unified dot-separated plugin logger | `git grep 'subsystemDescriptions'` = 0, `git grep 'Logger("bgp\.reactor'` = 0; `system_log_subsystem_catalog_test.go`, `levels_catalog_test.go`, `plugin_logger_canonical_test.go`, `test/ui/cli-env-get-log-subsystem.ci` (main thread PASS) |
| AC-14 | ExaBGP `log.*` dropped, `internal/exabgp/topics` deleted | `git grep 'internal/exabgp/topics' -- internal/ cmd/` = 0; `env_log_drop_wiring_test.go`, `test/parse/exabgp-migrate-drops-log-topics.ci` (main thread PASS); `remove internal/exabgp/topics/topics.go` in Commit A |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze --config-file ... --system-log-level ...` precedence & `INFO` log | `test/ui/cli-auto-flags-and-precedence.ci` | Read in full; verified PASS in main thread |
| Boot env scan overlap/unknown `WARN` + `ze show doctor` | `test/ui/env-scan-overlap-and-unknown.ci` | Read in full; verified PASS in main thread |
| `system { log { ... } }` acceptance, `environment { log }` & typo refusal | `test/parse/system-log-config-and-typo-refusal.ci` | Read in full; verified PASS in main thread |
| `system log stderr color` config | `test/parse/log-color-config.ci` | Verified PASS in main thread |
| `system/log/subsystem` completion from catalog | `test/ui/cli-completion-env-log.ci` | Verified PASS in main thread |
| Multi-host syslog + offline pending buffer flush + `show log recent` | `test/plugin/system-log-multi-host-syslog.ci` | Read in full; verified PASS in main thread |
| `ze exabgp migrate --env` dropping `log.*` while keeping `api.ack`/`api.version` | `test/parse/exabgp-migrate-drops-log-topics.ci` | Read in full; verified PASS in main thread |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `git grep internal/exabgp/topics -- internal/ cmd/` returns 0 matches |
| A-2 | confirmed | `git grep ze:allow-unknown-fields -- internal/component/hub/yang/ internal/component/config/system/yang/` returns only the `2026-12-25` revision description in `ze-hub-conf.yang` |
| A-3 | confirmed | `TestEveryProductionLoggerIsRegisteredInStartupCatalog` (`internal/component/config/infra/system_log_subsystem_catalog_test.go`) PASS |
| A-4 | confirmed | `zt:source-address` in `ze-types.yang` and `internal/core/network` parsed source helper used by `system/log/syslog/host` and `slogutil` |
| A-5 | confirmed | `TestAllRegisteredEnvEntriesDeriveUniqueCLIFlags` (`cmd/ze/cli_auto_flags_test.go`) PASS |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| All 4 departed pages (`environment.md`, `environment-block.md`, `logging.md`, `ai/rules/cli.md`) + `command-namespacing.md` Note 5 | Edited and checked against `## Design documents` `departs` rows; `docs/architecture/config/environment.md`, `docs/guide/logging.md`, `docs/architecture/diagnostics/production-diagnostics.md` anchors updated after `code-5` | Yes |
| `./le doc check all` (rules, YANG commands, config node help, digest anchors) | 35 rules fresh, 588 YANG commands, 4979 config nodes, 3242 digest anchors resolve | Yes (re-check after `./le` rebuild & Commit A `remove`) |
| News fragment (`website/changes/fragments/env-cli-layering-and-system-log.md`) | Names `feature: configuration`, all 23 modified published pages under `pages:`, `compare: none: ...`, and all 8 read-and-verified owed pages under `checked:` | Yes |
| Non-applicable checklist items (plugins added/removed, wire format, RFCs, route metadata, Prometheus counters) | `git status` confirms no new plugin registration, no BGP wire codec change, no RFC summary change, no new Prometheus counter | Yes |
| Tracked spec citers | `git grep -n 'plan/release/fixes/spec-env-cli-layering-and-system-log\.md' -- ':!plan/journal/' ':!plan/learned/' ':!plan/records/'` returns 0 matches (10 lines updated across `spec-vrf-4-protocols-and-services.md`, `spec-vrf-management-listeners.md`, `spec-names-never-through-resolv-conf.md`) | Yes |
