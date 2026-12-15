package lg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/env"
)

// errUnknownCommand is what the daemon's dispatcher answers for a command no
// YANG module declares. mockDispatch returns it for every command outside the
// table below, so a handler asking for a command that does not exist meets the
// same failure here that it meets on a live router.
var errUnknownCommand = errors.New("unknown command")

// mockDispatch returns a dispatcher that returns fixed JSON for known commands.
// Each fixed JSON payload rides the unified envelope as RawJSON, so the looking
// glass renders identical bytes at its edge via CommandDispatcher.JSON.
func mockDispatch() CommandDispatcher {
	return func(_ context.Context, _ plugin.CallerIdentity, cmd string) (*plugin.Response, error) {
		var out string
		switch {
		case cmd == cmdBGPOverview:
			// Match handleBgpOverview's encoded answer, including numeric AS
			// and count values, address, and duration-string uptime. The peer
			// session adds routes-received (addSessionRoutesReceived), the RIB
			// adds routes-accepted and routes-sent (mergeRibRouteCounts), and
			// no producer writes a filtered count.
			out = `{"router-id":"1.2.3.4","local-as":65000,"uptime":"1h0m0s","peers-configured":1,"peers-established":1,"peers-not-established":0,"peers-admin-down":0,` +
				`"peers":[{"name":"peer1","address":"10.0.0.1","remote-as":65001,"description":"","group":"","peer-type":"external",` +
				`"accept":false,"connect":false,"connect-retry-counter":0,"flap-count":0,"router-id":"0.0.0.0",` +
				`"capabilities":{"asn4":false,"enhanced-route-refresh":false,"extended-message":false,"negotiation-complete":false,"route-refresh":false},` +
				`"messages":{"received":{"eor":0,"keepalives":0,"notifications":0,"opens":0,"route-refresh":0,"total":0,"updates":0},` +
				`"sent":{"eor":0,"keepalives":0,"notifications":0,"opens":0,"route-refresh":0,"total":0,"updates":0}},` +
				`"statistics":{"eor-received":0,"eor-sent":0,"keepalives-received":0,"keepalives-sent":0,` +
				`"rate-keepalives-received":0,"rate-keepalives-sent":0,"rate-updates-received":0,"rate-updates-sent":0,"updates-received":0,"updates-sent":0},` +
				`"timers":{"connect-retry":0,"keepalive":0,"receive-hold-time":0,"send-hold-time":0},` +
				`"bgp-version":4,"local-as":65000,"administrative-down":false,"connections-established":1,` +
				`"state":"established","peer-state":"established","state-reason":"none",` +
				`"established-at":"2026-01-15T10:00:00Z","state-changed":"2026-01-15T10:00:00Z",` +
				`"last-error":"","uptime":"1h0m0s","up-down":"1h0m0s",` +
				`"updates-received":0,"updates-sent":0,"keepalives-received":0,"keepalives-sent":0,` +
				`"eor-received":0,"eor-sent":0,"connections-dropped":0,` +
				`"routes-received":100,"routes-accepted":100,"routes-sent":50}]}`
		case cmd == cmdShowVersion:
			out = `{"version":"ze test (built 2026-01-01)"}`
		case cmd == cmdShowUptime:
			out = `{"start-time":"2026-01-01T00:00:00Z","uptime":"1h0m0s"}`
		case cmd == cmdShowReloadStatus:
			out = `{"generation":1,"last-outcome":"applied","last-reload-at":"2026-03-01T12:00:00Z"}`
		case cmd == cmdShowBMPPeers:
			// What peersCommand (bgp/plugins/bmp/state.go) answers while it
			// monitors no peer. Without this arm the protocols/bmp golden
			// captured a refusal of a command the daemon serves.
			out = `{"peers":[]}`
		case strings.HasPrefix(cmd, "show bgp rib | limit protocol bmp | limit peer "):
			// The rows showProtocolPipeline (bgp/plugins/rib/rib_inject.go)
			// answers for one BMP-monitored peer. Ahead of the generic arm
			// below so BMP peer keys bypass the fixed peer selector check while
			// retired forms such as `show bgp rib protocol bmp ...` still fail.
			out = fakeRouteRowsAnswer
		case cmd == "show bgp rib", strings.HasPrefix(cmd, "show bgp rib "):
			// The answers bgp-rib produces, and the spellings it refuses
			// (ribfake_test.go).
			out = fakeRIBAnswer(cmd)
		default:
			// The daemon refuses a command it does not serve by returning an
			// error, which is what the looking glass met on the live router
			// while it asked for `bgp status`. Answering an error envelope
			// here instead would have hidden that: query returns this one as
			// an error, so only this one exercises the dispatch failure path.
			return nil, errUnknownCommand
		}
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(out)), nil
	}
}

