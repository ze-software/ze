# Chaos Web Dashboard — Design

Live web dashboard for the chaos orchestrator (`./le chaos run --web <addr>`) providing real-time visualization and interactive control of chaos test runs. Uses HTMX + SSE for dynamic updates with all assets embedded in the binary via `go:embed`.

## Architecture Overview

The web dashboard is a `report.Consumer` -- the same interface used by the terminal dashboard, JSON log, and Prometheus metrics. It plugs into the existing event fan-out mechanism with zero changes to the Reporter multiplexer.
<!-- source: internal/chaos/report/reporter.go -- Consumer interface, Reporter fan-out -->
<!-- source: internal/chaos/web/dashboard.go -- Config, Dashboard -->

```
                                  ┌─────────────────────┐
                                  │   Browser (HTMX)    │
                                  │                     │
                                  │  GET /    (layout)  │
                                  │  GET /sse (stream)  │
                                  │  GET /peer/{id}     │
                                  │  POST /control/...  │
                                  └─────────┬───────────┘
                                            │ HTTP
                                            ▼
  ┌───────────┐    ProcessEvent()    ┌──────────────┐    control channel    ┌──────────────┐
  │ Reporter  │───────────────────> │ WebDashboard │ ──────────────────> │ Orchestrator │
  │ (fan-out) │                     │  (Consumer)  │                     │ (event loop) │
  └───────────┘                     │              │                     │              │
       │                            │  state.go    │                     │  scheduler   │
       │ also fans to:              │  sse.go      │                     │  peers       │
       ├─ Dashboard (terminal)      │  handlers.go │                     │  model       │
       ├─ JSONLog (NDJSON)          │  templates/  │                     │  tracker     │
       └─ Metrics (Prometheus)      └──────────────┘                     └──────────────┘
```

**Data flows:**
- Events flow left-to-right: peers -> channel -> Reporter -> WebDashboard.ProcessEvent()
- SSE flows upward: WebDashboard state -> SSE broker -> browser
- Control flows right: browser -> POST handler -> control channel -> orchestrator -> scheduler

**Key constraint:** ProcessEvent() runs synchronously on the main event loop. It must be fast -- update internal state and push to a broadcast channel, never block on HTTP or template rendering.
<!-- source: internal/chaos/report/reporter.go -- Reporter.Process, Consumer.ProcessEvent -->

Event kinds are assigned by the simulator or a checked log-name lookup, not
decoded from peer bytes. An unnamed kind reaching an internal dispatcher or
label renderer is a programming error and triggers a `BUG` assertion rather
than an unknown label or a silent no-op. Unknown replay and shrink event names
are still skipped at the file boundary.
<!-- source: internal/chaos/peer/event_string.go -- EventType.String -->
<!-- source: internal/chaos/replay/replay.go -- Run -->
<!-- source: internal/chaos/shrink/parse.go -- ParseLog -->

Dashboard peer statuses and route action kinds follow the same internal
contract: an invalid value cannot fall back to an idle status or an unknown
action label. Application names are checked by `ParseTarget` before config
generation or daemon selection; an unknown CLI name still returns an error.
<!-- source: internal/chaos/web/state.go -- PeerStatus.String, PeerStatus.CSSClass -->
<!-- source: internal/chaos/route/action.go -- ActionType.String -->
<!-- source: internal/chaos/scenario/target.go -- ParseTarget, Target.DefaultBinary -->

## Run Clock and Ordering

`Config.Clock` supplies the dashboard's time domain; nil selects the core
`clock.RealClock`. Construction samples it once for both the run start and
initial peer promotion. Completion of initial EOR synchronization, manual peer
promotion and pinning, throughput sampling, and active-set decay use that same
clock. Logged control actions also receive a timestamp from the run clock.
Peer events retain their supplied timestamps for histories, activity, route
latency, and toasts; rendering does not rewrite event time.
<!-- source: internal/chaos/web/dashboard.go -- Config.Clock, New, ProcessEvent, broadcastDirty -->
<!-- source: internal/chaos/web/state.go -- newDashboardState -->
<!-- source: internal/chaos/web/handlers.go -- handlePeerPin, handlePeerPromote -->
<!-- source: internal/chaos/web/control.go -- logControl -->

Each time-dependent HTTP render and each broadcast samples once. Nested recent
events, panel slots, and both overall/recent timeline windows receive that
sample rather than reading the clock again. The broadcast loop also creates its
ticker through the retained clock. This controls dashboard production, not
editor, authentication, or browser execution deadlines.
<!-- source: internal/chaos/web/render.go -- writeLayout, writePeerDetail, writeRecentEvents -->
<!-- source: internal/chaos/web/viz_panels.go -- writePanelGrid, writePanelSlotAt, renderVizToBuffer -->
<!-- source: internal/chaos/web/viz.go -- writeEventStream, writeChaosTimeline -->
<!-- source: internal/chaos/web/viz_timeline.go -- writePeerTimeline, timelineWindowFromState -->

Broadcasts sample the clock while holding the state write lock, then retain
that lock through dirty-state consumption, rendering, nonblocking SSE enqueue,
and transient-flag clearing. A later `ProcessEvent` cannot enter between the
sample and its rendered payloads or have a new transient flag cleared by an
older batch. The broker only enqueues buffered client messages here; HTTP
writes and flushes happen separately in the stream handler. No state clone or
additional frame buffer is needed.
<!-- source: internal/chaos/web/dashboard.go -- broadcastDirty, ProcessEvent -->
<!-- source: internal/chaos/web/sse.go -- Broadcast, ServeHTTP -->

The visible uptime label has no browser wall-time increment. Its initial value
and replacements use the producer clock: the existing stats poll and dirty
stats SSE fragment include an out-of-band uptime span. A broadcast passes its
single sample to both stats/uptime and event ages; an idle open page still
refreshes through the existing 500 ms stats poll. No additional route or timer
transport is involved.
<!-- source: internal/chaos/web/dashboard.go -- renderStats, statsAt, broadcastDirty -->
<!-- source: internal/chaos/web/render.go -- writeUptime, writeLayout -->

Periodic polls use HTMX's native `outerMorph` for self-refreshing fragments and
`innerMorph` for visualization contents. Repeated responses retain matching DOM
nodes and unchanged text and attributes instead of destroying and recreating
the same view. Changed values still update, while retained form controls keep
their focus, selection, and local input state. Initial and returned markup use
the same polling swap mode.

A peer table row is morphed too, when the stream updates it and when the Add
control answers with the whole table body. The row is a click target, and a
browser sends a click only to an element that was there for both the press and
the release. A busy peer's row is updated every broadcast, so replacing it
could lose the click that opens the peer's detail. Navigation swaps, the sort
headers, and the stream's other panels still replace what they name.
<!-- source: internal/chaos/web/render.go -- writeLayout, writeActiveSetInfo, writePeerGridFiltered -->
<!-- source: internal/chaos/web/dashboard.go -- statsAt, recentEventsAt -->
<!-- source: internal/chaos/web/handlers.go -- handleActiveSetMaxVisible, handleSidebarActiveSet, handleSidebarEvents -->
<!-- source: internal/chaos/web/viz.go -- writeEventStream, writeChaosEvents, writeChaosTimeline -->
<!-- source: internal/chaos/web/viz_matrix.go -- writeRouteMatrix, writeFamilyMatrix, writeAllPeers -->
<!-- source: internal/chaos/web/viz_panels.go -- writePanelSlotAt -->
<!-- source: internal/chaos/web/viz_timeline.go -- writePeerTimeline -->

