# freeRtr's Multi-Data-Plane Abstraction

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## The Core Concept

freeRtr can forward packets itself, in Java, or export its forwarding state to a separate process that does. That process may be a C program on one of several packet I/O methods, an eBPF program, a P4 switch or a SAI switch. All of them speak one text protocol to one Java class, `servP4lang`.

There are two separate seams:

1. **Control plane to data plane**: the `servP4lang` text protocol over TCP port 9080. Every external data plane uses it. See [18-p4-integration.md](18-p4-integration.md).
2. **Packet processing to packet I/O**: a small C interface inside the software data planes only.

The C sources are in `misc/forward/`.

## The Packet I/O Interface

```c
// misc/forward/p4emu_hdr.h
void err(char*buf);
int allocPack(void** scar, unsigned char **bufD, int bufS, void* ctx); // 0=done, 1=err
int sendPack(void* scar, unsigned char *bufD, int bufS, int port);     // 0=done, 1=alloc
void setMtu(int port, int mtu);
void setState(int port, int sta);
int getState(int port);
void getStats(int port, unsigned char*buf, unsigned char*pre, int*len);
void getXcvrs(int port, unsigned char*buf, unsigned char*pre, int*len);
```

Two points about it:

- `sendPack` takes a "scar", the back end's own handle for the buffer, and returns 1 when it kept the buffer. The caller then gets a new one from `allocPack`.
- `getXcvrs` reports transceiver data.

The interface is not implemented equally everywhere. `setMtu` is empty in every back end except DPDK.

Packet processing is shared: `p4emu_fwd.h` (2463 lines) forwards and `p4emu_msg.h` (3658 lines) handles the protocol messages. They cover IPv4, IPv6, MPLS, bridging, many tunnels, NAT, ACLs, QoS, POLKA, BIER, and MACsec, IPsec, OpenVPN and WireGuard encryption.

## The Data Planes

### Java (default)

Packets go through Java objects. It needs only a JVM and small helper programs for interfaces (`misc/iface/`), and it is where features appear first.

### Software, on the shared C core

| Program | Packet I/O | Notes |
|---------|-----------|-------|
| `p4pcap` | libpcap | Platform `p4emu/pcap` |
| `p4raw` | `AF_PACKET` socket, `send()` | No special requirement |
| `p4map` | `AF_PACKET` with a mapped ring | |
| `p4xsk` | `AF_XDP` socket | `skb`, `drv` or `hw` mode |
| `p4urng` | io_uring | |
| `p4udp` | UDP sockets | Useful for tests |
| `p4min` | CPU port over UDP | |
| `p4dpdk` | DPDK | Per-NUMA pools, roles per core |

They register as `p4emu/<name>`. `misc/forward/c.sh` builds variants of each: full, debug, huge, packet only, without crypto, and tiny.

DPDK gains most from this, because it sends without copying:

```c
int sendPack(void* scar, unsigned char *bufD, int bufS, int port) {
    struct rte_mbuf *mbuf = scar;
    rte_pktmbuf_reset(mbuf);
    int i = rte_pktmbuf_mtod(mbuf, void *) - (void*)bufD;
    mbuf->data_off -= i;
    mbuf->data_len += bufS;
    mbuf->pkt_len += bufS;
    if (rte_ring_mp_enqueue(tx_ring[port], mbuf) == 0) return 1;
    return 0;
}
```

The AF_XDP and io_uring back ends still copy each packet. The io_uring one also calls `io_uring_submit` once per packet.

### In the kernel

- `p4xdp` (`p4xdp_kern.c`, 1335 lines, and `p4xdp_user.c`) is a separate eBPF forwarder, not the AF_XDP program. It covers routing, MPLS, bridging, many tunnels, POLKA and SRv6. It does not advertise ACLs, NAT, QoS, BIER or encryption.
- `p4mnl` (`p4mnl_kern.c`, `p4mnl_user.c`) advertises `route` only.

### P4

`misc/p4bmv2/` targets the BMv2 software switch and `misc/p4bf/` targets Tofino 1 and 2. They are separate programs.

### SAI

`p4sai.c` (365 lines) is a prototype. It creates ports, router interfaces, neighbours, next hops and routes. No build script in `misc/` compiles it. It declares `capabilities punting route`.

## The Export Mechanism

A data plane connects and sends its platform, capabilities, port names, CPU port and number ranges, then `nomore`. The control plane assigns interface and VRF numbers within those ranges. After that a loop reads reports and writes changes:

- it compares current tables with what it already sent, and sends only the difference;
- it runs at least every `expDelay` (1000 ms), and earlier when a routing table changes, because the VRF's `tableChanged` notifier wakes it.

## What Ze Does

Ze does not forward packets itself. It programs one of two data planes:

| | Linux kernel | VPP |
|---|---|---|
| Routes | `internal/plugins/fib/kernel` | `internal/plugins/fib/vpp` |
| Interfaces | `internal/plugins/iface/netlink` | `internal/plugins/iface/vpp` |
| Firewall | `internal/plugins/firewall/nft` | `internal/plugins/firewall/vpp` |
| Traffic control | `internal/plugins/traffic/netlink` | `internal/plugins/traffic/vpp` |
| Release status | Supported in the first release | Works, not supported in the first release |

Two more FIB plugins exist: `fib-dummy`, which programs nothing by design, and `fib-p4`, whose back end only logs.

The structure differs from freeRtr's in three ways:

1. **One interface per subsystem, not one protocol.** Firewall and traffic control take the full desired state (`Apply(desired)`) and reconcile. Interfaces have 56 methods. FIB writers share no Go interface: each subscribes to the system RIB's best-change event and can request a replay.
2. **Declared, checked capability.** Each plugin declares its data plane, and commit, reload, startup and `ze doctor` refuse a configuration the selected data plane cannot carry. The generated list is `docs/guide/dataplane-features.md`. freeRtr only stores and displays the capability string.
3. **Event driven, typed.** Changes carry typed values, not text.

Ze uses eBPF for traffic accounting (`internal/plugins/trafficusage`) and in the IPsec data path, not as a router.

## Comparison

| Aspect | freeRtr | Ze |
|--------|---------|----|
| Forwarding engines | Java, eight C back ends, eBPF, BMv2, Tofino, SAI prototype | Linux kernel, VPP |
| Own packet path | Yes, about 6100 lines of shared C | No |
| Feature parity between engines | Differs a lot by engine, shown as a string | Differs, checked at commit |
| Adding an engine | One program that speaks a text protocol, any language | A back end in Go per subsystem |
| Hardware switch | Tofino | None |

freeRtr covers many more forwarding engines, a hardware switch included, and a third party can write a data plane for it without touching freeRtr. Ze gets the kernel's and VPP's maturity without writing a forwarder, at the cost of depending on what they support. No performance figure is given here, because nothing was measured.
