// Design: docs/architecture/fleet-interface.md -- Devices card and Quick info agreement with show fleet health
// Related: register_fleet_ui_estate.go -- links the estate part these tests serve
//
//go:build ze_web && ze_fleet_ui && !ze_fleet_ui_sample

package hub

// VALIDATES: AC-8 at the hub -- the Devices card's Degraded segment, its
// "Last reported degraded" line, and Quick info's "Last reported health" line
// agree with `show fleet health` across connected and offline degraded devices
// and respect caller device scoping.
// PREVENTS: a Devices card that disagrees with `show fleet health`, drops an
// offline device's last-reported degraded health, or leaks out-of-scope counts.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zeweb "github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/pkg/fleet"
)

type fleetHealthSummary struct {
	Total      int `json:"total"`
	Healthy    int `json:"healthy"`
	Degraded   int `json:"degraded"`
	Down       int `json:"down"`
	Unreported int `json:"unreported"`
}

func queryFleetHealth(t *testing.T, server *pluginserver.Server, authorizer aaa.Authorizer, account string) fleetHealthSummary {
	t.Helper()

	caller := zePlugin.CallerIdentity{Username: account, Authorizer: authorizer}
	resp, err := serverDispatcher(server, audit.Web)(t.Context(), caller, "show fleet health")
	raw, err := zePlugin.ResponseJSON(resp, err)
	require.NoError(t, err)

	var doc fleetHealthSummary
	require.NoError(t, json.Unmarshal([]byte(raw), &doc))
	return doc
}

func openMountedFleetPage(t *testing.T, server *pluginserver.Server, authorizer aaa.Authorizer, account, target string) *httptest.ResponseRecorder {
	t.Helper()

	mux := http.NewServeMux()
	deps := zeweb.RouteDeps{
		Dispatch:       serverDispatcher(server, audit.Web),
		Authorizer:     authorizer,
		AcceptedConfig: liveAcceptedConfigTree,
	}
	for _, route := range registeredFleetRoutes() {
		if route.Enabled() {
			mux.Handle(route.Pattern, route.Build(deps))
		}
	}

	rec := httptest.NewRecorder()
	zeweb.AccountMiddleware(account, mux).
		ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))
	return rec
}

