# What Ze can do today.

52 cards covering features, tools and project activity for the development version (master), grouped by scope and maturity. Each card's category shows where the feature fits: operate, routing, services, automate, observe, secure, or setup. A card earns the Complete or Supported badge only when every capability it covers meets that standard. Select Configure and use for setup and platform requirements. Evidence links show tests and known limits for each capability.

## Built for demanding operators.

Ze starts with a configuration and protocol engine. The shipped network operating system adds BGP, interface management, FIB programming, plugins, operator tools, a minimal appliance runtime, and diagnostics as one product.

### IRR Route Filtering

Build BGP import filters from the networks a peer registers.

*secure / Complete · Stub-backed* -- `IRR` `as-set`

- **Prefix-lists** from IRR data, live in the engine
- Sourced from **PeeringDB** and **RADB**
- Opt-in per peer, group or **global filter chain**

[Configure and use](https://ze-software.net/release/master/guides/irr-filtering/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-irr-bgp-import-filtering)

- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/) — Control which routes a peer sends and accepts.

## Experimental and growing.

Implemented and tested, still waiting for production evidence.

> These still need deployment evidence or hardening before production claims. Configuration may change.

### AI Tool Interfaces

Use an AI assistant over SSH when the router has no internet access.

*automate / Partial · Experimental* -- `MCP` `Generated` `AI tools`

- **MCP** exposes CLI/API commands
- AI tools read **structured output**
- Plugins expose **discoverable tools**

