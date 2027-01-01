# Spec: fleet-ui-3 -- Estate, Group and Device Dashboards

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | web, fleet |
| Priority | P3 |
| Subsystem | fleet |
| Release reason | Adds a capability absent from the supported release; existing supported behavior and its obligations remain required. |
| RFC gaps | - |
| Depends | spec-fleet-ui-2-estate-tree-and-device-tables (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`), spec-fleet-ui-9-tasks-notifications-and-alarm-pages (closed 2027-01-01; documented in `docs/architecture/fleet-interface.md`, package 10 only: live updates and the activity part), spec-fleet-4-inventory-health (closed 2026-11-26; documented in `docs/architecture/fleet-config.md`, "Inventory and health reporting"), spec-fleet-8-metric-history (closed 2026-11-27; documented in `docs/architecture/fleet-config.md`, "Device metric sampling and hub-side history") |
| Phase | 3/9 of plan/post-release/features/spec-fleet-ui-0-umbrella.md |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

**Re-read after compaction:** this file, `spec-fleet-ui-0-umbrella.md`,
`docs/architecture/fleet-config.md` ("Device metric sampling and hub-side history", `spec-fleet-8-metric-history`, closed 2026-11-27).

## Task

Make the Dashboard tab of the estate, of a group node and of a device functional.
The Dashboard is the default tab of every object, so it is the first thing an
operator sees: it must answer "is anything wrong, and where" at a glance, and
lead to the rows behind every figure.

The owner's ruling binds every card: a dashboard must not hide detail behind
vague health cards. So a card is a count of something specific with a link to
the table showing exactly those things. A card with nothing behind it is not
built.

### Card rules

| Rule | Detail |
|------|--------|
| Title | Names what is counted, in the card title style |
| Link | The title links to the table or tab listing what the card counts, already filtered |
| Segments | Every segment of a donut or stacked bar, and every row of a list, links to its own filtered view |
| Loads alone | Each card is its own fragment. A slow or failed card shows its own state and does not delay the others |
| Refresh | Cards over hub-held state refresh from the live event stream when what they count changes. Charts refresh at the sample interval |
| Empty | A card with nothing to count says so in one line and keeps its size, so the grid does not jump |
| Size | Cards in a row share one height |

### Card appearance

Checked against two screenshots of the reference layout on 2026-11-18. These
add to the appearance table of `spec-fleet-ui-0-umbrella.md`.

| Part | Appearance |
|------|------------|
| First row of the estate dashboard | Four cards of equal width and height: three status donuts and one figures card. This row is what an operator reads first, so it is never pushed down by anything |
| Status donut card | Title at the top left. The ring at the left with the object's icon in its centre, drawn with small gaps between segments; the legend to its right, one line per state. TOTAL and its figure at the bottom right of the card |
| Legend line | A round dot in the state's colour, the state word, then the count in a slightly lighter weight. A state that needs explaining carries a small round information mark after its word, whose tooltip says what the state means. A state with a count of zero is still listed, so the legend's shape never changes |
| Figures card | Pairs of an uppercase caption and a large figure, laid out in two columns. A figure with a unit shows the unit as a small suffix on the baseline, for example 2.3 with a small TiB |
| Grouped donuts | Where two related things are counted, they share one wide card: each has its own uppercase caption, ring and legend, and a thin line separates them |
| Grouped usage | Related usage bars share one full-width card, split into columns by thin vertical lines. Each column has a title, a one-line subtitle in `--text-secondary`, the bar, its legend, and a foot of caption and figure pairs such as USED, AVAILABLE and TOTAL |
| Usage bar with a figure inside | When the filled part is wide enough, its percentage is written inside it; otherwise beside it. A second category is a second colour in the same track |
| Page | Cards sit on the page background with a small even gap. Space left under the last row stays empty; cards are not stretched to fill it |

### Estate dashboard

Twelve columns. The number after each card is its width.

```
+----------------+----------------+----------------+----------------+
| DEVICES    (3) | CONFIGURATION(3)| SOFTWARE   (3) | ESTATE     (3) |
|  (donut)       |  (donut)       |  (donut)       |  44 devices    |
|  36 Healthy    |  39 In sync    |  1.4.2   31    |  4 sites       |
|   3 Degraded   |   2 Pending    |  1.4.1   12    |  412 peers up  |
|   1 Down       |   1 Rejected   |  1.3.9    1    |  of 420        |
|   3 Offline    |   1 Diverged   |                |  9 open alarms |
|   1 Diverged   |   1 Never      |                |                |
+----------------+----------------+----------------+----------------+
| ALARMS                                  (8)     | NEEDS ATTENTION (4) |
|  Critical  edge-ams-02  bgp down      14:02     |  1 rollout paused   |
|  Warning   core-lon-01  memory 91 %   13:40     |  1 device diverged  |
|  ...                          see all 9         |  1 config rejected  |
|                                                 |  1 offline > 1 day  |
+--------------------------+----------------------+---------------------+
| ROLLOUTS             (4) | RECENT CHANGES   (4) | BUSIEST DEVICES (4) |
|  edge-refresh   paused   |  14:10 thomas pushed |  by CPU | Memory |.. |
|  2 of 5 batches          |  config to 4 devices |  core-lon-01   91 % |
+--------------------------+----------------------+---------------------+
| DEVICES CONNECTED, LAST WEEK       (6) | TRAFFIC, ESTATE TOTAL    (6) |
|  (line chart)                          |  (line chart, in and out)    |
+----------------------------------------+------------------------------+
```

| Card | Shows | Leads to | Data |
|------|-------|----------|------|
| Devices | Donut by display state, with a legend of word and count | Devices tab filtered by that state | Registry (`fleet-1`), health (`fleet-4`) |
| Configuration | Donut by configuration state | Devices tab filtered by that configuration state | Registry |
| Software | Donut by software version, newest first, at most four versions named and the rest grouped as Older | Devices tab filtered by that version | Inventory (`fleet-4`) |
| Estate | Figures: devices, sites, BGP peers established of configured, open alarms | Devices tab, alarms tab | Registry, latest samples (`fleet-8`) |
| Alarms | The eight most severe open alarms: severity word, device, summary, since | Alarms tab; each row to the device | Alarms (`fleet-ui-5`); the count of alarms hidden behind their cause, shown with it, is `fleet-ui-9`'s |
| Needs attention | One line per condition needing an operator: paused rollouts, diverged devices, rejected configurations, devices offline for more than a day, devices more than one version behind | The matching filtered view | Registry, rollouts (`fleet-5`) |
| Rollouts | Running and recently finished rollouts with state and progress | Rollouts tab | `fleet-5` |
| Recent changes | The last eight audit entries: time, actor, what, how many devices | Audit page | `fleet-3` |
| Busiest devices | Five devices by CPU, memory or traffic, chosen by a small tab inside the card, each with a usage bar | The device | Latest samples |
| Devices connected | Connected device count over the chart range | None: it is the estate's own series | History (`fleet-8`) |
| Traffic, estate total | Sum of reported interface traffic, in and out | None | History |

The Devices connected card is built as "Devices reporting": "The history part"
below says why.

### Group node dashboard

The same cards as the estate, scoped to the node's devices, without Rollouts and
Recent changes, and with the Estate card replaced by a Group card naming the
label values that define the node. The charts aggregate the node's devices.

### Device dashboard

Eight columns.

```
+-----------------------------------------------------------------------+
| QUICK INFO                                                        (8) |
| edge-lon-04   Healthy   site=lon role=edge   model X   serial ...     |
| version 1.4.2   up 41 d   config in sync (a3f9)   seen now   10.0.4.1 |
+-----------------------------------------------+-----------------------+
| ALARMS                                    (5) | CONFIGURATION     (3) |
+-----------+-----------+-----------+-----------+-----------------------+
| PEERS (2) | IFACES (2)| MEMORY (2)| STORAGE(2)|
+-----------+-----------+-----------+-----------+
| CPU   (2) | MEMORY (2)| TRAFFIC(2)| LOAD   (2)|   line charts
+-----------+-----------+-----------+-----------+
```

| Card | Shows | Leads to | Data |
|------|-------|----------|------|
| Quick info | Name, state, labels, model, serial number, software version, uptime, configuration state and version, last seen, management address; each identifier with a copy control | System tab | Registry, inventory |
| Alarms | The device's open alarms | The device's alarms | Alarms |
| Configuration | State, version, time of last fetch and its result, and the divergence banner when diverged | Config tab | Registry |
| Peers | Donut: established and remaining configured peers; distinguish administrative shutdown only when the source supplies that count | Routing tab | Latest samples |
| Interfaces | Donut: up and remaining configured interfaces; distinguish administrative shutdown only when the source supplies that count | Interfaces tab | Latest samples |
| Memory, Storage | Usage bars with used and total | System tab | Latest samples, inventory |
| CPU, Memory, Traffic, Load | Line charts over the chart range | None | History |

When the device is offline the dashboard shows Quick info and one full-width
offline state naming when it was last seen, in place of the live cards. The
charts stay, ending where the samples end, because the history is held by the hub.

### Charts

| Rule | Detail |
|------|--------|
| Chart card | Title at the top left with the period under it as a one-line subtitle in `--text-secondary` ("Last week"). The plot fills the card: faint horizontal and vertical grid lines, value labels with their unit on the left axis, day and time labels on two lines under the horizontal axis. The legend is centred under the plot: a short line sample in the series colour, then the series name |
| Chart row | Four chart cards of equal width form the last row of an object's dashboard. The row above them holds the status donut and the usage cards; the Quick info card spans the full width above both |
| Series colours | The first series is `--chart-1`. A second series on the same plot (traffic out beside traffic in) is `--chart-3`, so two lines are told apart without relying on a legend alone |
| Range | One selector per dashboard: one hour, one day, one week. Default one day. Carried in the URL as `range` |
| Drawing | The line chart component of the umbrella, on the vendored uPlot, reading its colours from the chart variables at draw time |
| Series | At most four per chart, each named in a legend with its latest value and the time of that value |
| Gaps | A period with no samples is drawn as a gap, never joined by a line |
| Hover | A cursor line with the time and each series value |
| Axes | Time on the horizontal axis in the operator's local time; the unit named once on the vertical axis |
| Data | Fetched as JSON from the existing chart fragment, reduced to its existing ceiling of 300 points per series. Each nonempty bucket retains its average and maximum; an empty bucket stays a gap |
| No history yet | "No samples have been reported yet" with the time the first is expected |

### Key design decisions

| Decision | Detail |
|----------|--------|
| Estate and group dashboards never ask a device | They read the registry, the latest reported samples and the history, all held by the hub. They render the same whether devices are reachable or not |
| Cards are registered entries | A dashboard is an ordered list of registered cards with their width, so a later feature adds a card without editing the dashboard |
| Reduction happens on the hub | The browser never receives more points than it can draw |
| One range per dashboard | Charts beside each other always show the same period, so they can be compared |

### Data this spec reads

| Data | Expected from | State |
|------|---------------|-------|
| Counts by state, configuration state and version, for the estate or a set of labels | The estate and inventory-health parts of `fleet-ui-2` (packages 3 and 5b), over `show fleet devices`, `show fleet device inventory` and `show fleet device health` | The commands exist; the parts are `fleet-ui-2`'s. The count and the linked table read the same authorized set |
| Latest samples per device, and summed over a set | The latest-sample part of `fleet-ui-2` (package 5b), over `show fleet sample latest`. Every figure is a `Fact` (packages 2g and 2h), and the figures of the Estate, Group and Busiest cards ask whether it is given (package 2m) | The command exists; the part is `fleet-ui-2`'s |
| A reduced series for a metric, a device or a set, and a range | `show fleet sample series` | Implemented for the estate, one device and label values. This spec adds three selections and corrects the total and the maximum of a set ("What the series command must answer") |
| History store use | `show fleet sample storage` | Implemented |
| The sample interval | `bus hub history interval`, read from the viewer's accepted configuration tree with `ExtractHubConfig` (`internal/component/config/loader_extract.go`), which fills the default | The leaf exists; the tree reaches a page with `fleet-ui-2` package 6a |
| Open alarms, most severe first, and the hidden count | The activity part, `fleet-ui-9` packages 7 and 13 | `show fleet alarm` exists; the part is `fleet-ui-9`'s |
| Rollouts | The rollout part of `spec-fleet-5-staged-rollout.md` | Until it is registered, the card shows the not-available state of `fleet-ui-2` package 2b |
| Audit entries | `ConfigHistoryPart.AuditEntries` | `show fleet audit` exists. The part is owned by `spec-fleet-ui-6-config-rollout-audit-admin.md`, as `fleet-ui-2` says. Until it is registered, the Recent changes card shows the not-available state of `fleet-ui-2` package 2b |

### What a card shows without its part

The words and the types are `fleet-ui-2`'s ("One value that knows its origin").
A place that draws a value takes a `Shown`: a `Fact` with the function that
writes it, or `Own` for the page's own words. This spec adds no other way to
write a missing value.

Every card is an entry of the dashboard card registry, and `dashboard-card` and
`dashboard-chart` are entries of the fragment registry. The registry walk of
`fleet-ui-2` (`TestEveryAbsentPartRendersNotAvailable`) judges each card, once
with each part left out and once with each part failing. Every package that
changes a card runs it.

**The walk and a fragment that answers data.** The walk judges places: named
pieces of markup. `dashboard-chart` answers JSON, which has no such place, so
the walk cannot judge it, and this spec owns the proof of that answer. The walk
leaves the fragment out by a kind that its registration declares, never by its
name. Package 1a adds the kind:

| Point | Rule |
|-------|------|
| The kind | Each fragment is registered as markup or as data. Data is what `fragmentJSON` answers today, served as `application/json`. No kind is a defect of the build, as an empty name is |
| What the walk still does with a data fragment | It asks for it as for every other, and expects status 200 |
| What it does not do | It looks for no place in the answer |
| What it refuses | A data fragment that answers markup, a markup fragment that answers JSON, and a data fragment that has no entry in the test's own table of proofs. An entry names the test that proves the answer, and an entry that no registration uses fails too |

The entry of `dashboard-chart` is `TestChartAnswerNamesTheMissingPart`. It asks
for every chart of a device, a group node and the estate, with the history part
left out and with the part failing. It asserts the message of the next table,
and that neither "No samples have been reported yet" nor an expected time is in
the answer. A later spec that registers a data fragment owes such an entry.

| Case | The chart card | Kind of text |
|------|----------------|--------------|
| The history part is not registered | "Not available on this hub yet.", in the element `fleet-not-available-history`, in place of the plot. The card then names no data address, so the script asks for nothing | The part's state |
| The `dashboard-chart` fragment, asked directly without the part | The JSON is empty and its message is the same sentence. It gives no expected time | The part's state |
| The part answers an error | The JSON is empty and its message is the error text, with its fix. The card shows it with its retry | The part's error |
| The part answers, and holds no sample for the range | "No samples have been reported yet" when no device of the chart ever sent one, "No samples were reported in this period" when one did or when nothing says, or the text of "Sampling off" | `Own` |
| The hub cannot select the node's devices | The sentences of "Which nodes have charts" | `Own`: it is true on every hub, so it is not the state of a part |
| One period has no sample | A null in the JSON and a gap in the plot, never 0 | None: the gap is the mark |

Coverage and age are written in the same place as the figure they qualify. When
the figure's part is absent, that place holds the state of the part, so nothing
disappears.

### The history part

`fleet-ui-2` gives `HistoryPart` to this spec with the signatures of today, and
says that package 1 of this spec changes those of the two series methods. There
is one shape, for the sample and for a real hub: a series that is already
reduced.

| Method | Answers | Bound |
|--------|---------|-------|
| `DeviceSeries`, with the device, the metric, the span and the most points the page can draw | A `Series` of buckets | At most `dashboardChartBudget` (300) buckets |
| `SetSeries`, in place of `EstateSeries`, with a `DeviceSet` in place of a list of names | The same | The same |
| `HistoryUsage` | As today | `Largest` at most `HistoryDevicesMax` (10) |

A `DeviceSet` is what the hub can select by itself: the label values a device
must have, the label keys it must lack, and a software version. An empty one is
the estate. It never holds device names.

A bucket holds its start and its end, the average, the maximum, how many devices
it covers for the whole period, how many for a part of it, and how many it
misses. The average and the maximum each say whether
they are present. A bucket with no sample is a gap. The series holds the sample
interval too. `chartAnswer` maps buckets to the chart JSON and folds nothing.
The sample source calls `Reduce` itself, over its raw points, so its lines keep
their shape. It counts the devices of a period by the rule of "How a set is added
up", from the times at which each generated device was away. `SeriesPointsMax` and the raw `Points` leave the contract.

**Points.** The page passes the ceiling of 300, and the part chooses the number,
because the part knows its interval. The sample source keeps its own: it reduces
to 300, as today. On a real hub the number is how many pairs of sample intervals
fit in the span, or in the hub's retention when that is shorter, at least 1 and
at most 300. So every bucket is at least two
intervals wide where the store's slots allow it, and a sample that arrives a
second late makes no false gap. At the default interval of 60 seconds an hour is
30 points, and a day and a week are asked with 300. With an interval of 0 the
part asks as for 60 seconds. For a set the hub answers at most that many
periods, often a few less ("How a set is added up").

**The right edge of a set chart.** The part asks for a set up to the end of the
last sampling slot that has ended, and moves the start back by the same amount.
So the last total is not one that half of the devices have yet to report into. The
page knows the hub's interval of now only. With an interval of 0 it takes slots
of 1 minute. Where the hub's slots are longer, the last period can hold fewer
devices, and its counts say so. A device chart ends now, as today.

| Metric | From the series row | Average | Maximum |
|--------|---------------------|---------|---------|
| CPU | `cpu-used` | `value` | `max` |
| Load | `load-1m` | `value` | `max` |
| Traffic in, traffic out | `traffic-in`, `traffic-out` | `value` | `max` |
| Peers established | `bgp-peers-established` | `value` | `max` |
| Memory, storage | `memory-used`, `storage-used` | `ratio`, as a percentage. A row with no `ratio` has no average and is drawn as a gap | Absent: `max` is a peak in bytes, and the row holds no total for that minute |
| Devices reporting | `uptime`, reduced over the set | `contributors` | Absent |

**What the devices chart counts.** The hub keeps no history of connections. It
keeps which devices' samples arrived. The estate card therefore counts the
devices whose `uptime` sample arrived in each period, also in only a part of it,
and is titled "Devices reporting", with "of N declared" in its legend and the
words for a partial period from "Coverage and age". A connected device that sends no
`uptime` sample, one that is not Linux for example, is not counted, and the
information mark of the card says so. The title never says "connected". The key
of the metric changes from `devices-connected` to `devices-reporting`. A period
in which no device reported is a gap: the hub itself may have been down, so the
card does not claim a zero.

### What the series command must answer

`show fleet sample series` is implemented, and four facts of
`internal/component/managed/hub/managed_history.go` make a set chart wrong:

| Today | Consequence | Change |
|-------|-------------|--------|
| `matchingAuthorizedDevicesLocked` selects every device the registry remembers, a removed one included | An estate total holds devices the estate page does not show | A new key, `limit declared true`, keeps the declared devices only, and `false` the others. Without it the answer is as today |
| A label is selected by its value only. The software version cannot be selected | A `(no key)` node and a version node have no series | Two new keys: `limit label-absent <key>` and `limit version <version>`, over the retained inventory. Each may be combined with `limit label` |
| `buildReducedBucketsLocked` adds up, minute by minute, the devices that reported in that minute, and averages the minutes. Devices do not sample in the same minute | With an interval of 5 minutes and devices that connected at different times, an estate traffic total is about a fifth of the truth, while `contributors` says that every device is covered | The value is the sum of what each device sent, weighed by how long the device was there. `max` is given only for a period in which every minute that any device reported in holds every contributor of that period, and is absent otherwise. "How a set is added up" gives both rules |
| `rebucketSeriesAccum` groups slots by their index, over 15-minute slots and then 1-minute slots | In a chart of one week, the last day takes 214 of 300 points | Periods have equal length. For one device, slots are grouped by time, and a period that holds the start of no slot is left out. For a set, "How a set is added up" gives the periods |

| Key | Value | Value kind |
|-----|-------|------------|
| `limit declared` | `true` or `false` | The generic `boolean` kind |
| `limit label-absent` | One label key | The generic `name` kind |
| `limit version` | One software version, compared whole | The generic `name` kind |

No kind is added. Like `limit label`, the three keys are refused after `reduce`,
with the fix that puts them before it.

`historyDeviceMetaSnapshot` copies the facts and labels of every device under
the server's lock, also for a query that names one device. Such a query then
copies the facts of that device only. The copy shares the label map of each
device, because no code changes such a map in place: an apply replaces it.

The answers for one device keep their values when no `points` is given. With
`points`, only the grouping changes for them.

### How a set is added up

This is the rule of every query with `reduce`, on every surface.

| Term | Meaning |
|------|---------|
| Sampling slot | The slot interval of the query ("Which interval a slot has"), rounded up to whole minutes and at least 1 minute, counted from UTC midnight of 1 January 1970. A device that is there reports in each slot, but not in the same minute as another. "What stays inexact" names the one exception, a device that reports near the edge of a slot |
| Reading | What one device sent in one sampling slot: the mean of its averages of each minute |
| Period | What one row answers. Over a set it is always a whole number of sampling slots, on their boundaries. The first and the last can be cut by the range |
| Contributor | A device with at least one reading in the period |
| Whole | A contributor with a reading in every sampling slot of the period, or in all but one |
| Part | Every other contributor. A period with one is a partial period |

**Which interval a slot has.** The slot interval of a query is the longest of
these:

- the hub's interval of now, when it is not 0;
- for each selected device, the interval of its last sample, when that sample is
  not older than the start of the range;
- for each selected device, the longest interval it had before the last time the
  interval was lowered, when its last sample from before that change is not
  older than the start of the range.

With none of them it is 1 minute, and then the range holds no sample.

The store has the second already: `Ingest` sets `historyLatest.lastIntervalSec`
with each accepted sample, and `encodeHistoryLatest` saves it. The third is new:
one interval and one time beside it, in the same record. `Ingest` writes them
when it accepts a sample at a shorter interval than the last one. It keeps the
longer of the two intervals that it then knows, and drops one whose time is
older than the retention.

| Case | Answer |
|------|--------|
| Sampling is turned off, after samples every 5 minutes or every hour | The held totals stay right, because the slots stay 5 minutes or 1 hour |
| The interval goes from 5 minutes to 1 | A range that holds samples from before the change has slots of 5 minutes. A range after it has slots of 1 minute |
| The interval is lowered twice | The longest one holds for every range that starts before the second change. The total is right, and the periods can be wider than needed |
| The interval is raised | The longer one holds at once. A slot then has several samples of a device, and its reading is their mean |
| A device that was away since before a change | Its long interval counts only for a range that holds its samples |

A slot that is too long widens a period, and never lowers a total. A slot that
is too short lowers it, so the rule takes the longest.

**Periods.** With `points N` the period is the smallest whole number of sampling
slots that gives at most N rows. So N is a ceiling, and a request for periods
narrower than the interval is widened, not refused. Each row has its start and
its end, so the caller sees the width. Without `points` the periods are the
15-minute and 1-minute slots of today, widened to whole sampling slots where
those are longer. The store keeps the values of each minute for the whole
retention, so every period is folded from minutes, across the one-day seam too.

**The value of a sum.** K is the number of sampling slots of the period in which
any device reported, and k the number in which one device reported.

| Device | Counts with |
|--------|-------------|
| Reported in all K slots, or in all but one | The mean of its readings. One late or lost sample does not lower the total |
| Reported in fewer | The mean of its readings, times k over K |

The value is the sum over the devices. A ratio weighs its used and its total
amounts in the same way. A mean, such as the CPU of a set, stays what it is
today: all samples added, over their count.

**What a period holds.** The hub cannot tell a device that stopped from one that
lost its session and still forwards traffic. In both cases it has no sample. It
adds nothing for the missing slots, so it must say that they are missing. Each
row of a set therefore counts its devices:

| Key of the row | Counts |
|----------------|--------|
| `whole-period`, new | The devices that are whole. They are counted against every sampling slot of the period that lies in the range, wholly or in part, also one in which no device reported |
| `part-period`, new | The devices that are a part |
| `contributors` | The two together, as today |
| `missing` | The devices of the set with no reading, as today. The set is `contributors` and `missing` together |

A row of one device has neither new key: it adds nothing up. Every device whose
readings are weighed by k over K is a part, because K is never more than the
slots of the period. So no total is lowered without a mark.

An example: three devices carry 100 each, and one has no session for half of the
period. The value is 250. The row says 2 for the whole period, 1 for a part of
it, 0 missing. The real traffic is 300 when the third device kept forwarding,
and 250 when it did not. When the hub itself was down for half of a period, all
three are a part, and the value is the average over the slots that it has.

A mean has the same counts. In a partial period it leaves out what the device
did while it was not heard.

**The maximum.** It is given for a period, with any figure, only when every
minute of the period in which any device reported holds every contributor of the
period. It is then the highest of the minutes. With one contributor it is that
device's own highest sample, or its highest minute where the period cuts a
15-minute slot, because the store keeps one highest sample for each such slot.
In every other period it is absent, and the chart draws no peak there. The rule
is judged on the period the row answers, after all grouping.

**Why the maximum is never below the average.**

| Case | Reason |
|------|--------|
| Two or more contributors, maximum given | All reported in exactly the same minutes, so k is K for each, and no weight is applied. The value of a sum is then a mean, over the slots, of means of the totals of single minutes. A mean of numbers is at most the highest of them, which is the maximum. The value of a mean figure is a weighted mean of the same minutes, so the same holds |
| One contributor | Its value is a mean of averages of single minutes, or of its samples. Its maximum is at least its highest minute, and is its highest sample where the store has it |
| A device there for a part of the period | Some minute holds another device and not this one, so the maximum is absent |
| The last period, not over yet | A device that has not reported in it is no contributor, and the rule is judged on those that have. As soon as one minute holds one contributor and not another, the maximum is absent |
| Samples that arrive while the query runs | Each device is read once. The rule and the value use the same readings, so they cannot disagree |

A reading is a mean over minutes, never over samples. With an interval below a
minute two devices can send a different number of samples in one minute, and a
mean over samples could then pass the highest minute.

**A failover, as an example.** The interval is 60 seconds and the period 34
minutes, as in a chart of a week. A and B each carry 100 for 3 minutes. A goes
offline and B carries 900 for the other 31.

| Rule | Value | Maximum |
|------|-------|---------|
| Each device at its full average, and a peak over the shared minutes | 929 | 200, which is below the value |
| This design | 838, which is the true average when A carried nothing after it went offline | Absent |

The hub does not know what A did after its session ended. So this is a partial
period: 1 of 2 devices for the whole period, 1 for a part of it. If A lost only
its session and still carried 100, the truth is 929.

**What stays inexact**, and is said in the help of the command, in the operator
guide and in the information mark of each set chart:

- In a period that a device reported for only a part of, a total can be lower
  than the real traffic. The hub does not know whether the device stopped or
  only lost its session. The row and the chart mark each such period.
- A total holds nothing for a device that is missing for the whole period. The
  row and the chart mark that period too.
- A device that missed one sampling slot of a period, or a part of one, counts in
  full and as there for the whole period. So a total can be too high by what that
  device carried in that one slot.
- A device whose samples arrive near the edge of a sampling slot can have two in
  one slot and none in the next, only because the network was a little slower.
  The hub refuses the second one of a slot, as today. One missed slot of a period
  is forgiven. After two or more the device is marked as there for a part of the
  period, and its share of the total is low by the slots it missed, although it
  reported all the time.

**One pass.** The fold visits each device once and adds it to arrays indexed by
sampling slot and by minute, at most 10,080 for a week. The number of
contributors is then a count, and the map of `buildReducedBucketsLocked`, with
one entry per device and slot, goes. Each ring is walked once in order, where
`lookupRaw` today counts from the start of the ring for every slot.

### Locks of the hub

`recordSampleReport` calls `Ingest` with the server's lock held, and `Ingest`
waits for the store's lock, which `QuerySeries` holds for its whole fold. So
today one long query stops the whole hub server. Three rules end that.

**1. A sample holds no server lock while it waits for the store.**

| Step | Lock | What happens |
|------|------|--------------|
| 1 | Store, for one read | The device's generation in the store is read |
| 2 | Server | The checks of today: the device is visible, it is declared, and the session is its own. The time of receipt is taken here, before any wait. The lock is released |
| 3 | Store | `Ingest` runs with the generation of step 1. When the generation is another one now, the sample is refused, counted as rejected, and nothing is stored |
| 4 | Server | The checks of step 2 are made again, and only then `alarms.OnSampleReport` runs, under the lock as today. When a check fails, no alarm is judged |

| What can happen in between | Why it stays right |
|----------------------------|--------------------|
| The device's record is deleted | `FenceForgetDevice` raises the generation under the store's lock. A sample checked before the deletion is refused in step 3, so removed history does not come back. A deletion after step 3 erases the sample with the rest, and `OnDeviceForgotten` has removed the device from the alarms, so step 4 changes nothing |
| The device is no longer declared | The sample stays stored, because undeclaring keeps the history by design. Step 4 judges no alarm for it |
| Another session takes the device's place | It cannot. `admitOnListener` refuses a second session while the first is there, and `disconnectDevice` runs only after `serve` ended, so after the sample ended |
| Two samples of one device | `serve` handles one request of a session at a time, so the second starts after step 4 of the first. The times of receipt rise |
| The server stops | `Stop` waits for the sessions before it writes the history for the last time |

**2. A query holds the store's lock in slices.** A series, latest or storage
query releases the lock after at most 32 devices, and lets a waiting sample in.
The check of the answer's size runs with no lock held. A device whose history is
deleted between two slices is not read any more, and counts as missing.

**3. No other caller waits for a query under the server's lock.** Every place
that takes one of the two locks under the other:

| Caller | Today | Then |
|--------|-------|------|
| `recordSampleReport` | `Ingest` under the server's lock | Rule 1 |
| `ApplyManagedListeners` | `hasMetricHistory` for each device that is no longer declared, under the server's lock | The names that have history are read once, before the server's lock. A device whose first sample arrives after that read has a session history, and is kept for that reason |
| `observeDeviceRecord`, `forgetDeviceRecordLocked` | `FenceForgetDevice` and `HealthSnapshot` under the server's lock | The fence stays under it, because the registry and the history must forget a device together. It waits for one slice of a query, not for a query. The work of the store that is no query, which is eviction at a full budget and a change of its settings, can still hold it longer, as today |
| `historyDeviceMetaSnapshot` | Releases the server's lock before the store is asked | As today |
| The store | Never takes the server's lock | As today. The order stays: the server's lock first |

**The limit on set queries.** It is in `ManagedHistorySeries`, so the pages and
every command surface share it. A set query is a series query that names no
device. At most 2 run at once and at most 10 wait. Of these one account has at
most 1 that runs and 3 that wait, on all surfaces together, so no account can
keep the others out. The account is the user name that the request was
authorized with (`FleetScopeAuth`). Requests that carry no name on a hub without
authorization count as one account. A free place goes to the query that waits
longest among those whose account has none that runs, and stays free when there
is no such query.

One waits up to 5 seconds, before it takes any lock and any place among the
registry readers. An eleventh in all, or a fourth of one account, is refused at
once. The refusal is an operator error. Its problem is always that the hub is
busy with other history queries, its reason says which of the limits was met, and
its fix is to ask again in 10 seconds. A request that ends leaves the wait. No goroutine is started. A query without `limit figure`
folds up to 15 figures, so after each figure it gives back its place, and its
place among the registry readers, and waits for the next one until its request
ends or the hub stops serving.

**Many dashboards at once.** The store's lock is one, so two set queries share
it. At the limit of 1 second for each (AC-14), and with the samples of 4,096
devices arriving, the hub answers at least 50 set queries a minute. An open
estate dashboard asks 3 a minute, so that is 16 of them. Package 5 measures the
real number, and the operator guide gives it. Above it the refresh of some
charts is refused: such a chart keeps its drawing and the time of its latest
value, and asks again at its next refresh. Samples and sessions do not wait
longer, because the number of queries that run does not rise.

**How a page asks.** The chart script has one queue for the page. It asks for one
chart, and for the next one when the answer or a failure of the first has come.
A refresh goes through the same queue. The two series of a traffic chart are
asked one after the other inside its request. So a page has at most one set query
in the hub, and never waits for itself. An estate dashboard is drawn after 3 set
queries, which is at most 3 seconds at the limit of AC-14 when no other query
runs.

| The chart | What it shows |
|-----------|---------------|
| It waits for its turn, or for its answer, and has no drawing yet | "Loading the samples" in place of the plot, as today |
| Its first answer says that the hub is busy | "The hub is busy with other history queries. This chart asks again in 10 seconds.", with its retry. The script puts it at the end of the queue after that time, and does so until it has drawn once |
| It has a drawing, and a refresh is refused | The drawing stays, as above |
| Any other error before its first drawing | The error with its retry. The script does not ask again by itself |

The chart JSON of a busy refusal gives the seconds to wait. This is how the
script tells it from another error. A refusal crosses the dispatcher as text, so
its problem sentence is declared once, in `pkg/fleet/sample.go`. The hub writes
it, and the history part compares the problem that `opererr.FromRendered` reads
with it and answers `ErrHistoryBusy`, a new error of `source_errors.go`. Four tabs of one account can load at once:
one runs and three wait. A fifth is told to wait, and draws later.

### Which nodes have charts

A node's charts cover exactly the node's devices or are not drawn. A chart of a
wider set is never shown.

| Level in the node's path | Charts |
|--------------------------|--------|
| A label value, or a missing label | Drawn |
| A software version | Drawn |
| A display state, a configuration group, or devices with no version | Each chart card shows, in place of its plot: "The hub cannot chart devices chosen by state." (or "by group", or "by a missing version"). It sends no query |
| A level whose own part gave no answer, such as the version level without the inventory-health part | Each chart card shows the state of that part, as the node's title does (`fleet-ui-2`, "A node of an absent tree level"). It sends no query, because the page does not know which devices the node holds |

The display state is derived in `fleetui`, from connection, configuration and
health. A `limit state` on the hub would copy that derivation into the default
`ze`. The configuration group arrives with `spec-fleet-2-config-templates.md`.
A list of names in the command would be refused for an account that TACACS+
authorizes: `internal/component/tacacs/author.go` accepts at most 255 arguments
of at most 255 bytes, and authorization never truncates.

### Coverage and age

| Figure | Rule |
|--------|------|
| A chart over a set | The legend says how many devices the latest bucket covers, of how many: "3 of 3 devices". When some of them reported for only a part of that period, it says "2 of 3 devices for the whole period, 1 for part of it". The cursor line says the same for its own period. A period no device covers is a gap |
| A period in which a device is missing or there for only a part | The plot marks it with a thin band at its foot, in `--text-secondary`. While the chart has such a period, the legend has one more entry for that band: "Not every device reported". Beside it stands one sentence: "A total can then be lower than the real traffic." On the Devices reporting chart, which holds no total, the sentence is left out |
| Peers up | It says how many devices it covers, from `fleet-ui-2` package 2h |
| The latest value of a chart, in its legend | It always has its time beside it, "42% at 14:02", with the day when that is not today. It is the end of the last period that holds a sample, so it is at most one period later than the sample, and a device that went offline three hours ago shows a time of about three hours ago. While the cursor is on the plot, both give the period under it |
| A chart whose refresh was refused or failed | It keeps its drawing, so its times stay true, and a line under the plot says that the refresh failed and why |
| A set chart | The information mark says what "What stays inexact" lists |
| A latest figure older than three sample intervals | It is marked with its age: on the device cards, in the Busiest card and beside "Peers up", which says how many of its readings are old and the age of the oldest |
| A latest figure when the interval is 0 or cannot be read | It always shows its age, because nothing says how old is too old |
| A sample whose time is ahead of the page's clock | Its age reads as zero, never negative |

The age is counted from `LatestSample.At`, which is the time the hub received
the sample, so the age compares one clock with itself. `fleet-ui-2` package 5b
fills it, and its test `TestLatestSamplePartMapsSamples` holds it.

**Sampling off.** With an interval of 0 a chart draws the samples the store
still holds. A set is added up in slots of the interval that they were sampled
at ("Which interval a slot has"). A chart with none says that the hub takes no samples and names
`bus hub history interval`. It gives no expected time.

### The Devices card and the health count

`show fleet health` counts every declared device by the last health it
reported, also after it disconnected (`handleFleetHealth`,
`internal/component/managed/cmd_reports.go`). `DeviceDisplayState`
(`internal/component/web/fleetui/state.go`) puts Offline, then Diverged, before
Down and Degraded. So the Degraded segment equals the command's `degraded` count
only while no offline or diverged device last reported a degraded component.

The card therefore shows both. The Degraded segment counts the display state and
links to `state:degraded`. When the two counts differ, a line under the legend
reads "Last reported degraded: N". On the estate N is the command's count, and
on a group node it is the same count over the node's devices. The line links to
`health:degraded`, a new filter field over the last reported health. The overall
health of a device is its worst component, which `HealthReport.Validate`
(`pkg/fleet/report.go`) enforces, so the field and the command cannot differ.
The same line exists for Down.

**How this meets AC-8.** AC-8 asks that the segment counts the device as
Degraded, and that the count equals what `show fleet health` answers. While no
offline and no diverged device last reported degraded as its overall health, the
segment is that count. Otherwise the line "Last reported degraded: N" is that
count. So the command's figure is always on the card, and each figure links to
exactly the rows it counts. Both sides count the declared devices the same
account may read, because `handleFleetHealth` applies the caller's device scope.

**Quick info.** AC-8 asks that the device's Quick info shows Degraded. The state
of a connected device that is not diverged does. For an offline or diverged
device the state word hides the health, so Quick info then has one more line
after the state: "Last reported health: Degraded", or "Down". It is written when
the kept health is Degraded or Down and the state word is another one. Without
the inventory-health part, or when it fails, the line holds the state of the
part.

The lines on the card and in Quick info read the kept health of the inventory-health part, which
`fleet-ui-2` package 5b keeps after a disconnect. Without that part, or when it
fails, each line shows the state of the part, never 0 and never nothing. The
`health` field names that part where it is registered, so `fleet-ui-2`'s rules
for a filter of an absent part hold for it.

### Bounds and identity

| Subject | Rule |
|---------|------|
| Queries of one page | One query for each series of each chart: at most 5 on a device page, and 3 on an estate or group page. They are asked one after another. No query is made per device |
| Set queries at once | At most 2 in the hub, for all pages and all command surfaces together, with at most 10 waiting for up to 5 seconds, and of these at most 1 and 3 for one account ("Locks of the hub"). A card that is refused says that the hub is busy, offers its retry, and asks again by itself until it has drawn once |
| One set query at 4,096 devices, the store's lock | At most 1 second in all (AC-14), in holds of at most 10 milliseconds |
| The same, the server's lock | At most 20 milliseconds, for the copy of the device facts |
| The same, memory | For a set query with `reduce`, which is what a page sends, the copy and the fold together allocate at most 8 MiB. A query without `reduce`, for one week of one figure with `points 1`, stays within 32 MiB in all (`TestSeriesOfManyDevicesAllocatesForItsRows`) |
| A sample that arrives while two set queries run | It waits at most 50 milliseconds for the store. It never holds the server's lock while it waits, so another use of that lock waits at most 50 milliseconds too, for the copies and one fence |
| Who measures these | Package 5 measures all of them. A miss is handled as AC-14 says |
| One answer | At most 300 rows. The store keeps its own limits of 4,096 rows and 4 MiB |
| The value of a figure | The largest value the hub accepts is fixed for each figure in `pkg/fleet/sample.go`, so no sum over the fleet can overflow. A report with a value above it is refused whole |
| Refresh | At the sample interval, and at least 60 seconds apart |
| A card replaced by a live update | The new chart element takes the data and the timer of the element with the same address. It asks the hub nothing |
| What the script writes for a test | Five attributes. `data-chart-partial`, on the chart element, is how many periods the plot marks because a device is missing or there for only a part. `data-chart-parallel`, on the page's body, is the most chart requests that the page had open at one time. The other three are on the chart element, because a browser test reads the page, not the canvas or the network. `data-chart-loads` is how often this address asked for a reason other than its timer. The script keeps the count by address, so a replaced element that asks again reads 2. `data-chart-dots` is how many single samples the plot draws as a dot. `data-chart-gaps` is how many breaks the first line has between its first and its last sample |
| Account | Each query runs as the viewer of its request (`fleet-ui-2` package 1e). The part keeps no account and no answer. A request with no viewer is refused as unauthorized, and no command is sent |
| Another account's devices | `ResolveFleetDeviceScope` limits every device row, every chart and every count of a dashboard, "of N" included. `show fleet sample storage` limits its totals too, but for the number of devices, as below |

`show fleet sample storage` has its own right, and the history administration
page shows the refusal of an account without it, never empty figures.

| Account | What the answer holds | What the page shows |
|---------|-----------------------|---------------------|
| Has the right, and may read every device | `whole-hub` is true. The bytes used and the oldest sample are of the whole hub. The hub's cap, its pressure, its checkpoint state and its refused reports are given | The size against the cap, in words and as a bar, and "of the whole hub" beside the totals |
| Has the right, and may read only some devices | `whole-hub` is false. The bytes used and the oldest sample are of the devices it may read. The hub's own figures are withheld | The size without a cap or a bar, and that the figures are of the devices this account can read |

The device rows are limited to the devices the account may read, and the number of
devices is of the whole hub, for both. A hub with no sample reads "No sample yet".
The page takes the case from `whole-hub` and never from a cap of 0. Before
2026-12-29 this section gave the totals of the whole hub to every account. Commit
`952b8fed47` limited them on purpose, and the section follows it.

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The estate dashboard | Every count equals the number of rows in the view its link opens | A count may trail a change by one event, because cards refresh from the event stream |
| AC-2 | A device changes state | The Devices card, the Needs attention card and the tree change without a reload | Charts do not redraw on state changes, because they follow the sample interval |
| AC-3 | Devices unreachable | The estate and group dashboards render completely from hub-held state | Latest sample figures are marked with their age when older than three sample intervals |
| AC-4 | The chart range is changed | Every chart on the dashboard redraws for the new range and the URL carries it | None |
| AC-5 | One card's data source fails | That card shows the failed state with a retry; every other card renders | None |
| AC-6 | An offline device's dashboard | Quick info, the offline state with the last-seen time, and charts ending at the last sample | Live cards are absent, because they would show stale values as current |
| AC-7 | A period without samples | The chart shows a gap | None |

### Moved in (owner ruling 2026-11-23)

Thomas ruled (voice-transcribed answer "1 b") that the fleet features of the
first release are reached through commands on every command surface, and that
their web pages and views come after the first release (`ai/META-DECISIONS.md`,
"Goal and scope"). The dashboard views the first-release back ends named moved
here; each back end keeps its commands.

| AC ID | From | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|------|-------------------|-------------------|-----------------------------|
| AC-8 | `spec-fleet-4-inventory-health` AC-4, its web half | A device reports a degraded component (`fleet-4`'s health-report), on a real build with the inventory-health part registered (`fleet-ui-2` AC-17) | The estate and group dashboards' Devices card counts it Degraded, its segment links to the devices table filtered to `state:degraded`, and the device's Quick info shows Degraded; the count equals what `show fleet health` answers | A count may trail the report by one event, because cards refresh from the event stream |
| AC-9 | The `HistoryPart` registration, given to `spec-fleet-8-metric-history` by `fleet-1`'s part table, moved here with the part table (`spec-fleet-ui-2-estate-tree-and-device-tables` (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`), "Moved from fleet-1") | A real build with the history part registered over the dispatcher | Every chart draws exactly the series `fleet-8`'s series query answers for the same figure, device or set, and range; the history administration figures (`fleet-ui-6`) are `fleet-8`'s store status answer; a refused dispatch is an operator error the card shows, never an empty chart | A figure `fleet-8` answers as absent is drawn as absent, never as zero (`fleet-8` AC-11) |

