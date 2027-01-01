# One year of Ze, month by month

Go back to any month to see what had only started, and what had passed a test with another program.

 Month

Started Works in our tests Numbers: new this month

## What those tests proved

- **BGP**not yet[FRR, BIRD, GoBGP](https://github.com/ze-software/ze/tree/main/test/interop/scenarios): routes learned, sent and withdrawn[FRR, BIRD, GoBGP](https://github.com/ze-software/ze/tree/main/test/interop/scenarios): also: FRR changes path before Ze stops
- **RPKI**not yet[FRR](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/rpki-frr): a wrong route is refused; our own list[StayRTR](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/rtr-stayrtr): right answers from another program's list
- **OSPF, IS-IS**not yet[FRR](https://github.com/ze-software/ze/tree/main/test/interop/scenarios): neighbours find each other[FRR](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/isis-p2p-frr): IS-IS neighbours share routes[FRR](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/ospfv3-redist-frr): both share routes with FRR
- **MPLS**not yet[FRR](https://github.com/ze-software/ze/tree/main/test/interop-rsvpte/scenarios): labels are exchanged[freeRtr](https://github.com/ze-software/ze/tree/main/test/interop-rsvpte/scenarios): traffic with labels arrives
- **Backup router**not yet[keepalived](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/vrrp-mastership-keepalived): each takes over from the other
- **L2TP homes**not yet[xl2tpd, pppd](https://github.com/ze-software/ze/tree/main/test/interop-l2tp/scenarios): a home logs in and gets its address
- **PPPoE homes**not yet[accel-ppp](https://github.com/ze-software/ze/tree/main/test/interop-pppoe/scenarios/01-pppoe-chap-ipv4): Ze logs in, a ping crosses[accel-ppp, pppd](https://github.com/ze-software/ze/tree/main/test/interop-pppoe/scenarios): both sides, a ping crosses
- **IPsec**not yet[strongSwan](https://github.com/ze-software/ze/tree/main/test/interop-ipsec/scenarios): nothing yet: a broken Ze also passed[strongSwan](https://github.com/ze-software/ze/tree/main/test/interop-ipsec/scenarios): traffic crosses the tunnel
- **WireGuard**not yet[WireGuard of Linux](https://github.com/ze-software/ze/tree/main/test/interop-topology/scenarios/road-warrior): traffic crosses the tunnel
- **Login servers**not yet[FreeRADIUS](https://github.com/ze-software/ze/tree/main/test/interop-radius/scenarios): it accepts a login from Ze[FreeRADIUS, tac_plus-ng](https://github.com/ze-software/ze/tree/main/test/interop-tacacs): it accepts or refuses users
- **DHCP, DNS**not yet[Kea, Unbound, Knot DNS](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/dns-resolver-forward-unbound): address renewed, same answers
- **Reports**not yet[nfdump, sflowtool](https://github.com/ze-software/ze/tree/main/test/interop-flowexport): they can read our traffic reports
- **Whole networks**not yet[FreeRADIUS, 3 Ze](https://github.com/ze-software/ze/tree/main/test/interop-topology/scenarios): a home reaches its provider

## Tests with other programs

**485** tests

- FRR**254**
- strongSwan**85**
- BIRD**50**
- GoBGP**43**
- pppd**33**

Also FreeRADIUS, xl2tpd, ExaBGP, accel-ppp, dnsmasq, freeRtr, Knot DNS, Unbound, Kea, StayRTR, dhcpcd, keepalived.

## What each check looks for

- Ze does the wrong thing**Functional tests**
- Broken data crashes Ze**Fuzzing**
- A session suddenly drops**Chaos testing**
- Another router disagrees**FRR and BIRD labs**
- Routes pass too slowly**Speed tests**
- Too many routes arrive**Stress tests**
- It fails on real Linux**Virtual machines**
- A test misses a bug**Bugs on purpose**
- A rule has no test**RFC gate**
- A fault happens once**Record and replay**
- A rule is not on the list**RFCs read in full**
- A test gets weaker**Independent judge**
- Faults come together**Random fault mixes**
- It works only in the lab**Home Internet line**

## The website

## The year, in words

1. ### December 2025

 Ze starts to speak BGP.

1. **1**It exchanges routes with our own test program. No traffic goes through it yet. *Started.* Our own tests only.

 No new kind of test with another program.

**Functional tests** 19 December
 A test program of ours plays the other router and checks the messages Ze sends.

 No website yet.
2. ### January 2026

 The first kit for your own plugins.

1. **1**A guide and a kit (SDK) show how to add your own program. *Started.* Our own tests only.
2. **2**A converter reads ExaBGP configuration. *Started.* [Our own tests: 38 of 38 example files, 28 January.](https://github.com/ze-software/ze/tree/main/test/exabgp-compat)

 No new kind of test with another program.

**Fuzzing** 10 January
 A tool sends strange inputs to the code that reads messages.

 Still no website.
3. ### February 2026

 The work on a route server starts.

1. **1**The idea: each member of an exchange keeps one BGP session, with the route server. *Started.* First test with FRR and BIRD: March. First lasting result: August.

 No new kind of test with another program.

**Chaos testing** 15 February
 A tool cuts sessions and breaks messages on purpose. The same number gives the same faults again.

 Still no website.
4. ### March 2026

 Ze exchanges routes with other BGP programs.

1. **1**It learns routes, sends routes and withdraws them. *Works in our tests.* [FRR, BIRD and GoBGP, 27 March. First test: 10 March.](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/bgp-triangle)
2. **2**A plugin announces a route, and another router receives it. *Works in our tests.* [FRR, 27 March.](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/bgp-routes-to-frr)
3. **3**The work on RPKI starts: who may announce a route? *Started.* Our own tests only.
4. **4**SSH, a web page and an AI assistant can control Ze. *Started.* Our own tests only.

- **BGP** [FRR, BIRD, GoBGP](https://github.com/ze-software/ze/tree/main/test/interop/scenarios): routes learned, sent and withdrawn

 Scenarios at the end of the month: 32

**FRR and BIRD labs** 10 March
 Ze exchanges real routes with other BGP programs.

**Speed tests** 23 March
 A tool measures the time a route needs to pass through Ze, and through other BGP programs.

 Still no website.
5. ### April 2026

 Ze starts to write routes into Linux.

1. **1**Ze starts to put its best routes, and a firewall, into the Linux kernel. *Started.* Tests came at once. First recorded result: May.
2. **2**The work on L2TP starts, to connect homes. *Started.* First session with another program: May.
3. **3**The work on WireGuard starts. *Started.* First traffic with another WireGuard: October.
4. **4**Ze stops announcing a service when its check fails. *Started.* Our own tests only.

 No new kind of test with another program.

 Scenarios at the end of the month: 33

**Stress tests** 5 April
 An independent tool, BNG Blaster, sends Ze up to one million routes.

 Still no website.
6. ### May 2026

 A home can log in through Ze in our lab.

1. **1**The Linux kernel holds the routes and the firewall rules of Ze. *Works in our tests.* [Real Linux in a virtual machine, 7 May.](https://github.com/ze-software/ze/tree/main/test/firewall)
2. **2**With L2TP, a home gets its address. *Works in our tests.* [xl2tpd, in a virtual machine, 7 May.](https://github.com/ze-software/ze/tree/main/test/interop-l2tp/scenarios/01-ppp-ipv4)
3. **3**The work on IPsec tunnels starts. *Started.* The first tests with strongSwan proved nothing. First real result: 31 July.
4. **4**The work on MPLS starts. Ze and FRR exchange labels. *Started.* Labels only. First traffic from another router: September.
5. **5**The work on PPPoE for homes starts. *Started.* First home with another program: August.

- **RPKI** [FRR](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/rpki-frr): a wrong route is refused; our own list
- **MPLS** [FRR](https://github.com/ze-software/ze/tree/main/test/interop-rsvpte/scenarios): labels are exchanged
- **L2TP homes** [xl2tpd, pppd](https://github.com/ze-software/ze/tree/main/test/interop-l2tp/scenarios): a home logs in and gets its address
- **IPsec** [strongSwan](https://github.com/ze-software/ze/tree/main/test/interop-ipsec/scenarios): nothing yet: a broken Ze also passed

 Scenarios at the end of the month: 48

**Virtual machines** 7 May
 Tests run as root on a complete Linux system.

 [![The Ze home page on 28 May 2026. Open it at full size](https://ze-software.net/project/year/2026-05.webp)](https://ze-software.net/project/year/2026-05.webp)

 28 May The first home page: a bird, a short text and four numbers about tests. It goes online for a talk at LINX. 5 pages
7. ### June 2026

 Ze starts to find its way across a network.

1. **1**The work on OSPF and IS-IS starts. *Started.* Tests with FRR came at once. Later fixes: July and August.
2. **2**Ze starts to detect attacks and block them. *Started.* Our own tests only.
3. **3**Ze starts to check customer routes against the public registry (IRR). *Started.* Our own tests only.

- **OSPF, IS-IS** [FRR](https://github.com/ze-software/ze/tree/main/test/interop/scenarios): neighbours find each other
- **PPPoE homes** [accel-ppp](https://github.com/ze-software/ze/tree/main/test/interop-pppoe/scenarios/01-pppoe-chap-ipv4): Ze logs in, a ping crosses

 Scenarios at the end of the month: 69

**Bugs on purpose** 7 June
 A tool changes the code. At least one test must then fail (mutation testing).

 [![The Ze home page on 11 June 2026. Open it at full size](https://ze-software.net/project/year/2026-06.webp)](https://ze-software.net/project/year/2026-06.webp)

 11 June The same page, with a new section for experimental features further down. 6 pages
8. ### July 2026

 The work on a backup router starts.

1. **1**With VRRP, a second router should take over the gateway address. *Started.* First test with another program: August.
2. **2**You can build Ze without the parts you do not use. *Started.* Our own tests only.

 No new kind of test with another program.

 Scenarios at the end of the month: 120

**RFC gate** 16 July
 Each MUST in an RFC is linked to the test that checks it.

 [![The Ze home page on 16 July 2026. Open it at full size](https://ze-software.net/project/year/2026-07.webp)](https://ze-software.net/project/year/2026-07.webp)

 16 July A new title, menus and a search. Guides, labs, comparisons and a blog now stand behind it. 613 pages
9. ### August 2026

 Many parts now work with other programs.

1. **1**Traffic crosses an IPsec tunnel. *Works in our tests.* [strongSwan, 31 July. Twenty faults fixed on 2 August.](https://github.com/ze-software/ze/tree/main/test/interop-ipsec/scenarios/psk-site-to-site)
2. **2**A home connects with PPPoE. *Works in our tests.* [pppd, 13 August.](https://github.com/ze-software/ze/tree/main/test/interop-pppoe/scenarios/02-ze-ac-pppd-client)
3. **3**IS-IS neighbours share routes. *Works in our tests.* [FRR, 5 August.](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/isis-p2p-frr)
4. **4**A backup router takes over. *Works in our tests.* [keepalived, 12 August.](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/vrrp-mastership-keepalived)
5. **5**The route server passes a route on. *Works in our tests.* [From FRR to BIRD, 16 August.](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/bgp-route-server-frr)
6. **6**Ze finds a route with the wrong origin. *Works in our tests.* [With the list from StayRTR, 12 August.](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/rtr-stayrtr)
7. **7**A customer asks, and the kernel drops an attack. *Works in our tests.* [FRR, 13 August (RFC 7999).](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/bgp-rfc7999-blackhole-frr)

- **RPKI** [StayRTR](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/rtr-stayrtr): right answers from another program's list
- **OSPF, IS-IS** [FRR](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/isis-p2p-frr): IS-IS neighbours share routes
- **Backup router** [keepalived](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/vrrp-mastership-keepalived): each takes over from the other
- **PPPoE homes** [accel-ppp, pppd](https://github.com/ze-software/ze/tree/main/test/interop-pppoe/scenarios): both sides, a ping crosses
- **IPsec** [strongSwan](https://github.com/ze-software/ze/tree/main/test/interop-ipsec/scenarios): traffic crosses the tunnel

 Scenarios at the end of the month: 162

**Record and replay** 4 August
 Ze records what a neighbour sent, and a test plays it again.

 [![The Ze home page on 16 August 2026. Open it at full size](https://ze-software.net/project/year/2026-08.webp)](https://ze-software.net/project/year/2026-08.webp)

 16 August The test numbers move down. Six things to try or read take their place. 706 pages
10. ### September 2026

 Ze can tell you why a tunnel is slow.

1. **1**It measures the largest packet each IPsec tunnel can carry. *Works in our tests.* [strongSwan, 16 September.](https://github.com/ze-software/ze/tree/main/test/interop-ipsec/scenarios/mtu-tunnel-sizing-strongswan)
2. **2**OSPF passes routes on, and MPLS carries traffic. *Works in our tests.* [FRR, 4 September. freeRtr, 23 September.](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/ospfv3-redist-frr)
3. **3**Ze starts to give PCs their IPv6 address. *Started.* Our own tests only.
4. **4**Ze starts to send a map of your network to other tools (BGP-LS). *Started.* Our own tests only.
5. **5**You can back up the configuration while Ze runs. *Started.* Our own tests only, 26 September.

- **OSPF, IS-IS** [FRR](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/ospfv3-redist-frr): both share routes with FRR
- **MPLS** [freeRtr](https://github.com/ze-software/ze/tree/main/test/interop-rsvpte/scenarios): traffic with labels arrives
- **Login servers** [FreeRADIUS](https://github.com/ze-software/ze/tree/main/test/interop-radius/scenarios): it accepts a login from Ze
- **Reports** [nfdump, sflowtool](https://github.com/ze-software/ze/tree/main/test/interop-flowexport): they can read our traffic reports

 Scenarios at the end of the month: 206

**RFCs read in full** week of 21 September
 All 174 RFCs on the list were read in full. This found rules that were missing.

 [![The Ze home page on 28 September 2026. Open it at full size](https://ze-software.net/project/year/2026-09.webp)](https://ze-software.net/project/year/2026-09.webp)

 28 September A recorded terminal comes to the top. You can watch Ze before you install it. 992 pages
11. ### October 2026

 The parts of a home router work in our lab.

1. **1**Ze logs in to a provider with PPPoE. *Works in our tests.* [accel-ppp, first on 20 June.](https://github.com/ze-software/ze/tree/main/test/interop-pppoe/scenarios/01-pppoe-chap-ipv4)
2. **2**It answers DNS questions for the local network. *Works in our tests.* [Same answers as Unbound, end of October.](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/dns-resolver-forward-unbound)
3. **3**Traffic crosses a WireGuard tunnel. *Works in our tests.* [The WireGuard of Linux, 27 October.](https://github.com/ze-software/ze/tree/main/test/interop-topology/scenarios/road-warrior)
4. **4**One set of route rules serves BGP, OSPF and IS-IS. *Started.* [A test with FRR was written. We found no result.](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/isis-import-policy-frr)

- **WireGuard** [WireGuard of Linux](https://github.com/ze-software/ze/tree/main/test/interop-topology/scenarios/road-warrior): traffic crosses the tunnel
- **Login servers** [FreeRADIUS, tac_plus-ng](https://github.com/ze-software/ze/tree/main/test/interop-tacacs): it accepts or refuses users
- **DHCP, DNS** [Kea, Unbound, Knot DNS](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/dns-resolver-forward-unbound): address renewed, same answers

 Scenarios at the end of the month: 331

**Independent judge** 26 October
 The author of a change cannot approve a weaker test. A separate AI agent decides.

 [![The Ze home page on 30 October 2026. Open it at full size](https://ze-software.net/project/year/2026-10.webp)](https://ze-software.net/project/year/2026-10.webp)

 30 October Five recordings to choose from, and a shorter page. 1,097 pages
12. ### November 2026

 A whole Internet line runs in our lab.

1. **1**A home, its access network and its provider run together. Ze plays three of the routers. *Works in our tests.* [With FreeRADIUS, 8 November.](https://github.com/ze-software/ze/tree/main/test/interop-topology/scenarios/access-up)
2. **2**A netlab lab runs with Ze routers. *Works in our tests.* Pings cross the lab, 12 November. The first files: August.
3. **3**Ze starts to announce one route in place of many. *Started.* No test with another program yet.
4. **4**One place starts to show the health of all your Ze routers. *Started.* Our own tests, with 2,000 clients, 25 November.

- **Whole networks** [FreeRADIUS, 3 Ze](https://github.com/ze-software/ze/tree/main/test/interop-topology/scenarios): a home reaches its provider

 Scenarios at the end of the month: 441

**Random fault mixes** 27 November
 Each run mixes faults in a new way, then finds the smallest case that still fails.

 [![The Ze home page on 24 November 2026. Open it at full size](https://ze-software.net/project/year/2026-11.webp)](https://ze-software.net/project/year/2026-11.webp)

 24 November The dark page now fills the whole screen. 1,251 pages
13. ### December 2026

 Ze runs on a real home line for the first time.

1. **1**A mini PC with Ze connects a laptop to the Internet, on a second line kept for tests. *On a real line.* [One test on a real line, 7 December.](https://ze-software.net/blog/testing-ze-on-my-home-router/)
2. **2**Ze asks its neighbours to use another path before it stops. *Works in our tests.* [FRR, 3 December.](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/bgp-graceful-shutdown-drain-frr)
3. **3**Two customers can use the same addresses, each in its own network instance. *Works in our tests.* [FRR, 25 December.](https://github.com/ze-software/ze/tree/main/test/interop/scenarios/ni-ospf-frr)

- **BGP** [FRR, BIRD, GoBGP](https://github.com/ze-software/ze/tree/main/test/interop/scenarios): also: FRR changes path before Ze stops

 Scenarios so far: 485

**Home Internet line** 7 December
 A mini PC with Ze on a second line, kept for tests. It also showed command line bugs to fix.

 [![The Ze home page on 26 December 2026. Open it at full size](https://ze-software.net/project/year/2026-12.webp)](https://ze-software.net/project/year/2026-12.webp)

 26 December You can start a Ze router in your browser, from the first screen. 1,214 pages

"Works in our tests" means that another program, or a real Linux kernel, agreed with Ze on the points named here, and no more. A date after a program is the day a result was recorded. A scenario is one test with other programs; the count says how many existed, not how many passed. Links open the test as it is today. The network is an example, not a customer.

Ze is pre-release. Each feature has a page which says how much of it is done, and how far it is proven.
