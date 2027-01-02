# Operations

Running Ze in production: SSH access, signals, health checks, environment variables, and troubleshooting.

## SSH Server

Ze exposes its CLI over SSH. `ze cli`, `ze cli -c`, and `ze signal` commands connect to this server. Most `ze show` subcommands do too, except local ones (version, bgp decode/encode, env, schema, yang, completion) which run in-process.

If a session reaches an internal Ze defect, the session ends with status 1.
If the error names a crash record, read it from a host shell with
`ze show crashes '|' limit name <record>`. Replace `<record>` with the
filename in the error. A defect during authentication refuses that login.
The listener and every other session keep running, and each such panic is
logged, crash recorded, and counted in
`ze_task_panics_total{component="ssh"}` ([monitoring](../monitoring/index.md)).
<!-- source: internal/component/ssh/panic_guard.go -- panicMiddleware, endSessionAfterPanic, containAuth -->
<!-- source: internal/plugins/crashes/selection.go -- CrashSelection -->

### Setup

```bash
ze init                        # interactive: prompts for username, password, host, port
```

Defaults: `127.0.0.1:2222`, ED25519 host key auto-generated.

The host and port are where `ze cli` connects. `ze init` writes the same
endpoint as the SSH listener at the top of the initial config, followed by
the discovered interfaces, so a bare `ze start` listens where the CLI looks.
The host must therefore be an IP address and the port a number from 1 through
65535; `ze init` refuses anything else before it creates the store. `--seed`
and `--managed` write no initial config, so they also take a host name.
<!-- source: internal/plugins/init/main.go -- checkListenerEndpoint, writeInitialConfig, writeSSHListener -->

Credentials are stored under `database/` in the resolved configuration folder,
with bcrypt-hashed passwords. Initialization seeds every key before publishing
the directory, so an interrupted initialization cannot expose partial credentials.
<!-- source: internal/plugins/init/main.go -- Run, runInit, runInitPublished -->

| Init flag | Effect |
|-----------|--------|
| `--managed` | Enable managed fleet mode |
| `--force` | Replace an existing store, preserving a `.replaced-<stamp>` backup |
| `--yes` | Confirm `--force` without a terminal prompt |
| `--web-cert <address>` | Generate a web TLS certificate for the listen address |
| `--web-cert-name <name>` | Add a DNS name to the generated certificate |
| `--seed` | Build `database.zefs` as an appliance seed artifact, without build-host interface discovery |
| `--confirm` | Ask about each discovered interface and write only the ones answered yes; only `yes`, `y`, `no` or `n` answers, and anything else is asked again; refused with `--seed`, `--managed` and `--from` |
<!-- source: internal/plugins/init/main.go -- Run, profileFromFlags -->

