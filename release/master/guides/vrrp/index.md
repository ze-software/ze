# VRRP

VRRP gives a LAN a gateway address that survives the loss of the router holding
it. Two or more routers share a virtual IP; one is Active (Master) and answers
for it, the others wait. If the Active router dies, a Backup takes the address
over, and the hosts on the segment never change their default gateway.

Ze implements [RFC 9568](https://www.rfc-editor.org/rfc/rfc9568.html) (VRRPv3,
IPv4 and IPv6) by default, and [RFC 3768](https://www.rfc-editor.org/rfc/rfc3768.html)
(VRRPv2, IPv4 only) as a per-group opt-in for talking to older equipment.

> **Status: Experimental.** Wire-format tests and the keepalived scenarios below
> cover particular election, node-death, graceful-stop, and virtual-MAC ownership
> paths; they do not establish a complete implementation or production readiness.
> Tracked-priority handover and recovery have passed live ownership and
> reachability checks against keepalived 2.4.3, including peer loss at reduced
> priority and restoration of the tracked uplink. Those checks cover the corrected
> macvlan receive and unicast-only Backup-filter paths. See
> [RFC status](../../reference/rfcs/index.md#first-hop-redundancy).

The Docker interop lab runs the `vrrp-mastership-keepalived` scenario
(`./le test integration interop`). Ze at priority 200 and keepalived 2.4.3 at 100 contend
for one virtual IP on a shared segment, VRID 10, VRRPv3 pinned on both sides
(keepalived speaks v2 by default, and RFC 9568 Section 7.1 has a v3 router discard
a v2 advertisement, so the two would never see each other). Every assertion reads
which container owns the address with `ip -o -f inet addr` inside that container,
never from ze's own output.

| Phase | What it asserts |
|-------|-----------------|
| 1 | Ze holds the virtual IP alone, continuously, for longer than keepalived's Active_Down_Interval. Held over a window and not read at an instant: a build whose `SendAdvert` returned without sending passed the instantaneous form. |
| 2 | Ze gets SIGTERM and keepalived takes the address over inside its own Active_Down_Interval (3 x 1s + Skew_Time = 3.61s at priority 100). Only ze's RFC 9568 Section 6.4.3 shutdown Priority 0 advertisement collapses that wait, so the bound is an assertion about ze rather than about a timeout. |
| 3 | Ze returns, preempts, and keepalived releases. The election runs again rather than latching. |

Split brain is its own assertion: two owners is what a scenario watching only its
own side would call a pass.

<!-- source: internal/le/interoplab/bgp/checkers.go -- the three mastership phases -->
<!-- source: internal/le/interoplab/bgp/prepare.go -- keepalived container preparation -->

A second scenario, `vrrp-v2-owner-keepalived`, runs Ze as a VRRPv2 address owner.
keepalived claims the same address at priority 255 from a greater source address.
RFC 3768 Section 7.1 has the owner discard every advertisement, so Ze keeps the
address on its virtual-MAC interface and counts each discard as `owner` under
`packet-errors` in `show vrrp | statistics`. Without the discard, keepalived's
advertisement wins the tie-break and Ze gives the address up.

<!-- source: internal/le/interoplab/bgp/checkers.go -- vrrp-v2-owner-keepalived -->

The IPv6 unsolicited Neighbor Advertisement burst on promotion is resolved on the
caller's goroutine, because netlink sockets are created in the calling thread's
network namespace and a lazy resolution on the announcer worker saw the wrong one.
A compile-time check pins that path: a type assertion cannot report a break, so the
break is a build error instead.

<!-- source: internal/plugins/vrrp/transport/transport.go -- AnnounceMaster, v6SourceWarmer -->
<!-- source: internal/plugins/vrrp/transport/backend_linux.go -- warmV6Source, var _ v6SourceWarmer -->

### IPv4 forwarding and redirects

VRRP supplies the virtual gateway addresses and MACs; IPv4 forwarding must also
be enabled for the router, including its virtual-MAC interfaces. A system-wide
`net.ipv4.ip_forward=1` before group creation enables forwarding on those devices.

When Linux emits an ICMP redirect for a packet sent to a virtual MAC, its source
is that virtual router's VIP. Ze sets
`net.ipv4.icmp_errors_use_inbound_ifaddr=1` while IPv4 groups exist so that the
reverse route to a host cannot select the physical address or another group's
VIP. This affects IPv4 ICMP error source selection throughout the network
namespace. The prior value is restored when the last IPv4 group is removed;
Ze does not disable redirects.

<!-- source: internal/plugins/vrrp/dataplane_linux.go -- globalDataplaneSysctls, applyDataplaneSysctls, revertDataplaneSysctls -->


## Configuration

A VRRP group lives under the interface unit's address family, next to the
addresses it backs:

```ze
interface {
    backend kernel;
    ethernet lan {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv4 {
                address [ 192.0.2.251/24 ];
                vrrp {
                    group uplink {
                        vrid 10;
                        virtual-address [ 192.0.2.1 ];
                        priority 200;
                    }
                }
            }
        }
    }
}
```

`group uplink` is a name you choose, for your own readability: it names the
group in `show vrrp` output, in log lines, and in the `group` metric label. It
carries no protocol meaning. The protocol identity is `vrid`, which is
mandatory, must be 1..255, and must match on every router in the group.

The two routers in a group differ only in `priority`. Give the router you want
to win the higher number.

| Leaf | Default | Meaning |
|------|---------|---------|
| `vrid` | none (mandatory) | Virtual Router ID, 1..255. The same value on every router in the group. |
| `virtual-address` | none (at least one) | The address(es) the group backs. A leaf-list: `[ 192.0.2.1 192.0.2.2 ]`. |
| `priority` | 100 | 1..254. Highest wins. 255 is reserved for the address owner and is assigned by ze, never by you. |
| `preempt` | true | Whether a higher-priority router takes mastership back when it returns. |
| `preempt-delay-seconds` | 0 | 0..3600. How long a returning higher-priority router waits before preempting. Useful when a router's uplinks converge more slowly than it boots, so it does not take the gateway back before it can forward. |
| `accept-mode` | false | VRRPv3 only. Whether a non-owner Active accepts packets addressed to the virtual IP. False is the RFC default and means a ping to the virtual IP gets no reply from a non-owner. Forwarding, ARP and Neighbor Discovery are unaffected. |
| `advertise-interval-milliseconds` | 1000 | How often the Active router advertises. |
| `version` | 3 | `2` opts this group into VRRPv2. |
| `checksum` | rfc9568 | IPv4 VRRPv3 only. `rfc5798-compatible` computes the checksum over the IPv4 pseudo-header as RFC 5798 did, which keepalived requires. See [Running beside keepalived](#running-beside-keepalived). |
| `track` | absent | Interfaces whose loss lowers the priority this group advertises. See [Tracking an interface](#tracking-an-interface). |

### Tracking an interface

A group can watch other interfaces and lower the priority it advertises while
one of them is down. That is how a router hands the gateway over when an uplink
fails, rather than only when VRRP itself stops.

```ze
interface {
    backend kernel;
    ethernet wan { mac { match 00:00:5e:00:53:02; } unit 0 { ipv4 { address [ 198.51.100.1/24 ]; } } }
    ethernet lan {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv4 {
                address [ 192.0.2.251/24 ];
                vrrp {
                    group uplink {
                        vrid 10;
                        virtual-address [ 192.0.2.1 ];
                        priority 200;
                        track {
                            interface wan {
                                priority-decrement 150;
                            }
                        }
                    }
                }
            }
        }
    }
}
```

While `wan` is down this router advertises 50 instead of 200, so a Backup
configured at 100 takes the gateway. When `wan` returns, the router advertises
200 again and takes it back (subject to `preempt`).

The decrement changes preference, not eligibility. Ze remains Active until it
receives a winning advertisement; it does not resign merely because an uplink
went down. The higher-priority Backup must have preemption enabled to take over.
If that peer then disappears while the tracked interface is still down, Ze can
take the gateway at priority 50. A returning peer at 100 takes it back, and
restoring the tracked interface lets Ze preempt at 200.

| Leaf | Default | Meaning |
|------|---------|---------|
| `interface <name>` | none | The interface to watch. Up to 16 for one group. The name is an interface from the interface tree, or a kernel device name. |
| `priority-decrement` | none (mandatory) | 1..254. The priority subtracted while this interface is down. |

Four rules decide what tracking does:

- **Decrements add up.** Two tracked interfaces down cost the sum of their
  decrements.
- **The result never falls below 1.** RFC 9568 Section 5.2.4 keeps a Backup
  router in 1..254, and 0 says the Active router stopped participating, so a
  decrement at or past the configured priority leaves this router at 1.
- **A name Ze cannot resolve counts as DOWN.** An uplink Ze cannot find is not
  carrying traffic. Ze logs the resolver error, so a typo shows up in the log
  rather than in an unexplained priority.
- **Tracking is refused on the address owner.** That router advertises 255 (RFC
  9568 Section 5.2.4), so no decrement could take effect. Ze rejects the
  configuration rather than accepting it and ignoring it.

Ze reads the tracked interface's OPERATIONAL state and nothing else. An
interface that is up while it blackholes traffic still counts as up. `show vrrp`
reports `effective-priority` beside the configured `priority`, and lists the
tracked interfaces that are down now under `tracked-down`.

Ze tracks an interface. It does not track a route or run a health-check script:
both need machinery Ze does not have, and neither is configurable.

### Choosing a version

Both routers must use the same version. If the versions differ, each router
ignores the other's advertisements and both claim the virtual address.

VRRPv3 is Ze's default. VyOS and keepalived use version 2 for IPv4 unless you
set them to version 3. Beside such a router, set version 3 on it, or set
`version 2` on Ze's group:

```ze
interface {
    backend kernel;
    ethernet lan {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv4 {
                address [ 192.0.2.251/24 ];
                vrrp {
                    group legacy {
                        vrid 20;
                        version 2;
                        virtual-address [ 192.0.2.5 ];
                        advertise-interval-milliseconds 2000;
                    }
                }
            }
        }
    }
}
```

VRRPv2 is IPv4-only and has no `accept-mode`; ze rejects a config that combines
them rather than ignoring the leaf. The two versions also encode the advertise
interval differently, which constrains what you can ask for:

| Version | Interval encoding | Valid `advertise-interval-milliseconds` |
|---------|-------------------|------------------------------------------|
| 3 | centiseconds | any multiple of 10 |
| 2 | whole seconds | any multiple of 1000 |

Ze refuses an interval it cannot put on the wire instead of silently rounding
it, because a rounded interval is a timing mismatch you would only discover as a
flapping election.

RFC 3768's authentication types are deliberately not implemented: RFC 9568
Section 9 removed them, as they protect against no real attack.

### Running beside keepalived

RFC 9568 computes the IPv4 VRRPv3 checksum over the VRRP message alone, and ze
does the same by default. keepalived, and other routers written to RFC 5798,
compute it over an IPv4 pseudo-header as well and drop an advertisement in the
other form, so the two routers never hear each other and both take the virtual
IP. Set `checksum rfc5798-compatible` on a group that shares its segment with
them:

```ze
interface {
    backend kernel;
    ethernet lan {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv4 {
                address [ 192.0.2.251/24 ];
                vrrp {
                    group gateway {
                        vrid 10;
                        checksum rfc5798-compatible;
                        virtual-address [ 192.0.2.1 ];
                    }
                }
            }
        }
    }
}
```

A group accepts only the form it is configured for, so every router in the
group needs the same choice. A mismatch shows up as a rising `checksum` count
in `show vrrp | statistics` and the `ze_vrrp_packet_errors_total` metric. The leaf
exists only for IPv4: IPv6 covers a pseudo-header in both RFCs. Version 2 always
sums the message alone and refuses `rfc5798-compatible`.

### IPv6

An IPv6 group's first virtual address must be the link-local one, because
RFC 9568 Section 5.2.9 makes the first address the advert's source identity:

```ze
interface {
    backend kernel;
    ethernet lan {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv6 {
                address [ 2001:db8::2/64 ];
                vrrp {
                    group uplink-v6 {
                        vrid 10;
                        virtual-address [ fe80::1 2001:db8::1 ];
                        priority 200;
                    }
                }
            }
        }
    }
}
```

IPv4 and IPv6 groups are independent state machines even when they share a
`vrid`, so a group of each on one unit is normal and correct.

IPv6 needs none of the ARP-flux sysctls IPv4 needs: Neighbor Solicitation for
the virtual IP targets its solicited-node multicast group, which only the
virtual-MAC macvlan joins (the parent does not hold the virtual IP), so the
parent never competes to answer. Ze does disable Duplicate Address Detection on
that macvlan (`accept_dad=0`): a virtual IP lives on one router at a time, so DAD
would only add a tentative window during which the address is unreachable right
after a promotion. It also stops that macvlan answering ARP (`arp_ignore=8`), so
the IPv6 virtual MAC is never offered for an IPv4 address, and makes it a router
on the link (`forwarding=1` on the macvlan only), so its Neighbor Advertisements
for the virtual IP carry the Router flag RFC 9568 Section 6.4.3 requires. The
macvlan derives no IPv6 link-local from the virtual MAC (`addr_gen_mode` none,
RFC 9568 Section 7.4): its only link-local is the group's first virtual address,
present while the group is Active, which is also the source of its ICMPv6
redirects. No automated test checks IPv6 interoperability with keepalived:
the committed keepalived QEMU lab runs IPv4 groups only.

### The address owner

If a group's virtual address equals an address configured on the unit, that
router owns the address and ze assigns it priority 255 automatically
(RFC 9568 Section 5.2.4). The owner always wins. Do not set `priority 255`
yourself; ze rejects it, because the owner is derived from the addresses, and a
hand-set 255 on a non-owner would claim an authority the router does not have.

A `version 2` owner discards every advertisement it receives, as RFC 3768
Section 7.1 requires, and counts each one under the `owner` packet-error reason.
A second box claiming the same address therefore cannot demote it. A
`version 3` owner follows RFC 9568 erratum 8298 instead: it processes the
advertisement, so two owners of one address resolve by election. It still
treats the advertisement as a sign of misconfiguration: each one is counted
under the `owner-conflict` packet-error reason, and a warning naming the
sender is logged at most once a minute per group. The exception is a `version 3`
group configured `checksum rfc5798-compatible`: that group keeps RFC 5798 as
published, so its owner discards every advertisement it receives, as RFC 5798
Section 7.1 requires, and counts each one under the `owner` reason.

A `version 2` backup that receives an advertisement whose address list differs
from its own counts it under `address-list`. It drops it, unless the sender
advertised priority 255: an advertisement from the address owner is still
processed, as RFC 3768 Section 7.1 says.

<!-- source: internal/plugins/vrrp/instance.go -- onPacket, the v2 and rfc5798-compatible owner discard and the address-list carve-out -->
<!-- source: internal/plugins/vrrp/instance.go -- noteOwnerConflict, the v3 owner count and rate-limited log -->

## Proxy ARP is refused

RFC 9568 Section 8.1.3 says: "If Proxy ARP is to be used on a VRRP Router, then
the VRRP Router MUST advertise the Virtual Router MAC address in the Proxy ARP
message." Linux answers a proxy ARP request with the receiving device's own MAC
([LL-PROXY-ARP-MAC](https://github.com/ze-software/ze/blob/main/docs/architecture/linux-limitations.md#ll-proxy-arp-mac)), so
hosts would keep a MAC that does not move on failover.
<!-- source: internal/plugins/vrrp/proxyarp.go -- validateNoProxyARP -->

Use `ze config validate <file>` to check a file offline. The VRRP plugin
also checks the candidate before the daemon applies a change from
`commit now` in the configuration editor. Both checks refuse proxy ARP on
any unit that carries an IPv4 VRRP group.
<!-- source: internal/plugins/vrrp/register.go -- verifyVRRPConfigSections, parseAndVerify -->

Proxy ARP can come from `ipv4 proxy-arp true` on the unit, a
`sysctl-profile` on the unit that sets `proxy_arp` (the builtin `proxy` profile
or one of your own), or a `sysctl setting` of `net.ipv4.conf.<device>.proxy_arp`,
`net.ipv4.conf.all.proxy_arp` or `net.ipv4.conf.default.proxy_arp`. The last one
counts because ze creates the virtual-MAC macvlan, which takes the `default`
value. `proxy_arp_pvlan` (private VLAN proxy ARP) is the same reply path, so
Ze also refuses the same keys ending in `proxy_arp_pvlan`.
<!-- source: internal/plugins/vrrp/proxyarp.go -- walkProxyARPUnits -->

Ze checks the configured interface name and the kernel device name when it
can resolve the device. An Ethernet interface can select the device by
`os-name` or by hardware address, for example `mac { match 00:11:22:33:44:55; }`.
For a VLAN, Ze checks both `lan.100` and the sysctl spelling `lan/100`.
Turn off proxy ARP there, or run the group on an interface without it.
<!-- source: internal/plugins/vrrp/proxyarp.go -- validateNoProxyARP -->
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- interface-l2 mac match -->

The same check runs on a runtime write: `set sysctl <key> <value>` that turns
proxy ARP on for a device a running IPv4 VRRP group uses, or for `all` or
`default`, is refused with the same explanation.

<!-- source: internal/plugins/vrrp/proxyarp.go -- validateNoProxyARP, refuseLiveProxyARP -->

## The virtual MAC

Each group gets its own macvlan device carrying the RFC virtual MAC:

| Family | Virtual MAC |
|--------|-------------|
| IPv4 | `00:00:5e:00:01:{vrid}` |
| IPv6 | `00:00:5e:00:02:{vrid}` |

This is why failover works without the hosts noticing. The virtual MAC moves
with the virtual IP, so a host's ARP or neighbour entry for the gateway stays
valid: the address it points at simply arrives from a different router. Ze
additionally sends gratuitous ARP (IPv4) or unsolicited Neighbor Advertisements
(IPv6) on promotion so switches relearn the port immediately.

The macvlan is created and destroyed with the group. It belongs to the plugin,
not to your config, and you do not declare it.

It hangs off the device the interface's hardware selector names. If you pin an
interface to a NIC with `mac/match`, or alias it with `os-name`, the virtual
router lives on THAT NIC, and the kernel name it currently wears does not
matter. Move the card to another slot, or let the kernel rename it, and the group
follows by itself. A group on a VLAN-tagged unit lives on the tag of
the selected device, not on the tag of the name you chose.

When a card goes and comes back, for example because its driver was loaded again, Ze builds
the group on it within seconds, with no commit. Events that do not change the card of a group
leave it alone: it keeps its state and its timers.

The `device` label on ze's VRRP metrics and state-change events names that same
resolved device. On an interface with no selector nothing changes, because the
logical name and the kernel name are the same string. On a selected interface
the label carries the NIC's kernel name rather than the name you chose, so a
dashboard or alert keyed on the old value follows it.

A selector that names no present device, or that more than one device answers,
runs no virtual router at all. Ze does not fall back to a device that merely
shares the interface's name: that device is not the link you asked to protect.
The group starts when the selector answers exactly one device, and the daemon
logs the reason while it does not. `ze doctor` names the group until it runs. Ze starts a
group whose network card is missing when the card appears, and looks for the card every 30
seconds in case the message of the kernel was lost. After any other failure it tries
again by itself, after 1 second at first and every 30 seconds at the longest.

A missing card does not hold up your commits. You can change other interfaces meanwhile, and
you can delete a bridge together with its group in one commit:

```
doctor-vrrp-group-waiting: VRRP group gateway (VRID 10) on lan unit 0 does not run: lan has no network card. Ze starts it when the card is there.
fix: ze show interface
```

A commit does not wait for its groups. Ze starts, changes and stops them when it has
accepted the commit, so a commit that fails changes no group. A group that cannot start
does not refuse the commit: `ze doctor` shows `doctor-vrrp-group-waiting` with the last
answer. Meanwhile the other groups keep their state and their timers.

When you give an interface another name on the same network card, its group keeps the
macvlan. The router resigns under the old name and takes part in the election again under
the new one.

A group that is ALREADY running is never stopped by a resolution failure. Ze
cannot tell "this NIC is gone" from "I could not read the interface list this
second", and treating the second as the first would fail a working master over
for a transient error. A running group keeps the device it is on, and the
ordinary liveness check decides whether it advertises there: if the NIC really
did go away, the group stands down, `ze doctor` names it, and it comes back by
itself when the NIC returns, with no commit from you.
<!-- source: internal/plugins/vrrp/groupkeeper.go -- run, cardMissing -->
<!-- source: internal/plugins/vrrp/cardwatch.go -- cardWatch, groupCards -->

A host on the segment that resolves the virtual IP gets the **virtual MAC**, not
the router's real MAC, so failover is transparent at L2: the address moves to a
different router without the host's ARP or neighbour entry changing. Achieving
this on Linux, where the macvlan's parent holds a real address in the same
subnet, requires the macvlan to be the sole ARP responder for the virtual IP.
Ze arranges that automatically when it creates the macvlan (you configure
nothing): the device is created in macvlan *private* mode, the virtual IP is
installed with the parent's subnet prefix, and a small set of `arp_ignore`,
`arp_filter`, and `rp_filter` sysctls stop the parent answering for the virtual
IP while letting the macvlan answer with the virtual MAC. This mirrors what
keepalived's `use_vmac` does, and ze restores the sysctls it changed when the
last group on an interface goes away. This behaviour is verified against
keepalived under QEMU (`le test`'s VRRP interop lab).

If Ze cannot read or set a required sysctl, the group does not start. It attempts
to restore shared settings changed by that setup and reports both setup and
restoration errors. Failed restores retain the original values even when no
group started. A later config apply retries the affected restoration before
setup; teardown also retries settings no longer held by an active group.

A few consequences of this mechanism are worth knowing:

- **Ze owns the parent's `arp_ignore`, `arp_filter`, and `rp_filter` while a
  group is active.** It re-asserts them in and after every commit, so if you also set
  those knobs on the same interface unit, ze's values win for as long as VRRP
  runs there. Do not rely on a conflicting manual setting on a VRRP interface.
- **Two namespace-wide settings stay changed while IPv4 groups exist.**
  `net.ipv4.conf.all.rp_filter=0` lets the macvlan disable reverse-path filtering,
  and `net.ipv4.icmp_errors_use_inbound_ifaddr=1` selects the inbound virtual
  router's address for ICMP errors. Normal teardown attempts to restore both
  saved values; failures are logged and retain the originals for retry. SIGKILL
  skips cleanup and leaves the settings in place until the namespace is reset
  or an operator restores them.
- **The address owner answers with the virtual MAC too.** When the virtual IP
  equals a real address on the unit, that address also lives on the parent, and
  the kernel would answer ARP and Neighbor Solicitations for it from the parent
  with the real MAC. ze installs the address on the macvlan as a host route (to
  avoid a duplicate subnet route) and drops the parent's answers for it with two
  firewall tables, `ze_vrrp_owner_arp` and `ze_vrrp_owner_nd`, which
  `show firewall ruleset` lists. Hosts therefore learn only the virtual MAC, as
  the RFCs require. The ARP table needs a kernel built with
  `CONFIG_NF_TABLES_ARP`; ze's appliance kernel has it.
- **A Backup drops traffic sent to the virtual MAC.** The virtual-MAC interface
  exists in every state, and the kernel would forward what it receives even with
  no virtual IP on it. While a group is not Active, ze drops host-type unicast
  received on that PRIVATE interface with the firewall table `ze_vrrp_backup`,
  which `show firewall ruleset` lists. Multicast VRRP advertisements and IPv6 ND
  remain receivable. The Active router forwards the virtual-MAC unicast traffic.
- **First-resolution race (IPv4 only).** The very first host to ARP for the
  virtual IP right as a router becomes Active can, for one resolution, cache the
  parent's real MAC before the macvlan takes over; it converges to the virtual
  MAC on its next resolution. keepalived's `use_vmac` behaves identically. IPv6
  has no such race (Neighbor Solicitation is not a broadcast).

## Operating

| Command | Shows |
|---------|-------|
| `show vrrp` | Every group: state, priority, vrid, virtual addresses. |
| `show vrrp \| limit name lan` | Only the groups on one interface. `show vrrp lan` is the same command. An interface that hosts no group is refused, and the refusal lists the interfaces that do. |
| `show vrrp \| statistics` | Per-group counters, including rejected packets and why. |
| `clear vrrp statistics all` | Resets every group's counters. `clear vrrp statistics` alone is refused. |

State changes are logged as `vrrp: state change` with `from`, `to`, and a
`reason`, so a failover leaves a record of what triggered it.

`show vrrp` lists `filters-waiting` for a group when the firewall did not take the last
change of one of its dataplane filters. The group stays in the election meanwhile, and
Ze tries again by itself, at least every 30 seconds. `ze doctor` says what the group
does wrong until then, and what the firewall answered.
<!-- source: internal/plugins/vrrp/filterretry.go -- waitingFilters, filterRetryLoop -->

| Name | The filter |
|------|------------|
| `backup-discard` | Stops a backup from forwarding frames sent to the virtual MAC. If its removal waits on a master, hosts have no gateway through this router. |
| `accept-mode` | Stops a master from accepting packets sent to the virtual address, unless `accept-mode true` or ownership allows it. |
| `address-owner` | Stops the parent interface from answering for the virtual address with its physical MAC. |

The terminal lab keeps the shown Ze process running throughout two failures.
First, losing `zetrk1` lowers its priority from 200 to 50, below keepalived's
100. Then stopping only keepalived lets Ze take the VIP even at priority 50:
tracking changes preference, not eligibility. Restarting keepalived hands
the VIP back; restoring the tracked uplink lets Ze preempt at 200. The lab
checks exclusive VIP ownership, the VRID 12 virtual MAC and reachability
through each transition.
<!-- source: internal/le/site/terminaldemo/validate_topic_vrrp.go -- checkTopicVRRPTracking -->

### Demo: Keep a gateway available if a link fails

The Virtual Router Redundancy Protocol (VRRP) lets two routers share one gateway address. We’ll disconnect a link and check which router takes over.

[Download the asciicast recording](../../../../assets/demos/vrrp-tracking.cast?v=697ae12d0d) · [Plain-text transcript](../../../../assets/demos/vrrp-tracking.txt?v=577d1b843c)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 2 minutes 40 seconds.

```console
VRRP tracking and peer-failover walkthrough

Lab: VIP 203.0.113.1, VRID 12; shown Ze priority 200 and keepalived priority 100.
$ ze-demo card topic-vrrp overview
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze cli -c 'show vrrp | no-more'

Load: gateway group and tracked zetrk1 decrement 150 in one SSH candidate.
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/vrrp/1-group.conf
ze# show | compare
ze# load file absolute merge topics/vrrp/2-tracking.conf
ze# show | compare
ze# commit now

Proof: show vrrp, kernel VIP ownership, virtual MAC and a real reachability probe.
$ ze-demo card topic-vrrp proof
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ip -br address show
$ ip netns exec showcase-vrrp ping -I eth0 -c 3 -W 2 203.0.113.1

Failure: uplink down makes Ze Backup at 50; stopping only keepalived makes Ze Master at 50.
$ ze-demo card topic-vrrp failure
$ ze-demo run showcase-lab control tracked-uplink down
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ip link show zetrk1
$ ip -n showcase-vrrp -br address show
$ ping -I zeptrk0 -c 3 -W 2 203.0.113.1
$ ze-demo card topic-vrrp takeover
$ ze-demo run showcase-lab control keepalived stop
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ip -br address show
$ ip -n showcase-vrrp -br address show
$ ip netns exec showcase-vrrp ping -I eth0 -c 3 -W 2 203.0.113.1

Fix: restart keepalived (Ze Backup 50), restore uplink (Ze Master 200), inspect statistics and reachability with the same shown PID.
$ ze-demo card topic-vrrp fix
$ ze-demo run showcase-lab control keepalived start
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ip -n showcase-vrrp -br address show
$ ze-demo run showcase-lab control tracked-uplink up
$ ze cli -c 'show vrrp | limit name zeptrk0 | no-more'
$ ze cli -c 'show vrrp | statistics | no-more'
$ ip -br link show
$ ip netns exec showcase-vrrp ping -I eth0 -c 3 -W 2 203.0.113.1
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze-demo card topic-vrrp recap
```


For Prometheus:

| Metric | Meaning |
|--------|---------|
| `ze_vrrp_state{device,group,vrid,family}` | Current state of each group. |
| `ze_vrrp_transitions_total` | State transitions, for spotting a flapping group. |

## Requirements and limits

**A ping to the virtual IP gets no reply unless you ask for one.** RFC 9568
Section 6.4.3 says a non-owner Active router must not accept packets addressed to
the virtual IP, and `accept-mode` defaults to false, so ze installs a drop rule
for the virtual addresses while the group is Active. Forwarding is unaffected:
hosts using the virtual IP as their default gateway keep working, the router
still answers ARP and Neighbor Discovery for it, and IPv6 Neighbor Solicitations
and Advertisements are never dropped. Set `accept-mode true` if you monitor the
gateway by pinging its virtual IP. The router that owns the address as a real
interface address accepts on it whatever the leaf says. The rules appear in
`show firewall ruleset` under the `vrrp` table.

**Tracking watches an interface, not a route or a script.** `track interface`
lowers the advertised priority while a watched interface is down, as Junos and
Nokia do. VyOS differs: there, a tracked interface that goes down puts the group
in the FAULT state, and the router leaves the election. Route tracking and
health-check-script tracking are not implemented: a tracked route needs a watch
keyed on a prefix, and a health check needs a script runner with its own timers
and security surface. Apart from tracking, failover is driven by VRRP's own
triggers: loss of the Active router's adverts, carrier loss on the VRRP
interface, or a graceful stop.

## VPP data plane

On the VPP data plane (`interface backend vpp`, compiled when
`ze_vpp` is linked), VRRP dispatches from `internal/plugins/vrrp/backend.go` to
the compound-gated `internal/plugins/vrrp/vpp` backend (`ze_vrrp && ze_vpp`),
which programs VPP's native `vrrp_plugin.so` via GoVPP (`binapi/vrrp`) instead
of Linux macvlans and raw sockets.

```ze
vpp { enabled true; }
interface {
    backend vpp;
    ethernet wan0 {
        unit 0 {
            ipv4 {
                address [ 192.0.2.251/24 ];
                vrrp {
                    group gw4 {
                        vrid 42;
                        checksum rfc5798-compatible;
                        virtual-address [ 192.0.2.1 ];
                        priority 150;
                        accept-mode true;
                    }
                }
            }
            ipv6 {
                address [ fe80::2/64 2001:db8:42::2/64 ];
                vrrp {
                    group gw6 {
                        vrid 42;
                        virtual-address [ fe80::42 2001:db8:42::1 ];
                        priority 140;
                    }
                }
            }
        }
    }
}
```
<!-- source: internal/plugins/vrrp/backend.go -- RegisterBackend, validateForBackend -->
<!-- source: internal/plugins/vrrp/vpp/verify.go -- Verify -->
<!-- source: internal/plugins/vrrp/vpp/translate.go -- TranslateGroup -->
<!-- source: internal/plugins/vrrp/vpp/driver.go -- Driver.Apply, Driver.Snapshots, Driver.Statistics -->
<!-- source: internal/plugins/vrrp/vpp/register_startup.go -- vrrpPluginRequired -->
<!-- source: internal/plugins/vrrp/vpp/interface_roles.go -- interfaceRoleUsages -->

| Item | Kernel (`backend kernel`) | VPP (`backend vpp`) |
|------|---------------------------|---------------------|
| Supported parent interface kinds | `ethernet`, `bond`, `dummy`, `veth`, `bridge` (and VLAN units) | `ethernet`, `bond`, `dummy` (and VLAN units). `bridge` is accepted and not tested yet. `veth` is refused by its parent `ze:backend "kernel"` gate |
| Protocol version | VRRPv3 (`version 3`, default) and VRRPv2 (`version 2`, IPv4) | VRRPv3 (`version 3`) only; `version 2` is refused at verify/commit |
| IPv4 checksum mode | `rfc9568` (default) or `rfc5798-compatible` | `rfc5798-compatible` required (`vrrp_adv_csum` uses the RFC 5798 IPv4 pseudo-header); default `rfc9568` is refused naming `interface backend vpp` and `checksum rfc5798-compatible` |
| `preempt-delay-seconds` | `0..3600` seconds | Must be `0`; non-zero values are refused (`vrrp.api` has no hold-down timer) |
| Tracked interface requirement | Link operational state of any named interface | VPP `sw_if_index` via `VrrpVrTrackIfAddDel`; per VPP's `vrrp_intf_is_up`, the tracked VPP interface must be admin up, link up, and carry an address of the group's family (`vrrp_intf_ip_up`), or VPP applies its decrement immediately |
| Startup plugin & role tracking | N/A | Auto-enables `plugin vrrp_plugin.so { enable }` in managed `startup.conf`, verifies live `binapi/vrrp` message CRCs (`doctor-vpp-vrrp-plugin`), and registers `vpp.RoleFeature` on hosting VPP interfaces |
| Operational commands & events | `show vrrp`, `show vrrp \| statistics`, `clear vrrp statistics all`, `ze_vrrp_*` metrics, `vrrp:state-change` | Same `show vrrp` / `\| statistics` readback from live `VrrpVrDump`, same `ze_vrrp_state` / `ze_vrrp_transitions_total` metrics & `vrrp:state-change` events driven by `WantVrrpVrEvents`; `clear vrrp statistics all` returns `0` (`vrrp.api` has no per-VR advert counter reset RPC) |

**Kernel backend only vs VPP-supported kinds.** `veth` parent
interfaces, `version 2`, IPv4 `checksum rfc9568`, `preempt-delay-seconds > 0`,
and builds compiled without `ze_vpp` still fail closed on validation, commit,
reload, and `ze doctor` when VRRP is configured under `interface backend vpp`.

**Moving the interfaces between the kernel and VPP.** One commit moves the groups too, in both
directions. This router does not serve the virtual addresses from that commit until the groups
run on the other side, and the other router takes them over after its usual timeout. A commit
that changes `interface backend` and is then refused interrupts the groups in the same way, so
choose a quiet moment. VPP refuses the default IPv4 checksum, so set
`checksum rfc5798-compatible` on this router and its peers before you move.
<!-- source: internal/component/iface/backend_switch.go -- takeBackend -->
<!-- source: internal/plugins/vrrp/backend.go -- applyGroups -->

**When VPP refuses a group.** The commit is accepted, and the other groups run. `ze doctor`
names the group with the last answer of VPP (`doctor-vrrp-group-waiting`), and Ze tries again
by itself. What the configuration alone decides is still refused at the commit.
<!-- source: internal/plugins/vrrp/groupkeeper.go -- applyCommit, owesRetry -->

**When VPP stopped, or is starting again.** A group is a part of an interface, and a commit that
changes an interface is refused while Ze has lost its connection to VPP
([When VPP does not answer](../vpp/index.md#when-vpp-does-not-answer)). Commit again when Ze is connected
to VPP. The groups that Ze accepted before come back by themselves.
<!-- source: internal/component/iface/commit_step.go -- missingAnswerError -->
<!-- source: internal/plugins/vrrp/vpp/driver.go -- Apply -->

**Default instance only.** Ze refuses a VRRP group on an interface that a named
[network instance](../network-instances/index.md) lists. `track interface` can name such an
interface, because VRRP reads only its link state.
<!-- source: internal/plugins/vrrp/register_interface_use.go -- init -->

**A virtual address that a BGP peer uses cannot be deleted alone.** When a BGP peer
has the `virtual-address` as its `connection local ip`, Ze refuses a commit that
deletes the address, its group or its interface, and the refusal names the group.
Change or delete the peer in the same commit
([the rule](../config-reload/index.md#an-address-that-bgp-still-uses)).
<!-- source: internal/plugins/vrrp/register_interface_use.go -- virtualAddressValues -->
<!-- source: internal/component/bgp/config/local_address_removed.go -- verifyLocalAddressKept -->

**A BGP peer on a virtual address runs on the master only.** When a BGP peer has the
`virtual-address` as its `connection local ip`, it waits on the backup router, and
`show bgp peer` gives the reason `address-wait`. The peer starts when this router
becomes master and has the address. When the router becomes backup again, Ze does not end
the session at once. The session ends when TCP fails or the hold time ends, and the peer
then waits.
<!-- source: internal/component/bgp/reactor/peer_local_address.go -- awaitLocalAddress -->
<!-- source: internal/plugins/vrrp/instance.go -- doInstallVIPs, doRemoveVIPs -->

Such a peer needs two settings on both routers:

- `connection local accept false` on the peer. Without it Ze must listen on the address,
  so on a backup router BGP does not start and a commit that adds the peer is refused.
- `accept-mode true` on the group, unless this router owns the address. Without it the
  drop rule for the virtual address also drops the packets of the BGP neighbor.
  `accept-mode` needs version 3.

[A peer whose local address is absent](../bgp-peering/index.md#a-peer-whose-local-address-is-absent)
has an example and the output.
<!-- source: internal/component/bgp/reactor/listen_wait.go -- listenerWaitForInInstance -->
<!-- source: internal/plugins/vrrp/acceptfilter.go -- acceptFilterTables -->

**Moving a virtual address between groups does not restart a BGP session.** Ze
accepts a commit that moves a `virtual-address` from one group to another, because the
router can still have it. For an address of an interface, Ze stops the BGP sessions on
it before the move and starts them after. For a virtual address it does not, so
a session can lose its address during the commit and end by its hold timer. To avoid
that, run `request peer <name> teardown 4` after the commit, or delete the peer in one commit
and add it again in the next.
<!-- source: internal/component/bgp/plugin/operation.go -- decomposeBGPOperations -->

**Raw socket privileges.** Ze needs `CAP_NET_RAW` and `CAP_NET_ADMIN` to send
adverts (IP protocol 112) and to manage the macvlan.

**Multicast must reach the segment.** Adverts go to `224.0.0.18` (IPv4) or
`ff02::12` (IPv6) with TTL/hop-limit 255, and RFC 9568 requires receivers to
discard anything arriving with a lower TTL. A device that rewrites the TTL or
filters link-local multicast will break the election.

## Diagnostics

For the configuration, `ze doctor` runs the same verifier a commit runs, so the two can
never disagree. It also asks the running daemon about checksum modes, filters, and groups that
wait.

| Code | Meaning |
|------|---------|
| `doctor-vrrp-config-invalid` | A cross-leaf rule was broken (for example `accept-mode` with `version 2`, or `track` on the address-owner group). |
| `doctor-vrrp-group-waiting` | Ze accepted a group and it does not run as the configuration says. The message has the last answer: no network card, a missing device, VPP, or a commit that is open. It also names a running group whose network card is gone, and a group that the configuration no longer has and that Ze could not remove. Ze starts a group without a card when the card is there, and tries again by itself in the other cases |
| `doctor-vrrp-checksum-mismatch` | An IPv4 VRRPv3 group discarded advertisements whose checksum verified under the opposite mode (`rfc5798-compatible` vs `rfc9568`), such as a keepalived or VyOS peer sending the RFC 5798 pseudo-header checksum while Ze defaults to RFC 9568. |
| `doctor-vrrp-filter-waiting` | The firewall did not add or remove a [dataplane filter](#operating) of a group. The message gives the effect and the firewall's answer. A table named in that answer can belong to another feature. |
| `doctor-vrrp-raw-socket` | The raw socket VRRP needs cannot be opened, usually missing `CAP_NET_RAW`. On a host that is not Linux the transport cannot run at all, and the message names the host's OS. |
| `doctor-vpp-vrrp-plugin` | VRRP groups exist under `interface backend vpp` while VPP's `vrrp_plugin.so` binary APIs are unavailable on the live VPP API socket (or `vrrp_plugin.so` failed to load). |

A build without `ze_vpp`, or a `veth`/VRRPv2/default-IPv4-checksum VRRP config under `interface backend vpp`, is rejected at validation and reported by `ze doctor`. Run `ze show diagnostic <code>` for the remediation.

<!-- source: internal/plugins/vrrp/yang/ze-vrrp-conf.yang -- config surface -->
<!-- source: internal/plugins/vrrp/groups.go -- cross-leaf verifier and its messages -->
<!-- source: internal/plugins/vrrp/cmd_show.go -- show/clear commands -->
<!-- source: internal/plugins/vrrp/doctor.go -- diagnostic codes -->
<!-- source: internal/plugins/vrrp/telemetry.go -- metrics and state-change event -->
<!-- source: internal/plugins/vrrp/engine.go -- state-change log line -->
<!-- source: internal/component/iface/macvlan.go -- per-group macvlan virtual MAC (private mode) -->
<!-- source: internal/plugins/vrrp/dataplane_linux.go -- ARP-ownership sysctls that make the virtual MAC answer for the VIP -->

<!-- test: test/vrrp/vrrp-config.ci -- every valid shape shown above validates -->
<!-- test: test/vrrp/vrrp-config-invalid.ci -- every rejection rule described above -->
<!-- test: test/vrrp/vrrp-doctor.ci -- the diagnostic codes are explainable -->


## Related tasks

- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Advertise IPv6 prefixes](https://ze-software.net/release/master/guides/configuration-model/#ipv6-router-advertisements) — Set router advertisements on a LAN.
- [Track reachability](https://ze-software.net/release/master/guides/bfd/) — Choose BFD timers and check the session.


## Feature overview

- [VRRP](https://ze-software.net/release/master/features/#feature-vrrp) — Keep a default gateway available when a router or link fails.


## Implementation evidence

- [VRRP](https://ze-software.net/release/master/reference/feature-status/#feature-vrrp) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
