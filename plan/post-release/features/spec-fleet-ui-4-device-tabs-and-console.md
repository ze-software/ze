# Spec: fleet-ui-4 -- Device Tabs and the Per-Device Console

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | web, fleet |
| Priority | P3 |
| Subsystem | fleet |
| Release reason | Adds a capability absent from the supported release; existing supported behavior and its obligations remain required. |
| RFC gaps | - |
| Depends | spec-fleet-ui-2-estate-tree-and-device-tables (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`), spec-fleet-9-device-command-relay (closed 2026-12-31; documented in `docs/architecture/fleet-config.md`), spec-fleet-ui-9-tasks-notifications-and-alarm-pages (closed 2027-01-01; documented in `docs/architecture/fleet-interface.md`, package 9a alone), spec-fleet-4-inventory-health (closed 2026-11-26; documented in `docs/architecture/fleet-config.md`, "Inventory and health reporting"), spec-fleet-8-metric-history (closed 2026-11-27; documented in `docs/architecture/fleet-config.md`, "Device metric sampling and hub-side history") |
| Phase | 4/9 of plan/post-release/features/spec-fleet-ui-0-umbrella.md |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

**Re-read after compaction:** this file, `spec-fleet-ui-0-umbrella.md`,
`docs/architecture/fleet-config.md` (`spec-fleet-9-device-command-relay`, closed 2026-12-31),
`docs/architecture/web-workbench-pages.md`.

## Task

Let an operator inspect and operate one device from the hub, without knowing
its address and without the device being reachable from the operator's network.
This spec makes the device tabs functional. Every one of them shows live state
that only the device holds, fetched through the command relay of `fleet-9`.

The tabs of a device, in order:

| Tab | Purpose | Source |
|-----|---------|--------|
| Dashboard | The device at a glance | `fleet-ui-3`, hub-held state |
| Console | A command line on the device, in the browser | This spec, relay |
| System | What the device is: hardware, software, resources, health | This spec, hub-held inventory plus relay |
| Interfaces | Interfaces with their live state and counters | This spec, relay |
| Routing | BGP peers and routing protocol state | This spec, relay |
| Config | The device's configuration, its history and its diff | `fleet-ui-6`, hub-held |
| Logs | Recent log lines, warnings and errors of the device | This spec, relay |
| Tasks | Tasks that targeted this device | `fleet-ui-9`, hub-held |
| Alarms | The authorized device alarm list | Fleet UI-9 |

### How a relayed tab works

1. The tab's handler holds a fixed list of read-only commands, written in the handler, never taken from the browser.
2. It runs each through the relay dispatcher bound to the device, asking for the JSON answer.
3. It renders the answers with the shared table, key and value and usage bar components.
4. Each section of a tab is its own fragment with its own state, so one slow or refused command does not blank the tab.
5. A section reads when the tab opens and when the operator presses Refresh. Some read again every five minutes while the tab is visible, and the Interfaces figures and states move from one stream. "Relay slots and refreshes" gives each tab's requests. All of it stops when the tab is left.

The relay dispatcher has the same type as the dispatcher the workbench pages
use. Where an existing workbench page builder reads only through its
dispatcher, the device tab reuses that builder with the relay dispatcher in its
place. Where a builder reads the local daemon directly (the interface backend,
the applied firewall state, the process memory), it cannot be reused, and the
tab is built here over commands.

### System tab

| Section | Rows | Source |
|---------|------|--------|
| Identity | Name, model, serial number, software version, build, kernel, uptime, system time and its offset from the hub's | Inventory (`fleet-4`); time through the relay |
| Hardware | Processor, memory, network interfaces, storage with health summary, temperature | Inventory |
| Resources | CPU, memory, storage and load as usage bars with figures | Relay, read again every five minutes and on Refresh |
| Health | One row per component: name, state word, detail | Fleet-4's retained health report and receipt time |
| Labels and group | Tags, editable by an operator allowed to edit; the configuration group | Registry |
| Management | Management address, link to the device's own interface when an address is configured, connected since, relay profile granted | Registry |

### Interfaces tab

One table: name, type, administrative state, link state, addresses, speed,
MTU, traffic in and out as rates, errors and drops. The row's side panel shows
the full counters and a traffic and drop chart from the hub's history. The
administrative state, the link state and the traffic, error and drop figures
move every second, from one relayed `monitor interface rate`; the rest is read
again every five minutes and on Refresh. A state or a figure that no longer
moves shows its time. An older device repeats its last figures without a word;
for such a device the tab says that it cannot report when its figures stop
moving. Row actions are the device's registered related tools for an interface
(counters detail, ping from the interface), run through the relay and shown in
an overlay that leaves the table in place.

### Interface history after the first release

Collect independently of browser sessions. Extend Fleet-8's negotiated sample report with an optional bounded interface block only when both peers advertise support. Record interface identity, transmitted and received octets (`rx-octets`, `tx-octets`), transmitted and received packet drops (`rx-dropped`, `tx-dropped`), device observation time and counter-generation identity. A first observation establishes a baseline. Consecutive observations from the same generation yield traffic rates in bits per second and drop rates in packets per second (alongside drop deltas); a reset, rename, disconnect, missing interval or counter decrease on any counter starts a new baseline and leaves a gap. Unsupported peers continue to send their existing whole-device totals.

Admit at most 64 explicitly selected interfaces per device, at most one report per normal sample interval, and at most seven days. Reject a configuration that selects more interfaces than the limit and identify the device. Use the history store's charged byte budget, an independent interface allocation ceiling per device and across the hub, and the existing history checkpoint. Reserve the first-release device series budget first. Evict the oldest interface buckets under pressure, report the shortened coverage, and reject a new series if even its minimum state cannot fit. Bound names and encoded frames before allocation. Device removal drops its interface series; a new interface generation never inherits its predecessor's counters.

The hub's registered per-interface series command authorizes the device before looking up the interface, restricts range and output count, and returns source timestamps, gaps and units for both octet traffic and packet drops. The tab passes the caller and interface selector through the same operation. Test retained history after restart with two interfaces whose traffic and drop rates differ and the tab closed during collection.

### Routing tab

A row of sub-tabs, one per protocol the device runs, with BGP first.

| Sub-tab | Table |
|---------|-------|
| BGP peers | Peer, group, remote AS, state word, up or down since, prefixes received and sent, last error. Side panel: negotiated capabilities, families, counters, state history. Row actions: the registered related tools for a peer |
| BGP summary | Per family: peers established, routes, best routes |
| Other protocols | One sub-tab per protocol the device answers for, each a table of adjacencies or neighbours with their state |

A sub-tab is shown only when the device answers its command. A protocol the
device does not run has no sub-tab, rather than an empty one.

### Logs tab

Three sub-tabs: Recent, Warnings, Errors. Each is a table of time, level,
source and message, newest first, bounded to the last 500 lines, with the
umbrella's query bar filtering by text, level and source. Recent follows the
device's log while the tab is open, through a relayed stream, with a pause
control.

### Console tab

The existing web command line, with the relay dispatcher in place of the local
one. The header above the terminal names the device, the hub user, and the
profile the device grants to relayed commands.

| Rule | Detail |
|------|--------|
| Operational commands | Typed commands run on the device through the relay, with completion and help answered by the device, so they match its version |
| Authorization | The hub checks the hub user's rights to use the console on this device; the device then applies the profile its own configuration grants to relayed commands (`fleet-9`) |
| Refusal | A device that grants no relay profile refuses, and the terminal shows the device's refusal word for word, including the configuration line that grants it |
| Configuration mode | Not offered. The device's configuration is written by the hub (`fleet-6`), so the console says so and links to the Config tab |
| Streaming commands | `monitor` commands stream through the relay until the operator stops them or leaves the tab, or a bound of the relay ends them |
| Audit | Every command is audited on the hub with the hub user and on the device with the hub user's name as carried by the relay |
| Session | Closing the tab or losing the device ends the session; nothing keeps running on the device beyond what `fleet-9` AC-7 and AC-20 permit |
| Offline device | The offline state, with the last-seen time. No terminal is shown |

### States particular to device tabs

| Condition | What the section shows |
|-----------|------------------------|
| Device offline | The umbrella's offline state. Sections fed by hub-held inventory still show, marked with the time they were reported |
| Relay not granted on the device | The device's refusal and the line that grants it |
| The device does not know the command (older or differently built software) | "This device's software does not answer this view", with its version |
| The command exceeds its deadline | "The device did not answer within N seconds", with a retry |
| The operator's profile on the hub does not allow it | The unauthorized state |
| The device's or the hub's relay slots are all taken | "The device is busy with other relayed commands", with the relay's own refusal. A section that already had an answer keeps it, marked with its time |
| The device answers, but not one figure | "Not reported" in that figure's place, never 0 and never a state word |
| The part behind the section is not registered on this hub, or answers an error | `fleet-ui-2`'s not-available state of that part, or its error text |

### Key design decisions

| Decision | Detail |
|----------|--------|
| Tabs render command answers, not the device's own pages | One authorization and audit path, no markup from another software version rendered inside the hub's page, and no second session |
| Commands are fixed in the handler | The browser sends a tab and a device name. Only the Console tab carries typed text, through the command line path. Two values outside it come from the browser and enter a command: the ping destination and the ping source. The hub parses each as an IP address, by one function, before it builds the fixed command |
| Every fixed command exists in the shipped tree | A command that was retired reads as a protocol the device does not run, so its sub-tab would vanish without a word. `TestDeviceTabCommandsResolve` resolves each declared command in the tree of the build and fails on one that is not there |
| Text from a device is text | A device can be compromised, and a log line can hold what a stranger sent. No answer of a device is ever markup, a script or a terminal control on the hub's page (AC-26) |
| Sub-tabs follow what the device answers | The hub does not assume the device's build |
| Device tabs are registered | A feature adds a device tab or a routing sub-tab by registration, so a protocol's page is owned by that protocol, and `fleet-ui-2`'s registry walk reaches it |
| A link to the device's own interface stays | Offered in the object header when an address is configured, for what the tabs do not cover |
| One path to a device | Every device answer comes through `fleet-9`'s dispatcher bound to one device, or its `monitor fleet command`. This spec opens no connection and adds no relay verb |
| This spec builds `DeviceViewPart` and `RelayGrantPart` | `fleet-ui-2` names both and shows "not available" without them. `fleet-9` creates no web code, so the parts are built here over its commands |
| A figure that can be missing is a `Fact` | `fleet-ui-2`'s one type for a value that knows its origin. A page draws it through a `Shown`, so no cell can print it without asking whether it is given |

### Dependencies and readiness

| Dependency | State |
|------------|-------|
| Relay dispatcher bound to a device, with streaming, deadline and cancellation | Planned by Fleet-9 (WP8 finite, WP9 and WP10 monitors, WP12d completion and help on the device, which comes after its WP12a, WP12b and WP12c); enforce its request identity and admission bounds |
| The device's `show` commands with JSON answers | Available on the device, except the additions of "What the device answers"; their reach through the relay depends on `fleet-9` |
| The web command line and its terminal component | Available |
| `StandingRight` in `internal/component/aaa`, and the question whether a login is still valid | Planned by Fleet UI-9, package 9a, which waits for nothing. Packages 2 and 7a wait for it. No other package of Fleet UI-9 is needed |
| Hub-held inventory | Available from Fleet-4 (closed 2026-11-26); use its timestamped report through `InventoryHealthPart` (`fleet-ui-2` 5b) |
| Registered related tools | Available for the workbench; their use through the relay is specified here |
| Parts, viewer, live-estate test server | Planned by Fleet UI-2 (1a to 1e, 2c, 2d, 2l, 3, 4, 5b, 10) |
| `Fact`, `Shown`, the one component that draws a missing value, `Console` without an account, and the registry walk | Planned by Fleet UI-2: 1a takes the account out of `Console`, 2i gives `Fact` and `Shown`, 2j the component and the walk, and 2m empties the walk's list of open parts |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A connected device granting a relay profile | Each relayed tab shows the device's live state, matching what the same commands show at the device's own command line | Values may differ by one refresh interval, which "Relay slots and refreshes" gives for each tab. Each section shows the time of its answer |
| AC-2 | A device reachable only through its managed connection | Every tab works | None: this is the reason the relay exists |
| AC-3 | A device that grants no relay profile | Every relayed section shows the device's refusal with the granting line; hub-held sections still show | None |
| AC-4 | One command of a tab fails or is unknown to the device | Its section shows the matching state; the other sections render | None |
| AC-5 | A command typed in the Console tab | It runs on that device, its output appears in the terminal, and it is audited on both sides with the hub user's name | Configuration mode is refused with a link to the Config tab, because the console routes operational commands and the Config tab owns hub-side edits |
| AC-6 | The operator leaves a tab | Its refresh timers and relayed streams stop | None |
| AC-7 | An offline device | Relayed sections show the offline state with the last-seen time; the Console shows no terminal | Hub-held inventory remains shown, marked with its age |
| AC-9 | Two selected interfaces have different traffic and drop rates (`rx-octets`, `tx-octets`, `rx-dropped`, `tx-dropped`) while the panel is closed. Reopen after a hub restart. | The panel matches the authorized per-interface query for each interface. It returns retained points with distinct octet and drop rates, a gap after a counter reset, and no samples from any other interface. | An unsupported peer or evicted interval shows its actual coverage. |
| AC-10 | Add a 65th selected interface or fill the charged byte budget | The invalid selection is refused. Under byte pressure the hub stays within both interface budgets; a shortened series reports its coverage and the whole-device history survives. | None. |
| AC-11 | A figure the device did not measure or an older device does not send: an interface rate with no earlier reading or across a counter decrease, unread counters, no link speed, an unread administrative state, no CPU figure, no per-family rows | The page shows "Not reported" in that place and sorts the row apart from every measured value. A measured zero shows as zero | None |
| AC-12 | A `monitor` command typed in the Console | Its first output is on the page while it still runs. Stop, leaving the tab or closing the browser cancels it on the device, and another operator's monitor on the same device keeps running | A command that ignores its cancellation, as `fleet-9` AC-20 states |
| AC-13 | During a console monitor, a log follow or an interface monitor, the operator signs out, loses the web login service, or loses sight of the device or the class right on it in the hub's configuration; or the operator's account is a local account of the hub and is removed or has its password or profiles changed; or the session reaches its 24 hours | The stream ends within 2 seconds, the device operation is cancelled, and the page says why. The next request is refused | Output already on the page stays until the operator leaves it. An account that a RADIUS or TACACS+ server holds, when it is removed or changed on that server: no server tells the hub, so its login lasts to the session's own end, 24 hours at most. A console monitor of that account still ends after the relay's five minutes. A log follow or an interface monitor opens again, and each opening is authorized afresh, so a TACACS+ server that now refuses the command ends it there |
| AC-14 | Two operators use the same device at once; a request reaches the source with no account | Each command runs and is audited under the account of the request that carried it. A request with no viewer or an empty account is refused before any device is asked | None |
| AC-15 | An operator with the `read` right and no `console` right; a state-changing line sent in Read mode | The tabs work and the Console shows the unauthorized state with no terminal. The state-changing line is refused by the device and runs only after the operator chooses Operate, which is offered only with the `operate` right | None: Ze never repeats a refused line in a stronger class by itself |
| AC-16 | A line that holds a secret, typed in the Console | On the page it appears in that terminal alone. No URL, web access log, hub log, audit entry, store key or browser storage holds the line or its output | What every command typed on a Ze router does, on the hub and again on the device, where its administrator configured such a server: the authorization server receives the line as typed, because it judges the whole line, and the accounting server receives it with the word after a credential keyword masked. No server receives the output |
| AC-17 | All relay slots of the device are taken; a section's refresh is due while its last request is unanswered; two streams from the web are open to one device | The section shows the busy state over its last answer and asks again at its next interval. No second request of the same section starts. A third web stream to that device is refused as busy, naming the kind, the start time and the account of the two that run, and never their command line. An Interfaces tab with no free stream reads its figures instead | None |
| AC-18 | A finite answer over 64 KiB, a stream that reaches the relay's 4 MiB or five minutes, a browser left on a busy monitor | The finite answer is cut and marked. The stream ends, naming the bound. The terminal keeps at most its newest 2,000 lines and 1 MiB, and says that older output was dropped | None |
| AC-19 | The default `ze` build, and a `ze` hub with no interface selection | The binary holds no package of the fleet interface. A hub with no selection advertises none, stores no interface series and sends the same bytes as before | None |
| AC-20 | An older device on a new hub, and a new device on an older hub | Reports keep the 8 KiB, 15-figure form and are accepted. The panel says that this device reports no interface history | None |
| AC-21 | A line is logged on the device while Recent is open | It appears with no reload. Pause holds the table still and Resume shows the newest lines. Lines that rotated out before the device read them are counted in a visible row | Lines the device's own log level drops |
| AC-22 | A device is removed from the hub's configuration, and a device of the same name is declared later | Its interface series are gone from memory and from the store, also after a restart, and the new device starts with no points | None |
| AC-23 | `DeviceViewPart`, `RelayGrantPart` or `InterfaceHistoryPart` is not registered, or answers an error | Every tab, sub-tab, section, panel and fragment of this spec is reached by `fleet-ui-2`'s registry walk. Each place that part fills shows its not-available state, or its error text, and nothing vanishes or reads as a dash, 0 or an empty list | None: no exemption row is added to the walk |
| AC-24 | A device tab stays open and visible for hours; the same with its browser tab hidden; Refresh is pressed; the hub publishes events | Each tab sends no more relayed requests than the table of "Relay slots and refreshes" gives, and never more than 24 an hour by itself, with one audit entry for each on each side. A hidden browser tab starts none, and no event of the hub starts one. Refresh sends the opening's requests once. The Interfaces figures and the link and administrative states move every second from one stream | A stream already open when the browser tab is hidden runs to its own end, five minutes at most. What the operator sends by hand is not limited |
| AC-25 | An interface of the device goes down, or is set down, while its Interfaces tab is open and visible | The row shows the new state from the next sample, which the device takes every second. Where no live state comes (no free stream, a stream past its 4 MiB, an older device, a data plane that stopped answering), the state stands with the time it was read and never looks current. Refresh reads it again | An interface whose counters the device did not read keeps the state of the last read, with its time. The traffic, error and drop figures of an older device whose data plane stopped answering: it repeats its last figures, which nothing tells from new ones, so its figures can look live. Its rows carry no `rates-measured`, and for such a device the tab says that it cannot report when its figures stop moving |
| AC-26 | A device answers hostile text: markup, a script, a control character or a terminal escape sequence, in an interface or peer name, a description, a log line, a command's output or a refusal | Every page, header, panel, overlay and terminal shows it as text, in the rows the server draws and in the rows the script draws from a stream. No element, attribute or script comes from it. No control character is left: C0, DEL and C1 (U+0080 to U+009F) are removed. Colour and cursor sequences (CSI) and title and link sequences (OSC, ended by BEL or by ESC and a backslash) are removed whole, their body included, also when two chunks split one. A name used in an address or a tool request stays one encoded value | A tab and a line break in a command's output, which lay it out. A carriage return there becomes a line break. The text of an unfinished sequence, or of another kind of sequence, stays as plain text without its escape character |

### Moved in (owner ruling 2026-11-23)

Thomas ruled (voice-transcribed answer "1 b") that the fleet features of the
first release are reached through commands on every command surface, and that
their web pages and views come after the first release (`ai/META-DECISIONS.md`,
"Goal and scope"). The device detail view that
`spec-fleet-4-inventory-health` named (its AC-12,
"device detail page with full inventory/health") is this spec's System tab;
`fleet-4` keeps `show fleet device inventory | limit name <name>` and
`show fleet device health | limit name <name>`.

| AC ID | From | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|------|-------------------|-------------------|-----------------------------|
| AC-8 | `fleet-4` AC-12, its device detail half | A device whose inventory and health `fleet-4` holds, on a real build with the inventory-health part registered (`spec-fleet-ui-2-estate-tree-and-device-tables` (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`) AC-17) | The System tab's Identity and Hardware sections show the reported inventory (processor count and model, network interfaces and drivers, total memory, storage count and size) and the Health section one row per reported component with its state word, each equal to what `show fleet device inventory \| limit name <name>` and `show fleet device health \| limit name <name>` answer; a device that has not reported shows not reported | An offline device's hub-held sections stay shown, marked with the time they were reported |

