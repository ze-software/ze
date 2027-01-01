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

- [ISO and PXE installation](ze-install/#appliance-iso-install) <!-- feature-guide -->
- [Build options](ubuntu-build-install/#2-build-ze) <!-- feature-guide -->
- [Docker](docker/) <!-- feature-guide --> <!-- doc-links: ignore (a page of the site, not a directory of the repository) -->
- [VM and gokrazy appliance](appliance/) <!-- feature-guide -->
- [Containerlab and netlab](netlab/) <!-- feature-guide -->
- [Self-update](self-update/) <!-- feature-guide -->
- [Install Ze](ze-install/) covers installation on an existing host.
- [Build on Ubuntu](ubuntu-build-install/) walks through compilation, installation and SSH setup.
- [Containers on the router](containers/) <!-- feature-guide -->
- [Container shells](container-shell/) covers sessions and commands inside a running container.

## Configure and maintain Ze

- [CLI tour](cli/) <!-- feature-guide -->
- [Command output](cli/#choose-an-output-format) <!-- feature-guide -->
- [Configuration model](configuration-model/) <!-- feature-guide -->
- [Inactive configuration](config-deactivate/) <!-- feature-guide -->
- [Configuration reload](config-reload/) <!-- feature-guide -->
- [Configuration archives](config-archive/) <!-- feature-guide -->
- [Backup and restore](operations/#offline-data-access) <!-- feature-guide -->
- [Configuration rescue](operations/#daemon-wont-start) <!-- feature-guide -->
- [Shutdown drain](operations/#draining-before-stop) <!-- feature-guide -->
- [Environment variables](environment-variables/) <!-- feature-guide -->
- [Kernel tunables](configuration-model/#sysctl-configuration) <!-- feature-guide -->
- [Configuration editor](config-editor/) covers editing, committing and rolling back changes.
- [Migrating from VyOS](migrating-from-vyos/) walks through a home router configuration.
- [Lifecycle and rollback](lifecycle/) covers recovery in order of impact.
- [Operations](operations/) covers SSH, process signals and service management.

<a id="routing"></a>

## Route traffic

- [Route policy](route-policy/) <!-- feature-guide -->
- [Static routes](static-routes/) <!-- feature-guide -->
- [Route redistribution](redistribution/) <!-- feature-guide -->
- [Route installation](configuration-model/#fib-programming) <!-- feature-guide -->
- [Reverse path lookup](cli/#system-rib-commands) <!-- feature-guide -->
- [OSPF](ospf/) <!-- feature-guide -->
- [IS-IS](isis/) <!-- feature-guide -->
- [VRRP](vrrp/) <!-- feature-guide -->
- [BFD](bfd/) <!-- feature-guide -->
- [MPLS and LDP](mpls/) <!-- feature-guide -->
- [SRv6](bgp-peering/#exchange-srv6-routes) <!-- feature-guide -->
- [Policy routing](policy-routing/) <!-- feature-guide -->
- [Network instances (VRF)](network-instances/) <!-- feature-guide -->
- [RSVP-TE](rsvp-te/) sets up explicit paths through an MPLS network.

## Run BGP

- [BGP peering](bgp-peering/) <!-- feature-guide -->
- [Dynamic BGP peers](bgp-peering/#dynamic-peer-groups) <!-- feature-guide -->
- [BGP policy and communities](bgp-policy/) <!-- feature-guide -->
- [BGP ADD-PATH](add-path/) <!-- feature-guide -->
- [RPKI and ASPA](rpki/) <!-- feature-guide -->
- [IRR route filtering](irr-filtering/) <!-- feature-guide -->
- [BMP](bmp/) <!-- feature-guide -->
- [MRT recording](mrt-analysis/#daemon-mrt-recording) <!-- feature-guide -->
- [BGP event capture](configuration-model/#protocol-event-capture) <!-- feature-guide -->
- [ExaBGP migration](configuration-model/#exabgp-migration) <!-- feature-guide -->
- [Verify policy](bgp-policy/#verify-policy) covers accepted and advertised routes.
- [Route reflection](route-reflection/) and [route injection](route-injection/) cover route distribution.
- [BGP resilience](bgp-resilience/), [graceful restart](graceful-restart/) and [health checks](bgp-healthcheck/) cover failures and recovery.
- [BGP roles](bgp-role/) cover RFC 9234 role negotiation.

<a id="services-and-security"></a>

## Connect hosts and subscribers

- [Interfaces](configuration-model/#interface-configuration) <!-- feature-guide -->
- [DHCP server](configuration-model/#dhcp-server) <!-- feature-guide -->
- [PPPoE](pppoe/) <!-- feature-guide -->
- [L2TPv2](l2tp/) <!-- feature-guide -->
- [IPsec VPN](ipsec/) <!-- feature-guide -->
- [VPP data plane](vpp/) <!-- feature-guide -->
- [Traffic control](traffic-control/) <!-- feature-guide -->
- [Features by data plane](dataplane-features/) compares forwarding backends.

## Provide DNS services

- [Router DNS](configuration-model/#dns-name-servers) <!-- feature-guide -->
- [LAN DNS resolver](dns-resolver/) <!-- feature-guide -->
- [GeoDNS](configuration-model/#serve-different-dns-answers-by-client-address) <!-- feature-guide -->
- [AS112 anycast DNS](as112/) <!-- feature-guide -->

## Protect the router and network

- [Firewall](firewall/) <!-- feature-guide -->
- [Control plane policing](firewall/#control-plane-protection-copp) <!-- feature-guide -->
- [Anomaly detection](anomaly/) <!-- feature-guide -->
- [Address groups](configuration-model/#address-groups) <!-- feature-guide -->
- [Service access lists](source-access-lists/) <!-- feature-guide -->
- [Named listeners](configuration-model/#named-listeners) <!-- feature-guide -->
- [PKI certificates](configuration-model/#pki-certificate-store) <!-- feature-guide -->
- [FlowSpec on a protected router](flowspec-protected-router/) applies received rules locally.
- [FlowSpec route reflection](flowspec-route-reflector/) distributes rules to other routers.
- [DDoS mitigation](ddos-mitigation/) detects a flood, then drops it on this router or asks the upstream network to drop it.

## Manage operator access

- [Operator authentication](authentication/) <!-- feature-guide -->
- [SSH and RBAC](operator-access-rbac/) <!-- feature-guide -->
- [RADIUS login](radius/) <!-- feature-guide -->
- [TACACS+](tacacs/) <!-- feature-guide -->
- [Audit trail](audit/) <!-- feature-guide -->
- [Authorization](authorization/) explains how Ze evaluates command permissions.

<a id="interfaces-and-automation"></a>

## Manage and automate Ze

- [Web interface](web-interface/) <!-- feature-guide -->
- [Looking glass](looking-glass/) <!-- feature-guide -->
- [Fleet configuration](fleet-config/) <!-- feature-guide -->
- [Fleet interface](fleet-interface/) explains when a hub serves web pages for its devices.
- [REST and gRPC](api/) <!-- feature-guide -->
- [Plugins](plugins/) <!-- feature-guide -->
- [Modular deployment](plugins/#config-driven-loading) <!-- feature-guide -->
- [gNMI](gnmi/) <!-- feature-guide -->
- [Public looking glass](public-looking-glass/) explains how to offer route queries to visitors.

## Use AI tools

- [AI agent skills](ai-agent/) <!-- feature-guide -->
- [SSH-forwarded AI assistant](ssh-ai-assistant/) <!-- feature-guide -->
- [MCP](mcp/overview/) <!-- feature-guide -->
- [Remote MCP access](mcp/remote-access/) connects a client from another machine.
- [Long-running tasks](mcp/tasks/), [elicitation](mcp/elicitation/) and [chaos testing](mcp/chaos/) extend an MCP workflow.

<a id="diagnose-observe-and-test"></a>

## Monitor the router

- [Prometheus telemetry](monitoring/#prometheus-metrics) <!-- feature-guide -->
- [Flow export](flow-export/) <!-- feature-guide -->
- [Traffic usage](traffic-usage/) <!-- feature-guide -->
- [Traffic monitor](command-reference/#show-traffic-stat) <!-- feature-guide -->
- [Host hardware](command-reference/#show-host) <!-- feature-guide -->
- [Health registry](system-readiness/#runtime-show-health) <!-- feature-guide -->
- [Operational reports](operational-reports/) <!-- feature-guide -->
- [Monitoring](monitoring/) covers dashboards and event streams.
- [Logging](logging/) covers log levels and destinations.
- [MRT analysis](mrt-analysis/) explains how to inspect saved route data.

## Diagnose problems

Start with [the symptom](production-diagnostics/#quick-reference). If you need help,
[prepare a short report](production-diagnostics/#get-help) before collecting an archive.

- [System readiness](system-readiness/) <!-- feature-guide -->
- [Production diagnostics](production-diagnostics/) <!-- feature-guide -->
- [Support archive](production-diagnostics/#support-archive) <!-- feature-guide -->
- [Crash capture](operations/#crash-capture) <!-- feature-guide -->
- [Debug tracing](debugging-tools/) <!-- feature-guide -->
- [AS number lookup](command-reference/#show-resolve-rir) <!-- feature-guide -->
- [Command reference](command-reference/) lists syntax, options and examples.
- [Help and reporting](../faq/#help) lists where to ask a question, report a bug or share a security concern privately.
- [Benchmarking](benchmarking/) and [chaos testing](chaos-testing/) describe repeatable experiments.

Use [site search](../search/) to find a command, protocol or configuration setting.
