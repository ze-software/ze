# Spec: bgp-peer-state-fsm-and-reason

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | The peer state an operator reads today is Ze's lifecycle name, not the RFC 4271 FSM state, so a peer sitting in Idle between connect retries reads "connecting" and Ze's "active" means the opposite of the RFC's Active. Operators used to other BGP implementations, which show the RFC state, misread every down peer. |
| RFC gaps | - |
| Depends | - |
| Phase | 5/5 |
| Handoff | - |
| Updated | 2026-12-03 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Native BGP peer answers and `monitor bgp` show the RFC 4271 Section 8.2.2
session FSM state and the reason the peer is in it. Reasons include a refused
dial with the retry time, operator shutdown, a prefix limit and a BFD wait.
Web and Looking Glass HTML use the FSM state for peer colour and status flags.
The public Looking Glass BGP API shows the FSM state and the reason code.

Owner decisions, in his words and choices:

| Decision | Owner's answer |
|----------|----------------|
| Show the FSM? | "should we not present the fsm? users probably expect it" |
| FSM only, or more? | "The information is useful, but we need both." Then: "peer state or reason for being idle for example" |
| Machine-readable outputs | JSON `state` is renamed too: it becomes the FSM state, and Ze's lifecycle moves to another field |
| Bucket | release/fixes |
| Connect failure reason | Recorded: why the last outbound connect failed (refused, timeout, no route) and the time until the next retry |
| Design | A, structured: `state-reason` code, `reason-detail`, `next-retry` |
| Lifecycle `active` | Renamed `passive` |
| Metrics | Lifecycle metrics stay; a new FSM gauge is added |
| When | Spec now; implementation in a later session |

Trigger: the website showcase recording of `monitor bgp` showed peer
127.0.0.4 as "connecting" while no speaker listened there, so the FSM was
cycling Connect to Idle (RFC 4271 Section 8.2.2, Connect state, Event 18:
"changes its state to Idle"). The lab peer at 172.29.0.2 later in the same recording showed
`state connecting` beside `fsm-state IDLE`.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/behavior/fsm.md` - the FSM states, events and BFD sub-states
  → Constraint: FSM names come from one ungated core leaf (`internal/core/bgp/fsmstate`, parallel to `internal/core/bgp/msgtype`) consumed by `internal/component/bgp/fsm/state.go` and every always-on or separately gated reader (`cli`, `lg`, `web`, `exabgp/bridge`): upper-case (IDLE, CONNECT, ACTIVE, OPENSENT, OPENCONFIRM, ESTABLISHED), lower-case JSON spelling, and RFC 4273 `bgpPeerState` 1..6 are all derived from that one table, never a second list (`ai/rules/principles.md`, declared once) and never by importing gated `internal/component/bgp/fsm` across `ze_bgp`
  → Decision: BFD sub-state is already shown as `bfd-sub-state` by `show bgp peer list` and `detail`; the reason column extends that precedent of "FSM state plus why"
- [ ] `docs/architecture/behavior/peer-lifecycle.md` - lifecycle versus FSM table (lines 30-50)
  → Constraint: this page states the two-level model; it becomes wrong the moment `state` changes meaning, so it is edited in the same phase
- [ ] `docs/architecture/api/birdwatcher-compat.md` - LG JSON contract
  → Constraint: both BGP protocol endpoints report `state`. Full `protocols/bgp` also returns `last_error`, copying the summary's fixed local cause or NOTIFICATION text, including its unsent marker.
- [ ] `ai/doors/system.md`, `bgp-engine.md`, `commands-cli.md`, `api-surfaces.md`, `plugin-infra.md`, `bgp-plugins.md`, `system-plugins.md`, `config-yang.md`, `le-tooling.md`
  → Constraint: a JSON key consumed by scripts, the LG, MCP and the ExaBGP bridge is a contract; it changes on purpose, with its page, and every consumer moves in the same change (no-layering: no period where both meanings exist)
  → Constraint: the LG and web hold no peer import; they read the `show bgp` command answer, so the new fields must be in that answer, not computed in the adapter
  → Constraint: the ExaBGP bridge can run as an external process; it reads peer state only through the `show bgp peer detail` command answer, so it follows the key rename and nothing else

### Standards references
- [ ] `docs/architecture/decisions/001-pull-model-metrics.md` (`Facts`) - Prometheus borrows the `bgpPeerState` numbers from RFC 4273 Section 4.
- [ ] `standards/rfc/short/rfc4271.md` - Section 8.2.2 state names (display-only reference; `Scope: cli`, no wire change)
  → Constraint: RFC 4271 Section 8.2.2, Connect state, Event 18 with no DelayOpenTimer: "changes its state to Idle." A peer retrying an unreachable address is in Idle between attempts, and the display must say Idle, not a Ze-invented name

**Key insights:** (minimal context to resume after compaction)
- Two state values exist per peer: lifecycle `plugin.PeerState` and session FSM `PeerInfo.FSMState`. Global and family summaries and peer detail already emit both under `state` (lifecycle) and `fsm-state` (uppercase session FSM).
- `Peer.SessionState()` returns Idle whenever no session object exists, which is the whole backoff wait: hence "connecting" beside IDLE
- `Session.Connect` returns both a wrapped TCP dial error and failures after a successful dial. Only an error from `DialContext` records a new dial reason. The backoff deadline is currently local to `Peer.run`.
- `idle-hold` covers both operator shutdown and prefix-limit hold; the two cannot be told apart from any output today
- Three consumers already expect FSM names nothing produces: LG `stateClass`, web `peerFlagFromState` (capitalised), dashboard `stateRank` (`idle`, `opensent`, `openconfirm`)

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/reactor/peer.go` - lifecycle `PeerState` and its names; the names also label `ze_peer_state_transitions_total` and `peerStateNames` (`peer_stats.go`) must match them
- [ ] `internal/component/bgp/reactor/reactor_api.go` - `reactorAPIAdapter.Peers` fills `PeerInfo.State` (lifecycle) and `FSMState` (`p.SessionState().String()`) for every peer
- [ ] `internal/component/bgp/reactor/peer_connection.go` - `Peer.SessionState` returns `fsm.StateIdle` when `p.session == nil`
- [ ] `internal/component/bgp/reactor/reactor_peer_list.go` - `putPeerLocked` and `dropPeerLocked` own map/list publication for configured and dynamic peers and reload rollback. `Reactor.Start` in `reactor.go` binds metrics after peers can already exist.
- [ ] `internal/component/bgp/reactor/peer_run.go` - `Peer.run` backoff loop: local `delay`, `p.clock.After(fsm.Jitter(delay))`, prefix-limit timer `plan.Delay`; dial errors logged at Debug only
- [ ] `internal/component/bgp/reactor/session_connection.go` - `Session.Connect` fires Event 18 and wraps a `DialContext` failure. It can also return early or fail to install a socket after a successful dial.
- [ ] `internal/component/bgp/plugins/cmd/peer/summary.go` - `handleBgpSummary` uses `addSummarySessionFields` for both `show bgp` and `show bgp family <afi> <safi>` (`cf5795bee0`). The shared rows carry lifecycle `state`, uppercase `fsm-state`, `last-error` and `state-changed`. `lastErrorString` and `closedWithoutNotification` select the last error.
- [ ] `internal/component/bgp/plugins/cmd/peer/peer.go` - `handleBgpPeerList` (`state`, `bfd-sub-state`), `handleBgpPeerDetail` (`state`, `fsm-state`), `handlePeerHistory` (returns recorded transitions). `registerAliases` selects `fsm-state` in `| summary` and returns the full peer rows in `| peers` on both summary commands.
- [ ] `internal/component/bgp/plugins/cmd/peer/health.go` - `state` in `show bgp health`
- [ ] `internal/component/cli/model_dashboard*.go` - `monitor bgp` parses `show bgp`, sorts by `stateRank`, colours by `stateColor`
- [ ] `internal/component/lg/handler_api.go` - `transformProtocols` copies `state` and `last-error` into the full BGP API. `transformProtocolsShort` currently copies `state` into both `state` and `info` in the short API.
- [ ] `internal/component/lg/render.go` - `stateClass` expects lower-case FSM names
- [ ] `internal/component/web/page_bgp_peers.go` - `peerFlagFromState` matches `Established` and `Idle`, capitalised
- [ ] `internal/exabgp/bridge/bridge_status.go` - `StatusPeers` reads `fsm-state` from detail and refuses a row without it
- [ ] `internal/component/mcp/ui/bgp-peer/app.js` - lower-cases `state` into a CSS class
- [ ] `internal/component/config/yang/coreyang/ze-types.yang` - `grouping peer-info` already describes `leaf state` as lower-case RFC 4271 FSM state; lacks `peer-state`, `state-reason`, `reason-detail`, `next-retry`
- [ ] `internal/component/bgp/yang/ze-bgp-api.yang` - `overview-output` uses `zt:peer-info` for each peer and declares a separate `fsm-state` leaf. Both the global `overview` and `overview-family` RPCs use this grouping. `peer-show-capabilities` and `peer-show-statistics` declare their own output `state` leaves. `bgp-health` describes the table in prose.
- [ ] `internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang` - `show bgp peer detail` description currently describes `'state'` as lifecycle and `'fsm-state'` as RFC 4271 state
- [ ] `internal/le/interoplab/bgp/check_special.go`, `check_delayopen.go`, `helper.go` - `zePeerState` reads `state` from `show bgp peer list` as the local admission barrier (`PeerStateEstablished` published after encoding contexts and forward facts) and `check_delayopen.go` checks `idle-hold`; moving `zePeerState` to `peer-state` preserves both

**Behavior to preserve:**
- Plugin state events (`up`/`down`, `rpc.SessionState`) and FSM events (`fsm.from`, `fsm.to`): the lifecycle enum is never serialised into an event, so the event contract is untouched
- `show bgp peer history` returns uppercase `fsm.State` names in `from` and `to`, with the recorded `reason`. `Peer.runOnce` appends ordinary transitions. `Peer.leaveSession` captures the exit from `ESTABLISHED` and `Peer.sessionDown` appends it after draining the receive delivery worker.
- `last-error` keeps a fixed cause for a local close without a built NOTIFICATION when no NOTIFICATION exists or the close is at least as recent. Otherwise it keeps the NOTIFICATION code and subcode, with ` (not sent)` for a failed send. With neither record, it stays empty. LG passes this text through as `last_error`.
- `bfd-sub-state` key and values
- Prometheus metric names `ze_peer_state` and `ze_peer_state_transitions_total` (scrapers depend on them); their label values are a design decision below

**Behavior to change:**
- JSON `state` becomes the RFC 4271 FSM state on global and family summaries, list, detail, health, statistics and capabilities. Ze's lifecycle moves to `peer-state`. Both summary commands migrate their raw answers, `| summary` and `| peers` together.
- Native peer answers carry the structured reason. `monitor bgp` and the summary table show the reason beside the state. Full and short Looking Glass BGP API `info` use the state and reason code. Web and Looking Glass HTML use the FSM state to colour or flag peers.
- The last outbound connect failure and the next retry time are recorded per peer and reach the reason
- Operator shutdown and prefix-limit hold become distinguishable
- Consumers that read `state` or `fsm-state` move to the new keys in the same change: dashboard, web, LG, MCP app, ExaBGP bridge, interop helper, terminal demo validators, fixtures, `.ci` tests

### Key migration inventory

The old `fsm-state` key is written by `addSummarySessionFields` and
`handleBgpPeerDetail`. `registerColumns`, `registerAliases` and the
`overview-output` YANG grouping also name it, as does the peer detail help.
`StatusPeers` reads it across the bridge boundary. Migrate those sites together.
The bridge fleet fixture and peer command tests pin the producer and consumer
shapes and migrate with them.

