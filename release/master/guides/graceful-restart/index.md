# Graceful Restart

Graceful Restart (RFC 4724) preserves forwarding state across BGP session restarts. When a peer goes down and comes back, routes are held during the restart window instead of being immediately withdrawn, preventing traffic black-holes.
<!-- source: internal/component/bgp/plugins/gr/register.go -- bgp-gr registration, RFCs 4724/9494 -->

## Configuration

```ze
bgp {
    router-id 10.0.0.2;
    peer upstream1 {
        connection {
            remote { ip 10.0.0.1; }
            local { ip 10.0.0.2; }
        }
        session {
            asn { local 65000; remote 65001; }
            family {
                ipv4/unicast { prefix { maximum 1300000; } }
                ipv6/unicast { prefix { maximum 300000; } }
            }
            capability {
                graceful-restart {
                    short-lived { restart-time 120; }
                }
            }
        }
        filter {
            import { final accept; }
            export { final deny; }
        }
    }
}
```

`upstream1` is an external peer. RFC 8212 rejects every route in a direction that
has no explicit policy, so without the `filter` block there would be no routes to
hold. This example accepts the peer's routes and announces nothing. To announce
your own prefixes, name them in an [export policy](../bgp-policy/index.md).
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

The prefix maximums leave room above a full table. On 10 October 2026 the weekly
routing table reports counted
[1,083,585 IPv4 entries](https://seclists.org/nanog/2026/Oct/13) and
[253,727 IPv6 entries](https://thyme.apnic.net/ipv6/au/2026/10/10/weekly).

### Config Reference

| Path | Type | Default | Description |
|------|------|---------|-------------|
| `graceful-restart / short-lived / restart-time` | uint16 | 120 | Seconds to hold stale routes during conventional GR (0-4095); omitting `short-lived` sends code 64 with Restart Time 0 and no family tuples |
| `graceful-restart / short-lived / family` | list (`name`) | -- | Address families code 64 names when `short-lived` is present. Absent: every family the peer carries; present: only the listed families |
| `graceful-restart / long-lived / family / stale-time` | uint32 | -- | Per-family Long-Lived Stale Time in seconds (0-16777215, mandatory per entry) advertised in code 71 |
| `graceful-restart / long-lived / family / max-stale-time` | uint32 | 86400 | Longest stale time in seconds (0-16777215) Ze accepts from the peer for this family. See [Limit the stale time a peer asks for](#limit-the-stale-time-a-peer-asks-for) |
| `graceful-restart / end-of-rib-wait` | uint16 | 360 | How long in seconds (1-4095) Ze keeps the stale routes of a peer that is back and has not sent its End-of-RIB. See [Limit the wait for End-of-RIB](#limit-the-wait-for-end-of-rib) |
| `graceful-restart / forwarding-state-always` | leaf-list of address families | none | Address families whose Forwarding State bit Ze always sets. Only for a router that forwards no traffic for them. See [Always claim preserved forwarding](#always-claim-preserved-forwarding) |
| `session / advertise-llgr-stale` | `enable` or `disable` | none stated, treated as `disable` | Send long-lived stale routes to an internal neighbor that did not advertise LLGR (RFC 9494 Section 4.6). It is a leaf of `session`, on a peer or a group, and the peer's value wins. See [Stale routes toward a neighbor without LLGR](#stale-routes-toward-a-neighbor-without-llgr) |
<!-- source: internal/component/bgp/plugins/gr/yang/ -- ze-graceful-restart YANG schema -->

After a restart, Ze waits for the End-of-RIB of its peers before it selects routes
and advertises them. Its own End-of-RIB makes helpers drop the routes Ze has not
relearned, so it must not come too early. You configure nothing for this: in each
network instance where a peer has graceful restart, Ze waits for 120 seconds at
most. A peer that stays down makes Ze wait for all of that time, unless you
remove it or shut it down: Ze does not wait for a peer that `shutdown` keeps
down. A network instance that you remove and add again during the wait goes on
with the rest of it. To change the limit, set
[`bgp update-delay max-delay`](../configuration-model/index.md#startup-convergence-hold-update-delay).
A value there also applies to a first start, and `max-delay 0` turns the wait off.
Set a lower value when a neighbor keeps the old routes of Ze for less time than that.

Ze cannot know which members of a dynamic group will come. It waits for one that is up,
when that member has graceful restart and did not restart itself, until it has sent its
End-of-RIB or its session ends. The same holds for a peer that a commit adds during the
wait. A router that has dynamic groups alone always waits for the whole limit. FlowSpec
rules wait as routes do: Ze installs none of a family before the wait for that family ends.
<!-- source: internal/component/bgp/plugins/rib/selection_deferral.go -- onPeerNegotiated, onPeerDown -->
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_validation.go -- reconcileFlowSpecs -->
<!-- test: internal/component/bgp/plugins/rib/rfc4724_deferral_member_test.go TestDynamicMemberUpDuringTheWaitIsWaitedFor, TestDynamicGroupsAloneWaitForTheBound -->
<!-- test: internal/component/bgp/plugins/rib/rfc4724_flowspec_deferral_test.go TestFlowSpecRuleIsNotPublishedWhileItsFamilyIsDeferred -->

`show bgp update-delay` says whether Ze waits, and `max-delay-default` is true
when it does so for the default time. A `bus` block that keeps `bgp:deferral-bound`
from `bgp-rib` makes `bgp-rib` select routes at once. So does a restart of `bgp-rib`
alone while Ze waits. In both cases Ze still advertises nothing before its wait
ends.

The wait ends when the peers are done, or at the limit, and Ze has selected its
routes. Its End-of-RIB then follows the selected routes. When `bgp-rib` was told of
the wait and does not report the selection, for example because it restarted, Ze
advertises 30 seconds after the longest `max-delay` of all network instances. It
logs `doctor-bgp-selection-not-reported`, and `show bgp update-delay` gives the
reason `selection-not-reported`.
<!-- source: internal/component/bgp/reactor/register_doctor_selection.go -- warnSelectionNotReported -->
<!-- source: internal/component/bgp/reactor/deferral_bound.go -- DeferralBound, deferAtStart -->
<!-- source: internal/component/bgp/reactor/update_delay.go -- updateDelayHold, Peer.startInitialRoutes -->
<!-- source: internal/component/bgp/plugins/rib/selection_deferral.go -- selectionDeferral.arm -->

Until Ze has sent its End-of-RIB for a family, it may not start a refresh of that
family toward a neighbor with Enhanced Route Refresh (RFC 7313 Section 4). When
the neighbor asks for one earlier, or you run `clear bgp rib out`, Ze postpones
the refresh and sends all of it after the End-of-RIB. The command lists the
family under `postponed`. For a peer whose routes `bgp-rib` selects, it only queues the
refresh and lists nothing: the refresh waits in the same way. The request of a neighbor is also kept when it comes while
Ze waits after a restart and has sent the neighbor nothing yet. With
`behavior { manual-eor true; }` the wait lasts
until the End-of-RIB is requested. Only the refresh waits: new routes and withdrawals
still leave, and neither a commit nor the removal of stale routes waits for it.

With or without graceful restart, a refresh toward such a neighbor also waits until
`bgp-rib` has recorded the routes that Ze sent before it. This holds at any time in a
session. The neighbor would otherwise drop the missing routes at the end of the refresh.
When a record is still missing 10 seconds after the start marker (BoRR), Ze sends the
routes it has and no end marker (EoRR), and logs it. The neighbor then keeps the routes
that it was not sent again. Ze sends the whole refresh again when the record arrives.
At the start of a session, `clear bgp rib out-excluding-owner` does not wait: it fails,
and its error names the command that does.

After a restart of the `bgp-rib` process alone, `bgp-rib` does not know the routes that Ze
itself announced on the sessions that stayed up. A refresh can then make such a neighbor
drop these routes, until Ze sends them again or the session restarts. This is a known
defect.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_barrier.go -- eventsSettledLocked, outputSettledLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_postponed.go -- postponeUnfinished -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- requestLocalRefresh -->
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_sent_order.go -- oweRefreshLocked, startOwedRefreshesLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_first.go -- endUnrecordedRefresh -->
<!-- source: internal/component/bgp/reactor/refresh_postponed.go -- answerPostponedRefreshes -->

## How It Works

### What Ze Advertises

The code-64 capability Ze sends carries the Restart Time, then one
`<AFI, SAFI, Flags>` tuple for each address family the peer carries. A peer
configured for `ipv4/unicast` and `ipv6/unicast` with the default restart time
receives `0078 00010100 00020100`. The family list defaults to the peer's own
`family` configuration (narrowed when `short-lived / family` is written);
code 71 (LLGR) is configured separately under `long-lived / family`. RFC 9494
Section 4.2 reads a family that code 64 omits as a Restart Time of zero.

A tuple tells the peer that Ze can preserve that family across a restart, and
what Ze keeps is the RIB plugin's copy of the routes, which it sends again once
the session is back. RFC 4724 Section 4: "A BGP speaker MAY advertise the
Graceful Restart Capability for an address family to its peer if it has the
ability to preserve its forwarding state for the address family when BGP
restarts." So code 64 lists a family only when the RIB plugin can store it,
which is when an NLRI splitter frames that family. `bgp-gr` always loads
`bgp-rib`, and every family compiled into Ze has a splitter, so the check
removes nothing from a stock build. A family an external plugin registers at
runtime with no splitter is left out, and Ze logs a warning naming the peer and
the family. When no family is left, Ze still sends the capability, with no
tuple.

The `graceful-restart short-lived family` list narrows code 64 alone.
To advertise only IPv6 in code 64, replace the `capability` block inside
the peer's `session` above with this one.

```ze-routing-capability
capability {
    graceful-restart {
        short-lived {
            restart-time 120;
            family {
                ipv6/unicast
            }
        }
    }
}
```

That peer receives `0078 00020100`, whatever else its `family` configuration
carries. Omitting `short-lived` altogether (writing `graceful-restart;`,
`graceful-restart enable;` or `graceful-restart { }`, or
configuring only `long-lived { ... }`) makes Ze send code 64 with Restart Time
0 and no address family tuple (`0000`), which RFC 4724 Section 3 reads as a
speaker that runs the Receiving Speaker procedures and preserves nothing of its
own, and RFC 9494 Section 4.1 uses to skip the conventional GR phase. Writing
`short-lived` with no `family` list is the default for conventional GR, naming
every family the peer carries. The list only narrows: a family the RIB plugin
cannot store is left out with the same warning, never added. `short-lived;` is
the short form of that default.

`graceful-restart` also takes the other capability modes as a word. `disable` sends
no code 64, which also turns off what the group of the peer configures. `require`
sends code 64 and refuses a peer that does not send it. `refuse` sends none and
refuses a peer that does. Ze refuses any other word.
<!-- source: internal/component/bgp/plugins/gr/gr_statement.go -- readGRStatements -->
<!-- source: internal/component/bgp/reactor/config_capabilities.go -- parseGracefulRestartWord -->
<!-- test: internal/component/bgp/plugins/gr/gr_statement_test.go TestGracefulRestartStatementWrittenAsAWord -->

A family under `short-lived family` or `long-lived family` that the peer's own
`family` list does not carry is refused, because RFC 4724 Section 3 and RFC
9494 Section 3.1 scope a tuple to routes "advertised with the same AFI and
SAFI" and the session carries none of them. Ze names the family in the error.
Ze checks the family list when you run `ze config validate <file>`, when
you commit in the configuration editor and when the daemon starts.

The families the peer carries include the ones it inherits from its group, and
exclude any entry written `mode disable`. Both are what the session really
negotiates.

Omitting `short-lived` while configuring `long-lived` is how an operator asks
for LLGR with no conventional GR phase. RFC 9494 Section 4.1: "the conventional
GR phase can be skipped by omitting all AFIs/SAFIs from the GR Capability,
advertising a Restart Time of zero, or both". `short-lived family` and
`long-lived family` govern code 64 and code 71 independently.

### The Two Bits Ze Sets at Connection Time

The payload above is built when the configuration is loaded, so it carries what
the operator configured and nothing about a restart. Two bits say what happened
to Ze, and both are written on the way to the OPEN. One case differs: for a family
under [`forwarding-state-always`](#always-claim-preserved-forwarding) the payload
already has the Forwarding State bit, and what this section says of that bit does not
apply to it.

The Restart State bit says Ze has restarted. Ze sets it at every start of a
router whose BGP ran with graceful restart before, whatever ended that run: `ze
request restart`, `ze signal restart`, a reboot, `ze request shutdown`, `SIGTERM`
(`systemctl stop`), a crash, a kill or a power loss. The Restart Time does not
matter, and no time limits the bit. Each peer with graceful restart gets it in
every OPEN until its session is Established again. An OPEN after that, in the
same run, has the bit clear, because Ze did not restart in between.

The bit is clear at the first start with graceful restart, and at a start on a
database that came from a backup or from another router. A daemon with no
database on disk cannot remember its last run, so its bit is always clear at the
start.

A peer that restarts at the same time as Ze does not wait for the End-of-RIB of
Ze when the bit is set (RFC 4724 Section 3).

The Forwarding State bit of an address family says the routes of that family
were still being forwarded while Ze was down. Ze decides it for each family, and
for each network instance on its own. The bit is 1 only when all of these hold:

1. The restart was a planned one (`ze request restart`, `ze signal restart`), and Ze
   is back before the peers gave up its old routes: within the Restart Time and the
   `stale-time` after it.
2. The kernel is still the same boot, and Ze could record its routes at the stop and
   read them back. After a reboot the bit is 0, because the kernel starts with no
   route. Ze records nothing when you restart it again before it has selected its
   routes after the restart before, because it does not know yet which ones are
   missing.
3. Every plugin that writes routes of this family to a forwarding plane tells Ze that it
   keeps them over a restart. The kernel FIB says so for IPv4 and IPv6 unicast, plain and
   labeled (`ipv4/mpls-label`, `ipv6/mpls-label`). With Ze as the next hop, the default
   towards an external peer, labeled traffic sent to Ze is lost, before and after a
   restart alike ([MPLS](../mpls/index.md), "Ze as the next hop"). The VPP
   FIB writes the same families and does not say so, because Ze does not check which routes
   VPP kept. The bit is therefore 0 wherever the VPP FIB runs, also beside the kernel FIB.
   For FlowSpec, EVPN and VPN families the bit is always 0. This has to hold for the
   plugins that ran at the stop, and for the ones that the new start loads. When Ze
   loaded the FIB plugin itself, a commit that changes `interface { backend }` does not
   replace it, so the plugin of the new backend runs only after the restart. The bit is 0
   after that restart when one of the two is the VPP FIB. One case is not covered. Ze ran
   the VPP FIB beside the kernel FIB, and the new start has the kernel backend and the
   kernel FIB alone, after a full restore or an edit of the file while Ze was down. The
   bit is then 1, although the traffic of the peers went through VPP and Ze did not check
   the routes there. Ze cannot see a program
   outside its own plugins that writes routes to a forwarding plane, such as one that an
   `external` endpoint runs: the bit then rests on the FIB plugins of Ze alone. When such
   a program has the name of a FIB plugin of Ze, such as `endpoint fib-kernel`, Ze loads
   no FIB plugin for your route protocols, and the bit is 0.
4. The kernel still holds every recorded route of the family. One lost route, for
   example one that another program deleted, clears the bit for its family in its
   network instance. Plain and labeled unicast of one address family use one table, so a
   lost route clears the bit of both. The bit is also 0 in a network instance whose VRF
   device was made again since Ze stopped, by the start or by a later commit.
5. Ze still waits with the route selection of the family. When that ends, the routes
   that no peer sent again are removed, so a session that opens later gets 0. One
   family can end before another. When the end of plain unicast removes a route, the bit
   of labeled unicast is 0 from then on too, and the reverse. With `max-delay 0` there is
   no wait, and the bit is always 0.

| The configuration | The bit for IPv4 and IPv6 unicast, plain and labeled, after `ze request restart` |
|-------------------|----------------------------------------------------------------------------------|
| `fib { kernel { } }` | 1 |
| No `fib` block, with static routes, OSPF, IS-IS, LDP, RSVP-TE or BGP EPE | 1: Ze loads the kernel FIB itself, so you need no block. With `interface { backend vpp; }` it loads the VPP FIB, and the bit is 0 |
| `fib { kernel { flush-on-stop true; } }` | 0 |
| `fib { vpp { } }` | 0: Ze does not check which routes VPP kept |
| `fib { kernel { } vpp { } }` | 0: the traffic of the peers goes through VPP. The kernel routes are for the router's own traffic, and Ze still keeps those |
| `fib { dummy { } }` | 0 |
| No `fib` block, and BGP as the only protocol | 0: Ze installs no route in the kernel |

On a router with VPP, what happens to the routes in VPP depends on who runs VPP
([how Ze starts VPP](../vpp/index.md#how-ze-starts-vpp-exec-vs-systemd)):

| VPP runs | While Ze restarts |
|----------|-------------------|
| In its systemd unit | After `ze request restart`, VPP keeps running and forwards by the routes it has, until BGP has chosen its routes again ([The Routes Ze Keeps While It Restarts](#the-routes-ze-keeps-while-it-restarts)). Ze does not check them against the ones it installed, so the bit is 0. The peers drop the routes of Ze when the session is back, also the ones that VPP still forwards, until Ze sends them again |
| As a child of Ze: on the appliance, in a container, on a host without systemd | VPP stops with Ze, and its routes are gone |
<!-- source: internal/component/vpp/lifecycle.go -- stopAndCleanupActive, startSystemdVPPInstance, startExecVPPInstance -->
<!-- source: internal/plugins/fib/vpp/register.go -- init, runFibVPPWithOpeners -->

After a planned restart Ze logs once, for each family with a clear bit, which
condition did not hold (`ze.log.bgp.gr` at level `info`). It does so when it opens the
first session with a peer after the restart, while the time of condition 1 runs. A
session that is lost and opened again later logs nothing. For a lost route the line
gives the number of them and one example. When a plugin beside the kernel FIB does not
say that it keeps the family, the line names it, for example `fib-vpp`. A clear bit needs no action: Ze sends the routes
again.

The bit decides what the peer does the moment Ze comes back. RFC 4724 Section
4.2: if it "is not set in the newly received Graceful Restart Capability ...
then the Receiving Speaker MUST immediately remove all the stale routes from the
peer that it is retaining for that address family". So a peer holds Ze's routes
while the session is down either way, and a clear bit makes it drop them at
re-establishment rather than waiting for Ze to re-advertise.
<!-- source: internal/component/bgp/plugins/gr/gr_capability.go -- parseGRCapValue, extractGRCapabilities -->
<!-- source: internal/component/bgp/reactor/peer_gr_flags.go -- restartFlagsFor, forwardingStateKept, logForwardingStateClear -->
<!-- source: internal/component/bgp/reactor/deferral_bound.go -- SelectsAfterRestart -->
<!-- source: internal/component/bgp/retainedroutes/start.go -- StaleState -->
<!-- test: internal/component/bgp/config/retained_routes_test.go TestSecondRestartDuringSelectionWritesNoRecord -->
<!-- test: internal/component/bgp/reactor/forwarding_state_test.go TestForwardingStateClearIsLoggedForTheRestartAlone, TestInstanceThatChangesTableLosesItsRestartGrant -->
<!-- source: internal/component/config/fib_writers.go -- FIBWritersThatWillRun -->
<!-- source: internal/component/bgp/retainedroutes/record.go -- runningFIBWriters -->
<!-- test: internal/component/bgp/config/retained_routes_test.go TestStopRecordsWhatTheRunningWritersHold -->
<!-- source: internal/component/plugin/registry/forwarding_held.go -- PreservedFamilies, WritersLosingFamily -->
<!-- test: internal/component/bgp/reactor/forwarding_state_test.go TestForwardingStateBitNeedsRecordOfThisBoot, TestForwardingStateBitPerFamily, TestForwardingStateBitNeedsEveryWriterOfTheFamily, TestForwardingStateBitOfLabeledUnicast -->
<!-- source: internal/component/bgp/reactor/restart_start.go -- RestartingStart, owesRestartState, endRestartState -->
<!-- source: internal/component/bgp/grmarker/grmarker.go -- SetRBit, SetFBit -->
<!-- test: internal/component/bgp/reactor/restart_state_bit_test.go TestRestartStateBitEndsAtFirstEstablished -->
<!-- test: internal/component/bgp/config/restarting_start_test.go TestCutOffRunMakesARestartingStart, TestRestartStateBitOwedWithoutRestartTime -->
<!-- source: internal/plugins/fib/kernel/register.go -- preservesForwardingState -->

These two bits belong to code 64. The LLGR capability, code 71, has an F bit of
its own for each family. It follows the same conditions, so a family listed in both
capabilities has the same bit in both, and a first start sends 0 in both.

With `long-lived` alone, code 64 lists no family. What the peer then keeps depends on
its software:

- FRR 10.7.1 keeps none of Ze's routes when the session is lost.
- BIRD 3.4.1 keeps Ze's long-lived routes while Ze is down, and drops them when Ze is
  back, whatever the bit of code 71 says. RFC 4724 Section 4.2 requires a peer to drop
  the routes of a family that the new code 64 does not list.
- A peer that runs Ze does the same as BIRD, when it has the family under `long-lived` too.

To have any of them keep the routes until Ze has sent them again, write `short-lived`
with a Restart Time of zero beside `long-lived`. FRR also needs
`bgp long-lived-graceful-restart stale-time` in its own configuration: its default is 0,
and it then keeps no long-lived route. A Restart Time of zero also skips the conventional
period:
<!-- source: docs/architecture/testing/interop.md -- Facts -->
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- onSessionDownPlan, reconnectKeepsFamily -->
<!-- test: internal/component/bgp/plugins/gr/rfc9494_omitted_gr_family_test.go TestLLGROmittedGRFamilyRetainsRealRIB -->

```ze-routing-capability
capability {
    graceful-restart {
        short-lived {
            restart-time 0;
        }
        long-lived {
            family {
                ipv4/unicast 3600
            }
        }
    }
}
```
<!-- source: internal/component/bgp/plugins/gr/gr_llgr.go -- parseLLGRCapValueWithOmissionsInInstance -->
<!-- test: internal/component/bgp/plugins/gr/llgr_configured_flag_test.go TestLLGRConfiguredValueCarriesFClear -->
<!-- source: internal/component/bgp/grmarker/grmarker.go -- SetFBit -->

When the running configuration enables BGP graceful restart, Ze reserves a
private record beside the database. The record says that BGP ran with graceful
restart here, which sets the Restart State bit at the next start. A restart,
reboot or full-data restore also records its window before the command succeeds,
when a peer declares graceful restart. That window is the longest Restart Time and
`stale-time` together that Ze advertises to one peer for one family. The next start
uses that permission once, and only an unexpired one can set the Forwarding State bit.

A backup carries no permission to claim a restart. Ze ignores the old
`meta/bgp/gr-marker` value in a database or backup created by an older version.
A full restore can use the permission the receiving daemon recorded for that
particular replacement.

If reservation fails, `ze show doctor` reports `doctor-bgp-gr-marker`.
A failed marker preparation rejects the command and keeps the current BGP
sessions running. If startup cannot read the local marker, the Restart State and
Forwarding State bits stay clear. If it read the marker and could not save that it
was used, the restart is known: the Restart State bit is set and the Forwarding
State bit stays clear. In both cases the Forwarding State bit of a family under
`forwarding-state-always` is still set. Read the startup
failure with `ze show errors`. Correct the reported filesystem problem, such
as denied directory access or insufficient space. A new accepted Graceful
Restart declaration retries the reservation. For an active reservation
failure, doctor gives the command for the configured endpoint, for example
`ze request plugin restart gr` for the `gr` endpoint above. After the
reservation succeeds, repeat the original restart, reboot or restore command.
<!-- source: internal/component/bgp/config/register.go -- reserveGRMarker, prepareGRMarker -->
<!-- source: internal/component/bgp/config/loader.go -- readGRMarker, applyRestartStart -->
<!-- source: internal/component/bgp/retainedroutes/report.go -- ReportMarkerFailure, ReportRoutesFailure -->
<!-- source: internal/component/config/storage/restart_marker.go -- RestartMarkerFor, PrepareRestartMarkerTables, ConsumeRestartMarkerTables -->
<!-- test: internal/component/bgp/config/gr_marker_reservation_test.go TestBGPStartupRequiresLocalRestartPermission -->
<!-- test: internal/component/bgp/config/gr_marker_doctor_test.go TestBGPGRMarkerStartupReportsStorageFailure -->

### Always Claim Preserved Forwarding

A route reflector that forwards no traffic has no forwarding state to lose, yet by the
rule above its Forwarding State bit is 0 after a restart, and its peers drop its routes.
`forwarding-state-always` names the address families for which Ze sets the bit in every
OPEN, at a first start and after a crash too:

```ze-routing-capability
capability {
    graceful-restart {
        short-lived {
            restart-time 120;
        }
        long-lived {
            family {
                ipv4/unicast 3600
                ipv6/unicast 3600
            }
        }
        forwarding-state-always [ ipv4/unicast ipv6/unicast ];
    }
}
```

Set it only on a router that forwards nothing for the family. RFC 9494 Section 5 allows
it for "control-plane-only entities, such as dedicated route reflectors". On a router
that forwards, the peers send traffic after a crash or a reboot to routes the router no
longer has, until Ze has sent its End-of-RIB.

| Point | What Ze does |
|-------|--------------|
| Which capability | The bit is set in code 64 and in code 71, wherever that capability lists the family. The setting adds no family to either |
| Which session | The peer's `graceful-restart` block replaces the one of its group, this setting included |
| The Restart State bit | Does not change |
| A restart record that Ze cannot read | The Restart State bit stays clear, and the Forwarding State bit is still 1 |
| A family the session does not carry, or that neither capability lists | Ze refuses the configuration in `ze config validate`, at commit and at start, and names the peer and the family |

Two things decide how long the peers keep the routes:

- They drop what Ze has not sent again when its End-of-RIB arrives. Ze waits for the
  End-of-RIB of its own peers first, after a crash as after a planned restart. With
  `bgp update-delay max-delay 0` it does not wait. Its End-of-RIB can then come too
  early, and the peers drop the routes.
- With `long-lived` alone, code 64 lists no family, whatever code 71 says. FRR then keeps
  no route from the loss of the session on, and BIRD and Ze drop them when the session is
  back. Write `short-lived` beside it.

`ze doctor` reports `doctor-bgp-gr-forwarding-state-always` when the kernel FIB or the VPP
FIB runs and a family under the setting is IPv4 or IPv6 unicast, plain or labeled
(`ipv4/mpls-label`). That includes a router with no `fib` block whose static routes, OSPF,
IS-IS, LDP, RSVP-TE or BGP EPE make Ze load one of the two. The remedy depends on the
router:

| The router | What to write |
|------------|---------------|
| Forwards traffic for the family | Take the family off `forwarding-state-always` |
| Forwards nothing, and needs no route of Ze in its kernel or in VPP | `fib { dummy { } }`, in place of every other `fib` block. Without a `fib` block Ze can load the kernel FIB or the VPP FIB again |
| Forwards nothing for BGP, and needs other routes there, such as OSPF routes to reach its peers | `rib { fib-withhold [ bgp ] }` |

Ze gives no warning for a router that forwards through P4, by FlowSpec rules, or by
another program that reads its routes. A FIB given with `--plugin` counts as a written one.
Offline, `ze doctor` and `ze config validate` count only the `--plugin` of their own command
line, so give them the one the daemon has.
<!-- source: internal/component/bgp/plugins/gr/gr_forwarding_always.go -- forwardStateFlags, refuseUnofferedForwardingAlways -->
<!-- source: internal/component/bgp/plugins/gr/doctor_forwarding_always.go -- checkForwardingAlways -->
<!-- test: internal/component/bgp/plugins/gr/gr_forwarding_always_test.go TestForwardingStateAlwaysSetsBothCapabilities, TestForwardingStateAlwaysRefusesUnofferedFamily -->
<!-- test: internal/component/bgp/plugins/gr/doctor_forwarding_always_test.go TestDoctorForwardingStateAlwaysOnForwardingRouter -->

### The Routes Ze Keeps While It Restarts

A planned restart (`ze request restart`) leaves the BGP routes in the kernel when the
kernel FIB runs and keeps them. It runs with `fib { kernel { } }`, also beside
`fib { vpp { } }`, and without a `fib` block when Ze loads it for another protocol.

Ze also records which routes those are, when it offers graceful restart to at least one
peer with a `restart-time` or a long-lived `stale-time` above zero. One such peer is
enough, in any network instance. The record then holds the IPv4 and IPv6 unicast routes
that BGP has chosen and the kernel holds, from every peer and in every network instance,
whatever the other peers negotiated. The next start puts them back before OSPF, IS-IS or
a static route can take their place, so the kernel keeps the BGP route of a prefix until
BGP has chosen again. It does so only while the longest `restart-time` and `stale-time`
together still run.

With no such peer, `ze request restart` works and gives no warning, but the next start
puts no BGP route back:

| The configuration | What you see after `ze request restart` |
|-------------------|-----------------------------------------|
| No peer has `graceful-restart`, and no `max-delay` is written | OSPF, IS-IS or a static route can replace a BGP route at once. The kernel FIB removes the old routes that nobody has announced again: 30 seconds after its start by default (`fib kernel sweep-delay`), or later when Ze needs longer to pass on its routes |
| Peers have `graceful-restart`, and all their times are zero | OSPF, IS-IS or a static route can replace a BGP route until BGP has chosen. The other old routes stay in the kernel until then |
<!-- source: internal/component/bgp/config/register.go -- prepareGRMarker, grRestartTables, recordRunningRoutes -->
<!-- source: internal/component/bgp/grmarker/grmarker.go -- RestartWindow -->
<!-- source: internal/component/bgp/retainedroutes/record.go -- Record, selectedRoutes, recordFamilies -->
<!-- source: internal/component/config/storage/restart_marker.go -- consumeRestartRecord, localDeadlines -->
<!-- source: internal/component/bgp/reactor/deferral_bound.go -- DeferralBound, declaresGracefulRestart -->
<!-- source: internal/plugins/fib/kernel/yang/ze-fib-conf.yang -- sweep-delay leaf -->

When you restart Ze again before BGP has chosen its routes, Ze records none, and the
start after that puts none back. OSPF, IS-IS or a static route can then replace a BGP
route until BGP has chosen.

Only a planned restart makes this record. After a crash, a kill or `SIGTERM`
(`systemctl stop`), Ze has no record of the BGP routes that it kept, and puts none back.
Until BGP has chosen its routes, an OSPF, IS-IS or static route for the same prefix can
then replace the BGP route in the forwarding plane, also with the kernel FIB. After a
planned restart with the kernel FIB that does not happen to a recorded route, because Ze
puts it back first. The next paragraph has the exceptions.
<!-- source: internal/component/bgp/config/register.go -- prepareGRMarker, recordRunningRoutes -->
<!-- source: internal/component/config/storage/restart_marker.go -- ConsumeRestartMarkerTables -->
<!-- source: internal/component/bgp/retainedroutes/start.go -- newStart, decode, putBack -->
<!-- test: internal/component/config/storage/restart_running_test.go TestConsumeLeavesRecordRunning -->

A route that is ranked better than BGP still wins at once. A route BGP does not
learn again gives way when route selection ends, or 30 seconds after the longest
wait at the latest: 150 seconds when no `max-delay` is written. Ze does not put
back a route the kernel lost while Ze was down, a route of a VRF whose device was
made again, or any route after the kernel booted again. In a network instance with
`max-delay 0`, Ze puts none back, and another protocol can replace a BGP route
during the restart.

The old kernel routes that nobody announced again go a little later than the route
selection. The kernel FIB first waits until the system RIB says that it has passed on the
routes that BGP selected, so that none of those is removed by mistake. With a large table
that can take a moment. Without an answer the old routes go 5 minutes after the selection
ended, and Ze logs a warning.

The VPP FIB removes the old routes of a VPP that kept running by the same rule, for each
network instance on its own. An instance in which BGP waits for no neighbor loses its old
routes 30 seconds after Ze has connected to VPP, or once Ze has sent VPP all its routes if
that takes longer, 5 minutes at most. While BGP waits, VPP forwards by the old routes, so
one slow neighbor does not cost the traffic of a route that comes back late. Ze
does not record the routes in VPP and does not put them back into its RIB. Until BGP has
chosen, an OSPF, IS-IS or static route for the same prefix therefore replaces the BGP
route in VPP.

That is different when the kernel FIB runs beside the VPP FIB. Ze then puts back the routes
that the kernel kept, and an OSPF, IS-IS or static route for the same prefix waits until BGP
has chosen. A VPP that kept running still has its old route. A VPP that stopped with Ze, as
on the appliance or in a container, has no route for that prefix until then: 120 seconds at
most by default.
<!-- source: internal/component/plugin/registry/forwarding_held.go -- ForwardingStateHeld -->
<!-- source: internal/component/sysrib/stale_winner.go -- retainedByKernel -->
<!-- source: internal/component/sysrib/stalesweep/schedule.go -- ReplayWait, replayComplete -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- newSweepSchedule -->
<!-- test: internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go TestVPPStaleRouteOutlivesTheSelectionDeferral, TestVPPStaleSweepIsBounded, TestVPPSweepsEachInstanceAlone -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- waitAndSweepStale -->
<!-- test: internal/plugins/fib/kernel/rfc4724_sweep_replay_test.go TestRouteRefreshedAfterTheCompletionIsNotSwept, TestUnansweredReplayIsAskedAgainAndBounded -->

Ze asks the kernel only once, at the start, which of these routes it still holds. When an
interface is set down or deleted after that, the kernel drops the routes that need it and Ze
does not notice: the prefix has no BGP route in the kernel, also when the interface comes
back, and an OSPF, IS-IS or static route that is ranked worse does not take its place. This
ends when BGP has chosen its routes, 120 seconds at most by default (`max-delay`), and until
then a session that opens can still have the Forwarding State bit at 1.
<!-- source: internal/component/bgp/retainedroutes/start.go -- judge, JudgeNamedInstances, Lost, DefaultMaxDelay -->
<!-- source: internal/component/sysrib/stale_winner.go -- retainedByKernel -->
<!-- source: internal/plugins/fib/kernel/monitor.go -- handleExternalChange -->
<!-- source: internal/plugins/fib/kernel/route_recovery.go -- recoverMissingRoutes -->
<!-- source: internal/component/bgp/reactor/peer_gr_flags.go -- forwardingStateKept -->

Ze does not keep FlowSpec filters over `ze request restart`, whichever FIB plugin runs. The
stop removes them, or the next start when you set `firewall { flush-on-shutdown false; }`.
They come back when BGP has chosen the routes of the FlowSpec family again. Until then,
traffic that they dropped passes.
<!-- source: internal/component/firewall/engine.go -- flushOnStop -->
<!-- source: internal/plugins/flowspec-firewall/engine.go -- clearStaleRules -->

The record is a file beside the database, and it needs free disk space there until the
next start. A route with one next hop takes 53 bytes for IPv4 and 77 bytes for IPv6, so
1,000,000 IPv4 and 250,000 IPv6 routes take about 72 MB. An interface name, a label or
another equal-cost next hop adds to that. `ze request restart` answers only when the file
is on the disk, and another request to stop, restart or reboot Ze waits for it. The time
and the memory that this takes with a large table have not been measured.
<!-- source: internal/component/bgp/retainedroutes/codec.go -- encodeRecord, appendPath -->
<!-- source: internal/component/config/storage/restart_routes.go -- installRestartRoutes, removeRestartRoutes -->
<!-- source: internal/component/plugin/server/daemon_restart.go -- acceptStop -->

A restart whose routes cannot be recorded or read back goes on without them.
`ze show errors` then shows `doctor-bgp-gr-marker` with the reason.
<!-- source: internal/component/bgp/retainedroutes/record.go -- Record -->
<!-- source: internal/component/bgp/retainedroutes/start.go -- BeforeStart, JudgeNamedInstances -->
<!-- source: internal/component/bgp/retainedroutes/wait.go -- deferralBounds, startWait -->
<!-- test: internal/component/bgp/config/rfc4724_prepare_test.go TestPrepareWritesRetainedRoutes -->
<!-- test: internal/component/bgp/config/retained_routes_test.go TestStartHookHandsRecordValidFact -->

### Normal Session

1. Peer session establishes, GR capability negotiated in OPEN
2. Routes received and installed in RIB normally

### Peer Restarts

1. **Peer goes down** -- unless the session ended by a NOTIFICATION, sent or received. RFC 4724 Section 4 says "the normal BGP procedures MUST be followed when the TCP session terminates due to the sending or receiving of a BGP NOTIFICATION message", so that down (reason `notification`) retains nothing. Ze never advertises the RFC 8538 N bit, so no NOTIFICATION is graceful. A session whose received UPDATEs Ze could not publish to its plugins retains nothing either: Ze ends it with a Cease (Out of Resources), and when that Cease did not reach the peer, or the session had already ended, the down carries reason `adj-rib-in-invalid`, because the routes it holds are known to be incomplete or already withdrawn. For any other down (`tcp-failure`, `local-close`) the GR plugin sends `retain-routes` with the received GR families plus exchanged LLGR families whose stale time is nonzero, after `max-stale-time` limited it
2. **RIB marks routes as stale** -- routes kept in forwarding but flagged
3. **Restart timer starts** -- countdown from `restart-time` seconds
4. **Peer reconnects** -- new session established, fresh routes received. A family whose Forwarding State bit is clear in the new OPEN, a family the new capability omits, and every family when the new OPEN carries no Graceful Restart Capability at all, are purged with `purge-stale` at once (RFC 4724 Section 4.2). When re-establishment purges every remaining retained family, the GR plugin also dispatches `release-routes` so `bgp-rib` clears its `gr-state`, safety timer, and `retainedPeers` entry immediately. When the address belongs to a dynamic group member and connects with another AS, it is another peer: the BGP engine ends the retention of the previous one before the session is established ("When the engine ends a retention" below), and closes the session if that fails
   The families kept in their Restart Time wait for their End-of-RIB from now on, for `end-of-rib-wait` at most ("Limit the wait for End-of-RIB" below). The GR plugin sends `mark-stale` for each of them, with that time, so `bgp-rib` moves its own deadline. The Restart Time plays no further part
5. **Fresh routes replace stale** -- each new route implicitly clears its stale flag
6. **End-of-RIB received** -- GR plugin sends `purge-stale` to RIB for that family. It does the same for every family still waiting when `end-of-rib-wait` ends. When another neighbor leaves at that moment and Ze is still choosing the routes that replace its own, the purge follows that choice. Ze goes on with the messages of both the returned peer and every other one meanwhile
7. **Remaining stale routes removed** -- any route not refreshed is withdrawn; once the final retained family completes End-of-RIB, the GR plugin dispatches `release-routes` across the retained original connections so `bgp-rib` clears its `gr-state`, safety timer, and `retainedPeers` entry immediately
<!-- source: internal/component/bgp/plugins/gr/gr.go -- handleStructuredState, handleEOREvent -->
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- onSessionReestablishedComplete, onEORReceivedComplete -->

The RIB retains only those families: a negotiated family with neither a GR
period nor an enabled LLGR period is removed from the received inventory as
well as withdrawn from its recorded destinations. GR supplies the explicit
`on-down` argument so RIB applies the family list before its DOWN event but
leaves nonretained-family wire withdrawals to the forwarding DOWN owner (RS);
no second retained-route inventory is kept. The operator form
`request bgp rib retain-routes <selector>` remains peer-wide. Supplying
`[family ...]` restricts it to those families and withdraws the others directly,
including when the source session is still established. The command then answers
once the neighbors were sent the withdrawals, as `request bgp rib release-routes`
and `request bgp rib delete-with-community` do. It answers an error when Ze cannot
confirm that within 30 seconds.

The GR plugin uses the internal `request bgp rib source` commands, always
with `owner <original-owner> connection <original-connection>` before the
operation's arguments. `retain-routes` takes `on-down families <afi/safi>...`;
`mark-stale` takes `restart-time <seconds> [stale-level <level>] [family <afi/safi>]`;
`purge-stale` takes an optional `family`; and `release-routes` takes nothing
further. `attach-community` and `delete-with-community` take both `family` and
`community <eight-hex-digits>`. Attaching LLGR_STALE (`ffff0006`) also raises
the stale routes to stale level 2, which makes them least preferred. Attaching
any other community leaves their stale level as it was. `mark-stale` and
`attach-community` also change a route that export policy withdrew from a
neighbor and Ze keeps to restore there, so a restore sends it as stale as the
copies other neighbors hold. These commands match
received source references and sent provenance, so an old connection's cleanup
cannot touch a new physical connection or a different configured Peer at the same address. When a stale
route or one of its sent or withdrawn copies cannot take the community, `attach-community`
still decorates the others, then answers an error that counts the routes left
without it and names `request bgp rib source purge-stale` for that connection
and family as the fix. The GR plugin reports that error under
`doctor-bgp-gr-rib-command-failed`.
<!-- source: internal/component/bgp/plugins/rib/rib_commands_community.go -- isLLGRStaleCommunity -->

`retain-routes`, `purge-stale`, `release-routes`, `delete-with-community` and `readvertise` run after
the UPDATEs that already wait for `bgp-rib`. A route that the peer announced just
before its session was lost is therefore retained, and a route that it sent again just
before its End-of-RIB stays. The wait and the command have 30 seconds together.

When `bgp-rib` refuses `retain-routes`, or that time ends, nothing is retained. The GR
plugin then drops the restart of that peer, and `bgp-rr` and `bgp-rs` treat the loss as
an ordinary one. The refusal is reported under `doctor-bgp-gr-rib-command-failed`.
<!-- source: internal/component/bgp/plugins/rib/rib_source_commands.go -- sourceCommandDecls -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- retainPeerFamilies, dropRefusedRetention -->
<!-- test: internal/component/bgp/reactor/rfc4724_down_queued_update_test.go TestDownRetainsAQueuedRouteForAnOrdinaryClient -->
<!-- test: internal/component/bgp/plugins/gr/refused_retention_test.go TestRefusedRetainPublishesEmptyVerdict -->

Retention uses the existing active GR state and original source leases. Family
cleanup can empty that cycle before LLGR's next operation; its active state
remains until explicit release, safety expiry or replacement by a new current
cycle. A replacement keeps, as earlier connections of the new cycle, the
connections of the old one that still own a route. This happens when a peer in
its LLGR period reconnects and drops again before End-of-RIB. The
`retain-routes` answer lists them under `earlier-connections`, as decimal
strings, and the list is empty for a first restart. An earlier connection
stays addressable by its own `owner` and `connection` until it is released,
even after a family purge has removed its last route. There is no
completed-source ledger. Cleanup joins captured selected
output and original lease releases before answering; a refused join reports the
unfinished work. The public peer-wide commands below retain their operator
scope.
<!-- source: internal/component/bgp/plugins/rib/rib_source_commands.go -- ribSourceCommands, retainPhysicalSourceCommand, markPhysicalSourceCommand -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_mutation.go -- removePhysicalSource, expirePhysicalSource, retainPhysicalStateLocked, earlierRetainedLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_commands.go -- retainedSourceAnswer -->

Likewise, `request bgp rib mark-stale <peer> <restart-time> [level [family]]`
remains peer-wide when the family is omitted. GR supplies the particular
family when raising routes to LLGR level 2, so entering LLGR for one family
does not raise another family's level.

#### Another neighbor withdraws the same prefix

A client of `bgp-rs` or `bgp-rr` can hold the route of one neighbor while Ze
retains the same prefix from a neighbor that is restarting. When the first
neighbor withdraws the prefix or leaves, Ze chooses the next route among all the
routes it holds, the retained ones included. The client receives the retained
route and keeps the prefix. When the retention ends and no other route is left,
the client receives the withdrawal.

Two cases send the client a withdrawal although Ze retained a route:

- `bgp-rib` stops. Ze then withdraws every retained route from the clients,
  because nothing could remove such a route later.
- A plugin did not finish handling the end of the restarting neighbor's session.
  Ze then cannot know whether the retained routes carry their marks, and sends
  none of them.

An export filter with `on-error reject` that gives no answer refuses the route it
was asked about. Ze tries the next route, and withdraws the prefix when none is
left. The client's session stays up. The prefix stays missing at that client until
it next changes, also when the filter answers again. `ze doctor` names the filter
under `doctor-bgp-filter-failing`. Ze waits at most about 5 seconds for such
filters each time it chooses for a client.
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- queueRecoveryOutcome -->
<!-- source: internal/component/bgp/reactor/retained_cleanup.go -- retireRetainedAtProcessEnd -->
<!-- source: internal/component/bgp/reactor/filter_allowance.go -- filterAllowance -->

#### A neighbor changes a route and is lost at once

A neighbor can change a route and lose its session before Ze has sent the change to
every client, for example to one that reads slowly. Ze retains the changed route. For
a client of `bgp-rs` or `bgp-rr` that still holds the earlier version:

| Client | What happens |
|--------|--------------|
| Without ADD-PATH | It is sent the retained route, once every plugin has handled the loss. It is sent another neighbor's route when that one is better, or the withdrawal when export policy permits none |
| With ADD-PATH | It keeps the path as it was sent, with the earlier attributes, also when the long-lived period starts. That lasts until the neighbor is back and announces or withdraws the route, or until the retention ends |

When the retention ends and the neighbor did not send the route again, the client
loses it, whichever version it was sent.
<!-- source: internal/component/bgp/reactor/ended_source_withdrawal.go -- endedWithdrawals -->
<!-- source: internal/component/bgp/plugins/rib/rib_sent_lifecycle.go -- removedReceivedPaths.ended -->
<!-- test: internal/component/bgp/reactor/refused_forward_retained_test.go TestChangeRefusedAtTheLossReachesTheClient -->
<!-- test: internal/component/bgp/reactor/ended_source_replaced_test.go TestReplacedRouteStaysAtAnAddPathClient, TestRouteSentAgainBeforeTheNextLossStays -->

### Restart Timer Expiry

Without LLGR, Ze releases the peer's retained routes when the received
`restart-time` expires. Expiry runs only after the session-down retention and
stale marking finish. That processing time counts toward the restart deadline.
A zero Restart Time therefore releases routes before the DOWN handler returns,
rather than leaving an observable GR retention window.
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- onSessionDownDeferred, startRestartTimer, handleTimerExpired -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- handleStructuredState, handleStateEvent, onTimerExpired, releaseRoutes -->

### Limit the wait for End-of-RIB

A peer that restarted can need minutes before it advertises again: it first waits for
its own peers (RFC 4724 Section 4.1). Ze keeps its stale routes meanwhile, until the
peer sends the End-of-RIB marker of the family. `end-of-rib-wait` limits that time for
a peer that never sends the marker. It counts from the return of the session, and is
360 seconds when not set. This block waits 10 minutes:

```ze-routing-capability
capability {
    graceful-restart {
        short-lived {
            restart-time 120;
        }
        end-of-rib-wait 600;
    }
}
```

| A peer that announced a Restart Time of 120 seconds | Its stale routes |
|-----------------------------------------------------|------------------|
| Does not come back | Go 120 seconds after the loss, or enter their long-lived period |
| Is back after 20 seconds and sends End-of-RIB 135 seconds after the loss | Stay until the End-of-RIB. The ones it did not send again go then |
| Is back after 20 seconds and never sends End-of-RIB | The ones it did not send again go 600 seconds after the return, 360 without the setting |
| Is back and is lost again before its End-of-RIB | Go at the second loss. The routes of the second session start a new Restart Time |

When the time ends, Ze logs the peer and the families at level `info`. Raise the value
for a peer that takes longer to send its table.

A family in its long-lived period does not use this setting. Its own timer goes on
after the return (RFC 9494 Section 4.2).

The setting is a limit on what Ze keeps, and the peer does not see it. It also applies
to a peer whose block has no `short-lived`, and the default applies to a peer with no
`graceful-restart` block. A container on a peer replaces the one on its group. A commit
that changes the value does not change a wait that runs: it applies when the session
next returns.
<!-- source: internal/component/bgp/plugins/gr/gr_end_of_rib_wait.go -- awaitEndOfRIB, handleEndOfRIBWaitEnded, removeUnansweredFamilies, endOfRIBWaitOf -->
<!-- test: internal/component/bgp/plugins/gr/rfc4724_end_of_rib_wait_test.go TestEndOfRIBWaitEndsStaleRoutesAfterReturn -->

### Fail-Safe

For a nonzero Restart Time, the RIB also starts a safety timer at
`restart-time + 5s`. This margin leaves the GR plugin time to finish its work.
When the peer is back, the GR plugin gives the RIB a new deadline for each family
still in its Restart Time: `end-of-rib-wait` plus five seconds, counted from the
return. If the GR plugin stops then, the RIB removes the routes that are still stale at
that deadline.
With a zero Restart Time the GR plugin releases routes immediately or enters
the negotiated LLGR period. If it stops partway through, the RIB drops any
routes the plugin left fresh on the lost connection as it processes DOWN.
Routes marked stale with zero Restart Time and still awaiting an LLGR
deadline expire five seconds after that mark.

When a family enters its LLGR period, the GR plugin gives the RIB the remaining
monotonic duration of that family's timer (`long-lived-remaining`), which the
RIB anchors to its own monotonic clock. If the plugin stops, the RIB still
removes the family's stale routes at that deadline, including those of earlier
connections. A second restart leaves this deadline unchanged, even if the
plugin stops between retaining the new connection and marking its routes. A
blocked withdrawal cannot extend another family's deadline. Other families
still in conventional Graceful Restart keep their own safety timers. The five
seconds after the last deadline allow the plugin to finish releasing the cycle.

A purge is refused when `bgp-rib` does not handle its queued UPDATEs within 30 seconds.
`bgp-gr` then asks again ("A plugin does not finish a removal" below). These safety timers
end the stale routes when `bgp-gr` stops meanwhile.
<!-- source: internal/component/bgp/plugins/gr/gr_consecutive.go -- markLLGRStale -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_commands.go -- markPhysicalSourceCommand -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- markStaleCommand, grTimerMargin -->
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- onSessionDownDeferred, startRestartTimer -->

#### A plugin does not finish a removal

Before `bgp-rib` removes routes of a lost session, every other plugin that holds copies
of them must drop its own and finish what it already sends. A plugin can refuse, for
example `bgp-rs` while one client reads slowly. `bgp-rib` can refuse too, for example
when it does not handle its queued UPDATEs within 30 seconds. The routes then stay for
the moment, and `ze show errors` has `doctor-bgp-gr-rib-command-failed`. You need not
repeat anything:

- `bgp-gr` asks again after 1 second. The pause doubles while a plugin refuses, up to
  30 seconds. One try can take 30 seconds for the other plugins and 30 for `bgp-rib`.
- Each time, `bgp-gr` tries every removal that is still owed. One that is refused again
  does not hold back the others of the same neighbor.
- `bgp-gr` runs the repeats one after the other, also those of several neighbors. So one
  client that reads slowly delays the repeats that follow.
- This holds for the removal at End-of-RIB, at the end of each timer, and of the NO_LLGR
  routes at the start of the long-lived period.
- Each repeat names the connection that was lost, so it removes no route of a session
  that came later.
- It ends when `bgp-rib` removed the routes, and when `bgp-rib` answers that it holds
  nothing of that connection any more.
- It also ends when the peer is removed from the configuration, and when the engine ends
  the retention ("When the engine ends a retention" below).

Each refused repeat is logged at level `warn`, with the plugin and the reason. If the
refusals do not end, `ze request quiesce` names the plugin that does not finish.
<!-- source: internal/component/bgp/plugins/gr/owed_removals.go -- oweRemoval, runOwedRemovals, repeatRemoval -->
<!-- source: internal/component/bgp/plugins/gr/validation_cleanup.go -- cleanupFailure, removalFailure, removalUndone -->
<!-- test: internal/component/bgp/plugins/gr/owed_removals_rib_test.go TestRemovalRefusedByTheRIBIsAskedAgain, TestRemovalEndsWhenTheRIBHoldsNothing, TestOwedPurgeReplacesTheNoLLGRRemoval, TestLastingRefusalHoldsBackNoOtherRemoval, TestRIBSaysThatItHoldsNothing -->
<!-- test: internal/component/bgp/plugins/gr/owed_removals_test.go TestRefusedCleanupIsAskedAgain, TestRefusedNoLLGRCleanupIsAskedAgain, TestOwedRemovalPauses, TestSteadyRefusalsDoNotPostponeTheRepeats -->

## Plugin Bindings

Keep the registered bus defaults for `bgp-gr` and its dependency `bgp-rib`.
LLGR compares the families in the OPEN Ze sent with those in the OPEN it received.
A filter that passes only received OPENs prevents that comparison.
GR also uses peer state changes, End-of-RIB markers and `bgp-gr:retention-ended`.
<!-- source: internal/component/bgp/plugins/gr/register.go -- grBusReceives, grDependencies -->
<!-- source: internal/component/bgp/plugins/gr/gr_llgr_exchange.go -- handleSentOpenEvent, addSentLLGRFamilies -->

The RIB starts before GR. It tracks sent and received UPDATEs, peer state,
negotiated capabilities and End-of-RIB markers. It also receives ROUTE-REFRESH
messages from peers and can send UPDATEs and ROUTE-REFRESH messages.
An explicit `allow` list can block other messages, including requests to replay routes.
<!-- source: internal/component/bgp/plugins/rib/register.go -- ribBusReceives, ribBusSends -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- participant-bus -->

GR and LLGR capability values in normalized JSON OPEN events contain only the
payload bytes, encoded as lowercase hex. The capability code and length are
not part of `value`. JSON and structured OPEN events give the GR plugin the
same received restart times and native address families. Sent OPEN events
identify the same locally advertised LLGR families on both paths.
For example, GR value `000300010180` means three seconds and
`ipv4/unicast`, with forwarding preserved.
<!-- source: internal/component/bgp/format/decode.go -- formatCapability -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- handleOpenEvent, extractGRCaps -->
<!-- source: internal/component/bgp/plugins/gr/gr_llgr_exchange.go -- handleSentOpenEvent, addSentLLGRFamilies -->

### Running bgp-gr in a child process

Ze loads `bgp-gr` in the daemon from the `bgp` section, so the examples on this
page do not declare it. To run the same engine in a child process over TLS
connect-back, declare `bus { endpoint gr { internal bgp-gr; process separate; } }`.
It behaves the same way. The RFC 9494 procedures run in the
plugin, beside the peer capability state it records, as members of the peers'
filter lists (see "Long-Lived Stale Routes in the Filter Lists" below), and
the families it retains for a departed peer reach `bgp-rr` and `bgp-rs` as the
`bgp-gr/retention` event (described below). Both work over the plugin
connection, so neither needs the daemon's memory.
<!-- source: internal/component/bgp/plugins/gr/gr.go -- runGRPlugin -->
<!-- source: test/plugin/llgr-transition-forked.ci -- the LLGR lifecycle with bgp-gr forked -->
<!-- source: test/plugin/llgr-readvertise-forked.ci -- the stale readvertise with bgp-gr forked -->
<!-- source: test/plugin/llgr-import-no-llgr-forked.ci -- import NO_LLGR with bgp-gr forked -->
<!-- source: internal/component/bgp/plugins/gr/gr_filter.go -- evaluateGRFilter, grInsertions -->

In a child process, `bgp-gr` judges routes beside its event handlers. It can
therefore wait for Ze to send the long-lived stale routes while Ze asks it about
each of them.
<!-- source: pkg/plugin/sdk/sdk_filter_worker.go -- filterWorker -->

When a peer configures `long-lived`, a filter of `bgp-gr` stands in the export
list of every peer. If the `bgp-gr` process stops, Ze does not start it again by
itself, and the filter then refuses every route Ze would send, to every
neighbor. Start it again with `ze request plugin restart gr`, for the `gr`
endpoint above. The new process has not seen the OPEN messages of the sessions
that are up, so it treats those neighbors as having no LLGR until their sessions
come back.

Ze stops `bgp-gr` when it does not finish the start or the end of a session
within `ze.plugin.delivery.timeout` (5 seconds by default). The same holds for
`bgp-rib` in a child process, and one long command of `bgp-rib` can use up that
time. So can the wait of `bgp-gr` for the UPDATEs queued for `bgp-rib`. Raise the setting, or keep both in the daemon, which is the default.
Ze does not stop a plugin for an event that it could not write, because other messages held the connection of the plugin
for that time. It tries again with more time, up to 60 seconds, and logs a warning that events wait for the connection.
<!-- source: internal/component/bgp/server/events.go -- endFailedStateRecipient -->
<!-- source: internal/component/plugin/process/delivery.go -- Process.deliverUntilSent -->

The route server and reflector decide which families to retain from `bgp-gr`'s
bus verdict for that DOWN, not an in-process query. After draining that source's
forwarding worker, the route server withdraws only the other families. The
reflector makes the same decision before handing the source's routes to the
engine's departure recovery. Without that filter a reflector would withdraw
every retained route from its other peers during the restart window. Both
handlers consume the verdict synchronously while they
handle the DOWN, so a reconnect or a Restart Time expiry that follows cannot
change which families that DOWN withdraws. Each handler then queues the routes
left over on its plugin's departure workers and returns without waiting.
Up to eight workers send departures to the engine, taking sources in the order
they went down, so a source whose departure the engine is slow to complete
holds back only its own worker. A client that still loads its first table delays no
other client. One that reads slowly delays the clients after it by a few seconds. The
engine keeps the withdrawals of both as owed, and sends them when the client can take
them. One source's departures are sent one at a time, and a source that goes down again before its waiting departure was sent
is merged into it. At shutdown each plugin cancels its outstanding departure
requests, then stops the workers once they have handled every queued
departure; a plugin that never queued a departure has no workers to stop.

`bgp-gr` tells both owners its decision on the bus. On every physical DOWN it
handles, it emits a `bgp-gr/retention` event before its DOWN handler returns.
The event carries the original peer owner, physical connection, address and
retained families (`<afi>/<safi>`), with an empty list after a NOTIFICATION close
or when the peer has no GR capability. Owner-terminal peer removal closes the
forwarding lifetime directly and does not need a physical retention verdict. The engine delivers a DOWN to one plugin at a time, in reverse
dependency order, and waits for each plugin's handler to return, so `bgp-gr`'s
event is queued to both owners before their DOWN. Each process receives its
events in the order they were queued. `bgp-rs` is an optional dependency of
`bgp-gr`, and `bgp-rr` is named in its `StartAfter` (order only, since a GR
configuration does not load the reflector). Each owner subscribes at startup,
but records verdicts only within state lifetimes it owns: every received UP,
including an `attached` UP on reload, opens a lifetime and clears any earlier
verdict. Each physical DOWN consumes only that connection's verdict and closes
its lifetime, including empty departures and detach. Peer removal closes the
actual owner's lifetime through `End`, including when no current Session exists. A global verdict for a peer whose UP this
owner never received, or whose DOWN it already handled, creates no record.
Storage is therefore bounded by active owned state lifetimes, even when dynamic
addresses churn outside this forwarder's attachments. Recreating an address
opens a fresh lifetime; a DOWN without a new verdict retains nothing. An owned
verdict naming an unknown family is refused and logged. When the Restart
Time expires without a reconnect, the retained
routes are deleted and the reflector's other peers are sent their withdrawal,
under the Path Identifier each was sent. The verdict comes from GR's existing
family state; no second route inventory is kept. The event crosses a process
boundary, so `bgp-gr`, `bgp-rs` and `bgp-rr` may each run in a child process
in any combination. For example, `bus { endpoint rr { internal bgp-rr; process separate; } }`
keeps the reflector's registered identity and grants, so Ze can order its DOWN
handler after GR's. An `external { run ...; }` endpoint starts a separate program
with its own identity and inherits no compiled plugin grants. Keep `bgp-rib`
in the daemon for this procedure.
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- bus endpoint internal, process, external -->
<!-- source: internal/component/bgp/retention/retention.go -- Event, Verdict, Ledger -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- emitRetention -->
<!-- source: internal/component/plugin/process/delivery.go -- deliverMixedBatch -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- runRouteReflector, stopDepartures -->
<!-- source: internal/component/bgp/server/events.go -- sortByReverseDependencyTier, compiledRegistryTiers, deliverPeerState, endFailedStateRecipient -->
<!-- source: internal/component/plugin/server/stage1_cycle.go -- refuseStage1DependencyCycle -->
<!-- source: internal/component/bgp/plugins/rs/server.go -- RunRouteServer -->
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- handleStateDown, enqueueDeparture, stopDepartures -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- handleStateDown, enqueueDeparture -->
<!-- source: internal/core/syncutil/coalescer.go -- Coalescer, Enqueue, Stop -->
<!-- source: internal/component/bgp/plugins/gr/register.go -- init (OptionalDependencies bgp-rs, StartAfter bgp-rr) -->
<!-- source: test/plugin/addpath-departure-rr-gr-retained.ci -- a retained family is not withdrawn by the reflector -->
<!-- source: test/plugin/addpath-departure-rr-gr-retained-forked.ci -- the same with bgp-rr and bgp-gr forked -->
<!-- source: test/plugin/addpath-departure-rr-gr-notification-forked.ci -- a DOWN after a NOTIFICATION retains nothing, forked -->
<!-- source: test/plugin/addpath-departure-rr-gr-expiry.ci -- at Restart Time expiry the reflected paths are withdrawn under ze's identifiers -->

Only a session that came up has routes to retain. When a connection exchanged its
OPENs and ended before that, the engine marks its DOWN `negotiated-only`, and
`bgp-gr` retains nothing for it. Routes retained from the session before stay retained under
their own timers, because the session is not re-established.
<!-- source: internal/component/bgp/plugins/gr/gr.go -- handleNegotiatedOnlyDown -->
<!-- source: internal/component/bgp/reactor/peer_session_end.go -- endNegotiatedSession -->

### When the engine ends a retention

Three changes end a retention before End-of-RIB or a timer does:

- a peer of another AS connects from the address of a dynamic group member
- a commit removes the last import policy that accepts the peer's routes while the
  peer is down
- a commit removes a family from `long-lived`, or removes `long-lived`, while the
  routes of that family are in their long-lived period

The first two run these steps, in this order. The third runs them for its families
alone ("Removing `long-lived` while routes are retained", below):

1. The engine emits `bgp-gr/retention-ended`, which carries the original
   `peer-owner` (a decimal string) and the `peer-address`, and waits until every
   subscriber has applied it. With no subscriber it goes on at once.
2. `bgp-gr` stops the timers of that peer's cycle and drops it, so a later
   End-of-RIB finds nothing to purge. It sends `validation-cleanup` for each
   connection the cycle retained, and for each one whose cleanup a plugin refused
   before, which removes the routes from
   `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr` and `bgp-rpki`. It sends `bgp-rib` no
   command. The capabilities of the connection that has just sent its OPEN stay.
3. The engine runs its hidden command `request bgp rib purge-retained` for the
   address. It deletes the stale routes and ends the restart cycle in `bgp-rib`.

An operator's `request bgp rib purge-stale <peer> [<family>]` ends no retention that
`bgp-gr` started. The stale routes go at once, and the neighbors get their
withdrawal. The peer stays under `gr-state` in
`show rib bgp | received | status` until `bgp-gr` ends the cycle, at End-of-RIB or
at its timer.
<!-- source: internal/component/bgp/plugins/rib/rib_purge_retained.go -- endOperatorCycleLocked, endRetainedCycleLocked -->

When a plugin does not complete its cleanup, step 3 still runs, because `bgp-gr`
has stopped the timers that would remove the paths later. The change is then
refused, because that plugin can still advertise its copies. A refusal of `bgp-gr`
names the peers whose copies can remain. They can be other peers than the one you
changed. The refusal also says when `bgp-rib` did not complete its purge, and it
ends with one fix. A peer whose timer is still removing routes does not hold up the
others: `bgp-gr` completes the peers with no such timer first. It keeps the cleanups
that are still owed and sends them again at the next attempt, or when you run
`ze request quiesce`. When `bgp-gr` failed to
apply an earlier event, the refusal names `ze request plugin restart` with its
endpoint name, because only a restart clears that failure. A `bus` filter that
stops the `bgp-gr` endpoint from receiving this event leaves the copies of those
other plugins in place until End-of-RIB or the restart timer.

#### Removing `long-lived` while routes are retained

RFC 9494 Section 5 requires configuration for each address family before the
long-lived procedures run. When a commit takes a family away from a neighbor that
is down, Ze ends the long-lived period of that family during the commit, before it
sends any route again under the new configuration. Ze withdraws the routes from
every neighbor that has them. This does not depend on whether another neighbor still
has `long-lived`.

| At the commit | What happens |
|---------------|--------------|
| The family is in its long-lived period | Its routes are deleted and withdrawn |
| The family is still in its Restart Time | Its routes stay until the Restart Time ends. No long-lived period follows |
| Another family of the neighbor stays under `long-lived` | Its routes and its timer do not change |
| Only a `stale-time` changes | Nothing. The timer runs with the time the neighbor sent, and Ze advertises the new `stale-time` in its next OPEN |
| Only a `max-stale-time` changes | Nothing. The timer goes on, and the new limit applies when the session is next lost |

A change on a group applies to its members in the same way, dynamic members
included. In a VRF, a reload of the configuration removes a changed neighbor and
adds it again, and a dynamic member whose group lost the family is removed. That ends all the
retention of the neighbor, the Restart Time too.

If a step fails, the commit is refused, and the error names the neighbor, the
setting, the families and one fix. The previous configuration comes back. The
deleted routes do not: the neighbor sends them again in its next session. A family
whose long-lived period was ended does not get it back for the same outage. Nor
does a family that was still in its Restart Time: its routes go when that time
ends, although `long-lived` is configured again.

For this change the event also carries `setting`, the name of the block, and
`families`. The purge names each family and stale level 2:
`request bgp rib purge-retained <peer> <family> 2`.
<!-- source: internal/component/bgp/retention/scope.go -- Setting, ScopesIn, Withdrawn -->
<!-- source: internal/component/bgp/reactor/retention_withdrawn.go -- endWithdrawnRetention, withdrawnRetentionRefusal, keepsRetention -->
<!-- source: internal/component/bgp/plugins/gr/retention_ended.go -- endLongLivedPeriod -->
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- endLongLived -->

The idle time of a dynamic group member, its group's `connect-retry`, does not end a
retention. Ze removes a member whose neighbor does not come back, and the removal
drops its paths, so Ze asks `bgp-rib` first. A member whose paths are still retained
stays, and Ze asks again after the next idle time. It is removed at the first one
that ends after the Restart Time, and the Long-Lived Stale Time when the neighbor
negotiated one (`max-stale-time` at most), are over. Until then the member keeps its place under `max-peers`:
leave room for neighbors that restart. When `bgp-rib` does not answer, the member
stays too, and `show errors` has `doctor-bgp-retention-unanswered` with the command to
run.
<!-- source: internal/component/bgp/reactor/dynamic_peer_idle.go -- removeIdleDynamicPeer -->
<!-- source: internal/component/bgp/reactor/dynamic_peer_retained.go -- retainsPaths -->
<!-- source: internal/component/bgp/retention/ended.go -- EndedEventType, EncodeEnded, DecodeEnded -->
<!-- source: internal/component/bgp/plugins/gr/retention_ended.go -- onRetentionEnded, settleRetentionEnded -->
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- endCycle, expiryRunning, awaitExpiry -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- runRetainedPurge, announceRetentionEnded, retainedPurgeError -->


## CLI

```
$ ze cli -c "show rib bgp | received"
# Shows routes with stale flag when applicable

$ ze cli -c "show rib bgp | limit stale gr"
# Shows routes held in their conventional GR stale period (stale level 1)

$ ze cli -c "show rib bgp | limit stale llgr"
# Shows LLGR-stale routes (stale level 2+, including routes received with LLGR_STALE)
```

`show rib bgp | limit stale <gr|llgr>` narrows BGP RIB rows to one stale bucket:
`gr` matches routes in their conventional Graceful Restart stale period (level
1, below the LLGR depreference threshold), and `llgr` matches Long-Lived
Graceful Restart stale routes (level 2 and above, combining retention stale
level with received `LLGR_STALE` on received, candidate, and `| best` rows, or
using the Adj-RIB-Out stale level on `| advertised` rows). Fresh routes (level
0) match neither.
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_filters.go -- routeStaleMatch, itemStaleLevel -->
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProviderKeys -->

## Long-Lived Graceful Restart (RFC 9494)

LLGR extends standard GR with a second, much longer stale period. When the GR restart-time expires without the peer reconnecting, instead of purging all stale routes, LLGR keeps them with reduced priority for the time the peer asked for. Ze keeps them for one day at most, unless you set [`max-stale-time`](#limit-the-stale-time-a-peer-asks-for), which can be up to 194 days. Both the stale time Ze advertises and the stale time a peer advertises are configured and tracked per address family.

### Configuration

For a peer carrying both IPv4 and IPv6 unicast, use this `capability` block
inside the peer's `session`. Each `long-lived` entry sets the stale time
for one of those families.

```ze-routing-capability
capability {
    graceful-restart {
        short-lived {
            restart-time 120;
        }
        long-lived {
            family {
                ipv4/unicast 3600    # LLGR period in seconds (0-16777215)
                ipv6/unicast 86400
            }
        }
    }
}
```

| Path | Type | Default | Description |
|------|------|---------|-------------|
| `graceful-restart / long-lived / family / stale-time` | uint32 | -- | Per-family LLST Ze advertises in code 71 (0-16777215, 24-bit, mandatory per entry). It does not set the timer Ze runs for the peer's routes |
| `graceful-restart / long-lived / family / max-stale-time` | uint32 | 86400 | Longest LLST Ze accepts from the peer (0-16777215). The smaller of this and the time the peer sent sets Ze's timer |

LLGR is off unless you configure it per address family. Ze advertises the LLGR capability (code 71) in its OPEN only for families listed under `graceful-restart long-lived family`, each with its own `stale-time` (RFC 9494 Section 5). Nesting `long-lived` inside `graceful-restart` ensures code 71 is never advertised without code 64 (RFC 9494 Section 4.1).

The `short-lived family` and `long-lived family` lists are independent: omitting `short-lived` skips the conventional GR phase while still sending code 64 with Restart Time 0 and no tuples, and naming a family only in `short-lived` keeps LLGR off for it. Received code-71 tuples are tracked per family and honored only for families Ze also declared in its sent OPEN.
<!-- source: internal/component/bgp/plugins/gr/yang/ze-graceful-restart.yang -- graceful-restart-config -->

LLGR is only active for a family when both OPENs of the session list it in their LLGR capability. A peer that advertises LLGR for a family Ze did not advertise it for gets the base GR treatment for that family: its routes are kept for the Restart Time and no longer (RFC 9494 Section 5 requires configuration per AFI/SAFI before the procedures run). LLGR also requires the GR capability (code 64) in the same OPEN: LLGR without GR is ignored, as RFC 9494 Section 4.5 requires.
<!-- source: internal/component/bgp/plugins/gr/gr_llgr_exchange.go -- exchangedLLGRLocked -->
<!-- source: internal/component/bgp/plugins/gr/gr_llgr.go -- extractLLGRCapabilities -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- forgetGRCapability -->
<!-- source: internal/component/bgp/plugins/gr/register.go -- CapabilityCodes: 64, 71 -->

### Limit the stale time a peer asks for

A peer states in its own OPEN how long Ze is to keep its stale routes, and it can
ask for 194 days. `max-stale-time` limits that time for one address family. This
block keeps the IPv4 routes of a lost peer for an hour at most after the Restart
Time, whatever the peer sent:

```ze-routing-capability
capability {
    graceful-restart {
        short-lived {
            restart-time 120;
        }
        long-lived {
            family {
                ipv4/unicast {
                    stale-time 86400;
                    max-stale-time 3600;
                }
            }
        }
    }
}
```

| `max-stale-time` | A peer that asks for 16777215 seconds | A peer that asks for 1800 seconds |
|------------------|---------------------------------------|-----------------------------------|
| not set | Kept for 86400 seconds, one day | Kept for 1800 seconds |
| `3600` | Kept for 3600 seconds | Kept for 1800 seconds |
| `0` | Removed when the Restart Time ends | Removed when the Restart Time ends |
| `16777215` | Kept for 16777215 seconds | Kept for 1800 seconds |

The entry also fits on one line, with `stale-time` first: `ipv4/unicast 86400 3600`.
A container on a peer replaces the one on its group, so a peer that has its own
`graceful-restart` block states its own limits. A member of a listen range has the
limits of its group.

Ze takes the smaller time when the session goes down. It then logs, at level `info`,
the peer, the family, the time the peer sent and the limit. It logs nothing when the
peer asked for no more than the limit. The peer sees no difference: Ze advertises
`stale-time`, and never the limit. A commit that changes the limit does not change a
timer that runs (RFC 9494 Section 4.2).
<!-- source: internal/component/bgp/plugins/gr/gr_stale_time_limit.go -- limitedTo, maxStaleTimeOf, logLoweredStaleTimes -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- handleStructuredState -->

### How It Works

1. **GR period expires** -- peer has not reconnected within `restart-time` seconds
2. **LLGR begins** -- for each family whose Long-Lived Stale Time is nonzero (the time the peer sent, or `max-stale-time` when that is smaller):
   - Routes carrying the NO_LLGR community (0xFFFF0007) are deleted
   - LLGR_STALE community (0xFFFF0006) is attached to remaining stale routes
   - Routes are marked as stale level 2 (deprioritized in best-path selection)
   - Per-family LLST timer starts
3. **During LLGR** -- LLGR-stale routes lose to any non-stale route in best-path selection. Between two LLGR-stale routes, normal tiebreaking applies.
4. **LLST timer expires** -- stale routes for that family are purged
5. **Peer reconnects during LLGR** -- standard RFC 4724 procedures apply; families with F-bit=0 or missing from the new OPEN are purged. A family whose LLGR period has begun must also pass the new LLGR Capability: if that capability clears the family's F bit, omits the family, or is absent, the family's stale routes are purged at once, whatever the GR Capability says (RFC 9494 Section 4.2). A family still in its conventional GR period is judged by the GR Capability alone. A configuration with a Restart Time of zero therefore keeps its stale routes across a reconnect only when the new GR Capability also lists the family with its F bit set
6. **Peer drops again before End-of-RIB** -- a family whose LLST timer is running keeps that timer, unchanged, and keeps its stale routes (RFC 9494 Section 4.2: "in the case of consecutive restarts, the previously marked stale routes MUST NOT be deleted before the timer for the Long-Lived Stale Time expires."). The routes the second session delivered for that family are retained too: they are raised to stale level 2 and get LLGR_STALE at once, and those carrying NO_LLGR are deleted. They start no Restart Time period of their own. When the timer expires, or a later session sends End-of-RIB for the family, the stale routes of every connection are deleted. A family still in its conventional GR period follows RFC 4724 instead: its previously stale routes are deleted at the second drop and the routes of the second session start a new Restart Time
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- onSessionReestablished, reconnectKeepsFamily, onSessionDownPlan -->
<!-- source: internal/component/bgp/plugins/gr/gr_consecutive.go -- restalePreservedLLGR, dispatchRetained, recordEarlierRetained -->

The LLST expiry uses the time in the **remote peer's received OPEN**, up to
`max-stale-time`, and not the per-family `stale-time` Ze advertises. Different
peers can therefore expire at different times even when their local
configuration is identical. Retention means routes in the received RIB:
replaying a locally configured static route after reconnect does not demonstrate
that a received route survived either restart period.

EOR and expiry withdraw only the stale received paths they remove. A refreshed
path is not withdrawn merely because its new UPDATE has reached the received RIB
before route-server forwarding or sent-event delivery catches up. Received
ADD-PATH identifiers, including zero, distinguish paths even when one UPDATE
originally advertised them together. A neighbor that was sent only an earlier version
of a removed path loses that version too. Cleanup still carries the old destination
advertisement's receipt, so it cannot remove a newer advertisement from the same
source or another source. Received-state deletion alone is not proof of delivery
to the destination; the final wire checks remain separate.
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- purgeStaleCommand, autoExpireStale -->
<!-- source: internal/component/bgp/plugins/rib/rib_sent_lifecycle.go -- withdrawRemovedSentLocked, sentReceivedOwner -->

Each family's LLST deadline is the original GR deadline plus that family's
received Long-Lived Stale Time, or plus `max-stale-time` when that is smaller.
Time spent dispatching the DOWN commands does
not extend either period. After retention and stale marking finish, Ze removes
families whose deadlines already elapsed. Other families enter LLGR only for
the time that remains. This also applies when Restart Time is zero.
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- onSessionDownDeferred, enterLLGRLocked -->

The timer fixture `llgr-peer-stale-time-drives-timer.ci` gives the source a
3-second LLST and a control peer 60 seconds, against Ze's local 3600. Its
receiver acknowledges the control's initial route and LLGR_STALE advertisement
before the source advertises. Each LLGR entry sends again only the routes of the peer
that enters it. The source's later transition therefore delivers its two retained routes,
each with LLGR_STALE in the same UPDATE as that route, and not the control route again. Only the receiver grants
route-server and RIB output; the strict source and control peers receive only
the observer's release markers. Destination acknowledgments fence the real
TCP closes, the stale phase, and both short-LLST expiry withdrawals. The
control remains in the received RIB and is forbidden from being withdrawn
on the receiver's wire.
<!-- source: internal/test/fixture/plugin_fixture_llgr_lifecycle.go -- llgrLifecycle -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- wireStateCallbacks -->
<!-- source: internal/component/bgp/plugins/gr/gr_consecutive.go -- readvertiseLLGR -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_readvertise.go -- readvertisePhysicalSourceCommand -->

A peer selector given to bgp-rib by name matches the configured name the
session's state events carried (`selectsPeer`), since bgp-rib keys sessions by
address. A session whose events named it nothing is selected by no name.
<!-- source: internal/component/bgp/plugins/rib/rib_peer_name.go -- selectsPeer -->

The received-route EOR scenario uses a different release prefix for each phase.
The initial readiness and DOWN-release markers replay when the source
reconnects; neither releases its EOR. Only after the observer sees the refreshed
route without LLGR_STALE and the unrefreshed route still stale does it send
the distinct EOR-release marker. The receiver then acknowledges the
unrefreshed route's withdrawal before the scenario can finish. Its ACK routes
are not reflected to the strict source: that source grants RIB marker replay,
but no route-server or Adj-RIB-In replay output.
<!-- source: internal/test/fixture/plugin_fixture_llgr_lifecycle.go -- llgrLifecycle eor scenario -->

Ze checks NO_LLGR after import policy runs. If a rule in an import statement
adds `65535:7` with `set { community-add [ 65535:7 ]; }`, Ze excludes the route
from LLGR retention. A route without the community remains eligible.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- statement rule set community-add -->

A fresh UPDATE replaces the locally decorated attributes as well as clearing the
stale level. In particular, re-sending the original route without LLGR_STALE
removes the community Ze attached during retention; an original-wire cache hit
must not leave that local decoration on the refreshed route.

The RIB also replaces its owned sent-attribute reference before readvertising
LLGR_STALE, and the export input it kept from the first send with it: the
community is on both views of the sent copy, so the readvertisement carries it
whether the engine restates the sent attributes or runs export policy again
over the input. It retains unrelated attributes, including unknown transitive ones,
and does not edit stored bytes that other routes share. NO_LLGR deletion, End-of-RIB purge, and
expiry remove only advertisements owned by that received source route and send
withdrawals to their recorded destinations. This applies to native NLRIs as
well as CIDR routes: received labeled routes use stripped prefix keys, whereas
sent labeled routes keep their wire labels. Received generation and route
identity establish ownership; inbound and outbound ADD-PATH identifiers are
not assumed equal. Replay feedback cannot recreate deleted ownership or replace
the current locally decorated attributes.
<!-- source: internal/component/bgp/plugins/rib/rib_sent_lifecycle.go -- withdrawRemovedSentLocked, attachSentSourceCommunityLocked, attachSentCommunity -->

State and End-of-RIB events run in reverse implementation-dependency order:
`bgp-gr` precedes `bgp-rib`, including when either is loaded under an operator
alias such as `gr` or `rib`. At the start and the end of a session, each plugin
finishes with the event before the next one is handed it. This lets GR request
retention before the RIB processes peer-down. An End-of-RIB is handed over in the
same order, and Ze does not wait until one plugin has finished with it. An external program does not inherit a compiled-in
plugin's dependency edges merely by sharing its name: it is ordered by the
edges its own Stage 1 declaration carries, and Stage 1 refuses any declaration
whose `dependencies`, `optional-dependencies`, or `start-after` edges close a
dependency cycle with the daemon's selected plugins. `bgp-gr` declares the same
edges at Stage 1 as in its registration, so the order a forked `bgp-gr` takes a
DOWN in is the internal one: before `bgp-rr`, `bgp-rs` and `bgp-rib`, with its
retention verdict queued ahead of their DOWN. The same order-only edges place
GR ahead of `bgp-adj-rib-in` and `bgp-rpki` when either is loaded; enabling GR
does not load optional receive validation.

If a peer-state delivery to `bgp-gr` (or any other state-event recipient) fails
while the daemon is running — because a forked plugin got the event and did not answer within
`ze.plugin.delivery.timeout` (default `5s`), or because its handler returned an
error or panicked — `deliverPeerState` logs a `Warn` naming the plugin, the
peer, the missed state event, and `ze.plugin.delivery.timeout`, raises
`doctor-bgp-plugin-events-undelivered`, and stops that failed plugin generation
(`Process.Stop`). Stopping the generation triggers the plugin supervisor to
raise the crash report (`ze doctor`) and apply the plugin's declared failure
policy (`restart`, `ignore`, or `fatal`). Delivery then continues to the
remaining recipients: when `bgp-gr` failed on a peer-down, `bgp-rib`, `bgp-rr`,
and `bgp-rs` receive the DOWN without a retention verdict and release the
peer's routes for that event, because holding routes stale with no live
`bgp-gr` would leave nothing to purge them. Until `bgp-gr` is running again,
subsequent peer-downs are not retained. Failures during daemon stop, or a
refused enqueue for a plugin already stopping, end nothing. Peer-state ordering
never falls back to ascending process name order: if a cycle still reaches
`sortByReverseDependencyTier`, Ze logs an `Error` naming the recipients and
orders them using the startup-verified compiled-in registry edges alone,
leaving out external declared edges.

A retained route keeps its original received validation outcome and cache
revalidation inputs through the original GR family lifetime. Retention does not
accept a pending or Invalid path. Cache and policy changes can still make that
same retained path ineligible or eligible before GR ends. Reconnection never
relabels those bytes as the replacement connection.

For an End-of-RIB purge, expiry or NO_LLGR deletion, GR first closes the exact
original owner, physical connection and family scope in the received validation
stores. It waits until each of them applied that and finished the output it had
already admitted, then runs the existing selecting-RIB source cleanup and its
final-output join. It waits for no running replay: a page that was read before
the cleanup sends no removed route after it.
The order matters because one source receipt covers a whole original session;
a retained sibling can still hold it after another path is removed. A failed
application or output join is reported as unfinished work and cannot authorize
the final purge's success. GR then asks again ("A plugin does not finish a
removal" above). NO_LLGR matches the effective accepted received
attributes, including a community added by the import policy.
<!-- source: internal/component/bgp/plugins/gr/validation_cleanup.go -- prepareValidationCleanup -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/retained_validation.go -- handleRetainedValidationEvent, cleanupValidationConnectionLocked -->
<!-- source: internal/component/plugin/server/emit_event_applied.go -- emitEventApplied -->
<!-- source: internal/component/bgp/plugins/gr/register.go -- grDependencies, grOptionalDependencies, grStartAfter -->
<!-- source: internal/component/bgp/server/events.go -- sortByReverseDependencyTier, compiledRegistryTiers, deliverPeerState, endFailedStateRecipient -->
<!-- source: internal/component/plugin/server/stage1_cycle.go -- refuseStage1DependencyCycle -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- handleStructuredState -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- commandDecls declares the LLGR community mutation commands -->

### Stale Levels

Ze uses a graduated stale level system for route prioritization:

| Level | Meaning | Best-path behavior |
|-------|---------|-------------------|
| 0 | Fresh | Normal selection |
| 1 | GR-stale | Normal selection (not deprioritized) |
| 2+ | LLGR-stale | Loses to any route with level < 2 |

A route a neighbor sends carrying LLGR_STALE is least preferred too, when Ze
sent that neighbor the LLGR Capability (RFC 9494 Section 4.3 binds "A BGP
speaker that has advertised the Long-Lived Graceful Restart Capability to a
neighbor"). From any other neighbor the route competes normally. The GR
plugin decides this as the UPDATE arrives, before the operator's import chain runs, and
best path treats the route as level 2. That mark is separate from the stale
level above: `mark-stale` and `purge-stale` act on the stale level alone, so
such a route is retained at a TCP loss and survives an EOR like a fresh route.
A refresh without the community makes it a normal route again. When the route
is advertised, the LLGR egress decision applies to it as to a route Ze marked
itself: withdrawn from a neighbor without LLGR, unless the neighbor is internal
and has `advertise-llgr-stale enable`, when it is sent with NO_EXPORT and
LOCAL_PREF 0. That holds on every path that advertises it,
listed under "Readvertising a Stale Route" below. The `show rib bgp` stale
level still shows only the retention mark, while `show rib bgp | limit stale llgr`
matches both retention level 2+ and received `LLGR_STALE` routes via
`AdvertisedStaleLevel`.
<!-- source: internal/component/bgp/plugins/gr/gr_ingress.go -- LLGRIngressFilter, llgrStaleFromSource -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_filters.go -- routeStaleMatch -->

### Long-Lived Stale Routes in the Filter Lists

Both LLGR decisions are members of the peers' filter lists, which `bgp-gr`
inserts itself. On every peer whose `graceful-restart long-lived family` is
configured, the list that makes Ze advertise the LLGR Capability,
`bgp-gr:llgr-ingress` runs on import, ahead of every member the operator names
in the import chain, and marks a received LLGR_STALE route as described above.
While any peer of a network instance configures `graceful-restart long-lived family`,
`bgp-gr:llgr-egress` runs on the export list of every peer of that instance, ahead of the operator's
members: RFC 9494 Section 4.3 binds the routes of the neighbor Ze advertised
the capability to, and they can leave toward any peer. It
declares `readvertise`, so the stale readvertise rail runs it too, and
`judges-final`, so it runs again over a body the export chain rewrote: that is what
keeps LLGR_STALE, its NO_EXPORT and its LOCAL_PREF 0 on a route whatever a member
behind it did, unless that member also declares `judges-final`, whose answer then
comes after it. A lone member on the stale rail has nothing behind it and runs once.
`llgr-egress` also adds LLGR_STALE to a route at stale level 2 that does not
carry it yet, and never to one at level 1 or 0. Both members are required:
a chain that names, moves or deactivates one is refused at commit with the
RFC 9494 Section 4.3 reason. The decisions read the route's stale level, the
destination's original runtime `peer-owner` and actual `ibgp` classification, its
`peer-name` and `peer-group`, which find its `advertise-llgr-stale` value,
and for a route rebuilt from storage its families and the source session's
`source-llgr-advertised`, `source-peer-owner` and `source-connection-id` facts.
A destination's LLGR capability belongs to its
original owner and physical connection: another peer at the same address,
or a replacement connection of that owner, cannot borrow an old OPEN capability. Missing
owner information means no capability was recorded. Missing internal-session
classification rejects a governed route; it does not infer one from ASNs.
The ordinary fresh-route fast path needs neither fact.

LLGR_STALE itself needs neither member to stay on a route that carries it. No
`send-community` setting, `community-remove`, `community` strip or filter that
replaces the whole UPDATE removes it, on import or on export, from any neighbor
(RFC 9494 Section 4.3). A `send-community` setting without standard communities
therefore still sends COMMUNITIES holding LLGR_STALE alone. Toward an internal
neighbor without LLGR that has `advertise-llgr-stale enable` it also sends the
NO_EXPORT that RFC 9494 Section 4.6 requires there.
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- applyTreatmentCommunities -->
<!-- source: internal/component/bgp/plugins/filter_community/handler.go -- isPreservedValue, keepPreservedValues, genericCommunityHandler -->
<!-- source: internal/component/bgp/plugins/filter_community/config.go -- newCommunityDef -->
<!-- source: internal/component/bgp/reactor/filter_raw_preserve.go -- restorePreservedCommunities -->
<!-- source: internal/component/bgp/plugins/gr/gr_filter.go -- grFilterDecls, grInsertions, evaluateLLGRIngress, evaluateLLGREgress -->
<!-- source: internal/component/bgp/plugins/rib/rib_structured.go -- receivedLLGRStaleFromMeta -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- extractCandidate -->

### Readvertising a Stale Route

RFC 9494 Section 4.3 governs a route at the LLGR stale level (2), whether Ze marked it or it arrived with LLGR_STALE, that ze forwards on to a neighbor from which the LLGR Capability was not received. The stale level on the ROUTE decides, not the restart state, so a route raised to level 2 by `request bgp rib mark-stale` takes the same treatment as one raised by a peer's LLGR period. There are two exceptions.

The treatment comes from the `llgr-egress` filter, which Ze puts in the export lists of a network instance only while at least one of its neighbors has `long-lived`. In an instance where no neighbor has it, the filter is not there. A route you mark with the command then goes to neighbors without LLGR too.

The second exception is a late client. The command marks the routes `bgp-rib` holds, and no LLGR period of the source stands behind that mark, so a `bgp-rr` or `bgp-rs` client that connects after the command gets the route from `bgp-adj-rib-in` as a fresh one.

| Destination | Action |
|-------------|--------|
| LLGR was received from it | Advertise with LLGR_STALE, added when the route lacks it |
| Internal, LLGR not received | Withdraw the route (Section 4.3) |
| Internal, LLGR not received, `advertise-llgr-stale enable` | Advertise with LLGR_STALE, NO_EXPORT and LOCAL_PREF 0 (Section 4.6) |
| External, LLGR not received | Withdraw the route (Section 4.3) |

Internal means the session's reactor-supplied `ibgp` fact, including a session
configured for RFC 7705 AS migration. A migration session can be internal while
its peer AS differs from the effective local AS.

When a long-lived period starts, every other neighbor gets the routes that became stale,
once, and no route that did not change. A neighbor for which `bgp-rib` chooses the routes
gets them from the stale mark. The GR plugin sends `request bgp rib source readvertise
owner <id> connection <id> family <afi/safi>` for the others, such as the clients of
`bgp-rr` and `bgp-rs`. When Ze holds the same prefix from another source, such a client
gets that route instead, because a long-lived stale route loses to every other one. One
without LLGR then keeps the old route until that choice is made. A route that cannot be
sent is reported under `doctor-bgp-gr-rib-command-failed`, with the command that repairs it.
<!-- source: internal/component/bgp/plugins/gr/gr_consecutive.go -- readvertiseLLGR -->

To send a whole family again by hand, use `clear bgp rib out-excluding-owner owner
<original-owner> [family <afi/safi>]`, which omits one exact original peer. The owner is a nonzero unsigned 64-bit runtime identity;
it narrows replay and grants no send permission. The ordinary `clear bgp rib
out` command keeps its selector grammar, including peers literally named
`owner` or `exclude-owner`.

The replay captures every remaining destination's current UP receipt. Ordinary
destinations use the selected-route worker and its final End receipt; auxiliary
destinations keep the captured-session bracket with bound Begin, route, and End
requests. On an auxiliary target, a fresh or whole-chain policy pass consumes
the original export input, while an opted-only stale pass consumes the sent
view; a stale route whose destination's export list holds no `readvertise`
member is judged over the export input too. Both views of a route the RIB
marked LLGR-stale hold LLGR_STALE, so each pass sends it with the community.
Source exclusion still matches the exact owner. A previously
policy-withdrawn auxiliary route has no SENT bytes and is included in the
captured family only while its source still offers it.
Full policy can restore it on that same session; continued denial sends no
further withdrawal, and source or destination retirement removes it. When its
source entered LLGR meanwhile, or an operator raised its routes to level 2 with
`request bgp rib mark-stale`, the restore sends it at stale level 2 with
LLGR_STALE, or withholds it, as the table above says. An
unchanged authenticated output cut permits a conditional restore; a cut gap
refuses the old proof and requires a fresh current-owner offer. A refusal of such
a route is logged and does not fail the resend, because the neighbor does not hold
the route.

When a newer change replaces a route that the neighbor holds while Ze offers it,
the resend waits 1 s, reads the route again under the same destination session,
and offers it again between the same BoRR and EoRR. A route withdrawn meanwhile is
skipped. A route the neighbor holds that could not be sent again within the
command's 30 s budget, or an answer that was lost, withholds the EoRR (RFC 7313
Section 4), because the neighbor would remove at the EoRR each route it was not
sent again. When the BoRR does not leave, Ze sends no route and no EoRR of that
family. Replacing a destination refuses its remaining
old-session output. On success the command reports refreshed and refused
destination counts; on any failed destination it returns one operator error
counting the failed destinations, listing each failed peer, family, and cause,
and naming the repair command on the last line, and `bgp-gr` reports the
failure without dispatching a second resend. It sends no initial readiness
report for this same-session replay.
<!-- source: internal/component/bgp/plugins/rib/rib_resend_excluding_owner.go -- capture, resend, resendExcludedSent, resendExcludedFamily -->

A neighbor that sends ROUTE-REFRESH while a restarting peer's routes are
retained gets those routes again, before and after they are marked stale (RFC
2918 Section 4 re-advertises the whole Adj-RIB-Out). The same holds for `clear
bgp rib out` and for a peer whose routes `request bgp rib retain-routes` keeps.
Every request of these replays is bound to the neighbor's session, which is
what lets the engine relay a route whose source session is down under the
RIB's retained lease.
<!-- source: internal/component/bgp/plugins/rib/rib_replay_destination.go -- replayDestination, sendReplay -->

Adding NO_EXPORT to a received COMMUNITY preserves its Partial bit, along with
the retained community values. The community rebuild uses an Extended Length
header for both complete and partial attributes.
<!-- source: internal/component/bgp/plugins/filter_community/handler.go -- emitCommunity -->

The filter fails closed. When the state of `bgp-gr` is not loaded, the filter knows neither which neighbors sent LLGR nor which have `advertise-llgr-stale enable`. It raises one warning per process and withdraws long-lived stale routes from every neighbor. An unread state used to accept, which put a long-lived stale route into a neighbor that never agreed to hold one.
<!-- source: internal/component/bgp/plugins/gr/gr_egress.go -- LLGREgressFilter, egressState -->

Only a route at the LLGR stale level takes this treatment: one Ze marked LLGR
stale, or one received with LLGR_STALE as described above. A route in its
conventional GR period (stale level 1) carries no LLGR_STALE, so it is
advertised like any other route when the RIB replays it to a re-established
neighbor or resends it on a route refresh.

Every path that advertises a route reaches the same decision, and each carries
the received LLGR_STALE fact its own way:

| Path | How the fact arrives |
|------|----------------------|
| Live forward and route server forward | The GR plugin's ingress step marks the route as it arrives |
| RIB replay to a re-established neighbor, `clear bgp rib out`, route refresh | The RIB reads the source route the copy was sent from, so a mark-stale on the copy does not hide it |
| `bgp-adj-rib-in` replay and relay recovery | The rebuilt route is marked `rebuilt`. The GR plugin re-runs its ingress test on the source session and the stored COMMUNITIES, and looks up whether the connection the route came from ended into an LLGR period |
| AIGP metric re-advertisement | The route keeps the mark it was given on arrival |

The last lookup covers a client that connects, reconnects or sends
ROUTE-REFRESH while a source is in its LLGR period: the stored copy holds what
the source sent, with neither the level nor the community. For each source and
address family, `bgp-gr` records the newest connection whose routes became
long-lived stale, and a rebuilt route of that connection or an earlier one is at
level 2. A route of a later connection is fresh. The record stays after
End-of-RIB, expiry and a purge, and goes when the peer is removed from the
configuration.
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- recordLongLivedLocked, longLivedStale, removePeer -->
<!-- source: internal/component/bgp/plugins/gr/gr_filter.go -- fromLongLivedSource -->
<!-- source: internal/component/bgp/plugins/gr/gr_egress.go -- advertisedStaleLevel -->
<!-- source: internal/component/bgp/plugins/rib/sent_owner.go -- sentSourceState, replayStaleLevel -->
<!-- source: internal/component/bgp/plugins/rib/storage/routeentry.go -- AdvertisedStaleLevel -->
<!-- source: internal/component/bgp/reactor/reactor_api_relay.go -- buildRelayUpdate, resolveRelaySourceInInstance -->

The filter and its state stay together when you run `bus { endpoint gr { internal bgp-gr; process separate; } }`. See [Running bgp-gr in a child process](#running-bgp-gr-in-a-child-process).

#### Stale routes toward a neighbor without LLGR

By default Ze withdraws a long-lived stale route from every neighbor that did not
advertise LLGR, internal ones included. The neighbor then uses another path, or
none. RFC 9494 Section 4.6 allows an exception inside an AS, for a network where
some routers have LLGR and others do not yet. Turn it on for a peer or for a group:

```ze
bgp {
    router-id 192.0.2.1;
    session { asn { local 65000; } }
    peer core-b {
        connection { local { ip 192.0.2.1; } remote { ip 192.0.2.2; } }
        session {
            asn { remote 65000; }
            advertise-llgr-stale enable;
        }
    }
}
```

The neighbor then gets the route with NO_EXPORT, so it stays inside the AS, and
with LOCAL_PREF 0, so any other path wins. The neighbor does not know LLGR_STALE,
and LOCAL_PREF 0 is all that tells it the route is a last resort. RFC 9494 Section
5.2 warns that when "routers within an AS apply different criteria in selecting
routes, they can arrive at inconsistent route selections", which can form
forwarding loops in a network that routes hop by hop.

The peer's own value wins over its group's, so `advertise-llgr-stale disable` on a
peer keeps the default for it. A committed change applies at once to routes that
are already stale, and restarts no session: the setting is in no capability.

The neighbor must be internal. Ze refuses `enable` on a peer whose configured AS
numbers show it to be external, in `ze config validate`, at commit and at start,
and prints the command that repairs it. A session that is internal through
`asn migration` is accepted.

A group with a listen range may write `enable`, because the AS of a member is known
only when it connects. An external member that advertised LLGR gets long-lived stale
routes, as any neighbor with LLGR does. An external member that did not gets none,
and the setting does not change that. The `bgp-gr` log says so once for each session
of that member, when the first such route is withheld, at level `info`, with the
member, its group and both AS numbers:

```text
long-lived stale routes are withdrawn from this member: its session is external
```
<!-- source: internal/component/bgp/plugins/gr/gr_advertise_stale.go -- refuseExternalAdvertiseStale, noteExternalMember, enabledFor -->
<!-- source: internal/component/bgp/plugins/gr/gr_egress.go -- LLGREgressFilter -->
<!-- test: internal/component/bgp/plugins/gr/rfc9494_advertise_stale_test.go TestRFC9494StaleWithheldFromInternalPeerWithoutLLGR, TestAdvertiseLLGRStaleInheritance, TestAdvertiseLLGRStaleRefusedForExternalPeer -->

The setting works in each network instance on its own. A peer or group under
`network { instance <name> { bgp { ... } } }` takes it from that instance alone, and
a peer with the same address in another instance is not affected. See
[BGP in a network instance](../network-instances/index.md#bgp-in-a-network-instance).
<!-- source: internal/component/bgp/plugins/gr/gr_advertise_stale.go -- advertiseStaleSettings, enabledFor -->
<!-- source: internal/component/bgp/plugins/gr/yang/ze-graceful-restart.yang -- advertise-llgr-stale-config -->

### Original source ownership

Automatic GR actions use the original engine peer owner and physical
connection carried by the event. The address is for display. Two peers at the
same address have separate capabilities and timer cycles. A reconnect also has
a new physical `connection-id`, distinct from the destination replay receipt.
The `request bgp rib source` commands carry `owner N connection C` to target the
original received routes. These identifiers narrow existing rights and grant
no additional permission. A successor's EOR removes the original connection's
retained stale routes; a delayed original release does not erase fresh routes.

After a consecutive restart during the LLGR period, one retained cycle holds
routes of more than one connection: the stale routes an earlier connection
delivered and the later one did not refresh, and the routes the later one
delivered. The RIB names the earlier connections in its `retain-routes`
answer. GR then sends each purge and each release once per connection, the
earlier ones first, and the `validation-cleanup` event with it, so every store
keyed by connection is told about each one. At the second drop the NO_LLGR
deletion and the LLGR_STALE attachment also go to each connection, so every
earlier route carries the community whichever connection delivered it. Stale
marking goes to the latest
connection only: the earlier routes were marked when their own connection
went down. If the answer names no list, GR keeps
addressing every connection the cycle already held and logs a warning.
<!-- source: internal/component/bgp/plugins/gr/gr_consecutive.go -- retainedConnections, dispatchRetained, recordEarlierRetained, earlierConnections -->

The `bgp-gr/retention` event carries `peer-owner` as an unsigned integer and
`connection-id` as a decimal unsigned integer string. The forwarding owner's
ledger admits one connection per owner. A verdict or DOWN for an old connection
cannot fill or consume the successor's lifetime. Both identifiers preserve the
full 64-bit value, including values above 2^53.

A `removed` state event (`rpc.ReasonPeerRemoved`) ends the actual peer owner, including every old
retained connection. It can carry connection zero when no current Session
exists. GR handles this terminal owner separately, before physical-source
validation. The forwarding ledger's `End` closes that owner's lifetime; zero
is never accepted as a wildcard for a transport DOWN or a lifecycle command.
<!-- source: pkg/plugin/rpc/enums.go -- ReasonPeerRemoved -->
<!-- source: internal/component/bgp/plugins/gr/gr_source.go -- newGRSource, grJSONSource -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- dispatchSource, emitRetention -->
<!-- source: internal/component/bgp/retention/retention.go -- Verdict, Ledger -->

An LLGR callback checks that its captured state still owns the family's timer.
An LLGR entry already being applied when the peer reconnects runs to its end:
the NO_LLGR deletion, the LLGR_STALE attachment, stale level 2 and the
readvertisement all still go to the original connection, and the LLST timer is
neither restarted nor updated (RFC 9494 Section 4.2). Routes the new connection
sends are stored under that connection, so the entry never marks them. An entry
stops only when its family's LLST timer is gone (End-of-RIB, expiry, a purge on
reconnect) or a later session-down changes the cycle's source, which completes
it. A reconnect still cancels deferred entry completions. An LLGR entry that
has begun a blocking RIB RPC rechecks its timer before it sends the next
mutation.
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- handleLLSTExpired, llgrFamilyActive -->

### Special Case: Skip GR

If `restart-time` is 0 (or `short-lived` is omitted) while `stale-time` is nonzero, the GR period is skipped entirely. On session drop, LLGR begins immediately, after the routes are retained and marked stale: the LLGR steps above run last, so the routes they mark LLGR-stale are the retained ones. When both times are 0 the peer's routes are released at once, as in base BGP.
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- onSessionDownDeferred -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- handleStructuredState, handleStateEvent -->

A family can also skip GR when the received code-64 capability omits it.
RFC 9494 Section 4.2: "If the Graceful Restart Capability that was received
does not list all AFIs/SAFIs supported by the session, then the GR Restart Time
shall be deemed zero for those AFIs/SAFIs that are not listed." If both OPENs
declare LLGR for that family, and its LLST is nonzero after `max-stale-time`
limited it, Ze retains it
and enters LLGR immediately after the DOWN retention commands finish.

This is a per-family decision. An omitted family's LLST runs from the original
DOWN instant, while a family listed in GR still gets its conventional GR
period followed by its own LLST. The later GR expiry does not reset an LLST
timer already running, and the first family's expiry does not release another
family still in GR. Conventional expiry is armed after retention and stale
marking, before the immediate family's readvertisement callbacks run, so a
blocked readvertisement cannot extend its sibling's GR or LLST period.
A family omitted from GR with zero or unexchanged LLST, or with
`max-stale-time 0`, is not retained.
<!-- source: internal/component/bgp/plugins/gr/gr_state.go -- onSessionDownDeferred, enterLLGRLocked, handleLLSTExpired -->
<!-- source: internal/component/bgp/plugins/gr/gr.go -- retainPeerFamilies -->

Before 2026-10-02 the immediate LLGR entry ran first, and the session-down purge that follows it deleted every route it had just marked, so a peer advertising `restart-time 0` lost all its routes on a TCP failure.

| `restart-time` | LLST, after `max-stale-time` | Behavior |
|-------------|----------------------|----------|
| 0 | nonzero | Skip GR, enter LLGR immediately |
| nonzero | 0 | GR only, no LLGR |
| 0 | 0 | Neither GR nor LLGR |
| nonzero | nonzero | GR then LLGR (serial) |

### Well-Known Communities

| Community | Value | Purpose |
|-----------|-------|---------|
| LLGR_STALE | 0xFFFF0006 | Attached to stale routes during LLGR period |
| NO_LLGR | 0xFFFF0007 | Routes with this community are deleted on LLGR entry |
<!-- source: internal/component/bgp/plugins/gr/register.go -- CommunityLLGRStale, CommunityNoLLGR -->

### CLI

Decode LLGR capability from hex:

```
$ ze plugin bgp-gr --capa 00010180000e10
```

Shows per-family LLST values and F-bit flags.

## Without Graceful Restart

When GR is not configured or the peer does not advertise the GR capability, routes are withdrawn immediately on session down. No stale state, no restart timer.
<!-- source: internal/component/bgp/plugins/gr/ -- GR plugin implementation -->


### Automatic source lifecycle arguments

Automatic GR requests use `request bgp rib source <operation> owner <id>
connection <id>`. The connection remains the original physical source even
after reconnect. Retention appends `on-down families <afi/safi> ...`; the
family list comes last. Stale marking appends `restart-time <seconds>` and,
for LLGR, `stale-level 2 long-lived-remaining <nanoseconds> family <afi/safi>`.
Family purges append
`family <afi/safi>`, and community operations append `family <afi/safi>
community <eight hex digits>`. Release has no operation arguments.
A purge or a release that is repeated after a refusal is sent as
`purge-stale` with `if-held` last, because `bgp-rib` can have removed the routes by
its own timer meanwhile. `delete-with-community` has no `if-held`. When `bgp-rib`
answers it that the connection has no lifetime left, the repeats end.
<!-- source: internal/component/bgp/plugins/gr/owed_removals.go -- grOwedRemoval.command -->
<!-- source: internal/component/bgp/plugins/gr/validation_cleanup.go -- removalUndone -->

The GR plugin sends these arguments through the internal command dispatcher.
The operator commands outside `source` use peer selectors. The captured owner
and connection limit which routes cleanup can affect and grant no permission
to receive, select, or send a route.
<!-- source: internal/component/bgp/plugins/gr/gr.go -- dispatchSource, retainPeerFamilies, wireStateCallbacks -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_commands.go -- parseRIBPhysicalSource, retainPhysicalSourceCommand, markPhysicalSourceCommand, parsePhysicalSourceCommunity -->


The passive validation owners also consume original source removal.
`removed` (`rpc.ReasonPeerRemoved`) ends the logical owner's entire retained population, whereas a
physical DOWN still names one exact connection. RPKI checks queued validation
against the existing active lifetime or its current original route tracker and
joins already dispatched decisions before acknowledging cleanup. Adj-RIB-In
accepts retained-route revalidation without permitting an absent source to
recreate early decisions. `retention.Ledger.Active` reads only an admitted
current lifetime and creates no record.
<!-- source: pkg/plugin/rpc/enums.go -- ReasonPeerRemoved -->
<!-- source: internal/component/bgp/retention/retention.go -- Ledger, Active -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`, both carrying keyed `list family` (`restart-time` inside `short-lived`; mandatory `stale-time` per family inside `long-lived`), with legacy `long-lived-stale-time`, top-level `restart-time`, and `family { name [...] }` removed | Putting `long-lived` outside `graceful-restart` (which would allow code 71 without code 64), using different `family` syntax between short-lived and long-lived, adding a `helper-only` flag when omitting `short-lived` already sends `0000`, or keeping a legacy fallback for `long-lived-stale-time` | 3c2a055fd9, plan/records/rfc-verdict-test-fix-pass-rulings.md | 2026-11-22 |


## Feature overview

- [Native BGP Engine](https://ze-software.net/release/master/features/#feature-bgp) — Exchange routes with neighbours and inspect what each session learned.


## Main guide

- [Native BGP Engine guide](https://ze-software.net/release/master/guides/bgp-peering/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
