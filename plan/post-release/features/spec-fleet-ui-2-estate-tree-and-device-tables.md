# Spec: fleet-ui-2 -- Estate Tree, Device Tables, Filters and Bulk Actions

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | web, fleet |
| Priority | P3 |
| Subsystem | fleet |
| Release reason | Adds a capability absent from the supported release; existing supported behavior and its obligations remain required. |
| RFC gaps | - |
| Depends | spec-fleet-1-device-registry (closed 2026-11-25; documented in `docs/architecture/fleet-config.md`, "Device registry"), spec-fleet-4-inventory-health (closed 2026-11-26; documented in `docs/architecture/fleet-config.md`, "Inventory and health reporting"), spec-fleet-8-metric-history (closed 2026-11-27; documented in `docs/architecture/fleet-config.md`, "Device metric sampling and hub-side history") |
| Phase | 2/9 of plan/post-release/features/spec-fleet-ui-0-umbrella.md |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

**Re-read after compaction:** this file, `spec-fleet-ui-0-umbrella.md`,
`docs/architecture/fleet-config.md` (`spec-fleet-1-device-registry`, closed 2026-11-25).

## Task

Make finding a device work on the real estate. This spec turns the tree and the
devices table of the prototype into functional views over the device registry
of `fleet-1`, and specifies how devices are grouped, filtered, selected and
acted on together.

An operator must be able to answer, in a few seconds and without a command:
which devices exist, where, in what state, running what, and which of them match
a condition.

### The estate tree

The tree is computed, not stored. A tree view is an ordered list of label keys;
each key is one level.

| Rule | Detail |
|------|--------|
| Root | One node, the estate, named after the hub |
| Levels | One level per label key of the tree view in use. The default view is `site`, then `role` |
| Leaves | Devices, in name order |
| Missing label | A device lacking the label of a level sits under a node named `(no <key>)`, listed last |
| Group as a level | The `group` of `fleet-1` (the unit that assigns a configuration template) may be used as a level key like any label |
| Views | Named views are declared in the hub's configuration. The operator picks one from a menu above the tree; the choice is in the URL (`view`) and remembered per browser |
| Built-in views | `site, role`; `role`; `software version`; `state`. The last two group on registry fields, not labels |
| Counts | A group row shows connected devices over total, for example `(11/12)`. The count turns to the warning colour when any device below is not healthy |
| Device row | State icon, name, and a badge with the number of open alarms when there is one |
| Row menu | The same Actions menu as the object header of that node |
| Pending work | A spinner replaces the state icon while a task targets the node, with the task's name as its tooltip |
| Filter box | Narrows the tree to devices whose name or any label value contains the text, keeping their ancestors; runs on the server; the keyboard shortcut `/` focuses it |
| Loading | Branches below the second level load when first expanded, with skeleton rows meanwhile |
| Selection | Selecting a node opens its page. After a reload the tree expands to the selected node and scrolls it into view |
| Keyboard | Up and down move, right expands, left collapses, enter opens |

### The devices table

Shown on the Devices tab of the estate and of every group node, scoped to that
node's devices. The stack is the same wherever a table appears: query bar, bulk
bar when rows are selected, table, pagination.

```
+---------------------------------------------------------------------------------+
| [ state:degraded,down site:lon                    ] [State v][Label v][Version v]|
| 4 of 44 devices                                      [Saved filters v] [Save]    |
+---------------------------------------------------------------------------------+
| 2 selected    [Add label] [Remove label] [Run diagnostic v] [Push config] [More v]|
+---+--------------+----------+-----------------+---------+---------+------+-------+
|[ ]| DEVICE       | STATE    | LABELS          | VERSION | CONFIG  | CPU  |  ...  |
+---+--------------+----------+-----------------+---------+---------+------+-------+
|[x]| edge-lon-01  | Degraded | site=lon role=..| 1.4.2   | In sync | 71 % | (o) : |
|[x]| edge-lon-04  | Down     | site=lon role=..| 1.4.2   | Pending | 12 % | (o) : |
+---+--------------+----------+-----------------+---------+---------+------+-------+
| |<  <   1 to 4 of 4   >  >|                                    Show [50 v]       |
+---------------------------------------------------------------------------------+
```

| Column | Content | Sortable |
|--------|---------|----------|
| Selection | A checkbox; the header checkbox selects the page | No |
| Device | State icon and name, linking to the device page | Yes, default ascending |
| State | The state word | Yes, by severity |
| Labels | Tags, at most two shown, the rest behind a count whose tooltip lists them. The model label is not shown here: it is inventory, shown in the side panel. Owner decision, 2026-11-19: two rather than three, so every column stays visible at normal widths | No |
| Version | Software version, in the monospace font | Yes |
| Config | In sync, Pending, Rejected, Diverged or Never fetched | Yes |
| Uptime | Since the device started, from its latest sample. No device reports when its daemon started | Yes |
| Last seen | "now" when connected, otherwise the time | Yes |
| CPU, Memory | Latest reported percentage, with a thin usage bar | Yes |
| Alarms | Count of open alarms, linking to the device's alarms | Yes |
| Row actions | An eye control opening the side panel, and the Actions menu | No |

The operator chooses which columns show and in what order; the choice is
remembered per browser. Device, State and the row actions cannot be hidden.

### Filter language

One text box, one small grammar, the same in every fleet table. The filter is
parsed on the server and carried in the URL as `q`.

| Form | Meaning | Example |
|------|---------|---------|
| A bare word | Devices whose name or any label value contains it, ignoring case | `lon` |
| `field:value` | The field equals the value | `state:offline` |
| `field:a,b` | The field equals any of the values | `state:degraded,down` |
| `field:!value` | The field does not equal the value | `version:!1.4.2` |
| `label:key=value` | The device carries that label | `label:customer=acme` |
| `key:value` where `key` is a label key in use | Shorthand for the line above | `site:lon` |
| `field:>n`, `field:<n` | Numeric comparison | `cpu:>80` |
| `has:alarm`, `has:task` | The device has an open alarm or a running task | `has:alarm` |
| Several terms | All must hold | `site:lon state:!healthy` |

Fields: `name`, `state`, `version`, `config`, `group`, `cpu`, `memory`,
`uptime`, `last-seen`, `model`. An unknown field or a malformed term is refused
with a message naming the term and listing the fields, and the table keeps its
previous rows.

The assisted menus beside the box (State, Label, Version) write terms into it,
so the box always shows the whole filter. A filter can be saved under a name,
per user; saved filters are listed in a menu and on the administration page.
Each user may mark one saved filter as the default for the estate devices tab.

### Selection and bulk actions

| Rule | Detail |
|------|--------|
| Selecting | Click a checkbox; shift and click selects the range; the header checkbox selects the page; a link in the bulk bar extends the selection to every row matching the filter |
| Bulk bar | Appears when at least one row is selected, naming the count |
| Add label, Remove label | Stage the label edits in the operator's candidate configuration on the hub and show the pending change bar; nothing changes until commit |
| Run diagnostic | A menu of registered read-only tools; running one creates a task with one result per device (`fleet-ui-9`, `fleet-9`) |
| Push config | Opens the new rollout form (`fleet-ui-6`) for a group, when every selected device belongs to one and the same staged group. The form says that the whole group is the target, and gives its count beside the count selected. Otherwise the action is refused with the reason and what to do, such as choosing the group in the tree. It never pushes to the selected devices alone ("Push config targets one group") |
| More | Actions valid for the selection only; an action not valid for every selected device is listed disabled with the reason |
| Destructive actions | Listed last, apart from the routine ones, and confirmed by typing the count of devices |

### The side panel

Opened by the eye control; the row is named in the URL as `id`.

| Section | Rows |
|---------|------|
| Identity | Name, state, model, serial number, software version, management address, each with a copy control |
| Labels | Tags, with add and remove for an operator allowed to edit |
| Connection | Connected since or last seen, source address, last configuration fetch and its result |
| Health | One row per reported component with its state word |
| Now | CPU, memory and storage usage bars; uptime |
| Open alarms | The three most severe, with a link to all |
| Actions | Open device, Open console, Run diagnostic, the Actions menu |

### Key design decisions

| Decision | Detail |
|----------|--------|
| Tree views are configuration | A view is declared in the hub's configuration, so it is explicit, versioned and the same for every operator. The built-in views exist without configuration |
| Filtering, sorting and paging happen on the server | The page never holds more rows than it shows |
| One grammar for every table | The alarms, tasks and audit tables use the same forms with their own fields |
| Label edits are configuration edits | Labels live in the hub's configuration (`fleet-1`), so a bulk label edit goes through the editor and commit like any other change, and is reviewable before it applies |
| Saved filters are per user | Stored in the hub's state store under the user's name; they are a personal convenience, not configuration |

### Carried from the prototype

The prototype (`spec-fleet-ui-1-interactive-prototype`, closed 2026-11-19,
approved by the owner as built) left these to this spec. The package, the
seam and the sample build are described in `docs/architecture/fleet-interface.md`.

| Item | What the prototype does | What this spec owes |
|------|-------------------------|---------------------|
| Fleet as a web mode | Fleet is reached at `/fleet/` and through its portal entry only | Make Fleet a selectable web mode in the existing shells' mode switch, with their markup and fixtures |
| The real enabling condition | The fleet routes mount only when a data source is registered, and the only source is the sample one, which no shipped build links (`sourceRegistered` in `internal/component/web/fleetui/register.go`) | Register the real source, built over the command dispatcher, and mount the routes when the daemon serves managed devices. Amended 2026-11-19 (owner decision at `fleet-1`'s gates): `spec-fleet-1-device-registry` splits the `Source` contract into one part per back end and registers the estate part (`Now`, `Estate`, `Devices`, `Device`) over the dispatcher, and the routes mount while the estate part is registered. This spec still owes the views part (`TreeViews`, `SavedFilters`), the filter grammar, sort and page over the estate rows, the web mode, sign-out and the CI stage below; `fleet-1`'s section "The fleet interface parts after the split" names the owner of every other part. Amended 2026-11-23 (owner ruling, "1 b": the first release reaches the fleet features through commands, their pages come after it): the split of the `Source` contract, the estate part and the live-estate browser test moved from `fleet-1` to this spec, with that section, under "Moved from fleet-1 (owner ruling 2026-11-23)" below |
| Sign out | The account menu holds the theme switch and the link to the other web modes. The web server has no sign-out route in any mode | Add the sign-out entry the umbrella's header row names, over a sign-out route of the web package's session handling |
| Side panel and a later sort | Opening a row asks for the side panel fragment alone, so the table's sort and page links keep the address they were drawn with, and following one closes the panel (`PanelLink` paragraph of `docs/architecture/fleet-interface.md`). Approved as built | Decide with the owner whether a sort keeps the open row, when the table becomes functional |
| Fleet browser tests in CI | The thirteen `test/web/fleet-*.wb` cases declare `option=needs-build-tag:value=ze_fleet_ui_sample:state=present`, and no CI run builds `ze` with that tag, so every CI run skips them; they pass only when run locally (`runWebTests`, `internal/test/cli/cmd_web.go`) | The owner decided on 2026-11-19 that CI runs them. Add a verifier stage (the native verifier owns CI's stage population, `internal/le/verify/engine/stages.go`) that builds `ze` with `ze_fleet_ui_sample` and runs the fleet browser suite on a change that touches the fleet interface, with failure text naming the case and the rerun command |

### Data this spec reads

| Data | Command it expects from the `fleet` set | State |
|------|------------------------------------------|-------|
| Device list with name, state, labels, version, configuration state, last seen | `show fleet devices` for the estate, `show fleet device \| limit name <name>` for one device | Implemented. No filter, sort or page argument, so the grammar above runs here over the estate rows. The answer also lists removed devices, marked `removed`, which the estate part drops |
| Latest CPU, memory, storage, uptime per device | `show fleet sample latest`, one row per device, and the same with `\| limit device <name>` | Implemented. `uptime` is the device host's uptime |
| Inventory and health per device | `show fleet device inventory` and `show fleet device health`, one device with `\| limit name <name>`, every device without it | The one-device form is implemented, and answers one document. Without `limit` both commands refuse today (`requireFleetDeviceLimit`, `internal/component/managed/cmd_devices.go`), and `show fleet health` names no healthy device, so this spec makes the unnarrowed form answer every device the caller may read, and gives both forms one shape |
| Label keys and values in use | Derived from the estate rows by `LabelKeys` (`internal/component/web/fleetui/tree.go`) | No command needed |
| Open alarm and running task counts per device | `show fleet alarm` (`docs/architecture/fleet-alarms.md`), `show fleet task` (`plan/post-release/features/spec-fleet-ui-9-tasks-notifications-and-alarm-pages.md`) | Alarms implemented; tasks missing. Both reach the pages through `ActivityPart`, which `fleet-ui-9` registers |

**One shape for the inventory and health answers.** Both commands answer a
`devices` list, with a name or without one:

| Line | Answer |
|------|--------|
| The bare command | One row per device the caller may read. The devices and their order are those of `show fleet devices`, so a device the hub only remembers is listed and marked `removed` |
| `\| limit name <name>` | The same list holding that device's one row |
| `\| limit name <name>` of an unknown or hidden device | The refusal of today (`unknownDeviceRefusal`), unchanged |

The list is the whole answer: an array of rows, as `show fleet devices` answers.
"The `devices` list" in this spec names that array, and no key of that name
exists. In JSON the bare command answers the array itself. A line with a pipe
answers an object with the array under `data` and the operations that ran under
`pipe`, as `TestShowFleetDevicesLabelFilter` pins for `show fleet devices`. So a
reader of `| limit name <name>` finds its fields in the one row of `data`, where
the document of today holds them at the top, beside `pipe`. A row holds the
fields of that document, and `removed`.

**Why the one-device form becomes a list.** The bare form answers a list. The
agents read three rulings on `docs/architecture/api/commands.md` to mean that a
narrowed list stays a list. None of the three says it in those words, so it is
one of the "Choices for Thomas".

| Ruling | How the agents read it here |
|--------|-----------------------------|
| 2026-11-30 | A pipe operation "works on the answer of the command before it", which it may narrow, and a command's own version of an operation keeps the data format of the generic one. The answer before the pipe is a list, and a list narrowed to one device is a list. The operator catalog holds no generic `limit` (`internal/component/command/pipe_catalog.go`). The generic operation that selects the same row is `\| where name == <name>`, and it answers a list |
| 2026-12-12 | `limit` "narrows the command's own data" before the command answers. That data is the list |
| 2026-12-06 | "A list holding a single object" is drawn as key and value rows, and the structured formats keep their data shape. So a list of one row is an expected answer, and an operator loses nothing on a screen |

`show bgp peer` answers a list with and without its `limit`, by the ruling of
2026-12-14. The code points the same way: a command declares at most one shape for
its path (`command.RegisterShape`), and a `limit` that claims to replace the
answer is refused at registration (`replacesAnswerRefusal`). Over many devices the shared renderer summarizes the
nested hardware and components, so the default is one line per device. Both
commands register the table shape that `show fleet devices` has.

`show fleet device | limit name <name>` keeps its document. Bare
`show fleet device` keeps its refusal, because `show fleet devices` is that
list, so no list exists there for `limit` to narrow. The parts drop the rows
marked `removed`, as the estate part does.

**Who reads the one-device answers today.** The tree was searched on 2026-12-27
for both command lines, their two wire names, their two handlers and the path
constants, in `internal/`, `cmd/`, `test/`, `docs/`, `features/` and `website/`.

| Reader | What it does with the answer | Change |
|--------|------------------------------|--------|
| `TestShowFleetReportsUnreportedAndReportedAndDisconnected` (`internal/component/managed/cmd_reports_test.go`) | Decodes the document, and expects `pipe` beside its fields in three places | Reads the row in `data`, and `pipe` beside `data`. Every asserted fact stays. Needs `ze-test-judge` |
| `TestShowFleetReportsRefusalsAndCompletion` (same file) | Expects "a device name is required" from both bare commands, called directly and dispatched | Expects the list there, and the registry refusal while the hub is not serving. The other refusals and the completions stay. Needs `ze-test-judge` |
| `queryInventory` and `queryHealth` (`internal/test/fixture/misc_fixture_managed_fleet_reports.go`), run by `test/managed/fleet-inventory-report.ci` and `test/managed/fleet-health-report.ci` | Decode the document | Read the row and refuse an answer that does not hold exactly one. The checks on the fields stay, and so do the two `.ci` files. Needs `ze-test-judge` |
| `census_kinds_test.go` (`internal/component/command/registrywalk`) | Names `requireFleetDeviceLimit` as the reader of `name` for both commands | Names the new reader. The kind and the accepted values stay. Needs `ze-test-judge` |
| `cmd_history_test.go`, `limit_kinds_test.go` (`internal/component/managed`) | The first reads the refusal of an unknown and of a hidden device, the second the rewritten command line | None |
| Web pages and parts | None reads either command. The fleet pages read the sample only, and the web command line draws any answer through the shared renderer | None. The first web reader is the part of work package 5b, written against the list |
| Public pages | Those of "Pages to correct" state a required name or a document | Corrected with the command each names |

`plan/post-release/features/spec-fleet-2-config-templates.md` says that a name is
required for `show fleet device inventory`. That spec is corrected by its owner.

**What no device reports.** The commands above carry no build, kernel,
management address, daemon start time, or count of peers and interfaces that
are administratively down. Those cells read "Not reported", never a blank or a
zero. The two counts are figures of `LatestSample` that no real sample carries
("A sample carries some of its figures"), and the sample estate carries them, so
its pages do not change.

Every declared device has a secret, because the configuration refuses a client
entry without one, so the estate part answers `SecretSet` true.

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A hub with labelled devices | The tree groups them by the levels of the view in use, with correct counts | Devices lacking a label appear under `(no <key>)`, because hiding them would hide devices |
| AC-2 | The operator changes the tree view | The tree regroups, the URL carries the view, and the selected device stays selected | The expansion state of the previous view is dropped, because its nodes no longer exist |
| AC-3 | A filter in the query bar | The table shows exactly the matching devices, the count names them, and the URL reproduces the view | Selection is cleared when the filter changes, because selected rows may no longer be visible |
| AC-4 | A malformed filter | The table keeps its rows and a message names the bad term and the valid fields | None |
| AC-5 | A selection and a bulk label edit | The edits are staged, shown as pending, and applied on commit, after which the tree regroups | A device removed from the estate meanwhile is reported and skipped, because the rest of the edit is still wanted |
| AC-6 | An estate of 2000 devices | For the full 2,000-device fixture, each tree, table and filtered-table handler responds within a proposed 1-second p95 over 100 warm requests on an idle, identified release-test host. Record response bytes, page size, the slowest request and the host alongside the result. The returned table fragment contains only the requested page | None |
| AC-7 | A row's eye control | The side panel opens with the sections above, the URL carries the row, and a reload restores it | None |

### Moved from fleet-1 (owner ruling 2026-11-23)

Thomas ruled (voice-transcribed answer "1 b") that the fleet features of the
first release are reached through commands on every command surface, and that
their web pages and views come after the first release (`ai/META-DECISIONS.md`,
"Goal and scope"). The fleet interface work that
`spec-fleet-1-device-registry` carried moved here
whole: the split of the `Source` contract into one part per back end, the
estate part over the dispatcher, the join by device name, the not-available
state, the sample build registering every part and the live-estate browser
test. `fleet-1` keeps the registry, its commands on every command surface, the
reload apply and the connection bound; its section "Owner ruling of
2026-11-23" lists each criterion that moved and names its AC here.

The owner decided this design at `fleet-1`'s gates of 2026-11-19 ("Data seam",
"Device join", "strengthen the split", "removed devices are listed by the CLI
only"). Those decisions stand here as decided.

| Owner decision carried (from `fleet-1`'s gates, 2026-11-19) | Decision |
|------------------------------------------------------------|----------|
| Data seam | The `Source` contract is split so each back end registers the part it owns. A part no back end answers shows a plain "not available on this hub yet" state |
| Device join | The interface joins per-part facts by device name. Each back end answers only its own fields. A part no back end answers leaves its fields "not reported": a connected device's health is Unknown |
| The split is specified method by method | Every later back end implements a stated contract, and the not-available state of every part is built and proven with the split |
| One part per owning spec | `ConfigSource` splits into device config, config history, divergence, rollout, template, access and settings parts; `DeviceSystem` is joined from `DeviceViewPart` and `InventoryHealthPart` |
| Removed devices | Listed by the CLI only; the interface's estate part lists declared devices only. `fleetui` has no removed state; adding one is this spec's design |

#### The fleet interface parts after the split

The single `Source` of `internal/component/web/fleetui/source.go` becomes one
interface per back end, each held by its own slot in `source_parts.go` and
registered from `init()` by one call per part (`MustRegisterEstatePart`,
`MustRegisterViewsPart`, and so on, one name per row below). A nil part or a
second registration of one part panics, as `MustRegisterSource` does today.
`MustRegisterSource` is deleted, not kept beside the parts (no layering).
Method names, argument lists, answer types and bounds are the ones
`source_*.go` declares today; the split moves them, so every page handler keeps
its calls, but for the changes named here. Two methods lose an argument:
`SavedFilters` and `Console` took an account's name, so a caller could name
another account. Every part reads the account from the viewer of the request,
and no method takes one. Three facts change. The start time moves
from `Inventory` to `LatestSample`, because the uptime figure arrives in a
sample. Every figure of `LatestSample` and of `Resources` says whether the
sample carries it ("A sample carries some of its figures"). `Connection` says
whether the relay grant was reported, because `RelayGranted` false means today both "the device grants
nothing" and "nobody answered". Every fact of a device-fact part takes one
type, `Fact` ("One value that knows its origin"). `ViewsPart` gains the writes of a saved filter, and
`LabelEditPart` is new, because the prototype had neither. `NewRoutes`, which
serves the pages in process for `le` and for tests, takes a set of parts in
place of one source. The sample
(`internal/component/web/fleetui/sample/source.go`, one `estate` value that
answers every method today) registers itself as every part from
`sample/register/register.go`.

The Owner column names the spec that registers the part on a real build. A
part over a first-release back end is web code, so after the owner ruling of
2026-11-23 it is registered by the post-release fleet-ui spec whose page first
reads it, over the back end's commands through the dispatcher; the back end's
spec keeps the commands.

| Part (interface) | Method: inputs → answer, bound | Owner |
|------------------|-------------------------------|-------|
| `EstatePart` | `Now(ctx)` → `time.Time`; `Estate(ctx)` → `Estate`; `Devices(ctx)` → `[]Device`, at most `DevicesMax` (4,096), each with `Labels` at most `LabelsMax` (32); `Device(ctx, name)` → `Device`, an unknown name is `DeviceUnknownError`; `StagedGroups(ctx)` → the names of the groups that hold a `rollout` block in the accepted configuration, at most 1,024, added in 8c ("Push config targets one group"). The estate part fills only `Name`, `Labels`, `SecretSet`, `Connection.Connected`, `Since`, `EverConnected`, `LastSeen`, `SourceAddr`, and `Config.State`, `HubVersion`, `DeviceVersion`, `Fetched`, `LastFetch`, `LastFetchResult` | This spec, over `spec-fleet-1-device-registry`'s `show fleet devices` and `show fleet device \| limit name <name>` |
| `ViewsPart` | `TreeViews(ctx)` → `[]TreeView`, at most `TreeViewsMax` (32), each at most `TreeLevelsMax` (8) levels; `SavedFilters(ctx)` → `[]SavedFilter`, at most `SavedFiltersMax` (64), those of the viewer's account; three writes for the same account: save a filter under a name, remove it, mark it the default. A write past the maximum or a store failure is an operator error | This spec |
| `LabelEditPart` | Two writes over a list of device names, at most `DevicesMax`: set a label key to a value, remove a label key. The answer names the devices staged and the devices skipped, each with its reason. A third method answers the caller's pending change count. A fourth drops the caller's staged label edits of devices no longer declared and names those devices | This spec |
| `InventoryHealthPart` (device facts) | `InventoryHealth(ctx)` → one entry per device name holding `Inventory`, `HealthReported`, `Health` (at most `HealthComponentsMax`, 32) and the hardware list of `DeviceSystem.Hardware` (at most `HardwareItemsMax`, 64), at most `DevicesMax` entries; `InventoryHealthOf(ctx, name)` → the same entry for one device, an absent device answering the entry with `Reported` and `HealthReported` false | This spec, over `spec-fleet-4-inventory-health`'s commands (was `fleet-4`'s before the ruling) |
| `LatestSamplePart` (device facts) | `LatestSamples(ctx)` → one `LatestSample` per device name, at most `DevicesMax`; `LatestSampleOf(ctx, name)` → `LatestSample`. `Reported` says that a sample arrived, `At` is the time the hub received it, and each figure says whether that sample carries it | This spec, over `spec-fleet-8-metric-history`'s latest-samples query (was `fleet-8`'s before the ruling) |
| `RelayGrantPart` (device facts) | `RelayGrants(ctx)` → per device name whether the grant was reported, `RelayGranted` and `RelayProfile`, at most `DevicesMax`; `RelayGrantOf(ctx, name)` → the same for one | `plan/post-release/features/spec-fleet-ui-4-device-tabs-and-console.md` |
| `AssignmentPart` (device facts) | `Assignments(ctx)` → per device name `Group` and `Config.Template`, at most `DevicesMax`; `AssignmentOf(ctx, name)` → the same for one | `plan/post-release/features/spec-fleet-2-config-templates.md` |
| `HistoryPart` | `DeviceSeries(ctx, device, metric Metric, span TimeSpan)` → `Series`, at most `SeriesPointsMax` (20,160) points; `EstateSeries(ctx, devices []string, metric, span)` → `Series`, at most `SeriesPointsMax`, `devices` at most `DevicesMax`; `HistoryUsage(ctx)` → `HistoryUsage`, `Largest` at most `HistoryDevicesMax` (10) | `plan/post-release/features/spec-fleet-ui-3-dashboards-and-charts.md`, over `fleet-8`'s series and store status queries (was `fleet-8`'s before the ruling). Its package 1 later changes the signatures of the two series methods. Until then they are the ones of this row |
| `ActivityPart` | `Alarms(ctx)` → `[]Alarm`, at most `AlarmsMax` (1,024); `AlarmHistory(ctx, device)` → `[]AlarmEvent`, at most `AlarmHistoryMax` (512), newest first; `Tasks(ctx)` → `[]Task`, at most `TasksMax` (512), newest first; `Task(ctx, id)` → `TaskDetail`, each answer at most `TaskAnswerBytesMax` (16,384), an unknown id wraps `ErrObjectUnknown` | `plan/post-release/features/spec-fleet-ui-9-tasks-notifications-and-alarm-pages.md` (split from `fleet-ui-5` on 2026-11-23, owner ruling "2 b"): `Alarms` and `AlarmHistory` answered from `spec-fleet-ui-5-alarm-list`'s commands (`docs/architecture/fleet-alarms.md`), `Tasks` and `Task` from `fleet-ui-9`'s task model |
| `DeviceConfigPart` | `DeviceConfig(ctx, device)` → `DeviceConfig`, `Text` at most `ConfigTextBytesMax` (1 MiB) | `plan/post-release/features/spec-fleet-2-config-templates.md` (the source comment names `fleet-1` and `fleet-2`; the owner gave `fleet-1` the estate part only, so `fleet-2`, which renders what the hub serves, owns it) |
| `ConfigHistoryPart` | `ConfigVersions(ctx, device)` → `[]ConfigVersion`, at most `ConfigVersionsMax` (100), newest first; `ConfigText(ctx, device, version)` → text, at most `ConfigTextBytesMax`, an unknown version wraps `ErrObjectUnknown`; `AuditEntries(ctx)` → `[]AuditEntry`, at most `AuditEntriesMax` (1,000), newest first | `plan/post-release/features/spec-fleet-ui-6-config-rollout-audit-admin.md` (the configuration and audit pages), the audit entries over `show fleet audit`. Until it registers the part, every place of the part shows that it is not available. Was `spec-fleet-3-audit-trail`, closed on 2026-11-28 with no part registered (`docs/architecture/fleet-config.md`, `docs/guide/audit.md`) |
| `DivergencePart` | `Divergence(ctx, device)` → `Divergence`, texts at most `ConfigTextBytesMax`; a device that is not diverged wraps `ErrObjectUnknown` | `plan/post-release/features/spec-fleet-ui-6-config-rollout-audit-admin.md`, over `show fleet divergence \| limit name <name>`. Was `spec-fleet-7-config-reconnect-resolution`, closed on 2026-11-19 with no part registered, so the page family that shows the divergence (`fleet-ui-6`) owns it |
| `RolloutPart` | `Rollouts(ctx)` → `[]Rollout`, at most `RolloutsMax` (128), newest first; `Rollout(ctx, name)` → `RolloutDetail`, at most `RolloutBatchesMax` (100) batches, an unknown name wraps `ErrObjectUnknown` | `plan/post-release/features/spec-fleet-5-staged-rollout.md` |
| `TemplatePart` | `Templates(ctx)` → `[]Template`, at most `TemplatesMax` (256) | `plan/post-release/features/spec-fleet-2-config-templates.md` |
| `AccessPart` | `AccessProfiles(ctx)` → `[]AccessProfile`, at most `AccessProfilesMax` (64) | `plan/post-release/features/spec-fleet-ui-6-config-rollout-audit-admin.md` (the source comment names `fleet-1`; the access administration page is `fleet-ui-6`'s) |
| `SettingsPart` | `Settings(ctx)` → `Settings` | `plan/post-release/features/spec-fleet-ui-9-tasks-notifications-and-alarm-pages.md`: the alarm settings are `fleet-ui-5`'s configuration, the finished task count and the stream maximum `fleet-ui-9`'s |
| `DeviceViewPart` | `DeviceSystem(ctx, device)` → `DeviceSystem` (`Resources`, whose figures each say whether they were reported, and `Time`; `Hardware` comes from `InventoryHealthPart` by the join); `DeviceInterfaces(ctx, device)` → `[]Interface`, at most `InterfacesMax` (1,024); `DevicePeers(ctx, device)` → `[]Peer`, at most `PeersMax` (4,096); `DeviceFamilies(ctx, device)` → `[]FamilySummary`, at most `FamiliesMax` (64); `DeviceAdjacencies(ctx, device)` → `[]ProtocolAdjacencies`, at most `ProtocolsMax` (16) of at most `AdjacenciesMax` (1,024) rows; `DeviceLogs(ctx, device)` → `[]LogLine`, at most `LogLinesMax` (500), newest first; `Console(ctx, device, command)`, as the viewer's account, → `ConsoleAnswer`, at most `ConsoleOutputBytesMax` (65,536) | `plan/post-release/features/spec-fleet-ui-4-device-tabs-and-console.md`, over the relay of `spec-fleet-9-device-command-relay`, which builds no web code |
| `EventPart` | `Subscribe(ctx)` → `*Subscription`, at most `EventSubscriptionsMax` (64) at once, each holding at most `EventBufferSize` (64) unread events; beyond the maximum wraps `ErrStreamsFull` | `plan/post-release/features/spec-fleet-ui-9-tasks-notifications-and-alarm-pages.md` (live page updates, split from `fleet-ui-5` on 2026-11-23) |

**The join by device name.** `fleetui` answers a page's `Devices` and
`Device` by asking the estate part first: its answer is the set of devices
and their order, and a device the estate does not hold is not a device of the
page. For each registered device-fact part, it asks the batch method once per
request (or the `...Of` method for one device) and copies into each device
exactly the fields the table gives that part, matched by `Name`. A name a part
answers that the estate does not hold is ignored, because the estate is the
set; a device a part does not answer keeps that part's facts at their zero
value, which is "not reported". No field is written by two parts. For a part
that is not registered the join marks its facts not available on every device.
For a registered part that answers an error it marks them failed, and the page
shows that part's error text in place of its fields (an operator error,
`FailureOf`), never failing the page. In both cases no fact is given. In all
three cases the plain flags `Inventory.Reported`, `HealthReported` and
`LatestSample.Reported` stay false. `DeviceDisplayState` is unchanged, so a connected device with
no health part is Unknown. Unknown is not healthy, so the count of its tree node
keeps the warning color: nobody has said that the device is well.

