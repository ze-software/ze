package sample

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/fleet"
)

// testStart is the moment the test sources are made at.
var testStart = time.Date(2026, time.November, 18, 15, 0, 0, 0, time.UTC)

// fixedClock is a clock that does not move.
func fixedClock() time.Time { return testStart }

// newTestEstate builds a sample source on the fixed clock, with its script
// held so that only a test's own Step changes it.
func newTestEstate(t *testing.T) *estate {
	t.Helper()

	source := newEstate(fixedClock)
	source.Hold()
	t.Cleanup(source.Close)

	return source
}

// devices answers the sample devices at the fixed clock.
func devices() []fleetui.Device {
	return devicesAt(newEstate(fixedClock).snapshot())
}

// estateFacts is the lists every invariant is counted over, read once
// through the source, and the views the fleet package derives from them.
type estateFacts struct {
	now      time.Time
	devices  []fleetui.Device
	alarms   []fleetui.Alarm
	tasks    []fleetui.Task
	rollouts []fleetui.Rollout
	views    []fleetui.DeviceView
}

// readEstate asks the source for its facts and derives the views.
func readEstate(t *testing.T, source *estate) *estateFacts {
	t.Helper()

	ctx := t.Context()
	facts := &estateFacts{}

	var err error
	facts.now, err = source.Now(ctx)
	require.NoError(t, err)
	facts.devices, err = source.Parts().Devices(ctx)
	require.NoError(t, err)
	alarmPage, err := source.Alarms(ctx, "")
	require.NoError(t, err)
	facts.alarms = alarmPage.Alarms
	taskList, err := source.Tasks(ctx)
	require.NoError(t, err)
	facts.tasks = taskList.Tasks
	facts.rollouts, err = source.Rollouts(ctx)
	require.NoError(t, err)

	facts.views = fleetui.DeriveDevices(facts.devices, fleetui.Given(facts.alarms), fleetui.Given(facts.tasks), facts.now)

	return facts
}

// view answers the view of the device named name.
func (facts *estateFacts) view(t *testing.T, name string) *fleetui.DeviceView {
	t.Helper()

	found, err := fleetui.FindDevice(facts.views, name)
	require.NoError(t, err)

	return found
}

// documentationRanges are the address ranges reserved for documentation.
var documentationRanges = []netip.Prefix{
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("2001:db8::/32"),
}

// documented reports whether addr is in a documentation range.
func documented(addr netip.Addr) bool {
	for _, prefix := range documentationRanges {
		if prefix.Contains(addr) {
			return true
		}
	}

	return false
}

