---
category: platform
topic: testing-and-verification
title: The work beneath Ze
date: 2026-12-31
author: Thomas Mangin
description: Testing Ze also tests Linux, VPP, Go and the libraries it runs on. This is how we found bugs in them, the fixes their maintainers accepted, and the features we added to Linux and VPP and want to send upstream.

deck: A router is only as good as what it runs on, so part of our year went into software which is not ours.

image: assets/blog/the-work-beneath-ze.svg
image-dark: assets/blog/the-work-beneath-ze-dark.svg
image-alt: Diagram of the work beneath Ze. Tests run Ze together with its Go libraries, the Linux kernel or VPP, and other routers. They lead to bugs fixed in Go, VPP, goyang, go-l2tp and gokrazy, and to features added to Linux and VPP. Both go back to the projects they belong to.
---

Ze relies on a lot of software which I did not write: the Go language, dozens of libraries, and the Linux kernel or VPP to forward the packets. When one of them is wrong, the router is wrong, and an operator does not care whose fault it is.

This year our tests found bugs in several of these projects. We also reached points where Linux or VPP could not do what a router should, and where no configuration could help.

*This article was drafted with Claude from our test records, our patches and the public bug reports. AI agents did much of the investigation and wrote the patches with me. The conclusions are mine.*

## Testing more than our own code

The simplest way to test a router is to replace everything around it with a simulation. It is fast, and we do it for most of our tests, but a simulation only contains the behaviour its author thought of. It will never reveal that the kernel does something else.

So we also run Ze as it would run in a network. About 500 scenarios connect it to other programs, such as FRR, BIRD, strongSwan or accel-ppp. Others boot a real Linux kernel in a virtual machine, or start a real VPP, and check what happens to the packets. [Le Chaos](../le-chaos/) drops and delays BGP sessions on purpose, and each new test for [a requirement of an RFC](../the-proof-is-the-expensive-part/) has to be shown to fail when the behaviour is broken.

When such a test fails, the easy answer is to assume that the bug is ours and work around it. We follow the failure to its cause instead, even when it leads into code we do not own.

## The bugs we found in other projects

The best example is go-l2tp, which we use to play a customer in our L2TP tests. One test opens 16 sessions at once, and now and then its `kl2tpd` daemon crashed. Ze was not at fault: two parts of the daemon were writing to the same table at the same time. Someone running it with many sessions could have met the same crash in production.

The bug in Go was further from routing. Since version 1.26, a program built with the race detector could hang or crash when asked to print what it was doing. That is precisely what you ask of a program which is stuck.

VPP had two bugs in its PPPoE support. It answered a request for the list of sessions with the wrong message number, so the program asking could not read the list. It also reported sessions on a VLAN with an empty MAC address.

The maintainers of each project reviewed these fixes and accepted them, so you do not have to take my word for it:

| Project | What was wrong | Fix |
|---|---|---|
| VPP | The list of PPPoE sessions could not be decoded | [8ecf097](https://github.com/FDio/vpp/commit/8ecf097db9) |
| VPP | PPPoE sessions on a VLAN had an empty MAC address | [f8dedf1](https://github.com/FDio/vpp/commit/f8dedf16d6) |
| Go | A program built with the race detector could hang or crash when asked for its state | [golang/go#83101](https://github.com/golang/go/issues/83101) |
| goyang, the YANG library of OpenConfig | Enumerations with negative values were numbered wrongly | [goyang#317](https://github.com/openconfig/goyang/pull/317) |
| go-l2tp | `kl2tpd` crashed when many sessions came up at once | [go-l2tp#11](https://github.com/katalix/go-l2tp/pull/11) |
| gokrazy | The updater did not close its connections | [updater#5](https://github.com/gokrazy/updater/pull/5) |

Others are reported and still open: three IPsec bugs in the Go [netlink library](https://github.com/vishvananda/netlink/issues/1213), the way [StayRTR](https://github.com/bgp/stayrtr/pull/187) closes a session, the position of the cursor in [Charm's text input](https://github.com/charmbracelet/bubbles/issues/1001), and a [second bug in goyang](https://github.com/openconfig/goyang/pull/318). When Ze needs a fix before the project has it, we carry it as a [public patch](https://github.com/ze-software/ze/tree/main/internal/le/vendorpatch/patches).

## The features we added to Linux and VPP

Some problems are not bugs in our code or in theirs: the feature a router needs is missing, or it stops short of what the RFC asks. A program which only configures Linux or VPP has to live with that. As we build our own kernel for the appliance, and our own VPP, we could write the missing part.

| | Without our patches | With Ze |
|---|---|---|
| Linux, routing | A route can not name another routing table. It takes a VRF device, policy rules or a pair of virtual interfaces | A static route names the table with `next-table`, as on some commercial routers |
| Linux, MPLS | A labelled packet too big for the link is dropped, and the sender is not told | The packet is fragmented, or the sender receives the ICMP message which lets it adapt |
| Linux, SRv6 | The TTL of a packet entering the tunnel is not decremented, so `traceroute` does not see the router | The TTL is decremented, as the RFC requires |
| Linux, SRv6 | An IPv4 packet too big for the tunnel is dropped, even when it may be fragmented | The packet is fragmented before it enters the tunnel |
| VPP, IPsec | Clear traffic is forwarded, even when it matches a policy which requires encryption | It is dropped, as the RFC requires |
| VPP, IPsec | When the DF bit is copied to the outer IPv4 header, the checksum of that header can be wrong, and the other side drops the packet | The checksum of the header is correct |
| VPP, WireGuard | The handshake always uses the main routing table, so a tunnel never comes up when its peer is reached through another one | The handshake uses the table which reaches the peer |
| VPP, routing | When VPP fails to read the state of Linux, it can remove addresses and routes which are still in use | It keeps them and tries again |

We checked these gaps in the source of Linux 7.4 and VPP 26.06. As far as I know, no other router built on Linux or VPP has all of this today.

A patch needs a test as much as any other code, and that test has to fail without the patch. For the last line of the table, we ran the same VPP with and without our change while its reading of Linux was being interrupted. Without the patch, it removed 56 of 2,750 addresses which were still in use, and logged nothing. With it, all of them stayed, and the log said what had happened.

The kernel features need the kernel we build. On another Linux machine, Ze still runs. It refuses a configuration which uses `next-table`, and for MPLS and SRv6, `ze doctor` warns you about what the kernel can not do.

## Sending it back

I do not want these patches to remain ours. Each one we carry has to be checked again with every new version of Linux or VPP, and other people who build routers have the same problems as we do. The two PPPoE fixes are already in VPP, and I would like the rest to follow.

It will take time, as a patch which works for us is not automatically one a project wants to maintain. Until then they are public, under the licence of the project they change, for [Linux](https://github.com/ze-software/ze/tree/main/deploy/kernel/runtime/patches) and for [VPP](https://github.com/ze-software/ze/tree/main/third_party/vpp-patches-v26.06). The VPP set includes five patches from VyOS, adapted to this version of VPP, and I thank them for publishing their work. If you work on either project and one of them interests you, you can find me on [Discord](https://discord.gg/T8s7CjPDne).

I am grateful to the maintainers who took the time to review our reports. Ze would not exist without their work.

*Originally written: 31 December 2026. The history of this article is available in the [project's Git repository](https://github.com/ze-software/ze/commits/main/website/blog/posts/the-work-beneath-ze.md).*
