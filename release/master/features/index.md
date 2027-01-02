# What Ze can do today.

89 cards covering features, tools and project activity for the development version (master), grouped by scope and maturity. Each card's category shows where the feature fits: operate, routing, services, automate, observe, secure, or setup. A card earns the Complete or Supported badge only when every capability it covers meets that standard. Select Configure and use for setup and platform requirements. Evidence links show tests and known limits for each capability.

## Built for demanding operators.

First-release ready: complete in scope and either Supported (all six automated gates passed) or Stub-backed where no live third-party dependency can be tested against.

### IRR Route Filtering

Build BGP import filters from the networks a peer registers.

*secure / Complete · Stub-backed* -- `IRR` `as-set`

- Look up AS-SETs and their prefixes
- Apply filtering to peers or groups
- Make exceptions for individual sessions

[Configure and use](https://ze-software.net/release/master/guides/irr-filtering/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-irr-bgp-import-filtering)

- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/) — Control which routes a peer sends and accepts.
- [Check policy results](https://ze-software.net/release/master/guides/bgp-policy/#verify-policy) — Inspect accepted and advertised routes.
- [Validate origins](https://ze-software.net/release/master/guides/rpki/) — Choose how to handle an invalid route.

## Feature-complete, pre-release.

These features implement their full declared scope and run today, while still marked experimental before clearing all six automated Supported gates.

> No feature is claimed as [Supported](../reference/feature-status/#term-supported) until its recorded real-path runs, RFC proof and release defect checks all pass. The [feature status page](../reference/feature-status/) shows the exact evidence for every declaration.

### Output Formatting

Select fields, filter rows and choose a format for command results.

*operate / Complete · Experimental* -- `Shell-like pipes` `Offline`

- Switch between tables and structured output
- Match, count or limit rows
- Process saved results offline with `ze pipe`

[Configure and use](https://ze-software.net/release/master/guides/cli/#choose-an-output-format)
- [CLI Default Output Format evidence](https://ze-software.net/release/master/reference/feature-status/#feature-cli-default-output-format)
- [Pipe Output Limiting evidence](https://ze-software.net/release/master/reference/feature-status/#feature-pipe-output-limiting)
- [Shared maturity and evidence for Resolution CLI and Pipes](https://ze-software.net/release/master/reference/feature-status/#feature-resolution-cli-and-pipes)
- [Plugin-Declared Pipe Aliases evidence](https://ze-software.net/release/master/reference/feature-status/#feature-plugin-declared-pipe-aliases)

- [Filter command output](https://ze-software.net/release/master/guides/cli/#pipe-syntax) — Select fields and narrow a result.
- [Command views](https://ze-software.net/release/master/guides/cli/#pipe-aliases-and-command-views) — Find the views and aliases a command offers.
- [Formatting options](https://ze-software.net/release/master/features/formatting/) — Compare table, JSON and streaming output.

### Web Workbench

Manage Ze in a browser using the same configuration model as the CLI.

*operate / Complete · Experimental* -- `HTMX` `SSE`

- **Configuration tree** defined by YANG schemas
- Same **command syntax** in browser and CLI
- **Live updates** via SSE

[Configure and use](https://ze-software.net/release/master/guides/web-interface/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-web-interface)

- [Define access profiles](https://ze-software.net/release/master/guides/authorization/#defining-profiles) — Choose which commands a user may run.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.
- [Edit configuration](https://ze-software.net/release/master/guides/config-editor/) — Inspect a diff and commit the candidate.
- [Inside the web workbench](https://ze-software.net/release/master/features/web-interface/) — See how the web editor uses the shared configuration model.

### Looking Glass

Let operators or visitors inspect the routes seen by a router.

*operate / Complete · Experimental* -- `Routes` `Topology` `Birdwatcher`

- Peer and **route viewer**
- **Topology** graph
- SSE streaming for **live state**

[Configure and use](https://ze-software.net/release/master/guides/looking-glass/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-looking-glass)

- [Public looking glass](https://ze-software.net/release/master/guides/public-looking-glass/) — Choose what visitors can query.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.
- [Bind a listener](https://ze-software.net/release/master/guides/configuration-model/#named-listeners) — Choose the addresses and ports Ze listens on.
- [Looking glass capabilities](https://ze-software.net/release/master/features/looking-glass/) — Explore the route viewer, topology and API.

### Development Activity

Explore the project’s commit history and how the codebase has changed.

*observe / Complete · Experimental* -- `Heatmap` `Rebuilt each publish`

- Browse activity by day
- Compare additions across the past year
- See the composition of the Go code

[View project activity](https://ze-software.net/project/activity/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-development-activity)


### Tech-Support Bundle

Collect a diagnostic snapshot for a support request.

*observe / Complete · Experimental* -- `Offline` `JSON`

- Collect reports without invoking external tools
- Review each module’s JSON output
- Inspect the archive before sharing it

[Configure and use](https://ze-software.net/release/master/guides/production-diagnostics/#support-archive) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-tech-support-bundle)

- [Report a problem](https://ze-software.net/release/master/guides/production-diagnostics/#get-help) — Choose where to ask and what to remove before sharing.
- [Diagnose a symptom](https://ze-software.net/release/master/guides/production-diagnostics/#quick-reference) — Find the first check for a specific failure.
- [Inspect reports](https://ze-software.net/release/master/guides/operational-reports/) — Trace a warning or error back to its source.
- [Resource trends](https://ze-software.net/release/master/guides/command-reference/#show-host-trend) — Check how host resource use changed over time.

### Audit Trail

Trace a configuration change or failed login to a time and an actor.

*secure / Complete · Experimental* -- `Commits` `Auth`

- Review commits, discards and reloads
- Investigate failed authentication
- Filter by action, actor or time

[Configure and use](https://ze-software.net/release/master/guides/audit/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-local-audit-trail)

- [Configure login](https://ze-software.net/release/master/guides/authentication/) — Set up a local account or SSH key.
- [Define access profiles](https://ze-software.net/release/master/guides/authorization/#defining-profiles) — Choose which commands a user may run.
- [Review logs](https://ze-software.net/release/master/guides/logging/) — Choose a logging destination and level.

### PKI Store

Keep certificates and trust chains in one place for Ze services.

*secure / Complete · Experimental* -- `X.509` `TLS`

- Check chains and expiry dates
- Reuse certificates for IPsec and TLS
- Issue short-lived certificates for Ze components

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#pki-certificate-store) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-pki-certificate-store)

- [Inspect certificates](https://ze-software.net/release/master/guides/command-reference/#show-pki) — Check the contents of the PKI store.
- [Choose a TLS certificate](https://ze-software.net/release/master/guides/configuration-model/#tls-certificates-from-the-pki-store) — Refer to a certificate in the PKI store.
- [Build an IPsec tunnel](https://ze-software.net/release/master/guides/ipsec/) — Choose proposals and configure peers.

### Interface Management

Configure physical links, virtual interfaces and tunnels.

*services / Complete · Experimental* -- `Kernel` `DHCP`

- Combine Ethernet links with bonding or LACP
- Configure VLANs, bridges and tunnels
- Send IPv6 router advertisements

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) · [Interfaces evidence](https://ze-software.net/release/master/reference/feature-status/#feature-interfaces) · [IPv6 Router Advertisements evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ipv6-router-advertisements)

- [Aggregate links](https://ze-software.net/release/master/guides/configuration-model/#bond-interfaces-link-aggregation-and-lacp) — Combine member interfaces in a bond.
- [Advertise IPv6 prefixes](https://ze-software.net/release/master/guides/configuration-model/#ipv6-router-advertisements) — Set router advertisements on a LAN.
- [Assign leases](https://ze-software.net/release/master/guides/configuration-model/#dhcp-server) — Define address ranges for clients on a LAN.
- [Interface types](https://ze-software.net/release/master/features/interfaces/) — Review the available links and tunnel types.

### Policy Routing

Choose a next hop or routing table based on packet fields.

*services / Complete · Experimental* -- `nftables` `PBR`

- Match network and transport fields
- Set a routing table or next hop
- Clamp the TCP maximum segment size

[Configure and use](https://ze-software.net/release/master/guides/policy-routing/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-policy-routing)

- [Add a static route](https://ze-software.net/release/master/guides/static-routes/) — Set a destination and next hop.
- [Apply firewall rules](https://ze-software.net/release/master/guides/firewall/) — Match traffic and choose the action.
- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/) — Filter routes before they enter the system RIB.
- [Separate networks](https://ze-software.net/release/master/guides/network-instances/) — Give interfaces a routing table of their own (VRF).

### VPP Data Plane

Try VPP forwarding on a lab router with a separate data plane.

*services / Complete · Experimental* -- `DPDK` `GoVPP`

- Program routes through GoVPP
- Observe per-interface Prometheus metrics
- Use it in the first release, beside the Linux kernel data plane

[Configure and use](https://ze-software.net/release/master/guides/vpp/)
- [Shared maturity and evidence for Route Installation](https://ze-software.net/release/master/reference/feature-status/#feature-route-installation)
- [VPP Failure Lifecycle evidence](https://ze-software.net/release/master/reference/feature-status/#feature-vpp-failure-lifecycle)
- [VPP Firewall Backend evidence](https://ze-software.net/release/master/reference/feature-status/#feature-vpp-firewall-backend)
- [VPP Traffic Control Backend evidence](https://ze-software.net/release/master/reference/feature-status/#feature-vpp-traffic-control-backend)

- [Compare data planes](https://ze-software.net/release/master/guides/dataplane-features/) — See what the kernel and VPP backends support.
- [Control the FIB](https://ze-software.net/release/master/guides/configuration-model/#fib-programming) — Select protocols to withhold from forwarding.
- [Shape traffic](https://ze-software.net/release/master/guides/traffic-control/) — Configure queues and rate limits.
- [Apply firewall rules](https://ze-software.net/release/master/guides/firewall/) — Match traffic and choose the action.

### DDoS and Anomaly Detection

Identify unusual traffic and decide how to respond to an incident.

*secure / Complete · Experimental* -- `DDoS` `Anomaly` `FlowSpec`

- Detect volumetric attacks and changes in behaviour
- Review incident history and duration
- Configure local or upstream mitigation

[Configure and use](https://ze-software.net/release/master/guides/anomaly/)
- [Volumetric DDoS Detection and Mitigation evidence](https://ze-software.net/release/master/reference/feature-status/#feature-volumetric-ddos-detection-and-mitigation)
- [Behavioral Anomaly Detection evidence](https://ze-software.net/release/master/reference/feature-status/#feature-behavioral-anomaly-detection)
- [Autonomous Anomaly Response evidence](https://ze-software.net/release/master/reference/feature-status/#feature-autonomous-anomaly-response)
- [Traffic Feature Signals evidence](https://ze-software.net/release/master/reference/feature-status/#feature-traffic-feature-signals)

- [Mitigate an attack](https://ze-software.net/release/master/guides/ddos-mitigation/) — Choose a response to a traffic spike.
- [Inspect signals](https://ze-software.net/release/master/guides/command-reference/#show-traffic-feature) — Read observations used by anomaly detection.
- [Apply FlowSpec](https://ze-software.net/release/master/guides/flowspec-protected-router/) — Translate a received rule into a firewall action.
- [Reflect FlowSpec rules](https://ze-software.net/release/master/guides/flowspec-route-reflector/) — Distribute rules to iBGP routers.

### ISO and PXE Install

Provision a bare-metal router from installation media or the network.

*setup / Complete · Experimental* -- `PXE` `ISO`

- Prepare installation media
- Serve a PXE installation over the network
- Choose a local Linux service for an existing host

[Configure and use](https://ze-software.net/release/master/guides/ze-install/#appliance-iso-install) · [Shared maturity and evidence for Installation](https://ze-software.net/release/master/reference/feature-status/#feature-installation)

- [Network installation](https://ze-software.net/release/master/guides/ze-install/#remote-provisioning-pxe) — Provision a machine with PXE.
- [Install Ze](https://ze-software.net/release/master/guides/ze-install/) — Select a deployment method for the target host.
- [Boot an appliance](https://ze-software.net/release/master/guides/appliance/) — Prepare a disk image or installer.

### Kernel Tunables

Apply Linux kernel settings from the router configuration.

*setup / Complete · Experimental* -- `Sysctl` `Profiles`

- Select a named profile
- Override individual kernel settings
- Restore original values on stop

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#sysctl-configuration) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-kernel-tunable-management)

- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Connection tracking](https://ze-software.net/release/master/guides/configuration-model/#connection-tracking-conntrack) — Choose helpers and tune the connection table.
- [Check before startup](https://ze-software.net/release/master/guides/system-readiness/#offline-ze-doctor) — Run the offline checks with ze doctor.

### Fleet Management

Distribute each router’s configuration from a central hub.

*automate / Complete · Experimental* -- `Managed config` `TLS hub`

- Pin the hub certificate
- Cache the configuration during disconnections
- Fetch a new version when the hash changes

[Configure and use](https://ze-software.net/release/master/guides/fleet-config/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-fleet-management)

- [Choose a TLS certificate](https://ze-software.net/release/master/guides/configuration-model/#tls-certificates-from-the-pki-store) — Refer to a certificate in the PKI store.
- [Reload configuration](https://ze-software.net/release/master/guides/config-reload/) — Check which changes require a restart.
- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) — Find a component reporting a failure.
- [Watch a fleet in the browser](https://ze-software.net/release/master/guides/fleet-interface/) — See when a hub serves web pages for its devices.

### SSH AI Assistant

Use an AI assistant over SSH when the router has no internet access.

*automate / Complete · Experimental* -- `SSH` `ze cli`

- Keep model credentials on **your laptop**
- Run `request ai prompt` or `request ai chat`
- Review **staged edits** before you commit

[Configure and use](https://ze-software.net/release/master/guides/ssh-ai-assistant/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ssh-ai-assistant)

- [Laptop configuration](https://ze-software.net/release/master/guides/ssh-ai-assistant/#laptop-configuration) — Select a provider and model in ai.conf.
- [Assistant tools](https://ze-software.net/release/master/guides/ssh-ai-assistant/#compact-tool-set) — See which commands the assistant can run and which edits it can stage.
- [Data sent to the model](https://ze-software.net/release/master/guides/ssh-ai-assistant/#data-egress-and-confidentiality) — Review what leaves the router through your laptop.
- [Set up a coding agent](https://ze-software.net/release/master/guides/ai-agent/) — Install the Ze skill for a local coding agent.

### System Readiness

Find missing prerequisites before starting the router.

*operate / Complete · Experimental* -- `ze doctor` `ze show diagnostic`

- Run offline checks with `ze doctor`
- Inspect resource limits and kernel requirements
- Read remediation steps with `ze show diagnostic`

[Configure and use](https://ze-software.net/release/master/guides/system-readiness/) · [System Readiness (`ze doctor`) evidence](https://ze-software.net/release/master/reference/feature-status/#feature-system-readiness) · [Memory Lock evidence](https://ze-software.net/release/master/reference/feature-status/#feature-memory-lock)

- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) — Find a component reporting a failure.
- [Inspect reports](https://ze-software.net/release/master/guides/operational-reports/) — Trace a warning or error back to its source.
- [Plugin startup](https://ze-software.net/release/master/guides/plugins/#reporting-a-setup-outcome) — Distinguish success from soft and hard failures.

### Static Routes

Set explicit next hops for destinations on the router.

*routing / Complete · Experimental* -- `ECMP` `BFD` `PBR`

- Place routes in named tables
- Track a next hop with BFD
- Share traffic across equal-cost paths

[Configure and use](https://ze-software.net/release/master/guides/static-routes/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-static-routes)

- [Track reachability](https://ze-software.net/release/master/guides/bfd/) — Choose BFD timers and check the session.
- [Steer traffic](https://ze-software.net/release/master/guides/policy-routing/) — Select a routing table from packet fields.
- [Inspect the system RIB](https://ze-software.net/release/master/guides/cli/#system-rib-commands) — Check which path Ze selected.

### MRT Recording

Save routing updates and snapshots for offline investigation.

*routing / Complete · Experimental* -- `RFC 6396` `Analysis`

- Record messages, updates or RIB snapshots
- Rotate files with time-based names
- Filter and replay recordings

[Configure and use](https://ze-software.net/release/master/guides/mrt-analysis/#daemon-mrt-recording) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-mrt-dump)

- [Record BGP events](https://ze-software.net/release/master/guides/configuration-model/#protocol-event-capture) — Enable a capture for a single peer.
- [Narrow a trace](https://ze-software.net/release/master/guides/debugging-tools/#5-granular-debug-runtime) — Select a module and the events to record.
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.

### Router DNS Resolver

Choose how the router itself resolves names for Ze services.

*services / Complete · Experimental* -- `Cache` `Pipes`

- Choose configured or learned name servers
- Reuse cached replies across components
- Resolve names in command output

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#dns-name-servers) · [DNS Resolver evidence](https://ze-software.net/release/master/reference/feature-status/#feature-dns-resolver) · [Shared maturity and evidence for Resolution CLI and Pipes](https://ze-software.net/release/master/reference/feature-status/#feature-resolution-cli-and-pipes)

- [Inspect the DNS cache](https://ze-software.net/release/master/guides/command-reference/#show-dns-cache-list-record) — Look up a cached name and its expiry.
- [Provide LAN DNS](https://ze-software.net/release/master/guides/dns-resolver/) — Allow clients to query a local resolver.
- [Select a source address](https://ze-software.net/release/master/guides/configuration-model/#outbound-source-address) — Bind an outgoing connection to a local IP.
- [DNS resolution in Ze](https://ze-software.net/release/master/features/dns-resolver/) — See how Ze caches replies and selects name servers.

### gNMI

Read, change and follow the router configuration with a gNMI client.

*automate / Complete · Experimental* -- `gNMI` `YANG`

- Discover the supported models and read configuration by path
- Apply a set of changes together, under the caller's access profile
- Subscribe to configuration changes as they are committed

[Configure and use](https://ze-software.net/release/master/guides/gnmi/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-gnmi)

- [Limit login services](https://ze-software.net/release/master/guides/authentication/#login-service-authorization) — Select which services a user can access.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.
- [Collect metrics](https://ze-software.net/release/master/guides/monitoring/#prometheus-metrics) — Configure a Prometheus scrape.

### AI Agent Skills

Give a coding assistant the command reference for the installed Ze binary.

*automate / Complete · Experimental* -- `Self-describing` `Skills`

- [Discover commands](../features/introspection/) in the installed binary with `ze help ai`
- Read structured **diagnostics** and repair plans
- Install the **Ze skill** for Claude Code, Codex, OpenCode or Pi with `ze create agent skill`

[Configure and use](https://ze-software.net/release/master/guides/ai-agent/) · [AI-First Design evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ai-first-design) · [Self-Documenting System evidence](https://ze-software.net/release/master/reference/feature-status/#feature-self-documenting-system)

- [Connect an MCP client](https://ze-software.net/release/master/guides/mcp/overview/) — Make the first read-only request.
- [Command reference](https://ze-software.net/release/master/guides/command-reference/) — Find syntax, options and examples.
- [Open the CLI](https://ze-software.net/release/master/guides/cli/) — Connect to Ze and explore commands.
- [AI integration](https://ze-software.net/release/master/features/ai-first/) — Explore discovery and the available tools.

### ExaBGP Compatibility

Migrate an ExaBGP configuration and check which integrations still need work.

*automate / Complete · Experimental* -- `Migration` `Bridge`

- Convert a configuration with the migration tool
- Inspect the generated Ze settings
- Check existing scripts against the compatibility bridge

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#exabgp-migration) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-exabgp-compatibility)

- [Establish a session](https://ze-software.net/release/master/guides/bgp-peering/) — Set the peer addresses, AS numbers and families.
- [Configure plugins](https://ze-software.net/release/master/guides/plugins/) — Choose when a plugin starts and how it handles events.
- [Environment settings](https://ze-software.net/release/master/guides/environment-variables/) — Find the variable and its default.
- [Compatibility limits](https://ze-software.net/release/master/features/exabgp-compatibility/) — Review the ExaBGP features Ze can translate.

### Evidence Over Claims

Explore how Ze is tested against peers and under load.

*observe / Complete · Experimental* -- `Fuzz` `Interop` `Docker`

- Review unit, functional and fuzz testing
- Read the benchmark methodology
- Inspect interoperability work with FRR, BIRD, GoBGP and Teraplane

[Explore testing evidence](https://ze-software.net/release/master/features/interoperability-testing/) · [Interoperability Testing evidence](https://ze-software.net/release/master/reference/feature-status/#feature-interoperability-testing) · [Performance Benchmarking evidence](https://ze-software.net/release/master/reference/feature-status/#feature-performance-benchmarking)


### Prometheus Telemetry

Scrape router and operating system metrics into a monitoring service.

*observe / Complete · Experimental* -- `Netdata` `Prometheus`

- Collect Linux counters from /proc and /sys
- Use Netdata-compatible metric names and labels
- Track peer state and changes in the routing table

[Configure and use](https://ze-software.net/release/master/guides/monitoring/#prometheus-metrics) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-netdata-compatible-os-telemetry)

- [OS metrics](https://ze-software.net/release/master/guides/monitoring/#os-metrics-netdata-compatible) — Find the Netdata-compatible names and labels.
- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) — Find a component reporting a failure.
- [Account for traffic](https://ze-software.net/release/master/guides/traffic-usage/) — Track bytes on selected interfaces.

### Crash Capture

Review the state saved when Ze panics.

*observe / Complete · Experimental* -- `Panic` `Syslog`

- Record the panic stack trace
- Keep recent diagnostics with the crash
- Read saved reports with `show crashes`

[Configure and use](https://ze-software.net/release/master/guides/operations/#crash-capture) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-crash-capture)

- [List crashes](https://ze-software.net/release/master/guides/command-reference/#show-crashes) — Inspect saved crash reports.
- [Collect a support archive](https://ze-software.net/release/master/guides/production-diagnostics/#support-archive) — Gather diagnostics for a problem report.
- [Review logs](https://ze-software.net/release/master/guides/logging/) — Choose a logging destination and level.

### Production Diagnostics

Start with a symptom and isolate the cause on a running router.

*observe / Complete · Experimental* -- `CLI` `MCP`

- Inspect sockets and capture packets
- Probe a path with ping or traceroute
- Check tunnel MTU and fragmentation

[Configure and use](https://ze-software.net/release/master/guides/production-diagnostics/)
- [Core Diagnostics evidence](https://ze-software.net/release/master/reference/feature-status/#feature-core-diagnostics)
- [Packet Capture and Decode evidence](https://ze-software.net/release/master/reference/feature-status/#feature-packet-capture-and-decode)
- [Runtime Diagnostics evidence](https://ze-software.net/release/master/reference/feature-status/#feature-runtime-diagnostics)
- [Don't Fragment probes evidence](https://ze-software.net/release/master/reference/feature-status/#feature-dont-fragment-probes)
- [Path MTU diagnostic for IPsec tunnels evidence](https://ze-software.net/release/master/reference/feature-status/#feature-path-mtu-diagnostic-for-ipsec-tunnels)

- [Diagnose a symptom](https://ze-software.net/release/master/guides/production-diagnostics/#quick-reference) — Find the first check for a specific failure.
- [Check the tunnel MTU](https://ze-software.net/release/master/guides/ipsec/#path-mtu-of-a-tunnel) — Find the largest packet the path carries.
- [Report a problem](https://ze-software.net/release/master/guides/production-diagnostics/#get-help) — Choose where to ask and what to remove before sharing.
- [Collect a support archive](https://ze-software.net/release/master/guides/production-diagnostics/#support-archive) — Gather diagnostics for a problem report.

### Ze Appliance

Run Ze as the management interface on a dedicated appliance.

*setup / Complete · Experimental* -- `Appliance` `Server`

- Build a bootable appliance with the kernel and Ze
- Set the appliance hostname
- Keep state across restarts without a general-purpose shell

[Configure and use](https://ze-software.net/release/master/guides/appliance/)
- [Shared maturity and evidence for Installation](https://ze-software.net/release/master/reference/feature-status/#feature-installation)
- [Appliance Host Name evidence](https://ze-software.net/release/master/reference/feature-status/#feature-appliance-hostname)
- [Persistent storage evidence](https://ze-software.net/release/master/reference/feature-status/#feature-persistent-storage)

- [Persistent storage](https://ze-software.net/release/master/guides/appliance/#persistent-storage) — Find the files that survive a reboot.
- [Network installation](https://ze-software.net/release/master/guides/ze-install/#remote-provisioning-pxe) — Provision a machine with PXE.
- [Back up the store](https://ze-software.net/release/master/guides/operations/#offline-data-access) — Choose a configuration restore or a full recovery.

### Self-Update

Update a deployed Ze binary and check the router after the change.

*setup / Complete · Experimental* -- `Update` `Systemd`

- Use the built-in update command
- Check prerequisites before restarting
- Confirm component health after the update

[Configure and use](https://ze-software.net/release/master/guides/self-update/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-self-update)

- [Check before startup](https://ze-software.net/release/master/guides/system-readiness/#offline-ze-doctor) — Run the offline checks with ze doctor.
- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) — Find a component reporting a failure.
- [Plan a recovery](https://ze-software.net/release/master/guides/lifecycle/) — Follow the recovery order for the running system.

### Docker Support

Run Ze in a container while keeping state outside the image.

*setup / Complete · Experimental* -- `Daemon only` `Scratch` `Compose`

- Build an image around a static binary
- Persist the store across container recreation
- Use the supplied Compose configuration

[Configure and use](https://ze-software.net/release/master/guides/docker/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-docker-support)

- [Build Ze](https://ze-software.net/release/master/guides/ubuntu-build-install/#2-build-ze) — Choose which subsystems the binary includes.
- [Back up the store](https://ze-software.net/release/master/guides/operations/#offline-data-access) — Choose a configuration restore or a full recovery.
- [Try a local session](https://ze-software.net/release/master/guides/quickstart/) — Run two BGP peers and verify a route.

### Choose Features at Build Time

Choose which router subsystems to include when building Ze.

*setup / Complete · Experimental* -- `Default on`

- Exclude whole subsystems, including BGP
- Reduce the code in the binary
- Reject configuration for unavailable features

[Configure and use](https://ze-software.net/release/master/guides/ubuntu-build-install/#2-build-ze) · [Shared maturity and evidence for Installation](https://ze-software.net/release/master/reference/feature-status/#feature-installation)

- [Install Ze](https://ze-software.net/release/master/guides/ze-install/) — Select a deployment method for the target host.
- [Run in Docker](https://ze-software.net/release/master/guides/docker/) — Build an image and persist the live store.
- [Check before startup](https://ze-software.net/release/master/guides/system-readiness/#offline-ze-doctor) — Run the offline checks with ze doctor.
- [Change the build](https://ze-software.net/release/master/guides/ubuntu-build-install/#8-add-features) — Review how to add features to a build.

### Service Access Lists

Restrict which clients can connect to router services.

*secure / Complete · Experimental* -- `allow-from` `deny-from`

- Match source addresses and prefixes
- Reuse named address groups
- Apply rules to individual services

[Configure and use](https://ze-software.net/release/master/guides/source-access-lists/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-service-source-access-lists)

- [Group addresses](https://ze-software.net/release/master/guides/configuration-model/#address-groups) — Reuse named sets of addresses in policy.
- [Bind a listener](https://ze-software.net/release/master/guides/configuration-model/#named-listeners) — Choose the addresses and ports Ze listens on.
- [Check listener exposure](https://ze-software.net/release/master/guides/authentication/#remote-management-listener-guard) — Find out why Ze refused to start a listener.

### Operator Authentication

Manage local accounts and control which services each user can access.

*secure / Complete · Experimental* -- `SSH keys` `credentials`

- Set passwords or public keys
- Review warnings about weak passwords
- Apply credential changes on reload

[Configure and use](https://ze-software.net/release/master/guides/authentication/)
- [Shared maturity and evidence for Login-Service Authorization](https://ze-software.net/release/master/reference/feature-status/#feature-login-service-authorization)
- [Live Credential Revocation evidence](https://ze-software.net/release/master/reference/feature-status/#feature-live-credential-revocation)
- [Password Weakness Warning evidence](https://ze-software.net/release/master/reference/feature-status/#feature-password-weakness-warning)

- [Set up SSH keys](https://ze-software.net/release/master/guides/authentication/#ssh-public-key-authentication) — Add a key and connect with it.
- [Define access profiles](https://ze-software.net/release/master/guides/authorization/#defining-profiles) — Choose which commands a user may run.
- [Review audit records](https://ze-software.net/release/master/guides/audit/) — Find login failures and configuration changes.

### Control Plane Policing

Limit new connections to the router’s BGP ports.

*secure / Complete · Experimental* -- `CoPP` `nftables`

- Match the configured BGP ports
- Identify trusted sources
- Preserve established connections

[Configure and use](https://ze-software.net/release/master/guides/firewall/#control-plane-protection-copp) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-control-plane-policing)

- [Group addresses](https://ze-software.net/release/master/guides/configuration-model/#address-groups) — Reuse named sets of addresses in policy.
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.
- [Apply firewall rules](https://ze-software.net/release/master/guides/firewall/) — Match traffic and choose the action.

### BGP ADD-PATH

Exchange multiple paths for a prefix with a capable peer.

*routing / Complete · Experimental* -- `ADD-PATH` `paths-limit`

- Negotiate ADD-PATH by address family
- Use locally assigned identifiers on export
- Respect the receiver’s negotiated path limit

[Configure and use](https://ze-software.net/release/master/guides/add-path/) · [Path Identifier regeneration (RFC 7911) evidence](https://ze-software.net/release/master/reference/feature-status/#feature-path-identifier-regeneration) · [PATHS-LIMIT (draft-abraitis-idr-addpath-paths-limit-04) evidence](https://ze-software.net/release/master/reference/feature-status/#feature-paths-limit)

- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.
- [Limit received prefixes](https://ze-software.net/release/master/guides/bgp-peering/#prefix-limits-are-per-family) — Set the counting mode for each address family.
- [Keep routes during a restart](https://ze-software.net/release/master/guides/bgp-resilience/) — Review restart and refresh behaviour.

### Route Policy

Choose which learned routes enter the system routing table.

*routing / Complete · Experimental* -- `RIB` `import`

- Apply rules at the source
- Use central import policy across protocols
- Inspect accepted routes

[Configure and use](https://ze-software.net/release/master/guides/route-policy/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-route-policy)

- [Redistribute routes](https://ze-software.net/release/master/guides/redistribution/) — Choose which sources feed another protocol.
- [Inspect the system RIB](https://ze-software.net/release/master/guides/cli/#system-rib-commands) — Check which path Ze selected.
- [Control the FIB](https://ze-software.net/release/master/guides/configuration-model/#fib-programming) — Select protocols to withhold from forwarding.

### Route Redistribution

Share selected connected and kernel routes with routing protocols.

*routing / Complete · Experimental* -- `connected` `kernel`

- Import directly connected prefixes
- Select kernel routes for redistribution
- Control what peers receive

[Configure and use](https://ze-software.net/release/master/guides/redistribution/) · [Connected Routes evidence](https://ze-software.net/release/master/reference/feature-status/#feature-connected-routes) · [Kernel Routes evidence](https://ze-software.net/release/master/reference/feature-status/#feature-kernel-routes)

- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/) — Filter routes before they enter the system RIB.
- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Check policy results](https://ze-software.net/release/master/guides/bgp-policy/#verify-policy) — Inspect accepted and advertised routes.

### Route Installation

Control which selected routes reach the forwarding table.

*routing / Complete · Experimental* -- `FIB` `RIB`

- Install selected routes in the kernel
- Withhold routes by protocol
- Use a dummy backend for a control-plane-only router

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#fib-programming)
- [Shared maturity and evidence for Route Installation](https://ze-software.net/release/master/reference/feature-status/#feature-route-installation)
- [Per-protocol FIB withholding evidence](https://ze-software.net/release/master/reference/feature-status/#feature-per-protocol-fib-withholding)
- [FIB Dummy Backend evidence](https://ze-software.net/release/master/reference/feature-status/#feature-fib-dummy)

- [Inspect the system RIB](https://ze-software.net/release/master/guides/cli/#system-rib-commands) — Check which path Ze selected.
- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/) — Filter routes before they enter the system RIB.
- [Add a static route](https://ze-software.net/release/master/guides/static-routes/) — Set a destination and next hop.

### Traffic Control

Apply shaping and queue settings to network traffic.

*services / Complete · Experimental* -- `QoS` `shaping`

- Define traffic controls in configuration
- Apply settings at startup
- Reconcile changes on reload

[Configure and use](https://ze-software.net/release/master/guides/traffic-control/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-traffic-control-lifecycle)

- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Account for traffic](https://ze-software.net/release/master/guides/traffic-usage/) — Track bytes on selected interfaces.
- [Inspect traffic](https://ze-software.net/release/master/guides/command-reference/#show-traffic-stat) — Read current traffic counters.

### Traffic Usage

Measure how much traffic crosses selected interfaces.

*observe / Complete · Experimental* -- `eBPF` `TCX`

- Count bytes by port and protocol
- Opt in to per-address accounting
- Expose totals through Prometheus

[Configure and use](https://ze-software.net/release/master/guides/traffic-usage/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-traffic-usage)

- [Read usage totals](https://ze-software.net/release/master/guides/traffic-usage/#operational-command) — Inspect the counters on a monitored link.
- [Collect metrics](https://ze-software.net/release/master/guides/monitoring/#prometheus-metrics) — Configure a Prometheus scrape.
- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.

### Traffic Monitor

Inspect current traffic patterns from the command line.

*observe / Complete · Experimental* -- `traffic stat` `monitor`

- Read aggregate statistics
- Watch changing counters
- See interface rates even when no collector supplies flow detail

[Configure and use](https://ze-software.net/release/master/guides/command-reference/#show-traffic-stat) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-traffic-monitor)

- [Watch traffic](https://ze-software.net/release/master/guides/command-reference/#monitor-traffic-stat) — Monitor traffic statistics interactively.
- [Inspect signals](https://ze-software.net/release/master/guides/command-reference/#show-traffic-feature) — Read observations used by anomaly detection.
- [Export flows](https://ze-software.net/release/master/guides/flow-export/) — Choose a collector and an export format.

### Network Labs

Build a repeatable Ze topology with netlab and containerlab.

*setup / Complete · Experimental* -- `netlab` `containerlab`

- Prepare the Ze image
- Run the reference topology
- Check connectivity and remove the lab

[Configure and use](https://ze-software.net/release/master/guides/netlab/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-netlab-device)

- [Run in Docker](https://ze-software.net/release/master/guides/docker/) — Build an image and persist the live store.
- [Try a local session](https://ze-software.net/release/master/guides/quickstart/) — Run two BGP peers and verify a route.
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.

### Configuration Archives

Keep a history of committed configurations outside the live store.

*operate / Complete · Experimental* -- `history` `retention`

- Save a copy after a commit
- Choose local or remote storage
- Set a retention limit for local archives

[Configure and use](https://ze-software.net/release/master/guides/config-archive/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-archive-pruning)

- [Roll back a change](https://ze-software.net/release/master/guides/config-editor/#rollback) — Return to a previous configuration.
- [Back up the store](https://ze-software.net/release/master/guides/operations/#offline-data-access) — Choose a configuration restore or a full recovery.
- [Plan a recovery](https://ze-software.net/release/master/guides/lifecycle/) — Follow the recovery order for the running system.

### Backup and Restore

Recover a configuration or an entire store from a backup.

*operate / Complete · Experimental* -- `ze data` `restore`

- Copy keys under the store lock
- Restore a configuration by name
- Replace the full store offline

[Configure and use](https://ze-software.net/release/master/guides/operations/#offline-data-access) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-backup-and-restore)

- [Archive changes](https://ze-software.net/release/master/guides/config-archive/) — Keep a copy of each committed configuration.
- [Plan a recovery](https://ze-software.net/release/master/guides/lifecycle/) — Follow the recovery order for the running system.
- [Persistent storage](https://ze-software.net/release/master/guides/appliance/#persistent-storage) — Find the files that survive a reboot.

### Inactive Configuration

Keep settings in the file while excluding them from the active configuration.

*operate / Complete · Experimental* -- `deactivate` `activate`

- Deactivate a setting or subtree
- Inspect the resulting configuration
- Reactivate saved settings

[Configure and use](https://ze-software.net/release/master/guides/config-deactivate/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-deactivate-activate)

- [Edit configuration](https://ze-software.net/release/master/guides/config-editor/) — Inspect a diff and commit the candidate.
- [Reload configuration](https://ze-software.net/release/master/guides/config-reload/) — Check which changes require a restart.
- [Roll back a change](https://ze-software.net/release/master/guides/config-editor/#rollback) — Return to a previous configuration.

### Environment Variables

Change selected runtime defaults for a Ze process.

*setup / Complete · Experimental* -- `environment` `overrides`

- Identify the setting and default
- Adjust startup or CLI behaviour
- Review compatibility settings

[Configure and use](https://ze-software.net/release/master/guides/environment-variables/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-environment-variables)

- [Configuration model](https://ze-software.net/release/master/guides/configuration-model/) — Find the settings for a subsystem.
- [Open the CLI](https://ze-software.net/release/master/guides/cli/) — Connect to Ze and explore commands.
- [Check before startup](https://ze-software.net/release/master/guides/system-readiness/#offline-ze-doctor) — Run the offline checks with ze doctor.

### Debug Tracing

Trace a specific module while investigating a live problem.

*observe / Complete · Experimental* -- `debug` `trace`

- Select flags and direction
- Limit the trace to a scope
- Review and clear active settings

[Configure and use](https://ze-software.net/release/master/guides/debugging-tools/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-granular-debug)

- [Diagnose a symptom](https://ze-software.net/release/master/guides/production-diagnostics/#quick-reference) — Find the first check for a specific failure.
- [Review logs](https://ze-software.net/release/master/guides/logging/) — Choose a logging destination and level.
- [Collect a support archive](https://ze-software.net/release/master/guides/production-diagnostics/#support-archive) — Gather diagnostics for a problem report.

### BGP Event Capture

Save inbound events from a BGP session for later replay.

*observe / Complete · Experimental* -- `JSONL` `replay`

- Enable capture for one peer
- Record events as JSON lines
- Replay the capture in the test harness

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#protocol-event-capture) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-protocol-event-capture-and-replay)

- [Narrow a trace](https://ze-software.net/release/master/guides/debugging-tools/#5-granular-debug-runtime) — Select a module and the events to record.
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.

### AS Number Lookup

Find which regional registry holds an autonomous system number.

*operate / Complete · Experimental* -- `ASN` `RIR` `whois`

- Look up an ASN from the CLI
- Read the registry’s whois host
- Run the same lookup with ze resolve rir

[Configure and use](https://ze-software.net/release/master/guides/command-reference/#show-resolve-rir) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-asn-to-regional-internet-registry)

- [Registry data](https://ze-software.net/release/master/guides/configuration-model/#rir-delegation-sources) — Choose the delegation sources used for lookups.
- [Filter command output](https://ze-software.net/release/master/guides/cli/#pipe-syntax) — Select fields and narrow a result.

### Reverse Path Lookup

Find the path the router would use to reach a source address.

*routing / Complete · Experimental* -- `RPF` `Loc-RIB`

- Select the address family
- Look up a source by longest prefix match
- Inspect the selected path with show rib rpf

[Configure and use](https://ze-software.net/release/master/guides/cli/#system-rib-commands) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-rpf-lookup)

- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/) — Filter routes before they enter the system RIB.
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.

### Containers on the Router

Run standard OCI container images under Ze, without Docker.

*services / Complete · Experimental* -- `OCI` `cgroup v2`

- Limit memory, CPU, processes and storage
- Attach networks and volumes, and publish ports
- Read logs, check health and open a shell

[Configure and use](https://ze-software.net/release/master/guides/containers/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-containers)

- [Open a container shell](https://ze-software.net/release/master/guides/container-shell/) — Run a command or a session inside a running container.
- [Apply firewall rules](https://ze-software.net/release/master/guides/firewall/) — Match traffic and choose the action.
- [Check before startup](https://ze-software.net/release/master/guides/system-readiness/#offline-ze-doctor) — Run the offline checks with ze doctor.

### Configuration Rescue

Start from the last good configuration when Ze refuses the current one.

*operate / Complete · Experimental* -- `ze start` `recovery`

- Keep the refused text unchanged
- Report the refused setting and how to correct it
- Refuse new commits until the configuration is corrected

[Configure and use](https://ze-software.net/release/master/guides/operations/#daemon-wont-start) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-config-rescue)

- [Roll back a change](https://ze-software.net/release/master/guides/config-editor/#rollback) — Return to a previous configuration.
- [Reload configuration](https://ze-software.net/release/master/guides/config-reload/) — Check which changes require a restart.
- [Plan a recovery](https://ze-software.net/release/master/guides/lifecycle/) — Follow the recovery order for the running system.

## Implemented with known gaps.

These features have working code and can be evaluated today, with specific named scope gaps or unfinished parts.

> Each entry on the [feature status page](../reference/feature-status/) lists the exact scope gaps that remain. Configuration may change before a feature reaches [Supported](../reference/feature-status/#term-supported).

### IPsec VPN

Connect sites or remote clients with encrypted tunnels.

*secure / Partial · Experimental* -- `IKEv2` `X.509` `EAP`

- Configure IKEv2 proposals and rekeying
- Traverse NAT and use XFRM interfaces
- Authenticate remote clients with EAP

[Configure and use](https://ze-software.net/release/master/guides/ipsec/)
- [IKEv2 Engine evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ikev2-engine)
- [IPsec NAT Traversal evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-nat-traversal)
- [XFRM Interfaces evidence](https://ze-software.net/release/master/reference/feature-status/#feature-xfrm-interfaces)
- [IPsec EAP Authentication evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-eap-authentication)
- [IPsec CLI and Diagnostics evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-cli-and-diagnostics)
- [IPsec Data Model evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-data-model)
- [IPsec MOBIKE evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ipsec-mobike)

- [Check the tunnel MTU](https://ze-software.net/release/master/guides/ipsec/#path-mtu-of-a-tunnel) — Find the largest packet the path carries.
- [Check IPsec forwarding](https://ze-software.net/release/master/guides/command-reference/#show-vpn-ipsec-dataplane) — Inspect the installed data plane state.
- [Inspect certificates](https://ze-software.net/release/master/guides/command-reference/#show-pki) — Check the contents of the PKI store.
- [MOBIKE](https://ze-software.net/release/master/guides/ipsec/#mobike-endpoint-movement) — Handle a change of address on a tunnel endpoint.

### L2TPv2 BNG

Terminate or concentrate PPP subscriber sessions over L2TPv2.

*services / Partial · Experimental* -- `PPP` `RADIUS` `CQM`

- Configure the LNS or LAC role
- Authenticate subscribers and account for sessions with RADIUS
- Monitor connection quality and apply shaping

[Configure and use](https://ze-software.net/release/master/guides/l2tp/) · [L2TPv2 BNG evidence](https://ze-software.net/release/master/reference/feature-status/#feature-l2tpv2-bng) · [Shared maturity and evidence for Subscriber Session Model](https://ze-software.net/release/master/reference/feature-status/#feature-subscriber-session-model)

- [PPPoE access](https://ze-software.net/release/master/guides/pppoe/) — Set up an access concentrator.
- [Shape traffic](https://ze-software.net/release/master/guides/traffic-control/) — Configure queues and rate limits.
- [Inspect traffic](https://ze-software.net/release/master/guides/command-reference/#show-traffic-stat) — Read current traffic counters.

### PPPoE Access

Provide broadband access to subscribers on an Ethernet segment.

*services / Partial · Experimental* -- `RFC 2516` `PPP`

- Handle PPPoE discovery and PPP authentication
- Use the shared PPP driver with L2TP
- Forward on the Linux kernel, or on VPP (experimental)

[Configure and use](https://ze-software.net/release/master/guides/pppoe/) · [PPPoE Access evidence](https://ze-software.net/release/master/reference/feature-status/#feature-pppoe-access) · [Shared maturity and evidence for Subscriber Session Model](https://ze-software.net/release/master/reference/feature-status/#feature-subscriber-session-model)

- [L2TP access](https://ze-software.net/release/master/guides/l2tp/) — Configure a tunnel and its PPP sessions.
- [Shape traffic](https://ze-software.net/release/master/guides/traffic-control/) — Configure queues and rate limits.
- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.

### Firewall

Filter packets and translate addresses on the router.

*secure / Partial · Experimental* -- `nftables` `NAT`

- Match traffic and choose an action
- Translate sources or destinations and masquerade
- Use DNS-backed address groups and FlowSpec rules

[Configure and use](https://ze-software.net/release/master/guides/firewall/)
- [Firewall evidence](https://ze-software.net/release/master/reference/feature-status/#feature-firewall)
- [FlowSpec-to-Firewall Bridge evidence](https://ze-software.net/release/master/reference/feature-status/#feature-flowspec-to-firewall-bridge)
- [Connection Tracking Management evidence](https://ze-software.net/release/master/reference/feature-status/#feature-connection-tracking-management)
- [Shared maturity and evidence for Policy Address Groups](https://ze-software.net/release/master/reference/feature-status/#feature-policy-address-group)

- [Apply FlowSpec](https://ze-software.net/release/master/guides/flowspec-protected-router/) — Translate a received rule into a firewall action.
- [Group addresses](https://ze-software.net/release/master/guides/configuration-model/#address-groups) — Reuse named sets of addresses in policy.
- [Connection tracking](https://ze-software.net/release/master/guides/configuration-model/#connection-tracking-conntrack) — Choose helpers and tune the connection table.
- [Protect the control plane](https://ze-software.net/release/master/guides/firewall/#control-plane-protection-copp) — Rate-limit new connections to BGP ports.

### MPLS / LDP / RSVP-TE

Forward labelled traffic and signal paths through an MPLS network.

*routing / Partial · Experimental* -- `Labels` `Signaling`

- Push, swap and pop labels in the kernel
- Establish LDP sessions
- Reserve bandwidth along an explicit path with RSVP-TE

[Configure and use](https://ze-software.net/release/master/guides/mpls/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-mpls-ldp-rsvp-te)

- [Signal an explicit path](https://ze-software.net/release/master/guides/rsvp-te/) — Set up an RSVP-TE tunnel.
- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Inspect the system RIB](https://ze-software.net/release/master/guides/cli/#system-rib-commands) — Check which path Ze selected.

### OSPFv2 / OSPFv3

Exchange link-state routes with IPv4 and IPv6 neighbours.

*routing / Partial · Experimental* -- `RFC 2328` `RFC 5340` `ECMP`

- Select address families and areas
- Set interface costs from link speed
- Use BFD and graceful restart

[Configure and use](https://ze-software.net/release/master/guides/ospf/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ospf)

- [Redistribute routes](https://ze-software.net/release/master/guides/redistribution/) — Choose which sources feed another protocol.
- [Track reachability](https://ze-software.net/release/master/guides/bfd/) — Choose BFD timers and check the session.
- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/) — Filter routes before they enter the system RIB.

### IS-IS

Build a dual-stack routing domain with IS-IS adjacencies.

*routing / Partial · Experimental* -- `ISO 10589` `Dual-stack`

- Run Level 1 and Level 2 adjacencies
- Authenticate with key chains
- Redistribute routes between IS-IS and BGP

[Configure and use](https://ze-software.net/release/master/guides/isis/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-is-is)

- [Redistribute routes](https://ze-software.net/release/master/guides/redistribution/) — Choose which sources feed another protocol.
- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/) — Filter routes before they enter the system RIB.

### VRRP

Keep a default gateway available when a router or link fails.

*routing / Partial · Experimental* -- `RFC 9568` `RFC 3768` `Virtual MAC`

- Share IPv4 and IPv6 gateway addresses
- Use a virtual MAC for each group
- Track interfaces that affect failover

[Configure and use](https://ze-software.net/release/master/guides/vrrp/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-vrrp)

- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Advertise IPv6 prefixes](https://ze-software.net/release/master/guides/configuration-model/#ipv6-router-advertisements) — Set router advertisements on a LAN.
- [Track reachability](https://ze-software.net/release/master/guides/bfd/) — Choose BFD timers and check the session.

### Flow Export

Send sampled packets or connection records to a collector.

*observe / Partial · Experimental* -- `sFlow` `NetFlow` `IPFIX`

- Export sFlow v5, NetFlow v9 or IPFIX
- Choose packet sampling or connection tracking
- Include BGP next-hop information

[Configure and use](https://ze-software.net/release/master/guides/flow-export/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-flow-export)

- [Select a source address](https://ze-software.net/release/master/guides/configuration-model/#outbound-source-address) — Bind an outgoing connection to a local IP.
- [Connection tracking](https://ze-software.net/release/master/guides/configuration-model/#connection-tracking-conntrack) — Choose helpers and tune the connection table.
- [Account for traffic](https://ze-software.net/release/master/guides/traffic-usage/) — Track bytes on selected interfaces.

### AS112 Anycast DNS

Answer queries for special-use reverse DNS zones at an anycast node.

*services / Partial · Experimental* -- `AS112` `Anycast`

- Serve the AS112 zones
- Add anycast addresses to the loopback interface
- Tie BGP announcements to DNS health checks

[Configure and use](https://ze-software.net/release/master/guides/as112/) · [AS112 Anycast DNS evidence](https://ze-software.net/release/master/reference/feature-status/#feature-as112-anycast-dns) · [Shared maturity and evidence for Authoritative DNS Answer Policy](https://ze-software.net/release/master/reference/feature-status/#feature-authoritative-dns-answer-policy)

- [Establish a session](https://ze-software.net/release/master/guides/bgp-peering/) — Set the peer addresses, AS numbers and families.
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.
- [Announce healthy services](https://ze-software.net/release/master/guides/bgp-healthcheck/) — Withdraw a route when a service check fails.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.

### Segment Routing over IPv6

Exchange SRv6 service information across a BGP session.

*routing / Partial · Experimental* -- `SAFI 73` `SRv6`

- Choose which external peers can send Prefix-SIDs
- Set outbound propagation separately
- Advertise an SR Policy with an SRv6 binding SID

[Configure and use](https://ze-software.net/release/master/guides/bgp-peering/#exchange-srv6-routes) · [Shared maturity and evidence for BGP Protocol](https://ze-software.net/release/master/reference/feature-status/#feature-bgp-protocol)

- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.
- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/) — Control which routes a peer sends and accepts.
- [Control the FIB](https://ze-software.net/release/master/guides/configuration-model/#fib-programming) — Select protocols to withhold from forwarding.
- [SRv6 capabilities](https://ze-software.net/release/master/features/srv6/) — Check which attributes Ze accepts and forwards.

### SSH CLI

Connect to the router and manage it through Ze’s interactive shell.

*operate / Partial · Experimental* -- `Built-in SSH` `RBAC`

- Use Ze accounts without a host shell
- Complete commands for the active backend
- Record a session transcript when needed

[Configure and use](https://ze-software.net/release/master/guides/cli/)
- [Shared maturity and evidence for CLI Commands](https://ze-software.net/release/master/reference/feature-status/#feature-cli-commands)
- [Backend-Aware CLI Completion evidence](https://ze-software.net/release/master/reference/feature-status/#feature-backend-aware-cli-completion)
- [CLI Session Transcript evidence](https://ze-software.net/release/master/reference/feature-status/#feature-cli-session-transcript)
- [Interactive Launcher evidence](https://ze-software.net/release/master/reference/feature-status/#feature-interactive-launcher)

- [Set up SSH keys](https://ze-software.net/release/master/guides/authentication/#ssh-public-key-authentication) — Add a key and connect with it.
- [Operator access](https://ze-software.net/release/master/guides/operator-access-rbac/) — Limit the commands available over SSH.
- [Edit configuration](https://ze-software.net/release/master/guides/config-editor/) — Inspect a diff and commit the candidate.
- [CLI commands](https://ze-software.net/release/master/features/cli-commands/) — See the available command modes and editing features.
- [Record a CLI session](https://ze-software.net/release/master/guides/configuration-model/#environment-block) — Choose where to enable transcript recording.
- [Interactive launcher](https://ze-software.net/release/master/guides/command-reference/#ze) — Explore commands from a terminal.

### YANG Configuration

Use one configuration model across the CLI, files and management APIs.

*operate / Partial · Experimental* -- `YANG` `ExaBGP`

- Check configuration against the schema
- Detect settings unavailable on the selected backend
- Inspect dependencies with `ze config graph`

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/)
- [Configuration evidence](https://ze-software.net/release/master/reference/feature-status/#feature-configuration)
- [Commit-Time Backend Capability Check evidence](https://ze-software.net/release/master/reference/feature-status/#feature-commit-time-backend-capability-check)
- [Config Dependency Graph evidence](https://ze-software.net/release/master/reference/feature-status/#feature-config-dependency-graph)

- [Edit configuration](https://ze-software.net/release/master/guides/config-editor/) — Inspect a diff and commit the candidate.
- [Reload configuration](https://ze-software.net/release/master/guides/config-reload/) — Check which changes require a restart.
- [Confirm a commit](https://ze-software.net/release/master/guides/config-editor/#commit-confirmed) — Set a deadline for confirming remote changes.
- [Configuration commands](https://ze-software.net/release/master/guides/command-reference/#ze-config) — Explore the available configuration tools.
- [Migrate from VyOS](https://ze-software.net/release/master/guides/migrating-from-vyos/) — Convert a home router configuration.

### Native BGP Engine

Exchange routes with neighbours and inspect what each session learned.

*routing / Partial · Experimental* -- `BGP` `IPv4/IPv6` `FlowSpec`

- Choose neighbours and address families
- Negotiate capabilities with each peer
- Limit prefixes by announcements or installed routes

[Configure and use](https://ze-software.net/release/master/guides/bgp-peering/)
- [Shared maturity and evidence for BGP Protocol](https://ze-software.net/release/master/reference/feature-status/#feature-bgp-protocol)
- [AIGP (RFC 7311) evidence](https://ze-software.net/release/master/reference/feature-status/#feature-aigp)
- [Prefix-limit counting mode evidence](https://ze-software.net/release/master/reference/feature-status/#feature-prefix-limit-counting-mode)

- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.
- [BGP session down](https://ze-software.net/release/master/guides/production-diagnostics/#1-bgp-session-wont-establish) — Check reachability and the peer settings.
- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/) — Control which routes a peer sends and accepts.
- [Limit received prefixes](https://ze-software.net/release/master/guides/bgp-peering/#prefix-limits-are-per-family) — Set the counting mode for each address family.
- [Exchange AIGP metrics](https://ze-software.net/release/master/guides/bgp-peering/#exchange-accumulated-igp-metrics) — Enable accumulated costs on an internal link between ASes.
- [Configure graceful restart](https://ze-software.net/release/master/guides/graceful-restart/) — Keep forwarding while a BGP session restarts.
- [How BGP works in Ze](https://ze-software.net/release/master/features/bgp-protocol/) — Follow an update through the BGP engine.

### BFD

Detect a broken forwarding path before routing timers expire.

*routing / Partial · Experimental* -- `RFC 5880` `SHA1/MD5 auth`

- Monitor **single-hop** and **multi-hop** paths with jittered timers
- Use GTSM and echo on single-hop links
- When peers negotiate **strict mode**, wait for BFD before establishing BGP

[Configure and use](https://ze-software.net/release/master/guides/bfd/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-bfd-liveness-detection)

- [BGP peer configuration](https://ze-software.net/release/master/guides/bfd/#enabling-bfd-on-a-bgp-peer) — Attach a BFD profile to a neighbor.
- [Choose timers](https://ze-software.net/release/master/guides/bfd/#picking-timers) — Compare example intervals for LAN, metro and WAN links.
- [Inspect sessions](https://ze-software.net/release/master/guides/bfd/#observing-state) — Use show bfd to check peers, timers and state transitions.
- [Diagnose send failures](https://ze-software.net/release/master/guides/bfd/#refused-sends) — Trace warnings to a peer, packet type and cause.

### Plugin System

Extend the router with plugins that provide commands, configuration and events.

*automate / Partial · Experimental* -- `ExaBGP` `RPKI` `Policy`

- Combine independent plugins
- Expose plugin settings in the CLI and browser
- Inspect startup outcomes and failure reasons

[Configure and use](https://ze-software.net/release/master/guides/plugins/) · [Plugins evidence](https://ze-software.net/release/master/reference/feature-status/#feature-plugins) · [Plugin Setup Results evidence](https://ze-software.net/release/master/reference/feature-status/#feature-plugin-setup-results)

- [Plugin startup](https://ze-software.net/release/master/guides/plugins/#reporting-a-setup-outcome) — Distinguish success from soft and hard failures.
- [Command views](https://ze-software.net/release/master/guides/cli/#pipe-aliases-and-command-views) — Find the views and aliases a command offers.
- [Narrow a trace](https://ze-software.net/release/master/guides/debugging-tools/#5-granular-debug-runtime) — Select a module and the events to record.

### Management APIs

Automate configuration and operational queries from an external client.

*automate / Partial · Experimental* -- `REST` `gRPC`

- Send requests through REST or gRPC
- Stream events over SSE or gRPC
- Read structured command results

[Configure and use](https://ze-software.net/release/master/guides/api/) · [REST/gRPC API evidence](https://ze-software.net/release/master/reference/feature-status/#feature-rest-grpc-api) · [API Commands evidence](https://ze-software.net/release/master/reference/feature-status/#feature-api-commands)

- [Inject routes](https://ze-software.net/release/master/guides/route-injection/) — Send UPDATE commands to a running router.
- [Subscribe with gNMI](https://ze-software.net/release/master/guides/gnmi/) — Request a stream of changes to a modelled path.
- [Bind a listener](https://ze-software.net/release/master/guides/configuration-model/#named-listeners) — Choose the addresses and ports Ze listens on.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.

### MCP Integration

Connect an AI client to Ze to inspect routes and run commands.

*automate / Partial · Experimental* -- `Streamable HTTP` `OAuth 2.1`

- Discover **tools** from live CLI and plugin commands
- Request missing input and track **background tasks**
- Show embedded panels in **MCP Apps** clients

[Configure and use](https://ze-software.net/release/master/guides/mcp/overview/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-mcp-integration)

- [Remote access](https://ze-software.net/release/master/guides/mcp/remote-access/) — Set up TLS or an SSH tunnel for a remote client.
- [Discover commands](https://ze-software.net/release/master/guides/mcp/overview/#tools) — List tools generated from the live command registry.
- [Background tasks](https://ze-software.net/release/master/guides/mcp/tasks/) — Track a long-running tool call and retrieve its result.
- [Request missing input](https://ze-software.net/release/master/guides/mcp/elicitation/) — Handle a form request and retry the tool call.
- [How MCP works in Ze](https://ze-software.net/release/master/features/mcp-integration/) — Explore tool discovery, client compatibility and embedded panels.

### Health Registry

Check which components are healthy on a running router.

*observe / Partial · Experimental* -- `HTTP` `503`

- Query the HTTP health endpoint
- Inspect each registered check
- Investigate failures in routing and access services

[Configure and use](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-health-registry)

- [Check before startup](https://ze-software.net/release/master/guides/system-readiness/#offline-ze-doctor) — Run the offline checks with ze doctor.
- [Inspect reports](https://ze-software.net/release/master/guides/operational-reports/) — Trace a warning or error back to its source.
- [Collect metrics](https://ze-software.net/release/master/guides/monitoring/#prometheus-metrics) — Configure a Prometheus scrape.

### Host Inventory

Inspect hardware, storage and recent resource use from the CLI.

*observe / Partial · Experimental* -- `CPU` `NIC` `SMART`

- Identify processors, network cards and memory
- Inspect disk health and self-tests
- Follow resource trends over time

[Configure and use](https://ze-software.net/release/master/guides/command-reference/#show-host)
- [Host Inventory evidence](https://ze-software.net/release/master/reference/feature-status/#feature-host-inventory)
- [Storage SMART Management evidence](https://ze-software.net/release/master/reference/feature-status/#feature-storage-smart-management)
- [Host Resource Trends evidence](https://ze-software.net/release/master/reference/feature-status/#feature-host-resource-trends)

- [Resource trends](https://ze-software.net/release/master/guides/command-reference/#show-host-trend) — Check how host resource use changed over time.
- [Inspect a disk](https://ze-software.net/release/master/guides/command-reference/#show-storage-smart) — Read SMART data and review self-tests.
- [OS metrics](https://ze-software.net/release/master/guides/monitoring/#os-metrics-netdata-compatible) — Find the Netdata-compatible names and labels.

### Operator Access

Limit access to router commands by operator role.

*secure / Partial · Experimental* -- `SSH` `RBAC`

- Authenticate operators through Ze
- Assign profiles to users
- Restrict commands and review access records

[Configure and use](https://ze-software.net/release/master/guides/operator-access-rbac/) · [Shared maturity and evidence for CLI Commands](https://ze-software.net/release/master/reference/feature-status/#feature-cli-commands) · [Shared maturity and evidence for Login-Service Authorization](https://ze-software.net/release/master/reference/feature-status/#feature-login-service-authorization)

- [Configure login](https://ze-software.net/release/master/guides/authentication/) — Set up a local account or SSH key.
- [Define access profiles](https://ze-software.net/release/master/guides/authorization/#defining-profiles) — Choose which commands a user may run.
- [Review audit records](https://ze-software.net/release/master/guides/audit/) — Find login failures and configuration changes.

### TACACS+ AAA

Authenticate operators and record commands through TACACS+.

*secure / Partial · Experimental* -- `RFC 8907` `Accounting`

- Use TACACS+ for SSH logins
- Record command start and stop events
- Configure failover and local fallback

[Configure and use](https://ze-software.net/release/master/guides/tacacs/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-tacacs-aaa)

- [Define access profiles](https://ze-software.net/release/master/guides/authorization/#defining-profiles) — Choose which commands a user may run.
- [Review audit records](https://ze-software.net/release/master/guides/audit/) — Find login failures and configuration changes.
- [Configure login](https://ze-software.net/release/master/guides/authentication/) — Set up a local account or SSH key.

### LAN DNS Resolver

Provide a caching DNS service for devices behind the router.

*services / Partial · Experimental* -- `DNS` `forwarding`

- Bind the resolver to specific addresses
- Restrict queries by client address
- Forward requests to upstream servers

[Configure and use](https://ze-software.net/release/master/guides/dns-resolver/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-lan-dns-resolver)

- [Choose DNS servers](https://ze-software.net/release/master/guides/configuration-model/#dns-name-servers) — Control which resolvers Ze queries.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.
- [Inspect the DNS cache](https://ze-software.net/release/master/guides/command-reference/#show-dns-cache-list-record) — Look up a cached name and its expiry.

### GeoDNS

Select a DNS answer based on the client network.

*services / Partial · Experimental* -- `DNS` `EDNS`

- Serve authoritative answers
- Match a source address or EDNS Client Subnet
- Set a fallback for unmatched clients

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#serve-different-dns-answers-by-client-address) · [GeoDNS evidence](https://ze-software.net/release/master/reference/feature-status/#feature-geodns) · [Shared maturity and evidence for Authoritative DNS Answer Policy](https://ze-software.net/release/master/reference/feature-status/#feature-authoritative-dns-answer-policy)

- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.
- [Group addresses](https://ze-software.net/release/master/guides/configuration-model/#address-groups) — Reuse named sets of addresses in policy.

### DHCP Server

Allocate IPv4 addresses from named pools on a LAN.

*services / Partial · Experimental* -- `DHCPv4` `leases`

- Define several ranges in one subnet
- Serve multiple subnets on one segment
- Group subnets in a shared network

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#dhcp-server) · [DHCP Server Named Ranges evidence](https://ze-software.net/release/master/reference/feature-status/#feature-dhcp-server-named-ranges) · [DHCP Server Shared Segment evidence](https://ze-software.net/release/master/reference/feature-status/#feature-dhcp-server-shared-segment)

- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Provide LAN DNS](https://ze-software.net/release/master/guides/dns-resolver/) — Allow clients to query a local resolver.

### Service Listeners

Choose where management services accept connections.

*secure / Partial · Experimental* -- `bind` `address`

- Name listening endpoints
- Guard management services against access without a login
- Set source addresses for outgoing connections separately

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#named-listeners)
- [Named Service Listeners evidence](https://ze-software.net/release/master/reference/feature-status/#feature-named-service-listeners)
- [Management Listener Exposure Guard evidence](https://ze-software.net/release/master/reference/feature-status/#feature-management-listener-exposure-guard)
- [Outbound source-address evidence](https://ze-software.net/release/master/reference/feature-status/#feature-outbound-source-address)

- [Check listener exposure](https://ze-software.net/release/master/guides/authentication/#remote-management-listener-guard) — Find out why Ze refused to start a listener.
- [Select a source address](https://ze-software.net/release/master/guides/configuration-model/#outbound-source-address) — Bind an outgoing connection to a local IP.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.

### RADIUS Login

Authenticate administrators against a RADIUS server.

*secure / Partial · Experimental* -- `AAA` `RADIUS`

- Configure a server for operator login
- Use RADIUS for SSH, web, gNMI or looking glass logins
- Manage subscriber authentication separately

[Configure and use](https://ze-software.net/release/master/guides/radius/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-radius-admin-aaa)

- [Limit login services](https://ze-software.net/release/master/guides/authentication/#login-service-authorization) — Select which services a user can access.
- [Define access profiles](https://ze-software.net/release/master/guides/authorization/#defining-profiles) — Choose which commands a user may run.
- [Review audit records](https://ze-software.net/release/master/guides/audit/) — Find login failures and configuration changes.

### RPKI and ASPA

Check route origins and provider paths against validation data.

*secure / Partial · Experimental* -- `RTR` `ROV` `ASPA`

- Connect to a validation cache
- Set origin validation actions per peer
- Choose how to handle invalid ASPA paths

[Configure and use](https://ze-software.net/release/master/guides/rpki/) · [RPKI Per-Peer Action evidence](https://ze-software.net/release/master/reference/feature-status/#feature-rpki-per-peer-action) · [RPKI ASPA Policy Enforcement evidence](https://ze-software.net/release/master/reference/feature-status/#feature-rpki-aspa-policy-enforcement)

- [Select a source address](https://ze-software.net/release/master/guides/configuration-model/#outbound-source-address) — Bind an outgoing connection to a local IP.
- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/) — Control which routes a peer sends and accepts.
- [Check policy results](https://ze-software.net/release/master/guides/bgp-policy/#verify-policy) — Inspect accepted and advertised routes.

### BGP Policy and Communities

Control what neighbours receive using BGP community policy.

*routing / Partial · Experimental* -- `NO_EXPORT` `BLACKHOLE`

- Apply import and export rules that respect well-known community restrictions
- Select blackhole communities per peer
- Enable blackhole handling only where required

[Configure and use](https://ze-software.net/release/master/guides/bgp-policy/)
- [Shared maturity and evidence for BGP Protocol](https://ze-software.net/release/master/reference/feature-status/#feature-bgp-protocol)
- [RFC 1997 well-known community suppression evidence](https://ze-software.net/release/master/reference/feature-status/#feature-rfc-1997-well-known-community-suppression)
- [RFC 7999 BLACKHOLE evidence](https://ze-software.net/release/master/reference/feature-status/#feature-rfc-7999-blackhole)

- [Check policy results](https://ze-software.net/release/master/guides/bgp-policy/#verify-policy) — Inspect accepted and advertised routes.
- [Set peer roles](https://ze-software.net/release/master/guides/bgp-role/) — Use RFC 9234 roles to prevent route leaks.
- [No routes received](https://ze-software.net/release/master/guides/production-diagnostics/#3-bgp-routes-not-received) — Check the sender and the import policy.
- [No routes advertised](https://ze-software.net/release/master/guides/production-diagnostics/#4-bgp-routes-not-advertised) — Check route selection and export policy.
- [Validate origins](https://ze-software.net/release/master/guides/rpki/) — Choose how to handle an invalid route.
- [Blackhole policy](https://ze-software.net/release/master/guides/configuration-model/#blackhole-honoring-rfc-7999) — Configure which community a peer may use.

### Dynamic BGP Peers

Accept neighbours from configured ranges without listing each address.

*routing / Partial · Experimental* -- `IXP` `route server`

- Set permitted address ranges
- Share settings across a group
- Accept dynamic route server clients

[Configure and use](https://ze-software.net/release/master/guides/bgp-peering/#dynamic-peer-groups) · [Dynamic peer groups evidence](https://ze-software.net/release/master/reference/feature-status/#feature-dynamic-peer-groups) · [IXP Route Server Dynamic Peers evidence](https://ze-software.net/release/master/reference/feature-status/#feature-ixp-route-server-dynamic-peers)

- [Route server](https://ze-software.net/release/master/guides/route-reflection/#a-route-server-without-per-peer-entries) — Accept exchange members without one entry per peer.
- [Limit received prefixes](https://ze-software.net/release/master/guides/bgp-peering/#prefix-limits-are-per-family) — Set the counting mode for each address family.
- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/) — Control which routes a peer sends and accepts.

### BGP Monitoring Protocol

Stream BGP monitoring data to external collectors.

*observe / Partial · Experimental* -- `BMP` `collector`

- Configure collector sessions
- Keep an independent queue for each collector
- Account for bounded queues during congestion

[Configure and use](https://ze-software.net/release/master/guides/bmp/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-bmp-delivery)

- [Select a source address](https://ze-software.net/release/master/guides/configuration-model/#outbound-source-address) — Bind an outgoing connection to a local IP.
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.
- [Collect metrics](https://ze-software.net/release/master/guides/monitoring/#prometheus-metrics) — Configure a Prometheus scrape.

### Configuration Reload

Apply configuration changes while the daemon is running.

*operate / Partial · Experimental* -- `SIGHUP` `reload`

- Review changes that require a restart
- Move a management listener
- Investigate a failed reload

[Configure and use](https://ze-software.net/release/master/guides/config-reload/) · [Configuration Reload evidence](https://ze-software.net/release/master/reference/feature-status/#feature-configuration-reload) · [Graceful Listener Migration evidence](https://ze-software.net/release/master/reference/feature-status/#feature-graceful-listener-migration)

- [Confirm a commit](https://ze-software.net/release/master/guides/config-editor/#commit-confirmed) — Set a deadline for confirming remote changes.
- [Roll back a change](https://ze-software.net/release/master/guides/config-editor/#rollback) — Return to a previous configuration.
- [Bind a listener](https://ze-software.net/release/master/guides/configuration-model/#named-listeners) — Choose the addresses and ports Ze listens on.

### Shutdown Drain

Prepare routing sessions for a planned daemon shutdown.

*operate / Partial · Experimental* -- `drain` `shutdown`

- Set a drain window
- Use protocol-specific shutdown behaviour
- Check routing state before maintenance

[Configure and use](https://ze-software.net/release/master/guides/operations/#draining-before-stop) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-daemon-drain-before-stop)

- [BGP shutdown](https://ze-software.net/release/master/guides/configuration-model/#stop-drain-bgp-drain-on-shutdown) — Choose how BGP sessions drain.
- [Plan a recovery](https://ze-software.net/release/master/guides/lifecycle/) — Follow the recovery order for the running system.
- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) — Find a component reporting a failure.

### Modular Deployment

Start only the router subsystems required by the active configuration.

*automate / Partial · Experimental* -- `autoload` `plugins`

- Select subsystems through configuration
- Load newly required plugins on reload
- Review startup failures

[Configure and use](https://ze-software.net/release/master/guides/plugins/#config-driven-loading) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-modular-deployment)

- [Reload configuration](https://ze-software.net/release/master/guides/config-reload/) — Check which changes require a restart.
- [Plugin startup](https://ze-software.net/release/master/guides/plugins/#reporting-a-setup-outcome) — Distinguish success from soft and hard failures.
- [Build Ze](https://ze-software.net/release/master/guides/ubuntu-build-install/#2-build-ze) — Choose which subsystems the binary includes.

### Operational Reports

Find warnings and errors across router components in one place.

*observe / Partial · Experimental* -- `show warnings` `show errors`

- Read current warnings
- Inspect errors separately
- Filter reports by source

[Configure and use](https://ze-software.net/release/master/guides/operational-reports/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-operational-report-bus)

- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) — Find a component reporting a failure.
- [Review logs](https://ze-software.net/release/master/guides/logging/) — Choose a logging destination and level.
- [Diagnose a symptom](https://ze-software.net/release/master/guides/production-diagnostics/#quick-reference) — Find the first check for a specific failure.

### Network Instances (VRF)

Keep several networks apart on one router, even when they use the same addresses.

*services / Partial · Experimental* -- `VRF` `RFC 4364`

- Run BGP, OSPF, IS-IS, BFD and static routes in an instance
- Share routes between instances, or with other sites over MPLS L3VPN
- Match an instance in a firewall rule

[Configure and use](https://ze-software.net/release/master/guides/network-instances/) · [Evidence](https://ze-software.net/release/master/reference/feature-status/#feature-network-instance)

- [Add a static route](https://ze-software.net/release/master/guides/static-routes/) — Set a destination and next hop.
- [Steer traffic](https://ze-software.net/release/master/guides/policy-routing/) — Select a routing table from packet fields.
- [Apply firewall rules](https://ze-software.net/release/master/guides/firewall/) — Match traffic and choose the action.
- [Bind a listener](https://ze-software.net/release/master/guides/configuration-model/#named-listeners) — Choose the addresses and ports Ze listens on.

### Address Groups

Write a list of addresses once and use it by name.

*secure / Partial · Experimental* -- `policy` `@name`

- List prefixes and hosts by hand
- Fill a group from a URL, DNS names or a country
- Let a firewall rule add the addresses it sees

[Configure and use](https://ze-software.net/release/master/guides/configuration-model/#address-groups) · [Shared maturity and evidence for Policy Address Groups](https://ze-software.net/release/master/reference/feature-status/#feature-policy-address-group)

- [Apply firewall rules](https://ze-software.net/release/master/guides/firewall/) — Match traffic and choose the action.
- [Restrict clients](https://ze-software.net/release/master/guides/source-access-lists/) — Allow or deny connections by source address.
- [Registry data](https://ze-software.net/release/master/guides/configuration-model/#rir-delegation-sources) — Choose the delegation sources used for lookups.

## Release roadmap

The [release roadmap](https://ze-software.net/project/roadmap/) lists remaining work for the first release, later improvements, and proposals from the project's recorded plans. A plan does not mean a feature is ready to use.