The inventory report holds no kernel, no build and no temperature, and its
storage entry has no health summary (`pkg/fleet/report.go`, `InventoryReport`).
The Task names those rows. The System tab reads the kernel, the build, the
temperature and the storage health through the relay (`show version`,
`show host | get kernel`, `show host | get thermal`, `show host | get storage`)
and shows each as its own relayed row, so an offline device shows the reported
facts and "Not reported" for these.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - a tab reads commands through a dispatcher, never a back end's package
  → Constraint: the System tab's hub-held sections read `fleet-4`'s commands through the inventory-health part of `fleet-ui-2`.
- [ ] `docs/architecture/web-workbench-pages.md` - the workbench page builders a relayed tab may reuse
- [ ] `docs/architecture/fleet-interface.md` - device tabs, fragments, routes and the source seam
  → Constraint: a source answers facts and the package derives the words.
- [ ] `docs/architecture/fleet-interface-history.md` - the decision on per-interface history
  → Constraint: collection never depends on an open page, and a gap is shown as a gap.
- [ ] `docs/architecture/fleet-config.md` - the managed session, sample reports and the hub's history store
- [ ] `docs/architecture/web-interface.md` - sessions, the mutation wrap and streams

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/web/fleetui/source.go` - `Source` is the union of six interfaces, `DeviceViewSource` among them; `fleet-ui-2` splits it into parts, `DeviceViewPart` and `InventoryHealthPart` among them.
- [ ] `internal/component/web/fleetui/source_views.go` - the finite device answers and their bounds. `Console` takes the user as an argument, so a caller can name another account; `fleet-ui-2` removes it. Interface figures are plain numbers, so a missing one reads as 0.
- [ ] `internal/component/web/fleetui/handler_device_console.go` - one POST for each command, 512 characters at most, `configure` refused.
- [ ] `internal/component/web/fleetui/handler_device_routing.go` - `askRouting` asks every protocol on each request.
- [ ] `internal/component/web/fleetui/assets/fleet-terminal.js` - one request at a time, history of 100 lines in page memory, scrollback without a bound.
- [ ] `internal/component/web/webroute.go` - `RouteDeps` carries the dispatcher, the authorizer, the editor manager and the recorder, and no streaming dispatcher.
- [ ] `internal/component/web/auth.go` - `AuthMiddlewareWithAudit` validates the session once, at the start of a request.
- [ ] `internal/component/web/cli_stream.go` - the bounded streamed POST of the local command line.
- [ ] `internal/component/lg/auth.go` - `callerSessionStillValid` ends a looking glass stream whose caller lost access.
- [ ] `internal/component/iface/iface.go` - `InterfaceInfo.AdminState` is left out of the JSON answer, and no field holds the link speed. `Stats` is nil when it was not read.
- [ ] `internal/component/iface/rate.go` - an interface with no earlier reading is published with rates of 0, and `rateDelta` answers 0 when a counter decreased. `rx-bps` and `tx-bps` are octets per second. A failed listing leaves the old rates in place, and every reader repeats them: the two rate commands, the workbench's interface pages and the traffic service.
- [ ] `internal/component/host/fleet_samples_linux.go` - `FleetSampler` keeps one CPU baseline, shared by the hub samples of `show fleet source host`.
- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - `ribSummary` counts routes over every family. `PeerRIB.FamilyLen` and `selectedTableStatus` can count one.
- [ ] `internal/core/slogutil/ring.go` - `LogRing` gives each entry a sequence, and its one append callback belongs to the syslog sender.
- [ ] `internal/component/managed/sample.go`, `internal/component/managed/hub/fleet_report.go`, `internal/component/managed/hub/managed_history.go` - the sample report, its receiver and the history store.

## Existing Mechanisms

| Mechanism | Owner | Current behavior | Design |
|---|---|---|---|
| Device inventory | `internal/component/web/fleetui/handler_device_system.go`, `hardwareSection`; Fleet UI-2 `InventoryHealthPart` | The current `hardwareSection` calls the relayed `DeviceSystem` operation. | Hub-held reports come from the part, with their timestamps, when the live relay is unavailable. |
| Device relay | Fleet-9: the dispatcher bound to one device (WP8), `monitor fleet command` (WP9), completion and help (WP12d), its class check `AuthorizeFleetRelayClass` (WP8) | Planned there: visibility, class, slots, bounds, deadline, cancel and audit | The one path to a device. The deviceview package calls it with the viewer's identity and adds no verb, bound or audit of its own. |
| Parts and viewer | Fleet UI-2: `source_parts.go`, `MustRegister<Part>Part`, the viewer in the request's context | Planned there | Register `DeviceViewPart`, `RelayGrantPart` and a new `InterfaceHistoryPart`. The viewer gains the streaming dispatcher and the session check. |
| Values that may be missing | Fleet UI-2: `Fact` in `fact.go`, `Shown`, `component_unavailable.templ` | Planned there: given, none, not reported, not available and failed; the join alone sets the last two | Every interface, peer, family, grant and resource value a device can leave out is a `Fact`. The interface name and the other keys of a row are the page's `Own` text, as for any table whose one part has answered. |
| Proof that no place lies about an absent part | Fleet UI-2: `TestEveryAbsentPartRendersNotAvailable`, which reads the registries | Planned there: every registered page, tab, card and fragment, with each part absent and then failing | Every tab, sub-tab and fragment of this spec is registered, so the walk reaches it. The sample gives each new column and count a value on at least one device, because the walk fails a place that is never filled. |
| Console | `internal/component/web/fleetui/handler_device_console.go`, `newConsoleHandler`; `source_views.go`, `DeviceViewSource` | A POST waits for one completed command answer. | Preserve finite answers and add a cancellable streaming operation for monitors through the authorized device relay. |
| Streamed response | `internal/component/web/cli_stream.go` | One POST streams one local command with a byte cap, a write deadline, and cancel when a write fails | The fleet stream follows the same form over the relay, and adds the repeated session check. |
| Session check during a stream | `internal/component/lg/auth.go`, `callerSessionStillValid`; `internal/component/aaa/httpsession/store.go`, `Validate` | The looking glass checks its open streams. The web interface checks a request once | Fleet UI-9 9a gives the same answer in the web package, and a fleet stream asks it for the session that opened it. |
| Right to a command during a stream | Fleet UI-9 9a: `StandingRight` in `internal/component/aaa` | Planned there: it asks the authorizer when made, after a login or settings change and every five minutes, and writes no accounting record | A device stream holds one for the command that carries it. This spec builds no second one. |
| Authorization and accounting of a typed command | `internal/component/plugin/dispatch/command.go`, `BeginAccounting`; `internal/component/config/mask.go`, `DisplayCommand` | The authorizer receives the line as typed and the accountant receives it masked | A console line takes this path unchanged on the hub (AC-16). |
| Cleaning of command output | `internal/component/web/handler_tools.go`, `normalizeOutput` over `stripC0Controls` and `ansiStrip` | It removes control characters first and escape sequences second. The BEL that ends an OSC is then gone before the sequence is looked for, so the body stays as text. C1 characters stay, and so does a carriage return | Sequences go first, then control characters, C1 included. The deviceview package uses this one cleaning for every text of a device (AC-26), and the workbench's callers gain it. |
| History queries | `pkg/fleet/sample.go` (`SampleReport`, `SampleReportBodyMax`, `SourceSnapshot`), `internal/component/iface/fleet_samples.go` (`fleetSampleTracker`, `show fleet source iface`), `internal/component/managed/hub/fleet_sample_sources.go` (`FleetSampleCollector`), `internal/component/managed/sample.go` (`sessionSampler`), `internal/component/managed/hub/managed_history.go` (`ManagedHistoryStore`), `internal/component/managed/cmd_history.go` (`show fleet sample latest/series/storage`), and `fleetui.HistorySource.DeviceSeries` | Collects 15 whole-device scalar figures (8 KiB `SampleReport` ceiling, hub UTC receipt time) and queries whole-device traffic by device and figure. | Extend the report, the collector, the sampler and the store with an optional negotiated per-interface block, separate per-interface storage and a query, while preserving the whole-device series and budgets. |
| Device registry answer | `internal/component/managed/cmd_devices.go`, `show fleet device` | One row per device with its registry facts | Fleet-9 WP2 adds `relay-grant` and `relay-profile` to each row. `RelayGrantPart` reads them; this spec adds no field. |
| Log ring | `internal/core/slogutil/ring.go`, `LogRing`; `internal/plugins/log/cmd/handlers.go`, `show log recent` | Bounded entries, each with a sequence. No command follows them | Add a bounded read after a sequence and the command `monitor log` over it. The append callback stays the syslog sender's. |
| Chart and terminal | `internal/component/web/fleetui/handler_chart.go`, `assets/fleet-chart.js`, `assets/fleet-terminal.js` | Charts read device or estate series and the terminal appends one response fragment per POST. | Add the authorized per-interface query and a cancellable monitor stream while preserving finite output. |
| Related tools | `internal/component/web/handler_tools.go`, `lookupRelatedTool`; `ze:related` in `internal/component/bgp/yang/ze-bgp-conf.yang` | The workbench resolves a tool identifier on the hub and runs it locally. The peer tools are declared there; no interface tool is | The device tabs send an identifier in the same way. The peer tools come from the same declarations, and the two interface tools are registered with the device view. The workbench asks only when a declaration carries a question, which the flush does not; the device view asks for every operate tool. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | The pages read registered commands under the caller's identity. The two new commands reach every interface. |
| `docs/architecture/fleet-interface-history.md` | Query and retention | the design page of the feature | "The hub retains interface observations independently of page visits." | agrees | The hub collects what its configuration selects. AC-9 closes the panel during collection and crosses a restart. |
| `docs/architecture/fleet-interface-history.md` | Design decisions | the design page of the feature | "Add bounded per-interface history in the post-release design" | agrees | One series per selected interface, never the device total in its place, bounded by AC-10. |
| `docs/architecture/fleet-interface.md` | Device tabs | the design page of the pages | "An interface row has no traffic chart" | departs | The post-release panel adds an interface-keyed chart and negotiated peer detail. The console also streams monitor output and can cancel it. The timer that section describes becomes five minutes and runs only while the page is visible, and the moving interface figures come from a stream. |
| `docs/architecture/fleet-interface.md` | The data source seam | the design page of the pages | "one console command" | departs | The seam gains a streamed operation beside the finite one, and an interface history part. |
| `docs/architecture/fleet-interface.md` | Components | the design page of the pages | "appends the `TerminalEntry` fragment" | departs | A running entry receives bounded chunks and then its end state. A finite command still appends one entry. |
| `docs/architecture/fleet-interface.md` | Fragments | the design page of the pages | "The JSON of one chart card" | departs | A second chart fragment answers one authorized device, one interface and one time range. |
| `docs/architecture/fleet-interface.md` | Routes | the design page of the pages | "One Console command of a device, under the mutation wrap" | departs | The same wrapped POST may answer a stream. Completion and the tool runs are POST routes of their own, under the same wrap. |
| `docs/architecture/fleet-interface.md` | Fragments | the design page of the pages | "The toast of a related tool run from a row: nothing runs" | departs | A row tool now runs on the device. A run can change state, so the GET fragment `device-tool` goes away and the wrapped POST route takes its place. Its result opens in an overlay. |
| `docs/architecture/aaa-tacacs.md` | Accounting hangs off one dispatch point | derived from the accounting of dispatched commands | "Every dispatched command, from SSH exec, the interactive TUI, the local CLI and the API, is accounted before lookup and authorization." | agrees | A console line is dispatched on the hub once and accounted there as any typed command. The repeated checks of an open stream ask the authorizer through `StandingRight` and write no record. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | derived from the accounting of dispatched commands | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | The streams use the installed chain and its server states, and add no server handling of their own. |
| `docs/architecture/fleet-interface.md` | A source answers facts, the package derives | the design page of the pages | "A source answers facts only" | agrees | The parts answer values, whether each was reported, and typed failures. The package writes the words. |
| `docs/architecture/fleet-interface.md` | Design decisions | the design page of the pages | "The proposed alarm defaults apply together." | agrees | The tabs open no alarm. A missing grant stays visible while the device is offline. |
| `docs/architecture/fleet-interface.md` | Design decisions | the design page of the pages | "End the old occurrence. Show a new alarm only if fresh samples qualify." | agrees | Relayed resource figures feed no alarm. |
| `docs/architecture/fleet-interface.md` | Design decisions | the design page of the pages | "When a critical alarm becomes visible again after its cause clears" | agrees | The tabs raise no toast for an alarm. |
| `docs/architecture/fleet-interface.md` | Design decisions | the design page of the pages | "Leave unstarted devices on their prior version" | agrees | The tabs start no rollout. |
| `docs/architecture/fleet-interface.md` | Design decisions | the design page of the pages | "Add the device Alarms tab" | agrees | The tab order keeps Alarms, which Fleet UI-9 fills. |
| `docs/architecture/fleet-interface.md` | Design decisions | the design page of the pages | "Do not build the fleet interface in ze by default" | agrees | Every package of the interface links behind `ze_fleet_ui`. AC-19 checks the default `ze`. |
| `docs/architecture/fleet-config.md` | RPCs | the design page of `pkg/fleet` | "All RPCs are scoped to that name implicitly." | agrees | Capability, selection and observations belong to the authenticated session. No payload names a device. |
| `docs/architecture/fleet-config.md` | RPCs | the design page of `pkg/fleet` | "Compact JSON `SampleReport` (max 8 KiB, `schema-version: 1`, optional diagnostic `device-time`, up to 16 registered finite scalar readings)" | departs | A session on which both sides agreed may add the interface block, under a ceiling of 32 KiB. Any other session keeps the 8 KiB form. |
| `docs/architecture/fleet-config.md` | Device metric sampling and hub-side history | the design page of the history store | "the hub's history store is bounded to this fixed sample set." | departs | The store gains per-interface series under their own two budgets, which give way to the whole-device series. |
| `docs/architecture/fleet-config.md` | Design decisions | the design page of `pkg/fleet` | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | Samples and relayed work use open sessions, which that reload keeps. |
| `docs/architecture/fleet-config.md` | Design decisions | the design page of `pkg/fleet` | "An authorized operator can commit the first or a later version of a declared device’s configuration while it is offline" | agrees | Offline edits stay in the Config tab. The console offers no configuration mode. |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived from the managed YANG and loader | "After the configured offline grace period from declaration" | agrees | This design changes no alarm. |
| `docs/architecture/doctor-and-health-checks.md` | Recent events: the report bus in show doctor | derived from the managed component | "Its producer raises it on the report bus" | agrees | A rejected interface block is reported by the history store as a rejected sample is today. |
| `docs/architecture/api/process-protocol.md` | Wire Format | derived from `internal/component/plugin/types.go` | "Every message is a single newline-terminated line:" | agrees | The larger report stays one line, bounded before it is encoded. |
| `docs/architecture/api/json-format.md` | Field naming | derived from `internal/component/plugin/types.go` | "never camelCase, never snake_case" | agrees | Every new key is lowercase kebab-case. |
| `docs/architecture/cli/error-surface.md` | The operator error | derived from `internal/component/plugin/types.go` | "A refusal an operator reads is an `opererr.Error`" | agrees | Hub refusals carry problem, cause and fix. A device's refusal is shown word for word. |
| `docs/architecture/address-group-owner.md` | Design decisions | derived from `pkg/zefs/keys.go` | "Replace `firewall domain-group` with an address group" | agrees | No address group changes. The new keys hold the hub's interface history alone. |
| `docs/architecture/address-group-owner.md` | Design decisions | derived from `pkg/zefs/keys.go` | "Move the bounded change log for sourced address groups" | agrees | That log and its keys are unchanged. |
| `docs/architecture/container/image-store.md` | Design decisions | derived from `pkg/zefs/keys.go` | "warns when a container's writable layer or volume reaches 90%" | agrees | No container storage check changes. |
| `docs/architecture/container/image-store.md` | Design decisions | derived from `pkg/zefs/keys.go` | "proposes a larger cap first" | agrees | No container storage check changes. |
| `docs/architecture/storage-backends.md` | Design decisions | derived from `pkg/zefs/keys.go` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | No restore path or filter record changes. |
| `docs/architecture/storage-backends.md` | Design decisions | derived from `pkg/zefs/keys.go` | "During a live configuration restore, stage the selected configuration" | agrees | No restore path changes. |
| `docs/architecture/storage-backends.md` | Design decisions | derived from `pkg/zefs/keys.go` | "Keep the BGP graceful-restart marker beside the database" | agrees | The restart marker is unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from the daemon hub | "Start interfaces first, then configured SSH independently of BGP" | agrees | No start order changes. The device view links and waits for no protocol. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from the daemon hub | "Start eligible routing protocols in ascending order of configured" | agrees | No start order changes. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from the daemon hub | "Start configured SSH without waiting for VPP firewall programming." | agrees | No start order changes. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from the daemon hub | "Stagger eligible routing protocol starts by one second" | agrees | No start order changes. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from the daemon hub | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | No apply order changes. |
| `docs/architecture/hub-architecture.md` | Design decisions | derived from the daemon hub | "Order BGP in the routing configuration apply sequence by" | agrees | No apply order changes. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived from `internal/component/bgp/plugins/rib/rib_commands.go` | "The RIB owes no order between different prefixes it sends together" | agrees | The summary counts routes. It sends none. |
| `docs/architecture/route-selection.md` | Design decisions | derived from `internal/component/bgp/plugins/rib/rib_commands.go` | "The BGP RIB resolves next hops against directly connected networks" | agrees | The summary counts routes. No selection changes. |
| `docs/architecture/update-building.md` | Design decisions | derived from `internal/component/bgp/plugins/rib/rib_commands.go` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | No UPDATE is built differently. |
| `docs/architecture/update-building.md` | Design decisions | derived from `internal/component/bgp/plugins/rib/rib_commands.go` | "A condition-flip rebuild of a direct row" | agrees | No UPDATE is built differently. |
| `docs/architecture/resolve.md` | Design decisions | derived from the ping component | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | The ping tool takes an IP address, so the pages resolve no name. |
| `docs/architecture/resolve.md` | Design decisions | derived from the ping component | "Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from the host's DNS" | agrees | `source` takes an address of the device. How a destination name resolves is unchanged. |
| `docs/architecture/resolve.md` | Design decisions | derived from the ping component | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | No DNS setting changes. |
| `docs/architecture/diagnostics/active-probes.md` | No shelling out | derived from the ping component | "Every prober opens its ICMP socket through one constructor" | agrees | The source address goes in as the bind address that constructor already takes. No second socket path exists. |
| `docs/architecture/diagnostics/active-probes.md` | A probe inside a network instance | derived from the ping component | "Ping and traceroute always" | agrees | A ping keeps leaving from the default instance. An address of an interface in a named instance is refused as a source, and the overlay shows the refusal. |
| `docs/architecture/diagnostics/production-diagnostics.md` | CLI first, MCP for free | derived from the log ring and log commands | "Every diagnostic is a YANG RPC registered as a CLI command." | agrees | `monitor log` is declared in the log module and reaches every surface that streams. |
| `docs/architecture/cli/output-and-pipes.md` | How to structure a command payload so pipes work | derived from the host and log commands | "Store collections as JSON arrays where each item carries its own identity field" | agrees | The family, interface point and log answers are such arrays. |
| `docs/architecture/host/inventory.md` | Traps | derived from `internal/component/host/inventory.go` | "A permission denial does not abort a section." | agrees | A resource figure that cannot be read is left out and named in the error list. The other figures are answered. |
| `ai/rules/plugins.md` | Directives | derived from the managed and web registrations | "removing a plugin removes all its features while core and siblings keep working" | agrees | Each device addition is in the package that owns its command. Without the deviceview package the pages say "not available". |
| `ai/rules/repo-maintenance.md` | Directives | derived from `internal/component/managed/register.go` | "Update canonical discovery sources in the same change" | agrees | Each package corrects the pages, headers and indexes its subject changes. No runtime dependency is added, so no doctor check is owed. |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived from the command declarations | "key that declares a value check completes its value from that declaration" | agrees | The new keys complete from their declarations. Console lines are completed by the device from its own. |
| `docs/features/interfaces.md` | Design decisions | derived from `internal/component/iface/iface.go` | "`ze init` claims every discovered device by default" | agrees | The interface additions are read-only and claim no device. |
| `docs/features/interfaces.md` | Design decisions | derived from `internal/component/iface/iface.go` | "`ze init --confirm` takes only an explicit answer" | agrees | `ze init` is unchanged. |
| `docs/features/interfaces.md` | Design decisions | derived from `internal/component/iface/iface.go` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | `admin-state` is reported. No tab or tool sets it. |
| `docs/architecture/config/syntax.md` | Overview | derived from the hub YANG module | "The parser is YANG-driven: each config node's type (leaf, leaf-list, container, list) determines how it is parsed." | agrees | The interface selection is a leaf-list declared in YANG. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from the hub YANG module | "The short form at the edge of the tree is a screen display only." | agrees | The printer is unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from the hub YANG module | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | The printer is unchanged. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from the hub YANG module | "A validation hint whose line is the line that opens a context" | agrees | The refusal of a long selection stands on the leaf-list's own line. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from the hub YANG module | "A deactivated list entry never shares its key with another entry of the same list." | agrees | The client list keeps its key rules. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from the hub YANG module | "refuses a config name the folder's store holds as a stored config" | agrees | No configuration editor changes. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from the hub YANG module | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | No BGP leaf changes. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from the hub YANG module | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | No BGP check changes. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from the hub YANG module | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | No BGP check changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from the hub YANG module | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No route refresh changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from the hub YANG module | "Use the 5.0 format for API 4 neighbor inspection." | agrees | No ExaBGP answer changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from the hub YANG module | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The new leaves are under `bus hub`; bus endpoints are untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from the hub YANG module | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No route or `rib` switch changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from the hub YANG module | "ExaBGP wrapper endpoints request `base64`" | agrees | No UPDATE delivery changes. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived from the hub YANG module | "a command that parses a config starts each declared external program in query mode" | agrees | The selection check reads the parsed tree and starts no program. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived from the hub YANG module | "runs as one VRF-aware process serving all network instances" | agrees | No process is added. A console line names its network instance as a local line does. |
| `docs/architecture/api/commands.md` | Transport Request Metadata | derived from `pkg/fleet/envelope.go` | "Caller identity is injected only by trusted transport wiring." | agrees | The account comes from the viewer that the web login set, never from a form field or an argument. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "The pipe wins: a command path names the subject and stops" | agrees | `show fleet sample interface` takes its device, interface and range as `limit` keys. `monitor log` takes no argument. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "Every pipe operation has a generic implementation that works on any answer." | agrees | The new answers are rows, on which the generic operations work. No pipe changes the device asked. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | No restart path changes. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | The family rows of the RIB summary are such a nested list, drawn by the shared renderer. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "are retired into `show bgp`" | agrees | The tab asks `show bgp peer`, as the later rows define it, and no retired path. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "and interface/IP migration are declarative through configuration editing" | agrees | The Interfaces tab offers no change of state, MTU or address. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | They are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "Each operational subject owns one rich, logically nested data tree." | agrees | Host resources are a branch of `show host`, built only when asked for. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "are standard pipe commands across subjects." | agrees | The tabs use those pipes in their fixed lines. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "fits the terminal horizontally." | agrees | The shared renderer lays out the new commands. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "Identity-keyed maps no longer exist in" | agrees | Every new answer is a list of rows that carry their identity fields. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "field names across all five `show bgp` peer-row commands" | agrees | The parser reads `name` and `address`, as the later row on peer rows sets them. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "Uniform route payload shape and pipe lookup" | agrees | No route row changes. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "declares one default selector: one of its" | agrees | `show fleet sample interface` declares `device`, as `show fleet sample series` does. `monitor log` has no key. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "When the one word typed after a command names a view that command registers" | agrees | The new commands register no view. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "A word left over after a command's declared grammar" | agrees | Leftover words get the ordinary refusal, on the hub and on the device. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "and has its default key: a word typed after the command is the value of that default key" | agrees | Each key of the series command declares its type. The default key is `device`. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "key has the BGP address family as its type (the `address-family` value kind)" | agrees | The family rows carry registered family names. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | The refused `name <name>` form is gone from this spec. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "A command may not register a view" | agrees | The new commands register no view. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "A configured object whose name is the word of a child command" | agrees | The tabs always write the pipe form, so a peer or interface named as a child command is still reached. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | The BGP table moved to the subject `show rib`, as the later row on BGP peers says. The tab asks `show rib bgp \| summary`, where `bgp` is the fourth choice this row gives `show rib`, the protocol. No further word follows. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "is pre-processing: it narrows the command's own data" | agrees | The fixed lines narrow with `limit` before any view, inside the line the device runs. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "The BGP peers are their own subject" | agrees | The BGP peers sub-tab asks `show bgp peer`. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "answers the peer rows themselves, a list, not the overview record" | agrees | The sub-tab reads that list. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | That answer is unchanged. The per-family sub-tab reads other rows. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "the state cell of each peer of" | agrees | The tab reads JSON. No text rendering changes. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "names the configured peer in `name`, not `peer`, as the peer rows do under the second 2026-12-14 row above" | agrees | The peer panel's state history reads `name`. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The new keys are `admin-state`, `rates-measured`, `resources`, `families` and the units spelled out. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "On `show bgp peer`, the default key is `name`." | agrees | The fixed lines write `limit name`. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "we also want to be able to filter per the destination ip (ip)" | agrees | The console passes such a line through unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "selects peers in remote AS 65001." | agrees | The console passes such a line through unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "On `show bgp peer`, `name` selects a configured name only." | agrees | A peer with no configured name is selected by `limit ip` with its address. |
| `docs/architecture/api/commands.md` | Design decisions | derived from `pkg/fleet/envelope.go` | "A named commit holds announcements through its own action" | agrees | The console passes such a line through in Operate, under the granted profile. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "it keeps the line intact and places an inline" | agrees | No configuration display changes. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "Everything on the bus is a participant named by its configuration path." | agrees | No bus participant is added. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "list written on a participant replaces the destinations its messages have by registration" | agrees | No send list changes. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "list limits who may address a participant." | agrees | No receive list changes. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "A send and a receive allow-list of message names" | agrees | No allow-list changes. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | The interface selection is no participant filter. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "The bus does not arbitrate between participants" | agrees | No arbitration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "One display shows every registered default beside what the operator wrote" | agrees | The bus display is unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "Keep allowing plaintext gNMI on loopback" | agrees | No listener changes. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | The pages refuse a request with no account too (AC-14). |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route is distributed. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "An origin NLRI that carries an explicit `path-information`" | agrees | No route is distributed. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "The dissemination role graph is compiled once per input generation" | agrees | That graph is unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from the hub YANG module | "commits its recorded changes (delta against its starting configuration)" | agrees | No API configuration session changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "we should use/store the hash of the yang we pre-compiled" | agrees | The edited modules regenerate their caches through the existing generator. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "A fresh download generates the built-in YANG cache on its first build." | agrees | The change commits YANG source and no cache of its own. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "The interactive CLI and config editor follow shell key conventions" | agrees | Ctrl+C in the web terminal stops the running monitor, as at the local prompt. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "The settings a client gives feature X" | agrees | The selection and its budgets belong to the hub's history, whose module declares them. No fleet page schema is involved. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD leaf changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD leaf changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | The device console opens no editor. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "The adoption offer is by identity (account and origin)." | agrees | The device console opens no editor. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Adopting requires the `config set` permission" | agrees | No pending change is adopted. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No pending change is adopted. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "The config editor's session verbs are verb first" | agrees | No editor verb changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "The allow and deny source lists of a service are checked by the service itself" | agrees | The web and managed listeners keep their own checks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "WireGuard, whose socket the kernel holds" | agrees | No WireGuard setting changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "is Ze's one named list of addresses and prefixes." | agrees | The selection holds interface names and no address. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | No firewall rule or address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "may stand alone in any address list and means nobody" | agrees | The selection is no address list. An absent one selects no interface. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | No firewall rule or address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | No firewall rule or address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Every named definition a config references by `@name` lives under `policy`" | agrees | The selection references no named definition. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "An address group names each source of its members by the form of its entries" | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "A list may name a defined empty group alongside other members." | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No policy group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "A nonempty group with no address of the table" | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | No service source list changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Equal-length matches on both service lists deny access." | agrees | No service source list changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "A management access change that would lock out the committing session" | agrees | No management access list changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | The new leaves are under `bus hub`, outside `policy`. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec policy changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "An address group has at most one membership source among" | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Correlated `(source, destination)` 2-tuples stay separate from unary `address-group`" | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "The two 2026-12-18 rows above are superseded" | agrees | No address group changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "When the same YANG structure or type is needed in two places" | agrees | The series command reuses the type and grouping of the existing series command. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Use `tcp-mss` for the fixed MSS" | agrees | No firewall or key-chain leaf changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Every service that contacts a configured server states the source address of its packets" | agrees | No outbound service is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "The source address of the row above is set on each server" | agrees | No outbound service is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Ze has no built-in server." | agrees | Ze contacts no server for this design. A ping goes only to the address the operator typed. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | No IPsec leaf changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "Completion lists the well-known public DNS servers" | agrees | No DNS or whois completion changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "On a service that binds its own listeners" | agrees | No listener is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from the hub YANG module | "root protection row above stands with the earlier-configuration start path" | agrees | The new leaves are outside `policy`. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Reads take the figures of whichever plane the device runs, and program neither. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No forwarding backend is selected. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | No forwarding backend is selected. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Every data-plane selector names the plane it programs" | agrees | No forwarding backend is selected. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No route or BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No route or BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No route or BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Within an export chain, explicit next-hop sets" | agrees | No route or BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No route or BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No route or BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Every automatic filter-chain member Ze inserts" | agrees | No filter chain changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | At start a refused selection turns interface history off for that device and is reported. The hub serves. A reload that holds it is refused whole. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No forwarding backend is selected. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | The pages and the history are additional services and hold no boot. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Each plugin registers its own implied entry in" | agrees | No plugin is added. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "ze keeps only the management plane running" | agrees | Plugin failure handling is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Keep existing plugin failure handling." | agrees | Plugin failure handling is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "reaches the peers without the reactor lock `r.mu`" | agrees | No reactor lock is taken. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | No reactor lock is taken. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "An incomplete BGP peer definition" | agrees | No BGP startup changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "An accepted configuration commit retries every BGP neighbour" | agrees | A changed selection touches no neighbour. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | The selection is a leaf-list too, so the editor adds and removes one interface at a time. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | No route changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | The pages follow Fleet-9's classes: `admin` holds all three and `read-only` none, so it sees hub-held sections alone. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "A BGP prefix-list entry may name an address group" | agrees | No BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Ze accepts by default a second BGP session" | agrees | No BGP session changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Ze never starts with a policy route" | agrees | No policy route changes. |
| `docs/architecture/core-design.md` | Design decisions | derived from `internal/component/plugin/types.go` | "stand with the earlier-configuration start path: a service that fails a post-parse check" | agrees | A refused selection is a post-parse finding. It leaves out interface history alone. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from the configuration loader | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from the configuration loader | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | No certificate selection changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from the configuration loader | "A certificate that cannot be presented never stops ze from starting." | agrees | No certificate handling changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from the configuration loader | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | No looking glass listener changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Every engine operation names the message it carries or `none` with a reason" | agrees | The interface block travels in the declared source answer. No engine operation is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/plugin/types.go` | "At boot, a plugin that only an optional dependency edge loads" | agrees | No plugin startup changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/plugin/types.go` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No process grant is added. |
| `docs/architecture/web-interface.md` | Design decisions | the design page of the web component | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking glass setting changes. |
| `docs/architecture/web-interface.md` | Design decisions | the design page of the web component | "Login form + session cookie (matching the web UI)" | agrees | The pages use the existing web session. |
| `docs/architecture/web-interface.md` | Design decisions | the design page of the web component | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Every new route, the chart data included, is behind the web login. |
| `docs/architecture/web-interface.md` | Design decisions | the design page of the web component | "RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | Each device command is authorized for the user who asked, on the hub and again on the device. |
| `docs/architecture/web-interface.md` | Design decisions | the design page of the web component | "A browser that presents no credential to the web UI" | agrees | The new routes use the same login redirect. |
| `docs/architecture/web-interface.md` | Design decisions | the design page of the web component | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No authentication mode is added. |
| `docs/architecture/web-interface.md` | Design decisions | the design page of the web component | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No device view is reachable from the looking glass. |
| `docs/architecture/web-interface.md` | Design decisions | the design page of the web component | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No looking glass API changes. |

## Data Flow (MANDATORY)

### Entry Point
- A device tab request on the hub's fleet interface.
- A sample tick on a device whose hub selected interfaces.

### Transformation Path
1. The web login puts the account, the session's authorizer and the session itself in the request. Fleet UI-2's viewer carries them to the parts.
2. A hub-held section asks the inventory-health part or `RelayGrantPart`; a relayed section runs its fixed commands through the relay dispatcher of `fleet-9`.
3. The device answers JSON. The deviceview package decodes it into the page's facts, bounds each list, and leaves each `Fact` the answer did not carry at its zero value, which is "not reported".
4. Each section renders its own answer or its own state, through `fleet-ui-2`'s shared helpers and their `Shown`.

### Identity
Every call takes the account from the viewer. No method of the parts has an
account argument, `Console` included, so no caller can name another account. A
context with no viewer, or with an empty account, is refused before anything is
dispatched. The relay receives that account and the request's own authorizer,
and checks visibility and class for each command. The Console page also needs
the `console` class before it shows a terminal and before each line. The class
check is `AuthorizeFleetRelayClass` of Fleet-9 WP8, which checks sight of the
device first. The hub file of the deviceview package hands it over, so no web
package imports the hub's. This spec never matches a profile itself. Nothing is
cached across accounts, so one operator never sees an answer that was fetched
for another. Under `--insecure-web` every request carries the fixed account
`insecure` (`InsecureMiddleware`), so it is not empty, and the relay checks and
audits it by that name.

### Parts that give no answer
The three parts of this spec follow `fleet-ui-2`'s rules for an absent and a
failing part, and its walk proves it (AC-23).

| Rule | How |
|------|-----|
| Reached | Every tab, sub-tab, section, panel and fragment is an entry of the page, tab or fragment registry. The console, completion, stream and tool routes are POST routes, and the forms and buttons that lead to them stand on registered pages. The walk also fails a route that it neither visits nor finds among the routes that draw no page. The console, completion, stream and tool routes are named there, each with a case in `TestAbsentPartOffThePages` |
| Absent | The section holds the part's not-available element. The Routing and Logs tabs keep their row of registered sub-tabs, because no answer said that a protocol does not run. A sub-tab whose title or count differs from a whole run holds the element in its short form too |
| Failing | The section holds the error text of the part. A typed failure (offline, not granted, unsupported, deadline, unauthorized, busy) adds its state to that text and never replaces it |
| `InterfaceHistoryPart` | A slot, a sample answer and a not-available element of its own. The chart's JSON carries the state as its message, which the card shows in place of the plot |
| Filled in the whole run | At least one sample device gives each new column, count and panel row a value above zero, and one leaves each `Fact` out |

Three files that `fleet-ui-2` creates are edited here, so "Files to Modify"
cannot list them yet: its parts file gains the slot, the registration and the
absent and failed states of `InterfaceHistoryPart` (package 11); its
not-available component gains that part's words (package 11); and its viewer
gains the streaming dispatcher and the session check (package 2).

### What the device answers
The tabs ask these commands, each with its JSON answer. A row with an addition
needs it because today's answer cannot tell a missing value from zero, or lacks
the figure.

| Section | Command | Addition |
|---------|---------|----------|
| Clock, build, kernel, storage health, temperature | `show system date`, `show version`, `show host \| get kernel`, `show host \| get storage`, `show host \| get thermal` | None |
| Resources | `show host \| get resources` | A new branch of `show host`, built only when asked for. It measures CPU over 250 milliseconds with two readings of its own, and reads load, memory and root storage once. It never touches the baseline of the hub samples. A figure it could not read is absent |
| Interfaces: state | `show interface` | The row gains `admin-state`, `up` or `down`, absent when the backend did not read it |
| Interfaces: rates, counters and live state | `monitor interface rate`, or `show interface rate` when no stream is free | The row, which both share, gains `rates-measured`, true only when two readings of the same counters, with no decrease, gave the four rates. The values stay octets per second, and the page multiplies by eight. The row also gains `state` and `admin-state`, taken from the same reading and written as `show interface` writes them. Both commands give a reading of the last five seconds or none: with no such reading the monitor prints nothing and the read is refused with the reason. An interface whose counters were not read has no row, as today. "The age of a rate reading" says who follows this rule and who does not |
| Interfaces: speed | `show host \| get nics` | None. It covers physical interfaces; a speed of 0 or below, or no row, is "Not reported" |
| BGP peers and their panel | `show bgp peer`, and for one peer the same with `limit name` and `capabilities`, `statistics` or `history` | None |
| BGP summary | `show rib bgp \| summary` and `show bgp peer \| capabilities` | The summary of the BGP table gains `families`, one row for each family with its routes and its best routes. The peers established for a family are counted from the negotiated families of established peers |
| Other protocols | `show ospf neighbor`, `show ospf ipv6 neighbor`, `show isis neighbor`, `show ldp neighbor`, `show bfd` | None |
| Logs | `show log recent \| first 500`, `show warnings`, `show errors \| first 500`, `monitor log` | `monitor log` is new |
| Interface tools | `show interface \| limit name` with `counters`; `show ping` | `show ping` gains `source`, an address of the device in the default network instance, so a ping can leave from the selected interface. Any other address is refused. The leaf joins the `ping-input` grouping, which `show ping` and its API input share |

A device without an addition still answers. An answer with no `rates-measured`
key shows a rate above zero, which only two readings can give, and "Not
reported" for a zero. An answer with no `admin-state`, `families` or
`resources` shows "Not reported" or the unsupported state for that place only.

**`show rib bgp | summary` through the read class.** `show rib` is a built-in
that opens itself to protocol providers, and `bgp` is the provider word of BGP.
The device resolves the line to `show rib`, which is read-only, and applies
Fleet-9's class limit and the granted profile to that command. Only then does it
hand the query to BGP's provider, which runs a hidden command,
`request bgp rib provider-query`, over the BGP table. `forwardToProvider` does
not dispatch that command, so its words are never read as a state change and
never meet the class or the profile again. Fleet-9's Read therefore admits the
line. With no BGP on the device, `show rib` refuses the word `bgp`, which gives
no sub-tab.

**Every command is checked against the shipped tree.** Each registered section,
sub-tab and tool declares its command lines (rule 4 of "Relay slots and
refreshes"). `TestDeviceTabCommandsResolve` links the daemon's whole command
tree with the live device provider, walks those registries and reads each line
as the device would. It fails when a path is not in the tree, when a word is
left over, when a pipe or a `limit` key is not declared for that command, when
a command of the read class changes state, or when a command declared as a
stream is not one. A retired command therefore turns a test red.

**The age of a rate reading.** When the data plane does not answer, the
interface plugin's tracker keeps its last rates in place, today and after this
spec. The readers that show an interface's rate to a person refuse or mark a
reading older than five seconds. The shared functions `ListRates` and `GetRate`
keep today's behavior and refuse nothing.

The tracker notes the time of each complete reading. Each rate row that
`ListRates` and `GetRate` answer carries that time beside its rates, in a field
that stays out of the JSON answers. One function of the interface package holds
the five-second limit, and the showing readers ask it. These are all the readers
of the rates:

| Reader | Group | What it does with an old reading |
|--------|-------|----------------------------------|
| The interface plugin's answer behind `show interface rate` and `monitor interface rate`, on every surface | Shows a rate | It takes the time from the tracker itself. `show interface rate`, and the one-sample form of the monitor, are refused with the reason and the time of the last reading. The running monitor prints nothing for that second. The read of one interface tells an old reading from an unknown name, so it never says that a live interface does not exist |
| The workbench's interface list, over `ListRates` | Shows a rate | It takes the time beside each rate. The four rate cells of the row say "old since" with that time, and no figure |
| The workbench's counter list of one interface, over `GetRate`, in the detail tab and in its refreshed part | Shows a rate | It takes the time beside the rate. In place of the four rate rows, one row says that the rates are not current, when they were last read, and that `ze show interface rate` gives the reason |
| The traffic service, over `ListRates`, with everything it feeds: the DDoS detector, `show traffic-stat` and `monitor traffic-stat` | Unchanged | It repeats the last rates, as today |
| The Prometheus gauges, which the tracker writes itself | Unchanged | Each keeps its last value until the next reading, as today |

The traffic service must not lose its rates, because its subscribers take an
empty list as no traffic. After about 15 seconds of failed readings the DDoS
detector would declare an active attack over, and its drop would be removed
while the flood goes on. An idle detector would take zeros into its baseline.
`show traffic-stat | limit name eth0` would say that a live interface does not
exist. The two traffic commands do show rates to a person, but they show the
service's own snapshot, so they keep repeating the last rates and do not say so.
`TestRateFeedSurvivesStalledReading` and `TestActiveAttackSurvivesStalledReading`
hold this.

### Relay slots and refreshes
A device runs four relayed operations at once, for every operator and surface
together. The pages therefore follow four rules.

1. A tab asks its commands one after the other, so its sections hold one slot.
2. A section does not ask again while its last request is unanswered. Its interval starts again after the answer. A finite request carries a deadline of 10 seconds, and 60 seconds for a tool or a console line.
3. A busy refusal is shown, and the next ordinary interval asks again. There is no queue and no faster retry.
4. The web opens at most two streams to one device, for all its users together, so two slots stay free for finite reads. The monitor of an Interfaces tab may hold one of the two at most, so one stays free for a console monitor or a log follow. The count is held in the deviceview package and given back when the stream's request returns. The refusal of a third stream names each open one by its kind (console monitor, log follow or interface monitor), its start time and its account. It never shows the line that a monitor runs, because that line may hold another operator's secret.

Fleet-9's audit writes one entry in the audit log of the hub and one in that of
the device for every relayed request that was sent, and a stream is one request. Each log
keeps 10,000 entries by default, so a page that asks every few seconds would
push out the entries the log exists to keep. No request is exempt.

The hub's audit also holds refused attempts, for which nothing was sent to a
device, while AC-24 and the table below count only the requests that were sent.
"Alternatives set aside" says "Fleet-9 AC-8 records every attempt": read it as
Fleet-9's audit, as the "Audit" text of `spec-fleet-9-device-command-relay` (`docs/architecture/fleet-config.md`, "Fleet audit trail")
defines it.

The pages ask less often instead:

1. A section reads when its tab or sub-tab opens, and when the operator presses Refresh. It shows the time of its answer. A relayed section is no region of the page's event stream, so no event of the hub, and no return of that stream, makes it read. A tab with such a section is therefore a `Static` page, as the Console is today, whose hub-held sections are regions of their own. An open side panel is always a region today, whatever its page says. A panel with relayed content, such as the peer's, stops being one.
2. The sections the table below names also read again every five minutes, while the browser tab is visible. A hidden browser tab starts no request. When it is visible again, a read that fell due runs once.
3. Figures that move come from one relayed stream, not from repeated reads. A stream of a tab starts at most once in five minutes by itself, counted from its previous start. A stream that is open when the browser tab is hidden runs to its own end and is not opened again until the tab is visible.
4. Each registered section or sub-tab declares its commands and whether they repeat, and each tool its command. The five minutes is one constant, and a declaration cannot shorten it. One open tab may add at most 24 entries an hour on each side after it opened. A sub-tab that another feature registers is held to the same limit by the same test.

| Tab or card | Requests when it opens, and for each Refresh | Repeated by itself while visible | Entries an hour on each side |
|-------------|----------------------------------------------|----------------------------------|------------------------------|
| System | 6: clock, version, kernel, storage, thermal, resources | Resources, every five minutes. The page advances the clock itself | 12 |
| Interfaces | 3: `show interface`, `show host \| get nics`, and `monitor interface rate` | `show interface` and the monitor, every five minutes | 24 |
| Interfaces, when no stream is free | 3: the same, with `show interface rate` in place of the monitor | `show interface` and the rates, every five minutes | 24 |
| Interface side panel | None: the counters come from the monitor and the chart from the hub's history | None | 0 |
| Routing | 6 when it opens, one for each protocol, to learn the sub-tabs. Refresh asks only the sub-tab shown | The sub-tab shown, below | Below |
| BGP peers, or one other protocol | 1. The answer that opened the tab is used | The same, every five minutes | 12 |
| BGP summary | 2 | The same, every five minutes | 24 |
| Peer side panel | 3: capabilities, statistics, history | None | 0 |
| Logs, Recent | 1: `monitor log` | The follow, opened again after its five minutes | 12 |
| Logs, Warnings or Errors | 1 | The same, every five minutes | 12 |
| Console | None | None. Each line sent is 1, each Tab 1, and each `?` 1 or 2 | 0 |
| A row tool | 1 for each use | None | 0 |
| Cards and sections fed by the hub's own records | None | None: they never use the relay | 0 |
| Any tab in a hidden browser tab | None | None | 0 |

An Interfaces tab left visible for a day therefore adds 576 entries on each
side. Asking every five seconds would add 51,840.

`monitor interface rate` is a command the device has today. Once a second it
prints one sample: a row for each interface whose counters the device read, with
the four rates and the counters. It forwards to the interface plugin, so its rows
have the type of `show interface rate` and gain the same `rates-measured`,
`state` and `admin-state`. The tab redraws the traffic, error, drop, link state
and administrative state cells and the open panel from each sample. Addresses,
MTU, type and speed come from the reads. The tab uses only samples that ended
with a newline, so one the relay cut is dropped.

| What happened | What the cells show |
|---------------|---------------------|
| No sample came for 10 seconds, whether the stream is open or ended | The last figures and states, with their time, drawn as old |
| A sample leaves an interface out | That row keeps its last figures and state, with their time |
| The device is older and its rows carry no state | The state of the last `show interface`, with its time |
| The device's data plane stopped answering | The commands give no reading older than five seconds, so the first row applies. An older device repeats its last figures, which the page cannot tell from new ones. Its rows carry no `rates-measured`, so from the first sample or read the tab says that this device cannot report when its figures stop moving |
| No stream is free | The read form: every figure and state with the time of the read |

A row is about 350 to 400 bytes, so 4 MiB lasts the five minutes for about 35 to
40 interfaces. That is an estimate. Package 7c measures it and the web guide
states the result.

The Interfaces tab uses the read form when the web's own limit has no stream for
it. That limit is checked before the relay is asked, so it writes no entry. At
each due time the tab sends the monitor or the read, never both. After any end
other than the five minutes or the 4 MiB, a tab's stream is not opened again by
itself: the tab shows the state and Refresh.

A command the device does not know, or whose protocol it says it does not run,
gives no sub-tab. Any other failure keeps the sub-tab and shows the state.

### Console lines
A line runs in the class the operator chose beside the prompt: Read, the
default, or Operate. Operate is offered only when the operator holds that
class. Read sends the line as Fleet-9's `run` and Operate as `operate`. When a
device refuses a Read line because it changes state, the terminal shows the
refusal and a button that puts the same line back in the prompt with Operate
chosen. The operator then sends it. A line whose first word is `monitor` runs
as a stream; a line whose first word is `configure` is answered with the link
to the Config tab and is never sent.

Completion and help are asked for only when the operator presses Tab or `?`.
Typing sends nothing, takes no slot and writes no audit entry, as in Fleet-9's
own prompts (its AC-26). A `?` inside an open quote is a letter.

The line travels in a POST body, under the same-origin check, at most 512
characters. Completion and help are POST requests too, so no URL ever holds
typed text. The hub quotes the line with `configtext.QuoteCommandWord` for the
relay's free-text argument. The deviceview package logs no line and no output.
The page's history stays in page memory, 100 lines at most, and is gone when
the page is. The Console page turns off the page library's copy of visited
pages in browser storage, and its answers carry `no-store`.

The hub runs a console line as a command of the operator, as it runs every
command typed on a Ze router. Where the hub's administrator configured a
TACACS+ server, that server receives the line for two purposes. To authorize, it receives
the line as typed, because it judges the whole line. To account, it receives the
line at the start and at the end of the command, with the word after a
credential keyword, a password hash and a private key masked
(`config.DisplayCommand`). A secret under no such keyword, and every word after
the first of a quoted one, is not masked. The device does the same with its own
servers. This spec keeps that behavior: a console that hid its lines from the
hub's servers would be a way around them. The web guide and the authorization
guide tell the operator which servers see a line.

### Streams
A console monitor, the follow of the Recent sub-tab and the monitor of the
Interfaces tab are each one POST whose response stays open. The request's own
goroutine writes the response. The relay's producer hands it one chunk at a
time and waits, so nothing queues. The stream ends on the first of these, and each end cancels the relay
operation and waits for its producer before the request returns:

| End | How the hub sees it |
|-----|---------------------|
| The operator stops it, leaves the tab, closes the browser, or the network drops | The request's context ends, or a write fails or passes its 5 second deadline |
| The session is no longer valid | The check below refuses |
| The operator lost sight of the device, the class, or the right to the command | The check below refuses |
| The device disconnects, withdraws its grant or restarts | The relay ends the operation with its reason |
| 4 MiB, five minutes, or a consumer that stalled 10 seconds | The relay's own bounds |
| The hub shuts down or reloads its web service | The server's context ends |

The check runs every second and before each chunk is written. It asks three
questions, and an answer that cannot be read is a refusal:

| Question | Asked of | What it cannot see |
|----------|----------|--------------------|
| Is the login that opened the stream still valid? | The session store, in memory (`fleet-ui-9` 9a). For a local account it compares the account's generation, so a removal, a new password or a changed profile ends the stream | An account that a RADIUS or TACACS+ server holds: only its sign-out, the login service and the 24 hours end it |
| May the account still see the device and use the class? | `AuthorizeFleetRelayClass`. It reads the account's local profiles, asks no server and writes no record (`fleet-9` AC-28), so it runs each second | A right that a TACACS+ server alone withdrew |
| May the account still run the command that carries the stream, `monitor fleet command`? | A `StandingRight` made when the stream opens (`fleet-ui-9` 9a). It asks a remote server when the stream opens, when the accepted logins or the authentication settings changed, and when its answer is five minutes old. Otherwise it answers from memory. It writes no accounting record | A change on a remote server in the last five minutes |

So, with no login or settings change, a remote server is asked at most once more
in the five minutes of a stream, and never each second. For an account that a
remote server holds, the bounds are these. Its login lasts to the session's own end, 24 hours at most. Its console monitor
ends after the relay's five minutes, and running it again is a new command. Its
log follow and its interface monitor open again as new requests, each authorized
in full, so a TACACS+ server that refuses the command then ends them. RADIUS
answers no such question after the login, so there the session's end is the
bound.

A stream needs a login session: a request that carries only Basic credentials is
refused a stream, with the login page as its fix. The event stream of
`fleet-ui-9` admits such a login, because it only says which regions are stale.
This one holds an operation on a device, and a login without a session has no
sign-out to end it. Under `--insecure-web` there is no login to withdraw, and
the other ends apply.

A console monitor that reached the relay's five minutes says so and offers to
run it again. The log follow and the interface monitor open again by themselves
after that end, and after the 4 MiB, but never within five minutes of their
previous start and never while the browser tab is hidden. After any other end
they show the state and a button.

The terminal keeps at most 2,000 lines and 1 MiB, dropping the oldest and
saying so. A finite answer keeps the existing bound of 64 KiB.

### `monitor log`
The command first answers the newest 500 retained entries, then each new one,
with the keys of `show log recent`. It keeps the sequence it last sent and
reads the ring once a second, at most 500 entries at a time. The ring gains
that bounded read. When entries it had not sent were rotated out, the next
answer starts with a row that counts them. It uses no callback of the ring,
adds no goroutine, writes no log line for what it sends, and ends with its
context. Pause stops the drawing and closes the stream; Resume opens a new one,
which starts with the newest 500 entries, so the table is replaced and no line
appears twice.

### Tools
The browser posts a tool identifier, a device and the row's own name, under the
mutation wrap. The hub finds the tool in its registry and refuses an unknown
one. It takes the row's name through the check of a peer or interface name, and
puts it in the fixed command as one quoted word.

| Tool | Class | Confirmation |
|------|-------|--------------|
| Peer detail, capabilities, statistics | read | No |
| Peer flush | operate | Yes, with a question the hub builds, because its declaration has none |
| Peer teardown | operate | Yes, with the question its declaration holds |
| Interface counters | read | No |
| Ping from the interface | read | No. The operator types a destination and picks one of the interface's addresses as the source. The browser sends both, so the hub trusts neither: one function parses each as an IP address, refuses anything else and an address with a zone, whose text could be anything, and the command gets the parsed address written by the hub. A link-local destination, which needs a zone, is pinged from the Console. A device refuses the address of an interface in a named network instance, and the overlay shows that refusal |

The peer tools take their label, command and question from the `ze:related`
declarations of the BGP module, with the peer's name in place of its
configuration path. A declared class of `inspect` or `diagnose` is read here, and
every other one is operate.

The read tools of a peer are declared with `limit name ${key}`, and `name`
selects a configured name only (`docs/architecture/api/commands.md`, "Design
decisions"). For a peer with no configured name, the hub writes `limit ip` with
the peer's address in that place, and the rest of the command stays as declared.
The row then sends that address in place of a name, and the hub parses it as an
IP address before it builds the command.

The confirmation is a rule of the device view: every operate tool needs one. The
question is the declaration's own when it has one. Otherwise the hub builds it
from the tool's label, the peer and the device, such as "Run Flush on peer
transit-1 of device edge-1?". A POST without the confirmation gets the question
and sends nothing to the device. The declarations and the workbench, where a
flush asks nothing, stay as they are.

A tool of a class the operator lacks is not drawn, and a
request for it is refused all the same. The result opens in an overlay and the
table stays. The prototype's GET fragment `device-tool`, whose toast says that
nothing ran, is removed: the POST route takes its place.

### Text from a device
Everything a device answers is untrusted (AC-26). It is cleaned once, in the
deviceview package, where the answer is decoded, with the cleaning of the
workbench's tool overlay (`normalizeOutput` in `handler_tools.go`), which the web
package exports for it. That cleaning changes in two points, for the workbench
too:

1. Escape sequences go first and control characters second. Today the order is
   the other way round, so the BEL that ends an OSC is gone before the sequence
   is looked for, and its body stays as text or good text after it is lost.
2. The control characters are C0, DEL and C1 (U+0080 to U+009F). Today C1 stays.

| In the text | After the cleaning |
|-------------|--------------------|
| A CSI, such as a colour | Removed whole |
| An OSC ended by BEL, or by ESC and a backslash | Removed whole, body included |
| An OSC with no end on its line | Its introducer is removed and its body stays as plain text, so it hides no later line |
| Any other escape sequence | The escape character is removed, and what follows may stay as plain text |
| A C1 character, one that opens a sequence included | Removed; the text after it stays |
| A tab or a line break | Kept in a command's output. One space in a one-line field: a name, a description, a log message, a refusal |
| A carriage return | The shared cleaning keeps it, as today. The deviceview package then turns it, alone or with the line feed after it, into one line break in a command's output, and into one space in a one-line field |

A stream holds back the end of a chunk that may be unfinished: the start of a CSI
or an OSC, a carriage return, or a character whose bytes are split. It joins it
to the next chunk and cleans both together. It holds 256 bytes at most. A longer
start, one that meets a line break, and one still held when the stream ends are
cleaned as an unfinished sequence, so none grows or hides a later line.

These 256 bytes are the limit of AC-26's words "removed whole, their body
included, also when two chunks split one". A split OSC whose start is longer
loses its introducer, and its body stays in the terminal or the table as plain
text. That text is harmless, because the scripts write it with `textContent`.

The pages then draw the text in one of two ways. A template escapes it, attributes and
addresses included. The scripts write rows of a stream and terminal output with
`textContent` and never as markup. The one place that takes markup from an
answer is `fleet-terminal.js`, which takes the entry that the hub's own template
drew, with the device's text already escaped.

### Interface history
The hub's configuration selects interfaces for each device with
`interface-history`, a leaf-list of at most 64 names in the device's client
entry. A device declared in several server blocks carries the same list in
each, as its labels do. A name is at most 64 bytes of letters, digits and
`. _ - : / @`, so an encoded entry has a known largest size.

The device says in its configuration fetch that it can report interfaces. The
hub then answers with the selected names, in both successful forms of that
answer, and through the notice that carries a changed sample interval today. A
hub with no selection answers nothing new. Only after such an answer does the
device add the `interfaces` block to its next report: the names, the four
counters, the counter generation and one observation time. The report may then
be 32 KiB. The hub accepts the block, and the larger size, only on a session it
answered so, and refuses a name it did not select. An interface that does not
exist, or whose counters were not read, is left out, and that is a gap. A
report that holds only interface entries is sent too.

The hub derives rates from two observations of the same name and generation,
using the device's observation times. Anything else starts a new baseline and
leaves a gap: a changed generation, a decrease, a time that does not advance,
an interval longer than three sample intervals, or a new session.

| Bound | Value |
|-------|-------|
| Interfaces for each device | 64 |
| Points | 1 minute for 1 day, then 15 minutes to the configured retention, 7 days at most |
| Bytes for each device's interfaces | `device-interface-budget-bytes`, 1 MiB by default |
| Bytes for all interfaces of the hub | `interface-budget-bytes`, 512 MiB by default, inside `hub-budget-bytes` |

Whole-device series come first. When the hub reaches its total budget, it
evicts the oldest interface buckets before any whole-device bucket. When a new
series cannot hold its smallest state, it is refused and reported once.
Interface points are stored under keys of their own beside the device's
existing history, in the same five-minute checkpoint, and the record that
deletes a device's history names them. An interface removed from the selection
keeps its points until they age out, and the query says that it is no longer
selected.

`show fleet sample interface | limit device <name> | limit interface <name>`,
with the time keys of `show fleet sample series`, answers one row per point:
the time, the four rates with their units in the key names, the two drop
counts, and a mark on the point after a gap. It checks the caller's sight of
the device first, so a refused caller cannot learn whether an interface exists.
It keeps the limits of the existing series command, 4,096 rows and 4 MiB, and
states the covered range. `show fleet sample storage` counts the interface
series apart.

### The relay grant
`RelayGrantPart` reads two fields that Fleet-9 WP2 adds to `show fleet devices`,
for its answer over the estate, and to `show fleet device`, for one device. It
reads `relay-grant` first. `granted` gives the profile that `relay-profile`
names, `not-granted` is "none", and `not-known` is "not reported": the device
never connected, or its software does not know the relay. A missing field or
another word is "not reported" too. A profile that is itself named `none` is
therefore shown as granted. Only the profile's name is shown.

### Changed-Wire Census

**Search evidence:** the implemented report is in `pkg/fleet/sample.go`, `internal/component/iface/fleet_samples.go`, `internal/component/managed/hub/fleet_sample_sources.go`, `internal/component/managed/sample.go`, `internal/component/managed/hub/fleet_report.go`, `internal/component/managed/hub/managed_history.go` and `internal/component/managed/cmd_history.go`. The sample interval, whose route the selection follows, was searched in `internal/component/managed/client.go`, `internal/component/managed/hub/managed.go`, `internal/component/managed/hub/managed_serve.go` and the bootstrap reader in `cmd/ze/ze_core_start.go`.

| Wire | Role | Carrier | Source evidence | Disposition |
|---|---|---|---|---|
| Config-fetch interface-history support | writer | Device `fetchConfigWithin` | `internal/component/managed/client.go` | Say it on a live managed connection. Bootstrap does not collect interface history. |
| Config-fetch interface-history support | reader | Hub `ManagedServer.handleRequest` | `internal/component/managed/hub/managed_serve.go` | Keep it for the authenticated session only. |
| Config-fetch selection | writer | Hub `ManagedConfigService.HandleConfigFetch` | `internal/component/managed/hub/managed.go` | Answer the names on either successful form, at each place that answers the sample interval. |
| Config-fetch selection | reader | Steady-state device fetch and bootstrap | `internal/component/managed/client.go`; `cmd/ze/ze_core_start.go` | The steady-state sampler uses it. Bootstrap and old devices ignore the field. |
| Device-local `show fleet source iface` optional interface block | writer | `fleetSampleTracker` | `internal/component/iface/fleet_samples.go` | Answer the four counters, the generation and the observation time for the names asked, across the plugin RPC boundary. |
| Device-local `show fleet source iface` optional interface block | reader | The daemon's proxy, `fleetSourceOf` | `internal/component/iface/cmd/interface_rate.go` | It decodes the plugin's answer and encodes it again, so it must carry the asked names in and the block out. |
| Device-local `show fleet source iface` optional interface block | reader | `FleetSampleCollector` | `internal/component/managed/hub/fleet_sample_sources.go` | Validate against the selection, under the larger size of a negotiated session. |
| Sample report optional interface block | writer | `sessionSampler` | `internal/component/managed/sample.go` | Send only after agreement, also when no scalar figure exists. |
| Sample report optional interface block | reader | Sample report receiver, then `ManagedHistoryStore` | `internal/component/managed/hub/fleet_report.go`; `internal/component/managed/hub/managed_history.go` | Apply the size of the session, decode and check names, then derive rates and charge both interface budgets. |
| Interface history records | writer | The store's checkpoint and its delete record | `pkg/zefs/keys.go`; `internal/component/managed/hub/managed_history.go` | New bounded keys. A delete record covers both kinds. |
| Interface history records | reader | The store's load | `internal/component/managed/hub/managed_history.go` | A store written before them loads unchanged. |
| Added keys of `show interface`, `show interface rate`, `monitor interface rate`, `show host`, `show rib bgp` | writer | The handler of each. For `show rib bgp` it is BGP's `ribSummary`, behind the provider | `internal/component/iface/iface.go`; `internal/component/iface/rate.go`; `internal/component/host/show_tree.go`; `internal/component/bgp/plugins/rib/rib_commands.go` | Keys are added. None changes its meaning or goes away. |
| Added keys of `show interface`, `show interface rate`, `monitor interface rate`, `show host`, `show rib bgp` | reader | The daemon's `everyRate` and `oneRate`, for the two rate commands | `internal/component/iface/cmd/interface_rate.go` | They decode the plugin's rows into the type the plugin wrote and encode them again, so the keys pass through. |
| Added keys of `show interface`, `show interface rate`, `monitor interface rate`, `show host`, `show rib bgp` | reader | BGP's provider of `show rib`, `forwardRibRoutes`, and the columns it declares | `internal/component/bgp/plugins/cmd/rib/rib.go` | It passes the answer on as the plugin gave it. Its column order for the summary gains `families`, so text and table output place the key. |
| Added keys of `show interface`, `show interface rate`, `monitor interface rate`, `show host`, `show rib bgp` | reader | The deviceview package | `internal/component/web/fleetui/deviceview/deviceview.go` | An absent key is "Not reported". Every other reader ignores a key it does not know. |
| `relay-grant` and `relay-profile` of `show fleet devices` and `show fleet device` | writer | The device row, `rowForDevice` | `internal/component/managed/cmd_devices.go` | Fleet-9 WP2 adds both. This spec does not change the file. |
| `relay-grant` and `relay-profile` of `show fleet devices` and `show fleet device` | reader | The deviceview package | `internal/component/web/fleetui/deviceview/deviceview.go` | A missing field or an unknown word is "Not reported". |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Web to hub daemon | `web.RouteDeps.Dispatch`, and a new streaming dispatcher beside it | No |
| Hub to device | The command relay of `fleet-9` | No |
| Interface plugin to device daemon | The source answer over the plugin RPC | No |

### Integration Points
- The System tab reads timestamped inventory and health from the hub. Each live section uses the relay for that device and caller. A missing grant or an offline device produces the appropriate section refusal; hub-held sections remain available.
- `cmd/ze/hub/service_web.go` fills the two new fields of `RouteDeps`: the streaming dispatcher, which it has for the local command line, and the session check.
- The sample build answers every changed and new method, so its pages, its `.wb` tests and `fleet-ui-2`'s registry walk keep working.

## Risks & Assumptions

| Risk | Answer |
|------|--------|
| Fleet-9 audits every relayed request on both sides, and an open tab could fill both bounded logs | No request is exempt, and the tabs ask less often: at most 24 entries an hour for each open tab, and none started while it is hidden (AC-24). Package 12 measures the rate. Many open tabs still add up, so the audit guide states the figure for one, from which an administrator can size the log |
| On a device with many interfaces the interface monitor reaches 4 MiB before its five minutes, so the figures and states stand still until the next start | Each says its time and is drawn as old (AC-25), and Refresh starts a new monitor. Package 7c measures how many interfaces fill five minutes and states the number in the web guide |
| Two operators with streams leave two slots for everybody | The web's own limit keeps those two free, and Interfaces tabs hold one stream at most. A CLI user can still take them, and the busy state then says so |
| A device answers a list larger than the page's bound | Each decoder stops at the bound of `source_views.go`, and the table says that it was cut |
| Hostile text in a device answer or log line | "Text from a device": it is cleaned where it is decoded, templates escape it, and the scripts write text and never markup (AC-26) |
| A command the tabs ask is retired later, and its sub-tab vanishes without a word | `TestDeviceTabCommandsResolve` reads every declared line against the shipped command tree |
| A secret typed in the Console reaches the hub's authorization server and, when no credential keyword stands before it, its accounting server | It is what every command typed on a Ze router does, and AC-16 names it. The web, authorization and audit guides say which servers see a line |
| An account removed on a RADIUS or TACACS+ server keeps its open login | AC-13 gives the bounds: five minutes for a console monitor and 24 hours for the session. The authorization guide states them, with the way to end the device access at once: take the fleet rights from the hub profile that the account's logins map to, which every other account of that profile loses too |
| An older device whose data plane stopped answering repeats its last figures as if they moved | The tab says that this device cannot report it (AC-25). The answer is a newer version on the device |
| The budget holds less than seven days for 64 busy interfaces | The coverage in every answer says what was kept. Package 9 measures the charged size at the full bound and states it in the guide |

| ID | Assumption | Based on | If wrong | Validated by | State |
|----|------------|----------|----------|--------------|-------|
| A-1 | A device and its hub may run different versions | The umbrella's A-4 | The unsupported states are dead code, and nothing else changes | AC-11 and AC-20 tests with an older answer | open |
| A-2 | Fleet-9 WP8 exports `AuthorizeFleetRelayClass`, the `console` class included | `spec-fleet-9-device-command-relay` AC-28 (`internal/component/managed/hub/fleet_visibility.go`) | The Console could not check its class; package 6 stops and reports it | Reading WP8 when it lands | open |
| A-3 | A finite and a streamed relay call carry a deadline the caller may shorten | The same spec, "The relay on the channel": every request carries one | The hub ends the request's context at the same time, which cancels the operation | Package 4 | open |
| A-4 | The page library's browser copy can be turned off for one page | No fleet or web template sets it today | The terminal is emptied before the page is left | `test/web/fleet-device-console-live.wb` reads browser storage after leaving the page | open |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| The System tab of a reporting device | → | the inventory-health part, the System tab sections | `test/web/fleet-device-live.wb` |
| The Interfaces, Routing and Logs tabs of a connected device | → | the deviceview package over the relay | `test/web/fleet-device-live.wb` |
| A finite line and a monitor typed in the Console | → | the console handlers, the relay's run and monitor forms | `test/web/fleet-device-console-live.wb` |
| A selected interface on a sampling device | → | negotiation, the interface block, the store, `show fleet sample interface` | `test/managed/fleet-interface-history.ci` |
| `monitor log` typed at a device | → | the streaming handler over the log ring | `test/plugin/monitor-log.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestInterfaceRateMeasured` | `internal/component/iface/rate_test.go` | AC-11: first reading, counter decrease and a measured zero are told apart | |
| `TestInterfaceRateState` | same | AC-25 on the device: both states come from the reading of the rates, an unread administrative state is absent, and with no reading yet the read is refused with the reason | |
| `TestInterfaceRateOldReading` | `internal/component/iface/rate_command_test.go` | AC-25 on the device: with a test clock, a reading of exactly five seconds is answered and one just over is refused with its time. The read of one interface then says that the reading is old, and says that an interface is unknown only for a name the reading does not hold | |
| `TestInterfaceRateColumnOrder` | `internal/component/iface/cmd/interface_rate_test.go` | The declared columns of `show interface rate` and of `monitor interface rate` are both `name`, `state`, `admin-state`, the four rates and `rates-measured`, in that order | |
| `TestListRatesKeepsOldReading` | `internal/component/iface/rate_test.go` | With a backend that fails for a minute of a test clock, `ListRates` and `GetRate` still answer the last rates, with the time of the reading they came from | |
| `TestRateFeedSurvivesStalledReading` | `internal/component/iface/rate_feed_test.go` | The real tracker and the real traffic service: the backend stops answering and the last reading is a minute old. The subscriber still receives the last rates at each tick, never an empty list, and the snapshot still holds the interface that `show traffic-stat` limits to. It goes red when `ListRates` refuses an old reading | |
| `TestActiveAttackSurvivesStalledReading` | `internal/plugins/ddos/detect/detector_test.go` | The detector, fed what the test above proves the feed gives: the same rates repeated for longer than its clear checks need. An active attack is not declared over, and an idle baseline takes no zero. As the control, empty lists for the same time do end the attack | |
| `TestInterfacePageMarksOldRates` | `internal/component/web/page_interfaces_test.go` | On the workbench's interface list and counter list: a reading of five seconds shows its figures, and one just over shows the time of the reading and no figure | |
| `TestNormalizeOutputRemovesSequencesFirst` | `internal/component/web/handler_tools_test.go` | AC-26, each row of the table of "Text from a device" that the shared cleaning covers: a CSI, an OSC ended each way with good text after it, one with no end on its line, a stray escape character, C1, DEL, and the tab, line break and carriage return that stay | |
| `TestInterfaceInfoAdminStateJSON` | `internal/component/iface/iface_test.go` | AC-11: up, down and unread, written and read back | |
| `TestShowHostResources` | `internal/component/host/show_tree_test.go` | AC-1, AC-11: an unread figure is absent, and the hub sample's CPU baseline does not move | |
| `TestRIBSummaryFamilies` | `internal/component/bgp/plugins/rib/rib_commands_test.go` | AC-1: per-family rows add up to the totals | |
| `TestPingSourceAddress` | `internal/component/ping/cmd/ping_test.go` | The source is an address of the device in the default instance; another address, one of a named instance included, is refused | |
| `TestLogRingReadAfter` | `internal/core/slogutil/ring_test.go` | AC-21: order, bound, and the count of rotated entries across both severity rings | |
| `TestMonitorLog` | `internal/plugins/log/cmd/handlers_test.go` | AC-21, AC-6: first block, new lines, the lost count, end with the context | |
| `TestDeviceTabCommandsResolve` | `cmd/ze/hub/fleet_deviceview_commands_test.go` | AC-1, AC-4: every command line that a registered section, sub-tab or tool declares resolves in the shipped command tree with no word left over, its pipes and `limit` keys declared, its class matching what it changes, and each stream registered as one. A planted `show bgp rib \| summary` fails it | |
| `TestStreamSessionStillValid` | `internal/component/web/auth_test.go` | AC-13: sign-out of a local and of a remote account, a local account removed or changed, withdrawn login service, expiry, an unreadable user list, and Basic credentials refused. A remote account that its server removed stays valid until its expiry, as AC-13 permits | |
| `TestDeviceViewRefusesWithoutViewer` | `internal/component/web/fleetui/deviceview/deviceview_test.go` | AC-14: every method, with no viewer and with an empty account | |
| `TestDeviceViewCallerPerRequest` | same | AC-14: two accounts at once on one device | |
| `TestDeviceViewMissingFigures` | same | AC-11, each figure, with an older device's answer too | |
| `TestDeviceViewFailureStates` | same | AC-3, AC-4, AC-7, AC-17: offline, not granted, unknown command, deadline, unauthorized, busy | |
| `TestDeviceViewBounds` | same | Each list at its bound and one over | |
| `TestDeviceViewHostileText` | same | AC-26: markup, a script, control characters (C1 included) and escape sequences in each text field of each answer and in a refusal; a tab, a carriage return and a line break in a one-line field and in a command's output; and a stream where two chunks split a CSI, an OSC ended by BEL, a carriage return with its line feed and a C1 character, where a sequence never ends, and where the start of a split OSC is longer than 256 bytes, whose body then stays as plain text | |
| `TestDevicePagesDrawDeviceTextAsText` | `internal/component/web/fleetui/device_test.go` | AC-26: every tab, header, panel and tool overlay drawn from such answers holds no element and no attribute that came from them, and a hostile name in an address or a tool request is one encoded value | |
| `TestFleetScriptDrawsDeviceTextAsText` | `internal/component/web/testing/fleet_repeat_integration_test.go` | AC-26, in a real browser over the shipped scripts: interface and log rows drawn from a stream, and terminal output, whose text holds markup and a script. The text is visible as typed, no element is added and the script does not run | |
| `TestRelayGrantPartStates` | same | Granted, not granted, not known, a word it does not know, a row with neither field, and a granted profile that is itself named `none` | |
| `TestDeviceTabRelayRequestBound` | same | AC-24: for every registered section and sub-tab, the requests a counting relay receives when the page opens, when each address the page repeats is asked as often as its markup says over an hour of a test clock, and after a Refresh, against the table. None is over 24 an hour, the markup carries the one interval constant, no relayed section and no side panel with relayed content is a region of the event stream, and a section registered with a shorter interval or more requests fails | |
| `TestFleetRepeatOnlyWhileVisible` | `internal/component/web/testing/fleet_repeat_integration_test.go` | AC-24, and AC-6 for repeated reads, in a real browser, over the shipped script and a page whose markup says one second: requests while visible, none while hidden, one when a read that fell due becomes visible, no stream opened while hidden, and none after the section left the page | |
| `TestInterfaceMonitorFigures` | `internal/component/web/fleetui/deviceview/stream_test.go` | AC-24, AC-11: samples become figures, a zero that was not measured is not reported, a sample cut by the 4 MiB is dropped, no sample for 10 seconds marks the time, no second start within five minutes after a 4 MiB end, the read form with no free stream, no reopening after another end | |
| `TestInterfaceMonitorStates` | same | AC-25: each state follows the next sample; the time and the old look after 10 seconds without a sample, after each end, for an interface a sample leaves out, and for a device whose samples carry no state. A device whose rows carry no `rates-measured` makes the tab say that it cannot report when its figures stop moving, from its first sample and in the read form; a device whose rows carry it never does | |
| `TestDeviceStreamEnds` | `internal/component/web/fleetui/deviceview/stream_test.go` | AC-12, AC-13, AC-18: every row of the table of stream ends, with the producer joined and the count given back | |
| `TestDeviceStreamRights` | same | AC-13: over an authorizer that counts its requests and an accountant that must receive nothing after the opening, a five-minute stream checked each second asks the remote server when it opens, after an authentication change and at most once more. A refusal, or an error, ends it. A second opening asks again in full | |
| `TestDeviceStreamLimit` | same | AC-17, AC-16: the third stream refused without the line of a running monitor, and one admitted after an end | |
| `TestEveryAbsentPartRendersNotAvailable` | `internal/component/web/fleetui/absent_walk_test.go` (`fleet-ui-2`'s) | AC-23: the walk with each of the three parts absent and failing. It gains `InterfaceHistoryPart` as one more part, and no exemption and no softer judgment. `TestSampleRegistersEveryPart` (`internal/component/web/fleetui/sample/register/register_test.go`) and `TestSecondPartRegistrationPanics` (`internal/component/web/fleetui/source_parts_test.go`) gain the same part | |
| `TestAbsentPartOffThePages` | `internal/component/web/fleetui/unavailable_test.go` (`fleet-ui-2`'s) | AC-23: the console, completion, stream and tool routes, each with its part absent and failing, answer the state or the error text and reach no device | |
| `TestSystemTabShowsReportedInventory` | `internal/component/web/fleetui/device_test.go` | AC-8 | |
| `TestDeviceTimedSectionsRefreshOnTheirInterval` | same | AC-24. The test exists and expects 10 and 5 seconds. It expects the one five-minute constant and the visible condition instead, with a `ze-test-judge` verdict | |
| `TestInterfaceFigureNotReported` | same | AC-11: the cells and the sort order | |
| `TestRoutingSubTabsFollowAnswers` | same | AC-4: unknown, not running and failed protocols; a refresh asks one sub-tab | |
| `TestDeviceToolRequests` | `internal/component/web/fleetui/device_tool_test.go` | Unknown tool, a name that carries a pipe or a quote, class, a tool of a class the operator lacks that is not drawn on the row and is refused when posted (AC-9 of the umbrella), GET refused, a flush and a teardown without confirmation that get their question and reach no device, and the old `device-tool` fragment gone. Each read tool of a peer with no configured name reaches the device as `limit ip` with its address. For the ping destination and for its source alike: text that is no address, an address with a zone, a pipe or a quote in either, and a valid address that reaches the command in the hub's own writing | |
| `TestConsoleClassAndMode` | `internal/component/web/fleetui/console_test.go` | AC-15: console class, Read, Operate, no automatic repeat | |
| `TestConsoleKeepsNoSecret` | same | AC-16: URL, logs, audit entry and headers, with a marked line. With a recording authorizer and accountant on the hub: for a line with a credential keyword, the value after it is in no start and no stop record, the authorizer receives the line as typed, and neither receives any output | |
| `TestConsoleCompletionOnRequest` | `internal/component/web/testing/fleet_repeat_integration_test.go` | AC-5 and AC-24 for the Console, over the shipped terminal script: typing sends no request, Tab sends one, `?` sends help, and `?` inside an open quote is typed | |
| `TestInterfaceHistorySelection` | `internal/component/config/loader_extract_test.go` | AC-10: 64 accepted, 65 refused with the device's name, lists that differ between server blocks, bad names | |
| `TestSampleReportInterfaceBlock` | `pkg/fleet/sample_test.go` | AC-20: absent block gives the same bytes; bounds; duplicate and bad names | |
| `TestFleetSourceInterfaceBlock` | `internal/component/iface/fleet_samples_test.go` | AC-9: only the asked names; unread counters left out; generation change | |
| `TestSamplerInterfaceNegotiation` | `internal/component/managed/sample_test.go` | AC-19, AC-20: no block without agreement; a report with interfaces alone; a changed selection | |
| `TestReportReceiverInterfaceBlock` | `internal/component/managed/hub/fleet_report_test.go` | AC-20: size and block refused on a session that did not agree; an unselected name | |
| `TestInterfaceSeriesRates` | `internal/component/managed/hub/managed_interface_history_test.go` | AC-9: distinct rates, and each cause of a gap | |
| `TestInterfaceSeriesBudgets` | same | AC-10: both budgets, whole-device history kept, minimum state refused, measured size at 64 | |
| `TestInterfaceSeriesRestartAndRemoval` | same | AC-9, AC-22 | |
| `TestShowFleetSampleInterface` | `internal/component/managed/cmd_history_test.go` | AC-9: same refusal for an unseen device with and without that interface; range and row bounds | |
| `TestInterfaceChartFragment` | `internal/component/web/fleetui/interface_chart_test.go` | AC-9: device, interface, range, gaps and coverage | |
| `TestShippedZeLinksNoDeviceView` | `cmd/ze/fleet_sample_absent_test.go` | AC-19 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fleet-device-live` | `test/web/fleet-device-live.wb` | AC-1 to AC-4, AC-6 to AC-8, AC-11, AC-21 on a real hub with one connected device. AC-24: the Interfaces tab stays open until its figures moved 60 times; the audit logs of the hub and of the device then hold the three entries of the opening and no more. AC-25: the state cells carry the time of a sample, not that of the read | |
| `fleet-device-console-live` | `test/web/fleet-device-console-live.wb` | AC-5, AC-12, AC-13, AC-15, AC-16. AC-24: a line typed letter by letter adds no audit entry on either side, and the Tab after it adds one on each | |
| `fleet-interface-history` | `test/managed/fleet-interface-history.ci` | AC-9, AC-10, AC-20, AC-22 | |
| `monitor-log` | `test/plugin/monitor-log.ci` | AC-21 at the device's own command line | |
| `TestFleetPagesNarrowAndKeyboard` | `internal/component/web/testing/fleet_pages_integration_test.go`, which `fleet-ui-2` package 10a creates | AC-7 (narrow windows) and AC-8 (the keyboard) of the umbrella, on the System, Interfaces, Routing, Logs and Console tabs | |

