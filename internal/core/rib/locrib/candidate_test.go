// Design: docs/architecture/rib/unified-locrib.md -- Path carry-through metadata (PathMTU)
package locrib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
)

// TestPathMTUEqualAndKey verifies that Path.PathMTU is carry-through
// forwarding metadata: excluded from key() and best-path arbitration, and
// compared in Equal so a PathMTU-only update triggers a Loc-RIB change.
//
// VALIDATES: AC-7 -- Path.PathMTU is excluded from key() and selectBest,
// compared in Equal, and propagated on RIB.Insert updates without spurious
// duplicates or suppressed changes.
// PREVENTS: an RSVP-TE ingress LSP PathMTU change either creating a duplicate
// path entry or being dropped as a no-op by change detection.
func TestPathMTUEqualAndKey(t *testing.T) {
	nh := netip.MustParseAddr("192.0.2.1")
	base := Path{
		Source:        5,
		Instance:      7,
		NextHop:       nh,
		AdminDistance: 100,
		Metric:        10,
		Labels:        []uint32{200},
		PathMTU:       1400,
	}

	same := base
	assert.True(t, base.Equal(same), "identical paths including PathMTU must be equal")

	changedMTU := base
	changedMTU.PathMTU = 1380
	assert.Equal(t, base.key(), changedMTU.key(), "PathMTU must not enter pathKey")
	assert.False(t, base.Equal(changedMTU), "a PathMTU change must be detected by Equal")

	zeroMTU := base
	zeroMTU.PathMTU = 0
	assert.Equal(t, base.key(), zeroMTU.key(), "zero PathMTU must share pathKey")
	assert.False(t, base.Equal(zeroMTU), "clearing PathMTU must be detected by Equal")

	// Best-path arbitration stays AdminDistance then Metric regardless of PathMTU.
	betterDistance := Path{
		Source:        6,
		Instance:      0,
		NextHop:       netip.MustParseAddr("192.0.2.2"),
		AdminDistance: 10,
		Metric:        50,
		PathMTU:       0,
	}
	assert.Equal(t, 1, selectBest([]Path{base, betterDistance}), "PathMTU must not affect best-path selection")

	// RIB.Insert detects a PathMTU-only change and suppresses identical re-inserts.
	t.Cleanup(redistevents.PreserveForTest())
	src := redistevents.RegisterProtocol("test-locrib-path-mtu")
	rib := NewRIB()
	fam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}
	pfx := netip.MustParsePrefix("198.51.100.0/24")

	var changes []Change
	unsub := rib.OnChange(func(c Change) {
		changes = append(changes, c)
	})
	defer unsub()

	initial := Path{
		Source:              src,
		Instance:            1,
		NextHop:             nh,
		DistanceOverride:    100,
		HasDistanceOverride: true,
		Labels:              []uint32{200},
		PathMTU:             1400,
	}
	rib.Insert(fam, pfx, initial)
	require.Len(t, changes, 1)
	assert.Equal(t, ChangeAdd, changes[0].Kind)
	assert.Equal(t, uint32(1400), changes[0].Best.PathMTU)

	updated := initial
	updated.PathMTU = 1380
	rib.Insert(fam, pfx, updated)
	require.Len(t, changes, 2)
	assert.Equal(t, ChangeUpdate, changes[1].Kind)
	assert.Equal(t, uint32(1380), changes[1].Best.PathMTU)

	best, ok := rib.Best(fam, pfx)
	require.True(t, ok)
	assert.Equal(t, uint32(1380), best.PathMTU)

	// Re-inserting with the same PathMTU produces no new change event.
	rib.Insert(fam, pfx, updated)
	assert.Len(t, changes, 2, "identical PathMTU re-insert must not emit a change")
}