// doGet sends a GET request with context and returns the response.
func doGet(t *testing.T, client *http.Client, url string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatalf("NewRequest %s: %v", url, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	return resp
}

// doPost sends a POST form request with context and returns the response.
func doPost(t *testing.T, client *http.Client, url, formData string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url, strings.NewReader(formData))
	if err != nil {
		t.Fatalf("NewRequest POST %s: %v", url, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return resp
}

func startTestServer(t *testing.T) (*LGServer, string, *http.Client) {
	t.Helper()

	srv, err := NewLGServer(LGConfig{
		ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
		Dispatch:    mockDispatch(),
		AuthMode:    "open",
	})
	if err != nil {
		t.Fatalf("NewLGServer: %v", err)
	}

	go func() {
		_ = srv.ListenAndServe(context.Background())
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := srv.WaitReady(ctx); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	return srv, "http://" + srv.Address(), client
}

func TestNewLGServer(t *testing.T) {
	// VALIDATES: AC-1 -- server created with config.
	// PREVENTS: nil dispatcher or empty address accepted.
	srv, err := NewLGServer(LGConfig{
		ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
		Dispatch:    mockDispatch(),
		AuthMode:    "open",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if srv == nil {
		t.Fatal("expected non-nil server")
	}
}

func TestNewLGServerRequiresAddr(t *testing.T) {
	// VALIDATES: validation rejects empty address.
	_, err := NewLGServer(LGConfig{
		Dispatch: mockDispatch(),
	})
	if err == nil {
		t.Fatal("expected error for empty listen address")
	}
}

func TestNewLGServerRequiresDispatch(t *testing.T) {
	// VALIDATES: validation rejects nil dispatcher.
	_, err := NewLGServer(LGConfig{
		ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
	})
	if err == nil {
		t.Fatal("expected error for nil dispatcher")
	}
}

func TestLGServerDisabled(t *testing.T) {
	// VALIDATES: AC-2 -- no config means no server.
	// PREVENTS: server started without config.
	_, err := NewLGServer(LGConfig{})
	if err == nil {
		t.Fatal("expected error when config is empty")
	}
}

func TestLGServerPlainHTTP(t *testing.T) {
	// VALIDATES: AC-4 -- server uses plain HTTP when TLS is false.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/api/looking-glass/status")
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
}

func TestLGServerTLSRequiresCert(t *testing.T) {
	// VALIDATES: AC-3 -- TLS enabled without cert fails.
	_, err := NewLGServer(LGConfig{
		ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0", TLS: true}},
		Dispatch:    mockDispatch(),
	})
	if err == nil {
		t.Fatal("expected error for TLS without cert/key")
	}
}

func TestLGServerRouting(t *testing.T) {
	// VALIDATES: AC-5, AC-6 -- mux routes to correct handlers.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	tests := []struct {
		path       string
		wantStatus int
		wantCT     string
	}{
		{"/api/looking-glass/status", 200, "application/json"},
		{"/api/looking-glass/protocols/bgp", 200, "application/json"},
		{"/api/looking-glass/routes/protocol/peer1", 200, "application/json"},
		{"/api/looking-glass/routes/table/ipv4%2Funicast", 200, "application/json"},
		{"/api/looking-glass/routes/search?prefix=10.0.0.0/24", 200, "application/json"},
		{"/api/looking-glass/protocols/short", 200, "application/json"},
		{"/api/looking-glass/routes/peer/10.0.0.1", 200, "application/json"},
		{"/api/looking-glass/routes/export/peer1", 200, "application/json"},
		{"/api/looking-glass/routes/noexport/peer1", 200, "application/json"},
		{"/api/looking-glass/routes/count/protocol/peer1", 200, "application/json"},
		{"/api/looking-glass/routes/prefix?prefix=10.0.0.0/24", 200, "application/json"},
		{"/api/looking-glass/nonexistent", 404, "application/json"},
		{"/lg/peers", 200, "text/html"},
		{"/lg/lookup", 200, "text/html"},
		{"/lg/search", 200, "text/html"},
		{"/lg/peer/peer1", 200, "text/html"},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			resp := doGet(t, client, base+tt.path)
			defer resp.Body.Close() //nolint:errcheck // test cleanup

			if resp.StatusCode != tt.wantStatus {
				body, _ := io.ReadAll(resp.Body)
				t.Errorf("status = %d, want %d (body: %s)", resp.StatusCode, tt.wantStatus, string(body))
			}

			ct := resp.Header.Get("Content-Type")
			if !strings.Contains(ct, tt.wantCT) {
				t.Errorf("Content-Type = %q, want containing %q", ct, tt.wantCT)
			}
		})
	}
}

func TestLGServerGracefulShutdown(t *testing.T) {
	// VALIDATES: AC-7 -- graceful shutdown completes.
	srv, _, _ := startTestServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func TestAPIStatusResponse(t *testing.T) {
	// VALIDATES: AC-1 -- status returns router_id, server_time, version.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/api/looking-glass/status")
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}

	status, ok := result["status"].(map[string]any)
	if !ok {
		t.Fatal("missing status field")
	}

	for _, key := range []string{"router_id", "server_time", "version"} {
		if _, ok := status[key]; !ok {
			t.Errorf("missing key %q in status response", key)
		}
	}
}

func TestAPIProtocolsResponse(t *testing.T) {
	// VALIDATES: AC-2 -- protocols returns peer list with expected fields.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/api/looking-glass/protocols/bgp")
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}

	protocols, ok := result["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols field")
	}

	if len(protocols) == 0 {
		t.Fatal("expected at least one protocol entry")
	}

	for _, v := range protocols {
		peer, ok := v.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"state", "neighbor_address", "neighbor_as"} {
			if _, ok := peer[key]; !ok {
				t.Errorf("missing key %q in protocol entry", key)
			}
		}
	}
}