`fleet-8` carries no chart: every chart over its history is this spec's. "The
Devices card and the health count" says which of the card's two counts is the
one AC-8 compares.

### Added with the design repair of 2026-12-27

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-10 | A set chart or a set total, with devices that sent no figure | It says how many devices it covers, of how many. A period no device covers is a gap | None |
| AC-11 | An estate of three devices, one of them removed, whose samples are all still held | The estate's traffic chart and its device count cover the two declared devices, and read "of 2" | `show fleet sample series` without `limit declared true` answers all three, as today |
| AC-12 | Three devices that each send 100 bit/s, sampled every 5 minutes in three different minutes | The traffic chart of the estate reads 300 bit/s and covers 3 devices | The maximum is absent, because no minute holds all three |
| AC-13 | A group node whose path holds a state, a configuration group or a missing version | Each chart card shows the sentence that names why the hub cannot chart it, the other cards render, and no history query is sent | The charts of such a node are absent, because the hub cannot select its devices and a chart of a wider set would be wrong |
| AC-14 | 4,096 devices with one week of history, and three estate queries asked together by three accounts, from a page and from a command | Two queries run in the hub. The third runs when one ends, or after 5 seconds says that the hub is busy and when to ask again. One set query of a week holds the store's lock for at most 1 second in all, and every other limit of "Bounds and identity" for a set query holds | A miss of a limit is reported with its numbers and gets its own work package. The AC stays open until it passes |
| AC-15 | A live update replaces the dashboard's cards | Each chart keeps its drawing, and no history query is sent for it | The next query comes at the refresh time |
| AC-16 | A single sample between two gaps | It is drawn as a dot | None |
| AC-17 | Two accounts with different device rights open the same dashboard, and one request has no account | Each account's charts and counts hold its own devices. The request with no account gets an unauthorized error on the card, and no command is sent | None |
| AC-18 | The dependency lists of a default `ze` and of `zem` | `zem` links the history package. The default `ze` links nothing under `internal/component/web/fleetui` | None |
| AC-19 | A hub whose sample interval is 0 | A chart with no held sample says that the hub takes no samples and names the setting. A set total over held samples reads the same as before sampling was turned off, also after samples every 5 minutes or every hour | A chart with held samples draws them |
| AC-20 | Devices A and B each carry 100, A goes offline after 3 minutes, and B carries 900 for the rest of the period | The estate total is the average over the time, 838 for a period of 34 minutes, and the row has no maximum. It says that 1 device reported for the whole period and 1 for a part of it. In every row that has both, the maximum is at least the value | A device that missed one sampling slot counts in full, as "What stays inexact" says |
| AC-21 | A set query runs, a device sends samples, and the record of a device is deleted while its sample waits | The server's lock is free while the sample waits. The deleted device's history does not come back, and no alarm is judged for a device that is gone or no longer declared | None |
| AC-22 | The `dashboard-chart` fragment is asked, with the history part absent and with it failing | The message of the JSON says "Not available on this hub yet.", or gives the part's error with its fix. It never says that no samples have been reported | None |
| AC-23 | Three devices carry 100 each, and one has no session for half of a period of at least four sampling slots | The command's row gives 250, 2 devices for the whole period, 1 for a part of it and 0 missing. The chart marks that period, and its legend or cursor reads "2 of 3 devices for the whole period, 1 for part of it". One sentence on the chart says that a total can then be lower than the real traffic | The value can be lower than the real traffic, because the hub does not know what the device did without a session. The mark says so. In a period of two or three slots, one missed slot is forgiven, so the row gives 300 and no mark ("What stays inexact") |
| AC-24 | The sample interval is lowered from 5 minutes to 1, over three devices that carry 100 each | Every total reads 300 in a range from before the change, across it and after it, also after the hub restarts | A range that holds samples from before the change has periods of at least 5 minutes |
| AC-25 | One account asks for five set queries at once, and another account for one | One query of the first account runs, three wait, and the fifth is refused with the reason and the fix. The query of the other account runs at once | None |
| AC-26 | An estate dashboard loads, and the hub answers the first chart that it is busy | The page has one chart request open at a time. The chart says that the hub is busy and when it asks again, and is drawn without a reload. The other cards render at once | None |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - the web UI is a thin adapter: a card reads commands through the dispatcher, never a back end's package
  → Constraint: the history part reads `fleet-8`'s commands through the dispatcher bound to the viewer.