## Files to Modify

- `pkg/fleet/sample.go` - the optional interface block of the report and of the source snapshot, its bounds and its checks.
- `pkg/fleet/envelope.go` - the capability in the fetch request and the selected names in its answer.
- `pkg/zefs/keys.go` - the keys of the interface history records.
- `internal/component/managed/client.go` - says the capability and reads the selection wherever it reads the sample interval.
- `internal/component/managed/sample.go` - collects the selected observations on sessions that agreed.
- `internal/component/managed/cmd_history.go` - the per-interface query and the storage counts.
- `internal/component/managed/limit_keys.go` - the `interface` key.
- `internal/component/managed/register.go` - registers the query.
- `internal/component/managed/register_value_kinds.go` - the interface name kind.
- `internal/component/managed/yang/ze-managed-cmd.yang` - declares the query.
- `internal/component/managed/hub/managed.go` - answers the selection.
- `internal/component/managed/hub/managed_serve.go` - keeps what each session agreed.
- `internal/component/managed/hub/fleet_report.go` - the session's report size and the block's checks.
- `internal/component/managed/hub/fleet_sample_sources.go` - collects and validates the interface block.
- `internal/component/managed/hub/managed_history.go` - admission, budgets, checkpoint, load and deletion call the interface store.
- `internal/component/plugin/yang/ze-plugin-conf.yang` - `interface-history` in the client entry, and the two budgets.
- `internal/component/plugin/types.go` - carries the selection and the budgets, and their checks.
- `internal/component/config/loader_extract.go` - extracts and validates them.
- `internal/component/iface/iface.go` - `admin-state`, `rates-measured`, `state` and `admin-state` on the rate row, and the time of its reading, which stays out of the JSON.
- `internal/component/iface/rate.go` - says whether a rate was measured, copies the two states, puts the time of the reading beside each rate, and holds the function with the five-second limit.
- `internal/component/iface/rate_command.go` - refuses a missing or old reading, with the reason, and tells it from an unknown interface.
- `internal/component/iface/dispatch.go` - the comments of `ListRates` and `GetRate` alone: they answer the last reading whatever its age, with its time, and a reader that shows a rate asks the limit. Their behavior does not change.
- `internal/component/iface/export_test.go` - lets the external test of the feed install a tracker with a stalled reading.
- `internal/component/web/page_interfaces.go` - the interface list and the counter list mark an old rate with its time.
- `internal/component/iface/rate_test.go`, `internal/component/iface/rate_command_test.go`, `internal/component/web/page_interfaces_test.go`, `internal/component/web/handler_tools_test.go`, `internal/plugins/ddos/detect/detector_test.go` - the tests named above. No code of the traffic service or of the DDoS detector changes.
- `internal/component/iface/yang/ze-iface-interface-cmd.yang` - the help of both rate commands.
- `internal/component/iface/fleet_samples.go` - the per-interface counters, time and generation.
- `internal/component/iface/cmd/interface_rate.go` - carries the asked names and the block.
- `internal/component/iface/cmd/show_interface.go`, `internal/component/iface/cmd/register_rate.go` - the declared column orders of `show interface rate` and `monitor interface rate` gain the new keys, in the order that `docs/architecture/cli/output-and-pipes.md` asks: `name`, then `state` and `admin-state`, then the four rates, then `rates-measured`. `internal/component/iface/cmd/interface_rate_test.go` holds the test of both orders.
- `internal/component/host/show_tree.go`, `internal/component/host/inventory.go`, `internal/component/host/fleet_samples_linux.go`, `internal/component/host/fleet_samples_other.go` - the `resources` branch.
- `internal/plugins/host-cmd/yang/ze-host-cmd.yang`, `internal/plugins/host-cmd/cmd/show_host.go` - the help that lists the branches of `show host`, and the short name of the new one.
- `internal/component/bgp/plugins/rib/rib_commands.go` - the family rows of the summary.
- `internal/component/bgp/plugins/cmd/rib/rib.go` - the place of `families` in the columns of the provider's summary.
- `internal/component/ping/cmd/ping.go`, `internal/component/config/yang/coreyang/ze-types.yang` - the `source` argument, declared in the grouping `ping-input`.
- `internal/component/web/fleetui/sample/register/register.go` - registers the sample as the interface history part too.
- `internal/core/slogutil/ring.go` - the bounded read after a sequence.
- `internal/plugins/log/cmd/handlers.go`, `internal/plugins/log/cmd/register.go`, `internal/plugins/log/yang/ze-log-cmd.yang` - the log monitor command and its declaration.
- `internal/component/web/webroute.go` - the streaming dispatcher and the session check in `RouteDeps`.
- `internal/component/web/auth.go` - hands the session of the request to a stream, over the question that `fleet-ui-9` 9a adds, and refuses a stream to a login without a session.
- `internal/component/web/handler_tools.go` - the cleaning removes escape sequences first and control characters second, C1 included, ends an OSC at its line, and is exported.
- `cmd/ze/hub/service_web.go` - fills the two fields.
- `internal/component/web/fleetui/source_views.go` - a `Fact` for each value a device can leave out, the streamed operation, one protocol at a time.
- `internal/component/web/fleetui/source_history.go` - the interface history part.
- `internal/component/web/fleetui/source_errors.go`, `internal/component/web/fleetui/shell_states.go` - the busy state.
- `internal/component/web/fleetui/handler_device_console.go` - class, mode, completion and the streamed answer.
- `internal/component/web/fleetui/handler_device_system.go` - hub-held and live sections apart.
- `internal/component/web/fleetui/handler_device_interfaces.go` - missing figures, the monitor's figures and states with their time, tools and the panel's chart.
- `internal/component/web/fleetui/handler_device_routing.go` - registered sub-tabs, peer detail and tools.
- `internal/component/web/fleetui/handler_device_logs.go` - the follow and its pause.
- `internal/component/web/fleetui/handler_chart.go` - the interface chart fragment.
- `internal/component/web/fleetui/register_device_pages.go`, `internal/component/web/fleetui/register.go` - the new routes and fragments.
- `internal/component/web/fleetui/page_device.templ`, `internal/component/web/fleetui/component_terminal.templ` - the follow controls, the Refresh button with the five-minute and visible conditions, the tool overlay, the class choice and the running entry.
- `internal/component/web/fleetui/shell.templ`, `internal/component/web/fleetui/shell_view.go`, `internal/component/web/fleetui/handler_shell.go` - a side panel with relayed content is no region of the event stream.
- `internal/component/web/fleetui/assets/fleet.js` - repeats a read only while visible, at the interval the markup gives, and opens, draws and stops the streams of the Interfaces and Logs tabs.
- `internal/component/web/fleetui/assets/fleet-terminal.js` - streams, stop on leaving, bounded output, and completion and help on Tab or `?` alone.
- `internal/component/web/fleetui/device_test.go` - the interval test expects the five-minute constant.
- `internal/component/web/fleetui/assets/fleet-chart.js` - the interface series and its gaps.
- `internal/component/web/fleetui/sample/console.go`, `internal/component/web/fleetui/sample/views.go`, `internal/component/web/fleetui/sample/history.go` - the sample answers the changed methods and the new part, and fills every new place.
- `docs/architecture/fleet-config.md` - the negotiation, the block and the store.
- `docs/architecture/fleet-interface.md` - live, retained and streamed results, when a relayed section reads, why its page is `Static`, how text from a device is drawn, and the fragment table without `device-tool`, whose place the tool route takes.
- `docs/features/interfaces.md` - the two rate commands refuse a reading older than five seconds and the workbench marks it; the traffic service and the gauges keep the last one.
- `docs/architecture/web-workbench-pages.md` - how the interface list and the counter list mark an old rate.
- `docs/architecture/traffic/traffic-usage-monitor.md` - the service repeats the last rates while a reading fails, and why its feed must never turn empty then.
- `docs/architecture/fleet-interface-history.md` - bounds, budgets and the query.
- `docs/architecture/web-interface.md` - that a fleet stream ends with its session.
- `docs/architecture/api/commands.md` - the log monitor and the added keys.
- `docs/architecture/zefs-format.md` - the new keys.
- `docs/guide/fleet-config.md`, `docs/guide/web-interface.md`, `docs/guide/authorization.md`, `docs/guide/audit.md`, `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md` - the selection, the tabs, the three rights, the audit rate and the commands. The web, authorization and audit guides also say which authorization and accounting servers see a console line, and the authorization guide says how long a login lasts after a remote server removed its account.
- `docs/guide/fleet-interface.md` - the sections "Device tabs" and "Console" of the guide page that `fleet-ui-2` package 3b creates. Package 4 starts "Device tabs" with the System tab, 5a adds the Interfaces and Routing tabs with Refresh, 5b the tools of a row, 7b the Logs tab, 7c the moving interface figures and 11 the interface chart. Package 6 starts "Console" with finite lines, Read and Operate, and 7a adds the monitors.

