package aspathmatch

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// TestASPathRegexpMatch proves RegexpMatcher and wire AS_PATH flattening
// evaluate BGP regular expressions over empty, single-element, multi-element,
// 4-byte ASN, and AS_SET/confederation AS paths identically to the former
// RIB-only helper.
//
// VALIDATES: AS-path regexp matching over flat and segmented wire AS paths,
// underscore separator expansion, AS4 plain decimal formatting, scratch buffer
// reuse across varying path lengths, and rejection of malformed wire bytes.
// PREVENTS: bgp-rib and bgp-adj-rib-in diverging on AS-path regexp filtering or
// stale trailing bytes leaking across reused scratch buffers.
func TestASPathRegexpMatch(t *testing.T) {
	mustCompile := func(expr string) *RegexpMatcher {
		t.Helper()
		compiled, err := CompileRegexp(expr)
		require.NoError(t, err)
		return NewRegexpMatcher(compiled)
	}

	t.Run("empty path", func(t *testing.T) {
		emptyRe, err := CompileRegexp("^$")
		require.NoError(t, err)
		anyRe, err := CompileRegexp(".*")
		require.NoError(t, err)
		asnRe, err := CompileRegexp("_65001_")
		require.NoError(t, err)

		for _, path := range [][]uint32{nil, {}} {
			require.True(t, NewRegexpMatcher(emptyRe).Matches(path))
			require.True(t, NewRegexpMatcher(anyRe).Matches(path))
			require.False(t, NewRegexpMatcher(asnRe).Matches(path))
		}
	})

	t.Run("single element", func(t *testing.T) {
		exact := mustCompile("^65001$")
		sep := mustCompile("_65001_")
		other := mustCompile("^65002$")
		partial := mustCompile("_6500_")

		path := []uint32{65001}
		require.True(t, exact.Matches(path))
		require.True(t, sep.Matches(path))
		require.False(t, other.Matches(path))
		require.False(t, partial.Matches(path), "underscore separator must not match mid-ASN")
	})

	t.Run("multi element", func(t *testing.T) {
		path := []uint32{65001, 65002, 65003}
		cases := []struct {
			expr string
			want bool
		}{
			{"^65001_", true},
			{"_65002_", true},
			{"_65003$", true},
			{"65001 65002", true},
			{"^65001 65002 65003$", true},
			{"^65002", false},
			{"65001 65003", false},
			{"_65004_", false},
		}
		for _, tc := range cases {
			compiled, err := CompileRegexp(tc.expr)
			require.NoError(t, err)
			require.Equal(t, tc.want, NewRegexpMatcher(compiled).Matches(path), "matcher expr=%q", tc.expr)
		}
	})

	t.Run("as4 numbers", func(t *testing.T) {
		path := []uint32{4200000001, 65536, 4294967295}
		cases := []struct {
			expr string
			want bool
		}{
			{"^4200000001_", true},
			{"_65536_", true},
			{"_4294967295$", true},
			{"^4200000001 65536 4294967295$", true},
			{"1\\.0", false}, // plain decimal formatting, never asdot
		}
		for _, tc := range cases {
			compiled, err := CompileRegexp(tc.expr)
			require.NoError(t, err)
			require.Equal(t, tc.want, NewRegexpMatcher(compiled).Matches(path), "expr=%q", tc.expr)
		}
	})

	t.Run("as_set and confederation segments", func(t *testing.T) {
		segmented := &attribute.ASPath{
			Segments: []attribute.ASPathSegment{
				{Type: attribute.ASConfedSequence, ASNs: []uint32{65100, 65101}},
				{Type: attribute.ASConfedSet, ASNs: []uint32{65102}},
				{Type: attribute.ASSequence, ASNs: []uint32{65001, 4200000002}},
				{Type: attribute.ASSet, ASNs: []uint32{65200, 65201}},
			},
		}

		// Verify struct flattening matches wire 4-byte round-trip.
		buf4 := make([]byte, segmented.LenWithASN4(true))
		n4 := segmented.WriteToWithASN4(buf4, 0, true)
		flatFromWire4, err := FlattenWireASPath(buf4[:n4], true)
		require.NoError(t, err)
		require.Equal(t, []uint32{65100, 65101, 65102, 65001, 4200000002, 65200, 65201}, flatFromWire4)
		require.Equal(t, flatFromWire4, FlattenASPath(segmented))

		// Verify 2-byte wire encoding with confed + AS_SET segments.
		seg2 := &attribute.ASPath{
			Segments: []attribute.ASPathSegment{
				{Type: attribute.ASConfedSequence, ASNs: []uint32{65100}},
				{Type: attribute.ASSequence, ASNs: []uint32{65001}},
				{Type: attribute.ASSet, ASNs: []uint32{65200, 65201}},
			},
		}
		buf2 := make([]byte, seg2.LenWithASN4(false))
		n2 := seg2.WriteToWithASN4(buf2, 0, false)
		flatFromWire2, err := FlattenWireASPath(buf2[:n2], false)
		require.NoError(t, err)
		require.Equal(t, []uint32{65100, 65001, 65200, 65201}, flatFromWire2)

		crossBoundary, err := CompileRegexp("^65100 65101 65102 65001 4200000002 65200 65201$")
		require.NoError(t, err)
		require.True(t, NewRegexpMatcher(crossBoundary).Matches(flatFromWire4))

		originInSet, err := CompileRegexp("_65201$")
		require.NoError(t, err)
		originMatcher := NewRegexpMatcher(originInSet)
		require.True(t, originMatcher.Matches(flatFromWire4))
		require.True(t, originMatcher.Matches(flatFromWire2))

		wrongOrder, err := CompileRegexp("^65001 65100")
		require.NoError(t, err)
		require.False(t, NewRegexpMatcher(wrongOrder).Matches(flatFromWire4))

		// Empty and malformed wire AS_PATH values.
		emptyFlat, err := FlattenWireASPath(nil, true)
		require.NoError(t, err)
		require.Nil(t, emptyFlat)
		require.Nil(t, FlattenASPath(nil))
		require.Nil(t, FlattenASPath(&attribute.ASPath{}))

		// Truncated segment value (count=1, only 2 bytes in 4-byte ASN mode).
		_, err = FlattenWireASPath([]byte{byte(attribute.ASSequence), 1, 0x00, 0x01}, true)
		require.Error(t, err)
	})

	t.Run("matcher scratch reuse and nil guards", func(t *testing.T) {
		matcher := mustCompile("^65001$")
		require.False(t, matcher.Matches([]uint32{65001, 65002, 65003, 65004}))
		require.True(t, matcher.Matches([]uint32{65001}), "shorter path after longer path must not see stale bytes")
		require.False(t, matcher.Matches(nil))

		var nilMatcher *RegexpMatcher
		require.False(t, nilMatcher.Matches([]uint32{65001}))
		require.False(t, NewRegexpMatcher(nil).Matches([]uint32{65001}))
	})
}