**The not-available state.** While no back end has registered a part, every
place that shows that part's answer renders one component instead: the text
"Not available on this hub yet." in `--text-secondary`, inside an element
whose class is `fleet-not-available-<part>`. It is a class and not an id,
because one page can show the state of one part in several places, and an id
names one element. A browser test finds it with `expect=attribute:selector=`
(`<part>` is the part's kebab-case name: `views`, `label-edit`, `inventory-health`, `latest-sample`, `relay-grant`,
`assignment`, `history`, `activity`, `device-config`, `config-history`,
`divergence`, `rollout`, `template`, `access`, `settings`, `device-view`,
`events`). It is a state of the page, not an error: the HTTP status stays 200,
and `ReadSnapshot` records which parts are absent instead of failing. In a cell
of a table row and beside a tree node there is no room for the sentence, so the
component has a short form there: a dash to the eye, with the sentence in the
same element for a screen reader and as the tooltip. Below, "dash" means that
short form. Where each part shows:

| Part | Pages, cards, sections and controls that show its not-available state |
|------|--------------------------------------------------------------|
| `ViewsPart` | The tree view menu lists the built-in views only, with the declared section showing the state; the saved filter menu of every table, which draws three fixed samples today (`devicesSavedFilters`) and reads the part from 2a on; the tree views and filters administration pages; the target list of the new rollout form, which keeps "Every device" and the groups of the built-in tree view and shows the state in place of the saved filters, where the form fails whole today |
| `LabelEditPart` | The confirm dialog of Add label and Remove label, in place of its fields. The pending change bar is not drawn |
| `InventoryHealthPart` | The Software card of the estate and group dashboards; the "software behind" line of the Needs attention card; the Version cell of the devices table (dash), its Version menu and its Version sort; the filter fields `version` and `model`; the `software version` level of the tree (dash); the Identity and Health sections of the side panel; the Identity, hardware and Health sections of the System tab; the model, serial, version and address rows of the Quick info card of the device dashboard (`quickInfoView`); the address row of the Management section of the System tab (`managementSection`), which then has no link to the device's own interface; the title, the breadcrumb and the Group card of a `version` node; the explanation of the Unknown state, which must not say that the device has not reported its health |
| `LatestSamplePart` | The Busiest devices card and its choices of a metric; "Peers up" of the Estate and Group cards; the CPU, Memory and Uptime cells of the devices table (dash) and their sorts; the filter fields `cpu`, `memory` and `uptime`; the Now section of the side panel; the usage, Peers and Interfaces cards and the uptime row of the device dashboard; the uptime row of the System tab |
| `RelayGrantPart` | The relay grant row of the side panel's Connection section; the "Relay profile granted" row of the System tab; the profile of the Console tab, when the device view part answers |
| `AssignmentPart` | The `group` level of a tree view (dash); the filter field `group`; the template row of the Config tab and of the device dashboard (dash); the configuration group row of the System tab; the Group cell of the Devices administration page and the Group row of its side panel; the title, the breadcrumb and the Group card of a `group` node; on the templates page, the devices that use a template and the count of connected ones |
| `HistoryPart` | Every chart of the estate, group and device dashboards; the history administration page |
| `ActivityPart` | The Alarms card; "Open alarms" of the Estate and Group cards; the Alarms cell of the devices table (dash) and its Alarms sort; the filter flags `has:alarm` and `has:task`; the Alarms tabs; the task panel, its list and the count on each of its tabs, which would print 0 today; the Tasks tabs and the Tasks page; the header task count, where the Tasks button carries no number and its label holds the sentence; the Open alarms section of the side panel. Two places show nothing: a tree row or an object header without an alarm badge, and one without a spinner. A mark that is missing claims nothing, so that is their stated absent state. The Needs attention card counts no alarm today, so it owes no row here |
| `DeviceConfigPart` | The device Config tab |
| `ConfigHistoryPart` | The history section of the Config tab; the Recent changes card; the audit administration page and the audit section of the device Tasks tab |
| `DivergencePart` | The divergence banner and diff of the device Dashboard and Config tabs (the diverged state itself still comes from the estate part) |
| `RolloutPart` | The Rollouts card; the estate Rollouts tab and the rollout page; the paused rollout line of the Needs attention card |
| `TemplatePart` | The templates administration page |
| `AccessPart` | The access administration page |
| `SettingsPart` | The settings administration page |
| `DeviceViewPart` | The System (resources and clock), Interfaces, Routing, Logs and Console tabs of a device |
| `EventPart` | Not shown as text: the page works without live updates, as it does today when the stream answers 503 |

The estate part is the one part without a not-available state: the fleet
routes mount only while it is registered (`sourceRegistered` reads its slot),
and the two prototype-only routes mount only while the event part is a
`Stepper`. On a real build a mounted route also asks, at each request, whether
the hub declares a device ("A hub that declares no device").

**An answer that is no page.** Three routes read a part and draw no page, so
none of them can hold the component. Each says the same sentence in its own
form:

| Route | Without its part | In |
|-------|------------------|----|
| The audit log export (`auditExport`) | Refused with an operator error and status 503, as it answers a source that fails today, never an empty file. The audit page shows its state and draws no link to the export | 2b |
| A command posted to the console (`consoleEntry`) | An entry of the terminal that holds the sentence. Nothing is sent to the device | 2c |
| An action (`POST /fleet/action/`) | A toast that names the part, and nothing is changed. A bulk action over a filter is refused whole | 2e, and 8b for the label edits |

**No figure reads an absent part as zero.** `fleetui` derives counts, rows and
filters from facts, and today a fact nobody answered is 0, empty or false. So
an absent activity part would show 0 alarms, `version:!1.4.2` would match every
device, and the Needs attention card would say "Nothing needs attention". The
rules below end that. They hold for a part that is not registered and for one
that answered an error, which shows its error text in place of the sentence.

| Derived from a part that gave no answer | Rule |
|-----------------------------------------|------|
| A cell, a count or a card | It shows the state of the table above: never 0, never an empty list, never good news. The alarm and task counts of the device view are `Fact`s |
| The Needs attention card | It draws the lines it can count, then one line per part it could not ask, naming what is missing. It never builds the filter of a line whose part gave no answer. It says that nothing needs attention only when every part answered |
| A filter field or flag | The filter is refused, as a malformed one is, with a message that names the term and the part: for `has:alarm`, that the alarms and tasks are not available on this hub yet, and to remove the term. The table keeps the last valid rows ("The last valid filter") |
| A sort column | It is refused the same way, and the table keeps the last valid sort. The column header is not a link |
| An assisted menu of values | It holds the state in place of its values |
| The default saved filter of an account | It is refused like any filter on a fresh address: the unfiltered authorized rows and the message |
| A tree level | One node named by a dash holds every device. It is never `(no version)` or `(no group)`, which would say that the devices lack the value. The built-in views keep working, as AC-8 asks |
| The Console tab, relay grant not reported | The profile reads "Not reported". The page does not say that the device refuses relayed commands, and does not send the probe that `consoleContent` sends for a refused grant. The device still judges each command |

**One value that knows its origin.** Two judges found places the tables of this
section had missed, because an empty text stood for "the device has none", "the
device did not say" and "the hub does not know" alike. So a value that a part
answers can no longer be a plain one. The tables describe the places; the types
and the registry walk below prove them.

`Fact` is one generic type, declared in `fact.go`. It holds a value and one of
these states. Both are private, and one method answers the value together with
whether it is given:

| State | Who sets it | What a page shows |
|-------|-------------|-------------------|
| Given, a measured 0 included | The part | The value |
| None | The part, when it knows that there is no value: a device in no group | The "No value" dash of today |
| Not reported, the zero value of the type | Nobody: the part left the fact alone | "Not reported", or its dash where room is short |
| Not available, with the part's name | The join only, for every fact of a part that is not registered | The not-available state of that part, short or long |
| Failed, with the part's name and its error | The join only, for every fact of a part that answered an error | The error text of that part |

| Rule | How |
|------|-----|
| Every device fact outside the estate part is a `Fact` | The texts and the address of `Inventory`, the relay grant and its profile, `Group`, `Config.Template`, the figures of `LatestSample` and of `Resources`, and the alarm and task counts of the device view. The `Reported` flags stay: they say that a report arrived. The health list is read behind `HealthReported` and the state of its part |
| The shared helpers take a `Shown`, not a text | A `Shown` is what a place draws: a text, or the state of a missing one with its part. `CellView`, `ValueView`, `TagView`, `FigureView`, `CrumbView`, a title, a legend count and a tab count hold one, and so do the cell functions of `component_table.go` |
| A `Shown` has two sources | A `Fact` with the function that writes its value; or `Own`, for the page's own words, a fact of the estate part, and a row of a table whose one part has answered. `Own` takes a text, so a `Fact` cannot be handed to it without asking whether it is given |
| One component draws every state | `component_unavailable.templ`. The four "No value" dashes of the templates and the two "Not reported" ones are drawn there and nowhere else. The "No label" dash stays where it is, because labels are a fact of the estate part |

A usage bar takes the same value in place of its `Known` flag. What the
types cannot stop is a handler that asks, gets "not given" and writes a text of
its own. The registry walk finds that.

**The registry walk.** `TestEveryAbsentPartRendersNotAvailable` holds no list of
places. It reads the registries, so a page that a later spec adds joins it:

| Point | Rule |
|-------|------|
| What it serves | The parts of `sample.New` under a pinned clock, through `NewRoutes`, as `TestGalleryAddressesAreAnswered` does: once whole, then once per part, the estate part excepted, with that part left out, and once per part with that part answering an error |
| What it asks for | Every entry of the page, the tab, the fragment and the dashboard card registries, for each kind of object: the estate; a group node of every registered tree level, of a label level and of a missing label; a device that is connected and one that is offline; the tasks; the administration pages. A page with a side panel is also asked with its first row open. From each answer it follows the links and the fragment addresses, one of each shape (kind, tab, sub-view, row open or not), which reaches the forms and the sub-views no registry lists. The addresses are collected in the whole run, and every other run asks for the same ones |
| Fragments | Each is asked without an item, and with an item each answer names for it. A fragment that refuses an address without an item counts as reached only by an item it answers |
| What it does not ask for | The routes that draw no page ("An answer that is no page"): `TestAbsentPartOffThePages` judges the export and the console, and the actions have tests of their own. The assets and the event stream show no part. The alarm kind registry (`mustRegisterAlarmTab`) holds link targets only |
| Nothing is skipped in silence | An entry of a registry that no request reached fails the test and is named. A route of `declaredRoutes` that is neither walked nor named in the row above fails it too |
| A place | A named piece of an answer: a cell by its table, row and column; a value row, a figure, a legend line, a tag by its card and label; a title, a breadcrumb step, a tree row, a tab count, a menu, the body of a card |
| The judgment | A place whose content differs from the whole run came from the part. It must hold that part's not-available element, or the error text in the second run. Anything else fails and names the page, the place and both contents. So a dash, "Not reported", "(no version)", "(none)", 0, an empty list, good news and a place that vanished all fail, with no list of bad words |
| What the whole run must show | A column, a label or a count that is 0 or a dash in every answer of the whole run fails, because its loss could not be seen. The sample or the wrapper of the test then gives it a value |
| Exemptions | A table in the test, each row with its reason, and a row that nothing uses fails: the alarm badge and the spinner, which are absent marks; the event part; the state word, its donut and the color of a tree count, which read Unknown by rule; the lines of the Needs attention card, which have a test of their own |
| Order | The test holds an open list. An entry is a whole part, which is then not left out yet, because its handlers do not ask whether it is there; or a part with the kinds of place still open: filter, sort, menu, level or figure. Each work package from 2a to 2m takes its own entries off, an entry whose places all pass fails the test, and 2m deletes the list |

`TestAbsentPartWalkFindsAPlainValue` proves the walk itself. It walks routes
over a page registry of its own, which `export_test.go` lets it build. A page
there writes a plain dash, a 0 and "(none)" from an absent part and loses a
place, and one entry is reached by no request. It expects each to be refused.

**A node of an absent tree level.** The tree has one node for the level, which
holds every device ("A tree level" above). Its page exists, and shows:

| Place | What it shows |
|-------|---------------|
| Its address | The level's key without a value, as `/fleet/group/version/dashboard/`. That is the address of "(no version)" today. The address does not say why there is no value: each request decides from whether the part answered. So the same address shows the devices that lack a version once the part is registered |
| The address of a value, such as `version=1.4.2`, opened while the part is absent | The page with the state of the part and status 200. It never says that the group does not exist |
| Its title in the tree and in the object header | The key of the level, then the short form: "version" and the dash. Two absent levels stay apart |
| The title of the browser tab | "version, not available on this hub yet" |
| The breadcrumb of the group and of each device under it | The same title, as a link to the node |
| The Group card | A tag with the key and the short form, never "(none)" |
| The rollout form | No target for the node, as for the node of a missing label today. The state of the part stands in the list of targets |

`groupTitle` and `groupCardView` take the state of the level's part for this.

The filter field `state` is refused by no absent part. Without health reports a
connected device is Unknown, the word the table shows, so `state:healthy` matching nothing agrees
with the rows.

A part that answers, for a device that has reported nothing, is another case,
and keeps the behavior of today: the cell is a dash that says "Not reported",
and `version:!<every version>` finds those devices, which is the link of the
"Not reported" segment of the Software card. A figure over a scope where no
device has reported it reads "Not reported", not "0 of 0".

