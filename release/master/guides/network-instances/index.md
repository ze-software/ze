# Network Instances

A network instance, also called a VRF, is a set of interfaces with a routing table of its
own. A packet that arrives on an interface of the instance follows the routes of that
instance, and no others. So two customers on one router stay apart, and both can use the
same addresses.

Every router has the instance `default`. You do not configure it, and every interface that
no instance lists is in it. All seven remote management services (SSH, web, looking glass,
gRPC, gNMI, MCP, and Prometheus) can listen in named network instances, outbound
management clients (RADIUS, TACACS+, NTP, syslog, `system name-server`, `system irr`,
`dns-resolver forward`, RPKI `cache-server`, and BMP sender `collector`) bind to named
instances via `network-instance`, BFD can run sessions in another instance, and static
routes, IS-IS, OSPF, and unicast BGP can run inside named instances. Default-only services
(REST, `bus hub`, `as112`, `geodns`, `dns-resolver` listeners, `l2tp`, BMP receiver, DHCP,
and TFTP) still run in `default`.

Network instances run on Linux with the `kernel` backend, and on VPP with `interface backend vpp` (`ze_vpp`).
<!-- source: internal/core/networkinstance/registry.go -- NewRegistry, DefaultName -->
<!-- source: internal/plugins/networkinstance/validate.go -- validateNetworkInstanceTree, systemRefusal -->
<!-- source: internal/plugins/networkinstance/dataplane.go -- networkInstanceDataPlane -->

## Separate two networks

This example puts one network card in each of two instances. Use cards that do not carry
your own connection to the router.

```ze
interface {
    backend kernel
    ethernet site-a {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv4 {
                address [ 192.0.2.1/24 ]
            }
        }
    }
    ethernet site-b {
        mac { match 00:00:5e:00:53:02; }
        unit 0 {
            ipv4 {
                address [ 198.51.100.1/24 ]
            }
        }
    }
}
network {
    instance red {
        table 1001
        interface [ site-a ]
    }
    instance blue {
        table 1002
        interface [ site-b ]
    }
}
```

