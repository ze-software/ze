# Containers

This guide covers OCI containers that Ze runs itself under the `container`
configuration root. To run Ze inside a Docker container instead, see
[Docker](../docker/index.md).

Container support is compiled into builds that carry the `ze_container` tag,
including the default daemon and appliance builds. Ze uses its own patched
`libcontainer` runtime with the container init role inside the `ze` binary.
Containers run on Linux only, and any enabled container requires root
(`euid 0`) and cgroup v2 with `CONFIG_CFS_BANDWIDTH`. When the data directory
filesystem enforces ext4 project quotas (`CONFIG_QUOTA` with `prjquota`),
writable layers and persistent volumes are hard-capped with project quotas.

<!-- source: internal/plugins/container/yang/ze-container-conf.yang -- container container -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- module ze-container-cmd -->
<!-- source: internal/plugins/container/register.go -- registerContainer -->

## How the model works

- **Configuration decides whether a container runs.** Each container is a
  `container instance <name>` entry with `enabled` (default `true`). There is
  no `start` or `stop` command. Use `set container instance <name> enabled false`
  to keep configuration while stopping the container, or
  `request container restart name <name>` to bounce it.
- **Images and registries stay explicit.** Committing a container whose image
  is not in the store succeeds without any `container registry` entry and
  places the container in `waiting-image`. Ze contacts no registry that the
  configuration does not name: before fetching with
  `ze create container image reference <ref>`, configure
  `container registry <host> source-address <auto|ip>` for the resolved
  registry host (including `docker.io` for short names). Waiting containers
  start automatically once the fetch completes.
- **Short image names resolve once.** A name with no registry host resolves on
  `docker.io` (with `library/` for a single-word name), and no tag means
  `latest`. Listings always record the whole resolved reference and the
  content-addressed `sha256` digest. A short name only completes the
  reference string; fetching still requires a configured
  `container registry docker.io` entry with `source-address`.
- **Limits are mandatory with positive defaults.** No resource limit accepts
  `0` as "unlimited". Every container starts with `memory 512`,
  `shared-memory 64`, `cpu 100`, `process-limit 256`, `storage 256`, and
  `stop-timeout 10`.
- **Networks and published ports stay explicit.** Bridge networks are named
  `zcn-<name>` (up to 11 characters in `<name>`). Published ports add
  translation rules in Ze's own `ze_container` / `ze_container6` tables and
  still require an accepting rule in the operator's forward firewall policy.
- **Containers inherit the router's DNS servers.** When
  `container instance <name> name-server` is omitted, Ze populates the
  container's `/etc/resolv.conf` from the router's selected DNS servers
  (configured `system name-server` or learned via DHCP, PPPoE, or RA through
  `dnssource.Follower`), deduplicated with loopback addresses stripped. Ze
  never reads the host's `/etc/resolv.conf`. When no server is available, Ze
  writes `# no resolvers configured` and raises
  `doctor-container-resolver-empty`; a container started before a server is
  learned picks it up on its next restart.
- **Persistent volumes and writable layers are Ze-managed and capped.**
  Declared `volume` entries live under the store's `volumes/<instance>/<volume>/`
  directory (mode `0700`, default `size 64` MiB) and survive image updates.
  Writable layers default to `storage 256` MiB (`1..1048576` MiB). When the
  data directory filesystem enforces ext4 project quotas (`caps-enforced: true`
  in `show container store`), Ze assigns project IDs from
  `meta/container/project-id` and enforces hard limits on both; `ze doctor`
  checks the kernel with `container-quota` (`CONFIG_QUOTA`) and the data
  directory filesystem with `container-storage-quota`.

<!-- source: internal/plugins/container/supervise.go -- supervisor.startLocked, supervisor.restart -->
<!-- source: internal/plugins/container/config.go -- parseContainerSections -->
<!-- source: internal/plugins/container/imagestore/resolve.go -- Resolve, makeVolumeFolder -->

## First container walkthrough

1. Run Ze as root on the router. Configure the registry and its outbound
   source address in `ze config edit` (`set container registry docker.io source-address auto`
   and `commit`), then fetch the image into the local store:

```
ze create container image reference redis:7
ze show container image list
```

2. Enable the kernel interface backend so Ze can create the network bridge.
   Configure the registry, network, instance, published port and matching
   firewall rule in `ze config edit`. **The forward chain below drops all other
   transit traffic.** On a router that already forwards for a LAN, add a term
   that accepts that traffic first, or add the `cache` term to your existing
   forward chain.

