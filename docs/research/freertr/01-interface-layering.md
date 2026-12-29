# freeRtr's ifcUp/ifcDn Bidirectional Interface Pipeline

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

freeRtr implements a data-plane protocol stack using two complementary Java interfaces: `ifcUp` (upstream/receiver) and `ifcDn` (downstream/sender). Any class that implements both can sit in the middle of a protocol stack, receiving packets from below and sending packets downward. This creates a composable pipeline of encapsulations. `src/org/freertr/ifc/` holds 88 Java files.

## The Two Contracts

### ifcUp: "I receive packets from below"

```java
// src/org/freertr/ifc/ifcUp.java
public interface ifcUp {
    public void recvPack(packHolder pck);     // got a packet for processing
    public void setParent(ifcDn parent);       // wire to the layer below
    public void setState(state.states stat);   // state propagation upward
    public void closeUp();                     // teardown
    public counter getCounter();               // statistics
}
```

The key method is `recvPack`: when a lower layer has a packet ready, it calls `recvPack` on its upper layer. The `setParent` method stores a reference to the layer below, which this layer uses when it needs to send packets *downward*.

### ifcDn: "I accept packets going toward the wire"

```java
// src/org/freertr/ifc/ifcDn.java
public interface ifcDn {
    public void sendPack(packHolder pck);      // transmit this packet
    public addrType getHwAddr();               // hardware address
    public void setFilter(boolean promisc);    // promiscuous mode
    public state.states getState();            // line protocol state
    public void closeDn();                     // upper going away
    public void flapped();                     // upper flapped
    public counter getCounter();               // statistics
    public int getMTUsize();                   // interface MTU
    public long getBandwidth();                // bits/second
    public void setUpper(ifcUp server);        // register who receives our packets
}
```

The key method is `sendPack`: when a higher layer wants to transmit, it calls `sendPack` on its stored `ifcDn` reference. The `setUpper` method completes the wiring: it tells a lower layer which upper layer should receive incoming packets.

## The Dual-Implementer Pattern: ifcEther

The power of this design becomes clear in classes that implement **both** interfaces. `ifcEther` is the canonical example:

```java
// src/org/freertr/ifc/ifcEther.java
public class ifcEther implements ifcUp, ifcDn {
    private ifcUp upper = new ifcNull();   // who receives our decoded packets
    private ifcDn lower = new ifcNull();   // where we send encoded packets
```

This class sits between two layers. It holds a reference to the layer above (`upper`, typed as `ifcUp`) and the layer below (`lower`, typed as `ifcDn`). Both default to `ifcNull`, a safe no-op.

### Receiving: bottom-up packet flow

When a packet arrives from the physical layer, it flows upward through `recvPack`:

```java
public void recvPack(packHolder pck) {
    cntr.rx(pck);
    parseETHheader(pck, notEthernet);   // strip Ethernet header
    upper.recvPack(pck);                 // pass decoded packet up
}
```

The Ethernet encapsulation is stripped, then the packet is handed to whatever sits above this layer.

### Sending: top-down packet flow

When IP wants to transmit, the packet flows downward through `sendPack`:

```java
public void sendPack(packHolder pck) {
    cntr.tx(pck);
    createETHheader(pck, notEthernet);  // add Ethernet header
    lower.sendPack(pck);                 // pass encoded packet down
}
```

The Ethernet header is prepended, then the packet is sent to whatever sits below.

### Wiring the stack

The `setParent` and `setUpper` methods wire the bidirectional links:

```java
public void setParent(ifcDn parent) {
    lower = parent;             // store reference to layer below
}

public void setUpper(ifcUp server) {
    upper = server;             // store reference to layer above
}
```

### Property delegation

`ifcDn` properties (MTU, bandwidth, hardware address, link state) are delegated downward to the physical layer. This means any layer in the stack can query physical properties without knowing how many encapsulations sit below:

```java
public int getMTUsize()       { return lower.getMTUsize(); }
public long getBandwidth()    { return lower.getBandwidth(); }
public addrType getHwAddr()   { return lower.getHwAddr(); }
public state.states getState(){ return lower.getState(); }
```

State changes propagate upward:

```java
public void setState(state.states stat) { upper.setState(stat); }
```

## The ifcNull Fallback

