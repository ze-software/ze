# Spec: Daemon runtime one-off defects (1) - Core logging, Loc-RIB metrics, textbuf, and store resolution

| Field | Value |
|-------|-------|
| Status | design |
| Scope | core |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Fixes five open core-tier defects: repeat `slogutil.Logger` calls detaching runtime log levels, forked plugin loggers ignoring dotted `ze.log.<parent>` keys, unwired Loc-RIB per-shard metrics, zero-value `textbuf.Buffer` skipping its inline array, and `resolve.StoreDir` ignoring `ze.config.dir` for bare config names; plus the log ring keeping a caller's message by reference, found while taking the textbuf census |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`. This child owns the five open `internal/core/` (plus the `policy` registration's metrics hook) journal rows routed from the umbrella.

## Task

Fix five core-tier runtime defects verified open at HEAD on 2026-11-26, and a sixth (item 6) found on 2026-12-07 while taking the census item 4 needs:

1. **Repeat `slogutil.Logger` calls detach runtime log level (`second-logger-detaches-runtime-level`, 2026-10-28).** `slogutil.Logger(subsystem)` (`internal/core/slogutil/slogutil.go`) allocates a fresh `&slog.LevelVar{}` on every call and overwrites `levelRegistry.Store(subsystem, lv)` (and `filterRegistry.Store(subsystem, fh)`). Package-level panic guards (`bmp`, `dhcpserver`, `ldp`, `tftpserver`, `rsvpte`, `vrrp`) call `slogutil.Logger(<subsystem>)` a second time, detaching the first logger's `LevelVar` so `slogutil.SetLevel` / `request log level` never reaches it. Reuse and update the existing `*slog.LevelVar` (via `levelRegistry.LoadOrStore`) and existing `*filterHandler` (via `filterRegistry.LoadOrStore`) for the same subsystem name.
2. **Forked plugin logger ignores dotted `ze.log.<parent>` keys (`second-logger-detaches-runtime-level`, 2026-11-02).** `slogutil.PluginLogger(subsystem, cliLevel)` (`internal/core/slogutil/slogutil.go`) passes the raw hyphenated registry name (for example `bgp-role`, `fib-kernel`, `ddos-flowspec`) directly to `getLogEnv(subsystem)`, which splits on `.` only. Consequently `ze.log.bgp` never reaches a forked `bgp-role` process and stderr logs `subsystem=bgp-role` instead of `subsystem=bgp.role`. Canonicalize hyphens to dots (`strings.ReplaceAll(subsystem, "-", ".")`) at the entry of `slogutil.PluginLogger`, matching `plugin.CanonicalSubsystemName`, so both `getLogEnv` hierarchy walking and stderr `"subsystem"` tags agree between internal and forked modes for every plugin without editing 30+ plugin `register.go` files.
3. **Loc-RIB per-shard metrics never exported (`unwired-feature`, 2026-10-30).** `locrib.SetMetricsRegistry` (`internal/core/rib/locrib/metrics.go`) has zero production callers, so per-shard insert, remove, lookup, and depth metrics are never exported. Wire `locrib.SetMetricsRegistry(reg)` alongside `locrib.SetPolicyMetricsRegistry(reg)` inside the `policy` plugin registration's `ConfigureMetrics` hook (which already binds Loc-RIB policy metrics when the metrics registry is injected).
4. **Zero-value `textbuf.Buffer` skips its 128-byte inline array (`fast-path-type-used-without-its-initializer`, 2026-09-02).** Calling write methods on a bare `var b textbuf.Buffer` without `b.Reset()` leaves `b.b == nil`, causing `append` to heap-allocate on the first write. In `(*Buffer).mustBeWritable()` (`internal/core/textbuf/textbuf.go`), lazily point `b.b = b.inlineSlice()` whenever `b.b == nil`. `New()` sets `b.b = b.arr[:0]` (non-nil, still heap-allocated so `TestNewSliceOutlivesCaller` stays safe), `Get()` and `Reset()` already set `b.b` non-nil, and every bare `var b textbuf.Buffer` across the repository immediately gets zero-allocation inline storage. Update `docs/architecture/textbuf-string-building.md` and the `Buffer`, `New` and `Slice` doc comments to record that the zero value now uses the inline array directly. Before that change, the bare buffers whose `Slice` or `Bytes` outlives their frame (the R-3 census) move to `New` or `String`.
6. **The log ring keeps a caller's message by reference (found while taking the R-3 census, 2026-12-07).** `ringHandler.Handle` (`internal/core/slogutil/ring.go`) appends a `LogEntry` whose `Message`, `Component` and `OpID` are the record's own strings, and the global ring keeps the entry after the call returns. A message taken as the `Slice` of a stack buffer therefore dangles in the ring: `internal/plugins/redistribute/redistribute.go` logs `tb.Reset()...Slice()` for a batch with an unspecified protocol today, and after item 4 every `logger().X(<bare buffer>.Slice())` does the same. The ring stores its own copy of each string an entry keeps.
5. **Bare config name resolves to working directory and ignores `ze.config.dir` (`supplied-path-outranks-the-configured-store`, 2026-11-19).** `resolve.StoreDir(configPath)` (`internal/core/resolve/resolve.go`) returns `filepath.Dir(configPath)` (which is `.`) for any non-empty `configPath != "-"`, even when `configPath` is a bare name like `client-edge-99.conf` with no path separator and no file in the current directory while `ze.config.dir` is set. When `configPath` is a bare filename (contains no path separator and `filepath.Base(configPath) == configPath`), check whether `configPath` exists as a file in the working directory; if it does not and `env.Get("ze.config.dir")` is non-empty, return `env.Get("ze.config.dir")` (otherwise keep existing `filepath.Dir` / `DefaultConfigDir` behavior so loose files in cwd and explicit relative/absolute paths like `./foo.conf` or `/etc/ze/foo.conf` stay unchanged).
7. **A syslog server that cannot be reached at first use is never tried again (`transient-failure-treated-as-fatal`, 2026-12-22, read, not run).** `newSyslogHandler` (`internal/core/slogutil/syslog.go`) answers a stderr handler when `syslog.Dial` fails, gives no warning, and `LazyLogger` keeps that handler until ze restarts. The operator must be told, and the subsystem must reach the server once it answers, without a log call that waits for the network. How it connects again is not designed.
8. **Loggers built at package init ignore the configured log block (`option-read-after-the-decision-it-governs`, 2026-12-22, read, not run).** Package-level `slogutil.Logger(...)` variables are built before `slogutil.ApplyLogConfig` reads `environment log`, which only sets environment values, so the configured level, backend and destination never reach them. A search on 2026-12-22 found them in authz, `aaa/httpsession`, web (`server.go`, `auth.go`), `core/selfcert`, api rest and grpc, gnmi, lg, mcp (`mrtr.go`, `streamable.go`), config confirm and artifact, `cli/editor_draft.go`, `command/pipe_origin.go`, `command/pipe_resolve.go`, `telemetry/exporter`, `plugins/host-cmd/cmd/storage_grow_linux.go` and `firewall/plugins/wireguard` (whose logger the engine replaces later). The list must be taken again at design. The repair is not designed.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, public API, core leaf boundaries
- [ ] `ai/doors/core.md` - core import direction, env keys, shared libraries
- [ ] `docs/architecture/config/environment.md` - env var precedence and `ze.log.*` hierarchy
- [ ] `docs/architecture/rib/unified-locrib.md` - Loc-RIB shard architecture and metrics
- [ ] `docs/architecture/textbuf-string-building.md` - inline backing array, `noescape`, and `New()` heap rule
- [ ] `docs/features/ai-first.md` - shared storage and config resolution

