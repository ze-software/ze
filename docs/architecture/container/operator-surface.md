# Container Operator Surface

The operator surface defines the single vocabulary of the `container` config
root, every operational command and pipe shape, the six operator-visible states,
the spanning runtime doctor checks, operator error messages, and state metrics.
All code lives inside `internal/plugins/container/` under the `ze_container`
build tag; no central switch, validator list, or surface adapter names
`container`.

For the sibling designs, see [runtime.md](runtime.md),
[image-store.md](image-store.md), and [network.md](network.md). For operator
usage, see [docs/guide/containers.md](../../guide/containers.md).

<!-- source: internal/plugins/container/yang/ze-container-conf.yang -- module ze-container-conf -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- module ze-container-cmd -->
<!-- source: internal/plugins/container/state_view.go -- stateViewOf, extractSingleLimitName, unknownContainerError -->

## Config schema (Tables S-1 to S-4)

### S-1. `container instance <name>`

Key `name`: string, 1..63, pattern `[a-z0-9]([a-z0-9-]*[a-z0-9])?`.

| Node | Type and constraints | Default | Owner / Status |
|------|----------------------|---------|----------------|
| `image` | string 1..255, mandatory (short, full, or `sha256` digest ref) | none | image store |
| `enabled` | boolean | `true` | runtime |
| `description` | string 1..255 | none | operator surface |
| `entrypoint` | ordered leaf-list, string 1..4096 | image's | runtime |
| `argument` | ordered leaf-list, string 0..4096 | image's | runtime |
| `environment` | list keyed `name` (`[A-Za-z_][A-Za-z0-9_]*`), mandatory choice `value` (0..4096) or `secret` (1..4096, `ze:sensitive`) | none | runtime |
| `hostname` | string 1..253, DNS host name | instance name | runtime |
| `restart` | enum `never`, `on-failure`, `always` | `on-failure` | runtime |
| `stop-timeout` | uint16 1..30 seconds | `10` | runtime |
| `stop-signal` | enum `term`, `int`, `quit`, `hup`, `usr1`, `usr2` | image's, else `term` | runtime |
| `memory` | uint32 64..1048576 mebibytes | `512` | runtime |
| `shared-memory` | uint32 1..1048576 mebibytes | `64` | runtime |
| `cpu` | uint32 1..102400 percent | `100` | runtime |
| `process-limit` | uint32 1..32768 | `256` | runtime |
| `storage` | uint32 1..1048576 mebibytes | `256` | image store |
| `capability` | leaf-list enum: `chown`, `mknod`, `net-admin`, `net-bind-service`, `net-raw`, `setpcap`, `sys-admin`, `sys-nice`, `sys-rawio`, `sys-time` | none | runtime |
| `capability-drop` | leaf-list enum: `all` and the 14 default capabilities | none | runtime |
| `host-namespace` | leaf-list enum: `network`, `pid`, `cgroup` | none | runtime |
| `user` | uint32 0..65535 | image's | runtime |
| `group` | uint32 0..65535 | image's | runtime |
| `name-server` | leaf-list `zt:ip-address` | router's resolver list | network |
| `log` | enum `buffer`, `system`, `none` | `buffer` | runtime |
| `sysctl` | list keyed `name` (1..255), mandatory `value` (1..255) | none | runtime |
| `device` | list keyed `name`, mandatory `host-path` (`/dev/.+`), optional `container-path` (`/.*`) | `host-path` | runtime |
| `tmpfs` | list keyed `name`, mandatory `destination` (`/.*`), mandatory `size` (1..1048576 mebibytes) | none | runtime |
| `volume` | list keyed `name`, mandatory `destination` (`/.*`), `size` (1..1048576 mebibytes), `read-only` (boolean) | `size 64`, `read-only false` | image store |
| `port` | list keyed `name`, `protocol` (`tcp`/`udp`), `public-address` (`zt:ip-address`), mandatory `public-port`, mandatory `container-port` | `protocol tcp` | network |
| `network` | ordered list keyed `name` (1..11, matching `container network`), `address` (`zt:ip-address`), `mac-address` | none | network |
| `health-check` | presence container: mandatory `command` (string `1..4096`, Ze quoted-word grammar), `interval` (`uint16` `1..3600` s), `timeout` (`uint16` `1..300` s, `<= interval`), `retries` (`uint8` `1..20`), optional `start-period` (`uint16` `1..3600` s) | `interval 30`, `timeout 5`, `retries 3`, no `start-period` | runtime |

