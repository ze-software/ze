// Design: docs/architecture/fleet-interface.md -- a hub that declares no device serves no fleet page
// Related: register_fleet_ui_declared.go -- the answer these tests read through the web server
//
//go:build ze_web && ze_fleet_ui && !ze_fleet_ui_sample

package hub

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	zeweb "github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/audit"
)

const (
	// fleetDeclaresNone is a hub configuration with no client.
	fleetDeclaresNone = `bus { hub {
	server local { ip 127.0.0.1; port 14501; secret "local-plugin-secret-of-32-characters"; }
} }
`
	// fleetDeclaresEdge is the same hub with one client.
	fleetDeclaresEdge = `bus { hub {
	server local { ip 127.0.0.1; port 14501; secret "local-plugin-secret-of-32-characters"; }
	server central { ip 127.0.0.1; port 14502; secret "remote-plugin-secret-of-32-character";
		client edge-01 { secret "edge-device-secret-of-at-least-32-characters"; }
	}
} }
`

	fleetNoDeviceProblem        = "This hub declares no managed device, so it serves no fleet page."
	fleetNoConfigurationProblem = "This Ze runs no configuration, so it serves no fleet page."
)

// acceptFleetConfiguration makes text the accepted configuration, as a commit
// does, and puts back the one before it when the test ends.
func acceptFleetConfiguration(t *testing.T, text string) {
	t.Helper()
	tree, err := zeconfig.ParseTreeForValidation(text)
	require.NoError(t, err)

	previous := acceptedConfigTree.Load()
	t.Cleanup(func() { acceptedConfigTree.Store(previous) })
	storeAcceptedConfigTree(tree)
}

// countFleetJudgments counts how often this hub reads a configuration for the
// answer, from no answer kept.
func countFleetJudgments(t *testing.T) *atomic.Int64 {
	t.Helper()
	var judged atomic.Int64

	fleetDeclared.mu.Lock()
	defer fleetDeclared.mu.Unlock()
	fleetDeclared.tree, fleetDeclared.refusal = nil, nil
	fleetDeclared.judge = func(tree *zeconfig.Tree) error {
		judged.Add(1)
		return fleetDevicesDeclared(tree)
	}
	t.Cleanup(func() {
		fleetDeclared.mu.Lock()
		defer fleetDeclared.mu.Unlock()
		fleetDeclared.tree, fleetDeclared.refusal = nil, nil
		fleetDeclared.judge = fleetDevicesDeclared
	})

	return &judged
}

// fleetAsk is one request to a fleet route, and the status it has while the hub
// declares a device. The export answers 503 while ConfigHistoryPart is not
// registered; the event stream answers 200 (SSE stream opening with ": open")
// now that the live EventPart is registered.
type fleetAsk struct {
	name, method, path, form string
	served                   int
}

// fleetAsks holds a request for each kind of fleet route a real build mounts.
var fleetAsks = []fleetAsk{
	{name: "page", method: http.MethodGet, path: fleetDevicesPage, served: http.StatusOK},
	{name: "fragment", method: http.MethodGet, path: "/fleet/fragment/content/estate/devices/", served: http.StatusOK},
	{name: "asset", method: http.MethodGet, path: "/fleet/assets/fleet.js", served: http.StatusOK},
	{name: "action", method: http.MethodPost, path: "/fleet/action/devices/estate/devices/", form: "action=diagnostic-health", served: http.StatusOK},
	{name: "console", method: http.MethodPost, path: "/fleet/console/edge-01/", form: "command=help", served: http.StatusOK},
	{name: "export", method: http.MethodGet, path: "/fleet/export/audit?format=csv", served: http.StatusServiceUnavailable},
	{name: "events", method: http.MethodGet, path: "/fleet/events?scope=%2Ffleet%2Festate%2Fdevices%2F", served: http.StatusOK},
}

// fleetWeb is a running web server of this build and a browser of it.
type fleetWeb struct {
	base   string
	client *http.Client
}

