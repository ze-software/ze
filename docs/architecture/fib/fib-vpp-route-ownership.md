# fib-vpp route ownership and the stale IP route sweep

How `fib-vpp` tells the IP routes it installed in VPP from every other
owner's, and how a writer that opens after a Ze restart removes the ones a
previous run left. The label table has its own sweep, in
`docs/architecture/mpls/mpls-kernel.md`, "Label routes a previous run left in
VPP". This page also says what the writer does with a route VPP did not take.

## The mark: a VPP FIB source of fib-vpp's own

A kernel route carries `rtm_protocol`, and `fib-kernel` owns the routes marked
250 (`internal/core/rtproto`), which is how its `startupSweep` finds them. A
VPP route carries the FIB source that added it instead. VPP's
`ip_route_add_del` (v1) always adds under `FIB_SOURCE_API`, which every
binary-API client shares, Ze's static routes on VPP included, so that source
proves nothing about who installed a route.

`fib-vpp` therefore installs every IP route, labeled pushes included, under a
source of its own named `ze-fib-vpp`:

| Step | VPP API | What VPP does |
|------|---------|---------------|
| Find the source | `fib_source_dump` | Lists every source with its id, priority and name |
| Register it when absent | `fib_source_add` (priority `0x10`) | `fib_source_allocate` gives a new id, even for a name it holds, so the writer looks the name up first: every Ze run against one VPP process shares the source |
| Install or remove a route | `ip_route_add_del_v2` with `src` set | Adds or removes that source's contribution to the entry; `src` 0 would mean `FIB_SOURCE_API` |
| List the source's routes | `ip_table_dump`, then `ip_route_v2_dump` per table with `src` set | Lists the prefixes it forwards by that source. A prefix that another source forwards is not listed, even when the source has a route for it too |
| List every route | The same, with `src` 0 | Lists each prefix once, with the source that forwards it. It does not say which other sources have a route there |

A delete names the source, so it takes away only fib-vpp's contribution: an
interface, DHCP, CLI or other API client's route for the same prefix stays in
VPP. A delete for a prefix that the source has no route for changes nothing. Which source forwards a prefix that several hold is "The order of the
sources" below.

A writer that VPP gives no source does not open: it could mark no route as its
own, so it installs none, and `show fib vpp` answers the cause.

## The order of the sources

VPP forwards a prefix by the source with the lowest priority, and between two
sources of one priority by the one registered first. From the most preferred:

| Priority | Source |
|----------|--------|
| `0x03` | VPP's interface routes, so a connected prefix keeps its own |
| `0x10`, built in | SRv6 steering |
| `0x10`, registered when VPP starts | `lcp-rt`: the Linux routes typed by hand or of protocol `static`, through the Linux side of a VPP interface, and each such `blackhole`, `unreachable` or `prohibit` route |
| `0x10`, registered when Ze connects | `ze-fib-vpp`: every route the system RIB selects, Ze's static routes of the main table among them |
| `0x11` | `lcp-rt-dynamic`: every other Linux route |
| `0x80` | API clients, such as PPPoE's subscriber routes and the static routes of a named table |

`0x10` puts Ze's routes ahead of what Linux learned and behind steering. At `0x0f`
an IP route would hide the steering of its prefix, for example one a restart left
in VPP, and the traffic would leave without its SRv6 header. No number is ahead of
`lcp-rt` and behind steering, so a Linux route somebody typed still hides Ze's.
<!-- source: internal/plugins/fib/vpp/routesource.go -- fibSourcePriority -->
<!-- test: internal/plugins/fib/vpp/routesource_test.go TestFibSourcePriorityBehindSteering -->
<!-- test: internal/plugins/fib/vpp/tables_srv6_test.go TestVPPSRv6SteeringStaysAheadOfIPRoute -->

Being ahead of the API clients changes no static route against a learned one. In
the main table the system RIB gives `fib-vpp` one route for a prefix, static or
learned.
<!-- test: internal/component/sysrib/sysrib_test.go TestStaticWinnerLeavesNoFibVPPRoute -->

Two runtime checks, answered by the running `fib-vpp`, report what the order
hides. Both are warnings.

| Check and code | Finding | Fix |
|----------------|---------|-----|
| `fib-vpp-source-priority`, `doctor-fib-vpp-source-priority` | VPP still holds `ze-fib-vpp` at the `0x80` an older Ze registered it with. VPP never changes the priority of a source, and a second source of that name would leave the routes of the first outside the sweep, so Ze uses the one it finds. Until VPP restarts, every Linux route hides Ze's | `sudo systemctl restart 'ze-vpp@*.service'` |
| `fib-vpp-linux-routes`, `doctor-fib-vpp-linux-route` | A route typed in Linux hides a route Ze installed: the prefix, the VPP table, and whether VPP forwards by it or drops the traffic. 32 routes, one finding each, and a count of the rest. When VPP does not list its routes, one finding says that Ze cannot tell | `ip route del <prefix>`, with `table <n>` outside VPP table 0 |

