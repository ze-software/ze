# Spec: sla-1 -- SLA Plugin, Rolling Evaluator, and ICMP/HTTP/DNS Probers

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Adds a new active SLA probing plugin (`internal/plugins/sla/`) absent from the first release; no shipped behavior depends on it. |
| RFC gaps | - |
| Depends | - |
| Phase | 1 of 3 (`plan/post-release/features/spec-sla-0-umbrella.md`) |
| Handoff | - |
| Updated | 2026-12-17 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Create the `ze_sla`-gated SLA edge plugin (`internal/plugins/sla/`) that owns SLA profile and probe configuration, a pluggable prober registry, a single rolling-window SLA evaluator with hysteresis, three built-in probers (ICMP, HTTP, and DNS) capable of targeting any tunnel or interface, EventBus state-change publication plus snapshot RPCs, singular `show sla`, `show sla probe`, and `show sla profile` CLI commands, Prometheus metrics, and Stage 1 runtime `ze doctor` checks.

This is Phase 1 of `plan/post-release/features/spec-sla-0-umbrella.md`. It establishes the reusable SLA engine and EventBus/RPC contract consumed by STAMP (`spec-sla-2-stamp.md`, inside `internal/plugins/sla/stamp/`) and policy-routing dynamic path selection (`spec-sla-3-policy-routing.md`). Because no package outside `internal/plugins/sla/` imports `sla` in Go (consumers talk via EventBus and RPC), `sla` sits in `internal/plugins/sla/` per `docs/architecture/module-tiers.md`.

### Configuration Surface (`sla {}`)

| Path | Fields and constraints | Purpose |
|------|------------------------|---------|
| `sla profile <name>` | `max-latency` (uint32, units milliseconds, 1..60000, optional); `max-jitter` (uint32, units milliseconds, 1..60000, optional); `max-loss` (uint8, units percent, 0..100, default 5); `window-size` (uint16, 1..1000, default 20); `fail-count` (uint16, 1..100, default 3); `recover-count` (uint16, 1..100, default 5); `hold-down` (uint32, units seconds, 0..3600, default 30) | Reusable SLA threshold and hysteresis bundle |
| `sla probe <name>` | `enabled` (boolean, default true); `type` (enum `icmp`, `http`, `dns`; extended by Child 2 with `stamp`); `target` (string: IPv4/IPv6 for `icmp`, HTTP/HTTPS URL for `http`, IP/hostname for `dns`; non-IP hostnames for `http` and `dns` resolve exclusively via `(*sdk.Plugin).ResolveDNS`, never `/etc/resolv.conf`); `dns-query` (string, domain name to query, required when `type dns`); `dns-record-type` (enum `a`, `aaaa`, default `a`); `http-expected-status` (uint16, 100..599, default 200); `http-follow-redirects` (boolean, default false); `source-interface` (string, logical interface name, optional); `source-address` (`zt:ip-address`, optional); `interval` (uint32, units milliseconds, 100..60000, default 1000); `timeout` (uint32, units milliseconds, 50..30000, default 500, must be strictly less than `interval`); `dscp` (uint8 or DSCP name via `internal/core/dscp`, 0..63, default 0); `profile` (`leafref` to `../profile/name`, required) | Active probe instance bound to a tunnel/interface target and SLA profile |

### Evaluator State Machine and Hysteresis

| State | Meaning | Transition condition |
|-------|---------|----------------------|
| `init` | Probe started; fewer samples than needed to prove failure | Transitions to `healthy` once `recover-count` consecutive evaluations pass, or to `degraded`/`down` once `fail-count` consecutive evaluations fail |
| `healthy` | Rolling window meets all configured `max-latency`, `max-jitter`, and `max-loss` thresholds and packet loss is below 100% | Transitions to `degraded` after `fail-count` consecutive threshold breaches while still receiving replies, or to `down` after `fail-count` consecutive 100%-loss evaluations |
| `degraded` | Reachable (replies arriving) but breaching at least one SLA threshold | Transitions to `down` after `fail-count` consecutive 100%-loss evaluations; transitions to `healthy` after `recover-count` consecutive passing evaluations |
| `down` | Unreachable (100% loss over active window or send errors across `fail-count` intervals) | Transitions to `healthy` after `recover-count` consecutive passing evaluations, or to `degraded` if replies resume while still breaching a threshold |
| `disabled` | `enabled false` or administratively stopped | Emits no probes; transitions back to `init` when re-enabled |

Each sample records `SentAt`, `RTT`, `Lost`, and optional directional fields (`ForwardLossRatio`, `ReverseLossRatio`, `ForwardJitter`, `ReverseJitter`) populated by bidirectional probers (Child 2) and left unset by round-trip probers (ICMP/HTTP/DNS). Rolling jitter is computed using the standard exponential moving average over consecutive received samples: for each pair of consecutive non-lost samples with delay difference `D = |RTT_i - RTT_{i-1}|`, update `J = J + (D - J) / 16` (starting at `J = 0` on the first sample). Each state transition stamps `HoldDownUntil` (`now + profile.hold-down`) when recovering to `healthy`, allowing consumers to enforce preemption hold-down cleanly and deterministically.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - registration, `ze_<feature>` compile gates, and process boundary contracts
  → Constraint: every command, YANG module, doctor check, and prober type registers via `init()` or Stage 1 `sdk.Registration`, compiles out cleanly under `ze_sla`, and works identically whether `sla` runs internal or forked.
- [ ] `docs/architecture/diagnostics/active-probes.md` - single `probe.OpenICMP` socket constructor and privilege model
  → Constraint: ICMP sockets MUST open exclusively through the one constructor `internal/core/probe.OpenICMP` (extended with variadic `SocketOption`); never add a second ICMP constructor or call `net.ListenPacket` directly for ICMP.
- [ ] `docs/architecture/module-tiers.md` - edge plugin placement and `feature-gates.txt` compile-out boundaries
  → Constraint: because nothing outside `sla` imports it in Go, `sla` belongs in `internal/plugins/sla/` (not `internal/component/sla/`) and declares `ze_sla` in `feature-gates.txt`.
- [ ] `docs/architecture/doctor-and-health-checks.md` - plugin runtime vs config-phase doctor checks
  → Constraint: config-phase checks use `registry.DoctorCheckDef`; runtime checks (`SO_BINDTODEVICE` privilege, live unresolved `source-interface`) register in Stage 1 `sdk.Registration.DoctorChecks` and answer through `OnDoctorCheck` so they work internal and forked.
- [ ] `docs/architecture/iface/logical-name-resolution.md` - logical interface name resolution (`iface.Resolve`, `iface.Subscribe`, `iface.EnsureBackend`) and daemon-local selector table
  → Decision: add a `ConfigureSafe` engine operation `rpc.MethodIfaceResolve` (`ze-iface:resolve`, declared in `internal/component/iface/yang/`) in `internal/component/iface/cmd/` + `(*sdk.Plugin).ResolveInterface` in `pkg/plugin/sdk/` calling `iface.EnsureBackend()` then `iface.Resolve`/`iface.Addresses`, so both internal and forked `sla` resolve `os-name`/`mac/match`/VLAN logical interfaces identically during Stage 2 and runtime even without an explicit `interface {}` block; re-query on `internal/core/iface/events` link/address events and declare `StartAfter: []string{"interface"}`.
- [ ] `docs/architecture/api/process-protocol.md` - ConfigureSafe engine operations (`DirectBridge` + framed `MuxConn`) and Stage 1 grants
  → Constraint: register `ze-iface:resolve` with `pluginserver.EngineOperationConfigureSafe` matching `register_owned_devices.go` so `sla` calls it in Stage 2 `OnConfigure` and runtime over both transports; declare identical concrete `Sends` (`sla:state-change`, `resolve:dns`) and `Receives` (`interface:created`, `interface:up`, `interface:down`, `interface:addr-added`, `interface:addr-removed`) in both compiled `registry.Registration` and Stage 1 `sdk.Registration` (`CheckBusDeclarationsMatch`).