## Files to Create

- `cmd/ze/hub/register_fleet_ui_deviceview.go` links the live device provider in builds that carry the web and the fleet interface tags and do not carry the sample.
- `cmd/ze/hub/fleet_deviceview_commands_test.go` reads every command the tabs declare against the shipped command tree. It carries the tags of the hub file above.
- `internal/component/iface/rate_feed_test.go`, in the external test package, runs the tracker with the traffic service over a stalled reading.
- `internal/component/web/fleetui/deviceview/register.go` registers the three parts, the tools and the routing sub-tabs.
- `internal/component/web/fleetui/deviceview/deviceview.go` runs the fixed commands for the viewer and decodes their answers.
- `internal/component/web/fleetui/deviceview/stream.go` runs one stream and its checks.
- `internal/component/web/fleetui/deviceview/deviceview_test.go` and `internal/component/web/fleetui/deviceview/stream_test.go`.
- `internal/component/web/fleetui/handler_device_tool.go` runs a registered tool.
- `internal/component/web/fleetui/device_tool_test.go`, `internal/component/web/fleetui/console_test.go`, `internal/component/web/fleetui/interface_chart_test.go`.
- `internal/component/web/testing/fleet_repeat_integration_test.go` proves in a browser that a hidden tab starts nothing, that typing in the Console sends nothing and that hostile text from a device stays text. The first of packages 5a and 6 creates it, and 7a, 7b and 7c add to it.
- `internal/component/managed/hub/managed_interface_history.go` holds the interface series and their budgets, with `internal/component/managed/hub/managed_interface_history_test.go`.
- `test/web/fleet-device-live.wb` checks tab data, refusal and cancellation.
- `test/web/fleet-device-console-live.wb` checks the console on a real device.
- `test/managed/fleet-interface-history.ci` proves old/new peer negotiation, separate interfaces, restart, bounds and coverage while the panel is closed.
- `test/plugin/monitor-log.ci` proves the command at the device.

