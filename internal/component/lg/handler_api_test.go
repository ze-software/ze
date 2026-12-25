package lg

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
)

// realSummaryJSON is the exact payload handleBgpSummary emits, as
// LGServer.query returns it: the aggregates and the peer rows as siblings at
// the top level, the peer IP under "address" (not "peer-address"), and uptime
// as a Go duration string (not a number).
//
// Producer: internal/component/bgp/plugins/cmd/peer/summary.go, handleBgpOverview (bare `show bgp`).
// Keep this in sync with that handler -- it is the contract this transform
// consumes in production.
const realSummaryJSON = `{` +
	`"router-id":"10.0.0.1","local-as":65000,"uptime":"1h2m3s",` +
	`"peers-configured":1,"peers-established":1,"peers":[{` +
	`"address":"192.0.2.1","name":"peer1","description":"transit","group":"upstreams",` +
	`"remote-as":65001,"peer-type":"external","state":"established",` +
	`"state-changed":"2026-07-15T10:30:00Z","last-error":"Cease/Administrative Shutdown",` +
	`"uptime":"6m10s","updates-received":10,"updates-sent":5,` +
	`"keepalives-received":100,"keepalives-sent":50,` +
	`"routes-received":64,"routes-accepted":60,"routes-sent":50,` +
	`"eor-received":1,"eor-sent":1,"connections-dropped":0}]}`

// TestTransformProtocolsRealSummaryShape feeds transformProtocols the payload
// the engine actually produces, rather than a hand-built map.
//
// VALIDATES: peers are found at the top-level "peers" key; the peer is keyed
// and addressed from "address"; uptime is a number of seconds.
// PREVENTS: the /api/looking-glass/protocols/bgp endpoint returning an empty
// protocols map. The two sides once disagreed about where the rows live, so
// every peer was dropped and Alice-LG saw no sessions at all.
func TestTransformProtocolsRealSummaryShape(t *testing.T) {
	var ze map[string]any
	if err := json.Unmarshal([]byte(realSummaryJSON), &ze); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	bw := transformProtocols(ze)

	protocols, ok := bw["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols map")
	}
	if len(protocols) != 1 {
		t.Fatalf("protocols has %d entries, want 1 (peers were dropped)", len(protocols))
	}

	peer, ok := protocols["peer1"].(map[string]any)
	if !ok {
		t.Fatal("missing peer1 in protocols")
	}

	if got, _ := peer["neighbor_address"].(string); got != "192.0.2.1" {
		t.Errorf("neighbor_address = %q, want %q", got, "192.0.2.1")
	}
	// neighbor_as is a uint32, not the float64 every other numeric field of
	// this handler carries. An AS number is an integer identifier, and
	// setNeighborAS reads it as one (asn.FromJSON).
	if got, _ := peer["neighbor_as"].(uint32); got != 65001 {
		t.Errorf("neighbor_as = %v, want 65001", peer["neighbor_as"])
	}
	// "6m10s" -> 370 seconds. Alice-LG expects a number, not the raw string.
	if got, _ := peer["uptime"].(float64); got != 370 {
		t.Errorf("uptime = %v, want 370", got)
	}
}

// TestTransformProtocolsStateChangedAndLastError verifies the two fields that
// handleBgpSummary now emits reach the birdwatcher output.
//
// VALIDATES: state_changed and last_error are populated from the real payload
// (AC-6).
// PREVENTS: regressing to the state where transformProtocols read `state-changed`
// and `last-error` that no producer emitted, so Alice-LG showed a blank "since"
// and never said why a peer went down.
func TestTransformProtocolsStateChangedAndLastError(t *testing.T) {
	var ze map[string]any
	if err := json.Unmarshal([]byte(realSummaryJSON), &ze); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	bw := transformProtocols(ze)

	protocols, ok := bw["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols map")
	}
	peer, ok := protocols["peer1"].(map[string]any)
	if !ok {
		t.Fatal("missing peer1 in protocols")
	}

	if got, _ := peer["state_changed"].(string); got != "2026-07-15T10:30:00Z" {
		t.Errorf("state_changed = %q, want %q", got, "2026-07-15T10:30:00Z")
	}
	if got, _ := peer["last_error"].(string); got != "Cease/Administrative Shutdown" {
		t.Errorf("last_error = %q, want %q", got, "Cease/Administrative Shutdown")
	}
}

// TestTransformProtocolsRouteCountsFromRealSummary verifies the birdwatcher
// route-count fields are populated from the summary's per-peer keys.
//
// VALIDATES: AC-7 — routes_received comes from routes-received (the peer
// session's count before import policy) and routes_imported from
// routes-accepted (the Adj-RIB-In size after it, birdwatcher-compat.md
// Sections 3.2 and 7.3), so routes_received exceeds routes_imported by the
// routes the import policy denied; routes_exported comes from routes-sent, and
// routes_filtered stays 0 (Ze does not retain filtered routes).
// PREVENTS: the endpoint reporting all-zero route counts, which is what it did
// before summary.go emitted the keys (the consumer was always wired).
func TestTransformProtocolsRouteCountsFromRealSummary(t *testing.T) {
	var ze map[string]any
	if err := json.Unmarshal([]byte(realSummaryJSON), &ze); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	bw := transformProtocols(ze)
	protocols, ok := bw["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols map")
	}
	peer, ok := protocols["peer1"].(map[string]any)
	if !ok {
		t.Fatal("missing peer1 in protocols")
	}

	if got, _ := peer["routes_received"].(float64); got != 64 {
		t.Errorf("routes_received = %v, want 64, the row's routes-received", got)
	}
	if got, _ := peer["routes_imported"].(float64); got != 60 {
		t.Errorf("routes_imported = %v, want 60", got)
	}
	if got, _ := peer["routes_exported"].(float64); got != 50 {
		t.Errorf("routes_exported = %v, want 50", got)
	}
	if got, _ := peer["routes_filtered"].(float64); got != 0 {
		t.Errorf("routes_filtered = %v, want 0 (Ze does not retain filtered routes)", got)
	}
}

// TestTransformProtocolsShortSinceFromRealSummary verifies the short format's
// `since` is populated from the same producer key.
//
// VALIDATES: AC-7.
// PREVENTS: /api/looking-glass/protocols returning peers with an empty `since`.
func TestTransformProtocolsShortSinceFromRealSummary(t *testing.T) {
	var ze map[string]any
	if err := json.Unmarshal([]byte(realSummaryJSON), &ze); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	bw := transformProtocolsShort(ze)

	protocols, ok := bw["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols map")
	}
	peer, ok := protocols["peer1"].(map[string]any)
	if !ok {
		t.Fatal("missing peer1 in protocols")
	}
	if got, _ := peer["since"].(string); got != "2026-07-15T10:30:00Z" {
		t.Errorf("since = %q, want %q", got, "2026-07-15T10:30:00Z")
	}
}

