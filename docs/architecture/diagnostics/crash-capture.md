# Crash Capture

Ze runs on gokrazy appliances where stderr goes nowhere. When a goroutine panics
outside a component-level recovery point, the Go runtime writes the stack trace
to fd 2 and exits. The trace is lost, and so is the in-memory log ring that
holds the pre-crash context.

<!-- source: internal/core/crashlog/crashlog.go -- crash capture entry point -->
<!-- source: internal/core/crashlog/stderr.go -- stderr redirect and syslog forwarding -->
<!-- source: internal/core/crashlog/persist.go -- crash file persistence and rotation -->
<!-- source: internal/core/crashlog/list.go -- crash file listing for the CLI -->
<!-- source: internal/core/crashlog/crashout.go -- the runtime's own crash file, and the harvest on the next start -->
<!-- source: internal/core/crashlog/stderr_queue.go -- the relay queue that never blocks a writer -->

## The decisions

**Descriptor 2 stays the real stderr, and the runtime gets a crash file of its
own through `debug.SetCrashOutput`.** The Go runtime prints an unrecovered
panic, a fatal error and a SIGQUIT goroutine dump only after it has frozen every
goroutine, and it writes them with a raw write to descriptor 2. No goroutine of
Ze's runs at that moment, so no in-process reader can capture them. Until
2026-09-24, Init dup2'd a pipe onto descriptor 2. Its only reader was a goroutine,
so the reader was frozen with the rest. A panic trace went into the pipe and
nowhere else, and a dump larger than the 64 KiB pipe buffer blocked for ever:
`kill -QUIT` hung the daemon it was sent to diagnose. Now the runtime writes the
dump to the real stderr and writes a copy to the crash output file.
<!-- source: internal/core/crashlog/stderr.go -- redirectStderr -->

**The crash output file is armed at start and harvested by the next start.**
The file cannot be created when the crash happens, so Init creates it in
`<crash dir>/.pending/`, locks it with `flock`, writes a header, and gives it to
the runtime. The kernel drops the lock when the process exits, however it exits.
The next Init takes each pending file whose lock is free. A file with output
after the `=== Runtime Output ===` marker becomes a `crash-*.log` and joins the
rotation. A file with only the header came from a clean exit and is removed. A
locked file belongs to a running process and is left alone. The header cannot
carry the release version, because Init runs before the version is stamped. It
carries the start time, the commit, the Go version, the PID and the command
without its values (next paragraph).
<!-- source: internal/core/crashlog/crashout.go -- armCrashOutput, harvestPendingCrashes -->
<!-- source: internal/core/crashlog/lock_unix.go -- flock on unix -->
<!-- source: internal/core/crashlog/lock_unsupported.go -- no lock, so nothing is armed or harvested -->

**The command line is written without its values.** The header goes to disk at
every start, `show crashes` prints it and a support bundle carries it, and a
value on the command line can be a secret. `appendCommand` prints the program,
the command word and the name of each option. Every other word is `<hidden>`:

| Started as | Written as |
|------------|------------|
| `ze start --mcp-secret=<secret>` | `ze start --mcp-secret` |
| `ze start --mcp-secret <secret>` | `ze start --mcp-secret <hidden>` |
| `ze --mcp-secret=<secret> start` | `ze --mcp-secret start` |
| `ze --mcp-secret <secret> start` | `ze --mcp-secret <hidden> <hidden>` |
| `ze config set <path> <value>` | `ze config <hidden> <hidden> <hidden>` |

It reads the shape of the words, because no schema is within reach here and none
knows a misspelled option. An option typed without `=` does not say whether the
next word is its value or the command. When such an option comes before the
command, every word after it is hidden, the command included. A word that has the
shape of an option (`--name` in lower case, or a dash and one letter) is printed
as one, so a value of that shape is not hidden unless a `--` stands before it.
`os.Args` keeps the values, because Ze starts itself again with it.
<!-- source: internal/core/crashlog/crashlog.go -- appendCommand -->
<!-- test: internal/core/crashlog/command_unix_test.go TestReportedCommandHidesValues -->

