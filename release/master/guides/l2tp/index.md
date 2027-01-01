# L2TPv2 LNS subsystem

Ze includes a native L2TPv2 (RFC 2661) LNS/LAC implementation used as a
BNG (Broadband Network Gateway) component: it terminates L2TP tunnels
over UDP, runs PPP negotiation (LCP, authentication, IPCP/IPv6CP),
assigns peer IPs, and hands the kernel data plane to the `l2tp_ppp`
module via netlink. Subscriber routes are tracked for redistribution
into the protocol RIB.

This page covers operator-facing use: configuration, the CLI surface,
PPP negotiation, authentication, IP pools, traffic shaping, RADIUS,
metrics, the web UI, reload semantics, and how subscriber routes flow
out to BGP.

<!-- source: internal/component/l2tp/subsystem.go -->
<!-- source: internal/component/l2tp/yang/ze-l2tp-conf.yang -->

## Configuration

The `l2tp {}` container carries protocol settings; listener endpoints
live under `environment { l2tp { server ... } }`:

```ze
l2tp {
    enabled true;
    shared-secret <secret>;     # CHAP-MD5 tunnel auth (RFC 2661 S4.2)
    auth-method chap-md5;        # PPP Auth-Protocol first advertised
    allow-no-auth false;         # explicit opt-in required for no-auth
    proxy-lcp accept;            # LNS: accept the LAC's proxy LCP, or renegotiate
    mru 1500;                   # Information-field octets; 68..1500, IPv6 needs 1280
    lcp {
        restart-timer 3000;      # milliseconds, 100..60000
        max-terminate 2;         # transmissions, including the first
        max-configure 10;        # transmissions without a valid reply
        max-failure 5;           # Naks before rejecting unacceptable options
    }
    authentication {
        allow [ chap-md5 ];     # ordered permitted methods; optional
    }
    hello-interval 60;           # seconds of peer silence before HELLO
    hello-retries 2;             # unanswered HELLO intervals before dead-peer teardown (0 disables)
    max-retransmit 5;            # retransmissions of an unacknowledged message before the tunnel is cleared
    max-tunnels 1024;            # 0 explicitly means unbounded
    max-sessions 8192;           # per-tunnel, 0 explicitly means unbounded
}

environment {
    l2tp {
        server main {
            ip 0.0.0.0;
            port 1701;
        }
    }
}
```

Presence of `l2tp {}` with any content implies the subsystem is
enabled. Set `enabled false` to disable explicitly. Listener endpoints
use the standard `zt:listener` grouping (`ip`, `port`) with port
conflict detection via `ze:listener`. If the subsystem is enabled and
no listener is configured, Ze logs a warning and skips starting it.

If L2TP cannot start, for example because one listener address is not on this
host, Ze still starts and runs its other services. L2TP stays down as a whole,
its other listeners included. The log and `ze doctor` say why under
`doctor-service-not-started`. Correct `environment l2tp server`, commit, then
restart Ze: a commit alone does not start L2TP, and Ze logs a warning that says
so. Ze does not try the corrected address before the restart. The reason that
`ze doctor` shows until then is the one from the start, so it can still name the
address you corrected.

If you remove `l2tp` instead, or delete its last listener, `ze doctor` stops
reporting it, and reports it again if a later commit configures L2TP before the
restart. L2TP needs at least one listener: with `l2tp enabled true` and none, a
restart starts no L2TP, and Ze logs a warning. To add one, run
`set environment l2tp server main port 1701`, commit, then restart Ze.
<!-- source: internal/component/l2tp/subsystem.go -- Subsystem.Start -->
<!-- source: internal/component/l2tp/subsystem_reload.go -- reloadRefused -->
<!-- source: cmd/ze/hub/bng_start_refused.go -- l2tpAvailability -->

L2TP programs Linux kernel L2TP/PPP devices only. When an active listener
(`environment l2tp server`) is configured and `l2tp enabled` is not `false`,
`ze config validate`, commit, reload, and daemon start refuse the configuration
under `interface backend vpp` (and `ze doctor` reports
`doctor-dataplane-mismatch`), with the fix `set interface backend kernel`. An
`l2tp` block that holds shared subscriber authentication or address-pool
settings for PPPoE with no L2TP listener stays accepted under `vpp`. See
[Features by Data Plane](../dataplane-features/index.md).
<!-- source: internal/component/l2tp/register.go -- l2tpDataPlaneInUse -->
<!-- source: internal/component/config/dataplane_verdict.go -- evaluateDataPlaneVerdict -->

A session that ended keeps its place under `max-sessions` until Ze has
confirmed that its PPP and kernel resources are released, and a tunnel that
closed with such sessions keeps its place under `max-tunnels`. A failed
cleanup therefore cannot pile up resources without limit: once those places
fill a tunnel, a new call on it is refused with a CDN, Result Code 4, as at
the session limit, and a new tunnel is refused as at the tunnel limit. The log
line and `ze doctor` (`doctor-ppp-cleanup`) say how many places unconfirmed
cleanup holds, and `show warnings` lists the cleanup failures to repair. A
limit of 0 then reads as the 16-bit ID space.
<!-- source: internal/component/l2tp/session.go -- sessionSlotsFull -->
<!-- source: internal/component/l2tp/session_retirement.go -- tunnelSlotsFullLocked, reportCleanupHeldSessionSlots -->

`shared-secret` is also the secret a LAC hides AVPs under (RFC 2661 Section
4.3). Ze reveals a hidden AVP, a hidden Calling Number or proxy
authentication field for instance, with the tunnel's secret and the Random
Vector before it, and uses its value as if it had come in clear. Without a
secret, or when the hidden value cannot be read, Ze logs
`hidden AVP left hidden` with the reason and the fix; a mandatory hidden AVP
then refuses its message (a CDN for a session, a StopCCN for the tunnel), and
an optional one is ignored. The line names the peer, and `ze doctor` reports
it under `doctor-l2tp-hidden-avp-unrevealed` with the same fix, at most once a
minute per peer.
<!-- source: internal/component/l2tp/hidden.go -- revealHiddenAVPs, hiddenLeft.log -->
<!-- source: internal/component/l2tp/register_hidden_diagnostic.go -- reportHiddenLeft -->

The `lcp` settings control RFC 1661 retransmission on local PPP
sessions. Each limit accepts 1 through 255. The Restart timer is restarted by
each Configure-Request or Terminate-Request transmission, and by the
Zero-Restart-Count action after the peer stops LCP. A silent peer receives
exactly `max-configure` requests before negotiation ends. The defaults give a
30-second budget.
<!-- source: internal/component/l2tp/ppp/yang/ze-ppp-lcp.yang -- shared LCP settings -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- armRestartTimer, spendRestartCount, handleRestartTimeout -->

`max-failure` counts Configure-Naks sent since the last Configure-Ack.
After that many Naks, Ze rejects unacceptable options.
An accepted proxy LCP starts already Opened and sends no initial requests.
It retains the configured request budget for a later peer-triggered LCP
renegotiation. Its Restart timer stays stopped while Opened.

<!-- source: internal/component/l2tp/ppp/yang/ze-ppp-lcp.yang -- shared LCP settings -->
<!-- source: internal/component/l2tp/pppconfig/lcp.go -- ParseLCP -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- run, applyTransition, spendRestartCount, handleRestartTimeout, sendConfigureNakOrReject -->

A responding peer can renew the request budget with valid negotiation replies.
Each LCP negotiation therefore has a convergence deadline of twice the Restart
timer times `max-configure`, or 60 seconds at the defaults. A new negotiation
after Opened gets a new deadline. Replies within one negotiation do not extend
that deadline.
<!-- source: internal/component/l2tp/ppp/session_run.go -- updateLCPConvergence, lcpNegotiating -->

`environment l2tp` accepts `allow-from` and `deny-from` from
`policy:source-access` to filter incoming tunnel-opening UDP datagrams
(`ze_l2tp_source_refused_total`; refused packets are silently dropped while
established tunnels on connected kernel sockets continue unaffected). See
[Service source access lists](../source-access-lists/index.md).
<!-- source: internal/component/l2tp/yang/ze-l2tp-conf.yang -- uses policy:source-access -->
<!-- source: internal/component/l2tp/reader_metrics.go -- countSourceRefusal -->

<!-- source: internal/component/l2tp/config.go -- ExtractParameters -->

## Initiator: dial targets and outgoing calls

Beyond answering tunnels, ze can INITIATE them (send SCCRQ) toward a
configured remote. A `remote` list under `l2tp {}` declares dial targets;
declaring one grants no dial by itself. An operator action (RPC) or a PPPoE
relay binding drives the dial.

```ze
l2tp {
    enabled true;
    remote lns-retail {
        address 203.0.113.10;   # control-plane IP to dial (SCCRQ destination)
        port 1701;              # remote UDP port (default 1701)
        shared-secret <secret>; # per-remote CHAP-MD5 (empty = no Challenge)
        outgoing-calls true;    # permit `request l2tp outgoing-call` to this remote
    }
    relay <service-name> {      # PPPoE Service-Name -> L2TP incoming call (LAC)
        remote lns-retail;      # must reference an l2tp/remote above
    }
}
```

Place an LNS-side outgoing call (RFC 2661 S10.4) with:

```
request l2tp outgoing-call remote lns-retail called <number>
```

The command dials the remote if no tunnel is up, sends an OCRQ, and blocks
until the call establishes (returning the local/remote session IDs) or fails
(returning the cause and RFC 2661 Result Code: tunnel auth reject, tie-breaker
loss, peer CDN, or timeout). The remote must have `outgoing-calls true`.

A dialed tunnel sends from an L2TP listener socket, so the listener's `ip`
is the tunnel's source address (RFC 2661 Section 8.1 requires the addresses
and ports to stay static for the life of the tunnel). Each dial, from this
command or from a relay, picks a bound `environment l2tp server` listener that
can reach the remote's IP address family and scope: a loopback remote prefers
a same-family loopback listener and otherwise uses a non-loopback listener of
the same family, while an off-host remote requires a non-loopback listener of
the same family. Ze refuses a config where no declared listener can reach a
configured remote: `ze config validate`, startup, and reload all enforce the
same reachability check (reload refuses the change and keeps the running
config). A dial that still meets an unreachable remote is refused at once.
Each error names the remote, the listener and the fix: bind
`environment l2tp server <name> ip` to an address that reaches the remote, or
to the wildcard of the remote's family (`0.0.0.0` for IPv4, `::` for IPv6) to
let the route choose it. Ze binds a listener only when it starts, so after a
reload that moves the listener, a dial asks for a restart instead.

<!-- source: internal/component/l2tp/config.go -- validateDialSources -->
<!-- source: internal/component/l2tp/config_policy.go -- validateParameters -->
<!-- source: cmd/ze/hub/register_l2tp.go -- registerBNGSubsystems -->
<!-- source: internal/component/l2tp/subsystem_reload.go -- Reload, reloadDialSources -->
<!-- source: internal/component/l2tp/outgoing_call.go -- reactorForRemoteLocked -->
<!-- source: internal/component/l2tp/reactor_dial.go -- handleDial, listenerCanReach, wildcardFor -->

The `relay` binding is the LAC path: a PPPoE subscriber whose Service-Name
matches is relayed into an L2TP incoming call (ICRQ) toward the bound remote
instead of terminating PPP locally. The subscriber-PPP↔L2TP kernel channel
bridge that carries frames at the LAC is Linux-only. `TestLACChannelBridge`
shows only that the bridge ioctls reach the kernel, and
`./le test deployment l2tp-ppp` has xl2tpd dial Ze as an LNS with no PPPoE
and no Ze LAC, so it never reaches the bridge. The end-to-end proof of the
relay data path is the topology scenario `access-up`
(`./le test integration interop-topology scenario access-up`): a Ze CPE
dials with no Service-Name, a Ze LAC relays it with `relay ""` to a Ze LNS,
and the CPE pings the LNS across the session. It runs on a Docker host
running Ze's kernel, and it goes red when the LAC skips the bridge: the LNS
then logs an LCP negotiation timeout and the CPE never holds its address.
`access-pool` proves the LNS pool fallback and `access-accounting` the
RADIUS Start, Interim-Update and Stop over the same chain. Initiator tunnel interop is
proven against xl2tpd in `test/interop-l2tp/scenarios/03-ze-lac-xl2tpd-lns`.

### Relay by realm (wholesale LAC)

A `relay-realm` binding selects the LNS from the realm of the PPP username,
the way a wholesale access network does:

```ze-relay
l2tp {
    relay-realm example.net {   # username realm -> L2TP incoming call
        remote lns-retail;      # must reference an l2tp/remote above
    }
}
```

The realm is the text after the last `@` of the username, compared exactly
once case is ignored, so `cpe@Example.NET` matches `example.net` and
`cpe@x.example.net` does not. A Service-Name `relay` that matches at PPPoE
discovery wins, and a username whose realm names no binding is authenticated
by the local auth handler as for any PPPoE session.

For a matched realm the LAC runs LCP with the subscriber, starts
authentication (a CHAP Challenge, or the PAP Authenticate-Request it
receives, per the PPPoE `authentication-allow` list), dials the bound remote
and places an incoming call whose ICCN carries the proxy AVPs of RFC 2661
Section 4.4.5:

| AVP | Name | Content |
|-----|------|---------|
| 26 | Initial Received LCP CONFREQ | options of the first Configure-Request the subscriber sent |
| 27 | Last Sent LCP CONFREQ | options of the LAC's Configure-Request the subscriber Acked |
| 28 | Last Received LCP CONFREQ | options of the subscriber's Configure-Request the LAC Acked |
| 29 | Proxy Authen Type | 2 (CHAP) or 3 (PAP) |
| 30 | Proxy Authen Name | the username |
| 31 | Proxy Authen Challenge | CHAP only: the challenge the LAC sent |
| 32 | Proxy Authen ID | the CHAP or PAP Identifier |
| 33 | Proxy Authen Response | the CHAP response, or the PAP password hidden after a Random Vector |

Every proxy AVP carries M=0. A PAP password travels only hidden, so a PAP
subscriber's proxy authentication is sent only when the remote has a
`shared-secret`; without one the ICCN carries AVPs 26 to 28 alone, the LAC
logs why, and the LNS restarts authentication. An LNS may also ignore the
proxy data and renegotiate LCP and authentication; a Ze LNS does so under
`proxy-lcp renegotiate` (see PPP negotiation).
The `access-wholesale` topology scenario proves the relay end to end: a Ze LAC
runs LCP and CHAP with a Ze CPE, picks the LNS by the realm, and the LNS
renegotiates LCP and challenges again before the CPE reaches IPCP Opened.
<!-- source: internal/le/interoplab/topology/check_wholesale.go -- checkAccessWholesale -->

`ze config validate`, a commit and the daemon at start refuse a binding
whose remote is not declared, an empty realm, a realm holding `@` or
whitespace, a realm longer than 253 octets, and two bindings that differ only
in case, each with the change that fixes it. A reload applies to the next
authentication.

`show l2tp session | limit id <id>` on the LAC adds `relay-realm`, `relay-remote`,
`proxy-lcp-sent` and `proxy-auth-sent` to a realm-relayed session, and
`proxy-auth-reason` (`no-shared-secret`, `no-authentication`,
`proxy-data-too-large`) when proxy authentication was not sent.

While the call is placed the LAC keeps the subscriber's link served: it
answers LCP Echo-Request and drops a retransmitted CHAP Response or PAP
Authenticate-Request, which the pending decision answers. Once the L2TP
session is ready the LAC stops reading the subscriber's PPP channel, bridges
it to the L2TP session, and from then on sends the subscriber nothing itself:
the LNS continues the PPP session. A matched realm whose call fails (no
listener, a refused tunnel, a CDN or a bridge error before the bridge) is
refused with a CHAP Failure or PAP Authenticate-Nak naming the realm, then an
LCP Terminate-Request; it is never authenticated locally. An MS-CHAPv2
subscriber of a matched realm is refused the same way, because RFC 2661
Section 4.4.5 defines no Proxy Authen Type for MS-CHAPv2; its Failure carries
the RFC 2759 Section 6 fields (`E=691 R=0 C=<the challenge sent> V=3`) with
the realm in the `M=` text. After the bridge, a
subscriber PADT ends the L2TP session with CDN Result Code 1 (loss of
carrier), and an L2TP session the LNS ends sends the subscriber PADT.
Subscribers of one remote share one tunnel, including those that arrive
while it is still connecting. `ze_l2tp_relay_total` counts each decision (see
Metrics).

Two topology scenarios prove the realm path against LNSes Ze does not
write. In `l2tp-lac-realm-relay-accel-ppp` a pppd subscriber is relayed by
its realm to accel-ppp, which ignores the proxy AVPs and renegotiates; the
subscriber reaches IPCP, the LAC session carries the `relay-realm` keys, and
a second subscriber of an unbound realm is refused locally and never reaches
the LNS. `l2tp-lac-realm-relay-xl2tpd` runs the same relay against xl2tpd and
its pppd. The Linux tests `TestLACRealmBridgeAfterLocalLCP` and
`TestLACRealmHandoffRetransmission` bridge real pppox channels after local
LCP, and `pppoe-realm-relay-nomatch.ci` shows an unbound realm terminated
locally and refused.
<!-- source: internal/le/interoplab/topology/check_realm_relay.go -- checkRealmRelayAccel, checkRealmRelayXL2TPD -->
<!-- source: internal/component/l2tp/bridge_realm_integration_linux_test.go -- TestLACRealmBridgeAfterLocalLCP, TestLACRealmHandoffRetransmission -->

<!-- source: internal/component/l2tp/yang/ze-l2tp-conf.yang -- remote/relay/relay-realm lists -->
<!-- source: internal/component/l2tp/config.go -- validateRelayRealms, checkRealmSyntax, lookupRealmRelay -->
<!-- source: internal/component/l2tp/config_policy.go -- validateParameters -->
<!-- source: internal/component/l2tp/relay_sink.go -- RelayRealm, realmCall.Cancel -->
<!-- source: internal/component/l2tp/iccn_proxy.go -- newICCNProxy, writeICCNProxyAVPs -->
<!-- source: internal/component/l2tp/pppoe/realm_relay.go -- realmHandoff.run, subscriberGone -->
<!-- source: internal/component/l2tp/ppp/auth.go -- awaitAuthDecision, serveFrameAwaitingDecision -->
<!-- source: internal/component/l2tp/ppp/mschapv2.go -- mschapv2RefusalMessage -->
<!-- source: internal/component/l2tp/teardown.go -- teardownRelaySession -->
<!-- source: internal/component/l2tp/reactor_dial.go -- handleDial, connectingTunnelToLocked -->
<!-- source: internal/component/l2tp/cmd/outgoing_call.go -- handleOutgoingCall -->

## Rejecting a malformed SCCRQ

RFC 2661 Section 6.1 makes five AVPs mandatory in an SCCRQ: Message Type,
Protocol Version, Host Name, Framing Capabilities and Assigned Tunnel ID. An
SCCRQ that omits one of them is a malformed control message under Section 7.1,
and so is one whose value ze cannot read: a 3-octet Framing Capabilities AVP,
an empty Host Name AVP, or an Assigned Tunnel ID of 0, which Section 4.4.3
makes "a 2 octet non-zero unsigned integer".

