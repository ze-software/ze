// Design: docs/architecture/testing/interop.md -- reactor-answered ROUTE-REFRESH for a peer with rib from disable, judged by FRR.
// Related: check_refresh_rib_from_disable_predicate.go -- the pure predicates these subtests drive.
// Related: check_refresh_rib_from_disable.go -- the checker and helper process pinned here.
package bgp

import (
	"path/filepath"
	"strings"
	"testing"
)

const refreshRIBFromDisableTestPeer = "172.30.0.2"

func refreshRIBFromDisableTestRoute(peer, prefix string) string {
	return manualEORTestLine(peer + "(Unknown) rcvd " + prefix + " IPv4 unicast")
}

// refreshRIBFromDisableCheckerBranches drives every predicate of the
// refresh-rib-from-disable checker in both polarities.
// VALIDATES: requireRefreshRIBFromDisableDecoded accepts a post-clear FRR log
// tail only when all three route classes (static, default-originate, direct)
// appear as accepted announcements from Ze, and refuses withdrawals, denied
// updates, wrong peers, longer prefixes, empty tails, and missing route
// classes; requireRefreshRIBFromDisableSessionUnchanged refuses restarts and
// drops.
// PREVENTS: a refresh answer that omits one of the three route classes, or
// counts a withdrawal, a denied UPDATE, another neighbor's line, or a session
// restart as a valid reactor-answered ROUTE-REFRESH.
func refreshRIBFromDisableCheckerBranches(t *testing.T) {
	t.Run("decoded announcements", refreshRIBFromDisableDecodedBranches)
	t.Run("session unchanged", refreshRIBFromDisableSessionBranches)
}