// TestTransformProtocolsShortRealSummaryShape is the short-format counterpart.
//
// VALIDATES: the short protocols endpoint finds peers at the top-level "peers".
// PREVENTS: /api/looking-glass/protocols returning an empty map for the same
// misplaced-rows reason as the full transform.
func TestTransformProtocolsShortRealSummaryShape(t *testing.T) {
	var ze map[string]any
	if err := json.Unmarshal([]byte(realSummaryJSON), &ze); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	bw := transformProtocolsShort(ze)

	protocols, ok := bw["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols map")
	}
	if len(protocols) != 1 {
		t.Fatalf("protocols has %d entries, want 1 (peers were dropped)", len(protocols))
	}

	peer, ok := protocols["peer1"].(map[string]any)
	if !ok {
		t.Fatal("missing peer1 in protocols")
	}
	if got, _ := peer["state"].(string); got != "established" {
		t.Errorf("state = %q, want %q", got, "established")
	}
}

const bgpSummaryReasonJSON = `{"peers":[
	{"name":"dial","address":"192.0.2.1","remote-as":65001,
	 "state":"idle","peer-state":"connecting","state-reason":"connect-refused",
	 "reason-detail":"dial tcp 192.0.2.1:179: connect: connection refused",
	 "next-retry":"2026-12-03T12:30:12Z","last-error":""},
	{"name":"shutdown","address":"192.0.2.2","remote-as":65002,
	 "state":"idle","peer-state":"idle-hold","state-reason":"operator-shutdown",
	 "reason-detail":"private maintenance note",
	 "last-error":"peer accepted no data for the write budget (no NOTIFICATION sent)"},
	{"name":"sent","address":"192.0.2.3","remote-as":65003,
	 "state":"idle","peer-state":"connecting","state-reason":"notification-sent",
	 "reason-detail":"Cease/Administrative Shutdown","last-error":"Cease/Administrative Shutdown"},
	{"name":"unsent","address":"192.0.2.4","remote-as":65004,
	 "state":"idle","peer-state":"connecting","state-reason":"notification-sent",
	 "reason-detail":"Cease/BFD Down (not sent)","last-error":"Cease/BFD Down (not sent)"},
	{"name":"healthy","address":"192.0.2.5","remote-as":65005,
	 "state":"established","peer-state":"established","state-reason":"none","last-error":""}
]}`

// VALIDATES: the full adapter copies the native state and exact last-error and
// reports the FSM state and reason code in info.
// PREVENTS: losing a fixed local close, a sent or unsent NOTIFICATION, or the
// explicit empty last_error, and exposing raw reason details in info.
func TestTransformProtocolsCarriesFSMStateAndReason(t *testing.T) {
	checkBGPProtocolReasons(t, transformProtocols(bgpSummaryReasonInput(t)), true)
}

// VALIDATES: the short adapter reports the same FSM state and reason code.
// PREVENTS: using the lifecycle state or publishing raw reason detail in info.
func TestTransformProtocolsShortCarriesFSMStateAndReason(t *testing.T) {
	checkBGPProtocolReasons(t, transformProtocolsShort(bgpSummaryReasonInput(t)), false)
}

// VALIDATES: both public protocol endpoints source their BGP rows from the
// native summary and publish the same safe info over HTTP.
// PREVENTS: exposing dial diagnostics or administrative text in the public API.
func TestAPIBGPProtocolsCarryFSMStateAndReason(t *testing.T) {
	dispatch := func(_ context.Context, _ plugin.CallerIdentity, cmd string) (*plugin.Response, error) {
		if cmd != cmdBGPOverview {
			return nil, errUnknownCommand
		}
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(bgpSummaryReasonJSON)), nil
	}
	for _, endpoint := range []struct {
		name string
		full bool
	}{
		{"bgp", true},
		{"short", false},
	} {
		t.Run(endpoint.name, func(t *testing.T) {
			target := "/api/looking-glass/protocols/" + endpoint.name
			rec := apiRequest(t, dispatch, target)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s: status %d, body %s", target, rec.Code, rec.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("GET %s: decode: %v", target, err)
			}
			checkBGPProtocolReasons(t, body, endpoint.full)
			for _, private := range []string{
				"dial tcp 192.0.2.1:179: connect: connection refused",
				"private maintenance note",
				"2026-12-03T12:30:12Z",
			} {
				if strings.Contains(rec.Body.String(), private) {
					t.Errorf("GET %s exposed %q", target, private)
				}
			}
		})
	}
}

// TestLookingGlassFilterDataWait publishes a peer that an import filter holds
// back.
//
// VALIDATES: both adapters answer the reason code in info.
// PREVENTS: the plugin's reason and fix, which can name internal lists, reaching
// the public API.
func TestLookingGlassFilterDataWait(t *testing.T) {
	const private = "no list for AS65001"
	summary := map[string]any{"peers": []any{map[string]any{
		"name": "wait1", "address": "192.0.2.9", "remote-as": float64(65001),
		"state": "idle", "peer-state": "idle-hold", "state-reason": "filter-data-wait", "reason-detail": private,
	}}}
	for name, answer := range map[string]map[string]any{
		"full": transformProtocols(summary), "short": transformProtocolsShort(summary),
	} {
		protocols, ok := answer["protocols"].(map[string]any)
		if !ok {
			t.Fatalf("%s: missing protocols object in %#v", name, answer)
		}
		if got := lgProtocol(t, protocols, "wait1")["info"]; got != "idle filter-data-wait" {
			t.Errorf("%s: info = %#v", name, got)
		}
		body, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(body), private) {
			t.Errorf("%s: the reason detail is published: %s", name, body)
		}
	}
}

// TestLookingGlassAddressWait publishes a peer whose local address is on no
// interface.
//
// VALIDATES: both adapters answer the reason code in info.
// PREVENTS: the reason detail, which names an address of this router, reaching
// the public API.
//
// MUTATION: write reason-detail into info beside state-reason, and the detail is
// published.
func TestLookingGlassAddressWait(t *testing.T) {
	const private = "no interface has the local address 192.0.2.1"
	summary := map[string]any{"peers": []any{map[string]any{
		"name": "wait1", "address": "192.0.2.9", "remote-as": float64(65001),
		"state": "idle", "peer-state": "idle-hold", "state-reason": "address-wait",
		"reason-detail": private + "; the peer starts when it is there",
	}}}
	for name, answer := range map[string]map[string]any{
		"full": transformProtocols(summary), "short": transformProtocolsShort(summary),
	} {
		protocols, ok := answer["protocols"].(map[string]any)
		if !ok {
			t.Fatalf("%s: missing protocols object in %#v", name, answer)
		}
		if got := lgProtocol(t, protocols, "wait1")["info"]; got != "idle address-wait" {
			t.Errorf("%s: info = %#v", name, got)
		}
		body, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(body), private) {
			t.Errorf("%s: the reason detail is published: %s", name, body)
		}
	}
}

