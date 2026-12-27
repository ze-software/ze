// Design: docs/architecture/bgp/README.md -- VRF-only startup reactor loading and journaled instance reconciliation
// Related: loader_create.go -- CreateReactorFromTree, buildNamedInstancePopulations, createInstanceTreeReloadFunc

package bgpconfig

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestCreateReactorFromTreeLoadsVRFOnlyPeersAndReconciles verifies that a
// configuration with NO top-level `bgp` block and two named network instances
// (`red` and `blue`) sharing identical overlapping peer IPs (192.0.2.2) loads
// both instances and their peers into the single Reactor at startup, derives
// ConfiguredAutoLoad families from VRF peers, and supports journaled
// ReconcileInstanceWithJournal updates and rollback.
//
// VALIDATES: spec-vrf-4e-2 AC-1, AC-50 (VRF-only BGP startup and reload).
// PREVENTS: CreateReactorFromTree skipping network/instance/*/bgp blocks or
// Reactor failing to satisfy bgpInstanceReconciler.
func TestCreateReactorFromTreeLoadsVRFOnlyPeersAndReconciles(t *testing.T) {
	cfgText := `
interface {
	ethernet eth1 {
		unit 0 { ipv4 { address [ 192.0.2.1/24 ]; } }
	}
	ethernet eth2 {
		unit 0 { ipv4 { address [ 192.0.2.1/24 ]; } }
	}
}
network {
	instance red {
		table 1001;
		interface [ eth1 ];
		bgp {
			router-id 192.0.2.1;
			session { asn { local 65001; } }
			peer customer-red {
				connection {
					local { ip 192.0.2.1; }
					remote { ip 192.0.2.2; }
				}
				session {
					asn { remote 65010; }
					family { ipv4/unicast { prefix { maximum 1000; } } }
				}
				filter { import { final accept; } export { final accept; } }
			}
		}
	}
	instance blue {
		table 1002;
		interface [ eth2 ];
		bgp {
			router-id 192.0.2.1;
			session { asn { local 65002; } }
			peer customer-blue {
				connection {
					local { ip 192.0.2.1; }
					remote { ip 192.0.2.2; }
				}
				session {
					asn { remote 65020; }
					family { ipv4/unicast { prefix { maximum 1000; } } }
				}
				filter { import { final accept; } export { final accept; } }
			}
		}
	}
}
`
	tree := parseBGPConfigTree(t, cfgText)

	r, err := CreateReactorFromTree(tree, "", "", nil, nil, true)
	require.NoError(t, err)

	assert.Empty(t, r.PeersInInstance(""), "default instance must have no peers in VRF-only config")
	redPeers := r.PeersInInstance("red")
	bluePeers := r.PeersInInstance("blue")
	require.Len(t, redPeers, 1)
	require.Len(t, bluePeers, 1)
	assert.Equal(t, netip.MustParseAddr("192.0.2.2"), redPeers[0].Settings().Address)
	assert.Equal(t, uint32(65010), redPeers[0].Settings().PeerAS)
	assert.Equal(t, "red", redPeers[0].Settings().NetworkInstance)
	assert.Equal(t, netip.MustParseAddr("192.0.2.2"), bluePeers[0].Settings().Address)
	assert.Equal(t, uint32(65020), bluePeers[0].Settings().PeerAS)
	assert.Equal(t, "blue", bluePeers[0].Settings().NetworkInstance)

	// Auto-load families must include ipv4/unicast declared only in named VRFs.
	assert.Contains(t, r.ConfiguredAutoLoad(), "ipv4/unicast")

	// Journaled reconciliation adds a second peer in red and rolls back cleanly,
	// using the real ToPluginMap representation that plugin/server delivers.
	updatedRedTree := parseBGPConfigTree(t, `
bgp {
	router-id 192.0.2.1;
	session { asn { local 65001; } }
	peer customer-red {
		connection {
			local { ip 192.0.2.1; }
			remote { ip 192.0.2.2; }
		}
		session {
			asn { remote 65010; }
			family { ipv4/unicast { prefix { maximum 1000; } } }
		}
		filter { import { final accept; } export { final accept; } }
	}
	peer customer-red-2 {
		connection {
			local { ip 192.0.2.1; }
			remote { ip 192.0.2.3; }
		}
		session {
			asn { remote 65011; }
			family { ipv4/unicast { prefix { maximum 1000; } } }
		}
		filter { import { final accept; } export { final accept; } }
	}
}
`)
	updatedRedBGP := updatedRedTree.GetContainer("bgp").ToPluginMap()

	j := sdk.NewJournal()
	require.NoError(t, r.ReconcileInstanceWithJournal("red", 1001, "red", []string{"eth1"}, updatedRedBGP, j))
	assert.Len(t, r.PeersInInstance("red"), 2)
	assert.Len(t, r.PeersInInstance("blue"), 1, "reconciling red must not disturb blue")

	rollbackErrs := j.Rollback()
	require.Empty(t, rollbackErrs)
	assert.Len(t, r.PeersInInstance("red"), 1, "rollback must restore red to its original single peer")
	assert.Len(t, r.PeersInInstance("blue"), 1)
}