// TestSampleEstateInvariants counts the sample estate through the fleet
// package's own derivation functions.
//
// VALIDATES: every count of the "sample estate" table of the fleet-ui-1
// spec, and that the lists agree: an alarm, a task, a rollout and an audit
// entry name devices the estate holds, and the paused rollout names the
// device whose configuration is rejected.
// PREVENTS: a dashboard whose cards disagree with each other because two
// tables of the sample estate drifted apart.
func TestSampleEstateInvariants(t *testing.T) {
	source := newTestEstate(t)
	facts := readEstate(t, source)

	t.Run("devices, sites, roles and labels", func(t *testing.T) {
		require.Len(t, facts.devices, 44)
		assert.Equal(t, testStart, facts.now)

		names := map[string]struct{}{}
		sites := map[string]int{}
		roles := map[string]int{}
		unsited := 0
		for at := range facts.views {
			view := &facts.views[at]
			names[view.Device.Name] = struct{}{}

			site, sited := view.Label(labelSite)
			if sited {
				sites[site]++
			} else {
				unsited++
			}

			role, labeled := view.Label(labelRole)
			require.True(t, labeled, view.Device.Name)
			roles[role]++

			assert.True(t, documented(requireGiven(t, view.Device.Inventory.ManagementAddr, view.Device.Name)), view.Device.Name)
			assert.True(t, documented(view.Device.Connection.SourceAddr), view.Device.Name)
		}

		assert.Len(t, names, 44, "every device name is unique")
		assert.Equal(t, map[string]int{"lon": 12, "ams": 10, "fra": 10, "par": 9}, sites)
		assert.Equal(t, 3, unsited)
		assert.Equal(t, map[string]int{"edge": 12, "core": 8, "route-server": 4, "customer-premises": 20}, roles)
		assert.ElementsMatch(t, []string{labelSite, labelRole, labelModel, labelCustomer}, fleetui.LabelKeys(facts.views))
	})

	t.Run("display states", func(t *testing.T) {
		counts := map[fleetui.DisplayState]int{}
		for _, count := range fleetui.CountByState(facts.views) {
			counts[count.State] = count.Count
		}

		assert.Equal(t, map[fleetui.DisplayState]int{
			fleetui.DisplayStateHealthy:  35,
			fleetui.DisplayStateDegraded: 3,
			fleetui.DisplayStateDown:     1,
			fleetui.DisplayStateOffline:  3,
			fleetui.DisplayStateDiverged: 1,
			fleetui.DisplayStateUnknown:  1,
		}, counts)

		sixDays := 0
		for at := range facts.views {
			view := &facts.views[at]
			if view.State == fleetui.DisplayStateOffline {
				require.True(t, view.SeenKnown, view.Device.Name)
				if view.SeenAgo >= 6*day {
					sixDays++
				}
			}
			if view.State == fleetui.DisplayStateUnknown {
				assert.True(t, view.Device.Connection.Connected, "the unknown device is connected")
				assert.False(t, view.Device.HealthReported, "and has sent no health report")
			}
		}
		assert.Equal(t, 1, sixDays, "one device has been offline for six days")
	})

	t.Run("software and configuration", func(t *testing.T) {
		assert.Equal(t, []string{"1.4.2", "1.4.1", "1.3.9"}, fleetui.Versions(facts.views))

		perVersion := []int{}
		for _, count := range fleetui.CountByVersion(facts.views) {
			require.Equal(t, fleetui.VersionBucketNamed, count.Bucket)
			perVersion = append(perVersion, count.Count)
		}
		assert.Equal(t, []int{31, 12, 1}, perVersion, "one device is two versions behind")

		config := map[fleetui.ConfigState]int{}
		for _, count := range fleetui.CountByConfig(facts.views) {
			config[count.State] = count.Count
		}
		assert.Equal(t, map[fleetui.ConfigState]int{
			fleetui.ConfigStateInSync:       39,
			fleetui.ConfigStatePending:      2,
			fleetui.ConfigStateRejected:     1,
			fleetui.ConfigStateDiverged:     1,
			fleetui.ConfigStateNeverFetched: 1,
		}, config)
	})

	t.Run("needs attention", func(t *testing.T) {
		lines, err := fleetui.NeedsAttention(facts.views, fleetui.Given(facts.rollouts))
		require.NoError(t, err)

		counts := map[fleetui.AttentionKind]int{}
		for _, line := range lines {
			count, given := line.Count.Value()
			require.True(t, given, line.Kind.String())
			counts[line.Kind] = count
		}
		assert.Equal(t, map[fleetui.AttentionKind]int{
			fleetui.AttentionRolloutPaused:  1,
			fleetui.AttentionDeviceDiverged: 1,
			fleetui.AttentionConfigRejected: 1,
			fleetui.AttentionOfflineLong:    1,
			fleetui.AttentionSoftwareBehind: 1,
		}, counts)
	})

	t.Run("alarms", func(t *testing.T) {
		require.Len(t, facts.alarms, 13)

		alarmByID := make(map[string]*fleetui.Alarm, len(facts.alarms))
		for at := range facts.alarms {
			alarmByID[facts.alarms[at].ID] = &facts.alarms[at]
		}
		severities := map[fleetui.AlarmSeverity]int{}
		hiddenCount := 0
		open := 0
		for at := range facts.alarms {
			alarm := &facts.alarms[at]
			if alarm.Hidden() {
				hiddenCount++
				facts.view(t, alarm.Device)
				cause := alarmByID[alarm.HiddenBehindID]
				require.NotNil(t, cause, alarm.ID)
				assert.Equal(t, alarm.Device, cause.Device, alarm.ID)
				assert.False(t, cause.Hidden(), alarm.ID)
				assert.Equal(t, alarm.HiddenBehindKind, cause.Kind, alarm.ID)
				assert.Equal(t, alarm.HiddenBehindSummary, cause.Summary, alarm.ID)
				continue
			}
			severities[alarm.Severity]++
			assertAlarmFitsDevice(t, alarm, facts.view(t, alarm.Device))
		}
		for at := range facts.views {
			count, given := facts.views[at].AlarmsOpen.Value()
			require.True(t, given, facts.views[at].Device.Name)
			open += count
		}

		assert.Equal(t, map[fleetui.AlarmSeverity]int{
			fleetui.AlarmSeverityCritical:      4,
			fleetui.AlarmSeverityWarning:       5,
			fleetui.AlarmSeverityInformational: 3,
		}, severities)
		assert.Equal(t, 12, open, "every shown alarm is counted on a device")
		assert.Equal(t, 1, hiddenCount, "one open sample alarm is hidden behind its cause")
	})

	t.Run("alarm history", func(t *testing.T) {
		for at := range facts.alarms {
			device := facts.alarms[at].Device

			history, err := source.AlarmHistory(t.Context(), device)
			require.NoError(t, err)
			require.NotEmpty(t, history.Events, device)

			uncleared := 0
			for index := range history.Events {
				event := &history.Events[index]
				assert.LessOrEqual(t, facts.now.Sub(event.Opened), historyRetention, device)
				if index > 0 {
					assert.False(t, event.Opened.After(history.Events[index-1].Opened), "%s: newest first", device)
				}
				if !event.Cleared && event.Hidden != fleetui.AlarmHiddenYes {
					uncleared++
				}
			}
			assert.Equal(t, facts.view(t, device).AlarmsOpen, fleetui.Given(uncleared), device)
		}
	})

	t.Run("tasks", func(t *testing.T) {
		states := map[fleetui.TaskState]int{}
		for at := range facts.tasks {
			task := &facts.tasks[at]
			states[task.State]++
			assert.Contains(t, []string{actorThomas, actorAmelie, actorSofia}, task.Actor, task.ID)
			assertTaskHolds(t, source, facts, task)
		}

		assert.Equal(t, map[fleetui.TaskState]int{
			fleetui.TaskStateRunning:      2,
			fleetui.TaskStateFailed:       1,
			fleetui.TaskStateSucceeded:    11,
			fleetui.TaskStatePartlyFailed: 1,
		}, states, "2 running, 1 failed, 12 finished of which one partly failed")
	})

	t.Run("rollouts", func(t *testing.T) {
		require.Len(t, facts.rollouts, 2)

		states := map[fleetui.RolloutState]int{}
		for at := range facts.rollouts {
			states[facts.rollouts[at].State]++
		}
		assert.Equal(t, map[fleetui.RolloutState]int{
			fleetui.RolloutStatePaused:   1,
			fleetui.RolloutStateComplete: 1,
		}, states)

		assertPausedRollout(t, source, facts)
		assertCompleteRollout(t, source, facts)
	})

	t.Run("audit trail", func(t *testing.T) {
		page, err := source.AuditEntries(t.Context(), fleetui.AuditQuery{})
		require.NoError(t, err)
		entries := page.Entries
		require.NotEmpty(t, entries)

		taskIDs := map[string]struct{}{}
		for at := range facts.tasks {
			taskIDs[facts.tasks[at].ID] = struct{}{}
		}

		written := 0
		for at := range entries {
			entry := &entries[at]
			assert.False(t, entry.At.After(facts.now), entry.ID)
			assert.LessOrEqual(t, facts.now.Sub(entry.At), historyRetention, entry.ID)
			if at > 0 {
				assert.False(t, entry.At.After(entries[at-1].At), "%s: newest first", entry.ID)
			}
			if entry.TaskID != "" {
				assert.Contains(t, taskIDs, entry.TaskID, entry.ID)
				written++
			}
		}
		assert.Equal(t, len(facts.tasks), written, "every task wrote one entry")

		for at := range auditRows {
			if auditRows[at].device != "" {
				facts.view(t, auditRows[at].device)
			}
		}
	})

	t.Run("templates", func(t *testing.T) {
		templates, err := source.Templates(t.Context())
		require.NoError(t, err)
		require.Len(t, templates, 2)

		fromTemplate := 0
		for at := range facts.devices {
			if _, given := facts.devices[at].Config.Template.Value(); given {
				fromTemplate++
			}
		}

		counted := 0
		for at := range templates {
			assert.NotEmpty(t, templates[at].Groups, templates[at].Name)
			counted += templates[at].Devices
		}
		assert.Equal(t, fromTemplate, counted)
	})
}

