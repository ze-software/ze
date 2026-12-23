// Design: docs/architecture/core-design.md -- kernel route redistribution
// Overview: maintable.go -- what a MainTable delivers

//go:build linux

package routewatch

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/netip"
	"os"
	"syscall"
	"time"

	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"
)

const (
	// mainTableBufferBytes bounds the events the kernel queues while they are not
	// read. More than that are lost, which ErrEventsLost reports.
	mainTableBufferBytes = 8 << 20
	// loIfindex is the index of lo in every network namespace.
	loIfindex = 1
	// attrNexthopID is RTA_NH_ID of linux/rtnetlink.h, which x/sys/unix does not name.
	attrNexthopID = 30
	// skipNotifySetting is the net sysctl that hides the loss of IPv6 routes
	// dropped with their link (rt6_sync_down_dev).
	skipNotifySetting = "ipv6/route/skip_notify_on_dev_down"
)

// MainTable follows one routing table on one netlink socket: the main one, unless
// OpenTable names another. Route events, link changes and the answers of its own
// reads all arrive on that socket, so they have one order, and no event waits for a read to end: the kernel sends the
// next part of an answer only while the queue is at most half full
// (netlink_recvmsg).
//
// It is NOT safe for concurrent use, except Close. The caller MUST call Close.
type MainTable struct {
	sock   *nl.NetlinkSocket
	portID uint32
	// table is the kernel number of the table followed.
	table  uint32
	wanted func(protocol int) bool
	read   tableRead
}

// tableRead is the read under way, the zero value when there is none.
type tableRead struct {
	active bool
	seq    uint32
	ipv6   bool
	// mayMiss is set when an IPv6 route is, or may have been, removed during an
	// IPv6 read. When the tree changed, Linux starts its walk again from the root
	// and skips as many nodes as it had counted. With one of those gone, it skips
	// a node it had not reached, with no word of it (Linux v6.12,
	// fib6_dump_table). The IPv4 walk goes on from the address it had reached.
	mayMiss bool
	err     error
}

// OpenMainTable opens a MainTable in the network namespace of the calling thread.
// It delivers the routes of the protocols that wanted accepts.
func OpenMainTable(wanted func(protocol int) bool) (*MainTable, error) {
	return OpenTable(unix.RT_TABLE_MAIN, wanted)
}

// OpenTable is OpenMainTable for the table with this kernel number, such as that of
// a network instance. A table the kernel does not have reads as one with no routes,
// and its routes are followed once it has them.
func OpenTable(table uint32, wanted func(protocol int) bool) (*MainTable, error) {
	sock, err := nl.Subscribe(unix.NETLINK_ROUTE, unix.RTNLGRP_IPV4_ROUTE, unix.RTNLGRP_IPV6_ROUTE,
		unix.RTNLGRP_LINK, unix.RTNLGRP_IPV4_IFADDR, unix.RTNLGRP_IPV6_IFADDR, unix.RTNLGRP_NEXTHOP)
	if err != nil {
		return nil, fmt.Errorf("subscribe to netlink route and link changes: %w", err)
	}
	t := &MainTable{sock: sock, table: table, wanted: wanted}
	if err := t.configure(); err != nil {
		sock.Close()
		return nil, err
	}
	return t, nil
}

func (t *MainTable) configure() error {
	portID, err := t.sock.GetPid()
	if err != nil {
		return fmt.Errorf("read the netlink address of the route socket: %w", err)
	}
	t.portID = portID

	if err := t.sock.SetReceiveBufferSize(mainTableBufferBytes, true); err != nil {
		// Without CAP_NET_ADMIN, net.core.rmem_max limits the size.
		if err := t.sock.SetReceiveBufferSize(mainTableBufferBytes, false); err != nil {
			return fmt.Errorf("size the queue of the route socket: %w", err)
		}
	}

	// This makes the kernel read the table and the protocol of a request
	// (ip_valid_fib_dump_req). Linux before 4.20 does not have the option, and
	// answers every route of every table, of which deliverAnswer drops the rest.
	err = unix.SetsockoptInt(t.sock.GetFd(), unix.SOL_NETLINK, unix.NETLINK_GET_STRICT_CHK, 1)
	if err != nil && !errors.Is(err, unix.ENOPROTOOPT) {
		return fmt.Errorf("ask the kernel to filter route reads: %w", err)
	}
	return nil
}

