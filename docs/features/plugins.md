# Plugins

### Storage & Policy

| Plugin | Description |
|--------|-------------|
| bgp-rib | Mandatory Route Information Base -- stores received/sent routes (queried through `show rib bgp` via the `bgp` provider's hidden `request bgp rib query-routes` command) and restores eligible in-memory sent history on peer reconnect. No durable daemon or plugin restart storage. See [migration](../guide/plugins.md#migrating-from-bgp-persist). |
| bgp-adj-rib-in | Adj-RIB-In -- raw hex replay of received routes, including pre-policy retention of ingress-denied UPDATEs (`update-filtered`) for `rs-client true` peers (RFC 7947 Section 2.1) <!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- handleReceivedStructured --> |
| bgp-rs | Route server -- client-to-client route reflection (RFC 7947). Forwards via the typed `Plugin.ForwardCached` / `ReleaseCached` fast path (rs-fastpath-3): DirectBridge in-process, `ze-plugin-engine:forward-cached` over newline-framed YANG RPC for out-of-process plugins. No text-RPC tokenise on the hot path. `bgp-adj-rib-in` is an optional dep; when absent, forwarding still works and replay-on-peer-up is disabled with a WARN. |
| bgp-watchdog | Deferred route announcement with named watchdog groups |
| bgp-healthcheck | Service healthcheck with FSM-controlled route announcement/withdrawal via watchdog groups. [Guide](../guide/healthcheck.md) |

### Route Filters

External plugins can filter routes on import and export. Configure each direction
per peer, per group, or globally:

```text
filter {
    import {
        filters [ bgp-filter-community:ingress ];
        final accept;
    }
    export {
        filters [ bgp-filter-community:egress ];
        final accept;
    }
}
```
Each configured direction requires a final decision, even with no active filters.
References name filter instances or use the explicit `<plugin>:<filter>` form.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

Each filter sees the previous filter's output. An `accept` response continues,
a `reject` response stops the chain, and a `modify` response supplies field
changes. The final decision applies after the filters pass. A raw payload rewrite
stops later filters but still receives the final decision.
<!-- source: internal/component/bgp/policychain/chain.go -- Chain.run, rawOutcome, endFinal -->
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

Three filter categories:

| Category | Behavior | Example |
|----------|----------|---------|
| Mandatory | Ze inserts it when the peer's configuration needs it, and a chain cannot name, move or deactivate it | `bgp-role:otc-ingress` (RFC 9234), on a peer with `role import` |
| Default | Ze inserts it, and a peer's chain can turn it off with `inactive:` | `bgp-rs:transparency` (RFC 7947), toward a route-server client |
| User | Only present when explicitly configured | `bgp-filter-community:ingress`, `bgp-filter-community:egress` |

<!-- source: internal/component/plugin/registry/registry.go -- FilterTypes and the mandatory/default/user filter categories -->

<!-- source: internal/component/bgp/plugins/rib/register.go -- bgp-rib -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/register.go -- bgp-adj-rib-in -->
<!-- source: internal/component/bgp/plugins/rs/register.go -- bgp-rs -->
<!-- source: internal/component/bgp/plugins/watchdog/register.go -- bgp-watchdog -->
<!-- source: internal/component/bgp/plugins/healthcheck/register.go -- bgp-healthcheck -->

### Protocol

| Plugin | Description |
|--------|-------------|
| bgp-gr | Graceful Restart (RFC 4724) and Long-Lived GR (RFC 9494) state machine |
| bgp-aigp | Accumulated IGP Metric (RFC 7311) |
| bgp-rpki | RPKI origin validation via RTR protocol (RFC 6811, RFC 8210). Declares `show bgp rpki` and the `summary` pipe alias over it. [Guide](../guide/rpki.md) |
| bgp-rpki-decorator | Correlates UPDATE + RPKI events into merged update-rpki events |
| bgp-route-refresh | Route Refresh handling (RFC 2918, RFC 7313) |
| bgp-role | BGP Role capability enforcement (RFC 9234) |
| bgp-llnh | Link-local next-hop for IPv6 (RFC 2545) |
| bgp-hostname | FQDN capability for peer identification |
| bgp-softver | Software version capability advertisement |
| bgp-filter-community | Community tag, strip and relation-tag chain members (standard, large, extended) |
| bgp-filter-irr | IRR-based prefix-list filter from whois queries (replaces bgpq4 workflow) |
| bgp-filter-path-asn | Named reject-asn list: rejects a route whose AS_PATH carries a listed ASN at a listed position (RFC 7454 Section 9) |
| loop | Route loop detection (RFC 4271 S9, RFC 4456 S8) |

<!-- source: internal/component/bgp/plugins/gr/register.go -- bgp-gr -->
<!-- source: internal/component/bgp/plugins/rpki/register.go -- bgp-rpki -->
<!-- source: internal/component/bgp/plugins/rpki_decorator/register.go -- bgp-rpki-decorator -->
<!-- source: internal/component/bgp/plugins/route_refresh/register.go -- bgp-route-refresh -->
<!-- source: internal/component/bgp/plugins/role/register.go -- bgp-role -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/register.go -- bgp-filter-path-asn -->
<!-- source: internal/component/bgp/plugins/llnh/register.go -- bgp-llnh -->
<!-- source: internal/component/bgp/plugins/hostname/register.go -- bgp-hostname -->
<!-- source: internal/component/bgp/plugins/softver/register.go -- bgp-softver -->
<!-- source: internal/component/bgp/plugins/aigp/register.go -- bgp-aigp -->
<!-- source: internal/component/bgp/plugins/filter_community/register.go -- bgp-filter-community -->
<!-- source: internal/component/bgp/plugins/filter_irr/register.go -- bgp-filter-irr -->
<!-- source: internal/component/bgp/reactor/filter/register.go -- loop -->

### Infrastructure

| Plugin | Description |
|--------|-------------|
| address-group | Sourced `policy address-group` owner (`url` HTTP/HTTPS prefix lists and `dns` TTL-scheduled names): persists validated raw datasets and bounded change history in `statestore`, emits `address-group:dataset-stored`, enriches `show firewall ruleset`, and serves `show`/`update`/`clear policy address-group`. |
| interface | OS network interface monitoring and management via kernel or VPP. Publishes interface and address events to the bus. |
| iface-ra | IPv6 Router Advertisement sender (RFC 4861) for a LAN interface unit: prefixes for SLAAC, the M and O flags, and RDNSS resolvers (RFC 8106). Linux and kernel backend only. |
| static | Config-driven static routes with ECMP. A route of the main table or of a network instance is a Loc-RIB path that `rib { distance { static } }` ranks against other protocols, and the FIB plugin programs the winner; a named-table route is programmed directly into its table. |
| connected | Redistributes directly connected interface prefixes, each in the table of its network instance, and inserts each one into the Loc-RIB at `rib { distance { connected } }`. It registers that the OS installs its routes, so a connected winner withdraws Ze's route rather than adding one. |
| kernel | Redistributes externally-installed kernel routes of the main table. |
| rib | System RIB selection by administrative distance. |
| fib-kernel | Programs OS routes from the system RIB. |
| fib-vpp | Programs VPP routes from the system RIB. |
| sysctl | Kernel tunable management with default, transient, and config layers. |
| traffic | Traffic control lifecycle and backend dispatch. |
| vpp | VPP lifecycle and telemetry. |
| cos | 802.1p class-of-service profile definitions. Named QoS maps, dynamic per-subscriber CoS via RADIUS. |
| dnsresolver | LAN DNS resolver (`service dns-resolver`): a caching forwarder that checks `allow-from` and `deny-from` before answering recursive queries on the configured listeners. No recursion from the root, no DNSSEC validation. [Guide](../guide/dns-resolver.md) |
| crashes | Crash capture: recovers the kernel crash record the previous boot left, once at daemon start, and serves `show crashes`. Its engine is a no-op that nothing auto-loads. |
| container | OCI container runtime (`ze_container`, Linux): patched `libcontainer` supervision, digest-addressed image store, bridge networking, operator surface, periodic report-only `health-check` probes (doctor check `container-unhealthy` order `811`, `ze_container_instance_healthy` and `ze_container_instance_health_checks_total`), and interactive/piped/bounded container shells (`request container shell name`, `show container session list`, `delete container session id`). [Guide](../guide/containers.md), [Shell Guide](../guide/container-shell.md) |
| bgp-nlri-srpolicy | SR-Policy NLRI (SAFI 73) with Tunnel Encapsulation attribute. |

<!-- source: internal/plugins/addressgroup/register.go -- address-group -->
<!-- source: internal/component/iface/register.go -- interface -->
<!-- source: internal/plugins/crashes/register.go -- crashes -->
<!-- source: internal/plugins/dnsresolver/register.go -- dnsresolver -->
<!-- source: internal/plugins/iface/ra/register.go -- iface-ra -->
<!-- source: internal/plugins/static/locrib.go -- applyProgrammed: Loc-RIB path, or named-table direct write -->
<!-- source: internal/plugins/connected/events/events.go -- RegisterOSInstalled declaration -->

### Plugin Health Metrics

Plugin infrastructure exposes per-plugin Prometheus metrics for operational visibility:

| Metric | Type | Description |
|--------|------|-------------|
| `ze_plugin_status{plugin}` | Gauge | Current plugin stage (0=init, 6=running). Absent when disabled. |
| `ze_plugin_restarts_total{plugin}` | Counter | Cumulative restart count. |
| `ze_plugin_events_delivered_total{plugin}` | Counter | Total events enqueued to plugin. |

When a plugin is disabled (restart limit exceeded), its metrics are deleted rather than showing a stale value.

## Plugin Failure Policy

A plugin declares what its own failure means, in its Stage-1 registration:
`restart`, `ignore` or `fatal`. Ze restarts it, carries on without it, or stops
with exit status 1.
A plugin that declares nothing is carried on without. The `respawn` leaf of a
`bus { endpoint <name> { external { ... } } }` block states what the operator expects, and a
configuration asking to restart a plugin that declares it must not be restarted
stops ze at startup rather than picking a side. `docs/guide/plugins.md` carries
the table an operator needs.

A configured plugin left down, by its policy, the restart limit, a failed
restart or a failed startup handshake, is named by `ze doctor` under
`doctor-plugin-stopped` with the reason, and `ze request plugin restart <name>`
starts it again without restarting ze. Tab after the command offers every
configured plugin and says whether it is running.

<!-- source: internal/component/plugin/process/stopped.go -- RecordStop, RestartCommand -->
<!-- source: internal/component/plugin/server/register_plugin_restart.go -- handlePluginRestart, completePluginRestart -->
<!-- source: pkg/plugin/rpc/enums.go -- FailurePolicy -->
<!-- source: internal/component/plugin/server/failure_policy.go -- (*Server).applyFailurePolicy -->

## Stop Drain Registration

A plugin participates in Ze's pre-stop routing drain by setting `DrainBudget`
(in seconds, up to `rpc.DrainCeilingSeconds`, 60 s) in its Stage-1 registration
and registering an `OnDrain` callback through the SDK. Stage-1 validation
refuses a negative budget, a budget above the ceiling, or a budget declared
without an `OnDrain` handler, and also refuses any loaded plugin named by a
`redistevents.DrainedBy` disposition that omitted either `OnDrain` or a
positive `DrainBudget`.

When the daemon stops or restarts (`BeginDrain`), the plugin server fans out
one `ze-plugin-callback:drain` RPC in parallel through long-lived
per-generation drain callers, passing the stop kind (`stop` or `restart`),
optional restart cause (`in-place` or `reboot`), an empty `NetworkInstances`
slice, and the hub deadline. When a live reload deletes or rebinds named
network instances (`BeginInstanceDrain`), the server drains only callers that
own a `network/instance/*/` config root (`drainCaller.instanceAware`), passing
the removed instance names in `DrainInput.NetworkInstances`. Inside each plugin,
the SDK runs `OnDrain` on a dedicated long-lived per-connection `drainWorker` so
the main event loop continues answering operational `show` commands during the
wait; scoped instance drains run repeatably without latching `stopping`, while
daemon stop/restart latches `stopping` and preempts any active scoped drain.

<!-- source: pkg/plugin/sdk/sdk_drain.go -- OnDrain, drainWorker -->
<!-- source: pkg/plugin/rpc/drain.go -- MethodDrain, DrainInput, DrainOutput, DrainCeilingSeconds -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateDrainDecl -->
<!-- source: internal/component/plugin/server/startup.go -- refuseUndrainedByProtocol -->
<!-- source: internal/component/plugin/server/drain.go -- BeginDrain, BeginInstanceDrain, DrainRound.Run, drainCaller, hasInstanceConfigRoot -->

<!-- source: internal/component/plugin/process/manager.go -- pluginMetrics -->
