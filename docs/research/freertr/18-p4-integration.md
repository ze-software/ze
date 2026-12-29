# freeRtr's P4 Integration

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

P4 is a language for describing how a device parses and forwards packets. A P4 program defines headers, a parser, match-action tables and control flow. A compiler turns it into a program for a target, such as the BMv2 software switch or a Tofino ASIC, and a control plane fills the tables at run time.

freeRtr drives P4 targets through its own text protocol, not P4Runtime. The Java side is the server. A Python "forwarder" connects to it, reads commands, and programs the switch through that target's own API.

```
freeRtr (servP4lang, TCP 9080)  <--text-->  forwarder.py     <--P4Runtime-->   BMv2
                                <--text-->  bf_forwarder.py  <--BF Runtime-->  Tofino
                                <--text-->  p4dpdk, p4xdp and other C programs
```

The Tofino forwarder uses BF Runtime over gRPC (`rare/bf_grpc_client`). Only BMv2 uses P4Runtime.

## The Server

The `serv/servP4lang*.java` files total 9904 lines, of which `servP4langConn.java` is 5387 and `servP4lang.java` 2136. The server holds what it exports:

```java
public class servP4lang extends servGeneric implements prtServS, servGenFwdr, ifcUp {
    public final static int port = 9080;
    protected servP4langConn conn;
    protected tabGen<servP4langVrf> expVrf = new tabGen<servP4langVrf>();
    protected tabGen<servP4langIfc> expIfc = new tabGen<servP4langIfc>();
    protected tabGen<servP4langNei> neighs = new tabGen<servP4langNei>();
    protected tabGen<servP4langBr> expBr = new tabGen<servP4langBr>();
    protected int expDelay = 1000;
}
```

One connection is active at a time. After negotiation it loops:

```java
for (;;) {
    if (doReports()) {                  // read what the data plane says
        break;
    }
    doExports();                        // send what changed
    lower.notif.sleep(lower.expDelay);  // up to 1 s, less if a table changes
}
```

The loop is not purely periodic: a change in an exported VRF's tables wakes `notif`.

## Negotiation

The data plane speaks first:

| Message | Use |
|---------|-----|
| `platform`, `capabilities` | Stored and shown to the operator |
| `portname` | Front panel names for port numbers |
| `fecname`, `anegname`, `flwctrname` | Names for error correction, auto-negotiation and flow control modes |
| `cpuport` | The port for punted packets |
| `dynrange`, `vrfrange`, `neirange` | Number ranges the control plane may assign from |
| `dataplane-say` | Free text for the log |
| `nomore` | End of negotiation |

The ranges are enforced: negotiation fails if they are invalid. The platform and capabilities are for information: the code stores and displays them, and each engine handles what it cannot do itself.

## What Is Exchanged

**Control plane to data plane**: routes, labels, neighbours, bridge entries, ACLs, NAT, QoS, policy routing, flowspec, multicast, tunnels, encryption state, and port settings such as speed and error correction.

**Data plane to control plane**: link state, port counters, counters per table entry (routes, labels, neighbours, ACLs, NAT, tunnels, POLKA, MACsec and others), ethertype statistics, inspection sessions, free-form statistics, and transceiver data on request (`xcvrs`). Punted packets arrive separately, through the CPU port interface.

The reports let freeRtr show hardware counters in its normal `show` commands, and the operator does not see which engine is behind.

### CPU port encapsulation

`ifc/ifcP4cpu.java` (101 lines) is a VLAN-like interface type with a 4-byte header that carries a 31-bit port number. With `encapsulation p4cpu`, an interface splits packets from a data plane's CPU port into sub-interfaces. `cfg/conn-p4lang03.tst` tests it.

## Tofino (`misc/p4bf/`)

The program targets TNA, with a compile-time switch for Tofino 1 and 2:

```p4
#if __TARGET_TOFINO__ == 2
#include <t2na.p4>
#else
#include <tna.p4>
#endif
```

It comes from the RARE project and is large: the ingress control applies about 30 blocks (fragments, VLAN, SGT, ACL, rate, QoS, VRF, POLKA, NSH, MPLS, flowspec, NAT, policy routing, bridging, IPv4, IPv6, tunnels, multicast, control-plane policing, rewrites, bundles), and egress handles multicast, next hop, VLAN and SGT.

**No single image has all of it.** Each feature is behind a `HAVE_` define, and `misc/p4bf/profiles/` holds 23 profiles that choose sets that fit the chip. A user picks a profile and gives up the rest. This is a limit of the hardware.

## BMv2 (`misc/p4bmv2/`)

`router.p4` targets the simpler `v1model` architecture. It is a **separate source tree** from the Tofino program, with a similar layout and its own feature progress. A test on BMv2 exercises the Java exporter and the protocol, not the Tofino program.

## Configuration

```
server p4lang <name>
 export-vrf <vrf> [number]
 export-bridge <number>
 export-port <ifc> <dynamic|number> [speed] [fec] [autoneg] [flowctrl]
 export-srv6 <ifc>
 export-socket
 export-copp4 / export-copp6 <acl>     ! control-plane policing
 export-names                          ! use interface names
 export-interval <ms>
 filter-list4 / filter-list6           ! prefix list per VRF
 filter-map4 / filter-map6             ! route map per VRF
 filter-policy4 / filter-policy6       ! route policy per VRF
 filter-compress4 / filter-compress6   ! leave out redundant routes
 downlink ...
 interconnect <ifc>                    ! CPU port
 buffer <size>
```

`filter-list` takes a prefix list. The filters matter on hardware, where the route table may not fit the chip.

## Tests

`cfg/` has 4530 scenarios. 912 of them are `p4lang-*`: 553 for routing, 207 for encryption and 152 for ACLs. Each names the features it needs, and the harness runs it against a data plane that provides them. Which scenarios pass on which target was not checked.

## Assessment

Strengths:

1. A new target needs a protocol client, not a change to the control plane.
2. A text protocol is easy to log, replay and debug.
3. New encapsulations reach hardware when freeRtr writes the P4, not when a vendor ships it.
4. Reports make the hardware visible.

Limits:

1. The protocol has no schema or version.
2. The same feature is written several times: Java, C, BMv2 P4, Tofino P4.
3. The hardware target is one chip family. Its future availability was not verified.

## Relevance to Ze

Ze has no working P4 support. `internal/plugins/fib/p4` is a stub: its back end logs each route and programs no switch. It handles prefix and next hop only, for the main table only, and it loads only when the configuration has a `fib p4` block.

Ze forwards through the Linux kernel or VPP instead, and refuses at commit a configuration that the selected data plane cannot carry. See [17-multi-dataplane.md](17-multi-dataplane.md).