[Configure and use](https://ze-software.net/release/master/guides/ssh-ai-assistant/) · [Shared maturity and evidence for MCP Integration](https://ze-software.net/release/master/reference/feature-status/#feature-mcp-integration) · [Shared maturity and evidence for AI-First Design](https://ze-software.net/release/master/reference/feature-status/#feature-ai-first-design)

- [Set up a coding agent](https://ze-software.net/release/master/guides/ai-agent/) — Install the Ze skill for a local coding agent.

### SSH CLI

Connect to the router and manage it through Ze’s interactive shell.

*operate / Partial · Experimental* -- `Built-in SSH` `RBAC`

- Manage Ze without **OS shell** accounts
- **Profiles**, audit, and accounting
- **commit**, rollback, diff, completion

[Configure and use](https://ze-software.net/release/master/guides/cli/) · [Shared maturity and evidence for CLI Commands](https://ze-software.net/release/master/reference/feature-status/#feature-cli-commands)

- [Operator access](https://ze-software.net/release/master/guides/operator-access-rbac/) — Limit the commands available over SSH.

### YANG Configuration

Use one configuration model across the CLI, files and management APIs.

*operate / Partial · Experimental* -- `YANG` `ExaBGP`

- Schema-driven **validation**
- **One model** feeds every surface
- **Plugin** defined config and commands

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-configuration)

- [Edit configuration](https://ze-software.net/release/master/guides/config-editor/) — Inspect a diff and commit the candidate.

### Output Formatting

Select fields, filter rows and choose a format for command results.

*operate / Complete · Experimental* -- `Shell-like pipes` `Offline`

- **table**, **json**, **yaml**, **ndjson**
- **match**, **count**, **first**/**last**
- Offline via **ze format**

[Configure and use](https://ze-software.net/release/master/guides/cli/#choose-an-output-format) · [CLI Default Output Format evidence](https://ze-software.net/release/master/reference/feature-status/#feature-cli-default-output-format) · [Pipe Output Limiting evidence](https://ze-software.net/release/master/reference/feature-status/#feature-pipe-output-limiting)

- [Formatting options](https://ze-software.net/release/master/features/formatting/) — Compare table, JSON and streaming output.

### Web Workbench

Manage Ze in a browser using the same configuration model as the CLI.

*operate / Complete · Experimental* -- `HTMX` `SSE`

- YANG-driven **config tree**
- Same **CLI grammar** in browser
- **Live updates** via SSE

[Configure and use](https://ze-software.net/release/master/guides/web-interface/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-web-interface)

- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.

### Looking Glass

Let operators or visitors inspect the routes seen by a router.

*operate / Complete · Experimental* -- `Routes` `Topology` `Birdwatcher`

- Peer and **route viewer**
- **Topology** graph
- SSE streaming for **live state**

[Configure and use](https://ze-software.net/release/master/guides/looking-glass/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-looking-glass)

- [Public looking glass](https://ze-software.net/release/master/guides/public-looking-glass/) — Choose what visitors can query.

### System Readiness

Find missing prerequisites before starting the router.

*operate / Complete · Experimental* -- `ze doctor` `ze explain`

- Offline **pre-start checks**
- Health, warnings, and **errors**
- Structured **remediation** with `ze explain`

[Configure and use](https://ze-software.net/release/master/guides/system-readiness/) · [Shared maturity and evidence for System Readiness (`ze doctor`)](https://ze-software.net/release/master/reference/feature-status/#feature-system-readiness)

- [Inspect reports](https://ze-software.net/release/master/guides/operational-reports/) — Trace a warning or error back to its source.

### Native BGP Engine

Exchange routes with neighbours and inspect what each session learned.

*routing / Partial · Experimental* -- `BGP` `IPv4/IPv6` `FlowSpec`

- Full implementation in **Go**
- **Lazy parsing**, buffer-first encoding
- Negotiated **capabilities**

[Configure and use](https://ze-software.net/release/master/guides/bgp-peering/) · [Shared maturity and evidence for BGP Protocol](https://ze-software.net/release/master/reference/feature-status/#feature-bgp-protocol)

- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/) — Control which routes a peer sends and accepts.

### Static Routes

Set explicit next hops for destinations on the router.

*routing / Complete · Experimental* -- `ECMP` `BFD` `PBR`

- Named tables, **policy routing**
- **BFD**-tracked failover
- Multi-path **ECMP** groups

[Configure and use](https://ze-software.net/release/master/guides/static-routes/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-static-routes)

- [Track reachability](https://ze-software.net/release/master/guides/bfd/) — Choose BFD timers and check the session.

### BFD

Detect a broken forwarding path before routing timers expire.

*routing / Partial · Experimental* -- `RFC 5880` `Auth`

- **Single-hop** and **multi-hop**
- GTSM, jitter, **BGP** integration
- SHA1/MD5 **auth**, echo mode

[Configure and use](https://ze-software.net/release/master/guides/bfd/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-bfd-liveness-detection)

- [BGP peer configuration](https://ze-software.net/release/master/guides/bfd/#enabling-bfd-on-a-bgp-peer) — Attach a BFD profile to a neighbor.

### MRT Recording

Save routing updates and snapshots for offline investigation.

*routing / Complete · Experimental* -- `RFC 6396` `Analysis`

- Updates, messages, **RIB snapshots**
- **Strftime** file rotation
- Show, inject, replay, **filter**

[Configure and use](https://ze-software.net/release/master/guides/mrt-analysis/#daemon-mrt-recording) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-mrt-dump)

- [Record BGP events](https://ze-software.net/release/master/guides/configuration-model/#protocol-event-capture) — Enable a capture for a single peer.

### DNS Resolver

Choose how the router itself resolves names for Ze services.

*services / Complete · Experimental* -- `Cache` `Pipes`

- Built-in **cached** resolver
- **| resolve** and **| origin** pipe operators
- No external **daemon** needed

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#dns-name-servers) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-dns-resolver)

- [Provide LAN DNS](https://ze-software.net/release/master/guides/dns-resolver/) — Allow clients to query a local resolver.

### Plugin System

Extend the router with plugins that provide commands, configuration and events.

*automate / Partial · Experimental* -- `ExaBGP` `RPKI` `Policy`

- Plugins add **commands**, RPCs, events
- YANG roots join **CLI** and web
- Independent, **composable**

[Configure and use](https://ze-software.net/release/master/guides/plugins/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-plugins)

- [Plugin startup](https://ze-software.net/release/master/guides/plugins/#reporting-a-setup-outcome) — Distinguish success from soft and hard failures.

### Programmable

Automate configuration and operational queries from an external client.

*automate / Partial · Experimental* -- `REST` `gRPC` `gNMI`

- **REST API**, **gRPC**, **gNMI**
- Shared engine for **identical output**
- Automate from **any language**

[Configure and use](https://ze-software.net/release/master/guides/api/)
- [REST/gRPC API evidence](https://ze-software.net/release/master/reference/feature-status/#feature-rest-grpc-api)
- [gNMI evidence](https://ze-software.net/release/master/reference/feature-status/#feature-gnmi)
- [API Commands evidence](https://ze-software.net/release/master/reference/feature-status/#feature-api-commands)

- [Subscribe with gNMI](https://ze-software.net/release/master/guides/gnmi/) — Request a stream of changes to a modelled path.

### AI-First Design

Give a coding assistant the command reference for the installed Ze binary.

*automate / Complete · Experimental* -- `Self-describing` `Skills`

- **Self-describing** command catalogue from the live binary
- Every command is an **automation** surface
- Structured **diagnostics** and repair plans

[Configure and use](https://ze-software.net/release/master/guides/ai-agent/) · [Shared maturity and evidence for AI-First Design](https://ze-software.net/release/master/reference/feature-status/#feature-ai-first-design)

- [Connect an MCP client](https://ze-software.net/release/master/guides/mcp/overview/) — Make the first read-only request.

### MCP Integration

Connect an AI client to Ze to inspect routes and run commands.

*automate / Partial · Experimental* -- `MCP` `OAuth 2.1`

- **Streamable HTTP** transport, OAuth 2.1 resource server
- Server-initiated **elicitation**, task-augmented tool calls
- **MCP Apps UI** with embedded panels

[Configure and use](https://ze-software.net/release/master/guides/mcp/overview/) · [Shared maturity and evidence for MCP Integration](https://ze-software.net/release/master/reference/feature-status/#feature-mcp-integration)

- [Remote access](https://ze-software.net/release/master/guides/mcp/remote-access/) — Set up TLS or an SSH tunnel for a remote client.

### ExaBGP Compatibility

Migrate an ExaBGP configuration and check which integrations still need work.

*automate / Complete · Experimental* -- `Migration` `Bridge`

- Automatic config **migration**
- **Plugin bridge** for existing workflows
- Migration path for existing scripts

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#exabgp-migration) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-exabgp-compatibility)

- [Establish a session](https://ze-software.net/release/master/guides/bgp-peering/) — Set the peer addresses, AS numbers and families.

### Evidence Over Claims

Explore how Ze is tested against peers and under load.

*observe / Complete · Experimental* -- `Fuzz` `Interop` `Docker`

- Unit, functional, **fuzz**, chaos
- Performance **benchmarks**
- **Interop** vs FRR, BIRD, GoBGP

[Explore testing evidence](https://ze-software.net/release/master/features/interoperability-testing/) · [Interoperability Testing evidence](https://ze-software.net/release/master/reference/feature-status/#feature-interoperability-testing) · [Performance Benchmarking evidence](https://ze-software.net/release/master/reference/feature-status/#feature-performance-benchmarking)


### Development Activity

Explore the project’s commit history and how the codebase has changed.

*observe / Complete · Experimental* -- `Heatmap` `Rebuilt each publish`

- A year of **commits** and added lines, at a glance
- Built from git history each time
- Current Go code composition

[View project activity](https://ze-software.net/project/activity/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-development-activity)


### Prometheus Telemetry

Scrape router and operating system metrics into a monitoring service.

*observe / Complete · Experimental* -- `Netdata` `Prometheus`

- **138 metrics** from /proc and /sys
- **Netdata** naming, drop-in replacement
- Existing **Grafana** dashboards keep working

[Configure and use](https://ze-software.net/release/master/guides/monitoring/#prometheus-metrics) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-netdata-compatible-os-telemetry)

- [Account for traffic](https://ze-software.net/release/master/guides/traffic-usage/) — Track bytes on selected interfaces.

### Health Registry

Check which components are healthy on a running router.

*observe / Partial · Experimental* -- `HTTP` `503`

- **/health** HTTP endpoint
- Per-component **status** checks
- BGP, FIB, IPsec, L2TP, **VPP**

[Configure and use](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-health-registry)

- [Inspect reports](https://ze-software.net/release/master/guides/operational-reports/) — Trace a warning or error back to its source.

### Host Inventory

Inspect hardware, storage and recent resource use from the CLI.

*observe / Complete · Experimental* -- `CPU` `NIC` `SMART`

- **CPU**, NIC, DMI, memory, thermal
- **SMART** disk health and self-tests
- **JSON** output for pipelines

[Configure and use](https://ze-software.net/release/master/guides/command-reference/#show-host) · [Host Inventory evidence](https://ze-software.net/release/master/reference/feature-status/#feature-host-inventory) · [Storage SMART Management evidence](https://ze-software.net/release/master/reference/feature-status/#feature-storage-smart-management)

- [Resource trends](https://ze-software.net/release/master/guides/command-reference/#show-host-trend) — Check how host resource use changed over time.

### Crash Capture

Review the state saved when Ze panics.

*observe / Complete · Experimental* -- `Panic` `Syslog`

- Automatic **panic** stack traces
- Ring buffer **context** (last 64 entries)
- **show crashes** CLI command

[Configure and use](https://ze-software.net/release/master/guides/operations/#crash-capture) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-crash-capture)

- [Review logs](https://ze-software.net/release/master/guides/logging/) — Choose a logging destination and level.

### Tech-Support Bundle

Collect a diagnostic snapshot for a support request.

*observe / Complete · Experimental* -- `Offline` `JSON`

- **20 modules**, pure Go, no shell-outs
- Structured **JSON** per module
- Privacy-by-default, **gokrazy**-safe

[Configure and use](https://ze-software.net/release/master/guides/production-diagnostics/#support-archive) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-tech-support-bundle)

- [Inspect reports](https://ze-software.net/release/master/guides/operational-reports/) — Trace a warning or error back to its source.

### Production Diagnostics

Start with a symptom and isolate the cause on a running router.

*observe / Complete · Experimental* -- `CLI` `MCP`

- 11 built-in tools replacing **ss, dmesg, lsof**
- **tcpdump**, traceroute, ping, mtr
- All exposed via **MCP** for AI debugging

[Configure and use](https://ze-software.net/release/master/guides/production-diagnostics/)
- [Core Diagnostics evidence](https://ze-software.net/release/master/reference/feature-status/#feature-core-diagnostics)
- [Packet Capture and Decode evidence](https://ze-software.net/release/master/reference/feature-status/#feature-packet-capture-and-decode)
- [Runtime Diagnostics evidence](https://ze-software.net/release/master/reference/feature-status/#feature-runtime-diagnostics)

- [Diagnose a symptom](https://ze-software.net/release/master/guides/production-diagnostics/#quick-reference) — Find the first check for a specific failure.

### Secure by Default

Limit access to router commands by operator role.

*secure / Partial · Experimental* -- `SSH` `RBAC` `RPKI` `ASPA`

- **SSH** access to the CLI
- **RPKI** route origin validation
- No **other daemons** needed

[Configure and use](https://ze-software.net/release/master/guides/operator-access-rbac/) · [Shared maturity and evidence for CLI Commands](https://ze-software.net/release/master/reference/feature-status/#feature-cli-commands) · [RPKI Per-Peer Action evidence](https://ze-software.net/release/master/reference/feature-status/#feature-rpki-per-peer-action)

- [Configure login](https://ze-software.net/release/master/guides/authentication/) — Set up a local account or SSH key.

### TACACS+ AAA

Authenticate operators and record commands through TACACS+.

*secure / Partial · Experimental* -- `RFC 8907` `Accounting`

- SSH login via **TACACS+**
- Command **accounting** START/STOP
- Server failover, **local** fallback

[Configure and use](https://ze-software.net/release/master/guides/tacacs/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-tacacs-aaa)

- [Review audit records](https://ze-software.net/release/master/guides/audit/) — Find login failures and configuration changes.

### Audit Trail

Trace a configuration change or failed login to a time and an actor.

*secure / Complete · Experimental* -- `Commits` `Auth`

- Config **commit**, discard, and reload
- Failed **auth** on every interface
- Filter by action, actor, and **time**

[Configure and use](https://ze-software.net/release/master/guides/audit/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-local-audit-trail)

- [Configure login](https://ze-software.net/release/master/guides/authentication/) — Set up a local account or SSH key.

### PKI Store

Keep certificates and trust chains in one place for Ze services.

*secure / Complete · Experimental* -- `X.509` `TLS`

- YANG-modelled **certificate** management
- Chain validation, **expiry** checks
- Shared by IPsec, **TLS**, mutual auth

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#pki-certificate-store) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-pki-certificate-store)

- [Build an IPsec tunnel](https://ze-software.net/release/master/guides/ipsec/) — Choose proposals and configure peers.

### Minimal Appliance Mode

Run Ze as the management interface on a dedicated appliance.

*setup / Complete · Experimental* -- `Appliance` `Server`

- **Kernel, init, Ze** runtime
- No **package manager** or general shell
- **ISO/PXE** bare-metal install and Linux server with **systemd**

[Configure and use](https://ze-software.net/release/master/guides/appliance/) · [Shared maturity and evidence for Installation](https://ze-software.net/release/master/reference/feature-status/#feature-installation)

- [Persistent storage](https://ze-software.net/release/master/guides/appliance/#persistent-storage) — Find the files that survive a reboot.

### Runs Itself

Update a deployed Ze binary and check the router after the change.

*setup / Complete · Experimental* -- `Update` `Systemd`

- Binary **self-update**
- Built-in **readiness** checks
- No **orchestrator** needed

[Configure and use](https://ze-software.net/release/master/guides/self-update/) · [Self-Update evidence](https://ze-software.net/release/master/reference/feature-status/#feature-self-update) · [Shared maturity and evidence for System Readiness (`ze doctor`)](https://ze-software.net/release/master/reference/feature-status/#feature-system-readiness)

- [Plan a recovery](https://ze-software.net/release/master/guides/lifecycle/) — Follow the recovery order for the running system.

### Docker Support

Run Ze in a container while keeping state outside the image.

*setup / Complete · Experimental* -- `Daemon only` `Scratch` `Compose`

- **Static binary** on scratch base
- **Compose** support included
- Optional **build tags**

[Configure and use](https://ze-software.net/release/master/guides/docker/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-docker-support)

- [Try a local session](https://ze-software.net/release/master/guides/quickstart/) — Run two BGP peers and verify a route.

### Feature Gates

Choose which router subsystems to include when building Ze.

*setup / Partial · Experimental* -- `36 subsystems` `Default on`

- Compile out **whole subsystems**, BGP included
- Smaller binary, smaller **attack surface**
- Config **fails closed** on blocks the build lacks

[Configure and use](https://ze-software.net/release/master/guides/ubuntu-build-install/#2-build-ze) · [Shared maturity and evidence for BGP Protocol](https://ze-software.net/release/master/reference/feature-status/#feature-bgp-protocol)

- [Install Ze](https://ze-software.net/release/master/guides/ze-install/) — Select a deployment method for the target host.

### IPsec VPN

Connect sites or remote clients with encrypted tunnels.

*services / Partial · Experimental* -- `IKEv2` `X.509` `EAP`

- Full **IKEv2** engine, rekeying, DPD
- **NAT-T**, keepalive, XFRM interfaces
- EAP-MSCHAPv2, **EAP-TLS**, road warrior

[Configure and use](https://ze-software.net/release/master/guides/ipsec/)
- [IKEv2 Engine evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ikev2-engine)
- [IPsec NAT Traversal evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-nat-traversal)
- [XFRM Interfaces evidence](https://ze-software.net/release/master/reference/feature-status/#feature-xfrm-interfaces)
- [IPsec EAP Authentication evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-eap-authentication)

- [Check the tunnel MTU](https://ze-software.net/release/master/guides/ipsec/#path-mtu-of-a-tunnel) — Find the largest packet the path carries.

### L2TPv2 BNG

Terminate or concentrate PPP subscriber sessions over L2TPv2.

*services / Partial · Experimental* -- `PPP` `RADIUS` `CQM`

- RFC 2661 **LNS and LAC** with PPP
- **RADIUS** auth, accounting, CoA
- CQM monitoring, **shaping**, web UI

[Configure and use](https://ze-software.net/release/master/guides/l2tp/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-l2tpv2-bng)

- [PPPoE access](https://ze-software.net/release/master/guides/pppoe/) — Set up an access concentrator.

### PPPoE Access

Provide broadband access to subscribers on an Ethernet segment.

*services / Partial · Experimental* -- `RFC 2516` `PPP`

- **Access concentrator** with discovery FSM
- Shared **PPP driver** with L2TP
- **PAP**, **CHAP-MD5**, and **MS-CHAPv2** authentication

[Configure and use](https://ze-software.net/release/master/guides/pppoe/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-pppoe-access)

- [L2TP access](https://ze-software.net/release/master/guides/l2tp/) — Configure a tunnel and its PPP sessions.

### Interface Management

Configure physical links, virtual interfaces and tunnels.

*services / Complete · Experimental* -- `Netlink` `DHCP`

- Ethernet, VLAN, bridge, **WireGuard**
- 8 tunnel kinds, **DHCP** client
- NTP sync, **offload** tuning, mirroring

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) · [Interfaces evidence](https://ze-software.net/release/master/reference/feature-status/#feature-interfaces) · [IPv6 Router Advertisements evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ipv6-router-advertisements)

- [Interface types](https://ze-software.net/release/master/features/interfaces/) — Review the available links and tunnel types.

### Firewall

Filter packets and translate addresses on the router.

*services / Partial · Experimental* -- `nftables` `NAT`

- **15 match** types, 19 actions
- SNAT, DNAT, **masquerade**
- FlowSpec-to-firewall **bridge**

[Configure and use](https://ze-software.net/release/master/guides/firewall/) · [Firewall evidence](https://ze-software.net/release/master/reference/feature-status/#feature-firewall) · [FlowSpec-to-Firewall Bridge evidence](https://ze-software.net/release/master/reference/feature-status/#feature-flowspec-to-firewall-bridge)

- [Apply FlowSpec](https://ze-software.net/release/master/guides/flowspec-protected-router/) — Translate a received rule into a firewall action.

### Policy Routing

Choose a next hop or routing table based on packet fields.

*services / Complete · Experimental* -- `nftables` `PBR`

- **L3/L4 match** criteria
- Table steering, **next-hop** actions
- TCP-MSS clamping, **interface** wildcards

[Configure and use](https://ze-software.net/release/master/guides/policy-routing/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-policy-routing)

- [Add a static route](https://ze-software.net/release/master/guides/static-routes/) — Set a destination and next hop.

### VPP Data Plane

Try VPP forwarding on a lab router with a separate data plane.

*services / Complete · Experimental* -- `DPDK` `GoVPP`

- **FIB** programming via GoVPP
- MPLS **label** operations
- Per-interface **Prometheus** metrics

[Configure and use](https://ze-software.net/release/master/guides/vpp/)
- [Route Installation evidence](https://ze-software.net/release/master/reference/feature-status/#feature-route-installation)
- [VPP Firewall Backend evidence](https://ze-software.net/release/master/reference/feature-status/#feature-vpp-firewall-backend)
- [VPP Traffic Control Backend evidence](https://ze-software.net/release/master/reference/feature-status/#feature-vpp-traffic-control-backend)

- [Shape traffic](https://ze-software.net/release/master/guides/traffic-control/) — Configure queues and rate limits.

### MPLS / LDP / RSVP-TE

Forward labelled traffic and signal paths through an MPLS network.

*routing / Partial · Experimental* -- `Labels` `Signaling`

- Kernel MPLS FIB, **push/swap/pop**
- LDP **discovery** and sessions
- RSVP-TE **ERO**, bandwidth admission

[Configure and use](https://ze-software.net/release/master/guides/mpls/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-mpls-ldp-rsvp-te)

- [Signal an explicit path](https://ze-software.net/release/master/guides/rsvp-te/) — Set up an RSVP-TE tunnel.

### OSPFv2 / OSPFv3

Exchange link-state routes with IPv4 and IPv6 neighbours.

*routing / Partial · Experimental* -- `RFC 2328` `RFC 5340` `ECMP`

- One **ospf** engine, IPv4 and IPv6 address families
- SPF/ABR, **NSSA**, virtual links, NBMA/P2MP
- Redistribution, **SR**, BFD, graceful restart

[Configure and use](https://ze-software.net/release/master/guides/ospf/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ospf)

- [Redistribute routes](https://ze-software.net/release/master/guides/redistribution/) — Choose which sources feed another protocol.

### IS-IS

Build a dual-stack routing domain with IS-IS adjacencies.

*routing / Partial · Experimental* -- `ISO 10589` `Dual-stack`

- **L1/L2** link-state IGP over Layer 2
- RFC 5304/5310 **authentication**, key chains
- Dual-stack **IPv6**, redistributes with BGP

[Configure and use](https://ze-software.net/release/master/guides/isis/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-is-is)

- [Redistribute routes](https://ze-software.net/release/master/guides/redistribution/) — Choose which sources feed another protocol.

### VRRP

Keep a default gateway available when a router or link fails.

*routing / Partial · Experimental* -- `RFC 9568` `RFC 3768` `Virtual MAC`

- First-hop **gateway redundancy**, IPv4 and IPv6
- Per-group **virtual-MAC** macvlan for L2 failover
- **keepalived** interop, compile-out

[Configure and use](https://ze-software.net/release/master/guides/vrrp/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-vrrp)

- [Track reachability](https://ze-software.net/release/master/guides/bfd/) — Choose BFD timers and check the session.

### Flow Export

Send sampled packets or connection records to a collector.

*observe / Partial · Experimental* -- `sFlow` `NetFlow` `IPFIX`

- **sFlow v5**, NetFlow v9, IPFIX
- Packet sampling, **conntrack** flows
- BGP **next-hop** enrichment

[Configure and use](https://ze-software.net/release/master/guides/flow-export/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-flow-export)

- [Account for traffic](https://ze-software.net/release/master/guides/traffic-usage/) — Track bytes on selected interfaces.

### DDoS and Anomaly Detection

Identify unusual traffic and decide how to respond to an incident.

*secure / Complete · Experimental* -- `DDoS` `Anomaly` `FlowSpec`

- **Volumetric** and behavioral detection
- Bounded incident **history** with durations
- Local and upstream **auto-mitigation**

[Configure and use](https://ze-software.net/release/master/guides/anomaly/)
- [Volumetric DDoS Detection and Mitigation evidence](https://ze-software.net/release/master/reference/feature-status/#feature-volumetric-ddos-detection-and-mitigation)
- [Behavioral Anomaly Detection evidence](https://ze-software.net/release/master/reference/feature-status/#feature-behavioral-anomaly-detection)
- [Autonomous Anomaly Response evidence](https://ze-software.net/release/master/reference/feature-status/#feature-autonomous-anomaly-response)

- [Mitigate an attack](https://ze-software.net/release/master/guides/ddos-mitigation/) — Choose a response to a traffic spike.

### ISO and PXE Install

Provision a bare-metal router from installation media or the network.

*setup / Complete · Experimental* -- `PXE` `ISO`

- **PXE** bare-metal provisioning
- Installer **ISO** media
- Local **systemd** install and uninstall

[Configure and use](https://ze-software.net/release/master/guides/ze-install/#appliance-iso-install) · [Shared maturity and evidence for Installation](https://ze-software.net/release/master/reference/feature-status/#feature-installation)

- [Install Ze](https://ze-software.net/release/master/guides/ze-install/) — Select a deployment method for the target host.

### Kernel Tunables

Apply Linux kernel settings from the router configuration.

*setup / Complete · Experimental* -- `Sysctl` `Profiles`

- Three-layer **precedence**
- Named **profiles** (DSR, router, hardened)
- Originals **restored** on stop

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#sysctl-configuration) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-kernel-tunable-management)

- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.

### AS112 Anycast DNS

Answer queries for special-use reverse DNS zones at an anycast node.

*services / Partial · Experimental* -- `AS112` `Anycast`

- Authoritative **sink zones** on four fixed anycast addresses (RFC 7534/7535)
- Conditional **BGP origination** via healthcheck-gated watchdog
- Anycast IPs bound on **lo** automatically, never operator-typed

[Configure and use](https://ze-software.net/release/master/guides/as112/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-as112-anycast-dns)

- [Establish a session](https://ze-software.net/release/master/guides/bgp-peering/) — Set the peer addresses, AS numbers and families.

### Segment Routing

Exchange SRv6 service information across a BGP session.

*routing / Partial · Experimental* -- `SAFI 73` `SRv6`

- **SR-Policy** NLRI (RFC 9830), SAFI 73
- MPLS and **SRv6** binding SID, tunnel encap
- **ExaBGP bridge** for SR-Policy migration

[Configure and use](https://ze-software.net/release/master/guides/bgp-peering/#exchange-srv6-routes) · [Shared maturity and evidence for BGP Protocol](https://ze-software.net/release/master/reference/feature-status/#feature-bgp-protocol)

- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/) — Control which routes a peer sends and accepts.

### Fleet Management

Distribute each router’s configuration from a central hub.

*automate / Complete · Experimental* -- `Managed config` `TLS hub`

- Per-client **configuration** and authentication
- Cached config with **reconnect** and heartbeat
- Version hashing and **two-phase** fetch

[Configure and use](https://ze-software.net/release/master/guides/fleet-config/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-fleet-management)

- [Reload configuration](https://ze-software.net/release/master/guides/config-reload/) — Check which changes require a restart.

## Release roadmap

The [release roadmap](https://ze-software.net/project/roadmap/) lists remaining work for the first release, later improvements, and proposals from the project's recorded plans. A plan does not mean a feature is ready to use.
