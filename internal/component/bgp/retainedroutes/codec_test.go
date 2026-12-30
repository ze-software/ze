// Design: docs/architecture/storage-backends.md -- what BGP writes in the retained-routes file
// Related: codec.go -- encodeRecord, decodeRecord

package retainedroutes

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
)

const (
	testBoot  = "01234567-89ab-cdef-0123-456789abcdef"
	otherBoot = "fedcba98-7654-3210-fedc-ba9876543210"
)

// recordedRoutes answers one route for each shape the record holds.
func recordedRoutes() []Route {
	return []Route{
		{
			Table: 254, Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("198.51.100.0/24"),
			Path: locrib.Path{
				NextHop: netip.MustParseAddr("192.0.2.1"), Interface: "eth0", OnLink: true, Weight: 3,
				DistanceOverride: 0, HasDistanceOverride: true, Metric: 70, PathMTU: 1400,
				Labels: []uint32{16, labelMax}, IsEBGP: true, IsBGP: true, AIGP: 1 << 40, AIGPPresent: true,
				MetricRecursive: true, RouteType: routetype.Unicast, Tag: 9, HasTag: true,
				ECMP: []locrib.NextHop{
					{Addr: netip.MustParseAddr("192.0.2.2"), Weight: 2},
					{Addr: netip.MustParseAddr("2001:db8::2"), Interface: "eth1", OnLink: true},
				},
			},
		},
		{
			Table: 254, Family: family.IPv6Unicast, Prefix: netip.MustParsePrefix("2001:db8:1::/48"),
			Path: locrib.Path{Instance: 1, RouteType: routetype.Blackhole, LocalAggregate: true, IsBGP: true},
		},
		{
			Instance: "blue", Table: 1001, Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("0.0.0.0/0"),
			Path: locrib.Path{NextHopTableID: 1002, Instance: 3, SRv6SID: netip.MustParseAddr("2001:db8:f::1"), IsBGP: true},
		},
	}
}

// VALIDATES: AC-5, AC-7: each recorded field comes back as it was written, and
// only a whole, unaltered record of this kernel boot gives a route.
// PREVENTS: a damaged file that stops the start, or that puts back a route the
// router never had.
//
// Method: one route for each shape of a path makes the trip. Then the record is
// cut at every length, extended, given another version, and read by another boot.
func TestRetainedRoutesCodecAndBootIdentity(t *testing.T) {
	want := recordedRoutes()
	raw, err := encodeRecord(testBoot, want)
	require.NoError(t, err)
	got, err := decodeRecord(raw, testBoot)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	routes, err := decodeRecord(raw, otherBoot)
	require.ErrorIs(t, err, errOtherBoot)
	assert.Empty(t, routes)

	for length := range raw {
		routes, err := decodeRecord(raw[:length], testBoot)
		require.Error(t, err, "a record cut at %d of %d octets was accepted", length, len(raw))
		require.Empty(t, routes)
	}
	_, err = decodeRecord(append(append([]byte(nil), raw...), 0), testBoot)
	require.ErrorIs(t, err, errRecordTrailing)
	_, err = decodeRecord(append([]byte("ZRR9"), raw[4:]...), testBoot)
	require.ErrorIs(t, err, errRecordVersion)

	empty, err := encodeRecord(testBoot, nil)
	require.NoError(t, err)
	routes, err = decodeRecord(empty, testBoot)
	require.NoError(t, err, "a record with no route is a record")
	assert.Empty(t, routes)
}

// VALIDATES: the decoder refuses a value no stop writes, though the record has
// the right length.
// PREVENTS: a prefix, a label or a table number that the Loc-RIB or the kernel
// would then be given.
func TestRetainedRoutesCodecRefusesImpossibleValues(t *testing.T) {
	route := func(change func(*Route)) []Route {
		r := Route{Table: 254, Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("198.51.100.0/24"), Path: locrib.Path{IsBGP: true}}
		change(&r)
		return []Route{r}
	}
	for name, routes := range map[string][]Route{
		"host bits":             route(func(r *Route) { r.Prefix = netip.MustParsePrefix("198.51.100.1/24") }),
		"label above 20 bits":   route(func(r *Route) { r.Path.Labels = []uint32{labelMax + 1} }),
		"route table 0":         route(func(r *Route) { r.Table = 0 }),
		"next-hop table":        route(func(r *Route) { r.Path.NextHopTableID = 255 }),
		"instance in table 254": route(func(r *Route) { r.Instance = "blue" }),
		"no instance in 1001":   route(func(r *Route) { r.Table = 1001 }),
		"multicast":             route(func(r *Route) { r.Family.SAFI = 2 }),
		"forwarding action":     route(func(r *Route) { r.Path.RouteType = 200 }),
	} {
		t.Run(name, func(t *testing.T) {
			raw, err := encodeRecord(testBoot, routes)
			require.NoError(t, err)
			got, err := decodeRecord(raw, testBoot)
			require.Error(t, err)
			assert.Empty(t, got)
		})
	}
	_, err := encodeRecord("", nil)
	require.Error(t, err, "a record that names no boot would match a kernel that names none")
	_, err = encodeRecord(testBoot, route(func(r *Route) { r.Path.NextHop = netip.MustParseAddr("fe80::1%eth0") }))
	require.Error(t, err)
}

// FuzzDecodeRecord feeds the decoder what a damaged file can hold. What it
// accepts MUST make the trip through the encoder again, so it answers no route
// that a stop could not have written.
func FuzzDecodeRecord(f *testing.F) {
	raw, err := encodeRecord(testBoot, recordedRoutes())
	require.NoError(f, err)
	f.Add(raw)
	f.Add(raw[:len(raw)/2])
	f.Add([]byte(recordMagic))
	f.Fuzz(func(t *testing.T, raw []byte) {
		routes, err := decodeRecord(raw, testBoot)
		if err != nil {
			require.Empty(t, routes)
			return
		}
		again, err := encodeRecord(testBoot, routes)
		require.NoError(t, err)
		back, err := decodeRecord(again, testBoot)
		require.NoError(t, err)
		require.Equal(t, routes, back)
	})
}