func TestAPIRoutesResponse(t *testing.T) {
	// VALIDATES: AC-3 -- routes returns expected fields.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/api/looking-glass/routes/protocol/peer1")
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}

	routes, ok := result["routes"].([]any)
	if !ok || len(routes) == 0 {
		t.Fatal("expected routes array with entries")
	}

	route, ok := routes[0].(map[string]any)
	if !ok {
		t.Fatal("route is not a map")
	}

	for _, key := range []string{"network", "gateway", "bgp"} {
		if _, ok := route[key]; !ok {
			t.Errorf("missing key %q in route", key)
		}
	}
}

func TestAPIUnknownPath(t *testing.T) {
	// VALIDATES: AC-10 -- unknown API path returns 404 JSON.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/api/looking-glass/nonexistent")
	defer resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}

	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

func TestAPIContentType(t *testing.T) {
	// VALIDATES: AC-7 -- all API responses have application/json Content-Type.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	endpoints := []string{
		"/api/looking-glass/status",
		"/api/looking-glass/protocols/bgp",
		"/api/looking-glass/routes/protocol/peer1",
	}

	for _, ep := range endpoints {
		resp := doGet(t, client, base+ep)
		ct := resp.Header.Get("Content-Type")
		resp.Body.Close() //nolint:errcheck // test cleanup
		if !strings.Contains(ct, "application/json") {
			t.Errorf("%s: Content-Type = %q, want application/json", ep, ct)
		}
	}
}

func TestHTMXFragmentVsFullPage(t *testing.T) {
	// VALIDATES: AC-9, AC-10 from lg-3 -- HX-Request returns fragment.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	// Full page request (no HX-Request header).
	resp := doGet(t, client, base+"/lg/peers")
	fullBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close() //nolint:errcheck // test cleanup

	// the doctype is matched case-insensitively because templ
	// lowercases it unconditionally (generateDocType, in the vendored
	// generator). A doctype is case-insensitive in HTML, and the assertion is
	// about a full page carrying one at all.
	if !strings.Contains(strings.ToLower(string(fullBody)), "<!doctype html>") {
		t.Error("full page response should contain a doctype")
	}

	// Fragment request (with HX-Request header).
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, base+"/lg/peers", http.NoBody)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("HX-Request", "true")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("GET with HX-Request: %v", err)
	}
	fragBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close() //nolint:errcheck // test cleanup

	if strings.Contains(strings.ToLower(string(fragBody)), "<!doctype html>") {
		t.Error("fragment response should NOT contain a doctype")
	}
}

