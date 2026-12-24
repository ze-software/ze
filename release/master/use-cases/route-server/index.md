# Route Server at an IXP

Use Ze as an RFC 7947 route server when each member should maintain one eBGP session and receive eligible routes from the other members without next-hop rewriting.

**RFC completion:** the [IXP route server coverage page](../../quality/rfc-compliance/profiles/route-server/) shows which requirements have passed the recorded test checks for this use case.

## Topology

```text
                         Ze route server
                         AS 65000
                         192.0.2.254
                               |
              +----------------+----------------+
              |                |                |
        Member A          Member B          Member C
        AS 65001          AS 65002          AS 65003
        192.0.2.1         192.0.2.2         192.0.2.3
```

Each member peers only with the route server. The route server distributes accepted paths to other members while preserving the member's next hop.
<!-- source: internal/component/bgp/plugins/rs/yang/ze-rs-conf.yang -- rs-client -->
<!-- source: internal/component/bgp/plugins/rs/server_forward.go -- routeServer.selectForwardTargets -->

## Components

A practical deployment uses:

- `bgp-rs` for route-server forwarding;
- `bgp-adj-rib-in` for retained inbound routes and eligible-route replay;
- `bgp-rib` where local RIB operations or route visibility require it;
- BGP Role for route-server and route-server-client relationships;
- RPKI and IRR policy where the IXP requires them;
- the Looking Glass for member-facing visibility.
<!-- source: internal/component/bgp/plugins/rs/server_forward.go -- routeServer.selectForwardTargets, routeServer.forwardUpdate -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/replay_page.go -- AdjRIBInManager.replayRoutesCommand -->

Use the generated [plugin catalog](../../reference/plugins/) to confirm current dependencies and configuration roots. Build peer groups with the [BGP peering guide](../../guides/bgp-peering/) and policy chains with the [BGP policy guide](../../guides/bgp-policy/).

## Complete lab configuration

Save the following as `route-server.conf`. It declares three members, origin
validation, retained inbound routes, route-server forwarding, BGP Role, and a
Looking Glass that accepts unauthenticated queries on loopback only.

```ze
environment {
    looking-glass {
        enabled true;
        auth-mode open;
        server main {
            ip 127.0.0.1;
            port 8443;
        }
    }
}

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
}

bgp {
    router-id 192.0.2.254;
    session {
        asn {
            local 65000;
        }
    }

    rpki {
        cache-server 192.0.2.100 {
            port 323;
            source-address auto;
            trusted-network true;
        }
        action {
            invalid reject;
            not-found accept;
        }
    }

    group members {
        session {
            rs-client true;
            family {
                ipv4/unicast {
                    prefix {
                        maximum 10000;
                    }
                }
            }
        }
        role {
            import rs;
            strict false;
        }
        filter {
            import {
                filters [ reject-asn-NO-TRANSIT ];
                final accept;
            }
            export {
                filters [ reject-asn-NO-TRANSIT ];
                final accept;
            }
        }

        peer member-a {
            connection {
                local {
                    ip 192.0.2.254;
                }
                remote {
                    ip 192.0.2.1;
                }
            }
            session {
                asn {
                    remote 65001;
                }
            }
        }
        peer member-b {
            connection {
                local {
                    ip 192.0.2.254;
                }
                remote {
                    ip 192.0.2.2;
                }
            }
            session {
                asn {
                    remote 65002;
                }
            }
        }
        peer member-c {
            connection {
                local {
                    ip 192.0.2.254;
                }
                remote {
                    ip 192.0.2.3;
                }
            }
            session {
                asn {
                    remote 65003;
                }
            }
        }
    }
}
```

Replace the RTR cache address, prefix maximum, and transit-AS list with the values
approved for the IXP. The example permits plaintext RTR only on a trusted network;
use TLS for a cache outside that boundary. Invalid routes remain visible in
Adj-RIB-In but cannot be selected or exported. Validate the exact file before
starting it:
<!-- source: internal/component/bgp/plugins/rpki/yang/ze-rpki.yang -- trusted-network and action -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- AdjRIBInManager.routeEligible -->

