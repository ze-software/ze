# Changes

What shipped in Ze, newest first: update reports, mined from git history and posted to Discord's `ze-news`. Each update lists the areas it touched; click an update for the full write-up. Ze is pre-release, so the configuration syntax can still change, and the [roadmap](../roadmap/) tracks the path to a stable release. For the landmark features on a timeline, see [Milestones](../milestones/).

## [2026-12-07 – 2026-12-31 (25 days)](2026-12-07/index.md)

This update covers more than three weeks, up to the last day of 2026, and it is the largest so far. One Ze router can now keep several networks apart, Ze manages its own VPP data plane, and it runs containers without Docker. The CLI is drawn on your own machine, and an AI assistant can help on a router which has no Internet access. All of these are experimental, and people running `main` should read "Changes to check" before upgrading, starting with the one about SSH.

Areas: BGP, OSPF, IS-IS, MPLS, LDP, RSVP-TE, BFD, BMP, VRRP, Graceful Restart, Route Server, Redistribution, L2TP, PPPoE, DHCP, NTP, DNS, RADIUS, TACACS+, VPP, Interfaces, Firewall, IPsec, AAA, RBAC, Security, API, MCP, gNMI, Plugins, ExaBGP Migration, Flow Export, Telemetry, Looking Glass, Diagnostics, CLI, Config, Config Editor, Web UI, Appliance, Installer, Kernel, Interop, RFC Compliance, Milestone

## [2026-11-30 – 2026-12-07 (8 days)](2026-11-30/index.md)

This week reshaped route policy, CLI filtering, service authentication and signing keys, and added coordinated routing drain on shutdown, so please review the changes below and run `ze config validate` before upgrading. There are 152 release work items left before the first release, down from 199 last week. 31 items were completed or dropped, 20 moved to after the release, and 4 new ones were added. That leaves 515 items planned for after the release. These numbers compare the list at both ends of the week, so anything added and finished in between does not appear, and they count items rather than release readiness. The full list is on the roadmap: https://ze-software.net/project/roadmap/

Areas: BGP, BMP, OSPF, IS-IS, MPLS, VRRP, Graceful Restart, ExaBGP Migration, Firewall, IPsec, PPPoE, L2TP, gNMI, Looking Glass, MCP, Web UI, CLI, Config, Plugins, Installer, Kernel, Storage, Diagnostics, Security, Interop, RFC Compliance

## [2026-11-23 – 2026-11-30 (8 days)](2026-11-23/index.md)

A lot of configuration changed this week, starting with how plugins are set up, so please read the changes below and run `ze config validate` before upgrading. There are 199 things left to do before the first release, down from 307 last week. Most of that drop comes from 83 items moved to after the release, since they can wait. 46 others were completed or dropped, and 20 new ones were added. That leaves 484 items planned for after the release. These numbers compare the list at the start and the end of the week, so anything added and finished within the week does not appear. The full list is on the roadmap: https://ze-software.net/project/roadmap/

Areas: BGP, RPKI, Flowspec, Graceful Restart, Route Server, IPsec, PPPoE, L2TP, RADIUS, Fleet, Plugins, Looking Glass, Firewall, AAA, Config, CLI, Security, RFC Compliance

## [2026-11-09 – 2026-11-23 (15 days)](2026-11-09/index.md)

This update covers two weeks, and several BGP defaults changed to follow the RFCs, so please read the changes below before upgrading. The work left is kept as a list of items, each either required before the first release or planned for after it. 307 items are now required, up from 298, and 373 are planned for later, up from 348. 49 required items were added, 39 left the list and one moved to the later list. The numbers compare both ends of the period, so an item added and completed in between is not counted, and they count work items, not how close the release is: https://ze-software.net/project/roadmap/

Areas: BGP, RPKI, Graceful Restart, IPsec, L2TP, PPPoE, RADIUS, VPP, gNMI, MCP, Fleet, Appliance, Firewall, Config, CLI, Security, RFC Compliance

## [2026-10-25 – 2026-11-09 (16 days)](2026-10-25/index.md)

