// VALIDATES: the bounds of the hub's metric history -- the memory of a query
// that answers few rows from many devices, the largest value a device can put
// into a set total, and the first slot a query range starts in.
// PREVENTS: a read-only account exhausting the hub's memory with one permitted
// query, one device failing every chart of a figure, and a healthy fleet shown
// as partial in the first period of a full-range chart.

package hub

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/fleet"
)

func oneFigureReport(figure string, value float64) *fleet.SampleReport {
	return &fleet.SampleReport{
		SchemaVersion: fleet.SampleSchemaVersion,
		Samples:       []fleet.SampleReading{{Figure: figure, Value: value}},
	}
}

// VALIDATES: a one-week query of one figure for 4,096 devices with one point
// each, which the row bound permits, allocates at most 32 MiB in all.
// PREVENTS: buffers sized by the native buckets of every device, which the row
// bound never judged. They took about 1.8 GB for the rows alone.
func TestSeriesOfManyDevicesAllocatesForItsRows(t *testing.T) {
	const allocatedMax = uint64(32 << 20)
	now := time.Date(2026, 12, 8, 12, 7, 30, 0, time.UTC)
	h := NewManagedHistoryStore(ManagedHistoryStoreConfig{
		Config: plugin.DefaultHubHistoryConfig(),
		Now:    func() time.Time { return now },
	})
	meta := make(map[string]HistoryDeviceMeta, plugin.ManagedClientsMax)
	for i := range plugin.ManagedClientsMax {
		name := fmt.Sprintf("edge-%04d", i)
		meta[name] = HistoryDeviceMeta{Name: name, Declared: true}
		require.NoError(t, h.Ingest(name, oneFigureReport(fleet.FigureCPUUsed, float64(i%100)), now))
	}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	rows, err := h.QuerySeries(allowAllFleetScope(), meta, HistorySeriesQuery{
		Figure: fleet.FigureCPUUsed,
		Points: 1,
	}, now)
	runtime.ReadMemStats(&after)
	require.NoError(t, err)
	require.Len(t, rows, plugin.ManagedClientsMax)
	for i := range rows {
		// The buckets of one device must not show through in the row of another.
		require.Equal(t, fmt.Sprintf("edge-%04d", i), rows[i].Device)
		require.NotNil(t, rows[i].Value)
		require.InDelta(t, float64(i%100), *rows[i].Value, 1e-9)
	}
	require.LessOrEqual(t, after.TotalAlloc-before.TotalAlloc, allocatedMax)
}

// VALIDATES: values that one device stored above the maximum of their figure
// are refused on load, with the device named, and a total of the fleet answers
// from the other devices and counts that device as missing.
// PREVENTS: a stored value turning a total infinite, which fails the whole
// answer, or being shown as a real measurement.
func TestStoredValueAboveMaximumLeavesTheFleetReadable(t *testing.T) {
	const hostile, healthy = "edge-hostile", "edge-healthy"
	now := time.Date(2026, 12, 8, 12, 7, 30, 0, time.UTC)
	store := storage.CreateMemory()

	series := make([]*historySeries, len(historyFigureSpecs))
	ser := &historySeries{}
	series[historyFigureIdx[fleet.FigureTrafficIn]] = ser
	slot15 := now.Unix() / (HistoryCoarseSlotMinutes * 60)
	// Each value is finite, and so is each bucket. Only their total is not.
	ser.coarse.push(slot15-2, 0, 1.7e308, HistoryCoarseMaxSlots)
	ser.coarse.push(slot15-1, 0, 1.7e308, HistoryCoarseMaxSlots)
	shard, err := encodeCoarseShard(hostile, series)
	require.NoError(t, err)
	shardKey := historyShardKey(hostile, historyShardNameCoarse)
	require.NoError(t, store.WriteKey(shardKey, shard))

	h := NewManagedHistoryStore(ManagedHistoryStoreConfig{
		Config: plugin.DefaultHubHistoryConfig(),
		Store:  store,
		Now:    func() time.Time { return now },
	})
	require.NoError(t, h.LoadFromStore())
	require.NoError(t, h.Ingest(healthy, oneFigureReport(fleet.FigureTrafficIn, 100), now))

	rows, err := h.QuerySeries(allowAllFleetScope(), map[string]HistoryDeviceMeta{
		hostile: {Declared: true},
		healthy: {Declared: true},
	}, HistorySeriesQuery{Figure: fleet.FigureTrafficIn, Reduce: true, Points: 1}, now)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, 1, rows[0].Contributors)
	require.Equal(t, 1, rows[0].Missing)
	require.InDelta(t, 100.0, rows[0].Sum, 1e-9)

	corrupt := h.HealthSnapshot(now).CorruptRecords
	require.Len(t, corrupt, 1)
	require.Equal(t, hostile, corrupt[0].Name)
	require.Equal(t, shardKey, corrupt[0].Key)
	require.Contains(t, corrupt[0].Error, fleet.FigureTrafficIn)
	require.Contains(t, corrupt[0].Error, "exceeds maximum")
}