- [ ] `docs/architecture/fleet-interface.md` - the data source seam and its parts (`fleet-ui-2`, "Moved from fleet-1")
- [ ] `docs/architecture/fleet-config.md`, "Device metric sampling and hub-side history" - the store, its slots and its limits
- [ ] `docs/architecture/api/commands.md`, the fleet sample commands - the grammar the new keys join
- [ ] `spec-fleet-ui-2-estate-tree-and-device-tables` (closed 2026-12-29; documented in `docs/architecture/fleet-interface.md` and `docs/guide/fleet-interface.md`), "The fleet interface parts after the split", "One value that knows its origin" and "The registry walk" - parts, viewer, `Fact`, `Shown`, and the walk every card and fragment here passes

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/web/fleetui/source.go` - `Source` is the union of six interfaces, `HistorySource` among them; one source per build today. `fleet-ui-2` splits it into parts, `HistoryPart` among them.
- [ ] `internal/component/web/fleetui/source_history.go` - `DeviceSeries` and `EstateSeries` answer raw points, at most 20,160. `EstateSeries` takes a list of device names.
- [ ] `internal/component/web/fleetui/handler_chart.go` - `chartSeries` asks the source, `chartAnswer` runs `Reduce` to 300 points and sets the refresh to the interval. `chartExpected` gives the time of the first sample.
- [ ] `internal/component/web/fleetui/handler_dashboard_cards.go` - with `handler_dashboard.go`, `handler_dashboard_device.go` and `register_dashboard_pages.go`: every card of the Task exists and is registered, over the sample. No code marks the age of a sample. `chartCardView` never sets `Maximum`, so no chart draws its maximum.
- [ ] `internal/component/web/fleetui/assets/fleet-chart.js` - with `internal/component/web/fleetui/assets/fleet.js`: a live update replaces a region's HTML, and `scan` then loads every new chart element, so each update asks every chart again. Points are not drawn, so a single sample between two gaps is invisible.
- [ ] `internal/component/managed/cmd_history.go`, `internal/component/managed/hub/managed_history.go`, `internal/component/managed/hub/managed_serve.go` - the three `show fleet sample` commands, the store under one lock, and the device facts a query is given (`historyDeviceMetaSnapshot`). `recordSampleReport` waits for the store's lock with the server's lock held.
- [ ] `internal/component/managed/hub/managed_apply.go`, `internal/component/managed/hub/managed_record_store.go` - the other callers that take the store's lock under the server's.
- [ ] `internal/component/web/fleetui/pages.go`, `internal/component/web/fleetui/handler_fragment.go` - a fragment is registered by name and builder. Whether its answer is JSON is known only from the answer (`jsonData`).
- [ ] `internal/component/managed/cmd_reports.go`, `internal/component/web/fleetui/state.go` - the two definitions of a degraded device.

## Existing Mechanisms

| Mechanism | Owner | Current behavior | Design |
|---|---|---|---|
| Dashboard source | `source_history.go`, `HistorySource`; `handler_chart.go`, `chartSeries` and `chartLine` | Chart requests select the device or estate query and represent missing buckets as gaps. | Change the part to one reduced shape and supply a dispatcher-backed one. Preserve the gap and refusal behavior. |
| Cards | `register_dashboard_pages.go` and `handler_dashboard_cards.go` | Individual card handlers consume source facts. | Reuse the card registration and keep a failed card independent of the rest of the dashboard. |
| Series and card derivation | `summary.go`, `Reduce`, `CountByState` and `NeedsAttention` | Folds raw points and derives card counts from the selected estate. | `Reduce` is called by the sample source only. Live buckets are never folded again. Counts use the exact authorized target set of the link. |
| Dashboard and invalidation | `handler_dashboard.go`, `handler_dashboard_device.go`, `handler_events.go` | Register and render scoped cards; the device path suppresses live cards when offline; the event stream identifies changed views. | Retain offline slots. The live events are `fleet-ui-9`'s event part (its package 9b), and this spec adds no stream. |
| History administration and chart script | `handler_admin.go`, `adminHistoryContent`; `assets/fleet-chart.js` | Render the store usage and draw JSON gaps. | Fill the usage from `show fleet sample storage`. Extend the one drawing path with the dot, the coverage and the kept data. |
| Set queries | `cmd_history.go`; `QuerySeries`, `buildReducedBucketsLocked` and `rebucketSeriesAccum` | Select by device or label value, fold per minute, group by index, all under one hold of the store's lock. | Extend this one query, and fold in slices. The web gets no second one. |
| Entry of a series query | `ManagedHistorySeries` | Every surface comes through it, and it has no limit. | The limit on set queries goes here, and nowhere else. |
| Samples and deletion | `recordSampleReport`; `Ingest`; `FenceForgetDevice`, which raises the device's generation | The sample waits for the store with the server's lock held. A checkpoint compares the generation, so it writes nothing for a deleted device. | The sample releases the lock first, and compares the same generation. |
| Fragments | `MustRegisterFragment`; `jsonData` and `fragmentJSON` in `handler_fragment.go` | A fragment that answers data is served as JSON. The registration does not say so. | The registration declares the kind, and the registry walk reads it. |
| The interval of a sample | `historyLatest.lastIntervalSec`, set by `Ingest`, saved by `encodeHistoryLatest` | The interval of each device's last sample is kept, for the check of one sample in each interval. No query reads it. | A set query reads it, so held totals stay right with sampling off. The longest earlier interval is kept beside it. |
| Keys of a pipe | `limitExample` in `limit_keys.go`; `limit hidden` of `show fleet alarm` | A command declares its keys, and completion and refusals follow. | The three new keys are declared the same way. |
| Service wiring | `web.RouteDeps`, `fleetui/register.go` and the hub's build-tagged import | The daemon builds routes with its dispatcher. | `fleet-ui-2` supplies the viewer and its bound dispatcher. This spec registers the history part on the real build. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | The web and command presentations read facts through the registered operation under the caller’s identity. |
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Adding a command to one interface by hand is the defect." | agrees | The fleet pages add no command. The three selections are keys of an existing command, so every interface gains them. |
| `docs/architecture/testing/runner-architecture.md` | Web test format (`.wb`) | the two browser tests | "Web tests live in `test/web/*.wb`" | agrees | Both browser tests live there and use the same driver as the existing cases. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | The history part and its hub file stay behind `ze_fleet_ui`, which only `zem` and `zem-demo` set. The change to the always-on command holds no fleet page code (AC-18). |
| `docs/architecture/fleet-interface.md` | Components | the part's absent figures | "An unknown value is not zero" | agrees | An absent average is a gap, and an absent maximum is not drawn. A total holds nothing for the time that a device was not heard, and never passes that off as a measured zero: the row counts the devices of the whole period, of a part of it and missing, the plot marks the period, and the legend, the cursor and one sentence say what is unknown (AC-23). |
| `docs/architecture/fleet-config.md` | Device metric sampling and hub-side history | the page of `managed_history.go` | "derive exact estate sums and peaks from minutes" | agrees | A peak is given only when every minute of the period that any device reported in holds every contributor, so it is exact and never below the average. In every other period it is absent. The code before this spec also took a peak over a part of the set, which is not exact. Package 3 ended that, and the page states the absent case. |
| `docs/architecture/fleet-config.md` | Device metric sampling and hub-side history | the page of `managed_history.go` | "a period is a whole number of UTC sampling slots folded" | agrees | The design departed from the earlier text, which aligned periods on a 15-minute boundary, and this spec corrected the page. Over a set, a period is a whole number of sampling slots and is folded from minutes, so it does not have to start at a multiple of 15 minutes. It is still counted once. With `points`, periods have equal length across the seam. |
| `docs/architecture/fleet-config.md` | Device metric sampling and hub-side history | the page of `managed_history.go` | "and a period with no sample stays an explicit gap" | agrees | The design departed from the earlier text, which had no exception, and this spec corrected the page. A period with no sample stays an explicit gap. But for one device with `points`, a period too short to hold the start of any slot is left out, because its samples are in the row of the slot around it. A gap there would say that a sample is missing. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | No listener or certificate changes. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Allow first provisioning and later edits" | agrees | A dashboard reads only. It writes no configuration. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able" | agrees | The row lets a feature stay opt-in under an explicit ruling, and the 2026-12-07 ruling on `fleet-interface.md` is that ruling. No gate is added. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | No ExaBGP or BGP package joins or leaves a gate. |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | The Alarms card shows the alarms the hub answers. Their timing does not change. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "a command path names the subject and stops" | agrees | The new selections are pipe keys. No path is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "It may narrow that answer, extend it, transform it" | agrees | The keys narrow the devices of the answer. `reduce` is this command's own, and its rows keep every key of today and gain two counts. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | BGP restart storage is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "renders its scalar key-value block above" | agrees | The shared renderers draw the answer as today. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "are retired into `show bgp`" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "are declarative through configuration editing and `commit`; no" | agrees | No interface command is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`" | agrees | The shell interface commands are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | The history stays one subject, and the web gets no command of its own. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | The three selections are written `limit <key> <value>`, the form this row asks for. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | The two new columns are declared with the others, and the shared renderer fits them to the terminal. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Every operational answer uses lists of rows carrying identity fields" | agrees | The series stays a list of rows. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP peer row changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | No route row changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "One word typed after the command is the value of that selector" | agrees | `figure` stays the default selector of the series command. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "names a view that command registers" | agrees | No view is registered. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | The dispatcher keeps refusing leftover words. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "The type belongs to the command's key" | agrees | `declared` takes a boolean, `label-absent` a label key and `version` a version text. Each declares its type, and a malformed value is refused with its fix. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the value is a registered BGP address-family name only" | agrees | No address family key is involved. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | No spelling is replaced, and none is kept as an alias. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "whose name is the name of one of that command's child commands" | agrees | No view and no child command is added. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | The history part always sends `limit device`, so any device name is read correctly. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form, as on other routers" | agrees | No RIB command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "it narrows the command's own data, in the daemon or the plugin, before the command answers" | agrees | The store selects the devices before it folds them. The part sends every `limit` before `reduce` and `points`. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | No BGP command changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP peer answer changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP summary changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | No BGP state cell changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | No BGP history row changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The two new answer keys, `whole-period` and `part-period`, and the pipe keys are plain lowercase words joined by hyphens. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "When you have a list of peers you index them by peer name" | agrees | No peer list changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip" | agrees | No BGP peer key changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | No BGP peer key changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects a configured name only" | agrees | No BGP peer key changes. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | A dashboard commits nothing. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | No configuration display changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant is added. The page dispatches an operator's command. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | No bus destination changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "limits who may address a participant" | agrees | No bus source list changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No bus message is added. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | No bus filter changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No bus role is involved. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | No bus default is added. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI listener changes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | The same holds here: a request with no account is refused, and nothing is dispatched for it. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route is distributed. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit" | agrees | No route is announced. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | The bus graph is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "commits its recorded changes (delta against its starting configuration)" | agrees | A dashboard opens no configuration session. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | No start order changes. The fleet pages are part of the web server. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured" | agrees | No routing protocol start changes. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming" | agrees | SSH is untouched. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | No routing protocol start changes. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "govern configuration apply order on boot, recovery and live commits" | agrees | No apply step is added. A page reads the accepted tree of its own request. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence by" | agrees | No BGP apply step changes. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | The fleet stress action needs no kernel feature. No interop suite changes. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | No ExaBGP comparison changes. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race" | agrees | No interop fixture changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "one looking glass serves HTTP and HTTPS at the same time" | agrees | No looking glass listener changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | The web listener serves the dashboards as it is. No certificate is selected here. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A web server whose certificate name does not resolve is not started" | agrees | The dashboards add no condition to the start of the web server. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "serves a listener on a non-loopback address over TLS only" | agrees | No looking glass route or listener is touched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane feature is configured here. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | No configuration leaf is added, so no verdict changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | No firewall or VPP code changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No data-plane selector is added. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into" | agrees | No BGP engine step changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | No BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in" | agrees | No BGP policy changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No route is originated or forwarded by this work. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No filter chain changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | A sample interval of 0 leaves the pages serving, and each chart names the setting (AC-19). |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | No data-plane mismatch is possible here. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold for the additional services only" | agrees | The fleet interface is an additional service and never holds the boot. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | The fleet interface is no plugin and adds no `mandatory` entry. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | The boot failure path is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Configuration apply order is independent of process startup" | agrees | No apply step is added and none is reordered. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | No reactor code changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "choose their peers under the lock, release it, and then write" | agrees | No reactor code changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition" | agrees | No BGP peer code changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour" | agrees | A dashboard commits nothing. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No configuration list is added. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | No MPLS code changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Each query is authorized by the viewer's own profile, built-in or not. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session" | agrees | No BGP session rule changes. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | No policy route is involved. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "a service that fails a post-parse check (other than a policy route) is still left out alone" | agrees | No configuration check is added. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR" | agrees | No BGP route advertisement or LLGR setting is touched. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/handler_chart.go | "The proposed alarm defaults apply together. A missing relay grant stays visible while the device is offline. A measured alarm uses its existing threshold duration after reconnect. Causes match within one device. Thomas selected “Use all three defaults”." | agrees | A relay grant is independent of connectivity. Use the hub’s cause result for one device and its configured resource duration. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/handler_chart.go | "Thomas chose the following rule for Resource high at reconnect. “End the old occurrence. Show a new alarm only if fresh samples qualify.”" | agrees | A reconnect ends the old resource occurrence. Its historical opening and clearing survive, and any new qualifying interval has its own identity. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/handler_chart.go | "When a critical alarm becomes visible again after its cause clears, show its toast to an authorized viewer of the affected device. Thomas selected “Show the critical toast”." | agrees | The post-release notification provider checks visibility before delivering the critical recovery toast. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/handler_chart.go | "For Force complete on a staged rollout, Thomas chose “Leave unstarted devices on their prior version”." | agrees | The rollout result distinguishes devices admitted to the change from devices that keep their prior version. |
| `docs/architecture/fleet-interface.md` | Design decisions | the // Design: page of internal/component/web/fleetui/handler_chart.go | "Thomas chose “Add the device Alarms tab”. The post-release device page offers the same authorized alarm rows as the device filter on the estate or group Alarms tab." | agrees | The shared device navigation includes its Alarms tab and uses the same authorized device filter as the estate view. |
| `docs/architecture/fleet-interface.md` | The data source seam | the contract of `HistoryPart` | "The samples of one metric for a device or a `DeviceSet`" | agrees | The design departed from the earlier text, which summed over named devices, and this spec corrected the page. The page names no device. It gives a `DeviceSet`, and the hub selects the devices itself, because the names of a large node cannot be sent in one command. |
| `docs/architecture/fleet-interface.md` | Dashboards | Live fleet interface | "the already-reduced series of at most `dashboardChartBudget` (300) points" | agrees | The design departed from the earlier text, in which the page reduced every series with `Reduce`, and this spec corrected the page. The sample reduces its raw points itself, and the live store supplies reduced, aligned buckets. The limit and the rendering are the same for both. |
| `docs/architecture/fleet-interface.md` | A source answers facts, the package derives | Live fleet interface | "The history part (`HistoryPart`) is the one exception" | agrees | The design departed from the earlier text, which had no exception, and this spec corrected the page. The history part answers reduced periods with their device counts. The cards still derive their presentation from facts. |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "Always-on code MUST NOT import a gated package." | agrees | The optional history provider is linked by its build-tagged hub registration file. The hub build without the web component has no import or dashboard route. |

## Data Flow (MANDATORY)

### Entry Point
- A dashboard request for the estate, a group node or a device.

### Transformation Path
1. A card asks its part. A chart card turns its node into a `DeviceSet`, or shows why it cannot.
2. The history part takes the viewer of the request and sends one `show fleet sample series` line for each series, with `limit figure`, `limit from`, `limit until`, `points`, and the selection. A set adds `limit declared true` and `reduce`.
3. The daemon authorizes the line and limits it to the viewer's devices. A query over a set waits for one of the two places in the hub, of which one account holds at most one, or is refused as busy. The store folds slice by slice and answers buckets.
4. The part maps the rows to a `Series`, and `chartAnswer` maps that to the chart JSON.
5. The card renders its count or chart, the state of a part that gave no answer, or the reason why the hub cannot chart the node.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Web to daemon | The viewer's bound dispatcher (`fleet-ui-2` package 1e), over `serverDispatcher` in `cmd/ze/hub/main_servers.go` | By reading: it carries the account, the remote address and the session's authorizer |
| Operator text to command line | A device name, a label key, a label value and a version are quoted for the dispatch line. A value the grammar cannot carry is refused on the card, and nothing is sent | No: `TestHistoryPartQuotesSelections` is to prove it |

### Integration Points
- `register_dashboard_pages.go` owns card registration. The history part is registered in the real build, beside the estate part of `fleet-ui-2`.
- First rendering, the retry and the chart refresh need only hub-held facts. AC-2 also needs the event part of `fleet-ui-9`. Without it a page renders and does not update by itself, as `fleet-ui-2` states for an absent event part.

### Changed-Wire Census

**Search evidence:** Searched the in-tree Go, templ, JS, HTML and functional fixtures for dashboard-chart, data-chart-url, DeviceSeries, EstateSeries, HistoryUsage, chartDataSeries, fleet-chart.js and `show fleet sample series`. chartAnswer writes the current chart JSON; lines in fleet-chart.js reads average and maximum series and the sample package supplies raw points. The live provider is new.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|---|---|---|---|---|
| `show fleet sample series` line and rows | writer of the rows | `internal/component/managed/cmd_history.go`, over `QuerySeries` in `internal/component/managed/hub/managed_history.go` | `HistorySeriesRow` holds value, sum, max, ratio, contributors, missing, coverage and gap. | No key of the answer is renamed or removed. A row of a set gains `whole-period` and `part-period`. The line gains three `limit` keys. A set sum and a set ratio change their value, any set row may lack `max`, a period is widened to whole sampling slots, and slots are grouped by time. A set query may be refused as busy. |
| same | reader | `internal/component/managed/cmd_history_test.go`; `internal/test/fixture/misc_fixture_managed_fleet_history.go` with `test/managed/fleet-history-reconnect.ci`; the command renderers | Each reads rows by key. `max` is already optional. | The tests stay. A value may change only where "What the series command must answer" and "How a set is added up" say so. |
| the saved latest record of a device, `meta/fleet/history/latest/{name}` | writer | `internal/component/managed/hub/managed_history.go`, `encodeHistoryLatest` | `persistedHistoryLatest` holds the interval of the last sample. | It gains the longest earlier interval and its time, both left out when there is none. |
| same | reader | `internal/component/managed/hub/managed_history.go`, `decodeHistoryLatest`, called by `LoadFromStore` | A search for the key finds no other reader. | A record without the two is read as today. |
| selected history series and usage | writer | `internal/component/web/fleetui/history/history.go` (new); `internal/component/web/fleetui/sample/source.go` and `sample/history.go` | `source_history.go` defines DeviceSeries, EstateSeries and HistoryUsage. | Both answer the one reduced shape. The sample calls `Reduce` over the raw points it generates. |
| same | reader | `internal/component/web/fleetui/handler_chart.go`, chartSeries and chartAnswer; `handler_admin.go`, adminHistoryContent; the tests `dashboard_test.go`, `manage_test.go`, `sample/source_test.go`, `sample/estate_test.go` | A search for the three method names finds these files and no other. | Each moves to the new shape in package 1. |
| dashboard-chart HTTP JSON | writer | fleetui/handler_chart.go dashboardChartFragment and chartAnswer; component_card.templ and its generated file place the chart URL/legend data in the DOM | chartData and chartDataSeries carry the time axis, unit, named values, maxima and empty/refusal text. | Keep parallel arrays aligned with UTC slots and use null for gaps. |
| same | reader | fleetui/assets/fleet-chart.js lines and chart drawing; dashboards in fleetui/dashboard_test.go and the headless web suite; browsers loading the chart URL | The JS matches series to legend data and consumes the optional maximum; golden ChartCard and Dashboard fixtures preserve the DOM contract. | Retain the existing chart envelope, and add the end of each period, and to each series the devices of each period: whole, part, and in the set. A busy refusal adds the seconds to wait. Consume typed missing and failure states inside the relevant card. |

## Risks & Assumptions

| ID | Statement | Validated by | Outcome |
|----|-----------|--------------|---------|
| A-1 | A row says whether its value, maximum and ratio exist | Reading `HistorySeriesRow` and `accumToSeriesRow` | Confirmed: they are optional, and `gap` is explicit |
| A-2 | The overall health a device reports is its worst component | Reading `HealthReport.Validate` | Confirmed: any other report is refused |
| A-3 | The device facts of a query can carry the software version | Reading `managed_alarms.go`, which reads it from the retained inventory of the registry device | Confirmed |
| A-4 | The sample interval has one default | Reading `DefaultHubHistoryConfig` and `ExtractHubConfig` | Confirmed |
| A-5 | Devices do not sample in the same minute | Reading `sessionSampler.run` in `internal/component/managed/sample.go`: the first sample is sent when the session starts, and a ticker counts from there. Nothing aligns it to the clock | Confirmed by reading. Devices that connect together do sample together, and their sum is right today too |
| A-6 | A session cannot be superseded while one of its samples is handled | Reading `serve`, `admitOnListener` and `disconnectDevice` in `managed_serve.go` | Confirmed: `serve` is serial, and a second session is refused while the first is there |
| A-7 | The store keeps the values of each minute for its whole retention | Reading `buildReducedBucketsLocked`, which reads them from the 15-minute ring (`minuteAt`) | Confirmed |
| R-1 | A set query over 4,096 devices holds the store's lock, which sample reports need | It holds it in slices. Package 5 measures the holds and the wait of a sample; "Bounds and identity" sets the limits | Mitigated. `./le test integration stress-fleet` and five more runs of its history test, quiet Mac, 2027-01-01, all passed: `single_total_hold` 308 to 316 ms (limit 1 s), `single_max_hold` 0.70 to 0.75 ms (10 ms), `sample_store_max_wait` 2.6 to 14.8 ms (50 ms), `server_lock_max_wait` 4.2 ms (50 ms). With queries running together a single hold read up to 25.9 ms, on which the test sets no limit. On a loaded Mac the time limits are missed. Over the fixes of web-1 to run3-1, on a Mac that was not idle, 2027-01-01, passed: `single_total_hold` 462 ms, `single_max_hold` 2.1 ms, `sample_store_max_wait` 12.7 ms |
| R-2 | The arrays of the fold and the copy of the device facts may pass 8 MiB, or the copy may take more than 20 milliseconds | Package 5 measures both | Mitigated. The same runs as R-1: `meta_copy_max_hold` 0.98 ms (limit 20 ms), `alloc_per_query` 1.78 MiB (8 MiB), 184.8 to 192.7 queries a minute (at least 50). Over the fixes of web-1 to run3-1: 2.29 MiB a query, 160 queries a minute |
| A-8 | The hub keeps the interval at which each device sent its last sample, also over a restart | Reading `Ingest`, `encodeHistoryLatest` and `decodeHistoryLatest` | Confirmed: `lastIntervalSec` and `last-interval-sec`. It keeps no earlier interval, so package 3b adds the longest one |
| R-3 | A page asks for the points of a device chart from the hub's interval of now. After the interval is lowered or set to 0, an older period of a device chart may show gaps where no sample was missed. A set has no such gap, because its periods are widened | None: it follows from how the page asks | Accepted, and stated on the operator page |
| R-5 | More open dashboards than the store can serve get refused refreshes | Package 5 measures how many it serves, at least 50 set queries a minute | Accepted: a refused chart keeps its drawing with its time, and samples do not wait longer |
| R-6 | A set total can read low, a mark can stay on, or an outage can go unmarked, in the cases of "Known limits of a set total" | None: they follow from what the hub stores | Accepted, and stated in the operator guide and in the help of the command |
| R-4 | `fleet-ui-2` or `fleet-ui-9` changes an interface named here before it lands | Each package names what it waits for, and rereads it first | Accepted |

### Known limits of a set total

These limits follow from the approved design. They add to "What stays inexact"
in the Task and change no rule. Where one narrows a sentence of the approved
text, the last column names that sentence. The help of the command and the
operator guide state all six.

| Limit | When | What the operator sees | The sentence it narrows |
|-------|------|------------------------|-------------------------|
| L-1 | `Ingest` stores the hub's interval of now, not the rate at which the device sends. After the interval was lowered, a device whose configuration fetch fails keeps its old rate | In ranges that start after its last sample from before the change, its share of the total reads low, and the device is marked as there for a part of the period, or as missing. This lasts until the device has fetched the new interval | AC-24, "Every total reads 300", which holds for devices that took the new interval |
| L-2 | Sampling is off after samples every hour. The page then ends the range on a whole minute, which can be inside an hourly slot | The first and the last period can read low, with devices marked as missing whose sample lies outside the range. The periods between them stay right | AC-19, "reads the same as before sampling was turned off" |
| L-3 | A period is one sampling slot long, as each row is without `points` at the default interval of 1 minute | One late or lost sample leaves the device out of that row, which counts it as missing. No slot can be forgiven, because the period has no other | "The value of a sum", "One late or lost sample does not lower the total", which needs a period of at least two slots |
| L-4 | A declared device has been offline for long, never sends the figure, or was added during the range | Every period that it lacks is marked, so the band and the entry "Not every device reported" can be on all the time. The legend and the cursor say how many devices each period covers | None: the mark is right, and does not mean a new fault |
| L-5 | The interval was one hour, was lowered, and the range still holds a sample from before that | Slots stay one hour long, and one missed slot of a period is forgiven. So an outage of nearly three hours, with one whole slot in it, can go unmarked | AC-24, whose periods "of at least 5 minutes" are here of at least one hour |
| L-6 | The interval was lowered before the hub ran this change, so the saved record holds no earlier interval | A total over a range that holds the samples from before can read low, with devices marked as there for a part of the period, until those samples leave the retention, at most a week | AC-24, "also after the hub restarts", which holds for an interval lowered after the upgrade |

### The wait between two figures

This completes "The limit on set queries" in the Task, which says that a query
without `limit figure` gives back its place after each figure "and waits for the
next one until its request ends or the hub stops serving".

A query is admitted when it gets its first place. From then on:

| Rule | Detail |
|------|--------|
| It keeps its admission | A later wait counts neither in the 10 that wait in all nor in the 3 of its account. So it takes no waiting place from another query, and "at most 10 waiting" counts the queries that are not admitted yet |
| It cannot be refused as busy | Neither limit is judged again, and the 5 seconds hold for the first wait only. Only the end of its request, or the hub that stops serving, ends a later wait |
| It waits its turn | Its time in the queue starts when it gives back its place. A free place goes, as for every query, to the one that waits longest among those whose account has none that runs |

The turn cannot be counted from the admission. The query would then be the oldest
in the queue, take its place straight back, and let no other query in between two
figures.

An admitted query always finishes unless its request or the hub ends: a later
query goes behind it, so only the finite number already in the queue can go
first. While it waits it holds no lock and no place, only the rows it has folded,
within the limits of one answer. The pages always send `limit figure`, so only an
operator's own command meets this wait.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A device dashboard on a real build with a reporting device | → | the history part over `fleet-8`'s series query, the chart card | `test/web/fleet-dashboard-history.wb` |
| `show fleet sample series` with each new key | → | `handleFleetSampleSeries` and the selection of `QuerySeries` | `test/managed/fleet-history-selection.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestHistoryPartDrawsFleet8Series` | `internal/component/web/fleetui/history/history_test.go` | AC-9: each metric against the rows of a recorded answer, a missing ratio, an absent maximum, a refusal | |
| `TestHistoryPartRefusesARequestWithoutAViewer` | same | AC-17: no command is sent | |
| `TestHistoryPartRunsAsItsViewer` | same | AC-17: two viewers, two identities, no shared answer | |
| `TestHistoryPartQuotesSelections` | same | A label value with a space, a quote or a pipe character reaches the command as one value or is refused | |
| `TestHistoryPartShowsABusyHub` | same | AC-14 and AC-26: the refusal that the hub writes, taken from its own function, becomes `ErrHistoryBusy`, and the chart JSON holds its words, its fix and the 10 seconds. Another refusal gives no seconds | |
| `TestHistoryPartEndsASetAtAWholeSlot` | same | A set is asked up to the end of the last sampling slot that has ended, over an unchanged length. A device is asked up to now | |
| `TestHistoryUsageFromStorageAnswer` | same | AC-9: usage, no oldest sample, the refusal of the storage right | |
| `TestEveryAbsentPartRendersNotAvailable` (`fleet-ui-2`'s) | `internal/component/web/fleetui/absent_walk_test.go` | Every card, and the `dashboard-card` fragment, with each part absent and failing. It stays green in every package that changes one. It asks for `dashboard-chart` and judges no place in it | |
| `TestDataFragmentsDeclareTheirKind` | same | AC-22: the walk refuses a data fragment that answers markup, a markup fragment that answers JSON, a data fragment with no proof in the table, and a proof that no registration uses. It runs over a registry of its own, as `TestAbsentPartWalkFindsAPlainValue` does | |
| `TestChartAnswerNamesTheMissingPart` | `internal/component/web/fleetui/dashboard_test.go` | AC-22: every chart of a device, a group node and the estate, with the history part absent and with it failing: the message, no line, no expected time, and never "No samples have been reported yet". A part that answers with no sample still gives that sentence when no device of the chart ever sent one. `TestDashboardChartWithoutSamplesInThePeriod` holds "No samples were reported in this period", for when one did or when nothing says | |
| `TestDashboardEstatePageRendersEveryCard` (exists) | `internal/component/web/fleetui/dashboard_test.go` | AC-3: every card of the estate. It gains a run with every device offline, and the same for a group node | |
| `TestHistoryPartSelectsASet` | `internal/component/web/fleetui/history/history_test.go` | AC-11 on the page: the line of each kind of `DeviceSet`, each with `limit declared true` and `reduce`, and a legend that reads "of 2" for two declared devices | |
| `TestSeriesOfOneDeviceCopiesItsFactsOnly` | `internal/component/managed/hub/managed_history_test.go` | A query that names one device copies the facts of that device only, and answers the same rows | |
| `TestDashboardPeerLinksCountTheirRows`, `TestDashboardInterfaceLinksCountTheirRows`, `TestDashboardAlarmLinksCountTheirRows`, `TestDashboardPausedRolloutLinkCountsItsRows` (exist) | `internal/component/web/fleetui/links_test.go` | AC-1 for these counts | |
| `TestDashboardDonutCountsEqualTheirRows`, `TestDashboardAttentionCountsEqualTheirRows`, `TestDashboardEstateFiguresLinkTheirRows` (exist) | `internal/component/web/fleetui/dashboard_test.go` | AC-1 for the other counts. The first gains the two health lines | |
| `TestDashboardCardsFollowADeviceEvent` | same | AC-2 for the Needs attention card: a device diverges, its event makes the content and tree regions stale on the stream of the estate page, and the two fragments then answer the new counts of the Devices card, the Needs attention card and the tree | |
| `TestDashboardChartHonoursTheRange`, `TestDashboardRangeSelectorMarksTheCurrentRange` (exist) | same | AC-4 at the data | |
| `TestDashboardFailingCardKeepsThePage` (exists) | same | AC-5 | |
| `TestChartAnswerSaysThatItFailed` | same | AC-5 for a chart: the JSON of a part that failed says so; a busy hub, a missing part, no sample and an unknown chart do not. The card holds its retry | |
| `TestManageHistoryWithoutASample`, `TestManageHistoryOfSomeDevices`, `TestManageHistoryOfTheWholeHub` | `internal/component/web/fleetui/manage_test.go` | AC-9 on the history page: no sample, an account that reads some devices, and the whole hub | |
| `TestHistoryUsageSaysWhatItCovers` | `internal/component/web/fleetui/history/history_test.go` | AC-9: the cover comes from `whole-hub`, a cap comes only with it, and an answer without it is refused | |
| `TestQueryStorageSaysWhetherItCoversTheWholeHub` | `internal/component/managed/hub/managed_history_test.go` | AC-9: `whole-hub` for each kind of account, with and without samples | |
| `TestDashboardOfflineDeviceShowsTheOfflineState` (exists) | same | AC-6. It gains the end of the series: the last bucket with a value holds the last sample, and every later one is a gap | |
| `TestDevicesCardCountsDegraded` | same | AC-8: the segment, its link, Quick info of a connected device, the line "Last reported health" in Quick info of an offline and of a diverged one, and the line that carries the command's count when an offline device last reported degraded | |
| `TestDevicesCardAgreesWithFleetHealth` | `cmd/ze/hub/fleet_ui_health_test.go`, under the build constraint of `register_fleet_ui_estate.go` | AC-8 on a real build: a managed server holds the reports of one connected and one offline degraded device, and the card's figures are compared with the answer of `show fleet health` | |
| `TestDashboardChartAnswersBuckets` | `internal/component/web/fleetui/dashboard_test.go` | AC-7, AC-10, AC-23: gaps, the devices of each period (whole, part, in the set), no second reduction. The sample counts them too, for an estate with a device that was away for half of a period | |
| `TestDashboardChartsOfAGroupNode` | same | AC-13: every kind of level, a level whose part is absent, and no query for the refused ones | |
| `TestLatestFigureShowsItsAge` | same | AC-3: below, at and above three intervals, an interval of 0, a clock ahead | |
| `TestChartWithoutSamplesNamesTheSetting` | same | AC-19 | |
| `TestSampleSeriesDeclaredOnly` | `internal/component/managed/hub/managed_history_test.go` | AC-11 | |
| `TestSampleSeriesSelectsMissingLabelAndVersion` | same | The two other keys, alone and with `limit label` | |
| `TestSetSumWithDevicesInDifferentMinutes` | same | AC-12 and AC-20, over the 1-minute and the 15-minute slots and over a period of 34 minutes. Its cases: three devices in three minutes; the failover, 838 and no maximum; a last period that some devices have not reported in yet; a device there for a part of the period; one lost sample, which does not lower the total; one contributor; devices in the same minutes, which have a maximum; an interval of 15 seconds with a different number of samples in each minute. Every row of every case that has both holds a maximum at least as high as its value | |
| `TestSetRowsCountWholeAndPart` | same | AC-23, over the 1-minute and the 15-minute slots. Its cases: one of three devices without a session for half of a period: 250, 2 whole, 1 part, 0 missing; the failover of AC-20: 1 whole, 1 part; one missed slot, still whole; two missed slots, a part, also when each sample was refused because the one before it came late into the same slot; a device missing for the whole period; every device silent for half of it, so all are a part and the value is the average of the rest; a mean figure. In every case the counts add up to the set, and a device weighed below its full average is a part. A row of one device has neither key | |
| `TestSetSlotFollowsHeldIntervals` | same | AC-19 and AC-24, each with three devices of 100 and a total of 300: samples every 5 minutes and every hour, then an interval of 0; the interval lowered from 5 minutes to 1, over a range before, across and after the change; lowered twice; raised; a device away since before the change, which does not widen a range after its last sample. The same after the store is saved and loaded. A record that lacks the two new values loads, and a range with samples from before the change then reads low with the devices marked (L-6), while a range after it reads 300. A device that keeps its old rate after the change is marked in each period that reads low (L-1). With an interval of 0 after hourly samples, the periods that the range does not cut read 300 (L-2) | |
| `TestSetPeriodsHoldWholeSamplingSlots` | same | With an interval of 5 and of 7 minutes: a request for narrower periods is widened, each row has its start and end on a slot, there are never more rows than `points`, and the total of steady devices is their sum in every row that the range does not cut | |
| `TestPointsGroupByTime` | same | A week has periods of equal length across the one-day seam, for one device and for a set | |
| `TestQueriesFoldInSlices` | same | AC-21: with a query over more devices than one slice, a waiting sample is stored before the query ends. The same for a latest and a storage query. A device deleted between two slices is in no later slice | |
| `TestSetQueriesShareOneLimit` | same | AC-14, with each query from an account of its own unless said: two set queries run, whichever surface asked; the third waits and is then refused with its fix; the eleventh to wait is refused at once; a canceled request leaves the wait; a query that names one device passes without a place; a query with no figure lets another in between two figures | |
| `TestAdmittedSetQueryAlwaysFinishes` | same | "The wait between two figures": a query with no figure gives back its place while 10 others wait, 3 of them of its own account. It is not refused, also after more than 5 seconds, and answers every figure. Its wait takes no waiting place: with it in the queue, 10 others can wait and the eleventh is refused. A query that waited before it runs first, and one that comes later runs after it. The end of its request, and the stop of the hub, each end its wait | |
| `TestSetQueriesAreFairToAccounts` | same | AC-25: with five queries of one account, one runs, three wait and the fifth is refused at once. A query of another account then runs, although it came last. When the running one of the first account ends, its next one runs. A free place stays free while only that account waits. Requests without a name count as one account | |
| `TestSampleReportReleasesServerLock` | `internal/component/managed/hub/managed_serve_test.go` | AC-21: with the store's lock held by the test, a sample waits and the server's lock can still be taken. Two samples of one session are stored in their order | |
| `TestSampleReportDuringDeletion` | same | AC-21: the record is deleted before, while and after the sample waits. No history and no alarm of the device is left, and the next sample starts a new history | |
| `TestSampleReportUndeclaredMeanwhile` | same | AC-21: the device is undeclared while its sample waits. The sample is kept, and no alarm is judged | |
| `TestApplyReadsHistoryNamesBeforeTheServerLock` | `internal/component/managed/hub/managed_apply_test.go` | An apply that removes a device does not wait for the store with the server's lock held, and a device with history, or with its first sample on the way, keeps its record | |
| `TestShippedZeLinksNoFleetSample`, `TestFleetUITagLinksFleetUIWithoutSample` | `cmd/ze/fleet_sample_absent_test.go` | AC-18: the history package is in neither the default `ze` nor any other shipped flavor, and is in the fleet build | |
| `TestZemLinksOnlyItsOwnGates`, `TestZemDemoLinksOnlyItsOwnGates` | `cmd/ze/zem_test.go` | AC-18: `zem` must link the history package, and `zem-demo` must not | |

### Boundary Tests

| Input | Below | At | Above |
|-------|-------|----|-------|
| Age against three intervals | Not marked | Not marked | Marked |
| Points for a span: 1 to 300 | A span shorter than two intervals asks for 1 | 300 | A longer span asks for 300 |
| Set queries at once: 2 | 1 runs | 2 run | The third waits |
| Set queries that wait for their first place: 10 | The ninth waits | The tenth waits | The eleventh is refused at once |
| Set queries of one account that wait for their first place: 3 | The second waits | The third waits | The fourth is refused at once |
| Sampling slots a device missed in a period: 1 | None missed: full average, whole | One missed: full average, whole | Two missed: weighed by its share, a part |
| Age of a device's last sample at an interval against the start of the range | Newer: its interval counts | Equal: its interval counts | Older: its interval does not count |
| Period of a set against the sampling slot | A narrower one is widened to one slot | One slot | Rounded up to whole slots |
| Refresh: 60 seconds | An interval of 1 second refreshes at 60 | 60 | An interval of 3,600 refreshes at 3,600 |

### Functional Tests

| Test | Proves |
|------|--------|
| `test/web/fleet-dashboard-history.wb` | On the `fleet-hub` server of `fleet-ui-2` package 4: AC-1 for the Devices card and its linked table; AC-9, by the latest value and the coverage in the legend of a device chart and of an estate chart; AC-4, by the address and the subtitle after a click on the week |
| `test/web/fleet-dashboard-charts.wb` | On the sample build: AC-15, `data-chart-loads` stays 1 after a script step replaced the cards; AC-16, `data-chart-dots` is 1 for a device whose generated history holds one lone sample; AC-4, each chart names the new range and has loaded once for it; AC-23, the estate's traffic chart of a week has `data-chart-partial` above 0, because generated devices were away, and shows the legend entry and its sentence; AC-26, `data-chart-parallel` is 1 on the estate page, and on the page of the version node 1.3.9, whose first set query the sample refuses as busy, the first chart shows the busy words and is then drawn without a reload |
| `test/web/fleet-dashboard-offline.wb` | On the sample build, which holds devices that are away. AC-6, with `core-par-02`, offline for 22 minutes: Quick info, the offline state with its last-seen time, no Peers card, and the CPU chart with a latest value and its time in the legend. AC-7, with `edge-par-02`, connected again after five hours away: its CPU chart of the week has `data-chart-gaps` of 1. Five hours are several periods of that chart, so the gap does not depend on where a period starts |
| `test/web/fleet-dashboard-live.wb` | On `fleet-hub`: AC-2 and AC-15. The browser commits another secret for `edge-01` on the hub, on the same server kind on which `fleet-labels-commit.wb` of `fleet-ui-2` commits a label. The hub ends that session, as `internal/component/managed/hub/managed_apply.go` does for a changed secret, and the client cannot log in again. Without a reload the Devices card counts one Offline, the tree shows it, `data-chart-loads` stays 1 and each chart keeps its plot. Before that, a configuration `edge-01` rejects adds its line to the Needs attention card |
| `test/web/fleet-history-usage.wb` | On `fleet-hub`: AC-9 for the history administration page. The page reads `whole-hub` of the real command and says "of the whole hub", with the size against the cap |
| `chart-retry-part-fails`, `chart-retry-request-fails` of `TestFleetPagesNarrowAndKeyboard` | AC-5 for a chart, in a browser: the first load fails, the other charts draw, the failed one asks for nothing by itself, a retry that fails keeps the error, and a retry that is answered draws the plot and clears it |
| `test/managed/fleet-history-selection.ci` | AC-11, the `whole-period` and `part-period` keys of a set row, and the three keys as an operator types them, with a refusal for each malformed value and for each key after `reduce` |
| `TestFleetHistorySetQueryCost` in `internal/component/managed/hub/managed_history_perf_test.go`, behind the `fleetperf` tag | AC-14: 4,096 devices, four labels each, with one week of samples. Samples of all devices arrive, through `recordSampleReport`, while two estate queries of a week, of two accounts, run again and again. It measures the longest hold and the total hold of the store's lock for one query, the longest wait of a sample for the store, the longest wait for the server's lock, the memory of one query, and the set queries answered in a minute. It asserts every limit of "Bounds and identity" and the 50 queries a minute, and logs the figures |

`fleet-hub` has one device, which is connected while its history is read, so
AC-6 and AC-7 have their browser case on the sample build. No build has a source
that fails on demand, so no `.wb` file can show AC-5. Its unit test proves it over
the handlers the browser reaches. The retry of a chart is the script's, so
`TestFleetPagesNarrowAndKeyboard` proves it in a browser, over a sample estate
whose history the test makes fail. The one busy answer of the sample for AC-26 is no such
failure: it comes once, on one node, and gives a wait of 3 seconds in place of
10, so the words can be read and the chart is drawn within the 15 seconds that a
browser step waits.

Package 10 also adds the estate, group and device dashboards to
`TestFleetPagesNarrowAndKeyboard` in
`internal/component/web/testing/fleet_pages_integration_test.go`, the shared
browser check that `fleet-ui-2` package 10a creates. It proves AC-7 (narrow
windows) and AC-8 (the keyboard) of the umbrella on them.

### How these tests run in CI

| Tests | Where they run |
|-------|----------------|
| The unit tests of `internal/component/web/fleetui`, its `history` package and `internal/component/managed` | The unit and race stages of today. These packages have no build tag |
| The `test/web/fleet-*.wb` cases | Nothing in CI builds `ze_fleet_ui` today, and the web suite skips them there. `fleet-ui-2` package 10 owes this: its `fleet-web` action and stage build the sample and the real `ze` and run the cases of each. The cases here join by their build tag options |
| `cmd/ze/hub/fleet_ui_health_test.go`, a Go test behind `ze_fleet_ui` | No stage, also after that package, which runs browser cases only. Package 11 here adds the tagged Go tests of `./cmd/ze/hub/` to the real build of the `fleet-web` action |
| `test/managed/fleet-history-selection.ci` | The managed functional suite of today |
| `TestFleetHistorySetQueryCost` | In no CI run, as every `fleetperf` test: a shared runner gives no stable time. The main thread runs `./le test integration stress-fleet` for package 5, and again when the store or the sample path changes |

## Files to Modify
- `internal/component/web/fleetui/source_history.go` - the reduced contract, `DeviceSet`, the metric `devices-reporting`
- `internal/component/web/fleetui/handler_chart.go` - bucket mapping, points, coverage, refresh, sampling off
- `internal/component/web/fleetui/handler_dashboard.go`, `internal/component/web/fleetui/handler_dashboard_cards.go`, `internal/component/web/fleetui/handler_dashboard_device.go`, `internal/component/web/fleetui/register_dashboard_pages.go` - the set of a node, the texts of a chart that is not drawn, the two health lines of the Devices card, the last reported health in Quick info, the age marks, the "Devices reporting" title
- `internal/component/web/fleetui/summary.go` - `Reduce` answers the new bucket; old readings are counted beside `Figures`
- `internal/component/web/fleetui/register_devices.go` - the `health` filter field, bound to the inventory-health part
- `internal/component/web/fleetui/handler_admin.go` - the refusal, the empty oldest sample, and the words "of the whole hub" beside the totals
- `internal/component/web/fleetui/component_card.templ`, its generated file and `internal/component/web/fleetui/component_gallery.go` - the coverage, the age and the chart card without a plot
- `internal/component/web/fleetui/assets/fleet-chart.js` - kept data, also after a refused refresh, dots, the time of the latest value, coverage at the cursor, the band and the legend entry of a partial period, the queue of the page, the wait for a busy hub, the five attributes a browser test reads
- `internal/component/web/fleetui/source_errors.go`, `pkg/fleet/sample.go` - `ErrHistoryBusy`, and the problem sentence of a busy hub
- `internal/component/web/fleetui/pages.go`, `internal/component/web/fleetui/handler_fragment.go` - the declared kind of a fragment, with every registration of one
- `internal/component/web/fleetui/sample/source.go`, `internal/component/web/fleetui/sample/history.go` - the sample reduces its own points; one device gains a lone sample between two gaps; the devices of each period are counted; the first set query of the version node 1.3.9 is refused as busy, so the state can be judged and tested
- `internal/component/web/fleetui/dashboard_test.go`, `internal/component/web/fleetui/links_test.go`, `internal/component/web/fleetui/absent_walk_test.go` (made by `fleet-ui-2` package 2j), `internal/component/web/fleetui/manage_test.go`, `internal/component/web/fleetui/summary_test.go`, `internal/component/web/fleetui/visual_test.go`, `internal/component/web/fleetui/golden_dashboard_test.go` and its golden files, `internal/component/web/fleetui/sample/source_test.go`, `internal/component/web/fleetui/sample/estate_test.go`
- `internal/component/managed/cmd_history.go`, `internal/component/managed/cmd_history_test.go`, `internal/component/managed/yang/ze-managed-cmd.yang` - the three keys and their help. The help of the command and of `reduce` and `points` says how a set is added up, that `points` is a ceiling and a set period is widened to whole sampling slots, when there is no maximum, what the two counts of a partial period mean, what stays inexact, and L-1 to L-6 of "Known limits of a set total". `cmd_history.go` also declares the two new columns, and hands the request's context and its account to the query, so a wait ends with its request and counts for its account
- `internal/component/managed/hub/managed_history.go`, `internal/component/managed/hub/managed_history_test.go` - the selection, the set sum and maximum, the periods, the slot interval with the longest earlier one that is saved, the two counts, the one-pass fold in slices, the generation a sample is checked against, and the limit on set queries with its share for one account
- `internal/component/managed/hub/managed_serve.go`, `internal/component/managed/hub/managed_serve_test.go` - the sample path without the server's lock, the version in the device facts, and the facts of one device for a query that names it
- `internal/component/managed/hub/managed_apply.go`, `internal/component/managed/hub/managed_apply_test.go` - the names with history, read before the server's lock
- `internal/component/managed/hub/managed_record_store.go` - the comment that says why the fence stays under the server's lock, and what it can wait for
- `internal/component/command/registrywalk/census_kinds_test.go` - the three keys
- `internal/le/test/integration/gates.go` - `stress-fleet` stays one action. It gains the package `internal/component/managed/hub` and the test `TestFleetHistorySetQueryCost`
- `cmd/ze/fleet_sample_absent_test.go`, `cmd/ze/zem_test.go` - the history package joins the lists of AC-18

### Pages to correct
- `docs/architecture/fleet-interface.md` - "The data source seam": the history answers a set the hub selects, not named devices, and a fragment declares its kind. "Dashboards" and "A source answers facts, the package derives": who reduces, the parts of the cards, which nodes have charts
- `docs/architecture/fleet-config.md` - "Device metric sampling and hub-side history": how a set is added up, the peak that is absent when a minute lacks a contributor, the three keys, the two locks and their order, and the limit on set queries with its share for one account and the wait between two figures. In "Coarse ring", the sentence on the 1-day seam says instead that a set period is a whole number of sampling slots folded from minutes, that `points` gives periods of equal length across the seam, that each minute is counted once, and that a period with no sample is an explicit gap (`gap: true`), while a period of one device too short to hold the start of a slot is left out. New sentences give the slot interval, the saved earlier interval, and the counts of a partial period
- `docs/architecture/api/commands.md`, `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md`, `docs/features/cli-commands.md` - the three keys, and the two counts of a partial period in the answer
- `docs/guide/fleet-config.md`, `docs/features/fleet-management.md` - an example of the keys, what a chart covers, "What stays inexact", L-1 to L-6 of "Known limits of a set total" with what the operator sees in each, R-3, and how many open dashboards the hub serves, from the measurement of package 5
- `docs/guide/fleet-interface.md` - the section "Dashboards and charts" of the guide page that `fleet-ui-2` package 3b creates. Package 6 writes the charts: the ranges, the coverage of a set, the nodes without charts and a busy hub. Package 7 adds the gaps and the time of the latest value, 7a the mark of a partial period, 8 the age of a reading and the text for sampling off, 9 the cards and their links, and 10 what follows a live event
- `docs/functional-tests.md` - the row of `stress-fleet`, which names one test today and gains `TestFleetHistorySetQueryCost`, and the row "Fleet review web" with the cases of the real build and the tagged Go tests of the hub

## Files to Create
- `cmd/ze/hub/register_fleet_ui_history.go` - links the history part under the build constraint of `fleet-ui-2`'s `register_fleet_ui_estate.go`: the web and fleet UI tags, without the sample tag
- `internal/component/web/fleetui/history/register.go`, `internal/component/web/fleetui/history/history.go`, `internal/component/web/fleetui/history/history_test.go` - the live history part
- `internal/component/managed/hub/managed_history_perf_test.go` - the measurement of AC-14
- `cmd/ze/hub/fleet_ui_health_test.go` - the card against `show fleet health`
- `test/web/fleet-dashboard-history.wb`, `test/web/fleet-dashboard-charts.wb`, `test/web/fleet-dashboard-offline.wb`, `test/web/fleet-dashboard-live.wb`, `test/managed/fleet-history-selection.ci`
- `internal/le/test/functional/fleetweb.go`, `internal/le/test/functional/fleetweb_test.go` - `fleet-ui-2` package 10 makes both. Package 11 adds the tagged Go tests of `./cmd/ze/hub/` to their real build

## Design presentation

### What changes

The dashboards of the prototype draw a real hub's devices.

| Operator | Sees |
|----------|------|
| Opens a device, a label node or the estate on `zem` | Charts from the hub's history, with gaps where no sample arrived, and the number of devices each total covers |
| Opens a node of the state view | Every other card, and chart cards that say why they have no chart |
| Has an offline device that last reported a degraded component | It counts as Offline in the ring. A line below gives the count that `show fleet health` gives, with its link |
| Types `show fleet sample series` on any `ze` hub | Three more selections, and a total over devices that sample less often than each minute. When every device reported for the whole of a period, its total is right within "What stays inexact". Each row of a set counts the devices that reported for the whole period, for a part of it and not at all, and a total can be lower than the real traffic when one of the last two is not 0. "What stays inexact" gives every limit. A request for periods narrower than the sample interval is answered with wider ones, and each row says its start and end. When two such queries over a set run already, or one of the same account, the line waits, and may be told to ask again in 10 seconds |
| Looks at a total while a device has lost its session | A period with a mark at its foot, and for example "2 of 3 devices for the whole period, 1 for part of it". Three devices of 100 each, one without a session for half of the period, read 250. The page says that the real traffic can be higher |
| Turns sampling off, or lowers the interval | The totals of the samples that are held stay right |
| Has a device that sends samples while a long query runs | Nothing: the hub keeps answering devices and pages |

### Before and after

| Before | After |
|--------|-------|
| `zem` has no source for charts | `zem` draws them. `zem-demo` keeps its generated ones |
| A traffic total over devices sampled every 5 minutes reads about a fifth of the truth | It reads the sum of what the devices sent, each weighed by how long it was there |
| A period counts a device as covered when it sent one sample in it | It says how many devices reported for the whole period, how many for a part of it, and how many not at all, and the chart marks the period |
| Every chart of a page asks at the same time | The page asks for one after another, and a chart that finds the hub busy says so and asks again |
| The maximum of a set is taken over any minute, also one that misses devices | It is given only where it is exact, and is never below the average |
| One long history query stops the hub's server, because a sample waits for it with the server's lock held | A sample holds no server lock while it waits, and it waits for a slice of a query |
| The legend gives the latest value, however old it is | It gives the time of that value too |
| A live update asks for every chart again | It asks for none |
| A single sample between two gaps is invisible | It is a dot |

An offline device shows Quick info, its offline state and its charts. An unauthorized or unavailable series gives a message on its card, and the other cards render.

### Alternatives set aside

| Alternative | Why not |
|-------------|---------|
| Send the names of a node's devices in the command | TACACS+ authorization refuses more than 255 arguments, or one above 255 bytes, so a large node would fail for those accounts |
| One query for each device, summed in the page | Up to 4,096 queries for one chart |
| Correct the set sum in the page only | The command would keep answering a wrong total on every other surface |
| Record connections in the history store, for a chart of connected devices | A sixteenth figure for each device, written by the hub, in a store whose measured budget covers fifteen. It can be added later without changing the card's shape |
| A cache of answers | It would have to be kept apart for each account. The limit of two set queries bounds the cost without it. If the measurement of package 5 shows that the hub serves too few dashboards, this is the next step |
| Each device at its full average in a total | A failover then counts the old and the new device together for the whole period: 929 where the hub received 838, and with no mark |
| A device that was heard for a part of a period, counted at its full average and marked | It guesses that the device kept forwarding. A failover would then count the same traffic twice. The mark says that the hub does not know, and the value holds only what was measured |
| One query for several figures of a page | The two charts of an estate page load alone, as every card does, and one query for both would tie them together. Asking one after another needs no new command form |
| A maximum over the minutes that hold every contributor, whatever the other minutes hold | It can be below the average: 200 beside 838 in the same failover |
| Refuse a request for periods narrower than the interval | A page or a script would have to know the interval first. Each row says its width, so widening hides nothing |
| A limit on set queries in the web part only | A command, and every other surface, would pass it |
| A copy of the history for the queries, or a lock for each device | The copy doubles the memory of the store. A lock for each device touches every writer of the store. Slices reach the limits by estimate, and package 5 measures them |
| Reduce in the browser, or ask devices live | The browser would receive every device's samples, and history would stop during an outage |

### Documents departed from

This spec departed from three sentences of `docs/architecture/fleet-interface.md` and one of `docs/architecture/fleet-config.md`, and corrected both pages, so no departure remains. None is a row of a "Design decisions" table. The last two rows below are the two halves of the one sentence of `fleet-config.md`, in "Device metric sampling and hub-side history", "Coarse ring". Packages 3 and 3b edited that page.

| Section | Before this spec | After, as the page now says |
|---------|-------|-------|
| The data source seam | `HistorySource` answers the samples of one metric for a device, "or summed over named devices": the page sends the names | The history part answers one device, or a `DeviceSet`: label values, missing labels and a version. The hub selects the devices, because an estate has up to 4,096 names and TACACS+ authorization takes at most 255 arguments |
| Dashboards | The view reduces a series with `Reduce` | The part answers a reduced series. The sample calls `Reduce`, and a real hub has reduced already |
| A source answers facts, the package derives | A source answers facts only | The history part is the exception: its facts are averages and maxima of periods, because a week of samples of an estate is too much to send to a page |
| Coarse ring, first half | "Queries crossing the 1-day seam align on a 15-minute UTC boundary so each period is counted once" | A set period is a whole number of sampling slots, folded from minutes, and `points` gives periods of equal length across the seam. A period can start at any slot. Each minute is still counted once. Without `points` and with an interval of up to 1 minute, the rows start and end as today |
| Coarse ring, second half | "empty intervals stay explicit gaps" | A period with no sample is still an explicit gap. But for one device with `points`, a period that is too short to hold the start of a slot is left out, because the row of the slot around it holds its samples. Before this spec, the grouping by index had no such period |

### Choices for Thomas

He delegated the choices on 2026-12-27. These were taken:

| Choice | Taken |
|--------|-------|
| Title of the connected-devices chart | "Devices reporting", because that is what the hub holds. The Task's card table says "Devices connected" |
| Charts of a state, group or no-version node | Not available, with the reason. The Task says that a node's charts aggregate its devices, and here they do not |
| The two meanings of degraded | The card shows both counts |
| Points | One for each two sample intervals, at most 300 |
| The maximum of a set | Only where every minute with a device holds every contributor. Most set charts of devices that do not sample together then draw no peak |
| A device there for a part of a period | It counts for the part it was there. One missed sampling slot is forgiven, so a late sample does not make a total dip |
| Periods narrower than the sample interval | Widened, not refused |
| A device without a session for a part of a period | Its missing time adds nothing, and the period is marked as partial. The hub does not guess what it carried |
| Totals after sampling is turned off or its interval is lowered | They stay right: a query uses the longest interval at which the devices sampled in its range. The hub saves one more interval and one time for each device |
| Set queries at once | 2 in the whole hub, 10 waiting, a wait of 5 seconds, and a refusal that says 10 seconds. One account has at most 1 that runs and 3 that wait |
| A set query that asks for every figure | Once it has run its first figure, it is never refused as busy. It waits its turn between two figures, outside the counts of 10 and 3 |
| How a page asks for its charts | One after another. A first drawing that meets a busy hub is asked again every 10 seconds, until it is drawn |
| Limits of one set query at 4,096 devices | Holds of 10 milliseconds, a wait of 50 milliseconds for a sample, 20 milliseconds for the server's lock and 8 MiB allocated, beside the 1 second of AC-14. By estimate the copied facts, whose label maps are shared, and the arrays of the fold take less than 2 MiB. Nothing was measured when this was chosen |
| What a browser test reads of a chart | Five attributes the chart script writes, because the test sees neither the canvas nor the requests |
| The state change of the live test | Another secret for the device, committed on the hub, which ends its session |

## Implementation Steps

Each package is at most about 60 tool calls. A package starts when every package it names is landed.

| Package | Work | Owns | Tests | After |
|---------|------|------|-------|-------|
| 1 | The history contract: buckets, `DeviceSet`, the ceiling of points, the sample reducing its own points, `chartAnswer` mapping, the devices of each period, every caller and test, and the metric's new key and title | AC-6; AC-7; the coverage half of AC-10 and AC-23 in the chart JSON | `TestDashboardChartAnswersBuckets`, `TestDashboardOfflineDeviceShowsTheOfflineState`, the registry walk, the changed fleetui and sample tests | `fleet-ui-2` 2a, 2g |
| 1a | The declared kind of a fragment, in every registration and in the registry walk, the table of proofs, and the proof of `dashboard-chart` | AC-22 | `TestDataFragmentsDeclareTheirKind`, `TestChartAnswerNamesTheMissingPart`, the registry walk | 1; `fleet-ui-2` 2a, 2j |
| 2 | Wiring: the history part, device series and usage, the number of points from the interval, its identity rules, its hub file, and the first browser case. Until package 6, `SetSeries` answers the error of a part that is not available on this hub yet, so a set chart shows that sentence | AC-9 for a device; AC-17 for a device; AC-18 | `TestHistoryPartDrawsFleet8Series`, `TestHistoryPartRefusesARequestWithoutAViewer`, `TestHistoryPartRunsAsItsViewer`, `TestHistoryPartQuotesSelections`, `TestHistoryUsageFromStorageAnswer`, `TestShippedZeLinksNoFleetSample`, `TestFleetUITagLinksFleetUIWithoutSample`, the two tests of `cmd/ze/zem_test.go`, `fleet-dashboard-history.wb` | 1; `fleet-ui-2` 1e, 3, 4, 5b, 5c, 6a |
| 3 | The store: how a set is added up, its maximum, its periods, grouping by time, the one-pass fold, and the text of `fleet-config.md` | AC-12; AC-20 | `TestSetSumWithDevicesInDifferentMinutes`, `TestSetPeriodsHoldWholeSamplingSlots`, `TestPointsGroupByTime`, the existing store tests | None |
| 3b | The slot interval of a query with the saved earlier interval, the counts of a partial period in the row and its columns, and the text of `fleet-config.md` | AC-19 for held totals; AC-23 in the command; AC-24; the counts of AC-20 | `TestSetSlotFollowsHeldIntervals`, `TestSetRowsCountWholeAndPart`, the existing store tests | 3 |
| 3a | The locks: the sample path, the apply path, queries in slices, the size check outside the lock, the limit on set queries with the context and the account of the request, the wait between two figures, the sentence of a busy hub, and the text of `fleet-config.md` | AC-21; AC-25; the limit of AC-14 | `TestSetQueriesAreFairToAccounts`, `TestAdmittedSetQueryAlwaysFinishes`, `TestSampleReportReleasesServerLock`, `TestSampleReportDuringDeletion`, `TestSampleReportUndeclaredMeanwhile`, `TestApplyReadsHistoryNamesBeforeTheServerLock`, `TestQueriesFoldInSlices`, `TestSetQueriesShareOneLimit`, the existing tests of the package | 3b |
| 4 | The three keys of the command, its help with how a set is added up and with L-1 to L-6, completion, census and pages, with L-1 to L-6 in the operator guide; the device facts of a query that names one device | AC-11 in the command | `TestSampleSeriesDeclaredOnly`, `TestSampleSeriesSelectsMissingLabelAndVersion`, `TestSeriesOfOneDeviceCopiesItsFactsOnly`, `fleet-history-selection.ci` | 3a |
| 5 | The measurement at 4,096 devices with samples arriving, and its figures in the operator guide and in `docs/functional-tests.md` | The measured limits of AC-14 | `TestFleetHistorySetQueryCost` | 4 |
| 6 | Set charts: the set of a node, the nodes that have no chart, the right edge of a set, the refusal of a busy hub as `ErrHistoryBusy` with its seconds, the coverage in the legend with the words for a partial period, the information mark of a set chart; its text in "Dashboards and charts" of `docs/guide/fleet-interface.md` | AC-9 and AC-17 for a set; AC-10; AC-11; AC-13; AC-14 on the page | `TestDashboardChartsOfAGroupNode`, `TestHistoryPartSelectsASet`, `TestHistoryPartEndsASetAtAWholeSlot`, `TestHistoryPartShowsABusyHub`, the registry walk, `fleet-dashboard-history.wb` | 2, 3a, 4; `fleet-ui-2` 2m, 6b |
| 7 | The chart script: kept data and timer, also after a refused refresh, dots, the time of the latest value, coverage at the cursor, the maximum line, the three attributes that do not concern partial periods or the queue; the lone sample in the generated history; its text in the same guide section | AC-4; AC-6 and AC-7 in the browser; AC-15 on the sample; AC-16 | `fleet-dashboard-charts.wb`, `fleet-dashboard-offline.wb` | 2 |
| 7a | The chart script, second part: the band, the legend entry and the sentence of a partial period, the queue of the page, the wait for a busy hub, `data-chart-partial` and `data-chart-parallel`; the busy answer of the sample; the words in the component gallery; its text in the same guide section | AC-23 on the page; AC-26 | `fleet-dashboard-charts.wb`, the changed golden files | 6, 7 |
| 8 | Age marks, old readings in totals and in Busiest, the text for sampling off; its text in the same guide section | AC-3; AC-19 | `TestLatestFigureShowsItsAge`, `TestDashboardEstatePageRendersEveryCard`, `TestChartWithoutSamplesNamesTheSetting`, the registry walk | 2; `fleet-ui-2` 2m, 5b |
| 9 | The `health` field, the two lines of the Devices card and the last reported health in Quick info; every count against its linked rows; the failed card; its text in the same guide section | AC-1; AC-5; AC-8 | `TestDevicesCardCountsDegraded`, `TestDevicesCardAgreesWithFleetHealth`, the count tests of `dashboard_test.go` and `links_test.go`, `TestDashboardFailingCardKeepsThePage`, the registry walk, `fleet-dashboard-history.wb` | 2; `fleet-ui-2` 2m, 5b, 7a |
| 10 | The live dashboard: a state change on a real hub, and no chart query with it. The Alarms card and count over the activity part. Its text in the same guide section | AC-2; AC-15 | `TestDashboardCardsFollowADeviceEvent`, `fleet-dashboard-live.wb`, the registry walk, the three dashboards in `TestFleetPagesNarrowAndKeyboard` | 6, 7, 9; `fleet-ui-2` 10 and 10a; `fleet-ui-9` 7, 9b, 13 |
| 11 | The tagged Go tests of `./cmd/ze/hub/` in the real build of the `fleet-web` action, so AC-8 on a real build is checked in CI, and the row of `docs/functional-tests.md` | The CI half of AC-8 | A case in `fleetweb_test.go`: the real build runs the browser cases and the tagged Go tests, and a failure of either fails the action and names its rerun command | 9; `fleet-ui-2` 10 |

Packages 1 and 2 come first on the web side. 3, 3b, 3a, 4 and 5 run one after the
other, because they change the same files, and can run beside the web side.
`fleet-ui-2` 2m comes after its 2e, 2f, 2h and 2l, so a package that waits for
2m has the figures, the filters, the tree levels and the inventory facts too. A
change of a golden file or of an existing test gets the verdict of
`ze-test-judge`.

## Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Live `HistoryPart` wired in `cmd/ze/hub/register_fleet_ui_history.go`, gated behind `ze_web && ze_fleet_ui && !ze_fleet_ui_sample` | `ls cmd/ze/hub/register_fleet_ui_history.go internal/component/web/fleetui/history/{history,register}.go`; `TestShippedZeLinksNoFleetSample`, `TestFleetUITagLinksFleetUIWithoutSample`, `TestZemLinksOnlyItsOwnGates`, `TestZemDemoLinksOnlyItsOwnGates` |
| Set-query selection (`declared`, `label-absent`, `version`), whole/part counts, held slot intervals, lock-sliced folds, fair set-query limiter, and 4,096-device benchmark | `ls pkg/fleet/sample.go internal/component/managed/{cmd_history.go,yang/ze-managed-cmd.yang} internal/component/managed/hub/{managed_history,managed_history_perf_test}.go test/managed/fleet-history-selection.ci`; `stress-fleet` passed on a quiet Mac, 2027-01-01 |
| Estate, group, and device dashboard cards, `health` filter/notes, chart JSON (`dashboard-chart` `FragmentData`), `fleet-chart.js` queue/busy retry/dots/gaps/partial bands | `ls internal/component/web/fleetui/{source_history,handler_chart,handler_dashboard,handler_dashboard_cards,handler_dashboard_device,summary,register_devices,pages,handler_fragment}.go internal/component/web/fleetui/assets/fleet-chart.js`; `fleetui` + `fleetui/history` unit tests + `fleet-web` (7 children) |
| Browser end-to-end tests (`fleet-dashboard-{history,charts,offline,live}.wb`), narrow/keyboard coverage, and `real-hub-go` CI stage | `ls test/web/fleet-dashboard-*.wb internal/le/test/functional/fleetweb{,_test}.go cmd/ze/hub/fleet_ui_health_test.go internal/component/web/testing/fleet_pages_integration_test.go`; `./le test functional fleet-web`: passed, 2027-01-01 |

## Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Viewer identity & device authorization (`AC-17`, `AC-8`) | Every method of `history.Part` asks `fleetui.ViewerOf` first, so a request with no viewer sends no command, and `runCommand` dispatches as that viewer. `QuerySeries` and `QueryLatest` select through `matchingAuthorizedDevices`, which asks `AllowsDevice` before a row is built. `QueryStorage` builds rows for allowed devices only. For an account without the hub right it leaves out the hub's budget, pressure and errors, and still answers the number of all devices, which "Bounds and identity" allows. Tested by `TestHistoryPartRefusesARequestWithoutAViewer`, `TestHistoryPartRunsAsItsViewer`, `TestDevicesCardAgreesWithFleetHealth`, `TestQueryStorageScopesAndScrubsUnauthorizedHubFields` |
| Command & shell/pipe injection on label/version selection | `formatSetSeriesCommand` and `formatDeviceSeriesCommand` pass every name, label and version through `quoteSelectionValue`, which refuses line breaks and NUL and quotes the rest with `configtext.QuoteCommandWord`, the pipe included (`TestHistoryPartQuotesSelections`). The new keys have the value kinds `ValueKindBoolean` (`declared`) and `ValueKindName` (`label-absent`, `version`), and `validateSeriesQueryInputs` rejects out-of-range `Points` (`<0` or `>2112`) |
| Set-query DoS, unbounded memory/locks, & retry storms (`AC-14`, `AC-21`, `AC-25`, `AC-26`) | Verified `[from, until)` clips to retained horizon before slot allocation; outputs bounded at `HistoryQueryMaxRows=4096` and `HistoryQueryMaxBytes=4MiB` (`HistoryLatestMaxBytes=16MiB`); `historySetQueryLimiter` bounds hub concurrency (`2` running, `10` waiting, `1` running / `3` waiting per account, `5s` wait timeout, `stopCh`/`ctx.Done()` exit); browser `fleet-chart.js` serializes requests (`inFlight < 1`), enforces `REFRESH_SECONDS_MIN=60` and `RETRY_SECONDS_MIN=1`, and cleans timers/plots in `scan()` |
| Browser DOM / XSS safety (`fleet-chart.js`, `.templ`) | Verified `fleet-chart.js` renders all text via `.textContent` and `document.createElement` (`note`, `updatePartialLegend`, `showLatest`, `showCursor`), uses `credentials: 'same-origin'`, and uses zero `innerHTML`/`eval` |
| Test fixture credentials & zero-value/fail-closed guards | Verified live browser test secret update in `test/web/fleet-dashboard-live.wb` isolates to temporary `ze test` scratch dirs (`labconfig.FleetHub`), and closed enums (`FragmentKindUnspecified`, `VersionBucketUnspecified`, `DisplayStateUnspecified`, `HealthStateUnspecified`, `FailureUnspecified`, `SampleAggUnspecified`) reject zero values |

## Documentation Update Checklist

| Category | Needed | Evidence |
|----------|--------|----------|
| Feature list (`features/*.md`) | No | `features/fleet-management.md` names `Page`/`Docs: docs/features/fleet-management.md` (already updated in `c7cd57a018` and `b9588a29e1`); `features/web-interface.md` and `features/cli-commands.md` checked (`git grep -n "fleet" features/`) with no dashboard/history claim contradicted |
| User guide | Yes | `docs/guide/fleet-interface.md` ("Dashboards and charts", lines 211-266, updated in `693536b3d0`, `307dfd6c20`, `5c23161f0b`, `b7760d0b8e`, `83e84d56b9`, `4447d4a262`) and `docs/guide/fleet-config.md` (`declared`/`label-absent`/`version`, L-1..L-6, measured 4,096-device throughput, updated in `c7cd57a018`, `b9588a29e1`) |
| Config syntax | No | No config syntax added (`git diff 62af85c467^..cd3cf4d38f -- '**/*conf*.yang'` empty) |
| CLI reference | Yes | `docs/guide/command-reference.md` and `docs/guide/command-catalogue.md` updated in `c7cd57a018` with `declared`, `label-absent`, `version`, `whole-period`, `part-period`, and L-1..L-6 |
| API/RPC docs | Yes | `docs/architecture/api/commands.md` updated in `c7cd57a018` for `show fleet sample series` selection keys and partial-period columns |
| Plugin SDK | No | `git diff 62af85c467^..cd3cf4d38f -- pkg/plugin/ pkg/ze/` empty |
| Wire format | No | No BGP/managed wire verb format changed (`pkg/fleet/sample.go` adds the `SampleHistoryBusyProblem` and `SampleHistoryBusyRetrySeconds` constants in `728a5b274a`, and a maximum for each figure). The hub refuses a report with a value above one, and the message format does not change. `docs/architecture/fleet-config.md` and `docs/guide/fleet-config.md` say so |
| RFC compliance | No | No RFC protocol behavior touched (`git grep -n "RFC" internal/component/web/fleetui/` empty) |
| Comparison table | No | Checked `docs/comparison.md`, `website/compare/nos.md`, `website/compare/bgp.md`, and `website/compare/nos/observability.md` — no fleet dashboard/chart row exists; `observability.md` only anchors `internal/le/test/integration/gates.go` (`stress-fleet`) which kept its action name |
| Test infrastructure | Yes | `docs/functional-tests.md` updated in `b9588a29e1` (`stress-fleet` adding `TestFleetHistorySetQueryCost`) and `4bcc7d7f20` (`fleet-web` adding `real-hub-go`) |
| Architecture design | Yes | `docs/architecture/fleet-config.md` (`e19cd0ea05`, `4f5bc36b40`, `728a5b274a`, `c7cd57a018`, `b9588a29e1`) and `docs/architecture/fleet-interface.md` (`693536b3d0` + WP 10 Part 2 uncommitted lines 684-716) updated for all departed/changed behaviors |

