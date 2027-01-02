# OSPF

Ze includes an experimental native OSPF engine under the `ospf` config root. The same engine drives OSPFv2 for IPv4 and OSPFv3 for the `address-family ipv6` subsection: interface and neighbor state, LSDB flooding, SPF, ABR/NSSA policy, redistribution, and route installation are shared; the wire codec, raw transport, and prefix strategy are address-family specific.
<!-- source: internal/plugins/ospf/register.go -- registerOSPF -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- ospf config root -->
<!-- source: internal/plugins/ospf/codec_v6.go -- v6Codec -->
<!-- source: internal/plugins/ospf/afstrategy_v6.go -- v6Strategy -->
<!-- source: internal/plugins/ospf/v3/transport/transport.go -- Transport -->

On Linux with the kernel data plane, OSPF runs in the default instance (`ospf { ... }`) and in named [network instances](../network-instances/index.md) (`network { instance <name> { ospf { ... } } }`), served by one VRF-aware `ospf` process. See [OSPF in a network instance](#ospf-in-a-network-instance) below. Top-level `ospf` still refuses an interface that a named network instance lists, and a `router-address` that only such an interface has.
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime, vrfOSPF -->
<!-- source: internal/plugins/ospf/register_interface_use.go -- init -->
<!-- source: internal/plugins/ospf/register_router_address.go -- init -->

## Check a lab adjacency

Use two routers on a dedicated link. Give them distinct router IDs, put both
ends in the same area and choose the same [point-to-point network type](#interface-network-types).
For IPv4, check `show ospf interface` on both ends, then run
[`show ospf neighbor`](#operational-commands) at the Ze prompt. Expect the
other router's ID in Full state on that link.

If there is no neighbor, check the [link state](../production-diagnostics/index.md#10-interface-down-link-flap),
area and hello timers on both ends. To finish, remove the lab interface from
OSPF on both routers or [restore their previous configurations](../config-editor/index.md#rollback).
Check that the lab neighbor disappears.

## How OSPF selects routes

SPF builds one graph per area from Router-LSAs and Network-LSAs, enforces the RFC 2328 two-way check, derives next-hops from Router-LSA link data, merges equal-cost next-hops, and inserts one `locrib.Path` per next-hop, which the Loc-RIB ranks at the OSPF distance `rib { distance { ospf } }` declares (default 110). The kernel FIB path is Loc-RIB -> sysrib -> fibkernel, not redistribution events.
<!-- source: internal/plugins/ospf/spf/graph.go -- BuildGraph -->
<!-- source: internal/plugins/ospf/spf/spf.go -- Compute -->
<!-- source: internal/plugins/ospf/spf/route.go -- BuildRoutes -->
<!-- source: internal/plugins/ospf/spf/install.go -- Installer Apply -->

ABR support treats a router as area-border only when it is active in the backbone and at least one other area. It originates Type 3 Summary-Network LSAs and Type 4 Summary-ASBR LSAs, applies configured area ranges with optional cost or `not-advertise`, withdraws stale self-originated summaries, accepts backbone summaries when calculating on an ABR, and computes inter-area costs as cost-to-advertising-ABR plus the summary metric.
<!-- source: internal/plugins/ospf/spf/interarea.go -- IsABR and ComputeInterArea -->
<!-- source: internal/plugins/ospf/spf/summary.go -- OriginateSummaries -->
<!-- source: internal/plugins/ospf/lsdb/origination.go -- OriginateSummary and FlushStaleSummaryLSAs -->

Neighbor changes queue self-LSA origination on the engine's maintenance worker.
Hello processing can therefore continue while that worker reads live interface
addresses and link speeds. Changes during an active pass queue another pass;
MinLSInterval still limits publication, and the maintenance timer retries it.
<!-- source: internal/plugins/ospf/instance.go -- nsmAdapter, originateSelfLSAsDeferred, startNeighborRetransmitLoop -->
<!-- source: internal/plugins/ospf/bfd_client.go -- neighborEventSinkValue -->

### Filtering what OSPF installs

`ospf filter import` judges each route SPF installs before the Loc-RIB selects
it; the LSDB is never filtered. Each installed path carries its OSPF path type
(`intra-area`, `inter-area`, `external-1`, `external-2`, and `nssa-1` or
`nssa-2` for a route from a Type-7 LSA) and, for an external route, its tag.
An OSPFv2 external route always carries the External Route Tag of its LSA. An
OSPFv3 one carries a tag only when its LSA sets the T bit (RFC 5340 Appendix
A.4.7). A rule in an import statement can match `route-type` or `tag` in
its `when` block and set the distance in its `set` block. See
[Route Policy at the Loc-RIB](../route-policy/index.md).
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- statement rule, when and set -->
<!-- source: internal/plugins/ospf/spf/install.go -- ribRouteType -->
<!-- source: internal/plugins/ospf/spf/external.go -- ExternalRecord -->

## Interface network types

Each interface selects an RFC 2328 / RFC 5340 network type with `network-type`, in
both families (the IPv6 `address-family ipv6` interface omits `loopback`):

- `broadcast` (default): elects a DR/BDR, sends Hellos and floods to the all-routers
  multicast group, and the DR originates the Network-LSA.
- `point-to-point`: no DR; one adjacency; a per-neighbor Router-LSA link.
- `nbma` (non-broadcast multi-access): a multi-access link with no all-routers
  multicast. Ze discovers peers only through a per-interface `nbma-neighbor` list
  (IPv4 keyed by `address`; IPv6 keyed by `router-id` with an optional `link-local`),
  unicasts Hellos to each configured neighbor at `hello-interval`, and polls silent
  neighbors at the slower `poll-interval` (default 120 s, the RFC 2328 App C.5 Attempt
  state). A DR/BDR is elected over the eligible (priority > 0) configured neighbors
  using the same election as broadcast, and the DR originates the Network-LSA (IPv4
  Type-2; IPv6 `0x2002` + the DR Network-Intra-Area-Prefix-LSA). A priority-0 neighbor
  is polled but never elected; when this router becomes DR/BDR it sends that neighbor a
  Start Hello (RFC 2328 sec 9.4 step 6). Flooding on an NBMA interface fans out unicast
  to each Flood-eligible neighbor.
- `point-to-multipoint`: treats a multi-access link as a collection of point-to-point
  links. No DR, no Network-LSA; a full adjacency with every reachable neighbor, one
  point-to-point Router-LSA link per Full neighbor, plus a host route for the
  interface's own address so other routers can reach it. IPv4 emits the host route as a
  /32 Router-LSA stub link (mask 255.255.255.255, cost 0); IPv6 emits it as a /128
  prefix with the LA-bit in the Intra-Area-Prefix-LSA (OSPFv3 Router-LSAs are
  address-free). The next-hop resolves to the neighbor's advertised interface address
  (IPv4, RFC 2328 sec 16.1) or link-local (IPv6, RFC 5340 sec 3.8.1). Hellos go to the
  all-routers group (the broadcast variant) or, when an `nbma-neighbor` list is
  configured, unicast to that list (the non-broadcast variant).

OSPFv2 stub advertisements include secondary IPv4 prefixes.
The interface's first IPv4 address still binds the adjacency and DR identity.
Each topology pass takes the primary address, its mask and secondary prefixes
from one inventory read. A passive broadcast
interface advertises subnets at the interface cost. With `network-type loopback`,
each usable address is advertised as a /32 host route at metric zero, regardless
of its kernel prefix length. Host127 addresses, such as Linux's default
127.0.0.1, are excluded from stub advertisements.
<!-- source: internal/plugins/ospf/interface_addr.go -- readInterfaceIPv4Inventory -->
<!-- source: internal/plugins/ospf/lsdb/origination.go -- routerLinks, appendIPv4Stub -->

If a running interface's address inventory cannot be read, OSPF keeps that
area's last complete Router and Network LSAs and retries. Other areas can
still publish. The runtime doctor check and active warning identify the
interface and provide its existing detail command for diagnosis.
<!-- source: internal/plugins/ospf/interface_addr_error.go -- interfaceAddressInventoryError, interfaceAddressDoctorFindings -->
<!-- source: internal/plugins/ospf/lsdb/origination.go -- OriginateFromTopology -->

Configured NBMA neighbor and poll state appears in `show ospf interface`. The
`ze_ospf_nbma_neighbors{interface,af,state}`, `ze_ospf_nbma_polls_total{interface,af}`,
and `ze_ospf_ptmp_host_routes{interface,af}` metrics track NBMA/PtMP operation.
<!-- source: internal/plugins/ospf/iface/iface.go -- Start ISM branch, SendHello -->
<!-- source: internal/plugins/ospf/iface/nbma.go -- NBMA unicast/poll Hello + Start Hello -->
<!-- source: internal/plugins/ospf/lsdb/origination.go -- routerLinks PtMP host route -->
<!-- source: internal/plugins/ospf/origination_v6.go -- v6RouterLSABody, v6InterfacePrefixes /128 host route -->

## Unnumbered point-to-point interfaces

An interface can run OSPFv2 without a subnet of its own by borrowing the
address of another interface, usually the loopback (`ipv4 unnumbered`, see
`docs/features/interfaces.md`). Ze installs the borrowed address as a /32, and
OSPF treats a point-to-point interface whose IPv4 address is a /32 as
unnumbered (RFC 2328 Section 8.1):

| Behavior | Unnumbered | Numbered point-to-point |
|----------|------------|-------------------------|
| IP source of OSPF packets | the borrowed donor address | the interface address |
| Hello Network Mask | 0.0.0.0 (Section 9.5) | the interface mask |
| Router-LSA Type 1 Link Data | the interface's ifIndex (Section 12.4.1.1) | the interface address |
| Router-LSA stub link | none: the donor interface advertises the address | the interface subnet |
| SPF next hop | the Full neighbor's Hello source on that interface, or the one recorded while Ze helps it restart | the neighbor's Link Data address |
| Kernel route | `via <neighbor donor address> dev <interface> onlink` | `via <neighbor address> dev <interface>` |

The commit is refused when OSPF runs on an unnumbered unit with any network
type other than `point-to-point`, because a /32 gives a broadcast or NBMA
election no subnet to share.

The route through an unnumbered neighbor names the neighbor's donor address as
gateway, with the device and the kernel `onlink` flag, which is the form FRR
installs. RFC 2328 Section 16.1.1 requires no next-hop address on a
point-to-point link. A route with a device and no gateway works on
a true point-to-point device but, on Ethernet, needs proxy-ARP on the neighbor,
so Ze uses the on-link gateway. A fast-reroute alternate (LFA or TI-LFA) across
an unnumbered link carries its device and the same flag.

A donor that goes down, or loses the borrowed address, takes the link out of
OSPF: iface removes the /32, and OSPF closes the interface's socket when an
IPv4 address leaves it, then re-opens it only while the device still holds an
IPv4 address. The interface stays down (no Hellos, adjacencies torn down) until
the donor recovers and iface restores the /32. The same rule re-binds a
numbered interface that loses one of several IPv4 addresses, at the cost of one
adjacency flap. The address event names the OS device, so the interface name in
the OSPF config must be the OS device name for this to fire; the periodic
30-second rescan re-opens an interface whose address came back either way.

The donor must run OSPF too, usually as a passive interface, because the
unnumbered link advertises no route to the borrowed address. `ze doctor` warns
with `doctor-ospf-unnumbered-donor-absent` when it does not, and prints the two
`set ospf interfaces interface <donor> ...` commands that add it.

Reverse-path filtering decides whether the first Hellos arrive. A neighbor's
Hellos come from its donor address, and until OSPF learns a route to that
address the kernel finds none. Linux, strict (`rp_filter` 1) or loose (2),
drops a packet whose source it has no route back to at all, so a router whose
only routes left with the subnet never hears its neighbor, and never learns
the route that would admit it. The kernel applies the larger of the `all`
value and the device's own
([LL-IPV4-CONF-ALL-WINS](https://github.com/ze-software/ze/blob/main/docs/architecture/linux-limitations.md#ll-ipv4-conf-all-wins)),
so keep `rp_filter` at 0 on both `all` and the
unnumbered device, or keep a route that covers the neighbor's donor (a default
route out of the link does). The FRR interop scenario
`ospf-p2p-unnumbered-frr` keeps such a default route on the FRR side.

A Linux guest test, `TestOSPFUnnumberedSourcesFromDonorAddress`, opens an
unnumbered device that holds only the borrowed /32 and shows the neighbor
receives OSPF packets whose IP source is the donor address, as RFC 2328
Section 8.1 asks; `TestOSPFRefusesDeviceWithoutRouterAddress` shows a router
with no IPv4 address at all opens no OSPF interface.

<!-- source: internal/plugins/ospf/interface_addr.go -- interfaceUnnumbered, helloNetworkMask -->
<!-- source: internal/plugins/ospf/lsdb/origination.go -- p2pLinkData, routerLinks -->
<!-- source: internal/plugins/ospf/unnumbered.go -- checkUnnumberedNetworkTypes, unnumberedDonorDiagnostics -->
<!-- source: internal/plugins/ospf/spf/spf.go -- v4NextHop.P2PNextHop, unnumberedNextHop -->
<!-- source: internal/plugins/ospf/spf/install.go -- insert -->
<!-- source: internal/component/sysrib/ecmp.go -- backupPaths -->
<!-- source: internal/plugins/ospf/transport/transport.go -- addrWorker -->
<!-- source: internal/plugins/ospf/transport/backend_linux.go -- interfaceIPv4, multicastDevice -->

## Interface cost

The cost an interface advertises in its Router-LSA link is the `cost` leaf when the interface sets one. An interface that sets none is priced by the auto-cost convention: `reference-bandwidth` divided by the speed of the link, both in Mbit/s. Under the default reference bandwidth of 100000 a 10 Gbit/s link costs 10, a 1 Gbit/s link costs 100 and a 100 Mbit/s link costs 1000, so a faster path wins with no per-interface configuration. Raise `reference-bandwidth` to spread the costs of a fast network further apart; lower it to compress them.

Declare each interface that an example on this page names under `interface`, with the
[card to bind](../configuration-model/index.md#binding-by-hardware-mac-macmatch).

```ze
ospf {
    router-id 10.0.0.1
    reference-bandwidth 400000
    areas { area 0.0.0.0 { area-type normal; } }
    interfaces {
        interface core {
            area 0.0.0.0
        }
        interface branch {
            area 0.0.0.0
            cost 5
        }
    }
}
```

The quotient is clamped to the range a Router-LSA link metric carries, 1 to 65535: RFC 2328 Appendix C.3 states that the interface output cost "must always be greater than 0", and the wire field is two octets wide. A link at or above the reference bandwidth therefore costs 1, and a link slow enough to exceed 65535 is capped there.

The speed comes from the kernel, and which devices answer is the kernel's decision: a loopback, a dummy and a tunnel report none, a bridge and any link with no carrier report a negative speed, and a veth reports 10000 because its driver declares 10 Gbit/s. An interface with no reported speed costs 1, which is what Ze advertised for every unconfigured interface before auto-cost existed. Set `cost` on it to price it deliberately. The speed is read again on each origination pass rather than cached, so a link that renegotiates re-prices itself on the next pass. The same cost is what `show ospf interface` reports, what an LDP-IGP sync hold-down raises to `65535`, and what the RFC 3630 TE metric falls back to when `te-metric` is unset.

Changing `reference-bandwidth`, or adding, changing, or removing an interface's `cost` leaf, preserves established adjacencies in every address family. Removing `cost` restores auto-cost from the current reference bandwidth and link speed. Ze re-prices each interface in place and requests self-LSA origination at the commit. If MinLSInterval prevents publication, the maintenance timer retries after the interval, including on passive-only and loopback-only routers. A new router ID or an area-type change that changes the E-bit or N-bit still restarts the affected interfaces. Other restart boundaries inside an interface block, including area, network type, timers, and authentication, remain unchanged.
<!-- source: internal/plugins/ospf/instance.go -- reconcile, startNeighborRetransmitLoop, openConfiguredInterface, interfaceParamsEqual, interfaceGlobalParamsChanged -->

`reference-bandwidth` is one router-wide number. Every OSPFv3 address family under `address-family` prices a link exactly as the IPv4 family does, and no address family carries a reference bandwidth of its own, so one physical link never advertises two costs.
<!-- source: internal/plugins/ospf/config.go -- parseOSPFConfig -->
<!-- source: internal/plugins/ospf/interface_cost.go -- interfaceCost, interfaceLinkSpeedMbps -->
<!-- source: internal/plugins/ospf/types/metric.go -- DefaultMetric -->
<!-- source: internal/plugins/ospf/instance.go -- interfaceRuntimeConfigLocked, lsdbTopology, interfaceParamsEqual, interfaceGlobalParamsChanged, repriceInterfaceLocked -->
<!-- source: internal/plugins/ospf/iface/iface.go -- Interface.SetCost -->

Three conditions report no speed for any interface, not only for one device. A VPP interface has no `/sys/class/net` entry, so the VPP backend answers 0 for every interface. A host that is not Linux runs the stub backend, which answers 0 for every interface. Ze itself answers 0 when no interface backend is loaded. Auto-cost prices nothing under these three conditions, and every interface with no `cost` leaf costs 1. Set `cost` on each interface you must price there.
<!-- source: internal/plugins/iface/vpp/query.go -- vppBackendImpl.LinkSpeedDuplex -->
<!-- source: internal/plugins/iface/netlink/backend_other.go -- stubBackend.LinkSpeedDuplex -->
<!-- source: internal/component/iface/dispatch.go -- LinkSpeedDuplex -->

## Multiple address families (RFC 5838)

The OSPFv3 (IPv6) family carries several address families over one link, each as a separate
OSPFv3 instance distinguished by its **Instance ID range** (RFC 5838 §2.1): IPv6-unicast
0-31, IPv6-multicast 32-63, IPv4-unicast 64-95, IPv4-multicast 96-127. Configure each under
`ospf { address-family { <af> { instance-id N; areas {...} interfaces {...} } } }`, where
`<af>` is `ipv6-unicast` (or the bare `ipv6`), `ipv6-multicast`, `ipv4-unicast`, or
`ipv4-multicast`. The Instance ID must fall inside the chosen AF's range or the config is
rejected. Each configured AF runs its own engine instance with a private LSDB, neighbor
table, SPF, and Loc-RIB install family (IPv6-unicast routes install into `family.IPv6Unicast`,
IPv4-unicast into `family.IPv4Unicast`, etc.).
<!-- source: internal/plugins/ospf/multiaf.go -- afFromInstanceID, install family -->
<!-- source: internal/plugins/ospf/register_multiaf.go -- v6EngineSet per-AF spawn -->

A router running more than one address family sets the **AF-bit** (RFC 5838 §2.4) in its
Hello and DD Options. A non-default AF requires the AF-bit to form an adjacency (§2.5); the
default IPv6-unicast AF ignores a missing AF-bit for backward interoperability (§2.6), so a
lone IPv6-unicast instance keeps the same on-wire bytes as before and peers with a legacy
FRR `ospf6d`. IPv4-over-OSPFv3 (Instance ID 64-95) carries a 0-32-bit IPv4 prefix in a single
32-bit word (§2.7) and takes its next hop from the IPv4 address in the leading 32 bits of the
neighbor's Link-LSA (§2.5). `show ospf ipv6` lists each running AF instance with its address
family and Instance ID.
<!-- source: internal/plugins/ospf/v3/types/options.go -- OptAF -->
<!-- source: internal/plugins/ospf/encoder_v6.go -- AF-bit emission -->

Every other `show ospf ipv6` view answers for each running address family: `neighbor`,
`neighbor detail`, `interface`, `interface detail`, `spf`, `spf detail`,
`graceful-restart`, `segment-routing` and the `database` views. Each row, or each database
record, carries the `address-family` and `instance-id` of the instance it came from. Each of
these views declares the two as its leading columns, so `| table` and `| text` show them
first and the row's other keys after them in name order; `| json` and `| yaml` sort every
key by name, as for any command. Add `address-family <af>` to read one instance only:

```
show ospf ipv6 neighbor
show ospf ipv6 neighbor | limit address-family ipv4-unicast
show rib ospf | limit family ipv4/unicast
```

The routes each address family computed are rows of `show rib ospf` (see
[Routes](#routes)): each row names the canonical family the address family installs
into (`ipv6/unicast`, `ipv6/multicast`, `ipv4/unicast`, `ipv4/multicast`), and its
`attributes` carry `version` 3 and the instance's `instance-id`, so a row of the
IPv4-unicast instance at Instance ID 64 reads `ipv4/unicast` with `instance-id` 64. The keyword
takes exactly the four names `ipv6-unicast`, `ipv6-multicast`, `ipv4-unicast` and
`ipv4-multicast`, on every view and on `debug ipv6 ospf inject lsa`: the bare `ipv6` the
config accepts is refused there, with the four names. An address
family that is not running is refused with the running ones and the command that lists
them, `show ospf ipv6 instance`. With no OSPFv3 address family configured, the list views
answer an empty list and the database views the empty `ipv6-unicast` record. The two
segment-routing views (`show ospf ipv6 segment-routing` and `show ospf ipv6 database
segment-routing`) are the exception: they answer one record, the IPv6 Segment Routing state
of the OSPFv2 Router ID, which belongs to no OSPFv3 instance and so carries neither
`address-family` nor `instance-id`.
<!-- source: internal/plugins/ospf/register_multiaf.go -- selectInstances, afTaggedRow -->
<!-- source: internal/plugins/ospf/debug_wiring.go -- v3Views, v6DatabaseDetail, v3SegmentRoutingView -->
<!-- source: internal/plugins/ospf/register.go -- commandDecls -->
<!-- source: internal/plugins/ospf/multiaf.go -- afFromCanonicalName -->
<!-- source: internal/plugins/ospf/inject_v3.go -- splitInjectAddressFamily -->

## AS-External routes and redistribution

A router becomes an AS Boundary Router (ASBR) when it originates external LSAs, either by redistributing routes from another protocol or through `default-information originate`. OSPFv2 uses Type 5 AS-External-LSAs; OSPFv3 uses AS-External-LSAs (`0x4005`) in normal areas and NSSA-LSAs (`0x2007`) in attached NSSA areas. An OSPFv2 router that originates an AS-scope Type 11 opaque LSA (for example Router Information or Traffic Engineering flooded AS-wide) is also an ASBR (RFC 5250 Section 5), because routers in other areas track that LSA's originator through its ASBR routing table entry and ignore the LSA without one. The ASBR sets the E-bit in its Router-LSA; the ABR and ASBR roles are independent. AS-scoped Type 5 / `0x4005` LSAs live in the AS-wide store, separate from per-area LSDBs.
<!-- source: internal/plugins/ospf/lsdb/origination.go -- OriginateExternal, PurgeExternal -->
<!-- source: internal/plugins/ospf/origination_v6_external.go -- v6InjectExternal, v6OriginateExternalLSA -->
<!-- source: internal/plugins/ospf/origination_v6_nssa.go -- v6OriginateNSSALSA -->

Write one `import` per source. For example,
`redistribute { destination ospf { import connected; import static; import bgp; } }`
injects each accepted route as an external LSA in the configured address family.
To export OSPF routes into BGP, use `redistribute { destination bgp { import ospf; } }`.
OSPF ignores imports from itself to prevent loops.
<!-- source: internal/component/config/redistribute/yang/ze-redistribute-conf.yang -- destination and import -->

The `ospf filter export` chain judges every redistributed route before Ze originates its LSA. A route the chain rejects is not originated, and one it originated before is withdrawn. A `statement` rule on the chain sets the metric (`set metric`, 0 to 16777215), the metric type (`set metric-type type-1` for E1, `type-2` for E2) and the External Route Tag (`set tag`) of the Type 5 (or Type 7) LSA. A route the export chain sets nothing for keeps what the redistribute import chain gave it: that chain's `set metric`, else metric 20, type-2, and its tag, which is the import chain's `set tag`, else its own, zero when it carries none. A metric above 16777215 originates as 16777215, LSInfinity (RFC 2328 Appendix B), the way FRR clamps it. RFC 2328 Appendix A.4.5 defines the tag field and states that OSPF itself does not read it.

```ze
policy {
    statement ospf-export-policy {
        rule connected-e1 {
            when {
                protocol [ connected ];
            }
            set {
                metric 30;
                metric-type type-1;
            }
            action next;
        }
        rule default-tag {
            when {
                tag [ 0 ];
            }
            set {
                tag 7;
            }
            action continue;
        }
    }
}
ospf {
    router-id 10.0.0.1;
    filter {
        export {
            filters [ ospf-export-policy ];
            final accept;
        }
    }
}
```

The `ospf redistribute <source>` list holds only `nssa-propagate`. The metric, metric type and tag of a redistributed route are set by a `statement` rule matching `protocol [ <source> ]` on the export chain. A tag meant only for a route that carries none goes in a subsequent rule matching `tag [ 0 ]` (using `action next;` on the earlier rule so both rules run).

A reload that changes the export chain judges the routes OSPF already holds again: a route the new chain rejects has its AS-external LSA flushed, a route it now accepts is originated, and a changed metric, metric type or tag re-originates the LSA with them. A reload that fails, in OSPF or in another plugin, restores the previous OSPF interfaces, costs, instances, address families and export chain. OSPF judges its retained routes against that restored chain again. A failure to restore the engines is reported to the daemon for recovery.
<!-- source: internal/plugins/ospf/redistribute/consumer.go -- Consumer InjectRoute, WithdrawRoute, Rejudge -->
<!-- source: internal/plugins/ospf/register.go -- runOSPFEngine -->
<!-- source: internal/plugins/ospf/config_transaction.go -- ospfTransactionConfig -->
<!-- source: internal/plugins/ospf/redistribute/export.go -- exportVerdict, applyExportSets -->
<!-- source: internal/plugins/ospf/export_chain.go -- parseExportChain -->
<!-- source: internal/plugins/ospf/redistribute/source.go -- Source OnSPFChange exports OSPF routes -->
<!-- source: internal/plugins/ospf/redist_wiring.go -- engine InjectExternal -->

The `redistribute` block is the whole configuration. It needs no `bus` endpoint
block and no per-peer `bus` wiring. `import bgp` names the daemon's own Loc-RIB,
and BGP peers feed it via the bus defaults. See
[Route Filters and Redistribution](../redistribution/index.md), "Route Redistribution".
<!-- source: internal/component/bgp/config/bus_requirements.go -- checkRedistributionRequirements -->

Received external LSAs are resolved by the external SPF stage, which runs after the intra-area and inter-area route tables are built. Each external is resolved against its ASBR (or a non-zero forwarding address, re-resolved through the route table; unreachable externals are skipped). Type 1 (E1) cost is the distance to the forwarding target plus the advertised metric; type 2 (E2) cost is the advertised metric only, tie-broken by the forwarding distance. A type 1 external always wins over a type 2 regardless of cost, and any external ranks below an intra-area or inter-area route for the same prefix. The winning path installs as one `locrib.Path`, ranked at the declared OSPF distance (default 110).
<!-- source: internal/plugins/ospf/spf/external.go -- ComputeExternal, ComputeExternalWith, betterExternal -->
<!-- source: internal/plugins/ospf/afstrategy_v6.go -- v6ExternalReader -->

`default-information originate` advertises a default route: `0.0.0.0/0` as an OSPFv2 Type 5 AS-External-LSA, and `::/0` as an OSPFv3 AS-External-LSA, whose LS Type is `0x4005` rather than `0x0005` (RFC 5340 Section 4.4.3.6). The two numbers are not interchangeable and the wrong one fails quietly: RFC 5340 Appendix A.4.2.1 reads `0x0005` as U=0 with S2S1=00, which is link-local scope, so a v2-numbered default floods to the directly attached routers and no further. With `always` it originates unconditionally; otherwise it originates only while a non-OSPF default route exists in the Loc-RIB (OSPF's own default does not satisfy the condition). The engine re-evaluates the condition at config-apply and live on Loc-RIB default-route changes, withdrawing the LSA when the condition lapses.
<!-- source: internal/plugins/ospf/default.go -- applyDefaultInformation, hasNonOSPFDefault, watchDefaultRoute -->

## Stub and NSSA areas

A stub area (`area-type stub`) carries no AS-External information: the E-bit is clear in every Hello and Router-LSA originated within it (a Hello whose E-bit does not match is dropped and no adjacency forms), Type 4 ASBR-Summary and Type 5 AS-External LSAs are neither accepted from nor flooded into the area, and each attached ABR injects a single Type 3 default (`0.0.0.0/0`; OSPFv3 injects the equivalent `::/0` as an Inter-Area-Prefix-LSA) at the configured `default-cost`. A totally-stubby area (`no-summary true`) additionally suppresses every inter-area Type 3 summary except that default, so a spoke holds only intra-area routes plus one default.
<!-- source: internal/plugins/ospf/spf/area_type.go -- applyAreaTypePolicy -->
<!-- source: internal/plugins/ospf/origination_v6_stub.go -- v6ApplyAreaTypePolicy -->
<!-- source: internal/plugins/ospf/lsdb/flooding.go -- shouldDropByArea, eligibleInterface -->
<!-- source: internal/plugins/ospf/iface/iface.go -- validateHelloLocked E/N-bit match -->

An NSSA (`area-type nssa`, RFC 3101) is stub-like but permits local external redistribution. The N-bit must match between neighbors. The E-bit stays clear. An NSSA ASBR originates Type 7 LSAs for redistributed routes.
<!-- source: internal/plugins/ospf/lsdb/nssa.go -- OriginateNSSA, PurgeNSSA -->
<!-- source: internal/plugins/ospf/origination_v6_nssa.go -- v6OriginateNSSALSA -->

Per-source redistribution controls the Type-7 P-bit with `nssa-propagate true`;
without it the P-bit is clear (RFC 3101 Appendix D). A router also originating
a Type-5 copy clears the Type-7 P-bit. A requested P-set advertisement requires
a usable forwarding address; losing that address withdraws it. Interface
down/up and maintenance reconciliation replay retained import intent with live
interface state, preserving the prefix identity, metric and tag. Withdrawn
imports are not replayed.
<!-- source: internal/plugins/ospf/config.go -- parseRedistribute -->
<!-- source: internal/plugins/ospf/redist_wiring.go -- externalPropagate, reconcileExternalImports -->

Every NSSA border router originates a default into each directly attached NSSA, in both address families and with no operator leaf to enable it (RFC 3101 §2.4). A regular NSSA gets a P-clear Type 7 default: an OSPFv2 Type 7 LSA, or the OSPFv3 NSSA-LSA (`0x2007`) that carries the P-bit in its prefix options rather than in the LSA header. A no-summary NSSA gets the default through the summary path instead, as an OSPFv2 Type 3 summary-LSA or the OSPFv3 `::/0` Inter-Area-Prefix-LSA, and gets no Type 7 default at all (RFC 3101 §2.7). In both address families the border router rejects received Type 7 defaults when the P-bit is clear or summary import is disabled; a router that is not an NSSA border router installs them.
<!-- source: internal/plugins/ospf/nssa.go -- applyNSSADefaults, wantsType7Default -->
<!-- source: internal/plugins/ospf/origination_v6_nssa.go -- v6OriginateNSSALSA, v6NSSADefaultLSID -->
<!-- source: internal/plugins/ospf/spf/area_type.go -- applyAreaTypePolicy -->
<!-- source: internal/plugins/ospf/origination_v6_stub.go -- v6ApplyAreaTypePolicy -->
<!-- source: internal/plugins/ospf/spf/external.go -- ComputeExternalWith -->

An internal NSSA router can originate a P-set default with `nssa { default-originate true }` when it has a usable forwarding address. The leaf is an internal-router setting: a border router originates its default anyway, so the leaf changes nothing there, and it is inert in a no-summary NSSA because RFC 3101 §1.3 makes an internal router's Type 7 default and the no-summary option mutually exclusive.
<!-- source: internal/plugins/ospf/nssa.go -- applyNSSADefaults, wantsType7Default -->
<!-- source: internal/plugins/ospf/lsdb/nssa.go -- OriginateNSSA -->

Among the ABRs attached to an NSSA, a `candidate` translates unless another ABR of the NSSA, reachable over the NSSA and as an ASBR over the backbone or a regular area, has a higher Router ID or is an `always` translator (RFC 3101 §3.1). The role is configurable per area (`nssa { translate-role candidate|always|never }`), with a `stability-interval` for handover. A `never` ABR does not translate, but its Router ID still counts: when it has the highest Router ID, no candidate translates, so set `always` on the router that must translate. The translator re-originates a P-set, nonzero-forwarding-address Type 7 as a Type 5, preserving the forwarding address, metric and tag. External route selection compares E1/E2 type and cost first. Only equivalent advertisements sharing a nonzero forwarding address use the §2.5(6) tie-break: P-set Type 7, then Type 5, then the higher advertising Router ID.
<!-- source: internal/plugins/ospf/nssa.go -- electNSSATranslator, translateNSSA, translatorEffective -->
<!-- source: internal/plugins/ospf/spf/external_nssa.go -- RFC 3101 sec 2.5 source preference -->
<!-- source: internal/plugins/ospf/spf/external.go -- ComputeExternal Type 7 candidates, betterExternal -->

Type-7 routes require the advertising ASBR to be reachable inside the
originating NSSA, even when a forwarding address is present. Their nonzero
forwarding address must resolve through an intra-area route in that NSSA.
Type-5 ASBR and forwarding-address resolution use normal areas, not paths
through an NSSA. SPF retains per-area candidates until these checks complete.
<!-- source: internal/plugins/ospf/spf/external.go -- ComputeExternalWith -->
<!-- source: internal/plugins/ospf/spf/external.go -- externalCandidateFrom, resolveForwarding -->

**OSPF as a PE/CE protocol (RFC 4577): CE side only.** Ze runs ordinary OSPF
(including inside named [network instances](#ospf-in-a-network-instance)),
which is all a CE router needs. Section 1 says: "No special procedures are
needed in the CE router though; CE routers just run whatever OSPF
implementations they may have." Ze does not implement the PE side: there is no
OSPF-domain association, no Domain Identifier, no VPN-IPv4/VPN-IPv6 import or
export, no DN bit or VPN Route Tag loop prevention, and no sham links. These are
not built yet; they have not been declined. When deploying Ze as a CE with a
third-party PE, configure the backbone attachment RFC 4577 §4.1.4 requires,
directly or by virtual link. The plain-prefix redistribution metric and tag
settings do not compare VPN domains or generate VPN-IPv4 metadata.
<!-- source: internal/plugins/ospf/redist_wiring.go -- InjectExternal -->
<!-- source: internal/plugins/ospf/config.go -- parseRedistribute -->
<!-- source: internal/plugins/ospf/redistribute/source.go -- emitDelta -->

## Virtual links

A virtual link (RFC 2328 §15 for IPv4, RFC 5340 §4.2 for IPv6) is a logical unnumbered point-to-point link that belongs to the backbone but runs *through* a non-backbone, non-stub (for IPv6 also non-NSSA) transit area between two area-border routers. It repairs a partitioned backbone or attaches a remote area to Area 0 when a router has no physical backbone interface. Configure it under the transit area on both endpoints, keyed by the far endpoint's Router ID:

```ze
ospf {
    router-id 10.0.0.1
    interfaces {
        interface core { area 0.0.0.0; }
        interface branch { area 0.0.0.1; }
    }
    areas {
        area 0.0.0.0 { area-type normal; }
        area 0.0.0.1 {
            virtual-link 10.0.0.2 {
                hello-interval 10
                dead-interval 40
                retransmit-interval 5
                transmit-delay 1
            }
        }
    }
}
```

The transit area must be declared and must not be the backbone `0.0.0.0`, a stub, or (for IPv6) an NSSA; the router must be an area-border router; and `remote-router-id` must not be this router's own Router ID. These are rejected at config validation. The virtual link's **cost is never configured**: it is the transit area's intra-area SPF path cost to the neighbour, recomputed every SPF run. When the neighbour is reachable in the transit area and the adjacency reaches Full, the endpoint originates the virtual link into its **backbone** Router-LSA (an OSPFv2 Type-4 link record whose Link ID is the neighbour and Link Data is the local transit address; an OSPFv3 `RouterLinkTypeVirtual` record) and sets the Router-LSA **V-bit in the transit area's Router-LSA** (RFC 2328 §A.4.2 / §16.3 TransitCapability), which drives the far ABR's transit-area Summary-LSA pass. Virtual-link packets are routed across the transit area (IPv4 TTL > 1; IPv6 global source with hop limit > 1), not link-local. Inspect them with `show ospf virtual-links`. The IPv6 (OSPFv3) family carries its own list under `address-family ipv6`.

<!-- source: internal/plugins/ospf/config.go -- virtualLinkConfig, validateVirtualLinks -->
<!-- source: internal/plugins/ospf/virtual_link.go -- configureVirtualLinks, onVirtualLinksResolved, virtualLinkTopology -->
<!-- source: internal/plugins/ospf/spf/transitarea.go -- resolveVirtualNeighbor, TransitCapability, transitAreaPass -->
<!-- source: internal/plugins/ospf/lsdb/origination.go -- routerLinks Type-4 virtual record, fullVirtualTransitAreas -->
<!-- source: internal/plugins/ospf/origination_v6.go -- v6RouterLSABody RouterLinkTypeVirtual, v6FullVirtualTransitAreas -->

An OSPFv3 virtual link requires global endpoint addresses. Each endpoint advertises
one local `/128` with the LA bit in the transit area's Intra-Area-Prefix-LSA.
Ze waits until both address advertisements are present and withdraws the virtual
interface if either disappears. A subnet-only advertisement cannot supply a host
address. Address changes are reconsidered after every SPF run; unchanged addresses
and transit costs preserve the adjacency.
<!-- source: internal/plugins/ospf/virtuallink_v6.go -- v6AddVirtualEndpoint, v6RouterGlobalAddr -->

Removing a virtual-link configuration stops its synthetic interface and removes
its neighbor state. Changing the Hello or dead timer recreates that interface;
a transit cost change updates the existing interface without restarting it.
<!-- source: internal/plugins/ospf/virtual_link.go -- configureVirtualLinks, onVirtualLinksResolved -->

## OSPFv3 Link-LSAs

OSPFv3 Link-LSAs (`0x0008`) are stored in a link-scoped LSDB keyed by the receiving interface, not in the area or AS-wide stores. Ze originates one self Link-LSA per active OSPFv3 interface, carrying the interface link-local address and routable IPv6 prefixes, floods it only on that link, and releases the link store when the interface is removed. During database exchange, link-scoped LSAs participate in DD summaries and LS Request lookup using the interface context.
<!-- source: internal/plugins/ospf/lsdb/link_scope.go -- installLink, LookupLinkLSA, ReleaseLink -->
<!-- source: internal/plugins/ospf/origination_v6_link.go -- v6OriginateLinkLSA -->

## Opaque LSAs (RFC 5250)

Ze implements the OSPFv2 opaque-LSA carrier framework (RFC 5250, which obsoletes RFC 2370) for Traffic Engineering, Router Information, Segment Routing and Grace-LSAs. The carrier provides scope-correct storage and flooding, the Opaque Type / Opaque ID split, O-bit capability negotiation and a consumer registry. Unknown application bodies remain uninterpreted; understood applications can reject malformed LSAs before storage, acknowledgement or flooding.

The three opaque scopes map onto three stores: a Type 9 link-local opaque LSA lives in the per-interface link store and floods only on its arrival link; a Type 10 area opaque LSA lives in the per-area store; a Type 11 AS-wide opaque LSA lives in a dedicated AS-wide opaque store, parallel to the Type 5 AS-External store, and floods AS-wide but never into a stub or NSSA area. The 32-bit Link State ID splits into an 8-bit Opaque Type (an IANA registry selector) and a 24-bit Opaque ID (an application instance identifier). An opaque LSA never becomes an SPF vertex.

Opaque capability is negotiated with the O-bit in the OSPF Options field. Enable it with `ospf { opaque true }`: Ze sets the O-bit in Database Description packets and floods opaque LSAs only to neighbours that also set it in their DD. The O-bit is a DD-only signal, not part of the Hello E/N option match. Received opaque LSAs are stored and re-flooded per scope regardless of the `opaque` leaf, subject to registered application validation. Disabling the leaf stops advertising opaque capability and originating opaque LSAs. A virtual neighbour's DD omits both Type-5 and Type-11 headers. A received Type-11 opaque LSA is usable only while its originating router is reachable (RFC 5250 §5). Opaque activity is counted by `ze_ospf_opaque_lsas{scope,opaque_type}`, `ze_ospf_opaque_originations_total{opaque_type}`, `ze_ospf_opaque_received_total{opaque_type,registered}`, `ze_ospf_opaque_consumer_errors_total{opaque_type}`, and `ze_ospf_opaque_capable_neighbors{interface}`.
<!-- source: internal/plugins/ospf/lsdb/opaque_as.go -- OriginateOpaque, OpaqueDelivery, OpaqueLSACounts -->
<!-- source: internal/plugins/ospf/opaque_registry.go -- registerOpaqueConsumer, OpaqueScope -->
<!-- source: internal/plugins/ospf/opaque.go -- deliverOpaque, originateOpaqueLSAs, routerReachable -->

## Traffic Engineering (RFC 3630, RFC 5392)

Ze implements the OSPFv2 Traffic Engineering LSA as a consumer of the opaque carrier: it registers Opaque type 1 (RFC 3630 intra-area TE) and Opaque type 6 (RFC 5392 Inter-AS-TE-v2) and codes the TE LSA body (the Router-Address TLV, the Link TLV, and the link sub-TLVs). It requires `opaque true`. TE is not a routing change: the carrier floods the LSAs by scope, and the parsed topology feeds a passive Traffic Engineering Database (TED) that never triggers SPF (RFC 3630 §1).

Enable TE per interface with a `traffic-engineering` block plus a stable TE `router-address`:

```ze
ospf {
    router-id 10.0.0.1
    opaque true
    router-address 10.0.0.1
    areas { area 0.0.0.0 { area-type normal; } }
    interfaces {
        interface core {
            area 0.0.0.0
            network-type point-to-point
            cost 10
            traffic-engineering {
                enabled true
                te-metric 100
                max-bandwidth 1250000000            # bytes/second
                max-reservable-bandwidth 1000000000 # bytes/second
                admin-group 5                        # 32-bit mask, LSB = group 0
            }
        }
    }
}
```

Each enabled interface with a usable Link ID (a Full neighbour on point-to-point, a known DR on multi-access) originates one Link TE LSA at a distinct Instance; the Router-Address TLV is advertised once per router at Instance 0. The TE metric is independent of the OSPF cost and defaults to it when unset (RFC 3630 §2.5.5). Bandwidths are carried on the wire as 32-bit IEEE-754 bytes/second and stored as `float64` in the TED. A link that goes down or is de-configured is MaxAge-withdrawn, and its TED entry is removed.

An inter-AS TE link (RFC 5392) is a proxied advertisement with no OSPF adjacency on the link. Configure it with an `inter-as` sub-block; it originates an Opaque-type-6 LSA carrying the Remote AS Number (required) and at least one Remote ASBR ID (IPv4 sub-TLV 22 or IPv6 sub-TLV 24), omitting the Link ID sub-TLV (RFC 5392 §3.2.1). The `scope` selects the flooding scope per RFC 5392 §3.1.1: `area` (Type 10) or `as` (Type 11, AS-wide). A Type-11 inter-AS entry is held usable only while its originator is reachable (RFC 5250 §5).

```ze
ospf {
    router-id 10.0.0.1
    opaque true
    router-address 10.0.0.1
    areas { area 0.0.0.0 { area-type normal; } }
    interfaces {
        interface peering {
            area 0.0.0.0
            network-type point-to-point
            cost 10
            traffic-engineering {
                enabled true
                inter-as {
                    remote-as 65001
                    remote-asbr-ipv4 203.0.113.9
                    scope as        # Type 11 (AS-wide); "area" for Type 10
                }
            }
        }
    }
}
```

An interface carrying an `inter-as` block is passive whatever its `passive` leaf says: Ze sends no Hello and forms no adjacency over an inter-AS link (RFC 5392 §4). The interface stays in area state, so its TE advertisement is originated.

`show ospf te-database` renders the TED: router addresses and links with their Link ID, local/remote address, link type, TE metric, bandwidths, admin group, and (for inter-AS links) remote AS and ASBR. `show ospf database | limit type opaque-area` and `opaque-as` decode any TE LSA body inline. TE activity is counted by `ze_ospf_te_lsas{scope,kind}`, `ze_ospf_te_database_links{area}`, `ze_ospf_te_originations_total{kind}`, `ze_ospf_te_received_total{kind,usable}`, `ze_ospf_te_parse_errors_total{opaque_type}`, and `ze_ospf_te_unreachable_originators`. The read-only TED snapshot is available for a future RSVP-TE admission consumer; CSPF and RSVP-TE signalling are out of scope.
<!-- source: internal/plugins/ospf/te.go -- registerTEConsumer, teOnReceive, teMetrics -->
<!-- source: internal/plugins/ospf/te_originate.go -- teOriginateType1, teOriginateType6 -->
<!-- source: internal/plugins/ospf/config.go -- parseInterface -->
<!-- source: internal/plugins/ospf/te_ted.go -- ted, tedSnapshot, Snapshot, LookupLink -->
<!-- source: internal/plugins/ospf/packet/te_lsa.go -- TELSA, DecodeTELSA, TELink -->

## Router Information (RFC 7770)

Ze advertises this router's optional capabilities in the Router Information (RI) LSA (RFC 7770, which obsoletes RFC 4970). The RI LSA carries two things this router controls: the Router Informational Capabilities TLV (type 1) and a consumer-neutral hook so a later extension (Segment Routing) can inject its own TLVs into the same LSA. RI is informational only: it never feeds SPF or the route table, so a received RI LSA changes no routing.

The two address families carry the RI LSA differently but share one body. For OSPFv2 the RI LSA is an Opaque LSA with Opaque type 4 (RI rides the opaque carrier above and requires `opaque true`); the 24-bit Opaque ID is the RI LSA Instance ID (Instance 0 is LS ID `4.0.0.0`). For OSPFv3 the RI LSA is a native LSA with function code 12 and the U-bit set (0x800C link, 0xA00C area, 0xC00C AS), so a router that does not understand it still floods it (RFC 5340). Both carriages build the same TLV stream, so the advertised bytes are identical across the two families.

Enable it with a `router-information` container. It applies to both address families (a top-level container drives the OSPFv3 family unless that family sets its own):

```ze
ospf {
    router-id 10.0.0.1;
    opaque true
    router-information {
        enabled true
        scope area
        scope as
    }
}
```

The `scope` leaf-list selects the flooding scope(s) per RFC 7770 §2.7 (`link` / `area` / `as`); when enabled with no scope listed it defaults to area + AS, matching the common Segment-Routing deployment. When AS scope is chosen and an NSSA is attached, Ze also advertises an area-scoped RI LSA into that NSSA (RFC 7770 §2.7 SHOULD).

The Router Informational Capabilities TLV is always the first TLV in Instance 0 (RFC 7770 §2.4 MUST) and reflects live engine state, so it cannot advertise a capability the router lacks: bit 0/1 (graceful restart capable / helper) track the GR configuration, bit 2 (stub router) is set when max-metric or `ospf drain-on-shutdown` is configured (RFC 6987), and bit 3 (traffic engineering) is set when TE is configured (RFC 3630). The bits describe the router in the scope the LSA floods to (RFC 7770 §2.4): graceful restart and stub router are router-wide, while the TE bit follows the scope. An AS-scope RI LSA sets it when any interface runs TE; a TE router address with no TE interface does not set it, because the router then originates no TE LSA anywhere. An area-scope RI LSA sets it only when an interface of that area runs TE, and in the backbone also when TE runs only on inter-AS links, because the TE Router-Address is then advertised there. A link-scope RI LSA sets it when that interface runs TE. The `ze_ospf_ri_capability_bits` gauge reports the router-wide (AS-scope) word. An empty Functional Capabilities TLV (type 2) is carried as a placeholder (the RFC functional registry is initially empty). A downstream consumer registers additional TLVs; the originator emits them after the type-1 TLV in ascending TLV-type order, and if they overflow one LSA they spill into subsequent Instance IDs (a receiver uses the smallest Instance ID for an unspecified-multi-instance TLV, RFC 7770 §3). A registered builder that panics is isolated and counted, and the RI LSA is still emitted.

`show ospf database router-information` decodes the stored RI LSAs for both address families into the named capability bits and the TLV list. Its OSPFv3 entries come from every running OSPFv3 address family, each naming its `address-family` and `instance-id`; `| limit address-family <af>` narrows that OSPFv3 part to one family and leaves the OSPFv2 entries whole, and `show ospf ipv6 database router-information` shows the OSPFv3 entries alone. Both views
declare `af`, `address-family` and `instance-id` as their leading columns, so `| table` shows
those three first, and an OSPFv2 entry leaves the two OSPFv3 cells empty. RI activity is counted by `ze_ospf_ri_lsas{af,scope}`, `ze_ospf_ri_originations_total{af,scope}`, `ze_ospf_ri_received_total{af}`, `ze_ospf_ri_tlv_builder_errors_total`, and `ze_ospf_ri_capability_bits{bit}`.
<!-- source: internal/plugins/ospf/ri.go -- registerRIConsumer, deriveRICapabilities, riScopeHasTE, buildRIInstances, riMetrics -->
<!-- source: internal/plugins/ospf/ri_registry.go -- registerRITLV, riTLVBuildersForScope -->
<!-- source: internal/plugins/ospf/ri_show.go -- routerInformationView, riDatabaseSnapshot, riOSPFv3Instance -->
<!-- source: internal/plugins/ospf/register.go -- commandDecls, riViewColumns -->
<!-- source: internal/plugins/ospf/origination_v6_ri.go -- v6OriginateRI, v6RILSType -->
<!-- source: internal/plugins/ospf/packet/ri_tlv.go -- RITLV, EncodeRITLVs, DecodeRITLVStream, RICapabilitiesValue -->

## Extended Prefix/Link Attributes (RFC 7684)

Ze carries OSPFv2 prefix and link attributes in the Extended Prefix Opaque LSA (Opaque type 7) and Extended Link Opaque LSA (Opaque type 8), as defined by RFC 7684. Their TLV containers hold the prefix or link identity and application sub-TLVs, including Segment Routing attributes when configured. These LSAs do not themselves install IP routes or enter SPF. Origination requires `opaque true`.

Origination is off by default and gated per type: `ospf { extended-prefix true }` originates Extended Prefix Opaque LSAs, `ospf { extended-link true }` originates Extended Link Opaque LSAs. Reception (decode, store, show) is always on once the plugin is built, regardless of these leaves. The advertised set is derived from the router's authoritative base LSAs, so the Route Type and Link identity correlate with what a peer already sees: each Extended Prefix TLV's Route Type comes from the originating LSA (intra-area from a Router-LSA stub link, inter-area from a self Type-3 summary, AS-external from a self Type-5), and each Extended Link TLV's Link Type / Link ID / Link Data are copied from the matching Router-LSA point-to-point or transit link (RFC 2328 §A.4.2). An Extended Prefix Opaque LSA is flooded at the scope its prefixes require: area (Type 10) for intra-area, inter-area and NSSA-external prefixes (a Type 7 route lives inside its NSSA, which no Type 11 LSA enters, RFC 5250 Section 3), AS (Type 11) for AS-external prefixes; an Extended Link Opaque LSA is always area-scoped (RFC 7684 §3) and carries exactly one Extended Link TLV (§3.1 SHALL: one link per LSA, for fine-grained change handling). An ABR sets the A-Flag (0x80) on an inter-area prefix locally connected in another area, and preserves the N-Flag (0x40) when a host prefix is propagated between areas, whether the prefix is its own or another router advertised it with N in another area (§2.1). A prefix or link that disappears is MaxAge-withdrawn.

On receipt, Ze validates top-level TLVs and nested sub-TLV framing before any LSDB processing. An overrun or trailing fragment shorter than a TLV header makes that LSA malformed: Ze counts and discards it without storage, acknowledgement or reflooding, including self-originated and MaxAge input and when origination is disabled (§5). Valid companion LSAs in the same update are still processed. Unknown opaque applications remain uninterpreted. For valid extended LSAs, the N-Flag is ignored on a non-host prefix (§2.1). When the same prefix appears in multiple Extended Prefix LSAs from one router, the lowest Opaque ID wins (§2); duplicate prefixes within one LSA use the first instance. Applications register sub-TLV codecs through `registerPrefixSubTLV` / `registerLinkSubTLV`; unknown sub-TLVs are skipped by Length, and a registered codec panic is recovered and counted.

`show ospf database | limit type opaque-area` / `opaque-as` decode the stored Extended Prefix/Link bodies inline (Route Type, prefix, A/N flags, Link Type/ID/Data, and each sub-TLV as type/length/hex or a registered codec's string), not as raw opaque hex. Extended Prefix/Link activity is counted by `ze_ospf_ext_prefix_lsas{scope}`, `ze_ospf_ext_link_lsas`, `ze_ospf_ext_originations_total{opaque_type}`, `ze_ospf_ext_malformed_total{opaque_type}`, and `ze_ospf_ext_subtlv_errors_total{registry}`.
<!-- source: internal/plugins/ospf/ext_prefix.go -- extPrefixOnOriginate, extPrefixOnReceive, selfPrefixAdverts -->
<!-- source: internal/plugins/ospf/ext_link.go -- extLinkOnOriginate, extLinkOnReceive -->
<!-- source: internal/plugins/ospf/ext_subtlv.go -- registerPrefixSubTLV, registerLinkSubTLV, dispatchPrefixSubTLV -->
<!-- source: internal/plugins/ospf/ext.go -- registerExtConsumers, extMetrics, extReceiver -->
<!-- source: internal/plugins/ospf/opaque.go -- wireOpaqueDelivery -->
<!-- source: internal/plugins/ospf/ext.go -- validateExtLSA -->
<!-- source: internal/plugins/ospf/lsdb/flooding.go -- ReceiveUpdate -->
<!-- source: internal/plugins/ospf/packet/ext_prefix.go -- ValidateExtLSABody -->
<!-- source: internal/plugins/ospf/packet/ext_prefix.go -- ExtPrefixTLV, EncodeExtPrefixLSA, DecodeExtPrefixLSA -->
<!-- source: internal/plugins/ospf/packet/ext_link.go -- ExtLinkTLV, EncodeExtLinkLSA, DecodeExtLinkLSA -->

## BGP Link-State export

The OSPF engines publish native LSDB snapshots to the BGP-LS exporter. The
snapshots include router and network-pseudonode identities, links and prefixes,
with decoded TE and Segment Routing attributes where the applicable source LSAs
provide them. OSPFv2 TE Router Addresses come only from area-scoped Type-10,
opaque-type-1 LSAs. Inter-AS TE Link TLVs use opaque type 6 in Type-10 or Type-11
LSAs; a Router Address body in that carrier does not supply an auxiliary ID.
When both TLVs occur together, the adapter ignores the inapplicable Router
Address and still exports the valid inter-AS Link TLV.
The BGP-LS adapter ignores those bodies in other carriers without changing OSPF
LSA storage or flooding.
OSPFv2 and OSPFv3 keep their protocol, instance and area identities separate.
The exporter consumes completed SPF reachability, including routers that
advertise no selected IP prefix, and receives an updated snapshot after an
LSDB change or SPF run. Removing an area or stopping an engine withdraws its
previous snapshot.
<!-- source: internal/plugins/ospf/bgpls_export.go -- startBGPLS, publishBGPLSLocked, stopBGPLS, indexV2 -->

For RFC 9552 Section 5.2.3.1, OSPFv2 Extended Prefix advertisements inherit
their route type from matching base LSAs when the Extended Prefix leaves it
unspecified. AS-external and NSSA advertisements also use the base LSA to
distinguish Type 1 from Type 2. Correlation follows the originating router and
prefix, including an NSSA LSA in another area bucket for an AS-scoped Extended
Prefix; the snapshot carries the resolved type to the BGP-LS Route Type TLV.
<!-- source: internal/plugins/ospf/bgpls_export.go -- v2PrefixRouteTypes -->

The [BGP-LS architecture](https://github.com/ze-software/ze/blob/main/docs/architecture/wire/nlri-bgpls.md) describes export
configuration and how those snapshots become BGP Link-State NLRIs.

## Segment Routing (RFC 8665, RFC 8666)

Ze implements OSPF Segment Routing over the MPLS data plane as one feature spanning both address families, exactly as OSPF itself is one engine across IPv4 and IPv6. The control plane is shared and written once: the SRGB (Segment Routing Global Block) and SRLB (Segment Routing Local Block) label ranges, the multi-range index-to-label arithmetic (`label = SRGB-base + index`, resolved across the originator's ranges in advertised order), the NP/E/M push/swap/PHP truth table, and the install through the existing `mpls-fib` bus. Only the wire carriage differs by address family: the IPv4 family (OSPFv2, RFC 8665) rides SR TLVs in the Router Information (RFC 7770) and Extended Prefix/Link (RFC 7684) opaque LSAs, while the IPv6 family (OSPFv3, RFC 8666) rides them in the OSPFv3 RI Opaque LSA and the RFC 8362 Extended LSAs. The RFC 8666 sub-TLV type codes (Prefix-SID 4, Adj-SID 5, LAN-Adj-SID 6, SID/Label 7, Extended Prefix Range 9) are the OSPFv3 Extended-LSA registry values and are deliberately different from the OSPFv2 RFC 8665 numbers.

SR is off by default. Enable it per address family:

```ze
ospf {
    router-id 10.0.0.1;
    opaque true;
    segment-routing {
        enabled true;
        srgb { lower-bound 16000; upper-bound 23999; }
        srlb { lower-bound 40000; upper-bound 40999; }
        prefix-sid 10.0.0.1/32 { index 1; node-sid true; }
    }
    address-family {
        ipv6 {
            segment-routing {
                enabled true;
                srgb { lower-bound 16000; upper-bound 23999; }
            }
        }
    }
}
```

When enabled, the RI LSA advertises SR-Algorithm 0 (SPF) plus the SRGB, SRLB, and optional SR Mapping-Server preference TLVs (area-scoped); the Extended Prefix LSA carries a Prefix-SID sub-TLV for each configured node prefix; and the Extended Link LSA carries an Adjacency-SID (and a LAN-Adjacency-SID on broadcast/NBMA) allocated from the SRLB for each Full adjacency. The same registered RI capability builders emit into both the OSPFv2 and the OSPFv3 RI LSA, so the SR-Algorithm/SRGB/SRLB advertisement is shared across the two families (RFC 8666 §4). When both families enable Segment Routing, the IPv4 block supplies the advertised SRGB and SRLB, and Ze refuses an IPv6 Prefix-SID whose index does not fit that SRGB or is already the index of an IPv4 Prefix-SID. On reception Ze records each remote router's SR-Algorithm and ordered SRGB, computes the outgoing MPLS label for a reachable Prefix-SID, and applies the next-hop router's NP/E/M flags: NP=0 means penultimate-hop popping (forward as plain IP), NP=1/E=0 keeps the label, NP=1/E=1 uses the Explicit NULL label (0 for IPv4, 2 for IPv6), and the M-Flag makes NP and E ignored. These flags are the ones the next-hop router itself advertised for the prefix, and they apply whenever it advertised the SID, even when the best path ends at another router advertising the same anycast SID (RFC 8665 §5, RFC 8666 §6); a next hop that advertised no SID for the prefix is a transit hop and keeps the label. A Prefix-SID with the M-Flag set came from a Mapping Server, which is not the prefix originator, so the route decides instead (RFC 8665 §5): the label is popped toward the originator of an intra-area prefix, and toward an ABR (inter-area prefix) or ASBR (external prefix) that advertises the prefix in an Extended Prefix TLV with the A-Flag set; everywhere else it is kept. OSPFv3 applies only the intra-area case, because Ze does not read the LA-bit RFC 8666 §6 uses for the other two, so a mapped inter-area or external IPv6 SID keeps its label. A Prefix-SID for an algorithm the originator did not advertise, or a duplicate Prefix-SID for the same prefix/topology/algorithm, is recorded but not installed. When an adjacency leaves Full, its Adjacency-SID advertisement and forwarding entry are withdrawn before the SRLB label is freed for reuse. Only V=0/L=0 (4-octet index) and V=1/L=1 (3-octet local label) are valid SID encodings; any other combination causes the SID advertisement to be ignored. An SR TLV or sub-TLV whose length is invalid makes the whole LSA that carries it malformed (RFC 8665 §9, RFC 8666 §10), and the LSA is counted and ignored. In OSPFv3 this covers the Prefix-SID, Adj-SID, LAN Adj-SID and Extended Prefix Range, and also the SID/Label sub-TLV (type 7, length 3 or 4, RFC 8666 §3.1) wherever it appears, although Ze reads no SID from it: a Router Information LSA applies none of its SR capabilities, an Extended Prefix LSA (or OSPFv3 Extended-LSA) installs none of its Prefix-SIDs and contributes none of its prefixes to the Extended Prefix attributes Ze resolves (a previous instance's prefixes are withdrawn), an Extended Link LSA lends none of its Adjacency-SIDs to a TI-LFA repair stack, and BGP-LS exports none of it. An SR-Algorithm TLV with no algorithm octet has an invalid length, since it cannot carry the mandatory Algorithm 0 (RFC 8665 §3.1); it condemns its Router Information LSA even when it is a second SR-Algorithm TLV that the first-occurrence rule would otherwise ignore. A Prefix-SID or Adjacency-SID length is exact and follows the V-Flag: 7 octets when it is set, 8 when it is clear (11 and 12 for a LAN Adjacency-SID). The length is judged before the V/L-Flags, so a sub-TLV whose length and flags are both invalid condemns the LSA, while one whose flags alone are invalid is ignored by itself. Prefix-SIDs are judged per prefix, topology (MT-ID) and algorithm. Within that scope, a router that advertises more than one Prefix-SID in an area has all of them ignored, even when they bind the same SID (RFC 8665 §5, RFC 8666 §6); a router advertising one Prefix-SID for Algorithm 0 and another for a Flexible Algorithm or another topology keeps its Algorithm 0 SID. Across routers the RFCs say nothing, and Ze applies its own policy: different routers binding the same SID to a prefix (an anycast prefix, or ABRs propagating one Prefix-SID) are one binding and it is used, while different routers binding different SIDs leave no binding to prefer, so all of them are ignored. A range TLV of valid length whose content is rejected, such as a range starting at a reserved label, is ignored alone and counted, and the rest of the LSA still applies.

MPLS forwarding is programmed through the shared `mpls-fib` bus with two SR source tags (OSPF-SR for IPv4, OSPFv3-SR for IPv6), the third producer alongside RSVP-TE and LDP; the writer of the selected data plane programs the entries, `fib-kernel` on the kernel and `fib-vpp` on VPP, and it remains the single owner of that data plane's forwarding state. As LDP and RSVP-TE do, OSPF-SR waits for the writer's acknowledgement and logs a refused entry with its cause as a warning, keeps every entry it wants installed, and answers a writer's replay request with them, so on VPP an SR label emitted before fib-vpp opened its writer, or lost when VPP restarted, is installed when the writer asks. Each entry no writer carried out (refused on apply, not installed by a replay, or unprogrammable because OSPF runs as an external plugin and so has no event bus) is reported by the runtime `ze show doctor` check `ospf-sr-label-entries` as a `doctor-fib-mpls-no-writer` error naming the entry and the cause, until a later apply of the same label succeeds. Segment Routing labels are programmed only when OSPF runs inside the daemon. Prefix-SIDs install a push (ingress) or swap (transit) entry toward the SPF next-hop; Adjacency-SIDs install a pop/forward entry keyed by the local SRLB label. A Prefix-SID of this router with `no-php true` and no `explicit-null` installs a pop of its own label, because neighbors then keep that label on packets to the prefix (RFC 8665 §5, RFC 8666 §6). In OSPFv2 this needs `opaque true` and `extended-prefix true`, and an area border router that gives a Prefix-SID to another router's prefix swaps the label toward that router instead. The kernel takes labelled packets only on an interface whose `mpls { enabled true }` is set. A config reload applies a changed `segment-routing` block without restarting an adjacency. Removing an OSPF address family or instance, or stopping OSPF, withdraws its label entries. A graceful restart keeps the label entries Ze has, the Adjacency-SID entries included, until the restarted router leaves the restart. A restart that is prepared and does not take place stops keeping them when its grace period ends. SR reads the shared SPF route table (read-only) through a post-run hook that fires after the IP-route Installer has applied, so an SR label push always rides an already-installed IP route. SR LSAs are never SPF vertices and never change the route table directly.

`show ospf segment-routing` and `show ospf ipv6 segment-routing` render the configured SRGB/SRLB, the advertised algorithm, this node's Prefix-SIDs, and the allocated Adjacency-SIDs. The `ze doctor` check `doctor-ospf-segment-routing-overlap` reports an SRGB/SRLB overlap or other unsound range before runtime install. SR activity is exposed by the `ze_ospf_sr_*` metric series, all carrying an `af` label: `ze_ospf_sr_enabled`, `ze_ospf_sr_prefix_sids{direction}`, `ze_ospf_sr_adj_sids`, `ze_ospf_sr_labels_installed{op}`, `ze_ospf_sr_label_compute_errors_total{reason}`, `ze_ospf_sr_srlb_labels_in_use`, and `ze_ospf_sr_malformed_tlvs_total{tlv}`.
<!-- source: internal/plugins/ospf/sr/srgb.go -- SRGB multi-range index-to-label arithmetic -->
<!-- source: internal/plugins/ospf/sr/srlb.go -- bounded SRLB local-label allocator -->
<!-- source: internal/plugins/ospf/sr/codec.go -- RFC 8665 IPv4 SR TLV/sub-TLV codec -->
<!-- source: internal/plugins/ospf/sr/codec_v6.go -- RFC 8666 IPv6 SR TLV/sub-TLV codec -->
<!-- source: internal/plugins/ospf/sr_malformed.go -- srExtPrefixLengthInvalid, srExtLinkLengthInvalid, srV3ExtendedLengthInvalid, srPrefixSIDScope -->
<!-- source: internal/plugins/ospf/ext_prefix.go -- extPrefixOnReceive -->
<!-- source: internal/plugins/ospf/sr/install.go -- NP/E/M forwarding truth table -->
<!-- source: internal/plugins/ospf/sr.go -- RI + Extended Prefix/Link SR TLV builders + reception -->
<!-- source: internal/plugins/ospf/sr_fib.go -- mpls-fib push/swap/pop install -->
<!-- source: internal/plugins/ospf/sr_doctor_label.go -- the ospf-sr-label-entries check, errSRNoEventBus -->

## Fast reroute: LFA and TI-LFA (RFC 5286)

Ze computes a loop-free backup next-hop for each primary next-hop and shows it. On the VPP data plane, Ze also installs the backup, and VPP moves the traffic to it when the primary path fails. On the Linux kernel, Ze does not install the backup, so traffic recovers only when OSPF converges again. There, use this feature to see which prefixes a backup could protect, not to shorten an outage. It changes no OSPF packet on the wire (the only wire signal is the Adj-SID Backup flag advertised by Segment Routing), and it is off by default.

Two tiers run. Base **LFA** (RFC 5286) runs one extra shortest-path tree rooted at each directly-connected neighbour to get `D_opt(N,*)`, then selects, per primary next-hop, the neighbour that best satisfies the loop-free inequality `D_opt(N,D) < D_opt(N,S) + D_opt(S,D)` (strict), preferring node-protecting over link-protecting alternates (§3.6), honouring the §3.5 cost/reverse-cost gate and the §3.3 broadcast pseudo-node rule, and classifying downstream alternates against `D_opt(S,D)` (Errata 2323). **TI-LFA** (`mode ti-lfa`) adds a fallback where no directly-connected LFA exists: it computes the post-convergence SPF (the protected resource removed from a graph clone), derives the P-space/Q-space, and builds a Segment Routing repair label stack (a P-node Prefix-SID resolved through the P-node's SRGB, plus an Adj-SID across the protected resource where needed) for the post-convergence path. TI-LFA repair labels require Segment Routing (RFC 8665) with an `srgb` range and are IPv4-only; OSPFv3 gets base-LFA next-hop selection through the same address-family seam. In OSPF multi-area topologies where the local-area SPF cannot see the real path (an inter-area prefix reachable via more than one ABR, an external prefix via more than one ASBR, or the backbone with virtual links), the LFA is suppressed (the prefix is left unprotected) rather than installed wrong (RFC 5286 §6.3).

```ze
ospf {
    router-id 10.0.0.1;
    opaque true;
    segment-routing {
        enabled true;
        srgb { lower-bound 16000; upper-bound 23999; }
    }
    fast-reroute {
        enabled true
        mode ti-lfa          # lfa (default) or ti-lfa
        node-protection true # prefer node-protecting alternates (RFC 5286 §3.6)
    }
}
```

`show rib ospf | fast-reroute` gives each primary next-hop of every OSPF route its own row, with, under `attributes`, `protected`, and for a protected primary its `backup` next-hop, `backup-class` (node/link/downstream) and TI-LFA `repair-labels`; an unprotected primary carries `protected` false. It reports the backups SPF computed, never whether one is installed. Fast-reroute activity is exposed by the `ze_ospf_fast_reroute_*` metric series: `ze_ospf_fast_reroute_protected_prefixes{area,class}`, `ze_ospf_fast_reroute_unprotected_prefixes{area,reason}`, `ze_ospf_fast_reroute_backups_installed{kind}`, `ze_ospf_fast_reroute_compute_seconds{area}`, and `ze_ospf_fast_reroute_ti_lfa_repair_labels{area}`.

**Gap on Linux (`fib-kernel`): the backup is computed and shown, but not used for forwarding.** On Linux, the kernel route holds the primary path only: the kernel has no standby next-hop in a multipath route and refuses the link-down flag from userspace, so `fib-kernel` does not program the backup. When the primary link fails on Linux, traffic recovers only when OSPF converges again, and `show warnings` carries one `doctor-fib-backup-not-programmed` warning with the number of such routes. On the VPP backend (`fib-vpp`), Ze programs precomputed LFA and TI-LFA backups natively alongside primary paths using `FibPath.Preference` (`0` primary, `1` backup) so VPP fails over in the data plane with no control-plane rewrite.
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- buildRichRoute -->
<!-- source: internal/plugins/fib/kernel/backup_report.go -- reportBackupsLocked -->
<!-- source: internal/plugins/fib/vpp/backend.go -- addRichRoute -->
<!-- source: internal/plugins/ospf/spf/lfa.go -- RFC 5286 base LFA selection -->
<!-- source: internal/plugins/ospf/spf/tilfa.go -- TI-LFA post-convergence repair-list builder -->
<!-- source: internal/plugins/ospf/spf/lfa_multiarea.go -- RFC 5286 §6.3 multi-area suppression -->

## Graceful Restart (RFC 3623, RFC 5187)

Graceful Restart lets Ze restart or reload its OSPF control software while staying on the forwarding path ("non-stop forwarding"). It is one feature with one control plane spanning both address families: the restarter and helper state machines, the FIB-retention coupling, the non-volatile restart fact, and the config / CLI / metrics surface are shared, because the OSPF engine's FSM, flooding, DR election, SPF, and LSDB sequencing are address-family-neutral. Only the Grace-LSA wire object differs: the IPv4 family (OSPFv2, RFC 3623) carries it as a link-local Type-9 Opaque LSA (Opaque Type 3, Opaque ID 0, three TLVs) through the opaque carrier, and the IPv6 family (OSPFv3, RFC 5187) carries it as a native link-scope LSA (LS Type 0x000B, function code 11, two TLVs, Link State ID = the originating interface's Interface ID). Both encode the grace period as the Grace-LSA's LS age against the Grace Period TLV: LS age starts at 0, is never reset on retransmit, and DoNotAge is never set, so the grace clock cannot be extended indefinitely.

It is configured under a single family-neutral `graceful-restart` container (a top-level container drives both families; the OSPFv3 family inherits it unless it sets its own). The `restarter` sub-container sets `support` (`disabled` default, `planned`, or `planned-and-unplanned`) and `restart-interval` (1..1800 s, default 120); the `helper` sub-container sets `support` (default true) and `strict-lsa-checking` (default true). With GR disabled (the default) Ze originates no Grace-LSA, never enters helper mode, and restarts exactly as a router without the feature.

As the restarting router (RFC 3623 §2), Ze ensures the FIB is current, originates one Grace-LSA per interface, persists the restart fact (grace deadline, reason, and the OSPFv3 §3.1 LSA-ID -> prefix and §3.2 Interface-ID preservation maps) to the ZeFS non-volatile store, and stops without withdrawing routes. During a daemon restart (`restart` drain kind), an engine with the restarter role enabled prepares a planned restart automatically (encoding `in-place` as reason 1 and `reboot` as reason 2, RFC 3623 Appendix A) and waits for every queued Grace-LSA to be acknowledged by its Full neighbours before exit (RFC 3623 §2.1), without originating `MaxLinkMetric`. During a daemon stop (`stop` drain kind, or `restart` when the restarter role is disabled), setting top-level `ospf drain-on-shutdown <seconds>` (up to 60 s) advertises `MaxLinkMetric` (`0xffff`) on Router-LSA transit and stub links (OSPFv2) and Router-referencing Intra-Area-Prefix-LSAs (OSPFv3), and raises self-injected external LSAs to `0xfffffe` (Type 2) / `0x7fffff` (Type 1) for the configured wait while keeping the NSSA translator and DR Network-referencing Intra-Area-Prefix-LSAs untouched. On resume it re-reads the fact; if the grace window is still open it enters in-restart mode: self-LSA origination is suppressed at the shared `originateSelfLSAs` chokepoint (both families), route install is suppressed at the SPF `Installer` (SPF still computes, e.g. for virtual-link restore, but neither installs nor withdraws), and the pre-restart RTPROT_ZE kernel routes are retained by the fib-kernel stale-mark-then-sweep. Ze exits when all pre-restart adjacencies re-reach Full or the grace period expires, whichever comes first (the other RFC 3623 §2.2 trigger, an LSA inconsistent with the pre-restart Router-LSA, is not implemented), then re-originates its self-LSAs (OSPFv3 with the preserved Interface IDs / LSA-IDs), re-installs routes (refreshing the retained kernel routes before the sweep deadline), flushes stale self-LSAs, and flushes its own Grace-LSAs. A stale restart fact whose grace window already closed is ignored, so an unrelated cold boot starts normally. The unplanned-outage path (RFC 3623 §5) is off by default and, when enabled, originates Grace-LSAs before any Hello with the reason restricted to unknown or switch-to-redundant-control-processor.

`request ospf graceful-restart` prepares a planned restart of the base OSPFv2 instance by hand. From then on that instance keeps its IP routes and Segment Routing label entries as they are, so run it right before the restart. A daemon restart prepares itself and does not need the command. Running the command again brings routes and labels up to date and starts the grace period again, for Ze and for its helpers. Within `min-ls-interval` (5000 milliseconds by default) of the last Grace-LSA, OSPF may not send another one, so the first grace period stays. If that graceful restart has already ended by then, Ze refuses the command and says how many seconds to wait. Ze also refuses the command while it is still in a graceful restart. If no restart follows within `restart-interval`, Ze ends the preparation, reports `doctor-ospf-graceful-restart-lapsed` in the log and in `ze show doctor`, flushes its Grace-LSAs and updates routes and labels again. Removing an OSPF instance or address family, or the whole `ospf` block, from the configuration also ends a preparation of what is removed, and its routes and labels are withdrawn.
<!-- source: internal/plugins/ospf/gr_restarter.go -- prepareRestart, endRestart, discardRestart -->
<!-- source: internal/plugins/ospf/instance.go -- retire, reconcile -->

As a helper (RFC 3623 §3), on receiving a Grace-LSA that passes every §3.1 check (a Full adjacency with the restarting router X, where on an OSPFv2 broadcast, NBMA or point-to-multipoint segment X is the neighbour at the IP interface address the Grace-LSA body carries and on every other segment, and always for OSPFv3, X is the Grace-LSA's Advertising Router, the LSDB unchanged since X restarted, the grace period not expired, the helper policy permits, and this router not itself restarting) Ze enters helper mode: it keeps advertising the adjacency to X in its Router-LSA (and Network-LSA if DR) regardless of the neighbour's synchronisation state, and keeps X as DR if X was DR. Over a virtual link it also keeps the V-bit in the Router-LSA of the transit area. It exits when the Grace-LSA is flushed, the grace period expires, or (with strict LSA checking) a received LSA of LS type 1 to 5 or 7 (for OSPFv3, of area or AS scope) with changed content would have flooded to X, with the §3.2 exception (a changed AS-external LSA in a stub/NSSA area or over a virtual link, which would never flood to X, does not terminate helping). A flushed Grace-LSA is matched to X the same way as the one that started helping, so on an OSPFv2 broadcast, NBMA or point-to-multipoint segment the flush ends the session of the neighbour at the IP interface address its body carries. A flush on such a segment that carries no IP interface address, or names an address no neighbour holds, is ignored, and Ze then keeps helping until the grace period expires, as FRR does. A re-received Grace-LSA while already helping just updates the grace period.

`show ospf graceful-restart` and `show ospf ipv6 graceful-restart` report the per-family restarter state (restarting or not, which a prepared restart also is, grace deadline, reason) and the active helper sessions (which neighbours are helped and their remaining grace). Graceful Restart activity is counted by `ze_ospf_gr_restarter_active{family}`, `ze_ospf_gr_restarter_exits_total{family,reason}`, `ze_ospf_gr_helper_sessions{family,interface}`, `ze_ospf_gr_helper_exits_total{family,reason}`, and `ze_ospf_gr_grace_lsas{family,direction}`. The restarter series cover a restart in force, so a preparation that no restart followed is not counted as an exit. A `ze doctor` check (`doctor-ospf-graceful-restart-nvs`) warns when the restarter is enabled but the non-volatile restart-fact store is unwritable.
<!-- source: internal/plugins/ospf/gr.go -- grManager, registerGraceConsumer, grFamilyLabel -->
<!-- source: internal/plugins/ospf/gr_restarter.go -- prepareRestart, enterRestart, exitRestart, resumeFromNVS -->
<!-- source: internal/plugins/ospf/gr_helper.go -- onGraceReceived, helperEntryAllowed, helperExit, helperShouldExitOnChange, graceRestarterV4 -->
**OSPF uses the daemon-owned store through state RPCs.** It does not open a
second store or require a separate `ze.config.dir` setting. OSPF reads its restart
state before it processes packets, and with cryptographic authentication its saved
boot count too. State that is unavailable, unreadable or corrupt, or a used-up boot
count, refuses the start; there is no clock-derived fallback.
A reload whose new engines cannot read that state, and whose engines of the
running config cannot read it again either, says so: the error tells you to run
`ze doctor` and fix the store problem it reports, or `ze init` when ze has no
persistent store, and it names the daemon restart as the last repair.
Restart writes wait for the daemon's durable acknowledgement. Reads distinguish
absent state from unavailable or corrupt state.
<!-- source: internal/plugins/ospf/auth_keystore.go -- loadOSPFBootCount -->
<!-- source: internal/plugins/ospf/state.go -- initializeState, runningEnginesLost, runningStateFix -->
<!-- source: internal/plugins/ospf/gr_nvs.go -- restartFact, writeRestartFact, readRestartFact -->
<!-- source: internal/plugins/ospf/gr_preserve.go -- capturePrefixLSIDs, restoreInterfaceIDs, v6OriginateGraceLSA -->
<!-- source: internal/plugins/ospf/packet/grace_lsa.go -- GraceLSA, EncodeGraceLSA, DecodeGraceLSA -->
<!-- source: internal/plugins/ospf/v3/packet/lsa_grace.go -- GraceLSA, decodeGraceLSA -->

## Multi-Instance (RFC 6549)

Several independent OSPFv2 instances can coexist on one physical interface / subnet. RFC 6549 carves an 8-bit Instance ID out of the OSPFv2 common header by splitting the former 16-bit Authentication Type field into an Instance ID (header offset 14) and an 8-bit AuType (offset 15); the header size is unchanged. Ze runs one full OSPFv2 engine per configured Instance ID (its own LSDB, SPF, and neighbour table), each demultiplexed by the Instance ID: a received packet whose Instance ID does not match the receiving engine's is discarded before any handler runs, so neighbours only form within a matching instance.
<!-- source: internal/plugins/ospf/packet/header.go -- offInstanceID/offAuType split -->
<!-- source: internal/plugins/ospf/dispatcher.go -- h.InstanceID != instanceID discard -->
<!-- source: internal/plugins/ospf/multi_instance.go -- one engine per Instance ID -->

An interface joins one or more instances with the per-interface `instance-id` leaf-list; absent, it belongs to the base instance 0, which is bit-for-bit identical to base OSPFv2 (a Ze router with no multi-instance config interoperates unchanged with a legacy peer such as FRR). A non-zero Instance ID is transmitted in every packet's header and, on a legacy peer, is read as a mismatched 16-bit AuType and dropped at authentication -- the intended isolation. Listing two Instance IDs on one interface enrols it in two coexisting instances.

```ze
ospf {
	router-id 10.0.0.1
	areas { area 0.0.0.0 { area-type normal; } }
	interfaces {
		interface core {
			area 0.0.0.0
			instance-id 0
			instance-id 5
		}
	}
}
```

`show ospf instance` lists each configured instance with its Instance ID and the size of its isolated area/interface/neighbour/database state. The demux exposes `ze_ospf_instances` (gauge) and `ze_ospf_instance_mismatch_drops_total{interface}` (counter, packets dropped because their Instance ID matched no configured instance). The Instance ID has local subnet significance only: it lives only in the packet header, is never carried in an LSA, and is never compared across links. Ze does not compute per-topology routes (Multi-Topology Routing / RFC 4915 is out of scope), so the reserved Instance IDs 0/1/2 carry no special semantics.
<!-- source: internal/plugins/ospf/config.go -- configInstanceIDs, instanceIDSet, forInstance -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- interface instance-id leaf-list -->

## Authentication

OSPFv2 packets can be authenticated per interface with a key chain (RFC 2328 Appendix D, RFC 5709, RFC 7474). Four schemes are supported, selected by the key algorithm and the chain's `extended-sequence` flag: AuType 0 (none), AuType 1 (`simple` 8-byte cleartext password), AuType 2 (`md5` keyed-MD5 or HMAC-SHA-1/256/384/512), and AuType 3 (the same HMAC-SHA algorithms with a 64-bit extended cryptographic sequence number). Every outgoing packet is signed and every incoming packet is verified before it reaches the ISM/NSM/LSDB; a packet that fails is dropped before any protocol processing and increments `ze_ospf_auth_failures_total{interface,reason}`.
<!-- source: internal/plugins/ospf/packet/auth_verify.go -- Sign, Verify -->
<!-- source: internal/plugins/ospf/auth_wiring.go -- signPacket (TX), verifyPacket (RX) -->

For cryptographic auth the OSPF common-header Checksum is zero, and the OSPF Packet Length covers only the header and body. The digest, preceded by a 64-bit sequence number for AuType 3, follows the body and counts only in the IP length. Digest and password comparisons are constant-time. Receive sequence checks are per neighbour for AuType 2 (RFC 2328 Appendix D keeps one sequence number for each neighbour, whatever the packet type or key), and per neighbour and packet type for AuType 3 (RFC 7474 §2). AuType 3 binds the IP source address into Apad (RFC 7474 §5) and uses a boot-count high word durably reserved in the daemon-owned state store before any packet is signed. Low-word wrap reserves another durable boot count before transmitting the wrapped sequence. If that reservation fails or cannot advance, packets are suppressed until it succeeds; no clock-derived or memory-only fallback is used.
<!-- source: internal/plugins/ospf/state.go -- initializeState -->
<!-- source: internal/plugins/ospf/boot_count.go -- bootCounter.save, bootCounter.next -->

Saving the boot count is a disk write, and Ze does not wait for it to start. Until it is saved, an interface with a cryptographic key chain (AuType 2 or 3) sends nothing, so no adjacency comes up there; with `support planned-and-unplanned` graceful restart, the other interfaces of that instance wait too, until the count is saved or the grace period ends. All other interfaces and protocols run. On a healthy disk this takes milliseconds. When the disk needs more than 5 seconds, or the save fails, `ze doctor` and the log report `doctor-ospf-boot-count-pending` with the interfaces and the cause. OSPF tries again by itself, at most one minute apart, and the interfaces start once the count is saved. The report goes away then, or when a reload leaves no interface that waits for the count.
<!-- source: internal/plugins/ospf/boot_count.go -- bootCounter, report, reconfigured -->

After replacing the router or losing the non-volatile boot-count state, replace the OSPF authentication keys before resuming adjacencies (RFC 7474 §8). Stop affected OSPF instances, provision new shared secrets on this router and its peers, and retire the old keys from their accept windows before resuming. Restarting with an empty store cannot distinguish a new installation from lost state and does not make an old key safe to reuse.
<!-- source: internal/plugins/ospf/auth_keystore.go -- verify replay check, replaySlotFor, signKey sequence -->

Keys are organised as named chains for hitless rotation: a chain holds multiple keys, the key whose `send-lifetime` covers the current time signs, and every key whose `accept-lifetime` covers the current time is accepted on receive. RFC 7474 section 4 requires that window to include the current time for a key used on reception, so a packet made with a key outside its window is dropped and counted as `accept-lifetime` in `ze_ospf_auth_failures_total`. Configure the two windows to overlap and a key rolls over without dropping the adjacency; close an `accept-lifetime` while a successor key is live and the key is retired without editing the chain. When every key of a chain has expired, Ze keeps the chain's last key for signing and verification as if its lifetime were infinite (RFC 5709 section 3.2), logs a warning, and emits the `ospf` `last-key-expiration` event, so authentication never lapses and the adjacency stays up until you configure a new key. A key with no `accept-lifetime` is accepted at every time. A chain is bound per interface, or an interface set to `authentication { mode inherit }` uses the area-level default chain. Secrets are stored `$9$`-encoded and never appear in plaintext in `show configuration` or backups.
<!-- source: internal/plugins/ospf/auth_keystore.go -- configure, inherit resolution, decodeSecret -->

A commit refuses a key that Ze could never use, in a chain that an interface uses: a `send-lifetime` or an `accept-lifetime` that ends at or before its start, or a key with no `secret`. It refuses a `simple` password over 8 octets in every chain. An `md5` secret over 16 octets works, but Ze uses its first 16 octets only, and `ze doctor` warns about it. A commit also refuses an interface that asks for authentication and gets no key. That happens when the chain has no key, when `mode` asks for authentication and neither the interface nor the area names a chain, or when the interface names a chain but its mode is `inherit` (the default) and the area names none. In the last case, set the interface's `mode` to the algorithm of its keys. An `md5` or `hmac-sha` mode is refused with a chain in which a `simple` password signs at some time, because the packets of that time would carry the password in clear. Passive, loopback and disabled interfaces exchange no packets, so they are not judged.

A reload, `ze config validate` and a start of Ze refuse the same faults as a commit, with the same message. So Ze does not start with a saved configuration that has one: correct the file with the command in the message, then start Ze again. `ze doctor config <file>` reports an interface with no usable key as `doctor-ospf-auth-no-usable-key`. It warns with `doctor-ospf-auth-key-chain` about a chain that no interface uses and that is not finished, and about an interface in mode `inherit` whose own chain is not read. Ze accepts both.

A chain with a time between two `send-lifetime` windows at which no key signs is refused too, also when that time is over or no interface uses the chain. A chain whose keys all start later is valid: OSPF waits on the interfaces that use it.
<!-- source: internal/plugins/ospf/config_auth.go -- validateAuth, chainFaultWithPath, refuseRolloverGap, authSources.resolve -->
<!-- source: internal/plugins/ospf/config.go -- validateConfig -->
<!-- source: internal/plugins/ospf/doctor.go -- authDiagnosticsWithPath, keyChainDiagnostics -->

To run one interface without authentication in an area that has a key chain, set `authentication { mode none }` on that interface. It then sends and accepts packets without authentication, and the other interfaces of the area keep the chain. Ze refuses `mode none` on an interface that names a `key-chain` of its own, because the two contradict each other.
<!-- source: internal/plugins/ospf/config_auth.go -- refuseNoneWithChain -->

A key signs nothing before its `send-lifetime` starts (RFC 7474 section 4). When every key of the chain starts later, OSPF does not run on the interface until the first one starts, and then starts there by itself. Until then `ze doctor` reports `doctor-ospf-auth-key-not-started` with the time. If the clock steps back before the key of a running interface, OSPF stops there and waits in the same way.

A router that starts with a wrong clock and learns the time through OSPF can wait for ever when every key has a start. To prevent that, keep one key without a `send-lifetime start`, or give the router an NTP server that it reaches without OSPF.
<!-- source: internal/plugins/ospf/instance.go -- startInterfacesWithOpenKey, stopInterfacesWithNoOpenKey -->
<!-- source: internal/plugins/ospf/doctor.go -- authWaitDiagnostics -->

A chain can hold a `simple` key and a cryptographic one, so an interface can move from a password to a digest without losing its adjacencies. While the password signs, Ze also accepts the digest keys that are inside their `accept-lifetime`. Once a digest signs, Ze accepts the password only when its `accept-lifetime` has an `end`, and only until that time. A password with no end is refused from the moment the digest signs.

This is a departure from RFC 2328 section 8.2, which says: "The AuType specified in the packet must match the AuType specified for the associated area." It has a cost. The password goes over the link in clear, so a person on the link can capture it. Until the `accept-lifetime` ends, that person can send OSPF packets that Ze accepts, form an adjacency and inject routes. Keep the time short, and delete the `simple` key when every neighbour signs with the digest. Meanwhile `ze doctor` reports `doctor-ospf-auth-password-accepted` with the time at which it ends.
<!-- source: internal/plugins/ospf/auth_keystore.go -- resolvedKey.answers, authStore.verify -->
<!-- source: internal/plugins/ospf/doctor.go -- passwordBesideDigestWarningWithPath -->

## OSPFv3 IPsec (RFC 4552)

OSPFv3 has no authentication field of its own, so an IPv6-family interface is protected by
manually keyed IPsec Security Associations (SAs) instead. AH gives integrity only; ESP
gives integrity, and confidentiality when an `encryption-algorithm` and `encryption-key`
are set. This path is Linux-only, and it is mutually exclusive with a RFC 7166
authentication key chain on the same interface.

One `ipsec` block puts these in the kernel. All SAs have the block's `spi` and `key`.

| Entry | Number |
|-------|--------|
| Transport-mode SA | One each for `ff02::5`, `ff02::6` and the interface's own link-local address, and one for each neighbor |
| XFRM policy for protocol 89 | Three `PROTECT` policies (out, in, and forward) and three lower-priority `DISCARD` catch-all policies (`ospf-catch-all`, installed first beneath them and removed last) on that interface only |
| Requirement on the OSPFv3 socket | One for each OSPFv3 address family on the interface. The kernel gives the socket only the packets that these SAs protect |
<!-- source: internal/plugins/ospf/ipsec_install.go -- buildIPsecInterfaceSAs, onNeighborSeen, buildIPsecPolicies, buildIPsecCatchAll, installLocked, uninstallLocked -->

```ze-ospf-ipsec
ospf {
    router-id 10.0.0.1
    address-family {
        ipv6 {
            areas { area 0.0.0.0 { area-type normal; } }
            interfaces {
                interface core {
                    area 0.0.0.0
                    ipsec {
                        protocol ah
                        spi 256
                        algorithm sha256
                        key <64-hex-characters>
                        replay-window 64
                    }
                }
            }
        }
    }
}
```

Give an interface its own `spi` to give it its own SA. Two interfaces with the same `spi`
and `protocol` share one SA (RFC 4552 §8), so the rest of their `ipsec` blocks must be
the same too, and Ze refuses the config when it is not. With a shared SA, a packet that
somebody records on one link passes the IPsec check on the other link. Two interfaces that
share an SA need `replay-window 0`, because one SA has one window and the neighbors on two
links have sequence numbers of their own (RFC 4302 §2.5, RFC 4303 §2.2). The same holds for
several neighbors on one link, which Ze cannot see in the config. Write the `ipsec` block
under `address-family ipv6`: every other OSPFv3 address family on the interface uses it, and
Ze refuses a block under one of them. `spi` is 256 or
above, because RFC 4303 §2.1 reserves 0 to 255. The `key` length must match `algorithm`
(sha1 40, sha256 64, sha384 96, sha512 128 hex characters).
<!-- source: internal/plugins/ospf/config_ipsec.go -- validateSharedIPsec -->

An `ipsec` block does not work on an XFRM interface (`interface xfrm`), because the kernel
does not apply OSPFv3's IPsec there. OSPFv3 stays down on it until you remove the block.
<!-- source: internal/plugins/ospf/ipsec_install.go -- refuseXFRMDevice -->

OSPFv3 never runs without IPsec on an interface that has an `ipsec` block. Every OSPFv3
packet that arrives there without it is dropped, multicast and unicast, in every OSPFv3
address family on that interface. When Ze cannot install the protection, OSPFv3 stays down
on that interface and the others run. `ze doctor` and the log then report
`doctor-ospfv3-ipsec-interface-down` with the interface and the cause. Ze tries again
every 30 seconds.

A new `spi`, `key` or other `ipsec` value restarts OSPFv3 on that interface, so its
adjacencies go down until the neighbors have the same values.
<!-- source: internal/plugins/ospf/ipsec_install.go -- secure -->
<!-- source: internal/plugins/ospf/ipsec_failure.go -- interfaceDown -->
<!-- source: internal/plugins/ospf/instance.go -- reconcile -->

`replay-window` is the anti-replay window in packets, for AH and ESP alike. RFC 4302
§3.4.3 and RFC 4303 §3.4.3 require every implementation to support the anti-replay service
and leave its use to the receiver, per SA. Ze accepts 0, which disables it, or 32 to 255;
32 is the minimum window those sections make mandatory to support, and 64 is the size they
prefer. The kernel performs the per-packet check.

The default is 0, and leaving it there is the RFC's own advice for this path. RFC 4302 §5:
"If the key used to compute an ICV is manually distributed, correct provision of the
anti-replay service would require correct maintenance of the counter state at the sender,
until the key is replaced ... Thus, a compliant implementation SHOULD NOT provide this
service in conjunction with SAs that are manually keyed." Nothing rekeys these SAs, and
the sequence counter lives in kernel state that a restart clears. So a peer that restarts
begins again at sequence 1, and a receiver holding a window from before the restart drops
those packets until its own SA is reinstalled. Enable the window only where a peer restart
is an event you handle, because recovery needs the receiving interface to bounce.

The kernel drops a packet that fails these checks before OSPF sees it. When a neighbor
does not come up, read `ze_ospfv3_ipsec_kernel_drops_total{interface,reason}`. The reason
that rises tells you what to check:

| `reason` | What to check |
|----------|---------------|
| `unprotected` | The neighbor sends OSPF without IPsec, or under another SA |
| `no-sa` | The neighbor uses another `spi` or another `protocol` |
| `auth-failed` | The neighbor uses another `key` or another algorithm |
| `replayed` | `replay-window` is on, and the neighbor restarted or packets were repeated |
| `sa-mismatch` | The neighbor sends something other than OSPF under this SA |
| `no-policy` | The node blocks by default, and no IPsec policy covers the packet |

Ze samples the counter every 15 seconds. The kernel keeps these numbers for the whole
node, so the `interface` label is always empty and drops from IKE tunnels are included.

<!-- source: internal/plugins/ospf/config_ipsec.go -- parseIPsec, validateIPsecInterface -->
<!-- source: internal/plugins/ospf/ipsec_install.go -- buildIPsecSA, buildIPsecPolicies, sampleKernelDrops -->
<!-- source: internal/plugins/ospf/ipsec_drops_linux.go -- xfrmDropReasons -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- the ipsec container -->

## Operational Commands

Operational state is available through the `show ospf` command tree:

```text
show ospf
show ospf instance
show ospf neighbor
show ospf interface
show ospf database
show ospf database | limit type router
show ospf database | limit type opaque-area
show ospf database router-information
show ospf te-database
show rib ospf
show ospf spf
show ospf border-routers
show ospf ldp-sync
```

The [command reference](../command-reference/index.md#show-ospf-ldp-sync) describes the
`show ospf ldp-sync` columns, and the `debug ospf inject` commands for a lab.
<!-- source: internal/plugins/ospf/cmd_show.go -- cmdShowLDPSync, cmdDebugInjectEnable -->

Use a router ID to find all adjacencies with that router across links.
To see all neighbors on a link,
select the interface instead. The short form of `show ospf neighbor` takes
a router ID, and the short form of `show ospf interface` takes a name.

```text
show ospf neighbor 192.0.2.1
show ospf neighbor | limit router-id 192.0.2.1
show ospf neighbor | limit interface core
show ospf interface core
show ospf interface | limit name core
```

On OSPFv3 the short form still selects an address family. The router ID
uses dotted decimal even for IPv6 neighbors. Combine the filters in
either order to inspect one family on a link.

```text
show ospf ipv6 neighbor | limit router-id 192.0.2.1
show ospf ipv6 neighbor | limit interface core | limit address-family ipv6-unicast
show ospf ipv6 interface | limit address-family ipv6-unicast | limit name core
```
<!-- source: internal/plugins/ospf/cmd_pipes.go -- pipeDecls -->

`show ospf database | limit type opaque-link`, `| limit type opaque-area` and `| limit type opaque-as` filter the LSDB to the RFC 5250 opaque LSAs of Type 9 (link), Type 10 (area), and Type 11 (AS) respectively. `show ospf database router-information` decodes the RFC 7770 Router Information LSAs of both address families (see Router Information above). `show ospf te-database` renders the RFC 3630 / RFC 5392 Traffic Engineering Database (see Traffic Engineering above).

`show ospf` is the process summary (router-id, ABR/ASBR status, areas, and the active stub-router / max-metric state). `show ospf database` lists every LSA; the per-type subviews filter to one LS Type (1/2/3/4/5/7). `show ospf spf` reports per-area last run, duration, node count, pending state, and current throttle delay. `show ospf border-routers` reports reachable ABRs and ASBRs with their area, metric, and next-hop set.
<!-- source: internal/plugins/ospf/register.go -- commandDecls show ospf spf/border-routers -->

### Routes

OSPF's routes are the `ospf` scope of the one routing-table command: `show rib ospf`,
the same answer as `show rib | limit protocol ospf`. Bare `show rib ospf` answers the
routes every configured network instance's OSPFv2 (RFC 6549 Instance IDs included) and
OSPFv3 address-family engines computed, while `show network instance <name> rib ospf`
answers that instance alone. Rows use the `show rib` routes envelope: one row per
primary next-hop, with the core keys every `show rib` row carries (`prefix`, the
canonical `family`, `protocol` `ospf`, `next-hop`, `interface`, `metric`, `route-type`
in the `rib import` vocabulary, `table` naming `default` or the network instance,
`selected` true; `distance` and `age` null) and OSPF's own fields under `attributes`:
`area`, `origin`, `version` (2 or 3), `instance-id`, `table-id` on named instances
(1000..1999), and `tag` on a tagged external route. `show rib`'s `| limit` keys narrow
it (`family`, `exact`, `longest-match`, `covering`, `longer`, `prefix`, `next-hop`,
`table`), and `| where attributes.area == 0.0.0.0` or `| sort metric` work on its rows.

```text
show rib ospf
show rib ospf | limit family ipv6/unicast
show rib ospf | limit exact 10.0.0.0/24
show rib ospf | fast-reroute
show network instance red rib ospf
```
<!-- source: internal/plugins/ospf/show_rib_provider.go -- ribProvider, ospfRuntime.showRIBProvider, appendRIBRows, addRIBBackup -->
<!-- source: internal/plugins/ospf/cmd_show.go -- ze-ospf:show-* RPC proxies -->
<!-- source: internal/plugins/ospf/show_summary.go -- processSummary -->

## OSPF in a network instance

On Linux with the `kernel` interface backend, you can run OSPFv2 and OSPFv3 inside any
named [network instance](../network-instances/index.md) alongside or without a top-level `ospf`
block. A single VRF-aware `ospf` plugin process serves the default instance and every
configured named instance, isolating each instance's OSPFv2 RFC 6549 engines, OSPFv3
RFC 5838 address-family engines, LSDBs, SPF calculations, Loc-RIB routing table (1000 to
1999, including forked `route-install` RPC delivery), per-table redistribution with
`filter export`, conditional `default-information originate` Loc-RIB watcher, single-hop
BFD sessions, Graceful Restart storage keys, and `vrffollow` VRF-device recovery.
Overlapping interface addresses, prefixes, areas, and RFC 6549 Instance IDs across
instances stay isolated.
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- grouping ospf-config, augment /network-instance:network/network-instance:instance -->
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime, vrfOSPF -->

```ze
bfd {
    enabled true;
}
interface {
    backend kernel;
    ethernet branch {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv4 {
                address [ 192.0.2.1/24 ];
            }
            ipv6 {
                address [ 2001:db8:1::1/64 ];
            }
        }
    }
}
network {
    instance red {
        table 1001;
        interface [ branch ];
        static {
            route 198.51.100.0/24 {
                blackhole { }
            }
        }
        ospf {
            areas {
                area 0.0.0.0 { }
            }
            interfaces {
                interface branch {
                    area 0.0.0.0;
                    network-type point-to-point;
                    bfd {
                        enabled true;
                    }
                }
            }
            address-family {
                ipv6 {
                    areas {
                        area 0.0.0.0 { }
                    }
                    interfaces {
                        interface branch {
                            area 0.0.0.0;
                            network-type point-to-point;
                            bfd {
                                enabled true;
                            }
                        }
                    }
                }
            }
        }
        redistribute {
            destination ospf {
                import static { }
            }
        }
    }
}
```

When `router-id` is omitted inside a named instance, OSPF derives it strictly from the
interfaces belonging to that instance (never from the default instance or another VRF),
falling back to that instance's candidate configured member addresses during offline
validation before the kernel VRF exists. Adding `bfd { }` (or `bfd { profile <name>; }`,
referencing a profile under top-level `bfd { profile ... }`) on an OSPF interface inside
`red` automatically opens the single-hop BFD session in `red` with no extra leaf on the
OSPF interface (`enabled` defaults to `true` when the `bfd` container is present;
top-level `bfd { enabled true; }` still enables the BFD component).
<!-- source: internal/component/bfd/client/ospf/yang/ze-bfd-ospf-conf.yang -- grouping ospf-bfd-config -->
<!-- source: internal/plugins/ospf/instance_config.go -- instanceRouterIDSource, parseInstanceOSPFSection -->
<!-- source: internal/plugins/ospf/bfd_client.go -- bfdRequestForNeighbor -->
<!-- source: internal/plugins/ospf/bfd_client_v6.go -- bfdRequestForNeighborV6 -->

Prefix any OSPF operational command with `network instance <name>` to inspect or reset
that instance alone:

```text
show network instance red ospf
show network instance red ospf neighbor
show network instance red ospf ipv6 neighbor
show network instance red ospf database
show network instance red ospf interface
show network instance red rib ospf
clear network instance red ospf neighbor all
clear network instance red ospf counters
request network instance red ospf graceful-restart
```
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime.executeCommand -->
<!-- source: internal/plugins/ospf/register.go -- commandDecls -->

Every `ze_ospf_*` Prometheus metric carries a `network_instance` label (`default` for
the default instance, or the named instance verbatim), and retiring a named instance on
reload deletes its gauge label cells.
<!-- source: internal/plugins/ospf/instance.go -- metricInstanceLabel, deleteInstanceGauges -->
<!-- source: internal/plugins/ospf/transport/metrics.go -- newTransportMetrics -->
<!-- source: internal/plugins/ospf/v3/transport/metrics.go -- newTransportMetrics -->

Inside a named network instance, Ze refuses interfaces that do not belong to the
instance (or name a VRF master device), schema-omits `filter import` (per-instance
`filter export` is supported), and refuses default-instance-only extensions at commit,
reload, and `ze config validate`, naming the full `network instance <name> ospf ...`
path and exact `delete` fix: `segment-routing` (OSPFv2 and OSPFv3), `fast-reroute { mode
ti-lfa; }` (base `mode lfa` is accepted), `opaque`, `extended-prefix`, `extended-link`,
`router-address`, `router-information`, `traffic-engineering`, `ldp-sync` (OSPFv2 and
OSPFv3), and OSPFv3 `ipsec`.
<!-- source: internal/plugins/ospf/instance_config.go -- refuseInstanceDefaultOnlyFeatures -->
<!-- source: internal/plugins/ospf/register_interface_use.go -- instanceInterfaceUseValues -->

The runtime can be reset without reconfiguring via `clear ospf process all` (tear down every adjacency and re-run SPF), `clear ospf neighbor all` (re-form every adjacency; `clear ospf neighbor` and `clear ospf process` alone are refused, because everything is never the default), and `clear ospf counters` (reset the SPF-run log). The neighbor and database views are also available in the web UI at `/ospf` and `/ospf/database`, with live updates over SSE.

The terminal lab adds area 0 and `frr0` to an already-running Ze router.
It follows the FRR neighbor to Full, finds that router's Router-LSA, and
checks the route to `10.255.1.2/32`. The interface also runs BFD, with a packet
every 100 ms and a multiplier of 3. The lab then makes FRR go silent while the
link stays up. BFD declares the neighbor down in under a second, where the
default dead interval would take up to 40. This counter records it:
`show metrics label interface frr0 | limit name ze_ospf_bfd_session_down_total`.
When FRR answers again, the adjacency, the BFD session and the route return in
the same process.

When a neighbor never forms, compare the timers with
`show ospf interface | recursive`. Ze rejects a Hello whose interval differs,
and counts it in
`show metrics label interface frr0 label reason hello-interval | limit name ze_ospf_packets_dropped_total`.
<!-- source: internal/le/site/terminaldemo/validate_topic_ospf.go -- checkTopicOSPF -->

### Demo: Lose a silent neighbour in under a second

Open Shortest Path First (OSPF) lets routers share information about their links. We’ll make one router go silent and see Bidirectional Forwarding Detection (BFD) remove its route in under a second, not 40.

[Download the asciicast recording](../../../../assets/demos/ospf-adjacency.cast?v=b26cb8817e) · [Plain-text transcript](../../../../assets/demos/ospf-adjacency.txt?v=dd65297893)

Recorded with Ze dev-26.52.70 in a Linux namespace lab using Ze recorder. Duration: 2 minutes 33 seconds.

```console
OSPF live adjacency, with BFD detecting a silent neighbour

Lab: Ze on frr0, FRR neighbor 172.29.0.2 and loopback 10.255.1.2/32.
$ ze-demo card topic-ospf overview
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze cli -c 'show ospf neighbor | no-more'

Load: area 0, the broadcast interface and its BFD session in one SSH candidate.
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/ospf/1-area.conf
ze# show | compare
ze# load file absolute merge topics/ospf/2-interface.conf
ze# show | compare
ze# load file absolute merge topics/ospf/3-bfd.conf
ze# show | compare
ze# commit now

Proof: the neighbor is Full with BFD up, and its Router-LSA and loopback route are present.
$ ze-demo card topic-ospf proof
$ ze cli -c 'show ospf neighbor | recursive | no-more'
$ ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'
$ ze cli -c 'show ospf database | limit type router | no-more'
$ ze cli -c 'show rib ospf | no-more'

Failure: FRR goes silent while the link stays up; BFD declares the neighbor down and the route leaves.
$ ze-demo card topic-ospf failure
$ ze-demo run showcase-lab control frr silence
$ ze cli -c 'show ospf neighbor | recursive | no-more'
$ ze cli -c 'show metrics label interface frr0 | limit name ze_ospf_bfd_session_down_total | no-more'
$ ze cli -c 'show ospf interface | recursive | no-more'
$ ze cli -c 'show rib ospf | no-more'

Fix: FRR answers again; require the same observations and print the unchanged shown PID.
$ ze-demo card topic-ospf fix
$ ze-demo run showcase-lab control frr answer
$ ze cli -c 'show ospf neighbor | recursive | no-more'
$ ze cli -c 'show bfd | limit address 172.29.0.2 | no-more'
$ ze cli -c 'show rib ospf | no-more'
$ cat /src/tmp/terminal-demos/state/showcase-lab/ze.pid
$ ze-demo card topic-ospf recap
```

<!-- source: internal/plugins/ospf/clear.go -- clearProcess/clearNeighbors/clearCounters -->
<!-- source: internal/component/web/handler_ospf.go -- OSPF neighbor/database web views -->
<!-- source: internal/plugins/ospf/spf/computer.go -- SPFSnapshot -->
<!-- source: internal/plugins/ospf/spf/computer.go -- Routes -->
<!-- source: internal/plugins/ospf/spf/interarea.go -- BorderRouterSnapshot -->


## Related tasks

- [Redistribute routes](https://ze-software.net/release/master/guides/redistribution/) — Choose which sources feed another protocol.
- [Track reachability](https://ze-software.net/release/master/guides/bfd/) — Choose BFD timers and check the session.
- [Apply route policy](https://ze-software.net/release/master/guides/route-policy/) — Filter routes before they enter the system RIB.


## Feature overview

- [OSPFv2 / OSPFv3](https://ze-software.net/release/master/features/#feature-ospf) — Exchange link-state routes with IPv4 and IPv6 neighbours.


## Implementation evidence

- [OSPF](https://ze-software.net/release/master/reference/feature-status/#feature-ospf) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