## Design presentation

### What changes

The device tabs work on a real estate. Inventory and health come from what the
hub holds. Everything live comes through the device relay, under the account of
the operator who asked. The interface panel shows a traffic and drop chart that
the hub collected for the interfaces its configuration selects, even while no
page was open. The Console runs finite commands and monitors.

The device itself gains small things: `monitor log`, a `source` for `show ping`,
and a few facts in existing answers, so a page can tell "zero" from "not
measured" and a live state from an old one. A rate reading older than five
seconds is refused by the two rate commands and marked with its time on the
workbench's interface pages. The traffic service, the DDoS detection it feeds,
`show traffic-stat` and the Prometheus gauges keep the last rates while a
reading fails, as today, so a failed reading never ends an active defence.

### Limits to know

- A line typed in the Console reaches the hub's own TACACS+ servers, and the
  device's, as every command typed on a Ze router does. The authorization server
  sees it as typed. The accounting server sees it with the word after a
  credential keyword masked, and any other secret in full.
- An account removed or changed on a RADIUS or TACACS+ server keeps its open web
  login, 24 hours at most, because no server tells the hub. A monitor in its
  Console ends after five minutes at most.
- An older device cannot say when its interface figures stop moving. The tab
  says so.

### Before and after

| Before | After |
|--------|-------|
| The tabs show sample data in the prototype build only | A real hub shows its devices. An offline device still shows its last hardware report, with its time |
| An interface with no measured rate reads 0 | It reads "Not reported" |
| An open System or Interfaces tab asks again after 10 or 5 seconds | It asks every five minutes and on Refresh, and only while visible. Interface figures and states move every second from one stream, and an old one shows its time. An older device repeats old figures without a word, so for it the tab says that it cannot report when they stop moving |
| A monitor cannot run in the Console | Its first line shows at once, and leaving the tab stops it on the device |
| A web stream would outlive the login that opened it | A fleet stream ends within 2 seconds of a sign-out, of a local account's removal or change, or of a right withdrawn in the hub's configuration. For an account that a RADIUS or TACACS+ server holds, "Limits to know" gives the bounds |
| A row tool shows a message that nothing ran | It runs on the device, and its answer opens over the table |
| A device's state-changing command and a read look the same in the Console | The operator chooses Operate, and only if allowed |
| No history for one interface | Up to 64 selected interfaces for each device, seven days at most |