Ze answers each of these with a StopCCN that carries Result Code 2 (general
error, see the Error Code), Error Code 3 (a field value out of range) and an
Error Message that names the AVP, for example `SCCRQ missing Framing
Capabilities AVP`. The reply goes out with Tunnel ID 0, because the peer
supplied no tunnel id ze can address it by, and no tunnel entry is created for
it.

An SCCRQ carrying an AVP ze does not recognize with the M-bit set is answered
on the same path, with Error Code 8 rather than 3. That AVP is a
vendor-specific AVP, or an IETF AVP whose Attribute Type RFC 2661 does not
define. An AVP with a reserved flag bit set gets Error Code 3. RFC 2661
Section 4.4.2 gives that code to a "tunnel was shutdown due to receipt of an
unknown AVP with the M-bit set", and Section 4.2 says the same AVP with the
M-bit clear is ignored and the message accepted, which is what ze does. Each
refusal states its own Error Code, so the code names the fault the peer has to
correct.

The reply is rate-bounded: one StopCCN per source-address slot per second, over
a fixed 256-slot table. A spoofed SCCRQ flood therefore allocates nothing and
draws at most 256 replies per second from the whole reactor. A TunnelID=0
datagram whose message type is not SCCRQ keeps its silent drop.
<!-- source: internal/component/l2tp/reactor.go -- answerRefusedSCCRQ, sendUnassociatedStopCCN -->
<!-- source: internal/component/l2tp/tunnel_fsm.go -- parseSCCRQ -->

## CLI commands

### Read commands

| Command | Output |
|---------|--------|
| `show l2tp` | Aggregate counters: tunnel count, session count, listener count |
| `show l2tp tunnel` | `{"tunnels": [...]}`, one summary row per tunnel |
| `show l2tp tunnel \| limit id <id>` | One tunnel detail (AVPs, capabilities, session list) |
| `show l2tp session` | `{"sessions": [...]}`, one summary row per session (flattened across tunnels) |
| `show l2tp session [tunnel-id <tid>] [listener <name-or-endpoint>] \| limit id <id>` | One captured original's detail (PPP state, negotiated MRU/auth method, `proxy-lcp` outcome, assigned IP, speeds; the realm relay keys on a realm-relayed LAC session) |
| `show l2tp session history [tunnel-id <tid>] [listener <name-or-endpoint>] \| limit id <id>` | The captured original's state transitions |
| `show l2tp session traffic [tunnel-id <tid>] [listener <name-or-endpoint>] \| limit id <id>` | The captured original's raw traffic counters |
| `show l2tp session traffic` | Traffic for the current inventory, retaining an error row if an original ended |
| `show l2tp observer [tunnel-id <tid>] [listener <name-or-endpoint>] \| limit id <id>` | The captured original's event history |
| `show l2tp \| statistics` | Protocol counters (tunnel/session counts, per-message stats) |
| `show l2tp health` | One row for each login with `last-state`, `loss-ratio`, `echo-count`, `avg-rtt-ms` and `bucket-count`, highest echo loss first. A login whose loss is not known yet has no `loss-ratio` and comes last. `degraded` counts the logins that are not `established`. Refused when CQM is off <!-- source: internal/component/l2tp/show_health.go -- handleShowL2TPHealth --> |
| `show l2tp listeners` | Bound UDP endpoints |
| `show l2tp config` | Effective runtime config, including `mru` and `authentication-allow`; `shared-secret` redacted to `<set>`/`<unset>` |

<!-- source: internal/component/l2tp/cmd/l2tp.go -->

The pipe form is the canonical spelling. One word typed after the command is a
short form of it:

- After `show l2tp tunnel`, `show l2tp tunnel history`, `show l2tp session`,
  `show l2tp session history`, `show l2tp session traffic`,
  `show l2tp observer` and `show l2tp reliable`, the word is the value of
  `| limit id`. `show l2tp session 7` runs as `show l2tp session | limit id 7`.
- After `show l2tp cqm` and `show l2tp echo`, the word is the value of
  `| limit login`. `show l2tp cqm alice` runs as
  `show l2tp cqm | limit login alice`.
- `show l2tp statistics` runs as `show l2tp | statistics`.

An ID is a decimal number from 1 to 65535, because RFC 2661 reserves 0. A
login that CQM does not track is refused, and the refusal names the logins
that CQM tracks. Any other word typed after one of these commands is refused,
and the refusal gives the command to type.
<!-- source: internal/component/l2tp/cmd/l2tp.go -- registerL2TPDisplayMetadata, idCommands, loginCommands, checkL2TPID, unknownLoginResponse -->

A bare session ID is useful only when it identifies one original. If the ID
occurs on several tunnels, add `tunnel-id`; if those coordinates also occur
on several listeners, add the configured listener name or its bound IP:port.
An ambiguous request refuses and lists the available qualifying commands.
Reads and clear capture one original before reading or acting. An optional
`expected-id <birth>` on a single-session read requires the displayed immutable
reference; an ended original refuses instead of reading a same-label successor.
Malformed or duplicate qualifiers refuse before selection. Tab completion
offers the current listener names after `listener`.
<!-- source: internal/component/l2tp/cmd/session_read.go -- captureSessionRead, completeSessionRead -->

Session traffic reads the captured original PPP control. The interface name
in the result is a label, never a second counter lookup. All byte, packet,
error and drop keys remain present. Each unavailable diagnostic is `null`;
a measured zero is numeric zero. Aggregate traffic keeps the original row's
identity and an error when that original can no longer be read, while other
current originals remain useful.
<!-- source: internal/component/l2tp/cmd/l2tp.go -- sessionTrafficRow, sessionTrafficAll -->

`show l2tp config` reports the local requested `mru` (1500 when absent) and
the effective `authentication-allow` list, including the method-dependent
default when no list was written. It describes the policy for new sessions,
not what an established peer negotiated.

Session summaries and details report `mru` as the peer's negotiated receive
MRU before the local transmit cap, and `auth-method` as the method agreed by LCP.
These are the actual values from normal or accepted proxy negotiation, not
copies of the configured MRU or preferred method. Both keys are `null`
before LCP opens and after LCP goes down; negotiated no-auth is the distinct
value `"none"`. LCP-up precedes authentication, so a reported method does not
by itself mean the subscriber has authenticated. When the peer renegotiates
LCP on an established session, `auth-method` keeps the method the subscriber
authenticated with, although the renegotiated link carries no authentication
phase without `reauth-interval`.
<!-- source: internal/component/l2tp/ppp/session_run.go -- applyTransition -->
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleLCPUp -->
<!-- source: internal/component/l2tp/snapshot.go -- sessionSnapshot -->


The installed IP interface MTU is bounded by both this peer MRU and the
session's configured MRU, so a reported peer MRU of 1500 can accompany an
installed MTU of 1492. An omitted peer option is reported as the PPP default
of 1500; it does not remove the local transmit cap.
Sessions also report `mtu`, the IP MTU installed on the session's `pppN`.
It is the transmit limit above, lowered to the RADIUS `Framed-MTU` when the
Access-Accept carried one, so `mru` 1500 with `mtu` 1400 means the RADIUS
profile set the interface. `mtu` is `null` until the session's network is up
and after LCP goes down.

<!-- source: internal/component/l2tp/reactor_kernel.go -- handleLCPUp, handleLCPDown, handleSessionUp -->
<!-- source: internal/component/l2tp/snapshot.go -- sessionSnapshot -->
<!-- source: internal/component/l2tp/cmd/l2tp.go -- sessionJSON -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- afterLCPOpen -->

### Destructive commands

| Command | Effect |
|---------|--------|
| `clear l2tp tunnel id <id>` | Sends StopCCN Result Code 6 (administrative) to the named tunnel |
| `clear l2tp tunnel all` | Same, for every live tunnel |
| `clear l2tp session id <id> [expected-id <birth>] [tunnel-id <tid>] [listener <name-or-endpoint>] [reason <text...>] [cause <code>]` | Clears one captured original session and confirms its local physical cleanup |
| `clear l2tp session user <name> [actor <label>] [reason <text...>] [cause <code>]` | Clears the one live session whose user name equals `<name>` exactly |
| `clear l2tp session address <ipv4> [actor <label>] [reason <text...>] [cause <code>]` | Clears the one live session that IPCP assigned `<ipv4>` |
| `clear l2tp session all` | Same, for every live session (tunnels remain) |

The `user` and `address` forms find the session the way a RADIUS
Disconnect-Request does: they read the `username` and `assigned-addr` that
`show l2tp session` prints, and the user name must match exactly, case
included. When nothing matches, the command clears nothing and says so. When
several sessions match, it also clears nothing, as a Disconnect-Request
matching several sessions is refused with Error-Cause 508. The refusal lists
one `clear l2tp session id` command for each match, so you choose which one
ends:

```
2 L2TP sessions match user "alice@example.net"
Nothing was cleared: this form ends one session, as a RADIUS Disconnect-Request does. Clear each one with: clear l2tp session id 3 tunnel-id 1 listener 192.0.2.1:1701 expected-id l2tp-...; clear l2tp session id 3 tunnel-id 2 listener 192.0.2.1:1701 expected-id l2tp-...
fix: show l2tp session
```

Both forms take the `actor`, `reason` and `cause` keywords below, and refuse
`expected-id`, `tunnel-id` and `listener`, which qualify a session ID. A user
name that starts with a dash is refused, because the command line reads it as
an option: clear that subscriber by the session ID `show l2tp session` prints.
A successful answer carries `session-id`, `tunnel-id` and the `username` or
`address` that selected the session. Tab after `user` offers the user names of
live sessions, and tab after `address` their IPv4 addresses.
<!-- source: internal/component/l2tp/cmd/session_teardown_match.go -- teardownMatchedSession, completeSessionMatch -->
<!-- source: internal/component/l2tp/session_match.go -- MatchSessions, CaptureMatchedSession -->

The `clear l2tp session id` command accepts optional keyword arguments:

- `reason <text...>` -- free-text audit reason, recorded in the per-session event ring
- `cause <code>` -- RADIUS Disconnect-Cause value (uint32), recorded alongside the reason
- `expected-id <birth>` -- canonical `birth` value from `show l2tp session` or `show l2tp session | limit id <id>`; a stale reference refuses the action
- `tunnel-id <tid>` -- restrict selection to the original local tunnel
- `listener <name-or-endpoint>` -- restrict selection to a configured listener name or bound IP:port endpoint

Supplied `actor` and `reason` values contain 1–256 Unicode characters. A
`listener` selector contains 1–253 Unicode characters.

Session list and detail rows include `birth` only when their original snapshot
has a valid immutable reference. Copy that complete value for `expected-id`;
a numeric SID is not a substitute, and an absent reference is never invented.
They include the original bound `listener` endpoint when available, alongside
the local session and tunnel IDs, so the readable qualifiers can be copied.
<!-- source: internal/component/l2tp/cmd/l2tp.go -- sessionJSON -->

The listener inventory retains each original reactor's cached server name and
bound endpoint, including closing reactors whose cleanup is still pending.
`show l2tp listeners` includes `name` when the original has a configured key.
Unknown and ambiguous names are refused. Tab completes actual names only after
the `listener` keyword. Omitting `expected-id` remains valid at an interactive
prompt. A bare SID matching several originals is refused as ambiguous. The
refusal lists the qualified clear commands for the current matches. If no
original matches the full selector, the command reports that no L2TP session
matches. Check the intended original with `show l2tp session` before retrying.
Quote a reason that contains another keyword. Missing values, duplicate
keywords and invalid disconnect causes are refused before any audit or teardown.

A clear waits for the captured original's PPP cleanup when that worker is
already closing its resources. Success requires confirmed physical release
without a cleanup error. Cancellation ends that wait; an unfinished native
operation or a failed Close remains a refusal, and a retry uses the retained
original rather than a replacement with the same SID.

<!-- source: internal/component/l2tp/listener_inventory.go -- listenerSnapshotsLocked -->
<!-- source: internal/component/l2tp/cmd/session_teardown.go -- sessionTeardownAmbiguity, sessionTeardownNotFound -->
<!-- source: internal/component/l2tp/cmd/session_teardown_completion.go -- completeSessionTeardown -->

RFC 2661 S4.4.2 / S5.4.2 define the Result Codes and teardown
semantics. Teardown of unknown IDs returns an error naming the ID.

Destructive commands live under the `clear` verb (not a top-level `l2tp`
noun) to match ze's CLI grammar. The `clear` prefix is denied in the
built-in read-only authz profile.

<!-- source: internal/component/l2tp/cmd/yang/ze-l2tp-cmd.yang -->

### Offline dispatcher

`ze l2tp show ...` and the `ze l2tp tunnel|session {id <id>|all}` commands
forward to the running daemon via SSH. Output is the same JSON the daemon
handler returns. Each accepts `--user <name>` (short alias `-u`) to name the
SSH login user; without it the login resolves to the zefs super-admin. The flag
must come before the subcommand arguments (`ze l2tp show --user alice tunnel`),
and one left in the positional tail is rejected rather than forwarded, so a
misplaced `--user` never silently answers for the default user. Shell completion
offers the flag on all three verbs. (Inside the daemon CLI these dispatch as
`clear l2tp tunnel|session {id <id>|all} ...`; `clear` already means tear
down, so no `teardown` token is needed.)
`ze l2tp decode` is an offline wire-decode tool that does not require a
running daemon.

```
echo c8020044... | ze l2tp decode --pretty
```

<!-- source: internal/component/l2tp/cli/show.go -- offline forwarder -->
<!-- source: internal/component/l2tp/cli/decode.go -- cmdDecode -->

## PPP negotiation

When a session is established (ICRQ/ICRP/ICCN exchange), the subsystem
creates kernel L2TP tunnel and session resources via Generic Netlink,
then opens a PPPoL2TP socket and attaches a `/dev/ppp` channel and unit.
The kernel creates a `pppN` interface.

PPP negotiation proceeds through these phases:

1. **LCP** (RFC 1661) -- MRU, authentication method (PAP/CHAP-MD5/MS-CHAPv2),
   magic number, echo keepalive. 10-state FSM with ~30 transitions.
2. **Authentication** -- PAP (RFC 1334), CHAP-MD5 (RFC 1994), or
   MS-CHAPv2 (RFC 2759). Dispatched to the registered auth handler
   (l2tp-auth-local or l2tp-auth-radius plugin). A CHAP or MS-CHAPv2
   Challenge the subscriber does not answer is followed by a new one, with
   a new Identifier and Value, every 3 seconds (RFC 1994 Section 4.1); after
   10 unanswered Challenges, or the auth timeout, the session ends. Only the
   newest Challenge is answerable, so a late Response to an earlier one is
   discarded.
3. **IPCP** (RFC 1332) -- IPv4 address assignment + DNS options (RFC 1877).
   Dispatched to the registered pool handler (l2tp-pool plugin).
   A DNS option the subscriber asks for and the pool holds no server for
   (no `dns-secondary`, say) is Configure-Rejected (RFC 1661 Section 5.4),
   so the subscriber drops it and IPCP still opens.
