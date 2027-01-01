# BIRD and Ze: how each one is built

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against BIRD 2.20.1 (tag v2.20.1) and BIRD 3.4.1 (tag v3.4.1) and Ze 171c10d1f0. It read source and ran neither.

This page explains the design choices behind BIRD and Ze, and what each choice means for the
person who runs the router. It covers both BIRD lines, because 2.20.1 and 3.4.1 were released on
the same day and share most of their features, while their insides differ a lot. Feature by
feature answers are in the [comparison pages](https://github.com/ze-software/ze/blob/main/docs/comparison.md).

Paths starting with `bird2/` and `bird3/` are in the 2.20.1 and 3.4.1 release archives. All
other paths are in the Ze repository. Ze is pre-release software. This page compares how the two
are built. It holds no measurements.

Two older documents go deeper into BIRD:

- [BIRD BGP reference](https://github.com/ze-software/ze/blob/main/docs/research/bird-bgp-reference.md) walks through the BGP code of BIRD 3.2.1. Its line
  numbers and its description of the attribute lock predate the lockless cache that arrived in
  3.3.0 (`bird3/NEWS:41-48`).
- [BGP implementations analysis](https://github.com/ze-software/ze/blob/main/docs/research/bgp-implementations-analysis.md) is a survey from December
  2025. Its remark that BIRD uses one core is about BIRD 2.

## The short version

| Area | BIRD 2.20.1 | BIRD 3.4.1 | Ze |
|------|-------------|------------|----|
| Language | C | C | Go |
| Concurrency | One main loop, one thread for BFD | Thread groups running one loop for each protocol | Goroutines for each peer, destination and engine |
| Route storage | One table shared by all protocols | One table shared by all protocols | One store for each BGP peer, then a system-wide Loc-RIB |
| Attribute sharing | Whole set, in a hash cache | Whole set, in a lockless hash cache | One pool for each attribute type, plus a shared bundle |
| Export | Direct function call to each channel | Journal read by each channel | Received UPDATE forwarded by a worker for each destination |
| Policy | Filter language | Filter language | Rules in the configuration, or a plugin |
| Configuration | One text file | One text file | YANG model, with a CLI, web and API on top |
| Extension | Compiled in | Compiled in | Compiled-in plugins and external programs |

## Process model

BIRD 2 is an event loop. `io_loop` runs timers and events, then waits in `poll` for every socket
of the daemon (`bird2/sysdep/unix/io.c:2476`, `:2563`). BFD is the exception and has its own
thread (`bird2/proto/bfd/io.c:415`). Since only one thing happens at a time, the code needs no
locks around tables, and a log or a debugger shows events in the order they took place. A long
filter run or a full table feed does share the core with every other session. BIRD breaks table
feeds into slices so that timers still run (`bird2/nest/rt-table.c:3112-3125`).

BIRD 3 keeps the event loop idea and runs many of them. A protocol that asks for its own lock
level gets its own loop (`bird3/nest/proto.c:1628-1638`), and the loops are spread over the
threads of a thread group (`bird3/sysdep/unix/io-loop.c:1261`). Two groups exist by default,
`worker` and `express`, with one thread each. The second one is for BFD
(`bird3/doc/bird.sgml:843-866`). In source, BGP, BMP, MRT, Pipe, RPKI, BFD, RIP, Babel and OSPF
all ask for their own loop (for example `bird3/proto/bgp/config.Y:60` and
`bird3/proto/ospf/config.Y:465`). The CLI, reconfiguration and the remaining protocols stay in
the main thread. The operator raises the thread count, and `show threads` displays the load of
each thread (`bird3/sysdep/unix/config.Y:291`).

Ze leaves scheduling to the Go runtime. Each BGP peer starts a goroutine for its session and two
more for readvertisement and filter work (`internal/component/bgp/reactor/peer.go:2703-2706`),
another one hands received messages to the plugins
(`internal/component/bgp/reactor/peer_run.go:806-807`), and each destination has a worker that
writes to it (`internal/component/bgp/reactor/forward_pool.go:13-17`).

What it means in operation:

- BIRD 2 uses one core and has the simplest order of events to reason about. It suits a router
  with modest churn, or several daemons on one machine.
- BIRD 3 lets the operator decide how many cores routing may use, and keeps BFD away from slow
  work. After an upgrade the default is still one worker thread, so `threads` is the setting to
  look at first.
- Ze spreads work without tuning. In exchange it has a garbage-collected runtime, and gives less
  control over which core does what.

## BGP engine and attribute storage

### Where routes live

In BIRD every protocol writes into a routing table, and a prefix holds the list of all routes
offered for it, the best one first (`bird2/nest/rt-table.c:16-22`,
`bird3/nest/rt-table.c:17-23`). BGP does not keep a copy for each neighbour unless the operator
turns on `import table` for the routes as received, or `export table` for the routes as sent
(`bird3/doc/bird.sgml:4102-4119`). BIRD 2 finds a prefix with a hash
(`bird2/nest/rt-fib.c:19-28`). BIRD 3 numbers prefixes through a shared index and finds the
routes by that number (`bird3/nest/route.h:387-388`). A trie is an option of the table, for
commands and checks which look for covering or covered prefixes (`bird2/doc/bird.sgml:865-870`).

Ze keeps an Adj-RIB-In for each peer
(`internal/component/bgp/plugins/rib/storage/peerrib.go:17-20`). Ordinary prefixes go into a
trie, and families with structured routes, such as EVPN or FlowSpec, go into a map keyed by the
bytes of the route (`internal/component/bgp/plugins/rib/storage/familyrib.go:23-46`). The BGP
best path then goes to a Loc-RIB where every protocol competes, split into shards so that
writers of different prefixes do not wait for each other
(`internal/core/rib/locrib/manager.go:25-40`).

The BIRD layout keeps one copy of each accepted route by default, and `show route` displays the
candidates of all protocols in one place. After an import filter change BIRD needs either the
import table or a route refresh from the neighbour. The Ze layout separates peers, so work on
one does not touch the store of another, and a plugin can also keep the routes exactly as they
arrived (`internal/component/bgp/plugins/adj_rib_in/rib.go:6-13`). Each store has its own index
to pay for.

### How attributes are shared

Many routes carry the same attributes, and all three programs store them once.

BIRD 2 describes a route with `struct rta`: a fixed part (source, preference, next hop, IGP
metric) and a list of extended attributes for the rest (`bird2/nest/route.h:455-469`).
`rta_lookup` sorts the list, hashes the whole thing and returns the existing copy when there is
one (`bird2/nest/rt-attr.c:1268-1292`).

BIRD 3 drops the fixed part. Everything is one attribute list, including the next hop and the
preference (`bird3/lib/route.h:272-279`), and the list records which stage it belongs to: as
received, after filters or in the table (`:281-289`). The cache is a hash that threads read
without a lock, with inserts done by an atomic swap (`bird3/nest/rt-attr.c:1712-1735`, `:2106`).
Many sessions can then receive routes at once without queuing at the cache.

Ze shares at a finer grain. There are 13 pools, one for each common attribute and one for all
the others (`internal/component/bgp/plugins/rib/pool/attributes.go:16-30`). A route holds a
reference to its AS path and one to a shared bundle of the other twelve
(`internal/component/bgp/plugins/rib/storage/bundle.go:12-28`,
`internal/component/bgp/plugins/rib/storage/routeentry.go:109-116`). The pools that see many
values are split into 16 shards to reduce lock contention
(`internal/component/bgp/plugins/rib/pool/attributes.go:51-59`), and a scheduler compacts them
while the daemon runs (`internal/component/bgp/plugins/rib/compaction.go:14-17`).

Sharing whole sets is compact when routes carry identical sets. Sharing by type helps when they
differ in one attribute only, such as the AS path, with more references to follow.

### Choosing the best path

The order of the BGP steps is close. Both apply local preference, then AIGP, then AS path length
and origin (`bird2/proto/bgp/attrs.c`, `bgp_rte_better`;
`internal/component/bgp/plugins/rib/bestpath.go:401-450`). Two differences matter when moving a
configuration:

- BIRD compares MED in a way which can depend on the order of arrival, unless `deterministic
  med` is on. The comment in `bgp_rte_better` explains why. Ze always removes the MED losers of
  each neighbouring AS (`internal/component/bgp/plugins/rib/bestpath_selection.go:84`).
- BIRD first compares the `preference` of a route, which any filter can set
  (`bird2/nest/rt-table.c:718-721`). Ze compares protocols by administrative distance in the
  Loc-RIB (`internal/core/rib/locrib/distance.go`).

## Update generation

In BIRD 2 the table calls each channel in turn when a route changes. The channel runs its export
filter and hands the result to the protocol at once (`bird2/nest/rt-table.c:1143-1200`,
`:840-895`). BGP puts the prefix in a bucket with all the prefixes that share the same outgoing
attributes (`bird2/proto/bgp/attrs.c:2104-2143`), and one UPDATE carries as much of the bucket
as fits.

BIRD 3 cuts the direct call. The table appends the change to a journal, one for all routes and
one for best routes only (`bird3/nest/rt-table.c:2081-2110`). Each channel reads the journal
from its own loop, when it has time. Two mechanisms come with it, both visible to the operator:

- **Settle time.** The table waits a short moment, 1 ms and at most 100 ms by default, before it
  wakes the readers, so a burst of changes becomes one pass (`bird3/doc/bird.sgml:965-970`).
- **Cork.** When readers fall behind and the journal grows, the table pauses the import side
  until the queue shrinks (`bird3/doc/bird.sgml:955-963`). This limits memory, and one slow
  reader may delay new routes for a while.

The transmit side of BIRD 3 also remembers more. A prefix knows the bucket it waits in and, with
`export table` on (`bird3/proto/bgp/bgp.c:3237`), the one it was last sent with. An update which returns to the same state
before it left is dropped (`bird3/proto/bgp/attrs.c:2392-2453`, `:2470-2500`).

Neither BIRD version builds one UPDATE for a group of neighbours. Each session encodes its own
(`bird2/proto/bgp/packets.c:3111`, `bird3/proto/bgp/packets.c:3081`). The cost grows with the
number of neighbours, whether or not their filters differ.

Ze starts from the received message. An UPDATE stays in a cache in its wire form
(`internal/component/bgp/reactor/recent_cache.go:70`), and when nothing has to change its bytes
go to the next peer without being rebuilt
(`internal/component/bgp/reactor/forward_pool.go:19-20`). When the attributes do change,
destinations that need the same result share the built body
(`internal/component/bgp/reactor/reactor_api_forward.go:903-917`), and Ze also groups peers with
the same capabilities for the routes it announces itself
(`internal/component/bgp/reactor/update_group.go:17-28`). A route server has a shorter path
still, which writes to the clients from the receiving goroutine
(`internal/component/bgp/reactor/forward_rs.go:29-30`, `forward_rs_direct.go:10-15`). A slow
destination fills its own channel, then a shared overflow pool with two alarm thresholds
(`internal/component/bgp/reactor/forward_pool.go:13-25`).

The Ze approach saves work for a route server with many clients and few changes for each client.
When neighbours all have different policies the savings shrink. The BIRD buckets group by
outgoing attributes wherever the routes came from, so they pack prefixes from several sources
into one message. Ze merges adjacent messages in a queue when their attributes match
(`internal/component/bgp/reactor/forward_bucket.go:33-41`).

Neither project has a minimum advertisement interval for each prefix. The roadmap of BIRD lists
it as missing (`bird3/doc/roadmap.md:32-35`).

## Policy

BIRD has a programming language for policy, with variables, functions, sets, `case` and loops. A
filter is parsed into a tree, flattened into a list of instructions and run on a small stack
machine (`bird2/filter/f-inst.c:9-43`). The same language is used on every channel, so one
function can serve BGP, OSPF and the kernel. When the configuration is reloaded, BIRD compares
old and new filters instruction by instruction and reloads only the channels whose filter
changed (`bird2/nest/proto.c:884-887`).

Ze has no language of its own. A `statement` is a list of rules with conditions, edits and an
action, written in the configuration
(`internal/component/policy/yang/ze-policy-conf.yang:369-400`). When an UPDATE carries several
prefixes that meet different rules, Ze judges each prefix on its own and splits the message
(`internal/component/bgp/policychain/statement.go:555`). When rules are not enough, a plugin
receives batches of routes and answers for each one (`pkg/plugin/rpc/types.go:1015`, `:1081`).

A network with logic in its filters (computed communities, loops over an AS path, functions with
arguments) will find the BIRD language more expressive, and it runs inside the daemon. Rules in
a YANG model can be checked, completed and edited by tools which do not understand a language,
and the plugin route lets a team write the hard cases in a language it already uses. An external
plugin adds a round trip outside the daemon.

The well-known communities behave alike on export. BIRD checks `no-export` and `no-advertise`
before the export filter (`bird2/proto/bgp/attrs.c:1941-1957`,
`bird3/proto/bgp/attrs.c:2869-2885`), and has an option, `interpret communities`, to turn the
check off. Ze checks as well and has no such option
(`internal/component/bgp/reactor/reactor_api_forward.go:1037`).

## Configuration and commit

BIRD reads one text file, with includes. `configure` parses the whole file and switches to it if
it is valid. `configure check` parses only. `configure timeout` goes back by itself unless
`configure confirm` follows, and `configure undo` returns to the previous configuration
(`bird2/sysdep/unix/config.Y:167-188`, `bird3/sysdep/unix/config.Y:259-280`). The daemon keeps
one old configuration, so undo goes back one step (`bird2/conf/conf.c:21-30`). Each protocol
then decides which changes it can take without a restart.

This fits a team that generates the file and keeps it in version control, since the daemon holds
no second copy to reconcile. BIRD has no command to edit the configuration from its CLI, and the
roadmap mentions it as a request (`bird3/doc/roadmap.md:15-18`).

Ze defines its configuration in YANG, and the CLI, the web interface and the APIs work on the
same model. A commit asks each affected component to verify the change, then to apply it, and
rolls all of them back if one fails
(`internal/component/config/transaction/orchestrator.go:381-383`, `:610`, `:692`, `:1387`).
`commit confirmed` opens a window owned by the daemon, which survives a dropped SSH session
(`internal/component/config/confirm/confirm.go:4-8`). Earlier versions stay in a history store
identified by their content (`internal/component/config/storage/history.go:1-3`).

An operator used to a router CLI will feel at home with the second model. A team that manages
files in Git needs to decide which side is the source of truth.

## Extension

A BIRD protocol is a C module chosen when BIRD is built (`bird2/configure.ac:323`,
`bird3/configure.ac:365`). BIRD has no plugin interface and no API to add routes at run time.
Programs talk to it through the text protocol of the `birdc` socket. Within these limits a lot
is possible: filters can define their own attributes, the Pipe protocol connects tables, and a
script can rewrite an included file and run `configure`. The roadmap describes a
machine-readable control protocol based on CBOR (`bird3/doc/roadmap.md:147-159`).

In Ze most features are plugins behind one registry
(`internal/component/plugin/registry/registry.go:674`). A compiled-in plugin runs as goroutines
in the daemon (`internal/component/plugin/process/process.go:1045-1047`) and exchanges data by
direct function calls (`pkg/plugin/rpc/bridge.go:25-31`). An external program is started by Ze
and connects back over TLS (`internal/component/plugin/process/process.go:1142-1144`). It can
receive events, announce routes, add commands and filter routes.

The BIRD choice leaves fewer interfaces to secure and to keep compatible. The Ze choice suits
sites that want software to react to routing events, and each external plugin is one more
program to deploy and watch.

## IGPs

BIRD has OSPF, RIP and Babel, and sends IPv6 router advertisements. It has no IS-IS, which the
roadmap calls "nice-to-have" (`bird3/doc/roadmap.md:63-64`). Ze has OSPF and IS-IS, along with
LDP and RSVP-TE (`internal/plugins/`). It has no Babel.

BIRD implements OSPFv2 and OSPFv3 in one body of code with a version test where they differ. The
OSPF options and the list of supported standards are the same in 2.20.1 and 3.4.1
(`bird2/proto/ospf/ospf.c:89-105`). Its heart is a periodic function, `ospf_disp`, which updates
the LSAs, ages the database and runs the route calculation when something changed
(`bird2/proto/ospf/ospf.c:443-470`). The period is the `tick` setting, 1 second by default
(`bird2/doc/bird.sgml:5485-5489`). A fixed rhythm limits the CPU used during a storm, and adds
up to one tick to the reaction to a single change.

Ze also shares one OSPF engine between the versions, behind an interface for the packet format
(`internal/plugins/ospf/codec.go:59-64`). Route calculation is triggered by a change, with a
first delay of 50 ms, then a hold that grows from 200 ms to 5 seconds
(`internal/plugins/ospf/spf/computer.go:20-24`). IS-IS waits 200 ms to group changes
(`internal/plugins/isis/spf/computer.go:32-36`). A lone change is handled sooner, and repeated
ones are slowed down.

BFD runs apart from routing work in all three: a thread in BIRD 2, the `express` group in BIRD
3, and an engine goroutine in Ze that checks its timers every 5 ms
(`internal/component/bfd/engine/engine.go:45-48`).

## Forwarding

BIRD treats the kernel as another protocol attached to a table. An export filter decides which
routes are installed, `learn` imports foreign routes, and a periodic scan compares the kernel
with what BIRD believes is there (`bird2/doc/bird.sgml:4950-4954`). It records which routes the
kernel accepted (`bird2/sysdep/unix/krt.h:73`), and `show route` uses this to mark a failed one
(`bird2/nest/rt-show.c:46`). It drives Linux through netlink (`bird2/sysdep/linux/netlink.c`)
and the BSD systems through the routing socket (`bird2/sysdep/bsd/krt-sock.c`). Both versions
can also exchange MAC addresses with a Linux bridge for EVPN (`bird2/proto/bridge/bridge.c`).

Ze sends the winners of its Loc-RIB through a system RIB, which resolves recursive next hops
(`internal/component/sysrib/nhresolver.go:40-45`), to a FIB plugin. The kernel plugin tags its
routes, watches for outside changes and puts back a route that something else deleted
(`internal/plugins/fib/kernel/fibkernel.go:13-17`). Other plugins target VPP and P4
(`internal/plugins/fib/`).

BIRD covers the BSD systems, and its export filter gives fine control over what reaches the
kernel. The split in Ze allows another data plane to be used without changes to the routing
protocols.

BIRD can drop root and keep the few network capabilities it needs
(`bird2/sysdep/linux/syspriv.h:53-62`). Ze does the same on Linux
(`internal/core/privilege/drop_linux.go:41`). Neither splits its protocols into processes with
separate users.

## Tests

The BIRD archives hold unit tests next to the code, 23 files in 2.20.1 and 32 in 3.4.1, for the
libraries, the filters and the routing table. Protocol tests run on several virtual routers. The
CI list names the scenarios for BGP, OSPF, RIP, Babel, EVPN and L3VPN
(`bird2/gitlab/data.yml.j2:191`, `bird3/gitlab/data.yml.j2:193`), and their definitions are in a
second repository (`bird2/CONTRIBUTING.md:141-153`).

Ze keeps everything in one tree: Go unit tests and fuzz targets beside the code, functional
tests under `test/`, and interoperability scenarios in `test/interop/scenarios/`. Several of
these run Ze against BIRD (`test/interop/Dockerfile.bird`).

One checkout is enough to read or change a Ze test together with the code it covers. The BIRD
split keeps the source archive small, and a contributor needs both repositories to see what a
protocol test does.

## What changed between BIRD 2 and BIRD 3

| Subject | 2.20.1 | 3.4.1 |
|---------|--------|-------|
| Threads | The `threads` keyword is accepted and has no effect | Thread groups, one worker thread by default |
| Attributes | Fixed fields plus a list, one cache | One list for everything, lockless cache |
| Export | Direct call to each channel | Journals, settle time and cork |
| `export table` | Routes after the filter | Routes as they go on the wire |
| Changed export filter | All routes are sent again, even with an export table | The export table removes the ones that did not change |
| Filter reload command | `reload` | `reload filters`. `reload bgp` handles route refresh |
| ROA change | Reloads the channel | Reloads only the routes it may affect, by default |
| `scope` attribute | Present | Removed. A custom attribute replaces it |
| Log lines | No thread mark | Thread number in each line |

Most rows come from the migration guide shipped with BIRD 3
(`bird3/doc/migration-bird3.md:12-110`). The `reload bgp` commands are in
`bird3/proto/bgp/config.Y:526-541`. Two more changes affect filters: several commands after a
`case` label now need braces, and `from` is set only when it is relevant, so a filter should
test `defined(from)` first. Read the whole guide before an upgrade.
