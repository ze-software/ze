# Fleet Interface

The fleet interface is the web interface an operator uses to see and manage
every device a hub manages. It is served by the web server under `/fleet/`.
This page describes its package, how it reads its data, the two build tags
that decide whether it is linked and whether it is served, and how `./zem`
builds and starts the fleet manager, and `./zem-demo` the same manager with
the sample estate to review the pages.

The interface was built as a prototype first: the real routes, shell and
markup, reading a sample estate. On a real hub it lists the devices the hub
declares with the inventory, the health and the last sample each one reported,
and groups them by the tree views its configuration holds. Every page that needs
another part of the data says that it is not available on this hub yet, and no
page changes a real estate yet.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| The proposed alarm defaults apply together. A missing relay grant stays visible while the device is offline. A measured alarm uses its existing threshold duration after reconnect. Causes match within one device. Thomas selected “Use all three defaults”. | Hiding a missing grant behind an offline device, adding a second threshold duration, or matching a cause across devices | plan/release/features/spec-fleet-ui-8-alarm-causes.md | 2026-11-25 |
| Thomas chose the following rule for Resource high at reconnect. “End the old occurrence. Show a new alarm only if fresh samples qualify.” | Leaving a stale resource alarm open during the new interval or transferring the old opening time to a new occurrence | plan/release/features/spec-fleet-ui-8-alarm-causes.md | 2026-11-25 |
| When a critical alarm becomes visible again after its cause clears, show its toast to an authorized viewer of the affected device. Thomas selected “Show the critical toast”. | Sending that toast outside the authorized view or silently suppressing the critical alarm's return within that view | plan/post-release/features/spec-fleet-ui-9-tasks-notifications-and-alarm-pages.md | 2026-11-25 |
| For Force complete on a staged rollout, Thomas chose “Leave unstarted devices on their prior version”. | Releasing the pending configuration to an unstarted batch when an operator force-completes a rollout | plan/post-release/features/spec-fleet-5-staged-rollout.md | 2026-11-25 |
| Thomas chose “Add the device Alarms tab”. The post-release device page offers the same authorized alarm rows as the device filter on the estate or group Alarms tab. | Restricting the Alarms tab to estates and groups in the operational fleet interface | plan/post-release/features/spec-fleet-ui-9-tasks-notifications-and-alarm-pages.md | 2026-11-25 |
| Do not build the fleet interface in ze by default; build it in zem (and zem-demo), keeping ze_fleet_ui as an opt-in build tag that can be turned on. | Listing ze_fleet_ui in feature-gates.txt or linking internal/component/web/fleetui into default shipped ze builds | ai/META-DECISIONS.md "Goal and scope" | 2026-12-07 |

## The package

`internal/component/web/fleetui` holds the whole interface: its handlers, its
templates, its styles and scripts. It imports the web package for the route
registry and for the caller of a request: its account, its address and its
authorizer. The web package never
imports it.

| File | Holds |
|------|-------|
| `source.go` | `Parts`, the set with one member per part interface |
| `source_parts.go` | The slot of each part in a build, the registration that fills it, and the join of the device facts |
| `viewer.go` | `Viewer`, who asks a request, the wrap that puts it in the request's context, and `ViewerOf`, which reads it there |
| `source_devices.go`, `source_history.go`, `source_activity.go`, `source_config.go`, `source_views.go` | The part interfaces, with their value types and bounds. `source_devices.go` holds the estate, the device facts, the views and the label edits |
| `source_events.go` | The live event subscription: `Event`, `Feed`, `Subscription` |
| `source_errors.go` | The failures a source reports, and `FailureOf`, which reads the state a page shows for one |
| `state.go` | The display state and its precedence, and the configuration, health, alarm and task states with their words and keys |
| `fact.go` | `Fact`, a value a part answers or the reason there is none, and `Shown` and `ShownNumber`, what a place of a page draws for one |
| `derive.go` | `DeviceView`: one device with everything derived from its facts, built once per request |
| `url.go`, `tabs.go` | The addresses of the interface, parsed and rendered, and the registered tabs of each kind of object |
| `filter.go` | The filter language of the tables |
| `tree.go` | The estate tree: tree views, grouping, lookup of a node by its address |
| `table.go` | Sorting, paging, and the one query function of the devices table |
| `table_part.go` | The part a filter field, a flag, a sort column or a tree level reads, and the refusal of a term or a sort whose part gave no answer |
| `summary.go` | The counts, rankings and lines a dashboard shows, and the reduction of a series to the width of a chart |
| `register.go` | The route registrations and the functions that enable them |
| `served.go` | Whether this Ze serves the interface now: the question a hub build registers, and the check around every mounted route ("Routes") |
| `register_doctor_codes.go` | The doctor event code of device facts the pages could not read |
| `register_tabs.go`, `register_devices.go` | The tabs, and the filter fields, sort columns and tree levels of the devices table |
| `pages.go` | The page registry and the fragment registry, and `PageRequest`, which every builder is handed |
| `handler_shell.go` | The page handler: an address resolved to a registered page inside the shell, and the assets handler |
| `handler_fragment.go` | The fragment handler, and the fragments of the shell's own regions |
| `handler_tree.go`, `handler_search.go` | The estate tree of the sidebar with its two fragments, and the header search |
| `handler_events.go` | The live event stream of one page, and the prototype-only step and hold routes |
| `handler_action.go` | The action registry: `MustRegisterAction`, and the handler of `POST /fleet/action/` that answers a registered action's toast |
| `registry.go` | The panic every registry of the package raises for a registration it cannot accept |
| `shell_view.go`, `shell_states.go` | The view data of the shell, the states it shows in place of a page, and the task panel it fills |
| `shell.templ`, `tree.templ`, `search.templ` | The shell (header, sidebar, main pane, side panel region), the tree, the search results |
| `assets/fleet-shell.css`, `fleet-theme.js`, `fleet.js` | The styles and the behavior of the shell |
| `icons.templ` | The icon set, the state marks and the illustrations |
| `component_*.templ`, `component_*.go` | The components and their view data, one family per file: actions, cards, donut, usage, table, missing values, side panel, pane states, toasts, tasks, terminal and diff, gallery |
| `assets/fleet-components.css`, `fleet-components.js`, `fleet-chart.js`, `fleet-terminal.js` | The styles and the behavior of the components |
| `register_dashboard_pages.go`, `handler_dashboard.go`, `handler_dashboard_cards.go`, `handler_dashboard_device.go`, `handler_chart.go`, `page_dashboard.templ`, `assets/fleet-dashboard.css` | The dashboards: the card registry, the cards of the estate and group dashboards, the cards of a device's, and the JSON of the chart cards |
| `register_devices_pages.go`, `handler_devices.go`, `handler_devices_action.go`, `page_devices.templ`, `assets/fleet-devices.css` | The devices table of the estate and of a group node, with its query row, selection, bulk actions and side panel |
| `register_device_pages.go`, `handler_device_system.go`, `handler_device_interfaces.go`, `handler_device_routing.go`, `handler_device_logs.go`, `handler_device_console.go`, `page_device.templ`, `assets/fleet-device.css` | The tabs of a device: System, Interfaces, Routing, Logs and Console, and the console route |
| `register_activity_pages.go`, `handler_tasks.go`, `handler_alarms.go`, `handler_prototype.go`, `page_activity.templ`, `assets/fleet-activity.css` | The Tasks and Alarms tabs, the task list, the alarm-kind tab registry, and the States page of the prototype |
| `register_manage_pages.go`, `handler_config.go`, `handler_rollouts.go`, `handler_audit.go`, `handler_admin.go`, `page_config.templ`, `page_rollouts.templ`, `page_admin.templ`, `assets/fleet-manage.css` | A device's Config tab, the rollouts, the audit trail and its export, and the administration pages |
| `guard_test.go`, `style_test.go`, `golden_test.go` | The markup guards, the style rule and the golden capture, run over this package |
| `golden_<family>_test.go` | The capture plan of each family's templates, which `golden_test.go` joins |
| `absent_walk_test.go`, `absent_walk_parts_test.go`, `absent_walk_places_test.go`, `absent_walk_named_test.go`, `absent_walk_judge_test.go`, `absent_walk_faults_test.go`, `export_test.go` | The registry walk: every page, tab, card and fragment over the sample source, with one part changed, left out or failing. It judges every part at every place. `walkNamedPlaces` lists the places that show each part, and one the walk does not judge for its part fails the test. A place that came from the part holds its state and no other word of the part, the state may stand in a row that took the place of the part's rows, and an alarm badge or a spinner is not drawn at all. The task panel of the shell is a kind of place of its own, so it never stands for a card "Tasks" that a page lost. A control that opens the confirm dialog is a place, which holds the state the dialog would show. `walkExemptions` holds the exceptions, each with its reason, and one nothing uses fails the test. Where a fact of another part shows in place of the state, the row lists every word of that fact, and the place is refused when it says less or more. `export_test.go` shows the walk the private registries |
| `unavailable_test.go` | What an operator reads while a part is missing or fails, where the walk does not judge it: the audit export, a task action, the paused rollouts of the Needs attention card, the counts of the snapshot, and the pages of an account the activity part refuses. Also each place of the latest-sample and the relay-grant parts, in the words of an operator, and that only a refused grant sends the probe of the Console |
| `unavailable_device_test.go` | The same for the parts behind one device: the device tabs, the console, the divergence, the configuration text, the dialog of a label edit and the event stream. Also each place of the inventory-health part, while it gives no answer and while a report lacks a value, the Software card without that part, and the explanation of a health state the hub does not know |
| `unavailable_admin_test.go` | The same for the assignment part: each place of the group and the template of a device, and the devices that use a template. Also a device known to have neither, and one nobody reported |
| `unavailable_filter_test.go` | Each filter field, flag and sort column whose part gave no answer is refused: on the table, by a bulk action and by the target of a rollout |
| `unavailable_tree_test.go` | A tree level whose part gave no answer: its one node in every place that names it, the address of one of its values, and the same addresses once the part answers |
| `<family>_test.go`, `fixture_test.go`, `fixture_source_test.go` | The tests of each page family, over a fixed test source |

The package embeds its own assets, so a build without the package carries none
of them. The shell also links the vendored htmx and uPlot the web package
serves at `/assets/`.
<!-- source: internal/component/web/fleetui/handler_shell.go -- assetsFS, fleetHandler, newAssetHandler -->
<!-- source: internal/component/web/fleetui/shell.templ -- Shell, the head block -->

The `shellPattern` portal registration sets `Mode: true`, listing **Fleet** in
every hub shell's topbar mode switch without altering the `ze-ui-mode` cookie,
and omitting it when `servedNow` returns false. The fleet header account menu
renders **Sign out** (`POST /logout`) only when `PageRequest.hasSession`
(`web.ContextHasSession(ctx)`) is true.
<!-- source: internal/component/web/fleetui/register.go -- init, portal -->
<!-- source: internal/component/web/fleetui/pages.go -- NewPageRequest, hasSession -->
<!-- source: internal/component/web/fleetui/shell_view.go -- HeaderView, headerView -->
<!-- source: internal/component/web/fleetui/shell.templ -- shellHeader -->
<!-- test: internal/component/web/fleetui/presentation_test.go TestFleetHeaderSignOutOnlyWithSession -->

## The data source seam

The fleet pages never read an estate themselves. They ask a set of parts, a
`Parts` value. Each back end of the hub registers its own part, one
registration per part, so a build can link some of them only. The routes mount
only when the estate part is registered. The page markup does not change with
whoever answers a part.

| Part | Contract |
|------|----------|
| `Parts` | The source: a struct with one member per part interface below, one part per back end of the hub. It embeds the interfaces, so a page asks the set a question and the member that declares it answers. `Devices`, `Device` and `DeviceSystem` are the exception: the set answers them itself, with the device facts joined ("The join of the device facts"). A set does not change once it is served. A nil member is a part nobody answers. Every nil part but the estate's shows as not available on each page that uses it, except the event part, without which the pages work with no live updates ("A part that is missing or fails"). Only a nil estate part is refused: the routes do not mount |
| An optional interface | Looked for on one member: `Stepper`, the script that can be stepped, on `EventPart`, and `SampleSource`, the sample marker, on `EstatePart` |
| An account | No method takes one. Where an answer belongs to an account (the saved filters, the label edits, a console command), it is the account of the request's viewer ("The viewer of a request"). The sample source reads no viewer and answers every account the same |
| A method | Takes the request's context and answers a value and an error. Its comment names the pages that ask it and the `fleet` spec expected to answer it for real |
| A slice or a map answer | Bounded by a named constant of the package, such as `DevicesMax` |
| A device-fact part | Answers its facts twice: in a batch, keyed by the device's name, and for one device. Both answer the same facts. A device the part holds nothing for is absent from the batch, and the one-device method answers the zero value, without an error. The set asks these methods, not the pages |
| An answer | The caller's own copy. Plain structs with exported fields, enums whose zero value is not a state, `time.Time` for every time |
| An implementation | Safe for concurrent use. When it cannot answer it returns an operator error and never an empty answer, because the page shows the error text as it is |
| `MustRegister<Part>`, such as `MustRegisterEstatePart` | One function per part interface, called from `init()` in the `register.go` of the package that answers the part. A nil part and a second registration of the same part panic at process start with the name of the part: each is a defect of the build's composition |
| The estate part | The one part the routes need. While it is not registered no fleet route mounts, whatever other part is, and `NewRoutes` panics on a set without it |

The owner is the spec that builds the part over the hub's own commands.

| Interface | Answers | Owner |
|-----------|---------|-------|
| `EstatePart` | The hub's clock, the estate's name, which devices exist and one device by name. For each it fills the name, the labels, whether the hub holds a secret, the connection without the relay grant, and the configuration state without the template | `fleet-ui-2` |
| `ViewsPart` | The declared tree views, and the saved filters of the viewer's account with their three writes: save one under a name, remove it, make it the default | `fleet-ui-2` |
| `LabelEditPart` | Two edits over named devices, set a label and remove a label key, each answering the devices staged and the devices skipped with the reason; the viewer's pending change count; and the dropping of the viewer's label edits of devices no longer declared | `fleet-ui-2` |
| `InventoryHealthPart` (device facts) | A device's inventory, health report and hardware | `fleet-ui-2` |
| `LatestSamplePart` (device facts) | A device's last sample. Each figure, the counts of peers and interfaces and the start time included, is a `Fact`, so a figure the sample does not carry is not reported, and a measured 0 is 0 | `fleet-ui-2` |
| `RelayGrantPart` (device facts) | Whether a device reported its relay grant, and the profile it grants. A grant nobody reported is not a refusal | `fleet-ui-4` |
| `AssignmentPart` (device facts) | A device's configuration group and template | `fleet-2` |
| `HistoryPart` | The samples of one metric for a device or a `DeviceSet` (labels, absent labels, and software version, scoped to declared devices and aligned to completed sampling slots), and how much the history holds | `fleet-ui-3` |
| `ActivityPart` | The open alarms, a device's alarm history, the tasks, one task with its per-device results | `fleet-ui-9` |
| `DeviceConfigPart` | The configuration the hub holds for a device | `fleet-2` |
| `ConfigHistoryPart` | A device's configuration versions and their text, and the audit trail | `fleet-ui-6` |
| `DivergencePart` | Both sides of a diverged device's configuration | `fleet-ui-6` |
| `RolloutPart` | The rollouts, and one with its batches and devices | `fleet-5` |
| `TemplatePart` | The configuration templates | `fleet-2` |
| `AccessPart` | The access table | `fleet-ui-6` |
| `SettingsPart` | The fleet settings | `fleet-ui-9` |
| `DeviceViewPart` | What only the device holds: its resources now and its clock, interfaces, BGP peers and summary, other adjacencies, logs, and one console command | `fleet-ui-4` |
| `EventPart` | A subscription to what changes in the estate | `fleet-ui-9` |

