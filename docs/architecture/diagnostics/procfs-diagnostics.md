# Built-in Diagnostics: /proc readers and show commands

A gokrazy appliance carries no `ss`, `dmesg`, `lsof`, `dig`, `nc` or `pprof`.
The diagnostics an operator needs are built into ze and reachable from the CLI,
from MCP and from the web. `docs/architecture/diagnostics/production-diagnostics.md`
surveys the whole diagnostic surface. This page covers the `/proc` readers and
the show commands that replace those six tools.

<!-- source: internal/core/procfs/reader.go -- types, hex parsing, TCP state names -->
<!-- source: internal/core/procfs/reader_linux.go -- ReadFileLines -->
<!-- source: internal/core/procfs/process.go -- ProcessInspect, parseProcessStatusLines -->
<!-- source: internal/core/procfs/process_linux.go -- ReadProcessInspect -->
<!-- source: internal/core/procfs/process_other.go -- non-Linux ReadProcessInspect stub -->

## The decisions

**`internal/core/procfs/` is a shared package, not inline `/proc` reading per
handler.** Sockets, fd, memory-map and kernel-log all need `/proc`, and the hex
parsing is testable on its own. Every new `/proc` reading handler uses
`procfs.ReadFileLines()` rather than `os.ReadFile`.

**Platform differences are `_linux.go` and `_other.go` pairs, never a runtime
`GOOS` check.** Both files carry an explicit `//go:build` tag. The filename
suffix alone is not enough: the duplicate-detection hook reads the first three
lines for a build tag and flags the pair without one.
<!-- source: internal/component/cmd/show/sockets_linux.go -- socket state from /proc/net -->
<!-- source: internal/component/cmd/show/sockets_other.go -- non-Linux stub -->
<!-- source: internal/component/cmd/show/fd_linux.go -- FD inspection from /proc/self/fd -->
<!-- source: internal/component/cmd/show/memory_map_linux.go -- memory from /proc/self/status -->
<!-- source: internal/plugins/host-cmd/cmd/show_kernel_log_linux.go -- kernel log from /dev/kmsg -->

**DNS lookup asks the resolve component's resolver when one is running, and
the stdlib `net.Resolver` otherwise.** The lookup handler must work when the
resolver component was never initialized. `dnsLookups` is the one Go
declaration of the record types the command answers: each word selects the
stdlib lookup that serves it, the RR type number comes from the `miekg/dns`
registry, and `TestDNSLookupTypesMatchTheModel` holds the table to the
`show dns lookup type` enumeration. Cache statistics come from
`Resolver.CacheStats()`, which counts hits, misses and evictions.
<!-- source: internal/component/resolve/cmd/show_dns.go -- dnsLookups, dnsLookupStdlib, getDNSCacheStats -->

**The concurrent-dump guard for `show system goroutines | limit mode full` is hand-written
from a mutex, a flag and a channel.** Only `errgroup` is vendored from
`golang.org/x/sync`, and vendoring `singleflight` for one use is not justified.
The guard exists because the full dump allocates 16 MB; concurrent callers wait
and share one result.
<!-- source: internal/component/cmd/show/goroutines.go -- goroutineFullGuard, goroutinesFull -->

**The CPU profile guard is `sync.Mutex.TryLock()`.** It gives a clean
"already in progress" error path with no channel bookkeeping.
`show system profile` supports six profile types (`cpu`, `heap`, `goroutine`,
`allocs`, `mutex`, and `block`). Daemon startup enables low-overhead mutex and block sampling
(`runtime.SetMutexProfileFraction(10)` and `flightrec.SetBlockProfileRate(100_000)`),
and both `mutex` and `block` profile responses report `sampling-rate`. Bare `show system profile` returns
base64-encoded pprof bytes (`format: "pprof-base64"`) for `go tool pprof`.
The command-owned `| summary` pipe operation (`command.RegisterPipeFilters` on
`"show system profile"`) decodes the gzipped pprof protobuf in pure Go stdlib
(`summarizePprof`, bounded at 32 MiB decompressed and 32 top functions) and
returns structured JSON (`format: "summary"`) with flat and cumulative totals
per function.
<!-- source: internal/component/cmd/show/profile.go -- handleShowSystemProfile, profileCPU, profileSnapshot -->
<!-- source: internal/component/cmd/show/profile_summary.go -- summarizePprof -->

