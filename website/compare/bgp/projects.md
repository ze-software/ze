# The projects in detail

## Overview

The [version table](../) gives the sources for each column. A link on a row names one
example of the operation. A cell can describe a narrower role. The language and
concurrency rows describe implementation choices. They do not predict throughput.
A first commit can be older or newer than the first release of a project.

<!-- comparison:overview -->

<!-- source: internal/component/config/yang_schema.go -- YANGSchema -->
<!-- source: internal/component/ssh/subsystem.go -- RegisterSubsystem -->
<!-- source: internal/component/api/rest/server.go -- registerRoutes -->
<!-- source: internal/component/api/grpc/server.go -- NewGRPCServer -->

FRR's [bgpd threads][frr-threads] handle work such as I/O and keepalives.
[OpenBGPD][ob-daemon] separates the session engine, decision process and parent
by privilege. Process separation answers a different question from threading.

## Engineering evidence

A test definition describes what a project can run. A harness
does not establish continuous coverage or independent certification.

| Project | Evidence | What the evidence covers |
| --- | --- | --- |
| Ze | [netlab definition][ze-lab] | In the Ze repository. No upstream netlab integration run was verified. |
| BIRD | [netlab 26.08][lab] and [current build instructions][lab-now] | The 26.08 recipe pins 2.19.1. The online guide describes a BIRD 3 build. Check the recipe in the installed netlab release. |
| FRR | [Fuzzing][frr-fuzz] and [Topotests][frr-topo] | The guide describes libFuzzer and AFL targets on a separate branch, and BGP tests with ExaBGP. The main tree has a fuzz test for IS-IS TLVs. |
| GoBGP | [Fuzz targets][go-fuzz] and [scenario tests][go-test] | Includes BGP and BMP parsers. The Zebra tests exercise Quagga integration. |
| rustbgpd | [Interop records][rust-int] | The project identifies the counterpart and workload for individual runs. |
| freeRtr | [Feature report][free] | The project records results for individual configurations, including BGP policy. |
| Ze | [Interoperability scenarios][ze-fuzz] and [propagation measurements][perf] | The scenarios define peer behavior. The timed run used two peers. |

## Positioning

**Ze** combines BGP, Linux route installation and interface configuration. Its
[plugin interface][ze-plugins] exposes commands and routing events. The project
is pre-release. Check feature maturity and reproduce the intended workload.

**BIRD** applies its [filter language][bird3] to protocol channels. [BIRD 2][bird2]
and BIRD 3 both support route-server policy. BIRD 3 adds configurable thread groups.

**FRR** combines [BGP][frr] with [OSPF][ospf4] and [IS-IS][isisfr].
Zebra coordinates routes across protocols. Check the specific daemon and enabled modules.

**OpenBGPD** uses [privilege separation][ob-daemon]. Operators can change
announcements with [bgpctl][ob-cli] or serve queries through [bgplgd][ob-lg].

**GoBGP** offers a [Go library][go-lib], [gRPC][go-grpc-client] and a CLI.
It can work with [Zebra][go-zebra] for routing table integration.

**bio-rd** exposes a [Go API][bio-api]. Its [RFC list][bio] includes route
server operation, route reflection, BMP and BGP Roles.

**ExaBGP** exchanges announcements and events with scripts. Its [commands][exa-cli]
expose Adj-RIB-In and Adj-RIB-Out. These are the routes exchanged with peers,
independent of the task of selecting a forwarding path.

**RustyBGP** uses the GoBGP configuration format and client. The [project][rusty]
documents Linux FIB programming, ECMP, route reflection, route servers and
confederations. Separate EVPN relay from MAC-VRF import and export.

**rustbgpd** documents [route-server and reflector roles][rust], including
[family-specific limits][rust-limits]. Its opt-in Linux FIB integration falls
outside its stable API contract.

**freeRtr** provides [routing and forwarding][free-os] in a router process and
can export forwarding tables to external data planes. Its [test inventory][free]
identifies individual routing and policy scenarios.