## Current Behavior (MANDATORY)

Re-verified at HEAD `ab1b1789a4` on 2026-12-07 (all five defects still present; line numbers updated):

- [ ] `internal/core/slogutil/slogutil.go` - `Logger` (L215-232) creates a fresh `&slog.LevelVar{}` and overwrites `levelRegistry.Store(subsystem, lv)` and `filterRegistry.Store(subsystem, fh)` on every call; `PluginLogger` (L238-260) passes raw hyphenated `subsystem` straight to `getLogEnv` without replacing `-` with `.`, and wraps every handler in `newBackoffHandler` (added by `3da39b0728`), which the fix keeps.
- [ ] `internal/core/rib/locrib/metrics.go` & `internal/component/policy/register.go` - `locrib.SetMetricsRegistry` (L35) has zero production callers; `internal/component/policy/register.go` (L110) binds only `ConfigureMetrics: locrib.SetPolicyMetricsRegistry`.
- [ ] `internal/core/textbuf/textbuf.go` - `mustBeWritable()` (L263-267) checks only `b.done` and leaves `b.b == nil` on a bare `var b textbuf.Buffer`, so the first write heap-allocates instead of using the inline array. Since the baseline, `Adopt`, `FromBytes`, `AdoptString` and `FromString` (L164-202) exist: `AdoptString` sets `done` and `readOnly`, so `mustBeWritable` panics on it before any lazy binding could run; `Adopt(nil)` and `FromBytes(nil)` leave `b.b == nil` with writes allowed, and get the inline array like any zero value.
- [ ] `internal/core/resolve/resolve.go` - `StoreDir` (L25-35) returns `filepath.Dir(configPath)` (`.`) for any bare filename before consulting `env.Get("ze.config.dir")`.
- [ ] `internal/core/slogutil/ring.go` - `ringHandler.Handle` (L293-338) appends `LogEntry{Component: component, OpID: opID, Message: r.Message, ...}` to the global ring with no copy; `createHandler` (`slogutil.go` L290-325) puts the ring handler under every `Logger`. Attribute values reach the ring already encoded into bytes by `capture.encode`, so they are copies.

**Behavior to preserve:**
- `slogutil.Logger` returns a discard logger without registering when `ze.log.*` holds an unrecognized level word; `SetLevel` and `ListLevels` continue to operate on `levelRegistry`.
- `slogutil.PluginLogger` keeps CLI flag `--log-level` precedence over env vars and `DefaultLevel`, and always writes to `os.Stderr`.
- `textbuf.New()` remains heap-allocated (`b.b = b.arr[:0]`) so `Slice()` returned from `New()` never dangles (`TestNewSliceOutlivesCaller`); `String()` continues to empty the buffer at every size.
- `resolve.StoreDir` continues to honor explicit paths with directory components (`./ze.conf`, `/etc/ze/ze.conf`), stdin (`-`), empty path (`""`), and existing loose files in the current working directory.

**Behavior to change:**
- Repeat `slogutil.Logger(subsystem)` calls share one `*slog.LevelVar` and `*filterHandler` per subsystem (updating the level rather than replacing the pointer).
- `slogutil.PluginLogger` canonicalizes `-` to `.` in `subsystem` before env hierarchy lookup and log tagging.
- The `policy` registration's `ConfigureMetrics` calls both `locrib.SetPolicyMetricsRegistry(reg)` and `locrib.SetMetricsRegistry(reg)`.
- `textbuf.Buffer.mustBeWritable()` lazily initializes `b.b = b.inlineSlice()` when `b.b == nil`.
- The R-3 census sites take a `New` buffer (or hand out `String`), so their text outlives their frame.
- `resolve.StoreDir` falls through to `ze.config.dir` for a bare config name that does not exist as a file in the working directory.
- The log ring stores its own copy of the message, component and operation id of each entry.

## Existing Mechanisms (MANDATORY)