### S-2. `container network <name>`

Key `name`: string, 1..11 (`zcn-<name>` fits the 15-byte kernel interface name
limit). Annotated with `ze:backend "kernel"`.

| Node | Type and constraints | Default | Owner |
|------|----------------------|---------|-------|
| `prefix` | leaf-list `zt:ip-prefix`, min-elements 1 (IPv4 `/1../30`, IPv6 `/1../126`) | none | network |
| `gateway` | leaf-list `zt:ip-address` | first host address | network |
| `mtu` | uint16 68..16000 (at least 1280 with IPv6) | `1500` | network |
| `masquerade` | boolean | `true` | network |
| `description` | string 1..255 | none | operator surface |

### S-3. `container registry <host>`, `store`, and `shell`

Key `name`: registry host (with optional port) matching image reference grammar.

| Node | Type and constraints | Default | Owner / Status |
|------|----------------------|---------|----------------|
| `registry source-address` | `uses zt:source-address`, mandatory (closed leaf on `container/registry[*]`) | none | image store |
| `registry transport` | enum `https`, `http` | `https` | image store |
| `registry trust-anchor` | `ze:reference "pki-ca"`, string 1..255 | system roots | image store |
| `registry mirror` | presence container: mandatory `address`, `port` (`zt:port`), `path` (`/...`), mandatory `source-address` (`uses zt:source-address`, closed leaf on `container/registry[*]/mirror`) | `port 443`, `path /` | image store |
| `registry authentication` | presence container: mandatory `username`, mandatory `password` (`ze:sensitive`) | none | image store |
| `registry description` | string 1..255 | none | operator surface |
| `store largest-image` | uint32 1..65536 mebibytes | `1024` | image store |
| `shell idle-timeout` | uint32 30..86400 seconds | `900` | shell ([runtime.md](runtime.md), [container-shell.md](../../guide/container-shell.md)) |
| `shell absolute-timeout` | uint32 60..86400 seconds | `28800` | shell ([runtime.md](runtime.md), [container-shell.md](../../guide/container-shell.md)) |
| `shell session-limit` | uint8 1..16 | `4` | shell ([runtime.md](runtime.md), [container-shell.md](../../guide/container-shell.md)) |

### S-4. Deliberately omitted concepts

- Multi-registry search lists for short names (short names complete to `docker.io`, which still requires an explicit `container registry docker.io` entry with `source-address` to fetch).
- Container labels (no Ze consumer reads them).
- Unconfined "all privileges" flags (grants use closed keyword lists only).
- Kernel module loading capability (`CAP_SYS_MODULE`).
- Per-network DNS toggle and VRF leaf (no per-network DNS server or VRF support yet).
- Network type selector (bridge is the sole kind).
- Host-path bind volumes, mount propagation, and tmpfs ownership flags.
- Image build commands (pull-only store).
- Mandatory network requirement (isolated loopback-only containers are valid).

## Command set (Tables C-1 and C-2)

### C-1. Implemented and planned commands

Display commands keep pure noun paths and select/expand with pipe operators
(`| limit name <name>`, `| extensive`, and `DefaultSelector: "name"`).