```ze-container-root
set interface backend kernel
set container registry docker.io source-address auto
set container network lan prefix 10.200.0.0/24
set container instance cache image redis:7
set container instance cache network lan
set container instance cache port redis public-port 6379
set container instance cache port redis container-port 6379
set container instance cache description "Local Redis cache"
set firewall table main family inet
set firewall table main chain forward type filter
set firewall table main chain forward hook forward
set firewall table main chain forward policy drop
set firewall table main chain forward term established when connection-state established,related
set firewall table main chain forward term established then accept
set firewall table main chain forward term cache when protocol tcp
set firewall table main chain forward term cache when destination-port 6379
set firewall table main chain forward term cache when output-interface zcn-lan
set firewall table main chain forward term cache then accept
```

   Review the changes and run `commit confirmed 120` in the editor, then
   `commit accept` once you have checked that traffic still flows.

3. Inspect the container, its network attachment, and its recent output:

```
ze show container list
ze cli -c "show container list | limit name cache | extensive"
ze show container network list
ze show container interface list
ze cli -c "show container log | limit name cache"
ze show doctor
```

A container that starts before its firewall rule exists still runs, and
`ze show doctor` reports `doctor-container-port-blocked` with the `set firewall`
lines needed to allow forwarded traffic.

<!-- source: internal/plugins/container/network/policy.go -- checkPortBlocked, answerPortBlocked -->

## Commands

All container commands live in `ze-container-cmd.yang` and execute inside the
`container` plugin process (whether internal or forked). Read and stream
commands require read authorization; mutating verbs require edit authorization.

### Container inspection, logs, and restart

| Command | Purpose |
|---------|---------|
| `show container list` | List every configured container (`name`, `state`, `health` when configured and running, `reason`, `image`, `digest`, `restart-count`, `last-exit-status`, `since`) |
| `show container list \| limit name <name> \| extensive` | Full detail for one container, adding `process-id`, `previous-digest`, `description`, `limits`, `storage-used`, `capabilities`, `environment` (names only), `attachments`, `ports`, `volumes`, and `health-check` (when configured, with all 11 fields listed below). `show container list <name> \| extensive` also works |
| `show container log [lines <1..10000>] [after <seq>] [\| limit name <name>]` | Read sanitized stdout/stderr rows (`name`, `sequence`, `time`, `stream`, `line`), newest last (default `lines 100`). Omit `\| limit name` to merge newest rows across all containers that retain output; `after` requires `\| limit name <name>`. `show container log <name>` also works |
| `monitor container log [\| limit name <name>]` | Stream new log rows as they arrive over SSH/CLI (all containers retaining output when `\| limit name` is omitted). Returns a one-shot sample of the newest 100 rows on REST, gRPC, MCP, and web |
| `request container restart name <name>` | Stop and start a `running` container (resetting backoff), or start a `stopped`/`failed` container. Refuses `disabled` and `waiting-image` |

<!-- source: internal/plugins/container/list_cmd.go -- listCommandDecl, answerContainerList -->
<!-- source: internal/plugins/container/command_detail.go -- buildDetailRows, environmentNamesOnly -->
<!-- source: internal/plugins/container/command_log.go -- logCommandDecl, answerContainerLog -->
<!-- source: internal/plugins/container/register_stream.go -- streamContainerLog, handleMonitorContainerLog -->

### Image store and network commands

