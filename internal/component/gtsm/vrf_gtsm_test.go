// Design: docs/architecture/gtsm.md -- multi-VRF GTSM publisher, ze_gtsm rule order, and prerouting link-local isolation
// Design: standards/rfc/short/rfc5082.md -- RFC 5082 Section 3 Trusted/Unknown isolation across network instances
// Overview: instance.go -- SetPeersForInstance, SetFilterForInstance, RemoveInstance, and FilterTablesForInstances

package gtsm

import (
	"errors"
	"net/netip"
	"reflect"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

type instanceRouteCall struct {
	tableID   uint32
	vrfDevice string
	wanted    []Peer
	previous  []Peer
}

type instanceCapture struct {
	*capture
	tableRoutes []instanceRouteCall
	tableLists  []uint32
}

func captureInstanceSeams(t *testing.T) *instanceCapture {
	t.Helper()
	base := captureSeams(t)
	ic := &instanceCapture{capture: base}

	prevInstances := instances
	prevApplyTable := applyRoutesInTable
	prevListTable := listRoutesInTable
	instances = nil
	applyRoutesInTable = func(tableID uint32, vrfDevice string, wanted, previous []Peer) error {
		ic.tableRoutes = append(ic.tableRoutes, instanceRouteCall{
			tableID:   tableID,
			vrfDevice: vrfDevice,
			wanted:    wanted,
			previous:  previous,
		})
		return nil
	}
	listRoutesInTable = func(tableID uint32) ([]Peer, error) {
		ic.tableLists = append(ic.tableLists, tableID)
		return nil, nil
	}
	t.Cleanup(func() {
		instances = prevInstances
		applyRoutesInTable = prevApplyTable
		listRoutesInTable = prevListTable
	})
	return ic
}

// TestGTSMRulesJudgeOneInstance proves multi-VRF ze_gtsm rule ordering,
// per-instance rule names, IKE ESP fast-path protocol-first placement,
// per-table route reconciliation, single-instance withdrawal, and per-table
// doctor commands.
//
// VALIDATES: AC-26, AC-22 -- named-instance rules precede vrf-accept and
// default-instance rules; identical peer IPs in two VRFs keep distinct rule
// names; removing one instance withdraws only its slice and keeps ze_gtsm until
// the last instance is empty; doctor fix commands print `table <id>`.
// PREVENTS: GTSM on a peer in red dropping Trusted/Unknown packets in blue or
// default, duplicate rule names across VRFs, or removing one VRF wiping ze_gtsm
// for another active VRF.
func TestGTSMRulesJudgeOneInstance(t *testing.T) {
	ic := captureInstanceSeams(t)

	samePeer := Peer{
		Addr:     netip.MustParseAddr("192.0.2.2"),
		Port:     179,
		HopLimit: 255,
		Floor:    255,
	}
	v6Peer := Peer{
		Addr:     netip.MustParseAddr("2001:db8::2"),
		Port:     179,
		HopLimit: 255,
		Floor:    254,
	}
	sameRange := Range{
		Prefix: netip.MustParsePrefix("198.51.100.0/24"),
		Port:   179,
		Floor:  255,
	}

	if err := SetPeers([]Peer{samePeer}, []Range{sameRange}); err != nil {
		t.Fatalf("SetPeers(default): %v", err)
	}
	if err := SetPeersForInstance("red", 1001, "red", []Peer{samePeer, v6Peer}, []Range{sameRange}); err != nil {
		t.Fatalf("SetPeersForInstance(red): %v", err)
	}
	if err := SetPeersForInstance("blue", 1002, "blue", []Peer{samePeer}, []Range{sameRange}); err != nil {
		t.Fatalf("SetPeersForInstance(blue): %v", err)
	}

	// Verify per-table route reconciliation calls targeted tables 1001 and 1002.
	if len(ic.tableRoutes) != 2 {
		t.Fatalf("tableRoutes count = %d, want 2", len(ic.tableRoutes))
	}
	if ic.tableRoutes[0].tableID != 1001 || ic.tableRoutes[0].vrfDevice != "red" {
		t.Fatalf("first named route call = %+v, want table 1001 vrf red", ic.tableRoutes[0])
	}
	if ic.tableRoutes[1].tableID != 1002 || ic.tableRoutes[1].vrfDevice != "blue" {
		t.Fatalf("second named route call = %+v, want table 1002 vrf blue", ic.tableRoutes[1])
	}
	if len(ic.tableLists) != 2 || ic.tableLists[0] != 1001 || ic.tableLists[1] != 1002 {
		t.Fatalf("tableLists = %v, want [1001 1002]", ic.tableLists)
	}

	gotTables := ic.tables[len(ic.tables)-1]
	if err := firewall.ValidateTables(gotTables); err != nil {
		t.Fatalf("ValidateTables(multi-VRF ze_gtsm): %v", err)
	}
	if len(gotTables) != 1 || gotTables[0].Name != filterTableName {
		t.Fatalf("tables = %+v, want one ze_gtsm table", gotTables)
	}
	if len(gotTables[0].Chains) != 1 || gotTables[0].Chains[0].Name != filterChainName {
		t.Fatalf("chains = %+v, want single input chain", gotTables[0].Chains)
	}
	terms := gotTables[0].Chains[0].Terms

	// Locate vrf-accept separator and verify ordering: blue -> red -> vrf-accept -> default.
	vrfAcceptIdx := -1
	seenNames := make(map[string]bool, len(terms))
	for i, term := range terms {
		if seenNames[term.Name] {
			t.Fatalf("duplicate term name %q in ze_gtsm", term.Name)
		}
		seenNames[term.Name] = true
		if term.Name == vrfAcceptTermName {
			vrfAcceptIdx = i
		}
	}
	if vrfAcceptIdx <= 0 || vrfAcceptIdx >= len(terms)-1 {
		t.Fatalf("vrf-accept index = %d (total %d), want strictly between named and default terms", vrfAcceptIdx, len(terms))
	}
	vrfAccept := terms[vrfAcceptIdx]
	if !reflect.DeepEqual(vrfAccept.Matches, []firewall.Match{firewall.MatchInputInterfaceKind{Kind: vrfDeviceKind}}) {
		t.Fatalf("vrf-accept matches = %+v, want MatchInputInterfaceKind(vrf)", vrfAccept.Matches)
	}
	if !reflect.DeepEqual(vrfAccept.Actions, []firewall.Action{firewall.Accept{}}) {
		t.Fatalf("vrf-accept actions = %+v, want Accept", vrfAccept.Actions)
	}

	// Named-instance terms (before vrf-accept): check protocol-first invariant and iifname match at index 1.
	for _, term := range terms[:vrfAcceptIdx] {
		if !strings.HasPrefix(term.Name, "vrf-blue__") && !strings.HasPrefix(term.Name, "vrf-red__") {
			t.Fatalf("unexpected named-instance term name %q before vrf-accept", term.Name)
		}
		if len(term.Matches) < 2 {
			t.Fatalf("term %q has %d matches, want >= 2", term.Name, len(term.Matches))
		}
		switch term.Matches[0].(type) {
		case firewall.MatchProtocol, firewall.MatchICMPType:
		default:
			t.Fatalf("term %q first match = %T, want MatchProtocol or MatchICMPType for IKE ESP fast path", term.Name, term.Matches[0])
		}
		iif, ok := term.Matches[1].(firewall.MatchInputInterface)
		if !ok {
			t.Fatalf("term %q second match = %T, want MatchInputInterface", term.Name, term.Matches[1])
		}
		wantDev := "blue"
		if strings.HasPrefix(term.Name, "vrf-red__") {
			wantDev = "red"
		}
		if iif.Name != wantDev {
			t.Fatalf("term %q MatchInputInterface = %q, want %q", term.Name, iif.Name, wantDev)
		}
	}

	// Default-instance terms (after vrf-accept): must match exact default FilterTables terms.
	wantDefault := FilterTables([]Peer{samePeer}, []Range{sameRange})[0].Chains[0].Terms
	if !reflect.DeepEqual(terms[vrfAcceptIdx+1:], wantDefault) {
		t.Fatalf("default terms after vrf-accept differ from FilterTables:\ngot:  %+v\nwant: %+v", terms[vrfAcceptIdx+1:], wantDefault)
	}

	// Removing red withdraws only red; blue and default stay in ze_gtsm.
	if err := RemoveInstance("red"); err != nil {
		t.Fatalf("RemoveInstance(red): %v", err)
	}
	afterRed := ic.tables[len(ic.tables)-1]
	if len(afterRed) != 1 {
		t.Fatalf("after removing red, table count = %d, want 1", len(afterRed))
	}
	for _, term := range afterRed[0].Chains[0].Terms {
		if strings.HasPrefix(term.Name, "vrf-red__") {
			t.Fatalf("red term %q survived RemoveInstance(red)", term.Name)
		}
	}

	// Removing blue leaves only default -> byte-identical to default FilterTables.
	if err := RemoveInstance("blue"); err != nil {
		t.Fatalf("RemoveInstance(blue): %v", err)
	}
	afterBlue := ic.tables[len(ic.tables)-1]
	wantDefaultTables := FilterTables([]Peer{samePeer}, []Range{sameRange})
	if !reflect.DeepEqual(afterBlue, wantDefaultTables) {
		t.Fatalf("after removing last named instance, ze_gtsm is not byte-identical to default:\ngot:  %+v\nwant: %+v", afterBlue, wantDefaultTables)
	}

	// Removing default withdraws ze_gtsm completely.
	if err := SetPeers(nil, nil); err != nil {
		t.Fatalf("SetPeers(nil, nil): %v", err)
	}
	if got := ic.tables[len(ic.tables)-1]; got != nil {
		t.Fatalf("after clearing all instances, tables = %+v, want nil", got)
	}

	// Verify doctor route inspection and flush commands name table <id> for named VRFs.
	if got := routeShowCommandInTable(samePeer.Addr, 1001); got != "ip -4 route show exact 192.0.2.2/32 table 1001" {
		t.Fatalf("routeShowCommandInTable(v4, 1001) = %q", got)
	}
	if got := routeShowCommandInTable(samePeer.Addr, defaultTableID); got != "ip -4 route show exact 192.0.2.2/32" {
		t.Fatalf("routeShowCommandInTable(v4, main) = %q", got)
	}
	if got := removeRoutesCommandInTable(1001); got != "ip -4 route flush table 1001 proto 249; ip -6 route flush table 1001 proto 249" {
		t.Fatalf("removeRoutesCommandInTable(1001) = %q", got)
	}
	if got := removeRouteCommandInTable(samePeer.Addr, 1001); got != "ip -4 route del 192.0.2.2/32 table 1001 proto 249" {
		t.Fatalf("removeRouteCommandInTable(v4, 1001) = %q", got)
	}
	if got := routeGetCommandInInstance(samePeer.Addr, "red"); got != "ip route get 192.0.2.2 oif red" {
		t.Fatalf("routeGetCommandInInstance(v4, red) = %q", got)
	}

	// Verify unsettled doctor diagnostics for a named instance include table <id> in fix commands.
	applyRoutesInTable = func(tableID uint32, _ string, _, _ []Peer) error {
		return &routesLeftError{peers: []Peer{samePeer}, cause: errors.New("busy")}
	}
	_ = SetPeersForInstance("red", 1001, "red", []Peer{samePeer}, nil)
	_ = RemoveInstance("red")
	diags := unsettledDiagnostics(false)
	foundTableFix := false
	for _, d := range diags {
		if strings.Contains(d.Message, "network instance red") && strings.Contains(d.Fix, "table 1001 proto 249") {
			foundTableFix = true
		}
	}
	if !foundTableFix {
		t.Fatalf("unsettledDiagnostics(false) missing named-instance table 1001 fix: %+v", diags)
	}
}

// TestGTSMLinkLocalPeersOfInstance proves Phase 2's confirmed mark-free
// prerouting mechanism (CAND2_PREROUTING_FILTER_DROP) for link-local peers
// inside a named VRF.
//
// VALIDATES: AC-48 -- two identical fe80::1 link-local peers on enslaved ports
// p1 (with GTSM floor 255) and p2 (without GTSM) in VRF red emit a mark-free
// inet prerouting filter chain (priority 0) matching MatchProtocol("tcp") first
// and MatchInputInterface("p1") second with zero packet marks and zero p2 drop
// terms.
// PREVENTS: placing VRF link-local GTSM rules in the input hook where Linux
// vrf_ip6_rcv has already rewritten iifname to the VRF device, or leaking a
// drop rule onto port p2.
func TestGTSMLinkLocalPeersOfInstance(t *testing.T) {
	t.Parallel()

	p1GTSM := Peer{
		Addr:     netip.MustParseAddr("fe80::1%p1"),
		Port:     179,
		HopLimit: 255,
		Floor:    255,
	}
	p2Plain := Peer{
		Addr:     netip.MustParseAddr("fe80::1%p2"),
		Port:     179,
		HopLimit: 0,
		Floor:    0,
	}

	tables := FilterTablesForInstances([]InstanceSlice{{
		Instance:  "red",
		TableID:   1001,
		VRFDevice: "red",
		Peers:     []Peer{p1GTSM, p2Plain},
	}})

	if err := firewall.ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables(prerouting link-local ze_gtsm): %v", err)
	}
	if len(tables) != 1 || tables[0].Name != filterTableName {
		t.Fatalf("tables = %+v, want one ze_gtsm table", tables)
	}
	if len(tables[0].Chains) != 1 {
		t.Fatalf("chains = %+v, want only prerouting chain when no input terms exist", tables[0].Chains)
	}
	ch := tables[0].Chains[0]
	if ch.Name != preroutingChainName || !ch.IsBase || ch.Type != firewall.ChainFilter || ch.Hook != firewall.HookPrerouting || ch.Priority != 0 || ch.Policy != firewall.PolicyAccept {
		t.Fatalf("prerouting chain metadata = %+v, want base filter prerouting priority 0 accept", ch)
	}
	if len(ch.Terms) != 1 {
		t.Fatalf("prerouting terms = %+v, want exactly 1 term for p1 only", ch.Terms)
	}

	term := ch.Terms[0]
	if term.Name != "vrf-red__dangerous-fe80--1-listen_p1" {
		t.Fatalf("term name = %q, want vrf-red__dangerous-fe80--1-listen_p1", term.Name)
	}
	wantMatches := []firewall.Match{
		firewall.MatchProtocol{Protocol: "tcp"},
		firewall.MatchInputInterface{Name: "p1"},
		firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("fe80::1/128")}},
		firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 179, Hi: 179}}},
		firewall.MatchIPv6HopLimitBelow{Floor: 255},
	}
	if !reflect.DeepEqual(term.Matches, wantMatches) {
		t.Fatalf("prerouting term matches:\ngot:  %+v\nwant: %+v", term.Matches, wantMatches)
	}
	if !reflect.DeepEqual(term.Actions, []firewall.Action{firewall.Drop{}}) {
		t.Fatalf("prerouting term actions = %+v, want Drop", term.Actions)
	}

	// Ensure no packet-mark action or match exists anywhere in the table (mark-free mechanism).
	for _, m := range term.Matches {
		if _, isMark := m.(firewall.MatchMark); isMark {
			t.Fatalf("prerouting term must be mark-free, found %T", m)
		}
	}
	for _, a := range term.Actions {
		if _, isSetMark := a.(firewall.SetMark); isSetMark {
			t.Fatalf("prerouting term must be mark-free, found %T", a)
		}
	}
}

