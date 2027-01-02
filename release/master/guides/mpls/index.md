# MPLS

Ze can act as a Linux MPLS label-switching router (LSR). BGP labeled-unicast
routes (RFC 8277) received from peers are programmed into the kernel MPLS FIB as
label-push entries, so Ze forwards labeled traffic without VPP.

A neighbor announces label 3, Implicit NULL, when it wants the packets for a
prefix with no label, which is usual for its own prefixes. Ze then installs a
plain route to that neighbor, and `show rib` still lists label 3 as received.

Labeled-unicast routes do not forward correctly yet in three cases:

- **Equal-cost paths with different labels:** when `maximum-paths` is above 1,
  every path gets the label of the best path.
- **A next hop several routers away:** Ze sends the packet with the BGP label
  alone, without the label of a tunnel to that next hop. Use a directly
  connected next hop.
- **Ze as the next hop:** this is the default towards an external peer. Ze
  announces the label that it received and does not install it, so labeled
  traffic that the peer sends to Ze is lost.

## Enabling MPLS

MPLS label processing is per-interface. Enable it on each interface that should
accept labeled packets:

```ze
interface {
    ethernet core {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            mpls {
                enabled true
            }
        }
    }
}
```

This sets `net.mpls.conf.<device>.input=1`, where `<device>` is the Linux name of the card. The global label-table size is the
`net.mpls.platform_labels` sysctl. It defaults to 0, which disables MPLS
entirely, so ze writes the full 20-bit space (1048575) once, immediately before
it programs its first label. An operator value set in the `sysctl {}` block is
never overwritten: only a table reading exactly 0 is repaired.

The Linux kernel must supply MPLS forwarding, either through the `mpls_router`
and `mpls_iptunnel` modules or built in with `CONFIG_MPLS_ROUTING` and
`CONFIG_MPLS_IPTUNNEL`. ze's own appliance kernel builds both in, so it loads no
module. MPLS is an enrolled kernel capability: ze probes for the AF_MPLS table
rather than for the module list, because a built-in kernel lists no module.

When the configuration asks the kernel FIB to forward MPLS and
`/proc/sys/net/mpls/platform_labels` does not exist, `ze doctor` reports
`doctor-mpls-unavailable` at error severity, `ze` refuses to start, and
`ze config validate` fails. There is no operator override. A daemon that
advertises label forwarding it cannot perform blackholes the traffic it
attracted.

A probe ze could not read is a different answer. It reports
`doctor-mpls-unknown` at warning severity and ze starts, because refusing on a
question ze could not ask would stop a router whose kernel is fine.

RSVP-TE transit routes can carry the LSP's path MTU only on a kernel with
`CONFIG_MPLS_IP_MTU`, which ze's appliance kernel adds. On a stock kernel ze
still installs every transit swap and pop, without the MTU, so the LSP comes up
and forwards, but an oversized labeled packet is dropped rather than fragmented
or answered with ICMP (Linux limitation `LL-MPLS-FORWARD-NO-PMTU`,
`docs/architecture/linux-limitations.md`). The daemon logs this once, and `ze doctor` reports
`doctor-mpls-transit-mtu-unenforced` at warning severity; neither refuses a
start. Details: `docs/architecture/mpls/mpls-kernel.md`, "On a kernel without
the patch".

Strict reverse path filtering on `lo` stops this router from being the last router
of a label path. Ze removes the label, Linux receives the IPv4 packet again
through `lo`, and the filter drops it. Linux uses the higher of
`net.ipv4.conf.all.rp_filter` and `net.ipv4.conf.lo.rp_filter`, so a 1 on `all`
is enough. The firewall option `source-validation strict` writes that 1.
`ze doctor` reports this as the warning `doctor-mpls-egress-pop-filtered`, or
`doctor-mpls-egress-pop-filter-unknown` when it cannot tell. The fix makes `lo`
alone loose, and the other interfaces keep their filtering:

