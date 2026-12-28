# Ze User Guide

Parent: [Ze Documentation](../README.md)

**[Project Status](status.md)** -- what works, what does not, Ze vs ExaBGP, and advice for early adopters.

## I want to...

| Task | Start here |
|------|-----------|
| Get Ze running for the first time | [Quick Start](quickstart.md) |
| Announce routes to my upstream | [Quick Start](quickstart.md), then [Route Injection](route-injection.md) |
| Build a route server at an IXP | [Route Reflection](route-reflection.md) |
| Monitor BGP sessions in real time | [Monitoring](monitoring.md) |
| Validate routes against RPKI | [RPKI Origin Validation](rpki.md) |
| Keep two networks apart on one router (VRF) | [Network instances](network-instances.md) |
| Filter customer BGP routes from IRR data | [IRR BGP Import Filtering](irr-filtering.md) |
| Restart without dropping routes | [Graceful Restart](graceful-restart.md) |
| Back up config on commit or a schedule | [Config Archive](config-archive.md) |
| Manage config through a browser | [Web Interface](web-interface.md) |
| Automate ze from scripts or tools | [REST and gRPC API](api.md) |
| Test Ze with an AI agent (Claude Code, Codex) | [Use Ze with an AI agent](ai-agent.md) |
| Migrate from ExaBGP | [ExaBGP Migration](../exabgp/exabgp-migration.md) |
| Migrate a home CPE from VyOS | [Migrating from VyOS](migrating-from-vyos.md) |
| Run Ze in production | [Operations](operations.md) |
| Run Ze in Docker | [Docker](docker.md) |
| Run OCI containers inside Ze | [Containers](containers.md) |
| Build a lab topology with netlab | [netlab](netlab.md) |
| Build an appliance image for an Intel-based mini PC or a VM | [VM Appliance](appliance.md) |
| Debug a peer that will not come up | [Operations](operations.md#troubleshooting) |

## Getting Started

| Guide | Description |
|-------|-------------|
| [Quick Start](quickstart.md) | Build, configure, run, and verify in 5 minutes |
| [Installation](ze-install.md) | Choose a deployment path for evaluation or production |
| [Build and install on Ubuntu](ubuntu-build-install.md) | Build and install Ze from a blank Ubuntu server |
| [Developer Setup](developer-setup.md) | Prepare a local Ze development environment with build and test tools |
| [Configuration](configuration.md) | Config syntax, peer setup, groups, static routes |
| [Plugins](plugins.md) | Which plugins you need, how to load and bind them |
| [CLI Reference](cli.md) | Interactive CLI, runtime commands, peer, route, and cache operations |
| [Command Reference](command-reference.md) | Complete reference for shell and runtime commands |
| [Command Catalog](command-catalogue.md) | Generated catalog of registered operational commands |
| [Config Editor](config-editor.md) | Interactive NOS-like editor with YANG tab completion |
| [Config Archive](config-archive.md) | Archive configs to local or remote destinations on commit or schedule |
| [Config Deactivate](config-deactivate.md) | Junos-style inactive marking on any YANG node |
| [Config Reload](config-reload.md) | Live reload, what changes live vs requires restart |
| [Environment Variables](environment-variables.md) | Runtime tuning with `ze.*` environment variables |
| [Authentication](authentication.md) | User database, SSH keys, TACACS+, RADIUS, bcrypt |
| [Authorization](authorization.md) | Profile-based command RBAC for operator accounts |
| [Operator Access with SSH and RBAC](operator-access-rbac.md) | Replace the bootstrap admin with SSH and RBAC operator accounts |
| [Audit Trail](audit.md) | Local structured records for config changes, reloads, and failed logins |
| [Web Interface](web-interface.md) | HTTPS web UI for config viewing, editing, and admin commands |
| [Use Ze with an AI agent](ai-agent.md) | `ze create agent skill` for Claude Code and Codex |
| [SSH-Forwarded AI Assistant](ssh-ai-assistant.md) | Outbound reverse SSH forwarding for air-gapped routers |
| [MCP User Guides](mcp/README.md) | Daemon MCP server, remote access, tasks, elicitation, and chaos MCP |
| [Terminal Demonstrations](terminal-demonstrations.md) | Checked-in terminal recording tapes and local fixtures |

## Routing and Protocol Features

| Guide | When to use | Description |
|-------|-------------|-------------|
| [BGP Peering](bgp-peering.md) | Configure peer groups and families | Groups, multiple address families, capabilities, prefix limits, roles |
| [BGP Policy](bgp-policy.md) | Filter BGP imports and exports | Ordered import and export filter chains attached globally, to groups, or to peers |
| [BGP Resilience](bgp-resilience.md) | Keep routes across changes | Route Refresh, Graceful Restart, and in-memory sent history |
| [Route Policy at the Loc-RIB](route-policy.md) | Filter routes entering the Loc-RIB | Cross-protocol import chains at the unified Loc-RIB |
| [Route Filters and Redistribution](redistribution.md) | Redistribute between protocols | Separating BGP filters from inter-protocol route redistribution |
| [RPKI Origin Validation](rpki.md) | Reject hijacked routes | RTR cache, origin validation, fail-open safety |
| [IRR BGP Import Filtering](irr-filtering.md) | Reject unregistered customer routes | Dynamic prefix-lists from ASNs and AS-SETs |
| [Graceful Restart](graceful-restart.md) | Restart without blackholing traffic | Hold routes during restart window (RFC 4724) |
| [Route Reflection](route-reflection.md) | Forward routes between peers | Route server and reflector setup (RFC 7947) |
| [ADD-PATH](add-path.md) | Forward all paths, not just best | Multiple paths per prefix (RFC 7911) and PATHS-LIMIT |
| [BGP Role](bgp-role.md) | Prevent route leaks | OTC attribute filtering (RFC 9234) |
| [Route Injection](route-injection.md) | Announce routes at runtime | Text, hex, base64 UPDATE commands, commit workflow |
| [Static Routes](static-routes.md) | ECMP, BFD failover, PBR | Named tables, weighted next-hops, blackhole, reject |
| [OSPF](ospf.md) | Run native OSPF | Unified OSPFv2 and OSPFv3 engine, areas, SPF, and auth |
| [IS-IS](isis.md) | Run native Layer-2 IS-IS | ISO/IEC 10589, wide metrics, dual-stack IPv6, and redistribution |
| [MPLS](mpls.md) | Forward labeled traffic on Linux | BGP labeled-unicast (RFC 8277) programmed into the kernel MPLS FIB |
| [RSVP-TE](rsvp-te.md) | Signal explicit MPLS tunnels | RFC 3209 explicitly routed LSP tunnels with bandwidth reservation |
| [BFD](bfd.md) | Sub-second failure detection | RFC 5880, auth, echo mode, BGP, OSPF, and static-route tracking |
| [VRRP](vrrp.md) | Share a LAN gateway address | VRRPv3 and VRRPv2 virtual-IP and virtual-MAC failover |
| [BMP](bmp.md) | BGP monitoring protocol | Receiver, sender, Adj-RIB-Out, looking glass |
| [Looking Glass](looking-glass.md) | Serve read-only BGP state | Open, secret, or AAA looking glass web UI and API |
| [Public Looking Glass](looking-glass-howto.md) | Publish a read-only looking glass | Setup guide for public peer, route, and AS-path lookup |

## Security, Subscriber Access, and Services

| Guide | When to use | Description |
|-------|-------------|-------------|
| [Firewall](firewall.md) | Packet filter and NAT | nftables backend (VPP works, not supported in the first release), FlowSpec bridge |
| [Policy Routing](policy-routing.md) | Steer traffic by L3/L4 match | Alternate routing tables and next-hops for PBR and split tunneling |
| [FlowSpec Protected Router](flowspec-protected-router.md) | Mitigate floods on an edge router | Lower BGP FlowSpec rules to nftables and protect BGP TCP/179 |
| [FlowSpec Route Reflector](flowspec-route-reflector.md) | Distribute FlowSpec rules | Reflect FlowSpec routes from mitigation systems to iBGP clients |
| [DDoS Mitigation](ddos-mitigation.md) | Detect and stop volumetric floods | Baseline detection, local nftables, FlowSpec, and cloud reporting |
| [Anomaly Detection](anomaly.md) | Detect unusual source behavior | Per-source baselines and shadow-first response |
| [Traffic Control](traffic-control.md) | Shape and police interface traffic | Per-interface qdiscs, classes, and filters from `traffic { control { } }` |
| [Traffic Usage](traffic-usage.md) | Account bytes per port and IP | eBPF TCX byte accounting exported to Prometheus and `show traffic usage` |
| [Flow Export](flow-export.md) | Export counters and flows | sFlow v5, NetFlow v9, and IPFIX export to UDP collectors |
| [L2TP/PPP](l2tp.md) | BNG subscriber access | RFC 2661, RADIUS, CQM, web UI |
| [PPPoE](pppoe.md) | Direct-attach subscribers | RFC 2516 access concentrator |
| [IPsec VPN](ipsec.md) | Site-to-site and remote-access VPN | Native IKEv2 initiator and responder, XFRM, EAP, NAT-T |
| [AS112](as112.md) | Sink misdirected reverse DNS | Anycast RFC 7534 and RFC 7535 DNS sink |
| [LAN DNS Resolver](dns-resolver.md) | Serve recursive DNS to LAN hosts | Caching recursive forwarder with prefix access lists |
| [Service Source Access Lists](source-access-lists.md) | Restrict service clients by prefix | Network groups and exclusions for service access lists |
| [Healthcheck](healthcheck.md) | Tie BGP announcements to probes | Run shell checks and drive BGP watchdog groups |
| [VPP Data Plane](vpp.md) | High-throughput forwarding (not supported in first release) | Ze manages VPP lifecycle and programs its FIB directly through GoVPP |
| [Features by Data Plane](dataplane-features.md) | Compare kernel and VPP support | Forwarding features on the Linux kernel and on VPP, with limits |

## Operations

| Guide | Description |
|-------|-------------|
| [Operations](operations.md) | SSH setup, signals, health checks, systemd, troubleshooting |
| [Lifecycle, Rollback, and Recovery](lifecycle.md) | Routine daemon control, config reload, restart, and recovery |
| [Monitoring](monitoring.md) | Real-time BGP event monitoring and live peer dashboard |
| [Health Checks](health-checks.md) | `ze doctor` pre-start checks and runtime `show health` |
| [Production Diagnostics](production-diagnostics.md) | Symptom-based troubleshooting with built-in diagnostic commands |
| [Debugging Tools](debugging-tools.md) | Troubleshooting config parsing, BGP message encoding, and sessions |
| [Self-Update](self-update.md) | Automated firmware updates with fleet rollout and rollback |
| [REST and gRPC API](api.md) | Programmatic API: OpenAPI, Swagger UI, SSE streaming, config sessions, TLS, per-user auth |
| [gNMI](gnmi.md) | YANG-modeled configuration management over gNMI |
| [Docker](docker.md) | Two container images: the scratch deployment image and the alpine lab image |
| [Containers](containers.md) | Run OCI containers inside Ze under the `container` configuration root |
| [Container Shell Sessions](container-shell.md) | Open interactive shells, piped commands, and bounded one-shot runs in running containers |
| [netlab](netlab.md) | Run Ze as a netlab daemon device under containerlab |
| [VM Appliance](appliance.md) | Bootable x86_64 image for Intel-based hardware, such as a mini PC, using gokrazy |
| [MCP Remote Access](mcp/remote-access.md) | SSH tunnels and WireGuard for remote MCP access |
| [Logging](logging.md) | Log levels, backends, per-subsystem tuning, runtime changes |
| [Operational Reports](operational-reports.md) | Warnings, errors, and the report bus |
| [Benchmarking](benchmarking.md) | `le perf` cross-implementation latency benchmark |
| [MRT Analysis](mrt-analysis.md) | Analyze public route collector MRT dumps with `./le mrt` |
| [ExaBGP Migration](../exabgp/exabgp-migration.md) | Config conversion and plugin compatibility bridge |
| [Migrating from VyOS](migrating-from-vyos.md) | Procedure and conversion record for converting a VyOS home-CPE config |
| [Chaos Testing](chaos-testing.md) | Fault injection, deterministic replay, property validation |
| [Fleet Configuration](fleet-config.md) | Centralized config management for multi-node deployments |
| [Fleet Interface](fleet-interface.md) | Web pages for the devices a hub manages, and when a hub serves them |
| [TACACS+ AAA](tacacs.md) | RFC 8907 SSH authentication and command accounting |
| [RADIUS admin AAA](radius.md) | RFC 2865 operator login (SSH, web, gNMI, looking glass) with Filter-Id profile mapping |
| [Documentation Review Log](REVIEW-LOG.md) | Discrepancies found when cross-referencing guides against schemas and code |

## Reference

- [Feature Inventory](https://ze-software.net/release/master/reference/feature-status/) -- complete list of protocols, attributes, and CLI commands
- [Architecture](../architecture/README.md) -- internal design, wire format, pool architecture
- [Plugin Development](../plugin-development/README.md) -- writing external plugins, IPC protocol, SDK
