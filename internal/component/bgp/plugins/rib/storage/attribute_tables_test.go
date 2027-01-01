// Design: docs/architecture/pool-architecture.md -- Design decisions: an integer attribute is a number in the route's record or list, and a path is stored apart
// Related: attrparse.go -- what goes where
// Related: aspathfacts.go -- what best path asks of an AS_PATH

package storage

import (
	"encoding/binary"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
)

// pathSegment is one segment of an AS_PATH, with the AS numbers from first on.
func pathSegment(kind byte, first uint32, count int) []byte {
	segment := []byte{kind, byte(count)}
	for i := range uint32(count) {
		segment = binary.BigEndian.AppendUint32(segment, first+i)
	}
	return segment
}

// pathAttribute is an AS_PATH attribute with a two-octet length.
func pathAttribute(path []byte) []byte {
	return append([]byte{0x50, 2, byte(len(path) >> 8), byte(len(path))}, path...)
}

// TestBestPathFactsComeFromTheRouteEntry stores AS_PATHs of each form, and then
// gives the route the reference of another path. A fact that the route has itself
// does not change by that.
//
// VALIDATES: the length and the first AS equal what the whole AS_PATH gives. The
// table of paths is asked only for a path longer than 254, and the route stays at
// 64 octets.
// PREVENTS: an election that walks every AS_PATH, and a path of 255 or more that
// counts as 255.
func TestBestPathFactsComeFromTheRouteEntry(t *testing.T) {
	const asSet, asSequence, confedSequence = 1, 2, 3
	other := storedRoute(t, pathAttribute(pathSegment(asSequence, 64900, 7)))
	defer other.Release()

	for _, tc := range []struct {
		name string
		path []byte
		want attrtable.PathFacts
	}{
		{"empty", nil, attrtable.PathFacts{}},
		{"sequence", pathSegment(asSequence, 65001, 2), attrtable.PathFacts{Length: 2, FirstAS: 65001}},
		{"set", pathSegment(asSet, 65001, 3), attrtable.PathFacts{Length: 1}},
		{"sequence and set", concat(pathSegment(asSequence, 65001, 2), pathSegment(asSet, 65101, 3)), attrtable.PathFacts{Length: 3, FirstAS: 65001}},
		{"longest the route counts", pathSegment(asSequence, 65001, 254), attrtable.PathFacts{Length: 254, FirstAS: 65001}},
		{"one longer", pathSegment(asSequence, 65001, 255), attrtable.PathFacts{Length: 255, FirstAS: 65001}},
		{"two segments", concat(pathSegment(asSequence, 65001, 255), pathSegment(asSequence, 65301, 10)), attrtable.PathFacts{Length: 265, FirstAS: 65001}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := storedRoute(t, pathAttribute(tc.path))
			defer entry.Release()
			require.True(t, entry.HasASPath())
			facts, err := entry.ASPathFacts()
			require.NoError(t, err)
			require.Equal(t, tc.want, facts)
			require.Equal(t, JudgeASPath(tc.path), facts, "the facts must be those of the whole AS_PATH")

			moved := entry // never released: it holds no reference
			moved.path = other.path
			facts, err = moved.ASPathFacts()
			require.NoError(t, err)
			if tc.want.Length < pathLengthInTable {
				require.Equal(t, tc.want, facts, "the route must answer itself")
			} else {
				require.Equal(t, attrtable.PathFacts{Length: 7, FirstAS: 64900}, facts, "the table must be asked")
			}
		})
	}

	confederation := concat(pathSegment(confedSequence, 64512, 2), pathSegment(asSequence, 65001, 2))
	entry := storedRoute(t, pathAttribute(confederation))
	defer entry.Release()
	facts, err := entry.ASPathFacts()
	require.NoError(t, err)
	require.Equal(t, JudgeASPath(confederation), facts)

	none := storedRoute(t, wireOriginIGP)
	defer none.Release()
	_, err = none.ASPathFacts()
	require.Error(t, err, "a route without AS_PATH has no facts, which is not the same as an empty path")

	require.Equal(t, uintptr(64), unsafe.Sizeof(RouteEntry{}))
}

// TestIntegerPresenceIsNotItsValue stores numbers that are 0, then none, then
// attributes of a fixed size that have another size.
//
// VALIDATES: MED 0, LOCAL_PREF 0 and ORIGIN IGP are not the same as no such
// attribute. A value of an unexpected length is no number, and comes back as it
// was received.
// PREVENTS: a route with MED 0 that is stored, compared or sent as one without.
func TestIntegerPresenceIsNotItsValue(t *testing.T) {
	zeros := concat(
		[]byte{0x40, 1, 1, 0},
		[]byte{0x80, 4, 4, 0, 0, 0, 0},
		[]byte{0x40, 5, 4, 0, 0, 0, 0},
		[]byte{0x80, 9, 4, 0, 0, 0, 0})
	present := storedRoute(t, zeros)
	defer present.Release()
	absent := storedRoute(t)
	defer absent.Release()
	require.NotEqual(t, absent.list, present.list, "the two must not share one list")

	for _, tc := range []struct {
		entry *RouteEntry
		want  bool
		wire  []byte
	}{{&present, true, zeros}, {&absent, false, nil}} {
		a := tc.entry.Attributes()
		origin, hasOrigin := a.Origin()
		med, hasMED := a.MED()
		localPref, hasLocalPref := a.LocalPref()
		require.Equal(t, []bool{tc.want, tc.want, tc.want, tc.want},
			[]bool{hasOrigin, hasMED, hasLocalPref, a.HasOriginatorID()})
		require.Zero(t, origin)
		require.Zero(t, med)
		require.Zero(t, localPref)
		wire, err := tc.entry.ToWireBytes()
		require.NoError(t, err)
		require.Equal(t, tc.wire, wire)
	}

	wrong := concat(
		[]byte{0x40, 1, 2, 0, 9},
		[]byte{0x80, 4, 3, 0, 0, 7},
		[]byte{0x40, 5, 5, 0, 0, 0, 0, 7},
		[]byte{0x40, 6, 1, 7},
		[]byte{0x80, 9, 3, 1, 2, 3})
	entry := storedRoute(t, wrong)
	defer entry.Release()
	require.Zero(t, listOf(t, &entry).present, "none of them is a number")
	wire, err := entry.ToWireBytes()
	require.NoError(t, err)
	require.Equal(t, wrong, wire, "each must come back as it was received")
}
