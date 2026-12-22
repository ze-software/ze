// Design: docs/architecture/core-design.md -- kernel route redistribution
// Related: maintable_linux.go -- MainTable, and the parsing of its messages
// Related: routewatch_linux.go -- keepSubscribed

//go:build linux

package routewatch

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

// tableRecorder keeps what a MainTable delivers.
type tableRecorder struct {
	changed, listed []RouteEvent
	ended           int
	// readErr and mayMiss are what the end of the last read said.
	readErr     error
	mayMiss     bool
	linkChanges int
	// hiddenIPv6 is what the last link change said.
	hiddenIPv6 bool
}

func (r *tableRecorder) RouteChanged(ev RouteEvent) { r.changed = append(r.changed, ev) }

func (r *tableRecorder) RouteListed(ev RouteEvent) { r.listed = append(r.listed, ev) }

func (r *tableRecorder) ReadEnded(mayMiss bool, err error) {
	r.ended++
	r.readErr = err
	r.mayMiss = mayMiss
}

func (r *tableRecorder) LinkChanged(ipv6 bool) {
	r.linkChanges++
	r.hiddenIPv6 = ipv6
}

// VALIDATES: the place of an added route is read from the flags the kernel sends.
// PREVENTS: the wrong one of two routes of one metric announced.
func TestPlaceOf(t *testing.T) {
	require.Equal(t, PlacementReplaces, placeOf(unix.NLM_F_REPLACE, false))
	require.Equal(t, PlacementReplaces, placeOf(unix.NLM_F_REPLACE, true))
	require.Equal(t, PlacementLast, placeOf(unix.NLM_F_APPEND, false))
	require.Equal(t, PlacementFirst, placeOf(unix.NLM_F_CREATE, false))
	require.Equal(t, PlacementLast, placeOf(unix.NLM_F_CREATE, true))
}

// routeMessage builds the payload of a route message.
func routeMessage(header unix.RtMsg, attrs ...*nl.RtAttr) []byte {
	data := (&nl.RtMsg{RtMsg: header}).Serialize()
	for _, attr := range attrs {
		data = append(data, attr.Serialize()...)
	}
	return data
}

// VALIDATES: a route message gives every field the importer compares routes by.
// PREVENTS: a multipath or nexthop-object route taken for another.
func TestParseRoute(t *testing.T) {
	gateway := netip.MustParseAddr("192.0.2.1").As4()
	header := unix.RtMsg{Family: unix.AF_INET, Dst_len: 24, Tos: 8, Table: unix.RT_TABLE_MAIN, Protocol: 16}
	dst := nl.NewRtAttr(unix.RTA_DST, []byte{203, 0, 113, 0})
	want := RouteEvent{
		Prefix: netip.MustParsePrefix("203.0.113.0/24"), Protocol: 16,
		TableID: unix.RT_TABLE_MAIN, Action: ActionAdd, TOS: 8,
	}

	single, err := parseRoute(routeMessage(header, dst, nl.NewRtAttr(unix.RTA_GATEWAY, gateway[:]),
		nl.NewRtAttr(unix.RTA_OIF, nl.Uint32Attr(3)), nl.NewRtAttr(unix.RTA_PRIORITY, nl.Uint32Attr(100)),
		nl.NewRtAttr(attrNexthopID, nl.Uint32Attr(7))))
	require.NoError(t, err)
	wantSingle := want
	wantSingle.NextHop = netip.AddrFrom4(gateway)
	wantSingle.OutIfindex = 3
	wantSingle.Metric = 100
	wantSingle.NexthopID = 7
	require.Equal(t, wantSingle, single)

	// Two next hops: the first with a gateway, the second a device alone.
	via := nl.NewRtAttr(unix.RTA_GATEWAY, gateway[:]).Serialize()
	hops := make([]byte, unix.SizeofRtNexthop)
	binary.NativeEndian.PutUint16(hops, uint16(unix.SizeofRtNexthop+len(via)))
	binary.NativeEndian.PutUint32(hops[4:], 3)
	hops = append(hops, via...)
	second := make([]byte, unix.SizeofRtNexthop)
	binary.NativeEndian.PutUint16(second, unix.SizeofRtNexthop)
	binary.NativeEndian.PutUint32(second[4:], 4)
	multipath, err := parseRoute(routeMessage(header, dst, nl.NewRtAttr(unix.RTA_MULTIPATH, append(hops, second...))))
	require.NoError(t, err)
	require.Equal(t, []Hop{{NextHop: netip.AddrFrom4(gateway), OutIfindex: 3}, {OutIfindex: 4}}, multipath.Hops())

	fallback, err := parseRoute(routeMessage(unix.RtMsg{Family: unix.AF_INET6, Table: unix.RT_TABLE_MAIN}))
	require.NoError(t, err)
	require.Equal(t, netip.MustParsePrefix("::/0"), fallback.Prefix)
}

