# Spec: sla-0 -- Active SLA Probing, Evaluator and Dynamic Policy-Route Steering (Umbrella)

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Adds a new active SLA probing and dynamic policy-routing path-selection capability absent from the first release; no shipped behavior depends on it. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Provide one unified active SLA measurement and path-selection stack in Ze that probes any tunnel or interface target (ICMP, HTTP, DNS, and RFC 8762 STAMP in Child 2), feeds a single rolling-window SLA evaluator with hysteresis, and drives dynamic active-path switching in policy routing (`policy route`).

Today Ze supports binary up/down liveness via BFD (`internal/component/bfd/`) and static policy-based routing via nftables fwmarks and auto-allocated routing tables (`internal/plugins/policyroute/`), where each rule steers packets to one fixed table or next-hop IP. Operators with multi-WAN or multi-tunnel topologies cannot measure latency, jitter, and packet loss across candidate paths or steer traffic automatically off a browning-out tunnel or underlay before the link goes hard-down.

This umbrella coordinates three ordered child specs:

| Phase | Spec | Status | Scope | Depends |
|-------|------|--------|-------|---------|
| 1 | `plan/post-release/features/spec-sla-1-engine-and-probers.md` | `design` | Standalone `ze_sla`-gated `internal/plugins/sla/` edge plugin: YANG `sla { profile; probe; }` schema, `RegisterServiceBlock`/`RegisterDefinitionBlock` startup exclusion, pluggable prober registry, bounded rolling-window SLA evaluator with hysteresis (`fail-count`, `recover-count`, `hold-down`), ICMP (extending `internal/core/probe.OpenICMP` + `WriteICMPEcho`), HTTP, and DNS probers (non-IP hostnames resolved strictly via `(*sdk.Plugin).ResolveDNS`), YANG-declared ConfigureSafe `ze-iface:resolve` engine op for cross-process logical interface resolution, EventBus `(sla, state-change)` + snapshot RPC seam, singular `show sla`, `show sla probe`, `show sla profile` commands, Prometheus `ze_sla_*` metrics, and Stage 1 runtime `ze doctor` checks. | - |
| 2 | `plan/post-release/features/spec-sla-2-stamp.md` | `skeleton` | RFC 8762 / RFC 8972 STAMP Session-Sender and Session-Reflector inside `internal/plugins/sla/stamp/`, enrolling `standards/rfc/short/rfc8762.md` before its own design gate. | `spec-sla-1-engine-and-probers.md` |
| 3 | `plan/post-release/features/spec-sla-3-policy-routing.md` | `design` | Dynamic rule gating in `internal/plugins/policyroute/`: `when { sla <probe> <state>; }` condition (isolated in `internal/plugins/sla/policyroute/yang/` under automatic `ze_sla && ze_policyroute` gating, with `OptionalDependencies: ["sla"]` + `ConfigNeeds`) and `then interface` / IPv6 `next-hop` targets alongside explicit rule disposition (`accept`, `drop`, `continue`), EventBus subscription plus `OnAllPluginsReady` (and live-reload) snapshot resync, uniform `p.FirewallTablesReplace` (extended in Go and `ze-firewall-api.yang` with optional `Policy` + `TermFamilies` preserving family narrowing and term ordering) and ConfigureSafe `p.ResolveInterface` parity, active-rule `ze_pr` re-emission preserving marks/`ip rule`s/auto-tables via `replaceRules`, and enriched `show policy routes` output. | `spec-sla-1-engine-and-probers.md` |

This umbrella introduces no separate daemon, server, or code outside its child specs. Its own acceptance criteria close once all three child specs land and end-to-end SLA failover across probes is proven in `policyroute`.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform registration, compile-tag isolation, and process boundary contracts
  → Constraint: every plugin works both internal and forked; `sla` and `policyroute` communicate via EventBus and `OnAllPluginsReady` RPC, use Stage 1 `sdk.Registration.DoctorChecks`/`OnDoctorCheck` for runtime doctor checks, resolve logical interfaces via YANG-declared ConfigureSafe `rpc.MethodIfaceResolve` (`p.ResolveInterface`) + `internal/core/iface/events`, resolve non-IP HTTP/DNS hostnames strictly via `(*sdk.Plugin).ResolveDNS`, and contribute `ze_pr` via ConfigureSafe `p.FirewallTablesReplace` (extended with optional `Policy` and `TermFamilies` in Go and `ze-firewall-api.yang`).
- [ ] `docs/architecture/policyroute/policy-routing.md` - `ze_pr` table construction, fwmark/auto-table allocation, explicit rule disposition, and `replaceRules` diffing
  → Decision: `ze_pr` merges all active policy routes; SLA transitions toggle matching `when { sla <probe> <state>; }` rules via `p.FirewallTablesReplace` while `replaceRules` keeps configured fwmarks, `ip rule`s, and deduplicated auto-tables invariant.
- [ ] `docs/architecture/diagnostics/active-probes.md` - single ICMP socket constructor (`probe.OpenICMP`) and privilege fallback
  → Constraint: no package opens raw ICMP sockets directly; the SLA ICMP prober calls `internal/core/probe.OpenICMP` extended with variadic socket options.
- [ ] `docs/architecture/module-tiers.md` and `docs/architecture/plugin/feature-gates.md` - package tier placement, dependent compound gates, and cross-gate coupling
  → Constraint: nothing outside `sla` imports `sla` in Go, so `sla` lives in `internal/plugins/sla/` (`ze_sla`); the cross-gate `when sla` YANG augment lives in isolated nested package `internal/plugins/sla/policyroute/yang/` (`ze_policyroute internal/plugins/sla/policyroute` in `feature-gates.txt`, automatic `ze_sla && ze_policyroute` gate), and `policy-routes` declares `OptionalDependencies: ["sla"]` + `ConfigNeeds`.
- [ ] `docs/architecture/doctor-and-health-checks.md` - plugin config-phase vs Stage 1 runtime doctor checks
  → Constraint: runtime doctor checks of a plugin that can run forked register through Stage 1 `sdk.Registration.DoctorChecks` and answer through `OnDoctorCheck`.
- [ ] `docs/architecture/iface/logical-name-resolution.md` and `docs/architecture/api/process-protocol.md` - daemon-local selector table, ConfigureSafe engine operations, and `OnAllPluginsReady` cross-plugin dispatch
  → Decision: add YANG-declared ConfigureSafe `rpc.MethodIfaceResolve` (`ze-iface:resolve`, calling `iface.EnsureBackend()` + `iface.Resolve`/`Addresses`) + `(*sdk.Plugin).ResolveInterface` in Child 1; run `policyroute`'s startup cross-plugin `ze-sla:show-probe` `DispatchCommand` strictly in `OnAllPluginsReady` (plus live-reload sync), never in `OnStarted`.

