// Design: docs/architecture/fleet-interface.md -- the fleet pages over the hub's own commands
// Related: register_fleet_ui_estate.go -- links the estate part these tests serve
//
//go:build ze_web && ze_fleet_ui && !ze_fleet_ui_sample

package hub

// VALIDATES: AC-8 at the hub -- the pages of a real build read the device
// registry through the hub's own dispatcher, as the account that asks.
// PREVENTS: a page that shows an empty estate when the registry cannot be read
// or the profile hides it, and rows this hub writes that the estate part
// cannot read.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config/storage"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zeweb "github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/audit"
)

const (
	fleetDevicesPage  = "/fleet/estate/devices/"
	fleetNoDeviceText = "No devices are declared on this hub"
)

// startFleetRegistry starts the managed server of a hub that declares the two
// devices the profiles below tell apart, and labels edge-01.
func startFleetRegistry(t *testing.T) {
	t.Helper()
	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })

	srv := startManagedTestServer(t, store, &zePlugin.HubConfig{Servers: []zePlugin.HubServerConfig{{
		Name: "central", Host: "127.0.0.1",
		Clients: map[string]string{
			fleetScopeDeviceEdge: "edge-device-secret-of-at-least-32-characters",
			fleetScopeDeviceCore: "core-device-secret-of-at-least-32-characters",
		},
		ClientLabels: map[string]map[string]string{fleetScopeDeviceEdge: {"site": "lon"}},
	}}})
	require.NotNil(t, srv)
	t.Cleanup(srv.Stop)
}

// openFleetPage asks the fleet routes of this build for target as account,
// over the dispatcher of a plugin server and under authorizer. The accepted
// configuration declares a device, without which no fleet page is served.
func openFleetPage(t *testing.T, authorizer aaa.Authorizer, account, target string) *httptest.ResponseRecorder {
	t.Helper()
	acceptFleetConfiguration(t, fleetDeclaresEdge)
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(server.Stop)

	mux := http.NewServeMux()
	deps := zeweb.RouteDeps{Dispatch: serverDispatcher(server, audit.Web), Authorizer: authorizer,
		AcceptedConfig: liveAcceptedConfigTree}
	for _, route := range registeredFleetRoutes() {
		if route.Enabled() {
			mux.Handle(route.Pattern, route.Build(deps))
		}
	}

	answer := httptest.NewRecorder()
	zeweb.AccountMiddleware(account, mux).
		ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))

	return answer
}

func TestFleetPagesListTheDevicesOfTheHub(t *testing.T) {
	startFleetRegistry(t)

	answer := openFleetPage(t, nil, "admin", fleetDevicesPage)
	body := answer.Body.String()
	require.Equal(t, http.StatusOK, answer.Code, body)
	assert.Contains(t, body, fleetScopeDeviceEdge)
	assert.Contains(t, body, fleetScopeDeviceCore)
	assert.NotContains(t, body, fleetNoDeviceText)

	device := openFleetPage(t, nil, "admin", "/fleet/device/"+fleetScopeDeviceEdge+"/dashboard/")
	assert.Equal(t, http.StatusOK, device.Code)
	unknown := openFleetPage(t, nil, "admin", "/fleet/device/edge-99/dashboard/")
	assert.Equal(t, http.StatusNotFound, unknown.Code)
}

// TestFleetPagesFollowTheProfile opens the devices table under a profile that
// may read the edge devices, and under one that may not run the command.
func TestFleetPagesFollowTheProfile(t *testing.T) {
	startFleetRegistry(t)

	const reader, stranger = "edge-reader", "stranger"
	store := authz.NewStore()
	store.AddProfile(authz.Profile{Name: reader, Run: authz.Section{
		Default: authz.Deny,
		Entries: []authz.Entry{
			{Number: 10, Action: authz.Allow, Match: "show fleet devices"},
			{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
		},
	}})
	store.AddProfile(authz.Profile{Name: stranger, Run: authz.Section{Default: authz.Deny}})
	store.AssignProfiles(reader, []string{reader})
	store.AssignProfiles(stranger, []string{stranger})
	authorizer := authz.StoreAuthorizer{Store: store}

	allowed := openFleetPage(t, authorizer, reader, fleetDevicesPage)
	require.Equal(t, http.StatusOK, allowed.Code, allowed.Body.String())
	assert.Contains(t, allowed.Body.String(), fleetScopeDeviceEdge)
	assert.NotContains(t, allowed.Body.String(), fleetScopeDeviceCore)

	// The page of a device the profile hides is the page of a name the hub does
	// not hold, but for the name in it. MUTATION: an answer that says the
	// profile denied the device tells the account that the device exists.
	const absent = "core-99"
	hidden := openFleetPage(t, authorizer, reader, "/fleet/device/"+fleetScopeDeviceCore+"/dashboard/")
	unknown := openFleetPage(t, authorizer, reader, "/fleet/device/"+absent+"/dashboard/")
	assert.Equal(t, http.StatusNotFound, hidden.Code)
	assert.Equal(t, http.StatusNotFound, unknown.Code)
	assert.Contains(t, unknown.Body.String(), absent)
	assert.Equal(t, strings.ReplaceAll(unknown.Body.String(), absent, fleetScopeDeviceCore), hidden.Body.String())
	readable := openFleetPage(t, authorizer, reader, "/fleet/device/"+fleetScopeDeviceEdge+"/dashboard/")
	assert.Equal(t, http.StatusOK, readable.Code, "the profile does show the edge device")

	denied := openFleetPage(t, authorizer, stranger, fleetDevicesPage)
	assert.Equal(t, http.StatusForbidden, denied.Code)
	assert.Contains(t, denied.Body.String(), "show fleet devices")
	assert.NotContains(t, denied.Body.String(), fleetScopeDeviceEdge)
	assert.NotContains(t, denied.Body.String(), fleetNoDeviceText)
}

// TestFleetPagesWithoutARegistry opens the devices table of a hub whose device
// registry does not run.
//
// VALIDATES: the answer is 503 in the words of the hub.
// PREVENTS: a hub that cannot read its devices and shows an estate with none.
// TestFleetServedOnlyWithDeclaredDevices covers a hub that declares no device.
func TestFleetPagesWithoutARegistry(t *testing.T) {
	answer := openFleetPage(t, nil, "admin", fleetDevicesPage)
	assert.Equal(t, http.StatusServiceUnavailable, answer.Code)
	assert.Contains(t, answer.Body.String(), "unable to read the device registry")
	assert.NotContains(t, answer.Body.String(), fleetNoDeviceText)
}
