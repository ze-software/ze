# Documentation

Explore the [feature catalogue](https://ze-software.net/release/master/features/) or follow a [guide](https://ze-software.net/release/master/guides/) to configure Ze. Use the [reference](https://ze-software.net/release/master/reference/) to look up a command or setting. If something goes wrong, [start with the symptom](https://ze-software.net/release/master/guides/production-diagnostics/#quick-reference) or [ask for help](https://ze-software.net/release/master/faq/#help).

**Start**

## Get Ze running

Guides that take you from a blank shell to a working setup.

- [Quickstart build Ze on Linux and verify that two local BGP peers exchange routes](https://ze-software.net/release/master/guides/quickstart/)
- [Install Ze daemon install or bootable appliance](https://ze-software.net/release/master/guides/ze-install/)
- [Build on Ubuntu compile, install, initialize the store, start SSH](https://ze-software.net/release/master/guides/ubuntu-build-install/)
- [Configuration model interfaces, services, routing and policy](https://ze-software.net/release/master/guides/configuration-model/)
- [Configuration editor review a diff, commit changes and roll back](https://ze-software.net/release/master/guides/config-editor/)
- [CLI tour interactive, one-shot, pipes, and runtime control](https://ze-software.net/release/master/guides/cli/)
- [Lifecycle and rollback reload, restart, archive, update, and recover](https://ze-software.net/release/master/guides/lifecycle/)

**Operate**

## Do a specific job

Task-oriented guides for protocol setup, access services, migration, and diagnostics.

- [ExaBGP migration convert an existing config and process scripts](https://ze-software.net/release/master/use-cases/exabgp-migration/)
- [SSH and RBAC local users, profiles, and operator access](https://ze-software.net/release/master/guides/operator-access-rbac/)
- [RADIUS operator login authenticate SSH, web, gNMI and looking glass users](https://ze-software.net/release/master/guides/radius/)
- [FlowSpec route reflector reflect FlowSpec routes to iBGP clients](https://ze-software.net/release/master/guides/flowspec-route-reflector/)
- [FlowSpec protected router turn FlowSpec into nftables protection](https://ze-software.net/release/master/guides/flowspec-protected-router/)
- [DDoS mitigation detect floods and respond locally or upstream](https://ze-software.net/release/master/guides/ddos-mitigation/)
- [Anomaly detection baseline source behavior and respond shadow-first](https://ze-software.net/release/master/guides/anomaly/)
- [Looking glass publish read-only BGP visibility](https://ze-software.net/release/master/guides/public-looking-glass/)
- [Firewall filter traffic with packet rules](https://ze-software.net/release/master/guides/firewall/)
- [Policy routing choose a routing table or next hop for matching traffic](https://ze-software.net/release/master/guides/policy-routing/)
- [OSPF configure OSPFv2 or OSPFv3 and check neighbors](https://ze-software.net/release/master/guides/ospf/)
- [IS-IS configure interfaces and check adjacencies](https://ze-software.net/release/master/guides/isis/)
- [Static routes set a next hop and verify the route](https://ze-software.net/release/master/guides/static-routes/)
- [BFD detect forwarding failures and check a session on a live link](https://ze-software.net/release/master/guides/bfd/)
- [MPLS label switching with LDP and RSVP-TE](https://ze-software.net/release/master/guides/mpls/)
- [SRv6 exchange service routes and check SID reachability](https://ze-software.net/release/master/guides/bgp-peering/#exchange-srv6-routes)
- [Traffic control shape, queue, and prioritize egress traffic](https://ze-software.net/release/master/guides/traffic-control/)
- [PPPoE configure an access concentrator and authenticate subscribers](https://ze-software.net/release/master/guides/pppoe/)
- [L2TP configure tunnels and inspect subscriber sessions](https://ze-software.net/release/master/guides/l2tp/)
- [Native IPsec configure IKEv2 initiator and responder tunnels](https://ze-software.net/release/master/guides/ipsec/)
- [Monitoring flow export, MRT, and operational checks](https://ze-software.net/release/master/guides/monitoring/)
- [Production diagnostics investigate a failed session, a missing route or an unreachable service](https://ze-software.net/release/master/guides/production-diagnostics/)
- [Debugging tools trace netlink events, capture packets, and inspect state](https://ze-software.net/release/master/guides/debugging-tools/)
- [BGP peering groups, families, capabilities, and verification](https://ze-software.net/release/master/guides/bgp-peering/)
- [BGP policy import, export, validation, and redistribution](https://ze-software.net/release/master/guides/bgp-policy/)
- [BGP resilience refresh, GR, persistence, reflection, and multipath](https://ze-software.net/release/master/guides/bgp-resilience/)
- [Fleet management hub, managed clients, cached config, and reconnect](https://ze-software.net/release/master/guides/fleet-config/)

**Automate**

## Use and extend Ze's interfaces

Management APIs, browser and public interfaces, and the plugin SDK.

- [REST and gRPC authentication, commands, config sessions, and streaming](https://ze-software.net/release/master/guides/api/)
- [gNMI Capabilities, Get, Set, Subscribe, TLS, and metrics](https://ze-software.net/release/master/guides/gnmi/)
- [Web interface workbench, editing, commands, and live updates](https://ze-software.net/release/master/guides/web-interface/)
- [Looking Glass routes, topology, Birdwatcher API, and security](https://ze-software.net/release/master/guides/looking-glass/)
- [MCP connect an external AI client to Ze and discover its tools](https://ze-software.net/release/master/guides/mcp/overview/)
- [SSH AI assistant ask questions in the CLI using the model connection on your laptop](https://ze-software.net/release/master/guides/ssh-ai-assistant/)
- [Write your first plugin run and modify a Python command, then explore the SDK, protocol, YANG, handlers and tests](https://ze-software.net/release/master/developers/plugins/#run-the-python-example)

**Reference**

## Look up generated facts

Information-oriented pages generated from live data where possible.

- [Features capabilities by category and maturity](https://ze-software.net/release/master/features/)
- [Feature status maturity record and recorded evidence](https://ze-software.net/release/master/reference/feature-status/)
- [CLI reference all generated commands in one place](https://ze-software.net/release/master/reference/cli/)
- [Configuration reference the whole config as a searchable tree](https://ze-software.net/release/master/reference/configuration/)
- [Command equivalents Ze syntax across Junos, IOS XR, SR OS, and VyOS](https://ze-software.net/release/master/reference/command-equivalents/)
- [RFC status implemented RFCs, partial support, and remaining gaps](https://ze-software.net/release/master/reference/rfcs/)
- [Plugin catalog runtime plugins, dependencies, and config roots](https://ze-software.net/release/master/reference/plugins/)
- [Glossary routing, policy, configuration, and testing terms](https://ze-software.net/release/master/reference/glossary/)
- [Deprecated options removed syntax and its replacements](https://ze-software.net/release/master/reference/deprecations/)
- [Dependencies direct Go packages and why they exist](https://ze-software.net/release/master/reference/dependencies/)

**Design**

## Understand the system

Explanations of architecture, comparisons, performance, labs, and deployment examples.

- [Architecture engine, configuration, plugins, and management interfaces](https://ze-software.net/release/master/architecture/)
- [Route selection how Ze picks the best path, step by step](https://ze-software.net/release/master/architecture/route-selection/)
- [Compare Ze against BIRD, FRR, GoBGP, and others](https://ze-software.net/release/master/compare/)
- [Performance measured BGP benchmarks and methodology](https://ze-software.net/release/master/performance/)
- [VPP deployment reference startup.conf, NIC and LCP. VPP is experimental and unsupported in the first release.](https://ze-software.net/release/master/architecture/vpp-deployment/)
- [Labs and usage examples tests with other routers and deployment examples](https://ze-software.net/release/master/labs/)
- [Chaos testing deterministic faults, properties, replay, and shrink](https://ze-software.net/release/master/guides/chaos-testing/)
- [IXP route server member policy, validation, and replay checks](https://ze-software.net/release/master/use-cases/route-server/)
- [Transit edge with RPKI dual transit, origin validation, and failover](https://ze-software.net/release/master/use-cases/transit-edge-rpki/)
- [FlowSpec injection authorized, atomic, and reversible route control](https://ze-software.net/release/master/use-cases/flowspec-injection/)

**Community**

## Keep up and contribute

Project context for people deciding whether to try Ze or help shape it.

- [Why Ze what makes Ze different and who it is for](https://ze-software.net/project/why-ze/)
- [Roadmap the path to the first release](https://ze-software.net/project/roadmap/)
- [Changes what shipped, update by update](https://ze-software.net/project/changes/)
- [Blog longer notes behind the work](https://ze-software.net/blog/)
- [FAQ answers before you commit time](https://ze-software.net/release/master/faq/)
- [Contribute code, bug reports, and interop results](https://ze-software.net/contribute/)
- [Developer setup build, test, and debug the Ze source tree](https://ze-software.net/release/master/contribute/developer-setup/)
- [RFC implementation guide how a new RFC gets built and proven](https://ze-software.net/release/master/contribute/rfc-implementation-guide/)
- [Documentation testing keep docs honest with tested command output](https://ze-software.net/release/master/contribute/documentation-testing/)
- [Project history how ExaBGP's programmable model grew into Ze](https://ze-software.net/project/history/)
- [Contributor testing choose tests for your change and run them locally](https://ze-software.net/release/master/contribute/testing/)
