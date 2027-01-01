// Design: docs/architecture/pool-architecture.md -- one reference for each AS path for as long as it is held
// Related: bestpath.go -- SelectMultipath and multipathEqual
// Related: bestpath_test.go -- twoEqualCostCandidates

package rib

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
)

// TestMultipathKeepsEqualPathsAcrossChurn receives the same AS_PATH from two
// neighbors, one before and one after many other paths came and went, and elects
// with the AS_PATH not relaxed.
//
// VALIDATES: AC-8 in bgp-rib, two routes with equal AS_PATH octets share the
// multipath set whichever side of the churn they arrived on.
// PREVENTS: traffic using fewer paths than maximum-paths allows, because equal
// AS_PATHs carry different references.
func TestMultipathKeepsEqualPathsAcrossChurn(t *testing.T) {
	first, second := twoEqualCostCandidates(storedPathRef(t, 65001, 65011, 65021))
	for i := range uint32(20_000) {
		// The first two AS numbers choose the section, so these paths go through
		// the one that holds the path above.
		path := []byte{0x40, 2, 14, 2, 3}
		path = binary.BigEndian.AppendUint32(path, 65001)
		path = binary.BigEndian.AppendUint32(path, 65011)
		path = binary.BigEndian.AppendUint32(path, 1_000_000+i)
		entry, err := storage.ParseAttributes(path)
		require.NoError(t, err)
		entry.Release()
	}
	pool.DrainForTest()
	second.ASPathRef = storedPathRef(t, 65001, 65011, 65021)

	primary, siblings := SelectMultipath([]*Candidate{first, second}, 4, false)
	assert.Same(t, first, primary)
	require.Len(t, siblings, 1, "an equal AS_PATH received after the churn must stay in the multipath set")
	assert.Same(t, second, siblings[0])

	// A different AS_PATH of the same length is still left out.
	second.ASPathRef = storedPathRef(t, 65001, 65011, 65022)
	_, siblings = SelectMultipath([]*Candidate{first, second}, 4, false)
	assert.Empty(t, siblings)
}