Verified at HEAD on 2026-11-26.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Subsystem logger level and filter registries | `internal/core/slogutil/slogutil.go` `Logger`, `levelRegistry`, `filterRegistry`, `SetLevel` | Stores a fresh `LevelVar` and `filterHandler` on each `Logger` call, detaching prior loggers for the same subsystem | Extends: uses `LoadOrStore` so repeat calls share one `LevelVar` and `filterHandler` per subsystem |
| Forked plugin logger and canonical naming | `internal/core/slogutil/slogutil.go` `PluginLogger`, `getLogEnv`; `internal/component/plugin/inprocess.go` `CanonicalSubsystemName` | `inprocess.go` replaces `-` with `.` for internal plugins, while `PluginLogger` leaves hyphens so `getLogEnv` misses parent dotted keys | Extends: canonicalizes `-` to `.` inside `PluginLogger` so forked and internal loggers follow one naming rule |
| Policy plugin metrics hook | `internal/component/policy/register.go` `ConfigureMetrics`; `internal/core/rib/locrib/metrics.go` `SetMetricsRegistry`; `policy_metrics.go` `SetPolicyMetricsRegistry` | Wires `locrib.SetPolicyMetricsRegistry` when the daemon injects the metrics registry; `locrib.SetMetricsRegistry` is never called | Extends: binds both `SetPolicyMetricsRegistry` and `SetMetricsRegistry` in the existing `ConfigureMetrics` hook |
| Inline backing array on `textbuf.Buffer` | `internal/core/textbuf/textbuf.go` `inlineSlice`, `mustBeWritable`, `Reset`, `New`, `Get` | `Reset` and `Get` point `b.b` at `b.inlineSlice()`, `New` points `b.b` at heap `b.arr[:0]`, bare zero values leave `b.b == nil` | Extends: `mustBeWritable` initializes `b.b = b.inlineSlice()` when `b.b == nil` so zero values use the inline array automatically |
| Log ring behind `show log` and triage | `internal/core/slogutil/ring.go` `ringHandler.Handle`, `LogEntry`; `slogutil.go` `createHandler` | Keeps each record's message, component and operation id by reference in the global ring, and its attributes as encoded bytes | Extends: the entry holds its own copy of the three strings, so no caller's buffer is kept |
| Shared store directory resolver | `internal/core/resolve/resolve.go` `StoreDir`, `StorageFor` | Returns `filepath.Dir(configPath)` for any non-empty, non-`-` path before checking `ze.config.dir` | Extends: checks whether a bare filename exists in cwd before overriding `ze.config.dir` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | the door every change reads; the door covering `internal/component/policy/register.go` | "`env.MustRegister`, `slogutil.Logger`" | agrees | Repairs `slogutil.Logger` and `slogutil.PluginLogger` in place with no second logger registry. |
| `docs/architecture/config/environment.md` | Overview | `// Design:` page of `internal/core/slogutil/slogutil.go` | "Ze environment variables are registered centrally in" | agrees | Preserves centralized env registration and restores dotted `ze.log.<parent>` inheritance in `slogutil.PluginLogger`. |
| `docs/architecture/config/environment-block.md` | TL;DR | anchored to `internal/core/slogutil/slogutil.go` | "YANG container `environment { }` sets process options from the config file." | agrees | Fixing `slogutil.Logger` reuse and `PluginLogger` hyphen canonicalization ensures `environment { log { ... } }` reaches both repeat loggers and forked plugins. |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | anchored to `internal/core/slogutil/slogutil.go` | silent (page covers Docker interop suite definitions and peer scenarios, not `slogutil.Logger` level reuse) | silent | This spec touches no Docker interop suite or scenario. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | No interop suite capability check is altered or widened; changes stay in core logging, metrics wiring, textbuf, and store resolution. |
| `docs/guide/plugins.md` | Config-Driven Loading | `// Design:` page of `internal/component/policy/register.go` | "BGP itself is a config-driven plugin." | agrees | Wires `locrib.SetMetricsRegistry` inside the existing `policy` plugin `ConfigureMetrics` hook without changing plugin loading semantics. |
| `docs/architecture/rib/unified-locrib.md` | The decisions | anchored to `internal/component/policy/register.go` | "**The external selected projection is a reader, not a second Loc-RIB.**" | agrees | Exports the existing single Loc-RIB's per-shard counters and gauges via `locrib.SetMetricsRegistry` without creating any second RIB structure. |
| `docs/architecture/textbuf-string-building.md` | How Buffer stays off the heap | `// Design:` page of `internal/core/textbuf/textbuf.go`; modified by this spec | "`Buffer` is a chainable builder with a 128-byte inline backing array." | agrees | Makes zero-value `Buffer` lazily bind its inline 128-byte array on first write while preserving `New()` heap allocation (`TestNewSliceOutlivesCaller`), and updates this page in the same change. |
| `docs/features/ai-first.md` | Shared Registrations | `// Design:` page of `internal/core/resolve/resolve.go` | "The core design point is broader than AI." | agrees | Repairs shared `resolve.StoreDir` in one place so every CLI consumer resolves bare config names consistently against `ze.config.dir`. |
| `docs/architecture/web-interface.md` | Component Structure | anchored to `internal/core/resolve/resolve.go` | silent (page covers templ components, routes, and the web UI, not `resolve.StoreDir` bare-name fallback) | silent | Web callers passing `""` or explicit paths see unchanged `resolve.StoreDir` behavior. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "store the hash of the yang we pre-compiled" | agrees | No YANG input, compiled schema or cache check changes; the edits are in logging, metrics wiring, a string buffer and store resolution. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated YANG file or cache manifest is added to Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | No CLI or editor key handling changes. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back" | agrees | No interop scenario, fixture or comparator changes. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | No VPN helper or historical fixture changes. |
| `docs/architecture/textbuf-string-building.md` | Design decisions | decision of 2026-11-27 | "freezing writes on first read and returning 3-index sub-slices backed by the adopted buffer" | agrees | The lazy binding runs after the `done` check, so a frozen or `AdoptString` buffer still refuses writes; an adopted non-nil slice is never replaced; no second parser is added. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | `resolve.StoreDir` and the looking glass configuration are unrelated; no auth default is added. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | No login or session behavior changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No API route or authentication changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | No dispatch or RBAC path changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page" | agrees | No redirect or login handling changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth-mode name, leaf or message is added or renamed. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No listener TLS rule changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No RFC 8522 API transport rule changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No commit verdict or data-plane check changes; the `policy` edit adds one metrics binding. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No start, commit, reload or validate verdict changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall verifier or YANG annotation changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector, backend name or plane name changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | The export chain and its next-hop handling are untouched; Loc-RIB shard metrics only count what the shards already do. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No `policychain.Sets` field or authoring form changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain step is added, moved behind RPC or made inactive. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | No next-hop folding or provenance check changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No explicit next-hop address handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No route origin distinction changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | No filter member is inserted, hidden or named in `\| implied`. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts." | agrees | No change makes `ze start` exit; `SetMetricsRegistry` with a nil registry leaves metrics off, as today. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | No start-time mismatch handling changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | The `policy` plugin's boot behavior and `HoldsBoot` are untouched; only its `ConfigureMetrics` hook gains a call. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | No management-plane declaration or boot-failure path changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock `r.mu`" | agrees | No reactor lock or published peer list changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | No peer failure reporting changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbour retry changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No firewall YANG or editor behavior changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Loc-RIB shard metrics observe inserts and removes; no MPLS path, distance or decoration changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation or authorization profile is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery path changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | No plugin boot or dependency edge changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | No grant is added; the bridge census conversions change only which buffer backs a reply. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only." | agrees | No config printer or parser changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No grouped-list display changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | No validation hint display changes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list." | agrees | No list key rule changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | No refresh answer changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | C-4 to C-7 move the `show neighbor` renderings to a `New` buffer; the bytes they produce, and so the 5.0 format, stay identical, which AC-7 checks. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No runner or config root is added. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB switch or migration output changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "request `base64` (`plugin.FormatBase64`) UPDATE delivery" | agrees | The census conversions touch control replies (group answers, `show neighbor`, `api version`), not the UPDATE hot path; each reply already took one heap allocation on its first write and keeps exactly one. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins" | agrees | No command path or pipe changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | No pipe operation changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | No graceful-restart marker handling changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "renders its scalar key-value block above" | agrees | No table or text rendering changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declared command-owned pipe operations" | agrees | No `show bgp` view changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and `commit`" | agrees | No interface command is added. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "it rewrites the boot partition and the two root slots from the new image" | agrees | C-9 changes only the buffer behind `formatAuthorizedKeys`; no installer or partition handling changes. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-28 | "carries metadata checksums (`metadata_csum`)" | agrees | No persistent partition format changes. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "installs the A/B layout" | agrees | No install layout changes. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "An installer never reformats the persistent partition without telling the operator first." | agrees | No reformat path changes. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-12-18 | "The partition table of an appliance disk is grown in an order that leaves the kernel a table to read after every write" | agrees | No partition table is written or grown; in `internal/appliance` only the buffer behind `formatAuthorizedKeys` changes. |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | decision of 2026-11-23 | "it warns and still starts VPP" | agrees | No VPP resource check changes. |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks" | agrees | C-11 changes only how an interop prefix token's error text is built; no next-hop resolution changes. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | No refusal accounting changes. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `slogutil.Logger(subsystem)` and `slogutil.PluginLogger(subsystem, cliLevel)` at startup and runtime log-level changes (`request log level`).
- `policy` registration `ConfigureMetrics` hook during daemon metrics injection (`internal/component/plugin/inprocess.go`).
- Any `textbuf.Buffer` write method (`Str`, `Byte`, `Uint`, `Int`, `Write`, etc.).
- `resolve.StoreDir(configPath)` called by CLI config commands (`ze config edit`, `history`, `rollback`, `diff`, `doctor`).

