# Guides

Choose a task to set up, operate or troubleshoot Ze. Each overview links to the [feature catalogue](../features/) and its supporting evidence.

New to Ze? Start with the [quickstart](quickstart/). To set up a coding assistant, [install the Ze skill](ai-agent/) with `ze create agent skill`.
<!-- source: internal/plugins/skills/agent_skill.go -- createAgentSkillLocal -->

## Try a configuration change

1. Pick one result to check, such as a peer reaching Established or one prefix appearing in a routing table. Record the current state and keep a copy of the working configuration.
2. Adapt the example to your lab. Check the [startup requirements](system-readiness/#offline-ze-doctor) and [review the diff](config-editor/#example-workflow). For a remote edit, use [commit confirmed](config-editor/#commit-confirmed) so a lost connection leaves a way back. In `ze cli` or `ze ssh`, [commit monitored](config-editor/#commit-monitored) can watch the connection for you.
3. Repeat the same check. If the commit fails, [read the validation error](production-diagnostics/#13-config-commit-failure). If it succeeds and nothing changes, [check whether the feature is active](production-diagnostics/#13a-config-accepted-but-the-feature-does-nothing).
4. Accept a confirmed change only after verifying the result. To end a trial, remove the test settings or [restore the saved revision](config-editor/#rollback), then compare with the original state.
<!-- source: internal/component/cli/commit_window.go -- WindowCommit.Run, WindowCommit.RunMonitored -->
<!-- source: internal/component/cli/model_commands_commit.go -- Model.cmdRollback -->

## Start and install

- [ISO and PXE installation](ze-install/#appliance-iso-install) — Provision a bare-metal router from installation media or the network. [ISO and PXE Install overview](../features/#feature-iso-pxe-install).
- [Build options](ubuntu-build-install/#2-build-ze) — Choose which router subsystems to include when building Ze. [Choose Features at Build Time overview](../features/#feature-build-features).
- [Docker](docker/) — Run Ze in a container while keeping state outside the image. [Docker Support overview](../features/#feature-docker). <!-- doc-links: ignore (a page of the site, not a directory of the repository) -->
- [VM and gokrazy appliance](appliance/) — Run Ze as the management interface on a dedicated appliance. [Ze Appliance overview](../features/#feature-appliance).
- [Containerlab and netlab](netlab/) — Build a repeatable Ze topology with netlab and containerlab. [Network Labs overview](../features/#feature-netlab).
- [Self-update](self-update/) — Update a deployed Ze binary and check the router after the change. [Self-Update overview](../features/#feature-self-update).
- [Install Ze](ze-install/) covers installation on an existing host.
- [Build on Ubuntu](ubuntu-build-install/) walks through compilation, installation and SSH setup.
- [Containers on the router](containers/) — Run standard OCI container images under Ze, without Docker. [Containers on the Router overview](../features/#feature-containers).
- [Container shells](container-shell/) covers sessions and commands inside a running container.

## Configure and maintain Ze

- [CLI tour](cli/) — Connect to the router and manage it through Ze’s interactive shell. [SSH CLI overview](../features/#feature-ssh-cli).
- [Command output](cli/#choose-an-output-format) — Select fields, filter rows and choose a format for command results. [Output Formatting overview](../features/#feature-output-formatting).
- [Configuration model](configuration-model/) — Use one configuration model across the CLI, files and management APIs. [YANG Configuration overview](../features/#feature-yang-configuration).
- [Inactive configuration](config-deactivate/) — Keep settings in the file while excluding them from the active configuration. [Inactive Configuration overview](../features/#feature-inactive).
- [Configuration reload](config-reload/) — Apply configuration changes while the daemon is running. [Configuration Reload overview](../features/#feature-reload).
- [Configuration archives](config-archive/) — Keep a history of committed configurations outside the live store. [Configuration Archives overview](../features/#feature-archive).
- [Backup and restore](operations/#offline-data-access) — Recover a configuration or an entire store from a backup. [Backup and Restore overview](../features/#feature-restore).
- [Configuration rescue](operations/#daemon-wont-start) — Start from the last good configuration when Ze refuses the current one. [Configuration Rescue overview](../features/#feature-config-rescue).
- [Shutdown drain](operations/#draining-before-stop) — Prepare routing sessions for a planned daemon shutdown. [Shutdown Drain overview](../features/#feature-drain).
- [Environment variables](environment-variables/) — Change selected runtime defaults for a Ze process. [Environment Variables overview](../features/#feature-environment).
- [Kernel tunables](configuration-model/#sysctl-configuration) — Apply Linux kernel settings from the router configuration. [Kernel Tunables overview](../features/#feature-kernel-tunables).
- [Configuration editor](config-editor/) covers editing, committing and rolling back changes.
- [Migrating from VyOS](migrating-from-vyos/) walks through a home router configuration.
- [Lifecycle and rollback](lifecycle/) covers recovery in order of impact.
- [Operations](operations/) covers SSH, process signals and service management.

<a id="routing"></a>

## Route traffic

- [Route policy](route-policy/) — Choose which learned routes enter the system routing table. [Route Policy overview](../features/#feature-route-policy).
- [Static routes](static-routes/) — Set explicit next hops for destinations on the router. [Static Routes overview](../features/#feature-static-routes).
- [Route redistribution](redistribution/) — Share selected connected and kernel routes with routing protocols. [Route Redistribution overview](../features/#feature-redistribution).
- [Route installation](configuration-model/#fib-programming) — Control which selected routes reach the forwarding table. [Route Installation overview](../features/#feature-fib).
- [Reverse path lookup](cli/#system-rib-commands) — Find the path the router would use to reach a source address. [Reverse Path Lookup overview](../features/#feature-rpf).
- [OSPF](ospf/) — Exchange link-state routes with IPv4 and IPv6 neighbours. [OSPFv2 / OSPFv3 overview](../features/#feature-ospf).
- [IS-IS](isis/) — Build a dual-stack routing domain with IS-IS adjacencies. [IS-IS overview](../features/#feature-isis).
- [VRRP](vrrp/) — Keep a default gateway available when a router or link fails. [VRRP overview](../features/#feature-vrrp).
- [BFD](bfd/) — Detect a broken forwarding path before routing timers expire. [BFD overview](../features/#feature-bfd).
- [MPLS and LDP](mpls/) — Forward labelled traffic and signal paths through an MPLS network. [MPLS / LDP / RSVP-TE overview](../features/#feature-mpls).
- [SRv6](bgp-peering/#exchange-srv6-routes) — Exchange SRv6 service information across a BGP session. [Segment Routing over IPv6 overview](../features/#feature-segment-routing).
- [Policy routing](policy-routing/) — Choose a next hop or routing table based on packet fields. [Policy Routing overview](../features/#feature-policy-routing).
- [Network instances (VRF)](network-instances/) — Keep several networks apart on one router, even when they use the same addresses. [Network Instances (VRF) overview](../features/#feature-network-instances).
- [RSVP-TE](rsvp-te/) sets up explicit paths through an MPLS network.

## Run BGP

- [BGP peering](bgp-peering/) — Exchange routes with neighbours and inspect what each session learned. [Native BGP Engine overview](../features/#feature-bgp).
- [Dynamic BGP peers](bgp-peering/#dynamic-peer-groups) — Accept neighbours from configured ranges without listing each address. [Dynamic BGP Peers overview](../features/#feature-dynamic-peers).
- [BGP policy and communities](bgp-policy/) — Control what neighbours receive using BGP community policy. [BGP Policy and Communities overview](../features/#feature-bgp-policy).
- [BGP ADD-PATH](add-path/) — Exchange multiple paths for a prefix with a capable peer. [BGP ADD-PATH overview](../features/#feature-add-path).
- [RPKI and ASPA](rpki/) — Check route origins and provider paths against validation data. [RPKI and ASPA overview](../features/#feature-rpki).
- [IRR route filtering](irr-filtering/) — Build BGP import filters from the networks a peer registers. [IRR Route Filtering overview](../features/#feature-irr-filtering).
- [BMP](bmp/) — Stream BGP monitoring data to external collectors. [BGP Monitoring Protocol overview](../features/#feature-bmp).
- [MRT recording](mrt-analysis/#daemon-mrt-recording) — Save routing updates and snapshots for offline investigation. [MRT Recording overview](../features/#feature-mrt-recording).
- [BGP event capture](configuration-model/#protocol-event-capture) — Save inbound events from a BGP session for later replay. [BGP Event Capture overview](../features/#feature-events).
- [ExaBGP migration](configuration-model/#exabgp-migration) — Migrate an ExaBGP configuration and check which integrations still need work. [ExaBGP Compatibility overview](../features/#feature-exabgp).
- [Verify policy](bgp-policy/#verify-policy) covers accepted and advertised routes.
- [Route reflection](route-reflection/) and [route injection](route-injection/) cover route distribution.
- [BGP resilience](bgp-resilience/), [graceful restart](graceful-restart/) and [health checks](bgp-healthcheck/) cover failures and recovery.
- [BGP roles](bgp-role/) cover RFC 9234 role negotiation.

<a id="services-and-security"></a>

## Connect hosts and subscribers

- [Interfaces](configuration-model/#interface-configuration) — Configure physical links, virtual interfaces and tunnels. [Interface Management overview](../features/#feature-interfaces).
- [DHCP server](configuration-model/#dhcp-server) — Allocate IPv4 addresses from named pools on a LAN. [DHCP Server overview](../features/#feature-dhcp).
- [PPPoE](pppoe/) — Provide broadband access to subscribers on an Ethernet segment. [PPPoE Access overview](../features/#feature-pppoe).
- [L2TPv2](l2tp/) — Terminate or concentrate PPP subscriber sessions over L2TPv2. [L2TPv2 BNG overview](../features/#feature-l2tp).
- [IPsec VPN](ipsec/) — Connect sites or remote clients with encrypted tunnels. [IPsec VPN overview](../features/#feature-ipsec).
- [VPP data plane](vpp/) — Try VPP forwarding on a lab router with a separate data plane. [VPP Data Plane overview](../features/#feature-vpp).
- [Traffic control](traffic-control/) — Apply shaping and queue settings to network traffic. [Traffic Control overview](../features/#feature-traffic-control).
- [Features by data plane](dataplane-features/) compares forwarding backends.

## Provide DNS services

- [Router DNS](configuration-model/#dns-name-servers) — Choose how the router itself resolves names for Ze services. [Router DNS Resolver overview](../features/#feature-dns-resolver).
- [LAN DNS resolver](dns-resolver/) — Provide a caching DNS service for devices behind the router. [LAN DNS Resolver overview](../features/#feature-lan-dns).
- [GeoDNS](configuration-model/#serve-different-dns-answers-by-client-address) — Select a DNS answer based on the client network. [GeoDNS overview](../features/#feature-geodns).
- [AS112 anycast DNS](as112/) — Answer queries for special-use reverse DNS zones at an anycast node. [AS112 Anycast DNS overview](../features/#feature-as112).

## Protect the router and network

- [Firewall](firewall/) — Filter packets and translate addresses on the router. [Firewall overview](../features/#feature-firewall).
- [Control plane policing](firewall/#control-plane-protection-copp) — Limit new connections to the router’s BGP ports. [Control Plane Policing overview](../features/#feature-copp).
- [Anomaly detection](anomaly/) — Identify unusual traffic and decide how to respond to an incident. [DDoS and Anomaly Detection overview](../features/#feature-anomaly-detection).
- [Address groups](configuration-model/#address-groups) — Write a list of addresses once and use it by name. [Address Groups overview](../features/#feature-address-groups).
- [Service access lists](source-access-lists/) — Restrict which clients can connect to router services. [Service Access Lists overview](../features/#feature-source-access).
- [Named listeners](configuration-model/#named-listeners) — Choose where management services accept connections. [Service Listeners overview](../features/#feature-listeners).
- [PKI certificates](configuration-model/#pki-certificate-store) — Keep certificates and trust chains in one place for Ze services. [PKI Store overview](../features/#feature-pki-store).
- [FlowSpec on a protected router](flowspec-protected-router/) applies received rules locally.
- [FlowSpec route reflection](flowspec-route-reflector/) distributes rules to other routers.
- [DDoS mitigation](ddos-mitigation/) detects a flood, then drops it on this router or asks the upstream network to drop it.

## Manage operator access

- [Operator authentication](authentication/) — Manage local accounts and control which services each user can access. [Operator Authentication overview](../features/#feature-authentication).
- [SSH and RBAC](operator-access-rbac/) — Limit access to router commands by operator role. [Operator Access overview](../features/#feature-operator-access).
- [RADIUS login](radius/) — Authenticate administrators against a RADIUS server. [RADIUS Login overview](../features/#feature-radius).
- [TACACS+](tacacs/) — Authenticate operators and record commands through TACACS+. [TACACS+ AAA overview](../features/#feature-tacacs).
- [Audit trail](audit/) — Trace a configuration change or failed login to a time and an actor. [Audit Trail overview](../features/#feature-audit-trail).
- [Authorization](authorization/) explains how Ze evaluates command permissions.

<a id="interfaces-and-automation"></a>

## Manage and automate Ze

- [Web interface](web-interface/) — Manage Ze in a browser using the same configuration model as the CLI. [Web Workbench overview](../features/#feature-web-workbench).
- [Looking glass](looking-glass/) — Let operators or visitors inspect the routes seen by a router. [Looking Glass overview](../features/#feature-looking-glass).
- [Fleet configuration](fleet-config/) — Distribute each router’s configuration from a central hub. [Fleet Management overview](../features/#feature-fleet-management).
- [Fleet interface](fleet-interface/) explains when a hub serves web pages for its devices.
- [REST and gRPC](api/) — Automate configuration and operational queries from an external client. [Management APIs overview](../features/#feature-programmable).
- [Plugins](plugins/) — Extend the router with plugins that provide commands, configuration and events. [Plugin System overview](../features/#feature-plugins).
- [Modular deployment](plugins/#config-driven-loading) — Start only the router subsystems required by the active configuration. [Modular Deployment overview](../features/#feature-modular).
- [gNMI](gnmi/) — Read, change and follow the router configuration with a gNMI client. [gNMI overview](../features/#feature-gnmi).
- [Public looking glass](public-looking-glass/) explains how to offer route queries to visitors.

## Use AI tools

- [AI agent skills](ai-agent/) — Give a coding assistant the command reference for the installed Ze binary. [AI Agent Skills overview](../features/#feature-ai-first).
- [SSH-forwarded AI assistant](ssh-ai-assistant/) — Use an AI assistant over SSH when the router has no internet access. [SSH AI Assistant overview](../features/#feature-ssh-ai-assistant).
- [MCP](mcp/overview/) — Connect an AI client to Ze to inspect routes and run commands. [MCP Integration overview](../features/#feature-mcp).
- [Remote MCP access](mcp/remote-access/) connects a client from another machine.
- [Long-running tasks](mcp/tasks/), [elicitation](mcp/elicitation/) and [chaos testing](mcp/chaos/) extend an MCP workflow.

<a id="diagnose-observe-and-test"></a>

## Monitor the router

- [Prometheus telemetry](monitoring/#prometheus-metrics) — Scrape router and operating system metrics into a monitoring service. [Prometheus Telemetry overview](../features/#feature-prometheus).
- [Flow export](flow-export/) — Send sampled packets or connection records to a collector. [Flow Export overview](../features/#feature-flow-export).
- [Traffic usage](traffic-usage/) — Measure how much traffic crosses selected interfaces. [Traffic Usage overview](../features/#feature-traffic-usage).
- [Traffic monitor](command-reference/#show-traffic-stat) — Inspect current traffic patterns from the command line. [Traffic Monitor overview](../features/#feature-traffic-monitor).
- [Host hardware](command-reference/#show-host) — Inspect hardware, storage and recent resource use from the CLI. [Host Inventory overview](../features/#feature-host-inventory).
- [Health registry](system-readiness/#runtime-show-health) — Check which components are healthy on a running router. [Health Registry overview](../features/#feature-health-registry).
- [Operational reports](operational-reports/) — Find warnings and errors across router components in one place. [Operational Reports overview](../features/#feature-reports).
- [Monitoring](monitoring/) covers dashboards and event streams.
- [Logging](logging/) covers log levels and destinations.
- [MRT analysis](mrt-analysis/) explains how to inspect saved route data.

## Diagnose problems

Start with [the symptom](production-diagnostics/#quick-reference). If you need help,
[prepare a short report](production-diagnostics/#get-help) before collecting an archive.

- [System readiness](system-readiness/) — Find missing prerequisites before starting the router. [System Readiness overview](../features/#feature-system-readiness).
- [Production diagnostics](production-diagnostics/) — Start with a symptom and isolate the cause on a running router. [Production Diagnostics overview](../features/#feature-production-diagnostics).
- [Support archive](production-diagnostics/#support-archive) — Collect a diagnostic snapshot for a support request. [Tech-Support Bundle overview](../features/#feature-support-archive).
- [Crash capture](operations/#crash-capture) — Review the state saved when Ze panics. [Crash Capture overview](../features/#feature-crash-capture).
- [Debug tracing](debugging-tools/) — Trace a specific module while investigating a live problem. [Debug Tracing overview](../features/#feature-debug).
- [AS number lookup](command-reference/#show-resolve-rir) — Find which regional registry holds an autonomous system number. [AS Number Lookup overview](../features/#feature-rir).
- [Command reference](command-reference/) lists syntax, options and examples.
- [Help and reporting](../faq/#help) lists where to ask a question, report a bug or share a security concern privately.
- [Benchmarking](benchmarking/) and [chaos testing](chaos-testing/) describe repeatable experiments.

Use [site search](../../../search/) to find a command, protocol or configuration setting.