### Alternatives set aside

| Alternative | Why not |
|-------------|---------|
| A direct browser connection to the device | It cannot reach devices behind NAT, and it would be a second path with its own login |
| Buffering a whole command before showing it | A monitor would show nothing and could not be stopped |
| Reading host figures from `show fleet source host` | It moves the CPU baseline of the hub's retained samples, so an open tab would corrupt the history |
| One follow stream shared by several operators | One operator's lines would reach another whose rights were not checked |
| Trying a refused Read line again as Operate | A state change would happen that the operator did not ask for |
| Keeping console history in the browser's storage | A typed secret would stay on the computer |
| Streams for Basic credentials | Nothing could end them when the password changes |
| Reading the figures again every few seconds | Each read is audited on both sides, so one open tab would replace both audit logs in a few hours |
| Leaving the repeated reads out of the audit log | Fleet-9 AC-8 records every attempt, and a log with a gap cannot show who read a device |
| Reading the state again when a rate drops to nothing | An idle interface has no rate either, and each read costs an audit entry. The state of the same reading costs none |

### Documents departed from

None of these is a ruling of Thomas's. Each is a description of today's
behavior, on a page this design corrects in the package that changes it.

| Page | Before | After |
|------|--------|-------|
| `docs/architecture/fleet-interface.md`, Device tabs | "An interface row has no traffic chart" | The panel of a selected interface has a traffic and drop chart, and a peer's panel shows its capabilities, counters and history. A section that refreshes itself on a timer does so every five minutes while visible, and the interface figures and states come from a stream |
| The same page, The data source seam | "one console command" | A finite operation and a streamed one, and an interface history part |
| The same page, Components | "appends the `TerminalEntry` fragment" | A monitor's entry grows while it runs and ends with its reason |
| The same page, Fragments | "The JSON of one chart card" | A second chart fragment for one interface and one range |
| The same page, Fragments | "The toast of a related tool run from a row: nothing runs" | The fragment is gone. A POST route under the mutation wrap runs the tool, and its answer opens in an overlay |
| The same page, Routes | "One Console command of a device, under the mutation wrap" | The same route, with the same protection, may answer a stream. Completion and tools have routes under the same wrap |
| `docs/architecture/fleet-config.md`, RPCs | "Compact JSON `SampleReport` (max 8 KiB, `schema-version: 1`, optional diagnostic `device-time`, up to 16 registered finite scalar readings)" | The same, and an interface block with a 32 KiB ceiling on sessions where both sides agreed |
| The same page, Device metric sampling and hub-side history | "the hub's history store is bounded to this fixed sample set." | The fixed set, and the selected interfaces under two budgets of their own |

