# BGP Engine (`internal/component/bgp`)

The BGP protocol engine: TCP peer sessions, RFC 4271 FSM, lazy zero-copy UPDATE parsing and forwarding, policy filter chain evaluation, sharded attribute deduplication pools, YANG configuration, CLI tools, and plugin event dispatch. RIB storage, best-path selection, route server, route reflector, Graceful Restart state, RPKI, and BMP live in removable plugins under `internal/component/bgp/plugins/`, and pure wire primitives with no config lifecycle live in `internal/core/bgp/`.

## Primary design document (read first)

- `docs/architecture/bgp/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `ai/digests/bgp-reactor.md` | Peer lifecycle, session read loop, FSM, and event delivery to plugins |
| `ai/digests/wire-and-pools.md` | Wire encoding, buffer ownership, pools, and zero-copy gotchas |
| `docs/architecture/encoding-context.md` | When `ContextID` equality permits unchanged wire forwarding |
| `docs/architecture/buffer-architecture.md` | Buffer ownership, pooling, and deliberate-copy triggers |
| `docs/architecture/pool-architecture.md` | Sharded double-buffered `attrpool` handles and incremental compaction |
| `docs/architecture/update-building.md` | Building originated UPDATE messages and splitting oversized routes |
| `docs/architecture/bgp/structural-forwarding.md` | Route-server forwarding path structure and hot-path optimizations |
| `docs/architecture/bgp/fanout-dedup.md` | Sharing forwarding plans across peer destinations |
| `docs/architecture/bgp/egress-attribute-rules.md` | RFC 4271 provenance and egress wire admission order |
| `docs/architecture/behavior/fsm.md` | RFC 4271 FSM states, timers, and transitions |
| `docs/architecture/memory/lifetime-contracts.md` | Borrowed read-buffer lifetime rules (`RawMessage.IsAsyncSafe`) |
| `docs/architecture/api/architecture.md` | Engine-to-plugin bus model, cache control, and wire bytes in events |
| `docs/architecture/api/process-protocol.md` | Internal/external plugin RPC contract (`filter-update`, codecs, events) |
| `ai/patterns/bgp-family.md` | Registration pattern for new NLRI families, capabilities, and attributes |
| `ai/rules/performance.md` | Zero-allocation hot-path encoding (`WriteTo`) rules |
| `ai/rules/rfc-compliance.md` | RFC MUST/MUST NOT comments, wire diagrams, and conformance rules |

## Packages here

- `.` (`package bgp`) — Shared BGP subsystem types and event parsing helpers.
- `attrpool` — Sharded, double-buffered, reference-counted deduplication pools for wire attributes and NLRIs.
- `attrtable` — Attribute tables that store each value, AS path and attribute list once, with reference counts and a delayed free, and the hash index they share with the route store of `bgp-adj-rib-in`. They replace `attrpool` plugin by plugin.
- `blackholecfg` — Per-peer `blackhole` configuration reader shared by honoring, RPKI, and origination paths.
- `capturediag` — Diagnostic records for incomplete protocol event captures.
- `cli` — Offline and online BGP CLI commands (`decode`, `encode`, plugin debug shell).
- `cli/yang` — Embedded YANG schema module for BGP CLI tool commands.
- `config` — BGP configuration tree resolution (`ResolveBGPTree`), peer/group inheritance, implied filters, and doctor checks.
- `configjson` — BGP config JSON traversal, capability declaration extractors, and the registry where a plugin names the peers it keeps down.
- `drainverdict` — RFC 8326 stop-drain and instance-scoped live-drain wire rewrite verdicts (`GRACEFUL_SHUTDOWN`, `LOCAL_PREF` 0).
- `filter` — Route filtering helpers based on attribute matching rules.
- `filterapi` — Near-leaf policy, implied-filter, internal-session, and attribute-modification contracts shared without import cycles.
- `filterapi/filterapitest` — Shared test double for `filterapi.DefinitionNotifier`.
- `format` — JSON and text formatting of BGP messages directly from wire bytes.
- `fsm` — RFC 4271 Section 8 BGP Finite State Machine, timers, and BFD gating.
- `grmarker` — Reads the restart window from the declared RFC 4724 and RFC 9494 capabilities, and sets the Restart State bit and the per-family Forwarding State bits.
- `importobserve` — Opt-in pre-import route observation hooks.
- `message` — BGP message parsing and buffer-first building for OPEN, UPDATE, KEEPALIVE, NOTIFICATION, and ROUTE-REFRESH.
- `nlriconfig` — Configured BGP NLRI row codec (`bgp-nlri`), shared named-field YANG payload helpers (`Fields`, `Payload`, `Set`), and route row reader/formatter.
- `plugin` — BGP subsystem registration (`register.go`), whole-daemon and instance-scoped drain lifecycle, decomposed dynamic instance operations, and coordinator attachment.
- `policychain` — In-process BGP policy filter chain compiler, evaluator, and external `filter-update` bridge.
- `policyview` — Lazy read-after-set route view over `WireUpdate` with atomic tentative overlay journal.
- `reactor` — Multi-VRF BGP reactor event loop, dynamic instance add/reconcile/remove (`ConfigureInstance`, `RemoveInstance`), scoped `RunInstanceDrain`, peer session management, read/write loops, and recent-UPDATE cache.
- `reactor/filter` — Registration of the built-in loop-detection filter plugin entry and catalog metadata.
- `reactor/filter/yang` — Embedded YANG schema module for the BGP loop-detection filter.
- `reactor/loopdetect` — In-process AS-path loop-detection filter step, stage binding, and Prometheus metrics.
- `redistribute` — Bridges BGP RIB best-path changes with the generic redistribution subsystem.
- `retainedroutes` — Records the BGP routes the forwarding plane holds at a planned restart, puts them back as stale Loc-RIB candidates at the next start, and ends their wait.
- `retention` — Graceful Restart bus events: pre-DOWN family retention verdicts, passive validation lifetime cleanup, and the engine's end of a peer's retention.
- `rib` — Engine-side RIB helper types and wire commit utilities.
- `ribinspect` — Configured-list inspection filters (`community-list`, `as-path-list`) and the `request bgp rib query-selected` batching client shared by `bgp-rib` and `bgp-adj-rib-in`.
- `route` — Text-format BGP route parser producing wire-ready attributes and NLRI.
- `server` — BGP event dispatcher and plugin codec RPC handlers for the plugin server.
- `textparse` — Zero-allocation tokenizer and keyword resolver for BGP text commands.
- `transaction` — Named BGP route transactions queuing announcements and withdrawals until commit or rollback.
- `types` — Shared BGP route, next-hop, raw-message, update-receipt, and reactor interface types.
- `wireu` — Lazy-parsed `WireUpdate` container, zero-copy section iterators, AS_PATH transcoding, and UPDATE splitting.
- `yang` — Embedded YANG configuration, API, and debug schemas for BGP.
