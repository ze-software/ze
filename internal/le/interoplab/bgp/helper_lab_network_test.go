// Design: docs/architecture/testing/interop.md -- announcements on a lab that is not on the base network.
// Related: helper.go -- labAddresses
package bgp

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// VALIDATES: every compiled announcement plan names only addresses of the
// network the lab selected.
// PREVENTS: a leftover Docker network on 172.30.0.0/24 moving the lab to
// another /24, where each peer refuses a next hop on the base network.
func TestAnnouncementPlansFollowTheSelectedNetwork(t *testing.T) {
	addresses, err := newLabAddresses("172.30.1.0/24")
	if err != nil {
		t.Fatal(err)
	}
	moved := 0
	for _, scenario := range compiledProcessScenarios {
		plan, planErr := announcementPlan(scenario)
		if planErr != nil {
			t.Fatal(planErr)
		}
		before := slices.Clone(plan.updates)
		addresses.rebasePlan(&plan)
		for index, update := range plan.updates {
			for _, pair := range [][2]string{{before[index].selector, update.selector}, {before[index].command, update.command}} {
				if want := strings.ReplaceAll(pair[0], "172.30.0.", "172.30.1."); pair[1] != want {
					t.Errorf("%s update %d = %q, want %q", scenario, index, pair[1], want)
				}
				if pair[0] != pair[1] {
					moved++
				}
			}
		}
	}
	if moved == 0 {
		t.Fatal("no plan named a base address, so this test proved nothing")
	}
}

// VALIDATES: a process helper that is not told its network refuses to announce.
// PREVENTS: base addresses announced silently on another network.
func TestLabAddressesRefuseAnUnknownNetwork(t *testing.T) {
	for _, network := range []string{"", "172.30.1", "172.30.1.0/16", "fd00:1e:1::/64"} {
		if _, err := newLabAddresses(network); err == nil {
			t.Errorf("newLabAddresses(%q) was accepted", network)
		}
	}
}

// VALIDATES: the Ze container is told the network the lab selected.
func TestZeContainerCarriesTheSelectedNetwork(t *testing.T) {
	const scenario = "../../../../test/interop/scenarios/as112-origin-as-frr"
	network := interoplab.Network{IPv4: netip.MustParsePrefix("172.30.1.0/24")}
	peers, err := scenarioPeers("producer", scenario, "test", network, scenarioRendering{})
	if err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == "ze" })
	if index < 0 {
		t.Fatal("the scenario prepared no Ze container")
	}
	want := interoplab.EnvironmentVariable{Name: labNetworkVariable, Value: "172.30.1.0/24"}
	if !slices.Contains(peers[index].Environment, want) {
		t.Fatalf("Ze environment = %v, want %v in it", peers[index].Environment, want)
	}
}