func TestUILookupRedirect(t *testing.T) {
	// VALIDATES: GET /lg/lookup redirects to /lg/search.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	// Don't follow redirects.
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}

	resp := doGet(t, client, base+"/lg/lookup")
	resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusFound {
		t.Errorf("status = %d, want 302", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if loc != "/lg/search" {
		t.Errorf("Location = %q, want /lg/search", loc)
	}
}

func TestUISearchPrefixPost(t *testing.T) {
	// VALIDATES: POST /lg/search with prefix filter returns results.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doPost(t, client, base+"/lg/search", "prefix=10.0.0.0/24")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(string(body), "10.0.0.0/24") {
		t.Error("response should contain the queried prefix")
	}
}

func TestUISearchASPathPost(t *testing.T) {
	// VALIDATES: POST /lg/search with aspath filter returns results.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doPost(t, client, base+"/lg/search", "aspath=65001")
	resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

func TestUISearchCommunityPost(t *testing.T) {
	// VALIDATES: POST /lg/search with community filter returns results.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doPost(t, client, base+"/lg/search", "community=65000:100")
	resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

func TestUISearchStackedFilters(t *testing.T) {
	// VALIDATES: POST /lg/search with multiple filters stacked.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doPost(t, client, base+"/lg/search", "prefix=10.0.0.0/24&aspath=65001&family=ipv4/unicast")
	resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
}

func TestUISearchNoFilters(t *testing.T) {
	// VALIDATES: POST /lg/search with no filters returns error (not 400, rendered in-page).
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doPost(t, client, base+"/lg/search", "prefix=&aspath=&community=")
	resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200 (error rendered in-page)", resp.StatusCode)
	}
}

func TestAPIRoutesFilteredEndpoint(t *testing.T) {
	// VALIDATES: /api/looking-glass/routes/filtered/{name} returns JSON.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/api/looking-glass/routes/filtered/peer1")
	resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

func TestGraphEndpoint(t *testing.T) {
	// VALIDATES: /lg/graph returns SVG.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/lg/graph?prefix=10.0.0.0/24")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "image/svg+xml") {
		t.Errorf("Content-Type = %q, want image/svg+xml", ct)
	}
	if !strings.Contains(string(body), "<svg") {
		t.Error("response should contain SVG element")
	}
}

func TestGraphEndpointMissingPrefix(t *testing.T) {
	// VALIDATES: /lg/graph without prefix returns 400.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/lg/graph")
	resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

// TestAssetsServeTheHtmxLicence asks whether the looking glass, on its own
// listener, serves htmx's licence beside htmx, byte for byte as the vendored
// copy holds it (spec thanks-third-party-credits AC-15). Method: GET
// /lg/assets/htmx.LICENSE and compare the body with
// third_party/web/htmx/htmx.LICENSE.
func TestAssetsServeTheHtmxLicence(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("..", "..", "..", "third_party", "web", "htmx", "htmx.LICENSE"))
	if err != nil {
		t.Fatalf("read the vendored licence: %v", err)
	}
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/lg/assets/htmx.LICENSE")
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close() //nolint:errcheck // test cleanup
	if err != nil {
		t.Fatalf("read the answer: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if !bytes.Equal(body, want) {
		t.Errorf("served %d bytes that differ from the vendored %d", len(body), len(want))
	}
}

func TestAssetsCSS(t *testing.T) {
	// VALIDATES: /lg/assets/style.css returns CSS.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/lg/assets/style.css")
	resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/css") {
		t.Errorf("Content-Type = %q, want text/css", ct)
	}
}

func TestAssetsCSSKeepsOperatorErrorLineBreaks(t *testing.T) {
	// VALIDATES: the served stylesheet keeps the line breaks of an operator
	// error in both places the looking glass shows one: the search page's error
	// banner and the message of the refusal fragment (internal/core/errorfragment).
	// opererr.Error writes what went wrong, why and the fix on three lines, and
	// HTML collapses a line break to a space.
	// PREVENTS: the three lines of a refusal reaching the operator as one
	// run-on sentence, which the web UI's error surfaces already avoid.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/lg/assets/style.css")
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close() //nolint:errcheck // test cleanup
	if err != nil {
		t.Fatalf("read stylesheet: %v", err)
	}

	for _, selector := range []string{".error-banner", ".error-fragment-message"} {
		if !cssRuleDeclares(string(body), selector, "white-space: pre-wrap") {
			t.Errorf("no rule for %s declares white-space: pre-wrap, so its line breaks collapse", selector)
		}
	}
}

// cssRuleDeclares reports whether a top-level rule whose selector list names
// selector carries declaration. Comments are removed first, so a declaration
// that is only mentioned in a comment does not count. A rule nested in an
// at-rule (@media) is not read: it applies only under its condition.
func cssRuleDeclares(css, selector, declaration string) bool {
	var plain strings.Builder
	for {
		start := strings.Index(css, "/*")
		if start < 0 {
			plain.WriteString(css)
			break
		}
		plain.WriteString(css[:start])
		end := strings.Index(css[start+2:], "*/")
		if end < 0 {
			break
		}
		css = css[start+2+end+2:]
	}

	rest := plain.String()
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			return false
		}
		closing := strings.IndexByte(rest[open:], '}')
		if closing < 0 {
			return false
		}
		head := rest[:open]
		if last := strings.LastIndexByte(head, '}'); last >= 0 {
			head = head[last+1:]
		}
		block := rest[open+1 : open+closing]
		for name := range strings.SplitSeq(head, ",") {
			if strings.TrimSpace(name) == selector && strings.Contains(block, declaration) {
				return true
			}
		}
		rest = rest[open+closing+1:]
	}
}