- [ ] `docs/architecture/resolve.md` - hub DNS resolver RPC (`resolve:dns`) and zero `/etc/resolv.conf` reads
  → Constraint: non-IP hostnames in HTTP URLs and DNS probe targets MUST resolve exclusively through a custom `DialContext` calling `(*sdk.Plugin).ResolveDNS` (mirroring `internal/plugins/addressgroup/fetch.go`), never Go's `net.DefaultResolver` or `/etc/resolv.conf`.
- [ ] `docs/architecture/core-design.md` - "Ze always starts" startup block exclusion
  → Constraint: register `config.RegisterServiceBlock("sla/probe[*]", "sla probe")`, `config.RegisterDefinitionBlock("sla/profile[*]", "sla profile")`, and `config.RegisterEntryTreeValidator` on `sla/probe[*]` (and `sla/profile[*]`) in `init()` so `LoadConfigForStart` validates each entry individually and excludes only the offending probe/profile at `ze start` while healthy sibling probes still serve.
- [ ] `docs/architecture/api/commands.md` - singular command paths, default `| limit` selectors, kebab-case keys, and structured row lists
  → Constraint: `show sla`, `show sla probe`, and `show sla profile` use singular names, row lists with `name` identity fields, default `| limit name` selectors, and lowercase kebab-case keys.