At capacity, eviction chooses the oldest non-pinned `LastActive`; equal times
choose the lowest peer index. Decayed removals and promoted/updated row batches
are ordered by ascending peer index. A broadcast sends decayed removals before
insertions, removes each promoted row's stale DOM entry before inserting its
replacement, and omits promotions that are no longer active.
<!-- source: internal/chaos/web/state_activeset.go -- findEvictionCandidate, Decay -->
<!-- source: internal/chaos/web/dashboard.go -- broadcastDirty -->

## Layout Architecture

Three-panel layout designed for desktop monitors. Peer table shows an active set (default 40 peers) with auto-promotion on events and adaptive decay — not all 200+ peers at once.

```
┌─────────────────────────────────────────────────────────────────────┐
│  HEADER BAR                                                         │
│  [status badge]  seed: 42        ⏱ 01:23    8/10 up   1200/1500   │
├──────────────┬──────────────────────────────────────────────────────┤
│              │                                                      │
│   SIDEBAR    │   MAIN CONTENT                                       │
│   320px      │                                                      │
│              │   ┌──────────────────────────────────────────────┐   │
│  ┌────────┐  │   │  PEER TABLE (sortable, filterable)          │   │
│  │ Peers  │  │   │  #  Status  ASN    Mode  Sent  Recv  Miss   │   │
│  │ 8/10   │  │   │  0  ●       65001  eBGP  150   148   2      │   │
│  └────────┘  │   │  1  ●       65002  iBGP  100   100   0      │   │
│  ┌────────┐  │   │  2  ○       65003  eBGP  150   0     150    │   │
│  │ Routes │  │   │  ...                                         │   │
│  │1200/   │  │   └──────────────────────────────────────────────┘   │
│  │1500    │  │                                                      │
│  └────────┘  │   ┌──────────────────────────────────────────────┐   │
│  ┌────────┐  │   │  PEER DETAIL PANE (click a row to open)     │   │
│  │ Chaos  │  │   │  Peer 2 | ASN 65003 | eBGP | Hold: 90s     │   │
│  │ 5 evts │  │   │  Routes: 150 sent, 0 received, 150 missing │   │
│  └────────┘  │   │  Events: Disconnected 3s ago (TCPDisconnect)│   │
│  ┌────────┐  │   └──────────────────────────────────────────────┘   │
│  │Converge│  │                                                      │
│  │avg:45ms│  │   ┌──────────────────────────────────────────────┐   │
│  └────────┘  │   │  VISUALIZATION TABS                          │   │
│              │   │  [Events] [Peer Timeline] [Convergence]      │   │
│  Properties  │   │  [Chaos Timeline] [Route Matrix]             │   │
│  ● consist.  │   │                                               │   │
│  ● converge  │   │  (active tab content here)                   │   │
│  ● no-dupes  │   │                                               │   │
│  ● hold-tmr  │   └──────────────────────────────────────────────┘   │
│  ● msg-order │                                                      │
│              │                                                      │
│  ┌────────┐  │                                                      │
│  │CONTROLS│  │                                                      │
│  │[Pause] │  │                                                      │
│  │Rate:0.1│  │                                                      │
│  │[Trigger│  │                                                      │
│  │[Stop]  │  │                                                      │
│  └────────┘  │                                                      │
└──────────────┴──────────────────────────────────────────────────────┘
```

## Header Bar

| Element | Description |
|---------|-------------|
| Title | "le chaos run" with run status badge (RUNNING / COMPLETED / FAILED) |
| Seed | Current seed value, copyable |
| Elapsed | Running clock (mm:ss or hh:mm:ss) |
| Peer gauge | "N/M established" with progress bar |
| Route gauge | "R announced / S received" with delta indicators |

Uptime refreshes with dirty stats SSE messages and the existing 500 ms stats
poll, using the producer clock rather than an independent browser timer.
<!-- source: internal/chaos/web/dashboard.go -- statsAt, broadcastDirty -->
<!-- source: internal/chaos/web/handlers.go -- handleSidebarStats -->

## Left Sidebar

### Summary Cards

| Card | Metrics shown |
|------|---------------|
| Peers | Established / Total, iBGP count, eBGP count |
| Routes | Announced, Received, Missing (red if >0), Extra (red if >0) |
| Chaos | Events fired, Reconnections, Withdrawn routes |
| Convergence | min / avg / max / p99 latency |
<!-- source: internal/chaos/web/state.go -- state tracking per peer/global -->

### Property Badges

- One badge per active property (5 properties available)
- Color: green (PASS), red (FAIL), gray (not checked)
- Click badge to expand violation details (inline accordion)
<!-- source: internal/chaos/validation/property.go -- Property interface -->

### Control Panel

| Control | Type | Action |
|---------|------|--------|
| Chaos toggle | Button | Pause / Resume chaos scheduler |
| Chaos rate | Slider (0.0 - 1.0) | Adjust chaos probability live |
| Manual trigger | Dropdown (action type) + button | Execute on selected peer(s) from table |
| New seed | Text input + button | Stop current run, restart with new seed |
| Stop | Button | Graceful shutdown |
<!-- source: internal/chaos/web/dashboard.go -- Config.Control -->
<!-- source: internal/chaos/web/state.go -- ControlCommand -->

## Peer Table

Table showing an **active set** of peers -- not all 200+. Peers auto-appear when noteworthy events occur and decay away when idle. Users can pin peers to keep them permanently visible.
<!-- source: internal/chaos/web/dashboard.go -- Config.MaxVisible -->

### Active Set Design

The table shows at most `max-visible` peers (default: 40). Three categories determine visibility:

| Category | Behavior | Removal |
|----------|----------|---------|
| **Pinned** | Always visible, user-controlled via pin icon | Only manual unpin |
| **Auto-promoted** | Appears when a noteworthy event fires | Decays after adaptive TTL expires |
| **Manually added** | User searches and adds from a peer picker dropdown | Manual remove or decay if unpinned |

**Auto-promotion triggers** (events that make a peer appear):

| Event Type | Priority | Why noteworthy |
|------------|----------|----------------|
| Disconnected | High | Session loss |
| Error | High | Protocol error |
| ChaosExecuted | Medium | Chaos activity |
| Reconnecting | Medium | Recovery in progress |
| RouteWithdrawn (bulk) | Medium | Significant withdrawal |
| Missing routes > 0 | Low | Convergence issue |

**Adaptive decay** — TTL adjusts based on available capacity:

| Active set fill | Decay TTL | Rationale |
|-----------------|-----------|-----------|
| < 50% of max | 120s | Plenty of room, keep peers visible longer |
| 50-80% of max | 30s | Moderate pressure, moderate decay |
| > 80% of max | 10s | Space needed, rapid decay |
| At max capacity | 5s | Immediate pressure, oldest non-pinned peer expires first |

**Stable positions** — peers do not change position when others appear or disappear:
- Rows are ordered by peer index (ascending), not insertion time
- When a peer decays, its row disappears but remaining rows stay in place
- New peers appear in their natural index position
- This prevents the table from "jumping" during high churn

### Columns

| Column | Width | Sortable | Description |
|--------|-------|----------|-------------|
| (pin) | 24px | No | Pin/unpin toggle icon (filled = pinned) |
| (checkbox) | 30px | No | Multi-select for manual chaos trigger |
| # | 40px | Yes | Peer index |
| Status | 80px | Yes | Dot indicator: green (up), red (down), yellow (reconnecting), gray (idle) |
| ASN | 80px | Yes | Peer ASN |
| Mode | 60px | Yes | iBGP / eBGP |
| Sent | 70px | Yes | Routes sent to Ze |
| Received | 70px | Yes | Routes received from Ze |
| Missing | 70px | Yes | Expected but not received (red highlight if >0) |
| Latency | 80px | Yes | Average convergence latency for this peer |
| Last Event | 200px | No | Event type + relative timestamp |
| Families | flex | No | Comma-separated family badges |

