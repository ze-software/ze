# Ze -- Design Document

A plugin-first, wire-first Network OS in Go, built for programmability and performance.

**Architect:** Thomas Mangin
**Code:** Primarily authored by Claude (Anthropic), directed by the architect
**Predecessor:** ExaBGP
**Status:** Pre-release, active development

---

## Goals

**Component architecture.** Ze is a generic engine with a hub/bus, config provider,
plugin manager, and registered subsystems. BGP was the first subsystem, but the
current tree also contains interface management, firewall, traffic control, FIB,
VPP, L2TP/PPP, PPPoE, IPsec/IKE, LDP, RSVP-TE, OSPF config wiring, telemetry,
web, API, gNMI, MCP, storage, audit, and diagnostics components. The goal is to lower the barrier to
network development: anyone can write a plugin in any language -- Go, Python,
Rust, or anything that reads lines and writes lines -- without understanding the
engine internals.
Everyone can extend Ze by writing a plugin, not by forking a monolith. Internal
components communicate via `net.Pipe()` with DirectBridge; external ones connect back
over TLS. CLI access to the running daemon uses SSH.
<!-- source: pkg/plugin/rpc/bridge.go -- DirectBridge -->
<!-- source: internal/component/plugin/all/all.go -- plugin blank imports -->

**Wire-first design.** BGP messages are byte buffers, not parsed structs. Parsing happens
lazily through offset-based iterators. Attributes are deduplicated in per-type memory pools
with refcounted handles. When source and destination peers share the same encoding context
(ContextID), UPDATE messages are forwarded as raw wire bytes with zero parsing. This
design avoids the intermediate struct allocation and GC pressure typical of Go BGP
implementations, narrowing the performance gap with C and Rust to roughly 10-15%
(see [Performance Trade-offs](#performance-trade-offs) below). Ze does the hard thing
properly -- lazy parsing, pool dedup, buffer-first encoding -- and never trades
correctness for speed of implementation.
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate lazy-parsed byte buffer -->
<!-- source: internal/component/bgp/attrpool/pool.go -- per-attribute-type dedup pools -->
<!-- source: internal/core/bgp/context/registry.go -- ContextID for zero-copy decisions -->

**Broad protocol coverage.** 23 address families (IPv4/IPv6 unicast, multicast, VPN,
FlowSpec, FlowSpec VPN, EVPN, VPLS, BGP-LS, MPLS, MUP, MVPN, RTC, SR-Policy), 14 capabilities
(Multiprotocol Extensions, ASN4, ADD-PATH, PATHS-LIMIT, Extended Message,
Extended Next Hop, Graceful Restart, Long-Lived Graceful Restart, Route Refresh,
Enhanced Route Refresh, BGP Role, Hostname, Software Version, Link-Local Next Hop), 91+ registered plugins,
and BGP path attribute support including AIGP. RFC 8203 Administrative Shutdown
Communication provides graceful teardown with human-readable messages. Encode,
decode, and round-trip paths share the same wire representation.
<!-- source: internal/component/plugin/all/all.go -- generated plugin imports -->

**ExaBGP migration path.** `ze exabgp migrate` converts ExaBGP configuration files to
ze-native format, stating import and export `final accept` on every migrated
peer to preserve its exchange intent under RFC 8212, never on a group or the
BGP root. `ze exabgp plugin` runs existing ExaBGP processes with Ze as the BGP
engine. The engine itself has zero ExaBGP format awareness and no bridge policy
exemption.
<!-- source: internal/plugins/exabgp/main.go -- cmdMigrate, ze exabgp plugin command -->
<!-- source: internal/exabgp/migration/migrate.go -- ExaBGP migration logic -->

**Observable by default.** Structured logging via slog, JSON events for every BGP state
transition and route change, and a chaos testing framework with a web dashboard for
fault injection.

## Non-Goals

**Full routing suite.** OSPF computes SPF routes and installs them through the shared
Loc-RIB. LDP, RSVP-TE, MPLS FIB programming, BFD, static routes, connected routes,
kernel route redistribution, and FIB backends exist. Ze is still pre-release, and
the feature inventory is the authority for support status.
<!-- source: internal/plugins/ospf/spf/computer.go -- Computer.Run -->
<!-- source: internal/plugins/ospf/spf/install.go -- Installer.Apply -->

**Backwards compatibility with itself.** Ze has never been released. No users, no compat
code, no shims, no fallbacks. If something needs to change, it changes.

## Target Use Cases

**Programmable route injection.** Announce and withdraw prefixes from scripts, controllers,
or orchestration systems. JSON events out, text commands in.

**Route server (IX-style).** Many peers, client-to-client route reflection (RFC 7947),
per-peer policy via plugins.

**BGP monitoring and analysis.** Decode and inspect BGP sessions. Adj-RIB-In with raw hex
replay. Event subscription and streaming.

**ExaBGP replacement.** Drop-in migration for ExaBGP deployments with better performance,
broader protocol support, and a plugin ecosystem.

---

## Key Principles

| Principle | Rule |
|-----------|------|
| Buffer-first | All wire encoding writes into pooled, bounded buffers via `WriteTo(buf, off) int`. No `append()`, no `make([]byte)` in encoding helpers, no `Pack()` returning a slice. |
| Lazy over eager | Pass raw byte slices, not parsed structs. Use offset-based iterators (`Next()` yields one element), not collected slices. Never wrap raw data in a struct with accessor methods when existing wire type methods work. |
| Pool-based dedup | Per-attribute-type pools (ORIGIN, AS_PATH, LOCAL_PREF, ...) with refcounted handles. Per-family NLRI pools. ORIGIN has 3 possible values; LOCAL_PREF has a handful; dedup saves memory at scale. |
| One representation | Wire bytes are the source of truth. Everything else (iterators, JSON, text) is a view. WireUpdate is a byte buffer with lazy accessor methods, not a parsed struct. |
| Engine is stateless for routes | The engine forwards wire bytes and caches them for zero-copy forwarding. Plugins own RIB storage, policy, and route selection. |
| Abstract when you can | Two concrete implementations justify an abstraction; abstract at the second, don't wait for a third. Boring code that obviously works over clever code that might. |
| YANG-modeled everything | All RPCs and config schemas are YANG-defined. CLI dispatch, plugin registration, schema discovery, and config parsing all flow from YANG modules. |

<!-- source: internal/component/bgp/reactor/session.go -- bufMuxStd, bufMuxExt, getBuildBuf -->
<!-- source: internal/component/bgp/attrpool/pool.go -- Pool, per-attribute-type dedup -->
<!-- source: internal/component/bgp/attrpool/handle.go -- Handle opaque reference -->
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate byte buffer with lazy accessors -->
<!-- source: internal/component/config/yang/default.go -- DefaultLoader links the built-in schema -->

---

## Architecture

```mermaid
graph TD
    Engine["Engine<br/>supervisor, config, lifecycle"]
    subgraph HubSG["Hub / Bus -- content-agnostic message routing"]
        direction LR
        HUB["routes []byte payloads<br/>hierarchical topics with / separator<br/>prefix-based subscription matching"]
    end

    Engine --> HubSG
    Engine --> BGP
    Engine --> IFACE["interface<br/>component"]
    Engine --> FW["firewall<br/>component"]
    Engine --> API["web/API/gNMI/MCP<br/>components"]
    HubSG <--> RIB["bgp-rib<br/>plugin"]
    HubSG <--> FIB["sysrib/fib-kernel/static<br/>plugins"]
    HubSG <--> MORE["bgp-rs, bgp-gr, bgp-role,<br/>l2tp, vpp, telemetry, ..."]

    subgraph BGP["BGP Subsystem -- internal/component/bgp/"]
        direction TB
        P1["Peer 1 FSM"] --> WL
        P2["Peer 2 FSM"] --> WL
        PN["Peer N FSM"] --> WL
        WL["Wire Layer<br/>Session Buffer, Message Parse, WireUpdate"]
        WL --> CAP["Capability Negotiation<br/>ASN4, AddPath, ExtNH<br/>ContextID, EncodingContext"]
        CAP --> Reactor["Reactor<br/>event loop, BGP cache"]
    end
```

**Engine** is the supervisor: it manages lifecycle, configuration, and coordinates
startup/shutdown. It does not know about BGP specifics.

**Hub / Bus** is the central notification router. It is content-agnostic -- it routes
`[]byte` payloads on hierarchical topics (e.g., `bgp/update`, `bgp/events/peer-up`)
with prefix-based subscription matching. It is used for broadcast state changes;
request/response calls use the plugin dispatcher, DirectBridge, or typed package
interfaces. The bus never inspects payload content.

**BGP Subsystem** is a registered subsystem. It owns the protocol: TCP
connections, FSM state machines, wire parsing, capability negotiation, and the reactor
event loop. It produces structured events and consumes commands. It never imports
plugin code. It is no longer the only protocol or service component in the tree.

**Plugins** implement RIB storage
(`bgp-rib`), route server reflection (`bgp-rs`), graceful restart (`bgp-gr`), BGP
role enforcement (`bgp-role`), and per-family NLRI decode/encode (`bgp-nlri-evpn`,
`bgp-nlri-flowspec`, etc.), as well as FIB, sysctl, static routes, DHCP, L2TP helpers,
flow export, VPP, and other non-BGP functions. Plugins can run in-process (goroutine
+ DirectBridge) or as external processes (TLS connect-back).

For detailed architecture, see `docs/architecture/core-design.md`.

---

## Wire-First Design

### WireUpdate

The central data type. A BGP UPDATE message represented as a byte buffer with lazy
accessor methods:

```
WireUpdate
  payload     []byte           -- UPDATE body (after BGP header)
  sourceCtxID ContextID        -- encoding context for zero-copy decisions
  messageID   uint64           -- unique ID for cache-based forwarding
  sourceID    SourceID         -- which peer sent this
```

Accessor methods (`Withdrawn()`, `Attrs()`, `NLRI()`, `MPReach()`, `MPUnreach()`)
return slices into the payload without copying. Iterator methods (`AttrIterator()`,
`NLRIIterator()`) walk the wire bytes at offsets, yielding one element at a time.

No intermediate struct is ever built to iterate once.
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate struct and accessor methods -->
<!-- source: internal/core/bgp/attribute/iterator.go -- AttrIterator -->

### Buffer-First Encoding

All wire writing follows the `WriteTo(buf, off) int` pattern. Buffers come from two
block-backed multiplexers sized to RFC maximums:

| Multiplexer | Buffer size | Purpose |
|-------------|-------------|---------|
| `bufMuxStd` | 4,096 (`message.MaxMsgLen`) | Standard message reads, and UPDATE attribute and NLRI building through `getBuildBuf` |
| `bufMuxExt` | 65,535 (`message.ExtMsgLen`) | Reads after a local Extended Message advertisement; oversized outgoing rewrite scratch |

Each multiplexer hands out a `BufHandle` from a block of `bufMuxBlockSize` buffers, and
both share one byte budget.

<!-- source: internal/component/bgp/reactor/session.go -- bufMuxStd, bufMuxExt, getBuildBuf, putBuildBuf -->
<!-- source: internal/component/bgp/reactor/bufmux.go -- BufMux, BufHandle, combinedBudget -->

The skip-and-backfill pattern handles variable-length sections: write fixed bytes, skip
the length field, write payload forward, backfill the length at the saved position.
This avoids the `Len()`-then-`WriteTo()` double traversal in the hot path.

### Zero-Copy Forwarding

Each peer's negotiated capabilities (ASN4, ADD-PATH, Extended Next Hop) are hashed into
a `ContextID` (uint16). When source and destination peers share the same ContextID, the
engine forwards the cached wire bytes unchanged. When they differ, the engine re-encodes
through `EncodingContext`.
<!-- source: internal/core/bgp/context/registry.go -- ContextID type and hashing -->
<!-- source: internal/core/bgp/context/context.go -- EncodingContext encoding rules -->

### Pool-Based Deduplication

RIB storage (in plugins) uses per-attribute-type pools. Each pool stores unique values
and returns opaque handles. Route entries are collections of handles, not copies:

```mermaid
graph LR
    R1["Route 1<br/>10.0.0.0/24"]
    R2["Route 2<br/>10.0.1.0/24"]

    O["ORIGIN pool<br/>IGP"]
    AP1["AS_PATH pool<br/>[65001,65002]"]
    AP2["AS_PATH pool<br/>[65001,65003]"]
    LP["LOCAL_PREF pool<br/>100"]
    C["COMMUNITY pool<br/>[65000:100]"]

    R1 -- "ORIGIN" --> O
    R2 -- "ORIGIN" --> O
    R1 -- "AS_PATH" --> AP1
    R2 -- "AS_PATH" --> AP2
    R1 -- "LOCAL_PREF" --> LP
    R2 -- "LOCAL_PREF" --> LP
    R1 -- "COMMUNITY" --> C
    R2 -- "COMMUNITY" --> C
```

Pools use a double-buffer compaction scheme: active buffer receives new entries while
the alternate buffer holds the compacted set. Migration is incremental, never
stop-the-world.

---

## Plugin Architecture

### The Proximity Principle

All code for a concern lives in its folder. The "delete the folder" test: if you delete
`internal/component/bgp/plugins/rib/`, only RIB functionality disappears. The engine,
reactor, FSM, and all other plugins continue to work. Blank imports in
`internal/component/plugin/all/all.go` are the only coupling.
<!-- source: internal/component/plugin/all/all.go -- plugin blank imports -->
<!-- source: internal/component/bgp/plugins/rib/register.go -- RIB plugin registration -->

### YANG Is Required

Every plugin with RPCs needs a YANG schema. There is no "command module" category --
missing YANG is a bug, not a design choice. YANG drives CLI dispatch, schema discovery,
config parsing, and protocol wire format.

### Plugin Invocation Modes

| Mode | Syntax | Transport |
|------|--------|-----------|
| Internal | `ze.pluginname` | Goroutine + `net.Pipe()` + DirectBridge |
| Fork (default) | `pluginname` | Subprocess, TLS connect-back |
| Direct | `ze-pluginname` | Sync in-process call |
| Path | `/path/to/binary` | External binary, TLS connect-back |

<!-- source: pkg/plugin/rpc/bridge.go -- DirectBridge implementation -->
<!-- source: pkg/plugin/rpc/mux.go -- MuxConn concurrent RPC multiplexer -->

Internal plugins bypass pipes entirely via DirectBridge for hot-path performance.
External plugins connect back to the engine's TLS listener and authenticate with a
token via `ZE_PLUGIN_HUB_TOKEN`.

### 5-Stage Startup Protocol

| Stage | Direction | RPC |
|-------|-----------|-----|
| 1. Declaration | Plugin -> Engine | `ze-plugin-engine:declare-registration` |
| 2. Config | Engine -> Plugin | `ze-plugin-callback:configure` |
| 3. Capability | Plugin -> Engine | `ze-plugin-engine:declare-capabilities` |
| 4. Registry | Engine -> Plugin | `ze-plugin-callback:share-registry` |
| 5. Ready | Plugin -> Engine | `ze-plugin-engine:ready` |

After stage 5, the SDK wraps the socket in `MuxConn` for concurrent RPCs. The wire
format is `#<id> <verb> [<json>]\n` -- newline-delimited, UTF-8, with correlation IDs.

### IPC Wire Format

```
#42 ze-bgp:peer-list {"selector":"10.0.0.1"}
#42 ok {"peers":[{"address":"10.0.0.1","state":"established"}]}
```

Methods use `module:rpc-name` format derived from YANG module names. All JSON keys
are kebab-case. Address families are `"afi/safi"` strings (`"ipv4/unicast"`,
`"l2vpn/evpn"`).

### Shipped Plugins

| Plugin | Purpose |
|--------|---------|
| `bgp` | Core BGP speaker subsystem plugin |
| `bgp-rib` | Mandatory Route Information Base (received/sent routes, in-memory reconnect history) |
| `bgp-adj-rib-in` | Adj-RIB-In with raw hex replay |
| `bgp-rs` | Route server, client-to-client reflection (RFC 7947) |
| `bgp-gr` | Graceful Restart (RFC 4724) + Long-Lived GR (RFC 9494) |
| `bgp-route-refresh` | Route Refresh handling (RFC 2918, RFC 7313) |
| `bgp-role` | BGP Role enforcement (RFC 9234) |
| `bgp-watchdog` | Deferred route announcement with named groups |
| `bgp-hostname` | FQDN capability (code 73) |
| `bgp-softver` | Software version capability (code 75) |
| `bgp-llnh` | Link-local next-hop for IPv6 |
| `bgp-rpki` | RPKI origin validation (RFC 6811, RFC 8210) |
| `bgp-rpki-decorator` | Correlates UPDATE + RPKI events into merged update-rpki events |
| `bgp-aigp` | Accumulated IGP Metric (RFC 7311) |
| `bgp-filter-community` | Community tag/strip filter (standard, large, extended) |
| `loop` | Route loop detection (RFC 4271 S9, RFC 4456 S8) |
| `bgp-nlri-evpn` | EVPN NLRI encode/decode (5 route types) |
| `bgp-nlri-flowspec` | FlowSpec NLRI encode/decode |
| `bgp-nlri-ls` | BGP-LS NLRI decode |
| `bgp-ls-export` | Export native routing databases through BGP-LS |
| `bgp-epe` | Native BGP Egress Peer Engineering segments |
| `bgp-nlri-mup` | Mobile User Plane NLRI encode/decode |
| `bgp-nlri-vpn` | VPN NLRI encode/decode |
| `bgp-nlri-vpls` | VPLS NLRI encode/decode |
| `bgp-nlri-labeled` | MPLS labeled NLRI encode/decode |
| `bgp-nlri-mvpn` | Multicast VPN NLRI decode |
| `bgp-nlri-rtc` | Route Target Constraint NLRI decode |
| `bgp-nlri-srpolicy` | SR-Policy NLRI encode/decode (SAFI 73, RFC 9830) |
| `bgp-capa` | Core BGP capability decoding (multiprotocol, asn4, add-path, paths-limit, extended-nexthop, extended-message) |
| `bgp-filter-aspath` | Pure-data `as-path-list` regex sets for `policy { statement }` `when` conditions |
| `bgp-filter-aspath-length` | Named AS-path length bounds condition for `policy { statement }` rules |
| `bgp-filter-remove-private-as` | AS-path action filter that removes RFC 6996 Private Use ASNs |
| `bgp-filter-prefix` | Pure-data `prefix-list` sets (named entries, exact-match default) for `policy { statement }` `when` conditions |
| `bgp-filter-irr` | IRR-based prefix-list filter for eBGP peers |
| `bgp-filter-path-asn` | Named reject-asn list: rejects a route whose AS_PATH carries a listed ASN at a listed position (RFC 7454 Section 9) |
| `firewall-irr` | IRR-based prefix-list filtering for firewall rules |
| `irr` | Owner of the IRR and PeeringDB data: fetches each referenced AS-SET on its schedule and stores the datasets the filters read across a restart |
| `bgp-filter-community-match` | Pure-data `community-match` sets for `policy { statement }` `when` conditions |
| `bgp-filter-family` | Per-address-family filter: remove an AFI/SAFI on import/export, or tear down the session on a received family |
| `bgp-healthcheck` | Link/target health-dependent route withdrawal |
| `bgp-bmp` | BMP monitoring station (RFC 7854) |
| `bgp-rr` | Route reflector (RFC 4456) |
| `redistribute-orchestrator` | Dispatch redistributed routes to registered protocol consumers |
| `bfd` | BFD session management (RFC 5880, RFC 5881, RFC 5883) |
| `rib` | Shared route information base service |
| `static` | Static route management |
| `sysctl` | Kernel sysctl tuning |
| `sysrib` | System RIB (route table management) |
| `kernel` | Redistribute externally installed kernel routes into BGP |
| `mrt` | MRT routing information export (RFC 6396) |
| `fib-dummy` | FIB dummy: holds selected system RIB routes in memory and programs no forwarding table |
| `fib-kernel` | FIB route installation via netlink |
| `fib-p4` | FIB route installation via P4 backend |
| `fib-vpp` | FIB route installation via VPP binary API |
| `firewall` | Firewall management via nftables |
| `address-group` | Sourced `policy address-group` owner: downloads URL prefix lists, resolves DNS names on TTL, stores datasets in `statestore`, and notifies consumers |
| `firewall-wireguard` | Per-interface WireGuard source access-list (`allow-from` / `deny-from`) firewall tables |
| `flowspec-firewall` | Translate BGP FlowSpec routes into nftables firewall rules |
| `traffic` | Traffic control (TC qdisc/class) via kernel or VPP backend |
| `cos` | 802.1p class-of-service profile definitions |
| `crashes` | Crash capture: kernel crash record harvest at daemon start, `show crashes` |
| `interface` | Interface management via kernel or VPP backend |
| `iface-dhcp` | DHCP client for interface address assignment |
| `iface-ra` | IPv6 Router Advertisement sender for a LAN interface unit (RFC 4861) |
| `routing-table` | Named routing table registry for kernel table IDs |
| `network-instance` | Network instance names, kernel tables and interfaces: validates the `network` block and answers `show network instance` |
| `l2tp-auth-local` | L2TP local user authentication |
| `l2tp-auth-radius` | L2TP RADIUS authentication/accounting |
| `l2tp-pool` | L2TP IP address pool management |
| `l2tp-shaper` | L2TP per-subscriber traffic shaping |
| `ntp` | NTP time synchronization |
| `dhcpserver` | DHCP server for LAN client address assignment |
| `tftpserver` | Read-only TFTP file server for PXE boot (RFC 2347 option negotiation) |
| `imageserver` | HTTP provisioning server for disk images and boot files |
| `geodns` | GeoDNS server: DNS answers selected by client source IP (RFC 1035, RFC 7871) |
| `dnsresolver` | LAN DNS resolver: answers allowed clients from a TTL-bounded cache and forwards misses to configured upstreams (RFC 1034, RFC 1035, RFC 2181, RFC 2308) |
| `as112` | AS112 anycast DNS node: authoritative sink for misdirected RFC 1918 / link-local reverse-DNS queries (RFC 7534, RFC 7535) |
| `connected` | Redistribute directly connected interface prefixes |
| `policy` | Route policy library: the policy root, named filter instances and the route field vocabulary |
| `policy-routes` | Policy-based routing |
| `vpp` | VPP lifecycle and telemetry management |
| `flow-export` | sFlow, NetFlow v9, and IPFIX counter export |
| `traffic-usage` | eBPF TCX per-(port,protocol) and opt-in per-IP byte accounting (pure-Go programs) |
| `ldp` | Label Distribution Protocol for MPLS label distribution (RFC 5036) |
| `rsvp-te` | RSVP-TE signaling for MPLS traffic-engineered LSPs (RFC 3209) |
| `vrrp` | Virtual Router Redundancy Protocol for first-hop gateway redundancy (RFC 9568 / RFC 3768) |
| `isis` | Native IS-IS link-state IGP over Layer 2 (ISO/IEC 10589, RFC 1195/5305/5308) |
| `ospf` | Native OSPFv2 config root, validators, event namespace, raw IPv4 transport, Interface State Machine, Neighbor State Machine, and LSDB flooding |
| `ike` | IKEv2 engine for native IPsec VPN |
| `anomaly-detect` | Behavioral security anomaly detector (report-only): per-entity pattern-of-life over trafficfeature |
| `anomaly-observe` | Behavioral anomaly incident lifecycle store: start and end time per incident, viewed with `show anomaly observe` |
| `anomaly-shape` | Shadow-first anomaly responder: per-source firewall rate-limit with arm/auto-revert/kill-switch |
| `copp` | Control-plane policing: rate-limit new TCP connections to the BGP listen port |
| `container` | OCI containers run by Ze itself, behind the `ze_container` build gate: the configuration root, the restart request, the doctor codes and a start path not yet proven on a real kernel exist; no shipped build holds an image store, so none starts a container |
| `ddos-detect` | Automatic DDoS attack detector with two-stage detection |
| `ddos-flowspec` | DDoS FlowSpec/RTBH responder: upstream mitigation with leak-probe clear |
| `ddos-flowtriq` | DDoS incident reporter for the Flowtriq cloud API |
| `ddos-local` | DDoS local responder: on-host nftables drop on attack detection |
| `ddos-observe` | DDoS observability: incident store, status CLI, doctor, metrics |
| `memlock` | Locks the running executable's file-backed pages with `mlock2(2)` and `MLOCK_ONFAULT` from `init()`, and records the outcome on its `show plugin list` row. Linux only |

<!-- source: internal/plugins/memlock/register.go -- memlock plugin -->
<!-- source: internal/component/bgp/plugins/rib/register.go -- bgp-rib plugin -->
<!-- source: internal/component/bgp/plugins/rs/register.go -- bgp-rs plugin -->
<!-- source: internal/component/bgp/plugins/gr/register.go -- bgp-gr plugin -->
<!-- source: internal/component/bgp/plugins/role/register.go -- bgp-role plugin -->
<!-- source: internal/component/bgp/plugins/watchdog/register.go -- bgp-watchdog plugin -->
<!-- source: internal/component/bgp/plugins/rpki/register.go -- bgp-rpki plugin -->
<!-- source: internal/component/bgp/plugins/rpki_decorator/register.go -- bgp-rpki-decorator plugin -->
<!-- source: internal/component/bgp/plugins/aigp/register.go -- bgp-aigp plugin -->
<!-- source: internal/component/bgp/plugins/filter_community/register.go -- bgp-filter-community plugin -->
<!-- source: internal/component/bgp/plugins/filter_aspath_length/register.go -- bgp-filter-aspath-length plugin -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/register.go -- bgp-filter-path-asn plugin -->
<!-- source: internal/component/bgp/plugins/filter_remove_private_as/register.go -- bgp-filter-remove-private-as plugin -->
<!-- source: internal/component/bgp/reactor/filter/register.go -- loop plugin -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/register.go -- bgp-nlri-evpn plugin -->
<!-- source: internal/component/bgp/plugins/nlri/flowspec/register.go -- bgp-nlri-flowspec plugin -->
<!-- source: internal/component/bgp/plugins/nlri/ls/register.go -- bgp-nlri-ls plugin -->
<!-- source: internal/component/bgp/plugins/nlri/mup/register.go -- bgp-nlri-mup plugin -->
<!-- source: internal/component/bgp/plugins/nlri/vpn/register.go -- bgp-nlri-vpn plugin -->
<!-- source: internal/component/bgp/plugins/nlri/vpls/register.go -- bgp-nlri-vpls plugin -->
<!-- source: internal/component/bgp/plugins/nlri/labeled/register.go -- bgp-nlri-labeled plugin -->
<!-- source: internal/component/bgp/plugins/nlri/mvpn/register.go -- bgp-nlri-mvpn plugin -->
<!-- source: internal/component/bgp/plugins/nlri/rtc/register.go -- bgp-nlri-rtc plugin -->
<!-- source: internal/plugins/kernel/register.go -- kernel plugin -->
<!-- source: internal/plugins/flowspec-firewall/register.go -- flowspec-firewall plugin -->
<!-- source: internal/plugins/routingtable/register.go -- routing-table plugin -->
<!-- source: internal/plugins/dhcpserver/register.go -- dhcpserver plugin -->
<!-- source: internal/plugins/tftpserver/register.go -- tftpserver plugin -->
<!-- source: internal/plugins/imageserver/register.go -- imageserver plugin -->
<!-- source: internal/plugins/flowexport/register.go -- flow-export plugin -->
<!-- source: internal/plugins/ldp/register.go -- ldp plugin -->
<!-- source: internal/plugins/rsvpte/register.go -- rsvp-te plugin -->
<!-- source: internal/plugins/isis/register.go -- isis plugin -->
<!-- source: internal/plugins/ospf/register.go -- ospf plugin -->
<!-- source: internal/plugins/ospf/neighbor/table.go -- Table, Hello -->
<!-- source: internal/plugins/ospf/neighbor/dd.go -- Table.HandleDBDesc -->
<!-- source: internal/component/ike/engine/register.go -- ike plugin -->
<!-- source: internal/plugins/copp/register.go -- copp plugin -->
<!-- source: internal/plugins/ddos/detect/register.go -- ddos-detect plugin -->
<!-- source: internal/plugins/ddos/flowspec/register.go -- ddos-flowspec plugin -->
<!-- source: internal/plugins/ddos/flowtriq/register.go -- ddos-flowtriq plugin -->
<!-- source: internal/plugins/ddos/local/register.go -- ddos-local plugin -->
<!-- source: internal/plugins/ddos/observe/register.go -- ddos-observe plugin -->

---

## Configuration

### Syntax

JUNOS-like hierarchical format. `{}` blocks, `;` terminators, `#` comments.
YANG-driven parsing: each config node's type (leaf, leaf-list, container, list)
determines how it is parsed.
<!-- source: internal/component/config/tokenizer.go -- tokenizer for JUNOS-like syntax -->
<!-- source: internal/component/config/yang_schema.go -- schemaFromResolved lowers the linked schema for config parsing -->

```
environment {
    log {
        level info;
    }
}

bgp {
    group my-peers {
        local-as 65001;

        family {
            ipv4 unicast;
            ipv6 unicast;
        }

        peer peer-east {
            remote {
                ip 192.168.1.2;
                as 65002;
            }
            local-address 192.168.1.1;
            hold-time 90;
        }
    }
}

bus {
    endpoint rib {
        internal bgp-rib;
    }
}
```

### Config Pipeline

```mermaid
graph LR
    F["Config File"] --> T["Tokenizer"] --> Tree["Tree"] --> R["ResolveBGPTree()"]
    R --> Peers["PeersFromTree()"] --> Reactor["Reactor"]
    Tree --> Plugins["ExtractPluginsFromTree()"] --> PI["Plugin Infrastructure"]
```

`LoadConfig` runs four whole-tree passes between the parse and
`ExtractPluginsFromTree`, in this order. The registered value validators judge the
tree the operator wrote. Then `refuseAbsentOptionalProviders` refuses a config
that holds a setting needing a plugin this build lacks, naming the leaf to turn
off or the build tag to add; `ze config validate` and the commit path run the same
check through `VerifyPluginConfig` and `VerifyPluginConfigTransition`. Then `RejectMaskedSecretLeaves` refuses a secret leaf
holding the display placeholder. Then `ApplyPasswordHashing` bcrypt-hashes the
`plaintext-<name>` sibling of every such leaf, so a credential is canonical before
any consumer reads it.

The last two are one pair, and the editor commit path makes the same two calls in
the same order, so one implementation guards and hashes a credential on either
route. The validation pass belongs to the loader alone. `refuseInvalidCustomSections`
calls `ValidateCustomSections`, and the one other caller of that function is
`ze config validate`. The editor commit path makes no custom-section validation call.

<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree() -->
<!-- source: internal/component/bgp/reactor/config.go -- PeersFromTree() -->
<!-- source: internal/component/config/loader.go -- LoadConfig, refuseInvalidCustomSections, RejectMaskedSecretLeaves, ApplyPasswordHashing, ExtractPluginsFromTree -->
<!-- source: internal/component/config/optional_provider.go -- refuseAbsentOptionalProviders -->
<!-- source: internal/component/config/plugin_verify.go -- VerifyPluginConfig, VerifyPluginConfigTransition, VerifyPluginConfigMapTransition -->
<!-- source: internal/component/config/mask.go -- RejectMaskedSecretLeaves -->
<!-- source: internal/component/config/password_hash.go -- ApplyPasswordHashing -->
<!-- source: internal/component/config/validate_sections.go -- refuseInvalidCustomSections, ValidateCustomSections -->
<!-- source: internal/component/config/cli/cmd_validate.go -- ValidateCustomSections -->
<!-- source: internal/component/cli/editor_commit.go -- ApplyPasswordHashing -->

### Inheritance

Three levels with deep-merge for containers:

| Level | Scope |
|-------|-------|
| `bgp { }` | Global defaults for all peers |
| `group <name> { }` | Group defaults, override globals |
| `peer <ip> { }` | Per-peer overrides |

### ExaBGP Migration

`ze exabgp migrate <file>` converts ExaBGP configuration to ze-native format,
including explicit import/export accept policies on each migrated peer.
`ze exabgp plugin <cmd>` runs ExaBGP processes with Ze as the engine, translating
between ExaBGP's JSON format and Ze's protocol. The engine itself has zero awareness
of ExaBGP formats -- all translation lives in external tooling.

### Configuration Database

Unlike most Unix daemons that only offer flat configuration files, Ze stores its
configuration in a managed store: a `database/` tree of netcapstring-framed files
with named entries and hierarchical keys. A ZeFS blob (`.zefs` file) carries the
same keys as an artifact: a seed, a backup, or an import source, never the live store.
<!-- source: internal/component/config/storage/open.go -- Open, detect -->
<!-- source: internal/component/config/storage/tree.go -- treeEncoding.ReadFile -->
<!-- source: pkg/zefs/netcapstring.go -- netcapstring framing -->
<!-- source: pkg/zefs/mmap_unix.go -- mmap zero-copy reads -->
This makes Ze more like a network operating system (similar to VyOS or JunOS) than a
traditional daemon: configuration is managed through an interactive editor with
draft/commit workflow, not by editing text files and sending SIGHUP.

### Interactive Editor

`ze config edit` provides a user-friendly interactive configuration editor with
YANG-aware tab completion, validation, diff preview, and draft/commit workflow.
The editor is also accessible over SSH on the running daemon, so configuration
changes can be made remotely without filesystem access.

### Config Reload

Ze also supports traditional configuration reload via SIGHUP or `ze signal reload`:

- Add/remove peers without restart
- Update peer settings with automatic reconciliation
- Graceful failure on invalid config (keeps running with previous config)
- Rapid successive reloads handled correctly

---

## Protocol Scope

### Address Families

For the full table with RFC references and plugin attribution, see `docs/features.md`.

| Family | AFI/SAFI | Encode | Decode | Route Config |
|--------|----------|--------|--------|--------------|
| IPv4 Unicast | 1/1 | Yes | Yes | Yes |
| IPv6 Unicast | 2/1 | Yes | Yes | Yes |
| IPv4 Multicast | 1/2 | Yes | Yes | Yes |
| IPv6 Multicast | 2/2 | Yes | Yes | Yes |
| IPv4 VPN | 1/128 | Yes | Yes | Yes |
| IPv6 VPN | 2/128 | Yes | Yes | Yes |
| IPv4 FlowSpec | 1/133 | Yes | Yes | Yes |
| IPv6 FlowSpec | 2/133 | Yes | Yes | Yes |
| IPv4 FlowSpec VPN | 1/134 | Yes | Yes | Yes |
| IPv6 FlowSpec VPN | 2/134 | Yes | Yes | Yes |
| IPv4 MPLS Label | 1/4 | Yes | Yes | Yes |
| IPv6 MPLS Label | 2/4 | Yes | Yes | Yes |
| L2VPN EVPN | 25/70 | Yes | Yes | Yes |
| L2VPN VPLS | 25/65 | Yes | Yes | Yes |
| IPv4 MUP | 1/85 | Yes | Yes | Yes |
| IPv6 MUP | 2/85 | Yes | Yes | Yes |
| BGP-LS | 16388/71 | No | Yes | No |
| BGP-LS VPN | 16388/72 | No | Yes | No |
| IPv4 MVPN | 1/5 | Yes | Yes | Partial |
| IPv6 MVPN | 2/5 | Yes | Yes | Partial |
| IPv4 RTC | 1/132 | No | Yes | No |

The BGP-LS rows describe the general NLRI codec and route-configuration API.
The separate [`bgp-ls-export`](architecture/wire/nlri-bgpls.md#consumer-decoding-and-origination)
plugin originates standard SAFI 71 routes from native IGP or EPE state. It does
not add generic text/API BGP-LS encoding or SAFI 72 origination.

Families are registered dynamically by plugins via `PluginRegistry.Register()`, not
a static list. New families are added by writing a plugin with NLRI encode/decode
and registering it.
<!-- source: internal/component/plugin/all/all.go -- plugin registration triggers -->

### Capabilities

| Capability | Code | RFC | Status |
|------------|------|-----|--------|
| Multiprotocol Extensions | 1 | RFC 4760 | Implemented |
| 4-byte ASN | 65 | RFC 6793 | Implemented |
| Route Refresh | 2 | RFC 2918 | Implemented |
| Enhanced Route Refresh | 70 | RFC 7313 | Implemented |
| ADD-PATH | 69 | RFC 7911 | Implemented |
| PATHS-LIMIT | 76 | draft-abraitis-idr-addpath-paths-limit | Implemented |
| Extended Message | 6 | RFC 8654 | Implemented |
| Extended Next Hop | 5 | RFC 8950 | Implemented |
| Graceful Restart | 64 | RFC 4724 | Implemented |
| Long-Lived Graceful Restart | 71 | RFC 9494 | Implemented |
| BGP Role | 9 | RFC 9234 | Implemented |
| Hostname | 73 | draft-walton-bgp-hostname-capability | Implemented |
| Software Version | 75 | draft-abraitis-bgp-version-capability | Implemented |
| Link-Local Next Hop | 77 | draft-ietf-idr-linklocal-capability | Implemented |

<!-- source: internal/core/bgp/capability/capability.go -- capability codes and parsing, CodeRole -->
<!-- source: internal/core/bgp/capability/encoding.go -- EncodingCaps, ASN4, AddPathMode, ExtendedMessageRecv, ExtendedMessageSend, ExtendedNextHop -->
<!-- source: internal/core/bgp/capability/session.go -- SessionCaps, RouteRefresh, GracefulRestart -->

### Path Attributes

| Attribute | Code | RFC | JSON Key |
|-----------|------|-----|----------|
| ORIGIN | 1 | RFC 4271 | `origin` |
| AS_PATH | 2 | RFC 4271 | `as-path` |
| NEXT_HOP | 3 | RFC 4271 | `next-hop` |
| MED | 4 | RFC 4271 | `med` |
| LOCAL_PREF | 5 | RFC 4271 | `local-preference` |
| ATOMIC_AGGREGATE | 6 | RFC 4271 | `atomic-aggregate` |
| AGGREGATOR | 7 | RFC 4271 | `aggregator` |
| COMMUNITY | 8 | RFC 1997 | `community` |
| ORIGINATOR_ID | 9 | RFC 4456 | `originator-id` |
| CLUSTER_LIST | 10 | RFC 4456 | `cluster-list` |
| MP_REACH_NLRI | 14 | RFC 4760 | -- |
| MP_UNREACH_NLRI | 15 | RFC 4760 | -- |
| EXTENDED_COMMUNITY | 16 | RFC 4360 | `extended-community` |
| LARGE_COMMUNITY | 32 | RFC 8092 | `large-community` |
| PREFIX_SID | 40 | RFC 8669 | `prefix-sid` |

<!-- source: internal/core/bgp/attribute/attribute.go -- attribute code constants -->
<!-- source: internal/core/bgp/attribute/origin.go -- ORIGIN attribute -->
<!-- source: internal/core/bgp/attribute/aspath.go -- AS_PATH attribute -->
<!-- source: internal/core/bgp/attribute/simple.go -- NEXT_HOP, MED, LOCAL_PREF, etc. -->
<!-- source: internal/core/bgp/attribute/community.go -- Communities, ExtendedCommunities, LargeCommunities -->
<!-- source: internal/core/bgp/attribute/mpnlri.go -- MP_REACH_NLRI, MP_UNREACH_NLRI -->

### Negotiated Capabilities and Encoding

The same wire bytes parse differently depending on negotiated capabilities:

- `AS_PATH [00 01 FD E8]` = ASN 65000 (4-byte ASN) or two ASNs 1 + 64488 (2-byte)
- NLRI `[00 00 00 01 18 0a 00 00]` = path-id + prefix (ADD-PATH) or two prefixes (no ADD-PATH)

Each peer's capabilities are hashed into a `ContextID`. `EncodingContext` carries the
encoding rules (ASN4, ADD-PATH mode per family, Extended Next Hop mappings) needed
to encode/decode correctly for that peer.

### RFC MAY Clause Decisions

Where RFCs say "MAY", Ze documents the decision explicitly:

| RFC | Clause | Ze Decision |
|-----|--------|-------------|
| RFC 4760 section 6 | Non-negotiated AFI/SAFI handling | Strict by default (NOTIFICATION). Config option `ignore-mismatch` for buggy peers. |

Decisions are tracked in `docs/architecture/rfc-may-decisions.md`.

---

## Security

### Session Authentication

| Mechanism | Status | Platform |
|-----------|--------|----------|
| TCP MD5 (RFC 2385) | Implemented | Linux |
| TTL Security / GTSM (RFC 5082) | Implemented | Linux |
| TCP-AO (RFC 5925) | Not implemented | -- |

Per-peer configuration via `md5-password` and `ttl-security` settings.

GTSM covers the session's related ICMP messages as well as its protocol
packets, which RFC 5082 Section 3 requires. A GTSM peer gets a host route
carrying hop limit 255, so an ICMP error the kernel generates toward that peer
leaves with the TTL the peer's own check expects, and an nftables input rule
that drops an ICMPv4 error quoting that session which arrives below the peer's
TTL floor. The rule names the session by the header the error quotes, the
quoted destination (the peer) and the quoted BGP port, and reads no outer
source. Any router on the path generates the error, and a forged one carries
whatever source its sender chose. An IPv6 error is refused by the kernel on
the socket's IPV6_MINHOPCOUNT, so it needs no rule. An error about any other
flow is never claimed, because Section 3 forbids dropping a packet no GTSM
session claims.
<!-- source: internal/component/gtsm/gtsm.go -- SetPeers, peerTerms -->
<!-- source: internal/component/gtsm/route_linux.go -- installHopLimitRoute -->

### Malformed Message Handling

- Never panic on malformed input. All network input is untrusted.
- Malformed messages produce the correct NOTIFICATION per RFC 4271, followed by session teardown.
- Structured log events for every malformed message with peer address, message type, and error.
- Unknown config keys are rejected with a suggestion, never silently ignored.

### Plugin Isolation

External plugins run as separate processes. A plugin crash does not bring down the
engine or other plugins. Internal plugins run as goroutines with `net.Pipe()` but
share the process. External plugin authentication uses TLS with token-based auth
(`ZE_PLUGIN_HUB_TOKEN` environment variable).

---

## Operational Behavior

### Signal Handling

| Signal | Action |
|--------|--------|
| SIGTERM | Graceful shutdown |
| SIGINT | Graceful shutdown (Ctrl+C) |
| SIGHUP | Configuration reload |
| SIGUSR1 | Status dump |
| SIGQUIT | Goroutine dump + exit (Go runtime default) |

Shutdown sends NOTIFICATION/Cease to all established peers, waits for TCP flushes,
then exits. `ze signal reload` and `ze signal stop` provide CLI equivalents.

### CLI

Ze uses a domain-based CLI dispatch. Each domain (`bgp`, `config`, `schema`, `hub`,
`exabgp`) has its own `cmd/ze/<domain>/main.go` with `func Run(args []string) int`.
Subcommands use their own `flag.FlagSet`. Exit codes: 0 = success, 1 = error,
2 = file not found.
<!-- source: internal/component/bgp/cli/main.go -- bgp domain Run() -->
<!-- source: internal/component/config/cli/main.go -- config domain Run() -->
<!-- source: internal/component/config/yang/cli/main.go -- schema domain Run() -->
<!-- source: internal/plugins/exabgp/main.go -- exabgp domain Run() -->
<!-- source: internal/component/cli/client/main.go -- cli domain Run() -->

Key commands:

| Command | Purpose |
|---------|---------|
| `ze <config>` | Start daemon |
| `ze bgp decode <hex>` | Decode BGP message to JSON |
| `ze bgp encode <text>` | Encode route to wire hex |
| `ze config validate <file>` | Validate configuration |
| `ze config edit` | Interactive config editor |
| `ze config migrate <file>` | Rewrite a config in the set or hierarchical form |
| `ze exabgp migrate <file>` | Convert ExaBGP config |
| `ze cli` | Interactive runtime CLI |
| `ze schema list` | List YANG schemas |
| `ze schema methods` | List RPCs from YANG |

### API Command Syntax

Two modes for route updates, both producing the same WireUpdate:

**Text mode** (human-readable):
```
update text origin igp next-hop 1.1.1.1 as-path [65001]
    community [no-export] nlri add 10.0.0.0/24
```

**Binary mode** (raw wire bytes):
```
update hex attr set 400101... nlri ipv4/unicast add 180a00
```

Peer selector supports: `*` (all), exact IP, glob patterns (`192.168.*.*`),
exclusion (`!addr`).

### JSON Format

All JSON output follows these conventions:

- All keys are kebab-case (never camelCase or snake_case)
- Address families: `"afi/safi"` strings
- Errors: `{"error":"description","parsed":false}`
- CLI responses: `{"status":"ok","data":{...}}` or `{"status":"error","error":"msg"}`
- Raw hex: uppercase, no `0x` prefix

---

## Testing and Quality

### Test Coverage

| Category | Count |
|----------|-------|
| Go test functions | ~6,000 |
| Functional tests (`.ci` files) | 481 |
| Fuzz targets | ~40 |

Functional tests by area: plugin behavior (140), CLI/UI (73), config parsing (60),
wire encoding (48), ExaBGP compatibility (37), wire decoding (29), config reload (11),
chaos web (4).

### TDD-First Development

Ze is developed test-driven. Every feature starts with a failing test before any
implementation code is written. Post-hoc tests validate implementations, not
requirements -- writing the test first forces the design to be testable and the
requirements to be concrete.

The development cycle:

1. **Write a failing test** that expresses the requirement
2. **Implement** the minimum code to make it pass
3. **Refactor** with confidence that the test catches regressions
4. **Wire it in** -- a unit test proves the algorithm, but a `.ci` functional test
   proves a user can reach and use the feature

A feature is not done until it has tests at every applicable level: unit tests for
logic, `.ci` tests for wiring, and interop tests for protocol-facing behavior.
"Library and interface only" is dead code -- library without wiring is never shipped.

### Three Levels of Testing

**Unit tests** (`*_test.go`) validate logic in isolation: does the parser produce the
right bytes, does the pool dedup correctly, does the FSM transition on this input.
Run with the race detector.

**Functional tests** (`.ci` files) validate integration from the user's perspective:
config file in, daemon starts, command sent, expected output received. These prove
features are wired, reachable, and usable. A Go unit test that passes with mocked
entry points is not a substitute.

**Interop tests** (`test/interop/`, `test/exabgp/`) validate compatibility with other
BGP daemons. Ze establishes real sessions with FRR, BIRD, and GoBGP in containers and
verifies correct behavior: session establishment, route exchange, graceful restart,
route refresh, next-hop handling, BFD failover, ECMP, SRv6, and remove-private-as policy.
100+ interop scenarios run across multiple implementations through a typed Go
checker catalogue and compiled container helpers. Interop correctness is
measured by real peers, not unit tests alone.

| What you are testing | Required evidence |
|---------------------|-------------------|
| Algorithm / logic | Unit test with assertion on content, not just count |
| Feature is reachable | `.ci` functional test from user entry point |
| Config option works | `.ci` test: config with option, ze parses without error |
| CLI command works | `.ci` test: run command, verify stdout/stderr/exit code |
| Wire encoding | `.ci` test: config with route, verify hex output |
| Wire decoding | `.ci` test: hex input, verify JSON output |
| Plugin behavior | `.ci` test: config + plugin + trigger, verify effect |
| Protocol compatibility | Interop test: real session with another BGP daemon |

### .ci Test Format

Ze uses a custom `.ci` functional test format (`test/` directory). Each `.ci` file
is a self-contained test: embedded configs, stdin injection, process orchestration,
and expectations in a single file.

```
stdin=ze-bgp:terminator=EOF_CONF
peer loopback { remote { ip 127.0.0.1; } ... }
EOF_CONF

cmd=ze-bgp:stdin=ze-bgp
expect=json:path=message.type:value=update
expect=exit:code=0
```

| Test Category | Location | Runner |
|---------------|----------|--------|
| Encoding | `test/encode/` | `le test bgp encode` |
| Decoding | `test/decode/` | `le test bgp decode` |
| Config parsing | `test/parse/` | `le test bgp parse` |
| Plugin behavior | `test/plugin/` | `le test bgp plugin` |
| ExaBGP compat | `test/exabgp/` | `./le test functional exabgp` |
| Integration | `test/integration/` | `./le test functional gating` |
| Unit tests | `internal/**/*_test.go` | `./le test unit bgp` and the other native groups |
| Fuzz tests | Various | `./le test fuzz run` |
| Chaos tests | Various | `./le chaos selftest unit` |

### Native Test Commands

| Command | What It Runs |
|---------|--------------|
| `./le verify current` | Static gates, Linux/amd64 SCA, unit, functional, and ExaBGP checks |
| `./le test unit bgp` | Race-instrumented BGP unit group |
| `./le test functional gating` | All release-gate `.ci` suites |
| `./le go lint run` | golangci-lint over every Go build flavor |
| `./le test fuzz run` | Every discovered Go fuzz target |
| `./le test functional exabgp` | ExaBGP compatibility suite |
| `./le chaos selftest unit` | Chaos simulator unit tests |

Full verification runs `./le verify deps vulnerability` before its unit stage.
The outer Go process stays host-native. Its exec wrapper starts host-native
`govulncheck` with `GOOS=linux GOARCH=amd64`, so the scanner loads the
Linux/amd64 package graph. The action needs network access to the live Go
vulnerability database.
<!-- source: internal/le/verify/engine/stages.go -- StagesForMode -->
<!-- source: internal/le/verify/deps/actions.go -- Actions -->
<!-- source: internal/le/verify/engine/run.go -- RunMode, RunPart -->

`./le verify current` is the pre-commit gate. Not `go test`, not any subset. Every commit
passes the full suite.

### Linting

27 linters via golangci-lint. No linter is ever disabled. The only exclusions are
`fieldalignment` (govet) and test-file exclusions for `dupl`/`goconst`/`prealloc`/`gosec`.

### Chaos Testing

Ze includes a chaos testing framework for fault injection: connection drops, delayed
messages, malformed packets, and resource exhaustion. A web dashboard visualizes test
runs and failure modes. The chaos event buffer is unbounded -- no events are ever
dropped, because losing route events breaks convergence counts.

### Fuzz Testing

libFuzzer harnesses for wire decoders: message parsing, attribute decoding, NLRI
parsing across all supported families. Short fuzz runs on every build, extended
runs on schedule.

### Test Tools

| Tool | Purpose |
|------|---------|
| `le test` | Functional test runner (`--list`, `--all`, by index) |
| `le test peer` | BGP test peer (`--sink`, `--echo`, `--port`, `--asn`) |

---

## Performance Trade-offs

Ze is written in Go. This section describes what Ze does to close the performance gap
with C (BIRD, FRR, OpenBGPd) and Rust (rustbgpd) implementations, where the remaining
gap is, and when it matters.

For a full discussion of when Ze is and is not the right choice, see
[Why Ze / Why Not Ze](why-ze.md).

### What Ze does

**Architectural choices:**

| Technique | What it avoids |
|-----------|---------------|
| Lazy-parsed `WireUpdate` | Decoding UPDATEs into intermediate structs |
| Buffer-first encoding (`WriteTo(buf, off)`) | `append()` and `make([]byte)` in wire writing |
| Skip-and-backfill | Double traversal (`Len()` then `WriteTo()`) for variable-length sections |
| ContextID matching | Re-encoding when source and destination peers share capabilities |
| Per-attribute-type pools with refcounting | Per-route attribute copies; GC pressure from millions of small objects |
| Double-buffer compaction | Pausing all readers during pool compaction (compacts incrementally instead) |
| DirectBridge for internal plugins | JSON serialization and IPC overhead on the hot path |
| Long-lived worker goroutines | Per-event goroutine creation and scheduling overhead |
| Per-destination forward workers | Head-of-line blocking across peers; write lock contention |

<!-- source: internal/component/bgp/reactor/forward_pool.go -- per-destination forward workers -->
<!-- source: internal/component/bgp/reactor/peer.go -- DirectBridge for internal plugins -->

**Allocation reduction on the hot path:**

| Technique | What it avoids |
|-----------|---------------|
| `sync.Pool` for event dispatch structs | Per-UPDATE heap allocation |
| Stack-allocated format cache | Per-event `make(map)` |
| Precomputed format cache keys | Per-event string concatenation |
| Batch drain with buffer reuse | Per-batch slice allocation |
| Pooled read/build buffers | Per-message `make([]byte)` for TCP reads and UPDATE building |

The goal is to minimize heap allocations on the per-UPDATE path so that Go's garbage
collector has less work to do. Read and write buffers come from pools. Attribute
storage uses manual refcounting in large arena-style buffers that the GC scans cheaply.

### Where Ze is slower

Ze has not been benchmarked at DFZ scale (1M+ prefixes). The numbers below are
estimates from code path analysis, not measurements.

| Factor | Estimated overhead vs. C/Rust | Why |
|--------|------------------------------|-----|
| Go runtime (GC, scheduling, bounds checks) | ~10-15% | Language choice; mitigated by pools and worker patterns |
| Plugin architecture (channel hops, batch structs) | Additional overhead on top of Go tax | Logical separation even with DirectBridge |
| External plugin path (JSON + base64 + socket) | Significant vs. direct call | Price of language-agnostic programmability |

Most of the overhead comes from choosing Go over C or Rust. The plugin architecture
adds a smaller amount on top. For external plugins (user scripts in Python, Rust,
etc.), the JSON serialization path adds substantial overhead, comparable to ExaBGP's
approach.

### When it matters

BGP CPU performance is rarely a bottleneck in operations. For most deployments
(enterprise, DC fabrics, small-to-medium ISPs), the control plane is idle 99% of the
time once converged. The 10-15% gap matters in one scenario: **large IXP route servers
with 1000+ peers during full reconvergence**, where every millisecond of convergence
time translates to stale routes and potential traffic loss. There, BIRD 3 (C,
multithreaded) and rustbgpd (Rust, tokio) have the edge. For Ze's primary targets
-- programmable route injection, monitoring, SDN integration, and moderate-scale route
servers -- the gap is not operationally significant.

Ze's chaos testing framework validates correctness under fault injection (connection
drops, delayed messages, malformed packets) but runs with small route counts (tens of
routes, not millions). Full DFZ-scale benchmarking has not been performed. The overhead
percentages above are estimates based on code analysis, not measured benchmarks.

### What "zero-copy" means in Ze

Ze uses "zero-copy" to mean zero additional copies within the application after the
initial TCP read. Go's TCP layer copies bytes from the kernel into a Go-managed buffer;
Ze cannot avoid this without `io_uring` or `mmap`, which Go does not expose. Within the
application, `WireUpdate` holds a slice reference into the read buffer, iterators walk
bytes at offsets without copying, and ContextID-matched forwarding reuses cached wire
bytes unchanged.

This is not zero-copy in the kernel-bypass sense that Rust with `bytes::Bytes` or C with
`io_uring` can achieve. The practical impact is small: the TCP read copy is a single
`memcpy` per message, dwarfed by parsing, policy evaluation, and re-encoding costs.

### Key abstractions

| Abstraction | Purpose |
|-------------|---------|
| `WireUpdate` | Lazy-parsed BGP UPDATE (iterators over wire bytes, no intermediate structs) |
| `EncodingContext` | Negotiated capabilities that determine encoding (ASN4, ADD-PATH, extended next hop) |
| `ContextID` | If source and dest peers share ContextID, forward wire bytes unchanged |
| `Pool` | Per-attribute-type pools with refcounted handles and incremental compaction |
| `Handle` | Opaque reference into a pool (buffer bit + pool index + slot) |
| `DirectBridge` | Bypasses IPC serialization for internal plugins (direct function calls) |

<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate -->
<!-- source: internal/core/bgp/context/context.go -- EncodingContext, NewEncodingContext -->
<!-- source: internal/core/bgp/context/registry.go -- ContextID -->
<!-- source: internal/component/bgp/attrpool/pool.go -- Pool -->
<!-- source: internal/component/bgp/attrpool/handle.go -- Handle -->
<!-- source: pkg/plugin/rpc/bridge.go -- DirectBridge -->

---

## Repository Layout

```
cmd/ze/                              CLI binary and subcommands (ze_core base, ze_le developer tools)
internal/component/bgp/              BGP subsystem (reactor, FSM, wire, message, capability)
internal/component/bgp/plugins/      Plugin implementations (rib, rs, gr, role, evpn, ...)
internal/component/bgp/attrpool/     Memory pools (per-attribute-type dedup)
internal/component/config/           Configuration pipeline
internal/component/plugin/           Plugin infrastructure (registry, process, server)
internal/component/hub/yang/         Environment and daemon YANG module (ze-hub-conf)
pkg/plugin/sdk/                      Public plugin SDK
pkg/plugin/rpc/                      Shared RPC types + MuxConn
pkg/zefs/                            ZeFS blob store library
test/                                Functional tests (.ci files)
docs/architecture/                   Architecture deep-dives
plan/                                Active specs
plan/learned/                        Completed spec summaries
standards/rfc/short/                           RFC summaries
standards/rfc/full/                            Full RFC text
```

For a task-oriented "where to change X" guide, see `docs/architecture/overview.md`.

---

## Related Documents

| Topic | Document |
|-------|----------|
| Canonical architecture reference | `docs/architecture/core-design.md` |
| System architecture (hub mode) | `docs/architecture/system-architecture.md` |
| Architecture overview | `docs/architecture/overview.md` |
| Buffer-first architecture | `docs/architecture/buffer-architecture.md` |
| Pool architecture | `docs/architecture/pool-architecture.md` |
| Encoding context system | `docs/architecture/encoding-context.md` |
| UPDATE building | `docs/architecture/update-building.md` |
| IPC wire format | `docs/architecture/api/wire-format.md` |
| API command syntax | `docs/architecture/api/update-syntax.md` |
| Plugin communication | `docs/architecture/api/architecture.md` |
| Configuration syntax | `docs/architecture/config/syntax.md` |
| YANG config design | `docs/architecture/config/yang-config-design.md` |
| Wire format: messages | `docs/architecture/wire/messages.md` |
| Wire format: attributes | `docs/architecture/wire/attributes.md` |
| Wire format: NLRI | `docs/architecture/wire/nlri.md` |
| Wire format: capabilities | `docs/architecture/wire/capabilities.md` |
| Feature list | `docs/features.md` |
| ZeFS blob store format | `docs/architecture/zefs-format.md` |
| Hub architecture | `docs/architecture/hub-architecture.md` |
| Hub API commands | `docs/architecture/hub-api-commands.md` |
| RIB storage design | `docs/architecture/plugin/rib-storage-design.md` |
| RIB transition | `docs/architecture/rib-transition.md` |
| Process protocol | `docs/architecture/api/process-protocol.md` |
| RFC MAY decisions | `docs/architecture/rfc-may-decisions.md` |
| .ci test format | `docs/architecture/testing/ci-format.md` |
| Interop testing | `docs/architecture/testing/interop.md` |
| Chaos testing | `docs/architecture/chaos-web-dashboard.md` |
| FSM behavior | `docs/architecture/behavior/fsm.md` |
| Signal handling | `docs/architecture/behavior/signals.md` |
