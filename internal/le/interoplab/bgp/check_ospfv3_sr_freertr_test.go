// Design: docs/architecture/testing/interop.md -- OSPFv3 Segment Routing against freeRouter.
// Related: check_ospfv3_sr_freertr.go -- the verdicts judged here.
// Related: prepare_freertr.go -- the peer and the image declaration.
package bgp

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/interoplab/grantcheck"
	"github.com/ze-software/ze/internal/le/interoplab/rsvpte"
)

// VALIDATES: a label route passes only as the whole row the scenario needs.
// PREVENTS: a check that greps for the in-label, which the old scenario did, and
// which a pop, a swap to another label or another interface all satisfy.
func TestMPLSRouteVerdict(t *testing.T) {
	const pop = "15000 via inet6 fe80::14 dev eth0 proto 250 \n"
	const swap = "16100 as to 30100 via inet6 fe80::14 dev eth0 proto 250 \n"
	for _, row := range []struct {
		name   string
		output string
		want   []string
		passes bool
	}{
		{"pop", pop + swap, ospfv3SRAdjacencyRoute, true},
		{"swap", pop + swap, ospfv3SRPrefixRoute, true},
		{"no route", swap, ospfv3SRAdjacencyRoute, false},
		{"empty table", "", ospfv3SRAdjacencyRoute, false},
		{"pop where a swap is due", "16100 via inet6 fe80::14 dev eth0 \n", ospfv3SRPrefixRoute, false},
		{"swap where a pop is due", "15000 as to 30100 via inet6 fe80::14 dev eth0 \n", ospfv3SRAdjacencyRoute, false},
		{"another out-label", strings.Replace(swap, "30100", "16100", 1), ospfv3SRPrefixRoute, false},
		{"another next hop", strings.Replace(pop, "fe80::14", "fe80::15", 1), ospfv3SRAdjacencyRoute, false},
		{"another interface", strings.Replace(pop, "eth0", "eth1", 1), ospfv3SRAdjacencyRoute, false},
		{"no interface", "15000 via inet6 fe80::14\n", ospfv3SRAdjacencyRoute, false},
		{"two routes", pop + pop, ospfv3SRAdjacencyRoute, false},
		{"own label to the loopback", pop + "16200 dev lo proto 250 \n", ospfv3SROwnRoute, true},
		{"own label missing", pop + swap, ospfv3SROwnRoute, false},
		{"own label swapped to a neighbor", "16200 as to 30200 via inet6 fe80::14 dev eth0 proto 250 \n", ospfv3SROwnRoute, false},
		{"own label popped to a neighbor", "16200 via inet6 fe80::14 dev eth0 proto 250 \n", ospfv3SROwnRoute, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			if err := mplsRouteVerdict(row.output, row.want); (err == nil) != row.passes {
				t.Fatalf("verdict %v, want passes=%v", err, row.passes)
			}
		})
	}
}

// VALIDATES: freeRouter's label entry passes only with Ze's label, through
// OSPFv3, toward a link-local next hop. The rows follow tabLabelEntry.getShow.
func TestFreeRtrLabelVerdict(t *testing.T) {
	const entry = "freertr#show mpls forwarding 30200\r\n" +
		"category      value\r\n" +
		"label         30200\r\n" +
		"key           ospf6srgb-ospf6 segrou gb\r\n" +
		"working       true\r\n" +
		"interface     ethernet1\r\n" +
		"nexthop       fe80::42:acff:fe1e:2\r\n" +
		"remote label   16200\r\n" +
		"need local    false\r\n" +
		"freertr#exit\r\n"
	for _, row := range []struct {
		name, old, replacement string
		passes                 bool
	}{
		{"programmed", "", "", true},
		{"reserved only", "remote label   16200", "remote label  unlabelled", false},
		{"freeRouter's own base", "remote label   16200", "remote label   30200", false},
		{"two labels", "remote label   16200", "remote label   16200 16201", false},
		{"another protocol", "ospf6srgb-ospf6", "ospf4srgb-ospf4", false},
		{"no next hop", "fe80::42:acff:fe1e:2", "null", false},
		{"no such label", entry[strings.Index(entry, "category"):], "no such label\r\n", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			output := entry
			if row.old != "" {
				output = strings.Replace(entry, row.old, row.replacement, 1)
			}
			if err := freeRtrLabelVerdict(output, ospfv3SRZeLabel); (err == nil) != row.passes {
				t.Fatalf("verdict %v, want passes=%v", err, row.passes)
			}
		})
	}
}

// VALIDATES: Full is read from Ze's own row of rtrOspf6.showNeighs.
func TestFreeRtrFullWith(t *testing.T) {
	const header = "freertr#show ipv6 ospf 1 neighbor\r\ninterface  area  address  routerid  state  uptime\r\n"
	for _, row := range []struct {
		name, rows string
		passes     bool
	}{
		{"full", "ethernet1  0  fe80::2  192.0.2.2  full  00:00:09\r\n", true},
		{"exchanging", "ethernet1  0  fe80::2  192.0.2.2  xchg  00:00:01\r\n", false},
		{"another neighbor", "ethernet1  0  fe80::2  192.0.2.22  full  00:00:09\r\n", false},
		{"none", "", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			if err := freeRtrFullWith(header+row.rows, ospfv3SRZeRouter); (err == nil) != row.passes {
				t.Fatalf("verdict %v, want passes=%v", err, row.passes)
			}
		})
	}
}

// VALIDATES: the committed scenario starts the patched freeRouter with the two
// grants it needs, its image is declared for a run that selects the scenario and
// is optional, and a run that does not select it never builds the Java image.
func TestOSPFv3SRScenarioRunsFreeRouter(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	scenarios := filepath.Join(root, "test", "interop", "scenarios")
	peers, err := freeRtrPeers(filepath.Join(scenarios, ospfv3SRScenario), "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 1 {
		t.Fatalf("the scenario starts %d freeRouter containers, want 1", len(peers))
	}
	if peers[0].Image != rsvpte.FreeRtrImage {
		t.Errorf("freeRouter starts from %q, want %q", peers[0].Image, rsvpte.FreeRtrImage)
	}
	want := grantcheck.Grants{Capabilities: []string{capabilityNetAdmin, "NET_RAW"}}
	for _, problem := range grantcheck.Problems(grantcheck.ParsePeer(peers[0], grantcheck.StagedRoots(t)...), want) {
		t.Error(problem)
	}
	for _, row := range []struct {
		scenario string
		declared bool
	}{{ospfv3SRScenario, true}, {"ospfv3-frr", false}} {
		suite, err := suiteFor(root, Options{Scenario: row.scenario, Suffix: "freertr-image"})
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(suite.Images, func(image interoplab.ImageBuild) bool { return image.Name == rsvpte.FreeRtrImage })
		if (at >= 0) != row.declared {
			t.Errorf("%s declares the freeRouter image: %v, want %v", row.scenario, at >= 0, row.declared)
		}
		if at >= 0 && suite.Images[at].Required {
			t.Errorf("%s makes the freeRouter image required, so its build failure would end the whole suite", row.scenario)
		}
	}
}
