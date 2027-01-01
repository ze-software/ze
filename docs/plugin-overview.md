# Plugin Architecture

An overview of Ze's plugin system. For writing your own plugins, see
[plugin-development/](plugin-development/). For the full plugin user guide, see
[guide/plugins.md](guide/plugins.md).

## Concept

Most runtime features beyond the core engine are registered components or plugins.
Plugins handle RIB storage, route reflection, graceful restart, RPKI validation,
NLRI encoding, FIB programming, route redistribution, DHCP/PXE helpers, L2TP
helpers, and backend integrations. Components such as interface, firewall,
traffic, VPP, LDP, RSVP-TE, IS-IS, OSPF, and flow export also register through
the same plugin registry when they need config-driven lifecycle or IPC. The engine discovers them
through registries and never imports implementation packages directly.
<!-- source: internal/component/plugin/registry/registry.go -- plugin registry -->
<!-- source: internal/component/plugin/all/all.go -- plugin blank imports -->

## Registration Pattern

Plugins register at startup via `init()` in a `register.go` file. Each plugin
provides a `Registration` struct declaring its name, dependencies, capability
decoders, config roots, event types, and YANG schema.

The "delete the folder" test: if you delete `internal/component/bgp/plugins/rib/`,
only RIB functionality disappears. The engine, reactor, FSM, and all other plugins
continue to work.
<!-- source: internal/component/bgp/plugins/rib/register.go -- bgp-rib plugin registration -->
<!-- source: internal/component/plugin/registry/registry.go -- Registration struct -->

### Module tiers (where a package lives)

Because components and plugins register the same way, the directory a package lives
in is decided by **dependency direction**, not by the registration mechanism:
`internal/core/` for libraries (not config-driven engines), `internal/component/`
for platform plugins that other plugins depend on (BGP, iface, the RIB),
`internal/plugins/` for edge plugins nothing depends on (NTP, static, IS-IS,
OSPF). A config-driven engine (`sdk.NewWithConn`) in the wrong tier fails the
`./le arch tier check` gate, as does a new `internal/core/` import of
`internal/component/` or `internal/plugins/` (core is the leaf tier; the
grandfathered pairs live in `internal/le/arch/tier/testdata/core_import_baseline.txt`).
Full rule and the audit tool:
[`ai/rules/architecture.md`](../ai/rules/architecture.md).
<!-- source: ai/rules/architecture.md -- tier taxonomy and the engine-placement gate -->
<!-- source: internal/le/arch/tier/actions.go -- Answer -->
<!-- source: internal/plugins/ospf/register.go -- OSPF edge plugin registration -->

OSPF is also a Loc-RIB source named `ospf`: SPF inserts one path per equal-cost
next-hop for intra-area and inter-area candidates, then leaves sysrib/fibkernel as
the only kernel FIB owner.
<!-- source: internal/plugins/ospf/spf/install.go -- ProtocolID and Installer Apply -->
<!-- source: internal/plugins/ospf/spf/interarea.go -- ComputeInterArea -->

## Invocation Modes

| Mode | Syntax | Transport |
|------|--------|-----------|
| Internal | `internal bgp-rib` or `ze.pluginname` | Goroutine + `net.Pipe()` + DirectBridge |
| Fork (default for external) | `pluginname` | Subprocess, TLS connect-back |
| Direct | `ze-pluginname` | Sync in-process call |
| Path | `/path/to/binary` | External binary, TLS connect-back |

Internal plugins bypass IPC serialization via DirectBridge for hot-path
performance. External plugins connect back to the engine's TLS listener and
authenticate with a token (`ZE_PLUGIN_HUB_TOKEN`).

A plugin that reaches daemon state a forked process does not hold declares
`RunsInProcessOnly` in its `Registration`. It then works only in internal
mode. Config validation refuses `process separate;` for it, and `ze doctor`
reports an `external` block that runs it under
`doctor-plugin-external-unsupported`. Both read the field, never a list of
plugin names. Such a plugin may leave `CLIHandler` nil, and `ze plugin <name>`
then prints why it cannot start and the `internal` endpoint to write. The shipped plugins that set it are the owners of a daemon
registry or backend (`bgp`, `interface`, `firewall`, `traffic`, `policy`) and
the plugins that call one directly, such as `dhcpserver`, `mrt` and
`ddos-local`. A plugin that needs only the event bus does not set it, because
the bus is a boundary that a forked plugin is meant to cross.
<!-- source: internal/component/plugin/registry/registry.go -- Registration.RunsInProcessOnly -->
<!-- source: internal/component/config/bus_validate.go -- ValidateBusConfig -->
<!-- source: internal/component/plugin/cli/main.go -- inProcessOnlyError -->