### Public Pages

| Source | Tie | Outcome | Link |
|--------|-----|---------|------|
| `docs/features/fleet-management.md` | `features/fleet-management.md` (`Page`/`Docs`) + changed | updated in `c7cd57a018`, `b9588a29e1` | `pages` in fragment |
| `docs/guide/fleet-interface.md` | changed guide page in `docsmanifest.go` | updated in `693536b3d0`..`4447d4a262` | `pages` in fragment |
| `docs/guide/fleet-config.md` | changed guide page in `docsmanifest.go` | updated in `c7cd57a018`, `b9588a29e1` | `pages` in fragment |
| `docs/guide/command-reference.md` | changed guide page in `docsmanifest.go` | updated in `c7cd57a018` | `pages` in fragment |
| `docs/features/cli-commands.md` | changed feature page in `docsmanifest.go` | updated in `c7cd57a018` | `pages` in fragment |
| `docs/architecture/api/commands.md` | changed architecture page in `docsmanifest.go` | updated in `c7cd57a018` | `pages` in fragment |
| `website/compare/nos/observability.md` | `<!-- source: internal/le/test/integration/gates.go ... -->` | read against diff: still right (`stress-fleet` action kept) | `checked` in fragment |
| `website/labs/index.html` | `<!-- source: internal/le/test/integration/gates.go ... -->` | read against diff: still right | `checked` in fragment |
| `website/quality/quality.md` | `<!-- source: internal/le/test/integration/gates.go ... -->` | read against diff: still right | `checked` in fragment |
| `website/quality/qemu-interop-release.md` | `<!-- source: internal/le/test/integration/gates.go ... -->` | read against diff: still right | `checked` in fragment |
| `website/use-cases/fleet-management/index.md` | `<!-- source: internal/component/managed/hub/managed_serve.go ... -->` | read against diff: still right | `checked` in fragment |
| `../wiki/*` | the wiki checkout beside this one | one is behind: `command-catalog.md` calls `show fleet sample storage` hub-wide and lacks `whole-hub`, and the next wiki sync from `docs/` carries it. The sync of 2026-12-31 (`527db05846`) holds the 16 earlier commits. Read: the metric history section of `fleet.md`, the series entries of `command-catalog.md` and `show-commands.md`, and the `zem` lines of `building.md`, `install.md`, `comparison.md` and `status.md` | `fleet.md` links the guide for the web pages and does not describe the dashboards |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-26 all demonstrated
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the `fleet-web` action of `fleet-ui-2` package 10, which runs the browser cases, `./le test functional managed`, `./le test integration stress-fleet`, and the scoped package tests. The default feature tags leave out `ze_fleet_ui`, so `TestDevicesCardAgreesWithFleetHealth` runs through `./le job run`, as `docs/architecture/le-tooling.md` says for an extra tag: `go test -race` over `./cmd/ze/hub/`, with `ze_core`, the feature tags and `ze_fleet_ui`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