The sample source, `internal/component/web/fleetui/sample`, answers every part
from a fixed estate, so the interface can be judged with every part filled. The
estate package, `internal/component/web/fleetui/estate`, answers the estate part
of a real hub ("The estate of a hub"), its inventory-health and latest-sample
parts ("The reports and the samples of a hub"), its views part ("The tree views
of a hub") and its label edit part ("The label edits of a hub"). Beside it, the
`history` package answers the history part, the `activity` package the activity
part and the `settings` package the settings part. The specs of the Owner column
build the other real parts over the command dispatcher.
<!-- source: internal/component/web/fleetui/history/register.go -- init, fleetui.MustRegisterHistoryPart -->
<!-- source: internal/component/web/fleetui/activity/register.go -- init, fleetui.MustRegisterActivityPart -->
<!-- source: internal/component/web/fleetui/settings/register.go -- init, fleetui.MustRegisterSettingsPart -->
<!-- source: internal/component/web/fleetui/source.go -- Parts -->
<!-- source: internal/component/web/fleetui/source_parts.go -- partSlots, mustRegisterPart, MustRegisterEstatePart -->
<!-- source: internal/component/web/fleetui/source_parts_test.go -- TestEstatePartRequiredToMount, TestSecondPartRegistrationPanics -->
<!-- source: internal/component/web/fleetui/source_devices.go -- EstatePart, ViewsPart, LabelEditPart, InventoryHealthPart, LatestSamplePart, RelayGrantPart, AssignmentPart, Device, DevicesMax -->
<!-- source: internal/component/web/fleetui/source_history.go -- HistoryPart, Series -->
<!-- source: internal/component/web/fleetui/source_activity.go -- ActivityPart, Alarm, Task -->
<!-- source: internal/component/web/fleetui/source_config.go -- DeviceConfigPart, ConfigHistoryPart, DivergencePart, RolloutPart, TemplatePart, AccessPart, SettingsPart -->
<!-- source: internal/component/web/fleetui/source_views.go -- DeviceViewPart -->
<!-- source: internal/component/web/fleetui/source_events.go -- EventPart -->
<!-- source: internal/component/web/fleetui/sample/source.go -- estate, newEstate, Stepper, Source, New -->
<!-- source: internal/component/web/fleetui/sample/register/register.go -- init -->

### The join of the device facts

The estate part says which devices exist. Each device-fact part answers its
facts by device name, and `Parts` joins them. The page handlers and the live
event stream both read devices from the set, so they work on the same facts.

| Point | Rule |
|-------|------|
| `Devices` | The devices of the estate part, in its order. Each device-fact part is asked once, for its batch |
| `Device` | One device of the estate part, with the same facts. An unknown name is refused before a device-fact part is asked |
| `DeviceSystem` | The resources and the clock from `DeviceViewPart`, the hardware from `InventoryHealthPart`. When the device does not answer, its error is the answer |
| Ownership | The join writes every field a device-fact part owns, so a value another part left there reaches no page |
| A name outside the estate | Ignored |
| The latest-sample or the relay-grant part is absent, or answers an error | Each figure of the last sample, or the relay grant, holds the state of the part, with the error of one that failed or refused the account. `LatestSample.Reported` is false. The pages show the state ("A part that is missing or fails") |
| The inventory-health part is absent, or answers an error | Each field of the inventory, and the hardware of a system, holds the state of the part, with the error of one that failed or refused the account. `Inventory.Reported` and `HealthReported` are false. The health has no state of its own: `Inventory.unanswered` answers it for both. With no health report a connected device is Unknown, unless its configuration diverged |
| A report that lacks a value | The field reads "Not reported". The join reads an empty text and the invalid address the same way (`reportedValue`), so no page calls them a value known to be absent |
| The assignment part is absent, or answers an error | The group and the template each hold the state of the part, with the error of one that failed or refused the account |
| The group and the template of a device | `Device.Group` and `ConfigFacts.Template`, each a `Fact`. Given is the name. None is a device in no group, or one that holds its own configuration. One that nobody reported is "Not reported". The join reads an empty name as None (`assignedName`) |
| The relay grant of a device | `Connection.RelayProfile`, one `Fact`. Given is the profile the device grants. None is a device that grants no profile, and so refuses every relayed command. A grant the device did not report is "Not reported", and is never drawn as a refusal. A grant that names no profile reads "granted, with no profile name reported" |
| How an error is reported | For each of the four parts, and beside what the pages show: a warning of the log subsystem `web.fleet` and an event under `doctor-fleet-facts-unreadable`, once for each part in ten minutes. An error that refuses the account, and one of a request that was canceled, are no fault of the part and leave a debug line only |
| A reader that does not tell an unknown group from no group | The group filter reads a group nobody reported as an empty text, and is refused while the assignment part gives no answer. The group tree level puts a device whose group nobody reported among those in no group, when the part answered. While the part gives no answer, the level has one node that says so ("A tree level whose part gave no answer") |
| A count of versions | `CountByVersion`, `Versions` and `versionsBehind` read a version nobody could read as an empty text, so their callers ask first whether the inventory-health part answered (`deviceFromInventory`) |
| Questions for one System tab | One to the device and one to the inventory part about that device, beside the batches of the snapshot. So the inventory part is asked twice: in the batch and for the one device. Every section reads the one answer (`PageRequest.deviceSystem`) |
<!-- source: internal/component/web/fleetui/source_parts.go -- Parts.Devices, Parts.Device, Parts.DeviceSystem, joinedFacts, joinedReport, reportedValue, Inventory.unanswered, joinedHardware, joinedSample, joinedRelayProfile, joinedAssignment, assignedName, joinFact, partFailed -->
<!-- source: internal/component/web/fleetui/register_doctor_codes.go -- codeDoctorFleetFactsUnreadable, fleetEventCodes -->
<!-- source: internal/component/web/fleetui/register_devices.go -- registerDeviceFields, registerDeviceColumns, registerDeviceLevels, deviceVersion -->
<!-- source: internal/component/web/fleetui/summary.go -- Figures, versionsBehind -->
<!-- source: internal/component/web/fleetui/handler_device_system.go -- systemAnswer, PageRequest.deviceSystem -->
<!-- source: internal/component/web/fleetui/source_join_test.go -- TestJoinFillsDeviceFactsByName, TestJoinIgnoresNameOutsideEstate, TestAbsentHealthPartLeavesUnknown, TestDeviceFactPartErrorGivesNoFact, TestOneDeviceFailsAlone, TestOnePartErrorKeepsTheOtherFacts, TestEachPartIsAskedOncePerRequest, TestDeviceFactPartErrorRaisesOneEvent, TestRefusedOrCanceledPartRaisesNoEvent, TestDeviceSystemJoinsHardwareFromInventoryPart -->

### A part that is missing or fails

`partFact` asks the views, history, template, access, settings, activity,
rollout, config-history, device-config, divergence and device-view parts, and
`joinFact` asks the four device-fact parts through it. It
answers a `Fact`: the answer of the part, "not available" when no part is
registered, or the error the part answered. A page draws that state where the
answer would stand, with status 200, and draws the rest of itself as usual. The
state reads "Not available on this hub yet.", or the problem, the reason and the
fix of the error. Its element has the class `fleet-not-available-<part>` or
`fleet-failed-<part>`. A chart whose history part fails is the exception: its
words arrive in the chart's JSON, so no element carries `fleet-failed-history`.

| Part | Where the state stands |
|------|------------------------|
| Views | As the first entry of the tree view menu, which nobody can choose, and after the built-in views on the Tree views page. In place of the saved filters in the menu of the devices table and on the Saved filters page. After the targets of the new rollout form, which keeps "Every device" and the groups. In a line above the tree, when the address names a view that is not built in |
| Latest sample | In the CPU, Memory and Uptime cells of the devices table, and in every row of the Now section of the side panel, but for the uptime of an offline device. In the Peers, Interfaces, Memory and Storage cards of a device, in place of their content. In the uptime row of the Quick info card and of the System tab, but for an offline device, which has no uptime. In the "Peers up" figure of the Estate and Group cards, and in place of the ranking of the Busiest devices card. In each choice of that card, and in the headers of the three columns. "This device has not reported a sample yet" stands in a card only when the part answered |
| Inventory and health | In the Version cell of the devices table, in the header of that column, and in the menu of versions. In the model, serial number, software version and management address of the side panel and of the Quick info card, and in the Health section of the side panel. On the System tab, in the rows of Identity the inventory fills, in place of the Hardware and the Health sections, and in the address row of Management, which then has no link to the device's own interface. The name, the uptime and the clock stay in Identity. An offline device has no uptime and no clock to show, so its Identity section is the state alone, with no note of when a value was reported. In the explanation of Unknown on the Devices card, which then says that the hub cannot say whether the device is healthy. On the Software card, in place of the donut and its legend. In the Needs attention card, on the line "device more than one version behind", which then has no count. "Reported no hardware", "has not reported its inventory yet" and "has sent no health report yet" stand only when the part answered |
| Relay grant | In the "Relay profile granted" row of the Management section of the System tab, and of the Connection card of the devices table's side panel. In the header of the Console, beside "Profile", when the hub has the device view part. The Console stays open, because nobody said that the device refuses, and the device judges each command |
| Assignment | In the "Source" and "Group" rows of the state line of a device's Config tab, and the source then links to no template. In the "Configuration group" row of the System tab, and in the "Template" row of the Configuration card of a device's dashboard. In the Group cell of the Devices administration page and the Group row of its side panel. In the side panel of a template, in place of the devices that use it, and in the confirm dialog of its Change, in place of the count of connected devices, after a sentence that says what the hub cannot tell, with Confirm disabled. "Devices using it" comes from the template part and stays. "Its own configuration" and the "No value" dash stand only for a device the part knows to have no template or no group. When the part answered but nobody reported the template of some devices, the side panel of a template counts them beside the known ones, and the dialog gives its count as the least |
| History | In each figure and in the table of the History page. In each chart: the chart's JSON carries the words as its message, and without the part the card draws them itself and asks for no JSON |
| Template | On the Templates page, and in the side panel of a template |
| Access, settings | On the page of each |
| Activity | In place of the rows, the counts and the menu of kinds of the Alarms and the Tasks tabs and of the task list. In the Alarms card, the "Open alarms" figure, and the Alarms cell and header of the devices table. In the open alarms of a device's side panel and in the alarm history of an alarm's. In the task panel: its list and the count on each tab. In the name and the tooltip of the header's Tasks button, which then has no number. An alarm badge and a spinner are not drawn: their absence claims nothing |
| Rollout | In the Rollouts card, the table of the Rollouts tab and its count, and the page of one rollout. In the Needs attention card of the estate, on the line "rollout paused", which then has no count |
| Config history | In the history section of a device's Config tab, in the side panel of a version, and in place of a diff whose texts cannot be read. In the Recent changes card. On the audit page, in place of the rows, the counts and the export links |
| Device config | In the configuration section of a device's Config tab, in place of the text and of Edit |
| Divergence | In the banner of a diverged device on its Config tab and its dashboard, in place of the second line, in place of the difference, and in the side panel of the divergence. That the device diverged is a fact of the estate part, so the first line stays. Keep and Restore are disabled: neither side can be read |
| Device view | On the System tab, in the Resources section and in the two clock rows of Identity. In the section of the Interfaces, the Routing and the Logs tab, and in the side panel of an interface and of a peer. In place of the sub-tabs of Routing, which only the device's answers name, and of the "Following" mark of Logs. The Routing section is then the state with no heading, because its heading is the title of a sub-tab. The side panel has the name of the row and no icon, because the icon carries the row's state. Left out, in place of the terminal of the Console tab. The Hardware section comes from the inventory-health part, holds the state of that part when it gives no answer, and stays while the device view part is left out, fails or refuses the account. Only the device view part can answer that the device is offline or refuses the relay, and that state then takes the place of the hardware. Without that answer, the section of an offline device shows the hardware and says when it was reported |
| Label edit | In the confirm dialog of Add label and Remove label, in place of its detail and hiding its key/value fields, with Confirm disabled. The control carries the words and the class in `data-confirm-missing` and `data-confirm-missing-class`. While the dialog shows the words, they are its accessible description. Without the part, the pending change bar above the object header is not drawn |
| Events | Nowhere, and the page works without live updates. Left out, the page has no `data-fleet-events`, so the script opens no stream and shows no banner. A part that fails or refuses keeps the address: the stream answers with an error status, and the script shows the banner of a lost stream |

A question about one object the address names is asked with `partObject`: an
object the part does not hold is the not-found state, and not a failure of the
part. While the part is missing, nobody can say what a row of an alarm, a task or
an audit entry names, so its side panel holds the state with no title.

The Needs attention card draws the lines it can count, then one line for each
condition whose part gave no answer: the name of the condition and the whole state,
with no count and a link to the whole table. It says that nothing needs attention
only when it has no line of either kind. A group has no rollouts, so its card asks
nothing about them and says that no device waits, where that of the estate says
that no device and no rollout does.
<!-- source: internal/component/web/fleetui/summary.go -- NeedsAttention, Figures -->
<!-- source: internal/component/web/fleetui/handler_dashboard_cards.go -- dashboardAttentionCard, attentionCardView, dashboardSoftwareCard -->
<!-- source: internal/component/web/fleetui/summary_test.go -- TestAttentionCardNamesPartsNotAsked, TestEstateFiguresKeepMissingParts, TestAttentionGoodNewsOfAGroup -->
<!-- source: internal/component/web/fleetui/unavailable_device_test.go -- TestSoftwareCardWithoutInventory -->

A version is text a device reports, so it can hold a space, and a large estate can
run more versions than the 512 characters of a filter name. The line about old
software then keeps its count and links to the whole devices table. The Software
card draws no link for such a segment.
<!-- source: internal/component/web/fleetui/summary.go -- softwareBehind -->
<!-- source: internal/component/web/fleetui/filter.go -- singleTermFilter -->
<!-- source: internal/component/web/fleetui/summary_test.go -- TestNeedsAttentionOverVersionsNoFilterHolds -->

Two cards ask one part for every line they show, the Rollouts card and the Recent
changes card. They ask it with `partCard`. When that part fails, the card shows the failed
state with its retry ("Dashboards"), and not the text alone. The sections of the
Config text and of the device tabs do the same. Each question of the device view
part can fail alone, and the other sections of the tab stay. A condition of the
device, such as offline or a refused relay, is no failure of the part, and shows
the state of the device ("Failures").
The Software card shows a failed part as text, with no retry of its own: its part is
read with the devices, for the whole page.

What draws no page is refused in place of showing a state. The audit export
answers 503 with an operator error while its part is missing or fails, and never
an empty file. The event stream answers 503 too. A task action answers an error
toast, and so do a bulk action and the Start of a rollout over a refused filter. A
Keep or a Restore posted for a diverged device while the divergence part gives no
answer, or refuses the account, answers one too (`divergenceResolvable`): it says
that both sides of the divergence are needed, and nothing is done. A console
command answers a terminal entry, and without the device view part nothing is sent
to the device.
<!-- source: internal/component/web/fleetui/source_parts.go -- missingPart, joinFact -->
<!-- source: internal/component/web/fleetui/handler_dashboard_device.go -- dashboardSampleNote -->
<!-- source: internal/component/web/fleetui/summary.go -- figuresIn -->
<!-- source: internal/component/web/fleetui/derive.go -- Connection.relayRefused, Connection.relayProfileShown -->
<!-- source: internal/component/web/fleetui/unavailable_test.go -- TestLatestSampleMissing, TestRelayGrantNotReported -->
<!-- source: internal/component/web/fleetui/register_device_pages.go -- askDevice, sectionWithout, deviceCannotAnswer -->
<!-- source: internal/component/web/fleetui/handler_config.go -- configTextFragment, divergenceFragment, divergenceMissingView, configPanel -->
<!-- source: internal/component/web/fleetui/handler_device_console.go -- consoleContent, consoleEntry -->
<!-- source: internal/component/web/fleetui/handler_events.go -- eventStream.ServeHTTP -->
<!-- source: internal/component/web/fleetui/assets/fleet-components.js -- openConfirm -->
<!-- source: internal/component/web/fleetui/unavailable_device_test.go -- TestDeviceTabsWithoutDeviceView, TestInventoryHealthMissing, TestInventoryHealthNotReported, TestMissingDeviceViewLeavesNoHalfAnswer, TestRoutingKeepsItsSectionsWhenOneQuestionFails, TestDivergedDeviceWithoutDivergence, TestConfigTabWithoutDeviceConfig, TestLabelEditDialogWithoutPart, TestUnknownHealthStateIsExplained -->
<!-- source: internal/component/web/fleetui/unavailable_admin_test.go -- TestAssignmentMissing, TestAssignmentKnown, TestTemplatePanelCountsWhatIsKnown -->
<!-- source: internal/component/web/fleetui/handler_admin.go -- templateUse, templateUseOf -->

A test over a row holds no state: it would read a fact nobody answered as empty
or 0, so `version:!1.4.2` would match every device. Each filter field, flag and
sort column of the devices table therefore names, where it is registered, the
part it reads, and a registration that names none panics:

| Part | Fields and flags | Sort columns |
|------|------------------|--------------|
| Inventory-health | `version`, `model` | `version` |
| Latest-sample | `cpu`, `memory`, `uptime` | the same |
| Assignment | `group` | none |
| Activity | `has:alarm`, `has:task` | `alarms` |

The others are refused for no part. They read the estate part, without which there
is no row, and `state` reads the health too: while nobody can read it, a connected
device that has not diverged is Unknown. The filter agrees with that word, so
`state:healthy` matches none of these devices and `state:!degraded` matches all of
them, though some may be degraded. A term or a sort
whose part gave no answer is refused before any row is tested, negated or not,
alone or among other terms. The refusal names the term and the part and says to
remove the term. For a part that failed or refused the account it holds the error
of the part too. The table, the bulk actions, the Save control, and the target,
the preview and the Start of a rollout all refuse. The Needs attention card counts
its device lines with the same parse, and builds no filter over a part that gave
no answer.

The state is read from the first device of the scope, because a part is asked once
for all of them. In a scope with no device nothing is refused: no row can match by
mistake. A part that answered refuses nothing, though it reported nothing of some
device: a negated term then matches that device.

A control that would lead to such a refusal shows the state of the part where the
operator would use it:

| Control | While its part gives no answer |
|---------|--------------------------------|
| The header of a sort column of the devices table | The label, then the dash a cell of the column shows, with the words of the state as its tooltip and for a screen reader. It is no link |
| The menu of versions | The words of the state in place of the versions. "Any version" stays, because it removes the term |
| The choices of the Busiest devices card | Each has its label, then the same dash. None is a link, because each metric is a figure of the last sample |
| The title of the Busiest devices card | Links to the devices table with no sort |
| The legend of the Software card | The words of the state in place of the donut and its legend. The title links to the devices table with no filter |
| The line "device more than one version behind" of the Needs attention card | Its name and the words of the state. It links to the devices table with no filter |

One control still leads to a refusal. An entry of the saved filters whose filter
reads the part stays a link, because its name comes from the views part, and the
table then says what was refused.
<!-- source: internal/component/web/fleetui/table_part.go -- rowPart, rowPart.missingIn, termPartRefused, sortPartRefused -->
<!-- source: internal/component/web/fleetui/table.go -- deviceFilterOver, sortOver, ColumnSet.missing, ColumnSet.answered -->
<!-- source: internal/component/web/fleetui/handler_devices.go -- devicesHeaders, devicesVersionMenu, devicesSavedMenu -->
<!-- source: internal/component/web/fleetui/handler_dashboard_cards.go -- busiestCardView, busiestHref -->
<!-- source: internal/component/web/fleetui/unavailable_filter_test.go -- TestAbsentPartFilterAndSortRefused, TestAbsentPartControlsShowTheState, TestAlarmsHeaderFollowsTheAlarms, TestDivergenceResolutionNeedsBothSides -->
<!-- source: internal/component/web/fleetui/register_devices.go -- deviceFromInventory, deviceFromSamples, deviceFromAssignments, deviceFromAlarms, deviceFromTasks -->

#### A tree level whose part gave no answer

A tree level names the part it reads too, and a registration that names none
panics: `version` reads the inventory-health part, and `group` the assignment
part. `state` and every level over a label read the estate part, so they always
have their nodes: while nobody can read the health, a connected device that has
not diverged stands under Unknown. While the part of a level gives no answer, the
level has one node with every device its parent holds, and the levels below it go
on:

| Place | What it shows |
|-------|---------------|
| The address of the node | The key with no value, `/fleet/group/version/dashboard/`. It is the address of the devices that lack the key once the part answers, because each request decides. The browser keeps the expanded row under the same key |
| The row of the tree, the object header, the breadcrumb of the node and of each device under it | The key, then a dash that holds the state: "version" and the dash. So two such levels stay apart. "(no version)" stands only when the part answered |
| The title of the browser tab, and the names a screen reader says: the Actions menu, the tab row, the control that expands the tree row | The key and the state in words: "version, not available on this hub yet", or "version, " and the error of a part that failed or refused the account |
| The tag of the Group card | The key and the state. "(none)" stands only when the part answered |
| The new rollout form | No group. The list of targets ends with "Groups by version:" and the state |
| The devices table of the node, its bulk actions, and its other tabs | Every device: the node does hold them all |

An address with a value, such as `/fleet/group/version=1.4.2/devices/`, answers
200 with the title of the level and its tabs. Nobody knows the members, so
`GroupDevices` answers none and an error of its own (`groupUntoldError`). Each tab
shows the state in place of its content, with a link to the same tab of the node. A
bulk action and the Save control answer an error toast, and nothing is done. No row
of the tree is selected. A path that the other levels rule out is still not found,
and so are the rows under it (`tree-branch`).

The address of the node means every device while the part gives no answer, and the
devices that lack the key once it does. So "every match" of its table can change its
meaning between the page and the action. The bulk form posts the key of each level
nobody could tell when the table was drawn, in the field `untold`. The action
refuses every match when the levels nobody can tell now are others
(`devicesGroupAsDrawn`), in both directions, and also when a form does not say. The
toast gives the reason and says to reload the page. Rows ticked by name are acted on
as usual.

An estate with no device has no row to read a state from. Its tree has no node
and says that no device is declared, and a group address is not found, which is
true whatever became of the part.
<!-- source: internal/component/web/fleetui/tree.go -- TreeLevel.missing, BuildTree, GroupDevices, groupUntoldIn, groupUntoldError, untoldKeysIn -->
<!-- source: internal/component/web/fleetui/handler_devices_action.go -- devicesGroupAsDrawn -->
<!-- source: internal/component/web/fleetui/fact.go -- Shown.named, Shown.Words -->
<!-- source: internal/component/web/fleetui/shell_view.go -- groupTitle, groupCrumbs -->
<!-- source: internal/component/web/fleetui/shell_states.go -- groupUntoldHeroView -->
<!-- source: internal/component/web/fleetui/handler_dashboard_cards.go -- groupCardView -->
<!-- source: internal/component/web/fleetui/handler_rollouts.go -- rolloutTargets -->
<!-- source: internal/component/web/fleetui/unavailable_tree_test.go -- TestAbsentLevelTitleCrumbAndCard, TestAbsentLevelValueAddress, TestAbsentLevelValueBulkAction, TestAbsentLevelEveryMatchAsDrawn, TestTwoAbsentLevelsEveryMatchAsDrawn, TestTwoAbsentLevelsStayApart, TestAbsentLevelComesBack, TestAbsentLevelRolloutTargets, TestStateLevelIsNeverAbsent, TestAbsentLevelOfAnEmptyEstate -->

An address can name a declared tree view while the views part is missing or
fails. Nobody can then say whether the hub has that view, so the page answers
200 under the default view, a line above the tree shows the state of the part
(`TreeRowsView.Missing`), and the links of the page keep the name.
<!-- source: internal/component/web/fleetui/source_parts.go -- partFact, partObject, partCard -->
<!-- source: internal/component/web/fleetui/source_errors.go -- partNotAvailable -->
<!-- source: internal/component/web/fleetui/shell_view.go -- headerTasksView -->
<!-- source: internal/component/web/fleetui/handler_dashboard_cards.go -- dashboardAttentionCard, alarmsCardView -->
<!-- source: internal/component/web/fleetui/unavailable_test.go -- TestReadSnapshotMarksAbsentActivity, TestAbsentPartOffThePages, TestAttentionCardSaysMissingRollouts -->
<!-- source: internal/component/web/fleetui/tree.templ -- treeViewOptions, treeRows -->
<!-- source: internal/component/web/fleetui/handler_chart.go -- dashboardChartCard -->
<!-- source: internal/component/web/fleetui/fact.go -- Fact.missing -->
<!-- source: internal/component/web/fleetui/pages.go -- ReadSnapshot, NewPageRequest -->
<!-- source: internal/component/web/fleetui/source_parts_test.go -- TestReadSnapshotBuiltinViewsWithoutViewsPart -->
<!-- source: internal/component/web/fleetui/rollout_form_test.go -- TestRolloutFormWithoutViews -->

### The viewer of a request

A part is registered once and serves every account, so it holds no account and
no dispatcher. The wrap around every fleet route (`withViewer`) puts a `Viewer`
in the context of each request, and a part reads it with `ViewerOf(ctx)`.

| Point | Rule |
|-------|------|
| What it holds | The caller of the request: account, remote address, and the authorizer of the session, or the hub's own when the session has none. Beside it, the web dispatcher bound to that caller, the hub's editor manager, and the reader of the accepted configuration |
| `Dispatch(ctx, line)` | Runs one command as the viewer. It takes no identity, so a part cannot run a command as another account. A command the account's profile denies answers an operator error that names the command and wraps `ErrUnauthorized`. "When a part refuses the account" below says what the request then answers. Without a dispatcher, as under `NewRoutes`, it answers an operator error |
| `AcceptedConfig()` | The configuration Ze runs, read again at each call, so an event stream that stays open sees a commit too. It answers nil when Ze runs none, and under `NewRoutes`. The tree is whole: it holds secrets, and the account's profile does not narrow it. So a part answers only the settings it is for, and never changes the tree. The hub fills the reader where it starts the web server (`RouteDeps.AcceptedConfig`) |
| `MayEdit(permission)` | Whether the account may run one `config` permission, such as `config set`, on the hub's configuration. It is the web editor's own rule (`web.CallerMayEdit`), so with no authorization configured it allows, as the editor does. A change of a candidate never reaches the dispatcher, so a part asks here before it uses the editor manager |
| No viewer in the context | `ViewerOf` answers an operator error wrapping `ErrUnauthorized`, which the part returns in place of an answer |
| A request with no account | Refused with 403 on every route, the assets included, before a handler runs. It gets no viewer |
| The event stream | Keeps the viewer of the request that opened it until it ends, and reads the members of a group again as that viewer. It does not check the login or the rights again while it is open. It sends region names only, and each fragment the page then fetches is a request of its own, with its own login check and viewer |

When a part refuses the account, the answer depends on what asked it:

| What asked the refused part | Answer |
|-----------------------------|--------|
| The snapshot, for the estate | 403, for a page, a fragment and an action |
| The content of a page, for any part not named in the rows below | 403, with the unauthorized state in the content region |
| The audit export, and the opening of the event stream | 403 |
| `partFact`, for the views, history, template, access, settings, activity, rollout, config-history, device-config, divergence and device-view parts | 200, with the words of the refusal where the answer would stand |
| A task action, for the activity part, and a Keep or a Restore, for the divergence part | 200, with the refusal as an error toast |
| The join, for the inventory-health, the latest-sample, the relay-grant or the assignment part | 200, with the words of the refusal in each place of that part |
| A fragment or the side panel | The unauthorized state in the region. The fragment answers 200, and the panel leaves the status of its page alone |
| A Console command | 200, with the refusal as the terminal entry |
<!-- source: internal/component/web/fleetui/handler_shell.go -- refusalStatus -->
<!-- source: internal/component/web/fleetui/source_parts_test.go -- TestRefusedPartAnswersThePage -->
<!-- source: internal/component/web/fleetui/unavailable_test.go -- TestRefusedActivityPartAnswersThePage -->
<!-- source: internal/component/web/fleetui/viewer.go -- Viewer, ViewerOf, newViewer, withViewer -->
<!-- source: internal/component/web/rbac.go -- CallerFromRequest, authorizerForRequest -->
<!-- source: internal/component/web/fleetui/viewer_test.go -- TestPartWithoutViewerRefuses, TestOnePartServesTwoAccounts, TestRequestRefusedToTheViewer, TestEventStreamRefusedToTheViewer -->

### The estate of a hub

`internal/component/web/fleetui/estate` answers the estate part over two
commands of the hub, run as the viewer. So the account's authorization profile
decides which devices a page shows. The package reads the JSON of the commands
as any client does, and shares no type with them.

| Question | Answer |
|----------|--------|
| `Now` | The clock of the hub's process |
| `Estate` | The host name of the machine the hub runs on. One that is blank or cannot be read is an operator error |
| `Devices` | `show fleet devices`, without the rows marked `removed`. The labels are ordered by key |
| `Device` | `show fleet device \| limit name <name>`. When the hub refuses it, the part reads the device list. A name that is not in the list is an unknown device. In every other case the hub's own refusal stands |
| Whether the hub holds a secret | Always yes, because the hub refuses a configuration that declares a device without one |
| When a disconnected device was last seen | The later of `last-seen` and `connected-since`. The hub writes `last-seen` when a connection ends, so a hub that stopped without ending its connections left only the start of the last one |
| The version the device runs | `running-version`: what the device last presented on a fetch or acknowledged as applied. `device-version` is not read, because it is what the device ran before its last fetch |
| Whether the hub can read its record of the device | `unreadable`. The row is served, and `Device.RecordUnreadable` is set. The pages then write "Record unreadable", or a sentence that names `ze show doctor`, where they would say that the device never connected or never fetched. A fact the hub does hold is still shown |

An answer the part cannot read in full is an operator error, and never a shorter
list, an empty estate or a 0:

| What happens | What a page answers |
|--------------|---------------------|
| The profile denies `show fleet devices` | 403, which names the command |
| The hub refuses the command, or no device registry runs | 503, in the hub's own words |
| A row lacks a key the part reads, or holds a state, a time or an address it cannot read | 503, which names the command, the device when the row holds its name, and what is wrong with the row |
| More than `DevicesMax` declared devices | 503. The hub accepts no more than that (`ManagedClientsMax`), and a test keeps the two bounds equal |
| More than 4,096 devices with a row in `show fleet sample latest`, or more than 16 MiB of answer | The devices stay, and every place of the latest-sample part shows the hub's refusal ("A part that is missing or fails"). Among the devices the viewer may read, the hub counts the declared ones and the removed ones whose history it still holds, so a hub that declares fewer than `DevicesMax` devices can pass the bound |

A hub that declares no device serves no fleet page ("Routes"), so its estate is
not asked.
<!-- source: internal/component/managed/hub/managed_history.go -- QueryLatest, HistoryQueryMaxRows, HistoryLatestMaxBytes -->
<!-- source: internal/component/web/fleetui/estate/estate.go -- Part, declaredDevices, declaredDevice, unknownOrRefused, run -->
<!-- source: internal/component/web/fleetui/estate/row.go -- deviceRow, missingKey, device, connection, config -->
<!-- source: internal/component/web/fleetui/derive.go -- recorded, neverSeen, configStatus -->
<!-- source: internal/component/web/fleetui/record_unreadable_test.go -- TestUnreadableRecordIsNotNever, TestUnreadableRecordKeepsWhatTheHubHolds -->
<!-- source: internal/component/web/fleetui/estate/register.go -- init -->
<!-- source: internal/component/managed/cmd_devices.go -- fleetDeviceRow, handleFleetDevices, handleFleetDevice -->
<!-- source: cmd/ze/hub/managed_server.go -- startManagedServer -->
<!-- source: internal/component/web/fleetui/estate/estate_test.go -- TestEstatePartMapsRowsToDevices, TestEstatePartDispatchErrorIsOperatorError, TestEstatePartLastSeenAfterHubCrash -->
<!-- source: cmd/ze/hub/fleet_ui_estate_test.go -- TestFleetPagesListTheDevicesOfTheHub, TestFleetPagesFollowTheProfile, TestFleetPagesWithoutARegistry -->
<!-- source: cmd/ze/hub/fleet_ui_bounds_test.go -- TestFleetDevicesMaxAgreesWithManagedClientsMax -->

### The reports and the samples of a hub

The estate package also answers the inventory-health and the latest-sample parts.
Each runs commands of the hub as the viewer, as the estate part does:

| Part | Every device | One device |
|------|--------------|------------|
| Inventory and health | `show fleet device inventory` and `show fleet device health`, joined by name | The same two with `\| limit name <name>` |
| Latest sample | `show fleet sample latest` | The same with `\| limit device <name>` |

| Fact | Rule |
|------|------|
| A device that reported nothing | Absent from the answer, so every page says that it reported nothing. A row marked `removed`, or not `declared`, is left out too |
| A disconnected device | Keeps the last report and the last sample the hub holds. No page reads them as values of now ("A last sample that is not of now") |
| The hardware | One item for each kind the device could read: processor, memory, network interface, storage. No command carries a kernel, a build or a management address, so those read "Not reported" |
| The health | Every component of the report, in its order, up to `HealthComponentsMax` (128), the bound of a report the hub accepts |
| When a sample was measured | `received-at`, on the hub's clock. The clock of the device is not read |
| When the device started | `received-at` minus the uptime. The uptime is that of the device's host, not of its Ze. A sample older than the present connection does not say it, because the device may have rebooted since |
| A figure the sample lacks | Not reported, and never 0. A first sample has no CPU use and no traffic, and a device without BGP has no peer count. A measured 0 is a value |
| A figure that is no measurement | A negative or an impossibly large one is not reported, so one device cannot hide the others. More peers up than configured gives no count of the others, and a total of 0 gives no percentage |
| Interfaces | A sample counts physical interfaces only. A link from a count carries `has:physical`, so the table lists the rows that were counted |
| What is administratively down | Never given, because no sample counts it apart. The other counts then say that they include it |

A command that the profile denies, that the hub refuses, or whose answer cannot be
read in full is the error of the whole part. Each place of the part then shows the
refusal ("A part that is missing or fails"), and the devices and the other parts
stay. It never reads as an empty estate, nor as devices that reported nothing.
One part answers the inventory and the health, so when the profile denies one of
the two commands, the places of both name the denied command.
<!-- source: internal/component/web/fleetui/estate/facts.go -- factQuestion, requireKeys -->
<!-- source: internal/component/web/fleetui/estate/reports.go -- reportsPart, allReports, reportsOf, joinReports -->
<!-- source: internal/component/web/fleetui/estate/samples.go -- samplesPart, sampleRow, measured -->
<!-- source: internal/component/managed/cmd_reports.go -- fleetDeviceInventoryRow, fleetDeviceHealthRow -->
<!-- source: internal/component/web/fleetui/estate/facts_test.go -- TestInventoryHealthPartMapsReports, TestLatestSamplePartMapsSamples, TestDeviceFactPartsRefuse, TestOneDeniedReportShownOnPages, TestPartialSampleShownOnPages -->
<!-- source: cmd/ze/hub/fleet_ui_estate_test.go -- TestFleetPagesShowWhatADeviceReported -->

#### A last sample that is not of now

The hub keeps the last sample of a device that disconnects, and that of a connected
device that stops sampling. An old figure must not read as a current one:

| Place | A disconnected device | A connected device that stopped sampling |
|-------|-----------------------|------------------------------------------|
| "Peers up" of the estate and of a group, and the Busiest devices card | Left out, so "Covers N of M devices" counts it among the M alone | Counted with its last figures |
| The CPU and Memory cells, the `cpu` and `memory` filters and the sorts of the devices table | It has no use now, as it has no uptime (`DeviceView.useNow`): the cell holds the "No value" dash, no term matches it in either direction, and a sort keeps it beside the unknown ones. A figure the sample lacks still reads "Not reported" | Its last figures |
| The Now card of the side panel | Its last figures, under the note of the System tab (`reportedNote`), and the time of the sample | Its last figures, and the time of the sample |
| The Health card of the side panel | Its last report, under the same note | Its last report |
| The live cards of its dashboard | The offline state ("Dashboards") | Its last figures |
| The uptime, everywhere | The "No value" dash | Counted from the start time of the last sample. While that sample is older than the present connection, "Not reported" (`Device.startedAt`) |

The "Last sample" row of the Now card gives the age and the time of `LatestSample.At`,
which is when the hub received the sample. For a device that sent none it reads "Not
reported", and there is no note.
<!-- source: internal/component/web/fleetui/derive.go -- useNow, startedAt, deviceUptime, uptimeShown -->
<!-- source: internal/component/web/fleetui/summary.go -- Figures, Busiest -->
<!-- source: internal/component/web/fleetui/register_devices.go -- deviceCPU, deviceMemory -->
<!-- source: internal/component/web/fleetui/handler_devices.go -- devicesCells, devicesNowRows, devicesHealthRows, devicesNoteRow -->
<!-- source: internal/component/web/fleetui/register_device_pages.go -- reportedNote -->
<!-- source: internal/component/web/fleetui/kept_sample_test.go -- TestOfflineDeviceNotInFiguresOfNow, TestOfflineDeviceHasNoUseNow, TestSidePanelSaysHowOldTheValuesAre, TestUptimeFromBeforeTheConnectionNotReported -->

### The tree views of a hub

The estate package also answers the views part. The tree views come from the
hub's configuration:

```
bus {
    hub {
        tree-view customer {
            title "Customer, then site";
            level [ customer site ];
        }
    }
}
```

| Point | Rule |
|-------|------|
| The module | `ze-fleet-ui-conf`, in `internal/component/web/fleetui/yang`, adds the list to `bus hub` by `augment`. Only a build with `ze_fleet_ui` links it ("The two build tags"), so any other Ze refuses `tree-view` as an unknown key |
| The bounds | At most 32 views, each with 1 to 8 levels and a title. The module carries them, so a commit, a reload and `ze config validate` refuse the same text. They equal `TreeViewsMax` and `TreeLevelsMax`, which a test checks |
| A level | A label key, or `version`, `state` or `group`, which read the device. A key no device carries is accepted |
| When a commit shows | On the next request. The part reads the accepted configuration through the viewer, and no apply step holds a copy |
| The order | The views stand in the menu as the configuration lists them, after the built-in ones. To move one is a change of the configuration |
| The name of a built-in view | The declared view replaces the built-in one, in its place in the menu (`treeViewsWith`) |
| A Ze that runs no configuration | The part answers an operator error, never an empty list |
| The saved filters | Stored per authenticated account in `statestore` under `meta/fleet/saved-filters/{account}` (`KeyFleetSavedFilters`, versioned JSON, bounded by `SavedFiltersMax`). `ViewsPart` lists, saves, removes, and marks one filter as the default; that default applies on fresh estate Devices requests unless `?q=` is supplied explicitly. The views of the tree are not affected |
<!-- source: internal/component/web/fleetui/yang/ze-fleet-ui-conf.yang -- tree-view -->
<!-- source: internal/component/web/fleetui/estate/views.go -- viewsPart, declaredTreeViews, ViewsPart.SavedFilters, ViewsPart.SaveFilter, ViewsPart.RemoveFilter, ViewsPart.SetDefaultFilter -->
<!-- source: internal/component/web/fleetui/estate/views_test.go -- TestTreeViewsOfTheConfiguration, TestTreeViewsWithoutConfiguration, TestSavedFiltersRoundTripAndAccountIsolation, TestSavedFiltersMaxBound, TestSavedFiltersStoreErrorsAndCorruption -->
<!-- source: cmd/ze/hub/fleet_ui_bounds_test.go -- TestTreeViewSchemaOnlyInFleetBuild, TestTreeViewBounds -->
<!-- source: cmd/ze/hub/fleet_ui_views_test.go -- TestTreeViewCommitReachesNextPage -->

### The label edits of a hub

The estate package also answers the label edit part. A label is a setting of a
client entry, `bus hub server <server> client <device> label <key> value <value>`.
So an edit goes into the viewer's own candidate, the one the web editor changes,
and the editor's commit applies it. **Add label** and **Remove label** are drawn
for viewers whose profile allows `config set` and `config delete` respectively,
and **Add device** in the estate header is drawn only when `config set` is
allowed; confirmed posts collect the key (and value for additions) in the dialog
and stage via `LabelEditPart`. While changes are pending, the shell draws the
pending change bar with **Review and commit**, which invokes
`DropUndeclaredLabelEdits` (recording `config-discard` in the audit log for any
dropped devices) and redirects to `/config/commit/`.

| Question | Permission | Answer |
|----------|------------|--------|
| `SetLabel` | `config set` | The devices staged, and the devices skipped with the reason |
| `RemoveLabel` | `config delete` | The same |
| `PendingChanges` | `config commit` | Every pending change of the viewer, those that are no label edit included. It opens the viewer's editor first, so changes stored before a restart are counted. An editor that cannot open, or a saved draft that cannot be read, is an error and never 0 |
| `DropUndeclaredLabelEdits` | `config commit`, and `config discard` when there is something to drop | The devices whose label edits were dropped |

A viewer without the permission gets an operator error that wraps
`ErrUnauthorized`, and no editor is opened for him.

Every server block that declares a device must give it the same labels, so an edit
is staged on each of them, an entry that is deactivated included: once it is
activated again, it must agree with the others. An edit never creates a client
entry. These devices are skipped:

| Device | Why |
|--------|-----|
| Not in the viewer's own `show fleet devices` | It is no longer declared, or his profile hides it |
| Already as asked, or without the label to remove | There is nothing to stage |
| With the label deactivated, for a new value | The device does not have the label, and a set would leave it deactivated. The reason says to activate it first. A removal is staged |
| With 32 labels, for a new one | The configuration holds no more, and the commit would be refused |
| That his pending changes remove | The label would go with it |
| That a server block declares since his pending changes started | His candidate lacks that entry. With nothing pending, the edit first takes in what others committed, so nothing is skipped for this |

The edits of all the devices are staged together. When a value is wrong or the
editor refuses one edit, nothing is staged on any device.

A device can leave the configuration while a label edit for it is pending. A
commit in an editor asks about a colleague's pending edit first, and a forced one
takes that edit away with a notice. A commit through the API (REST, gRPC, gNMI)
and an uploaded configuration ask nobody, so the edit stays pending.
`DropUndeclaredLabelEdits` looks at each client entry that has a pending label
edit and is not in the committed configuration. A deactivated entry is in it, so
its label edits stay, although the running configuration lacks the entry:

| The viewer's other pending changes | What it does |
|------------------------------------|--------------|
| One creates, copies, renames or changes that entry, or something around it | Keeps everything. He is adding that device, and the commit judges the entry whole |
| None is about that entry | Drops the label edits and names the device |

A commit made without this step is refused whole. The changed or the new label is
a conflict, and a forced commit is refused because the entry would have no secret.
<!-- source: internal/component/web/fleetui/estate/labels.go -- labelsPart, stageLabels, planLabels, entriesToEdit, labelOf, dropUndeclared -->
<!-- source: internal/component/web/editor_candidate.go -- EditCandidate, PendingCount, DropPending, candidateView -->
<!-- source: internal/component/cli/editor_delta.go -- CommitDelta -->
<!-- source: internal/component/web/fleetui/handler_devices_action.go -- devicesLabelToast, labelReviewActionAnswer, devicesNoLabelPosted, devicesPushConfigToast -->
<!-- source: internal/component/web/fleetui/handler_devices_test.go -- TestBulkActionsHiddenWithoutRight, TestDevicesLabelEditStagesAndUpdatesPendingBar, TestLabelReviewDropsUndeclaredAndAudits, TestPushConfigTargetsOneStagedGroup, TestDevicesTableHasNoRemoveAction -->
<!-- source: internal/component/web/fleetui/presentation_test.go -- TestAddDeviceHiddenWithoutRight -->
<!-- source: internal/component/web/fleetui/estate/labels_test.go -- TestLabelEditStagesEveryBlock, TestLabelEditSkipsRemovedDevice, TestLabelEditRefusedForReadOnly, TestDeactivatedClientStaysDeclared, TestDeactivatedLabelIsSaidSo, TestReviewDropsEditsOfRemovedDevices, TestDirectCommitOfRemovedDeviceLabelRefused -->

### Push config and staged groups

`EstatePart` exposes `StagedGroups` (groups with an active `bus hub group <name>
rollout` block in accepted config, returning `ErrStagedRolloutsUnsupported` when
the schema lacks `bus/hub/group/rollout`) and `GroupHasHiddenDevices` (true iff
exact-case `group` holds both visible and viewer-hidden declared devices, never
leaking groups where the viewer sees zero devices). `Push config` is hidden when
`request fleet rollout prepare` exists in the command tree and the viewer lacks
that right, omits confirmation, validates that every selected device belongs to
one exact-case staged group, and redirects to `/fleet/estate/rollouts/?sub=new&q=group%3A<name>&selected=<N>`
with `selected` bounded to `1..DevicesMax`. There is no `estate-remove` bulk action.
<!-- source: internal/component/web/fleetui/estate/staged.go -- Part.StagedGroups, Part.GroupHasHiddenDevices, stagedRolloutsUnsupported -->
<!-- source: internal/component/web/fleetui/handler_rollouts.go -- singleGroupTarget, rolloutMatchedViews, rolloutGroupTargetWords -->
<!-- source: internal/component/web/fleetui/estate/estate_test.go -- TestEstatePartAnswersStagedGroups -->

### The sample source

The sample source answers every part from a fixed estate of 44 devices, so
every page can be opened and judged. `New(clock)` makes one and registers
nothing, and its `Parts` method answers the set the pages take. A tool can serve
it beside any other source: le records the pages from it
(`./le site fleet-demo render`). The sub-package `sample/register` holds only
the `init()` that registers one `New(time.Now)` as every part, and the hub's
sample-tagged import names that sub-package.

| Part | Rule |
|------|------|
| Tables | The estate is written as tables, one file per concern: the devices and their faults, the alarms and the tasks, the rollouts and the audit trail, the configuration texts and the administration answers, what a device answers through the relay, the console's commands |
| Clock | Every time in a table is an age, measured back from the moment the source was made, so "last seen" and a chart range read the same whenever the build is started |
| Alarms | Twelve open: four critical (one component down, three devices offline), five warnings, three informational. The sample hub opens the offline alarm five minutes after a device was last seen (its `Settings`) |
| History | Generated per request from a fixed seed, so every start draws the same charts. It goes back `historyRetention` (one week), and one series holds at most `historyPointsMax` points, at an interval of 30 seconds, 5 minutes or 30 minutes chosen by the period asked |
| Accounts and writes | Every account gets the same answers, the three saved filters included: "Needs attention", "London edge", and "Behind on software", which keeps the devices that do not run the newest release of the estate. A write of a saved filter and a label edit are refused with an operator error, because the sample stores nothing, so nothing is ever pending |
| Timed script | The first subscription starts a script that applies one step every five seconds (`scriptPeriod`): a device goes offline and comes back, with its offline alarm; a memory alarm opens and clears; a task records its results, ends, and a new one starts. Each step publishes the event of what it changed |
| Stepped script | `Stepper` (`Step`, `Hold`) takes the script from the timer for good: a step is applied only when asked, which the prototype-only routes and a browser test do |
| Held start | `ze.web.fleet.sample.held=true` makes the registration hold the script before the parts are registered, so before any page subscribes: the estate changes only when Step is pressed, and the first Step is the script's first step. The key is registered by `sample/register`, so only a build with the `ze_fleet_ui_sample` tag knows it. It is env-only, by the debug-instrumentation exception of `ai/rules/config.md`: a review build has no operator, and a YANG leaf would put the switch in every build's schema. A value that is no boolean leaves the script timed and is reported by `ze doctor` (`doctor-env-invalid-value`) |

The only state that changes is the script's, and every list it grows is cut
to a bound, so the source stays the same size however long the build runs.
<!-- source: internal/component/web/fleetui/sample/source.go -- estate, newEstate, Stepper, Source, New -->
<!-- source: internal/component/web/fleetui/sample/register/register.go -- scriptHeldKey, newSource, holdWhenAsked -->
<!-- source: internal/component/web/fleetui/sample/estate.go -- deviceRows, factsByDevice, filterWriteRefused, labelEditRefused -->
<!-- source: internal/component/web/fleetui/sample/history.go -- historyRetention, historyPointsMax -->
<!-- source: internal/component/web/fleetui/sample/script.go -- scriptPeriod, scriptSteps -->
<!-- source: internal/component/web/fleetui/sample/activity.go -- alarmRows, alarmsAt -->
<!-- source: internal/component/web/fleetui/sample/config.go -- offlineAlarmDelay, settings -->

### A source answers facts, the package derives

A source answers facts only: devices with their labels, connection,
configuration state, health components, inventory and last sample; alarms;
tasks; rollouts; audit entries; configuration text; what a device answers.
Everything a page shows beyond a fact is computed in the fleet package by pure
functions, so the real source has only facts to supply, and a device is in the
same state in the tree, in every table, on every card and in its own header.

The history part (`HistoryPart`) is the one exception. `DeviceSeries` and
`SetSeries` answer a `Series` of periods (`Bucket`), each with its average and,
where there is one, its maximum. A period of a set also counts the devices that
reported for the whole period, for a part of it, and not at all. A week of
samples of a large estate is too much to send to a page, so the hub's store
reduces it before the part answers. Only the sample source calls `Reduce`.

| Derived | Function | From |
|---------|----------|------|
| The display state | `DeviceDisplayState` | Connection, configuration state, health components. Precedence: offline, diverged, down, degraded, then healthy or unknown |
| One view per device | `DeriveDevices` | Devices, open alarms, tasks and the hub's clock: the state, the open alarm count, the active task count, the uptime since the start time in the last sample of the present connection, how long ago the device was seen. The alarms and the tasks are `Fact`s, and so are the two counts |
| The tree | `BuildTree`, `Tree.Find`, `GroupDevices`, `FilterTree` | The views and a tree view |
| A page of the devices table | `QueryDevices` | The views, a filter, a sort and a page. It is the one function a handler calls, so a hub that filters, sorts and pages on its side replaces it alone |
| Counts and lines of a dashboard | `CountByState`, `CountByConfig`, `CountByVersion`, `Figures`, `NeedsAttention`, `Busiest`, `TopAlarms` | The views, the alarms, the rollouts |
| A series of the sample source, as wide as its chart | `Reduce` | The generated points, a period and a point budget. A period with no sample stays a gap, and each point keeps the average and the maximum. The sample source then counts the devices of each period itself |

No function reads the wall clock. The source answers the hub's clock (`Now`),
and every age and chart period is computed against it.

A count on a card and the rows behind its link cannot differ: a count is taken
on the value the filter field reads, and each device line of the Needs
attention card is counted by applying the filter its link carries.
<!-- source: internal/component/web/fleetui/state.go -- DeviceDisplayState, DisplayState.Severity -->
<!-- source: internal/component/web/fleetui/derive.go -- DeriveDevices, DeviceView -->
<!-- source: internal/component/web/fleetui/table.go -- QueryDevices, Paginate, ColumnSet.Sort -->
<!-- source: internal/component/web/fleetui/summary.go -- NeedsAttention, Reduce, CountByVersion -->
<!-- source: internal/component/web/fleetui/history/history.go -- Part.DeviceSeries, Part.SetSeries -->
<!-- source: internal/component/web/fleetui/sample/history.go -- deviceSeries, setSeries -->

### Live events

`Subscribe` answers a `Subscription`, which only a `Feed` makes. A source
holds one `Feed` and publishes typed events into it: a device changed, an
alarm opened or cleared, a task was created, progressed or ended, the registry
changed. An event names what changed and carries no data, so a page fetches
again what the event made stale.

| Rule | Detail |
|------|--------|
| Goroutines | None. `Publish` runs on the publisher's goroutine and never blocks |
| Buffer | `EventBufferSize` events per subscription. A subscription with no room left is ended and marked as having fallen behind, so the page fetches every live fragment again when it subscribes anew |
| Limit | `bus hub live-streams` sets the hub's subscription cap (0..64, `EventSubscriptionsMax` = 64 by default; 0 turns streams off) and at most `EventAccountSubscriptionsMax` (16) streams per account. One more is refused with `ErrStreamsFull`, and the page works without live updates |
| Ownership | The feed creates each subscription's channel and is the only one that closes it, once: when the subscriber calls `Close`, when it falls behind, or when the feed is closed. A subscriber calls `Close` when it stops reading; a source that stops closes its feed |
<!-- source: internal/component/web/fleetui/source_events.go -- Feed, Subscription, EventKind -->

### Failures

A source that cannot answer returns an operator error. Where a page shows a
state for the reason (not found, device offline, relay refused, not supported
by the device, no answer in time, unauthorized), the operator error wraps the
matching error of `source_errors.go`, and `FailureOf` reads the state back.
Every question of `DeviceViewPart` can fail on its own, so a page shows the
state in that section and keeps its others.
<!-- source: internal/component/web/fleetui/source_errors.go -- FailureOf, ErrDeviceOffline, DeviceUnknownError -->

## Addresses, filters, trees and tables

| Part | Rule |
|------|------|
| Address | `ParseAddress` reads a page address into an `Address` (kind of object, group path, device, tab, view) and `Address.String` renders it. `/fleet/` is the estate dashboard. A group segment is `key=value`, each escaped once, and a segment with no `=` is the node of the devices that lack the key. An address that names no page wraps `ErrAddressUnknown` |
| Fragment | `/fleet/fragment/<name>/<page path>`, read by `ParseFragment`. It carries the page it belongs to with its view, and `item` for a fragment a page holds several of or that takes one argument. "Fragments" lists the ones the shell registers |
| Tabs | A registered set per kind of object (`MustRegisterTab`, `Tabs`). The parser accepts only a registered tab, so a page family adds a tab from its own register file |
| View parameters | `q`, `sort`, `page`, `size`, `id`, `range`, `view`, `sub`. `sub` names a sub-view of the page, which the page judges: a device tab's sub-tab, the opened divergence diff (`sub=divergence`), the new-rollout form (`sub=new`). A page size other than 25, 50 or 100 is 50; a page below one is one; a chart range other than `hour`, `day` or `week` is `day`; an absent tree view is `site-role`. A default is left out of a rendered address |
| Filter | `FilterSchema` holds the grammar of one table: bare word, `field:value`, `field:a,b`, `field:!value`, `field:>n`, `field:<n`, `label:key=value`, a label key in use as a field, `has:<flag>`, terms ANDed. Fields and flags are registered. A filter is at most 512 characters and 32 terms. A refusal wraps `ErrFilterRefused` and names the term, with the list of the fields or the part that gave no answer. `SetFilterTerm` writes the choice of an assisted menu into the filter text, and answers false, writing nothing, for a field or value the grammar cannot carry (empty, holding a space or comma, or opening with `!`, `>` or `<`), so a menu offers no item for it and a link that would name it is not drawn |
| Tree | A tree view is an ordered list of level keys. A key is a label key, unless a tree level is registered under it (`version`, `state`, `group`), which reads a field of the device. Built-in views: `site-role`, `role`, `version`, `state`. At most eight levels |
| Sort | `ColumnSet` holds the sortable columns of one table, registered. The sort is stable; `sort=-column` is descending; an unknown column, or one whose part gave no answer, wraps `ErrSortRefused`. The state column sorts by severity: down, offline, diverged, degraded, unknown, healthy |
| Page | `Paginate` clamps the page to the last one and answers the figures "first to last of total" |

The task state the fleet specs spell "Cancelled" is `Canceled` in the code and
on the page, because the repository uses US spelling.
<!-- source: internal/component/web/fleetui/url.go -- ParseAddress, Address.String, ParseFragment, ParseViewParams -->
<!-- source: internal/component/web/fleetui/tabs.go -- MustRegisterTab, Tabs -->
<!-- source: internal/component/web/fleetui/filter.go -- FilterSchema.Parse, SetFilterTerm -->
<!-- source: internal/component/web/fleetui/tree.go -- BuildTree, ResolveTreeView, MustRegisterTreeLevel -->
<!-- source: internal/component/web/fleetui/register_devices.go -- registerDeviceFields, registerDeviceColumns, registerDeviceLevels -->

## Components

Every page is assembled from one set of components. Each is a templ component
taking one named view struct, which a page handler fills from the data
layer's answers: words, numbers, addresses and small enums. No component reads
a source, and no Go file builds markup.

| Family | Components | View data |
|--------|------------|-----------|
| Marks | `Icon`, `StatusMark`, `StatusWord`, `StateMark`, `StateWord`, `ObjectIcon`, `Illustration` | `Status`, `Tone`, `ObjectIconView` |
| Actions | `NavLink`, `ActionLink`, `ActionButton`, `PrimaryButton`, `IconButton`, `Menu`, `DotsMenu`, `Tag`, `CopyButton` | `ActionView`, `MenuView`, `ConfirmView`, `TagView`, `CopyView` |
| Cards | `CardGrid`, `Card`, `Figure`, `FigureList`, `FiguresCard`, `ChartCard`, `QuickInfo`, `Callout` | `CardView`, `FigureView`, `ChartCardView`, `QuickInfoView`, `CalloutView` |
| Counts | `Donut`, `DonutCard`, `StackedBar`, `UsageBar`, `UsageMini`, `UsageGroup` | `DonutView`, `DonutSegmentView`, `UsageBarView`, `UsageGroupView` |
| Tables | `TableSection`, `QueryRow`, `TableActions`, `SelectionRow`, `Table`, `Cell`, `Pager` | `TableSectionView`, `QueryRowView`, `BulkView`, `TableView`, `RowView`, `CellView`, `PagerView` |
| Side panel | `PanelContent`, `KeyValueList` | `PanelView`, `PanelCardView`, `ValueView` |
| Pane states | `StateHero`, `Skeleton`, `StaleBanner`, `GoodNews` | `StateHeroView`, `HeroKind`, `SkeletonView` |
| Overlays | `ToastArea`, `Toast`, `ToastOOB`, `ConfirmPreview`, `TaskPanel`, `TaskList`, `TaskRow`, `AlarmList` | `ToastView`, `TaskPanelView`, `TaskRowView`, `AlarmListView` |
| Console and diff | `Terminal`, `TerminalEntry`, `Diff` | `TerminalView`, `TerminalEntryView`, `DiffView` |
| Gallery | `ComponentGallery` | `GalleryView`, from `NewGalleryView` |

| Rule | How a component keeps it |
|------|--------------------------|
| A state is never colour alone | A `Status` is a `Tone` and a word. The tone chooses one round mark, drawn beside the word. `DisplayStatus`, `HealthStatus`, `ConfigStatus`, `AlarmStatus` and `TaskStatus` answer the status of each state |
| No style attribute | A donut is SVG whose arcs `DonutArcs` computes as dash lengths. A bar's width is one of the classes `fleet-w-0` to `fleet-w-100`, which `StackedShares` and `Percent` feed |
| An unknown value is not zero | A view takes a `Shown` for a text and a `ShownNumber` for the figure of a usage bar or a donut segment, and each says why a value is missing. A dash titled "No value" stands for a value known to be absent. A value nobody reported reads "Not reported". A value whose part is absent on this hub, or failed, shows that state and names the part in a class. `cellText`, in `component_unavailable.templ`, is the one component that draws them: in words where the place has room, elsewhere as a dash whose tooltip holds the words. A usage bar with no figure has no fill. A donut draws its ring from the counts that are given, and the legend line of a missing one shows its state with no link. The total is a value of its own, which the page fills: a total can be known while one of its parts is not reported |
| A sample that arrived without a figure | The place of that figure reads "Not reported" and draws no bar, and every figure the sample carries is shown. This holds for the CPU, memory, storage, load and traffic figures, for the counts of peers and interfaces, for the start time, from which the uptime of a connected device is counted, and for `Resources`, which the Resources section of the System tab shows. No number filter matches the device on a missing figure, a sort keeps its row beside the others without the figure, and a ranking leaves it out. A measured 0 is shown as 0 |
| A last sample without its peer or interface counts | The Peers or Interfaces card of a sample that carries none of its three counts reads "Not reported" and never says that the device has none: a device that runs no BGP carries no peer count, and one that runs BGP with no peer carries counts of 0. With some of the counts, each missing one is a dash titled "Not reported", with no link and no arc, and the total is known when both the up and the down count are. Without the administratively-down count, the down count includes those peers or interfaces: its row says so, and its link opens them too |
| "Peers up" over several devices | It counts the connected devices whose sample carries both the established and the down count, and reads "Not reported" when none does, or shows the state of the latest-sample part when that gave no answer. An information mark, whose words are a tooltip and are given to a screen reader, says how many devices the figure covers when that is not all of them, and that administratively-down peers are not reported apart when a covered device does not count them. When neither holds there is no mark |
| A page's own text says so | A handler wraps its own words, a fact of the estate part and a value of an answered table in `Own`. It takes a text, not a `Fact`, and the methods of a `Fact` answer its value only together with whether it is given. The handlers share the package of `fact.go`, so they can name the private fields, and no check stops them: they ask the methods |
| Every view has an address | A link is a `NavLink`: a real link whose address htmx loads into `#fleet-content` and pushes. A sort, a page, a filter and an opened row are addresses the page handler renders with `ViewParams.Query` |
| Behavior is attached by data attributes | `fleet-components.js` delegates from the document: row selection with shift ranges, the bulk count, menus, copy controls, the page size select, toasts and the confirm dialog |
| A destructive action is confirmed | A control carrying a `ConfirmView` opens the one confirm dialog that `ToastArea` draws. A destructive action is confirmed by typing the target's name or the count |
| A toast arrives with an answer | A handler adds `ToastOOB` to an htmx answer. Informational and success toasts leave after six seconds; warnings and errors stay. Four show, the rest are counted |
| A chart reads its colours when drawn | `fleet-chart.js` fetches the JSON its card names, whose shape the head of that file states, and draws it with uPlot. A null value is a gap. The shell redraws every chart by dispatching the document event `fleet:theme` |
| The console appends fragments | `fleet-terminal.js` posts a command and appends the `TerminalEntry` fragment the handler answers. A refusal closes the input |

The gallery draws every component in every state from fixed data. It is the
states page of the prototype, and `TestComponentGalleryDrawsEveryComponent`
looks in it for the root class of each component.
<!-- source: internal/component/web/fleetui/component_view.go -- Tone, Status, DisplayStatus, ActionView, Percent, RelativeTime -->
<!-- source: internal/component/web/fleetui/fact.go -- Fact, Given, None, Shown, Own, ShownNumber, Number -->
<!-- source: internal/component/web/fleetui/component_unavailable.templ -- cellText -->
<!-- source: internal/component/web/fleetui/source_devices.go -- LatestSample -->
<!-- source: internal/component/web/fleetui/sampled_test.go -- TestFactZeroValueIsNotReported, TestFirstTickSampleNotReported, TestMissingStartTimeNotReported, TestNoBGPSampleNotReported, TestAdminDownNotReported, TestResourcesNotReported -->
<!-- source: internal/component/web/fleetui/handler_dashboard_device.go -- sampleCounts, dashboardPeersCard, dashboardInterfacesCard -->
<!-- source: internal/component/web/fleetui/handler_dashboard_cards.go -- peersUpFigure -->
<!-- source: internal/component/web/fleetui/absent_walk_test.go -- walkExemptions, TestEveryAbsentPartRendersNotAvailable -->
<!-- source: internal/component/web/fleetui/icons.templ -- Icon, IconNames, StatusWord, ObjectIcon -->
<!-- source: internal/component/web/fleetui/component_action.templ -- NavLink, actionControl, Menu -->
<!-- source: internal/component/web/fleetui/component_donut.go -- DonutArcs, StackedShares, UsageTone -->
<!-- source: internal/component/web/fleetui/component_table.go -- TableSectionView, CellView, PagerRange -->
<!-- source: internal/component/web/fleetui/component_toast.templ -- ToastArea, ToastOOB, confirmDialog -->
<!-- source: internal/component/web/fleetui/component_gallery.go -- NewGalleryView -->
<!-- source: internal/component/web/fleetui/assets/fleet-components.js -- refresh, openConfirm, arrangeToasts -->
<!-- source: internal/component/web/fleetui/assets/fleet-chart.js -- the JSON shape, draw -->
<!-- source: internal/component/web/fleetui/assets/fleet-terminal.js -- run, appendAnswer -->
<!-- source: internal/component/web/fleetui/component_gallery_test.go -- TestComponentGalleryDrawsEveryComponent -->

## The shell and its pages

Every fleet page is the same shell around one page. The shell knows no page:
a page family registers each of its pages, and the shell resolves an address
to the registered one.

| Part | Contract |
|------|----------|
| `MustRegisterPage(Page)` | Called from `init()` in the register file of the family that owns the page. A `Page` names its kind of object and its tab, and holds `Content`, the builder of the tab's content. `SidePanel` builds the details of the row the address names in `id`, and is called only while it names one. `Primary` and `Actions` answer the object header's primary action and the entries of its Actions menu, which the object's tree row shows too. `Static` marks a page whose content holds state the browser owns, such as a terminal: a live event then leaves it alone |
| `PageBuilder` | `func(ctx, *PageRequest) (templ.Component, error)`. It answers a component, or the data layer's operator error |
| `PageRequest` | The address with its view parameters, the data source (`Source`, a `*Parts`), the account name, and the `Snapshot`: the estate, the hub's clock, one `DeviceView` per device, the open alarms, the tasks, the declared tree views, and the four device-fact batch-part statuses (`InventoryHealth`, `LatestSample`, `RelayGrant`, `Assignment`), each a `Fact` that holds the state of its part when the part gave no answer (even when the estate holds no device), read once for the request. `NewPageRequest` builds one |
| A tab with no registered page | Renders the "not built yet" state. The shell is complete on its own |
| A builder that fails | The content region shows the state `FailureOf` names, in the operator error's own words: its problem is the sentence, its reason the second sentence, its fix the line the operator can copy. Not found answers 404, unauthorized 403, a failure with no state of its own 500; a state that is an operating condition of a device (offline, relay refused, not supported, no answer in time) answers 200, because the page rendered |
| A request the data layer refuses before there is anything to show | The answer is the operator error as text, under the status of `refusalStatus`: not found 404, unauthorized 403, anything else 503, and never a success status. It holds for the snapshot of a page, a fragment or an action, the entries of the audit export, and the scope, the subscription and the step of the event stream |
| An address that names nothing | An unknown device, a group no device is in, and an address that names no page each answer 404 with the not-found state inside the shell, so the tree and the header stay. A tree view the hub does not have answers 400 with the list of views, and the tree is drawn under the default view. While the declared views cannot be read, it answers 200 ("A part that is missing or fails"). So does a group whose members nobody can tell, because the part of its level gave no answer |

The shell reads its view data from named structs (`ShellView`, `HeaderView`,
`SidebarView`, `TreePaneView`, `TreeRowView`, `MainView`, `ObjectHeaderView`,
`SidePanelView`). A view holds words, addresses, counts and small enums only:
the typed-data guard refuses a field whose type another package declares, so a
time is turned into its words before it reaches a view.

A link inside the shell is a real link that htmx follows: it asks for the
page's address, swaps the answer into the content region and pushes the
address. The page handler answers such a request (`HX-Request`, with the
request type `partial`) with the content region, then the regions that follow
the page (the object header with the breadcrumb and the tab row, the tree, the
tree view selector, the administration list, the side panel) as out-of-band
swaps. A navigation that stays on its object, where only the tab, the sort,
the page, the filter or the range differs, cannot change the tree rows or the
administration list, so they are left out: htmx names the page the request
leaves in `HX-Current-URL`, and the handler keeps the sidebar when that page
shows the same estate, group node or device under the same tree view
(`keepsSidebar`). The administration is never kept, since its list marks the
page in hand, and a request that names no page it leaves gets every region.
Any other request, the one that restores a page from history included, gets
the whole shell. Either way the address reproduces the view.

The eye of a table row and the side panel's close control are `PanelLink`s.
Each is a real link to the page with the row in `id`, or without it to close,
so a reload or a shared link opens the whole page with the panel open. With
the script, a control of the page in hand asks for the `side-panel` fragment
of that address, replaces the side panel region with it alone and pushes the
page's address: opening a row sends neither the table nor the regions around
it. An eye whose address is another page's, as in the header's task panel or
the component gallery, navigates there instead (`panelLink` compares the
address with the page the answer draws). The region carries
`data-fleet-address`, the address it was drawn for, and `data-fleet-row`, the
row it shows; after a swap the script copies the address to the content
region, so the fragments the page fetches next name the row, and moves the
selected band and the eye's current mark to that row (`followPanel`). The
table's own links keep the view they were drawn with until the content is
drawn again, by a navigation or a live event.

Every such answer carries the content region, and the region says where the
page is: `data-fleet-path` is the path the browser asked for, without its
query, `data-fleet-address` the same address with its query,
`data-fleet-base` the fleet prefix, `data-fleet-fragments` the fragment
prefix, and `data-fleet-events` the live event stream when the page has one.
The script reads the page in hand there and never from the browser's
location, so a page plays wherever it is shown, inside a recording's frame
included. It changes page only through htmx: a script that opens an address,
as the tree view selector does, asks for it into the content region and
pushes it, or replaces it for the remembered tree view at load, the way a
link does. No script assigns the location, and the live interface needs no
full reload. Going back and forward is htmx's: it restores the page, and the
script reads the restored region.
<!-- source: internal/component/web/fleetui/pages.go -- MustRegisterPage, Page, PageRequest, NewPageRequest, ReadSnapshot -->
<!-- source: internal/component/web/fleetui/handler_shell.go -- fleetHandler.ServeHTTP, shellView, resolvePage, sidePanelOf, describeObject, refusalStatus, failureStatus, asksPart, keepsSidebar, panelLink -->
<!-- source: internal/component/web/fleetui/shell.templ -- contentRegion, fragmentBase -->
<!-- source: internal/component/web/fleetui/assets/fleet.js -- pageAttribute, fragmentURL, navigate, followPanel -->
<!-- source: internal/component/web/fleetui/component_action.templ -- PanelLink, PanelLinkView -->
<!-- source: internal/component/web/fleetui/shell_states.go -- failureHeroView, notBuiltHeroView -->
<!-- source: internal/component/web/fleetui/shell.templ -- Shell, pageUpdate -->

### The tree

The sidebar's tree is built for every page from the request's snapshot, with
`BuildTree`, under the tree view of the address.

| Rule | Detail |
|------|--------|
| Rows | The estate, then one row per group node, then the devices. A group row shows connected over total, in the warning colour when a device below is not healthy; a device row shows its state mark and its open alarms; a spinner replaces the mark while a task targets the row |
| Loading | Rows down to the second level are drawn. The children of a deeper row are left out and load from the `tree-branch` fragment when the row is first expanded, with skeleton rows meanwhile. When the second level has more than `treeEagerRowsMax` (200) rows, it loads on expansion too |
| Range rows | A row with more than `treeBranchRowsMax` (100) rows under it, as one role of a large estate has, holds them in range rows, "dev-0100 to dev-0199", which load on expansion as any deep row does. A range row shows connected over total and links to the devices table of its node. The one that holds the selected row is drawn open |
| Live update | The script names the rows the operator opened in the request of the `tree` fragment, as `open`, once per row key, at most `treeOpenKeysMax` (64). The one answer draws them open with their rows, at most `treeOpenRowsMax` (1,000) in all. A row past either bound comes back closed: the script puts the rows it had in its place and loads it on its own |
| Selection | The server draws the rows on the way to the selected row expanded, and marks it. The script scrolls it into view |
| Expansion | The rows the operator opened or closed are kept in the browser session, per tree view, and applied again after every load. A row that leads to the selected row stays open |
| Filter | The filter box asks the `tree` fragment for the tree narrowed by its text, a quarter of a second after the last key. A filter draws everything it keeps, expanded, when it keeps at most `treeEagerRowsMax` devices. One that keeps more leaves its rows closed, and the rows that load on expansion hold what the filter keeps. The `/` key focuses the box |
| Keyboard | Up and down move, right expands, left collapses, enter opens |
| Tree view | The selector's entries are the address in hand under each view. The choice is in the address and remembered per browser: an address that names no view opens under the view chosen last |
<!-- source: internal/component/web/fleetui/handler_tree.go -- treeBuild, treeRowsView, treeFragment, treeBranchFragment -->
<!-- source: internal/component/web/fleetui/tree.templ -- treePane, treeRows, treeRow -->

### Fragments

A fragment is the inside of one region, fetched on its own:
`/fleet/fragment/<name>/<page path>`, with the page's view parameters and, for
a fragment that takes one argument, `item`. `MustRegisterFragment(name,
build)` registers one from a register file; the shell registers its own the
same way. A fragment whose builder fails answers the matching state under
status 200, so the region shows it. An `item` longer than a filter may be is refused.

| Fragment | Answers | `item` |
|----------|---------|--------|
| `tree` | The tree | The filter text |
| `tree-branch` | The rows under one tree row | The row's key |
| `object` | The object header, the breadcrumb and the tab row | - |
| `content` | The tab's content | - |
| `panel` | The side panel's content | - |
| `side-panel` | The side panel region, whole: open on the row `id` names, its sentence with no row, hidden for a page with no panel | - |
| `tasks` | The task panel, whole | The tab to show it on; empty for the closed panel |
| `header` | The Tasks button with its count and its failed dot | - |
| `notifications` | Notification toast batch and next cursor from the hub event feed | The client's last notification cursor |
| `task-results` | One task row's per-device results loaded on demand, paginated by cursor | `<task-id>[ <cursor>]` |
| `search` | The devices, then the pages, matching typed text, at most ten | The text |
| `dashboard-card` | One card of a dashboard | The card's name |
| `dashboard-chart` | The JSON of one chart card, answered as `application/json` | The chart's key |
| `device-identity`, `device-hardware`, `device-resources`, `device-health`, `device-labels`, `device-management` | One section of a device's System tab | - |
| `device-interfaces`, `device-routing`, `device-logs` | The section of the Interfaces, Routing and Logs tabs | - |
| `device-tool` | The toast of a related tool run from a row: nothing runs | `<tool>/<target>` |
| `config-state`, `config-text`, `config-history`, `config-divergence` | One section of a device's Config tab | - |
| `rollout-preview` | The preview of the new rollout form | The batch size, as a percentage |
| `toast-demo` | One toast of the States page | The level's key |
<!-- source: internal/component/web/fleetui/handler_fragment.go -- registerShellFragments, fleetHandler.serveFragment -->
<!-- source: internal/component/web/fleetui/pages.go -- MustRegisterFragment, FragmentLink -->
<!-- source: internal/component/web/fleetui/handler_search.go -- searchView -->

A fragment answers markup, or JSON when its builder answers `fragmentJSON`.
<!-- source: internal/component/web/fleetui/handler_fragment.go -- fragmentJSON, jsonData -->
<!-- source: internal/component/web/fleetui/handler_shell.go -- renderAnswer -->

### The live event stream

`GET /fleet/events?scope=<page path>` is a server-sent stream for one open
page. It carries no data of the estate. Each event is named `stale` and lists
the regions of the page that are stale, among `tree`, `content`, `tasks`,
`header`, and `notifications`, and the script fetches again the fragment of every element marked
with that region (`data-fleet-region`, `data-fleet-name`), unless that
element holds what the operator is doing in the browser: then its refresh
waits (Hold, below).

| Rule | Detail |
|------|--------|
| Scope | The content region is stale for a change of a device the page shows: every device for the estate, the task list and the administration; the devices of the node for a group; the device itself for a device. Each live event is filtered against the viewer's readable devices and hub-scope authorization (`streamGuard.filterEvent`), so hidden devices mark nothing stale outside a group whose members cannot be resolved. An event can merge a change of the hub with changes of devices: a viewer who may not read the whole hub gets the part about the devices he may read. The members of a group are read again after any event, at most once a second: a device outside it may have joined, and a page that fetched its content again may show the state of a part that stopped answering. The stream of a group whose members nobody can tell opens with no member, and the content is stale once the hub starts or stops being able to tell them. The tree, the task panel and the header show the whole estate on every page, so a device change always names the tree, and a task event names every region |
| Coalescing | Events are collected and written once a second, so a burst is one event per stale region per second |
| Bounds | One subscription per stream, whose buffer the feed bounds (`EventBufferSize`). The feed serves at most `LiveStreamsMax` streams (configured via `bus hub live-streams`, 0..64, default 64) and at most 16 per account (`EventAccountSubscriptionsMax`); one more answers 503 with the feed's operator error, and the page works without live updates. `ze_web_fleet_streams_open` tracks currently open streams and `ze_web_fleet_render_failures_total` counts render failures |
| Ending | The stream ends when the browser leaves, when a write does not complete in ten seconds, when the caller's session or `login-service` authorization no longer holds (`streamGuard.loginValid`), when local authorization no longer allows the page (`streamGuard.tick`), after fifteen minutes (`streamMaxAge`), and when the feed ends the subscription. On feed termination or 15-minute expiry, it first names every region, so the page fetches them again and subscribes anew |
| Goroutines | None. The stream runs on the goroutine of its request |
| Loss | The script shows a banner with the time the updates stopped, tries again after one second and then twice as long each time, up to thirty seconds and eight attempts, and fetches every region once when the stream is back |
| Open | While the page's stream is open the root element carries `data-fleet-stream="open"`; closing the stream removes it. The hub subscribes the stream before it answers, so from then on every event reaches the page, and a browser test waits for the attribute, never for a time, before it steps the estate |
| Stepping | `POST /fleet/prototype/step` advances a scripted source by one event and answers the kind of the event and the device it is about. `POST /fleet/prototype/hold` stops the source from advancing its script on its own and changes nothing else; there is no route that resumes it, because `Hold` is for good. Both are mounted only when the registered source implements `Stepper`, which only the sample source does, so a browser test decides when the estate changes. Asked by htmx they answer a line for the control's target and an informational toast out of band |
| Refusal | A scope that names no page answers 400. A scope that cannot be built and a subscription the source refuses never answer a success status, because an EventSource reads any success as a stream: a group no device is in answers 404, a profile that may not read the devices 403, and a data layer that could not answer 503 (`refusalStatus`). The page then works without live updates |
| Hold | An element whose refresh would discard browser state waits instead: a field the operator is in, a field they changed (a ticked row, typed text, a changed choice, but not a box of the Columns menu, whose choice the browser keeps and the script applies after each swap), an open menu, which the operator is about to choose from, or an open dialog, which holds every region and the task panel. Each waiting element is fetched once, when what held it is gone, which the script checks after a focus change, a change, a click, a reset, a dialog close, a swap and an answered request. An element a navigation removed is dropped, since the page that replaced it is current |
| `data-fleet-held` | While any refresh waits, the root element carries `data-fleet-held="true"`; when none waits it is removed. A browser test waits for it, never for a time, to know a refresh is held |
| Paused mark | While the root carries `data-fleet-held`, the main pane shows, below where the lost stream banner appears, the mark "Live updates are paused while you edit" (`#fleet-held`), styled by `fleet-shell.css` with no `style` attribute, so a held page never looks live. Its Apply now fetches every waiting element at once, discarding what they held; the task panel still waits for an open dialog |
| Bulk done | An action carried out on the rows its form posted answers the header `X-Fleet-Selection-Done: true` (`ToastView.SelectionDone`). The script unticks that form's rows, which releases the refresh they held. A refusal, an action with no row and a filter save answer no header, so the rows stay ticked for the operator to try again |
| Back-forward | A page the browser restores from its back-forward cache runs no script again, and `pagehide` closed its stream: on `pageshow` the script opens the stream again and fetches every region once, as after any lost stream |
| Header controls | Over a source whose event part is a `Stepper`, the header carries Step and Hold beside the "Sample data" tag (`headerScript`, ids `fleet-proto-step` and `fleet-proto-hold`), so the owner can move the estate one event at a time from any page while reviewing it. Each is a button of its own form, posting to its route with `hx-swap="none"`: the page swaps nothing, the toast lands out of band, and the event reaches every region through the page's stream. Over any other source the header draws no control, because the routes are not mounted |
<!-- source: internal/component/web/fleetui/handler_live_notifications.go -- notificationsFragment -->
<!-- source: internal/component/web/fleetui/handler_events.go -- eventStream.ServeHTTP, eventStream.run, eventScope.stale, eventScope.settle, streamGuard.loginValid, streamGuard.tick, streamGuard.filterEvent, Stepper, newStepHandler, newHoldHandler -->
<!-- source: internal/component/web/fleetui/metrics.go -- enterFleetStream, countFleetRenderFailure -->
<!-- source: internal/component/web/fleetui/settings/source.go -- LiveStreamsMax -->
<!-- source: internal/component/web/fleetui/assets/fleet.js -- openStream, closeStream, streamFailed, refreshRegion, refreshElement, holdsState, hold, markHeld, releaseHeld, applyHeld, HELD, STREAM_OPEN, start (pageshow) -->
<!-- source: internal/component/web/fleetui/shell.templ -- heldBanner -->
<!-- source: internal/component/web/fleetui/handler_action.go -- actionSelectionDoneHeader, actionHandler.ServeHTTP -->
<!-- source: internal/component/web/fleetui/handler_devices_action.go -- devicesActionToast -->
<!-- source: internal/component/web/fleetui/assets/fleet-components.js -- clearDoneSelection -->
<!-- source: internal/component/web/fleetui/shell_view.go -- HeaderScriptView, headerScriptView -->
<!-- source: internal/component/web/fleetui/shell.templ -- headerScript -->

### Scripts and styles of the shell

The content security policy allows no inline script, no `style` attribute and
no event attribute, so behavior reaches the scripts through ids and
`data-fleet-*` attributes, and every listener is delegated from the document.

| File | Holds |
|------|-------|
| `fleet-theme.js` | Applies, before the first paint, the theme stored in the browser setting `ze-theme`, which the other web modes write, and the side panel pin stored in `ze-fleet-panel-pinned`, as the class `fleet-panel-pinned` on the document. The server renders the unpinned form, the default: with no row open the panel region is not drawn, and an opened row lies over the right edge of the content; pinned, it stands beside the content with its placeholder sentence. It is the one script loaded without `defer` |
| `fleet.js` | The shell: the theme switch; the sidebar's collapse, pin, two tabs and width; the tree's expansion, lazy branches, filter and keyboard; the side panel pin; the header search; the event stream client and the region refresh |
| `fleet-shell.css` | The theme variables under the names and with the values the web stylesheet uses, in a dark default and a light theme; the spacing, sidebar and chart variables; the surface variables; the regions, the tree, the object header, the breadcrumb and the tab row; the one responsive form below 60rem |

The sidebar's width is the custom property `--fleet-sidebar-width`, which the
script sets on the root element through the object model, clamped to 12rem to
28rem, by dragging the handle or with the arrow keys on it. Where a browser
refuses that, the script falls back to three widths chosen by a class. The
width, both pins and the collapsed state are browser settings, not part of an
address.

The surface variables carry the relationship between the page and what lies
on it. In the dark theme the page is `--bg-primary`, a card and the sidebar
are `--bg-secondary`, and the header is `--bg-inset`. In the light theme the
page is `--bg-secondary`, a card and the sidebar are `--bg-primary`, and the
header is `--bg-secondary` with a line under it.

Two rules hold for every fleet stylesheet, and `TestFleetStylesUseVariablesOnly`
enforces them over every sheet under `assets/`. A color is written as a
literal only as the value of a custom property, and only in `fleet-shell.css`.
A gap, which is the value of `gap`, `margin` and `padding` in every form, is
`0`, `auto` or one of the six spacing variables. A size is not a gap: widths,
heights, offsets, border widths, radii and font sizes are free.
<!-- source: internal/component/web/fleetui/assets/fleet-theme.js -- the ze-theme read -->
<!-- source: internal/component/web/fleetui/assets/fleet.js -- applyWidth, applyTreeState, start -->
<!-- source: internal/component/web/fleetui/assets/fleet-shell.css -- the :root and [data-theme="light"] blocks -->
<!-- source: internal/component/web/fleetui/style_test.go -- TestFleetStylesUseVariablesOnly, styleFindings -->

## The pages

Five page families register the pages, each from its own register file, with
its own stylesheet. A section of a page that can fail on its own is a fragment
of its own, drawn with the page and fetched again alone.

### Dashboards

A dashboard is an ordered list of registered cards, each with its width
(`dashboardCard`: name, title, span, live, builder, registered with
`mustRegisterDashboardCard`). The estate, a group node and a device each have
one. Every card is drawn in place and is also the `dashboard-card` fragment,
so a card whose source fails shows the failed state with a retry that asks
for that card alone, and every other card renders.

| Rule | Detail |
|------|--------|
| Live cards | A card marked live shows what a device reports now. On the dashboard of an offline device a live card shows the offline state in its place and asks the device nothing. That state is the `dashboard-card` fragment `offline`, answered while the device is offline |
| Range | The range selector writes `range` (`hour`, `day`, `week`) into the address, and every chart card reads it |
| Charts | A chart card names the `dashboard-chart` fragment, which answers JSON: the already-reduced series of at most `dashboardChartBudget` (300) points, each the average, optional maximum, and set coverage (`whole`, `part`, `missing`), `null` for a period with no sample, which the script draws as a gap. Set chart cards carry an information mark explaining set limits (and non-Linux `uptime` behavior on **Devices reporting**, which initializes its legend with `of N declared`). Group nodes under a `state`, `group`, or missing-`version` level (or a level whose part is absent) show why the hub cannot chart them and send no query. A busy hub refusal (`ErrHistoryBusy`) answers an empty chart with `retry` set to `SampleHistoryBusyRetrySeconds` (`10`) so the script asks again; a part that fails answers an empty chart with `failed` set. While a chart with no plot holds either answer, or its request failed, the card shows its message and **Retry this card** (`data-chart-retry`), which asks for the same JSON again and counts in `data-chart-loads`. The script asks again by itself for a busy hub only. It keeps a failure as the chart's answer, so a live update that replaces the card shows it again without asking the hub, and the next good answer clears it. A chart with a plot is refreshed too: when that fails or the hub is busy, the plot stays with a note under it, which the script keeps with the chart, so a live update and a change of theme show it again until the next good answer. An empty answer with neither `failed` nor `retry` replaces the plot. A series with no sample answers `"No samples have been reported yet"` and when one is expected, only when the latest-sample part says that no device of the chart ever sent one (`neverSampled`), and `"No samples were reported in this period"` otherwise; without the history part, the card draws the not-available state and asks for no JSON |
| Busiest devices | The metric the card ranks by is the `sort` parameter of the dashboard's address, `cpu` by default. An offline device is not ranked, nor is one whose last sample does not carry the figure, and a ranking with no device reads "Not reported", or shows the state of the latest-sample part when that gave no answer, and no metric is then a link. The bar of a metric that is not a percentage is the device's share of the busiest one's, and 0% when the busiest measured 0. A metric that is no figure of a sample is refused with the list of those that are |
| Links | A count on a card links to the table that lists exactly those rows, with the filter that selects them: the devices table, a device's peers by `state:`, its interfaces by `state:` and `has:physical`, because a sample counts physical interfaces only, the alarms by `device:`, the rollouts by `state:paused` |
<!-- source: internal/component/web/fleetui/handler_dashboard.go -- dashboardCard, mustRegisterDashboardCard, dashboardContent, dashboardView, renderDashboardCard, dashboardOfflineSlot, dashboardCardFragment -->
<!-- source: internal/component/web/fleetui/handler_chart.go -- dashboardCharts, dashboardChartBudget, chartAnswer, dashboardScope.neverSampled, chartFailed, chartBusy -->
<!-- source: internal/component/web/fleetui/assets/fleet-chart.js -- offersRetry, showRetry, onRetry, runLoad, keepPlot, restoreLatest -->
<!-- source: internal/component/web/fleetui/dashboard_test.go -- TestChartAnswerSaysThatItFailed -->
<!-- source: internal/component/web/fleetui/handler_dashboard_cards.go -- busiestCardView, alarmsCardView -->
<!-- source: internal/component/web/fleetui/links_test.go -- TestDashboardPeerLinksCountTheirRows, TestDashboardInterfaceLinksCountTheirRows, TestDashboardAlarmLinksCountTheirRows, TestDashboardPausedRolloutLinkCountsItsRows -->

### The devices table

The Devices tab of the estate and of a group node is one table over the
devices of the scope, queried by `QueryDevices` through `queryDevicesTable`.
When the page already holds a valid filter or sort — carried by the query form
in `prev_q` or by an htmx request's `HX-Current-URL` — a refused filter or sort
reruns that earlier valid filter or sort over the current authorized rows, keeps
the typed text in the box with its refusal message, and leaves the browser URL on
the valid query (`HX-Replace-Url`). A URL opened directly with a bad filter or
sort has no earlier one and falls back to the unfiltered table, whose count then
reads "44 devices, unfiltered", or the default order. Rows are selected for the
bulk actions,
which post to the action registry with the filter of the address, refused or not.
The action judges that filter first, for checked rows too, so "every match" never
means every device because the filter was refused. Every match posted with no
filter field is refused too, and so is one over a group that means other devices
than when the table was drawn ("A tree level whose part gave no answer"). The form also
posts the names of the devices that matched when the table was drawn, in the field
`drawn`. Every match acts on those that still match, names the others as skipped in the
toast, and leaves alone a device that started to match since. A form that does not post
the names is refused (`devicesDrawn`). The Saved filters menu lists what the views
part answers for the account, and Save posts `action=filter-save` under the name the operator types in the confirm dialog (`filter_name`, or the truncated filter text when none is posted). A name that holds another filter is refused, for Save and for Rename, so no filter is replaced. The part that stores the filters judges the name and writes in one step, and a rename is one write, so a failed one leaves the filter and its default mark. The estate Devices tab applies any default saved filter on fresh requests without `q`. An address with an empty `q` (`ViewParams.FilterCleared`) keeps the default away: clearing the filter writes it, a refused filter or sort keeps it, each fragment of the page carries it, and so does each link of a dashboard card that stands for every device. A Columns menu (`data-fleet-columns="devices"`) lets the operator hide non-locked columns (Device and State stay visible) and move any data column earlier or later with accessible controls, persisted in browser `localStorage` under `ze-fleet-columns:devices` across sorts, filters, swaps, and reloads. The side panel shows the identity, labels,
connection, health, the last sample with its time and the open alarms of the opened
row. The health and the last sample of an offline device stand under a note that says
so ("A last sample that is not of now"). Its
Connection card holds the profile the device grants to relayed commands.
<!-- source: internal/component/web/fleetui/handler_devices.go -- devicesContent, queryDevicesTable, devicesSavedMenu, devicesHeaders, devicesPanel -->
<!-- source: internal/component/web/fleetui/handler_devices_action.go -- devicesActionAnswer, devicesFilterSaveToast -->
<!-- source: internal/component/web/fleetui/handler_config.go -- manageActionAnswer, manageSavedFilterAction -->
<!-- source: internal/component/web/fleetui/handler_shell.go -- carryPreviousView -->
<!-- source: internal/component/web/fleetui/assets/fleet.js -- applyAllColumns, onColumnToggle, onColumnMove, onColumnReset -->
<!-- test: internal/component/web/fleetui/handler_devices_test.go TestFilterAnswersExactlyMatchingRows, TestRefusedFilterKeepsLastValidRows, TestRefusedFilterOnFreshURL, TestAbsentPartFilterKeepsLastValidRows, TestRefusedSortKeepsLastValidSort, TestSidePanelSectionsAndReload, TestDevicesDefaultSavedFilterAppliesOnFreshEstateURL, TestDevicesSaveAndManageSavedFilter -->
<!-- test: internal/component/web/fleetui/handler_tree_test.go TestTreeGroupsByLevels, TestTreeCountsAndMissingLabel, TestTreeViewChangeKeepsSelection -->
<!-- test: test/web/fleet-device-columns.wb -->

### Device tabs

A device has the tabs Dashboard, Console, System, Interfaces, Routing, Config,
Logs, Alarms and Tasks. A tab with sub-tabs names the one shown in `sub`
(`subTabsView`). Each section is a fragment, and a section that shows what the
device reports now refreshes itself on a timer. The Console posts each
command to `POST /fleet/console/`, under the mutation wrap, and appends the
`TerminalEntry` it answers; `consoleSuggestions` lists the commands it offers.
For a device that grants no relay profile, and for no other, the tab sends one
command (`help`) to show the refusal in the device's own words.
An interface row has no traffic chart, because `DeviceSeries` takes no
interface, and a BGP peer's panel shows its session and prefixes only.
<!-- source: internal/component/web/fleetui/register_device_pages.go -- consolePattern, subTabsView -->
<!-- source: internal/component/web/fleetui/handler_device_console.go -- consolePath, newConsoleHandler, consoleSuggestions -->

### Activity

The Tasks tab of the estate, a group node and a device, and the task list,
list the tasks with their state (including **Waiting**), progress and duration;
expanding a row loads its per-device results on demand from the `task-results`
fragment (`activityTaskRow`, `taskResultsFragment`), keeping list reads bounded.
When the task store is degraded or truncated, the header Tasks button, every
task-panel tab, and every task table display the incomplete-store warning at
every count (including zero), and an empty list says that a task can exist that is
not listed. A waiting task shows the reason its devices give, as waiting for a
rollout. Confirming **Cancel** or **Retry** in a task's
side panel (whose Retry dialog names the devices it runs on, those with an unknown
result included, and counts the ones on later pages of results) dispatches live `CancelTask` / `RetryTask` mutations when the
account's rights permit them, and opening the header **Tasks** drawer persists
the newest seen failure timestamp in browser storage per hub so the error dot
only reappears on newer failures. The Alarms tab of the estate, a group node,
and a device lists the authorized open alarms, the most severe first and the
oldest first within a severity, defaulting to shown alarms while `has:cause`
filters to alarms hidden behind their cause (`TableSummaryView` counts shown
and hidden alarms and links between them). Hub-wide alarms (`Device == ""`)
appear only on the estate Alarms tab and estate Alarms card under `This hub`
with no device link. When `AlarmsAnswer.Degraded` is set, the alarms card,
every Alarms table summary, the Alarms tab label, the object header, and the
tree's device badges and group counts carry the incomplete-store warning at
every count (including zero). A table, a card or a side panel with no alarm then
says that an alarm that is not listed can be open, and never that all is well. The "Open alarms" figure of the Estate and Group cards
then carries an information mark that says the same.

The alarm side panel shows the alarm, its `"Hidden behind"` link back to its
cause when hidden, a `"Hidden behind this alarm"` card listing each alarm hidden
behind a cause (`alarmHiddenChildrenCard`), its device's alarms of the week
(marking `"hidden behind a cause"`, `"hidden state unknown"`, `"Incomplete
history"`, and trimmed `"Retention"`), and a link to the device tab where its
cause is examined (`alarmTab`), while the device side panel's Open alarms card
lists hidden alarms under their cause (`devicesAlarmRows`). That tab comes from
the alarm-kind registry: `mustRegisterAlarmTab(kind, tab)` maps an alarm kind to
a device tab, and a kind with no entry links the device's dashboard.

The States page (`/fleet/admin/states/`) belongs to the prototype: it shows
every toast level through the `toast-demo` fragment, and, over a source whose
event part is a `Stepper`, the controls that step and hold the sample script. A step
answers the event's line and a toast naming it.
<!-- source: internal/component/web/fleetui/handler_tasks.go -- tasksContent, activityTaskRow, taskResultsFragment, taskActionAnswer -->
<!-- source: internal/component/web/fleetui/handler_alarms.go -- mustRegisterAlarmTab, alarmTab, scopedAlarms, alarmSidePanel, alarmHiddenChildrenCard -->
<!-- source: internal/component/web/fleetui/handler_devices.go -- devicesAlarmRows -->
<!-- source: internal/component/web/fleetui/register_activity_pages.go -- registerAlarmTabs -->
<!-- source: internal/component/web/fleetui/handler_prototype.go -- statesContent, toastDemoFragment -->
<!-- source: internal/component/web/fleetui/handler_events.go -- scriptAnswer -->

### Manage

| Page | Shows |
|------|-------|
| A device's Config tab | The configuration state, the text the hub holds, its versions, and a divergence with the diff opened by `sub=divergence`. Edit answers the prototype toast |
| Rollouts | The table of rollouts, one rollout's page at `id=<name>`, and the new-rollout form at `sub=new`, whose preview is the `rollout-preview` fragment. A refused target has no count and no batch, its Start is disabled, and a Start posted all the same is refused |
| Audit | The audit trail, filtered by actor, event, device, result and time, and exported by `GET /fleet/export/audit` as CSV or JSON, at most `AuditEntriesMax` entries. Without its part the page links no export, and the export answers 503 |
| Administration | Devices (with the join panel) and labels, both in pages of the chosen size, and tree views, saved filters, templates, access, audit, history, settings, and the prototype's States page last |

A state is its word beside its mark, never a bare word, in a table cell and a
panel row alike. Each result vocabulary is a typed enum with one tone per
value, beside the other state tones in `component_view.go`:
`RolloutResultStatus` (Waiting, Applied, Rejected) for a device of a
rollout, `ConfigVersionResultStatus` (Applied, Rejected, Not fetched yet) for
a configuration version, whose refusal text the version's panel shows as the
device's answer, and `AuditResultStatus` (Recorded, Started, Pending, Running,
Paused, Succeeded, Failed, Canceled, Partly failed) for an audit entry, whose
filter term and export carry the result's key. A routing adjacency keeps the
device's own word, toned by `Adjacency.Up` (`AdjacencyStatus`), as a BGP peer
is by `Established`. A task's kind is shown in words (`taskKindLabel`, using the
hub-supplied `Task.KindWords` label and falling back to the raw kind name), its
target after it in the secondary colour; a kind the table does not hold is
shown by its name. A full-width block of facts is a quick info card
(`QuickInfo`: the history page's figures, a rollout's facts); a narrow card,
such as a device's System cards or the dashboard's Configuration card, keeps
its label-left, value-right list.

