// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: maintable_linux.go -- deliver, deliverChange and deliverAnswer, under test
// Related: maintable_linux_test.go -- tableRecorder, routeMessage
// Related: maintable_integration_linux_test.go -- onlyDHCP

//go:build linux

package routewatch

import (
	"os"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

const (
	testPortID = 7
	testSeq    = 3
)

// readingTable returns a MainTable that wants DHCP routes and has a read of one
// family under way. It has no socket, so a test gives it its messages.
func readingTable(ipv6 bool) *MainTable {
	return &MainTable{
		portID: testPortID, wanted: onlyDHCP,
		read: tableRead{active: true, seq: testSeq, ipv6: ipv6},
	}
}

// tell gives the table an event that another program caused.
func tell(t *testing.T, table *MainTable, got *tableRecorder, msgType, flags uint16, data []byte) {
	t.Helper()
	header := syscall.NlMsghdr{Type: msgType, Flags: flags}
	require.NoError(t, table.deliver(&syscall.NetlinkMessage{Header: header, Data: data}, got))
}

// answer gives the table a part of the answer to the read under way.
func answer(t *testing.T, table *MainTable, got *tableRecorder, msgType, flags uint16, data []byte) {
	t.Helper()
	header := syscall.NlMsghdr{Type: msgType, Flags: flags, Pid: testPortID, Seq: testSeq}
	require.NoError(t, table.deliver(&syscall.NetlinkMessage{Header: header, Data: data}, got))
}

// dhcpRoute is the header of a message about the main-table default route of one
// family.
func dhcpRoute(family uint8) unix.RtMsg {
	return unix.RtMsg{Family: family, Table: unix.RT_TABLE_MAIN, Protocol: unix.RTPROT_DHCP}
}

// VALIDATES: a read of IPv6 says that it may have missed a route once a main-table
// IPv6 route was removed during it, also one that is not delivered, and no other
// removal makes a read say so.
// PREVENTS: a live IPv6 route withdrawn because two such reads passed over it.
func TestDeliverMarksAReadUnsureAfterAnIPv6Removal(t *testing.T) {
	other := dhcpRoute(unix.AF_INET6)
	other.Protocol = unix.RTPROT_KERNEL
	sourced := dhcpRoute(unix.AF_INET6)
	sourced.Src_len = 64
	elsewhere := dhcpRoute(unix.AF_INET6)
	elsewhere.Table = 100
	for name, tc := range map[string]struct {
		readsIPv6 bool
		removed   unix.RtMsg
		mayMiss   bool
	}{
		"wanted route":              {true, dhcpRoute(unix.AF_INET6), true},
		"route of a skipped owner":  {true, other, true},
		"route limited to a source": {true, sourced, true},
		"route of another table":    {true, elsewhere, false},
		"IPv4 route":                {true, dhcpRoute(unix.AF_INET), false},
		"during an IPv4 read":       {false, dhcpRoute(unix.AF_INET6), false},
	} {
		t.Run(name, func(t *testing.T) {
			table := readingTable(tc.readsIPv6)
			var got tableRecorder
			tell(t, table, &got, unix.RTM_DELROUTE, 0, routeMessage(tc.removed))
			answer(t, table, &got, unix.NLMSG_DONE, 0, make([]byte, 4))
			require.Equal(t, 1, got.ended)
			require.NoError(t, got.readErr)
			require.Equal(t, tc.mayMiss, got.mayMiss)
		})
	}
}

// VALIDATES: a read of which the kernel marked one message as interrupted ends with
// an error, though the messages after it carry no mark.
// PREVENTS: a listing with holes taken for a whole one.
func TestDeliverTellsOfAnInterruptedRead(t *testing.T) {
	table := readingTable(true)
	var got tableRecorder
	route := routeMessage(dhcpRoute(unix.AF_INET6))
	answer(t, table, &got, unix.RTM_NEWROUTE, unix.NLM_F_DUMP_INTR, route)
	answer(t, table, &got, unix.RTM_NEWROUTE, 0, route)
	answer(t, table, &got, unix.NLMSG_DONE, 0, make([]byte, 4))
	require.Equal(t, 1, got.ended)
	require.ErrorIs(t, got.readErr, nl.ErrDumpInterrupted)
}

// VALIDATES: the add of a route of a skipped protocol is delivered when it replaced
// another route, and only then.
// PREVENTS: a wanted route that was replaced by one of Ze's or the kernel's staying
// announced: that add is the only event of its loss.
func TestDeliverTellsOfAReplacementByASkippedProtocol(t *testing.T) {
	skipped := dhcpRoute(unix.AF_INET)
	skipped.Protocol = unix.RTPROT_KERNEL
	table := &MainTable{portID: testPortID, wanted: onlyDHCP}
	var got tableRecorder

	tell(t, table, &got, unix.RTM_NEWROUTE, unix.NLM_F_CREATE, routeMessage(skipped))
	require.Empty(t, got.changed)

	tell(t, table, &got, unix.RTM_NEWROUTE, unix.NLM_F_REPLACE, routeMessage(skipped))
	require.Len(t, got.changed, 1)
	require.Equal(t, PlacementReplaces, got.changed[0].Placement)
	require.Equal(t, unix.RTPROT_KERNEL, got.changed[0].Protocol)
}

// VALIDATES: an IPv6 route limited to a source prefix is not delivered, whether it
// is added, replaces another, is removed or is listed, and the same messages
// without a source are.
// PREVENTS: such a route announced for every source, and its removal withdrawing
// the plain route to the same prefix.
func TestDeliverSkipsARouteLimitedToASource(t *testing.T) {
	for name, tc := range map[string]struct {
		sourceBits      uint8
		changed, listed int
	}{
		"with a source":    {64, 0, 0},
		"without a source": {0, 3, 1},
	} {
		t.Run(name, func(t *testing.T) {
			header := dhcpRoute(unix.AF_INET6)
			header.Src_len = tc.sourceBits
			route := routeMessage(header)
			table := readingTable(true)
			var got tableRecorder
			tell(t, table, &got, unix.RTM_NEWROUTE, unix.NLM_F_CREATE, route)
			tell(t, table, &got, unix.RTM_NEWROUTE, unix.NLM_F_REPLACE, route)
			tell(t, table, &got, unix.RTM_DELROUTE, 0, route)
			answer(t, table, &got, unix.RTM_NEWROUTE, 0, route)
			require.Len(t, got.changed, tc.changed)
			require.Len(t, got.listed, tc.listed)
		})
	}
}

// VALIDATES: the removal of an IPv6 address tells of IPv6 losses, and marks an IPv6
// read under way, while the kernel hides the routes dropped with a link. It tells of
// nothing otherwise, also when only the losses of nexthop objects are hidden.
// PREVENTS: the routes of a link whose disable_ipv6 became 1 staying announced, and
// an IPv6 read for each expired address of an ordinary router.
func TestIntegration_IPv6AddressRemovalTellsOfHiddenLosses(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, tc := range []struct {
		skipNotify, compatMode string
		linkChanges            int
	}{
		{"0", "1", 0},
		{"0", "0", 0},
		{"1", "1", 1},
	} {
		require.NoError(t, os.WriteFile("/proc/sys/net/"+skipNotifySetting, []byte(tc.skipNotify), 0o600))
		require.NoError(t, os.WriteFile("/proc/sys/net/ipv4/nexthop_compat_mode", []byte(tc.compatMode), 0o600))
		table := readingTable(true)
		address := make([]byte, unix.SizeofIfAddrmsg)
		address[0] = unix.AF_INET6
		var got tableRecorder
		tell(t, table, &got, unix.RTM_DELADDR, 0, address)
		require.Equal(t, tc.linkChanges, got.linkChanges, tc)
		require.Equal(t, tc.linkChanges > 0, got.hiddenIPv6, tc)
		require.Equal(t, tc.linkChanges > 0, table.read.mayMiss, tc)
	}
}
