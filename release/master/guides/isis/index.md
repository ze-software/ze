# IS-IS

Ze implements IS-IS (Intermediate System to Intermediate System, ISO/IEC 10589 as
updated by RFC 1195 / RFC 5305 / RFC 5308 / ...) as a native link-state interior
gateway protocol that runs directly over Layer 2. This guide collects the
user-facing behaviour; the wire format is documented in
[`docs/architecture/wire/isis.md`](https://github.com/ze-software/ze/blob/main/docs/architecture/wire/isis.md).

> **Interface names are logical.** In `isis { interfaces { interface uplink { } } }`,
> `uplink` names the logical interface in Ze. By default
> the logical name equals the kernel device, but an interface configured with an
> `os-name` selector binds a logical name to a different kernel device; IS-IS resolves
> the name to its kernel device through the shared iface resolver. Declare each interface
> that an example names under `interface`. See
> [Logical Name and the `os-name` Selector](../configuration-model/index.md#logical-name-and-the-os-name-selector).

<!-- source: internal/plugins/isis/circuits.go -- interfaceIPv4/interfaceIPv6LinkLocal via iface.Addresses -->
<!-- source: internal/plugins/isis/transport/backend_linux.go -- resolveInterface via iface.Resolve -->

IS-IS runs in the default instance and inside any named
[network instance](../network-instances/index.md) via `network { instance <name> { isis { ... } } }`.
Each instance keeps its own circuits, LSDB, SPF computation, routing table, key chains,
and `filter export` chain inside the single `isis` plugin process. Ze refuses a top-level
`isis` circuit that names an interface belonging to a named instance (or a VRF device
name), and refuses a named-instance `isis` circuit that names an interface outside that
instance.
<!-- source: internal/plugins/isis/register_interface_use.go -- init -->
<!-- source: internal/plugins/isis/instance.go -- isisRuntime, vrfISIS -->

## IS-IS in a network instance

Configure IS-IS inside a named network instance by placing an `isis` block under
`network { instance <name> }`:

```ze
interface {
  ethernet customer {
    mac { match 00:00:5e:00:53:01; }
    unit 0 {
      ipv4 { address [ 192.0.2.1/30 ] }
      ipv6 { address [ 2001:db8:1::1/64 ] }
    }
  }
}
policy {
  statement customer-export {
    rule block-private {
      when { prefix 10.0.0.0/8 { le 32; } }
      action deny;
    }
  }
}
network {
  instance red {
    table 1001
    interface [ customer ]
    static {
      route 198.51.100.0/24 { blackhole { } }
    }
    isis {
      net [ 49.0001.0000.0000.0001.00 ]
      level l1-l2
      interfaces {
        interface customer {
          circuit-type point-to-point
          address-family ipv6-unicast { }
        }
      }
      filter {
        export { filters [ customer-export ]; final accept; }
      }
    }
    redistribute {
      destination isis { import static; }
    }
  }
}
```

Each instance declares its own `net` (and optional `system-id`); nothing is inherited
from a top-level `isis` block, and two instances may reuse the same System ID because
their Layer-2 links never overlap. Key chains stay scoped to their own instance.
`filter { export { ... } }` compiles against top-level `policy { statement ... }` and
applies only to that instance's redistribution consumer; `filter { import { ... } }`,
SRv6 locator publication (`locator-origin`), and BGP-LS export remain default-instance-only.
If the Linux VRF device of a named instance is deleted externally and recreated later,
IS-IS detects the change and reopens that instance's circuits automatically without an
operator commit or disrupting the default instance.

Inspect or clear a named instance with the instance-first prefix:

```text
show network instance red isis
show network instance red isis neighbor
show network instance red isis database
show network instance red isis interface
show network instance red isis hostname
show network instance red isis spf-log
show network instance red rib isis
clear network instance red isis adjacency all
clear network instance red isis counters
```

Bare `show isis ...` and `clear isis ...` continue to act on the default instance.
Bare `show rib isis` lists routes across all configured instances with `table` naming
each instance (`default` or `<name>`, plus `attributes.table-id` for named instances),
while `show network instance red rib isis` lists `red` alone. Querying a named instance
that has no `isis` block configured is refused rather than answered from the default
instance.

## Check a lab adjacency

Connect two routers on the same Layer 2 link. Use distinct system IDs, a
common level and, for Level 1, the same area. Check that the lab interface
is active on each router with `show isis interface`. At the Ze prompt, run
[`show isis neighbor`](#observing-and-clearing-is-is) and look for the other
system ID in Up state on the expected interface and level.

If the peer is missing, check the interface name, passive setting and
[authentication](#authentication) on both ends. Remove the lab interface from
IS-IS on both routers or [restore their previous configurations](../config-editor/index.md#rollback).
Run the neighbor check again to confirm the lab adjacency is gone.

## Routing capabilities

The instance `level` limits every interface, including passive interfaces. With
`level l2`, an interface whose `level` is omitted or set to `l1-l2` uses only L2.
On an `l1-l2` instance, an interface can select `l1` or `l2`. An enabled interface
with no level in common with the instance is refused at startup or commit. Set
its `level` to `l1-l2` to use the instance's levels. `show isis interface` reports
the effective level of each interface.

<!-- source: internal/plugins/isis/config.go -- EnabledCircuits, interfaceLevel, validateInterfaceLevels -->
<!-- source: internal/plugins/isis/show.go -- interfaceSnapshot -->

IPv4 Protocols Supported (`0xCC`) is advertised on every circuit. Enabling
IPv6 on any enabled interface, including a passive one, adds `0x8E` to every
Hello and LSP fragment zero. A commit updates both advertisements even when no
active circuit changes; individual interfaces still control their addresses
and prefixes.
Connected and passive-interface prefixes are refreshed on activation and each
commit, including interface, family, metric and level changes.
Point-to-point links send and receive ISO 9542 ISHs as well as IS-IS Hellos.
An ISH starts discovery but cannot establish or sustain an Up adjacency.
Ze does not require one either: a neighbor that sends only IS-IS Hellos still
forms its adjacency through the Hello exchange.

Ze accepts narrow IPv4 reachability in TLV 128 and TLV 130 and preserves its
internal or external metric type through SPF and inter-level leaking. Local
connected and redistributed IPv4 prefixes use wide TLV 135 under the default
`metric-style wide`, and narrow TLV 128 under `narrow` or `transition` (see
"Narrow and wide metrics" below). An adjacent
router's next-hop address can be on another logical subnet; forwarding retains
the outgoing interface and marks the gateway on-link. Equal-cost originators
contribute their capable next hops to the same route. If none of those selected
next hops can forward an address family, the route is installed as unreachable
rather than falling through to a default route.
These rejected routes are withdrawn from redistribution until their selected
adjacency can forward that address family again.

Ze uses one standard 256-fragment LSP set per source, leaks specific prefixes
without manual summaries, and neither sends nor reads IDRPI. It does not have
RFC 3786 extended-set modes or RFC 1195 manual-summary discard routes.

RSVP-TE follows configured explicit routes and bypasses. Ze does not compute a
path from the TE information (no CSPF). This leaves the wire requirements for
any advertised TE information unchanged.

<!-- source: internal/plugins/isis/config.go -- Config.Protocols -->
<!-- source: internal/plugins/isis/spf_wiring.go -- ResolveNextHop, ResolveNextHopV6 -->
<!-- source: internal/plugins/isis/lsdb/origination.go -- maxFragments, fragmentTLVs -->
<!-- source: internal/plugins/isis/redistribute/source.go -- addEntry -->

## Narrow and wide metrics

`metric-style` picks the TLVs every LSP this router originates, its pseudo-node
LSPs included, uses for its links and IPv4 prefixes:

| Style | Links | IPv4 prefixes | Metric range |
|-------|-------|---------------|--------------|
| `wide` (default) | TLV 22 | TLV 135 | circuit 1 to 16777215 |
| `narrow` | TLV 2 | TLV 128 | circuit 1 to 63 |
| `transition` | TLV 2 and TLV 22 | TLV 128 and TLV 135 | circuit 1 to 63 |

A router that only understands narrow metrics cannot read TLV 22 or TLV 135, so
it never computes a path through a wide-only Ze. RFC 3787 section 5 states that
"If not all devices in the IS-IS domain support wide metrics, narrow metrics
MUST continue to be used." Set `narrow` while any router in the domain is
narrow-only:

```ze
isis {
  net 49.0001.0000.0000.0001.00
  metric-style narrow
  interfaces {
    interface uplink {
      metric 20
    }
  }
}
```

To migrate, RFC 3787 section 5.1 moves every router to `transition` one by one,
then to `wide` once every router advertises wide metrics. Ze's SPF already reads
both families from every LSP and keeps the lower cost of a link described twice.

Under `narrow` and `transition` a circuit `metric`, or a `level-1` / `level-2`
`metric`, above 63 is refused at commit, because the 6-bit narrow metric cannot
carry it:

```
isis: interface "uplink" metric 100 does not fit metric-style narrow, whose narrow
metric is 1 to 63 (RFC 3787 section 5): set "isis interfaces interface uplink metric 63"
or lower, or set "isis metric-style wide" once every router in the domain supports wide metrics
```

A prefix metric Ze did not take from a circuit, such as the fixed redistribution
metric of 100 or an inter-level leak's sum, is advertised as 63 in TLV 128. IPv6
prefixes stay in TLV 236 in every style. A commit that changes only
`metric-style` re-originates every own LSP at once.

<!-- source: internal/plugins/isis/lsdb/origination.go -- fragmentTLVs -->
<!-- source: internal/plugins/isis/lsdb/pseudonode.go -- pseudonodeFragments -->
<!-- source: internal/plugins/isis/config.go -- validateMetricStyleWithPrefix, narrowMetricFitsWithPrefix -->
<!-- source: internal/plugins/isis/server.go -- applyMetricStyle -->

## The dynamic hostname

`hostname` names this router in the IS-IS network. Ze floods it in the Dynamic
Hostname TLV 137, and a peer renders it wherever it would otherwise print a
6-octet system ID.

```ze
isis {
  net 49.0001.0000.0000.0001.00
  hostname core-1.example.net
}
```

**Accepted shape.** RFC 5301 section 3 encodes the value in 7-bit ASCII and calls
its content a domain name. Ze enforces both at the config boundary:

| Rule | Limit |
|------|-------|
| Character set | Printable ASCII only, from space (0x20) to tilde (0x7e) |
| One label | 1 to 63 octets (RFC 2181 section 11) |
| The whole name | 1 to 255 octets, separators included |
| Trailing dot | One is permitted, and it marks the root |

The character rule bounds octets, not vocabulary. RFC 2181 section 11 forbids
restricting WHICH characters a label carries. RFC 5301 section 3 says the value
can be any string an operator wants. So `core_1` and a name with spaces are both
accepted.

**A name outside that shape is REFUSED, not repaired.** `ze config validate` and
a commit both fail, and the error names the offending octet or label:

```
isis: isis/hostname: "café.example" is not a valid IS-IS hostname for isis/hostname:
octet 4 is 0xc3. RFC 5301 section 3 encodes the value in 7-bit ASCII, so each
character must be a printable ASCII character from space (0x20) to tilde (0x7e)
```

Ze does not apply the IDNA ToASCII algorithm to a Unicode name. Converting it
would put `xn--caf-dma.example` on the wire while the config file still read
`café.example`. A name a peer sees must be the name an operator wrote. Use the
ASCII form directly if that is the name you want advertised.

A hostname a PEER advertises is treated as untrusted. It is accepted whatever its
octets, and it is only filtered for display. RFC 5301 section 4 permits that.
Rejecting a peer's LSP over its hostname would hand any neighbor a way to break
this router.

<!-- source: internal/component/config/validators.go -- ISISHostnameValidator -->
<!-- source: internal/plugins/isis/lsdb/encode.go -- hostnameTLV -->
<!-- source: internal/plugins/isis/show.go -- sanitizeHostname -->

## Changing an interface parameter on a running router

A commit reaches the circuit that is already up. Ze does not wait for a link
flap, a `disable`, or a restart.
Adding the first NET to an idle daemon also starts receive processing, aging,
flooding, and link monitoring; no daemon restart is required.

Most parameters are written into the running circuit and cost no adjacency:
`metric`, `priority`, `hello-interval`, `hold-multiplier`, the same four under
`level-1` and `level-2`, and the per-level `key-chain`. A new hello
interval takes effect with one IIH sent at the moment of the commit, before the
new period starts. That IIH carries the new holding time, so the neighbor re-arms
its adjacency timer from the new value: raising `hello-interval` from 3 to 30
seconds keeps the adjacency up, where a silent 30-second gap after a 9-second
holding time would have dropped it.

Three parameters decide what the circuit IS rather than what it advertises, and
changing one closes the circuit and opens it again. That FLAPS every adjacency
on the link, so plan it like a link outage:

| Parameter | Why it cannot be changed in place |
|-----------|-----------------------------------|
| `circuit-type` | Broadcast and point-to-point are different Hello PDUs, and only broadcast holds DIS state |
| `level` | The level set fixes which adjacencies the circuit forms and how many Hello timers it runs |
| `address-family` | The family set fixes the IPv6 link-local address the Hello carries |

Changing the node's NETs, System ID, or level set rebuilds every active circuit.
Ze drains each old Hello sender before opening its replacement, so the new
link cannot transmit the old identity.

Removing an interface from the config, or setting `enabled false` or
`passive true` on it, closes its circuit. Adding one opens a circuit.

<!-- source: internal/plugins/isis/server.go -- reconcile, circuitNeedsRebuild -->
<!-- source: internal/plugins/isis/circuits.go -- applyCircuitParams -->

If another participant rejects a transaction after IS-IS applied its candidate,
rollback restores the previous IS-IS config, circuits and export chain. This
also restores circuits closed by removing the last NET. A raw-circuit failure
refuses the change and attempts to restore the running config before answering.
An added interface whose raw open failed stays disabled for later link events.
If that repair fails too, the error reports lost running state and the engine
attempts rollback, restarting the plugin when rollback fails. Run `ze doctor`
to diagnose the raw-socket or interface problem named in the error.

<!-- source: internal/plugins/isis/register.go -- runISISPlugin -->
<!-- source: internal/plugins/isis/server.go -- reconcile, openCircuit -->
<!-- source: pkg/plugin/sdk/config_tx.go -- ConfigTx.Apply, ConfigTx.Rollback -->

## Broadcast LANs: DIS election and pseudo-nodes

On a broadcast (Ethernet, multi-access) circuit, IS-IS does not form a full mesh
of adjacencies. Instead one router per level is elected the **Designated IS**
(DIS), and the LAN is represented as a single virtual node, the **pseudo-node**.

**Election.** Every router advertises a DIS **priority** (0..127, default 64) in
its LAN Hello. The router with the highest priority wins; an equal priority is
broken by the higher interface MAC address. Priority 0 is allowed (it only lowers
preference; it does not stop a router winning on the MAC tiebreak). Set the
priority per interface (and optionally per level) to steer which router becomes the
DIS:

```ze
isis {
  interfaces {
    interface office {
      circuit-type broadcast
      priority 100        # prefer this router as the LAN DIS
    }
  }
}
```

Election runs **independently for Level 1 and Level 2**, so one router can be the
L1 DIS and another the L2 DIS on the same segment.

**Pseudo-node.** The elected DIS originates a pseudo-node LSP that lists every
router on the segment as a neighbour at metric 0. Every router (the DIS and the
others) then advertises the LAN as a single link to the pseudo-node rather than a
link to each peer, so a LAN with N routers appears in the topology as one node with
N spokes instead of an N*(N-1) mesh. This is automatic; there is nothing to
configure beyond the priority.

**Re-election.** If the DIS leaves the segment (its Hellos stop and the adjacency
times out), the remaining routers elect a new DIS, which originates a fresh
pseudo-node. A router that loses the DIS role while still present withdraws
(purges) its pseudo-node before yielding, so the topology never shows a stale LAN
node. Election is damped so a brief flap on the segment does not churn the
pseudo-node.

**Observability.** Two Prometheus metrics track LAN DIS behaviour:
`ze_isis_dis_elections_total{level,network_instance}` (DIS elections that changed the elected DIS)
and `ze_isis_pseudonode_lsps{level,network_instance}` (pseudo-node LSPs this node currently
originates as the DIS). The elected DIS and pseudo-node also appear in the
link-state database (`show isis database`) as an LSP whose ID carries a non-zero
pseudo-node number, e.g. `0000.0000.0001.07-00`.

## Authentication

IS-IS PDUs can be authenticated so a router accepts adjacencies and link-state
information only from peers that share a key. Ze supports three authentication
types, all carried in the IS-IS Authentication TLV (type 10):

| Type | Wire code | Standard | Use |
|------|-----------|----------|-----|
| `cleartext` | 1 | ISO/IEC 10589 | Basic sanity check only. The password rides the wire in clear; it is not a security mechanism. |
| `hmac-md5` | 54 | RFC 5304 | HMAC-MD5 integrity protection. |
| `hmac-sha-256` (and `hmac-sha-1`/`224`/`384`/`512`) | 3 | RFC 5310 | Generic cryptographic authentication, HMAC-SHA family; SHA-256 recommended. |

**Key chains.** Keys are configured as named `key-chains`, not bare strings. A
chain holds one or more keys, each with a `key-id`, an `algorithm`, a `$9$`-encoded
`secret`, and optional `send-lifetime` / `accept-lifetime` windows for hitless
rotation. The secret is stored with the same reversible `$9$` encoding that PPPoE
and WireGuard keys use, so it never appears as plaintext in `show configuration`,
logs, or backups. Replace each placeholder with the secret agreed for that chain.

```ze
isis {
  key-chains area-key {
    key 1 {
      algorithm hmac-sha-256
      secret <replace-with-secret>
    }
  }
  key-chains domain-key {
    key 1 {
      algorithm hmac-sha-256
      secret <replace-with-secret>
    }
  }
  key-chains iih-key {
    key 1 {
      algorithm hmac-sha-256
      secret <replace-with-secret>
    }
  }
  level-1 {
    key-chain area-key       # L1 LSP/CSNP/PSNP
  }
  level-2 {
    key-chain domain-key     # L2 LSP/CSNP/PSNP
  }
  interfaces {
    interface uplink {
      level-1 {
        key-chain iih-key    # L1 Hellos on this circuit
      }
      level-2 {
        key-chain iih-key    # L2 Hellos on this circuit
      }
    }
  }
}
```
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- key-chains, circuit-level, instance-level -->

**Per-PDU-class keys.** Hellos (IIH) authenticate with the **per-interface** chain
referenced under `interfaces/interface/<name>/level-N/key-chain` (the Link Level
Authentication string); LSPs and the CSNP/PSNP sequence-number PDUs authenticate
with the **per-level** chain: the *area* key for Level 1 and the *domain* key for
Level 2. The two are independent, so an IIH key never accepts an LSP and vice
versa.

**Hitless rotation.** A chain may hold several keys. The active **signing** key is
the first whose `send-lifetime` is current; on receive, every key whose
`accept-lifetime` is current is tried. Configuring an overlap window (a new key
accepted before it becomes the signing key, the old key accepted for a while after)
lets you roll a key without dropping adjacencies.

Set `start` and `end` in RFC 3339 format, for example `2026-01-01T00:00:00Z`.
Each value must have 1 to 64 characters. A bound you omit stays open. A window
includes the whole second it ends in, so a key that ends at 23:59:59 and a key that
starts at 00:00:00 leave no gap.

Ze refuses the mistakes in this table with the same message at a commit, at a SIGHUP
reload, in `ze config validate` and at a start. The gap is the one exception, described
below the table. The message names the chain or the leaf and gives one command:

| Mistake | Command in the message | What to do after it |
|---------|------------------------|---------------------|
| A `start` or `end` that is not in this format | `delete` that leaf | Set the correct date |
| An `end` that is not after its `start`: the key would be valid for one second at most | `delete` the `end` leaf | Set the correct `end` |
| A `cleartext` password longer than 254 octets: no IS-IS PDU can carry it | `delete` the `secret` leaf | Set a shorter password |
| A chain in use with no key | `ze config edit` | Add a key with the secret your neighbors use |
| A key with no `secret`, in a chain in use | `ze config edit` | Set the `secret` your neighbors use |
| A `secret` in `$9$` form that cannot be decoded, in a chain in use | `delete` the `secret` leaf | Set the `secret` your neighbors use |
| A gap in a chain in use: a time between two `send-lifetime` windows in which no key can sign | `set` the `start` of the later key to the `end` of the earlier one | Nothing |

An `algorithm` that Ze does not know is refused in every chain, at the same four times. The
configuration reader refuses it before IS-IS sees the chain, and its message names the
accepted algorithms.

Deleting an `end` leaves a key with no end. If the key must stop, set a new `end`
before you commit.

A chain is in use when a level or an interface names it and forms that level. The first
three rows apply to every chain. `ze start` exits with status 1 on every mistake in the
table except the gap. The gap rule applies only while the gap is not over. Ze does
not refuse a time before the first window or after the last one, so you can commit a
chain before its first key starts.

A gap does not stop IS-IS from starting, because the clock can be wrong at that moment.
Ze logs a warning, and `ze doctor` reports the gap. During the gap Ze sends nothing that
needs the chain.

A SIGHUP reload that adds `isis` to a running Ze starts IS-IS, so it logs a gap and does
not refuse it. Run `ze config validate` on the file before such a reload.

A chain has no effect on a level that is never formed: a level the instance `level`
leaves out, or on an interface a level its own `level` leaves out. It signs nothing and
requires nothing there.

<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- key-timestamp, key-window -->
<!-- source: internal/component/config/leaf_value.go -- validateLeafRestrictions -->
<!-- source: internal/plugins/isis/auth_keystore.go -- lifetime.contains, validateKeyChainWithPrefix, refuseKeyWindowWithPrefix, refuseLongPasswordWithPrefix, refuseSendGapWithPrefix, withFormedChains -->
<!-- source: internal/plugins/isis/config_tx.go -- configParser, verifyISISConfig -->

**When the key changes.** The signing key changes by a commit, or because its time
has come. Within about one second Ze signs its own LSPs again with the new key,
the LSPs it sends for a LAN included. It also signs again the purges it still holds,
so a neighbor that dropped the old key still learns that an LSP is withdrawn.

Before Ze floods one of its own LSPs, it checks that the stored LSP carries the
authentication the level uses now. If it does not, Ze keeps it back until it is
signed again.

If you change the System ID, Ze purges the LSPs it sent under the earlier one, so
neighbors do not keep a router that no longer exists. The purge can come up to 60
seconds late, in two cases:

- Another router with the same System ID claimed the LSP less than 60 seconds before the
  change. If that router claims it again, Ze leaves the LSP to it and sends no purge.
- Ze restarted just before the change. A neighbor can send back the LSP from before the
  restart, and Ze cannot tell it from the claim of another router. The 60 seconds start
  when that LSP arrives.

**LSPs received before you added the chain.** Ze checks an LSP when it arrives and not
again. LSPs that other routers sent without authentication before you added a chain to
the level stay in the database. Ze still computes routes from them and still floods them
without authentication, until they age out or their router sends a newer LSP that passes
the check. A neighbor that requires authentication discards them.

- Set the chain on every router of the level. Each router then sends its LSP signed,
  and that LSP replaces the old one.
- To find what is left, run `show isis database | recursive`. An LSP with no TLV of
  `type` 10 has no authentication. Its `lifetime` is the time in seconds until it ages
  out.
- To remove them at once, restart Ze. The restart empties the database and drops every
  adjacency. `clear isis adjacency all` does not remove them.

<!-- source: internal/plugins/isis/lsdb/flooding.go -- held, floodCircuitLevel -->
<!-- source: internal/plugins/isis/lsdb_wiring.go -- databaseDetailSnapshot, initLSDB -->
<!-- source: internal/plugins/isis/lsdb/origination.go -- RenewWithdrawals, yieldedLocked -->
<!-- source: internal/plugins/isis/show.go -- clearAdjacencies -->

**No valid key.** A chain can be left with no valid key: every key has expired,
or the first has not started. Ze then sends nothing that
needs the chain and accepts nothing that needs it. It does not fall back to
unsigned PDUs. If the chain protects Hellos, the neighbors on that interface go
down when their hold time ends. On a point-to-point interface Ze then also sends no
ISO 9542 ISH, the packet that starts discovery on such a link. If the chain protects a level, no LSP, CSNP or PSNP of that
level goes out or comes in, so neighbors lose your LSPs when they age out. Once a
key is valid, Ze sends again and needs no command.

To avoid this, leave out the `end` of the newest key, and add the next key before
an `end` you did set. `ze doctor` warns with `doctor-isis-key-chain-no-usable-key`
when a chain in use has no valid key or has a gap that is not over (see
[Readiness checks](#readiness-checks)). A running router logs `isis: PDU not sent,
its key chain cannot sign it` and `isis: PDU discarded, its key chain has no usable
key` with the name of the chain. Each line appears at most once every 10 seconds
for an interface and level, and the chain of the Hellos and the chain of the level are
counted apart. A Hello that cannot be signed also raises `doctor-isis-hello-send-failed`.

<!-- source: internal/plugins/isis/auth_wiring.go -- signOrDrop, verifyFrame -->
<!-- source: internal/plugins/isis/auth_warn.go -- authWarnKey -->
<!-- source: internal/plugins/isis/circuit/runtime.go -- sendP2PHello -->
<!-- source: internal/plugins/isis/lsdb_wiring.go -- refreshDueLevels, holdOwnLSP, renewWithdrawals -->
<!-- source: internal/plugins/isis/doctor.go -- checkKeyChains -->

**A name that does not resolve is refused.** A `key-chain` leaf naming no
`key-chains` entry is rejected by commit, a SIGHUP reload and `ze config
validate`, and the error names the chain and the chains that exist: the leaf is a
leafref to `isis key-chains`, so the editor also completes the chain names. A
misspelled name would otherwise leave the circuit or the level running unsigned,
which reads exactly like asking for no authentication. Naming no chain at all
stays legitimate: that is how you run a circuit unauthenticated.

**Enforcement.** When a chain is configured for a PDU class, a PDU that arrives
with no Authentication TLV, with the TLV not first, or with a digest no current key
matches is **rejected** before it can form an adjacency, enter the database, or
satisfy synchronisation, and `ze_isis_auth_failures_total{level,interface,network_instance}` is
incremented. Authenticated **purges** are enforced per RFC 5304: a zero-lifetime
LSP that is unauthenticated, or that carries any TLV other than the Authentication
TLV, is rejected, so a router without the key cannot spoof a purge by zeroing a
captured LSP's lifetime and re-flooding it.

A point-to-point Hello does not say which level it is for. If you set a hello chain
at one level of a point-to-point circuit, every Hello on that circuit must be
signed, and Ze signs its own with that chain. If you set a chain at both levels, Ze
accepts a key of either.

An ISH can carry only a `cleartext` password. When the hello chains of an interface
hold only HMAC keys, Ze sends the ISH without a password, and accepts one without a
password while one of those keys is valid for receiving. The Hello that follows is
signed, and no adjacency forms without it.

<!-- source: internal/plugins/isis/auth_wiring.go -- verifyFrame -->
<!-- source: internal/plugins/isis/auth_keystore.go -- p2pSendChain -->
<!-- source: internal/plugins/isis/ish_auth.go -- signISHPDU, verifyISHFrame -->

## Redistribution (mesh with BGP)

IS-IS plugs into Ze's protocol-agnostic redistribution framework in both
directions, using the same `redistribute { ... }` block as every other protocol.
Both examples assume you have configured `isis` and `bgp` on the router.
<!-- source: internal/component/config/loader_redistribute.go -- RefuseRedistributeRules -->

**Export IS-IS into BGP.** IS-IS registers a single redistribution source named
`isis`. Importing it into BGP advertises the IS-IS SPF routes (both L1 and L2) as
BGP routes:

```ze-routing-redist-bgp-isis
redistribute {
  destination bgp {
    import isis
  }
}
```

There is one source name `isis` (not per-level `isis-l1`/`isis-l2`): both levels
are exported under it, and the single name is what makes IS-IS self-import
auto-rejected by loop prevention. Per-level redistribution selection is future
work.

**Import other protocols into IS-IS.** An `isis` consumer turns connected, static,
and BGP routes into Extended IP Reachability (TLV 135) entries in the node's own
LSPs, which flood to peers like any other prefix:

```ze-routing-redist-bgp-isis
redistribute {
  destination isis {
    import connected
    import static
    import bgp
  }
}
```

Each redistributed prefix is advertised with the default metric 100, unless the
export chain sets one. `isis filter export` judges every redistributed route before
it enters the LSP: a route the chain rejects is not advertised, and a `statement`
rule's `set { metric ...; }` replaces the default. A reload that changes the chain
judges the routes already redistributed again, so the LSP follows the new chain
without a restart. The chain cannot match on `level`, because the level is where
IS-IS injects the route rather than a property it arrives with. This chain advertises only the /32
loopbacks, at metric 10:

```ze
policy {
  statement loopback-export {
    rule allow-loopbacks {
      when { prefix 0.0.0.0/0 { ge 32; le 32; } }
      set { metric 10; }
      action accept;
    }
  }
}
isis {
  filter {
    export { filters [ loopback-export ]; final deny; }
  }
}
```

A matching /32 hits `action accept` with metric 10 (bypassing `final deny`);
every other prefix misses `allow-loopbacks`, walks into `default continue`, and
is dropped by `final deny`. TLV 135 (IPv4)
carries **no external bit**. A redistributed route is an ordinary reachability
entry; the only wire flag is the up/down bit (RFC 5305 sec 4), which IS-IS sets only
when leaking a prefix to a lower level (RFC 2966), never to mark external origin.
`destination isis { import isis }` is accepted by the schema but is a no-op:
loop prevention rejects redistributing IS-IS into IS-IS.

The block above is the whole configuration. It needs no `bus` endpoint block and
no per-peer `bus` wiring, and a router running IS-IS without BGP needs no `bgp`
block: only a rule that names BGP does, and such a rule with no `bgp` block is
refused at load and at commit. `import bgp` uses the Loc-RIB's registered bus
delivery, and `destination bgp` uses the orchestrator's registered send
messages.

A consumer that registers after a producer emitted is replayed the producer's
current set. The static prefix therefore reaches the LSP whichever of the two
plugins started first. See
[Route Filters and Redistribution](../redistribution/index.md), "Route Redistribution".
<!-- source: internal/component/bgp/config/bus_requirements.go -- checkRedistributionRequirements -->
<!-- source: internal/plugins/redistribute/replay.go -- onConsumerRegistered -->

**Connected and passive interfaces.** IS-IS also advertises its own enabled and
**passive** interface prefixes as internal reachability in its LSPs. A passive
interface forms no adjacency but its prefix is still advertised, so loopbacks and
edge networks are reachable without running the protocol on them. Loopback
(127.0.0.0/8, `::1`), zero-network (0.0.0.0/8) and multicast addresses are
never advertised, so a passive `lo` contributes only the addresses you add to it.

**Counters.** `ze_isis_redist_injected_total{source,afi,network_instance}` and
`ze_isis_redist_withdrawn_total{source,afi,network_instance}` track imported routes;
`ze_isis_redist_inject_failures_total{source,network_instance}` counts failed re-originations; and
`ze_isis_lsp_reoriginations_total{level,network_instance}` counts the LSP re-originations
redistribution drives.

Redistribution feeds the redistribute orchestrator only; the kernel FIB install of
IS-IS SPF routes is the separate Loc-RIB path, ranked at the declared IS-IS
distance (default 115). Each installed path carries the level it was computed
at, so an `isis filter import` chain can match `level [ 1 ]` or `level [ 2 ]`,
and a rule in the same statement can set the distance with `set { distance 110; }`. IS-IS paths carry no tag, because Ze
does not implement RFC 5130, so a filter that reads a tag is refused on IS-IS
([Route Policy at the Loc-RIB](../route-policy/index.md)). IPv6
redistribution (TLV 236) works the same way (see below).

<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- statement rule, set distance -->

## Dual-stack IPv6

Ze runs IPv6 over the same IS-IS instance as IPv4 (RFC 5308). Enable the IPv6
address family per interface; both families then ride a **single shared
shortest-path tree** (single-topology), so one adjacency carries both IPv4 and
IPv6 reachability:

```ze
isis {
  net 49.0001.0000.0000.0001.00
  level l1-l2
  interfaces {
    interface uplink {
      address-family ipv4-unicast { }
      address-family ipv6-unicast { }   # enable IPv6 on this circuit
    }
  }
}
```

With `ipv6-unicast` enabled on at least one circuit, the node:

- advertises the IPv6 NLPID **0x8E** in the Protocols Supported TLV (129) next to
  IPv4's 0xCC;
- carries its IPv6 **link-local** address in the Hello (IIH) IPv6 Interface
  Address TLV (232), and its **non-link-local** addresses in the LSP TLV 232
  (RFC 5308 sec 3 scope rules), so a dual-stack neighbour learns the IPv6
  next-hop (a link-local `fe80::` address with the egress interface);
- advertises its IPv6 prefixes as IPv6 Reachability (TLV 236) in its own LSP;
  **link-local prefixes are never advertised** in TLV 236 (RFC 5308 sec 2);
- runs an IPv6 route-extraction pass over the **same** Dijkstra tree (no second
  SPF), resolves the IPv6 next-hop, and installs IPv6 routes into the kernel FIB
  through the same Loc-RIB path as IPv4 (declared IS-IS distance, default 115, tagged
  `RTPROT_ze`).

Inspect the installed IPv6 routes with `show rib isis | limit family ipv6/unicast`.

**Wide metrics only.** The TLV 236 prefix metric is a full 32-bit value. A prefix
advertised with a metric greater than `MAX_V6_PATH_METRIC` (`0xFE000000`) is
decoded but excluded from normal SPF (RFC 5308 sec 2), so it never enters the
IPv6 routing table.

**IPv6 redistribution** uses the same sources as IPv4.
`redistribute { destination bgp { import isis; } }` exports IS-IS IPv6 routes
to BGP IPv6 unicast. In the other direction,
`redistribute { destination isis { import connected; import static; import bgp; } }`
imports IPv6 prefixes as TLV 236 entries with the external bit set
(RFC 5308 Section 2). The redistribution counters carry an `afi=ipv6` label.
<!-- source: internal/component/config/redistribute/yang/ze-redistribute-conf.yang -- destination and import -->
<!-- source: internal/plugins/isis/redistribute/consumer.go -- IS-IS redistribution -->

**Single-topology caveat.** Because IPv6 rides the IPv4 SPF tree, Ze assumes the
IPv4 and IPv6 topologies are **congruent** when every link that carries IPv4 also
carries IPv6 with the same metric ordering. On a **non-congruent** topology, meaning a
link that is IPv4-only or IPv6-only, or with per-family metric differences, an
IPv6 route may be computed with a next-hop that has no IPv6 reachability,
blackholing that traffic. The correct fix for non-congruent deployments is RFC
5120 Multi-Topology (a separate per-topology SPF), which Ze does not implement.
For the common congruent dual-stack deployment, single-topology is correct and
simpler.

## Observing and clearing IS-IS

The IS-IS engine exposes its state through `show isis <noun>` and its computed
routes through `show rib isis`, and two runtime actions reset operational state
without touching the configuration.

```
show isis neighbor            # adjacencies: system-id, interface, level, state, hold time
show isis database            # LSDB summary (one row per LSP)
show isis database | recursive     # LSDB with each LSP's TLVs decoded
show rib isis | limit family ipv4/unicast    # IS-IS-computed IPv4 routes
show rib isis | limit family ipv6/unicast    # IS-IS-computed IPv6 routes
show isis interface           # circuits: type, metric, hello/hold, passive, DIS, adjacency count
show isis hostname            # system-id -> dynamic hostname (TLV 137, RFC 5301)
show isis spf-log             # recent SPF runs: time, level, trigger, duration, node count

clear isis adjacency all      # tear down every adjacency; they re-form from the next Hello
                              # (clear isis adjacency alone is refused: everything needs all)
clear isis counters           # reset the SPF-run log
```

Select a neighbor's system ID to see all its adjacencies across circuits
and levels. A full LSP ID, including the pseudonode and fragment numbers,
finds matching link-state packets at both levels. Each pair below gives
the same result.

```text
show isis neighbor 0001.0002.000a
show isis neighbor | limit system-id 0001.0002.000a
show isis interface uplink
show isis interface | limit name uplink
show isis database 0001.0002.000a.00-01
show isis database | limit lsp-id 0001.0002.000a.00-01
```
<!-- source: internal/plugins/isis/register.go -- pipeDecls -->

### Which LSPs are this node's own

Every row of `show isis database` and `show isis database | recursive` carries an
`own` field. It is `true` on the LSPs this node originated and `false` on the
LSPs it learned from a neighbour. The field is named `own` in the text column and
in the JSON key, so the two forms of the output use one word for it.

Some other implementations mark the same fact with a character beside the LSP ID.
Ze keeps it in a field of its own, because `*` is an input token in ze (the
selector wildcard for "all") and because a marker glued to an identifier does not
survive `| json` or a downstream match on the ID. The `lsp-id` column holds the
LSP ID and nothing else.

Two diagnoses start with this field:

| What you see | What it means |
|--------------|---------------|
| An `own` LSP whose `lifetime` falls toward 0 | The refresh timer is not re-stamping it. At 0 the node disappears from every neighbour's database. |
| An `own` LSP with `purged` set | This node withdrew the LSP itself (a fragment its state shrank past, a pseudo-node it yielded with the DIS role, an LSP ID suspended after a sequence wrap), or the refresh failed and the LSP aged out. The daemon logs `isis: own LSP purged` at warn level for the same event. |

A purge that ANOTHER router sends for one of this node's un-expired LSPs does not
appear here. It is refused and answered instead, as the next section describes.

### When another router claims one of this node's LSPs

A system is the only authority for its own LSP IDs. When an LSP arrives that
carries one of this node's LSP IDs at a sequence number above the one this node
issued, a zero-lifetime purge included, Ze does not store it and does not flood
it onward. It raises its own origination sequence above the claimed value,
regenerates that LSP, and floods the fresh copy on every circuit of the level, so
the copy every neighbour keeps is this node's own. ISO/IEC 10589 clause 7.3.16.4
c) and clause 7.3.16.1 require that answer, and the same text is published as RFC
1142 sections 7.3.16.4 and 7.3.16.1.

The answer is logged once, at warn level:

```
isis: own LSP claimed by another system, re-originating above it
  level=L2 lsp-id=0000.0000.0001.00-00 claimed-sequence=4211
```

Three shapes get no re-origination, by design:

| Shape | What Ze does |
|-------|--------------|
| A claim BELOW a sequence this node already issued | Nothing. This node's own flood already corrects the sender. |
| A claim on an LSP ID this node does not originate | The LSP is acknowledged in the next PSNP and is not retained (clause 7.3.16.4 a). |
| A REPEAT of a claim already answered | Damped. A retransmission of the same claim does not re-flood the level again. |

A pseudo-node LSP is regenerated by the DIS re-election pass rather than by the
own-LSP origination pass, so its answer lands within one second instead of
immediately.

A claim at the maximum sequence number makes the next origination wrap, which
purges the LSP ID and suspends it for `MaxAge` plus the zero-age lifetime before
restarting from 1. Clause 7.3.16.1 requires that, and a claim that arrives during
the suspension changes nothing. The control against a hostile claim is IS-IS
authentication.

<!-- source: internal/plugins/isis/own_lsp_conflict.go -- reoriginateAboveClaim -->
<!-- source: internal/plugins/isis/lsdb/lsdb.go -- ownConflictResult -->
<!-- source: internal/plugins/isis/lsdb/origination.go -- RaiseSequenceFloor -->
<!-- source: internal/plugins/isis/lsdb/snp.go -- the ack-only PSNP queue -->

The regeneration counts on `ze_isis_lsp_originations_total{level,network_instance}`, which counts
every own-LSP origination, refreshes and regenerations included.

Every `show isis ...` command supports `| status` and `| summary`. Use
`| json` or `| text` to choose the output format. For answers with rows,
use `| table`, `| count` or `| match <pat>`. Of the `show isis` commands, only
`show isis neighbor` declares address fields for `| resolve` and `| origin`.
The IS-IS routes of `show rib isis` carry `show rib`'s address fields,
`prefix` and `next-hop`.
<!-- source: internal/plugins/isis/register.go -- commandDecls -->
<!-- source: internal/component/sysrib/register.go -- commandDecls -->

`clear isis adjacency all` forces a full re-learn (LSP
re-origination + SPF re-run) without closing the circuit; `clear isis counters`
clears only the observational SPF-run history (the Prometheus series are
monotonic process counters and are intentionally not reset).

### Web views

The neighbour and database views are also available in the web UI at `/isis` and
`/isis/database`. Each page renders the current snapshot and refreshes live over
Server-Sent Events as adjacencies and the LSDB change.

### Metrics

Every IS-IS subsystem exports Prometheus series under the `ze_isis_*` prefix,
each carrying the `network_instance` label (`default` or the named VRF):
adjacency gauges (`ze_isis_adjacencies_up{level,interface,network_instance}`,
`ze_isis_adjacencies_total{level,network_instance}`), LSDB gauges/counters
(`ze_isis_lsps`, `ze_isis_lsp_originations_total`, `ze_isis_purges_total`, ...),
flooding/SNP counters (`ze_isis_lsps_received_total`, `ze_isis_csnp_sent_total`, ...),
DIS (`ze_isis_dis_elections_total`, `ze_isis_pseudonode_lsps`), SPF
(`ze_isis_spf_runs_total`, `ze_isis_spf_duration_seconds`,
`ze_isis_routes_installed{level,afi,network_instance}`), authentication
(`ze_isis_auth_failures_total{level,interface,network_instance}`), redistribution
(`ze_isis_redist_injected_total{source,afi,network_instance}`, ...), and the raw
L2 transport (`ze_isis_frames_sent_total{interface,network_instance}`,
`ze_isis_sockets_open{network_instance}`). Removing a named instance zeroes and
deletes its gauge series. The full set with labels is listed in
`docs/plugin-development/metrics.md`.

### Readiness checks

`ze doctor` reports IS-IS readiness problems before the engine starts, checking
both top-level `isis` and every `network { instance <name> { isis } }` block
(emitting instance-scoped `set`/`delete network instance <name> isis ...` fixes
for named instances):

- `doctor-isis-raw-socket`: IS-IS is configured but a raw `AF_PACKET` socket
  cannot be opened (needs `CAP_NET_RAW`, and Linux: on any other host the check
  warns and names the OS); IS-IS forms no adjacencies without it.
- `doctor-isis-net-missing`: the `isis` block is present but no `net` is set;
  IS-IS cannot derive a System ID or originate LSPs.
- `doctor-isis-system-id-mismatch`: an explicit `system-id` disagrees with the
  System ID embedded in the first NET.
- `doctor-isis-interface-level-mismatch`: an enabled interface has no level in
  common with the instance. The diagnostic names the interface and the command
  that sets its `level` to `l1-l2` to use the instance's levels.
  The check reports this mismatch even when a partial configuration has no NET.
- `doctor-isis-key-chain-no-usable-key`: a key chain in use has no key valid now
  for sending, or none for receiving. IS-IS sends or accepts nothing that needs
  that chain. This is a warning. The fix deletes the lifetime of the last key, which
  makes that key valid at all times.
  A gap between two `send-lifetime` windows that is not over is also a warning, because
  IS-IS starts with it. A commit refuses it, so `ze doctor` also lists the gap as the
  error `config-plugin-verify`.
  The same code is an error for every mistake Ze does not start with (see the table in
  "Hitless rotation" above). A running
  router logs the code when it drops a PDU because no key is valid.

<!-- source: internal/plugins/isis/doctor.go -- checkISISConfigSanity -->
<!-- source: internal/plugins/isis/transport/doctor.go -- raw-socket readiness check -->

While IS-IS runs, one more problem is reported as it happens rather than before
the start:

- `doctor-isis-hello-send-failed`: IS-IS could not send a Hello on an interface
  at one level (the link is down, the kernel refused the frame, the Hello is
  larger than the MTU, or its key chain has no key that can sign it), so its
  neighbors drop the adjacency when the hold time expires. The first failure is logged at WARN with the interface, the level
  and the error; the next ones are quiet until a Hello goes out again.
  `ze show warnings` lists the problem until a Hello goes out again at that
  level or the interface is removed. Check the interface with
  `ze show isis interface`.

<!-- source: internal/plugins/isis/circuits.go -- helloSendWarn -->

Each code is explainable with `ze show diagnostic <code>`.

<!-- source: internal/plugins/isis/codes.go -- isisDiagnosticCodes -->


## Related tasks

- [Redistribute routes](https://ze-software.net/release/master/guides/redistribution/) — Choose which sources feed another protocol.
- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/) — Filter routes before they enter the system RIB.


## Feature overview

- [IS-IS](https://ze-software.net/release/master/features/#feature-isis) — Build a dual-stack routing domain with IS-IS adjacencies.


## Implementation evidence

- [IS-IS](https://ze-software.net/release/master/reference/feature-status/#feature-is-is) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
