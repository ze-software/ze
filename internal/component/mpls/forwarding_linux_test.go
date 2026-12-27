//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- MPLS operation classifier tests
package mpls

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/mplsfib"
)

// TestMPLSOperationClassifier proves the kernel reader's rows classify as the
// shared classifier does: the reader calls mplsfib.LabelOperation, which the
// VPP reader calls too. The value 3 is the Implicit NULL label.
func TestMPLSOperationClassifier(t *testing.T) {
	assert.Equal(t, "pop", mplsfib.LabelOperation(nil), "no outgoing label is disposition")
	assert.Equal(t, "pop", mplsfib.LabelOperation([]int{3}), "implicit-null only is pop")
	assert.Equal(t, "swap", mplsfib.LabelOperation([]int{16001}), "single real label is swap")
	assert.Equal(t, "swap", mplsfib.LabelOperation([]int{16001, 16002}), "label stack is swap")
}

// VALIDATES: F14 -- `show mpls forwarding` includes label-imposition (push)
// routes, which are ze-owned IP routes carrying an MPLS encap, not just AF_MPLS
// swap/pop entries.
func TestPushEntryFromRoute(t *testing.T) {
	_, ipnet, err := net.ParseCIDR("10.9.0.0/24")
	require.NoError(t, err)

	entry, ok := pushEntryFromRoute(&netlink.Route{
		Protocol:  rtprotZE,
		Dst:       ipnet,
		Gw:        net.ParseIP("10.0.0.2"),
		Table:     254,
		LinkIndex: 5,
		Encap:     &netlink.MPLSEncap{Labels: []int{300}},
	}, map[int]string{5: "eth0"})
	require.True(t, ok, "a ze IP route with MPLS encap is a push entry")
	assert.Equal(t, "push", entry.Operation)
	assert.Equal(t, "10.9.0.0/24", entry.FEC)
	assert.Equal(t, []int{300}, entry.OutLabels)
	assert.Equal(t, "10.0.0.2", entry.NextHop)
	assert.Equal(t, "eth0", entry.Device)
	assert.Zero(t, entry.InLabel, "a push entry has no incoming label")

	// A foreign-protocol route is not a ze MPLS push.
	_, ok = pushEntryFromRoute(&netlink.Route{
		Protocol: 100, Dst: ipnet, Table: 254, Encap: &netlink.MPLSEncap{Labels: []int{1}},
	}, nil)
	assert.False(t, ok, "foreign-protocol route is not a ze push")

	// A ze route without an MPLS encap is a plain IP route, not a push.
	_, ok = pushEntryFromRoute(&netlink.Route{Protocol: rtprotZE, Dst: ipnet, Table: 254}, nil)
	assert.False(t, ok, "ze route without MPLS encap is not a push")
}

// TestMPLSForwardingRowsNameTheTable proves the kernel reader lists the push
// routes of the main table and of the network-instance tables, and each row
// carries its table.
//
// VALIDATES: AC-30 (kernel reader): one prefix pushed in tables 254 and 1001
// is two rows with their own table-id, the first and the last instance table
// are read, and the listing asks the kernel for every table.
// PREVENTS: a label route of an instance table missing from the command, two
// rows of one prefix nothing tells apart, and Ze's private label contexts
// (0x5a000000 upward) shown as routes.
func TestMPLSForwardingRowsNameTheTable(t *testing.T) {
	_, prefix, err := net.ParseCIDR("10.5.0.0/16")
	require.NoError(t, err)
	push := func(table, label int) netlink.Route {
		return netlink.Route{
			Protocol: rtprotZE, Dst: prefix, Table: table, Encap: &netlink.MPLSEncap{Labels: []int{label}},
		}
	}
	list := func(family int, filter *netlink.Route, mask uint64) ([]netlink.Route, error) {
		assert.Zero(t, filter.Table, "a filter table of 0 matches every table")
		assert.NotZero(t, mask&netlink.RT_FILTER_TABLE, "without this bit the bindings answer the main table alone")
		if family == netlink.FAMILY_V6 {
			return nil, nil
		}
		return []netlink.Route{
			push(254, 300), push(1001, 301), push(1000, 302), push(1999, 303),
			push(999, 304), push(2000, 305), push(0x5a000001, 306),
		}, nil
	}

	rows, err := appendPushEntries(nil, list, nil, 0)
	require.NoError(t, err)
	labelOf := make(map[uint32]int, len(rows))
	for _, row := range rows {
		require.NotNil(t, row.TableID, "a push row names its table")
		assert.Equal(t, "10.5.0.0/16", row.FEC)
		assert.Equal(t, "push", row.Operation)
		require.Len(t, row.OutLabels, 1)
		labelOf[*row.TableID] = row.OutLabels[0]
	}
	assert.Len(t, rows, 4)
	assert.Equal(t, map[uint32]int{254: 300, 1001: 301, 1000: 302, 1999: 303}, labelOf)

	capped, err := appendPushEntries(nil, list, nil, 2)
	require.NoError(t, err)
	assert.Len(t, capped, 2, "the cap counts rows of every table")
}

