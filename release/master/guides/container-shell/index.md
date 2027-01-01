# Container Shell Sessions

This guide covers opening interactive shells, running piped commands, and
executing bounded one-shot programs inside running OCI containers managed by
Ze. For container configuration, image fetching, networking, logs, and state,
see [Containers](../containers/index.md).

Container shell support is built into the `container` plugin under the
`ze_container` build tag (included in the default daemon and appliance builds).
It runs on Linux only; non-Linux builds refuse shell launches with an operator
error naming Linux as required.

<!-- source: internal/plugins/container/shell.go -- shellCommandDecl, handleShellOpen, checkShellPreconditions -->
<!-- source: internal/plugins/container/shell_other.go -- otherShellLauncher.start -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- container shell, container session -->

## Overview of Surfaces

All surfaces invoke the same operational command:
`request container shell name <container>`. The `command` leaf is optional on
live surfaces and defaults to `/bin/sh`. When `command` is supplied, Ze splits
it with its quoted-word grammar (`command.ScanInvocation`) without invoking a
host shell, so unquoted `|` is passed as a literal argument to the program
inside the container.

| Surface | Mode | Terminal (PTY) | Streams | Defaults / Limits |
|---------|------|----------------|---------|-------------------|
| SSH exec with PTY (`ssh -t ... request container shell name <name>`) | Live session | Yes (`TERM`, cols, rows, window resize) | Combined `pty` stream | `idle-timeout` / `absolute-timeout` / `session-limit` |
| `ze cli` interactive session | Live session | When stdin/stdout is a terminal | `pty` or separated `stdout`/`stderr` | Same |
| gRPC `ZeService.Session` | Live bidirectional stream | Optional `SessionTerminal` | `pty`, or separated `stdout` and `stderr` | Same |
| SSH exec without PTY (`ssh ... request container shell name <name> [command "..."]`) | Live piped session | No | Separated `stdin`, `stdout`, `stderr`; exit status returned | Same |
| REST (`POST /api/v1/execute`) | Bounded one-shot | No | JSON kebab-case record | `timeout` `1..600` s (default `30` s), `1 MiB` per output stream |
| MCP | Bounded one-shot | No | JSON kebab-case record | Same |
| Web console / terminal | Bounded one-shot | No | JSON kebab-case record | Same |
| gRPC `ZeService.Execute` | Bounded one-shot | No | JSON kebab-case record | Same |

<!-- source: internal/plugins/container/shell.go -- splitShellCommand, handleShellOpen -->
<!-- source: internal/component/ssh/interactive.go -- runInteractiveExec, InteractiveStream -->
<!-- source: internal/component/api/grpc/server.go -- zeServiceImpl.Session -->
<!-- source: api/proto/ze.proto -- rpc Session, rpc Execute, SessionClientMessage, SessionServerMessage -->
<!-- source: internal/component/plugin/dispatch/interactive.go -- InteractiveBoundedTimeoutMinSec, InteractiveBoundedTimeoutMaxSec, InteractiveBoundedTimeoutDefaultSec, InteractiveBoundedStreamLimitBytes -->

## Live Interactive Shell Sessions

### SSH exec with a terminal

Request a PTY from SSH to launch an interactive shell (defaulting to `/bin/sh`
when `command` is omitted):

```sh
ssh -t router request container shell name web
```

Ze forwards raw terminal bytes, window resize events (`cols` and `rows`
validated to `1..1000`), signals (`HUP`, `INT`, `QUIT`, `TERM`, `KILL`, `USR1`,
`USR2`, `WINCH`, `STOP`, `CONT`), and exit status or signal exit code
(`128 + signal`). If the client omits `TERM`, Ze defaults it to
`xterm-256color`.

<!-- source: internal/plugins/container/shell.go -- shellDefaultProgram, shellTermDefault, handleShellOpen -->
<!-- source: internal/plugins/container/shell_terminal_linux.go -- resizeTerminal, terminalDimensionMin, terminalDimensionMax -->
<!-- source: internal/plugins/container/shell_linux.go -- mapShellSignal, signalNameOf -->
<!-- source: internal/component/ssh/interactive.go -- runInteractiveExec, interactiveExitCode, interactiveSignalNumber -->

### `ze cli`

Run `request container shell name <container>` inside `ze cli` to open a live
session bound to the operator's terminal and identity.

### gRPC `ZeService.Session`