func TestAssetsUnknown(t *testing.T) {
	// VALIDATES: /lg/assets/unknown returns 404.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/lg/assets/evil.js")
	resp.Body.Close() //nolint:errcheck // test cleanup

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestSecurityHeaders(t *testing.T) {
	// VALIDATES: security headers present on all responses.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/api/looking-glass/status")
	resp.Body.Close() //nolint:errcheck // test cleanup

	headers := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "no-referrer",
	}
	for name, want := range headers {
		got := resp.Header.Get(name)
		if got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}

	csp := resp.Header.Get("Content-Security-Policy")
	if csp == "" {
		t.Error("missing Content-Security-Policy header")
	}

	zeVer := resp.Header.Get("X-Ze-Version")
	if zeVer == "" {
		t.Error("missing X-Ze-Version header")
	}
	if !strings.Contains(zeVer, "ze/") {
		t.Errorf("X-Ze-Version must start with ze/ prefix, got %q", zeVer)
	}
}

func TestRouteDetailValidation(t *testing.T) {
	// VALIDATES: /lg/route/detail validates prefix parameter.
	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	// Missing prefix.
	resp := doGet(t, client, base+"/lg/route/detail")
	resp.Body.Close() //nolint:errcheck // test cleanup
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("missing prefix: status = %d, want 400", resp.StatusCode)
	}

	// Invalid prefix (injection attempt).
	resp = doGet(t, client, base+"/lg/route/detail?prefix=10.0.0.0/24%20rm%20-rf")
	resp.Body.Close() //nolint:errcheck // test cleanup
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("injection attempt: status = %d, want 400", resp.StatusCode)
	}
}