**Key insights:**
- `internal/plugins/policyroute/rules_linux.go` currently supports IPv4 gateway-only auto-routes (`r.NextHop.As4()`), so Child 3 generalizes auto-routes to IPv4/IPv6 next-hops, interface-only egress (`LinkIndex`) for tunnels (`xfrm0`, `wg0`, `ppp0`), and `RTN_BLACKHOLE`.
- Placing `sla` in `internal/plugins/sla/` with EventBus + RPC contracts keeps `policyroute` decoupled from `sla` and lets future consumers (static routes, BGP, VRF) attach without redesign.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/policyroute/register.go` - installs static `ze_pr` nftables rules via `firewall.RegisterTables`/`ApplyAll`, fwmarks, and auto-tables on config apply/reload; has no runtime path switching or SLA event subscription.
- [ ] `internal/plugins/policyroute/rules_linux.go` - installs IPv4 gateway-only auto-routes (`NextHop.As4()`) and fwmark `ip rule`s via netlink.
- [ ] `internal/core/probe/socket.go` - constructs raw or unprivileged datagram ICMP sockets (`OpenICMP`) with DF modes and error-queue draining, without `SO_BINDTODEVICE` or DSCP options.
- [ ] `internal/core/probe/socket_linux.go` - installs Linux socket options (`IP_MTU_DISCOVER`, `IP_RECVERR`) via `syscall.RawConn.Control`.
- [ ] `internal/core/probe/icmp.go` - encodes ICMPv4/ICMPv6 Echo Requests (`BuildICMPEcho`) and parses replies (`ParseEchoReply`).
- [ ] `internal/component/firewall/register_contribution.go`, `internal/component/firewall/yang/ze-firewall-api.yang`, and `pkg/plugin/rpc/firewall_tables.go` - registers ConfigureSafe `rpc.MethodFirewallTablesReplace` (currently with empty `policygroup.Lookup{}`; extended in Child 3 with optional `Policy` and `TermFamilies` so `@group` rules lower into `pg4_*`/`pg6_*`/`pgp_*` sets while preserving family narrowing and `<policy>-<rule>-<N>` / `<policy>-<rule>_v6-<N>` ordering).
- [ ] `internal/component/iface/resolve.go`, `internal/component/iface/cmd/register_owned_devices.go`, and `internal/component/iface/yang/ze-iface-owned-api.yang` - daemon-local `globalResolver` (`iface.EnsureBackend`/`Resolve`/`Addresses`) and ConfigureSafe engine-op pattern extended in Child 1 with YANG-declared `rpc.MethodIfaceResolve`.
- [ ] `internal/component/bfd/transport/udp_linux.go` - applies `SO_BINDTODEVICE`, `IP_TTL`, `IP_RECVTTL`, and `IP_PKTINFO` on Linux UDP sockets with non-Linux stubs.

**Behavior to preserve:**
- All existing static `policy route` actions (`accept`, `drop`, `continue`, `table`, IPv4 `next-hop`, `tcp-mss`), policy group references, and `ze_pr` naming remain unchanged.
- Existing `show ping`, `monitor ping`, `show traceroute`, and `resolve` probes keep their current behavior and CLI outputs.
- Builds without `ze_sla` compile cleanly (including `ze_policyroute` without `ze_sla`) and reject `sla {}` and `when sla` blocks as unknown.

**Behavior to change:**
- Add the `internal/plugins/sla/` edge plugin (Child 1), RFC 8762 STAMP sender/reflector once Child 2 completes RFC extraction and design approval, and SLA-conditioned `when { sla <probe> <state>; }` rule gating plus `then interface` / IPv6 `next-hop` steering in `internal/plugins/policyroute/` (Child 3).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Single ICMP probe socket constructor | `internal/core/probe/socket.go` `OpenICMP`; `socket_linux.go` `dfControl`; `icmp.go` `BuildICMPEcho`, `ParseEchoReply` | Opens raw/datagram ICMP sockets and builds/parses Echo Request/Reply | Extends (Child 1): adds variadic `SocketOption` (`WithDevice`, `WithDSCP`) to `OpenICMP` and buffer-first `WriteICMPEcho(buf, off, ...)` |
| Logical interface resolver & engine op | `internal/component/iface/resolve.go` `Resolve`, `Addresses`; `internal/component/iface/cmd/register_owned_devices.go`; `internal/component/iface/yang/ze-iface-owned-api.yang`; `internal/core/iface/events/` | Maps logical interface names (`os-name`, `mac/match`, VLAN units) to kernel `OsName`/`Ifindex` in the daemon process and emits kernel link/address events on EventBus | Extends (Child 1, used by Child 2 & Child 3): adds YANG-declared ConfigureSafe `rpc.MethodIfaceResolve` (`ze-iface:resolve`, calling `iface.EnsureBackend()` + `iface.Resolve`/`Addresses`) + `(*sdk.Plugin).ResolveInterface` so both internal and forked plugins resolve logical selectors identically and re-query on `internal/core/iface/events` |
| Firewall table contribution RPC | `internal/component/firewall/register_contribution.go` `tablesReplaceHandler`; `internal/component/firewall/yang/ze-firewall-api.yang`; `pkg/plugin/rpc/firewall_tables.go` `FirewallTablesReplaceInput` | Lets plugins contribute reserved `ze_` nftables tables across the process boundary with empty `policygroup.Lookup{}` | Extends (Child 3): adds optional `Policy` + `TermFamilies` (`ipv4`/`ipv6`) in Go and `ze-firewall-api.yang` so `tablesReplaceHandler` lowers `@address-group`/`@port-group` into `pg4_*`/`pg6_*`/`pgp_*` sets while preserving family narrowing and `<policy>-<rule>-<N>` / `<policy>-<rule>_v6-<N>` ordering; `policyroute` uses `p.FirewallTablesReplace` uniformly (internal and forked) |
| Hub DNS resolver RPC & startup service-block exclusion | `pkg/plugin/sdk` `(*Plugin).ResolveDNS`; `internal/component/config/service_blocks.go` `RegisterServiceBlock`, `RegisterDefinitionBlock` | Resolves hostnames without `/etc/resolv.conf` and drops invalid service/definition blocks at `ze start` | Uses (Child 1): HTTP/DNS probers resolve non-IP hostnames via `ResolveDNS` (`resolve:dns`), and `sla` registers `sla/probe[*]` + `sla/profile[*]` for `ze start` exclusion |
| Policy-based routing plugin | `internal/plugins/policyroute/register.go` `applyPolicies`; `rules_diff.go` `replaceRules` | Translates static `policy route` rules into `ze_pr` nftables marks, `ip rule`s, and auto-tables | Extends (Child 3): adds `when sla` condition filtering and `then interface` / IPv6 `next-hop` targets while preserving marks and auto-tables across SLA state toggles |
| Core DSCP, clock, buffer pool, and taskguard libraries | `internal/core/dscp`, `internal/core/clock`, `internal/core/bufpool`, `internal/core/taskguard` | Provide shared DSCP parsing, injectable clocks, pooled byte slices, and panic containment | Uses (Child 1, Child 2): avoids duplicating DSCP code, clock injection, buffer pools, and worker panic boundaries |
| BGP healthcheck FSM | `internal/component/bgp/plugins/healthcheck/fsm.go` `fsm.step` | Shell-command probe with rise/fall counts feeding BGP watchdog | Does not apply directly: coupled to shell execution and BGP watchdog, lacks rolling-window latency/jitter/loss and hold-down; kept unchanged |
| L2TP CQM sample rings | `internal/component/l2tp/cqm.go` `CQMBucket`, `sampleRing` | Pre-allocated fixed-capacity sample rings for L2TP LCP echo RTT/loss | Does not apply directly: L2TP-specific 100 s buckets keyed by subscriber login; Child 1 adopts the fixed-capacity allocation-free ring pattern |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the platform door every spec reads | "Every plugin, ours included, runs either internal (a goroutine in the daemon) or external (a forked subprocess that talks only over TLS and RPC)." | agrees | SLA state flows over EventBus `(sla, state-change)` and `OnAllPluginsReady` (plus reload-triggered) `ze-sla:show-probe` RPC; runtime doctor checks use Stage 1 `sdk.Registration.DoctorChecks`/`OnDoctorCheck`; both internal and forked `sla` and `policyroute` resolve logical interfaces via YANG-declared ConfigureSafe `rpc.MethodIfaceResolve` (`p.ResolveInterface`) + `internal/core/iface/events` and contribute `ze_pr` via ConfigureSafe `p.FirewallTablesReplace` (extended with optional `Policy` + `TermFamilies` in Go and `ze-firewall-api.yang`) |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the platform door every spec reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | `ze_sla` gates `internal/plugins/sla/`; the `when sla` YANG augment lives in isolated nested package `internal/plugins/sla/policyroute/yang/` (`ze_policyroute internal/plugins/sla/policyroute` in `feature-gates.txt`, automatic `ze_sla && ze_policyroute` gate), keeping both `ze_policyroute && !ze_sla` and `ze_sla && !ze_policyroute` clean; `policy-routes` declares `OptionalDependencies: ["sla"]` + `ConfigNeeds` per `feature-gates.md` |
| `docs/architecture/policyroute/policy-routing.md` | One `ze_pr` table for every policy | `internal/plugins/policyroute` | "All policies merge into one nftables table (type filter, hook prerouting," | agrees | SLA `when { sla <probe> <state>; }` rules merge into `ze_pr` cleanly, toggling active rules on SLA transitions while preserving configured fwmarks and auto-tables |
| `docs/architecture/policyroute/policy-routing.md` | One terminal action per rule | `internal/plugins/policyroute` | "Only one of accept, drop, table or next-hop is allowed." | departs | Child 3 separates explicit rule disposition (`accept`, `drop`, `continue`) from forwarding targets (`table`, IPv4/IPv6 `next-hop`, egress `interface`), updating `policy-routing.md` in Child 3 |
| `docs/architecture/policyroute/policy-routing.md` | Reserved ranges by construction | `internal/plugins/policyroute` | "Policies that name the same next hop share its table" | agrees | `table`, `next-hop`, and `interface` destinations continue sharing deduplicated auto-tables (`2000..2999`) because SLA gating only toggles rules inside `ze_pr` |
| `docs/architecture/policyroute/policy-routing.md` | The registry pattern this reinforces | `internal/plugins/policyroute` | "is how a non-firewall plugin contributes nftables tables." | departs | Child 3 moves `policy-routes` onto ConfigureSafe `p.FirewallTablesReplace` (extended with optional `Policy` + `TermFamilies` in Go and `ze-firewall-api.yang`) across both internal and forked placements with generation cleanup; `policy-routing.md` and `table-ownership-and-shutdown-flush.md` are updated in Child 3 |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/iface/cmd` | "The token-position rule for operational commands stays unchanged. BGP family selection folds from `show bgp family <afi> <safi>` into `show bgp \| limit family <afi/safi>`, and `show bgp` exposes `\| summary` across both views." | agrees | `show sla`, `show sla probe`, `show sla profile`, and `show policy routes` follow the token-position rule |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/iface/cmd` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | BGP configuration paths are untouched |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `pkg/plugin/sdk` | "A peer filtered by IRR does not start until its list is downloaded." | agrees | BGP IRR filtering is untouched |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `pkg/plugin/sdk` | "Lists refresh at the configured interval. A refresh that fails keeps the stored list" | agrees | BGP IRR list refresh is untouched |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `pkg/plugin/sdk` | "An enabled image server names the interfaces it listens on, one or several" | agrees | Image server interface binding is untouched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `pkg/plugin/sdk` | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now" | agrees | IKE execution placement is untouched |
| `docs/architecture/diagnostics/active-probes.md` | No shelling out | `internal/core/probe` | "Every prober opens its ICMP socket through one constructor, `probe.OpenICMP` in `internal/core/probe/socket.go`" | agrees | The SLA ICMP prober calls `probe.OpenICMP` extended with variadic socket options rather than adding a second constructor |
| `standards/rfc/short/rfc792.md` | Compliance Checklist | `internal/core/probe` | "[RFC792-Echo-1] [MUST] Type 8 for echo message; 0 for echo reply message." | agrees | SLA ICMP probes use `probe.WriteICMPEcho` (wrapped by `BuildICMPEcho`) and `probe.ParseEchoReply`, keeping RFC 792 Echo message encoding intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "The pipe wins: a command path names the subject and stops" | agrees | `show sla`, `show sla probe`, `show sla profile`, and `show sla reflector` use singular subject paths with `\| limit name <name>` selectors and standard pipe operations |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "Every pipe operation has a generic implementation that works on any answer." | agrees | SLA and policy-route commands do not replace output formatting, paging, save, or log pipes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "reserve storage for its restart marker before it is needed" | agrees | BGP graceful restart markers are not touched by SLA probing or policy routing |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "a list holding a single object renders vertically as key-value rows" | agrees | `show sla probe`, `show sla profile`, and `show policy routes` return standard row lists rendered by the shared formatter |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No BGP command paths are added or altered |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "no `request interface` command" | agrees | No interface mutation commands are added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "they change the machine's state directly, in place of the Unix commands" | agrees | Shell `ze interface` commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "Each operational subject owns one rich, logically nested data tree." | agrees | `show sla` exposes the SLA subject tree; `show sla probe` and `show sla profile` return row lists directly without view subcommands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | No path-baked `status`/`summary`/`detail` subcommands are added under `show sla` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | SLA and policy-route outputs keep structured JSON/YAML/NDJSON/raw shapes independent of terminal width |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Every `show sla` answer returns lists of row objects carrying a `name` identity field, never identity-keyed maps |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | BGP peer-row commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | BGP route rows are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show sla probe` and `show sla profile` each declare `name` as their single default `\| limit` key |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "When the one word typed after a command names a view that command registers" | agrees | Any registered SLA pipe view follows the dispatcher's child -> view -> default-selector order |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "A word left over after a command's declared grammar" | agrees | Handlers read only declared pipes/arguments and rely on the dispatcher to refuse leftover words |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Every `\| limit` key declared on `show sla probe` and `show sla profile` declares its value type |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key" | agrees | BGP address-family limit keys are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No retired-spelling aliases or compatibility shims are added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | `show sla` child commands (`probe`, `profile`, `reflector`) never share names with any registered view on `show sla` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "A configured object whose name is the word of a child command" | agrees | Configured SLA probe/profile names follow the shared derived child-command warning mechanism |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "The one word typed after `show bgp rib` is an IP form" | agrees | `show bgp rib` and `show rib` selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | SLA commands keep `\| limit` pre-processing before views and rely on the pipeline builder's ordering refusal |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | All new SLA commands use singular names (`show sla probe`, `show sla profile`, `show sla reflector`) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | `show sla probe` and `show sla profile` answer their row lists directly so `\| select` and `\| where` operate on rows |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "`show bgp \| summary` answers the BGP summary" | agrees | BGP summary views are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | BGP summary state cells are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | Transition/probe rows name the configured object in `name` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/core/probe` and `internal/plugins/policyroute` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | Every `show sla` and `show policy routes` JSON key and table heading is lowercase kebab-case with no display-only heading override |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means" | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "we also want to be able to filter per the destination ip (ip)" | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "On `show bgp peer`, `name` selects a configured name only." | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "A named commit holds announcements through its own action, `request commit announce <name> peer <selector> text <update text>`." | agrees | BGP commit announcements are untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Static policy groups hold values without per-entry expiry." | agrees | Static policy groups referenced by `policy route` keep permanent membership unchanged |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Dynamic policy group semantics are untouched; `policy route` remains commit-only for groups |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Dynamic address-group expiry is untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "restrict each `dynamic` address group to at most one firewall table" | agrees | `ze_pr` stays one table and introduces no cross-table dynamic group |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | Runtime SLA switchover never invokes firewall reload or flushes `ze_pr` or sibling firewall tables |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/policyroute` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | `sla` and `policyroute` register static YANG schemas and `"sla-probe"` reference source cleanly in query/validate mode without starting probe loops |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/policyroute` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | `sla` and `policyroute` preserve network-instance separation and do not alter routing plugin VRF architecture |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/policyroute` | "Replace `firewall domain-group` with an address group" | agrees | No domain-group concept is added; `policy route` continues reading `policy address-group` only |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/policyroute` | "Move the bounded change log for sourced address groups" | agrees | Sourced address-group history in `statestore` is untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface/cmd` | "`ze init` claims every discovered device by default, including the ones another program owns." | agrees | `ze init` device discovery is untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface/cmd` | "`ze init --confirm` takes only an explicit answer:" | agrees | `ze init --confirm` prompting is untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface/cmd` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | `ze-iface:resolve` is a read-only engine lookup; no `request interface` mutation command or RPC is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/iface/cmd`, `internal/component/firewall`, `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | `ze-iface:resolve` declares a read-only `BusExemptReason` and `ze-firewall:tables-replace` keeps its reservation-keyed `BusExemptReason`; `sla` and `policy-routes` declare Stage 1 `Sends`/`Receives` |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | `(sla, state-change)` and `internal/core/iface/events` use the lossless EventBus delivery path |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | `policy-routes`'s `OptionalDependencies: ["sla"]` + `ConfigNeeds` preserves optional-plugin boot failure rules unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | ExaBGP `AS_SET` grants are untouched; no new wire privilege grant is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall`, `pkg/plugin/rpc`, `pkg/plugin/sdk` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | `policy-routes` remains kernel-plane-only (`DataPlaneFeatures: kernel`) and refuses VPP mismatch at commit |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall`, `pkg/plugin/rpc`, `pkg/plugin/sdk` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Data-plane mismatch verdicts are preserved unchanged across commit, reload, and validate |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | VPP firewall verifier rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall`, `internal/plugins/policyroute` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | `policy-routes` uses `kernel` as its plane name; no implementation names are introduced |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | BGP export next-hop rewriting is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | BGP policy statements and export chains are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | `pkg/plugin/rpc.FilterInsertion` is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Within an export chain, explicit next-hop sets" | agrees | BGP export next-hop provenance is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains." | agrees | BGP next-hop attributes are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | BGP originated-route next-hop rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Every automatic filter-chain member Ze inserts" | agrees | Implied filter-chain display is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall`, `pkg/plugin/sdk` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | `sla` registers `sla/probe[*]` via `config.RegisterServiceBlock` and `sla/profile[*]` via `config.RegisterDefinitionBlock`, so misconfigured probes/profiles are excluded at `ze start` and reported via log and `ze doctor` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall`, `pkg/plugin/sdk` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Startup vs commit data-plane mismatch handling is preserved unchanged |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall`, `pkg/plugin/sdk` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Firewall `HoldsBoot` and essential-service rules are untouched; `sla` is not an essential service |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/sdk` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Existing plugin failure handling is preserved |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/sdk` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Existing boot failure handling is preserved |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/sdk` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above. Configuration apply order is independent of process startup." | agrees | `sla` and `policy-routes` use existing plugin failure handling and config apply ordering |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | BGP reactor locking is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | BGP peer validation is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP peer retry logic is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | `policyroute` emits leaf-list `source-address`/`destination-address` arrays in its contributed `ze_pr` JSON |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model rather than bypassing system-RIB arbitration on `(mpls-fib, entry)`" | agrees | MPLS ingress and `locrib`/`sysrib` arbitration are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Ze provides the built-in `admin` and `read-only` authorization profiles that `docs/guide/authorization.md` promises" | agrees | Built-in authorization profiles are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | BGP prefix-lists are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`)" | agrees | BGP reactor commands are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | BGP duplicate-router-id handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/policyroute` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused, and refusing to start is not the answer either: Ze gets a rescue feature" | agrees | `when sla`, `then interface`, and IPv6 `next-hop` validation runs through standard policyroute startup parsing so refused configs trigger the rescue fallback rather than dropping a policy route |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/policyroute` | "When startup refuses the configuration text itself (including a refused value inside an additional or essential service, or a missing group in a policy route), Ze executes itself once and runs the last configuration that ran on this router whole" | agrees | Refused `policy route` configs participate in the existing rescue fallback path unchanged |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR, internal neighbors included." | agrees | BGP LLGR stale route distribution is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | New YANG modules compile through the standard `./le yang glue` cache manifest |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | Only `.yang` sources are tracked in git; generated glue stays in the ignored build cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays or confirmation prompts" | agrees | Interactive CLI keybindings are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration. The YANG node that holds them MUST be defined by X's module, attached to the client's tree by `augment`, and MUST NOT exist in a binary that does not carry X." | agrees | `when sla` is defined in `sla`'s isolated nested module `internal/plugins/sla/policyroute/yang/ze-sla-policyroute-conf.yang` via `augment` and is absent in binaries built without `ze_sla` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD into BFD's compound-gated augment (`ze_bgp && ze_bfd`)." | agrees | Follows the exact compound-gated augment pattern (`ze_sla && ze_policyroute`) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD clients on the BGP form `bfd { profile <name>; }`" | agrees | BFD client grammar is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Config editor session adoption is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The adoption offer is by identity (account and origin)." | agrees | Config editor session adoption identity is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Adopting requires the `config set` permission, the one typing the same changes needs" | agrees | Config editor session permissions are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Only the sessions of the same user and the same origin are offered for adoption or can be adopted." | agrees | Config editor session scoping is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The config editor's session verbs are verb first: `show sessions` lists the editing sessions" | agrees | Config editor session verbs are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The allow and deny source lists of a service are checked by the service itself, on the connection or datagram it receives." | agrees | Future Child 2 STAMP reflector checks `policy:source-access` on its own UDP socket |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists, and the firewall enforces them" | agrees | WireGuard firewall source lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | `policyroute` keeps using `policy address-group` via shared resolution |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit, and the refusal carries the fix." | agrees | `tablesReplaceHandler` routes through `ParseFirewallConfig` preserving empty-group refusal semantics |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | `none` keyword semantics are preserved through `ParseFirewallConfig` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Literal `[ none ]` handling in `ParseFirewallConfig` is preserved |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | Group-holding-`none` semantics in `ParseFirewallConfig` are preserved |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own" | agrees | `FirewallTablesReplaceInput.Policy` passes `policy` group definitions to `ParseFirewallConfig` rather than reintroducing table-local `"set"` declarations |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "An address group names each source of its members by the form of its entries: `cidr [ ... ]` holds prefixes and bare host addresses" | agrees | `policy address-group` schema is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A list may name a defined empty group alongside other members." | agrees | Mixed empty-group list resolution in `ParseFirewallConfig` is preserved |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`." | agrees | Policy group names and schemas are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | Family compatibility checks in `ParseFirewallConfig` are preserved |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Shared `sourceaccess` LPM precedence is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Equal-length matches on both service lists deny access. This applies to literals and expanded groups alike." | agrees | Shared `sourceaccess` tie-break is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | Management lockout protection is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | `policy` root startup pruning protection is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies." | agrees | IPsec bypass/discard policies are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Address group source exclusivity is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Address group `url` handling is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Address group `invert` modifier is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`. Refuse inversion on an empty placeholder or explicit `none`." | agrees | Address group `invert` validation is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups at commit" | agrees | Dynamic address group `invert` refusal is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }` beside `address-group`" | agrees | Superseded by the 2026-12-20 row below |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Add `external` as a 6th mutually exclusive firewall-augmented membership source (`external { family ipv4\|ipv6; interval true\|false; size <n>; timeout <sec>; }`)" | agrees | `policy address-group external` is preserved unchanged through `ParseFirewallConfig` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | `policyroute` uses unary `policy address-group` only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef and reach it through YANG import (uses / type) rather than defining the same YANG twice." | agrees | `ze-sla-policyroute-conf.yang` imports `ze-policyroute-conf` and augments `when` rather than duplicating leaves |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/policyroute` | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules, and `key-chain` for IS-IS and OSPF key references." | agrees | `then { tcp-mss ...; }` keeps combining cleanly with `then interface` and IPv6 `next-hop` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Every service that contacts a configured server states the source address of its packets: an IP address, or `auto`, which lets the operating system choose." | agrees | SLA HTTP/DNS targets use configured addresses and explicit `source-address` semantics where applicable |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The source address of the row above is set on each server, not once for the service" | agrees | Each SLA probe states its own `source-address` / `source-interface` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Ze has no built-in server. It contacts no outside service, a DNS or whois server for example, that the configuration does not name." | agrees | SLA HTTP and DNS probers contact only operator-configured targets |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "An IPsec peer that Ze connects to follows the source address rule of a server: its `local-address` is an IP address or `auto`" | agrees | IPsec peer configuration is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Completion lists the well-known public DNS servers (Google, Cloudflare and others) and the known whois servers" | agrees | DNS/whois completion is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "On a service that binds its own listeners (`service dns-resolver`, `environment mcp`, `l2tp auth radius`), outbound `source-address` also accepts `listener`" | agrees | Listener-bound source-address selection is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/policyroute` | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path: startup never cuts or prunes `policy`." | agrees | Refused `policy route` startup configs fall back to the earlier accepted config via rescue rather than pruning `policy` |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why" | agrees | `\| implied` formatting is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike" | agrees | `sla` and `policy-routes` register all `Sends` and `Receives` via Stage 1 declarations |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them." | agrees | Bus `send > to` semantics are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Bus `receive > from` semantics are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | Bus allow-list enforcement is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | Bus filter compilation is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner." | agrees | No exclusive-role arbitration is added to the bus |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Bus effective-filter display is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all non-loopback listeners." | agrees | gNMI TLS rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | BGP RIB bus distribution controls are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "An origin NLRI that carries an explicit `path-information` (Path Identifier 0 included) goes to a destination peer on the direct rail" | agrees | BGP ADD-PATH direct rail is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "The dissemination role graph is compiled once per input generation" | agrees | Dissemination role graph compilation is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc`, `pkg/plugin/sdk` | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot." | agrees | API config session delta commits are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "REST, gRPC and gNMI give no access to a caller that did not log in, on loopback too, as MCP does not." | agrees | Management API authentication rules are untouched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `pkg/plugin/rpc` | "The RIB owes no order between different prefixes it sends together" | agrees | BGP RIB output ordering is untouched |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/iface/cmd` | "Ze itself never reads or uses `resolv.conf` at runtime on any platform: the daemon obtains DNS servers from configured `name-server` entries and dynamically learned sources" | agrees | HTTP and DNS probers dial IP literals directly and resolve any non-IP hostname strictly via `(*sdk.Plugin).ResolveDNS` (`resolve:dns`), with `Proxy: nil` and never reading `/etc/resolv.conf` |
| `docs/architecture/resolve.md` | Design decisions | `pkg/plugin/rpc` | "CLI commands obtain DNS servers from standard local `ze.conf`" | agrees | `sla` and `policyroute` use no offline DNS resolver and keep `/etc/resolv.conf` untouched |
| `docs/architecture/resolve.md` | Design decisions | `pkg/plugin/rpc` | "Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from the host's DNS (`/etc/resolv.conf` or the OS resolver)." | agrees | `sla` and `policyroute` never query host DNS |
| `docs/architecture/resolve.md` | Design decisions | `pkg/plugin/rpc` | "Local CLI DNS configuration lives in the standard `ze.conf` (using `system { name-server ...; }`), not in a separate client-only file" | agrees | No separate DNS configuration file is added |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `pkg/plugin/rpc` | "The RIB code the reactor code are based on the same commit compile and therefore the families implemented are the same in both side" | agrees | RIB/reactor address-family parity is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "An install of Ze that is not a package lives under /usr/local, as the Filesystem Hierarchy Standard says, and several versions are installed side by side." | agrees | Installation layout is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The launcher runs the latest installed version, unless an environment variable set in the shell that runs it names another of the installed versions." | agrees | Launcher version selection is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Systemd unit launcher invocation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "Old versions are kept: installing a version removes no other. The ze script provides the uninstall, as ./le does." | agrees | Version install/uninstall lifecycle is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The version commands take the spelling the CLI grammar requires (ai/rules/cli.md)" | agrees | Version commands are untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed" | agrees | Packaging layout is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "Ze does not require root to run. It runs as the ze user, provided the capabilities its programs need are available" | agrees | `sla` and `policyroute` run non-root with `CAP_NET_RAW`/`CAP_NET_ADMIN` as needed and report missing privileges via `ze doctor` |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "A first-release version directory holds ze alone: the VPP folder beside ze" | agrees | Packaging version directory layout is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Systemd unit module-loading pre-step is untouched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Configuration enters via YANG `sla {}` (profiles, probes, and Child 2 reflector) and `policy { route <name> { rule <r> { when { sla <probe> <state>; ... } then { ... } } } }`.
- Wire probe replies enter via `internal/core/probe` ICMP sockets, HTTP/DNS client sockets, and Child 2 STAMP sockets.

