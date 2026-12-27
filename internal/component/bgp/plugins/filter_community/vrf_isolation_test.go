// Design: docs/architecture/meta/filter-community.md -- per-VRF community filter and metrics isolation
// Related: filter_community.go -- parseCommunitySections, publishCommunityConfig, stateForInstanceLocked
// Related: metrics.go -- network_instance label on filter_community metrics

package filter_community

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func buildCommunityTestUpdate(comm uint32) []byte {
	// WithdrawnLen(2)=0, AttrLen(2)=7 (flags=0xC0, type=8, len=4, val=comm), NLRI=10.0.0.0/8.
	buf := make([]byte, 0, 14)
	buf = append(buf, 0, 0, 0, 7, 0xC0, byte(attribute.AttrCommunity), 4)
	var c [4]byte
	binary.BigEndian.PutUint32(c[:], comm)
	buf = append(buf, c[:]...)
	buf = append(buf, 8, 10)
	return buf
}

// TestFilterCommunityIsolatesVRFs verifies that overlapping peer IP 192.0.2.2
// in default, red, and blue evaluates distinct community scrub/blackhole rules
// with per-VRF Prometheus network_instance labels, and that removing red
// leaves default and blue untouched.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (filter_community VRF isolation).
// PREVENTS: cross-VRF bleed on scrub/blackhole rules or unlabeled metrics.
func TestFilterCommunityIsolatesVRFs(t *testing.T) {
	reg := installCommunityMetrics(t)

	defSection := sdk.ConfigSection{
		Root: configRootBGP,
		Data: `{"bgp":{"peer":{"192.0.2.2":{"connection":{"remote":{"ip":"192.0.2.2"}},"filter":{"ingress":{"community":{"blackhole-propagation":"none"}}}}}}}`,
	}
	redSection := sdk.ConfigSection{
		Root:            instanceRootBGP,
		NetworkInstance: "red",
		Data:            `{"network":{"instance":{"red":{"bgp":{"peer":{"192.0.2.2":{"connection":{"remote":{"ip":"192.0.2.2"}},"filter":{"import":{"filters":["bgp-filter-community:ingress"]},"ingress":{"community":{"blackhole-propagation":"no-export"}}},"blackhole":{"communities":["blackhole"]}}}}}}}}`,
	}
	blueSection := sdk.ConfigSection{
		Root:            instanceRootBGP,
		NetworkInstance: "blue",
		Data:            `{"network":{"instance":{"blue":{"bgp":{"peer":{"192.0.2.2":{"connection":{"remote":{"ip":"192.0.2.2"}},"filter":{"ingress":{"community":{"blackhole-propagation":"none"}}}}}}}}}}`,
	}

	cfg, present, err := parseCommunitySections(communityConfig{}, []sdk.ConfigSection{defSection, redSection, blueSection})
	require.NoError(t, err)
	require.True(t, present)
	publishCommunityConfig(cfg)
	t.Cleanup(func() { publishCommunityConfig(communityConfig{}) })

	peerAddr := netip.MustParseAddr("192.0.2.2")
	blackholeUpdate := buildCommunityTestUpdate(uint32(attribute.CommunityBlackhole))
	var blackholeWire [4]byte
	binary.BigEndian.PutUint32(blackholeWire[:], uint32(attribute.CommunityBlackhole))

	// Default has blackhole-guard=none and no blackhole agreement.
	defPeer := filterapi.PeerFilterInfo{Name: "192.0.2.2", Address: peerAddr, LocalAS: 65000, PeerAS: 65001}
	assert.Nil(t, ingressFilter(defPeer, blackholeUpdate, nil))

	// Red has blackhole-guard=no-export -> adds NO_EXPORT and records metric with network_instance="red".
	redPeer := filterapi.PeerFilterInfo{Name: "192.0.2.2", Address: peerAddr, NetworkInstance: "red", LocalAS: 65000, PeerAS: 65001}
	redOut := ingressFilter(redPeer, blackholeUpdate, nil)
	require.NotNil(t, redOut, "red must rewrite BLACKHOLE route with NO_EXPORT guard")
	assert.Equal(t, float64(1), seriesValue(t, reg, `ze_filter_community_blackhole_guard_added_total{community="no-export",network_instance="red"}`))

	// Blue has blackhole-guard=none -> untouched, zero bleed from red.
	bluePeer := filterapi.PeerFilterInfo{Name: "192.0.2.2", Address: peerAddr, NetworkInstance: "blue", LocalAS: 65000, PeerAS: 65001}
	assert.Nil(t, ingressFilter(bluePeer, blackholeUpdate, nil))

	// Blackhole agreement isolation: red agreed to 65535:666, default & blue did not.
	mu.RLock()
	defRefused := blackholeCommunitiesRefused(stateForInstanceLocked("").agreements, defPeer, blackholeWire[:])
	redRefused := blackholeCommunitiesRefused(stateForInstanceLocked("red").agreements, redPeer, blackholeWire[:])
	blueRefused := blackholeCommunitiesRefused(stateForInstanceLocked("blue").agreements, bluePeer, blackholeWire[:])
	mu.RUnlock()
	assert.True(t, defRefused)
	assert.False(t, redRefused)
	assert.True(t, blueRefused)

	// Remove red via partial reload (only red's empty {} section) -> red no
	// longer adds guard or agrees, while default and blue keep working.
	cfgAfter, present, err := parseCommunitySections(cfg, []sdk.ConfigSection{
		{Root: instanceRootBGP, NetworkInstance: "red", Data: `{}`},
	})
	require.NoError(t, err)
	require.True(t, present)
	publishCommunityConfig(cfgAfter)

	assert.Nil(t, ingressFilter(redPeer, blackholeUpdate, nil))
	mu.RLock()
	redAfter := stateForInstanceLocked("red")
	blueAfter := stateForInstanceLocked("blue")
	var blueAfterRefused bool
	if blueAfter != nil {
		blueAfterRefused = blackholeCommunitiesRefused(blueAfter.agreements, bluePeer, blackholeWire[:])
	}
	mu.RUnlock()
	assert.Nil(t, redAfter, "removed VRF state must be purged")
	require.NotNil(t, blueAfter, "untouched VRF state must remain")
	assert.True(t, blueAfterRefused)
}