The History page says what its figures cover. `HistoryUsage.WholeHub` is the
hub's own word for it, the `whole-hub` field of `show fleet sample storage`, and
the page never infers it from a cap of 0. For an account that sees the whole hub
the page shows the size against the cap, the share of the cap as a bar, and the
words "of the whole hub". For any other account the size and the oldest sample
are of the devices it can read: the size stands alone, with no cap and no bar,
and the page says so. An answer with no oldest sample reads "No sample yet".
<!-- source: internal/component/web/fleetui/source_history.go -- HistoryUsage -->
<!-- source: internal/component/web/fleetui/handler_admin.go -- adminHistoryContent, historySizeText, historyOldestText, historyCoverText -->
<!-- source: internal/component/web/fleetui/history/history.go -- historyUsageFor -->
<!-- source: internal/component/web/fleetui/manage_test.go -- TestManageHistoryWithoutASample, TestManageHistoryOfSomeDevices, TestManageHistoryOfTheWholeHub -->

<!-- source: internal/component/web/fleetui/component_view.go -- RolloutResultStatus, ConfigVersionResultStatus, AuditResultStatus, AdjacencyStatus -->
<!-- source: internal/component/web/fleetui/handler_tasks.go -- taskKindLabel -->
<!-- source: internal/component/web/fleetui/handler_admin.go -- secretStatus, defaultFilterCell -->
<!-- source: internal/component/web/fleetui/handler_config.go -- configContent, divergenceFragment, manageActionAnswer -->
<!-- source: internal/component/web/fleetui/handler_rollouts.go -- rolloutsContent, rolloutPreviewFragment -->
<!-- source: internal/component/web/fleetui/handler_audit.go -- auditContent, AuditExportPath, newAuditExportHandler -->
<!-- source: internal/component/web/fleetui/register_tabs.go -- init -->