**`os.Stderr` goes through a relay that never blocks a writer.** Go code that
writes `os.Stderr` writes into a pipe. A pump goroutine moves the pipe into a
queue of at most 4 MiB, and a relay goroutine copies the queue to the real
stderr and to syslog at the pace they allow. A stalled syslog socket or a slow
serial console therefore never stops a writer. Past 4 MiB the queue drops bytes
and writes `crashlog: N bytes of stderr dropped` into the stream where they went
missing.
<!-- source: internal/core/crashlog/stderr_queue.go -- stderrQueue -->

**The real stderr gets bytes as they arrive, and syslog gets lines.** The relay
writes each read to the real stderr at once, a partial line included, because a
prompt such as `ze init`'s `username: ` has no line end and the process waits
for its answer: a relay that forwarded whole lines held the prompt, and the
operator saw nothing to answer. Syslog keeps one message per line, because a
syslog message is a record. A line goes to syslog at its newline, at the end of
input, or once it fills 256 KiB, after which the rest of it goes in fragments of
that size. The relay strips terminal styling from the syslog and crash trace
copies. Panic detection reads the same lines, so only the start of a line can
open a trace.
<!-- source: internal/core/crashlog/stderr.go -- relayStderr, lineRelay -->

The test-only `le mock plugin-external` launcher ends its local stderr relay
with `Flush` before configuring the engine logger. Its parent daemon owns the
stderr pipe and relays those writes. A refusing engine can close its SDK
connection immediately after logging, causing the parent to kill the child
before a child-owned queue drains. Restoring the parent-managed pipe makes the
diagnostic write finish before that close. Runtime crash-file capture remains
armed; this exception changes neither ordinary daemon logging nor the SDK.
<!-- source: internal/test/cli/cmd_plugin_external.go -- CmdPluginExternal -->

**The build tag is `unix`, not `linux`.** `flock` works on darwin too, and crash
capture must be testable during development.

**An execve goes through `crashlog.Exec`, which drains the relay before it
replaces the image.** The new image keeps the real descriptor 2, but the relay
goroutines do not survive an execve, so the lines still queued would be lost.
`Exec` calls `Flush` first. A raw `syscall.Exec` or `unix.Exec` outside the
package is refused by the `crashlogExec` rule in `.golangci/ruleguard/modern.go`.
<!-- source: internal/core/crashlog/exec_unix.go -- the leave that drains the pipe -->
<!-- source: .golangci/ruleguard/modern.go -- crashlogExec, the rule that refuses a raw execve -->

**A forced exit goes through `exitForced`, which drains the relay before
`os.Exit`.** An operator's second Ctrl+C, at the daemon's stop
(`newStopSignals`) or at `ze start --web-only` (`forceExitOnSignal`), ends the
process at once. `os.Exit` kills the relay goroutines just as an execve does, so
the lines still queued, and the "forced exit" line itself, would never reach the
operator. `exitForced` calls `Flush`, which puts the real stderr back, and then
writes "forced exit" straight to it. `Flush` waits for the relay to reach the
end of its input for at most 500 ms. A child process started with the relay's
pipe as its stderr keeps that pipe open, so with plugin processes running the
forced exit can take the whole 500 ms.
<!-- source: cmd/ze/hub/main.go -- exitForced -->
<!-- source: internal/core/crashlog/stderr.go -- Flush -->

**A panic trace that Go code writes to `os.Stderr` is still detected by the
relay**, for a framework that recovers a panic and prints it, and becomes a crash
file when the relay reaches the end of its input. **Crash files are written on
panic detection, not continuously.** A continuous
`current.log` needs a clean-shutdown marker, which conflicts with the many
`os.Exit` paths in `main()`.

