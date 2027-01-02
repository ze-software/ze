# PPPoE Access Concentrator

Ze implements an RFC 2516 PPPoE access concentrator for direct-attach
subscriber access. PPPoE is the alternative to L2TP: subscribers connect
over Ethernet to the BNG without an intermediate LAC/LNS tunnel.

## Architecture

PPPoE uses the same transport-agnostic PPP Driver as L2TP. Under the default
`kernel` backend, the PPPoE component handles discovery
(PADI/PADO/PADR/PADS/PADT) and creates kernel PPPoE sessions via AF_PPPOX,
feeding `/dev/ppp` into the PPP Driver. Under `interface backend vpp`, the
`internal/component/l2tp/plugins/pppoe-vpp` provider replaces kernel PPP units
with VPP `pppoe_sessionN` interfaces created through GoVPP while keeping
discovery and PPP control frames on the Linux LCP TAP. In both cases the PPP
Driver runs LCP, authentication, and IPCP/IPv6CP through the shared state
machines.

PPPoE applies RFC 2516's transport restrictions to LCP: neither role requests
ACCM, ACFC or FCS Alternatives, and both reject peer requests for them.
These restrictions do not change L2TP negotiation. A PADT matching the
session ID and both MAC addresses ends the PPPoE transport immediately;
PPP termination packets are not sent afterwards. Local teardown also
stops PPP before sending PADT. A subscriber's LCP Terminate-Request is
answered with a Terminate-Ack. One configured Restart time later (3 seconds
by default), the AC sends PADT with User Request as the accounting cause. A new LCP
Configure-Request arriving before the PADT completes is still answered.

```
Subscriber CPE
    |
    | Ethernet (ethertype 0x8863 discovery, 0x8864 session)
    v
PPPoE Subsystem (internal/component/l2tp/pppoe/)
    |
    | StartSession{ChanFD, UnitFD, AccessInterface, SubscriberMAC, ...}
    v
PPP Driver (internal/component/l2tp/ppp/)
    |
    v
Auth/Pool/Shaper plugins (shared with L2TP)
```

## Configuration

```ze
interface {
    ethernet access {
        mac { match 00:00:5e:00:53:01; }
        unit 100 {
            vlan-id 100
        }
    }
}
pppoe {
    enabled true
    ac-name "my-bng"
    service-name "internet"
    auth-method chap-md5
    cookie-timeout 5
    max-sessions 65535
    max-sessions-per-mac 8
    padi-rate-limit 100
    lcp {
        restart-timer 3000      # milliseconds, 100..60000
        max-terminate 2         # transmissions, including the first
        max-configure 10        # transmissions without a valid reply
        max-failure 5           # Naks before rejecting unacceptable options
    }
    interface access {
    }
    interface access.100 {
        service-name "vlan100"
        max-sessions 1000
        max-sessions-per-mac 2
    }
}
```