`ZeService.Session` is a bidirectional streaming RPC carrying live interactive
sessions. The client MUST send `SessionClientMessage.open` first, carrying
`command`, optional `params`, and optional `terminal` (`term`, `cols`, `rows`).
The server sends `SessionServerMessage.opened` first (with `session-id`,
`idle-timeout-seconds`, and `absolute-timeout-seconds`), followed by zero or
more `output` frames (`stream` set to `"pty"`, `"stdout"`, or `"stderr"`), and
finally one `exit` frame (`exit-status` or `signal`, `reason`, and optional
`error`). Client frames after `open` may send `input` (`data` and/or `eof`),
`resize`, `signal`, or `close`.

<!-- source: api/proto/ze.proto -- SessionClientMessage, SessionOpenRequest, SessionServerMessage, SessionOpened, SessionOutput, SessionExit -->
<!-- source: internal/component/api/grpc/server.go -- zeServiceImpl.Session, handleSessionClientMessage -->

## Piped Non-Terminal SSH Exec Sessions

Without a PTY, SSH exec opens a live piped session. `command` is optional
(defaulting to `/bin/sh` when omitted):

```sh
echo "id" | ssh router request container shell name web
ssh router 'request container shell name web command "/bin/echo hello"'
```

Ze keeps `stdin`, `stdout`, and `stderr` separated over dedicated OS pipes,
delivers EOF on `stdin` cleanly without closing output streams, drains both
`stdout` and `stderr` pipes to EOF before returning so trailing bytes are not
lost, and returns the child's exit status (or `128 + signal` when ended by a
signal).

A piped command line containing an unquoted pipe separator (`|`) falls through
to one-shot bounded dispatch so Ze's pipe operators can format the returned
bounded record.

<!-- source: internal/plugins/container/shell_linux.go -- linuxShellLauncher.startPiped, linuxShellProcess.closeInput, linuxShellProcess.wait -->
<!-- source: internal/component/ssh/interactive.go -- hasExecPipeChain, relayInteractiveStdin -->

## Bounded One-Shot Runs

One-shot surfaces — REST (`POST /api/v1/execute`), MCP, the web console /
terminal, and gRPC `ZeService.Execute` — cannot hold an interactive terminal.
Instead, Ze derives a bounded non-terminal run using the optional `command`,
`input` (up to 65,536 bytes delivered to stdin before closing it), and
`timeout` (`1..600` seconds, default `30` seconds) leaves.

```sh
curl -X POST http://localhost:8081/api/v1/execute \
  -H "Authorization: Bearer alice:password123" \
  -H "Content-Type: application/json" \
  -d '{"command":"request container shell name web command \"/bin/sh -c id\"","params":{}}'
```

Every one-shot surface returns the same kebab-case JSON record
(`InteractiveBoundedResult`):

| Field | Type | Meaning |
|-------|------|---------|
| `exit-status` | integer (omitted when ended by signal) | Process exit status |
| `signal` | string (omitted on normal exit) | Signal name that ended the process |
| `stdout` | string | Captured standard output (capped at `1 MiB`) |
| `stderr` | string | Captured standard error (capped at `1 MiB`) |
| `truncated` | boolean | `true` if `stdout` or `stderr` exceeded `1 MiB` |
| `timed-out` | boolean | `true` if `timeout` elapsed before the process exited |
| `duration` | string | Elapsed wall-clock duration |

A bare invocation without `command` and without `input` is refused on web,
REST, and MCP with an operator error explaining that one-shot surfaces cannot
carry a live terminal, naming `command` and pointing at the live terminal
surfaces (SSH, `ze cli`, and gRPC `Session`).

<!-- source: internal/component/plugin/dispatch/interactive_bounded.go -- InteractiveBoundedResult, ParseBoundedTimeout, dispatchInteractiveBounded -->
<!-- source: internal/component/plugin/dispatch/interactive.go -- InteractiveBoundedStreamLimitBytes, InteractiveBoundedTimeoutDefaultSec -->
<!-- source: internal/plugins/container/shell.go -- isOneShotShellSurface, handleShellOpen -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- leaf command, leaf input, leaf timeout -->

## Managing Open Sessions

List all open shell sessions across containers, sorted by ascending session ID:

```
ze show container session list
```

Each row in `sessions` carries `id` (`1..4294967295`), `container`, `user`,
`surface`, `remote-address`, `started-at`, and `idle-seconds`.

Force-close a single open session without affecting other sessions or the
container itself:

```
ze delete container session id <id>
```

Closing a session sends `operator-closed` as its end reason and waits briefly
for the session waiter to remove the row so an immediate
`show container session list` reflects the close. An unknown or out-of-range ID
is refused with `ze show container session list` as its fix.

