# Interface Management

ze creates, deletes and configures its own interfaces through netlink. The
config model is YANG, the operator surface is `ze interface`, and the monitor
sees every management change with no extra wiring.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- interface-physical, interface-unit -->
<!-- source: internal/component/iface/cli/main.go -- CLI dispatch -->
<!-- source: internal/plugins/iface/netlink/manage_linux.go -- link create, delete, address management -->

## Two layers, not one flat list

The schema separates physical properties from logical ones, which mirrors the
JunOS IFD and IFL model:

| Layer | Holds |
|-------|-------|
| interface | MTU, description, disable |
| unit | addresses, VLAN, VRF, sysctl |

Interface kinds are grouped type-first (ethernet, dummy, veth, bridge,
loopback), aligned with VyOS. Each kind is its own YANG list, so a kind can
carry its own constraint. A veth requires a peer name, and a flat interface
list cannot state that.

A VLAN unit creates a real OS subinterface named `<parent>.<vlan-id>`. A
non-VLAN unit above 0 is logical grouping only: its addresses go on the parent.

Validation happens at the YANG layer, so an invalid MTU, an out-of-range VLAN
ID or an unknown interface kind is rejected before any netlink call.

The resolved schema includes only kinds available on the running OS. For
example, `xfrm` and `pppoe-client` are declared by the interface module with
`ze:os "linux"`, so they are absent on macOS. The MTU regression test walks
every interface list in that resolved schema, requires an MTU leaf without a
default on each, and fails if it finds no lists. A newly registered kind is
therefore covered without adding its name to a test inventory. The test also
checks that `parseIfaceEntry` leaves an omitted MTU at zero.

## Name validation is a security control, not a length check

An interface name reaches a `/proc/sys/net/ipv4/conf/<name>/` path, so a name
is restricted to alphanumeric characters, hyphen and dot. Length alone
(IFNAMSIZ is 15) does not stop path traversal.

<!-- source: internal/component/iface/config_sysctl.go -- name validation and sysctl writes -->

The VLAN composite name can exceed IFNAMSIZ when the parent name is long.
Validation checks the combined name, not the parent alone.

## Sysctl writes go through an overridable root

The sysctl root is a variable, not the literal `/proc/sys`. A unit test
redirects writes to a temporary directory, so it needs neither root nor
`/proc`.

`accept_ra` must be `2`, not `1`, when `forwarding` is true. With `1` the
kernel ignores Router Advertisements on a forwarding interface. Neither setting
states this on its own.

## Partial creation is cleaned up

If `LinkSetUp` fails after `LinkAdd` succeeded, the created interface is
deleted. Without that, a failed apply leaves a down interface behind and they
accumulate.

## Address origin comes from the kernel

ze does not run a Router Advertisement client. `addrOrigin()` maps the
`IFA_F_*` flags the kernel reports to `AddrInfo.Origin`, which is one of
static, slaac, temporary or dynamic. ze classifies what the kernel
autoconfigured and rides the existing coalesced netlink monitor. `AddrInfo`
also carries the valid and preferred lifetimes, and both reach `show interface`
JSON and the address event stream with no new surface.

<!-- source: internal/plugins/iface/netlink/slaac_linux.go -- addrOrigin -->
<!-- source: internal/component/iface/iface.go -- AddrInfo -->

`InterfaceInfo.DADReported` says whether a flagless IPv6 address completed
DAD: it is true from the kernel backend, and false from a backend that reads
addresses but no DAD outcome (VPP) and wherever `AddressesRead` is false. A
reader MUST NOT take a flagless address as unique where it is false. A nil
`Stats` means the counters were not read, never zero counters.
<!-- source: internal/component/iface/iface.go -- InterfaceInfo -->

A manually added IPv6 address with a finite valid and preferred lifetime has
`IFA_F_PERMANENT` clear, so it is flag-equivalent to a SLAAC address. An
integration test classifies `origin=slaac` against the real kernel with no
radvd and no RA daemon.

## RA options the kernel hands up

The netlink monitor also joins `RTNLGRP_ND_USEROPT`. For every Router
Advertisement the kernel accepts (its `accept_ra` lets it process the RA,
`ndisc_router_discovery` in `net/ipv6/ndisc.c`), the kernel sends each option
it does not consume itself (RDNSS, DNSSL, Prefix Information, PREF64) as one
`RTM_NEWNDUSEROPT` message. The monitor emits each as an
`(interface, nd-user-option)` event carrying the device name, the RA's source
address and the option bytes as received. It reads that socket on a goroutine
of its own, apart from the link, address and neighbor loop, so the subscriber
may do its one registry write on it.

The interface component consumes the RDNSS options: a unit with `accept-ra`
set above 0, and an enabled pppoe-client whose `ipv6 accept-ra` is above 0
(matched by its session device, which the dialer names after the client),
gets an `ra` resolver record (`docs/features/dns-resolver.md`,
"Where the router's servers come from"). The other option types have no
consumer yet.
<!-- source: internal/plugins/iface/netlink/nduseropt_linux.go -- decodeNDUserOpt, readNDUserOpts, handleNDUserOpt -->
<!-- source: internal/component/iface/ra_rdnss.go -- raRDNSS.handle, raRDNSS.setTargets, raRDNSS.targetFor -->