The fixture readers and rows under `internal/test/fixture` also migrate:
`pending_refusal_daemon_fixture.go`, `plugin_fixture_15_rpki.go`,
`plugin_fixture_15_show.go`, `plugin_fixture_scoped_peer_prefix_status_linux.go`,
`pppoe_redistribute_subscriber_linux.go`, `register_bgp_bfd_delay_open.go`,
`register_bgp_delay_open.go`, `rfc4271_next_hop_daemon_fixture.go` and
`role_incoming_open.go`. Use lowercase FSM values in their migrated `state` checks.
The replay fixture field `fsm-states` and bridge state event fields keep their
existing meanings. Searches for `fsm-state`, lifecycle `state` values and the
`show bgp` command paths cover Go, YANG, JavaScript, shell, Python and `.ci`
callers. The dispatcher is the control path for both summary producers and the
bridge's peer detail read.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Lifecycle peer state | `reactor/peer.go` `PeerState`, mirrored by `plugin/types_bgp.go` `PeerState` | Ze's own run state, shown as `state` everywhere | Extends: kept as the internal model and moved to its own JSON key; it stops being "the state" |
| Session FSM state | `fsm/state.go` `State.String`, `PeerInfo.FSMState`, `addSummarySessionFields`, peer detail | Uppercase RFC state in `fsm-state` on global and family summaries and peer detail | Extends: move the RFC 4271/4273 vocabulary to `internal/core/bgp/fsmstate` for gated and always-on consumers. `state` reports the lowercase name on every peer answer and replaces `fsm-state`. |
| BFD sub-state display | `Peer.bfdSubState`, `PeerInfo.BFDSubState`, `peer list`/`detail` `bfd-sub-state` | Explains why OpenSent is waiting | Extends: the reason derivation reads it for "waiting for BFD"; the key stays |
| Last error and NOTIFICATION record | `peer_stats.go` `recordNotification`, `PeerInfo.LastNotif*`, `summary.go` `lastErrorString` and `closedWithoutNotification`, `lg/handler_api.go` `transformProtocols` | The summary selects a fixed local close cause or the latest NOTIFICATION and LG copies its text. | Extends: the reactor formats the selected NOTIFICATION directly for the current reason. The last-error selector and LG pass-through keep both branches. |
| Admin hold | `NewPeer`, `Peer.Disable`, `Peer.Enable`, `applyAdminShutdownChange` | Starts held when configured and holds or releases on the existing runtime and config paths. | Extends: seed the reason detail from the startup shutdown message, record the message supplied when the hold is applied, and clear the detail when released. |
| Prefix-limit hold and timer | `holdDownAfterPrefixTeardown`, `raisePrefixHold`, `prefixReconnectDecision` (`peer_run.go`) | Sets `idle-hold` or waits `plan.Delay`; the family reaches `ze show warnings` only | Extends: the family and the wait deadline are stored on the peer so the reason can name them |
| Reconnect backoff | `Peer.run` local `delay`, `reconnectMin`/`reconnectMax` | Waits with jitter, deadline not stored | Extends: the deadline is stored so the reason can say "retry in Ns" |
| Dial error | `Session.Connect` | Wraps a failed `DialContext` call and passes post-dial setup errors through separately. | Extends: only the actual outbound TCP dial failure branch supplies a new dial error to the peer reason. |
| FSM transition history | `Peer.runOnce`, `Peer.leaveSession`, `Peer.sessionDown`, `fsmHistory`, `handlePeerHistory` | Records uppercase session FSM transitions and their reasons. | Reuse the existing history and keep its output contract. The new reason is part of the current peer answer. |
| Command columns and projections | `cmd/peer/peer.go` `registerColumns`, `registerAliases`, and `summary.go` column orders | Registers columns and the `summary` and `peers` pipes for global and family summaries. | Extends: register and select the new state and reason columns. The `peers` pipe carries the complete rows. |
| YANG peer-info grouping | `internal/component/config/yang/coreyang/ze-types.yang` `grouping peer-info`; `cmd/peer/yang/ze-peer-cmd.yang` | Models `state` as lower-case RFC 4271 FSM state on `peer-list`, `peer-show`, `overview`; `ze-peer-cmd.yang` prose names `'state'` lifecycle and `'fsm-state'` | Extends: adds `peer-state`, `state-reason`, `reason-detail`, `next-retry` to `grouping peer-info` and updates `ze-peer-cmd.yang` prose |
| Prometheus peer-state metrics | `reactor_metrics.go`, `peer_stats.go`, `Reactor.Start`, `putPeerLocked`, `dropPeerLocked`, `Peer.runOnce` | The push-model registry holds `ze_peer_state` and `ze_peer_state_transitions_total` for the lifecycle. | Extends: rename their `active` label value to `passive` and include `idle-hold` in help at the key cutover. Add a push-model `ze_peer_fsm_state{peer}` gauge owned by the current peer and session. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | Always-on code MUST NOT import a gated package. | agrees | Consumers outside `ze_bgp` (`cli`, `lg`, `web`, `exabgp/bridge`) import only the ungated pure-stdlib leaf `internal/core/bgp/fsmstate`, never gated `internal/component/bgp/fsm` |
| `ai/doors/bgp-engine.md` | Where it sits | the door covering `reactor/*.go`, `fsm/state.go`, `internal/core/bgp/fsmstate/*` | Every package under `internal/component/bgp` is gated by `ze_bgp` through the generated `internal/component/plugin/all/all_ze_bgp.go`. | agrees | Lifting the pure six-state RFC 4271/4273 vocabulary into `internal/core/bgp/fsmstate` (parallel to `internal/core/bgp/msgtype`) keeps `internal/component/bgp` compile-out clean |
| `ai/doors/plugin-infra.md` | Where it sits | the door covering `internal/component/plugin/types_bgp.go` | Outside the generated `all/` files, no package under `internal/component/plugin/` imports `internal/component/bgp/` | agrees | `plugin.PeerInfo` gains only plain string and `time.Time` value fields (`StateReason`, `ReasonDetail`, `NextRetry`) and renames `PeerStateActive` to `PeerStatePassive`, with zero `bgp` import |
| `ai/doors/bgp-plugins.md` | Boundaries | the door covering `internal/component/bgp/plugins/cmd/peer/*` | Reach the engine through the bus, DirectBridge or a text command, never a plain call into `reactor` or another component. | agrees | `cmd/peer` reads `PeerInfo` through the existing `reactorAPIAdapter.Peers` boundary and does not call into `Peer` directly |
| `ai/doors/config-yang.md` | Where it sits | the door covering `internal/component/config/yang/coreyang/ze-types.yang` | It holds zero BGP imports: the dependency runs from the generic loader into `bgp/config` | agrees | `ze-types.yang` adds pure YANG output leaves to `grouping peer-info` with no Go import change |
| `ai/doors/commands-cli.md` | Boundaries | the door covering `internal/component/cli/model_dashboard*.go` | A handler answers data, never text. | agrees | `cmd/peer` emits structured fields (`state`, `peer-state`, `state-reason`, `reason-detail`, `next-retry`) through `ApplyPipes`; the dashboard formats "retry Ns" only at render time |
| `ai/doors/api-surfaces.md` | Boundaries | the door covering `internal/component/lg/*`, `internal/component/web/*` | **Never import a protocol package to read state.** Ask the dispatcher. The LG and the web UI hold no RIB or peer import | agrees | LG and web continue querying `show bgp` through `CommandDispatcher` and import only the ungated `internal/core/bgp/fsmstate` vocabulary leaf, matching `internal/core/bgp/asn` |
| `ai/doors/system-plugins.md` | Boundaries | the door covering `internal/exabgp/bridge/bridge_status.go` | **Always-on code never imports a gated plugin.** Extract a shared helper to an `internal/core/` leaf first | agrees | `bridge_status.go` maps `state` back to ExaBGP's upper-case FSM spelling through the ungated `internal/core/bgp/fsmstate` leaf, never importing gated `internal/component/bgp/fsm` |
| `ai/doors/le-tooling.md` | Where it sits | the door covering `internal/le/interoplab/bgp/*`, `test/plugin/*.ci` | A shipped `ze` never links an `internal/le` package. | agrees | Interop helper updates (`check_special.go`, `check_delayopen.go`, `helper.go`, `names.go`) and `.ci` tests stay strictly under `internal/le/` and `test/` |
| `docs/architecture/behavior/peer-lifecycle.md` | Peer states (distinct from FSM states) | anchored to `reactor/peer.go`, `peer_run.go`, `reactor_api.go`, `peer_stats.go` | `Peer` has its own state enum that is coarser than `fsm.State` and reflects operator-visible peer status, not protocol detail. | departs | Owner approved showing RFC 4271 FSM state under `state`, moving lifecycle `PeerState` to `peer-state`, and renaming `PeerStateActive` (`active`) to `PeerStatePassive` (`passive`). This page is updated in the same phase |
| `docs/architecture/behavior/fsm.md` | TL;DR (Read This First) | `// Design:` page of `fsm/state.go`; anchored to `reactor/*`, `cmd/peer/peer.go` | IDLE→ACTIVE→CONNECT→OPENSENT→OPENCONFIRM→ESTABLISHED | agrees | Every peer answer's `state` uses these exact six RFC 4271 Section 8.2.2 states derived from one table (`internal/core/bgp/fsmstate` delegated by `fsm/state.go`); the page is updated only to document the derived lower-case spelling and RFC 4273 numbering |
| `docs/architecture/api/birdwatcher-compat.md` | 4. Response envelope | full and short BGP protocol adapters | A client MUST ignore members it does not recognize. | agrees | The full response gains `info`. Both BGP responses present the FSM state and reason code in that field. |
| `docs/architecture/api/birdwatcher-compat.md` | 5. Protocol object | `lastErrorString`, `closedWithoutNotification`, `transformProtocols` | The local close wins when no NOTIFICATION exists or the close is at least as recent. | agrees | `last_error` keeps both branches and the empty value. `state` stays present. `info` includes the FSM state and reason code only. |
| `docs/architecture/api/birdwatcher-compat.md` | Facts | `lastErrorString`, `transformProtocols` | The BGP Looking Glass `last_error` copies the peer summary's `last-error` without a change to its text. | agrees | The adapter passes `last-error` through for both a fixed local close and a NOTIFICATION, including the unsent marker. |
| `docs/architecture/api/commands.md` | Command Verb Taxonomy | `// Design:` page of `cmd/peer/*`, `cli/model_dashboard*.go`; anchored to `reactor/*`, `ze-peer-cmd.yang` | `monitor bgp` polls summary data every second and renders a dashboard. | agrees | `monitor bgp` keeps polling `show bgp` data and renders the new State and Reason columns from registered command columns; page example outputs are updated in the same phase |
| `docs/architecture/exabgp-bridge.md` | `status` is answered by the bridge | `// Design:` page and anchor of `internal/exabgp/bridge/bridge_status.go` | each state is the peer's `fsm-state`, the RFC 4271 Section 8.2.2 state as ExaBGP prints it (`IDLE`, `ACTIVE`, `CONNECT`, `OPENSENT`, `OPENCONFIRM`, `ESTABLISHED`). | departs | `fsm-state` is removed (no-layering) and `StatusPeers` reads `state` instead, mapping it back to ExaBGP's upper-case spelling via `internal/core/bgp/fsmstate` so the ExaBGP-facing output is byte-identical. This page is updated in the same phase |
| `docs/architecture/testing/interop.md` | GoBGP export-reload successor proof | `// Design:` page and anchor of `interoplab/bgp/check_special.go`, `check_delayopen.go`, `helper.go`, `names.go` | Ze's peer-list producer `handleBgpPeerList` serializes `reactorAPIAdapter.Peers`'s `Peer.State()`, not the raw session FSM state. | departs | `handleBgpPeerList` now serializes `Peer.State()` under `peer-state` (and FSM state under `state`), and `zePeerState` reads `peer-state` so `waitZePeerState` preserves the local admission barrier after encoding contexts and forwarding facts publish. This page is updated in the same phase |
| `docs/architecture/web-interface.md` | LG Data Access | `transformProtocols` and LG command dispatch | All BGP data is queried via `CommandDispatcher` | agrees | LG reads `state`, `state-reason` and `last-error` from `show bgp` through the existing authenticated read-only caller in user mode. |
| `docs/architecture/web-workbench-pages.md` | BGP | `// Design:` page and anchor of `web/page_bgp_peers.go`, `page_bgp_summary.go` | When reactor state is wired in, that function changes to FSM state and most peers stop being green. | agrees | `peerFlagFromState` now switches on FSM states from `internal/core/bgp/fsmstate`, matching this page's stated intent |
| `docs/architecture/core-design.md` | 19. Component Boundaries | `// Design:` page of `reactor/peer.go`, `peer_run.go`, `peer_admin.go`, `reactor_api.go`, `reactor_metrics.go`; anchored to `peer_admin.go`, `peer_stats.go` | Each component under `internal/component/` is independently removable. Cross-component coupling follows a strict hierarchy: | agrees | No component gains a forbidden import; cross-surface FSM state names live in `internal/core/bgp/fsmstate` and peer answers stay on the existing command dispatcher boundary |
| `docs/architecture/api/architecture.md` | RIB Ownership | `// Design:` page of `reactor/peer_stats.go`; anchored to `reactor/*`, `plugin/types_bgp.go` | **API programs own all RIB data and logic.** The engine is a minimal BGP speaker. | agrees | Only session/peer display state and failure reasons owned by the reactor are surfaced; no RIB or policy logic enters the engine |
| `docs/architecture/api/process-protocol.md` | Overview | `// Design:` page and anchor of `plugin/types_bgp.go`; anchored to `reactor/*` | The protocol is the same for all invocation modes (internal goroutine, external subprocess). | agrees | Plugin events (`up`/`down` and FSM `from`/`to`) are untouched (A-1 confirmed), and external plugins receive the updated command answers identically over RPC |
| `docs/architecture/api/json-format.md` | Field naming | anchored to `reactor/peer.go` | JSON keys are lowercase kebab-case, never camelCase and never snake_case. | agrees | All new and updated command keys (`state`, `peer-state`, `state-reason`, `reason-detail`, `next-retry`) and reason codes are lowercase kebab-case; LG keeps its documented `snake_case` exception |
| `docs/architecture/decisions/001-pull-model-metrics.md` | Consequences | anchored to `reactor/reactor_metrics.go` | New Ze Prometheus metrics should follow the registry-backed push model unless this decision is explicitly reopened. | agrees | Register the gauge with `metrics.Registry`. Its peer and session owners push values at publication, transition and release. |
| `docs/architecture/decisions/001-pull-model-metrics.md` | Facts | RFC 4273 Section 4 `bgpPeerState` | RFC 4273 Section 4 defines the BGP4-MIB `bgpPeerState` values as `idle(1)`, `connect(2)`, `active(3)`, `opensent(4)`, `openconfirm(5)` and `established(6)`. | agrees | The Prometheus gauge borrows this numbering for the six FSM states. |
| `docs/architecture/config/yang-config-design.md` | Type Library: `ze-types.yang` | anchored to `internal/component/config/yang/coreyang/ze-types.yang` | Defines reusable types and groupings imported by other modules. Contains no tree nodes (no containers, lists, or leaves). | agrees | New peer output leaves are added inside the existing reusable `grouping peer-info` in `ze-types.yang` with no top-level tree nodes |
| `docs/architecture/cli/command-verbs.md` | The axis: does the command change the system | anchored to `ze-peer-cmd.yang`, `ze-types.yang` | `show`, `monitor` and `resolve` change nothing. | agrees | All updated peer views (`show bgp`, `show bgp peer *`, `show bgp health`, `monitor bgp`) remain strictly read-only snapshots/polls |
| `docs/architecture/api/capability-contract.md` | Implementation Status | anchored to `reactor/peer.go` | - | silent | Governs OPEN capability injection via `rpc.CapabilityDecl`; this spec does not change capability negotiation or wire OPENs |
| `docs/architecture/api/ipc_protocol.md` | Overview | anchored to `reactor/peer.go` | - | silent | Governs IPC request/answer wire framing; command answers keep the same framing and change only peer-row payload fields |
| `docs/architecture/api/update-syntax.md` | Status | anchored to `reactor/peer.go` | - | silent | Governs `send bgp ... update text` route syntax; this spec touches no route announcement grammar |
| `docs/architecture/behavior/fsm-open-sent.md` | TL;DR | anchored to `reactor/peer.go`, `peer_run.go`, `peer_stats.go`, `fsm/state.go` | - | silent | Per-state runbook for OpenSent wire transitions and timers; this spec alters no OpenSent transition, only displays its existing state and BFD wait reason |
| `docs/architecture/bgp/structural-forwarding.md` | Four costs, and what replaced them | anchored to `reactor/peer.go` | - | silent | Governs structural UPDATE forwarding across peers; this spec makes no forwarding or wire change |
| `docs/architecture/config/syntax.md` | TL;DR (Read This First) | anchored to `reactor/peer.go` | - | silent | Governs configuration file syntax; this spec adds, removes, or renames no configuration statement |
| `docs/architecture/encoding-context.md` | TL;DR (Read This First) | anchored to `reactor/peer.go` | - | silent | Governs per-peer `EncodingContext` and `ContextID` zero-copy forwarding; untouched by peer state display |
| `docs/architecture/forward-congestion-pool.md` | Invariant | anchored to `reactor/peer.go` | - | silent | Governs outbound UPDATE congestion pooling and backpressure; untouched by peer state display |
| `docs/architecture/meta/role.md` | Keys Set | anchored to `reactor/peer.go` | - | silent | Governs RFC 9234 BGP role route metadata; untouched by peer state display |
| `docs/architecture/plugin/plugin-system.md` | Where each layer lives | anchored to `reactor/peer.go`, `peer_run.go` | - | silent | Governs plugin registration, startup stages, and exclusive claims; this spec adds no plugin, stage, or claim and adds only plain value fields to `PeerInfo` |
| `docs/architecture/plugin/rib-storage-design.md` | Overview | anchored to `reactor/peer.go`, `peer_run.go` | - | silent | Governs `bgp-rib` route storage and best-path election; untouched by peer state display |
| `docs/architecture/testing/ci-format.md` | Syntax Overview | anchored to `reactor/peer.go` | - | silent | Governs `.ci` runner directives and syntax; this spec adds standard `.ci` tests without changing the format |
| `docs/architecture/update-building.md` | TL;DR (Read This First) | anchored to `reactor/peer.go` | - | silent | Governs building outbound BGP UPDATE wire packets; this spec makes no wire change |
| `docs/architecture/wire/capabilities.md` | TL;DR (Read This First) | anchored to `reactor/peer.go` | - | silent | Governs BGP capability wire encoding and decoding; untouched by peer state display |
| `docs/architecture/behavior/fsm-active.md` | TL;DR | anchored to `reactor/peer_run.go`, `fsm/state.go` | - | silent | Per-state runbook for Active wire transitions and timers; this spec alters no Active transition, only reports the existing FSM Active state and `passive-wait` reason |
| `docs/architecture/behavior/fsm-connect.md` | TL;DR | anchored to `reactor/peer_run.go`, `fsm/state.go` | - | silent | Per-state runbook for Connect wire transitions and DelayOpen; this spec alters no Connect transition, only records dial error class and retry deadline after failure |
| `docs/architecture/behavior/fsm-established.md` | TL;DR | anchored to `reactor/peer_run.go`, `fsm/state.go` | - | silent | Per-state runbook for Established wire behavior; this spec alters no Established transition, only clears stored dial error and reports reason `none` |
| `docs/architecture/behavior/fsm-idle.md` | TL;DR | anchored to `reactor/peer_run.go`, `fsm/state.go` | - | silent | Per-state runbook for Idle wire transitions; this spec alters no Idle transition, only surfaces why a peer is in Idle via `state-reason` |
| `docs/architecture/bgp/protocol-event-capture.md` | Enabling it | anchored to `reactor/peer_run.go` | - | silent | Governs raw protocol event capture; this spec changes no wire packet or captured protocol event |
| `docs/architecture/diagnostics/event-history-rings.md` | Facts | `Peer.runOnce`, `Peer.leaveSession`, `Peer.sessionDown`, `handlePeerHistory` | `show bgp peer <sel> history` returns uppercase session FSM names in `from` and `to`, together with the recorded `reason`. | agrees | Both transition producers and the command keep the recorded values. Lowercase `state` and the new reason fields apply to live peer rows. |
| `docs/architecture/edge-cases/extended-message.md` | TL;DR | anchored to `reactor/peer_run.go` | - | silent | Governs RFC 8654 extended (>4096-byte) message negotiation; untouched by peer state display |
| `docs/architecture/memory/lifetime-contracts.md` | TL;DR | anchored to `reactor/peer_run.go` | - | silent | Governs borrowed wire buffer ownership and pooling lifetimes; this spec touches no wire buffers, storing only bounded error strings under `p.mu` |
| `docs/architecture/mrt.md` | Packages | anchored to `reactor/peer_run.go` | - | silent | Governs RFC 6396 MRT dump and stream recording; untouched by peer state display |
| `docs/architecture/api/text-format.md` | Current Format | anchored to `reactor/reactor_api.go` | - | silent | Governs legacy text event line format; A-1 confirmed no event serializes lifecycle `PeerState` |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | anchored to `reactor/reactor_api.go` | - | silent | Governs config verify/apply/rollback transactions; this spec adds no config transaction participant or root |
| `docs/architecture/wire/nlri-bgpls.md` | MP_REACH next hop | anchored to `reactor/reactor_api.go` | - | silent | Governs BGP-LS NLRI wire encoding; untouched by peer state display |
| `docs/architecture/behavior/fsm-open-confirm.md` | TL;DR | anchored to `fsm/state.go` | - | silent | Per-state runbook for OpenConfirm wire transitions; this spec alters no OpenConfirm transition, only displays its existing state and any BFD wait reason |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now. | agrees | Peer state and reason display touches neither VPP nor kernel dataplane backend validation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each. | agrees | Peer state display adds no configuration leaf and does not alter config validation verdicts |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation. | agrees | Unrelated firewall backend verification; untouched by peer state display |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it". | agrees | Data-plane backend naming is untouched by BGP peer state reporting |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it." | agrees | Peer state display touches no export filter chain or next-hop rewriting |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms: `policy { modify <name> { set { next-hop self \| unchanged \| auto \| <ip>; } } }` for matched/conditional rules, and built-in chain references `next-hop:self`, `next-hop:unchanged`, and `next-hop:auto` for peer-wide policy without a wrapper `modify` block. Selected by Thomas on 2026-11-23 ("Option A: Extend policy modify (self\|unchanged\|auto\|<ip>) AND provide built-in next-hop:self / next-hop:unchanged / next-hop:auto chain refs"). | agrees | Policy chain next-hop authoring is untouched by peer state display |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)"). | agrees | Export filter compilation is untouched by peer state display |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self"). | agrees | Export next-hop folding and raw-override provenance are untouched by peer state display |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains. Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { modify }`, are refused on import chains at config load. Selected by Thomas on 2026-11-23 ("Option A: Support IPv4 + IPv6/MP_REACH for explicit next-hop on both export and import; refuse self/unchanged/auto on import at config load"). | agrees | Import/export next-hop validation is untouched by peer state display |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes"). | agrees | Forwarded vs originated next-hop handling is untouched by peer state display |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?". | agrees | Implied-filter publishing is untouched by peer state display |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it. | agrees | Peer state and reason reporting adds no startup refusal condition and leaves daemon startup fault-isolation intact |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch. | agrees | Startup VPP/kernel mismatch behavior is untouched by peer state display |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | The two rows of 2026-11-26 above hold for the additional services only. | agrees | BGP still follows the existing essential-service boot path. The peer-state view reads peers after the engine starts. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running | agrees | The new peer fields leave the management-only boot behavior in place. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | The reactor publishes a read-only peer list, an atomic pointer to an immutable slice of its peers | agrees | The command reads reason values under `p.mu` through the existing peer info adapter. The filter-change subscriber keeps its published peer list and lock boundary. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers. | agrees | An invalid peer definition keeps its existing report path. The state and reason fields describe peers already exposed by the reactor. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment, including a neighbour held at startup whose configuration was corrected. | agrees | Retry deadlines report the existing waits. Configuration still decides which peers restart or keep their sessions. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why, rather than placing a comment only above the line or splitting the list across multiple lines. In Thomas's words (2026-11-23): "No, it should be on the same line and say what was added". | agrees | Config `\| implied` formatting is untouched by peer state display |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike, and with nothing written that registration is what runs | agrees | No bus participant registration or message name changes; peer state changes only the fields inside existing peer command answers |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody | agrees | Bus participant `send > to` semantics are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody | agrees | Bus participant `receive > from` semantics are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent means everything declared, empty means nothing. The bus enforces them when it receives the message | agrees | Bus allow-list enforcement is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | What is written on the participant and what is written in the `bus` section compile into one filter per participant. A disagreement between the two places, or between an allow-list and a destination on one participant, is refused at commit naming both lines | agrees | Bus filter compilation is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A plugin that must not duplicate another limits itself | agrees | Bus non-arbitration is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry | agrees | Bus effective-filter display is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all non-loopback listeners. | agrees | The peer field change uses the existing dispatcher and leaves gNMI listener and TLS behavior in place. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included | agrees | No subcommand or selector is added; `state`, `peer-state`, `state-reason`, `reason-detail`, and `next-retry` flow through existing `show bgp` commands and their generic pipe operators (`\| json`, `\| yaml`, `\| table`) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | A pipe operation works on the answer of the command before it. | agrees | Both summary paths keep the registered answer projections. `summary` selects the new keys and `peers` keeps the full rows. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed. | agrees | Peer state reports from the existing session. Restart marker storage and restart refusal stay with the graceful restart path. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter | agrees | No engine RPC operation or authorization profile is added or altered |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly | agrees | Event delivery queuing is untouched; peer state and reason changes apply only to command answers and Prometheus metrics |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails | agrees | The new fields add no dependency edge or start policy. External and internal callers use the existing command answer. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | Record the exact count, latest reason and time for each peer and route refusal class. | agrees | Peer state reasons use session data. Route refusal counts, reasons and times remain in the forwarding refusal record. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration | agrees | Peer state reads remain on the live dispatcher. Configuration parsing keeps the external plugin query path. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in (`session { flowspec-redirect-next-hop true; }`, default `false`), written automatically by `ze exabgp migrate` when a migrated neighbor uses Simpson actions or serves an API process on a FlowSpec family | agrees | FlowSpec next-hop wire emission is untouched by peer state display |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write that carries the stored sent receipt and no replay marker | agrees | Reading FSM state and its reason leaves owner and revision handling in the existing rebuild and replay writers. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured. | agrees | The new BGP fields are served after the existing LG configuration and start checks. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | Login form + session cookie (matching the web UI), plus header auth for scripts/programs. | agrees | LG continues to use the existing browser login, sessions and script authentication. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | Gate the JSON API under the same per-user authentication as HTML pages. | agrees | LG builds the new fields after the same authentication gate as its HTML pages in user mode. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches | agrees | LG retrieves peer fields through the existing dispatched `show bgp` answer and its RBAC check. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page and returned to the page it asked for after login | agrees | Updates to peer rendering occur after the existing login and redirect flow. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | The shared-secret authentication mode, and the leaf that holds its value, are both named `secret` on every surface with an `auth-mode` leaf | agrees | The peer fields add no authentication mode or configuration. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | In `open` mode it serves over plain HTTP or HTTPS, as the operator chooses, with no authentication. | agrees | The BGP protocols response keeps the configured LG listener and authentication behavior. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | The RFC 8522 API follows the same rule as the rest of the looking glass | agrees | The new protocol fields flow through the current API handlers and keep the configured transport rules. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | Use the 5.0 format for API 4 neighbor inspection. | agrees | The approved bridge follow-up owns that format. This prerequisite supplies its native FSM state and reason fields. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist | agrees | The ExaBGP wrapper remains an ordinary external bus endpoint reading `show bgp peer * detail` over the command dispatcher |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready` using Ze's positional wire grammar | agrees | The `status` migration reads a command answer. The UPDATE and control event encodings stay on their existing paths. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec) | agrees | Docker interop kernel capability checks are untouched; only `zePeerState` moves its JSON read from `state` to `peer-state` |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal. | agrees | The state-field migration keeps the comparison's restoration boundary and existing wire events. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | Repair the scoped VPN helper startup race in spec #4. | agrees | Interop `zePeerState` still waits for local admission by reading the renamed lifecycle field. The VPN helper startup fix retains its scope. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache | agrees | The changed YANG inputs use the existing source hash and regeneration check. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator. | agrees | Update the source schema. The first build produces the cache through the existing generator. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | Ctrl+C cancels active overlays or confirmation prompts and clears the input line without quitting | agrees | The peer answer and output schema change keeps the editor's input and prompt handling. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support. | agrees | The gauge tracks the current FSM and does not affect route decisions. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | Interface and neighbor change re-advertisement runs the first flip immediately | agrees | The gauge updates alongside the existing peer and session state with no new re-advertisement timer. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed | agrees | The peer metric reads session state and keeps the existing family re-advertisement path. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | A peer's link scope is published by the watch fan-out, the configuration reload and the establishment | agrees | Gauge publication follows peer and session custody. Link scope keeps its existing publication rules. |