### Transformation Path
1. Prober worker sends periodic probe bound to resolved `source-interface` / `source-address` and DSCP toward target IP/host/URL.
2. Probe result (RTT, optional directional metrics from Child 2, or timeout/error) enters the probe's bounded rolling sample ring in `internal/plugins/sla/evaluator`.
3. Evaluator computes rolling loss %, average/max latency, and EWMA inter-sample jitter (`J = J + (|D| - J) / 16`), advances the hysteresis FSM (`init`, `healthy`, `degraded`, `down`), and stamps `hold-down-until` on recovery to `healthy`.
4. On state transition, `internal/plugins/sla/` updates Prometheus metrics, local snapshot state, and publishes a typed `(sla, state-change)` event on the EventBus.
5. `internal/plugins/policyroute/` receives `(sla, state-change)` (and syncs via `ze-sla:show-probe` snapshot RPC on startup/reconnect), re-evaluates `when sla` conditions for affected rules, and re-emits `ze_pr` with active rules via `p.FirewallTablesReplace` while preserving marks, `ip rule`s, and auto-tables.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `sla` plugin ↔ `policyroute` plugin | EventBus typed event `(sla, state-change)` plus `OnAllPluginsReady` (and live-reload) RPC snapshot query (`ze-sla:show-probe`) with `OptionalDependencies: ["sla"]` + `ConfigNeeds` | No |
| `sla` / `policyroute` ↔ `iface` component | YANG-declared ConfigureSafe engine op `rpc.MethodIfaceResolve` (`p.ResolveInterface`) + `internal/core/iface/events` EventBus in both internal and forked placements (`StartAfter: ["interface"]`) | No |
| `policyroute` plugin ↔ `firewall` component | ConfigureSafe `rpc.MethodFirewallTablesReplace` (`p.FirewallTablesReplace` extended with optional `Policy` + `TermFamilies` in Go and `ze-firewall-api.yang`) in both internal and forked placements | No |
| `sla` ICMP prober ↔ `internal/core/probe` | Direct Go library call (`probe.OpenICMP` with variadic options, `WriteICMPEcho`, `ParseEchoReply`) | No |
| `policyroute` plugin ↔ Linux kernel | Netlink `RouteReplace` / `RuleAdd` / `RuleDel` via `internal/core/iprule` and `vishvananda/netlink` | No |