**Key insights:**
- Adding variadic `opts ...SocketOption` (`probe.WithDevice`, `probe.WithDSCP`) directly to `probe.OpenICMP` keeps one single ICMP constructor and preserves 100% source compatibility for `ping` and `traceroute`.
- Adding `probe.WriteICMPEcho(buf, off, typ, id, seq, data) int` in `internal/core/probe/icmp.go` (wrapped by `BuildICMPEcho`) lets the SLA ICMP prober write directly into pooled `internal/core/bufpool` buffers with zero hot-path allocations.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/core/probe/socket.go` - `OpenICMP` opens raw (`CAP_NET_RAW`) or unprivileged datagram ICMP sockets with `DFMode`, returning `*probe.Socket`; has no `SO_BINDTODEVICE` or DSCP/TOS options.
- [ ] `internal/core/probe/socket_linux.go` - installs Linux socket options (`IP_MTU_DISCOVER`, `IP_RECVERR`) via `syscall.RawConn.Control` and opens datagram ICMP via `listenDatagramICMP`.
- [ ] `internal/core/probe/icmp.go` - `BuildICMPEcho` allocates via `make([]byte, 8+len(data))` and `ParseEchoReply` parses replies; no caller-owned buffer writer `WriteICMPEcho` yet.
- [ ] `internal/component/bfd/transport/udp_linux.go` - sets `SO_BINDTODEVICE` and IP/IPv6 socket options on Linux with non-Linux stub counterpart.
- [ ] `internal/component/l2tp/cqm.go` - pre-allocated fixed-capacity `sampleRing` avoiding hot-path allocations.
- [ ] `internal/component/config/yang/reference_source.go` - `RegisterReferenceSource` for cross-module `ze:reference` commit validation and completion.
- [ ] `internal/component/iface/resolve.go`, `internal/component/iface/cmd/register_owned_devices.go`, and `internal/component/iface/yang/ze-iface-owned-api.yang` - daemon-local `globalResolver` (`iface.Resolve`, `iface.Addresses`, `iface.EnsureBackend`), `EngineOperationConfigureSafe` registration pattern, and engine-op YANG RPC declaration pattern.
- [ ] `pkg/plugin/rpc/owned_devices.go` and `pkg/plugin/sdk/sdk_owned_devices.go` - `engineOperationResult` helper serving owner-registered engine ops identically across `DirectBridge` and framed `MuxConn`.
- [ ] `internal/plugins/addressgroup/fetch.go`, `internal/component/config/service_blocks.go`, and `internal/component/config/tree_validators.go` - custom `DialContext` backed by `(*sdk.Plugin).ResolveDNS` (zero `/etc/resolv.conf` reads) and `config.RegisterServiceBlock`/`RegisterDefinitionBlock`/`RegisterEntryTreeValidator` per-entry startup exclusion.

**Behavior to preserve:**
- All existing callers of `probe.OpenICMP` and `probe.BuildICMPEcho` (`show ping`, `monitor ping`, `show traceroute`, `resolve ping`, `resolve traceroute`) keep identical call sites and behavior.
- Builds without `ze_sla` compile cleanly and refuse `sla {}` blocks as unknown.

**Behavior to change:**
- Extend `probe.OpenICMP` in `internal/core/probe/` with variadic `SocketOption` (`WithDevice`, `WithDSCP`) applied to both `openRawICMP` and `openDatagramICMP` on Linux (with explicit unsupported error off Linux when `WithDevice` is passed), and add buffer-first `probe.WriteICMPEcho(buf, off, ...)` with `BuildICMPEcho` delegating to it.
- Extend `internal/component/iface/cmd/`, `internal/component/iface/yang/`, `pkg/plugin/rpc/`, and `pkg/plugin/sdk/` with the YANG-declared `ConfigureSafe` engine operation `rpc.MethodIfaceResolve` (`ze-iface:resolve`) and `(*sdk.Plugin).ResolveInterface` calling `iface.EnsureBackend()` then daemon `iface.Resolve` and `iface.Addresses`.
- Add `internal/plugins/sla/` implementing config (registering `config.RegisterServiceBlock("sla/probe[*]", ...)`, `config.RegisterDefinitionBlock("sla/profile[*]", ...)`, and `config.RegisterEntryTreeValidator` on `sla/probe[*]`/`sla/profile[*]`), evaluator, prober registry, ICMP/HTTP/DNS probers (resolving non-IP HTTP/DNS hostnames strictly via `(*sdk.Plugin).ResolveDNS` with `Proxy: nil` and no `net.DefaultResolver` fallback), EventBus/RPC seam, singular `show sla` CLI commands, metrics, and config-phase + Stage 1 runtime doctor checks, declaring `StartAfter: []string{"interface"}` and identical concrete `Sends` (`sla:state-change`, `resolve:dns`) and `Receives` (`interface:created`, `interface:up`, `interface:down`, `interface:addr-added`, `interface:addr-removed`) in both compiled `registry.Registration` and Stage 1 `sdk.Registration`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Single ICMP probe socket constructor & codec | `internal/core/probe/socket.go` `OpenICMP`; `socket_linux.go` `setDFOptions`; `icmp.go` `BuildICMPEcho`, `ParseEchoReply` | Opens raw/datagram ICMP sockets and encodes/parses Echo Request/Reply | Extends: adds variadic `WithDevice`/`WithDSCP` options to `OpenICMP` and adds buffer-first `WriteICMPEcho` (wrapped by `BuildICMPEcho`) |
| Logical interface resolver & engine op | `internal/component/iface/resolve.go` `Resolve`, `Addresses`; `internal/component/iface/cmd/register_owned_devices.go`; `internal/component/iface/yang/ze-iface-owned-api.yang`; `internal/core/iface/events/` | Maps logical interface names (`os-name`, `mac/match`, VLAN units) to kernel `OsName`/`Ifindex` in the daemon process and emits kernel link/address events on EventBus | Extends: adds YANG-declared ConfigureSafe `rpc.MethodIfaceResolve` (`ze-iface:resolve`) calling `iface.EnsureBackend()` + `iface.Resolve`/`Addresses` and `(*sdk.Plugin).ResolveInterface` so both internal and forked plugins resolve logical selectors identically and re-query on `internal/core/iface/events` |
| Hub DNS resolver RPC (`resolve:dns`) | `pkg/plugin/sdk` `(*Plugin).ResolveDNS`; `internal/plugins/addressgroup/fetch.go` `newURLFetcher` | Resolves hostnames through Ze's hub DNS resolver without touching `/etc/resolv.conf` | Uses: HTTP and DNS probers resolve non-IP hostnames exclusively through a custom `DialContext` calling `(*sdk.Plugin).ResolveDNS` (never `net.DefaultResolver`) and declare `resolve:dns` in Stage 1 `Sends` |
| Startup service/definition block exclusion & entry validators | `internal/component/config/service_blocks.go` `RegisterServiceBlock`, `RegisterDefinitionBlock`; `internal/component/config/tree_validators.go` `RegisterEntryTreeValidator` | Runs per-entry tree validators during both strict validation and `LoadConfigForStart`, dropping only invalid registered entries at `ze start` and reporting them via log and `ze doctor` | Uses: `sla` registers `sla/probe[*]` (service block + entry tree validator checking `timeout < interval`, `dns-query`, HTTP/HTTPS URL, and `dscp`) and `sla/profile[*]` (definition block + entry tree validator) in `init()` so a bad probe is excluded individually while healthy sibling probes start |
| Core DSCP, clock, buffer pool, and taskguard | `internal/core/dscp`, `internal/core/clock`, `internal/core/bufpool`, `internal/core/taskguard` | Provide DSCP code parsing, injectable test clock, pooled buffers, and worker panic boundaries | Uses: reuses existing core primitives for DSCP, deterministic tests, zero-alloc ICMP echo buffers, and panic containment |
| EventBus typed events | `internal/core/events` `events.Register` | Publishes typed JSON-serializable events across internal and forked plugins | Uses: registers `(sla, state-change)` event so any internal or forked plugin subscribes cleanly |
| Reference source registry | `internal/component/config/yang/reference_source.go` `RegisterReferenceSource` | Drives editor completion and commit validation for `ze:reference` leaves | Uses: registers `"sla-probe"` reference source for `ze_sla && ze_policyroute` consumers |
| Stage 1 plugin doctor checks & diagnostic codes | `docs/architecture/doctor-and-health-checks.md` (`sdk.Registration.DoctorChecks`, `OnDoctorCheck`); `internal/core/diagnostic` | Runs plugin runtime doctor checks in the plugin's own process (internal and forked) | Uses: registers runtime checks via Stage 1 `DoctorChecks`/`OnDoctorCheck` and config-phase checks via `registry.DoctorCheckDef` |
| Metrics registry | `internal/core/metrics` | Injects Prometheus counters, gauges, and histograms via `ConfigureMetrics` | Uses: registers `ze_sla_*` metrics |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the platform door every spec reads | "Every plugin, ours included, runs either internal (a goroutine in the daemon) or external (a forked subprocess that talks only over TLS and RPC)." | agrees | `sla` uses EventBus `(sla, state-change)`, RPC snapshots, Stage 1 `DoctorChecks`/`OnDoctorCheck`, ConfigureSafe `rpc.MethodIfaceResolve` (`(*sdk.Plugin).ResolveInterface`) for logical interface resolution in both placements, and `internal/core/iface/events` for link/address rebinding |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the platform door every spec reads | "Where a package lives follows dependency direction" | agrees | Nothing outside `sla` imports it in Go, so it lives in `internal/plugins/sla/` (edge plugin) gated by `ze_sla` |
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | the platform door every spec reads | "A long-lived worker on a channel, never one per event" | agrees | Each active probe runs one long-lived worker goroutine tied to a ticker/cancel channel; no per-packet goroutines |
| `docs/architecture/diagnostics/active-probes.md` | No shelling out | `internal/core/probe` | "Every prober opens its ICMP socket through one constructor, `probe.OpenICMP` in `internal/core/probe/socket.go`" | agrees | `sla/prober/icmp` calls the single `probe.OpenICMP` constructor (extended with variadic `SocketOption`), adding no second constructor |
| `docs/architecture/diagnostics/active-probes.md` | Bounds and privileges | `internal/core/probe` | "When both kinds are refused, the error carries both refusals and names both fixes, `CAP_NET_RAW` and `net.ipv4.ping_group_range`." | agrees | Extending `OpenICMP` with variadic options preserves the raw-to-datagram fallback and refusal messaging unchanged |
| `standards/rfc/short/rfc792.md` | Compliance Checklist | `internal/core/probe` | "[RFC792-Echo-1] [MUST] Type 8 for echo message; 0 for echo reply message." | agrees | SLA ICMP prober uses `probe.WriteICMPEcho` (wrapped by `BuildICMPEcho`) and `probe.ParseEchoReply`, preserving RFC 792 Echo encoding and matching |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "The pipe wins: a command path names the subject and stops" | agrees | `show sla`, `show sla probe`, and `show sla profile` name subjects and use pipe operations for filtering and formatting |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "Every pipe operation has a generic implementation that works on any answer." | agrees | SLA commands never replace formatting, paging, save, or log pipes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "reserve storage for its restart marker before it is needed" | agrees | BGP graceful restart markers are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "a list holding a single object renders vertically as key-value rows" | agrees | `show sla probe` and `show sla profile` return row lists rendered by the shared table/text renderer |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | BGP commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "no `request interface` command" | agrees | No interface mutation commands are added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "they change the machine's state directly, in place of the Unix commands" | agrees | Shell `ze interface` commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "Each operational subject owns one rich, logically nested data tree." | agrees | `show sla` answers the SLA subject tree; `show sla probe` and `show sla profile` return their row lists |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | No path-baked `status`/`summary`/`detail` subcommands are added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Structured output formats keep fixed schemas independent of screen width |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Every `show sla` list returns row objects carrying a `name` field, never identity-keyed maps |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | BGP peer-row commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | BGP route rows are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show sla probe` and `show sla profile` each declare `name` as their single default `\| limit` selector |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "When the one word typed after a command names a view that command registers" | agrees | Registered SLA pipe views follow child -> view -> default-selector resolution |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "A word left over after a command's declared grammar" | agrees | SLA handlers read declared pipes only and rely on the dispatcher for leftover-word refusals |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | `\| limit name` and `\| limit type` on `show sla probe` and `\| limit name` on `show sla profile` declare their value types |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key" | agrees | BGP family limits are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No legacy spelling aliases exist |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | `show sla` views never clash with child commands `probe`, `profile`, or `reflector` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "A configured object whose name is the word of a child command" | agrees | SLA probe/profile names follow the shared derived child-command warning mechanism |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "The one word typed after `show bgp rib` is an IP form" | agrees | `show bgp rib` and `show rib` are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | `\| limit` runs pre-processing before any view on `show sla*` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Singular command paths: `show sla`, `show sla probe`, `show sla profile` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | `show sla probe` and `show sla profile` return row arrays directly |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "`show bgp \| summary` answers the BGP summary" | agrees | BGP summary is untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | BGP summary state cell is untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | Probe rows and transition records use `name` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | All `show sla` JSON keys and displayed table headings are lowercase kebab-case with no display-only heading override |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | `sla` registers its YANG schemas and `"sla-probe"` reference source statically in query/validate mode without starting probe loops |
| `docs/architecture/address-group-owner.md` | Design decisions | `pkg/plugin/rpc` | "Replace `firewall domain-group` with an address group" | agrees | No domain-group concept is added |
| `docs/architecture/address-group-owner.md` | Design decisions | `pkg/plugin/rpc` | "Move the bounded change log for sourced address groups" | agrees | Sourced address-group history in `statestore` is untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface/cmd` | "`ze init` claims every discovered device by default, including the ones another program owns." | agrees | `ze init` device discovery is untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface/cmd` | "`ze init --confirm` takes only an explicit answer:" | agrees | `ze init --confirm` prompting is untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface/cmd` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | `ze-iface:resolve` is a read-only engine lookup; no `request interface` mutation command or RPC is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface/cmd`, `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | `ze-iface:resolve` declares a read-only `BusExemptReason`; `sla` registers all Stage 1 `Sends` and `Receives` declarations |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | `(sla, state-change)` and `internal/core/iface/events` use lossless EventBus delivery |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Optional-plugin boot failure handling is untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | ExaBGP `AS_SET` grants are untouched; no new wire privilege grant is added |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Data-plane mismatch rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Data-plane mismatch verdicts are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | VPP firewall verifier is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | No data-plane selector names are added or changed |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | BGP export next-hop rewriting is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | BGP policy statements are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | `pkg/plugin/rpc.FilterInsertion` is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Within an export chain, explicit next-hop sets" | agrees | BGP export next-hop provenance is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains." | agrees | BGP next-hop attributes are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | BGP originated-route next-hop rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Every automatic filter-chain member Ze inserts" | agrees | Implied filter-chain display is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/sdk` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | `sla` registers `sla/probe[*]` (`RegisterServiceBlock` + `RegisterEntryTreeValidator`) and `sla/profile[*]` (`RegisterDefinitionBlock` + `RegisterEntryTreeValidator`), so `LoadConfigForStart` excludes only invalid probes/profiles and reports them via log and `ze doctor` while healthy sibling probes serve |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/sdk` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Startup vs commit mismatch handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/sdk` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | `sla` is an additional service and does not hold the boot |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/sdk` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Existing plugin failure handling is preserved |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/sdk` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Existing boot failure handling is preserved |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/sdk` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above. Configuration apply order is independent of process startup." | agrees | `sla` uses existing plugin failure handling and config apply ordering |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | BGP reactor locking is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | BGP peer validation is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP peer retry logic is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Firewall address leaf-lists are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model rather than bypassing system-RIB arbitration on `(mpls-fib, entry)`" | agrees | MPLS ingress is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Ze provides the built-in `admin` and `read-only` authorization profiles that `docs/guide/authorization.md` promises" | agrees | Built-in authorization profiles are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | BGP prefix-lists are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why" | agrees | `\| implied` formatting is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike" | agrees | `sla` registers identical concrete `Sends` (`sla:state-change`, `resolve:dns`) and `Receives` (`interface:created`, `interface:up`, `interface:down`, `interface:addr-added`, `interface:addr-removed`) in both compiled `registry.Registration` and Stage 1 `sdk.Registration` |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them." | agrees | Bus `send > to` semantics are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Bus `receive > from` semantics are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | Bus allow-list enforcement is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | Bus filter compilation is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner." | agrees | No exclusive-role arbitration is added |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Bus effective-filter display is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all non-loopback listeners." | agrees | gNMI TLS rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | BGP RIB distribution controls are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "An origin NLRI that carries an explicit `path-information` (Path Identifier 0 included) goes to a destination peer on the direct rail" | agrees | BGP ADD-PATH direct rail is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "The dissemination role graph is compiled once per input generation" | agrees | Dissemination role graph compilation is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot." | agrees | API config session delta commits are untouched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `pkg/plugin/rpc` | "The RIB owes no order between different prefixes it sends together" | agrees | BGP RIB output ordering is untouched |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/iface/cmd` | "Ze itself never reads or uses `resolv.conf` on any platform: it obtains DNS servers exclusively from configured `name-server` entries and dynamically learned sources" | agrees | HTTP and DNS probers dial IP literals directly and resolve any non-IP hostname strictly via `(*sdk.Plugin).ResolveDNS` (`resolve:dns`), with `Proxy: nil` and no `net.DefaultResolver` or `/etc/resolv.conf` reads |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `pkg/plugin/rpc` | "The RIB code the reactor code are based on the same commit compile and therefore the families implemented are the same in both side" | agrees | RIB/reactor address-family parity is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "An install of Ze that is not a package lives under /usr/local, as the Filesystem Hierarchy Standard says, and several versions are installed side by side." | agrees | Installation layout is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The launcher runs the latest installed version, unless an environment variable set in the shell that runs it names another of the installed versions." | agrees | Launcher version selection is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Systemd unit launcher invocation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "Old versions are kept: installing a version removes no other. The ze script provides the uninstall, as ./le does." | agrees | Version install/uninstall lifecycle is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The version commands take the spelling the CLI grammar requires (ai/rules/cli.md)" | agrees | Version commands are untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed" | agrees | Packaging layout is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "Ze does not require root to run. It runs as the ze user, provided the capabilities its programs need are available" | agrees | `sla` runs non-root with `CAP_NET_RAW` (or datagram ICMP fallback) and reports missing capabilities via `ze doctor` |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "A first-release version directory holds ze alone: the VPP folder beside ze" | agrees | Packaging version directory layout is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Systemd unit module-loading pre-step is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | New `sla` and `ze-iface-owned-api` YANG declarations compile through the standard `./le yang glue` cache manifest |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | Only `.yang` sources are tracked in git; generated glue stays in the ignored build cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays or confirmation prompts" | agrees | Interactive CLI keybindings are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration. The YANG node that holds them MUST be defined by X's module, attached to the client's tree by `augment`, and MUST NOT exist in a binary that does not carry X." | agrees | `sla {}` owns its own YANG config root under `ze_sla` and adds no client-side settings to unrelated modules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD into BFD's compound-gated augment (`ze_bgp && ze_bfd`)." | agrees | BFD BGP augments are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD clients on the BGP form `bfd { profile <name>; }`" | agrees | BFD client grammar is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Config editor session adoption is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "The adoption offer is by identity (account and origin)." | agrees | Config editor session adoption identity is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "Adopting requires the `config set` permission, the one typing the same changes needs" | agrees | Config editor session permissions are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "Only the sessions of the same user and the same origin are offered for adoption or can be adopted." | agrees | Config editor session scoping is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "The config editor's session verbs are verb first: `show sessions` lists the editing sessions" | agrees | Config editor session verbs are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "The allow and deny source lists of a service are checked by the service itself, on the connection or datagram it receives." | agrees | Child 1 defines outbound probers only; future Child 2 reflector checks `policy:source-access` on its own UDP socket |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists, and the firewall enforces them" | agrees | WireGuard firewall source lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | No named address list is added beside `policy address-group` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit, and the refusal carries the fix." | agrees | Blocking-rule empty-group refusals are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Address-list `none` semantics are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Blocking-rule literal `[ none ]` handling is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | Blocking-rule group-holding-`none` handling is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own" | agrees | Policy group ownership is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "An address group names each source of its members by the form of its entries: `cidr [ ... ]` holds prefixes and bare host addresses" | agrees | `policy address-group` schema is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "A list may name a defined empty group alongside other members." | agrees | Mixed empty-group list resolution is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`." | agrees | Policy group names and schemas are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | Family compatibility checks are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Shared `sourceaccess` LPM precedence is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "Equal-length matches on both service lists deny access. This applies to literals and expanded groups alike." | agrees | Shared `sourceaccess` tie-break is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | Management lockout protection is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | `policy` root startup pruning protection is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies." | agrees | IPsec bypass/discard policies are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Address group source exclusivity is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Address group `url` handling is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Address group `invert` modifier is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`. Refuse inversion on an empty placeholder or explicit `none`." | agrees | Address group `invert` validation is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface/yang` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups at commit" | agrees | Dynamic address group `invert` refusal is untouched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config enters via `sla {}` YANG tree during startup (`OnConfigure`) and transactional reload (`OnConfigVerify` / `OnConfigApply` / `OnConfigRollback`).
- Operator inspection enters via `show sla`, `show sla probe` (with default `| limit name <name>`), and `show sla profile` (with default `| limit name <name>`).