func refreshRIBFromDisableDecodedBranches(t *testing.T) {
	staticLine := refreshRIBFromDisableTestRoute(refreshRIBFromDisableTestPeer, refreshRIBFromDisableStaticPrefix)
	defaultLine := refreshRIBFromDisableTestRoute(refreshRIBFromDisableTestPeer, refreshRIBFromDisableDefault)
	directLine := refreshRIBFromDisableTestRoute(refreshRIBFromDisableTestPeer, refreshRIBFromDisableDirectPrefix)

	complete := manualEORTestLog(staticLine, defaultLine, directLine)
	if err := requireRefreshRIBFromDisableDecoded(complete, refreshRIBFromDisableTestPeer); err != nil {
		t.Fatalf("all three accepted announcements were refused: %v", err)
	}
	if !frrDecodedAcceptedAnnouncement(complete, refreshRIBFromDisableTestPeer, refreshRIBFromDisableDefault) {
		t.Fatal("accepted default-originate decode was not recognized")
	}

	for _, tc := range []struct {
		name   string
		log    string
		reason string
	}{
		{
			name:   "empty tail",
			log:    "",
			reason: "no decode lines",
		},
		{
			name:   "missing static route",
			log:    manualEORTestLog(defaultLine, directLine),
			reason: refreshRIBFromDisableStaticPrefix,
		},
		{
			name:   "missing default-originate route",
			log:    manualEORTestLog(staticLine, directLine),
			reason: refreshRIBFromDisableDefault,
		},
		{
			name:   "missing direct-origin route",
			log:    manualEORTestLog(staticLine, defaultLine),
			reason: refreshRIBFromDisableDirectPrefix,
		},
		{
			name: "withdrawal does not count as re-advertisement",
			log: manualEORTestLog(
				staticLine,
				defaultLine,
				manualEORTestLine(refreshRIBFromDisableTestPeer+"(Unknown) rcvd UPDATE about "+refreshRIBFromDisableDirectPrefix+" IPv4 unicast -- withdrawn"),
			),
			reason: refreshRIBFromDisableDirectPrefix,
		},
		{
			name: "denied update does not count as accepted re-advertisement",
			log: manualEORTestLog(
				staticLine,
				defaultLine,
				manualEORTestLine(refreshRIBFromDisableTestPeer+" rcvd UPDATE about "+refreshRIBFromDisableDirectPrefix+" IPv4 unicast -- DENIED due to: martian or self next-hop;"),
			),
			reason: refreshRIBFromDisableDirectPrefix,
		},
		{
			name: "another neighbor does not satisfy ze",
			log: manualEORTestLog(
				staticLine,
				defaultLine,
				refreshRIBFromDisableTestRoute("172.30.0.22", refreshRIBFromDisableDirectPrefix),
			),
			reason: refreshRIBFromDisableDirectPrefix,
		},
		{
			name: "different prefix substring does not satisfy static prefix",
			log: manualEORTestLog(
				refreshRIBFromDisableTestRoute(refreshRIBFromDisableTestPeer, "1"+refreshRIBFromDisableStaticPrefix),
				defaultLine,
				directLine,
			),
			reason: refreshRIBFromDisableStaticPrefix,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := requireRefreshRIBFromDisableDecoded(tc.log, refreshRIBFromDisableTestPeer)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

func refreshRIBFromDisableSessionBranches(t *testing.T) {
	before := refreshCounters{sessions: 1, drops: 0, updatesReceived: 4, refreshesSent: 0, refreshesReceived: 0}
	same := refreshCounters{sessions: 1, drops: 0, updatesReceived: 7, refreshesSent: 1, refreshesReceived: 2}
	if err := requireRefreshRIBFromDisableSessionUnchanged(before, same); err != nil {
		t.Fatalf("unchanged session was refused: %v", err)
	}
	restarted := refreshCounters{sessions: 2, drops: 1, updatesReceived: 8, refreshesSent: 1, refreshesReceived: 2}
	if err := requireRefreshRIBFromDisableSessionUnchanged(before, restarted); err == nil {
		t.Fatal("restarted session was accepted")
	}
	dropped := refreshCounters{sessions: 1, drops: 1, updatesReceived: 7, refreshesSent: 1, refreshesReceived: 2}
	if err := requireRefreshRIBFromDisableSessionUnchanged(before, dropped); err == nil {
		t.Fatal("dropped session was accepted")
	}
}

// TestRefreshRIBFromDisableScenarioConfig pins the topology and configuration
// of test/interop/scenarios/refresh-rib-from-disable/ze.conf.
// VALIDATES: ze.conf loads bgp-rib, bgp-route-refresh, and external
// direct-origin helper, sets `bus { participant /bgp/peer/peer1 { rib { from
// disable; } } }`, enables route-refresh and ipv4/unicast default-originate,
// and originates static prefix refreshRIBFromDisableStaticPrefix.
// PREVENTS: accidentally dropping `rib from disable`, `bgp-rib`,
// `default-originate`, the static route, or the direct-origin endpoint, any of
// which would make the scenario test a different path than AC-20.
func TestRefreshRIBFromDisableScenarioConfig(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", refreshRIBFromDisableScenario, zeConfigFile)
	tree, err := readZeConfig(path)
	if err != nil {
		t.Fatalf("read scenario config: %v", err)
	}
	bus := tree.GetContainer("bus")
	if bus == nil {
		t.Fatal("scenario ze.conf has no bus container")
	}
	endpoints := bus.GetList("endpoint")
	if endpoints["bgp-rib"] == nil {
		t.Fatal("scenario ze.conf must load bgp-rib so rib from disable is exercised against a running RIB")
	}
	if endpoints["bgp-route-refresh"] == nil {
		t.Fatal("scenario ze.conf has no bgp-route-refresh endpoint")
	}
	directEp := endpoints["direct-origin"]
	if directEp == nil {
		t.Fatal("scenario ze.conf has no direct-origin external endpoint")
	}
	ext := directEp.GetContainer("external")
	if ext == nil {
		t.Fatal("direct-origin endpoint has no external container")
	}
	wantRun := "le test interop-bgp process " + refreshRIBFromDisableScenario + " direct-origin"
	if runCmd, _ := ext.Get("run"); runCmd != wantRun {
		t.Fatalf("direct-origin run = %q, want %q", runCmd, wantRun)
	}
	participant := bus.GetList("participant")["/bgp/peer/peer1"]
	if participant == nil {
		t.Fatal("scenario ze.conf has no bus participant /bgp/peer/peer1")
	}
	ribBlock := participant.GetContainer("rib")
	if ribBlock == nil {
		t.Fatal("bus participant /bgp/peer/peer1 has no rib container")
	}
	if from, _ := ribBlock.Get("from"); from != "disable" {
		t.Fatalf("bus participant /bgp/peer/peer1 rib from = %q, want %q", from, "disable")
	}
	bgpTree := tree.GetContainer("bgp")
	if bgpTree == nil {
		t.Fatal("scenario ze.conf has no bgp container")
	}
	peer1 := bgpTree.GetList("peer")["peer1"]
	if peer1 == nil {
		t.Fatal("scenario ze.conf has no bgp peer peer1")
	}
	session := peer1.GetContainer("session")
	if session == nil {
		t.Fatal("peer1 has no session container")
	}
	capBlock := session.GetContainer("capability")
	if capBlock == nil {
		t.Fatal("peer1 session has no capability container")
	}
	if rr, _ := capBlock.Get("route-refresh"); rr != "enable" {
		t.Fatalf("peer1 route-refresh = %q, want %q", rr, "enable")
	}
	fam := session.GetList("family")["ipv4/unicast"]
	if fam == nil {
		t.Fatal("peer1 session has no ipv4/unicast family")
	}
	if defOrig, _ := fam.Get("default-originate"); defOrig != "true" {
		t.Fatalf("peer1 ipv4/unicast default-originate = %q, want %q", defOrig, "true")
	}
	updates := peer1.GetListOrdered("update")
	if len(updates) != 1 {
		t.Fatalf("peer1 has %d update blocks, want 1", len(updates))
	}
	nlris := updates[0].Value.GetListOrdered("nlri")
	if len(nlris) != 1 {
		t.Fatalf("peer1 update has %d nlri entries, want 1", len(nlris))
	}
	op, _ := nlris[0].Value.Get("operation")
	prefixes := nlris[0].Value.GetSlice("ipv4-prefix")
	if op != "add" || len(prefixes) != 1 || prefixes[0] != refreshRIBFromDisableStaticPrefix {
		t.Fatalf("update has %q %v, want add %s", op, prefixes, refreshRIBFromDisableStaticPrefix)
	}
}