The second check asks VPP again each time. It finds `lcp-rt` in `fib_source_dump`,
sends `ip_route_v2_dump` with that source for each table, and keeps the prefixes
that Ze also installed and does not steer. VPP answers with the few routes typed by
hand, so a large FIB is not copied to Ze, but it still walks each table once for
the answer. The writer sends no route meanwhile, because the two share a channel.
VPP lists only the prefixes it forwards by `lcp-rt`, so a connected prefix gives no
finding. Ze reads the type of each path to tell whether VPP drops. The check itself has
not been run against a real VPP. With no `lcp-rt`, or no
route installed, no table is asked.
<!-- source: internal/plugins/fib/vpp/doctor_source_order.go -- sourcePriorityDoctorFindings, linuxRouteDoctorFindings, linuxRoutesHidingOurs, dropsTraffic -->
<!-- source: internal/plugins/fib/vpp/routesource.go -- openRouteSource, findFibSource, dumpSourceRoutes -->
<!-- test: internal/plugins/fib/vpp/routesource_test.go TestFibSourceOlderPriorityReported, TestFibLinuxStaticRouteReported, TestFibLinuxRouteThatHidesNothing, TestFibLinuxRouteFixNamesItsTable, TestFibLinuxRouteDumpFailureReported -->

## The sweep

A VPP that runs on without Ze keeps its FIB, and `fib-vpp` does not flush on stop, so the
routes a previous writer installed keep forwarding after a restart. The writer
removes them with `fib-kernel`'s stale-mark-then-sweep. This is about a VPP in its
systemd unit when Ze restarts as planned, and about any VPP whose Ze was killed. A stop of
Ze ends VPP, and its FIB goes with it. At the start `fib-vpp`
does not compare what VPP kept with what Ze installed, so it has no
`PreservesForwardingState`, and BGP claims no preserved forwarding for a router that
runs it.
<!-- source: internal/component/vpp/lifecycle.go -- stopAndCleanupActive, startSystemdVPPInstance -->
<!-- test: internal/plugins/fib/vpp/rfc4724_stop_test.go TestVPPKeepsItsRoutesWhenThePluginStops -->

The steps of the sweep:

1. On initial connect or full VPP restart (`vpp/connected` or `vpp/reconnected`),
   before installing anything or requesting replay, the writer declares a long
   read via `BeginLongRead` while listing every route of all IPv4 and IPv6 tables
   (`markStale`). It marks the routes of its source, and apart from them the
   prefixes under which another source can hide one
   ([below](#a-leftover-that-another-source-hides)). On fast Form 1 reconnect with live
   VPP state intact (`vpp/adopted`), the writer issues **no** `ip_route_v2_dump`;
   instead `snapshotAdoptedMarks` seeds its stale marks from the retired
   writer's installed IP routes, MPLS table-0 labels, labeled pushes, and
   unfinished `mayHold` failures (`markStaleKeys`), and takes over the hidden
   prefixes that writer had not swept yet (`markHiddenKeys`).
2. The writer asks the system RIB, and the label sources, for a replay. The
   request to the system RIB carries a token of the writer (`sysribReplayToken`),
   and is sent again every 30 seconds until its answer comes. A route this run
   adds or removes is claimed and spared. `fib-vpp` holds VPP's `fib-vpp`
   recovery condition until that answer has come and the queued batches are in
   VPP.
3. The writer removes each still-unclaimed route of a network instance when the
   schedule it shares with `fib-kernel` says so
   ([One stale sweep for each network instance](README.md#one-stale-sweep-for-each-network-instance)).
   When BGP says nothing of the instance, that is when the answer of step 2 has
   come. While BGP defers its route selection the routes stay. After
   `selection-complete` they go when the system RIB answers a replay request that
   the writer first sent after that event, also when BGP waited for nothing there.
   Without a `selection-deferred` before it, no route goes earlier than 30 seconds
   (`labelSweepDelay`) after the writer started. BGP's bound and 5 minutes for an
   answer limit the wait.
4. After the last instance the writer removes the unclaimed label routes, and
   `fib-vpp-srv6` starts to report the steering left in a former main table
   (`finishReplayWindow`).

The writer sends VPP every queued route before each sweep, so a route that waits
in the batcher is claimed first. The sweep of one instance leaves the marks of the
others. A route in a VPP table that no configured instance has, such as a former
`fib vpp table-id`, goes with the default instance.

When a table cannot be read on an initial/restart mark dump, nothing is marked:
a partial list would let the sweep remove part of what a previous run left and
report the rest as gone.

### A leftover that another source hides

A route a previous run left can have a prefix that is also connected, steered, or typed
by hand in Linux. VPP forwards by the other route and lists the prefix under that source
alone. It would forward by the leftover once the other route goes. No VPP request says
whether `ze-fib-vpp` has a route there, so the writer asks VPP to remove one without
knowing:

| Question | Answer |
|----------|--------|
| Which prefixes | Each one whose source has the priority of `ze-fib-vpp` or a lower number, or is unknown to Ze. A source behind `ze-fib-vpp` forwards only where Ze has no route |
| When | After the known leftovers of the same network instance. A route this run adds or removes first is spared |
| What it costs VPP | No walk beyond the one of each table that the known leftovers need. VPP sends Ze every route it has instead of Ze's alone. A removal does not stop forwarding |
| What it costs the writer | One request for each prefix: a few for each interface address, and as many as Linux copies when a full table is typed or `static` there. They go 256 at a time. The writer's lock is free in between, and routes that wait are sent first |
| When VPP has no route of Ze there | Success, `NO_SUCH_ENTRY` and `NO_SUCH_FIB` all mean that nothing is left |
| When VPP refuses or does not answer | One error in the log and one doctor finding, with the number of prefixes and no prefix named, because nobody knows of a leftover there |

Such a prefix is not a known leftover. `show fib vpp` does not list it, the log does not
count it, and the drift check does not leave it out: a route of Ze that comes to light
there before the sweep is `extra`.
<!-- source: internal/plugins/fib/vpp/routesource.go -- readLeftovers, canHide, sweepHiddenRoutes, sweepHiddenChunk, hiddenFailures -->
<!-- test: internal/plugins/fib/vpp/rfc4724_hidden_leftover_test.go TestVPPHiddenLeftoverGoesWithItsInstance, TestVPPMarksTheLeftoversAnotherSourceHides, TestVPPHiddenRemovalAnswers, TestVPPHiddenMarksNeedAWholeDump, TestVPPAdoptedWriterSweepsHiddenLeftovers, TestVPPHiddenSweepLetsRoutesThrough -->
<!-- test: internal/plugins/fib/vpp/hidden_leftover_deployment_integration_linux_test.go TestVPPHiddenLeftoverDeployment -->

The sweep ends when the connection to VPP is gone. The leftovers it did not reach
are reported with the ones it could not remove. The next writer takes the hidden
prefixes over, or reads VPP again.
<!-- source: internal/plugins/fib/vpp/routesource.go -- sendRoute, claim, sweepInstanceRoutes, sweepTables, markStale, markStaleKeys -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- snapshotAdoptedMarks, newSweepSchedule, settleRoutes, recoveryPending -->
<!-- source: internal/component/sysrib/stalesweep/schedule.go -- Schedule -->
<!-- test: internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go TestVPPStaleRouteOutlivesTheSelectionDeferral, TestVPPStaleSweepIsBounded, TestVPPSweepsEachInstanceAlone, TestVPPAdoptedSweepWaitsForItsReplay, TestVPPFirstReplayIsAskedUntilAnswered -->
<!-- source: internal/plugins/fib/vpp/register.go -- runFibVPPWithOpeners, checkFibVPPRecovery, openFibVPPWriterAdopted -->
<!-- source: internal/plugins/fib/vpp/route_failure.go -- claimLeftoverLocked -->
<!-- test: internal/plugins/fib/vpp/routesource_test.go TestSweepKeepsWantedRouteThatFailed, TestMarkDumpIsADeclaredLongRead -->
<!-- test: internal/plugins/fib/vpp/register_test.go TestAdoptedReplaysWithoutDump, TestAdoptedSweepsRouteWithdrawnWhileFenced, TestAdoptedSweepsLabeledRouteAndPush, TestFibVPPRecoveryWaitsForReplayCompleteAndDrain -->

## Doctor

The runtime check `fib-vpp-stale-routes`, answered by the running `fib-vpp`,
reports under `doctor-fib-vpp-stale-route` (error):

| Finding | Fix |
|---------|-----|
| A route a previous run left that VPP refused to remove or did not answer for, with the error, until this run installs or removes the prefix | a restart of Ze |
| IP tables the writer could not read when it opened | a restart of Ze |
| The number of prefixes where VPP did not carry out the removal of a leftover that another source can hide | a restart of Ze |
| A writer that could not open because VPP gave it no FIB source | a VPP release serving `fib_source_add` and `ip_route_add_del_v2`, then a restart of Ze |

The finding's fix words the restart for this process (`staleRouteFix`, which is
`privilege.RestartRemedy`): `sudo systemctl restart ze` only when ze runs under ze.service, otherwise `ze signal stop`, then a start the way ze was started.

It lists at most 32 routes, one finding each, and counts the rest in one more
finding. While no writer is open for any other reason it answers no finding:
VPP being unreachable is the vpp component's own report.

<!-- source: internal/plugins/fib/vpp/routesource.go -- fibSourceName, fibSourcePriority, openRouteSource, sendRoute, markStale, sweepTables, sweepInstanceRoutes -->
<!-- source: internal/plugins/fib/vpp/register.go -- openFibVPPWriter, answerDoctorCheck -->
<!-- source: internal/plugins/fib/vpp/doctor_route.go -- staleRoutesCheckDecl, staleRouteDoctorFindings -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- run -->

The mark and the claim are by table and prefix. A prefix announced again in one
table does not keep its leftover in another.
<!-- test: internal/plugins/fib/vpp/tables_test.go TestVPPSweepPerTableAndPrefix -->

## The VPP table of each route table

Two numbers are called a table id here. The system RIB publishes a **route
table**: `254` for the main table, or the number of a network instance table. The
writer programs a **VPP table**. It maps one to the other once, when a change
enters `processEvent`, and every number it keeps after that is a VPP table:

| Route table | VPP table |
|-------------|-----------|
| `254` | the one `fib vpp table-id` names, 0 by default |
| `1000` to `1999` | the one with the same number |
| any other, or no table named | none: the change is refused and logged, and `ze show doctor` reports a refused announcement |

Past the mapping, 0 is VPP table 0 and nothing else, and a configured 254 is VPP
table 254. An add or a delete goes to exactly the table it names, and deleting
an absent route removes nothing.

A route is also refused when its next hop names such a table. `ze show doctor`
reports each refused route under `doctor-fib-vpp-route-refused`, until the route
is withdrawn or announced with tables that map. The finding of a route that named
no table stays until it is withdrawn without one, or Ze restarts.

The verify refuses `fib vpp table-id` inside `1000` to `1999`. Main routes there
would share a VPP table with the network instance of that number.

IP routes, labeled routes and SRv6 steering are each owned by prefix and VPP
table, so one prefix in two tables is two routes. `show fib vpp` names the VPP
table of every row, 0 included. VRF egress `OpPop` entries (`(mpls-fib, entry)`)
also map their `TableID` (`1000..1999`, or `254`) through `vppTableOf` onto the
S=1 DEAG `FibPath.TableID` (with `SwIfIndex = ~0`, preserving `hasIPTable: true`
in `addLabelRoutes`), relying on the VRF IP table already created via
`ip_table_add_del` (`docs/architecture/mpls/mpls-kernel.md`).
<!-- source: internal/plugins/fib/vpp/mplsentry.go -- addLabelEntryLocked -->
<!-- source: internal/plugins/fib/vpp/mpls.go -- addLabelRoutes, labelRoute -->

A path with a gateway and no device names the VPP table the gateway is looked up
in: the one of the entry's next-hop table when it names one, otherwise the
route's own. A path with a device names the device and no table. A discard path
names no table. The same holds for each equal-cost member, each LFA/TI-LFA
backup path, and for a labeled route.

A route can change between a labeled path, a group of equal-cost paths, a plain
path, a primary-plus-backup route, and a discard. Each announcement goes by what
it asks for, not by what the writer holds. It is one add under `ze-fib-vpp`, in
the same table and without the multipath flag, so its path list replaces the one
VPP holds. A route that loses its label is then an IP route, and VPP stops
pushing the label. A withdrawal names no path, so it goes by what the writer
holds.

When `BestChangeEntry.Backup` carries precomputed OSPF LFA or TI-LFA backup
paths, `fib-vpp` installs them natively under `ze-fib-vpp` alongside the primary
or ECMP path(s) in the same `ip_route_add_del_v2` path list using
`FibPath.Preference`: primary and ECMP paths carry `0` (`fibPathPreferencePrimary`),
and valid backup paths carry `1` (`fibPathPreferenceBackup`, plus uniform-mode
MPLS repair label stacks via `applyPathLabels` when supplied). Single-path
labeled routes carrying `Backup` bypass `processMPLSChange` (`singlePathPush`
returns `false`) so `addRichRoute` installs both the primary labeled path and the
backup path together; a route with no valid primary path is refused even when
`Backup` is non-empty. `FibPath.Weight` stays dedicated to ECMP load sharing
and is unaffected by `BestChangeEntry.Metric`.

**Ze uses one label stack for each next hop of a route.** Two L3VPN paths to different
routers can leave through the same gateway with different labels. VPP keeps one stack for
that gateway, and sends the flows of the other path out with no label, so they are lost.
Ze therefore sends one of the two stacks: that of the first primary path in the order of
the route. All flows through the gateway then carry it, and the other router gets none of
them. A path with labels and one without, through one gateway, count as two stacks. So
does a backup through the gateway of its own primary. Two paths have the same next hop
when the interface, the protocol and the gateway are the same, and without an interface
also the lookup table. Of two paths with equal labels one is sent, because the second
adds no next hop. A route with no label keeps all its paths. `fib-vpp` logs the first
route that loses a path, once for each writer.
<!-- source: internal/plugins/fib/vpp/routesource.go -- sendRoute, oneStackPerNextHop -->
<!-- test: internal/plugins/fib/vpp/labelstack_test.go TestFibVPPOneLabelStackPerNextHop, TestFibVPPLeftOutStackLoggedOnce -->

A discard keeps no label, no SRv6 SID, and no backup path, although BGP can
leave them on a route it honors `BLACKHOLE` for: a push, a steering, or a
backup would forward the traffic.
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- isSinglePathMPLS, singlePathPush -->
<!-- source: internal/plugins/fib/vpp/backend.go -- addRichRoute, toFibPath -->
<!-- test: internal/plugins/fib/vpp/tables_test.go TestVPPLabeledRouteLosesItsLabel, TestVPPLabeledRouteBecomesAGroupAndBack, TestVPPLabelLossThatFailsIsRetried, TestVPPDiscardReplacesSteering -->
<!-- source: internal/plugins/fib/vpp/tables.go -- vppChangeOf, vppTableOf, refuseInstanceTable -->
<!-- source: internal/plugins/fib/vpp/doctor_refused.go -- noteTableVerdictLocked, refusedRouteDoctorFindings -->
<!-- test: internal/plugins/fib/vpp/doctor_refused_test.go TestFibVPPReportsARefusedRoute, TestFibVPPRefusedRouteClears -->
<!-- test: internal/plugins/fib/vpp/tables_test.go TestVPPMainMapsToConfiguredTable, TestVPPPerTableRouteIdentity, TestVPPPathTableFromNextHopTable -->
<!-- test: internal/plugins/fib/vpp/fibvpp_test.go TestFibVPPMetricDoesNotChangePathWeight, TestFibVPPBackupHandling -->

## A committed table-id waits for the next writer

The VPP table of the main table is the same for the whole life of a writer. A commit of
`fib vpp table-id` stores the value and opens no writer. The next restart opens
its writer with the stored value, when VPP connects or Ze starts.

The value is an atomic, outside the lifecycle lock. A restart holds that lock
while it waits for VPP, and the event path holds it for a whole route batch,
while an apply has one second. A commit that waited for the lock would be rolled
back during a VPP reconnect.
<!-- source: internal/plugins/fib/vpp/register.go -- runFibVPPWithOpener -->
<!-- test: internal/plugins/fib/vpp/table_pending_test.go TestFibVPPCommitDoesNotWaitForVPP -->

The commit does not reopen the writer by itself. The sweep lists the routes under
`ze-fib-vpp` only, and an SRv6 steering entry is not under that source. The next
main-table change of a prefix removes its steering from the old table
(`docs/architecture/fib/fib-depth-4-srv6.md`, "Ownership and restart"), but the
steering of a prefix no message names stays. After the last sweep,
`ze show doctor` reports that steering under `doctor-fib-vpp-srv6-former-table`.

The runtime check `fib-vpp-table-id` reports the difference instead, as a warning
under `doctor-fib-vpp-table-id-pending`, with a restart of Ze as the fix. It is
silent while there is no writer, because the next one opens with the committed
table. Before sweeping stale routes on a non-zero writer table, `sweepTables`
queries `ip_table_dump` via `hasIPTable`: if that table is absent (or `ip_table_dump`
cannot be read), the sweep skips deleting and preserves tracked routes in `stale`,
and `fib-vpp-table-id` surfaces `doctor-fib-vpp-table-missing` until VPP reports
the table.

<!-- source: internal/plugins/fib/vpp/doctor_table.go -- tableIDCheckDecl, tableIDDoctorFindings -->
<!-- test: internal/plugins/fib/vpp/table_pending_test.go TestFibVPPDoctorReportsAPendingTable -->

## Route batching and lock-free reload

`fib vpp batch-size` (`1..65535`, default `256`) and `fib vpp batch-interval-ms`
(`1..60000` ms, default `10`) are stored atomically outside the lifecycle lock
(`atomicBatchConfig`), following the same non-blocking pattern as `table-id`,
so live commits and rollbacks never wait on VPP reconnects or restart the
writer. Each change wakes the running writer's single `fibVPP.run` goroutine
over a buffered-1 wakeup channel.

Incoming `(system-rib, best-change)` entries are coalesced in place by
`(routeTable, prefix)` in `routeBatcher` while preserving first-seen slot order
(keeping covering routes ahead of dependent routes) and preserving withdrawals
(`Install + Remove -> Remove`) so an earlier flushed chunk or former-main SRv6
steering is never stranded. A single reusable timer armed on the empty-to-non-empty
transition flushes partial batches after `batch-interval-ms` without resetting
on trickle arrivals; chunks of at most `batch-size` entries release `f.mu`
between chunks so `show fib vpp`, runtime doctor checks, and synchronous
`(mpls-fib, entry)` handling never starve. Setting `batch-size 1` dispatches
immediately when nothing is queued or in flight. Before each sweep, and before
the answer of the first replay counts, `fibVPP.run` drains all queued coalesced
entries (`settleRoutes`), so replayed routes are claimed before stale removal
runs; on writer retirement or context cancellation, pending entries are discarded
immediately.
<!-- source: internal/plugins/fib/vpp/batcher.go -- atomicBatchConfig, routeBatcher, coalesceChange -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- enqueueEvent, runBatchLoop, drainAllQueued -->
<!-- test: internal/plugins/fib/vpp/batcher_test.go TestFibVPPBatcherCoalescesPreservingOrder, TestFibVPPBatcherBoundedChunkAndLockRelease, TestFibVPPBatcherTimerDoesNotResetOnTrickle, TestFibVPPBatcherDrainsBeforeStaleSweep, TestFibVPPBatcherDiscardsOnRetireOrCancel -->
<!-- test: internal/plugins/fib/vpp/config_tx_test.go TestFibVPPBatchConfigLiveReload -->

## The bound on each VPP reply

The writer sets a reply timeout on its GoVPP channel before the first request.
GoVPP's own default is 0, which means no bound, and the writer waits for replies
under the lifecycle lock. `ze.fib.vpp.reply-timeout` sets it: 10 seconds by
default, held between 1 second and 60 seconds. `ze_fibvpp_reply_timeouts_total`
counts each request of the writer, and of its drift check, that VPP left unanswered.
<!-- source: internal/plugins/fib/vpp/register.go -- openFibVPPWriterOn -->
<!-- source: internal/plugins/fib/vpp/reply_timeout.go -- vppReplyTimeout, countReplyTimeout -->
<!-- test: internal/plugins/fib/vpp/table_pending_test.go TestFibVPPWriterBoundsEveryReply -->

**A missing answer does not end a batch. A lost connection does.** The writer
keeps the number of the connection it opened on
(`Connector.ConnectionGeneration`), and `writerChannel` sends nothing once that
number has changed. GoVPP does not notice the loss, so each request would
otherwise wait for the whole bound. The rest of the batch is recorded as
unanswered, and the writer that opens on the next connection asks for every route.
While the connection is up, the writer goes on route by route and can wait for the
bound at each one, because nothing would send the rest again. A label batch, the
removal of the labels of one source and both sweeps follow the same rule.
<!-- source: internal/plugins/fib/vpp/reply_timeout.go -- writerChannel, connectionLostSince -->
<!-- source: internal/plugins/fib/vpp/mplsentry.go -- handleMPLSEntry, delLabelSourceLocked -->
<!-- test: internal/plugins/fib/vpp/apply_test.go TestFibStopsBatchWhenConnectionIsGone, TestConnectionLostSince -->

**A refusal is an answer.** GoVPP returns the non-zero `retval` of a reply as an
error of `ReceiveReply` (`api.VPPApiError`), like the errors that mean no answer
came. `mutationError` tells them apart. Only a missing or unreadable answer carries
`errVPPMutationUncertain`, which blocks later changes while an SRv6 route becomes an
IP route (`docs/architecture/fib/fib-depth-4-srv6.md`, "Ownership and restart").
<!-- source: internal/plugins/fib/vpp/reply_timeout.go -- mutationError, errVPPMutationUncertain -->
<!-- test: internal/plugins/fib/vpp/routesource_test.go TestFibRefusalIsNotUncertain -->

## The drift check

`show system drift` compares VPP with what Ze installed, under the subsystem
`fib-vpp`. The check lists the routes of `ze-fib-vpp` in every IP table, then MPLS
table 0 ([mpls-kernel.md](../mpls/mpls-kernel.md#the-drift-check-of-label-entries-on-vpp)),
and reports each route that is missing, extra, or has other paths. It changes
nothing in VPP.

**Worker threads keep forwarding during a dump on Ze's patched VPP.** Upstream
VPP takes the worker barrier during `ip_route_v2_dump`, `ip_table_dump`,
`ip_route_lookup_v2`, `mpls_route_dump`, and `fib_source_dump`. Ze's patch
`third_party/vpp-patches-v26.06/0114-fib-mp-safe-route-dumps.patch` marks those
read-only FIB query handlers MP-safe (`is_mp_safe = 1`), so worker threads keep
forwarding packets uninterrupted during `fib-vpp` drift checks, startup stale
sweeps, and `fib-vpp-linux-routes` (`show doctor`). A full-table check still
keeps main thread 0 busy for the duration of the dump (4.5 seconds measured at
1,000,000 IPv4 routes and 600 tables;
[vpp-deployment-reference.md](../../research/vpp-deployment-reference.md),
"Facts"), so control-plane API handlers serialize behind it, and on
single-threaded VPP (`workers 0`) thread 0 is also the forwarding thread
(`system diagnostics drift-interval 0` disables periodic sweeps). The declared
long read keeps the alive test from taking main-thread silence for a loss. Two
checks never run together. A check has 15 seconds. One that still waits for its
turn when its caller stops waiting does not run, so a caller that tries again
adds no further main-thread work.

**A commit does not wait for the check.** The check runs on a worker of its own, beside the
other callbacks of the plugin (`OnConcurrentDriftCheck`), because a commit has one second.
It takes no lock of the writer for longer than it needs to copy state. What needs an
answer of VPP still waits for VPP, which answers nothing while it lists a table:

| Callback | While VPP lists a full table |
|----------|------------------------------|
| Verify, apply, rollback and commit of `fib vpp` | Answered at once |
| The retirement of a network instance that has routes | Waits for VPP to take out the routes, so for the rest of that table. This can outlast the time the commit has, and the commit is then rolled back |
| `show fib vpp` and the doctor checks | Answered at once, unless a route change waits for VPP and holds the writer's lock, or the check asks VPP itself |
| The removal of `fib-vpp` | Acknowledged at once. The plugin ends when VPP has listed the table it is at, and the check asks for no other one. A removal in the middle of a table of 1,000,000 routes takes up to about 4 seconds |

Nothing that such a callback changes is drift:

| What happens beside the check | Why it gives no finding |
|-------------------------------|-------------------------|
| A commit of `fib vpp` | It sends VPP no route. The record holds what VPP acknowledged, not the configuration |
| A network instance is retired | The table leaves the record, so the answer is `unavailable` |
| A rollback asks for a replay | Each route is noted as moving before it is sent, and is not judged |
| The writer is replaced or adopted | The old writer is retired before the next one opens, and the answer of a retired writer is `unavailable` |
| The connection is lost | `unavailable` |
| The plugin stops | The caller gets an error and no result |
<!-- source: internal/plugins/fib/vpp/drift.go -- checkDriftWhile, checkChannel -->
<!-- source: internal/plugins/fib/vpp/drift_record.go -- sentRecord.moving, sentRecord.forget -->
<!-- source: pkg/plugin/sdk/sdk_drift_check.go -- OnConcurrentDriftCheck -->
<!-- test: internal/plugins/fib/vpp/drift_beside_commit_test.go TestFibVPPCommitDoesNotWaitForTheDriftCheck, TestFibVPPRetireBesideTheDriftCheck, TestFibVPPDriftCheckStops -->

**What is compared.** `sendRoute` and `sendLabelRoute` record the paths of every add
VPP acknowledged, as they were sent, and drop the record when VPP acknowledges the
removal. The record is the paths and not the change, because an interface is resolved
when the route is sent. It costs about 100 bytes for each route, and routes with the
same paths share one copy of them. Ze judges each listed route as it arrives and keeps
no list.

A difference counts only in a field that a live VPP gives back as Ze sent it
(`TestVPPDriftDeployment`):

| Path Ze sent | Compared |
|--------------|----------|
| A gateway through an interface | gateway, interface, labels in order, primary or backup |
| A gateway without an interface | gateway, the table it is looked up in, labels in order, primary or backup |
| An interface without a gateway | protocol, interface |
| A lookup in another table, or a label popped into a table | protocol, table |
| A discard | its type: blackhole, unreachable or prohibit |

The order of the paths and their weight never count. Two answers of VPP differ from the
request without a difference in forwarding, and the check reads both forms as one: a
discard comes back with no interface where Ze sends interface 0, and an egress pop comes
back without the Implicit NULL label.

**A route that another source hides.** VPP does not list it under `ze-fib-vpp`. For each
IP route that is not listed, the check asks VPP for exactly that prefix
(`ip_route_lookup_v2`), after the dumps:

| VPP answers with | Ze's route is |
|------------------|---------------|
| no entry, or an entry of `ze-fib-vpp` | `missing` |
| a source behind `ze-fib-vpp` in priority | `missing`, because VPP would forward by Ze's route if it held it |
| another source | not judged, and not counted in `checked` |
| another error | unknown, so the check answers `error` |

A check asks for at most 1,024 routes. When more are not listed, it asks for none and
counts all of them as `missing`. A steered prefix is left out from the start, because
steering is always ahead of Ze's IP routes.

**What is left out.** A leftover of a previous run, a route or label VPP would not
remove, and a route that failed have their own doctor checks. A route VPP did not answer
for is unknown. SRv6 steering is not under `ze-fib-vpp`, so this check does not cover it
and never lists it as extra.

**When Ze cannot tell, the answer is `unavailable` and never `clean`**: no writer, no
connection or another one, a system RIB that did not answer the first replay, routes that
wait in the batcher, or no MPLS table 0. A connection lost or a
writer replaced during the check gives the same answer. Any other failed dump is an
`error` with its cause.

**Its own channel.** A GoVPP channel carries one request at a time, so a dump on the
writer's would stop route programming until VPP had listed every table. The check opens a
channel, closes it at the end, and gives it the reply bound and the connection number of
the writer. The routes that change meanwhile are noted before they are sent and are not
judged. More than 65,536 of them, or a table that leaves VPP, make the answer
`unavailable`.

Findings are in order of table and prefix, then of label. 64 are listed, and
`drifted-count` counts all.
<!-- test: pkg/plugin/sdk/sdk_drift_check_test.go TestConcurrentDriftCheckHoldsNoConfigCallback, TestConcurrentDriftCheckDropsAbandoned -->
<!-- test: internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go TestVPPDriftFullTableDeployment, TestVPPDriftDoesNotStopForwarding -->
<!-- source: internal/plugins/fib/vpp/drift.go -- answerDriftCheckWhile, checkDriftWhile, beginDriftCheck, compareWithVPP, judgeUnlisted, hiddenRoute, driftFindings -->
<!-- source: internal/plugins/fib/vpp/drift_record.go -- sentRecord, routeForm, appendPath, describeForm -->
<!-- source: internal/plugins/fib/vpp/routesource.go -- sendRoute, dumpSourceRoutes, leftover -->
<!-- source: internal/plugins/fib/vpp/register.go -- runFibVPPWithOpeners, engineRegistration, checkChannelOpener -->
<!-- test: internal/plugins/fib/vpp/drift_test.go TestFibVPPIPAndMPLSDrift, TestFibVPPDriftUnlistedRoute, TestFibVPPDriftLookupBound, TestFibVPPDriftFollowsTheWriter, TestFibVPPDriftLeavesOutWhatIsReportedElsewhere, TestFibVPPDriftUnavailable, TestFibVPPDriftDumpFailure, TestFibVPPDriftChangeDuringTheDump, TestFibVPPDriftLongRead, TestFibVPPDriftCap, TestFibVPPDriftCheckWiring -->
<!-- test: internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go TestVPPDriftDeployment -->

## A route VPP did not take

sysrib publishes a best route once, so a route that failed is not sent again until
sysrib publishes it again or VPP reconnects. No timer sends it. Until then the
writer keeps one record for it, by prefix and VPP table, with one of three reasons:

| Reason | When |
|--------|------|
| VPP did not answer | the bound passed, or the request was not sent because the connection is gone |
| VPP refused the route | VPP answered with an error |
| `fib-vpp` could not carry it out | any other error. SRv6 ownership that could not be reconciled is one: it ends the batch, and every route of the rest is recorded |

`show fib vpp` lists each recorded route with `skipped` and `skip-reason`. Its next
hop is the one VPP last confirmed, or the one that failed when VPP confirmed none.
The runtime check `fib-vpp-route-failures` reports the record under
`doctor-fib-vpp-route-failed` (error): 32 routes, one finding each, and a count of
the rest, with a restart of Ze as the fix. It leaves out a route that
`fib-vpp-srv6` already reports.

A later change of the route that succeeds clears its record. A withdrawal that
failed is recorded only when VPP can hold a version of the route. A new writer
starts with no record, and the replay fills it again.

Two kinds of failure are not in the record. A route refused because of the table it
names is reported by `fib-vpp-refused-routes`. A label entry that failed is answered
to its producer, whose own check reports it.

The loss of the connection does not retire the writer. Until VPP connects again,
`show fib vpp` answers what that writer knew, and marks only the routes that change
in the meantime.
<!-- source: internal/plugins/fib/vpp/route_failure.go -- routeFailure, failureReasonOf, noteOutcomeLocked, reconciliationFailedLocked, connectionLostLocked -->
<!-- source: internal/plugins/fib/vpp/doctor_reply_timeout.go -- routeFailuresCheckDecl, routeFailureDoctorFindings -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- showInstalled -->
<!-- source: internal/plugins/fib/vpp/register.go -- runFibVPPWithOpener -->
<!-- test: internal/plugins/fib/vpp/apply_test.go TestFibReportsWedgedDataplane, TestRejectionIsNotAWedgedDataplane -->
<!-- test: internal/plugins/fib/vpp/srv6_lifecycle_repair_test.go TestFibRecordsRoutesDroppedBySRv6 -->

## Dynamic network-instance retirement and `NO_SUCH_FIB`

During a configuration commit that deletes or rebinds a named network instance,
`fib-vpp` participates in Phase 2 `OperationSectionRetire` before Zone 2 tears down
VPP IP tables. `retireTables` purges queued `routeBatcher` entries for each retired
route table, deletes installed IP, labeled, and SRv6 routes in the corresponding VPP
table, and clears `installed`, `mplsInstalled`, `srv6Installed`, `routeFailures`,
`srv6Refusals`, `tableRefusals`, and `routeSource` leftovers so reusing the table ID
starts clean. If the commit rolls back after retirement, `OnConfigOperationRollback`
emits `(system-rib, replay-request)` so active routes reinstall into the restored table.

If Zone 2 `DeleteInstanceTable` still races ahead of a withdrawal or stale-route
sweep, VPP returns `api.NO_SUCH_FIB`. `delVPPRoute`, `processMPLSChange`,
`removeSRv6Fallback`, `delSRv6Steer`, and `routeSource.sweepTables` treat
`NO_SUCH_FIB` on withdrawals as idempotent cleanup and purge remaining tracking for
non-main tables via `purgeTableLocked`, while `VerbInstall` and `VerbReplace`
still fail and record `routeFailures` when VPP refuses a missing table.
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- isNoSuchFIB, delVPPRoute, retireTables, purgeTableLocked -->
<!-- source: internal/plugins/fib/vpp/batcher.go -- routeBatcher.purgeTable -->
<!-- source: internal/plugins/fib/vpp/routesource.go -- routeSource.purgeTable, routeSource.sweepTables -->
<!-- source: internal/plugins/fib/vpp/srv6.go -- removeSRv6Fallback, govppSRv6Backend.delSRv6Steer, govppSRv6Backend.steer -->
<!-- source: internal/plugins/fib/vpp/register.go -- engineRegistration, runFibVPPWithOpener -->
<!-- test: internal/plugins/fib/vpp/vrf_purge_test.go TestFIBVPPClearsNoSuchFIBAndTablePurge, TestFIBVPPSectionRetireRegistration -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| GoVPP's binding of VPP's FIB path carries a table id (`FibPath.TableID`, wire name `table_id`). | vendor/go.fd.io/govpp/binapi/fib_types/fib_types.ba.go FibPath | verified: the field was read in the vendored binding | 2026-12-21 |
| VPP looks a path's next hop up in the IP table the path's `table_id` names only when the path names no interface (`sw_if_index` is all ones), and it refuses a table it does not hold. A path that names an interface leaves by that interface, and VPP does not consult its `table_id`. | https://github.com/FDio/vpp v26.06 src/vnet/fib/fib_api.c fib_api_path_decode | verified: read in the VPP v26.06 source, not run | 2026-12-21 |
| `ip_route_v2_dump` with `src` set does not list a prefix that another source forwards, even when `src` has a route for it. | internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go TestVPPDriftDeployment | verified: run on VPP v26.06 in `ze-vpp-deployment:latest`. Ze's route for `198.51.100.0/24`, which was also connected, was accepted and not listed | 2027-01-01 |
| `ip_route_v2_dump` with `src` 0 lists each prefix of the table once, and names the source that forwards it. | internal/plugins/fib/vpp/hidden_leftover_deployment_integration_linux_test.go TestVPPHiddenLeftoverDeployment | verified: passed on VPP v26.06 on 2027-01-01 | 2027-01-01 |
| `ip_route_add_del_v2` with `is_add` 0 and a `src` that has no route for the prefix changes nothing of the other sources. | internal/plugins/fib/vpp/hidden_leftover_deployment_integration_linux_test.go TestVPPHiddenLeftoverDeployment | verified: passed on VPP v26.06 on 2027-01-01, where VPP answered success for a prefix Ze had no route for | 2027-01-01 |
| When two paths of one route have the same gateway, interface and preference and different labels, VPP pushes the labels of the first path only. The second path forwards as plain IP, with no label, and `ip_route_v2_dump` gives it back without labels. | internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go TestVPPDriftDeployment | verified: run on VPP v26.06 in `ze-vpp-deployment:latest` with the stacks 420 520 and 410 510. `show ip fib` listed one label extension and two buckets: one pushed 420 520, the other was `ipv4 via 192.0.2.2 pg0` | 2027-01-01 |
| A route dump never gives back that a label is uniform: `is_uniform` is 0 in each answer where Ze sent 1. `ip_route_v2_dump` and `mpls_route_dump` both do so. | internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go TestVPPDriftDeployment | verified: run on VPP v26.06 in `ze-vpp-deployment:latest`, each labeled path of the run | 2027-01-01 |
| `mpls_route_dump` gives no label for a path without a gateway that was sent with the single label Implicit NULL (3), at both values of the S bit. It gives label 3 back for a path with a gateway. | internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go TestVPPDriftDeployment | verified: run on VPP v26.06 in `ze-vpp-deployment:latest`, four egress pops and one penultimate pop | 2027-01-01 |
| `ip_route_v2_dump` gives a drop, unreachable or prohibit path back with `sw_if_index` all ones where it was sent with 0. The type and the protocol come back as sent. | internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go TestVPPDriftDeployment | verified: run on VPP v26.06 in `ze-vpp-deployment:latest`, three IPv4 discards and one IPv6 blackhole | 2027-01-01 |
