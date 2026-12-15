// Design: docs/architecture/testing/interop.md -- a peer's received route count across an FRR enhanced route refresh.
// Related: check_enhanced_refresh_count_predicate.go -- the predicates these subtests drive.
package bgp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// enhancedRefreshCountCheckerBranches drives the enhanced refresh count
// predicates in both polarities.
// VALIDATES: Ze's peer row is read only with its routes-received and
// connections-established present, FRR's advertised count only from its
// totalPrefixCounter, the counts agree only on the one Established session at
// the wanted value, and Ze's reset answer counts only as the one refresh
// request it should be.
// Method: Ze- and FRR-shaped JSON answers, one correct and one per wrong reading.
// PREVENTS: an absent count read as zero, a reconnected session read as the
// original one, one end's count accepted while the other differs, and a
// skipped or failed reset read as a request sent.
func enhancedRefreshCountCheckerBranches(t *testing.T) {
	t.Run("ze-row", enhancedRefreshZeRowBranches)
	t.Run("frr-advertised", enhancedRefreshFRRAdvertisedBranches)
	t.Run("verdict", enhancedRefreshVerdictBranches)
	t.Run("requested", enhancedRefreshRequestedBranches)
}

func enhancedRefreshZeRowBranches(t *testing.T) {
	const frr = "172.30.0.3"
	rows := `[{"address":"172.30.0.9","peer-state":"established","routes-received":3,"connections-established":1},` +
		`{"address":"172.30.0.3","peer-state":"established","routes-received":7,"connections-established":1}]`
	row, err := decodeEnhancedRefreshZeRow(rows, frr)
	if err != nil {
		t.Fatal(err)
	}
	if row.RoutesReceived == nil || *row.RoutesReceived != 7 {
		t.Fatalf("routes-received = %v, want FRR's 7", row.RoutesReceived)
	}
	for name, answer := range map[string]string{
		"no routes-received": `[{"address":"172.30.0.3","peer-state":"established","connections-established":1}]`,
		"no established":     `[{"address":"172.30.0.3","peer-state":"established","routes-received":7}]`,
		"no row":             `[{"address":"172.30.0.9","peer-state":"established","routes-received":7,"connections-established":1}]`,
		"retired record":     `{"peers":[{"address":"172.30.0.3","peer-state":"established","routes-received":7,"connections-established":1}]}`,
	} {
		if _, err := decodeEnhancedRefreshZeRow(answer, frr); err == nil {
			t.Errorf("%s: decoded %s", name, answer)
		}
	}
}

func enhancedRefreshFRRAdvertisedBranches(t *testing.T) {
	count, err := decodeFRRAdvertisedCount(`{"bgpTableVersion":12,"bgpLocalRouterId":"172.30.0.3","defaultLocPrf":100,"localAS":65002,"advertisedRoutes": {},"totalPrefixCounter":7,"filteredPrefixCounter":0,"totalPathsCount":7}`)
	if err != nil {
		t.Fatal(err)
	}
	if count != 7 {
		t.Fatalf("advertised count = %d, want 7", count)
	}
	for _, answer := range []string{`{"advertisedRoutes": {}}`, `% No such neighbor`} {
		if _, err := decodeFRRAdvertisedCount(answer); err == nil {
			t.Errorf("decoded %q", answer)
		}
	}
}

func enhancedRefreshVerdictBranches(t *testing.T) {
	counts := func(state string, established, received *uint64, frr uint64) enhancedRefreshCounts {
		return enhancedRefreshCounts{Ze: enhancedRefreshZeRow{Address: "172.30.0.3", PeerState: state, RoutesReceived: received, Established: established}, FRRAdvertised: frr}
	}
	value := func(number uint64) *uint64 { return &number }
	if err := counts(peerStateEstablished, value(1), value(7), 7).verdict(7); err != nil {
		t.Fatal(err)
	}
	tests := map[string]enhancedRefreshCounts{
		"session down":          counts("idle", value(1), value(7), 7),
		"session re-made":       counts(peerStateEstablished, value(2), value(7), 7),
		"Ze over-counts":        counts(peerStateEstablished, value(1), value(10), 7),
		"FRR still advertising": counts(peerStateEstablished, value(1), value(7), 10),
		"no routes-received":    counts(peerStateEstablished, value(1), nil, 7),
		"no established":        counts(peerStateEstablished, nil, value(7), 7),
	}
	for name, observed := range tests {
		if err := observed.verdict(7); err == nil {
			t.Errorf("%s: accepted %s", name, observed)
		}
	}
	if text := counts(peerStateEstablished, nil, nil, 7).String(); strings.Count(text, "absent") != 2 {
		t.Errorf("an absent count is not named absent: %s", text)
	}
}

