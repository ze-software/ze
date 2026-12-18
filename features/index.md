# Every feature Ze ships.

52 implemented feature cards, grouped by scope and maturity. Each card's category shows where the feature fits: operate, routing, services, automate, observe, secure, or setup. Everything shipped runs in both daemon and appliance modes unless a card says otherwise.

## Built for demanding operators.

First-release ready: complete in scope and either Supported (all six automated gates passed) or Stub-backed where no live third-party dependency can be tested against.

### IRR Route Filtering

*secure / Complete · Stub-backed* -- `IRR` `as-set`

- **Prefix-lists** from IRR data, live in the engine
- Sourced from **PeeringDB** and **RADB**
- Opt-in per peer, group or **global filter chain**

[Learn more](https://ze-software.net/guides/irr-filtering/)

## Feature-complete, pre-release.

These features implement their full declared scope and run today, while still marked experimental before clearing all six automated Supported gates.

> No feature is claimed as [Supported](../reference/feature-status/#term-supported) until its recorded real-path runs, RFC proof and release defect checks all pass. The [feature status page](../reference/feature-status/) shows the exact evidence for every declaration.

### Output Formatting

*operate / Complete · Experimental* -- `Shell-like pipes` `Offline`

- **table**, **json**, **yaml**, **ndjson**
- **match**, **count**, **first**/**last**
- Offline via **ze pipe**
- **Every command**, no rendering flags

[Learn more](https://ze-software.net/features/formatting/)

### Web Workbench

*operate / Complete · Experimental* -- `HTMX` `SSE`

- **Configuration tree** defined by YANG schemas
- Same **command syntax** in browser and CLI
- **Live updates** via SSE

[Learn more](https://ze-software.net/features/web-interface/)

### Looking Glass

*operate / Complete · Experimental* -- `Routes` `Topology` `Birdwatcher`

- Peer and **route viewer**
- **Topology** graph
- SSE streaming for **live state**

[Learn more](https://ze-software.net/features/looking-glass/)

### Development Activity

*observe / Complete · Experimental* -- `Heatmap` `Rebuilt each publish`

- A year of **commits** and added lines, at a glance
- Built from git history each time
- Current Go code composition

[Learn more](https://ze-software.net/project/activity/)

### Tech-Support Bundle

*observe / Complete · Experimental* -- `Offline` `JSON`

- **20 modules** written in Go, without external commands
- Structured **JSON** per module
- Privacy-by-default, **gokrazy**-safe

[Learn more](https://ze-software.net/guides/production-diagnostics/)

### Audit Trail

*secure / Complete · Experimental* -- `Commits` `Auth`

- Config **commit**, discard, and reload
- Failed **auth** on every interface
- Filter by action, actor, and **time**

[Learn more](https://ze-software.net/guides/audit/)

### PKI Store

*secure / Complete · Experimental* -- `X.509` `TLS`

- YANG-modelled **certificate** management
- Chain validation, **expiry** checks
- Shared by IPsec, **TLS**, mutual auth
- **Local CA** issues 24-hour certs to Ze's components

[Learn more](https://ze-software.net/reference/feature-status/)

### Interface Management

*services / Complete · Experimental* -- `Kernel` `DHCP`

- Ethernet, VLAN, bridge, **WireGuard**
- 8 tunnel kinds, **DHCP** client
- NTP sync, **offload** tuning, mirroring
- Built-in **IPv6 Router Advertisements**, an alternative to radvd

[Learn more](https://ze-software.net/features/interfaces/)

### Policy Routing

*services / Complete · Experimental* -- `nftables` `PBR`

- **L3/L4 match** criteria
- Select routing tables and **next hops**
- TCP-MSS clamping, **interface** wildcards

[Learn more](https://ze-software.net/guides/policy-routing/)

### DDoS and Anomaly Detection

*secure / Complete · Experimental* -- `DDoS` `Anomaly` `FlowSpec`

- **Volumetric** and behavioral detection
- Bounded incident **history** with durations
- Local and upstream **auto-mitigation**

[Learn more](https://ze-software.net/guides/anomaly/)

### ISO and PXE Install

*setup / Complete · Experimental* -- `PXE` `ISO`

- **PXE** bare-metal provisioning
- Current amd64 installation **ISO under 150 MB**
- Local **systemd** install and uninstall

[Learn more](https://ze-software.net/guides/ze-install/)

### Kernel Tunables

*setup / Complete · Experimental* -- `Sysctl` `Profiles`

- Three-layer **precedence**
- Named **profiles** (DSR, router, hardened)
- Originals **restored** on stop

[Learn more](https://ze-software.net/reference/plugins/sysctl/)

### Fleet Management

*automate / Complete · Experimental* -- `Managed config` `TLS hub`

- Per-client **configuration** and **pinned** hub certificate
- Cached config with **reconnect** and heartbeat
- Version hashing and **two-phase** fetch

[Learn more](https://ze-software.net/guides/fleet-config/)

### System Readiness

*operate / Complete · Experimental* -- `ze doctor` `ze show diagnostic`

- Offline **pre-start checks**
- Health, warnings, and **errors**
- Structured **remediation** with `ze show diagnostic`

[Learn more](https://ze-software.net/guides/system-readiness/)

### Static Routes

*routing / Complete · Experimental* -- `ECMP` `BFD` `PBR`

- Named tables, **policy routing**
- **BFD**-tracked failover
- Multi-path **ECMP** groups

[Learn more](https://ze-software.net/guides/static-routes/)

### MRT Recording

*routing / Complete · Experimental* -- `RFC 6396` `Analysis`

- Updates, messages, **RIB snapshots**
- **Strftime** file rotation
- Show, inject, replay, **filter**

[Learn more](https://ze-software.net/guides/mrt-analysis/)

### DNS Resolver

*services / Complete · Experimental* -- `Cache` `Pipes`

- Built-in **cached** resolver
- **| resolve** and **| origin** pipe operators
- No external **daemon** needed

[Learn more](https://ze-software.net/features/dns-resolver/)

### MCP Integration

*automate / Complete · Experimental* -- `MCP` `OAuth 2.1`

- **Streamable HTTP** transport, OAuth 2.1 resource server
- Server requests for **user input**, tool calls tracked as tasks
- **MCP Apps UI** with embedded panels

[Learn more](https://ze-software.net/features/mcp-integration/)

### ExaBGP Compatibility

*automate / Complete · Experimental* -- `Migration` `Bridge`

- Automatic config **migration**
- **Plugin bridge** for existing workflows
- Migration path for existing scripts

[Learn more](https://ze-software.net/features/exabgp-compatibility/)

### Evidence Over Claims

*observe / Complete · Experimental* -- `Fuzz` `Interop` `Docker`

- Unit, functional, **fuzz**, chaos
- Performance **benchmarks**
- **Interop** vs FRR, BIRD, GoBGP

[Learn more](https://ze-software.net/features/interoperability-testing/)

### Prometheus Telemetry

*observe / Complete · Experimental* -- `Netdata` `Prometheus`

- **Prometheus metrics** from /proc and /sys
- **Netdata** metric names and labels
- Built for existing **Grafana** dashboards

[Learn more](https://ze-software.net/guides/monitoring/)

### Host Inventory

*observe / Complete · Experimental* -- `CPU` `NIC` `SMART`

- **CPU**, NIC, DMI, memory, thermal
- **SMART** disk health and self-tests
- **JSON** output for pipelines

[Learn more](https://ze-software.net/reference/feature-status/)

### Crash Capture

*observe / Complete · Experimental* -- `Panic` `Syslog`

- Automatic **panic** stack traces
- Last 64 **diagnostic entries** saved with each crash
- **show crashes** CLI command

[Learn more](https://ze-software.net/reference/plugins/crashes/)

### Production Diagnostics

*observe / Complete · Experimental* -- `CLI` `MCP`

- Built-in tools replacing **ss, dmesg, lsof**
- **tcpdump**, traceroute, ping, mtr
- All exposed via **MCP** for AI debugging

[Learn more](https://ze-software.net/guides/production-diagnostics/)

### Minimal Appliance Mode

*setup / Complete · Experimental* -- `Appliance` `Server`

- **Kernel, init, Ze** runtime
- No **package manager** or general shell
- **ISO/PXE** bare-metal install
- Linux server with **systemd**

[Learn more](https://ze-software.net/guides/appliance/)

### Runs Itself

*setup / Complete · Experimental* -- `Update` `Systemd`

- Binary **self-update**
- Built-in **readiness** checks
- No **orchestrator** needed

[Learn more](https://ze-software.net/features/introspection/)

### Docker Support

*setup / Complete · Experimental* -- `Daemon only` `Scratch` `Compose`

- **Static binary** on scratch base
- **Compose** support included
- Optional **build tags**

[Learn more](https://ze-software.net/guides/docker/)

## Implemented with known gaps.

These features have working code and can be evaluated today, with specific named scope gaps or unfinished parts.

> Each entry on the [feature status page](../reference/feature-status/) lists the exact scope gaps that remain. Configuration may change before a feature reaches [Supported](../reference/feature-status/#term-supported).

### IPsec VPN

*services / Partial · Experimental* -- `IKEv2` `X.509` `EAP`

- Full **IKEv2** engine, rekeying, DPD
- **NAT-T**, keepalive, XFRM interfaces
- EAP-MSCHAPv2, **EAP-TLS**, road warrior
- **CRL** and OCSP revocation checks on EAP-TLS

[Learn more](https://ze-software.net/guides/ipsec/)

### L2TPv2 BNG

*services / Partial · Experimental* -- `PPP` `RADIUS` `CQM`

- RFC 2661 **LNS and LAC** with PPP
- **RADIUS** auth, accounting, CoA
- CQM monitoring, **shaping**, web UI

[Learn more](https://ze-software.net/guides/l2tp/)

### PPPoE Access

*services / Partial · Experimental* -- `RFC 2516` `PPP`

- **Access concentrator** with PPPoE discovery
- Kernel session data plane; **VPP** works but is not supported in the first release
- Shared **PPP driver** with L2TP
- **PAP**, **CHAP-MD5**, and **MS-CHAPv2** authentication

[Learn more](https://ze-software.net/guides/pppoe/)

### Firewall

*services / Partial · Experimental* -- `nftables` `NAT`

- **15 match** types, 19 actions
- SNAT, DNAT, **masquerade**
- FlowSpec-to-firewall **bridge**
- **DNS-sourced** address groups, TTL-tracked

[Learn more](https://ze-software.net/guides/firewall/)

### VPP Data Plane

*services / Partial · Experimental* -- `DPDK` `GoVPP`

- **Works, but not supported in the first release**, which forwards through the Linux kernel
- **FIB** programming via GoVPP
- MPLS **label** operations
- Per-interface **Prometheus** metrics

[Learn more](https://ze-software.net/guides/vpp/)

### MPLS / LDP / RSVP-TE

*routing / Partial · Experimental* -- `Labels` `Signaling`

- Kernel MPLS FIB, **push/swap/pop**
- LDP **discovery** and sessions
- RSVP-TE **ERO**, bandwidth admission

[Learn more](https://ze-software.net/guides/mpls/)

### OSPFv2 / OSPFv3

*routing / Partial · Experimental* -- `RFC 2328` `RFC 5340` `ECMP`

- One **ospf** engine, IPv4 and IPv6 address families
- SPF/ABR, **NSSA**, virtual links, NBMA/P2MP
- Redistribution, **SR**, BFD, graceful restart
- Interface cost priced from **link speed**

[Learn more](https://ze-software.net/guides/ospf/)

### IS-IS

*routing / Partial · Experimental* -- `ISO 10589` `Dual-stack`

- **L1/L2** link-state IGP over Layer 2
- RFC 5304/5310 **authentication**, key chains
- Dual-stack **IPv6**, redistributes with BGP

[Learn more](https://ze-software.net/guides/isis/)

### VRRP

*routing / Partial · Experimental* -- `RFC 9568` `RFC 3768` `Virtual MAC`

- First-hop **gateway redundancy**, IPv4 and IPv6
- Per-group **virtual-MAC** macvlan for L2 failover
- Tested with **keepalived**; can be excluded at build time
- **Interface tracking**, accept-mode

[Learn more](https://ze-software.net/guides/vrrp/)

### Flow Export

*observe / Partial · Experimental* -- `sFlow` `NetFlow` `IPFIX`

- **sFlow v5**, NetFlow v9, IPFIX
- Packet sampling, **conntrack** flows
- BGP **next-hop** enrichment

[Learn more](https://ze-software.net/guides/flow-export/)

### AS112 Anycast DNS

*services / Partial · Experimental* -- `AS112` `Anycast`

- Authoritative **sink zones** on four fixed anycast addresses (RFC 7534/7535)
- **BGP announcements** controlled by DNS health checks
- Anycast addresses added to **lo** automatically

[Learn more](https://ze-software.net/guides/as112/)

### Segment Routing

*routing / Partial · Experimental* -- `SAFI 73` `SRv6`

- **SR-Policy** NLRI (RFC 9830), SAFI 73
- MPLS and **SRv6** binding SID, tunnel encap
- **ExaBGP bridge** for SR-Policy migration

[Learn more](https://ze-software.net/features/srv6/)

### AI Tool Interfaces

*automate / Partial · Experimental* -- `MCP` `Generated` `AI tools`

- **MCP** exposes CLI/API commands
- AI tools read **structured output**
- Plugins expose **discoverable tools**

[Learn more](https://ze-software.net/features/ai-first/)

### SSH CLI

*operate / Partial · Experimental* -- `Built-in SSH` `RBAC`

- Manage Ze without **OS shell** accounts
- **Profiles**, audit, and accounting
- **commit**, rollback, diff, completion

[Learn more](https://ze-software.net/features/cli-commands/)

### YANG Configuration

*operate / Partial · Experimental* -- `YANG` `ExaBGP`

- Schema-driven **validation**
- **One model** feeds every surface
- **Plugin** defined config and commands

[Learn more](https://ze-software.net/features/bgp-configuration/)

### Native BGP Engine

*routing / Partial · Experimental* -- `BGP` `IPv4/IPv6` `FlowSpec`

- Full implementation in **Go**
- **Lazy parsing**, buffer-first encoding
- Negotiated **capabilities**

[Learn more](https://ze-software.net/features/bgp-protocol/)

### BFD

*routing / Partial · Experimental* -- `RFC 5880` `Auth`

- **Single-hop** and **multi-hop**
- GTSM, jitter, **BGP** integration
- SHA1/MD5 **auth**, echo mode
- **Strict mode** holds a BGP peer down until BFD is up

[Learn more](https://ze-software.net/features/bgp-protocol/)

### Plugin System

*automate / Partial · Experimental* -- `ExaBGP` `RPKI` `Policy`

- Plugins add **commands**, RPCs, events
- Plugin configuration appears in the **CLI** and web editor
- Independent plugins can be **combined**
- Each plugin declares what its **failure** means

[Learn more](https://ze-software.net/reference/plugins/)

### Programmable

*automate / Partial · Experimental* -- `REST` `gRPC` `gNMI`

- **REST API**, **gRPC**, **gNMI**
- Shared engine for **identical output**
- Automate from **any language**

[Learn more](https://ze-software.net/features/api-commands/)

### AI-First Design

*automate / Partial · Experimental* -- `Self-describing` `Skills`

- **Self-describing** command catalog from the live binary
- Every command is available to **automation**
- Structured **diagnostics** and repair plans
- `ze create agent skill` sets up **Claude Code** and **Codex**

[Learn more](https://ze-software.net/features/ai-first/)

### Health Registry

*observe / Partial · Experimental* -- `HTTP` `503`

- **/health** HTTP endpoint
- Per-component **status** checks
- BGP, FIB, IPsec, L2TP

[Learn more](https://ze-software.net/guides/system-readiness/)

### Secure by Default

*secure / Partial · Experimental* -- `SSH` `RBAC` `RPKI` `ASPA`

- **SSH** access to the CLI
- **RPKI** route origin validation
- No **other daemons** needed

[Learn more](https://ze-software.net/reference/plugins/)

### TACACS+ AAA

*secure / Partial · Experimental* -- `RFC 8907` `Accounting`

- SSH login via **TACACS+**
- Command **accounting** START/STOP
- Server failover, **local** fallback

[Learn more](https://ze-software.net/guides/tacacs/)

### Choose Features at Build Time

*setup / Partial · Experimental* -- `36 subsystems` `Default on`

- Exclude **whole subsystems** from the binary, including BGP
- Smaller binary with **less exposed code**
- Reject configuration for **features absent** from the build

[Learn more](https://ze-software.net/guides/quickstart/)

## Release roadmap

The [release roadmap](https://ze-software.net/project/roadmap/) lists remaining work for the first release, later improvements, and proposals from the project's recorded plans. A plan does not mean a feature is ready to use.
