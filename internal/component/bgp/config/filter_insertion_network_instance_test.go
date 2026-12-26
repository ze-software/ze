package bgpconfig

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance/yang"
	"github.com/ze-software/ze/internal/test/yangtest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const vrfInsertionTestYANG = `module ze-test-vrf-inserter-conf {
    namespace "urn:ze:test:vrf-inserter";
    prefix tvi;
    import ze-bgp-conf { prefix bgp; }
    import ze-network-instance-conf { prefix network-instance; }
    grouping vrf-inserter {
        container vrf-insertion-test {
            leaf mode { type string; }
        }
    }
    augment "/bgp:bgp/bgp:peer" { uses vrf-inserter; }
    augment "/bgp:bgp/bgp:group" { uses vrf-inserter; }
    augment "/bgp:bgp/bgp:group/bgp:peer" { uses vrf-inserter; }
    augment "/network-instance:network/network-instance:instance/bgp:bgp/bgp:peer" { uses vrf-inserter; }
    augment "/network-instance:network/network-instance:instance/bgp:bgp/bgp:group" { uses vrf-inserter; }
    augment "/network-instance:network/network-instance:instance/bgp:bgp/bgp:group/bgp:peer" { uses vrf-inserter; }
}`

// TestFilterInsertionsPerVRFTreeAndAnyPeer verifies per-VRF FilterInsertions
// evaluation over overlapping peer 192.0.2.2 in default, red, and blue:
//   - scope any-peer is evaluated strictly within each VRF's bgpTree so a peer
//     in red never triggers an insertion in default or blue, and vice versa;
//   - an external endpoint pinned to red only inserts into red's bgpTree;
//   - an external endpoint pinned to default only inserts into default's bgpTree;
//   - an unpinned external endpoint inserts into every VRF whose peer satisfies
//     the condition.
//
// VALIDATES: spec-vrf-4e-1-bgp-vrf-foundation AC-4, AC-5 (per-VRF bgpTree
// FilterInsertions, anyPeerHolds isolation, pinned external endpoint scoping).
// PREVENTS: cross-VRF leakage of scope any-peer triggers or VRF-pinned external
// filter insertions into default or sibling VRFs.
func TestFilterInsertionsPerVRFTreeAndAnyPeer(t *testing.T) {
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })

	compiled, restoreYANG := yangtest.UsePluginModule(t, "ze-test-vrf-inserter-conf.yang", vrfInsertionTestYANG)
	t.Cleanup(restoreYANG)

	condPath := []string{"vrf-insertion-test", "mode"}
	require.NoError(t, registry.Register(registry.Registration{
		YANG:        compiled,
		Name:        "fake-vrf-inserter",
		Description: "test compiled plugin declaring per-VRF any-peer filter insertions",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		Filters: []rpc.FilterDecl{
			{Name: "from-red-trigger", Direction: rpc.FilterExport},
			{Name: "from-def-trigger", Direction: rpc.FilterExport},
		},
		FilterInsertions: []rpc.FilterInsertion{
			{
				Filter:    "fake-vrf-inserter:from-red-trigger",
				Direction: rpc.FilterExport,
				Scope:     rpc.FilterScopeAnyPeer,
				Priority:  10,
				Config:    condPath,
				Values:    []string{"red-only"},
			},
			{
				Filter:    "fake-vrf-inserter:from-def-trigger",
				Direction: rpc.FilterExport,
				Scope:     rpc.FilterScopeAnyPeer,
				Priority:  15,
				Config:    condPath,
				Values:    []string{"default-only"},
			},
		},
	}))

	restoreLoaded := registry.SetRuntimeLoadedPlugins(func() []string {
		return []string{"fake-vrf-inserter", "ext-red", "ext-default", "ext-all"}
	})
	t.Cleanup(restoreLoaded)

	restoreRuntime := registry.SetRuntimeFilterInsertions(func() []registry.ProcessFilterInsertions {
		return []registry.ProcessFilterInsertions{
			{
				Process:         "ext-red",
				NetworkInstance: "red",
				Insertions: []rpc.FilterInsertion{{
					Filter:    "ext-red:vrf-only",
					Direction: rpc.FilterImport,
					Priority:  20,
					Config:    condPath,
					Values:    []string{"shared"},
				}},
			},
			{
				Process:         "ext-default",
				NetworkInstance: "default",
				Insertions: []rpc.FilterInsertion{{
					Filter:    "ext-default:def-only",
					Direction: rpc.FilterImport,
					Priority:  25,
					Config:    condPath,
					Values:    []string{"shared"},
				}},
			},
			{
				Process:         "ext-all",
				NetworkInstance: "",
				Insertions: []rpc.FilterInsertion{{
					Filter:    "ext-all:every-vrf",
					Direction: rpc.FilterImport,
					Priority:  30,
					Config:    condPath,
					Values:    []string{"shared"},
				}},
			},
		}
	})
	t.Cleanup(restoreRuntime)

	const cfgText = `