### Changed-Wire Census

**Search evidence:** Umbrella spec; searched `internal/`, `cmd/`, `pkg/`, `standards/`, and `test/` for `OpenICMP`, `show policy routes`, and `ze_pr` (`rg -n "OpenICMP|show policy routes|ze_pr" internal/ test/`). Introduces new EventBus event `(sla, state-change)` and additive `when sla` / `then interface` config and netlink auto-route kinds under `policy/route` (Child 3); Child 2 (`skeleton`) will carry its own RFC 8762 wire census once RFC extraction runs.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| EventBus `(sla, state-change)` | writer | `internal/plugins/sla/` (Child 1) | New typed event registered via `events.Register` | New additive event; no existing consumers affected |
| EventBus `(sla, state-change)` | reader | `internal/plugins/policyroute/` (Child 3) and external/third-party plugins | Subscribes to SLA transitions for configured `when sla` probes | New consumer; works internal and forked |
| Engine op `ze-iface:resolve` (`rpc.MethodIfaceResolve`) | writer | `pkg/plugin/sdk/sdk_iface_resolve.go` `(*Plugin).ResolveInterface` (Child 1), called by `sla` and `policyroute` | Follows `sdk_owned_devices.go` `engineOperationResult` pattern | New additive ConfigureSafe engine op |
| Engine op `ze-iface:resolve` (`rpc.MethodIfaceResolve`) | reader | `internal/component/iface/cmd/register_resolve.go` `ifaceResolveHandler` (Child 1), declared in `internal/component/iface/yang/ze-iface-owned-api.yang` | Calls `iface.EnsureBackend()`, `iface.Resolve`, and `iface.Addresses` | New additive ConfigureSafe engine op |
| Engine op `ze-firewall:tables-replace` (`rpc.MethodFirewallTablesReplace`) | writer | `pkg/plugin/sdk/sdk_firewall_tables.go` `(*Plugin).FirewallTablesReplace`, called by `policyroute` (Child 3) | Passes optional `Policy` + `TermFamilies` (`omitempty`) beside `Section` | Backward-compatible additive `Policy` and `TermFamilies` fields |
| Engine op `ze-firewall:tables-replace` (`rpc.MethodFirewallTablesReplace`) | reader | `internal/component/firewall/register_contribution.go` `tablesReplaceHandler` (Child 3), declared in `internal/component/firewall/yang/ze-firewall-api.yang` | Builds `policygroup.FromSection` and applies per-term `TermFamilies` constraint when supplied | Backward-compatible extension for `@group` sets and family narrowing |
| RPC `ze-sla:show-probe` | writer | `internal/plugins/sla/cmd/` (Child 1) | Standard YANG RPC handler | New additive RPC |
| RPC `ze-sla:show-probe` | reader | CLI/SSH/REST/gRPC/Web/MCP dispatcher and `internal/plugins/policyroute/` (Child 3) | Startup/reconnect snapshot sync | New additive consumers |