// TestDefaultInstanceKeepsItsBytes proves default-only routers produce the
// exact byte-identical ze_gtsm firewall.Table before and after multi-VRF GTSM.
//
// VALIDATES: AC-47 -- with zero named instances, FilterTablesForInstances and
// SetPeers produce a ze_gtsm table strictly identical to FilterTables (no
// vrf-accept term, no prerouting chain, unchanged term names and match order).
// PREVENTS: adding VRF-only terms or chains to routers with no network
// instances.
func TestDefaultInstanceKeepsItsBytes(t *testing.T) {
	ic := captureInstanceSeams(t)

	peers := []Peer{
		{Addr: netip.MustParseAddr("192.0.2.2"), Port: 179, HopLimit: 255, Floor: 255},
		{Addr: netip.MustParseAddr("2001:db8::2"), Port: 179, HopLimit: 255, Floor: 254},
		{Addr: netip.MustParseAddr("fe80::1%eth0"), Port: 179, HopLimit: 255, Floor: 255},
	}
	ranges := []Range{
		{Prefix: netip.MustParsePrefix("198.51.100.0/24"), Port: 179, Floor: 255},
		{Prefix: netip.MustParsePrefix("198.51.100.10/32"), Port: 179, Floor: 0},
	}

	want := FilterTables(sortedPeers(peers), owedRanges(sortedRanges(ranges)))
	gotDirect := FilterTablesForInstances([]InstanceSlice{{
		Instance: "",
		TableID:  defaultTableID,
		Peers:    sortedPeers(peers),
		Ranges:   owedRanges(sortedRanges(ranges)),
	}})
	if !reflect.DeepEqual(gotDirect, want) {
		t.Fatalf("FilterTablesForInstances(default-only) differs from FilterTables:\ngot:  %+v\nwant: %+v", gotDirect, want)
	}

	if err := SetPeers(peers, ranges); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	if len(ic.tables) != 1 || !reflect.DeepEqual(ic.tables[0], want) {
		t.Fatalf("SetPeers published table differs from FilterTables:\ngot:  %+v\nwant: %+v", ic.tables, want)
	}
	for _, ch := range ic.tables[0][0].Chains {
		if ch.Name == preroutingChainName {
			t.Fatal("default-only ze_gtsm must not emit a prerouting chain")
		}
		for _, term := range ch.Terms {
			if term.Name == vrfAcceptTermName || strings.HasPrefix(term.Name, "vrf-") {
				t.Fatalf("default-only ze_gtsm emitted VRF term %q", term.Name)
			}
		}
	}
}