// VALIDATES: an IPv4 route message gives the type, scope, preferred source and
// metrics of the route, and an IPv6 one gives none of them.
// PREVENTS: two IPv4 routes the kernel tells apart held as one, or one IPv6 route
// held as two.
func TestParseRouteIPv4Identity(t *testing.T) {
	source := netip.MustParseAddr("192.0.2.9").As4()
	mtu := nl.NewRtAttr(unix.RTAX_MTU, nl.Uint32Attr(1400)).Serialize()
	header := unix.RtMsg{Table: unix.RT_TABLE_MAIN, Type: unix.RTN_UNICAST, Scope: unix.RT_SCOPE_LINK}

	header.Family = unix.AF_INET
	ipv4, err := parseRoute(routeMessage(header,
		nl.NewRtAttr(unix.RTA_PREFSRC, source[:]), nl.NewRtAttr(unix.RTA_METRICS, mtu)))
	require.NoError(t, err)
	require.Equal(t, IPv4Identity{
		Type: unix.RTN_UNICAST, Scope: unix.RT_SCOPE_LINK, Source: netip.AddrFrom4(source), Metrics: string(mtu),
	}, ipv4.IPv4)

	header.Family = unix.AF_INET6
	source6 := netip.MustParseAddr("2001:db8::9").As16()
	ipv6, err := parseRoute(routeMessage(header,
		nl.NewRtAttr(unix.RTA_PREFSRC, source6[:]), nl.NewRtAttr(unix.RTA_METRICS, mtu)))
	require.NoError(t, err)
	require.Zero(t, ipv6.IPv4)
}

// VALIDATES: a message cut short or with an impossible length is an error.
// PREVENTS: a read past the end of the message.
func TestParseRouteRefusesABadMessage(t *testing.T) {
	header := unix.RtMsg{Family: unix.AF_INET, Table: unix.RT_TABLE_MAIN}
	long := make([]byte, unix.SizeofRtNexthop)
	binary.NativeEndian.PutUint16(long, unix.SizeofRtNexthop+4)
	short := make([]byte, unix.SizeofRtNexthop)
	binary.NativeEndian.PutUint16(short, unix.SizeofRtNexthop-1)
	tooLong := header
	tooLong.Dst_len = 33
	for name, data := range map[string][]byte{
		"next hop longer than its attribute": routeMessage(header, nl.NewRtAttr(unix.RTA_MULTIPATH, long)),
		"next hop shorter than its header":   routeMessage(header, nl.NewRtAttr(unix.RTA_MULTIPATH, short)),
		"metric of two octets":               routeMessage(header, nl.NewRtAttr(unix.RTA_PRIORITY, []byte{1, 2})),
		"destination of three octets":        routeMessage(header, nl.NewRtAttr(unix.RTA_DST, []byte{1, 2, 3})),
		"prefix length out of range":         routeMessage(tooLong),
	} {
		_, err := parseRoute(data)
		require.Error(t, err, name)
	}
}

