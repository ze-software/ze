# BMP (BGP Monitoring Protocol)

<!-- source: internal/component/bgp/plugins/bmp/bmp.go -- bmpPlugin -->
<!-- source: internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang -- YANG config -->

Ze implements RFC 7854 BMP in both directions: as a **receiver** (accepting
feeds from routers) and as a **sender** (streaming state to collectors).

Both halves follow a reload. A commit that changes receiver listeners binds
every added address before closing any removed address. If one bind fails,
the commit is refused and the previous listeners and session limits stay in
force. A sender change bounces the affected collector sessions.
<!-- source: internal/component/bgp/plugins/bmp/receiver.go -- applyReceiverConfig -->
<!-- source: internal/component/bgp/plugins/bmp/bmp.go -- registerCallbacks -->

A Peer Down
carries the Data its reason code requires: RFC 7854 Section 4.9 draws the field
as present for reasons 1, 2 and 3, so a session ze closed by NOTIFICATION
carries that PDU and one ze closed without carries the two-octet code of the
RFC 4271 FSM event that closed it (Event 8, AutomaticStop, is `0008`). A session
whose transport ended with no NOTIFICATION is reason 4, which RFC 7854 says
"includes any unexpected termination of the transport session", and carries no
Data. A Graceful Restart peer that ze drops because its forwarding is congested
is reason 2 with Event 18 (`0012`): ze closed that transport itself, with no
NOTIFICATION, and the peer keeps its routes under Graceful Restart.

## Configuration

BMP receiver is configured under `environment { bmp { ... } }` (like SSH,
web, looking glass). Sender config lives under `bgp { bmp { ... } }`.

The BMP receiver runs in the default instance only. Outbound BMP sender
collectors default to the `"default"` instance, or name a `network-instance`
whose VRF device dials that collector without falling back to the default
router if the device is absent. When a named VRF device is missing or recreated,
`vrffollow` tears down active sender collector sessions on that instance, raises
`doctor-listener-instance-device` while waiting, and wakes and reconnects
immediately once the VRF device returns. Each collector entry requires
`source-address`: an IP address on the router, or `auto` to let the operating
system choose (`0.0.0.0` and `::` are refused). Ze refuses a receiver `ip` that
only an interface of a named [network instance](../network-instances/index.md) has, and
refuses a collector `source-address` belonging to a different network instance
than that collector's configured `network-instance`. At `ze start`, a collector with no
usable `source-address` stays in the configuration and is not contacted, and BGP
sessions are unaffected. If the router does not hold a collector's configured
address, the collector stays down and retries while logging both the collector
name and the address, without dialing from another address. `ze doctor` probes
each collector from its written `source-address` and `network-instance` and reports a missing or
invalid source without sending a probe.
<!-- source: internal/component/bgp/plugins/bmp/register.go -- init -->
<!-- source: internal/component/bgp/plugins/bmp/vrf_follow.go -- reconcileVRFFollower -->
<!-- source: internal/core/vrffollow/report.go -- ReportWaiting, CodeListenerInstanceDevice -->
<!-- source: internal/plugins/networkinstance/validate.go -- listenAddressUse -->

### Receiver

The receiver listens for TCP connections from BMP-enabled routers.
Configured under `environment` to follow ze's service listener pattern.

```ze
environment {
    bmp {
        enabled true;
        server default {
            ip 0.0.0.0;
            port 11019;
        }
        max-sessions 100;
    }
}
```

<!-- source: internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang -- environment augment -->

| Field | Default | Description |
|-------|---------|-------------|
| `enabled` | false | Enable BMP receiver |
| `server` | - | Named listener endpoints (key: name) |
| `ip` | 0.0.0.0 | Listen IP address |
| `port` | 11019 | Listen TCP port (IANA assigned for BMP) |
| `max-sessions` | 100 | Maximum concurrent BMP sessions (1-1000) |
| `route-action` | monitor | `monitor` is the only value: routes go to the BMP RIB for visibility, never to best-path or the FIB |

<!-- source: internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang -- environment augment, route-action -->

Multiple listeners are supported (same pattern as SSH/web):

```ze
environment {
    bmp {
        enabled true;
        server ipv4 {
            ip 192.0.2.1;
            port 11019;
        }
        server ipv6 {
            ip "2001:db8::1";
            port 11019;
        }
    }
}
```

Port conflicts with other ze listeners are detected at config commit time
via the YANG `ze:listener` extension. The BMP receiver binds `::` dual-stack,
so `::` alone already accepts IPv4 collectors on its port; `::` beside
`0.0.0.0` (or any IPv4 address) on one port is refused, because the IPv4
bind could never succeed (see `docs/guide/configuration.md`, "Named Listeners").
<!-- source: internal/component/bgp/plugins/bmp/receiver.go -- bindReceiverListeners -->
<!-- source: internal/component/config/listener.go -- dualStackPair -->