func bgpSummaryReasonInput(t *testing.T) map[string]any {
	t.Helper()
	var summary map[string]any
	if err := json.Unmarshal([]byte(bgpSummaryReasonJSON), &summary); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	return summary
}

func checkBGPProtocolReasons(t *testing.T, answer map[string]any, full bool) {
	t.Helper()
	protocols, ok := answer["protocols"].(map[string]any)
	if !ok {
		t.Fatalf("missing protocols object in %#v", answer)
	}
	for _, want := range []struct {
		name      string
		state     string
		info      string
		lastError string
	}{
		{"dial", "idle", "idle connect-refused", ""},
		{"shutdown", "idle", "idle operator-shutdown",
			"peer accepted no data for the write budget (no NOTIFICATION sent)"},
		{"sent", "idle", "idle notification-sent", "Cease/Administrative Shutdown"},
		{"unsent", "idle", "idle notification-sent", "Cease/BFD Down (not sent)"},
		{"healthy", "established", "established none", ""},
	} {
		peer := lgProtocol(t, protocols, want.name)
		if got := peer["state"]; got != want.state {
			t.Errorf("%s state = %#v, want %q", want.name, got, want.state)
		}
		if got := peer["info"]; got != want.info {
			t.Errorf("%s info = %#v, want %q", want.name, got, want.info)
		}
		if full {
			if got := peer["last_error"]; got != want.lastError {
				t.Errorf("%s last_error = %#v, want %q", want.name, got, want.lastError)
			}
		}
	}
}

