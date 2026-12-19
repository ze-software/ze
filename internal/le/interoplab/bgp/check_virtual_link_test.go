package bgp

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
)

// VALIDATES: the checker accepts FRR's opaque-area database only when its backbone holds the
// injected Type-10 LSA of Ze.
// PREVENTS: ospf-virtual-link-frr passing on an opaque LSA of another router, of another area or
// with another Link State ID, or on an answer that holds no database.
func TestVirtualLinkOpaqueAtFRR(t *testing.T) {
	t.Parallel()
	ze := netip.MustParseAddr("172.30.44.2")
	database := func(area, router, id string) string {
		return fmt.Sprintf(`{"routerId":"172.30.44.3","areaLocalOpaqueLsa":{"areas":{%q:[{"lsaAge":1,"linkStateId":%q,"advertisingRouter":%q}]}}}`, area, id, router)
	}
	for _, test := range []struct {
		name   string
		answer string
		want   bool
	}{
		{"injected LSA", database("0.0.0.0", "172.30.44.2", "200.0.16.146"), true},
		{"another router", database("0.0.0.0", "172.30.44.3", "200.0.16.146"), false},
		{"the transit area", database("0.0.0.1", "172.30.44.2", "200.0.16.146"), false},
		{"another opaque LSA", database("0.0.0.0", "172.30.44.2", "4.0.0.0"), false},
		{"an empty backbone", `{"areaLocalOpaqueLsa":{"areas":{"0.0.0.0":[]}}}`, false},
		{"no database", `{}`, false},
		{"no answer", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if err := virtualLinkOpaqueAtFRR(test.answer, ze); (err == nil) != test.want {
				t.Fatalf("accepted = %v (%v), want %v", err == nil, err, test.want)
			}
		})
	}
}

func TestVirtualLinkMetricsRequireEndpointEvidence(t *testing.T) {
	t.Parallel()
	for _, v6 := range []bool{false, true} {
		t.Run(fmt.Sprint(v6), func(t *testing.T) {
			t.Parallel()
			prefix, label := "ze_ospf", "neighbor"
			changes := "ze_ospf_virtual_link_adjacency_changes_total"
			changesLabels := `transit_area="0.0.0.1",neighbor="172.30.0.3"`
			if v6 {
				prefix, label = "ze_ospfv3", "remote_router_id"
				changes = "ze_ospfv3_virtual_link_reresolves_total"
				changesLabels = `transit_area="0.0.0.1"`
			}
			answer := fmt.Sprintf(`# TYPE %[1]s_virtual_link_cost gauge
%[1]s_virtual_link_cost{transit_area="0.0.0.1",%[2]s="172.30.0.3"} 20
# TYPE %[1]s_virtual_links gauge
%[1]s_virtual_links{transit_area="0.0.0.1",state="up"} 1
%[1]s_virtual_links{transit_area="0.0.0.1",state="down"} 0
# TYPE %[3]s counter
%[3]s{%[4]s} 1
# TYPE ze_ospf_nsm_events_total counter
ze_ospf_nsm_events_total{event="exchange-done"} 2
`, prefix, label, changes, changesLabels)
			observed, err := decodeVirtualLinkMetrics(answer, "172.30.0.3", v6)
			if err != nil {
				t.Fatal(err)
			}
			if observed.Cost != 20 || observed.Up != 1 || observed.Down != 0 || observed.Changes != 1 || observed.Events[0] != 2 {
				t.Fatalf("wrong measured virtual-link state: %+v", observed)
			}
			if _, err := decodeVirtualLinkMetrics(answer, "172.30.0.99", v6); err == nil {
				t.Fatal("accepted another endpoint's cost as virtual-link evidence")
			}
			missingDown := strings.ReplaceAll(answer, prefix+`_virtual_links{transit_area="0.0.0.1",state="down"} 0`+"\n", "")
			if _, err := decodeVirtualLinkMetrics(missingDown, "172.30.0.3", v6); err == nil {
				t.Fatal("an unmeasured down gauge silently became zero")
			}
		})
	}
}