// Close ends a Receive under way, which then answers an error. Safe for
// concurrent use.
func (t *MainTable) Close() {
	t.sock.Close()
}

// AwaitLinkChanges returns once the kernel has finished the link, address and
// next-hop changes that LinkChanged told of. Most are announced before their
// routes are dropped, and a read takes no lock (inet_dump_fib), so a read asked
// for on the announcement could still find those routes.
//
// The kernel announces a change and drops its routes under one hold of the RTNL
// lock, and it handles a request before sendto returns. So sending a request that
// needs that lock is enough, whatever the answer, which Receive drops.
// RTM_GETSTATS is one, and changes nothing. RTM_GETLINK takes the lock too,
// unless its filter is RTEXT_FILTER_NAME_ONLY (Linux v7.4, rtnl_getlink).
func (t *MainTable) AwaitLinkChanges() error {
	// struct if_stats_msg {
	//	__u8  family;       off 0
	//	__u8  pad1;         off 1
	//	__u16 pad2;         off 2
	//	__u32 ifindex;      off 4
	//	__u32 filter_mask;  off 8
	// };
	var body [12]byte
	binary.NativeEndian.PutUint32(body[4:], loIfindex)
	binary.NativeEndian.PutUint32(body[8:], 1<<(unix.IFLA_STATS_LINK_64-1))
	req := nl.NewNetlinkRequest(unix.RTM_GETSTATS, 0)
	req.AddRawData(body[:])
	if err := t.sock.Send(req); err != nil {
		return fmt.Errorf("wait for link changes under way: %w", err)
	}
	return nil
}

// ReadRoutes asks for the routes of the table of one address family that have
// protocol, or for every wanted one with ProtocolAny. Receive then delivers them,
// and ends with ReadEnded. The kernel accepts one read at a time, so the caller
// MUST NOT ask for another before that.
func (t *MainTable) ReadRoutes(ipv6 bool, protocol int) error {
	msg := &nl.RtMsg{Family: unix.AF_INET, Table: tableOctet(t.table)}
	if ipv6 {
		msg.Family = unix.AF_INET6
	}
	if protocol != ProtocolAny {
		msg.Protocol = uint8(protocol) //nolint:gosec // rtm_protocol is one octet
	}
	req := nl.NewNetlinkRequest(unix.RTM_GETROUTE, unix.NLM_F_DUMP)
	req.AddData(msg)
	if msg.Table == unix.RT_TABLE_COMPAT {
		req.AddData(nl.NewRtAttr(unix.RTA_TABLE, nl.Uint32Attr(t.table)))
	}
	t.read = tableRead{active: true, seq: req.Seq, ipv6: ipv6}
	if err := t.sock.Send(req); err != nil {
		t.read = tableRead{}
		return fmt.Errorf("ask the kernel for its routes: %w", err)
	}
	return nil
}

// Receive waits for the next messages and gives them to h. A wait of zero has no
// limit. ErrNoMessage and ErrEventsLost leave the MainTable in use. Any other
// error means that it is of no more use.
func (t *MainTable) Receive(wait time.Duration, h TableHandler) error {
	if wait > 0 {
		// The library keeps microseconds, and takes zero for no limit.
		wait = max(wait, time.Millisecond)
	}
	timeout := unix.NsecToTimeval(wait.Nanoseconds())
	if err := t.sock.SetReceiveTimeout(&timeout); err != nil {
		return fmt.Errorf("bound the wait for route changes: %w", err)
	}
	msgs, from, err := t.sock.Receive()
	if errors.Is(err, unix.EAGAIN) {
		return ErrNoMessage
	}
	if errors.Is(err, unix.ENOBUFS) {
		return ErrEventsLost
	}
	if err != nil {
		return fmt.Errorf("receive route changes: %w", err)
	}
	if from.Pid != nl.PidKernel {
		return nil
	}
	for i := range msgs {
		if err := t.deliver(&msgs[i], h); err != nil {
			return err
		}
	}
	return nil
}

