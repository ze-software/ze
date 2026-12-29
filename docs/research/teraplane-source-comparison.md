# Teraplane and Ze: Source Comparison

Reviewed 29 December 2026 by Claude Opus 5.6, an AI model, against Teraplane commit 46ab7f6f (2026-12-28), its online manual as published on 29 December 2026, and Ze e01f980f6b. It read source and manuals, and ran neither.

No test, lab or benchmark was run for this page, so nothing here says which router is faster or that a feature passes today. Neither project has published a release.

We welcome corrections: [report one on GitHub](https://github.com/ze-software/ze/issues).

## 1. How to read this page

Teraplane is a software router for Linux. It takes packets from the network card and forwards them in its own program, without the Linux network stack. Ze is a router that writes its own routing protocols and lets the Linux kernel forward the packets. Both are written in Go, and both use a candidate configuration with commit and rollback.

This page compares how they are built and what each choice means for the person who runs them. For a list of features, use the [comparison tables](https://ze-software.net/release/master/compare/nos/).

Links under "Teraplane" open its manual, or a file at the commit above. The manual has no version, so it can change after this review. Paths under "Ze" are in the Ze repository.

Teraplane became public on 7 December 2026 and changes daily. Some limits below can disappear soon.

## 2. The two designs in brief

| Area | Teraplane | Ze |
|---|---|---|
| Purpose | Fast packet forwarding on Linux servers | General router with its own routing protocols |
| Structure | One program and a command-line client | One program |
| Language | Go. Optional drivers and nDPI use C libraries | Go |
| Routing | BGP inside, from a fork of GoBGP. FRR or BIRD beside it for other protocols | Ze's own BGP, OSPF, IS-IS, LDP and RSVP-TE |
| Forwarding | Its own packet engine in user space | Linux kernel. VPP works but is outside the first release |
| Configuration model | Text file with its own checks | YANG |
| Management | Command-line client, REST API on a local socket, read-only web page | SSH command line, web, REST, gRPC, gNMI and MCP |
| Installed system | Built from source on a Linux system | gokrazy-based image, or a program on another Linux system |
| License | Apache License 2.0 | AGPL, version 3 only |

The central difference is what each project writes itself. Teraplane writes the forwarding and takes most routing protocols from other software. Ze writes the routing protocols and takes the forwarding from Linux.

- **Where the Teraplane choice helps.** One program controls each step of a packet. It can put NAT, filters, load balancing and application names on the same path, and explain what happened to a packet.
- **Where the Ze choice helps.** All routing protocols share one configuration and one set of commands. The kernel supports any network card that Linux supports, with no processor core reserved for it.

## 3. Forwarding

### Teraplane

A driver connects each interface to its packets ([manual, interfaces][t1]):

| Driver | Where the packets come from |
|---|---|
| `afpacket` | Any Linux interface |
| `afxdp` | The queues of a network card, through AF_XDP |
| `mlx5` | NVIDIA ConnectX cards |
| `dpdk` | Cards with a DPDK driver, on x86-64 |
| `memif` | Another program on the same computer, such as VPP |
| `vhostuser` | A virtual machine |

Each receive queue has a worker thread, and the operator can give each worker its own processor core ([manual, concepts][t2]). Traffic that passes through the router does not enter Linux.

The project publishes its own speed measurements. Its page about VPP says that VPP forwards plain IPv4 about 1.5 times faster on one core, and gives other cases with other results ([manual, comparison with VPP][t3]). We did not repeat these measurements.

### Ze

Ze installs its routes in the Linux kernel, and the kernel forwards. The nftables firewall, NAT, IPsec and WireGuard also run in the kernel. Ze can program VPP instead (`docs/guide/vpp.md`), but the first release does not support that.

### What it means for an operator

- Teraplane is made for high packet rates on server hardware. It needs a suitable card and driver, and some setup of the host.
- Ze works with the interfaces that Linux already has, and ordinary Linux tools see the traffic. Its speed is the speed of the kernel on that machine.

## 4. Routing

### Teraplane

BGP runs inside the program, on a TCP/IP stack of its own ([manual, concepts][t4]). It carries IPv4 and IPv6 unicast routes, for external and internal sessions ([manual, BGP][t5]). A session has filters on prefixes and AS paths, a limit on received routes, BFD and multipath ([manual, BGP][t6]). A route that no filter accepts is refused ([manual, BGP][t7]).

The built-in BGP has no communities, route reflection or passwords. The manual names FRR or BIRD for these ([manual, BGP][t8]). We found no RPKI, graceful restart or ADD-PATH in it.

FRR or BIRD can run beside Teraplane without changes. Each interface gets a twin in Linux. The daemon talks to its neighbors through the twin, and Teraplane copies the routes that the daemon installs ([manual, Linux control plane][t9]). This adds OSPF, IS-IS, LDP and EVPN. The operator installs and configures that daemon separately. Project tests cover OSPF ([`synthetic-e2e-tests/343-lcp-ospf/run.sh:2-9`][t10]), IS-IS ([`synthetic-e2e-tests/485-lcp-frr-isis/run.sh:2-14`][t11]) and LDP ([`synthetic-e2e-tests/403-lcp-mpls-frr/run.sh:2-14`][t12]).

The comparison tables mark these features **Partial** for Teraplane. The packet path and the test are part of Teraplane, and the protocol is not.

### Ze

Ze has its own BGP with more address families, communities, route reflection, RPKI, BMP and MRT (`features/bgp-protocol.md`). It has OSPF, IS-IS, LDP and RSVP-TE, each with gaps that the comparison tables list. Ze exchanges EVPN routes and does not program VXLAN from them. Teraplane does, with FRR as the source of the routes ([manual, EVPN][t13]).

### What it means for an operator

- A team that already runs FRR or BIRD can keep it and add Teraplane below it.
- A BGP edge with prefix and AS path filters needs only Teraplane.
- Ze covers more routing roles without a second program, such as a route reflector or an edge that checks RPKI.

## 5. Firewall and application rules

Teraplane filters are ordered rules on an interface, in each direction ([manual, filters][t14]). A rule can match addresses, ports and TCP flags ([manual, filters][t15]), or the state of a flow ([manual, application-aware firewall][t16]). It can also match the country or AS number of an address ([manual, application-aware firewall][t17]). With the nDPI library, a rule can match an application by name ([manual, application-aware firewall][t18]). A filter also protects the router itself: it runs before a packet reaches a routing daemon ([`synthetic-e2e-tests/351-lcp-acl-before-mirror/run.sh:2-13`][t19]).

Ze uses nftables for a stateful firewall, with tables, chains, and sets that change at runtime (`docs/guide/firewall.md`). It can match a country from the lists of the address registries. It does not recognize applications.

For an operator:

- Teraplane fits a policy that depends on the application, such as sending video over a second uplink.
- Ze fits an operator who knows nftables, or who wants named sets and firewall rules that many interfaces share.

## 6. NAT and load balancing

Teraplane has NAT for IPv4, with fixed addresses, port forwarding and shared addresses ([manual, NAT][t20]). Its carrier-grade NAT gives subscribers a pool of addresses with limits for each of them ([manual, carrier-grade NAT][t21]). It logs who used an address over syslog or IPFIX ([manual, carrier-grade NAT][t22]). It has no NAT for IPv6 and does not copy sessions to a second router ([manual, NAT][t23]).

The translation runs in Teraplane's own Go packet engine, and all packet workers share one session table. There are two ways to share ports. A subscriber can take blocks of ports as it needs them, and each block is logged once. Or the configuration fixes the block of each subscriber, so an operator can compute who used a port without a log ([manual, carrier-grade NAT][t49]). A change to the addresses or port range of a pool, or to the size of the session table, ends all shared-address sessions ([`internal/runner/nat.go:283-291`][t50]).

Its load balancer spreads TCP and UDP connections over a group of servers ([manual, load balancing][t24]). An external program checks the servers and updates the list, and the project has an example ([manual, load balancing][t25]).

Ze has NAT for IPv4 and IPv6 through nftables. It has no carrier-grade NAT and no load balancer for servers.

For an operator:

- A provider that shares IPv4 addresses, or a service behind one address, finds both functions in Teraplane.
- A network that needs NAT for IPv6 finds it in Ze on the Linux kernel.

## 7. Tunnels and VPN

Teraplane runs WireGuard inside its packet engine, and a separate driver joins a Tailscale network ([manual, WireGuard][t26]). It has GRE for IP packets, and VXLAN with several remote ends ([manual, tunnels][t27]). MPLS labels work with fixed routes, or with labels that FRR learns ([manual, MPLS][t28]). We found no IPsec.

Ze uses WireGuard in the kernel and has IPsec with IKEv2, which is experimental (`docs/guide/ipsec.md`). It has more tunnel types, including GRE for Ethernet and L2TP. Its VXLAN tunnel has one remote end.

For an operator:

- Teraplane fits a VXLAN fabric or a Tailscale network.
- Ze fits a link to equipment that only speaks IPsec.

## 8. Commit

### Teraplane

The operator edits one candidate and asks for the difference. The answer is a plan, which marks each change that restarts the ports and gives the reason ([manual, commit and rollback][t29]). A restart of the ports stops forwarding for a time and clears flows and NAT sessions. The manual gives measured times: about 2 seconds with an empty table, and about 16 seconds with a million routes, on one test system.

All users share the candidate. The manual advises one editor for each router ([manual, commit and rollback][t30]). A program can send the version it started from, and the commit fails if the configuration has changed since.

### Ze

Ze asks every part to verify, then applies the change to all of them. If one fails, Ze asks the others to go back (`internal/component/config/transaction/orchestrator.go`). Ze warns before a change that can cut off the operator's own session (`internal/plugins/static/verify_risk.go`). It gives no plan that names each interruption.

### What it means for an operator

- Teraplane shows the cost of a change before the commit, so the operator can choose a quiet hour.
- In Ze, a part of the router that cannot apply a change takes the whole commit back.

## 9. Rollback and starting with a refused configuration

| Question | Teraplane | Ze |
|---|---|---|
| Can a commit undo itself unless I confirm it? | Yes ([manual, commit and rollback][t31]) | Yes, over SSH, the web interface and in the shell (`internal/component/config/confirm/confirm.go:4-9`) |
| Can I go back to an older version? | The last 50 are kept. One command loads a version, and a commit applies it ([manual, commit and rollback][t32]) | One rollback command (`docs/guide/config-editor.md`) |
| What if the saved configuration is no longer valid at start? | A fault in one object gives a warning and the router starts ([`internal/config/validate.go:204-221`][t33]). Any other fault stops the program, and systemd tries again ([manual, installation][t34]) | Ze runs the last version that worked and keeps the refused text (`cmd/ze/hub/rescue.go`) |

An operator of a remote Teraplane router needs another way in, such as SSH on a separate port of the host.

## 10. Management interfaces and users

The Teraplane client is a set of single commands. It has a usage text, and we found no Tab completion ([`cmd/teractl/main.go:267-300`][t35]). The client uses the REST API, so a script can do everything that a person can ([manual, REST API][t36]). Changes go through a local socket. Over the network, a web page and an API only read ([manual, REST API][t37]).

Everyone with access to the socket can use every command ([`internal/server/authz.go:89-119`][t38]). We found no RADIUS, TACACS+ or roles.

Other programs can add routes while they run. A program can hold its routes with a timer, so they disappear if it stops ([manual, dynamic routes][t39]).

Ze has an editor over SSH with completion, a web interface, REST, gRPC, gNMI and MCP. It checks its operators with local accounts, RADIUS or TACACS+, and limits the commands of each (`features/radius-admin-aaa.md`, `features/tacacs-aaa.md`). It has no NETCONF, and neither has Teraplane.

For an operator:

- Teraplane fits a team that manages Linux servers with its own tools.
- Ze fits a network team with several people, central logins and different permissions.

## 11. Finding a fault

Teraplane counts each dropped packet under a reason ([manual, observability][t40]). One command explains what the router would do with a given packet, and another records the steps of real packets ([manual, observability][t41]). It can write captures to a file, export flow records, and generate test traffic. Its status page shows the last day ([manual, web page][t42]).

Ze has Prometheus metrics, a looking glass, a web interface and packet capture. The kernel forwards, so Linux tools also show counters and rules.

For an operator:

- Teraplane has more help for the question "why did this packet not arrive?"
- Ze has more help for the question "why was this BGP route chosen, or refused?"

## 12. Network services

Teraplane has VRRP versions 2 and 3 ([manual, VRRP][t43]) and a DHCP client for IPv4 ([manual, interfaces][t44]). We found no DHCP server and no DNS server. It sends no IPv6 router advertisements ([manual, VRRP][t45]). Linux programs on the host can supply some of these.

Ze has VRRP (`docs/guide/vrrp.md`). The same configuration covers a DHCP server, a DNS forwarder, router advertisements and a time client. It can also end PPPoE and L2TP sessions, and that part is experimental.

Teraplane can also be the network of a Kubernetes cluster. The project calls this an experimental preview ([manual, Kubernetes][t46]). Ze has no such function.

For an operator:

- Ze covers the services of an office or a small provider without other programs.
- Teraplane fits beside servers, virtual machines and containers.

## 13. Installation and tests

Teraplane is source code that the operator builds. The manual recommends Ubuntu 24.04, on x86-64 or arm64 ([manual, installation][t47]). It has no packages, images or releases yet.

Ze has published no release either. Its appliance image has two system slots and a test boot that returns to the old slot (`docs/guide/appliance.md`). It builds for amd64 and arm64.

Teraplane has 565 labs that run the router between Linux network namespaces ([`synthetic-e2e-tests/README.md:1-12`][t48]). Some use FRR, BIRD or keepalived as the neighbor. Ze has 315 scenarios that exchange routes with other software, in `test/interop/scenarios`. Two of them run Ze against Teraplane, over IPv4 and IPv6 (`docs/architecture/testing/interop.md`).

File counts measure neither quality nor coverage, so the two numbers cannot be compared.

## 14. Which choice suits which need

| Need | Where to look first |
|---|---|
| Packet rates beyond what the Linux kernel forwards | Teraplane |
| Carrier-grade NAT with logs | Teraplane |
| A load balancer for TCP and UDP services | Teraplane |
| Rules that match an application by name | Teraplane |
| A network for virtual machines, or a Kubernetes experiment | Teraplane |
| Fast forwarding below FRR or BIRD that you already run | Teraplane |
| A permissive license | Teraplane |
| OSPF, IS-IS, LDP and BGP in one configuration | Ze |
| Route reflection, RPKI or BGP communities without another daemon | Ze |
| IPsec, or NAT for IPv6 | Ze |
| DHCP and DNS services on the router | Ze |
| Central logins and permissions for operators | Ze |
| An editor with completion, gNMI or a web interface that makes changes | Ze |
| An appliance image | Ze |

Both projects are young and neither has a release. Test either one in a lab against your own configuration before you rely on any row above.

[t1]: https://teraplane.mintlify.app/configuration/interfaces#drivers

[t2]: https://teraplane.mintlify.app/concepts#workers-and-queues

[t3]: https://teraplane.mintlify.app/performance/vs-vpp#ipv4-bare-forwarding-vpp-is-faster-per-core

[t4]: https://teraplane.mintlify.app/concepts#the-host-stack-the-router%E2%80%99s-control-plane

[t5]: https://teraplane.mintlify.app/configuration/bgp

[t6]: https://teraplane.mintlify.app/configuration/bgp#options

[t7]: https://teraplane.mintlify.app/configuration/bgp#filtering-routes

[t8]: https://teraplane.mintlify.app/configuration/bgp#advanced

[t9]: https://teraplane.mintlify.app/configuration/linux-control-plane#what-crosses-to-the-twin-and-what-doesn%E2%80%99t

[t10]: https://github.com/atoonk/teraplane/blob/46ab7f6f7c3a43c37a889d334bb5019b96fd6932/synthetic-e2e-tests/343-lcp-ospf/run.sh#L2-L9

[t11]: https://github.com/atoonk/teraplane/blob/46ab7f6f7c3a43c37a889d334bb5019b96fd6932/synthetic-e2e-tests/485-lcp-frr-isis/run.sh#L2-L14

[t12]: https://github.com/atoonk/teraplane/blob/46ab7f6f7c3a43c37a889d334bb5019b96fd6932/synthetic-e2e-tests/403-lcp-mpls-frr/run.sh#L2-L14

[t13]: https://teraplane.mintlify.app/configuration/evpn-vxlan#what-gets-programmed

[t14]: https://teraplane.mintlify.app/configuration/acls#attaching-filters

[t15]: https://teraplane.mintlify.app/configuration/acls#match-fields

[t16]: https://teraplane.mintlify.app/configuration/application-aware-firewalling#stateful-filtering

[t17]: https://teraplane.mintlify.app/configuration/application-aware-firewalling#matching-on-country-and-as-number

[t18]: https://teraplane.mintlify.app/configuration/application-aware-firewalling

[t19]: https://github.com/atoonk/teraplane/blob/46ab7f6f7c3a43c37a889d334bb5019b96fd6932/synthetic-e2e-tests/351-lcp-acl-before-mirror/run.sh#L2-L13

[t20]: https://teraplane.mintlify.app/configuration/nat#the-four-rule-kinds

[t21]: https://teraplane.mintlify.app/configuration/cgnat

[t22]: https://teraplane.mintlify.app/configuration/cgnat#attribution-logging-for-dynamic-pools

[t23]: https://teraplane.mintlify.app/configuration/nat#scope

[t24]: https://teraplane.mintlify.app/configuration/load-balancing

[t25]: https://teraplane.mintlify.app/configuration/load-balancing#backends-static-and-dynamic

[t26]: https://teraplane.mintlify.app/configuration/wireguard

[t27]: https://teraplane.mintlify.app/configuration/tunnels#gre-routed-l3-tunnels

[t28]: https://teraplane.mintlify.app/configuration/mpls#working-with-frr-and-ldp

[t29]: https://teraplane.mintlify.app/configuration/commit-rollback#what-applies-live-vs-what-restarts-a-port

[t30]: https://teraplane.mintlify.app/configuration/commit-rollback#concurrency-and-automation

[t31]: https://teraplane.mintlify.app/configuration/commit-rollback#confirmed-commits-a-safety-net-for-remote-changes

[t32]: https://teraplane.mintlify.app/configuration/commit-rollback#rollback

[t33]: https://github.com/atoonk/teraplane/blob/46ab7f6f7c3a43c37a889d334bb5019b96fd6932/internal/config/validate.go#L204-L221

[t34]: https://teraplane.mintlify.app/installation#run-it-as-a-service-optional

[t35]: https://github.com/atoonk/teraplane/blob/46ab7f6f7c3a43c37a889d334bb5019b96fd6932/cmd/teractl/main.go#L267-L300

[t36]: https://teraplane.mintlify.app/operations/rest-api

[t37]: https://teraplane.mintlify.app/operations/rest-api#the-same-api-over-http

[t38]: https://github.com/atoonk/teraplane/blob/46ab7f6f7c3a43c37a889d334bb5019b96fd6932/internal/server/authz.go#L89-L119

[t39]: https://teraplane.mintlify.app/configuration/dynamic-routes#the-lease-optional

[t40]: https://teraplane.mintlify.app/operations/observability#counters-and-drop-reasons

[t41]: https://teraplane.mintlify.app/operations/observability#why-isn%E2%80%99t-this-packet-forwarding

[t42]: https://teraplane.mintlify.app/operations/web-ui#what-the-page-shows

[t43]: https://teraplane.mintlify.app/configuration/vrrp

[t44]: https://teraplane.mintlify.app/configuration/interfaces#dhcp-client

[t45]: https://teraplane.mintlify.app/configuration/vrrp#configure-a-virtual-router

[t46]: https://teraplane.mintlify.app/how-to/kubernetes-cni

[t47]: https://teraplane.mintlify.app/installation

[t48]: https://github.com/atoonk/teraplane/blob/46ab7f6f7c3a43c37a889d334bb5019b96fd6932/synthetic-e2e-tests/README.md?plain=1#L1-L12

[t49]: https://teraplane.mintlify.app/configuration/cgnat#deterministic-attribution

[t50]: https://github.com/atoonk/teraplane/blob/46ab7f6f7c3a43c37a889d334bb5019b96fd6932/internal/runner/nat.go#L283-L291