// TestUptimeSecondsFormats verifies uptime coercion across both producer shapes.
//
// VALIDATES: Go duration strings convert to seconds; numeric input passes through.
// PREVENTS: regressing to getNum's behavior, which had no string case and so
// silently returned 0 for every real engine response.
func TestUptimeSecondsFormats(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want float64
	}{
		{"duration string", "6m10s", 370},
		{"hours", "1h2m3s", 3723},
		{"zero", "0s", 0},
		{"numeric passthrough", float64(3600), 3600},
		{"unparseable", "not-a-duration", 0},
		{"missing", nil, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			peer := map[string]any{}
			if tc.in != nil {
				peer["uptime"] = tc.in
			}
			if got := uptimeSeconds(peer); got != tc.want {
				t.Errorf("uptimeSeconds(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestTransformStatusFields(t *testing.T) {
	// VALIDATES: birdwatcher status field mapping from the four engine answers.
	// PREVENTS: wrong field names or values in API response.
	bw := transformStatus("1.2.3.4", "26.14.11", "2026-01-01T00:00:00Z", "2026-03-01T12:00:00Z")

	status, ok := bw["status"].(map[string]any)
	if !ok {
		t.Fatal("missing status map")
	}

	checks := map[string]string{
		"router_id":     "1.2.3.4",
		"last_reboot":   "2026-01-01T00:00:00Z",
		"last_reconfig": "2026-03-01T12:00:00Z",
		"message":       "Ze BGP daemon",
		"version":       "26.14.11",
	}
	for key, want := range checks {
		got, _ := status[key].(string)
		if got != want {
			t.Errorf("status[%q] = %q, want %q", key, got, want)
		}
	}

	if _, ok := status["server_time"]; !ok {
		t.Error("missing server_time field")
	}
	if _, ok := status["current_server"]; !ok {
		t.Error("missing current_server field (required by Alice-LG)")
	}

	api, ok := bw["api"].(map[string]any)
	if !ok {
		t.Fatal("missing api map")
	}
	if api["Version"] != "Ze Looking Glass" {
		t.Errorf("api.Version = %v, want Ze Looking Glass", api["Version"])
	}
	if api["result_from_cache"] != false {
		t.Errorf("api.result_from_cache = %v, want false", api["result_from_cache"])
	}
}

func TestTransformProtocolsFields(t *testing.T) {
	// VALIDATES: birdwatcher protocol field mapping, including name fallback.
	// routes_received is the row's routes-received, the peer session's count
	// before import policy, and routes_imported the row's routes-accepted, the
	// Adj-RIB-In size after it: set apart at 120 and 100 so neither can be
	// read for the other.
	// PREVENTS: missing or wrong field values in peer list.
	ze := map[string]any{
		"peers": []any{
			map[string]any{
				"name":            "peer1",
				"peer-address":    "10.0.0.1",
				"remote-as":       float64(65001),
				"state":           "established",
				"state-changed":   "2026-01-15T10:00:00Z",
				"description":     "test peer",
				"last-error":      "hold timer expired",
				"routes-accepted": float64(100),
				"routes-received": float64(120),
				"routes-sent":     float64(50),
				"routes-filtered": float64(5),
				"uptime":          float64(3600),
			},
		},
	}

	bw := transformProtocols(ze)

	protocols, ok := bw["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols map")
	}

	peer, ok := protocols["peer1"].(map[string]any)
	if !ok {
		t.Fatal("missing peer1 in protocols")
	}

	strChecks := map[string]string{
		"bird_protocol":    "peer1",
		"state":            "established",
		"state_changed":    "2026-01-15T10:00:00Z",
		"neighbor_address": "10.0.0.1",
		"description":      "test peer",
		"last_error":       "hold timer expired",
		"table":            "master",
	}
	for key, want := range strChecks {
		got, _ := peer[key].(string)
		if got != want {
			t.Errorf("peer[%q] = %q, want %q", key, got, want)
		}
	}

	// neighbor_as is checked below rather than here: it is a uint32, for the
	// reason TestTransformProtocolsRealSummaryShape states.
	if got, _ := peer["neighbor_as"].(uint32); got != 65001 {
		t.Errorf("peer[\"neighbor_as\"] = %v, want 65001", peer["neighbor_as"])
	}

	numChecks := map[string]float64{
		"routes_received": 120,
		"routes_imported": 100,
		"routes_exported": 50,
		"routes_filtered": 5,
		"uptime":          3600,
	}
	for key, want := range numChecks {
		got, _ := peer[key].(float64)
		if got != want {
			t.Errorf("peer[%q] = %v, want %v", key, got, want)
		}
	}

	// Nested routes object for Alice-LG.
	routes, ok := peer["routes"].(map[string]any)
	if !ok {
		t.Fatal("missing nested routes object")
	}
	if routes["imported"] != float64(100) {
		t.Errorf("routes.imported = %v, want 100, the row's routes-accepted, not its routes-received", routes["imported"])
	}
	if routes["filtered"] != float64(5) {
		t.Errorf("routes.filtered = %v, want 5", routes["filtered"])
	}
	if routes["exported"] != float64(50) {
		t.Errorf("routes.exported = %v, want 50", routes["exported"])
	}
}

func TestTransformProtocolsNameFallback(t *testing.T) {
	// VALIDATES: peer without name uses peer-address as key.
	ze := map[string]any{
		"peers": []any{
			map[string]any{
				"peer-address": "10.0.0.1",
				"state":        "idle",
			},
		},
	}

	bw := transformProtocols(ze)
	protocols, _ := bw["protocols"].(map[string]any)

	if _, ok := protocols["10.0.0.1"]; !ok {
		t.Error("expected peer keyed by address when name is missing")
	}
}

func TestTransformProtocolsEmptyPeers(t *testing.T) {
	// VALIDATES: empty peer list produces empty protocols.
	ze := map[string]any{"peers": []any{}}
	bw := transformProtocols(ze)
	protocols, _ := bw["protocols"].(map[string]any)
	if len(protocols) != 0 {
		t.Errorf("expected 0 protocols, got %d", len(protocols))
	}
}

func TestTransformRoutesFields(t *testing.T) {
	// VALIDATES: birdwatcher route field mapping including nested bgp fields.
	// PREVENTS: wrong field names or values in route response.
	ze := map[string]any{
		"routes": []any{
			map[string]any{
				"prefix":           "10.0.0.0/24",
				"next-hop":         "10.0.0.1",
				"origin":           "igp",
				"as-path":          []any{float64(65001), float64(65002)},
				"local-preference": float64(100),
				"med":              float64(50),
				"community":        []any{"65000:100"},
				"large-community":  []any{"65000:0:100"},
				"peer-address":     "10.0.0.1",
			},
		},
	}

	bw := transformRoutes(ze, "fallback-peer")

	routes, ok := bw["routes"].([]any)
	if !ok || len(routes) != 1 {
		t.Fatalf("expected 1 route, got %v", bw["routes"])
	}

	route, _ := routes[0].(map[string]any)
	if route["network"] != "10.0.0.0/24" {
		t.Errorf("network = %v, want 10.0.0.0/24", route["network"])
	}
	if route["gateway"] != "10.0.0.1" {
		t.Errorf("gateway = %v, want 10.0.0.1", route["gateway"])
	}
	// from_protocol overridden by peer-address.
	if route["from_protocol"] != "10.0.0.1" {
		t.Errorf("from_protocol = %v, want 10.0.0.1 (override from peer-address)", route["from_protocol"])
	}
	// learnt_from from peer-address.
	if route["learnt_from"] != "10.0.0.1" {
		t.Errorf("learnt_from = %v, want 10.0.0.1", route["learnt_from"])
	}

	bgp, ok := route["bgp"].(map[string]any)
	if !ok {
		t.Fatal("missing bgp sub-map")
	}
	if bgp["origin"] != "igp" {
		t.Errorf("bgp.origin = %v, want igp", bgp["origin"])
	}
	if bgp["local_pref"] != float64(100) {
		t.Errorf("bgp.local_pref = %v, want 100", bgp["local_pref"])
	}
	if bgp["med"] != float64(50) {
		t.Errorf("bgp.med = %v, want 50", bgp["med"])
	}

	// Communities converted to integer-pair format.
	communities, ok := bgp["communities"].([]any)
	if !ok || len(communities) != 1 {
		t.Fatalf("expected 1 community, got %v", bgp["communities"])
	}
	comm, ok := communities[0].([]any)
	if !ok || len(comm) != 2 {
		t.Fatalf("community should be [int,int], got %v", communities[0])
	}
	if comm[0] != 65000 || comm[1] != 100 {
		t.Errorf("community = %v, want [65000, 100]", comm)
	}

	// Large communities converted to integer-triple format.
	largeCommunities, ok := bgp["large_communities"].([]any)
	if !ok || len(largeCommunities) != 1 {
		t.Fatalf("expected 1 large community, got %v", bgp["large_communities"])
	}
	lc, ok := largeCommunities[0].([]any)
	if !ok || len(lc) != 3 {
		t.Fatalf("large community should be [int,int,int], got %v", largeCommunities[0])
	}
	if lc[0] != 65000 || lc[1] != 0 || lc[2] != 100 {
		t.Errorf("large community = %v, want [65000, 0, 100]", lc)
	}

	count, _ := bw["routes_count"].(int)
	if count != 1 {
		t.Errorf("routes_count = %v, want 1", bw["routes_count"])
	}
}

func TestTransformRoutesPrefixesFallback(t *testing.T) {
	// VALIDATES: routes key fallback to prefixes.
	ze := map[string]any{
		"prefixes": []any{
			map[string]any{"prefix": "10.0.0.0/24"},
		},
	}

	bw := transformRoutes(ze, "")
	routes, _ := bw["routes"].([]any)
	if len(routes) != 1 {
		t.Errorf("expected 1 route via prefixes fallback, got %d", len(routes))
	}
}

func TestTransformRoutesEmptyNotNull(t *testing.T) {
	// VALIDATES: empty routes produces [] not null in JSON.
	// PREVENTS: Alice-LG breaking on null routes array.
	ze := map[string]any{}

	bw := transformRoutes(ze, "")
	routes, ok := bw["routes"].([]any)
	if !ok {
		t.Fatal("routes should be []any, not nil")
	}
	if routes == nil {
		t.Fatal("routes should be empty slice, not nil (json: [] not null)")
	}
	if len(routes) != 0 {
		t.Errorf("expected 0 routes, got %d", len(routes))
	}
}

func TestGetStr(t *testing.T) {
	// VALIDATES: string extraction from map with type fallback.
	// PREVENTS: panic on missing key or non-string value.
	m := map[string]any{
		"str":  "hello",
		"num":  float64(42),
		"nil":  nil,
		"bool": true,
	}

	tests := []struct {
		key  string
		want string
	}{
		{"str", "hello"},
		{"num", "42"},
		{"nil", ""},
		{"bool", "true"},
		{"missing", ""},
	}

	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			got := getStr(m, tt.key)
			if got != tt.want {
				t.Errorf("getStr(%q) = %q, want %q", tt.key, got, tt.want)
			}
		})
	}
}

