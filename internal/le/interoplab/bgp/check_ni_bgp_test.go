// Design: docs/architecture/testing/interop.md -- unit proofs for ni-bgp-frr checker, links, and peer preparation.
// Related: check_ni_bgp.go -- the predicates judged here.
// Related: prepare_ni_bgp_frr.go -- the FRR VRF and Ze GR storage preparation judged here.
package bgp

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// niBGPFRRCheckerBranches drives every predicate, link declaration, and peer
// preparation branch of ni-bgp-frr with valid and invalid inputs.
//
// VALIDATES: linkDeclarations[ni-bgp-frr] builds two pure L2 VLAN links
// (eth1/eth2); prepareNIBGPFRRPeers configures FRR VRFs red (1001) and blue
// (1002) with overlapping 192.0.2.2/24 and 10.0.0.1/8 dummies plus Ze's
// writable /run/ze/ze.conf and ZE_LOG_BGP_GR=info; every verdict helper
// accepts expected dual-VRF BGP/MD5/BFD/RIB/kernel state and refuses wrong
// state, wrong remote-as, missing session restart count, cross-VRF route
// leakage, wrong next hop, or main-table route leaks.
// PREVENTS: a green interop run when either VRF fails to converge, when
// overlapping prefixes resolve to the wrong next hop, when cross-VRF routes
// leak, or when ZGR2 restart fails to establish a second session generation.
// MUTATION: drop the NextHop check in requireZeNIBGPRIBBest or the leakedPrefix
// check in requireFRRNIBGPTableIsolated.
func niBGPFRRCheckerBranches(t *testing.T) {
	t.Run("peer preparation and links", func(t *testing.T) {
		peers := []interoplab.PeerConfig{
			{Name: "ze", Host: zeHostNumber},
			{Name: peerFRR, Host: frrHostNumber, Prestart: "existing\n"},
		}
		links := linkDeclarations[niBGPFRRScenario]
		if err := interoplab.ValidateLinks(niBGPFRRScenario, links, peers); err != nil {
			t.Fatalf("ValidateLinks(%s): %v", niBGPFRRScenario, err)
		}
		prepared, err := prepareNIBGPFRRPeers(peers, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		frrPrestart := prepared[1].Prestart
		for _, want := range []string{
			"existing\n",
			"ip link add red type vrf table 1001",
			"ip link set dev eth1 master red",
			"ip -4 address add 192.0.2.2/24 dev eth1",
			"ip link set dev dumred master red",
			"ip link add blue type vrf table 1002",
			"ip link set dev eth2 master blue",
			"ip -4 address add 192.0.2.2/24 dev eth2",
			"ip link set dev dumblue master blue",
		} {
			if !strings.Contains(frrPrestart, want) {
				t.Errorf("FRR Prestart %q lacks %q", frrPrestart, want)
			}
		}
		zePeer := prepared[0]
		if !strings.Contains(zePeer.Prestart, "cp "+zeMountedConfig+" "+niBGPZeRuntimeConf) {
			t.Errorf("Ze Prestart %q lacks config copy", zePeer.Prestart)
		}
		if !slices.Equal(zePeer.Command, []string{"start", niBGPZeRuntimeConf}) {
			t.Errorf("Ze Command = %v, want [start %s]", zePeer.Command, niBGPZeRuntimeConf)
		}
		hasGRLog := slices.ContainsFunc(zePeer.Environment, func(v interoplab.EnvironmentVariable) bool {
			return v.Name == "ZE_LOG_BGP_GR" && v.Value == "info"
		})
		if !hasGRLog {
			t.Errorf("Ze Environment %v lacks ZE_LOG_BGP_GR=info", zePeer.Environment)
		}
		if _, err := prepareNIBGPFRRPeers([]interoplab.PeerConfig{{Name: "ze"}}, t.TempDir()); err == nil {
			t.Fatal("prepareNIBGPFRRPeers accepted a peer list with no frr peer")
		}
		if _, err := prepareNIBGPFRRPeers([]interoplab.PeerConfig{{Name: peerFRR}}, t.TempDir()); err == nil {
			t.Fatal("prepareNIBGPFRRPeers accepted a peer list with no ze peer")
		}
	})

	const (
		frrRedGood    = `{"192.0.2.1":{"bgpState":"Established","remoteAs":65001,"connectionsEstablished":2,"neighborCapabilities":{"gracefulRestart":"advertisedAndReceived"}}}`
		zeRedPeerGood = `[{"name":"customer-red","address":"192.0.2.2","remote-as":65010,"state":"established","connections-established":1}]`
		zeBFDGood     = `[{"peer":"192.0.2.2","network-instance":"red","state":"up"},{"peer":"192.0.2.2","network-instance":"blue","state":"up"}]`
		frrBFDGood    = `[{"vrf":"red","peer":"192.0.2.1","status":"up"},{"vrf":"blue","peer":"192.0.2.1","status":"up"}]`
		frrTableGood  = `{"routes":{"198.51.100.0/24":[]}}`
		zeRIBRedGood  = `{"routes":[{"prefix":"10.0.0.0/8","next-hop":"192.0.2.10","table":"red","selected":true}]}`
	)

	judgeAggregateCases(t, []aggregateVerdictCase{
		{"FRR neighbor Established generation 2", requireFRRNIBGPNeighborEstablished(frrRedGood, 65001, 2), true},
		{"FRR neighbor wrong state", requireFRRNIBGPNeighborEstablished(strings.Replace(frrRedGood, "Established", "Active", 1), 65001, 1), false},
		{"FRR neighbor wrong remote AS", requireFRRNIBGPNeighborEstablished(frrRedGood, 65002, 1), false},
		{"FRR neighbor too few generations", requireFRRNIBGPNeighborEstablished(frrRedGood, 65001, 3), false},
		{"FRR neighbor GR not negotiated", requireFRRNIBGPNeighborEstablished(strings.Replace(frrRedGood, "advertisedAndReceived", "advertised", 1), 65001, 1), false},
		{"FRR neighbor missing key", requireFRRNIBGPNeighborEstablished(`{}`, 65001, 1), false},
		{"FRR neighbor invalid JSON", requireFRRNIBGPNeighborEstablished("{", 65001, 1), false},

		{"Ze peer Established", requireZeNIBGPPeerEstablished(zeRedPeerGood, niBGPRedPeerName, niBGPFRRIP, niBGPRedRemoteAS, 1), true},
		{"Ze peer wrong address", requireZeNIBGPPeerEstablished(zeRedPeerGood, niBGPRedPeerName, "192.0.2.9", niBGPRedRemoteAS, 1), false},
		{"Ze peer wrong remote AS", requireZeNIBGPPeerEstablished(zeRedPeerGood, niBGPRedPeerName, niBGPFRRIP, niBGPBlueRemoteAS, 1), false},
		{"Ze peer wrong state", requireZeNIBGPPeerEstablished(strings.Replace(zeRedPeerGood, "established", "idle", 1), niBGPRedPeerName, niBGPFRRIP, niBGPRedRemoteAS, 1), false},
		{"Ze peer too few generations", requireZeNIBGPPeerEstablished(zeRedPeerGood, niBGPRedPeerName, niBGPFRRIP, niBGPRedRemoteAS, 2), false},
		{"Ze peer missing name", requireZeNIBGPPeerEstablished(zeRedPeerGood, niBGPBluePeerName, niBGPFRRIP, niBGPBlueRemoteAS, 1), false},

		{"Ze BFD both VRFs Up", requireZeNIBGPBothBFDUp(zeBFDGood), true},
		{"Ze BFD missing blue", requireZeNIBGPBothBFDUp(`[{"peer":"192.0.2.2","network-instance":"red","state":"up"}]`), false},
		{"Ze BFD red down", requireZeNIBGPBothBFDUp(strings.Replace(zeBFDGood, `"up"`, `"down"`, 1)), false},
		{"Ze BFD invalid JSON", requireZeNIBGPBothBFDUp("["), false},

		{"FRR BFD both VRFs Up", requireFRRNIBGPBothBFDUp(frrBFDGood), true},
		{"FRR BFD missing red", requireFRRNIBGPBothBFDUp(`[{"vrf":"blue","peer":"192.0.2.1","status":"up"}]`), false},
		{"FRR BFD blue down", requireFRRNIBGPBothBFDUp(`[{"vrf":"red","peer":"192.0.2.1","status":"up"},{"vrf":"blue","peer":"192.0.2.1","status":"down"}]`), false},
		{"FRR BFD invalid JSON", requireFRRNIBGPBothBFDUp("{"), false},

		{"FRR table isolated", requireFRRNIBGPTableIsolated(frrTableGood, niBGPRedName, niBGPRedZePrefix, niBGPBlueZePrefix), true},
		{"FRR table missing expected", requireFRRNIBGPTableIsolated(`{"routes":{}}`, niBGPRedName, niBGPRedZePrefix, niBGPBlueZePrefix), false},
		{"FRR table leaked blue prefix", requireFRRNIBGPTableIsolated(`{"routes":{"198.51.100.0/24":[],"203.0.113.0/24":[]}}`, niBGPRedName, niBGPRedZePrefix, niBGPBlueZePrefix), false},
		{"FRR table invalid JSON", requireFRRNIBGPTableIsolated("{", niBGPRedName, niBGPRedZePrefix, niBGPBlueZePrefix), false},

		{"Ze RIB red 10.0.0.0/8 via 192.0.2.10", requireZeNIBGPRIBBest(zeRIBRedGood, niBGPRedName, niBGPRedNextHop), true},
		{"Ze RIB wrong next-hop", requireZeNIBGPRIBBest(zeRIBRedGood, niBGPRedName, niBGPBlueNextHop), false},
		{"Ze RIB wrong table", requireZeNIBGPRIBBest(strings.Replace(zeRIBRedGood, `"red"`, `"blue"`, 1), niBGPRedName, niBGPRedNextHop), false},
		{"Ze RIB not selected", requireZeNIBGPRIBBest(strings.Replace(zeRIBRedGood, `"selected":true`, `"selected":false`, 1), niBGPRedName, niBGPRedNextHop), false},
		{"Ze RIB invalid JSON", requireZeNIBGPRIBBest("{", niBGPRedName, niBGPRedNextHop), false},

		{"main table empty", requireNIBGPMainExcludes(""), true},
		{"main table clean", requireNIBGPMainExcludes("172.30.0.0/24 dev eth0"), true},
		{"main table leaked 10.0.0.0/8", requireNIBGPMainExcludes("10.0.0.0/8 via 192.0.2.10 dev eth1 proto 250"), false},
	})
	if niBGPGRMarkerPhrase != "GR restart marker applied" {
		t.Fatalf("niBGPGRMarkerPhrase = %q, want %q", niBGPGRMarkerPhrase, "GR restart marker applied")
	}
}
