// Related: recorded.go -- the reader under test

package storecost

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/mrt"
)

// recordedRIB frames one RIB record with an entry for each neighbor in entries.
func recordedRIB(subtype uint16, prefix []byte, entries ...mrt.RIBEntry) []byte {
	buf := make([]byte, 4096)
	body := mrt.WriteRIBHeader(buf, mrt.CommonHeaderLen, 1, prefix[0], prefix[1:])
	body += mrt.WriteRIBEntries(buf, mrt.CommonHeaderLen+body, entries, false)
	mrt.WriteCommonHeader(buf, 0, 1, mrt.TypeTableDumpV2, subtype, uint32(body))
	return buf[:mrt.CommonHeaderLen+body]
}

func recordedFile(t *testing.T, records ...[]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rib")
	require.NoError(t, os.WriteFile(path, slices.Concat(records...), 0o600))
	return path
}

// TestRecordedTable reads a small table that the encoder of Ze wrote, whose
// neighbors have one, two and three routes.
//
// VALIDATES: the neighbors are taken from the one with the most routes, a route
// has its own prefix and next hop, MP_REACH_NLRI and MP_UNREACH_NLRI are gone and
// every other attribute is as recorded, in the short and in the whole form.
// PREVENTS: a benchmark that measures routes other than the recorded ones.
func TestRecordedTable(t *testing.T) {
	origin := []byte{0x40, 1, 1, 0}
	hop := []byte{0x40, 3, 4, 192, 0, 2, 1}
	community := []byte{0xc0, 8, 4, 0xfd, 0xe8, 0, 1}
	address := []byte{0x20, 1, 0xd, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}
	short := append([]byte{0x80, 14, 17, 16}, address...)
	whole := slices.Concat([]byte{0x80, 14, 21, 0, 2, 1, 16}, address, []byte{0})
	unreach := []byte{0x80, 15, 3, 0, 2, 1}
	entry := func(peer uint16, attributes ...[]byte) mrt.RIBEntry {
		return mrt.RIBEntry{PeerIndex: peer, Attributes: slices.Concat(attributes...)}
	}
	first, second := []byte{24, 10, 0, 1}, []byte{16, 10, 1}
	third := []byte{32, 0x20, 1, 0xd, 0xb8}
	path := recordedFile(t,
		recordedRIB(mrt.TDV2RIBIPv4Unicast, first, entry(7, origin, hop), entry(3, origin, hop, community)),
		recordedRIB(mrt.TDV2RIBIPv4Multicast, first, entry(7, origin, hop), entry(7, origin, hop)),
		recordedRIB(mrt.TDV2RIBIPv4Unicast, second, entry(3, origin, hop), entry(9, origin, hop)),
		recordedRIB(mrt.TDV2RIBIPv6Unicast, third, entry(3, origin, short, unreach, community), entry(9, origin, whole)),
	)
	table, err := openTable(path)
	require.NoError(t, err)
	require.Equal(t, 3, table.Neighbors())
	require.Equal(t, 3, table.Routes(1))
	require.Equal(t, 5, table.Routes(2))
	require.Equal(t, 6, table.Routes(100))

	var got []Route
	require.NoError(t, table.each(2, func(batch []Route) { got = append(got, batch...) }))
	require.Equal(t, []Route{
		{Neighbor: 0, NLRI: first, Attributes: slices.Concat(origin, hop, community)},
		{Neighbor: 0, NLRI: second, Attributes: slices.Concat(origin, hop)},
		{Neighbor: 1, NLRI: second, Attributes: slices.Concat(origin, hop)},
		{Neighbor: 0, IPv6: true, NLRI: third, Attributes: slices.Concat(origin, community), NextHop: address},
		{Neighbor: 1, IPv6: true, NLRI: third, Attributes: origin, NextHop: address},
	}, got)
}

// TestRecordedTableRefusals reads files that hold no table to measure.
//
// VALIDATES: a file without unicast routes and a next hop that is cut short are
// refused with an error that says which.
// PREVENTS: a figure over no route, or over routes without their next hop.
func TestRecordedTableRefusals(t *testing.T) {
	_, err := openTable(recordedFile(t))
	require.ErrorIs(t, err, errNoRoutes)

	for _, value := range [][]byte{{}, {0, 2, 1}, {16, 0x20, 1}, {0, 2, 1, 16, 0x20}} {
		attributes := append([]byte{0x80, 14, byte(len(value))}, value...)
		table, err := openTable(recordedFile(t, recordedRIB(mrt.TDV2RIBIPv6Unicast, []byte{0}, mrt.RIBEntry{Attributes: attributes})))
		require.NoError(t, err)
		require.ErrorIs(t, table.each(1, func([]Route) { t.Error("a route without its next hop") }), errNoNextHop)
	}
}
