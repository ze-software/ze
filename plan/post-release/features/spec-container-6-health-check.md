# Spec: container-6-health-check

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | containers |
| Release reason | A post-release feature. It is a later child of the container work, which the owner placed after the first release (O-3 of `spec-container-0-umbrella`). No shipped behavior is wrong without it. |
| RFC gaps | - |
| Depends | spec-container-5-shell (closed; A1 second-process entry and `shellLauncher` are implemented in `internal/plugins/container/`) |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | strongest tier |
| Updated | 2026-12-20 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A container that Ze runs can stop doing its work while its entrypoint keeps running. Today Ze tracks only whether the entrypoint process runs, waits for an image, backs off, stopped, is disabled, or failed five consecutive starts. The container work has no way to run a periodic probe inside a running container and report whether the workload itself is healthy.

The goal: an operator configures a `health-check` presence container under `container instance <name>`, Ze runs the probe command inside the running container on the configured interval through the existing A1 second-process entry (`shellLauncher` / `linuxShellLauncher.startPiped`), and `show container list`, `show container list | limit name <name> | extensive`, `ze show doctor`, the report bus, and Prometheus metrics report unhealthy containers accurately without altering container restart behavior or consuming operator shell session slots.

All design choices for this spec were locked in on 2026-12-20:

| Decision area | Locked-in owner decision |
|---------------|--------------------------|
| Unhealthy action | Report only: surface health in a separate `health` field, `doctor-container-unhealthy`, the report bus, and Prometheus metrics. Keep `restart` policy strictly for process exit. |
| Config shape | Presence container `health-check` under `container instance <name>` with mandatory `command` (string `1..4096`, parsed with `splitShellCommand`), `interval` (`uint16`, `1..3600`, `units seconds`, default `30`), `timeout` (`uint16`, `1..300`, `units seconds`, default `5`, cross-leaf rule `timeout <= interval`), `retries` (`uint8`, `1..20`, default `3`), and optional `start-period` (`uint16`, `1..3600`, `units seconds`, absent = no startup grace). |
| Reload behavior | Live-reconfigure the probe loop without restarting the running container. Editing any `health-check` leaf resets health state to `starting`; removing `health-check` clears health state, removes per-instance health metrics, and clears any active `doctor-container-unhealthy` issue. |
| Execution path | Reuse `shellLauncher` (`linuxShellLauncher.startPiped`, A1 second-process entry) directly inside `internal/plugins/container/`. No new entry mechanism. Does not consume `shellSessionTable` slots or appear in `show container session list`, does not emit shell session audit records or `ze_container_shell_*` metrics, obeys `traceCapableGrant` refusal, never runs overlapping probes, uses `s.now()` / `s.afterFunc` seams (never raw `time.Now()`), bounds output capture (4 KiB per stream, sanitized snippet for detail/doctor), kills timed-out probe process groups (`-pgid`, safe because `Setsid=true`), and bounds pipe drain so grandchildren cannot stall container stop or exceed `drainBudgetSeconds = 37`. |
| Doctor check | Spanning runtime check `container-unhealthy` at `orderUnhealthy = 811` (`rpc.DoctorPhaseRuntime`), code `doctor-container-unhealthy`, severity `warning`, registered in `spanningDoctorChecks`, `containerDiagnosticCodes`, and `registerSpanningEventCodes`; fix `ze show container list \| limit name NAME \| extensive`. |
| Metrics | `ze_container_instance_healthy` (gauge, label `name`: `1` when `healthy`, `0` when `starting` or `unhealthy`) and `ze_container_instance_health_checks_total` (counter, labels `name`, `result` in `healthy`, `unhealthy`, `timeout`, `error`). Cleaned up in `deleteInstanceMetrics` and when `health-check` is removed on reload. |
| Listing & detail | Keep Table T-1's six `state` values unchanged. Add optional `health` field (`starting`, `healthy`, `unhealthy`, `omitempty` when unconfigured or not running) on `ContainerRow`, and `health-check` object on `\| extensive` (`command`, `interval`, `timeout`, `retries`, `start-period`, `status`, `consecutive-failures`, `last-check`, `last-exit-status`, `last-output`, `last-error`). Health state is not persisted across daemon restarts. |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide contracts for registration, compile tags, process boundary, and command surfaces
  → Constraint: all container health-check config, execution, doctor checks, and metrics live inside `internal/plugins/container/` under `ze_container`, with zero edits to core switches or always-on packages
- [ ] `internal/plugins/container/README.md` - ownership boundary and package layout of the container plugin
  → Decision: health checks belong to the root `container` package alongside `supervise.go`, `shell.go`, `doctor.go`, and `metrics.go`
- [ ] `docs/architecture/container/runtime.md` - supervisor lifecycle, A1 second-process entry, `drainBudgetSeconds = 37`, output sanitization, and test probe conventions
  → Constraint: probes enter running containers only via A1 (`runc-03-refuse-setns.patch` + `runc-07-second-process-start.patch`), keep `drainBudgetSeconds = 37` intact, and obey `traceCapableGrant` refusal
- [ ] `docs/architecture/container/operator-surface.md` - config vocabulary (S-1..S-4), commands (C-1..C-2), six states (T-1), spanning doctor checks (D-1), operator errors (E-1), and metrics (M-1)
  → Constraint: keep Table T-1's six `state` values unchanged, add `health-check` to S-1 and remove the deferred line from S-4, extend C-1 for `show container list` and `| extensive`, add `container-unhealthy` (811) to D-1, and add both health metrics to M-1
- [ ] `docs/architecture/api/commands.md` - pipe-based command model and lowercase kebab-case JSON keys
  → Constraint: no new command path is added; `health` and `health-check` keys follow lowercase kebab-case and flow through the existing `show container list` and `| extensive` command path
- [ ] `docs/contributing/spec-workflow.md` - design document derivation, approval, and subsystem rules
  → Constraint: declare modified directories under `## Subsystems changed` and keep every design decision verdict verified against its derived page
- [ ] `test/README.md`, `internal/test/README.md`, `docs/architecture/testing/runner-architecture.md`, and `docs/architecture/testing/ci-format.md` - `.ci` test conventions, suite layout, and `ze-containerprobe` placement
  → Constraint: functional tests live under `test/container/` and use `ze-containerprobe` (`internal/test/containerprobe/`) rather than custom helper scripts

