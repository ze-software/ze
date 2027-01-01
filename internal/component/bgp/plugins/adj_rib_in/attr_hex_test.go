// Design: docs/architecture/plugin/rib-storage-design.md -- what attr-hex shows of a stored route
// RFC naming: untagged -- tests what the answers of the plugin show, not a requirement of one RFC
// Related: attr_hex.go -- attrHexWriter
// Related: compact_wiring_test.go -- wiredSource, which delivers the UPDATEs

package adj_rib_in

import (
	"bytes"
	"encoding/hex"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The attributes of the tests below, NEXT_HOP 192.0.2.1 in four forms.
var (
	shownOrigin       = []byte{0x40, 1, 1, 0}
	shownPath         = []byte{0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xe9}
	shownNextHop      = []byte{0x40, 3, 4, 192, 0, 2, 1}
	shownExtended     = []byte{0x50, 3, 0, 4, 192, 0, 2, 1}
	shownPartial      = []byte{0x60, 3, 4, 192, 0, 2, 1}
	shownMED          = []byte{0x80, 4, 4, 0, 0, 0, 9}
	shownTagged       = []byte{0xc0, 8, 4, 0xfd, 0xe9, 0, 1}
	shownReachIPv4    = []byte{0x80, 14, 13, 0, 1, 1, 4, 192, 0, 2, 1, 0, 24, 10, 0, 3}
	shownReachOther   = []byte{0x80, 14, 13, 0, 1, 1, 4, 192, 0, 2, 9, 0, 24, 10, 0, 4}
	shownUnreachIPv6  = []byte{0x80, 15, 3, 0, 2, 1}
	shownNextHopValue = []byte{192, 0, 2, 1}
)

// withoutMultiprotocol returns the received attributes but for MP_REACH_NLRI and
// MP_UNREACH_NLRI, with what does not frame as it came.
func withoutMultiprotocol(received []byte) []byte {
	var kept []byte
	start := 0
	iterator := attribute.NewAttrIterator(received)
	for code, _, _, ok := iterator.Next(); ok; code, _, _, ok = iterator.Next() {
		whole := received[start:iterator.Offset()]
		start = iterator.Offset()
		if code == attribute.AttrMPReachNLRI {
			continue
		}
		if code == attribute.AttrMPUnreachNLRI {
			continue
		}
		kept = append(kept, whole...)
	}
	return append(kept, received[start:]...)
}

// storedAttributes is what the store holds of received, under the rule that the
// plugin gives its stores, and whether it took NEXT_HOP out.
func storedAttributes(received []byte) (stored []byte, left bool) {
	stored = make([]byte, len(received))
	n, leftOut := splitBaseAttributes(stored, received, attribute.NextHopInsertOffset)
	return stored[:n], leftOut != nil
}

// TestAttrHexGivesReceivedAttributesBack takes received attributes through
// splitBaseAttributes and attrHexWriter, one writer for all of them.
//
// VALIDATES: attr-hex is the received section without types 14 and 15, wherever its
// NEXT_HOP stands and whatever header it has. left says whether the store took
// NEXT_HOP out, so each row proves which of the two ways it went.
// PREVENTS: a NEXT_HOP that is shown twice, in another place, with another header,
// or for a route whose source sent none.
//
// MUTATION: in splitBaseAttributes, report the NEXT_HOP also when it is kept.
func TestAttrHexGivesReceivedAttributesBack(t *testing.T) {
	ipv6NextHop := slices.Concat([]byte{0x20, 1, 0x0d, 0xb8}, make([]byte, 12))
	var writer attrHexWriter
	for _, row := range []struct {
		name     string
		received [][]byte
		nextHop  []byte
		left     bool // the store leaves NEXT_HOP out
	}{
		{"usual place", [][]byte{shownOrigin, shownPath, shownNextHop, shownMED, shownTagged}, shownNextHopValue, true},
		{"usual place, and last", [][]byte{shownOrigin, shownPath, shownNextHop}, shownNextHopValue, true},
		{"usual place, and alone", [][]byte{shownNextHop}, shownNextHopValue, true},
		{"usual place, between types 14 and 15", [][]byte{shownReachIPv4, shownOrigin, shownPath, shownNextHop, shownMED, shownUnreachIPv6}, shownNextHopValue, true},
		{"first", [][]byte{shownNextHop, shownOrigin, shownPath, shownMED}, shownNextHopValue, false},
		{"last, after a higher code", [][]byte{shownOrigin, shownPath, shownMED, shownNextHop}, shownNextHopValue, false},
		{"out of order", [][]byte{shownOrigin, shownMED, shownNextHop, shownPath, shownTagged}, shownNextHopValue, false},
		{"another flag", [][]byte{shownOrigin, shownPath, shownPartial, shownMED}, shownNextHopValue, false},
		{"extended length", [][]byte{shownOrigin, shownPath, shownExtended, shownMED}, shownNextHopValue, false},
		{"absent, IPv6 route", [][]byte{shownOrigin, shownPath, shownMED}, ipv6NextHop, false},
		{"absent, IPv4 route with an IPv6 next hop", [][]byte{shownOrigin, shownPath, shownMED}, ipv6NextHop, false},
		{"absent, IPv4 route from type 14", [][]byte{shownOrigin, shownPath, shownReachIPv4, shownMED}, shownNextHopValue, false},
		{"absent, and the last header cut", [][]byte{shownOrigin, shownPath, {0x40, 5}}, shownNextHopValue, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			received := bytes.Join(row.received, nil)
			want := withoutMultiprotocol(received)
			stored, left := storedAttributes(received)
			require.Equal(t, row.left, left)
			require.Equal(t, row.left, len(stored) < len(want))
			held := bytes.Clone(stored)
			require.Equal(t, hex.EncodeToString(want), writer.text(stored, row.nextHop, left))
			require.Equal(t, held, stored, "the octets of the store are only read")
		})
	}
}