## ExaBGP Bridge Requirements

ExaBGP 6.0, 5.0 and 4.2 compatibility is agreed (`ai/META-DECISIONS.md`,
"ExaBGP compatibility"): a script sees what ExaBGP would print. Sources read:
ExaBGP `main` (6.0, commit d6adb5ddf), `5.0` and `4.2` checkouts under
`~/Code/github.com/exa-networks/exabgp/`.

| ID | Requirement | ExaBGP source | Ze today | This spec |
|----|-------------|---------------|----------|-----------|
| E-1 | `status` lists each peer with `peer.fsm.name()`: the upper-case RFC 4271 state name | 6.0 `src/exabgp/reactor/api/command/reactor.py` `status`: `state = peer.fsm.name()`; `src/exabgp/bgp/fsm.py` `FSMState` (IDLE 0x01, ACTIVE 0x02, CONNECT 0x04, OPENSENT 0x08, OPENCONFIRM 0x10, ESTABLISHED 0x20), `FSM.name` returns `self.state.name` | `bridge_status.go` `StatusPeers` copies detail `fsm-state` (already upper case) | `fsm-state` is removed, so `StatusPeers` reads `state` and maps it back to the upper-case name through the ungated `internal/core/bgp/fsmstate` table (the same table `fsm/state.go` uses), never by upper-casing a string, never through a second list, and never by importing gated `internal/component/bgp/fsm`. Output unchanged |
| E-2 | `status` exists in 6.0 only (5.0 and 4.2 have no `status` command); the bridge answers it per `_answers_in_json` | 6.0 `reactor.py` `status`; absent from `5.0/src/exabgp/reactor/api/command` and `4.2/lib/exabgp/reactor/api/command` | `docs/architecture/exabgp-bridge.md`, "`status` is answered by the bridge" | Unchanged. The page's sentence "each state is the peer's `fsm-state`" is rewritten to name `state` in the same phase |
| E-3 | `fsm` event: ExaBGP writes the state entered alone, `{'state': fsm.name()}` | 6.0 `src/exabgp/reactor/api/response/json.py` `fsm`; 4.2 and 5.0 `fsm.py` `STATE.names` give the same upper-case spellings | `bridge_event_fsm.go` `fsmState` reads the `fsm` event's `to`, which ze writes from `fsm.State.String()` | Not touched: this spec changes command answers, not FSM events. AC-15b pins it |
| E-4 | `state` event values `connected`, `up`, `down` | 6.0 `response/json.py` (`connected`, `up`, `down`) | Built from ze's plugin state events (`up`/`down`) and the `connected` event, never from the lifecycle | Not touched; AC-15b pins it |
| E-5 | No ExaBGP output carries a ze lifecycle name | All of the above | True today (A-1) | The `active` → `passive` rename and `peer-state` reach no ExaBGP output; a bridge test greps the status and event outputs for the five lifecycle names |
| E-6 | ExaBGP marks an operator-disabled idle peer `DISABLED` in its neighbor data | 6.0 `src/exabgp/reactor/peer/peer.py` (`'state': 'DISABLED' if self._disable is not None and self.fsm == FSM.IDLE else self.fsm.name()`), read by `neighbor.py` `show neighbor` | The bridge refuses `show neighbor` / `peer show` as untranslated (`bridge_control_test.go`, refused table) | Out of this spec's change, but this spec makes it possible: `state` `idle` with `state-reason` `operator-shutdown` is exactly ExaBGP's DISABLED condition. Recorded as a known gap below, with the mapping the translation must use |

ExaBGP `status` does NOT print DISABLED: it prints `peer.fsm.name()` only, so
a disabled peer reads `IDLE` in `status` both in ExaBGP and through the bridge.
The bridge must not invent DISABLED there.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Operator or program runs a peer command (`show bgp`, `show bgp family <afi> <safi>`, peer list, detail, health, statistics or capabilities). The dashboard, web peers page, LG, MCP and ExaBGP `status` dispatch the existing commands.
- Prometheus scrape of the reactor metrics registry

### Transformation Path
1. Only an error returned by `DialContext` inside `Session.Connect` supplies a new dial reason. Record its class, bounded OS text and time under `p.mu`. Keep the existing FSM event and error propagation. A failure while installing an already-dialed socket retains its existing error path.
2. `Peer.run` stores the backoff deadline (and the prefix-limit timer deadline) on the Peer before it waits, and clears it when the wait ends
3. Startup configuration seeds the administrative hold and its exact message. Runtime `Disable` and reload adding a shutdown container update the hold and its message. `Enable` releases it and clears the detail. Prefix-limit hold records the family.
4. `reactorAPIAdapter.Peers` builds `plugin.PeerInfo`: `FSMState` (already), lifecycle `State` (already), and a derived reason (code, detail, next retry). The derivation is ONE function in the reactor, reading Peer state in a fixed precedence
5. The `cmd/peer` handlers write lowercase FSM `state`, lifecycle `peer-state` and the three reason fields, replacing `fsm-state`. Both global and family `| summary` projections select `state`, `peer-state`, and `state-reason` while retaining their existing session columns. `| peers` on both paths keeps each full peer row.
6. The dashboard renders State and Reason columns. Web and LG HTML colour and flag from `state`. Full and short LG BGP API adapters write `info` from the FSM state and reason code. The full answer copies `last-error` to `last_error`. The ExaBGP bridge maps `state` to its uppercase FSM name.
7. Keep the existing lifecycle metrics and update their labels at the cutover. The FSM gauge seeds Idle when a peer becomes visible without a session, including existing peers when the registry binds. Attaching a session seeds its current FSM state. The transition observer samples the actual FSM state while it owns the current peer and published session, so a queued callback cannot overwrite an attachment seed with an older transition value. Releasing the session restores Idle. Removing the peer revokes its write rights and deletes its series.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Reactor ↔ cmd/peer plugin | `plugin.PeerInfo` value through `reactorAPIAdapter.Peers` (self-contained value, no pointer) | Yes |
| Daemon ↔ CLI, web, LG, MCP, REST, gRPC | JSON command answer (kebab-case keys) through the shared dispatcher | Yes |
| Daemon ↔ ExaBGP bridge (may be external) | `show bgp peer * detail` JSON answer | Yes |
| Daemon ↔ Prometheus | metrics registry | Yes |

