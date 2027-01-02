// Design: docs/architecture/fleet-interface.md -- unit tests for the hub change collector, shown-critical transitions, and sealed cursors
// Related: managed_changes.go -- ManagedChangeCollector, 256-entry ring, dropped watermarks, AES-GCM cursor

package hub

import (
	"net/netip"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/fleet"
)

func TestEveryChangeMarksItsDevice(t *testing.T) {
	t.Parallel()

	t.Run("idle collector drops marks until started", func(t *testing.T) {
		t.Parallel()
		collector := NewManagedChangeCollector(ManagedChangeCollectorConfig{
			CoalesceEvery: time.Hour,
		})
		defer collector.Stop()

		assert.False(t, collector.IsStarted())
		collector.MarkDevice(ChangeDeviceChanged, "edge-01")
		collector.RecordAlarmChange(ManagedAlarmChange{
			Device:        "edge-01",
			Opened:        true,
			ShownCritical: []AlarmOccurrence{{ID: "alm-1", Kind: AlarmKindDeviceOffline, Severity: AlarmSeverityCritical, Scope: AlarmScopeDevice, Device: "edge-01", Summary: "offline"}},
			At:            time.Now(),
		})
		assert.False(t, collector.IsStarted())

		sub, err := collector.Subscribe()
		require.NoError(t, err)
		defer sub.Close()
		assert.True(t, collector.IsStarted())

		collector.FlushNow()
		select {
		case ev := <-sub.Events():
			require.Failf(t, "unexpected event buffered while idle", "%+v", ev)
		default:
		}
	})

	t.Run("4096 device bound promotes to AllDevices and coalesces into one event", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
		collector := NewManagedChangeCollector(ManagedChangeCollectorConfig{
			Now:           func() time.Time { return now },
			CoalesceEvery: time.Hour,
		})
		defer collector.Stop()

		sub, err := collector.Subscribe()
		require.NoError(t, err)
		defer sub.Close()

		for i := range ChangeDevicesPerKindMax {
			collector.MarkDevice(ChangeDeviceChanged, "dev-"+strconv.Itoa(i))
		}
		collector.FlushNow()

		ev := <-sub.Events()
		assert.Equal(t, ChangeDeviceChanged, ev.Kind)
		assert.False(t, ev.AllDevices)
		assert.Len(t, ev.Devices, ChangeDevicesPerKindMax)

		select {
		case extra := <-sub.Events():
			require.Failf(t, "expected single coalesced event", "%+v", extra)
		default:
		}

		for i := range ChangeDevicesPerKindMax + 1 {
			collector.MarkDevice(ChangeDeviceChanged, "dev-"+strconv.Itoa(i))
		}
		collector.FlushNow()

		overflowEv := <-sub.Events()
		assert.Equal(t, ChangeDeviceChanged, overflowEv.Kind)
		assert.True(t, overflowEv.AllDevices)
		assert.Empty(t, overflowEv.Devices)
	})

	t.Run("every hub source marks its kind and device", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
		srv, _ := newPushTestServer(t, sim.NewFakeClock(now), []string{"edge-01"}, nil)
		defer srv.Stop()

		sub, err := srv.Changes().Subscribe()
		require.NoError(t, err)
		defer sub.Close()

		_, err = srv.admitOnListenerLocked("edge-01", netip.MustParseAddr("127.0.0.1"), nil, nil, testClientSecret)
		require.NoError(t, err)
		srv.Changes().MarkDevice(ChangeDeviceChanged, "edge-01")
		srv.Changes().FlushNow()
		ev := <-sub.Events()
		assert.Equal(t, ChangeDeviceChanged, ev.Kind)
		assert.Equal(t, []string{"edge-01"}, ev.Devices)

		srv.Alarms().OnConfigState("edge-01", true, "local diff", false, "")
		srv.Changes().FlushNow()
		ev = <-sub.Events()
		assert.Equal(t, ChangeAlarmOpened, ev.Kind)
		assert.Equal(t, []string{"edge-01"}, ev.Devices)

		srv.Alarms().OnConfigState("edge-01", false, "", false, "")
		srv.Changes().FlushNow()
		ev = <-sub.Events()
		assert.Equal(t, ChangeAlarmCleared, ev.Kind)
		assert.Equal(t, []string{"edge-01"}, ev.Devices)

		srv.Alarms().mu.Lock()
		srv.Alarms().openHubOccurrenceLocked(alarmKey{kind: AlarmKindHistoryFull, subject: "cap"}, AlarmSeverityCritical, "hub history full", "", now)
		srv.Alarms().mu.Unlock()
		srv.Changes().FlushNow()
		ev = <-sub.Events()
		assert.Equal(t, ChangeAlarmOpened, ev.Kind)
		assert.True(t, ev.HubScope)

		task, err := srv.Tasks().StartOperatorTask(FleetTaskStartSpec{
			Kind:    TaskKindDiagnosticRun,
			Actor:   "alice",
			Summary: "Version",
			Targets: []FleetTaskTargetInput{{Device: "edge-01", State: TaskTargetRunning}},
		})
		require.NoError(t, err)
		srv.Changes().FlushNow()
		ev = <-sub.Events()
		assert.Equal(t, ChangeTaskCreated, ev.Kind)
		assert.Equal(t, []string{"edge-01"}, ev.Devices)

		require.NoError(t, srv.Tasks().UpdateTarget(task.ID, "edge-01", FleetTaskTargetUpdate{
			State:     TaskTargetSucceeded,
			HasAnswer: true,
			Answer:    "ok",
		}))
		srv.Changes().FlushNow()
		var kinds []ManagedChangeKind
		for range 2 {
			nextEv := <-sub.Events()
			kinds = append(kinds, nextEv.Kind)
		}
		assert.Contains(t, kinds, ChangeTaskProgressed)
		assert.Contains(t, kinds, ChangeTaskEnded)

		read, err := srv.Changes().ReadNotifications("", NotificationFilter{Account: "alice", AllowAlarm: true, AllowTask: true})
		require.NoError(t, err)
		assert.Empty(t, read.Transitions)

		srv.Changes().MarkDevices(ChangeRegistryChanged, []string{"edge-02"}, "")
		srv.Changes().FlushNow()
		ev = <-sub.Events()
		assert.Equal(t, ChangeRegistryChanged, ev.Kind)
		assert.Equal(t, []string{"edge-02"}, ev.Devices)
	})
}

