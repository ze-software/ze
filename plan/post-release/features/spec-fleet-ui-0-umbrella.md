# Spec: fleet-ui-0 -- Fleet Web Interface (Umbrella)

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | web, fleet |
| Priority | P3 |
| Subsystem | fleet |
| Release reason | Adds a capability absent from the supported release; existing supported behavior and its obligations remain required. |
| RFC gaps | - |
| Depends | spec-fleet-0-umbrella.md |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The fleet work gives a hub remote control of the Ze devices it manages, but an
operator has nothing to see or manage that estate with: no view of which devices
exist, which are healthy, what each is running, or what the hub is doing to them.

This set specifies a web interface, served by the hub, for managing the whole
estate from one place. It keeps the existing web stack: server-rendered templ
markup, htmx fragments and server-sent events, with no client-side application
framework.

The interface follows the layout that operators of infrastructure managers
already know: a header, a sidebar holding a searchable tree of the estate, and a
main pane made of an object header, a row of tabs and the tab's content. The
intent is that an operator who has used such a tool finds every control where
they expect it, and that the result looks finished: consistent spacing, one
table pattern, one card pattern, clear states for loading, empty and failed.

This umbrella is the contract every child shares. It fixes the shell, the URL
scheme, the object model, the visual tokens, the component set and the states.
A child spec never redefines any of them: it names the pages it adds and the
components it composes.

### Decisions agreed with the owner (2026-11-18)

| Topic | Decision |
|-------|----------|
| Spec home | A sibling set `fleet-ui`, separate from the `fleet` set. `fleet-ui` owns every fleet web view. The `fleet` children keep the data, the protocol and the CLI, and their one-line web rows move here |
| Layout model | Header with a task button, a resizable sidebar with a searchable estate tree, an object header with a tab row, dashboard card grids, one table pattern with a side panel, light and dark themes |
| Colour | Ze's own colours, built on the theme variables the device web interface already defines |
| Density | Ze's existing density: 14px base text and the existing spacing and radius. The structure is the familiar one, the density is Ze's |
| Web mode | A fourth web mode, Fleet, offered only on a hub. The CLI, YANG editor and workbench modes are unchanged and remain what an operator sees for a single device |
| Estate tree | Built by grouping devices on flat key=value labels. No hierarchy is added to the data model |
| Device commands through the hub | In scope. The hub relays operator commands to a selected device over the existing managed channel (`spec-fleet-9-device-command-relay`, closed 2026-12-31; documented in `docs/architecture/fleet-config.md`) |
| Relay identity | A relayed command runs under an authorization profile that the device's own configuration names. With no such line the device refuses every relayed command and names the line that adds it. The hub user's name travels with the command for the device's audit log |
| Hub-side metric history | In scope, persisted and bounded: about a week of what devices report, kept across a hub restart (`spec-fleet-8-metric-history`, closed 2026-11-27; `docs/architecture/fleet-config.md`, "Device metric sampling and hub-side history") |
| Browser CLI per device | In scope: the existing web CLI opened against a chosen device through the relay |
| Compile tag | The whole interface is one compiled-out feature under the opt-in tag `ze_fleet_ui`, dependent on `ze_web`. The tag stays outside `feature-gates.txt`, so a default `ze` does not carry the interface; `zem` and `zem-demo` set it (`docs/architecture/fleet-interface.md`, "The two build tags"). A build without the tag has no fleet route, no Fleet mode, no fleet asset and no configuration that serves only the interface. The fleet commands are not part of the interface: they stay in every `ze`. The prototype's sample source sits behind a second, development-only tag, `ze_fleet_ui_sample`, which no shipped flavour sets |
| Prototype first | The first deliverable is an interactive prototype of the whole interface on sample data, for the owner to review and correct. No child after `fleet-ui-1` starts until he has approved it. The prototype is built from the real shell, components and pages, so later children make it functional by replacing its data, never by rewriting it |

### Child specs