### Transformation Path
1. `config.RegisterEntryTreeValidator` on `sla/probe[*]` and `sla/profile[*]` validates cross-leaf rules (`timeout < interval`, required `dns-query` for `type dns`, valid HTTP/HTTPS URL for `type http`, `dscp` range) during both `ze config validate`/commit and `LoadConfigForStart` (excluding only offending entries at `ze start`); `OnConfigVerify` runs the same validation and stages candidate state for reload.
2. Reconciler diffs running probes against staged config: unchanged probes stay untouched, removed probes stop cleanly, added or changed probes resolve `source-interface` through `p.ResolveInterface` (`rpc.MethodIfaceResolve`, backed by daemon `iface.Resolve`/`iface.Addresses` in both internal and forked modes), re-resolve on `internal/core/iface/events` link/address events, and start one long-lived worker per probe.
3. Each probe worker invokes its registered prober (`icmp`, `http`, `dns`, or later `stamp`) on its ticker with a context bounded by `timeout`, producing a `Sample` value; ICMP writes into a pooled buffer via `probe.WriteICMPEcho`, and HTTP/DNS resolve any non-IP hostname strictly via `(*sdk.Plugin).ResolveDNS` (`resolve:dns`) inside a custom `DialContext` before dialing the resolved IP literal with `SO_BINDTODEVICE` and DSCP.
4. The probe's evaluator appends `Sample` into its fixed-capacity ring buffer (no allocation), recalculates rolling loss %, average/max RTT, and EWMA jitter (`J = J + (|D| - J) / 16`), advances the hysteresis FSM, and updates Prometheus gauges/histograms.
5. Whenever the evaluated state changes (or `HoldDownUntil` changes), the engine emits `(sla, state-change)` on the EventBus carrying probe `name`, `state`, metrics snapshot, transition timestamp, and `hold-down-until`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config engine ↔ `sla` plugin | Five-stage verify/apply/rollback transaction over SDK | No |
| `sla` plugin ↔ `internal/core/probe` | Direct Go library call (`probe.OpenICMP` with variadic options, `WriteICMPEcho`, `ParseEchoReply`) | No |
| `sla` plugin ↔ `iface` component | ConfigureSafe engine op `rpc.MethodIfaceResolve` (`(*sdk.Plugin).ResolveInterface`) + `internal/core/iface/events` EventBus in both internal and forked placements (`StartAfter: ["interface"]`) | No |
| `sla` plugin ↔ EventBus consumers | Typed event `(sla, state-change)` (`events.Register`) and `ze-sla:show-probe` RPC | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/core/probe`, `internal/component/ping`, and `internal/component/traceroute` for `OpenICMP` and `BuildICMPEcho` (`rg -n "OpenICMP|BuildICMPEcho" internal/`). Existing callers are `internal/component/ping/cmd/` and `internal/component/traceroute/cmd/`, plus `internal/core/probe/` tests. No wire format changes for ICMP echo packets; `OpenICMP` gains variadic `SocketOption` parameters (source-compatible with all existing 4-argument calls) and `BuildICMPEcho` delegates to new `WriteICMPEcho`. The `(sla, state-change)` EventBus event and `ze-sla:*` RPCs are new.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| ICMP Echo Request/Reply | writer | `internal/core/probe/icmp.go` `WriteICMPEcho`, `BuildICMPEcho`; `internal/plugins/sla/prober/icmp` (new) | Existing callers in `ping` and `traceroute` call `OpenICMP` and `BuildICMPEcho` unchanged | Preserve exact wire bytes and existing call signatures; add variadic options on `OpenICMP` and pooled-buffer `WriteICMPEcho` |
| ICMP Echo Request/Reply | reader | `internal/core/probe/icmp.go` `ParseEchoReply`; remote ICMP targets | Existing `ping`/`traceroute` readers unchanged; new SLA ICMP prober uses `ParseEchoReply` | Preserve exact wire parsing |
| EventBus `(sla, state-change)` | writer | `internal/plugins/sla/events.go` (new) | Registered via `events.Register` | New additive event |
| EventBus `(sla, state-change)` | reader | `internal/plugins/policyroute/` (Child 3) and any external/third-party plugin subscribing to `(sla, state-change)` | Child 3 subscribes via SDK EventBus | New additive consumer contract |
| Engine op `ze-iface:resolve` (`rpc.MethodIfaceResolve`) | writer | `pkg/plugin/sdk/sdk_iface_resolve.go` `(*Plugin).ResolveInterface` (new), called by `internal/plugins/sla/` and `internal/plugins/policyroute/` (Child 3) | Follows `sdk_owned_devices.go` `engineOperationResult` pattern | New additive ConfigureSafe engine operation |
| Engine op `ze-iface:resolve` (`rpc.MethodIfaceResolve`) | reader | `internal/component/iface/cmd/register_resolve.go` `ifaceResolveHandler` (new), declared in `internal/component/iface/yang/ze-iface-owned-api.yang` | Calls `iface.EnsureBackend()`, `iface.Resolve`, and `iface.Addresses` | New additive ConfigureSafe engine operation |
| RPC `ze-sla:show`, `ze-sla:show-probe`, `ze-sla:show-profile` | writer | `internal/plugins/sla/cmd/` (new) | Standard YANG `ze:command` + RPC registration | New additive command surface |
| RPC `ze-sla:show`, `ze-sla:show-probe`, `ze-sla:show-profile` | reader | CLI/SSH/REST/gRPC/Web/MCP dispatcher and `internal/plugins/policyroute/` (Child 3 snapshot sync) | Consumed through standard command registry and RPC client | New additive consumers |

### Integration Points
- `feature-gates.txt` - register `ze_sla internal/plugins/sla` (default-on in `ZE_FEATURES`, dropped in bare `ze_core`).
- `internal/core/probe` - extend `OpenICMP` with variadic `SocketOption` (`WithDevice`, `WithDSCP`) and add `WriteICMPEcho`.
- `internal/component/iface/cmd`, `internal/component/iface/yang`, `pkg/plugin/rpc`, `pkg/plugin/sdk` - add YANG-declared ConfigureSafe `rpc.MethodIfaceResolve` (`ze-iface:resolve`) calling `iface.EnsureBackend()` + `iface.Resolve`/`Addresses` and `(*sdk.Plugin).ResolveInterface`.
- `internal/component/config` - `sla` registers `config.RegisterServiceBlock("sla/probe[*]", ...)`, `config.RegisterDefinitionBlock("sla/profile[*]", ...)`, and `config.RegisterEntryTreeValidator` on `sla/probe[*]`/`sla/profile[*]` in `init()`, plus `"sla-probe"` via `yang.RegisterReferenceSource`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | ICMP probes go through `probe.OpenICMP`; HTTP/DNS probes bind via resolved `iface` device/address; state flows through evaluator -> EventBus/RPC |
| No unintended coupling (components stay isolated) | Yes | `sla` is an edge plugin (`internal/plugins/sla/`) importing only core leaves, `config`, `plugin`, and `pkg/plugin/sdk` (no direct import of `internal/component/iface`); `iface` exposes generic logical-name resolution via `ze-iface:resolve` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `probe.OpenICMP`, daemon `iface.Resolve` (through `ze-iface:resolve`), `core/dscp`, `core/clock`, `core/bufpool`, `events.Register`, `diagnostic`, and `metrics` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Fixed-capacity pre-allocated sample rings per probe; ICMP echo writes into `internal/core/bufpool` buffers via `probe.WriteICMPEcho` |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Prober types register via `sla/prober.Register`; plugin, YANG, Stage 1 doctor checks, and RPCs register via `init()` / Stage 1 |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Checked `internal/component/plugin/all` (generated), `internal/component/config/validators_register.go` (not edited; uses `RegisterReferenceSource`), `internal/component/doctor` (registry/Stage 1 driven) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `SO_BINDTODEVICE` works on Linux tunnel interfaces (`xfrm`, `wireguard`, `gre`, `ppp`, `veth`) under `CAP_NET_RAW` | `internal/component/bfd/transport/udp_linux.go` uses `SO_BINDTODEVICE` on Linux | Unprivileged daemon without `CAP_NET_RAW` cannot bind device; Stage 1 runtime doctor check reports it clearly | Linux netns integration test in `internal/core/probe` and `internal/plugins/sla` | unvalidated |
| A-2 | HTTP and DNS probes can resolve non-IP hostnames via `(*sdk.Plugin).ResolveDNS` (`resolve:dns`) and bind outgoing TCP/UDP sockets to `source-interface` via `net.Dialer.Control` (`SO_BINDTODEVICE`) and `source-address` | `internal/plugins/addressgroup/fetch.go` (`newURLFetcher` custom `DialContext`) + standard Go `net.Dialer.Control` on Linux | Without custom `DialContext`, Go's `net.DefaultResolver` would read `/etc/resolv.conf` (violating `docs/architecture/resolve.md`); without `SO_BINDTODEVICE`, SaaS probes would follow the main routing table | `TestHTTPAndDNSProberResolveViaHubDNSNeverResolvConf` and Linux netns two-WAN integration test | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Unbounded HTTP response body or redirect chain consumes memory or hangs a probe worker | Probe timeouts or memory growth | Cap response body read (4 KiB), disable redirects unless `http-follow-redirects true` (max 3 hops), and enforce `timeout < interval` via context deadline |
| R-2 | Interface flap or deletion leaves a probe stuck on a dead file descriptor | Repeated `ENODEV` errors in probe log | Subscribe to `internal/core/iface/events` EventBus (`created`, `up`, `down`, `addr-added`, `addr-removed`), re-query `p.ResolveInterface` on events, count send errors as lost samples so failover triggers promptly, and reopen/rebind socket when the interface returns |
| R-3 | Reloading unrelated `sla` probes disrupts healthy probes and resets their rolling windows | Spurious `init` transitions on config reload | Reconcile probes by diff: preserve running worker and sample ring when a probe's resolved config and profile are unchanged |
| R-4 | Panic in HTTP/DNS/ICMP parser crashes the daemon or forked plugin | Plugin restart | Wrap every probe worker loop in `taskguard` matching `internal/component/bfd` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Only active SLA probes and `show sla` output; builds without `ze_sla` and configs without `sla {}` are unaffected. |
| How is it reverted? | Single commit revert removing `internal/plugins/sla/`, `ze_sla` gate row, and `probe.OpenICMP` variadic options / `WriteICMPEcho`. |
| Who else touches this path? | `internal/core/probe/` is shared with `ping` and `traceroute`; existing 4-argument `OpenICMP` calls and `BuildICMPEcho` remain source-compatible. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `sla {}` config via daemon startup/reload (internal and forked) | → | `sla` plugin `OnConfigure`/`OnConfigApply` -> reconciler -> ICMP/HTTP/DNS prober -> evaluator -> EventBus `(sla, state-change)` | `TestSLAWiringConfigToStateChangeEvent` |
| `show sla`, `show sla probe`, `show sla profile` | → | `internal/plugins/sla/cmd` RPC handler -> evaluator snapshot | `TestSLAWiringShowCommands` |
| `ze:reference "sla-probe"` commit check | → | `internal/plugins/sla` reference source registration | `TestSLAProbeReferenceSource` |
| `sla` plugin ↔ daemon `iface.Resolve` across process boundary | → | `(*sdk.Plugin).ResolveInterface` -> `rpc.MethodIfaceResolve` -> `iface.EnsureBackend()` + daemon `globalResolver` (`os-name`, `mac/match`, VLAN unit) | `TestSLAForkedInterfaceResolution` |
| Invalid `sla` probe/profile at `ze start` | → | `config.RegisterServiceBlock("sla/probe[*]")` / `RegisterDefinitionBlock("sla/profile[*]")` + `RegisterEntryTreeValidator` -> `LoadConfigForStart` per-entry exclusion + doctor finding while valid sibling probes start | `TestSLAStartupExclusionForBadProbeAndProfile` |
| `show doctor` against running `sla` plugin | → | Stage 1 `sdk.Registration.DoctorChecks` -> `OnDoctorCheck` | `TestSLARuntimeDoctorCallback` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Valid `sla {}` config declaring a profile and ICMP, HTTP, and DNS probes | Config validates, commits, starts one long-lived worker per enabled probe, and `show sla probe` returns each probe's `name`, `type`, `target`, `source-interface`, `state`, rolling RTT, jitter, loss %, and transition count | Disabled probes (`enabled false`) remain listed with state `disabled` and emit zero packets |
| AC-2 | Probe replies exceed `max-latency`, `max-jitter`, or `max-loss` for `fail-count` consecutive evaluations, then recover for `recover-count` consecutive evaluations | Evaluator transitions `healthy` -> `degraded` (or `down` at 100% loss), emits `(sla, state-change)` on each transition, and on recovery back to `healthy` populates `hold-down-until = transition_time + profile.hold-down` | Brief single-sample spikes below `fail-count` stay `healthy` by design to prevent flapping |
| AC-3 | ICMP, HTTP, or DNS probe configured with `source-interface` on a multi-interface Linux namespace | Outgoing probe packets leave strictly via the resolved kernel device (even when the main table prefers another interface) and carry the configured DSCP value in the IP header; ICMP uses `probe.OpenICMP` with `WithDevice`/`WithDSCP` and `probe.WriteICMPEcho` | Off Linux, configuring `source-interface` returns an explicit unsupported error rather than silently ignoring the bind |
| AC-4 | Invalid config (`timeout >= interval`, missing `dns-query` on `type dns`, non-HTTP(S) URL on `type http`, unknown `profile`, `dscp > 63`) | Commit and `ze config validate` refuse with an `opererr` message naming the offending leaf, why, and the fix command | None; invalid probe configuration must fail closed at verify |
| AC-5 | Config reload modifies one probe while leaving a second probe unchanged | The modified probe restarts with its new settings while the unchanged probe retains its rolling sample ring and state without resetting to `init` | None; unchanged probes must not flap on unrelated edits |
| AC-6 | `sla` runs as a forked external plugin subprocess with selector-aliased (`os-name`/`mac/match`) or VLAN `source-interface` | Resolves logical `source-interface` via ConfigureSafe `rpc.MethodIfaceResolve` (`(*sdk.Plugin).ResolveInterface`) during Stage 2 and runtime, re-resolves on `internal/core/iface/events`, answers Stage 1 `OnDoctorCheck` runtime checks, and emits `(sla, state-change)` identically to internal mode | None; process-boundary parity is mandatory |
| AC-7 | Build compiled without `ze_sla` | Binary compiles cleanly and rejects any `sla {}` configuration block as unknown | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures ICMP, HTTP, and DNS probes bound to interfaces and runs `show sla probe` | YANG -> `sla` reconciler -> prober workers -> evaluator -> RPC -> CLI/JSON table | `test/plugin/sla-probers-basic.ci` |
| 2 | Observes Prometheus `/metrics` while a probe degrades and recovers | Evaluator -> `ze_sla_*` metrics registry -> `/metrics` | `TestSLAMetricsReflectTransitions` |
| 3 | Runs `show doctor` on a host lacking `CAP_NET_RAW` with `source-interface` configured | `show doctor` -> Stage 1 `OnDoctorCheck` -> `doctor-sla-bind-device` diagnostic with fix | `TestSLARuntimeDoctorCallback` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEvaluatorRollingWindowAndJitter` | Fixed ring buffer, loss %, avg/max RTT, EWMA jitter (`J = J + (\|D\| - J)/16`), zero hot-path allocations | |
| `TestEvaluatorHysteresisAndHoldDown` | `init`/`healthy`/`degraded`/`down` transitions, `fail-count`, `recover-count`, `hold-down-until` | |
| `TestProberRegistryDiscovery` | Prober registration via `init()`, duplicate refusal, unknown type refusal | |
| `TestWriteICMPEchoZeroAlloc` | `probe.WriteICMPEcho` matches `BuildICMPEcho` bytes with zero allocations into pooled buffer | |
| `TestHTTPProberStatusAndBodyCap` | Expected status matching, redirect default-off, `Proxy: nil`, 4 KiB body cap, timeout handling | |
| `TestDNSProberQueryAndTimeout` | A/AAAA DNS wire query over bound UDP socket, RCODE validation, timeout counting | |
| `TestHTTPAndDNSProberResolveViaHubDNSNeverResolvConf` | Non-IP HTTP URL and DNS hostnames resolve strictly through `(*sdk.Plugin).ResolveDNS` (`resolve:dns`), never `net.DefaultResolver` / `/etc/resolv.conf` | |
| `TestSLAStartupExclusionForBadProbeAndProfile` | Invalid `sla probe` (`timeout >= interval`, missing `dns-query`, bad URL) or `sla profile` excluded individually at `ze start` via `RegisterServiceBlock`/`RegisterDefinitionBlock`/`RegisterEntryTreeValidator` with doctor finding while valid sibling probes still start | |
| `TestReconcilerPreservesUnchangedProbes` | Diff-based reload preserves rolling ring of unchanged probes | |
| `TestSLAConfigValidationRefusals` | `opererr` refusals for invalid timeout/interval, missing `dns-query`, bad URL, bad profile | |
| `TestSLAWiringConfigToStateChangeEvent` | End-to-end config -> mock prober -> evaluator -> EventBus `(sla, state-change)` | |
| `TestSLAWiringShowCommands` | `show sla`, `show sla probe`, `show sla profile` output shapes, default selectors, and pipes | |
| `TestSLARuntimeDoctorCallback` | Stage 1 `DoctorChecks`/`OnDoctorCheck` and registered diagnostic codes with `Fix` (internal and forked) | |
| `TestSLAForkedInterfaceResolution` | Forked `!p.IsInternal()` path resolves `os-name`/`mac/match`/VLAN logical interfaces via `rpc.MethodIfaceResolve` during Stage 2 and re-resolves on `internal/core/iface/events` | |
| `TestOpenICMPDeviceAndDSCPLinux` | Linux netns proof that `probe.OpenICMP(..., WithDevice, WithDSCP)` applies `SO_BINDTODEVICE` and DSCP | |
| `TestHTTPAndDNSProberSourceInterfaceLinux` | Linux netns two-interface proof that HTTP/DNS probes egress the bound `source-interface` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `max-latency` | 1..60000 | 1, 60000 | 0 | 60001 |
| `max-jitter` | 1..60000 | 1, 60000 | 0 | 60001 |
| `max-loss` | 0..100 | 0, 100 | N/A (uint8) | 101 |
| `window-size` | 1..1000 | 1, 1000 | 0 | 1001 |
| `fail-count` | 1..100 | 1, 100 | 0 | 101 |
| `recover-count` | 1..100 | 1, 100 | 0 | 101 |
| `hold-down` | 0..3600 | 0, 3600 | N/A (uint32) | 3601 |
| `interval` | 100..60000 | 100, 60000 | 99 | 60001 |
| `timeout` | 50..30000 (< `interval`) | 50, `interval-1` | 49 | `interval`, 30001 |
| `dscp` | 0..63 | 0, 63 | N/A (uint8) | 64 |
| `http-expected-status` | 100..599 | 100, 599 | 99 | 600 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `sla-config-parse` | `test/parse/sla-config-parse.ci` | Valid `sla` profiles and ICMP/HTTP/DNS probes parse; invalid combinations refused with fix | |
| `sla-probers-basic` | `test/plugin/sla-probers-basic.ci` | Live daemon runs ICMP/HTTP/DNS probes against local test responders and answers `show sla`, `show sla probe \| limit name`, and `show sla profile` | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A (Child 1 uses standard ICMP Echo, HTTP, and DNS client queries; RFC 8762 wire interop is owned by Child 2 `spec-sla-2-stamp.md`) | — | — | — | |