// assertAlarmFitsDevice checks that an alarm reports a condition its device
// is in.
func assertAlarmFitsDevice(t *testing.T, alarm *fleetui.Alarm, view *fleetui.DeviceView) {
	t.Helper()

	switch alarm.Kind {
	case alarmComponentDown:
		assert.Equal(t, fleetui.DisplayStateDown, view.State, alarm.ID)
		assert.Equal(t, fleetui.AlarmSeverityCritical, alarm.Severity, alarm.ID)
	case alarmComponentDegraded:
		assert.Equal(t, fleetui.DisplayStateDegraded, view.State, alarm.ID)
	case alarmConfigDiverged:
		assert.Equal(t, fleetui.DisplayStateDiverged, view.State, alarm.ID)
	case alarmConfigRejected:
		assert.Equal(t, fleetui.ConfigStateRejected, view.Device.Config.State, alarm.ID)
	case alarmSoftwareBehind:
		assert.Equal(t, fleetui.Given(releaseTable[releaseOldest].version), view.Device.Inventory.SoftwareVersion, alarm.ID)
	case alarmRelayUngranted:
		assert.Equal(t, fleetui.None[string](), view.Device.Connection.RelayProfile, alarm.ID)
	case alarmDeviceOffline:
		assert.Equal(t, fleetui.DisplayStateOffline, view.State, alarm.ID)
		assert.Equal(t, fleetui.AlarmSeverityCritical, alarm.Severity, alarm.ID)
	default:
		t.Errorf("%s: the table holds an alarm kind %q this test does not know", alarm.ID, alarm.Kind)
	}
}