This update covers two weeks, and a number of the changes can break a working configuration. Following RFC 8212, an eBGP peer with no policy configured no longer receives or announces any route, and the routing policy which lived under BGP is now shared by every protocol. Please read the changes below before upgrading. The work left is kept as a list of items, each either required before the first release or planned for after it. 298 items are now required, up from 240, and 348 are planned for later, up from 273. Most of the 71 new required items came from searching the code for errors which were ignored rather than reported, and 12 left the list. The numbers compare both ends of the period, so an item added and completed in between is not counted, and they count work items, not how close the release is: https://ze-software.net/project/roadmap/

Areas: BGP, Route Server, RPKI, IS-IS, OSPF, Redistribution, CPE, PPPoE, L2TP, RADIUS, IPsec, DNS, DHCP, Firewall, gNMI, Config, CLI, RFC Compliance, Security

## [2026-10-12 – 2026-10-25 (2 weeks)](2026-10-12/index.md)

This update covers two weeks. Many settings that Ze used to accept and then silently ignore are now refused, so please read the changes below before upgrading. The release queue is now sorted into correctness fixes, validation and delivery work. It holds 240 required items and 273 nice-to-have, up from 202 and 224. 79 required items joined, most of them defects found by reviewing the code area by area, and 41 left, either finished or moved to after the release. The counts compare the two ends of the period, so an item added and finished in between is missed, and they count work items rather than readiness: https://ze-software.net/project/roadmap/

Areas: BGP, Flowspec, OSPF, BFD, VRRP, DHCP, IPsec, L2TP, RADIUS, VPP, Config, CLI, API, ExaBGP Migration, RFC Compliance, Quality Improvement

## [2026-10-05 – 2026-10-11 (1 week)](2026-10-05/index.md)

A week on configuration safety, the public API and the appliance kernel, with fixes across BGP, RSVP-TE and IKEv2. Several changes need a look before upgrading, listed first. The release queue closed the week at 202 required work items and 224 nice-to-have, against 213 and 221 at the start. 12 required items joined and 23 left. Most of those that left were behaviour that shipped earlier and gained its end-to-end proof this week. The additions are the appliance kernel, live BGP reconfiguration and gaps the RFC checking found. This is an inventory preview. It reads two endpoints, so an item added and finished inside the same week never appears in it, and the counts measure work items rather than readiness: https://ze-software.net/project/roadmap/

Areas: BGP, RSVP-TE, IPsec, Config, Config Editor, CLI, API, YANG, Appliance, Kernel, Looking Glass, Diagnostics, RFC Compliance, Quality Improvement

## [2026-09-28 – 2026-10-04 (1 week)](2026-09-28/index.md)

A week of fixes found by checking Ze against the RFCs: BGP route selection for ADD-PATH and VPN routes, graceful restart, BFD, OSPF flooding and LDP sessions. Five changes need a look before upgrading, listed in their own section. The release queue closed the week at 213 required work items and 221 nice-to-have, against 191 and 219 at the start. 24 items joined and none left. Eleven of the required additions are defects found this week, and seven more split the RFC fix work by area. The rest are update authenticity, an SRv6 forwarding path and two tooling items. This is an inventory preview. It reads two endpoints, so an item added and finished inside the same week never appears in it, and the counts measure work items rather than readiness: https://ze-software.net/project/roadmap/

Areas: BGP, OSPF, BFD, LDP, L2TP, PPP, RADIUS, IPsec, RSVP-TE, Flow Export, API, Graceful Restart, RFC Compliance, Quality Improvement

## [2026-09-21 – 2026-09-27 (1 week)](2026-09-21/index.md)

Ze can back up and restore its configuration store, including on a running router. BGP gained AIGP and BGP-LS export, and every RFC Ze implements has now been read end to end. The release queue closed the week at 191 required work items and 219 nice-to-have, against 157 and 183 at the start. 74 items joined and 4 left. Almost everything that joined is a defect or a missing behavior found by reading the RFCs end to end. Three of the four that left are the backup and restore work below. This is an inventory preview. It reads two endpoints, so an item added and finished inside the same week never appears in it, and the counts measure work items rather than readiness: https://ze-software.net/project/roadmap/

