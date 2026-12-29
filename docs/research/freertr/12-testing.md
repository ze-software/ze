# 12 - Testing Philosophies and Infrastructure

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

freeRtr and Ze both invest heavily in testing, and they start from opposite ends. freeRtr has one main instrument: a file that boots several routers, configures them, and checks that pings get through. It has 4,530 of those. Ze started from unit tests and single-daemon functional tests, and has since added multi-node labs against other vendors' software, a chaos runner, QEMU guests, fuzzing and mutation testing.

At the topology level the main difference is breadth: Ze has 496 interop and topology scenario directories, against freeRtr's 4,530 topologies.

## freeRtr: Topology-Level Testing

### The .tst Format

Each `.tst` file in `cfg/` describes a lab: routers, wiring, configuration and assertions. From `cfg/rout-bgp0001.tst` (4 routers, eBGP in a chain), shortened:

```
description ebgp in chain

addrouter r1
int eth1 eth 0000.0000.1111 $1a$ $1b$
!
vrf def v1
 rd 1:1
 exit
...
router bgp4 1
 vrf v1
 no safe-ebgp
 local-as 1
 neigh 1.1.1.2 remote-as 2
 red conn
 exit
!
```

| Directive | Purpose | Files using it |
|-----------|---------|----------------|
| `addrouter rN` | Start a freeRtr process | 4,530 |
| `addother rN` | Start another image (FRR, vSRX, a P4 or native dataplane) from a template file | 986 |
| `addpersist rN` | Use a long-lived image, reconfigured per test (a vendor image, for example) | 320 |
| `addremote rN` | Use a router reached remotely | 0 (supported by the parser) |

The first `!` ends the hardware description. The configuration block that follows ends at the next `!`.

### Interface Wiring with Port Variables

Links are UDP sockets on localhost. `$1a$ $1b$` on one router and `$1b$ $1a$` on the other make a point-to-point link. `userTesterOne.repairHwCfg()` in `src/org/freertr/user/userTester.java` turns each variable into a port:

```java
protected final static int portBase = 34000;
protected final static int portSlot = 100;
...
i += userTester.portBase + (slot * userTester.portSlot);
```

Each worker owns a slot of 100 ports, which is what makes parallel runs safe.

### Assertions

| Directive | What it does | Files using it |
|-----------|--------------|----------------|
| `tping <rate> <tries> <target>` | Repeats the ping until the success rate is met, fails otherwise | 4,528 |
| `dping <inc> <exc> <router> <target>` | Sends traffic and compares counters, to prove a hardware or native dataplane forwarded it | 920 |
| `output show ...` | Captures show output for the report | 721 |
| `send`, `read`, `char` | Type a line, wait for text, type one raw character | 395, 132, 5 |
| `sleep` | Wait | 31 |

`ping`, `mping`, `sync`, `stage`, `pcap` and `chatty` also exist in the parser. `mping` runs the pings and ignores the result.

```
r1 tping 100 60 2.2.2.3 vrf v1
r1 tping 100 60 4321::3 vrf v1
```

### Reports

A run writes an HTML and a CSV summary, plus a `.ftr` feature list whose differences are appended to the changelog. Each test also writes a Markdown page with its configurations and captured show output, and a `.dot` drawing of its topology. 150 tests additionally write a hand-laid HTML page with the `output <file>` directive.

### Scale

| Metric | Count |
|--------|-------|
| `.tst` files | 4,530 |
| Lines in `.tst` files | 810,854 |

| Prefix | Files | Covers |
|--------|-------|--------|
| `rout-` | 1,663 | Routing protocols, BGP being the largest group |
| `p4lang*-` | 912 | P4 and native dataplanes (bmv2, p4emu, XDP, Tofino images) |
| `conn-` | 652 | Encapsulations and tunnels |
| `crypt-` | 569 | MACsec, IKEv1 and IKEv2, OpenVPN, ESP and others |
| `intop*-` | 385 | Interop against other vendors' images |
| `mpls-` | 217 | MPLS services |
| `qos-`, `serv-`, other | 132 | QoS, services, OpenFlow, demos |

Every test uses at least one freeRtr process: 2,127 use two nodes, 872 use three, 1,523 use four or more.

The vendor interop set boots IOS XE (`intop1.ini`, v8k), IOS XR (`intop2.ini`, v9k), FRR (`intop8.ini`) and Junos (`intop9.ini`, vSRX) images. They need QEMU and vendor images, which are not part of the checkout.

### Parallelism and Failure Detection

`userTester` runs `parallel` workers, staggered by `paragap` (300 ms by default), with retries and random ordering. Besides the assertions, `checkLogs()` fails a test whose router logs hold a Java exception or traceback. So a crash that does not break the pings is still caught.

## Ze: Layers From Unit Tests to Multi-Node Labs

| Layer | Count | Where |
|-------|-------|-------|
| Go unit tests | 15,197 `_test.go` files, about 67,600 `Test` functions | beside the code |
| Fuzz targets | 130 `Fuzz` functions | beside the code, run by `./le test fuzz run` |
| `.ci` functional tests | 4,350 files | `test/*/` |
| `.et` editor tests | 261 files | `test/editor/` |
| `.wb` web tests | 165 files | `test/web/` |
| Interop and topology labs | 496 scenario directories, plus four suites without them | `test/interop*/` |
| Mutation testing | 52 recorded package runs | `test/mutation/history.ndjson` |

Counts come from `git ls-files` and exclude `vendor/` and `third_party/`. They measure size, not quality: 1,911 of the `.ci` files are in one directory.

### The .ci Format (Functional Tests)