| Command | Purpose |
|---------|---------|
| `show container image list` | List stored images (`present`, `previous`), in-flight fetches (`fetching` with `received` bytes), and up to 16 failed fetches (`failed` with `error` and `code`) |
| `show container store` | Show store `path`, filesystem `total`, `free`, `reserve`, `caps-enforced` (live ext4 project-quota state), and per-instance `layers` |
| `show container volume list` | List declared (`in-use`) and undeclared (`orphan`) volumes with configured `size` and measured `used` bytes |
| `show container network list` | List configured networks with `prefix`, `gateway`, bridge `interface`, `mtu`, `masquerade`, and `attached` count |
| `show container interface list` | List container attachments with `instance`, `network`, host-end `interface`, assigned `address`, `mac-address`, and `state` |
| `create container image reference <ref>` | Pull and verify `<ref>` on the store's serialized fetch worker. Returns within 20 s; long pulls continue in the background while `show container image list` reports progress |
| `update container image name <name>` | Re-fetch the container's configured image. If the digest changed, restarts on an empty writable layer and retains the old digest as `previous` |
| `update container image rollback name <name>` | Swap `current` and `previous` generations and restart the container with the previous writable layer |
| `delete container image digest <digest>` | Delete one image (12–64 hex digest prefix, optional `sha256:`). Refuses images held as `current` or `previous` by any configured container |
| `delete container image all` | Delete every image not held by any configured container, listing protected digests under `kept` |
| `delete container volume name <vol> instance <name>` | Delete an orphaned, unheld volume (`instance` keyword is mandatory) |
| `clear container layer name <name>` | Empty a configured container's writable layer (restarting it if running) or remove an orphaned layer folder |

Interactive container shells, piped exec sessions, and bounded one-shot runs
are implemented via `request container shell name <name>`,
`show container session list`, and `delete container session id <id>` (with
limits under `container shell`: `idle-timeout`, `absolute-timeout`, and
`session-limit`, plus the daemon-wide cap of `16`). See
[Container Shell Sessions](../container-shell/index.md).

<!-- source: internal/plugins/container/image_cmd.go -- imageCommandDecls, imageCommandHandlers -->
<!-- source: internal/plugins/container/network/command.go -- networkListDecl, interfaceListDecl -->
<!-- source: internal/plugins/container/shell.go -- shellCommandDecl, sessionListCommandDecl, deleteSessionCommandDecl -->

## Container states

`show container list` reports one of six states per configured container:

| State | Meaning | Key fields |
|-------|---------|------------|
| `running` | Entrypoint process is running | `digest`, `process-id` (in `extensive`), `since`, `restart-count` |
| `waiting-image` | Configured image is absent from the store | `reason` names the whole reference and why it is absent |
| `restarting` | Entrypoint exited or start failed and retry backoff is running (1 s to 30 s, reset after 60 s running) | `restart-count`, `last-exit-status`, `reason` with next start time |
| `stopped` | Entrypoint exited and `restart` policy keeps it stopped (or no start ended yet) | `last-exit-status`, `reason` names exit status, time, and policy |
| `disabled` | `enabled` is `false` | none |
| `failed` | Five consecutive start failures stopped automatic retries | `reason` names the failed step and cause |

<!-- source: internal/plugins/container/state.go -- ContainerFacts -->
<!-- source: internal/plugins/container/list_cmd.go -- containerRowLocked, restartingReason, stoppedReason, waitingReason -->

## Periodic health checks

Configure a `health-check` block under `container instance <name>` to verify
that the workload inside a running container is healthy without altering its
`restart` policy:

```ze-container-root
set container instance cache image redis:7
set container instance cache health-check command "/usr/bin/redis-cli ping"
set container instance cache health-check interval 15
set container instance cache health-check timeout 3
set container instance cache health-check retries 3
set container instance cache health-check start-period 30
```

The example uses the same image as the walkthrough. Keep your existing
image if it differs. Review the changes and run `commit now`.

| Leaf | Type and range | Default | Notes |
|------|----------------|---------|-------|
| `command` | string `1..4096` | mandatory | Parsed with Ze's quoted-word grammar and executed directly inside the container (no host shell) |
| `interval` | `uint16` `1..3600` seconds | `30` | Pause after one probe finishes before the next starts (no overlapping probes) |
| `timeout` | `uint16` `1..300` seconds | `5` | Maximum probe duration; must satisfy `timeout <= interval` |
| `retries` | `uint8` `1..20` | `3` | Consecutive failures after `start-period` required to enter `unhealthy` |
| `start-period` | `uint16` `1..3600` seconds | unset | Startup grace window where failures increment metrics without marking `unhealthy` |

Health checks are **report-only**: an `unhealthy` container keeps `state: running`
and is never automatically restarted. Editing any `health-check` leaf on a
running container live-reconfigures the probe loop without restarting the
container, resetting `health` to `starting` (and measuring `start-period` from
reload time). Removing `health-check` stops probing, clears any active
`doctor-container-unhealthy` warning, and removes per-instance health metrics.
Health state is kept in memory only and resets to `starting` after a daemon
restart.

