# Guides

Use these pages to install Ze, configure a network role, operate the system, and diagnose problems. Feature pages explain what Ze can do. Guides explain how to do it.

To test Ze with an AI coding agent, start with [Use Ze with an AI agent](ai-agent/): `ze create agent skill` sets up Claude Code or Codex with the guide your installed `ze` serves.

## Start and install

- [Quickstart](quickstart/): run two local BGP peers and verify a received route.
- [Install Ze](ze-install/): install the daemon or provision an appliance.
- [Build and install on Ubuntu](ubuntu-build-install/): compile, install, initialize the store, and start SSH.
- [Docker](docker/): build the image, keep state across recreation, and manage it with Compose. <!-- doc-links: ignore (website relative guide URL /guides/docker/) -->
- [VM and gokrazy appliance](appliance/): build and boot a disk image or installer ISO.
- [containerlab and netlab](netlab/): run the supplied topology with the lab image.
- [CLI tour](cli/): use interactive, one-shot, pipe, and runtime commands.
- [Configuration](configuration-model/): understand the hierarchical configuration format.
- [Lifecycle and rollback](lifecycle/): reload, restart, archive, update, and recover.
- Also in this section: [Command reference](command-reference/), [Configuration editor](config-editor/), [Config archive](config-archive/), [Configuration reload](config-reload/), [Deactivating configuration](config-deactivate/), [Migrating a home router from VyOS](migrating-from-vyos/), [Operations](operations/), [Self-update](self-update/), and [Environment variables](environment-variables/).

## Routing

- [BGP peering](bgp-peering/): configure peers, groups, families, and capabilities.
- [BGP policy](bgp-policy/): build import, export, validation, and redistribution policy.
- [Route policy](route-policy/): decide which routes from any source enter the routing table.
- [BGP resilience](bgp-resilience/): configure refresh, graceful restart, persistence, reflection, and multipath.
- [OSPF](ospf/), [IS-IS](isis/), and [static routes](static-routes/): bring routing protocols online.
- [BFD](bfd/): configure fast failure detection.
- [MPLS](mpls/) and [RSVP-TE](rsvp-te/): configure label switching and traffic engineering.
- Also in this section: [Route filters and redistribution](redistribution/), [Route reflection](route-reflection/), [Route injection](route-injection/), [RPKI origin validation](rpki/), [IRR prefix filtering](irr-filtering/), [Graceful restart](graceful-restart/), [ADD-PATH](add-path/), [BGP role (RFC 9234)](bgp-role/), [BGP healthcheck](bgp-healthcheck/), [Policy routing](policy-routing/), and [VRRP](vrrp/).

## Services and security

- [Firewall and policy routing](firewall/): protect and steer traffic.
- [FlowSpec protected router](flowspec-protected-router/): translate FlowSpec into local protection.
- [DDoS mitigation](ddos-mitigation/): detect floods and respond locally or upstream.
- [PPPoE](pppoe/), [L2TP](l2tp/), and [IPsec](ipsec/): configure access and tunnel services.
- [Containers](containers/) and [container shells](container-shell/): run OCI containers on the router and open a shell in one.
- [LAN DNS resolver](dns-resolver/): answer DNS queries for the hosts behind Ze.
- [Service source access lists](source-access-lists/): choose which source addresses each service accepts.
- [Authentication](authentication/), [authorization](authorization/), [RADIUS](radius/), and [TACACS+](tacacs/): secure operator access.
- Also in this section: [Traffic control](traffic-control/), [VPP data plane](vpp/), [FlowSpec route reflector](flowspec-route-reflector/), [Behavioral anomaly detection](anomaly/), [AS112](as112/), [Features by data plane](dataplane-features/), and [Operator access with SSH and RBAC](operator-access-rbac/).

## Interfaces and automation

- [Use Ze with an AI agent](ai-agent/): set up Claude Code, Codex, OpenCode or Pi with `ze create agent skill`.
- [SSH-forwarded AI assistant](ssh-ai-assistant/): run an opt-in (`ze_ai`) AI assistant over a reverse SSH channel with credentials kept on the operator's laptop.
- [REST and gRPC](api/): use authenticated management APIs.
- [gNMI](gnmi/): use Capabilities, Get, Set, and Subscribe.
- [Web interface](web-interface/): edit configuration and run commands in the browser.
- [MCP](mcp/overview/): connect tools, resources, and remote clients. See also [remote access](mcp/remote-access/), [long-running tasks](mcp/tasks/), [elicitation](mcp/elicitation/), and [chaos testing over MCP](mcp/chaos/).
- [Fleet configuration](fleet-config/): distribute configuration to managed nodes.
- Also in this section: [Plugins](plugins/), [Looking Glass](looking-glass/), and [Public Looking Glass](public-looking-glass/).

## Diagnose, observe, and test

- [System readiness](system-readiness/): run offline doctor checks and inspect runtime health.
- [Production diagnostics](production-diagnostics/): start from symptoms and debug safely.
- [Monitoring](monitoring/): configure flow export, MRT, and operational checks.
- [Operational reports](operational-reports/): read what `show warnings` and `show errors` collect.
- [Debugging tools](debugging-tools/): trace netlink events, capture packets, and inspect state.
- [Logging](logging/) and [audit](audit/): inspect operational and security history.
- Also in this section: [BMP](bmp/), [Flow export](flow-export/), [MRT analysis](mrt-analysis/), [Traffic usage](traffic-usage/), [Benchmarking](benchmarking/), and [Chaos testing](chaos-testing/).

Use [site search](../search/) for a specific protocol, command, or configuration leaf.