---

## Implementation Summary

### What Was Implemented
- Live hub `HistoryPart` (`internal/component/web/fleetui/history/history.go`, `register.go`) wired through `cmd/ze/hub/register_fleet_ui_history.go` behind `ze_web && ze_fleet_ui && !ze_fleet_ui_sample` (`fleet-ui-3` AC-9, AC-17, AC-18).
- Hub metric history query & concurrency engine (`internal/component/managed/hub/managed_history.go`, `managed_serve.go`, `managed_apply.go`, `managed_record_store.go`, `managed_alarms.go`, `cmd_history.go`, `ze-managed-cmd.yang`, `pkg/fleet/sample.go`): one-pass set fold from UTC minute slots, held earlier-interval widening across reloads/sampling-off, `whole-period` / `part-period` counts, `declared` / `label-absent` / `version` selection keys with L-1..L-6 help/guides, lock-sliced queries (slice size 8), generation-fenced sample ingest off `ManagedServer.mu`, fair per-account set-query limiter (`2` running / `10` waiting / `1` running + `3` waiting per account, multi-figure yielding), and 4,096-device `TestFleetHistorySetQueryCost` (`stress-fleet`).
- Fleet dashboard UI & chart script (`internal/component/web/fleetui/` + `assets/fleet-chart.js`): `DeviceSet`, `devices-reporting` title/metric, `FragmentKind` enforcement (`FragmentData` + `walkDataFragmentProofs`), estate/group/device chart builders, `health:` filter & `Devices` / `Quick info` last-reported health agreement with `show fleet health`, sample-age marks, sampling-off text, sequential chart load queue, busy-hub retry, lone-sample dots, partial-period bands/notes, live-event card/tree updates without re-querying charts, and end-to-end tests (`test/web/fleet-dashboard-{history,charts,offline,live}.wb`, `test/managed/fleet-history-selection.ci`, `cmd/ze/hub/fleet_ui_health_test.go`, `TestFleetPagesNarrowAndKeyboard`, `internal/le/test/functional/fleetweb.go`).