func TestShownTransitionsMatchTheQuery(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 30, 12, 0, 0, 0, time.UTC)
	collector := NewManagedChangeCollector(ManagedChangeCollectorConfig{
		Now:           func() time.Time { return now },
		CoalesceEvery: time.Hour,
	})
	defer collector.Stop()

	require.NoError(t, collector.EnsureStarted())

	store := NewManagedAlarmStore(ManagedAlarmStoreConfig{
		Now:           func() time.Time { return now },
		OnChange:      collector.RecordAlarmChange,
		ChangesActive: collector.IsStarted,
	})
	store.SyncDeclarations(map[string]bool{"edge-01": true})

	initialRead, err := collector.ReadNotifications("", NotificationFilter{Account: "alice", AllowAlarm: true})
	require.NoError(t, err)
	cursor := initialRead.NextCursor

	// 1. Critical alarm opens unhidden -> transition emitted.
	now = now.Add(time.Minute)
	store.OnHealthReport("edge-01", ManagedHealthSnapshot{
		ReceivedAt: now,
		Report: fleet.HealthReport{
			Components: []fleet.HealthComponent{{Name: "bgp", Status: fleet.HealthStatusDown, Reason: "session down"}},
		},
	})
	r1, err := collector.ReadNotifications(cursor, NotificationFilter{
		Account:     "alice",
		AllowAlarm:  true,
		AllowDevice: func(d string) bool { return d == "edge-01" },
	})
	require.NoError(t, err)
	require.Len(t, r1.Transitions, 1)
	assert.Equal(t, AlarmKindComponentDown, r1.Transitions[0].AlarmKind)
	cursor = r1.NextCursor

	// 2. Warning alarm opens -> NO critical alarm transition.
	now = now.Add(time.Minute)
	store.OnConfigState("edge-01", true, "edited", false, "")
	rWarn, err := collector.ReadNotifications(cursor, NotificationFilter{
		Account:     "alice",
		AllowAlarm:  true,
		AllowDevice: func(d string) bool { return d == "edge-01" },
	})
	require.NoError(t, err)
	assert.Empty(t, rWarn.Transitions)
	cursor = rWarn.NextCursor

	// Clear component-down before taking offline.
	now = now.Add(time.Minute)
	store.OnHealthReport("edge-01", ManagedHealthSnapshot{
		ReceivedAt: now,
		Report: fleet.HealthReport{
			Components: []fleet.HealthComponent{{Name: "bgp", Status: fleet.HealthStatusHealthy}},
		},
	})
	rClear, err := collector.ReadNotifications(cursor, NotificationFilter{
		Account:     "alice",
		AllowAlarm:  true,
		AllowDevice: func(d string) bool { return d == "edge-01" },
	})
	require.NoError(t, err)
	assert.Empty(t, rClear.Transitions)
	cursor = rClear.NextCursor

	// 3. Offline cause opens -> emits offline transition.
	now = now.Add(time.Minute)
	store.OnDeviceDisconnected("edge-01", now)
	now = now.Add(6 * time.Minute)
	store.Tick(now)

	rOffline, err := collector.ReadNotifications(cursor, NotificationFilter{
		Account:     "alice",
		AllowAlarm:  true,
		AllowDevice: func(d string) bool { return d == "edge-01" },
	})
	require.NoError(t, err)
	require.Len(t, rOffline.Transitions, 1)
	assert.Equal(t, AlarmKindDeviceOffline, rOffline.Transitions[0].AlarmKind)
	cursor = rOffline.NextCursor

	// 4. Component-down opens AND clears while offline -> hidden behind offline -> NO transition (AC-12).
	now = now.Add(time.Minute)
	store.OnHealthReport("edge-01", ManagedHealthSnapshot{
		ReceivedAt: now,
		Report: fleet.HealthReport{
			Components: []fleet.HealthComponent{{Name: "ospf", Status: fleet.HealthStatusDown, Reason: "ospf down"}},
		},
	})
	now = now.Add(time.Minute)
	store.OnHealthReport("edge-01", ManagedHealthSnapshot{
		ReceivedAt: now,
		Report: fleet.HealthReport{
			Components: []fleet.HealthComponent{{Name: "ospf", Status: fleet.HealthStatusHealthy}},
		},
	})
	rHiddenTransient, err := collector.ReadNotifications(cursor, NotificationFilter{
		Account:     "alice",
		AllowAlarm:  true,
		AllowDevice: func(d string) bool { return d == "edge-01" },
	})
	require.NoError(t, err)
	assert.Empty(t, rHiddenTransient.Transitions)
	cursor = rHiddenTransient.NextCursor

	// 5. Component-down opens while offline (stays hidden) -> QueryOpen shows it hidden -> no transition;
	// then offline clears -> reveals component-down -> emits shown critical transition (AC-11 / C-1).
	now = now.Add(time.Minute)
	store.OnHealthReport("edge-01", ManagedHealthSnapshot{
		ReceivedAt: now,
		Report: fleet.HealthReport{
			Components: []fleet.HealthComponent{{Name: "bgp", Status: fleet.HealthStatusDown, Reason: "bgp still down"}},
		},
	})
	page, err := store.QueryOpen(allowAllFleetScope(), AlarmListQuery{Device: "edge-01"})
	require.NoError(t, err)
	assert.Equal(t, 1, page.Counts.Hidden)

	rWhileHidden, err := collector.ReadNotifications(cursor, NotificationFilter{
		Account:     "alice",
		AllowAlarm:  true,
		AllowDevice: func(d string) bool { return d == "edge-01" },
	})
	require.NoError(t, err)
	assert.Empty(t, rWhileHidden.Transitions)
	cursor = rWhileHidden.NextCursor

	now = now.Add(time.Minute)
	store.OnDeviceConnected("edge-01", now)

	rRevealed, err := collector.ReadNotifications(cursor, NotificationFilter{
		Account:     "alice",
		AllowAlarm:  true,
		AllowDevice: func(d string) bool { return d == "edge-01" },
	})
	require.NoError(t, err)
	require.Len(t, rRevealed.Transitions, 1)
	assert.Equal(t, AlarmKindComponentDown, rRevealed.Transitions[0].AlarmKind)
	assert.Equal(t, "bgp still down", rRevealed.Transitions[0].Detail)
	cursor = rRevealed.NextCursor

	// 6. Hub-scoped critical alarm opens -> HubScope transition reaches only AllowHub viewers.
	now = now.Add(time.Minute)
	store.mu.Lock()
	store.openHubOccurrenceLocked(alarmKey{kind: AlarmKindHistoryFull, subject: "cap"}, AlarmSeverityCritical, "hub full", "", now)
	store.mu.Unlock()

	rNoHub, err := collector.ReadNotifications(cursor, NotificationFilter{
		Account:     "alice",
		AllowAlarm:  true,
		AllowHub:    false,
		AllowDevice: func(string) bool { return true },
	})
	require.NoError(t, err)
	assert.Empty(t, rNoHub.Transitions)

	rHub, err := collector.ReadNotifications(cursor, NotificationFilter{
		Account:     "admin",
		AllowAlarm:  true,
		AllowHub:    true,
		AllowDevice: func(string) bool { return true },
	})
	require.NoError(t, err)
	require.Len(t, rHub.Transitions, 1)
	assert.True(t, rHub.Transitions[0].HubScope)
}

