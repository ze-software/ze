package bgp

import (
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: every pure FRR verdict used by the five drain interop checkers
// accepts the exact FRR output shape for the expected protocol state and fails
// closed on opposite, partial, or malformed answers.
// PREVENTS: silent vacuous passes in BGP GSHUT, OSPFv2/OSPFv3 drain, OSPF GR
// restart helper, and IS-IS overload/narrow-leak drain interop checks.
func TestDrainCheckerPredicates(t *testing.T) {
	t.Parallel()

	t.Run("bgp-graceful-shutdown-drain-frr", func(t *testing.T) {
		t.Parallel()
		const (
			zePeer  = "172.30.0.2"
			altPeer = "172.30.0.15"
		)
		pre := `{"prefix":"10.90.0.0/24","paths":[` +
			`{"valid":true,"locPrf":200,"bestpath":{"overall":true},"peer":{"peerId":"172.30.0.2"}},` +
			`{"valid":true,"locPrf":100,"bestpath":{"overall":false},"peer":{"peerId":"172.30.0.15"}}` +
			`]}`
		if err := bgpDrainPreStateVerdict(pre, zePeer, altPeer); err != nil {
			t.Fatalf("valid pre-drain BGP state rejected: %v", err)
		}
		if err := bgpDrainSwitchedBestPathVerdict(pre, zePeer, altPeer); err == nil {
			t.Fatal("pre-drain state passed as switched best path")
		}

		drained := `{"prefix":"10.90.0.0/24","paths":[` +
			`{"valid":true,"locPrf":0,"bestpath":{"overall":false},"community":{"string":"graceful-shutdown","list":["gracefulShutdown"]},"peer":{"peerId":"172.30.0.2"}},` +
			`{"valid":true,"locPrf":100,"bestpath":{"overall":true},"peer":{"peerId":"172.30.0.15"}}` +
			`]}`
		if err := bgpDrainSwitchedBestPathVerdict(drained, zePeer, altPeer); err != nil {
			t.Fatalf("valid drained BGP state rejected: %v", err)
		}
		if err := bgpDrainPreStateVerdict(drained, zePeer, altPeer); err == nil {
			t.Fatal("drained state passed pre-drain check")
		}
		noCommunity := strings.Replace(drained, `"community":{"string":"graceful-shutdown","list":["gracefulShutdown"]},`, "", 1)
		if err := bgpDrainSwitchedBestPathVerdict(noCommunity, zePeer, altPeer); err == nil {
			t.Fatal("path without GRACEFUL_SHUTDOWN passed switched check")
		}
		zeStillBest := strings.Replace(drained, `"bestpath":{"overall":false}`, `"bestpath":{"overall":true}`, 1)
		if err := bgpDrainSwitchedBestPathVerdict(zeStillBest, zePeer, altPeer); err == nil {
			t.Fatal("Ze still best passed switched check")
		}

		if err := frrNeighborEstablishedNoDropsVerdict(`{"172.30.0.2":{"bgpState":"Established","connectionsDropped":0}}`, zePeer); err != nil {
			t.Fatalf("Established neighbor with 0 drops rejected: %v", err)
		}
		if err := frrNeighborEstablishedNoDropsVerdict(`{"172.30.0.2":{"bgpState":"Established","connectionsDropped":1}}`, zePeer); err == nil {
			t.Fatal("neighbor with 1 drop passed no-drops check")
		}
		if err := frrNeighborEstablishedNoDropsVerdict(`{"172.30.0.2":{"bgpState":"Idle","connectionsDropped":0}}`, zePeer); err == nil {
			t.Fatal("Idle neighbor passed Established check")
		}
	})

	t.Run("ospf-drain-on-shutdown-frr", func(t *testing.T) {
		t.Parallel()
		routerLSA := "  LS Type: router-LSA\n" +
			"  Advertising Router: 10.255.0.2\n" +
			"    Link connected to: another Router (point-to-point)\n" +
			"     TOS 0 Metric: 65535\n" +
			"    Link connected to: a Stub Network\n" +
			"     TOS 0 Metric: 65535\n"
		if err := ospfv2RouterLSAMetricsVerdict(routerLSA, drainOSPFMaxLinkMetric); err != nil {
			t.Fatalf("valid drained OSPFv2 Router-LSA rejected: %v", err)
		}
		stubNotRaised := strings.Replace(routerLSA, "a Stub Network\n     TOS 0 Metric: 65535", "a Stub Network\n     TOS 0 Metric: 10", 1)
		if err := ospfv2RouterLSAMetricsVerdict(stubNotRaised, drainOSPFMaxLinkMetric); err == nil {
			t.Fatal("OSPFv2 Router-LSA with unraised stub link passed")
		}
		if err := ospfv2RouterLSAMetricsVerdict("", drainOSPFMaxLinkMetric); err == nil {
			t.Fatal("empty OSPFv2 Router-LSA output passed")
		}

		ospfRoutes := "N E1 10.91.1.0/24           [8388617] tag: 100\n" +
			"N E2 10.91.2.0/24           [10/16777214] tag: 0\n"
		if err := ospfRouteTypesVerdict(ospfRoutes); err != nil {
			t.Fatalf("valid E1/E2 OSPF routes rejected: %v", err)
		}
		if err := ospfRouteTypesVerdict("N E2 10.91.2.0/24 [10/16777214]\n"); err == nil {
			t.Fatal("OSPF route table missing E1 passed")
		}
	})

	t.Run("ospfv3-drain-on-shutdown-frr", func(t *testing.T) {
		t.Parallel()
		routerV3 := "Age: 5\nType: Router\nAdvertising Router: 10.255.0.2\n" +
			"  Type: Point-To-Point Metric: 65535\n"
		if err := ospfv3RouterLSAMetricsVerdict(routerV3, drainOSPFMaxLinkMetric); err != nil {
			t.Fatalf("valid drained OSPFv3 Router-LSA rejected: %v", err)
		}
		if err := ospfv3RouterLSAMetricsVerdict(strings.Replace(routerV3, "65535", "10", 1), drainOSPFMaxLinkMetric); err == nil {
			t.Fatal("OSPFv3 Router-LSA at metric 10 passed drained check")
		}

		intraV3 := "Age: 5\nType: Intra-Prefix\nAdvertising Router: 10.255.0.2\n" +
			"Reference: Router Id: 0.0.0.0 Adv: 10.255.0.2\n" +
			"  Prefix: fd00:1e::/64\n  Prefix Options: --|--|--|--|-- Metric: 65535\n"
		if err := ospfv3IntraPrefixMetricsVerdict(intraV3); err != nil {
			t.Fatalf("valid drained OSPFv3 Intra-Area-Prefix-LSA rejected: %v", err)
		}
		if err := ospfv3IntraPrefixMetricsVerdict(strings.Replace(intraV3, "65535", "10", 1)); err == nil {
			t.Fatal("OSPFv3 Intra-Area-Prefix-LSA at metric 10 passed drained check")
		}
		netRef := strings.Replace(intraV3, "Reference: Router", "Reference: Network", 1)
		if err := ospfv3IntraPrefixMetricsVerdict(netRef); err == nil {
			t.Fatal("Network-referencing Intra-Area-Prefix-LSA passed Router-referencing check")
		}

		extV3 := "Age: 5\nType: AS-External\nAdvertising Router: 10.255.0.2\n" +
			"Bits: ---\nMetric: 8388607\nPrefix: 2001:db8:9201::/48\n" +
			"Age: 5\nType: AS-External\nAdvertising Router: 10.255.0.2\n" +
			"Bits: E--\nMetric: 16777214\nPrefix: 2001:db8:9202::/48\n"
		wants := []ospfv3ExternalWant{
			{prefix: drainOSPFv3PrefixE1, metric: drainOSPFExternalType1Cost, type2: false},
			{prefix: drainOSPFv3PrefixE2, metric: drainOSPFExternalType2Cost, type2: true},
		}
		if err := ospfv3ExternalLSAsVerdict(extV3, wants); err != nil {
			t.Fatalf("valid drained OSPFv3 AS-External-LSAs rejected: %v", err)
		}
		wrongType := strings.Replace(extV3, "Bits: ---", "Bits: E--", 1)
		if err := ospfv3ExternalLSAsVerdict(wrongType, wants); err == nil {
			t.Fatal("OSPFv3 external with wrong E-bit passed")
		}
	})

	t.Run("ospf-graceful-restart-on-restart-frr", func(t *testing.T) {
		t.Parallel()
		pre := `{"helperSupport":"Enabled","strictLsaChecking":"Enabled","supportedGracePeriod":1800}`
		if err := ospfGRHelperPreRestartVerdict(pre); err != nil {
			t.Fatalf("valid pre-restart GR helper JSON rejected: %v", err)
		}
		if err := ospfGRHelperActiveVerdict(pre); err == nil {
			t.Fatal("pre-restart GR helper JSON passed active helper check")
		}

		active := `{"helperSupport":"Enabled","activeRestarters":{"10.255.0.2":{"restartingRouterId":"10.255.0.2","restartReason":"Software Restart","gracePeriod":120}}}`
		if err := ospfGRHelperActiveVerdict(active); err != nil {
			t.Fatalf("valid active GR helper JSON rejected: %v", err)
		}
		if err := ospfGRHelperPreRestartVerdict(active); err == nil {
			t.Fatal("active GR helper JSON passed pre-restart check")
		}
		if err := ospfGRHelperActiveVerdict("not-json"); err == nil {
			t.Fatal("non-JSON passed active GR helper check")
		}
	})

	t.Run("isis-drain-on-shutdown-frr", func(t *testing.T) {
		t.Parallel()
		db := "Area ZE:\n" +
			"IS-IS Level-2 link-state database:\n" +
			"LSP ID                 PduLen SeqNumber   Chksum Holdtime ATT/P/OL\n" +
			"ze-drain.00-00            150 0x00000005  0x1234     1180 0/0/1\n" +
			"  Extended IP Reachability: 10.95.0.2/32 (Metric: 2130706432)\n" +
			"  Extended IP Reachability: 10.95.2.0/24 (Metric: 2130706432)\n" +
			"  IPv6 Reachability: 2001:db8:9502::/48 (Metric: 2130706432)\n" +
			"  IP Reachability: 10.95.1.0/24 (Metric: 63)\n"
		wants := []isisPrefixExpectation{
			{kind: isisReachWideV4, prefix: drainISISLoopbackPrefix, metric: drainISISWidePrefixCost},
			{kind: isisReachWideV4, prefix: drainISISWideV4Prefix, metric: drainISISWidePrefixCost},
			{kind: isisReachWideV6, prefix: drainISISWideV6Prefix, metric: drainISISWidePrefixCost},
			{kind: isisReachNarrowV4, prefix: drainISISNarrowPrefix, metric: drainISISNarrowPrefixCost},
		}
		if err := isisLSPDatabaseVerdict(db, true, wants); err != nil {
			t.Fatalf("valid drained IS-IS L2 LSP rejected: %v", err)
		}
		noOL := strings.Replace(db, "0/0/1", "0/0/0", 1)
		if err := isisLSPDatabaseVerdict(noOL, true, wants); err == nil {
			t.Fatal("IS-IS LSP with overload clear passed drained check")
		}
		wideNotNarrow := strings.Replace(db, "  IP Reachability: 10.95.1.0/24 (Metric: 63)", "  Extended IP Reachability: 10.95.1.0/24 (Metric: 63)", 1)
		if err := isisLSPDatabaseVerdict(wideNotNarrow, true, wants); err == nil {
			t.Fatal("TLV 135 entry passed as narrow TLV 128")
		}

		v6Route := `{"2001:db8:9502::/48":[{"prefix":"2001:db8:9502::/48","protocol":"isis","selected":true,"destSelected":true,"installed":true,"nexthops":[{"ip":"fe80::2","interfaceName":"eth0","active":true,"fib":true}]}]}`
		if err := requireIPv6RouteInstalledOnInterface(v6Route, drainISISWideV6Prefix, sourceISIS); err != nil {
			t.Fatalf("valid installed IS-IS IPv6 route rejected: %v", err)
		}
		globalHop := strings.Replace(v6Route, "fe80::2", "fd00:1e::2", 1)
		if err := requireIPv6RouteInstalledOnInterface(globalHop, drainISISWideV6Prefix, sourceISIS); err == nil {
			t.Fatal("non-link-local next hop passed IPv6 IGP route check")
		}
	})
}

// VALIDATES: both IPv6-carrying drain scenarios (ospfv3-drain-on-shutdown-frr
// and isis-drain-on-shutdown-frr) select a dual-stack IPv6 lab network.
// PREVENTS: Docker starting either scenario on an IPv4-only bridge.
func TestDrainIPv6ScenariosSelectIPv6Network(t *testing.T) {
	t.Parallel()
	for _, name := range []string{ospfv3DrainOnShutdownScenario, isisDrainOnShutdownScenario} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", name)
			got, err := needsIPv6(source)
			if err != nil {
				t.Fatal(err)
			}
			if !got {
				t.Fatalf("scenario %s requires IPv6 but needsIPv6 returned false", name)
			}
		})
	}
}
