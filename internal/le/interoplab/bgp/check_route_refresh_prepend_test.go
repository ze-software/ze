// Design: docs/architecture/testing/interop.md -- a route refresh through an export prepend, judged by FRR.
// Related: check_route_refresh_prepend_predicate.go -- the predicates these subtests drive.
package bgp

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
)

// routeRefreshPrependCheckerBranches drives the refresh-prepend predicates in
// both polarities.
// VALIDATES: the AS_PATH check accepts only FRR's single path carrying exactly
// the first-send AS_PATH, the counter decode refuses an answer it cannot
// read, and the refresh fence opens only on a whole exchange on one session.
// Method: FRR-shaped `show bgp ipv4 unicast <prefix> json` and `show bgp
// neighbors <address> json` answers, one correct and one per wrong reading.
// PREVENTS: a doubled prepend accepted by a containment check, a route from a
// second neighbor read as ze's, a missing counter read as zero, and an AS_PATH
// read before ze's answer arrived or after a session restart re-sent it.
func routeRefreshPrependCheckerBranches(t *testing.T) {
	t.Run("as-path", refreshPrependASPathBranches)
	t.Run("counters", refreshPrependCounterBranches)
	t.Run("fence", refreshPrependFenceBranches)
}

func refreshPrependASPathBranches(t *testing.T) {
	path := func(aspath string) string {
		return `{"aspath":{"string":"` + aspath + `","segments":[{"type":"as-sequence","list":[65001]}],"length":3},"valid":true}`
	}
	route := func(paths ...string) string {
		return `{"prefix":"` + refreshPrependPrefix + `","paths":[` + strings.Join(paths, ",") + `]}`
	}
	if err := refreshPrependASPathVerdict(route(path(refreshPrependASPath)), refreshPrependASPath); err != nil {
		t.Fatalf("the first-send AS_PATH was refused: %v", err)
	}
	for _, tc := range []struct {
		name   string
		output string
		reason string
	}{
		{"the export prepend applied twice", route(path("65001 " + refreshPrependASPath)), "AS_PATH is"},
		{"the export prepend not applied", route(path("65001 " + refreshPrependOriginAS)), "AS_PATH is"},
		{"a second path from another neighbor", route(path(refreshPrependASPath), path("65003 64900")), "2 paths"},
		{"no path", route(), "no path"},
		{"a path with no aspath", route(`{"valid":true}`), "no aspath object"},
		{"an aspath with no string", route(`{"aspath":{"length":3}}`), "no string"},
		{"not JSON", "% Network not in table", "not FRR route JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := refreshPrependASPathVerdict(tc.output, refreshPrependASPath)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

const refreshPrependZe = "172.30.0.2"

// refreshPrependNeighbor renders an FRR neighbor answer for ze with the given
// counters; a negative counter is left out of the answer.
func refreshPrependNeighbor(state string, sessions, drops, updates, sent, received int) string {
	field := func(name string, value int) string {
		if value < 0 {
			return ""
		}
		return `"` + name + `":` + strconv.Itoa(value) + `,`
	}
	stats := field("updatesRecv", updates) + field("routeRefreshSent", sent) + field("routeRefreshRecv", received) + `"keepalivesRecv":4`
	return `{"` + refreshPrependZe + `":{"remoteAs":65001,"bgpState":"` + state + `",` +
		field("connectionsEstablished", sessions) + field("connectionsDropped", drops) +
		`"messageStats":{` + stats + `}}}`
}

func refreshPrependCounterBranches(t *testing.T) {
	counters, err := decodeRefreshCounters(refreshPrependNeighbor(stateEstablished, 1, 0, 2, 3, 6), refreshPrependZe)
	if err != nil {
		t.Fatalf("a complete neighbor answer was refused: %v", err)
	}
	want := refreshCounters{sessions: 1, drops: 0, updatesReceived: 2, refreshesSent: 3, refreshesReceived: 6}
	if counters != want {
		t.Fatalf("decoded %+v, want %+v", counters, want)
	}
	for _, tc := range []struct {
		name   string
		output string
		reason string
	}{
		{"another neighbor", strings.Replace(refreshPrependNeighbor(stateEstablished, 1, 0, 2, 3, 6), refreshPrependZe, "172.30.0.9", 1), "no neighbor"},
		{"not established", refreshPrependNeighbor("Active", 1, 1, 2, 3, 6), "Active"},
		{"no connectionsEstablished", refreshPrependNeighbor(stateEstablished, -1, 0, 2, 3, 6), "connectionsEstablished"},
		{"no connectionsDropped", refreshPrependNeighbor(stateEstablished, 1, -1, 2, 3, 6), "connectionsDropped"},
		{"no updatesRecv", refreshPrependNeighbor(stateEstablished, 1, 0, -1, 3, 6), "updatesRecv"},
		{"no routeRefreshSent", refreshPrependNeighbor(stateEstablished, 1, 0, 2, -1, 6), "routeRefreshSent"},
		{"no routeRefreshRecv", refreshPrependNeighbor(stateEstablished, 1, 0, 2, 3, -1), "routeRefreshRecv"},
		{"no messageStats", `{"` + refreshPrependZe + `":{"bgpState":"Established","connectionsEstablished":1,"connectionsDropped":0}}`, "messageStats"},
		{"not JSON", "% No such neighbor", "decode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeRefreshCounters(tc.output, refreshPrependZe)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

func refreshPrependFenceBranches(t *testing.T) {
	before := refreshCounters{sessions: 1, drops: 0, updatesReceived: 2, refreshesSent: 0, refreshesReceived: 0}
	answered := refreshCounters{sessions: 1, drops: 0, updatesReceived: 3, refreshesSent: 1, refreshesReceived: 2}
	if err := refreshAnswered(before, answered); err != nil {
		t.Fatalf("a whole refresh exchange was refused: %v", err)
	}
	for _, tc := range []struct {
		name   string
		now    refreshCounters
		reason string
	}{
		{"nothing happened yet", before, "no ROUTE-REFRESH"},
		{"request sent, no answer", refreshCounters{sessions: 1, updatesReceived: 2, refreshesSent: 1}, "want two more"},
		{"BoRR only", refreshCounters{sessions: 1, updatesReceived: 3, refreshesSent: 1, refreshesReceived: 1}, "want two more"},
		{"an empty bracket", refreshCounters{sessions: 1, updatesReceived: 2, refreshesSent: 1, refreshesReceived: 2}, "no UPDATE"},
		{"the session restarted", refreshCounters{sessions: 2, drops: 1, updatesReceived: 5, refreshesSent: 1, refreshesReceived: 2}, "restarted"},
		{"the session dropped", refreshCounters{sessions: 1, drops: 1, updatesReceived: 3, refreshesSent: 1, refreshesReceived: 2}, "dropped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := refreshAnswered(before, tc.now)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

// TestRouteRefreshPrependScenarioConfig pins the route origination in
// test/interop/scenarios/bgp-route-refresh-prepend-frr/ze.conf.
// VALIDATES: ze.conf originates refreshPrependPrefix as a peer-configured
// static update on peer1 with origin igp, as-path [ refreshPrependOriginAS ],
// and next-hop refreshPrependZe, with no external announce-routes endpoint or
// compiled process helper.
// PREVENTS: originating the route through an external bus process, which stores
// it in selectedDispatch's origin table and bypasses bgp-rib's ribOut
// pre-policy attribute retention on ROUTE-REFRESH, or changing the origin AS to
// Ze's own AS and breaking the expected AS_PATH arithmetic.
func TestRouteRefreshPrependScenarioConfig(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", routeRefreshPrependScenario, zeConfigFile)
	tree, err := readZeConfig(path)
	if err != nil {
		t.Fatalf("read scenario config: %v", err)
	}
	bus := tree.GetContainer("bus")
	if bus == nil {
		t.Fatal("scenario ze.conf has no bus container")
	}
	for _, endpoint := range bus.GetListOrdered("endpoint") {
		if endpoint.Key == "announce-routes" {
			t.Fatal("scenario ze.conf configures announce-routes, which bypasses bgp-rib ribOut on ROUTE-REFRESH")
		}
		if endpoint.Value.GetContainer("external") != nil {
			t.Fatalf("scenario ze.conf configures external endpoint %q, which would bypass configured static ribOut replay", endpoint.Key)
		}
	}
	bgpTree := tree.GetContainer("bgp")
	if bgpTree == nil {
		t.Fatal("scenario ze.conf has no bgp container")
	}
	peer1 := bgpTree.GetList("peer")["peer1"]
	if peer1 == nil {
		t.Fatal("scenario ze.conf has no bgp peer peer1")
	}
	updates := peer1.GetListOrdered("update")
	if len(updates) != 1 {
		t.Fatalf("peer1 has %d update blocks, want 1", len(updates))
	}
	attr := updates[0].Value.GetContainer("attribute")
	if attr == nil {
		t.Fatal("peer1 update block has no attribute container")
	}
	if origin, _ := attr.Get("origin"); origin != "igp" {
		t.Fatalf("peer1 update origin = %q, want %q", origin, "igp")
	}
	if got := attr.GetSlice("as-path"); !slices.Equal(got, []string{refreshPrependOriginAS}) {
		t.Fatalf("peer1 update as-path = %v, want [%s]", got, refreshPrependOriginAS)
	}
	if nextHop, _ := attr.Get("next-hop"); nextHop != refreshPrependZe {
		t.Fatalf("peer1 update next-hop = %q, want %q", nextHop, refreshPrependZe)
	}
	nlris := updates[0].Value.GetListOrdered("nlri")
	if len(nlris) != 1 {
		t.Fatalf("peer1 update has %d nlri entries, want 1", len(nlris))
	}
	if fam := config.StripListKeySuffix(nlris[0].Key); fam != "ipv4/unicast" {
		t.Fatalf("peer1 update nlri family = %q, want %q", fam, "ipv4/unicast")
	}
	wantContent := "add " + refreshPrependPrefix
	if content, _ := nlris[0].Value.Get("content"); content != wantContent {
		t.Fatalf("peer1 update nlri content = %q, want %q", content, wantContent)
	}
	if _, err := announcementPlan(routeRefreshPrependScenario); err == nil {
		t.Fatal("announcementPlan still registers a process helper for routeRefreshPrependScenario")
	}
}
