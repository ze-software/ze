---
category: platform
topic: development-methodology
title: Ze is one year old
date: 2026-12-31
author: Thomas Mangin
description: Ze started as a rewrite of ExaBGP in December 2025. One year later it is a pre-release network operating system. This is what it can do at the end of 2026, what each part has been tested against, and what is left before a first release.

deck: A year ago Ze could exchange BGP routes with its own test program. This month it connected my laptop to the Internet.

image: assets/meet-ze.webp
image-alt: Zeledon, the blue and green bird which is the mascot of Ze, beside the words: an operating system for routers, built by an operator, for operators.
---

**[Watch the film: Meet Ze, in less than five minutes](https://www.youtube.com/watch?v=fHR7_jaz3ew)**

On 19 December 2025 I started rewriting ExaBGP in Go. By the end of that month the new code could exchange BGP routes with our own test program, and that was all it did. No traffic went through it.

On 7 December 2026, a mini PC running Ze connected my laptop to the Internet over a real broadband line. We made a film for this first birthday, and Zeledon, our mascot, presents it. It also seemed a good time to write down what the software can do at the end of the year.

*This article was drafted with Claude, from the test records of the project. The conclusions are mine. Zeledon's voice in the film is synthetic.*

## What a year with AI made possible

ExaBGP speaks BGP and leaves the routing table to other programs. Ze now covers the routing protocols, the tunnels, the subscriber access, the firewall and the management of the router itself. I do not believe I could have covered that much ground in a year without AI. The agents write the code from specifications we agree on, several of them can work at the same time, and my own time goes into the design.

AI also made it affordable to test all of this properly. We have now written 492 test scenarios to run Ze against other programs. I wrote about how we work, and what went wrong along the way, in [A year of building Ze with AI](../a-year-of-building-ze-with-ai/). This article is about the result.

## What Ze can do today

A protocol implementation tested only against itself can repeat the same mistake on both sides. This table therefore lists what has passed a test with somebody else's software, or on a real Linux kernel.

| Area | What works in our tests | Tested with |
|---|---|---|
| BGP | Learn, announce and withdraw routes | FRR, BIRD, GoBGP |
| Internet exchange | Act as a route server between members | FRR, BIRD |
| Routing security | Find routes with the wrong origin, using RPKI | StayRTR |
| Attack mitigation | Drop traffic when a customer asks with a BLACKHOLE community | FRR |
| Core routing | Exchange routes over OSPF and IS-IS | FRR |
| MPLS | Carry labelled traffic | freeRtr |
| Virtual networks | Let two customers use the same addresses, each in its own network instance | FRR |
| Broadband access | Connect homes over L2TP and PPPoE, with RADIUS | xl2tpd, pppd, FreeRADIUS |
| VPN | Carry traffic over IPsec and WireGuard | strongSwan, Linux WireGuard |
| Redundancy | Take over the gateway address with VRRP | keepalived |
| Local network | Answer DNS queries for the local network | Unbound |
| Firewall | Filter traffic with nftables | Linux kernel |

A row covers the cases we tested, and no more. Each feature has its own page in the [feature catalogue](../../features/), which says what is still missing.

## Running the router

All of these features share one configuration, described with YANG. It can be edited over SSH or in a web interface, and programs can use the REST, gRPC and gNMI interfaces. An AI agent can connect over MCP. The configuration can be backed up while Ze runs, and before it stops, Ze can ask its neighbours to use another path.

Ze can be installed on an existing Linux machine, or it can be the operating system of the router, with its own kernel and a read-only system. The parts you do not need can be left out of the build. ExaBGP users can convert their configuration, and a bridge lets existing ExaBGP programs run with Ze.

## What is less advanced

Some features exist and have only passed our own tests. That is the case for the detection of DDoS attacks, the filtering of customer routes against the IRR, the export of the network topology with BGP-LS, and the management of several Ze routers from one place. Ze can also forward packets with VPP, but we will not support it in the first release.

The test on my broadband line was one test, on a second line I keep for that purpose. It worked on the first try, and it also gave me [a list of bugs to fix](../testing-ze-on-my-home-router/).

## The second year

Ze is not released, and most of its features are still marked experimental. The next goal is a first stable release, and the [roadmap](../../project/roadmap/) lists what stands in the way. If you would like to see how each part progressed, the site also shows [the year month by month](../../project/year/).

What we need most now is people running Ze on networks which do not look like ours. There is a [nightly build](https://nightly.ze-software.net/ze/) for Linux to try in a lab, and I would very much like to hear what works for you and what does not, on [Discord](https://discord.gg/T8s7CjPDne) or through a [GitHub issue](https://github.com/ze-software/ze/issues).

*Originally written: 31 December 2026. The history of this article is available in the [project's Git repository](https://github.com/ze-software/ze/commits/main/website/blog/posts/ze-is-one-year-old.md).*