func (t *MainTable) deliver(m *syscall.NetlinkMessage, h TableHandler) error {
	// The kernel addresses an answer to the socket that asked. The event of a
	// change carries the address of the program that made it, or none.
	if m.Header.Pid == t.portID {
		if !t.read.active {
			return nil // No read waits for it: the answer to AwaitLinkChanges.
		}
		if m.Header.Seq != t.read.seq {
			return nil // The answer to another request than the read under way.
		}
		return t.deliverAnswer(m, h)
	}
	switch m.Header.Type {
	case unix.RTM_NEWROUTE, unix.RTM_DELROUTE:
		return t.deliverChange(m, h)
	// The changes for which fib_table_flush drops IPv4 routes. It announces only
	// those whose preferred source address went. Linux v6.12 and v7.3:
	//
	//   - RTM_NEWLINK: a link went down or lost its carrier, or joined a VRF
	//     (fib_netdev_event, nh_netdev_event). netif_close_many sends it before
	//     the routes are dropped. The nexthop objects of the link go too, with no
	//     RTM_DELNEXTHOP (nexthop_flush_dev).
	//   - RTM_DELLINK: unregister_netdevice_many_notify sends it after.
	//   - RTM_DELADDR of an IPv4 address: the last one of a link went
	//     (fib_inetaddr_event). __inet_del_ifa sends it before. It drops no IPv6
	//     route.
	//   - RTM_DELNEXTHOP: a nexthop object went, and the routes that use it with
	//     it (__remove_nexthop_fib). remove_nexthop sends it before.
	//
	// The RTM_DELADDR of an IPv6 address tells of IPv6 losses alone.
	case unix.RTM_DELADDR:
		if len(m.Data) > 0 && m.Data[0] == unix.AF_INET6 {
			t.ipv6AddressRemoved(h)
			return nil
		}
		h.LinkChanged(false)
	case unix.RTM_NEWLINK, unix.RTM_DELLINK, unix.RTM_DELNEXTHOP:
		hidden := hidesIPv6Losses()
		if hidden && t.read.ipv6 {
			t.read.mayMiss = true
		}
		h.LinkChanged(hidden)
	}
	return nil
}

// ipv6AddressRemoved handles the removal of an IPv6 address. It can be the only
// word that a link stopped carrying IPv6: a write of 1 to its disable_ipv6 drops
// the IPv6 routes of the link and then its addresses, and sends no link message
// (Linux v7.3, addrconf_ifdown). Those routes have events of their own unless
// skipNotifySetting hides them. A route that uses a nexthop object is not dropped
// then (fib6_ifdown), so nexthop_compat_mode has no part in this.
//
// A link without an IPv6 address sends nothing at all, so a loss there stays
// unknown until another change calls for an IPv6 read.
func (t *MainTable) ipv6AddressRemoved(h TableHandler) {
	if !settingIs(skipNotifySetting, '1') {
		return
	}
	if t.read.ipv6 {
		t.read.mayMiss = true
	}
	h.LinkChanged(true)
}

// hidesIPv6Losses reports whether the kernel is set to send no event for some of
// the IPv6 routes a link or nexthop change drops: those of a link that went down
// (rt6_sync_down_dev), or those of a nexthop object (__remove_nexthop_fib). The
// setting can change at any time, so it is read for each change.
func hidesIPv6Losses() bool {
	return settingIs(skipNotifySetting, '1') || settingIs("ipv4/nexthop_compat_mode", '0')
}

// settingIs reports whether the net sysctl name has the one-digit value. A kernel
// that lacks it always sends the events. One that cannot be read may have it, and
// a read too many is better than a loss not noticed.
func settingIs(name string, value byte) bool {
	data, err := os.ReadFile("/proc/sys/net/" + name) //nolint:gosec // name is one of the constants hidesIPv6Losses passes
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	// refuse-by-default: guards hidesIPv6Losses -- true makes it report hidden losses, which costs a read and withdraws nothing by itself
	if err != nil {
		return true
	}
	return len(data) > 0 && data[0] == value
}