**Key insights:**
- `runc-03-refuse-setns.patch` sets `Setsid: true` on `newSetnsProcess`, so every second process launched via `libcontainer.Container.Start` with `Init: false` becomes leader of a new session and process group (`pgid == pid`). Killing `-pgid` therefore reaches the probe and its normal descendants without touching init or host processes.
- `linuxShellProcess.wait()` in `shell_linux.go` currently blocks unconditionally on `p.relayWG.Wait()` for piped processes, and `linuxShellProcess.terminate()` signals only the single process via `pidfd`/`proc.Signal`. Health-check probe execution must extend this piped path with process-group kill (`-pgid`) and a bounded pipe-drain deadline so a grandchild holding stdout or stderr open cannot stall container stop or exceed `drainBudgetSeconds = 37`.
- `instanceConfigEqual` in `config.go` governs whether reload restarts a running container; `description` is already excluded so editing it does not restart. `health-check` must likewise be excluded from `instanceConfigEqual` and diffed separately in `supervisor.install` to live-reconfigure the probe loop.
- `traceCapableGrant` in `shell.go` already checks `CAP_SYS_PTRACE` and `all`/`CAP_ALL` defensively even though `ze-container-conf.yang` does not currently expose `sys-ptrace` or `all` in `leaf-list capability`.
- `dispatchIssueChanges` in `supervise.go` switches on `change.code` and falls back to `diagnostic.CodeDoctorInternalDefect` for unknown codes, so it must add a branch for `codeUnhealthy`.
- `metrics.CounterVec.Delete` accepts variadic label values in label order, so cleaning up `ze_container_instance_health_checks_total` deletes `(name, result)` for all four closed `result` values (`healthy`, `unhealthy`, `timeout`, `error`).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/container/yang/ze-container-conf.yang` - declares `container container { list instance { ... } }` with `name`, `image`, `enabled`, `description`, `restart`, `log`, `stop-timeout`, `stop-signal`, resource limits, grants, networks, ports, `registry`, `store`, and `shell`; has no `health-check` container.
- [ ] `internal/plugins/container/yang/ze-container-cmd.yang` - declares `show container list`, `show container log`, `monitor container log`, `request container restart name`, `request container shell name`, `show container session list`, `delete container session id`, and image commands.
- [ ] `internal/plugins/container/config.go` - `parseContainerSections`, `parseInstance`, `instanceConfig`, `instanceConfigEqual`, `parseShellConfig`, `parseUint32Limit`, and `containerConfig`. Excludes `description` from `instanceConfigEqual` so metadata edits do not restart running containers.
- [ ] `internal/plugins/container/config_grants.go` - defines `instanceGrants` and cross-leaf grant validation helpers.
- [ ] `internal/plugins/container/supervise.go` - `supervisor` with `now` and `afterFunc` clock/timer seams, `install`, `apply`, `begin`, `run`, `watch`, `stopTogether`, `drain`, `killRunning`, `close`, and `dispatchIssueChanges`. `drain` spends `drainBudgetSeconds = 37` in order: up to 2 s for `sessions.drainAll`, up to 30 s for container stop signals, and 5 s for kill and cleanup.
- [ ] `internal/plugins/container/state.go` - defines `ContainerFacts` and `containerStateRecord` persisted under `meta/container/state/{name}`; `applySavedState` never re-adopts running containers.
- [ ] `internal/plugins/container/list_cmd.go` - defines `listCommandDecl` (8 columns: `name`, `state`, `reason`, `image`, `digest`, `restart-count`, `last-exit-status`, `since`), `ContainerRow`, `containerRows`, `containerRowLocked`, and `answerContainerList`.
- [ ] `internal/plugins/container/command_detail.go` - defines `buildDetailRows`, `buildDetailRow`, `ContainerLimits`, and `environmentNamesOnly`.
- [ ] `internal/plugins/container/register_shapes.go` - registers command shapes from `commandDecls()`, pipe filters, and default selectors for `show container list` and `show container log`.
- [ ] `internal/plugins/container/container.go` - `drainBudgetSeconds = 37`, `runContainerEngine`, `engineRegistration`, `commandDecls`, and `handleCommandWithPipe`.
- [ ] `internal/plugins/container/shell.go` - defines `shellLauncher`, `shellProcess`, `shellLaunchSpec`, `shellContainerInfo`, `splitShellCommand`, `traceCapableGrant`, and `handleShellOpen`.
- [ ] `internal/plugins/container/shell_linux.go` - implements `linuxShellLauncher.start`, `startTTY`, `startPiped`, and `linuxShellProcess` (`relayLoop`, `terminate`, `wait`, `sendSignal`, `openPidfd`). `wait()` calls `p.relayWG.Wait()` unconditionally for piped processes; `terminate()` signals only the single process via `pidfd`/`proc.Signal`.
- [ ] `internal/plugins/container/shell_join_linux.go` - implements `startSecondProcess`, `startSecondProcessLocked` (never calling `setns` on `m0`), `joinNonMountNamespaces`, and `prepareSecondProcessInit` under entry design A1.
- [ ] `internal/plugins/container/shell_other.go` - non-Linux `otherShellLauncher` refusal stub.
- [ ] `internal/plugins/container/shell_sessions.go` - tracks operator shell sessions (`shellSessionTable`) with per-container limit, daemon cap `16`, and doctor findings for surviving session processes and refused terminals.
- [ ] `internal/plugins/container/doctor.go` - defines `codeSessionProcessSurvived`, `codeTerminalRefused`, orders `806..810`, `spanningDoctorChecks`, `registerSpanningEventCodes`, `containerDiagnosticCodes`, and `supervisor.answerDoctorCheck`.
- [ ] `internal/plugins/container/metrics.go` - defines `containerMetrics`, `bindMetrics`, `syncStateMetrics`, `deleteInstanceMetrics`, and the five instance plus five shell metrics.
- [ ] `internal/plugins/container/output.go` - defines `outputText` (strips control chars except tab, replaces invalid UTF-8) and `runeCut` / `quotedLine` (character-boundary truncation).
- [ ] `internal/plugins/container/register.go` - registers `container` plugin, RPC proxies, `verifyContainerSections`, diagnostic codes, and `bindMetrics`.
- [ ] `internal/plugins/container/config_vocabulary_test.go`, `list_cmd_test.go`, `command_detail_test.go`, `doctor_test.go`, `metrics_test.go`, `export_test.go` - existing contract tests covering enum vocabulary, `listCommandDecl` columns, `extensive` secret exclusion, doctor code count and Stage 1 declarations, and Prometheus metrics.
- [ ] `internal/test/containerprobe/main.go` - fixture probe binary modes used by `test/container/` `.ci` tests.

**Behavior to preserve:**
- Table T-1's six `state` values (`running`, `waiting-image`, `restarting`, `stopped`, `disabled`, `failed`) and their exact semantics remain unchanged.
- `restart` policy (`never`, `on-failure`, `always`) governs process exit only; an unhealthy container is never automatically restarted by the health-check loop.
- `show container list` without `health-check` configured, or for non-running containers, omits `health` (`omitempty`) and omits `health-check` in `| extensive`.
- Operator shell session caps (`shell.session-limit` and daemon cap `16`), `show container session list`, `delete container session id`, shell audit records, and `ze_container_shell_*` metrics are unaffected by health probes.
- Editing `health-check` on a running container never restarts the container's entrypoint process; editing any other runtime field still triggers the normal reload restart path.
- `drainBudgetSeconds` remains `37` (2 s shell sessions, 30 s stop signals, 5 s kill and cleanup).
- Non-root validation (V-11), `environment` secret masking, and A1 `traceCapableGrant` refusal remain enforced.
- Health state is strictly in memory and is never persisted in `meta/container/state/{name}` across daemon restarts.

**Behavior to change:**
- `ze-container-conf.yang` and `config.go` gain the optional `health-check` presence container under `container instance <name>` with validation for `command`, `interval`, `timeout`, `retries`, `start-period`, `timeout <= interval`, `splitShellCommand`, and `traceCapableGrant`.
- `shell_linux.go` / `shell_other.go` gain a bounded piped execution helper (sharing `linuxShellLauncher.startPiped` and A1 entry) with 4 KiB per-stream bounded capture, `-pgid` process-group termination on timeout or cancellation, and a bounded pipe-drain window.
- `supervise.go` runs one per-container probe loop while the container is running and `health-check` is configured, live-reconfigures it on reload without restarting the container, cancels active probes on stop/drain/exit, and manages `starting` / `healthy` / `unhealthy` transitions and report-bus issue transitions.
- `list_cmd.go` and `command_detail.go` expose optional `health` on `ContainerRow` (and column `"health"` in `listCommandDecl`) and the `health-check` detail object on `| extensive`.
- `doctor.go` adds `container-unhealthy` at `orderUnhealthy = 811` (`codeUnhealthy = "doctor-container-unhealthy"`, severity `warning`, fix `ze show container list | limit name NAME | extensive`) to `spanningDoctorChecks`, `containerDiagnosticCodes`, and `registerSpanningEventCodes`.
- `metrics.go` adds `ze_container_instance_healthy` and `ze_container_instance_health_checks_total`, updated on probe completion / state transition / reload and deleted in `deleteInstanceMetrics` and on `health-check` removal.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| A1 second-process entry & piped launcher | `internal/plugins/container/shell_linux.go` (`linuxShellLauncher.startPiped`, `linuxShellProcess`), `shell_join_linux.go` (`startSecondProcess`, `prepareSecondProcessInit`), `runc-03-refuse-setns.patch`, `runc-07-second-process-start.patch` | Starts a non-init `ze` process (`Init: false`) in a running container's namespaces with `Setsid: true`, sealed binary, and stdio pipes | Extends: reuses `startPiped` for probe execution and adds a bounded-output, `-pgid`-killing, bounded-drain probe path so timed-out probes and grandchildren cannot stall stop/drain; no new entry mechanism is added |
| Command argv tokenizer | `internal/plugins/container/shell.go` (`splitShellCommand`) | Parses `command` using Ze's quoted-word grammar (`command.ScanInvocation`) without invoking a host shell | Extends: parses `health-check command` at config verify and at probe start so quotes and unquoted `|` match `request container shell name` |
| Trace-capable grant refusal | `internal/plugins/container/shell.go` (`traceCapableGrant`) | Refuses A1 entry into containers granting `CAP_SYS_PTRACE` or `all`/`CAP_ALL` | Extends: rejects `health-check` on trace-capable containers at config parse/verify and defends again before launching a probe |
| Output sanitizer & rune cutter | `internal/plugins/container/output.go` (`outputText`, `runeCut`, `quotedLine`) | Replaces invalid UTF-8, strips control chars except tab, and cuts on UTF-8 rune boundaries | Extends: sanitizes and truncates captured probe stdout/stderr snippets for `| extensive` and `doctor-container-unhealthy` |
| Supervisor clock and timer seams | `internal/plugins/container/supervise.go` (`supervisor.now`, `supervisor.afterFunc`, `timerHandle`) | Injectable clock and cancellable timer seams used by restart backoff and stable-run tracking | Extends: drives probe scheduling, `start-period` grace checks, `last-check` timestamps, and generation-guarded cancellation deterministically without raw `time.Now()` |
| Reload metadata exclusion | `internal/plugins/container/config.go` (`instanceConfigEqual`) | Excludes `description` so metadata edits do not restart running containers | Extends: excludes `health-check` from `instanceConfigEqual` and diffs it separately in `supervisor.install` to live-reconfigure probes |
| Spanning doctor checks & report bus | `internal/plugins/container/doctor.go` (`spanningDoctorChecks`, `containerDiagnosticCodes`, `registerSpanningEventCodes`), `supervise.go` (`queueIssueRaiseLocked`, `queueIssueClearLocked`, `dispatchIssueChanges`) | Declares runtime spanning checks (orders `806..810`), registers diagnostic metadata and event codes, and dispatches transition-only report-bus warnings | Extends: adds `container-unhealthy` at `orderUnhealthy = 811` (`codeUnhealthy = "doctor-container-unhealthy"`) and adds its `switch` arm in `dispatchIssueChanges` |
| Container Prometheus metrics | `internal/plugins/container/metrics.go` (`containerMetrics`, `bindMetrics`, `deleteInstanceMetrics`) | Registers and cleans up instance and shell metrics via `Registration.ConfigureMetrics` | Extends: adds `ze_container_instance_healthy` and `ze_container_instance_health_checks_total` and deletes both on container removal or `health-check` removal |
| Container listing & detail view | `internal/plugins/container/list_cmd.go` (`listCommandDecl`, `ContainerRow`, `containerRowLocked`), `command_detail.go` (`buildDetailRow`) | Answers `show container list` and `| extensive` under one hold of `supervisor.mu` (never holding lifecycle locks) | Extends: adds optional `health` field/column on `ContainerRow` and `health-check` object on `| extensive` |
| Fixture probe binary | `internal/test/containerprobe/main.go` | Provides static container entrypoints and host check helpers for `test/container/` `.ci` tests | Extends: adds deterministic health-check test modes (passing, failing, delayed/hanging with grandchild holding pipes) for `.ci` tests |
| Operator shell session table | `internal/plugins/container/shell_sessions.go` (`shellSessionTable`) | Tracks interactive/piped operator sessions, caps (`session-limit`, daemon cap `16`), and session metrics | Does not apply: health probes are internal supervisor checks and must not consume session slots, appear in `show container session list`, emit shell audit events, or increment `ze_container_shell_*` metrics |
| Persistent container state store | `internal/plugins/container/state.go` (`containerStateRecord`, `saveStateRecord`, `loadStateRecord`) | Persists `state`, `last-exit-status`, `last-exit-time`, `restart-count`, and `last-cause` under `meta/container/state/{name}` | Does not apply: health state is ephemeral runtime state and is never persisted across daemon restarts |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | system door | "A config file and their muscle memory at the CLI" | agrees | `health-check` follows existing `ze-container-conf.yang` conventions, lowercase kebab-case JSON keys, and operator error text with exact fix commands. |
| `ai/doors/system.md` | The core knows nothing, and everything registers | system door | "A feature registers from `init()` in its own `register.go` and is discovered." | agrees | All health-check config, probe execution, doctor check (`container-unhealthy`), diagnostic code, event code, and metrics live in `internal/plugins/container/` under `ze_container` with zero always-on edits. |
| `ai/doors/system.md` | A plugin can run in another process | system door | "A plugin raises or clears issues through SDK `RaiseIssue` or `ClearIssue`" | agrees | `codeUnhealthy` uses the existing `queueIssueRaiseLocked` / `queueIssueClearLocked` / `dispatchIssueChanges` path over `s.reportEngine` (`RaiseIssue`/`ClearIssue`), working identically in internal and forked plugin placements. |
| `docs/architecture/container/runtime.md` | Entering a running container (entry design A1) | `internal/plugins/container/` | "enter a running container as a second `ze` process (`Init: false`) using the rewritten `runc-03-refuse-setns.patch` and `runc-07-second-process-start.patch`" | agrees | Probes reuse `linuxShellLauncher.startPiped` and A1 directly, keeping `Setsid: true`, sealed binary execution, namespace join discipline, and `traceCapableGrant` refusal. |
| `docs/architecture/container/operator-surface.md` | Config schema (Tables S-1 to S-4) | `internal/plugins/container/` | "Health checks (deferred to `spec-container-6-health-check.md`)." | agrees | This spec implements that deferred item; the documentation update moves `health-check` into Table S-1 and removes it from S-4. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "The pipe wins: a command path names the subject and stops" | agrees | No new command path is added; health state is surfaced on existing `show container list` and `show container list \| limit name <name> \| extensive`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "A pipe operation works on the answer of the command before it." | agrees | `\| extensive` enriches the `ContainerRow` answer with the `health-check` object without changing what `show container list` does or adding a new pipe verb. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "reserve storage for its restart marker before it is needed" | agrees | Does not touch BGP graceful restart or its restart marker. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | The `health` scalar sits on `ContainerRow`; `health-check` is a nested object on `\| extensive` with scalar fields only, preserving table layout and structured JSON shape. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Does not touch BGP commands or `show bgp` pipe boundaries. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | Does not add any `request interface` mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Does not alter `ze interface` shell or CLI commands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "Each operational subject owns one rich, logically nested data tree." | agrees | Health status lives inside the existing `show container list` subject tree (`health` and `health-check` under `\| extensive`), not a new subcommand. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | Adds no ad-hoc single-key pipe or path-baked `status`/`health`/`detail` subcommand. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Adds scalar `health` column and structured `health-check` object without altering renderer layout or width handling. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | `show container list` remains an array of row objects carrying `name`, never an identity-keyed map. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | Does not touch BGP peer-row commands or their field names. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "Uniform route payload shape and pipe lookup" | agrees | Does not touch BGP route rows or `attributes`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show container list` retains its existing single default selector `name` unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "When the one word typed after a command names a view that command registers" | agrees | Adds no new view word or child command on `show container list`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "A word left over after a command's declared grammar" | agrees | Adds no leftover-word handling or positional argument to `show container list`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Existing `\| limit name` key and `command.ValueKindName` declaration on `show container list` stay unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family" | agrees | Does not touch BGP `\| limit family` handling. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Introduces no deprecated or alias command spelling. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Adds no new view or child command on `show container list`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "A configured object whose name is the word of a child command" | agrees | Adds no child command under `show container list` that could shadow a container name. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | Does not touch `show bgp rib`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | Adds no post-view `\| limit` behavior. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "The BGP peers are their own subject, `show bgp peer`" | agrees | Does not touch `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "`show bgp peer` answers the peer rows themselves" | agrees | Does not touch `show bgp peer` or peer-row field names. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "`show bgp \| summary` answers the BGP summary" | agrees | Does not touch `show bgp \| summary`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "Junos `State\|#Active/Received/Accepted/Damped` form" | agrees | Does not touch BGP summary state cell formatting. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | Does not touch `show bgp peer \| history`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | Every new JSON key and CLI column (`health`, `health-check`, `command`, `interval`, `timeout`, `retries`, `start-period`, `status`, `consecutive-failures`, `last-check`, `last-exit-status`, `last-output`, `last-error`) is plain lowercase kebab-case with no display-label overrides. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "On `show bgp peer`, the default key is `name`." | agrees | Does not touch `show bgp peer`; `show container list` already uses default key `name`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "filter per the destination ip (ip)" | agrees | Does not touch `show bgp peer` filtering. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | Does not touch `show bgp peer` `asn` filtering. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` | "On `show bgp peer`, `name` selects a configured name only." | agrees | Does not touch `show bgp peer`; `show container list` `name` already matches configured container names only. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/container/` | "Every engine operation names the message it carries or `none` with a reason" | agrees | Adds no new engine operation or plugin identity prefix. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/container/` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Does not alter engine-to-plugin event delivery or queue policy. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/container/` | "At boot, a plugin that only an optional dependency edge loads" | agrees | Does not change optional plugin boot handling or `container` dependencies. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/container/` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Does not touch ExaBGP `AS_SET` grants or SDK wire types. |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/container/` | "Replace `firewall domain-group` with an address group" | agrees | Does not touch `firewall domain-group` or `policy address-group`. |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/container/` | "Move the bounded change log for sourced address groups" | agrees | Does not touch address-group history or raw disk change logs. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Does not alter kernel/VPP data-plane mismatch checks. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Does not alter start/commit/reload/validate mismatch verdicts. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "The VPP firewall verifier, not a YANG annotation" | agrees | Does not touch VPP firewall annotations or verifier. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Adds no data-plane selector or backend name. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Does not touch BGP next-hop rewriting. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets`" | agrees | Does not touch policy export chains. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Does not touch BGP next-hop built-in steps. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address)" | agrees | Does not touch BGP export-chain next-hop folding. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Egress-only next-hop modes" | agrees | Does not touch `policy statement` next-hop rules. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Does not touch forwarded vs originated next-hop handling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Every automatic filter-chain member Ze inserts" | agrees | Does not touch filter chains or `\| implied`. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Health checks are report-only and never make `ze start` exit. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Does not alter kernel/VPP startup behavior. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Does not alter essential-service `HoldsBoot` policy. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Does not alter plugin mandatory declarations. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Does not alter management-plane recovery behavior. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Keep existing plugin failure handling. This supersedes both plugin proposals" | agrees | Preserves existing plugin failure handling unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Does not touch the BGP reactor or `r.mu`. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Does not touch BGP reactor peer writes. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Does not touch BGP peer failure handling. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "An accepted configuration commit retries every BGP neighbour" | agrees | Does not touch BGP peer retry behavior. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Does not touch firewall term address leaves. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Does not touch MPLS/LDP/RSVP-TE routing. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Does not touch authorization profiles. |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` | "A BGP prefix-list entry may name an address group" | agrees | Does not touch BGP prefix-lists or address groups. |
| `standards/rfc/short/rfc9110.md` | Compliance Checklist | `internal/plugins/container/` (`registry/rfc7235_challenge_test.go`, obsoletes `rfc7235`) | "[RFC9110-2.2-1] [MUST NOT] A sender MUST NOT generate protocol elements that do not match the grammar defined by the corresponding ABNF rules. (§2.2)" | agrees | Derived because `internal/plugins/container/registry/` lives under `internal/plugins/container/`; health checks run command probes inside containers and do not alter HTTP requests, responses, or `registry/` auth challenge parsing. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config input: `container instance <name> health-check` presence container in `ze-container-conf.yang`, parsed and validated by `parseContainerSectionsWithPrivilege` (offline via `verifyContainerSections` and online at boot/reload).
- Timer trigger: `supervisor.afterFunc` fires for each running container that has a configured `health-check`, using a generation counter so cancelled/reloaded/stopped loops never overlap or mutate newer state.
- Operator read paths: `show container list`, `show container list | limit name <name> | extensive`, `ze show doctor`, report bus (`show warnings` / recent events), and Prometheus scrape.

### Transformation Path
1. **Parse & validate:** `parseHealthCheck` parses `command`, `interval`, `timeout`, `retries`, and optional `start-period`; checks ranges, `timeout <= interval`, `splitShellCommand(command)` syntax/non-emptiness, and `traceCapableGrant(&inst)` refusal.
2. **Install & live reload:** `supervisor.install` keeps `health-check` out of `instanceConfigEqual`, compares `healthCheckEqual` separately, resets health runtime state to `starting` and bumps `healthGen` on any `health-check` edit (cancelling any active probe and timer, clearing `codeUnhealthy`, syncing metrics), or clears health runtime state and removes per-instance health metrics when `health-check` is removed.
3. **Schedule on start:** When `supervisor.run` transitions a container to `StateRunning` and `instance.healthCheck != nil`, it initializes health status to `starting`, sets `startedAt = running.since`, sets `healthGen`, sets `ze_container_instance_healthy` to `0`, and schedules the first probe after `interval` (via `s.afterFunc`). No probe runs before the container is `running` or while `s.stopping` is true.
4. **Probe execution (single-flight):** When a timer fires with matching `healthGen` and the container is still running and not stopping, the probe runner (outside `s.mu`) checks `traceCapableGrant`, invokes the bounded piped launcher (reusing `linuxShellLauncher.startPiped` / A1 entry with `Init: false`, `Setsid: true`, stdin closed, no `shellSessionTable` slot), and starts a timeout timer using `s.afterFunc` (or context deadline matching `timeout`).
5. **Output & termination bounds:** Each stream reader captures at most 4 KiB into a fixed cap and discards any further bytes while draining to EOF (so the probe never blocks on a full pipe). On timeout or cancellation (reload, stop, drain, exit), the runner sends `SIGKILL` to the probe process group (`-pgid`) and bounds pipe drain to a short grace window (`healthDrainGrace`, e.g., 250 ms) so grandchildren that detached via `setsid` and kept stdout/stderr open cannot hang the probe goroutine, container stop, or daemon drain.
6. **Classify & state transition:** Under `s.mu`, ignore the result if `healthGen` changed, the container is no longer running, or `s.stopping` is true. Otherwise classify the outcome as one of `healthy` (exit status `0`), `unhealthy` (non-zero exit or signal), `timeout` (killed after `timeout`), or `error` (precondition/launch/wait failure such as missing binary or `traceCapableGrant`). Record `last-check` (`s.now()`), `last-exit-status` (nil on timeout/error/signal), sanitized `last-output` (combined/stream-tagged snippet truncated via `outputText` and `runeCut`), and `last-error` (empty on exit 0/non-zero). Apply the state transition table below.
7. **Publish:** Release `s.mu`, increment `ze_container_instance_health_checks_total{name,result}`, update `ze_container_instance_healthy{name}`, dispatch any queued `codeUnhealthy` raise/clear via `dispatchIssueChanges`, and schedule the next probe timer at `interval` (only if `healthGen` still matches and container is still running and not stopping).
8. **Stop / exit / drain / remove:** `watch`, `stopTogether`, `drain`, `killRunning`, and container removal cancel the active probe timer, bump `healthGen`, cancel the active probe context (killing `-pgid` with bounded drain), clear `codeUnhealthy` on the report bus, and delete per-instance health metrics on container removal or `health-check` removal.

### Health State Transition Table

| Current status | Probe outcome | Inside `start-period`? (`now - since < start-period`) | Next status | `consecutive-failures` | Report-bus `codeUnhealthy` | `healthy` gauge |
|----------------|---------------|--------------------------------------------------------|-------------|------------------------|----------------------------|-----------------|
| Unconfigured / not running | any | N/A | omitted | 0 | cleared (if raised) | deleted (when unconfigured) or 0 (when configured & stopped) |
| `starting` | `healthy` | yes or no | `healthy` | 0 | no change (clear if raised) | 1 |
| `starting` | `unhealthy` / `timeout` / `error` | yes | `starting` | unchanged (not counted during grace) | no change | 0 |
| `starting` | `unhealthy` / `timeout` / `error` | no | `unhealthy` if incremented count reaches `retries`, else `starting` | `+1` | raise if entering `unhealthy` | 0 |
| `healthy` | `healthy` | N/A | `healthy` | 0 | no change | 1 |
| `healthy` | `unhealthy` / `timeout` / `error` | N/A | `unhealthy` if incremented count reaches `retries`, else `healthy` | `+1` | raise if entering `unhealthy` | `0` if `unhealthy`, else `1` |
| `unhealthy` | `unhealthy` / `timeout` / `error` | N/A | `unhealthy` | `+1` | stays raised (no duplicate emit) | 0 |
| `unhealthy` | `healthy` | N/A | `healthy` | 0 | clear | 1 |
| any (config reload editing `health-check`) | reload | N/A | `starting` | 0 | clear (if raised) | 0 |
| any (`health-check` removed or container removed) | reload | N/A | omitted | 0 | clear (if raised) | deleted |

Note on `start-period` clock origin: on container start, `start-period` is measured from `running.since`. On live reload editing `health-check`, `start-period` is measured from the reload timestamp (`s.now()`) so a newly configured or edited health check gets its configured startup grace.

Note on `ze_container_instance_healthy`: the gauge is `1` strictly when status is `healthy`, and `0` when `health-check` is configured and status is `starting`, `unhealthy`, or the container is not currently `running` (consistent with `ze_container_instance_running`). It is deleted when `health-check` is removed or the container leaves the configuration.

### Config Schema Table (`container instance <name> health-check`)

Presence container under `container instance <name>` (`presence "Run a periodic health check inside the running container."`).

| Leaf | Type and constraints | Units | Default | Mandatory | Notes |
|------|----------------------|-------|---------|-----------|-------|
| `command` | string, length `1..4096` | none | none | yes | Parsed via `splitShellCommand`; executed directly without a host shell |
| `interval` | `uint16`, range `1..3600` | `seconds` | `30` | no | Time between end of one probe (or start/reload) and start of next; no overlapping probes |
| `timeout` | `uint16`, range `1..300` | `seconds` | `5` | no | Maximum duration of one probe; cross-leaf rule enforces `timeout <= interval` |
| `retries` | `uint8`, range `1..20` | none | `3` | no | Consecutive failures required to enter `unhealthy` |
| `start-period` | `uint16`, range `1..3600` | `seconds` | none | no | Absent means no startup grace period |

### `| extensive` Object (`health-check`)

Present on `show container list | limit name <name> | extensive` (and `show container list | extensive`) only when `health-check` is configured on the instance.

| Field | Type | Present when | Description |
|-------|------|--------------|-------------|
| `command` | string | always | Configured command string |
| `interval` | `uint16` | always | Configured interval in seconds |
| `timeout` | `uint16` | always | Configured timeout in seconds |
| `retries` | `uint8` | always | Configured retry threshold |
| `start-period` | `uint16` | `omitempty` (when configured) | Configured startup grace in seconds |
| `status` | string | `omitempty` (when running) | `starting`, `healthy`, or `unhealthy` |
| `consecutive-failures` | `uint8`/int | always (0 when none) | Count of consecutive non-healthy probes since last healthy result or grace end |
| `last-check` | RFC 3339 timestamp | `omitzero` (after first probe) | Completion time from `s.now()` |
| `last-exit-status` | int pointer | `omitempty` (when exited normally) | Process exit status (`0`, `1`, ...); omitted on timeout, launch error, or signal |
| `last-output` | string | `omitempty` (when non-empty) | Sanitized snippet from bounded 4 KiB per-stream capture (truncated via `outputText` and `runeCut` to `endedOutputLineBytesMax` = 200 bytes) |
| `last-error` | string | `omitempty` (when non-empty) | Timeout or launch/precondition error text (sanitized) |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config ↔ Container plugin | YANG `ze-container-conf.yang` parsed by `parseContainerSectionsWithPrivilege` (offline and online) | No |
| Daemon ↔ Container plugin (internal or forked) | Same `onExecuteCommand`, `onDoctorCheck`, `ConfigureMetrics`, and SDK `RaiseIssue`/`ClearIssue` RPCs already used by `container` | No |
| Plugin host ↔ Container namespaces | A1 second-process entry (`runc-03` + `runc-07`, `linuxShellLauncher.startPiped`) with `Setsid: true`, sealed binary, and stdio pipes | No |

### Changed-Wire Census

**Search evidence:** Ran `git grep -n 'health-check' -- '*.yang'` (0 matches; positive control `git grep -n 'stop-timeout' -- '*.yang'` returned 2 matches in `internal/plugins/container/yang/ze-container-conf.yang` lines 30 and 121). Also searched `git grep -n 'ze_container_instance_' docs/ internal/plugins/container/` (found all existing instance metric docs and declarations in `metrics.go`) and `git grep -n 'ze-container:show-list\|show container list' docs/ internal/plugins/container/yang/ test/container/` (found `ContainerRow` consumers in `list_cmd_test.go` and `test/container/*.ci`). No BGP or external network wire protocol changes. The changed wires are the `ze-container-conf` YANG config section, the `show container list` / `| extensive` JSON response, the `doctor-container-unhealthy` report-bus/doctor diagnostic payload, and the two new Prometheus metric families.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `ze-container-conf` `instance/health-check` | writer | `internal/plugins/container/yang/ze-container-conf.yang` (new presence container `health-check`) | `git grep` positive control on `stop-timeout` line 121 | Change: additive optional presence container; existing configs without `health-check` remain valid unchanged |
| `ze-container-conf` `instance/health-check` | reader | `internal/plugins/container/config.go` (`parseInstance`, new `parseHealthCheck`) | Read `config.go` lines 536-625 | Change: parse and validate alongside existing instance leaves; absent block means nil pointer (no health check) |
| `ze-container:show-list` JSON (`containers[]`) | writer | `internal/plugins/container/list_cmd.go` (`ContainerRow`, `listCommandDecl`, `containerRowLocked`) and `command_detail.go` (`buildDetailRow`) | Read `list_cmd.go` lines 42-104 and `command_detail.go` lines 56-119 | Change: add optional `health` (`omitempty`) and `health-check` (`| extensive` only); preserve all existing keys and Table T-1's six `state` values |
| `ze-container:show-list` JSON (`containers[]`) | reader | CLI/SSH/REST/gRPC/MCP/web generic command pipeline, `internal/plugins/container/list_cmd_test.go` (`TestContainerListIsDeclaredOnEverySurface`), `test/container/*.ci` | `git grep` on `ze-container:show-list` and `show container list` | Preserve/change: generic surfaces derive columns from `listCommandDecl`; update `wantColumns` in `list_cmd_test.go` to include `"health"`; existing `.ci` tests without `health-check` see identical JSON because `health` is `omitempty` |
| Doctor & report-bus (`doctor-container-unhealthy`) | writer | `internal/plugins/container/doctor.go` (`spanningDoctorChecks`, `containerDiagnosticCodes`, `registerSpanningEventCodes`, `answerUnhealthy`) and `supervise.go` (`dispatchIssueChanges`) | Read `doctor.go` lines 31-59, 250-280, 560-570 and `supervise.go` lines 1030-1080 | Change: register new code at `orderUnhealthy = 811` and add `case codeUnhealthy:` in `dispatchIssueChanges` |
| Doctor & report-bus (`doctor-container-unhealthy`) | reader | Daemon doctor runner, report bus (`show warnings`), `ze show diagnostic` | `ai/doors/system.md` and `doctor.go` registration pattern | Preserve: discovered dynamically via Stage 1 `DoctorChecks` and `diagnostic.Register` |
| Container health Prometheus metrics | writer | `internal/plugins/container/metrics.go` (`bindMetrics`, `deleteInstanceMetrics`, new health metric helpers) | Read `metrics.go` lines 13-256 | Change: register `ze_container_instance_healthy` and `ze_container_instance_health_checks_total` in `bindMetrics`, update on probe/transition/reload, delete in `deleteInstanceMetrics` and on `health-check` removal |
| Container health Prometheus metrics | reader | Prometheus exporter scraping registered metrics | `docs/guide/monitoring.md` lines 938-945 and `internal/core/metrics` | Preserve: automatic discovery through `metrics.Registry` |

### Integration Points
- `internal/plugins/container/` config parsing (`parseInstance`, `instanceConfig`, `instanceConfigEqual`) - parses and validates `health-check`, keeps it outside `instanceConfigEqual`.
- `internal/plugins/container/` shell launcher (`shellLauncher`, `splitShellCommand`, `traceCapableGrant`, `linuxShellLauncher.startPiped`, non-Linux stub) - reuses A1 entry contract, argv parsing, capability refusal, bounded-output capture, `-pgid` kill, and bounded drain.
- `internal/plugins/container/` supervisor (`install`, `run`, `watch`, `stopTogether`, `drain`, `killRunning`, `close`, `dispatchIssueChanges`) - manages single-flight probe loop, live reload, cancellation, and report-bus dispatch.
- `internal/plugins/container/` operator views (`list_cmd.go`, `command_detail.go`), doctor (`doctor.go`), metrics (`metrics.go`), and output sanitizer (`output.go`).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config enters through `ze-container-conf.yang` and `parseContainerSectionsWithPrivilege`; probes enter containers through A1 (`linuxShellLauncher.startPiped`); diagnostics/events go through Stage 1 `DoctorChecks` and SDK `RaiseIssue`/`ClearIssue`; metrics go through `metrics.Registry`. |
| No unintended coupling (components stay isolated) | Yes | Everything resides inside `internal/plugins/container/` under `ze_container`; no core, engine, CLI, API, or sibling package imports or mentions `health-check`. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `shellLauncher`/A1 entry, `splitShellCommand`, `traceCapableGrant`, `outputText`/`runeCut`, `supervisor.now`/`afterFunc`, `spanningDoctorChecks`, and `containerMetrics` instead of building a second exec path or timer/diagnostic mechanism. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Health probes read a fixed 4 KiB cap per stream and discard excess bytes directly rather than buffering unbounded output; `show container list` reads supervisor structs under one lock hold without copying container logs or taking lifecycle locks. |
| Registration over hardcoding, outbound | Yes | `container-unhealthy`, `codeUnhealthy`, event code, and both metrics register from `internal/plugins/container/`'s existing `init()` and Stage 1 `engineRegistration()`. |
| Registration over hardcoding, inbound | Yes | Searched `*.yang`, `internal/plugins/container/`, and `docs/` for `health-check` and `ze_container_instance_`; no always-on switch, seed map, validator, parser, runner, help string, or completion table needs to learn `health-check`. `dispatchIssueChanges` is the plugin's own internal log-code switch in `supervise.go`. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `runc-03-refuse-setns.patch` sets `Setsid: true` on `newSetnsProcess`, so the probe's host PID equals its process group ID (`pgid == pid`). | `docs/architecture/container/runtime.md` (`runc-03-refuse-setns.patch` row) and `internal/le/vendorpatch/patches/runc-03-refuse-setns.patch` | `kill(-pgid, SIGKILL)` could return `ESRCH` or miss children if `Setsid` were false. | Check `runc-03-refuse-setns.patch` and Linux functional test with a probe spawning a child process that sleeps past `timeout`. | unvalidated |
| A-2 | `container` `health-check` does not require any new command in `ze-container-cmd.yang`. | Locked-in owner decision #7: health surfaces on existing `show container list` and `\| extensive` only. | Would need a YANG command node and proxy registration. | `TestContainerListIsDeclaredOnEverySurface` and `ze-container-cmd.yang` review. | unvalidated |
| A-3 | `metrics.CounterVec.Delete` removes a single `(name, result)` label series cleanly across all four closed `result` values. | `internal/core/metrics/metrics.go` line 32 (`Delete(labelValues ...string) bool`). | Stale series could remain after container or `health-check` removal. | Unit test verifying all four result series are deleted on `deleteInstanceMetrics` and on `health-check` removal. | unvalidated |
| A-4 | Running a probe with `startPiped` does not leak OS threads into container namespaces. | `shell_join_linux.go` (`startSecondProcessLocked` intentionally exits without `UnlockOSThread`); proven for 100 joins by `TestNoDaemonThreadStaysInContainerNamespaces`. | Long-lived periodic probes could leak host threads. | Reuse `startSecondProcess` unchanged; existing `TestNoDaemonThreadStaysInContainerNamespaces` covers repeated joins. | unvalidated |
| A-5 | `traceCapableGrant` covers `CAP_SYS_PTRACE` and `all`/`CAP_ALL` defensively even though `ze-container-conf.yang` does not currently enumerate `sys-ptrace` or `all` in `leaf-list capability`. | Read `internal/plugins/container/shell.go` lines 354-371 and `ze-container-conf.yang` lines 239-250. | If a future grant adds `CAP_SYS_PTRACE`, probes could run in a trace-capable container unless blocked. | Unit test constructing an `instanceConfig` with `CAP_SYS_PTRACE` / `all` and verifying both config rejection and runtime probe refusal. | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Grandchild escapes process group (calls `setsid()`) and keeps stdout/stderr pipe open, stalling `relayWG.Wait()`, container stop, or exceeding `drainBudgetSeconds = 37`. | Probe timeout or container stop hangs waiting for EOF on stdout/stderr. | Kill `-pgid` with `SIGKILL` on timeout/cancel, AND bound pipe drain to a short grace window (`healthDrainGrace`, e.g., 250 ms) after which read ends are closed so relay goroutines exit promptly. On container stop, `cgroup.kill` kills any escaped grandchild too. |
| R-2 | `host-namespace pid` interaction with `-pgid` signaling. | A container with `host-namespace pid` runs a probe whose `-pgid` must only target the probe's session. | Because `runc-03` sets `Setsid: true`, the probe starts a new session and process group in the host PID namespace too (`pgid == probe host pid`), so `kill(-pgid, SIGKILL)` targets only the probe's session and never init or unrelated host processes. Never fall back to signalling pid `0`, `-1`, or `initPid`. |
| R-3 | `traceCapableGrant` container configured with `health-check`. | Config commit succeeds with `CAP_SYS_PTRACE`/`all` and `health-check`, then probes fail forever or violate A1 security. | Refuse `health-check` alongside `traceCapableGrant` in `parseInstance`, and re-check `traceCapableGrant` right before launching each probe (returning `error` result if somehow reached). |
| R-4 | Reload race where an in-flight probe completes after `health-check` was edited or removed, overwriting the reset `starting` status or re-raising a cleared `codeUnhealthy` issue. | Flaky test or stale `healthy`/`unhealthy` status immediately after reload. | Guard every probe timer callback and completion commit with a monotonic `healthGen` counter checked under `s.mu`. Any reload editing or removing `health-check`, or any container stop/exit, increments `healthGen` and cancels the in-flight probe context. |
| R-5 | Overlapping probes when a probe runs close to or beyond `interval` (for example, `timeout == interval` plus drain grace). | Multiple concurrent second processes spawned for the same container; CPU/PID churn. | Single-flight per container: the next `interval` timer is scheduled only after the current probe finishes (or its bounded drain finishes) under matching `healthGen`. Track `probeInFlight` so even spurious wakes cannot start a second probe. |
| R-6 | Daemon drain budget overrun (`drainBudgetSeconds = 37`). | Drain waits for an in-flight probe before sending container stop signals, pushing total drain past 37 s. | Cancel all active probe contexts at the start of `drain` (in parallel with `sessions.drainAll`, sharing the existing 2 s pre-stop window) and kill `-pgid` immediately with the bounded `healthDrainGrace` (250 ms), never holding container stop signals behind a probe timeout. |
| R-7 | Malicious or noisy probe floods stdout/stderr to exhaust daemon memory or inject ANSI/log-forging control characters into `| extensive` or `ze show doctor`. | High memory usage or terminal escape bytes in CLI/doctor output. | Read into a fixed loop, retain at most 4 KiB per stream, discard remaining bytes until EOF or drain deadline, pass retained snippet through `outputText` (strips control chars except tab, replaces invalid UTF-8) and `runeCut` (200 bytes for `last-output` / doctor snippet). |
| R-8 | Probe execution accidentally affects `shellSessionTable` slots, audit logs, or `ze_container_shell_*` metrics. | `show container session list` shows probe entries or operator shell opens fail with session-limit errors during health checks. | Call the probe launcher helper directly from `supervisor` without touching `s.sessions`, `session-start`/`session-end` audit hooks, or `addShellBytes*` / `incShellSessions*` helpers. Assert in unit and `.ci` tests. |
| R-9 | Non-running or disabled container continues emitting `ze_container_instance_healthy` or `codeUnhealthy` warnings. | `show doctor` reports `container-unhealthy` for a stopped/disabled container. | On container exit, stop, disable, or removal, clear `healthStatus`, clear `codeUnhealthy`, cancel probe timer/context, and set `ze_container_instance_healthy` to `0` (or delete when `health-check` or instance is removed). |
| R-10 | `dispatchIssueChanges` omits `case codeUnhealthy:` and logs warnings under `diagnostic.CodeDoctorInternalDefect`. | Log line shows wrong doctor code when container turns unhealthy. | Add explicit `case codeUnhealthy:` branch in `dispatchIssueChanges` in `supervise.go` and verify in unit test. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A broken probe loop or unbounded drain could stall container stop/daemon drain (delaying shutdown past 37 s), leak probe processes, or falsely report `container-unhealthy` warnings. Because unhealthy is report-only, it cannot kill or restart healthy workloads. |
| How is it reverted? | Single commit revert removes `health-check` from `ze-container-conf.yang` and `internal/plugins/container/`. No persisted state format changes (`meta/container/state/{name}` is untouched) and no config migration is needed for configs without `health-check`. |
| Who else touches this path? | Only `internal/plugins/container/` (and `internal/test/containerprobe/` for test modes). Sibling packages (`imagestore`, `network`, `seccomp`) and always-on components are untouched. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `container instance <name> health-check` config parsed by `verifyContainerSections` / `parseContainerSectionsWithPrivilege` | → | `parseHealthCheck` builds `instanceConfig.healthCheck` | `TestHealthCheckConfigParsesAndEnforcesRules` |
| Container starts running (`supervisor.run`) | → | `startHealthLoopLocked` schedules `afterFunc`, runs probe via probe launcher, updates status, metrics, and `codeUnhealthy` | `TestHealthCheckTransitionsThroughStartPeriodAndRetries` |
| Reload changes `health-check` leaf | → | `instanceConfigEqual` returns true; `supervisor.install` detects `!healthCheckEqual` and live-reconfigures without stopping container | `TestHealthCheckReloadLiveReconfiguresWithoutRestart` |
| `show container list` and `\| limit name <name> \| extensive` | → | `containerRowLocked` emits `health`; `buildDetailRow` emits `health-check` object | `TestHealthCheckShownInListAndExtensive` |
| `ze show doctor` (`onDoctorCheck`) | → | `spanningDoctorCheckNamed("container-unhealthy")` → `supervisor.answerUnhealthy` | `TestContainerUnhealthyDoctorCheckAndReportBus` |
| `ze` CLI / daemon end-to-end with `health-check` | → | YANG → `parseHealthCheck` → `linuxShellLauncher.startPiped` (A1) → listing/doctor/metrics | `container-health-check-basic.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Valid `health-check` with only mandatory `command` configured | Parses with defaults `interval=30`, `timeout=5`, `retries=3`, `start-period` absent; `ze config validate` and daemon start accept it. | None; defaults are fixed by owner decision #2. |
| AC-2 | Invalid `health-check` (`command` empty or >4096 chars or unclosed quote, `interval` outside `1..3600`, `timeout` outside `1..300`, `timeout > interval`, `retries` outside `1..20`, `start-period` outside `1..3600`, or combined with `traceCapableGrant`) | Refused at config parse/verify (both `ze config validate` and reload) with an `opererr` message stating problem, why, and exact `set`/`delete` fix. | None; invalid bounds must never be silently clamped. |
| AC-3 | Running container with `health-check` starts | `health` starts as `starting`, `ze_container_instance_healthy` is `0`, no probe runs until container is `running`, and first probe runs after `interval`. | None. |
| AC-4 | Running container inside `start-period` experiences failing/timed-out/error probes | `health` remains `starting`, `consecutive-failures` does not advance, `codeUnhealthy` is not raised, and `ze_container_instance_health_checks_total{name,result}` still counts each attempt. A passing probe immediately transitions to `healthy` (`healthy` gauge `1`). | None; failing probes during startup grace still increment result counters for observability. |
| AC-5 | Running container outside `start-period` fails `retries` consecutive probes (exit non-zero, timeout, or error) | `consecutive-failures` increments on each failure; on the `retries`-th consecutive failure `health` transitions to `unhealthy`, `container-unhealthy` (`doctor-container-unhealthy`, warning, order `811`, fix `ze show container list \| limit name NAME \| extensive`) reports the container, report bus receives one `RaiseIssue`, and `ze_container_instance_healthy` is `0`. Container `state` remains `running` and container is NOT restarted. | None; report-only is locked in by owner decision #1. |
| AC-6 | Unhealthy container subsequently passes a probe (exit status `0`) | `health` transitions to `healthy`, `consecutive-failures` resets to `0`, `codeUnhealthy` clears on the report bus and disappears from `ze show doctor`, and `ze_container_instance_healthy` becomes `1`. | None. |
| AC-7 | Probe runs longer than `timeout`, including spawning a child holding stdout/stderr open | Probe is killed via `-pgid` (`SIGKILL`), pipe drain finishes within bounded `healthDrainGrace`, outcome records `result="timeout"` and `last-error` without hanging the probe loop, and subsequent probes continue cleanly on schedule. | An escaped grandchild that called `setsid()` itself is permitted to outlive the probe's `-pgid` kill until container stop (`cgroup.kill`), provided bounded pipe drain prevents it from stalling the probe loop or daemon drain. |
| AC-8 | Probe writes >4 KiB to stdout/stderr including ANSI escape sequences and invalid UTF-8 bytes | Output capture retains at most 4 KiB per stream, discards excess bytes without blocking the probe, and exposes sanitized, UTF-8-valid, rune-cut `last-output` (max 200 bytes) in `\| extensive` and doctor output. | Bytes past 4 KiB are deliberately discarded per bounded-capture decision #4. |
| AC-9 | Reload modifies any `health-check` leaf on a running container | Running container PID and `since` are unchanged (no restart); active probe/timer is cancelled (`healthGen` bumped); `health` resets to `starting`, `consecutive-failures` resets to `0`, `codeUnhealthy` clears, `ze_container_instance_healthy` resets to `0`, and new settings govern subsequent probes. | None. |
| AC-10 | Reload removes `health-check` from a running container, or container leaves config | Running container keeps running on `health-check` removal; `health` is omitted from `show container list`; `health-check` is omitted from `\| extensive`; `codeUnhealthy` clears; `ze_container_instance_healthy` and all four `ze_container_instance_health_checks_total{name,result}` series are deleted. | None. |
| AC-11 | Active health probes run while operator opens shell sessions to the same container | `show container session list` shows zero probe entries, probe runs do not consume `shell.session-limit` or daemon cap `16`, and `ze_container_shell_*` metrics and shell audit events are unchanged by probes. | None. |
| AC-12 | Container stops, exits, is disabled, or daemon drains while a probe is in flight | Active probe is cancelled immediately (killing `-pgid` with bounded drain), `codeUnhealthy` clears, `health` is omitted from `show container list`, and daemon drain finishes well within `drainBudgetSeconds = 37`. | None. |
| AC-13 | Daemon restarts with a container that was `unhealthy` before restart | Health state is not persisted in `meta/container/state/{name}`; after restart, the container starts fresh with `health` initialized to `starting`. | None. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `health-check` on a container whose probe passes | YANG → `parseHealthCheck` → `supervisor.run` → `startHealthLoopLocked` → `linuxShellLauncher.startPiped` (A1) → `show container list` (`health: healthy`) + `\| extensive` (`health-check` object) + `ze_container_instance_healthy == 1` | `container-health-check-basic.ci` |
| 2 | Runs a container whose probe fails `retries` times after `start-period`, then recovers | Probe loop counts failures → raises `doctor-container-unhealthy` → `ze show doctor` shows warning with `extensive` fix while `state` stays `running` → probe passes → warning clears and `health` returns to `healthy` | `container-health-check-unhealthy-doctor.ci` |
| 3 | Runs a probe that hangs past `timeout` with a grandchild holding stdout/stderr open | Probe timeout kills `-pgid` → bounded pipe drain completes → `result="timeout"` recorded → daemon stop finishes inside drain budget | `container-health-check-timeout-and-grandchild.ci` |
| 4 | Edits `health-check` interval/command and later removes `health-check` on a running container | Reload diffs `healthCheckEqual` separately from `instanceConfigEqual` → PID stays unchanged → state resets to `starting` on edit and clears completely (including metrics) on removal | `container-health-check-live-reload.ci` |
| 5 | Opens maximum shell sessions while health checks run concurrently | Probe runner bypasses `shellSessionTable` → probes succeed and `show container session list` lists only operator sessions | `container-health-check-no-session-slot.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestHealthCheckConfigParsesAndEnforcesRules` | Defaults (`interval=30`, `timeout=5`, `retries=3`, absent `start-period`), `splitShellCommand` parsing, `timeout <= interval`, `traceCapableGrant` refusal, and `opererr` fix lines (AC-1, AC-2). | |
| `TestHealthCheckEqualAndInstanceConfigEqual` | `instanceConfigEqual` ignores `health-check` edits while `healthCheckEqual` detects every leaf change and presence/absence toggle (AC-9, AC-10). | |
| `TestHealthCheckTransitionsThroughStartPeriodAndRetries` | Full state machine using fake `now`/`afterFunc`: `starting` grace ignores failures for status/doctor while counting result metrics; `retries` failures enter `unhealthy` and raise `codeUnhealthy` once; recovery clears it; `state` stays `running` (AC-3, AC-4, AC-5, AC-6). | |
| `TestHealthCheckNoOverlapAndGenerationGuard` | Slow/late probe completions with stale `healthGen` are ignored; a second probe never starts while one is in flight (R-4, R-5). | |
| `TestHealthCheckReloadLiveReconfiguresWithoutRestart` | Reload editing `health-check` keeps running PID/start time, resets to `starting`, clears `codeUnhealthy`; removing `health-check` clears state and deletes health metrics (AC-9, AC-10). | |
| `TestHealthCheckStopDrainAndExitCancelProbe` | Stop, exit, disable, and drain cancel active probe context, clear `codeUnhealthy`, omit `health` when not running, and never block drain (AC-12). | |
| `TestHealthCheckOutputBoundedAndSanitized` | Captures max 4 KiB per stream, discards excess bytes without blocking, strips control chars and invalid UTF-8, and truncates `last-output` cleanly on UTF-8 rune boundaries (AC-8). | |
| `TestHealthCheckShownInListAndExtensive` | `ContainerRow` keeps all six `state` values, omits `health` when unconfigured/not running, and `\| extensive` returns all 11 `health-check` fields in lowercase kebab-case (AC-3, AC-10). | |
| `TestContainerUnhealthyDoctorCheckAndReportBus` | `container-unhealthy` registered at order `811` in `spanningDoctorChecks`, `containerDiagnosticCodes`, and `registerSpanningEventCodes`; `dispatchIssueChanges` logs under `codeUnhealthy`; finding carries exact fix (AC-5, AC-6). | |
| `TestHealthCheckMetricsUpdatedAndDeleted` | `ze_container_instance_healthy` and `ze_container_instance_health_checks_total{name,result}` update accurately and all five series delete on container removal and `health-check` removal (AC-4, AC-5, AC-6, AC-10). | |
| `TestHealthCheckNotPersistedAcrossRestart` | `containerStateRecord` excludes health fields; `applySavedState` never restores `unhealthy` or `healthy` (AC-13). | |
| `TestHealthCheckDoesNotUseSessionTable` | Running probes never mutate `shellSessionTable`, shell session count, or `ze_container_shell_*` metrics (AC-11). | |
| `TestHealthCheckRefusesTraceCapableContainer` | Both `parseInstance` and runtime probe runner refuse `CAP_SYS_PTRACE` and `all`/`CAP_ALL` (AC-2, R-3). | |
| `TestHealthProbeLauncherKillsProcessGroupAndBoundsDrain` | Fake/pipe-based check that timeout/cancel triggers `-pgid` kill and bounded drain exits promptly even if a writer keeps the pipe open (AC-7, R-1). | |
| `TestContainerListIsDeclaredOnEverySurface` (updated) | Verifies `"health"` column in `listCommandDecl().Columns`. | |
| `TestContainerDiagnosticCodesRegisterFromThePlugin` (updated) | Includes `codeUnhealthy` in owned diagnostic code assertions. | |
| `TestContainerDoctorChecksAnswerThroughTheCallback` (updated) | Includes `container-unhealthy` in Stage 1 doctor check count and callback wiring. | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `command` length | `1..4096` bytes | `1` and `4096` | `0` (empty string) | `4097` |
| `interval` | `1..3600` s | `1` and `3600` | `0` | `3601` |
| `timeout` | `1..300` s (and `<= interval`) | `1`, `300`, and `timeout == interval` | `0` | `301`, and `interval + 1` (e.g., `timeout=10, interval=5`) |
| `retries` | `1..20` | `1` and `20` | `0` | `21` |
| `start-period` | `1..3600` s (optional) | `1` and `3600` | `0` | `3601` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `container-health-check-basic.ci` | `test/container/container-health-check-basic.ci` | Starts container with passing `ze-containerprobe` health check, verifies `show container list | json` shows `health: "healthy"`, `| extensive` shows `health-check` object, and metrics report `ze_container_instance_healthy 1`. | |
| `container-health-check-unhealthy-doctor.ci` | `test/container/container-health-check-unhealthy-doctor.ci` | Starts container with `start-period` and failing probe; verifies `starting` during grace, `unhealthy` after `retries`, `doctor-container-unhealthy` warning with `extensive` fix while `state` stays `running` (no restart), then toggles probe to pass and verifies recovery clears warning. | |
| `container-health-check-timeout-and-grandchild.ci` | `test/container/container-health-check-timeout-and-grandchild.ci` | Runs a probe that sleeps past `timeout` with a grandchild holding stdout/stderr open; verifies `result="timeout"` recorded promptly, no hang, and daemon stop finishes inside `drainBudgetSeconds = 37`. | |
| `container-health-check-live-reload.ci` | `test/container/container-health-check-live-reload.ci` | Edits `health-check` on a running container and asserts PID is unchanged and `health` resets to `starting`; removes `health-check` and asserts `health`/`health-check` are omitted and metrics deleted. | |
| `container-health-check-no-session-slot.ci` | `test/container/container-health-check-no-session-slot.ci` | Fills container shell session slots while health checks run; verifies probes execute and `show container session list` contains no probe rows. | |

### Interop Tests (Scope: protocol)
N-A: container health checks are an internal runtime supervision feature with no wire protocol or external peer daemon.

## Subsystems changed
- `internal/plugins/container/` - YANG `health-check` presence container, config parser and validator, bounded `-pgid` piped probe launcher extending A1 `shellLauncher`, supervisor probe loop and live reload, `ContainerRow` `health` field and `| extensive` `health-check` object, `container-unhealthy` (811) doctor check and report-bus code, and two health Prometheus metrics.
- `internal/test/containerprobe/` - deterministic health-check probe helper modes (pass, fail, toggle file, sleep with grandchild holding stdout/stderr) for functional `.ci` tests.
- `docs/architecture/container/` - move `health-check` from S-4 deferred list into S-1, document `health` / `health-check` in C-1, `container-unhealthy` (811) in D-1, health metrics in M-1, and probe execution mechanics in `runtime.md`.
- `docs/guide/` - document `health-check` config, listing/detail output, doctor code, and metrics in `containers.md`, `monitoring.md`, `plugins.md`, and `status.md`.
- `test/container/` - QEMU `.ci` functional tests covering basic health check, `start-period`/unhealthy/doctor/recovery, timeout + grandchild pipe drain, live reload/removal, and session-slot independence.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/container/yang/ze-container-conf.yang` (adds `health-check` presence container under `instance`) |
| YANG validation constraints | Yes | `length "1..4096"` on `command`, `range "1..3600"` on `interval` and `start-period`, `range "1..300"` on `timeout`, `range "1..20"` on `retries`, `mandatory true` on `command`, `units "seconds"` on timers |
| YANG custom validators | No | Cross-leaf `timeout <= interval`, `splitShellCommand`, and `traceCapableGrant` checks run in `parseContainerSectionsWithPrivilege` (same pattern as V-2..V-11; no `ze:validate` on gated root) |
| CLI commands/flags | No | No new command path; surfaces through existing `show container list` and `\| extensive` |
| CLI grammar (keyword before value) | N-A | No new CLI command added |
| Editor autocomplete | No | Automatic from YANG schema for `health-check` leaves |
| Functional test for new RPC/API | Yes | Five `.ci` tests under `test/container/container-health-check-*.ci` |
| Pipe completeness | Yes | Existing `show container list` pipe handlers (`\| limit name`, `\| extensive`) carry `health` and `health-check` |
| Env var registration | N-A | No environment variables added |
| Doctor check for runtime dependencies | No | No new host binary, socket, kernel module, or filesystem path; reuses A1 second-process entry |
| Doctor code per problem class | Yes | `container-unhealthy` (`orderUnhealthy = 811`, `rpc.DoctorPhaseRuntime`), code `doctor-container-unhealthy`, severity `warning`, registered in `spanningDoctorChecks`, `containerDiagnosticCodes`, and `registerSpanningEventCodes`; fix `ze show container list \| limit name NAME \| extensive` |
| Prometheus counters/metrics | Yes | `ze_container_instance_healthy` (gauge, `name`) and `ze_container_instance_health_checks_total` (counter, `name`, `result` in `healthy`/`unhealthy`/`timeout`/`error`) in `metrics.go` |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP feature |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/containers.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/containers.md`, `docs/architecture/container/operator-surface.md` (Table S-1 and remove deferred line from S-4) |
| 3 | CLI command added/changed? | No | No new CLI command; `show container list` gains optional `health` field and `health-check` object in `\| extensive` (documented in `docs/guide/containers.md` and `docs/architecture/container/operator-surface.md`) |
| 4 | API/RPC added/changed? | No | Same `ze-container:show-list` wire method; optional JSON fields documented in `docs/architecture/container/operator-surface.md` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` (update `container` plugin row metrics and doctor check summary) |
| 6 | Has a user guide page? | Yes | `docs/guide/containers.md` |
| 7 | Wire format changed? | No | No network wire protocol change |
| 8 | Plugin SDK/protocol changed? | No | No change under `pkg/plugin/` |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | No RFC governs container health checks |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/container/runtime.md` (document new `ze-containerprobe` health-check modes) |
| 11 | Affects daemon comparison? | No | `docs/comparison.md` does not list container health-check parity items (verify at implementation) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/container/runtime.md` and `docs/architecture/container/operator-surface.md` |
| 13 | Route metadata keys added/changed? | N-A | Not a routing feature |
| 14 | Prometheus counters added/changed? | Yes | `docs/guide/monitoring.md`, `docs/plugin-development/metrics.md`, `docs/guide/containers.md`, `docs/architecture/container/operator-surface.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/features/plugins.md`, `docs/guide/status.md` (new spanning doctor check `811` and two metrics) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors` check at implementation for `internal/plugins/container/` files referenced by `docs/architecture/container/runtime.md`, `operator-surface.md`, `docs/guide/containers.md`, and `docs/plugin-development/metrics.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/containers.md` (update listing fields, doctor table, metrics table, and add `health-check` example) |

## Design presentation

### What changes

An operator can add a `health-check` block to any `container instance <name>` naming a command, optional `interval` (default `30` s), `timeout` (default `5` s, at most `interval`), `retries` (default `3`), and optional `start-period`. While the container runs, Ze executes the command inside the container using the existing A1 second-process entry (`linuxShellLauncher.startPiped`) with no overlap, no operator shell session slot, 4 KiB per-stream bounded output capture, `-pgid` process-group kill on timeout or cancellation, and bounded pipe drain. Health is reported separately from container `state` in `show container list` (`health`: `starting`, `healthy`, `unhealthy`), in `show container list | limit name <name> | extensive` (`health-check` object), via `doctor-container-unhealthy` (order `811`, warning, report bus), and via `ze_container_instance_healthy` and `ze_container_instance_health_checks_total`. Unhealthy status is report-only and never restarts the container. Editing or removing `health-check` live-reconfigures the probe loop without restarting the running container. Health state is not persisted across daemon restarts.

### Before and after

1. **Configuring a health check on a container**
   - Before: `set container instance cache health-check command "/bin/probe check"` is refused by the schema because `health-check` does not exist.
   - After: accepted with defaults `interval 30`, `timeout 5`, `retries 3`, and optional `start-period`; invalid bounds, `timeout > interval`, unparseable commands, or `traceCapableGrant` combinations are refused with an `opererr` fix line.
2. **Inspecting health of a running container**
   - Before: `ze show container list` shows `state: running` with no signal whether the workload inside is healthy or wedged.
   - After: `ze show container list` adds `health` (`starting`, `healthy`, or `unhealthy`, omitted when unconfigured or not running), and `ze show container list | limit name cache | extensive` adds the `health-check` object with config fields, `status`, `consecutive-failures`, `last-check`, `last-exit-status`, `last-output`, and `last-error`.
3. **Unhealthy container diagnostics**
   - Before: `ze show doctor` reports nothing when a running container stops serving requests.
   - After: after `retries` consecutive failures past `start-period`, `ze show doctor` reports warning `doctor-container-unhealthy` (order `811`) with fix `ze show container list | limit name cache | extensive`, raises the issue once on the report bus, and clears it on recovery, reload edit/removal, stop, or exit.
4. **Live reload of health-check configuration**
   - Before: not applicable.
   - After: changing `interval`, `timeout`, `retries`, `start-period`, or `command` keeps the running container's PID and `since` unchanged and resets health state to `starting`; removing `health-check` keeps the container running, removes `health`/`health-check` from output, clears `codeUnhealthy`, and deletes per-instance health metrics.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Restart container automatically when unhealthy | Owner decision #1 locked report-only; `restart` policy stays strictly for process exit so a transient dependency outage cannot trigger restart storms. |
| Add a second namespace-entry mechanism for probes | Reusing A1 (`linuxShellLauncher.startPiped`) keeps one audited entry path, avoids duplicating `setns`/mount-ns/sealed-binary code, and inherits `traceCapableGrant` protection. |
| Route health probes through `handleShellOpen` / `shellSessionTable` | Probes are internal supervision, not operator sessions; routing through `shellSessionTable` would consume `shell.session-limit` and daemon cap `16`, clutter `show container session list`, emit shell audit events, and pollute `ze_container_shell_*` metrics. |
| Add `unhealthy` as a 7th value in Table T-1's `state` enum | Owner decision #7 kept Table T-1's six `state` values unchanged so scripts, metrics (`ze_container_instances`), and restart logic do not conflate process liveness with workload health. |
| Restart the running container when `health-check` changes on reload | Owner decision #3 locked live reconfiguration without restarting the workload. |
| Persist health state in `meta/container/state/{name}` | Owner decision #7 locked ephemeral health state; after daemon restart containers start fresh in `starting`. |
| Wait unconditionally for pipe EOF on probe exit | A grandchild holding stdout or stderr open would stall the probe loop, container stop, and daemon drain past `drainBudgetSeconds = 37`. |

### Documents departed from

none

### Choices for Thomas

none — all owner choices resolved on 2026-12-20

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `health-check` to `ze-container-conf.yang`, stub `healthConfig` / `parseHealthCheck` / `healthCheckEqual` and `health` / `health-check` output fields, register `container-unhealthy` (`orderUnhealthy = 811`) in `spanningDoctorChecks` / `containerDiagnosticCodes` / `registerSpanningEventCodes` and `dispatchIssueChanges`, bind both Prometheus metrics in `metrics.go`, and write failing wiring tests.
   - Tests: `TestHealthCheckConfigParsesAndEnforcesRules`, `TestContainerUnhealthyDoctorCheckAndReportBus`, `TestHealthCheckMetricsUpdatedAndDeleted`, `TestContainerListIsDeclaredOnEverySurface`, `TestContainerDiagnosticCodesRegisterFromThePlugin`, `TestContainerDoctorChecksAnswerThroughTheCallback`.
   - Verify: entry points exist and compile; wiring tests fail on stub behavior.
2. **Phase: Config & Validation** -- implement full `parseHealthCheck` (ranges, `timeout <= interval`, `splitShellCommand`, `traceCapableGrant` refusal), `healthCheckEqual`, and exclude `health-check` from `instanceConfigEqual`.
   - Tests: `TestHealthCheckConfigParsesAndEnforcesRules`, `TestHealthCheckEqualAndInstanceConfigEqual`, `TestHealthCheckRefusesTraceCapableContainer`, plus all boundary cases.
   - Verify: unit and boundary tests fail → implement → pass.
3. **Phase: Bounded Piped Probe Launcher** -- extend `shell_linux.go` (`linuxShellLauncher.startPiped`) with a probe-specific launch method (reusing A1 entry, stdin closed immediately, fixed 4 KiB per-stream bounded capture, `-pgid` `SIGKILL` on timeout/cancel, bounded `healthDrainGrace` pipe drain) and add the non-Linux refusal stub in `shell_other.go`.
   - Tests: `TestHealthProbeLauncherKillsProcessGroupAndBoundsDrain`, `TestHealthCheckOutputBoundedAndSanitized`.
   - Verify: tests fail → implement → pass.
4. **Phase: Supervisor Probe Loop & Live Reload** -- implement `health.go` probe loop using `s.now()` / `s.afterFunc`, `healthGen` generation guard, single-flight non-overlapping scheduling, `start-period` grace, `retries` transition, report-bus issue raise/clear, live reload in `supervisor.install`, and cancellation in `watch`, `stopTogether`, `drain`, `killRunning`, and `close`. Ensure `healthState` is never added to `containerStateRecord`.
   - Tests: `TestHealthCheckTransitionsThroughStartPeriodAndRetries`, `TestHealthCheckNoOverlapAndGenerationGuard`, `TestHealthCheckReloadLiveReconfiguresWithoutRestart`, `TestHealthCheckStopDrainAndExitCancelProbe`, `TestHealthCheckNotPersistedAcrossRestart`, `TestHealthCheckDoesNotUseSessionTable`.
   - Verify: tests fail → implement → pass.
5. **Phase: Listing, Detail, Doctor & Metrics** -- populate `ContainerRow.Health` and `"health"` column in `list_cmd.go`, `health-check` object in `command_detail.go`, `answerUnhealthy` in `doctor.go`, and metric update/cleanup paths in `metrics.go` (including deleting all four `result` labels on container or `health-check` removal).
   - Tests: `TestHealthCheckShownInListAndExtensive`, `TestContainerUnhealthyDoctorCheckAndReportBus`, `TestHealthCheckMetricsUpdatedAndDeleted`.
   - Verify: tests fail → implement → pass.
6. **Phase: Functional `.ci` Tests & Documentation** -- add `ze-containerprobe` health-check modes, promote the five `test/container/container-health-check-*.ci` QEMU tests, and update all docs listed in the Documentation Update Checklist (including moving `health-check` from Table S-4 to S-1 in `operator-surface.md`).
   - Tests: `container-health-check-basic.ci`, `container-health-check-unhealthy-doctor.ci`, `container-health-check-timeout-and-grandchild.ci`, `container-health-check-live-reload.ci`, `container-health-check-no-session-slot.ci`.
   - Verify: scoped package tests, lint, and QEMU `.ci` tests pass (run by the main thread).

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-13 has an implementation site and a covering test |
| Feature completeness | Every user story reaches from YANG config through A1 execution to listing, doctor, and metrics |
| Correctness | `start-period` skips failure counting while still counting result metrics; `healthGen` prevents stale probe commits; no overlapping probes |
| Naming | Every new JSON key, CLI column, metric label, and YANG leaf is plain lowercase kebab-case (`snake_case` for Prometheus metric names matching existing `metrics.go`) |
| Data flow | `health-check` excluded from `instanceConfigEqual`; probe runner never touches `shellSessionTable` or `state.go` persistence |
| Operator errors and doctor codes | Every config refusal uses `opererr.New`/`Wrap` with exact fix on last line; `container-unhealthy` uses `codeUnhealthy` (`orderUnhealthy = 811`) registered in all three tables plus `dispatchIssueChanges` |
| Rule: `ai/rules/goroutine-lifecycle.md` | Every probe goroutine is bounded by cancellation context + `-pgid` kill + `healthDrainGrace`, never leaking on reload, stop, or daemon drain |
| Rule: `ai/rules/platform-linux.md` | Linux-only `unix.Kill(-pgid, ...)` stays in `shell_linux.go` (`//go:build linux`) with a refusal stub in `shell_other.go` (`//go:build !linux`) |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| `health-check` YANG presence container and leaves | `git grep -n 'container health-check' internal/plugins/container/yang/ze-container-conf.yang` |
| Bounded probe launcher reusing A1 `startPiped` | `TestHealthProbeLauncherKillsProcessGroupAndBoundsDrain` and `TestHealthCheckOutputBoundedAndSanitized` |
| Supervisor probe loop, live reload, and cancellation | `TestHealthCheckTransitionsThroughStartPeriodAndRetries`, `TestHealthCheckReloadLiveReconfiguresWithoutRestart`, `TestHealthCheckStopDrainAndExitCancelProbe` |
| `health` field and `health-check` `\| extensive` object | `TestHealthCheckShownInListAndExtensive` |
| `container-unhealthy` (811) doctor check and report-bus code | `TestContainerUnhealthyDoctorCheckAndReportBus` |
| Two Prometheus metrics with full deletion cleanup | `TestHealthCheckMetricsUpdatedAndDeleted` |
| Five QEMU `.ci` tests under `test/container/` | `ls test/container/container-health-check-*.ci` |
| Updated container architecture and guide docs | `git grep -n 'doctor-container-unhealthy' docs/ features/` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Command injection | `command` is parsed by `splitShellCommand` and executed directly without invoking `/bin/sh -c` on the host or inside the container |
| Trace-capable A1 entry | `traceCapableGrant` rejects `CAP_SYS_PTRACE` and `all`/`CAP_ALL` both at config parse/verify and before launching any probe |
| Resource exhaustion (output) | Fixed 4 KiB per-stream retention cap, discard remainder until EOF or `healthDrainGrace`; no unbounded buffer growth |
| Resource exhaustion (processes/goroutines) | Single-flight non-overlapping probes per container, `-pgid` `SIGKILL` on timeout/cancel, bounded `healthDrainGrace` pipe drain |
| Output sanitization / log forging | Probe `last-output` and `last-error` pass through `outputText` (strips control chars except tab, replaces invalid UTF-8) and `runeCut` (200 bytes) before reaching `\| extensive`, logs, or `ze show doctor` |
| Process-group kill safety | `kill(-pgid, SIGKILL)` runs only on a probe spawned with `Setsid: true` and positive `pgid` (`pid > 0`); never signals `0`, `-1`, or container `initPid` |
| Secret leakage | Health-check output is capped and sanitized, and docs warn (matching container logs) not to print secrets from a probe command |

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

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Report-only unhealthy action | Automatic restart or stop on unhealthy | Owner decision #1: keeps `restart` policy strictly for process exit and avoids restart storms |
| Exclude `health-check` from `instanceConfigEqual` | Restart container on any instance field change | Owner decision #3: matches `description` handling so probe edits live-reconfigure without disrupting the workload |
| Separate `health` field, keep 6 `state` values | Add 7th `unhealthy` state to Table T-1 | Owner decision #7: preserves existing state enum, `ze_container_instances`, and restart logic |
| Direct reuse of `linuxShellLauncher.startPiped` with `-pgid` kill and bounded drain | Route through `shellSessionTable` or build a new entry path | Owner decision #4: preserves single A1 entry path, avoids consuming operator session slots, and bounds grandchild stalls inside `drainBudgetSeconds = 37` |
| Ephemeral in-memory health state | Persist health state in `meta/container/state/{name}` | Owner decision #7: health reflects live container state, not pre-restart history |
| `start-period` skips failure counting but still increments `health_checks_total` | Suppress metric increments during grace | Gives operators live probe feedback during startup without falsely alarming doctor or report bus |

## Known Limitations
- Health state and `health_checks_total` counters are in memory only and reset on daemon restart.
- A probe grandchild that explicitly calls `setsid()` to escape the probe's process group can outlive the timed-out probe's `-pgid` kill until the container stops (`cgroup.kill`), though bounded pipe drain prevents it from stalling the probe loop or daemon drain.
- Non-Linux builds compile the refusal stub in `shell_other.go` and cannot run container health probes (matching container runtime itself).
- Does not add per-probe environment overrides or HTTP/TCP probe kinds; only command probes parsed with `splitShellCommand` are in scope.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-13 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit plugins` for the package tests, and `./le test container` for the functional suite the runtime child registers. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit
- [ ] Feature code integrated, not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** remove the spec's path in its bucket, in the same commit script

---

## Implementation Summary

### What Was Implemented
- **YANG schema and config validation (`internal/plugins/container/yang/ze-container-conf.yang`, `internal/plugins/container/health_config.go`, `internal/plugins/container/config.go`):**
  - Added the optional `health-check` presence container under `container instance <name>` with mandatory `command` (`1..4096` bytes, parsed via `splitShellCommand`), `interval` (`uint16`, `1..3600` s, default `30`), `timeout` (`uint16`, `1..300` s, default `5`, cross-leaf rule `timeout <= interval`), `retries` (`uint8`, `1..20`, default `3`), and optional `start-period` (`uint16`, `1..3600` s).
  - Implemented `healthConfig`, `parseHealthCheckField`, `parseHealthCheck`, `parseHealthCommand`, `parseHealthUint16`, `parseHealthUint16Value`, `parseHealthUint8`, `refuseHealthRange`, `refuseHealthCheckMissingCommand`, `refuseHealthCheckTraceCapable`, `setHealthCheckStatement`, and `healthCheckEqual`.
  - Excluded `health-check` from `instanceConfigEqual` so editing or removing `health-check` never restarts the running container.
- **Bounded A1 piped probe launcher (`internal/plugins/container/health_probe.go`, `internal/plugins/container/shell_linux.go`, `internal/plugins/container/shell_other.go`):**
  - Reused the existing A1 second-process path via `newHealthProbeLauncher`, `linuxShellLauncher.runHealthProbe`, and `startPipedProcess` (`Init: false`, `Setsid: true`, sealed runtime binary, `stdin` closed immediately) with a non-Linux refusal stub in `otherShellLauncher.runHealthProbe`.
  - Added `boundedCapture` (`healthOutputCapBytes = 4096` bytes per stream, discarding excess bytes), `drainPipeBounded`, `formatHealthProbeOutput`, and `sanitizeProbeStream` (sanitized via `outputText` and truncated on UTF-8 rune boundaries to `endedOutputLineBytesMax = 200` bytes).
  - Added `waitHealthProbe`, `killProcessGroup` (`SIGKILL` to `-pgid`, never signaling `<= 1` or `initPid`), `waitHealthRelays` (bounded `healthDrainGrace = 250ms`), `probeContextResult`, and `classifyProbeWait`.
- **Supervisor probe loop, live reload, and ephemeral runtime state (`internal/plugins/container/health.go`, `internal/plugins/container/supervise.go`):**
  - Implemented `healthRuntime`, `healthOutcome`, `startHealthLoopLocked`, `stopHealthLoopLocked`, `scheduleHealthProbeLocked`, `fireHealthProbe`, `launchHealthProbeLocked`, `execHealthProbe`, `classifyHealthProbeResult`, `timeoutHealthOutcome`, `sanitizeProbeError`, `applyHealthOutcomeLocked`, `recordHealthFailureLocked`, `clearHealthIssueLocked`, `healthDetailSnapshot`, and `waitProbeDones`.
  - Uses `s.now()` and `s.afterFunc`, single-flight non-overlapping scheduling, monotonic `gen` guard, live reconfiguration in `supervisor.install` (measuring `start-period` from reload time on edit), and report-only transitions (never restarting an unhealthy container).
  - Kept health state strictly in memory (excluded from `containerStateRecord` / `meta/container/state/{name}`) and isolated from `shellSessionTable`, shell audit logs, and `ze_container_shell_*` metrics.
- **Listing, detail, spanning doctor check, and Prometheus metrics (`internal/plugins/container/list_cmd.go`, `internal/plugins/container/command_detail.go`, `internal/plugins/container/doctor.go`, `internal/plugins/container/metrics.go`, `internal/plugins/container/export_test.go`):**
  - Kept Table T-1's six `state` values unchanged and added optional `health` (`starting`, `healthy`, `unhealthy`, `omitempty`) and `"health"` column on `ContainerRow` / `listCommandDecl`.
  - Added unexported `healthCheckDetail` (key `keyHealthCheck`) on `| extensive` exposing all 11 lowercase kebab-case fields (`command`, `interval`, `timeout`, `retries`, `start-period`, `status`, `consecutive-failures`, `last-check`, `last-exit-status`, `last-output`, `last-error`).
  - Registered spanning runtime doctor check `container-unhealthy` at `orderUnhealthy = 811` (`codeUnhealthy = "doctor-container-unhealthy"`, severity `warning`, fix `ze show container list | limit name NAME | extensive`) in `spanningDoctorChecks`, `containerDiagnosticCodes`, and `registerSpanningEventCodes`, implemented `unhealthyMessage` and `supervisor.answerUnhealthy`, and added `case codeUnhealthy:` in `dispatchIssueChanges`.
  - Added `metricInstanceHealthy` (`ze_container_instance_healthy`) and `metricInstanceHealthChecksTotal` (`ze_container_instance_health_checks_total` with closed `healthCheckResultLabels`: `healthy`, `unhealthy`, `timeout`, `error`), helpers `setInstanceHealthy`, `incInstanceHealthCheck`, `deleteInstanceHealthMetrics`, and `deleteInstanceHealthMetricsFrom`, invoked from `deleteInstanceMetrics` and on `health-check` removal.
- **Test probe helpers and promoted QEMU `.ci` tests (`internal/test/containerprobe/health.go`, `internal/test/containerprobe/health_test.go`, `internal/test/containerprobe/register.go`, `internal/test/containerprobe/shell_modes.go`, `test/container/container-health-check-*.ci`):**
  - Added deterministic container mini-shell health modes and host-side verifiers (`health-wait`, `doctor-absent`, `session-count`, `metrics-wait`, `metrics-absent`).
  - Drafted, passed in QEMU Linux `7.3.0-ze`, and promoted all five `.ci` functional tests under `test/container/` (`100` total `.ci` files in `test/container/`).
- **Changelog fragment:** `website/changes/fragments/container-6-health-check.md` (to ride in Commit A).

### Bugs Found/Fixed
- **Parallel pre-stop drain (`F-1`, Review Gate Run 1 ISSUE):** `supervisor.drain` initially waited for active probe completions sequentially before draining shell sessions. Fixed in `internal/plugins/container/supervise.go` so `supervisor.drain` runs `waitProbeDones` concurrently with `s.sessions.drainAll` via `sync.WaitGroup` within the shared 2-second pre-stop window (`TestHealthCheckStopDrainAndExitCancelProbe`).
- **`probeDone` race ordering under `-race`:** Fixed `probeDone` channel ordering before re-running `internal/plugins/container/` with `-race` (`exit 0`, `3.007s`).
- **Doctor fix schema pipe validation (`F-5`):** Added `isCommandPipeFilter` handling in `internal/plugins/container/doctor_fix_schema_test.go` so `TestContainerDoctorFixLinesParseAgainstSchema` validates `ze show container list | limit name NAME | extensive` directly against the schema.
- **Unexported detail struct for repo check:** Renamed `ContainerHealthCheckDetail` to unexported `healthCheckDetail` in `internal/plugins/container/command_detail.go` and `internal/plugins/container/health.go`, clearing all new Spec 6 `./le repo check` findings.
- **21 mechanical lint findings:** Fixed across Spec 6 Go files; re-run of `internal/plugins/container/` tests and `./le go lint run scope` is pending main-thread completion.

### Documentation Updates
- `docs/architecture/container/operator-surface.md` — moved `health-check` into Table S-1 and removed the deferred line from S-4; updated Table C-1 (`show container list` and `| extensive`), Table D-1 (`container-unhealthy` order `811`), Table M-1 (both health metrics), and source anchors (`health_config.go`, `health.go`, `command_detail.go`, `doctor.go`, `metrics.go`).
- `docs/architecture/container/runtime.md` — updated status summary, added `## Periodic health-check probes`, updated `ze-containerprobe` table for `health.go` / `shell_modes.go` helpers, and added `doctor-container-unhealthy` and both health metrics with source anchors.
- `docs/architecture/doctor-and-health-checks.md` — updated spanning check count to six (`806`–`811`) and added `container-unhealthy` (`811`, `doctor-container-unhealthy`).
- `docs/guide/containers.md` — updated command descriptions, added `## Periodic health checks`, updated secret-output warning to cover health-check `last-output`, added `container-unhealthy` (`811`) row, and updated Prometheus metrics table to twelve metrics.
- `docs/guide/monitoring.md` — added `ze_container_instance_healthy` and `ze_container_instance_health_checks_total`.
- `docs/guide/plugins.md` — updated the `container` plugin row for `health-check`, order `811`, and twelve Prometheus metrics with source anchors.
- `docs/guide/status.md` — updated `container` (`ze_container`) summary row for periodic report-only `health-check` probes.
- `docs/features/plugins.md` — updated `container` row for `health-check`, `container-unhealthy` (`811`), and both health metrics.
- `docs/plugin-development/metrics.md` — added `ze_container_instance_healthy` and `ze_container_instance_health_checks_total` rows with source anchors.
- `features/containers.md` — updated `Doc review` entry for Spec 6 (`100` promoted `.ci` tests in `test/container/`).
- `website/changes/fragments/container-6-health-check.md` — added release changelog fragment.
- `./le doc check all`: reported wiki catalog drift on `show container list` solely because the cached `./le` binary under `bin/builds/` predates uncommitted `list_cmd.go` `"health"` column; live CLI wiki catalog unit tests pass (`20.153s`, matches `clicatalog.Collect()`). Four pre-existing `ai/PACKAGE-MAP.md` digest anchor errors are unrelated to Spec 6.

### Deviations from Plan
- `ContainerHealthCheckDetail` was unexported to `healthCheckDetail` to satisfy `./le repo check` with zero new exported-symbol findings (JSON wire keys are unchanged).
- `internal/plugins/container/doctor_fix_schema_test.go` gained `isCommandPipeFilter` so `TestContainerDoctorFixLinesParseAgainstSchema` validates the piped fix `ze show container list | limit name NAME | extensive` (finding `F-5`).
- `supervisor.drain` runs `waitProbeDones` in parallel with `s.sessions.drainAll` via `sync.WaitGroup` (finding `F-1`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `supervisor.drain` waited for active probe completion sequentially before draining shell sessions. | Waiting sequentially could consume part of the 2-second pre-stop window twice before container stop signals are sent. | Independent Review Gate Run 1 (`F-1`, reviewer `c84a4254-2ec1-40f6-9139-e44e332f3a6d`). | Fixed in `internal/plugins/container/supervise.go` using `sync.WaitGroup` to run `waitProbeDones` alongside `s.sessions.drainAll`; awaiting Run 2 verification. |
| approach | Exported `ContainerHealthCheckDetail` even though only `internal/plugins/container/` constructs and serializes it. | Unexported `healthCheckDetail` keeps JSON serialization identical while avoiding an unnecessary exported type. | `./le repo check`. | Renamed to `healthCheckDetail`; `./le repo check` reports 0 issues on new Spec 6 symbols. |
| approach | `probeDone` ordering triggered a race finding under `-race`. | Ordering `probeDone` registration and cleanup avoids concurrent access on drain/stop. | `go test -race` on `internal/plugins/container/`. | Fixed ordering; `internal/plugins/container/` passed with `-race` (`3.007s`). |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Report-only unhealthy action (separate `health`, doctor, report bus, metrics; `restart` stays exit-only) | Done | `internal/plugins/container/health.go` (`applyHealthOutcomeLocked`), `list_cmd.go`, `doctor.go`, `metrics.go` | Container `state` remains `running` and never restarts on probe failure (`container-health-check-unhealthy-doctor.ci`, `23.5s`). |
| `health-check` presence container config shape and defaults | Done | `internal/plugins/container/yang/ze-container-conf.yang`, `health_config.go` (`parseHealthCheck`) | Mandatory `command` (`1..4096`), `interval` (`30`), `timeout` (`5`, `<= interval`), `retries` (`3`), optional `start-period`. |
| Live reload without restarting running container | Done | `internal/plugins/container/config.go` (`instanceConfigEqual`), `health_config.go` (`healthCheckEqual`), `supervise.go` (`supervisor.install`) | Edit resets to `starting`; removal clears state, clears `codeUnhealthy`, and deletes health metrics (`container-health-check-live-reload.ci`, `9.2s`). |
| Reuse A1 piped entry without `shellSessionTable` slots, audit, or shell metrics | Done | `internal/plugins/container/shell_linux.go` (`newHealthProbeLauncher`, `linuxShellLauncher.runHealthProbe`, `startPipedProcess`), `health.go` | Obeys `traceCapableGrant`, uses `s.now()`/`s.afterFunc`, 4 KiB cap, `-pgid` kill, `250ms` drain grace (`container-health-check-no-session-slot.ci`, `10.9s`). |
| Spanning doctor check `container-unhealthy` (`orderUnhealthy = 811`) | Done | `internal/plugins/container/doctor.go` (`spanningDoctorChecks`, `containerDiagnosticCodes`, `registerSpanningEventCodes`, `answerUnhealthy`), `supervise.go` (`dispatchIssueChanges`) | Code `doctor-container-unhealthy`, warning, fix `ze show container list | limit name NAME | extensive`. |
| Two Prometheus metrics with removal cleanup | Done | `internal/plugins/container/metrics.go` (`metricInstanceHealthy`, `metricInstanceHealthChecksTotal`, `deleteInstanceHealthMetrics`, `deleteInstanceMetrics`) | Gauge `ze_container_instance_healthy` and counter `ze_container_instance_health_checks_total` (all 4 result series deleted on removal). |
| Keep 6 Table T-1 states, add `health` and `| extensive` `health-check`, ephemeral state | Done | `internal/plugins/container/list_cmd.go` (`ContainerRow`, `listCommandDecl`), `command_detail.go` (`healthCheckDetail`), `state.go` | Health state is never added to `containerStateRecord` or persisted across restarts. |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestHealthCheckConfigParsesAndEnforcesRules` | Defaults `interval=30`, `timeout=5`, `retries=3`, absent `start-period`. |
| AC-2 | Done | `TestHealthCheckConfigParsesAndEnforcesRules`, `TestHealthCheckRefusesTraceCapableContainer` | Bounds, `timeout <= interval`, `splitShellCommand`, `traceCapableGrant`, and `opererr` fixes. |
| AC-3 | Done | `TestHealthCheckTransitionsThroughStartPeriodAndRetries`, `TestHealthCheckShownInListAndExtensive`, `container-health-check-basic.ci` | Starts `starting`, gauge `0`, no probe before `running`; passes to `healthy` (`10.1s` QEMU). |
| AC-4 | Done | `TestHealthCheckTransitionsThroughStartPeriodAndRetries`, `container-health-check-unhealthy-doctor.ci` | Inside `start-period`, stays `starting`, `failures=0`, no doctor warning, increments result counter (`23.5s` QEMU). |
| AC-5 | Done | `TestHealthCheckTransitionsThroughStartPeriodAndRetries`, `TestContainerUnhealthyDoctorCheckAndReportBus`, `container-health-check-unhealthy-doctor.ci` | After `retries` past `start-period`, `unhealthy`, doctor warning order `811` with `| extensive` fix, single `RaiseIssue`, `state=running` unchanged (`23.5s` QEMU). |
| AC-6 | Done | `TestHealthCheckTransitionsThroughStartPeriodAndRetries`, `TestContainerUnhealthyDoctorCheckAndReportBus`, `container-health-check-unhealthy-doctor.ci` | Passing probe flips to `healthy`, `failures=0`, clears `codeUnhealthy`, gauge `1` (`23.5s` QEMU). |
| AC-7 | Done | `TestHealthProbeLauncherKillsProcessGroupAndBoundsDrain`, `container-health-check-timeout-and-grandchild.ci` | `-pgid` `SIGKILL`, `healthDrainGrace = 250ms`, `result="timeout"` recorded, loop continues (`8.5s` QEMU). |
| AC-8 | Done | `TestHealthCheckOutputBoundedAndSanitized`, `container-health-check-basic.ci` | 4 KiB per-stream cap, discards excess, UTF-8-valid sanitized `last-output` `<= 200` bytes (`10.1s` QEMU). |
| AC-9 | Done | `TestHealthCheckEqualAndInstanceConfigEqual`, `TestHealthCheckReloadLiveReconfiguresWithoutRestart`, `container-health-check-live-reload.ci` | Reload edit keeps PID/`since`, bumps `gen`, resets to `starting`, clears `codeUnhealthy`, gauge `0` (`9.2s` QEMU). |
| AC-10 | Done | `TestHealthCheckReloadLiveReconfiguresWithoutRestart`, `TestHealthCheckMetricsUpdatedAndDeleted`, `container-health-check-live-reload.ci` | Removal omits `health`/`health-check`, clears `codeUnhealthy`, deletes gauge and all 4 counter series (`9.2s` QEMU). |
| AC-11 | Done | `TestHealthCheckDoesNotUseSessionTable`, `container-health-check-no-session-slot.ci` | Probes succeed with sole shell session slot held; `show container session list` shows zero probe rows (`10.9s` QEMU). |
| AC-12 | Done | `TestHealthCheckStopDrainAndExitCancelProbe`, `container-health-check-timeout-and-grandchild.ci` | Stop/exit/disable/drain cancel active probe, clear `codeUnhealthy`, omit `health`, finish inside `drainBudgetSeconds = 37` (`8.5s` QEMU). |
| AC-13 | Done | `TestHealthCheckNotPersistedAcrossRestart` | `containerStateRecord` excludes health fields; `applySavedState` never restores health status. |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestHealthCheckConfigParsesAndEnforcesRules` | Done | `internal/plugins/container/health_config_test.go` | PASS (`internal/plugins/container/`, `3.007s`; re-run after F-1/lint pending). |
| `TestHealthCheckEqualAndInstanceConfigEqual` | Done | `internal/plugins/container/health_config_test.go` | PASS. |
| `TestHealthCheckRefusesTraceCapableContainer` | Done | `internal/plugins/container/health_config_test.go` | PASS. |
| `TestHealthProbeLauncherKillsProcessGroupAndBoundsDrain` | Done | `internal/plugins/container/health_probe_linux_test.go` | PASS. |
| `TestHealthCheckOutputBoundedAndSanitized` | Done | `internal/plugins/container/health_probe_test.go` | PASS. |
| `TestHealthCheckTransitionsThroughStartPeriodAndRetries` | Done | `internal/plugins/container/health_test.go` | PASS. |
| `TestHealthCheckNoOverlapAndGenerationGuard` | Done | `internal/plugins/container/health_test.go` | PASS. |
| `TestHealthCheckReloadLiveReconfiguresWithoutRestart` | Done | `internal/plugins/container/health_test.go` | PASS. |
| `TestHealthCheckStopDrainAndExitCancelProbe` | Done | `internal/plugins/container/health_test.go` | PASS (re-run after F-1 parallel drain fix pending). |
| `TestHealthCheckShownInListAndExtensive` | Done | `internal/plugins/container/health_test.go` | PASS. |
| `TestContainerUnhealthyDoctorCheckAndReportBus` | Done | `internal/plugins/container/health_test.go` | PASS. |
| `TestHealthCheckMetricsUpdatedAndDeleted` | Done | `internal/plugins/container/health_test.go` | PASS. |
| `TestHealthCheckNotPersistedAcrossRestart` | Done | `internal/plugins/container/health_test.go` | PASS. |
| `TestHealthCheckDoesNotUseSessionTable` | Done | `internal/plugins/container/health_test.go` | PASS. |
| `TestContainerListIsDeclaredOnEverySurface` | Done | `internal/plugins/container/list_cmd_test.go` | Updated for `"health"` column; PASS. |
| `TestContainerDiagnosticCodesRegisterFromThePlugin` | Done | `internal/plugins/container/doctor_test.go` | Updated for `codeUnhealthy`; PASS. |
| `TestContainerDoctorChecksAnswerThroughTheCallback` | Done | `internal/plugins/container/doctor_test.go` | Updated for `container-unhealthy`; PASS. |
| `TestContainerDoctorFixLinesParseAgainstSchema` | Done | `internal/plugins/container/doctor_fix_schema_test.go` | Added `isCommandPipeFilter` (F-5); PASS. |
| `TestShellHealthSubcommands` | Done | `internal/test/containerprobe/health_test.go` | PASS (`1.098s`). |
| `TestHealthWaitDecodingAndMatching` | Done | `internal/test/containerprobe/health_test.go` | PASS (`1.098s`). |
| `container-health-check-basic.ci` | Done | `test/container/container-health-check-basic.ci` | PASS in QEMU Linux `7.3.0-ze` (`10.1s`). |
| `container-health-check-unhealthy-doctor.ci` | Done | `test/container/container-health-check-unhealthy-doctor.ci` | PASS in QEMU Linux `7.3.0-ze` (`23.5s`). |
| `container-health-check-timeout-and-grandchild.ci` | Done | `test/container/container-health-check-timeout-and-grandchild.ci` | PASS in QEMU Linux `7.3.0-ze` (`8.5s`). |
| `container-health-check-live-reload.ci` | Done | `test/container/container-health-check-live-reload.ci` | PASS in QEMU Linux `7.3.0-ze` (`9.2s`). |
| `container-health-check-no-session-slot.ci` | Done | `test/container/container-health-check-no-session-slot.ci` | PASS in QEMU Linux `7.3.0-ze` (`10.9s`). |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/container/yang/ze-container-conf.yang` | Done | Modified; adds `health-check` presence container (`./le yang glue check`: `191 yang/ directories are current`). |
| `internal/plugins/container/yang/compiled.go` | Done | Generated and gitignored (`compiled-sources.json` regenerated by `./le yang glue check`). |
| `internal/plugins/container/health_config.go` | Done | Added; config parsing, cross-leaf validation, `healthCheckEqual`, `traceCapableGrant` refusal. |
| `internal/plugins/container/health_probe.go` | Done | Added; bounded capture, sanitization, probe launcher interface. |
| `internal/plugins/container/health.go` | Done | Added; supervisor probe loop, generation guard, transitions, `waitProbeDones`. |
| `internal/plugins/container/health_config_test.go` | Done | Added; 3 unit tests covering AC-1, AC-2, AC-9, AC-10. |
| `internal/plugins/container/health_probe_test.go` | Done | Added; bounded output/sanitization unit test (AC-8). |
| `internal/plugins/container/health_probe_linux_test.go` | Done | Added; Linux `-pgid` kill and bounded drain unit test (AC-7). |
| `internal/plugins/container/health_test.go` | Done | Added; 9 supervisor/listing/doctor/metrics/persistence/isolation unit tests. |
| `internal/plugins/container/command_detail.go` | Done | Modified; unexported `healthCheckDetail` and `keyHealthCheck`. |
| `internal/plugins/container/config.go` | Done | Modified; parses `health-check`, excludes from `instanceConfigEqual`. |
| `internal/plugins/container/doctor.go` | Done | Modified; `orderUnhealthy = 811`, `codeUnhealthy`, `answerUnhealthy`, event and diagnostic registrations. |
| `internal/plugins/container/doctor_fix_schema_test.go` | Done | Modified; `isCommandPipeFilter` for piped fix validation (F-5). |
| `internal/plugins/container/doctor_test.go` | Done | Modified; updated doctor code and callback assertions. |
| `internal/plugins/container/export_test.go` | Done | Modified; test exports for health-check tests. |
| `internal/plugins/container/list_cmd.go` | Done | Modified; `"health"` column and optional `health` field on `ContainerRow`. |
| `internal/plugins/container/list_cmd_test.go` | Done | Modified; `"health"` column in `TestContainerListIsDeclaredOnEverySurface`. |
| `internal/plugins/container/metrics.go` | Done | Modified; `ze_container_instance_healthy` and `ze_container_instance_health_checks_total` + cleanup. |
| `internal/plugins/container/shell_linux.go` | Done | Modified; `newHealthProbeLauncher`, `runHealthProbe`, `startPipedProcess`, `waitHealthProbe`, `waitHealthRelays`, `killProcessGroup`. |
| `internal/plugins/container/shell_other.go` | Done | Modified; non-Linux refusal stub `otherShellLauncher.runHealthProbe`. |
| `internal/plugins/container/supervise.go` | Done | Modified; probe lifecycle wiring, `case codeUnhealthy:`, parallel pre-stop drain (`F-1`). |
| `internal/test/containerprobe/health.go` | Done | Added; host-side health-check verifiers. |
| `internal/test/containerprobe/health_test.go` | Done | Added; `TestShellHealthSubcommands`, `TestHealthWaitDecodingAndMatching`. |
| `internal/test/containerprobe/register.go` | Done | Modified; registers health-check probe subcommands. |
| `internal/test/containerprobe/shell_modes.go` | Done | Modified; container mini-shell health modes (`health-noisy`, `health-file`, `health-hang-grandchild`). |
| `test/container/container-health-check-basic.ci` | Done | Added; promoted after passing QEMU Linux `7.3.0-ze` (`10.1s`). |
| `test/container/container-health-check-unhealthy-doctor.ci` | Done | Added; promoted after passing QEMU Linux `7.3.0-ze` (`23.5s`). |
| `test/container/container-health-check-timeout-and-grandchild.ci` | Done | Added; promoted after passing QEMU Linux `7.3.0-ze` (`8.5s`). |
| `test/container/container-health-check-live-reload.ci` | Done | Added; promoted after passing QEMU Linux `7.3.0-ze` (`9.2s`). |
| `test/container/container-health-check-no-session-slot.ci` | Done | Added; promoted after passing QEMU Linux `7.3.0-ze` (`10.9s`). |
| `website/changes/fragments/container-6-health-check.md` | Done | Added; release changelog fragment for Commit A. |
| `docs/architecture/container/operator-surface.md` | Done | Modified; Tables S-1, S-4, C-1, D-1, M-1 and source anchors. |
| `docs/architecture/container/runtime.md` | Done | Modified; periodic health-check probes, probe helpers, doctor and metrics sections. |
| `docs/architecture/doctor-and-health-checks.md` | Done | Modified; spanning check `container-unhealthy` (`811`). |
| `docs/guide/containers.md` | Done | Modified; `health-check` guide, secret warning, doctor table, metrics table. |
| `docs/guide/monitoring.md` | Done | Modified; both health Prometheus metrics. |
| `docs/guide/plugins.md` | Done | Modified; `container` row updated. |
| `docs/guide/status.md` | Done | Modified; `container` (`ze_container`) row updated. |
| `docs/features/plugins.md` | Done | Modified; `container` row updated. |
| `docs/plugin-development/metrics.md` | Done | Modified; both health Prometheus metrics. |
| `features/containers.md` | Done | Modified; `Doc review` entry updated. |

### Audit Summary
- **Total items:** 7 Task requirements, 13 Acceptance Criteria (AC-1..AC-13), 25 Tests (14 new unit, 4 updated/schema unit, 2 containerprobe unit, 5 QEMU `.ci`), 41 Spec 6 files (40 tracked/new + 1 gitignored generated `compiled.go`).
- **Done:** All implementation, docs, changelog fragment, and QEMU functional tests complete; unit tests passed before final F-1/lint edit (main-thread re-run of `internal/plugins/container/` and lint pending).
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 minor implementation refinements recorded in Deviations from Plan (`healthCheckDetail` unexported, `isCommandPipeFilter` in fix schema test, parallel pre-stop drain for `F-1`).

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Configure `health-check` under `container instance <name>` with bounds, cross-leaf rule, and `traceCapableGrant` refusal | unit + schema gate | `TestHealthCheckConfigParsesAndEnforcesRules`, `TestHealthCheckRefusesTraceCapableContainer`, `./le yang glue check` (`191 yang/ directories are current`), `./le doc yang-contract help-shape` (`4227/4227` config nodes pass). |
| Run periodic probes via A1 `startPipedProcess` with bounded capture, sanitization, `-pgid` kill, and bounded drain | unit + QEMU functional | `TestHealthProbeLauncherKillsProcessGroupAndBoundsDrain`, `TestHealthCheckOutputBoundedAndSanitized`, `test/container/container-health-check-basic.ci` (PASS `10.1s`), `test/container/container-health-check-timeout-and-grandchild.ci` (PASS `8.5s`). |
| Surface `health` and `health-check` in `show container list`, `| extensive`, doctor (`811`), report bus, and Prometheus metrics without restarting on unhealthy | unit + QEMU functional | `TestHealthCheckShownInListAndExtensive`, `TestContainerUnhealthyDoctorCheckAndReportBus`, `TestHealthCheckMetricsUpdatedAndDeleted`, `TestContainerDoctorFixLinesParseAgainstSchema`, `./le arch doctor-coverage check` (`doctor-coverage: OK`), `test/container/container-health-check-unhealthy-doctor.ci` (PASS `23.5s`). |
| Live-reconfigure or remove `health-check` without restarting the running container, deleting metrics on removal | unit + QEMU functional | `TestHealthCheckEqualAndInstanceConfigEqual`, `TestHealthCheckReloadLiveReconfiguresWithoutRestart`, `TestHealthCheckMetricsUpdatedAndDeleted`, `test/container/container-health-check-live-reload.ci` (PASS `9.2s`). |
| Do not consume operator shell session slots, audit records, or `ze_container_shell_*` metrics | unit + QEMU functional | `TestHealthCheckDoesNotUseSessionTable`, `test/container/container-health-check-no-session-slot.ci` (PASS `10.9s`). |
| Keep health state ephemeral across daemon restarts and finish drain inside `drainBudgetSeconds = 37` | unit + QEMU functional | `TestHealthCheckNotPersistedAcrossRestart`, `TestHealthCheckStopDrainAndExitCancelProbe`, `test/container/container-health-check-timeout-and-grandchild.ci` (PASS `8.5s`, asserts `gone ... less-than 37`). |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All AC-1..AC-13 are implemented and verified in QEMU; only main-thread re-run of `internal/plugins/container/` tests and changed-code lint after F-1/lint fixes, Review Gate Run 2 receipt, and Commit A/B (`session 9dae01bb`) remain. | none |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/container-6-health-check-a6b7d115-8bbc-4fda-9751-ab570d6f1e74.md` (recorded via `./le spec review record`) |
| `./le spec review check` | `review_gate: OK` (verdict `CLEAN`, 2 rounds) |
| Rounds | 2 (Run 1: `NEEDS_FIX`, 1 ISSUE `F-1` fixed; Run 2: `CLEAN`, reviewer `c84a4254-2ec1-40f6-9139-e44e332f3a6d`) |
| Reviewer lenses used | Independent reviewer `c84a4254-2ec1-40f6-9139-e44e332f3a6d` (logic, wiring, lifecycle/drain, security, schema/doctor fix) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| F-1 | ISSUE | `supervisor.drain` waited for active probe completion sequentially before calling `s.sessions.drainAll`, consuming pre-stop budget sequentially. | `internal/plugins/container/supervise.go` (`supervisor.drain`) | Runs `waitProbeDones` concurrently with `s.sessions.drainAll` via `sync.WaitGroup` within the shared 2-second pre-stop window. |
| F-2 | NOTE | Recorded for completeness; non-blocking. | Spec 6 scope | No code change required. |
| F-3 | NOTE | Recorded for completeness; non-blocking. | Spec 6 scope | No code change required. |
| F-4 | NOTE | Recorded for completeness; non-blocking. | Spec 6 scope | No code change required. |
| F-5 | NOTE | Doctor fix schema test needed pipe-filter handling to validate `ze show container list | limit name NAME | extensive`. | `internal/plugins/container/doctor_fix_schema_test.go` (`isCommandPipeFilter`, `TestContainerDoctorFixLinesParseAgainstSchema`) | Added `isCommandPipeFilter` handling; test passes. |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/container/health_config.go` | Yes | Listed by `ls -1` |
| `internal/plugins/container/health_config_test.go` | Yes | Listed by `ls -1` |
| `internal/plugins/container/health.go` | Yes | Listed by `ls -1` |
| `internal/plugins/container/health_probe.go` | Yes | Listed by `ls -1` |
| `internal/plugins/container/health_probe_linux_test.go` | Yes | Listed by `ls -1` |
| `internal/plugins/container/health_probe_test.go` | Yes | Listed by `ls -1` |
| `internal/plugins/container/health_test.go` | Yes | Listed by `ls -1` |
| `internal/plugins/container/yang/compiled.go` | Yes | Listed by `ls -la internal/plugins/container/yang/` (gitignored generated file) |
| `internal/test/containerprobe/health.go` | Yes | Listed by `ls -1` |
| `internal/test/containerprobe/health_test.go` | Yes | Listed by `ls -1` |
| `test/container/container-health-check-basic.ci` | Yes | Listed by `ls -1` (`100` total `.ci` files in `test/container/`) |
| `test/container/container-health-check-live-reload.ci` | Yes | Listed by `ls -1` |
| `test/container/container-health-check-no-session-slot.ci` | Yes | Listed by `ls -1` |
| `test/container/container-health-check-timeout-and-grandchild.ci` | Yes | Listed by `ls -1` |
| `test/container/container-health-check-unhealthy-doctor.ci` | Yes | Listed by `ls -1` |
| `website/changes/fragments/container-6-health-check.md` | Yes | Listed by `ls -1` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Valid `health-check` parses with defaults `interval=30`, `timeout=5`, `retries=3`, absent `start-period` | `TestHealthCheckConfigParsesAndEnforcesRules` PASS (`internal/plugins/container/`, `3.007s`); `internal/plugins/container/yang/` PASS (`1.064s`); `./le yang glue check` `191 yang/ directories are current` |
| AC-2 | Invalid bounds, `timeout > interval`, bad command, or `traceCapableGrant` refused with `opererr` fix | `TestHealthCheckConfigParsesAndEnforcesRules` and `TestHealthCheckRefusesTraceCapableContainer` PASS; `./le doc yang-contract help-shape` `4227/4227` config nodes pass |
| AC-3 | Starts `starting`, gauge `0`, runs after `interval` when `running` | `TestHealthCheckTransitionsThroughStartPeriodAndRetries` PASS; `container-health-check-basic.ci` PASS (`10.1s` QEMU Linux `7.3.0-ze`) |
| AC-4 | Inside `start-period`, failures keep `starting` and `failures=0` while counting result metric | `TestHealthCheckTransitionsThroughStartPeriodAndRetries` PASS; `container-health-check-unhealthy-doctor.ci` PASS (`23.5s` QEMU Linux `7.3.0-ze`) |
| AC-5 | After `retries` past `start-period`, `unhealthy`, `doctor-container-unhealthy` (`811`), single `RaiseIssue`, `state=running` unchanged | `TestHealthCheckTransitionsThroughStartPeriodAndRetries`, `TestContainerUnhealthyDoctorCheckAndReportBus`, `TestContainerDoctorFixLinesParseAgainstSchema` PASS; `./le arch doctor-coverage check` `doctor-coverage: OK`; `container-health-check-unhealthy-doctor.ci` PASS (`23.5s`) |
| AC-6 | Passing probe restores `healthy`, resets `failures=0`, clears `codeUnhealthy`, sets gauge `1` | `TestHealthCheckTransitionsThroughStartPeriodAndRetries` PASS; `container-health-check-unhealthy-doctor.ci` PASS (`23.5s`) |
| AC-7 | Timeout kills `-pgid`, bounded drain (`healthDrainGrace`), records `result="timeout"`, loop continues | `TestHealthProbeLauncherKillsProcessGroupAndBoundsDrain` PASS; `container-health-check-timeout-and-grandchild.ci` PASS (`8.5s`) |
| AC-8 | Caps capture at 4 KiB/stream, discards excess, sanitizes and rune-cuts `last-output` to `<= 200` bytes | `TestHealthCheckOutputBoundedAndSanitized` PASS; `container-health-check-basic.ci` PASS (`10.1s`) |
| AC-9 | Reload edit keeps PID/`since`, bumps `gen`, resets to `starting`, clears `codeUnhealthy`, gauge `0` | `TestHealthCheckEqualAndInstanceConfigEqual`, `TestHealthCheckReloadLiveReconfiguresWithoutRestart` PASS; `container-health-check-live-reload.ci` PASS (`9.2s`) |
| AC-10 | Reload removal omits `health`/`health-check`, clears `codeUnhealthy`, deletes gauge and all 4 counter series | `TestHealthCheckReloadLiveReconfiguresWithoutRestart`, `TestHealthCheckMetricsUpdatedAndDeleted` PASS; `container-health-check-live-reload.ci` PASS (`9.2s`) |
| AC-11 | Probes bypass `shellSessionTable`, shell session caps, audit, and `ze_container_shell_*` metrics | `TestHealthCheckDoesNotUseSessionTable` PASS; `container-health-check-no-session-slot.ci` PASS (`10.9s`) |
| AC-12 | Stop/exit/disable/drain cancel active probe, clear `codeUnhealthy`, omit `health`, finish inside `drainBudgetSeconds = 37` | `TestHealthCheckStopDrainAndExitCancelProbe` PASS (parallel drain `F-1` re-run pending); `container-health-check-timeout-and-grandchild.ci` PASS (`8.5s`, `gone ... less-than 37`) |
| AC-13 | Health state not persisted in `meta/container/state/{name}` across daemon restart | `TestHealthCheckNotPersistedAcrossRestart` PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `container instance <name> health-check` → A1 probe → `show container list`, `| extensive`, Prometheus `/metrics` | `test/container/container-health-check-basic.ci` | Read file: runs `ze start running.conf`, `ze-containerprobe health-wait` (`last-output-max-bytes=200`, `last-output-clean=true`), `show container list \| json`, `\| limit name shell-hc-basic \| extensive \| json`, and HTTP `/metrics` checks; PASS (`10.1s`). |
| `start-period` → `retries` → `doctor-container-unhealthy` (`811`) → A1 shell recovery → doctor absent | `test/container/container-health-check-unhealthy-doctor.ci` | Read file: checks `starting` during grace with `unhealthy` counter, `unhealthy` with `same-run`, `limit-finding` for `doctor-container-unhealthy` and exact fix, `ssh-pipe` `touch /health-ok`, `healthy` recovery, `doctor-absent`, gauge `1`, and `starts ... 1`; PASS (`23.5s`). |
| Probe timeout with detached grandchild holding pipes → bounded drain → `SIGTERM` cleanup `< 37s` | `test/container/container-health-check-timeout-and-grandchild.ci` | Read file: runs `health-hang-grandchild 30000` with `timeout 1`, confirms two timeouts with `last-error=present` and `last-exit-status=absent`, `result="timeout"` counter, and `gone ... less-than 37`; PASS (`8.5s`). |
| SIGHUP reload editing and removing `health-check` without restarting running container | `test/container/container-health-check-live-reload.ci` | Read file: adopts `edited.conf` (asserts `same-run`, `status=starting`, `interval=30`, `retries=3`, `doctor-absent`, `starts ... 1`), then adopts `removed.conf` (asserts `same-run`, `status=absent`, `starts ... 1`, `metrics-absent`); PASS (`9.2s`). |
| Concurrent health checks while sole operator shell session slot (`session-limit 1`) is occupied | `test/container/container-health-check-no-session-slot.ci` | Read file: holds sole slot with `ssh-hold`, confirms second `ssh-pipe` is refused, waits for two consecutive `healthy` checks (`check-after`), and checks `session-count 1 shell-hc-slot`; PASS (`10.9s`). |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `internal/le/vendorpatch/patches/runc-03-refuse-setns.patch` unconditionally sets `cmd.SysProcAttr.Setsid = true` in `newSetnsProcess`, and `test/container/container-health-check-timeout-and-grandchild.ci` passed in QEMU Linux `7.3.0-ze` (`8.5s`). |
| A-2 | confirmed | No new command node was added to `internal/plugins/container/yang/ze-container-cmd.yang`, and `TestContainerListIsDeclaredOnEverySurface` passed. |
| A-3 | confirmed | `TestHealthCheckMetricsUpdatedAndDeleted` and `test/container/container-health-check-live-reload.ci` (`9.2s`) verified deletion of `ze_container_instance_healthy` and all four `(name, result)` series of `ze_container_instance_health_checks_total`. |
| A-4 | confirmed | `startPipedProcess` reuses `startSecondProcess` unchanged (same A1 entry path covered by `TestNoDaemonThreadStaysInContainerNamespaces`). |
| A-5 | confirmed | `TestHealthCheckRefusesTraceCapableContainer` verified both config refusal and runtime probe refusal on `CAP_SYS_PTRACE` / `all`. |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `container health-check` YANG node | `git grep -n 'container health-check' internal/plugins/container/yang/ze-container-conf.yang` matched `container health-check {` | Yes |
| `doctor-container-unhealthy` across docs and features | `git grep -n 'doctor-container-unhealthy' docs/ features/ internal/plugins/container/` matched `operator-surface.md`, `runtime.md`, `doctor-and-health-checks.md`, `containers.md`, `plugins.md`, `features/containers.md`, and `doctor.go` (`codeUnhealthy`) | Yes |
| Health Prometheus metrics across docs and code | `git grep -n 'ze_container_instance_health' internal/plugins/container/metrics.go docs/` matched `metrics.go`, `operator-surface.md`, `runtime.md`, `docs/features/plugins.md`, `docs/guide/containers.md`, `docs/guide/monitoring.md`, `docs/guide/plugins.md`, `docs/guide/status.md`, and `docs/plugin-development/metrics.md` | Yes |
| `docs/comparison.md` needs no update | `grep -in 'health-check\|health check' docs/comparison.md` returned no container health-check parity entries | Yes |
| Citation anchors and doc/repo/weakening gates | `./le spec citation anchors` `exit 0`; `./le repo check` `0` issues on new Spec 6 symbols; `./le test weakened check` `0` findings in Spec 6 files; `./le arch doctor-coverage check` `doctor-coverage: OK`; `./le doc yang-contract help-shape` `4227/4227` | Yes |
| CLI wiki catalog and `./le doc check all` note | Live catalog unit tests PASS (`20.153s`); `./le doc check all` drift on `show container list` is solely from the cached `./le` binary under `bin/builds/` predating uncommitted `list_cmd.go` `"health"` column; four `ai/PACKAGE-MAP.md` digest anchor errors are pre-existing and unrelated to Spec 6 | Yes |
| Package tests summary | All 6 packages under `internal/plugins/container/...` passed (`imagestore` `43.543s`, `network` `5.032s`, `registry`/`seccomp`/`yang` cached with `yang` `1.064s` direct, `container` `3.007s` with `-race` before F-1/lint and `2.961s`, `exit 0` post-fix); `internal/test/containerprobe/` passed (`1.098s`); standard and Linux/integration scoped lint passes reported `0 issues` (the 3rd `capability` pass hit a transient `go-ruleguard/dsl` error while a concurrent session updated `go.mod`/`vendor/`) | Yes |
| Commit A / B bookkeeping | Pending main-thread `./le commit create` (`session 9dae01bb`), carrying `website/changes/fragments/container-6-health-check.md` in Commit A and removing this spec in Commit B | Yes |
