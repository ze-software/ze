package bgp

import (
	"net/netip"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// TestTeraplanePeerOwnsItsAddress checks that both Teraplane scenarios start
// the peer, and that its lab address leaves eth0 before the daemon starts.
// PREVENTS: the container's kernel resetting Ze's TCP connection to an address
// Teraplane answers on.
func TestTeraplanePeerOwnsItsAddress(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve checkout: %v", err)
	}
	producer := filepath.Join(root, "test", "interop")
	network := interoplab.Network{Name: "test", IPv4: netip.MustParsePrefix("172.30.0.0/24"), IPv6: netip.MustParsePrefix("fd00:1e::/64")}
	for _, scenario := range []string{scenarioEBGPTeraplane, scenarioIPv6EBGPTeraplane} {
		peers, err := scenarioPeers(producer, filepath.Join(producer, "scenarios", scenario), "test", network, scenarioRendering{})
		if err != nil {
			t.Fatalf("%s: %v", scenario, err)
		}
		index := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerTeraplane })
		if index < 0 {
			t.Fatalf("%s starts no Teraplane container", scenario)
		}
		peer := peers[index]
		if peer.Host != teraplaneHostNumber || peer.Prestart != teraplanePrestart {
			t.Errorf("%s: host %d prestart %q, want host %d and the address flushed", scenario, peer.Host, peer.Prestart, teraplaneHostNumber)
		}
		if !slices.Contains(peer.Capabilities, "NET_RAW") {
			t.Errorf("%s: capabilities %v lack NET_RAW, which reading frames from eth0 needs", scenario, peer.Capabilities)
		}
	}
}