### Bugs Found/Fixed
- Lock contention & memory/interval accuracy defects uncovered during WP 3..5 (`managed_history.go`, `managed_serve.go`, `managed_apply.go`, `managed_alarms.go`) were fixed with regression tests (`TestSetSumWithDevicesInDifferentMinutes`, `TestSetSlotFollowsHeldIntervals`, `TestSetRowsCountWholeAndPart`, `TestQueriesFoldInSlices`, `TestSampleReportReleasesServerLock`, `TestSampleReportDuringDeletion`, `TestApplyReadsHistoryNamesBeforeTheServerLock`, `TestSetQueriesShareOneLimit`, `TestAdmittedSetQueryAlwaysFinishes`, `TestSetQueriesAreFairToAccounts`).
- `TestManageActionQuotesAtMostAnEcho` (`manage_test.go`, commit `cd3cf4d38f`) updated to iterate deterministically over every key in `manageActions`.
- The real-hub Go stage of `fleet-web` could never start, because it ran `go test -race` with `CGO_ENABLED=0` (package 11, `4bcc7d7f20`). Fixed in `fleetweb.go` and asserted by `TestRunFleetWebBuildsSampleAndRealAndRunsBoth`.
- `retryCommand` of the browser harness hid the last real failure behind "signal: killed". Fixed in `expect.go`, with `TestRetryReportsTheLastCompletedFailure`.
- `TestEveryAbsentPartRendersNotAvailable` caught a row of the history page, "Share of the cap", that vanished with its part. Fixed in `adminHistoryContent`.
- Eight defects found after commit `89f1152a55`, each with its test in "Findings fixed" of the Review Gate:
  - web-1: the "Open alarms" figure counted hidden alarms.
  - web-2: a true empty answer was shown as a failed refresh.
  - web-3: a redraw erased the "Refresh failed" note.
  - web-4: a set chart could end inside an unfinished slot.
  - hub-1: a query with `points 1` and no `reduce` reserved about 1.8 GB.
  - hub-2: one device could make every set answer fail with an impossible value.
  - hub-3: the first period of a full range was marked partial on a healthy fleet.
  - run3-1: a device chart showed false gaps when the retention is shorter than the range.

