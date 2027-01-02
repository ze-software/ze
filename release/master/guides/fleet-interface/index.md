# Fleet Interface

The fleet interface is a set of web pages for the devices a hub manages. A
[hub](../fleet-config/index.md) is a Ze that holds the configuration of other Ze devices.
The pages show each device the hub declares, whether it is connected, its labels,
its software version and hardware, the health of its components, and its last
sample: processor, memory and storage use, traffic, BGP peers and interfaces. A
value that the device did not send reads **Not reported**.

The hub keeps the last values a device reported after it disconnects. The side panel
and the System tab still show them, and say that the device is offline and when it was
last seen. They are not values of now, so they do not count in these places:

- **Peers up** of the estate and of a group, and the **Busiest devices** list, leave
  out an offline device.
- The **CPU** and **Memory** columns of the devices table show a dash for it, and no
  `cpu:` or `memory:` filter finds it.

A connected device can stop sending samples too. Its last values then stay in every
place, so look at **Last sample** in the **Now** section of the side panel, which says
when the hub received them. After a device reconnects, its uptime reads **Not
reported** until its next sample arrives.
<!-- source: internal/component/web/fleetui/handler_devices.go -- devicesNowRows, devicesHealthRows -->
<!-- source: internal/component/web/fleetui/derive.go -- DeviceView.useNow, Device.startedAt -->
<!-- source: internal/component/web/fleetui/summary.go -- Figures, Busiest -->
<!-- test: internal/component/web/fleetui/kept_sample_test.go TestOfflineDeviceNotInFiguresOfNow, TestOfflineDeviceHasNoUseNow, TestSidePanelSaysHowOldTheValuesAre, TestUptimeFromBeforeTheConnectionNotReported -->

Your account needs a profile that allows `show fleet devices`, `show fleet device`,
`show fleet device inventory`, `show fleet device health` and
`show fleet sample latest`. When it denies one of the last three, the devices stay
listed and the page names the denied command where its values would stand. The
inventory and the health are read together: denying either hides both.
<!-- source: internal/component/web/fleetui/estate/estate.go -- Part -->
<!-- source: internal/component/web/fleetui/estate/reports.go -- allReports -->
<!-- source: internal/component/web/fleetui/estate/samples.go -- samplesPart -->

> **Status:** Experimental / post-release, and still being built. A page, or a
> part of one, can answer that it is not available on this hub yet.

## Open the Pages

You need two things:

- **A build with the fleet interface.** The default `ze` does not contain it. In a
  checkout of the source, `./zem` builds and starts a fleet manager that does.