| Command (exact implemented form) | Wire method | Leaves / pipes | Answer shape and fields | Owner / Status |
|----------------------------------|-------------|----------------|-------------------------|----------------|
| `show container list` | `ze-container:show-list` | `\| limit name <name>` (default selector `name`), `\| extensive` | table (`containers`): `name`, `state`, `health` (optional: `starting`, `healthy`, `unhealthy`), `reason`, `image`, `digest`, `restart-count`, `last-exit-status`, `since` | operator surface |
| `show container list \| limit name <name> \| extensive` | `ze-container:show-list` | `\| limit name <name>` (or positional `<name>`), `\| extensive` | table (`containers`): list fields plus `process-id`, `previous-digest`, `description`, `limits`, `storage-used`, `capabilities`, `environment` (names only), `attachments`, `ports`, `volumes`, and `health-check` (optional object: `command`, `interval`, `timeout`, `retries`, `start-period`, `status`, `consecutive-failures`, `last-check`, `last-exit-status`, `last-output`, `last-error`) | operator surface |
| `show container log` | `ze-container:show-log` | `lines` (uint16 1..10000, default 100), `after` (uint64); `\| limit name <name>` (default selector `name`) | table (`rows`): `sequence`, `time`, `stream`, `line` | operator surface |
| `monitor container log` | `ze-container:monitor-log` | `\| limit name <name>` (default selector `name`); `ze:task-support required` | stream of `LogRow` JSON lines (250 ms poll with `after`); one-shot sample of newest 100 rows | operator surface |
| `show container image list` | `ze-container:show-image-list` | none | table (`images`): `reference`, `digest`, `size`, `fetched`, `state`, `received`, `used-by`, `error`, `code` | image store |
| `show container store` | `ze-container:show-store` | none | document: `path`, `total`, `free`, `reserve`, `caps-enforced`, `layers` | image store |
| `show container volume list` | `ze-container:show-volume-list` | none | table (`volumes`): `instance`, `name`, `size`, `used`, `state` | image store |
| `show container network list` | `ze-container:show-network-list` | none | table (`networks`): `name`, `prefix`, `gateway`, `interface`, `mtu`, `masquerade`, `attached` | network |
| `show container interface list` | `ze-container:show-interface-list` | none | table (`interfaces`): `instance`, `network`, `interface`, `address` (address field), `mac-address`, `state` | network |
| `create container image reference <ref>` | `ze-container:create-image` | mandatory leaf `reference`; `ze:task-support required` | document: `reference`, `digest`, `size`, `created`, `started` | image store |
| `update container image name <name>` | `ze-container:update-image` | mandatory leaf `name`; `ze:task-support required` | document: `name`, `previous-digest`, `digest`, `changed`, `restarted` | image store |
| `update container image rollback name <name>` | `ze-container:update-image-rollback` | mandatory leaf `name` | document: `name`, `previous-digest`, `digest`, `restarted` | image store |
| `delete container image digest <digest>` | `ze-container:delete-image` | mandatory leaf `digest` | document: `deleted`, `kept` | image store |
| `delete container image all` | `ze-container:delete-image-all` | none | document: `deleted`, `kept` | image store |
| `delete container volume name <vol> instance <name>` | `ze-container:delete-volume` | mandatory leaf `name`, mandatory `ze:keyword-only` leaf `instance` | document: `instance`, `name`, `size` | image store |
| `clear container layer name <name>` | `ze-container:clear-layer` | mandatory leaf `name` | document: `name`, `cleared`, `restarted` | image store |
| `request container restart name <name>` | `ze-container:request-restart` | mandatory leaf `name` | document: `name`, `state`, `process-id` | runtime |
| `request container shell name <name>` | `ze-container:request-shell` | mandatory `name`; optional `command`, `input`, `timeout` (`1..600`, default `30`) | live shell/piped session or bounded one-shot run (`exit-status`/`signal`, `stdout`, `stderr`, `truncated`, `timed-out`, `duration`) | shell ([runtime.md](runtime.md), [container-shell.md](../../guide/container-shell.md)) |
| `show container session list` | `ze-container:show-session-list` | none | table (`sessions`): `id`, `container`, `user`, `surface`, `remote-address`, `started-at`, `idle-seconds` | shell ([runtime.md](runtime.md), [container-shell.md](../../guide/container-shell.md)) |
| `delete container session id <id>` | `ze-container:delete-session` | mandatory `id` (`1..4294967295`) | document: `id`, `closed` | shell ([runtime.md](runtime.md), [container-shell.md](../../guide/container-shell.md)) |