// assertTaskHolds checks one task against its detail and against the estate.
func assertTaskHolds(t *testing.T, source *estate, facts *estateFacts, task *fleetui.Task) {
	t.Helper()

	for _, name := range task.Devices {
		facts.view(t, name)
	}
	if !task.State.Active() {
		assert.True(t, task.Ended.After(task.Started), task.ID)
		assert.LessOrEqual(t, facts.now.Sub(task.Ended), day, "%s ended in the last day", task.ID)
	}

	detail, err := source.Task(t.Context(), task.ID, "")
	require.NoError(t, err)
	require.Len(t, detail.Results, task.Finished, task.ID)
	require.Len(t, detail.AuditIDs, 1, task.ID)

	failed := 0
	for at := range detail.Results {
		assert.Contains(t, task.Devices, detail.Results[at].Device, task.ID)
		if detail.Results[at].State == fleetui.TaskStateFailed {
			failed++
		}
	}
	assert.Equal(t, task.Failed, failed, task.ID)

	if task.State == fleetui.TaskStatePartlyFailed {
		assert.Positive(t, failed, task.ID)
		assert.Less(t, failed, len(detail.Results), task.ID)
	}
}

// assertPausedRollout checks that the paused rollout stopped at its second
// batch on the one device whose configuration is rejected.
func assertPausedRollout(t *testing.T, source *estate, facts *estateFacts) {
	t.Helper()

	detail, err := source.Rollout(t.Context(), rolloutEdge)
	require.NoError(t, err)
	require.Equal(t, fleetui.RolloutStatePaused, detail.Rollout.State)
	require.Equal(t, 1, detail.Rollout.BatchesDone)
	require.Len(t, detail.Batches, detail.Rollout.BatchesTotal)
	assert.Equal(t, fleetui.RolloutStatePaused, detail.Batches[1].State, "paused at the second batch")

	rejected := []string{}
	for at := range facts.devices {
		if facts.devices[at].Config.State == fleetui.ConfigStateRejected {
			rejected = append(rejected, facts.devices[at].Name)
		}
	}
	require.Len(t, rejected, 1)
	assert.Equal(t, rejected, detail.PauseDevices)
	assert.Contains(t, detail.Rollout.PauseReason, rejected[0])

	require.Len(t, detail.Devices, detail.Rollout.DevicesTotal)
	for at := range detail.Devices {
		device := &detail.Devices[at]
		facts.view(t, device.Device)
		if device.Device == rejected[0] {
			assert.Equal(t, 2, device.Batch)
			assert.True(t, device.Answered)
			assert.Equal(t, facts.view(t, device.Device).Device.Config.LastFetchResult, device.Answer)
		}
	}
}

// assertCompleteRollout checks that every batch and device of the complete
// rollout finished.
func assertCompleteRollout(t *testing.T, source *estate, facts *estateFacts) {
	t.Helper()

	detail, err := source.Rollout(t.Context(), rolloutCore)
	require.NoError(t, err)
	require.Equal(t, fleetui.RolloutStateComplete, detail.Rollout.State)
	assert.Equal(t, detail.Rollout.BatchesTotal, detail.Rollout.BatchesDone)
	assert.Equal(t, detail.Rollout.DevicesTotal, detail.Rollout.DevicesDone)

	for at := range detail.Batches {
		assert.Equal(t, fleetui.RolloutStateComplete, detail.Batches[at].State)
	}
	for at := range detail.Devices {
		facts.view(t, detail.Devices[at].Device)
		assert.True(t, detail.Devices[at].Answered, detail.Devices[at].Device)
	}
}