**Crash syslog reuses `ze.log.destination` and `ze.log.source-address`.**
Separate `ze.crash.syslog` settings would let the two diverge. Both `Init` and
`InitSeed` read `ze.log.source-address` beside `ze.log.destination` under
`CLI > env > default` precedence (using the auto-derived `--log-destination`
and `--log-source-address` process options parsed before `crashlog.Init`). Host
destinations dial through `slogutil.DialSyslogUDP`, which resolves hostnames
strictly through `network/source.LookupHost` and `network/source.DialUDPContext`
(never `/etc/resolv.conf` or `net.Dial` with a hostname, reconnecting with the
same source after a failed write). When a host destination has no usable source
(absent, `0.0.0.0`, `::`, invalid, or `listener`), crashlog opens no network
socket, writes one line naming `ze.log.source-address` to the real stderr, and
keeps both real stderr and the crash file intact. Empty, `stdout`, `stderr`,
and `syslog` destinations open no socket.

**The crash directory is autodetected. `ze.crash.dir` is an override, not a
requirement.** The probe order is the explicit override, then the config
directory's `crash`, then `/perm/ze/crash`, `/var/lib/ze/crash` and
`/tmp/ze-crash`. Each candidate must be creatable and writable. Of these last three, one is
tried only where its top directory exists, so a Ze that runs as root makes no `/perm` on a
system that is not the appliance. A REQUIRED
setting would mean a crash file goes missing whenever nobody set one.

**`HandlePanic` and `os.Exit(2)` live in `cmd/ze/main.go`, not in the library**,
because the native write hook blocks `panic()` and `os.Exit()` outside a main
file.
<!-- source: internal/le/hookruntime/writeedit.go -- writeGoPatterns -->

## Constraints

Session seeding admits its inherited config directory before ordinary `Init`.
`InitSeed` compares its acquired crash root with the preceding nonsymlink entry
using `os.SameFile`. It refuses a replacement before it creates a capture, then
arms one exclusively created `crash-*-seed-*.log` under a retained
`crash` root, with the same runtime header and stderr/syslog relay. It probes no
candidate or fallback pathname. Caught panics and relay-detected panics use that
held file too.
<!-- source: internal/core/crashlog/seed.go -- InitSeed -->

Normal completion drains the relay, disarms runtime output and
removes only a header-only file through the root. Abnormal termination leaves its
record directly in `crash`. This short-lived path performs no pending harvest or
rotation. The caller must not close it during panic unwinding, because main's
recovery still needs it. Ordinary startup retains its existing behavior.
<!-- source: internal/core/crashlog/seed.go -- InitSeed, SeedCapture.Close -->

**The runtime's fatal output does not reach syslog.** It goes to the real
stderr and to the crash output file, because nothing in the process runs while it
is written. A crash file from the runtime carries no log ring for the same
reason. `HandlePanic`, which runs in a recover, still writes both.

**Everything Go code writes to `os.Stderr` is forwarded** to syslog whenever
`ze.log.destination` is a Unix socket or a host destination with a usable
`ze.log.source-address`, a stray `fmt.Fprintf` included. A raw write to
descriptor 2 is not, because descriptor 2 is the real stderr.

**A crash file carries the last 64 log ring entries** for context.

`show crashes` and `show crashes | latest` read them after the restart.
<!-- source: internal/plugins/crashes/crashes.go -- offline crash file viewer -->

**`env.Get` caches `os.Environ()` on first access.** A test that calls
`t.Setenv` must call `env.ResetCache()`, or the cache never sees the new value.

## Recovered panics

A peer must not be able to end the daemon (`docs/contributing/ze-go-style.md`,
"Assertions, in a language that has none"). A task that handles network input
(a BGP session read loop, a protocol receive goroutine, a request handler)
therefore defers one boundary at its entry, `taskguard.Task.Contain`. A panic
below that boundary ends only the unit the input belongs to (the session, the
neighbor, the request, the connection), and the process keeps running.