<!-- source: internal/plugins/container/list_cmd.go -- listCommandDecl, containerPipeDecls, listCommandRPC, answerContainerList -->
<!-- source: internal/plugins/container/command_detail.go -- buildDetailRows, buildDetailRow, ContainerLimits, healthCheckDetail, keyHealthCheck, environmentNamesOnly -->
<!-- source: internal/plugins/container/health_config.go -- healthConfig, parseHealthCheckField, parseHealthCheck, healthCheckEqual, refuseHealthCheckTraceCapable -->
<!-- source: internal/plugins/container/health.go -- healthRuntime, healthDetailSnapshot -->
<!-- source: internal/plugins/container/command_log.go -- logCommandDecl, logCommandRPC, forwardLog, answerContainerLog, parseLogArgs -->
<!-- source: internal/plugins/container/register_shapes.go -- init -->
<!-- source: internal/plugins/container/register_stream.go -- init, handleMonitorContainerLog, streamContainerLog -->
<!-- source: internal/plugins/container/completion.go -- completeContainerName, containerCandidatesFromTree -->

### C-2. Surface behavior

All surfaces derive from the command registry and YANG module with no
surface-specific container code:

| Surface | List / detail / log | Actions | `create` / `update container image` | `monitor container log` |
|---------|---------------------|---------|-------------------------------------|-------------------------|
| `ze` / `ze cli -c` | Daemon answer rendered by pipes | Daemon answer | Returns after answer window (20 s for fetch; worker continues) | Streams until interrupted |
| SSH exec / interactive | Same | Same | Same | Streams until interrupted |
| Web terminal | Same | Same | Same | One-shot sample (newest 100 rows) |
| Web admin | Form generated from schema + result card | Same | Same (image list shows progress) | One-shot sample |
| REST / gRPC | JSON envelope with declared keys | Same | Standard RPC answer | One-shot sample |
| MCP | Typed tool per command | Same | Task annotation (`ze:task-support required`) | One-shot sample |

## Container state view (Table T-1)

`stateViewOf` reads `ContainerFacts` for every configured container under one
hold of `supervisor.mu`, never holding a container's lifecycle lock. The list,
detail, spanning doctor checks, and state metrics share these six states:

| State | Meaning | Detail fields | Doctor check |
|-------|---------|---------------|--------------|
| `running` | Entrypoint is running | `digest`, `process-id`, `since`, `restart-count` | none |
| `waiting-image` | Configured image is absent from store | `reason` names reference and absence cause | `container-image-absent` (806) |
| `restarting` | Retry backoff timer is running | `restart-count`, `last-exit-status`, `reason` names next start time | `container-restarting` (807) when restarts >= 3 since last 60 s stable run |
| `stopped` | Ended and policy keeps it stopped (or no start ended yet) | `last-exit-status`, `reason` names status, time, and policy | `container-stopped` (797) for non-zero exit only |
| `disabled` | `enabled` is `false` | none | none |
| `failed` | Five consecutive failed starts halted retries | `reason` names failed step and cause | `container-failed` (795) |

<!-- source: internal/plugins/container/state.go -- ContainerFacts, supervisor.containerFacts, supervisor.containerFactsLocked -->
<!-- source: internal/plugins/container/list_cmd.go -- containerRowLocked, restartingReason, stoppedReason, waitingReason -->

## Spanning doctor checks (Table D-1)