<!-- source: internal/plugins/container/shell_sessions.go -- shellSessionRecord, shellSessionTable.list, shellSessionTable.closeByID, answerSessionList, answerDeleteSession -->
<!-- source: internal/plugins/container/yang/ze-container-cmd.yang -- show container session list, delete container session id -->

## Configuration (`container shell`)

Configure session timeouts and concurrency caps under `container shell`.
Changing these values does not restart running containers or end existing
sessions; new sessions pick up the updated limits.

```ze
set container shell idle-timeout 900
set container shell absolute-timeout 28800
set container shell session-limit 4
```

Review the changes, then run `commit now` in the editor.

| Leaf | Type and range | Default | Meaning |
|------|----------------|---------|---------|
| `idle-timeout` | `uint32` `30..86400` seconds | `900` | Ends a session after this long with no input and no output. Must not exceed `absolute-timeout` |
| `absolute-timeout` | `uint32` `60..86400` seconds | `28800` | Ends a session after this total duration regardless of activity. Must be `>= idle-timeout` |
| `session-limit` | `uint8` `1..16` | `4` | Maximum concurrent open sessions per container |

In addition to the per-container `session-limit`, the daemon enforces a fixed
global cap of `16` open shell sessions across all containers
(`shellDaemonSessionCap`).

<!-- source: internal/plugins/container/yang/ze-container-conf.yang -- container shell, leaf idle-timeout, leaf absolute-timeout, leaf session-limit -->
<!-- source: internal/plugins/container/config.go -- shellIdleTimeoutSecondsDefault, shellAbsoluteTimeoutSecondsDefault, shellSessionLimitDefault, shellDaemonSessionCap -->
<!-- source: internal/plugins/container/shell_sessions.go -- shellSessionTable.admit -->

## Server-Initiated Close Notices

When Ze ends a live interactive SSH session rather than the container process
exiting on its own, SSH writes one plain-text notice line to `stderr`:

| Reason | Notice written to `stderr` |
|--------|----------------------------|
| `idle-timeout` | `session closed: idle timeout reached (configure container shell idle-timeout)` |
| `absolute-timeout` | `session closed: absolute timeout reached (configure container shell absolute-timeout)` |
| `operator-closed` | `session closed by operator` |
| `container-stopped` | `session closed: container stopped` |
| `daemon-stopping` | `session closed: daemon stopping` |
| `plugin-stopped` | `session closed: plugin stopped` |

During daemon shutdown, the container plugin drains all open shell sessions in
parallel with reason `daemon-stopping` within a `2`-second grace period before
stopping containers.

<!-- source: internal/component/ssh/interactive.go -- interactiveEndNotice -->
<!-- source: internal/plugins/container/shell.go -- shellDrainGrace -->
<!-- source: internal/plugins/container/shell_sessions.go -- shellSessionTable.drainAll, drainOneSession -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.drain -->

## Security Model (Entry Design A1)

Ze runs with cgo disabled and therefore has no C `nsenter` stage. Under entry
design A1, Ze starts a second `ze` process that joins the container's
non-mount namespaces on a disposable locked OS thread (never `m0`, returning
without unlocking so Go terminates the tainted thread) and then enters the
container's mount namespace inside the child before calling
`libcontainer.Init`:

- **Sealed runtime binary:** The entering process executes from a sealed copy
  of `ze` rather than the on-disk binary path, preventing a container from
  writing back to the host executable.
- **Close-on-exec sweep:** Namespace, cgroup, console, and control-message
  descriptors are opened with `O_CLOEXEC` / `MSG_CMSG_CLOEXEC`, and the patched
  runtime passes only the intended mount-namespace descriptor (`_ZE_CONTAINER_MNTNS_FD`)
  while `libcontainer/utils.CloseExecFrom` marks higher descriptors
  close-on-exec so daemon descriptors never leak into the container.
- **Non-dumpable child and `fs_struct` isolation:** Before joining the mount
  namespace, `prepareSecondProcessInit` disables dumpability (`PR_SET_DUMPABLE`,
  `0`) and unshares `CLONE_FS` on its locked main thread.
- **`/dev/pts` mountinfo verification:** When a terminal is requested,
  `verifyContainerPTS` reads `/proc/<initPid>/mountinfo` and confirms the last
  mount at `/dev/pts` has filesystem type `devpts` (so a `tmpfs` shadowing
  `/dev/pts` is refused) and that `/dev/pts` is a directory.
