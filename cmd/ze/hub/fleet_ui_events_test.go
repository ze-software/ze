// Design: docs/architecture/fleet-interface.md -- unit tests for the live hub EventPart

//go:build ze_web && ze_fleet_ui && !ze_fleet_ui_sample

package hub

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zeweb "github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/audit"
)

// TestEventPartRefusesRequestWithoutViewer confirms Subscribe and ReadableDevices
// refuse requests lacking an authenticated Viewer/account.
func TestEventPartRefusesRequestWithoutViewer(t *testing.T) {
	part := newHubEventPart()

	_, err := part.Subscribe(context.Background())
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	_, _, err = part.ReadableDevices(plugin.CallerIdentity{})
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
}

func TestHubEventPartForwardsChangesAndEnforcesLimit(t *testing.T) {
	srv := startFleetRegistry(t)
	// Collector starts lazily with 0 goroutines until Subscribe runs.
	assert.False(t, srv.Changes().IsStarted())

	part := newHubEventPart()
	var vis fleetui.EventVisibility = part
	seq, err := vis.RegistryChangeSeq()
	require.NoError(t, err)
	assert.Zero(t, seq)

	// Restricted profile sees edge-01 only, not core-01 and not hub scope.
	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "edge-only",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "show fleet devices"},
				{Number: 20, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
				{Number: 30, Action: authz.Allow, Match: "show fleet alarm"},
			},
		},
	})
	store.AddProfile(authz.Profile{
		Name: "full-admin",
		Run:  authz.Section{Default: authz.Allow},
	})
	store.AssignProfiles("edge-op", []string{"edge-only"})
	store.AssignProfiles("admin-op", []string{"full-admin"})
	authorizer := authz.StoreAuthorizer{Store: store}

	edgeReadable, edgeHubScope, err := vis.ReadableDevices(plugin.CallerIdentity{
		Username:   "edge-op",
		Authorizer: authorizer,
	})
	require.NoError(t, err)
	assert.False(t, edgeHubScope)
	assert.Contains(t, edgeReadable, fleetScopeDeviceEdge)
	assert.NotContains(t, edgeReadable, fleetScopeDeviceCore)

	adminReadable, adminHubScope, err := vis.ReadableDevices(plugin.CallerIdentity{
		Username:   "admin-op",
		Authorizer: authorizer,
	})
	require.NoError(t, err)
	assert.True(t, adminHubScope)
	assert.Contains(t, adminReadable, fleetScopeDeviceEdge)
	assert.Contains(t, adminReadable, fleetScopeDeviceCore)

	// Configure live-streams 1 and wire the registered fleet routes over live hub parts.
	cfgWithLimit := strings.Replace(fleetDeclaresEdge, "bus { hub {", "bus { hub {\n\tlive-streams 1;", 1)
	acceptFleetConfiguration(t, cfgWithLimit)
	psrv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(psrv.Stop)

	mux := http.NewServeMux()
	deps := zeweb.RouteDeps{
		Dispatch:       serverDispatcher(psrv, audit.Web),
		Authorizer:     authorizer,
		AcceptedConfig: liveAcceptedConfigTree,
	}
	for _, route := range registeredFleetRoutes() {
		if route.Enabled() {
			mux.Handle(route.Pattern, route.Build(deps))
		}
	}

	server := httptest.NewServer(zeweb.AccountMiddleware("edge-op", mux))
	t.Cleanup(server.Close)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/fleet/events?scope=/fleet/", http.NoBody)
	require.NoError(t, err)
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.True(t, srv.Changes().IsStarted(), "subscribing lazily starts the hub change collector")

	reader := bufio.NewReader(resp.Body)
	openLine, err := reader.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, ": open\n", openLine)
	_, err = reader.ReadString('\n')
	require.NoError(t, err)

	// Second concurrent stream exceeds bus hub live-streams 1 and receives 503.
	req2, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/fleet/events?scope=/fleet/", http.NoBody)
	require.NoError(t, err)
	resp2, err := server.Client().Do(req2)
	require.NoError(t, err)
	body2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	assert.Equal(t, http.StatusServiceUnavailable, resp2.StatusCode, string(body2))

	// Hub change on core-01 is filtered out for edge-op; edge-01 delivers a stale frame.
	srv.Changes().MarkDevice(managedhub.ChangeDeviceChanged, fleetScopeDeviceCore)
	srv.Changes().MarkDevice(managedhub.ChangeDeviceChanged, fleetScopeDeviceEdge)
	srv.Changes().FlushNow()

	frameCh := make(chan string, 1)
	go func() {
		var sb strings.Builder
		for {
			line, readErr := reader.ReadString('\n')
			if readErr != nil {
				frameCh <- sb.String()
				return
			}
			sb.WriteString(line)
			if line == "\n" {
				frameCh <- sb.String()
				return
			}
		}
	}()

	select {
	case got := <-frameCh:
		assert.Equal(t, "event: stale\ndata: tree,content\n\n", got)
	case <-time.After(3 * time.Second):
		require.Fail(t, "timed out waiting for stale frame from ManagedServer")
	}

	_ = resp.Body.Close()

	// Verify NotificationSource implementation reads initial sealed cursor and transitions
	// through the registered notifications fragment with hub-scope enforcement.
	_, ok := any(part).(fleetui.NotificationSource)
	require.True(t, ok, "hubEventPart must implement fleetui.NotificationSource")

	adminSrv := httptest.NewServer(zeweb.AccountMiddleware("admin-op", mux))
	t.Cleanup(adminSrv.Close)

	initAdminBody := fetchNotifyBody(t, adminSrv.Client(), adminSrv.URL+"/fleet/fragment/notifications/estate/dashboard/")
	_, cursorPart, hasCursor := strings.Cut(initAdminBody, `data-fleet-cursor="`)
	require.True(t, hasCursor, initAdminBody)
	adminCursor, _, hasEnd := strings.Cut(cursorPart, `"`)
	require.True(t, hasEnd, initAdminBody)
	require.NotEmpty(t, adminCursor)

	edgeInitBody := fetchNotifyBody(t, server.Client(), server.URL+"/fleet/fragment/notifications/estate/dashboard/")
	_, edgePart, hasEdgeCursor := strings.Cut(edgeInitBody, `data-fleet-cursor="`)
	require.True(t, hasEdgeCursor)
	edgeCursor, _, _ := strings.Cut(edgePart, `"`)

	srv.Changes().RecordAlarmChange(managedhub.ManagedAlarmChange{
		Device:   fleetScopeDeviceCore,
		HubScope: true,
		Opened:   true,
		At:       time.Now().UTC(),
		ShownCritical: []managedhub.AlarmOccurrence{{
			ID:       "A-crit-1",
			Kind:     "history-full",
			Severity: managedhub.AlarmSeverityCritical,
			Scope:    managedhub.AlarmScopeHub,
			Summary:  "Hub history full",
			Detail:   "History store full",
		}},
	})

	edgeNotifyBody := fetchNotifyBody(t, server.Client(), server.URL+"/fleet/fragment/notifications/estate/dashboard/?item="+edgeCursor)
	assert.NotContains(t, edgeNotifyBody, "Hub history full", "device-only viewer gets no hub-scope toast")

	adminNotifyBody := fetchNotifyBody(t, adminSrv.Client(), adminSrv.URL+"/fleet/fragment/notifications/estate/dashboard/?item="+adminCursor)
	assert.Contains(t, adminNotifyBody, "Hub history full")
}

func fetchNotifyBody(t *testing.T, client *http.Client, targetURL string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, targetURL, http.NoBody)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	body, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.NoError(t, readErr)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	return string(body)
}