// TestSamplePartsAnswerDeviceFacts asks each device-fact part of the sample
// for every device, in its batch method and in its one-device method.
//
// VALIDATES: each part answers, for all 44 devices and for no other name, the
// facts the tables of the estate state for the device; the one-device method
// answers what the batch holds; a name the estate does not hold answers "not
// reported" without an error; and an answer is the caller's own copy.
// PREVENTS: a page that shows one figure for a device in the table and another
// on the device's own page, and a device nobody reported on read as an answer.
func TestSamplePartsAnswerDeviceFacts(t *testing.T) {
	const unknown = "no-such-device"

	source := newTestEstate(t)
	ctx := t.Context()

	t.Run("inventory and health", func(t *testing.T) {
		batch, err := source.InventoryHealth(ctx)
		require.NoError(t, err)
		require.Len(t, batch, len(deviceRows))

		for at := range deviceRows {
			row := &deviceRows[at]
			require.Contains(t, batch, row.name)
			reports := batch[row.name]

			assert.True(t, reports.Inventory.Reported, row.name)
			assert.Equal(t, fleetui.Given(roleTable[row.role].model), reports.Inventory.Model, row.name)
			assert.Equal(t, fleetui.Given(roleTable[row.role].kernel), reports.Inventory.Kernel, row.name)
			assert.Equal(t, fleetui.Given(releaseTable[row.release].version), reports.Inventory.SoftwareVersion, row.name)
			assert.Equal(t, fleetui.Given(releaseTable[row.release].build), reports.Inventory.Build, row.name)
			assert.NotEmpty(t, requireGiven(t, reports.Inventory.Serial, row.name), row.name)
			assert.True(t, documented(requireGiven(t, reports.Inventory.ManagementAddr, row.name)), row.name)
			assert.Equal(t, roleHardware[row.role], reports.Hardware, row.name)
			assert.LessOrEqual(t, len(reports.Hardware), fleetui.HardwareItemsMax, row.name)
			assert.LessOrEqual(t, len(reports.Health), fleetui.HealthComponentsMax, row.name)

			if row.name == newcomerName {
				assert.False(t, reports.HealthReported, "the newcomer has sent no health report")
				assert.Empty(t, reports.Health, row.name)
			} else {
				assert.True(t, reports.HealthReported, row.name)
				assert.Len(t, reports.Health, len(healthComponents), row.name)
			}

			one, oneErr := source.InventoryHealthOf(ctx, row.name)
			require.NoError(t, oneErr, row.name)
			assert.Equal(t, reports, one, row.name)
		}

		for at := range faultRows {
			fault := &faultRows[at]
			assert.Contains(t, batch[fault.device].Health,
				fleetui.HealthComponent{Name: fault.component, State: fault.state, Detail: fault.detail}, fault.device)
		}

		none, err := source.InventoryHealthOf(ctx, unknown)
		require.NoError(t, err)
		assert.Equal(t, fleetui.InventoryHealth{}, none)

		batch[deviceEdgeLon01].Hardware[0].Description = "changed by the caller"
		again, err := source.InventoryHealthOf(ctx, deviceEdgeLon01)
		require.NoError(t, err)
		assert.NotEqual(t, "changed by the caller", again.Hardware[0].Description, "an answer is the caller's own copy")
	})

	t.Run("latest sample", func(t *testing.T) {
		batch, err := source.LatestSamples(ctx)
		require.NoError(t, err)
		require.Len(t, batch, len(deviceRows))

		for at := range deviceRows {
			row := &deviceRows[at]
			require.Contains(t, batch, row.name)
			latest := batch[row.name]

			assert.True(t, latest.Reported, row.name)
			assert.True(t, requireGiven(t, latest.StartedAt, row.name).Before(testStart), row.name)
			assert.Positive(t, requireGiven(t, latest.CPUPercent, row.name), row.name)
			assert.Equal(t, fleetui.Given(roleTable[row.role].memoryBytes), latest.MemoryTotalBytes, row.name)
			assert.Equal(t, fleetui.Given(roleTable[row.role].storageBytes), latest.StorageTotalBytes, row.name)
			for _, figure := range []fleetui.Fact[float64]{latest.MemoryPercent, latest.StoragePercent, latest.Load} {
				requireGiven(t, figure, row.name)
			}
			for _, figure := range []fleetui.Fact[uint64]{
				latest.MemoryUsedBytes, latest.StorageUsedBytes, latest.TrafficInBps, latest.TrafficOutBps,
			} {
				requireGiven(t, figure, row.name)
			}
			for _, count := range []fleetui.Fact[int]{
				latest.PeersEstablished, latest.PeersDown, latest.PeersAdminDown,
				latest.InterfacesUp, latest.InterfacesDown, latest.InterfacesAdminDown,
			} {
				requireGiven(t, count, row.name)
			}
			if away, offline := offlineFor[row.name]; offline {
				assert.True(t, latest.At.Before(testStart.Add(-away)), "%s reported last before it went away", row.name)
			} else {
				assert.Equal(t, testStart, latest.At, row.name)
			}

			one, oneErr := source.LatestSampleOf(ctx, row.name)
			require.NoError(t, oneErr, row.name)
			assert.Equal(t, latest, one, row.name)
		}

		assert.Equal(t, fleetui.Given(0), batch[deviceEdgeAms02].PeersEstablished, "its BGP process is stopped")
		assert.Positive(t, requireGiven(t, batch[deviceEdgeAms02].PeersDown, deviceEdgeAms02))

		none, err := source.LatestSampleOf(ctx, unknown)
		require.NoError(t, err)
		assert.Equal(t, fleetui.LatestSample{}, none)
	})

	t.Run("relay grant", func(t *testing.T) {
		batch, err := source.RelayGrants(ctx)
		require.NoError(t, err)
		require.Len(t, batch, len(deviceRows))

		for at := range deviceRows {
			name := deviceRows[at].name
			require.Contains(t, batch, name)

			want := fleetui.RelayGrant{Reported: true, RelayGranted: true, RelayProfile: relayProfile}
			if _, ungranted := relayUngranted[name]; ungranted {
				want = fleetui.RelayGrant{Reported: true}
			}
			assert.Equal(t, want, batch[name], name)

			one, oneErr := source.RelayGrantOf(ctx, name)
			require.NoError(t, oneErr, name)
			assert.Equal(t, want, one, name)
		}

		none, err := source.RelayGrantOf(ctx, unknown)
		require.NoError(t, err)
		assert.False(t, none.Reported, "a grant nobody reported is not a refusal")
	})

	t.Run("assignment", func(t *testing.T) {
		batch, err := source.Assignments(ctx)
		require.NoError(t, err)
		require.Len(t, batch, len(deviceRows))

		// The core routers and the route servers hold their own configuration.
		wanted := map[role]fleetui.Assignment{
			roleEdge:        {Group: fleetui.Given("edge-routers"), Template: fleetui.Given("edge-standard")},
			roleCore:        {Group: fleetui.Given("core-routers"), Template: fleetui.None[string]()},
			roleRouteServer: {Group: fleetui.Given("route-servers"), Template: fleetui.None[string]()},
			roleCPE:         {Group: fleetui.Given("cpe"), Template: fleetui.Given("cpe-standard")},
		}

		for at := range deviceRows {
			row := &deviceRows[at]
			require.Contains(t, batch, row.name)
			require.Contains(t, wanted, row.role)

			want := wanted[row.role]
			assert.Equal(t, want, batch[row.name], row.name)

			one, oneErr := source.AssignmentOf(ctx, row.name)
			require.NoError(t, oneErr, row.name)
			assert.Equal(t, want, one, row.name)
		}

		none, err := source.AssignmentOf(ctx, unknown)
		require.NoError(t, err)
		assert.Equal(t, fleetui.Assignment{}, none)
	})
}