### Documentation Updates
- Published pages (`docs/features/fleet-management.md`, `docs/guide/fleet-interface.md`, `docs/guide/fleet-config.md`, `docs/guide/command-reference.md`, `docs/features/cli-commands.md`, `docs/architecture/api/commands.md`) and unpublished docs (`docs/architecture/fleet-config.md`, `docs/architecture/fleet-interface.md`, `docs/guide/command-catalogue.md`, `docs/functional-tests.md`) updated in commits `e19cd0ea05`..`4447d4a262` plus uncommitted `docs/architecture/fleet-interface.md` (lines 684-716) with verified `<!-- source: ... -->` and `<!-- test: ... -->` anchors.
- Light doc/repo checks in closure Run 1: `./le repo check` had 0 fleet findings (25 pre-existing foreign issues); `./le spec citation` exited 0; `./le doc consistency check` had 0 new fleet errors (6 pre-existing `## Design decisions` Source-cell issues on `docs/architecture/fleet-*.md` excluded from touch).
- Public pages (`### Public Pages`): 6 changed published `docs/` pages listed in `website/changes/fragments/fleet-ui-3-dashboards-and-charts.md` `pages:`; all 5 website/comparison pages matching `<!-- source: ... -->` anchors (`website/compare/nos/observability.md`, `website/labs/index.html`, `website/quality/quality.md`, `website/quality/qemu-interop-release.md`, `website/use-cases/fleet-management/index.md`) read against the diff and placed in `checked:`.
- Wiki pages: `command-catalog.md` waits for the next wiki sync (`### Public Pages`).
- The uncommitted edit of `docs/architecture/fleet-interface.md` said that `Reduce` counts devices and that a period holds `contributors`, and "The data source seam" still said that no package beside `estate` registers a part. All three are corrected.

### Deviations from Plan
- WP 10 was split across `4447d4a262` (Part 1: `TestDashboardCardsFollowADeviceEvent`, `TestFleetPagesNarrowAndKeyboard`, `docs/guide/fleet-interface.md`) and Part 2 after `spec-fleet-ui-9` closed (`test/web/fleet-dashboard-live.wb` + `docs/architecture/fleet-interface.md` lines 684-716), completing WP 10 in full before closure.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| Missed deliverable | "Files to Modify" names the administration handler for three changes, and no package owned them | No commit of this spec touched the file | Listing the planned files that no spec commit changed | Finding 1 of the Review Gate |
| Missed deliverable | The Task gives a failed chart card a retry | The card was built with a text and no control | Reading the chart card and its script against AC-5 | Finding 2 of the Review Gate |
| Stale page | "The data source seam" said that only the estate package registers a part | Package 2 added the history part | Reading the page at closure | Corrected |
| Test that never ran | Package 11 (`4bcc7d7f20`) added a real-hub Go stage to `fleet-web` | The stage ran `go test -race` with `CGO_ENABLED=0`, so it could never start | Running `fleet-web` at closure | Fixed in `fleetweb.go`, and its unit test asserts the setting |
| Wrong Assumption | R-1 and AC-14 held figures of a run whose log was not kept | Nobody could check them | Filling the evidence at closure | Replaced with the runs of 2027-01-01 |
| False CLEAN | The first review of the landed commits answered CLEAN | It let through the defects web-1 to hub-3, above all hub-1: one permitted query could take about 1.8 GB of the hub's memory | The commit gate demanded that the review cover the whole change set, so two fresh reviewers read the 16 earlier commits | All fixed, and judged in Run 3 of the Review Gate |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Estate, group, device dashboards show live hub cards, links, and charts | Done | `internal/component/web/fleetui/register_dashboard_pages.go`, `handler_dashboard*.go`, `handler_chart.go` | All registered cards & fragments wired |
| `Devices`, `Needs attention`, and `Quick info` health counts match `show fleet health` and link to `health:` rows | Done | `handler_dashboard_cards.go:devicesHealthNotes`, `handler_dashboard_device.go:quickInfoView`, `register_devices.go:fieldHealth`, `summary.go:LastHealthCount` | `TestDevicesCardCountsDegraded`, `TestDevicesCardAgreesWithFleetHealth` |
| Hub `HistoryPart` wired on opt-in `ze_web && ze_fleet_ui && !ze_fleet_ui_sample` (`zem`) and absent from shipped `ze` / `zem-demo` | Done | `cmd/ze/hub/register_fleet_ui_history.go`, `fleetui/history/history.go`, `fleetui/history/register.go` | `TestShippedZeLinksNoFleetSample`, `TestZemLinksOnlyItsOwnGates`, `TestZemDemoLinksOnlyItsOwnGates` |
| Set selection (`declared`, `label-absent`, `version`), one-pass slot fold, held earlier intervals, whole/part counts, and fair concurrency limit | Done | `internal/component/managed/hub/managed_history.go`, `managed_serve.go`, `cmd_history.go`, `yang/ze-managed-cmd.yang`, `pkg/fleet/sample.go` | Verified by `managed_history_test.go`, `cmd_history_test.go`, `TestFleetHistorySetQueryCost`, `fleet-history-selection.ci` |
| Browser chart script preserves held state on live swaps, serializes fetches, retries busy hubs, draws dots/peaks/gaps/partial bands | Done | `internal/component/web/fleetui/assets/fleet-chart.js`, `component_card.templ` | Covered by `fleet-dashboard-{history,charts,offline,live}.wb` and `TestFleetPagesNarrowAndKeyboard` |