// startFleetWeb starts the web server the hub starts, over a store whose
// configuration declares a device.
func startFleetWeb(t *testing.T) *fleetWeb {
	t.Helper()
	resetAAABundleForTest(t)
	setAPIConfigDir(t, t.TempDir())
	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.WriteFile("config.conf", []byte(fleetDeclaresEdge), 0o600))

	commands, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	t.Cleanup(commands.Stop)

	server, broker, manager := startWebServer(store, "config.conf", []string{"127.0.0.1:0"}, true, "",
		serverDispatcher(commands, audit.Web), nil, nil, nil, nil, nil, nil, nil, nil, nil)
	require.NotNil(t, server)
	service := newWebService(server, broker, manager)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		require.NoError(t, service.Shutdown(ctx))
	})
	ready, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.NoError(t, server.WaitReady(ready))

	client := &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // Per-test self-signed listener.
		Timeout:   10 * time.Second,
	}
	t.Cleanup(client.CloseIdleConnections)

	return &fleetWeb{base: "https://" + server.Address(), client: client}
}

// ask sends one request and answers its status, its headers and its body.
func (web *fleetWeb) ask(t *testing.T, ask *fleetAsk) (int, http.Header, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), ask.method, web.base+ask.path, strings.NewReader(ask.form))
	if !assert.NoError(t, err) {
		return 0, nil, ""
	}
	request.Header.Set("Origin", web.base)
	if ask.form != "" {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	answer, err := web.client.Do(request)
	if !assert.NoError(t, err) {
		return 0, nil, ""
	}
	if strings.HasPrefix(answer.Header.Get("Content-Type"), "text/event-stream") {
		reader := bufio.NewReader(answer.Body)
		var openFrame strings.Builder
		for {
			line, readErr := reader.ReadString('\n')
			assert.NoError(t, readErr)
			openFrame.WriteString(line)
			if line == "\n" || readErr != nil {
				break
			}
		}
		assert.NoError(t, answer.Body.Close())
		return answer.StatusCode, answer.Header, openFrame.String()
	}
	body, err := io.ReadAll(io.LimitReader(answer.Body, 1<<22))
	assert.NoError(t, err)
	assert.NoError(t, answer.Body.Close())

	return answer.StatusCode, answer.Header, string(body)
}

// requireRefused asks every fleet route and a page of the YANG editor, and
// requires the 404 with problem, and no Fleet entry.
func (web *fleetWeb) requireRefused(t *testing.T, problem string) {
	t.Helper()
	for index := range fleetAsks {
		ask := &fleetAsks[index]
		status, header, body := web.ask(t, ask)
		assert.Equal(t, http.StatusNotFound, status, ask.name)
		assert.Contains(t, body, problem, ask.name)
		if ask.name == "action" {
			assert.Contains(t, body, `hx-swap-oob="beforeend"`, "the form of an action swaps nothing, so the refusal is a toast")
			assert.Contains(t, body, "fleet-toast--error")
			assert.Empty(t, header.Get("X-Fleet-Selection-Done"), "a refused action leaves the rows ticked")
		}
		if ask.name == "console" {
			assert.Contains(t, body, "fleet-terminal-entry", "the terminal shows only an entry")
		}
	}
	web.requireEntry(t, false)
}

// requireServed asks every fleet route and a page of the YANG editor, and
// requires the answer of a served interface and the Fleet entry.
func (web *fleetWeb) requireServed(t *testing.T) {
	t.Helper()
	for index := range fleetAsks {
		ask := &fleetAsks[index]
		status, _, body := web.ask(t, ask)
		assert.Equal(t, ask.served, status, "%s: %s", ask.name, body)
		assert.NotContains(t, body, "so it serves no fleet page", ask.name)
	}
	web.requireEntry(t, true)
}