```
sysctl -w net.ipv4.conf.lo.rp_filter=2
```

To keep the value after a reboot, put it in the Ze configuration:

```ze
sysctl {
    setting net.ipv4.conf.lo.rp_filter {
        value 2
    }
}
```

A router that only adds or swaps labels loses nothing and can ignore the warning.
<!-- source: internal/plugins/fib/kernel/doctor_egresspop_linux.go -- checkEgressPopFilter -->
<!-- source: internal/component/firewall/config.go -- sourceValidationKey -->

A VPP or P4 FIB backend is never judged on the kernel's AF_MPLS table. The
requirement belongs to fib-kernel, the plugin that programs kernel labels.
LDP and RSVP-TE load it under `interface { backend kernel; }`, the default, with
no `fib { }` block, and a `fib { kernel { } }` block loads it too. In both cases
Ze refuses to start when the kernel has no MPLS. A labeled BGP family does not
load it: with no `fib { }` block and no plugin that needs one, Ze installs no
labeled route in the kernel and does not check it for MPLS.
<!-- source: internal/component/kernelcap/predicate.go -- MPLSInUse, kernelFIBLoads -->

On `interface { backend vpp; }`, fib-vpp programs the same LDP and RSVP-TE
swap and pop entries into VPP's MPLS table 0, and `mpls { enabled true; }`
enables MPLS input on the VPP interface instead of only writing the sysctl.
`show mpls fib` in `vppctl` lists each label twice, as `eos` and `neos`. VPP
has no per-route MTU, so labeled frames are bounded by the interface MTU, and
an RSVP-TE facility-backup push into a private table is refused. The details
are in [VPP](../vpp/index.md), row vpp-3.
<!-- source: internal/plugins/fib/vpp/mplsentry.go -- handleMPLSEntry -->
<!-- source: internal/plugins/iface/vpp/mplsinput.go -- ReplaceMPLSInput -->

## Inspecting the forwarding table

```
ze show mpls forwarding                          # all installed MPLS entries
ze cli -c "show mpls forwarding | first 500"     # cap the response size
```

Each row reports the incoming label (`in-label`) or destination prefix (`fec`),
the `operation` (`push`, `swap`, or `pop`), any outgoing `out-labels`, the
`next-hop`, and the egress `device`. A `push` row also names the route table of
the prefix in `table-id` (under `kernel`: `254` for the main table, `1000` to
`1999` for a network instance; under `vpp`: the VPP IP table, `0` by default
for the main table and `1000` to `1999` for a network instance). A VRF egress
`pop` row (`1000` to `1999`) also reports its target VRF `table-id` on both
`kernel` and `vpp`, while default-table `swap` and `pop` rows omit `table-id`.
`show mpls forwarding` reads from the selected data plane's registered reader:
the kernel AF_MPLS table and labeled IP routes under `kernel`, or VPP MPLS
table 0 and VPP's labeled IP routes under `vpp`.
<!-- source: internal/component/mpls/show_forwarding.go -- handleShowMPLSForwarding, selectedForwardingReader -->
<!-- source: internal/core/mplsfib/forwarding.go -- RegisterForwardingReader, ForwardingReaderFor -->
<!-- source: internal/plugins/fib/vpp/mplsforwarding.go -- readMPLSForwarding -->

## Checking the kernel against Ze

Another program can change or remove a label entry in the kernel. To compare the
entries Ze installed with the ones the kernel holds:

```
ze show system drift | limit subsystem fib-kernel
```

The answer covers the IP routes and the swap and pop entries. A label finding has a
subject such as `mpls label 1001` and one of three kinds:

- `missing`: the kernel lost an entry that Ze installed
- `extra`: the kernel has an entry of Ze that Ze does not want
- `mismatch`: the outgoing labels, the next hop, the interface or the route table of
  a pop differ. `detail` says which.