A `.ci` file embeds a configuration, starts processes and asserts on what they print or send.

| Directory | Files | Directory | Files |
|-----------|-------|-----------|-------|
| `plugin/` | 1,911 | `encode/` | 80 |
| `parse/` | 631 | `ipsec/` | 66 |
| `ui/` | 421 | `managed/` | 64 |
| `reload/` | 237 | `vpp/` | 63 |
| `exabgp-compat/` | 218 | `firewall/` | 55 |
| `container/` | 104 | `l2tp/` | 49 |
| `ospf/` | 94 | `decode/` | 42 |

Smaller suites cover OSPFv3, IS-IS, LDP, RSVP-TE, BFD, VRRP, DHCP, PPPoE, static routes, traffic control and flow export.

`expect=bgp` asserts on exact BGP message bytes, which freeRtr's format cannot do. Most files run one daemon against scripted peers. 82 of them background two or more `ze` processes. Format: `docs/architecture/testing/ci-format.md`.

### The .et Format (Editor Tests)

`.et` files drive the configuration editor's real Bubble Tea model without a terminal, and check its state. freeRtr has no equivalent. See [24-et-testing.md](24-et-testing.md).

### Interop and Topology Labs

This is the layer closest to freeRtr's. Each scenario starts containers on a lab network, then a Go checker reads protocol and kernel state on both sides. The infrastructure is `internal/le/interoplab/`, documented in `docs/architecture/testing/interop.md`.

| Suite | Scenarios | Peers |
|-------|-----------|-------|
| `test/interop/` | 315 | Mostly FRR (229 names mention it), then GoBGP, BIRD, others |
| `test/interop-ipsec/` | 98 | strongSwan |
| `test/interop-l2tp/` | 20 | xl2tpd, pppd, kl2tpd, FRR |
| `test/interop-pppoe/` | 18 | accel-ppp, pppd, FreeRADIUS |
| `test/interop-topology/` | 18 | Several Ze nodes plus any registered image |
| `test/interop-rsvpte/` | 10 | freeRtr |
| `test/interop-radius/`, `test/interop-radius-subscriber/` | 9 and 8 | FreeRADIUS |

By directory name, the shared suite is 185 BGP, 42 OSPF, 19 OSPFv3, 17 IS-IS, 8 BFD and 3 LDP scenarios, plus DHCP, DNS, VRRP and others.

Two points matter for this comparison:

- **Ze uses freeRtr as a peer.** The RSVP-TE suite runs Ze as the transit router between freeRtr nodes, and `ospfv3-sr-labels-freertr` checks OSPFv3 Segment Routing. The image is built by `test/interop-rsvpte/Dockerfile.freertr`.
- **Ze to Ze is covered, thinly.** `ze-static-link-chain` forwards through three Ze nodes, and `two-ze-pppoe-link` and the access scenarios use several. `deploy/netlab/topology.yml` runs three Ze nodes with BGP, OSPF, IS-IS and BFD under netlab and containerlab.

The labs run from a nightly workflow (`.github/workflows/evidence-nightly.yml`) that describes them as advisory and not a merge gate. This review did not run them and found no committed pass count, so nothing here says how many pass today.

### Chaos, QEMU, Performance

- **Chaos** (`./le chaos run`, `internal/chaos/`): seeded peers inject disconnects and faults and check route properties. A failing event log can be replayed or shrunk. An in-process mode uses a mock network and a virtual clock.
- **QEMU** (`./le test qemu`): installer, over-the-air update, kernel networking and VPN checks in real guests.
- **Performance** (`./le perf`): UPDATE latency and throughput benchmarks with configurations for Ze, FRR, BIRD, GoBGP, OpenBGPD, freeRtr and two Rust daemons. The committed history (`test/perf/history/ze.ndjson`) holds one line, so there is no trend yet.
- **Mutation** (`./le test mutation`): measures whether tests notice a deliberate break.

`./le verify current` is the full release check. GitHub CI runs the same stages on pushed commits.

## Structural Comparison

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| Main unit | Topology of 1 to 13 nodes | Varies by layer |
| Main assertion | Reachability, counters | Message bytes, command output, model state, peer state |
| Formats to learn | One | `.ci`, `.et`, `.wb`, Go checkers |
| Cost of one new topology | One text file | Scenario directory plus a Go checker |
| Node isolation | One JVM per router, UDP links | Processes, containers or VMs |
| Unit tests | None found (no JUnit import or `@Test` in `src/`) | Extensive |
| Other vendors | IOS XE, IOS XR, Junos, FRR | FRR, BIRD, GoBGP, strongSwan, accel-ppp, freeRtr and others. No commercial router images |
| Dataplane proof | `dping` counters over 912 dataplane tests | Kernel state and traffic in labs, VPP suites |
| Fault injection | Not found in the tester | Chaos runner |

### Limits of Each

**freeRtr:** the format proves that routes work, not that messages are right. If a prefix arrives with a wrong attribute that does not affect the path, `tping` still succeeds. With no unit tests, malformed input is covered only where a topology happens to produce it.

**Ze:** breadth of topologies and feature combinations. freeRtr tests a new feature across address families, encapsulations and dataplanes by copying a text file, and does so routinely. Ze's labs are mostly two or three nodes, need a Go checker each, and are not a merge gate. Ze also has nothing like freeRtr's Cisco and Juniper set.

## Conclusion

freeRtr's position is "if the network works, the implementation is correct". Ze's is "prove each layer, then prove it against someone else's implementation". Ze has both levels, with the topology level much narrower than freeRtr's. freeRtr has the topology level only, and covers it far more widely. Ze is pre-release, and a large test count does not replace field use.
