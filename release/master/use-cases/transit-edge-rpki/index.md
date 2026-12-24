# Transit Edge with RPKI

This example uses Ze at an Internet edge with two transit sessions, origin validation, explicit import policy, and local preference to select the preferred transit and its backup.

**RFC completion:** the [RPKI coverage page](../../quality/rfc-compliance/profiles/rpki/) shows which requirements have passed the recorded test checks for this use case.

## Topology

```text
                 Transit A AS 64496
                         |
                         |
                   Ze edge AS 64500
                         |
                         |
                 Transit B AS 64497
```

The two sessions may carry full tables or a constrained lab table. Size prefix limits and host resources for the intended route volume.

## Complete edge configuration

Save this two-transit example as `transit-edge.conf`. Transit A receives local
preference 200 and Transit B receives 100, so Transit A wins when both paths are
otherwise eligible. RPKI Invalid routes remain in Adj-RIB-In but cannot be selected
or exported.
<!-- source: internal/component/bgp/policychain/statement_ops.go -- parseStatementSetBlock -->
<!-- source: internal/component/bgp/plugins/rib/bestpath.go -- SelectBest -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- AdjRIBInManager.routeEligible -->

```ze
policy {
    reject-asn NO-TRANSIT {
        indirect [ 174 701 3356 ];
    }
    statement reject-asn-NO-TRANSIT {
        rule allow-clean {
            when { reject-asn NO-TRANSIT; }
            action continue;
        }
        default deny;
    }
    statement TRANSIT-A-PREF {
        rule pref {
            set { local-preference 200; }
            action continue;
        }
    }
    statement TRANSIT-B-PREF {
        rule pref {
            set { local-preference 100; }
            action continue;
        }
    }
}

bgp {
    router-id 192.0.2.10;
    session {
        asn {
            local 64500;
        }
    }

    rpki {
        cache-server 203.0.113.53 {
            port 323;
            source-address auto;
            trusted-network true;
        }
        action {
            invalid reject;
            not-found accept;
        }
    }

    group transit {
        session {
            family {
                ipv4/unicast {
                    prefix {
                        maximum 1300000;
                    }
                }
            }
        }
        role {
            import customer;
            strict false;
        }
        filter {
            export {
                filters [ reject-asn-NO-TRANSIT ];
                final accept;
            }
        }

        peer transit-a {
            connection {
                local {
                    ip 192.0.2.10;
                }
                remote {
                    ip 192.0.2.1;
                }
            }
            session {
                asn {
                    remote 64496;
                }
            }
            filter {
                import {
                    filters [ TRANSIT-A-PREF ];
                    final accept;
                }
            }
        }

        peer transit-b {
            connection {
                local {
                    ip 198.51.100.10;
                }
                remote {
                    ip 198.51.100.1;
                }
            }
            session {
                asn {
                    remote 64497;
                }
            }
            filter {
                import {
                    filters [ TRANSIT-B-PREF ];
                    final accept;
                }
            }
        }
    }
}
```

Replace the documentation addresses, RTR cache, ASNs, limits, and transit-AS list.
The example permits plaintext RTR on a trusted network; use TLS for a cache
outside that boundary. Keep `strict false` until both providers advertise a
compatible BGP Role, then test and enable strict enforcement deliberately.
<!-- source: internal/component/bgp/plugins/rpki/rtr_tls.go -- buildRTRTLSConfig -->
<!-- source: internal/component/bgp/plugins/role/yang/ze-role.yang -- import and strict -->

```console
ze config validate transit-edge.conf
ze start transit-edge.conf
```

For a full table, confirm memory and convergence evidence on the
[performance page](../../performance/) before treating a configuration maximum
as a capacity claim. The example's maximum leaves room above a full IPv4 table,
which held [1,083,585 routes on 10 October 2026](https://seclists.org/nanog/2026/Oct/13).
Ze disconnects a peer that exceeds its maximum, so check the current table size first.
<!-- source: internal/component/bgp/reactor/session_prefix.go -- Session.checkPrefixLimits -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- Peer.holdDownAfterPrefixTeardown -->

## Add origin validation

Configure one or more RTR cache servers and the validation actions under `bgp { rpki { } }`. Validation is separate from the import filter chain, so do not name it in `filters`. The deployment policy must state what happens to Valid, Invalid, and NotFound routes.
<!-- source: internal/component/bgp/plugins/rpki/yang/ze-rpki.yang -- cache-server and action -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- rPKIPlugin.buildDecisions -->

A common starting policy is:

- accept Valid;
- reject Invalid;
- accept or mark NotFound while monitoring its proportion.

The correct choice depends on the network's policy and rollback plan. See [RPKI origin validation](../../guides/rpki/) for cache configuration, validation flow, policy actions, and operator commands.

## Import policy

RPKI is one input to policy, not a replacement for prefix and AS-path controls. A transit edge normally combines:

- AS loop prevention;
- RPKI origin validation;
- bogon and default-route rejection where appropriate;
- maximum prefix protection;
- local preference or another explicit primary/backup policy;
- community handling for operator and upstream control.
<!-- source: internal/component/bgp/reactor/loopdetect/loop.go -- LoopIngress -->

Use [BGP policy](../../guides/bgp-policy/) to keep these filters ordered and independently testable.

## Failure behavior

After a cache disconnects, Ze retains its last complete payload set until the
original RTR expiration deadline. Expiry removes that set and revalidates retained
routes against the remaining cache data. Pending validations have a separate
fail-open timeout. Test both transitions with the deployment's Invalid and NotFound
actions; a disconnected cache alone does not make its unexpired VRPs disappear.
<!-- source: internal/component/bgp/plugins/rpki/rtr_expire.go -- rtrDataLease.renewLocked, rtrDataLease.expire -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_validation.go -- AdjRIBInManager.sweepExpiredPending -->

A transit failure and an RPKI cache failure are different events. Monitor them separately so a routing incident does not hide a validation outage.

## Verification

```console
ze cli -c "show bgp peer"
ze cli -c "show bgp peer | limit name transit-a | capabilities"
ze cli -c "show bgp rpki | status"
ze cli -c "show bgp rpki | cache"
ze cli -c "show bgp rpki | summary"
ze cli -c "show rib bgp | best"
ze cli -c "show warnings"
```

Test at least four routes:
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- rPKIPlugin.statusCommand, rPKIPlugin.cacheCommand, rPKIPlugin.summaryCommand -->

1. A Valid route from the preferred transit.
2. An Invalid route that must be rejected.
3. A NotFound route with the deployment's chosen action.
4. The same valid prefix from both transits, proving the expected best path and failover.

Then disconnect the preferred transit. Confirm the alternate path becomes selected
in the RIB. If the deployment also configures a forwarding backend, check its FIB
and packet delivery separately. Restore the session and verify the intended
preference returns without stale paths.

## What to watch

- RTR session state and serial updates
- Valid, Invalid, and NotFound route counts
- Prefix-limit utilization per peer and family
- Best-path changes and installed next hops
- Policy timeout or fail-open warnings
- Session resets during large validation updates
- Memory and convergence time for the actual table size

Do not treat an Established BGP session as proof that validation and failover work. Exercise the route state transitions directly.