All checks run in `rpc.DoctorPhaseRuntime` inside the plugin process and
declare their codes in `registerContainerDiagnosticCodes`.

| Check | Order | Code | Severity | Message template | Fix |
|-------|-------|------|----------|------------------|-----|
| `container-image-absent` | 806 | `doctor-container-image-absent` | warning | `container NAME is not running: its image REFERENCE is not in the image store, and Ze fetches an image only on request` | `ze create container image reference REFERENCE` when a usable `container registry <host>` entry is configured, or `set container registry <host> source-address auto` when none is configured |
| `container-restarting` | 807 | `doctor-container-restarting` | warning | `container NAME keeps exiting: COUNT restarts, last exit status STATUS` | `ze show container log \| limit name NAME` |
| `container-stopped` | 797 | `doctor-container-stopped` | warning | `container NAME ended on its own and stays stopped until it is started again: ...` | `ze request container restart name NAME` |
| `container-failed` | 795 | `doctor-container-failed` | error | `container NAME cannot run: ...` | Cause-specific fix or `ze request container restart name NAME` |
| `container-store-orphan` | 808 | `doctor-container-store-orphan` | warning | `the image store holds SIZE for NAME, which the configuration no longer declares` (or `for volume VOLUME of instance NAME`) | `ze clear container layer name NAME` or `ze delete container volume name VOLUME instance NAME` |
| `container-unhealthy` | 811 | `doctor-container-unhealthy` | warning | `container NAME is unhealthy: COUNT consecutive failed health checks...` | `ze show container list \| limit name NAME \| extensive` |
| `container-port-blocked` | 798 | `doctor-container-port-blocked` | warning | Published port blocked by forward-hook drop chain (network sibling) | Accepting `set firewall` term lines |

`container-image-absent`, `container-restarting`, `container-store-orphan`,
`container-session-process-survived`, `container-terminal-refused`, and
`container-unhealthy` are declared in `spanningDoctorChecks` (`doctor.go`), with
event codes registered by `registerSpanningEventCodes` so report-bus issues
stay visible and clear cleanly when the condition resolves (`syncOrphanIssues`,
`queueIssueClearLocked`, and `clearHealthIssueLocked`).

<!-- source: internal/plugins/container/doctor.go -- spanningDoctorChecks, orderImageAbsent, orderRestarting, orderStoreOrphan, orderUnhealthy, codeUnhealthy, restartingDoctorThreshold, supervisor.answerImageAbsent, supervisor.imageAbsentFix, supervisor.answerRestarting, supervisor.answerStoreOrphan, supervisor.answerUnhealthy, supervisor.syncOrphanIssues, registerSpanningEventCodes -->
<!-- source: test/container/container-waiting-image.ci -- waiting-image state, doctor-container-image-absent fix, and wake-up after fetch -->
<!-- source: test/container/container-secrets.ci -- sensitive masking on environment secret and registry password -->
<!-- source: test/container/container-metrics.ci -- container state and health Prometheus metrics -->

## Operator errors (Table E-1)

Every refusal uses `opererr.Error` (problem, why, fix alone on the last line).
Cross-leaf rules V-1 through V-19 run from
`parseContainerSectionsWithPrivilege` both offline (`InProcessConfigVerifier`)
and at daemon start/reload. In addition, operator-surface commands emit:

| Trigger | Problem | Fix |
|---------|---------|-----|
| `show container log` with `after` and no container name | `show container log: after requires a container name` | `ze show container log \| limit name <name>` |
| `show container log` with multiple `\| limit name` filters | `show container log: multiple limit name filters are not supported` | `ze show container log \| limit name <name>` |
| `show container log` when `log` is `none` | `container NAME keeps no output: its log setting is none` | `set container instance NAME log buffer` |
| `show container log` with `lines` outside `1..10000` | `show container log: lines VAL must be between 1 and 10000` | `ze show container log lines 100 \| limit name NAME` |
| `show container log` with invalid `after` | `show container log: after value VAL is not a sequence number` | `ze show container log \| limit name NAME` |
| `monitor container log` with multiple `\| limit name` filters | `monitor container log: multiple limit name filters are not supported` | `ze monitor container log \| limit name <name>` |
| Unknown container name in any command | `no container named NAME is configured` (with closest match) | `ze show container list` |
| `request container restart name` on `disabled` | `container NAME is disabled in the configuration` | `set container instance NAME enabled true` |
| `request container restart name` on `waiting-image` | `container NAME is waiting for its image` | `ze create container image reference REF` |