### Integration Points
- `internal/core/probe.OpenICMP` and `WriteICMPEcho` - extended in Child 1 with variadic socket options (`WithDevice`, `WithDSCP`) and buffer-first echo encoding while preserving all existing callers.
- `internal/plugins/sla` - new `ze_sla`-gated edge plugin in Child 1 (extended with STAMP in Child 2).
- `internal/plugins/policyroute` - extended in Child 3 with `when sla`, `then interface`, IPv6 `next-hop`, and active-rule `ze_pr` toggling.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Probers feed evaluator; evaluator emits EventBus/RPC; `policyroute` updates kernel routes via netlink |
| No unintended coupling (components stay isolated) | Yes | `sla` knows nothing about `policyroute`; `policyroute` subscribes via EventBus/RPC and never imports `sla` Go packages |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `probe.OpenICMP`, `iface.Resolve`/EventBus, `rpc.MethodFirewallTablesReplace`, `core/dscp`, `core/clock`, `core/bufpool`, `iprule`, and `policyroute` mark/table allocator |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Child 1 evaluator uses pre-allocated fixed rings and `probe.WriteICMPEcho` into pooled buffers; Child 2 STAMP uses pooled buffers and `WriteTo(buf, off) int` |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | `sla` registers via `registry.Register` (`init()`), prober types register via `sla` prober registry, `ze_sla` gates composition root |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Checked `feature-gates.txt`, `internal/component/plugin/all`, `internal/component/config/yang`, `internal/core/diagnostic`; all derive from registrations and `./le repo update` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | All three child specs remain post-release (`plan/post-release/features/`, `Priority: P3`) | `ai/META-DECISIONS.md` release scope rule and user confirmation at Step 1 gate | Would need to move to `plan/release/features/` if promoted to first release | Owner confirmation | unvalidated |
| A-2 | Immediate route/table switchover on SLA failover (without conntrack flow pinning) meets initial SD-WAN tunnel and failover requirements | User approval at Step 3 Design gate | NATed DIA TCP connections reset on switchover; conntrack pinning would be a separate follow-up spec | Functional and Linux netns failover tests in Child 3 | unvalidated |
| A-3 | `policyroute` is the only initial consumer of SLA state; static routes and BGP attach later via the same EventBus/RPC seam | User confirmation at Step 1 gate | Adding another consumer later must not require changing the `(sla, state-change)` contract | Contract test on EventBus payload in Child 1 | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Brownout oscillation causes rapid path flapping between primary and secondary tunnels | Switchover counter increments repeatedly in `show policy routes` / `ze_sla_probe_transitions_total` | Rolling window + `fail-count` / `recover-count` + `hold-down` timer before preempting back to higher priority |
| R-2 | Child 1, Child 2, and Child 3 drift on event payload or cross-gate `ze:reference` schema wiring | `RefuseUnheldCompiledRegistrations` fails on `ze_policyroute`-without-`ze_sla` build | Place the `when sla` YANG augment behind `ze_sla && ze_policyroute` and test both build-tag combinations |
| R-3 | All candidate paths become simultaneously unreachable | All probes enter `down` state | Explicit `on-all-failed` leaf defaulting to `best-available` (holds highest-priority configured path when all are 100% unreachable rather than silently leaking to `main-table`), with explicit `main-table` and `drop` options |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Incorrect SLA evaluation could steer policy-routed traffic to a degraded or wrong path; existing static `policy route` rules and builds without `ze_sla` are unaffected. |
| How is it reverted? | Each child spec lands independently and reverts cleanly per child commit; removing `sla {}` and `when sla` config restores static routing immediately. |
| Who else touches this path? | `plan/post-release/features/spec-policyroute-reload-make-before-break.md` and `plan/post-release/features/spec-vrf-0-umbrella.md` touch `internal/plugins/policyroute/`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `sla {}` config + `policy route ... when sla ...` config | → | `sla` prober -> evaluator -> EventBus `(sla, state-change)` -> `policyroute` active-rule switch | `TestSLAPolicyRouteEndToEndFailover` (Linux netns integration test in Child 3) |
| `sla {}` STAMP probe + reflector config (after Child 2) | → | `sla/stamp` sender -> reflector -> evaluator -> `policyroute` | `TestSTAMPFailoverDrivesPolicyRoute` (Linux netns integration test after Child 2 + Child 3) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Child 1 (`spec-sla-1-engine-and-probers.md`), Child 2 (`spec-sla-2-stamp.md`), and Child 3 (`spec-sla-3-policy-routing.md`) are all closed | An operator can configure `sla` profiles and ICMP, HTTP, DNS, and STAMP probes against tunnel or interface targets, inspect live SLA metrics via `show sla probe`, `show sla profile`, `show sla reflector`, and Prometheus, and gate ordered `policy route` rules with `when { sla <probe> <state>; }` across `table`, IPv4/IPv6 `next-hop`, or egress `interface` targets | Existing static `policy route` rules (`accept`, `drop`, `continue`, `table`, IPv4 `next-hop`) remain supported unchanged |
| AC-2 | Primary tunnel degrades past configured latency, jitter, or loss thresholds in a Linux namespace topology while secondary tunnel meets SLA | The evaluator transitions the primary probe after `fail-count`, emits `(sla, state-change)`, and `policyroute` deactivates the `when { sla primary healthy; }` rule in `ze_pr` via `p.FirewallTablesReplace` while preserving marks/`ip rule`s/auto-tables via `replaceRules` so traffic shifts to the secondary rule, holding off preemption back to primary for `hold-down` seconds after `recover-count` healthy evaluations | In-flight packets already queued on the primary interface before `ze_pr` swap completes drain on the old path |
| AC-3 | All primary `when sla` rules become inactive simultaneously | Traffic falls through in declared rule order to the operator's explicit fallback rule (`accept`, `drop`, or a `degraded`-state rule) | Explicit ordered trailing rules replace implicit fallback modes so traffic behavior is always stated explicitly in config |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures ICMP, HTTP, or DNS probes on two WAN/tunnel interfaces and ordered `policy route` `when sla` rules | YANG config -> `sla` -> evaluator -> EventBus -> `policyroute` -> `ze_pr` rule toggle | `TestSLAPolicyRouteEndToEndFailover` |
| 2 | Configures STAMP probes on two tunnels (after Child 2) and ordered `policy route` `when sla` rules | YANG config -> `sla/stamp` -> evaluator -> EventBus -> `policyroute` -> `ze_pr` rule toggle | `TestSTAMPFailoverDrivesPolicyRoute` |
| 3 | Inspects probe health and active policy-route path via CLI/API | `show sla probe` + `show policy routes` -> RPC dispatch -> structured JSON/table output | `test/plugin/sla-policyroute-failover.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| Covered in child specs (`spec-sla-1`, `spec-sla-2`, `spec-sla-3`) | Each child spec owns its unit tests | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Covered in child specs | Profile thresholds, intervals, hold-down, DSCP, priorities, STAMP ports | See child specs | See child specs | See child specs |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `sla-policyroute-failover` | `test/plugin/sla-policyroute-failover.ci` | Full config parse, `show sla probe`, simulated degradation, and `show policy routes` active rule toggle | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `stamp-twamp-interop` | `test/interop/scenarios/stamp-twamp-interop/` | External RFC 8762 / TWAMP-Light peer (owned by Child 2) | Wire interoperability of STAMP Session-Sender and Session-Reflector | |

## Subsystems changed

- `internal/core/probe` - add variadic `SocketOption` (`WithDevice`, `WithDSCP`, applied to both raw and datagram ICMP sockets) to `OpenICMP` and buffer-first `WriteICMPEcho` (Child 1)
- `internal/component/iface/cmd` - add ConfigureSafe `rpc.MethodIfaceResolve` (`ze-iface:resolve`) calling `iface.EnsureBackend()` then `iface.Resolve`/`Addresses` (Child 1)
- `internal/component/iface/yang` - declare `rpc resolve` (`ze:method "ze-iface:resolve"`) in `ze-iface-owned-api.yang` (Child 1)
- `internal/component/firewall` - declare optional `policy` and `term-families` inputs on `rpc tables-replace` in `yang/ze-firewall-api.yang`, and extend `tablesReplaceHandler` + `ParseFirewallConfig` options to apply `policygroup.FromSection` and per-term `TermFamilies` narrowing (Child 3)
- `pkg/plugin/rpc` - add `MethodIfaceResolve` request/response types (Child 1) and optional `Policy` + `TermFamilies` fields on `FirewallTablesReplaceInput` (Child 3)
- `pkg/plugin/sdk` - add `(*Plugin).ResolveInterface` over `engineOperationResult` (Child 1)
- `internal/plugins/sla` - new `ze_sla`-gated edge plugin owning SLA config (`RegisterServiceBlock`/`RegisterDefinitionBlock`), prober registry, evaluator, ICMP/HTTP/DNS probers (using `ResolveDNS` for non-IP hostnames), CLI/RPC, metrics, Stage 1 runtime doctor checks (Child 1), isolated nested `policyroute/yang/` (`ze_policyroute internal/plugins/sla/policyroute`, automatic `ze_sla && ze_policyroute` gate) for Child 3, and STAMP sender/reflector (Child 2)
- `internal/plugins/policyroute` - add `when sla` condition filtering, `then interface` and IPv6 `next-hop` target support, cross-gate coupling (`OptionalDependencies: ["sla"]` + `ConfigNeeds`, `StartAfter: ["interface"]`), generalized IPv4/IPv6/`LinkIndex` auto-routes, EventBus + `OnAllPluginsReady`/reload snapshot sync, uniform `p.FirewallTablesReplace` + `p.ResolveInterface` parity, active-rule `ze_pr` re-emission preserving marks/`ip rule`s/auto-tables, and enriched show output (Child 3)

### Integration Checklist

| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/sla/yang/` (Child 1, Child 2), `internal/component/iface/yang/ze-iface-owned-api.yang` (Child 1), `internal/component/firewall/yang/ze-firewall-api.yang` (Child 3), `internal/plugins/policyroute/yang/ze-policyroute-conf.yang` (Child 3), and isolated `internal/plugins/sla/policyroute/yang/` (`ze_policyroute internal/plugins/sla/policyroute` in `feature-gates.txt`, Child 3) |
| YANG validation constraints | Yes | Native `range`, `enumeration`, `units`, `leafref`, and `ze:reference` across Child 1, Child 2, and Child 3 YANG modules |
| YANG custom validators | Yes | `ze:reference "sla-probe"` registered by `internal/plugins/sla` and referenced only inside the `ze_sla && ze_policyroute` augment |
| CLI commands/flags | Yes | `show sla`, `show sla probe`, `show sla profile`, `show sla reflector`, and enriched `show policy routes` |
| CLI grammar (keyword before value) | Yes | Singular command paths with default `\| limit name <name>` selectors per `ai/rules/cli.md` |
| Editor autocomplete | Yes | Driven by YANG enums, `leafref` (profile), and `ze:reference` (probe) |
| Functional test for new RPC/API | Yes | `test/parse/sla-*.ci` and `test/plugin/sla-*.ci` across Child 1, Child 2, and Child 3 |
| Pipe completeness | Yes | All `show sla` and `show policy routes` outputs routed through standard command/pipe machinery |
| Env var registration | Yes | Test-only `ze.sla.test-parallel` (owned by Child 2) |
| Doctor check for runtime dependencies | Yes | Stage 1 `sdk.Registration.DoctorChecks`/`OnDoctorCheck` for runtime checks (`CAP_NET_RAW`, unresolved interfaces, STAMP bind) + config-phase checks via `registry.DoctorCheckDef` |
| Doctor code per problem class | Yes | Diagnostic codes registered in `internal/plugins/sla/register_doctor_codes.go` and `internal/plugins/policyroute/register_doctor_codes.go` |
| Prometheus counters/metrics | Yes | `ze_sla_probe_rtt_seconds`, `ze_sla_probe_jitter_seconds`, `ze_sla_probe_loss_ratio`, `ze_sla_probe_state`, `ze_sla_probe_transitions_total`, and `ze_policyroute_sla_switchovers_total` |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP SAFI, capability, or path attribute changes |