### Choices for Thomas

None is open. Thomas chose "Add bounded per-interface history in the
post-release design" on 2026-11-25, and on 2026-11-28 asked for `rx-dropped` and
`tx-dropped` beside `rx-octets` and `tx-octets`. He delegated the remaining
choices on 2026-12-26. The ones made here are the 64 selected interfaces, the
1 MiB and 512 MiB interface budgets, two web streams for each device, five
minutes between the repeated reads of an open tab, the one-second check of an
open stream, Read as the Console's first mode, streams for login sessions
only, and console lines that reach the hub's TACACS+ servers as any typed
command does.

## Implementation Steps

One agent carries one package, in at most about 60 tool calls. It writes the
tests first and corrects the pages its subject makes wrong. The tree compiles
after each package. After each one that edits `fleetui`, the sample `.wb` suite
passes unchanged and `fleet-ui-2`'s registry walk passes with no new exemption.
An agent that reaches its call limit hands the same package on; it drops no
criterion.

"The helpers of fleet-ui-2" below are four of its packages: 1a takes the account
out of `Console`, 2i gives `Fact`, `Shown`, `Own` and the shared cell, row, title
and card helpers, 2j gives the not-available component and the registry walk, and
2m, the last, empties the walk's open list. Package 2m comes after all the others
that package 3 needs.