## Subsystems changed

- `internal/core/probe` - extend `OpenICMP` with variadic `SocketOption` (`WithDevice`, `WithDSCP`, applied to both raw and datagram ICMP sockets on Linux with non-Linux stubs) and add buffer-first `WriteICMPEcho` (wrapped by `BuildICMPEcho`)
- `internal/component/iface/cmd` - register ConfigureSafe `rpc.MethodIfaceResolve` (`ze-iface:resolve`) calling `iface.EnsureBackend()` then daemon `iface.Resolve` and `iface.Addresses`
- `internal/component/iface/yang` - declare `rpc resolve` (`ze:method "ze-iface:resolve"`) in `ze-iface-owned-api.yang`
- `pkg/plugin/rpc` - declare `MethodIfaceResolve`, `IfaceResolveInput`, `IfaceResolveOutput`, and `IfaceAddr`
- `pkg/plugin/sdk` - add `(*Plugin).ResolveInterface` over `engineOperationResult`
- `internal/plugins/sla` - new `ze_sla`-gated edge plugin: YANG config/command/API schemas, service/definition block registrations (`sla/probe[*]`, `sla/profile[*]`), prober registry, rolling-window hysteresis evaluator, ICMP/HTTP/DNS probers (using `ResolveDNS` for non-IP hostnames), EventBus `(sla, state-change)`, singular `show sla` RPCs, Prometheus `ze_sla_*` metrics, and config-phase + Stage 1 runtime doctor checks