// FuzzAttrHexGivesReceivedAttributesBack feeds what a peer controls.
//
// VALIDATES: attr-hex is the received section without types 14 and 15.
// PREVENTS: a remote crash, and octets shown that the source did not send.
// SECURITY: reads untrusted network data.
func FuzzAttrHexGivesReceivedAttributesBack(f *testing.F) {
	f.Add([]byte{})
	f.Add(slices.Concat(shownOrigin, shownPath, shownNextHop, shownMED))
	f.Add(slices.Concat(shownMED, shownNextHop, shownOrigin))
	f.Add(slices.Concat(shownOrigin, shownExtended))
	f.Add(slices.Concat(shownOrigin, shownPath, shownReachIPv4, shownMED))
	f.Add(slices.Concat(shownNextHop, shownNextHop))
	f.Add(slices.Concat(shownOrigin, shownNextHop, []byte{0x50, 2, 0}))
	f.Fuzz(func(t *testing.T, received []byte) {
		_, _, nextHop, found := attribute.AttrFind(received, attribute.AttrNextHop)
		if !found {
			nextHop = shownNextHopValue
		}
		stored, left := storedAttributes(received)
		var writer attrHexWriter
		require.Equal(t, hex.EncodeToString(withoutMultiprotocol(received)), writer.text(stored, nextHop, left))
	})
}

