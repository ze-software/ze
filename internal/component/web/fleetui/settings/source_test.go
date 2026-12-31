// Design: docs/architecture/fleet-interface.md -- unit tests for live hub SettingsPart

package settings

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	_ "github.com/ze-software/ze/internal/component/web/fleetui/yang"
)

type stubSettingsViewer struct {
	tree *zeconfig.Tree
}

func (s stubSettingsViewer) AcceptedConfig() *zeconfig.Tree { return s.tree }

func TestPartsRefuseARequestWithoutAViewer(t *testing.T) {
	t.Parallel()

	_, err := New().Settings(context.Background())
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
}

func TestSettingsPartReadsRunningConfig(t *testing.T) {
	t.Parallel()

	// Nil config refuses with operator error.
	_, err := settingsFor(stubSettingsViewer{})
	require.Error(t, err)

	// Empty tree without bus.hub leaves every setting unreported rather than 0.
	unreported, err := settingsFor(stubSettingsViewer{tree: zeconfig.NewTree()})
	require.NoError(t, err)
	_, hasStreams := unreported.EventStreamsMax.Value()
	_, hasTasks := unreported.FinishedTasksKept.Value()
	assert.False(t, hasStreams)
	assert.False(t, hasTasks)

	// Minimal bus.hub container yields defaults including live-streams = 64 and max-finished = 200.
	defTree := zeconfig.NewTree()
	defBus := zeconfig.NewTree()
	defBus.SetContainer("hub", zeconfig.NewTree())
	defTree.SetContainer("bus", defBus)
	defGot, err := settingsFor(stubSettingsViewer{tree: defTree})
	require.NoError(t, err)
	assert.Equal(t, fleetui.EventSubscriptionsMax, requireGiven(t, defGot.EventStreamsMax))
	assert.Equal(t, 200, requireGiven(t, defGot.FinishedTasksKept))

	// Explicit values override defaults.
	tree := zeconfig.NewTree()
	bus := zeconfig.NewTree()
	hub := zeconfig.NewTree()
	hub.Set("live-streams", "12")
	tasks := zeconfig.NewTree()
	tasks.Set("max-finished", "50")
	hub.SetContainer("tasks", tasks)
	alarms := zeconfig.NewTree()
	alarms.Set("offline-delay", "45")
	alarms.Set("resource-cpu-percent", "91")
	alarms.Set("resource-memory-percent", "88")
	alarms.Set("resource-storage-percent", "95")
	alarms.Set("resource-duration", "90")
	hub.SetContainer("alarms", alarms)
	bus.SetContainer("hub", hub)
	tree.SetContainer("bus", bus)

	got, err := settingsFor(stubSettingsViewer{tree: tree})
	require.NoError(t, err)
	assert.Equal(t, 45*time.Second, requireGiven(t, got.OfflineAlarmDelay))
	assert.Equal(t, float64(91), requireGiven(t, got.CPUAlarmPercent))
	assert.Equal(t, float64(88), requireGiven(t, got.MemoryAlarmPercent))
	assert.Equal(t, float64(95), requireGiven(t, got.StorageAlarmPercent))
	assert.Equal(t, 90*time.Second, requireGiven(t, got.ResourceAlarmDelay))
	assert.Equal(t, 50, requireGiven(t, got.FinishedTasksKept))
	assert.Equal(t, 12, requireGiven(t, got.EventStreamsMax))

	// LiveStreamsMax bounds.
	hub.Set("live-streams", "0")
	assert.Equal(t, 0, LiveStreamsMax(tree))
	hub.Set("live-streams", "99")
	assert.Equal(t, fleetui.EventSubscriptionsMax, LiveStreamsMax(tree))
}

func requireGiven[T any](t *testing.T, f fleetui.Fact[T]) T {
	t.Helper()
	val, given := f.Value()
	require.True(t, given)
	return val
}