### Integration Checklist

| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/sla/yang/ze-sla-conf.yang`, `ze-sla-api.yang`, `ze-sla-cmd.yang`, and `rpc resolve` in `internal/component/iface/yang/ze-iface-owned-api.yang` |
| YANG validation constraints | Yes | `range`, `enumeration`, `units`, `leafref`, `ze:help`, and `description` on every node |
| YANG custom validators | Yes | `RegisterReferenceSource("sla-probe", ...)` in `internal/plugins/sla/register.go` |
| CLI commands/flags | Yes | `show sla`, `show sla probe`, `show sla profile` via YANG RPCs |
| CLI grammar (keyword before value) | Yes | Singular paths with default `\| limit name <name>` selector (`show sla probe wan1` rewrites to `show sla probe \| limit name wan1`) |
| Editor autocomplete | Yes | Automatic from YANG enums, `leafref`, and `ze:reference` |
| Functional test for new RPC/API | Yes | `test/parse/sla-config-parse.ci`, `test/plugin/sla-probers-basic.ci` |
| Pipe completeness | Yes | Registered command shapes (`ShapeTab`) routed through standard pipes |
| Env var registration | No | All operator settings live in YANG `sla {}` |
| Doctor check for runtime dependencies | Yes | Runtime checks registered via Stage 1 `sdk.Registration.DoctorChecks` / `OnDoctorCheck` (`CAP_NET_RAW` for `SO_BINDTODEVICE`, unresolved `source-interface`); config-phase checks via `registry.DoctorCheckDef` |
| Doctor code per problem class | Yes | `doctor-sla-bind-device`, `doctor-sla-interface-unresolved`, `doctor-sla-probe-failed` in `internal/plugins/sla/register_doctor_codes.go` |
| Prometheus counters/metrics | Yes | `ze_sla_probe_rtt_seconds`, `ze_sla_probe_jitter_seconds`, `ze_sla_probe_loss_ratio`, `ze_sla_probe_state`, `ze_sla_probe_transitions_total` |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family change |

### Documentation Update Checklist (BLOCKING)

| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/sla-prober.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md`, `feature-gates.txt` |
| 6 | Has a user guide page? | Yes | `docs/guide/sla.md` |
| 7 | Wire format changed? | No | Uses standard ICMP/HTTP/DNS; STAMP wire format is in Child 2 |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` and `docs/architecture/iface/logical-name-resolution.md` (new ConfigureSafe `ze-iface:resolve` engine operation and `(*sdk.Plugin).ResolveInterface`) |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Preserves existing RFC 792 ICMP Echo encoding; RFC 8762 is owned by Child 2 |
| 10 | Test infrastructure changed? | No | Uses existing runners |
| 11 | Affects daemon comparison? | No | Experimental post-release feature |
| 12 | Internal architecture changed? | Yes | `docs/architecture/sla/README.md`, `docs/architecture/diagnostics/active-probes.md`, `docs/architecture/iface/logical-name-resolution.md`, `docs/architecture/api/process-protocol.md` |
| 13 | Route metadata keys added/changed? | No | No route metadata keys |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/plugin-overview.md`, `docs/features/plugins.md`, `ai/INDEX.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/diagnostics/active-probes.md` anchors `internal/core/probe/socket.go` and `icmp.go` |
| 17 | Existing docs show config/CLI/API examples for this area? | No | New surface |