A push is an IP route, so its subject is the prefix. The check compares the next hop
and the labels of each path, and shows both sides, such as `192.0.2.1 push 16001`
against `192.0.2.1 push 16009`, or `192.0.2.1` alone when the labels are gone.

Entries that an earlier run of Ze left are not in this answer: `ze show errors` lists
the ones that Ze cannot remove, under `doctor-fib-sweep-incomplete`.

A commit that removes a network instance can wait for a check that runs: Ze cannot take
out a route with several next hops while the check lists the next hops of the kernel.
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- retireTables -->
<!-- source: internal/plugins/fib/kernel/nexthop_object_linux.go -- dumpAndSync, releaseGroup -->

On a kernel without MPLS, the check covers the IP routes. If Ze has label entries
there, the status is `unavailable` and `error` gives the reason.
<!-- source: internal/plugins/fib/kernel/drift.go -- checkDriftWhile, compareRoute -->
<!-- source: internal/plugins/fib/kernel/routepaths.go -- wantedForwarding, pathForwarding -->
<!-- source: internal/plugins/fib/kernel/mplsdrift.go -- checkLabelDrift, mplsDifferences -->

## Metrics

- `ze_fibkernel_mpls_routes_installed` -- current MPLS labeled-route count.
- `ze_fibkernel_mpls_installs_total` -- MPLS routes successfully programmed.

## Label distribution

Two label-distribution protocols are available (both experimental):

- **LDP** (RFC 5036) for IGP-shortest-path label distribution.
- **RSVP-TE** (RFC 3209) for traffic-engineered explicit-path LSPs with bandwidth
  reservation -- see [RSVP-TE](../rsvp-te/index.md).

### LDP configuration

```ze
ldp {
    lsr-id 10.0.0.1
    transport-address 10.0.0.1
    interfaces core
    interfaces branch
}
```

- `lsr-id` -- this router's LSR identifier (IPv4 address format).
- `transport-address` -- address advertised for the LDP TCP session.
- `interfaces` -- a list entry per interface on which LDP Hello discovery runs
  (repeat the leaf for each interface, which you declare under `interface`).
- `hello-interval` / `hello-hold-time` / `keepalive-time` -- optional soft-state
  timers (defaults 5s / 15s / 60s).
- `hop-count-max` -- the largest Hop Count TLV value a Label Mapping can carry
  (default 254). A mapping above it is answered with a Loop Detected
  Notification and not used (RFC 5036 section 3.4.4.1).

LDP runs in the default instance only. Ze refuses an entry of `interfaces` that a named
[network instance](../network-instances/index.md) lists, and a `transport-address` that only such an
interface has.
<!-- source: internal/plugins/ldp/register_interface_use.go -- init -->

`keepalive-time` is the KeepAlive Time ze proposes in the Initialization message
of each new session (RFC 5036 section 3.5.3). The two LSRs keep the lower of the
two proposals. Ze then sends a KeepAlive every third of the negotiated value, and
when no PDU arrives inside the negotiated value itself (RFC 5036 section 3.5.3)
it sends the peer a Notification carrying KeepAlive Timer Expired, then closes
the session. The
proposal is exchanged one time, when the session starts, so a change to this leaf
applies to the sessions that open after it and leaves an established session on
the value it negotiated.

RFC 5036 section 3.5.3 makes the KeepAlive Time a non-zero integer, so ze refuses
a peer that proposes 0. It answers the Session Rejected/Bad KeepAlive Time
Notification of section 3.9, logs `ldp: initialization rejected, peer proposed a
KeepAlive Time of 0`, and closes the connection. A peer proposing a protocol
version other than 1 is refused the same way, with the Bad Protocol Version
Notification.

During initialization, `OPENSENT` accepts only an Initialization message and
`OPENREC` accepts only a KeepAlive. Any other message, including a Notification,
triggers a Shutdown Notification and ends the transport session before its body
is applied. The Initialization PDU's LSR ID and label-space ID must also match
the Hello adjacency that opened the session; a mismatch receives Session
Rejected/No Hello.

