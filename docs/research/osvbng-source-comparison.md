# osvbng and Ze: Source Comparison

Reviewed 29 December 2026 by Claude Opus 5.6, an AI model, against osvbng v1.2.0 (4d972156, 2026-12-28), its VPP code (osvbng-vpp dc9028f) and Ze 023ff774a1. It read source and manuals, and ran neither.

No test, lab or benchmark was run for this page, so nothing here says which router is faster or that a feature passes today. Ze is pre-release. osvbng has published releases.

We welcome corrections: [report one on GitHub](https://github.com/ze-software/ze/issues).

## 1. How to read this page

osvbng is a broadband network gateway (BNG): the router at an internet provider where customer lines end. It is not a general router. Ze is a general router that can also end customer sessions, and that part of Ze is experimental. The two overlap in part, so many differences below come from their purpose.

This page compares how they are built and what each choice means for the person who runs them. For a list of features, use the [comparison tables](https://ze-software.net/release/master/compare/nos/).

Paths under "osvbng" are in its main repository unless the text names `osvbng-vpp`. Paths under "Ze" are in the Ze repository. Line numbers belong to the commits above. Each osvbng path opens that file at the version read here. Its manual is in the `docs` directory, so a path that starts there rests on the manual.

osvbng 1.0.0 was a new code base, released on 8 December 2026. Articles about releases 0.1 to 0.16.0 describe different software ([`docs/index.md:23-27`][o1]).

## 2. The two designs in brief

| Area | osvbng | Ze |
|---|---|---|
| Purpose | Broadband gateway for internet providers | General router, with subscriber access as one part |
| Structure | A control plane and one or more user planes, as separate programs | One program |
| Languages | Go, with VPP plugins in C | Go |
| Routing | FRR on each user plane | Ze's own BGP, OSPF, IS-IS, LDP and RSVP-TE |
| Forwarding | VPP | Linux kernel. VPP works but is outside the first release |
| Configuration model | YANG | YANG |
| Management | gNMI, NETCONF and a command-line client | SSH command line, web, REST, gRPC, gNMI and MCP |
| Installed system | Containers, a virtual machine image or Debian 13 packages | gokrazy-based image, or a program on another Linux system |
| License | AGPL, version 3 or later. The VPP plugins use Apache 2.0 | AGPL, version 3 only |

The central difference is what each project writes itself. osvbng writes the subscriber side and uses FRR for routing. Ze writes the routing protocols and has a smaller subscriber side.

- **Where the osvbng choice helps.** Its authors can put their work into subscribers, while FRR supplies routing that many networks already use.
- **Where the Ze choice helps.** One program and one configuration cover routing, firewall, VPN and services. A small site does not need a second system for them.

## 3. One program or several

### osvbng

osvbng follows TR-459, a Broadband Forum design that separates control from forwarding. The control plane holds the configuration, the address pools and the subscriber sessions. An agent on each user plane makes VPP and FRR match what the control plane sent ([`docs/index.md:13-19`][o2]). One control plane can serve user planes at several sites.

The control plane sends the state it wants, not a list of commands. The agent keeps its own copy on disk. It writes an item there before it confirms it ([`internal/agent/mirror.go:37-41`][o3]). Its manual gives the result ([`docs/deploy/upgrades.md:26-40`][o4]):

- When the control plane restarts, forwarding continues and the sessions stay.
- When the agent restarts, forwarding continues.
- When VPP restarts, forwarding stops for a few seconds, and the user plane restores the sessions from its own copy.

A user plane that hears nothing from the control plane deletes its sessions after 15 minutes. An operator can change that time.

### Ze

Ze is one daemon that programs the kernel or VPP on the same machine. A fleet service can send configuration to many Ze routers, and each one still controls its own sessions (`docs/architecture/fleet-config.md`).

When Ze stops, its L2TP service stops too and its sessions end (`internal/component/l2tp/subsystem.go:660`). Ze has no store that brings subscriber sessions back after a restart.

### What it means for an operator

- A provider with thousands of customers on one box can replace the osvbng control plane while customers stay online.
- osvbng has more parts to run: a control plane, Redis, an agent, VPP and FRR.
- One Ze process is simpler to install and watch. Plan a restart as an interruption for its subscribers.

## 4. Subscriber sessions

### osvbng

Every type of access goes through one path: identify the line, log in, give an address, install the session. That covers:

| Access | What osvbng offers |
|---|---|
| IPoE | DHCPv4, DHCPv6 and router advertisements, as a server, relay or proxy ([`docs/config/ipoe.md:11-19`][o5]) |
| PPPoE | PAP and CHAP, IPv4 and IPv6 ([`docs/config/pppoe.md:75-108`][o6]) |
| L2TPv2 | Hands sessions to another provider, or receives them ([`docs/config/l2tp.md:3-9`][o7]) |
| Layer 2 wholesale | Passes a customer line to another provider, which ends the session ([`docs/config/l2gw.md`][o8]) |

A subscriber can get IPv4, an IPv6 address, a delegated prefix and a /64 for its own network. One circuit can cover every customer VLAN inside a provider VLAN, so the operator does not declare each home ([`docs/config/circuits.md:104-106`][o9]).

### Ze

Ze ends PPPoE and L2TPv2 sessions with IPv4 addresses. IPv6 for subscribers is not offered yet, and Ze has no IPoE (`features/pppoe-access.md`, `features/l2tpv2-bng.md`). It accepts PAP, CHAP and MS-CHAPv2. Ze can also be the customer side: it has a PPPoE client with IPv6 prefix delegation (`docs/guide/pppoe.md`).

### What it means for an operator

- A provider that needs IPoE or IPv6 for its customers can configure both in osvbng today. Ze cannot do this yet.
- Ze can sit at the customer end of the line. osvbng is for the provider end.

## 5. RADIUS and accounting

osvbng gives each session a login policy: a local user list, RADIUS, an HTTP service, or accept everyone ([`docs/config/aaa.md:153-174`][o10]). A RADIUS server can change or end a live session ([`docs/config/aaa.md:412-420`][o11]). Attribute maps translate vendor attributes, and the project supplies maps for Cisco and Juniper ([`docs/project/testing.md:154`][o12]). It does not support logins that need a further challenge, such as EAP ([`docs/config/aaa.md:860-861`][o13]).

Ze also logs subscribers in with RADIUS, sends accounting, and accepts changes to a live session (`internal/component/l2tp/plugins/authradius/`). In addition it uses RADIUS or TACACS+ for the operators of the router (`features/radius-admin-aaa.md`, `features/tacacs-aaa.md`). osvbng keeps its operators in a file with a name and a password or token for each ([`docs/manage/gnmi.md:29-42`][o14]), and we found no roles in it.

For an operator:

- osvbng fits a provider that already runs subscriber attributes from another vendor.
- Ze fits a team that wants central logins and different permissions for its own staff.

## 6. Traffic shaping and address sharing

osvbng limits each subscriber in both directions, or shapes the traffic toward the subscriber with priority classes. A port can also have a total rate, with groups of provider VLANs below it, for example one for each street cabinet ([`docs/config/qos.md:3-9`][o15], [`:145-150`][o16]).

Its carrier-grade NAT gives each subscriber a block of ports on a shared address. It logs each block over IPFIX, and a command names the subscriber behind an address and port ([`docs/config/cgnat.md:3-20`][o17], [`:191-240`][o18]). It translates IPv4 to IPv4 only ([`docs/config/cgnat.md:438-443`][o19]).

Ze shapes subscriber sessions on the Linux kernel, one rate for each session (`internal/component/l2tp/plugins/shaper/shaper.go`). It has ordinary NAT for IPv4 and IPv6, and no carrier-grade NAT. Ze also has a stateful firewall, which osvbng does not have.

For an operator:

- A provider that must share IPv4 addresses, and answer who used one, finds both in osvbng.
- A network that needs firewall rules at the router finds them in Ze, or puts a firewall beside osvbng.

## 7. When a box fails

### osvbng

Two or more user planes form a group that serves the same customer lines. Every member holds every session. One member is active and uses a shared MAC address. A switchover moves the traffic without new logins ([`docs/resilience/groups.md:11-53`][o20]). The control plane decides which member is active. In one mode each member decides from its own port.

The control plane can have a standby too. The leader sends it every session, lease and configuration version ([`docs/resilience/cp-failover.md:16-30`][o21]).

The manual also names a limit. The control plane can fail to reach a member that customers still use. Two members can then be active for a time ([`docs/resilience/groups.md:343-351`][o22]).

### Ze

Ze uses VRRP versions 2 and 3 to share a gateway address between two routers (`docs/guide/vrrp.md`). VRRP moves the address and not the subscriber sessions, so PPPoE and L2TP customers log in again on the other router.

### What it means for an operator

- For customer sessions, osvbng groups keep people online when a box fails.
- For a LAN gateway, VRRP is a standard that works between products from different makers. osvbng uses its own method.

## 8. Commit

### osvbng

The command line, gNMI and NETCONF change one YANG store. Each user has a private candidate. A commit checks the whole candidate, then makes it the running configuration ([`docs/manage/configuration.md:3-24`][o23]).

osvbng tells the operator what a change will interrupt. It has three classes: no interruption, some sessions drop, or the data plane must restart. It refuses the last two until the operator accepts them by name ([`internal/cp/config/impact.go:13-26`][o24], [`docs/manage/configuration.md:142-172`][o25]). A change that needs a data plane restart then waits for the operator to choose the moment.

After the commit, each part of the control plane brings the network in line and tries again if that fails. The commit has already succeeded by then. The operator checks a state named `converged` ([`internal/cp/config/reconcile.go:64-68`][o26], [`docs/manage/configuration.md:336-357`][o27]).

### Ze

Ze asks every part to verify, then applies the change to all of them. If one fails, Ze asks the others to go back (`internal/component/config/transaction/orchestrator.go`). The commit returns after this work.

Ze warns before a change that can cut off the operator's own session (`internal/plugins/static/verify_risk.go`). It does not list the subscriber sessions that a change will drop. On VPP, some changes restart the data plane during the commit. If VPP is not ready within 45 seconds, Ze returns to the previous settings (`docs/guide/vpp.md:803-808`).

### What it means for an operator

- osvbng shows the cost of a change before it happens. That helps most on a box full of customers.
- In Ze, a successful commit means that the change was applied.

## 9. Rollback and starting with a refused configuration

| Question | osvbng | Ze |
|---|---|---|
| Can a commit undo itself unless I confirm it? | Yes, over gNMI and NETCONF. The command line cannot ask for it ([`docs/manage/configuration.md:266-282`][o28]) | Yes, over SSH, the web interface and in the shell (`internal/component/config/confirm/confirm.go:4-9`). Not over gNMI |
| Can I go back to an older version? | The last 50 are kept. The operator exports one and commits it again ([`docs/manage/configuration.md:297-310`][o29]) | One rollback command (`docs/guide/config-editor.md`) |
| What if the saved configuration is no longer valid at start? | It runs as stored, and an error goes to the log. The next commit must correct it ([`internal/cp/config/datastore.go:382-397`][o30]) | Ze runs the last version that worked and keeps the refused text (`cmd/ze/hub/rescue.go`) |

Both answers to the last question keep a remote router reachable. osvbng trusts the stored version because it passed the checks when it was committed.

## 10. Management interfaces

osvbng has NETCONF with a candidate, confirmed commit, validation and notifications ([`docs/manage/netconf.md:53-59`][o31]). Its gNMI service reads configuration and live state, and streams both ([`docs/manage/gnmi.md:3-9`][o32]). The command line is a client that runs one command at a time. It has help and no Tab completion. A shell is planned for version 1.3.0 ([`docs/project/roadmap.md:71-73`][o33]). There is no REST API or web interface.

Ze has an editor over SSH with completion, a web interface, REST, gRPC, gNMI and MCP. Its gNMI service carries configuration and no live state yet, and it has no NETCONF (`docs/guide/gnmi.md`).

For an operator:

- A provider that manages routers from a central system finds the standard protocols for it in osvbng.
- A person who works on the router itself has more help in Ze.

## 11. Routing

osvbng offers BGP, OSPF, OSPFv3, LDP and static routes, through FRR. BGP carries IPv4, IPv6, VPN and one type of EVPN route ([`docs/config/routing.md:3-10`][o34], [`:177`][o35]). FRR can do more than this, and osvbng has settings only for what a gateway needs. It has none for IS-IS, RPKI, sending several paths for a prefix, or acting as a route reflector.

The link between customers and routing is where osvbng does most. The active member of a group announces the customer address pools, with a policy for each role. It can also announce single customer routes, with a tag from RADIUS ([`docs/resilience/groups.md:28-41`][o36]). A group does not move to a member whose routing is not ready ([`docs/resilience/groups.md:80-90`][o37]).

Ze has its own BGP with more address families, route reflection, RPKI, BMP and MRT (`features/bgp-protocol.md`). It has OSPF, IS-IS, LDP and RSVP-TE, each with gaps that the [comparison tables](https://ze-software.net/release/master/compare/nos/) list. It can redistribute subscriber routes into BGP.

For an operator:

- osvbng covers the routing between a gateway and the core.
- Ze covers more routing roles, such as an internet edge or a route server.

## 12. Installation and update

osvbng publishes container images, Helm charts, a virtual machine image and a signed set of Debian 13 packages, all for x86-64 ([`docs/deploy/packages.md:71-81`][o38], [`docs/index.md:51-103`][o39]). For use outside containers, the project supports its virtual machine image. It does not support the packages on a Debian host of your own ([`docs/deploy/packages.md:8-14`][o40]).

An update first says what it will install and restart. It checks the health of each part afterwards, and returns to the previous release if a check fails ([`docs/deploy/packages.md:265-288`][o41]). It also checks that the new version can load the running configuration ([`docs/deploy/packages.md:358-362`][o42]).

A command prepares the host for VPP: it isolates processors, reserves memory and moves interrupts ([`docs/deploy/host.md:13-37`][o43]).

Ze has published no release yet. Its appliance image has two system slots and a test boot that returns to the old slot (`docs/guide/appliance.md`). It builds for amd64 and arm64.

For an operator:

- osvbng fits a provider that runs servers, containers or Kubernetes.
- Ze also fits a small device, or a machine with nothing but the router on it.

## 13. Tests

osvbng has 89 lab suites in [`tests/`][o44]. They run real control plane and user plane images against other software, such as FreeRADIUS, Kea, xl2tpd and FRR. Some suites need real network cards ([`docs/project/testing.md:21-42`][o45]). Eight suites follow a guide in the manual exactly as written ([`docs/project/testing.md:163-172`][o46]). The routing tests use FRR on both sides.

The project says what it has not tested ([`docs/project/testing.md:178-200`][o47]). Its manual reports 50,000 subscribers on one box without customer traffic, and says that its longest run is two hours. Those are the project's own figures, and we did not check them.

Ze has 315 scenarios that exchange routes with other software in `test/interop/scenarios`, with FRR, BIRD, GoBGP and others. Separate labs cover PPPoE, L2TP and RADIUS. We found no Ze test with thousands of subscribers on real network cards.

File counts measure neither quality nor coverage, so the two numbers cannot be compared.

## 14. Which choice suits which need

| Need | Where to look first |
|---|---|
| A released broadband gateway with a support offer | osvbng |
| IPoE, or IPv6 for customers | osvbng |
| Carrier-grade NAT with logs | osvbng |
| Customers who stay online when a box fails or the software restarts | osvbng |
| NETCONF, or live state over gNMI | osvbng |
| One control plane for gateways at several sites | osvbng |
| A firewall, IPsec or WireGuard on the router | Ze |
| Route reflection, RPKI, IS-IS or a route server | Ze |
| A web interface, or a command line with completion | Ze |
| Central logins and permissions for operators | Ze |
| A router at the customer end of a PPPoE line | Ze |
| A small appliance, or an arm64 machine | Ze |

A provider can also use both: osvbng for the customer lines, and another router such as Ze for the edge of its network.

Ze is pre-release, so test it in a lab against your own configuration before you rely on any row above.

[o1]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/index.md?plain=1#L23-L27

[o2]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/index.md?plain=1#L13-L19

[o3]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/internal/agent/mirror.go#L37-L41

[o4]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/deploy/upgrades.md?plain=1#L26-L40

[o5]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/ipoe.md?plain=1#L11-L19

[o6]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/pppoe.md?plain=1#L75-L108

[o7]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/l2tp.md?plain=1#L3-L9

[o8]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/l2gw.md

[o9]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/circuits.md?plain=1#L104-L106

[o10]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/aaa.md?plain=1#L153-L174

[o11]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/aaa.md?plain=1#L412-L420

[o12]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/project/testing.md?plain=1#L154

[o13]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/aaa.md?plain=1#L860-L861

[o14]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/manage/gnmi.md?plain=1#L29-L42

[o15]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/qos.md?plain=1#L3-L9

[o16]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/qos.md?plain=1#L145-L150

[o17]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/cgnat.md?plain=1#L3-L20

[o18]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/cgnat.md?plain=1#L191-L240

[o19]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/cgnat.md?plain=1#L438-L443

[o20]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/resilience/groups.md?plain=1#L11-L53

[o21]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/resilience/cp-failover.md?plain=1#L16-L30

[o22]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/resilience/groups.md?plain=1#L343-L351

[o23]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/manage/configuration.md?plain=1#L3-L24

[o24]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/internal/cp/config/impact.go#L13-L26

[o25]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/manage/configuration.md?plain=1#L142-L172

[o26]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/internal/cp/config/reconcile.go#L64-L68

[o27]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/manage/configuration.md?plain=1#L336-L357

[o28]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/manage/configuration.md?plain=1#L266-L282

[o29]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/manage/configuration.md?plain=1#L297-L310

[o30]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/internal/cp/config/datastore.go#L382-L397

[o31]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/manage/netconf.md?plain=1#L53-L59

[o32]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/manage/gnmi.md?plain=1#L3-L9

[o33]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/project/roadmap.md?plain=1#L71-L73

[o34]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/routing.md?plain=1#L3-L10

[o35]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/config/routing.md?plain=1#L177

[o36]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/resilience/groups.md?plain=1#L28-L41

[o37]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/resilience/groups.md?plain=1#L80-L90

[o38]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/deploy/packages.md?plain=1#L71-L81

[o39]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/index.md?plain=1#L51-L103

[o40]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/deploy/packages.md?plain=1#L8-L14

[o41]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/deploy/packages.md?plain=1#L265-L288

[o42]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/deploy/packages.md?plain=1#L358-L362

[o43]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/deploy/host.md?plain=1#L13-L37

[o44]: https://github.com/veesix-networks/osvbng/tree/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/tests

[o45]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/project/testing.md?plain=1#L21-L42

[o46]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/project/testing.md?plain=1#L163-L172

[o47]: https://github.com/veesix-networks/osvbng/blob/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/docs/project/testing.md?plain=1#L178-L200