## Design presentation

### What changes

Adds the `ze_sla`-gated `internal/plugins/sla/` edge plugin providing reusable SLA profiles, a pluggable prober registry with built-in ICMP (via the single `probe.OpenICMP` constructor and buffer-first `probe.WriteICMPEcho`), HTTP, and DNS probers bound to any logical tunnel or interface (working both internal and forked), a rolling-window evaluator with `fail-count`/`recover-count`/`hold-down` hysteresis, EventBus `(sla, state-change)` publication, singular `show sla` / `show sla probe` / `show sla profile` commands, `ze_sla_*` Prometheus metrics, and Stage 1 runtime doctor checks.

### Before and after

1. **Before:** Ze has one-shot `show ping` and binary BFD, with no continuous HTTP, DNS, or SLA-threshold ICMP probing.
2. **After:** An operator declares `sla { profile voice { ... } probe wan1 { type icmp; source-interface xfrm0; target 10.255.0.1; profile voice; } }`, inspects live RTT/jitter/loss/state with `show sla probe`, scrapes `ze_sla_*` metrics, and downstream plugins receive `(sla, state-change)` events whenever a probe crosses its thresholds.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Place `sla` under `internal/component/sla/` | Violates `docs/architecture/module-tiers.md` Axis B because nothing outside `sla` imports it in Go |
| Add a second ICMP constructor `OpenICMPWithOptions` beside `probe.OpenICMP` | Violates `docs/architecture/diagnostics/active-probes.md` ("one constructor, `probe.OpenICMP`"); variadic `SocketOption` keeps one constructor and preserves all existing callers |
| Register runtime doctor checks via daemon `init()` only | Fails when `sla` runs as a forked plugin (`docs/architecture/doctor-and-health-checks.md`) |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Scope of Child 1 | (a) SLA engine + evaluator + ICMP/HTTP/DNS + EventBus/RPC seam; (b) include STAMP in Child 1 | (a) Engine + ICMP/HTTP/DNS in Child 1, STAMP in Child 2 (decided 2026-12-17) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `ze_sla` to `feature-gates.txt`, create `internal/plugins/sla/` skeleton with YANG schemas, `register.go` (including `config.RegisterServiceBlock("sla/probe[*]", ...)`, `config.RegisterDefinitionBlock("sla/profile[*]", ...)`, `config.RegisterEntryTreeValidator` on `sla/probe[*]`/`sla/profile[*]`, identical concrete `Sends` `sla:state-change` + `resolve:dns` and `Receives` `interface:created`, `interface:up`, `interface:down`, `interface:addr-added`, `interface:addr-removed` in both compiled `registry.Registration` and Stage 1 `sdk.Registration`, and `StartAfter: ["interface"]`), `register_doctor_codes.go`, Stage 1 `DoctorChecks`/`OnDoctorCheck`, `"sla-probe"` reference source, and failing wiring tests (`TestSLAWiringConfigToStateChangeEvent`, `TestSLAWiringShowCommands`, `TestSLAProbeReferenceSource`, `TestSLARuntimeDoctorCallback`, `TestSLAStartupExclusionForBadProbeAndProfile`).
   - Verify: `./le repo update` links `sla`; `./le arch tier check` passes; wiring tests fail against stub implementation.