// deliverChange handles an RTM_NEWROUTE or RTM_DELROUTE event. On a router whose
// main table Ze fills, nearly all of them are of Ze's own routes, so those are
// dropped on the header alone, except a replacement.
//
// The removal of a route that is not delivered can still make an IPv6 read under
// way miss another one, so mayMiss is set before any route is dropped.
func (t *MainTable) deliverChange(m *syscall.NetlinkMessage, h TableHandler) error {
	header, ok := t.followedRoute(m.Data)
	// refuse-by-default: guards Receive -- it ends the MainTable on an error, and an event of another table is none
	if !ok {
		return nil
	}
	ipv6 := header.Family == unix.AF_INET6
	removal := m.Header.Type == unix.RTM_DELROUTE
	if removal && ipv6 && t.read.ipv6 {
		t.read.mayMiss = true
	}
	if limitedToSource(header) {
		return nil
	}
	if removal {
		if !t.wanted(int(header.Protocol)) {
			return nil
		}
		ev, err := parseRoute(m.Data)
		if err != nil {
			return err
		}
		ev.Action = ActionRemove
		h.RouteChanged(ev)
		return nil
	}
	placement := placeOf(m.Header.Flags, ipv6)
	if placement != PlacementReplaces && !t.wanted(int(header.Protocol)) {
		return nil
	}
	ev, err := parseRoute(m.Data)
	if err != nil {
		return err
	}
	ev.Placement = placement
	h.RouteChanged(ev)
	return nil
}

func (t *MainTable) deliverAnswer(m *syscall.NetlinkMessage, h TableHandler) error {
	if m.Header.Flags&unix.NLM_F_DUMP_INTR != 0 {
		t.read.err = nl.ErrDumpInterrupted
	}
	switch m.Header.Type {
	case unix.NLMSG_DONE, unix.NLMSG_ERROR:
		read := t.read
		t.read = tableRead{}
		if err := answerError(m.Data); err != nil {
			read.err = err
		}
		h.ReadEnded(read.mayMiss, read.err)
	case unix.RTM_NEWROUTE:
		header, ok := t.followedRoute(m.Data)
		// refuse-by-default: guards Receive -- it ends the MainTable on an error, and Linux before 4.20 lists the routes of every table
		if !ok {
			return nil
		}
		if (header.Family == unix.AF_INET6) != t.read.ipv6 {
			// A kernel started without IPv6 answers with what it has.
			return nil
		}
		if limitedToSource(header) {
			return nil
		}
		if !t.wanted(int(header.Protocol)) {
			return nil
		}
		ev, err := parseRoute(m.Data)
		if err != nil {
			return err
		}
		h.RouteListed(ev)
	}
	return nil
}

// answerError returns the error an NLMSG_DONE or NLMSG_ERROR carries, nil for
// none. The kernel creates the IPv4 main table, and each table with a number of its
// own, with the first route. It answers ENOENT until then: the table has no route.
func answerError(data []byte) error {
	if len(data) < 4 {
		return nil // NLMSG_DONE may have no payload, which is no error.
	}
	code := int32(binary.NativeEndian.Uint32(data)) //nolint:gosec // the payload starts with a signed errno
	if code == 0 {
		return nil
	}
	errno := unix.Errno(-code)
	if errors.Is(errno, unix.ENOENT) {
		return nil
	}
	return errno
}

// followedRoute returns the header of a route message. It answers false when the
// message is not about an IPv4 or IPv6 route of the table followed, or is about a
// cached copy of one. For a table whose number fits in one octet, such as main, the
// header alone decides.
func (t *MainTable) followedRoute(data []byte) (*nl.RtMsg, bool) {
	if len(data) < unix.SizeofRtMsg {
		return nil, false
	}
	header := nl.DeserializeRtMsg(data)
	if header.Family != unix.AF_INET && header.Family != unix.AF_INET6 {
		return nil, false
	}
	if header.Table != tableOctet(t.table) {
		return nil, false
	}
	if header.Table == unix.RT_TABLE_COMPAT {
		table, named := tableAttr(data[unix.SizeofRtMsg:])
		if !named {
			return nil, false
		}
		if table != t.table {
			return nil, false
		}
	}
	return header, header.Flags&unix.RTM_F_CLONED == 0
}