**Plugin runtime inspection uses command-owned `| limit plugin <name>` pipe filters
and `procfs.ReadProcessInspect`.** Following "the pipe wins", `show system
goroutines`, `show system profile` (composable with `| summary`), `show runtime
memory`, and `show system memory` register a `| limit plugin <name>` pipe filter via
`command.RegisterPipeFilters`. The Go-runtime commands route through
`Server.InspectPlugin` (`ze-plugin-callback:runtime-inspect`) and reuse the
daemon's own `parseGoroutineStacks` and `summarizePprof` parsers rather than
duplicating parsers in the SDK. `show system memory | limit plugin <name>` and the
non-destructive external-plugin fallback call `procfs.ReadProcessInspect(pid)`
(a `//go:build linux` / `!linux` pair in `internal/core/procfs/process_linux.go`
and `process_other.go`) to read `/proc/<pid>/status`, `/proc/<pid>/wchan`, and
`/proc/<pid>/fd` entry count directly from the host, while in-daemon targets
report `shared-daemon-process: true`. Compiled-in plugins launched as separate
processes (`ze plugin <reg>`) enable the same mutex and block sampling defaults
(`runtime.SetMutexProfileFraction(10)` and `flightrec.SetBlockProfileRate(100_000)`)
in `internal/component/plugin/cli/main.go` strictly after the query-mode fast
path exits.
<!-- source: internal/component/cmd/show/plugin_inspect.go -- plugin pipe registration and inspectPlugin* helpers -->
<!-- source: internal/component/plugin/cli/main.go -- configurePluginProfiling -->
<!-- source: internal/core/procfs/process_linux.go -- ReadProcessInspect -->

**On-by-default Go execution trace capture lives in `internal/core/flightrec`.**
Enabled by default (`environment { flight-recorder true; }`, overridable with
`false` or `ze.flight-recorder=false`), it wraps `runtime/trace.FlightRecorder`
with a 10-second / 4 MiB rolling window, a bounded 4-slot in-memory snapshot
ring (4 MiB per snapshot), and a 30-second cooldown for automatic captures so
pre-incident execution traces require no external tools or disk writes.
<!-- source: internal/core/flightrec/flightrec.go -- Start, Stop, Status, Snapshots, SnapshotByID, CaptureAuto, CaptureNow, SetBlockProfileRate, BlockProfileRate -->

**BFD raw capture is reached through a provider published in `bfd/api`, not a
type assertion on the reactor.** BFD is a separate plugin with no reactor
context. The plugin service implements `api.RawCapture` and publishes
itself with `api.SetRawCaptureProvider()` when it starts, aggregating across
every engine loop; the diag command reads it with `api.RawCaptureProvider()`,
so neither plugin imports the other. When the provider is absent,
`show capture raw action start protocol bfd` returns an error directing the
operator to configure a `bfd` block and check its sessions with
`ze show bfd`. Under the same condition,
`show capture raw action dump protocol bfd` returns `BFD plugin not loaded`
in the `bfd` field. The ring lives on the engine `Loop` behind an atomic pointer,
so it costs nothing when disabled, with hooks in `handleInbound` and `sendLocked`.
<!-- source: internal/component/bfd/api/raw_capture.go -- RawCapture, SetRawCaptureProvider, RawCaptureProvider -->
<!-- source: internal/plugins/diag/cmd/capture_raw.go -- captureRawStart, captureRawStartRefusal, captureRawDump -->
<!-- source: internal/component/bfd/engine/raw_capture.go -- RawCaptureRing and the Loop capture methods -->

**The test bypass for the root privilege check is a package variable, not
`testing.Testing()`.** The tests call `Run()` directly, and `testing.Testing()`
is not available in the production binary.

## Traps

**`/proc/net/tcp6` stores each 32-bit word of an IPv6 address in host byte
order.** Reverse the bytes per word before building a `netip.Addr`.

**`fmt.Sprintf` is blocked in new Go files.** Format an address with
`netip.AddrFrom4` or `AddrFrom16` and `textbuf.Addr()`.

**The TCP connectivity check replaces `nc`.**
<!-- source: internal/plugins/diag/cmd/tcp_check.go -- TCP port connectivity check -->