Health probes do not consume operator shell session slots, do not appear in
`show container session list`, emit no shell audit records, and do not update
`ze_container_shell_*` metrics. Because probes enter the container under entry
design A1, `health-check` is refused on containers that grant `CAP_SYS_PTRACE`
or `all`.

When `health-check` is configured and the container is running,
`show container list` carries `health` (`starting`, `healthy`, or `unhealthy`),
omitting it otherwise. `show container list | limit name <name> | extensive`
adds a `health-check` object whenever `health-check` is configured:

| Field | Presence | Meaning |
|-------|----------|---------|
| `command` | always | Configured probe command |
| `interval` | always | Configured interval in seconds |
| `timeout` | always | Configured timeout in seconds |
| `retries` | always | Configured retry threshold |
| `start-period` | when configured | Startup grace window in seconds |
| `status` | when running | `starting`, `healthy`, or `unhealthy` |
| `consecutive-failures` | always | Consecutive non-healthy probes since last healthy result or grace end |
| `last-check` | after first probe | RFC 3339 completion timestamp |
| `last-exit-status` | on normal exit | Exit status code (omitted on timeout, error, or signal) |
| `last-output` | when non-empty | Sanitized, UTF-8-valid snippet capped at 200 bytes from a 4 KiB per-stream capture |
| `last-error` | when non-empty | Timeout, signal, or launch/precondition error text |

<!-- source: internal/plugins/container/health_config.go -- healthConfig, parseHealthCheck, healthCheckEqual, refuseHealthCheckTraceCapable -->
<!-- source: internal/plugins/container/health_probe.go -- healthOutputCapBytes, healthDrainGrace, boundedCapture, formatHealthProbeOutput -->
<!-- source: internal/plugins/container/health.go -- healthRuntime, startHealthLoopLocked, applyHealthOutcomeLocked, healthDetailSnapshot -->
<!-- source: internal/plugins/container/command_detail.go -- healthCheckDetail, keyHealthCheck -->

## Reading and streaming logs

Each container's `log` setting controls stdout and stderr capture:

- `buffer` (default): retains the newest 1 MiB of sanitized lines in an
  in-memory ring buffer. Control characters (except tab) are stripped and lines
  over 4096 bytes split at UTF-8 rune boundaries.
- `system`: captures into the ring buffer and writes each sanitized line to Ze's
  system log.
- `none`: drains both pipes without buffering or logging. `show container log`
  refuses a container configured with `log none` and suggests
  `set container instance <name> log buffer`.

The ring buffer lives in memory, so a daemon restart clears it. On SSH and the
CLI, `monitor container log` polls the buffer every 250 ms (using `after <seq>`
when narrowed with `| limit name <name>`, or per-container sequences when
omitted) and streams new rows as JSON lines until interrupted. On REST, gRPC,
MCP, and the web admin tree, it returns a one-shot sample of the newest 100
rows.

<!-- source: internal/plugins/container/output.go -- outputBuffer, outputText -->
<!-- source: internal/plugins/container/command_log.go -- answerContainerLog, parseLogArgs -->
<!-- source: internal/plugins/container/register_stream.go -- monitorLogPollInterval, streamContainerLog -->

## Secrets and environment variables

- Use `environment <NAME> secret <value>` for sensitive variables and
  `registry <host> authentication password <value>` for registry credentials.
  Both leaves are marked `ze:sensitive` and render as `/* SECRET-DATA */` in
  `show config`.
- `show container list | extensive` lists configured environment variable
  **names only**, never values or secrets.
- Ze never logs environment variable values, secrets, or registry credentials
  in listings, doctor findings, or its own diagnostic messages.
- **Warning about workload logs and health-check output:** `show container log`,
  `monitor container log`, and health-check `last-output` capture whatever the
  workload or probe writes to stdout and stderr. If a workload or health-check
  probe prints an environment secret or token, that text appears in the log
  buffer, `show container list | extensive`, or `doctor-container-unhealthy`
  findings to any user authorized to read them. Do not print secrets from
  health-check probes.

<!-- source: internal/plugins/container/yang/ze-container-conf.yang -- leaf secret, leaf password -->
<!-- source: internal/plugins/container/command_detail.go -- environmentNamesOnly -->

## Doctor checks and fixes

All container doctor codes start with `doctor-container-`. The six spanning
runtime checks run alongside the runtime (`791`–`795`, `797`), store (`796`),
and network (`798`–`805`) checks:

