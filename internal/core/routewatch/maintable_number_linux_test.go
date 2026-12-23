// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: maintable_linux.go -- OpenTable, followedRoute and tableAttr, under test
// Related: maintable_linux_test.go -- tableRecorder, routeMessage
// Related: maintable_deliver_linux_test.go -- tell, answer, dhcpRoute

//go:build linux

package routewatch

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: a MainTable delivers the routes of its own table alone, as events and as
// the answer to a read, and names that table. The kernel writes one octet for every
// table with a number above 255, so the attribute tells such tables apart.
// PREVENTS: the default route of one network instance taken for that of another.
// MUTATION: followedRoute without its look at tableAttr delivers "another high table",
// "a high table with no attribute" and "a high table cut short"; without its look at
// the octet it delivers "main beside a high table"; parseRoute without its RTA_TABLE
// case names table 252 for "its high table".
func TestDeliverKeepsToItsTable(t *testing.T) {
	number := func(table uint32) *nl.RtAttr { return nl.NewRtAttr(unix.RTA_TABLE, nl.Uint32Attr(table)) }
	// An attribute of one octet comes first, so its padding must be passed over.
	pref := nl.NewRtAttr(unix.RTA_PREF, []byte{0})
	for name, tc := range map[string]struct {
		follows   uint32
		octet     uint8
		attrs     []*nl.RtAttr
		delivered bool
	}{
		"its high table":                 {1001, unix.RT_TABLE_COMPAT, []*nl.RtAttr{pref, number(1001)}, true},
		"another high table":             {1001, unix.RT_TABLE_COMPAT, []*nl.RtAttr{pref, number(1002)}, false},
		"a high table with no attribute": {1001, unix.RT_TABLE_COMPAT, []*nl.RtAttr{pref}, false},
		"a high table cut short":         {1001, unix.RT_TABLE_COMPAT, []*nl.RtAttr{nl.NewRtAttr(unix.RTA_TABLE, []byte{0xe9, 3})}, false},
		"main beside a high table":       {1001, unix.RT_TABLE_MAIN, []*nl.RtAttr{number(unix.RT_TABLE_MAIN)}, false},
		"its low table":                  {100, 100, []*nl.RtAttr{number(100)}, true},
		"a high table beside main":       {unix.RT_TABLE_MAIN, unix.RT_TABLE_COMPAT, []*nl.RtAttr{number(1001)}, false},
		"main":                           {unix.RT_TABLE_MAIN, unix.RT_TABLE_MAIN, []*nl.RtAttr{number(unix.RT_TABLE_MAIN)}, true},
	} {
		t.Run(name, func(t *testing.T) {
			table := readingTable(true)
			table.table = tc.follows
			header := dhcpRoute(unix.AF_INET6)
			header.Table = tc.octet
			message := routeMessage(header, tc.attrs...)
			var got tableRecorder
			tell(t, table, &got, unix.RTM_NEWROUTE, unix.NLM_F_CREATE, message)
			answer(t, table, &got, unix.RTM_NEWROUTE, 0, message)
			if !tc.delivered {
				require.Empty(t, got.changed)
				require.Empty(t, got.listed)
				return
			}
			require.Len(t, got.changed, 1)
			require.Len(t, got.listed, 1)
			require.Equal(t, tc.follows, got.changed[0].TableID)
			require.Equal(t, tc.follows, got.listed[0].TableID)
		})
	}
}

// VALIDATES: on a real kernel, OpenTable on a table with a high number reads no route
// and no error before the kernel has that table. Then it follows and reads the routes
// of that table, and none of the main table or of another high one. The unreachable
// default route is among them, and leaves through lo.
// PREVENTS: a network instance judged by the routes of another, and an unreachable
// default route taken for one through an uplink.
// MUTATION: ReadRoutes without the RTA_TABLE attribute asks for table 252, which the
// kernel does not have, and lists nothing.
func TestIntegration_OpenTable(t *testing.T) {
	const followed, other = 1001, 1002
	if !userns.Enter(t) {
		return
	}
	lo, err := netlink.LinkByName("lo")
	require.NoError(t, err)
	require.NoError(t, netlink.LinkSetUp(lo))
	require.NoError(t, netlink.LinkAdd(&netlink.Dummy{Name: "wan0"}))
	wan, err := netlink.LinkByName("wan0")
	require.NoError(t, err)
	require.NoError(t, netlink.LinkSetUp(wan))

	table, err := OpenTable(followed, func(int) bool { return true })
	require.NoError(t, err)
	defer table.Close()
	var got tableRecorder
	read := func() []RouteEvent {
		got = tableRecorder{changed: got.changed}
		require.NoError(t, table.ReadRoutes(true, ProtocolAny))
		for got.ended == 0 {
			require.NoError(t, table.Receive(5*time.Second, &got))
		}
		require.NoError(t, got.readErr)
		return got.listed
	}
	require.Empty(t, read(), "the kernel does not have the table yet")

	everywhere := &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 8*net.IPv6len)}
	for _, number := range []int{unix.RT_TABLE_MAIN, other, followed} {
		require.NoError(t, netlink.RouteAdd(&netlink.Route{
			LinkIndex: wan.Attrs().Index, Dst: everywhere, Gw: net.ParseIP("fe80::1"),
			Protocol: unix.RTPROT_STATIC, Priority: 1024, Table: number,
		}))
	}
	require.NoError(t, netlink.RouteAdd(&netlink.Route{
		Dst: everywhere, Type: unix.RTN_UNREACHABLE, Protocol: unix.RTPROT_STATIC, Priority: 4096, Table: followed,
	}))

	listed := read()
	for name, events := range map[string][]RouteEvent{"listed": listed, "changed": got.changed} {
		devices := make([]int, 0, len(events))
		for _, ev := range events {
			require.Equal(t, uint32(followed), ev.TableID, name)
			devices = append(devices, ev.OutIfindex)
		}
		require.ElementsMatch(t, []int{wan.Attrs().Index, lo.Attrs().Index}, devices, name)
	}
}
