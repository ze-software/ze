# IS-IS Redistribution

IS-IS is wired into Ze's protocol-agnostic redistribution framework in both
directions: SPF routes out to other protocols (producer), and connected, static
and BGP routes into IS-IS LSPs as Extended IP Reachability (consumer).

| Concern | File |
|---------|------|
| Redistribute-events producer wiring | `redistribute/events/events.go` |
| Config source and connected helpers | `redistribute/source.go` |
| Consumer, TLV write, owned counters | `redistribute/consumer.go` |
| Default metric and the injector seam | `redistribute/redistribute.go` |
| IPv6 twin | `redistribute/ipv6.go` |
| Engine glue | `redist_wiring.go` |

## Decision: one `isis` identity, not per-level identities

The route-change batch has no level field, the orchestrator derives the source
purely from the protocol name, and the generic loop-prevention evaluator matches
the route origin against the importing protocol. Two protocol IDs would break
self-import auto-rejection.

One name keeps self-import rejected and matches the single admin distance. Both
level-1 and level-2 SPF routes travel in one batch.

<!-- source: internal/plugins/isis/redistribute/source.go -- RegisterISISSources, Source.OnSPFChange, ConnectedPrefixInfos -->

The producer **reuses** the protocol ID that the SPF layer already allocated for
its Loc-RIB install, rather than allocating a second one. The batch protocol, the
orchestrator's source resolution, and the Loc-RIB source are then all one
identity.

<!-- source: internal/plugins/isis/redistribute/events/events.go -- the producer registration and the typed route-change handle -->

## Decision: the producer answers a replay request with its current set

The redistribute orchestrator's late-join replay, and its reload and rollback
reconciliation, judge only what each producer sends back for a replay request.
A producer that emitted SPF deltas alone left a widened import chain with nothing
to admit until the next SPF run. The source therefore keeps the route set its
deltas built, one map per address family, and answers a request with one batch
per family (IPv4, then IPv6) carrying the request's replay ID. It emits under the
lock that orders the deltas, so a replay never revives a route a later delta
removed.

<!-- source: internal/plugins/isis/redistribute/source.go -- Source.Replay, Source.recordAndSend -->

## Decision: the producer must register as a producer

Registering only the config route source feeds the YANG validator and completion.
The orchestrator subscribes solely to the **producer** registry. Without that
call no IS-IS route ever reaches BGP, and nothing else fails. A named regression
test asserts the producer list contains the IS-IS ID.

## Decision: source at init, consumer at start

The config source registers from `init()`, because `ze config validate` links in
every component but does **not** start the engine, so `import isis` must validate
without a running engine. The consumer needs the engine handle, so it registers
at start.

## Decision: the consumer writes through a narrow injector seam

The redistribution package owns the per-prefix bookkeeping. The engine implements
the injector: report the origination levels, set the prefix at every level,
re-originate. The re-originated LSP then floods and a peer's SPF picks it up.
There is no direct route push and no side channel.

<!-- source: internal/plugins/isis/redistribute/consumer.go -- InjectRoute, WithdrawRoute, rememberSource, forgetSource -->
<!-- source: internal/plugins/isis/redist_wiring.go -- the injector implementation, refreshConnectedPrefixes -->
<!-- source: internal/plugins/isis/redistribute/source.go -- ConnectedPrefixInfos, unroutableIPv4 -->

The node's own connected-prefix inputs are refreshed at startup and before
origination after each configuration reconcile. Enabled interfaces contribute
prefixes even when passive. An address in the zero network 0/8, loopback 127/8
or class D multicast, and the IPv6 loopback `::1`, is never advertised: a
passive `lo` carries 127.0.0.1/8, and FRR's `isis_circuit_add_addr` drops the
same set. The refresh replaces each configured level's IPv4
and IPv6 sets using the current interface membership, address families and
metrics, including when the first NET is added to an idle engine.

## Decision: no external bit on wide IPv4 reachability

RFC 5305 section 4 gives the TLV 135 control octet only the up/down bit and the
sub-TLV-present bit. A redistributed IPv4 route is an ordinary entry with up/down
clear on first injection; the bit is set to 1 only on a down-level leak (RFC
2966), which the SPF leaking path does, not the consumer.

