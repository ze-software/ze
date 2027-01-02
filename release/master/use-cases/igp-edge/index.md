# Campus and IGP edge (OSPF, IS-IS, BFD, and VRRP)

Deploy Ze as a campus or distribution router without BGP: pair OSPFv2 (with single-hop BFD fast failure detection) or dual-stack IS-IS with VRRPv3 first-hop redundancy and uplink interface tracking.

## Role and topology

```text
          Upstream core (FRR: OSPF+BFD or dual-stack IS-IS)
                         │ uplink (point-to-point)
                         ▼
   Ze Router A (VRRP prio 200) ─── access (VIP 172.30.0.100/24) ─── keepalived / Ze Router B (prio 100)
                                        │
                                  Access VLAN hosts
```

## Ze configuration: OSPFv2 with BFD

Both the top-level `bfd { enabled true; }` container and the per-interface `bfd` block under `ospf` are required so the BFD plugin starts and registers sessions (based on `test/interop/scenarios/ospf-bfd-frr/ze.conf`). The OSPF and IS-IS examples use the `uplink` interface that the VRRP example below declares:
<!-- source: internal/plugins/ospf/bfd_client.go -- checkBFDOptIns, engine.startBFDSession -->

```ze
bfd {
    enabled true;
    profile ospf-fast {
        desired-min-tx 300000;
        required-min-rx 300000;
        detect-multiplier 3;
    }
}

ospf {
    router-id 172.30.0.2;
    areas {
        area 0.0.0.0 {
            area-type normal;
        }
    }
    interfaces {
        interface uplink {
            area 0.0.0.0;
            network-type point-to-point;
            hello-interval 10;
            dead-interval 40;
            cost 10;
            bfd {
                profile ospf-fast;
            }
        }
        interface lo {
            area 0.0.0.0;
            passive true;
        }
    }
}
```

OSPF interfaces use the same `bfd { profile <name>; }` block as BGP peers and static routes, referencing a profile under top-level `bfd { profile ... }` whose `desired-min-tx` and `required-min-rx` intervals are in **microseconds**.
<!-- source: internal/component/bfd/client/ospf/yang/ze-bfd-ospf-conf.yang -- grouping ospf-bfd-config -->
<!-- source: internal/component/bfd/yang/ze-bfd-conf.yang -- desired-min-tx and required-min-rx -->

On Linux with the kernel data plane, the same `ospf {}` block (including single-hop BFD) can also run inside a named network instance (`network { instance <name> { ospf { ... } } }`), isolating adjacencies, link-state databases, BFD sessions, and routing tables per instance.
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- grouping ospf-config, augment /network-instance:network/network-instance:instance -->
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime, vrfOSPF -->

## Ze configuration: dual-stack IS-IS alternative

For IS-IS networks carrying IPv4 and IPv6 together on point-to-point links (based on `test/interop/scenarios/isis-dualstack-frr/ze.conf`):
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- circuit-type and address-family -->
<!-- source: internal/plugins/isis/config.go -- parseInterface -->

```ze
isis {
    net 49.0001.0000.0000.0000.0002.00;
    level l1-l2;
    hostname ze-ds;
    interfaces {
        interface uplink {
            metric 10;
            level l1-l2;
            circuit-type point-to-point;
            address-family ipv4-unicast {}
            address-family ipv6-unicast {}
        }
        interface lo {
            passive true;
            address-family ipv4-unicast {}
            address-family ipv6-unicast {}
        }
    }
}
```

On Linux with the kernel data plane, the same `isis {}` block can also run inside a named network instance (`network { instance <name> { isis { ... } } }`), isolating adjacencies, link-state databases, and routing tables per instance.
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- grouping isis-instance-config, augment /network-instance:network/network-instance:instance -->
<!-- source: internal/plugins/isis/instance.go -- isisRuntime, vrfISIS -->

## Ze configuration: VRRPv3 with uplink tracking

VRRPv3 runs on the access-facing interface and decrements priority by `150` if `uplink` goes down, triggering deterministic failover to the standby router (based on `test/interop/scenarios/vrrp-mastership-keepalived/ze.conf` and `docs/guide/vrrp.md`):
<!-- source: internal/plugins/vrrp/yang/ze-vrrp-conf.yang -- the vrrp group -->
<!-- source: internal/plugins/vrrp/instance.go -- instance.evaluateTracking -->
<!-- source: internal/plugins/vrrp/groups.go -- GroupSpec.EffectivePriority -->