2. **Phase: `internal/core/probe` socket options and buffer-first writer** -- extend `probe.OpenICMP` with variadic `SocketOption` (`WithDevice`, `WithDSCP`) applied to both `openRawICMP` and `openDatagramICMP` + non-Linux split, add `probe.WriteICMPEcho` (wrapped by `BuildICMPEcho`), and prove with `TestWriteICMPEchoZeroAlloc` and `TestOpenICMPDeviceAndDSCPLinux`.
   - Verify: existing `probe`, `ping`, and `traceroute` tests stay green; new unit and Linux netns tests pass.
3. **Phase: Evaluator and prober registry** -- implement fixed-capacity rolling sample ring, EWMA jitter (`J = J + (|D| - J) / 16`), hysteresis FSM with `hold-down`, prober registry, and EventBus `(sla, state-change)` emission.
   - Verify: `TestEvaluatorRollingWindowAndJitter`, `TestEvaluatorHysteresisAndHoldDown`, `TestProberRegistryDiscovery` pass.
4. **Phase: Built-in ICMP, HTTP, and DNS probers and cross-process interface resolution** -- declare `rpc resolve` in `internal/component/iface/yang/ze-iface-owned-api.yang`, register ConfigureSafe `ze-iface:resolve` (`internal/component/iface/cmd/` calling `iface.EnsureBackend()` + `iface.Resolve`/`Addresses`, `pkg/plugin/rpc/`, `pkg/plugin/sdk/`), wire `p.ResolveInterface` + `internal/core/iface/events` rebinding, wire `(*sdk.Plugin).ResolveDNS` (`resolve:dns`) custom `DialContext` with `Proxy: nil` for non-IP HTTP/DNS hostnames, and implement ICMP, HTTP, and DNS probers with `SO_BINDTODEVICE`, DSCP, `taskguard`, and diff-based reconciler.
   - Verify: unit, forked-mode, and Linux netns two-interface tests pass; wiring tests pass.
5. **Phase: CLI, metrics, doctor, and `.ci` tests** -- wire `show sla` / `show sla probe` / `show sla profile` RPCs, `ze_sla_*` metrics, Stage 1 runtime doctor checks, docs, and `test/parse/sla-config-parse.ci` + `test/plugin/sla-probers-basic.ci`.
   - Verify: all unit, Linux, and `.ci` tests green.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-7 verified at producing function |
| Feature completeness | Config -> prober -> evaluator -> EventBus & `show sla probe` chain works internal and forked |
| Correctness | `timeout < interval` enforced; EWMA jitter and loss % match test vectors; unchanged probes keep rings across reload |
| Naming | Unit-free YANG leaves with `units`; singular command names; `ze_sla_*` metrics; kebab-case JSON keys |
| Data flow | ICMP opens exclusively via `probe.OpenICMP` and writes via `probe.WriteICMPEcho` into pooled buffers; no per-packet goroutines or ring allocations |
| Operator errors and doctor codes | `opererr` on every refusal; runtime checks via Stage 1 `DoctorChecks`/`OnDoctorCheck`; codes registered in `register_doctor_codes.go` |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| `internal/plugins/sla/` compiles with and without `ze_sla` and passes tier check | `go test ./internal/plugins/sla/...`, `./le arch tier check`, bare `ze_core` compile |
| `internal/core/probe` variadic options + `WriteICMPEcho` | `go test ./internal/core/probe/...` on Linux |
| Functional tests green | `./le test bgp parse` (`sla-config-parse`) and `./le test bgp plugin` (`sla-probers-basic`) |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | Reject non-HTTP(S) URLs, invalid DNS labels, `timeout >= interval`, `dscp > 63`, unknown profiles |
| Resource bounds | 4 KiB HTTP body cap, max 3 redirects when enabled, fixed-size rolling rings, one goroutine per probe |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read Current Behavior; if misunderstood → RESEARCH |
| Lint failure | Fix inline; if architectural → DESIGN |
| Functional test fails | Wrong AC → DESIGN; correct AC → IMPLEMENT |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Edge plugin `internal/plugins/sla/` | `internal/component/sla/` | Satisfies `docs/architecture/module-tiers.md` Axis B (no external Go importers) |
| Extend `probe.OpenICMP` with variadic `SocketOption` + add `WriteICMPEcho` | Second constructor `OpenICMPWithOptions` | Preserves single-constructor invariant in `docs/architecture/diagnostics/active-probes.md` and enables zero-alloc pooled ICMP writes |
| Stage 1 `DoctorChecks`/`OnDoctorCheck` + ConfigureSafe `ze-iface:resolve` engine op | Daemon-only `init()` doctor checks, in-process-only `iface.Resolve`, or raw `ze-iface:show-interface` RPC | True internal/forked plugin parity including `os-name`/`mac/match` logical interface selectors (`ai/doors/system.md`) |

## Known Limitations

- Round-trip probers (ICMP, HTTP, DNS) measure RTT, round-trip jitter, and round-trip loss only; one-way loss and one-way jitter require STAMP (`spec-sla-2-stamp.md`).

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced (RFC 792 exists)
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-7 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A for Child 1; owned by Child 2)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-sla-1-engine-and-probers.md` only, in the same `./le commit create` script