- **At least one declared device.** Declare it as a client under
  `bus hub server` in the hub's configuration, as
  [Set up the hub](../fleet-config/index.md#1-set-up-the-hub) shows, and commit. The device
  does not have to be connected.

Start the web interface with the daemon, for example `ze start --web 3443`. Then
open `/fleet/` on that address, or choose **Fleet** in the mode switch or
**Services** menu of the YANG editor, Workbench, or CLI. `./zem` prints the
address of its own pages when it starts: `https://127.0.0.1:7443/fleet/`. Use
**Sign out** in the account menu (available when signed in via cookie session)
to end your session and return to `/login`.
<!-- source: zem -- zem_tags, manager_start -->
<!-- source: internal/component/web/fleetui/register.go -- init -->
<!-- source: internal/component/web/fleetui/shell.templ -- shellHeader -->
<!-- test: test/web/fleet-absent-on-device.wb -->
<!-- test: test/web/fleet-sign-out.wb -->
<!-- source: internal/component/web/fleetui/register.go -- init -->

## Group the Devices Your Way

The menu above the tree chooses how the devices are grouped. To add a choice of
your own, declare a tree view in the hub's configuration and commit:

```conf
bus {
    hub {
        tree-view customer {
            title "Customer, then site";
            level [ customer site ];
        }
    }
}
```

The next page you open lists **Customer, then site** in the menu. Each level is
the key of a label, the first one at the top of the tree. A device without the
label stands under a node such as `(no customer)`. Three keys read the device
itself instead of a label: `version`, `state` and `group`. Grouping by `group` is
not available yet, and the tree says so.

A hub can have 32 views of 1 to 8 levels each. A view that you name `site-role`,
`role`, `version` or `state` replaces the built-in view of that name. `site-role` is
the one that a page uses when its address names no view. A `ze` without the fleet
interface refuses `tree-view` as unknown. When you change the tree view on a device
page, the same device stays selected under its new group branch.
<!-- source: internal/component/web/fleetui/yang/ze-fleet-ui-conf.yang -- tree-view -->
<!-- source: internal/component/web/fleetui/tree.go -- BuiltinTreeViews, treeViewsWith -->
<!-- test: internal/component/web/fleetui/handler_tree_test.go TestTreeGroupsByLevels, TestTreeCountsAndMissingLabel, TestTreeViewChangeKeepsSelection -->

## Finding a Device

Type a condition in the filter box above the estate or group **Devices** table and
press **Search** (or Enter), or pick a term from **State**, **Label** or
**Version**:

- A bare word such as `lon` matches device names and label values.
- `field:value`, `field:a,b`, `field:!value` and `field:>n` / `field:<n` narrow on
  `name`, `state`, `version`, `config`, `group`, `cpu`, `memory`, `uptime`,
  `last-seen`, `model` or `health`.
- `label:key=value` (or `key:value` for any label key in use) matches a label, and
  `has:alarm` / `has:task` matches open alarms or running tasks.

Click any column header to sort ascending or descending. When a filter or sort is
refused — because a term is malformed or needs data this hub does not have yet —
the page keeps the previous valid rows and order while showing the error so you can
edit the filter; opening a malformed URL directly has no earlier filter and shows
every device unfiltered. Use **Save** next to the query box to save the active filter
for your account, choose a saved filter from **Filters**, or set a default filter
and manage your filters under **Administration -> Saved filters**. Open **Columns**
in the table toolbar to hide non-locked columns (**Device** and **State** stay shown),
move columns earlier or later, or reset the layout for your browser. Click the eye
icon on any row to open its **Identity**, **Labels**, **Connection**, **Health**,
**Now** and **Open alarms** details in the side panel; the open panel is in the URL
and stays open when you reload.
<!-- source: internal/component/web/fleetui/handler_devices.go -- queryDevicesTable, devicesPanel, devicesHeaders -->
<!-- source: internal/component/web/fleetui/handler_devices_action.go -- devicesFilterSaveToast -->
<!-- source: internal/component/web/fleetui/estate/views.go -- viewsPart.SavedFilters, viewsPart.SaveFilter -->
<!-- test: internal/component/web/fleetui/handler_devices_test.go TestFilterAnswersExactlyMatchingRows, TestRefusedFilterKeepsLastValidRows, TestRefusedFilterOnFreshURL, TestRefusedSortKeepsLastValidSort, TestSidePanelSectionsAndReload, TestDevicesDefaultSavedFilterAppliesOnFreshEstateURL, TestDevicesSaveAndManageSavedFilter -->
<!-- test: test/web/fleet-device-columns.wb -->

## Label the Devices

Select one or more rows in the estate or group **Devices** table (or choose
**Select every match**) and choose **Add label** or **Remove label** (drawn
when your profile allows `config set` or `config delete`). Enter the label
**Label key** (and **Label value** when adding) in the dialog and confirm to
stage the change in your hub configuration candidate on every server block
that declares those devices.

While you hold pending changes, a bar above the object header shows how many
changes are waiting with **Review and commit**, which drops any stale label
edits for devices removed from the configuration and opens
`/config/commit/` so you can inspect the diff and commit. Once committed, the
tree regroups around the updated labels on your next request.
<!-- source: internal/component/web/fleetui/handler_devices_action.go -- devicesLabelToast, labelReviewActionAnswer -->
<!-- source: internal/component/web/fleetui/handler_shell.go -- pendingBarView -->
<!-- source: internal/component/web/fleetui/estate/labels.go -- labelsPart.SetLabel, labelsPart.RemoveLabel, labelsPart.PendingChanges, labelsPart.DropUndeclaredLabelEdits -->
<!-- test: internal/component/web/fleetui/handler_devices_test.go TestBulkActionsHiddenWithoutRight, TestDevicesLabelEditStagesAndUpdatesPendingBar, TestLabelReviewDropsUndeclaredAndAudits -->
<!-- test: test/web/fleet-labels-commit.wb -->

## Push Configuration to a Staged Group

Select one or more rows belonging to a single staged configuration group (a group
with a `bus hub group <name> rollout` block in the running configuration) and
press **Push config** (drawn when your profile allows `request fleet rollout
prepare`, or while staged rollouts are not in this build so its refusal explains
why). Pressing **Push config** opens `/fleet/estate/rollouts/?sub=new` targeting
the whole group and displays both the group device count and how many devices
you selected.

If selected rows span multiple groups (case-sensitive), include an ungrouped
device, belong to a group without a `rollout` block, or belong to a build
without staged rollouts yet, pressing **Push config** refuses with the reason
and keeps your selection intact. When a group holds devices your profile cannot
read, the rollout form notes that the rollout reaches hidden devices too without
revealing their count or names. No bulk **Remove from the estate** action exists;
devices leave the estate when removed from hub configuration.
<!-- source: internal/component/web/fleetui/handler_devices_action.go -- devicesPushConfigToast -->
<!-- source: internal/component/web/fleetui/handler_rollouts.go -- rolloutForm, singleGroupTarget, rolloutMatchedViews -->
<!-- source: internal/component/web/fleetui/estate/staged.go -- Part.StagedGroups, Part.GroupHasHiddenDevices -->
<!-- test: internal/component/web/fleetui/handler_devices_test.go TestPushConfigTargetsOneStagedGroup, TestDevicesTableHasNoRemoveAction, TestBulkActionsHiddenWithoutRight -->
<!-- test: internal/component/web/fleetui/estate/estate_test.go TestEstatePartAnswersStagedGroups -->

## Run a Diagnostic

Select one or more rows in the estate or group **Devices** table and choose
**More -> Run diagnostic** (or open a device's row or side-panel menu and choose
**Run diagnostic** for that device alone). The confirmation dialog lets you pick
one registered read-only diagnostic tool (`system-version`, `system-health`, and
BGP inspection tools when the hub is built with BGP) and shows the command it
will run without offering any free-text command input.

Confirming a bulk selection starts one hub diagnostic task covering up to 200
devices, displays a success toast linking directly to the task, and clears the
table selection; any refusal leaves the rows ticked. Selections over 200
devices are refused with the `request fleet command label <label> run "<line>"`
hint, and devices whose names contain whitespace (requiring shell quoting) are
skipped and named with the `request fleet command device <name> run "<line>"`
hint. Controls and tools are shown only when at least one tool applies and your
local profile grants `request fleet tool id <tool> run`, the relay read class,
and the tool's relayed command on at least one device of the table; every posted
start is re-checked and accounted on the dispatcher path.
<!-- source: internal/component/web/fleetui/handler_devices_action.go -- devicesDiagnosticToast, devicesSingleDiagnosticAction -->
<!-- source: internal/component/web/fleetui/activity/source.go -- Part.DiagnosticTools, Part.RunDiagnostic -->
<!-- test: internal/component/web/fleetui/activity_test.go TestRunDiagnosticStartsOneTask, TestTaskControlsHiddenWithoutRight -->
<!-- test: test/web/fleet-run-diagnostic.wb -->

## Dashboards and charts

The estate, group-node, and device dashboards share the **1 hour**, **1 day**,
and **1 week** chart range selector. Estate and group dashboards show **Devices
reporting** (declared devices whose `uptime` sample arrived in each period) and
set totals such as **Traffic**, querying `show fleet sample series` with
`| limit declared true` and `| reduce` up to the end of the last completed
sampling slot.

Querying `show fleet sample series` with `| limit declared true` and `| reduce` up to the end of the last completed
sampling slot, the charts reflect held hub history. When `bus hub history interval` is `0`, a chart still draws any held samples and a chart with no held sample says that the hub takes no samples and names `bus hub history interval` without an expected time. When any device's latest figure (`Peers up`, **Busiest devices**, or the device cards **Peers**, **Interfaces**, **Memory**, and **Storage**) is older than three sample intervals — or whenever the interval is `0` or cannot be read — it is marked with its non-negative age.

Each set chart legend states how many declared devices each period covers
(`X of N devices`, or `X of N devices for the whole period, Y for part of it`),
initializes **Devices reporting** with `of N declared`, and carries an
information mark noting set-total limits and why connected devices without
`uptime` samples are omitted. When any device missed part or all of a period
on a set chart, the plot marks that period with a thin band at its foot, adds
the **Not every device reported** legend entry, and on total charts warns
`A total can then be lower than the real traffic.` (omitted on **Devices
reporting**). Every legend reading shows the period timestamp beside its value
(`at HH:MM`, adding the date when not today), and hovering the plot shows both
the cursor period coverage and values. Metrics that carry peaks draw their
period maximum as a dashed line, isolated single samples between two gaps draw
as dots, charts on a page request their JSON one after another so at most one
chart request is open at a time, live updates swapping dashboard cards keep each
chart's held data and refresh timer (at least 60 seconds when sampling is
enabled) without re-querying, and a refused or failed refresh preserves the
existing plot with a status note below it until a refresh is answered. When the
period no longer holds a sample, the plot goes and the chart reads **No samples
were reported in this period**. A chart whose devices never sent a sample reads
**No samples have been reported yet** and says when the first is expected. Group nodes filtered by `state`,
configuration `group`, or missing `version` (or by a level whose backing part
gave no answer) display why the hub cannot chart them without sending a history
query. When the hub answers that it is busy with other history queries, the card
states that it is asking again in the hub's retry delay (`10` seconds on a live
hub) and retries automatically until drawn. A chart whose samples could not be
loaded says why and offers **Retry this card**, and so does a chart that waits
for a busy hub. Press it to ask again. The message goes when the chart is drawn.

