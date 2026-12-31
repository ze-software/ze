// Design: docs/architecture/hub-architecture.md -- BGP's work before the first plugin phase
// Related: start.go -- judge, putBack
// Related: start_test.go -- scene, one start after a planned restart
// RFC 4724 Section 4.1 -- see standards/rfc/short/rfc4724.md

package retainedroutes

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// VALIDATES: AC-9, AC-16 (b), (e): a recorded route is put back as a stale
// candidate only while the forwarding plane holds it. One it lost is missing,
// and a route of another protocol then wins the prefix at once.
// PREVENTS: a stale winner that nothing programs, over a prefix the kernel lost.
// RFC requirement: RFC4724-4.1-1 positive -- the start after a planned restart puts an eBGP route that the restart recorded, and that the forwarding plane says it still holds, back in the Loc-RIB as a stale candidate, and that route stays the best one of its prefix when an OSPF route for the prefix is inserted.
// RFC requirement: RFC4724-4.1-1 negative -- a recorded route that the forwarding plane says it lost is not put back, so the OSPF route becomes the best one of its prefix.
func TestStartHookSeedsOnlyHeldPrefixes(t *testing.T) {
	scene := &scene{
		tree: tree("60", ""), windows: windowBoth,
		routes: []Route{
			route("", 254, "198.51.100.0/24", via("192.0.2.1")),
			route("", 254, "203.0.113.0/24", via("192.0.2.1")),
		},
		lost: []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")},
	}
	start := scene.start(t)
	assert.Equal(t, []string{"198.51.100.0/24"}, scene.stale(254))
	assert.Equal(t, []string{" 203.0.113.0/24"}, missing(start))
	assert.True(t, start.RecordValid())

	for _, prefix := range []string{"198.51.100.0/24", "203.0.113.0/24"} {
		scene.tables.Main().Insert(family.IPv4Unicast, netip.MustParsePrefix(prefix), locrib.Path{Source: otherSource, NextHop: netip.MustParseAddr("192.0.2.9")})
	}
	kept, _ := scene.tables.Main().Best(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"))
	assert.Equal(t, Source, kept.Source, "the retained eBGP route still wins over OSPF")
	replaced, _ := scene.tables.Main().Best(family.IPv4Unicast, netip.MustParsePrefix("203.0.113.0/24"))
	assert.Equal(t, otherSource, replaced.Source)

	scene.planeErr = errors.New("listing refused")
	start = scene.start(t)
	assert.Empty(t, scene.stale(254), "a plane that cannot answer holds nothing")
	assert.Len(t, start.Missing(), 2)
	assert.Equal(t, 1, reports())
}