### Actions

Nothing in the prototype changes anything. Every action that would change the
estate posts to `/fleet/action/<name>/<page path>` (`ActionAddress`,
`ParseAction`). `MustRegisterAction(name, build)` registers the builder of one
action, which answers the toast saying the prototype changed nothing, naming
the action and its targets, or a toast saying why the action is refused. On a real
hub Add label, Remove label, Run diagnostic, Push config, and the saved filters act
("The devices table"). Over the sample estate the Save control answers that the
filter was not saved. The handler reads a form of at most `actionBytesMax` bytes, and answers 404 for an
action or a page it does not know. The registered actions are `devices`, `task`
and `manage`. A destructive action is confirmed first, by typing the name or
the count.
<!-- source: internal/component/web/fleetui/handler_action.go -- MustRegisterAction, newActionHandler, actionBytesMax -->
<!-- source: internal/component/web/fleetui/url.go -- ActionAddress, ParseAction -->

## Routes

Each route is declared once, from `init()` in the register file of the family
that owns it (`mustRegisterRoute`: its pattern, its wrap, and the builder of
its handler over a source). The list is read two ways. The package registers
every route with the web route registry, and the hub mounts them when the web
server starts, over the build's registered parts. `NewRoutes(source,
account)` mounts the same routes on one handler over the source it is given,
with every request carrying that account name the way
`web.InsecureMiddleware` gives `insecure` (`web.AccountMiddleware`), and with
no login and no origin check: it is for a caller that serves the interface in
process, le's recording of the pages and the tests. A handler takes its
source from its builder and never from the slots, so two sources can be served
in one process. Both mounts put the viewer in the context of every request ("The
viewer of a request").

| Pattern | Serves |
|---------|--------|
| `GET /fleet/` | Every page address under the prefix |
| `GET /fleet/fragment/` | The fragments |
| `GET /fleet/events` | The live event stream |
| `GET /fleet/assets/` | The embedded styles and scripts, with `Cache-Control: no-cache` |
| `POST /fleet/action/` | The action registry, under the mutation wrap |
| `POST /fleet/console/` | One Console command of a device, under the mutation wrap |
| `GET /fleet/export/audit` | The audit export |
| `POST /fleet/prototype/step`, `POST /fleet/prototype/hold` | The two prototype-only routes, under the mutation wrap |

The `GET` routes use the authenticated wrap and carry the same enabling
function, which answers true only when the estate part is registered. That of
the prototype-only routes answers true only when the event part can be stepped
as well. The hub calls each once, at web server start, after every `init()` has run, so registration order
does not matter. A route whose enabling function answers false is not mounted,
and its portal entry is not registered.

The portal entry, `Fleet`, rides the shell route and opens `/fleet/` directly,
because the interface has its own shell and the server forbids framing a page.

A mounted route serves only while this Ze declares a device. The hub build
registers one function that answers this (`MustRegisterServedQuestion`), and every
route the daemon mounts asks it before each request (`whileServed`, which
`mustRegisterRoute` puts around the handler, so a new route cannot forget it).
The `Available` function of the portal entry asks the same question each time a
menu is drawn. A reload that declares the first device, or removes the last one,
therefore needs no restart. `NewRoutes` never asks, and a build that registers no
question, as one with the sample estate, always serves.

The hub reads its accepted configuration tree and looks for a client in any
`bus hub server` block. It keeps the answer for the last tree it read, so it
reads each accepted configuration once. When it refuses, a route answers 404
with the reason:

| State | What the message says |
|-------|-----------------------|
| No configuration is accepted: `--web-only`, or a daemon that is still starting | That Ze runs no configuration, and how to start the daemon. It says nothing about devices, because the stored configuration can declare some |
| The accepted configuration declares no client | To declare a client under `bus hub server` and commit |
| The hub block cannot be read | `ze show doctor` |

The answer is a text, except on two routes whose text nobody would see: an action
answers an error toast, and the console answers a terminal entry. A request with
no account is refused with 403 before the question is asked. An event stream that
is already open is not ended.

A default `ze` build does not link `internal/component/web/fleetui` at all. A
build that sets `ze_fleet_ui` (`./zem`, or an opt-in `ze` build) links the estate
part of a hub too, so it mounts every fleet route but the two prototype-only
ones.
<!-- source: internal/component/web/fleetui/served.go -- MustRegisterServedQuestion, whileServed, servedNow -->
<!-- source: cmd/ze/hub/register_fleet_ui_declared.go -- fleetDeclaration, fleetDevicesDeclared, fleetNoConfiguration -->
<!-- source: cmd/ze/hub/fleet_ui_declared_test.go -- TestFleetServedOnlyWithDeclaredDevices -->
<!-- source: internal/component/web/fleetui/register.go -- init, fleetRoute, mustRegisterRoute, NewRoutes, sourceRegistered, stepperRegistered, stepperOf -->
<!-- source: internal/component/web/fleetui/register_device_pages.go -- the console route -->
<!-- source: internal/component/web/auth.go -- AccountMiddleware -->
<!-- source: cmd/ze/hub/service_web.go -- startWebServer, the RegisteredWebRoutes loop -->
<!-- source: internal/component/web/fleetui/register_test.go -- TestFleetRoutesAbsentWithoutSource -->

## The two build tags

| Tag | In `feature-gates.txt` | Links | Set by |
|-----|------------------------|-------|--------|
| `ze_fleet_ui` | No | `internal/component/web/fleetui` and the YANG module of its settings, `fleetui/yang`, through `cmd/ze/hub/register_fleet_ui.go` (`//go:build ze_web && ze_fleet_ui`). Without the sample tag also `fleetui/estate`, through `cmd/ze/hub/register_fleet_ui_estate.go` (`//go:build ze_web && ze_fleet_ui && !ze_fleet_ui_sample`): a build has one estate part, and a second registration panics at start. Under the same constraint, `cmd/ze/hub/register_fleet_ui_declared.go` answers whether the hub declares a device | `./zem`, `./zem-demo`, or an opt-in `-tags` build of `ze` |
| `ze_fleet_ui_sample` | No | `internal/component/web/fleetui/sample/register`, and through it the sample, by `cmd/ze/hub/register_fleet_ui_sample.go` (`//go:build ze_web && ze_fleet_ui && ze_fleet_ui_sample`) | A review build only, such as `./zem-demo` |