Areas: Storage, Config, BGP, RPKI, Flowspec, OSPF, Graceful Restart, VRRP, LDP, IPsec, ExaBGP Migration, RFC Compliance, Quality Improvement

## [2026-09-14 – 2026-09-20 (1 week)](2026-09-14/index.md)

Ze measures the path MTU to a peer now, and sizes every IPsec tunnel from what it measured. Two of the week's fixes are worth a maintenance window: Graceful Restart told every peer that Ze preserved nothing, and RPKI reported origin validation as active with no cache server reachable. The release queue closed the week at 157 required work items and 183 nice-to-have, against 141 and 181 at the start. Four items left it when the path MTU work finished, and most of what joined is checking work. This is an inventory preview. It reads two endpoints, so an item added and finished inside the same week never appears in it, and the counts measure work items rather than readiness: https://ze-software.net/project/roadmap/

Areas: Diagnostics, IPsec, Security, OSPF, IS-IS, BGP, Graceful Restart, RPKI, BFD, Interfaces, Firewall, ExaBGP Migration, RFC Compliance, Quality Improvement

## [2026-09-07 – 2026-09-13 (1 week)](2026-09-07/index.md)

Five new capabilities: BFD strict mode, OSPF costs priced from link speed, VRRP groups that track an uplink, an IPv6 Router Advertisement sender, and certificate revocation checking on IKE logins. The biggest fix was in BGP. Ze was rewriting AS numbers out of routes it relayed.

Areas: BGP, BFD, OSPF, VRRP, Interfaces, Security, IPsec, PPPoE, RADIUS, DDoS, Config, RFC Compliance, Quality Improvement

## [2026-08-31 – 2026-09-06 (1 week)](2026-08-31/index.md)

Reading the standards documents end to end is finding real defects faster than it is finding paperwork, and most of the week went on fixing what it found. Three of them mattered: an authentication bypass on IKE logins, a redistribute block that discarded every route from every peer, and subscriber IPv6 that never worked at all.

Areas: BGP, OSPF, Flowspec, Redistribution, ExaBGP Migration, Security, IPsec, RADIUS, AAA, L2TP, PPPoE, Interfaces, Firewall, CLI, Config, RFC Compliance, Quality Improvement

## [2026-08-24 – 2026-08-30 (1 week)](2026-08-24/index.md)

Fixing the remaining standards compliance gaps was the plan for the week. Instead, most of the time went on build and test tooling: the Makefile and 256 shell and Python scripts are gone, replaced by Go, and that move is still in progress. Output formatting also moved from flags to pipe operators, and a TACACS+ authentication bypass was fixed.

Areas: CLI, BGP, Flowspec, RSVP-TE, VRRP, PPPoE, IPsec, TACACS+, AAA, Config, Firewall, Fleet, RFC Compliance, Quality Improvement

## [2026-08-17 – 2026-08-23 (1 week)](2026-08-17/index.md)

The CLI gained a clearer BGP workflow, traffic tools gained history and source-AS context, and IPsec changes now reach running tunnels.

Areas: BGP, CLI, API, Flow Export, DDoS, IPsec, Firewall, Appliance, RFC Compliance, Quality Improvement

## [2026-08-10 – 2026-08-16 (1 week)](2026-08-10/index.md)

Web and Looking Glass rewrites, remote-triggered blackholing, dynamic BGP peer repairs, authenticated PPPoE and another standards pass shaped the week.

Areas: BGP, Route Server, RPKI, PPPoE, BNG, IPsec, DNS, Config, Web UI, Looking Glass, Appliance, Interfaces, RFC Compliance, Interop, Quality Improvement

## [2026-08-03 – 2026-08-09 (1 week)](2026-08-03/index.md)

Ze is being checked against the RFCs it implements, one MUST at a time, and that is where most of this week's work came from. BGP took the largest share. IS-IS learned to answer a purge of its own LSP, gNMI stopped serving unauthenticated writes, and web and DNS listeners can now carry an operator's own certificate.