// TestSampleEstatePartFillsNoDeviceFact asks the estate part of the sample for
// its devices, apart from the set, and then the set.
//
// VALIDATES: the estate part leaves every field of the device-fact parts zero,
// in its batch and for one device, and the set carries the facts for the same
// device.
// PREVENTS: a sample whose pages read right only because its estate part
// answers what a real one cannot.
func TestSampleEstatePartFillsNoDeviceFact(t *testing.T) {
	source := newTestEstate(t)
	set := source.Parts()

	bare, err := set.EstatePart.Devices(t.Context())
	require.NoError(t, err)
	require.Len(t, bare, len(deviceRows))

	for at := range bare {
		device := &bare[at]
		one, oneErr := set.EstatePart.Device(t.Context(), device.Name)
		require.NoError(t, oneErr)
		assert.Equal(t, *device, one)

		assert.Equal(t, fleetui.Fact[string]{}, device.Group, device.Name)
		assert.Equal(t, fleetui.Fact[string]{}, device.Config.Template, device.Name)
		assert.Equal(t, fleetui.Fact[string]{}, device.Connection.RelayProfile, device.Name)
		assert.False(t, device.HealthReported, device.Name)
		assert.Empty(t, device.Health, device.Name)
		assert.Equal(t, fleetui.Inventory{}, device.Inventory, device.Name)
		assert.Equal(t, fleetui.LatestSample{}, device.Latest, device.Name)
	}

	joined, err := set.Device(t.Context(), deviceEdgeLon01)
	require.NoError(t, err)
	assert.Equal(t, fleetui.Given(groupEdge), joined.Group)
	assert.Equal(t, fleetui.Given(templateEdge), joined.Config.Template)
	assert.Equal(t, fleetui.Given(relayProfile), joined.Connection.RelayProfile)
	assert.True(t, joined.HealthReported)
	assert.True(t, joined.Inventory.Reported)
	assert.True(t, joined.Latest.Reported)
}

// requireGiven answers the value of a figure, which the sample of the device
// named device MUST carry.
func requireGiven[T any](t *testing.T, figure fleetui.Fact[T], device string) T {
	t.Helper()

	value, given := figure.Value()
	require.True(t, given, "the sample of %s must carry the figure", device)

	return value
}