Both tags stay outside `feature-gates.txt` because every manifest tag is set by
every shipped `ze` build. The fleet interface is off by default in `ze`, set by
`./zem` and `./zem-demo`, and available as an opt-in `-tags` option on `ze`
alongside `ze_web`. `ze_fleet_ui` is a dependent tag: the package nests under
the web package, so it exists only in a `ze_web` build. Neither package carries
a source build tag. The tagged blank import in the hub is the gate, and
`docs/architecture/plugin/feature-gates.md`, "Dependent gates and dependent
files", states why.

The sample tag stays outside the manifest for a second reason: sample data in a
shipped build would be shown as a real estate. `TestShippedZeLinksNoFleetSample`
lists the dependencies of every shipped flavor and refuses
`internal/component/web/fleetui`, its schema package and both sample packages;
`TestFleetUITagLinksFleetUIWithoutSample` proves opting into `ze_fleet_ui` links
the fleet interface and its schema package without pulling in the sample estate.
`TestTreeViewRefusedWithoutFleetUI` proves that a build without the tag refuses
`tree-view`. le links the fleet and
sample packages directly under `ze_web`, never `sample/register`, to record the
pages: le is development tooling, and no shipped `ze` links le.
<!-- source: feature-gates.txt -- comment on ze_fleet_ui and ze_fleet_ui_sample -->
<!-- source: cmd/ze/hub/register_fleet_ui.go -- the tagged blank import -->
<!-- source: cmd/ze/hub/register_fleet_ui_estate.go -- the tagged blank import -->
<!-- source: cmd/ze/hub/register_fleet_ui_sample.go -- the tagged blank import -->
<!-- source: cmd/ze/fleet_sample_absent_test.go -- TestShippedZeLinksNoFleetSample, TestFleetUITagLinksFleetUIWithoutSample -->
<!-- source: cmd/ze/hub/fleet_ui_absent_test.go -- TestTreeViewRefusedWithoutFleetUI -->
<!-- source: internal/le/site/fleetdemo/render.go -- recordTour -->