### Documentation Update Checklist (BLOCKING)

| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/sla-prober.md` (Child 1), `features/policy-routing.md` (Child 3) |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` (add `sla` section reference) |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md`, `feature-gates.txt` |
| 6 | Has a user guide page? | Yes | `docs/guide/sla.md` (new), `docs/guide/policy-routing.md` (updated in Child 3) |
| 7 | Wire format changed? | Yes | `docs/architecture/sla/stamp-wire.md` (Child 2) |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` and `docs/architecture/iface/logical-name-resolution.md` (ConfigureSafe `ze-iface:resolve` + `(*sdk.Plugin).ResolveInterface` in Child 1; optional `Policy` field on `FirewallTablesReplaceInput` in Child 3) |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc8762.md` and regenerated `docs/features/rfc-status.md` (Child 2) |
| 10 | Test infrastructure changed? | No | Uses existing Go unit, Linux netns, `.ci`, and interop lab harnesses |
| 11 | Affects daemon comparison? | No | No comparison claim changes until feature reaches Supported |
| 12 | Internal architecture changed? | Yes | `docs/architecture/sla/README.md`, `docs/architecture/policyroute/policy-routing.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/architecture/diagnostics/active-probes.md`, `docs/architecture/iface/logical-name-resolution.md`, `docs/architecture/api/process-protocol.md` |
| 13 | Route metadata keys added/changed? | No | No BGP/RIB route metadata keys touched |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` and `docs/architecture/sla/README.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/plugin-overview.md`, `docs/features/plugins.md`, `ai/INDEX.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/policyroute/policy-routing.md` and `docs/architecture/diagnostics/active-probes.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/policy-routing.md` (updated in Child 3) |

