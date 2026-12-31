---
category: platform
topic: architecture-and-performance
title: Ze is one year old
date: 2026-12-31
author: Thomas Mangin
description: A snapshot of what Ze can do at the end of its first year, from BGP, OSPF and MPLS to forwarding with the Linux kernel or VPP, broadband access, VPN, firewall and router management, with what has been tested and what is still missing.

deck: What started as a new ExaBGP is now a router operating system. This is what it can do at the end of 2026.

image: assets/meet-ze.webp
image-alt: Zeledon, the blue and green bird which is the mascot of Ze, beside the words: an operating system for routers, built by an operator, for operators.
---

**[Watch the film: Meet Ze, in less than five minutes](https://www.youtube.com/watch?v=fHR7_jaz3ew)**

Ze had its first birthday this month. It started as a rewrite of ExaBGP, a program which speaks BGP and leaves the forwarding of packets to others. On 7 December, a mini PC running Ze [connected my laptop to the Internet](../testing-ze-on-my-home-router/) over a real broadband line, on the first try.

We made a film for the occasion, presented by Zeledon, our mascot. It lasts less than five minutes, so it leaves a lot out. This article is the longer answer: what the software contains after one year.

*This article was drafted with Claude from the feature catalogue and the test records of the project. The conclusions are mine. Zeledon's voice in the film is synthetic.*

I do not believe I could have covered this much ground in a year without AI. I have already written about [how we work with it](../a-year-of-building-ze-with-ai/), so the rest of this page is about the router.

## Routing

BGP is where Ze comes from and it is still the largest part. Beyond IPv4 and IPv6 unicast, it carries VPN routes, labelled routes, EVPN, FlowSpec, SR Policy and BGP-LS. It can be a route reflector, or a route server for an Internet exchange which accepts its members without listing each one. ADD-PATH, graceful restart, long-lived graceful restart, BGP roles and route aggregation are there too, and BMP and MRT let you record or export what the router sees.

For the inside of a network, Ze has its own OSPFv2, OSPFv3 and IS-IS. OSPF supports multiple areas, stub and NSSA areas, virtual links, authentication and graceful restart. It also computes backup paths with LFA and TI-LFA, which only the VPP data plane uses for forwarding today. IS-IS runs Level 1 and Level 2, for IPv4 and IPv6. BFD detects a broken path before the routing protocols do, and static routes can follow it.

All the protocols feed one routing table, and one set of policies decides what enters it and what is passed from one protocol to another.

## MPLS, segment routing and virtual networks

Ze can push, swap and pop MPLS labels. LDP distributes them, and RSVP-TE reserves bandwidth along a path, with fast reroute when a link fails. Segment routing works over MPLS with OSPF, and over IPv6 with SRv6.

A router can be split into network instances, which other vendors call VRFs. Each instance has its own routing table, so two customers can use the same addresses on the same router. Static routes, unicast BGP, OSPF and IS-IS all run inside an instance, routes can be leaked between instances, and Ze can act as the provider edge router of an L3VPN.

## Forwarding with the Linux kernel or VPP

Ze can forward packets in two ways, and one setting selects which. The Linux kernel is the default. The other is [VPP](../../guides/vpp/), the packet processor of the FD.io project, which takes the network cards away from the kernel and handles packets in batches. It exists for the cases where the kernel can not keep up, such as an edge router or a busy broadband gateway.

Supporting VPP meant much more than sending it routes. Ze starts VPP, gives it the network cards, watches it and recovers when it stops. BGP and SSH continue to work on the interfaces VPP owns. On VPP, Ze can also program:

- VLANs, bonds, bridges, and GRE, VXLAN and WireGuard tunnels
- MPLS labels, SRv6 and network instances
- firewall rules, NAT and traffic policing
- IPsec, VRRP and PPPoE subscriber sessions

The first release will support both the kernel and VPP, and much of our work in the last two weeks went into VPP. The nightly builds do not contain the VPP program itself yet. The two are not equal yet. L2TP, policy routing, packet sampling, the PPPoE client and the DHCP client for IPv4 only work with the kernel, and PPPoE subscribers on VPP are not rate limited. Ze refuses at commit a setting the selected data plane does not support. We have not measured the speed of Ze with VPP, so I will not give a figure. The guide has a [full list by data plane](../../guides/dataplane-features/).

## The edge of the network

Ze validates the origin of routes with RPKI, and can check their path with ASPA. It can build the import filter of each customer from the IRR, and refuse the prefixes that customer has not registered. Without an import policy, it accepts no route from an external neighbour.

Against attacks, a customer can ask for its traffic to be dropped with the BLACKHOLE community. FlowSpec rules received over BGP become firewall rules. Ze can also detect a volumetric attack by itself. It only raises an alert by default. Once you allow it, it can block the attack locally, when forwarding with the kernel, or announce a FlowSpec rule upstream. A separate detector learns the normal behaviour of each address and reports what looks unusual. The BGP ports of the router itself can be protected with a limit on new connections.

## Broadband and home

For an ISP, Ze can terminate subscribers over PPPoE and L2TP, as LAC or LNS. RADIUS authenticates them and does the accounting, sessions can be shaped when forwarding with the kernel, and the quality of each line is recorded.

At the other end of the line, it can be the home router: a PPPoE client, IPv6 with prefix delegation, a DHCP server, a DNS resolver and router advertisements. VRRP lets a second router take over the gateway address. Ze can also run containers beside the routing.

Ze has its own authoritative DNS services too: GeoDNS, which answers according to where the client is, and an AS112 node, which announces its addresses over BGP only while the service is healthy.

## VPN, firewall and traffic

IPsec uses our own IKEv2 implementation, with pre-shared keys, certificates or EAP, for tunnels between sites and for remote users. WireGuard, GRE, VXLAN and IPIP tunnels are available as well. As finding the right MTU for a tunnel is always a pain, `show mtu` measures it and gives the command to correct it.

The firewall filters packets and does NAT, with named groups of addresses which can be reused across the configuration. Policy routing, traffic shaping and connection tracking are part of the same configuration.

## Running the router

One configuration covers everything above. It can be edited over SSH, in a web interface, or by a program using REST, gRPC or gNMI. A commit can be confirmed, so Ze puts the previous configuration back if you lose access. `ze doctor` looks for problems before you start the router, and tells you how to fix them.

Operators can log in with local accounts, RADIUS or TACACS+, with a profile limiting what each one can do. Prometheus metrics, sFlow, NetFlow and IPFIX export, packet capture and a looking glass cover the monitoring. A hub can distribute the configuration of several routers and follow their health, although this is planned for after the first release.

An AI agent can query the router over MCP. There is also an assistant for routers without Internet access: the model stays on your laptop, and the assistant reaches it through your SSH session.

Ze installs on an existing Linux machine, runs in Docker, or becomes the operating system of the router, with its own kernel and a read-only system. ExaBGP users can convert their configuration and keep their existing scripts.

## The bugs we found in other projects

A test which runs Ze also runs everything beneath it: the Go runtime, the libraries we use, and VPP or the Linux kernel. We test against other implementations as well, and they go through the same scenarios. So this year our tests and reviews found bugs in our own code, and also in our dependencies and in the programs we test with.

I see it as evidence of how deep the testing goes. A shallow test does not reach a fault in the Go runtime. This evidence does not rest on my word either, as the maintainers of each project reviewed the fix and accepted it:

| Project | What was wrong | Fix |
|---|---|---|
| VPP | Its list of PPPoE sessions could not be decoded by the program asking for it | [8ecf097](https://github.com/FDio/vpp/commit/8ecf097db9) |
| VPP | PPPoE sessions on a VLAN were reported without the MAC address of the router | [f8dedf1](https://github.com/FDio/vpp/commit/f8dedf16d6) |
| Go | A program built with the race detector could hang or crash when asked for its state | [golang/go#83101](https://github.com/golang/go/issues/83101) |
| goyang, the YANG library of OpenConfig | Enumerations with negative values were numbered wrongly | [goyang#317](https://github.com/openconfig/goyang/pull/317) |
| go-l2tp | Its `kl2tpd` daemon crashed when many sessions came up at once | [go-l2tp#11](https://github.com/katalix/go-l2tp/pull/11) |
| gokrazy | The updater did not close its connections | [updater#5](https://github.com/gokrazy/updater/pull/5) |

Others are reported and still open: the position of the cursor in [Charm's text input](https://github.com/charmbracelet/bubbles/issues/1001), three IPsec bugs in the Go [netlink library](https://github.com/vishvananda/netlink/issues/1213), the way [StayRTR](https://github.com/bgp/stayrtr/pull/187) closes a session, and a [second one in goyang](https://github.com/openconfig/goyang/pull/318). When Ze needs a fix before the library has it, we carry it as a [public patch](https://github.com/ze-software/ze/tree/main/internal/le/vendorpatch/patches).

I am grateful to the maintainers who took the time to review these. Ze would not exist without their work.

## What has been tested, and what is missing

All of this is a lot of code for one year, and a feature being present does not make it ready. We have written about 500 interoperability scenarios, most of them against other programs. These are the main results so far:

| Area | Tested with |
|---|---|
| BGP | FRR, BIRD, GoBGP |
| OSPF, IS-IS and network instances | FRR |
| MPLS traffic | freeRtr |
| RPKI | StayRTR |
| PPPoE, L2TP and RADIUS | pppd, accel-ppp, xl2tpd, FreeRADIUS |
| IPsec and WireGuard | strongSwan, Linux WireGuard |
| VRRP | keepalived |
| DNS resolver | Unbound |

DDoS detection, anomaly detection and IRR filtering have only passed our own tests. The firewall and traffic policing on VPP are less proven than on the kernel. Ze exchanges EVPN routes but does not yet build the VXLAN tunnels from them. Most features are still marked experimental, and the [feature catalogue](../../features/) lists the known gaps of each one.

Ze is not released. The [roadmap](../../project/roadmap/) shows what is left before a first stable version, and the site also has [the year month by month](../../project/year/). There is a [nightly build](https://nightly.ze-software.net/ze/) for Linux to try in a lab, and I would very much like to hear what works for you and what does not, on [Discord](https://discord.gg/T8s7CjPDne) or through a [GitHub issue](https://github.com/ze-software/ze/issues).

*Originally written: 31 December 2026. The history of this article is available in the [project's Git repository](https://github.com/ze-software/ze/commits/main/website/blog/posts/ze-is-one-year-old.md).*
