// Design: docs/architecture/fleet-interface.md -- 2,000-device fleet page latency measurement (AC-6)
// Related: fleet_ui_estate_test.go -- real-hub fleet page wiring over the dispatcher
// Related: fleet_perf_test.go -- 2,000-client TLS/handshake/registry perf test (fleet-1 AC-19)
//
//go:build fleetperf && ze_web && ze_fleet_ui && !ze_fleet_ui_sample

package hub

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zeweb "github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	fleetPerfDeviceCount   = 2000
	fleetPerfWarmupCount   = 5
	fleetPerfMeasuredCount = 100
	fleetPerfPageSize      = 50
	fleetPerfRowMarker     = `name="row" value="`
	fleetPerfFailedMarker  = "fleet-failed-"
)

type fleetPerfPersistedLatest struct {
	SchemaVersion int                `json:"schema-version"`
	Device        string             `json:"device"`
	HasReport     bool               `json:"has-report"`
	ReceivedAt    time.Time          `json:"received-at,omitzero"`
	Values        map[string]float64 `json:"values,omitempty"`
}

type fleetPerfTarget struct {
	name          string
	target        string
	expectedRows  int
	expectedTotal string
	wantFragment  string
}

type fleetPerfUsage struct {
	userCPU time.Duration
	sysCPU  time.Duration
	mem     runtime.MemStats
}

func captureFleetPerfUsage() fleetPerfUsage {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return fleetPerfUsage{}
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return fleetPerfUsage{
		userCPU: time.Duration(ru.Utime.Sec)*time.Second + time.Duration(ru.Utime.Usec)*time.Microsecond,
		sysCPU:  time.Duration(ru.Stime.Sec)*time.Second + time.Duration(ru.Stime.Usec)*time.Microsecond,
		mem:     ms,
	}
}

func seedFleetPerfEstate(t *testing.T) (storage.Storage, *zePlugin.HubConfig) {
	t.Helper()

	store := storage.CreateMemory()
	t.Cleanup(func() {
		require.NoError(t, store.Close())
	})

	sites := []string{"lon", "fra", "ams", "nyc", "iad", "sjc", "sin", "tyo"}
	roles := []string{"edge", "core", "border", "leaf"}
	tiers := []string{"prod", "staging"}
	versions := []string{"1.4.2", "1.4.1"}
	models := []string{"Dell PowerEdge R650", "Edgecore DCS203"}

	secrets := make(map[string]string, fleetPerfDeviceCount)
	labels := make(map[string]map[string]string, fleetPerfDeviceCount)

	sampleTime := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	checkedAt := sampleTime.Format(time.RFC3339)

	for i := range fleetPerfDeviceCount {
		name := fmt.Sprintf("edge-%04d", i)
		secrets[name] = fmt.Sprintf("edge-%04d-secret-that-is-at-least-32char", i)
		labels[name] = map[string]string{
			"site": sites[i%len(sites)],
			"role": roles[(i/len(sites))%len(roles)],
			"tier": tiers[(i/(len(sites)*len(roles)))%len(tiers)],
		}
		cfg := fmt.Sprintf("bgp { peer p%d { } }\n", i)
		require.NoError(t, store.WriteFile(managedhub.ClientConfigKey(name), []byte(cfg), 0o600))

		healthStatus := fleet.HealthStatusHealthy
		bgpStatus := fleet.HealthStatusHealthy
		bgpReason := ""
		if i%20 < 3 {
			healthStatus = fleet.HealthStatusDegraded
			bgpStatus = fleet.HealthStatusDegraded
			bgpReason = "1 peer down"
		}

		recordRaw, err := json.Marshal(managedhub.ManagedDeviceRecord{
			Name:     name,
			LastSeen: sampleTime,
			Inventory: &managedhub.ManagedInventorySnapshot{
				ReceivedAt: sampleTime,
				Report: fleet.InventoryReport{
					CollectedAt:     checkedAt,
					SoftwareVersion: versions[(i/len(sites))%len(versions)],
					CPU:             fleet.InventoryCPU{Available: true, LogicalCPUs: 16, Model: "AMD EPYC 7313P"},
					NIC:             fleet.InventoryNIC{Available: true, Count: 4, Drivers: []string{"ice"}},
					Memory:          fleet.InventoryMemory{Available: true, TotalBytes: 64 << 30},
					Storage:         fleet.InventoryStorage{Available: true, DeviceCount: 2, TotalBytes: 1 << 40},
					DMI:             fleet.InventoryDMI{Available: true, Model: models[i%len(models)], Serial: fmt.Sprintf("SN-%04d", i)},
				},
			},
			Health: &managedhub.ManagedHealthSnapshot{
				ReceivedAt: sampleTime,
				Report: fleet.HealthReport{
					Status:    healthStatus,
					CheckedAt: checkedAt,
					Components: []fleet.HealthComponent{
						{Name: "bgp", Status: bgpStatus, Reason: bgpReason, CheckedAt: checkedAt},
						{Name: "iface", Status: fleet.HealthStatusHealthy, CheckedAt: checkedAt},
						{Name: "config", Status: fleet.HealthStatusHealthy, CheckedAt: checkedAt},
					},
				},
			},
		})
		require.NoError(t, err)
		require.NoError(t, store.WriteKey(zefs.KeyFleetDeviceRecord.Key(name), recordRaw))

		latestRaw, err := json.Marshal(fleetPerfPersistedLatest{
			SchemaVersion: 1,
			Device:        name,
			HasReport:     true,
			ReceivedAt:    sampleTime,
			Values: map[string]float64{
				fleet.FigureCPUUsed:              float64(10 + (i % 75)),
				fleet.FigureMemoryUsed:           float64((16 + i%32) << 30),
				fleet.FigureMemoryTotal:          float64(64 << 30),
				fleet.FigureStorageUsed:          float64(256 << 30),
				fleet.FigureStorageTotal:         float64(1 << 40),
				fleet.FigureUptime:               float64(86400 + i*60),
				fleet.FigureBGPPeersConfigured:   8,
				fleet.FigureBGPPeersEstablished:  float64(7 + (i % 2)),
				fleet.FigureInterfacesConfigured: 4,
				fleet.FigureInterfacesUp:         4,
			},
		})
		require.NoError(t, err)
		require.NoError(t, store.WriteKey(zefs.KeyFleetHistoryLatest.Key(name), latestRaw))
	}

	hubConfig := &zePlugin.HubConfig{
		Servers: []zePlugin.HubServerConfig{{
			Name:         "central",
			Host:         "127.0.0.1",
			Port:         0,
			Clients:      secrets,
			ClientLabels: labels,
		}},
	}
	return store, hubConfig
}