func TestDevicesCardAgreesWithFleetHealth(t *testing.T) {
	const checked = "2026-12-20T08:00:00Z"

	srv := startFleetRegistry(t)
	addrs := srv.Addrs()
	require.Len(t, addrs, 1)

	edgeConn := dialHubClient(t, addrs[0].String(), fleetScopeDeviceEdge, "edge-device-secret-of-at-least-32-characters")
	edgeHealth, err := fleet.EncodeHealthReport(fleet.HealthReport{
		Status:    fleet.HealthStatusDegraded,
		CheckedAt: checked,
		Components: []fleet.HealthComponent{
			{Name: "bgp", Status: fleet.HealthStatusDegraded, Reason: "peer down", CheckedAt: checked},
		},
	})
	reportAsFleetDevice(t, edgeConn, fleet.VerbHealthReport, edgeHealth, err)

	coreConn := dialHubClient(t, addrs[0].String(), fleetScopeDeviceCore, "core-device-secret-of-at-least-32-characters")
	coreHealth, err := fleet.EncodeHealthReport(fleet.HealthReport{
		Status:    fleet.HealthStatusDegraded,
		CheckedAt: checked,
		Components: []fleet.HealthComponent{
			{Name: "iface", Status: fleet.HealthStatusDegraded, Reason: "eth1 down", CheckedAt: checked},
		},
	})
	reportAsFleetDevice(t, coreConn, fleet.VerbHealthReport, coreHealth, err)
	require.NoError(t, coreConn.Close())

	require.Eventually(t, func() bool {
		dev, devErr := managedhub.ManagedDeviceByName(fleetScopeDeviceCore)
		return devErr == nil && !dev.Connected
	}, 5*time.Second, 20*time.Millisecond)

	acceptFleetConfiguration(t, fleetDeclaresEdge)
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)

	adminDoc := queryFleetHealth(t, server, nil, "admin")
	require.Equal(t, 2, adminDoc.Total)
	require.Equal(t, 2, adminDoc.Degraded)
	require.Equal(t, 0, adminDoc.Down)

	cardRec := openMountedFleetPage(t, server, nil, "admin", "/fleet/fragment/dashboard-card/estate/dashboard/?item=devices")
	require.Equal(t, http.StatusOK, cardRec.Code, cardRec.Body.String())
	card := cardRec.Body.String()
	assert.Contains(t, card, `q=state%3Adegraded`)
	assert.Contains(t, card, `<span class="fleet-legend-word">Degraded</span> <span class="fleet-legend-count">1</span>`)
	assert.Contains(t, card, `<span class="fleet-legend-word">Offline</span> <span class="fleet-legend-count">1</span>`)
	assert.Contains(t, card, `q=health%3Adegraded`)
	assert.Contains(t, card, `<span class="fleet-legend-word">Last reported degraded:</span> <span class="fleet-legend-count">`+strconv.Itoa(adminDoc.Degraded)+`</span>`)
	assert.NotContains(t, card, "Last reported down")

	stateRows := openMountedFleetPage(t, server, nil, "admin", fleetDevicesPage+"?q=state%3Adegraded")
	require.Equal(t, http.StatusOK, stateRows.Code)
	assert.Contains(t, stateRows.Body.String(), fleetScopeDeviceEdge)
	assert.NotContains(t, stateRows.Body.String(), fleetScopeDeviceCore)

	healthRows := openMountedFleetPage(t, server, nil, "admin", fleetDevicesPage+"?q=health%3Adegraded")
	require.Equal(t, http.StatusOK, healthRows.Code)
	assert.Contains(t, healthRows.Body.String(), fleetScopeDeviceEdge)
	assert.Contains(t, healthRows.Body.String(), fleetScopeDeviceCore)

	edgeDash := openMountedFleetPage(t, server, nil, "admin", "/fleet/device/"+fleetScopeDeviceEdge+"/dashboard/")
	require.Equal(t, http.StatusOK, edgeDash.Code)
	assert.Contains(t, edgeDash.Body.String(), `<span class="fleet-state-word">Degraded</span>`)
	assert.NotContains(t, edgeDash.Body.String(), "Last reported health")

	coreDash := openMountedFleetPage(t, server, nil, "admin", "/fleet/device/"+fleetScopeDeviceCore+"/dashboard/")
	require.Equal(t, http.StatusOK, coreDash.Code)
	assert.Contains(t, coreDash.Body.String(), `<span class="fleet-state-word">Offline</span>`)
	assert.Contains(t, coreDash.Body.String(), `<dt class="fleet-kv-label">Last reported health</dt><dd class="fleet-kv-value"><span class="fleet-state"><span class="fleet-state-mark fleet-tone--warning">`)
	assert.Contains(t, coreDash.Body.String(), `<span class="fleet-state-word">Degraded</span>`)

	// Scoped profile seeing only edge-* agrees with show fleet health (1 degraded connected, 0 offline).
	const reader = "edge-reader"
	store := authz.NewStore()
	store.AddProfile(authz.Profile{Name: reader, Run: authz.Section{
		Default: authz.Deny,
		Entries: []authz.Entry{
			{Number: 10, Action: authz.Allow, Match: "show fleet health"},
			{Number: 20, Action: authz.Allow, Match: "show fleet devices"},
			{Number: 30, Action: authz.Allow, Match: "show fleet device inventory"},
			{Number: 40, Action: authz.Allow, Match: "show fleet device health"},
			{Number: 50, Action: authz.Allow, Match: "show fleet sample latest"},
			{Number: 60, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
		},
	}})
	store.AssignProfiles(reader, []string{reader})
	authorizer := authz.StoreAuthorizer{Store: store}

	scopedDoc := queryFleetHealth(t, server, authorizer, reader)
	require.Equal(t, 1, scopedDoc.Total)
	require.Equal(t, 1, scopedDoc.Degraded)

	scopedCard := openMountedFleetPage(t, server, authorizer, reader, "/fleet/fragment/dashboard-card/estate/dashboard/?item=devices")
	require.Equal(t, http.StatusOK, scopedCard.Code, scopedCard.Body.String())
	assert.Contains(t, scopedCard.Body.String(), `<span class="fleet-legend-word">Degraded</span> <span class="fleet-legend-count">`+strconv.Itoa(scopedDoc.Degraded)+`</span>`)
	assert.NotContains(t, scopedCard.Body.String(), "Last reported degraded")
}
