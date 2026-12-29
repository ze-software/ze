# freeRtr's In-Process Service Set, Compared With Ze

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

freeRtr runs its network services inside the same Java process as its routing protocols. `src/org/freertr/serv/` holds 143 Java files besides `package-info.java`, and 89 classes extend `servGeneric` (`servGenList`, the container class, not counted). Each of those is a service that an operator can create with `server <type> <name>`.

Ze ships a selected set: DHCPv4, DNS (resolver, GeoDNS, AS112), TFTP and HTTP image serving, BMP, MRT, flow export, Prometheus, looking glass, L2TP and PPPoE access, and a container runtime for the rest. The two projects differ in intent more than in presence: freeRtr implements every protocol it can, Ze implements what a router operator needs and leaves the rest to containers.

## The servGeneric Base Class

Every freeRtr service inherits from `servGeneric`:

```java
// src/org/freertr/serv/servGeneric.java (shortened)
public abstract class servGeneric implements cfgGeneric, Comparable<servGeneric> {
    public String srvName;
    protected int srvPort;
    protected int srvProto;
    public cfgVrf srvVrf;
    public cfgIfc srvIface;
    protected int srvTotLim;   // limit of all clients
    protected int srvPerLim;   // limit of one client
    protected int srvNetLim;   // limit of one subnet
    protected rtrBlackhole srvBlckhl4;
    protected int secProto = 0;
```

So every service gets the same options for free: VRF, interface, port, IPv4 or IPv6, TCP, UDP, LUDP, DCCP or SCTP, a wrapper (`security protocol` ssh, tls, dtls, telnet or rlogin), certificates including ML-DSA, client limits, and a check against a shared blackhole list. Subclasses implement the protocol only. A service opens its port with `genStrmStart()` or `genDgrmStart()` in the transport stack of its VRF.

```
server dns dns
 zone test.corp defttl 43200
 rr ip4a.test.corp ip4a 1.1.1.1
 vrf v1
 exit
```

(from `cfg/serv-dns01.tst`)

## Service-by-Service Comparison

"None" means a case-insensitive search of `internal/component/`, `internal/plugins/`, `internal/core/` and `features/` found no implementation. Port-name tables and conntrack helpers do not count as one.

### Infrastructure

| Service | freeRtr | Ze |
|---------|---------|-----|
| DNS | `servDns`: authoritative zones, recursion, zone transfer | `service dns-resolver` (`internal/plugins/dnsresolver`), `geodns`, `as112`. No general zone hosting and no zone transfer |
| DHCPv4 | `servDhcp4` | `service dhcp-server` (`internal/plugins/dhcpserver`), with shared networks and PXE options |
| DHCPv6 | `servDhcp6` | Client only, with prefix delegation. No server |
| NTP | `servNtp` | Client only (`internal/plugins/ntp`) |
| RADIUS, TACACS+ | `servRadius`, `servTacacs` (servers) | Clients only (`internal/component/radius`, `tacacs`) |
| LDAP | `servLdap` | None |
| Syslog | `servSyslog` (collector) | Sends to remote hosts. No collector |
| SNMP | `servSnmp` | None. gNMI, Prometheus and REST instead |
| NetFlow | `servNetflow` | Exporter: sFlow v5, NetFlow v9, IPFIX (`internal/plugins/flowexport`). No collector |

### Access and Applications

| Service | freeRtr | Ze |
|---------|---------|-----|
| CLI access | `servTelnet` with an ssh, tls or telnet wrapper; `servRexec` | SSH only (`internal/component/ssh`) |
| HTTP | `servHttp`: virtual hosts, streaming, and SSTP, AnyConnect and Forti VPN endpoints | Web UI, looking glass, REST, and `service image-server` for boot files. No general web server |
| TFTP | `servTftp` | `service tftp-server`, read-only (`internal/plugins/tftpserver`) |
| FTP, SMTP, IMAP, POP3, IRC, SIP, Gopher, Whois server, LPD, Plan 9, RFB, iSCSI, Direct Connect | One class each | None. Whois exists as a client |

### Tunnels and Subscriber Access

| Service | freeRtr | Ze |
|---------|---------|-----|
| L2TPv2 | `servL2tp2` | LNS and LAC (`internal/component/l2tp`), with RADIUS |
| PPPoE | An interface feature, not a `serv` class | Access concentrator and client (`features/pppoe-access.md`) |
| GRE, VXLAN | `servGre`, `servVxlan` | Configured interfaces: gre, gretap, ip6gre, ip6gretap, ipip, sit, ip6tnl, ipip6, vxlan, WireGuard (`internal/component/iface`) |
| L2TPv3, L2F, PPTP, GTP, Geneve, EoIP, EtherIP, ERSPAN, AMT, CAPWAP, LWAPP | One class each | None as a configurable tunnel |
| MPLS over IP or UDP, SR over Ethernet | `servMplsIp`, `servMplsUdp`, `servSrEth` | None found |
| Packet over TCP, UDP, DTLS or text | `servPckO*` | None |