bgp {
	router-id 10.0.0.1;
	session { asn { local 65001; } }
	peer ce-overlap {
		connection { remote { ip 192.0.2.2; } local { ip 192.0.2.1; } }
		session { asn { remote 65100; } }
		vrf-insertion-test { mode shared; }
	}
	peer def-source {
		connection { remote { ip 192.0.2.10; } local { ip 192.0.2.1; } }
		session { asn { remote 65101; } }
		vrf-insertion-test { mode default-only; }
	}
}
network {
	instance red {
		table 1000;
		bgp {
			router-id 10.0.1.1;
			session { asn { local 65001; } }
			peer ce-overlap {
				connection { remote { ip 192.0.2.2; } local { ip 192.0.2.1; } }
				session { asn { remote 65200; } }
				vrf-insertion-test { mode shared; }
			}
			peer red-source {
				connection { remote { ip 192.0.2.20; } local { ip 192.0.2.1; } }
				session { asn { remote 65201; } }
				vrf-insertion-test { mode red-only; }
			}
		}
	}
	instance blue {
		table 1001;
		bgp {
			router-id 10.0.2.1;
			session { asn { local 65001; } }
			peer ce-overlap {
				connection { remote { ip 192.0.2.2; } local { ip 192.0.2.1; } }
				session { asn { remote 65300; } }
				vrf-insertion-test { mode shared; }
			}
		}
	}
}
`

	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(cfgText)
	require.NoError(t, err)

	byInst, err := PeersByInstanceFromConfigTree(tree)
	require.NoError(t, err)
	require.Contains(t, byInst, "")
	require.Contains(t, byInst, "red")
	require.Contains(t, byInst, "blue")

	findPeer := func(inst, name string) *reactor.PeerSettings {
		for _, ps := range byInst[inst] {
			if ps.Name == name {
				return ps
			}
		}
		t.Fatalf("peer %q not found in instance %q", name, inst)
		return nil
	}

	defOverlap := findPeer("", "ce-overlap")
	redOverlap := findPeer("red", "ce-overlap")
	blueOverlap := findPeer("blue", "ce-overlap")

	// All three VRFs carry overlapping remote IP 192.0.2.2 independently.
	assert.Equal(t, "192.0.2.2", defOverlap.Address.String())
	assert.Equal(t, "192.0.2.2", redOverlap.Address.String())
	assert.Equal(t, "192.0.2.2", blueOverlap.Address.String())

	// anyPeerHolds isolation:
	// - default sees default-only trigger, never red-only trigger
	// - red sees red-only trigger, never default-only trigger
	// - blue sees neither any-peer trigger
	defExport := refNames(defOverlap.ExportPolicy.Filters())
	redExport := refNames(redOverlap.ExportPolicy.Filters())
	blueExport := refNames(blueOverlap.ExportPolicy.Filters())

	assert.Contains(t, defExport, "fake-vrf-inserter:from-def-trigger")
	assert.NotContains(t, defExport, "fake-vrf-inserter:from-red-trigger")

	assert.Contains(t, redExport, "fake-vrf-inserter:from-red-trigger")
	assert.NotContains(t, redExport, "fake-vrf-inserter:from-def-trigger")

	assert.NotContains(t, blueExport, "fake-vrf-inserter:from-red-trigger")
	assert.NotContains(t, blueExport, "fake-vrf-inserter:from-def-trigger")

	// Check VRF-qualified provenance on implied filters.
	var defImpliedBy, redImpliedBy string
	for _, imp := range defOverlap.ExportPolicy.Implied() {
		if imp.Ref == "fake-vrf-inserter:from-def-trigger" {
			defImpliedBy = imp.ImpliedBy
		}
	}
	for _, imp := range redOverlap.ExportPolicy.Implied() {
		if imp.Ref == "fake-vrf-inserter:from-red-trigger" {
			redImpliedBy = imp.ImpliedBy
		}
	}
	assert.Contains(t, defImpliedBy, "bgp > peer def-source")
	assert.NotContains(t, defImpliedBy, "network > instance")
	assert.Contains(t, redImpliedBy, "network > instance red > bgp > peer red-source")

	// Pinned external endpoint insertion scoping:
	// - ext-red inserts ONLY into red
	// - ext-default inserts ONLY into default
	// - ext-all (unpinned) inserts into default, red, and blue
	defImport := refNames(defOverlap.ImportPolicy.Filters())
	redImport := refNames(redOverlap.ImportPolicy.Filters())
	blueImport := refNames(blueOverlap.ImportPolicy.Filters())

	assert.Contains(t, defImport, "ext-default:def-only")
	assert.Contains(t, defImport, "ext-all:every-vrf")
	assert.NotContains(t, defImport, "ext-red:vrf-only")

	assert.Contains(t, redImport, "ext-red:vrf-only")
	assert.Contains(t, redImport, "ext-all:every-vrf")
	assert.NotContains(t, redImport, "ext-default:def-only")

	assert.Contains(t, blueImport, "ext-all:every-vrf")
	assert.NotContains(t, blueImport, "ext-red:vrf-only")
	assert.NotContains(t, blueImport, "ext-default:def-only")
}