- **Verified PTY master handoff:** `receiveConsoleMaster` receives exactly one
  descriptor over a mode-`0700` Unix console socket with `MSG_CMSG_CLOEXEC`
  (rejecting truncated control messages or multiple descriptors) and
  `verifyTerminalMaster` checks `S_IFCHR`, `TCGETS`, and `TIOCGPTN` so a slave,
  FIFO, regular file, symlink, or socket is closed immediately, the entering
  process is killed, and the refusal names `doctor-container-terminal-refused`.
- **`CAP_SYS_PTRACE` and `all` refusal:** Because a trace-capable container
  could attach to an entering process under A1 before privileges are dropped,
  `traceCapableGrant` refuses shells into any container granting
  `CAP_SYS_PTRACE` or `all` (`CAP_ALL`).
- **Audit without keystrokes:** Ze writes `session-start` (before the first
  output byte) and `session-end` audit records carrying session ID, command,
  actor, remote address, outcome, end reason, exit status or signal, duration,
  and input/output byte counts. Terminal keystrokes and stream contents are
  never written to the audit log.

<!-- source: internal/plugins/container/shell_join_linux.go -- startSecondProcess, startSecondProcessLocked, prepareSecondProcessInit -->
<!-- source: internal/plugins/container/shell_linux.go -- verifyContainerPTS, hasDevptsMountAt -->
<!-- source: internal/plugins/container/shell_terminal_linux.go -- listenConsoleSocket, receiveConsoleMaster, verifyTerminalMaster -->
<!-- source: internal/plugins/container/shell.go -- traceCapableGrant, refuseTraceCapableContainer -->
<!-- source: internal/component/plugin/dispatch/interactive.go -- recordSessionAudit, formatSessionStartDetail, formatSessionEndDetail -->
<!-- source: internal/le/vendorpatch/patches/runc-03-refuse-setns.patch -- newSetnsProcess -->
<!-- source: internal/le/vendorpatch/patches/runc-07-second-process-start.patch -- RegisterSecondProcessStarter -->
<!-- source: vendor/github.com/opencontainers/runc/libcontainer/utils/utils_unix.go -- CloseExecFrom -->

## Troubleshooting

| Symptom / Refusal | Cause | Fix |
|-------------------|-------|-----|
| `program /bin/sh was not found or is not executable in the image` | The container image lacks `/bin/sh` (common in minimal/scratch images) or the requested `command` is absent or not executable | Pass an explicit executable present in the image with `ze request container shell name <name> command PROGRAM` |
| `has no /dev/pts mount configured` or `has no devpts mount at /dev/pts` | No `devpts` mount exists at `/dev/pts` (or another mount shadows it) when a PTY was requested | Omit the PTY and run `ze request container shell name <name> command PROGRAM` |
| `container <name> is not running (state: ...)` | The container is `stopped`, `restarting`, or `failed` | `ze request container restart name <name>` |
| `container <name> is disabled in the configuration` | `enabled` is `false` | `set container instance <name> enabled true` |
| `container <name> is waiting for its image <ref>` | Image is absent from the store | `ze create container image reference <ref>` |
| `session limit reached` | Container reached `session-limit` or daemon reached global cap `16` | `ze show container session list` then `ze delete container session id <id>` |
| `doctor-container-session-process-survived` (order `809`, warning) | A shell session process remained alive after `SIGHUP` and `SIGKILL` | `ze request container restart name <name>` (kills the container's control group) |
| `doctor-container-terminal-refused` (order `810`, warning) | Container sent a non-PTY-master descriptor over the console socket; Ze closed the fd and killed the entering process | Inspect `ze show container log \| limit name <name>` and verify the container image before retrying |

<!-- source: internal/plugins/container/shell.go -- checkShellPreconditions, verifyProgramInRoot, refuseMissingProgram -->
<!-- source: internal/plugins/container/shell_linux.go -- verifyContainerPTS -->
<!-- source: internal/plugins/container/doctor.go -- codeSessionProcessSurvived, orderSessionProcessSurvived, codeTerminalRefused, orderTerminalRefused -->
<!-- source: internal/plugins/container/shell_sessions.go -- survivedFindings, terminalRefusedFindings, refuseSessionCap -->


## Feature overview

- [Containers on the Router](https://ze-software.net/release/master/features/#feature-containers) — Run standard OCI container images under Ze, without Docker.


## Main guide

- [Containers on the Router guide](https://ze-software.net/release/master/guides/containers/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