| Check | Order | Code | Severity | Reported when | Fix |
|-------|-------|------|----------|---------------|-----|
| `container-image-absent` | 806 | `doctor-container-image-absent` | warning | Container is in `waiting-image` | `ze create container image reference REFERENCE` (or `set container registry HOST source-address auto` when no usable registry entry exists) |
| `container-restarting` | 807 | `doctor-container-restarting` | warning | Container restarted 3 or more times since its last 60 s stable run | `ze show container log \| limit name NAME` |
| `container-stopped` | 797 | `doctor-container-stopped` | warning | Container exited on its own with non-zero status and stays stopped | `ze request container restart name NAME` |
| `container-failed` | 795 | `doctor-container-failed` | error | Container failed five consecutive starts and is in `failed` | Cause-specific command or `ze request container restart name NAME` |
| `container-store-orphan` | 808 | `doctor-container-store-orphan` | warning | Store retains a writable layer or volume no longer in config | `ze clear container layer name NAME` or `ze delete container volume name VOLUME instance NAME` |
| `container-session-process-survived` | 809 | `doctor-container-session-process-survived` | warning | A shell session process survived `SIGHUP` and `SIGKILL` | `ze request container restart name NAME` |
| `container-terminal-refused` | 810 | `doctor-container-terminal-refused` | warning | Container sent an invalid non-PTY-master descriptor on the console socket | `ze show container log \| limit name NAME` |
| `container-unhealthy` | 811 | `doctor-container-unhealthy` | warning | Running container's `health-check` reached `retries` consecutive failures past `start-period` | `ze show container list \| limit name NAME \| extensive` |
| `container-storage-usage` | 812 | `doctor-container-storage-full` | warning | Capped writable layer or persistent volume uses 90% or more of its storage cap. One large write to a very small cap can be refused below 90%, with no warning | Layer: `set container instance NAME storage MEBIBYTES` with the larger value the finding gives. A running container restarts and keeps its data. When the finding says a larger cap is already configured, `ze request container restart name NAME` applies it and keeps the data. When no larger cap helps, the finding says why and gives `ze clear container layer name NAME`, which deletes everything the container has written there. Volume: `set container instance NAME volume VOLUME size <SIZE>` |
| `container-port-blocked` | 798 | `doctor-container-port-blocked` | warning | Forward-hook drop chain blocks a published port | `set firewall ...` term lines printed by the finding |
| `container-resolver-empty` | 805 | `doctor-container-resolver-empty` | warning | Container started with neither `container instance NAME name-server` nor any usable non-loopback router DNS server | `set container instance NAME name-server <ip>` or `set system name-server <ip> source-address auto` |
| `container-quota` | 791 (post-config) | `doctor-container-kernel-quota-unavailable`, `doctor-container-kernel-quota-unknown` | error / warning | Enabled container configured on a kernel without `CONFIG_QUOTA` (`/proc/sys/fs/quota`) or when `/proc/sys/fs` cannot be read | Run on a kernel built with `CONFIG_QUOTA` |
| `container-storage-quota` | 792 (post-config) | `doctor-container-storage-quota-unavailable`, `doctor-container-storage-quota-unknown` | error / warning | Enabled container configured on a data directory that cannot enforce ext4 project quotas (or whose quota state could not be read) | `export ZE_DATA_DIR=<ext4-with-prjquota>` |