| # | Work package | ACs owned | Tests | After |
|---|--------------|-----------|-------|-------|
| 1a | Device answers of the interface plugin: `admin-state`, `rates-measured`, the two states and the time on the rate row, the five-second limit and its refusal in the two rate commands, with their help and their declared column orders, `docs/features/interfaces.md` and `docs/architecture/traffic/traffic-usage-monitor.md`. `ListRates`, `GetRate`, the traffic service and the DDoS detector keep their behavior, and two tests hold it | AC-11 and AC-25 on the device, for interfaces | `TestInterfaceRateMeasured`, `TestInterfaceRateState`, `TestInterfaceRateOldReading`, `TestInterfaceRateColumnOrder`, `TestListRatesKeepsOldReading`, `TestRateFeedSurvivesStalledReading`, `TestActiveAttackSurvivesStalledReading`, `TestInterfaceInfoAdminStateJSON` | - |
| 1b | `show host \| get resources` with the help that lists the branches, the family rows of the summary of `show rib bgp` with their column, and `source` for `show ping` | AC-11 on the device, for resources and families | `TestShowHostResources`, `TestRIBSummaryFamilies`, `TestPingSourceAddress` | - |
| 1c | `monitor log`: the ring's read, the command, its YANG and its functional test | AC-21 on the device | `TestLogRingReadAfter`, `TestMonitorLog`, `monitor-log.ci` | - |
| 1d | The workbench's interface list and counter list mark an old rate with its time, with `docs/architecture/web-workbench-pages.md` | "The age of a rate reading" on the workbench | `TestInterfacePageMarksOldRates` | 1a |
| 2 | The web package: the streaming dispatcher and the session check in `RouteDeps`, filled by the hub, and carried by the viewer | AC-13 for the session causes | `TestStreamSessionStillValid` | fleet-ui-2 1e; fleet-ui-9 9a, whose question about the login it carries |
| 3 | The contract: a `Fact` for each value of `source_views.go` a device can leave out, the streamed operation, one protocol at a time, the busy state; the sample answers all of it and fills every place | AC-11 on the pages; AC-23 for `DeviceViewPart` | `TestInterfaceFigureNotReported`, `TestEveryAbsentPartRendersNotAvailable`; the sample `.wb` suite unchanged | 2; the helpers of fleet-ui-2, so its 2m |
| 4 | The deviceview package and its hub file: identity, the fixed commands, the failure states, `RelayGrantPart` over Fleet-9's two fields, the cleaning of a device's text with the changed order and C1 in the shared one, the check of the declared commands, and the System tab, with the start of "Device tabs" in `docs/guide/fleet-interface.md` | AC-3, AC-7, AC-8, AC-14; AC-19 for the packages; AC-23 for `RelayGrantPart`; AC-26 for finite answers and the System tab | `TestDeviceTabCommandsResolve` for the System tab, `TestNormalizeOutputRemovesSequencesFirst`, `TestDeviceViewHostileText` for finite answers, `TestDevicePagesDrawDeviceTextAsText` for the System tab, `TestDeviceViewRefusesWithoutViewer`, `TestDeviceViewCallerPerRequest`, `TestDeviceViewFailureStates`, `TestRelayGrantPartStates`, `TestSystemTabShowsReportedInventory`, `TestEveryAbsentPartRendersNotAvailable`, `TestAbsentPartOffThePages` for the console route, `TestShippedZeLinksNoDeviceView`; the System case of `fleet-device-live.wb` | 1b, 3; fleet-9 WP2, WP8; fleet-ui-2 2d, 2l, 3, 4, 5b |
| 5a | The Interfaces and Routing tabs, the registered sub-tabs and the peer panel; Refresh, the five-minute reads, the `Static` pages, the System tab's included, and the side panel that is no event region; their text in "Device tabs" of the guide page | AC-1, AC-2, AC-4; AC-6 for repeated reads; AC-11 on a real device; AC-17 for refreshes; AC-24 for the finite reads of the System, Interfaces and Routing tabs; AC-26 for the Interfaces and Routing tabs and their panels | `TestDeviceTabCommandsResolve` and `TestDevicePagesDrawDeviceTextAsText` for the two tabs, `TestDeviceTabRelayRequestBound`, `TestFleetRepeatOnlyWhileVisible`, `TestDeviceTimedSectionsRefreshOnTheirInterval`, `TestDeviceViewMissingFigures`, `TestDeviceViewBounds`, `TestRoutingSubTabsFollowAnswers`; their cases of `fleet-device-live.wb` | 1a, 4 |
| 5b | The tools: registry, route, overlay, the confirmation of every operate tool with its declared or built question, ping with its two parsed addresses, and the removal of the `device-tool` fragment with its row in `docs/architecture/fleet-interface.md`; their text in "Device tabs" of the guide page | AC-1 for the row actions; AC-23 for the tool route; AC-26 for the overlay and for names in a request | `TestDeviceToolRequests`, `TestDeviceTabCommandsResolve` for the tools, `TestDevicePagesDrawDeviceTextAsText` for the overlay, `TestAbsentPartOffThePages` | 1b, 5a |
| 6 | The Console for finite lines: the class check, Read and Operate, completion and help, the refusals, nothing kept, and the guides' words on the servers that see a line; the start of "Console" in `docs/guide/fleet-interface.md` | AC-5, AC-15, AC-16; AC-18 for finite answers; AC-23 for the completion route; AC-24 for the Console; AC-26 for finite output | `TestDevicePagesDrawDeviceTextAsText` for a console entry, `TestConsoleClassAndMode`, `TestConsoleKeepsNoSecret`, `TestConsoleCompletionOnRequest`, `TestAbsentPartOffThePages`; the finite cases of `fleet-device-console-live.wb` | 4; fleet-9 WP12d, which comes after its WP9, WP12a, WP12b and WP12c |
| 7a | One stream: its ends, its checks with the standing right, its limit, and the Console's monitors with the bounded terminal; their text in "Console" of the guide page | AC-12, AC-13, AC-17, AC-18; AC-23 for the stream route; AC-26 for streams and the terminal | `TestDeviceStreamEnds`, `TestDeviceStreamRights`, `TestDeviceStreamLimit`, `TestDeviceViewHostileText` for a stream, `TestFleetScriptDrawsDeviceTextAsText` for the terminal, `TestAbsentPartOffThePages`; the monitor cases of `fleet-device-console-live.wb` | 2, 6; fleet-9 WP9, WP10; fleet-ui-9 9a, for `StandingRight` |
| 7b | The Logs tab: three sub-tabs, the follow, the pause; its text in "Device tabs" of the guide page | AC-6, AC-21; AC-24 and AC-26 for the Logs tab | `TestDeviceTabRelayRequestBound`, `TestDeviceTabCommandsResolve`, `TestDevicePagesDrawDeviceTextAsText` and `TestFleetScriptDrawsDeviceTextAsText` for the Logs tab; the Logs cases of `fleet-device-live.wb` | 1c, 5a, 7a |
| 7c | The Interfaces tab's monitor: the moving figures and states, their time when they stand still, the words for a device that cannot report that, its start at most once in five minutes, and the read form when no stream is free; its text in "Device tabs" of the guide page | AC-1, AC-6, AC-24, AC-25 and AC-26 for the Interfaces tab; AC-13 and AC-17 for the interface monitor | `TestDeviceTabCommandsResolve` and `TestFleetScriptDrawsDeviceTextAsText` for the monitor, `TestInterfaceMonitorFigures`, `TestInterfaceMonitorStates`, `TestDeviceTabRelayRequestBound` with the monitor; the audit count and the state case of `fleet-device-live.wb` | 5a, 7a |
| 8a | The selection and the budgets in the configuration, and the wire types with their bounds | AC-10 for the selection; AC-20 for the types | `TestInterfaceHistorySelection`, `TestSampleReportInterfaceBlock` | - |
| 8b | The negotiation, the interface plugin's block, the collector, the sampler and the receiver | AC-19 for the wire, AC-20 | `TestFleetSourceInterfaceBlock`, `TestSamplerInterfaceNegotiation`, `TestReportReceiverInterfaceBlock` | 8a |
| 9 | The interface store: rates, gaps, budgets, checkpoint, load, deletion, the measured size | AC-10, AC-22; the store half of AC-9 | `TestInterfaceSeriesRates`, `TestInterfaceSeriesBudgets`, `TestInterfaceSeriesRestartAndRemoval` | 8b |
| 10 | `show fleet sample interface`, the storage counts, and the functional test of the history | AC-9 for the query | `TestShowFleetSampleInterface`, `fleet-interface-history.ci` | 9 |
| 11 | `InterfaceHistoryPart` with its slot, its sample answer and its not-available element, and the chart of the Interfaces panel; its text in "Device tabs" of the guide page | AC-9; AC-23 for `InterfaceHistoryPart` | `TestInterfaceChartFragment`, `TestEveryAbsentPartRendersNotAvailable`; the chart case of `fleet-device-live.wb` | 7c, 10 |
| 12 | The remaining end-to-end cases on a real hub, the measured audit rate, and the guides. Both live tests join the `fleet-web` CI stage | Re-proves AC-1 to AC-26 where the functional tests reach them | `fleet-device-live.wb`, `fleet-device-console-live.wb` complete; the System, Interfaces, Routing, Logs and Console tabs in `TestFleetPagesNarrowAndKeyboard` | 1d, 5b, 7b, 7c, 11; fleet-9 WP13; fleet-ui-2 10 and 10a |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-26 all demonstrated
- [ ] No package of the fleet interface in the default `ze`
- [ ] The targeted tests for what changed pass in the main checkout, run by the main thread: `./le test unit pkg` for each edited package, `cmd/ze/hub` with the tags of the live device provider included, the three browser tests of `fleet_repeat_integration_test.go`, which carry the `integration` build tag, `./le test functional web`, `./le test functional managed` and `./le test functional plugin`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