func measureFleetPerfTarget(t *testing.T, handler http.Handler, spec fleetPerfTarget) {
	t.Helper()

	runOnce := func() (time.Duration, int, string) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, spec.target, http.NoBody)
		rec := httptest.NewRecorder()
		start := time.Now()
		handler.ServeHTTP(rec, req)
		elapsed := time.Since(start)
		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", spec.name, rec.Body.String())
		return elapsed, rec.Body.Len(), rec.Body.String()
	}

	for range fleetPerfWarmupCount {
		_, _, _ = runOnce()
	}

	before := captureFleetPerfUsage()
	latencies := make([]time.Duration, 0, fleetPerfMeasuredCount)
	minBytes := 0
	maxBytes := 0

	for i := range fleetPerfMeasuredCount {
		elapsed, bodyBytes, body := runOnce()
		latencies = append(latencies, elapsed)
		if i == 0 {
			minBytes = bodyBytes
		} else if bodyBytes < minBytes {
			minBytes = bodyBytes
		}
		if bodyBytes > maxBytes {
			maxBytes = bodyBytes
		}
		if i == 0 {
			if idx := strings.Index(body, fleetPerfFailedMarker); idx >= 0 {
				end := min(len(body), idx+240)
				t.Fatalf("%s: unexpected failed part: %s", spec.name, body[max(0, idx-40):end])
			}
			if spec.wantFragment != "" {
				require.Contains(t, body, spec.wantFragment, spec.name)
			}
			if spec.expectedRows > 0 {
				rowCount := strings.Count(body, fleetPerfRowMarker)
				require.Equal(t, spec.expectedRows, rowCount, "%s: expected paginated rows only", spec.name)
			}
			if spec.expectedTotal != "" {
				wantTotal := `data-fleet-total="` + spec.expectedTotal + `"`
				if !strings.Contains(body, wantTotal) {
					t.Fatalf("%s: expected %s in response", spec.name, wantTotal)
				}
			}
		}
	}

	after := captureFleetPerfUsage()
	slices.Sort(latencies)
	p50 := latencies[len(latencies)*50/100]
	p95 := latencies[len(latencies)*95/100]
	slowest := latencies[len(latencies)-1]

	userDelta := after.userCPU - before.userCPU
	sysDelta := after.sysCPU - before.sysCPU
	allocPerReq := (after.mem.TotalAlloc - before.mem.TotalAlloc) / fleetPerfMeasuredCount

	t.Logf("fleet-ui perf target=%s page_size=%d bytes=%d..%d p50=%s p95=%s max=%s cpu_user=%s cpu_sys=%s alloc_per_req=%dB heap_alloc=%dMiB heap_sys=%dMiB gc=%d",
		spec.name,
		fleetPerfPageSize,
		minBytes,
		maxBytes,
		p50,
		p95,
		slowest,
		userDelta,
		sysDelta,
		allocPerReq,
		after.mem.HeapAlloc/(1<<20),
		after.mem.Sys/(1<<20),
		after.mem.NumGC-before.mem.NumGC,
	)

	require.LessOrEqual(t, p95, time.Second, "%s exceeded 1s p95 at 2,000 devices (p95=%s max=%s)", spec.name, p95, slowest)
}