func TestTransformBMPProtocolsFields(t *testing.T) {
	ze := map[string]any{
		"peers": []any{
			map[string]any{
				"router":      "10.0.0.1:12345",
				"rib-peer":    "10.0.0.1:12345:172.16.0.1",
				"peer-as":     float64(64501),
				"peer-bgp-id": "192.168.1.1",
				"up":          true,
			},
			map[string]any{
				"router":      "10.0.0.1:12345",
				"rib-peer":    "10.0.0.1:12345:172.16.0.2",
				"peer-as":     float64(64502),
				"peer-bgp-id": "192.168.2.1",
				"up":          false,
			},
		},
	}

	bw, left := transformBMPProtocols(ze)
	if left != (bmpProtocolsLeftOut{}) {
		t.Errorf("left out %+v, want none", left)
	}

	protocols, ok := bw["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols map")
	}

	if len(protocols) != 2 {
		t.Fatalf("expected 2 protocols, got %d", len(protocols))
	}

	p1, ok := protocols["10.0.0.1:12345:172.16.0.1"].(map[string]any)
	if !ok {
		t.Fatal("missing protocol for first peer")
	}
	if p1["state"] != "up" {
		t.Errorf("state = %v, want up", p1["state"])
	}
	// neighbor_as is a uint32, not the float64 every other numeric field of
	// this handler carries. setNeighborAS reads the row's AS number with
	// asn.FromJSON, whichever notation the row was written in.
	if got, _ := p1["neighbor_as"].(uint32); got != 64501 {
		t.Errorf("neighbor_as = %v, want 64501", p1["neighbor_as"])
	}
	if p1["table"] != "bmp" {
		t.Errorf("table = %v, want bmp", p1["table"])
	}

	p2, ok := protocols["10.0.0.1:12345:172.16.0.2"].(map[string]any)
	if !ok {
		t.Fatal("missing protocol for second peer")
	}
	if p2["state"] != "down" {
		t.Errorf("state = %v, want down", p2["state"])
	}
}

// TestTransformBMPProtocolsRefusesToNameAKeylessPeer proves a row with no RIB
// key is left out and counted, never named by a string the RIB does not hold.
//
// VALIDATES: transformBMPProtocols names nothing it cannot route to, and
// reports how many rows it could not name so the handler can log them.
// PREVENTS: protocols/bmp offering a name that routes/bmp/{name} refuses.
func TestTransformBMPProtocolsRefusesToNameAKeylessPeer(t *testing.T) {
	ze := map[string]any{
		"peers": []any{
			map[string]any{"router": "10.0.0.1:12345", "peer-bgp-id": "192.168.1.1", "up": true},
			map[string]any{"router": "10.0.0.1:12345", "rib-peer": "10.0.0.1:12345:172.16.0.2", "up": true},
		},
	}

	bw, left := transformBMPProtocols(ze)

	if left != (bmpProtocolsLeftOut{keyless: 1}) {
		t.Errorf("left out %+v, want one keyless row", left)
	}
	protocols, ok := bw["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols map")
	}
	if len(protocols) != 1 {
		t.Fatalf("expected 1 protocol, got %d: %v", len(protocols), protocols)
	}
	if _, ok := protocols["10.0.0.1:12345:172.16.0.2"]; !ok {
		t.Errorf("keyed peer missing: %v", protocols)
	}
}

// TestTransformBMPProtocolsListsEachStream proves every stream a BMP peer's
// routes are stored under is listed as a protocol routes/bmp/{name} answers.
//
// VALIDATES: the pre-policy Adj-RIB-In key (rib-peer) is listed once, and each
// other rib-feeds key (post-policy, Adj-RIB-Out) is listed under its own name
// with its feed in the description. The rib-feeds entry that repeats rib-peer
// is not counted as a duplicate.
// PREVENTS: a looking glass that shows only the pre-policy stream of a peer
// whose router also sends post-policy or Adj-RIB-Out routes, which the RIB
// stores under keys of their own.
func TestTransformBMPProtocolsListsEachStream(t *testing.T) {
	const base = "10.0.0.1:12345:172.16.0.1"
	ze := map[string]any{
		"peers": []any{
			map[string]any{
				"router":   "10.0.0.1:12345",
				"rib-peer": base,
				"peer-as":  float64(64501),
				"up":       true,
				"rib-feeds": []any{
					map[string]any{"feed": "adj-rib-in-pre-policy", "rib-peer": base},
					map[string]any{"feed": "adj-rib-in-post-policy", "rib-peer": base + ":adj-rib-in-post-policy"},
					map[string]any{"feed": "adj-rib-out-post-policy", "rib-peer": base + ":adj-rib-out-post-policy"},
				},
			},
		},
	}

	bw, left := transformBMPProtocols(ze)
	if left != (bmpProtocolsLeftOut{}) {
		t.Errorf("left out %+v, want none", left)
	}
	protocols, ok := bw["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols map")
	}
	want := map[string]string{
		base:                              "BMP monitored",
		base + ":adj-rib-in-post-policy":  "BMP monitored adj-rib-in-post-policy",
		base + ":adj-rib-out-post-policy": "BMP monitored adj-rib-out-post-policy",
	}
	if len(protocols) != len(want) {
		t.Fatalf("listed %d protocols, want %d: %v", len(protocols), len(want), protocols)
	}
	for name, description := range want {
		p, ok := protocols[name].(map[string]any)
		if !ok {
			t.Errorf("protocol %q missing: %v", name, protocols)
			continue
		}
		if p["description"] != description {
			t.Errorf("%s description = %v, want %q", name, p["description"], description)
		}
		if p["state"] != "up" {
			t.Errorf("%s state = %v, want up", name, p["state"])
		}
	}
}

func TestTransformBMPProtocolsEmpty(t *testing.T) {
	ze := map[string]any{}

	bw, _ := transformBMPProtocols(ze)

	protocols, ok := bw["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols map")
	}
	if len(protocols) != 0 {
		t.Errorf("expected 0 protocols, got %d", len(protocols))
	}
}

func TestLGBGPProtocolsExcludesBMP(t *testing.T) {
	ze := map[string]any{
		"peers": []any{
			map[string]any{
				"name":         "peer1",
				"peer-address": "10.0.0.1",
				"state":        "established",
				"remote-as":    float64(64501),
			},
		},
	}

	bw := transformProtocols(ze)

	protocols, ok := bw["protocols"].(map[string]any)
	if !ok {
		t.Fatal("missing protocols map")
	}
	for name := range protocols {
		if name == "bmp" {
			t.Error("BGP protocols should not include BMP entries")
		}
	}
}

