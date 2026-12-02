// VALIDATES: spec-daemon-drain-before-stop AC-31 (d) and Q-8 -- at a receiver 3
// hops from a drained ASBR across 0xffff-cost links (internal distance 3*0xffff),
// a drained Type-2 external at 0xfffffe and a drained Type-1 external at 0x7fffff
// each stay installed through the drained ASBR when it is the sole ASBR, lose to
// a second ASBR advertising the same prefix and type at configured cost, and a
// control proves Type-1 at 0xfffffe is withdrawn (3*0xffff + 0xfffffe >= LSInfinity).
// PREVENTS: a drained Type-1 external withdrawing the prefix during the drain
// window instead of steering traffic to alternates while preserving reachability.
package spf

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

func TestOSPFDrainExternalStaysRoutable(t *testing.T) {
	const (
		drainType2Metric uint32 = 0xfffffe
		drainType1Metric uint32 = 0x7fffff
		maxLinkCost      uint16 = 0xffff
	)

	backbone := types.BackboneArea
	receiver := testRID(t, "1.1.1.1")
	drainedASBR := testRID(t, "4.4.4.4")
	altASBR := testRID(t, "5.5.5.5")

	asbrLSA := func(router string, links ...packet.RouterLink) packet.LSA {
		lsa := routerLSA(t, router, links...)
		lsa.Router.Flags = packet.RouterFlagE
		return lsa
	}

	// Build a 3-hop chain from receiver (1.1.1.1) -> 2.2.2.2 -> 3.3.3.3 -> drainedASBR (4.4.4.4)
	// with every link at 0xffff so internal distance to drainedASBR is 3*0xffff.
	baseChain := func(extra ...packet.LSA) ([]RouteEntry, []BorderRouterEntry) {
		lsas := []packet.LSA{
			routerLSA(t, "1.1.1.1",
				p2pLink(t, "2.2.2.2", "10.0.1.1", maxLinkCost),
			),
			routerLSA(t, "2.2.2.2",
				p2pLink(t, "1.1.1.1", "10.0.1.2", maxLinkCost),
				p2pLink(t, "3.3.3.3", "10.0.2.1", maxLinkCost),
			),
			routerLSA(t, "3.3.3.3",
				p2pLink(t, "2.2.2.2", "10.0.2.2", maxLinkCost),
				p2pLink(t, "4.4.4.4", "10.0.3.1", maxLinkCost),
			),
			asbrLSA("4.4.4.4",
				p2pLink(t, "3.3.3.3", "10.0.3.2", maxLinkCost),
			),
		}
		lsas = append(lsas, extra...)
		src := testSource(t, backbone, lsas...)
		g := BuildGraph(src, backbone)
		res := Compute(g, receiver, DefaultMaxPaths)
		_, borders := ComputeInterArea(InterAreaInput{
			Source:   src,
			Root:     receiver,
			Areas:    []types.AreaID{backbone},
			Results:  map[types.AreaID]*Result{backbone: res},
			MaxPaths: DefaultMaxPaths,
		})
		routes := ComputeExternal(ExternalInput{
			Source:        src,
			Root:          receiver,
			BorderRouters: borders,
			MaxPaths:      DefaultMaxPaths,
		})
		return routes, borders
	}

	// Verify the 3-hop distance to drainedASBR is exactly 3*0xffff.
	_, checkBorders := baseChain()
	require.Len(t, checkBorders, 1)
	assert.Equal(t, drainedASBR, checkBorders[0].RouterID)
	assert.Equal(t, uint64(3)*uint64(maxLinkCost), checkBorders[0].Metric)

	// 1. Sole ASBR: drained type 2 (0xfffffe) and drained type 1 (0x7fffff) are BOTH
	// installed through the drained ASBR; control type 1 at 0xfffffe is withdrawn
	// because 3*0xffff + 0xfffffe >= LSInfinity.
	soleRoutes, _ := baseChain(
		externalLSA(t, "198.51.100.0", "4.4.4.4", true, drainType2Metric, "0.0.0.0"),
		externalLSA(t, "198.51.101.0", "4.4.4.4", false, drainType1Metric, "0.0.0.0"),
		externalLSA(t, "198.51.102.0", "4.4.4.4", false, drainType2Metric, "0.0.0.0"), // control: E1 at 0xfffffe overflows LSInfinity
	)
	byPrefix := make(map[netip.Prefix]RouteEntry, len(soleRoutes))
	for _, r := range soleRoutes {
		byPrefix[r.Prefix] = r
	}

	rType2, ok := byPrefix[netip.MustParsePrefix("198.51.100.0/24")]
	require.True(t, ok, "drained E2 at 0xfffffe must stay installed when sole ASBR")
	assert.Equal(t, drainedASBR, rType2.Origin)
	assert.Equal(t, RouteExternalType2, rType2.Type)
	assert.Equal(t, uint64(drainType2Metric), rType2.Metric)

	rType1, ok := byPrefix[netip.MustParsePrefix("198.51.101.0/24")]
	require.True(t, ok, "drained E1 at 0x7fffff must stay installed when sole ASBR")
	assert.Equal(t, drainedASBR, rType1.Origin)
	assert.Equal(t, RouteExternalType1, rType1.Type)
	assert.Equal(t, uint64(3)*uint64(maxLinkCost)+uint64(drainType1Metric), rType1.Metric)

	_, controlInstalled := byPrefix[netip.MustParsePrefix("198.51.102.0/24")]
	assert.False(t, controlInstalled, "control: E1 at 0xfffffe over 3*0xffff hops reaches LSInfinity and must be withdrawn")

	// 2. Alternate ASBR advertising the same prefixes and types at configured cost (20):
	// the alternate wins for both type 2 and type 1.
	lsasWithAlt := []packet.LSA{
		routerLSA(t, "1.1.1.1",
			p2pLink(t, "2.2.2.2", "10.0.1.1", maxLinkCost),
			p2pLink(t, "5.5.5.5", "10.0.9.1", 10),
		),
		routerLSA(t, "2.2.2.2",
			p2pLink(t, "1.1.1.1", "10.0.1.2", maxLinkCost),
			p2pLink(t, "3.3.3.3", "10.0.2.1", maxLinkCost),
		),
		routerLSA(t, "3.3.3.3",
			p2pLink(t, "2.2.2.2", "10.0.2.2", maxLinkCost),
			p2pLink(t, "4.4.4.4", "10.0.3.1", maxLinkCost),
		),
		asbrLSA("4.4.4.4",
			p2pLink(t, "3.3.3.3", "10.0.3.2", maxLinkCost),
		),
		asbrLSA("5.5.5.5",
			p2pLink(t, "1.1.1.1", "10.0.9.2", 10),
		),
		externalLSA(t, "198.51.100.0", "4.4.4.4", true, drainType2Metric, "0.0.0.0"),
		externalLSA(t, "198.51.100.0", "5.5.5.5", true, 20, "0.0.0.0"),
		externalLSA(t, "198.51.101.0", "4.4.4.4", false, drainType1Metric, "0.0.0.0"),
		externalLSA(t, "198.51.101.0", "5.5.5.5", false, 20, "0.0.0.0"),
	}
	altSrc := testSource(t, backbone, lsasWithAlt...)
	altRes := Compute(BuildGraph(altSrc, backbone), receiver, DefaultMaxPaths)
	_, altBorders := ComputeInterArea(InterAreaInput{
		Source:   altSrc,
		Root:     receiver,
		Areas:    []types.AreaID{backbone},
		Results:  map[types.AreaID]*Result{backbone: altRes},
		MaxPaths: DefaultMaxPaths,
	})
	altRoutes := ComputeExternal(ExternalInput{
		Source:        altSrc,
		Root:          receiver,
		BorderRouters: altBorders,
		MaxPaths:      DefaultMaxPaths,
	})
	altByPrefix := make(map[netip.Prefix]RouteEntry, len(altRoutes))
	for _, r := range altRoutes {
		altByPrefix[r.Prefix] = r
	}

	gotAltE2, ok := altByPrefix[netip.MustParsePrefix("198.51.100.0/24")]
	require.True(t, ok)
	assert.Equal(t, altASBR, gotAltE2.Origin, "alternate ASBR must win E2 over drained ASBR")
	assert.Equal(t, uint64(20), gotAltE2.Metric)

	gotAltE1, ok := altByPrefix[netip.MustParsePrefix("198.51.101.0/24")]
	require.True(t, ok)
	assert.Equal(t, altASBR, gotAltE1.Origin, "alternate ASBR must win E1 over drained ASBR")
	assert.Equal(t, uint64(30), gotAltE1.Metric)
}