Receiver startup installs all requested listeners or returns a configuration
error without leaving a partial set. If a configured BMP receiver cannot bind
a requested listener at boot, Ze exits with status 1. This also applies when
the configured BMP process runs separately. Once the process is running, its
[plugin failure policy](../plugins/index.md#when-a-plugin-fails) determines what Ze
does if it exits. A refused reload keeps the accepted configuration, listener
sockets and sessions. A successful reload keeps unchanged sockets and their sessions.
Closing a removed listener stops new connections; sessions it already accepted
continue. If the kernel cannot bind a replacement while the old listener is
active, such as an incompatible specific-address and wildcard pair on one
port, the replacement is refused and the old listener stays active. Resolve
the bind conflict or remove the named server
entry before committing again. The refusal names the endpoint and prints the
exact repair command.
<!-- source: internal/component/bgp/plugins/bmp/receiver.go -- applyReceiverConfig, bindReceiverListeners -->

BMP uses unauthenticated, unencrypted TCP. Listener addresses, per-service
`allow-from`/`deny-from` [source access lists](../source-access-lists/index.md) under
`environment bmp` (closed at `Accept`, counted in `ze_bmp_source_refused_total`),
and firewall rules should restrict access to the monitoring network. RFC 7854
Section 11 recommends IPsec tunnel protection where transport security is
needed; BMP configuration does not itself configure IPsec.
<!-- source: internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang -- uses policy:source-access -->
<!-- source: internal/component/bgp/plugins/bmp/metrics.go -- metricBMPSourceRefused -->

### Sender

The sender connects to one or more external BMP collectors and streams
ze's own BGP peer state changes and route updates.

```ze
bgp {
    router-id 192.0.2.1;
    session {
        asn {
            local 65000;
        }
    }
    bmp {
        sender {
            collector monitoring-station {
                address 10.0.0.100;
                port 11019;
                source-address auto;
            }
            route-monitoring-policy pre-policy;
            loc-rib true;
            statistics-timeout 0;
        }
    }
}
```

Load the `bgp-bmp` internal plugin as a bus endpoint. It automatically receives
the OPEN, session-state, and UPDATE events it registered for across BGP peers;
add a `bus` block only if you want to restrict monitoring to specific peers:

```ze
bgp {
    router-id 192.0.2.1;
    peer monitored-peer {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session {
            asn { local 65000; remote 65001; }
            family { ipv4/unicast { prefix { maximum 1000; } } }
        }
    }
}
bus {
    endpoint bgp-bmp {
        internal bgp-bmp;
        receive {
            from [ /bgp/peer/monitored-peer ];
        }
    }
}
```

Use the peer's normal connection and session configuration. Enable
BMP before establishing that BGP session, because replay depends on observing
the OPEN exchange and subsequent updates. Widening BMP monitoring to an already
established peer requires that BGP peer to reconnect before it can be monitored.

<!-- source: internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang -- sender container -->

| Field | Default | Description |
|-------|---------|-------------|
| `collector` | - | Named collector endpoints (key: name) |
| `address` | (required) | Collector IP address |
| `port` | 11019 | Collector TCP port |
| `source-address` | (required) | Source IP address for outbound BMP connections, or `auto` (`0.0.0.0` and `::` are refused) |
| `network-instance` | default | Network instance whose VRF device dials this BMP collector |
| `route-monitoring-policy` | all | `pre-policy` (Adj-RIB-In), `post-policy` (Adj-RIB-Out, RFC 8671), or `all` |
| `adj-rib-out-pre-policy` | false | Stream pre-policy Adj-RIB-Out candidate UPDATEs with flags O=1 and L=0 before outbound policy runs (RFC 8671 Section 5.2) |
| `route-mirroring` | false | Stream verbatim copies of every BGP message as Route Mirroring (RFC 7854 Section 4.7) |
| `loc-rib` | false | Stream local RIB best-path changes as Loc-RIB Route Monitoring (RFC 9069, Peer Type 3) |
| `statistics-timeout` | 0 | Seconds between Statistics Reports (RFC 7854 Section 4.8). 0 sends none |

The sender reconnects automatically with exponential backoff (30s to 720s)
per RFC 7854 recommendations.

Use the internal BMP plugin for `loc-rib true`. Runtime startup and reload
require the live BGP RIB event bus and refuse this mode when that feed is
unavailable, before starting BMP sessions. The current external process has
no transport for this feed. Replace that separate or external instance with an
in-daemon endpoint: `bus { endpoint bmp { internal bgp-bmp; } }`. Offline configuration parsing
checks syntax independently of this runtime capability.

<!-- source: internal/component/bgp/plugins/bmp/locrib_runtime.go -- validateLocRIBRuntimeConfig -->
<!-- source: internal/component/bgp/plugins/bmp/bmp.go -- bmpPlugin.registerCallbacks -->

## CLI Commands

| Command | Description |
|---------|-------------|
| `ze show bmp \| sessions` | Show receiver sessions, identity, uptime and ordered `initiation-strings` |
| `ze show bmp \| peers` | Show monitored peers, OPEN address families, ordered information strings, each peer's `rib-peer` (the key its pre-policy Adj-RIB-In routes are stored under, which `show rib bmp \| limit peer <key>` takes) and `rib-feeds`: each stream the router has sent routes on for the peer since its Peer Up, with the key that stream's routes are stored under |
| `ze show bmp \| collectors` | Show sender collector connection status |
| `ze show rib bmp` | Show all BMP-monitored routes (shorthand for `ze show rib \| limit protocol bmp`; identical to `ze show bmp \| rib`) |

## Protocol Details

### Message Types

Ze handles all 7 BMP message types defined in RFC 7854:

| Type | Receiver | Sender |
|------|----------|--------|
| Initiation (4) | Requires sysName/sysDescr and preserves information string order | Sends system identity on connect |
| Termination (5) | Requires a two-byte Reason and closes the session | Sends administrative Reason 0 before disconnect |
| Peer Up (3) | Tracks monitored peer | Sends on BGP Established |
| Peer Down (2) | Marks peer down | Sends on BGP session close, only for a peer whose Peer Up was sent (RFC 7854 Section 3.3) |
| Route Monitoring (0) | Decodes inner BGP UPDATE | Wraps received UPDATEs |
| Statistics Report (1) | Validates framing and logs peer/count metadata | Sends one per established peer every `statistics-timeout` seconds, with the O flag cleared (RFC 8671 Section 6.2) |
| Route Mirroring (6) | Validates TLVs and logs peer/count metadata | Wraps every BGP PDU when `route-mirroring` is on |

### Receiver Behavior

- Validates BMP version 3; rejects other versions
- Malformed BMP headers, enclosing lengths or required body fields close that session
- Malformed inner BGP messages are logged; session stays open
- Session count capped at `max-sessions`
- 30-second read deadline ensures clean shutdown
- Requires both Initiation identity TLVs, including when their values are empty
- Requires a two-byte Termination Reason
- Requires the BGP Message TLV to be last in Route Mirroring and present with Information code 0 (Errored PDU)
- Requires a nonempty Statistics Report whose count matches its TLVs; unknown stat types and unexpected stat values are ignored
- Reports Information strings in received order, including duplicates
- Keeps separate Loc-RIB peer reports for each distinguisher and BGP ID, so an old identity's Peer Down cannot mark its replacement down
- Reads the per-peer header A flag: a Route Monitoring UPDATE from a peer
  reported with A set carries a two-octet AS_PATH (RFC 7854 Section 4.2), and
  is reconciled to four-octet AS_PATH and AGGREGATOR, merging any AS4_PATH, by
  the same RFC 6793 procedure a BGP session runs on an UPDATE from a two-octet
  speaker. One whose AS path cannot be read is dropped and reported as
  malformed. A Loc-RIB Instance Peer has no A flag (RFC 9069 Section 4.2), so
  that bit is ignored for it
- Keeps the pre-policy (L=0) and post-policy (L=1) Adj-RIB-In streams and the
  Adj-RIB-Out (O=1, RFC 8671) streams of one peer apart, each under its own
  RIB key (see Route Lifecycle), so one never replaces another's copy of a
  prefix
- A Ze defect one router's message reaches ends only that router's session: the
  connection closes with nothing sent back (RFC 7854 Section 3.2: "No BMP
  message is ever sent from the monitoring station to the monitored router."),
  its routes are withdrawn as at any session end, and the other routers'
  sessions continue. Ze logs it at ERROR with the router, the message type and
  the stack, counts it in `ze_task_panics_total{component="bmp",task="receive"}`,
  and writes a crash record that `ze show crashes` lists
- If reading a BMP message body fails on an active session, Ze logs a warning
  with the router address and cause, closes that session, and raises
  `doctor-bmp-receiver-session-error` under `doctor-recent-events` with
  `ze show bmp | sessions` as the fix
- If injecting a Route Monitoring UPDATE into the BMP RIB fails, Ze increments
  `ze_bmp_route_inject_errors_total{peer}`. It logs a warning at most once per
  minute for each peer key and raises `doctor-bmp-rib-sync-failed` with
  `ze show bmp | peers` as the fix. Failed RIB route withdrawals during peer down,
  termination, or session end also log a warning and raise
  `doctor-bmp-rib-sync-failed`. Clean plugin shutdown skips these warnings
<!-- source: internal/component/bgp/plugins/bmp/bmp.go -- bmpPlugin.handleSession; internal/component/bgp/plugins/bmp/panic_guard.go -- bmpPanics -->
<!-- source: internal/component/bgp/plugins/bmp/error_report.go -- reportReceiverRIBSyncFailure, reportReceiverSessionError -->
<!-- source: internal/component/bgp/plugins/bmp/metrics.go -- SetMetricsRegistry, incRouteInjectErrorMetric -->


### Sender Behavior

If a Loc-RIB update cannot be encoded or queued for a connected collector, Ze
logs a warning with the collector and the original error, and continues sending
to the other collectors. It also raises a coded error event through the plugin
report route (`doctor-bmp-sender-delivery-failed` for a delivery failure,
`doctor-bmp-loc-rib-inert` when Loc-RIB monitoring cannot encode or start),
which `show errors` and the daemon's `show doctor` expose even when `bgp-bmp`
runs in a separate process. Live receiver and sender state—including unbound
receiver listeners (`doctor-bmp-receiver-not-listening`), routers refused at
`max-sessions` until a session is free (`doctor-bmp-receiver-full`), collectors
that failed to connect or closed an established session
(`doctor-bmp-collector-down`), aborted initial Adj-RIB
snapshots (`doctor-bmp-snapshot-aborted`), inert Loc-RIB monitoring
(`doctor-bmp-loc-rib-inert`), and, when a collector is configured, established
peers not reported to collectors (`doctor-bmp-peer-not-reported`)—is reported
directly by `bgp-bmp`'s runtime doctor check (`bgp-bmp-runtime`). When no daemon
answers, `ze doctor` binds each receiver address itself. An address already in
use is then a warning, because a running Ze may hold it. Run `ze show bmp | collectors` or
`ze show bmp | sessions` to inspect the sessions.
<!-- source: internal/component/bgp/plugins/bmp/bmp_locrib.go -- bmpPlugin.handleBestChange -->
<!-- source: internal/component/bgp/plugins/bmp/doctor_runtime.go -- bmpPlugin.runtimeDoctorCheck, bmpDoctorDeclarations -->
<!-- source: internal/component/bgp/plugins/bmp/doctor_receiver.go -- checkBMPReceiverListen, receiverNotListening -->
<!-- source: internal/component/doctor/checks_recent_events.go -- checkRecentEvents, recentEventsDiagnostic -->

If writing or queuing a BMP sender message fails for a collector, Ze increments
`ze_bmp_message_drops_total{collector,message,reason}`. This covers Peer Up,
Peer Down, Route Monitoring, Route Mirroring, Loc-RIB Peer Up, Loc-RIB Route
Monitoring, Loc-RIB End-of-RIB, Loc-RIB Peer Down, Statistics Report, and drain
writes. Ze logs a warning at most once per minute for each collector and message
kind, and raises `doctor-bmp-sender-delivery-failed` under
`doctor-recent-events` with `ze show bmp | collectors` as the fix. During a
configuration bounce, a failed Peer Down write aborts the incomplete Adj-RIB
replay for that collector instead of continuing to the next peer. Clean plugin
shutdown skips these warnings.

A message for a collector that is not connected is only counted, under the
reason `disconnected`, with no warning and no doctor event. The failed
connection attempt is logged on its own. Most of what the collector missed is
sent when it connects: a Peer Up for every established peer with its current
route snapshot, the Loc-RIB Peer Up, and a fresh Loc-RIB dump. A peer that went
down meanwhile was never reported up on the new session, so no Peer Down is
owed, and the next Statistics Report carries the current counters. Route
Mirroring messages produced while the collector is disconnected are lost: they
are not sent again, and only
`ze_bmp_message_drops_total{message="route-mirroring",reason="disconnected"}`
records them. With `loc-rib true`, the first Loc-RIB dump runs at start, before
any collector has connected, so a normal start counts those messages and stays
quiet.
<!-- source: internal/component/bgp/plugins/bmp/error_report.go -- reportSenderWriteFailure, countSenderDrop -->
<!-- source: internal/component/bgp/plugins/bmp/bmp_events.go -- bmpPlugin.primeSender -->
<!-- source: internal/component/bgp/plugins/bmp/sender_config.go -- onPrimed, onConnected -->
<!-- source: internal/component/bgp/plugins/bmp/bmp_events.go -- bmpPlugin.bounceMonitoredPeers -->
<!-- source: internal/component/bgp/plugins/bmp/metrics.go -- SetMetricsRegistry, incMessageDropMetric -->

- Sends Initiation with the system identity on each connection
- Sends Peer Up with the cached sent and received OPEN messages for every established BGP peer, followed by its current route snapshot and per-family End-of-RIB
- Reports the actual established TCP local and remote ports in Peer Up, including the active opener's ephemeral port
- Sends Peer Down on session close or detach only for a peer whose Peer Up was sent (RFC 7854 Section 3.3: "If any BGP peers for which Peer Up messages were sent transition out of the Established state, corresponding Peer Down messages are sent."), with that peer's identity and mapped reason code, even after BGP has cleared the negotiated router ID. A peer with no cached OPENs, such as one on a binding without `open`, gets neither a Peer Up nor a Peer Down
- Wraps received BGP UPDATEs as Route Monitoring (pre-policy, Adj-RIB-In)
- Wraps sent BGP UPDATEs as Route Monitoring with O+L flags (post-policy, Adj-RIB-Out, RFC 8671)
- With `adj-rib-out-pre-policy true`, streams pre-policy Adj-RIB-Out candidate UPDATEs with O=1 and L=0 flags before outbound policy runs (RFC 8671 Section 5.2). Unknown mandatory attributes such as next hop encode as zero or empty length
- With `route-mirroring true`, wraps every BGP message (OPEN, UPDATE, NOTIFICATION,
  KEEPALIVE, ROUTE-REFRESH, both directions) as Route Mirroring (RFC 7854 Section 4.7).
  The O flag follows the direction, as it does for Route Monitoring. An OPEN,
  UPDATE or ROUTE-REFRESH that Ze refuses because the session state does not
  allow it is not mirrored
- With `statistics-timeout` set to a nonzero number of seconds, sends one
  Statistics Report per established BGP peer, to every collector, at that
  interval. Each report carries RFC 7854 Section 4.8 Stat Type 13, "Number of
  duplicate update messages received", as a 4-byte counter. That is the one
  statistic ze measures: a received UPDATE body that repeats the body received
  just before it counts as a duplicate, and is not streamed again. An attribute
  change followed by a return to an earlier value is a new update, streamed and
  not counted. Sent bodies do not increment the counter. Peer Down and a
  configuration bounce reset it
- Clears the O flag on a Statistics Report, which RFC 8671 Section 6.2 requires
  because the report belongs to neither RIB
- Route-monitoring-policy controls which direction(s) are streamed
- Preserves a route's recorded receipt timestamp on replay; unavailable timestamps and snapshot completion markers carry zero
- With `loc-rib true`, streams local RIB best-path changes as Loc-RIB Route
  Monitoring (RFC 9069, Peer Type 3): one Loc-RIB Peer Up per RIB instance
  carrying a fabricated BGP OPEN in both the sent and the received field, the
  router's own 4-octet ASN as Peer AS and the local router-id as Peer BGP ID, a
  full-table dump, and a Loc-RIB Peer Down with reason code 6 (RFC 9069
  Section 5.3) on shutdown and on the commit that turns `loc-rib` off. RFC 9069
  Section 5.2 requires that OPEN and its capabilities: "This is a fabricated BGP
  OPEN message. Capabilities MUST include the 4-octet ASN and all necessary
  capabilities to represent the Loc-RIB Route Monitoring messages." Ze
  advertises the 4-octet ASN capability, one address-family capability per
  family the dump delivers, and the Extended Next Hop capability (RFC 8950) for
  IPv4 unicast with an IPv6 next hop, and nothing else. The last one is there
  because an IPv4 best path learned with an IPv6 next hop travels in
  MP_REACH_NLRI with AFI 1, which a collector decodes only under that capability
- Reads that ASN and that router-id from `bgp session asn local` and `bgp
  router-id`, and from nowhere else. Both leaves are required, so a configured
  ze always knows its own identity, and it knows it before any BGP peer comes
  up. That is the case RFC 9069 Section 1.1 exists to serve, a Loc-RIB monitored
  where there are "no preexisting BGP peers": a router that read its identity
  off an established session would have none to read. Ze sends no Loc-RIB
  message at all while the identity is unknown, and logs why, rather than
  sending a Peer AS of 0 from router 0.0.0.0
- Names that Loc-RIB `global` in a VRF/Table Name Information TLV (type 3) on
  the Peer Up, and repeats the TLV after reason code 6 on the Peer Down. RFC
  9069 Section 5.2.1: "The default value of "global" MUST be used for the
  default Loc-RIB instance with a zero-filled distinguisher", and Section 5.3:
  "The VRF/Table Name informational TLV MUST be included if it was in the Peer
  Up." Ze runs one Loc-RIB, the default instance, and its distinguisher is zero
- Timestamps a Loc-RIB message with the time its routes entered the Loc-RIB, and
  with ZERO where that time is unknown. RFC 9069 Section 5.1: "If zero, the time
  is unavailable." An incremental best change is delivered on the goroutine that
  installed it, so it carries a real time; the initial full-table dump, the Peer
  Up, the Peer Down and the End-of-RIB marker each carry zero rather than a
  wall-clock read that would date every replayed route to the collector's
  connection

<!-- source: internal/component/bgp/plugins/bmp/bmp_locrib.go -- locRIBPeerHeader, fabricateLocRIBOpen, ensureLocRIBPeerUp, sendLocRIBPeerDown -->

#### System Identity

`sysName` uses `system.host`, or the operating-system hostname when that leaf is
absent. `system.domain` qualifies an unqualified, nonempty name. An explicitly
empty name remains empty, as permitted by the MIB-II definition. `sysDescr`
contains the Ze version and the operating system name, release and hardware
architecture returned by `uname`. These are Ze's MIB-II identity values; Ze has
no separate SNMP provider.

Identity values must fit MIB-II's 255-byte ASCII strings. A source or validation
error prevents the Initiation from being sent and is logged. A system identity
configuration change takes effect on the next collector connection; it does not
interrupt existing sessions.

<!-- source: internal/component/bgp/plugins/bmp/system_identity.go -- readSystemIdentity -->

#### A Config Change Bounces the Peers, Not the Session

RFC 8671 Section 7.2 says a change that alters the behavior of an existing BMP
session MUST bounce that session with a Peer Down and Peer Up sequence. Ze
bounces the peers inside the session and leaves the session itself up: each
BGP peer reported up gets a Peer Down with reason 5 (configuration reasons)
followed by a Peer Up and a current route snapshot with per-family End-of-RIB.
The collector therefore relearns the peer under the new configuration. The TCP
connection stays open and no Termination is sent.

Ze acts on a change, not on a commit. Five leaves decide what a collector
session carries, and only a move in one of them bounces the peers:

| Leaf | Why it alters the session |
|------|---------------------------|
| `route-monitoring-policy` | decides which direction is streamed |
| `adj-rib-out-pre-policy` | decides whether pre-policy Adj-RIB-Out candidate UPDATEs (O=1, L=0) are streamed |
| `route-mirroring` | decides whether verbatim BGP messages are streamed |
| `loc-rib` | decides whether the Loc-RIB feed is streamed |
| `statistics-timeout` | decides whether a periodic Statistics Report is sent, and how often |

A commit that changes anything else under `bgp`, a new neighbor for example,
leaves every collector session untouched. So does a commit that changes nothing
under `bgp`.

The router's own identity is the one exception, and it bounces the Loc-RIB
emulated peer alone. A commit that moves `bgp router-id` or `bgp session asn
local` while `loc-rib` is on sends that peer a Peer Down with reason 6 under the
OLD identity, then a Peer Up under the new one. RFC 9069 Section 6.1.1 has the
collector identify the Loc-RIB "by the peer header distinguisher and BGP ID", so
a new BGP ID is a new peer to it and Section 6.1.3 owes it the bounce. The
monitored BGP peers are not bounced: their per-peer headers carry their own
addresses and AS numbers, which the router's identity does not appear in.

The collector list is separate, because changing it changes which sessions exist
rather than what one of them carries. A collector you remove, or point at another
address, is sent a Termination and its TCP connection is closed: that session
ends rather than continues. A collector you add gets a new session, with
Initiation and a Peer Up for every established peer. A collector you leave alone
keeps its session, even when you edit another collector beside it.

A behavior change therefore replays each monitored peer's selected Adj-RIB
snapshot after its Peer Down and Peer Up. A collector endpoint change starts a
new TCP session and replays the state selected for that session.

<!-- source: internal/component/bgp/plugins/bmp/sender_config.go -- applySenderConfig, behaviorOf, syncSenders -->
<!-- source: internal/component/bgp/plugins/bmp/bmp_events.go -- bounceMonitoredPeers -->
<!-- source: internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang -- the five sender behavior leaves -->

A move in `statistics-timeout` also replaces the report timer: exactly one
report stream is live per configuration, so a collector never reads two streams
at two intervals. Setting it to 0 stops the reports and leaves the session up.

<!-- source: internal/component/bgp/plugins/bmp/statistics.go -- setStatisticsTimeout, statisticsLoop, sendStatisticsReports -->

The RFC 9069 Loc-RIB emulated peer gets no Statistics Report. RFC 9069
Section 5.6 names the two stat types relevant to a Loc-RIB, 8 and 10, and both
count routes in the Loc-RIB itself, which the BMP plugin does not hold.

#### Every Connection Is a Fresh BMP Session

A BMP session carries no state across TCP connections, so a collector that
connects (or reconnects after a drop) is told everything again, in this order:

1. Initiation
2. Peer Up for every BGP peer that is currently established
3. The current Adj-RIB routes selected by `route-monitoring-policy`, followed by
   End-of-RIB for each peer, selected direction and address family. Withdrawn
   routes and superseded attributes are absent. Empty negotiated families get
   their completion marker too.
4. With `loc-rib true`: the Loc-RIB Peer Up, a full fresh table dump, and an
   End-of-RIB marker for every family the dump OWES (RFC 4724 Section 2 form),
   which is IPv4 unicast and IPv6 unicast. A family the dump carried no route for
   gets its marker too, so a table with IPv6 populated and IPv4 empty closes
   both. RFC 4724 Section 4 requires the marker "including the case when there is
   no update to send" for an address family, and RFC 7854 Section 5 imports that
   definition for the BMP dump. A Loc-RIB with no best paths at all therefore
   still gets both markers.

The sender maintains the current per-NLRI state even while collectors are
disconnected. ADD-PATH identifiers distinguish paths, and family-specific keys
match labelled withdrawals to their advertisements. Snapshot enqueueing and
live peer events share one ordering lock, so an old snapshot cannot follow a
new withdrawal on the same collector session.

The shared snapshot store allows up to two million paths and 512 MiB of retained
wire data and prefix keys. A storage or parsing failure closes collector sessions
without sending a misleading End-of-RIB. The affected BGP peer must reconnect to
rebuild its complete state before that peer can be replayed.

<!-- source: internal/component/bgp/plugins/bmp/bmp_replay.go -- cacheAdjUpdate, replayPeerLocked -->

Each Loc-RIB dump carries a correlation token bound to the collector connection
that requested it. `bgp-rib` echoes that token on every replay
`bgp-rib/best-change` batch and emits `bgp-rib/replay-complete` after the last
batch. Ze delivers those dumped Route Monitoring messages only to that
connection and sends the IPv4 and IPv6 End-of-RIB markers only after
`bgp-rib/replay-complete` arrives. This order meets RFC 7854 Section 5 ("When
the initial dump is completed for a given peer, this MUST be indicated by
sending an End-of-RIB marker for that peer"). A broadcast replay requested by
another subsystem still reaches every connected collector as Route Monitoring
and closes no family.
<!-- source: internal/component/bgp/plugins/bmp/bmp_locrib.go -- emitReplayRequest, handleBestChange, handleReplayComplete, closeDumpFamilies -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- RIBManager.replayBestPaths -->

Each active dump scope carries a 30-second idle deadline
(`locRIBDumpIdleTimeout`) that restarts on every claimed replay batch. If
`bgp-rib` stops answering or withholds completion, Ze logs a warning and resets
the collector session without sending End-of-RIB or Termination. The collector
reconnects after the reconnect interval and requests a fresh dump.
<!-- source: internal/component/bgp/plugins/bmp/bmp_locrib.go -- locRIBDumpIdleTimeout, claimDumpScope, resetExpiredDumpTargets -->
<!-- source: internal/component/bgp/plugins/bmp/sender.go -- senderSession.resetSession -->

Reconnection is not immediate: after a connection ends, ze waits out its
reconnect interval before redialing, so a flapping collector cannot drive a
dump loop.

<!-- source: internal/component/bgp/plugins/bmp/bmp_events.go -- primeSender -->
<!-- source: internal/component/bgp/plugins/bmp/bmp_locrib.go -- requestLocRIBDump, sendLocRIBEndOfRIBTargets, closeDumpFamilies -->
<!-- source: internal/component/bgp/plugins/bmp/sender.go -- run, onConnected -->

#### A Slow Collector Cannot Stall BGP

Nothing that produces a BMP message writes to the collector socket. Each
message is copied into that collector's transmit queue and written by the
session's own goroutine, so an unresponsive collector costs the BGP RIB a
memory copy rather than a blocking write. The sender writes Initiation
directly before making a new connection available to producers.
<!-- source: internal/component/bgp/plugins/bmp/sender.go -- sendInitiation -->
<!-- source: internal/component/bgp/plugins/bmp/sender_drain.go -- enqueueLocked, drainLoop -->

The queue is bounded in bytes (256 MiB per collector, sized to absorb a full
Loc-RIB dump). The bound is not what catches a collector that stops reading
outright: that one is caught in seconds by the drain's per-write deadline,
long before 256 MiB accumulates. The bound bites for the other shape -- a
collector that keeps reading, but steadily slower than ze produces -- where
every individual write succeeds and it is the backlog that grows. When the
bound is reached ze logs `bmp: collector connection stalled, resetting session`
at error level, with the queued bytes and the bound. Either way it resets the
session with a plain TCP close -- no Termination message, because the session
is being abandoned rather than shut down -- logs a warning under
`doctor-bmp-sender-delivery-failed` and counts the failure in
`ze_bmp_message_drops_total`, with reason `queue-overflow` for the bound and
`write-error` for the deadline. The
collector's next connection gets a complete fresh session as described above.
Messages are never silently dropped: either they are delivered, or the session
that owed them is reset.
<!-- source: internal/component/bgp/plugins/bmp/txqueue.go -- txQueueLimitBytes, txQueue.push -->
<!-- source: internal/component/bgp/plugins/bmp/sender_drain.go -- enqueueLocked, drainLoop -->
<!-- source: internal/component/bgp/plugins/bmp/error_report.go -- reportSenderWriteFailure -->

<!-- source: internal/component/bgp/plugins/bmp/bmp_locrib.go -- RFC 9069 Loc-RIB monitoring -->
<!-- source: internal/component/bgp/plugins/bmp/header.go -- PeerTypeLocRIB (Peer Type 3) -->
<!-- source: standards/rfc/short/rfc9069.md -- RFC 9069 requirement summary -->

#### Shutdown

Stopping a collector session sends a Termination message with the required
Reason TLV, code 0 (administrative closure), and then closes the TCP connection.
If a socket write is already in flight to a
collector that is not reading, ze gives it one second and then closes anyway
rather than delaying the shutdown of the other collectors.

<!-- source: internal/component/bgp/plugins/bmp/sender.go -- stop, terminateAndClose -->
<!-- source: internal/component/bgp/plugins/bmp/bmp_events.go -- handleSenderMirror, peerHeaderFromEvent -->

### Checking the Live Feed

The existing independent-collector scenario runs FRR as the BGP source and
pmacct `pmbmpd` as the BMP collector:

```
INTEROP_SCENARIO=bmp-statistics-pmacct ./le test integration interop
```

Its automated assertions cover periodic Statistics Reports decoded by pmacct.
They do not establish reconnect replay. For that check, the same
`test/interop/scenarios/bmp-statistics-pmacct/` configuration provides a starting
point for a separately managed lab, with `pmbmpd -f <collector-config>` recording
its decoded messages in `/var/log/pmacct/bmp.log`:

1. Set `route-monitoring-policy pre-policy`, establish FRR's BGP session and
   advertise `10.45.0.0/24` while the collector is stopped. Start `pmbmpd` and
   wait for Ze's reconnect interval. The new
   connection must begin with Initiation and Peer Up, then carry that prefix
   before the IPv4 End-of-RIB. An empty UPDATE alone is insufficient evidence.
2. Stop only the collector. Withdraw `10.45.0.0/24` in FRR and advertise
   `10.46.0.0/24`, then restart the collector. Its new snapshot must contain
   `10.46.0.0/24` and omit the withdrawn prefix. A packet capture decoded as BMP
   can confirm the End-of-RIB ordering if the collector omits completion markers
   from its message log.
3. Commit a change from `pre-policy` to `all` while the connection stays up.
   Observe Peer Down reason 5, Peer Up and a fresh snapshot with a completion
   marker for each selected direction. The received stream has O clear and the
   sent stream has O+L set. A Termination would indicate an incorrect transport
   restart.
   Compare Peer Up's local and remote ports with the established BGP socket or
   its packet capture; the active opener's port must not be replaced with 179.
4. Close FRR's BGP session and check that Peer Down carries the same Peer AS,
   address and BGP ID as its Peer Up. Reconnect the collector while BGP remains
   down; neither that peer nor its routes may reappear.
5. Re-establish BGP, change `system.host`, and reconnect the collector. The new
   Initiation must carry the changed name while `sysDescr` identifies the running
   Ze build and kernel. Removing the collector from configuration must send
   Termination with the two-byte administrative Reason 0 before TCP closes.

For dual-stack or ADD-PATH peers, repeat with an empty negotiated family and
with two path identifiers for one prefix. Each selected family must complete,
and withdrawing one path must leave only the other in the reconnect snapshot.

<!-- source: test/interop/scenarios/bmp-statistics-pmacct/ze.conf -- peer attachment and collector -->
<!-- source: test/interop/scenarios/bmp-statistics-pmacct/pmbmpd.conf -- independent message log -->
<!-- source: internal/le/interoplab/bgp/check_extras.go -- scenarioStatisticsPMACCT -->


## Looking Glass Integration

When the BMP receiver is enabled, monitored routes are stored in the BMP RIB
(a separate protocol namespace). These routes are visible through `show rib bmp`
(`show rib | limit protocol bmp`), `show bmp | rib`, and looking glass endpoints
but never enter BGP best-path selection or the FIB.

The `route-action` leaf has one value, `monitor`, which is also the default. A
BMP receiver is a monitoring station: RFC 7854 defines no use of the routes it
is told about, and a Route Monitoring message carries another router's
unprocessed Adj-RIB-In over a session with no authentication. Ze therefore
never feeds those routes to best-path selection. Any other value, such as
`redistribute`, is refused when the config loads or reloads, naming the leaf
and the accepted value; delete the line or write `route-action monitor;`.

<!-- source: internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang -- route-action -->
<!-- source: internal/component/bgp/plugins/bmp/bmp.go -- processRouteMonitoring -->

### CLI

| Command | Description |
|---------|-------------|
| `ze show rib bmp` | Show all BMP-monitored routes (`show rib \| limit protocol bmp`) |
| `ze show bmp \| rib` | Show all BMP-monitored routes (identical answer to `ze show rib bmp`) |

BMP routes are separate from BGP routes: `ze show rib bgp` excludes
BMP-monitored routes, and `ze show rib bmp` (and `ze show bmp | rib`) excludes real BGP routes.

### API Endpoints

| Endpoint | Description |
|----------|-------------|
| `GET /api/looking-glass/protocols/bmp` | List BMP-monitored peers |
| `GET /api/looking-glass/routes/bmp/{name}` | Routes from a specific BMP peer |

The `{name}` parameter is a name `protocols/bmp` lists, which is the peer's
`rib-peer` from `ze show bmp | peers`. The looking glass passes it unchanged to
`show rib | limit protocol bmp | limit peer <name>`. Its forms are the route keys below:
`10.0.0.1:12345:192.168.1.1` for a peer on an IPv4 router,
`[2001:db8::8]:4000:2001:db8::1` on an IPv6 router, and
`10.0.0.1:12345:loc-rib:0:16909060` for a Loc-RIB instance, and
`10.0.0.1:12345:instance:1:4294967298:192.168.1.1` for an RD instance peer.
`protocols/bmp` also lists each other stream in the peer's `rib-feeds`, such
as `10.0.0.1:12345:192.168.1.1:adj-rib-in-post-policy`, with the stream named
in its description, so each stream's routes are queried by their own name. A
link-local IPv6 router carries its zone inside the brackets
(`[fe80::1%eth0]:4000:fe80::2`). A name holding any character other than
letters, digits, `-`, `_`, `.`, `:`, `[` and `]`, or a zone holding any
character other than letters, digits, `-`, `_` and `.`, is refused with 400.
`protocols/bmp` does not list a peer whose key would be refused, and logs a
warning that counts it.

Responses follow the birdwatcher format for compatibility with Alice-LG and
other looking glass frontends.

### Route Lifecycle

- **Injection:** Route Monitoring messages inject BGP UPDATE routes under
  `bmpProtocolID` with composite keys `<router>:<peer-address>`, where
  `<router>` is the monitored router's `address:port` (`[address]:port` for
  IPv6). A Loc-RIB instance (RFC 9069) has no peer address and is keyed
  `<router>:loc-rib:<distinguisher>:<bgp-id>`, both numbers in decimal. An RD
  Instance Peer or a Local Instance Peer (RFC 7854 peer types 1 and 2) is keyed
  `<router>:instance:<peer-type>:<distinguisher>:<peer-address>`, so two VRFs
  that peer with one address keep separate routes and a Peer Down for one
  withdraws only its own.
  `ze show bmp | peers` reports this key as `rib-peer`.
- **Malformed UPDATEs:** an injected UPDATE that RFC 7606 treats as withdraw
  removes the routes it names, one with a malformed optional attribute is
  stored without that attribute, and one RFC 7606 answers with a session reset
  is not stored, because only the monitored router can reset its session. Each
  is a fault of the monitored router or its peer. Ze logs a warning and raises
  `doctor-bgp-injected-update-malformed` under `doctor-recent-events`, naming
  the peer key, the verdict and the fault, at most once a minute for each peer
  key and verdict, with the count of UPDATEs left unreported in between. Its
  fix shows what was stored for that peer:
  `ze show rib bmp | limit peer <peer-key>`.
- **Streams:** that key holds the peer's pre-policy Adj-RIB-In routes (L=0,
  O=0). The router's other streams for the peer are stored under the key
  followed by the stream's name: `<key>:adj-rib-in-post-policy` (L=1, O=0),
  `<key>:adj-rib-out-pre-policy` (L=0, O=1) and
  `<key>:adj-rib-out-post-policy` (L=1, O=1). A Loc-RIB instance has one
  stream, under its own key. `ze show bmp | peers` lists each stream a peer's
  routes have arrived on under `rib-feeds`, as `feed` and `rib-peer`.
- **Peer Down:** All routes for the monitored peer are withdrawn, on every
  stream. The O flag of the Peer Down is ignored (RFC 8671 Section 6.3).
- **Session disconnect:** All routes for all peers of that router are withdrawn.
- **Best-path isolation:** BMP routes are stored under a separate ProtocolID.
  The best-path algorithm only iterates BGP peers, so BMP routes are
  automatically excluded with zero filter code.
<!-- source: internal/component/bgp/plugins/rib/rib_inject.go -- handleInjectWireRoute, repairInjectedAttrs -->
<!-- source: internal/component/bgp/plugins/rib/rib_inject_report.go -- reportInjectedUpdateMalformed, injectMalformedLimiter -->
<!-- test: internal/component/bgp/plugins/rib/rib_inject_report_test.go TestInjectAttributeDiscardRaisesDoctorCodeOncePerPeer -->

## Limitations

- **Loc-RIB Route Monitoring** (RFC 9069) carries the best path's own stored
  attributes (ORIGIN, LOCAL_PREF, MED, communities and the rest), which
  bgp-rib publishes on each best change. AS_PATH retains its stored segment
  types and four-octet ASNs, including an explicitly present empty path for
  a locally sourced route. The flattened display path never replaces it.
  The next hop is the resolved one. An announce without that next hop, its
  attribute set, ORIGIN or AS_PATH is refused and logged with the prefix and
  cause. A stored attribute change publishes a best change even when the
  selected peer, next hop and metrics remain the same.

<!-- source: internal/component/bgp/plugins/bmp/bmp_locrib.go -- buildLocRIBUpdateBody, handleBestChange -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- RIBManager.checkRouteBestChange -->


## Related tasks

- [Select a source address](https://ze-software.net/release/master/guides/configuration-model/#outbound-source-address) — Bind an outgoing connection to a local IP.
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session) — Inspect the peer state after configuration.
- [Collect metrics](https://ze-software.net/release/master/guides/monitoring/#prometheus-metrics) — Configure a Prometheus scrape.


## Feature overview

- [BGP Monitoring Protocol](https://ze-software.net/release/master/features/#feature-bmp) — Stream BGP monitoring data to external collectors.


## Implementation evidence

- [BMP Delivery (RFC 7854)](https://ze-software.net/release/master/reference/feature-status/#feature-bmp-delivery) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