### Table Interactions

| Interaction | Mechanism | Result |
|-------------|-----------|--------|
| Click pin icon | `hx-post="/peers/{id}/pin"` | Peer pinned/unpinned, icon toggles |
| Click column header | `hx-get="/peers?sort=col&dir=asc"` | Table body re-rendered, sorted |
| Click same column | Toggle direction (asc -> desc) | Re-sorted in reverse |
| Filter by status | `hx-get="/peers?status=up"` | Only matching rows in active set shown |
| Filter by mode | `hx-get="/peers?mode=ibgp"` | Only matching rows in active set shown |
| Text search | `hx-get="/peers?q=65001"` (debounced 300ms) | Rows matching ASN or index |
| Click row | `hx-get="/peer/{id}" hx-target="#detail-pane"` | Detail pane opens below table |
| Check row(s) | Client-side checkbox | Enables "Trigger" button in control panel |
| Add peer | Peer picker dropdown above table | Manually add peer to active set |

### Peer Picker

A compact dropdown above the table for manually adding peers:
- Typeahead search by peer index or ASN
- Shows all peers not currently in the active set
- Adding a peer puts it in "manually added" category (decays unless pinned)
- "Pin all" / "Unpin all" bulk actions available

### SSE Updates for Active Set

Active set changes are pushed via SSE:
- New peer promoted: full row HTML fragment appended
- Peer decayed: row removal via `hx-swap-oob` with empty content
- Peer state changed: individual cell updates via `hx-swap-oob`
- Decay is computed server-side; client doesn't track TTLs

## Peer Detail Pane

Opens below the table when a peer row is clicked. Loaded as an HTML fragment via HTMX GET.

| Section | Content |
|---------|---------|
| Peer Info | Index, ASN, RouterID, Mode (iBGP/eBGP), HoldTime, Port, Families |
| Route Summary | Per-family breakdown: sent / received / missing counts |
| State Timeline | Horizontal bar showing connected (green) / disconnected (red) periods |
| Convergence | This peer's min/avg/max/p99 latency |
| Chaos History | Table of chaos events affecting this peer (time, action, outcome) |
| Recent Events | Scrollable list of last 100 events for this peer, newest first |
| Actions | Manual chaos trigger buttons (disconnect, withdraw, hold-timer, etc.) |

Close button in top-right corner of the pane. Clicking a different peer row replaces the content.

## Visualization Tabs

Tab bar below the peer table + detail pane. Each tab loads its content lazily on first click via HTMX GET.

### Tab 1: Event Stream

Live scrolling event feed.

| Property | Value |
|----------|-------|
| Buffer size | Last 500 events (ring buffer) |
| Row format | Timestamp (relative), peer index, event type, detail (prefix/action/error) |
| Color coding | Green: established/route-received. Red: disconnected/error. Yellow: chaos/reconnecting. Gray: sent/EOR |
| Filtering | Dropdown for peer index, checkboxes for event types |
| Auto-scroll | On by default, pauses when user scrolls up, toggle button to re-enable |
| Update | SSE-driven, new events prepended at top |

### Tab 2: Peer State Timeline

Horizontal bars showing per-peer connection state over time.

| Property | Value |
|----------|-------|
| Axis | Horizontal: elapsed time (0 to now). Vertical: one bar per peer |
| Bar segments | Green (established), red (disconnected), yellow (reconnecting) |
| Markers | Small icons on bars where chaos actions occurred |
| Hover | Tooltip with event details |
| Scale | For 200+ peers: show top 30 (by state-change count), with pagination and filter controls |
| Update | Refreshed every 2s via SSE or on-demand via tab activation |

### Tab 3: Convergence Histogram

CSS bar chart showing route propagation latency distribution.

| Property | Value |
|----------|-------|
| Buckets | 0-5ms, 5-10ms, 10-25ms, 25-50ms, 50-100ms, 100-250ms, 250-500ms, 500ms-1s, >1s |
| Bar height | Proportional to route count in bucket |
| Color | Gradient: green (fast) -> yellow (moderate) -> red (slow) |
| Deadline | Vertical dashed line at convergence deadline position |
| Stats | Below chart: total resolved, pending, slow count |
| Update | Every 2s via SSE `convergence` event |

Implementation: pure CSS using `div` elements with percentage heights and background colors. No JavaScript charting library needed.

### Tab 4: Chaos Timeline

Horizontal timeline showing chaos events over the run duration.

| Property | Value |
|----------|-------|
| Axis | Horizontal: elapsed time (0 to now) |
| Markers | One per chaos event, positioned by time |
| Color | By action type (10 types, each a distinct color) |
| Legend | Action type names with color swatches |
| Warmup | Shaded region at start of timeline showing warmup period |
| Click | Highlight affected peer in table, show event details in tooltip |
| Update | New markers appended via SSE |

### Tab 5: Route Flow Matrix

Peer-to-peer heatmap showing route propagation.

| Property | Value |
|----------|-------|
| Rows | Announcing peers (source) |
| Columns | Receiving peers (destination) |
| Cell value | Route count received by destination from source (via Ze reflection) |
| Color | Intensity proportional to count (darker = more routes) |
| Click cell | Detail popup: which routes, latency stats |
| Scale for 200+ | Show top 20 peers by route count, or filter by family, or aggregate by AS |
| Toggle | Count view (default) vs latency view (cell shows avg latency) |

Implementation: CSS grid with inline `background-color` opacity. For 200+ peers, the full matrix is 200x200 = 40,000 cells — impractical. The default view shows the top 20 most active peers (by total route count). A dropdown allows selecting specific peers or filtering by family.

## Theme and Styling

Dark theme optimized for monitoring use cases.