// TestSampleRefusesEveryWrite asks the sample for each write of a saved
// filter and each label edit.
//
// VALIDATES: every write answers an operator error and names no device as
// staged, the saved filters stay as they were, and nothing is pending.
// PREVENTS: a review build that confirms a saved filter or a label it lost.
func TestSampleRefusesEveryWrite(t *testing.T) {
	source := newTestEstate(t)
	ctx := t.Context()

	before, err := source.SavedFilters(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, before)

	var refusal *opererr.Error
	require.ErrorAs(t, source.SaveFilter(ctx, "Mine", "site:lon"), &refusal)
	require.ErrorAs(t, source.RemoveFilter(ctx, before[0].Name), &refusal)
	require.ErrorAs(t, source.SetDefaultFilter(ctx, before[0].Name), &refusal)

	after, err := source.SavedFilters(ctx)
	require.NoError(t, err)
	assert.Equal(t, before, after)

	edit, err := source.SetLabel(ctx, []string{deviceEdgeLon01}, fleetui.Label{Key: labelSite, Value: "ams"})
	require.ErrorAs(t, err, &refusal)
	assert.Empty(t, edit.Staged)

	edit, err = source.RemoveLabel(ctx, []string{deviceEdgeLon01}, labelSite)
	require.ErrorAs(t, err, &refusal)
	assert.Empty(t, edit.Staged)

	pending, err := source.PendingChanges(ctx)
	require.NoError(t, err)
	assert.Zero(t, pending)

	dropped, err := source.DropUndeclaredLabelEdits(ctx)
	require.NoError(t, err)
	assert.Empty(t, dropped)
}

// TestSampleConfigDivergesByThreeChanges reads both sides of the diverged
// device's configuration.
//
// VALIDATES: the hub's copy and the device's copy differ by the three local
// changes the divergence states, every device's versions are distinct and
// newest first, and a configuration text closes every block it opens.
// PREVENTS: a divergence banner that announces changes its diff does not
// show.
func TestSampleConfigDivergesByThreeChanges(t *testing.T) {
	source := newTestEstate(t)
	ctx := t.Context()

	divergence, err := source.Divergence(ctx, deviceRsFra01)
	require.NoError(t, err)
	changes, given := divergence.Changes.Value()
	require.True(t, given)
	assert.Equal(t, 3, changes)
	assert.NotEqual(t, divergence.HubVersion, divergence.DeviceVersion)
	require.Len(t, divergence.Diff, 3)

	assert.Contains(t, divergence.Diff, fleetui.ConfigChange{
		Path: "bgp group " + peerGroupMembers + " timer receive-hold-time", Kind: fleetui.DiffChanged, Old: "90", New: "30",
	})
	assert.Contains(t, divergence.Diff, fleetui.ConfigChange{
		Path: "bgp group " + peerGroupMembers + " session family " + familyIPv4 + " prefix maximum", Kind: fleetui.DiffChanged, Old: "1000000", New: "500000",
	})
	assert.Contains(t, divergence.Diff, fleetui.ConfigChange{
		Path: "bgp group " + peerGroupMembers + " peer " + probePeer.name, Kind: fleetui.DiffAdded, New: probePeer.address.String(),
	})

	sampled := devices()
	for at := range sampled {
		name := sampled[at].Name

		list, listErr := source.ConfigVersions(ctx, name)
		require.NoError(t, listErr)
		versions := list.Versions
		require.NotEmpty(t, versions, name)
		assert.Equal(t, sampled[at].Config.HubVersion, versions[0].Version, name)
		assert.True(t, versions[0].Current, name)

		seen := map[string]struct{}{}
		for index := range versions {
			seen[versions[index].Version] = struct{}{}
			if index > 0 {
				assert.True(t, versions[index].At.Before(versions[index-1].At), "%s: newest first", name)
			}

			detail, textErr := source.ConfigVersion(ctx, name, versions[index].Version)
			require.NoError(t, textErr)
			assert.Empty(t, detail.Unavailable, name)
			assert.NotEmpty(t, detail.Text, name)
			assert.Equal(t, strings.Count(detail.Text, "{"), strings.Count(detail.Text, "}"), name)
			if index+1 < len(versions) {
				assert.Equal(t, versions[index+1].Version, detail.PreviousVersion, name)
				prev, prevErr := source.ConfigVersion(ctx, name, versions[index+1].Version)
				require.NoError(t, prevErr)
				if detail.Text != prev.Text {
					assert.NotEmpty(t, detail.Changes, name)
				}
			}
		}
		assert.Len(t, seen, len(versions), "%s: every version has its own identifier", name)
	}
}