// VALIDATES: spec-vrf-8a AC-1 -- AF_MPLS pop routes pointing at a *netlink.Vrf
// master device in VRFTables (1000..1999) populate Entry.TableID with the VRF
// table ID, while loopback/non-VRF pops, out-of-range VRF tables, swaps, and
// next-hop PHP pops leave Entry.TableID nil.
// PREVENTS: `show mpls forwarding` omitting table-id on VRF DEAG pop rows or
// misattributing default-table / swap / non-VRF rows to a VRF table.
func TestDumpMPLSRoutesVRFPopTableID(t *testing.T) {
	devLink := func(idx int, name string) *netlink.Device {
		d := &netlink.Device{}
		d.Index, d.Name = idx, name
		return d
	}
	dummyLink := func(idx int, name string) *netlink.Dummy {
		d := &netlink.Dummy{}
		d.Index, d.Name = idx, name
		return d
	}
	vrfLink := func(idx int, name string, table uint32) *netlink.Vrf {
		vrf := &netlink.Vrf{Table: table}
		vrf.Index = idx
		vrf.Name = name
		return vrf
	}
	links := []netlink.Link{
		devLink(1, "lo"),
		dummyLink(2, "eth0"),
		vrfLink(10, "vrf-red", 1000),
		vrfLink(11, "vrf-blue", 1999),
		vrfLink(12, "vrf-low", 999),
		vrfLink(13, "vrf-high", 2000),
		vrfLink(14, "vrf-main", 254),
	}
	idxName, vrfTableByIdx := buildLinkMaps(links)
	assert.Equal(t, map[int]uint32{10: 1000, 11: 1999}, vrfTableByIdx, "only VRFTables 1000..1999 are mapped")

	lbl := func(v int) *int { return &v }
	routes := []netlink.Route{
		{MPLSDst: lbl(80000), LinkIndex: 10},
		{MPLSDst: lbl(80001), LinkIndex: 11, NewDst: &netlink.MPLSDestination{Labels: []int{3}}},
		{MPLSDst: lbl(80002), LinkIndex: 1},
		{MPLSDst: lbl(80003), LinkIndex: 2, Via: &netlink.Via{Addr: net.ParseIP("10.0.0.2")}},
		{MPLSDst: lbl(80004), LinkIndex: 10, NewDst: &netlink.MPLSDestination{Labels: []int{200}}},
		{MPLSDst: lbl(80005), LinkIndex: 10, Gw: net.ParseIP("10.0.0.2")},
		{MPLSDst: lbl(80006), LinkIndex: 10, Via: &netlink.Via{Addr: net.ParseIP("10.0.0.2")}},
		{MPLSDst: lbl(80007), LinkIndex: 12},
		{MPLSDst: lbl(80008), LinkIndex: 13},
		{MPLSDst: lbl(80009), LinkIndex: 14},
	}

	got := appendMPLSLabelEntries(nil, routes, idxName, vrfTableByIdx, 0)
	require.Len(t, got, len(routes))

	byLabel := make(map[int]mplsfib.ForwardingEntry, len(got))
	for _, entry := range got {
		byLabel[entry.InLabel] = entry
	}

	require.NotNil(t, byLabel[80000].TableID, "VRF 1000 pop must carry TableID")
	assert.Equal(t, uint32(1000), *byLabel[80000].TableID)
	assert.Equal(t, "pop", byLabel[80000].Operation)
	assert.Equal(t, "vrf-red", byLabel[80000].Device)

	require.NotNil(t, byLabel[80001].TableID, "VRF 1999 implicit-null pop must carry TableID")
	assert.Equal(t, uint32(1999), *byLabel[80001].TableID)
	assert.Equal(t, "pop", byLabel[80001].Operation)
	assert.Equal(t, "vrf-blue", byLabel[80001].Device)

	for _, nonVRFLbl := range []int{80002, 80003, 80004, 80005, 80006, 80007, 80008, 80009} {
		assert.Nil(t, byLabel[nonVRFLbl].TableID, "in-label %d must leave TableID nil", nonVRFLbl)
	}

	capped := appendMPLSLabelEntries(nil, routes, idxName, vrfTableByIdx, 2)
	assert.Len(t, capped, 2, "limit caps AF_MPLS rows")
}