| Setting | What to write |
|---------|---------------|
| the name, `red` | 1 to 15 characters. Not `default`, `all`, `lo` or the name of an interface, because Ze makes a Linux device with this name |
| `table` | A number from 1000 to 1999 that no other instance uses. It is the Linux routing table of the instance |
| `interface` | Interfaces of this configuration. Write a VLAN unit as `site-a.100`. An interface can be in one instance only. `site-a` does not include its VLAN units: list each unit that has to be in the instance |
| `static` | The [static routes](../static-routes/index.md#routes-in-a-network-instance) of the instance |
| `isis` | [IS-IS](../isis/index.md#is-is-in-a-network-instance) (Level 1 and Level 2, IPv4 and IPv6) inside the instance |
| `ospf` | [OSPF](../ospf/index.md#ospf-in-a-network-instance) (OSPFv2 and OSPFv3, including single-hop BFD) inside the instance |
| `bgp` | Unicast [BGP](#bgp-in-a-network-instance) (`ipv4/unicast` and `ipv6/unicast`, filters, AIGP, TCP-MD5, GTSM, CoPP, BFD, and Graceful Restart) inside the instance |
| `route-distinguisher` | Unique RFC 4364 [Route Distinguisher](#l3vpn-pe-in-a-network-instance) for L3VPN PE VRFs (`ze_bgp` builds) |
| `route-target` | L3VPN [Route Target](#l3vpn-pe-in-a-network-instance) policy (`import`, `export`, `both`, `allow-ce`) connecting this instance to backbone `ipv4/mpls-vpn` and `ipv6/mpls-vpn` (`ze_bgp` builds) |
| `redistribute` | The [redistribution rules](../redistribution/index.md#rules-in-a-network-instance) of the instance, such as `destination bgp { import static; }`, `destination ospf { import kernel; }`, or `destination isis { import static; }` |
| `import` | Cross-instance [route leaking](#cross-instance-route-leaking), such as `from default { ipv4 { filters [ ALLOW ]; final deny; } }` |

After the commit, a host on `site-a` reaches `192.0.2.1`, and cannot reach the network on
`site-b`. A packet to a network that `red` has no route for gets the answer "unreachable". It
never takes a route of the default instance.

If the card of an interface is missing, the commit succeeds, and the interface joins its
instance when the card appears.
<!-- source: internal/plugins/networkinstance/yang/ze-network-instance-conf.yang -- container network, list instance -->
<!-- source: internal/core/networkinstance/validate.go -- ValidateName, ValidateTableID, ValidateInterfaceCollisions, UnassignedInterfaces -->
<!-- source: internal/component/iface/instance_place.go -- placeInterfaces, instancePlacer.joinMembers -->
<!-- source: internal/component/iface/instance_owed.go -- memberKeeper, placeArrivals -->

To connect two instances inside the router, see
[Join two network instances](../configuration-model/index.md#join-two-network-instances).

## BGP in a network instance

Configure a `bgp` block inside any named instance to run isolated unicast BGP sessions
(`ipv4/unicast` and `ipv6/unicast`) in that instance's Linux VRF device and routing table.
Two instances can use the same local address, neighbor address, peer name, and prefixes
without crossing routes.

```ze
interface {
    backend kernel;
    ethernet site-a {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv4 {
                address [ 192.0.2.1/24 ];
            }
        }
    }
    ethernet site-b {
        mac { match 00:00:5e:00:53:02; }
        unit 0 {
            ipv4 {
                address [ 192.0.2.1/24 ];
            }
        }
    }
}
network {
    instance red {
        table 1001;
        interface [ site-a ];
        static {
            route 203.0.113.0/24 {
                blackhole { }
            }
        }
        bgp {
            router-id 192.0.2.1;
            session {
                asn {
                    local 65000;
                }
            }
            peer customer-a {
                connection {
                    local { ip 192.0.2.1; }
                    remote { ip 192.0.2.2; }
                }
                session {
                    asn { remote 65010; }
                    family {
                        ipv4/unicast {
                            prefix { maximum 1000; }
                        }
                    }
                }
                filter {
                    import { final accept; }
                    export { final accept; }
                }
            }
        }
        redistribute {
            destination bgp {
                import static;
            }
        }
    }
    instance blue {
        table 1002;
        interface [ site-b ];
        bgp {
            router-id 192.0.2.1;
            session {
                asn {
                    local 65100;
                }
            }
            peer customer-b {
                connection {
                    local { ip 192.0.2.1; }
                    remote { ip 192.0.2.2; }
                }
                session {
                    asn { remote 65020; }
                    family {
                        ipv4/unicast {
                            prefix { maximum 1000; }
                        }
                    }
                }
                filter {
                    import { final accept; }
                    export { final accept; }
                }
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- grouping bgp-instance-config -->
<!-- source: internal/component/bgp/reactor/instance.go -- instanceBGPConfig, peerKey, listenerKey -->
<!-- source: internal/component/bgp/plugins/rib/rib_vrf_runtime.go -- ribPlugin -->

Write `router-id` and `local` AS inside each instance's `bgp` block. Nothing is inherited
from a top-level `bgp` block, and a router can run BGP in named instances with no
top-level `bgp` block at all. Global `policy`, `bfd`, and `pki` definitions are shared
and referenced by name.

- **Single-process BGP plugins:** Each built-in BGP plugin (`bgp`, `bgp-rib`, `bgp-rpki`,
  `bgp-filter-irr`, `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`,
  `bgp-filter-community`, `bgp-filter-path-asn`, `bgp-filter-family`, `bgp-rpki-decorator`,
  `bgp-aigp`, and the capability plugins) serves all configured instances from one process.
  `bgp-rpki` shares one VRP/ASPA cache across VRFs and `bgp-filter-irr` shares one compiled
  dataset cache.
- **Route server and route reflector:** `bgp-rs` and `bgp-rr` relay a route only to peers of
  the instance that received it. To name a peer or a group of `red` in a `bus` `to` or `from`
  list, write `/network/instance/red/bgp/peer/<name>` or `/network/instance/red/bgp/group/<name>`.
  The short form `/bgp/peer/<name>` names a peer of the default instance.
- **Long-lived stale routes:** `session { advertise-llgr-stale enable; }` works on a peer or a
  group of an instance, and applies to that instance alone. See
  [Graceful Restart](../graceful-restart/index.md#stale-routes-toward-a-neighbor-without-llgr).
- **Session protection and liveness:** TCP-MD5, GTSM (`ze_gtsm` and per-table `RTAX_HOPLIMIT`
  host routes), CoPP (`ze_copp` per-VRF neighbor sets), and BFD (including strict mode)
  isolate each instance on its own VRF device.
- **Redistribution, local addresses, and Graceful Restart:** Per-instance `redistribute`
  rules accept `destination bgp` whenever that instance configures `bgp`, and `import connected`
  auto-loads `connected` without a separate `connected` block. Commits that delete a bound
  local address are refused naming the instance and peer, while runtime address loss holds
  only that instance's peer dormant. Planned restarts store per-table deadlines in the `ZGR3`
  restart marker so each instance advertises its own Forwarding State bits. The Restart
  State bit is one fact of the router: every peer of every instance gets it after a restart.
- **Default-only refusals:** Inside an instance `bgp` block, Ze refuses non-unicast families (`l2vpn/evpn`, `ipv4/mpls-vpn`, `ipv6/mpls-vpn`, FlowSpec, and others). It also refuses default-only plugins (`bmp`, `ls-export`, `epe`, `healthcheck`, `watchdog`), router-global `as-notation`, and unpinned external plugins. Each refusal names the exact `delete` command that fixes the configuration. Backbone `ipv4/mpls-vpn` and `ipv6/mpls-vpn` sessions run in `default` and connect to instances through [L3VPN PE configuration](#l3vpn-pe-in-a-network-instance).
<!-- source: internal/component/bgp/config/instance_validate.go -- validateInstanceBGPBlocks, checkInstanceBGPFamilies, checkInstanceBGPPlugins -->
<!-- source: internal/component/bgp/config/local_address_removed.go -- verifyLocalAddressKept -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSectionResult -->
<!-- source: internal/component/plugin/busgraph/delivery_graph.go -- InstanceBusPath -->
<!-- source: internal/component/bgp/plugins/gr/gr_advertise_stale.go -- advertiseStaleSettings, enabledFor -->
<!-- source: internal/component/config/storage/restart_record.go -- restartTableSlot, restartMarkerRecord.encode -->
<!-- source: internal/component/gtsm/instance.go -- SetPeersForInstance, FilterTablesForInstances -->
<!-- source: internal/plugins/copp/translate.go -- translatePolicy -->
<!-- source: internal/component/bgp/reactor/peer_bfd.go -- bfdRequestFor -->

## L3VPN PE in a network instance

A named network instance acts as an RFC 4364 and RFC 4659 Layer 3 VPN Provider
Edge (PE) when BGP is compiled in (`ze_bgp`). Configure `route-distinguisher`
and `route-target` on the customer instance, configure `ipv4/mpls-vpn` and
`ipv6/mpls-vpn` on backbone peers in `bgp`, and configure `ldp` (or labeled MPLS
underlay routes) in `default`.
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- augment /network-instance:network/network-instance:instance -->

```ze
interface {
    backend kernel
    ethernet core {
        mac { match 00:00:5e:00:53:03; }
        unit 0 {
            mpls {
                enabled true
            }
            ipv4 {
                address [ 192.0.2.1/24 ]
            }
        }
    }
    ethernet site-a {
        mac { match 00:00:5e:00:53:01; }
        unit 0 {
            ipv4 {
                address [ 10.10.0.1/24 ]
            }
            ipv6 {
                address [ 2001:db8:10::1/64 ]
            }
        }
    }
}
ldp {
    lsr-id 192.0.2.1
    transport-address 192.0.2.1
    interfaces core
}
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
    peer remote-pe {
        connection {
            local { ip 192.0.2.1 }
            remote { ip 192.0.2.2 }
        }
        session {
            asn { remote 65000 }
            family {
                ipv4/mpls-vpn {
                    prefix { maximum 1000 }
                }
                ipv6/mpls-vpn {
                    prefix { maximum 1000 }
                }
            }
        }
        filter {
            import { final accept }
            export { final accept }
        }
    }
}
network {
    instance cust-a {
        table 1001
        interface [ site-a ]
        route-distinguisher 65000:10
        route-target {
            both [ 65000:10 ]
        }
        bgp {
            router-id 10.10.0.1
            session {
                asn {
                    local 65000
                }
            }
            peer ce-a {
                connection {
                    local { ip 10.10.0.1 }
                    remote { ip 10.10.0.2 }
                }
                session {
                    asn { remote 65010 }
                    family {
                        ipv4/unicast {
                            prefix { maximum 1000 }
                        }
                        ipv6/unicast {
                            prefix { maximum 1000 }
                        }
                    }
                }
                filter {
                    import { final accept }
                    export { final accept }
                }
            }
        }
    }
}
```
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- augment /network-instance:network/network-instance:instance -->
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- typedef route-target, grouping route-target-policy -->

- **`route-distinguisher`:** Accepts RFC 4364 Type 0, Type 1, and Type 2 formats
  (`<asn>:<n>`, `<asdot>:<n>`, or `<ipv4>:<n>`). Each exporting instance must
  configure a unique `route-distinguisher`.
- **`route-target` (`import`, `export`, `both`, `allow-ce`):** `both` expands
  into canonical `import` and `export` lists on load, `ze config fmt`, and
  commit so later single-direction edits preserve the other direction.
- **CE BGP versus non-BGP customer VRFs:** An instance with a `bgp` block
  exchanges customer routes with CE peers. Its routes share their
  stored attributes with the VPN routes of `default`. By default, Ze strips all CE Route
  Targets before it attaches `export` Route Targets (RFC 4364 Section 4.3.1).
  List permitted targets under `allow-ce` to keep matching CE Route Targets and
  drop unauthorized routes. Customer instances without `bgp` export connected,
  static, OSPF, and IS-IS routes from the VRF Loc-RIB. They install imported
  VPN routes back into that table and block re-export loops.
- **Limit of a VRF with a `bgp` block:** Ze exports only the routes that the BGP
  of the VRF selected. The subnet between the PE and the CE, and the static, OSPF,
  and IS-IS routes of the VRF, reach no other site or VRF unless the CE announces
  them, and a `redistribute` rule for `destination bgp` sends them to the BGP
  peers of the VRF only.
- **Same-PE and MPLS backbone forwarding:** Matching `export` and `import` Route
  Targets between two local instances install direct cross-VRF routes
  (`NextHopTableID`). Local cross-VRF routes carry no MPLS label (RFC 4364
  Section 4.3.6). For remote PE routes, `bgp-rib` allocates one `OpPop` MPLS
  label per `(VRF, AF)` (`100000..1048575`, `mplsfib.SourceL3VPN`). It installs
  both pop routes through `ze-plugin:mpls-fib-apply` before it originates VPNv4
  or VPNv6 routes. It also unmaps RFC 4659 Section 3.2.1.2 `::ffff:a.b.c.d` next
  hops so `sysrib` stacks `[transport, vpn]` labels.
<!-- source: internal/component/config/route_target_both.go -- ExpandRouteTargetBoth -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_pe.go -- l3vpnPEController, vpnLocRIBInstance -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_config.go -- parseL3VPNPluginConfig -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_export.go -- overrideEntryExtCommunities, sanitizeCEExtCommunities -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_import.go -- vpnImportStore, applyDefaultVPNBestSnapshot -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_nonbgp.go -- ensureNonBGPVRF, applyNonBGPRouteBatch, processNonBGPLocChange -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_pe.go -- captureL3VPNSnapshotLocked, startL3VPN -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_label.go -- l3vpnLabelAllocator, EnsureVRFLabels -->
<!-- source: internal/component/sysrib/nhresolver.go -- unmapNextHop, ResolveWithTransport -->

Inspect configured RD and RT values, installed MPLS pop entries, and label
allocation health with three commands:

| Command | What to check |
|---------|---------------|
| `show network instance` | Shows `route-distinguisher`, `route-target-import`, `route-target-export`, and `route-target-allow-ce` on each configured row |
| `show mpls forwarding` | Lists the active per-`(VRF, AF)` `pop` entries in Linux `l3mdev` or VPP MPLS table `0` |
| `show doctor` | Reports `doctor-bgp-l3vpn-label` if `fib dummy` is active, labels are exhausted, or the dataplane rejects an `OpPop` install |
<!-- source: internal/plugins/networkinstance/cmd_show.go -- showNetworkInstanceRow, buildNetworkInstanceRow -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_doctor.go -- codeDoctorBGPL3VPNLabel, checkL3VPNLabelWriter -->

## See the instances

| Command | What it shows |
|---------|---------------|
| `show network instance` | Each instance with its table, its state and its interfaces |
| `show network instance red` | One instance |
| `show interface \| limit type vrf` | The Linux device of each instance |
| `show rib connected` | The connected networks. The column `table` has the name of the instance |
| `show rib static \| limit table red` | The static routes of the instance |
| `show rib \| limit table red` | All the routes in the table of the instance |
| `show doctor` | An interface that is not in its instance, and other faults, each with the command that repairs it |

### Run a command in one instance

Put `network instance <name>` after the first word of a command to get the answer of that
instance alone:

| Command | What it shows |
|---------|---------------|
| `show network instance red rib` | The routes in the table of `red` |
| `show network instance red rib connected` | The connected networks of `red` |
| `show network instance red rib static` | The static routes of `red`, also those Ze could not install |
| `show network instance red rib isis` | The IS-IS-computed routes of `red` |
| `show network instance red isis` (`neighbor`, `database`, `interface`, `hostname`, `spf-log`) | IS-IS state of `red` alone |
| `clear network instance red isis adjacency all` / `counters` | Clear IS-IS adjacencies or SPF-log counters of `red` alone |
| `show network instance red rib ospf` | The OSPF-computed routes of `red` |
| `show network instance red ospf` (`neighbor`, `interface`, `database`, `instance`, `spf`, `graceful-restart`, `ipv6 ...`) | OSPFv2 and OSPFv3 state of `red` alone |
| `clear network instance red ospf neighbor all` / `process all` / `counters` | Clear OSPF adjacencies, process state, or SPF counters of `red` alone |
| `request network instance red ospf graceful-restart` | Prepare a planned OSPF graceful restart for `red` alone |
| `show network instance red rib bgp` | The BGP routes in the table of `red` |
| `show network instance red bgp` (`peer`, `rpki`, `irr`, `rs`, `rr`, `update-delay`) | BGP speaker, peer, RPKI, IRR, route-server, and route-reflector state of `red` alone |
| `clear network instance red bgp rib` (`in`, `out`, `advertised`) | Clear Adj-RIB-In, re-advertise Adj-RIB-Out, or withdraw advertised routes for peers in `red` alone |
| `request network instance red peer <sel>` (`teardown`, `notify`, `disable`, `enable`, `pause`, `resume`, `flush`) | Control a BGP peer in `red` alone (also `request network instance red bgp reset ...`) |
| `monitor network instance red bgp` / `monitor network instance red event` | Stream live BGP events for `red` alone |
| `update network instance red bgp peer <sel> prefix` / `update network instance red bgp config` | Refresh PeeringDB prefix limits or write running peers under `network instance red bgp` |
| `create network instance red bgp peer ...` / `delete network instance red bgp peer <sel>` | Add or remove a runtime BGP peer in `red` alone |
| `show network instance red rib rpf family ipv4/unicast address 192.0.2.1` | The route of `red` to that address |
| `show network instance red route` | The routes that Linux has in the table of `red`, whoever wrote them |
| `show network instance red route lookup 192.0.2.1` | The route that Linux uses in `red` for that address. An address with no route there is refused |
| `show network instance red mtu host 192.0.2.1` | The path MTU from `red` to that address. It needs `host`: the tunnels belong to the default instance |

The same command without the words answers as before. A command for one peer, such as
`request peer 192.0.2.1 teardown`, then looks only at the peers of `default`, so a peer
of `red` with the same address or another name does not count. Each command says whether it can
answer for one instance, and Ze refuses the others with the command to use in place. Tab
offers the instance names, and after a name only the commands that work there. To refuse
an instance to a user, see
[Commands for one network instance](../authorization/index.md#commands-for-one-network-instance).
<!-- source: internal/component/command/instance_line.go -- SplitInstance, AnswersInInstance -->
<!-- source: internal/component/mtu/cmd/instance.go -- refuseTunnelsInInstance -->
<!-- source: internal/component/plugin/dispatch/instance_command.go -- InstanceRefusal -->
<!-- source: internal/component/plugin/dispatch/command.go -- ResolveSinglePeer, peersOfCommandInstance -->
<!-- test: internal/component/plugin/server/resolve_peer_instance_test.go TestResolveSinglePeerStaysInTheCommandInstance -->
<!-- source: internal/component/sysrib/register.go -- commandDecls -->
<!-- source: internal/plugins/static/show_rib_provider.go -- routeManager.answerShowRIB -->
<!-- source: internal/component/iface/cmd/route_instance.go -- routeInstance -->

`show network instance red route` also lists the default routes with metric 4278198272.
Ze writes them so that a packet with no other route gets "unreachable".
<!-- source: internal/plugins/iface/netlink/route_instance_linux.go -- listInstanceRoutes -->
<!-- source: internal/core/iprule/iprule.go -- UnreachableDefaultMetric -->

### See the routes in other places

| Place | What it shows |
|-------|---------------|
| The **Routes** page of the web [Workbench](../web-interface/index.md#workbench-routes-page) | The routes of the instance that you choose |
| `ze interface network instance red routes`, in a shell of the router | The routes of `red`, also while Ze is stopped |
| The `routes` module of the [support archive](../production-diagnostics/index.md#support-archive) | The routes of every instance |
| `show ddos \| incidents` | `network-instance`, when the attacked address belongs to a named instance. See [an address in two instances](../ddos-mitigation/index.md#an-address-in-two-network-instances) |
<!-- source: internal/component/web/page_ip_routes.go -- HandleRoutesPage -->
<!-- source: internal/component/iface/cli/routes_instance.go -- cmdInstanceRoutes -->
<!-- source: internal/component/support/support.go -- collectRoutes -->
<!-- source: internal/plugins/ddos/observe/store.go -- incident -->

### Interfaces and state

On `backend kernel`, the interfaces of a named instance come from the Linux kernel, so an interface that did not join is not in the list; the state is `active`, or `failed` when the Linux device of the instance is missing or has another table. On `backend vpp`, `show network instance` reads live VPP FIB tables (`ip_table_dump`) and interface table bindings (`sw_interface_get_table`) via `showOnVPP`: a named instance is `active` when VPP holds both its IPv4 and IPv6 FIB tables, and `failed` if either table is missing.
<!-- source: internal/plugins/networkinstance/cmd_show.go -- instanceView.rows, showOnVPP, rowsOnVPP -->
<!-- source: internal/plugins/networkinstance/kernel.go -- newKernelInstances, kernelInstances.interfaces -->
<!-- source: internal/plugins/connected/show_rib_provider.go -- routeObserver.ribRows -->
<!-- source: internal/component/iface/doctor_instance.go -- checkInstances -->

If somebody deletes the Linux device of an instance, its interfaces fall back to the default
instance. Ze makes the device again and puts the interfaces back in the next commit that changes
something under `network` or `interface`, such as a new interface address. A commit that changes
nothing does not do it. To repair the instance without a change, use `ze request restart`.
While the device is gone, the Prometheus metric `ze_network_instance_state` shows `missing` for
the instance, so you can set an alert on it. See
[Network Instance Metrics](../monitoring/index.md#network-instance-metrics).
<!-- source: internal/component/iface/instance_metric.go -- instanceSubject -->

Ze refuses such a commit when it cannot read the VRF devices of Linux, or when a device that Ze
did not make has the name of the instance. The message has the command to use.
<!-- source: internal/component/iface/instance_validate.go -- lostInstance -->
<!-- source: internal/component/iface/instance_place.go -- foreignInstanceDevice -->

## What a commit that moves an interface does to its traffic

An interface moves when a commit adds it to an instance, takes it out, puts it in another
one, or changes the `table` of its instance.

- **The interface stops for a moment.** Ze removes its addresses, moves it, and adds them
  again. The VLAN units on the same card can stop with it. Addresses that somebody added by
  hand are lost.
- **A change of `table` stops every interface of the instance**, because Linux cannot change
  the table of the device. Ze makes the device again.
- **A [policy route](../policy-routing/index.md) on the interface drops packets during the commit.**
  These are the packets that a rule with `table` or `next-hop` matches. The old policy would
  send them by the wrong routes. The drop ends when the new policy is installed. If the
  commit fails, it ends when the interface is back and the old policy works again.
- **A policy on another interface keeps its packets, but can lose its next hop.** If the next
  hop is behind the interface that moves, the packets follow the ordinary routes of their own
  instance until Ze has written the route again.

A policy rule that matches all traffic also drops the packets for the router itself, so an SSH
or BFD session through that interface stops during the commit. ARP and IPv6 multicast still
pass. Move such an interface when a short loss is acceptable.
<!-- source: internal/component/iface/instance_operation.go -- registerInstanceRules -->
<!-- source: internal/component/iface/instance_moves.go -- instanceMoves, instancePlacer.planMoves -->
<!-- source: internal/component/iface/instance_place.go -- instancePlacer.plan, instancePlacer.run -->
<!-- source: internal/plugins/policyroute/hold.go -- heldTables, holdChain -->
<!-- source: internal/plugins/policyroute/hold_state.go -- policyState.hold, policyState.release -->

[Policy routing](../policy-routing/index.md#a-commit-that-moves-an-interface) has the details, and the
`ze show doctor` findings when a drop does not end.

## Live add, change, and deletion of an instance

You can add, modify, or delete a named network instance (and change its `table`) on a
running router through `commit` or `ze signal reload` without restarting Ze.

- **Non-disruptive guarantee:** Adding, modifying, or deleting a named instance leaves
  `default` and every surviving instance online—their BGP/IGP/BFD sessions, routes,
  management listeners, and unchanged top-level firewall tables (`ze_*`) stay intact with
  no table recreation or packet-counter reset.
- **Pre-teardown graceful drain:** When a commit deletes a named instance or changes its
  `table`, Ze first validates the entire candidate configuration. Once validated, Ze runs
  an instance-scoped graceful drain (`drain-on-shutdown`) for the removed or renumbered
  instances only: BGP advertises `GRACEFUL_SHUTDOWN` (`65535:0`, plus `LOCAL_PREF 0` to
  iBGP peers) before closing with Cease `Administrative Shutdown`, OSPF floods `MaxLinkMetric`,
  IS-IS sets the Overload bit, and BFD sends `AdminDown`. Protocols with `drain-on-shutdown`
  left at `0` complete immediately without waiting.
- **Ordered teardown before dataplane delete:** After the scoped drain, Ze closes any
  management or service listeners bound to the removed instance and withdraws its routes
  from `bgp-rib`, `connected`, `sysrib`, and the kernel or VPP FIB before deleting the
  Linux VRF device (restoring Linux local rule `0` when the last named instance leaves) or
  VPP IP table. Recreating the same instance name or `table` in a subsequent commit starts
  cleanly.
- **Repeatable scoped drain:** Live instance drains do not prevent later instance-scoped
  drains or the final whole-daemon stop drain on `SIGTERM` or `ze signal stop`. An
  operating-system stop signal that arrives mid-instance-drain preempts the instance wait
  and proceeds straight into daemon shutdown.
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->
<!-- source: cmd/ze/hub/listener_migrate.go -- listenerMigrator.closeRemovedInstanceListeners -->
<!-- source: internal/core/networkinstance/config.go -- RemovedOrTableChangedInstances -->
<!-- source: internal/component/plugin/server/drain.go -- Server.BeginInstanceDrain -->
<!-- source: pkg/plugin/sdk/sdk_drain.go -- drainWorker.admit -->
<!-- source: internal/component/bgp/reactor/drain.go -- Reactor.RunInstanceDrain -->
<!-- source: internal/component/bgp/reactor/instance.go -- Reactor.ConfigureInstance, Reactor.RemoveInstance -->
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime.drainTargetsFor, ospfRuntime.retireInstancesForTx -->
<!-- source: internal/plugins/isis/instance.go -- isisRuntime.drainEnginesFor, isisRuntime.retireInstancesForTx -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- fibVPP.delVPPRoute, fibVPP.retireTables -->
<!-- source: internal/plugins/firewall/nft/backend_linux.go -- backend.Apply -->

## Move the card you manage the router through

SSH, the web interface, the looking glass, gRPC, gNMI, MCP, and Prometheus can each listen
in a named network instance (REST stays in the default instance). When you put the card of
your own session in an instance, that session ends, because Linux moves the interface out
of the instance your connection came in on. You can log in through that card again if the
management service you use has a listener in the target instance:

```ze
set network instance red table 1001
set environment ssh enabled true
set environment ssh server mgmt ip 0.0.0.0
set environment ssh server mgmt port 22
set environment ssh server mgmt network-instance red
```

Keep the SSH listeners that you have in the default instance if you want local `ze` CLI
commands on the router to reach the daemon. If your config has no `environment ssh server`
entry, SSH listens on its default address, and the first entry that you write replaces it.
Then also write an entry for the default instance. On `interface backend vpp`, a listener in
a named instance requires `vpp lcp enabled true`, an empty `vpp lcp netns` (host namespace),
`fib kernel` enabled, and at least one enabled LCP-shadowed interface in that instance so LCP
mirrors its TAP/TUN shadow into a matching Linux VRF device. Also make sure that you have
another way in: a second card in the default instance, or the console. See
[Network instance of a listener](../configuration-model/index.md#network-instance-of-a-listener).
<!-- source: internal/component/ssh/listener_open.go -- openListener -->
<!-- source: internal/component/web/listener_open.go -- openListener -->

Ze refuses a plain `commit now` that moves the interface of your own SSH, web, or API
session, or that deletes, moves, or disables the management listener your session arrived
on, and tells you to use `commit confirmed` in an SSH or web session (automation clients
on REST, gRPC, gNMI, or MCP have no confirmed commit and are told to apply the change over
SSH, the web interface, another listener first, or the local console). Ze then goes back
to the old configuration by itself if you do not accept the new one in time:

```ze
set interface ethernet management mac match 00:00:5e:00:53:04
set network instance red table 1001
set network instance red interface management
```

```text
commit confirmed 120
```

1. Your session through `management` ends.
2. Within 120 seconds, log in as the same user by the other way.
3. Check the result with `show network instance`, then type `commit accept`.

If you do nothing, Ze restores the old configuration at the deadline. `management` is then back in
the default instance with its addresses, and you can log in through it as before. See
[Commit Confirmed](../config-editor/index.md#commit-confirmed).

The check cannot find the interface of every session. It also does not judge a file that you
apply with a reload, so use `commit confirmed` for this change every time.
<!-- source: internal/component/iface/instance_lockout.go -- refuseSessionInterfaceMove, sessionMoveRefusal -->
<!-- source: internal/core/sourceaccess/commit_guard.go -- CheckCommitLockout, CommitOrigin.ConfirmFix -->
<!-- source: internal/component/config/confirm/confirm.go -- Window -->

## What works in an instance

- IPv4 and IPv6 addresses, and the routes to the connected networks.
- A default route that Ze learns from an IPv6 router or from a PPPoE session. Ze does not use
  the DNS servers it learns there.
- [Static routes](../static-routes/index.md#routes-in-a-network-instance), in a `static` block of the
  instance.
- [IS-IS](../isis/index.md#is-is-in-a-network-instance) (Level 1 and Level 2, IPv4 and IPv6), in an
  `isis` block of the instance, with per-instance `redistribute` rules and `filter export`
  chains.
- [OSPF](../ospf/index.md#ospf-in-a-network-instance) (OSPFv2 and OSPFv3), in an `ospf` block of the
  instance, with per-instance `redistribute` rules, `filter export` chains, conditional
  `default-information originate`, single-hop BFD clients, and Graceful Restart.
- [BGP](#bgp-in-a-network-instance) (`ipv4/unicast` and `ipv6/unicast`), in a `bgp` block of
  the instance, with filters, AIGP, TCP-MD5, GTSM, CoPP, BFD, per-instance `redistribute`
  rules (including `import connected`), local-address lifecycle checks, `ZGR3` Graceful
  Restart, and single-process VRF-aware BGP plugins (`bgp-rib`, `bgp-adj-rib-in`, `bgp-rpki`,
  `bgp-filter-irr`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-filter-community`,
  `bgp-filter-path-asn`, `bgp-filter-family`, `bgp-rpki-decorator`, `bgp-aigp`, and
  capability plugins).
- [L3VPN PE](#l3vpn-pe-in-a-network-instance) (`route-distinguisher` and
  `route-target { import; export; both; allow-ce; }`) for CE BGP VRFs and
  non-BGP customer VRFs. Customer routes exchange with `ipv4/mpls-vpn` and
  `ipv6/mpls-vpn` peers in `default` or with local VRFs.
- [Policy routing](../policy-routing/index.md#interfaces-of-a-network-instance). A policy names the
  interfaces, its next hop is on a network of the same instance, or its action steers into
  another instance with `then { network-instance <name>; accept|continue; }`.
- [Firewall](../firewall/index.md#network-instances-and-enslaved-interfaces) rules in the single
  top-level `firewall { }` block matching `input-network-instance <name>`,
  `output-network-instance <name>`, or enslaved `input-interface`/`output-interface` (exact,
  `*` wildcard, and `@interface-group` via `meta sdifname` and positive-guard twin rules on
  Linux `kernel`, and stateless per-instance ACLs `ze/<table>/<chain>/<inst>` bound to
  member interfaces on `vpp`), plus automatic `ze_vrf_conntrack` zone isolation on `kernel`
  preserving stateful and LNS Surfprotect return paths across `policy route` and `next-table default`.
- [Static routes `next-table`](../static-routes/index.md#next-table-routes) pointing
  into another instance (`default` or a named instance).
- Cross-instance [route leaking](#cross-instance-route-leaking) (`import { from <instance> ... }`),
  plus per-instance `redistribute` importing `kernel` routes from that instance's own table.
- A [cross-connect](../configuration-model/index.md#join-two-network-instances) to another instance (`veth` on `kernel`, dedicated internal `pipe` pairs per port and per `vlan-id` unit on `vpp`; ports from distinct `cross-connect`s may join a VPP `bridge` domain with MAC learning, and unbridged `cross-connect` ports/VLANs get BVI-wrapped LCP TAPs for BGP and host listeners).
- A tunnel or WireGuard interface. The packets inside the tunnel belong to the instance, and
  the tunnel itself runs over the default instance (`fib vpp table-id` on VPP, `0` by default).
- A [BFD session](../bfd/index.md) with `network-instance red` (pinned sessions and BGP, OSPF, and static route clients).
- Management service listeners (`ssh`, `web`, `looking-glass`, `api-server grpc`, `gnmi`,
  `mcp`, and `telemetry prometheus`) with `network-instance red`, including per-instance
  self-signed web certificates (containing only the addresses of `red`), per-instance
  `allow-from`/`deny-from` source access lists, live move/close on reload, automatic VRF
  device recovery without a commit, and listen-variable instance preservation. See
  [Network instance of a listener](../configuration-model/index.md#network-instance-of-a-listener).
- Named-instance listeners and BGP over unbridged `cross-connect` ports/VLANs (`backend vpp`):
  this requires `vpp lcp enabled true`, empty `vpp lcp netns`, `fib kernel`, and an LCP-shadowed
  interface (`ethernet`, `dummy`, `tunnel`, `wireguard`, `bond`, or unbridged `cross-connect`
  port/VLAN unit) in the instance.
<!-- source: internal/core/selfcert/selfcert.go -- WebCertHostsInInstance, LoadOrGenerateCertInInstance -->
<!-- source: internal/component/config/mgmt_listener_resolve.go -- ResolveManagementServiceListeners -->
- Outbound management clients (`system authentication radius server`,
  `system authentication tacacs server`, `environment ntp server`,
  `system log syslog host`, `system name-server`, `system irr`,
  `service dns-resolver forward server`, `bgp rpki cache-server`, and
  `bgp bmp sender collector`) with `network-instance red` (omitted or `default`
  uses the default instance): each binds its outbound socket to the VRF device
  of `red` via `SO_BINDTODEVICE` without falling back to `default` when that
  device is absent. Local `source-address` values, link-local `%<iface>` target
  zones, and (`dns-resolver forward` only) `source-address listener` /
  `source-listener` must belong to that same `network-instance`. When the VRF
  device is absent or recreated, `vrffollow` tears down active NTP, RPKI, and
  BMP sender sessions, raises `doctor-listener-instance-device` while waiting,
  and wakes immediately on device return; remote syslog collectors buffer log
  lines in chronological order in `LogRing` (`SyslogPendingDevice` /
  `doctor-log-syslog-pending`) and flush on `vrffollow` wake; and RADIUS and
  TACACS+ count an absent VRF device as an unreachable server so failover across
  servers and instances keeps working.
<!-- source: internal/component/config/source_address.go -- SourceAddressRegistration.SupportsNetworkInstance, ResolveListenerSourceInInstance -->
<!-- source: internal/core/vrffollow/report.go -- ReportWaiting, CodeListenerInstanceDevice -->
<!-- source: internal/core/slogutil/syslog.go -- SyslogPendingDevice, syslogDispatcher.wakeInstance -->
<!-- source: cmd/ze/hub/log_syslog_pending.go -- syncSyslogPendingReports -->
<!-- source: internal/plugins/ntp/vrf_follow.go -- syncWorker.vrfQueryContext -->
<!-- source: internal/component/bgp/plugins/rpki/vrf_follow.go -- startVRFFollower -->
<!-- source: internal/component/bgp/plugins/bmp/vrf_follow.go -- reconcileVRFFollower -->
- An external plugin or ExaBGP script pinned to a declared instance through
  `bus { endpoint <name> { network-instance red; external { ... } } }`: the
  daemon delivers only `red` events (with `network-instance` omitted so
  unmodified scripts parse standard frames) and stamps inbound requests to
  `red`. The commands that answer for one instance, such as `show route` and
  `show network instance`, answer the script for `red` alone. Write
  `network-instance default` to hold a script to the default instance; without
  the setting it is not held to any. The `system-rib/best-change` event mixes the routes
  of all instances, so no pinned script receives it. A command about the whole router, such as
  `show interface` or `show config`, is not limited by the pin, so grant it only
  to a script that may read it. Built-in `internal` endpoints refuse `network-instance` because each
  built-in plugin serves all configured instances from one process.

```ze
network {
    instance red {
        table 1001
    }
}

bus {
    endpoint exabgp-red {
        network-instance red;
        external {
            run "ze exabgp plugin --family ipv4/unicast --encoder json /path/to/my-plugin.py";
        }
    }
}
```
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- leaf network-instance -->
<!-- source: internal/component/config/bus_validate.go -- ValidateBusConfig, parseSingleEndpointConfig -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- grouping bgp-instance-config -->
<!-- source: internal/component/iface/instance_route.go -- tableFor, InDefaultInstance -->
<!-- source: internal/component/iface/instance_config.go -- instanceMembers -->
<!-- source: internal/component/bfd/register_interface_use.go -- instanceSessionInterfaces -->

## Cross-instance route leaking

Two instances stay isolated until you explicitly leak routes between them or steer traffic with
`static ... next-table` or `policy route ... then { network-instance <name>; }`. Configure
cross-instance imports under `network { instance <name> { import { ... } } }` to leak into a named
instance, or under `network { import { ... } }` to leak into `default`:

```ze
policy {
    statement FROM-RED {
        rule red-range {
            when { prefix 198.51.100.0/24; }
            action accept;
        }
        default deny;
    }
    statement DEFAULT-V6 {
        rule shared-range {
            when { prefix 2001:db8:100::/48; }
            action accept;
        }
        default deny;
    }
}

network {
    import {
        from red {
            ipv4 {
                filters [ FROM-RED ];
                final deny;
            }
        }
    }
    instance red {
        table 1001;
        import {
            from default {
                ipv4;
                ipv6 {
                    filters [ DEFAULT-V6 ];
                    final deny;
                }
            }
        }
    }
}
```

- Routes in `default` and named instances carry per-family `ipv4` and `ipv6` import containers. An
  empty family container (`ipv4;`) imports all routes of that family without filtering; naming
  `filters` requires an explicit `final accept` or `final deny`.
- Cross-instance leaking is direct only (`source -> target`). Routes already leaked from one
  instance are never re-leaked into a third instance (`default -> red -> blue` is blocked).
- When both source and target run BGP, BGP-to-BGP leaking shares pooled BGP path attributes
  zero-copy inside `bgp-rib` and stamps the source table on the target Loc-RIB path. Non-BGP
  protocols (and BGP into instances without BGP) leak through the `redistribute` orchestrator as
  non-redistributable `vrf-leak` entries preserving source administrative distance.
- Naming an unknown instance or self-importing (`from red` inside `red`) is refused at validation
  and commit time.
<!-- source: internal/component/config/redistribute/yang/ze-instance-import-conf.yang -- grouping instance-import -->
<!-- source: internal/component/config/redistribute/instance_import.go -- ExtractInstanceImportRules -->
<!-- source: internal/plugins/redistribute/instance_import.go -- leakManager -->
<!-- source: internal/component/bgp/plugins/rib/rib_leak.go -- vrfLeakStore -->
<!-- source: internal/plugins/kernel/kernel.go -- applyConfiguredTables -->
<!-- source: internal/plugins/static/validate.go -- resolveAndValidateNextTables -->
<!-- source: internal/plugins/policyroute/placement.go -- placePolicies -->

## What runs in the default instance only

- Non-unicast BGP families (`l2vpn/evpn`, FlowSpec, labeled-unicast, BGP-LS, MVPN, RTC, MUP, VPLS, SR Policy). Backbone `ipv4/mpls-vpn` and `ipv6/mpls-vpn` sessions run in `default` and connect to named instances through `route-distinguisher` and `route-target`
- Default-only BGP plugins (`bmp`, `ls-export`, `epe`, `healthcheck`, `watchdog`) and router-global `bgp as-notation`
- LDP, RSVP-TE and VRRP
- IS-IS `filter import`, SRv6 locator publication (`locator-origin`), and BGP-LS export
- OSPF `filter import`, Segment Routing (`segment-routing` and `fast-reroute mode ti-lfa`), opaque consumers (`opaque`, `extended-prefix`, `extended-link`, `router-address`, `router-information`, `traffic-engineering`), `ldp-sync`, and OSPFv3 `ipsec`
- default-only services: the REST API, `bus hub`, `as112`, `geodns`, `dns-resolver` listeners
  (outbound `forward server` queries can bind a named instance), `l2tp`, the BMP receiver,
  DHCP, and TFTP (and loopback-bound listeners — `127.0.0.1`, `::1`, `web insecure true`, or
  `mcp` without `bind-remote true` — because Ze gives a VRF device no loopback address)
- other outbound clients without `network-instance`, such as `flow-export` collectors,
  `system peeringdb`, `system rir delegation-source`, `system update-check`, `system archive`,
  `policy address-group` URLs, `ddos flowtriq`, `container registry`, and `environment mcp oauth`
- IPsec, and the outer packets of a tunnel
- your own [`routing rule`](../policy-routing/index.md#standalone-routing-rules-routing-rule) entries.
  Use a policy route for an interface of an instance
- `firewall` `flowtable device`, `tproxy to-address`, and `firewall irr interface` bindings
  that name an interface or address of a named instance, plus kernel-only `system conntrack`
  under `firewall backend vpp` (VPP NAT44-ED supports both `default` and named instances)
- `show ping` and `show traceroute`: both send from the default instance and have no setting
  to choose another. Test from a host on the network of the instance
<!-- source: internal/core/networkinstance/interface_use.go -- InterfaceUse, ValidateInterfaceUses -->
<!-- source: internal/plugins/routingtable/rule_ranges.go -- checkInputInstances -->
<!-- source: internal/component/ping/cmd/ping.go -- openProbeConn -->
<!-- source: internal/component/traceroute/cmd/traceroute.go -- openProbeConn -->

## What Ze refuses

Each refusal names the setting, the reason and the command that corrects it.

| Refused | Why |
|---------|-----|
| An instance on a system that is not Linux | Ze makes kernel or VPP instances on Linux only |
| An instance on a kernel without `CONFIG_NET_VRF` (with `backend kernel`, or VPP LCP VRF mirroring) | The kernel cannot make the Linux VRF device. The kernel of Ze has it. On a Linux distribution it can be the module `vrf` |
| A commit that both introduces/holds a named instance and switches `interface backend` (`kernel` <-> `vpp`) | `place-interfaces` runs before the new backend loads; switch `interface backend` in its own commit first |
| A named-instance listener on `backend vpp` when `vpp lcp enabled` is false, `vpp lcp netns` is set, `fib kernel` is absent, or the instance has no LCP-shadowed interface (or its IP is only on a bridged `cross-connect` port) | Host sockets bind inside a mirrored Linux VRF device in Ze's host namespace (`delete <entry> network-instance`, or satisfy the missing prerequisite) |
| A `cross-connect` VLAN `qos-map`, a `bridge` containing both ends of one `cross-connect`, or BGP/host listeners over bridged or non-LCP `cross-connect` ports under `backend vpp` | `qos-map` on VPP `pipe` VLANs is unproven, bridging both ends of one `cross-connect` creates an L2 forwarding loop, and bridged/non-LCP ports have no host TAP shadow |
| Non-zero WireGuard `fwmark` under `backend vpp` | VPP selects the outer underlay table via `WireguardPeer.TableID` (`fib vpp table-id`) rather than Linux packet marks (`ze:backend "kernel"`) |
| `interface bridge ... stp true` under `backend vpp` | VPP bridge domains do not run IEEE 802.1D STP (`list bridge` supports `kernel` and `vpp`, refusing `stp true` on VPP) |
| `system conntrack`, `ct zone`, `connection-state`, or wrong-direction `network-instance` hooks (`input-network-instance` on `output`, `output-network-instance` on `forward`/`input`) under `firewall backend vpp` | VPP ACLs are stateless (`ACL_ACTION_API_PERMIT`/`DENY`) and `system conntrack` carries `ze:backend "kernel"` |
| A table outside 1000 to 1999 | Ze keeps these numbers for network instances, and other tables have other owners |
| A table in two instances | The two instances would share their routes |
| An interface in two instances | An interface belongs to one instance only |
| A service, default-instance BGP peer, or default-only protocol that uses an interface of a named instance, or an address that only such an interface has | It works in the default instance only, so nobody would reach it. Configure the peer inside `network { instance <name> { bgp { ... } } }` instead |
| An outbound management client (`RADIUS`, `TACACS+`, `NTP`, `syslog`, `system name-server`, `system irr`, `dns-resolver forward`, `RPKI cache-server`, or `BMP sender collector`) whose `source-address`, `%<iface>` link-local target zone, or `source-listener` belongs to a different `network-instance` | Every outbound connection must originate from and target interfaces within its own configured `network-instance` |
| A duplicate `route-distinguisher` across two instances, `route-target export` without `route-distinguisher`, malformed RD/RT syntax, or L3VPN settings on an instance missing `table` | Each exporting L3VPN VRF needs a unique `route-distinguisher`, a routing `table` in `1000..1999`, and valid RFC 4364 or RFC 4360 values. Each refusal prints the exact `set` fix |
| A non-unicast family (`l2vpn/evpn`, FlowSpec, `ipv4/mpls-vpn`, `ipv6/mpls-vpn`, and others), a default-only plugin (`bmp`, `ls-export`, `epe`, `healthcheck`, `watchdog`), router-global `as-notation`, or a missing `router-id` inside `network { instance <name> { bgp { ... } } }` | Named-instance BGP supports `ipv4/unicast`, `ipv6/unicast`, filters, AIGP, and VRF-capable plugins. It also requires its own `router-id`. Put `ipv4/mpls-vpn` and `ipv6/mpls-vpn` in top-level `bgp`, with `route-distinguisher` and `route-target` on the instance. Each refusal prints the exact `delete` or `set` fix |
| A commit that deletes an interface address bound by a BGP peer in that instance | The peer's local address would disappear from its instance. Remove the peer or change its `local ip` (both can happen in one commit) |
| A listener entry with `network-instance` for a default-only service (`bus hub`, `as112`, `geodns`, `dns-resolver`, `l2tp`, BMP receiver, REST), or a loopback-bound listener in a named instance (`127.0.0.1`, `::1`, `web insecure true`, or `mcp` without `bind-remote true`) | Only the seven VRF-capable management services (SSH, web, looking glass, gRPC, gNMI, MCP, Prometheus) can listen in a named instance, and Ze gives a VRF device no loopback address. See [Network instance of a listener](../configuration-model/index.md#network-instance-of-a-listener) |
| A commit that opens a management listener in an instance whose Linux device does not exist | Nobody could reach that listener |
| A static route that names an interface of another instance than its own | A route sends packets out of its own instance's interfaces only |
| A static route that names an instance as its interface, such as `next interface blue` | It would send packets into that instance without `next-table` handling. Use `next-table blue` to redirect the lookup cleanly (requires Ze's kernel on Linux), or join two instances with a [cross-connect](../configuration-model/index.md#join-two-network-instances) |
| A `redistribute` rule of an instance whose destination has no block in that instance | A rule gives routes only to a protocol that runs in the same instance. See [Rules in a network instance](../redistribution/index.md#rules-in-a-network-instance) |
| A `redistribute` rule of an instance that imports another source than `connected`, `static`, `kernel`, `isis`, `ospf`, `bgp`, `ebgp`, or `ibgp` | The other sources have routes in the default instance only |
| An `isis` circuit or `ospf` interface in a named instance naming an interface outside that instance, or a top-level `isis`/`ospf` block naming a VRF master device | IS-IS and OSPF open sockets strictly on interfaces belonging to their own instance |
| Default-only OSPF extensions (`segment-routing`, `fast-reroute mode ti-lfa`, `opaque`, `extended-prefix`, `extended-link`, `router-address`, `router-information`, `traffic-engineering`, `ldp-sync`, OSPFv3 `ipsec`) inside a named instance | MPLS label spaces, opaque consumers, LDP, and OSPFv3 XFRM IPsec stay in the default instance |
| `ipv4 dhcp` or `ipv6 dhcpv6` on an interface of the instance | The DHCP client works in the default instance only |
| A port of a bridge or a bond in an instance | Put the bridge or the bond in the instance |
| A `policy route` with `table` or `next-hop` that names no interface, or uses a pattern that matches an interface of an instance | It would send the packets of the instance by the routes of another one. Name the interfaces |
| A `sysctl` line that sets `net.ipv4.tcp_l3mdev_accept`, `udp_l3mdev_accept` or `raw_l3mdev_accept` to a value other than 0 | The services of the default instance would receive packets of the instance |
| A Linux device that already has the name of the instance, unless it is a VRF device with the same table and no alias | Ze did not make it. The message has the command that removes it |

A service that listens on `0.0.0.0` or `::` is accepted. It answers in the default instance,
or in the instance that its listener entry names.
For a listen address that only an interface of an instance has, `ze start` leaves out that
one listener and starts the others. See
[A listener entry that Ze refuses](../configuration-model/index.md#a-listener-entry-that-ze-refuses).
<!-- source: internal/core/networkinstance/validate.go -- ValidateTableID -->
<!-- source: internal/plugins/networkinstance/listener_address.go -- refuseListenerAddresses -->
<!-- source: internal/plugins/networkinstance/validate.go -- listenAddressUse -->
<!-- source: internal/core/networkinstance/interface_use.go -- instanceDeviceRefusal, deviceInInstanceRefusal -->
<!-- source: internal/plugins/iface/netlink/register_link_requirements_linux.go -- networkInstanceInUse -->
<!-- source: internal/component/iface/register_interface_use.go -- dhcpClientUses -->
<!-- source: internal/component/iface/instance_pairs.go -- verifyInstancePairs, refuseInstancePorts -->
<!-- source: internal/plugins/policyroute/placement.go -- checkNamedInterfaces -->
<!-- source: internal/component/iface/register_instance_sockets.go -- refuseOpenInstanceSockets -->
<!-- source: internal/component/iface/instance_place.go -- foreignInstanceDevice, foreignInstanceTable -->

Ze also keeps priorities and packet marks for the routing rules that it makes. Before you add
your own rules, read [Routing rule priorities](../policy-routing/index.md#routing-rule-priorities). That
table is the same with and without a network instance, except for the place of one rule.
<!-- source: internal/core/iprule/priorities.go -- RuleLayout -->

## A VRF device that you made by hand

Ze leaves a VRF device alone when somebody made it with a Linux command and no instance has its
name. Its interfaces count as interfaces of the default instance. A policy route or a
`routing rule` acts on their packets only when the table of the device has no route for them.
`ze show doctor` reports this.

To let Ze run it, configure an instance with the name of the device, the same table and all its
interfaces. Ze takes the device over if it has no alias. The features that run in the default
instance only then stop on those interfaces.
<!-- source: internal/component/iface/instance_place.go -- instancePlacer.plan -->
<!-- source: internal/component/iface/doctor_instance.go -- judgePolicies, judgeRules, configureForeign -->

## Check the configuration on another computer

`ze config validate` on a computer that is not Linux, such as a Mac, refuses a correct
instance too, because only a Linux router can apply it:

```text
network instance red: network instances need Linux
```

This is the last check of the `network` block. A mistake in a name, a table or a listed
interface that another feature uses is reported first. When you see this message, the
instance passed those checks. Some checks do not run after it, so other mistakes can remain,
such as an interface that the configuration does not have. Run the command on the router for
the full answer. The code of this refusal is `config-host-backend`: it is about the computer,
and not about the file.
<!-- source: internal/plugins/networkinstance/validate.go -- validateNetworkInstanceTree, systemRefusal, codeConfigOtherSystem -->
<!-- source: internal/component/config/validate_sections.go -- ValidateCustomSections -->


## Related tasks

- [Add a static route](https://ze-software.net/release/master/guides/static-routes/) — Set a destination and next hop.
- [Steer traffic](https://ze-software.net/release/master/guides/policy-routing/) — Select a routing table from packet fields.
- [Apply firewall rules](https://ze-software.net/release/master/guides/firewall/) — Match traffic and choose the action.
- [Bind a listener](https://ze-software.net/release/master/guides/configuration-model/#named-listeners) — Choose the addresses and ports Ze listens on.


## Feature overview

- [Network Instances (VRF)](https://ze-software.net/release/master/features/#feature-network-instances) — Keep several networks apart on one router, even when they use the same addresses.


## Implementation evidence

- [Network instances](https://ze-software.net/release/master/reference/feature-status/#feature-network-instance) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