A filter plugin that needs fetched data before it can judge a peer's routes
declares `peers-wait`, answers `peer-ready`, and emits
`bgp:peer-readiness-changed` once it has the data a waiting peer lacked. All three
work for an internal and an external plugin. What Ze does with them today is in
[architecture/api/process-protocol.md](architecture/api/process-protocol.md),
"Peer readiness".
<!-- source: pkg/plugin/rpc/peer_ready.go -- PeerReadyInput, PeerReadyOutput -->
<!-- source: internal/component/plugin/doctor/check_external.go -- checkExternalInProcess -->
<!-- source: pkg/plugin/rpc/bridge.go -- DirectBridge implementation -->
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn concurrent RPC multiplexer -->

## 5-Stage Startup Protocol

The system RIB (`rib`) runs in either placement. An internal instance uses
the daemon's selected Loc-RIB reader. A separate-process instance
(`internal rib; process separate;`) receives a selected projection over RPC.
An `external { run "ze plugin rib"; }` block is a foreign program with no
compiled identity, so it does not stand in for the configured `rib` and the
`rib { }` section still loads the internal one beside it. Both placements run the
same resolver and forwarding worker. Candidate commands query the full daemon
authority, so hidden paths remain visible with either placement.
<!-- source: internal/component/plugin/types.go -- CompiledIdentity -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- getConfigPathAutoLoaded -->
<!-- source: internal/component/sysrib/route_view_client.go -- openRouteViewMonitoredClient -->
<!-- source: internal/component/sysrib/route_view_worker.go -- consume -->
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- candidates -->

| Stage | Direction | RPC |
|-------|-----------|-----|
| 1. Declaration | Plugin -> Engine | `ze-plugin-engine:declare-registration` |
| 2. Config | Engine -> Plugin | `ze-plugin-callback:configure` |
| 3. Capability | Plugin -> Engine | `ze-plugin-engine:declare-capabilities` |
| 4. Registry | Engine -> Plugin | `ze-plugin-callback:share-registry` |
| 5. Ready | Plugin -> Engine | `ze-plugin-engine:ready` |

The SDK uses `MuxConn` for the startup connection and runtime RPCs. After Stage 5,
internal plugins can switch supported hot paths to DirectBridge; external plugins
continue using newline-framed YANG RPC over TLS. The wire format is
`#<id> <verb> [<json>]\n` with newline-delimited, UTF-8 messages and correlation IDs.
<!-- source: internal/component/plugin/server/server.go -- plugin server, handshake -->
<!-- source: pkg/plugin/sdk/sdk.go -- plugin SDK, MuxConn wrapping -->

## IPC Wire Format

```
#42 ze-bgp:peer-list {"selector":"10.0.0.1"}
#42 ok {"peers":[{"address":"10.0.0.1","state":"established"}]}
```

Methods use `module:rpc-name` format derived from YANG module names. All JSON
keys are kebab-case. Address families are `"afi/safi"` strings (e.g.,
`"ipv4/unicast"`, `"l2vpn/evpn"`).
<!-- source: docs/architecture/api/wire-format.md -- IPC wire format specification -->

## Config-Driven Loading

BGP itself is a config-driven plugin. If your config has a `bgp { }` section,
BGP loads automatically. Remove it, and ze starts without BGP. The same mechanism
works for `interface { }`, `firewall { }`, `traffic { control { } }`, and other
top-level sections. Plugins can be added or removed at runtime via config reload.
A plugin that owns several sections stops only when the reload removes the last
of them: deleting `system conntrack` leaves the firewall running while a
`firewall { }` block remains.

NLRI family plugins (bgp-nlri-evpn, bgp-nlri-vpn, etc.) are loaded automatically
when you configure the corresponding address family. You do not need to declare them.
<!-- source: internal/component/plugin/server/startup_autoload.go -- getConfigPathPlugins, autoLoadForNewConfigPaths, rootRemovalStopsOwner -->
<!-- source: internal/component/bgp/plugins/nlri/ -- NLRI plugin registrations with Families field -->

## Shipped Plugins

`./ze show plugin list` is the runtime source of truth for the complete registered
plugin list. The groups below mirror the current registrations in
`internal/component/plugin/all/all.go`.

Its `outcome` and `reason` columns answer the next question: for each of those
plugins, what its own `init()` recorded when it set itself up. A plugin that
recorded nothing is listed as `unknown`.
<!-- source: internal/component/plugin/register.go -- pluginRows, the setup outcome joined onto each row -->

### BGP Plugins