Areas: BGP, IS-IS, IPsec, DDoS, RADIUS, L2TP, Interfaces, DNS, gNMI, MCP, Looking Glass, Web UI, CLI, Config, Appliance, Storage, Diagnostics, Telemetry, Security, RFC Compliance, Interop, Under the Hood, Quality Improvement

## [2026-07-27 – 2026-08-02 (1 week)](2026-07-27/index.md)

IPsec was the centre of the week. Ze ran against strongSwan and twenty defects came out. EAP-TLS worked with another implementation for the first time. The BGP announce path went from two encoders to one. OSPF, BMP, MRT and the MCP server each took correctness work.

Areas: IPsec, Security, Interop, BGP, Route Server, Flowspec, BMP, MRT, OSPF, MCP, CLI, Web UI, Plugins, L2TP, VPP, Storage, Diagnostics, Performance, DNS, IS-IS, RFC Compliance, Under the Hood, Quality Improvement

## [2026-07-20 – 2026-07-26 (1 week)](2026-07-20/index.md)

Ze has left Codeberg for GitHub. Beyond the move: protocol correctness, a security triage over the code-scanning backlog, and build-time feature gates that let a deployment ship only the code it runs.

Areas: BGP, Route Server, Graceful Restart, BMP, OSPF, L2TP, IPsec, Firewall, DDoS, CoS, Security, AAA, Installer, Interfaces, Config, CLI, Feature Gates, Plugins, Storage, RFC Compliance, Under the Hood, Quality Improvement

## [2026-07-13 – 2026-07-19 (1 week)](2026-07-13/index.md)

A busy routing week brought VRRP, BGP multipath in the FIB, BMP Loc-RIB monitoring, tighter RPKI policy, and several management-plane security fixes.

Areas: BGP, VRRP, RPKI, BMP, CLI, Looking Glass, Security, AAA, IPsec, L2TP, Firewall, Appliance, RFC Compliance, Performance, Under the Hood

## [2026-07-06 – 2026-07-12 (1 week)](2026-07-06/index.md)

A dense week across VPN, DNS, subscriber access, the VPP data plane, the web UI, and observability.

Areas: IPsec, DNS, L2TP, PPPoE, DDoS, VPP, Web UI, RADIUS, RBAC, Looking Glass, Telemetry, MRT, MCP, Appliance, Interop, Under the Hood

## [2026-07-01 – 2026-07-06 (6 days)](2026-07-01/index.md)

This week's changes cover DNS, traffic security, routing, and the CLI.

Areas: DNS, Anomaly Detection, BGP, OSPF, Redistribution, MPLS, CLI, Security, VPP, Under the Hood

## [2026-06-25 – 2026-07-01 (1 week)](2026-06-25/index.md)

Shipped across security, the appliance, routing, and observability this week.

Areas: BGP, IS-IS, OSPF, DNS, L2TP, Control-Plane, DDoS, Appliance, Feature Gates, Installer, Under the Hood

## [2026-06-22 – 2026-06-28 (1 week)](2026-06-22/index.md)

Focused on trimming attack surface and rounding out OSPF.

Areas: Web UI, BGP, IS-IS, OSPF, Telemetry, Feature Gates, Installer, Kernel

## [2026-06-15 – 2026-06-21 (1 week)](2026-06-15/index.md)

Ze gained native IS-IS, MPLS gained fast reroute, and firewall rules can now use prefixes from the IRR.

Areas: CLI, BGP, Flowspec, IS-IS, MPLS, RSVP-TE, Firewall, Appliance, Installer, Interfaces

## [2026-06-08 – 2026-06-14 (1 week)](2026-06-08/index.md)

A week of operator-facing polish: the Web Workbench UI, SR-Policy and IRR-based filtering in BGP, per-subscriber CoS, and a talk at LINX.

Areas: CLI, Web UI, BGP, CoS, Installer, Under the Hood, Presentation: LINX 126