Without `--confirm`, the initial config holds every discovered interface,
including the ones another program owns (`docker0`, a container's veth), and a
root ze manages each of them. With it, `ze init` asks one question per interface
after the instance name, showing its kind, name, MAC address, the bridge or bond
it is a member of, and its kernel alias. `yes` or `y` writes it, and `no` or `n`
leaves it out. Nothing else decides: an empty line or any other answer prints a
notice on stderr and asks about the same interface again. Input that ends
before every interface is answered is refused, and no store is written
([Discovery During Init](../configuration-model/index.md#discovery-during-init)).
<!-- source: internal/plugins/init/main.go -- confirmInterfaces, readAnswer -->

### Reinitializing

Running `ze init` a second time fails with `error: database already exists`. This is intentional -- it prevents accidental credential loss.

To reinitialize:

```bash
ze signal stop                 # daemon must be stopped first
ze init --force                # prompts for confirmation interactively
```

`--force` stages the new store before moving the old tree to
`database.replaced-<stamp>`. An existing blob is backed up as
`database.zefs.replaced-<stamp>`. The backup retains the previous credentials
and configs. Confirmation requires a terminal unless `--yes` is supplied.
Replacement acquires the same ownership lock as the daemon and refuses while
any process owns the store, including a web-only daemon. Changing the SSH target
does not bypass this protection.
<!-- source: internal/plugins/init/main.go -- Run, runInit -->

The initial config is written under the name the store's instance name gives it. When that name cannot be read, `ze init` fails with `name initial config: ...` before it opens the interface backend, rather than writing the config under `ze.conf`.
<!-- source: internal/plugins/init/main.go -- writeInitialConfig -->

### Store folder and ownership

An explicit config path selects its parent folder. Without one, clients and
daemons use `ze.config.dir`, then the binary's default configuration folder.
`-` uses the same environment/default resolution. To reach credentials for a
daemon started on a non-default folder, set `ZE_CONFIG_DIR` to that folder.
<!-- source: internal/core/resolve/resolve.go -- StoreDir -->

`ze start <file>` creates `database/` when neither store shape exists and reads
the explicit file on every start. Its daemon commits update that file and stored
history. Bare `ze start` reads the stored active configuration. A `database.zefs`
beside the live location is refused without conversion. The diagnostic names
`ze init --from <source>`, which imports a blob from a local path or from an
`http` or `https` URL, optionally pinned with `--sha256 <hex>`.
Appliance first boot already imports its seed explicitly.

Stored history keeps each committed config once, named by its SHA-256, and every
read of a version checks that hash. A store that `ze data repair` salvaged can
keep an active pointer whose version was dropped. Bare `ze start` then exits 1
and names `meta/config/<name>/active` and the stamp; it never serves the mirror,
the rollback or an empty config. `ze start <file>` rebuilds the active version
from the file, leaves `rollback` on the version that still reads, and logs the
stamp that would not resolve. `ze data check` lists what repair left behind.
<!-- source: internal/component/config/storage/pointer.go -- ReadActiveConfig, PromoteCandidate -->
<!-- source: cmd/ze/hub/config_source.go -- initializeConfigSource -->
<!-- source: cmd/ze/ze_core_start.go -- openExplicitStore, cmdStart -->

Without a file, `ze start` names its config after the instance name (`meta/instance/name`), or `ze.conf` when that key is absent, blank or not a valid file stem. When the key exists but cannot be read (a CRC mismatch, an I/O error), `ze start` exits 1 with an error that names `ze doctor` and `ze init`, rather than starting `ze.conf` on a device whose own name it could not read.
<!-- source: internal/core/resolve/resolve.go -- DefaultConfig -->
<!-- source: cmd/ze/ze_core_start.go -- cmdStart, cmdStartManaged -->
<!-- source: internal/plugins/init/main.go -- Run -->
<!-- source: cmd/ze/ze_core_autoinit.go -- gokrazyAutoInit -->

The tree root and every directory beneath it must be 0700, each frame file 0600,
and all must belong to the caller. Symlinks and non-regular leaves are refused.
Root has no ownership exception. Permission errors name the path and the repair.
Only one process may own the store for writing. Read-only credential lookup and
inspection remain available while that owner runs; offline writers such as
`ze connect add`, `remove`, and `default` refuse until it stops.
<!-- source: internal/component/config/storage/open.go -- Open, OpenReadOnly, lockOwner -->

The owner holds `database.lock` until the store closes. The lock stays outside
the replaceable tree. Removing this file would break writer exclusion.
Initialization uses a private random staging directory and a no-replace rename.
<!-- source: internal/component/config/storage/open.go -- populateOwned, lockOwner -->
<!-- source: internal/component/config/storage/tree.go -- makeStage -->

<!-- source: internal/core/resolve/resolve.go -- StoreDir, StorageFor -->
<!-- source: internal/component/cli/sshclient/client.go -- ResolveStoreDir, openStoreIfReadable -->
<!-- source: internal/plugins/connect/main.go -- AddCredentials, RemoveCredentials, SetDefault -->

### Offline data access

`ze data --path <folder>/database` addresses a tree, while an explicit `.zefs`
file addresses a blob artifact. Run mutating commands only after stopping the
owning daemon and as the store owner, except `ze data rm`, `ze data write` and
`ze data import`: while the daemon runs, `rm` sends each removal to that daemon
as `delete data key <key>`, `write` sends the file as
`update data key <key> content <base64>`, `import` sends each file as
`update data config name <name> content <base64>`, and each prints the same
lines. These
commands expose decoded values, never the tree's framing bytes.

| Command | Effect |
|---------|--------|
| `ze data list` | List keys recursively |
| `ze data cat <key>` | Read a key |
| `ze data write <key> <file>` | Write a file's bytes into a raw key (`-` reads stdin); while ze runs, through the daemon, which writes runtime-state keys only, up to 195,840 bytes (see `update data key`) |
| `ze data import <file>...` | Import each file as the config named by its file name; a config that exists gets a new active version, the previous one kept as rollback; while ze runs, through the daemon, up to 195,840 bytes per file (see `update data config`) |
| `ze data rm <key>...` | Remove keys; while ze runs, through the daemon, which removes runtime-state keys only (see `delete data key`) |
| `ze data registered` | Show registered key patterns |
| `ze data check` | Check integrity; exits 0 clean, 1 corrupt, 2 unreadable; runs while ze runs |
| `ze data repair --output <path>` | Copy recoverable keys into a new destination; runs while ze runs, and installing the copy needs ze stopped |
| `ze data backup <file> [spare <n>]` | Copy every key to one exact-fit 0600 blob artifact under the store lock; offline only |
| `ze data restore <file> config [name <source-name>]` | Commit the artifact's config and saved IRR or firewall DNS filter inputs as a new active version when offline. While a daemon owns the store, run `request data restore path <absolute-file> config` live through the daemon. |
| `ze data restore <file> full` | Offline, replace the whole tree with the artifact's keys, keeping the previous tree as `database.replaced-<stamp>` and the artifact unchanged. While a daemon owns the selected store, request verified recovery through that owner; replacement follows clean teardown. |
| `request data backup path <absolute-file> [spare <n>] [force]` | Live backup of the daemon's store, written on the daemon's host |
| `request data restore path <absolute-file> config [name <source-name>]` | Live config restore through the daemon: stages the artifact's config and saved IRR or firewall DNS filter inputs as the candidate, active only when the reload accepts it. Refused while a `commit confirmed` window is open. |
| `request data restore path <absolute-file> config [name <source-name>] client <name>` | The hub restores the named client's configuration and sends `config-changed` without reloading. If the configuration needs saved filter inputs, the hub refuses before staging because it can send only configuration text. See [Fleet configuration](../fleet-config/index.md) for recovery on the client. |
| `request data restore path <absolute-file> full` | Accept a verified complete copy for recovery after clean shutdown and successful store close; response delivery triggers the existing restart, and acceptance is distinct from completion |
| `delete data key <key>` | Live removal of one runtime-state key (under `meta/` outside `meta/config/`) through the daemon's own store; a configuration key, a key whose granted plugin runs, and an absent key are refused |
| `update data key <key> content <base64>` | Live write of one runtime-state key, created or replaced with the decoded bytes; `content` is at most 261,120 base64 characters (195,840 bytes, one SSH packet with the command); refused as `delete data key` refuses, and recorded with `<redacted>` for the content |
| `update data config name <name> content <base64>` | Live import of one config as a new version: for the daemon's own config, staged and active only when the reload accepts it, refused while a `commit confirmed` window is open or a change is staged; for another name, committed with no reload; `content` has the bound of `update data key`, and a larger config is restored with `request data restore path <file> config` |
| `request data repair path <absolute-output>` | Live salvage: the daemon writes a new store holding every entry that reads, on its own host, with its writes held for the walk; answers the recovered and skipped counts |
| `show data check` | The store's integrity verdict through the daemon: the entry counts and one row per corrupt entry and per history finding |
| `ze data encode [--crc\|--header] [--cap N] <string\|->` | Encode a netcapstring for inspection |

<!-- source: internal/component/config/storage/cli/main.go -- subcommandHandlers, removeKeysThroughDaemon, writeKeyThroughDaemon -->
<!-- source: internal/component/config/storage/cli/cmd_restore.go -- cmdRestoreConfig, restoreConfig, ReadSelectedRestoreSource -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataKeyDelete, handleDataRestore, restoreSelectedConfigFromSource -->
<!-- source: internal/component/config/storage/cli/data_rpc_repair.go -- handleDataRepair -->
<!-- source: internal/component/config/storage/cli/storage_data.go -- dataCheck -->
<!-- source: internal/component/config/storage/cli/data_rpc_full_restore.go -- acceptFullRestore, fullRestoreLifecycleUnavailable -->

A full daemon restore requires the outer live-tree lifetime installed by
`ze start`. It first makes an independent verified source. After its accepted
response is delivered, the daemon drains and stops normally. The store is
replaced only after all runtime borrowers return and the original writer closes
successfully. An unclean result prevents replacement. Exit 75 keeps the existing
supervisor restart contract; a foreground caller must start Ze again. A failed
recovery retains its private source and names the command that finishes it.
`config`, `name` and `client` cannot be combined with `full`.

When a daemon owns the selected store, local `ze data restore <file> full`
sends that same request to its owner. The local command confirms the source,
digest, byte count and restart status in the acceptance receipt before reporting
success. This confirms acceptance; completion still follows clean teardown.
<!-- source: internal/component/config/storage/cli/cmd_restore.go -- restoreFullThroughDaemon, fullRestoreAnswer.matches -->

### Connection

```bash
ze cli                                       # interactive CLI
ze cli -c "show bgp peer"                    # single command
ze show bgp peer                             # read-only shorthand
ze cli -c "request peer transit teardown 2"  # one-shot command
```
<!-- source: internal/component/cli/client/main.go -- Run -->

An operator can use a standalone or downloaded Ze binary without creating a
local database. Supply the remote endpoint and username explicitly, with the
password in `ZE_SSH_PASSWORD` or the interactive password prompt:

```bash
ZE_SSH_PASSWORD='your-password' ./ze cli --remote 127.0.0.1:2222 --user operator -c "show version"
```

An available local store is an optional credential source. A nonempty store
that is corrupt or unsafe still causes an error; explicit credentials do not
bypass its validation or the remote host-key checks.
<!-- source: internal/component/cli/sshclient/client.go -- readCredentials, openStoreIfReadable -->

### Override Host/Port

An SSH tunnel is an alternative when Ze listens only on the device's loopback
interface. The example below assumes
the daemon's SSH listener is `127.0.0.1:2222` on a Linux host reachable through
the host's ordinary SSH service:

```bash
# Keep this tunnel running in a separate terminal.
ssh -N -L 12222:127.0.0.1:2222 operator@router.example

# In the operator terminal:
export ZE_SSH_HOST=127.0.0.1
export ZE_SSH_PORT=12222
export ZE_SSH_USERNAME=operator

# Prompts for the Ze account's password unless ZE_SSH_PASSWORD is set.
ze signal reload --host 127.0.0.1 --port 12222
```

For direct remote access, Ze verifies the server against the current user's
OpenSSH `~/.ssh/known_hosts`. Use `ZE_SSH_KNOWN_HOSTS=/absolute/path/to/known_hosts`
to select another trust file. Provision that file from a trusted source and
compare the server fingerprint with your trusted device inventory or operator
before trusting it. Ze refuses unknown, changed, or revoked keys and never
enrolls a key automatically. OpenSSH hashed hosts and `[host]:port` entries
work through the same parser. Loopback keeps its existing local trust policy;
`ze.ssh.insecure` remains an explicit verification override.

When you connect by name, Ze looks the name up before it reads the trust file.
If no DNS server is configured, or the name does not exist, that is the error you
see first. Settle the name first, because the trust file stores a key under the
host you typed: a key enrolled for a name does not serve a connection by IP
address.
<!-- source: internal/component/cli/sshclient/answer.go -- dialDaemonContext, checkHostResolves -->

```bash
ZE_SSH_KNOWN_HOSTS="$HOME/.ssh/known_hosts" ZE_SSH_PASSWORD='your-password' \
    ./ze cli --remote router.example:2222 --user operator -c "show version"
```
<!-- source: internal/component/cli/sshclient/host_keys.go -- knownHostsPath, knownHostKeyCallback, knownHostKeyError -->
<!-- source: internal/component/cli/sshclient/client.go -- hostKeyCallback, resolveHostPort -->

### SSH source access lists

Add `allow-from` and `deny-from` under `environment ssh` to restrict which
client addresses may open SSH sessions. Refused clients are closed at `Accept`
before the SSH banner (`ze_ssh_source_refused_total`), list edits apply live
without rebinding or dropping open sessions, and a plain commit that would lock
out your own SSH source address is refused unless you use `commit confirmed`.
Remote commits that trigger plugin `"risk"` warnings against the committing
session's resolved egress route also stop before apply unless you run
`commit confirmed <seconds>`, [`commit monitored <seconds>`](../config-editor/index.md#commit-monitored)
or `commit now force`. A change of the static, OSPF, IS-IS or BGP route that carries your
session is one of them, and so is a new static route that would take it over. Some changes
that can cut you off [give no warning](../config-editor/index.md#editor-commands). Neither `force` nor `commit monitored` bypasses
direct service ACL or interface-VRF lockouts. Run `commit verify` (SSH, Web, or
API) to inspect live plugin warnings without applying state. Over gNMI `Set`,
optional `ze-commit-force` metadata (`"true"` or `"1"`) overrides non-lockout
plugin `"risk"` warnings while keeping the socket peer address authoritative.
`ze-commit-confirmed` is refused with `INVALID_ARGUMENT` because gNMI `Set`
does not open an automatic rollback window; use `commit confirmed <seconds>`
over SSH or the web editor for confirmed commits and direct ACL/VRF lockout
changes.
See [Service source access lists](../source-access-lists/index.md).
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- uses policy:source-access -->
<!-- source: internal/component/ssh/metrics.go -- countSSHSourceRefusal -->
<!-- source: internal/core/sourceaccess/commit_guard.go -- CheckCommitLockout -->
<!-- source: internal/component/config/transaction/verify_risk.go -- TxCoordinator.checkRiskGate -->
<!-- source: pkg/plugin/rpc/session_route.go -- VerifyOrigin.SessionRouteFor -->

## Signals

### Via SSH (preferred)

| Command | Effect |
|---------|--------|
| `ze signal reload` | Transactionally reload configuration (add/remove/update peers) |
| `ze signal stop` | Graceful shutdown: stop drain, then Cease to every peer (no GR marker) |
| `ze signal restart` | Graceful restart: writes the GR marker (RFC 4724), drops BGP sessions without a Cease, drain kind `restart` |
| `ze signal status` | Dump process status |
| `ze signal quit` | [Log goroutine stacks and stop Ze](#diagnostic-shutdown) |
<!-- source: internal/plugins/signal/main.go -- Commands registry -->

### Diagnostic shutdown

**This stops Ze and disconnects peers.** Use `ze signal quit`
from a host shell only during a planned outage. Ze logs the goroutine
stacks and requests a graceful shutdown. To collect evidence while Ze
keeps running, see [Collecting Debug Information](#collecting-debug-information).
<!-- source: internal/plugins/signal/main.go -- commands -->
<!-- source: internal/component/plugin/server/system.go -- handleDaemonQuit -->

### Via Unix Signals

| Signal | Effect |
|--------|--------|
| `SIGHUP` | Transactionally reload configuration |
| `SIGTERM` / `SIGINT` | Graceful shutdown: stop drain, then NOTIFICATION Cease to all peers. A second one skips or cuts the drain, a third forces exit 1 (see Stopping) |
| `SIGUSR1` | Dump status to stderr |
<!-- source: cmd/ze/hub/main.go -- signal.Notify, SIGHUP/SIGTERM/SIGINT handling -->

Reload writes the edited config as a candidate version. The active pointer moves
only after verification, apply, and subsystem reload succeed. A failed reload
clears the candidate and keeps the previous active config.

A SIGHUP that arrives while the process is still in Go package initialization,
before `main` registers any handler, kills ze. That window is the first few
hundred milliseconds after exec, and nothing in ze runs earlier. The remedy is
the supervisor's: start ze with SIGHUP ignored. Go keeps an inherited ignored
SIGHUP until ze registers it, so the signal is lost in that window instead of
fatal, and every later SIGHUP reloads. `ze install systemd` writes this into the
unit (`sh -c 'trap "" HUP; exec ze start'`), because systemd has no directive
that ignores a signal. A supervisor you write yourself does the same, or never
sends SIGHUP before ze is ready. Details: `docs/architecture/behavior/signals.md`.

### Stopping

Every stop takes the same path: SIGTERM, Ctrl+C, `ze signal stop`,
`request shutdown`, `request halt` and a plugin failure under the `fatal`
policy. Ze first lets a config commit already running finish, then runs the
stop drain: each plugin that declared a drain budget is asked, in parallel, to
make Ze unattractive to its neighbours before the sessions close, and Ze waits
for the answers, for each plugin no longer than the budget it declared. The
wait ends at the latest 60 s after the stop began. Only
then does teardown start, and BGP sends Cease (Administrative Shutdown) to every
peer. With no drain-registered plugin the stop is as fast as it was.

A stop that arrives while Ze still starts its plugins, for example while VPP reserves
its memory, waits until they have started. Ze then stops as above. A second Ctrl+C
changes nothing until then.

You can log in over SSH before every plugin has started. A commit made then waits
until they have, however long that takes, and is applied after that. When the start
fails, the commit is refused.
<!-- source: cmd/ze/hub/startup_wait.go -- waitStartedForChange -->

`ze start` exits 0 after an ordinary clean stop. An intentional in-place restart
exits 75 after teardown: the generated systemd unit marks it successful and
forces restart, and gokrazy's normal supervision loop starts the next process.
A foreground invocation exits 75 and needs its caller to start it again.
A stop a plugin caused
exits 1, as a refused startup does: a plugin under the `fatal` policy failed,
or a plugin declares it must not be restarted while its block asks for
`respawn true`. The error ze writes to stderr names the plugin and the reason,
so `Restart=on-failure` restarts ze and a script sees the failure. For a
`fatal` plugin its fix is `ze doctor`; when the store could not record the
stop, doctor cannot name it, and the error sends you to the ze log lines that
name the plugin instead. For the respawn disagreement the fix is the config
change: remove the `respawn` leaf, or run a plugin that declares `restart`. A fatal plugin that fails on every boot therefore restarts
ze in a loop under `Restart=on-failure` until systemd's start limit
(`StartLimitBurst` within `StartLimitIntervalSec`) stops it. A plugin that
exits after the stop has begun does not change its exit status. A forced exit
(a signal during teardown) is also 1.

`request restart`, `ze signal restart`, `ze signal reboot` and `request reboot` drain with kind
`restart`: BGP sessions are dropped without a Cease so peers keep the routes for
graceful restart. Any IGP wait during that drain runs while BGP peers hold the
routes as stale, so the BGP restart time must exceed the drain plus teardown and
start.

Each phase prints what the next Ctrl+C or SIGTERM does:

| Phase | Printed line | Next signal |
|-------|--------------|-------------|
| Config fence | `Stopping: finishing config changes (Ctrl+C again to skip the drain)...` | skips the drain ("drain skipped by signal") |
| Drain | `Draining routing protocols for up to N s (Ctrl+C again to stop now)...` | aborts the drain ("drain aborted by signal"), teardown goes on |
| Teardown | `Shutting down (Ctrl+C again to force)...` | forces exit 1 |

After `request shutdown` the first signal is the one that aborts the drain. Once
the drain has begun the stop is final: a plugin that exits is not restarted.
<!-- source: cmd/ze/hub/drain.go -- stopSignals, runStopDrain, requestRestartStop, requestRebootStop -->
<!-- source: internal/component/plugin/server/drain.go -- BeginDrain, DrainRound.Run -->

#### Draining before stop

Each routing protocol enables stop drain with its own `drain-on-shutdown` leaf
(all default to `0` seconds, so stops stay fast until configured, and commit
verification refuses values above the 60 s daemon drain ceiling):

- `bgp drain-on-shutdown <seconds>`: configured on top-level `bgp`; tags covered routes with RFC 8326
  `GRACEFUL_SHUTDOWN` (`65535:0`, plus `LOCAL_PREF 0` on iBGP copies) and
  replays `bgp-rib` before Cease 6/2; stays silent on `request restart`,
  `ze signal restart`, `request reboot`, and `ze signal reboot`.
- `ospf drain-on-shutdown <seconds>`: configured per instance (top-level or inside `network instance`); advertises RFC 6987 `MaxLinkMetric`
  (`0xffff`) across OSPFv2/OSPFv3 plus raised external (`0xfffffe` E2,
  `0x7fffff` E1) and stub (`0xffff`) metrics across the default instance and
  every configured named network instance concurrently within the shared stop
  deadline; on `restart`/`reboot` with the restarter role enabled, originates
  RFC 3623/5187 Grace-LSAs (reason 1 `in-place`, reason 2 `reboot`) and waits
  for neighbor acknowledgments.
- `isis drain-on-shutdown <seconds>`: configured per instance (top-level or inside `network instance`); sets RFC 3787 overload in LSP 0 plus
  raised IP reachability metrics (`0x7f000000` wide, `63` narrow) on both
  `stop` and `restart`, draining the default instance and every configured
  named network instance concurrently within the shared stop deadline.

These same per-protocol `drain-on-shutdown` timers also drive **scoped pre-teardown
drains** when a live configuration reload (`commit` or `ze signal reload`) deletes a
non-default network instance or changes its `table` ID. Only the deleted or renumbered
instances are drained, closed, and withdrawn before dataplane VRF teardown; `default` and
all surviving instances remain untagged and online, and scoped live drains do not prevent
later instance reloads or the final whole-daemon stop drain on `SIGTERM` or `ze signal stop`.
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->
<!-- source: internal/component/plugin/server/drain.go -- Server.BeginInstanceDrain -->
<!-- source: pkg/plugin/sdk/sdk_drain.go -- drainWorker.admit -->
<!-- source: internal/component/bgp/reactor/drain.go -- Reactor.RunInstanceDrain -->

`systemctl stop ze` and `systemctl restart ze` both send `SIGTERM` and therefore
run the stop drain before stopping the daemon; use `request restart` or
`ze signal restart` when you want BGP graceful restart without draining. When
BGP graceful restart is combined with an IGP `drain-on-shutdown` wait during
`request restart` or `request reboot`, size BGP's graceful-restart `restart-time`
above the longest IGP drain wait plus teardown and start time, because BGP
sessions are already dropped silently before the IGP drain runs.

For systemd deployments, `ze install systemd` writes `TimeoutStopSec=90` (60 s
drain ceiling plus 30 s teardown margin) and `KillMode=mixed` so `SIGTERM` goes
to `ze` alone rather than killing external plugins mid-drain. `ze doctor`
verifies the effective unit settings (`systemctl show -p TimeoutStopUSec -p KillMode ze`)
and warns under `doctor-service-stop` if `TimeoutStopUSec` is below 90 s or
`KillMode` is not `mixed`.
<!-- source: internal/plugins/systemd/unit.go -- stopTimeoutSeconds, stopKillMode, BuildUnitFile -->
<!-- source: internal/plugins/systemd/doctor.go -- checkServiceStop, checkServiceStopOutput -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- leaf drain-on-shutdown -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- leaf drain-on-shutdown -->
<!-- source: internal/plugins/ospf/drain.go -- drainOSPF -->
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- leaf drain-on-shutdown -->
<!-- source: internal/plugins/isis/drain.go -- engine.drain, drainEngines -->

### Exit Codes (signal command)

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | The command line was refused: no command, an unknown command, or a word after it that is not an option |
| 2 | No SSH credentials (run `ze init`) |
| 4 | Signal delivery failed, including no daemon listening at the address |
<!-- source: internal/plugins/signal/main.go -- Run, cmdSSHExec, ExitSuccess/ExitNotRunning/ExitNoCredentials/ExitSignalFailed -->

`ze signal` and `ze status` dial the address `ze cli` dials: `--host` and
`--port` first (each before or after the command), then the
`ze.ssh.host` / `ze.ssh.port` pair, then the address `ze init` stored with the
login, then `127.0.0.1:2222`. A daemon `ze init` set up on another port is
reached with no flag.
<!-- source: internal/plugins/signal/main.go -- cmdSSHExec, daemonTarget, overlayFlags -->

## Health Checks

### Liveness

```bash
ze status
```

Exit 0 means the SSH port accepted a TCP connection. The check stops
before the SSH handshake. Exit 1 means the connection failed or Ze
refused the command line. Check the [service on the host](#daemon-wont-start)
before you conclude that Ze stopped. Exit 2 means Ze could not read the
stored address. Supply both `--host` and `--port` to skip the store.
<!-- source: internal/plugins/signal/main.go -- RunStatus, daemonTarget -->
<!-- source: internal/component/cli/sshclient/client.go -- ProbeDaemon -->

### Scripting

```bash
if ze status --host 127.0.0.1 --port 2222; then
    echo "SSH port reachable"
else
    echo "SSH port check failed"
fi
```

### Peer Health

```bash
ze cli -c "show bgp peer"            # peer rows with uptime and prefix counts
```

Run `ze show doctor` against the running daemon when a peer is missing routes.
If a listener failed, its row names the local address, port and bind error.
A BFD failure names the peer and says whether strict mode holds it down.
Inspect its profile and liveness with `ze show bfd`. A family absent
from negotiation needs attention on the remote peer or removal from the local
peer's configuration.

A plugin-readiness error names the missing process. A peer listed alongside
it sent End-of-RIB while that process was unavailable. Inspect the process
with `ze show system subsystem list`. A recovery-owner error concerns the source of a
withdrawn route. Commit the editor commands in that row to install the RIB
provider or grant it the source's UPDATEs.

Read-buffer and cache findings can occur together. `ze show cache` lists the
retained UPDATEs. Doctor names consumers still owing acknowledgements and the
last recently evicted UPDATE. Inspect those plugins before raising
`environment reactor forward-pool-max-bytes`. A stopped capture names its
file and the recording error. For a size limit, review the peer's `capture
maximum-size` and `capture on-limit` settings before starting a new capture.
An exhausted encoding registry requires the daemon restart printed by doctor.

## Kernel Capability Refusal

Ze refuses to start when the configuration uses a subsystem this kernel cannot
carry. The refusal prints one line on stderr and exits 1.

```
error: kernel capability: ipsec: the kernel holds no CONFIG_XFRM_USER, which vpn ipsec requires: protocol not supported
```

Every failing subsystem is named, not the first one, so one repair cycle covers
them all. `ze doctor` reports the same verdict before you start, and
`ze config validate` fails on it.

| Subsystem | Kernel feature | What to do |
|-----------|----------------|------------|
| `ipsec` | `CONFIG_XFRM_USER`, and `CONFIG_INET_ESP` to carry the packets | Run a kernel with both. Ze's appliance kernel builds them in |
| `mpls` | `CONFIG_MPLS_ROUTING` and `CONFIG_MPLS_IPTUNNEL`, or the `mpls_router` module | Load the module or run a kernel with both built in |

There is no override. A NOS that half-works on a kernel missing a required
feature is the hazard this removes, and an override is what an operator reaches
for under pressure.

Three answers are possible and only one refuses:

| `ze doctor` reports | Severity | `ze` |
|---------------------|----------|------|
| nothing | - | starts |
| `doctor-<subsystem>-unavailable` | error | refuses, exit 1 |
| `doctor-<subsystem>-unknown` | warning | starts |

The third answer means ze could not reach the probe's evidence, most often
because the process lacked a privilege. No kernel rebuild fixes that, so ze warns
and starts. Read the reason in the message: `ze show diagnostic doctor-ipsec-xfrm-unknown`
carries the rest.

A configuration that does not use the subsystem is never probed and never
reported. An empty `vpn { ipsec { } }` block installs no Security Association, so
it is not IPsec in use.

The daemon also checks the kernel before it applies a reload. If a required
feature is missing, the daemon keeps the running configuration. In the
configuration editor, `commit now` reports the refusal.
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->
<!-- source: internal/component/cli/contract/commit.go -- commitSubcommands -->

`ze config validate` answers about the host running the command. A config written
for another machine and validated on a workstation is judged against the
workstation.

<!-- source: internal/component/kernelcap/kernelcap.go -- Refuse, Evaluate -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, the kernel capability refusal -->

## Environment Variables

Ze environment variables use dot notation (`ze.log.bgp`) and are case-insensitive. All forms are equivalent: `ze.log.bgp`, `ZE_LOG_BGP`, `ze_log_bgp`.

List all registered variables:

```bash
ze env list                    # all vars with types and defaults
ze env list -v                 # include current values
ze env get ze.log              # details for one var
```

### Key Variables

| Variable | Default | Purpose |
|----------|---------|---------|
| `ze.log` | `warn` | Base log level |
| `ze.log.<subsystem>` | -- | Per-subsystem log level |
| `ze.log.destination` | -- | Early-boot syslog address (`host:port`, Unix socket path, or `local`) |
| `ze.log.source-address` | -- | Outbound source address (IP or `auto`) for a host `ze.log.destination` |
| `ze.log.syslog.facility` | `daemon` | Syslog facility of every subsystem not mapped by the next key |
| `ze.log.syslog.<subsystem>` | -- | Syslog facility of one subsystem and its children |
| `ze.log.relay` | `warn` | Plugin stderr relay threshold |
| `ze.ssh.host` | -- | Override SSH host for CLI commands |
| `ze.ssh.port` | -- | Override SSH port for CLI commands |
| `ze.ssh.handshake.timeout` | `10s` | Time allowed for SSH key exchange and authentication after TCP connects. Set `ZE_SSH_HANDSHAKE_TIMEOUT=90s` on a client connecting to a slow router. An earlier command deadline still applies. |
| `ze.ssh.known.hosts` | `~/.ssh/known_hosts` | OpenSSH trust file for remote SSH |
| `ze.config.dir` | -- | Override config directory |
| `ze.config.file` | -- | Override default config filename (`--config-file`) |
<!-- source: internal/core/slogutil/slogutil.go -- ze.log registration -->
<!-- source: internal/component/cli/sshclient/client.go -- ze.ssh.host/port -->
<!-- source: internal/component/cli/sshclient/host_keys.go -- ze.ssh.known.hosts -->
<!-- source: internal/core/paths/paths.go -- ze.config.dir, ze.config.file -->

## CLI Flags

| Flag | Purpose |
|------|---------|
| `-d`, `--debug` | Enable debug logging (sets `ze.log=debug`) |
| `ze config edit -f <file>` | Edit a loose file without opening its store; a name the store holds as a stored config is refused |
| `--plugin <name>` | Load additional plugin for YANG/native configs (repeatable). Hub/orchestrator configs reject this; use `bus { endpoint ... }` in the config instead. |
| `--pprof <addr:port>` | Start pprof HTTP server for profiling |
| `--chaos-seed <N>` | Chaos testing seed (0=off, -1=time-based) |
| `--chaos-rate <0-1>` | Chaos fault probability |
| `-V`, `--version` | Show version |
<!-- source: cmd/ze/main.go -- global flag parsing -->

## Install and remove a standalone Linux daemon

Download and check an archive as the
[nightly installation instructions](https://nightly.ze-software.net/ze/#verify-and-install)
describe, or [build one](../ubuntu-build-install/index.md#3-install-and-start-ze). Extract
it at `/`, which places the launcher and the version, then run the installer:

```bash
sudo tar -C / -xzf ze-linux-amd64.tar.gz &&
sudo /usr/local/bin/ze install
```

The installer copies no program. When the launcher or a version is missing, it
refuses before it changes the host.
<!-- source: internal/plugins/local/placement.go -- requirePlacedZe -->

The default prefix is `/usr/local`. The installer prompts for the initial
username, password, SSH address, SSH port and instance name. Keep the SSH
address on loopback. The default listener is `127.0.0.1:2222`. This bootstrap
does not configure the host's interfaces.
<!-- source: internal/plugins/local/native.go -- nativeRuntime.install, selectNativeTarget -->
<!-- source: internal/plugins/init/main.go -- runInstallInit, runInitPublishedProfile -->

On a running systemd host, installation creates and starts the service.
Connect with the account and store path the installer prints:

```bash
sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze ze cli
sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze ze doctor
```

An existing private store, credentials and compatible administrator unit are
preserved during repeat installation. Conflicting services, package ownership
markers and symlink paths refuse installation before it changes the host.
<!-- source: internal/plugins/systemd/native.go -- nativeService.Preflight, nativeService.Install, nativeService.compatibleUnit -->
<!-- source: internal/plugins/local/native.go -- nativeTarget.preflight, nativePath -->

Another prefix needs its own copy of the archive. The archive stores its files
under `usr/local/`, which `--strip-components=2` drops:

```bash
sudo mkdir -p /opt/ze &&
sudo tar -C /opt/ze --strip-components=2 -xzf ze-linux-amd64.tar.gz &&
/opt/ze/bin/ze install --dry-run --prefix /opt/ze &&
sudo /opt/ze/bin/ze install --prefix /opt/ze
```

For foreground operation from a prefix you own, without root or a service:

```bash
mkdir -p "$HOME/ze" &&
tar -C "$HOME/ze" --strip-components=2 -xzf ze-linux-amd64.tar.gz &&
"$HOME/ze/bin/ze" install --prefix "$HOME/ze" --no-service &&
"$HOME/ze/bin/ze" start
```
<!-- source: internal/plugins/local/placement.go -- placementFix -->

Without a running systemd manager, the installer also prints the foreground
start command. A foreground daemon must be stopped before replacement or
removal. `--no-service` does not bypass the store ownership lock.
<!-- source: internal/plugins/local/native.go -- nativeRuntime.install, nativeRuntime.selectedService, nativeRuntime.uninstallAll -->
<!-- source: internal/plugins/systemd/native.go -- nativeService.Available -->

A service installation needs a root-owned executable path. Existing ancestors
and the executable must not permit group or other write access. Use a
protected prefix such as `/opt/ze`, or select `--no-service` for a user-owned
prefix. Installation refuses conflicting runtime units, masks, indirect
configuration sources and unsupported service execution overrides before
changing files or service state.
<!-- source: internal/plugins/systemd/native_trust.go -- nativeService.trustedExecutable -->
<!-- source: internal/plugins/systemd/native.go -- nativeService.Preflight, nativeService.compatibleUnit -->
<!-- source: internal/plugins/systemd/native_unit.go -- nativeService.effectiveUnit, validateNativePolicy -->

To remove a standalone installation completely, stop the service first and run:

```bash
sudo systemctl stop ze.service
sudo ze uninstall all
```

Removal asks for confirmation, removes the selected service, every installed
version directory, and the launcher. It retains `/etc/ze` and the service
account. Use `ze uninstall version <release>` to remove a single installed
release instead. For another prefix, run that prefix's own launcher: it removes
the prefix it stands in, and refuses any other. When `ze.service` starts the Ze
of another prefix, add `--no-service`: the service stays with its installation,
and the refusal without that option prints the command.
`--yes` confirms removal in scripts.

The launcher deletes the files only when the installed Ze reports that it
completed the removal. After `--dry-run` or `--help` it deletes nothing and says
so.

The launcher and the installed version can differ in age. A newer version refuses
complete removal under an older launcher, and gives the command that replaces the
launcher.
An older version under a newer launcher may remove only its service. The launcher
then keeps the files and says so. Check with `systemctl status ze.service` that
the service is gone, then run `sudo ze uninstall version <release>` for each
release that `ze show version list` prints. Delete the launcher file last, for
example `/usr/local/bin/ze`.

Removal refuses while a `ze.service` file on this host still starts this
installation and Ze would leave that file behind, because the service would then
fail at every boot. This happens with `--no-service`: run the command without it.
It also happens where no systemd runs, as in a chroot. Remove the unit there
first, then run the removal again:

```bash
sudo systemctl disable ze.service
sudo rm -f /etc/systemd/system/ze.service
```

If a file that is not part of Ze is in `/usr/local/lib/ze`, the removal keeps
that directory and names the file.
<!-- source: internal/plugins/local/native.go -- nativeRuntime.uninstallAll, removalPrefix, requireReportingLauncher -->
<!-- source: internal/core/installlayout/launcher.sh -- handle_uninstall_all -->
<!-- source: internal/plugins/systemd/cmd_uninstall.go -- serviceRuntime.cmdUninstall -->

A running service or a foreground process that still owns the selected store
refuses removal before changing files or unit state.
<!-- source: internal/plugins/local/native.go -- nativeRuntime.uninstallAll -->
<!-- source: internal/plugins/systemd/native.go -- nativeService.Stop, nativeStoppedService.Restore -->

Explicit purge also removes the selected config directory, including its
backups. Copy required backups elsewhere first. The service account remains.

```bash
sudo systemctl stop ze.service
sudo /opt/ze/bin/ze uninstall all --purge
```
<!-- source: internal/plugins/local/native.go -- nativeRuntime.uninstallAll -->

### Upgrade and recover a standalone installation

Take a live store backup before upgrading. A version with another number stays
installed, so it needs no copy. A build with the same number replaces the
installed one:

```bash
sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze \
  ze cli -c "request data backup path /etc/ze/pre-upgrade.zefs"
```

Choose a new backup filename when that file already exists. The backup
command runs on the daemon and preserves the complete store in a private blob.
<!-- source: internal/component/config/storage/cli/data_rpc.go -- handleDataBackup -->

Extract the new archive beside the installed version and restart the service.
Then verify the running version and diagnostic results:

```bash
sudo tar -C / -xzf ze-linux-amd64.tar.gz &&
sudo systemctl restart ze.service
sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze \
  ze cli -c "show version"
sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze ze doctor
```

Versions with other numbers stay under `/usr/local/lib/ze/`, and the launcher
runs the newest. For a signed release, `sudo ze install release <tarball>` checks the
signature and extracts the archive into the prefix of that launcher in one step.
It checks and extracts a private copy of the archive, which it deletes afterwards,
so the disk needs room for that copy and for the new version. After placing the
new release, the launcher prints the command to validate your configuration
with that release before restarting: `ZE_VERSION=<release> ze config validate
--local <config-file>`. Automatic and manual self-update run that same
`--local` check before publishing a staged release; if refused, the staging
directory is removed, the old release keeps running, and
`doctor-update-config-incompatible` is raised in `ze show doctor`.
<!-- source: internal/core/installlayout/launcher.sh -- handle_install_release -->
<!-- source: internal/component/config/system/selfupdate_archive.go -- defaultValidateStagedConfig -->
An interrupted run leaves the versions with other numbers as they were. When it
was replacing a version of the same number, that version can stay hidden. The
next `ze` command run by an account that can write to `/usr/local/lib/ze` puts it
back, once the interrupted run has ended. Until then `ze` starts the newest
version that is not hidden. If the hidden one is newer, it also prints a warning
with the command that puts it back. When no other version is installed, or
`ZE_VERSION` names the hidden one, `ze` starts nothing and prints that command.

An archive older than an installed version adds its version and keeps the launcher
that is there. Once a version is installed, `sudo ze install release` refuses a
nightly, which has no signature. An empty prefix has no Ze that could check one,
so it installs the nightly with a warning.

When `ze install release` replaces the version that the service runs with a build
of the same number, `ze show version list` prints `unknown` for the daemon, and
`ze uninstall version` refuses every version, until you restart the service.
Verify routes after the restart.
<!-- source: internal/plugins/local/native.go -- nativeRuntime.install -->
<!-- source: internal/plugins/local/versions.go -- RunUninstallVersion -->
<!-- source: internal/plugins/systemd/native.go -- nativeService.Stop, nativeService.Install -->
<!-- source: internal/plugins/local/native_replace.go -- nativeRuntime.recoverInstall -->

To return to the previous version with the current configuration, remove the new
one. `ze show version list` prints the installed versions. This example removes
`26.51.20`:

```bash
sudo systemctl stop ze.service
sudo ze uninstall version 26.51.20
sudo systemctl start ze.service
```
<!-- source: internal/plugins/local/versions.go -- RunUninstallVersion -->

If configuration restoration is also required, restore the saved store as its
owner while the service is stopped, after the new version is removed:

```bash
sudo systemctl stop ze.service
sudo ze uninstall version 26.51.20
sudo -u ze env ZE_CONFIG_DIR=/etc/ze ze data restore /etc/ze/pre-upgrade.zefs full
sudo systemctl start ze.service
```

Full restoration retains the replaced tree as a recovery directory. Verify
the restored version, login and routes after startup. Package-managed
installations use their package manager for upgrade and removal.
<!-- source: internal/component/config/storage/cli/cmd_restore.go -- cmdRestoreFull -->
<!-- source: internal/plugins/local/native.go -- nativeTarget.preflight -->

## systemd

Use `ze install systemd` on standard Linux hosts:

```bash
sudo ze init
sudo ze install systemd --start
```

This writes `/etc/systemd/system/ze.service`, creates the `ze` user/group if
missing, and transfers the complete store tree and its ownership lock to that
account before enabling or starting the service. A running store owner refuses
the transfer. Root performs the system changes; after transfer, storage
maintenance runs as `ze`.

Inspect the generated unit without writing anything:

```bash
ze install systemd --dry-run --config /etc/ze
```

Run doctor after installation to verify the service account and binary path:

```bash
sudo -u ze env ZE_CONFIG_DIR=/etc/ze ze doctor
```

When `/etc/systemd/system/ze.service` exists, doctor checks that the unit's
`ExecStart` binary exists and is executable, and that the configured `User` and
`Group` exist on the host.

The systemd unit creates `/run/ze` for the service account. To use the
credentials in the service's store, run the CLI as `ze` with the same
configuration and runtime directories. The CLI connects to the daemon over SSH.

```bash
sudo -u ze env ZE_CONFIG_DIR=/etc/ze XDG_RUNTIME_DIR=/run/ze ze cli
```
<!-- source: internal/plugins/systemd/unit.go -- BuildUnitFile -->
<!-- source: internal/component/cli/sshclient/client.go -- readCredentials -->
<!-- source: internal/component/cli/client/main.go -- runInteractiveCLI, runLocalInteractiveSession -->

Other users can supply `--user`, `ze.ssh.password`, and an explicit remote
address instead of reading the service account's credentials. Offline
maintenance first stops `ze.service` as root, then runs the storage command
with `sudo -u ze`; restarting the service is a root system operation.

Remove only the service unit:

```bash
sudo ze uninstall systemd
```

Generated unit shape:

```ini
[Unit]
Description=Ze Network OS
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=ze
Group=ze
ExecStart=/bin/sh -c 'trap "" HUP; exec /usr/local/bin/ze start'
ExecReload=/bin/sh -c 'kill -HUP $MAINPID'
Restart=on-failure
RestartSec=5
TimeoutStopSec=90
KillMode=mixed
LimitNOFILE=65536
LimitCORE=infinity
LimitMEMLOCK=infinity
WorkingDirectory=/etc/ze
Environment=ZE_CONFIG_DIR=/etc/ze
Environment=XDG_RUNTIME_DIR=/run/ze
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_BPF
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_NET_BIND_SERVICE CAP_BPF
# Host tuning may need CAP_SYS_NICE. Future support for network namespaces may need CAP_SYS_ADMIN.
# Add those capabilities only when the configured feature requires them.
NoNewPrivileges=true
ProtectSystem=true
ProtectHome=true
RuntimeDirectory=ze

[Install]
WantedBy=multi-user.target
```
<!-- source: internal/plugins/systemd/cmd_install.go -- cmdInstall -->
<!-- source: internal/plugins/systemd/unit.go -- BuildUnitFile -->

`CAP_BPF` is granted for the eBPF programs of the IPsec ESP form fast path,
the IPsec application override guard and traffic-usage, which the kernel
refuses to load without it.
<!-- source: internal/plugins/systemd/unit.go -- capabilities -->

## Troubleshooting

### Peer Won't Connect

For the two-peer lab, use the [checks on r1 for r2](../production-diagnostics/index.md#1-bgp-session-wont-establish).
The example below assumes a peer at `10.0.0.2` on TCP port 179.
<!-- source: examples/quickstart/r1.conf -- r2 connection -->

```
Symptom: peer stays in Connect/Active state
```

1. **Check connectivity:** Can you reach the peer IP on port 179?
   ```bash
   nc -zv 10.0.0.2 179
   ```

2. **Check config:** Validate before debugging network issues
   ```bash
   ze config validate config.conf
   ```

3. **Enable debug logging and watch live state transitions:**
   ```bash
   ze cli -c "request log level bgp.peer debug"
   ```
   Then run the live event stream or BGP dashboard inside an interactive `ze cli` session:
   ```
   monitor event | limit event state
   monitor bgp
   ```
   <!-- source: internal/component/plugin/server/event_monitor.go -- StreamEventMonitor, ParseMonitorLimits -->

4. **Common causes:**
   - Firewall blocking TCP 179
   - Peer not configured for your address
   - AS number mismatch. Check both AS numbers in the peer's session, for example
     `session { asn { local 64500; remote 64501; } }`.
     <!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- session asn -->
   - Hold time rejected (must be 0 or >= 3)

### Peer Drops After OPEN

```
Symptom: session establishes briefly then NOTIFICATION received
```

1. **Look for the `notification received` line in ze's log first.** Every
   NOTIFICATION a peer sends leaves one WARN line, visible at the default log
   level with no `ze.log` override, including a peer that refuses Ze's OPEN
   before the session ever comes up. It names the peer, the FSM state the
   NOTIFICATION arrived in (`OPENSENT` or `OPENCONFIRM` when the OPEN was
   refused), the NOTIFICATION code (`notify-code`) and subcode as names and
   numbers, the line's doctor code (`code`, which `ze show diagnostic
   doctor-bgp-notification-received` explains), and the peer's shutdown
   message when it sent one:

   ```
   level=WARN msg="notification received" subsystem=bgp.session peer=192.0.2.1 state=OPENCONFIRM notify-code="OPEN Message Error" notify-code-number=2 code=doctor-bgp-notification-received subcode=Unspecific subcode-number=0
   ```
   <!-- source: internal/component/bgp/reactor/session_handlers.go -- logNotificationReceived -->

2. Read the code and subcode against this table (the same values appear in monitor output):

   | Code | Subcode | Meaning |
   |------|---------|---------|
   | 2 | 2 | Bad Peer AS -- AS number mismatch |
   | 2 | 3 | Bad BGP Identifier -- a zero router-id, the receiver's own router-id from an internal peer, or a router-id another peer of the AS uses when `allow-shared-router-id` is `false` |
   | 2 | 6 | Unacceptable Hold Time |
   | 2 | 11 | Role Mismatch (RFC 9234) |
   | 6 | 2 | Administrative Shutdown |
   | 6 | 5 | Connection Rejected |

3. **Role mismatch:** If using `role { import customer; strict true; }`, both peers must advertise compatible roles.

4. **Capability issues:** Enable debug to see negotiated vs offered capabilities:
   ```bash
   ze cli -c "request log level bgp debug"
   ```

### Daemon Won't Start

Find the first startup error. If you started Ze in a terminal, read its
output or the log you redirected it to. For the [systemd service](#systemd),
run these commands in a shell on the host.

```bash
systemctl status ze.service --no-pager
journalctl -u ze.service -b -n 100 --no-pager
```
<!-- source: internal/core/privilege/membership.go -- ServiceUnit -->

- **Active but unreachable.** [Check SSH access](../production-diagnostics/index.md#15-cli-ssh-unresponsive).
- **Configuration error.** If you started Ze with a file, run
  `ze config validate config.conf` with that file's path (run it before
  restarting after an upgrade). If an earlier configuration version has run on
  this router and still validates, Ze starts that earlier configuration instead
  of exiting 1 and reports `doctor-config-rescue` on the terminal, in the log,
  in `ze show doctor`, and at each SSH login. Commits stay refused until a
  corrected configuration is accepted:
  - For an explicit file: correct the file and run `ze signal reload`.
  - For a stored configuration: inspect the refused text with
    `ze config cat file/active/<name>` (note: `ze config cat` and
    `show config cat` include secrets in plain text), correct a copy, and run
    `ze config import --name <name> <file>`. When the earlier version runs
    whole, the startup notice also prints the `ze config rollback <rev> <name>`
    command that keeps it; when a block or data-plane feature was left out,
    correct and import that version or stop Ze for an offline rollback.
  For a stored configuration, run [`ze doctor`](../system-readiness/index.md) as the service
  account with the same configuration directory.
- **Blocked self-update (`doctor-update-config-incompatible`).** The staged
  release refused the active configuration before publishing or restarting, so
  the running release stayed up. Inspect `ze show doctor` and
  `show system update history` (`failed-config-incompatible`), fix the reported
  line (or run `ze config migrate`), and retry `update system firmware apply`.
  Before restarting after a manual `ze install release`, run
  `ZE_VERSION=<release> ze config validate --local <config-file>` so the new
  release validates with its own schema rather than asking the running daemon
  over SSH.
- **Address in use.** Run `ss -ltnp` on Linux. Compare the listening
  addresses and ports with the BGP or SSH endpoint in the error.
- **Missing credentials.** Check the account and configuration directory
  first. Follow [Setup](#setup) only for a new installation.
<!-- source: internal/component/config/cli/cmd_validate.go -- cmdValidate -->
<!-- source: internal/component/doctor/local_route.go -- answerLocalWith -->
<!-- source: internal/plugins/init/main.go -- runInit -->

If Ze started and then exited, [check the exit status and kernel log](../production-diagnostics/index.md#9-process-killed-oom-signal).

### Plugin Not Working

1. **Check plugin is loaded:**
   ```bash
   ze show plugin list               # list compiled-in plugins
   ```

2. **Check bus delivery for the peer:** Run `ze cli -c "show event delivery"` and confirm no `bus { send { ... } receive { ... } }` override excludes the endpoint or peer

3. **Check plugin logs:** Set `ZE_LOG_RELAY=debug` and `ZE_LOG_PLUGIN_RELAY=debug` to see plugin stderr output

4. **Plugin not reaching Ready state:** Enable `ZE_LOG_PLUGIN=debug` and look for startup stage failures
<!-- source: internal/component/plugin/server/server.go -- plugin stage timeout; internal/component/plugin/registry/registry.go -- plugin registration -->

### No Routes in RIB

1. **Check RIB plugin is loaded and bound:**
   ```bash
   ze cli -c "show rib bgp | status"
   ```

2. **Check peer is sending updates** inside an interactive `ze cli` session (or open `monitor bgp`):
   ```
   monitor event | limit peer transit-a | limit event update | limit direction received
   ```
   <!-- source: internal/component/plugin/server/event_monitor.go -- StreamEventMonitor, ParseMonitorLimits -->

3. **Check RPKI validation:** If bgp-rpki is loaded, routes may be pending validation. Check:
   ```bash
   ze cli -c "show bgp rpki | status"
   ```

### Crash Capture

When a panic escapes recovery, the Go runtime writes its fatal output to
stderr and, when the crash directory is available, a pending file. Ze recovers
the file on its next start and makes it available under `show crashes`.
When Ze handles the panic itself, its report includes up to 64 recent log
entries, and it sends a summary to syslog if a destination is configured.
A report names the options that Ze was started with, without their values, because a
value can be a secret. `<hidden>` stands for a word that can be one. When an option
before the command is written without `=`, the command is hidden too.
<!-- source: internal/core/crashlog/crashout.go -- armCrashOutput, harvestPendingCrashes -->
<!-- source: internal/core/crashlog/crashlog.go -- HandlePanic, buildCrashReport, appendCommand -->

**Configuration (environment variables):**

| Variable | Default | Description |
|----------|---------|-------------|
| `ze.crash.dir` | autodetect | Override crash file directory |
| `ze.crash.keep` | `5` | Number of crash files to retain (1-100) |

Crash dir autodetection probes in order: `/perm/ze/crash/` (gokrazy),
`<config-dir>/crash/`, `/var/lib/ze/crash/`, `/tmp/ze-crash/`. The resolved
path is printed at startup.

Syslog forwarding uses `ze.log.destination` and `ze.log.source-address`
(no separate config). A host destination requires a usable source address;
otherwise crashlog opens no socket and warns once on real stderr. Crash
summaries use the `daemon` facility and `crit` severity.

**CLI (online, daemon running):**

```
show crashes           # list crash files with timestamps
show crashes | latest    # display most recent crash report
```

**From a shell on the Ze host**, use the service account and the same
crash directory as the daemon. If the daemon is down, Ze can read local
records. Quote the pipe so the shell passes it to Ze.

```bash
ze show crashes
ze show crashes '|' json
ze show crashes '|' latest
```
<!-- source: internal/plugins/crashes/register.go -- offlineShowCrashes -->
<!-- source: internal/plugins/crashes/selection.go -- CrashSelection -->
<!-- source: internal/core/crashlog/crashlog.go -- Init -->

### Collecting Debug Information

Record the time, the symptom and the last change. Keep the output private
and use the [short report checklist](../production-diagnostics/index.md#get-help)
to select and sanitize the lines you share.

**If Ze answers**, run these commands from a host shell with CLI access.
They leave Ze running.

```bash
ze version
ze cli -c "show system diagnostics"
```
<!-- source: cmd/ze/ze_core_dispatch.go -- dispatchVersionRoot -->
<!-- source: internal/component/cli/client/main.go -- runBGP -->
<!-- source: internal/component/cmd/show/diagnostics.go -- handleShowSystemDiagnostics -->

For a full bundle, run `ze request support archive`. Its `dns` collector
records Ze's own active DNS servers and their origins (matching
`show system dns`) and never reads or copies the host's `/etc/resolv.conf`.
<!-- source: internal/component/support/support.go -- collectDNS, collectDNSFromResolvers -->

For BGP problems, add `ze cli -c "show bgp peer"`. If you need goroutine
stacks from a running daemon, use
`ze cli -c "show system goroutines | limit mode full"`. Keep the dump private.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/component/cmd/show/goroutines.go -- handleShowSystemGoroutines, goroutinesFull -->

**If Ze does not answer**, check [SSH access](../production-diagnostics/index.md#15-cli-ssh-unresponsive)
and the [startup log](#daemon-wont-start). If the process exited, collect
[host logs and crash records](../production-diagnostics/index.md#9-process-killed-oom-signal).


## Related features

### Crash Capture

- [Jump to Crash Capture](https://ze-software.net/release/master/guides/operations/#crash-capture)
- [Crash Capture overview and evidence](https://ze-software.net/release/master/features/#feature-crash-capture)
- [List crashes](https://ze-software.net/release/master/guides/command-reference/#show-crashes)
- [Collect a support archive](https://ze-software.net/release/master/guides/production-diagnostics/#support-archive)
- [Review logs](https://ze-software.net/release/master/guides/logging/)


### Backup and Restore

- [Jump to Backup and Restore](https://ze-software.net/release/master/guides/operations/#offline-data-access)
- [Backup and Restore overview and evidence](https://ze-software.net/release/master/features/#feature-restore)
- [Archive changes](https://ze-software.net/release/master/guides/config-archive/)
- [Plan a recovery](https://ze-software.net/release/master/guides/lifecycle/)
- [Persistent storage](https://ze-software.net/release/master/guides/appliance/#persistent-storage)


### Shutdown Drain

- [Jump to Shutdown Drain](https://ze-software.net/release/master/guides/operations/#draining-before-stop)
- [Shutdown Drain overview and evidence](https://ze-software.net/release/master/features/#feature-drain)
- [BGP shutdown](https://ze-software.net/release/master/guides/configuration-model/#stop-drain-bgp-drain-on-shutdown)
- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health)


### Configuration Rescue

- [Jump to Configuration Rescue](https://ze-software.net/release/master/guides/operations/#daemon-wont-start)
- [Configuration Rescue overview and evidence](https://ze-software.net/release/master/features/#feature-config-rescue)
- [Roll back a change](https://ze-software.net/release/master/guides/config-editor/#rollback)
- [Reload configuration](https://ze-software.net/release/master/guides/config-reload/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
