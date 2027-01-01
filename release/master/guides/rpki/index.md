# RPKI Origin Validation

Ze validates received BGP routes against RPKI ROA data. By default, an Invalid
origin-validation state does not exclude a route from selection or export.
Configure `rpki { action { invalid reject; } }` to retain Invalid routes in
Adj-RIB-In with their received attributes while making them ineligible. The
feature connects to RTR cache servers (RFC 8210), downloads Validated ROA
Payloads (VRPs), and applies the RFC 6811 origin validation algorithm to each
received prefix.
<!-- source: internal/component/bgp/plugins/rpki/rpki_config.go -- parseRPKIConfig; internal/component/bgp/plugins/rpki/rpki.go -- buildDecisions; internal/component/bgp/plugins/rpki/register.go -- bgp-rpki registration -->

Ze does not check ROA signatures itself and relies on the RPKI cache to validate
them, so connect Ze only to a cache you trust.
<!-- source: internal/component/bgp/plugins/rpki/rtr_pdu.go -- parsePrefixPDU -->

An UPDATE must name the negotiated peer AS before RPKI validates its routes.
The JSON handler refuses an unknown or malformed peer AS before it records
routes or emits validation results. It counts each refused UPDATE in
`ze_rpki_updates_refused_total`, with reason `unknown-peer-as` or
`malformed-peer-as`. These refusals do not contribute per-prefix validation
outcomes. A session-down event still removes retained routes when its peer AS
is unknown.
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- handleEvent, SetMetricsRegistry -->

## Configuration

Configure one or more RTR cache servers under `bgp { rpki { ... } }`. Ze loads the `bgp-rpki` and `bgp-adj-rib-in` plugins from the `bgp` section, so you do not declare them.

```ze
bgp {
    rpki {
        cache-server 192.0.2.1 {
            port 323
            source-address auto
            trusted-network true
        }
    }

    peer peer1 {
        connection {
            remote {
                ip 10.0.0.1
            }
            local {
                ip 10.0.0.2
            }
        }
        session {
            asn {
                local 65000
                remote 65001
            }
            router-id 10.0.0.2
            family {
                ipv4/unicast {
                    prefix {
                        maximum 1300000
                    }
                }
            }
        }
        filter {
            import {
                final accept
            }
            export {
                final deny
            }
        }
    }
}
```

