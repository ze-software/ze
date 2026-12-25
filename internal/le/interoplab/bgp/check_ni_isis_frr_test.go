// Design: docs/architecture/testing/interop.md -- unit proofs for ni-isis-frr checker and peer preparation.
// Related: check_ni_isis_frr.go -- the predicates judged here.
// Related: prepare_ni_isis_frr.go -- the FRR VRF prestart judged here.
package bgp

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// niISISFRRCheckerBranches drives every predicate and the FRR VRF peer
// preparation of ni-isis-frr with valid and invalid inputs.
//
// VALIDATES: prepareNIISISFRRPeers creates VRF `red` (table 1001), enslaves
// `eth0`, and configures passive `dum0` on the FRR peer alone; every verdict
// helper accepts the expected dual-stack L1/L2 VRF state and refuses wrong
// state, missing levels, wrong table/table-id, or main-table route leaks.
// PREVENTS: a green interop run when one level or address family is missing,
// when routes carry the wrong table-id, or when VRF routes leak into main.
// MUTATION: drop the TableID check in requireZeNIISISRIBHasFRRPrefixes or the
// L2 check in requireZeNIISISDatabaseHasFRR.
func niISISFRRCheckerBranches(t *testing.T) {
	t.Run("peer preparation", func(t *testing.T) {
		peers := []interoplab.PeerConfig{
			{Name: "ze"},
			{Name: peerFRR, Prestart: "existing\n"},
		}
		prepared, err := prepareNIISISFRRPeers(peers, t.TempDir())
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
			niISISFRRPrefixV4,
			niISISFRRPrefixV6,
		} {
			if !strings.Contains(frrPrestart, want) {
				t.Errorf("FRR Prestart %q lacks %q", frrPrestart, want)
			}
		}
		if _, err := prepareNIISISFRRPeers([]interoplab.PeerConfig{{Name: "ze"}}, t.TempDir()); err == nil {
			t.Fatal("prepareNIISISFRRPeers accepted a peer list with no frr peer")
		}
	})

	const (
		frrNeighGood = "Area RED:\n  System Id           Interface   L  State        Holdtime SNPA\n  ze-ni-red           eth0        3  Up            27       0242.ac1e.0002\n"
		zeNeighGood  = `[{"system-id":"0000.0000.0002","interface":"eth0","level":"l1","state":"up"}]`
		zeDBGood     = `[{"lsp-id":"0000.0000.0001.00-00","level":"l1"},{"lsp-id":"0000.0000.0002.00-00","level":"l1"},{"lsp-id":"0000.0000.0002.00-00","level":"l2"}]`
		zeRIBGood    = `{"routes":[{"prefix":"203.0.113.1/32","table":"red","attributes":{"table-id":1001}},{"prefix":"2001:db8:113::1/128","table":"red","attributes":{"table-id":1001}}]}`
	)

	judgeAggregateCases(t, []aggregateVerdictCase{
		{"FRR neighbor Up on eth0", requireFRRNIISISNeighborUp(frrNeighGood), true},
		{"FRR neighbor Down", requireFRRNIISISNeighborUp(strings.Replace(frrNeighGood, "Up", "Init", 1)), false},
		{"FRR neighbor wrong interface", requireFRRNIISISNeighborUp(strings.Replace(frrNeighGood, "eth0", "eth1", 1)), false},

		{"Ze neighbor Up", requireZeNIISISNeighborUp(zeNeighGood), true},
		{"Ze neighbor wrong system-id", requireZeNIISISNeighborUp(strings.Replace(zeNeighGood, niISISFRRSystemID, "0000.0000.0009", 1)), false},
		{"Ze neighbor not up", requireZeNIISISNeighborUp(strings.Replace(zeNeighGood, `"up"`, `"initializing"`, 1)), false},
		{"Ze neighbor invalid JSON", requireZeNIISISNeighborUp("not json"), false},

		{"FRR database has Ze", requireFRRNIISISDatabaseHasZe("ze-ni-red.00-00  0x00000003"), true},
		{"FRR database lacks Ze", requireFRRNIISISDatabaseHasZe("frr-ni-red.00-00 0x00000002"), false},

		{"Ze database has FRR L1 and L2", requireZeNIISISDatabaseHasFRR(zeDBGood), true},
		{"Ze database lacks FRR L2", requireZeNIISISDatabaseHasFRR(`[{"lsp-id":"0000.0000.0002.00-00","level":"l1"}]`), false},
		{"Ze database lacks FRR L1", requireZeNIISISDatabaseHasFRR(`[{"lsp-id":"0000.0000.0002.00-00","level":"l2"}]`), false},
		{"Ze database invalid JSON", requireZeNIISISDatabaseHasFRR("{"), false},

		{"Ze RIB has both prefixes in red/1001", requireZeNIISISRIBHasFRRPrefixes(zeRIBGood), true},
		{"Ze RIB wrong table name", requireZeNIISISRIBHasFRRPrefixes(strings.Replace(zeRIBGood, `"red"`, `"default"`, 1)), false},
		{"Ze RIB wrong table-id", requireZeNIISISRIBHasFRRPrefixes(strings.Replace(zeRIBGood, `1001`, `1002`, 1)), false},
		{"Ze RIB missing table-id", requireZeNIISISRIBHasFRRPrefixes(`{"routes":[{"prefix":"203.0.113.1/32","table":"red","attributes":{}}]}`), false},
		{"Ze RIB missing IPv6 prefix", requireZeNIISISRIBHasFRRPrefixes(`{"routes":[{"prefix":"203.0.113.1/32","table":"red","attributes":{"table-id":1001}}]}`), false},
		{"Ze RIB missing IPv4 prefix", requireZeNIISISRIBHasFRRPrefixes(`{"routes":[{"prefix":"2001:db8:113::1/128","table":"red","attributes":{"table-id":1001}}]}`), false},

		{"main table empty", requireKernelMainExcludes("", niISISFRRHostV4), true},
		{"main table empty IPv6", requireKernelMainExcludes("", niISISFRRHostV6), true},
		{"main table clean", requireKernelMainExcludes("172.30.0.0/24 dev eth0", niISISFRRHostV4), true},
		{"main table leaked IPv4", requireKernelMainExcludes("203.0.113.1 via 172.30.0.3 dev eth0 proto 250", niISISFRRHostV4), false},
		{"main table leaked IPv6", requireKernelMainExcludes("2001:db8:113::1 via fe80::1 dev eth0 proto 250", niISISFRRHostV6), false},
	})
}