// TestFleetPagesP95At2000Devices measures initial tree, devices page, devices
// table fragment, and filtered table fragment response latency across 100 warm
// requests over a full 2,000-device fixture on the real hub dispatcher.
//
// VALIDATES: spec-fleet-ui-2 AC-6 -- each tree, table, and filtered-table
// handler responds within 1s p95 over 100 warm requests, and paginated table
// responses contain only the requested page.
// PREVENTS: O(N^2) rendering, unpaginated DOM payloads, or unbounded dispatcher
// serialization regressing UI responsiveness at 2,000 devices.
func TestFleetPagesP95At2000Devices(t *testing.T) {
	// Ensure mux/dispatcher wiring uses real parts, never sample fallback.
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}

	seedStart := time.Now()
	store, hubConfig := seedFleetPerfEstate(t)
	previousStore := statestore.Store()
	statestore.SetStore(store)
	t.Cleanup(func() { statestore.SetStore(previousStore) })
	acceptFleetConfiguration(t, fleetDeclaresEdge)

	srv := startManagedTestServer(t, store, hubConfig)
	require.NotNil(t, srv)
	t.Cleanup(srv.Stop)

	pluginSrv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(pluginSrv.Stop)
	// Trigger mux creation cleanly via the real route registry.
	mux := http.NewServeMux()
	deps := zeweb.RouteDeps{
		Dispatch:       serverDispatcher(pluginSrv, audit.Web),
		AcceptedConfig: liveAcceptedConfigTree,
	}
	for _, route := range registeredFleetRoutes() {
		if route.Enabled() {
			mux.Handle(route.Pattern, route.Build(deps))
		}
	}
	handler := zeweb.AccountMiddleware("admin", mux)

	t.Logf("fleet-ui perf setup: seeded %d devices in %s", fleetPerfDeviceCount, time.Since(seedStart))

	// Capture idle hub baseline before request load.
	runtime.GC()
	idleBefore := captureFleetPerfUsage()
	time.Sleep(200 * time.Millisecond)
	idleAfter := captureFleetPerfUsage()

	t.Logf("fleet-ui perf host=%s os=%s arch=%s cpus=%d go=%s idle_cpu_user=%s idle_cpu_sys=%s idle_heap=%dMiB idle_sys=%dMiB",
		host,
		runtime.GOOS,
		runtime.GOARCH,
		runtime.NumCPU(),
		runtime.Version(),
		idleAfter.userCPU-idleBefore.userCPU,
		idleAfter.sysCPU-idleBefore.sysCPU,
		idleAfter.mem.HeapAlloc/(1<<20),
		idleAfter.mem.Sys/(1<<20),
	)

	// Confirm the join renders live report fields (e.g. inventory version + health) cleanly.
	smokeReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, fleetDevicesPage+"?size=50", http.NoBody)
	smokeRec := httptest.NewRecorder()
	handler.ServeHTTP(smokeRec, smokeReq)
	require.Equal(t, http.StatusOK, smokeRec.Code)
	smokeBody := smokeRec.Body.String()
	if idx := strings.Index(smokeBody, fleetPerfFailedMarker); idx >= 0 {
		end := min(len(smokeBody), idx+240)
		t.Fatalf("unexpected failed part: %s", smokeBody[max(0, idx-40):end])
	}
	require.Contains(t, smokeBody, "1.4.2")
	require.Contains(t, smokeBody, "Degraded")

	targets := []fleetPerfTarget{
		{
			name:         "initial-tree",
			target:       "/fleet/fragment/tree/estate/devices/",
			wantFragment: `title="Connected devices over all devices"`,
		},
		{
			name:          "devices-page",
			target:        "/fleet/estate/devices/?size=50",
			expectedRows:  fleetPerfPageSize,
			expectedTotal: "2000",
			wantFragment:  `class="fleet-devices"`,
		},
		{
			name:          "devices-table-fragment",
			target:        "/fleet/fragment/content/estate/devices/?size=50",
			expectedRows:  fleetPerfPageSize,
			expectedTotal: "2000",
			wantFragment:  `class="fleet-devices"`,
		},
		{
			name:          "filtered-table-fragment",
			target:        "/fleet/fragment/content/estate/devices/?q=site:lon+version:1.4.2&size=50",
			expectedRows:  fleetPerfPageSize,
			expectedTotal: "125",
			wantFragment:  `class="fleet-devices"`,
		},
	}

	for _, target := range targets {
		measureFleetPerfTarget(t, handler, target)
	}
}