// VALIDATES: a full-range query of devices that reported for longer than the
// retention starts in a slot the store still holds, so no device is part or
// missing in any period, over the longest and the shortest retention, for a set
// and for one device. A device that was silent there is still marked.
// PREVENTS: the range starting at now minus the retention, inside the slot that
// every reporting device has just evicted.
func TestFullRangeStartsInTheOldestHeldSlot(t *testing.T) {
	// 12:07:30 is early in its 15-minute slot, so the evicted slot would leave
	// 8 minutes without samples. One missed sampling slot is forgiven, so a time
	// late in the slot would hide the defect.
	now := time.Date(2026, 12, 8, 12, 7, 30, 0, time.UTC)
	for _, days := range []int{fleet.MinHistoryRetentionDays, fleet.MaxHistoryRetentionDays} {
		t.Run(fmt.Sprintf("%d days", days), func(t *testing.T) {
			retention := time.Duration(days) * 24 * time.Hour
			cfg := plugin.DefaultHubHistoryConfig()
			cfg.RetentionDays = days
			h := NewManagedHistoryStore(ManagedHistoryStoreConfig{Config: cfg, Now: func() time.Time { return now }})
			steady := []string{"steady-1", "steady-2"}
			const late = "late"
			lateFrom := now.Add(-retention).Add(2 * time.Hour)
			for at := now.Add(-retention).Add(-time.Hour); !at.After(now); at = at.Add(time.Minute) {
				for _, name := range steady {
					require.NoError(t, h.Ingest(name, oneFigureReport(fleet.FigureTrafficIn, 100), at))
				}
				if !at.Before(lateFrom) {
					require.NoError(t, h.Ingest(late, oneFigureReport(fleet.FigureTrafficIn, 100), at))
				}
			}
			meta := map[string]HistoryDeviceMeta{
				steady[0]: {Declared: true}, steady[1]: {Declared: true}, late: {Declared: true},
			}
			oldestHeld := time.Date(2026, 12, 8, 12, 15, 0, 0, time.UTC).Add(-retention)
			query := HistorySeriesQuery{
				Figure: fleet.FigureTrafficIn,
				From:   now.Add(-retention),
				Until:  now,
				Reduce: true,
				Points: 300,
			}

			rows, err := h.QuerySeries(allowDevicesFleetScope(steady...), meta, query, now)
			require.NoError(t, err)
			require.NotEmpty(t, rows)
			require.Equal(t, oldestHeld, rows[0].Start)
			for i := range rows {
				require.Equal(t, 0, rows[i].Missing, "missing in %s", rows[i].Start)
				require.Equal(t, 0, *rows[i].PartPeriod, "part in %s", rows[i].Start)
				require.Equal(t, len(steady), *rows[i].WholePeriod, "whole in %s", rows[i].Start)
			}

			withLate, err := h.QuerySeries(allowAllFleetScope(), meta, query, now)
			require.NoError(t, err)
			require.NotEmpty(t, withLate)
			require.Equal(t, len(steady), withLate[0].Contributors)
			require.Equal(t, 1, withLate[0].Missing)

			query.Device = steady[0]
			query.Reduce = false
			query.Points = 0
			alone, err := h.QuerySeries(allowAllFleetScope(), meta, query, now)
			require.NoError(t, err)
			require.NotEmpty(t, alone)
			require.Equal(t, oldestHeld, alone[0].Start)
			for i := range alone {
				require.False(t, alone[i].Gap, "gap in %s", alone[i].Start)
			}
		})
	}
}

// VALIDATES: with an interval of one hour, a full-range set query starts at the
// first sampling slot that is held whole, so steady devices are never missing.
// PREVENTS: a first period cut inside an hour whose only sample is evicted.
func TestFullRangeStartsAtAWholeHourlySlot(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 20, 0, 0, time.UTC)
	retention := fleet.MaxHistoryRetentionDays * 24 * time.Hour
	cfg := plugin.DefaultHubHistoryConfig()
	cfg.IntervalSeconds = 3600
	h := NewManagedHistoryStore(ManagedHistoryStoreConfig{Config: cfg, Now: func() time.Time { return now }})
	meta := map[string]HistoryDeviceMeta{"a": {Declared: true}, "b": {Declared: true}}
	for hour := now.Add(-retention).Add(-2 * time.Hour).Truncate(time.Hour); hour.Before(now); hour = hour.Add(time.Hour) {
		require.NoError(t, h.Ingest("a", oneFigureReport(fleet.FigureTrafficIn, 100), hour.Add(5*time.Minute)))
		require.NoError(t, h.Ingest("b", oneFigureReport(fleet.FigureTrafficIn, 100), hour.Add(10*time.Minute)))
	}

	rows, err := h.QuerySeries(allowAllFleetScope(), meta, HistorySeriesQuery{
		Figure: fleet.FigureTrafficIn,
		Reduce: true,
		Points: 300,
	}, now)
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	require.Equal(t, time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC), rows[0].Start)
	for i := range rows {
		require.Equal(t, 0, rows[i].Missing, "missing in %s", rows[i].Start)
		require.Equal(t, 0, *rows[i].PartPeriod, "part in %s", rows[i].Start)
	}
}