<!-- source: internal/plugins/container/state_view.go -- unknownContainerError, extractSingleLimitName -->
<!-- source: internal/plugins/container/command_log.go -- answerContainerLog, answerAllContainerLogs, parseLogArgs, refuseLogLines -->
<!-- source: internal/plugins/container/register_stream.go -- monitorLogFilter -->

## State metrics (Table M-1)

Registered through `Registration.ConfigureMetrics` in `metrics.go` alongside
the runtime resource counter `ze_container_instance_oom_kills_total`:

| Metric | Type | Labels | Meaning |
|--------|------|--------|---------|
| `ze_container_instances` | gauge | `state` | Count of configured containers in each of the six Table T-1 states (all six emitted, including `0`) |
| `ze_container_instance_running` | gauge | `name` | `1` when `state` is `running`, `0` otherwise |
| `ze_container_instance_restarts_total` | counter | `name` | Automatic restarts after the first start |
| `ze_container_instance_last_exit_status` | gauge | `name` | Last exit code, or `128 + signal` (deleted when unset) |
| `ze_container_instance_healthy` | gauge | `name` | `1` when health status is `healthy`, `0` when `health-check` is configured and status is `starting`, `unhealthy`, or not running (deleted on container or `health-check` removal) |
| `ze_container_instance_health_checks_total` | counter | `name`, `result` | Total completed health-check probes by outcome (`healthy`, `unhealthy`, `timeout`, `error`); all four label series deleted on container or `health-check` removal |

`syncStateMetrics` runs whenever state changes without holding `supervisor.mu`,
and `deleteInstanceMetrics` drops per-instance series (including health series
via `deleteInstanceHealthMetrics`) when a container leaves the configuration.
Removing `health-check` on reload calls `deleteInstanceHealthMetrics` while
keeping the container's other metrics.

<!-- source: internal/plugins/container/metrics.go -- bindMetrics, allContainerStates, stateMetricIndex, metricInstanceHealthy, metricInstanceHealthChecksTotal, healthCheckResultLabels, syncStateMetrics, deleteInstanceMetrics, setInstanceHealthy, incInstanceHealthCheck, deleteInstanceHealthMetrics, incRestarts -->

## Key design decisions

- **Pipe purity for display commands.** `show container list`,
  `show container log`, and `monitor container log` use pure noun command paths
  with `| limit name <name>` (`DefaultSelector: "name"`) and `| extensive`
  rather than path-baked `detail name` or `log name` nodes.
- **No silent unlimited values or config rewrites.** Every numeric limit starts
  above zero so YANG generates range refusals, and absent optional values
  (such as `mac-address` or `gateway`) mean derived at runtime rather than
  mutating the operator's configuration file.
- **Environment names only in detail output.** `environmentNamesOnly` strips
  both plain `value` and `secret` entries before `buildDetailRow` returns so
  secrets never appear in operational views.
- **Same-process execution inside the plugin.** Command proxies
  (`PluginCommand`), `RegisterPluginStreamingHandler`, runtime doctor checks,
  and state metrics execute inside the plugin process so internal and forked
  placements behave identically.
- **No `ze:validate` on a gated root.** Cross-leaf checks run in the plugin's
  shared `parseContainerSectionsWithPrivilege` verifier instead of adding
  `container` to any always-on validator list.