func enhancedRefreshRequestedBranches(t *testing.T) {
	const frr = "172.30.0.3"
	row := func(peer, action, result string) string {
		return `{"peer":"` + peer + `","name":"frr","group":"refresh-peers","action":"` + action + `","result":"` + result + `","reason":""}`
	}
	answer := func(rows ...string) string {
		return `{"scope":"peer-group","peers-selected":1,"family":"ipv4/unicast","group":"refresh-peers","peers":[` + strings.Join(rows, ",") + `]}`
	}
	if err := enhancedRefreshRequested(answer(row(frr, "route-refresh-request", "requested")), frr); err != nil {
		t.Fatal(err)
	}
	for name, output := range map[string]string{
		"skipped":       answer(row(frr, "route-refresh-request", "skipped")),
		"other peer":    answer(row("172.30.0.9", "route-refresh-request", "requested")),
		"hard reset":    answer(row(frr, "administrative-reset", "requested")),
		"no rows":       answer(),
		"two rows":      answer(row(frr, "route-refresh-request", "requested"), row(frr, "route-refresh-request", "requested")),
		"not an answer": `Error: unknown command`,
	} {
		if err := enhancedRefreshRequested(output, frr); err == nil {
			t.Errorf("%s: accepted %s", name, output)
		}
	}
}

// VALIDATES: frr.conf originates exactly the prefixes the checker expects
// before the refresh, lists exactly the denied ones in REFRESH-DENIED, and
// does not yet originate the ones the checker adds; ze.conf puts the FRR peer
// in the group the checker's reset command names.
// PREVENTS: the checker's prefix sets and the scenario's configuration, two
// declarations of one fact, drifting apart, which would fail the lab for a
// reason that is not Ze's.
func TestEnhancedRefreshCountScenarioConfig(t *testing.T) {
	directory := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", enhancedRefreshCountScenario)
	data, err := os.ReadFile(filepath.Join(directory, "frr.conf"))
	if err != nil {
		t.Fatal(err)
	}
	var networks, denied []string
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "network" {
			networks = append(networks, fields[1])
		}
		// ip prefix-list REFRESH-DENIED seq <n> permit <prefix>
		if len(fields) == 7 && fields[1] == "prefix-list" && fields[2] == "REFRESH-DENIED" && fields[5] == "permit" {
			denied = append(denied, fields[6])
		}
	}
	var originated, deniedWant []string
	for _, prefix := range slices.Concat(enhancedRefreshKept, enhancedRefreshDenied) {
		originated = append(originated, prefix.String())
	}
	for _, prefix := range enhancedRefreshDenied {
		deniedWant = append(deniedWant, prefix.String())
	}
	if !slices.Equal(networks, originated) {
		t.Errorf("frr.conf originates %v, want %v", networks, originated)
	}
	if !slices.Equal(denied, deniedWant) {
		t.Errorf("frr.conf REFRESH-DENIED lists %v, want %v", denied, deniedWant)
	}
	tree, err := readZeConfig(filepath.Join(directory, zeConfigFile))
	if err != nil {
		t.Fatalf("read scenario config: %v", err)
	}
	bgpTree := tree.GetContainer("bgp")
	if bgpTree == nil {
		t.Fatal("scenario ze.conf has no bgp container")
	}
	group := bgpTree.GetList("group")[enhancedRefreshCountGroup]
	if group == nil {
		t.Fatalf("scenario ze.conf has no bgp group %s", enhancedRefreshCountGroup)
	}
	if group.GetList("peer")["frr"] == nil {
		t.Fatalf("bgp group %s has no peer frr", enhancedRefreshCountGroup)
	}
}