See [configuration guide](../configuration-model/index.md#pppoe-access) for all settings.

Each access `interface` must name an interface the config declares: an entry
of any interface kind (an `ethernet` entry for a physical port), the peer end
of a veth, or a VLAN unit written `<interface>.<vlan-id>`. Above, `access` is an
`ethernet` entry and `access.100` is its VLAN 100 unit. `ze config validate`,
boot, reload and commit refuse any other name, and name the command that
declares it: `set interface ethernet <name>`, or for a VLAN unit
`set interface ethernet <parent> unit <vlan-id> vlan-id <vlan-id>`. An
`ethernet` entry with no unit and no `mtu` only sets the port administratively
up: Ze leaves its addresses and MTU alone, except that deleting an `mtu` gives
the port back the MTU it had before Ze changed it. A PPPoE client's `source-interface` follows the same rule.
<!-- source: internal/component/iface/interface_reference.go -- configuredInterfaceReference, checkConfiguredInterface -->
<!-- source: internal/component/iface/config_apply.go -- desiredState, applyConfigPass -->

The access concentrator shares its LCP settings and defaults with the L2TP
server. Each counter accepts 1 through 255. A silent subscriber receives
exactly `max-configure` Configure-Requests before the session ends. The defaults
give ten requests over 30 seconds. `max-terminate` bounds unanswered
Terminate-Requests, and `max-failure` bounds Naks sent without a Configure-Ack
before unacceptable options are rejected. The Restart timer controls each wait.

IPCP and IPv6CP open and close independently: one NCP closing leaves the
other and the link up. A session comes up only once at least one NCP is open,
and a link with no NCP open is held for a fixed 30 seconds, counted from the
start of NCP negotiation or from the moment the last open NCP closed. PPPoE has
no leaf for this bound; L2TP's is `ncp timeout`. If an NCP opens within it,
the session goes on. Otherwise a session that never came up ends with NAS
Error, and one that was up sends an LCP Terminate-Request and ends with Idle
Timeout.
<!-- source: internal/component/l2tp/ppp/ncp_bound.go -- noNCPTimeout, closeIdleLink -->

<!-- source: internal/component/l2tp/ppp/yang/ze-ppp-lcp.yang -- shared LCP settings -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- applyTransition, spendRestartCount, handleRestartTimeout, sendConfigureNakOrReject -->

Valid negotiation replies can renew the request budget. A convergence deadline
of twice the Restart timer times `max-configure` bounds each LCP negotiation,
or 60 seconds at the defaults. A later negotiation after Opened gets a fresh
deadline, while replies within one negotiation cannot extend it.
<!-- source: internal/component/l2tp/ppp/session_run.go -- updateLCPConvergence, lcpNegotiating -->

Discovery runs only when `enabled` is true and the block lists at least one
`interface`. A `pppoe` block with no `interface` entry answers no PADI.

Named access interfaces use the session provider registered for `interface
backend`. The default `kernel` provider uses kernel PPP sessions. A build
without the selected provider refuses the access-interface paths before apply;
both the kernel provider and the VPP provider (`ze_vpp`) are supported. With
the VPP provider installed,
VPP access also requires `vpp enabled true` and `vpp lcp enabled true` so the
control frames have a Linux device paired with the VPP interface.
A `pppoe` block with no access interface remains valid under VPP. This check
applies to the access concentrator; `interface pppoe-client` is separate.
<!-- source: internal/component/l2tp/pppoe/backend_gate.go -- validateBackendGate -->
<!-- source: internal/component/l2tp/pppoe/register.go -- original-tree validator registration -->
<!-- source: internal/component/l2tp/plugins/pppoe-vpp/startup.go -- validateControlPlane, startupRequired -->

The VPP provider declares its startup requirements automatically: configured
VPP access loads `pppoe_plugin.so` and selects
`pppoe { enable-pass-nd-and-dhcpv6 }`. There is no second PPPoE plugin toggle.
These settings carry discovery and PPP control frames to Ze; the startup flag
also punts subscriber IPv6 control traffic. VPP access also loads
`policer_plugin.so`, VPP's rate limiter.
<!-- source: internal/component/l2tp/plugins/pppoe-vpp/startup.go -- registerStartup, registerPolicerStartup -->

Subscriber rates are configured under named `policy shaper <name>` policies and
attached with `pppoe { shaper <name>; }` or per-interface
`pppoe interface <if> { shaper <name> | none; }`. Ze limits the rate of VPP
subscribers with VPP policers, so only `mode policer` works there: a commit
refuses `mode tbf` or `htb` for PPPoE on VPP. L2TP listeners in the same
configuration can still use `tbf` and `htb`. A session with no rate from RADIUS
and no `shaper` has no limit. The initial rates, from the named policy or from
RADIUS (`Filter-Id` `"shaper:<name>"` or rate
values, `Mikrotik-Rate-Limit`, or `WISPr-Bandwidth-Max-Up`/`WISPr-Bandwidth-Max-Down`
VSAs) are installed via per-session VPP policers (`policer-input` and `policer-output`)
before subscriber IP forwarding is acknowledged.
Sessions owned by PPPoE policers carry `rate-owner` `"request pppoe rate"` so the kernel
`l2tp-shaper` plugin skips them rather than raising `doctor-l2tp-shaper-not-applied`.
Dynamic CoA rate replacement in `authradius` validates each session's declared
`RateOwner` via `confirmCoA` and dispatches VPP PPPoE rate transactions to
`request pppoe rate` (declared in `authRadiusSends` and routed through
`DispatchCommand` with `source` peer propagation), keeping rate and CoS
owners atomic before emitting `SessionRateChange`.
<!-- source: internal/component/l2tp/pppoe/dataplane/vpp/factory.go -- openWithOps -->
<!-- source: internal/component/l2tp/pppoe/subsystem.go -- onSessionIPAssigned, installLocalRate -->
<!-- source: internal/component/l2tp/pppoe/backend_gate.go -- validateRateSupportGate -->
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- onSessionUp -->
<!-- source: internal/component/l2tp/plugins/authradius/coa_transaction.go -- confirmCoA, rateOwnerCommand -->
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- authRadiusSends -->

With `firewall { backend vpp; }`, PPP negotiation completes as usual, while
subscriber data traffic starts only after the firewall backend binds ACLs to the
new session interface (no commit is needed). Until those ACLs are bound, the
session stays admin down with its IPv4 and IPv6 receive gates closed. Do not
configure `limit-rate` in the VPP firewall beside a PPPoE server on VPP: the VPP
firewall backend refuses rate limits when VPP holds a session interface, which
keeps new PPPoE sessions closed and reports them under
`doctor-firewall-reapply`.
<!-- source: internal/component/l2tp/pppoe/dataplane/vpp/link_hold.go -- raisePPPoESession -->
<!-- source: internal/component/l2tp/pppoe/dataplane/vpp/session.go -- session.Connect, session.SetAdminUp -->

When the VPP data-plane API connection drops briefly while the supervised VPP
process stays alive (`vpp` `lost` event), PPPoE places a Form 1 hold on new
PADR admissions while keeping existing sessions alive. Once VPP adopts the
connection on the same pidfd-proven process (`vpp` `adopted`), PPPoE runs
background reconciliation to finish pending cleanups and clean any full-match
orphaned session creation under an owned control mapping before re-opening
discovery admission. When VPP dies or is withdrawn (`vpp` `disconnected` or
`withdrawn`), PPPoE runs a Form 2 loss drain: discovery pauses,
`doctor-pppoe-backend-lost` is raised, active sessions are torn down without
PADT using `TerminateCauseLostService`, and access leases are closed until VPP
reconnects (`vpp` `reconnected`, `connected`, or `recovered`) and clears the
doctor warning.
<!-- source: internal/component/l2tp/plugins/pppoe-vpp/lifecycle.go -- subscribeVPPLifecycle -->
<!-- source: internal/component/l2tp/pppoe/subsystem_lifecycle.go -- runLifecycleWorker, drainForBackendLoss, recoverBackend -->
<!-- source: internal/component/l2tp/pppoe/dataplane/vpp/reconcile.go -- Reconcile, reconcileUnknownVisible -->
<!-- source: internal/component/l2tp/pppoe/register_doctor_codes.go -- doctor-pppoe-backend-lost -->

### Changing the configuration

A committed change to the `pppoe` block applies to the running access
concentrator as below. The backend's startup requirements must already be
present: VPP selects its plugin set and startup sections when it starts.

| Change | Effect |
|--------|--------|
| `ac-name`, `service-name`, `cookie-timeout`, `padi-rate-limit`, `max-sessions`, `max-sessions-per-mac`, `auth-method`, `authentication-allow`, `allow-no-auth` | Apply to the next PADI and the next admitted session. A session already up keeps the terms it was admitted under. A lowered `max-sessions` refuses new sessions and ends none. AC-Cookies already handed out stay valid |
| `lcp/restart-timer`, `lcp/max-terminate`, `lcp/max-configure`, `lcp/max-failure` | Apply to newly admitted PPP sessions. A running session retains its timing and limits, including during LCP renegotiation |
| An added `interface` | Served at once. An interface that does not exist refuses the commit, naming it and the `delete pppoe interface <name>` that undoes it |
| A removed `interface` | Stops answering PADI. Each of its sessions gets a PADT and its PPP session is stopped |
| `enabled true`, or a first `interface` | Starts discovery, even when the daemon booted with PPPoE disabled |
| `enabled false`, or no `interface` left | Ends every session with a PADT and stops discovery |

If PPPoE cannot start with Ze, for example because one access interface is
absent, Ze still starts and runs its other services. PPPoE stays down as a
whole, its other interfaces included, and the log and `ze doctor` say why under
`doctor-service-not-started`. A commit that corrects the `pppoe` block starts
PPPoE with no restart. If the block is right and the interface came back, run
`ze signal reload`. Until PPPoE can start, Ze refuses every commit and reload
that keeps the block as it is, and says why. When the cause is not in the block,
for example a discovery socket that does not open, run
`set pppoe enabled false` and commit: Ze then accepts your other changes.

PPPoE does not hold back the revert of the `commit confirmed` that started it.
When its time runs out, or on `commit abort`, Ze restores the earlier configuration even when
PPPoE cannot start on it, stops PPPoE and reports it again. If PPPoE was running
before the `commit confirmed` and cannot serve the earlier configuration any
more, Ze refuses the revert, keeps the PPPoE sessions, and tries again. The
[commit confirmed](../config-editor/index.md#commit-confirmed) section says what to do
then.
<!-- source: internal/component/l2tp/pppoe/subsystem_reload.go -- Reload -->
<!-- source: internal/component/engine/engine.go -- BeginTrialReload -->
<!-- source: cmd/ze/hub/bng_start_refused.go -- pppoeAvailability, disablePPPoECommand -->

### Subscriber authentication

`auth-method` is the PPP Auth-Protocol the access concentrator puts in its own
LCP Configure-Request: `chap-md5` (the default), `pap`, `ms-chap-v2`, or `none`.
With `pap` and its derived default policy, the first Configure-Request offers
CHAP-MD5, and PAP is offered only after the subscriber sends a Configure-Nak
that suggests PAP (RFC 1334 Section 2: an implementation that includes CHAP
MUST offer it before PAP). An explicit `[pap]` policy offers PAP directly.
<!-- source: internal/component/l2tp/ppp/auth.go -- initialAuthMethod -->
`none` requires `allow-no-auth true`. The daemon rejects `none` without that
opt-in, and rejects an unknown authentication method, with
`parse pppoe config: ...`.

| Leaf | Default | Values | Description |
|------|---------|--------|-------------|
| `auth-method` | `chap-md5` | `none`, `pap`, `chap-md5`, `ms-chap-v2` | Auth-Protocol advertised in the AC's LCP Configure-Request (RFC 1661 Section 6.2) |
| `authentication-allow` | Derived from `auth-method` | ordered set of `pap`, `chap-md5`, `ms-chap-v2` | Permitted methods; must include `auth-method`, cannot include `none` or accompany `auth-method none` |
| `allow-no-auth` | `false` | boolean | Admit a subscriber whose LCP ends with no Auth-Protocol negotiated |

The default matches the L2TP LNS default, so an operator who configures a
credential for one transport gets the same treatment on the other.
Explicit no-auth sessions need no local user entry.

The flat `authentication-allow` leaf sits beside `auth-method`:

```ze
pppoe {
    auth-method chap-md5
    authentication-allow [chap-md5 ms-chap-v2 pap]
}
```

Absent or empty lists derive `[chap-md5]` for `chap-md5`,
`[ms-chap-v2]` for `ms-chap-v2`, `[chap-md5 pap]` for `pap`, and no
methods for `none`. Lists are ordered sets: duplicate entries do not add a
second attempt. The configured CHAP variant is offered first; remaining CHAP
variants follow written order, before PAP regardless of its written position.
Changes affect newly admitted sessions only, not an existing session's policy.

A Configure-Nak selects an untried permitted method; an unlisted, unknown or
already-tried suggestion advances through the remaining methods without
repeating an offer. A PAP suggestion cannot skip an untried CHAP variant.
A valid Configure-Reject removes Auth-Protocol for the whole negotiation,
rather than trying a different method. Required authentication ends LCP with
Terminate-Request before Opened when no acceptable method remains or the
option is rejected, followed by PADT when termination completes. No PAP
exchange or auth-handler request occurs on that refusal. Explicit
`allow-no-auth true` instead permits the no-wire-auth handler after the option
is dropped.
<!-- source: internal/component/l2tp/ppp/auth.go -- selectAuthFallback, refuseAuthMethod -->

The editor accepts one method per command. To permit PAP explicitly while
retaining CHAP-MD5, use `set pppoe authentication-allow chap-md5`, followed by
`set pppoe authentication-allow pap`. Refusal messages print only PPPoE repair
commands for a PPPoE subscriber. To repair an invalid explicit list by restoring
the method-derived default, use `delete pppoe authentication-allow`.
<!-- source: internal/component/l2tp/ppp/auth.go -- refuseAuthMethod -->
<!-- source: internal/component/l2tp/pppoe/config.go -- ExtractParameters -->
<!-- source: internal/component/cli/model_commands_edit.go -- cmdSet -->
<!-- source: internal/component/cli/editor_commands.go -- SetValue, setLeafListMember -->

**Migration:** CHAP-MD5 and MS-CHAPv2 no longer implicitly permit other
methods. If subscribers previously relied on PAP fallback, explicitly include
both the configured method and `pap`. Do not enable `allow-no-auth` as a
substitute for permitting the authentication method those subscribers need.
PPPoE's MRU ceiling remains fixed at 1492; there is no PPPoE MRU setting.
The installed IP interface MTU is at most 1492, including when the peer
omits its MRU option and thus advertises the PPP default of 1500. A smaller
negotiated peer MRU still lowers the transmit MTU. The kernel receive buffer
keeps its required 1500-octet capacity.
<!-- source: internal/component/l2tp/ppp/session_run.go -- afterLCPOpen -->

The credential comes from the same auth plugins the L2TP LNS uses. Configure a
local user, or a RADIUS server:

```ze
l2tp {
    auth {
        local {
            user alice {
                password "s3cr3t"
            }
        }
    }
    pool {
        ipv4 {
            gateway 10.20.0.1
            start 10.20.0.2
            end 10.20.0.254
        }
    }
}
```

The `l2tp` block here configures the shared BNG plugins, not an L2TP listener:
`l2tp-auth-local` verifies the credential and `l2tp-pool` supplies the IPCP
address. A PPPoE-only BNG needs neither `l2tp enabled` nor an L2TP server.
The IPCP DNS a PPPoE subscriber gets follows the pool's `dns-source` list, as
on L2TP: with none written, RADIUS's MS DNS servers, then the pool's
`dns-primary` and `dns-secondary`, then the resolvers Ze learned
(`docs/guide/l2tp.md`, "IP address pool").

The PPP auth handler slot holds one handler, and configuration decides its
owner: `l2tp-auth-radius` claims it when a RADIUS server is configured, and
`l2tp-auth-local` keeps it otherwise. A box with local users and no RADIUS block
therefore authenticates against those users, on PPPoE and on L2TP.
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- activateRadiusConfig claims the slot -->

### Redistribute subscriber routes

After configuring [PPPoE access](#configuration) and BGP, add this rule
to advertise PPPoE subscriber routes through BGP. A PPPoE-only BNG
can use this rule without an L2TP tunnel.
<!-- source: internal/component/l2tp/pppoe/redistribute.go -- ConfigRoot -->

```ze-routing-redist-bgp-pppoe
redistribute {
    destination bgp {
        import pppoe { final accept; }
    }
}
```

When IPCP assigns the subscriber an IPv4 address, Ze publishes its `/32`
and the IPv4 and IPv6 framed routes from that session's accepted RADIUS
profile. IPv6CP interface identifiers do not create host routes. An LCP
network reset or disconnect withdraws the original session's routes. A
new network lifetime publishes its own address and authorization profile.

The session also installs each framed route through its own interface
once that interface is up, before the session is reported up, and
withdraws it when the network lifetime ends.
An IPv4 route's `0.0.0.0` gateway is replaced by the subscriber's address,
and an IPv6 route's `::` gateway by the subscriber's link-local address,
once the IPv6 service starts. Any other gateway, one that is not the
subscriber's address, is installed as a device route through the session
interface: the link is point-to-point, so that route reaches the
subscriber. A route the data plane refuses, or a profile
over the limit below, takes the session down. The L2TP guide describes the
installed routes ([RADIUS framed routes](../l2tp/index.md#radius-framed-routes)).
<!-- source: internal/component/l2tp/ppp/framed_route.go -- installNCPFramedRoutesIPv4Locked, withdrawNCPFramedRoutesIPv4, installFramedRoutes, removeFramedRoutes -->

If the RADIUS profile has more than 64 valid framed routes, Ze ends the
session with a PADT when IPCP or IPv6CP opens, before the session is up, and
publishes none of the routes. `ze doctor` reports `doctor-pppoe-framed-route-limit`, which names the
subscriber, its access interface index, its PPPoE session ID and the route
count. Correct its RADIUS profile to at most 64 entries, then let the
subscriber reconnect.

<!-- source: internal/component/l2tp/pppoe/redistribute.go -- source registration -->
<!-- source: internal/component/l2tp/pppoe/subsystem.go -- onSessionIPAssigned, onSessionDown, handlePPPEvent -->
<!-- source: internal/component/l2tp/route_observer.go -- assign, withdraw, reemitAll -->
<!-- source: internal/component/l2tp/route_source.go -- ReportFramedRouteRefusal -->

### PPPoE client keepalive and redial

The client's `lcp restart-timer` sets the Configure-Request retransmission
interval in milliseconds (100 to 60000, default 3000). `lcp max-configure`
sets the unanswered request budget (1 to 255, default 10). The first request
counts. A valid negotiation reply renews the budget where the LCP state
machine requires it. A timing-only reload keeps the current session and its
LCP settings, including during renegotiation. The next session uses the new
settings. A separate convergence deadline, twice the configured timer times
the request budget, bounds a peer that repeatedly Naks each request.
The `lcp max-failure` leaf limits consecutive Configure-Naks sent to the peer
(1 to 255, default 5). Further unacceptable peer options receive a
Configure-Reject containing the original options, and a successful
Configure-Ack renews the Nak budget. It follows the same session snapshot and
reload behavior as the other LCP settings.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- pppoe-client lcp -->
<!-- source: internal/component/l2tp/pppoeclient/session.go -- negotiateLCP -->
<!-- source: internal/component/iface/pppoe_client.go -- setTiming, pppoeClientConfigChanged -->

A `pppoe-client` entry detects a dead access concentrator with LCP
Echo-Requests. `keepalive interval` sets the seconds between two requests
(default 10), and `keepalive failures` sets how many unanswered requests in a
row end the session (default 3). The session ends one interval after the last
of them, so by default about 30 seconds after the first unanswered request.
These play the part of pppd's `lcp-echo-interval` and `lcp-echo-failure`. After
a session ends or a dial fails, the client waits before it dials again: the
first wait is `reconnect delay-min` (default 1 second), and each further
failure doubles it up to `reconnect delay-max` (default 60 seconds). A change to any of these leaves keeps the running
session up: the next session and the next wait use the new values. Every leaf
and its range is listed in [Configuration](../configuration-model/index.md), "PPPoE Client".
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- pppoe-client keepalive, reconnect -->
<!-- source: internal/component/l2tp/pppoeclient/network_phase.go -- keepaliveLoop -->

An Echo-Reply counts only when it carries the Magic-Number the access
concentrator negotiated. On a looped line the client receives its own number,
logs `Magic-Number is not the access concentrator's`, and ends the session as
for a dead one. An access concentrator that answers an Echo-Request with a
Code-Reject does not support the keepalive: the client stops sending it, warns
about that once, and keeps the session. A dead access concentrator is then noticed
only through a PADT or a local link failure.

When the access concentrator closes the session with an LCP Terminate-Request,
the client stops IPv4 and IPv6, answers it, and waits one `lcp restart-timer`
(default 3 seconds) before it disconnects and dials again.
<!-- source: internal/component/l2tp/pppoeclient/lcp_opened.go -- magicIsPeers, stopRejectedCode, acknowledgeTerminate -->

A PAP or CHAP packet that is longer than the session carries cannot be sent. The
limit is the smaller of the access concentrator's MRU and the `mtu` of the
client. The client then ends the attempt with `cannot authenticate`, the size,
the limit and the command to type: a larger `mtu`, or a shorter username or
password. With PAP, the username and the password are also limited to 255 octets
each. A character outside ASCII takes two to four octets, so a value the
configuration accepts can still be too long for PAP.
<!-- source: internal/component/l2tp/pppoeclient/session.go -- credentialsTooLong -->
<!-- source: internal/component/l2tp/pppoeclient/auth.go -- papValueTooLong -->

The `access-reconnect` topology scenario proves the redial: after the LNS
drops the session and RADIUS hands out a new address, the CPE comes back with
it, the IKE SA follows it and masquerade uses it.
<!-- source: internal/le/interoplab/topology/check_vpn.go -- checkAccessReconnect -->

### PPPoE client IPv6

`ipv6 enabled true` on a `pppoe-client` negotiates IPv6CP beside IPCP. The
client installs the link-local address formed from the negotiated interface
identifier on the session device. An access concentrator that rejects or
ignores IPv6CP leaves the IPv4 session up. The same container takes
`accept-ra`, `autoconf` and `forwarding`, written to the session device each
time a session creates it, and a `dhcpv6` block that runs the DHCPv6 client on
the session device. Ze refuses the other `ipv6` leaves while `enabled` is not
true. For a router on the uplink `fiber`, declared as an `ethernet` entry, that
learns its default route from the access concentrator's Router Advertisements
and asks for a delegated /56, the `interface` block holds:

```ze-security-interface
ethernet fiber {
    mac { match 00:00:5e:00:53:02; }
}
pppoe-client pppoe0 {
    source-interface fiber
    authentication { username user@isp.example; password secret; }
    ipv6 {
        enabled true
        accept-ra 2
        autoconf true
        forwarding true
        dhcpv6 { enabled true; pd { length 56; } }
    }
}
```

A PPP device has no hardware address, so the DHCPv6 client builds its DUID-LL
and IAIDs from the source interface unless `dhcpv6 duid` is set. The delegated
prefix is published as a lease on `pppoe0`.

A LAN unit takes a /64 from it with `ipv6 delegated-prefix`, named after the
`pppoe-client`:

```ze-security-lan
interface ethernet lan {
    mac { match 00:00:5e:00:53:03; }
    unit 0 {
        ipv6 {
            forwarding true
            delegated-prefix pppoe0 { subnet-id 1; interface-identifier ::1; }
            router-advertisement { enabled true; }
        }
    }
}
```

With `2001:db8:aa00::/56` delegated, `lan` holds `2001:db8:aa00:1::1/64`. The
subnet id sits in the bits between the delegated length and 64, so a /56 holds
ids 0 to 255; `interface-identifier` defaults to `::1`. The address takes the
lifetimes that remain of the delegation, and a renew refreshes them (RFC 9915
Section 6.3). When the lease ends the address is removed. Config verify refuses a
`subnet-id` the `pd length` cannot hold, two units taking the same id from one
source, and a source that is not a `pppoe-client` asking for a prefix. A server
may delegate a longer prefix than the hint; when it is too small for the id, Ze
logs an error naming the unit and the fix, and the unit gets no /64.

With `router-advertisement` enabled, the unit advertises the /64 for SLAAC and a
Route Information option for the whole delegated prefix, both bounded by what
remains of the delegation. Its Router Lifetime is the configured one only while
`pppoe0` holds an IPv6 default route and the unit has a prefix, and an
advertisement with Router Lifetime 0 leaves at once when either is lost (RFC 7084
G-4, G-5, L-4). While a LAN unit holds space from the prefix, the client never
releases it.

`show interface pppoe-client` lists, under `delegated-prefixes`, each prefix the
client's lease holds with its `valid-lifetime` and `preferred-lifetime`: the
whole seconds that remain when you ask, 4294967295 meaning infinite.
`show interface delegated-prefix` answers one row per `delegated-prefix` entry
of an enabled unit, naming the `interface`, `unit`, `source` and `subnet-id`.
A unit whose `state` is `installed` also carries its `address`, the derived /64
as `prefix`, the whole `delegated` prefix and the lifetimes that remain. The
other states carry a `reason`: `waiting` (the source holds no delegated prefix),
`too-small` (the delegated prefix cannot hold the subnet id, with the fix) and
`not-installed` (the address install failed, and the log names why).

The interop scenarios `pppoe-ipv6cp-ze-client` and
`pppoe-ipv6cp-rejected-ze-client` prove this against accel-ppp: the first the
negotiated link-local address, the RA default route and SLAAC, the second an
access concentrator that rejects IPv6CP (`docs/labs/pppoe-interop.md`).

`interface pppoe-client <name> ipv6cp restart-timer` sets the IPv6CP retry wait
in milliseconds, from 100 to 60000, default 3000. It starts after each
Configure-Request and is independent of IPCP's timer. Ten unanswered requests
stop IPv6CP while IPv4 can continue.

Two faults of an access concentrator make the client slow down to one request
for each `restart-timer` period. IPv6 still starts when the access concentrator
sends its own request and accepts the client's.

- It refuses every identifier (Configure-Nak). From the tenth refusal in one
  negotiation, the client waits for the timer before it requests the suggested
  identifier, and IPv6CP stops when ten requests are spent. The client warns
  once, and logs later failures at Info until IPv6CP opens.
- It keeps answering one request more than once. After three extra answers, the
  client ignores the next ones and warns. It counts again 30 seconds after the
  last extra answer it acted on, so up to three quick requests and one more
  warning can follow about every 30 seconds.

A timing-only reload keeps the established session and changes the next
session's timing.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- pppoe-client ipv6cp -->
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- newClientIPv6CP, sendRequest, tick, receiveReply, receiveNak, warnNaks -->
<!-- source: internal/component/iface/pppoe_client_ipv6.go -- parsePPPoEClientIPv6, applyPPPoEClientSysctls -->
<!-- source: internal/component/iface/register.go -- reconcileDHCP, pppoeClientDHCPUnit -->
<!-- source: internal/component/iface/delegated_consumer.go -- runDelegationWorker, installDelegatedAddress -->
<!-- source: internal/component/iface/delegated_prefix.go -- deriveDelegatedAddress, verifyDelegatedPrefixes -->
<!-- source: internal/component/iface/delegated_lease.go -- DelegatedPrefixStatus, statusOf -->
<!-- source: internal/component/iface/delegated_prefix_command.go -- delegatedUnitRowOf, delegatedUnitStatusOf -->
<!-- source: internal/plugins/iface/ra/advertiser.go -- build, routerLifetime -->
<!-- source: internal/plugins/iface/dhcp/dhcp_v6_linux.go -- releasableLease -->

## Interoperability

Docker lab scenarios run Ze in each PPPoE role; the table names the two
baseline ones and the CPE reconnect, and `docs/labs/pppoe-interop.md` lists
every scenario.
`./le test deployment docker-pppoe-accel` runs them all.

| Scenario | Ze role | Peer | Proves |
|----------|---------|------|--------|
| `01-pppoe-chap-ipv4` | client | accel-ppp | Discovery, LCP, CHAP-MD5, the IPCP address on the kernel device `pppoe0`, named after the `pppoe-client` key, a ping to the AC gateway through the session, and a clean teardown |
| `pppoe-named-device-reconnect-ze-client` | client | accel-ppp | A home CPE: the device is `pppoe0` and the client creates no `pppN`; a static default `next { interface pppoe0 }` reaches the kernel through it; LAN traffic masqueraded on `output-interface "pppoe0"` crosses it and the nft counter rises; after accel-ppp terminates the session, a new `pppoe0` comes up and the route and NAT work again with no reload |
| `02-ze-ac-pppd-client` | access concentrator | pppd 2.5.5 with the rp-pppoe plugin | Discovery, LCP demanding CHAP-MD5, the credential accepted, an IPCP pool address, ICMP across the session, and a wrong password refused before IPCP |

`./le test qemu pppoe-accel` runs the client half in QEMU, and
`./le test qemu pppoe` runs the access concentrator's `test/pppoe/` suite on
Ze's runtime kernel. The stock Alpine kernel has no `CONFIG_PPPOE`.

## CLI Commands

| Command | Description |
|---------|-------------|
| `show pppoe` | Subsystem summary |
| `show pppoe session` | List active sessions |
| `show pppoe session \| limit id <sid>` | Show one session |
| `show pppoe \| statistics` | Per-interface counters |
| `show pppoe interfaces` | Configured access interfaces |
| `clear pppoe session id <sid> [interface <name>] [cause <code>] [reason <text>]` | Disconnect a live PPPoE session by local session ID |
| `clear pppoe session user <name> [cause <code>] [reason <text>]` | Disconnect the single live PPPoE session matching `<name>` |
| `clear pppoe session address <ip> [cause <code>] [reason <text>]` | Disconnect the single live PPPoE session holding `<ip>` |

The pipe form is the canonical spelling. One word after `show pppoe session`
is a short form of it: `show pppoe session 7` runs as
`show pppoe session | limit id 7`. A session ID is a decimal number from 1 to
65535, because RFC 2516 uses 0 before a session ID is assigned. The retired
`show pppoe sessions` is refused, and the refusal gives `show pppoe session`
as the command to type. `show pppoe statistics` runs as
`show pppoe | statistics`.
<!-- source: internal/component/l2tp/pppoe/cmd/pppoe.go -- registerPPPoEDisplayMetadata, parseSessionID -->

## Security

- **AC-Cookie**: HMAC-SHA256 cookie in PADO/PADR prevents PADR flooding.
  Cookies expire after `cookie-timeout` seconds (default 5).
- **PADI rate limiting**: Per-source-MAC rate limit prevents discovery
  flooding. Configurable via `padi-rate-limit` (default 100/s).
- **Per-MAC session cap**: A MAC address holding `max-sessions-per-mac`
  sessions is refused a further PADR (PADS error, no allocation).
  Configurable via `max-sessions-per-mac` (default 8), global and
  per-interface. The AC-Cookie proves a MAC completed a PADI/PADO round trip,
  not that a given PADR is fresh, so this cap is the actual bound on how many
  sessions a replayed or forged PADR can make the AC allocate.
- **Service-Name filtering**: Only PADIs matching configured service names
  are accepted. Empty list means accept any.
- **MAC binding**: Sessions are bound to the subscriber MAC from PADR.
  PADTs from other MACs are rejected.

## Metrics

- `ze_pppoe_discovery_refusals_total` -- discovery packets Ze refuses,
  labelled by `reason`. A PADI refused for an unoffered service name gives
  no reply on the wire (RFC 2516 Section 5.2), so this counter is the only
  way to see that refusal without a packet capture.

| Reason | Meaning |
|--------|---------|
| `rate-limited` | The PADI rate limiter dropped a packet from this source MAC |
| `service-name-mismatch` | The requested service does not match any configured `service-name` |
| `service-name-missing` | A PADR carried no Service-Name tag (RFC 2516 Section 5.3) |
| `cookie-invalid` | A PADR's AC-Cookie was missing, malformed, or expired |
| `session-id-exhausted` | The interface's usable session ID space (1 to 65534) is full; 0 and 65535 are reserved |
| `per-mac-cap-reached` | The PADR's source MAC already holds `max-sessions-per-mac` sessions |

- `ze_ppp_ipv6cp_identifier_refusals_total` -- IPv6CP negotiations refused for
  want of a usable interface identifier, labelled by `reason`. Emitted by the
  shared PPP driver, so it counts L2TP and PPPoE subscribers alike; the three
  reasons are listed under "PPP negotiation counters" in `l2tp.md`.

- `ze_pppoe_discovery_read_errors_total` -- discovery socket read errors the
  discovery reader swallowed and retried, after ruling out the socket being
  closed. A separate counter from the refusal series above: a refusal is a
  decision about a well-formed read, this one is the socket itself failing
  to read at all. One AF_PACKET socket serves every configured access
  interface, so this counter is not split by interface.

- `ze_ppp_reader_errors_total` -- socket read errors a PPP reader goroutine
  swallowed and retried, labelled `loop` (`ra`, `dhcpv6`). Emitted by the
  shared PPP driver, so it counts L2TP and PPPoE subscribers alike; listed
  under "Reader-loop error counters" in `l2tp.md`.

## Concurrent Operation

PPPoE and L2TP run concurrently on the same daemon. Both share the same
PPP Driver, auth handlers, IP pools, and shaper plugins. The PPP
component distinguishes sessions by TunnelID (ifindex for PPPoE, tunnel
ID for L2TP) and SessionID.

<!-- source: internal/component/l2tp/pppoe/subsystem.go -->
<!-- source: internal/component/l2tp/pppoe/server.go -->
<!-- source: internal/component/l2tp/pppoe/discovery.go -->
<!-- source: internal/component/l2tp/pppoe/metrics.go -->
<!-- source: internal/component/l2tp/ppp/metrics.go -- initPPPMetrics, countIdentifierRefusal -->


## Related tasks

- [L2TP access](https://ze-software.net/release/master/guides/l2tp/) — Configure a tunnel and its PPP sessions.
- [Shape traffic](https://ze-software.net/release/master/guides/traffic-control/) — Configure queues and rate limits.
- [Configure a link](https://ze-software.net/release/master/guides/configuration-model/#interface-configuration) — Set interface properties and addresses.


## Feature overview

- [PPPoE Access](https://ze-software.net/release/master/features/#feature-pppoe) — Provide broadband access to subscribers on an Ethernet segment.


## Implementation evidence

- [PPPoE Access](https://ze-software.net/release/master/reference/feature-status/#feature-pppoe-access) — Check support, known limits and tests.
- [Subscriber Session Model](https://ze-software.net/release/master/reference/feature-status/#feature-subscriber-session-model) — This status and test coverage apply to the whole feature.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