| Plugin | Purpose |
|--------|---------|
| `bgp-rib` | Mandatory Route Information Base (received/sent routes, best-path tracking, in-memory reconnect history) |
| `bgp-adj-rib-in` | Adj-RIB-In with replay of received routes and pre-policy `update-filtered` retention for `rs-client true` peers <!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- runAdjRIBInPlugin --> |
| `bgp-rs` | Route server, client-to-client reflection (RFC 7947) |
| `bgp-rr` | Route reflector (RFC 4456) |
| `bgp-gr` | Graceful Restart (RFC 4724) + Long-Lived GR (RFC 9494) |
| `bgp-route-refresh` | Route Refresh handling (RFC 2918, RFC 7313) |
| `bgp-role` | BGP Role enforcement (RFC 9234) |
| `bgp-rpki` | RPKI origin validation (RFC 6811, RFC 8210). Declares `show bgp rpki` and the `summary` pipe alias over it |
| `bgp-rpki-decorator` | Merged UPDATE + RPKI events |
| `bgp-aigp` | Accumulated IGP Metric (RFC 7311) |
| `bgp-bmp` | BMP receiver and sender (RFC 7854, RFC 8671) |
| `bgp-watchdog` | Deferred route announcement with named groups |
| `bgp-hostname` | FQDN capability (code 73) |
| `bgp-softver` | Software version capability (code 75) |
| `bgp-llnh` | Link-local next-hop for IPv6 |
| `bgp-healthcheck` | Health-dependent route withdrawal |
| `redistribute-orchestrator` | Dispatch redistributed routes to registered protocol consumers (sources: `bgp`/`ibgp`/`ebgp`, `connected`, `static`, `kernel`, `l2tp`, `isis`, `ospf`, `ipsec`, `as112`; consumers: `bgp`, `isis`, `ospf`) <!-- source: internal/plugins/as112/redistribute.go -- registerAS112Sources --> |
| `loop` | Route loop detection (RFC 4271 S9, RFC 4456 S8) |
<!-- source: internal/component/bgp/plugins/ -- BGP plugin implementations -->

### Filter Plugins

| Plugin | Purpose |
|--------|---------|
| `bgp-filter-community` | Community tag, strip and relation-tag chain members (standard, large, extended) |
| `bgp-filter-aspath` | Pure-data `as-path-list` regex sets for `policy { statement }` `when` conditions |
| `bgp-filter-aspath-length` | AS-path length bounds condition for `policy { statement }` rules |
| `bgp-filter-prefix` | Pure-data `prefix-list` sets (named entries, exact-match default) for `policy { statement }` `when` conditions |
| `bgp-filter-community-match` | Pure-data `community-match` sets for `policy { statement }` `when` conditions |
| `bgp-filter-remove-private-as` | Remove RFC 6996 private-use ASNs |
| `bgp-filter-path-asn` | Named `reject-asn` list: rejects a route whose AS_PATH carries a listed ASN at a listed position (RFC 7454 Section 9) |
<!-- source: internal/component/bgp/plugins/filter_community/register.go -- filter plugins -->

### NLRI Family Plugins

| Plugin | Family |
|--------|--------|
| `bgp-nlri-evpn` | L2VPN EVPN (5 route types) |
| `bgp-nlri-flowspec` | FlowSpec |
| `bgp-nlri-vpn` | VPN |
| `bgp-nlri-vpls` | VPLS |
| `bgp-nlri-ls` | BGP-LS |
| `bgp-nlri-labeled` | MPLS labeled |
| `bgp-nlri-mup` | Mobile User Plane |
| `bgp-nlri-mvpn` | Multicast VPN |
| `bgp-nlri-rtc` | Route Target Constraint |
<!-- source: internal/component/bgp/plugins/nlri/ -- NLRI plugin implementations -->

### Infrastructure Plugins