4. **IPv6CP** (RFC 5072) -- interface identifier negotiation. Runs in
   parallel with IPCP when both NCPs are enabled. NCPs are independent
   (RFC 1661 S2): if the pool handler declines IPv6 (for example an
   IPv4-only static pool), IPv6CP is dropped and the session stays up
   with IPv4 alone rather than being torn down. The same holds when the
   subscriber's CPE does not run one of them: a CPE that answers IPv6CP
   (or IPCP) with an LCP Protocol-Reject, as pppd run with `noipv6` does,
   gets that NCP stopped until LCP renegotiates, and the session comes up
   with the other family as soon as it opens. An NCP the subscriber
   terminates, or one that reaches Max-Configure unanswered, finishes on its
   own too: the other family and the link stay up, and the subscriber can
   reopen it at any time (RFC 1661 Section 3.7: one NCP closing "is not
   sufficient reason to cause the termination of the PPP link").
   The session comes up only once at least one NCP is open. A link with no
   NCP open is held for the `ncp timeout`, counted from the start of NCP
   negotiation or from the moment the last open NCP closed, and never reset
   while no NCP is open. If an NCP opens within it, the session goes on.
   Otherwise a session that never came up ends with NAS Error, and one that
   was up sends an LCP Terminate-Request and ends with Idle Timeout.
<!-- source: internal/component/l2tp/ppp/ncp_bound.go -- armNoNCPBound, trackNoNCPBound, closeIdleLink -->

The PPP MRU counts the Information field, not the two-octet Protocol field.
Ze's userspace buffers hold 1502 octets, and the kernel receive MRU stays at
1500 even when a smaller MRU was requested. The outgoing IP interface MTU
is the smaller of the peer's negotiated MRU and the session's configured
MRU, without subtracting PPP framing. An omitted peer option still means a
peer receive capacity of 1500; it cannot raise the interface MTU past the
configured cap.
A RADIUS `Framed-MTU` in the Access-Accept lowers the interface MTU of that
session to its value. LCP has already agreed the link before authentication,
so a `Framed-MTU` larger than the transmit limit leaves the limit in place
(an Info line says so), and it never changes the MRU Ze requested in LCP.
PPP control replies keep the LCP limit. A `Framed-MTU` below 1280 keeps
IPv6CP from starting for that session, because Linux removes IPv6 from an
interface below the IPv6 minimum.
<!-- source: internal/component/l2tp/ppp/framed_mtu.go -- interfaceMTU, framedMTUBelowIPv6 -->

Code-Reject, Protocol-Reject and Echo-Reply use the same effective transmit
limit for the data they return; a larger receive buffer does not permit an
oversized reply.
Set `l2tp mru` to the requested receive MRU (68..1500, default 1500), for
example 1492 behind a PPPoE LAC. It does not cap receive buffers or describe
the peer's receive MRU. `show l2tp config` reports the effective `mru` and
`authentication-allow` policy, not negotiated session values.
<!-- source: internal/component/l2tp/ppp/frame.go -- MaxFrameLen, MaxFrameBufLen -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- afterLCPOpen, transmitMRU, writeCodeReject, sendProtocolReject, sendEchoReply -->

A PPP reader waits in Go's runtime poller, so an idle line holds no OS thread.
Linux wakes a poller only when the `/dev/ppp` file was already attached to its
channel or unit when the poller started to watch it. Ze therefore reads through
a second descriptor that it makes after the attach. Closing a session ends the
read, closes that descriptor and then closes the original file, so the kernel
releases the channel or unit at the close that Ze records.
When many lines end at the same moment, at most 64 of their disconnects run in
the kernel at once and the others wait without a thread. On Ze's own kernel, Ze also
removes their `pppN` interfaces in groups of up to 64. On a kernel without that
request, it removes them one at a time.
<!-- source: internal/component/l2tp/ppp/kernel/unit_release.go -- unitReleaser, maxUnitsPerRelease -->
<!-- source: internal/component/l2tp/ppp/kernel/relay_reader_linux.go -- interruptibleFDFile, openPolledReader -->
<!-- source: internal/component/l2tp/ppp/kernel/kernel_call_slots.go -- withKernelCallSlot -->

Each session reads both descriptors, one long-lived reader for each. LCP,
authentication and the first NCP negotiation all run on the channel, because
Ze connects the channel to the unit (`PPPIOCCONNECT`) only once NCP is up.
From then on Linux queues on the channel only a frame whose protocol is 0xc000
or above (LCP, PAP, CHAP) or a CCP fragment, and every other control frame
(IPCP, IPv6CP, CCP or an unknown protocol) on the unit (`ppp_input` and
`ppp_receive_nonmp_frame`, `drivers/net/ppp/ppp_generic.c`). The unit reader
sleeps until that connect, and both readers feed the one session loop, so an
IPCP Terminate-Request, renegotiation or unknown Code after session-up is
answered like any other. The unit reader reads EOF when the channel is
disconnected or unregistered, and waits for the next connect. A unit read
error ends the session. After an LCP restart disconnects the channel, Linux
still hands out the frames queued on the unit before the disconnect, and those
belong to the NCP lifetime that ended. So before it connects again, the session
discards everything the unit delivers until the reader reads EOF, and only then
connects.
<!-- source: internal/component/l2tp/ppp/session_run.go -- run, readUnitFrames, wakeUnitReader, awaitUnitDrained -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- resetNCP -->
The PPP driver closes both the channel and unit on natural exit or explicit
stop. Shutdown, channel attachment and detachment, and post-NCP interface
setup share a lock so an ioctl cannot use a recycled descriptor.
<!-- source: internal/component/l2tp/ppp/session_run.go -- closeFiles, afterLCPOpen -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- resetNCP -->

The L2TP kernel worker transfers the channel and unit to PPP only after the
reactor confirms that the original session is still present. The transfer
clears those descriptors from the worker; its teardown still closes the
PPPoX transport. Bridged sessions and sessions without a PPP driver stay
worker-owned. A cancelled delivery closes the claimed descriptors; an
accepted queue item belongs to PPP even if rejected or drained during stop.
<!-- source: internal/component/l2tp/kernel_linux.go -- preparePPPTransfer, takePPPConfig -->
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleKernelSuccess -->
<!-- source: internal/component/l2tp/ppp/manager.go -- dispatch, spawnSession -->


LCP accepts an Ack only when its Identifier and complete option bytes match
the last request. Nak and Reject replies also need the matching Identifier;
Reject options must be an unchanged, ordered subset of that request.
Rejected options stay out of subsequent requests. Unanswered retransmissions
retain their Identifier, while a changed request or valid reply advances it.
An LCP or NCP configuration response must fit the session transmit limit
with all required options intact. If it cannot, Ze reports session failure
and stops negotiation before an unsent response can advance its state.
Echo packets carry zero until Magic-Number negotiation succeeds, then the
local Magic-Number; received Echo packets must carry the peer's value.
<!-- source: internal/component/l2tp/ppp/lcp.go -- ValidateLCPReply -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- handleLCPPacket, sendConfigureRequest, transmitMagic -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- sendConfigureAck, sendConfigureNakOrReject -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- sendNCPConfigureAck, sendNCPConfigureNakOrReject -->
LCP enters Opened before authentication and NCP execute. If those phases
receive an LCP restart or termination, they unwind into the new LCP state
instead of restoring Opened. Periodic CHAP and MS-CHAPv2 authentication
follow the same rule: the session loop resumes LCP negotiation or waits
for the termination grace timer before notifying the transport to close.
Echo and periodic authentication timers stop while LCP is outside Opened.
<!-- source: internal/component/l2tp/ppp/session_run.go -- run, applyTransition -->

Leaving LCP Opened ends the previous PAP decision and both NCP lifetimes.
Ze disconnects an attached channel from its PPP unit before replacement
authentication and NCP, so control frames return to the channel reader.
A failed disconnect or interface-resource removal ends the session instead of
reusing the unit. Ze removes IPCP interface resources and stops the IPv6 service
before clearing their negotiation state and cached frames. An LCP-down event then
notifies the transport that the previous network phase has ended. If NCP
had started, PPP waits for the transport to acknowledge resource cleanup
before continuing LCP. This prevents old cleanup from removing a replacement
allocation or profile for the same session. All of this holds for a session
not yet established, and for a renegotiation that ends the session.

An established session (one that already reported session-up) whose peer
renegotiates LCP keeps its subscriber session. The PAP reply cache still
clears, both NCPs still restart and the channel is still disconnected from its
unit before NCP, but no replacement authentication runs: Ze's renegotiated
Configure-Request names no Authentication-Protocol (RFC 1661 Section 3.5), so
the link has no authentication phase and no Access-Request is sent. PPP sends
no LCP-down and waits for no cleanup acknowledgment. The session keeps its
username, profile, addresses and network lifetime; the transport learns of the
restart through each Opened family's release and its acknowledged
reassignment on the kept addresses, and the reopen is reported as a parameter
change, never a second session-up. A session under `reauth-interval` keeps its
Authentication-Protocol and runs one periodic round before NCP, and a
re-authentication accepted for another User-Name ends the session, and
`ze show errors` lists it as `doctor-ppp-reauth-username-changed` with both
names. If no NCP
reopens within the no-NCP bound, Ze sends an LCP Terminate-Request and the
session ends with Idle Timeout.
<!-- source: internal/component/l2tp/ppp/ncp.go -- renegotiateNCP -->
<!-- source: internal/component/l2tp/ppp/auth.go -- renegotiatedAuthMethod, acceptAuthDecision -->

NCP packets received before the new authentication completes are discarded,
including while LCP is already Opened; on an established session's
renegotiation NCP packets are accepted once LCP is Opened again (RFC 1661
Section 3.4 still discards them while LCP is outside Opened). Once NCP restarts, Configure replies
must match the Identifier of its latest transmitted request. An Ack must
also match all request options exactly; Reject options must remain an
unchanged, ordered subset. These checks prevent an old reply from completing
the replacement negotiation or changing its addresses.
<!-- source: internal/component/l2tp/ppp/session_run.go -- performAction, handleFrame -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- runNCPPhase, resetNCP, validNCPReply -->


Ze answers each RFC 5072 Section 4.1 comparison outcome for the peer's
Interface-Identifier option:

| The peer's Configure-Request | Ze answers |
|------------------------------|------------|
| A non-zero identifier that differs from Ze's | Configure-Ack, and the identifier is recorded as negotiated |
| A zero identifier, or one equal to Ze's | Configure-Nak carrying a freshly drawn non-zero identifier with the "u" bit clear |
| No Interface-Identifier option at all | Configure-Nak carrying a suggestion the FIRST time. Every later request that still omits it is Acked, so a client whose implementation does not support the option converges rather than being asked forever |
| Two Interface-Identifier options | Refused, the same as any other malformed option list |
| A zero identifier while Ze's own is also zero | Configure-Reject with the identifier set to zero, which ends that negotiation |

A session can reach IPv6CP Opened without the peer ever supplying an
identifier, through the missing-option case above. Ze starts no IPv6
service, installs no route and publishes no IPv6 address for such a
session: an all-zero identifier would make the peer's link-local address
`fe80::`, which is not the subscriber's. The session stays up with IPv4
alone, and the refusal is logged and counted (see Prometheus metrics).

<!-- source: internal/component/l2tp/ppp/ncp.go -- requestIPv6CPInterfaceID declined path, evalIPv6CPRequest, buildNakOrReject -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- afterLCPOpenIPv6Service -->

Authentication and NCP have configurable timeouts. The Restart timer and the
`max-terminate`, `max-configure` and `max-failure` counters are set under
`lcp`, as described above. IPCP and IPv6CP each run their own Restart timer and
counter from the same Restart time, `max-configure` and `max-terminate`: an NCP Configure-Request the peer does not
answer is sent again each Restart time, `max-configure` times in all, and that
NCP then stops. A Terminate-Request from the peer leaves that NCP stopping for
one Restart time.

<!-- source: internal/component/l2tp/ppp/ncp_restart.go -- armNCPRestartTimer, spendNCPRestartCount, handleNCPRestartTimeout -->
<!-- source: internal/component/l2tp/pppconfig/lcp.go -- ParseLCP -->


Proxy LCP (RFC 2661 Section 4.4.5) is the LAC's record of the LCP it already
negotiated with the subscriber, sent in ICCN as AVPs 26 to 28. The RFC lets an
LNS use it to continue "without renegotiation of LCP", and notes that "the LNS
policy may be to enter an additional round of LCP negotiation and/or
authentication if the LAC is not trusted". The `proxy-lcp` leaf picks the
policy:

| `proxy-lcp` | What the LNS does |
|-------------|-------------------|
| `accept` (default) | When all three AVPs parse and the proxied method is in the auth allow-list and the proxied MRU fits `mru`, LCP opens on the LAC's values. Partial, malformed or out-of-policy proxy data is renegotiated. |
| `renegotiate` | The AVPs are ignored. Ze sends its own Configure-Request with its own Magic-Number, MRU and Auth-Protocol; the subscriber, Opened with the LAC, renegotiates (RFC 1661 Section 4.3). |

Under both values Ze then authenticates the subscriber itself, with a fresh
CHAP Challenge, or by waiting for a PAP Authenticate-Request. On `renegotiate`
the method is the configured one, never the LAC's. Ze does not use the proxy
authentication AVPs (RFC 2661 Section 9.5). `show l2tp session | limit id <id>` reports
what happened in the `proxy-lcp` key: `accepted`, `renegotiated`, `none` (the
ICCN carried no proxy LCP), or null before LCP first opens. The leaf is global
to the LNS, not set per LAC.

```ze
l2tp {
    proxy-lcp renegotiate;
}
```
<!-- source: internal/component/l2tp/ppp/proxy.go -- admitProxyLCP, EvaluateProxyLCP -->
<!-- source: internal/component/l2tp/ppp/auth.go -- acceptProxyPolicy -->
<!-- source: internal/component/l2tp/config.go -- parseProxyLCPPolicy -->

NCP enablement is controlled via the `ncp` container under `l2tp`:

```ze
l2tp {
    ncp {
        enable-ipcp true
        enable-ipv6cp true
        timeout 30
    }
}
```

`timeout` (seconds, default 30) is the no-NCP bound: how long a session may
hold the link with no NCP open. It runs from the start of NCP negotiation, and
again from the moment the last open NCP closes after the session came up; a
peer that keeps one NCP negotiating cannot extend it. Expiry before the
session came up ends it with NAS Error; expiry after it ends it with an LCP
Terminate-Request and Idle Timeout.

<!-- source: internal/component/l2tp/yang/ze-l2tp-conf.yang -- ncp container -->

## Authentication

Ze separates PPP authentication wire format from credential validation.
PPP negotiation settings such as `allow` belong under `l2tp authentication`. The
`l2tp auth` container belongs to the L2TP schema. The local and RADIUS
plugins each add their backend settings under it.
<!-- source: internal/component/l2tp/yang/ze-l2tp-conf.yang -- auth container -->
<!-- source: internal/component/l2tp/plugins/authlocal/yang/ze-l2tp-auth-local-conf.yang -- local augment -->
<!-- source: internal/component/l2tp/plugins/authradius/yang/ze-l2tp-auth-radius-conf.yang -- radius augment -->
The subsystem handles the PPP auth protocol (PAP/CHAP wire framing),
then dispatches an `EventAuthRequest` to the registered auth handler.
The handler responds with accept/reject via a channel.

Authentication results obey the session transmit limit. PAP and CHAP trim
only optional display text. MS-CHAPv2 preserves the complete authenticator
response on success and the structured error fields on failure, shortening
only human-readable text. Cached PAP replies preserve their original outcome
with an empty message. A required structured result that cannot fit fails
visibly instead of sending a truncated authenticator or challenge field.

Every MS-CHAPv2 refusal carries the RFC 2759 Section 6 fields, whichever
backend refuses it: `E=691 R=0 C=<the challenge sent> V=3 M=<reason>`. When the
RADIUS server sent an MS-CHAP-Error with its Access-Reject, `E=`, `C=` and `M=`
are the server's, so a client can tell an expired password (`E=648`) from a
wrong one. A server challenge that is not 32 hexadecimal digits is replaced
with the one Ze sent, and a server error with no `M=` text takes the
Reply-Message. `R=` is always 0, because Ze closes the link after a refusal.
<!-- source: internal/component/l2tp/ppp/mschapv2_failure.go -- AuthReplyMessage, ParseMSCHAPv2Failure, MSCHAPv2Failure.Message -->
<!-- source: internal/component/l2tp/plugins/authradius/handler.go -- rejectMessage, extractMSCHAPError -->
<!-- source: internal/component/l2tp/ppp/pap.go -- runPAPAuthPhase, reanswerPAP -->
<!-- source: internal/component/l2tp/ppp/chap.go -- runCHAPAuthPhase -->
<!-- source: internal/component/l2tp/ppp/mschapv2.go -- runMSCHAPv2AuthPhase, fitMSCHAPv2FailureMessage -->

By default, new sessions advertise `auth-method chap-md5` and
`allow-no-auth false`. A peer's Configure-Nak can select only an untried
permitted method. Ze offers every available CHAP variant before PAP, even if
the peer keeps suggesting PAP; an unknown, unlisted or already-tried
suggestion advances to the next untried permitted method.

If none remains, required authentication closes LCP with Terminate-Request
before Opened: no authentication request or network-phase work runs. A valid
Configure-Reject removes the entire Auth-Protocol option for that negotiation,
even when unused methods remain; required authentication closes LCP in that
case too. With `allow-no-auth true`, either refusal instead continues without
the option and uses the no-wire-auth handler. Set that opt-in only for lab
peers or explicit no-auth deployments; `auth-method none` requires it.

With `auth-method pap` and no explicit allow-list, the first Configure-Request
offers CHAP-MD5 and a Nak toward PAP selects PAP next. An explicit PAP-only
policy offers PAP directly. RFC 1334 Section 2 requires an implementation that
includes CHAP to offer it before PAP.
<!-- source: internal/component/l2tp/ppp/auth.go -- initialAuthMethod -->

`authentication { allow [ chap-md5 ms-chap-v2 ]; }` declares an ordered set
of permitted methods. It must include `auth-method`, cannot contain `none`,
and cannot accompany `auth-method none`. With no list, `chap-md5` permits
only CHAP-MD5, `ms-chap-v2` only MS-CHAPv2, `pap` permits CHAP-MD5 then PAP,
and `none` has an empty policy. Explicit ordering never makes PAP precede
an available CHAP method. Configuration validation and reload refuse invalid
lists rather than replacing malformed explicit input with a broader default.
<!-- source: internal/component/l2tp/ppp/auth_policy.go -- ResolveAuthAllow -->

The editor adds one allowed method per command. For example,
`set l2tp authentication allow chap-md5`, followed by
`set l2tp authentication allow pap`, permits both methods. A refusal prints
the commands for its transport, retaining permitted methods before adding the
peer's suggestion. Run them only if that additional method is intended;
changing the peer to accept an already permitted method needs no policy edit.
<!-- source: internal/component/l2tp/ppp/auth.go -- refuseAuthMethod -->
<!-- source: internal/component/cli/model_commands_edit.go -- cmdSet -->
<!-- source: internal/component/cli/editor_commands.go -- SetValue, setLeafListMember -->

Proxy LCP is subject to the same policy. A proxied method outside the permitted
list, an unknown Auth-Protocol, or absent authentication when authentication is
required causes Ze to run normal LCP instead. Ze also renegotiates if the LAC's
Last-Sent receive MRU exceeds `l2tp mru`; an absent Last-Sent MRU means 1500.
The peer's Last-Received receive MRU remains the negotiated peer value.
The shared interface setup caps the transmit MTU at the smaller of that value
and the session's configured MRU, including when the peer omitted its option.
A peer receive MRU of 1500 or 9000 can therefore remain admitted under a
1492 local policy; authentication and IPCP still complete with a transmit
MTU of 1492.
<!-- source: internal/component/l2tp/ppp/auth.go -- selectAuthFallback, refuseAuthMethod, acceptProxyPolicy -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- afterLCPOpen -->

Ze also runs normal LCP when a proxied MRU or Magic-Number is malformed: the
wrong width, listed twice, or a Magic-Number of zero.

Ze never authenticates from the Proxy Authen AVPs. The Proxy Authen Name only
seeds the displayed username until an authenticated identity replaces it. A
session with no such identity (no authentication ran, or the peer authenticated
with an empty name) keeps the LAC's unverified Name, and RADIUS accounting sends
it as User-Name. A proxied CHAP or MS-CHAPv2 session gets a fresh Challenge from
Ze. PAP is started by the peer, so a proxied PAP session waits 6 seconds for the
peer's Authenticate-Request. A peer that sends none, because the LAC already
finished PAP with it, gets a new round of LCP from Ze and authenticates again,
so such a session comes up about 6 seconds later than one that needs no new
round.
<!-- source: internal/component/l2tp/session_fsm.go -- handleICCN -->
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleSessionIPAssigned -->
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- onSessionIPAssigned, buildAcctPacket -->
<!-- source: internal/component/l2tp/ppp/proxy.go -- decodeProxyMRU, decodeProxyMagic -->
<!-- source: internal/component/l2tp/ppp/pap.go -- proxyPAPRequestWait, runPAPAuthPhase, renegotiateProxiedLCP -->

IPv6CP is enabled by default, so the configured MRU must be at least 1280.
For IPv4-only service, set `l2tp ncp enable-ipv6cp false` before using an
MRU from 68 through 1279. Validation checks the effective combination at
initial load and reload; a refused reload keeps the previous session policy.
The shared PPP driver also rejects a directly supplied cap that is too small
for its enabled protocols. The receive buffer capacity remains 1500.
<!-- source: internal/component/l2tp/config_policy.go -- validateMRUPolicy, validateMRUNCP -->
<!-- source: internal/component/l2tp/config.go -- ExtractParameters -->
<!-- source: internal/component/l2tp/subsystem_reload.go -- extractFromProvider -->
<!-- source: internal/component/l2tp/ppp/manager.go -- spawnSession -->

When an otherwise valid peer negotiates an MRU smaller than 1280, Ze does not
start IPv6CP or allocate an IPv6 address. IPv4 can still establish using the
peer's smaller limit. An IPv6-only session fails with an MRU diagnostic rather
than reporting usable service. A later LCP negotiation can restore IPv6 when
the new directional MRUs support 1280: it starts from the configured MRU again,
so a smaller value the peer Nakked in an earlier negotiation does not carry
over. Peer MRUs smaller than 68 are Nakked to 68 instead of causing Ze to
install an MTU larger than the agreed limit.
<!-- source: internal/component/l2tp/ppp/mru_policy.go -- ipv6MRUSupported -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- runNCPPhase, onNCPOpened -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- negPolicy, handleLCPPacket -->
<!-- source: internal/component/l2tp/ppp/auth.go -- resetAuthNegotiation -->

Two auth handlers ship with ze. The slot holds one handler, and configuration
decides its owner: `l2tp-auth-radius` claims it when a RADIUS server is
configured, and `l2tp-auth-local` keeps it otherwise. Both transports resolve
that slot for each authentication request. Applying a RADIUS configuration
switches subsequent requests to RADIUS; removing the `auth radius` block
returns them to the current local user table, including credentials changed
while RADIUS owned the slot. An in-process RADIUS plugin restart preserves
that local fallback.
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- activateRadiusConfig claims the slot -->

### l2tp-auth-local

Built-in static user list with PAP and CHAP-MD5 support.
Configured under the `l2tp` config tree:

```ze
l2tp {
    auth {
        local {
            user alice {
                password hunter2;
            }
        }
    }
}
```

PAP and CHAP-MD5 require a configured user. Without one, the local handler
rejects authentication. Explicit no-auth sessions need no user entry;
`allow-no-auth true` must permit them.

`l2tp-auth-local` runs inside the daemon only: the L2TP and PPPoE servers check
a login against the users the daemon holds, and a process of its own would load
them where no server reads them. A commit refuses `process separate;` for it,
`ze doctor` reports an `external` block that runs it, and
`ze plugin l2tp-auth-local` says why it stops. Each gives the endpoint to write:
`bus { endpoint l2tp-auth-local { internal l2tp-auth-local; } }`.
<!-- source: internal/component/l2tp/plugins/authlocal/register.go -- init -->

### l2tp-auth-radius

RADIUS client plugin providing:

- **Access-Request** -- PAP/CHAP-MD5/MS-CHAPv2 credential forwarding to
  RADIUS servers with failover and retry
- **Accounting** -- Start, Stop, and Interim-Update records (RFC 2866),
  reporting the subscriber address as Framed-IP-Address
- **CoA/DM** -- Change of Authorization and Disconnect-Message listener
  (RFC 5176) for RADIUS-initiated session changes and disconnects. Add
  `allow-from` and `deny-from` under `l2tp auth radius` to narrow which
  configured RADIUS servers may send CoA/DM packets (`ze_radius_coa_source_refused_total`;
  operator lists narrow configured servers and never widen RFC 5176 trust to
  unconfigured sources). See [Service source access lists](../source-access-lists/index.md).
<!-- source: internal/component/l2tp/plugins/authradius/yang/ze-l2tp-auth-radius-conf.yang -- uses policy:source-access -->
<!-- source: internal/component/l2tp/plugins/authradius/metrics.go -- coaSourceRefused -->

A RADIUS server that does not answer a subscriber login is marked down. Later
logins ask the servers that are up first, then the ones that are down, because a
subscriber has no other login method. Ze checks the server at once, then every
30 seconds, and uses it in its place again when it answers. `show aaa servers`
lists these servers with the purpose `subscriber`, and says why one is down.
Accounting keeps the configured order. See
[RADIUS server order](../radius/index.md#server-order).
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- activateRadiusConfig -->
<!-- source: internal/component/radius/silent_server.go -- Client.route -->

`l2tp-auth-radius` runs inside the daemon only: the L2TP and PPPoE servers call
the login handler it registers with them, and a process of its own cannot reach
them. A commit refuses `process separate;` for it, `ze doctor` reports an
`external` block that runs it, and `ze plugin l2tp-auth-radius` says why it
stops. Each gives the endpoint to write:
`bus { endpoint l2tp-auth-radius { internal l2tp-auth-radius; } }`.
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- init, RunsInProcessOnly -->

The RADIUS handler accepts explicit no-auth sessions without an Access-Request.
RADIUS remains available for accounting.

For sessions that require authentication, RFC 2865 Section 4.1 requires
User-Password, CHAP-Password, State, or authentication information defined by
an extension. The handler denies a request without a usable credential with
`no usable credential`. Section 5 forbids text of length zero, so an empty
PAP Peer-ID produces an Access-Request without User-Name rather than an empty
User-Name attribute.

A PAP password can have at most 128 octets, the longest User-Password that RFC
2865 Section 5.2 permits. Ze refuses the login of a longer one with `password is
longer than the 128 octets RADIUS can carry` and asks no server. The refusal is
an INFO line with the subscriber's name and never the password. CHAP-MD5 and
MS-CHAPv2 send a digest and have no such limit in RADIUS.
<!-- source: internal/component/radius/attr.go -- MaxUserPasswordLen -->
<!-- source: internal/component/l2tp/plugins/authradius/handler.go -- handle -->

An Access-Accept naming a Service-Type other than Framed-User is treated as an
Access-Reject, and the session is denied with `unsupported Service-Type`. The
LNS provides framed PPP access and asks for it by name, so an Accept authorizing
anything else authorizes a service ze cannot bring up (RFC 2865 Sections 5.6
and 1.1). The same holds for the framing: an Access-Accept whose Framed-Protocol
is anything but PPP (SLIP, ARAP, X.75, the other framings RFC 2865 lists, or
a value it does not define) is treated as an Access-Reject, and the session is
denied with `unsupported Framed-Protocol`, because L2TP carries PPP frames only. An Accept
with no Framed-Protocol is honored.

For MS-CHAPv2 the Accept must also carry an MS-CHAP2-Success that Ze can use, and
one that does not is denied with `no usable MS-CHAP2-Success in Access-Accept`.
The `problem` of the warning line says which check failed: no attribute, no
Ident, the Ident of another exchange, a wrong length, or no `S=` and 40
hexadecimal digits. RFC 2759
completes the method with a 20-octet Authenticator Response the client checks,
so an Accept without one authorizes a session neither end can finish. The
attribute is not that value: RFC 2548 Section 2.3.3 defines it as an Ident
octet followed by the string `S=` and the response as 40 hexadecimal digits, so
ze strips the Ident and decodes the digits rather than passing the attribute
through. The Ident must be the Identifier of the subscriber's own Response, and
nothing may follow the 40 digits: an attribute that fails either check is not
used.
<!-- source: internal/component/l2tp/plugins/authradius/handler.go -- buildAuthAttrs, doRADIUS, extractMSCHAP2Success, mschap2SuccessProblem, decodeMSCHAP2Success -->

Ze does not encrypt PPP: it has no MPPE. For every authentication method, Ze
treats an Access-Accept as an Access-Reject when a Microsoft attribute requires
PPP encryption, or when Ze cannot tell whether one does:

| The Access-Accept carries | The subscriber is told | Change on the RADIUS server |
|---------------------------|------------------------|-----------------------------|
| MS-MPPE-Encryption-Policy 2 (Encryption-Required, RFC 2548 Section 2.4.4) | `PPP encryption required but not supported` | Remove MS-MPPE-Encryption-Policy from the subscriber's profile, or set it to 1 |
| An MS-MPPE-Encryption-Policy that is not four octets | `the RADIUS encryption policy cannot be read` | The same |
| A Microsoft (vendor 311) attribute that Ze cannot decode, because it can hold the policy | `a Microsoft attribute from the RADIUS server cannot be read` | Correct the lengths in the Microsoft attributes of the subscriber's profile |

Ze accepts the value 1 (Encryption-Allowed) and serves the session without
encryption. The warning line and `ze show errors` carry
`doctor-radius-encryption-required`, name the subscriber and give the change.
<!-- source: internal/component/l2tp/plugins/authradius/encryption_policy.go -- refuseForEncryption, reportEncryptionRefusal -->

Ze also treats an Access-Accept as an Access-Reject when an attribute has a
length its RFC does not allow (RFC 2865 Section 5). This applies to every
attribute type Ze knows, also when Ze does not use the attribute: a
Framed-IPv6-Prefix, for example, carries 2 to 18 octets. These attributes carry
exactly four octets: Service-Type, Framed-Protocol, Framed-IP-Address,
Framed-IP-Netmask, Framed-MTU, Session-Timeout, Idle-Timeout,
Acct-Interim-Interval, MS-Primary-DNS-Server and MS-Secondary-DNS-Server. These
carry at least one octet: Filter-Id, Framed-Pool, Framed-Route,
Framed-IPv6-Route, Class and Reply-Message. A Vendor-Specific attribute of any
vendor carries at least five octets, the vendor number and one more (RFC 2865
Section 5.26). An attribute type Ze does not know refuses nothing, and neither
does Chargeable-User-Identity, whose length Ze does not check. The
subscriber is told `an attribute from the RADIUS server has a wrong length`. The
warning line and `ze show errors` carry `doctor-radius-attribute-invalid`, name
the subscriber, the attribute and the length it had, and give the change. The
usual cause is a dictionary on the RADIUS server that gives the attribute another
type, or an empty string in the subscriber's profile.
<!-- source: internal/component/l2tp/plugins/authradius/attribute_length.go -- refuseForAttributeLength -->
<!-- source: internal/component/radius/attribute_length.go -- InvalidAttributeLength, attributeLengths -->

A server can pack several sub-attributes in one Vendor-Specific attribute (RFC
2865 Section 5.26). Ze reads every one, in an Access-Accept, an Access-Reject
and a CoA-Request. A malformed sub-attribute is not used, and neither is what
follows it in the same attribute. Three cases are refused instead. In an
Access-Accept, a malformed Microsoft attribute refuses the login, and so does a
Microsoft DNS server attribute of a wrong length, both as above. In a
CoA-Request, one malformed or unsupported sub-attribute refuses the whole request
with NAK 407.
<!-- source: internal/component/radius/attr.go -- DecodeVSAs, Packet.VSAs -->

A login whose handling meets a Ze defect (a Go panic) is denied with
`internal error`, and every other login is served as before. The panic is
logged at ERROR with the tunnel and session and the stack, counted in
`ze_task_panics_total{component="radius-auth",task="request"}`, and written as
a crash record that `ze show crashes` lists. Any count above zero is a Ze defect
to report with that record.
<!-- source: internal/component/l2tp/plugins/authradius/handler.go -- doRADIUS -->
<!-- source: internal/component/l2tp/plugins/authradius/panic_guard.go -- authRequestTask -->

Every Accounting-Request carries Acct-Status-Type, Acct-Session-Id, Service-Type
(Framed), Framed-Protocol (PPP), NAS-Port-Type (Virtual), NAS-Port and
Event-Timestamp. User-Name and Calling-Station-Id are added when the session has
one: a session the LNS never authenticated has no username, a call whose peer
sent no Calling Number AVP has no station id, and RFC 2866 Section 5 forbids
sending text of length zero. NAS-Port-Id is added when the operator configured a
template. Each Class attribute of the Access-Accept the session was admitted
under is repeated in every record, its octets unmodified and in the order the
Access-Accept carried them (RFC 2865 Section 5.25); Ze never interprets one, and
a periodic re-authentication round or an LCP renegotiation does not replace
them. Stop and Interim-Update add Acct-Session-Time. Their traffic counters
measure the current network lifetime, excluding traffic from an earlier
lifetime on the same PPP unit. They are read from the PPP unit Ze created for
the session, never by interface name, so renaming the pppN device or a later
session reusing its name cannot change them. Display-counter clears do not
change them. A Stop waits up to 10 seconds for PPP's final measurement of the
session's network. RFC 2869 gigaword counters carry the upper 32 bits when
nonzero. If the counter baseline or a later snapshot is unavailable, or the
final measurement does not arrive within those 10 seconds, Ze logs the failure
and omits the traffic counters instead of reporting zero.

A record sent without its traffic counters is also a
`doctor-radius-accounting-counters` finding of the runtime doctor check
`l2tp-radius-accounting`, one per session, named by its tunnel, session and
Acct-Session-Id, with the cause. The billing record is then incomplete, never
wrong. The counters are cumulative, so a later record of the same session that
carries them clears the finding. A missing baseline, a reading below the
baseline and a network that could not be captured last for the session, and a
Stop without counters stays until the plugin stops. Read the cause with
`show warnings`, then inspect the session with `show l2tp session | limit id <id>`;
`show diagnostic doctor-radius-accounting-counters` explains each cause.
<!-- source: internal/component/l2tp/plugins/authradius/acct_health.go -- recordCountersOmitted, clearCountersOmitted, checkAccountingHealth -->
<!-- source: internal/component/l2tp/plugins/authradius/register_acct_doctor.go -- codeRADIUSAccountingCounters -->

The Acct-Session-Id is `tunnelID-sessionID-boottag-sequence`, and the Start,
Interim-Update and Stop records of one session carry the same one. The sequence
restarts with the process, so the boot tag keeps ids from repeating across a
restart: 24 hex digits, the Unix seconds read when the first session after
startup is accounted, then 64 random bits. On a box with no real-time clock that
starts sessions before NTP answers, two boots can read the same second, and the
random half still tells their ids apart.
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- genSessionID, mintBootTag -->

PPP waits for address publication and the L2TP accounting callback to capture the
initial raw interface counters before it enables forwarding. This includes a
replacement network lifetime on the same PPP unit. Accounting-Start runs
asynchronously; forwarding does not wait for a RADIUS server response. PPPoE accounting runs on the subscriber session events, under the canonical
subscriber ID, with counters from the source the PPPoE subsystem registers.

Each session's Start, Interim-Update and Stop records come from one task of its
own, in that order: the Stop leaves only after the session's Start and every
Interim-Update was acknowledged or given up. Each record waits at most 10
seconds for an answer, retransmissions included. When a session ends, Ze
records the end of service (the cause, the session time, the Event-Timestamp
instant and the traffic counters) and hands the Stop to that task without
waiting for the server. A silent accounting server therefore does not hold up
the control traffic of other tunnels, and the Stop still reports when service
ended, even when it leaves later.
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- runAccounting, onSessionDown, acctSession.end, captureEnd, sendAcctPacket -->

A session sends all its records to the accounting servers and with the NAS
identity that were configured when it started. A reload that changes the
RADIUS servers or the NAS identity applies to the sessions that start after it;
the sessions already up keep the old client until each has sent its Stop. On
shutdown, and when the RADIUS configuration is removed, every live session gets
a Stop with Admin Reboot. Ze waits at most 10 seconds in total for every Stop
still owed, then gives up on the rest and logs each one with its
Acct-Session-Id.
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- setClient, acctEndpoint, stopDetached, awaitTasks -->
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- runPlugin -->

A record that no accounting server acknowledged is logged and is a
`doctor-radius-accounting-unacknowledged` finding of the runtime doctor check
`l2tp-radius-accounting`, one per session, named by its tunnel, session and
Acct-Session-Id. The session stays up (RFC 2866). A later acknowledged record
of the same session clears the finding; an unacknowledged Stop stays until the
plugin stops. Restore the accounting server's reachability and shared key, then
check with `show diagnostic doctor-radius-accounting-unacknowledged`.
<!-- source: internal/component/l2tp/plugins/authradius/acct_health.go -- recordAccountingOutcome, checkAccountingHealth, acctHealthDeclaration -->
<!-- source: internal/component/l2tp/plugins/authradius/register_acct_doctor.go -- codeRADIUSAccountingUnacknowledged -->

A Ze defect (a Go panic) met in a session's Start or Interim-Update ends those
records only: the session stays up, every other session accounts as before, and
the session's Stop record is still sent when it ends, because RFC 2866 Section 2
ties the Stop to the end of service delivery. The panic is logged at ERROR with
the tunnel and session and the stack, counted in
`ze_task_panics_total{component="radius-auth",task="accounting"}`, and written
as a crash record that `ze show crashes` lists.
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- runAccounting, containAccounting -->
<!-- source: internal/component/l2tp/plugins/authradius/panic_guard.go -- accountingTask -->

Event-Timestamp (type 55) is four octets of seconds since 1970-01-01 00:00 UTC,
which RFC 2869 Section 5.3 defines. Calling-Station-Id (type 31) is the L2TP
Calling Number AVP the peer sent, or the subscriber MAC address on the PPPoE
relay path.

Acct-Delay-Time (type 41) reports how many seconds ze has been trying to send
that record, counted from its first attempt, which is what RFC 2866 Section 5.2
asks for. It is zero on the first transmission and it is updated on every
retransmission. RFC 2866 Section 4.1 makes that update change the Identifier
and the Request Authenticator as well, so a server that sees a repeat of an
accounting record sees a new Identifier. An Access-Request is unaffected: its
retransmission is byte for byte the first packet, with the same Identifier,
which is what RFC 2865 Section 2.5 requires.

The Stop record adds Acct-Terminate-Cause (type 49), and no other record
carries it. RFC 2866 Section 5.10: "This attribute indicates how the session was
terminated, and can only be present in Accounting-Request records where the
Acct-Status-Type is set to Stop." The value is one of that section's integers:
User Request (1) when LCP reaches Closed or Stopped (a subscriber's LCP
Terminate-Request reaches Stopped one Restart time after ze's Terminate-Ack,
and ze then sends the CDN), Lost Carrier (2) for
unanswered LCP echo probes and for a peer that stops answering at the tunnel
level, Lost Service (3) for every session on a tunnel the peer ended, Idle
Timeout (4) and Session Timeout (5) for the
two RADIUS timers, Admin Reset (6) for an operator clear and for a RADIUS Disconnect-Request, Admin
Reboot (7) for the sessions still up when ze shuts down or the RADIUS
configuration is removed, NAS Request (10) when the PPP
driver stops a running session, and NAS Error (9) for a failure ze detected or a
teardown it cannot attribute. Ze reports NAS Error rather than guessing a more
specific cause. A subscriber whose CPE Code-Rejects a packet LCP needs (a
Configure or Terminate packet, a Code-Reject or a Protocol-Reject), or
Protocol-Rejects LCP itself, gets an LCP Terminate-Request and a Stop with NAS
Error: RFC 1661 Section 4.3 calls that rejection "an unrecoverable error that
terminates the connection." A CPE that Code-Rejects Echo-Request instead gets
no further echo probe, so it is never ended for the echo replies it cannot
send; its session lives on the tunnel's own liveness check.
<!-- source: internal/component/l2tp/ppp/session_run.go -- lcpCodeRejectEvent, protocolRejectEvent, stopRejectedCode, applyTransition -->

A PPPoE subscriber hanging up sends a PADT, which Ze reports as User Request,
and a PPPoE session Ze terminates reports the subscriber MAC as its
Calling-Station-Id. A record sent without counters names a PPPoE session by
its access interface and PPPoE session ID; inspect it with
`show pppoe session | limit id <sid>`.

A subscriber hanging up reaches the record through the peer's Call-Disconnect-
Notify. Ze reads that message's Result Code (RFC 2661 Section 4.4.2) and
translates the two values RFC 2866 Section 5.10 also states: code 1, "Call
disconnected due to loss of carrier", becomes Lost Carrier, and code 3, "Call
disconnected for administrative reasons", becomes Admin Reset. The other ten
codes describe a call the far end could not place, which no Section 5.10 cause
states, so they become NAS Error rather than a guess.

Each of these four attributes is sent unless the operator holds it back with
`attributes exclude`, described below. There is no leaf that turns one on: the
default is to send it.

RFC 2866 Section 4.1 requires either NAS-IP-Address or NAS-Identifier in every
Accounting-Request, and RFC 2865 Section 4.1 requires the same of every
Access-Request, so ze always sends one of the two. Each `server` entry sets its
own IPv4 `source-address` (`<ipv4>`, `auto`, or `listener`) or a mutually
exclusive `source-listener <name>` naming an `environment l2tp server` entry.
A concrete IPv4 address (or a resolved `listener` / `source-listener` binding
address) is bound on the outbound socket and sent as `NAS-IP-Address` on both
authentication and accounting requests for that server. Under `auto`, Ze sends
no `NAS-IP-Address` and always sends `NAS-Identifier` (the configured
`nas-identifier`, or the host name when unset). When `ze start` finds zero
usable servers, the plugin keeps running and refuses every subscriber login
instead of falling back to the local L2TP user list.

Framed-IP-Address carries the address the session was actually given, which RFC
2866 Section 4.1 requires of the attribute. The value is the IPCP-negotiated
peer address the reactor put on `pppN`. RFC 2865 Section 5.8 makes the attribute
four octets, so a session with no address yet, or one whose only assignment is
IPv6, sends no attribute rather than a wrong one.
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- buildAcctPacket -->
<!-- source: internal/component/l2tp/plugins/authradius/nasidentity.go -- appendNASIdentity -->

#### Holding an attribute back

The four attributes above are sent by default, which is what a billing system
usually wants. An operator whose server or billing pipeline does not want one of
them writes an `attributes exclude` container beside `server`:

```ze-security-radius
l2tp {
    auth {
        radius {
            server main {
                address 10.0.0.10;
                key "$9$encrypted-key";
                source-address auto;
            }
            attributes {
                exclude {
                    calling-station-id {
                        packet-type [ accounting-interim ];
                    }
                    acct-terminate-cause;
                }
            }
        }
    }
}
```

Naming an attribute alone holds it back from every packet that would carry it.
Adding a `packet-type` list holds it back from the record types named there and
keeps it in the others.

Six attributes can be held back, and each accepts only the record types Ze puts
it in. A line naming any other record type is refused when the configuration is
committed.

| Attribute | Record types it accepts | What it feeds on the server |
|-----------|------------------------|------------------------------|
| `calling-station-id` (31) | the three accounting records | the line the subscriber called from, and the key FreeRADIUS matches its IP pool rows on |
| `event-timestamp` (55) | the three accounting records | when the event happened on the NAS, where a server would otherwise use its own receive time |
| `acct-delay-time` (41) | the three accounting records | how long Ze has been trying to send the record, which a server subtracts to recover the event time |
| `acct-terminate-cause` (49) | `accounting-stop` | why the session ended, which billing and churn reports read |
| `nas-port-id` (87) | the Access-Request and the three accounting records | the port text that joins one session's Access-Request to its accounting records |
| `framed-ip-address` (8) | the three accounting records | the address the session was given, which address-to-subscriber lookups read |

**Check the server before you hold Calling-Station-Id back.** FreeRADIUS is not
uniform about its fallbacks. Its default accounting queries are defensive: they
fall back to the server clock when Event-Timestamp is absent, and they default
Acct-Terminate-Cause to `NAS-Reboot`, so a record without either is still
stored. Its IP pool queries are not. `raddb/mods-config/sql/ippool/mysql/queries.conf`
matches `AND callingstationid = '%{Calling-Station-Id}'` in `stop_clear`,
`alive_update` and `start_update` with no fallback value, so a pool served by
FreeRADIUS keeps leases that never expire once attribute 31 stops arriving.
Acct-Delay-Time appears in no default query at all.

Acct-Status-Type, Acct-Session-Id and the NAS identity cannot be held back, and
the schema does not name them. RFC 2866 Section 5.13 counts the first two as
"1  Exactly one instance of this attribute MUST be present", and its Note 1
reads "An Accounting-Request MUST contain either a NAS-IP-Address or a
NAS-Identifier (or both)". Ze offers no numeric form for the same reason: a number accepts
a line that suppresses a mandatory attribute and gives the operator no
diagnostic either way.

<!-- source: internal/component/l2tp/plugins/authradius/exclude.go -- attributeExclusions, parseAttributeExclusions -->
<!-- source: internal/component/l2tp/plugins/authradius/yang/ze-l2tp-auth-radius-conf.yang -- attributes container -->

Three attributes an operator may look for are deliberately absent, because no
runtime value exists for them: Framed-Interface-Id, Framed-IPv6-Prefix and
Delegated-IPv6-Prefix.

Configured under the `l2tp` config tree:

```ze
l2tp {
    auth {
        radius {
            nas-identifier ze-lns;
            nas-port-id-format "{nas-id}:{tunnel-id}.{session-id}";
            timeout 3;
            retries 3;
            acct-interval 300;
            coa-port 3799;
            server main {
                address 10.0.0.10;
                port 1812;
                accounting-port 1813;
                key radiussecret;
                source-address auto;
            }
        }
    }
}
```

Each server entry has two destination ports. `port` (default 1812) receives
the Access-Request packets, and `accounting-port` (default 1813, the port RFC
2866 Section 3 assigns to accounting) receives every Accounting-Request: Start,
Interim-Update and Stop. A server that takes both kinds on one socket needs
`accounting-port` set to the same value as `port`, because without it the
accounting goes to 1813, where that server is not listening. The two ports share
the entry's address, shared key and failover position. Each server entry also
needs a `source-address`, the IPv4 address Ze sends from; `auto` lets the
operating system choose it.

<!-- source: internal/component/l2tp/plugins/authradius/config.go -- parseConfigFromTree, serverPort -->
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- activateRadiusConfig -->

Ze signs every Access-Request with a Message-Authenticator, and by default it
discards any answer to one that carries no Message-Authenticator: this closes
BlastRADIUS (CVE-2024-3596), where an attacker forges an Access-Accept from an
Access-Reject. A server that predates 2024 and cannot sign its answers fails
every subscriber login until it is upgraded or its entry sets
`require-message-authenticator false`. Each discard steps
`ze_radius_unsigned_response_discards_total{server}` and logs a rate-limited
warning naming the server and the exact `set` command that accepts it, and
`ze doctor` reports such a server as `doctor-radius-unsigned-response`. A
`require-message-authenticator` value other than true or false is reported as
`doctor-radius-invalid`, with the command that sets it, and that server is not
probed. The leaf never applies to accounting.
`docs/config-reference.md` ("RADIUS answer signing") has both RADIUS leaves.

<!-- source: internal/component/l2tp/plugins/authradius/config.go -- parseConfigFromTree -->
<!-- source: internal/component/radius/client.go -- dispatchResponse, discardUnsignedResponse -->
<!-- source: internal/component/l2tp/plugins/authradius/doctor.go -- checkRADIUSServers -->
<!-- source: internal/component/l2tp/plugins/authradius/doctor.go -- udpServerReachable -->

`nas-port-id-format` is the template for the NAS-Port-Id attribute (RFC 2869
Section 5.17). An LNS has no physical port to number, so the operator composes
one from `{nas-id}`, `{tunnel-id}` and `{session-id}`. Every other character is
copied. All three values are known before the session has an interface, so the
Access-Request and every accounting record of one session carry the same text
and a billing system can join them. The text is resolved once per session, so a
config reload does not move it mid-session.

Four templates are refused when the config is committed: one naming a
placeholder that does not exist, one longer than 253 characters (the largest
value a RADIUS attribute can carry), one using `{nas-id}` with no
`nas-identifier` set, and one whose widest resolution passes 253 octets because
the `nas-identifier` it expands is long. The last is a separate check because
`{nas-id}` is nine characters that expand to a name the config does not bound.
Unset sends no attribute.

<!-- source: internal/component/l2tp/plugins/authradius/nasportid.go -- validateNASPortIDFormat, validateNASPortIDResolution -->

`acct-interval` is the interim accounting cadence in seconds, and it has no
default. RFC 2869 Section 2.1 states that a locally configured value on the NAS
MUST override the value found in an Access-Accept. A leaf that is set therefore
pins the cadence of every session, and a RADIUS server cannot move it. An unset
leaf gives that decision to each session's Access-Accept. The value arrives in
the Acct-Interim-Interval attribute (type 85), which Ze clamps to 60..3600
seconds. A session runs at 300 seconds when neither side states an interval.

The choice is which side owns the cadence. An operator who sized the interval
for the NAS and the network sets the leaf. An operator who leaves it unset lets
one server retime every session that server accepts.

<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- acctInterval -->

`coa-port` enables the UDP Change of Authorization and Disconnect-Message
listener. It has no default: leaving it unset keeps the listener off, so an
upgrade cannot expose a new RADIUS endpoint unexpectedly. Port 3799 is the
standard deployment choice. Ze accepts CoA/DM requests only from addresses
listed under `server`; the authentication and accounting destination port on
each server is configured separately. When no `server` address resolves to an IP
the listener does not start at all, because there is then no dynamic
authorization client to trust and the port would answer anybody.

Ze answers a request only when every check below passes. A failed check either
discards the packet without a reply, which is what RFC 5176 requires where a
reply would confirm the shared secret to a sender that guessed wrong, or answers
a NAK carrying an Error-Cause.

| Check | Refused how |
|-------|-------------|
| Source address is a configured `server` | Discarded |
| Request Authenticator matches the shared secret for that source | Discarded |
| Code is CoA-Request or Disconnect-Request | Discarded |
| Message-Authenticator, when the request carries one, is correct | Discarded |
| Event-Timestamp is within 5 minutes | Discarded when stale, NAK 404 when absent |
| CoA-Request carries no Service-Type | NAK 405 |
| Every attribute is one Ze supports | NAK 401 |
| Every supported fixed-length attribute (NAS-Port, Acct-Terminate-Cause and Event-Timestamp) has its length | NAK 407 |
| CoA-Request: every Filter-Id and Vendor-Specific is a rate or a CoS profile Ze applies, with at most one of each | NAK 407 |
| The identification attributes Ze evaluates match exactly one session (see below) | NAK 503 for none, NAK 508 for several |
| Every part of the requested change can be carried out (a CoS profile needs an access interface) | NAK 506 |
| Each authorization owner confirmed successful backend application | NAK 506 |
| Disconnect-Request: the matched session was torn down (NAK 504 when its teardown fails, or when the L2TP service or the PPPoE subsystem stopped after the match) | NAK 504 |

Ze evaluates Acct-Session-Id, User-Name and NAS-Port as identification attributes
in both CoA and Disconnect requests. Every occurrence narrows the match.
User-Name must equal the session's user name and NAS-Port must equal its local
session ID. A request carrying none of the three matches no session and gets
NAK 503.

Other identification attributes, including NAS-Identifier and Framed-IP-Address,
are unsupported on this listener and get NAK 401. Implementing an attribute for
authentication or accounting does not imply support for its dynamic
authorization semantics. No accepted identification attribute is ignored.

The Acct-Session-Id a request can name is the one the session's
Accounting-Start carried, `tunnelID-sessionID-boottag-sequence`, and Ze keeps
it in one place: the session's entry in the subscriber registry. The RADIUS
accountant records it there before it sends the Start, and clears it when it
retires the session's accounting while the session stays up (the accounting
plugin stopping, or its RADIUS configuration removed); the entry, and the id
with it, goes when the session ends. `show subscriber | limit id <id> | extensive` prints
that id as `acct-session-id`, and prints none before accounting starts or after
it was retired. The short form `show subscriber <id> | extensive` runs the same
read. No other id selects a session: the canonical subscriber ID
`show subscriber` lists, an id from an earlier boot, an earlier incarnation of
the same tunnel and session numbers, or a retired id each get NAK 503. The
boot tag and sequence are never discarded, so an old id cannot select a later
incarnation merely because it reuses the tunnel and session numbers.

A CoA-Request that carries an Acct-Session-Id is looked up in the registry by
the whole id, for PPPoE and L2TP alike. A hit must also match every User-Name
and NAS-Port the request carries; NAS-Port is the local L2TP session ID or
PPPoE session ID for that access type. A conflicting selector therefore cannot
bypass the combination match through the registry. For an L2TP hit the
listener then captures the original session by the Birth the entry records,
and answers CoA-NAK 503 when that original is gone or now belongs to another
subscriber. The registry route refuses a CoS profile for a session whose entry
carries no access interface (no L2TP session's entry carries one) with
CoA-NAK 506, and makes no part of the change; a rate change alone is applied.

The walk over the live L2TP sessions answers what that lookup cannot: a
CoA-Request naming its session by User-Name or NAS-Port with no
Acct-Session-Id, and every L2TP Disconnect-Request. It matches the same
selectors, and compares an Acct-Session-Id with the id the registry entry of
each session holds, so it selects no session the registry would not. It too
refuses a CoS profile for an L2TP session with CoA-NAK 506, and answers NAK 508
when the selectors match several sessions. A matching Disconnect-Request for a
PPPoE session is ended by the PPPoE subsystem: it stops PPP, sends the PADT,
and the Accounting-Stop carries Admin Reset (6). Ze answers Disconnect-ACK once
the session is gone. It answers NAK 504 when the PPPoE subsystem is not running,
or when the session is not gone within two seconds; the second case is logged
and raised under `doctor-radius-coa-apply`, with `show subscriber` as the
next inspection step. The session's end clears that finding. A session that
ended on its own while the PPPoE subsystem was failing to end it leaves no
finding. An L2TP session whose teardown fails is answered NAK 504 too, and its
failure is logged and raised under the same code with the same fix, cleared the
same way.

After matching, the listener captures the original row by its Birth. CoA reads
that captured row; Disconnect waits for its captured teardown with Admin-Reset
cause before acknowledging it. A stale match gets CoA-NAK 503 or
Disconnect-NAK 504 without selecting a replacement.

<!-- source: internal/component/l2tp/plugins/authradius/coa.go -- handleCoA, applySubscriberCoA, findSubscriberSession, findSessions, issuedIDMatches, oneSession, coaSupportedAttrs -->
<!-- source: internal/component/l2tp/plugins/authradius/coa_disconnect.go -- handleDisconnect, disconnectSubscriber, disconnectSupportedAttrs -->
<!-- source: internal/component/l2tp/plugins/authradius/coa_health.go -- recordDisconnectFailure -->
<!-- source: internal/component/l2tp/subscriber/registry.go -- LookupByAcctSessionID, SetAcctSessionID -->
<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- genSessionID, recordIssuedID, onSessionIPAssigned, detach -->
<!-- source: internal/component/l2tp/subscriber/cmd/subscriber.go -- sessionFull -->

A CoA-Request that holds one change Ze cannot apply is refused whole. Ze answers
CoA-NAK and applies none of the other changes in the request, because RFC 5176
Section 2.3 makes every attribute of it mandatory. Send only the rate and the
CoS profile Ze supports, with at most one of each.
<!-- source: internal/component/l2tp/plugins/authradius/coa.go -- readCoAChange, addVendorSpecific -->

A CoA-Request prepares every requested control before changing either one.
The listener then asks the shaper and class-of-service owners to apply through
the command dispatcher and waits for their backend results before sending an
ACK. A failed operation rolls the prepared owners back in reverse order. The
shaper restores the complete state it last successfully programmed, including
both rates and the queueing discipline; it does not claim to read arbitrary
changes made outside that owner. A session the shaper does not know is refused.
A session whose rate the traffic backend refused earlier is accepted, so the new
rate can repair it. The class-of-service owner captures the VLAN maps it reads from the
interface backend. A pending rate transaction has a one-minute lease. Before
the next admitted owner operation, the shaper rolls back an expired transaction;
this also releases a prepare whose reply was lost. When the backend took the new
rate and then refuses the earlier one, the shaper keeps the original token and
snapshot for a retry. When the backend refused the new rate and refuses the earlier
one too, the transaction ends. The session then has no limit and gets the warning
`doctor-l2tp-shaper-not-applied`, and other sessions can still change their rate.
If restoration itself fails, the
listener sends NAK 506 and records that failure; it cannot claim that the backend
restored the old state.
Notifications follow successful application and carry no acknowledgement
authority. The command transport also reaches a forked owner, which refuses a
change when it has no traffic backend or does not know the session; this does
not establish support for shaping from a separate process. When traffic control
loads another backend during the change, the shaper confirms the change only after
that backend took the new rate. Otherwise the listener sends a NAK.
<!-- source: internal/component/l2tp/plugins/shaper/rate_transaction.go -- applyRate, restoreRate, commitRate -->
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- heldQoS -->

`show doctor` on the running daemon retains a `doctor-radius-coa-apply` finding
after an owner fails to apply or restore a change. It includes the backend cause
and `show l2tp shaper` as the next inspection step. When the interface has a queueing
discipline that Ze could not put back, the cause names the `tc qdisc` command that makes it
usable. Repair the backend and retry the authenticated request. A successful retry for the same session clears the
finding; session teardown and provider shutdown also clear it. Attribute refusals
handled before application do not raise that runtime finding.

<!-- source: internal/component/l2tp/plugins/authradius/coa_transaction.go -- confirmCoA -->
<!-- source: internal/component/l2tp/plugins/authradius/coa_health.go -- checkCoAHealth, recordCoAHealth, subscribeCoAHealth -->
<!-- source: internal/component/l2tp/plugins/shaper/rate_transaction.go -- executeRate, prepareRate, applyRate, restoreRate, commitRate -->

A Disconnect-Request carries identification attributes, plus the Reply-Message,
Class and Acct-Terminate-Cause the RFC 5176 Section 3.6 table admits. Ze reads
no Vendor-Specific attribute in one, so it answers a Disconnect-Request that
carries one with NAK 401.

One of these is stricter than RFC 5176, deliberately. Section 6.3 makes the
Event-Timestamp a SHOULD and lets an implementation be configurable about its
absence; Ze refuses a request that omits it, because the port takes unsolicited
packets that tear subscriber sessions down and without the attribute there is no
replay protection.

A retransmitted request is answered from a cache rather than applied twice.
RFC 5176 Section 2.3 defines a duplicate by its source address, source UDP port
and Identifier, and Ze also compares the Request Authenticator, which that
section requires a retransmission to keep. A request from the same address and
port with the same Identifier but another Authenticator is a new request: it is
processed, and its response replaces the cached one. A request from another
source port is never a duplicate, so two servers behind one NAT address do not
get each other's answers; a NAT that changes the source port between
retransmissions defeats the detection. The cache holds each response for five
minutes, the Event-Timestamp window, and only an authenticated request that
earned a response enters it.
<!-- source: internal/component/l2tp/plugins/authradius/coa.go -- replayKey, cachedReplay, rememberReplay, coaReplayWindow -->

A request whose handling meets a Ze defect (a Go panic) does not stop the
listener. When the request had passed every authentication check, Ze answers it
with a CoA-NAK or Disconnect-NAK carrying Error-Cause 506 (Resources
Unavailable), and the cache keeps that NAK for a retransmission; any other
packet is dropped, as one that fails those checks is. The listener then serves
the next request. The panic is logged at ERROR with the sender's address and
the stack, counted in `ze_task_panics_total{component="radius-coa",task="request"}`,
and written as a crash record that `ze show crashes` lists. Any count above zero
is a Ze defect to report with that record.
<!-- source: internal/component/l2tp/plugins/authradius/coa.go -- coaListener.serveRequests -->
<!-- source: internal/component/l2tp/plugins/authradius/panic_guard.go -- coaRequestTask -->

The response echoes the request's Proxy-State and State attributes unchanged,
and Ze never reads their contents.

RFC 5176 Section 3.4 makes the Message-Authenticator attribute optional, and Ze
follows the RFC by default: a CoA-Request or Disconnect-Request that carries none
is accepted, and one that carries a wrong value is discarded with no reply. The
request still has to come from a configured Dynamic Authorization Client and
still has to carry a correct Request Authenticator, both keyed on the shared
secret, so an absent attribute is not an unauthenticated request.

Set `coa-require-message-authenticator true` to refuse a request that carries none.
Requiring the attribute is the mitigation for the Blast-RADIUS class of attack on
the RADIUS/UDP MD5 authenticator, so enable it wherever the Dynamic Authorization
Client can send one. FreeRADIUS `radclient` and the `radiusd` CoA originator both
can. The default is permissive because a Dynamic Authorization Client that omits
the attribute is conformant, and refusing it outright made Ze unable to talk to
one at all.

Both authenticators are computed in the order RFC 5176 Section 3.4 fixes. The
Message-Authenticator is the HMAC-MD5 over the packet with the Request
Authenticator field and the Message-Authenticator value each replaced by sixteen
octets of zero, and the Request Authenticator is computed afterwards, over the
packet the finished Message-Authenticator is part of. A client that inverts the
two is refused.

<!-- source: internal/component/l2tp/plugins/authradius/yang/ze-l2tp-auth-radius-conf.yang -- coa-port -->
<!-- source: internal/component/l2tp/plugins/authradius/coa.go -- admitRequest, answerRequest, unsupportedAttr, unsupportedAttrValue, readCoAChange, applySubscriberCoA, oneSession -->
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- reconcileCoAListener, startCoAListenerLocked -->
<!-- source: internal/component/radius/packet.go -- VerifyCoARequestAuth, VerifyCoAMessageAuthenticator -->


Authentication timing is controlled via the `authentication` container under `l2tp`:

```ze
l2tp {
    authentication {
        timeout 30
        reauth-interval 0
    }
}
```

The `timeout` leaf (1-3600 seconds, default 30) bounds the PPP auth phase.
The `reauth-interval` leaf (0 or 5-86400 seconds, default 0) enables periodic
re-authentication when non-zero. Values 1-4 are rejected to prevent re-auth storms.

<!-- source: internal/component/l2tp/yang/ze-l2tp-conf.yang -- authentication container -->
<!-- source: internal/component/l2tp/plugins/authlocal/ -->
<!-- source: internal/component/l2tp/plugins/authradius/ -->

### RADIUS subscriber attributes

Ze reads these attributes from an Access-Accept, for L2TP and PPPoE subscribers.
The sections below describe most of them in detail. A numeric or address attribute
whose value is not four octets refuses the login, as above:

| Attribute | RFC | Ze Behavior |
|-----------|-----|-------------|
| Framed-IP-Address (8) | RFC 2865 S5.8 | Bypasses pool; assigns address directly to PPP session |
| Framed-IP-Netmask (9) | RFC 2865 S5.9 | Read and stored. Nothing uses the value yet |
| Framed-Pool (88) | RFC 2869 | Selects a named pool for IP allocation |
| Framed-MTU (12) | RFC 2865 S5.12 | Lowers the IP MTU of the subscriber's pppN, never above the limit LCP agreed; 64 to 67 is raised to 68. A value below 64 or above 65535 is ignored and logged |
| Session-Timeout (27) | RFC 2865 S5.27 | Enforces maximum session duration, counted from the session's first activation, on L2TP and PPPoE; the session ends on expiry |
| Idle-Timeout (28) | RFC 2865 S5.28 | Disconnects after inactivity period (Linux RX byte counters) |
| Filter-Id (11) | RFC 2865 S5.11 | Multi-valued: "cos:\<name\>" selects a dynamic 802.1p CoS profile for the access VLAN; other values set the initial shaping rate |
| Vendor-Specific (26) | RFC 2865 S5.26 | Extracts CoS profile names from Cisco-AVPair (`subscriber:sub-qos-policy-{in,out}`), Juniper ERX (Ingress/Egress-Policy-Name), Nokia (Alc-Subscriber-QoS-Override), and Huawei (HW-Subscriber-QoS-Profile) VSAs; extracts shaper rate from MikroTik (Mikrotik-Rate-Limit). Ze "cos:" Filter-Id takes priority over vendor VSAs. Unknown vendor IDs silently ignored. |
| Acct-Interim-Interval (85) | RFC 2869 S5.16 | Sets the per-session accounting update interval, clamped to [60,3600]s. RFC 2869 S2.1 gives a configured `acct-interval` precedence over it, so the attribute decides only for a deployment that leaves that leaf unset |

<!-- source: internal/component/l2tp/plugins/authradius/extract.go -- extractAuthMetadata -->
<!-- source: internal/component/l2tp/plugins/authradius/extract_vsa.go -- vendor VSA CoS/rate extraction -->
<!-- source: internal/component/l2tp/plugins/authradius/extract_mtu.go -- extractFramedMTU -->
<!-- source: internal/component/l2tp/session_timeout.go -- timeout enforcement -->
<!-- source: internal/component/traffic/filterid_rate.go -- ParseFilterIDRate -->

Interim-Update and Stop accounting records carry the subscriber's traffic, read
from the kernel's PPP interface:

| Attribute | RFC | Ze Behavior |
|-----------|-----|-------------|
| Acct-Input-Octets (42) | RFC 2866 S5.7 | Bytes received from subscriber (pppN rx_bytes mod 2^32) |
| Acct-Output-Octets (43) | RFC 2866 S5.8 | Bytes sent to subscriber (pppN tx_bytes mod 2^32) |
| Acct-Input-Packets (47) | RFC 2866 S5.9 | Packets received from subscriber |
| Acct-Output-Packets (48) | RFC 2866 S5.10 | Packets sent to subscriber |
| Acct-Input-Gigawords (52) | RFC 2869 S5.1 | Input octet counter wraps (present when >0) |
| Acct-Output-Gigawords (53) | RFC 2869 S5.2 | Output octet counter wraps (present when >0) |

<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- buildAcctPacket, splitGigawords -->

## IP address pool

The `l2tp-pool` plugin provides bitmap-backed IPv4 address pools.
Pools are registered via the handler registry and dispatched when
IPCP negotiation needs to assign an address.

The pool runs inside the daemon. A configured `l2tp pool` loads it automatically.
An explicit declaration uses `bus { endpoint l2tp-pool { internal l2tp-pool; } }`.
An external process cannot configure the daemon's address or prefix handlers,
so the plugin refuses that mode before configuration. `ze doctor` reports it
as `doctor-plugin-external-unsupported` and names the internal replacement.
<!-- source: internal/component/l2tp/plugins/pool/register.go -- init, runPlugin -->
<!-- source: internal/component/plugin/doctor/check_external.go -- checkExternalInProcess, externalInProcessRow -->

Configured under the `l2tp` config tree:

```ze
l2tp {
    pool {
        ipv4 {
            gateway 10.100.0.1;
            start 10.100.0.2;
            end 10.100.255.254;
            dns-primary 8.8.8.8;
            dns-secondary 8.8.4.4;
        }
    }
}
```

Address allocation prefers RADIUS metadata when present. `Framed-Pool`
selects a named pool for gateway and DNS values; an unknown named pool rejects
the IPCP request. The default IPv4 pool can be absent when every subscriber
selects a named pool. A request without a pool selection then has no default
and is refused. `Framed-IP-Address` chooses the peer address directly and
uses the selected pool's gateway and DNS. If the address lies inside any
configured range, Ze reserves it in that pool until the session ends, even
when another pool supplies the gateway and DNS. An address another live
subscriber holds is refused, including one whose range was removed by reload.
A unique address outside all ranges remains usable without consuming a pool
slot.
<!-- source: internal/component/l2tp/plugins/pool/register.go -- handle -->
<!-- source: internal/component/l2tp/plugins/pool/radius.go -- reserveRADIUSAddressLocked -->

The two special values of RFC 2865 Section 5.8 name no static address and stay
unset on `FramedIP` so accounting reports the real assigned address (RFC 2866
Section 4.1). `255.255.255.254` ("the NAS should select an address for the
user") leaves the choice to the pool. `255.255.255.255` ("the NAS Should allow
the user to select an address (e.g. Negotiated)") bypasses pool allocation,
supplies the selected pool's gateway and DNS, and lets IPCP accept a
peer-proposed unicast IPv4 address that is distinct from the local gateway,
outside every configured IPv4 pool, and not already held by another live
session (releasing it on IPCP down, LCP reset, or session teardown).
`Framed-IP-Netmask` is parsed into session metadata, but the current IPv4 IPCP
response has no netmask field to apply.

Ze does not read `Delegated-IPv6-Prefix` or `Framed-IPv6-Prefix` from an
Access-Accept, so no RADIUS-supplied IPv6 prefix reaches a subscriber today.
L2TP subscribers are IPv4-only.
<!-- source: internal/component/l2tp/plugins/authradius/extract.go -- extractAuthMetadata -->
<!-- source: internal/component/l2tp/plugins/pool/radius.go -- peerNegotiatedAnswer, admitPeerAddress, releasePeerAddress -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- evalIPCPRequest, isValidNegotiatedPeerIPv4 -->

The IPCP DNS offered follows the pool's `dns-source` list. With none written,
an Access-Accept's MS-Primary-DNS-Server and MS-Secondary-DNS-Server (RFC 2548,
vendor 311 types 28 and 29) come first, then the pool's `dns-primary` and
`dns-secondary`, then the resolvers Ze learned on its WAN. The default is
`dns-source { source [ radius configured received ]; mode first-usable; }`. Write
`dns-source { source [ configured ]; }` to offer only the pool's own servers, as
before this list existed. accel-ppp replaces each IPCP DNS option on its own,
so a RADIUS reply naming only the primary keeps its configured secondary;
under `first-usable` Ze offers the RADIUS primary alone, and under `merge` the
RADIUS primary followed by the pool's primary.

Session-down events release allocated addresses back to the pool.

An L2TP subscriber receives its delegated IPv6 prefix from the `ipv6-pd` pool
through DHCPv6-PD on its PPP link. A DHCPv6 Release that names the prefix
returns it to the pool at once, while the session stays up: the route to the
prefix leaves the session interface, and the next subscriber that asks can
receive the prefix. A later Solicit on the same session gets a prefix again.
The session's teardown does not release the prefix a second time. A Release
that names another prefix, or an IA the session does not hold, returns
nothing. When the pool has no prefix to give, Ze answers NoPrefixAvail, and
`ze show doctor` and the log report the subscriber and the reason under
`doctor-l2tp-prefix-not-delegated`, at most once a minute for each subscriber.
Run `ze show l2tp pool` to see the pools, then configure one with
`set l2tp pool ipv6-pd block <prefix>`, or widen the block of an exhausted
pool. PPPoE subscribers are not yet bound to the
prefix pool, and each Solicit from one is answered NoPrefixAvail.
<!-- source: internal/component/l2tp/handler_registry.go -- BindPrefixDelegation -->
<!-- source: internal/component/l2tp/ppp/ipv6_service.go -- handleRelease, releaseLease -->

A session holds one prefix. A Solicit only offers it; the Request that follows
binds it to the router's DHCPv6 identity (its DUID) and to one IA, and puts
the route to it on the session. A DHCPv6 Renew or Rebind of that IA from that
router gets the prefix back with fresh lifetimes, and the prefix stays on the
session. Ze binds a prefix only in answer to a Request, so a Renew of any
other IA, a Renew from another DUID, or a Renew sent before the Request is
answered NoBinding, and the subscriber's router answers that with a Request.
A Renew or Rebind that also names a prefix the session does not hold gets that
prefix back with lifetimes of zero, which tells the router to stop using it.
Each IA a message names gets its own answer: an IA that cannot have the
session's prefix is answered NoPrefixAvail inside that IA.
<!-- source: internal/component/l2tp/ppp/ipv6_service.go -- handleRequest, offerIAPD, handleRenew, handleRebind -->

L2TP and PPPoE subscribers keep separate pool ownership even when their
numeric session identifiers are equal. Their authorization profiles, cleanup
and displayed usernames follow the same subscriber identity.
<!-- source: internal/component/l2tp/plugins/pool/register.go -- handle, onSessionDown, lookupSessionUsername -->
<!-- source: internal/component/l2tp/session_metadata.go -- StoreSessionMetadata, ClearSessionMetadata -->

A committed pool edit replaces the running pools without disconnecting
subscribers. Each live address and delegated prefix stays reserved wherever
the new ranges contain it. An assignment outside every new range remains with
its subscriber until that session ends. Ze logs the number of these
assignments. A later rollback restores the previous ranges and carries the
assignments held at rollback time, including sessions admitted after apply.
Existing subscribers keep the gateway and DNS that they negotiated. New
sessions use the new values. An edit outside `l2tp pool` rebuilds no pool.
<!-- source: internal/component/l2tp/plugins/pool/reload.go -- configTransaction, installPoolConfiguration -->

`show l2tp pool` keeps the default pool's fields at the top level. Its
`named-pools` and `named-ipv6-pools` maps report each named pool's current range
or block, capacity, allocated slots and available slots. They also appear when
only named pools are configured. After reload, a carried assignment counts in
each replacement pool whose slots it reserves.
<!-- source: internal/component/l2tp/plugins/pool/register.go -- showPool, showPoolSnapshot, poolShowResult -->

When an IPv6 delegation length changes, Ze reserves every new slot that
overlaps a live delegated prefix. A larger new slot can cover several live
delegations. That slot returns only after the last overlapping session ends.
<!-- source: internal/component/l2tp/plugins/pool/pool_v6.go -- carry, releaseOverlap -->

Each IPv4 range can hold 1 through 1,048,576 addresses. The range must exclude
`0.0.0.0` and `255.255.255.255`. Both `dns-primary` and `dns-secondary` must
be IPv4 when set; either can be absent. Ze checks these limits before building
an allocation bitmap, at startup and during reload verification.
<!-- source: internal/component/l2tp/plugins/pool/config_validation.go -- ipv4PoolSizeMax, validateIPv4Description -->

The default and named IPv4 ranges must be disjoint. The default and named
IPv6 blocks must also be disjoint, even when their delegation lengths differ.
A refusal names both pools and their overlap, so the operator can correct the
conflicting range or remove the extra pool. A refused reload keeps the running
pools and subscriber assignments.
<!-- source: internal/component/l2tp/plugins/pool/config_validation.go -- validatePoolConfiguration, validatePoolIPv4Ranges, validatePoolIPv6Blocks -->

<!-- source: internal/component/l2tp/plugins/pool/ -->
<!-- source: internal/component/l2tp/plugins/authradius/extract_dns.go -- extractMSDNSServers -->

## Traffic shaping

The `l2tp-shaper` plugin applies TC (traffic control) rules on `pppN`
interfaces. Session establishment uses the configured default rate.
RADIUS CoA can update the rate dynamically after the session is up.

`l2tp-shaper` runs inside the daemon only, because it programs the interfaces
through the traffic backend the daemon loaded. A commit refuses
`process separate;` for it, `ze doctor` reports an `external` block that runs it,
and `ze plugin l2tp-shaper` says why it stops. Each gives the endpoint to write:
`bus { endpoint l2tp-shaper { internal l2tp-shaper; } }`.
<!-- source: internal/component/l2tp/plugins/shaper/register.go -- init -->

A subscriber session is shaped in both directions under a named `policy shaper`
entry (`mode tbf`, `htb`, or `policer`):

| Mode / Direction | On the `pppN` interface | Mechanism | Policy leaf |
|-----------|------------------------|-----------|-------------|
| Download (`mode tbf` or `htb`) | egress | queueing discipline (`tbf` or `htb`) | `download-rate` |
| Download (`mode policer`) | egress hook | `clsact` matchall + police | `download-rate` |
| Upload (all modes) | ingress hook | a token-bucket policer that drops traffic above the rate | `upload-rate` |

The upload direction (and `mode policer` download) uses a policer because the ingress hook holds no queue. A
queueing discipline shapes by delaying a packet, and there is nothing to delay
into on that hook, so the enforcement available is to drop what exceeds the
rate. On kernel, policers attach at traffic-control priority 200 on the shared `clsact` qdisc, so
interface mirroring (priority 1) and flow-export sampling (priority 100) keep
working on the same interface.

For TBF, the download rate is a classless root rate; the shaper creates no
traffic class. HTB uses one default class with both rate and ceil set to the
download rate. Both paths convert configured bits per second to Linux's byte
rate. A `10mbit` download therefore programs 1,250,000 bytes/s, not
10,000,000 bytes/s. The TBF burst is encoded in scheduler ticks, not bytes.
Invalid or unrepresentable rates are refused before replacing the root, so a
bad rate cannot install a download qdisc and then abort before upload policing.
See [TBF root rates and bounds](../traffic-control/index.md#kernel-backend-tbf-root-rate).

A kernel PPPoE subscriber gets the same policy lookup (`pppoe shaper <name>`
with optional per-interface `pppoe interface <if> { shaper <name> | none; }`).
Both kernel transports terminate on a `pppN`, so one implementation serves them
both; VPP PPPoE enforces `mode policer` per-session policers directly in VPP.

When the traffic backend refuses to shape a session, the session stays up.
At session-up it runs unshaped. At a rate change the shaper puts the previous rate
back, and the session runs unshaped only when the backend refuses that rate too.
The shaper logs the refusal and raises the warning
`doctor-l2tp-shaper-not-applied` for the subscriber, with the interface and the
backend's cause, and `ze show l2tp shaper` as the fix: that command lists each
shaped session with the rate in force, and a session with no limit is not in it.
When the interface has a queueing discipline that Ze could not put back, the fix is
the `tc qdisc` command that makes the interface usable.
The warning is cleared when a rate for the session is applied or when the session
ends.

Closing a traffic backend removes the limits of every session. That happens when
the `traffic` plugin restarts and when a commit changes `traffic control backend`.
When traffic control has loaded a backend, the shaper applies the rate of each live
session again, also of one that came up while no backend was loaded. A session whose
rate the backend refuses then gets the same warning. Every session gets it when the
`traffic` plugin stops, or when its start fails. A stop of Ze raises none. A session
with the warning is
shaped when traffic control next loads a backend that accepts the rate, when RADIUS
sets a rate, or when the subscriber reconnects.
<!-- source: internal/component/traffic/backend.go -- RegisterBackendObserver -->
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- applyOwnedRates, showSessions -->

When the backend refuses to put back the interface's original queueing after a session ends,
the shaper raises `doctor-l2tp-shaper-not-restored` for the interface. The fix is the
command that removes the shaping when the backend names one, and `ze show warnings`
otherwise. The next session on that `pppN` is limited to the
departed subscriber's rate until the shaper programs the interface again, and
that program clears the warning. It is also cleared when traffic control loads a
backend, because the restore is tried again then. When that fails too, traffic
control reports the interface as `doctor-traffic-left-behind`. `ze show doctor`
reports both shaper warnings through the `l2tp-shaper-apply` check.
<!-- source: internal/component/l2tp/plugins/shaper/doctor.go -- reportNotApplied, reportNotRestoredTarget, checkShaperHealth -->
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- onSessionUp, onSessionRateChange, onSessionDown, applyOwnedRates, programQoS -->

Configured under `policy shaper` and referenced by the transport:

```ze
policy {
    shaper broadband-10m {
        mode tbf;                  # tbf (default), htb, or policer
        download-rate 10mbit;      # mandatory router -> subscriber
        upload-rate 2mbit;         # optional subscriber -> router (defaults to download-rate)
    }
}
l2tp {
    shaper broadband-10m;
}
```

A commit that changes a policy or reference applies to the sessions that start
after it. A session that is up keeps its rate and its `mode`, and a RADIUS CoA
can change the rate (or select another `shaper:<name>` policy). After a commit
that removes `l2tp shaper`, a new session gets no limit. A session that comes up
while a commit runs gets the settings from before it, also when the commit is
refused.
<!-- source: internal/component/l2tp/plugins/shaper/register.go -- runPlugin, useConfig -->
<!-- test: internal/component/l2tp/plugins/shaper/config_apply_test.go TestShaperCommitChangesTheRateOfNewSessions, TestShaperCommitThatDeletesTheBlockLimitsNoNewSession, TestShaperRefusedCommitReachesNoSession -->

RADIUS can select a named `policy shaper` via `Filter-Id = "shaper:<name>"`
(coexisting with `"cos:<profile>"` in multi-valued `Filter-Id`), or override
rates directly via `Filter-Id` (`10mbit`, `20mbit/5mbit`, `rate:10mbit`,
`rate:20mbit/5mbit`), `Mikrotik-Rate-Limit` (`10M/5M`), or `WISPr-Bandwidth-Max-Up`
(Vendor 14122, Type 7) and `WISPr-Bandwidth-Max-Down` (Vendor 14122, Type 8)
4-byte integer bps attributes in both Access-Accept and CoA. One-sided WISPr
attributes keep the omitted direction from the configured `policy shaper` (or
unlimited when none is configured). Unknown policy names, incompatible modes,
or conflicting shaper/rate attributes in the same packet are refused (`CoA-NAK`
407; Access-Accept refused before forwarding opens). Otherwise Ze keeps the
configured policy rate. `Session-Timeout`
and `Idle-Timeout` start per-session teardown timers. The `Idle-Timeout` timer
reads the receive byte counter of the session's `pppN` every second (every half
second for an `Idle-Timeout` of 1), and ends the session once it has received
nothing for `Idle-Timeout` seconds: never later, and at most one read interval
earlier. A subscriber that keeps receiving traffic stays up. When Ze cannot read
that counter, the session stays up, because Ze cannot tell that it is idle. The
problem is logged and raised once under `doctor-l2tp-idle-counter-unread`
(`ze show warnings`), naming the session, the interface and the read error. It
is cleared at the next good read or when the session ends.
<!-- source: internal/component/l2tp/session_timeout.go -- runIdleTimeout, watchIdleTimeout, idleReadInterval, idleCounter -->
`Framed-MTU` (RFC 2865 Section 5.12) lowers the IP MTU of the subscriber's
`pppN`, as described under PPP negotiation above. A value from 64 to 67 is
raised to 68, the IPv4 minimum. A value outside 64 to 65535 is ignored. Both are
logged and raised under `doctor-radius-framed-mtu` (`ze show errors`), naming
the subscriber. A value of a wrong length refuses the login, as described under
[l2tp-auth-radius](#l2tp-auth-radius).
`Acct-Interim-Interval` sets the accounting update cadence, clamped to 60..3600
seconds. It applies to a session whose deployment left `acct-interval` unset.
RFC 2869 Section 2.1 gives a configured `acct-interval` precedence over it.
RADIUS CoA rate updates do not tear down the session.

<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- applyTC, both directions -->
<!-- source: internal/plugins/traffic/netlink/policer_linux.go -- the tc ingress policer -->
<!-- source: internal/component/traffic/filterid_rate.go -- ParseFilterIDRate -->
<!-- source: internal/component/l2tp/plugins/authradius/extract_mtu.go -- extractFramedMTU -->

## CQM (Call Quality Metrics)

Ze provides Firebrick-style CQM monitoring for L2TP sessions. The
Observer records per-session events and per-login sample rings:

**Per-session event ring** -- circular buffer of state transitions
(tunnel-up, session-up, session-down, echo-rtt, disconnect-requested).
Disconnect events include the actor, reason text, and optional cause
code. Used for the event timeline in the web UI. Each admitted record carries
the complete original `subscriber-id`; equal session numbers on different
tunnels or listeners have independent histories. Summaries also expose the
original `tunnel-id`.

**Per-login CQM sample ring** -- 100-second aggregated buckets with:
- Echo RTT statistics (min, avg, max)
- Echo count and loss ratio
- Session state (established, negotiating, down)
- Retention: 24h by default (864 buckets)

Ze takes the memory of both rings in blocks of about 1 MiB, when sessions and logins
need it. It keeps the blocks for reuse, so the memory follows the highest number of
sessions, and an idle router takes none.
<!-- source: internal/core/blockpool/blockpool.go -- Pool -->
<!-- source: internal/component/l2tp/observer.go -- Observer -->

CQM data feeds:
- LCP echo probes measure RTT; lost echoes contribute to loss ratio
- Each 100s bucket is closed and appended to the sample ring
- The web UI streams new buckets via SSE for live chart updates

Echo interval for CQM: `ze.l2tp.cqm.echo-interval` (env var, default
`1s`). It applies only when CQM is enabled, where it overrides the PPP
LCP echo interval used for sampling. An invalid or
non-positive value logs a warning and falls back to `1s`.
The echo state reports the exact accepted interval, including values that do
not divide a 100-second bucket or are longer than one bucket.
The loss ratio of `show l2tp echo` and `show l2tp health` is the share of the
echoes that got no answer, among those sent in the current bucket at least one
interval ago. Ze sends the first echo one interval after the session is up, with
every enabled address family negotiated. A measured loss of zero is shown. The
loss ratio is absent, because the loss is not known:

- during about the first two intervals of a session, and of each bucket
- always, when the interval is longer than one bucket
- when the subscriber's equipment Code-Rejects Echo-Request, because Ze then
  sends it no more echoes
- when two sessions share one login and the newer one ends, from the next bucket
  on, for as long as the older one stays up

A login that goes silent keeps the loss of its current bucket after that bucket
ends, until an echo is answered again or the login reconnects. With a long
interval this matters: at `30s`, a login that goes silent near the end of a
bucket can show no loss for about two minutes, until Ze ends the session for its
unanswered echoes.

When a login reconnects after its bucket ended, the loss covers only the echoes
sent since. It is `1` once the first one stays unanswered, and it stays `1`
through later redials until an echo is answered. Until then `echo-count` and
`avg-rtt-ms` still describe the old bucket.

<!-- source: internal/component/l2tp/observer.go -->
<!-- source: internal/component/l2tp/subsystem.go -- cqmEchoInterval -->
<!-- source: internal/component/l2tp/cqm.go -->

Quality state belongs to the login's selected original connection. A newer IP
assignment selects that connection; ending an older one cannot mark the newer
one down. Repeated Down does not renew an ended login's retention. Reconnection
continues the login's sample history, while eviction forgets that bounded slot's
old phase contributor.

Each native Start has its own observation scope. Retired original roots keep
their matching history until cleanup finishes; they do not accept a new
connection's events. Stop rejects even a callback copied before unsubscribe.
The existing pending-cleanup refusal remains in force before replacement Start.

<!-- source: internal/component/l2tp/observer_events.go -- observeEvent -->
<!-- source: internal/component/l2tp/subsystem.go -- Start, Stop -->
<!-- source: internal/component/l2tp/session_retirement.go -- retireObserverLocked -->

## Prometheus metrics

L2TP exposes metrics under the `ze_l2tp_*` and `ze_radius_*` namespaces.

### Aggregate gauges

| Metric | Type | Description |
|--------|------|-------------|
| `ze_l2tp_sessions_active` | gauge | Sessions in established state |
| `ze_l2tp_sessions_starting` | gauge | Sessions in negotiation |
| `ze_l2tp_sessions_finishing` | gauge | Sessions being torn down |
| `ze_l2tp_tunnels_active` | gauge | Active tunnels |

### Session totals

These metrics add up all sessions, so their number does not grow with your
subscribers, and none of them names a session or a subscriber. For the state,
uptime, interface, login and address of one session, use `show l2tp session`.

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_l2tp_session_state` | gauge | `state` | Sessions in each state: `idle`, `wait-tunnel`, `wait-reply`, `wait-connect`, `wait-cs-answer` or `established` |
| `ze_l2tp_session_rx_bytes_total` | counter | none | Bytes received on the pppN interfaces of all sessions |
| `ze_l2tp_session_tx_bytes_total` | counter | none | Bytes sent on the pppN interfaces of all sessions |
| `ze_l2tp_session_rx_packets_total` | counter | none | Packets received on the pppN interfaces of all sessions |
| `ze_l2tp_session_tx_packets_total` | counter | none | Packets sent on the pppN interfaces of all sessions |

Ze reads the interfaces every 30 seconds. The traffic of a session that ended
stays in the totals, except for what it carried after the last reading.
<!-- source: internal/component/l2tp/metrics.go -- bindL2TPMetrics, l2tpStatsPoller.poll -->
<!-- test: internal/component/l2tp/metrics_sessions_test.go TestSessionMetricsNameNoCustomerAndStayBounded, TestSessionTrafficAddsUpAcrossSessions, TestSessionStateCountsSessions -->

### Echo quality

These metrics add up all logins too, and need CQM to be enabled. They show
whether lines go bad, not which ones. For the quality of each line, use
`show l2tp health` and `show l2tp echo`.

| Metric | Type | Labels | Description |
|--------|------|--------|-------------|
| `ze_l2tp_lcp_echo_rtt_seconds` | histogram | none | Average round-trip time of each finished 100-second bucket with an answered echo |
| `ze_l2tp_lcp_echo_loss_ratio` | histogram | none | Echo loss of each finished 100-second bucket, from 0 (no loss) to 1 (no answer). The bounds are 0, 0.01, 0.05, 0.1, 0.25, 0.5 and 1 |
| `ze_l2tp_bucket_state` | gauge | `state` | Logins by the state of their last finished bucket: `established`, `negotiating` or `down` |

This query gives the share of buckets that lost more than 5% of their echoes in
the last hour:

```promql
1 - sum(increase(ze_l2tp_lcp_echo_loss_ratio_bucket{le="0.05"}[1h]))
  / sum(increase(ze_l2tp_lcp_echo_loss_ratio_count[1h]))
```

Only an answered echo finishes a bucket. A line that goes silent therefore adds
nothing until it answers again, and a login that went away stays in its last state
until newer logins take its place. When a login comes back, the time it had no
session is not counted as loss.
<!-- source: internal/component/l2tp/observer_metrics.go -- observeCQMBucket, addBucketState -->
<!-- source: internal/component/l2tp/observer_loss.go -- echoesDueAtClose -->
<!-- test: internal/component/l2tp/metrics_quality_test.go TestQualityMetricsNameNoLoginAndStayBounded, TestLossHistogramLeavesOutTheTimeWithoutASession, TestBucketStateCountsTrackedLogins -->

### Relay counter (labels: kind, outcome)

| Metric | Type | Description |
|--------|------|-------------|
| `ze_l2tp_relay_total` | counter | PPPoE relay decisions on a LAC. `kind` is `service` (a `relay` binding, decided at discovery) or `realm` (a `relay-realm` binding, decided at authentication). `outcome` is `no-match` (terminated locally), `refused` (a binding matched but the call could not start), `placed` (the incoming call was placed), and for `realm` also `bridged` or `bridge-failed` |

<!-- source: internal/component/l2tp/relay_metrics.go -- bindRelayMetrics, relayOutcome.label -->

### Session establishment counter (labels: proxy_lcp)

| Metric | Type | Description |
|--------|------|-------------|
| `ze_l2tp_session_lcp_opened_total` | counter | Sessions whose LCP reached Opened for the first time, counted once per session (a later LCP reopen does not count again). `proxy_lcp` is the same value `show l2tp session \| limit id <id>` reports as `proxy-lcp`: `none` (the LAC sent no proxy LCP), `accepted` (LCP opened on the LAC's proxy LCP) or `renegotiated` (Ze negotiated LCP with the subscriber itself, because `proxy-lcp renegotiate` is set or the proxy LCP was malformed or outside the `mru` and authentication policy) |

<!-- source: internal/component/l2tp/metrics.go -- bindL2TPMetrics, countSessionLCPOpened -->
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleLCPUp -->
<!-- source: internal/component/l2tp/ppp/events.go -- ProxyLCPOutcome.String -->

### PPP negotiation counters (labels: reason)

| Metric | Type | Description |
|--------|------|-------------|
| `ze_ppp_ipv6cp_identifier_refusals_total` | counter | IPv6CP negotiations refused for want of a usable interface identifier |
| `ze_ppp_auth_failures_total` | counter | Authentication policy refusals before LCP Opened, with `reason="auth-method-refused"` |

The IPv6CP counter's label set is closed and holds three values. A session or tunnel ID is
deliberately not a label: a subscriber daemon carries thousands of sessions.

| Reason | Meaning |
|--------|---------|
| `service-unnegotiated` | IPv6CP reached Opened with no negotiated peer identifier, so no IPv6 service was started for that session |
| `event-unnegotiated` | The same session's address was withheld from the session-up event, for the same reason |
| `suggestion-draw-failed` | Ze could not draw a valid identifier to suggest, and answered with a Configure-Reject rather than a Configure-Nak carrying a value it would refuse on receive |

This counter is shared with PPPoE subscribers, which run the same PPP driver.

The authentication counter also covers L2TP and PPPoE. It increments once when
a required-auth session exhausts its permitted methods or the peer rejects
Auth-Protocol. The warning and final session-down reason name the peer's
suggestion, the permitted methods, and the operator configuration to change.
No Accounting-Stop exists before authentication; use this counter and the log
to diagnose those refusals.
<!-- source: internal/component/l2tp/ppp/metrics.go -- initPPPMetrics, countAuthMethodRefusal -->

### Reader-loop error counters

A receiver goroutine that cannot classify a socket read error retries it
with a growing delay, capped at 250ms, instead of spinning. Each swallowed
error is counted, so a failing socket is visible on these counters without
a profiler.

| Metric | Type | Description |
|--------|------|-------------|
| `ze_l2tp_listener_read_errors_total` | counter | UDP read errors the L2TP listener's receiver goroutine swallowed and retried |
| `ze_ppp_reader_errors_total` | counter | Socket read errors a PPP reader goroutine swallowed and retried, labelled `loop` |

`ze_ppp_reader_errors_total` carries one series per reader: `loop="ra"` for
the IPv6 Router Advertisement listener, `loop="dhcpv6"` for the DHCPv6-PD
listener. Both run once per PPP session with a negotiated IPv6 interface
identifier, for L2TP and PPPoE subscribers alike.

The PPPoE discovery reader's own counter is listed in `pppoe.md`, because
it is PPPoE-specific.

### RADIUS metrics (labels: server)

| Metric | Type | Description |
|--------|------|-------------|
| `ze_radius_up` | gauge | Server reachability (1=up, 0=down) |
| `ze_radius_auth_sent_total` | counter | Access-Request packets sent |
| `ze_radius_acct_sent_total` | counter | Accounting-Request packets sent |
| `ze_radius_interim_sent_total` | counter | Interim-Update packets sent |

Kernel interface stats are polled at `ze.l2tp.metrics.poll-interval`
(default: 30s).

<!-- source: internal/component/l2tp/metrics.go -->
<!-- source: internal/component/l2tp/plugins/authradius/metrics.go -->
<!-- source: internal/component/l2tp/ppp/metrics.go -- initPPPMetrics, countIdentifierRefusal -->

## Web UI

The web interface at `/l2tp` provides session management and CQM
graphing. All endpoints require authentication (session cookie or
Basic Auth).

| URL | Method | Purpose |
|-----|--------|---------|
| `/l2tp` | GET | Session list with sortable columns |
| `/l2tp/<sid>` | GET | Session detail: state, PPP options, CQM chart, event timeline, disconnect |
| `/l2tp/<login>/samples` | GET | CQM buckets as columnar JSON (uPlot data shape) |
| `/l2tp/<login>/samples.csv` | GET | CQM buckets as CSV download |
| `/l2tp/<login>/samples/stream` | GET | SSE stream pushing new CQM buckets every 100s |
| `/l2tp/<sid>/disconnect` | POST | Disconnect session (requires `reason` form field; optional `cause`) |

### CQM chart

The detail page renders a client-side CQM graph using uPlot. The
chart loads 24h of historical data via JSON, then appends new
100-second buckets in real time via SSE.

Both session lists show listener, tunnel and session coordinates. Each detail
link also retains the displayed original's immutable reference. The detail
handler parses the link's `tunnel-id`, bound `listener` endpoint and optional
`expected-id` once, then captures one original for snapshot and history.
Malformed or duplicate filters refuse before reading any session. An ended
original refuses instead of opening a replacement with the same numeric IDs.
<!-- source: internal/component/web/handler_l2tp_selector.go -- l2tpDetailSelector, l2tpSessionDetailURL -->

Chart colours are CSS custom properties (configurable via theme):
- `--color-l2tp-established` (default: green #22c55e)
- `--color-l2tp-negotiating` (default: amber #f59e0b)
- `--color-l2tp-down` (default: purple #a855f7)

### Disconnect

The disconnect button triggers a confirm dialog requiring a free-text
reason (1-256 characters) and an optional Disconnect-Cause code. The
workbench Disconnect link opens that original detail form, preserving the
required reason and immutable guard. The form's
POST dispatches through the CLI as `clear l2tp session id <sid>
expected-id <birth> actor <user> reason <text> [cause <code>]`, so authz is
enforced at the CLI layer. The Birth belongs to the displayed original row;
a stale page cannot clear a replacement that reused its numeric SID. A form
without that reference is disabled and asks for a refresh. The command reports
success only after the captured original's local physical cleanup is confirmed.
Read-only profiles are denied by the existing `clear` prefix rule.

The disconnect reason and actor are recorded in the original session's bounded
monitoring ring when CQM is enabled and space remains. Command audit is
separate; this optional timeline is not a durable action receipt. Detail reads
capture one original session for both its snapshot and history. An ambiguous
numeric ID is refused rather than combining different subscribers' data.

<!-- source: internal/component/web/handler_l2tp.go -->
<!-- source: internal/component/web/assets/l2tp-chart.js -->

## Kernel integration

Ze uses the Linux kernel's L2TP and PPP subsystems for the data plane.
Control plane (L2TP control messages, PPP negotiation) runs entirely
in userspace.

**Startup:** the subsystem probes for `l2tp_ppp` and `pppol2tp` kernel
modules via modprobe. If modules are not available, Start fails with a
clear error. Set `ze.l2tp.skip-kernel-probe=true` for testing without
kernel support.

**Per-session kernel setup:**
1. Create L2TP tunnel via Generic Netlink (`L2TP_CMD_TUNNEL_CREATE`)
2. Create L2TP session via Generic Netlink (`L2TP_CMD_SESSION_CREATE`)
3. Create PPPoL2TP socket (binds session to L2TP kernel state)
4. Open `/dev/ppp`, attach channel (`PPPIOCGCHAN`, `PPPIOCATTCHAN`)
5. Create PPP unit (`PPPIOCNEWUNIT`, `PPPIOCCONNECT`)
6. Kernel creates `pppN` interface
7. PPP negotiation runs over the `/dev/ppp` channel fd

**Teardown:** reverse order. PPPoL2TP socket close triggers kernel
session removal. Tunnel is removed after all sessions are gone.

When LCP restarts on the same transport, the PPP unit remains present.
Ze removes its IPCP address using the installed local/peer pair before replacement negotiation.
Linux creates the peer's connected route when the address is added and removes that route
when the address is deleted. PPP does not issue a separate route deletion for this
kernel-owned route. The next IPCP negotiation can reuse the address on the retained unit.
<!-- source: internal/component/l2tp/ppp/ncp.go -- onNCPOpened, teardownNCPResources -->
<!-- source: internal/plugins/iface/netlink/addr_primary_linux.go -- netlinkAddrRemover.List -->

<!-- source: internal/component/l2tp/kernel_linux.go -->

### RADIUS framed routes

Each IPv4 Framed-Route in the subscriber's Access-Accept is installed as a
route through the session's PPP interface once that interface is up, after
IPCP installs the peer address and before the session is reported up.
Linux refuses a route through an interface that is not up, so the routes
wait for it. A gateway of `0.0.0.0` is
replaced by the address IPCP assigned to the subscriber (RFC 2865 Section
5.22), and a gateway equal to that address is kept. The route takes the
attribute's first metric as its priority, carries the interface routing
protocol (`253`) and goes into the main table, beside the peer route. For
example, the Access-Accept attribute `Framed-Route = "198.51.100.0/24 0.0.0.0 1"`
for a subscriber assigned `192.0.2.41` on `ppp0` installs:

```
198.51.100.0/24 via 192.0.2.41 dev ppp0 proto 253 metric 1
```

Any other gateway, such as a router behind the subscriber, is installed as a
device route through the session interface, with no gateway. A PPP interface
is point-to-point and the subscriber is its only neighbour, so a packet sent
through `ppp0` reaches the subscriber exactly as one sent via its address
does. `Framed-Route = "203.0.113.128/25 203.0.113.77 1"` installs:

```
203.0.113.128/25 dev ppp0 proto 253 metric 1
```

Each Framed-IPv6-Route is installed the same way through the session
interface when the IPv6 service starts, after the link-local addresses and
before IPv6 forwarding. A gateway of `::` is replaced by the subscriber's
link-local address (RFC 3162 Section 2.5), and any gateway other than that
address is installed as a device route through `ppp0`. The Access-Accept
attribute `Framed-IPv6-Route = "2001:db8:12::/48 :: 5"` for a subscriber
whose interface identifier is `0200:0000:0000:0002` installs:

```
2001:db8:12::/48 via fe80::200:0:0:2 dev ppp0 proto 253 metric 5
```

Ze accepts at most 64 framed routes, IPv4 and IPv6 counted together, from
one Access-Accept. A profile with more takes the session down before the
subscriber's address is published and before any route is installed, and
`ze doctor` reports it under `doctor-l2tp-framed-route-limit`
([Redistribute](#redistribute)). A route the data plane refuses takes the session down
too, with the reason `RADIUS Framed-Route installation:` or `RADIUS
Framed-IPv6-Route installation:`. A subscriber is never served only some of
the routes Ze accepted. A Framed-Route text Ze cannot parse is skipped and
logged at WARN with its attribute and the reason, and the rest of the
Access-Accept applies (RFC 2865 Section 5.22: the text "MUST NOT affect
operation of the protocol"). `ze doctor` reports the skip under
`doctor-radius-framed-route-skipped`, naming the subscriber's user name, the
attribute and the reason, at most once a minute per subscriber. Correct the
subscriber's RADIUS profile, then let the subscriber reconnect.
<!-- source: internal/component/l2tp/plugins/authradius/extract.go -- appendFramedRoutes, reportFramedRouteSkipped -->

The routes are withdrawn before the peer address when the network lifetime
ends, whether by an LCP reset, an IPCP renegotiation or session-down. A
route whose withdrawal fails is retried with the session's other cleanup.
A route the kernel refused to install, and then reports as absent
(`no such process`) when Ze withdraws it, counts as removed: it does not
leave the session's cleanup unconfirmed.
No framed route outlives its interface. Linux deletes every route through
an interface when the interface goes, and a PPP interface goes when its
last descriptor closes, which includes a daemon that stops or crashes. The
IPv6 routes are withdrawn the same way, before the link-local addresses,
when the IPv6 service stops.
<!-- source: internal/component/l2tp/ppp/framed_route.go -- newFramedRouteReceipt, installNCPFramedRoutesIPv4Locked, withdrawNCPFramedRoutesIPv4, checkFramedRoutesLimit, installFramedRoutes, removeFramedRoutes -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- onNCPOpened, reconcileNCPFamily, withdrawNCPFamilyLocked -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- activateNetwork, afterLCPOpenIPv6Service -->
<!-- source: internal/component/l2tp/ppp/kernel/session.go -- RemoveRoute, routeConfirmedAbsent -->
<!-- source: internal/plugins/iface/netlink/native_ppp_request_linux.go -- nativePPPRouteRequest -->
<!-- source: internal/component/l2tp/plugins/authradius/extract.go -- extractFramedRoutes, parseFramedRoute -->

## Redistribute

Ze registers `l2tp` as a redistribution source at subsystem Start.
When IPCP assigns the peer an IPv4 address, the subscriber route observer
emits a `(l2tp, route-change)` batch with its `/32` and the IPv4 framed
routes (Framed-Route) from the subscriber's authorization. When IPv6CP opens,
the observer emits the IPv6 framed routes (Framed-IPv6-Route), with or without
an IPv4 address; IPv6CP negotiates only an interface identifier, so there is no
IPv6 host route. When one family's NCP closes while the session stays up (a
Terminate-Request from the subscriber), the observer withdraws that family's
routes only: the `/32` and the IPv4 framed routes for IPCP, the IPv6 framed
routes for IPv6CP. The other family's routes stay, and the closed family's
routes return when its NCP opens again. Both families together are still
limited to 64 framed routes. An LCP network reset or session-down emits the
withdrawals of whatever each family still holds.
Use [`import pppoe`](../pppoe/index.md#redistribute-subscriber-routes) to select
PPPoE subscriber routes separately.

The live record belongs to the original session's complete Birth. Equal tunnel
and session numbers, including on different listeners, keep separate address
and framed routes. Removing one Birth leaves the other's routes available
for replay. A Down for an unknown Birth removes nothing. Framed routes arrive
from the original actor's captured authorization profile.
<!-- source: internal/component/l2tp/route_observer.go -- records, assign, withdraw, reemitAll -->
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleSessionIPAssigned -->

A subscriber whose RADIUS profile holds more than 64 framed routes gets no
service: PPP refuses the profile when IPCP or IPv6CP opens, and Ze ends the
session with a CDN before the session is up. None of its routes is redistributed, and the routes of
other subscribers stay available for replay.
<!-- source: internal/component/l2tp/ppp/ncp.go -- onNCPOpened -->
<!-- source: internal/component/l2tp/route_observer.go -- assign -->
<!-- source: internal/component/l2tp/events/events.go -- FramedRoutesMax -->

The refusal logs `doctor-l2tp-framed-route-limit` and retains an error event
with the original Birth, numeric tunnel and session IDs, observed minimum
route count, cause and next command. The runtime doctor reports that history.
Correct the affected subscriber's RADIUS profile to fit the limit. Before
reconnecting that subscriber, inspect its current session and listener.
The next command, `ze show l2tp session`, lists current numeric coordinates.
It does not edit the RADIUS profile. Later updates do not erase the event.
<!-- source: internal/component/l2tp/route_source.go -- ReportFramedRouteRefusal -->
<!-- source: internal/component/l2tp/teardown.go -- notifySessionDowns -->
<!-- source: internal/component/doctor/checks_recent_events.go -- checkRecentEvents -->

Each record also retains a separate native redistribution contribution token.
Add, replay and remove carry that same nonzero token, so equal prefixes from
different original sessions remain independent. Tokens are allocated once per
route lifetime and never recycled within the process. Exhaustion refuses a
new contribution and raises an internal-defect doctor warning with a restart
command; it does not reuse another session's token.
<!-- source: internal/component/l2tp/route_source.go -- routeSourceSequence, next, reportSourceRefusal -->
<!-- source: internal/component/l2tp/route_observer.go -- routeRecord, assign, reemitAll -->

On a router running L2TP and BGP, add this policy and import rule to
advertise subscriber prefixes. Ze subscribes to L2TP route events at
startup and passes matching prefixes to BGP.

```ze-routing-redist-bgp
policy {
    statement redistribute-bgp-l2tp {
        rule allow-ip {
            when {
                family [ ipv4/unicast ipv6/unicast ];
            }
            action accept;
        }
        default deny;
    }
}
redistribute {
    destination bgp {
        import l2tp {
            filters [ redistribute-bgp-l2tp ];
            final deny;
        }
    }
}
```

Each peer's UPDATE carries `origin=incomplete`, an empty AS-path, and
`NEXT_HOP` resolved to the peer's local session address.

<!-- source: internal/component/l2tp/route_observer.go -->

## Reload semantics

SIGHUP triggers `Subsystem.Reload`. The implementation diff-applies
each knob according to this policy:

| Field | Reload behaviour |
|-------|------------------|
| `shared-secret` | Hot-apply; takes effect on new SCCRQs. Live tunnels keep the previously-negotiated state. |
| `hello-interval` | Hot-apply; new tunnels use the new interval. Live tunnels keep theirs. |
| `hello-retries` | Hot-apply to all reactors; affects the dead-peer deadline on the next tick. |
| `max-retransmit` | Hot-apply; new tunnels use the new count. Live tunnels keep theirs. |
| `max-tunnels` | Hot-apply at next admission decision. |
| `max-sessions` | Hot-apply at next admission decision. |
| `auth-method` | Hot-apply to new PPP sessions. |
| `allow-no-auth` | Hot-apply to new PPP sessions. |
| `proxy-lcp` | Hot-apply to new PPP sessions; a session already started keeps the policy and outcome it had. |
| `mru` | Hot-apply to new PPP sessions; established sessions retain their requested MRU. |
| `authentication/allow` | Hot-apply to new PPP sessions; existing sessions retain their policy. |
| `authentication/timeout` | Hot-apply to new PPP sessions. |
| `lcp/restart-timer`, `lcp/max-terminate`, `lcp/max-configure`, `lcp/max-failure` | Hot-apply to new PPP sessions. A running session retains all four admitted values, including across LCP renegotiation. |
| `authentication/reauth-interval` | Hot-apply to new PPP sessions. |
| `auth/local/user` | Apply replaces the local credential table, including removing users. Subsequent local authentication requests use it. |
| `auth/radius` | Apply replaces the RADIUS client and claims the shared authentication slot; removing the block restores local authentication. |
| `ncp/enable-ipcp` | Hot-apply to new PPP sessions. |
| `ncp/enable-ipv6cp` | Hot-apply to new PPP sessions. |
| `ncp/timeout` | Hot-apply to new PPP sessions. |
| `enabled` flip | Rejected with WARN. Restart to enable/disable. |
| Listener endpoint change | Rejected with WARN. Restart to rebind. |

Rationale: the tunnel FSM carries per-tunnel state (sequence numbers,
kernel fds, PPP sessions). Pushing a new `hello-interval` or new
secret onto an existing tunnel would invalidate in-flight state.
Listener changes require full driver teardown which is safer as an
explicit restart.

Authentication-provider verification stages the candidate without changing
credential decisions. A rejected candidate leaves the active provider and
credentials unchanged. If the transaction rolls back after apply, the plugins
restore their previous configuration. Neither a credential change nor an
authentication-provider switch disconnects an already authenticated subscriber.

Removing RADIUS stops new accounting admissions during apply, while existing
accounting sessions continue until the whole daemon reload is accepted. A web
listener bind failure or candidate-publication failure after plugin commit
therefore leaves those sessions available for their eventual teardown. The hub
restores the previous configuration through a new transaction; accounting keeps
the original session identifiers and interim loops through that compensation.

After acceptance, Ze retires the remaining records asynchronously, with one
ten-second network budget for Accounting-Stop attempts, then closes the retired
client. Apply does not wait for those attempts. A later accepted reload also
retires an unchanged pending removal, even when only another plugin's root
changes. An older completion leaves a newer tentative apply intact; if that
apply rolls back, Ze honours the acceptance of the restored state.
Plugin shutdown still retires its own accounting and joins its retirement
workers before restart.
These rules concern removal of the RADIUS provider while L2TP remains running;
teardown of the L2TP subsystem itself ends its subscriber sessions.
<!-- source: internal/component/l2tp/plugins/authlocal/register.go -- runPlugin -->
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- runPlugin -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext, rollbackReload -->
<!-- source: internal/component/plugin/server/reload_tx.go -- DeferReloadAcceptance -->

<!-- source: internal/component/l2tp/subsystem_reload.go -->

## Dead-peer detection

A HELLO is sent after `hello-interval` seconds of peer silence and is
delivered reliably, so the peer's ZLB ACK proves the control channel is
alive. Two independent clocks govern an established tunnel:

- **lastActivity** (delivered control messages only) decides *when to send
  the next HELLO*. A ZLB ACK does not refresh it, so HELLOs keep probing a
  quiet peer.
- **lastLiveness** (any delivered message *or* an acknowledgement of one of
  our messages, including a ZLB ACK of a HELLO) decides *when the peer is
  dead*. An idle-but-alive peer that only ZLB-ACKs HELLOs refreshes
  lastLiveness and is never torn down.

`hello-retries` is the dead-peer threshold: when no liveness signal arrives
for `hello-retries x hello-interval`, the tunnel is torn down (sessions
cleared, subscriber routes withdrawn, StopCCN sent, `(l2tp, tunnel-down)`
emitted with reason `keepalive-timeout`). With the default `hello-retries 2`,
a tunnel using `hello-interval 5` is declared dead ~10s after the peer goes
silent -- far faster than the reliable engine's ~31s retransmit exhaustion,
which is the only signal when a peer (e.g. xl2tpd) dies without sending
StopCCN.

`max-retransmit` sets that exhaustion budget: the number of retransmissions
of an unacknowledged control message before the tunnel and all its sessions
are cleared (RFC 2661 Section 5.8 recommends 5 and asks for it to be
configurable). The first retransmission waits 1s and each later one doubles
the wait up to 16s, so each retransmission above the default 5 adds 16s to
the time a silent tunnel takes to clear. The ~31s figures in this section
assume the default.

Dead-peer detection is deliberately separate from the reliable-transport
retransmit backoff and runs only for established tunnels, so setup
(pre-established) and teardown (closed) retain the full ~31s retransmit
budget for link-loss tolerance. Set `hello-retries 0` to disable dead-peer
detection and fall back to retransmit exhaustion alone. When
`hello-retries x hello-interval` exceeds ~31s (e.g. the defaults
`2 x 60s`), retransmit exhaustion fires first and the threshold has no
effect; lower `hello-interval` to get faster detection.

<!-- source: internal/component/l2tp/reactor.go -- handleTick dead-peer check -->
<!-- source: internal/component/l2tp/tunnel.go -- lastLiveness vs lastActivity -->
<!-- source: internal/component/l2tp/reactor_setters.go -- reliableConfig, setMaxRetransmit -->

## Environment variables

Remaining `ze.l2tp.*` env vars (not promoted to YANG config):

- `ze.log.l2tp` -- log level for the L2TP subsystem
- `ze.l2tp.metrics.poll-interval` (default: 30s) -- kernel stats polling interval
- `ze.l2tp.cqm.echo-interval` -- echo probe interval for CQM RTT measurement
- `ze.l2tp.skip-kernel-probe` (default: false) -- skip modprobe at Start (test-only)
- `ze.l2tp.disable-kernel-dataplane` (default: false) -- build no kernel worker,
  so a session establishes on the control plane and nothing is programmed into
  the kernel (test-only). It is separate from `skip-kernel-probe`, which
  bypasses only the modprobe and still needs the data plane.

PPP authentication and NCP settings are now YANG config leaves under
`l2tp { authentication { ... } }` and `l2tp { ncp { ... } }`.

<!-- source: internal/component/l2tp/config.go -->
<!-- source: internal/component/l2tp/yang/ze-l2tp-conf.yang -->

## Architecture

The subsystem uses a reactor pattern: a single reactor goroutine reads
the shared UDP socket and dispatches to tunnel state machines. A
separate timer goroutine handles retransmission and HELLO keepalive.
PPP negotiation runs on goroutines for each session, which wait in Go's poller. No
goroutine-per-tunnel.

```
UDP socket ---> Reactor goroutine ---> Tunnel FSM ---> Session FSM
                                                         |
                                                   Kernel worker
                                                   (Generic Netlink,
                                                    PPPoL2TP socket,
                                                    /dev/ppp)
                                                         |
                                                   PPP worker pool
                                                   (LCP, auth, NCP)
                                                         |
                                                   Observer (events,
                                                    CQM buckets)
```

Four L2TP plugins register at startup via init():
- `l2tp-auth-local` -- static user/password authentication
- `l2tp-auth-radius` -- RADIUS authentication, accounting, CoA/DM
- `l2tp-pool` -- bitmap-backed IPv4 address pools
- `l2tp-shaper` -- TC traffic shaping on pppN interfaces

<!-- source: internal/component/l2tp/reactor.go -->
<!-- source: internal/component/l2tp/observer.go -->


## Related tasks

- [PPPoE access](https://ze-software.net/release/master/guides/pppoe/) — Set up an access concentrator.
- [Shape traffic](https://ze-software.net/release/master/guides/traffic-control/) — Configure queues and rate limits.
- [Inspect traffic](https://ze-software.net/release/master/guides/command-reference/#show-traffic-stat) — Read current traffic counters.


## Feature overview

- [L2TPv2 BNG](https://ze-software.net/release/master/features/#feature-l2tp) — Terminate or concentrate PPP subscriber sessions over L2TPv2.


## Implementation evidence

- [L2TPv2 BNG](https://ze-software.net/release/master/reference/feature-status/#feature-l2tpv2-bng) — Check support, known limits and tests.
- [Subscriber Session Model](https://ze-software.net/release/master/reference/feature-status/#feature-subscriber-session-model) — This status and test coverage apply to the whole feature.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