// TestLGServer_MultiListener verifies that every address in LGConfig.ListenAddrs
// is bound, Addresses() reports every bound ip:port, and both endpoints serve
// the same mux concurrently.
//
// VALIDATES: AC-2 (LG config with two server entries binds both endpoints).
// VALIDATES: AC-14 (Shutdown closes every listener).
// PREVENTS: Regression where a multi-listener binder silently serves only the
// first endpoint.
func TestLGServer_MultiListener(t *testing.T) {
	srv, err := NewLGServer(LGConfig{
		ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}, {Addr: "127.0.0.1:0"}},
		Dispatch:    mockDispatch(),
		AuthMode:    "open",
	})
	if err != nil {
		t.Fatalf("NewLGServer: %v", err)
	}

	go func() {
		_ = srv.ListenAndServe(context.Background())
	}()

	readyCtx, readyCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer readyCancel()
	if err := srv.WaitReady(readyCtx); err != nil {
		t.Fatalf("WaitReady: %v", err)
	}

	addrs := srv.Addresses()
	if len(addrs) != 2 {
		t.Fatalf("Addresses() returned %d entries, want 2", len(addrs))
	}
	if addrs[0] == addrs[1] {
		t.Fatalf("two listeners must bind distinct ports, got %q twice", addrs[0])
	}

	// Both endpoints should serve the status endpoint successfully.
	client := &http.Client{Timeout: 5 * time.Second}
	for i, addr := range addrs {
		resp := doGet(t, client, "http://"+addr+"/api/looking-glass/status")
		if resp.StatusCode != http.StatusOK {
			t.Errorf("listener %d (%s): status = %d, want 200", i, addr, resp.StatusCode)
		}
		resp.Body.Close() //nolint:errcheck // test cleanup
	}

	// Graceful shutdown should close both listeners.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

// TestLGServer_BindFailureClosesPartialListeners verifies that when the
// second listen address fails to bind, the first successfully-bound listener
// is closed and ListenAndServe returns the bind error.
//
// VALIDATES: AC-15 (fail-fast on partial bind).
// PREVENTS: N-1 listeners live after a bind failure.
func TestLGServer_BindFailureClosesPartialListeners(t *testing.T) {
	// Squat on a port so the second bind fails.
	var lc net.ListenConfig
	squatter, err := lc.Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("squatter bind: %v", err)
	}
	defer squatter.Close() //nolint:errcheck // test cleanup
	squattedAddr := squatter.Addr().String()

	srv, err := NewLGServer(LGConfig{
		ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}, {Addr: squattedAddr}},
		Dispatch:    mockDispatch(),
	})
	if err != nil {
		t.Fatalf("NewLGServer: %v", err)
	}

	err = srv.ListenAndServe(context.Background())
	if err == nil {
		t.Fatal("ListenAndServe must fail when any bind fails")
	}
	if !strings.Contains(err.Error(), "bind") || !strings.Contains(err.Error(), squattedAddr) {
		t.Errorf("error must name the failing address; got: %v", err)
	}
}

// TestLGVersionHeaderSuppressed verifies that `hide-version true` keeps the
// build banner off a looking-glass response, and that the other security
// headers the middleware owns still reach the client.
//
// VALIDATES: AC-2 (the looking glass omits X-Ze-Version when hidden), AC-4
// (the other security headers survive suppression), AC-5 (no Server banner).
// PREVENTS: one server honoring the toggle while the other still publishes the
// build, which is the whole leak the toggle exists to close.
func TestLGVersionHeaderSuppressed(t *testing.T) {
	t.Setenv("ze.hide-version", "true")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/api/looking-glass/status")
	resp.Body.Close() //nolint:errcheck // test cleanup

	if got := resp.Header.Get("X-Ze-Version"); got != "" {
		t.Errorf("X-Ze-Version = %q, want absent when hide-version is true", got)
	}
	if got := resp.Header.Get("Server"); got != "" {
		t.Errorf("Server = %q, want no Server banner", got)
	}

	survivors := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "no-referrer",
	}
	for name, want := range survivors {
		if got := resp.Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if resp.Header.Get("Content-Security-Policy") == "" {
		t.Error("missing Content-Security-Policy header")
	}
}

// TestLGVersionHeaderPresentByDefault verifies that a looking glass with no
// hide-version setting keeps today's behavior and sends the banner.
//
// VALIDATES: AC-3 (default response carries X-Ze-Version unchanged).
// PREVENTS: the opt-in hardening becoming the default on the public surface.
func TestLGVersionHeaderPresentByDefault(t *testing.T) {
	t.Setenv("ze.hide-version", "")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	srv, base, client := startTestServer(t)
	defer func() { _ = srv.Shutdown(context.Background()) }()

	resp := doGet(t, client, base+"/api/looking-glass/status")
	resp.Body.Close() //nolint:errcheck // test cleanup

	if got := resp.Header.Get("X-Ze-Version"); !strings.Contains(got, "ze/") {
		t.Errorf("X-Ze-Version = %q, want the ze/ banner by default", got)
	}
}
