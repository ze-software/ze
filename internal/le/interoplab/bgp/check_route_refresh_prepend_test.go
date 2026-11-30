// Design: docs/architecture/testing/interop.md -- a route refresh through an export prepend, judged by FRR.
// Related: check_route_refresh_prepend_predicate.go -- the predicates these subtests drive.
package bgp

import (
	"strconv"
	"strings"
	"testing"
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

// TestRouteRefreshPrependAnnouncementPlan pins the one route the scenario's
// process originates.
// VALIDATES: the plan announces refreshPrependPrefix with an origin AS that is
// not Ze's, so every 65001 in FRR's AS_PATH is one Ze added.
// PREVENTS: a plan whose path leads with 65001, which would change how many
// prepends Ze owes and make the AS_PATH the checker expects wrong.
func TestRouteRefreshPrependAnnouncementPlan(t *testing.T) {
	plan, err := announcementPlan(routeRefreshPrependScenario)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.updates) != 1 {
		t.Fatalf("plan has %d updates, want one", len(plan.updates))
	}
	const want = "update text origin igp path 64900 nhop 172.30.0.2 nlri add 10.10.0.0/24"
	if got := plan.updates[0].command; got != want {
		t.Fatalf("plan announces %q, want %q", got, want)
	}
}