```console
ze config validate route-server.conf
ze start route-server.conf
```

The route-server plugin distributes eligible routes without prepending the
server's ASN. Configure ADD-PATH only after both directions and every member
implementation have been tested.
<!-- source: internal/component/bgp/plugins/rs/transparency.go -- evaluateRSFilter -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- reactorAPIAdapter.forwardUpdateSection -->

## Session policy

For every member:

1. Set an explicit local and remote address and ASN.
2. Enable only the required address families.
3. Set per-family prefix limits from the member's declared policy.
4. Configure the RFC 9234 route-server relationship.
5. Apply import validation before a route reaches the forwarding path.
6. Apply member export controls per destination.
7. Preserve the original next hop.
<!-- source: internal/component/bgp/plugins/role/yang/ze-role.yang -- the role of the session -->
<!-- source: internal/component/bgp/reactor/config_prefix.go -- parsePrefixLimitFromFamily -->

ADD-PATH is useful when members should receive multiple eligible paths and make their own best-path decision. It must be negotiated in the required direction on both ends. Treat missing ADD-PATH as an operational condition to detect, not as proof that the route server is forwarding every path.
<!-- source: internal/component/bgp/reactor/config_capabilities.go -- parseAddPathFromTree -->

## Minimum import checks

An IXP policy normally rejects:

- prefixes outside the member's registered policy;
- RPKI Invalid announcements where the IXP policy drops them;
- default routes and over-specific prefixes;
- malformed or prohibited AS paths;
- control communities owned by the IXP when a member is not authorized to set them.

The exact policy is an IXP decision. Keep policy objects named and reviewable rather than embedding unrelated actions in one chain.

## Verification

After applying the configuration:

```console
ze cli -c "show bgp peer"
ze cli -c "show bgp peer | limit name member-a | capabilities"
ze cli -c "show rib bgp | status"
ze cli -c "show rib bgp | limit peer member-a"
ze cli -c "show warnings"
ze cli -c "show errors"
```

Test the complete path with a test route:

1. Announce a prefix from Member A.
2. Confirm it is accepted from Member A.
3. Confirm policy permits it toward Members B and C.
4. Confirm both members receive Member A's next hop, not the route server's address.
5. Withdraw it and confirm it disappears everywhere.
6. Reconnect one member and confirm replay affects only that member.
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- routeServer.replayForPeer -->

## Member visibility

Expose the read-only Looking Glass behind the deployment's normal TLS and rate-limiting boundary. Members should be able to inspect peer state, route lookup, and AS-path topology without receiving authenticated operator access.
<!-- source: internal/component/lg/server.go -- LGServer.registerRoutes -->
<!-- source: internal/component/lg/handler_ui.go -- LGServer.handleUIPeers, LGServer.handleUISearch -->
<!-- source: internal/component/lg/handler_graph.go -- LGServer.handleGraph -->

See the [Looking Glass guide](../../guides/looking-glass/) for the browser and Birdwatcher-compatible interfaces.

## Operational risks

- A prefix limit that is too low tears down a valid member when their route count grows.
- A limit that is too high weakens protection against a leak.
- Missing ADD-PATH can reduce the paths sent to a member.
- RPKI or IRR cache failure behavior must match the IXP's written policy.
- A new member filtered by IRR comes up only once Ze has stored its prefix list. While the IRR server does not answer, that member stays down and `show bgp peer` says why. Members whose list is stored are not affected. See the [IRR filtering guide](../../guides/irr-filtering/).
<!-- source: internal/component/bgp/reactor/peer_readiness.go -- Peer.awaitFilterData, Peer.holdsForFilterData -->
<!-- source: internal/component/bgp/plugins/filter_irr/readiness.go -- irrPlugin.answerPeerReady -->
- A slow member can create backpressure during churn.
- Route-server role compatibility must be checked before enabling strict enforcement.
<!-- source: internal/component/bgp/reactor/session_prefix.go -- Session.checkPrefixLimits -->

Monitor peer state, route counts, policy failures, forwarding-pool utilization, and replay duration during every maintenance window.