A command handler call is such a unit too. The dispatcher runs each builtin
command handler under the task `command`/`handler`, with an execution deadline
or without one, so a defect in one command does not end the daemon for every
other user of it.
<!-- source: internal/component/plugin/dispatch/panic_guard.go -- commandPanics -->
<!-- source: internal/component/plugin/dispatch/command_timeout.go -- invokeHandlerBounded -->

The observer that a command declares for its refused lines runs under the task
`command`/`refusal-observer`. A panic there loses the report of that one line. The
line had already been refused, and the reports behind it are still delivered.
<!-- source: internal/component/plugin/dispatch/refusal_reporter.go -- refusalReport.deliver -->

A command that a hub sends to a managed device has a second boundary, the task
`managed`/`relay-command`, in the worker that runs it. It covers what the first one
does not: the judgment of the command, the rows of its answer, and what the command
does after its answer. The worker that answers cancels and refusals runs under
`managed`/`relay-control`. A panic there closes the connection to the hub.
<!-- source: internal/component/managed/relay_panic.go -- relayPanics -->
<!-- test: internal/component/managed/relay_pool_test.go TestRelayHungHandler -->

A streaming handler runs in its own goroutine or request edge under one
boundary for each surface: `ssh`/`session` for SSH exec
(`sshStreamingExecutorFactory` under `panicMiddleware`), `stream`/`web` for the
browser terminal and device-side relay (`serverStreamDispatcher`),
`stream`/`ssh-interactive` for the interactive SSH session and `ze cli` TUI
(`handlerMonitorSession.run`), and `stream`/`api` for REST and gRPC streams
(`apiStreamSource`). Each contained panic ends only that monitor, without
exposing the panic's own value to the caller; an interactive SSH session stays
open and abandons any `| save` files.
<!-- source: cmd/ze/hub/panic_guard.go -- streamPanics -->
<!-- source: cmd/ze/hub/server_stream.go -- serverStreamDispatcher -->
<!-- source: cmd/ze/hub/ssh_monitor_session.go -- handlerMonitorSession.run -->
<!-- source: cmd/ze/hub/api.go -- apiStreamSource -->
<!-- test: cmd/ze/hub/relay_stream_surfaces_test.go TestRelayMonitorSurfaces -->

**A contained panic can leave a lock held.** A lock that the handler releases
with `defer` is released as the panic unwinds. One that it releases by a plain
call further down stays held, and so does a change that was half made. The
boundary can detect neither. The `restart` field of the command task and the
answer its caller reads both say that the command may have left a lock held,
that `ze show system goroutines | limit mode blocked` shows what waits for a
lock, and that a restart of `ze` clears it.
<!-- source: internal/component/cmd/show/goroutines.go -- blockedStates -->

<!-- source: internal/core/taskguard/guard.go -- Guard, Task.Contain, record -->
<!-- source: internal/core/crashlog/recovered.go -- RecordRecoveredPanic, rotateRecoveredFiles -->

**A recovered panic is never silent.** The boundary does five things before it
hands control back to the task:

| Output | What it carries |
|--------|-----------------|
| One ERROR log line | `code` (`doctor-internal-defect`), `component`, `task`, `unit`, `message-type` when the task tracks one, `bad-packet-id` when `Context.RawFrame` was attached, `panic`, `restart` (what brings the unit back), `next` (the `ze show crashes \| limit name <file>` command), `stack` |
| `ze_task_panics_total{component,task}` | One increment. The peer or client is in the log line, not a label, so the series count stays bounded |
| A flight-recorder trace snapshot | Captured via `flightrec.CaptureAuto("taskguard-panic", p.origin())` when flight recording is enabled and outside the automatic cooldown window, preserving the preceding seconds of Go execution trace in memory |
| A crash record | Written by `crashlog.RecordRecoveredPanic`, named `crash-<time>-recovered.log`, listed by `show crashes` with kind `recovered` |
| One report-bus error event | Raised through `report.RaiseErrorFix` on `internal/core/report` with code `doctor-internal-defect`, structured detail (`task`, `unit`, `panic`, plus `message-type`, `bad-packet-id`, and `crash-report` when present), and `fix` set to `ze show crashes \| limit name <file>` (or `ze show log recent \| limit level err` when no crash file was written), so `show errors`, `show doctor` (`recent-events`), and `show system diagnostics` surface it immediately |
| An optional bad-packet ring record | When the task populates optional `taskguard.Context.RawFrame` with an owned copy of the offending wire frame before releasing its read buffer, `Guard.record` saves it into `internal/core/badpacket` (`badpacket.Record`, 16-slot x 4 KiB cap) under action `"task-panic"` and attaches the returned `bad-packet-id` to both the log line and the report-bus detail |
<!-- source: internal/core/taskguard/guard.go -- Context, Guard.record -->
<!-- source: internal/core/badpacket/badpacket.go -- Record -->