The prefix-info type also carries `External` and `ExternalMetric` for narrow
IPv4 reachability. `External` selects TLV 130 rather than TLV 128;
`ExternalMetric` preserves the metric type when narrow reachability is leaked.
Neither field adds an external flag to wide TLV 135. IPv6 TLV 236 has its own
external bit.

## Decision: the export chain decides what enters the LSP

Every route the redistribute import rules hand a consumer passes that instance's
`isis filter export` chain first (`redistribute/export.go`, `Consumer.exportVerdict`). A
route the chain rejects is not advertised, and a prefix it advertised before is
withdrawn. An accepting chain's `set metric` becomes the prefix metric of the
TLV 135 or TLV 236 entry; a route no filter sets a metric for, or any route when
no export chain is configured, takes the code constant `DefaultRedistMetric`
(100). Each `vrfISIS` compiles its own export chain at verify and installs it on
its own `*Consumer` (`c.SetExportChain`, with no package-level global) at
configure and apply (`export_chain.go`), so default and named network instances
judge redistributed routes independently. The consumer keeps every route the
orchestrator offered and has not withdrawn, accepted or not, so a reload that
changes the chain re-judges them all (`Consumer.Rejudge`, called from the config
apply): a route the new chain rejects is withdrawn, one it now accepts is
advertised, a changed `set metric` replaces the advertised metric, and the LSP
set is re-originated once. The chain cannot match on `level`: the level is where
IS-IS injects the route (every origination level), not a field the route arrives
with, so the `isis export` attachment neither carries nor sets it and a
`match level` there is refused at load.
<!-- source: internal/plugins/isis/redistribute/export.go -- Consumer.exportVerdict, Consumer.SetExportChain -->
<!-- source: internal/plugins/isis/redistribute/consumer.go -- Rejudge, judgeRoute -->
<!-- source: internal/plugins/isis/register.go -- init, MustRegisterRouteAttachment exportAttachment -->
<!-- source: internal/plugins/isis/export_chain.go -- parseExportChainTree, exportChainConfig.installOn -->

The compiled export chain and the typed IS-IS config share one `sdk.ConfigTx`
value. Rollback restores the exact previous chain before reconciling the old
config and re-judging retained routes. A failed runtime install attempts that
same restoration before it returns an error.

<!-- source: internal/plugins/isis/config_tx.go -- runtimeConfig -->
<!-- source: internal/plugins/isis/register.go -- runISISPlugin -->

## Trap: the generic withdraw carries no source

The orchestrator does not thread the source through the withdraw path. The
consumer therefore remembers the source at inject time and recovers it on
withdraw. Without that, the withdrawn and failure counters would always be
labeled with an unknown source.

## Trap: consumer re-registration on an SDK reconnect

The start callback can re-fire and build a fresh engine. A plain consumer
registration then fails with a conflict and redistribution into IS-IS silently
stops for the new engine. Use the re-register call, which replaces the stale
consumer.

## Trap: two distinct paths, do not conflate them

The FIB install of IS-IS routes is SPF to Loc-RIB to sysrib to the FIB backend
(see [`isis-9-spf-rib.md`](isis-9-spf-rib.md)). Redistribution is a different
path: the producer emits a route-change batch to the orchestrator, and the
consumer writes LSP TLVs. Redistribute events never program the kernel.

## Owned metrics

`ze_isis_redist_injected_total{source,afi,network_instance}`,
`ze_isis_redist_withdrawn_total{source,afi,network_instance}`,
`ze_isis_redist_inject_failures_total{source,network_instance}`, and
`ze_isis_lsp_reoriginations_total{level,network_instance}`.

Each `vrfISIS` scopes redistribution to its own routing table: `RegisterISISSources`
declares `InstanceRoutes: true`, each `vrfISIS` registers its own `*Consumer`
(holding its own `exportChain`) under its table via
`configredist.ReregisterConsumer(table, consumer)` and removes it on VRF deletion
via `configredist.UnregisterConsumer(table, consumer)`, and each `Source` stamps
its table ID (`NewSourceForTable(bus, table)`) on every IPv4 and IPv6 route-change
delta and replay.

## Coverage boundary

The functional test exercises the **config surface** only: validate accepts the
both-directions config and the self-import no-op. The producer emit and the
consumer TLV write are unit-tested with a fake bus and a fake injector. A
redistributed prefix appearing in a peer's RIB, and an IS-IS route reaching a BGP
peer, need raw Layer-2 and live in the interop scenario.