## Design presentation

### What changes

Ze gains a standalone, compile-out-able SLA probing plugin (`internal/plugins/sla/`, gated by `ze_sla`) supporting ICMP, HTTP, DNS (Child 1), and RFC 8762 STAMP (Child 2, skeleton pending RFC extraction) against any tunnel or interface target, feeding a single rolling-window SLA evaluator with hysteresis (`fail-count`, `recover-count`, `hold-down`), backed by a ConfigureSafe `ze-iface:resolve` engine op for cross-process logical interface resolution. `policy route` (Child 3) gains a `when { sla <probe> <state>; }` condition (isolated in `internal/plugins/sla/policyroute/yang/` under automatic `ze_sla && ze_policyroute` gating, with `OptionalDependencies: ["sla"]` + `ConfigNeeds`) and `then interface` / IPv6 `next-hop` targets, contributes `ze_pr` with `@group` sets via extended `p.FirewallTablesReplace`, and toggles active rules on live SLA transitions while `replaceRules` preserves installed fwmarks, `ip rule`s, and deduplicated auto-tables.

### Before and after

1. **Probing path quality:** Before, operators can only run one-shot `show ping` or binary up/down BFD sessions; there is no continuous latency/jitter/loss evaluation. After, operators configure `sla { profile ...; probe ...; }` and inspect live RTT, jitter, loss, and health state via `show sla probe` and `ze_sla_*` Prometheus metrics.
2. **Policy-route steering:** Before, a `policy route` rule points at one fixed `next-hop` (IPv4 only) or `table` and keeps forwarding into a degraded tunnel until manual intervention. After, ordered rules match `when { sla wan1 healthy; }` ahead of secondary and fallback rules, moving traffic when a tunnel breaches latency, jitter, or loss thresholds and preempting after Child 1's `hold-down` timer expires.
3. **Tunnel endpoint probing (Child 2):** Once Child 2 finishes RFC 8762/8972 extraction and design approval, Ze adds STAMP Session-Sender and Session-Reflector for directional loss and jitter across Ze-to-Ze tunnels.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Place `sla` under `internal/component/sla/` | Violates `docs/architecture/module-tiers.md` Axis B because no other package imports `sla` in Go (consumers talk via EventBus + RPC) |
| Embed probing directly inside `internal/plugins/policyroute` | Couples STAMP and HTTP/DNS probing to Linux nftables `policyroute`, prevents reuse by static routes/BGP/VPP later, and forces live probe sockets to reconcile on every policy-route config edit |
| Reuse `bgp-healthcheck` shell-command probes | Shells out to external binaries (unavailable on gokrazy), lacks rolling-window latency/jitter/loss, and is coupled to BGP watchdog |
| Single monolithic spec covering engine, STAMP RFC 8762, and `policyroute` | Mixes RFC protocol conformance (requiring full RFC 8762/8972 extraction) with forwarding and policy-routing changes in one unwieldy review unit |

