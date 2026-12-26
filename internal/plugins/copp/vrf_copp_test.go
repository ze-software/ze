// Design: docs/architecture/traffic/cp-survival-2-copp-port179.md -- multi-VRF CoPP ConfigReads and ze_copp chain ordering
// Overview: config.go, translate.go -- per-VRF neighbor parsing and VRF chain translation

package copp

import (
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/networkinstance"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func peerTreeWithIP(ip string) *config.Tree {
	peer := config.NewTree()
	peer.GetOrCreateContainer("connection").GetOrCreateContainer("remote").Set("ip", ip)
	return peer
}

// TestCoppJudgesOneInstance proves multi-VRF CoPP registration, parsing,
// translation, config-time table building, reload removal, and default-only
// byte identity.
//
// VALIDATES: AC-37, AC-47 -- copp declares network/instance/*/bgp under
// ConfigReads (not ConfigRoots); ze_copp orders established -> trusted-* ->
// per-instance neighbor sets matching iifname <vrf> jumping to the single
// shared bgp-neighbor rate-limit chain -> unknown-source-drop-vrf matching
// iifkind "vrf" -> unchanged default-instance neighbor sets -> final
// unknown-source-drop; default-only configs emit a byte-identical ze_copp
// table with zero VRF sets or drop terms.
// PREVENTS: a neighbor in red bypassing CoPP on default or a default neighbor
// riding red's VRF device, auto-loading copp from network/instance/*/bgp, or
// altering ze_copp on routers with no named network instances.
func TestCoppJudgesOneInstance(t *testing.T) {
	t.Run("registration keeps network/instance/*/bgp in ConfigReads and out of ConfigRoots", func(t *testing.T) {
		reg := registry.Lookup("copp")
		if reg == nil {
			t.Fatal("copp registration not found")
		}
		if !slices.Contains(reg.ConfigReads, instanceBGPConfigRoot) {
			t.Fatalf("ConfigReads = %v, want %q present", reg.ConfigReads, instanceBGPConfigRoot)
		}
		if slices.Contains(reg.ConfigRoots, instanceBGPConfigRoot) {
			t.Fatalf("ConfigRoots = %v, must NOT contain %q (CoPP stays opt-in)", reg.ConfigRoots, instanceBGPConfigRoot)
		}
	})

	t.Run("multi-VRF chain ordering, shared limiter, and builder parity", func(t *testing.T) {
		tree := config.NewTree()
		cppBGP := tree.GetOrCreateContainer(configRoot).GetOrCreateContainer("bgp")
		cppBGP.Set("rate", "50/second")
		cppBGP.Set("burst", "10")
		cppBGP.Set("over-limit-policy", "drop")
		cppBGP.Set("trusted-source", "198.51.100.0/24")

		// Default instance neighbor: 192.0.2.2
		tree.GetOrCreateContainer(bgpConfigRoot).AddListEntry("peer", "def-peer", peerTreeWithIP("192.0.2.2"))

		// Named instance red: 192.0.2.10 + 2001:db8:1::10
		red := config.NewTree()
		red.Set("table", "1001")
		redBGP := red.GetOrCreateContainer(bgpConfigRoot)
		redBGP.AddListEntry("peer", "red-v4", peerTreeWithIP("192.0.2.10"))
		redBGP.AddListEntry("peer", "red-v6", peerTreeWithIP("2001:db8:1::10"))
		tree.GetOrCreateContainer(networkinstance.ConfigRoot).AddListEntry(networkinstance.InstanceListKey, "red", red)

		// Named instance blue: 192.0.2.20
		blue := config.NewTree()
		blue.Set("table", "1002")
		blue.GetOrCreateContainer(bgpConfigRoot).AddListEntry("peer", "blue-v4", peerTreeWithIP("192.0.2.20"))
		tree.GetOrCreateContainer(networkinstance.ConfigRoot).AddListEntry(networkinstance.InstanceListKey, "blue", blue)

		// Verify config-time table builder and live section parser produce identical tables.
		built, err := buildCoppTablesFromTree(tree)
		if err != nil {
			t.Fatalf("buildCoppTablesFromTree: %v", err)
		}
		if len(built) != 1 {
			t.Fatalf("buildCoppTablesFromTree returned %d tables, want 1", len(built))
		}
		table := built[0]
		if err := firewall.ValidateTables([]firewall.Table{table}); err != nil {
			t.Fatalf("ValidateTables(multi-VRF ze_copp): %v", err)
		}

		sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), []string{configRoot, bgpConfigRoot, instanceBGPConfigRoot, "policy"})
		if err != nil {
			t.Fatalf("BuildPluginConfigSections: %v", err)
		}
		var coppData string
		for _, s := range sections {
			if s.Root == configRoot {
				coppData = s.Data
			}
		}
		pol, found, err := parseCoppSections(sections, coppData)
		if err != nil || !found {
			t.Fatalf("parseCoppSections: found=%v err=%v", found, err)
		}
		if got := translatePolicy(pol); !reflect.DeepEqual(got, table) {
			t.Fatalf("translatePolicy(parseCoppSections) differs from buildCoppTablesFromTree:\ngot:  %+v\nwant: %+v", got, table)
		}

		// Verify exact term order in input chain:
		// established -> trusted-198.51.100.0-24 -> bgp-neighbor-blue-ipv4 ->
		// bgp-neighbor-red-ipv4 -> bgp-neighbor-red-ipv6 -> unknown-source-drop-vrf ->
		// bgp-neighbor-ipv4 -> unknown-source-drop.
		input := chainNamed(t, table, inputChainName)
		wantOrder := []string{
			establishedTermName,
			"trusted-198.51.100.0-24",
			"bgp-neighbor-blue-ipv4",
			"bgp-neighbor-red-ipv4",
			"bgp-neighbor-red-ipv6",
			unknownSourceDropVRF,
			neighborSetIPv4,
			unknownSourceDrop,
		}
		gotOrder := make([]string, len(input.Terms))
		for i, term := range input.Terms {
			gotOrder[i] = term.Name
		}
		if !reflect.DeepEqual(gotOrder, wantOrder) {
			t.Fatalf("input chain term order:\ngot:  %v\nwant: %v", gotOrder, wantOrder)
		}

		// Verify per-instance neighbor term matches iifname <vrf> and jumps to shared bgp-neighbor chain.
		redV4Term := input.Terms[3]
		wantRedMatches := []firewall.Match{
			matchTCP,
			firewall.MatchInputInterface{Name: "red"},
			firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 179, Hi: 179}}},
			firewall.MatchInSet{SetName: "bgp-neighbor-red-ipv4", MatchField: firewall.SetFieldSourceAddr},
		}
		if !reflect.DeepEqual(redV4Term.Matches, wantRedMatches) {
			t.Fatalf("red ipv4 term matches:\ngot:  %+v\nwant: %+v", redV4Term.Matches, wantRedMatches)
		}
		if !reflect.DeepEqual(redV4Term.Actions, []firewall.Action{firewall.Jump{Target: neighborChainName}}) {
			t.Fatalf("red ipv4 term actions = %+v, want Jump(%s)", redV4Term.Actions, neighborChainName)
		}

		// Verify VRF unknown-source drop matches tcp + iifkind "vrf" + protected ports -> counter + drop.
		vrfDrop := input.Terms[5]
		wantVRFDropMatches := []firewall.Match{
			matchTCP,
			firewall.MatchInputInterfaceKind{Kind: vrfDeviceKind},
			firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 179, Hi: 179}}},
		}
		if !reflect.DeepEqual(vrfDrop.Matches, wantVRFDropMatches) {
			t.Fatalf("unknown-source-drop-vrf matches:\ngot:  %+v\nwant: %+v", vrfDrop.Matches, wantVRFDropMatches)
		}
		if !reflect.DeepEqual(vrfDrop.Actions, []firewall.Action{firewall.Counter{}, firewall.Drop{}}) {
			t.Fatalf("unknown-source-drop-vrf actions = %+v, want Counter+Drop", vrfDrop.Actions)
		}

		// Verify single shared bgp-neighbor rate-limit chain serves all instances.
		if len(table.Chains) != 2 {
			t.Fatalf("chain count = %d, want 2 (input + shared bgp-neighbor)", len(table.Chains))
		}
		nbChain := chainNamed(t, table, neighborChainName)
		if len(nbChain.Terms) != 2 || nbChain.Terms[0].Name != rateLimitTermName || nbChain.Terms[1].Name != neighborAcceptName {
			t.Fatalf("shared bgp-neighbor chain terms = %+v, want [rate-limit neighbor-accept]", nbChain.Terms)
		}
	})

	t.Run("default-only table stays byte-identical and VRF removal restores it", func(t *testing.T) {
		coppJSON := `{"control-plane-protection":{"bgp":{"rate":"100/second","burst":"20"}}}`
		defBGP := `{"bgp":{"peer":{"def":{"connection":{"remote":{"ip":"192.0.2.2"}}}}}}`

		defOnlySections := []sdk.ConfigSection{
			{Root: configRoot, Data: coppJSON},
			{Root: bgpConfigRoot, Data: defBGP},
		}
		pol, found, err := parseCoppSections(defOnlySections, coppJSON)
		if err != nil || !found {
			t.Fatalf("parseCoppSections(default-only): found=%v err=%v", found, err)
		}
		wantDefault := translatePolicy(coppPolicy{
			ProtectedPorts: []uint16{179},
			Neighbors:      []netip.Prefix{netip.MustParsePrefix("192.0.2.2/32")},
			RateLimit: &coppRateLimit{
				Rate:       100,
				RateUnit:   "second",
				Dimension:  firewall.RateDimensionPackets,
				Burst:      20,
				OverPolicy: overPolicyDrop,
			},
		})
		gotDefault := translatePolicy(pol)
		if !reflect.DeepEqual(gotDefault, wantDefault) {
			t.Fatalf("default-only ze_copp differs from expected byte-identical table:\ngot:  %+v\nwant: %+v", gotDefault, wantDefault)
		}

		// A reload removing red's BGP block arrives as Data "{}".
		removedSections := []sdk.ConfigSection{
			{Root: configRoot, Data: coppJSON},
			{Root: bgpConfigRoot, Data: defBGP},
			{Root: instanceBGPConfigRoot, NetworkInstance: "red", Data: "{}"},
		}
		polAfterRemove, found, err := parseCoppSections(removedSections, coppJSON)
		if err != nil || !found {
			t.Fatalf("parseCoppSections(after red removed): found=%v err=%v", found, err)
		}
		if got := translatePolicy(polAfterRemove); !reflect.DeepEqual(got, wantDefault) {
			t.Fatalf("after removing red's bgp block, ze_copp did not return to default-only table:\ngot:  %+v\nwant: %+v", got, wantDefault)
		}
	})
}
