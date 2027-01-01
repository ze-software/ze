//go:build fleetperf

// Fleet history set-query cost and lock-contention perf test (spec-fleet-ui-3 AC-14, WP 5).
//
// Tier: evidence/release, NOT ze-precommit-verify. It populates 4,096 declared
// devices (4 labels each) with one full week of 1-minute metric history, measures
// single-query lock holds, snapshot copy hold, and heap allocation per query,
// then runs two estate queries continuously alongside sample reports across all
// 4,096 devices through ManagedServer.recordSampleReport and asserts the limits
// of "Bounds and identity" and the 50 queries/minute throughput floor. The 10 ms
// limit on one hold is for a query that runs alone. The longest hold with two
// running is logged and has no limit of its own: the wait of an arriving sample
// bounds that case. The figures are wall-clock time, so a busy machine misses
// them: run it on a quiet one. Run:
//
//	go test -tags 'ze_core fleetperf' ./internal/component/managed/hub/ -run TestFleetHistorySetQueryCost -v
//	./le test integration stress-fleet
package hub

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func recordMaxDuration(dst *atomic.Int64, d time.Duration) {
	v := int64(d)
	for {
		cur := dst.Load()
		if v <= cur {
			return
		}
		if dst.CompareAndSwap(cur, v) {
			return
		}
	}
}

