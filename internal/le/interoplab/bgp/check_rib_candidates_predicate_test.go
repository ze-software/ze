package bgp

import (
	"net/netip"
	"strings"
	"testing"
)

// VALIDATES: ribCandidatesVerdict binds every judged field to one path, and
// demands exactly the wanted paths.
// Method: Ze-shaped show rib answers (the routes envelope, one flat row per
// path and per equal-cost next hop) for the OSPF scenario's tagged prefix, one
// correct and one per way a substring check would have been fooled.
// PREVENTS: the static path's 150 standing for the OSPF path's distance, a
// selected flag read from the wrong path, a missing or extra path, a next hop
// listed twice, and a hidden-by or hidden-reason read from another path
// passing.
func TestRIBCandidatesVerdict(t *testing.T) {
	prefix := netip.MustParsePrefix("10.88.1.0/24")
	wants := []ribCandidateWant{
		{source: sourceOSPF, distanceJudged: true, distance: 200},
		{source: sourceStatic, selected: true, distanceJudged: true, distance: 150},
	}
	const good = `{"routes":[
		{"prefix":"10.88.1.0/24","family":"ipv4/unicast","protocol":"static","selected":true,"next-hop":"10.0.0.9",
			"interface":null,"distance":150,"metric":0,"age":null,"table":"default","route-type":null,
			"hidden":false,"hidden-reason":null,"ecmp-paths":null,"attributes":{"instance":0,"priority":150}},
		{"prefix":"10.88.1.0/24","family":"ipv4/unicast","protocol":"ospf","selected":false,"next-hop":"10.0.0.2",
			"interface":"eth1","distance":200,"metric":20,"age":null,"table":"default","route-type":"external-2",
			"hidden":false,"hidden-reason":null,"ecmp-paths":null,"attributes":{"instance":0}}],
		"routes-total":2,"prefixes-total":1,"routes-selected":1}`
	if err := ribCandidatesVerdict(good, prefix, wants); err != nil {
		t.Fatalf("correct answer refused: %v", err)
	}
	const ospfOverTwoHops = `{"routes":[
		{"prefix":"10.88.1.0/24","protocol":"static","selected":true,"next-hop":"10.0.0.9","distance":150,"hidden-reason":null,"attributes":{"instance":0}},
		{"prefix":"10.88.1.0/24","protocol":"ospf","next-hop":"10.0.0.2","distance":200,"hidden-reason":null,"ecmp-paths":2,"attributes":{"instance":0}},
		{"prefix":"10.88.1.0/24","protocol":"ospf","next-hop":"10.0.0.3","distance":200,"hidden-reason":null,"ecmp-paths":2,"attributes":{"instance":0}}]}`
	if err := ribCandidatesVerdict(ospfOverTwoHops, prefix, wants); err != nil {
		t.Fatalf("a path over two equal-cost next hops counted as two paths: %v", err)
	}
	for _, tc := range []struct {
		name   string
		output string
		reason string
	}{
		{"distances swapped", `{"routes":[
			{"prefix":"10.88.1.0/24","protocol":"static","distance":200,"selected":true,"attributes":{"instance":0}},
			{"prefix":"10.88.1.0/24","protocol":"ospf","distance":150,"attributes":{"instance":0}}]}`, "no path of"},
		{"selected on the other path", `{"routes":[
			{"prefix":"10.88.1.0/24","protocol":"static","distance":150,"attributes":{"instance":0}},
			{"prefix":"10.88.1.0/24","protocol":"ospf","distance":200,"selected":true,"attributes":{"instance":0}}]}`, "no path of"},
		{"distance null", `{"routes":[
			{"prefix":"10.88.1.0/24","protocol":"static","distance":150,"selected":true,"attributes":{"instance":0}},
			{"prefix":"10.88.1.0/24","protocol":"ospf","distance":null,"attributes":{"instance":0}}]}`, "no path of"},
		{"one next hop of a path wrong", `{"routes":[
			{"prefix":"10.88.1.0/24","protocol":"static","distance":150,"selected":true,"attributes":{"instance":0}},
			{"prefix":"10.88.1.0/24","protocol":"ospf","next-hop":"10.0.0.2","distance":200,"attributes":{"instance":0}},
			{"prefix":"10.88.1.0/24","protocol":"ospf","next-hop":"10.0.0.3","distance":110,"attributes":{"instance":0}}]}`, "no path of"},
		{"missing path", `{"routes":[{"prefix":"10.88.1.0/24","protocol":"ospf","distance":200,"attributes":{"instance":0}}]}`, "holds 1 paths"},
		{"extra path", `{"routes":[
			{"prefix":"10.88.1.0/24","protocol":"static","distance":150,"selected":true,"attributes":{"instance":0}},
			{"prefix":"10.88.1.0/24","protocol":"ospf","distance":200,"attributes":{"instance":0}},
			{"prefix":"10.88.1.0/24","protocol":"bgp","distance":20,"attributes":{"instance":0}}]}`, "holds 3 paths"},
		{"no row", `{"routes":[{"prefix":"10.88.2.0/24","protocol":"ospf","distance":110,"attributes":{"instance":0}}]}`, "no row for"},
		{"no routes list", `[]`, "decode"},
		{"routes list null", `{"routes":null}`, "no routes list"},
		{"next hop twice", `{"routes":[
			{"prefix":"10.88.1.0/24","protocol":"static","next-hop":"10.0.0.9","distance":150,"selected":true,"attributes":{"instance":0}},
			{"prefix":"10.88.1.0/24","protocol":"static","next-hop":"10.0.0.9","distance":150,"selected":true,"attributes":{"instance":0}},
			{"prefix":"10.88.1.0/24","protocol":"ospf","distance":200,"attributes":{"instance":0}}]}`, "twice"},
		{"member row with no instance", `{"routes":[
			{"prefix":"10.88.1.0/24","protocol":"static","distance":150,"selected":true,"attributes":{"instance":0}},
			{"prefix":"10.88.1.0/24","protocol":"ospf","distance":200,"attributes":{}}]}`, "no instance"},
		{"not json", `show rib: unknown argument`, "decode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ribCandidatesVerdict(tc.output, prefix, wants)
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.reason)
			}
		})
	}
	hidden := []ribCandidateWant{{source: sourceISIS, hidden: true, hiddenBy: hiddenBySource, chain: isisImportAttachment}}
	isisPrefix := netip.MustParsePrefix("10.77.1.0/24")
	if err := ribCandidatesVerdict(`{"routes":[
		{"prefix":"10.77.1.0/24","protocol":"isis","distance":115,"hidden":true,"hidden-reason":"isis import",
			"attributes":{"instance":0,"hidden-by":"source"}}]}`, isisPrefix, hidden); err != nil {
		t.Fatalf("hidden IS-IS path refused: %v", err)
	}
	for _, output := range []string{
		`{"routes":[{"prefix":"10.77.1.0/24","protocol":"isis","hidden":false,"hidden-reason":null,"attributes":{"instance":0}}]}`,
		`{"routes":[{"prefix":"10.77.1.0/24","protocol":"isis","hidden":true,"hidden-reason":"rib import","attributes":{"instance":0,"hidden-by":"central"}}]}`,
		`{"routes":[{"prefix":"10.77.1.0/24","protocol":"isis","hidden":true,"hidden-reason":"source","attributes":{"instance":0,"hidden-by":"source"}}]}`,
		`{"routes":[{"prefix":"10.77.1.0/24","protocol":"isis","hidden":true,"hidden-reason":"isis import","attributes":{"instance":0}}]}`,
	} {
		if err := ribCandidatesVerdict(output, isisPrefix, hidden); err == nil {
			t.Fatalf("wrong hidden verdict accepted: %s", output)
		}
	}
	selected := []ribCandidateWant{{source: sourceISIS, selected: true}}
	if err := ribCandidatesVerdict(`{"routes":[{"prefix":"10.77.1.0/24","protocol":"isis","selected":true,`+
		`"hidden":false,"hidden-reason":"isis import","attributes":{"instance":0}}]}`, isisPrefix, selected); err == nil {
		t.Fatal("a selected path carrying a hidden-reason accepted")
	}
}