### Integration Points
- `reactorAPIAdapter.Peers` (`reactor_api.go`) - fills the new `PeerInfo` reason fields beside `State` and `FSMState`
- `cmd/peer` `registerColumns`, `registerAliases` and summary column orders register the new keys for both summary commands and align their `| summary` and `| peers` projections.
- `internal/core/bgp/fsmstate` (backed into `fsm/state.go`) - the single ungated pure-stdlib table for upper-case FSM names, lower-case JSON spellings, RFC 4273 numbers (1..6), and consumer lookup (`cli`, `lg`, `web`, `exabgp/bridge`) without crossing the `ze_bgp` compile-out gate
- `reactor_metrics.go`, `Reactor.Start`, `putPeerLocked`, `dropPeerLocked` and the session publication, transition and release paths in `Peer.runOnce` own FSM gauge updates. The `peer` label uses `PeerSettings.PeerKey` in host-and-port form, including the default port 179 and brackets around IPv6 addresses. Configured, dynamic and reloaded peers use the same ownership rules.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | LG (`handler_api.go`), web (`page_bgp_summary.go`), MCP (`app.js`), and dashboard (`model_dashboard.go`) read `show bgp` via the command dispatcher; none import `reactor` |
| No unintended coupling (components stay isolated) | Yes | `internal/component/plugin/types_bgp.go` imports only ungated `internal/core/bgp/fsmstate` and value types; zero `internal/component/bgp/` imports |
| No duplicated functionality (extends existing, does not recreate) | Yes | One reason derivation (`Peer.stateReasonLocked` in `peer_reason.go`); one FSM state table (`internal/core/bgp/fsmstate/fsmstate.go`) |
| Zero-copy preserved where applicable (refs, not copies) | Yes | N-A: no wire path touched; command answers and cached gauge handles only |
| Registration over hardcoding, outbound: new columns register through `registerColumns` | Yes | `registerColumns` and `registerAliases` in `internal/component/bgp/plugins/cmd/peer/peer.go` |
| Registration over hardcoding, inbound: the dashboard `stateRank`/`stateColor`, LG `stateClass`, web `peerFlagFromState`, and ExaBGP bridge `StatusPeers` derive their FSM spellings from the single ungated `internal/core/bgp/fsmstate` table rather than literal lists or gated `bgp/fsm` imports | Yes | `git grep` across `cli`, `lg`, `web`, `exabgp/bridge`, and `plugin` confirmed all production readers use `fsmstate.FromText` with zero `internal/component/bgp/fsm` imports |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No plugin event serialises the lifecycle `PeerState`, so renaming the JSON key leaves the plugin event contract intact | `internal/component/bgp/format/text.go` (`appendPeerJSON` emits only `group`, `local`, `name`, `router-id`, `remote`, `peer-owner`, `connection-id`); `format/session_events.go` (`AppendFSM` uses `fsm.State.String()`); `server/events.go` (`deliverPeerState` emits `rpc.SessionState` `"up"`/`"down"`) | A third-party plugin breaks silently | Audited `format/`, `server/`, and `pkg/plugin/` for `PeerState` and lifecycle names: zero hits | confirmed |
| A-2 | The documented Ze API is the compatibility boundary for the BGP protocol answers. | Sections 4 and 5 of `docs/architecture/api/birdwatcher-compat.md` allow extension members and require `state`. Phase 3 documents the exact `info` contents on both endpoints. | A third-party client can impose extra display assumptions. | Exercise Ze's full and short endpoints and adapters. Assert `state`, `info` limited to the FSM state and reason code, and exact full `last_error` text. | confirmed |
| A-3 | gNMI, telemetry and doctor read no peer state value | Direct grep of `internal/component/{gnmi,telemetry,doctor}` for `PeerState`, `PeerInfo`, `fsm-state`, `show bgp`, `idle-hold`, `connecting` | A collector silently changes meaning | Zero hits across all three packages | confirmed |
| A-4 | `net.OpError` from the dialer can be classified into refused, timeout, unreachable on both Linux and macOS | `internal/core/network/network.go` (`RealDialer.DialContext` delegates directly to stdlib `net.Dialer.DialContext`); `reactor/session_connection.go` (`Session.Connect` wraps with `fmt.Errorf("connect to %s: %w", addr, err)`) | Reason reads "other" on one platform | Source verified; standard POSIX `syscall.ECONNREFUSED`/`ETIMEDOUT`/`EHOSTUNREACH`/`ENETUNREACH`, `os.ErrDeadlineExceeded`/`context.DeadlineExceeded`, and `net.Error.Timeout()` work on Linux and darwin; unknown errors map to `connect-failed` with bounded OS text | confirmed |
| A-5 | A passive peer (connect false) waiting for inbound is in RFC Active while listening on a session and Idle when stopped/held/between cycles | Traced `peer_run.go`, `session.go`, `peer_connection.go`, `fsm/fsm.go`: `runOnce` creates passive `Session` (`f.passive = true`), fires start → FSM enters `Active`, publishes `p.session`, skips outbound dial (`!IsActive()`), and awaits `Accept` (`SessionState()` returns `Active`); while stopped, admin-held (`holdAdminDown`), prefix-held (`holdDownAfterPrefixTeardown`), or between cycles, `p.session == nil` so `SessionState()` returns `Idle` | The display contradicts the RFC for passive peers | Traced passive path across `peer_run.go`, `session.go`, `peer_connection.go`, `fsm.go`: matches RFC 4271 Section 8.2.2 in every state (`state: active`, `peer-state: passive`, `state-reason: passive-wait` while listening; `state: idle` while held/stopped) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | ExaBGP `status` output changes after the input key migration. | Runner test `TestFleetAnswersStatusFromZesPeerList` or byte comparison fails. | The bridge reads `state` and maps it to the existing uppercase spelling. Pin exact text and JSON before and after. |
| R-2 | A consumer still reads `state` as the lifecycle (an `established` match keeps working by coincidence, `connecting`/`idle-hold` matches silently never fire) | grep for the lifecycle names outside `peer-state` readers finds a hit | Phase 1 inventory: every reader in the research table moves in the same phase; a review grep for the five lifecycle literals |
| R-3 | The reason derivation reads Peer fields set by different goroutines and shows a stale or contradictory reason (retry deadline from a cycle that already ended) | A reason with a `next-retry` in the past, or `connect-refused` beside `established` | All reason fields written and read under `p.mu`; the deadline is cleared when the wait ends; established clears connect error; a unit test drives the sequence |
| R-4 | Reason precedence is wrong when several apply (admin hold while a connect error is still stored) | Unit table test of combinations | One fixed precedence, documented in the spec and the page: operator-shutdown, prefix-limit, bfd-wait, eligible NOTIFICATION, connect error, passive-wait, none (AC-17) |
| R-5 | Renaming lifecycle `active` to `passive` breaks a Prometheus dashboard keyed on `to="active"` | Metric label change in the changelog | Owner approved the rename; `docs/guide/monitoring.md` states it |
| R-6 | Classifying OS dial errors differs by platform (macOS vs Linux errno) | Unit test red on darwin | Classify with `errors.Is` on the `syscall` errno set and `os.ErrDeadlineExceeded`/`net.Error.Timeout()`; unknown errors map to `connect-failed` with the OS text in `reason-detail`, never to a guessed class |
| R-7 | Golden or `.ci` expectations change (`peer-admin-shutdown.ci` matches `idle-hold` in `state`) | Functional red | Each changed expectation goes to an independent `ze-test-judge` before it lands (`ai/META-DECISIONS.md`, test changes) |
| R-8 | An LG client assumes the existing contents of `info`. | A client displays the new text incorrectly. | Document `info` in the Ze contract. Check full and short replies with the FSM state and reason code, and keep existing full `last_error` values. |
| R-9 | A candidate, delayed callback or removed peer updates the gauge after the current owner changes. | An unpublished FSM appears in a scrape, a replacement's value regresses, or a deleted label reappears. | Gauge writes check peer and session custody under the same serialization as publication, release and removal. Test candidate overlap, queued notifications and removal followed by re-addition. |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Nothing on the wire. Operators and scripts read a wrong or missing state; the ExaBGP bridge `status` line could change; LG clients could mis-colour peers |
| How is it reverted? | Single-commit reverts per phase; no config or stored state changes |
| Who else touches this path? | `spec-bgp-fsm-delayopen-and-automatic-start` (in progress, FSM and `peer_run.go`); BFD strict-mode work (`bfd-sub-state`); terminal demo validators |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show bgp peer list` with a peer whose remote address refuses TCP | → | `Peer.run` stores the dial error and deadline; `reactorAPIAdapter.Peers` derives the reason; `handleBgpPeerList` writes it | `test/plugin/peer-state-connect-refused.ci` |
| `show bgp peer detail` after `request peer disable` (operator shutdown) | → | admin hold reason; `handleBgpPeerDetail` | `test/plugin/peer-admin-shutdown.ci` (updated expectations) |
| `show bgp` summary over a peer held by a prefix limit with reconnect never | → | prefix-limit reason with family | `test/plugin/peer-state-prefix-limit-hold.ci` |
| Global and family BGP summaries with established and down peers | → | `handleBgpSummary`, `addSummarySessionFields` and registered `summary` and `peers` projections | `TestBgpSummaryPipeKeepsSessionRows` |
| `monitor bgp` dashboard | → | `parseDashboardSnapshot`, State and Reason columns | `TestDashboardRendersFSMStateAndReason` |
| ExaBGP bridge `status` | → | The real runner dispatches peer detail and `StatusPeers` reads `state`. | `TestFleetAnswersStatusFromZesPeerList` and bridge unit byte checks |
| `protocols/bgp` and `protocols/short` | → | Existing LG handlers read the summary and transform the BGP protocol objects. | `TestAPIBGPProtocolsCarryFSMStateAndReason` |
| Prometheus scrape | → | Registration and publication seed `ze_peer_fsm_state`. The selected session owns updates until release. Peer removal deletes its series. | `TestPeerFSMStateGauge` and `test/plugin/metrics-peer-fsm-state.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Peer list, detail, health, statistics, capabilities, and global and family summaries, including `\| summary` and `\| peers` | Each peer row carries the lowercase session FSM as `state` (`idle` with no session). The family command keeps the existing peer selection, family metadata and `family-negotiated` where applicable. The compact table retains its existing session columns. |
| AC-2 | Same answers | Each peer row carries `peer-state` (`stopped`, `connecting`, `passive`, `established` or `idle-hold`) and `state-reason` so the lifecycle and reason remain available. The full rows retain applicable `reason-detail` and `next-retry`. The `state` field supersedes `fsm-state` throughout. |
| AC-3 | Outbound peer to an address where nothing listens, read between attempts | `state` is `idle`, `state-reason` is `connect-refused`, `reason-detail` carries the OS error text, `next-retry` is an RFC 3339 time in the future |
| AC-4 | Outbound dial times out / host or network unreachable | `state-reason` is `connect-timeout` / `connect-unreachable`; an unclassified error is `connect-failed` with the OS text. A successful dial followed by a session setup failure keeps its normal failure and retry handling without inventing a dial error. |
| AC-5 | Peer held by startup shutdown config, a runtime disable, or a config commit that adds the shutdown container | Once held, reports `state` `idle`, `peer-state` `idle-hold` and `state-reason` `operator-shutdown`. `reason-detail` carries the exact message for that hold, empty when the hold has no message. There is no retry deadline while held. Releasing the hold clears its detail. |
| AC-6 | Peer held by a prefix limit with reconnect never | `state` `idle`, `peer-state` `idle-hold`, `state-reason` `prefix-limit`, `reason-detail` names the family; distinguishable from AC-5 |
| AC-7 | Peer waiting on the prefix-limit reconnect timer | `state-reason` `prefix-limit`, `next-retry` the timer deadline |
| AC-8 | AC-17 selects a recorded NOTIFICATION as the current reason | `state-reason` is `notification-received` or `notification-sent`. Format `reason-detail` directly from that record's code and subcode and append ` (not sent)` for a failed send. This gives the selected NOTIFICATION's text even when an at-least-as-recent local close independently supplies `last-error`. |
| AC-9 | Session in OpenSent or OpenConfirm with a BFD sub-state pending | `state-reason` `bfd-wait`, `reason-detail` the sub-state name |
| AC-10 | Passive peer (connect false) waiting for the remote | `peer-state` `passive`, `state-reason` `passive-wait` |
| AC-11 | Established peer | `state-reason` `none`; no `next-retry`; a stored connect error from an earlier attempt is cleared |
| AC-12 | `monitor bgp` | Shows a State column with the FSM state and a Reason column with the reason code plus "retry Ns" when `next-retry` is set; sort and colour follow the FSM state |
| AC-13 | Web peers page and LG HTML | An established peer is flagged and coloured up; idle/connect/active/opensent/openconfirm are coloured down; no peer falls into the unknown class |
| AC-14 | Full `protocols/bgp` and short `protocols/short` responses for BGP peers | Both report the native FSM state in `state` and contain only the FSM state and reason code in `info`. The full response copies the exact summary `last-error`, retaining the fixed cause when a local close without a built NOTIFICATION is at least as recent or there is no NOTIFICATION. Otherwise it keeps the NOTIFICATION text with the unsent marker if applicable. It is empty when neither record exists. |
| AC-15 | ExaBGP bridge `status` / `daemon status`, text and JSON | For every peer, prints ExaBGP's `FSM.name()` spelling of the peer's FSM state (`IDLE`, `ACTIVE`, `CONNECT`, `OPENSENT`, `OPENCONFIRM`, `ESTABLISHED`), byte-identical to the answer before this spec for the same FSM state; a row without `state` still answers `error`, never a guessed state (E-1, E-2) |
| AC-15b | ExaBGP `fsm` and `state` events (`connected`, `up`, `down`) through the bridge | Byte-identical before and after this spec, in text and JSON, for API 4.2, 5.0 and 6.0 scripts (E-3, E-4) |
| AC-15c | Lifecycle rename `active` → `passive` | No ExaBGP-facing output contains a lifecycle name, before or after (E-5) |
| AC-16 | Prometheus scrape before session attachment, during transitions and after release or removal | A published peer without a session reports Idle (1), including before the first session. Attaching a session reports its current state. Only the current session updates the gauge with RFC 4273 numbering, and release restores Idle. Peer removal deletes the series. Candidates and old sessions cannot overwrite or recreate it. Peers sharing an address on different ports have independent series. Existing lifecycle metrics keep their names and labels, with `passive` replacing the `active` lifecycle value and help listing `idle-hold`. |
| AC-17 | The reason when several conditions hold | Follows the precedence operator-shutdown, prefix-limit, bfd-wait, eligible NOTIFICATION, connect error, passive-wait, none. A newer dial failure supersedes an older NOTIFICATION for the current reason. |
| AC-18 | `show bgp peer <sel> history` after a session establishes and closes | Returns uppercase session FSM names and recorded reasons for the earlier transition and the exit from `ESTABLISHED`. Live `state`, `peer-state` and the reason fields describe the current peer only. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Operator opens `monitor bgp` while a peer is unreachable | dial error → Peer → PeerInfo → `show bgp` → dashboard | `test/plugin/peer-state-connect-refused.ci` plus `TestDashboardRendersFSMStateAndReason` |
| 2 | Operator shuts a peer down and checks why it is idle | `request peer disable` → admin hold → reason → `show bgp peer detail` | `test/plugin/peer-admin-shutdown.ci` |
| 3 | Script polls `show bgp | json` for peers not established | `state` FSM value | `test/plugin/peer-state-connect-refused.ci` |
| 4 | Looking Glass user reads a BGP protocol object | `show bgp` → full and short protocol adapters | Full and short BGP API and adapter tests |
| 5 | ExaBGP script sends `status` | bridge → `show bgp peer * detail` → `StatusPeers` | `TestFleetAnswersStatusFromZesPeerList` and exact byte comparison |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestPeerReasonPrecedence` | `internal/component/bgp/reactor/peer_reason_test.go` | AC-5 to AC-11 and AC-17. Include sent, received and unsent NOTIFICATIONs, an at-least-as-recent fixed local close with a selected NOTIFICATION, and a newer dial failure. | |
| `TestAdminShutdownChangeFollowsPresenceOnly` | `internal/component/bgp/reactor/peer_admin_test.go` | AC-5. Check the exact reason message when a commit adds the hold, clearance on release and the existing behavior when container presence stays the same. | |
| `TestDialErrorClassification` | `internal/component/bgp/reactor/peer_reason_test.go` | AC-4. Check refused, timeout, host or network unreachable and an unknown dial error. Drive a successful TCP dial followed by a setup failure and assert it adds no dial reason for that attempt. | |
| `TestBackoffDeadlineStoredAndCleared` | `internal/component/bgp/reactor/peer_run_test.go` | AC-3, AC-7, AC-11: deadline set before the wait, cleared after; connect error cleared on established | |
| `TestPeersInfoCarriesFSMStateAndReason` | `internal/component/bgp/reactor/reactor_api_test.go` | AC-1, AC-2 at the adapter | |
| `TestPeerAnswersCarryStateKeys` | `internal/component/bgp/plugins/cmd/peer/peer_test.go` | AC-1, AC-2 on every peer handler; no `fsm-state` | |
| `TestPeerDetailCarriesTheFSMState` | `internal/component/bgp/plugins/cmd/peer/fsm_state_test.go` | AC-1, AC-2, E-1. Migrate peer detail from uppercase `fsm-state` to lowercase `state` while retaining the same session FSM. | |
| `TestBgpSummaryPipeKeepsSessionRows` and `TestBgpSummarySumsMeasuredBuffersForSelectedPeers` | `internal/component/bgp/plugins/cmd/peer/summary_projection_test.go` | AC-1, AC-2. Cover both summary paths with raw JSON, `\| summary \| json` and `\| peers \| json`. Require lower-case `established` and `idle`, lifecycle and reason keys, preserved compact session columns and full peer rows. Verify family selection excludes an out-of-family peer and retains `family-negotiated`. | |
| `TestSessionDownFollowsBufferedDeliveries` and `TestDispatchShowBGPPeerHistory` | `internal/component/bgp/reactor/peer_run_test.go`, `internal/component/bgp/plugins/cmd/peer/dispatch_test.go` | AC-18. Cover an earlier transition and the real exit from `ESTABLISHED` with the recorded reason. Verify dispatch returns the uppercase states and reason verbatim. | |
| `TestLastErrorNamesCloseWithoutNotification`, `TestBgpSummaryLastErrorSeparatesToldFromCouldNotTell` and `TestBgpSummaryStateChangedAndLastErrorEmpty` | `internal/component/bgp/plugins/cmd/peer` | AC-14 producer. Keep existing assertions and add an equal-time local close and NOTIFICATION case to pin precedence. | |
| `TestDashboardRendersFSMStateAndReason` | `internal/component/cli/model_dashboard_test.go` | AC-12 | |
| `TestStateClassCoversEveryFSMState` | `internal/component/lg/render_test.go` | AC-13 LG, derived from the FSM name table | |
| `TestBGPPeersStateColorCoding` and `TestFetchBGPSummaryPeersJSON` | `internal/component/web/handler_bgp_test.go` | AC-13 web. Cover lowercase FSM acquisition and render checks for up and down peers. | |
| `TestTransformProtocolsCarriesFSMStateAndReason` and `TestTransformProtocolsShortCarriesFSMStateAndReason` | `internal/component/lg/handler_api_test.go` | AC-14. Check `state` and exact `info` in both adapters with OS dial text and shutdown messages supplied as `reason-detail`. In the full adapter check exact fixed local cause, sent and unsent NOTIFICATION, and empty `last_error`. | |
| `TestAPIBGPProtocolsCarryFSMStateAndReason` | `internal/component/lg/handler_api_test.go` | AC-14. Dispatch both HTTP endpoints to a BGP summary fixture. Require matching FSM state and safe `info` in both, and the summary's exact `last_error` in the full reply. | |
| `TestFleetAnswersStatusFromZesPeerList` | `internal/plugins/exabgp/bridgerun/fleet_test.go` | AC-15. The running bridge requests peer detail with the new lowercase `state` and emits the existing uppercase answer. | |
| `TestStatusPeersReadsFSMState` | `internal/exabgp/bridge/bridge_status_test.go` | AC-15, E-1: every FSM state in the new `state` key prints ExaBGP's upper-case name; an operator-disabled peer prints `IDLE`, not `DISABLED`; a row without `state` answers `error` | |
| `TestStatusReplyUnchangedAcrossStateRename` | `internal/exabgp/bridge/bridge_status_test.go` | AC-15, E-1, E-2: text and JSON `status` answers for a fixed peer set are byte-identical to the answers pinned before the rename | |
| `TestBridgeOutputCarriesNoLifecycleName` | `internal/exabgp/bridge/bridge_status_test.go` | AC-15c, E-5: status and event outputs contain none of `stopped`, `connecting`, `passive`, `idle-hold` | |
| existing `fsm` / `state` event tests | `internal/exabgp/bridge/bridge_event_*_test.go` | AC-15b, E-3, E-4: run unchanged and stay green | |
| `TestPeerFSMStateGauge` | `internal/component/bgp/reactor/reactor_metrics_test.go` | AC-16. Scrape pre-start configured and newly published peers at Idle. Attach a session already advanced and check its state, transition and reset. Inject candidate and retired callbacks, including after removal and re-addition of the same endpoint. Assert removal deletes the series while another peer at the same IP with a different port keeps its value. | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `ze_peer_fsm_state` value | 1-6 | 6 | 0 (never emitted) | 7 (never emitted) |
| `next-retry` | now to now + reconnect-max (or prefix timer) | deadline equal to now | past time never shown (cleared) | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `peer-state-connect-refused` | `test/plugin/peer-state-connect-refused.ci` | Peer to a closed loopback port: list and summary show `idle` or `connect`, reason `connect-refused`, a future `next-retry` | |
| `peer-admin-shutdown` | `test/plugin/peer-admin-shutdown.ci` | AC-5 at startup and runtime. Check the native reason fields and exact messages in both holds, enable the peer between them and retain the existing RFC 9003 wire assertion. | |
| `peer-state-prefix-limit-hold` | `test/plugin/peer-state-prefix-limit-hold.ci` | Prefix limit with reconnect never: reason `prefix-limit` with the family | |
| `metrics-peer-fsm-state` | `test/plugin/metrics-peer-fsm-state.ci` | Scrape shows `ze_peer_fsm_state` 6 once established | |
| `metrics-session-lifecycle` | `test/plugin/metrics-session-lifecycle.ci` | Updated if it names `active` | |
| ExaBGP suite | `./le test functional exabgp` | Existing ExaBGP event and route cases retain their current behavior, including `fsm` and `state` events (AC-15b). Bridge runner and unit tests cover `status` (AC-15). | |

### Interop Tests
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A | - | - | `Scope: cli` — no wire-visible change, only what Ze reports about its own state. Interop helpers (`zePeerState` in `check_special.go`, `helper.go`) move to `peer-state` to preserve the existing admission barrier | |

## Files to Modify
- `internal/component/bgp/reactor/peer.go`, `peer_admin.go` - rename lifecycle `active` to `passive` and store reason fields. Seed and update the exact administrative shutdown message for startup, config and runtime holds. Release clears it.
- `internal/component/bgp/reactor/peer_run.go`, `session_connection.go` - record actual `DialContext` failures, backoff and prefix-timer deadlines. Clear stale reasons after establishment. Publish the gauge on actual session attachment, transition and release.
- `internal/component/bgp/reactor/reactor_api.go` - fill PeerInfo reason fields
- `internal/component/bgp/reactor/peer_stats.go`, `reactor_metrics.go` - existing lifecycle label cutover and help, plus FSM gauge registration.
- `internal/component/bgp/reactor/reactor.go`, `reactor_peer_list.go` - seed existing peers at gauge registration. Keep series publication and removal aligned with peer custody across configured, dynamic and reload paths.
- `internal/component/plugin/types_bgp.go` - PeerInfo reason fields; lifecycle `passive` name
- `internal/component/bgp/fsm/state.go` - delegate upper-case, lower-case, and RFC 4273 number lookups to `internal/core/bgp/fsmstate`
- `internal/component/bgp/plugins/cmd/peer/peer.go`, `summary.go`, `health.go`, `fields.go` - migrate peer keys, column registrations and global and family summary aliases together.
- `internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang` - update `show bgp peer detail` and peer command prose descriptions (`state` is FSM, `peer-state` is lifecycle, `fsm-state` removed, reason fields documented)
- `internal/component/config/yang/coreyang/ze-types.yang` - add `peer-state`, `state-reason`, `reason-detail`, `next-retry` leaves to `grouping peer-info`
- `internal/component/bgp/yang/ze-bgp-api.yang` - remove the separate `fsm-state` leaf from the shared `overview-output` grouping. Align the dedicated `peer-show-capabilities` and `peer-show-statistics` output leaves and `bgp-health` help with the new state and reason keys.
- `internal/component/cli/model_dashboard.go`, `model_dashboard_sort.go`, `model_dashboard_render.go` - State and Reason columns using `internal/core/bgp/fsmstate`
- `internal/component/lg/handler_api.go`, `render.go`, `handler_ui.go` - birdwatcher `state`/`info` fields and colouring using `internal/core/bgp/fsmstate`
- `internal/component/web/page_bgp_peers.go`, `page_bgp_summary.go` - flag and colour from FSM state using `internal/core/bgp/fsmstate`
- `internal/component/mcp/ui/bgp-peer/app.js` - CSS class from FSM state
- `internal/exabgp/bridge/bridge_status.go` - read `state`, map back to ExaBGP's upper-case spelling via `internal/core/bgp/fsmstate`
- `internal/component/bgp/plugins/cmd/peer/fsm_state_test.go`, `internal/plugins/exabgp/bridgerun/fleet_test.go` - migrate the detail producer and runner fixture checks to lowercase `state` while retaining ExaBGP output checks.
- `internal/component/bgp/reactor/peer_admin_test.go`, `reactor_metrics_test.go`, `internal/component/lg/handler_api_test.go`, `internal/component/web/handler_bgp_test.go` - prove config-driven hold, gauge ownership, LG API answers and web colouring.
- `internal/le/interoplab/bgp/check_special.go`, `check_delayopen.go`, `helper.go`, `names.go`; `internal/le/site/terminaldemo/*` validators; `internal/test/fixture/*` readers of `state`/`fsm-state` (`zePeerState` reads `peer-state` to preserve the admission barrier and `idle-hold` checks)
- `test/plugin/peer-admin-shutdown.ci`, `test/plugin/metrics-session-lifecycle.ci`
- Docs: `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/behavior/fsm.md`, `docs/architecture/diagnostics/event-history-rings.md`, `docs/architecture/api/birdwatcher-compat.md`, `docs/architecture/api/commands.md`, `docs/architecture/exabgp-bridge.md`, `docs/architecture/testing/interop.md`, `docs/architecture/web-interface.md`, `docs/architecture/web-workbench-pages.md`, `docs/guide/monitoring.md`, `docs/guide/bgp-peering.md`, `docs/guide/configuration.md`, `docs/guide/looking-glass-howto.md`, `docs/features/cli-commands.md`, `docs/features/configuration.md`

## Files to Create
- `internal/core/bgp/fsmstate/fsmstate.go` - ungated pure-stdlib leaf declaring the six RFC 4271 Section 8.2.2 FSM states, upper/lower spellings, and RFC 4273 `bgpPeerState` 1..6 numbers (parallel to `internal/core/bgp/msgtype`)
- `internal/core/bgp/fsmstate/fsmstate_test.go`
- `internal/component/bgp/reactor/peer_reason.go` - the one reason derivation and dial error classification
- `internal/component/bgp/reactor/peer_reason_test.go`
- `test/plugin/peer-state-connect-refused.ci`
- `test/plugin/peer-state-prefix-limit-hold.ci`
- `test/plugin/metrics-peer-fsm-state.ci`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/config/yang/coreyang/ze-types.yang` (`grouping peer-info` already defines `leaf state` as lower-case RFC 4271 FSM state; add `peer-state`, `state-reason`, `reason-detail`, `next-retry`), `internal/component/bgp/yang/ze-bgp-api.yang` (migrate `overview-output`, `peer-show-capabilities`, `peer-show-statistics` and `bgp-health`), and `internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang` (update prose descriptions, removing `fsm-state`) |
| YANG validation constraints | Yes | Keep the `state` output as the lowercase FSM value. Add applicable lifecycle and reason leaves to the shared grouping and dedicated capabilities and statistics outputs. No config input changes. |
| YANG custom validators | N-A | No new input |
| CLI commands/flags | No | Existing commands; answers change |
| CLI grammar (keyword before value) | N-A | No grammar change |
| Editor autocomplete | N-A | No new input |
| Functional test for new RPC/API | Yes | `test/plugin/peer-state-connect-refused.ci`, `peer-state-prefix-limit-hold.ci` |
| Pipe completeness | Yes | Both summary paths preserve the compact fields from `summary` and the complete peer rows from `peers`. Verify the new keys through the registered pipes. |
| Env var registration | N-A | No env var |
| Doctor check for runtime dependencies | N-A | No runtime dependency added |
| Prometheus counters/metrics | Yes | New `ze_peer_fsm_state{peer}` gauge; `ze_peer_state` and `ze_peer_state_transitions_total` label value `active` → `passive`, help text fixed |
| BGP family surface (new SAFI / capability / attribute) | N-A | No family, capability or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | The feature page that covers BGP peer monitoring, found with `./le feature report` |
| 2 | Config syntax changed? | No | No config change; `docs/guide/configuration.md` and `docs/features/configuration.md` only change where they say "state reads idle-hold" |
| 3 | CLI command added/changed? | Yes | `docs/features/cli-commands.md` (dashboard columns and colours) |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` (example output), `docs/architecture/api/birdwatcher-compat.md` (`state`, `info`) |
| 5 | Plugin added/changed? | No | No plugin registration change |
| 6 | Has a user guide page? | Yes | `docs/guide/bgp-peering.md`, `docs/guide/monitoring.md`, `docs/guide/looking-glass-howto.md` |
| 7 | Wire format changed? | No | Nothing on the wire |
| 8 | Plugin SDK/protocol changed? | No | Plugin events untouched (A-1); `docs/architecture/api/process-protocol.md` named in row 16 as unaffected once A-1 holds |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Display only; state names quote RFC 4271 Section 8.2.2 and RFC 4273 `bgpPeerState` |
| 10 | Test infrastructure changed? | No | Fixtures follow the key rename; no runner change |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md` if it compares peer state display with other implementations |
| 12 | Internal architecture changed? | Yes | `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/behavior/fsm.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | Yes | `docs/guide/monitoring.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Commands keep their names |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Affected: `peer-lifecycle.md`, `fsm.md`, `birdwatcher-compat.md`, `commands.md`, `exabgp-bridge.md`, `docs/architecture/testing/interop.md` (`zePeerState` reads `peer-state` to preserve the admission barrier), `docs/architecture/web-interface.md` (LG state colouring and `info`), `docs/architecture/web-workbench-pages.md` (BGP peer flag wired to FSM state). Preserve the corrected session FSM history contract in `docs/architecture/diagnostics/event-history-rings.md`. Other references checked: `docs/architecture/api/architecture.md`, `docs/architecture/api/process-protocol.md` (events carry up/down only, A-1 confirmed), `docs/architecture/core-design.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/cli/command-verbs.md`. Run `./le spec citation anchors spec plan/release/fixes/spec-bgp-peer-state-fsm-and-reason.md` at implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/architecture/api/commands.md`, `docs/guide/looking-glass-howto.md` example outputs show `"state": "established"`; regenerate from a run |

## Design presentation

### What changes

Every BGP peer command answer (`show bgp`, `show bgp family <afi> <safi>`, `show bgp peer list`, `show bgp peer detail`, `show bgp health`, peer `statistics`, peer `capabilities`) reports the RFC 4271 Section 8.2.2 FSM state under `state` (`idle`, `connect`, `active`, `opensent`, `openconfirm`, `established`), moves Ze's outer lifecycle enum to `peer-state` (with lifecycle `active` renamed `passive`), drops the redundant `fsm-state` key, and adds structured reason fields (`state-reason`, `reason-detail`, `next-retry`) derived once in the reactor under `p.mu` with a fixed precedence (`operator-shutdown`, `prefix-limit`, `bfd-wait`, `notification-received`/`notification-sent`, `connect-refused`/`connect-timeout`/`connect-unreachable`/`connect-failed`, `passive-wait`, `none`).

The global and family summaries migrate their raw rows and both registered
projections. `| summary` keeps the compact session columns and selects the new
state and reason keys. `| peers` keeps the complete peer rows. The family
summary keeps its family metadata, peer selection and negotiation fields.

A single ungated pure-stdlib core leaf (`internal/core/bgp/fsmstate`, parallel to `internal/core/bgp/msgtype`) holds the six RFC 4271 state names (upper case and lower case) and RFC 4273 `bgpPeerState` numbers (1..6). `internal/component/bgp/fsm/state.go` delegates to it, and every consumer outside `ze_bgp` (`monitor bgp` dashboard, web peers page, looking glass, and ExaBGP bridge `status`) imports only that core leaf so no consumer duplicates state spellings or crosses the `ze_bgp` compile-out gate. Prometheus keeps `ze_peer_state` and `ze_peer_state_transitions_total` on lifecycle labels (with `passive`) and adds the push-model gauge `ze_peer_fsm_state{peer}` reporting RFC 4273 values 1..6.

### Before and after

1. **Unreachable outbound peer (`127.0.0.4`, port closed) between dial retries**:
   - Before: global and family summaries and peer detail show `"state": "connecting"` beside `"fsm-state": "IDLE"`. `monitor bgp` shows `connecting`.
   - After: `show bgp | json` and `show bgp peer detail` emit `"state": "idle"`, `"peer-state": "connecting"`, `"state-reason": "connect-refused"`, `"reason-detail": "connection refused"`, `"next-retry": "<RFC3339>"`, and no `"fsm-state"`; `monitor bgp` renders `Idle` in the State column and `connect-refused (retry 12s)` in the Reason column.
2. **Operator-disabled peer vs. prefix-limit held peer**:
   - Before: both show `"state": "idle-hold"` with nothing distinguishing them on peer commands.
   - After: operator disable shows `"state": "idle"`, `"peer-state": "idle-hold"`, `"state-reason": "operator-shutdown"`, `"reason-detail": "<message>"` (no `next-retry`); prefix-limit hold shows `"state": "idle"`, `"peer-state": "idle-hold"`, `"state-reason": "prefix-limit"`, `"reason-detail": "<afi/safi>"` (plus `"next-retry"` when waiting on a reconnect timer).
3. **Passive peer (`connect false`) waiting for inbound TCP**:
   - Before: `"state": "active"` (lifecycle), contradicting RFC 4271 when stopped or held.
   - After: while listening on a passive `Session`, `"state": "active"`, `"peer-state": "passive"`, `"state-reason": "passive-wait"`; while stopped or held down, `"state": "idle"`, `"peer-state": "stopped"` or `"idle-hold"`.
4. **Looking Glass birdwatcher API, Web peers page, ExaBGP bridge, and Prometheus**:
   - Before: LG `transformProtocols` relays lifecycle strings into `state` (which LG `stateClass` and web `peerFlagFromState` do not match for non-established peers) and omits `info`; ExaBGP `status` reads `fsm-state`; Prometheus exports lifecycle metrics only.
   - After: LG emits the FSM state in `state`, the FSM state and reason code in `info`, and the existing `last_error` text. LG and web colour all FSM states. ExaBGP `status` reads `state` and prints the same uppercase FSM names byte for byte. Prometheus adds `ze_peer_fsm_state{peer}` (1..6) alongside the lifecycle metrics using `passive`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `state` as Ze's lifecycle and add a separate FSM column beside it | Operators and scripts expect `state` to mean the RFC 4271 FSM state; owner decided `state` becomes FSM and lifecycle moves to `peer-state` |
| Single free-text `info` string or per-view reason derivation instead of structured fields | Owner chose structured design A (`state-reason`, `reason-detail`, `next-retry`) derived once in the reactor so scripts match stable kebab-case codes and views cannot drift |
| Keep `fsm-state` alongside `state` during a transition window | Violates Ze's no-layering rule; all internal and external consumers move in the same phase |
| Have `cli`, `lg`, `web`, and `exabgp/bridge` import `internal/component/bgp/fsm` directly | Crosses the `ze_bgp` compile-out gate (`ai/doors/system.md`, `./le arch tier check`); lifting the pure six-state vocabulary into ungated `internal/core/bgp/fsmstate` (like `internal/core/bgp/msgtype`) satisfies both declared-once and compile-out |
| Point interop `zePeerState` (`check_special.go`) at the new FSM `state` field | `waitZePeerState` relies on `PeerStateEstablished` being published only after `enterEstablished` publishes encoding contexts and forwarding facts (`docs/architecture/testing/interop.md`), and `check_delayopen.go` checks `idle-hold`; reading `peer-state` preserves the exact admission barrier |
| Write dial errors into `last-error` / LG `last_error` | Birdwatcher Section 5 preserves the summary's fixed local close cause or NOTIFICATION text. The native `reason-detail` field provides the dial details. |

### Documents departed from

1. **`docs/architecture/behavior/peer-lifecycle.md` — section `Peer states (distinct from FSM states)`**
   - Current statement: `` `Peer` has its own state enum that is coarser than `fsm.State` and reflects operator-visible peer status, not protocol detail. `` (with `PeerStateActive` shown as `active` and lifecycle shown as `state`).
   - Why this design departs: Owner approved presenting the RFC 4271 FSM state as the operator-visible `state`, moving `PeerState` to `peer-state`, and renaming `PeerStateActive` (`active`) to `PeerStatePassive` (`passive`) so it no longer collides with RFC 4271 `Active`.
   - What the page says after: `PeerState` is the outer lifecycle reported under `peer-state` (with `PeerStatePassive` / `passive` replacing `PeerStateActive` / `active`), while `state` reports the session's RFC 4271 FSM state and `state-reason`/`reason-detail`/`next-retry` explain why a peer is not established.
2. **`docs/architecture/exabgp-bridge.md` — section `` `status` is answered by the bridge ``**
   - Current statement: `` each state is the peer's `fsm-state`, the RFC 4271 Section 8.2.2 state as ExaBGP prints it (`IDLE`, `ACTIVE`, `CONNECT`, `OPENSENT`, `OPENCONFIRM`, `ESTABLISHED`). ``
   - Why this design departs: `fsm-state` is removed under no-layering once `state` itself carries the FSM state; `StatusPeers` reads `state` and maps it through `internal/core/bgp/fsmstate` so the ExaBGP-facing `status` output stays byte-identical.
   - What the page says after: Each peer's state in `status` is read from `state` in `show bgp peer * detail` and formatted via `internal/core/bgp/fsmstate` into ExaBGP's upper-case RFC 4271 spelling (`IDLE`, `ACTIVE`, `CONNECT`, `OPENSENT`, `OPENCONFIRM`, `ESTABLISHED`).
3. **`docs/architecture/testing/interop.md` — section `GoBGP export-reload successor proof`**
   - Current statement: `` Ze's peer-list producer `handleBgpPeerList` serializes `reactorAPIAdapter.Peers`'s `Peer.State()`, not the raw session FSM state. ``
   - Why this design departs: `handleBgpPeerList` now serializes the FSM state under `state` and `Peer.State()` under `peer-state`; `zePeerState` reads `peer-state` so `waitZePeerState` retains the exact local admission barrier after encoding contexts and forwarding facts are published.
   - What the page says after: `handleBgpPeerList` serializes `Peer.State()` under `peer-state` (beside the session FSM state under `state`), and `zePeerState` reads `peer-state` as the local admission barrier.

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- Create the ungated FSM vocabulary, add the `PeerInfo` reason fields and wire the answer keys and schemas. Move all consumers, summary projections and fixtures together. Rename the lifecycle `active` value to `passive` in this phase, including the existing metrics labels, help, consumers and docs.
   - Tests: `TestPeersInfoCarriesFSMStateAndReason`, `TestPeerAnswersCarryStateKeys`, `TestPeerDetailCarriesTheFSMState`, summary projections, history, bridge runner and byte checks, and `metrics-session-lifecycle`.
   - Verify: no reader of the lifecycle under `state` remains (grep for the five lifecycle literals); `./le arch tier check` confirms no consumer imports gated `internal/component/bgp/fsm`
2. **Phase: Reason recording** -- Record failures at the actual dial error branch. Capture the wait deadlines and administrative and prefix-limit hold details. Derive one reason with the documented precedence.
   - Tests: `TestPeerReasonPrecedence`, `TestAdminShutdownChangeFollowsPresenceOnly`, `TestDialErrorClassification`, `TestBackoffDeadlineStoredAndCleared`, `peer-state-connect-refused`, `peer-admin-shutdown`, `peer-state-prefix-limit-hold`
   - Verify: passive peer (`Connect: false`) reports `state: active`, `peer-state: passive`, `state-reason: passive-wait` while listening and `state: idle` while stopped/held
3. **Phase: Views** -- Show State and Reason columns in the dashboard with the retry time. Web and LG HTML use the FSM for colour and peer flags. Both LG BGP protocol endpoints show state and reason code in `info`, and the full endpoint keeps `last_error`. The MCP app uses the FSM for its state class.
   - Document the exact `info` contents for both BGP protocol endpoints in Section 5 of `docs/architecture/api/birdwatcher-compat.md`.
   - Tests: dashboard state and reason, LG FSM classes, `TestBGPPeersStateColorCoding`, `TestFetchBGPSummaryPeersJSON`, full and short LG adapter tests, and `TestAPIBGPProtocolsCarryFSMStateAndReason`.
4. **Phase: Metrics** -- Register the new push gauge `ze_peer_fsm_state{peer}` and seed it for published peers, including peers present before metrics bind. Update only for the current session, restore Idle on release, and remove the series when peer custody ends. An old peer or session cannot update a successor or resurrect a deleted series.
   - Tests: `TestPeerFSMStateGauge` and `metrics-peer-fsm-state`.
5. **Phase: Docs** -- each phase edits the pages its change makes wrong (Documentation Update Checklist); this phase only checks with `./le doc check all` and regenerates the example outputs. The showcase recording on the website is re-recorded so `monitor bgp` shows `Idle  connect-refused` for 127.0.0.4

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | `state` always equals the session FSM, never the lifecycle; a past `next-retry` is never shown; precedence matches AC-17 |
| Naming | Keys kebab-case: `state`, `peer-state`, `state-reason`, `reason-detail`, `next-retry`; reason codes kebab-case |
| Data flow | Reason derived once in the reactor; views only render |
| Rule: no-layering | `fsm-state` removed, not kept beside `state`; no consumer reads both |
| Rule: declared once | FSM spellings (upper case, lower case, RFC 4273 numbers 1..6, ExaBGP spelling) all derive from `internal/core/bgp/fsmstate` (which `fsm/state.go` delegates to) without crossing the `ze_bgp` compile-out gate |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| FSM `state` on every peer answer | `TestPeerAnswersCarryStateKeys` |
| Reason recorded and derived | `TestPeerReasonPrecedence`, `peer-state-connect-refused.ci` |
| Peer response schema and keys | Both overview RPCs and all registered projections use the migrated peer keys. Search writers, readers, schema and fixtures for the old `fsm-state` field and update the peer response contract together. |
| FSM gauge | `TestPeerFSMStateGauge` proves publication, transition, release, isolation and removal. `metrics-peer-fsm-state.ci` scrapes an established peer. |
| Showcase shows the reason | re-recorded cast shows `connect-refused` for 127.0.0.4 |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | No new input |
| Information leakage | The native `reason-detail` field carries OS dial error text or the operator's shutdown message. Public LG `info` contains only the FSM state and reason code. LG `last_error` passes through the existing fixed local cause or NOTIFICATION text. |
| Resource exhaustion | Stored error text is bounded (truncate to a fixed length) |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-03 |
| Checked at | `5fa19234f0` |
| Verdict | REWORK |
| Summary answers | `cf5795bee0` added `fsm-state` to global and family summaries. Include those projections in the key migration. |
| Peer history | `Peer.runOnce`, `Peer.leaveSession`, `Peer.sessionDown` and `handlePeerHistory` already record and return the session FSM transitions. Preserve the uppercase states. |
| Last error | `lastErrorString` returns an at-least-as-recent local close cause or the last NOTIFICATION. The Looking Glass passes that value through. Preserve both branches. |
| Design gate | The specification has stale architecture citations and no current native judgment or terminal approval. |

The BGP peer-state and reason fields are still required by the approved
[bridge neighbor inspection spec](spec-exabgp-bridge-show-neighbor.md).
Refresh the acceptance criteria and design evidence against the current
producers, then obtain a current judgment and owner approval.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| `state` is the FSM state, lifecycle moves to `peer-state` (owner) | Keep `state` as lifecycle and add a column | Operators and scripts read `state` as the RFC state, which is what other BGP implementations show under that name |
| Structured reason: `state-reason` code plus `reason-detail` and `next-retry` (owner chose A) | B: one free-text `info` string combining state and last error; C: each view derives its own | Scripts match stable codes; one derivation; showing the FSM state beside a separate peer condition (admin down, prefix limit, passive) is the common practice |
| Lifecycle `active` renamed `passive` (owner) | Keep `active` | Clashes with RFC Active; "passive" is the usual name for a peer that waits for the remote to connect |
| New gauge `ze_peer_fsm_state` with RFC 4273 values (owner) | Keep metrics lifecycle only; switch the existing gauge | Lifecycle dashboards keep working; FSM visible to Prometheus with standard MIB numbering |
| Connect error gets its own field, `last-error` unchanged | Reuse `last-error` | The current reason carries the dial details while `last-error` keeps the fixed local cause or NOTIFICATION text under the LG contract. |
| Reason derived in the reactor, next to both states | Derive in `cmd/peer` | The reactor holds the Peer fields under `p.mu`; the answer must be a self-contained value |

## Known Limitations
- [ExaBGP bridge neighbor inspection](spec-exabgp-bridge-show-neighbor.md) owns the translation of `show neighbor` and `peer show`. It depends on this spec for the FSM state and reason (E-6). The API 6 reply uses `DISABLED` for the combination of `state` `idle` and `state-reason` `operator-shutdown`. Other API 6 states and all legacy states use the ExaBGP FSM name.
- No FSM metric beyond the gauge (no FSM transition counter); the transition history stays in `show bgp peer history`
- The reason reports only the current cause; earlier causes stay in history and logs

## RFC Documentation

`Scope: cli`. RFC 4271 Section 8.2.2 supplies the state vocabulary. The Prometheus
`ze_peer_fsm_state` gauge borrows the BGP4-MIB `bgpPeerState` numbering from
RFC 4273 Section 4. Cite both sections in the shared vocabulary source. This
scope leaves BGP wire behavior and SNMP support as they are.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The scoped tests covering what changed pass, run in the main checkout by the main thread (`./le test unit pkg path <pkg>/`, `./le test functional plugin`, `./le test functional ui`, `./le test functional exabgp`, `./le arch tier check`, `./le doc check all`); no agent runs any `./le verify` command
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- Created ungated pure-stdlib FSM vocabulary `internal/core/bgp/fsmstate/fsmstate.go` (upper/lower RFC 4271 names, display names, RFC 4273 1..6 numbers) and delegated `internal/component/bgp/fsm/state.go` to it (`2ad584a09e`).
- Migrated all native BGP peer commands (`show bgp`, `show bgp family`, `show bgp peer list`, `show bgp peer detail`, `show bgp health`, `capabilities`, `statistics`, and `| summary`/`| peers` projections) and YANG schemas (`ze-types.yang`, `ze-bgp-api.yang`, `ze-peer-cmd.yang`) so `state` carries the lowercase RFC 4271 FSM state, `peer-state` carries the outer lifecycle (renaming `active` to `passive`), `fsm-state` is removed, and `state-reason`/`reason-detail`/`next-retry` are emitted (`2ad584a09e`).
- Implemented reactor reason recording and fixed-precedence derivation in `Peer.stateReasonLocked` (`peer_reason.go`), dial error classification and UTF-8-safe 256-byte truncation, backoff and prefix-limit retry deadline tracking (`peer_run.go`), admin hold message capture (`peer.go`, `peer_admin.go`), atomic NOTIFICATION snapshots (`peer_stats.go`), and BFD-wait detection (`0e8eafe366`).
- Updated `monitor bgp` dashboard (`model_dashboard*.go`), Looking Glass HTML and birdwatcher APIs (`handler_api.go`, `render.go`), Web peers/summary pages (`page_bgp_peers.go`, `page_bgp_summary.go`), MCP BGP peer widget (`app.js`, `style.css`), ExaBGP `status` adapter (`bridge_status.go`), and interop helpers (`internal/le/interoplab/bgp/`) (`2ad584a09e`, `098c3812a1`).
- Added push-model Prometheus gauge `ze_peer_fsm_state{peer}` with RFC 4273 numbering and atomic pre-scrape seeding (`SeedGaugeSeries` in `internal/core/metrics/prometheus.go`), peer/session custody across startup, dynamic peers, collisions, removal, abort, and reactor cleanup (`efa8a9c72e`, `1b59d895f2`, closure fixes).
- Re-recorded both `showcase` and `cli-dashboard` terminal demos on Ze's kernel, refreshed the homepage preview and README SVG, and isolated the ExaBGP test runner working directory (`b2b76ba599`, `a468187e8d`, `ef22088cc3`, `83c94e6be8`, `e5b972b50e`).

### Bugs Found/Fixed
- **Stale dial failure after TCP connect or re-enable:** Cleared `p.dialFailure` on `session.onTCPConnected` (`Peer.clearDialFailure` in `peer_reason.go`, wired in `peer_session_factory.go`), suppressed `dialFailure` while transport is connected in `Peer.stateReasonLocked`, and cleared `p.dialFailure` in `Peer.Enable` (`peer_admin.go`). Covered by `TestDialFailureClearedOnTCPConnect`, `TestAdminEnableClearsStaleDialFailure`, and updated `TestBackoffDeadlineStoredAndCleared` (approved by independent test judge).
- **BFD-wait missing DelayOpen states:** Extended `Peer.stateReasonLocked` (`peer_reason.go`) to emit `bfd-wait` in `fsm.StateConnect` and `fsm.StateActive` when a DelayOpen BFD sub-state is active. Covered by `TestPeerReasonBFDWaitInDelayOpenStates`.
- **Prefix-limit reconnect timer ignoring admin disable:** Updated `Peer.run` (`peer_run.go`) `PrefixReconnectTimer` wait to listen on `p.adminWake`, exiting immediately into `holdAdminDown` on `Disable` while keeping the wait intact on a no-op `Enable`. Covered by `TestPrefixLimitReconnectTimerHonorsAdminDisable`.
- **FSM gauge leak on reactor teardown or aborted start:** Deleted bound `ze_peer_fsm_state` series in `Reactor.abortStartup` and `Reactor.cleanup` (`reactor.go`). Covered by `TestPeerFSMStateGaugeDeletedOnStopAndAbortStartup` and `TestMetricNames_MatchRegistration`.
- **Test pointer race in `TestPeerFSMStateGauge`:** Allocated a fresh `PeerSettings` copy on peer re-addition in `reactor_metrics_test.go` so `addPeerLocked` does not race with `neighborWatchWorker` reading the removed peer's settings.
- **ExaBGP harness temp-dir leak & relative `TMPDIR` proof:** Added `tempDir` cleanup on error and exit in `cmd_exabgp.go` (`exaBGPClientConfig`, `startExaBGPClient`, `runOneExaBGPTest`, `runExaBGPClientForeground`), covered by `TestExaBGPClientConfigRelativeTMPDIRCleanup`.
- **Looking Glass FSM table test:** Added `TestStateClassCoversEveryFSMState` in `internal/component/lg/render_test.go` deriving every state from `fsmstate` plus lifecycle values.

### Documentation Updates
- Updated all 3 departed design pages: `docs/architecture/behavior/peer-lifecycle.md` (`<!-- source: internal/component/bgp/reactor/peer_reason.go -->`), `docs/architecture/exabgp-bridge.md`, and `docs/architecture/testing/interop.md`.
- Updated `docs/architecture/behavior/fsm.md`, `docs/architecture/api/birdwatcher-compat.md`, `docs/architecture/api/commands.md`, `docs/architecture/decisions/001-pull-model-metrics.md`, `docs/architecture/web-interface.md`, `docs/architecture/web-workbench-pages.md`, `docs/architecture/testing/ci-format.md`, `docs/guide/bgp-peering.md`, `docs/guide/monitoring.md`, `docs/guide/looking-glass-howto.md`, `docs/guide/looking-glass.md`, `docs/guide/configuration.md`, `docs/guide/config-editor.md`, `docs/features/cli-commands.md`, `docs/features/configuration.md`, `docs/plugin-development/metrics.md`, `docs/contributing/gh-pages.md`, `website/AI.md`, and `features/bgp-protocol.md`.
- Verified `docs/comparison.md` needed no change (`git grep` confirmed no peer-state key comparison).
- Added operator news fragment `website/changes/fragments/bgp-peer-state-fsm-and-reason.md`.

### Deviations from Plan
- The full `./le test functional exabgp` 5.0.15 API replay reported 17 failures caused by unrelated `OriginIntake`/`selectedDispatch`/`sourceGenerationCleanup` route-dissemination and `api-v6-vocabulary` bus-policy paths (zero peer-state commits touched those files; ExaBGP status, events, lifecycle, notification, 4.2, and 6.0 pin tests passed). Per owner approval, those 17 unrelated defects are tracked in `plan/release/fixes/spec-exabgp-origin-intake-compatibility.md` with an owned journal row in `plan/journal/refactor-removes-feature.md` so peer-state closes and unblocks `spec-exabgp-bridge-show-neighbor.md`.
- Two TDD unit test responsibilities live in sibling tests beside the original tests (`TestAdminShutdownReasonCarriesActiveHoldMessage` beside `TestAdminShutdownChangeFollowsPresenceOnly`, and `TestBGPPeersNativeFSMFlags` beside `TestBGPPeersStateColorCoding`), preserving all original assertions.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Dial failure was cleared only on `StateEstablished`, leaving `connect-refused` visible in `OpenSent`/`OpenConfirm` and after `Disable`/`Enable` | TCP connection (`onTCPConnected`) and `Enable` supersede an earlier outbound dial refusal | Independent Round 1 review (`ze-read`) | Fixed in `peer_reason.go`, `peer_session_factory.go`, `peer_admin.go`; updated `TestBackoffDeadlineStoredAndCleared` after independent `ze-test-judge` approval |
| approach | `PrefixReconnectTimer` wait ignored `p.adminWake`, and `Reactor.abortStartup`/`cleanup` omitted `deletePeerFSMStateGauge` | Administrative shutdown must interrupt long prefix-limit cooldowns, and reactor teardown on a shared registry must delete gauge series | Independent Round 1 review (`ze-read`) | Fixed in `peer_run.go` and `reactor.go` with regression tests |
| approach | `TestPeerFSMStateGauge` reused the same `*PeerSettings` pointer across peer removal and re-addition | `neighborWatchWorker` reads `oldPeer.settings.Address` concurrently with `addPeerLocked` normalizing `settings.Address` | 20x `-race` run on main thread | Allocated a fresh `PeerSettings` copy on re-add; 20x `-race` green |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Native BGP peer answers show RFC 4271 FSM state under `state` and lifecycle under `peer-state` | Done | `internal/core/bgp/fsmstate/fsmstate.go`, `internal/component/bgp/plugins/cmd/peer/fields.go`, `peer.go`, `summary.go`, `health.go` | `fsm-state` removed across all answers and schemas |
| Structured reasons (`state-reason`, `reason-detail`, `next-retry`) with fixed precedence | Done | `internal/component/bgp/reactor/peer_reason.go`, `peer_run.go`, `peer_admin.go`, `session_connection.go`, `peer_stats.go` | Covers shutdown, prefix-limit, BFD wait (incl. DelayOpen), NOTIFICATION, dial errors, passive-wait |
| `monitor bgp` State and Reason columns with retry countdown | Done | `internal/component/cli/model_dashboard*.go` | Renders FSM state, reason, and `retry Ns`; sorts/colours by FSM |
| Web and Looking Glass HTML colour/flag from FSM state; LG API `state` and `info` | Done | `internal/component/web/page_bgp_peers.go`, `internal/component/lg/render.go`, `handler_api.go` | Public `info` contains state + reason code only; `last_error` unchanged |
| ExaBGP `status` byte-identical; events untouched; no lifecycle names leaked | Done | `internal/exabgp/bridge/bridge_status.go` | Reads `state` via `fsmstate.FromText` -> `.String()` |
| Prometheus `ze_peer_fsm_state` gauge (1..6) and lifecycle `passive` label | Done | `internal/component/bgp/reactor/reactor_metrics.go`, `reactor.go`, `reactor_peer_list.go`, `internal/core/metrics/prometheus.go` | Seeded atomically before first scrape; deleted on peer removal, abort, and cleanup |
| Demos re-recorded showing `Idle  connect-refused` | Done | `demos/terminal/showcase/base.tape`, `demos/terminal/cli-dashboard/demo.tape`, `internal/le/site/homebody.go`, `docs/demos/cli-dashboard.svg` | Validated on Ze's kernel |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestPeerAnswersCarryStateKeys`, `TestBgpSummaryPipeKeepsSessionRows`, `TestPeerDetailCarriesTheFSMState` | All 7 peer command paths emit lowercase FSM `state` |
| AC-2 | Done | `TestPeerAnswersCarryStateKeys`, `TestPeersInfoCarriesFSMStateAndReason`, `TestDeclaredColumnsExistInPayload` | `peer-state` (`passive` replacing `active`), `state-reason`, `reason-detail`, `next-retry`; `fsm-state` removed |
| AC-3 | Done | `TestBackoffDeadlineStoredAndCleared`, `test/plugin/peer-state-connect-refused.ci` | Idle + `connect-refused` + OS text + future RFC 3339 `next-retry` |
| AC-4 | Done | `TestDialErrorClassification`, `TestDialFailureClearedOnTCPConnect` | Refused, timeout, unreachable, unclassified `connect-failed`, post-dial failure isolation |
| AC-5 | Done | `TestAdminShutdownReasonCarriesActiveHoldMessage`, `TestAdminEnableClearsStaleDialFailure`, `test/plugin/peer-admin-shutdown.ci` | Startup, config reload, runtime disable/enable, exact message, zero `next-retry` |
| AC-6 | Done | `TestPeerReasonPrecedence`, `test/plugin/peer-state-prefix-limit-hold.ci` | `idle`, `idle-hold`, `prefix-limit` with family |
| AC-7 | Done | `TestPrefixLimitRetryDeadline`, `TestPrefixLimitReconnectTimerHonorsAdminDisable` | `prefix-limit` with family + timer deadline; `Disable` interrupts wait into `idle-hold` |
| AC-8 | Done | `TestPeerReasonPrecedence` | Sent, received, and `(not sent)` NOTIFICATION formatted directly, independent of local close |
| AC-9 | Done | `TestPeerReasonPrecedence`, `TestPeerReasonBFDWaitInDelayOpenStates` | `bfd-wait` in OpenSent/OpenConfirm and Connect/Active DelayOpen sub-states |
| AC-10 | Done | `TestPeerReasonPrecedence` | Passive listening peer reports `state: active`, `peer-state: passive`, `state-reason: passive-wait` |
| AC-11 | Done | `TestBackoffDeadlineStoredAndCleared`, `TestDialFailureClearedOnTCPConnect` | Established reports `none`, zero `next-retry`, clears `dialFailure` |
| AC-12 | Done | `TestDashboardRendersFSMStateAndReason`, `TestDashboardSortStateByProgress` | State + Reason columns with `retry Ns`, FSM sort and colour |
| AC-13 | Done | `TestStateClassCoversEveryFSMState`, `TestBGPPeersNativeFSMFlags`, `TestFetchBGPSummaryPeersJSON` | All 6 FSM states coloured/flagged cleanly; lifecycle strings map to unknown |
| AC-14 | Done | `TestTransformProtocolsCarriesFSMStateAndReason`, `TestTransformProtocolsShortCarriesFSMStateAndReason`, `TestAPIBGPProtocolsCarryFSMStateAndReason` | Both LG endpoints emit FSM `state` and safe `info`; full endpoint preserves `last_error` |
| AC-15 | Done | `TestFleetAnswersStatusFromZesPeerList`, `TestStatusPeersReadsFSMState`, `TestStatusReplyUnchangedAcrossStateRename` | Byte-identical text and JSON ExaBGP `status`; missing/unknown state refused |
| AC-15b | Done | `bridge_event_*_test.go`, ExaBGP 5.0.15 `api-peer-lifecycle`/`api-notification`, 6.0 pin (7/7), 4.2 fixtures | `fsm` and `state` events unchanged |
| AC-15c | Done | `TestBridgeOutputCarriesNoLifecycleName` | No Ze lifecycle strings in ExaBGP outputs |
| AC-16 | Done | `TestPeerFSMStateGauge`, `TestPeerFSMStateGaugeDeletedOnStopAndAbortStartup`, `TestPrometheusGaugeSeedIsCollectedAfterInitialization`, `test/plugin/metrics-peer-fsm-state.ci`, `test/plugin/metrics-session-lifecycle.ci` | RFC 4273 values 1..6, custody, cleanup, and `passive` lifecycle labels |
| AC-17 | Done | `TestPeerReasonPrecedence` | Fixed precedence order verified including equal-time NOTIFICATION vs dial failure |
| AC-18 | Done | `TestSessionDownFollowsBufferedDeliveries`, `TestDispatchShowBGPPeerHistory` | Uppercase transition history preserved verbatim |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestPeerReasonPrecedence`, `TestDialErrorClassification`, `TestDialFailureClearedOnTCPConnect`, `TestPeerReasonBFDWaitInDelayOpenStates` | Done | `internal/component/bgp/reactor/peer_reason_test.go` | 20x `-race` pass |
| `TestAdminShutdownChangeFollowsPresenceOnly`, `TestAdminShutdownReasonCarriesActiveHoldMessage`, `TestAdminEnableClearsStaleDialFailure` | Done | `internal/component/bgp/reactor/peer_admin_test.go` | 20x `-race` pass |
| `TestBackoffDeadlineStoredAndCleared`, `TestPrefixLimitRetryDeadline`, `TestPrefixLimitReconnectTimerHonorsAdminDisable`, `TestSessionDownFollowsBufferedDeliveries` | Done | `internal/component/bgp/reactor/peer_run_test.go` | 20x `-race` pass |
| `TestPeersInfoCarriesFSMStateAndReason` | Done | `internal/component/bgp/reactor/reactor_api_test.go` | Pass (`2ad584a09e`) |
| `TestPeerFSMStateGauge`, `TestPeerFSMStateGaugeDeletedOnStopAndAbortStartup`, `TestMetricNames_MatchRegistration` | Done | `internal/component/bgp/reactor/reactor_metrics_test.go` | 20x `-race` pass |
| `TestPeerAnswersCarryStateKeys`, `TestPeerDetailCarriesTheFSMState`, `TestBgpSummaryPipeKeepsSessionRows`, `TestDispatchShowBGPPeerHistory`, `TestLastErrorNamesCloseWithoutNotification` | Done | `internal/component/bgp/plugins/cmd/peer/` | Pass (`2ad584a09e`) |
| `TestDashboardRendersFSMStateAndReason`, `TestStateClassCoversEveryFSMState`, `TestBGPPeersNativeFSMFlags`, `TestAPIBGPProtocolsCarryFSMStateAndReason` | Done | `internal/component/{cli,lg,web}/` | Pass |
| `TestFleetAnswersStatusFromZesPeerList`, `TestStatusPeersReadsFSMState`, `TestStatusReplyUnchangedAcrossStateRename`, `TestBridgeOutputCarriesNoLifecycleName` | Done | `internal/exabgp/bridge/`, `internal/plugins/exabgp/bridgerun/` | Pass |
| `peer-state-connect-refused`, `peer-admin-shutdown`, `peer-state-prefix-limit-hold`, `metrics-peer-fsm-state`, `metrics-session-lifecycle` | Done | `test/plugin/*.ci` | 5/5 PASS (2.8s) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/bgp/fsmstate/{fsmstate,fsmstate_test}.go` | Done | Single ungated FSM vocabulary |
| `internal/component/bgp/reactor/{peer,peer_admin,peer_reason,peer_run,peer_session_factory,peer_stats,peer_bfd,reactor,reactor_api,reactor_metrics,reactor_peer_list,incoming_candidate,session,session_connection}.go` | Done | Peer state, reason derivation, gauge custody & teardown |
| `internal/component/plugin/types_bgp.go`, `internal/component/bgp/fsm/state.go`, `internal/core/metrics/prometheus.go` | Done | Shared value types, FSM delegation, atomic gauge seeding |
| `internal/component/bgp/plugins/cmd/peer/{fields,peer,summary,health}.go` + YANG schemas | Done | Native answers, projections, schema cutover |
| `internal/component/{cli,lg,web,mcp}`, `internal/exabgp/bridge/bridge_status.go`, `internal/le/interoplab/bgp/` | Done | All views, bridge, and interop admission barrier migrated |
| `test/plugin/{peer-state-connect-refused,peer-admin-shutdown,peer-state-prefix-limit-hold,metrics-peer-fsm-state,metrics-session-lifecycle}.ci` | Done | All 5 functional tests passing |
| `demos/terminal/`, `internal/le/site/homebody.go`, `internal/le/site/terminaldemo/`, `docs/demos/cli-dashboard.svg` | Done | Showcase and dashboard re-recorded on Ze's kernel |

### Audit Summary
- **Total items:** 18 ACs, 8 wiring paths, 5 functional `.ci` tests, 20+ unit test suites, 3 departed architecture docs
- **Done:** All peer-state ACs, wiring paths, unit/functional tests, demos, and documentation
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 split unit test names (preserving original tests) and 1 unrelated ExaBGP 5.0.15 `OriginIntake` blocker moved to `plan/release/fixes/spec-exabgp-origin-intake-compatibility.md` with owner approval

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Native BGP peer answers and `monitor bgp` show RFC 4271 FSM state and structured reasons (refused dial + retry, shutdown, prefix-limit, BFD wait) | Functional `.ci` + unit tests + Ze-kernel demo | `test/plugin/peer-state-connect-refused.ci`, `peer-admin-shutdown.ci`, `peer-state-prefix-limit-hold.ci` (5/5 PASS in 2.8s); 20x `-race` reactor unit suite PASS; `showcase.cast` paints `127.0.0.4 65001 Idle connect-refused` |
| Web and Looking Glass HTML use FSM state for colour and status flags | Unit tests | `TestStateClassCoversEveryFSMState` (`internal/component/lg`), `TestBGPPeersNativeFSMFlags`, `TestFetchBGPSummaryPeersJSON` (`internal/component/web`) |
| Public Looking Glass BGP API shows FSM state and safe reason code without leaking OS errors or shutdown messages | Unit + HTTP handler tests | `TestTransformProtocolsCarriesFSMStateAndReason`, `TestTransformProtocolsShortCarriesFSMStateAndReason`, `TestAPIBGPProtocolsCarryFSMStateAndReason` |
| ExaBGP `status` and events stay byte-identical with no lifecycle leakage | Bridge + runner + ExaBGP tests | `TestFleetAnswersStatusFromZesPeerList`, `TestStatusReplyUnchangedAcrossStateRename`, `TestBridgeOutputCarriesNoLifecycleName`, ExaBGP 5.0.15 `api-peer-lifecycle`/`api-notification`, 6.0 pin (7/7), 4.2 OPEN/NOTIFICATION |
| Prometheus exports `ze_peer_fsm_state` (RFC 4273 1..6) with atomic custody and teardown cleanup | Functional `.ci` + 20x `-race` unit tests | `test/plugin/metrics-peer-fsm-state.ci` + `metrics-session-lifecycle.ci` PASS; `TestPeerFSMStateGauge`, `TestPeerFSMStateGaugeDeletedOnStopAndAbortStartup`, `TestPrometheusGaugeSeedIsCollectedAfterInitialization` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Full green `./le test functional exabgp` 5.0.15 API stage (17 unrelated `OriginIntake`/`selectedDispatch`/`sourceGenerationCleanup`/`api-v6-vocabulary` wire & cleanup failures) | Separate pre-existing route-dissemination/cleanup defect outside peer-state's `Scope: cli`; owner approved tracking separately to unblock closure and `spec-exabgp-bridge-show-neighbor.md` | `plan/release/fixes/spec-exabgp-origin-intake-compatibility.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/bgp-peer-state-fsm-and-reason-012a227d-ca93-4514-a79b-76a905040081.md` |
| `./le spec review check` | clean (`review_gate: OK`, 150 reviewable files pinned) |
| Rounds | 2 |
| Reviewer lenses used | Round 1: 4 parallel `ze-read` agents (`ze-review-spec`, core BGP/metrics concurrency, views/bridge/demos/harness, closure-blocker root-cause); Round 2: fresh independent `ze-read` over all fixes + full spec population (`CLEAN`, 0 BLOCKER, 0 ISSUE, 1 test-only NOTE) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE | Stale `dialFailure` persisted in `OpenSent`/`OpenConfirm` after TCP connect and across `Disable`/`Enable` | `peer_reason.go`, `peer_session_factory.go`, `peer_admin.go` | `Peer.clearDialFailure` in `onTCPConnected`, transport check in `stateReasonLocked`, cleared in `Enable` + `TestDialFailureClearedOnTCPConnect`, `TestAdminEnableClearsStaleDialFailure`, judge-approved `TestBackoffDeadlineStoredAndCleared` |
| 2 | ISSUE | `bfd-wait` missed DelayOpen BFD sub-states in `Connect`/`Active` | `peer_reason.go` (`stateReasonLocked`) | Included `fsm.StateConnect`, `fsm.StateActive` in `bfdSubState != ""` switch + `TestPeerReasonBFDWaitInDelayOpenStates` |
| 3 | ISSUE | `PrefixReconnectTimer` wait ignored `p.adminWake` | `peer_run.go` (`Peer.run`) | Looped `for !p.adminDown.Load()` over `p.ctx.Done()`, `waitDone`, `p.adminWake` + `TestPrefixLimitReconnectTimerHonorsAdminDisable` |
| 4 | ISSUE | `Reactor.abortStartup` and `Reactor.cleanup` did not delete `ze_peer_fsm_state` series | `reactor.go` (`abortStartup`, `cleanup`) | Deleted bound gauge series under `r.mu` + `TestPeerFSMStateGaugeDeletedOnStopAndAbortStartup` |
| 5 | ISSUE | `TestMetricNames_MatchRegistration` omitted `ze_peer_fsm_state`; `TestStateClassCoversEveryFSMState` missing in LG | `reactor_metrics_test.go`, `render_test.go` | Added `ze_peer_fsm_state` to `expectedGaugeVecs` and added `TestStateClassCoversEveryFSMState` |
| 6 | ISSUE | ExaBGP test harness leaked `ze-exabgp-native-*` temp dirs and lacked relative `TMPDIR` test | `cmd_exabgp.go`, `cmd_exabgp_test.go` | Added `exabgpClientConfigs.tempDir` cleanup on error/exit + `TestExaBGPClientConfigRelativeTMPDIRCleanup` |
| 7 | ISSUE | `ze_peer_fsm_state` missing from `docs/plugin-development/metrics.md`, `peer_reason.go` from `peer-lifecycle.md`, new `.ci` tests from `features/bgp-protocol.md` | `docs/plugin-development/metrics.md`, `docs/architecture/behavior/peer-lifecycle.md`, `features/bgp-protocol.md` | Updated all three pages with source anchors and real-path tests |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/bgp/fsmstate/fsmstate.go` & `fsmstate_test.go` | Yes | Committed in `2ad584a09e`, pinned in review artifact |
| `internal/component/bgp/reactor/peer_reason.go` & `peer_reason_test.go` | Yes | Committed in `0e8eafe366`, updated and verified 20x `-race` |
| `test/plugin/peer-state-connect-refused.ci`, `peer-admin-shutdown.ci`, `peer-state-prefix-limit-hold.ci`, `metrics-peer-fsm-state.ci`, `metrics-session-lifecycle.ci` | Yes | Executed and passed 5/5 (2.8s) |
| `plan/release/fixes/spec-exabgp-origin-intake-compatibility.md` & `plan/journal/refactor-removes-feature.md` | Yes | Created/updated and validated by `./le spec journal check` (`14 row(s)` valid) |
| `website/changes/fragments/bgp-peer-state-fsm-and-reason.md` | Yes | Created with canonical `BGP` topic and all six fixed headings |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-2, AC-12..AC-15c, AC-18 | Native FSM `state`, `peer-state`, no `fsm-state`, views, LG, bridge, history | `git grep -n 'fsm-state\b'` and `PeerStateActive`: zero production hits; `./le test unit pkg path ./internal/component/lg/ run "^TestStateClass"` PASS; `./le test unit pkg path ./internal/test/cli/ run "TestExaBGP\|TestStartExaBGPDaemon"` PASS; `./le test weakened check` clean |
| AC-3..AC-11, AC-16..AC-17 | Reason recording, precedence, dial-clear on TCP/Enable, DelayOpen BFD, prefix-limit timer admin wake, FSM gauge custody & teardown | 20x `-race` run (`job-unit-pkg-f9f77020.log`, exit 0, 53.1s) + 5/5 `.ci` functional tests PASS (2.8s) + zero lint findings across all 12 modified Go files |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show bgp peer list` / `show bgp` refused dial + future `next-retry` | `test/plugin/peer-state-connect-refused.ci` | Yes (PASS 2.6s) |
| `show bgp peer detail` operator shutdown at startup and runtime + RFC 9003 wire | `test/plugin/peer-admin-shutdown.ci` | Yes (PASS 2.8s) |
| `show bgp` prefix-limit hold (`reconnect never`) with family | `test/plugin/peer-state-prefix-limit-hold.ci` | Yes (PASS 2.8s) |
| Prometheus `/metrics` scrape `ze_peer_fsm_state` Idle (1) -> Established (6) & lifecycle `passive` | `test/plugin/metrics-peer-fsm-state.ci`, `test/plugin/metrics-session-lifecycle.ci` | Yes (PASS 2.8s) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Zero hits for `PeerState` / lifecycle names in `format/`, `server/`, `pkg/plugin/`; `TestBridgeOutputCarriesNoLifecycleName` PASS |
| A-2 | confirmed | `TestTransformProtocolsCarriesFSMStateAndReason`, `TestTransformProtocolsShortCarriesFSMStateAndReason`, `TestAPIBGPProtocolsCarryFSMStateAndReason` PASS and live LG HTTP captures match `docs/architecture/api/birdwatcher-compat.md` |
| A-3 | confirmed | Zero hits across `internal/component/{gnmi,telemetry,doctor}` |
| A-4 | confirmed | `TestDialErrorClassification` PASS on darwin; POSIX errno and `net.Error.Timeout()` classified |
| A-5 | confirmed | Passive peer verified in `TestPeerReasonPrecedence` (`state: active`, `peer-state: passive`, `state-reason: passive-wait` while listening; `idle` when held) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Departed architecture pages (`peer-lifecycle.md`, `exabgp-bridge.md`, `testing/interop.md`) | Read and verified updated against `peer_reason.go`, `bridge_status.go`, `check_special.go` | Yes |
| Metrics inventory (`docs/guide/monitoring.md`, `docs/plugin-development/metrics.md`, `docs/architecture/behavior/fsm.md`, `001-pull-model-metrics.md`) | Verified `ze_peer_fsm_state` and `passive` label entries match `reactor_metrics.go` | Yes |
| Feature maturity record (`features/bgp-protocol.md`) | Added 3 new real-path `.ci` tests; `./le rfc check` exit 0 | Yes |
| Citers cleared (`internal/le/doc/check/retired_selector.go`, `spec-exabgp-bridge-show-neighbor.md`, `plan/records/release-user-defects-by-impact.md`) | Verified `git grep 'spec-bgp-peer-state-fsm-and-reason'` leaves no dangling path citation | Yes |