func TestCursorTellsTheBrowserNothing(t *testing.T) {
	t.Parallel()

	collector := NewManagedChangeCollector(ManagedChangeCollectorConfig{CoalesceEvery: time.Hour})
	defer collector.Stop()
	otherCollector := NewManagedChangeCollector(ManagedChangeCollectorConfig{CoalesceEvery: time.Hour})
	defer otherCollector.Stop()

	require.NoError(t, collector.EnsureStarted())

	c1 := collector.SealCursor(42)
	c2 := collector.SealCursor(42)
	assert.NotEqual(t, c1, c2)
	assert.Len(t, c2, len(c1))

	tampered := []byte(c1)
	if tampered[len(tampered)-1] == 'A' {
		tampered[len(tampered)-1] = 'B'
	} else {
		tampered[len(tampered)-1] = 'A'
	}
	readTampered, err := collector.ReadNotifications(string(tampered), NotificationFilter{AllowAlarm: true})
	require.NoError(t, err)
	assert.True(t, readTampered.Missed)

	otherCursor := otherCollector.SealCursor(1)
	readOther, err := collector.ReadNotifications(otherCursor, NotificationFilter{AllowAlarm: true})
	require.NoError(t, err)
	assert.True(t, readOther.Missed)

	initRead, err := collector.ReadNotifications("", NotificationFilter{AllowAlarm: true})
	require.NoError(t, err)
	startCursor := initRead.NextCursor

	// Push 300 transitions for a forbidden device only -> allowed reader sees missed == false.
	for i := range ChangeKeptTransitionsMax + 44 {
		collector.RecordAlarmChange(ManagedAlarmChange{
			Device: "forbidden-dev",
			Opened: true,
			ShownCritical: []AlarmOccurrence{{
				ID:       "alm-" + strconv.Itoa(i),
				Kind:     AlarmKindDeviceOffline,
				Severity: AlarmSeverityCritical,
				Scope:    AlarmScopeDevice,
				Device:   "forbidden-dev",
				Summary:  "offline",
			}},
			At: time.Now(),
		})
	}
	readHiddenDrop, err := collector.ReadNotifications(startCursor, NotificationFilter{
		AllowAlarm:  true,
		AllowDevice: func(d string) bool { return d == "allowed-dev" },
	})
	require.NoError(t, err)
	assert.False(t, readHiddenDrop.Missed, "dropping forbidden-device transitions alone must not report missed")
	assert.Empty(t, readHiddenDrop.Transitions)

	// Verify ToastIDs have zero monotonic order across consecutive transitions.
	readForbidden, err := collector.ReadNotifications(startCursor, NotificationFilter{
		AllowAlarm:  true,
		AllowDevice: func(string) bool { return true },
	})
	require.NoError(t, err)
	assert.True(t, readForbidden.Missed)
	orderedCount := 0
	for i := 1; i < len(readForbidden.Transitions); i++ {
		if readForbidden.Transitions[i-1].ToastID < readForbidden.Transitions[i].ToastID {
			orderedCount++
		}
	}
	assert.Less(t, orderedCount, len(readForbidden.Transitions)-1, "random ToastIDs must not sort by sequence")

	// Dropping a readable device transition reports missed == true for an authorized viewer.
	midCursor := readHiddenDrop.NextCursor
	collector.RecordAlarmChange(ManagedAlarmChange{
		Device: "allowed-dev",
		Opened: true,
		ShownCritical: []AlarmOccurrence{{
			ID:       "alm-allowed-early",
			Kind:     AlarmKindDeviceOffline,
			Severity: AlarmSeverityCritical,
			Scope:    AlarmScopeDevice,
			Device:   "allowed-dev",
			Summary:  "offline",
		}},
		At: time.Now(),
	})
	for i := range ChangeKeptTransitionsMax {
		collector.RecordAlarmChange(ManagedAlarmChange{
			Device: "forbidden-dev",
			Opened: true,
			ShownCritical: []AlarmOccurrence{{
				ID:       "alm-fill-" + strconv.Itoa(i),
				Kind:     AlarmKindDeviceOffline,
				Severity: AlarmSeverityCritical,
				Scope:    AlarmScopeDevice,
				Device:   "forbidden-dev",
				Summary:  "offline",
			}},
			At: time.Now(),
		})
	}
	readVisibleDrop, err := collector.ReadNotifications(midCursor, NotificationFilter{
		AllowAlarm:  true,
		AllowDevice: func(d string) bool { return d == "allowed-dev" },
	})
	require.NoError(t, err)
	assert.True(t, readVisibleDrop.Missed)
}