When no record can be written (no crash directory, a failed write), the log
line carries `crash-record-error` with the reason instead of the `show crashes`
command, and the report-bus event's `fix` falls back to
`ze show log recent | limit level err`, so neither output points at a file that does not exist.

**A plugin's guard logs through the plugin's current logger.** The guard is
built once per process, at package init or on first use, while the plugin
installs its logger later, from its `ConfigureEngineLogger` hook or, forked,
from its CLI handler, and installs a new one each time the engine starts it.
So the guard holds `slogutil.Follow` over the plugin's logger accessor and
never a logger of its own, and `request log level <subsystem> <level>`
governs its line as it does every other line of the plugin. Each
`slogutil.Logger` call registers a fresh level for its subsystem: a guard that
called it, or kept the logger installed when it was built, sat on a level the
command no longer reached. The level only gates the log line; the counter, the
crash record and the report-bus event are written at every level.
<!-- source: internal/core/slogutil/follow.go -- Follow -->
<!-- source: internal/plugins/tftpserver/panic_guard.go -- tftpGuard -->
<!-- source: internal/plugins/isis/panic_guard.go -- newEnginePanicTasks -->

**The boundary goes at the task entry, never in a decode function.** One
deferred call per session, goroutine or dispatched event costs nothing
measurable; one per message inside a read loop would. The boundary starts no
goroutine and restarts nothing: the caller's end function tears the unit down
through its existing path, and the component's own backoff restarts it.

**Recovered records rotate apart from process crashes**, each kept to the
`ze.crash.keep` count. A peer that triggers the same contained panic on every
reconnect can fill the recovered records, but cannot evict the report of the
crash that last ended the process.

**The record names carry nanoseconds.** A crashing process writes one report,
but a running one can recover two panics in the same second, and a
second-resolution name would overwrite the first.

**Every report prints the panic value as `fmt` prints it.** A fatal report from
`HandlePanic` and a recovered record alike carry an integer, a struct or a
runtime error as that value, never a placeholder, because the value is the
operator's first clue. `fmt` recovers a panic raised by the value's own
`String` or `Error` method and prints `%!v(PANIC=String method: ...)` in its
place, so a defective value cannot panic the crash path that reports it.

<!-- source: internal/core/crashlog/crashlog.go -- appendValue -->

**Plugin-boundary recover sites outside `taskguard` write the same recovered
crash records.** These recovery sites on the plugin and SDK paths have custom
cleanup or caller-error contracts instead of `taskguard.Task.Contain`, and each
one still calls `crashlog.RecordRecoveredPanic` with the recovered value and
stack trace so every recovered panic lands in `ze.crash.dir`:

| Site | Behavior on panic |
|------|-------------------|
| `pkg/plugin/sdk/sdk_dispatch.go` (`bridgeCallbackPanicError`, called by `handleBridgeCallback` and `handleBridgeExecuteCommand`) | Logs the panic value and stack at ERROR under `doctor-internal-defect`, writes a recovered crash record, and returns an error wrapping `rpc.ErrBridgeFailed` with the formatted panic value preserved |
| `pkg/plugin/sdk/sdk_source_policy.go` (`sourcePolicyWorker.call`) | Logs the plugin name, panic value, and stack at ERROR under `doctor-internal-defect`, writes a recovered crash record, and returns the panic error that ends the connection |
| `pkg/plugin/sdk/sdk_filter_worker.go` (`filterWorker.panicError`, called by `serve`) | Logs the plugin name, panic value, and stack at ERROR under `doctor-internal-defect`, writes a recovered crash record, and returns the panic error that ends the plugin |
| `pkg/plugin/sdk/sdk_drift_check.go` (`driftCheckWorker.call`) | Logs the plugin name, panic value, and stack at ERROR under `doctor-internal-defect`, writes a recovered crash record, answers the caller of the check and every queued check with the panic error, and ends the connection of the plugin |
| `internal/component/plugin/process/delivery.go` (`safeBridgeCall`, `safeDeliverBatch`) | Keeps `doctor-plugin-panic` logging with stack, error returns, projection-error recording, and batch waiter signaling, and writes a recovered crash record |
| `internal/component/plugin/server/engine_event.go` (`engineEventSubscribers.invokeHandler`) | Logs the panic value and stack at ERROR under `doctor-plugin-panic`, records the doctor panic entry (`recordHandlerPanic`), isolates sibling subscribers, and writes a recovered crash record |
<!-- source: pkg/plugin/sdk/sdk_dispatch.go -- bridgeCallbackPanicError, handleBridgeCallback, handleBridgeExecuteCommand -->
<!-- source: pkg/plugin/sdk/sdk_source_policy.go -- sourcePolicyWorker.call -->
<!-- source: pkg/plugin/sdk/sdk_filter_worker.go -- filterWorker.serve, filterWorker.panicError -->
<!-- source: pkg/plugin/sdk/sdk_drift_check.go -- driftCheckWorker.call, driftCheckWorker.run -->
<!-- source: internal/component/plugin/process/delivery.go -- safeBridgeCall, safeDeliverBatch -->
<!-- source: internal/component/plugin/server/engine_event.go -- engineEventSubscribers.invokeHandler -->

## The kernel half

Everything above captures a Go panic, which is a fault Ze survives long enough to
write about. A KERNEL panic is the uncovered case: the running kernel is gone, no
process of Ze's is left, root is read-only SquashFS, and the image holds no
busybox to run a post-mortem from.

<!-- source: internal/core/crashlog/kernel.go -- harvest, readiness, the artifact name -->
<!-- source: internal/core/crashlog/kernel_linux.go -- the pstore reader and the machine probes -->
<!-- source: internal/core/crashlog/kernel_other.go -- the non-Linux stubs -->
<!-- source: internal/plugins/crashes/readiness.go -- the one readiness answer every surface reads -->
<!-- source: internal/plugins/crashes/doctor.go -- the three registered checks -->

### The decisions

**The kernel writes the record, and Ze only reads it.** The expensive half of a
crash-dump feature is not the dump, it is the code that runs after the machine
has already failed. With pstore's ramoops backend there is none: the kernel puts
the oops or panic log into a reserved memory region that a warm reboot does not
clear, and Ze reads it on the NEXT healthy boot. No Ze code runs at the moment of
the fault, so no Ze defect can cost the reboot as well as the record.

**The harvest is the crashes plugin's boot effect.** The plugin's
registration carries it as `BootEffect`, and the daemon start path runs every
registered boot effect once through `registry.RunBootEffects`, after host tuning
and before the smart manager starts. The harvest reads the crash-dump intent
from the config text the daemon started on, never from a second read of its
source, which for config `-` is a stdin already consumed. The start path names
no plugin, so a build without crash capture has no harvest, and a config reload
never repeats it. The registration's engine is a no-op that nothing auto-loads:
it declares no family, config root, event or data-plane need.
<!-- source: internal/plugins/crashes/register.go -- the crashes Registration and its BootEffect -->
<!-- source: internal/component/plugin/registry/boot.go -- RunBootEffects -->