The external peers on this page need the `filter` block. RFC 8212 rejects every
route in a direction that has no explicit policy, whatever its validation state.
Here Ze accepts the routes of `peer1` and announces nothing to it. To announce
your own prefixes, name them in an [export policy](../bgp-policy/index.md). The prefix
maximum leaves room above a full IPv4 table, which held
[1,083,585 routes on 10 October 2026](https://seclists.org/nanog/2026/Oct/13).
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

### RTR Protocol Versions

Ze starts RTR negotiation at version 2 and can reconnect at an advertised
version 1. It does not implement version 0. Ze rejects an Unsupported Protocol
Version reply advertising version 0 rather than guessing another version.

StayRTR v0.6.4 needs `-protocol 1 -enforce.version=true` for this exchange.
Without enforcement, its unsupported-version reply can carry the new client's
initial version 0 even though the server supports version 1. Enforcement
initializes the client at version 1 before it rejects Ze's version-2 query.
This cache setting leaves Ze's version negotiation unchanged. StayRTR fixed
the reply upstream in pull request 167, after v0.6.4: a release that includes
it needs neither flag. Run v0.6.4 with both flags, or a later release.
<!-- source: internal/component/bgp/plugins/rpki/rtr_session.go -- newRTRSession, handlePDU -->
<!-- source: test/interop/Dockerfile.stayrtr -- pinned v1 cache configuration -->

### Trusted RTR Transport

Choose TLS unless the cache is on a trusted, controlled network. Unprotected TCP
requires an explicit `trusted-network true`; that setting records the operator's
choice, not a measurement of the network's security.

For native mutual TLS, configure the CA `rtr-ca` and client identity
`rtr-router` in the [PKI certificate store](../configuration-model/index.md#pki-certificate-store)
before adding this BGP block.

```ze-routing-rtr
bgp {
    router-id 192.0.2.254
    session {
        asn {
            local 65000
        }
    }
    rpki {
        cache-server 192.0.2.1 {
            source-address 192.0.2.2
            tls {
                ca-certificate rtr-ca
                certificate rtr-router
                server-name cache.example.net
            }
        }
    }
}
```

The client certificate needs its private key, its intermediate chain, and one
or more `iPAddress` subjectAltNames. The cache checks those against the client's
address as the cache sees it, including any NAT translation, and must request
and authenticate this identity. Ze validates the cache
against the named CA and the DNS name in `server-name`, using a `dNSName`
subjectAltName, never the Common Name. It also refuses a chain that breaks one
of the [path rules](https://github.com/ze-software/ze/blob/main/docs/architecture/pki/pki-store.md#certification-path-rules)
of RFC 5280, for example when a CA certificate in the chain has a key usage that
does not allow it to sign certificates. A DNS cache address supplies the reference
name when `server-name` is omitted; an IP cache address requires an explicit
DNS name. TLS defaults to port 324, unprotected TCP to port 323.
An authentication failure sends no RTR query. Ze never downgrades that cache
connection to plaintext, even if `trusted-network true` is also present.
Candidate configuration validates
the named credentials without changing live PKI. A committed PKI-only rotation
restarts the cache transport with the candidate identity; rollback restores the
identity from before that transaction's apply. If the transaction fails before
RPKI applies its candidate, rollback leaves the committed policy and credentials
unchanged. Transport changes retain the last complete payload set only until
its existing expiration deadline.
Reload replaces only roots named in the delivery. An omitted `bgp` or `pki`
root keeps its committed value; an explicitly removed root does not.
<!-- source: internal/component/bgp/plugins/rpki/rtr_tls.go -- buildRTRTLSConfig, startTLS; internal/component/bgp/plugins/rpki/rpki_config_verify.go -- parseRPKISections; internal/component/bgp/plugins/rpki/rpki_reload.go -- replaceConfig -->

### Config Reference

| Path | Type | Default | Description |
|------|------|---------|-------------|
| `rpki / cache-server <addr>` | list, ordered-by-user | -- | RTR cache server (keyed by IP/hostname); the written order breaks a preference tie |
| `rpki / cache-server / port` | 1..65535 | 323 TCP, 324 TLS | RTR transport port |
| `rpki / cache-server / source-address` | IP address or `auto` | required | Local source IP for outbound RTR connections, or `auto` (`0.0.0.0` and `::` are refused) |
| `rpki / cache-server / trusted-network` | boolean | false | Explicitly permit unprotected TCP on a trusted, controlled network |
| `rpki / cache-server / network-instance` | string | `default` | Network instance whose VRF device sends RTR connections to this cache server |
| `rpki / cache-server / tls / ca-certificate` | string | required with TLS | Named PKI CA for cache authentication |
| `rpki / cache-server / tls / certificate` | string | required with TLS | Named PKI client certificate and private key |
| `rpki / cache-server / tls / server-name` | string | cache DNS address | DNS reference identity; required for an IP cache address |
| `rpki / cache-server / preference` | uint8 | 100 | Server preference (lower preferred) |
| `rpki / validation-timeout` | 1..65535 | 30 | Seconds before fail-open on pending routes; a reload applies the new deadline |
| `rpki / action / invalid` | enum | accept | Action for Invalid routes: accept, reject, log-only; exclusion requires explicit reject |
| `rpki / action / not-found` | enum | accept | Action for NotFound routes: accept, reject, log-only |
| `rpki / aspa / validation` | boolean | false | Enable ASPA path verification using RTR v2 ASPA records |
| `rpki / aspa / action / invalid` | enum | reject | Action for ASPA Invalid routes: reject, log-only, accept |
| `rpki / aspa / action / unknown` | enum | accept | Action for ASPA Unknown routes: accept, reject, log-only |
<!-- source: internal/component/bgp/plugins/rpki/yang/ze-rpki.yang -- global rpki leaves -->

Multiple cache servers are supported for redundancy. Ze tries them in preference order (a lower value is preferred; equal values keep their configuration order) and uses the most preferred server that answers. Ze holds one server's data at a time, never the union of several. A completed full synchronization atomically replaces the previous server's data; partial transfers do not replace the working set. While the new server's load is still arriving, validation answers from the previous server's set, unchanged: nothing in that load, withdrawals included, reaches the working set before its End of Data, and an update the previous server sends afterwards no longer touches the data in use. "RTR Poll Timing" below covers Cache Reset and the return to a more-preferred server.
<!-- source: internal/component/bgp/plugins/rpki/rtr_session.go -- RTRSession.handlePDU, RTRSession.startFullSync -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_config.go -- parseRPKIConfig, sortCachesByPreference -->
<!-- source: internal/component/bgp/plugins/rpki/yang/ -- ze-rpki YANG schema -->

RTR `cache-server` connections populate one shared VRP and ASPA cache inside
the single `bgp-rpki` process. Each `cache-server` defaults to `"default"`, or
names a `network-instance` whose VRF device dials that cache without falling
back to the default router if the device is absent. When a named VRF device is
missing or recreated, `vrffollow` tears down active RTR sessions on that
instance, raises `doctor-listener-instance-device` while waiting, and wakes and
reconnects immediately once the VRF device returns. Named
[network instances](../network-instances/index.md#bgp-in-a-network-instance) validate their
own BGP peers against that shared cache without duplicating VRP memory, keeping
per-instance validation trackers, retention verdicts, and per-peer or per-group
actions (`network { instance <name> { bgp { rpki { action { ... } } } } }`).
Per-instance validation counters (`ze_rpki_validation_outcomes_total`,
`ze_rpki_aspa_outcomes_total`, and `ze_rpki_updates_refused_total`) carry the
`network_instance` label (`"default"` on the default instance), while the shared
cache gauges (`ze_rpki_vrps_cached`, `ze_rpki_sessions_active`) report the single
cache. Each `cache-server` entry requires `source-address`: an IP address on the
router, or `auto` to let the operating system choose (`0.0.0.0` and `::` are
refused). Ze refuses a cache server whose `source-address` or link-local zone
(such as `fe80::1%eth1`) belongs to a different network instance than the one
configured on that `cache-server` entry. At `ze start`, a cache server with no usable `source-address`
stays in the configuration and is not contacted; origin validation stays on with
the no-cache result when no cache is usable. `ze doctor` probes each cache from
its written `source-address` and `network-instance` and reports a missing or invalid source without
sending a probe.
<!-- source: internal/component/bgp/plugins/rpki/register.go -- init -->
<!-- source: internal/component/bgp/plugins/rpki/register_cache_zone.go -- init -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_instance.go -- rpkiInstanceState, metricInstanceLabel -->
<!-- source: internal/component/bgp/plugins/rpki/vrf_follow.go -- startVRFFollower -->
<!-- source: internal/core/vrffollow/report.go -- ReportWaiting, CodeListenerInstanceDevice -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- SetMetricsRegistry -->

#### Per-peer and per-group actions

The `action` block (both the origin `action` and the ASPA `action`) can also be set under a
`peer` or a `group`, overriding the global `rpki / action` for routes learned from that peer.
Only the action blocks are per-peer; `cache-server`, `validation-timeout`, and `aspa / validation`
remain global. Resolution is **peer > group > global, per leaf**: a leaf left unset on the peer
inherits the group's value, then the global value.

A listen-range group states the actions for every session it accepts. Such a session is
created from the group's template when the connection arrives, so it has no `peer` block of
its own, and it inherits what the group states. A NAMED peer that gives no
`connection / remote / ip` of its own is different: ze never builds it from the template, so
it has no address at all and it uses the global actions. It is reported at startup with
`rpki: per-peer action override ignored: no static remote ip`.

```ze
bgp {
    router-id 198.51.100.1;
    session { asn { local 65000; } }
    rpki {
        cache-server 192.0.2.1 { port 323; source-address auto; trusted-network true; }
        action { invalid reject; not-found accept; }
    }
    filter {
        import { final accept; }
        export { final deny; }
    }
    group transit {
        rpki { action { invalid reject; } }
        peer customer-a {
            connection {
                local { ip 198.51.100.1; }
                remote { ip 198.51.100.2; }
            }
            session { asn { remote 65001; } }
            # Override invalid and inherit not-found from the global action.
            rpki { action { invalid log-only; } }
        }
    }
    group ix {
        connection {
            local { ip 203.0.113.1; accept true; }
            remote { ip dynamic; connect false; range 203.0.113.0/24; }
        }
        # Apply this action to every session accepted on the range.
        rpki { action { invalid reject; } }
    }
}
```

`show bgp rpki | status` reports the effective global actions (`actions`) and the resolved per-peer
overrides with the source of each leaf (`peer-actions`). An entry names what it is: `"peer"`
carries a remote address, and `"group"` carries a listen-range group's name and states what
every session that group accepts inherits.

`running` is the flag that controls per-prefix validation. `synced` reports a
completed synchronization for a configured session whose payload set is still
current and unexpired. After a transport change, those sessions can be unsynced
while Ze still uses the previous generation's unexpired data. The summary's
`validation-enabled` reports whether validation has a usable payload set.
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- buildDecisions per-peer resolution, statusCommand, validationEnabled -->

#### Blackhole exemption

| Path | Type | Default | Description |
|------|------|---------|-------------|
| `peer / rpki / blackhole-exempt` | boolean | false | Keep a BLACKHOLE-tagged route whose only origin-validation fault is prefix length |

The leaf resolves peer then group, and it has NO global level. RFC 7999 Section
3.3 binds the blackhole agreement to one BGP session, so a daemon-wide exemption
would reach sessions that agreed to nothing.

A blackhole prefix is as long as possible, usually a /32 or a /128, while a ROA
for the covering block carries its maxLength at the aggregate. RFC 6811 then
makes the announcement Invalid on length alone, and a session running
`action { invalid reject; }` drops it before anything can honor it. RFC 7999
Section 3.3 states that an operator must make sure origin validation does not
block a legitimate announcement carrying BLACKHOLE, and this leaf is that
mechanism.

```ze
bgp {
    router-id 192.0.2.1;
    session {
        asn {
            local 65000;
        }
    }
    peer transit-a {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session { asn { remote 65001; } }
        rpki {
            action { invalid reject; }
            blackhole-exempt true;
        }
        blackhole {
            communities blackhole;
            prefixes    192.0.2.0/24;
        }
        filter {
            import { final accept; }
            export { final deny; }
        }
    }
}
```

The exemption is narrow. It applies only when a covering VRP names the route's
own origin AS and disagrees on nothing but length. A wrong origin AS stays
Invalid, which is the hijack RFC 6811 exists to catch. A prefix with no covering
VRP is NotFound rather than Invalid, so the exemption never reaches it.

Set it on the same session that names a blackhole community. The exemption reads
the communities THAT session agreed to, so a peer running RTBH on `65001:666`
gets it for `65001:666`. On a session that names no community the leaf does
nothing: it would accept a route it would have rejected and discard nothing. See
[Blackhole Honoring](../configuration-model/index.md#blackhole-honoring-rfc-7999) for the
`blackhole` container itself.
<!-- source: internal/component/bgp/plugins/rpki/yang/ze-rpki.yang -- blackhole-exempt; internal/component/bgp/plugins/rpki/blackhole.go -- invalidByLengthOnly, carriesAgreedBlackhole -->

Cache updates also reconsider this exemption when the origin state remains
Invalid. Replacing a length-only authorization with one for a different origin
makes the retained route ineligible; restoring the correct origin can admit it
again without another UPDATE.

#### Origin Validation State Extended Community (RFC 8097)

RFC 8097 defines the BGP Prefix Origin Validation State extended community
(type `0x43`, sub-type `0x00`). By default, Ze drops this community when
received from an eBGP peer and strips it from every UPDATE sent to an eBGP
peer. Internal (iBGP) sessions are unaffected and always accept and send the
community.

| Path | Type | Default | Description |
|------|------|---------|-------------|
| `peer / session / accept-origin-validation-state` | boolean | false | Accept and process RFC 8097 extended community (`0x43/0x00`) from this eBGP peer |
| `peer / session / send-origin-validation-state` | boolean | false | Send RFC 8097 extended community (`0x43/0x00`) to this eBGP peer |

Enable these leaves only for trusted eBGP peers such as an IXP route server or
an adjacent AS under common administration.

```ze
bgp {
    router-id 192.0.2.1;
    session {
        asn {
            local 65000;
        }
    }
    peer trusted-ebgp {
        connection {
            remote {
                ip 198.51.100.1;
            }
            local {
                ip 198.51.100.2;
            }
        }
        session {
            asn {
                remote 65001;
            }
            accept-origin-validation-state true;
            send-origin-validation-state true;
            family {
                ipv4/unicast {
                    prefix {
                        maximum 1300000;
                    }
                }
            }
        }
        filter {
            import { final accept; }
            export { final accept; }
        }
    }
}
```

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- accept-origin-validation-state, send-origin-validation-state -->

### Bus Delivery

Both `bgp-rpki` and `bgp-adj-rib-in` register `bgp:update` and `bgp:state` on the message bus automatically when loaded, so no per-peer attachment is required. UPDATEs supply the received routes; state events remove a disconnected peer's tracked paths; `bgp-adj-rib-in` owns the validation gate and retained received routes.
<!-- source: internal/component/bgp/plugins/rpki/register.go -- Dependencies: bgp-adj-rib-in -->

Neither plugin sends toward peers or requires OPEN events, so widening a peer's
receive-only `bus` filter to deliver to them while the session is already up
can take effect on the established session. A commit or reload that brings a peer
into scope tells each newly receiving endpoint the session is up, then asks the
peer to send its routes again with one ROUTE-REFRESH per negotiated family, so
the routes the peer announced before the change are validated too. A peer that
did not advertise Route Refresh and has already announced routes cannot be asked
again, so that peer is restarted (Cease subcode 6) instead. The full rule is in
[Config Reload](../config-reload/index.md).
<!-- source: internal/component/bgp/reactor/peer_derived_bindings.go -- busFeedDeliverable, Session.feedCatchUp, Peer.catchUpBoundProcesses -->

## How It Works

### Validation States

Each received route gets one of three states (RFC 6811):

| State | Meaning | Default Action |
|-------|---------|----------------|
| Valid | Origin AS and prefix length match a VRP | Accept |
| Invalid | A VRP covers the prefix but origin AS or length doesn't match | Accept |
| NotFound | No VRP covers the prefix | Accept |
<!-- source: internal/component/bgp/plugins/rpki/validate.go -- Validate; internal/component/bgp/plugins/rpki/rpki_config.go -- parseRPKIConfig -->

A prefix ze cannot parse gets Invalid and a warning, never NotFound. NotFound
states that the VRP set was consulted and covers nothing, and the default
`not-found accept` action accepts a route on that reading. A prefix that was
never validated fails closed instead.
<!-- source: internal/component/bgp/plugins/rpki/validate.go -- Validate -->

### Validation Flow

1. Ze connects to configured RTR cache servers and downloads VRPs
2. A BGP UPDATE arrives from a peer
3. The adj-rib-in plugin stores the route as "pending" — except for a peer whose compiled `bus { participant <path> }` filter sets `rib { to disable; }`, which stores no routes in `bgp-adj-rib-in`, ignores validation decisions for that session, and bypasses the store's empty-table ineligibility check so live forwarding is not blocked
4. The rpki plugin extracts the origin AS (rightmost AS in final AS_SEQUENCE segment)
5. For each NLRI prefix, the rpki plugin looks up covering VRPs and computes the validation state
6. The configured actions determine eligibility. Rejected routes retain their received data and validation state, but cannot be selected or exported.

### Fail-Open Safety

If the rpki plugin does not respond within `validation-timeout` seconds (default: 30), pending routes are automatically promoted to installed. This prevents route black-holing if the RPKI infrastructure is unavailable.

If all RTR cache servers disconnect or fail authentication, the last complete VRP and ASPA sets remain usable only until the Expire Interval from their last completed End of Data. Expiry clears both sets and triggers re-validation. Partial responses, reconnects, and credential changes do not extend that deadline.
<!-- source: internal/component/bgp/plugins/rpki/ -- RPKI validation logic, RTR client, fail-open -->

### Re-validation on VRP Change

When the VRP set changes, Ze re-validates every tracked route and applies the
current action (RFC 6811 Section 4). A rejection marks the received route
ineligible rather than deleting it. A later valid authorization can make that
same received path eligible again, without another UPDATE or a route refresh.

RPKI tracks received paths by their original engine Peer owner and physical
connection, alongside their native route key and received message ID. Two peers
sharing a remote address remain independent. Cache and configuration
revalidation preserve those original facts and the source's configured name;
they never look up a replacement session by address. A physical DOWN removes
that connection's unretained tracker entries. GR's pre-DOWN verdict preserves
only its retained families and their existing validation outcomes. Those inputs
remain available to ROA/ASPA cache changes until the original GR lifetime is
purged; a duplicate old DOWN cannot erase them or a fresh connection. Terminal
Peer removal removes only that original owner's entries. An unowned observation stays separate and
cannot acquire a received route's authority.
<!-- source: internal/component/bgp/plugins/rpki/aspa_tracker.go -- rpkiSource, routeKey, removeOwner -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- handlePeerDown, buildDecisions -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_reload.go -- configRouteSnapshot, revalidateConfigSnapshot -->

RPKI events also report cache availability changes. A route received before a
nonempty ROA load initially reports `unavailable`; synchronization publishes its
current origin and ASPA verdicts even if both verdicts are unchanged. Cache
expiry publishes `unavailable` again. No second UPDATE is required.

Changing validation policy re-evaluates retained received attributes while
Adj-RIB-In holds the affected routes pending. Disabling RPKI removes only
RPKI's denial, not another validator's decision or a newer UPDATE's generation
fence. Rolling back the configuration re-applies the previous policy. The
snapshot also preserves a current route's original GR retained mark and its
effective NO_LLGR community. Those facts select cleanup scope, never acceptance
or a replacement session's authority.
The retained-route snapshot also publishes current RPKI verdicts. This covers
an UPDATE that arrived before RPKI's asynchronous startup callback, without
waiting for another UPDATE or a later cache change. Each event groups all
retained prefixes and families from the same peer and received UPDATE, so the
RPKI decorator can correlate the complete verdict set with that UPDATE.

The engine hands each UPDATE to `bgp-rpki` and `bgp-adj-rib-in` separately, so
the store can be behind. Before it turns the validation gate on, at startup and
on a policy change, `bgp-rpki` waits until the store holds every UPDATE already
handed to `bgp-rpki`, so that each of them is in the snapshot. An UPDATE that
arrives during the change is judged under the new policy once the change ends.
The wait ends after 2 seconds whatever the store does, and validation then
starts. A store that is still behind, refuses the question or does not answer
it is logged under `doctor-rpki-verdict-undelivered`, and its late routes wait
for the validation timeout, which admits them unvalidated. The same report can
name a peer whose session ended during the change: its end can reach `bgp-rpki`
only after the change, and no route of it is late. When the store is not
running there is nothing to wait for, and the change is refused.

Peers wait for `bgp-rpki` during the change. A store busy with an earlier
command would lengthen that, so `bgp-rpki` first waits up to 15 seconds for the
store to answer, and only then begins the change. When `bgp-rpki` runs inside
the daemon, UPDATEs still flow during that first wait. When it runs as a
separate process (`process separate`), it handles the change and its UPDATEs
one after another, so they wait for both. The two waits share one limit of 30
seconds. If the change is refused, `bgp-rpki` puts the previous policy back
without repeating the first wait.
<!-- source: internal/component/bgp/plugins/rpki/rpki_reload.go -- changeConfig, restoreConfig, awaitStoreAnswer, awaitDeliveredStoredInInstance, reportStoreBehind -->

This matters most when UPDATEs arrive before the first sync completes. Those
routes validate NotFound against an empty VRP set, and the default
`not-found accept` installs them. Re-validation after the sync applies the
configured action to the new state. Origin validation makes an Invalid route
ineligible only when its effective action is `reject`.
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_validation.go -- applyToInstalled; internal/component/bgp/plugins/rpki/rpki.go -- buildDecisions -->

### RTR Poll Timing

The Refresh Interval from End of Data controls the next successful-cache poll;
the Retry Interval controls attempts after a failed query, including a cache
that has never answered. The Expire Interval is a separate data lease starting
at End of Data. Its timer runs independently of blocked network reads and
route re-validation. A successful End of Data renews the lease; expiration
invalidates the serial base, so the next query requests a complete reset.
<!-- source: internal/component/bgp/plugins/rpki/rtr_session.go -- pollDelay; internal/component/bgp/plugins/rpki/rtr_expire.go -- prepareQuery, rtrDataLease -->

A cache answering No Data Available ends the current attempt. Ze tries the next
cache in preference order; if none answers, it retries with Reset Queries after
the Retry Interval. It does not wait for the cache to close its connection.

A cache answering a query with Cache Reset gets one Reset Query at once, in the
same attempt, and its full answer replaces the working set. Every cache more
preferred than it has already failed by then, or is still inside its Retry
Interval, so RFC 8210 Section 8.3 sends the reload to that same cache rather
than to a less-preferred one. A second Cache
Reset in the same attempt counts as a failure, and Ze moves on to the next
cache in preference order.

While a less-preferred cache holds the data, Ze asks each more-preferred cache
that failed again when that cache's own Retry Interval runs out, not when the
holder's Refresh Interval does. The first one that completes a full load takes
over, and its set replaces the holder's. The holder itself is polled only at
its Refresh Interval. `show bgp rpki | status` reports `synced` true for exactly
the cache whose set validation uses.

No poll asks a failed cache again before its own Retry Interval runs out. A
round at the holder's Refresh Interval, which can be much shorter (the
interop lab's StayRTR is started with `-rtr.refresh 10` and sends 10 seconds;
StayRTR's default is 3600), passes over such a cache and moves to the next one in
preference order. When no cache answers, the next round runs when the first
of them may be asked again.
<!-- source: internal/component/bgp/plugins/rpki/rtr_session.go -- cacheGroup.Run, cacheGroup.poll, cacheGroup.probe, cacheGroup.load -->

A Ze defect a cache's PDU reaches ends that one sync and nothing else. Ze logs
it at ERROR with the cache, the PDU type in flight and the stack, counts it in
`ze_task_panics_total{component="rpki",task="rtr-read"}`, and writes a crash
record that `ze show crashes` lists. The cache is sent an Error Report with
code 1, Internal Error, and no encapsulated PDU (RFC 8210 Sections 5.11 and
12), unless the PDU in flight was itself an Error Report. The connection then
closes and the attempt counts as a failed query: the next cache in preference
order takes the load, and this cache is asked again after its Retry Interval.
The validation data stays as the last completed sync left it.
<!-- source: internal/component/bgp/plugins/rpki/rtr_session.go -- RTRSession.readLoop, RTRSession.applyEndOfData; internal/component/bgp/plugins/rpki/panic_guard.go -- reportInternalError -->

### AS_PATH Edge Cases

| AS_PATH | Origin AS | Result |
|---------|-----------|--------|
| Normal sequence `[65000 65001]` | 65001 (rightmost) | Normal validation |
| Ends with AS_SET `{65001 65002}` | None | Always Invalid if covered by VRP |
| Empty (iBGP, no AS prepend) | Local speaker AS | Normal validation |
| Ends with AS_CONFED_SEQUENCE or AS_CONFED_SET | Local speaker AS | Normal validation |

## CLI Commands

Query RPKI status through the ze CLI. Put `network instance <name>` after `show` or
`request` (`show network instance red bgp rpki | status`,
`show network instance red rib bgp | limit rpki invalid`,
`request network instance red bgp rpki validate <prefix> <origin-asn>`) to inspect
per-instance actions and validated routes for one named instance:

| Command | Description |
|---------|-------------|
| `show bgp rpki` | Show the validation counters, effective actions, cache servers, and lazy ROA/ASPA counts |
| `show bgp rpki \| status` | Show RTR session count, sync state, VRP counts, and the effective actions |
| `show bgp rpki \| cache` | Show cache server connection details and RTR protocol timers |
| `show bgp rpki \| roas` | Materialize ROA table entries (narrow with `\| limit prefix <pfx>` or `\| limit asn <asn>`) |
| `show bgp rpki \| summary` | Show validation statistics without cache server rows |
| `show bgp rpki \| aspas` | Materialize ASPA entries (narrow with `\| limit asn <customer-asn>`) |
| `request bgp rpki validate <prefix> <origin-asn>` | Validate one prefix against the ROA cache |
| `show rib bgp \| limit rpki <valid\|invalid\|not-found>` | Narrow BGP RIB routes by their RFC 6811 origin-validation state |
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- handleCommandWithPipes, statusCommand, cacheCommand, summaryCommand, validateCommand -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_command.go -- showRPKICommand, overviewCommand, roasViewCommand, aspasViewCommand -->

`show rib bgp | limit rpki <valid|invalid|not-found>` narrows received,
candidate, and `| best` BGP routes by their RFC 6811 origin-validation state
against the receive store (`bgp-adj-rib-in`). It accepts only the three RFC 6811
states (`valid`, `invalid`, `not-found`). It is refused when RPKI origin
validation is disabled (even when the RIB is empty), when applied to
`| advertised` or `| sent-received` scopes (because origin validation belongs to
received paths rather than Adj-RIB-Out copies), or when the receive store cannot
answer the validation state (stopped, unserved, or unavailable) rather than
returning an empty or partial route list.
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_filters.go -- rpkiFilter, validateRPKIStages, rpkiDisabledRefusal -->
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProviderKeys -->

A `| limit` narrows every VRP and ASPA counter of the answer, because
`| limit` narrows the data before the command answers: the counters of
`show bgp rpki | limit asn 65001` count the same VRPs and ASPA records as the
`roas` and `aspas` rows beside them, and a `| limit` typed before `| status`
or `| summary` narrows what the view counts.
`show bgp rpki | limit prefix 192.0.2.0/24 | status` counts the VRPs covering
192.0.2.0/24 (the ROAs `| roas | limit prefix 192.0.2.0/24` lists) and no ASPA
record, since ASPA records are indexed by customer AS. `show bgp rpki | limit
asn 65001 | status` counts the VRPs whose origin is AS65001 and the ASPA record
of customer AS65001. The session, sync and action fields are not narrowed.
<!-- source: internal/component/bgp/plugins/rpki/rpki_command.go -- countsOf, overviewCommand -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- statusCommand, summaryCommand, appendSummaryFields -->

`request bgp rpki validate` takes exactly two words: a prefix in CIDR notation,
then the origin AS in plain decimal or asdot. A word typed after the origin AS
is refused rather than ignored, and so is a prefix or an AS number that does
not parse, before the plugin is asked.
<!-- source: internal/component/bgp/plugins/rpki/yang/ze-rpki-cmd.yang -- request bgp rpki validate -->
<!-- source: internal/component/bgp/plugins/rpki/register_commands.go -- forwardRequestRPKIValidate -->

`show bgp rpki | aspas | limit asn <customer-asn>` answers its one result under
`entries`, in the same row shape as bare `show bgp rpki | aspas`, so `| count`
and `| select` act on either. `found` stays beside the rows: it separates a
customer with no
ASPA record from an empty cache, which the row count alone cannot say.
<!-- source: internal/component/bgp/plugins/rpki/rpki_command.go -- aspasViewCommand -->

`show bgp rpki` answers the counters and the cache server rows as siblings.
Running `show bgp rpki | summary` returns the counters alone and skips serializing `cache-servers` on the server.
`summary` is a standard catalog operator that the RPKI plugin overrides on `show bgp rpki`.
The seven counters are `vrp-count`, `validation-enabled`, `sessions-total`, `sessions-established`, `sessions-synced`, `aspa-enabled`, and `aspa-records`.

`validation-enabled` is true when validation is active and an unexpired payload
set is available, including an authenticated empty set. It remains true while
that set is retained across a transport change, and becomes false on expiration
or when RPKI is disabled. It is not a claim that every prefix has a covering ROA.
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- pipeDecls, handleCommandWithPipes, summaryFieldNames, summaryCommand, appendSummaryFields -->

Because `summary` is a built-in catalog operator, every client recognizes `show bgp rpki | summary`.
On `ze cli -c` and SSH sessions, the daemon runs the RPKI plugin's `summary` override directly.
In a local client-side pipe chain, the generic `summary` operator produces the same top-level scalar counters from the `show bgp rpki` payload.
<!-- source: internal/component/command/pipe_catalog.go -- pipeCatalog -->
<!-- source: internal/component/cli/model_mode.go -- executeOperationalCommand -->

Example:

```
$ ze cli -c "show bgp rpki | status | json compact"
{"running":true,"vrp-count-ipv4":3,"vrp-count-ipv6":0,"sessions":1,"sessions-synced":1,"synced":true,"aspa-enabled":false,"aspa-records":0,"cache-servers":[{"address":"192.0.2.1","port":3323,"state":"idle","synced":true,"version":2}],"actions":{"invalid":"reject","not-found":"accept","aspa-invalid":"reject","aspa-unknown":"accept"},"peer-actions":[]}
```

The `| json compact` pipe asks for that shape. Without it the answer is rendered
in the format `environment cli format default` names, whose registered value is
`text`.

`running` says that a cache server is configured. `sessions-synced` counts the
configured sessions supplying a current, unexpired set; each cache row has its
own `synced` flag. During transport rotation, a retained set may still be usable
even though none of the new sessions has synchronized. See `validation-enabled`
in the summary for data availability. `state` is the RTR connection state,
which returns to `idle`
between polls even after a successful sync.
<!-- source: internal/component/bgp/plugins/rpki/ -- RPKI CLI commands (status, cache, roa, summary) -->

## RPKI Validation Events

When the rpki plugin is loaded, it emits validation events that other plugins can subscribe to. A plugin subscribing to `rpki direction received` receives a JSON event for each validated UPDATE:

```json
{
  "type": "bgp",
  "bgp": {
    "peer": {"address": "10.0.0.1", "local": {"address": "10.0.0.2", "as": 65000}, "remote": {"address": "10.0.0.1", "as": 65001}},
    "message": {"id": 42, "type": "rpki"},
    "rpki": {
      "ipv4/unicast": {
        "10.0.1.0/24": "valid",
        "10.0.2.0/24": "invalid"
      }
    }
  }
}
```

When the ROA cache is empty: `"rpki": {"status": "unavailable"}`.
<!-- source: internal/component/bgp/plugins/rpki/ -- RPKI event emission -->

## Merged Events (bgp-rpki-decorator)

The `bgp-rpki-decorator` plugin combines the UPDATE and its RPKI validation
state in one `update-rpki` event. Replace `./my-consumer` with the path to
your consumer.

```ze-bus-external
bus {
    endpoint rpki {
        internal bgp-rpki;
    }
    endpoint rpki-decorator {
        internal bgp-rpki-decorator;
    }
    endpoint adj-rib-in {
        internal bgp-adj-rib-in;
    }
    endpoint my-consumer {
        external { run "./my-consumer"; }
        encoding json;
        receive {
            allow [ bgp:update-rpki ];
        }
    }
}
```

The merged event contains the full UPDATE JSON with an `rpki` section injected:

```json
{
  "type": "bgp",
  "bgp": {
    "peer": {"address": "10.0.0.1", "local": {"address": "10.0.0.2", "as": 65000}, "remote": {"address": "10.0.0.1", "as": 65001}},
    "message": {"id": 42, "type": "update-rpki"},
    "update": {"attr": {"origin": "igp"}, ...},
    "rpki": {"ipv4/unicast": {"10.0.1.0/24": "valid"}}
  }
}
```

If the RPKI validation does not arrive within the timeout (2 seconds), the event is emitted without the `rpki` section (graceful degradation).
<!-- source: internal/component/bgp/plugins/rpki_decorator/register.go -- bgp-rpki-decorator registration -->

## ASPA Path Verification

ASPA (Autonomous System Provider Authorization) checks AS paths against published provider authorizations. Ze uses the RTR v2 wire format from draft-ietf-sidrops-8210bis-27 Section 5.12 and the verification procedures from draft-ietf-sidrops-aspa-verification-28 Section 5. RFC 9582 specifies the ROA profile, not RTR v2.

Verification runs on IPv4 unicast and IPv6 unicast routes only, as draft-ietf-sidrops-aspa-verification Section 6.2 requires. A route of any other address family carries no ASPA state, is not tracked for re-validation, and no ASPA action excludes it.
<!-- source: internal/component/bgp/plugins/rpki/aspa_verify.go -- aspaAppliesTo -->

ASPA is opt-in. Enable it under `rpki / aspa / validation` and configure `role / import` on each participating peer or group. Once enabled, the default policy keeps Invalid routes in the Adj-RIB-In but excludes them from route selection and advertisement. Valid and Unknown routes are accepted unless another configured policy rejects them.

### Configuration

```ze
bgp {
    router-id 192.0.2.254;
    session {
        asn {
            local 65000;
        }
    }
    rpki {
        cache-server 192.0.2.1 {
            port 323;
            source-address auto;
            trusted-network true;
        }
        aspa {
            validation true;
            action {
                invalid reject;
            }
        }
    }
}
```

The configured role describes **Ze's local role**. It selects the procedure for routes received on that session:

| Local `role / import` | Route received from | Procedure |
|---|---|---|
| `provider` | Customer | Upstream |
| `peer` | Peer | Upstream |
| `rs` | Route-server client | Upstream |
| `rs-client` | Transparent route server | Upstream |
| `customer` | Provider | Downstream |

Without a configured role, an ordered nonempty path is Unknown: Ze cannot infer whether the neighbor is a provider or a customer from the AS numbers. ASPA verification is not applied to iBGP UPDATEs.

### ASPA Policy Actions

| Setting | Values | Default | Effect |
|---------|--------|---------|--------|
| `aspa / action / invalid` | reject, log-only, accept | reject | Action when a route's AS_PATH fails ASPA verification |
| `aspa / action / unknown` | accept, reject, log-only | accept | Action when ASPA records are missing for some ASes in the path |

Missing ASPA records produce Unknown, not a false Invalid. Invalid means the procedure found an unauthorized relationship or a structurally invalid path. An ASPA that omits a real provider can therefore make a legitimate path Invalid. Operators can choose `log-only` or `accept` instead of the default `reject`; `log-only` records a warning without making ASPA itself a reason to exclude the route.

Both origin and path policies apply. An ASPA rejection excludes an otherwise ROA-Valid route. Repairing its ASPA state does not override a remaining origin-validation rejection.

### ASPA Validation States

Each route receives one of three ASPA states:

| State | Meaning |
|-------|---------|
| Valid | The applicable upstream path or downstream ramps satisfy the authorization procedure |
| Invalid | The procedure proves an unauthorized path, or the path is empty or contains an AS_SET |
| Unknown | Available authorizations or the configured relationship do not establish Valid or Invalid |

### How It Works

1. The RTR session starts at v2. If the cache names supported v1 in an Unsupported Version response, Ze reconnects at v1; ASPA records are unavailable at that version.
2. The cache sends ASPA PDUs alongside VRPs. An announcement replaces the provider list for one customer AS; a 12-byte withdrawal removes that customer's complete record. An AS0-only list means no authorized providers. AS0 mixed with other providers is an RTR error.
3. The BGP receive path checks the first AS against the neighbor after AS4 reconstruction. A mismatch is treated as withdrawal, except on a local transparent route-server-client session. A neighbor configured as AS_TRANS (23456) on a two-octet session (`asn4 disable`) is checked on the AS_PATH as received, which cannot confirm the reconstructed path's first AS, so ASPA itself marks such a route Invalid unless that first AS is 23456; a local `role import rs-client` is exempt. With ASPA verification enabled, every route from a peer configured `capability { asn4 disable; }` with `remote 23456` whose real AS is four-octet is therefore Invalid, even from a compliant peer whose AS4_PATH is correct, because Ze cannot confirm that the peer is the AS its AS4_PATH names. The plugin logs one warning per such peer with the fix: set the peer's real AS as `session asn remote` and `capability { asn4 enable; }` toward it. The receive path applies RFC 9774: a route whose AS_PATH or AS4_PATH holds an AS_SET or AS_CONFED_SET is treat-as-withdraw, so it never reaches ASPA verification. The ASPA code still answers Invalid for such a path, as RFC 9774 Section 4 restates.
4. ASPA removes consecutive duplicate ASNs. Upstream verification checks authorization from origin toward neighbor; downstream verification compares the authorized and possible ramps from both ends of the path.
5. The result appears as `"aspa-state"` in the RPKI event JSON.

### ASPA Event Format

The `"aspa-state"` field is included alongside per-prefix origin validation results:

```json
{
  "type": "bgp",
  "bgp": {
    "peer": {"address": "10.0.0.1", "local": {"address": "10.0.0.2", "as": 65000}, "name": "upstream", "remote": {"address": "10.0.0.1", "as": 65001}},
    "message": {"id": 42, "type": "rpki"},
    "rpki": {
      "ipv4/unicast": {
        "10.0.1.0/24": "valid"
      },
      "aspa-state": "valid"
    }
  }
}
```

The `"aspa-state"` field is omitted when ASPA verification does not apply, including disabled ASPA and UPDATEs containing only non-unicast families. In a mixed-family UPDATE, it describes the IPv4 and IPv6 unicast routes, not the other families sharing that event. An enabled verifier with an empty ASPA cache reports Unknown for a multi-AS path, not an omitted state.

### Re-validation on Cache Change

Routes retain their received attributes and normalized AS_PATH. When ASPA data changes, Ze re-evaluates affected routes and emits updated states. A configured rejection makes the retained route ineligible and withdraws any advertisement; it does not delete the Adj-RIB-In copy. If later cache data makes both configured validation policies accept the route, it becomes eligible and can be advertised again without a new UPDATE from the neighbor. Withdrawals, replacement UPDATEs, and session teardown prevent old cache decisions from restoring obsolete routes.

### Testing ASPA

The `le mock rtr` command supports ASPA records with the `--aspa` flag:

```
le mock rtr --port 3323 \
    --vrp 10.0.0.0/8,24,65001 \
    --aspa 64502:64501 \
    --aspa 64501:64500
```

The format is `customer:provider1,provider2,...` (repeatable). When ASPA records are present, the mock server uses RTR v2. Seven functional tests cover ASPA: `rpki-aspa-valid.ci`, `rpki-aspa-invalid.ci`, `rpki-aspa-unknown.ci`, `rpki-aspa-disabled.ci` for verification states, and `rpki-aspa-policy-reject.ci`, `rpki-aspa-policy-logonly.ci`, `rpki-aspa-policy-unknown-reject.ci` for policy enforcement.

### Testing Cache Failover

`le mock rtr` answers every Reset Query and Serial Query with its whole set, so
two of them stand in for a preferred and a standby cache. Ze keys each
`cache-server` entry by its address, so the two caches listen on different
addresses rather than different ports:

```
le mock rtr --address 127.0.0.1 --port 3323 --vrp 10.0.0.0/8,24,65001 \
    --refresh 1 --retry 1 --outage-start preferred.down --outage-release preferred.up
le mock rtr --address 127.0.0.2 --port 3323 --vrp 10.0.0.0/8,24,65999 \
    --refresh 1 --retry 1
```

| Flag | Default | Effect |
|------|---------|--------|
| `--address` | `127.0.0.1` | IP address to listen on |
| `--refresh`, `--retry` | 3600, 600 | Refresh and Retry Intervals in seconds, sent in End of Data |
| `--outage-start FILE` | none | Close the listener once FILE exists, so the router's next connection is refused |
| `--outage-release FILE` | none | Listen again on the same address and port once FILE exists. The two outage flags go together |

The test writes the start file once it has seen the state it needs from the
preferred cache, so the outage follows what the test observed rather than a
clock. Creating the release file ends the outage, and the router fails back to
the preferred cache at its Retry Interval. Each file is waited for at most 30
seconds. `le mock rtr help` prints every flag.
<!-- source: internal/test/mock/rtr/rtr.go -- Run, rtrMockOutage -->

## Testing RPKI Locally

The `le mock rpki` command starts a deterministic mock RTR server that auto-generates VRPs based on the first octet of each /8 prefix:

```
le mock rpki --port 3323
```

For a short local outage exercise, `le mock rpki --refresh 2 --retry 1`
advertises two-second refresh and one-second retry intervals. Defaults remain
3600 and 600 seconds. Refresh accepts 1 through 86400, and retry accepts
1 through 7200. Expiration is the larger of 7200 seconds or one second beyond
either requested timer, as required by [RFC 8210, Section 6](https://www.rfc-editor.org/rfc/rfc8210#section-6).
<!-- source: internal/test/mock/rpki/rpki.go -- Run, newRPKITimers -->


Validation states are predictable (for routes from AS 65001 with default flags):

| First octet | Modulo | State | Example |
|-------------|--------|-------|---------|
| 0, 3, 6, 9... | %3 == 0 | Valid | 9.0.1.0/24 |
| 1, 4, 7, 10... | %3 == 1 | Invalid | 10.0.1.0/24 |
| 2, 5, 8, 11... | %3 == 2 | NotFound | 11.0.1.0/24 |

The demonstration adds the cache, policy and transit receive binding through
one live SSH candidate. Transit negotiates Route Refresh at boot, before it
announces the three routes. Its base RIB binding can send routes; no RPKI
binding is present until the live commit. The validator checks all three
retained routes and their validation states. It also requires exactly one
connection in the external transit fixture's log, which a replaced Ze peer
cannot reset. The wrong-origin VRP explains why the Invalid route is ineligible.
<!-- source: demos/terminal/topics/rpki/configure.tape -- live sections -->
<!-- source: internal/le/site/terminaldemo/scenarios_routing.go -- checkTopicRPKI, requireRPKITransit -->

The outage captures a pre-stop log boundary, then stops only the local RTR
service. Ze polls and closes its RTR transport, so `idle` alone does not prove
failure. A warning newer than that boundary diagnoses this outage, beside
cache and status output. Cached VRPs remain usable until their lease expires.
After restart, the validator requires `rtr: sync complete` newer than this
outage's recorded failed poll, not merely unchanged cached data or an old
failure/recovery pair. Equal whole-second log timestamps do not prove order;
the check waits for a strictly newer event.
<!-- source: internal/component/bgp/plugins/rpki/rtr_session.go -- cacheGroup.poll, syncOnce, Snapshot -->
<!-- source: demos/terminal/topics/rpki/show.tape -- cache outage and recovery -->
<!-- source: internal/le/site/terminaldemo/validate_policy_evidence.go -- beginRPKIOutage, rpkiCycleEvent, checkTransitConnectionLog -->


### Demo: Check who can announce a route

Resource Public Key Infrastructure (RPKI) lets the holder of an address block say which network may announce it. We’ll check three routes, then see what happens when Ze loses access to those records.

[Download the asciicast recording](../../../../assets/demos/rpki.cast?v=79b57e0263) · [Plain-text transcript](../../../../assets/demos/rpki.txt?v=f9c04f0001)

Recorded with Ze a16790b4c3 in a Linux namespace lab using Ze recorder. Duration: 2 minutes 59 seconds.

```console
RPKI: live policy, failure diagnosis and recovery

The lab has one running Ze, transit AS 65001 and a local test RTR cache.
Before the change, inspect show bgp rpki | status and the retained transit routes.
Transit negotiated Route Refresh at boot; no RPKI topic binding was preloaded.

$ ze-demo card topic-rpki lab
$ ze cli -c 'show bgp rpki | status | yaml | no-more'
$ ze cli -c 'show rib bgp | adj-rib-in | no-more'

In the SSH editor, load the cache, validation policy and transit binding sections:
$ ze-demo card topic-rpki overview
$ sshpass -e ssh ze-demo
ze> configure
ze# load file absolute merge topics/rpki/1-cache.conf
ze# show | compare
ze# load file absolute merge topics/rpki/2-policy.conf
ze# show | compare
ze# load file absolute merge topics/rpki/3-attach.conf
ze# show | compare
ze# commit now
ze# exit
ze> exit

Inspect show bgp rpki | status, show bgp rpki | summary and show rib bgp | adj-rib-in.
The expected states are Valid for 9.43.0.0/24, NotFound for 11.43.0.0/24,
and Invalid for 10.43.0.0/24. Invalid remains visible but ineligible.
show bgp rpki | roas | limit prefix 10.43.0.0/24 explains the origin mismatch: the VRP names
AS 65099 while transit announces AS 65001.

$ ze-demo card topic-rpki proof
$ ze cli -c 'show bgp rpki | status | yaml | no-more'
$ ze cli -c 'show bgp rpki | summary | yaml | no-more'
$ ze cli -c 'show rib bgp | adj-rib-in | yaml | no-more'
$ ze-demo card topic-rpki origin
$ ze cli -c 'show bgp rpki | roas | limit prefix 10.43.0.0/24 | yaml | no-more'

Capture this outage's log boundary, then stop only the RTR service with
ze-demo run showcase-lab control rtr-cache stop.
Use show log recent | limit component bgp.rpki, show bgp rpki | cache and show bgp rpki | status to
diagnose a failed poll newer than that boundary. Idle is the state between polls, not
proof of an outage. The last complete VRP set remains valid until expiry.

$ ze-demo card topic-rpki failure
$ ze-demo run showcase-lab control rtr-cache stop
$ ze cli -c 'show log recent | limit component bgp.rpki | limit level warn | first 3 | yaml | no-more'
$ ze cli -c 'show bgp rpki | cache | yaml | no-more'
$ ze cli -c 'show bgp rpki | status | yaml | no-more'

Restart the cache with ze-demo run showcase-lab control rtr-cache start.
Require a sync-complete log strictly newer than this outage's failed poll and
recheck the route states. show bgp peer | limit peer transit exposes its counter;
the external fixture must also have accepted exactly one connection over the
whole chapter, so replacing a Ze Peer cannot hide a reconnect.

$ ze-demo card topic-rpki recovery
$ ze-demo run showcase-lab control rtr-cache start
$ ze cli -c 'show log recent | limit component bgp.rpki | first 4 | yaml | no-more'
$ ze cli -c 'show bgp rpki | status | yaml | no-more'
$ ze cli -c 'show bgp peer | limit peer transit | yaml | match connections-established | no-more'

These are the authored walkthrough steps. Runtime validation and recording
must succeed before this source is published as a recording.
```


## Without RPKI

When the rpki plugin is not loaded, routes flow directly into Adj-RIB-In without an RPKI pending state or validation delay. The plugin enables the validation gate when startup or a configuration change adds a cache server. Removing the last cache server disables the gate and releases retained routes from RPKI policy.
<!-- source: internal/component/bgp/plugins/adj_rib_in/ -- adj-rib-in validation gate -->

## Troubleshooting

| Symptom | Cause | Fix |
|---------|-------|-----|
| Routes delayed 30s then accepted | RPKI validation callback missing or unresponsive | Check process bindings and plugin logs; an empty or expired cache returns NotFound without this delay |
| All routes Invalid | Wrong cache server data, or origin AS mismatch | Check `show bgp rpki \| roas` output, verify VRP coverage |
| No VRPs loaded | Cache empty or RTR synchronization failed | Check `show bgp rpki \| status` and plugin logs; for TLS, check the named credentials, certificate chains, and DNS reference name |
| Routes accepted without validation | `bgp-rpki` endpoint not loaded or peer excluded by a `bus` filter override | Ensure `bgp-rpki` is loaded and no `bus` block excludes `/bus/endpoint/rpki` from receiving `bgp:update` and `bgp:state`; widening a peer's receive-only bus filter applies to a running session without resetting it when the peer supports Route Refresh or has announced no route yet; a peer without Route Refresh that has announced routes is restarted (see Bus Delivery) |


### Decisions queued across source cleanup

RPKI's worker checks the original owner and connection again when it dispatches
its copied batch. An admitted current UP-to-DOWN lifetime permits an initial
decision, including one that could not acquire a tracker slot. Otherwise the
decision must still match the current original route in the origin tracker.
GR-retained routes remain revalidatable, while terminal removal, physical DOWN
and GR expiry remove the inputs they actually retire. These transitions join
an already admitted `BatchValidate` request before acknowledging cleanup.
Cleanup does not increment the configuration generation or invalidate useful
siblings. The existing lifetime ledger and route trackers supply the check;
no completed-source registry or tombstone is kept. The socket and direct SDK `batch-validate` requests use the same admission and
join. Their engine operation forwards the batch to the registered
receive-store command owner, including when that owner runs forked under a
configured alias, with one command for each network instance the batch names. It
refuses a missing owner or a failed answer rather than applying decisions to a
daemon-local store. When one instance fails, the others still get their verdicts,
and the error names the instances whose verdicts are not confirmed.

An empty validation batch still enters the receive store's normal mutation
admission. It refuses a removed, stopped or terminally failed owner, and must
settle older owed validation publication before it can acknowledge zero new
decisions. Empty input does not bypass that lifecycle boundary.
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_commands.go -- batchValidateCommand -->

<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- dispatchBatch, handlePeerDown -->
<!-- source: internal/component/bgp/plugins/rpki/retained_validation.go -- validationSourceAdmitted, handleRetainedValidationEvent -->

### Driving complete mock RTR sets

For tests which change ROAs while a BGP source is down, `le mock rtr
--vrp-file retained-vrps.txt --refresh 1 --retry 1` reads a complete current
snapshot. Its first line is a nonzero uint32 serial; each later line uses
`prefix,maxlen,asn`. The file is limited to 64 KiB. Malformed ranges, duplicate
records and a combination with `--vrp` or `--aspa` are refused. Write a new
snapshot under a sibling name, then rename it over the current file so a query
cannot read a partial write.

File mode accepts only a 12-byte Serial Query or an 8-byte Reset Query.
A malformed declared length closes that connection before reading a body or
answering a query; a complete Serial Query carrying zero remains valid.
Fixed mode keeps its whole-set responder for both normal query forms.
<!-- source: internal/test/mock/rtr/rtr.go -- rtrMockHandleConn -->

An unchanged Serial Query receives an empty delta. A changed serial receives
Cache Reset, followed by the complete current set when the router sends Reset
Query. This removes obsolete VRPs without keeping a second snapshot history.
`--sync-release` still gates the first reply. Refresh and retry are the real
protocol timers; the observer waits for `show bgp rpki | cache` to publish the
requested serial and checks the resulting received-route and socket state.
<!-- source: internal/test/mock/rtr/current_vrps.go -- rtrMockReadVRPs, rtrMockFileQuery -->


## Related tasks

- [Select a source address](https://ze-software.net/release/master/guides/configuration-model/#outbound-source-address) — Bind an outgoing connection to a local IP.
- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/) — Control which routes a peer sends and accepts.
- [Check policy results](https://ze-software.net/release/master/guides/bgp-policy/#verify-policy) — Inspect accepted and advertised routes.


## Feature overview

- [RPKI and ASPA](https://ze-software.net/release/master/features/#feature-rpki) — Check route origins and provider paths against validation data.


## Implementation evidence

- [RPKI Per-Peer Action](https://ze-software.net/release/master/reference/feature-status/#feature-rpki-per-peer-action) — Check support, known limits and tests.
- [RPKI ASPA Policy Enforcement](https://ze-software.net/release/master/reference/feature-status/#feature-rpki-aspa-policy-enforcement) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