## Carrier events are queued per interface, never dropped

The event bus dispatches a subscriber synchronously on the emitter's goroutine,
and for a link event that goroutine is the netlink monitor's own read loop. A
subscriber that does netlink API work there stops the loop, and the kernel-side
subscription queue overflows behind it. So the `up`, `down`, `router-discovered`
and `router-lost` subscribers do no work at all: each pushes onto a queue, and
one worker goroutine does every route call.

The queue holds ONE pending entry per subject: an interface for a carrier
transition, an (interface, router) pair for a router transition. A second push
for a subject that is still pending replaces the first. Nothing the consumers
read is lost by that, because they act on the state a subject ended in, and the
memory it costs is bounded by the number of subjects with an unconsumed event.

The replaced design was a 16-deep channel with a `default:` branch that dropped
the event when the buffer was full. A config commit was exactly when it filled,
because the commit holds the lock the worker takes across DHCP client stop and
start. The route handlers are idempotent by their recorded metric state, which
is what makes them safe against a duplicate event and helpless against a missing
one: a dropped `up` after an applied `down` left the default route at
`route-priority + 1024` with the link up, and nothing read live carrier state
afterwards to repair it.

Two things read live carrier state now. The worker applies the queued final
state, and a resync compares the recorded metric state against the interface
list the rate tracker already dumps every second, moving a route only where the
two definitely contradict each other. A recorded state of "unknown" is not a
contradiction: a DHCP lease sets it on every renewal, and repairing it would
re-install the route the client has just installed.

## Restoring configured IPv6 addresses

Linux can remove IPv6 addresses when a device is taken administratively down.
Once the device is back up, Ze uses the rate tracker's existing interface scan
to find missing static IPv6 addresses on enabled units. The worker rechecks
the device before adding the missing addresses and waits for any interface
configuration transaction to finish. DHCPv6 and SLAAC still manage their own
addresses. An administrative bounce needs no configuration reload.

<!-- source: internal/component/iface/static_ipv6.go -- restoreStaticIPv6, restoreIPv6Prefixes -->

## The resolver fan-out discards the oldest, never the newest

A second subscriber reads the same three events: the logical-name resolver. It
invalidates its cached binding for every logical name the device backs, then
fans a `LinkEvent` out to that name's subscribers. Those are the IS-IS, OSPF,
OSPFv3, LDP and VRRP transports, and the router-advertisement sender.

It does no I/O either, for the same reason. Until 2026-08-22 it asked the
backend for the device's hardware MAC on every `up` and `appeared` event, so a
freshly appeared device could reach a mac/match binding it had never been bound
to. That was a plugin round-trip on the read loop wherever the backend is not
the kernel. It now reaches those bindings without the MAC: an appearing device
wakes every mac/match name that does not currently know its device, and each
woken consumer re-resolves and gets the same answer. The set is empty in the
steady state, because a successful resolve caches its binding.

Its per-subscriber sends stay non-blocking, so a subscriber that falls behind
loses an event rather than stalling the read loop. WHICH event it loses is the
guarantee. `sendLatest` discards the OLDEST event buffered for that subscriber
and delivers the new one, so the state an interface ENDED in always arrives.
The subscriber is then late by the middle of a burst, and never left believing
the wrong final state. Each discard is counted in
`ze_iface_resolver_events_dropped_total`, labelled with the logical name.

The direction is load-bearing, and a per-consumer audit is what it replaces.
Three consumers re-attempt on a timer (30 seconds for the IS-IS, OSPF and
OSPFv3 rescans, 5 seconds for the LDP discovery retry) and VRRP recomputes
readiness on every wake-up, so for those four a lost event costs latency. The
router-advertisement sender does not: `Sender.onLinkEvent` records a down in
`state.linkDown`, and its timer branch returns without rearming while that flag
is set, so the next `up` is the only thing that can restart advertisements.
Discarding the newest stopped advertisements on that interface for the life of
the process. Note also what the audit missed: it counted five subscribers when
the tree held six. One guarantee at the producer is what the next subscriber
inherits without anyone re-deriving it.

The two rescans are also narrower than "recompute from a full listing".
`RescanInterfaces` re-opens an enabled circuit that is closed. It never closes
one, and it reads no carrier state, so it repairs a lost `up` and not a lost
`down`. A circuit left open on a down link is then closed by the protocol's own
adjacency timer, which is the same outcome as a link that dies with no
notification at all.

<!-- source: internal/component/iface/link_queue.go -- the queue, the worker and the carrier resync -->
<!-- source: internal/component/iface/register.go -- the subscribers that push and the handlers the worker calls -->
<!-- source: internal/component/iface/resolve.go -- onLinkEvent, sendLatest, logicalsForLocked and the discard counter -->
<!-- source: internal/plugins/iface/ra/sender_linux.go -- Sender.onLinkEvent, state.linkDown and the timer branch that does not rearm -->
<!-- source: internal/plugins/isis/transport/transport.go -- rescanInterval, RescanInterfaces -->
<!-- source: internal/plugins/ldp/register.go -- ldpInterfaceRetry, waitForInterface -->
<!-- source: internal/component/plugin/server/engine_event.go -- EmitEngineEvent dispatches subscribers on the caller's goroutine -->