**Administration -> History** shows how much the hub's history holds. To an
account that sees the whole hub it shows the size against the cap and says that
the figures are of the whole hub. To an account that can read only some devices
it shows the size and the oldest sample of those devices, without the cap, and
says so. A history with no sample reads **No sample yet**.
<!-- source: internal/component/web/fleetui/handler_admin.go -- adminHistoryContent -->
<!-- test: test/web/fleet-history-usage.wb -->

On the estate and group **Devices** card, every display-state count (`Healthy`,
`Degraded`, `Down`, `Offline`, `Diverged`, `Unknown`) links to `state:<value>`.
When an `Offline` or `Diverged` device last reported `Degraded` or `Down`
overall health — shifting the display-state segment below what `show fleet
health` counts — a line below the legend reads **Last reported degraded: N**
linking to `health:degraded` and/or **Last reported down: N** linking to
`health:down` so every figure on the card equals the rows behind its link. On an
`Offline` or `Diverged` device's dashboard, **Quick info** adds **Last reported
health** (`Degraded` or `Down`) directly after **State**. When the
inventory-health part is absent or fails, each of those lines shows the part's
state rather than `0` or nothing, and each failing card on a dashboard shows its
failure and **Retry this card** alone while the rest of the dashboard still
renders. When a device changes state on a connected hub, the event stream marks
the dashboard content and estate tree stale so the **Devices** card, **Needs
attention** card, and tree update without reloading the page or re-querying
charts.
<!-- source: internal/component/web/fleetui/history/history.go -- Part.SetSeries, setSeriesSpan, formatSetSeriesCommand, wrapBusyError -->
<!-- source: internal/component/web/fleetui/source_errors.go -- ErrHistoryBusy, HistoryBusyRetryError -->
<!-- source: internal/component/web/fleetui/handler_chart.go -- dashboardChartCard, setChartInfo, chartNodeRefusal, chartAnswer, chartBusy, chartBusyRetrySeconds, chartRefreshSeconds, metricHasMaximum, chartSamplingOff -->
<!-- source: internal/component/web/fleetui/handler_dashboard.go -- requestSampleInterval -->
<!-- source: internal/component/web/fleetui/handler_dashboard_cards.go -- devicesCardView, devicesHealthNotes, estateFigures, peersUpFigure, busiestCardView -->
<!-- source: internal/component/web/fleetui/handler_dashboard_device.go -- quickInfoView, markDeviceSampleAge -->
<!-- source: internal/component/web/fleetui/register_devices.go -- fieldHealth, deviceHealthKey -->
<!-- source: internal/component/web/fleetui/state.go -- DeviceLastHealth, HealthState.Key, ParseHealthState -->
<!-- source: internal/component/web/fleetui/summary.go -- LastHealthCount, SampleAge, sampleAgeText, OldReadings, PeerOldReadings -->
<!-- source: internal/component/web/fleetui/component_donut.templ -- Donut, donutNoteLine -->
<!-- source: internal/component/web/fleetui/page_dashboard.templ -- dashboardBusiest, DashboardBusyView -->
<!-- source: internal/component/web/fleetui/component_card.templ -- ChartCard, ChartCardView -->
<!-- source: internal/component/web/fleetui/component_gallery.go -- galleryCharts -->
<!-- source: internal/component/web/fleetui/assets/fleet-chart.js -- partialPeriodIndices, updatePartialLegend, drawPartialBands, offersRetry, onRetry, enqueueLoad, drainQueue, runLoad, formatCoverage, showLatest, showCursor, loneSampleIndices, countGaps, scan -->
<!-- source: internal/component/web/fleetui/sample/source.go -- estate.SetSeries -->
<!-- source: internal/component/web/fleetui/sample/history.go -- reported, sampleHistoryBusyError -->
<!-- test: internal/component/web/fleetui/history/history_test.go TestHistoryPartSelectsASet, TestHistoryPartEndsASetAtAWholeSlot, TestHistoryPartShowsABusyHub -->
<!-- test: internal/component/web/fleetui/dashboard_test.go TestDashboardChartsOfAGroupNode, TestDashboardChartRefreshFloorAndMaximum, TestDashboardChartBusyCustomRetryAndTotalAttr, TestDashboardEstatePageRendersEveryCard, TestLatestFigureShowsItsAge, TestDashboardChartWithoutSamplesInThePeriod, TestChartWithoutSamplesNamesTheSetting, TestDevicesCardCountsDegraded, TestDashboardDonutCountsEqualTheirRows, TestDashboardFailingCardKeepsThePage -->
<!-- test: cmd/ze/hub/fleet_ui_health_test.go TestDevicesCardAgreesWithFleetHealth -->
<!-- test: internal/component/web/fleetui/sample/estate_test.go TestSampleHistoryHoldsALoneSample, TestSampleHistoryBusyOnceOnVersion139 -->
<!-- test: test/web/fleet-dashboard-history.wb -->
<!-- test: test/web/fleet-dashboard-charts.wb -->
<!-- test: internal/component/web/testing/fleet_pages_integration_test.go TestFleetPagesNarrowAndKeyboard -->
<!-- test: test/web/fleet-dashboard-offline.wb -->