// TestFleetAlarmsListP95At2000Devices measures estate Alarms tab, fragment,
// filtered, and has:cause response latency across 100 warm requests over a
// 2,000-device fixture with >1,024 open alarms on the real hub dispatcher.
//
// VALIDATES: spec-fleet-ui-9 WP 13a (AC-6) -- estate Alarms handlers respond
// within 1s p95 over 100 warm requests when >1,024 alarms are open across 2,000
// devices.
// PREVENTS: full-table alarm rendering or >1,024 multi-page enrichment
// regressing UI responsiveness under high alarm volume.
func TestFleetAlarmsListP95At2000Devices(t *testing.T) {
	store, hubConfig := seedFleetPerfEstate(t)
	previousStore := statestore.Store()
	statestore.SetStore(store)
	t.Cleanup(func() { statestore.SetStore(previousStore) })
	acceptFleetConfiguration(t, fleetDeclaresEdge)

	srv := startManagedTestServer(t, store, hubConfig)
	require.NotNil(t, srv)
	t.Cleanup(srv.Stop)

	now := time.Now().UTC()
	checkedAt := now.Format(time.RFC3339)
	alarms := srv.Alarms()
	for i := range 650 {
		alarms.OnHealthReport(fmt.Sprintf("edge-%04d", i), managedhub.ManagedHealthSnapshot{
			ReceivedAt: now,
			Report: fleet.HealthReport{
				Status:    fleet.HealthStatusDown,
				CheckedAt: checkedAt,
				Components: []fleet.HealthComponent{
					{Name: "bgp", Status: fleet.HealthStatusDown, Reason: "all peers down", CheckedAt: checkedAt},
				},
			},
		})
	}
	for i := range 600 {
		alarms.OnConfigState(fmt.Sprintf("edge-%04d", i), true, "edited locally", false, "")
	}
	// Disconnect 25 devices past offline-delay so device-offline opens and
	// hides their component/config alarms behind a cause, while page 1 (?size=50)
	// displays both device-offline and component-down alarms.
	for i := range 25 {
		dev := fmt.Sprintf("edge-%04d", i)
		alarms.OnDeviceConnected(dev, now.Add(-20*time.Minute))
		alarms.OnDeviceDisconnected(dev, now.Add(-10*time.Minute))
	}
	alarms.Tick(now)

	pluginSrv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(pluginSrv.Stop)

	mux := http.NewServeMux()
	deps := zeweb.RouteDeps{
		Dispatch:       serverDispatcher(pluginSrv, audit.Web),
		AcceptedConfig: liveAcceptedConfigTree,
	}
	for _, route := range registeredFleetRoutes() {
		if route.Enabled() {
			mux.Handle(route.Pattern, route.Build(deps))
		}
	}
	handler := zeweb.AccountMiddleware("admin", mux)

	smokeReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/fleet/estate/alarms/?size=50", http.NoBody)
	smokeRec := httptest.NewRecorder()
	handler.ServeHTTP(smokeRec, smokeReq)
	require.Equal(t, http.StatusOK, smokeRec.Code)
	smokeBody := smokeRec.Body.String()
	require.Contains(t, smokeBody, "fleet-alarm-summary-bar")
	require.Contains(t, smokeBody, "hidden behind their cause")
	require.Contains(t, smokeBody, "Component bgp is down")

	targets := []fleetPerfTarget{
		{
			name:         "alarms-page-unfiltered",
			target:       "/fleet/estate/alarms/?size=50",
			wantFragment: "hidden behind their cause",
		},
		{
			name:         "alarms-fragment-unfiltered",
			target:       "/fleet/fragment/content/estate/alarms/?size=50",
			wantFragment: "hidden behind their cause",
		},
		{
			name:         "alarms-fragment-filtered",
			target:       "/fleet/fragment/content/estate/alarms/?q=severity%3Acritical&size=50",
			wantFragment: "Critical",
		},
		{
			name:         "alarms-fragment-hidden",
			target:       "/fleet/fragment/content/estate/alarms/?q=has%3Acause&size=50",
			wantFragment: "Hidden behind:",
		},
	}

	for _, target := range targets {
		measureFleetPerfTarget(t, handler, target)
	}
}