func TestTransformCommunities(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   any
		want any
	}{
		{"numeric pair", []any{"65000:100"}, []any{[]any{65000, 100}}},
		{"well-known no-export", []any{"no-export"}, []any{[]any{65535, 65281}}},
		{"well-known no-advertise", []any{"no-advertise"}, []any{[]any{65535, 65282}}},
		{"well-known nopeer", []any{"nopeer"}, []any{[]any{65535, 65284}}},
		{"well-known graceful-shutdown", []any{"graceful-shutdown"}, []any{[]any{65535, 0}}},
		{"well-known accept-own", []any{"accept-own"}, []any{[]any{65535, 1}}},
		{"well-known route-filter-v4", []any{"route-filter-v4"}, []any{[]any{65535, 3}}},
		{"well-known route-filter-v6", []any{"route-filter-v6"}, []any{[]any{65535, 5}}},
		{"well-known llgr-stale", []any{"llgr-stale"}, []any{[]any{65535, 6}}},
		{"well-known no-llgr", []any{"no-llgr"}, []any{[]any{65535, 7}}},
		{"well-known accept-own-nexthop", []any{"accept-own-nexthop"}, []any{[]any{65535, 8}}},
		{"well-known standby-pe", []any{"standby-pe"}, []any{[]any{65535, 9}}},
		{"well-known blackhole", []any{"blackhole"}, []any{[]any{65535, 666}}},
		{"mixed", []any{"65000:100", "no-export"}, []any{[]any{65000, 100}, []any{65535, 65281}}},
		{"nil input", nil, nil},
		{"empty array", []any{}, []any(nil)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := transformCommunities(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("transformCommunities(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestGetNum(t *testing.T) {
	// VALIDATES: numeric extraction from map with type handling.
	// PREVENTS: panic or wrong value for different numeric types.
	m := map[string]any{
		"f64":   float64(3.14),
		"int":   int(42),
		"int64": int64(1000),
		"str":   "not a number",
		"nil":   nil,
	}

	tests := []struct {
		key  string
		want float64
	}{
		{"f64", 3.14},
		{"int", 42},
		{"int64", 1000},
		{"str", 0},
		{"nil", 0},
		{"missing", 0},
	}

	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			got := getNum(m, tt.key)
			if got != tt.want {
				t.Errorf("getNum(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

// TestRouteCountsAvailableFlagsFabricatedZeros pins the field that tells a
// consumer whether the four route counts mean anything.
//
// VALIDATES: routes_counts_available is true only when the producer actually
// supplied counts, and the counts themselves keep their compatibility zeros.
// PREVENTS: the fabricated zero being indistinguishable from a real one.
// fetchRibRouteCounts OMITS the keys when bgp-rib is not loaded and says they
// are "never faked to 0"; getNum then returns 0 for the missing key and this
// transform published it, so an operator could not tell "no routes" from "Ze
// cannot tell you" (ai/rules/evidence.md).
//
// Upstream birdwatcher omits the key entirely in this case (bird/parser.go,
// setChangeCount, returns early on BIRD's "---"). Ze keeps the zero for
// Alice-LG compatibility by owner decision of 2026-08-05 and carries the truth
// beside it; docs/architecture/api/birdwatcher-compat.md records both.
func TestRouteCountsAvailableFlagsFabricatedZeros(t *testing.T) {
	withCounts := map[string]any{
		"peers": []any{map[string]any{
			"address": "192.0.2.1", "name": "peer1", "state": "established",
			"routes-received": float64(60), "routes-accepted": float64(60), "routes-sent": float64(50),
		}},
	}
	withoutCounts := map[string]any{
		"peers": []any{map[string]any{
			"address": "192.0.2.2", "name": "peer2", "state": "established",
		}},
	}

	got := func(ze map[string]any) map[string]any {
		bw := transformProtocols(ze)
		protocols, ok := bw["protocols"].(map[string]any)
		if !ok || len(protocols) != 1 {
			t.Fatalf("expected exactly one protocol, got %v", bw["protocols"])
		}
		for _, p := range protocols {
			m, ok := p.(map[string]any)
			if !ok {
				t.Fatalf("protocol is not an object: %T", p)
			}
			return m
		}
		return nil
	}

	present := got(withCounts)
	if present["routes_counts_available"] != true {
		t.Errorf("counts supplied: routes_counts_available = %v, want true", present["routes_counts_available"])
	}
	if present["routes_received"] != float64(60) {
		t.Errorf("counts supplied: routes_received = %v, want 60", present["routes_received"])
	}

	absent := got(withoutCounts)
	if absent["routes_counts_available"] != false {
		t.Errorf("counts absent: routes_counts_available = %v, want false", absent["routes_counts_available"])
	}
	if absent["routes_received"] != float64(0) {
		t.Errorf("counts absent: routes_received = %v, want the compatibility zero", absent["routes_received"])
	}
}

// TestBMPProtocolsDeclareCountsUnavailable covers G-3, the same defect without
// even the producer's honesty behind it.
//
// VALIDATES: transformBMPProtocols admits its four counts are placeholders.
// PREVENTS: a BMP-monitored peer reporting a confident zero for counts no
// source was ever consulted for.
func TestBMPProtocolsDeclareCountsUnavailable(t *testing.T) {
	ze := map[string]any{
		"peers": []any{map[string]any{
			"router": "r1", "rib-peer": "r1:10.0.0.9", "peer-bgp-id": "10.0.0.1",
			"peer-as": float64(65001), "up": true,
		}},
	}

	bw, _ := transformBMPProtocols(ze)
	protocols, ok := bw["protocols"].(map[string]any)
	if !ok || len(protocols) == 0 {
		t.Fatalf("expected at least one BMP protocol, got %v", bw["protocols"])
	}
	for name, p := range protocols {
		m, ok := p.(map[string]any)
		if !ok {
			t.Fatalf("protocol %s is not an object", name)
		}
		if m["routes_counts_available"] != false {
			t.Errorf("%s: routes_counts_available = %v, want false (no source is consulted)",
				name, m["routes_counts_available"])
		}
	}
}

// TestSummaryPeersReadsFlatPayload verifies the looking-glass API finds the
// peer rows in the payload handleBgpSummary now answers, where the aggregates
// and the rows are siblings.
//
// VALIDATES: AC-3 — summaryPeers returns the rows from the top-level "peers"
// key, for the real payload and for the array parseJSON promotes.
// PREVENTS: the public peer table rendering empty. A missing key unmarshals to
// a zero value, so a reader that looked in the wrong place would answer no
// peers rather than an error.
func TestSummaryPeersReadsFlatPayload(t *testing.T) {
	var ze map[string]any
	if err := json.Unmarshal([]byte(realSummaryJSON), &ze); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	peers := summaryPeers(ze)
	if len(peers) != 1 {
		t.Fatalf("summaryPeers returned %d rows, want 1", len(peers))
	}
	row, ok := peers[0].(map[string]any)
	if !ok {
		t.Fatalf("row is not an object: %T", peers[0])
	}
	if got, _ := row["address"].(string); got != "192.0.2.1" {
		t.Errorf("address = %q, want %q", got, "192.0.2.1")
	}

	// parseJSON promotes a bare array to the same key, so a producer that
	// answers only the rows reaches the same reader.
	promoted := map[string]any{"peers": []any{map[string]any{"address": "192.0.2.9"}}}
	if got := summaryPeers(promoted); len(got) != 1 {
		t.Fatalf("promoted array: %d rows, want 1", len(got))
	}

	// A payload with no rows answers none, rather than panicking.
	if got := summaryPeers(map[string]any{"router-id": "10.0.0.1"}); got != nil {
		t.Errorf("payload without peers returned %v, want nil", got)
	}
}

// lgCountsDispatch answers the two protocol commands with peers that cover
// every way a route count can arrive: real numbers, a real zero, the keys the
// producer omits when bgp-rib is absent, and a key whose value the transform
// cannot read.
//
// The count keys are numbers because that is what the producer writes:
// mergeRibRouteCounts (internal/component/bgp/plugins/cmd/peer/summary.go)
// assigns int values, or assigns nothing at all.
func lgCountsDispatch() CommandDispatcher {
	return func(_ context.Context, _ plugin.CallerIdentity, cmd string) (*plugin.Response, error) {
		var out string
		switch cmd {
		case cmdBGPOverview:
			out = `{"router-id":"10.0.0.1","local-as":65000,"peers":[` +
				`{"address":"192.0.2.1","name":"with-counts","remote-as":65001,"state":"established",` +
				`"routes-received":60,"routes-accepted":60,"routes-sent":50},` +
				`{"address":"192.0.2.2","name":"zero-counts","remote-as":65002,"state":"established",` +
				`"routes-received":0,"routes-accepted":0,"routes-sent":0},` +
				`{"address":"192.0.2.3","name":"no-counts","remote-as":65003,"state":"established"},` +
				`{"address":"192.0.2.4","name":"text-counts","remote-as":65004,"state":"established",` +
				`"routes-received":"60","routes-accepted":"60","routes-sent":"50"}]}`
		case "show bmp | peers":
			out = `{"peers":[{"router":"r1","rib-peer":"r1:10.0.0.9","peer-bgp-id":"10.0.0.1","peer-as":65001,"up":true}]}`
		default:
			out = `{"error":"unknown command"}`
		}
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(out)), nil
	}
}

// lgServeAPI issues one GET against the looking glass handler chain and decodes
// the birdwatcher protocols object it answers.
func lgServeAPI(t *testing.T, target string) map[string]any {
	t.Helper()

	srv, err := NewLGServer(LGConfig{
		ListenAddrs: []ListenAddr{{Addr: "127.0.0.1:0"}},
		Dispatch:    lgCountsDispatch(),
		AuthMode:    "open",
	})
	if err != nil {
		t.Fatalf("new lg server: %v", err)
	}

	rec := httptest.NewRecorder()
	srv.server.Handler.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d, body %s", target, rec.Code, rec.Body.String())
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("GET %s: decode: %v", target, err)
	}

	protocols, ok := body["protocols"].(map[string]any)
	if !ok {
		t.Fatalf("GET %s: no protocols object in %s", target, rec.Body.String())
	}

	return protocols
}

// lgProtocol pulls one named protocol object out of a decoded response.
func lgProtocol(t *testing.T, protocols map[string]any, name string) map[string]any {
	t.Helper()

	m, ok := protocols[name].(map[string]any)
	if !ok {
		t.Fatalf("protocol %q missing from %v", name, protocols)
	}

	return m
}

// TestAPIProtocolsCountAvailabilityOverHTTP drives the public endpoint, not the
// transform, because the endpoint is what an operator and Alice-LG read.
//
// VALIDATES: GET /api/looking-glass/protocols/bgp emits all four counts
// unconditionally, and routes_counts_available is true only for a peer whose
// counts came from a real source (docs/architecture/api/birdwatcher-compat.md
// Section 7.2, owner decision of 2026-08-05).
// PREVENTS: the four zeros reading as a measurement. A count key the producer
// omitted, and a count key holding a value the transform cannot read as a
// number, both publish the same zero as a peer holding no routes, so the
// availability field is the only thing that separates "no routes" from "Ze
// cannot tell you" (ai/rules/evidence.md: a zero value must never be a
// valid-looking answer, and ok proves the key exists rather than that its value
// is usable).
func TestAPIProtocolsCountAvailabilityOverHTTP(t *testing.T) {
	protocols := lgServeAPI(t, "/api/looking-glass/protocols/bgp")

	cases := []struct {
		name      string
		available bool
		received  float64
		exported  float64
		why       string
	}{
		{"with-counts", true, 60, 50, "the RIB reported this peer's counts"},
		{"zero-counts", true, 0, 0, "an established peer holding no routes: a real 0"},
		{"no-counts", false, 0, 0, "bgp-rib absent, so the producer omitted the keys"},
		{"text-counts", false, 0, 0, "the key is present but its value is not a number"},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			m := lgProtocol(t, protocols, tt.name)

			// Section 7.2 requires all four members on every peer, whatever
			// their availability, so a client never meets a missing key.
			for _, key := range []string{"routes_received", "routes_imported", "routes_exported", "routes_filtered"} {
				if _, ok := m[key]; !ok {
					t.Errorf("%s: %q is absent; the contract requires it unconditionally", tt.name, key)
				}
			}

			if m["routes_counts_available"] != tt.available {
				t.Errorf("%s: routes_counts_available = %v, want %v (%s)",
					tt.name, m["routes_counts_available"], tt.available, tt.why)
			}
			if m["routes_received"] != tt.received {
				t.Errorf("%s: routes_received = %v, want %v", tt.name, m["routes_received"], tt.received)
			}
			if m["routes_exported"] != tt.exported {
				t.Errorf("%s: routes_exported = %v, want %v", tt.name, m["routes_exported"], tt.exported)
			}
		})
	}
}

// TestAPIBMPProtocolsCountsUnavailableOverHTTP covers the same field on the BMP
// endpoint, where no source is consulted for the counts at all.
//
// VALIDATES: GET /api/looking-glass/protocols/bmp reports
// routes_counts_available false on every entry while still emitting the four
// counts (docs/architecture/api/birdwatcher-compat.md Section 7.2).
// PREVENTS: a BMP-monitored peer answering a confident zero.
func TestAPIBMPProtocolsCountsUnavailableOverHTTP(t *testing.T) {
	protocols := lgServeAPI(t, "/api/looking-glass/protocols/bmp")

	if len(protocols) == 0 {
		t.Fatal("expected at least one BMP protocol")
	}

	for name, p := range protocols {
		m, ok := p.(map[string]any)
		if !ok {
			t.Fatalf("protocol %q is not an object: %T", name, p)
		}
		if m["routes_counts_available"] != false {
			t.Errorf("%s: routes_counts_available = %v, want false (no source is consulted)",
				name, m["routes_counts_available"])
		}
		if m["routes_received"] != float64(0) {
			t.Errorf("%s: routes_received = %v, want the compatibility zero", name, m["routes_received"])
		}
	}
}

// TestAPIPrefixSendsCoveringForBareAddress proves routes/prefix and
// routes/search ask bgp-rib the question their prefix parameter holds.
//
// VALIDATES: on both endpoints a bare address is sent as `| limit covering <address>`
// and answers the received route whose prefix contains it, an address no
// received route contains answers no route, and a prefix with its length is
// sent as `| limit exact <prefix>`, its host bits cleared, and answers that prefix
// alone, with the IPv6 length bound accepted at 128.
// PREVENTS: the "exact or containing prefix lookup" the contract names
// answering only a text match: `prefix 10.0.0.0/2` would list 10.0.0.0/24
// (spec-lg-search-matches-what-the-pages-promise AC-2, AC-3,
// birdwatcher-compat.md).
func TestAPIPrefixSendsCoveringForBareAddress(t *testing.T) {
	cases := []struct {
		name, query, command string
		networks             []any
	}{
		{"bare address", "10.0.0.1", "show rib | limit protocol bgp | limit covering 10.0.0.1 | received", []any{"10.0.0.0/24"}},
		// 192.0.2.0/24 is a route Ze advertised; the received view has no route
		// containing the address.
		{"address no received route contains", "192.0.2.1", "show rib | limit protocol bgp | limit covering 192.0.2.1 | received", []any{}},
		{"prefix with its length", "10.0.0.0/24", "show rib | limit protocol bgp | limit exact 10.0.0.0/24 | received", []any{"10.0.0.0/24"}},
		{"prefix whose text starts the held one", "10.0.0.0/2", "show rib | limit protocol bgp | limit exact 0.0.0.0/2 | received", []any{}},
		{"ipv6 last valid length", "2001:db8::1/128", "show rib | limit protocol bgp | limit exact 2001:db8::1/128 | received", []any{}},
	}
	for _, endpoint := range []string{"routes/prefix", "routes/search"} {
		for _, tc := range cases {
			t.Run(endpoint+"/"+tc.name, func(t *testing.T) {
				rec, commands := lookupRequest(t, "/api/looking-glass/"+endpoint+"?prefix="+tc.query, "")
				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body.String())
				}
				rib := ribCommands(commands)
				if len(rib) != 1 || rib[0] != tc.command {
					t.Fatalf("rib commands = %q, want [%q]", rib, tc.command)
				}
				if tc.networks == nil {
					return
				}
				var body struct {
					Routes []struct {
						Network string `json:"network"`
					} `json:"routes"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("decode: %v; body %s", err, rec.Body.String())
				}
				got := []any{}
				for _, route := range body.Routes {
					got = append(got, route.Network)
				}
				if !reflect.DeepEqual(got, tc.networks) {
					t.Errorf("networks = %v, want %v", got, tc.networks)
				}
			})
		}
	}
}

// TestAPIPrefixRefusesAnInvalidPrefix proves a prefix parameter that is
// neither an address nor a prefix is refused with 400 and never reaches
// bgp-rib.
//
// VALIDATES: an IPv6 length of 129 and a word each answer 400 with a JSON
// error naming the value and the reason, on both endpoints.
func TestAPIPrefixRefusesAnInvalidPrefix(t *testing.T) {
	cases := []struct {
		name, query, why string
	}{
		{"ipv6 length past 128", "2001:db8::/129", "an IPv6 prefix length is 0 to 128"},
		{"not an address", "not-a-prefix", "the field takes an address"},
	}
	for _, endpoint := range []string{"routes/prefix", "routes/search"} {
		for _, tc := range cases {
			t.Run(endpoint+"/"+tc.name, func(t *testing.T) {
				rec, commands := lookupRequest(t, "/api/looking-glass/"+endpoint+"?prefix="+tc.query, "")
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("status = %d, want 400; body %s", rec.Code, rec.Body.String())
				}
				if rib := ribCommands(commands); len(rib) != 0 {
					t.Fatalf("an invalid prefix reached bgp-rib: %q", rib)
				}
				message := errorBody(t, rec)
				if !strings.HasPrefix(message, "prefix "+tc.query) {
					t.Errorf("error %q does not name %q first", message, tc.query)
				}
				if !strings.Contains(message, tc.why) {
					t.Errorf("error %q does not say %q", message, tc.why)
				}
			})
		}
	}
}

// TestTransformProtocolsReceivedIsPrePolicy pins the birdwatcher received count
// to the peer session's count before import policy.
//
// VALIDATES: AC-7 — a row carrying routes-received 10 and routes-accepted 8
// answers routes_received 10 and routes_imported, routes.imported and
// routes.preferred 8, with routes_counts_available true; a row carrying
// routes-accepted alone (a peer with no session, whose row has no
// routes-received) answers routes_received with the compatibility 0 and
// routes_counts_available false (birdwatcher-compat.md Section 7.2).
// PREVENTS: routes_received copying routes-accepted, a client's received count
// answered with the accepted one, and a 0 presented as a measured count.
// Red before AC-7: transformProtocols wrote received := imported.
func TestTransformProtocolsReceivedIsPrePolicy(t *testing.T) {
	protocol := func(row map[string]any) map[string]any {
		t.Helper()
		bw := transformProtocols(map[string]any{"peers": []any{row}})
		protocols, ok := bw["protocols"].(map[string]any)
		if !ok {
			t.Fatal("missing protocols map")
		}
		m, ok := protocols["peer1"].(map[string]any)
		if !ok {
			t.Fatalf("missing peer1 in protocols: %v", protocols)
		}
		return m
	}

	both := protocol(map[string]any{
		"address": "192.0.2.1", "name": "peer1", "state": "established",
		"routes-received": float64(10), "routes-accepted": float64(8), "routes-sent": float64(3),
	})
	if both["routes_received"] != float64(10) {
		t.Errorf("routes_received = %v, want 10, the routes before import policy", both["routes_received"])
	}
	if both["routes_imported"] != float64(8) {
		t.Errorf("routes_imported = %v, want 8, the routes after import policy", both["routes_imported"])
	}
	routes, ok := both["routes"].(map[string]any)
	if !ok {
		t.Fatal("missing nested routes object")
	}
	if routes["imported"] != float64(8) {
		t.Errorf("routes.imported = %v, want 8", routes["imported"])
	}
	if routes["preferred"] != float64(8) {
		t.Errorf("routes.preferred = %v, want 8", routes["preferred"])
	}
	if both["routes_counts_available"] != true {
		t.Errorf("routes_counts_available = %v, want true: both producers answered", both["routes_counts_available"])
	}

	acceptedOnly := protocol(map[string]any{
		"address": "192.0.2.1", "name": "peer1", "state": "established",
		"routes-accepted": float64(8), "routes-sent": float64(3),
	})
	if acceptedOnly["routes_received"] != float64(0) {
		t.Errorf("routes_received = %v, want the compatibility 0", acceptedOnly["routes_received"])
	}
	if acceptedOnly["routes_counts_available"] != false {
		t.Errorf("routes_counts_available = %v, want false: no producer answered the received count",
			acceptedOnly["routes_counts_available"])
	}
}
