# Project overview

Ze began as a reimplementation of ExaBGP in Go and YANG. It has grown into a network operating system. Follow the work towards the first release.

## Where Ze stands

Ze brings routing protocols, Linux networking and operator tools together around one configuration. It grew from ExaBGP's programmable BGP model, with a broader job: configure the network, inspect its state, and expose the same operations to people and automation.

Explore the [latest features in development](https://ze-software.net/release/master/features/) on `master`. Ze is still pre-release. The [feature inventory](https://ze-software.net/release/master/reference/feature-status/) shows what you can try in a lab, what we’ve tested and where the limits are.

 [Why Ze, and where it fits](https://ze-software.net/project/why-ze/)

Recent work

## Latest development

2026-12-07 – 2026-12-31 (25 days)

Separate networks on one router, a managed VPP data plane, containers and a CLI drawn on your machine.

 [Read the latest update](https://ze-software.net/project/changes/2026-12-07/)

[Browse all update reports](https://ze-software.net/project/changes/)

Pre-release

## Before the first release

The remaining work includes correctness fixes, validation of existing behavior, and release delivery. The roadmap separates these from later features and proposals.

Work-item counts describe the backlog. They do not measure effort or production readiness.

 [Release roadmap](https://ze-software.net/project/roadmap/) [Inspect the test evidence](https://ze-software.net/release/master/quality/)

A recorded session on a real lab router

## See Ze running

Watch an ExaBGP migration, inspect BGP peers, then configure, diagnose and repair services while the same router keeps running. The recordings include the commands and their output, with transcripts you can read at your own pace.

 [Watch Ze in action](https://ze-software.net/#product-terminal) [Try the BGP quickstart](https://ze-software.net/release/master/guides/quickstart/)

[Open the continuous configuration recording and transcript](https://ze-software.net/release/master/demos/terminal/#continuous-live-configuration-showcase)

 [![Ze's terminal dashboard showing BGP peers, session states and message counters](https://ze-software.net/assets/product-dashboard.webp) Preview from Ze's published terminal recording. Open the player to watch.](https://ze-software.net/#product-terminal)

Recorded achievements

## How we got here

These recent landmarks mark capabilities that arrived in Ze. The full timeline and project history explain how the system developed.

1. 2026-12-07

 ### Network instances (VRF)

`network { instance &lt;name&gt; { ... } }` gives a set of interfaces its own routing table, with static routes, unicast BGP, OSPF, IS-IS and BFD running inside it. Experimental: LDP, RSVP-TE, VRRP and IPsec still run only in the default instance.
2. 2026-12-07

 ### MPLS L3VPN provider edge

 A network instance with a `route-distinguisher` and a `route-target` exchanges customer IPv4 and IPv6 routes with other edge routers over an MPLS backbone (RFC 4364, RFC 4659), tested against FRR. Experimental: inter-AS connections are not built.
3. 2026-12-07

 ### Containers on the router

 Ze runs OCI container images itself, without Docker, with resource limits, networks, published ports, volumes, health checks and a shell. Experimental: Linux only, and it needs root and cgroup v2.

 [Explore the milestone timeline](https://ze-software.net/project/milestones/) [From ExaBGP to Ze](https://ze-software.net/project/history/)

## How Ze is built

AI coding agents write most of Ze's code within a framework of specifications agreed before implementation, tests written before code, independent reviews and commit checks. That process is iterative: code and the checks that exercise it improve as problems are found. Checking a first version against every requirement takes time and resources, so published code can still be imperfect.

Most of this site's information is generated from the code. Its free text has more room for mistakes than protocol behavior defined by an RFC, so reports of unclear or incorrect information help improve it.

 [How Ze is developed with AI](https://ze-software.net/project/ai-development/) [**Engineering blog**Longer accounts of the design and development.](https://ze-software.net/blog/) [**Talks**Presentations about Ze and ExaBGP.](https://ze-software.net/talks/) [**Development activity**Repository history and the scope of the code.](https://ze-software.net/project/activity/)

## Get involved

Try Ze in a lab and report a failure with its configuration, trace or transcript. Documentation corrections, interoperability results, tests and focused code changes all help the project move forward.

 [Contribute to Ze](https://ze-software.net/contribute/)