### Transformation Path
1. `Logger(subsystem)` resolves level -> `LoadOrStore` existing `LevelVar` (updating its level) and `filterHandler` -> wraps shared `filterHandler` -> subsequent `SetLevel(subsystem, ...)` reaches every logger for that subsystem.
2. `PluginLogger(subsystem, cliLevel)` replaces `-` with `.` -> checks `cliLevel` -> walks `getLogEnv` dotted prefixes -> emits stderr records tagged with canonical dotted `subsystem`.
3. Metrics injection calls `policy`'s `ConfigureMetrics(reg)` -> registers both Loc-RIB policy metrics and per-shard insert/remove/lookup/depth metrics in `reg`.
4. First write on a zero-value `textbuf.Buffer` hits `mustBeWritable()` -> sees `b.b == nil` -> sets `b.b = b.inlineSlice()` -> appends into the 128-byte stack array with zero heap allocation.
5. `resolve.StoreDir(configPath)` sees a bare name (no path separator) -> checks `os.Stat(configPath)` -> if absent and `ze.config.dir` is set, returns `ze.config.dir`; otherwise keeps `filepath.Dir(configPath)` (or `DefaultConfigDir`).
6. A log call reaches `ringHandler.Handle` -> the entry copies the record's message, component and operation id -> the ring keeps only the copies, so `show log` and triage read the text the caller logged whatever happened to the caller's frame.
7. A census function (R-3) writes into a `New` buffer -> returns its `Bytes` or `Slice`, which the heap `Buffer` backs, so the caller's reply, refusal or error reads the text after the function's frame is gone.

### Boundaries Crossed
- Core leaf tier (`internal/core/`) stays free of upward imports (`./le arch tier check` clean).
- Process boundary: `PluginLogger` canonicalization gives forked external plugins identical dotted env-key inheritance (`ze.log.bgp`, `ze.log.bgp.role`) as internal plugins.