### Acceptance Criteria
"Done" means that the code and the named tests were read, and that each `.wb`
file, `fleet-history-selection.ci`, `TestDevicesCardAgreesWithFleetHealth` and
`stress-fleet` passed on 2027-01-01 ("Goal Validation"). For the other named Go
tests: Unit tests and lint ran on 2027-01-01, as "AC Verified" records.

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestDashboardPeerLinksCountTheirRows`, `TestDashboardInterfaceLinksCountTheirRows`, `TestDashboardAlarmLinksCountTheirRows`, `TestDashboardPausedRolloutLinkCountsItsRows`, `TestDashboardDonutCountsEqualTheirRows`, `TestDashboardAttentionCountsEqualTheirRows`, `TestDashboardEstateFiguresLinkTheirRows`, `test/web/fleet-dashboard-history.wb` | Every dashboard count links to its table rows |
| AC-2 | Done | `TestDashboardCardsFollowADeviceEvent`; `test/web/fleet-dashboard-live.wb` for the Devices card, the Needs attention card and the tree | Live state change refreshes Devices/Attention/Tree without chart re-query |
| AC-3 | Done | `TestLatestFigureShowsItsAge`, `TestDashboardEstatePageRendersEveryCard` | A reading older than 3 intervals is marked with its age. It is not left out of a total or of the ranking |
| AC-4 | Done | `TestDashboardChartHonoursTheRange`, `TestDashboardRangeSelectorMarksTheCurrentRange`, `test/web/fleet-dashboard-{history,charts}.wb` | Range switching & subtitle/URL verified |
| AC-5 | Done | `TestDashboardFailingCardKeepsThePage`, which fails the rollouts part only; for a chart card `TestChartAnswerSaysThatItFailed`, and `chart-retry-part-fails` and `chart-retry-request-fails` of `TestFleetPagesNarrowAndKeyboard` | A chart whose first load failed shows the error and its retry, and the other charts draw (finding 2, fixed and reviewed) |
| AC-6 | Done | `TestDashboardOfflineDeviceShowsTheOfflineState`, `test/web/fleet-dashboard-offline.wb` | Offline `core-par-02` Quick info, no live Peers card, CPU chart tail gap |
| AC-7 | Done | `TestDashboardChartAnswersBuckets`, `test/web/fleet-dashboard-offline.wb` | 5h outage produces `data-chart-gaps="1"` |
| AC-8 | Done | `TestDevicesCardCountsDegraded`, `TestDevicesCardAgreesWithFleetHealth` (`cmd/ze/hub/fleet_ui_health_test.go`) | Agrees with `show fleet health` across connected/offline degraded devices |
| AC-9 | Done | `TestHistoryPartDrawsFleet8Series`, `TestHistoryUsageFromStorageAnswer`, `TestHistoryUsageSaysWhatItCovers`, `TestQueryStorageSaysWhetherItCoversTheWholeHub`, `TestManageHistoryWithoutASample`, `TestManageHistoryOfSomeDevices`, `TestManageHistoryOfTheWholeHub`, `test/web/fleet-dashboard-history.wb`, `test/web/fleet-history-usage.wb` | The charts hold. The history page says that there is no sample, shows a cap only with the totals of the whole hub, and says what its figures cover (finding 1, fixed and reviewed) |
| AC-10 | Done | `TestDashboardChartAnswersBuckets`, `test/web/fleet-dashboard-history.wb` | Set totals & legend coverage rendered |
| AC-11 | Done | `TestHistoryPartSelectsASet`, `TestSampleSeriesDeclaredOnly`, `TestSampleSeriesSelectsMissingLabelAndVersion`, `test/managed/fleet-history-selection.ci` | `declared`, `label-absent`, `version` pre-reduce selection + refusals |
| AC-12 | Done | `TestSetSumWithDevicesInDifferentMinutes` | Exact slot weighting & aligned maxima across 1m/15m/34m |
| AC-13 | Done | `TestDashboardChartsOfAGroupNode` | Label/version set charts; state/group/no-version nodes refuse cleanly |
| AC-14 | Done | `TestSetQueriesShareOneLimit`, `TestHistoryPartShowsABusyHub`, `TestFleetHistorySetQueryCost` | 2027-01-01, quiet Mac, 4,096 devices: every limit the test sets is met. One query alone holds the store's lock for 308 to 316 ms in all, in holds of at most 0.75 ms. With queries running together a single hold read up to 25.9 ms, above the 10 ms set for one query; the test reports it and sets no limit on it, and samples still waited at most 14.8 ms (50 ms). All figures are in "Goal Validation" |
| AC-15 | Done | `test/web/fleet-dashboard-charts.wb`, `test/web/fleet-dashboard-live.wb` | `data-chart-loads` stays 1 across live updates |
| AC-16 | Done | `test/web/fleet-dashboard-charts.wb` (`cpe-fra-02`), `fleetui/assets/fleet-chart.js` | Lone sample between gaps draws dot (`data-chart-dots="1"`) |
| AC-17 | Done | `TestHistoryPartRefusesARequestWithoutAViewer`, `TestHistoryPartRunsAsItsViewer` | Missing viewer refused; per-viewer command scope enforced |
| AC-18 | Done | `TestShippedZeLinksNoFleetSample`, `TestFleetUITagLinksFleetUIWithoutSample`, `TestZemLinksOnlyItsOwnGates`, `TestZemDemoLinksOnlyItsOwnGates` | Shipped `ze`/`zem-demo` omit `fleetui/history`; `zem`/tag build includes it |
| AC-19 | Done | `TestChartWithoutSamplesNamesTheSetting`, `TestSetSlotFollowsHeldIntervals` | Names setting when off and preserves held totals |
| AC-20 | Done | `TestSetSumWithDevicesInDifferentMinutes`, `TestSetRowsCountWholeAndPart` | Failover sum 838, omitted unsafe max, 1 whole + 1 part |
| AC-21 | Done | `TestQueriesFoldInSlices`, `TestSampleReportReleasesServerLock`, `TestSampleReportDuringDeletion`, `TestSampleReportUndeclaredMeanwhile`, `TestApplyReadsHistoryNamesBeforeTheServerLock` | Ingest off server lock; 8-device slices; deletion fenced |
| AC-22 | Done | `TestDataFragmentsDeclareTheirKind`, `TestChartAnswerNamesTheMissingPart`, `TestEveryAbsentPartRendersNotAvailable` | `FragmentData` + `walkDataFragmentProofs` enforced |
| AC-23 | Done | `TestDashboardChartAnswersBuckets`, `TestSetRowsCountWholeAndPart`, `test/web/fleet-dashboard-charts.wb`, `test/managed/fleet-history-selection.ci` | `whole-period`/`part-period` counts + partial band & legend note |
| AC-24 | Done | `TestSetSlotFollowsHeldIntervals` | Held earlier intervals widen slot periods over restarts & reloads (L-1..L-6 tested) |
| AC-25 | Done | `TestSetQueriesAreFairToAccounts`, `TestAdmittedSetQueryAlwaysFinishes` | Account fairness + multi-figure admission preservation |
| AC-26 | Done | `TestHistoryPartShowsABusyHub`, `test/web/fleet-dashboard-charts.wb` (`version=1.3.9`) | Serialized page queue (`data-chart-parallel="1"`) + automatic busy retry |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| All 52 Go unit/integration/perf tests in TDD Test Plan | Verified present (`52/52` via `git grep`) | `fleetui/`, `fleetui/history/`, `managed/`, `managed/hub/`, `cmd/ze/`, `cmd/ze/hub/`, `internal/component/web/testing/` | 52 were planned. The fixes of the review added tests, which the finding rows of the Review Gate name. `stress-fleet` and the `real-hub-go` part of `fleet-web` passed on 2027-01-01. Unit tests and lint ran on 2027-01-01, as "AC Verified" records |
| All 6 functional tests (`fleet-dashboard-{history,charts,offline,live}.wb`, `fleet-history-usage.wb`, `fleet-history-selection.ci`) | Verified present on disk & wired | `test/web/`, `test/managed/`, `internal/le/test/functional/fleetweb.go` | `fleet-web` (Mac, exit 0) and `fleet-history` (Linux server, 3 of 3) passed on 2027-01-01 |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 98 files across 16 landed `Spec-work: fleet-ui-3-dashboards-and-charts` commits (`62af85c467`..`cd3cf4d38f`) | Landed | Verified via `git log --grep` |
| WP 10 Part 2 files (`test/web/fleet-dashboard-live.wb`, `docs/architecture/fleet-interface.md`) + closure files (`spec`, `website/changes/fragments/fleet-ui-3-dashboards-and-charts.md`, umbrella citer updates) | Landed in `89f1152a55` | The spec is edited again after it |
| Finding 1: `internal/component/managed/cmd_history.go`, `internal/component/managed/yang/ze-managed-cmd.yang`, `internal/component/managed/hub/managed_history{,_test}.go`, and in `internal/component/web/fleetui/`: `source_history.go`, `handler_admin.go`, `manage_test.go`, `history/history{,_test}.go`, `sample/history.go`, `testdata/golden/AdminPage--history.html`; `test/web/fleet-history-usage.wb` | Landed in `89f1152a55` | The `whole-hub` field and the history page |
| Finding 2, in `internal/component/web/fleetui/`: `handler_chart.go`, `dashboard_test.go`, `component_card.templ`, `page_dashboard.templ` and their `_templ.go`, `assets/fleet-chart.js`, `assets/fleet-dashboard.css`, and the eight golden files that draw a chart card | Landed in `89f1152a55` | The retry of a chart card |
| `internal/component/web/testing/{expect,deadline_paths_test,fleet_pages_integration_test}.go`, `internal/le/test/functional/fleetweb{,_test}.go`, `test/web/fleet-alarm-pages.wb` | Landed in `89f1152a55` | The browser proof of the retry, and repairs of the harness and of `fleet-web` |
| `docs/architecture/{fleet-config,fleet-interface}.md`, `docs/architecture/api/commands.md`, `docs/guide/{fleet-config,fleet-interface,command-reference,command-catalogue}.md`, `internal/component/web/README.md` | Written | The pages of the two fixes |
| Findings web-1 to run3-1: `pkg/fleet/sample{,_test}.go`, `internal/component/managed/hub/managed_history_bounds_test.go` (new), `internal/component/web/fleetui/links_test.go`, `internal/test/fixture/misc_fixture_managed_fleet_history.go` | They land in the commit "fleet: bound history queries and samples, correct chart states" | Files that no earlier row names. The fixture told a percentage by `HasMax`, which every figure now has, so it reads the unit |

### Audit Summary
- **Total items:** 26 ACs, 52 planned Go tests and those that the fixes of the review added, 6 functional `.wb`/`.ci` tests, 11 WPs (including WP 10 Part 2)
- **Done:** 26 ACs. Unit tests and lint ran on 2027-01-01, as "AC Verified" records
- **Skipped:** 0
- **Changed:** WP 10 executed in Part 1 (`4447d4a262`) + Part 2 (`test/web/fleet-dashboard-live.wb` + `docs/architecture/fleet-interface.md`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Replace sample data on `zem` dashboards with live hub `HistoryPart` and chart API while keeping sample out of shipped builds | Unit + build-tag gate + real browser test | `TestShippedZeLinksNoFleetSample`, `TestZemLinksOnlyItsOwnGates`, `TestHistoryPartDrawsFleet8Series`; `test/web/fleet-dashboard-history.wb` in `./le test functional fleet-web`, Mac, 2027-01-01, exit 0. Unit tests and lint ran on 2027-01-01, as "AC Verified" records. Over the fixes of web-1 to run3-1, Mac, 2027-01-01: `fleet-web` exit 0, with 19 of 19 cases on the sample build, 13 of 13 on the real one, the narrow, keyboard, `chart-retry` and `chart-refresh` steps, and the Go tests of the hub |
| Accurate set sums, coverage (`whole-period`/`part-period`), held earlier intervals, and L-1..L-6 limits across hub CLI & UI | Unit + CLI functional test | `TestSetSumWithDevicesInDifferentMinutes`, `TestSetRowsCountWholeAndPart`, `TestSetSlotFollowsHeldIntervals`, `TestShowFleetSampleSeriesNewSelectionKeys`; `./le test managed -v --pattern fleet-history`, Linux server, 2027-01-01, 3 of 3. Unit tests and lint ran on 2027-01-01, as "AC Verified" records. Over the fixes of web-1 to run3-1, the same command, Mac, 2027-01-01: 3 of 3 |
| 4,096-device estate query cost, lock-slicing, and sample-wait bounds | Benchmark (`fleetperf` / `stress-fleet`) | `./le test integration stress-fleet`, quiet Mac, 2027-01-01, exit 0. Then `TestFleetHistorySetQueryCost` five times more, with 73 to 83% of the CPU idle, 5 of 5: `single_total_hold` 308 to 316 ms (limit 1 s), `single_max_hold` 0.70 to 0.75 ms (10 ms), `sample_store_max_wait` 2.6 to 14.8 ms (50 ms), 184.8 to 192.7 queries a minute (at least 50). From the first run: `alloc_per_query` 1.78 MiB (8 MiB), `meta_copy_max_hold` 0.98 ms (20 ms), `server_lock_max_wait` 4.2 ms (50 ms). With queries running together a single hold read up to 25.9 ms: the test reports that figure and sets no limit on it. On a Mac at load 15 to 46 the same test missed its time limits, so it is run on a quiet machine. Over the fixes of web-1 to run3-1, on a Mac that was not idle, 2027-01-01, `stress-fleet` exit 0: `single_total_hold` 462 ms, `single_max_hold` 2.1 ms, `sample_store_max_wait` 12.7 ms, 160 queries a minute, 2.29 MiB a query |
| Live SSE dashboard updates without chart reloads, health card agreement, narrow/keyboard checks | Unit + integration + browser test | `TestDevicesCardAgreesWithFleetHealth`, `TestDashboardCardsFollowADeviceEvent`, `TestFleetPagesNarrowAndKeyboard`; `test/web/fleet-dashboard-live.wb`. `TestDashboardCardsFollowADeviceEvent` passed in the unit run, and all the others in `./le test functional fleet-web`, Mac, 2027-01-01, exit 0 |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | - | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | Recorded by the main thread before commit A |
| `./le spec review check` | Recorded by the main thread before commit A |
| Rounds | 3, verdict CLEAN. Run 1: NOT CLEAN, 0 BLOCKER, 2 ISSUE, 4 NOTE. Run 2, by a fresh reviewer: CLEAN, 0 BLOCKER, 0 ISSUE, 7 NOTE. Run 3, by a fresh reviewer: 0 BLOCKER, 1 ISSUE (run3-1), and CLEAN after the same reviewer checked its fix. A CLEAN verdict written here before Run 1 came from the agent that wrote the live test and the page edit, so it is not counted |
| Reviewer lenses used | wiring+top-down, design-documents, security+concurrency+edge-cases, allocation+performance, style+7-questions, documentation+spec-completeness |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE | The history page writes absent figures as real ones | `internal/component/managed/hub/managed_history.go` `HistoryStorageStatus`, `QueryStorage`; `internal/component/web/fleetui/history/history.go` `historyUsageFor`; `internal/component/web/fleetui/handler_admin.go` `adminHistoryContent` | Landed in `89f1152a55`. `show fleet sample storage` says in `whole-hub` what its totals cover, and the page reads that. Tests: `TestQueryStorageSaysWhetherItCoversTheWholeHub`, `TestHistoryUsageSaysWhatItCovers`, `TestManageHistoryWithoutASample`, `TestManageHistoryOfSomeDevices`, `TestManageHistoryOfTheWholeHub`, `test/web/fleet-history-usage.wb`. `fleet-web` passed on 2027-01-01, and Run 2 resolved the finding. Unit tests and lint ran on 2027-01-01, as "AC Verified" records |
| 2 | ISSUE | A chart card whose first load failed has no retry | `internal/component/web/fleetui/handler_chart.go` `chartAnswer`; `internal/component/web/fleetui/component_card.templ` `ChartCard`; `internal/component/web/fleetui/assets/fleet-chart.js` `onRetry`, `runLoad` | Landed in `89f1152a55`. The chart JSON says `failed`, and the card shows **Retry this card** for it, for a failed request and for a busy hub. Tests: `TestChartAnswerSaysThatItFailed`, and `chart-retry-part-fails` and `chart-retry-request-fails` of `TestFleetPagesNarrowAndKeyboard`. `fleet-web` passed on 2027-01-01, and Run 2 resolved the finding. Unit tests and lint ran on 2027-01-01, as "AC Verified" records |
| web-1 | ISSUE | The "Open alarms" figure of the estate and group cards counted the alarms hidden behind a cause, unlike the rows that its link opens | `internal/component/web/fleetui/summary.go` `figuresIn` | The figure counts the shown alarms only. Test: `TestAlarmCountsMatchTheirRows` |
| web-2 | ISSUE | A true empty answer was shown as a failed refresh over the old plot | `internal/component/web/fleetui/assets/fleet-chart.js` `runLoad`; `internal/component/web/fleetui/handler_chart.go` `neverSampled` | An empty answer that is no failure replaces the plot, and its text says whether a device ever sent a sample. Tests: `TestDashboardChartWithoutSamplesInThePeriod`, and the step `chart-refresh` of `TestFleetPagesNarrowAndKeyboard` |
| web-3 | ISSUE | A live update or a change of theme erased the "Refresh failed" note | `internal/component/web/fleetui/assets/fleet-chart.js` `keepPlot`, `draw` | The script keeps the note with the chart and draws it again. Test: the same step `chart-refresh` |
| web-4 | ISSUE | A set chart could end inside an unfinished slot when the interval is not a whole number of minutes | `internal/component/web/fleetui/history/history.go` `setSeriesSpan` | The interval is rounded up to whole minutes, as the hub does. Test: `TestHistoryPartEndsASetAtAWholeSlot` |
| hub-1 | ISSUE | A permitted query without `reduce`, with `points 1`, reserved memory for every native bucket of every device, about 1.8 GB at 4,096 devices. Commit `728a5b274a` of this spec brought it in | `internal/component/managed/hub/managed_history.go` `querySeriesSpec` | The rows are sized from the count that the row bound judged, and one set of buckets serves every slice. Test: `TestSeriesOfManyDevicesAllocatesForItsRows` |
| hub-2 | ISSUE | Any finite figure was accepted, so one device could turn every sum into +Inf and make every set answer fail until the value left the retention. Older than this spec | `pkg/fleet/sample.go` | Each figure has a largest value, and a report above one is refused whole. Tests: `TestSampleFigureMaximumRefused`, `TestStoredValueAboveMaximumLeavesTheFleetReadable` |
| hub-3 | ISSUE | A query over the full range started in a slot that the ring had dropped, so the first period of a healthy fleet was marked partial | `internal/component/managed/hub/managed_history.go` `oldestHeldSlot15` | The range starts at the oldest slot the ring can hold. Tests: `TestFullRangeStartsInTheOldestHeldSlot`, `TestFullRangeStartsAtAWholeHourlySlot` |
| run3-1 | ISSUE | The points were counted over the range asked for, not over what the hub still keeps, so a device chart showed false gaps when the retention is shorter than the range | `internal/component/web/fleetui/history/history.go` `historySettings`, `seriesPointsBudget` | The points are counted over the shorter of the two. Test: `TestPointsOfARangeLongerThanTheRetention` |

The fixes of web-1 to run3-1 land in the commit "fleet: bound history queries and
samples, correct chart states", before this spec is removed. The runs over them are in "Goal Validation" and "AC Verified".

### Run 1 findings
| # | Severity | Finding | Location | State |
|---|----------|---------|----------|-------|
| 1 | ISSUE | The history page writes absent figures as real ones. On a hub that holds no sample, "Oldest sample" is an age counted from year 1. An account that reads only some devices sees its own bytes "of 0.0 B", because the hub leaves out the budget for it. The words "of the whole hub", and a test of either case, are missing. "Bounds and identity" also says that the totals are of the whole hub for every account, and the command gives such an account its own | `internal/component/web/fleetui/handler_admin.go` `adminHistoryContent`; `internal/component/managed/hub/managed_history.go` `QueryStorage` | Fixed, and resolved in Run 2 |
| 2 | ISSUE | When the history query of a chart fails before its first drawing, the card shows the error and no retry, and the script does not ask again. AC-5 and "What a card shows without its part" promise a retry, and the operator guide says that each failing card has one | `internal/component/web/fleetui/component_card.templ` `ChartCard`; `internal/component/web/fleetui/assets/fleet-chart.js` `runLoad` | Fixed, and resolved in Run 2 |

### Run 1 NOTEs
- `note-3`: the title of `test/web/fleet-dashboard-live.wb` names the Needs attention card, and no step asserts it. `TestDashboardCardsFollowADeviceEvent` does. Since then the test has a step for the card: a configuration that `edge-01` rejects adds its line. A device that has just gone offline adds none, because that line needs a day.
- `note-4`: after the swap the same test reads `data-chart-loads` and does not assert that the plot is still drawn. Since then it asserts that each chart card still holds the canvas of its plot.
- `note-1`: `docs/architecture/fleet-*.md` `## Design decisions` tables contain 6 pre-existing `doc consistency check` row-shape warnings/errors not introduced by `fleet-ui-3` and intentionally left untouched to keep design decision rows stable.
- `note-2`: `docs/guide/fleet-interface.md:264-266` lists `fleet-dashboard-{history,charts,offline}.wb` in `<!-- test: ... -->` comments; `test/web/fleet-dashboard-live.wb` (WP 10 Part 2) covers the live-event prose at lines 239-243 and runs under `fleet-web`.

### Run 2
A fresh `ze-read` reviewer read the whole uncommitted diff: CLEAN by reading, 0 BLOCKER, 0 ISSUE, 7 NOTE.

| # | Result |
|---|--------|
| 1 | Resolved. `QueryStorage` sets `WholeHub` from the check that also selects the hub totals. That check needs the right over every device with history, so the oldest sample covers every device too. `historyUsageFor` refuses an answer without the field |
| 2 | Resolved. `failed` is set for a part that failed, and not for a missing part or for no sample. The retry uses the page's one queue, and a live update asks the hub nothing |

The same reviewer then read the edits made after Run 2. The code was clean. One sentence of the news fragment, about the Devices card, was false (`code-12`), and it is corrected with the reviewer's wording.

### Run 2 NOTEs
- `note-5`: the storage description in the YANG module and in the command catalogue did not say what the totals cover. Applied.
- `note-6`: the wiki page `command-catalog.md` calls the storage command hub-wide and lacks `whole-hub`. The next wiki sync from `docs/` carries it (`### Public Pages`).
- `note-7`: the retention that the command answers is lowered by devices the caller cannot read. This is older than this spec.
- `note-8`: a longer deadline in `TestRetryReportsTheLastCompletedFailure`. Applied.
- `note-9`: wording of the news fragment. Applied.
- `note-10`: this spec names six functional tests, `fleet-history-usage.wb` included, and `internal/component/web/README.md` lists every package. Applied.
- `note-11`: nine golden files changed. Each has a `ze-test-judge` APPROVE.

### Run 3
Run 2 covered the diff that commit `89f1152a55` landed. The commit gate then asked
for the files landed before it too. Two fresh reviewers read the 16 earlier
commits and found web-1 to web-4 and hub-1 to hub-3. A fresh Run 3 reviewer, who
wrote none of the fixes, judged them and the files that nobody had read, and found
run3-1. In all: 0 BLOCKER, 8 ISSUE, all fixed.

| # | Result |
|---|--------|
| web-1 | Resolved |
| web-2 | Resolved |
| web-3 | Resolved |
| web-4 | Resolved |
| hub-1 | Resolved |
| hub-2 | Resolved |
| hub-3 | Resolved |
| run3-1 | Found in this run. Resolved: the same reviewer checked the fix and found nothing new. For a healthy device no window is empty at any interval from 1 to 3,600 seconds |

One known limit, which is no finding (R-3): after the interval is lowered, the
older and sparser samples can show gaps in a device chart of one week until they
expire.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `cmd/ze/hub/register_fleet_ui_history.go`, `cmd/ze/hub/fleet_ui_health_test.go`, `internal/component/web/fleetui/history/{history,history_test,register}.go`, `internal/component/managed/hub/managed_history_perf_test.go`, `internal/le/test/functional/fleetweb{,_test}.go`, `test/managed/fleet-history-selection.ci`, `test/web/fleet-dashboard-{charts,history,live,offline}.wb` | Yes | Observed via `ls -1` in Run 1 closure check (all 13 listed files present, exit 0) |
| `test/web/fleet-history-usage.wb` | Yes | Seen in `git status` and run by `fleet-web` on 2027-01-01 |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-26 | The 52 Go tests first planned exist verbatim (`Checked 52 tests; missing count: 0` via `git grep -n "^func Test"`), and so do those that the fixes of the review added | 2027-01-01: `fleet-web` exit 0, `fleet-history` 3 of 3, `stress-fleet` exit 0. Unit tests and lint ran on the Linux server over commit 15f90a71fe plus this change: lint 0 issues, `-race` unit tests green in `fleetui`, `fleetui/history`, `fleetui/sample`, `managed`, `web/testing`, `le/test/functional` and `cmd/ze`. In `managed/hub` one test, `TestStaleSessionPingCannotMutateChainState`, met its fixed 3-second limit for a call on the loaded server. It passes alone on the Mac, and no file of this change is on its path. Over the fixes of web-1 to run3-1, Mac, 2027-01-01: `fleet-web` exit 0, `fleet-history` 3 of 3, `stress-fleet` exit 0, and the unit tests of `pkg/fleet`, `managed`, `managed/hub`, `fleetui`, `fleetui/history` and `fleetui/sample` green |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Real `fleet-hub` dashboard history (`AC-1, AC-4, AC-9, AC-10, AC-11`) & live updates (`AC-2, AC-15`) | `test/web/fleet-dashboard-history.wb`, `test/web/fleet-dashboard-live.wb` | Yes: `./le test functional fleet-web`, Mac, 2027-01-01, exit 0, real-web 13 of 13 |
| History administration page over `show fleet sample storage` (`AC-9`) | `test/web/fleet-history-usage.wb` | Yes: the same run |
| `show fleet sample series` selection (`AC-11, AC-23`) | `test/managed/fleet-history-selection.ci` | Yes: `./le test managed -v --pattern fleet-history`, Linux server, 2027-01-01, commit `44ba19f82b` plus this change, 3 of 3 (selection, reconnect, cap) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1..A-8 | Confirmed | Every A-N row in `## Risks & Assumptions` verified against current source (`HistorySeriesRow`/`accumToSeriesRow`, `HealthReport.Validate`, `historyDeviceMetaFromLocked`, `DefaultHubHistoryConfig`, `managed_serve.go`, `coarseRing`/`minuteAt`); R-1 and R-2 hold the numbers of the `stress-fleet` runs of 2027-01-01 on a quiet Mac |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Published docs (`docs/features/fleet-management.md`, `docs/guide/fleet-interface.md`, `docs/guide/fleet-config.md`, `docs/guide/command-reference.md`, `docs/features/cli-commands.md`, `docs/architecture/api/commands.md`) + `docs/architecture/{fleet-config,fleet-interface}.md` + `docs/functional-tests.md` | Verified `<!-- source: ... -->` and `<!-- test: ... -->` anchors against current symbols (`git grep -n "source: "`), checked all 5 website/comparison pages against diff (`python3` anchor scan + file reads), ran `./le repo check` (0 fleet findings) and `./le test weakened check` (0 fleet findings) | Yes |