A label in a Label Mapping or a Label Withdraw is a 20-bit number, 0 to 1048575.
When a peer sends any other label, ze sends it a Malformed TLV Value
Notification, uses nothing from that message, and ends the session, which
removes the labels of that peer. The labels of the other peers stay in use.
When a Label Mapping has no label or no prefix, ze sends a Missing Message
Parameters Notification, ignores that message, and keeps the session. The first
such message of a session is in `ze show errors` under `doctor-ldp-message-ignored`.

<!-- source: internal/plugins/ldp/session.go -- NewSession, SendInit -->
<!-- source: internal/plugins/ldp/session.go -- processMessages, rejectInit, refuseMalformedTLV -->
<!-- source: internal/plugins/ldp/register.go -- sessionConfigForAdj -->

With the LDP log at info (`system { log { subsystem { ldp info; } } }`), ze logs
`ldp: session operational` with the peer address when a session reaches
OPERATIONAL, so the log shows when each session came up.

A session that ends without Ze stopping it (the neighbor closed the connection
or sent a fatal Notification, its KeepAlives stopped arriving, or it sent a
message Ze could not accept) is logged at WARN, which the default log level shows, as
`LDP session with <peer> ended`, with the cause, why it matters and the fix
(`ze show ldp neighbor`), under the code `doctor-ldp-session-ended`. The same
end is raised as an error event, so `ze show errors` and `ze doctor` list it.
A fatal Notification from the neighbor is also logged at info, as
`ldp: fatal notification received, closing the session` with its status and
the message type it refers to; the WARN's cause carries both. A session Ze
stopped itself (an expired adjacency, a reload, a KeepAlive it could not send,
the engine stopping) is logged at info as `ldp: session closed`, with the peer
and the reason.

When a session starts and Ze cannot list the addresses of this router, it logs a
WARN and raises an error event under `doctor-ldp-addresses-unread`: the labels of
that session can get a next hop that does not resolve. The next session reads the
list again. The fix is `ze show interface`.

<!-- source: internal/plugins/ldp/session.go -- processMessages -->
<!-- source: internal/plugins/ldp/problems.go -- reportSessionEnd, reportAddressesUnread -->
<!-- source: internal/plugins/ldp/register.go -- runSession -->

Inspect LDP state with `show ldp neighbor` (session state, transport address)
and `show ldp binding` (FEC-to-label bindings). A label binding learned from a
neighbor programs an ingress push entry toward that neighbor, in the kernel MPLS
FIB under `interface { backend kernel; }` and in VPP under `backend vpp`.
`show mpls forwarding` reads the data plane the backend selects: under
`backend vpp` it lists the labels in VPP MPLS table 0 and VPP's labeled IP
routes, in the same row format as the kernel table. When VPP does not answer,
the command fails and names `ze doctor`. It does not answer an empty table.

<!-- source: internal/plugins/fib/vpp/mplsforwarding.go -- readMPLSForwarding -->
<!-- source: internal/core/mplsfib/label.go -- label validation -->
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- buildMPLSEncap (push) -->
<!-- source: internal/component/iface/config_sysctl.go -- net.mpls.conf.<iface>.input -->
<!-- source: internal/component/mpls/show_forwarding.go -- show mpls forwarding -->


## Related tasks

- [Signal an explicit path](https://ze-software.net/release/master/guides/rsvp-te/) — Set up an RSVP-TE tunnel.
- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.
- [Inspect the system RIB](https://ze-software.net/release/master/guides/cli/#system-rib-commands) — Check which path Ze selected.


## Feature overview

- [MPLS / LDP / RSVP-TE](https://ze-software.net/release/master/features/#feature-mpls) — Forward labelled traffic and signal paths through an MPLS network.


## Implementation evidence

- [MPLS / LDP / RSVP-TE](https://ze-software.net/release/master/reference/feature-status/#feature-mpls-ldp-rsvp-te) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