| Plugin | Purpose |
|--------|---------|
| `bgp` | BGP routing daemon subsystem plugin |
| `rib` | System RIB: resolves the daemon Loc-RIB's selected routes and publishes forwarding changes; runs internally or as `ze plugin rib` |
| `static` | Static route management: main-table routes become Loc-RIB paths ranked by administrative distance, named-table routes are programmed directly |
| `sysctl` | Kernel sysctl tuning |
| `memlock` | Locks the running ze executable in memory, so its pages survive memory pressure |
| `routing-table` | Named routing table registry |
| `network-instance` | Checks the `network` config block and answers `show network instance` with the interfaces of each instance; refuses a wrong instance, and every named one on VPP or on a system that is not Linux |
| `connected` | Connected route redistribution, and connected prefixes as Loc-RIB paths; registers that the OS installs its routes |
| `kernel` | Kernel route redistribution |
| `policy-routes` | Policy-based routing with nftables marks and ip rules |
| `fib-kernel` | FIB route installation via netlink |
| `fib-dummy` | Holds selected system RIB routes in memory and installs none |
| `fib-p4` | FIB route installation via P4 backend |
| `fib-vpp` | FIB route installation via VPP binary API |
| `address-group` | Sourced `policy address-group` owner: fetches URL prefix lists, resolves DNS names on TTL, stores datasets in `statestore`, and notifies consumers |
| `firewall` | Firewall management via nftables |
| `flowspec-firewall` | BGP FlowSpec to nftables bridge |
| `flow-export` | sFlow, NetFlow v9, and IPFIX export |
| `traffic-usage` | eBPF TCX per-port/protocol (and opt-in per-IP) byte accounting |
| `traffic` | Traffic control (TC qdisc/class) |
| `interface` | Interface management via kernel or VPP |
| `iface-dhcp` | DHCP client for interface address assignment |
| `iface-ra` | IPv6 Router Advertisement sender for a LAN interface unit (RFC 4861) |
| `bfd` | BFD session management (RFC 5880, RFC 5881, RFC 5883) |
| `dhcpserver` | DHCP server for LAN/PXE clients |
| `imageserver` | HTTP image server for provisioning |
| `tftpserver` | Read-only TFTP server for PXE (RFC 2347 option negotiation) |
| `geodns` | GeoDNS server: DNS answers selected by client source IP (RFC 7871 client-subnet) |
| `as112` | AS112 anycast DNS node: authoritative sink for misdirected RFC 1918 / link-local reverse-DNS queries (RFC 7534, RFC 7535) |
| `dnsresolver` | LAN DNS resolver (`service dns-resolver`): binds its UDP and TCP listeners, checks `allow-from` and `deny-from`, refuses unauthorized clients and queries with RD clear, answers from a TTL-bounded cache, and forwards misses to the configured upstream servers in order <!-- source: internal/plugins/dnsresolver/server.go -- answer --> |
| `ntp` | NTP time synchronization |
| `vpp` | VPP lifecycle and telemetry management |
| `ike` | IKEv2 engine for native IPsec VPN |
| `ldp` | Label Distribution Protocol |
| `rsvp-te` | RSVP-TE signaling |
| `l2tp-auth-local` | Local L2TP PPP authentication |
| `l2tp-auth-radius` | RADIUS authentication, accounting and CoA/Disconnect for L2TP and PPPoE subscriber sessions |
| `l2tp-pool` | IPv4 and IPv6 pool allocation for L2TP and PPPoE subscriber sessions |
| `l2tp-shaper` | Traffic shaping for L2TP and PPPoE subscriber sessions |
| `container` | OCI container runtime (`ze_container`, Linux): image store, bridge networking, operator surface, and shell sessions (`request container shell name`, `show container session list`, `delete container session id`) <!-- source: internal/plugins/container/shell.go -- shellCommandDecl, sessionListCommandDecl, deleteSessionCommandDecl --> |
<!-- source: internal/plugins/ -- infrastructure plugin implementations -->
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- radiusAcct.subscribeEventBus -->
<!-- source: internal/component/l2tp/plugins/pool/register.go -- poolPlugin.setEventBus -->
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- shaperPlugin.setEventBus -->

## Which Plugins Do I Need?

| Use case | Plugins |
|----------|---------|
| Announce routes to upstream | `bgp-rib` |
| Route server (IXP) | `bgp-rib` + `bgp-rs` + `bgp-adj-rib-in` |
| With RPKI validation | Add `bgp-rpki` + `bgp-adj-rib-in` |
| With graceful restart | Add `bgp-gr` |
| Service healthcheck | `bgp-healthcheck` + `bgp-watchdog` |
| Monitor only (no RIB) | None (peers connect, events fire, no routes stored) |
| Interface-aware BGP | `iface` + `bgp-rib` |
<!-- source: docs/guide/plugins.md -- Which Plugins Do I Need? section -->

## Further Reading

| Topic | Document |
|-------|----------|
| Writing plugins | [plugin-development/](plugin-development/) |
| Full plugin user guide | [guide/plugins.md](guide/plugins.md) |
| Architecture overview | [architecture.md](architecture.md) |
| IPC wire format | [architecture/api/wire-format.md](architecture/api/wire-format.md) |
| Plugin SDK | [architecture/api/architecture.md](architecture/api/architecture.md) |
| Plugin manager wiring | [architecture/plugin-manager-wiring.md](architecture/plugin-manager-wiring.md) |