### Routing Data and Operations

| Service | freeRtr | Ze |
|---------|---------|-----|
| BMP | `servBmp2mrt`: receives BMP, writes MRT, can relay | Receiver and sender (`internal/component/bgp/plugins/bmp`) |
| MRT | `servMrt2bgp` serves a file as a BGP peer | Records updates, messages and table dumps in the daemon. The development launcher injects, replays, and serves files to peers that connect (`./le mrt serve`, `docs/guide/mrt-analysis.md`) |
| RPKI | `servRpki`: acts as an RTR cache, with ROA, ASPA and router keys | RTR client, with validation and ASPA policy. Not a cache |
| BGP proxy | `servBgproxy` | None |
| Prometheus | `servPrometheus` | Built in, with OS metrics (`internal/component/telemetry`) |
| Streaming telemetry | `servStreamingMdt` | gNMI Subscribe, ONCE and STREAM |
| Nagios NRPE, TWAMP, MPLS OAM | `servNrpe`, `servTwamp`, `servMplsOam` | None |
| Honeypot | `servHoneyPot` | None. Ze detects anomalies and volumetric attacks instead |
| Looking glass | Tcl and HTML pages in `misc/lookingglass/` for the HTTP server | Component with a birdwatcher-compatible API (`internal/component/lg`) |

### Controllers and Relays

| Service | freeRtr | Ze |
|---------|---------|-----|
| P4, OpenFlow | `servP4lang` exports forwarding to external dataplanes, `servOpenflow` | None. Ze programs the Linux kernel, or VPP (unsupported in the first release) |
| PCEP | `servPcep` | None |
| SD-WAN | `servSdwan` | None |
| Stacking | `servStack` | None |
| Load balancer, port forwarder, UDP forwarder, SOCKS, multiplexers | One class each | Destination NAT through the firewall. No proxy services |
| UPnP, voice, modem, serial tunnels, X.25 | One class each | None |
| Echo, discard, daytime, chargen, quote, time | One class each | None |

## freeRtr Services Worth Noting

- **`servBmp2mrt` and `servMrt2bgp`** together capture and replay routing history without external tools. Any BGP speaker can peer with `servMrt2bgp` and receive the file's updates. Ze can do the same with `./le mrt serve`, but that is a development tool, not a service an operator configures on the router.
- **`servHoneyPot`** logs each connection with information about the source, can pretend to be a closed port or a small web server, and can add the source to a blackhole list that other services check.
- **`servRpki`** can serve prefixes from the configuration, a JSON file or another RPKI process, so one router can be the cache for its neighbours.
- **`servP4lang`** is the largest: `servP4langConn.java` alone is over 5,000 lines. It is how freeRtr reaches hardware speed.

## How Ze Structures the Same Problem

There is no single service base class. Services are plugins under `internal/plugins/` that add their configuration to `/service` by YANG augmentation: `as112`, `dhcp-server`, `dns-resolver`, `geodns`, `image-server` and `tftp-server`. Management listeners (SSH, web, REST, gRPC, gNMI, MCP, looking glass, telemetry) are separate components.

What `servGeneric` gives by inheritance, Ze gives through shared pieces:

| Need | Ze mechanism |
|------|--------------|
| Source access lists | Shared YANG grouping `policy:source-access` (`features/service-source-access-lists.md`) |
| Several listeners per service | Named `server` lists with conflict checks (`features/named-service-listeners.md`) |
| VRF | Network instances (`features/network-instance.md`). Coverage differs by service: the BMP receiver runs in the default instance only |
| Leaving a service out | Build tags listed in `feature-gates.txt` |
| Anything Ze does not implement | OCI containers supervised by Ze (`internal/plugins/container`, `features/containers.md`) |

## Trade-offs

**freeRtr's advantages.** Direct object references between services and routing tables, with no protocol between them. Uniform options, so a new service gets VRF, TLS and limits without extra code. One configuration language and one file to deploy. Far more protocols.

**freeRtr's costs.** All services share one JVM, so a service that uses too much memory or CPU affects routing. Updating one service means restarting the router. Virtual device contexts (`cfgVdc`) can separate whole routers, not single services.

**Ze's position is in between.** Most built-in services also run inside the daemon, so the shared-process argument applies to Ze too. Several plugins contain a panic to the task that raised it (`panic_guard.go` in DHCP, TFTP, IS-IS, LDP, OSPF, RSVP-TE and VRRP), plugins can run as separate processes, and containers isolate third-party software. The uniformity is weaker: an operator cannot assume that every service takes the same VRF or TLS options.

## What freeRtr Offers and Ze Does Not

In rough order of relevance to a router operator: a DHCPv6 server, an NTP server, SNMP, TWAMP, MPLS ping and traceroute, authoritative zone hosting, an RTR cache, PCEP, and hardware forwarding through P4.

The rest of the list (mail, IRC, Gopher, iSCSI, voice) suits freeRtr's role as a research and teaching router. In Ze a container covers those cases.