### Documents departed from

- `docs/architecture/policyroute/policy-routing.md`, section `One terminal action per rule`: previously stated `"Only one of accept, drop, table or next-hop is allowed."`. After Child 3 (building on explicit rule disposition), `policy route` separates explicit rule disposition (`accept`, `drop`, `continue`) from forwarding targets (`table`, IPv4/IPv6 `next-hop`, egress `interface`), and `policy-routing.md` is updated alongside the code.
- `docs/architecture/policyroute/policy-routing.md`, section `The registry pattern this reinforces`: previously stated ``"`firewall.RegisterTables("policy-routes", tables)` followed by `firewall.ApplyAll()` is how a non-firewall plugin contributes nftables tables."``. After Child 3, `policy-routes` contributes `ze_pr` via ConfigureSafe `p.FirewallTablesReplace` (extended with optional `Policy` + `TermFamilies` in Go and `ze-firewall-api.yang`) across both internal and forked placements with generation cleanup, and `policy-routing.md` plus `table-ownership-and-shutdown-flush.md` are updated in Child 3.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Spec structure | (a) Umbrella + 3 child specs; (b) single spec | (a) Umbrella + 3 child specs (decided 2026-12-17) |
| C-2 | STAMP reflector and first consumer | (a) Include both STAMP Sender and Reflector, scope first consumer to `policyroute` via reusable EventBus/RPC seam; (b) Sender only | (a) Sender + Reflector, `policyroute` first via reusable seam (decided 2026-12-17) |
| C-3 | SLA path-selection syntax in `policy route` | (a) Condition `when { sla <probe> <state>; }` gating ordered `policy route` rules (each with `then` target + explicit `accept`/`drop`/`continue`); (b) nested `then { path-group { on-all-failed ...; path ...; } }` | (a) Condition `when { sla <probe> <state>; }` inside `when`, leaving `then` strictly for forwarding target and disposition (superseded earlier `on-all-failed` choice; decided 2026-12-27) |

## Implementation Steps

1. **Phase 1: Child 1 (`spec-sla-1-engine-and-probers.md`)** -- implement `internal/core/probe.OpenICMP` variadic options + `WriteICMPEcho`, ConfigureSafe `ze-iface:resolve` (`internal/component/iface/cmd/`, `pkg/plugin/rpc/`, `pkg/plugin/sdk/`), `internal/plugins/sla/` edge plugin, evaluator, ICMP/HTTP/DNS probers, EventBus `(sla, state-change)`, snapshot RPC, singular CLI, metrics, and Stage 1 runtime doctor checks.
   - Tests: Child 1 wiring, unit, boundary, and `.ci` tests.
   - Verify: all Child 1 acceptance criteria pass and Child 1 closes cleanly.
2. **Phase 2: Child 2 (`spec-sla-2-stamp.md`)** -- fetch RFC 8762 + RFC 8972 full texts, author `standards/rfc/short/rfc8762.md` via `/ze-rfc`, complete Child 2 design approval, implement STAMP Sender and Reflector inside `internal/plugins/sla/stamp/`, and prove RFC 8762 interop.
   - Tests: Child 2 RFC-tagged unit, discrimination records, `.ci`, and interop tests.
   - Verify: all Child 2 acceptance criteria pass and Child 2 closes cleanly.
3. **Phase 3: Child 3 (`spec-sla-3-policy-routing.md`)** -- add isolated `internal/plugins/sla/policyroute/yang/` (`ze_policyroute internal/plugins/sla/policyroute` in `feature-gates.txt`) with `when { sla <probe> <state>; }`, add `then interface` and IPv6 `next-hop` targets, extend `FirewallTablesReplaceInput` + `ze-firewall-api.yang` + `tablesReplaceHandler` with optional `Policy` and `TermFamilies`, extend `internal/plugins/policyroute/` with cross-gate coupling (`OptionalDependencies: ["sla"]` + `ConfigNeeds`), generalized IPv4/IPv6/`LinkIndex` auto-routes, EventBus + `OnAllPluginsReady`/reload snapshot sync, uniform `p.FirewallTablesReplace` + `p.ResolveInterface` parity, active-rule `ze_pr` toggling preserving marks/`ip rule`s/auto-tables, and end-to-end Linux netns failover tests.
   - Tests: `TestSLAPolicyRouteEndToEndFailover`, `TestSTAMPFailoverDrivesPolicyRoute`, and `test/plugin/sla-policyroute-failover.ci`.
   - Verify: all Child 3 and umbrella acceptance criteria pass, then close umbrella.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N and child spec boundary matches its owning child spec |
| Feature completeness | End-to-end path from config -> prober -> evaluator -> EventBus -> `policyroute` -> kernel routing is verified internal and forked |
| Correctness | Hysteresis (`fail-count`, `recover-count`, `hold-down`) avoids flapping; ordered `when sla` rules and fallback rules stay explicit |
| Naming | YANG leaves are kebab-case, unit-free with `units` statements; singular command names; JSON keys kebab-case; metrics prefixed `ze_sla_` |
| Data flow | `policyroute` never imports `internal/plugins/sla`; `sla` never imports `policyroute`; `ze_pr` nftables untouched on SLA failover |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, every `Warn`/`Error` line names its registered doctor code, and runtime checks register via Stage 1 `sdk.Registration.DoctorChecks` (`ai/rules/user-facing-errors.md`) |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Child 1 (`spec-sla-1-engine-and-probers.md`) implemented and closed | Child 1 closure commits landed |
| Child 2 (`spec-sla-2-stamp.md`) designed, implemented, and closed | Child 2 closure commits landed and `./le rfc check` clean on RFC 8762 |
| Child 3 (`spec-sla-3-policy-routing.md`) implemented and closed | `TestSLAPolicyRouteEndToEndFailover` and `TestSTAMPFailoverDrivesPolicyRoute` green on Linux |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | Reject malformed targets, URL schemes outside `http`/`https`, out-of-range DSCP/timers, and unresolved probe references at commit |
| SSRF / probe bounding | HTTP/DNS probes cap response body reads, disable untrusted redirect loops by default, and enforce strict timeouts |
| Reflector abuse (Child 2) | STAMP reflector enforces symmetric size, `policy:source-access` `allow-from`, packet size ceiling, and per-source rate limit |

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
| Edge plugin `internal/plugins/sla/` gated by `ze_sla` | `internal/component/sla/` | Nothing outside `sla` imports it in Go; satisfies `docs/architecture/module-tiers.md` Axis B |
| EventBus `(sla, state-change)` + snapshot RPC seam | In-process-only `api.GetService()` pointer | Works identically whether `policyroute` runs internal or forked (`ai/doors/system.md`) |
| Isolated `internal/plugins/sla/policyroute/yang/` + `OptionalDependencies`/`ConfigNeeds` | Putting `ze:reference "sla-probe"` in `ze-policyroute-conf.yang` or `internal/plugins/sla/yang/` | Preserves both `ze_policyroute && !ze_sla` (`RefuseUnheldCompiledRegistrations`) and `ze_sla && !ze_policyroute` (`./le arch tier check`, `./le yang glue check`) and declares cross-gate coupling per `feature-gates.md` |
| `when { sla <probe> <state>; }` gating active rules in `ze_pr` while preserving marks/`ip rule`s/auto-tables | Nesting `then { path-group { ... } }` or recompiling tables with new fwmark allocations | Keeps SLA failure conditions in `when`, keeps `then` strictly for forwarding target and explicit `accept`/`drop`/`continue` disposition, and keeps configured fwmarks and auto-tables invariant |

## Known Limitations

- Immediate netlink route/table switchover does not pin existing NATed TCP connections via conntrack marks; conntrack flow pinning is a separate future enhancement if needed for NATed local Internet breakout.
- Static route failover, BGP route-policy SLA triggers, and PPP LCP Echo ingestion into the SLA evaluator are intentionally out of scope for this set and will plug into the same `(sla, state-change)` EventBus/RPC seam in future specs.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced (RFC 792 exists; Child 2 stays `skeleton` until RFC 8762/8972 extraction runs)
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-3 all demonstrated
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
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-sla-0-umbrella.md` only, in the same `./le commit create` script