// TestFleetHistorySetQueryCost measures single-query cost and concurrent
// query+ingest contention on a 4,096-device hub with one full week of history.
//
// VALIDATES: spec-fleet-ui-3 AC-14 and "Bounds and identity" -- store lock
// total <= 1s, store lock slice <= 10ms, server lock snapshot copy <= 20ms,
// sample wait for store <= 50ms, server lock probe wait <= 50ms, allocation per
// query <= 8 MiB, and >= 50 set queries/minute across 2 accounts.
// PREVENTS: hub lock stalls or excessive heap allocation on estate/set charts.
func TestFleetHistorySetQueryCost(t *testing.T) {
	const (
		perfDevices          = 4096
		maxSingleTotalHold   = time.Second
		maxSliceHold         = 10 * time.Millisecond
		maxMetaCopyHold      = 20 * time.Millisecond
		maxSampleStoreWait   = 50 * time.Millisecond
		maxServerLockWait    = 50 * time.Millisecond
		maxAllocPerQuery     = uint64(8 << 20)
		minQueriesPerMinute  = 50.0
		concurrentLoadWindow = 6 * time.Second
	)

	tNow := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	clk := newReportTestClock(tNow)

	clients := make(map[string]string, perfDevices)
	labels := make(map[string]map[string]string, perfDevices)
	names := make([]string, perfDevices)
	for i := range perfDevices {
		name := fmt.Sprintf("edge-%04d", i)
		names[i] = name
		clients[name] = testClientSecret
		labels[name] = map[string]string{
			"site":   fmt.Sprintf("site-%02d", i%32),
			"role":   fmt.Sprintf("role-%d", i%4),
			"tier":   fmt.Sprintf("tier-%d", i%3),
			"region": fmt.Sprintf("reg-%d", i%6),
		}
	}

	cfg := plugin.DefaultHubHistoryConfig()
	cfg.IntervalSeconds = 60
	cfg.RetentionDays = fleet.MaxHistoryRetentionDays
	cfg.HubBudgetBytes = 1 << 30
	cfg.DeviceBudgetBytes = 1 << 20

	srv, _ := startHistoryTestServer(t, storage.CreateMemory(), clk, cfg, clients, labels)
	publishManagedDoctor(srv)
	t.Cleanup(func() { withdrawManagedDoctor(srv) })

	conns := make([]*rpc.MuxConn, perfDevices)
	srv.mu.Lock()
	for i, name := range names {
		mc := new(rpc.MuxConn)
		conns[i] = mc
		dev := srv.devices[name]
		if dev != nil {
			dev.conn = mc
			dev.Inventory = &ManagedInventorySnapshot{
				Report: fleet.InventoryReport{SoftwareVersion: "1.4.0"},
			}
		}
	}
	srv.mu.Unlock()
	t.Cleanup(func() {
		srv.mu.Lock()
		for _, name := range names {
			if dev := srv.devices[name]; dev != nil {
				dev.conn = nil
			}
		}
		srv.mu.Unlock()
	})

	figIdx, ok := historyFigureIdx[fleet.FigureTrafficIn]
	require.True(t, ok)

	minEnd := tNow.Unix() / 60
	minStart := minEnd - int64(fleet.MaxHistoryRetentionDays)*24*60
	fineStartMin := minEnd - int64(HistoryFineHorizonMinutes)
	lastMin := minEnd - 1
	lastUnix := lastMin * 60

	srv.history.mu.Lock()
	for devIdx, name := range names {
		dev := srv.history.ensureDeviceLocked(name)
		ser := &historySeries{}
		dev.series[figIdx] = ser
		var addedRaw int64 = 32
		var lastVal float64
		for m := minStart; m < minEnd; m++ {
			val := 100.0 + float64(devIdx%50) + float64(m%7)
			lastVal = val
			slot15 := floorDivInt64(m, HistoryCoarseSlotMinutes)
			minOff := int(m - slot15*HistoryCoarseSlotMinutes)
			addedRaw += int64(ser.coarse.push(slot15, minOff, val, HistoryCoarseMaxSlots))
			if m >= fineStartMin {
				if ser.fine.push(m, val, HistoryFineHorizonMinutes) {
					addedRaw += 26
				}
			}
		}
		dev.latest = historyLatest{
			hasReport:        true,
			receivedAt:       time.Unix(lastUnix, 0).UTC(),
			lastAcceptedUnix: lastUnix,
			lastAcceptedSlot: lastMin,
			lastIntervalSec:  60,
			values:           map[string]float64{fleet.FigureTrafficIn: lastVal},
		}
		dev.mutationSeq = 1
		dev.dirty = true
		dev.unflushedRawDelta = addedRaw
		srv.history.refreshLatestChargeLocked(dev)
		srv.history.totalAccountedBytes += srv.history.deviceAccountedBytesLocked(dev)
	}
	srv.history.mu.Unlock()

	declTrue := true
	q := HistorySeriesQuery{
		Declared: &declTrue,
		Figure:   fleet.FigureTrafficIn,
		From:     tNow.Add(-7 * 24 * time.Hour),
		Until:    tNow,
		Reduce:   true,
		Points:   300,
	}

	// Phase A.1: metadata snapshot server-lock hold.
	var metaCopyHoldMax time.Duration
	for range 5 {
		start := time.Now()
		snap := srv.historyDeviceMetaSnapshot()
		d := time.Since(start)
		require.Len(t, snap, perfDevices)
		if d > metaCopyHoldMax {
			metaCopyHoldMax = d
		}
	}

	// Warm up one estate query cleanly.
	warmRows, err := ManagedHistorySeries(t.Context(), userScope("acct-warm"), q)
	require.NoError(t, err)
	require.NotEmpty(t, warmRows)
	require.LessOrEqual(t, len(warmRows), 300)
	require.Equal(t, perfDevices, warmRows[0].Contributors)

	// Phase A.2: single-query store-lock hold bounds.
	var singleTotalNS atomic.Int64
	var singleMaxNS atomic.Int64
	srv.history.mu.Lock()
	srv.history.onQueryLockHold = func(_ string, d time.Duration) {
		singleTotalNS.Add(int64(d))
		recordMaxDuration(&singleMaxNS, d)
	}
	srv.history.mu.Unlock()

	singleRows, err := ManagedHistorySeries(t.Context(), userScope("acct-single"), q)
	require.NoError(t, err)
	require.Len(t, singleRows, len(warmRows))

	srv.history.mu.Lock()
	srv.history.onQueryLockHold = nil
	srv.history.mu.Unlock()

	singleTotalHold := time.Duration(singleTotalNS.Load())
	singleLongestHold := time.Duration(singleMaxNS.Load())

	// Phase A.3: heap allocations per query.
	const allocRuns = 5
	runtime.GC()
	var m1, m2 runtime.MemStats
	runtime.ReadMemStats(&m1)
	for i := range allocRuns {
		rows, qErr := ManagedHistorySeries(t.Context(), userScope(fmt.Sprintf("acct-mem-%d", i)), q)
		require.NoError(t, qErr)
		require.Len(t, rows, len(warmRows))
	}
	runtime.ReadMemStats(&m2)
	allocPerQuery := (m2.TotalAlloc - m1.TotalAlloc) / allocRuns

	// Phase B: concurrent 2-account set queries, 4,096-device sample arrivals, and server-lock probe.
	var concurrentMaxHoldNS atomic.Int64
	var concurrentMaxMu sync.Mutex
	concurrentMaxSite := "none"
	var ingestMaxWaitNS atomic.Int64
	srv.history.mu.Lock()
	srv.history.onQueryLockHold = func(site string, d time.Duration) {
		v := int64(d)
		if v <= concurrentMaxHoldNS.Load() {
			return
		}
		concurrentMaxMu.Lock()
		if v > concurrentMaxHoldNS.Load() {
			concurrentMaxHoldNS.Store(v)
			concurrentMaxSite = site
		}
		concurrentMaxMu.Unlock()
	}
	srv.history.onIngestLockWait = func(d time.Duration) {
		recordMaxDuration(&ingestMaxWaitNS, d)
	}
	srv.history.mu.Unlock()
	t.Cleanup(func() {
		srv.history.mu.Lock()
		srv.history.onQueryLockHold = nil
		srv.history.onIngestLockWait = nil
		srv.history.mu.Unlock()
	})

	var stopWork atomic.Bool
	var completedQueries atomic.Int64
	var samplesAccepted atomic.Int64
	var serverLockMaxWaitNS atomic.Int64
	errCh := make(chan error, 4)

	var wg sync.WaitGroup
	phaseStart := time.Now()

	for _, acct := range []string{"acct-1", "acct-2"} {
		acctName := acct
		wg.Go(func() {
			for !stopWork.Load() {
				rows, qErr := ManagedHistorySeries(t.Context(), userScope(acctName), q)
				if qErr != nil {
					select {
					case errCh <- fmt.Errorf("query %s: %w", acctName, qErr):
					default:
					}
					return
				}
				if len(rows) == 0 {
					select {
					case errCh <- fmt.Errorf("query %s returned 0 rows, want 1..300", acctName):
					default:
					}
					return
				}
				if len(rows) > 300 {
					select {
					case errCh <- fmt.Errorf("query %s returned %d rows, want 1..300", acctName, len(rows)):
					default:
					}
					return
				}
				completedQueries.Add(1)
			}
		})
	}

	wg.Go(func() {
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		idx := 0
		for {
			if stopWork.Load() && samplesAccepted.Load() >= perfDevices {
				return
			}
			devIdx := idx % perfDevices
			if idx > 0 && devIdx == 0 {
				clk.Advance(time.Minute)
			}
			nowStr := clk.Now().Format(time.RFC3339)
			rep := fleet.SampleReport{
				SchemaVersion: fleet.SampleSchemaVersion,
				DeviceTime:    nowStr,
				Samples: []fleet.SampleReading{
					{Figure: fleet.FigureTrafficIn, Value: 150.0 + float64(devIdx%50)},
				},
			}
			if sErr := srv.recordSampleReport(names[devIdx], conns[devIdx], &rep); sErr != nil {
				select {
				case errCh <- fmt.Errorf("recordSampleReport(%s): %w", names[devIdx], sErr):
				default:
				}
				return
			}
			samplesAccepted.Add(1)
			idx++
			if idx >= perfDevices {
				<-ticker.C
			}
		}
	})

	wg.Go(func() {
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for !stopWork.Load() {
			waitStart := time.Now()
			srv.mu.Lock()
			d := time.Since(waitStart)
			srv.mu.Unlock()
			recordMaxDuration(&serverLockMaxWaitNS, d)
			<-ticker.C
		}
	})

	timer := time.NewTimer(concurrentLoadWindow)
	<-timer.C
	timer.Stop()
	for samplesAccepted.Load() < perfDevices {
		select {
		case bgErr := <-errCh:
			stopWork.Store(true)
			wg.Wait()
			t.Fatal(bgErr)
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	stopWork.Store(true)
	wg.Wait()
	elapsed := time.Since(phaseStart)

	select {
	case bgErr := <-errCh:
		t.Fatal(bgErr)
	default:
	}

	concurrentLongestHold := time.Duration(concurrentMaxHoldNS.Load())
	concurrentMaxMu.Lock()
	maxHoldSite := concurrentMaxSite
	concurrentMaxMu.Unlock()
	longestSampleWait := time.Duration(ingestMaxWaitNS.Load())
	longestSrvWait := time.Duration(serverLockMaxWaitNS.Load())
	qpm := float64(completedQueries.Load()) / elapsed.Minutes()

	t.Logf("fleetperf 4,096 devices (1w): single_total_hold=%s single_max_hold=%s concurrent_max_hold=%s concurrent_max_site=%s meta_copy_max_hold=%s sample_store_max_wait=%s server_lock_max_wait=%s alloc_per_query=%dB (%.2f MiB) completed_queries=%d elapsed=%s throughput=%.1f qpm samples=%d",
		singleTotalHold, singleLongestHold, concurrentLongestHold, maxHoldSite, metaCopyHoldMax,
		longestSampleWait, longestSrvWait, allocPerQuery, float64(allocPerQuery)/(1<<20),
		completedQueries.Load(), elapsed.Round(time.Millisecond), qpm, samplesAccepted.Load())

	require.LessOrEqual(t, singleTotalHold, maxSingleTotalHold, "single query total store lock hold exceeded 1s")
	require.LessOrEqual(t, singleLongestHold, maxSliceHold, "single query longest slice store lock hold exceeded 10ms")
	require.LessOrEqual(t, metaCopyHoldMax, maxMetaCopyHold, "historyDeviceMetaSnapshot server lock hold exceeded 20ms")
	require.LessOrEqual(t, longestSampleWait, maxSampleStoreWait, "sample arrival longest wait for store lock exceeded 50ms")
	require.LessOrEqual(t, longestSrvWait, maxServerLockWait, "server lock probe longest wait exceeded 50ms")
	require.LessOrEqual(t, allocPerQuery, maxAllocPerQuery, "heap allocations per query exceeded 8 MiB")
	require.GreaterOrEqual(t, qpm, minQueriesPerMinute, "set query throughput fell below 50 queries/minute")
	require.GreaterOrEqual(t, samplesAccepted.Load(), int64(perfDevices), "fewer than 4,096 samples ingested during concurrent load")
}