// VALIDATES: frrISISRouteVerdict accepts only a selected IS-IS route through
// the named next hop.
// Method: FRR-shaped `show ip route <p> json` answers.
// PREVENTS: a route FRR-B learned some other way (another protocol, another
// next hop, not selected) standing as proof that Ze flooded the LSP.
func TestFRRISISRouteVerdict(t *testing.T) {
	prefix := netip.MustParsePrefix("10.77.1.0/24")
	nextHop := netip.MustParseAddr("10.102.0.2")
	good := `{"10.77.1.0/24":[{"prefix":"10.77.1.0/24","protocol":"isis","selected":true,"nexthops":[{"ip":"10.102.0.2","interfaceName":"eth1"}]}]}`
	if err := frrISISRouteVerdict(good, prefix, nextHop); err != nil {
		t.Fatalf("correct answer refused: %v", err)
	}
	for _, output := range []string{
		`{}`,
		`{"10.77.1.0/24":[{"protocol":"connected","selected":true,"nexthops":[{"ip":"10.102.0.2"}]}]}`,
		`{"10.77.1.0/24":[{"protocol":"isis","selected":false,"nexthops":[{"ip":"10.102.0.2"}]}]}`,
		`{"10.77.1.0/24":[{"protocol":"isis","selected":true,"nexthops":[{"ip":"10.101.0.3"}]}]}`,
		`not json`,
	} {
		if err := frrISISRouteVerdict(output, prefix, nextHop); err == nil {
			t.Fatalf("wrong route accepted: %s", output)
		}
	}
}
