// Design: docs/architecture/testing/interop.md -- committed export-policy reload reconciliation judged by FRR.
// Related: check_export_policy_reload_predicate.go -- the predicates these tests drive.
package bgp

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
)

// exportPolicyReloadCheckerBranches drives every predicate branch of
// bgp-export-policy-reload-readvertise-frr in both polarities.
// VALIDATES: per-prefix route attribute verification rejects stale MED, stale
// community, nexthop-metric confusion, missing fields, and extra paths; table
// withdrawal verification requires the surviving positive control beside the
// withdrawn prefix; neighbor continuity rejects restarts, drops, extra OPENs,
// uptime resets, missing counters, and zero new UPDATEs.
// PREVENTS: vacuous interop passes where a reload bounced the session, left old
// attributes, or failed to withdraw the denied prefix.
func exportPolicyReloadCheckerBranches(t *testing.T) {
	t.Run("route", exportPolicyReloadRouteBranches)
	t.Run("table", exportPolicyReloadTableBranches)
	t.Run("neighbor", exportPolicyReloadNeighborBranches)
	t.Run("continuity", exportPolicyReloadContinuityBranches)
}

func exportPolicyReloadRouteBranches(t *testing.T) {
	want := exportPolicyReloadRouteWant{
		prefix:    exportPolicyReloadKeepPrefix,
		asPath:    exportPolicyReloadASPath,
		med:       exportPolicyReloadUpdatedMED,
		community: exportPolicyReloadUpdatedCommunity,
	}
	const valid = `{"prefix":"10.85.1.0/24","paths":[{"valid":true,"metric":200,"aspath":{"string":"65001"},"community":{"list":["65001:2"]},"nexthops":[{"metric":0}]}]}`
	if err := exportPolicyReloadRouteVerdict(valid, want); err != nil {
		t.Fatalf("updated route answer was refused: %v", err)
	}
	for _, tc := range []struct {
		name   string
		output string
		reason string
	}{
		{"stale initial MED", strings.Replace(valid, `"metric":200`, `"metric":100`, 1), "MED is 100"},
		{"stale initial community", strings.Replace(valid, `"65001:2"`, `"65001:1"`, 1), "communities ="},
		{"both old and new communities", strings.Replace(valid, `"65001:2"`, `"65001:1","65001:2"`, 1), "communities ="},
		{"nexthop metric cannot substitute for MED", strings.Replace(strings.Replace(valid, `"metric":200,`, "", 1), `"metric":0`, `"metric":200`, 1), "no MED metric"},
		{"wrong prefix", strings.Replace(valid, exportPolicyReloadKeepPrefix, exportPolicyReloadWithdrawPrefix, 1), "has prefix"},
		{"missing prefix", strings.Replace(valid, `"prefix":"10.85.1.0/24",`, "", 1), "no prefix"},
		{"invalid path", strings.Replace(valid, `"valid":true`, `"valid":false`, 1), "not valid"},
		{"missing valid", strings.Replace(valid, `"valid":true,`, "", 1), "no valid"},
		{"wrong AS_PATH", strings.Replace(valid, `"65001"`, `"65001 65009"`, 1), "AS_PATH is"},
		{"missing aspath", strings.Replace(valid, `"aspath":{"string":"65001"},`, "", 1), "no aspath"},
		{"missing community", strings.Replace(valid, `,"community":{"list":["65001:2"]}`, "", 1), "no community"},
		{"no path", `{"prefix":"10.85.1.0/24","paths":[]}`, "no path"},
		{"two paths", `{"prefix":"10.85.1.0/24","paths":[{"valid":true,"metric":200,"aspath":{"string":"65001"},"community":{"list":["65001:2"]}},{"valid":true,"metric":200,"aspath":{"string":"65001"},"community":{"list":["65001:2"]}}]}`, "2 paths"},
		{"not JSON", "% Network not in table", "not FRR route JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := exportPolicyReloadRouteVerdict(tc.output, want)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

func exportPolicyReloadTableBranches(t *testing.T) {
	const withdrawn = `{"routes":{"10.85.1.0/24":[{"valid":true}]}}`
	if err := exportPolicyReloadTableVerdict(withdrawn, exportPolicyReloadKeepPrefix, exportPolicyReloadWithdrawPrefix); err != nil {
		t.Fatalf("withdrawn table was refused: %v", err)
	}
	for _, tc := range []struct {
		name   string
		output string
		reason string
	}{
		{"withdrawn prefix still present", `{"routes":{"10.85.1.0/24":[{"valid":true}],"10.85.2.0/24":[{"valid":true}]}}`, "still holds withdrawn prefix"},
		{"surviving control missing", `{"routes":{}}`, "missing surviving control"},
		{"missing routes object", `{"routerId":"172.30.0.3"}`, "no routes object"},
		{"not JSON", "BGP table", "decode FRR BGP table JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := exportPolicyReloadTableVerdict(tc.output, exportPolicyReloadKeepPrefix, exportPolicyReloadWithdrawPrefix)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

const exportPolicyReloadZe = "172.30.0.2"

// exportPolicyReloadNeighborJSON renders an FRR neighbor answer for ze; a
// negative counter is omitted from the JSON object.
func exportPolicyReloadNeighborJSON(state string, established, dropped, uptime, opens, updates int) string {
	field := func(name string, value int) string {
		if value < 0 {
			return ""
		}
		return `"` + name + `":` + strconv.Itoa(value) + `,`
	}
	stats := field("opensRecv", opens) + field("updatesRecv", updates) + `"keepalivesRecv":2`
	return `{"` + exportPolicyReloadZe + `":{"remoteAs":65001,"bgpState":"` + state + `",` +
		field("connectionsEstablished", established) +
		field("connectionsDropped", dropped) +
		field("bgpTimerUpMsec", uptime) +
		`"messageStats":{` + stats + `}}}`
}

func exportPolicyReloadNeighborBranches(t *testing.T) {
	got, err := decodeExportPolicyReloadNeighbor(exportPolicyReloadNeighborJSON(stateEstablished, 1, 0, 5000, 1, 3), exportPolicyReloadZe)
	if err != nil {
		t.Fatalf("complete neighbor answer was refused: %v", err)
	}
	want := exportPolicyReloadNeighbor{established: 1, dropped: 0, uptimeMsec: 5000, opensReceived: 1, updatesReceived: 3}
	if got != want {
		t.Fatalf("decoded %+v, want %+v", got, want)
	}
	for _, tc := range []struct {
		name   string
		output string
		reason string
	}{
		{"wrong neighbor", strings.Replace(exportPolicyReloadNeighborJSON(stateEstablished, 1, 0, 5000, 1, 3), exportPolicyReloadZe, "172.30.0.9", 1), "no neighbor"},
		{"not established", exportPolicyReloadNeighborJSON("Active", 1, 1, 0, 1, 3), "Active"},
		{"missing connectionsEstablished", exportPolicyReloadNeighborJSON(stateEstablished, -1, 0, 5000, 1, 3), "connectionsEstablished"},
		{"missing connectionsDropped", exportPolicyReloadNeighborJSON(stateEstablished, 1, -1, 5000, 1, 3), "connectionsDropped"},
		{"missing bgpTimerUpMsec", exportPolicyReloadNeighborJSON(stateEstablished, 1, 0, -1, 1, 3), "bgpTimerUpMsec"},
		{"missing opensRecv", exportPolicyReloadNeighborJSON(stateEstablished, 1, 0, 5000, -1, 3), "opensRecv"},
		{"missing updatesRecv", exportPolicyReloadNeighborJSON(stateEstablished, 1, 0, 5000, 1, -1), "updatesRecv"},
		{"missing messageStats", `{"` + exportPolicyReloadZe + `":{"bgpState":"Established","connectionsEstablished":1,"connectionsDropped":0,"bgpTimerUpMsec":5000}}`, "messageStats"},
		{"not JSON", "% No such neighbor", "decode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeExportPolicyReloadNeighbor(tc.output, exportPolicyReloadZe)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

func exportPolicyReloadContinuityBranches(t *testing.T) {
	before := exportPolicyReloadNeighbor{established: 1, dropped: 0, uptimeMsec: 4000, opensReceived: 1, updatesReceived: 3}
	after := exportPolicyReloadNeighbor{established: 1, dropped: 0, uptimeMsec: 6000, opensReceived: 1, updatesReceived: 5}
	if err := exportPolicyReloadSessionKept(before, after); err != nil {
		t.Fatalf("continuous session with new UPDATEs was refused: %v", err)
	}
	sameTick := exportPolicyReloadNeighbor{established: 1, dropped: 0, uptimeMsec: 4000, opensReceived: 1, updatesReceived: 5}
	if err := exportPolicyReloadSessionKept(before, sameTick); err != nil {
		t.Fatalf("same-second monotonic uptime with new UPDATEs was refused: %v", err)
	}
	for _, tc := range []struct {
		name   string
		after  exportPolicyReloadNeighbor
		reason string
	}{
		{"session restarted", exportPolicyReloadNeighbor{established: 2, dropped: 1, uptimeMsec: 6000, opensReceived: 2, updatesReceived: 5}, "restarted"},
		{"session dropped", exportPolicyReloadNeighbor{established: 1, dropped: 1, uptimeMsec: 6000, opensReceived: 1, updatesReceived: 5}, "dropped"},
		{"extra OPEN received", exportPolicyReloadNeighbor{established: 1, dropped: 0, uptimeMsec: 6000, opensReceived: 2, updatesReceived: 5}, "renegotiated"},
		{"uptime reset", exportPolicyReloadNeighbor{established: 1, dropped: 0, uptimeMsec: 1000, opensReceived: 1, updatesReceived: 5}, "uptime reset"},
		{"no reconciliation UPDATE sent", exportPolicyReloadNeighbor{established: 1, dropped: 0, uptimeMsec: 6000, opensReceived: 1, updatesReceived: 3}, "no reconciliation UPDATE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := exportPolicyReloadSessionKept(before, tc.after)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

// TestExportPolicyReloadScenarioConfig pins the declarative configs of
// test/interop/scenarios/bgp-export-policy-reload-readvertise-frr so both
// ze.conf and ze-reload.conf keep identical peer update blocks while differing
// only in policy (MED, community, and prefix-list action).
// VALIDATES: ze.conf and ze-reload.conf originate the same two prefixes
// (10.85.1.0/24 and 10.85.2.0/24) as peer-configured updates, and ze-reload.conf
// changes only policy (EXPORT-ALLOW and EXPORT-ATTRS).
// PREVENTS: accidentally deleting 10.85.2.0/24 from ze-reload.conf's update
// block, which would withdraw the route via static-route delta instead of
// export-policy reload reconciliation.
func TestExportPolicyReloadScenarioConfig(t *testing.T) {
	scenarioDir := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", exportPolicyReloadScenario)
	for _, tc := range []struct {
		file          string
		wantMED       string
		wantCommunity string
		wantAction2   string
	}{
		{zeConfigFile, "100", exportPolicyReloadInitialCommunity, "accept"},
		{zeReloadConfigFile, "200", exportPolicyReloadUpdatedCommunity, "reject"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			tree, err := readZeConfig(filepath.Join(scenarioDir, tc.file))
			if err != nil {
				t.Fatalf("read %s: %v", tc.file, err)
			}
			policyTree := tree.GetContainer("policy")
			if policyTree == nil {
				t.Fatalf("%s has no policy container", tc.file)
			}
			prefixList := policyTree.GetList("prefix-list")["EXPORT-ALLOW"]
			if prefixList == nil {
				t.Fatalf("%s has no prefix-list EXPORT-ALLOW", tc.file)
			}
			entries := prefixList.GetList("entry")
			if action1, _ := entries[exportPolicyReloadKeepPrefix].Get("action"); action1 != "accept" {
				t.Fatalf("%s EXPORT-ALLOW[%s] action = %q, want accept", tc.file, exportPolicyReloadKeepPrefix, action1)
			}
			if action2, _ := entries[exportPolicyReloadWithdrawPrefix].Get("action"); action2 != tc.wantAction2 {
				t.Fatalf("%s EXPORT-ALLOW[%s] action = %q, want %s", tc.file, exportPolicyReloadWithdrawPrefix, action2, tc.wantAction2)
			}
			mod := policyTree.GetList("modify")["EXPORT-ATTRS"]
			if mod == nil {
				t.Fatalf("%s has no modify EXPORT-ATTRS", tc.file)
			}
			setBlock := mod.GetContainer("set")
			if setBlock == nil {
				t.Fatalf("%s modify EXPORT-ATTRS has no set container", tc.file)
			}
			if med, _ := setBlock.Get("med"); med != tc.wantMED {
				t.Fatalf("%s EXPORT-ATTRS med = %q, want %s", tc.file, med, tc.wantMED)
			}
			if comms := setBlock.GetSlice("community-add"); len(comms) != 1 || comms[0] != tc.wantCommunity {
				t.Fatalf("%s EXPORT-ATTRS community-add = %v, want [%s]", tc.file, comms, tc.wantCommunity)
			}
			bgpTree := tree.GetContainer("bgp")
			if bgpTree == nil {
				t.Fatalf("%s has no bgp container", tc.file)
			}
			frrPeer := bgpTree.GetList("peer")[peerFRR]
			if frrPeer == nil {
				t.Fatalf("%s has no bgp peer frr", tc.file)
			}
			updates := frrPeer.GetListOrdered("update")
			if len(updates) != 2 {
				t.Fatalf("%s peer frr has %d update blocks, want 2 (both static routes kept across reload)", tc.file, len(updates))
			}
			wantContents := []string{"add " + exportPolicyReloadKeepPrefix, "add " + exportPolicyReloadWithdrawPrefix}
			for i, wantContent := range wantContents {
				nlris := updates[i].Value.GetListOrdered("nlri")
				if len(nlris) != 1 {
					t.Fatalf("%s update[%d] has %d nlri entries, want 1", tc.file, i, len(nlris))
				}
				if fam := config.StripListKeySuffix(nlris[0].Key); fam != zeIPv4Unicast {
					t.Fatalf("%s update[%d] family = %q, want %s", tc.file, i, fam, zeIPv4Unicast)
				}
				if content, _ := nlris[0].Value.Get("content"); content != wantContent {
					t.Fatalf("%s update[%d] content = %q, want %q", tc.file, i, content, wantContent)
				}
			}
		})
	}
}