```ze
interface {
    backend kernel;
    ethernet uplink {
        mac { match 00:00:5e:00:53:01; }
    }
    ethernet access {
        mac { match 00:00:5e:00:53:02; }
        unit 0 {
            ipv4 {
                address [ 172.30.0.2/24 ];
                vrrp {
                    group vip {
                        vrid 10;
                        virtual-address [ 172.30.0.100 ];
                        priority 200;
                        preempt true;
                        checksum rfc5798-compatible;
                        advertise-interval-milliseconds 1000;
                        track {
                            interface uplink {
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

## Adjacent peer configurations

`eth0` and `eth1` are the Linux names of the cards on the peer.

**FRR OSPFv2 + BFD (`test/interop/scenarios/ospf-bfd-frr/frr.conf`):**

```text
interface eth1
 ip ospf network point-to-point
 ip ospf area 0.0.0.0
 ip ospf bfd
!
interface lo
 ip ospf area 0.0.0.0
!
router ospf
 ospf router-id 172.30.0.3
 passive-interface lo
!
bfd
 profile ospf-fast
  transmit-interval 300
  receive-interval 300
  detect-multiplier 3
 !
!
```

**FRR dual-stack IS-IS (`test/interop/scenarios/isis-dualstack-frr/frr.conf`):**

```text
interface eth1
 ip router isis ZE
 ipv6 router isis ZE
 isis circuit-type level-1-2
 isis network point-to-point
!
interface lo
 ip router isis ZE
 ipv6 router isis ZE
 isis passive
!
router isis ZE
 net 49.0001.0000.0000.0000.0003.00
 is-type level-1-2
 metric-style wide
!
```

**keepalived 2.4.3 VRRPv3 standby (`test/interop/scenarios/vrrp-mastership-keepalived/keepalived.conf`):**

```text
global_defs {
    vrrp_garp_master_refresh 0
}

vrrp_instance VI_1 {
    state BACKUP
    interface eth0
    virtual_router_id 10
    priority 100
    advert_int 1
    version 3
    virtual_ipaddress {
        172.30.0.100/24
    }
}
```

## Verification commands

```text
show ospf neighbor | recursive
show rib ospf
show isis neighbor
show rib isis
show bfd
show vrrp
show vrrp | statistics
```

## Lab evidence

- **OSPF + BFD against FRR:** `INTEROP_SCENARIO=ospf-bfd-frr ./le test integration interop` (also `ospfv3-bfd-frr`, `ospf-multiarea-frr`, `ospf-lfa-frr`, `ospf-gr-frr`, and `ni-ospf-frr` inside a Linux VRF)
- **Dual-stack IS-IS against FRR:** `INTEROP_SCENARIO=isis-dualstack-frr ./le test integration interop` (also `isis-p2p-frr`, `isis-lan-dis-frr`, `isis-auth-frr`, and `ni-isis-frr` inside a Linux VRF)
- **BFD against FRR and BIRD:** `INTEROP_SCENARIO=bfd-frr ./le test integration interop` and `bfd-simple-password-bird`
- **VRRPv3 against keepalived:** `INTEROP_SCENARIO=vrrp-mastership-keepalived ./le test integration interop` and QEMU lab `./le test qemu vrrp-keepalived`

## Current limits

- **BFD is not wired to IS-IS yet:** Ze wires BFD session notifications to BGP, OSPF, and static routes; IS-IS does not yet consume BFD events.
- **Experimental status:** OSPF, IS-IS, BFD, and VRRP are all currently marked Experimental.
<!-- source: features/ospf.md -- the Level row -->
<!-- source: features/is-is.md -- the Level row -->
<!-- source: features/bfd-liveness-detection.md -- the Level row -->
<!-- source: features/vrrp.md -- the Level row -->
- **VRRP interoperability details:** On Linux `backend kernel`, VRRP requires `CAP_NET_RAW`, `CAP_NET_ADMIN`, and `net.ipv4.ip_forward=1` (on `backend vpp`, Ze uses VPP's `vrrp_plugin.so` for VRRPv3). Against keepalived on IPv4 VRRPv3, set `checksum rfc5798-compatible` in Ze and `version 3` in keepalived. `accept-mode` defaults to `false` (RFC 9568), so non-owner Active routers drop pings to the VIP unless `accept-mode true` is configured. `track` monitors interface operational state only (route and script tracking are not implemented).
<!-- source: internal/component/bgp/reactor/peer_bfd.go -- Peer.startBFDClient; internal/plugins/static/inject.go -- routeManager.setupBFDLocked -->
<!-- source: internal/plugins/vrrp/groups.go -- parseChecksumMode, GroupSpec.EffectiveAcceptMode -->
<!-- source: internal/plugins/vrrp/acceptfilter.go -- setAcceptFilter -->

## Related guides

- [OSPF guide](../../guides/ospf/)
- [IS-IS guide](../../guides/isis/)
- [BFD guide](../../guides/bfd/)
- [VRRP guide](../../guides/vrrp/)
