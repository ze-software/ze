# ADD-PATH Support (RFC 7911)

**Source:** ExaBGP `bgp/message/open/capability/addpath.py`, `bgp/message/update/nlri/qualifier/path.py`
**Purpose:** Document ADD-PATH capability and path identifier handling

---

## Overview

ADD-PATH allows advertising multiple paths for the same prefix, enabling:
- Path diversity (backup paths)
- Faster convergence
- Better traffic engineering

### Key Concept

Each NLRI can have a **Path Identifier** (4 bytes) prepended:

```
Standard:   [prefix]
ADD-PATH:   [path-id][prefix]
```

---

## Capability Negotiation

### ADD-PATH Capability (Code 69)

```
+---------------------------+
|   Capability Code = 69    |  1 octet
+---------------------------+
|   Capability Length       |  1 octet (N * 4)
+---------------------------+
|   AFI (2) + SAFI (1) + SR |  4 octets per family
+---------------------------+
|   ... more families ...   |
+---------------------------+
```
<!-- source: internal/core/bgp/capability/capability.go -- CodeAddPath=69, AddPath, AddPathFamily -->

### Send/Receive Flags

| Value | Name | Description |
|-------|------|-------------|
| 0 | (none) | Not a value RFC 7911 Section 4 defines. A received capability that holds it, or a value above 3, is ignored whole |
| 1 | receive | Can receive ADD-PATH |
| 2 | send | Can send ADD-PATH |
| 3 | send/receive | Both directions |
<!-- source: internal/core/bgp/capability/capability.go -- AddPathNone=0, AddPathReceive=1, AddPathSend=2, AddPathBoth=3 -->

### Negotiation Result

For each AFI/SAFI:
- **Local sends** if: local=send AND peer=receive
- **Local receives** if: local=receive AND peer=send

```python
def send(self, afi, safi):
    local = self.sent.get((afi, safi), 0)
    peer = self.received.get((afi, safi), 0)
    return (local & 2) and (peer & 1)  # local can send, peer can receive

def receive(self, afi, safi):
    local = self.sent.get((afi, safi), 0)
    peer = self.received.get((afi, safi), 0)
    return (local & 1) and (peer & 2)  # local can receive, peer can send
```
<!-- source: internal/core/bgp/capability/negotiated.go -- Negotiate, the per-family ADD-PATH send/receive intersection -->

---

## Path Identifier

### Wire Format

```
+---------------------------+
|   Path ID (4 octets)      |  Network byte order
+---------------------------+
|   Prefix Length (1 octet) |
+---------------------------+
|   Prefix (variable)       |
+---------------------------+
```

### Identifier Presence

| Value | Meaning |
|-------|---------|
| 0x00000000 | A valid Path Identifier, received or carried by a local or API route |
| (absent) | No Path Identifier field; ADD-PATH is not used for that family |
<!-- source: internal/core/bgp/nlri/wire.go -- WireNLRI.PathID, HasAddPath -->

### Path ID Assignment

Path IDs are locally significant:
- Sender chooses any 32-bit value
- Must be unique per prefix per peer
- Typically: incrementing counter, hash, or peer-derived

Zero has no special wire meaning. Negotiated framing, not the identifier's
numeric value, determines whether a Path Identifier is present. A received 0
names a path like any other value. Ze's forwarding allocator alone never issues
0 for a path it re-advertises: it reserves 0 as the placeholder a forwarded
withdrawal carries when ze holds no mapping for its path, so that withdrawal
never equals an announcement in the same UPDATE. A local or API route may still
carry an explicit 0 (`docs/architecture/bgp/structural-forwarding.md`).
<!-- source: internal/component/bgp/reactor/forward_path_id.go -- fwdPathIDTable.mintLocked, fwdPathIDUnassigned -->

RFC 7911 Section 2 makes assignment a local matter. A generated identifier may
equal the received number. The RFC requires neither equal numbers across
different neighbors nor different numbers across different prefixes. The
required uniqueness is the `(prefix, identifier)` pair at one neighbor.

The forwarding tests check colliding sources for the same native prefix,
replacement under the existing local identity, and withdrawal of exactly that
identity. MP_REACH and MP_UNREACH exercise both the raw rewrite and context
conversion; neither test treats nonzero values as proof of generation.
<!-- test: internal/component/bgp/reactor/rfc7911_forward_path_id_mp_test.go TestForwardPathIDMPGeneration -->

---

## UPDATE Message Changes

### With ADD-PATH

NLRI fields include Path ID before each prefix:

```
Withdrawn Routes:
  [path-id-1][prefix-1]
  [path-id-2][prefix-2]

NLRI:
  [path-id-3][prefix-3]
  [path-id-4][prefix-4]
```
<!-- source: internal/core/bgp/nlri/nlri.go -- WriteNLRI, addPath path ID prepend -->

### MP_REACH_NLRI / MP_UNREACH_NLRI

Same change - Path ID prepended:

```
MP_REACH_NLRI:
  AFI (2) | SAFI (1) | Next Hop Length (1) | Next Hop | Reserved (1)
  [path-id][nlri-1]
  [path-id][nlri-2]
```

---

## ExaBGP Implementation

### PathInfo Class