**A sample carries some of its figures.** `docs/architecture/fleet-interface.md`
rules that an unknown value is not zero. A real sample is partial by design
(`docs/architecture/fleet-config.md`, "Interval negotiation and device-side
hidden source producers"), and `HistoryLatestRow.Figures`
(`internal/component/managed/hub/managed_history.go`) keeps each gap, because it
holds only the figures that arrived. `LatestSample` of today loses the gap: one
`Reported` flag stands over plain numbers, so a figure that did not arrive is 0.

Each figure therefore becomes a `Fact` ("One value that knows its origin"), so
no reader can take the value and forget to ask whether the sample carries it.
Its zero value is "not reported", so a figure a part does not fill is a gap and
never a 0. A measured 0 is carried and is shown as 0. The two
administratively-down counts and the start time are facts too. `LatestSample.Reported` and `At` stay, and say that a
sample arrived and when the hub received it. The hub's time is used and not the
device's (`HistoryLatestRow.ReceivedAt`, not `DeviceTime`), so an age compares
one clock with itself.

| Figures | Carried from a real hub when the row holds | A real sample lacks them |
|---------|--------------------------------------------|--------------------------|
| CPU percentage | `cpu-used` | On the first tick, after a counter rollback, and from a host that is not Linux |
| Load | `load-1m` | When the host does not answer it |
| Memory used; memory total; memory percentage | `memory-used`; `memory-total`; both, with a total above 0 | When the host does not answer them. The total can arrive without the used figure |
| Storage used, total and percentage | `storage-used` and `storage-total`, with a total above 0 for the percentage | When the host does not answer them |
| Start time, from which the uptime is derived | `uptime` | When the host does not answer it |
| Traffic in and out | `traffic-in`; `traffic-out` | On the first tick, with no physical interface, when an interface has no counters, and after a rollback or a change of the physical interfaces |
| Peers established; peers down | `bgp-peers-established`; that and `bgp-peers-configured`, of which it is the difference | On a device with no BGP reactor. A reactor with no peer sends a real 0 |
| Interfaces up; interfaces down | `interfaces-up`; that and `interfaces-configured`, of which it is the difference | When the interface source does not answer |
| Peers and interfaces administratively down | Nothing carries them | Always. The down count then includes them |

The references of every field were taken with `gopls` on 2026-12-27. These are
all the readers outside the tests, and each changes in the work package named:

| Reader | Figures | With a figure missing | In |
|--------|---------|-----------------------|----|
| `deviceUptime` (`derive.go`), and through it the Uptime cell, the uptime rows of the device dashboard and of the System tab, the `uptime` filter field and the Uptime sort | Start time | The uptime is unknown, which each of them already handles. For a connected device the text is "Not reported"; an offline device keeps what it shows today | 2g |
| The CPU and Memory cells of the devices table and the Now section of the side panel (`handler_devices.go`) | CPU, memory and storage percentage | The dash of "Not reported", and no fill | 2g |
| `deviceCPU` and `deviceMemory` (`register_devices.go`): the fields `cpu` and `memory`, and their sorts | CPU and memory percentage | `NumberField` matches the device to no term, in either direction. In a sort, the devices without the figure stand together, outside the order of the values: before them when ascending and after them when descending, as `compareReported` does today | 2g |
| `dashboardMemoryCard`, `dashboardStorageCard` and `usageCard` (`handler_dashboard_device.go`) | Percentage, used, total | The bar is a dash with no fill, and each foot figure reads "Not reported" on its own | 2g |
| `latestFigure` and `Busiest` (`summary.go`), and the Busiest devices card | CPU, memory, storage, load, traffic, peers established | The device is not ranked. A ranking with no device reads "Not reported". Whether a sample can hold a metric becomes a question of its own: `rankRefused` and `Busiest` ask today by reading an empty sample, which would now refuse every metric | 2g, and 2h for the peers |
| `dashboardPeersCard`, `dashboardInterfacesCard` (`handler_dashboard_device.go`) | The peer counts, the interface counts | A row whose count is missing reads "Not reported", has no link and takes no part in the chart. With every count missing the card reads "Not reported", and never says that the device has no peer | 2h |
| `Figures` (`summary.go`) and "Peers up" of the Estate and Group cards (`estateFigures`, `handler_dashboard_cards.go`) | Peers established and down, and those administratively down | A device without the first two adds nothing. Once a device of the scope is left out, the figure says how many of the devices it covers, in its tooltip and for a screen reader. It says the same way that peers administratively down are not reported apart, where they are not. With every figure carried it says neither | 2h |
| `resourcesSection` of the System tab (`handler_device_system.go`), which reads `Resources` of `DeviceSystem` | CPU, load, memory, storage | As the cards of the device dashboard. This is a change of the contract that this spec makes, because the section shows the figures of a sample. `spec-fleet-ui-4-device-tabs-and-console.md` fills them | 2h |
| The sample: `latestAt`, `interfacesAt` and `systemAt`, the console text (`sample/history.go`, `sample/views.go`, `sample/console.go`, `sample/estate.go`) | All | Every sample device, an offline one included, has a sample, and `latestAt` carries every figure of it, the administratively-down peers as a 0. So no page of the sample changes, and AC-15 holds | 2g, 2h |

**What zero or empty means in the other facts.** The same question was asked of
each field that the device-fact parts and the activity part answer:

| Field | Can zero or empty mean "not reported"? | What says so |
|-------|----------------------------------------|--------------|
| `Inventory.SoftwareVersion` | Only with no report, because a report without a version is refused | `Inventory.Reported` |
| `Inventory.Model`, `Serial` | Yes, also inside a report: a host without DMI data sends none | Empty reads "Not reported". No device sends an empty model as a fact |
| `Inventory.Build`, `Kernel`, `ManagementAddr` | Yes, always: no device sends them | Empty, or the invalid address, reads "Not reported". The comment that says an invalid address means "none is configured" is corrected |
| `Health` | An empty list is a fact: the device reported no component | `HealthReported` |
| `HealthComponent.Detail`, `HardwareItem.Detail` | No. Empty means that the device gave no reason or no reading for the item | Nothing is needed |
| `DeviceSystem.Hardware` | Yes. The part adds an item only for hardware the report marks available, so an empty list is no list of 0 items | The section says that the device reported no hardware, as today |
| The alarm and the task count of a device | No, once the activity part answered: 0 is a count over the hub's own list | Each count is a `Fact` |
| `RelayGranted` | Yes today | The new relay grant fact. `RelayProfile` is read only when a grant is reported and given |
| `Group`, `Config.Template` | No, once the assignment part answered: the hub's own configuration assigns them, so empty means none | The part answers the state None of `Fact` |

The rows of the Interfaces, Routing and Logs tabs also come from
`DeviceViewPart`, and they are not figures of a sample. This spec leaves their
contract as it is. An interface rate can lack its first tick too, so
`plan/post-release/features/spec-fleet-ui-4-device-tabs-and-console.md`, which
fills the rows, decides that field and has `Fact` to use.

The part is declared once, where the field, flag, column or level is registered
(`registerDeviceFields`, `registerDeviceColumns`, `registerDeviceLevels`): each
registration names the part it reads, the estate part included. One that names
none panics at process start, so a later spec cannot add a field that reads
zero. This holds for the device filters, columns and levels only, because a
device row joins several parts. The rows of every other table (alarms, tasks,
rollouts, audit, logs, interfaces, peers) come from one part, whose absence
replaces the whole table. So the shared `FilterSchema` and `ColumnSet` keep their
calls, and those tables do not change.

One device parse and one device sort take the parts that gave no answer beside
the text, and refuse with an error that wraps `ErrFilterRefused` or
`ErrSortRefused`. Every production reader of a device filter uses them:

| Reader | What a refusal prevents |
|--------|-------------------------|
| `QueryDevices` (`table.go`) | A table that lists the wrong devices |
| The bulk actions over a filter (`handler_devices_action.go`, both parses) | An action on every device, because `version:!1.4.2` would match them all. The action is refused whole and nothing is staged |
| The target of a rollout (`handler_rollouts.go`) | A rollout page that counts and links the wrong devices. It shows the state in place of the count |
| `NeedsAttention` (`summary.go`) | A false line. It skips the line and names the part, as above |

`Figures` takes the unanswered parts as well.

**The schema of an opt-in package.** `bus hub tree-view` needs a YANG module in
`internal/component/web/fleetui/yang`. The generator of the composition root
would link that module into every `ze`: `discoverSchemas`
(`internal/le/plugin/imports/pluginimports.go`) names every directory
`yangglue.DaemonSchemaPackages` answers, and `filterTagged` gates only the
packages `feature-gates.txt` lists, where `ze_fleet_ui` must not be (ruling of
2026-12-07). So the generator learns to leave an opt-in schema package to the
file that links it.

| Point | Rule |
|-------|------|
| The one declaration | The build line and the blank import of the hub's hand-written file. `cmd/ze/hub/register_fleet_ui.go` (`ze_web && ze_fleet_ui`) blank-imports `fleetui/yang` beside `fleetui`. Nothing else names the package, and the generator names no feature |
| What the generator reads | Every hand-written, non-test Go file under `cmd/` and `internal/` that carries a build line and blank-imports a discovered schema package by its exact path. Files of the composition root, generated files and test trees are not read |
| When a file is opt-in | Its build line, evaluated whole with its `\|\|` and `!`, holds under the tags of no shipped flavor. The shipped tags are those of `buildflavor.Shipped`, which reads `cmd/ze/build_tag_*_test.go`, and those of `feature-gates.txt`. Both lists exist, and `internal/le/rfc` already reads the first |
| Tags it cannot judge | An operating system, an architecture or any tag not named `ze_*` never makes a file opt-in, so the package stays in the composition root, as today |
| What is left out | A schema package that at least one opt-in file imports, and no tagged file of a shipped build. The rule covers both halves of `discoverSchemas`, the `.yang` sources and the hand-written registrations |
| What it does not cover | Plugins, commands and service blocks. They keep the `codegen:skip` marker, and nothing here needs a second way for them |
| Failure | A file that cannot be read or parsed, or a flavor list that cannot be read, stops the run. The flavors are read only when some tagged file imports a schema package |

The nodes an `augment` adds live in the module that writes them
(`model.Module.Grafts`), so a build without the package has no `tree-view` node.
The module stays in every list of sources, because only the composition root
decides what a build links:

| Reader of the schema packages or of their generated Go | What it does with `ze-fleet-ui-conf` |
|--------------------------------------------------------|--------------------------------------|
| `pluginimports.discoverSchemas` | Leaves it out of `all.go` and of the `all_<tag>.go` files. The one reader that changes |
| `internal/le/yang/glue` (writing, checking, the build cache) | Generates and checks its `compiled.go` and `register.go` like any module, so `zem` builds and a stale file is refused |
| `DaemonGeneratedFiles`, read by `internal/le/arch/tier/gates.go` | Keeps telling a file not generated yet from a stale one |
| `internal/le/arch/enumeration/generated.go` | Checks its generated files |
| `internal/le/yang/duplicates/statement.go` | Checks it against every other module for a node declared twice |
| `internal/le/doc/surface` (`modules.go`, `surface.go`) | Names the public pages a change to it reaches |
| `internal/le/repo/inventory/compiled_schema.go` | Lists what the default composition root reaches, so it leaves the module out |
| `le` tools that link `plugin/all` (configuration claims, ports, command grammar, the catalogue, coverage) | Do not see it, because they judge what a default `ze` carries. `TestTreeViewSchemaOnlyInFleetBuild` judges it in a fleet build |
| `pluginimports.GateIndex` | Answers for plugin directories. No schema package is asked |

A module that every build links and that imports `ze-fleet-ui-conf` would bring
it back, because generated glue imports the package of an imported module.
`TestShippedZeLinksNoFleetSample` lists the real dependencies of each shipped
flavor, so it refuses that as well.

**The estate part on a real build.** `internal/component/web/fleetui/estate`
registers it from `init()` as a plain value that holds no dispatcher and no
account. The parts' methods take a context only, so the route wrapper of
`register.go` puts a viewer in it for each request: the account name, the
remote address, the session's authorizer, the web dispatcher bound to those
three, the editor manager and the accepted configuration tree. A part reads the
viewer from its context. With no viewer, or a viewer with no account, it
answers an operator error wrapping the unauthorized error, never an answer
under an empty identity. So one part serves two accounts at once and each sees
its own devices.

`Devices` dispatches `show fleet devices` and drops the rows marked `removed`.
`Device` dispatches `show fleet device | limit name <name>`. A refusal or an
error is an operator error wrapping the `source_errors.go` error that fits.
`Now` is the hub process's clock and `Estate.Name` the hub's host name (A-1); a
host name that cannot be read is an operator error, never an empty name.
`cmd/ze/hub/register_fleet_ui_estate.go` links it under
`ze_web && ze_fleet_ui && !ze_fleet_ui_sample`. `zem` is such a build, so
`./zem` serves `/fleet/` from this work on, while its hub declares a device.

**A hub that declares no device.** A Ze that serves no managed client shows no
fleet, even when its build links the fleet interface. The web server asks
`Enabled` once, at its start, and a reload can add the first device or remove
the last one. So the question is asked at each request, of the live
configuration.

| Point | Rule |
|-------|------|
| The question | Does the accepted configuration declare at least one client under `bus hub server`? `cmd/ze/hub/register_fleet_ui_estate.go` answers it from `liveAcceptedConfigTree`, read through `ExtractHubConfig`, the reader the hub itself uses for its clients. Before a configuration is accepted the answer is no |
| Who asks | `fleetui` holds the question as one function, registered once by that hub file. The sample build and `NewRoutes` register none, so they always serve |
| The routes | The wrapper of `register.go` asks before every fleet route: pages, fragments, assets, actions, exports and the event stream. When the answer is no, the route answers 404 after authentication. The operator error says that this hub declares no managed device, so it serves no fleet page, and that the fix is to declare a client under `bus hub server` and commit |
| The entry | `PortalService` gains the same kind of question, asked when a page is drawn. `PortalServices` and `portalTarget`, its two readers, leave out a service that answers no. So the portal menu and the mode switch omit Fleet, and `/portal/fleet` answers 404. The web package names no fleet word. A service without the question is always listed, as today |
| A fleet page open while a reload removes the last device | It keeps what it drew, because nothing is pushed to it. Its next request gets the 404, and the refusal is shown where the answer goes: a link shows it as the page, and a fragment shows it in its region. An action changes nothing. An event stream that is open is not cut for this. Once closed it is refused when the page reopens it, and the page shows its notice that the data is stale |
| A reload that declares the first device | The next request is served, and the next page drawn by any shell lists Fleet. No restart is needed |
| The device editors | `fleet-ui-6` asks the same question for its editors, through the same function |

**Push config targets one group.** A rollout goes to one whole group whose
configuration holds a `rollout` block, which this spec calls a staged group
(`plan/post-release/features/spec-fleet-5-staged-rollout.md`). It never goes to
a list of devices. So the action opens a form for a group, or is refused. The
server judges the posted selection, ticked rows and "every match" alike, when
the button is pressed.

| Selection | Answer |
|-----------|--------|
| Every device is in one and the same group, and the group is staged | The new rollout form opens for that group. It says that the whole group is the target and gives two counts, for example "Target: the whole group edge, 12 devices. You selected 5 of them." Nothing has started: the form previews the batches and asks before it starts |
| The devices are in more than one group | Refused. The message names the first groups and counts the others. The fix is to choose one group in the tree and start the rollout there |
| Some device is in no group | Refused. The message names the first such devices. The fix is to select the devices of one group, or to edit the configuration of the device itself |
| The group is not staged | Refused. The message names the group. The fix is to add a `rollout` block to it. Without that block, a commit already sends its configuration to every device of the group |
| The group of a device is not available, or its part failed | Refused, with the state or the error of the assignment part. No device counts as "in no group" for this |
| A selected device has left the table | It is skipped and named, as today, and the others are judged |

A refusal is a toast, leaves the rows ticked and starts nothing. A button that
opens a form changes nothing, so it has no confirm dialog. The count of the
group is the count of its devices that the operator may read. The number
selected travels in the address of the form, as `selected`, from 1 to
`DevicesMax`. It is for display only: no target is computed from it, and a value
outside the range is left out. The hub judges the group and the operator's
right to it again in `prepare`.

`StagedGroups` reads the accepted configuration of the request. The sample
stages one of its groups and leaves another unstaged, so both answers can be
seen. On a real build the action is refused until `fleet-2` registers the
assignment part. `fleet-ui-6` replaces the form and keeps this address and this
sentence.

**The tree views of the hub.** `bus hub tree-view <name>` holds a `title` and an
ordered leaf-list `level` of 1 to 8 keys; a hub declares at most 32 views. YANG
carries the bounds, so a commit, a reload and `ze config validate` refuse the
same text. A level that no device carries is accepted: every device then sits
under `(no <key>)`. A declared view named like a built-in one replaces it, as an
operator profile replaces a built-in profile. The part reads the accepted tree
of the request, so a commit shows on the next page with no apply step.

**Label edits.** The part asks the caller's profile for the right a typed `set`
or `delete` needs, reads the caller's estate, and skips and reports each
selected device it no longer holds. It stages each remaining edit in the
caller's own candidate through `EditorManager`, on every server block that
declares the device, because the blocks must agree. It never creates a client
entry.

The bar in the fleet header shows the caller's pending change count and a
"Review and commit" control. The part opens the caller's editor
(`EditorManager.GetOrCreate`) before it asks `ChangeCount`, as
`HandleConfigChanges` does: `ChangeCount` reads an open editor only, so after a
restart or an eviction it would answer 0 for changes that still wait. An editor
that cannot open shows its error in the bar, never a count of 0. A caller who
may not edit gets no bar, and no editor is opened for him.

"Review and commit" posts a fleet action that drops the staged label edits of
devices no longer declared, reports them, and opens the existing
`/config/commit` page. The fleet interface has no commit of its own.

| Client entry the caller's label edit belongs to | What the action does |
|--------------------------------------------------|----------------------|
| In the accepted configuration | Keeps the edit |
| Not in it, and the caller's pending changes hold something else for that entry: its creation, a copy, a rename, its secret | Keeps everything. The caller is adding that device in the same candidate, and the commit judges the entry whole |
| Not in it, and the caller's pending changes for it are label edits only | Drops those edits and names the device. Somebody removed it |

`/config/commit` can also be opened directly, and then nothing is dropped. That
page gets no second rule, because nothing harmful commits there. A label whose
old value is gone is a stale conflict (`entryStaleConflicts`,
`internal/component/cli/editor_commit.go`). A new label would bring back a
client entry that holds a label and no secret, and the configuration refuses an
entry without a secret (`internal/component/config/loader_extract.go`), a forced
commit included. The commit is refused as a whole, the message names the client,
and the accepted configuration stays as it was. The operator then uses the bar,
or `discard` with the path the message shows.

**Sign-out and the mode switch.** `POST /logout`, under the mutation wrap, ends
the request's session in the session store, clears the session cookie and
redirects to `GET /login`. The entry is drawn in the account menu of the fleet
header and in `topbarActions` of the other shells, only for a request that has a
session. A caller with header authentication, or any caller under
`--insecure-web`, has none: the entry is absent and the route ends nothing. The
Fleet entry of the mode switch is a link to `/fleet/`. It does not change the
`ze-ui-mode` cookie, so leaving Fleet returns to the shell the operator chose.

**The last valid filter.** The page keeps no rows between requests, so it keeps
the query. The query bar posts the last filter that parsed beside the new text.
A refused text reruns that filter over the current authorized rows, shows the
message and leaves the URL on the valid filter. A URL opened directly with a bad
filter has no earlier one and shows the unfiltered authorized rows. A sort
follows the same rule: the request carries the last sort that was accepted, a
refused one falls back to it, and a URL opened directly falls back to the
default sort. A filter or a sort that needs a part that gave no answer is
refused in exactly this way.

**The live-estate browser test.** The browser test runner gains a server kind,
`fleet-hub` (`WBServerFleetHub` in `internal/component/web/testing/parser.go`,
started by a new `zeTestStartFleetHubServer` in `internal/test/cli/cmd_web.go`,
the way `zeTestStartLGServer` starts a peer beside the daemon). It starts the
hub daemon with web enabled and a serving block declaring one client,
`edge-01`, with a fixed secret, the label `site lon`, and a fixed client
config written to `file/active/client-edge-01.conf`; then it starts a second
`ze` as the managed client `edge-01` against that block and waits until the
hub answers `show fleet device | limit name edge-01` with `connected` true and
`ack-result` `applied`, and `show fleet device health | limit name edge-01`
with `reported` true in its one row. The client sends its health right after it connects, so
without that second wait a page could be read before the report arrives. A
report that never arrives fails the test. `test/web/fleet-estate-live.wb` carries these option
lines:

| Option line | Why |
|-------------|-----|
| `option=needs-build-tag:value=ze_fleet_ui:state=present` | The fleet routes are linked |
| `option=needs-build-tag:value=ze_fleet_ui_sample:state=absent` | A real build: the sample would register every part |
| `option=server:kind=fleet-hub` | The hub with one real managed client |
| `option=timeout:value=90s` | Two daemons and a TLS handshake |
| `option=viewport:width=1600:height=1000` | The devices table shows every column |

It opens `/fleet/` and then the estate Devices tab, and expects: a row named
`edge-01`; its state cell, given in the table below; its Config cell "In sync"; its Labels cell `site=lon`; the side panel's
Connection section naming the client config's version hash, the 16 hex
characters `fleet.VersionHash` gives for the fixed config (computed when the
test is written and stated in its header with the bytes it hashes); on the
estate dashboard, the `fleet-not-available-activity` element inside the Alarms
card with the text "Not available on this hub yet."; and no element with the
sample marker "Sample data". The fleet browser tests run in CI once this
spec's verifier stage ("Carried from the prototype") builds the fleet tags;
until then the main thread runs this one locally as an owed command.

The state cell depends on the parts the build registers:

| Build | State cell of `edge-01` | Why |
|-------|-------------------------|-----|
| After work package 4, before 5b | "Unknown" | No health part is registered, so the page cannot show the report the hub holds |
| From work package 5b on, the finished build | The state its own health report gives: "Healthy", "Degraded" or "Down" | The inventory-health part is registered and the report has arrived |

The fixture's fixed client config decides which of the three words it is. Work
package 5b reads the components that client reports, writes the word
`DeviceDisplayState` gives for them into the test, and states both in the
test's header, as the version hash is. A test that accepts any of the three
words, or "Unknown", does not meet AC-11. AC-9's unit test keeps the proof that
a device with no health part is Unknown. The main session decided this on
2026-12-27 under Thomas's delegation; Thomas did not decide it ("Choices for
Thomas").

#### Criteria moved in

| AC ID | From | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|------|-------------------|-------------------|-----------------------------|
| AC-8 | `fleet-1` AC-14 | A fleet page on a real `ze_fleet_ui` build with the estate part registered and no other part | The dashboard and devices table show the declared devices from the registry; alarms, tasks, history, device tabs and declared tree views show "not available on this hub yet"; built-in tree views work | The live event stream is absent (the page works without live updates), because the events part is not registered |
| AC-9 | `fleet-1` AC-15 | A connected device with no health part registered | Its display state is Unknown, never Healthy | None |
| AC-10 | `fleet-1` AC-28 | `fleetui.DevicesMax` and the registry's `ManagedClientsMax` | Equal, checked by a test | None |
| AC-11 | `fleet-1` AC-29 | `test/web/fleet-estate-live.wb` on a build with `ze_fleet_ui` and without `ze_fleet_ui_sample`, one real managed client `edge-01` connected | The estate devices table shows `edge-01` connected, in the state its own health report gives, Config "In sync", label `site=lon`, and its config version hash in the side panel; the estate dashboard's Alarms card shows `fleet-not-available-activity` with "Not available on this hub yet." | No sample marker anywhere, because the sample registers nothing on this build |
| AC-12 | `fleet-1` AC-30 | Each part of the split table unregistered, with the estate part registered | Every page, card and section the not-available table names for that part renders "Not available on this hub yet." in `fleet-not-available-<part>`, with status 200, and every other part's content still renders. No count, cell, menu, tree level or card derived from that part reads as zero, as empty or as good news, and a filter or a sort that needs it is refused with a message naming the part | The event part shows no text, because a page without live updates is its stated absent state. A tree row or object header shows no alarm badge and no spinner without the activity part, because a missing mark claims nothing |
| AC-13 | `fleet-1` AC-31 | A device-fact part registered that answers facts for some estate devices and one name the estate does not hold | Each estate device carries exactly that part's fields for its name; devices it did not answer keep them not reported; the extra name appears nowhere; no field of another part changes | None |
| AC-14 | `fleet-1` AC-32 | A second registration of any one part, or a nil part | Panics at process start naming the part | None: it is a build composition defect |
| AC-15 | `fleet-1` AC-33 | The sample build (`ze_fleet_ui_sample`) | Every `test/web/fleet-*.wb` that existed before this spec, thirteen cases, passes unchanged, and no not-available element appears | None: the sample registers every part |
| AC-16 | `fleet-4` AC-12 (its devices table half) | Devices whose inventory and health `fleet-4` reports, on a real build with the inventory-health part registered | The devices table's Version column shows each device's reported software version; the side panel's Identity section shows model, serial number and version, and its Health section one row per reported component with its state word; a device that has not reported shows not reported, never a blank or a zero | None |
| AC-17 | Part registration moved from `fleet-4` and `fleet-8` (`fleet-1`'s part table) | A real build with the inventory-health and latest-sample parts registered over the dispatcher | Each part answers, per estate device, exactly what `fleet-4`'s inventory and health commands and `fleet-8`'s latest-samples query answer for that device; a refused dispatch is an operator error, never an empty answer | None |
| AC-18 | "The devices table" (the chosen columns) | The operator hides Version, moves Config before Labels, then sorts, filters and reloads in the same browser | The table shows the chosen columns in the chosen order after each step, and Device, State and the row actions offer no way to hide them | Another browser shows the default columns, because the choice is kept per browser |
| AC-19 | "An unknown value is not zero" (`docs/architecture/fleet-interface.md`), for a sample that lacks some figures | A device whose last sample is its first tick, so it has no CPU and no traffic figure, and a device with no BGP reactor, whose sample has no peer figure. On both, and on every real device, no count of what is administratively down | Every cell, section, row and card of a missing figure reads "Not reported", never 0 and never blank. The device matches no number filter on that figure, in either direction, and is not in a ranking by it. A total leaves the device out and says how many devices it covers. Every figure the sample carries is shown, a measured 0 as 0 | In a sort on the figure the device keeps a row, beside the others without it, because hiding it would hide a device |
| AC-20 | `fleet-ui-0` AC-10 | A real `ze_fleet_ui` build whose accepted configuration declares no managed client; then a reload that declares the first one, and a reload that removes the last one | With no client, every fleet route answers 404 to a signed-in operator with a message that says why and how to declare one, and neither the mode switch nor the portal menu of any shell lists Fleet. After the first reload the routes answer and Fleet is listed, with no restart. After the second, both are as at the start | A fleet page already open keeps what it drew until its next request, which gets the 404, because nothing is pushed to it |
| AC-21 | "Selection and bulk actions" (Push config) | Push config on a selection: devices of one staged group; of two groups; one device in no group; a group with no `rollout` block; the assignment part absent or failed | For the first, the new rollout form opens for that group, says that the whole group is the target, and shows its count beside the count selected. Each other case is refused with its reason and what to do, and nothing starts | None: no rollout ever targets the selected devices alone |

## Required Reading

### Architecture Docs
- [ ] `ai/rules/plugins.md`, `ai/rules/repo-maintenance.md` - the registration and gating rules the web routes, `cmd/ze/hub/service_web.go` and the fleet command registration follow
  → Constraint: a feature registers from its own `register*.go`; the hub names no feature.
- [ ] `docs/architecture/fleet-config.md` - "Device registry", "Inventory and health reporting", "Device metric sampling and hub-side history": what each command answers
  → Constraint: a device the caller may not read gets the same refusal as an unknown one.
- [ ] `ai/doors/system.md` - the web UI is a thin adapter over the dispatcher; `cmd/ze/hub` reaches a gated surface only through a gated file
  → Constraint: `cmd/ze/hub` is always on; the fleet interface is gated `ze_web && ze_fleet_ui`, so the real estate part is linked from a hub file under that build constraint, never imported by always-on code.
  → Constraint: a web surface never imports a protocol package to read state; it asks the dispatcher. The estate part reads `show fleet devices` through the dispatcher in the request's viewer.
- [ ] `docs/architecture/fleet-interface.md` - the data source seam, "A source answers facts, the package derives", the failures a source reports
  → Constraint: a source MUST answer an operator error wrapping a `source_errors.go` error where one fits, never an empty answer in its place (`internal/component/web/fleetui/source.go` `Source` doc).
  → Decision: the split keeps derivation in `fleetui` (`DeviceDisplayState`, the tree, the table): a part answers facts only.
- [ ] `website/AI.md` - "Website architecture": the website publishes the pages under `docs/` that its page list names
  → Constraint: the new guide page gets one row in `internal/le/site/docsmanifest.go`. Its public address follows from the `guide/` family, so no address is added.

## Current Behavior (MANDATORY)

**Source files read (moved from `fleet-1`, read on 2026-11-19; re-read on 2026-11-23):**
- [ ] `internal/component/web/fleetui/source.go` - `Source` is the union of six interfaces (`RegistrySource`, `HistorySource`, `ActivitySource`, `ConfigSource`, `DeviceViewSource`, `EventSource`); `sourceSlot` holds one; `MustRegisterSource` panics on a nil source and on a second.
- [ ] `internal/component/web/fleetui/source_devices.go` - `RegistrySource` (`Now`, `Estate`, `Devices`, `Device`, `TreeViews`, `SavedFilters`), `Device` and its fact structs, `DevicesMax` = 4096, `LabelsMax` = 32.
- [ ] `internal/component/web/fleetui/state.go` - `DeviceDisplayState`: offline when not connected, then diverged, down, degraded, and Unknown while `HealthReported` is false. `ConfigState`: in-sync, pending, rejected, diverged, never-fetched.
- [ ] `internal/component/web/fleetui/pages.go` - `ReadSnapshot` fails the whole page when `Alarms`, `Tasks` or `TreeViews` errors.
- [ ] `internal/component/web/fleetui/register.go` - every route mounts while `sourceRegistered`; a route's builder receives `web.RouteDeps`, which carries `Dispatch`.
- [ ] `internal/component/web/fleetui/sample/register/register.go` - the sample registers one source for every concern (`MustRegisterSource(newSource(time.Now))`).
- [ ] `cmd/ze/hub/register_fleet_ui.go` (`ze_web && ze_fleet_ui`) and `register_fleet_ui_sample.go` (`... && ze_fleet_ui_sample`) - the hub-side gates.
- [ ] `internal/component/web/testing/parser.go` - the server kinds `WBServerWeb`, `WBServerLG`, `WBServerChaos`, `WBServerLGNoEngine`, `WBServerDaemon`.
- [ ] `internal/test/cli/cmd_web.go` - `zeTestStartLGServer` starts a sink peer, then the daemon beside it.

**Read again on 2026-12-26, with what an implementer meets today:**
- [ ] `internal/component/web/fleetui/register.go` - `mustRegisterRoute` drops the `RouteDeps` it is given, so no handler reaches a dispatcher or an account's authorizer.
- [ ] `internal/component/web/fleetui/handler_devices.go` - `queryDevicesTable` drops a refused filter and draws every device.
- [ ] `internal/component/web/fleetui/derive.go` - `deviceUptime` reads `Inventory.StartedAt`, which no inventory report carries.
- [ ] `internal/component/web/fleetui/tree.go` - `ResolveTreeView` looks among the built-in views first, so a declared view of the same name is never reached.
- [ ] `internal/component/web/fleetui/register_devices.go` - `has:alarm`, `has:task` and the alarms sort read plain integers, and the text fields `version`, `model` and `group` read an empty string, when nobody answered.
- [ ] `internal/component/web/fleetui/summary.go` - `Figures` sums 0 of 0 peers with no sample, and `NeedsAttention` parses the filter of every line, so a refused field would fail the card.
- [ ] `internal/component/web/fleetui/source_devices.go`, `summary.go` - `LatestSample` holds one `Reported` flag over plain numbers, and `latestFigure` answers each of them as known, so a figure the sample lacks is ranked, filtered and drawn as 0.
- [ ] `internal/component/host/fleet_samples_linux.go`, `internal/component/iface/fleet_samples.go`, `internal/component/bgp/plugins/cmd/peer/fleet_samples.go` - each producer omits a figure it cannot give, and sends a measured 0.
- [ ] `internal/component/web/fleetui/handler_device_system.go`, `handler_device_console.go` - `RelayGranted` false is drawn as "None: the device refuses relayed commands".
- [ ] `internal/le/plugin/imports/pluginimports.go` - `discoverSchemas` imports every daemon schema directory; only `feature-gates.txt` gates one.
- [ ] `internal/component/web/editor.go` - `ChangeCount` answers 0 when no editor is open for the account.
- [ ] `internal/component/web/auth.go` - no sign-out route exists in any mode.
- [ ] `internal/component/managed/report.go` - `startSessionReporter` sends every report, health included, right after a client connects, then on its interval.
- [ ] `internal/le/site/fleetdemo/render.go` - `le` serves the sample in process through `NewRoutes`, so it depends on the `Source` type this spec removes.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Fleet interface seam | `internal/component/web/fleetui/source.go` `sourceSlot`, `MustRegisterSource`; `register.go` `sourceRegistered` | One source per build, all concerns | Replaces the single slot with one slot per part; the sample registers every part |
| Device display state | `internal/component/web/fleetui/state.go` `DeviceDisplayState` | Derives Unknown while `HealthReported` is false | Extends unchanged: an absent health part leaves `HealthReported` false, which is the owner's "health Unknown" |
| Page, tab, fragment and dashboard card registries | `internal/component/web/fleetui/pages.go` `registeredPages`, `registeredFragments`; `tabs.go` `MustRegisterTab`; `handler_dashboard.go` `dashboardCards`; `gallery_links_test.go` `TestGalleryAddressesAreAnswered` | List what a build can show; the test serves the addresses the gallery draws over the sample | Extends: the registry walk serves every entry with each part left out |
| Route deps | `internal/component/web/webroute.go` `RouteDeps.Dispatch` | Gives a route builder the web dispatcher | Extends: the fleet route wrapper binds it to each request's caller and hands it to the parts in the viewer |
| Device registry commands | `internal/component/managed/cmd_devices.go`, `cmd_reports.go`, `cmd_history.go`; `show fleet devices`, `show fleet device`, its `inventory` and `health`, `show fleet sample latest` | Answered by the daemon on every command surface, scoped to the devices the caller may read (`FleetDeviceScope`) | Extends: the parts read them, and inventory and health answer every device when nothing narrows them; no second reader of the registry |
| Accepted configuration | `cmd/ze/hub/gnmi_infra.go` `liveAcceptedConfigTree` | The parsed tree of the last accepted configuration, kept for services that read live state | Extends: `RouteDeps` carries this reader, and the views part reads the declared tree views from it |
| Portal entries and mode switch | `internal/component/web/handler_portal.go` `PortalService`; `component_breadcrumb.templ` `topbarActions` | Lists registered services in a menu; the mode switch names its three modes in the markup. The comment of `PortalService` says that a service is checked when a page is drawn, and no field does it | Extends: a portal service may mark itself as a mode, and the switch lists every such entry, so the web package names no fleet page. A service may also answer whether it is available, asked at each drawing |
| Bulk action over a selection | `internal/component/web/fleetui/handler_devices_action.go` `devicesTargets`; `handler_rollouts.go` `rolloutFormAddress` | The first answers the devices of a posted selection, the second the address of the rollout form for a filter | Extends: Push config judges the group of those devices and opens the form with the filter of that one group. No second reader of a selection and no second address |
| Generated composition root | `internal/le/plugin/imports/pluginimports.go` `discoverSchemas`, `filterTagged`; `docs/architecture/command-ownership.md`, "How Codegen Enables the Folder Test" | Names every schema package of the tree, and gates those `feature-gates.txt` lists | Extends: it leaves a schema package to the opt-in file that links it, read from that file's build line and import |
| Shipped build flavors | `internal/test/buildflavor/buildflavor.go` `Shipped` | Reads the tags of every shipped flavor from `cmd/ze/build_tag_*_test.go`, for the RFC evidence check and a `cmd/ze` test | Extends: the composition root generator is a third reader |
| Browser test server kinds | `internal/component/web/testing/parser.go` `WBServer`; `internal/test/cli/cmd_web.go` `zeTestStartLGServer` | Starts the process a browser test drives, with a peer beside it for the looking glass | Extends: a `fleet-hub` kind with a managed client beside the hub |
| Registered tree, table, filter and actions | fleetui/handler_tree.go, handler_devices.go, handler_devices_action.go and table.go | Render and filter the sample estate and dispatch selected actions. | Keep the last valid filter in the per-view URL or fragment request. On malformed input rerun the last valid query on current authorized rows, with a visible error. A fresh direct URL with no prior filter uses the unfiltered authorized set. |
| Candidate and account | web.EditorManager (editor.go), SessionStore (auth.go), ReadUIModeFromRequest (ui_mode.go) | Authenticate the request, select the shell and isolate a user's candidate for hub configuration. | Reuse these mechanisms for bulk labels. Enforce mutation and target permission both on stage and commit. Ordinary navigation neither grants a role nor modifies the candidate. |
| Preferences and CI stage | internal/core/statestore, pkg/zefs/keys.go; internal/le/verify/engine/stages.go | Register permitted persistent keys and select the test build per verification stage. | Put the saved filters under the owning account's key. No stage builds a fleet binary today, so add one: it builds the sample binary and the real binary separately and runs each suite on its own. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | The web and command presentations read facts through the registered operation under the caller’s identity. |
| `docs/architecture/fleet-interface.md` | A source answers facts, the package derives | the // Design: page of internal/component/web/fleetui/source.go | "A source answers facts only" | agrees | Use caller-scoped source facts and the shared derivations to keep rows, totals and linked detail views consistent. |
| `docs/architecture/fleet-interface.md` | Components | the // Design: page of internal/component/web/fleetui/source.go | "An unknown value is not zero" | agrees | Every figure of a sample says whether the sample carries it. A page shows a missing one as "Not reported", and no filter, ranking or total reads it as 0. |
| `docs/architecture/fleet-config.md` | Interval negotiation and device-side hidden source producers | the page of the sample producers this design reads | "omits absent or compiled-out owners" | agrees | The latest-sample part keeps each gap of `HistoryLatestRow.Figures` in place of filling it with a 0. |
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Adding a command to one interface by hand is the defect." | agrees | The fleet pages add no command. The estate-wide inventory and health reads are the existing commands without their `limit`, so every interface gains them. |
| `docs/architecture/web-interface.md` | Component Structure | anchored to internal/component/web/fleetui/register.go | "Every page, fragment and editor is a templ component." | agrees | Use the current fleet templates and fragment handlers for page rendering. |
| `docs/architecture/testing/ci-format.md` | Syntax Overview | the // Design: page of internal/component/web/testing/parser.go | "All lines use key=value format" | agrees | Extend only the named fleet-hub fixture option. Existing test directives retain their grammar. |
| `docs/architecture/testing/runner-architecture.md` | Web test format (`.wb`) | anchored to internal/component/web/testing/parser.go | "Web tests live in `test/web/*.wb`" | agrees | The live-estate case uses the same headless browser driver and fixture lifecycle as the existing sample cases. |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "Always-on code MUST NOT import a gated package." | agrees | `cmd/ze/hub/register_fleet_ui_estate.go` carries the build constraint and is the only importer. Builds without the fleet interface still serve the fleet commands. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/source.go | "The proposed alarm defaults apply together. A missing relay grant stays visible while the device is offline. A measured alarm uses its existing threshold duration after reconnect. Causes match within one device. Thomas selected “Use all three defaults”." | agrees | A relay grant is independent of connectivity. Use the hub’s cause result for one device and its configured resource duration. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/source.go | "Thomas chose the following rule for Resource high at reconnect. “End the old occurrence. Show a new alarm only if fresh samples qualify.”" | agrees | A reconnect ends the old resource occurrence. Its historical opening and clearing survive, and any new qualifying interval has its own identity. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/source.go | "When a critical alarm becomes visible again after its cause clears, show its toast to an authorized viewer of the affected device. Thomas selected “Show the critical toast”." | agrees | The post-release notification provider checks visibility before delivering the critical recovery toast. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/source.go | "For Force complete on a staged rollout, Thomas chose “Leave unstarted devices on their prior version”." | agrees | The rollout result distinguishes devices admitted to the change from devices that keep their prior version. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/source.go | "Thomas chose “Add the device Alarms tab”. The post-release device page offers the same authorized alarm rows as the device filter on the estate or group Alarms tab." | agrees | The shared device navigation includes its Alarms tab and uses the same authorized device filter as the estate view. |
| `docs/architecture/fleet-interface.md` | The devices table | Live fleet interface | "over the unfiltered table" | departs | An invalid filter on an existing view keeps its last valid query and exposes the error. A fresh URL can use the unfiltered authorized set. |
| `docs/architecture/zefs-format.md` | Key Registry | anchored to pkg/zefs/keys.go | "All known key patterns are registered in `pkg/zefs/keys.go` via `MustRegister()`" | agrees | One bounded, private key per account holds the saved filters. The account comes from the authenticated request and is checked as a key segment before the key is built. |
| `docs/architecture/storage-backends.md` | Durable publication | anchored to pkg/zefs/keys.go | "Sync failures are returned to the caller." | agrees | A saved filter is confirmed only after the store reports success, and a failure is shown to the operator. |
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | the door every change reads | "In the daemon, `statestore` under a key in `pkg/zefs/keys.go`, never `os.WriteFile`" | agrees | The saved filters go through `statestore` under the new key. |
| `docs/architecture/fleet-config.md` | Config Storage (Hub Side) | Managed client and preference keys | "The hub may write the configuration of a declared client at any time" | agrees | Bulk labels stage changes to the hub declaration. Saved per-account filters never overwrite a managed client’s desired configuration. |
| `docs/architecture/testing/verify-freshness-scope.md` | Certificate | The CI stage selection in stages.go | "The manifest records each path at the content the stages read." | agrees | Name the estate fixture, stage runner and real build-tag inputs in its freshness accounting. The separate sample stage must not stand in for the operational fixture. |
| `docs/architecture/plugin/feature-gates.md` | Dependent gates and dependent files | Gated real and sample binaries | "the tagged blank import is the gate" | agrees | Keep separate real and sample composition imports. Verify the ordinary shipped flavor cannot link the sample package. |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | The fullStages registration checks | "Every call to one sits in a `register*.go` file" | agrees | The operational adapters register from init in their owning register files. The targeted stage sits alongside existing plugin registration checks. |
| `docs/architecture/fleet-config.md` | Design decisions | Fleet managed service design | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload: the next handshake presents the certificate the configuration names, the listener keeps its socket and no session is closed, as the web and looking glass listeners do. The certificate stays in the configuration's `pki` block. In Thomas's words (voice-transcribed): "Keep the certificate in the configuration." and "In that case on commit we can perform the certificate change on the listener."" | agrees | UI-2 consumes authenticated registry facts. The listener and its certificates retain their existing reload behavior. |
| `docs/architecture/fleet-config.md` | Design decisions | Fleet managed service design | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”. An authorized operator can commit the first or a later version of a declared device’s configuration while it is offline, through the post-release fleet web surface." | agrees | The estate tree may list devices before first contact. Bulk labels edit the hub’s declarations. Fleet-ui-6 owns the separately authorized creation and later editing of client config from its device tab. |
| `docs/architecture/fleet-alarms.md` | Alarm kinds | anchored to pkg/zefs/keys.go | "An alarm is a derived condition true right now; nothing is acknowledged or silenced." | agrees | UI-2 consumes open alarm counts through the authorized hub alarm query without changing alarm derivation or storage. |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 on `fleet-alarms.md` | "For a declared device that has never connected, Thomas chose “After the configured offline grace period from declaration”." | agrees | UI-2 renders the alarm counts reported by the hub alarm store without altering never-connected grace-period timing. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-11-23 on `plugin-system.md` | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | UI-2 adds a browser verifier stage for the fleet UI without changing offline config-parse plugin query mode. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | No routing plugin is touched. The fleet pages are web handlers in the hub process. |
| `docs/contributing/gh-pages.md` | Render the fleet demonstration | the // Design: page of internal/le/site/fleetdemo/render.go | "The action serves the fleet pages in process" | agrees | `le` keeps serving them in process through `NewRoutes`, now over a set of sample parts. The step control stays hidden and the sample-data tag stays shown. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | Every new file stays behind `ze_fleet_ui`, which only `zem` and `zem-demo` set. The estate part makes `zem` serve `/fleet/`; a default `ze` still links none of it. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able" | agrees | The row lets a feature stay opt-in under an explicit ruling, and the 2026-12-07 ruling on `fleet-interface.md` is that ruling. The changes to always-on commands and to the web package add no gate. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | No ExaBGP or BGP package joins or leaves a gate. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | the page that rules where a feature's YANG lives | "MUST NOT exist in a binary that does not carry X" | agrees | `tree-view` has meaning for the fleet interface only, so `ze-fleet-ui-conf.yang` defines it by `augment` of `bus hub`, inside the gated package. The composition root generator leaves that package to the tagged hub import, so a build without the interface has no such node ("The schema of an opt-in package"). |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | The looking glass keeps its authentication mode. No file of it changes. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | Sign-out ends a web session and clears its cookie. The cookie's name, scope and login contract stay, so the looking glass still matches. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication" | agrees | No looking glass route changes. The fleet fragments and pages share the web server's one authentication wrap. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | The fleet parts apply the same rule: each dispatch carries the request's account and its session authorizer, never one captured at start. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The web UI always requires a login, while a looking glass may be served open" | agrees | Every fleet route keeps the authentication wrap. Sign-out redirects to `GET /login`. Under `--insecure-web`, the existing loopback-only switch, there is no session, so the entry is not drawn. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No authentication mode or secret leaf is added or renamed. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | The looking glass listeners and their transport are unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No looking glass API route is touched. |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "warns when a container's writable layer or volume reaches 90% of its storage cap" | agrees | The new store key is not a container key, and no container check changes. |
| `docs/architecture/container/image-store.md` | Design decisions | decision of 2026-12-24 | "proposes a larger cap first" | agrees | No container doctor fix line changes. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "uses the active saved filter records in an existing backup" | agrees | Those records are the inputs of BGP and firewall filters. This spec's saved filters are table searches of one account, so a restore never requires them. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "stage the selected configuration with its filter inputs" | agrees | A saved table filter is no filter input, so it takes no part in the staging of a restore. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is untouched. The saved filters are restorable data, so a key in the store is their right place. |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address group" | agrees | No address list is added. |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | The saved filters follow the same pattern: a bounded value under a registered key, no raw file. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | The estate name is the hub's host name, read from the kernel with no name lookup. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Nothing in this spec resolves a name. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | No DNS setting is added. |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "completes its value from that declaration" | agrees | The `name` key of the inventory and health commands keeps its declared type, so completion is unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "a command path names the subject and stops" | agrees | The estate-wide read is the bare path, and one device is `limit name` after it. No new subcommand carries the scope. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "It may narrow that answer, extend it, transform it" | agrees | The bare commands answer a list of devices, and `limit name` narrows it to a list of one row, so the pipe keeps the data format of the answer it works on, as the generic `where` does. Today the bare commands refuse and the narrowed ones answer a document. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | BGP restart storage is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "renders its scalar key-value block above" | agrees | Both forms use the shared renderers with no layout of their own, so the one row of a narrowed answer is drawn as key and value rows. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "are retired into `show bgp`" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and `commit`; no" | agrees | No interface command is added. Label edits take the same road: the candidate and `commit`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`" | agrees | The shell interface commands are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | Inventory and health stay the two subjects they are, and no summary subcommand is added for the web. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | Narrowing stays `limit name`, and no other pipe name is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | The shared renderer fits the unnarrowed answers; structured output keeps its shape. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Every operational answer uses lists of rows carrying identity fields" | agrees | The unnarrowed answers hold a list of rows, each with its device's `name`, never a map keyed by device. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP peer row changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | No route row changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "One word typed after the command is the value of that selector" | agrees | `name` stays the default selector of both commands, so one word still selects one device. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "names a view that command registers" | agrees | No view is registered. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | The dispatcher keeps refusing leftover words; only the absent `limit` gains an answer. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "The type belongs to the command's key" | agrees | The `name` keys keep the type they declare. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the value is a registered BGP address-family name only" | agrees | No address family key is involved. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | The parts dispatch the current spellings only, and this spec no longer names the former ones. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "whose name is the name of one of that command's child commands" | agrees | No view and no child command is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | The parts always send `limit name`, so a device named `health` or `inventory` is read correctly. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form, as on other routers" | agrees | No RIB command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "it narrows the command's own data, in the daemon or the plugin, before the command answers" | agrees | The handler reads one device when `limit name` is present, and every allowed device when it is not. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP peer answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP summary changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | No BGP state cell changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | No BGP history row changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The rows reuse the keys the one-device answers have today, and `removed`, which `show fleet devices` has. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "When you have a list of peers you index them by peer name" | agrees | The fleet commands already select a device by `name`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip" | agrees | No BGP peer key changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | No BGP peer key changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects a configured name only" | agrees | The `name` key of the fleet commands selects a declared device name only. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | That is the BGP announcement commit. Label edits use the configuration commit. |
| `docs/architecture/command-ownership.md` | How Codegen Enables the Folder Test | the page that describes the composition root's generation | "Packages containing `yang.RegisterCompiledModule` calls -> adds to `all.go` schema imports" | departs | One exception is added: a schema package that a tagged hand-written file links, under a tag no shipped build sets, is left to that file. Every package of today still goes where it goes now. |
| `docs/architecture/command-ownership.md` | The CLI command owner | the page that describes the composition root's generation | "Three reasons stop the composition root from naming a command owner" | agrees | Those reasons are about command owners and stay. A schema package gains its own reason, computed from the import that links it, as the first of the three is computed from the import graph. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "one looking glass serves HTTP and HTTPS at the same time" | agrees | No looking glass listener changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | The fleet pages and the sign-out route are served by the web listener as it is. No certificate is selected here. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A web server whose certificate name does not resolve is not started" | agrees | The fleet routes mount on the web server only when it starts, and add no condition to its start. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "serves a listener on a non-loopback address over TLS only" | agrees | No looking glass route or listener is touched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane feature is configured here. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | The tree view bounds live in YANG, so commit, reload and `ze config validate` give one verdict. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | No firewall or VPP code changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No data-plane selector is added. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into" | agrees | No BGP engine step changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | No BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in" | agrees | No BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No route is originated or forwarded by this work. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No filter chain changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | A panic at registration (AC-14) is a defect of the build, never of a configuration. A tree view that cannot be read leaves the built-in views and shows its error in the view menu; ze and the other pages run. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | No data-plane mismatch is possible here. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold for the additional services only" | agrees | The fleet interface is an additional service and never holds the boot. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | The fleet interface is no plugin and adds no `mandatory` entry. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | The boot failure path is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Configuration apply order is independent of process startup" | agrees | A page reads the accepted tree of its own request, so no apply step is added and none is reordered. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | No reactor code changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "choose their peers under the lock, release it, and then write" | agrees | No reactor code changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition" | agrees | No BGP peer code changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | A label commit is an ordinary commit and changes no neighbour. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The levels of a tree view are an ordered leaf-list for the same reason. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS code changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | A label edit asks the caller's profile for the same right as a typed `set` or `delete`, so a `read-only` account can stage nothing. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session" | agrees | No BGP session rule changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | No policy route is involved. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "a service that fails a post-parse check (other than a policy route) is still left out alone" | agrees | A `tree-view` block in a configuration started by a build without the fleet interface is an unknown key, and that start takes the earlier configuration path as it does for any refused text. |

## Data Flow (MANDATORY)

### Entry Point
- A fleet web page request on a build with `ze_web && ze_fleet_ui`.

### Transformation Path

Use the registered web route’s authenticated request, fleet mode and session principal for every mutation. Requesting a different shell does not give the browser a different identity or rights. For a bulk label change, resolve each selected device against the current authorized estate; skip and report missing or newly disallowed targets before staging the others. Edit each matching server/client declaration in the caller’s existing hub candidate, keeping duplicate-listener declarations consistent, then display the staged diff and commit through the hub’s normal transaction. A concurrent registry change or abandoned editor must never stage or commit another user’s candidate. The authorization, session cookie and general editor already exist. Reuse them through RouteDeps rather than introducing a separate fleet login or candidate.

Keep preference writes scoped to the authenticated account. A private filter string is not data authorization: run it only against the current permitted facts. The real adapter must pass the caller’s trusted dispatcher identity on each read, not bind the first visitor at process startup. A registered part holds no account and no dispatcher. If the registry refuses a single named lookup, expose the appropriate typed refusal. Missing and unavailable data do not turn into an empty successful result.

1. The web server authenticates the request. The fleet route wrapper answers 404 when the hub declares no device, and otherwise puts the viewer in the context.
1. The estate part dispatches `show fleet devices` as the request's account and decodes the rows into `fleetui.Device` facts.
2. The interface joins every registered device-fact part by name; it marks the facts of an absent part not available, and those of a part that answered an error failed.
3. The page renders; a part that is not registered renders its not-available state.

### Changed-Wire Census

**Search evidence:** Searched the fleet UI and its sample, the web test parser, CLI runner, stage selection, browser JavaScript and repository .wb, .ci, shell and Python files for MustRegisterSource, ReadSnapshot, queryDevicesTable, devicesActionAnswer, needs-build-tag and WBServerLG. The existing sample registration and the looking-glass fixture are positive controls for the two build paths. The browser tests fleet-devices-filter.wb and fleet-tree-selects-device.wb exercise the existing readers. On 2026-12-27 the Go code, `test/`, `docs/` and `features/` were searched for the two command lines, their wire names and their two handlers: the Go readers are in the census rows below, no `.ci` file decodes the answer itself, and the pages are in "Pages to correct". The same day `internal/` was searched for every reader of the device filters, columns and levels.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Fleet typed source | writer | `fleetui/sample/register/register.go` and `fleetui/sample/source.go`, estate data and SavedFilters | The review build registers one value implementing the complete Source. | Register that same sample behind each part. Preserve sample values and method bounds. |
| Fleet typed source | writer | Planned `fleetui/estate/estate.go`, inventory.go, samples.go and views.go plus the tagged hub registration | The current `show fleet devices` and named-device dispatcher results supply estate registry facts. | Operational parts project only their existing public fields and preserve errors and unavailable states. |
| Fleet typed source | reader | `internal/component/web/fleetui/pages.go` ReadSnapshot and the object and fragment handlers; `register.go` mountedSource | The page builds its Snapshot from Source before it derives displays. | Join by device name inside the request. An absent optional part is marked unavailable; a missing estate part leaves the routes unmounted. |
| Devices query and actions | writer | The fleet page templates, links, bulk-action selection and `assets/fleet.js`; browser users and saved URLs | The devices pages encode the tree, current filter, selected targets and page in server requests. | Carry the last valid filter as described in the Task. Derive the acting identity on the server. |
| Devices query and actions | reader | `fleetui/handler_devices.go` queryDevicesTable, `handler_tree.go`, `handler_devices_action.go` devicesActionAnswer and browser .wb tests | The table parses the selected view and gives an error on a bad term. The bulk handler reads the selected action from form values. | Keep existing link shapes and replay saved URLs. Revalidate current selections and account rights at stage and commit. |
| Per-account preferences | writer | Planned views.go stored-preference actions using the borrowed statestore and registered ZeFS keys | The current sample supplies SavedFilters; it has no durable account-scoped preference writer. | Write bounded, versioned account-specific values. Report a failed persistence attempt to the owner. |
| Per-account preferences | reader | ViewsPart.SavedFilters and TreeViews, `handler_admin.go` adminFiltersContent and the devices filter menu | The existing sample returns typed SavedFilter records for callers. | Use the authenticated account to select keys. An absent record takes the documented default without loading another user’s settings. |
| Inventory and health answers | writer | `internal/component/managed/cmd_reports.go` handleFleetDeviceInventory and handleFleetDeviceHealth | Each builds one document for the named device and refuses with no name. | Both answer a `devices` list, with one row when a name is given. |
| Inventory and health answers | reader | `internal/test/fixture/misc_fixture_managed_fleet_reports.go`, `internal/component/managed/cmd_reports_test.go`; the planned `fleetui/estate/inventory.go` and the `fleet-hub` wait of `internal/test/cli/cmd_web.go` | The fixture and the tests decode the document's fields at the top level. | They read the same fields in the row. The planned readers are written against the list. |
| Composition root | writer | `internal/le/plugin/imports/pluginimports.go` discoverSchemas | It names every daemon schema package. | It leaves out a schema package an opt-in file links. |
| Composition root | reader | `internal/component/plugin/all`, linked by `cmd/ze` and by the `le` tools that judge the product schema | They link what the generator wrote. | None sees a change: no module of today is opt-in. |
| Browser fixture declaration | writer | `test/web/fleet-estate-live.wb` (planned) and existing .wb authors | Existing fixture files use option=server and needs-build-tag to describe a test daemon. | Introduce the fleet-hub server kind with the real/synthetic tag expectations. The existing sample fixtures retain their own build. |
| Browser fixture declaration | reader | `internal/component/web/testing/parser.go` ParseWBFile, `internal/test/cli/cmd_web.go` suite server selection, `internal/le/verify/engine/stages.go` | The parser enumerates WBServer kinds. The test runner already starts a peer alongside the LG daemon. | Parse the new kind, start and join the managed test peer, and select the real tagged fixture separately in CI. |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Web to daemon | `web.RouteDeps.Dispatch` with the request's caller identity | No |
| Back ends to fleet interface | One registration per part from `init()`; a join by device name | No |

### Integration Points
- `internal/component/web/fleetui` - one slot per part; `ReadSnapshot` tolerates absent parts; the join.
- `cmd/ze/hub/register_fleet_ui_estate.go` - links the estate part on a real fleet build.

## Risks & Assumptions

| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 (was `fleet-1` A-5) | The web interface runs inside the hub daemon, so the process clock and host name are the hub's | `fleetui` routes are mounted by the daemon's web server through `web.RegisterWebRoute` | `Now` or `Estate` would answer another host's values | Read on 2026-12-26: `startWebServer` (`cmd/ze/hub/service_web.go`) mounts the registered routes in the daemon; proven by `TestEstatePartAnswersHubClock` | validated by reading |
| A-2 (was `fleet-1` A-8) | The browser test runner can start a hub daemon with a serving block and a real managed client beside it once it gains a server kind for it | `internal/test/cli/cmd_web.go` already starts a second process for a server kind (`zeTestStartLGServer` starts `le test peer` beside the daemon); kinds are declared in `internal/component/web/testing/parser.go` (`WBServerLG`, `WBServerDaemon`); `option=needs-build-tag` accepts `state=absent` (`internal/test/runner/build_tags.go`) | The harness shape changes; the test stays a deliverable either way (AC-11) | Writing the `fleet-hub` kind and `test/web/fleet-estate-live.wb` | unvalidated |
| A-3 | The `insecure` account of `./zem` may read the fleet commands | `liveAAABundleAuthorizer.AuthorizeLocalScope` and `liveLocalAuthorizer.AuthorizeLocalScope` (`cmd/ze/hub/aaa_lifecycle.go`) allow a human account when the hub has no authorization policy, and deny it when it has one | Every fleet page of `./zem` shows a refusal | Read on 2026-12-26; proven by `fleet-estate-live.wb`, which runs with that account | validated by reading |
| A-4 | A YANG module of a package outside `feature-gates.txt` joins the schema of the builds that link it, and only those | False today: `discoverSchemas` links every daemon schema package into the always-on `all.go`. True once work package 5c lands. Generated glue then registers beside its module, and an `augment` lives in the module that writes it (`model.Module.Grafts`) | The tree views need another home, and the design comes back for judgment | The generator rule by `TestOptInSchemaLeftToItsTaggedImport` (5c). The real module by `TestShippedZeLinksNoFleetSample`, which proves the absence in every shipped flavor, and `TestTreeViewSchemaOnlyInFleetBuild`, which proves the presence, both in 6a | unvalidated |
| A-5 | A commit that changes only `bus hub tree-view` or a client label is accepted and reaches the accepted tree with no new apply handler | `storeAcceptedConfigTree` is called at start (`cmd/ze/hub/main.go`) and on reload (`main_reload.go`) | The commit is refused or the page shows the old views | `TestTreeViewCommitReachesNextPage`; `fleet-labels-commit.wb` | unvalidated |
| A-6 | htmx draws an out-of-band toast from a 404 answer as it does from a 200 one, also when the form has `hx-swap="none"` | `docs/architecture/web-interface.md`, "Facts": htmx 4.0.0 cancels a swap for the statuses 204 and 304 only. The refused actions of today use the same form and the same toast with status 200. `errorfragment.Middleware` changes a plain text body only | The operator sees nothing after the click | Read on 2026-12-27 in the page and the handlers, not seen in a browser. The agent of 3b looks at it in one, and if no toast appears it reports that before it changes the status AC-20 asks for | unvalidated |

| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-3 | A device is removed from the configuration after its label edit was staged, and the commit then conflicts. A commit through the API (REST, gRPC, gNMI) or an uploaded configuration removes it so, because neither asks about the pending edits of others. The commit of a colleague in an editor asks first, and forced it takes the label edit away | The commit page names a conflict on a client entry, or refuses a client without a secret | "Review and commit" drops the staged edits of undeclared devices first and reports them. On `/config/commit` opened directly the commit is refused whole ("Label edits") |
| R-4 | The unnarrowed inventory of 2,000 devices is too large or too slow for AC-6 | `TestFleetDeviceReportsUnnarrowed` logs the bytes and the time of each answer over 2,000 devices, and `fleet_ui_perf_test.go` repeats it through the dispatcher | Measure in work packages 5a and 5d, before the pages depend on it. A miss is reported with its numbers; AC-6 is not lowered |
| R-5 | An existing sample `.wb` asserts the unfiltered table after a bad filter, which AC-4 forbids and AC-15 keeps unchanged | That case turns red in work package 7a | None does by the search of 2026-12-26; a hit is reported, never edited around |
| R-1 (was `fleet-1` R-11) | The sample build and the real estate part both register the estate part | Panic at start | The real part's hub file is constrained `!ze_fleet_ui_sample`; the second registration of a part panics as a composition defect, as today |
| R-2 (was `fleet-1` R-14) | The estate part dispatches as an identity that may not read `show fleet devices` | 403 on the page | It dispatches as the request's account; a refusal is an operator error the page shows (`FailureUnauthorized`) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A fleet page on a real `ze_fleet_ui` build (no `ze_fleet_ui_sample`) with one real managed client | → | the estate part over the dispatcher, the join, the not-available component; from work package 5b, the inventory-health part, which gives the state cell | `test/web/fleet-estate-live.wb` |
| Every registered page, tab, card, side panel and fragment, over a set that lacks one part | → | the join, `Fact`, `Shown`, the not-available component | `TestEveryAbsentPartRendersNotAvailable` |
| The audit log export and the console, over a set that lacks their part | → | `auditExport`, `consoleEntry` | `TestAbsentPartOffThePages` |
| `./le plugin imports update` over a tree where an opt-in hub file links a schema package | → | `discoverSchemas` | `TestOptInSchemaLeftToItsTaggedImport`; on the real tree, `TestShippedZeLinksNoFleetSample` |
| The tree, the devices table, the side panel | → | `handler_devices.go`, tree and filtered page handlers | `test/web/fleet-estate-live.wb` |
| A bulk label edit, its review and its commit | → | `estate/labels.go`, `EditorManager`, `/config/commit` | `test/web/fleet-labels-commit.wb` |
| A saved filter and a refused filter | → | `estate/views.go`, the store, `handler_devices.go` | `test/web/fleet-saved-filter.wb` |
| The column menu of the devices table | → | `handler_devices.go` draws the menu and every column; `fleet.js` keeps the choice in a browser setting and applies it to each table the server sends | `test/web/fleet-device-columns.wb` |
| The mode switch and sign-out | → | `handler_portal.go`, the sign-out route | `test/web/fleet-sign-out.wb` |
| `show fleet device inventory` with no name | → | `cmd_reports.go` | `test/managed/fleet-device-reports-all.ci` |
| `/fleet/` and the mode switch on a real build whose hub declares no client | → | the question registered by `register_fleet_ui_declared.go`, the route wrapper, `PortalServices` | `test/web/fleet-absent-on-device.wb`; with `--web-only`, `test/web/fleet-absent-web-only.wb`; the reloads by `TestFleetServedOnlyWithDeclaredDevices` |
| Push config on a selection, posted to `POST /fleet/action/` | → | `handler_devices_action.go`, `StagedGroups`, the rollout form | `TestPushConfigTargetsOneStagedGroup` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestEstatePartRequiredToMount` | `internal/component/web/fleetui/source_parts_test.go` | Routes mount only with the estate part | |
| `TestSecondPartRegistrationPanics` | same | AC-14, R-1 | |
| `TestReadSnapshotMarksAbsentActivity` | same | AC-8 alarms and tasks not available | |
| `TestReadSnapshotBuiltinViewsWithoutViewsPart` | same | AC-8 tree views | |
| `TestAbsentHealthPartLeavesUnknown` | same | AC-9 | |
| `TestJoinFillsDeviceFactsByName` | same | AC-13: a registered device-fact part fills only its fields | |
| `TestJoinIgnoresNameOutsideEstate` | same | AC-13: a name the estate does not hold appears nowhere | |
| `TestDeviceFactPartErrorGivesNoFact` | same | A part answering an error gives none of its facts, its `Reported` flags stay false, and the page renders | |
| `TestEveryAbsentPartRendersNotAvailable` | `internal/component/web/fleetui/absent_walk_test.go` | AC-12, by "The registry walk" and "Additions to the registry walk": per part, one subtest with it left out and one with it failing, each judged against both whole runs. Every place that came from the part holds its state or its error, and every answer has status 200. The activity subtest also asserts a tree and an object header with no badge and no spinner. Each place the not-available table names is among those the walk judged | |
| `TestAbsentPartWalkFindsAPlainValue` | same | The walk refuses a plain dash, a 0, "(none)", a place that vanished and a registry entry no request reached. It also refuses a good-news text that is the same in the first whole run and with the part absent, which only the second whole run shows, and a second whole run that leaves a value of the part unchanged | |
| `TestFactStates`, `TestShownDrawsEachState` | `internal/component/web/fleetui/fact_test.go` | None, not reported, not available and failed are four different answers, and each is drawn as the table of "One value that knows its origin" says | |
| `TestAbsentLevelTitleCrumbAndCard` | `internal/component/web/fleetui/unavailable_tree_test.go` | "A node of an absent tree level": the tree, the header, the tab title, both breadcrumbs, the Group card, the address of the node and the address of a value | |
| `TestAbsentLevelEveryMatchAsDrawn`, `TestTwoAbsentLevelsEveryMatchAsDrawn` | same | "Every match" over the node of an absent level goes ahead only when the hub can tell the level as it could when the table was drawn. It is refused in both directions, with the reason and a fix, and ticked rows are acted on in every case | |
| `TestAbsentLevelEventScopeAfterAMember` | same | The first event after the part stops tells the page so, also when it is the change of a member. The page fetches its content again when the part answers | |
| `TestNamedMissingWords` | `internal/component/web/fleetui/fact_test.go` | A place of text alone, such as the tab title or the name of a menu, says the name and the state of a missing value | |
| `TestAbsentPartOffThePages` | `internal/component/web/fleetui/unavailable_test.go` | "An answer that is no page": the export is refused and is never an empty file; a console command answers an entry with the sentence and reaches no device | |
| `TestRolloutFormWithoutViews` | `internal/component/web/fleetui/rollout_form_test.go` | The form keeps "Every device" and the groups, and shows the state for the saved filters | |
| `TestSavedFiltersBeforeStoreNotAvailable` | `internal/component/web/fleetui/estate/estate_test.go` | From 6a until 7b the saved filters are not available, never an empty list. 7b replaces it by the tests of `views_test.go`, with a `ze-test-judge` verdict | |
| `TestAbsentPartFilterAndSortRefused` | `internal/component/web/fleetui/unavailable_test.go` | AC-12: one case per filter field, flag and sort column that needs a part; the message names the term and the part. The cases are read from the registrations, so a field added later joins | |
| `TestBulkActionOnAbsentPartFilterRefused` | same | A bulk action whose filter needs an absent part is refused whole and stages nothing (2e) | |
| `TestFieldWithoutPartPanics` | same | A field, flag, column or level registered without its part panics | |
| `TestAttentionCardNamesPartsNotAsked` | `internal/component/web/fleetui/summary_test.go` | The card counts the lines it can, names the parts it could not ask, and claims nothing | |
| `TestRelayGrantNotReported` | `internal/component/web/fleetui/unavailable_test.go` | A grant nobody reported is not a refusal | |
| `TestFactZeroValueIsNotReported` | `internal/component/web/fleetui/sampled_test.go` | AC-19: the zero value is a gap; a measured 0 is carried | |
| `TestFirstTickSampleNotReported` | same | AC-19: a sample with no CPU and no traffic. The CPU cell, the Now section, both directions of a `cpu` filter, the CPU sort, and the rankings by CPU and by traffic. The figures the sample carries are shown, and the memory total without its used figure | |
| `TestNoBGPSampleNotReported` | same | AC-19: a sample with no peer figure. The Peers card and the ranking by peers; "Peers up" over a mixed scope leaves the device out and names the devices covered, and over a scope with no peer figure reads "Not reported". Beside it, a device with a measured 0 peers shows 0 and is covered | |
| `TestAdminDownNotReported` | same | AC-19: the missing row has no count, no link and no part in the chart; "Peers up" says that these peers are not reported apart | |
| `TestResourcesNotReported` | same | AC-19: the Resources section of the System tab, with no CPU figure | |
| `TestRankRefusalStillNamesEveryMetric` | `internal/component/web/fleetui/summary_test.go` | A metric no sample holds is refused with the full list, while a metric that no device carries is an empty ranking | |
| `TestOptInSchemaLeftToItsTaggedImport` | `internal/le/plugin/imports/optin_schema_test.go` | A schema package linked by an opt-in file is in no generated file. The same package linked under a shipped tag, under an operating system tag, by a test file, or by nothing stays in. One more case is an ordinary schema package, which shipped builds link through the composition root alone, that a later file under a non-shipped tag also imports. The rule then leaves it out, and every shipped build would lose it. So the test also reads the real tree and compares the packages the rule leaves out with the ones expected: none in 5c, `fleetui/yang` alone from 6a. Any other package fails, and so does the same check over a fixture tree that holds such a file. The failure names the package, the importing file and the fix: remove that import, because the composition root links the package already | |
| `TestOptInSchemaReadFailureStops` | same | An unreadable tagged file or flavor list stops the run | |
| `TestShippedZeLinksNoFleetSample`, `TestFleetUITagLinksFleetUIWithoutSample`, `TestFleetSampleTagLinksTheSample` | `cmd/ze/fleet_sample_absent_test.go` (extended) | A-4: `fleetui/yang` is linked in no shipped flavor and in both fleet builds | |
| `TestZemLinksOnlyItsOwnGates`, `TestZemDemoLinksOnlyItsOwnGates` | `cmd/ze/zem_test.go` (extended) | `zem` and `zem-demo` link `fleetui/yang` | |
| `TestDeviceSystemJoinsHardwareFromInventoryPart` | `internal/component/web/fleetui/source_parts_test.go` | `DeviceSystem.Hardware` from `InventoryHealthPart`, resources from `DeviceViewPart` | |
| `TestSamplePartsAnswerDeviceFacts` | `internal/component/web/fleetui/sample/estate_test.go` | Each device-fact part of the sample answers, for every sample device, the facts the split table gives that part, in its batch method and in its one-device method alike | |
| `TestSampleRegistersEveryPart` | `internal/component/web/fleetui/sample/register/register_test.go` | AC-15: every slot holds the sample | |
| `TestEstatePartMapsRowsToDevices` | `internal/component/web/fleetui/estate/estate_test.go` | Row to `fleetui.Device` mapping | |
| `TestEstatePartDispatchErrorIsOperatorError` | same | A refused dispatch is an operator error, never empty | |
| `TestEstatePartAnswersHubClock` | same | A-1 | |
| `TestFleetDevicesMaxAgreesWithManagedClientsMax` | `cmd/ze/hub/fleet_ui_bounds_test.go` (`ze_web ze_fleet_ui`) | AC-10 | |
| `TestInventoryHealthPartMapsReports` | `internal/component/web/fleetui/estate/estate_test.go` | AC-16, AC-17. A disconnected device keeps the health it last reported | |
| `TestLatestSamplePartMapsSamples` | `internal/component/web/fleetui/estate/estate_test.go` | AC-17, AC-19: a full row, a first-tick row, a row of a device with no BGP, a row with a measured 0, and a device with no report. In each, the part answers exactly the figures the row holds and names every other as not reported. `At` is the row's `received-at`, also when its `device-time` differs | |
| `TestPartialSampleShownOnPages` | same | AC-19 over the registered part: the dispatcher answers a first-tick row and a row with no BGP, and the devices table, the device dashboard and the Estate card read "Not reported" for what is missing | |
| `TestPartWithoutViewerRefuses`, `TestOnePartServesTwoAccounts` | `internal/component/web/fleetui/viewer_test.go` | No answer under an empty identity; two concurrent accounts each see their own devices | |
| `TestEstatePartDropsRemovedDevices` | `internal/component/web/fleetui/estate/estate_test.go` | A device only remembered is not listed | |
| `TestFleetRoutesMountOnRealBuild` | `cmd/ze/hub/build_tag_fleet_ui_dormant_test.go`, replacing `TestBuildTag_FleetUI_DormantWithoutSource` | `zem` serves `/fleet/`; the two stepped routes stay off | |
| `TestFleetDeviceReportsUnnarrowed` | `internal/component/managed/cmd_reports_test.go` | Both commands answer every allowed device in the order of `show fleet devices`, mark a removed one and omit a hidden one. With `limit name` they answer the row the bare list holds for that device, and refuse an unknown one as today | |
| `TestTreeGroupsByLevels`, `TestTreeCountsAndMissingLabel` | `internal/component/web/fleetui/tree_test.go` | AC-1 | |
| `TestTreeViewChangeKeepsSelection` | `internal/component/web/fleetui/handler_tree_test.go` | AC-2 | |
| `TestTreeViewSchemaOnlyInFleetBuild` | `cmd/ze/hub/fleet_ui_bounds_test.go` | A-4 | |
| `TestTreeViewCommitReachesNextPage` | `cmd/ze/hub/fleet_ui_views_test.go` | A-5, on a build without the sample, which answers its own views | |
| `TestDeclaredViewReplacesBuiltin` | `internal/component/web/fleetui/tree_test.go` | A declared view wins over the built-in one of its name | |
| `TestFilterAnswersExactlyMatchingRows` | `internal/component/web/fleetui/handler_devices_test.go` | AC-3: rows, count, URL, cleared selection | |
| `TestRefusedFilterKeepsLastValidRows`, `TestRefusedFilterOnFreshURL` | same | AC-4: the rows stay, the message names the term and the fields | |
| `TestAbsentPartFilterKeepsLastValidRows`, `TestRefusedSortKeepsLastValidSort` | same | A filter or a sort that needs an absent part keeps the last valid rows and order | |
| `TestSavedFiltersPerAccount`, `TestSavedFilterStoreFailureShown` | `internal/component/web/fleetui/estate/views_test.go` | One account never reads another's; a failed write is an error | |
| `TestLabelEditStagesEveryBlock`, `TestLabelEditSkipsRemovedDevice`, `TestLabelEditRefusedForReadOnly`, `TestReviewDropsEditsOfRemovedDevices` | `internal/component/web/fleetui/estate/labels_test.go` | AC-5, R-3 | |
| `TestReviewKeepsEditsOfDeviceAddedInSameCandidate` | same | The labels of a device the caller is adding stay | |
| `TestDirectCommitOfRemovedDeviceLabelRefused` | same | Without the drop, a changed and a new label each conflict, and each is refused for the missing secret when forced; the accepted configuration is unchanged | |
| `TestPendingCountOpensEditorFirst`, `TestPendingBarShowsEditorError` | same | Stored changes are counted with no editor open; an editor that cannot open is an error, not 0; a caller who may not edit opens none | |
| `TestFleetPagesP95At2000Devices` | `cmd/ze/hub/fleet_ui_perf_test.go` (`fleetperf` tag) | AC-6: tree, table, filtered table, with bytes, page size, slowest request and host | |
| `TestSidePanelSectionsAndReload` | `internal/component/web/fleetui/handler_devices_test.go` | AC-7 | |
| `TestSignOutEndsSession`, `TestSignOutHiddenWhenInsecure` | `internal/component/web/auth_test.go` | The old cookie no longer opens a page | |
| `TestModeSwitchListsRegisteredMode` | `internal/component/web/handler_portal_test.go` | Fleet appears in the switch only when registered | |
| `TestLabelActionWithoutKeyRefused` | `internal/component/web/fleetui/unavailable_test.go` | A posted label action that carries no label key is refused with a message, and stages nothing (8a) | |
| `TestUnavailablePortalServiceNotOpened` | `internal/component/web/handler_portal_test.go` | AC-20: `/portal/<key>` of a service that answers no is a 404 that says how to go on, for a service in the frame and for a direct one. The address works again when the service answers yes | |
| `TestFleetServedOnlyWithDeclaredDevices` | `cmd/ze/hub/fleet_ui_declared_test.go` | AC-20 over accepted configurations: none yet, no client, the first client, the last one removed. In each, a page, a fragment, an asset, an action, the audit export and the event stream answer or are refused with 404 and the message, and the portal services hold Fleet or do not. The same request handler serves all four, so nothing was mounted again. "None yet" is the case of `--web-only`: the store holds a configuration that declares a client, no tree is accepted, and the message names the missing daemon and never says that no device is declared. The 404 to an action holds the message as a toast swapped out of band, and does not carry the header that unticks the rows. Over many requests the configuration is judged once, and once more after each reload | |
| `TestUnavailablePortalServiceLeftOut` | `internal/component/web/handler_portal_test.go` | A service that answers no is in no menu and no mode switch, and `/portal/<key>` answers 404; it comes back when it answers yes. A service without the question is always listed | |
| `TestPushConfigTargetsOneStagedGroup` | `internal/component/web/fleetui/handler_devices_test.go` | AC-21, one case per row of "Push config targets one group", with ticked rows and with every match. The form that opens names the group, its count and the count selected. Each refusal names its reason and what to do, and leaves the rows ticked. A `selected` of 0, above `DevicesMax` or not a number is left out. With two groups `Edge` and `edge`, both staged: devices of both are refused as two groups, and devices of `edge` alone open a form whose count, preview, batches and Start hold the devices of `edge` only. With a device of the group that the operator may not read, the form says that the group holds devices he may not see, with no number and no name; without one it does not say it. On a build with no `rollout` block, the refusal says that staged rollouts are not in this build and names no block; with the block, the fix gives the full path | |
| `TestEstatePartAnswersStagedGroups` | `internal/component/web/fleetui/estate/estate_test.go` | A group with an empty `rollout` block is staged, a group without one is not. With a schema that has no such block, the part answers an error, never an empty list. The question about hidden devices answers yes for a group with a device the viewer may not read, and no for a group he reads whole and for one of which he reads no device | |
| `TestDevicesTableHasNoRemoveAction` | `internal/component/web/fleetui/handler_devices_test.go` | No Devices tab and no side panel draws "Remove from the estate", and a post of `estate-remove` is refused as an unknown action | |
| `TestBulkActionsHiddenWithoutRight` | `internal/component/web/fleetui/handler_devices_test.go` | AC-9 of the umbrella: Add label, Remove label and Push config are drawn for an account that holds the right and left out for one that does not, whose post is refused all the same | |
| `TestAddDeviceHiddenWithoutRight` | `internal/component/web/fleetui/presentation_test.go` | AC-9 of the umbrella. Walks the page registry and asks for every estate page that has a primary action, as an account with the right and as one without. The Add device link is there for the first and absent for the second. A page registered later joins without a list. `TestEstatePagesShowAddDevice` stays, for an account with the right | |

### Additions to the registry walk

The fourth judge approved the walk and found two gaps in it. These points add to
"The registry walk" and take nothing from it. Work package 2j builds them, and
the open list holds for them as for the rest.

| Point | Rule |
|-------|------|
| The gap | The walk judges a place whose content differs from the whole run. A device with no open alarm reads "No alarm open" (`devicesAlarmRows`) when the activity part answers an empty list, and reads the same when the part is absent. So the walk sees no difference, and good news from an absent part passes |
| The second whole run | Once per part, the estate part excepted, the walk serves the whole set again with that one part answering other values. It asks for the same addresses |
| What the second run changes | Every value of the part, for the objects the walk asks for: an empty list gets an item, a list with items becomes empty, a number and a text change. It keeps the values that decide which rows, nodes and addresses exist: the names an address holds, the levels of a tree view, the default mark of a saved filter. The test compares the two answers of each method and fails on any other field that is the same in both |
| The judgment | A place whose content differs between the two whole runs came from that part. With the part left out it must hold the part's state, and with the part failing it must hold the error text. A place that only one of the two whole runs has is judged by the smallest place around it that both have, such as the body of its card |
| One more exemption | The pending change bar, which is not drawn without the label-edit part |
| A diverged device | Beside a connected and an offline device, the walk asks for a diverged one: its Dashboard and Config tabs, and the Config tab with the difference opened. The divergence banner and diff are on no other page, so without that device the divergence part has no place to judge. The sample has one. It stays diverged in the second whole run, because the estate part says so |
| What the walk then proves | It finds a place that no list names when the place is on an address the walk asks for, and its content changes when the part is absent, fails or answers the other values. A place on an address it does not reach, or one that changes for a third set of values only, is not found. Read "The registry walk finds a place no list names" in "Alternatives set aside" with this limit |

### Additions to the device question and to Push config

The fifth judge approved the design with eight remarks. Two are about the pages
to correct and the work packages, and stand there. These points answer the
others. Each names the sentence it completes, and the packages named build it.

| Point | Completes | Rule | In |
|-------|-----------|------|----|
| When the question is worked out | "A hub that declares no device": "So the question is asked at each request" | Each request asks, and the answer is worked out once per accepted configuration. The hub file keeps the last accepted tree it judged together with the answer for it, as one value. A request that finds the same tree reads the kept answer. A new accepted tree is judged once. No request runs `ExtractHubConfig` over a tree already judged | 3b |
| A Ze with no accepted configuration | The same section: "The operator error says that this hub declares no managed device" | `ze start --web-only` runs no daemon and never accepts a configuration, so `liveAcceptedConfigTree` answers nil, also when the stored configuration declares a client. A daemon that is still starting answers nil too. The answer stays no and the status 404, but the message is another one. Problem: this Ze runs no configuration, so it serves no fleet page. Why: the web interface was started with `--web-only`, which starts no daemon, or the daemon is still starting. Fix: `ze start --web 3443`, or reload the page when the daemon has started. It never says that no device is declared | 3b |
| The 404 to an action | The same section: "the refusal is shown where the answer goes" | An action form has `hx-swap="none"`, so a plain 404 shows nothing. For `POST /fleet/action/` the route wrapper answers 404 with the toast of any refused action (`refusalToast`, `ToastOOB`), swapped out of band into the toast area. It holds the message of the 404, and the ticked rows stay ticked. Assumption A-6 | 3b |
| A page left open | The same section and AC-20: "nothing is pushed to it" | This holds until `fleet-ui-9` publishes events. From then on, the reload that removes the last device can send an event to the open page. The page then fetches its regions again and shows the 404 without a click. Both are correct: the rule is that no request after the reload is served | `fleet-ui-9` |
| Groups that differ in case only | "Push config targets one group", and the row "Bulk action over a selection" of "Existing Mechanisms" | The filter grammar compares without case, and a hub can declare both `Edge` and `edge`. So the selection is judged by the exact name: devices of `Edge` and of `edge` are in two groups. The form keeps its address. When its filter is one `group` term with one value, the form takes the value as the name of a group and finds the devices by the exact name, for the count, the preview, the batches and Start alike. The grammar of the tables does not change | 8c |
| Devices the operator may not read | "Push config targets one group": "The count of the group is the count of its devices that the operator may read" | When the group holds a declared device that the operator may not read, the form adds to its sentence that the group also holds devices the operator may not see, and that the rollout reaches them too. It gives no number and no name. The preview counts the same devices as the sentence, so the note stands before both | 8c |
| Who answers that | The `EstatePart` row of the split table, which lists `StagedGroups` | The estate part answers one more question: does this group hold a declared device that the viewer may not read? It compares the `group` of each client entry in the accepted configuration with the viewer's rows of `show fleet devices`. It answers yes or no only. For a group of which the viewer reads no device it answers no, so an address typed by hand does not reveal a group. The sample answers no | 8c |
| A build without staged rollouts | "Push config targets one group", the row "The group is not staged": "The fix is to add a `rollout` block to it" | The full path is `bus hub group <name> rollout`, and the message gives it. The block comes with package 1 of `fleet-5`. While the configuration schema of the build has no such block, `StagedGroups` answers an error, and the action is refused with another message: staged rollouts are not in this build, and a commit of the group's configuration already sends it to every device of the group. It names no block to add. The estate part asks the schema, so the message changes by itself when the block arrives | 8c |

**Why 8c does not wait for `fleet-5`.** The umbrella runs phase 2, which is this
spec, first, and does not list `fleet-5` among its dependencies
(`spec-fleet-ui-0-umbrella.md`, "Child specs"). Phase 6 is the one that waits for
`fleet-5`. A wait here would keep this spec open and hold phases 9, 3 and 4
behind it.

### Additions for the actions of the devices table and for every page

The umbrella gives these duties to this spec ("Owner of each criterion" in
`spec-fleet-ui-0-umbrella.md`).

| Point | Rule | In |
|-------|------|----|
| Run diagnostic | `fleet-ui-9` owns it: package 15a builds the command `request fleet tool id <tool> run <device> [<device> ...]`, and package 15b the pages. One start takes 1 to 200 devices, ticked or by "every match", and a larger selection is refused with its number. Two places of "Task" draw it elsewhere: the picture of "The devices table" has "[Run diagnostic v]" as a button of the bulk bar, and the side panel's "Actions" row lists it beside the Actions menu. Neither is built so. It is one entry of the bulk bar's More menu, where its three sample entries are today, and one entry inside the Actions menu that a row and the side panel share (`devicesMenu`). Until 15b lands, both do what they do today, as "Implementation Steps" lists | `fleet-ui-9` |
| Remove from the estate | The entry `estate-remove` of `devicesActions` goes, with its confirm dialog. No page and no decision asks for it. A device leaves the estate when its entry leaves the hub's configuration. A post that names the old key is refused as any unknown action. The confirm dialog that asks for a typed count stays a component, proven in the gallery | 8c |
| A control the account may not use | It is not drawn, and the server still refuses its post. Add label and Remove label are drawn for an account that may edit the label of at least one device of the table. Push config is drawn for an account that may run `request fleet rollout prepare`; in a build without that command it is drawn, so that its refusal can say why | 8b for the labels, 8c for Push config |
| Add device in the header of the estate pages | `estatePrimary` draws it on every estate page with no check today. It is drawn only for an account that may add a client to the hub's configuration: the question the label edits ask, and the one the web editor asks for the same change. The link changes nothing by itself. The server refuses the change when it is posted (`fleet-ui-6` package 6a) | 8b |
| Narrow windows and the keyboard | One browser check for the fleet pages of every child, `TestFleetPagesNarrowAndKeyboard`. It serves the pages over the sample in process and opens each address of one list twice in a real browser. At 900 px wide the page does not scroll sideways, the sidebar opens over the page, the cards stand in one column, an open side panel is as wide as the window, and each control can be brought into the window. At 1,280 px each control takes the focus by Tab, or by the arrow keys inside a tree or a menu, and shows an outline. The control that an entry names is used by keyboard, and its effect is seen | 10a |
| The list of that check | It is compared with the page registry. A registered page that is missing from it fails the test, unless it stands on an open list that names the child that owes it. This spec adds the Devices tabs of the estate and of a group, with the side panel, the tree and the column menu. `fleet-ui-9`, `fleet-ui-3`, `fleet-ui-4` and `fleet-ui-6` each add their pages, and the last package of `fleet-ui-6` deletes the open list | 10a |

### Boundary Tests

| Input | Accepted | Refused |
|-------|----------|---------|
| Tree views of a hub | 32 | 33, at commit |
| Levels of a tree view | 1 and 8 | 0 and 9, at commit |
| Saved filters of an account | 64 | 65, with an operator error |
| `selected` in the address of the rollout form | 1 and 4,096 | 0 and 4,097, left out of the sentence |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fleet-labels-commit` | `test/web/fleet-labels-commit.wb` (`fleet-hub`, real build) | AC-1, AC-2, AC-5: add a label to `edge-01`, see it pending, commit, see the tree regroup | |
| `fleet-saved-filter` | `test/web/fleet-saved-filter.wb` (`fleet-hub`, real build) | AC-3, AC-4: save a filter, mark it default, reload, then type a bad term and keep the rows | |
| `fleet-sign-out` | `test/web/fleet-sign-out.wb` (`fleet-hub` with `option=auth`, real build) | Open Fleet from the mode switch, sign out, and land on the login page | |
| `fleet-device-reports-all` | `test/managed/fleet-device-reports-all.ci` | An operator lists the inventory and health of every device | |
| `fleet-device-columns` | `test/web/fleet-device-columns.wb` (sample build) | AC-18: see the default columns, hide Version and move Config before Labels from the menu, then sort, filter and reload, and read the headers after each step. The menu moves a column with a control, because the `.wb` format has no drag | |
| `fleet-absent-on-device` | `test/web/fleet-absent-on-device.wb` (`option=server:kind=daemon`, `ze_fleet_ui` present, `ze_fleet_ui_sample` absent, a configuration with no client) | AC-20: an operator of a device that is no hub sees no Fleet in the mode switch, and `/fleet/` says why it is not served | |
| `fleet-absent-web-only` | `test/web/fleet-absent-web-only.wb` (`option=server:kind=web`, which starts `--web-only`; `ze_fleet_ui` present, `ze_fleet_ui_sample` absent) | `/fleet/` says that this Ze runs no configuration and how to start the daemon | |
| Existing sample suite | The thirteen `test/web/fleet-*.wb` from before this spec, sample build | AC-2, AC-3, AC-7 on 44 devices; AC-15 | |
| `fleet-estate-live` | `test/web/fleet-estate-live.wb` (`option=server:kind=fleet-hub`, `ze_fleet_ui` present, `ze_fleet_ui_sample` absent) | AC-11: a real managed client listed online with its config version, in the state its own health report gives ("Unknown" until work package 5b); the Alarms card not available | |
| `TestFleetPagesNarrowAndKeyboard` | `internal/component/web/testing/fleet_pages_integration_test.go`, run by the sample build of the `fleet-web` action | AC-7 and AC-8 of the umbrella on the pages of this spec. Red when a page has no entry and stands on no open list, and red on a fixture page that scrolls sideways or holds a control without focus | |

## Files to Modify
- `internal/component/web/fleetui/register.go`, `source.go`, `source_devices.go`, `source_activity.go`, `source_config.go`, `source_history.go`, `source_views.go`, `source_events.go` - interfaces regrouped per part, `MustRegisterSource` deleted, the viewer put into each request's context
- `internal/component/web/fleetui/pages.go`, `derive.go`, `tree.go`, `register_devices.go` - the parts a request reads, the join, the figures a sample holds, a declared view that replaces the built-in view of its name
- `internal/component/web/fleetui/handler_shell.go`, `handler_events.go`, `handler_action.go`, `handler_prototype.go`, `shell_view.go`, `shell.templ` - the event part, the stepper, the sample marker, the pending change bar, sign-out
- `internal/component/web/fleetui/handler_dashboard.go`, `handler_dashboard_cards.go`, `handler_dashboard_device.go`, `handler_chart.go`, `handler_alarms.go`, `handler_tasks.go`, `handler_rollouts.go`, `handler_audit.go`, `handler_admin.go`, `handler_config.go` - the not-available state of each section
- `internal/component/web/fleetui/handler_device_system.go`, `handler_device_interfaces.go`, `handler_device_routing.go`, `handler_device_logs.go`, `handler_device_console.go` - the not-available state of the device view part
- `internal/component/web/fleetui/handler_tree.go`, `handler_devices.go`, `handler_devices_action.go`, `table.go`, `url.go`, `page_devices.templ` - the last valid filter, the default saved filter, the label edits, the chosen columns
- `internal/component/web/fleetui/register.go`, `internal/component/web/handler_portal.go`, `internal/component/web/component_breadcrumb.templ` - also the question whether the hub declares a device, asked before every fleet route and at every drawing of the menus
- `internal/component/web/fleetui/handler_devices_action.go`, `handler_action.go`, `handler_rollouts.go`, `url.go`, `page_rollouts.templ`, `internal/component/web/fleetui/sample/estate.go` - also Push config for one staged group: the judgment, the answer that opens a page, the sentence of the form, and the staged group of the sample
- `internal/component/web/fleetui/devices_test.go`, `golden_shell_test.go` - the first pins the toast "Push config, 113 devices" and the second the button with its confirm dialog. Both expectations change with 8c, as do the golden files of the devices table, with a `ze-test-judge` verdict. The proof that an action over every match counts every device stays, on another action. The cases that post `estate-remove` move to another action too, under the same verdict, because 8c removes that entry
- `internal/component/web/fleetui/component_table.templ`, `component_table.go` - the key of each column on the devices table's header and cells, which the script reads. No cell names its column today
- `internal/component/web/fleetui/assets/fleet-components.js`, `fleet.js` - the label field of the confirm dialog in the first; the chosen columns in the second, which keeps the other browser settings
- `internal/component/web/fleetui/sample/source.go`, `internal/component/web/fleetui/sample/estate.go`, `internal/component/web/fleetui/sample/register/register.go`, `internal/component/web/fleetui/sample/register/register_test.go` - the sample answers and registers every part
- `internal/component/web/fleetui/register_device_pages.go`, `internal/component/web/fleetui/handler_fragment.go`, `internal/component/web/fleetui/sample/handler_test.go` - production and sample callers of the removed `Source` type, of `NewPageRequest` and of `NewRoutes`
- `internal/component/web/fleetui/visual_test.go`, `handler_shell_test.go`, `shell_states.go` - the first two build a source or a handler, and the third counts the tasks of the task panel's tabs (`taskPanelTab`)
- `internal/component/web/fleetui/rollout_form_test.go` - the rollout form without the views part
- `internal/component/web/fleetui/component_panel.templ`, `component_usage.templ`, `component_task.templ`, `component_action.templ`, `tree.templ`, `component_gallery.templ` - a `Shown` in place of a text. `component_action.templ` declares the tag. The pills of `component_task.templ` print the count of a tab, so with the activity part absent they draw the short form. The count in `tree.templ` is of connected devices, which the estate part answers, so its 0 is a real 0 and stays; only the title of a node takes a `Shown`
- `internal/component/web/fleetui/page_rollouts.templ`, `page_dashboard.templ` - the state in the target list of the rollout form, and the lines of the Needs attention card that name a part it could not ask
- `internal/component/web/fleetui/component_table_test.go`, `golden_components_test.go`, `golden_shell_test.go`, `component_donut_test.go`, `hostile_test.go`, `task_panel_preview_test.go`, `tree_test.go`, `url_test.go` - they build the view values whose fields become a `Shown`, or read a group level. Their golden files stay byte-identical in 2i
- `internal/component/web/fleetui/guard_test.go`, `component_gallery_test.go` - the first counts the shared components (`sharedComponentCount`), and the second names the root class of each (`galleryRootClasses`). The not-available component adds to both, and the golden files of the gallery gain it, with a `ze-test-judge` verdict
- `internal/component/web/fleetui/source_errors.go` - the error of a part that is not available on this hub, which the refused routes and the saved filters of 6a wrap
- `internal/component/web/fleetui/sample/config.go` - fills `Config.Template`
- `internal/component/web/fleetui/register_test.go`, `fixture_source_test.go`, `gallery_links_test.go`, `activity_test.go`, `dashboard_test.go`, `device_test.go`, `golden_activity_test.go`, `golden_device_test.go`, `manage_test.go`, `handler_events_test.go` - the in-package tests that build a source, a page request, a handler or routes. They take a set of parts
- `internal/component/web/fleetui/fixture_test.go`, `devices_test.go`, `summary_test.go`, `table_test.go`, `presentation_test.go`, `links_test.go`, `golden_dashboard_test.go`, `internal/component/web/fleetui/sample/estate_test.go` - the in-package tests that call `DeriveDevices`, `Figures`, `NeedsAttention` or `QueryDevices`, or fill a figure of a sample
- `internal/component/web/fleetui/golden_manage_test.go` - calls `rolloutPreview`, as `manage_test.go` and `rollout_form_test.go` do. In 2e that function takes the parts that gave no answer, so the three calls change and the golden files stay byte-identical
- `internal/component/web/fleetui/sample/console.go`, `internal/component/web/fleetui/sample/history.go`, `internal/component/web/fleetui/sample/views.go` - the first and the third read the figures of a sample, the second writes them
- `internal/component/web/fleetui/state_test.go`, `internal/component/web/fleetui/sample/source_test.go`, `internal/component/web/fleetui/sample/script_test.go` - they read the uptime and the figures of a sample. Their expectations stay
- `internal/component/web/fleetui/component_card.templ`, `internal/component/web/fleetui/component_donut.go`, `internal/component/web/fleetui/component_donut.templ`, `internal/component/web/fleetui/component_gallery.go` - a figure that says how many devices it covers, and a row of a donut card without a count. The golden files of the gallery gain the two states, and those of the estate and group dashboards gain the covered devices, because one device of the in-package fixture has no sample. Both need a `ze-test-judge` verdict
- `internal/component/web/fleetui/filter.go`, `summary.go` - the part each filter field reads; the dashboard figures that know when their part gave no answer
- `internal/le/site/browsertest/fleetdemo_test.go` - calls `fleetui.ReadSnapshot` with a sample source; it hands over the sample's parts
- `internal/le/plugin/imports/pluginimports.go` - `discoverSchemas` leaves an opt-in schema package out of the composition root
- `cmd/ze/fleet_sample_absent_test.go`, `cmd/ze/zem_test.go` - the fleet schema package is refused in every shipped flavor and required in `zem`, `zem-demo` and an opt-in `ze`
- `cmd/ze/hub/register_fleet_ui.go` - blank-imports the fleet schema package beside the fleet package, and its comment no longer says that no generator discovers the package
- `internal/test/fixture/misc_fixture_managed_fleet_reports.go`, `internal/component/managed/cmd_reports_test.go` - read the one-device inventory and health answers, whose shape changes. Their new expectations need a `ze-test-judge` verdict. `cmd_history_test.go` calls the same handlers for an unknown and a hidden device only, and those refusals stay, so it does not change
- `internal/component/command/registrywalk/census_kinds_test.go` - its rows for the two commands name `requireFleetDeviceLimit` as the place that reads `name`. They name the new reader; the kind of the key stays. The change needs a `ze-test-judge` verdict
- `internal/component/web/fleetui/filter_test.go` - pins the fields and flags of the device filters, and parses them
- `zem`, `zem-demo` - their comments, and the start message of `zem`, say the fleet pages wait for the hub's own data source
- `docs/architecture/plugin/feature-gates.md`, `docs/architecture/command-ownership.md`, `docs/guide/command-catalogue.md`, `docs/features/cli-commands.md` - see "Pages to correct"
- `internal/le/site/fleetdemo/render.go`, `internal/le/site/fleetdemo/tour.go`, `internal/le/site/fleetdemo/tour_test.go` - the recorded demonstration serves a set of parts in place of one source. It still hides the stepper and still says it shows sample data
- `internal/component/web/webroute.go`, `auth.go`, `editor.go`, `handler_portal.go` - the caller identity of a request, the accepted configuration tree in `RouteDeps`, sign-out, the pending paths of a candidate, the mode entry of a portal service
- `internal/component/web/auth_test.go`, `handler_portal_test.go` - the sign-out tests and the mode switch test
- `internal/component/web/component_breadcrumb.templ` - `topbarActions`, the one mode switch every shell draws, lists the registered mode entries; its fixtures follow
- `cmd/ze/hub/service_web.go` - mounts the sign-out route and fills the new `RouteDeps` field
- `cmd/ze/hub/build_tag_fleet_ui_dormant_test.go` - asserts today that no fleet route is enabled on the build that gains the estate part. Its new expectation (every route but the two stepped ones is enabled) needs a `ze-test-judge` verdict
- `internal/component/managed/cmd_reports.go`, `internal/component/managed/register.go`, `internal/component/managed/yang/ze-managed-cmd.yang` - `show fleet device inventory` and `show fleet device health` answer every device when no `| limit name` narrows them
- `pkg/zefs/keys.go` - the saved filter key
- `docs/guide/README.md`, `internal/le/site/docsmanifest.go` - the line of the new guide page
- `internal/component/web/testing/parser.go`, `internal/test/cli/cmd_web.go` - the `fleet-hub` server kind
- `internal/le/test/functional/actions.go`, `internal/le/verify/engine/stages.go` - the `fleet-web` functional action and its CI stage
- `docs/architecture/fleet-interface.md`, `docs/architecture/fleet-config.md`, `docs/architecture/web-interface.md`, `docs/architecture/zefs-format.md`, `docs/architecture/api/commands.md`, `docs/architecture/testing/ci-format.md`, `docs/architecture/testing/runner-architecture.md`, `docs/guide/web-interface.md`, `docs/guide/fleet-config.md`, `docs/guide/command-reference.md`, `docs/functional-tests.md`, `docs/contributing/gh-pages.md` ("Render the fleet demonstration", which names `fleetui.Source`), `features/fleet-management.md`, `features/web-interface.md` - the pages this work makes wrong, each in the work package that changes its subject

Callers of `Source`, `MustRegisterSource`, `NewPageRequest`, `ReadSnapshot`,
`NewRoutes`, `testSource`, `PageRequest.Source`, `Snapshot.Alarms`,
`Snapshot.Tasks`, `DeviceView.AlarmsOpen`, `DeviceView.TasksActive`,
`DeriveDevices` and `taskPanelTab` were read from `gopls references` on
2026-12-27, test files included. A text search adds the callers under
`internal/le/site`, whose build tag `gopls` did not load. The users of the
shared cell and card helpers, of `SavedFilters` and of `Console` come from a
text search. The agent of 1b, 2b and 2i takes the references again before it
edits, because other sessions change these files.

### Pages to correct

These pages say something this work makes false, or leave out what it adds. The
other pages above change with the subject of their work package.

| Page | What is wrong or missing | What the corrected text says | In |
|------|--------------------------|------------------------------|----|
| `docs/architecture/plugin/feature-gates.md`, "A dependent tag outside the manifest (`ze_fleet_ui`)" | "It registers web routes, not a plugin, a schema, an RPC or a command, so no generator discovers it", and that the hub file "holds the blank import only" | It registers web routes and one YANG module. The composition root generator finds the module and leaves it out of the generated files, because the hub's tagged file links it under a tag no shipped build sets. That file blank-imports both packages, and its build line is the one declaration. The page states the general rule and its failure direction | 5c the rule, 6a the module |
| The same paragraph, and the next one, "Other tags outside the manifest" | The hub links the interface from one file, and the dormant test holds for a build with `ze_fleet_ui` and no sample. `TestShippedZeLinksNoFleetSample` refuses the interface and the two sample packages | A second hub file, `register_fleet_ui_estate.go`, links the estate part under `!ze_fleet_ui_sample`, so that build serves the pages. The test also refuses `fleetui/yang` | 3 the estate file, 5c the test |
| `docs/architecture/fleet-interface.md`, "The data source seam" | "They ask a `Source`, and a build links exactly one", with the tables of `Source`, its six interfaces and `MustRegisterSource` | The pages ask a set of parts. Each back end registers its own part, one registration per part, and a build can link some of them only. A part nobody registered shows its not-available state, and the estate part is the one the routes need | 1a the interfaces, 1b the set, 1c the quoted sentence and the registration |
| `docs/architecture/fleet-interface.md`, "Components", the row "An unknown value is not zero" | "An absent text is a dash" | A dash stands for a value that is known to be none. A value nobody reported reads "Not reported", and one whose part is absent or failed shows the state of that part, each with a short form where room is short | 2i the rule, 2j the component |
| `docs/architecture/command-ownership.md`, "How Codegen Enables the Folder Test" | It says that every compiled schema package goes into `all.go` | Every one but an opt-in package, with the rule | 5c |
| `docs/architecture/fleet-interface.md`, "The two build tags", "Routes", "Building and starting the fleet manager" | `./zem` serves no `/fleet/` route until the hub's own source is built | `./zem` links the estate part and serves the pages, from 3b on while its hub declares a device. The comment of `zem-demo` no longer says that `zem` waits for a source. The comment and the start message of `zem` say both facts: it serves the pages, and only while its hub declares a device | 3 the page and `zem-demo`; 3b the condition on the page, and the comment and the start message of `zem` |
| `docs/guide/command-catalogue.md` | Generated. The help of the two commands says "one managed device", and their shape is `doc` | Generated again from the corrected help and shape | 5a for the inventory, 5d for the health |
| `docs/guide/command-reference.md`, `docs/guide/fleet-config.md`, `docs/architecture/fleet-config.md`, `docs/architecture/api/commands.md` | The two commands need a name and answer a document | A name is optional, and both forms answer the list of devices | 5a for the inventory, 5d for the health |
| `docs/features/cli-commands.md` | It gives only the form with a name | Without a name each command lists every device | 5a for the inventory, 5d for the health |
| `docs/architecture/fleet-interface.md`, "Routes"; `docs/architecture/web-interface.md`, on the portal entries | Neither says that a hub with no declared device serves no fleet page, nor that a portal service can be left out | The rules of "A hub that declares no device" | 3b |
| `docs/guide/README.md`, `internal/le/site/docsmanifest.go` | Neither lists the new guide page `docs/guide/fleet-interface.md`, so the index and the website would leave it out | One line for the page in each | 3b |

**The guide page of the fleet interface.** `docs/guide/fleet-interface.md` is
new, and this spec owns it: the file, its opening and the sections below. Each
later fleet page spec adds the section of its own pages. The umbrella
(`spec-fleet-ui-0-umbrella.md`, "Documentation Update Checklist") lists them.
The package that finishes a page writes its text, so the guide never describes a
page that is not there.

| Section | What it tells the operator | In |
|---------|----------------------------|----|
| Opening | What the pages are for, how to reach them, and when a hub serves them: at least one declared device, and a build with the `ze_fleet_ui` tag, which `zem` has and a default `ze` has not | 3b |
| Finding a device | The tree and its views; the filter, the sort, the side panel, saved filters and the chosen columns | 6b, then 7a, 7b and 7c |
| Acting on several devices | Label edits and their commit; what Push config does, and why it can be refused | 8b, 8c |
| Leaving | The mode switch and signing out | 9a, 9b |

`docs/guide/status.md` and `docs/features/fleet-management.md` name the two
commands with `| limit name <name>` and state no shape. Those lines still work
and stay true, so this work does not edit them.

## Files to Create
- `internal/le/plugin/imports/optin_schema_test.go` - the rule for an opt-in schema package, over fixture trees
- `internal/component/web/fleetui/source_parts.go`, `source_parts_test.go`, `viewer.go`, `viewer_test.go` - one slot per part, the join, and the viewer of a request
- `internal/component/web/fleetui/component_unavailable.templ`, `unavailable_test.go` - the not-available component
- `internal/component/web/fleetui/fact.go`, `fact_test.go` - `Fact` and `Shown`
- `internal/component/web/fleetui/absent_walk_test.go`, `export_test.go` - the registry walk in the external test package, because the sample imports `fleetui`. The second file shows it the registries, which are private, and builds routes over a page registry of the test
- `internal/component/web/fleetui/handler_devices_test.go`, `handler_tree_test.go` - the filter, the sort and the side panel of the devices table; the kept selection of the tree
- `internal/component/web/fleetui/sampled_test.go` - the pages over a sample that lacks figures
- `internal/component/web/fleetui/yang/ze-fleet-ui-conf.yang` - `bus hub tree-view`, with its generated glue
- `internal/component/web/fleetui/estate/estate.go`, `register.go`, `estate_test.go` - the estate part over the dispatcher
- `internal/component/web/fleetui/estate/inventory.go`, `samples.go`, `views.go`, `labels.go`, `views_test.go`, `labels_test.go` - the other parts this spec registers
- `cmd/ze/hub/register_fleet_ui_estate.go` - the blank import under `ze_web && ze_fleet_ui && !ze_fleet_ui_sample`
- `cmd/ze/hub/fleet_ui_bounds_test.go`, `fleet_ui_perf_test.go` - AC-10 and AC-6
- `internal/le/test/functional/fleetweb.go`, `fleetweb_test.go` - the two tagged builds and their runs
- `internal/component/web/testing/fleet_pages_integration_test.go` - the shared browser check of narrow windows and of the keyboard, with its list of pages
- `test/web/fleet-estate-live.wb`, `fleet-labels-commit.wb`, `fleet-saved-filter.wb`, `fleet-sign-out.wb` - the browser tests on a real build
- `test/web/fleet-device-columns.wb` - the chosen columns, on the sample build
- `test/web/fleet-absent-on-device.wb` - no fleet on a Ze that serves no managed client, on a real build
- `test/web/fleet-absent-web-only.wb` - the message of a real build started with `--web-only`
- `docs/guide/fleet-interface.md` - the operator's guide to the fleet pages: its opening, the estate pages and the build tag
- `test/managed/fleet-device-reports-all.ci` - the unnarrowed inventory and health commands

## Design presentation

### What changes

Use the registered estate source to populate the tree, devices table, filter results and detail panel from the authenticated hub. Optional report parts add their sections without enabling sample data on a real install.

| What an operator meets | Where |
|------------------------|-------|
| `./zem` serves `/fleet/` with the devices the hub declares | The browser |
| While the hub declares no device, no fleet page answers and no menu lists Fleet. A reload changes this without a restart | Every web shell |
| Push config opens the rollout form for the one staged group that holds every selected device, and says that the whole group is the target. Any other selection is refused with the reason | The devices table |
| Fleet is an entry of the mode switch, and the account menu signs out | Every web shell |
| `bus hub tree-view <name>` with a `title` and an ordered `level` list | The hub's configuration, on a build with the fleet interface |
| `show fleet device inventory` and `show fleet device health` answer every device when no name is given. With a name they answer the same list with one row, where they answered a bare document | Every command surface |
| A filter, a sort or a figure that needs a kind of data this hub does not have says so, in place of 0 or no rows | The fleet pages |
| A figure that one device's last sample lacks reads "Not reported", in place of 0. The device matches no number filter on it and is not ranked by it, and a total says how many devices it covers | The fleet pages |
| Label edits wait in the operator's own candidate until commit | The fleet pages and the editor alike |

A later back end adds one part from its own package, and no page changes. The
path is: browser, fleet route, viewer of the request, part, dispatcher, fleet
command, device registry.

### Before and after

A device labelled site=west appears under West and in the matching table on the same request. Editing a label stages a change; a successful commit and refresh move it to its new group. If health reporting is unavailable the table keeps the device and explains the missing health field.

### Alternatives set aside

A browser-owned copy of the whole estate would duplicate visibility and filtering rules. Making every source part mandatory would remove useful inventory views on installations lacking history.

| Alternative | Why not |
|-------------|---------|
| One command per device for inventory and health | A page over 2,000 devices would dispatch 4,000 commands |
| A new estate-wide report command | It would split inventory and health into a second subject for the web's sake |
| `tree-view` in the always-on hub schema | A setting of a feature must not exist in a build without it |
| A row for `ze_fleet_ui` in `feature-gates.txt` | Every shipped build would set the tag. The ruling of 2026-12-07 forbids it |
| The `codegen:skip` marker in the schema package | A second copy of what the tagged import already says. Remove the import and keep the marker, and no build has the module |
| A list of opt-in packages in the generator | The generator would name a feature, and each new one would need an edit there |
| One document for `limit name`, a list without it | `limit` narrows the list the bare command answers (rulings of 2026-11-30 and 2026-12-12), and a list narrowed to one device is a list. The command would also break the one shape it declares |
| A hand-written list of the places that show an absent part, as the proof | Two judges found places it missed. The registry walk finds a place no list names |
| Matching no row for a filter that needs an absent part | The operator would read "no device has an alarm" from a hub that does not know |
| Parts built once over the dispatcher | A part would hold one account, or need the account added to every method |
| A commit control inside the fleet pages | A second commit path beside `/config/commit`, with its own lockout and review rules |

### Documents departed from

`docs/architecture/fleet-interface.md`, The devices table, currently shows filter errors above the unfiltered table. After applying a valid filter, a typo will keep those matching rows visible and show the error. On a fresh URL without a prior valid filter it shows the unfiltered authorized rows.

`docs/architecture/command-ownership.md`, How Codegen Enables the Folder Test, says that every compiled schema package goes into the generated composition root. An opt-in schema package will not. The sentence describes the generator and is no ruling of Thomas's. Without the exception, his ruling of 2026-12-07 (a default `ze` carries nothing of the fleet interface) could not hold for the `tree-view` setting. Work package 5c corrects the page.

### Choices for Thomas

The one-second p95 for 2,000 devices is a proposed acceptance target. Record the host, query mix, response size and latency separately for the initial tree, table and filter.

Thomas was away from 2026-12-26 and left the open choices to the agents. These
six were taken for him and he may reverse them. The last three were taken on
2026-12-27 under that delegation: the state of AC-11 and the absent alarm count
by the main session, the shape of the two commands by the design agent. The
main session took the last row on 2026-12-28 and told him; he has not answered:

| Choice | Taken | Why |
|--------|-------|-----|
| Does a sort keep the side panel open? | No. Following a sort or page link closes it, as he approved in the prototype | The approved behavior stands until he changes it |
| What does the Uptime column show? | The device's uptime | No device reports when its daemon started |
| Which view wins when a declared one has a built-in name? | The declared one | It matches the built-in authorization profiles |
| Which state does AC-11 expect for `edge-01` on the finished build? | The state its own health report gives. AC-11 said "Unknown" before | A managed client reports its health right after it connects, and AC-16 registers the part that shows it, so AC-11 and AC-16 could not both hold. AC-9 keeps the proof of Unknown |
| What does the devices table do when the hub has no alarm data? | The cell says so and never shows 0. A filter or a sort on alarms is refused and the rows stay. The tree shows no badge | A 0 would tell an operator that a device is quiet when the hub does not know |
| What does `show fleet device inventory \| limit name edge-01` answer? | The `devices` list with one row, in place of the bare document it answers today. `health` does the same | Without a name the command now answers a list, and `limit` narrows it. The agents read his rulings of 2026-11-30 and 2026-12-12 to mean that a narrowed list stays a list; neither says it in those words. A script that reads the document of today must read the one row under `data`. No release has shipped it |
| What do the CPU and Memory cells show for a disconnected device that has a last sample? | A dash, as the Uptime cell does. No number filter matches the device and a sort puts it with the unknown ones. The side panel keeps the figures and says how old they are | An old figure in the row of a device that is down reads as a current one. The cost: nobody can filter for the devices that were busy before they went away |

## Implementation Steps

One agent carries one work package, in at most about 60 tool calls. It writes
the tests first and updates the pages its subject makes wrong. The main thread
reruns the sample `.wb` suite after every package that edits `fleetui`, so
AC-15 still holds at the end. Work packages 1a to 1e land before any other work
on the fleet pages, because every later fleet spec registers into those slots
and reads the viewer. The After column gives the order, and the tree compiles
after every package. Ten states last for a few packages only, and the last row
until another spec lands:

| State | From, until | What holds meanwhile |
|-------|-------------|----------------------|
| The device-fact methods have no reader | 1a, 1d | Every build has the sample alone, whose `Devices` still fills every field |
| One slot holds the whole set | 1b, 1c | As above |
| The join marks nothing | 1d; 2g, 2h, 2d and 2l, each for its fields | A field that is no `Fact` yet keeps its zero value when its part is absent. Only a test leaves a part out. This state covers an absent part only. The join drops the error of a part that failed or that refused the account, and the page shows its facts as missing. No real part answers one before 5b. 2d and 2l, each for its parts, MUST keep that error, so that the page shows the state of the part. They land before a real device-fact part registers |
| The peer and interface counts stay plain numbers | 2g, 2h | The sample carries every figure |
| `NeedsAttention` uses the plain parse | 2e, 2m | Only the sample build mounts the pages before 3 |
| The views part answers the declared tree views and not yet the saved filters. This one reaches a real build | 6a, 7b | `SavedFilters` and its three writes answer an error that says the saved filters are not available on this hub yet, and the pages show it as the state of the part. They never answer an empty list |
| A filter or a sort refused for an absent part shows the unfiltered rows, or the default order, in place of the last valid ones. This one reaches a real build | 3, 7a | `queryDevicesTable` does this today for a malformed filter. The table shows the refusal, which names the term and the part, and says that the rows are unfiltered. A bulk action over such a filter is refused whole since 2e, so nothing acts on those rows. The rule "the table keeps the last valid rows" is met in 7a |
| The label-edit part is registered, and the dialog of Add label and Remove label is empty: no state, because the part is there, and no field yet. This one reaches a real build | 8a, 8b | A confirmed label action carries no label key, so it is refused with a message that labels cannot be edited from this page yet and are edited in the configuration editor. Nothing is staged. The sample estate keeps its toast. The pending change bar comes in 8b |
| A hub that declares no device serves an empty estate. This one reaches a real build | 3, 3b | The pages show no device, and change nothing. The comment and the start message of `zem` still say that the pages wait for a data source, until 3b corrects them |
| Push config answers that nothing was changed. This one reaches a real build | 3, 8c | The toast of today, and no rollout starts |
| Run diagnostic starts no diagnostic. In the More menu its three sample entries answer that nothing was changed. In the Actions menu of a row and of the side panel (`devicesMenu`) the entry is a link that opens the Tasks tab of the device. This one reaches a real build | 3, `fleet-ui-9` package 15b | No command runs. `fleet-ui-9` owns the menu of tools and the task |

An agent that reaches its call limit hands the same package on; it drops no
criterion.

| # | Work package | Owns | Tests | After |
|---|--------------|------|-------|-------|
| 1a | The part interfaces of the split table, the two new parts included, in place of the six concern interfaces. `Source` becomes their union, so the callers compile unchanged, but for those of `SavedFilters` and `Console`, which lose the account argument (`handler_admin.go`, `handler_rollouts.go`, `handler_device_console.go`, `device_test.go`, `manage_test.go`, the sample and its tests, and `internal/le/site/fleetdemo/tour.go`, whose `planTour` then needs no account either, with its callers). Until the viewer of 1e exists only the sample answers them, the same to every account. The sample answers the new methods from the facts it holds; a test double embeds `Source` and needs no edit | The contract of the split table | `TestSamplePartsAnswerDeviceFacts`, the `fleetui` and sample tests unchanged | - |
| 1b | A set of parts, one value with one member per part, in place of the `Source` interface, which is deleted. Every handler, `NewPageRequest`, `ReadSnapshot` and `NewRoutes` take the set. The stepper is looked for on the event part, and the sample marker on the estate part. The one slot of today holds the set, and `MustRegisterSource` takes it. The `le` callers move, `internal/le/site/browsertest/fleetdemo_test.go` included, with the in-package tests that "Files to Modify" lists for a source. It cannot be cut again: the tree compiles only when every holder of a `Source` has moved. The method calls do not change, so most of it is one scripted rename of a type | AC-15 | The `fleetui`, sample and `fleetdemo` tests with their expectations unchanged, the sample `.wb` suite unchanged | 1a |
| 1c | One slot and one registration per part in `source_parts.go`. The one slot of today and `MustRegisterSource` are deleted, and the sample registers as every part. `TestSourceSlotHoldsOneSource` goes with the slot it drives: `TestSecondPartRegistrationPanics` takes its cases for each part, with a `ze-test-judge` verdict | AC-14, AC-15 | `TestEstatePartRequiredToMount`, `TestSecondPartRegistrationPanics`, `TestSampleRegistersEveryPart`, the sample `.wb` suite unchanged | 1b |
| 1d | The join by device name, in `source_parts.go` and `ReadSnapshot`. From here on the sample's `Devices` and `Device` fill the estate part's fields only | AC-13; the join half of AC-9 | `TestAbsentHealthPartLeavesUnknown`, `TestJoinFillsDeviceFactsByName`, `TestJoinIgnoresNameOutsideEstate`, `TestDeviceFactPartErrorGivesNoFact`, `TestDeviceSystemJoinsHardwareFromInventoryPart` | 1c |
| 1e | The viewer: the route wrapper puts it in each request's context, and the web package gives the caller's identity | The viewer rules of "The estate part on a real build" | `viewer_test.go` | 1c |
| 2i | `Fact` with its five states, `Shown`, and the conversion of the shared cell, row, title, crumb, tag, figure, legend, usage and tab count helpers with their callers. Every caller passes its text through `Own` in one scripted edit, so no page changes | "One value that knows its origin", its helper half; AC-15 | `TestFactStates`, `TestShownDrawsEachState`, every golden file byte-identical, the sample `.wb` suite unchanged | 1d |
| 2j | The not-available component and the registry walk, with every part on its open list but the event part, which the Exemptions row excuses, the second whole run of each part and the diverged device included | "The registry walk", "Additions to the registry walk" | `TestAbsentPartWalkFindsAPlainValue`; `TestEveryAbsentPartRendersNotAvailable` runs, visits every registry entry, and judges no part yet | 2i |
| 2a | The state of the views, history, template, access and settings parts, with the saved filter menu and the rollout form. They leave the open list of the walk. The menu reads the part, so the sample and the in-package test source answer the three filters it draws today, in place of their own ("Behind on software" over the newest version of the estate). The filters administration page of the sample then lists those three | AC-12 for those parts; the tree views of AC-8 | Their subtests of `TestEveryAbsentPartRendersNotAvailable`, `TestReadSnapshotBuiltinViewsWithoutViewsPart`, `TestRolloutFormWithoutViews`; the sample `.wb` suite unchanged | 2j |
| 2b | The state of the activity, rollout and config-history parts, the Alarms cell, the badge, the spinner, the header count and the counts of the task panel's tabs included; the alarm and task counts of the device view become `Fact`s; the refused audit export. The activity part stays on the open list for its filters and sorts, until 2e. Its "Open alarms" figure holds its state from here on, and the rollout part leaves the list, because no filter, sort or figure reads it | AC-12 for the places of those parts but their filters, sorts and figures; the alarms and tasks of AC-8 | Their subtests of the same test, `TestReadSnapshotMarksAbsentActivity`, the export case of `TestAbsentPartOffThePages` | 2a |
| 2c | The state of the label-edit, device-config, divergence, device-view and events parts, and of a command posted to the console | AC-12 for those parts | Their subtests of the same test, the console case of `TestAbsentPartOffThePages` | 2b |
| 2g | The host and traffic figures of `LatestSample`, as `Fact`s: CPU, memory, storage, load, traffic, and the start time, which moves here from `Inventory`. Their readers in the table of "A sample carries some of its figures", and the sample | AC-19 for those figures | `TestFactZeroValueIsNotReported`, `TestFirstTickSampleNotReported`, `TestRankRefusalStillNamesEveryMetric`; the sample `.wb` suite unchanged | 2i |
| 2h | The same for the peer and interface counts, the two administratively-down counts included, and for `Resources`: the Peers and Interfaces cards, "Peers up" with the devices it covers, the ranking by peers, the Resources section, and the sample. Until it lands these counts stay plain numbers, so the tree compiles between | AC-19 for those figures | `TestNoBGPSampleNotReported`, `TestAdminDownNotReported`, `TestResourcesNotReported`; the sample `.wb` suite unchanged | 2g |
| 2d | The state of the latest-sample and relay-grant parts; the relay grant fact, filled by the sample | AC-12 for the places of those parts but their filters, sorts and figures | Their subtests of the same test, `TestRelayGrantNotReported` | 2c, 2h |
| 2l | The state of the inventory-health and assignment parts, their fields as `Fact`s, filled by the sample: the devices table, the side panel, the System tab with its Management section, the Quick info card, the Config tab, the Devices administration page and its side panel, the templates page; the empty inventory facts that read "Not reported"; `internal/le/site/fleetdemo/tour.go`, which reads the software version | AC-12 for the places of those parts but their filters, sorts, menus, levels and figures | Their subtests of the same test, which then holds one per part | 2d |
| 2e | The part each filter field, flag and sort column reads, named where it is registered; the device parse and the device sort that refuse, with three of their four readers: `QueryDevices`, the bulk actions and the target of a rollout; the assisted menus and the header links. A Keep or Restore posted for a diverged device without the divergence part is refused with a toast that names the part: 2c disables the two buttons on the page only. `NeedsAttention` keeps the plain parse until 2m, which changes nothing it shows, because only the sample build mounts the pages before 3. A refused filter still falls back as it does today, until 7a | AC-12 for filters, sorts and menus | `TestAbsentPartFilterAndSortRefused`, `TestBulkActionOnAbsentPartFilterRefused`, the field, flag and column cases of `TestFieldWithoutPartPanics`, `TestEveryAbsentPartRendersNotAvailable` with no filter, sort or menu on its open list | 2l |
| 2f | The part each tree level reads, and its one node: "A node of an absent tree level", with its titles, breadcrumbs, Group card, addresses and rollout targets | AC-12 for tree levels | The level case of `TestFieldWithoutPartPanics`, `TestAbsentLevelTitleCrumbAndCard`, `TestAbsentLevelEveryMatchAsDrawn`, `TestTwoAbsentLevelsEveryMatchAsDrawn`, `TestAbsentLevelEventScopeAfterAMember`, `TestNamedMissingWords`, `TestEveryAbsentPartRendersNotAvailable` with no level on its open list | 2e |
| 2m | `Figures` and `NeedsAttention` over the parts that gave no answer; the figures of the Estate and Group cards, the Needs attention card and the Busiest card. The open list of the walk is empty and is deleted | AC-12 complete | `TestAttentionCardNamesPartsNotAsked`, `TestEveryAbsentPartRendersNotAvailable` with no open list | 2f |
| 3 | Estate part over the dispatcher and its gated hub file, so `zem` serves `/fleet/`; the dormant-build test replaced; the comment of `zem-demo`. The texts of `zem` wait for 3b | AC-8, AC-9, AC-10 | `estate_test.go` estate cases, `TestFleetRoutesMountOnRealBuild`, `TestFleetDevicesMaxAgreesWithManagedClientsMax` | 1e, 2m |
| 3b | "A hub that declares no device": the question and its answer in the hub file, the check before every fleet route, the question of a portal service. The rows of 3b in "Additions to the device question and to Push config": the answer kept per accepted configuration, the message of a Ze with no accepted configuration, the toast of a refused action. The comment and the start message of `zem`. The guide page with its opening, and its line in the index and in the website list | AC-20, but for the mode switch, which 9a adds | `TestFleetServedOnlyWithDeclaredDevices`, `TestUnavailablePortalServiceLeftOut` for the menu, `TestUnavailablePortalServiceNotOpened`, `fleet-absent-web-only.wb` | 3 |
| 4 | `fleet-hub` server kind and the live-estate browser test. At this stage the test expects `edge-01` in state "Unknown", because no health part is registered | AC-11 except the state cell of the finished build | `fleet-estate-live.wb`, red with the estate import removed and green with it. Its wait reads the one row of `show fleet device health`, so 5d lands first | 3, 5d |
| 5a | `show fleet device inventory` for every device, and its one shape: the selection of one or every device that both handlers will share, this handler, its shape, columns and help, its readers in the table "Who reads the one-device answers today", and what the pages say of it. No fleet page code | One shape for the inventory answer; R-4's figures for it | The inventory cases of `TestFleetDeviceReportsUnnarrowed` and of `fleet-device-reports-all.ci`; `test/managed/fleet-inventory-report.ci` | - |
| 5d | The same for `show fleet device health`, over the selection of 5a. The two commands share no answer type, so each lands with its own readers and pages, and the tree compiles between them | One shape for the health answer; R-4's figures for it | The health cases of the same two tests; `test/managed/fleet-health-report.ci` | 5a |
| 5b | The inventory-health and latest-sample parts. The first keeps the health a device last reported after it disconnects, as the two health commands do. The second fills only the figures a row holds, `LatestSample.At` with the time the hub received the sample (`received-at`), and the start time from that time and the row's uptime. `fleet-ui-3` relies on the kept health and on `At`. A real sample counts physical interfaces only (`Sample` in `internal/component/iface/fleet_samples.go`), so each count of the Interfaces card links to physical interfaces only, or its number differs from the rows it opens. The package changes the live test's state cell from "Unknown" to the word the client's health report gives, as AC-11 states | AC-16, AC-17, AC-19 on a real part; the state cell of AC-11 | `TestInventoryHealthPartMapsReports`, `TestLatestSamplePartMapsSamples`, `TestPartialSampleShownOnPages`, `fleet-estate-live.wb`, red on the new word before the part is registered and green after | 4, 5d |
| 5c | The generator leaves an opt-in schema package to its tagged import, with its two architecture pages. `./le plugin imports check` stays clean, because no module of today is opt-in. `TestShippedZeLinksNoFleetSample` refuses `fleetui/yang` from here on | "The schema of an opt-in package"; the generator half of A-4 | `TestOptInSchemaLeftToItsTaggedImport`, red before the change; `TestOptInSchemaReadFailureStops` | - |
| 6a | The `tree-view` YANG module in the gated package and its blank import in `register_fleet_ui.go`, the accepted tree in `RouteDeps`, the views part's read of the declared views, and the built-in view that a declared one of its name replaces. The saved filter methods answer that they are not available yet, until 7b | A-4, A-5 | `TestTreeViewSchemaOnlyInFleetBuild` first; `TestOptInSchemaLeftToItsTaggedImport`, whose real tree then leaves out `fleetui/yang` alone; the dependency tests of `cmd/ze/fleet_sample_absent_test.go` and `cmd/ze/zem_test.go`, which then require the schema package in the fleet builds; `TestTreeViewCommitReachesNextPage`; `TestDeclaredViewReplacesBuiltin`; `TestSavedFiltersBeforeStoreNotAvailable`; the two boundary rows of tree views | 3, 5c |
| 6b | The tree on declared views: grouping, counts, the missing label, the kept selection | AC-1, AC-2 | `TestTreeGroupsByLevels`, `TestTreeCountsAndMissingLabel`, `TestTreeViewChangeKeepsSelection` | 6a |
| 7a | The last valid filter and sort, and the side panel | AC-3, AC-4, AC-7 | `TestFilterAnswersExactlyMatchingRows`, `TestRefusedFilterKeepsLastValidRows`, `TestRefusedFilterOnFreshURL`, `TestAbsentPartFilterKeepsLastValidRows`, `TestRefusedSortKeepsLastValidSort`, `TestSidePanelSectionsAndReload` | 2e, 5b |
| 7b | Saved filters: the store key, the three writes, the default filter, the menu | The saved filter rules of "Filter language"; the browser proof of AC-3 and AC-4 on a real build | `views_test.go`, whose tests replace `TestSavedFiltersBeforeStoreNotAvailable`; the boundary row of saved filters; `fleet-saved-filter.wb` | 6a, 7a |
| 7c | The chosen columns: the column menu, and the choice kept and applied by `fleet.js`. It and 7b edit the same page, so they run one after the other, in either order | AC-18 | `fleet-device-columns.wb` | 7a |
| 8a | The label edit part: the right asked, the edits staged on every declaring block, the skipped devices, the pending count over an opened editor, the dropped edits of undeclared devices, and the direct commit that is refused. Until 8b gives the dialog its fields, the page's label action is refused | AC-5: staging and skipping; R-3 | `labels_test.go`, `TestLabelActionWithoutKeyRefused` | 3 |
| 8b | The label fields of the dialog, the pending bar, review and commit. The walk judges the label-edit part since 2c; 8b adds the exemption of the pending bar. Add label and Remove label are not drawn for an account without the right, and neither is Add device in the header of the estate pages | AC-5 complete; AC-9 of the umbrella for these controls | `fleet-labels-commit.wb`, the label cases of `TestBulkActionsHiddenWithoutRight`, `TestAddDeviceHiddenWithoutRight` | 4, 6b, 8a |
| 8c | "Push config targets one group": `StagedGroups` in the estate part and in the sample, the judgment of the selection, the answer that opens the form, and the sentence of the form with its two counts. The rows of 8c in "Additions to the device question and to Push config": the exact group name, the note about hidden devices, the message of a build without staged rollouts. It does not wait for `fleet-5`. "Remove from the estate" goes, and Push config is not drawn for an account without the right ("Additions for the actions of the devices table and for every page") | AC-21 | `TestPushConfigTargetsOneStagedGroup`, `TestEstatePartAnswersStagedGroups`, `TestDevicesTableHasNoRemoveAction`, the Push config case of `TestBulkActionsHiddenWithoutRight`, the boundary row of `selected`; the sample `.wb` suite unchanged | 6a, 7a, 8b |
| 9a | Fleet in the mode switch of every shell, with the fixtures it changes, and only while the hub declares a device | The carried row "Fleet as a web mode"; AC-20 complete | `TestModeSwitchListsRegisteredMode`, the switch case of `TestUnavailablePortalServiceLeftOut`, `fleet-absent-on-device.wb`, red with the question left out of the switch and green with it | 3b |
| 9b | The sign-out route and its entry in every shell | The carried row "Sign out" | `TestSignOutEndsSession`, `TestSignOutHiddenWhenInsecure`, `fleet-sign-out.wb` | 4, 9a |
| 10 | The `fleet-web` functional action and its CI stage: one sample build, one real build, each running its own cases, selected by a change that reaches the fleet interface, with the failed case and the rerun command in the failure text | The carried row "Fleet browser tests in CI" | `fleetweb_test.go`, the stage population tests of `internal/le/verify/engine` | 4 |
| 10a | The shared browser check of narrow windows and of the keyboard, with the pages of this spec, the open list for the pages of the later children, and the corrections of what it finds on the pages of this spec. The sample build of the `fleet-web` action runs it | AC-7 and AC-8 of the umbrella, for the pages of this spec | `TestFleetPagesNarrowAndKeyboard`; the case of `fleetweb_test.go` that finds it in the sample run | 7c, 8b, 8c, 9b, 10 |
| 11 | The 2,000-device measurement, with the hub's CPU time and memory when idle and during the run. A miss is reported with its numbers and gets a work package of its own; AC-6 stays open until the measurement passes | AC-6 | `TestFleetPagesP95At2000Devices` | 6b, 7b, 7c |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-21 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass (`./le test functional web`, the scoped package tests), run in the main checkout by the main thread

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

---

## Implementation Summary

### What Was Implemented
- **18-part data source seam & request viewer (`internal/component/web/fleetui`)**: Split monolithic `Source` into 18 part interfaces in `Parts` (`source.go`, `source_devices.go`, `source_parts.go`), each slot registered once via `mustRegisterPart` (`panic("BUG: ...")` on nil or duplicate). Added `Viewer` context binding (`viewer.go`, `WithViewer`, `ViewerOf`), fail-closed `withViewer` middleware in `register.go`, `joinDeviceFacts` merging `EstatePart`, `InventoryHealthPart`, `LatestSamplePart`, `RelayGrantPart`, and `AssignmentPart`, `Fact[T]` / `Shown[T]` provenance wrapper (`fact.go`, `component_unavailable.templ`), and sample registration under `ze_fleet_ui_sample` (`sample/register/register.go`).
- **Real hub estate backend (`internal/component/web/fleetui/estate/`)**: Implemented and registered in `init()` (`register.go`) the five spec parts over the hub command dispatcher and state stores: `Part` (`estate.go`, `show fleet devices`, `show fleet device`, `StagedGroups` in `staged.go`), `reportsPart` (`reports.go`, `show fleet device inventory`, `show fleet device health`), `samplesPart` (`samples.go`, `show fleet sample latest`), `viewsPart` (`views.go`, persisted `bus hub tree-view` declarations and per-account saved filters under `pkg/zefs.KeyFleetSavedFilters`), and `labelsPart` (`labels.go`, `SetLabel`/`RemoveLabel` staging multi-device `bus hub server <server> client <device> label <key>` mutations via `web.EditorManager` + `/config/commit/`).
- **Hub composition, build gates & declared-device admission (`cmd/ze/hub/`, `internal/le/plugin/imports/`)**: Taught `discoverSchemas` (`optin_schema.go`) to leave opt-in YANG schema packages out of always-on `all.go`; added `internal/component/web/fleetui/yang/ze-fleet-ui-conf.yang` (`augment /plug:bus/plug:hub { list tree-view ... }`) and tagged importers `register_fleet_ui.go` (`ze_web && ze_fleet_ui`), `register_fleet_ui_estate.go` (`ze_web && ze_fleet_ui && !ze_fleet_ui_sample`), and `register_fleet_ui_declared.go` (404 when `--web-only` or zero declared client entries, live updates on reload without restart).
- **CLI inventory/health all-device listing (`internal/component/managed/`)**: Made `| limit name <name>` optional on `show fleet device inventory` and `show fleet device health` (`cmd_reports.go`, `ze-managed-cmd.yang`, `test/managed/fleet-device-reports-all.ci`).
- **Estate UI, shell mode switch, sign-out & browser harness (`internal/component/web/`, `internal/component/web/fleetui/`, `internal/test/`, `internal/le/`)**: Added per-browser column chooser (`localStorage` `ze-fleet-columns:devices` in `fleet.js`), last-valid filter/sort retention on malformed or absent-part queries (`handler_devices.go`), `Push config` single-staged-group validation and rollout targeting (`handler_devices_action.go`, `handler_rollouts.go`), **Fleet** mode switch in `handler_portal.go` + `component_breadcrumb.templ`, cookie `POST /logout` (`auth.go`, `shell.templ`), `fleet-hub` browser server kind (`internal/test/cli/cmd_web_fleet_hub.go`, `internal/test/labconfig/fleet_hub.go`), functional suite `./le test functional fleet-web` (`internal/le/test/functional/fleetweb.go`), shared keyboard/narrow-viewport check (`TestFleetPagesNarrowAndKeyboard`), and 2,000-device P95 benchmark (`TestFleetPagesP95At2000Devices`).

### Bugs Found/Fixed
- `filterRefusal` and absent-part `Sort` previously cleared visible rows on error or fresh URL (`handler_devices.go`): preserved last valid rows/sort and covered by `TestRefusedFilterKeepsLastValidRows`, `TestAbsentPartFilterKeepsLastValidRows`, and `TestRefusedSortKeepsLastValidSort`.
- `Fleet` portal mode entry lacked live availability predicate (`handler_portal.go`): gated mode link via `Available` hook (`register_fleet_ui_declared.go`) and covered by `TestUnavailablePortalServiceLeftOut` and `TestFleetServedOnlyWithDeclaredDevices`.
- Sample cliff / unreported figures rendering as `0` (`summary.go`, `derive.go`, `fact.go`): switched derived cells and rankings to `Fact[T]` / `Shown[T]` so unreported metrics never match number filters or show as `0`, covered by `TestPartialSampleShownOnPages` and `TestEveryAbsentPartRendersNotAvailable`.

### Documentation Updates
- Updated architecture, guide, and feature pages across WP 1a–11 commits and Commit A: `docs/architecture/fleet-interface.md`, `docs/architecture/fleet-config.md`, `docs/architecture/web-interface.md`, `docs/architecture/plugin/feature-gates.md`, `docs/architecture/command-ownership.md`, `docs/architecture/testing/runner-architecture.md`, `docs/guide/fleet-interface.md` (new), `docs/guide/fleet-config.md`, `docs/guide/web-interface.md`, `docs/guide/status.md`, `docs/features/fleet-management.md` (plus `Doc review` 2026-12-29 in `features/fleet-management.md`), `website/guides/index.md`, and `internal/component/web/README.md`.
- `./le doc check templ-output`: exit 0 (`updates=0`). `./le doc check links`: 0 dead links in fleet/web docs (71 pre-existing unrelated errors in `docs/research/`, `features/mcp-integration.md`, `internal/le/`). `./le repo check`: 0 issues in `fleetui/`, `fleetui/estate/`, `managed/`, `cmd/ze/hub/`, `docs/architecture/fleet-interface.md`, `docs/guide/fleet-interface.md` (90 pre-existing issues in unrelated subsystems).
- Public pages in `website/changes/fragments/fleet-ui-2-estate-tree-and-device-tables.md`: `pages: docs/features/fleet-management.md, docs/features/cli-commands.md, docs/guide/command-reference.md, docs/guide/fleet-interface.md, docs/guide/fleet-config.md, docs/guide/web-interface.md, website/guides/index.md`; `checked:` lists `docs/features/web-interface.md` and all 15 source-tied `website/compare/`, `website/quality/`, `website/use-cases/`, `website/faq/`, and `website/project/index.md` pages verified unchanged against this work.
- Wiki pages: none (sandbox `./le doc pages` cannot stat `../wiki/.git`; updated guides sync on next wiki sync).

### Deviations from Plan
- **WP 5d single-package consolidation**: Plan named both `internal/component/web/fleetui/estate/inventory.go` and `reports.go`; both inventory and health (`InventoryHealthPart`) are cleanly unified in `internal/component/web/fleetui/estate/reports.go`.
- **Closure doc & README hygiene**: Updated `docs/features/fleet-management.md`, `features/fleet-management.md`, `docs/guide/status.md`, `docs/guide/web-interface.md`, and `internal/component/web/README.md` in Commit A to remove stale `| limit name` phrasing on inventory/health list commands and add missing **Fleet** / `POST /logout` references.
- **`ze-test-judge` golden/unit updates (WP 8c/2g/5a/5d/6a)**: Recorded verdicts were applied in the respective landed WP commits (`07ca50a5f1`, etc.) where `Push config` / `estate-remove` / unnarrowed inventory/health shapes changed as specified.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| documentation | Spec noted `docs/guide/status.md` and `docs/features/fleet-management.md` stayed true with `\| limit name <name>`, leaving readers unaware that `show fleet device inventory` and `show fleet device health` now list all devices unnarrowed; `docs/guide/web-interface.md` also lacked **Fleet** mode switch and `POST /logout` documentation | Both list commands now serve all readable devices by default (narrowable with optional `\| limit name <name>`), and `ze_fleet_ui` adds Fleet to the web mode switch plus `POST /logout` sign-out | Closure `/ze-review-docs` & `/ze-review-spec` check against `cmd_reports.go` and `auth.go` | Updated `docs/features/fleet-management.md`, `features/fleet-management.md` (`Doc review`), `docs/guide/status.md`, and `docs/guide/web-interface.md` in Commit A |
| tooling | WP 7a–11 commits (`81b857f0eb`..`d74f1d01be`) were committed with an adjacent `Spec-work:` trailer (`fleet-9-device-command-relay`) while a few earlier unrelated commits carried `Spec-work: fleet-ui-2-estate-tree-and-device-tables` | All shipped WPs 1a–11 belong to `fleet-ui-2-estate-tree-and-device-tables` (`SpecWorkPopulation` + WP 7a–11 commits) | `git log --grep="Spec-work:"` audit during `/ze-close` | Included the full WP 1a–11 deliverable set and pinned all `SpecWorkPopulation` code files (including 5 HEAD blobs for unrelated working-tree edits) in `./le spec review record` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Estate tree built from labels & views (`site-role`, `role`, `version`, `state`, declared `bus hub tree-view`) | Done | `internal/component/web/fleetui/tree.go` (`BuildTree`, `ResolveTreeView`), `internal/component/web/fleetui/estate/views.go`, `internal/component/web/fleetui/yang/ze-fleet-ui-conf.yang` | Unlabelled devices grouped under `(no <key>)`; declared views replace built-ins by name |
| Devices table filtering, sorting, paging, column chooser, malformed-filter preservation | Done | `internal/component/web/fleetui/filter.go`, `table.go` (`QueryDevices`), `handler_devices.go`, `assets/fleet.js` | Last valid rows/sort kept on error; per-browser column order in `localStorage` |
| Saved filters per account persisted in `zefs`, default filter applied | Done | `internal/component/web/fleetui/estate/views.go` (`SavedFilters`, `SaveFilter`, `RemoveFilter`, `SetDefaultFilter`), `pkg/zefs/keys.go` (`KeyFleetSavedFilters`) | Account-isolated, `SavedFiltersMax = 64`, validated against viewer |
| Selection, bulk label staging/commit, single-staged-group `Push config` | Done | `internal/component/web/fleetui/estate/labels.go` (`SetLabel`, `RemoveLabel`, `PendingChanges`, `DropUndeclaredLabelEdits`), `staged.go` (`StagedGroups`), `handler_devices_action.go`, `handler_rollouts.go` | Bulk label edits stage in candidate & regroup on commit; Push config targets one group with `rollout` |
| Device side panel, **Fleet** mode switch, cookie `POST /logout`, absent-device `404` | Done | `internal/component/web/fleetui/handler_devices.go`, `internal/component/web/handler_portal.go`, `internal/component/web/auth.go`, `cmd/ze/hub/register_fleet_ui_declared.go` | Mode switch hidden when zero managed devices declared or `--web-only`; `/fleet/` returns `404` |
| 18-part data seam, `Fact`/`Shown` non-zero/non-blank states, registry walk | Done | `internal/component/web/fleetui/source.go` (`Parts`), `source_parts.go`, `fact.go`, `component_unavailable.templ`, `absent_walk_test.go` | `DevicesMax == ManagedClientsMax` (`4096`); nil/absent parts never render `0` or fake empty |
| All-device `show fleet device inventory` and `show fleet device health` | Done | `internal/component/managed/cmd_reports.go`, `internal/component/managed/register.go`, `internal/component/managed/yang/ze-managed-cmd.yang` | Unnarrowed list matches `show fleet devices`; `\| limit name` optional |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestTreeGrouping`, `TestEstatePartMapsRowsToDevices`, `test/web/fleet-labels-commit.wb` | Label tree groups devices with counts and `(no <key>)` |
| AC-2 | Done | `TestResolveTreeView`, `TestDeclaredViewReplacesBuiltin`, `TestTreeViewCommitReachesNextPage` | View switching regroups tree, preserves selected device & URL |
| AC-3 | Done | `TestFilterAnswersExactlyMatchingRows`, `test/web/fleet-saved-filter.wb` | Table narrows, count updates, URL reproduces view |
| AC-4 | Done | `TestDevicesMalformedFilterIsRefused`, `TestRefusedFilterKeepsLastValidRows`, `test/web/fleet-saved-filter.wb` | Malformed filter keeps prior rows and names bad term & valid fields |
| AC-5 | Done | `TestLabelEditStagesEveryBlock`, `TestDevicesLabelEditStagesAndUpdatesPendingBar`, `test/web/fleet-labels-commit.wb` | Stages into candidate, commits via `/config/commit/`, regroups tree |
| AC-6 | Done | `cmd/ze/hub/fleet_ui_perf_test.go` (`TestFleetPagesP95At2000Devices`) | Measured at commit `d74f1d01be`: p95 46.89ms–57.56ms across all 4 targets (< 1s) |
| AC-7 | Done | `TestDevicesSidePanelShowsTheRow`, `TestPanelAddressStillReproducesTheView`, `test/web/fleet-estate-live.wb` | Side panel opens via row control, URL restores across reload |
| AC-8 | Done | `TestReadSnapshotMarksAbsentActivity`, `TestEveryAbsentPartRendersNotAvailable`, `test/web/fleet-estate-live.wb` | Estate part mounted alone serves devices; absent parts show not-available hero |
| AC-9 | Done | `TestConnectedDeviceWithoutHealthIsUnknown`, `internal/component/web/fleetui/estate/estate_test.go` | Connected device without health part renders `Unknown` |
| AC-10 | Done | `TestFleetDevicesMaxAgreesWithManagedClientsMax` (`cmd/ze/hub/fleet_ui_bounds_test.go`) | Asserts `zePlugin.ManagedClientsMax == fleetui.DevicesMax` |
| AC-11 | Done | `test/web/fleet-estate-live.wb` (run by `./le test functional fleet-web` / `TestRunFleetWeb`) | Live hub + connected `edge-01` (`Healthy`, `In sync`, `site=lon`, version hash `ee39efc45ceaeb27`, `fleet-not-available-activity`) |
| AC-12 | Done | `TestEveryAbsentPartRendersNotAvailable`, `TestAbsentPartWalkJudgesTheWholePlace`, `TestAbsentPartFilterAndSortRefused` | Every unregistered part renders `fleet-not-available-<part>` with 200; filters/sorts refused |
| AC-13 | Done | `TestDeviceSystemJoinsHardwareFromInventoryPart`, `TestEstatePartDropsRemovedDevices`, `internal/component/web/fleetui/source_join_test.go` | Joined by name, unknown extra names dropped, missing fields stay unreported |
| AC-14 | Done | `internal/component/web/fleetui/source_parts_test.go`, `source_parts.go` (`mustRegisterPart`) | Panics with `"BUG: ..."` naming part on nil or duplicate registration |
| AC-15 | Done | `env ZE_TAGS=ze_fleet_ui,ze_fleet_ui_sample ./le test web -v -p fleet-` | All 13 pre-existing sample `.wb` tests pass with sample parts registered |
| AC-16 | Done | `TestInventoryHealthPartMapsReports`, `TestReportsShownOnPages`, `test/web/fleet-estate-live.wb` | Table Version & panel Identity/Health match reported snapshots or `Not reported` |
| AC-17 | Done | `TestFleetPagesShowWhatADeviceReported`, `TestPartialSampleShownOnPages`, `TestFleetDeviceReportsUnnarrowed` | Real parts match CLI answers; dispatcher errors propagate cleanly |
| AC-18 | Done | `test/web/fleet-device-columns.wb`, `internal/component/web/fleetui/assets/fleet.js` | Per-browser column visibility/order persists; `Device` & `State` locked |
| AC-19 | Done | `TestNumberReadsAPercentage`, `TestPartialSampleShownOnPages`, `internal/component/web/fleetui/sampled_test.go` | Missing sample figures show `Not reported`, excluded from numeric filters/rankings |
| AC-20 | Done | `TestFleetServedOnlyWithDeclaredDevices`, `TestUnavailablePortalServiceLeftOut`, `test/web/fleet-absent-on-device.wb`, `test/web/fleet-absent-web-only.wb` | Zero-device hub returns 404 & omits mode switch; reload toggles live without restart |
| AC-21 | Done | `TestPushConfigTargetsOneStagedGroup`, `TestEstatePartAnswersStagedGroups` (`handler_devices_action.go`, `estate/staged.go`) | Opens rollout form for single staged group; refuses multi/no-group/no-rollout/absent part |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Unit tests (`fleetui`, `fleetui/estate`, `hub`, `managed`, `web`, `imports`) | Done | `internal/component/web/fleetui/*_test.go`, `internal/component/web/fleetui/estate/*_test.go`, `cmd/ze/hub/fleet_ui_*_test.go`, `internal/le/plugin/imports/optin_schema_test.go` | Verified files & symbols; main thread owes scoped unit re-run |
| Registry walk (`TestEveryAbsentPartRendersNotAvailable`, `TestAbsentPartWalkJudgesTheWholePlace`, `TestAbsentPartWalkFindsAPlainValue`) | Done | `internal/component/web/fleetui/absent_walk_test.go`, `absent_walk_faults_test.go` | Exercises all registered pages/fragments/cards across absent parts |
| Scale & bounds tests (`TestFleetDevicesMaxAgreesWithManagedClientsMax`, `TestFleetPagesP95At2000Devices`) | Done | `cmd/ze/hub/fleet_ui_bounds_test.go`, `cmd/ze/hub/fleet_ui_perf_test.go` | 2,000-device P95 verified in commit `d74f1d01be` |
| Integration & functional tests (`fleet-*.wb`, `fleet-device-reports-all.ci`, `TestFleetPagesNarrowAndKeyboard`, `TestRunFleetWeb`) | Done | `test/web/fleet-*.wb`, `test/managed/fleet-device-reports-all.ci`, `internal/component/web/testing/fleet_pages_integration_test.go`, `internal/le/test/functional/fleetweb.go` | Verified files & directives; main thread owes `./le test web` & `fleet-web` re-run |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/web/fleetui/{source,source_parts,source_devices,viewer,fact,filter,table,tree,pages,register,handler_*}.go`, `component_unavailable.templ` | Done | Present and wired |
| `internal/component/web/fleetui/yang/ze-fleet-ui-conf.yang` (+ generated glue) | Done | Opt-in YANG schema module for `bus hub tree-view` |
| `internal/component/web/fleetui/estate/{estate,register,reports,samples,views,labels,staged,facts,row}.go` | Done | `inventory.go` + `reports.go` unified into `reports.go` |
| `cmd/ze/hub/register_fleet_ui.go`, `register_fleet_ui_estate.go`, `register_fleet_ui_declared.go`, `fleet_ui_*_test.go` | Done | Build-tag isolated registration & bounds/declared/perf tests |
| `internal/le/plugin/imports/optin_schema.go`, `optin_schema_test.go` | Done | Keeps opt-in YANG out of always-on `all.go` |
| `internal/test/cli/cmd_web_fleet_hub.go`, `internal/test/labconfig/fleet_hub.go`, `internal/le/test/functional/fleetweb.go` | Done | Live `fleet-hub` browser server kind & `./le test functional fleet-web` |
| `test/web/fleet-*.wb`, `test/managed/fleet-device-reports-all.ci` | Done | All 7 new/updated `.wb` + 1 `.ci` present on disk |
| `docs/guide/fleet-interface.md`, `docs/architecture/fleet-interface.md`, `docs/features/fleet-management.md`, `docs/guide/web-interface.md`, `docs/guide/status.md` | Done | Updated across WPs and Commit A |

### Audit Summary
- **Total items:** 7 Task groups, 21 ACs, 12 Wiring Test rows, 6 Assumptions
- **Done:** 100% implemented and verified on disk; `inventory.go` intentionally merged into `reports.go`; 4 docs + `internal/component/web/README.md` refreshed in Commit A
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 documented in Deviations (`reports.go` unification, Commit A doc refreshes, prior WP `ze-test-judge` updates)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Real hub serves `/fleet/` pages from live registry, inventory/health, and samples without sample data (`ze_fleet_ui` only) | Browser functional + integration tests | `test/web/fleet-estate-live.wb` (`./le test functional fleet-web` / `TestRunFleetWeb`): asserts `edge-01` (`Healthy`, `In sync`, `site=lon`, hash `ee39efc45ceaeb27`), `fleet-not-available-activity`, zero `"Sample data"`; `TestShippedZeLinksNoFleetSample` |
| Label trees, declared views, filtering, sorting, per-account saved filters, and per-browser columns | Browser + unit tests | `test/web/fleet-saved-filter.wb`, `test/web/fleet-device-columns.wb`, `TestTreeViewsOfTheConfiguration`, `TestFilterAnswersExactlyMatchingRows`, `TestRefusedFilterKeepsLastValidRows`, `TestSavedFiltersRoundTripAndAccountIsolation` |
| Bulk label staging/commit and single-staged-group Push config | Browser + unit tests | `test/web/fleet-labels-commit.wb`, `TestLabelEditStagesEveryBlock`, `TestPushConfigTargetsOneStagedGroup` |
| 18-part data seam & `Fact`/`Shown` provenance across every page | Registry walk + unit tests | `TestEveryAbsentPartRendersNotAvailable`, `TestAbsentPartWalkJudgesTheWholePlace`, `TestPartialSampleShownOnPages`, `TestDeviceSystemJoinsHardwareFromInventoryPart` |
| 2,000-device P95 latency under 1s across tree, full page, table, and filtered table fragments | Hub perf benchmark (`TestFleetPagesP95At2000Devices`) | Measured at `d74f1d01be` on `thomasmangin-J44N2XRXNR-770.local` (`darwin/arm64`, 16 CPUs, `go1.27.5`, idle 200ms CPU `103.59ms` user / `545us` sys, heap `25 MiB` / sys `52 MiB`): `initial-tree` `65,342` B `p50=41.06ms` `p95=57.56ms` `max=79.22ms`; `devices-page` `504,182` B `p50=43.65ms` `p95=46.89ms` `max=83.24ms`; `devices-table-fragment` `413,514` B `p50=43.15ms` `p95=47.26ms` `max=84.99ms`; `filtered-table-fragment` (`site:lon version:1.4.2`, 50/125 rows) `420,585` B `p50=42.39ms` `p95=47.31ms` `max=66.68ms` |
| Mode switch, cookie sign-out, absent-device `404`, narrow-window/keyboard navigation, unnarrowed reports | Browser + `.ci` + unit tests | `test/web/fleet-sign-out.wb`, `test/web/fleet-absent-on-device.wb`, `test/web/fleet-absent-web-only.wb`, `TestFleetServedOnlyWithDeclaredDevices`, `TestSignOutEndsSession`, `TestFleetPagesNarrowAndKeyboard`, `test/managed/fleet-device-reports-all.ci` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All WP 1a–11 deliverables, 21 ACs, 12 Wiring Test rows, 6 assumptions, and documentation updates are implemented | — |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/fleet-ui-2-estate-tree-and-device-tables-267f5e21-3cbc-4ce6-9399-3d0fc848ad26.md` (`rounds 1`, `verdict clean`, 432 code files pinned including 4 HEAD blobs for unrelated dirty files) |
| `./le spec review check` | `review_gate: OK (428 code files, clean, hashes match tmp/review/fleet-ui-2-estate-tree-and-device-tables-267f5e21-3cbc-4ce6-9399-3d0fc848ad26.md)` |
| Rounds | 1 (`ze-close` inline `/ze-review`, `/ze-review-spec`, security check, Ze Go style check, doc check) |
| Reviewer lenses used | logic+wiring, security+rbac+csrf+auth, part-join+absent-state, scale-bounds, docs+style |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | Stale `\| limit name <name>` requirement phrasing on `show fleet device inventory` / `show fleet device health`, older `Doc review` date, and missing **Fleet** mode switch / `POST /logout` docs | `docs/features/fleet-management.md`, `features/fleet-management.md`, `docs/guide/status.md`, `docs/guide/web-interface.md` | Updated all 4 files in Commit A |
| doc-2 | NOTE | `internal/component/web/README.md` needed `inventory-health, latest-sample` listed under `fleetui/estate` | `internal/component/web/README.md` | Included existing 1-line edit in Commit A |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/web/fleetui/estate/*.go` (13 files) | yes | `ls -la internal/component/web/fleetui/estate/`: `estate.go`, `estate_test.go`, `facts.go`, `facts_test.go`, `labels.go`, `labels_test.go`, `register.go`, `reports.go`, `row.go`, `samples.go`, `staged.go`, `views.go`, `views_test.go` |
| `internal/component/web/fleetui/yang/` (`ze-fleet-ui-conf.yang` + glue) | yes | `ls -la internal/component/web/fleetui/yang/` + read lines 1–67 of `ze-fleet-ui-conf.yang` |
| `cmd/ze/hub/register_fleet_ui*.go` & `fleet_ui_*_test.go` | yes | `register_fleet_ui.go`, `register_fleet_ui_declared.go`, `register_fleet_ui_estate.go`, `register_fleet_ui_sample.go`; `fleet_ui_absent_test.go`, `fleet_ui_bounds_test.go`, `fleet_ui_declared_test.go`, `fleet_ui_estate_test.go`, `fleet_ui_perf_test.go`, `fleet_ui_views_test.go` |
| `internal/component/web/fleetui/{fact.go,viewer.go,source_parts.go,component_unavailable.templ,absent_walk_test.go}` | yes | Read & inspected on disk |
| `internal/le/plugin/imports/optin_schema.go`, `optin_schema_test.go`, `internal/le/test/functional/fleetweb.go`, `internal/component/web/testing/fleet_pages_integration_test.go` | yes | Read & inspected on disk |
| `test/web/fleet-{absent-on-device,absent-web-only,device-columns,estate-live,labels-commit,saved-filter,sign-out}.wb`, `test/managed/fleet-device-reports-all.ci`, `docs/guide/fleet-interface.md` | yes | Read lines 1–50 of every `.wb` and `.ci` file + `docs/guide/fleet-interface.md` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Tree groups by label levels with counts and `(no <key>)` | `internal/component/web/fleetui/tree.go` (`BuildTree`), `tree_test.go` (`TestTreeGrouping`), `test/web/fleet-labels-commit.wb` |
| AC-2 | View change regroups, updates URL, preserves selected device | `tree.go` (`ResolveTreeView`), `tree_test.go` (`TestResolveTreeView`), `cmd/ze/hub/fleet_ui_views_test.go` (`TestTreeViewCommitReachesNextPage`) |
| AC-3 | Filter narrows table & count; URL reproduces view; clears selection | `filter.go`, `handler_devices.go`, `handler_devices_test.go` (`TestFilterAnswersExactlyMatchingRows`), `test/web/fleet-saved-filter.wb` |
| AC-4 | Malformed filter preserves rows and names bad term + valid fields | `handler_devices.go`, `devices_test.go` (`TestDevicesMalformedFilterIsRefused`), `handler_devices_test.go` (`TestRefusedFilterKeepsLastValidRows`), `test/web/fleet-saved-filter.wb` |
| AC-5 | Bulk label edits stage, show pending, commit, and regroup tree | `estate/labels.go` (`StageLabel`), `estate/labels_test.go` (`TestLabelEditStagesEveryBlock`, `TestLabelEditSkipsRemovedDevice`), `test/web/fleet-labels-commit.wb` |
| AC-6 | 2,000-device p95 <= 1s across 100 warm requests, paginated response only | `cmd/ze/hub/fleet_ui_perf_test.go` (`TestFleetPagesP95At2000Devices`): `initial-tree` 65,342 B p95=57.56ms max=79.22ms; `devices-page` 504,182 B p95=46.89ms max=83.24ms; `devices-table-fragment` 413,514 B p95=47.26ms max=84.99ms; `filtered-table-fragment` 420,585 B p95=47.31ms max=66.68ms on `thomasmangin-J44N2XRXNR-770.local` (`darwin/arm64`, 16 CPUs, `go1.27.5`) |
| AC-7 | Row eye opens side panel, URL restores across reload | `handler_devices.go`, `devices_test.go` (`TestDevicesSidePanelShowsTheRow`, `TestPanelAddressStillReproducesTheView`), `test/web/fleet-estate-live.wb` |
| AC-8 | Real build with estate part alone serves devices & shows absent hero | `cmd/ze/hub/register_fleet_ui_estate.go`, `unavailable_test.go` (`TestReadSnapshotMarksAbsentActivity`), `test/web/fleet-estate-live.wb` |
| AC-9 | Connected device without health part displays `Unknown` | `estate_test.go` (`TestConnectedDeviceWithoutHealthIsUnknown`), `derive.go` |
| AC-10 | `fleetui.DevicesMax == managedhub.ManagedClientsMax` | `cmd/ze/hub/fleet_ui_bounds_test.go` (`TestFleetDevicesMaxAgreesWithManagedClientsMax`) |
| AC-11 | Live hub + connected `edge-01` (`Healthy`, `In sync`, `site=lon`, hash `ee39efc45ceaeb27`, no sample marker) | `test/web/fleet-estate-live.wb` + `internal/le/test/functional/fleetweb.go` (`TestRunFleetWeb`) |
| AC-12 | Unregistered parts render `fleet-not-available-<part>` with 200; filter/sort refused | `absent_walk_test.go` (`TestEveryAbsentPartRendersNotAvailable`), `absent_walk_faults_test.go` (`TestAbsentPartWalkJudgesTheWholePlace`), `unavailable_filter_test.go` (`TestAbsentPartFilterAndSortRefused`) |
| AC-13 | Per-part facts joined by name; extra names dropped; un-answered stay unreported | `source_parts.go` (`joinDeviceFacts`), `source_join_test.go` (`TestDeviceSystemJoinsHardwareFromInventoryPart`), `estate_test.go` (`TestEstatePartDropsRemovedDevices`) |
| AC-14 | Duplicate or nil part registration panics at start naming the part | `source_parts.go` (`mustRegisterPart`), `source_parts_test.go` |
| AC-15 | Sample build preserves all 13 pre-existing `.wb` tests without unavailable markers | `sample/register/register.go`, `internal/le/test/functional/fleetweb.go` |
| AC-16 | Inventory/health populates Version, Identity, Hardware, Health or `Not reported` | `estate/reports.go`, `estate/facts_test.go` (`TestInventoryHealthPartMapsReports`, `TestReportsShownOnPages`), `test/web/fleet-estate-live.wb` |
| AC-17 | Dispatcher parts match CLI answers; refused dispatch returns operator error | `estate/reports.go`, `estate/samples.go`, `estate/facts_test.go` (`TestDeviceFactPartsRefuse`), `cmd/ze/hub/fleet_ui_estate_test.go` (`TestFleetPagesShowWhatADeviceReported`) |
| AC-18 | Per-browser hidden/reordered columns persist; `Device` & `State` locked | `assets/fleet.js`, `component_table.templ`, `test/web/fleet-device-columns.wb` |
| AC-19 | Missing sample figures show `Not reported`, excluded from numeric filters/rankings | `fact.go`, `fact_test.go` (`TestNumberReadsAPercentage`), `estate/facts_test.go` (`TestPartialSampleShownOnPages`), `sampled_test.go` |
| AC-20 | Zero-device hub returns 404 & omits mode switch; live reload toggles without restart | `cmd/ze/hub/register_fleet_ui_declared.go`, `cmd/ze/hub/fleet_ui_declared_test.go` (`TestFleetServedOnlyWithDeclaredDevices`), `test/web/fleet-absent-on-device.wb`, `test/web/fleet-absent-web-only.wb` |
| AC-21 | Push config targets one staged group with rollout; refuses invalid selections | `handler_devices_action.go` (`devicesActionAnswer`, `mayPushConfig`), `estate/staged.go`, `handler_devices_test.go` (`TestPushConfigTargetsOneStagedGroup`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Real `ze_fleet_ui` build (no sample) with live client (`edge-01`) | `test/web/fleet-estate-live.wb` | Read L1–45: asserts `/fleet/`, `edge-01`, `Healthy`, `In sync`, `site=lon`, `ee39efc45ceaeb27`, `fleet-not-available-activity`, `not-contains=Sample data` |
| Registry absent-part walk across every page/tab/card/fragment | `internal/component/web/fleetui/absent_walk_test.go` (`TestEveryAbsentPartRendersNotAvailable`) | Read test declaration & walk coverage |
| Audit log export & console absent-part guards | `internal/component/web/fleetui/unavailable_test.go` (`TestAbsentPartOffThePages`) | Read test declaration (`TestAbsentPartOffThePages`) |
| Opt-in YANG schema exclusion in `pluginimports` | `internal/le/plugin/imports/optin_schema_test.go` (`TestOptInSchemaLeftToItsTaggedImport`), `cmd/ze/fleet_sample_absent_test.go` | Read `optin_schema_test.go` L1–50 & verified file presence |
| Tree, devices table, side panel live build | `test/web/fleet-estate-live.wb` | Read L1–45 (`Show the details of edge-01`, `Open device`) |
| Bulk label edit, candidate review, commit, tree regroup | `test/web/fleet-labels-commit.wb` | Read L1–48 (`Add label`, `role=core`, `/config/commit/`, tree regroups `lon -> core`) |
| Saved filter, default activation, malformed filter preservation | `test/web/fleet-saved-filter.wb` | Read L1–47 (`site:lon`, `/fleet/admin/filters/`, `nosuchfield:x`) |
| Column chooser visibility & ordering (`Device`/`State` locked) | `test/web/fleet-device-columns.wb` | Read L1–50 (`fleet-col-toggle-version`, `fleet-col-up-config`) |
| Mode switch to Fleet & cookie sign-out (`POST /logout`) | `test/web/fleet-sign-out.wb` | Read L1–27 (`Fleet` link, `Sign out` -> `/login`, session ended) |
| Unnarrowed `show fleet device inventory` & `show fleet device health` | `test/managed/fleet-device-reports-all.ci` | Read L1–11 (`le test fixture managed/fleet-device-reports-all`) |
| Zero-device `--web-only` & daemon 404 + live reload | `test/web/fleet-absent-on-device.wb`, `test/web/fleet-absent-web-only.wb`, `TestFleetServedOnlyWithDeclaredDevices` | Read `.wb` L1–17 / L1–16 and `fleet_ui_declared_test.go` L247–282 |
| `POST /fleet/action/` Push config on staged group selection | `internal/component/web/fleetui/handler_devices_test.go` (`TestPushConfigTargetsOneStagedGroup`) | Verified function at L719 (`handler_devices_test.go`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `cmd/ze/hub/service_web.go` mounts registered routes inside hub daemon; `internal/component/web/fleetui/estate/estate_test.go` (`TestEstatePartAnswersHubClock`) reads hub clock directly |
| A-2 | confirmed | `internal/test/cli/cmd_web_fleet_hub.go` and `internal/test/labconfig/fleet_hub.go` added `fleet-hub` server kind; `test/web/fleet-estate-live.wb` exercises hub + client |
| A-3 | confirmed | `test/web/fleet-estate-live.wb` & `cmd/ze/hub/fleet_ui_estate_test.go` (`TestFleetPagesFollowTheProfile`) confirm default/profile authorization |
| A-4 | confirmed | `internal/le/plugin/imports/optin_schema.go`, `optin_schema_test.go`, `cmd/ze/fleet_sample_absent_test.go`, `cmd/ze/hub/fleet_ui_bounds_test.go` (`TestTreeViewSchemaOnlyInFleetBuild`) |
| A-5 | confirmed | `cmd/ze/hub/fleet_ui_views_test.go` (`TestTreeViewCommitReachesNextPage`) and `test/web/fleet-labels-commit.wb` verify live config commit propagation without restart |
| A-6 | confirmed | `cmd/ze/hub/fleet_ui_declared_test.go`, `internal/component/web/fleetui/handler_devices_action.go`, `test/web/fleet-absent-on-device.wb`, and `test/web/fleet-absent-web-only.wb` verify 404 HTML + HTMX OOB handling |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Architecture & guide pages (`docs/architecture/fleet-interface.md`, `docs/guide/fleet-interface.md`, `docs/guide/fleet-config.md`, `docs/guide/web-interface.md`, `docs/guide/status.md`, `docs/features/fleet-management.md`, `features/fleet-management.md`) | Directly edited and cross-checked against `fleetui`, `estate`, `cmd_reports.go`, `auth.go`, `handler_portal.go`; `./le doc check templ-output` exit 0; `./le repo check` 0 errors in changed areas; `./le doc check links` 0 broken links in fleet/web docs | yes |
| Sibling spec citations after Commit B deletion | `git grep -n "spec-fleet-ui-2"` updated all 8 open sibling specs to bare closed stem (`spec-fleet-ui-2-estate-tree-and-device-tables`); `.wb` fixtures/Go comments keep bare `spec-fleet-ui-2` | yes |
| Website tied pages (`website/changes/fragments/fleet-ui-2-estate-tree-and-device-tables.md`) | Listed edited published pages under `pages:` and verified all 15 source-anchored `website/` pages accurate under `checked:` | yes |
