# FRR and Ze: a source comparison

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against FRR 10.7.1 (release tag frr-10.7.1) and Ze 171c10d1f0. It read source and ran neither.

## How to read this document

FRR and Ze both turn a Linux machine into a router. They are built in different ways. This document describes those
differences and what each one means for the person who runs the router.

- FRR is a suite of C daemons. It was packaged as version 2.0 in January 2017, as a fork of Quagga (FRR
  `debian/changelog:339-343`).
- Ze is one Go program. Its first commit (`ea3969d578`) dates from 19 December 2025. It is pre-release software, so
  nothing here is evidence from production.

Paths marked FRR are relative to the FRR source tree. Paths marked Ze are relative to this repository. A path without
a line number covers the whole file or directory. Statements about speed are absent on purpose, because nothing was
measured.

The [feature comparison](https://github.com/ze-software/ze/blob/main/docs/comparison.md) lists what each product supports. Older notes on FRR internals are in the
[IS-IS reference](https://github.com/ze-software/ze/blob/main/docs/research/isis-frr-reference.md), the [OSPF guide](https://github.com/ze-software/ze/blob/main/docs/research/ospf-implementation-guide.md) and the [BGP
analysis](https://github.com/ze-software/ze/blob/main/docs/research/bgp-implementations-analysis.md). They read earlier releases, so check a detail against the release you run.

## Summary

| Area | FRR 10.7.1 | Ze |
|---|---|---|
| Processes | One daemon for each protocol, plus zebra and a supervisor | One daemon, with optional plugin processes |
| Concurrency | One event loop in each daemon, with a few helper threads | Many goroutines, including several for each BGP peer |
| BGP attributes | One shared record for a whole attribute set | One pool for each attribute type |
| Update generation | Update groups with a shared packet queue | Received bytes reused, with one worker for each destination |
| Policy | Route maps and lists | Ordered chains of typed filters |
| Configuration | Commands that act at once, with transactions in some paths | A candidate that is verified and committed as one unit |
| Extension | C modules, Lua, gRPC and an OSPF API | Compiled Go plugins or external programs |
| Forwarding | Zebra with dataplane providers, and FPM | A shared route table with kernel and VPP writers |
| Platforms | Linux and the BSDs | Linux for forwarding |

## Process model

**FRR.** Each protocol has its own daemon. The default list has separate entries for `bgpd`, `ospfd`, `ospf6d`,
`isisd`, `ldpd` and others, all off until you turn them on. `watchfrr`, `zebra` and `staticd` always start (FRR
`tools/etc/frr/daemons:16-30`). <!-- doc-links: ignore (FRR upstream repository path) --> `watchfrr` restarts a daemon that stops (FRR `watchfrr/watchfrr.c:3`).

Inside a daemon, one event loop runs most of the work. The developer guide describes the event system and the helper
threads that some daemons add (FRR `doc/developer/process-architecture.rst`). The helpers have narrow jobs:

- `bgpd` has one thread for socket I/O and one for keepalives (FRR `bgpd/bgpd.c:9319-9334`).
- `zebra` has one thread for each client daemon (FRR `zebra/zserv.c:836-851`) and one for the dataplane (FRR
  `zebra/zebra_dplane.c:8500-8507`).

**Ze.** It is one binary. Protocols are plugins that are compiled in and selected by build tags, for example OSPF (Ze
`internal/component/plugin/all/all_ze_ospf.go`). By default they run inside the daemon.

Some plugins can also run in their own process with the `process separate` setting. Others refuse it, because they
need state that only the daemon holds. The `RunsInProcessOnly` field marks them (Ze
`docs/architecture/plugin/plugin-system.md:184`).

Work is spread over goroutines. A BGP peer has a read loop, a delivery worker (Ze
`internal/component/bgp/reactor/peer_run.go:807`) and a forwarding worker for its outgoing updates (Ze
`internal/component/bgp/reactor/forward_pool.go:10-16`).

A panic in a BGP session task is caught at the edge of that task. The session closes and reconnects (Ze
`internal/component/bgp/reactor/panic_guard.go`). A plugin that fails can be started again, up to 5 times in 60
seconds (Ze `internal/component/plugin/process/manager.go:33-38`).

### What it means for you

- **Fault separation.** In FRR the operating system separates protocols, so an `ospfd` crash leaves `bgpd` running. In
  Ze the separation inside the daemon is done by the program, and only a plugin in its own process has the stronger
  kind.
- **Restarting one protocol.** In FRR you can restart one daemon. The integrated configuration must then be loaded
  again with `vtysh -b` (FRR `doc/user/vtysh.rst:211-213`).
- **Processor use.** FRR keeps best path and policy on the main thread of `bgpd`, which makes the order of events
  simple to follow. Ze spreads peers over cores, and needs locks and ordering rules between them.
- **Operations.** Ze has one process, one log and one configuration to manage. FRR has several processes, and you run
  only those you need.

## BGP engine and attribute storage

**FRR.** `struct attr` holds all the attributes of a route (FRR `bgpd/bgp_attr.h:177`). `bgp_attr_intern` stores one
copy of each distinct set in a hash table and counts the references (FRR `bgpd/bgp_attr.c:1316`,
`bgpd/bgp_attr.c:1182-1186`). Parts such as the AS path and the communities have their own shared copies.

Routes that need a new best path go into a work queue on the main thread (FRR `bgpd/bgp_route.c:5125-5131`). The queue
has several priority levels and gives way to other work when many peers wait (FRR `bgpd/bgp_route.c:4905`).

Two stores are kept apart from the main table: what a neighbor sent, and what was sent to a neighbor (FRR
`bgpd/bgp_advertise.h:57`, `bgpd/bgp_advertise.h:87`).

**Ze.** It keeps attributes in the byte form that BGP uses on the wire. There are 13 pools, one for each attribute
type and one for the attributes without their own pool (Ze `internal/component/bgp/plugins/rib/pool/attributes.go:61-75`). Two routes
that differ only in their MED share every other value.

A route entry does not repeat 13 references. It points to a shared bundle that groups 12 of them, and holds the AS
path on its own (Ze `internal/component/bgp/plugins/rib/storage/routeentry.go:110-117`).

Pools with many different values are split into 16 parts to reduce lock waits. Pools with few values have one (Ze
`internal/component/bgp/plugins/rib/pool/attributes.go:52-59`).

The route table is a BGP plugin, not part of the session code. It has separate storage for prefixes, for prefixes with
several paths, and for families whose keys are not prefixes, such as FlowSpec (Ze
`internal/component/bgp/plugins/rib/storage/familyrib.go:44-54`).

### What it means for you

- **Tables where many routes share a whole attribute set.** FRR stores the set once and a route needs one pointer.
  This is compact, and comparing two sets is a pointer comparison.
- **Tables where one attribute varies.** Ze shares the parts that stay the same. The cost is more pools and more
  bookkeeping for each new combination.

## Update generation

**FRR.** It puts neighbors with the same outbound settings into an update group. The grouping looks at flags, address
family options and capabilities (FRR `bgpd/bgp_updgrp.h:39-66`). A group has subgroups for neighbors that are at the
same point in the table (FRR `bgpd/bgp_updgrp.h:109-124`).

FRR formats a packet once for a subgroup and puts it on a shared queue. It copies the packet for each neighbor and
adjusts fields such as the next hop (FRR `bgpd/bgp_updgrp_packet.c:334`).

A new subgroup waits between 1 and 10 seconds before it sends, so that more neighbors can join. The delay grows with
the number of neighbors (FRR `bgpd/bgp_updgrp.h:17-37`).

**Ze.** It tries to send the bytes it received. A route that needs no change can go from one neighbor to another
without being built again. When a change is needed, Ze copies and edits the message (Ze
`internal/component/bgp/reactor/forward_pool.go:1-2`).

Neighbors with the same encoding settings share a built message. Grouping is on by default and can be turned off (Ze
`internal/component/bgp/reactor/update_group.go:17-27`, Ze `internal/component/config/environment.go:94`). The
forwarding path groups again with finer keys at the moment it sends (Ze
`internal/component/bgp/reactor/update_group.go:41-44`).

Each destination has a worker with a bounded queue. When the queue is full, the messages go to a shared overflow pool.
As the shared buffers fill, Ze first refuses extra buffers, then may close the worst session (Ze
`internal/component/bgp/reactor/forward_pool_congestion.go:22-31`).

### What it means for you

- **Many neighbors with one policy.** FRR's groups fit this case well: one table walk and one packet serve the whole
  group. Ze also shares the built message, and still queues it for each neighbor.
- **Route servers and transit with few changes.** Ze's reuse of received bytes fits this case. It helps less when
  policy edits every route.
- **Slow neighbors.** In Ze a slow neighbor fills its own queue first, then the shared overflow pool. In FRR it shares
  a packet queue with the rest of its subgroup.
- **First advertisement.** FRR trades a short delay for better grouping. The constants are in the source, with a
  warning about their effect on convergence.

## Policy

**FRR.** BGP policy uses route maps, prefix lists and filter lists. Each neighbor can have one of each, in each
direction (FRR `doc/user/bgp.rst:2439-2443`). A route map can call another map, continue at a later entry, or jump
(FRR `doc/user/routemap.rst:387-411`).
Route maps also serve redistribution, and a `table-map` filters what BGP hands to zebra (FRR `doc/user/bgp.rst:1674`).

With the traditional defaults, an EBGP session needs a policy in each direction before it exchanges routes. The
datacenter defaults turn that off (FRR `doc/user/bgp.rst:504-512`).

A build with scripting enabled adds a `match script` command that runs a Lua function (FRR
`bgpd/bgp_routemap.c:5685-5690`, FRR `doc/user/scripting.rst:30`).

**Ze.** Policy is an ordered chain of named filters. Each filter has a type and answers pass, reject, withdraw or
accept, with the fields it changes. The chain applies the changes in order and ends with a final action (Ze
`internal/component/bgp/policychain/chain.go:43-60`).

A filter declares the fields it may change. If it fails, sets another field or panics, its `on-error` setting decides
what happens to the route (Ze `internal/component/bgp/policychain/chain.go:5-13`).

A filter in the chain can also be an external plugin. Ze sends it the fields it declared and merges its answer with
the others (Ze `internal/component/bgp/policychain/chain.go:14-16`).

EBGP sessions without a policy exchange no routes. Ze reports this when it checks the configuration and when the
session starts (Ze `internal/component/bgp/reactor/rfc8212_warning.go:19-41`).

### What it means for you

- **One language or several types.** A route map is general, and its order numbers let you insert an entry. A Ze chain
  is a list of small filters that you can name and reuse between neighbors.
- **Custom logic.** Lua runs inside `bgpd`, close to the route. An external Ze filter can use any language and has the
  cost of a message to another process.
- **Datacenter use.** FRR's profile gives short configurations for trusted fabrics. Ze asks for an explicit policy on
  every EBGP session.

## Configuration and commit

**FRR.** The usual tool is `vtysh`, which sends each command to the daemons that know it. Commands take effect as you
type them. One `frr.conf` file holds the configuration of all daemons, and `vtysh` writes it (FRR
`doc/user/vtysh.rst:200-228`).

To apply a whole file, `frr-reload.py` compares it with the running configuration and issues the commands that make up
the difference. A test mode prints them first (FRR `doc/user/frr-reload.rst:7-25`).

FRR also has transactions, in two places:

- A daemon started with the transactional command line has a private candidate, `commit`, and `commit confirmed` with
  a limit of 1 to 60 minutes (FRR `lib/northbound_cli.c:843-862`). This covers the parts of a daemon that use the YANG
  layer.
- `mgmtd` holds candidate and running configuration for the daemons that connect to it, and can roll back one of the
  last commits (FRR `mgmtd/mgmt_vty.c:525-541`). In 10.7.1 these are `zebra`, `staticd`, `ripd` and `ripngd`.

`bgpd` loads YANG models for filters, interfaces, route maps and VRFs, and none for the BGP instance itself (FRR
`bgpd/bgp_main.c:398-404`). Neighbor configuration therefore uses the direct commands.

**Ze.** All configuration has a YANG model. You edit a candidate and commit it. The daemon asks each plugin that owns
a changed part to verify it, then to apply it. If one plugin fails to apply, those that already applied undo their work (Ze
`docs/architecture/config/transaction-protocol.md:21-28`).

`commit confirmed` takes 1 to 3600 seconds. The daemon owns the timer, so it survives a lost SSH connection (Ze
`docs/guide/config-editor.md:169`, Ze `internal/component/config/confirm/confirm.go:4-9`).

Earlier versions stay in a store and `rollback <N>` restores one (Ze `docs/guide/config-editor.md:175`, Ze
`internal/component/config/storage/rollback_config.go`).

### What it means for you

- **Small live changes.** FRR's direct commands are quick and familiar. A change made of several commands passes
  through the states in between.
- **Large changes.** Ze checks and applies the set together. In FRR, `frr-reload.py` gives a preview and a computed
  difference, and the commands still run one by one.
- **Remote work.** Ze's confirmed commit covers the whole configuration. In FRR the equivalent depends on the daemon
  and how it was started.
- **Automation.** FRR offers a text file with a reload script, and gRPC for the parts with a YANG model. Ze has a YANG
  model for all of its configuration.

## Extension

**FRR:**

- **Modules.** A daemon loads shared libraries at startup with `-M` (FRR `doc/user/basic.rst:850-870`). SNMP, BMP and
  RPKI for BGP are built this way (FRR `bgpd/bgp_bmp.c:3720`, FRR `bgpd/bgp_rpki.c:2794`).
- **Hooks.** Modules attach to named points in the daemon code (FRR `lib/hook.h:54-79`).
- **gRPC.** An optional module offers the YANG data of a daemon (FRR `lib/northbound_grpc.cpp:1137`).
- **OSPF API.** A separate program can add opaque LSAs through `ospfd` (FRR `ospfclient`).

**Ze:**

- **One contract.** A plugin declares its configuration, commands and events, then follows a five-step startup. The
  same Go SDK serves plugins inside the daemon and outside it (Ze `pkg/plugin/sdk/sdk.go:10-17`).
- **Any language.** An external plugin exchanges messages over TLS. A Python example without the SDK is included (Ze
  `docs/plugin-development/README.md:224`).
- **Fast path inside.** A compiled plugin can use direct calls once it is ready (Ze `pkg/plugin/rpc/bridge.go:52`).

### What it means for you

- **Depth or distance.** An FRR module is C code in the daemon and can reach internal structures directly. An external
  Ze plugin has its own process and can do what the protocol offers.

## IGPs

**FRR.** It has `isisd`, `ospfd` and `ospf6d`. OSPFv2 and OSPFv3 are separate programs with separate code.

The SPF start is delayed by timers so that one event causes one run. OSPF has an initial delay, a hold time and a
maximum (FRR `doc/user/ospfd.rst:163`). IS-IS can use the backoff timer of the IETF (FRR
`isisd/isis_spf.c:2006-2015`).

IS-IS computes LFA, remote LFA and TI-LFA backups. When a link or neighbor goes down, `isisd` moves the routes to the
stored backup before the new SPF run (FRR `isisd/isis_circuit.c:608-627`, FRR `isisd/isis_route.c:821`). OSPFv2 has
TI-LFA (FRR `ospfd/ospf_vty.c:2597`).

**Ze.** OSPFv2 and OSPFv3 share one engine with a part for each address family (Ze `internal/plugins/ospf/README.md`).
IS-IS is a separate plugin (Ze `internal/plugins/isis/README.md`).

OSPF uses an initial delay of 50 ms, a hold time and a maximum, all of which you can set (Ze
`internal/plugins/ospf/yang/ze-ospf-conf.yang:651-680`). IS-IS groups changes in a window of 200 ms by default (Ze
`internal/plugins/isis/spf/computer.go:32-36`).

OSPF computes LFA and TI-LFA backups and hands them on with the route. The VPP writer programs them. The Linux writer
keeps them in Ze and warns that the kernel does not hold them (Ze `internal/plugins/fib/vpp/backend.go:140-152`, Ze
`internal/plugins/fib/kernel/backup_report.go:6-14`). IS-IS computes no backup.

### What it means for you

- **IS-IS with fast reroute.** FRR covers three kinds and Ze covers none.
- **Fast reroute on Linux.** Neither product keeps a standby next hop in the kernel (FRR `doc/user/about.rst:172`).
  FRR's IS-IS changes the routes itself after it sees the failure.
- **OSPF for both IP versions.** Ze's shared engine gives both versions much of the same behavior. FRR's two daemons
  can be run, restarted and debugged one at a time.

## Forwarding

**FRR.** Protocol daemons send routes to `zebra`, which picks one source for each prefix and sends the result to the
dataplane thread. That thread calls a list of providers. The kernel is one of them (FRR
`zebra/zebra_dplane.c:7902-7908`).

Other providers can be added through the same call (FRR `zebra/zebra_dplane.c:6901`). The FPM module sends the
forwarding table to another program over a socket (FRR `zebra/dplane_fpm_nl.c:1847`). A DPDK provider is also in the
tree (FRR `zebra/dpdk/zebra_dplane_dpdk.c:610`).

FRR documents support for Linux, OpenBSD, FreeBSD and NetBSD, with a table of the differences (FRR
`doc/user/about.rst:161-186`).

**Ze.** Protocols place routes in one table in the daemon, which chooses between them. The system RIB plugin then
resolves next hops and publishes the result (Ze `internal/component/sysrib/sysrib.go:5-7`). It can run in the daemon
or in its own process (Ze `internal/component/sysrib/route_view_client.go:59-66`).

Writers subscribe to that result. There is one for the Linux kernel, one for VPP, a dummy that programs nothing, and a
P4Runtime stub (Ze `internal/plugins/fib/README.md`).

The kernel writer marks its routes with protocol number 250. After a crash it can find its own routes and remove the
old ones (Ze `internal/plugins/fib/kernel/backend_linux.go:7-9`).

### What it means for you

- **Switch hardware.** FPM gives FRR a known way to feed a separate forwarding program. Ze has no writer for FPM among
  those listed above.
- **VPP.** Ze has a VPP writer in its tree. FRR's tree has no VPP provider, so that link needs a separate component.
- **BSD.** FRR runs there, with fewer features. Ze's kernel writer is for Linux.
- **Restart of the routing software.** Both can leave routes in the kernel and remove stale ones later. FRR does this
  with the `-K` and `-r` options of `zebra` (FRR `doc/user/zebra.rst:25-43`).

## Tests

**FRR.** The main suite is Topotests: about 500 directories that start several FRR routers in network namespaces and
check their state (FRR `tests/topotests`, FRR `doc/developer/topotests.rst`). More than half are about BGP. ExaBGP
acts as the other speaker in some BGP tests (FRR `tests/topotests/lib/topogen.py:83`).

Unit tests cover the library and several daemons (FRR `tests`), with a fuzz test for IS-IS TLVs (FRR
`tests/isisd/test_fuzz_isis_tlv.c`). The fuzzing guide describes libFuzzer and AFL targets on a separate branch (FRR
`doc/developer/fuzzing.rst:22-45`).

**Ze.** It has about 4,600 functional test files. Each one describes a configuration, the input and the expected
result (Ze `test`, Ze `docs/architecture/testing/ci-format.md`). Fuzz targets sit beside the code they test.

A second suite runs Ze against other products in containers. It has more than 300 scenarios. Most use FRR, and others
use BIRD, GoBGP or freeRtr (Ze `test/interop/scenarios`). Ze also has a fault injection tool for BGP (Ze
`internal/chaos/README.md`).

### What it means for you

- **Topologies.** FRR's suite covers many networks of several routers, all in one framework.
- **Other products.** Ze's suite shows how it works with FRR and others. FRR's own tree mostly tests FRR with FRR.

## Which choice helps where

| Your need | Design that helps |
|---|---|
| Separate failure and restart for each protocol | FRR's daemon for each protocol |
| One process and one configuration to manage | Ze's single daemon |
| A large group of neighbors with the same policy | FRR's update groups |
| Passing routes on with few changes | Ze's reuse of received bytes |
| A checked commit over the whole configuration | Ze's transactions |
| Native code in the daemon, or Lua | FRR's modules and scripts |
| Extension in another language, in its own process | Ze's external plugins |
| IS-IS fast reroute, BSD, or an FPM feed | FRR |
| VPP as the dataplane from the same project | Ze |

## Limits of this review

- The FRR copy was a release archive without its Git history. The version is known from the tag, and no commit is
  given.
- Ze changes every day. The line numbers match the commit at the top.
- Optional parts of FRR depend on how the package was built. Check your package before you rely on Lua, gRPC, FPM or
  DPDK.