| Property | Value |
|----------|-------|
| Background | Dark (#0f1117) |
| Surface | Cards and panels (#1a1d23) with subtle border (#2d333b) |
| Text primary | Light (#c9d1d9) |
| Text secondary | Muted (#8b949e) |
| Accent | Blue (#58a6ff) for interactive elements, links, selected states |
| Success | Green (#3fb950) for established, pass, received |
| Warning | Amber (#d29922) for reconnecting, slow |
| Danger | Red (#f85149) for disconnected, fail, missing, error |
| Font data | System monospace (`ui-monospace, SFMono-Regular, monospace`) |
| Font labels | System sans-serif (`system-ui, -apple-system, sans-serif`) |
| Spacing | 8px base grid |
| Border radius | 6px for cards, 4px for badges and buttons |
| Status dots | 10px circles with the state color |

All CSS uses custom properties (variables) defined on `:root`, making future theme changes trivial.
<!-- source: internal/chaos/web/dashboard.go -- embedded assets, http.ServeMux -->

## HTMX Communication

### Request/Response Map

| Trigger | Method | Path | Response | HTMX Target |
|---------|--------|------|----------|-------------|
| Page load | GET | / | Full HTML page (layout shell) | Whole page |
| SSE connect | GET | /sse | text/event-stream (ongoing) | Various (hx-swap-oob) |
| Click peer row | GET | /peer/{id} | HTML fragment: peer detail pane | #detail-pane |
| Sort column | GET | /peers?sort=col&dir=asc | HTML fragment: table body | #peer-tbody |
| Filter change | GET | /peers?status=up&mode=ibgp | HTML fragment: table body | #peer-tbody |
| Pagination | GET | /peers?page=N&size=50 | HTML fragment: table body + page controls | #peer-tbody |
| Pause chaos | POST | /control/chaos/pause | HTML fragment: updated control panel | #control-panel |
| Resume chaos | POST | /control/chaos/resume | HTML fragment: updated control panel | #control-panel |
| Set rate | POST | /control/chaos/rate | HTML fragment: updated rate display | #chaos-rate |
| Trigger action | POST | /control/chaos/trigger | HTML fragment: confirmation toast | #toast |
| New seed | POST | /control/run/restart | Redirect to / | Whole page |
| Stop run | POST | /control/run/stop | HTML fragment: stopped status | #run-status |
| Convergence chart | GET | /viz/convergence | HTML fragment: histogram | #viz-convergence |
| Chaos timeline | GET | /viz/chaos-timeline | HTML fragment: timeline | #viz-chaos |
| Peer timeline | GET | /viz/peer-timeline?page=1 | HTML fragment: bars | #viz-peer-timeline |
| Route matrix | GET | /viz/route-matrix?top=20 | HTML fragment: heatmap | #viz-route-matrix |

### Refused Requests

Every route is registered through `fragmentMux` (`route_mux.go`), which puts
`errorfragment.Middleware` (`internal/core/errorfragment`) in front of the
handler. A request carrying `HX-Request` that a handler refuses with
`http.Error` is answered with the error fragment the web UI and the looking
glass answer with, so htmx can swap it into the element the request named. Every
other client still reads the status line. The wrap is per route because a run
started with `--metrics-addr` mounts the dashboard on a shared ServeMux
(`internal/chaos/orchestrator/run.go`) and owns no chain of its own.

The dashboard puts that answer in `#action-error`, a fixed region at the foot of
the page, rather than in the element the control named. htmx 4 swaps a refusal
like any other answer, and the controls here name panels: measured in a browser,
a refused `POST /peers/promote` replaced the peer table's body with the message
and left the table with its header alone. `writeLayout` retargets every 4xx on
`htmx:response:error`, and the region empties itself 10 seconds later.

`#conn-error` is the other error region and it says something else: the
dashboard has lost the server. It is raised by `htmx:error` when the request got
no answer at all, and by a dropped stream (`htmx:sse:error`); the next answer of
either kind clears it. htmx 4 has one error event for a failed fetch, a timeout
and a swap that threw, so the ctx carrying no response is what separates "the
server is gone" from "the server said no".

### SSE Messages

The stream sends UNNAMED messages, one HTML fragment each. htmx 4 swaps an
unnamed message and dispatches a named one as a DOM event that swaps nothing, so
a name here would freeze every panel. The page opens the stream once, on the
layout div (`hx-sse:connect="/events"`, `writeLayout` in `render.go`), and an
unnamed message swaps into the element that opened it. Every fragment therefore
names its own target with `hx-swap-oob`, and the layout keeps its content: htmx
skips the main swap when a response carries an out-of-band element.

| Fragment | Producer | Frequency | Lands |
|----------|----------|-----------|-------|
| toast | `renderToast` | per queued toast | appended to `#toast-container`, inside a wrapper the swap discards |
| stats card and uptime | `statsAt(streamPanel, now)` | per dirty batch (debounced 200ms), sharing its clock sample | replaces `#stats` and `#uptime` |
| recent events | `recentEventsAt(streamPanel, now)` | per dirty batch, sharing its clock sample | replaces `#events` |
| convergence histogram | `renderConvergence` | every 2s | replaces `#viz-convergence` |
| convergence trend | `renderConvergenceTrend` | every 2s | replaces `#viz-convergence-trend` |
| peer row | `renderPeerRow` | per dirty peer in the active set | morphs `#peer-{idx}` (`outerMorph`) |
| peer row insert | `renderPeerRowInsert` | per promoted peer | appended to `#peer-tbody` |
| peer removal | `renderPeerRemoval` | per decayed peer | deletes `#peer-{idx}` |

A row fragment is one `<tr>` and nothing else. The HTML parser drops a `tr` that
follows a non-table element, so a payload that gains a prefix stops removing or
updating its row, and it reports nothing.

`#stats` and `#events` also carry `hx-get` with `hx-trigger="every 500ms"`, so
each keeps updating with the stream dead. A test that asserts on either proves
nothing about streaming; `#toast-container` is the target no request fills.
<!-- source: internal/chaos/web/dashboard.go -- broadcastDirty, renderStats, renderRecentEvents -->

### The Freeze Control

The Freeze checkbox holds a panel still so an operator can read or copy it. It
owns the viz panels alone: the sidebar counters, the sidebar event feed, the
active-set summary, the peer grid and the stream keep running while it is on.

htmx 2 expressed that with a condition inside the trigger, `every 500ms
[!window._frozen]`. htmx 4 has no trigger filter: it parses the interval and
ignores the rest, so that spelling polls forever and the box changes nothing.
Each owned panel therefore carries `data-freeze-poll` (`freezePoll`,
`render.go`), and the layout's last listener cancels `htmx:before:request` for a
marked element when the request came from the poll, which htmx 4 reports as
`ctx.sourceEvent.type === "every"`. The event is cancelable and returns before
the fetch.

`TestFreezeStopsThePollsItOwns` (`render_test.go`) reads every captured response
and fails on a poll that carries neither the marker nor a row in
`chaosFreezeLeavesAlone`, so a new panel is a decision somebody makes rather
than a default it inherits.
<!-- source: internal/chaos/web/render.go -- freezePoll, writeLayout -->

### Debouncing Strategy

ProcessEvent() is called on every event (potentially 1000+/s during initial route announcement). It must not send an SSE message per event — that would overwhelm the browser.

Strategy:
1. ProcessEvent() updates internal state (fast, no I/O)
2. ProcessEvent() signals a "dirty" flag on changed components (header, specific peers, stats)
3. A background goroutine wakes every 200ms, checks dirty flags, renders only changed fragments, sends one batched SSE message
4. For event feed: buffer events and flush at most 10 rows per SSE message

This gives ~5 SSE updates/second -- smooth visual updates without overload.
<!-- source: internal/chaos/web/dashboard.go -- Config.DebounceInterval, Config.EventBufSize -->

## Asset Embedding

| Asset | Source | Embedded Path | Approximate Size |
|-------|--------|---------------|------------------|
| htmx.min.js | htmx.org release (pinned version) | web/assets/htmx.min.js | ~11KB brotli |
| htmx SSE extension | htmx.org, `dist/ext/` | web/assets/hx-sse.min.js | ~2KB brotli |
| style.css | Custom (this project) | web/assets/style.css | ~5KB |
| HTML templates | Go templates (this project) | web/templates/*.html | ~10KB total |

All files are vendored into `internal/chaos/web/` and embedded via `go:embed` directives. The binary is self-contained — no CDN, no internet, works in air-gapped lab environments.

Served at `/assets/htmx.min.js`, `/assets/hx-sse.min.js`, `/assets/style.css` with appropriate `Content-Type` headers and `Cache-Control: immutable` (assets are versioned with the binary).

The head block does not name those two script files. It renders `pageAssets(pgWriteLayout)`, a set `internal/le/web/assets.Write` derives from the attributes this package renders and writes into `page_assets.go`. `./le web assets check` refuses a set that disagrees with the markup. The dashboard streams, so its set names both files.
<!-- source: internal/chaos/web/render.go -- writeLayout, the head block -->
<!-- source: internal/chaos/web/page_assets.go -- pageAssets, generated -->

## Rendered Bytes

Every response this package writes is pinned by a golden fixture under `internal/chaos/web/testdata/golden/`. `TestChaosGoldenOutput` serves each case through a real mux built by `registerRoutes` and compares the status, the sorted headers and the body byte for byte. A `<case>.txt` file holds a captured response and a `sse-<name>.html` file holds one broadcast fragment, which carries no response head.

Two lists are machine-derived rather than hand-maintained, so a route or a renderer cannot be added without a fixture: `golden.RoutePatterns` reads the registrations in `handlers.go`, and the renderer list is read from the `render*` declarations in `dashboard.go` and `render.go`. A route or renderer that no case reaches fails the test by name.

The golden dashboard uses a fixed producer clock with the existing three-hour run and relative event inputs. Initial uptime and stats/SSE uptime updates are asserted exactly, without an uptime rewrite or a browser timer. Only the existing Duration-stat normalization in `writeChaosTimeline` remains. Recapture after a deliberate markup change with `go test ./internal/chaos/web -run TestChaosGoldenOutput -update-golden`, then read the diff.
<!-- source: internal/chaos/web/golden_test.go -- TestChaosGoldenOutput, chaosLiveRoutes, chaosSSERenderers -->

## WebDashboard Internal State

The WebDashboard consumer maintains all state derived from events. This state is the single source of truth for all HTTP handlers and SSE rendering.

| State | Description | Updated By |
|-------|-------------|------------|
| Run metadata | Seed, start time, peer count, scenario params, chaos config | Constructor |
| Per-peer status | Status enum (idle/established/disconnected/reconnecting), route counts (sent/received/withdrawn/missing), last event, families, per-peer convergence stats | ProcessEvent (all types) |
| Per-peer state history | List of (timestamp, state) transitions | ProcessEvent (Established, Disconnected, Reconnecting) |
| Global event buffer | Ring buffer of last 1000 events | ProcessEvent |
| Per-peer event buffer | Ring buffer of last 100 events per peer | ProcessEvent |
| Convergence histogram | Bucket counts (9 buckets), running min/avg/max/p99 | ProcessEvent (RouteReceived triggers latency calc via internal announce tracking) |
| Chaos history | Ordered list of (timestamp, peerIndex, actionType) | ProcessEvent (ChaosExecuted) |
| Route flow matrix | N×N matrix of route counts (source peer → receiving peer) | ProcessEvent (RouteReceived — source inferred from model's announced routes) |
| Property results | Per-property pass/fail + violation count | Periodic snapshot from PropertyEngine reference |
| SSE client set | Set of connected SSE channels with client IDs | HTTP handler (SSE connect/disconnect) |
| Dirty flags | Bitmask of which components changed since last SSE flush | ProcessEvent sets, SSE goroutine clears |

**Thread safety:** ProcessEvent() is called from the main goroutine. HTTP handlers and the SSE goroutine read state concurrently. All state access is protected by a RWMutex -- ProcessEvent takes a write lock, handlers take a read lock.
<!-- source: internal/chaos/web/state.go -- state struct, RWMutex -->
<!-- source: internal/chaos/web/dashboard.go -- ProcessEvent -->

## Control Architecture

Interactive control adds a reverse data path: browser -> web server -> orchestrator.

### Command Types

| Command | Parameters | Effect |
|---------|------------|--------|
| PauseChaos | (none) | Scheduler stops generating actions on Tick() |
| ResumeChaos | (none) | Scheduler resumes normal operation |
| SetChaosRate | rate (float64, 0.0-1.0) | Scheduler uses new rate on next Tick() |
| TriggerChaos | peerIndex (int), actionType (string) | Targeted action sent to specific peer's chaos channel |
| StopRun | (none) | Cancel the main context, triggering graceful shutdown |
| RestartRun | seed (uint64), optional params | Stop current run, re-initialize orchestrator with new parameters |

### Channel Design

- Buffered Go channel (capacity 16) created in `setupReporting()`, passed to both WebDashboard and orchestratorConfig
- Orchestrator's main event loop uses `select` to read from both the event channel and the control channel
- Non-blocking send from HTTP handlers — if the channel is full (16 commands queued), respond with HTTP 503 "busy"
- RestartRun is the most complex command — it requires stopping all goroutines and re-entering `runOrchestrator()` with new parameters

### Scheduler Extensions

The chaos scheduler needs these new methods (all are backwards-compatible additions):

| Method | Behavior |
|--------|----------|
| Pause() | Sets paused flag; Tick() returns empty slice when paused |
| Resume() | Clears paused flag |
| SetRate(r float64) | Updates the probability used by Tick() |
| IsPaused() bool | Returns current paused state |

These are mutex-protected since the scheduler runs in its own goroutine.

## New Chaos Action Types

Five new action types added for richer interactive control from the dashboard. These complement the existing 10 actions.

### Existing Actions (Reference)

| Action | Weight | Description |
|--------|--------|-------------|
| TCPDisconnect | 25 | Abrupt TCP close, no notification |
| NotificationCease | 15 | Clean close with NOTIFICATION message |
| HoldTimerExpiry | 15 | Stop sending KEEPALIVEs (timeout detection) |
| PartialWithdraw | 15 | Withdraw random 10-50% of routes |
| FullWithdraw | 5 | Withdraw all routes |
| DisconnectDuringBurst | 5 | Disconnect during initial route announcement |
| ReconnectStorm | 5 | Rapid connect/disconnect cycles |
| ConnectionCollision | 5 | Duplicate connection same RouterID |
| MalformedUpdate | 5 | Invalid ORIGIN value |
| ConfigReload | 5 | SIGHUP to Ze |

### New Actions

| Action | Description | Parameters |
|--------|-------------|------------|
| ClockDrift | Skew keepalive timing to test hold-timer tolerance. Instead of sending keepalives at the negotiated interval, send them early or late by a configurable drift amount. Tests whether Ze correctly detects hold-timer expiry vs tolerates minor jitter. | drift: duration (e.g., +5s, -3s). Positive = late, negative = early. Absolute value must be less than hold time. |
| RouteBurst | Announce a configurable number of extra routes in rapid succession. Floods Ze with announcements to test throughput and backpressure handling. Routes use deterministic prefixes from the peer's seed to avoid collisions. | count: int (number of routes to announce, e.g., 500, 5000). family: string (address family, default: ipv4/unicast). |
| WithdrawalBurst | Withdraw a configurable number of routes in rapid succession. Unlike PartialWithdraw (random 10-50%), this allows precise control over the volume. | count: int (number of routes to withdraw). If count exceeds announced routes, withdraws all. |
| RouteFlap | Withdraw and immediately re-announce the same set of routes. Tests Ze's handling of rapid state changes for the same prefixes without dropping the session. Repeats the flap cycle a configurable number of times. | count: int (routes to flap). cycles: int (number of withdraw+announce cycles, default: 3). interval: duration (delay between cycles, default: 100ms). |
| SlowPeer | Artificially delay all outgoing messages (keepalives, route announcements) by a configurable amount. Simulates a congested or overloaded peer. Lasts for a configurable duration then returns to normal. | delay: duration (added to each message send, e.g., 2s). duration: duration (how long to remain slow, e.g., 30s). |
| ZeroWindow | Set the TCP receive window to zero on the peer's socket, simulating a receiver that stops reading. Ze must handle TCP zero-window probes and backpressure without crashing or corrupting state. After a configurable duration, the window is restored and pending data drains. Tests Ze's write-side buffering, keepalive behavior under backpressure, and session timeout handling. | duration: duration (how long to keep window at zero, e.g., 15s). |
| IfaceLinkFlap | Bring a network interface down then up via netlink (Linux only, netns-scoped: meant to run inside a named network namespace with a veth carrying the BGP session). Tears the session transport, forcing reconnect; tests Ze's session recovery after a link-layer fault. On a plain loopback run (no `iface` param) it is a graceful no-op; on non-Linux it emits an error event when an iface is configured. | iface: string (interface name; empty = no-op). cycles: int (down/up cycles, default: 1, max: 20). interval: duration (pause between transitions, default: 500ms). |
| IfaceAddrRemove | Remove then restore an address on a network interface via netlink (Linux only, netns-scoped, same harness as IfaceLinkFlap). Tests Ze's handling of a peering address vanishing and returning without the link going down. No-op without both `iface` and `addr` params. | iface: string (interface name). addr: string (CIDR to remove/restore). interval: duration (time the address stays removed, default: 500ms). |

<!-- source: internal/chaos/peer/simulator_actions_iface_linux.go -- executeIfaceLinkFlap, executeIfaceAddrRemove -->
<!-- source: internal/chaos/engine/action_params.go -- IfaceFaultParams, ParseIfaceFaultParams -->

### Weight Assignment for New Actions (Scheduler)

When used in the automatic scheduler (not manual trigger), new actions use these weights:

| Action | Weight | Rationale |
|--------|--------|-----------|
| ClockDrift | 5 | Subtle — tests edge cases |
| RouteBurst | 5 | Aggressive — use sparingly |
| WithdrawalBurst | 10 | Common failure mode |
| RouteFlap | 10 | Important stability test |
| SlowPeer | 5 | Duration-based, fewer occurrences |
| ZeroWindow | 5 | TCP-level stress test |
| IfaceLinkFlap | 5 | Kernel-level fault; no-op outside a netns harness |
| IfaceAddrRemove | 5 | Kernel-level fault; no-op outside a netns harness |

New actions are **disabled by default** in the automatic scheduler. Enabled via `--chaos-actions` flag (comma-separated list) or from the dashboard UI.

## Parameterized Manual Trigger UI

The control panel's manual trigger is not a simple dropdown+button — each action type has its own parameter form that appears when selected.

### Trigger Form Layout

```
┌─── Manual Chaos Trigger ──────────────────────┐
│                                                │
│  Target: [Selected peers from table]     [All] │
│                                                │
│  Action: [▼ TCPDisconnect          ]           │
│                                                │
│  ┌─── Parameters ───────────────────────────┐  │
│  │ (varies by action type — see below)      │  │
│  └──────────────────────────────────────────┘  │
│                                                │
│  [Execute]                          [Cancel]   │
│                                                │
└────────────────────────────────────────────────┘
```

When the action dropdown changes, the parameters section updates via HTMX (`hx-get="/control/trigger-params?action=RouteBurst"` → replaces #trigger-params with the relevant form fields).

### Per-Action Parameter Forms

| Action | Parameters Shown | Defaults |
|--------|------------------|----------|
| TCPDisconnect | (none) | — |
| NotificationCease | (none) | — |
| HoldTimerExpiry | (none — peer stops keepalives) | — |
| PartialWithdraw | percentage: slider 10-90% | 30% |
| FullWithdraw | (none) | — |
| DisconnectDuringBurst | (none) | — |
| ReconnectStorm | cycles: number input 2-20 | 5 |
| ConnectionCollision | (none) | — |
| MalformedUpdate | (none) | — |
| ConfigReload | (none — sends SIGHUP) | — |
| ClockDrift | drift: text input with sign (+5s, -3s) | +2s |
| RouteBurst | count: number input 1-10000; family: dropdown | 500, ipv4/unicast |
| WithdrawalBurst | count: number input 1-10000 | 100 |
| RouteFlap | count: number 1-1000; cycles: number 1-50; interval: text (ms/s) | 50, 3, 100ms |
| SlowPeer | delay: text (ms/s); duration: text (s) | 2s, 30s |
| ZeroWindow | duration: text (s) | 15s |

The iface fault actions (IfaceLinkFlap, IfaceAddrRemove) are deliberately NOT
offered in the manual trigger UI (`chaosActionTypes()` in
`internal/chaos/web/control.go`): they manipulate kernel interfaces, so they are
netns-harness-only (scenario file / `--chaos-actions` / integration test) --
triggering them from a dashboard against a live host would touch real
interfaces, which the netns scoping exists to prevent.

<!-- source: internal/chaos/web/control.go -- chaosActionTypes -->

### Target Selection

- **From table:** Check peer rows using the checkbox column, then open the trigger form. Target shows "Peers: 0, 3, 7" (selected indices).
- **All peers:** Button to target all currently established peers.
- **Single peer:** From the peer detail pane's "Actions" section, buttons trigger actions on that specific peer (pre-filled target).

### Validation

Before sending the trigger command:
- Target must have at least one established peer
- Parameters must be within valid ranges (see boundary tests)
- ClockDrift absolute value must be less than target peer's hold time
- RouteBurst/WithdrawalBurst count clamped to reasonable maximum (10000)
- Server-side validation returns error fragment if invalid

### HTMX Interaction

| Step | Request | Response |
|------|---------|----------|
| Select action type | GET /control/trigger-params?action=RouteBurst | HTML fragment: parameter form |
| Submit trigger | POST /control/chaos/trigger (form data: action, peers, params) | HTML fragment: confirmation toast or error |
| Confirmation | Toast auto-dismisses after 3s | — |

## Replay Constraint

**All actions triggered from the UI MUST flow through the normal event pipeline and appear in the NDJSON event log.** This is critical for reproducibility:

1. Manual trigger from UI → POST handler sends command to control channel
2. Control channel → orchestrator dispatches action to peer's chaos channel
3. Peer executes action → emits `EventChaosExecuted` with action name and parameters
4. EventChaosExecuted → flows through Reporter → all consumers (Dashboard, JSONLog, Metrics, WebDashboard)
5. JSONLog records the event with full details (action type, parameters, peer index, timestamp offset)

This means:
- Manual triggers are **indistinguishable** from scheduler-generated chaos events in the event log
- `--replay` can replay a run that included manual triggers
- `--shrink` can minimize reproductions that include manual triggers
- `--diff` can compare runs with/without manual intervention

### Event Log Format for Parameterized Actions

The NDJSON record for chaos events already includes `"chaos-action"`. For parameterized actions, the parameters are included in a `"chaos-params"` field:

| Field | Type | Description |
|-------|------|-------------|
| chaos-action | string | Action type name (e.g., "RouteBurst") |
| chaos-params | object | Action parameters (e.g., {"count": 500, "family": "ipv4/unicast"}) |

Existing non-parameterized actions emit `"chaos-params": null` (or omit the field).

### Control Actions (non-chaos)

UI actions that are NOT chaos events (pause/resume/rate change/stop) are also logged but as a separate record type:

| Record Type | Fields | Purpose |
|-------------|--------|---------|
| control | action, params, timestamp | Audit trail for UI interactions |

These are informational — `--replay` skips them (they're not peer events). They exist for debugging "what did the operator do during this run?"

## Simulated Network Topology

The scenario package also holds a model of one network: the routers of one AS
and the external neighbours attached to them. A test builds it, lets each
simulated speaker announce what the model computed, and compares what Ze
answers with what the model expects.

`NewTopology` takes a `TopologySpec` written by hand. `GenerateTopology` builds
the spec from a seed and `TopologyParams`, and equal parameters give an equal
network. Both return a `Topology`, which is immutable.

| Part of the spec | What it states |
|------------------|----------------|
| `TopologyRouter` | The loopback, which is also the session address with the collector and the BGP identifier. The clients it reflects routes for. The prefixes it originates |
| `TopologyNeighbor` | Its address and AS, the border router it is attached to, what that border router writes as next hop on its routes (`NextHopPolicySelf` or `NextHopPolicyUnchanged`), and the prefixes it announces with the AS path beyond its own AS |

The iBGP sessions follow from the routers. A client holds one session, with its
reflector. Every router that is no client holds a session with every other such
router. One level of reflection is modeled, so a reflector that is itself a
client is refused.

The model runs its own best-path computation, per router and per prefix. It
shares no code with the RIB or the looking glass, so a test comparing them
cannot agree with itself. A router prefers the shorter AS path, then a route it
originates, then a route learned outside over one learned inside, then the
speaker with the lower address. `Trace.Reason` states which step decided.

| Speaker | What it announces to the collector |
|---------|------------------------------------|
| A router | Its chosen route for every prefix. The next hop is its own loopback on a route it originates, its loopback or the neighbour's address on a route learned outside (the border's policy), and the next hop it received on a route learned inside |
| A reflector | The same, and toward its iBGP peers it rewrites the next hop to its own loopback on every route it reflects. RFC 4456 Section 10 advises against that rewrite. The simulated network runs it on purpose, so a client's trace crosses its reflector |
| An external neighbour | Every prefix it announces, with its own address as next hop and its own AS first in the path |

`Topology` answers with typed values, never looking glass text:

| Question | Answer |
|----------|--------|
| `Speakers()` | Each speaker's session address, AS, session kind and announcements. The number of announcements is the route count the collector holds from it |
| `Prefixes()` | Every prefix of the network |
| `Announcers(prefix)` | The external neighbours announcing the prefix |
| `Trace(router, prefix)` | The routers the prefix's BGP next hops cross from that router, how the trace leaves the AS (the exit announces its own address, the next hop is no router's address, or the prefix originates inside), the last next hop and the AS path outside |

`GenerateTopology` refuses a network in which no trace crosses an intermediate
router, because traces of one hop would not prove a walk through the core. The
model covers IPv4 unicast, up to 32 routers and 128 external neighbours.
<!-- source: internal/chaos/scenario/topology.go -- NewTopology, Topology, TopologySpec, Trace, compareRoutes -->
<!-- source: internal/chaos/scenario/topology_generate.go -- GenerateTopology, TopologyParams -->

### Running a topology: the route set of a simulated peer

A peer simulator announces one of two things. Without a route set it
announces `RouteCount` routes generated from the scenario seed, each with the
peer's router id as next hop and the AS path its session kind implies. With a
route set it announces exactly the routes it was given, each with its own next
hop and its own AS path.

`GenerateFromTopology` turns a `Topology` into the peer profiles a run is built
from. The topology is the input beside the seed: the profiles keep the shape
`Generate` gives them, one per speaker in the order of `Speakers()`, and each
carries the speaker's announcements as its `RouteSet`.

| Profile field | Value for a speaker of a topology |
|---------------|-----------------------------------|
| `Address`, `RouterID` | The speaker's address. It is the address the daemon's config gives the peer, so the looking glass can match a next hop to a router |
| `ASN`, `IsIBGP` | The speaker's AS, and whether it is a router of the AS |
| `RouteSet`, `RouteCount` | The announcements the model computed, and their number |
| `Families` | IPv4 unicast alone, the one family the model computes |
| `Mode` | Active: the simulator dials the daemon |
| `ZePort` | Left unset. The caller chooses how the daemon tells the speakers apart |

The sender builds a route of a set with `BuildAnnouncement`. The AS path goes
out as given on both session kinds.

| Session | AS path on the wire | LOCAL_PREF |
|---------|---------------------|------------|
| iBGP | The given path, with no local AS before it. Empty for a prefix that originates inside the AS | Present, 100 |
| eBGP | The given path, which already starts with the speaker's own AS | Absent |

A route set that cannot go out as given is refused before any session opens:
an eBGP path that does not start with the speaker's AS, an announcement with no
prefix or no next hop, or a profile that names another family beside IPv4
unicast. The simulator then reports an error event and connects to nothing.

A simulator with a route set sends its routes in the order of the set, then
End-of-RIB, as the seed-generated mode does. A withdrawal or a re-announcement
that a chaos or route action asks for stays inside the set and re-announces
each prefix with its given next hop and path. The route-burst action still
announces extra generated routes, because that disturbance is its purpose.
<!-- source: internal/chaos/scenario/generator.go -- GenerateFromTopology -->
<!-- source: internal/chaos/scenario/profile.go -- RouteSet, PeerProfile -->
<!-- source: internal/chaos/peer/sender.go -- BuildAnnouncement, RouteSetProblem, BuildRoute -->
<!-- source: internal/chaos/peer/simulator.go -- SimProfile, routeSetProblem, ipv4Routes, RunSimulator -->

`GenerateConfig` writes the daemon's side from the same profiles. With
`Collector` set, the config is a route collector's: `bgp-rib` runs inside the
daemon, each peer attaches it alone, and no route server forwards between the
peers. `LGPlaintext` serves the looking glass of `LGPort` over plain HTTP.

A topology runs against a real Ze with one listen port per speaker
(`ZePort`), the way a chaos run against Ze already works. Ze routes a
connection that arrives on a port only one passive peer claims to that peer,
whatever its source address, and knows the session by the address the config
gives the peer. So eleven speakers need no loopback alias, on Linux or macOS,
and their addresses can be documentation ranges that no host holds. That last
point matters: Ze ignores a received route whose next hop is one of its own
addresses.

The test fixture `plugin/lg-simulated-network` runs this. It builds the model, reserves the
listen ports, starts `ze -` on the generated config, runs one simulator per
speaker, waits until each has sent End-of-RIB, and then compares the looking
glass with the model: the peers page with each speaker's route count, the
search of each prefix with the speakers announcing it, the AS path graph of
each prefix with the ASes and the steps of the announced paths, the next-hop
graph with each speaker's next hop and the egress marks, and the trace graph
with the model's trace from every router.

A run takes a plan: a topology and the questions asked of it
(`lgSimulatedRunNetworkPlan`). The second fixture,
`plugin/lg-simulated-unchanged-next-hop`, runs a network written by hand
(`lgNextHopUnchangedSpec`): three routers and two external neighbours, where one
border router keeps the next hop its neighbour sent and the other rewrites it.
The generated network cannot hold the first case, because its border routers
always rewrite. The fixture compares every walk with the model, compares both
prefixes with lines written by hand, and fails unless a walk left the AS
toward an external address.
<!-- source: internal/chaos/scenario/config.go -- GenerateConfig, ConfigParams -->
<!-- source: internal/test/fixture/lg_simulated_network.go -- lgSimulatedNetworkFixture, lgSimulatedNetworkChecks, lgSimulatedRunNetworkPlan -->
<!-- source: internal/test/fixture/lg_simulated_graphs.go -- lgSimulatedASPathGraph, lgSimulatedNextHopGraph -->
<!-- source: internal/test/fixture/lg_simulated_trace.go -- lgSimulatedTraceGraph, lgSimulatedTraceCompare -->
<!-- source: internal/test/fixture/lg_simulated_next_hop_unchanged.go -- lgNextHopUnchangedSpec, lgNextHopUnchangedTraceGraph -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- listenerPeerKey -->

## Implementation Phases

| Phase | Scope | Dependencies |
|-------|-------|--------------|
| **Phase 1: Foundation** | HTTP server, layout shell, summary cards, peer table (sortable, filterable, paginated), SSE streaming, peer detail pane, dark theme, embedded assets | None |
| **Phase 2: Visualizations** | Event stream feed, convergence histogram, peer state timeline, chaos event markers timeline | Phase 1 |
| **Phase 3: Interactive Controls** | Pause/resume chaos, manual trigger, rate slider, stop/restart, multi-select peers, control channel | Phase 1, scheduler extensions |
| **Phase 4: Route Flow Matrix** | Peer-to-peer heatmap with top-N filtering, family filter, count/latency toggle | Phase 1 |

Each phase is independently testable and deployable. Phase 1 delivers a complete view-only dashboard. Phases 2-4 can be implemented in any order after Phase 1.

## AI Integration

### Chaos MCP Server

The `--mcp :PORT` flag starts an MCP JSON-RPC server that exposes chaos state to AI assistants. Six tools: `chaos_status`, `chaos_problems`, `chaos_peers`, `chaos_scenario`, `chaos_control`, `chaos_execute`.

The MCP server reads from `DashboardState` (via `RWMutex`) and the `Watchdog` consumer, and dispatches `chaos_control` synchronously through `newControlDispatcher` in both fork and `--in-process` modes (keeping `DashboardState.Control` updated via `Dashboard.ApplyControl`). CLI-configured default action parameters (`--fault-iface`, `--fault-addr`, `--fault-iface-cycles`, `--fault-iface-interval`) propagate through `SchedulerConfig.ActionParams` for scheduled ticks and `DispatchManualTrigger` for manual triggers, with per-trigger `params` overriding defaults. It shares the same JSON-RPC protocol layer as the ze daemon's MCP server (`internal/component/mcp`), parameterized by the `ToolProvider` interface.

Implementation: `internal/chaos/mcp/tools.go`.
<!-- source: internal/chaos/mcp/tools.go -- ToolProvider implementation for chaos -->
<!-- source: internal/chaos/orchestrator/scheduler.go -- newControlDispatcher -->
<!-- source: internal/chaos/orchestrator/cli.go -- validateIfaceFaultFlags, buildIfaceFaultParams -->
<!-- source: internal/chaos/engine/scheduler.go -- SchedulerConfig.ActionParams -->
<!-- source: internal/chaos/inprocess/chaos.go -- DispatchManualTrigger, chaosSchedulerLoop -->
<!-- source: internal/chaos/web/dashboard.go -- Dashboard.ApplyControl -->

`ToolProvider` (`ServerName()`, `Tools()`, `CallTool()`) is what lets both MCP
servers share one JSON-RPC layer instead of duplicating the HTTP and JSON-RPC
plumbing. The handler takes a `ToolProvider` value, not a factory: it has no
external caller other than the streamable path, and the chaos tools need no
per-request state. The streamable path keeps using the server struct directly.

`--mcp` requires `--web`. The MCP tools read `DashboardState`, which the web
dashboard owns. A standalone state would duplicate the tracking, so the flag
combination is refused with a named error rather than starting a server that
reports nothing.

Every request needs a bearer token, on loopback too. `--mcp-token <token>` sets
it, then `ze.chaos.mcp.token`. With neither, the orchestrator makes a random
token and prints it on stderr with the header to send. A token the operator
supplied is not printed. The same token is the `secret` of the `mcp` block that
`--ze-mcp` writes in Ze's generated config.
<!-- source: internal/chaos/orchestrator/cli.go -- resolveMCPToken -->
<!-- source: internal/chaos/scenario/config.go -- GenerateConfig -->

### Watchdog Consumer

The Watchdog is a `report.Consumer` that detects anomalies in the event stream and prints structured `PROBLEM:` lines to stderr. It tracks four stateful anomalies (peer-stuck-down, route-plateau, route-regression, convergence-stall) and four instant anomalies (error, dropped-events, extra-routes, property-violation). Output is rate-limited per (anomaly-type, peer-index).

Implementation: `internal/chaos/watchdog/watchdog.go`.
<!-- source: internal/chaos/watchdog/watchdog.go -- anomaly detection and rate limiting -->

Three properties are load-bearing:

- The watchdog is always on. The `PROBLEM:` lines are useful with no MCP
  server attached, and the detector costs nothing while no anomaly fires.
- Route regression is detected on `EventRouteWithdrawn`, against a high-water
  mark. The receive counter increments monotonically, so a check on
  `EventRouteReceived` can never fire: it was dead code until the high-water
  mark moved it to the withdraw event.
- The problem list is capped at 10000. A long chaos run produces thousands of
  problems, and an uncapped list is a memory leak.

The rate-limit key is the pair (anomaly type, peer index), so the same anomaly
on two peers prints twice.

### Per-Family Convergence

The convergence tracker (`internal/chaos/validation/convergence.go`) supports per-family latency breakdown alongside the aggregate stats. When `RecordAnnounce` receives a family parameter, resolved latencies are stored per-family. `StatsByFamily()` returns independent min/max/avg/p99 per family.

### In-Process Wire Faults, Online StateChecker, and Swarm Fuzzing

In `--in-process` mode, `mocknet.NewFaultConn` wraps mocknet connection pairs with seeded read/write fragmentation (default chunk bound 19 bytes to split BGP headers), virtual-clock asymmetric blackholes, and mid-frame resets. `inprocess.StateChecker` samples every peer's `FSMHistory()` (`internal/component/bgp/reactor/peer_history.go`) on every virtual tick and at settle to assert RFC 4271 Section 8.2.2 transition legality, non-zero `RemoteRouterID`, RFC 4271 Section 4.2 negotiated hold/keepalive bounds, monotonic lifetime counters, live `bgp-rib` status, post-teardown `reactor.ReadPoolInUse()` leak checks, and an FNV-64a checkpoint hash. `internal/chaos/fuzz` drives multi-seed parallel swarm sweeps (`--workers`, `--time-budget`, `--shrink`, `--check-determinism`) through `./le chaos fuzz`, varying topology, unicast/multicast families, Graceful Restart negotiation, protocol/v2 action subsets, and stream fault rates per seed and minimizing failing profiles and event traces on failure.

An in-process run publishes no GTSM kernel state: `Run` calls `Reactor.KeepGTSMFromKernel` before it starts the reactor. Its peers are not peers of the host, and the first publication of a process also withdraws the GTSM routes and rules of a Ze that runs on the same machine ([GTSM](gtsm.md#entry-point-and-data-plane-registration)).
<!-- source: internal/chaos/inprocess/runner.go -- Run -->
<!-- test: internal/chaos/inprocess/gtsm_kernel_test.go TestInProcessRunPublishesNoGTSMState -->
<!-- source: internal/chaos/mocknet/fault_conn.go -- StreamFaultConfig, FaultConn, NewFaultConn -->
<!-- source: internal/chaos/inprocess/state_checker.go -- StateChecker, IsLegalFSMTransition, ValidateNegotiatedTimers, CheckReadPoolLeaks -->
<!-- source: internal/component/bgp/reactor/peer_history.go -- Peer.FSMHistory -->
<!-- source: internal/component/bgp/reactor/session.go -- ReadPoolInUse -->
<!-- source: internal/chaos/fuzz/swarm.go -- SwarmProfile -->
<!-- source: internal/chaos/fuzz/shrink.go -- MinimizeProfile, ShrinkFailure -->
<!-- source: internal/chaos/fuzz/runner.go -- Run, CLIRun -->
<!-- source: internal/chaos/web/dashboard.go -- Dashboard implementation -->
<!-- source: internal/chaos/web/state.go -- state management -->
<!-- source: internal/chaos/web/handlers_test.go -- handler tests -->