### Integration Points
- `internal/core/slogutil` (`SetLevel`, `ListLevels`, `Logger`, `PluginLogger`, `ringHandler.Handle`).
- `internal/component/policy` (the registration's `ConfigureMetrics`) calling `locrib.SetMetricsRegistry` (`internal/core/rib/locrib`, unchanged).
- `internal/core/textbuf` (`mustBeWritable`) and `docs/architecture/textbuf-string-building.md`.
- The R-3 census functions in `internal/exabgp/bridge`, `internal/appliance`, `internal/le/interoplab/bgp` and `internal/le/test/qemu`.
- `internal/core/resolve` (`StoreDir`, `StorageFor`).

### Changed-Wire Census

No wire format, RPC payload, event schema, or external protocol changes in this spec. All five fixes are internal Go runtime behavior (in-process logger sharing, stderr log tag / env lookup, Prometheus metric registration in the existing registry, stack buffer initialization, and local config-store path resolution).

### Architectural Verification
- [ ] `internal/core/` adds zero imports of `internal/component/` or `internal/plugins/` (`./le arch tier check`)
- [ ] `textbuf.New()` still heap-allocates (`TestNewSliceOutlivesCaller` green)
- [ ] Forked plugin inherits dotted `ze.log.<parent>` and `ze.log.<parent>.<child>` env keys identically to internal plugins

## Risks & Assumptions

### Assumptions
- `resolve.StoreDir` callers passing an explicit relative path (`./edge.conf`, `dir/edge.conf`) or an existing file in cwd expect `filepath.Dir(configPath)` to win over `ze.config.dir`; only a bare name absent from cwd should consult `ze.config.dir`.
- `policy` plugin is always linked when Loc-RIB is active, so wiring `locrib.SetMetricsRegistry` in the `policy` registration reaches every daemon exposing metrics.

### Risks
- Lazy `inlineSlice()` inside `mustBeWritable()` must not interfere with `New()` (which already sets `b.b = b.arr[:0]`, non-nil) or `String()` (which must leave `b.b` non-nil via `inlineSlice()`, never `nil`, when emptying). Verify with `go test -race ./internal/core/textbuf/...` including `TestNewSliceOutlivesCaller` and `testing.AllocsPerRun`.
- Reusing `filterHandler` across repeat `slogutil.Logger` calls must remain data-race free under concurrent `Logger`, `SetLevel`, and log writes (`go test -race ./internal/core/slogutil/...`).
- R-3: Lazy binding moves a bare `var b textbuf.Buffer` from heap storage to its own inline array, so a call site that returns or stores `b.Slice()` or `b.Bytes()` from a bare value, which the `Slice` doc comment already forbids ("A `var b Buffer` stays on the stack through noescape, so its Slice is valid only inside that function") and which works today only because the first write heap-allocates, would then point into a dead stack frame. Early signal: a garbled reply, refusal or error text, or an AC-7 test red. Mitigation: the census below was taken at HEAD `3099314d86` on 2026-12-07; the implementation converts every site in it before the `mustBeWritable` change, re-runs searches S-1 to S-4 at its own HEAD, and adds any new hit to the table in the same commit; `TestNewSliceOutlivesCaller` stays green and AC-7 proves each conversion.

#### R-3 census searches

Run from the checkout root. The tree changes between design and implementation, so the implementation re-runs them; the counts are those at `3099314d86`.

| Search | Command | Hits at `3099314d86` | Rule that turns a hit into a census row |
|--------|---------|----------------------|------------------------------------------|
| S-1 | `git grep -nE '\.(Slice\|Bytes)\(\)' -- '*.go' ':!vendor' ':!internal/core/textbuf'` | 1282 (235 of them `Slice`); most receivers are other types (`bytes.Buffer`, next-hop lists, scanners), and only a bare `textbuf.Buffer` receiver is judged | The receiver is a bare buffer (declared in the same function as `var <name> textbuf.Buffer`, as `&textbuf.Buffer{}`, or as a struct field of type `textbuf.Buffer`) whose first write is not preceded by `Reset`, `New` or `Get`, and the result is returned, stored in a field, map, slice or struct literal, sent on a channel, or passed to a callee that keeps it after it returns |
| S-2 | `git grep -nE '(logger\(\)\|[Ll]og(ger)?\|slog)\.(Debug\|Info\|Warn\|Error\|Log\|LogAttrs)(Context)?\(.*\.Slice\(\)' -- '*.go' ':!vendor'` | 9 | A log call keeps its message in the ring; item 6 fixes this once at the ring, so these call sites stay as they are |
| S-3 | `git grep -nE '^func .*\*textbuf\.Buffer.*\) (\[\]byte\|string)' -- '*.go' ':!vendor' ':!*_test.go'` | 11 | A helper that returns its parameter buffer's text; each caller is judged by the S-1 rule |
| S-4 | `git grep -nE '^\s+[A-Za-z_][A-Za-z0-9_]*\s+textbuf\.Buffer$' -- '*.go' ':!vendor'` | 15 | A struct holding a buffer by value; it must be held by pointer and never copied after a write (the `Buffer` doc comment, "NEVER COPY"), because a copy now points into the original's inline array |

#### R-3 census: sites converted before the `mustBeWritable` change

| Row | Function (directory) | How the bare buffer's text leaves the frame | Conversion |
|-----|----------------------|---------------------------------------------|------------|
| C-1 | `groupRefusal` (`internal/exabgp/bridge`) | `Bytes` stored in the returned `groupRead.reply` | `New` |
| C-2 | `groupStatus` (`internal/exabgp/bridge`) | `Bytes` returned | `New` |
| C-3 | `groupApply.answer` (`internal/exabgp/bridge`) | `Bytes` returned as the reply | `New` |
| C-4 | `renderShowNeighborJSON` (`internal/exabgp/bridge`) | `Bytes` returned | `New` |
| C-5 | `renderShowNeighborSummary` (`internal/exabgp/bridge`) | `Bytes` returned | `New` |
| C-6 | `renderShowNeighborExtensive` (`internal/exabgp/bridge`) | `Bytes` returned | `New` |
| C-7 | `renderShowNeighborConfiguration` (`internal/exabgp/bridge`) | `Bytes` returned | `New` |
| C-8 | `APIVersionRequest.Answer` (`internal/exabgp/bridge`) | `Bytes` returned on each of its six paths | `New` |
| C-9 | `formatAuthorizedKeys` (`internal/appliance`) | `Bytes` returned | `New` |
| C-10 | `PPPoEParityConfigs` (`internal/le/test/qemu`) | `Bytes` of the chap-secrets line returned | `New` |
| C-11 | `parsePrefixToken` (`internal/le/interoplab/bgp`) | `Slice` handed to `netip.ParsePrefix`, whose error keeps its input string and is returned | `String` |

#### R-3 census: hits checked and kept

| Hit | Why it stays bare |
|-----|-------------------|
| The S-2 log calls in `internal/component/l2tp/plugins/pool`, `internal/plugins/redistribute` and `internal/test/plugins/fakeas112`, `fakefib`, `fakel2tp`, `fakeredist` | The ring copies the message (item 6, AC-6) |
| Writes of a bare buffer's text: `w.Write`, `WriteString`, `io.WriteString`, `os.WriteFile`, `StdOut`/`StdErr`, `writeLine` in `internal/plugins/env` | The callee copies or consumes the bytes before it returns |
| `strings.NewReader(<bare>.Slice())` as `cmd.Stdin` in `internal/le/doc/check` and `internal/le/doc/wiring` | `cmd.Output` runs and waits in the same frame |
| `time.ParseDuration` in `internal/component/web/testing`, `helpfmt.RenderWriter.Line` in `internal/plugins/help`, `gaterun.Note` in `internal/le/verify/deps` | The error, the render writer and the note each copy or print the text |
| `backoffHandler.Handle` passing `tb.Bytes()` to `backoffState.admit` (`internal/core/slogutil`) | The map insert converts the key to a new string |
| `appendTracerouteRound` (`internal/component/traceroute/cmd`) | Its caller writes the bytes and reuses the buffer inside its own frame |
| Bare buffers whose `Slice` or `Bytes` result is cloned (`slices.Clone`, `append([]byte(nil), ...)`) | The clone owns the bytes |

#### R-3 census: callee behind an interface, confirmed at implementation

| Hit | What to confirm |
|-----|-----------------|
| `writeInitialConfigKey` (`internal/plugins/init`) hands `config.Bytes()` to `storage.Storage.WriteKey` | No implementation, test fakes included, keeps the slice after it returns; otherwise the caller's `config` takes `New` |
| `Installer.writeChecksum` (`internal/le/test/qemu`) hands `tb.Bytes()` to `ops.FS.WriteFile` | No `FS` implementation, test fakes included, keeps the slice after it returns; otherwise `New` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Second `slogutil.Logger("bgp.rpki")` call then `slogutil.SetLevel("bgp.rpki", "debug")` | → | `slogutil.Logger` `LoadOrStore` | `TestLoggerRepeatCallSharesLevelVar` (`internal/core/slogutil/slogutil_test.go`) |
| Forked plugin started with `ze.log.bgp=debug` | → | `slogutil.PluginLogger` canonicalization | `TestPluginLoggerInheritsParentDottedEnv` (`internal/core/slogutil/slogutil_test.go`) + forked `.ci` under `test/plugin/` |
| `policy` `ConfigureMetrics(reg)` then Loc-RIB `Insert` | → | `locrib.SetMetricsRegistry` | `TestPolicyConfigureMetricsExportsLocRIBShards` (`internal/component/policy/register_test.go`) |
| Bare `var b textbuf.Buffer; b.Str("x").Bytes()` | → | `Buffer.mustBeWritable` lazy `inlineSlice` | `TestZeroValueBufferUsesInlineArray` (`internal/core/textbuf/textbuf_test.go`) |
| `resolve.StoreDir("client-edge-99.conf")` with `ze.config.dir=/tmp/store` and no local file | → | `resolve.StoreDir` | `TestStoreDirBareNameUsesConfiguredDir` (`internal/core/resolve/resolve_test.go`) |
| `slogutil.Logger("bgp.rpki").Warn(<message in a caller's buffer>)`, then `slogutil.LogRing` read after the caller's frame is overwritten | → | `ringHandler.Handle` copying the entry's strings | `TestRingEntryOwnsItsStrings` (`internal/core/slogutil/ring_test.go`) |
| ExaBGP group line, `show neighbor` and `api version` answers, `formatAuthorizedKeys`, `PPPoEParityConfigs`, `parsePrefixToken` error, each read after the stack is overwritten | → | R-3 census conversions C-1 to C-11 | `TestBridgeRepliesOutliveTheirFrame`, `TestFormatAuthorizedKeysOutlivesFrame`, `TestPPPoEParityChapOutlivesFrame`, `TestParsePrefixTokenErrorOutlivesFrame` (AC-7) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Calling `slogutil.Logger("bgp.rpki")` twice followed by `slogutil.SetLevel("bgp.rpki", "debug")` (`second-logger-detaches-runtime-level`, 2026-10-28) | Both the first and second logger handles share one `*slog.LevelVar` and emit Debug records after `SetLevel`, passing `go test -race ./internal/core/slogutil/...` | A `slogutil.Logger` call given an unrecognized `ze.log.*` level word continues returning a discard logger outside `levelRegistry`, preserving fail-safe invalid-env handling |
| AC-2 | Starting `slogutil.PluginLogger("bgp-role", "")` or a forked plugin with only `ze.log.bgp=debug` or `ze.log.bgp.role=debug` set (`second-logger-detaches-runtime-level`, 2026-11-02) | `PluginLogger` resolves `ze.log.bgp.role` and parent `ze.log.bgp`, emits Debug records to stderr tagged with `subsystem=bgp.role`, and passes both `TestPluginLoggerInheritsParentDottedEnv` and `test/plugin/forked-plugin-dotted-log-env.ci` | An explicit CLI `--log-level` flag continues to outrank env vars and `DefaultLevel`, matching documented CLI precedence |
| AC-3 | Invoking the `policy` registration's `ConfigureMetrics(reg)` hook and inserting routes into Loc-RIB (`unwired-feature`, 2026-10-30) | `ConfigureMetrics` wires both `locrib.SetPolicyMetricsRegistry(reg)` and `locrib.SetMetricsRegistry(reg)`, and scraping `reg` after a Loc-RIB insert exports per-shard insert, remove, lookup, and depth metric series | Daemons built or started without a metrics registry leave Loc-RIB metric hooks nil and run with zero metric overhead |
| AC-4 | Writing up to 128 bytes into a bare zero-value `var b textbuf.Buffer` without calling `Reset()` (`fast-path-type-used-without-its-initializer`, 2026-09-02) | `b.mustBeWritable()` binds `b.b` to `b.inlineSlice()`, producing the exact written bytes with `testing.AllocsPerRun == 0`, while `TestNewSliceOutlivesCaller` stays green and `docs/architecture/textbuf-string-building.md` documents the zero-value inline behavior | Buffers that grow beyond 128 bytes or are allocated via `textbuf.New()` still heap-allocate so large strings and returned `Slice()` values remain memory-safe |
| AC-5 | Calling `resolve.StoreDir("client-edge-99.conf")` with `ze.config.dir` set and `client-edge-99.conf` absent from the working directory (`supplied-path-outranks-the-configured-store`, 2026-11-19) | `resolve.StoreDir` returns the configured `ze.config.dir` path | Explicit paths containing a directory separator (`./x.conf`, `/tmp/x.conf`), existing loose files in the current working directory, stdin (`-`), and empty path (`""`) retain their existing `filepath.Dir` / `DefaultConfigDir` resolution so explicit operator paths keep winning |
| AC-6 | A subsystem logger logs a message whose text lives in a stack buffer of the calling function, with the subsystem and an operation id set; the caller returns and a helper then overwrites the stack with a fixed byte pattern (item 6) | The ring entry read through `slogutil` (the source of `show log` and triage) holds exactly the logged message, component and operation id | Attribute values keep their current path: `capture.encode` already turned them into bytes the entry owns, so they need no copy |
| AC-7 | Each R-3 census function C-1 to C-11 is called, then a helper overwrites the stack with a fixed byte pattern, then the answer is read | Each answer (the ExaBGP group reply, status, group-processed line, the four `show neighbor` renderings, the `api version` answer, the authorized_keys text, the chap-secrets line, and the `parsePrefixToken` error for an input that does not parse) equals the text the function built; with the `mustBeWritable` change and without the conversion, the same test reads the pattern instead | The bare buffers in the "checked and kept" table stay bare and take the zero-allocation inline array, because their text never outlives their frame |
| AC-8 | `environment log` names a syslog server that cannot be reached when a subsystem logs its first line, and that can be reached later (item 7) | The operator gets one warning that names the server and the subsystem. Later lines of that subsystem reach the server with no restart of ze. No log call waits for the network | Lines logged while the server cannot be reached may go to stderr only |
| AC-9 | A config sets `environment log` with a syslog backend and a level, and each subsystem of item 8 logs a line after the config is applied (item 8) | Each line reaches the syslog server, and the configured level decides which lines are written. The test covers every package-level logger the census finds, so a new one built at package init fails it | Lines logged before the config is read keep the environment and default settings, because no config exists yet |

## 🧪 TDD Test Plan

### Unit Tests

| Test | File | AC |
|------|------|----|
| `TestLoggerRepeatCallSharesLevelVar` | `internal/core/slogutil/slogutil_test.go` | AC-1 |
| `TestPluginLoggerInheritsParentDottedEnv` | `internal/core/slogutil/slogutil_test.go` | AC-2 |
| `TestPolicyConfigureMetricsExportsLocRIBShards` | `internal/component/policy/register_test.go` | AC-3 |
| `TestZeroValueBufferUsesInlineArray` | `internal/core/textbuf/textbuf_test.go` | AC-4 |
| `TestStoreDirBareNameUsesConfiguredDir` | `internal/core/resolve/resolve_test.go` | AC-5 |
| `TestRingEntryOwnsItsStrings` | `internal/core/slogutil/ring_test.go` | AC-6 |
| `TestBridgeRepliesOutliveTheirFrame` (C-1 to C-8, one subtest each) | `internal/exabgp/bridge/bridge_frame_test.go` | AC-7 |
| `TestFormatAuthorizedKeysOutlivesFrame` (C-9) | `internal/appliance/statement_test.go` | AC-7 |
| `TestPPPoEParityChapOutlivesFrame` (C-10, Linux build like its subject) | `internal/le/test/qemu/guest_parity_linux_test.go` | AC-7 |
| `TestParsePrefixTokenErrorOutlivesFrame` (C-11) | `internal/le/interoplab/bgp/prepare_test.go` | AC-7 |

Each AC-6 and AC-7 test overwrites the stack the same way: after the call under test returns, it calls a helper whose frame holds a large local array filled with one fixed byte, then compares the answer with the expected text. Red is recorded with the `mustBeWritable` change applied and the conversion (or the ring copy) absent.

### Functional Tests

| Test | AC |
|------|----|
| Forked plugin `.ci` under `test/plugin/` setting `ze.log.<parent>.<child>=debug` (no `--log-level`) and observing debug output | AC-2 |

## Subsystems changed

- `internal/core/slogutil` - `Logger` reuses the registered `LevelVar` and `filterHandler` per subsystem; `PluginLogger` canonicalizes `-` to `.`; the log ring handler stores its own copy of every string a `LogEntry` keeps (message, component, operation id).
- `internal/component/policy` - the registration's `ConfigureMetrics` hook binds `locrib.SetMetricsRegistry` beside `locrib.SetPolicyMetricsRegistry`.
- `internal/core/textbuf` - `mustBeWritable` binds a nil `b.b` to the inline array; the `Buffer`, `New` and `Slice` doc comments state that a zero value now uses its inline array.
- `internal/core/resolve` - `StoreDir` answers `ze.config.dir` for a bare config name absent from the working directory.
- `internal/exabgp/bridge` - the R-3 census sites that return a bare buffer's `Bytes` take a `New` buffer.
- `internal/appliance` - the R-3 census site `formatAuthorizedKeys` takes a `New` buffer.
- `internal/le/interoplab/bgp` - the R-3 census site `parsePrefixToken` hands `netip.ParsePrefix` a string that outlives the frame.
- `internal/le/test/qemu` - the R-3 census site `PPPoEParityConfigs` takes a `New` buffer.

### Integration Checklist
- [ ] `slogutil` level changes reach existing loggers across repeat `Logger()` calls
- [ ] Forked plugin inherits dotted `ze.log.*` env hierarchy
- [ ] Metrics scrape includes Loc-RIB shard series
- [ ] Zero-value `textbuf.Buffer` achieves 0 allocs with `TestNewSliceOutlivesCaller` green
- [ ] `resolve.StoreDir` resolves bare names against `ze.config.dir` when absent from cwd
- [ ] The log ring holds its own copy of each entry's message, component and operation id
- [ ] Every R-3 census site converted, and searches S-1 to S-4 re-run at the implementation's HEAD with any new hit added to the census

### Documentation Update Checklist (BLOCKING)
- [ ] `docs/architecture/textbuf-string-building.md` - document that zero-value `Buffer` lazily binds its inline array on first write, so a bare buffer's `Slice` or `Bytes` is valid only inside its function at every size
- [ ] `docs/architecture/diagnostics/production-diagnostics.md` - under the log ring, record that an entry holds its own copy of its message, component and operation id

## Design presentation

### What changes
- `slogutil.Logger` reuses the stored `*slog.LevelVar` and `*filterHandler` via `LoadOrStore` on repeat calls for the same subsystem.
- `slogutil.PluginLogger` canonicalizes hyphens to dots before `getLogEnv` and `.With("subsystem", ...)`.
- The `policy` registration's `ConfigureMetrics` wires `locrib.SetMetricsRegistry` beside `locrib.SetPolicyMetricsRegistry`.
- `textbuf.Buffer.mustBeWritable` lazily sets `b.b = b.inlineSlice()` when `b.b == nil`, after the eleven R-3 census sites move to `New` or `String`.
- `resolve.StoreDir` consults `ze.config.dir` for bare config names that do not exist as files in the working directory.
- The log ring copies the message, component and operation id of each entry it keeps.

### Before and after
- **Before:** Calling `slogutil.Logger` twice orphaned the first logger's `LevelVar`; forked plugins named `bgp-role` missed `ze.log.bgp`; `locrib.SetMetricsRegistry` had zero callers; bare `var b textbuf.Buffer` heap-allocated on first write; `resolve.StoreDir("edge.conf")` returned `.` even when `ze.config.dir` was set; `show log` could print the bytes of a dead stack frame for `redistribute: batch with unspecified protocol`.
- **After:** Every logger handle for a subsystem shares one `LevelVar`; forked plugins obey the exact same dotted `ze.log.*` hierarchy as internal ones; Loc-RIB per-shard metrics are exported on scrape; every bare `textbuf.Buffer` whose text stays in its frame uses its 128-byte stack array automatically, and the ExaBGP replies, `show neighbor` renderings and the other census answers read exactly as before; bare config names absent from cwd resolve to `ze.config.dir`; `show log` prints `redistribute: batch with unspecified protocol` as logged.

### Alternatives set aside
- **Editing 30+ plugin `register.go` `CLIHandler` closures to call `CanonicalSubsystemName`:** Rejected because canonicalizing inside `slogutil.PluginLogger` fixes all internal, BGP, and system plugins in one place without cross-door churn.
- **Adding `b.Reset()` to 6,676 `var b textbuf.Buffer` call sites plus a vet linter:** Rejected because lazy initialization in `mustBeWritable()` makes the zero value genuinely zero-allocation across the whole codebase with one branch and zero call-site boilerplate.
- **Converting each S-2 log call to `String` instead of copying in the ring:** Rejected because the ring is the one place a message outlives its call; a copy there covers every logger, the `Reset` buffer that dangles today included, and a log call written later cannot reintroduce the defect. The copy costs one allocation per record the ring keeps, off the per-route path (a disabled level never reaches the handler, and the backoff handler drops repeats first).
- **Lazy binding with the plain `b.arr[:0]` that `New` uses, so no bare buffer could dangle:** Rejected because the self-reference is visible to escape analysis and would move every `Buffer` whose write methods run to the heap, `Reset` buffers included, which removes the inline array's whole point.
- **Making `ze.config.dir` always outrank every supplied path in `resolve.StoreDir`:** Rejected because callers passing explicit paths (`./foo.conf`, `/etc/ze/foo.conf`) or an existing loose file in cwd must keep opening that file's store directory.

### Documents departed from
None.

### Choices for Thomas
none

## Implementation Steps
1. Write red unit tests for AC-1 to AC-5 and confirm each fails at HEAD.
2. Implement the `slogutil.Logger` `LoadOrStore` reuse and `slogutil.PluginLogger` hyphen-to-dot canonicalization.
3. Wire `locrib.SetMetricsRegistry` alongside `locrib.SetPolicyMetricsRegistry` in the `policy` registration's `ConfigureMetrics`.
4. Re-run searches S-1 to S-4 at the current HEAD and add any new hit to the R-3 census; settle the two "confirmed at implementation" rows by reading every implementation of `storage.Storage.WriteKey` and of the qemu `FS.WriteFile`.
5. Write the AC-6 and AC-7 tests, apply the `mustBeWritable` change locally, and record each red; then copy the three strings in `ringHandler.Handle` and convert every census site, and record each green.
6. Keep the lazy `b.b = b.inlineSlice()` in `textbuf.Buffer.mustBeWritable()`, rewrite the `Buffer` doc comment's "RESET BEFORE THE FIRST WRITE" paragraph and the `New` and `Slice` notes to the new rule, and update `docs/architecture/textbuf-string-building.md`.
7. Update `resolve.StoreDir` for bare names absent from cwd when `ze.config.dir` is set.
8. Add the forked plugin `.ci` test for AC-2, verify all unit and functional tests pass, and close the five owned journal rows in `plan/journal/`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `second-logger-detaches-runtime-level` | 2026-10-28 | panic guards calling `slogutil.Logger` twice |
| `second-logger-detaches-runtime-level` | 2026-11-02 | forked BGP plugin logger ignores the dotted `ze.log.<subsystem>` key |
| `unwired-feature` | 2026-10-30 | `locrib.SetMetricsRegistry` never called |
| `fast-path-type-used-without-its-initializer` | 2026-09-02 | `internal/core/textbuf` |
| `supplied-path-outranks-the-configured-store` | 2026-11-19 | `resolve.StoreDir` resolves a bare config name to the working directory and ignores `ze.config.dir` |
| `transient-failure-treated-as-fatal` | 2026-12-22 | AC-8: `newSyslogHandler` stays on stderr after one failed dial |
| `option-read-after-the-decision-it-governs` | 2026-12-22 | AC-9: package-level `slogutil.Logger` variables built before the config is read |

## Work Not Done

Sibling runtime defects routed from `plan/release/fixes/spec-daemon-runtime-one-off-defects.md` remain in Children 2 through 6:
- `plan/release/fixes/spec-daemon-runtime-one-off-defects-2-config-plugin-map.md`
- `plan/release/fixes/spec-daemon-runtime-one-off-defects-3-plugin-infra.md`
- `plan/release/fixes/spec-daemon-runtime-one-off-defects-4-hub-runtime.md`
- `plan/release/fixes/spec-daemon-runtime-one-off-defects-5-api-surfaces.md`
- `plan/release/fixes/spec-daemon-runtime-one-off-defects-6-provision-ipxe.md`

Child 7’s mock and test help repair is verified by `TestHarnessFlagHandlersReturn` and `TestMockHelpAtProcessExit`. The original design is preserved at `8bf2ae6d61`.

## Review Gate

- [ ] Code review clean (`/ze-review`)
- [ ] Spec compliance verified (`/ze-review-spec`)
- [ ] All five owned journal rows marked `fixed:` in `plan/journal/`

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (red recorded per AC)
- [ ] Tests PASS
- [ ] Scoped runs: `./le job run label core-fixes command go test -race ./internal/core/slogutil/... ./internal/core/textbuf/... ./internal/core/resolve/... ./internal/core/rib/locrib/... ./internal/component/policy/...`, `./le test unit pkg path ./internal/exabgp/bridge/`, `./le test unit pkg path ./internal/appliance/`, `./le test unit pkg path ./internal/le/interoplab/bgp/`, `./le test unit pkg path ./internal/le/test/qemu/`, `./le arch tier check`, `./le test functional plugin`, `./le test functional exabgp`

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `ab1b1789a4` |
| Verdict | CURRENT |
| Evidence | `internal/core/slogutil/slogutil.go` `Logger` still calls `levelRegistry.Store` and `filterRegistry.Store` with fresh values (L227, L230); `PluginLogger` still passes the hyphenated name to `getLogEnv` (L249) |
| Evidence | `locrib.SetMetricsRegistry` has no production caller; `internal/component/policy/register.go` L110 binds only `SetPolicyMetricsRegistry` |
| Evidence | `internal/core/textbuf/textbuf.go` `mustBeWritable` (L263-267) still checks only `done` |
| Evidence | `internal/core/resolve/resolve.go` `StoreDir` (L25-35) still returns `filepath.Dir` before reading `ze.config.dir` |
| Evidence | Commits since the baseline in these files (`3da39b0728` warn and error backoff, `6c0f6fa526` policy statement engine, `da0a15d16b` compiled YANG) fix none of the five |

All five defects are still present at their producers. Two things moved under the spec and are now recorded: `PluginLogger` wraps its handlers in the new backoff handler, which the canonicalization keeps, and `textbuf` gained adopted and read-only buffers, which the lazy binding must leave alone (it runs after the `done` check, and an adopted non-nil slice is never replaced). Reading the `Slice` contract again showed one risk the design had not named: a bare buffer whose `Slice` escapes works today by accident and would break. R-3 now carries the census of those call sites (C-1 to C-11, converted before the `mustBeWritable` change) and the four searches that find them; taking it found item 6, the log ring that keeps a caller's message by reference.