## Building and starting the fleet manager: `./zem` and `./zem-demo`

Two root scripts build and start the fleet manager: the same `cmd/ze` as
`ze`, with only the core, the web and SSH servers and the fleet interface,
and no protocol. Both are developer builds and are never shipped.

| Script | Builds | Tags (its one tag line) | Store | SSH, hub `local`, hub `remote-fleet`, web ports |
|--------|--------|-------------------------|-------|-------------------------------------------------|
| `./zem` | `bin/zem`, the real manager | `zem_tags=ze_core,ze_web,ze_ssh,ze_fleet_ui` | `tmp/zem` | 7022, 7790, 7791, 7443 |
| `./zem-demo` | `bin/zem-demo`, a review build | `zem_demo_tags=ze_core,ze_web,ze_ssh,ze_fleet_ui,ze_fleet_ui_sample` | `tmp/zem-demo` | 7023, 7792, 7793, 7444 |

```
./zem
./zem-demo
```

The fleet pages of `./zem` list the devices its hub declares ("The estate of a
hub") and what each reported ("The reports and the samples of a hub"), and say of
the parts this hub does not have that they are not available on this hub yet.
They are served only while that hub declares a device, which its starter
configuration does.
`./zem-demo` adds the sample tag, so its pages read the built-in sample estate. A review build
is any build that carries that tag. The two use different stores and ports,
so both run at once.

Each is a POSIX shell script of its own. Neither reads `feature-gates.txt`:
its tags are its own tag line, and `TestZemLinksOnlyItsOwnGates` and
`TestZemDemoLinksOnlyItsOwnGates` list the dependencies of each build and
refuse every package the manifest gates behind a tag outside that line. The
first also refuses the sample packages in `zem`, and the second requires them
in `zem-demo`. Like `./ze`, each builds its binary only when that file is
missing, so remove `bin/zem` or `bin/zem-demo` to build it again after a
change. The sourced root file `launcher-lib` holds what the scripts share:
the build steps (`launcher_build`, which `./ze` calls too) and the store
creation and start of the two managers (`manager_start`), so each script holds
only its tags, binary, store and ports.
<!-- source: zem -- the zem_tags line, the launcher_build and manager_start calls -->
<!-- source: zem-demo -- the zem_demo_tags line, the launcher_build and manager_start calls -->
<!-- source: launcher-lib -- launcher_build, manager_start -->
<!-- source: cmd/ze/zem_test.go -- managerTags, TestZemLinksOnlyItsOwnGates, TestZemDemoLinksOnlyItsOwnGates -->

Each manager keeps its own store: every call sets `ZE_CONFIG_DIR` to it, so
`./zem <command>` runs `bin/zem <command>` against that manager and never
against a `ze` daemon of the same user, nor against the other manager. The
first call with no argument creates the store, and no later one changes it.
With `zem` as the name and its ports (`zem-demo` uses its own):

| Step | What it does |
|------|--------------|
| `ze init` | Creates the account `admin` with a random password, the SSH listener `127.0.0.1:7022` and the name `zem-hub` |
| `ze config import --yes --name zem-hub.conf` | Replaces the config init wrote, which holds this host's interfaces, with a starter hub config: SSH on port 7022, the hub listener `local` on port 7790, and the fleet listener `remote-fleet` on port 7791 with the two example devices `edge-lon` and `edge-par`. Every secret is random |
| `tmp/zem/admin-password` | Saves the password, readable only by its owner. It is written last, so a store without it is unfinished: `./zem` refuses it and prints the `rm -rf` that removes it |

The scripts hold no credential: each one is made at that first start.
<!-- source: launcher-lib -- manager_create_store, manager_hub_config, manager_store_unfinished -->
<!-- source: cmd/ze/zem_test.go -- TestZemFirstStartCreatesItsStoreOnce, TestZemRefusesAnUnfinishedStore -->

The manager then starts the daemon from inside its store with
`start --web <port> --insecure-web`. The working directory matters: the PKI
legacy guard reads the directory of the start, and an old `meta/ca/` in the
checkout root disables the managed listener (`docs/architecture/pki/pki-store.md`).
<!-- source: internal/component/pki/local_ca_legacy_unix.go -- CheckLegacyLocalCA -->

| Option | Effect |
|--------|--------|
| `--web 7443` | Serves the web interface over HTTPS on port 7443 beside the daemon (7444 for `zem-demo`) |
| `--insecure-web` | Binds to `127.0.0.1` only and replaces the login with a fixed account named `insecure`, so the authenticated wrap lets every request through |
| `ZE_CONFIG_DIR` | The `ze.config.dir` setting. The directory must hold a store, which `ze init` creates: the web server does not start without one |

The sample estate's fleet pages are then at `https://127.0.0.1:7444/fleet/`,
served by `./zem-demo`, and those of the hub's own devices at
`https://127.0.0.1:7443/fleet/`, served by `./zem`. The same devices are listed by
`./zem show fleet devices` and the other `./zem show fleet` commands, which
log in with the stored account. The browser test harness starts a web-only
server (`--web-only`) and seeds its store itself.
<!-- source: launcher-lib -- manager_start -->
<!-- source: cmd/ze/ze_core_start.go -- the --web, --web-only and --insecure-web handling -->
<!-- source: cmd/ze/hub/service_web.go -- runWebOnly, startWebServer -->
<!-- source: internal/component/web/auth.go -- InsecureMiddleware -->
<!-- source: internal/test/cli/cmd_web.go -- zeTestStartWebServer, zeTestSeedWebUsers -->

### Browser verification (`fleet-web` and narrow/keyboard checks)

`./le test functional fleet-web` is registered as a functional verification stage
(`test functional/fleet-web`) in both `full` and `changed` verifier
populations. When no published scope excludes the fleet interface, it builds
both an isolated sample `ze` binary (`ze_fleet_ui`, `ze_fleet_ui_sample`) and a
real `ze` binary (`ze_fleet_ui` without `ze_fleet_ui_sample`), runs each
build's `fleet-` `.wb` browser suite, and executes
`TestFleetPagesNarrowAndKeyboard`. On failure it names every failed `.wb` file
(or `TestFleetPagesNarrowAndKeyboard`) and its targeted rerun command.

`TestFleetPagesNarrowAndKeyboard` compares `fleetui.RegisteredPageKeys()` against
its checked page set and the open list of later child specs so every new page
is accounted for, verifies `900px` narrow-viewport stacking, fixed-overlay
sidebar toggling, and full-width side-panel presentation without horizontal
overflow, and exercises `1280px` keyboard focus outlines, tree arrow keys,
column-menu toggling, and side-panel opening in a real browser. Its
`chart-retry` steps fail the first load of one chart, by the history part and by
the request, and retry it from the keyboard. Its `chart-refresh` step refreshes a
drawn chart while the history fails, is busy, answers and holds no sample. It
replaces the timers of the open page, because a drawn chart asks again after 60
seconds or more.
<!-- source: internal/le/test/functional/fleetweb.go -- runFleetWeb, fleetWebInScope, fleetWebReport -->
<!-- source: internal/le/verify/engine/stages.go -- fullStages, changedStages -->
<!-- source: internal/component/web/fleetui/pages.go -- RegisteredPageKey, RegisteredPageKeys -->
<!-- source: internal/component/web/testing/fleet_pages_integration_test.go -- TestFleetPagesNarrowAndKeyboard, checkFleetPageRegistryCoverage -->

### 2,000-device latency measurement (AC-6)

`TestFleetPagesP95At2000Devices` (`//go:build fleetperf && ze_web && ze_fleet_ui && !ze_fleet_ui_sample`)
provisions 2,000 declared managed devices with labels, inventory, health, and
latest metric samples in memory, wires `registeredFleetRoutes()` over the real
hub command dispatcher, and measures 100 warm requests each (page size `50`)
for the initial tree fragment, full devices page, table content fragment, and
filtered table fragment (`go test -v -tags 'ze_core ze_web ze_fleet_ui fleetperf' ./cmd/ze/hub/ -run TestFleetPagesP95At2000Devices`):

- **Host & idle baseline:** `thomasmangin-J44N2XRXNR-770.local` (`darwin/arm64`,
  16 CPUs, `go1.27.5`), idle 200 ms CPU `103.59ms` user / `545us` sys, heap
  `25 MiB` / sys `52 MiB`.
- **`initial-tree` (`/fleet/fragment/tree/estate/devices/`):** `65,342` bytes,
  `p50=41.06ms`, `p95=57.56ms`, `max=79.22ms`, active CPU `5.55s` user /
  `181.08ms` sys, heap `38 MiB` / sys `98 MiB`.
- **`devices-page` (`/fleet/estate/devices/?size=50`, 50 of 2,000 rows):**
  `504,182` bytes, `p50=43.65ms`, `p95=46.89ms`, `max=83.24ms`, active CPU
  `6.18s` user / `237.78ms` sys, heap `39 MiB` / sys `102 MiB`.
- **`devices-table-fragment` (`/fleet/fragment/content/estate/devices/?size=50`, 50 of 2,000 rows):**
  `413,514` bytes, `p50=43.15ms`, `p95=47.26ms`, `max=84.99ms`, active CPU
  `6.18s` user / `242.45ms` sys, heap `47 MiB` / sys `102 MiB`.
- **`filtered-table-fragment` (`/fleet/fragment/content/estate/devices/?q=site:lon+version:1.4.2&size=50`, 50 of 125 matching rows):**
  `420,585` bytes, `p50=42.39ms`, `p95=47.31ms`, `max=66.68ms`, active CPU
  `6.00s` user / `224.84ms` sys, heap `35 MiB` / sys `102 MiB`.
<!-- source: cmd/ze/hub/fleet_ui_perf_test.go -- TestFleetPagesP95At2000Devices -->

`TestFleetAlarmsListP95At2000Devices` seeds 1,250 open alarms over the same
2,000-device fixture (650 `component-down`, 600 `config-diverged`, plus 25
`device-offline` alarms hiding 50 causes, exercising multi-page reads above
1,024 rows) and measures 100 warm requests each (`go test -v -tags 'ze_core ze_web ze_fleet_ui fleetperf' ./cmd/ze/hub/ -run TestFleetAlarmsListP95At2000Devices`):

- **`alarms-page-unfiltered` (`/fleet/estate/alarms/?size=50`):**
  `245,946..246,496` bytes, `p50=54.16ms`, `p95=65.44ms`, `max=85.47ms`,
  active CPU `7.20s` user / `117.55ms` sys, heap `108 MiB` / sys `140 MiB`.
- **`alarms-fragment-unfiltered` (`/fleet/fragment/content/estate/alarms/?size=50`):**
  `156,199..156,299` bytes, `p50=66.90ms`, `p95=161.91ms`, `max=218.53ms`,
  active CPU `8.10s` user / `186.49ms` sys, heap `142 MiB` / sys `160 MiB`.
- **`alarms-fragment-filtered` (`/fleet/fragment/content/estate/alarms/?q=severity%3Acritical&size=50`):**
  `160,941` bytes, `p50=65.57ms`, `p95=118.07ms`, `max=157.90ms`, active CPU
  `8.08s` user / `166.19ms` sys, heap `88 MiB` / sys `164 MiB`.
- **`alarms-fragment-hidden` (`/fleet/fragment/content/estate/alarms/?q=has%3Acause&size=50`):**
  `85,481` bytes, `p50=53.71ms`, `p95=56.46ms`, `max=61.01ms`, active CPU
  `6.98s` user / `94.88ms` sys, heap `103 MiB` / sys `164 MiB`.
<!-- source: cmd/ze/hub/fleet_ui_perf_test.go -- TestFleetAlarmsListP95At2000Devices -->
