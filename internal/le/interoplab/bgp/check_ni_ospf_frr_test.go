// Design: docs/architecture/testing/interop.md -- unit proofs for ni-ospf-frr checker and peer preparation.
// Related: check_ni_ospf_frr.go -- the predicates judged here.
// Related: prepare_ni_ospf_frr.go -- the FRR VRF prestart judged here.
package bgp

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// niOSPFFRRCheckerBranches drives every predicate and the FRR VRF peer
// preparation of ni-ospf-frr with valid and invalid inputs.
//
// VALIDATES: prepareNIOSPFFRRPeers creates VRF `red` (table 1001), enslaves
// `eth0`, and configures passive `dum0` on the FRR peer alone; every verdict
// helper accepts the expected dual-stack OSPFv2/OSPFv3 VRF state and refuses
// wrong state, wrong family, missing LSAs, wrong table/table-id/version, or
// main-table route leaks.
// PREVENTS: a green interop run when OSPFv2 or OSPFv3 fails to converge, when
// routes carry the wrong table-id or OSPF version, or when VRF routes leak
// into main.
// MUTATION: drop the TableID check in requireZeNIOSPFRIBHasFRRPrefixes or the
// version check separating OSPFv2 and OSPFv3 routes.
func niOSPFFRRCheckerBranches(t *testing.T) {
	t.Run("peer preparation", func(t *testing.T) {
		peers := []interoplab.PeerConfig{
			{Name: "ze"},
			{Name: peerFRR, Prestart: "existing\n"},
		}
		prepared, err := prepareNIOSPFFRRPeers(peers, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if prepared[0].Prestart != "" {
			t.Fatalf("ze peer gained unexpected Prestart: %q", prepared[0].Prestart)
		}
		frrPrestart := prepared[1].Prestart
		for _, want := range []string{
			"existing\n",
			"ip link add red type vrf table 1001",
			"ip link set dev eth0 master red",
			"ip link set dev dum0 master red",
			niOSPFFRRPrefixV4,
			niOSPFFRRPrefixV6,
		} {
			if !strings.Contains(frrPrestart, want) {
				t.Errorf("FRR Prestart %q lacks %q", frrPrestart, want)
			}
		}
		if _, err := prepareNIOSPFFRRPeers([]interoplab.PeerConfig{{Name: "ze"}}, t.TempDir()); err == nil {
			t.Fatal("prepareNIOSPFFRRPeers accepted a peer list with no frr peer")
		}
	})

	const (
		zeRID          = "172.30.0.2"
		frrRID         = "172.30.0.3"
		frrNeighGood   = "172.30.0.2        1 Full/DROther    18.123s 172.30.0.2      eth0:172.30.0.3\n"
		frrV6NeighGood = "172.30.0.2        1   Full/PointToPoint 00:00:18 eth0\n"
		zeV4NeighGood  = `[{"router-id":"172.30.0.3","interface":"eth0","state":"full"}]`
		zeV6NeighGood  = `[{"address-family":"ipv6-unicast","instance-id":0,"router-id":"172.30.0.3","interface":"eth0","state":"full"}]`
		frrDBGood      = "Link ID         ADV Router\n172.30.0.2      172.30.0.2\n198.51.100.0    172.30.0.2\n"
		zeV4DBGood     = `{"areas":[{"area":[0,0,0,0],"lsas":[{"type":"router","link-state-id":"172.30.0.3","advertising-router":"172.30.0.3"}]}],"as-external":[{"type":"as-external","link-state-id":"198.51.100.0","advertising-router":"172.30.0.2"}]}`
		zeV6DBGood     = `[{"address-family":"ipv6-unicast","instance-id":0,"lsas":[{"ls-type":"router","link-state-id":"0.0.0.0","advertising-router":"172.30.0.3"}]}]`
		zeRIBGood      = `{"routes":[{"prefix":"203.0.113.1/32","table":"red","attributes":{"version":2,"table-id":1001}},{"prefix":"2001:db8:113::1/128","table":"red","attributes":{"version":3,"table-id":1001}}]}`
	)

	judgeAggregateCases(t, []aggregateVerdictCase{
		{"FRR OSPFv2 neighbor Full on eth0", requireFRRNIOSPFNeighborFull(frrNeighGood, zeRID), true},
		{"FRR OSPFv3 neighbor Full on eth0", requireFRRNIOSPFNeighborFull(frrV6NeighGood, zeRID), true},
		{"FRR neighbor Init", requireFRRNIOSPFNeighborFull(strings.Replace(frrNeighGood, "Full", "Init", 1), zeRID), false},
		{"FRR neighbor wrong router-id", requireFRRNIOSPFNeighborFull(frrNeighGood, "172.30.0.9"), false},
		{"FRR neighbor wrong interface", requireFRRNIOSPFNeighborFull(strings.Replace(frrNeighGood, "eth0", "eth1", 1), zeRID), false},

		{"Ze OSPFv2 neighbor Full", requireZeNIOSPFNeighborFull(zeV4NeighGood, frrRID), true},
		{"Ze OSPFv2 neighbor wrong router-id", requireZeNIOSPFNeighborFull(zeV4NeighGood, "172.30.0.9"), false},
		{"Ze OSPFv2 neighbor not full", requireZeNIOSPFNeighborFull(strings.Replace(zeV4NeighGood, `"full"`, `"init"`, 1), frrRID), false},
		{"Ze OSPFv2 neighbor invalid JSON", requireZeNIOSPFNeighborFull("not json", frrRID), false},

		{"Ze OSPFv3 neighbor Full", requireZeNIOSPFv3NeighborFull(zeV6NeighGood, frrRID), true},
		{"Ze OSPFv3 neighbor wrong AF", requireZeNIOSPFv3NeighborFull(strings.Replace(zeV6NeighGood, "ipv6-unicast", "ipv4-unicast", 1), frrRID), false},
		{"Ze OSPFv3 neighbor not full", requireZeNIOSPFv3NeighborFull(strings.Replace(zeV6NeighGood, `"full"`, `"exstart"`, 1), frrRID), false},
		{"Ze OSPFv3 neighbor invalid JSON", requireZeNIOSPFv3NeighborFull("{", frrRID), false},

		{"FRR OSPFv2 database has Ze router and external", requireFRRNIOSPFDatabaseHasZe(frrDBGood, zeRID), true},
		{"FRR OSPFv2 database lacks Ze router-id", requireFRRNIOSPFDatabaseHasZe("198.51.100.0 172.30.0.9", zeRID), false},
		{"FRR OSPFv2 database lacks external LSA", requireFRRNIOSPFDatabaseHasZe("172.30.0.2 172.30.0.2", zeRID), false},

		{"Ze OSPFv2 database has FRR router and Ze external", requireZeNIOSPFDatabaseHasFRR(zeV4DBGood, frrRID), true},
		{"Ze OSPFv2 database lacks FRR router", requireZeNIOSPFDatabaseHasFRR(`{"areas":[],"as-external":[{"type":"as-external","link-state-id":"198.51.100.0"}]}`, frrRID), false},
		{"Ze OSPFv2 database lacks Ze external", requireZeNIOSPFDatabaseHasFRR(`{"areas":[{"area":[0,0,0,0],"lsas":[{"type":"router","advertising-router":"172.30.0.3"}]}],"as-external":[]}`, frrRID), false},
		{"Ze OSPFv2 database invalid JSON", requireZeNIOSPFDatabaseHasFRR("[", frrRID), false},

		{"Ze OSPFv3 database has FRR router", requireZeNIOSPFv3DatabaseHasFRR(zeV6DBGood, frrRID), true},
		{"Ze OSPFv3 database lacks FRR router", requireZeNIOSPFv3DatabaseHasFRR(`[{"address-family":"ipv6-unicast","lsas":[{"ls-type":"router","advertising-router":"172.30.0.2"}]}]`, frrRID), false},
		{"Ze OSPFv3 database invalid JSON", requireZeNIOSPFv3DatabaseHasFRR("{", frrRID), false},

		{"Ze RIB has both prefixes in red/1001", requireZeNIOSPFRIBHasFRRPrefixes(zeRIBGood), true},
		{"Ze RIB wrong table name", requireZeNIOSPFRIBHasFRRPrefixes(strings.Replace(zeRIBGood, `"red"`, `"default"`, 1)), false},
		{"Ze RIB wrong table-id", requireZeNIOSPFRIBHasFRRPrefixes(strings.Replace(zeRIBGood, `1001`, `1002`, 1)), false},
		{"Ze RIB missing table-id", requireZeNIOSPFRIBHasFRRPrefixes(`{"routes":[{"prefix":"203.0.113.1/32","table":"red","attributes":{"version":2}}]}`), false},
		{"Ze RIB wrong version for IPv6", requireZeNIOSPFRIBHasFRRPrefixes(strings.Replace(zeRIBGood, `"version":3`, `"version":2`, 1)), false},
		{"Ze RIB missing IPv6 prefix", requireZeNIOSPFRIBHasFRRPrefixes(`{"routes":[{"prefix":"203.0.113.1/32","table":"red","attributes":{"version":2,"table-id":1001}}]}`), false},
		{"Ze RIB missing IPv4 prefix", requireZeNIOSPFRIBHasFRRPrefixes(`{"routes":[{"prefix":"2001:db8:113::1/128","table":"red","attributes":{"version":3,"table-id":1001}}]}`), false},

		{"main table empty IPv4", requireNIOSPFMainExcludes("", niOSPFFRRHostV4), true},
		{"main table empty IPv6", requireNIOSPFMainExcludes("", niOSPFFRRHostV6), true},
		{"main table clean", requireNIOSPFMainExcludes("172.30.0.0/24 dev eth0", niOSPFFRRHostV4), true},
		{"main table leaked IPv4", requireNIOSPFMainExcludes("203.0.113.1 via 172.30.0.3 dev eth0 proto 250", niOSPFFRRHostV4), false},
		{"main table leaked IPv6", requireNIOSPFMainExcludes("2001:db8:113::1 via fe80::1 dev eth0 proto 250", niOSPFFRRHostV6), false},
	})
}