// requireEntry requires that the portal services and the menu of a page both
// hold Fleet, or that neither does.
func (web *fleetWeb) requireEntry(t *testing.T, listed bool) {
	t.Helper()
	isFleet := func(service zeweb.PortalService) bool { return service.Key == "fleet" }
	assert.Equal(t, listed, slices.ContainsFunc(zeweb.PortalServices(), isFleet))

	status, _, page := web.ask(t, &fleetAsk{method: http.MethodGet, path: "/show/"})
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, listed, strings.Contains(page, `href="/fleet/"`), "the menu of /show/")
}

// TestFleetDeactivatedClientIsNoDevice reads configurations as a start and a
// reload do.
//
// VALIDATES: a client counts as declared, and a deactivated one does not.
// PREVENTS: fleet pages with no device on a hub whose one client is switched off.
// MUTATION: count a client in fleetDevicesDeclared from the text alone.
func TestFleetDeactivatedClientIsNoDevice(t *testing.T) {
	active, err := zeconfig.LoadConfig(fleetDeclaresEdge, "config.conf", nil)
	require.NoError(t, err)
	require.NoError(t, fleetDevicesDeclared(active.Tree))

	off, err := zeconfig.LoadConfig(strings.Replace(fleetDeclaresEdge, "client edge-01", "inactive: client edge-01", 1), "config.conf", nil)
	require.NoError(t, err)
	require.ErrorContains(t, fleetDevicesDeclared(off.Tree), fleetNoDeviceProblem)
}

// TestFleetServedOnlyWithDeclaredDevices asks one running web server for every
// kind of fleet route and for the portal menu, while the accepted configuration
// changes: none yet, no client, the first client, and the last client removed.
//
// VALIDATES: AC-20, but for the mode switch. A Ze that declares no device answers
// 404 with the reason on every fleet route and lists no Fleet entry, and one that
// declares a device serves them, with no restart. With no accepted configuration
// the message names the missing daemon and says nothing about devices, though the
// stored configuration declares one. A configuration is read once, however many
// requests ask at the same time.
// PREVENTS: a route the check forgets, an empty estate on a Ze that manages no
// device, an answer kept over a reload, and a refused action nobody sees.
// MUTATION: build a route in mustRegisterRoute without whileServed; leave
// Available out of the portal entry; answer declaration.refusal in served without
// comparing the tree; judge the tree at each call; answer the refusal of no device
// for a nil tree; leave refused out of the action route.
func TestFleetServedOnlyWithDeclaredDevices(t *testing.T) {
	previous := acceptedConfigTree.Swap(nil)
	t.Cleanup(func() { acceptedConfigTree.Store(previous) })
	startFleetRegistry(t)
	judged := countFleetJudgments(t)
	web := startFleetWeb(t)

	web.requireRefused(t, fleetNoConfigurationProblem)
	status, _, body := web.ask(t, &fleetAsks[0])
	assert.Equal(t, http.StatusNotFound, status)
	assert.Contains(t, body, "ze start --web 3443")
	assert.NotContains(t, body, "declares no managed device")
	require.Zero(t, judged.Load(), "there is no configuration to read")

	acceptFleetConfiguration(t, fleetDeclaresNone)
	web.requireRefused(t, fleetNoDeviceProblem)
	_, _, body = web.ask(t, &fleetAsks[0])
	assert.Contains(t, body, "set bus hub server <server> client <device> secret <secret>")
	require.EqualValues(t, 1, judged.Load())

	acceptFleetConfiguration(t, fleetDeclaresEdge)
	var asking sync.WaitGroup
	for range 8 {
		asking.Go(func() {
			answered, _, _ := web.ask(t, &fleetAsks[0])
			assert.Equal(t, http.StatusOK, answered)
		})
	}
	asking.Wait()
	web.requireServed(t)
	require.EqualValues(t, 2, judged.Load(), "one reload, one more reading")

	acceptFleetConfiguration(t, fleetDeclaresNone)
	web.requireRefused(t, fleetNoDeviceProblem)
	require.EqualValues(t, 3, judged.Load())
}