**A kernel record is a second ARTIFACT KIND, not a second system.** It resolves
through the same directory probe, rotates under the same `ze.crash.keep` count,
is listed by the same `show crashes`, and travels in the same `crashes` support
module. `show kdump` and `show crash` were not added beside it: one concept
carries one name.

**The kind is derived from the artifact NAME, and the name is a suffix.** A
kernel artifact is `crash-<timestamp>-<record>-kernel.log`. A prefix would have
been easier to read and would have broken the retention pass, which sorts by name
and relies on that order being chronological: every Go panic report would be
deleted before the first kernel one.

**The artifact name is derived from the record, so a harvest is idempotent.** The
record's own time and identity produce the file name, so a record the source
refused to clear is rewritten to the same file on the next boot rather than
appearing twice under two timestamps.

**The source is cleared only after the write succeeds.** Clearing on read loses
the only copy of what the kernel said whenever the crash directory is not yet
writable, which is exactly the early-boot case the harvest runs in. A failed
write leaves the record for the next boot.

**Configured and armed are computed from different sources, and neither is
derived from the other.** Configured is the committed leaf. Armed is what the
RUNNING kernel booted with, read back off `/proc/cmdline` and checked against a
readable pstore. A reservation is a boot argument, so a commit looks like it took
effect and changes nothing: reporting one field would hide the gap this feature
exists to close.

**Both cmdline tokens are required, and they must name one region.**
`reserve_mem=<N>M:4096:zecrash` carves the region and `ramoops.mem_name=zecrash`
binds ramoops to it. A region nothing binds to is RAM taken from the operator for
no record; a binding with no region has nowhere to write. The region name is
declared once, as `crashlog.ReserveRegionName`, and the build and the readiness
probe both read it from there.

**The region is named, never addressed.** Size-named reservation has been in the
kernel since 6.12, so the per-machine physical address that used to make ramoops
awkward on x86 is not needed, and the tokens read like the hugepage tokens beside
them at the same assembly seam. `enforceReserveMemKernelFloor` fails the runtime
kernel build below that version rather than reserving nothing in silence.

**pstore is mounted by the reader, not assumed.** gokrazy mounts sysfs and
nothing else, so the mount point exists and the filesystem does not.
`pstoreSource.Available` mounts it, and reports what is missing when it cannot,
rather than answering with an empty record set a caller cannot tell from a
machine that never faulted.

**Every entry in the store is harvested, not only the dmesg one.** A record left
behind holds part of the reserved region, so the next fault has less room to write
into.

### Constraints

**The record is kernel-authored, and its length is not trusted.** The reader
copies at most 1 MiB per record through an `io.LimitReader` and at most 64
records per harvest, and it never sizes an allocation from a field in the file.
The record's file name is data too: it is checked for a separator or a parent
reference before it reaches a path.

**The context block is the HARVEST boot's log ring, and the heading says so.**
The ring of the crashed boot died with the kernel, so a heading claiming
pre-crash context would be false.

**A watchdog reboot produces no artifact.** A wedged box that the watchdog
reboots wrote no kernel record, so the harvest finds an empty store and reports
no reason. If a watchdog reboot produced an artifact, every wedge would read as a
kernel fault.

**Three runtime dependencies, three doctor checks, three diagnostic codes.** The
reservation on the running kernel, a readable record store, and a writable crash
directory each fail silently, and the appliance has no shell to diagnose any of
them with: `doctor-crash-capture-unarmed`, `doctor-crash-capture-pstore` and
`doctor-crash-directory-unwritable`.

**The full memory image is a separate, opt-in half and is amd64-only.** gokrazy's
reboot path kexecs on amd64 alone, so `system crash-dump memory-image enabled
true` is refused at commit on any other architecture rather than committing and
capturing nothing. Where it is allowed, readiness reports it unarmed with the
shortfall in bytes until the target has room for an image sized to its RAM.