// tableOctet returns what rtm_table holds for a table. A number that needs more than
// one octet stands in the attribute RTA_TABLE, and the octet is RT_TABLE_COMPAT.
func tableOctet(table uint32) uint8 {
	if table > math.MaxUint8 {
		return unix.RT_TABLE_COMPAT
	}
	return uint8(table)
}

// tableAttr returns the RTA_TABLE of a route message, whose attributes are attrs. It
// answers false when there is none. It allocates nothing, because it runs for each
// change of a route in any table with a high number.
//
//	struct rtattr {
//		unsigned short rta_len;   off 0, this header with the value
//		unsigned short rta_type;  off 2
//	};                            the value follows, from off 4, padded to 4 octets
func tableAttr(attrs []byte) (uint32, bool) {
	for len(attrs) >= unix.SizeofRtAttr {
		length := int(binary.NativeEndian.Uint16(attrs))
		if length < unix.SizeofRtAttr {
			return 0, false
		}
		if length > len(attrs) {
			return 0, false
		}
		if binary.NativeEndian.Uint16(attrs[2:]) == unix.RTA_TABLE {
			if length < unix.SizeofRtAttr+4 {
				return 0, false
			}
			return binary.NativeEndian.Uint32(attrs[unix.SizeofRtAttr:]), true
		}
		attrs = attrs[min((length+3)&^3, len(attrs)):]
	}
	return 0, false
}

// limitedToSource reports whether the route carries only the packets from a source
// prefix (`ip -6 route add P from S`, on a kernel with CONFIG_IPV6_SUBTREES). A
// RouteEvent cannot say so, and without the source it would read as a route for
// every packet, so such a route is not delivered. An IPv4 route never has one.
func limitedToSource(header *nl.RtMsg) bool {
	return header.Src_len != 0
}

// placeOf reads the flags of an RTM_NEWROUTE event. They are the kernel's own
// account of the insertion, not a copy of the request's flags (Linux v6.12,
// fib_table_insert and fib6_add_rt2node). A new IPv4 route goes before the others
// of its TOS and metric unless it is appended. A new IPv6 route goes after them.
func placeOf(flags uint16, ipv6 bool) Placement {
	if flags&unix.NLM_F_REPLACE != 0 {
		return PlacementReplaces
	}
	if ipv6 {
		return PlacementLast
	}
	if flags&unix.NLM_F_APPEND != 0 {
		return PlacementLast
	}
	return PlacementFirst
}