// TestAnswersShowReceivedAttributes delivers UPDATEs as the engine does, and reads
// attr-hex from each answer of the plugin that has it: the rows of show, the answer
// of revalidate, and the snapshot that enable-validation gives a validator.
//
// VALIDATES: each of the three gives the attributes as their source sent them, for a
// NEXT_HOP that the store left out and for one that it kept. An IPv4 route that came
// in MP_REACH_NLRI shows no NEXT_HOP: its source sent none for it, also when the
// same UPDATE has one for the routes of its body.
// PREVENTS: an operator, or a plugin that reads the snapshot, that loses the
// NEXT_HOP of a received route or is shown one that nobody sent.
//
// MUTATION: in one of queryRoutes, revalidateCommand and validationRouteData, give
// hex.EncodeToString of the stored attributes. In receive, set updateNextHopLeftOut
// without comparing the next hops, or always.
func TestAnswersShowReceivedAttributes(t *testing.T) {
	host := newWiredHost(t)
	r := host.forInstance("")
	source := newWiredSource(t, host, "10.0.0.1", 1)
	source.state(rpc.SessionStateUp)
	want, nextHops := make(map[string]string), make(map[string]string)
	for prefix, update := range map[string]struct{ attributes, nlri []byte }{
		"10.1.1.0/24": {slices.Concat(shownOrigin, shownPath, shownNextHop, shownMED, shownTagged), []byte{24, 10, 1, 1}},
		"10.1.2.0/24": {slices.Concat(shownNextHop, shownOrigin, shownPath, shownMED), []byte{24, 10, 1, 2}},
		"10.1.3.0/24": {slices.Concat(shownOrigin, shownPath, shownExtended), []byte{24, 10, 1, 3}},
	} {
		source.receive(wiredBody(update.attributes, update.nlri))
		want[prefix] = hex.EncodeToString(update.attributes)
		nextHops[prefix] = hex.EncodeToString(shownNextHopValue)
	}
	source.receive(mpBody(slices.Concat(shownOrigin, shownPath, shownReachIPv4, shownMED)))
	want["10.0.3.0/24"] = hex.EncodeToString(slices.Concat(shownOrigin, shownPath, shownMED))
	nextHops["10.0.3.0/24"] = hex.EncodeToString(shownNextHopValue)
	source.receive(wiredBody(slices.Concat(shownOrigin, shownPath, shownNextHop, shownReachOther), []byte{24, 10, 1, 4}))
	want["10.1.4.0/24"] = hex.EncodeToString(slices.Concat(shownOrigin, shownPath, shownNextHop))
	nextHops["10.1.4.0/24"] = hex.EncodeToString(shownNextHopValue)
	want["10.0.4.0/24"] = hex.EncodeToString(slices.Concat(shownOrigin, shownPath))
	nextHops["10.0.4.0/24"] = "c0000209"

	shown := make(map[string]string)
	rows, ok := spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes)[routeKeyRoutes].([]any)
	require.True(t, ok)
	for _, entry := range rows {
		row, ok := entry.(map[string]any)
		require.True(t, ok)
		attributes, ok := row[routeKeyAttributes].(map[string]any)
		require.True(t, ok)
		name, ok := row[routeKeyPrefix].(string)
		require.True(t, ok)
		require.Equal(t, nextHops[name], attributes[routeKeyNHopHex], name)
		addAttrHex(t, shown, row[routeKeyPrefix], attributes[routeKeyAttrHex])
	}
	require.Equal(t, want, shown, "show")

	_, answer, err := r.handleCommand("request bgp adj-rib-in revalidate", []string{"ipv4/unicast", "*"}, "")
	require.NoError(t, err)
	require.Equal(t, want, answeredAttrHex(t, answer), "revalidate")

	_, answer, err = r.handleCommand("request bgp adj-rib-in enable-validation", []string{"refresh"}, "")
	require.NoError(t, err)
	require.Equal(t, want, answeredAttrHex(t, answer), "the snapshot of enable-validation")
}

// answeredAttrHex returns the attr-hex of each route of a command answer, by prefix.
func answeredAttrHex(t *testing.T, answer any) map[string]string {
	t.Helper()
	document, ok := answer.(map[string]any)
	require.True(t, ok, "the answer is a %T", answer)
	routes, ok := document[routeKeyRoutes].([]map[string]any)
	require.True(t, ok, "the routes are a %T", document[routeKeyRoutes])
	shown := make(map[string]string)
	for _, route := range routes {
		addAttrHex(t, shown, route[routeKeyPrefix], route[routeKeyAttrHex])
	}
	return shown
}

func addAttrHex(t *testing.T, shown map[string]string, prefix, attrHex any) {
	t.Helper()
	name, ok := prefix.(string)
	require.True(t, ok)
	text, ok := attrHex.(string)
	require.True(t, ok, "%s has no attr-hex", name)
	require.NotContains(t, shown, name)
	shown[name] = text
}