// VALIDATES: on a real kernel, a MainTable delivers the changes of the wanted
// protocols with their place, and a read of one of them finds its routes in the
// main table alone, and none of the other.
// PREVENTS: a wrong reading of the kernel's flags, or a read the kernel does not
// filter as asked.
func TestIntegration_MainTable(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	require.NoError(t, netlink.LinkAdd(&netlink.Dummy{Name: "eth0"}))
	link, err := netlink.LinkByName("eth0")
	require.NoError(t, err)
	require.NoError(t, netlink.LinkSetUp(link))
	addr, err := netlink.ParseAddr("192.0.2.1/24")
	require.NoError(t, err)
	require.NoError(t, netlink.AddrAdd(link, addr))

	// Both protocols are wanted, so only the kernel can keep the static route out
	// of the read.
	table, err := OpenMainTable(func(protocol int) bool {
		return protocol == unix.RTPROT_DHCP || protocol == unix.RTPROT_STATIC
	})
	require.NoError(t, err)
	defer table.Close()

	_, dst, err := net.ParseCIDR("203.0.113.0/24")
	require.NoError(t, err)
	route := func(gateway string, protocol netlink.RouteProtocol) *netlink.Route {
		return &netlink.Route{Dst: dst, Gw: net.ParseIP(gateway), Priority: 100, Protocol: protocol}
	}
	require.NoError(t, netlink.RouteAdd(route("192.0.2.2", unix.RTPROT_DHCP)))
	require.NoError(t, netlink.RouteAppend(route("192.0.2.3", unix.RTPROT_DHCP)))
	require.NoError(t, netlink.RouteReplace(route("192.0.2.4", unix.RTPROT_STATIC)))
	otherTable := route("192.0.2.5", unix.RTPROT_DHCP)
	otherTable.Table = 1001
	require.NoError(t, netlink.RouteAdd(otherTable))

	require.NoError(t, table.AwaitLinkChanges())
	require.NoError(t, table.ReadRoutes(false, unix.RTPROT_DHCP))
	var got tableRecorder
	for got.ended == 0 {
		require.NoError(t, table.Receive(5*time.Second, &got))
	}
	require.NoError(t, got.readErr)

	type change struct {
		gateway   string
		protocol  int
		placement Placement
	}
	changes := make([]change, 0, len(got.changed))
	for _, ev := range got.changed {
		changes = append(changes, change{ev.NextHop.String(), ev.Protocol, ev.Placement})
	}
	require.Equal(t, []change{
		{"192.0.2.2", unix.RTPROT_DHCP, PlacementFirst},
		{"192.0.2.3", unix.RTPROT_DHCP, PlacementLast},
		{"192.0.2.4", unix.RTPROT_STATIC, PlacementReplaces},
	}, changes)
	require.Len(t, got.listed, 1, "the static route is not listed")
	require.Equal(t, netip.MustParseAddr("192.0.2.3"), got.listed[0].NextHop)

	err = nil
	for err == nil {
		err = table.Receive(100*time.Millisecond, &got)
	}
	require.ErrorIs(t, err, ErrNoMessage, "a wait that ends is no failure of the table")
}

// VALIDATES: a watcher that was subscribed once keeps trying after more refusals
// than end a first subscription, reports only the first of them, and subscribes
// again.
// PREVENTS: a short lack of descriptors ending route monitoring until a restart.
func TestKeepSubscribedOutlastsAnOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const refusals = 3 * subscribeSetupTries
		w := New()
		reports := 0
		w.errCb = func(error) { reports++ }
		calls := 0
		w.keepSubscribed(func() error {
			calls++
			switch {
			case calls == 1:
				return nil
			case calls <= 1+refusals:
				return errors.New("too many open files")
			}
			w.Stop()
			return nil
		})
		require.Equal(t, refusals+2, calls)
		require.Equal(t, subscribeSetupTries, reports)
	})
}