// parseRoute converts a route message that followedRoute accepted to an add event
// of no placement.
//
//	struct rtmsg {
//		__u8  rtm_family;    off 0
//		__u8  rtm_dst_len;   off 1
//		__u8  rtm_src_len;   off 2
//		__u8  rtm_tos;       off 3
//		__u8  rtm_table;     off 4
//		__u8  rtm_protocol;  off 5
//		__u8  rtm_scope;     off 6
//		__u8  rtm_type;      off 7
//		__u32 rtm_flags;     off 8
//	};                           struct rtattr attributes follow, from off 12
func parseRoute(data []byte) (RouteEvent, error) {
	header := nl.DeserializeRtMsg(data)
	attrs, err := nl.ParseRouteAttr(data[unix.SizeofRtMsg:])
	if err != nil {
		return RouteEvent{}, fmt.Errorf("parse a route message: %w", err)
	}
	ev := RouteEvent{
		Protocol: int(header.Protocol),
		TableID:  uint32(header.Table),
		Action:   ActionAdd,
	}
	// A default route has no RTA_DST.
	dst := netip.IPv6Unspecified()
	ipv4 := header.Family == unix.AF_INET
	if ipv4 {
		dst = netip.IPv4Unspecified()
		ev.TOS = header.Tos
		ev.IPv4.Type = header.Type
		ev.IPv4.Scope = header.Scope
	}
	for _, attr := range attrs {
		switch attr.Attr.Type {
		case unix.RTA_DST:
			addr, ok := netip.AddrFromSlice(attr.Value)
			if !ok {
				return RouteEvent{}, fmt.Errorf("parse a route message: destination of %d octets", len(attr.Value))
			}
			dst = addr
		case unix.RTA_TABLE:
			if ev.TableID, err = attrUint32(attr); err != nil {
				return RouteEvent{}, err
			}
		case unix.RTA_GATEWAY:
			ev.NextHop = addressOf(attr.Value)
		case unix.RTA_PREFSRC:
			if ipv4 {
				ev.IPv4.Source = addressOf(attr.Value)
			}
		case unix.RTA_METRICS:
			if ipv4 {
				ev.IPv4.Metrics = string(attr.Value)
			}
		case unix.RTA_OIF:
			index, err := attrUint32(attr)
			if err != nil {
				return RouteEvent{}, err
			}
			ev.OutIfindex = int(index)
		case unix.RTA_PRIORITY:
			if ev.Metric, err = attrUint32(attr); err != nil {
				return RouteEvent{}, err
			}
		case attrNexthopID:
			if ev.NexthopID, err = attrUint32(attr); err != nil {
				return RouteEvent{}, err
			}
		case unix.RTA_MULTIPATH:
			hops, err := parseHops(attr.Value)
			if err != nil {
				return RouteEvent{}, err
			}
			ev.Multipath = &hops
		}
	}
	ev.Prefix = netip.PrefixFrom(dst, int(header.Dst_len))
	if !ev.Prefix.IsValid() {
		return RouteEvent{}, fmt.Errorf("parse a route message: %s has no prefix of length %d", dst, header.Dst_len)
	}
	return ev, nil
}

func attrUint32(attr syscall.NetlinkRouteAttr) (uint32, error) {
	if len(attr.Value) < 4 {
		return 0, fmt.Errorf("parse a route message: attribute %d has %d octets, want 4", attr.Attr.Type, len(attr.Value))
	}
	return binary.NativeEndian.Uint32(attr.Value), nil
}

// parseHops reads an RTA_MULTIPATH attribute: one struct rtnexthop for each hop,
// followed by the attributes of that hop, and padded to 4 octets.
//
//	struct rtnexthop {
//		unsigned short rtnh_len;      off 0, the hop with its attributes
//		unsigned char  rtnh_flags;    off 2
//		unsigned char  rtnh_hops;     off 3
//		int            rtnh_ifindex;  off 4
//	};                                    struct rtattr attributes follow, from off 8
func parseHops(data []byte) ([]Hop, error) {
	var hops []Hop
	for len(data) >= unix.SizeofRtNexthop {
		header := nl.DeserializeRtNexthop(data).RtNexthop
		length := int(header.Len)
		if length < unix.SizeofRtNexthop {
			return nil, fmt.Errorf("parse a multipath route: next hop of %d octets", length)
		}
		if length > len(data) {
			return nil, fmt.Errorf("parse a multipath route: next hop of %d octets in %d", length, len(data))
		}
		attrs, err := nl.ParseRouteAttr(data[unix.SizeofRtNexthop:length])
		if err != nil {
			return nil, fmt.Errorf("parse a multipath route: %w", err)
		}
		hop := Hop{OutIfindex: int(header.Ifindex)}
		for _, attr := range attrs {
			if attr.Attr.Type == unix.RTA_GATEWAY {
				hop.NextHop = addressOf(attr.Value)
			}
		}
		hops = append(hops, hop)
		padded := (length + 3) &^ 3
		data = data[min(padded, len(data)):]
	}
	return hops, nil
}

// addressOf converts an address attribute, invalid when it is not an address.
func addressOf(value []byte) netip.Addr {
	addr, ok := netip.AddrFromSlice(value)
	// refuse-by-default: guards parseRoute -- it delivers the invalid Addr as a route that names no address
	if !ok {
		return netip.Addr{}
	}
	return addr.Unmap()
}