// VALIDATES: the virtual-link checker reads the neighbor rows of both answers
// Ze prints: the document with its recorded chain for the OSPFv3 query, which
// carries a `| limit`, and the bare array for the OSPFv2 query, which does not.
// The OSPFv3 document is cut from the evidence-nightly run of 18 December 2026.
// PREVENTS: ospfv3-vlink-frr failing on a Full virtual link it cannot decode,
// and passing on rows that no address-family scope narrowed.
func TestVirtualLinkNeighborsDecodeBothAnswers(t *testing.T) {
	t.Parallel()
	const row = `{"address":"2001:db8:200::2","address-family":"ipv6-unicast","area":"0.0.0.0",` +
		`"dd-sequence":4232239,"interface":"*vlink-0.0.0.1-172.30.0.3","router-id":"172.30.0.3","state":"full"}`
	const scoped = `{"neighbors":[` + row + `],"pipe":[{"arg":"address-family ipv6-unicast","op":"limit"}]}`
	want := virtualLinkNeighbor{
		Area: "0.0.0.0", RouterID: "172.30.0.3", Interface: "*vlink-0.0.0.1-172.30.0.3",
		Address: "2001:db8:200::2", State: "full", DDSequence: 4232239,
	}
	for _, test := range []struct {
		name   string
		answer string
		v6     bool
		valid  bool
	}{
		{"OSPFv3 document", scoped, true, true},
		{"OSPFv3 rows with no recorded scope", `[` + row + `]`, true, false},
		{"OSPFv3 rows of another scope", strings.ReplaceAll(scoped, `"arg":"address-family ipv6-unicast"`, `"arg":"address-family ipv4-unicast"`), true, false},
		{"OSPFv2 array", `[` + row + `]`, false, true},
		{"OSPFv2 no answer", ``, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			neighbors, err := decodeVirtualLinkNeighbors(test.answer, test.v6)
			if (err == nil) != test.valid {
				t.Fatalf("decode error = %v, valid = %v", err, test.valid)
			}
			if !test.valid {
				return
			}
			if len(neighbors) != 1 || neighbors[0] != want {
				t.Fatalf("neighbors = %+v, want %+v", neighbors, want)
			}
		})
	}
}

func TestVirtualLinkContinuityRejectsRecoveredFlap(t *testing.T) {
	t.Parallel()
	before := virtualLinkObservation{Cost: 20, Up: 1, Changes: 1, Events: [4]float64{2}, Neighbor: virtualLinkNeighbor{Interface: "virtual", DDSequence: 42}}
	after := before
	after.Cost = 40
	if err := requireVirtualLinkContinuity(before, after); err != nil {
		t.Fatalf("cost-only change: %v", err)
	}
	for _, test := range []struct {
		name   string
		change func(*virtualLinkObservation)
	}{
		{"reachability", func(o *virtualLinkObservation) { o.Changes++ }},
		{"recovered exchange", func(o *virtualLinkObservation) { o.Events[0]++ }},
		{"interface down", func(o *virtualLinkObservation) { o.Events[1]++ }},
		{"new exchange identity", func(o *virtualLinkObservation) { o.Neighbor.DDSequence++ }},
		{"new interface", func(o *virtualLinkObservation) { o.Neighbor.Interface = "replacement" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			changed := after
			test.change(&changed)
			if err := requireVirtualLinkContinuity(before, changed); err == nil {
				t.Fatal("accepted a reset virtual adjacency as a cost-only update")
			}
		})
	}
}

func TestVirtualLinkKernelRouteRequiresIntermediateGateway(t *testing.T) {
	t.Parallel()
	gateway := netip.MustParseAddr("10.200.0.2")
	prefix := "10.200.0.4/30"
	for _, test := range []struct {
		name    string
		answer  string
		present bool
		valid   bool
	}{
		{"installed", `[{"dst":"10.200.0.4/30","gateway":"10.200.0.2","dev":"eth1"}]`, true, true},
		{"withdrawn", `[]`, false, true},
		{"unmeasured", `null`, false, false},
		{"far endpoint as gateway", `[{"dst":"10.200.0.4/30","gateway":"10.200.0.6","dev":"eth1"}]`, false, false},
		{"management egress", `[{"dst":"10.200.0.4/30","gateway":"10.200.0.2","dev":"eth0"}]`, false, false},
		{"covering route", `[{"dst":"10.200.0.0/16","gateway":"10.200.0.2","dev":"eth1"}]`, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			present, err := virtualLinkKernelRoutePresent(test.answer, prefix, gateway)
			if (err == nil) != test.valid {
				t.Fatalf("route evidence error = %v, valid = %v", err, test.valid)
			}
			if present != test.present {
				t.Fatalf("route present = %v, want %v", present, test.present)
			}
		})
	}
}

func TestVirtualLinkBIRDRouteRequiresExactOSPFRoute(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		answer  string
		present bool
	}{
		{"backbone route", "2001:db8:10::1/128 unicast [vlink_ospf 12:00:00] * I (150/20)", true},
		{"withdrawn", "BIRD 3.4.0+branch..no.branch..c3669497e394 ready.\nTable master6:\n", false},
		{"covering route", "2001:db8:10::/64 unicast [vlink_ospf 12:00:00] * I (150/20)", false},
		{"another producer", "2001:db8:10::1/128 unicast [connected 12:00:00] * (240)", false},
		{"prefix only in attributes", "2001:db8:20::1/128 unicast [vlink_ospf 12:00:00] * I (150/20)\n\tvia 2001:db8:10::1/128", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if present := virtualLinkBIRDRoutePresent(test.answer); present != test.present {
				t.Fatalf("backbone route present = %v, want %v", present, test.present)
			}
		})
	}
}