// VALIDATES: concurrent FlushNow, slow-subscriber eviction, Close, and Stop
// serialize subscriber channel sends and closes so no goroutine panics sending
// on a closed subscriber channel.
// PREVENTS: send-on-closed-channel panic when SSE clients disconnect or overflow
// during a flush or server shutdown.
func TestManagedChangeCollectorConcurrentFlushAndUnsubscribeDoesNotPanic(t *testing.T) {
	t.Parallel()

	for range 32 {
		collector := NewManagedChangeCollector(ManagedChangeCollectorConfig{CoalesceEvery: time.Hour})
		require.NoError(t, collector.EnsureStarted())

		const workers = 6
		var wg sync.WaitGroup
		start := make(chan struct{})

		for range workers {
			wg.Go(func() {
				<-start
				for j := range 100 {
					collector.MarkDevice(ChangeDeviceChanged, "edge-01")
					collector.FlushNow()
					if j%5 == 0 {
						sub, err := collector.Subscribe()
						if err == nil {
							go sub.Close()
						}
					}
				}
			})
		}

		slow, err := collector.Subscribe()
		require.NoError(t, err)
		close(start)

		// Fill slow without draining so FlushNow overflows and drops it while workers flush/close.
		for range ChangeSubscriberBuffer + 8 {
			collector.MarkDevice(ChangeDeviceChanged, "edge-01")
			collector.FlushNow()
		}

		collector.Stop()
		slow.Close()
		wg.Wait()
	}
}