## Tasks and Notifications

Live notifications appear as toast banners over the **Fleet** pages for each new
critical alarm of a device you are authorized to view, unless another alarm hides
it, and for the end of a task that you started. Critical alarms of the hub itself
show on the estate pages. Dismissing a toast keeps its
record on the **Alarms** or **Tasks** tabs; after a dropped notification stream or
hub restart outside normal deduplication, a notice with links to **Alarms** and
**Tasks** warns that notifications may have been missed.

Open the **Tasks** drawer from the header or visit the **Tasks** tab of an
estate, group, or device (or **All tasks** at `/fleet/tasks/`) to inspect
running, queued, waiting, and finished tasks. Expanding any task row loads its
per-device answers on demand; long device lists paginate inside the row. Open a
task's side panel to **Cancel** an active task or **Retry** a task that failed or
partly failed, when your profile permits it. A retry covers only the devices that
failed or whose result is not known, and leaves out a device that a newer retry
already covers. A configuration push and a divergence decision cannot be canceled.
Retrying a diagnostic tool task re-runs that registered tool's command, and retrying
a relayed label command task re-runs its saved line when it was neither masked nor
cut at 1,024 bytes; both are bounded to 200 devices. See
[Fleet Tasks](../fleet-config/index.md#fleet-tasks). A task dot in the header marks
whether any task ended failed or partly failed since you last opened the **Tasks**
drawer on this hub; an incomplete or trimmed task store shows a warning banner at
every task view even when zero tasks are listed.

The **Alarms** tab of an estate, group, or device lists open alarms (linked directly
from each device's dashboard card and the **Devices** table). Shown alarms appear
by default, with a summary link (`has:cause`) to view alarms hidden behind a root
cause; hub-wide alarms appear on the estate pages under `This hub`. A cause
alarm's side panel and a device's **Open alarms** list the alarms hidden behind
each cause, a hidden alarm's panel links back to its cause, and alarm history
marks whether past occurrences were hidden behind a cause (or unknown) as well
as incomplete or trimmed history. When the hub's alarm list is incomplete, a
warning banner and warning mark appear on the Alarms card, table summary, tab,
object header, and tree counts even at zero alarms.
<!-- source: internal/component/web/fleetui/handler_alarms.go -- alarmsContent, alarmSummaryView, alarmSidePanel, alarmHiddenChildrenCard -->
<!-- test: internal/component/web/fleetui/links_test.go TestAlarmCountsMatchTheirRows -->
<!-- test: internal/component/web/fleetui/activity_live_test.go TestHiddenAlarmLeavesOnlyHistory -->
<!-- test: test/web/fleet-alarm-pages.wb -->
<!-- test: test/web/fleet-alarm-cause.wb -->
<!-- source: internal/component/web/fleetui/handler_live_notifications.go -- notificationsFragment, notificationInPageScope -->
<!-- source: internal/component/managed/hub/managed_changes.go -- RecordAlarmChange, RecordTaskEnded, transitionVisible -->
<!-- source: internal/component/managed/hub/managed_tasks.go -- defaultTaskKinds, IsRetryable -->
<!-- source: internal/component/web/fleetui/handler_tasks.go -- tasksContent, taskResultsFragment, taskActionAnswer, activityTaskRow -->
<!-- source: internal/component/web/fleetui/shell_view.go -- headerTasksView -->
<!-- source: internal/component/web/fleetui/assets/fleet.js -- startNotifications, syncTasksDot -->
<!-- test: internal/component/web/fleetui/activity_live_test.go TestNotificationsFollowTheCursor, TestDegradedListSaysSoAtEveryCount -->
<!-- test: test/web/fleet-task-progress.wb -->
<!-- test: test/web/fleet-task-live.wb -->

### Limit the Live Updates

Each open fleet page holds one stream, which tells it what changed. The hub serves at
most 64 streams at once, and one account at most 16. A page over the limit still works:
reload it to see new values. To lower the first limit, or to turn live updates off
with `0`, set `live-streams` (0 to 64) in the hub's configuration:

```conf
bus {
    hub {
        live-streams 32;
    }
}
```

A build without the fleet interface refuses this setting as unknown.
<!-- source: internal/component/web/fleetui/yang/ze-fleet-ui-conf.yang -- leaf live-streams -->
<!-- source: internal/component/web/fleetui/source_events.go -- EventAccountSubscriptionsMax -->
<!-- source: internal/component/web/fleetui/handler_events.go -- eventStream.ServeHTTP -->

## When the Pages Are Not Served

A hub that declares no device answers 404 at every fleet address, and the menu
has no **Fleet** entry. The answer follows the running configuration: commit the
first device and the pages are served, remove the last one and they are not. No
restart is needed. A page that is already open keeps what it shows until its next
request.

| Message | What to do |
|---------|------------|
| `This hub declares no managed device, so it serves no fleet page.` | Declare a client under `bus hub server` and commit |
| `This Ze runs no configuration, so it serves no fleet page.` | The web interface was started with `--web-only`, which starts no daemon. Use `ze start --web 3443`. If the daemon is still starting, reload the page when it has started |
| `The list of managed devices cannot be read, so this hub serves no fleet page.` | Run `ze show doctor` |

A 404 at `/fleet/` itself with none of these messages means that the build does not
contain the fleet interface.
<!-- source: cmd/ze/hub/register_fleet_ui_declared.go -- fleetDevicesDeclared, fleetNoConfiguration -->
<!-- source: internal/component/web/fleetui/served.go -- whileServed, servedNow -->
<!-- test: cmd/ze/hub/fleet_ui_declared_test.go TestFleetServedOnlyWithDeclaredDevices -->


## Feature overview

- [Fleet Management](https://ze-software.net/release/master/features/#feature-fleet-management) — Distribute each router’s configuration from a central hub.


## Main guide

- [Fleet Management guide](https://ze-software.net/release/master/guides/fleet-config/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