## [2026-06-01 – 2026-06-07 (1 week)](2026-06-01/index.md)

The CLI grammar rollout finished, MRT tooling arrived, and a handful of quiet-but-important reliability bugs got fixed.

Areas: CLI, Config, BGP, RPKI, L2TP, MRT, Appliance, Installer, Quality Improvement

## [2026-05-25 – 2026-05-31 (1 week)](2026-05-25/index.md)

MPLS gained a full label-switching stack, flow export and gNMI were added, and configuration commits became transactional.

Areas: CLI, Config, BGP, LDP, MPLS, RSVP-TE, gNMI, Flow Export, Appliance, Installer

## [2026-05-18 – 2026-05-24 (1 week)](2026-05-18/index.md)

A full native IPsec/IKEv2 VPN stack, a route server for IXPs, and a big allocation-hunting pass across the BGP hot path.

Areas: CLI, BGP, Flowspec, Route Server, RPKI, L2TP, PPPoE, Diagnostics, IPsec, Appliance, Installer, Performance

## [2026-05-11 – 2026-05-17 (1 week)](2026-05-11/index.md)

CPE features round out, interface config gets restructured, and RPKI gains ASPA path verification.

Areas: Web UI, BGP, MPLS, RPKI, CPE, DHCP, PPPoE, Telemetry, Interfaces, Under the Hood

## [2026-05-04 – 2026-05-10 (1 week)](2026-05-04/index.md)

Ze gained a fleet management tool for appliances and a PPPoE access concentrator this week, alongside VPP-backed NAT and ACLs.

Areas: BNG, PPP, PPPoE, RADIUS, Diagnostics, Firewall, Appliance, Fleet, Kernel, VPP

## [2026-04-27 – 2026-05-03 (1 week)](2026-04-27/index.md)

Interface configuration now rolls back cleanly on failure, the web UI got a dedicated CLI page, and traffic-control state survives more edge cases.

Areas: CLI, Web UI, BGP, CoS, L2TP, API, Telemetry, Interfaces, Under the Hood

## [2026-04-20 – 2026-04-26 (1 week)](2026-04-20/index.md)

Security hardening, a new diagnostics subsystem, and a redesigned operator web UI headline this week.

Areas: Web UI, BFD, BGP, MCP, Diagnostics, Telemetry, Firewall, Security, Performance, VPP

## [2026-04-13 – 2026-04-19 (1 week)](2026-04-13/index.md)

A complete L2TP/PPP access stack, TACACS+ and pluggable AAA, a VPP dataplane, and new nftables/tc firewall backends.

Areas: CoS, L2TP, PPP, AAA, Firewall, TACACS+, Interfaces, Performance, Under the Hood, VPP

## [2026-04-06 – 2026-04-12 (1 week)](2026-04-06/index.md)

A full BFD engine, BGP route reflection and policy filters, a REST/gRPC config editor, WireGuard support, and a talk at Net Manchester.

Areas: Config Editor, BFD, BGP, DHCP, API, Appliance, Interfaces, Presentation: Net Manchester

## [2026-03-30 – 2026-04-05 (1 week)](2026-03-30/index.md)

A full interface management subsystem, offline DNS/RIR resolution tooling, config-driven plugin loading, BGP healthcheck and long-lived graceful restart support, and a Looking Glass overhaul.

Areas: CLI, Config, BGP, Graceful Restart, DHCP, DNS, Plugins, Looking Glass, Interfaces, Under the Hood

## [2026-03-23 – 2026-03-29 (1 week)](2026-03-23/index.md)

A web interface, fleet management and redistribution filtering were added, alongside fixes to routing protocol behavior.

Areas: Web UI, BGP, Redistribution, DNS, MCP, Plugins, Telemetry, Security, Fleet, Performance

## [2026-03-16 – 2026-03-22 (1 week)](2026-03-16/index.md)

RPKI route origin validation was added, alongside improvements to BGP standards compliance, the CLI, and daemon security.

Areas: CLI, YANG, BGP, Graceful Restart, RPKI, Plugins, Security, Interop