```python
class PathInfo:
    LENGTH = 4
    NOPATH: ClassVar['PathInfo']     # ADD-PATH enabled, no ID
    DISABLED: ClassVar['PathInfo']   # ADD-PATH not negotiated

    def __init__(self, packed: Buffer) -> None:
        self._packed = packed
        self._disabled = False

    @classmethod
    def make_from_integer(cls, integer: int) -> 'PathInfo':
        return cls(pack('!I', integer))

    @classmethod
    def make_from_ip(cls, ip: str) -> 'PathInfo':
        # Allow "1.2.3.4" notation for path ID
        return cls(bytes([int(x) for x in ip.split('.')]))

    def __str__(self) -> str:
        if self._disabled:
            return ''
        return '.'.join(str(b) for b in self._packed)

PathInfo.NOPATH = PathInfo(bytes([0, 0, 0, 0]))
PathInfo.DISABLED = PathInfo(bytes([]))
PathInfo.DISABLED._disabled = True
```

### AddPath Capability

```python
@Capability.register()
class AddPath(Capability, dict[FamilyTuple, int]):
    ID = Capability.CODE.ADD_PATH

    string = {
        0: 'disabled',
        1: 'receive',
        2: 'send',
        3: 'send/receive',
    }

    def add_path(self, afi: AFI, safi: SAFI, send_receive: int) -> None:
        self[(afi, safi)] = send_receive

    def extract_capability_bytes(self) -> list[bytes]:
        rs = b''
        for v in self:
            if self[v]:
                rs += v[0].pack_afi() + v[1].pack_safi() + pack('!B', self[v])
        return [rs]
```

### NLRI Packing

```python
def pack_nlri(self, negotiated: Negotiated) -> Buffer:
    send_addpath = negotiated.addpath.send(self.AFI, self.SAFI)

    if send_addpath:
        if self._has_addpath:
            return self._packed  # Already has path ID
        # Prepend NOPATH (4 zero bytes)
        return bytes([0, 0, 0, 0]) + self._packed
    else:
        if self._has_addpath:
            return self._packed[4:]  # Strip path ID
        return self._packed
```

---

## Configuration

### ExaBGP Config

```
peer peer-east {
    remote {
        ip 192.168.1.2;
        as 65002;
    }
    capability {
        add-path receive;       # Receive only
        add-path send;          # Send only
        add-path send/receive;  # Both (per family below)
    }

    add-path {
        ipv4/unicast;           # Both send and receive
        ipv4/unicast send;      # Send only
        ipv4/unicast receive;   # Receive only
    }
}
```

### API Commands

```
# Announce with path ID
update text path-information 0.0.0.1 next-hop 1.1.1.1 nlri add 10.0.0.0/8

# Withdraw specific path
update text nlri del 10.0.0.0/8 path-information 0.0.0.1
```

---

## Wire Examples

### ADD-PATH Capability

```
45                  # Capability code 69
08                  # Length 8 (2 families)
00 01 01 03         # IPv4 unicast, send/receive
00 02 01 01         # IPv6 unicast, receive only
```

### UPDATE with ADD-PATH

```
IPv4 unicast with path ID:

Withdrawn Routes Length: 0x0000
Path Attributes Length: 0x0018
  ... attributes ...
NLRI:
  00 00 00 01       # Path ID = 1
  18                # /24
  0A 00 01          # 10.0.1.0
  00 00 00 02       # Path ID = 2
  18                # /24
  0A 00 02          # 10.0.2.0
```

### MP_REACH with ADD-PATH

```
90                  # Flags: Optional, Transitive
0E                  # MP_REACH_NLRI (14)
00 12               # Length 18
00 01               # AFI = IPv4
01                  # SAFI = unicast
04                  # Next Hop Length
C0 A8 01 01         # Next Hop = 192.168.1.1
00                  # Reserved
00 00 00 01         # Path ID = 1
18                  # /24
0A 00 01            # 10.0.1.0
```

---

## Ze Implementation Notes

| Step | Where |
|------|-------|
| Capability value, one entry per AFI/SAFI | `capability.AddPath`, `AddPathFamily`, `AddPathMode` |
| Encode and read the capability | `AddPath.WriteTo`, `parseAddPath` |
| Per-family, per-direction result | `capability.Negotiate`, read through `Negotiated.AddPathMode` |
| Path Identifier of an NLRI, and whether it carries one | `NLRI.PathID`, `nlri.HasPathID` |
| Wire length and encoding | `nlri.LenWithContext`, `nlri.WriteNLRI` |
<!-- source: internal/core/bgp/capability/capability.go -- AddPath, AddPathFamily, AddPathMode, AddPath.WriteTo, parseAddPath -->
<!-- source: internal/core/bgp/capability/negotiated.go -- Negotiate, Negotiated.AddPathMode -->

An NLRI's `Len` and `WriteTo` cover the payload only. `WriteNLRI` adds the Path
Identifier (RFC 7911 Section 3):

- `addPath` true: it writes `[4-byte path ID][payload]`, with the value of `PathID()`.
- `addPath` false: it writes `[payload]`.

Zero is a valid identifier, so code asks `nlri.HasPathID` and never compares
`PathID()` with zero.

A Go type whose `SupportsAddPath` is false (the typed FlowSpec and BGP-LS values)
carries no Path Identifier, and `WriteNLRI` writes none for it even when
`addPath` is true. That is a limit of the Go type: RFC 7911 excludes no family.
The sender frames the identifier around such a value, with a `WireNLRI` or
`message.PluginNLRI`.
<!-- source: internal/core/bgp/nlri/nlri.go -- NLRI, HasPathID, LenWithContext, WriteNLRI -->
<!-- source: internal/component/bgp/message/update_build_plugin.go -- PluginNLRI -->

---

**Last Updated:** 2026-01-04