| Phase | Spec | Scope | Depends |
|-------|------|-------|---------|
| 1 | `spec-fleet-ui-1-interactive-prototype` (closed 2026-11-19, approved by the owner as built; the result is described in `docs/architecture/fleet-interface.md`) | The Fleet mode shell, the URL scheme, the visual tokens, every shared component and every page of this set, navigable in a browser on sample data. Ends with the owner's review; his corrections are applied here and to this umbrella | - |
| 2 | `spec-fleet-ui-2-estate-tree-and-device-tables` (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`) | The data source split into registered parts, tree views built from labels, the devices table, the filter language, saved filters, selection and bulk actions, the device side panel, Fleet in the mode switch, sign-out, no fleet page on a Ze that declares no managed device (AC-10), the guide page `docs/guide/fleet-interface.md`, and the browser test stage of a build with the real source | fleet-ui-1 (approved), fleet-1, fleet-4, fleet-8 |
| 3 | `spec-fleet-ui-3-dashboards-and-charts` (closed 2027-01-01; documented in `docs/architecture/fleet-interface.md`, `docs/architecture/fleet-config.md`, and `docs/guide/fleet-interface.md`) | Estate, group and device dashboards, their cards and charts | fleet-ui-2, fleet-4, fleet-8; fleet-ui-9 for live updates and the activity part alone |
| 4 | `plan/post-release/features/spec-fleet-ui-4-device-tabs-and-console.md` | The device tabs that show live device state through the relay, and the per-device browser CLI | fleet-ui-2, fleet-9, fleet-4, fleet-8; fleet-ui-9 for one of its work packages alone |
| 5 | `spec-fleet-ui-5-alarm-list` (closed 2026-11-27; documented in `docs/architecture/fleet-alarms.md`) | The hub alarm list and its commands: the alarm model, its registered kinds, `show fleet alarm` and `show fleet alarm history` on every command surface. Its task model, pages, toasts and live updates moved to phase 9 | fleet-1, fleet-4, fleet-8 |
| 6 | `plan/post-release/features/spec-fleet-ui-6-config-rollout-audit-admin.md` | Per-device config view and diff, divergence resolution, rollouts, the audit trail and the administration pages | fleet-ui-2, fleet-ui-5, fleet-ui-9, fleet-2, fleet-3, fleet-5, fleet-7; some administration pages also use the history part of fleet-ui-3 and the relay of fleet-9 |
| 7 | `spec-fleet-ui-7-recorded-demonstration` (closed 2026-11-19) | A recorded demonstration of the interface on the sample estate, played from the website checkout with no daemon, written where the site does not publish it, for the owner's review. It is rendered on request by `./le site fleet-demo render`, never by the site build, into the output's unpublished `tmp/fleet-demo/` (`docs/contributing/gh-pages.md`, "Render the fleet demonstration") | fleet-ui-1 |
| 8 | `spec-fleet-ui-8-alarm-causes` (closed 2026-11-27; documented in `docs/architecture/fleet-alarms.md`, "Alarm causes") | Alarm causes: an alarm kind names the kinds that cause it in its own registration; an alarm whose cause is open on its device is hidden behind it, listed under its cause, and shown again with its original `Since` when the cause clears if the condition still holds. A measured Resource high occurrence instead ends on reconnect and qualifies afresh. Narrows `fleet-ui-5` AC-4 for a hidden alarm and adds the `hidden` filter and the `hidden-behind` field of `show fleet alarm`. How the pages show a hidden alarm (the `has:cause` filter, the card line, the toast rules) moved to phase 9 | fleet-ui-5, fleet-1, fleet-4, fleet-8 |
| 9 | `spec-fleet-ui-9-tasks-notifications-and-alarm-pages` (closed 2027-01-01; documented in `docs/architecture/fleet-interface.md` and `docs/architecture/fleet-config.md`) | Split from `fleet-ui-5` and `fleet-ui-8` on 2026-11-23. The hub task model, `show fleet task` and `request fleet task`, the task panel, the Tasks tabs and `/fleet/tasks/`; notifications and toasts; the live event stream; the alarm pages (the Alarms tabs, the Alarms card, the tree badges, the side panel) and the hidden form of an alarm on them (`has:cause`, the hidden counts, the toast rules); the two metrics of the interface | fleet-ui-1 (approved), fleet-ui-2, fleet-ui-5, fleet-ui-8, fleet-1, fleet-3, fleet-4, fleet-8 |

The open children run in this order: phase 2, phase 9, then phases 3 and 4,
and phase 6 last. Phase 4 also waits for `fleet-9`, and phase 6 for `fleet-2`
and `fleet-5`. Two packages of phase 9, 15a and 15b, Run diagnostic on the ticked
devices, wait for the batch of `fleet-9`, and hold nothing else of that phase back. A
child names the work packages of its own that wait for less.
Fleet management ships marked Experimental, and all the open work of this set
is post-release (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec
planning").

Back-end work the interface needs, owned by the `fleet` set:

| Spec | What the interface needs from it |
|------|----------------------------------|
| `spec-fleet-1-device-registry` (closed 2026-11-25; `docs/architecture/fleet-config.md`) | The persistent registry, labels, `show fleet` commands. Every page reads it |
| `spec-fleet-4-inventory-health` (closed 2026-11-26; `docs/architecture/fleet-config.md`, "Inventory and health reporting") | Inventory and health per device. Dashboards, alarms and the System tab read it |
| `spec-fleet-8-metric-history` (closed 2026-11-27; `docs/architecture/fleet-config.md`, "Device metric sampling and hub-side history") | The sample reports and the bounded history every chart reads |
| `spec-fleet-9-device-command-relay` (closed 2026-12-31; documented in `docs/architecture/fleet-config.md`) | The relay every device tab and the per-device CLI use |
| `plan/post-release/features/spec-fleet-2-config-templates.md`, `spec-fleet-3-audit-trail` (closed 2026-11-28; documented in `docs/architecture/fleet-config.md` and `docs/guide/audit.md`), `plan/post-release/features/spec-fleet-5-staged-rollout.md`, `spec-fleet-7-config-reconnect-resolution` (closed 2026-11-19) | The data behind the config, rollout and audit pages of `fleet-ui-6` |

`fleet-2` registers three web parts (assignments, device configuration and
templates) in its package 11, and `fleet-5` registers one (rollouts), all in the
slots `fleet-ui-2` creates. Those packages wait for `fleet-ui-2`; the rest of
both specs does not.

### Prototype first, then functional

The pages read one typed `fleetui.Source` today, and the development prototype registers its sample implementation in `internal/component/web/fleetui/sample/register`. `fleet-ui-2` splits that source into registered parts, one per owner of data. For a real estate, each part calls the hub dispatcher under the authenticated viewer’s identity. Everything above that seam is the real thing: the
routes, the shell, the components, the styles, the htmx fragments and the live
event stream.

| Stage | What the operator can do | What is behind it |
|-------|--------------------------|-------------------|
| Prototype (`fleet-ui-1`) | Open every page, expand and filter the tree, sort and filter tables, select rows, open the side panel, switch tabs, change the chart range, switch theme, resize and pin the sidebar, open the task panel, see a scripted task progress and a device change state live, open confirm dialogs | Sample answers. Actions that would change something show their confirm dialog and then a toast saying the prototype changed nothing |
| Functional (`fleet-ui-2`, `fleet-ui-3`, `fleet-ui-4`, `fleet-ui-6`, `fleet-ui-9`) | The same pages, acting on the real estate | The real commands of the `fleet` set, replacing the sample answers part by part |

The sample source is development tooling. It is compiled only into a
development build and is never part of a shipped binary. A page whose real
part is not registered yet keeps its sample answer in a development build and
says that it is not available on this hub yet in every other build that has
the interface, so a half-finished page never presents sample data as real.

### Object model

The interface shows three kinds of object. Each has a header, a tab row and a
default tab named Dashboard.

| Object | What it is | Where it comes from |
|--------|------------|---------------------|
| Estate | Every device the hub manages. One per hub, named after the hub | The registry of `fleet-1` |
| Group node | Every device sharing the label values of one tree branch, for example site `lon`, then role `edge` | Computed from labels by the tree view in use. Not stored |
| Device | One managed Ze instance | One registry record |

A device carries exactly one display state, chosen in this order of precedence:

| State | Shown when | Word | Colour variable |
|-------|-----------|------|-----------------|
| Offline | The device has no managed connection | Offline | `--text-muted` |
| Diverged | Connected, and holding a locally edited configuration (`fleet-6`) | Diverged | `--warning` |
| Down | Connected, and at least one health component reports down | Down | `--error` |
| Degraded | Connected, and at least one health component reports degraded | Degraded | `--warning` |
| Healthy | Connected, and every reported component is healthy | Healthy | `--success` |
| Unknown | Connected, and no health report has arrived yet | Unknown | `--text-secondary` |

The state is always written as its word beside an icon. Colour alone never
carries it.

### Shell

The shell has four regions. The wireframe gives their arrangement; the tables
after it give their contents.

```
+--------------------------------------------------------------------------------+
| [=] Ze Fleet   hub-lon-01        [ search devices, pages, tools ]  (3) Tasks  U |
+----------------------+---------------------------------------------------------+
| ESTATE | ADMIN  [pin]| (icon) edge-lon-04   Healthy                     [...] |
| [ filter tree    Q]  | Estate > lon > edge > edge-lon-04                      |
| v Estate    (41/44)  | Dashboard | Console | System | Interfaces | Routing | .. |
|   v lon      (12/12) +---------------------------------------------------------+
|     v edge    (4/4)  |                                                         |
|       o edge-lon-01  |   tab content: card grid, table, form or terminal       |
|       o edge-lon-04  |                                                         |
|     > core    (8/8)  |                                                         |
|   > ams      (9/10)  |                                              +---------+ |
|   > (no site) (2/2)  |                                              | side    | |
|                      |                                              | panel   | |
|    <drag to size>    |                                              +---------+ |
+----------------------+---------------------------------------------------------+
```

| Region | Contents, left to right or top to bottom |
|--------|------------------------------------------|
| Header (2.5rem high, the height of the existing workbench top bar) | Sidebar toggle; product name linking to the estate dashboard; hub name; search box; Tasks button with the count of running tasks; account menu holding the theme switch, the web mode switch and sign out |
| Sidebar (default 17rem, 12rem to 28rem, resizable by dragging its edge) | Two tabs, Estate and Administration, with a pin control at the right end of their row; a filter box, shown on the Estate tab; the tree. Unpinned, the sidebar overlays the content and closes after a selection. The width and the pin state are remembered per browser |
| Main pane | Object header: state icon, name, state word, a spinner while a task targets the object, an Actions menu. Breadcrumb line. Tab row. Tab content |
| Side panel (22rem, right edge of the main pane) | Details of the table row selected in the tab content. Its row is named in the URL, so the view can be bookmarked and shared |

**Where Run diagnostic is.** It has two places: the More menu of the devices
table, for the selected devices, and the Actions menu that a row and the side
panel of a device share, for that device. The operator picks one registered
read-only tool from a menu. The page posts the identifier of that tool and the
devices, never a command line. The registered command
`request fleet tool id <tool> run <device> [<device> ...]`, dispatched on the
hub as the operator, starts one task over 1 to 200 devices. A larger selection
is refused with its number. An operator who wants to type a line uses the
Console tab. `fleet-ui-9` package 15a builds the command and 15b the pages.

Below 60rem of viewport width the layout takes one form: the sidebar overlays,
card grids become one column and the side panel covers the full width.

### URL scheme

Every view has a URL that reproduces it. All fleet routes sit under one prefix
that collides with no existing route.

| URL | View |
|-----|------|
| `/fleet/` | Estate dashboard |
| `/fleet/estate/<tab>/` | Estate tabs: `dashboard`, `devices`, `alarms`, `rollouts`, `tasks` |
| `/fleet/group/<key>=<value>/.../<tab>/` | Group node tabs: `dashboard`, `devices`, `alarms`, `tasks`. One path segment per tree level, each escaped once |
| `/fleet/device/<name>/<tab>/` | Device tabs: `dashboard`, `console`, `system`, `interfaces`, `routing`, `config`, `logs`, `tasks`, and the device-scoped `alarms` tab supplied by Fleet UI-9 |
| `/fleet/tasks/` | Every task, whatever its target |
| `/fleet/admin/<page>/` | Administration pages include `devices`, `templates`, `history`, `states`, `labels`, `tree-views`, `filters`, `access`, `audit` and `settings` where registered |
| `/fleet/fragment/...` | htmx fragments. Never linked to directly |
| `/fleet/events` | The live event stream of the current view |

Query parameters carry view state: `q` the filter, `sort` the sort column and
direction, `page` and `size` the pagination, `id` the row shown in the side
panel, `range` the chart range, `view` the tree view, `sub` the sub-tab of a
page that has some, and `selected` the number of devices that Push config was
asked for, which the rollout form shows and never uses as a target
(`fleet-ui-2`, "Push config targets one group").

### Visual tokens

The fleet shell uses the theme variables that `internal/component/web/assets/style.css`
already defines, in both themes, and adds only what is missing. No colour is
written as a literal in fleet styles.

| Purpose | Variable | Dark | Light |
|---------|----------|------|-------|
| Page background | `--bg-primary` | #0d1117 | #ffffff |
| Sidebar, header and card background | `--bg-secondary` | #161b22 | #f6f8fa |
| Hovered row, selected tab background | `--bg-surface` | #1c2128 | #f0f2f5 |
| Terminal and code background | `--bg-inset` | #010409 | #e8eaed |
| Text | `--text-primary` | #c9d1d9 | #1f2328 |
| Secondary text, captions | `--text-secondary` | #8b949e | #656d76 |
| Disabled text, Offline state | `--text-muted` | #484f58 | #8b949e |
| Brand, links, selected item, info | `--accent` | #58a6ff | #0969da |
| Selected row background | `--accent-subtle` | rgba(56,139,253,0.1) | rgba(9,105,218,0.1) |
| Borders | `--border` | #30363d | #d0d7de |
| Healthy | `--success` | #3fb950 | #1a7f37 |
| Degraded, Diverged, warning alarms | `--warning` | #d29922 | #9a6700 |
| Down, critical alarms, destructive actions | `--error` | #ff6b6b | #cf222e |

New variables this set adds, valid in both themes:

| Variable | Value | Use |
|----------|-------|-----|
| `--space-1` to `--space-6` | 0.25rem, 0.5rem, 0.75rem, 1rem, 1.5rem, 2rem | Every gap and padding in fleet styles is one of these six |
| `--fleet-sidebar-width` | 17rem by default | Set by the shell script when the operator drags the sidebar edge |
| `--chart-1` to `--chart-6` | `--accent`, `--success`, `--warning`, `--error`, #a371f7 dark and #8250df light, `--text-secondary` | Chart series, in order. Charts read them at draw time, so a theme change recolours them |

Typography and shape:

| Element | Rule |
|---------|------|
| Font | `--font-ui` for everything, `--font-mono` for identifiers, addresses, versions, hashes and terminal output |
| Base text | 14px, line height 1.5 |
| Object name in the header | 1.25rem, weight 600 |
| Card title, table header, form label | 0.8rem, weight 600, uppercase, letter spacing 0.04em, `--text-secondary` |
| Table cell, tree row | 0.85rem |
| Large figure on a card | 1.75rem, weight 600, tabular figures |
| Card | Background `--bg-secondary`, 1px `--border`, radius `--radius`, padding `--space-4`, gap `--space-3` between its parts |
| Card grid | 12 columns, gap `--space-3`, margin `--space-3` |
| Row heights | Tree row 1.75rem, table row 2.25rem, tab row 2.25rem |
| Focus | 2px `--border-focus` outline on every focusable element. Nothing is reachable by mouse only |

Appearance of the parts an operator recognises first. These were checked
against a screenshot of the reference layout on 2026-11-18 and are binding on
every page.

| Part | Appearance |
|------|------------|
| Header | The darkest surface of the page (`--bg-inset`), full width. Product name at the far left with the sidebar toggle beside it; at the far right the Tasks button as an icon carrying a small dot in the error colour when a task failed, then the account avatar. Nothing in the header is boxed except the search field |
| Sidebar tabs | Two labels in the card title style (uppercase, weight 600, letter spaced), side by side at the top of the sidebar. The active one has the `--bg-surface` background and a 2px `--accent` line under it. The pin control sits at the right end of the same row |
| Tree filter | A full-width field directly under the sidebar tabs, with its placeholder naming the tree and a search icon at its right edge |
| Tree row | Left to right: a chevron when the row has children; the object's icon with a small round state mark overlapping its lower right corner; the name; then, right aligned, a count in a small pill and a three-dot menu control. Thin vertical guide lines in `--border` join a parent to its children. The selected row is a rounded block in `--accent-subtle` spanning the sidebar's width |
| Object header | The object's icon and its name at the left, in the object name style; at the right, the object's primary action as a text link with a leading plus sign, and the Actions menu. A thin `--border` line separates it from the tab row |
| Tab row | Labels in the card title style at 0.85rem. The active tab has the `--bg-surface` background, `--text-primary` text and a 2px `--accent` line under it; the others are `--text-secondary`. A tab that opens outside the fleet mode carries a small external link mark |
| Card | One step lighter than the page (`--bg-secondary` on `--bg-primary`), with a 1px border and rounded corners. The title is at the top left in plain weight 600 text, not uppercase; a count or a short link (for example "Top 5", or a figure in the error colour) sits at the top right on the same line |
| Status donut | A thick ring with the object's icon in its centre. Beside it, a caption in the card title style naming what is counted, then one legend line per state: a round dot in the state's colour, the state word, the count. Under the ring, the caption TOTAL and the figure. Two donuts may share one card, stacked, with a thin line between them |
| Usage bar | Above the bar, a scale reading 0%, 50%, 100% in `--text-secondary`. The bar is a thin rounded track in `--bg-surface` with its filled part in `--accent`. Under it, right aligned, a dot, the name and the percentage. At the foot of the card, pairs of an uppercase caption and a large figure, for example TOTAL USED and TOTAL FREE |
| Table inside a card | Uppercase header labels in `--accent`, rows separated by thin lines, figures right aligned in the monospace font |
| Table section | A tab's content is one or more sections stacked in a single content card. Each section has its title in `--accent` at the top left with a full-width thin `--accent` rule under it, and its creating action at the top right (a text link with a plus sign, or a rounded button with a menu when there are several) |
| Query row | Under the section title: the caption "Filter", a wide text field with a placeholder inviting a query, a bordered Search button, and a text link opening the assisted filter builder |
| Pagination row | Right aligned, both above and below the table: "1 - 24 of 49 objects", then first, previous, next and last controls as double and single chevrons, then "Show by" and a small select |
| Table rows | Header labels uppercase in `--accent`. The first cell holds the object's icon and its name as an underlined link in `--accent`. A state cell is a small round icon in the state's colour followed by the state word. Rows are separated by thin lines, with no zebra striping |
| Row controls | The last column is fixed at the right edge while the others scroll under it, marked by a thin vertical `--accent` line: an eye control that opens the side panel, then a three-dot menu |
| Table actions row | Under the query row, when the table allows selection: the caption "Table actions", then each action as an icon and a word (for example Edit, Delete), dimmed while nothing is selected |
| Selection row | Directly above and below the table, left aligned: "2 selected of 44 objects", then the text links "Select all" and "Unselect all" |
| Header cell | A small icon naming the kind of value (text, state, address, number) before the uppercase label, both in `--accent`. The first header cell is the page's selection checkbox |
| Selected or opened row | The whole row carries the `--accent-subtle` band. It marks the row whose details are in the side panel |
| Side panel content | At its top right, the row's own actions as an icon and a word (Edit, Delete). Below, a stack of small cards, each with a title in weight 600 and rows of a label in `--text-secondary` and a value. A value that is an identifier or an address has a copy control at the row's right edge; a value that is a state has its round icon before the word; an absent value is a dash |
| Buttons | The action that runs the query is a filled button in `--accent`. Secondary actions are bordered buttons with an icon. Creating actions in a section header are bordered buttons with a leading plus sign |
| Side panel | Unpinned by default: with no row open it is absent and the table takes the full width, and a row's eye opens it over the right edge of the content, so a reload of that address reproduces it. A pinned placeholder cost a 22rem column on every table page with nothing in it, which pushed the last columns of the devices table under its fixed controls. The pin control at its top right pins it; pinned, it stays beside the table and with no row chosen shows a centred sentence, "Click the eye to see details", over an illustration. The pin is remembered per browser and applied before the first paint |
| Task and event rows | A list, not a grid: an expand chevron when the row has parts, the name, a small round result mark, a count pill of its parts, then right aligned "Ended 59 minutes ago" in `--text-secondary`, a larger round result indicator, and the eye control |
| Quick info card | Label and value pairs in four columns. Labels are `--text-secondary`, values `--text-primary`. A value that is a state carries its icon; a value that is another object is that object's icon and a link; labels shown as tags are small filled chips |
| Callout inside a card | A box with a 1px border in the warning colour, a round warning icon at its left, a first line in weight 600 and a second line that may hold a link. Used when a card must tell the operator to act |
| Header actions of an object | At the right of the object header: an optional text link, then the main action as a rounded bordered button with a menu chevron, then a three-dot menu for the rest |
| Count beside a title | A small filled round badge in the error colour holding the number, directly after the card title, when the card lists things needing attention |
| "See all" | A small underlined link at the top right of a card whose content is a summary of a longer list |
| Light theme | The page is the light grey of `--bg-secondary`, cards and the sidebar are white (`--bg-primary`), and the header is the same light grey with a thin line under it. Borders are fine and pale. The dark theme inverts the relationship: the page is darkest and cards one step lighter |
| Empty list on a dashboard | A centred illustration with two short lines in `--success`, for example "All good" and "No alarms open". An empty list that is good news says so; it is not left blank and not styled as an error |

### Component set

Each component is one templ component taking one named view struct, with no
inline script or style. `fleet-ui-1` built every one of them in
`internal/component/web/fleetui`. The open children use them as they are or
extend them in place, and none builds a second one.

| Component | Built as | What it shows | Used by |
|-----------|----------|---------------|---------|
| Fleet shell | `shell.templ` | The four regions and the page asset set | Every fleet page |
| Estate tree | `tree.templ` | Nested rows with a chevron, a state icon, a label, a count or badge and a row menu; keyboard movement with the arrow keys | Sidebar |
| Object header | `shell.templ` | State icon, name, state word, task spinner, Actions menu | Every object page |
| Tab row | `shell.templ` | The tabs of the current object, the active one marked, each a link | Every object page |
| Card grid and card | `component_card.templ` | A titled box in the 12-column grid, with a header link to the table behind it | Dashboards |
| Status donut | `component_donut.templ` | A ring split by state with a legend of word, count and link | Dashboards |
| Usage bar | `component_usage.templ` | One labelled bar with value and maximum; turns `--warning` at 80% and `--error` at 90% | Dashboards, System tab |
| Stacked bar | `component_usage.templ` | One bar split by category with a legend | Dashboards |
| Figure tile | `component_card.templ` | One large figure with a caption and an optional trend line | Dashboards |
| Line chart | `component_card.templ` and `assets/fleet-chart.js` | A time series drawn with the vendored uPlot, with a range selector | Dashboards, device tabs |
| Query bar | `component_table.templ` | A filter text box, assisted filter menus that write into it, a saved filter menu, the count of matches | Every table |
| Bulk bar | `component_table.templ` | The number of selected rows and the actions valid for them | Tables with selection |
| Table | `component_table.templ` | Columns, sortable headers, flags, cells, row actions, empty state with headers visible | Every table |
| Pagination | `component_table.templ` | First, previous, next, last, "x to y of z", page size 25, 50 or 100 | Every table |
| Side panel | `component_panel.templ` | Tabs, key and value rows, tools, a close link | Tables |
| Key and value list | `KeyValueList` in `component_panel.templ` | Labelled values, each with a copy control where the value is an identifier | Side panel, System tab |
| Tag | `component_action.templ` | One label as `key=value`, removable where the operator may edit it | Tables, side panel |
| State hero | `component_hero.templ` | A centred icon, a sentence and one action, for the states in the table below | Every pane |
| Toast | `component_toast.templ` | A short message with a level and an optional link | Shell |
| Confirm dialog | `component_toast.templ` | The action, its targets and a confirm control; a destructive action also asks the operator to type the target's name or the count | Destructive actions |
| Task panel | `component_task.templ` | Tasks by state with counts, each with progress and a link | Header |
| Terminal | `component_terminal.templ` | The web CLI | Console tab |
| Diff view | `Diff` in `component_terminal.templ` | A read-only difference in two columns | Config tab |

The fleet pages do not use the components of the web package with a like name,
`component_detail_kv.templ` and `component_diff_modal.templ`. The device editor
that `fleet-ui-6` mounts is the web package's own editor, so it may show its
commit difference in that package's overlay.

### States every pane must show

A pane never renders blank. Each of these states is a State hero or a table
empty state naming what is missing and the next action.

| State | Sentence shape | Action offered |
|-------|----------------|----------------|
| Loading | Skeleton rows or a skeleton card, never a spinner alone | None |
| No data | "No devices match this filter" | Clear the filter |
| Nothing configured | "No template is declared on this hub". A hub that declares no device serves no fleet page at all (AC-10) | Link to the administration page that adds one |
| Device offline | "edge-lon-04 has been offline since 14:02. The values below were reported then" | Open the device's tasks |
| Not supported by the device | "This device runs a version that does not answer this view" | Show the device's version |
| Not available on the hub | The view "is not available on this hub yet", when the part that supplies it is not registered (`fleet-ui-2`) | None |
| Relay refused | The device's own refusal, word for word, including the configuration line that grants the relay | Copy the line |
| Unauthorized | "Your profile does not allow this view" with the profile name | None |
| Failed | What failed and the command that shows the same data at the CLI | Retry |
| Stale | A banner over the content: "Live updates stopped at 14:02" | Reconnect |

## Required Reading

### Architecture Docs
- [ ] `plan/design/web-operator-workbench-definition-of-good.md` - the owner's rulings on the web interface
  → Decision: rule 0 named three peer web modes. The owner agreed on 2026-11-18 to a fourth, Fleet, on a hub, and the page records it
  → Constraint: named data defaults to a table; status uses words plus restrained indicators, never colour alone
  → Constraint: the browser submits tool identifiers and context, never raw operational command text, outside the CLI mode
  → Constraint: a design that renders unbounded data in one page, shows stale state as live, or makes a destructive action look routine is rejected
  → Constraint: "A dashboard that hides configuration detail behind vague health cards" is named as not good, so every card carries a count and a link to the table behind it
  → Constraint: a feature-owned page is registered by its owner, never added to a central switch
- [ ] `docs/architecture/web-interface.md` - routes, authentication, security headers, the event broker
  → Constraint: new routes must not collide with `/show/`, `/fragment/`, `/config/`, `/cli`, `/admin/`, `/tools/`, `/login`, `/assets/`, `/events`, `/l2tp/`, `/ospf`; the `/fleet/` prefix belongs to this set
  → Constraint: the content security policy sets `style-src 'self'` and `script-src 'self'`, so no `style` attribute and no inline script appears in markup
  → Constraint: every mutation passes the same-origin wrapper and the edit authorization check that existing routes use
  → Constraint: the event broker has no topics: a broadcast reaches every client, so per-view data must not use it
- [ ] `docs/architecture/web-components.md` and `docs/architecture/web-workbench-pages.md` - the reusable components
  → Decision: tables reuse the fleet table component and the side panel reuses the fleet panel component
  → Constraint: the tree, the tab row, the card grid and the query bar are the shared components of the fleet package, built by `fleet-ui-1`
  → Decision: a per-subject live feed follows the L2TP quality feed, a stream per connection, because a broadcast "would leak one subscriber's data to another"
  → Decision: chart colours are custom properties read at draw time, as the L2TP chart does
- [ ] `plan/post-release/features/spec-web-plugin-extension-registry.md` - how a feature registers its interface
  → Constraint: its contribution registry is still in design and does not exist; what exists is `RegisterWebRoute`, which the fleet pages use
  → Constraint: a second page registry beside it is refused; when that spec lands, the fleet pages move onto it
- [ ] `docs/architecture/fleet-config.md` - the managed channel
  → Constraint: nine verbs exist, for configuration, holds, ping, device reports and audit receipts; the hub can call a device, and the device answers hub requests one at a time
  → Constraint: `pkg/fleet` is public API, so a new verb is a contract change made with that page
- [ ] `ai/patterns/web-endpoint.md` - what a new page owes
  → Constraint: a handler file, a templ component with a named view struct, route registration, a JSON form of the same data, and tests under `test/web/`

**Key insights:**
- The hub holds the registry, the device reports, the metric history, the alarms and the audit trail today, and answers each through a command. The relay, the templates and the rollouts are still open in `fleet-9`, `fleet-2` and `fleet-5`.
- Reuse covers tables, side panel, key and value lists, terminal, diff and themes. The tree, the tab shell, the card grid and the query bar are the shared components `fleet-ui-1` added.
- All state is read through the command dispatcher (`show fleet ...`), so every page has a CLI equivalent and the same authorization.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/web/ui_mode.go` - selects the web mode from `ze.web.ui-mode` and the `ze-ui-mode` cookie; knows `finder` and `workbench`
- [ ] `internal/component/web/webroute.go` - `RegisterWebRoute` lets a package register a route with its wrapper, builder and enabling condition
- [ ] `internal/component/web/workbench_table.go` and `workbench_detail.go` - the table and side panel view structs
- [ ] `internal/component/web/workbench_sections.go` - the two-level workbench navigation, listed by hand
- [ ] `internal/component/web/sse.go` - the event broker: 100 clients, 16 buffered events each, broadcast or one user
- [ ] `internal/component/web/auth.go` - session cookie and security headers
- [ ] `internal/component/web/page_system.go` - `CollectFleetPeers` renders a selector of links to other devices' own addresses
- [ ] `internal/component/web/assets/style.css` - the theme variables, in a dark default and a light override
- [ ] `internal/component/web/fleetui/register.go`, `source.go` and `pages.go` - the built fleet pages, which mount only while a source is registered; the sample source is the only one today
- [ ] `internal/component/managed/hub/managed_serve.go` - the hub side of the managed channel: sessions bounded by the declared clients, the device registry and the reports
- [ ] `internal/component/managed/client.go` - the device side: a serial loop for hub requests, unknown verbs dropped without an answer
- [ ] `pkg/fleet/envelope.go` - the nine verbs of the managed channel

**Behavior to preserve:**
- The CLI, YANG editor and workbench modes, their routes and their appearance, on a device and on a hub
- The session, authorization and audit path of the existing web server
- The managed channel's existing verbs and their meaning
- The existing theme variables and their values
- The selector of links to other devices' own addresses, which stays in the workbench

**Behavior to change:**
- A hub offers a fourth web mode, Fleet, under `/fleet/`
- Serve the fleet shell through the registered /fleet/ portal on an enabled hub.
- The one-line web views listed in the `fleet` children are specified here instead

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Web route registration | `internal/component/web/webroute.go`, RouteDeps; fleetui/register.go, mustRegisterRoute | The hub supplies Dispatch and Authorizer; fleet route builders currently discard RouteDeps and read the mounted source. | UI-2 composes live source parts with these dependencies and derives identity from each wrapped request, without sharing an account across requests. |
| Web mode selection | `internal/component/web/ui_mode.go`, GetUIMode | Selects the existing web shell. | Preserve current mode selection. UI-2 adds Fleet to the mode switch as a registered entry that links to the fleet routes. |
| Command dispatcher | `internal/component/plugin/dispatch.go`, `CommandDispatcher` | Runs a command for a caller with authorization and audit; every web read uses it | Extends: fleet pages read `show fleet ...` through it; the relay of `fleet-9` supplies a dispatcher of the same type bound to one device |
| Fleet table and side panel | `internal/component/web/fleetui/table.go`, QueryDevices; page_devices.templ | The built fleet package filters, sorts and pages the estate. | UI-2 supplies real device data to those components. |
| Fleet theme | `internal/component/web/fleetui/assets/fleet-shell.css` | Defines the fleet shell and its chart colours. | Keep this theme for live pages. |
| Fleet charts | `internal/component/web/fleetui/assets/fleet-chart.js`, handler_chart.go | Draws bounded chart data with uPlot. | UI-3 supplies authorized live history and preserves gaps. |
| Per-connection live feed | `internal/component/web/fleetui/handler_events.go` and source_events.go | Delivers scoped fleet events. | UI-9 connects the live event producer and retains per-request authorization. |
| Event broker | `internal/component/web/sse.go`, `EventBroker` | Broadcasts configuration and log events to every client | Does not apply to per-view data: a broadcast would send one view's devices to every client. Still used for hub-wide notices |
| Fleet notices | `internal/component/web/fleetui/component_toast.templ` and the fleet event stream | Render notifications on the fleet shell. | UI-9 connects authorized events and critical alarm notifications. |
| Fleet device actions | `internal/component/web/fleetui/handler_action.go`, device-tool | Validates a registered action before invoking the source. | UI-4 connects selected actions to the authorized device relay. |
| Fleet console | `internal/component/web/fleetui/component_terminal.templ`, handler_device_console.go | Renders the terminal for one target device. | UI-4 extends the existing finite command path with live relay responses. |
| Contribution registry for workbench pages | `plan/post-release/features/spec-web-plugin-extension-registry.md` | In design; not built | Does not apply yet: fleet pages use `RegisterWebRoute` now and move onto the registry when it exists |
| Selector of other devices' addresses | `internal/component/web/page_system.go`, `CollectFleetPeers` | Links to each device's own interface from configured addresses | Does not apply: it links out and holds no state. The fleet device header offers the same link when an address is configured |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | The web and command presentations read facts through the registered operation under the caller’s identity. |
| `docs/architecture/fleet-interface.md` | A source answers facts, the package derives | the // Design: page of internal/component/web/fleetui/source.go | "A source answers facts only" | agrees | Use caller-scoped source facts and the shared derivations to keep rows, totals and linked detail views consistent. One child departs from this in one place: `fleet-ui-3` lets the history part answer the coverage and the extremes of each period with its values. Its own row for this section says "departs" and why. |
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Adding a command to one interface by hand is the defect." | agrees | The fleet view consumes registered operations. Each operation is implemented by the owner of its data. |
| `docs/architecture/web-interface.md` | Component Structure | the // Design: page of internal/component/web/ui_mode.go | "Every page, fragment and editor is a templ component." | agrees | Use the current fleet templates and fragment handlers for page rendering. |
| `docs/architecture/web-components.md` | Design Principles | the // Design: page of internal/component/web/workbench_table.go | "Server renders HTML, HTMX handles interaction." | agrees | Retain templ components for fragments and navigation. The client requests updates from the authorized view. |
| `docs/architecture/testing/runner-architecture.md` | Web test format (`.wb`) | the page describing test/web/fleet-*.wb | "Web tests live in `test/web/*.wb`" | agrees | Every browser test of this set is a `.wb` case there, and managed behavior is proven by the `.ci` cases of `test/managed/`. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | `ze_fleet_ui` is an opt-in tag outside `feature-gates.txt`. A default ze carries the commands and none of the pages. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | This set changes no looking glass setting. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | The fleet routes use the login and the session cookie of the web UI and add no second login. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication" | agrees | The JSON form of a fleet page sits behind the authentication and the authorization of the page itself. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | Every read and action dispatches as the signed-in user, whose profile the dispatcher enforces. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The web UI always requires a login, while a looking glass may be served open" | agrees | The fleet pages are part of the web UI and sit behind its login. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | This set adds no authentication mode and no leaf that holds a web secret. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No fleet page, fragment or event stream is served by the looking glass. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | This set adds no route to that API. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/source.go | "The proposed alarm defaults apply together. A missing relay grant stays visible while the device is offline. A measured alarm uses its existing threshold duration after reconnect. Causes match within one device. Thomas selected “Use all three defaults”." | agrees | A relay grant is independent of connectivity. Use the hub’s cause result for one device and its configured resource duration. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/source.go | "Thomas chose the following rule for Resource high at reconnect. “End the old occurrence. Show a new alarm only if fresh samples qualify.”" | agrees | A reconnect ends the old resource occurrence. Its historical opening and clearing survive, and any new qualifying interval has its own identity. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/source.go | "When a critical alarm becomes visible again after its cause clears, show its toast to an authorized viewer of the affected device. Thomas selected “Show the critical toast”." | agrees | The post-release notification provider checks visibility before delivering the critical recovery toast. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/source.go | "For Force complete on a staged rollout, Thomas chose “Leave unstarted devices on their prior version”." | agrees | The rollout result distinguishes devices admitted to the change from devices that keep their prior version. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/source.go | "Thomas chose “Add the device Alarms tab”. The post-release device page offers the same authorized alarm rows as the device filter on the estate or group Alarms tab." | agrees | The shared device navigation includes its Alarms tab and uses the same authorized device filter as the estate view. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A browser request to `/fleet/...` on the hub's web server, carrying the existing session cookie
- A live event from the hub: a device changes state, a task progresses, an alarm opens or clears

### Transformation Path
1. The web server authenticates the session and authorizes the route, as for every existing route.
2. The fleet handler parses the URL into an object (estate, group node or device), a tab and view state.
3. The handler reads data through the command dispatcher: registry, inventory, health, alarms, tasks and history through `show fleet ...` on the hub; live device state through the relay dispatcher bound to the device.
4. The handler builds a named view struct and renders the shell, or a fragment when htmx asked for one.
5. The browser opens the event stream for its view; the hub writes an event when something in that view changes, and htmx swaps the fragment the event names.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Browser to hub web server | HTTPS, session cookie, htmx requests and server-sent events | No |
| Fleet pages to hub fleet state | The command dispatcher, `show fleet ...` with JSON answers | No |
| Hub to device | The managed channel, through the relay verbs of `fleet-9` | No |
| Fleet pages to hub configuration | The existing per-user editor and commit path, for labels, tree views and device configuration | No |

### Changed-Wire Census

This umbrella changes no wire. It specifies markup, URLs and the composition of
pages over commands. The wires the interface depends on are changed and
censused in the specs that own them: the report and history verbs in
`spec-fleet-8-metric-history` (`docs/architecture/fleet-config.md`, "Device metric sampling and hub-side history"), the relay verbs in
`spec-fleet-9-device-command-relay` (closed 2026-12-31; documented in `docs/architecture/fleet-config.md`), and the
`show fleet` answer shapes in
`spec-fleet-1-device-registry` (`docs/architecture/fleet-config.md`) and
`spec-fleet-4-inventory-health` (`docs/architecture/fleet-config.md`, "Inventory and health reporting").
Each open child of this set censuses the answers and page wires it changes.

**Search evidence:** the verb constants of `pkg/fleet/envelope.go` were read: nine, for configuration (`config-fetch`, `config-changed`, `config-ack`, `config-held`), `ping`, the device reports (`inventory-report`, `health-report`, `sample-report`) and the audit receipts (`fleet-audit-receipts`). The fleet commands the pages read are registered in `internal/component/managed`, for example `cmd_devices.go` and `cmd_reports.go`. This umbrella changes none of them. Positive control: `pushConfigChanged` and `handleHubRequestWithDrift`, the two ends of one existing verb, are the rows below.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Managed channel verbs | writer | `internal/component/managed/hub/managed_serve.go`, `pushConfigChanged` | Read: sends `config-changed` with a 10 second deadline | Preserved unchanged by this set; extended by the open `fleet` children |
| Managed channel verbs | reader | `internal/component/managed/client.go`, `handleHubRequestWithDrift` | Read: handles hub requests in one loop, drops unknown verbs | Preserved unchanged by this set; changed by `fleet-9` |

### Integration Points
- `RegisterWebRoute` - the fleet package registers its routes and their enabling condition
- The registered fleet portal enables the shell without adding a configuration mode.
- `CommandDispatcher` - every read and every action
- the fleet table component, the fleet panel component - table and side panel
- The per-user editor and commit bar - label and configuration edits

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every read is a command through the dispatcher; no fleet page imports the managed server package |
| No unintended coupling (components stay isolated) | Yes | Shared components carry no fleet knowledge; fleet pages live in their own package |
| No duplicated functionality (extends existing, does not recreate) | Yes | The Existing Mechanisms table names what each part extends |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Not applicable: no wire encoding path is touched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Routes register through `RegisterWebRoute`; tabs and cards are registered entries, so a later feature adds a device tab or a card without editing the shell |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Fleet routes and provider parts are registered. Mounting depends on the source and build tags. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The registry, inventory and health data of `fleet-1` and `fleet-4` are reachable as `show fleet ...` commands with JSON answers | Both are built, and `internal/component/managed` registers the commands | Pages have no data source and must wait or read state another way | The wiring tests of `fleet-ui-2` and `fleet-ui-3` | unvalidated |
| A-2 | A script may set a custom property on an element through the object model under the current content security policy | The policy restricts markup attributes and inline blocks, not script-driven style changes | The sidebar cannot be resized by dragging and falls back to three fixed widths | A browser test in `fleet-ui-1` that drags the edge and reads the width | unvalidated |
| A-3 | An estate is at most a few thousand devices | `fleet-0` targets 10 to 1000 instances | The tree and the status counts need server-side windowing beyond what is specified | A page test with 2000 devices in `fleet-ui-2` | unvalidated |
| A-4 | A device and its hub may run different Ze versions | Devices are upgraded in stages | If versions are always equal, the "not supported by the device" state is dead code | Owner confirmation at the `fleet-ui-4` design gate | unvalidated |
| A-5 | Operators accept Ze's density in a layout they know from a more spacious tool | Owner decision of 2026-11-18 | Pages feel cramped and a comfortable density setting is added | Owner review of the first rendered pages of `fleet-ui-1` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A page is built before its data: `fleet-2`, `fleet-5` and `fleet-9` are designed and not built | A child reaches implementation with its dependency unbuilt | The prototype needs none of them. Each later child names its dependency, and the part of it that waits is not started before it |
| R-8 | The sample answers and the real command answers diverge, so a page that worked in the prototype breaks when made functional | A `fleet` child designs an answer shape unlike the sample | The registered command decides the shape. The child that connects a page maps the answer to the source part, and changes the samples in the same work |
| R-9 | Sample data reaches an operator as if it were real | A shipped build renders a sample device | The sample source is behind a development-only build tag, and a test of every shipped flavour proves it is not linked |
| R-2 | Children drift apart visually | A child adds a colour, a spacing value or a component of its own | The token and component tables here are closed lists; a child that needs more amends this umbrella first. A style test refuses a literal colour in fleet styles |
| R-3 | A dashboard becomes decoration | A card shows a figure with nothing behind it | Every card carries a link to a filtered table; the card component refuses to render without one |
| R-4 | One slow or offline device stalls a page that shows many | An estate page takes as long as its slowest device | Estate and group pages read only hub-held state. Only device pages use the relay, each card or tab loading on its own with its own failure state |
| R-5 | A view's live events reach another operator who may not see those devices | An event stream carries a device outside the operator's view | The stream is per connection and filtered to the view and to the operator's authorization; no fleet data uses the broadcast broker |
| R-6 | A tree with thousands of rows is slow to render and to filter | The tree fragment exceeds a few hundred kilobytes | Branches below the second level load on expansion; the filter runs on the server |
| R-7 | The fourth mode confuses an operator on a plain device | The mode switch offers Fleet where no hub runs | The mode is registered with an enabling condition and is absent from the switch on a device |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Nothing on a device. On a hub, the fleet pages mislead or fail; the three existing modes and the managed channel are untouched |
| How is it reverted? | The fleet package is one registration; removing it removes every fleet route. The shared components stay harmless |
| Who else touches this path? | `spec-web-plugin-extension-registry.md` (page registration), the `fleet` children (data, and the web parts of `fleet-2` and `fleet-5`) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Development build started in prototype form, browser opens `/fleet/` | → | Fleet shell renders the sample estate | `test/web/fleet-prototype-renders.wb` |
| Browser opens `/fleet/` on a hub | → | Fleet shell renders with the estate tree of the real estate | `test/web/fleet-estate-live.wb` |
| Browser opens `/fleet/` on a daemon that serves no managed client | → | The answer is 404 with a message that says why, and the mode switch omits Fleet | `test/web/fleet-absent-on-device.wb` |
| Operator selects a device in the tree | → | Device page renders its header and tab row | `test/web/fleet-tree-selects-device.wb` |
| Operator filters the devices table | → | The table shows only matching rows and the URL carries the filter | `test/web/fleet-devices-filter.wb` |
| A device goes offline | → | Its tree row and table row change state without a reload | `test/web/fleet-live-device-state.wb` |
| Operator opens a device's Console tab | → | A command typed there runs on that device | `test/web/fleet-device-console-live.wb` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A hub with managed devices; an operator signs in | The Fleet mode is offered and opens on the estate dashboard, inside the shell described here | The CLI, YANG editor and workbench modes stay offered: they remain the interface to the hub itself |
| AC-2 | Any fleet page | The page is reproduced by its URL, including filter, sort, page, selected row, chart range and tree view | Sidebar width, pin state, and the chosen columns of the devices table with their order (`fleet-ui-2` AC-18) stay per browser, not in the URL: they are a preference, not a view |
| AC-3 | Any fleet page, in both themes | Every colour comes from a theme variable and every gap from the spacing variables | The L2TP colour variables stay as they are: they belong to another feature |
| AC-4 | Any pane with no data, no permission, an offline device or a failed read | The pane shows the matching state from the states table, naming what is missing and the next action | Skeleton placeholders remain permitted while loading, because they are replaced as soon as data arrives |
| AC-5 | Any device state shown anywhere | The state is written as its word beside its icon | Colour remains as a second cue, because it speeds scanning for operators who see it |
| AC-6 | A page showing many devices | The page reads hub-held state only and renders in bounded time whatever the devices' reachability | Device pages still depend on the device, because they show live device state |
| AC-7 | A viewport narrower than 60rem | The sidebar overlays, grids become one column and the side panel takes the full width; every control stays reachable | No further breakpoints, because one switch is what the layout defines |
| AC-8 | Keyboard only | Every control is reachable and operable, with a visible focus outline | Dragging the sidebar edge stays pointer-only, because the width is also adjustable from the keyboard on the handle |
| AC-9 | An operator whose profile does not allow a view or an action | The server refuses it and the page shows the unauthorized state; the control is not shown | A hidden control remains refused on the server, because hiding is not authorization |
| AC-10 | A daemon that serves no managed client | No fleet route answers and the mode switch omits Fleet | The three existing modes stay, unchanged |
| AC-13 | A build without the `ze_fleet_ui` tag, which is every default `ze` | The build compiles in every flavour, no fleet route, mode, asset or interface-only configuration exists, and always-on code imports nothing from the fleet package | The fleet commands remain, because they manage the estate without the interface. The shared components in the web package remain, because they carry no fleet knowledge and the workbench may use them |
| AC-11 | A development build started in prototype form | Every page of this set opens and responds to the interactions listed for the prototype stage, on the sample estate | Actions that would change the estate stop at a toast, because the prototype exists to judge the interface, not to act |
| AC-12 | Any shipped build | The sample source and its sample answers are not linked | None: sample data in a shipped build would be shown as real |

### Owner of each criterion

Each criterion has an owner, whose work packages prove it. An umbrella criterion
closes when every test in its row is green.

| AC | Owner | Test |
|----|-------|------|
| AC-1 | `fleet-ui-2`, package 9a for the mode switch and package 4 for the real hub | `TestModeSwitchListsRegisteredMode`, `test/web/fleet-estate-live.wb` |
| AC-2 | Built by `fleet-ui-1`. `fleet-ui-2` keeps it over its own filters and columns (packages 7a to 7c), `fleet-ui-3` over the chart range, `fleet-ui-9` over the filters of the alarm lists, `fleet-ui-6` over the audit filter and the selected rollout | `TestFleetURLRoundTrip`, `test/web/fleet-devices-filter.wb`, `test/web/fleet-device-columns.wb`, `test/web/fleet-dashboard-history.wb`, `TestAlarmCountsMatchTheirRows`, `TestAuditFilterWalksHubPages`, `test/web/fleet-rollout-live.wb`, which selects a rollout and loads its address again |
| AC-3 | Built by `fleet-ui-1`. The test reads every style file of the package, so it judges what each later child adds | `TestFleetStylesUseVariablesOnly` |
| AC-4, no data | `fleet-ui-2`, for data the hub does not have, on every page that is registered | `TestEveryAbsentPartRendersNotAvailable` |
| AC-4, a failed read | Built by `fleet-ui-1` for the state and its command. `fleet-ui-2` for each registered part that fails | `TestFleetRegisteredPageFillsTheShell`, the failing case of each part in `TestEveryAbsentPartRendersNotAvailable` |
| AC-4, no permission | Built by `fleet-ui-1` for the state of a page. `fleet-ui-2` package 3 for a read the dispatcher refuses. `fleet-ui-4` for the tabs of a device and the Console. `fleet-ui-6` package 6a for the address of an add form (`id=add`) on an administration page | `TestFleetRegisteredPageFillsTheShell`, `TestEstatePartDispatchErrorIsOperatorError`, `TestDeviceViewFailureStates`, `TestConsoleClassAndMode`, `TestAdminPagesHideChangesWithoutRight` |
| AC-4, offline | `fleet-ui-4`, for a device that is offline or does not answer | `TestDeviceViewFailureStates` |
| AC-5 | Built by `fleet-ui-1`. The golden files of the pages hold the word beside each mark | `TestDeviceDisplayStatePrecedence`, `TestStateWordsAndKeys` |
| AC-6 | `fleet-ui-2`, package 11 for the tree and the devices table. `fleet-ui-3` for the dashboards | `TestFleetPagesP95At2000Devices`, `TestFleetHistorySetQueryCost` |
| AC-6, the Alarms list | `fleet-ui-9`, packages 7 and 13a. The hub holds the open alarms and sets no total for them. `show fleet alarm` answers them in pages of at most 1,024. The activity part reads every page of one snapshot (package 7), and the table draws one page of rows. Package 13a measures the time on 2,000 devices | `TestActivityPartSaysWhatIsMissing` with more than 1,024 alarms, `TestFleetAlarmsListP95At2000Devices` |
| AC-6, the Tasks and Rollouts lists | `fleet-ui-9` package 1a for the tasks: the hub keeps at most 512 in all. `fleet-5` package 13 for the rollouts: the hub keeps at most 128 in all, and `fleet-ui-6` package 4b draws them | `TestTaskBoundsRefuseOrJoin`, `TestRolloutPartAnswers` |
| AC-6, administration | `fleet-ui-6`, package 6a for the pages that list every device or label, and package 5 for the audit page | `TestAdminDeviceListsArePaged`, `TestAuditFilterWalksHubPages` |
| AC-7 | Each child for its own pages | `TestFleetPagesNarrowAndKeyboard`, narrow cases: see "The shared browser check" |
| AC-8 | Each child for its own pages | `TestFleetPagesNarrowAndKeyboard`, keyboard cases |
| AC-9 | Each child for the controls it makes real: see "Controls an account may not use" | `TestBulkActionsHiddenWithoutRight` and `TestAddDeviceHiddenWithoutRight` in `fleet-ui-2`, `TestTaskControlsHiddenWithoutRight` in `fleet-ui-9`, `TestAdminPagesHideChangesWithoutRight` in `fleet-ui-6`, and the other tests that section names |
| AC-10 | `fleet-ui-2` AC-20, packages 3b and 9a | `TestFleetServedOnlyWithDeclaredDevices`, `test/web/fleet-absent-on-device.wb` |
| AC-11 | Built by `fleet-ui-1`. Every later child keeps the sample browser suite green | `test/web/fleet-prototype-renders.wb` |
| AC-12 | Built by `fleet-ui-1` | `TestShippedZeLinksNoFleetSample` |
| AC-13 | Built by `fleet-ui-1`. `fleet-ui-2` package 5c adds the schema of the fleet pages to what the test refuses | `TestShippedZeLinksNoFleetSample` |

**The shared browser check.** AC-7 and AC-8 are true of a page, so the child
that finishes a page proves them for it. One test does this for all of them:
`TestFleetPagesNarrowAndKeyboard`, in
`internal/component/web/testing/fleet_pages_integration_test.go`. `fleet-ui-2`
creates it in its package 10a. It serves the fleet pages over the sample estate
and opens each address of one list in a real browser, twice.

| Pass | What it judges on each address |
|------|--------------------------------|
| Narrow, 900 pixels wide | The page itself does not scroll sideways. The sidebar lies over the content, a card grid has one column, and an open side panel is as wide as the window. Every control can be brought into the window, inside a table that scrolls sideways if need be |
| Keyboard, 1280 pixels wide | Every control takes the focus by Tab, or by the arrow keys inside a tree or a menu, and shows an outline. The element an entry names is operated with the keyboard, and its effect is seen |

The test compares its list with the page registry. A registered page that is not
in the list fails it, unless the page is on an open list that names the child
that owns it. `fleet-ui-2` writes both lists, `fleet-ui-9`, `fleet-ui-3`,
`fleet-ui-4` and `fleet-ui-6` each move their own pages from the open list to
the first, and the last package of `fleet-ui-6` deletes the open list.

| Child | Package | Pages it adds |
|-------|---------|---------------|
| `fleet-ui-2` | 10a | The estate and group Devices tabs with the side panel, the tree and the column menu |
| `fleet-ui-9` | 14, and 15b for the menu and the dialog of Run diagnostic | The Alarms and Tasks tabs, `/fleet/tasks/` and the task panel |
| `fleet-ui-3` | 10 | The estate, group and device dashboards |
| `fleet-ui-4` | 12 | The System, Interfaces, Routing, Logs and Console tabs |
| `fleet-ui-6` | 8 | The Config and Rollouts tabs and the administration pages |

**Controls an account may not use.** The page asks for the same right the server
asks before it acts, and leaves the control out when the answer is no. The
server still refuses each request, because hiding is not authorization.

| Child | Controls | Test |
|-------|----------|------|
| `fleet-ui-2` | Add label, Remove label, Push config. Add device, the header action of every estate page (package 8b) | `TestBulkActionsHiddenWithoutRight`, `TestAddDeviceHiddenWithoutRight` |
| `fleet-ui-9` | Cancel, Retry, Run diagnostic | `TestTaskControlsHiddenWithoutRight` |
| `fleet-ui-4` | The tools of a row. Operate in the Console tab | `TestDeviceToolRequests`, `TestConsoleClassAndMode` |
| `fleet-ui-6` | The edit controls of the Config tab, with Keep, Restore and Return to template (package 3f), the controls of a rollout. Every change control of the administration pages: devices, labels, tree views, templates, access, history and settings (packages 6a, 6b and 7b) | `TestConfigTabReaderSeesNoEditControl`, `TestRolloutControlsPerState`, `TestAdminPagesHideChangesWithoutRight` |

`TestAddDeviceHiddenWithoutRight` and `TestAdminPagesHideChangesWithoutRight`
walk the page registry, so a page registered later is judged without a list.
`fleet-ui-3` has no row: a dashboard draws no control that changes something. A
saved filter is the state of the account that saved it, so it needs no right on
the configuration.

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Opens the hub, sees the estate at a glance, and finds the devices that need attention | Session, fleet shell, estate dashboard cards, link to the filtered devices table | `test/web/fleet-estate-to-failing-devices.wb`, and `test/web/fleet-dashboard-history.wb` for the charts of the estate |
| 2 | Finds one device by typing part of its name and opens it | Tree filter, device page | `test/web/fleet-tree-selects-device.wb` |
| 3 | Checks a device's peers and interfaces without leaving the hub | Device tabs, relay dispatcher, device | `test/web/fleet-device-live.wb` |
| 4 | Runs a command on a device from the browser | Console tab, relay dispatcher, device | `test/web/fleet-device-console-live.wb` |
| 5 | Labels a set of devices and sees the tree regroup | Devices table selection, bulk action, hub editor, commit, tree | `test/web/fleet-labels-commit.wb` |
| 6 | Watches an operation across many devices finish or fail | Action, task, task panel, live events | `test/web/fleet-task-progress.wb` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestFleetURLRoundTrip` | `internal/component/web/fleetui/url_test.go` | A parsed fleet URL renders back to the same URL | |
| `TestDeviceDisplayStatePrecedence` | `internal/component/web/fleetui/state_test.go` | The display state follows the precedence table | |
| `TestFleetStylesUseVariablesOnly` | `internal/component/web/fleetui/style_test.go` | Fleet styles hold no literal colour and no spacing outside the six spacing variables | |
| `TestFleetRoutesAbsentWithoutSource` | `internal/component/web/fleetui/register_test.go` | The fleet routes are disabled without a linked source. | |
| `TestShippedZeLinksNoFleetSample` | `cmd/ze/fleet_sample_absent_test.go` | AC-12 and AC-13: a shipped `ze` links neither the interface nor the sample packages | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Page size | 25, 50, 100 | 100 | Any other value falls back to 50 | Any other value falls back to 50 |
| Sidebar width | 12rem to 28rem | 28rem | Clamped to 12rem | Clamped to 28rem |
| Page number | 1 to last page | Last page | 0 shows page 1 | Beyond the last page shows the last page |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fleet-prototype-renders` | `test/web/fleet-prototype-renders.wb` | In prototype form, every page opens on the sample estate | |
| `fleet-estate-live` | `test/web/fleet-estate-live.wb` | The operator opens the hub and sees the shell and the tree of the real estate | |
| `fleet-absent-on-device` | `test/web/fleet-absent-on-device.wb` | On a daemon that serves no managed client, no fleet page or mode exists | |
| `fleet-tree-selects-device` | `test/web/fleet-tree-selects-device.wb` | Selecting a device opens its page | |
| `fleet-devices-filter` | `test/web/fleet-devices-filter.wb` | Filtering narrows the table and survives a reload | |
| `fleet-live-device-state` | `test/web/fleet-live-device-state.wb` | A state change appears without a reload | |
| `fleet-device-console-live` | `test/web/fleet-device-console-live.wb` | A command runs on the chosen device | |
| `fleet-estate-to-failing-devices` | `test/web/fleet-estate-to-failing-devices.wb` | A dashboard card leads to the devices it counts | |
| `fleet-device-live` | `test/web/fleet-device-live.wb` | A device's live state is shown through the hub | |
| `fleet-labels-commit` | `test/web/fleet-labels-commit.wb` | A bulk label edit regroups the tree after commit | |
| `fleet-task-progress` | `test/web/fleet-task-progress.wb` | A task's progress and result are visible as they happen | |

`fleet-ui-2` owns AC-10 and `fleet-absent-on-device`, as its AC-20. Its package 3b
builds the condition, asked of the live configuration at each request, and its
package 9a completes the mode switch and the browser test.

## Files to Modify

- `internal/component/web/fleetui/register.go` currently builds handlers with mountedSource() and ignores web.RouteDeps. Fleet UI-2 consumes the injected Dispatch and Authorizer at route build and binds the live source parts to the authenticated request at dispatch time. The registered mutation and read wraps still apply.
- `internal/component/web/fleetui/source.go` and `internal/component/web/fleetui/pages.go` carry the registered source parts and request account into the child query paths. Retain NewRoutes for the injected in-process source used by the prototype.
- `docs/architecture/fleet-interface.md` tracks live routes, registered providers and the sample-only build. ze_fleet_ui is the opt-in tag of the interface and ze_fleet_ui_sample the development-only tag of the sample source. Both are build constraints outside feature-gates.txt.

## Files to Create

The prototype, sample data, component templates, theme, chart code and demo already exist. Fleet UI-2 through UI-9 name the new provider adapters and their functional fixtures in their own file inventories. This umbrella owns the delivery sequence and cross-child acceptance checks.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Tree views in `fleet-ui-2`, the interface history selection in `fleet-ui-4`, the task and live stream settings in `fleet-ui-9`. Saved filters are per-account state in the hub's store, not configuration (`fleet-ui-2`). No schema in this umbrella itself |
| YANG validation constraints | Yes | In the children that add leaves |
| YANG custom validators | N-A | No leaf here needs more than native constraints |
| CLI commands/flags | Yes | `show fleet alarm` in `fleet-ui-5`, `show fleet task`, `request fleet task` and `request fleet tool`, which starts a diagnostic run on chosen devices, in `fleet-ui-9`, `show fleet device inventory` and `show fleet device health` for every device in `fleet-ui-2`, the three new `limit` keys of `show fleet sample series` in `fleet-ui-3`, and the commands `fleet-ui-4` and `fleet-ui-6` add for their pages; every other read uses commands the `fleet` set owns |
| CLI grammar (keyword before value) | Yes | In the children that add commands |
| Editor autocomplete | N-A | Automatic for the leaves added |
| Functional test for new RPC/API | Yes | The `.wb` tests above and the `.ci` tests of the children |
| Pipe completeness | Yes | Every fleet read is a command answering data, so pipes apply |
| Env var registration | N-A | The portal uses the existing web runtime and feature tags. |
| Doctor check for runtime dependencies | N-A | The interface adds no path, socket, port or binary: it is served by the existing web listener |
| Doctor code per problem class | N-A | The umbrella introduces no runtime dependency. Each provider owns its diagnostics. |
| Prometheus counters/metrics | Yes | Open fleet event streams and fleet page render failures: `fleet-ui-9`, "Two metrics", package 9c |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP wire surface |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/fleet-management.md` gains the interface in its scope |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, in the children that add leaves |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, in the children that add or change commands |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`, in the children that add or change commands |
| 5 | Plugin added/changed? | No | No plugin is added |
| 6 | Has a user guide page? | Yes | `docs/guide/fleet-interface.md`. `fleet-ui-2` creates it and each later child adds its section: see "The guide page of the interface" below |
| 7 | Wire format changed? | No | Owned by the `fleet` children |
| 8 | Plugin SDK/protocol changed? | No | The managed channel is not the plugin protocol |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC behavior |
| 10 | Test infrastructure changed? | Yes | `fleet-ui-2` adds the browser server kind and the stage that test a build with the real source |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md` gains the fleet management interface. `fleet-ui-6` writes it, in its package 8, because that child lands last |
| 12 | Internal architecture changed? | Yes | `docs/architecture/web-interface.md`, `docs/architecture/web-components.md`, `docs/architecture/fleet-interface.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` and `docs/guide/monitoring.md`, in `fleet-ui-9`, package 9c |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/guide/status.md`: its row on fleet management names the commands the children add and the interface. `fleet-ui-6` writes it, in its package 8, because that child lands last |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/fleet-config.md` and `docs/guide/web-interface.md`, checked against the code |

**The guide page of the interface.** `docs/guide/fleet-interface.md` is one page
for the operator, written by several children. The package that finishes a page of
the interface writes its text. A child still documents its commands and settings
in the pages it names itself.

| Child | What it writes in the guide page |
|-------|----------------------------------|
| `fleet-ui-2` | Creates the page: its opening, with the build tag and when a hub serves the interface; finding a device; acting on several devices, Push config included; the mode switch and signing out |
| `fleet-ui-9` | Live updates, notifications, tasks, and the alarm pages |
| `fleet-ui-3` | The dashboards and their charts |
| `fleet-ui-4` | The device tabs and the console |
| `fleet-ui-6` | Device configuration, rollouts, the audit trail and administration |

## Design presentation

### What changes

The approved fleet prototype supplies the routes, components and sample data. The remaining children connect those pages to registered data sources and the hub commands, in the order recorded under "Child specs".

### Before and after

The development build can draw a sample offline device. A functional build draws a declared device from its authenticated hub and reports an unavailable part explicitly. A build without the fleet build tag has none of the routes, and still answers the fleet commands. The commands are built first and the functional pages follow.

### Alternatives set aside

A second UI with a separate model would duplicate the working prototype. A sample fallback on a running hub would report devices that the hub does not manage.

### Documents departed from

None proposed in this spec. Any interface behavior added by Fleet UI-9 follows the decisions on the fleet interface design page.

### Choices for Thomas

The approved prototype and the recorded demo have already landed. Check each remaining child independently against its real data producer.

## Implementation Steps

Each phase is a child spec and keeps that child's number. A child is designed
with the owner before it is implemented, and is not started before the specs it
depends on. Phases 1, 5, 7 and 8 are closed. The open phases are listed in the
order they run.

1. **Phase 1: Interactive prototype (fleet-ui-1, closed 2026-11-19)** -- the mode, the shell, the tokens, the shared components and every page, on sample data
   - Tests: `fleet-prototype-renders`, `fleet-tree-selects-device`, `fleet-devices-filter`, `fleet-estate-to-failing-devices`, the unit tests above
   - Files: `internal/component/web/fleetui/`, the completed fleet components, theme, sample source and its answers
   - Verify: the owner opens the prototype, reviews every page and states his corrections; they are applied and this umbrella is amended. No later phase starts before his approval
2. **Phase 5: The hub alarm list and its commands (fleet-ui-5, closed 2026-11-27)** -- the alarm model, its kinds, `show fleet alarm` and `show fleet alarm history` on every command surface
   - Verify: every condition that needs attention is listed once by `show fleet alarm`, on every command surface
3. **Phase 8: Alarm causes (fleet-ui-8, closed 2026-11-27)** -- an alarm hidden behind its open cause, listed under it, shown again when the cause clears
   - Tests: `test/managed/alarm-hidden-behind-offline.ci`
   - Verify: for a device that goes offline, `show fleet alarm` shows one alarm and marks its other alarms `hidden-behind` it, and component alarms still active return with it while a measured resource alarm requires fresh samples
4. **Phase 2: Tree views and device tables (fleet-ui-2)** -- the registered source parts, label grouping, the devices table, filters, bulk actions, side panel, the mode switch and sign-out
   - Tests: `fleet-estate-live`, `fleet-labels-commit`, `fleet-absent-on-device`, `TestFleetPagesNarrowAndKeyboard`, to which each later phase adds its pages
   - Verify: an operator finds any device by name, label, state or version
5. **Phase 9: Tasks, notifications, live updates and the alarm pages (fleet-ui-9)** -- the task model and its commands, the task panel, toasts, live events, the alarm pages and the hidden form on them, and Run diagnostic, which runs a registered read-only tool on the ticked devices, once `fleet-9` has its batch
   - Tests: `fleet-task-progress`, `fleet-live-device-state`, `fleet-alarm-cause`, `fleet-run-diagnostic`
   - Verify: nothing the hub does to a device is invisible, and a device that goes offline shows one alarm on the pages
6. **Phase 3: Dashboards and charts (fleet-ui-3)** -- the three dashboards
   - Tests: `fleet-dashboard-history`, `fleet-dashboard-live`
   - Verify: every card leads to the rows it counts; charts draw a week of history
7. **Phase 4: Device tabs and console (fleet-ui-4)** -- live device state and the per-device CLI; after `fleet-9`
   - Tests: `fleet-device-live`, `fleet-device-console-live`
   - Verify: a device behind address translation is inspected from the hub
8. **Phase 6: Config, rollout, audit and administration (fleet-ui-6)** -- the remaining fleet views; after `fleet-2` and `fleet-5`
   - Tests: `fleet-config-divergence-live`, `fleet-rollout-live`, `fleet-audit-live`, `fleet-admin-live`
   - Verify: every fleet capability with a CLI command has a page

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every child's pages use only the components and tokens listed here |
| Feature completeness | Every user story has a working path across the children |
| Correctness | A device's display state is the same in the tree, every table, every card and the object header |
| Naming | URL segments and tab names match the tables here exactly |
| Data flow | No fleet page imports the managed server package; every read is a command |
| Operator errors and doctor codes | Every refusal shown in a fleet page carries the fix, and the relay refusal is shown word for word |
| Rule: owner rulings on the web interface | Named data is a table, state is a word, no raw command text leaves the browser outside the Console tab |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Every open child of this set and of the back end has a spec until it closes | `ls plan/post-release/features/spec-fleet-*.md` |
| The fleet mode is offered only on a hub | The fleet browser stage of `fleet-ui-2` over `fleet-estate-live` and `fleet-absent-on-device` |
| Fleet styles hold no literal colour | `TestFleetStylesUseVariablesOnly` |
| The design pages name four modes on a hub | `grep -n "Fleet" plan/design/web-operator-workbench-definition-of-good.md` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | Every fleet route and fragment is authorized on the server; a hidden control is still refused |
| Event stream scope | A stream carries only devices the operator may see |
| Input validation | Device names, label keys and values, filter text and sort keys are validated before they reach a command |
| Command text | No page control sends command text; only the Console tab does, through the CLI path and its authorization |
| Output | Relayed output is bounded, stripped of control sequences and escaped before rendering |
| Destructive actions | Each is confirmed, names its targets and is audited with the hub user |
| Resource use | Tables and trees are bounded on the server; a stream that is not read is closed |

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

- The interface has two speeds. Pages about many devices read what the hub already holds and are fast whatever the devices do. Pages about one device ask that device and can fail. Keeping the two apart is what stops one unreachable device from breaking an estate view.
- The familiar layout is structure, not decoration. What makes it feel known is that the same three things repeat at every level: an object header, the same tab names, the same table stack.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `guard-blocks-its-own-authors-repair.md` | 2026-12-29 | fleet label page: `candidateView` (`internal/component/web/editor_candidate.go`), called by `DropPending` |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| An interactive prototype on sample data comes first, built from the real pages | Static mock-ups or a separate throwaway prototype; building each page against its real data first | The owner judges the look and the feel in a browser before the costly back-end work, and nothing is thrown away: the sample answers sit behind the same source the real commands will, so making a page functional replaces its data and keeps its markup |
| Fleet portal on a hub | Embedding fleet pages in the workbench | A registered portal supplies its own tree and device tabs while preserving the existing mode configuration. |
| Ze's density with the familiar structure | The more spacious density of comparable tools; a per-user density setting | The owner ruled the web interface compact and calm. One density keeps the device and fleet pages one product and halves the pages to test |
| Device tabs render relayed command answers | Proxying each device's own web pages through the hub | Commands answer data with one authorization and audit path and no trust in markup produced by another software version. A proxied page would carry the device's own session, routes and assets through the hub |
| The tree is computed from labels | A stored hierarchy of sites and groups | Labels are already decided as flat pairs. A tree view is an ordered list of label keys, so the same estate can be read by site, by role or by version without changing any device |
| Estate and group pages read hub state only | Asking every device when a page opens | A page over hundreds of devices must not wait for the slowest one |
| A per-connection event stream | The existing broadcast broker | The broker reaches every client, which would show one operator another's devices |
| One opt-in compile tag, `ze_fleet_ui`, for the whole interface, outside `feature-gates.txt` | Reusing `ze_web`; a row in `feature-gates.txt`; one tag per page family; the name `ze_control_ui` | A device build has no use for the fleet pages and should not carry them, so they cannot ride on `ze_web`, and a manifest row would put them in every default build. One tag keeps the gate simple to reason about. The name follows the spec set and the package, as `ze_web` and `ze_lg` follow theirs |
| Fleet shell and components live in fleetui | Changing every workbench component | The fleet package owns the working prototype and UI children extend its components. |

## Known Limitations
- The interface manages one hub. Several hubs seen as one estate is not specified, because `fleet-0` rules out replication between hubs.
- Alarms are conditions that are true now. Acknowledgement, silencing and notification by mail or chat are not specified.
- The more spacious density of comparable tools is not offered.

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
- [ ] AC-1..AC-13 all demonstrated across the children
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test functional web`, the fleet browser stage of `fleet-ui-2`, and the tests each child names
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove` this spec's path only, once every child has closed