## [2026-03-09 – 2026-03-15 (1 week)](2026-03-09/index.md)

A big week for access, config safety, and BGP session security.

Areas: CLI, Config, Config Editor, Graceful Restart, Telemetry, RBAC, Security, Storage

## [2026-03-02 – 2026-03-08 (1 week)](2026-03-02/index.md)

Ze gained best-path selection and outbound route tracking, alongside improvements to the CLI and editor.

Areas: CLI, Config Editor, BGP, Graceful Restart, Quality Improvement, Under the Hood

## [2026-02-23 – 2026-03-01 (1 week)](2026-02-23/index.md)

A route-server-focused week: reliability fixes for BGP Route Server under load, a new external plugin protocol option, and systematic config validation.

Areas: Config, BGP, Route Server, Plugins, Chaos, Under the Hood

## [2026-02-16 – 2026-02-22 (1 week)](2026-02-16/index.md)

A hard round of route reflector hardening, a live web dashboard for the chaos tool, and a batch of BGP protocol and config improvements.

Areas: Config, BGP, Plugins, Chaos, Under the Hood, IETF Draft: ATTR_TOMBSTONE

## [2026-02-09 – 2026-02-15 (1 week)](2026-02-09/index.md)

A new chaos-testing tool, matured config reload, RFC 7606 enforcement, and a hot-path allocation cleanup.

Areas: Config, Config Editor, BGP, ExaBGP Migration, Plugins, Chaos, Performance, Quality Improvement

## [2026-02-02 – 2026-02-08 (1 week)](2026-02-02/index.md)

Mostly spent on the config editor, a new capability, and a round of decode/RIB bug fixes.

Areas: Config Editor, BGP, ExaBGP Migration, Plugins, Quality Improvement

## [2026-01-26 – 2026-02-01 (1 week)](2026-01-26/index.md)

Config work, the ExaBGP migration path, and correctness fixes across the wire.

Areas: CLI, Config, Config Editor, BGP, Flowspec, ExaBGP Migration, Plugins, Quality Improvement, Storage, Under the Hood

## [2026-01-19 – 2026-01-25 (1 week)](2026-01-19/index.md)

A big architecture week: Ze split into a hub process and a BGP child process, gained live config reload, and got a documented plugin SDK.

Areas: CLI, Config, Config Editor, YANG, BGP, Plugins, Quality Improvement, Under the Hood

## [2026-01-12 – 2026-01-18 (1 week)](2026-01-12/index.md)

A week focused on Graceful Restart, ExaBGP migration tooling, and logging.

Areas: Config, BGP, Graceful Restart, API, ExaBGP Migration, Plugins, Diagnostics

## [2026-01-05 – 2026-01-11 (1 week)](2026-01-05/index.md)

This week rounded out route-refresh, ADD-PATH and VPN/labeled-unicast support in the plugin API, alongside a batch of BGP correctness fixes.

Areas: BGP, Flowspec, Graceful Restart, MPLS, API, Plugins, Quality Improvement

## [2025-12-29 – 2026-01-04 (1 week)](2025-12-29/index.md)

Route-family coverage rounded out (labeled-unicast, MPLS VPN, MUP, route reflection), a batch of protocol-correctness fixes, and a security-relevant change to how Ze listens for BGP sessions.

Areas: CLI, Config, Config Editor, BGP, Flowspec, MPLS, Route Server, Security, Quality Improvement

## [2025-12-22 – 2025-12-28 (1 week)](2025-12-22/index.md)

This week's BGP engine changes improve route encoding and session reliability, and introduce an API for controlling peers from other programs.

Areas: BGP, Flowspec, API, Plugins, Quality Improvement

## [2025-12-15 – 2025-12-21 (1 week)](2025-12-15/index.md)

The first tracked week of development on Ze. In seven days the BGP engine went from nothing to a config-driven daemon that speaks the wire protocol, holds a RIB, and tests itself against ExaBGP.

Areas: CLI, Config, Config Editor, BGP, Flowspec, API, ExaBGP Migration