Use `ze show diagnostic <code>` for the full explanation of any code. For
runtime checks (`container-out-of-memory`, `container-process-limit`,
`container-stop-killed`, `container-cleanup-incomplete`), store checks
(`container-store`), and network checks (`799`–`805`), see
[Doctor and Runtime Health Checks](https://github.com/ze-software/ze/blob/main/docs/architecture/doctor-and-health-checks.md).

<!-- source: internal/plugins/container/doctor.go -- spanningDoctorChecks, runtimeDoctorChecks, containerDiagnosticCodes -->
<!-- source: internal/plugins/container/doctor_store.go -- storeDoctorChecks, storeDiagnosticCodes -->
<!-- source: internal/plugins/container/network/doctor.go -- manager.doctorChecks -->

## Prometheus metrics

When `telemetry prometheus enabled true` is configured, the `container` plugin
exports twelve metrics (seven instance metrics and five shell session metrics):

| Metric | Type | Labels | Meaning |
|--------|------|--------|---------|
| `ze_container_instances` | gauge | `state` | Count of configured containers in each of the six states (0 for unused states) |
| `ze_container_instance_running` | gauge | `name` | `1` while the container is `running`, `0` otherwise |
| `ze_container_instance_restarts_total` | counter | `name` | Total automatic restarts after the first start |
| `ze_container_instance_last_exit_status` | gauge | `name` | Last exit code, or `128 + signal` when ended by a signal (deleted when unset) |
| `ze_container_instance_oom_kills_total` | counter | `name` | Cumulative cgroup v2 `memory.events` `oom_kill` count for the instance |
| `ze_container_instance_healthy` | gauge | `name` | `1` when health status is `healthy`, `0` when `health-check` is configured and status is `starting`, `unhealthy`, or not running |
| `ze_container_instance_health_checks_total` | counter | `name`, `result` | Total completed health-check probes by outcome (`healthy`, `unhealthy`, `timeout`, `error`) |
| `ze_container_shell_sessions_open` | gauge | `name` | Currently open shell sessions for the container |
| `ze_container_shell_sessions_started_total` | counter | `name` | Total shell sessions started for the container |
| `ze_container_shell_sessions_ended_total` | counter | `reason` | Total shell sessions ended across containers, by end reason |
| `ze_container_shell_bytes_in_total` | counter | `name` | Total input bytes relayed into shell sessions for the container |
| `ze_container_shell_bytes_out_total` | counter | `name` | Total output bytes relayed out of shell sessions for the container |

Per-instance series are deleted when a container leaves the configuration.
`ze_container_instance_healthy` and all four
`ze_container_instance_health_checks_total{name,result}` series are also deleted
when `health-check` is removed on reload.

<!-- source: internal/plugins/container/metrics.go -- bindMetrics, syncStateMetrics, deleteInstanceMetrics, setInstanceHealthy, incInstanceHealthCheck, deleteInstanceHealthMetrics, addOOMKills, incRestarts -->

## Mapping from a common router container model

If you already know an established router OS container model, use these Ze
spellings:

| Common router concept | Ze equivalent |
|-----------------------|---------------|
| Named container list | `container instance <name>` |
| Disable flag (no value) | `enabled false` (positive boolean, default `true`) |
| Command string + arguments string | `entrypoint` and `argument` ordered word lists |
| Environment variable list | `environment <NAME> value <text>` or `environment <NAME> secret <text>` |
| Hostname | `hostname` (defaults to instance name) |
| Restart policy with bare negative word | `restart never \| on-failure \| always` (default `on-failure`) |
| `0` meaning unlimited memory/CPU/shm | Not accepted; every limit has a positive range and default |
| Decimal CPU cores string | `cpu` integer percent of one core (`150` = 1.5 cores, default `100`) |
| Auto-generated MAC keyword rewritten at commit | Omit `mac-address`; Ze derives a stable address and never edits config |
| External log backend names | `log buffer \| system \| none` (default `buffer`) |
| Host-path bind-mounted volume | Ze-managed `volume <name> { destination <path>; read-only <bool>; }` |
| Published port source/destination words | `public-port`, `public-address`, `container-port` |
| Always-on outbound NAT | `masquerade` boolean (default `true`) |
| Unverified TLS flag for registry | Not offered; use `transport http` or `trust-anchor <pki-ca>` |
| All-privileges flag | Not offered; grant individual `capability`, `host-namespace`, or `device` items |
| Pull image command | `create container image reference <ref>` |
| Show container detail command | `show container list \| limit name <name> \| extensive` |
| Show / follow container logs | `show container log \| limit name <name>` / `monitor container log \| limit name <name>` |
| Remove unused images | `delete container image all` |


## Related tasks

- [Open a container shell](https://ze-software.net/release/master/guides/container-shell/) — Run a command or a session inside a running container.
- [Apply firewall rules](https://ze-software.net/release/master/guides/firewall/) — Match traffic and choose the action.
- [Check before startup](https://ze-software.net/release/master/guides/system-readiness/#offline-ze-doctor) — Run the offline checks with ze doctor.


## Feature overview

- [Containers on the Router](https://ze-software.net/release/master/features/#feature-containers) — Run standard OCI container images under Ze, without Docker.


## Implementation evidence

- [Containers](https://ze-software.net/release/master/reference/feature-status/#feature-containers) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
