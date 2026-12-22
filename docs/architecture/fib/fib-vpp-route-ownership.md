# fib-vpp route ownership and the stale IP route sweep

How `fib-vpp` tells the IP routes it installed in VPP from every other
owner's, and how a writer that opens after a Ze restart removes the ones a
previous run left. The label table has its own sweep, in
`docs/architecture/mpls/mpls-kernel.md`, "Label routes a previous run left in
VPP".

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
| Register it when absent | `fib_source_add` (priority `0x80`) | `fib_source_allocate` gives a new id, even for a name it holds, so the writer looks the name up first: every Ze run against one VPP process shares the source |
| Install or remove a route | `ip_route_add_del_v2` with `src` set | Adds or removes that source's contribution to the entry; `src` 0 would mean `FIB_SOURCE_API` |
| List the source's routes | `ip_table_dump`, then `ip_route_v2_dump` per table with `src` set | Walks the table with `fib_table_walk_w_src`, so only entries the source contributes to are listed |

The priority is `FIB_SOURCE_API`'s (`foreach_fib_source` in VPP's
`fib_source.h`), so fib-vpp's routes keep the preference they had against
interface, DHCP and adjacency routes. A delete names the source, so it takes
away only fib-vpp's contribution: an interface, DHCP, CLI or other API
client's route for the same prefix stays in VPP.

A writer that VPP gives no source does not open: it could mark no route as its
own, so it installs none, and `show fib vpp` answers the cause.

## The sweep

VPP keeps its FIB when Ze stops, and `fib-vpp` does not flush on stop, so the
routes a previous writer installed keep forwarding after a restart. The writer
removes them with `fib-kernel`'s stale-mark-then-sweep:

1. When it opens, before it installs anything or asks sysrib and the label
   sources for a replay, the writer lists every route under its source in
   every IPv4 and IPv6 table. All of them are a previous run's.
2. sysrib and the label sources re-announce what they want. A route this run
   adds or removes, from the replay or otherwise, is this run's from then on,
   and the sweep never touches it.
3. After 30 seconds (`labelSweepDelay`, fib-kernel's `sweepDelay`) the writer
   removes each listed route nobody re-announced.

When a table cannot be read, nothing is marked: a partial list would let the
sweep remove part of what a previous run left and report the rest as gone.

## Doctor

The runtime check `fib-vpp-stale-routes`, answered from `fib-vpp`'s own
process, reports under `doctor-fib-vpp-stale-route` (error):

| Finding | Fix |
|---------|-----|
| A route a previous run left that VPP refused to remove, with VPP's answer, until this run installs or removes the prefix | a restart of Ze |
| IP tables the writer could not read when it opened | a restart of Ze |
| A writer that could not open because VPP gave it no FIB source | a VPP release serving `fib_source_add` and `ip_route_add_del_v2`, then a restart of Ze |

The finding's fix words the restart for this process (`staleRouteFix`, which is
`privilege.RestartRemedy`): `sudo systemctl restart ze` only when ze runs under ze.service, otherwise `ze signal stop`, then a start the way ze was started.

It lists at most 32 routes, one finding each, and counts the rest in one more
finding. While no writer is open for any other reason it answers no finding:
VPP being unreachable is the vpp component's own report.

<!-- source: internal/plugins/fib/vpp/routesource.go -- fibSourceName, fibSourcePriority, openRouteSource, sendRoute, markStale, sweep, sweepStaleRoutes -->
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
table of every row, 0 included.

A path with a gateway and no device names the VPP table the gateway is looked up
in: the one of the entry's next-hop table when it names one, otherwise the
route's own. A path with a device names the device and no table. A discard path
names no table. The same holds for each equal-cost member and for a labeled
route.
<!-- source: internal/plugins/fib/vpp/tables.go -- vppChangeOf, vppTableOf, refuseInstanceTable -->
<!-- source: internal/plugins/fib/vpp/doctor_refused.go -- noteTableVerdictLocked, refusedRouteDoctorFindings -->
<!-- test: internal/plugins/fib/vpp/doctor_refused_test.go TestFibVPPReportsARefusedRoute, TestFibVPPRefusedRouteClears -->
<!-- source: internal/plugins/fib/vpp/backend.go -- toFibPath -->
<!-- test: internal/plugins/fib/vpp/tables_test.go TestVPPMainMapsToConfiguredTable, TestVPPPerTableRouteIdentity, TestVPPPathTableFromNextHopTable -->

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
steering of a prefix no message names stays. Once the sweep delay has passed,
`ze show doctor` reports that steering under `doctor-fib-vpp-srv6-former-table`.

The runtime check `fib-vpp-table-id` reports the difference instead, as a warning
under `doctor-fib-vpp-table-id-pending`, with a restart of Ze as the fix. It is
silent while there is no writer, because the next one opens with the committed
table.

<!-- source: internal/plugins/fib/vpp/doctor_table.go -- tableIDCheckDecl, tableIDDoctorFindings -->
<!-- test: internal/plugins/fib/vpp/table_pending_test.go TestFibVPPDoctorReportsAPendingTable -->

## The bound on each VPP reply

The writer sets a reply timeout on its GoVPP channel before the first request.
GoVPP's own default is 0, which means no bound, and the writer waits for replies
under the lifecycle lock. `ze.fib.vpp.reply-timeout` sets it: 10 seconds by
default, held between 1 second and 60 seconds.
<!-- source: internal/plugins/fib/vpp/register.go -- openFibVPPWriterOn -->
<!-- source: internal/plugins/fib/vpp/reply_timeout.go -- vppReplyTimeout -->
<!-- test: internal/plugins/fib/vpp/table_pending_test.go TestFibVPPWriterBoundsEveryReply -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| GoVPP's binding of VPP's FIB path carries a table id (`FibPath.TableID`, wire name `table_id`). | vendor/go.fd.io/govpp/binapi/fib_types/fib_types.ba.go FibPath | verified: the field was read in the vendored binding | 2026-12-21 |
| VPP looks a path's next hop up in the IP table the path's `table_id` names only when the path names no interface (`sw_if_index` is all ones), and it refuses a table it does not hold. A path that names an interface leaves by that interface, and VPP does not consult its `table_id`. | https://github.com/FDio/vpp v26.06 src/vnet/fib/fib_api.c fib_api_path_decode | verified: read in the VPP v26.06 source, not run | 2026-12-21 |