Every field holding an `ifcUp` or `ifcDn` reference is initialised to `ifcNull`, which implements both interfaces as a safe black hole:

```java
// src/org/freertr/ifc/ifcNull.java
public class ifcNull implements ifcUp, ifcDn {
    public void recvPack(packHolder pck) {
        cntr.rx(pck);
        cntr.drop(pck, counter.reasons.noIface);   // count and discard
    }

    public void sendPack(packHolder pck) {
        cntr.tx(pck);
        cntr.drop(pck, counter.reasons.noIface);   // count and discard
    }

    public state.states getState() { return state.states.up; }
    public int getMTUsize()        { return 65535; }
    public long getBandwidth()     { return 1000000000; }
```

This removes most null checks on layer references. An unwired interface silently drops packets and reports reasonable defaults (link up, max MTU, 1Gbps). The `ifcNull` pattern is the null object pattern applied to network interfaces.

### Cross-registration in ifcNull

`ifcNull` has a subtle feature: it auto-completes bidirectional wiring:

```java
public void setParent(ifcDn parent) {
    if (reg2par) {
        parent.setUpper(this);    // tell parent "I am your upper layer"
    }
}

public void setUpper(ifcUp server) {
    if (reg2upp) {
        server.setParent(this);   // tell upper "I am your parent"
    }
}
```

When you call `setParent(lower)` on an `ifcNull`, it automatically calls `lower.setUpper(this)`, completing the bidirectional link in a single call. This helps to avoid half-wired stacks. It is a property of `ifcNull` only: `ifcEther.setParent` and `ifcEther.setUpper` each store one reference, so the caller still wires both directions. The second constructor, `ifcNull(boolean r2p, boolean r2u)`, turns each half off.

## How Layers Compose

A full Ethernet-to-IP stack wires like this conceptually:

```
                 recvPack (up)          sendPack (down)
                     |                       |
    IP Layer    ---> | ifcUp                  | ---> IP Layer
                     |                       |
    ifcEther    recvPack:                sendPack:
                  parseETH(pck)           createETH(pck)
                  upper.recvPack(pck)     lower.sendPack(pck)
                     |                       |
    Physical    ---> | ifcDn                  | ---> Physical
```

Adding VLAN encapsulation inserts another layer. The abstract class `ifcVlan` implements `ifcUp` only. It holds a table of sub-interfaces (`tabGen<ifcSub> vLans`), and each `ifcSub` is the `ifcDn` that an upper layer sees. A concrete encapsulation adds `parseHeader`, `createHeader` and its overhead:

```java
// src/org/freertr/ifc/ifcDot1q.java
        return lower.getMTUsize() - size;
```

Fourteen classes extend `ifcVlan` today, among them `ifcDot1q`, `ifcDot1ad`, `ifcDot1ah`, `ifcQinq1` to `ifcQinqX`, `ifcIsl`, `ifcVnTag` and three TRILL variants. The dispatch on EtherType above the wire is `ifcEthTyp` (1,835 lines), which most interface types attach to.

### Recent Encapsulations

| Class | First commit | What it is |
|-------|--------------|------------|
| `ifcCloner` | 2026-05-12 | Clones a connected interface: it presents a dialer interface's encapsulation as an `ifcDn` between an inside and an outside `ifcEthTyp`, learns the inside host's MAC and IP address from its traffic, and gives that address to the upper interface |
| `ifcDot1br` | 2026-06-15 | IEEE 802.1BR tag (EtherType 0x893f, 8 bytes), as an `ifcVlan` |
| `ifcDvbMpe` | 2026-07-12 | DVB MPE encapsulation, both `ifcUp` and `ifcDn` |
| `ifcP4cpu` | 2026-06-15 | Multiplexer for the P4 CPU port, as an `ifcVlan` with a 4-byte header |

These show what the pattern buys: `ifcDot1br` is 115 lines and `ifcP4cpu` is 101. They also show its limit. A class needs no change in its neighbours, but an operator-visible encapsulation still needs its command added to `cfg/cfgIfc.java` (11,087 lines).

### The ifcEtherWorker Cross-Bridge

`ifcEther` also has a bridging mode for connecting two network segments. The inner class `ifcEtherWorker` creates a pair of workers that cross-connect:

```java
class ifcEtherWorker implements ifcUp {
    public boolean encDec;        // true=decapsulated side, false=encapsulated side
    public ifcEtherWorker other;  // the paired worker
    public ifcDn lower = new ifcNull();

    public void recvPack(packHolder pck) {
        cntr.rx(pck);
        if (encDec) {
            ifcEther.createETHheader(pck, false);   // re-encapsulate
        } else {
            ifcEther.parseETHheader(pck, false);    // strip header
        }
        other.lower.sendPack(pck);   // send to the OTHER worker's lower
    }
}
```

This creates a cross-connect: a packet arriving on one side is transformed and sent out through the *other* side's lower layer. The constructor wires the pair:

```java
public ifcEther(boolean notEther) {
    se = new ifcEtherWorker();
    st = new ifcEtherWorker();
    se.other = st;   // encapsulated side points to ethertype side
    st.other = se;   // ethertype side points to encapsulated side
}
```

## Strengths and Limits

**Single responsibility per class.** Each encapsulation handles its own header and its immediate neighbours.

**Composability.** A GRE-over-VLAN-over-Ethernet stack is three wired objects. Any `ifcUp` can attach to any `ifcDn`.

**Small contracts.** `ifcUp` has 5 methods and `ifcDn` has 10, so a new layer is cheap to write.

**Safe defaults.** With `ifcNull` a partly built stack drops and counts packets instead of crashing. The cost is that `ifcNull` reports state `up`, an MTU of 65535 and 1 Gbit/s, so a missing layer can look healthy. The `noIface` drop counter is the evidence.

**Property chain.** MTU, bandwidth and state pass through the stack, and each layer subtracts its own overhead.

**Cost.** Every layer is a virtual call per packet in the JVM. freeRtr can also export its forwarding state to an external P4 dataplane, which does not run this Java path.

## Relevance to Ze

Ze is a network OS with interface management and data-plane programming, but it has no counterpart of this pipeline, by design. Transit packets never pass through Ze's Go code: Linux or VPP forwards them, and Ze describes the stack to that data plane.

| Question | freeRtr | Ze |
|----------|---------|----|
| Who encapsulates a packet | A chain of `ifcUp`/`ifcDn` objects | Linux netdevs, or VPP interfaces |
| What a layer is in the code | A class with `recvPack`/`sendPack` | A config entry of a registered kind, turned into a device |
| The seam | `ifcUp`, `ifcDn` (5 + 10 methods) | `iface.Backend` (56 methods), `internal/component/iface/backend.go` |
| Implementations of the seam | One per encapsulation | `internal/plugins/iface/netlink` and `internal/plugins/iface/vpp` |
| New encapsulation | One Java class and its `cfgIfc` commands | Possible only if the data plane has it, then a kind and backend code |
| Property chain | Method delegation at run time | The kernel or VPP holds it, and Ze reads it back |

### What Ze has

- **Interface kinds register themselves.** Ten kinds call `registerKind(ifaceKind{...})` from a `register_kind_<name>.go`: ethernet, dummy, veth, bridge, bond, tunnel, wireguard, xfrm, pppoe-client and cross-connect. Parsing, discovery, duplicate checks and operation planning all derive from the declaration (`internal/component/iface/kind_registry.go`).
- **Nine tunnel kinds**: gre, gretap, ip6gre, ip6gretap, ipip, sit, ip6tnl, ipip6 and vxlan (`internal/component/iface/tunnel.go`).
- **VLAN units** with 802.1p QoS maps, through `CreateVLAN(spec VLANSpec)`.
- **Refusal in place of a null object.** A backend that cannot do something returns an error and the commit is refused (the "exact-or-reject" comments on `Backend`). Ze has no silent dropper.

### Where freeRtr's Design Helps

freeRtr implements encapsulations that Ze does not offer as an interface kind, among them ATM, Frame Relay, ARCNET, InfiniBand, TRILL, 802.1BR, VN-Tag and DVB MPE. Its user can add another without waiting for a kernel. Most are niche for Ze's target, but the freedom is real. freeRtr can also run a whole forwarding topology inside one process with no privileges, which its 4,530 `cfg/*.tst` files exploit. Ze needs a Linux kernel or VPP to prove forwarding.

Every freeRtr layer also owns a `counter` with a typed reason (`counter.reasons.noIface`), so an operator can see which layer of a stack dropped a packet.