// TestSampleHistoryIsTheSameAtEveryStart reads a week of one device's
// history from two sources made at different moments.
//
// VALIDATES: the values are the same at every start, the series is bounded
// and in time order, it has a gap where the device was offline, and its
// highest traffic is the spike two days back.
// PREVENTS: charts that change from one review to the next, and a history
// request whose cost grows with the period asked for.
func TestSampleHistoryIsTheSameAtEveryStart(t *testing.T) {
	later := testStart.Add(37*time.Hour + 11*time.Minute)

	first := newTestEstate(t)
	second := newEstate(func() time.Time { return later })
	second.Hold()
	t.Cleanup(second.Close)

	week := func(now time.Time) fleetui.TimeSpan {
		return fleetui.TimeSpan{From: now.Add(-historyRetention), To: now}
	}

	ctx := t.Context()
	series, err := first.DeviceSeries(ctx, deviceEdgePar02, fleetui.MetricTrafficIn, week(testStart), fleetui.SeriesBucketsMax)
	require.NoError(t, err)
	again, err := second.DeviceSeries(ctx, deviceEdgePar02, fleetui.MetricTrafficIn, week(later), fleetui.SeriesBucketsMax)
	require.NoError(t, err)

	require.NotEmpty(t, series.Buckets)
	require.LessOrEqual(t, len(series.Buckets), fleetui.SeriesBucketsMax)
	require.Len(t, again.Buckets, len(series.Buckets))

	gaps := 0
	var highest fleetui.Bucket
	hasSample := false
	for at := range series.Buckets {
		bucket := series.Buckets[at]
		assert.Equal(t, bucket.Gap(), again.Buckets[at].Gap())
		assert.Equal(t, bucket.At.Sub(testStart), again.Buckets[at].At.Sub(later))
		if bucket.Gap() {
			gaps++
			continue
		}
		assert.InDelta(t, bucket.Average, again.Buckets[at].Average, 0, "the same value at every start")
		if !hasSample || bucket.Average > highest.Average {
			highest = bucket
			hasSample = true
		}
	}

	require.True(t, hasSample)
	assert.Positive(t, gaps, "gap buckets where the device was offline")
	assert.LessOrEqual(t, (testStart.Sub(highest.At) - spikeAge).Abs(), time.Hour, "the highest traffic is the spike")

	reporting, err := first.SetSeries(ctx, fleetui.DeviceSet{Labels: []fleetui.Label{{Key: labelRole, Value: "route-server"}}},
		fleetui.MetricDevicesReporting, week(testStart), fleetui.SeriesBucketsMax)
	require.NoError(t, err)
	require.NotEmpty(t, reporting.Buckets)
	last := reporting.Buckets[len(reporting.Buckets)-1]
	assert.InDelta(t, 4, last.Average, 0, "all four route servers report now")
	assert.False(t, last.HasMaximum, "devices-reporting carries no maximum")
	assert.Equal(t, 4, last.Whole)
	assert.Equal(t, 0, last.Missing)
}

// TestSampleHistoryHoldsALoneSample proves AC-16's fixture: cpe-fra-02 has one
// isolated bucket between two gap runs in its 24-hour CPU series.
func TestSampleHistoryHoldsALoneSample(t *testing.T) {
	first := newTestEstate(t)
	span := fleetui.TimeSpan{From: testStart.Add(-24 * time.Hour), To: testStart}

	series, err := first.DeviceSeries(t.Context(), deviceCpeFra02, fleetui.MetricCPU, span, fleetui.SeriesBucketsMax)
	require.NoError(t, err)
	require.NotEmpty(t, series.Buckets)

	lone := 0
	for i := 1; i+1 < len(series.Buckets); i++ {
		if !series.Buckets[i].Gap() && series.Buckets[i-1].Gap() && series.Buckets[i+1].Gap() {
			lone++
		}
	}
	assert.Equal(t, 1, lone, "expected one isolated sample between two gaps")
}

// TestSampleHistoryBusyOnceOnVersion139 proves AC-26's sample fixture: the
// first set query on version=1.3.9 refuses once with HistoryBusyRetryError{3},
// the second succeeds, and other sets succeed on the first query.
func TestSampleHistoryBusyOnceOnVersion139(t *testing.T) {
	source := newTestEstate(t)
	ctx := t.Context()
	span := fleetui.TimeSpan{From: testStart.Add(-time.Hour), To: testStart}

	_, err := source.SetSeries(ctx, fleetui.DeviceSet{Version: "1.3.9"}, fleetui.MetricDevicesReporting, span, 300)
	require.Error(t, err)
	assert.ErrorIs(t, err, fleetui.ErrHistoryBusy)
	var retryErr fleetui.HistoryBusyRetryError
	require.ErrorAs(t, err, &retryErr)
	assert.Equal(t, 3, retryErr.Seconds)
	assert.Contains(t, err.Error(), fleet.SampleHistoryBusyProblem)

	second, err := source.SetSeries(ctx, fleetui.DeviceSet{Version: "1.3.9"}, fleetui.MetricDevicesReporting, span, 300)
	require.NoError(t, err)
	assert.NotEmpty(t, second.Buckets)

	estateSeries, err := source.SetSeries(ctx, fleetui.DeviceSet{}, fleetui.MetricDevicesReporting, span, 300)
	require.NoError(t, err)
	assert.NotEmpty(t, estateSeries.Buckets)

	newestSeries, err := source.SetSeries(ctx, fleetui.DeviceSet{Version: "1.4.2"}, fleetui.MetricDevicesReporting, span, 300)
	require.NoError(t, err)
	assert.NotEmpty(t, newestSeries.Buckets)
}
