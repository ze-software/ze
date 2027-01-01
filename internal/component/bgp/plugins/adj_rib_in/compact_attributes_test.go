// Related: compact_attributes.go -- splitBaseAttributes

package adj_rib_in

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// plainNextHopPlace puts NEXT_HOP before the first attribute of a higher code.
// It stands for the relay's rule, which phase 4 passes in.
func plainNextHopPlace(block []byte) int {
	iterator := attribute.NewAttrIterator(block)
	for {
		start := iterator.Offset()
		code, _, _, ok := iterator.Next()
		if !ok {
			return len(block)
		}
		if code > attribute.AttrNextHop {
			return start
		}
	}
}

// TestSplitBaseAttributes separates one attribute section per row.
//
// VALIDATES: MP_REACH_NLRI and MP_UNREACH_NLRI always go, NEXT_HOP goes only
// where the relay puts it back unchanged, everything else stays in order, and a
// malformed tail is kept once, verbatim.
// PREVENTS: a replay that orders or frames NEXT_HOP unlike the live forward,
// and a tail lost, doubled or read past its end.
func TestSplitBaseAttributes(t *testing.T) {
	origin := []byte{0x40, 1, 1, 0}
	nextHop := []byte{0x40, 3, 4, 192, 0, 2, 1}
	other := []byte{0x40, 3, 4, 192, 0, 2, 2}
	extended := []byte{0x50, 3, 0, 4, 192, 0, 2, 1}
	optional := []byte{0xc0, 3, 4, 192, 0, 2, 1}
	partial := []byte{0x60, 3, 4, 192, 0, 2, 1}
	long := append([]byte{0x40, 3, 16}, make([]byte, 16)...)
	reach := []byte{0x90, 14, 0, 5, 0, 2, 1, 0, 0}
	unreach := []byte{0x80, 15, 3, 0, 2, 1}
	med := []byte{0x80, 4, 4, 0, 0, 0, 9}
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	for name, row := range map[string]struct{ in, want []byte }{
		"empty":                       {nil, []byte{}},
		"no next hop":                 {join(origin, med), join(origin, med)},
		"only per-route":              {join(nextHop, reach, unreach), []byte{}},
		"ordered":                     {join(origin, nextHop, med), join(origin, med)},
		"ordered and last":            {join(origin, nextHop), origin},
		"ordered once reach is gone":  {join(reach, origin, nextHop, med, unreach), join(origin, med)},
		"reach before it, no other":   {join(origin, reach, nextHop, unreach), origin},
		"last, out of order":          {join(origin, med, nextHop), join(origin, med, nextHop)},
		"first, out of order":         {join(nextHop, origin, med), join(nextHop, origin, med)},
		"out of order, reach gone":    {join(med, reach, nextHop), join(med, nextHop)},
		"two":                         {join(origin, nextHop, other, med), join(origin, nextHop, other, med)},
		"two apart":                   {join(origin, nextHop, med, nextHop), join(origin, nextHop, med, nextHop)},
		"extended length":             {join(origin, extended, med), join(origin, extended, med)},
		"optional flag":               {join(origin, optional, med), join(origin, optional, med)},
		"partial flag":                {join(origin, partial, med), join(origin, partial, med)},
		"sixteen octets":              {join(origin, long, med), join(origin, long, med)},
		"one octet tail":              {join(origin, nextHop, []byte{0x40}), join(origin, nextHop, []byte{0x40})},
		"extended header cut":         {join(origin, []byte{0x50, 2, 0}), join(origin, []byte{0x50, 2, 0})},
		"value past the end":          {join(nextHop, reach, []byte{0x40, 2, 200, 1}), join(nextHop, []byte{0x40, 2, 200, 1})},
		"reach cut short is the tail": {join(origin, reach[:6]), join(origin, reach[:6])},
		"attributes after the tail":   {join([]byte{0x50, 2, 0xff, 0xff}, nextHop), join([]byte{0x50, 2, 0xff, 0xff}, nextHop)},
	} {
		t.Run(name, func(t *testing.T) {
			dst := make([]byte, len(row.in))
			n, _ := splitBaseAttributes(dst, row.in, plainNextHopPlace)
			require.Equal(t, row.want, dst[:n])
		})
	}
}

// TestSplitBaseAttributesAsksForThePlace passes a rule no relay has.
//
// VALIDATES: the place comes from the function, asked about the block without
// the three attributes.
// PREVENTS: a second copy of the rule inside the splitter.
func TestSplitBaseAttributesAsksForThePlace(t *testing.T) {
	in := []byte{0x40, 3, 4, 192, 0, 2, 1, 0x80, 15, 3, 0, 2, 1, 0x40, 1, 1, 0}
	origin := in[len(in)-4:]
	dst := make([]byte, len(in))
	n, _ := splitBaseAttributes(dst, in, func(block []byte) int {
		require.Equal(t, origin, block)
		return 0
	})
	require.Equal(t, origin, dst[:n])
}

// FuzzSplitBaseAttributes feeds the splitter what a peer controls.
//
// VALIDATES: it ends, leaves neither MP attribute before the tail, changes
// nothing the second time, and a NEXT_HOP it took out goes back unchanged.
// PREVENTS: a remote crash or a hang on a malformed attribute section.
// SECURITY: parses untrusted network data.
func FuzzSplitBaseAttributes(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0x40, 1, 1, 0, 0x40, 3, 4, 192, 0, 2, 1})
	f.Add([]byte{0x80, 4, 1, 0, 0x40, 3, 4, 192, 0, 2, 1})
	f.Add([]byte{0x40, 3, 4, 192, 0, 2, 1, 0x40, 3, 4, 192, 0, 2, 1})
	f.Add([]byte{0x50, 3, 0, 4, 192, 0, 2, 1})
	f.Add([]byte{0x90, 14, 0, 5, 0, 2, 1, 0, 0, 0x80, 15, 3, 0, 2, 1})
	f.Add([]byte{0x50, 2, 0xff, 0xff, 1})
	f.Add([]byte{0x50, 2, 0})
	f.Fuzz(func(t *testing.T, in []byte) {
		dst := make([]byte, len(in))
		n, _ := splitBaseAttributes(dst, in, plainNextHopPlace)
		base := dst[:n]

		// What came in without the two MP attributes, and its last NEXT_HOP.
		var received, nextHop []byte
		iterator := attribute.NewAttrIterator(in)
		start := 0
		for code, _, _, ok := iterator.Next(); ok; code, _, _, ok = iterator.Next() {
			whole := in[start:iterator.Offset()]
			start = iterator.Offset()
			if code == attribute.AttrMPReachNLRI {
				continue
			}
			if code == attribute.AttrMPUnreachNLRI {
				continue
			}
			if code == attribute.AttrNextHop {
				nextHop = whole
			}
			received = append(received, whole...)
		}
		received = append(received, in[start:]...)
		if !bytes.Equal(base, received) {
			at := plainNextHopPlace(base)
			restored := bytes.Join([][]byte{base[:at], nextHop, base[at:]}, nil)
			require.Equal(t, received, restored)
		}
		again := make([]byte, len(base))
		n, _ = splitBaseAttributes(again, base, plainNextHopPlace)
		require.Equal(t, base, again[:n])
	})
}
