// Design: docs/architecture/iface/management.md -- When a router is lost
// Overview: ifacenetlink.go -- package hub
// Related: held_routes_linux.go -- openRouteList and deviceRoutes, which ask the kernel
// Related: monitor_router_linux.go -- the changes of the same routes

//go:build linux

package ifacenetlink

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// The interface component finds the capability by type assertion, which says nothing when
// a method is missing.
var _ iface.RouterBackend = (*netlinkBackend)(nil)

// routeExpiryUnit is the unit of the lifetime in struct rta_cacheinfo: a clock tick of user
// space, of which Linux has 100 in a second on every architecture Ze runs on.
const routeExpiryUnit = 10 * time.Millisecond

// defaultRoute is one IPv6 default route as a message of the kernel has it. The netlink library
// reads no lifetime, so this reads the message itself.
type defaultRoute struct {
	table  uint32
	metric uint32
	proto  uint8
	left   time.Duration
	hops   []routeHop
}

// routeHop is one next hop. gateway is not valid for a route with none.
type routeHop struct {
	index   int
	gateway netip.Addr
}

// ListDefaultRoutes asks for the routes of the device alone. A router with a full table would
// send a million of them.
func (b *netlinkBackend) ListDefaultRoutes(device string, table uint32) ([]iface.DefaultRoute, error) {
	if err := iface.ValidateIfaceName(device); err != nil {
		return nil, fmt.Errorf("list the default routes of %q: %w", device, err)
	}
	wanted := unix.RT_TABLE_MAIN
	if table != 0 {
		id, err := instanceTable(table)
		if err != nil {
			return nil, err
		}
		wanted = id
	}
	link, err := netlink.LinkByName(device)
	if err != nil {
		return nil, fmt.Errorf("iface: list the default routes of %q: %w", device, linkLookupError(err))
	}
	handle, err := openRouteList()
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	index := link.Attrs().Index
	messages, err := deviceRoutes(handle, index, unix.AF_INET6)
	if err != nil {
		return nil, fmt.Errorf("iface: list the default routes of %q: %w", device, err)
	}
	var routes []iface.DefaultRoute
	for _, message := range messages {
		route, isDefault, err := readDefaultRoute(message)
		if err != nil {
			return nil, err
		}
		if !isDefault {
			continue
		}
		if int(route.table) != wanted {
			continue
		}
		for _, hop := range route.hops {
			if hop.index != index {
				continue
			}
			held := iface.DefaultRoute{Metric: route.metric, Proto: rtproto.Proto(route.proto), Left: route.left}
			if hop.gateway.IsValid() {
				held.Gateway = hop.gateway.String()
			}
			routes = append(routes, held)
		}
	}
	return routes, nil
}

// readDefaultRoute reads the message of one route. It answers false for any route but an IPv6
// default route that forwards, such as the unreachable one of a network instance.
func readDefaultRoute(message []byte) (route defaultRoute, isDefault bool, err error) {
	if len(message) < unix.SizeofRtMsg {
		return defaultRoute{}, false, fmt.Errorf("iface: the kernel answered a route of %d octets", len(message))
	}
	header := nl.DeserializeRtMsg(message)
	if header.Family != unix.AF_INET6 {
		return defaultRoute{}, false, nil
	}
	if header.Dst_len != 0 {
		return defaultRoute{}, false, nil
	}
	if header.Type != unix.RTN_UNICAST {
		return defaultRoute{}, false, nil
	}
	if header.Flags&unix.RTM_F_CLONED != 0 {
		return defaultRoute{}, false, nil
	}
	attrs, err := nl.ParseRouteAttrAsMap(message[unix.SizeofRtMsg:])
	if err != nil {
		return defaultRoute{}, false, fmt.Errorf("iface: read a default route of the kernel: %w", err)
	}
	route = defaultRoute{table: uint32(header.Table), proto: header.Protocol, left: timeLeft(attrs)}
	if value := attrs[unix.RTA_TABLE].Value; len(value) == 4 {
		route.table = binary.NativeEndian.Uint32(value)
	}
	if value := attrs[unix.RTA_PRIORITY].Value; len(value) == 4 {
		route.metric = binary.NativeEndian.Uint32(value)
	}
	if value := attrs[unix.RTA_OIF].Value; len(value) == 4 {
		route.hops = append(route.hops, routeHop{index: readIndex(value), gateway: gatewayOf(attrs)})
	}
	for hop := range routeHops(attrs) {
		route.hops = append(route.hops, routeHop{index: readIndex(hop[4:unix.SizeofRtNexthop]), gateway: gatewayOf(hopAttrs(hop))})
	}
	return route, true, nil
}

func gatewayOf(attrs routeAttrs) netip.Addr {
	gateway, _ := netip.AddrFromSlice(attrs[unix.RTA_GATEWAY].Value)
	return gateway
}

// timeLeft answers the time until the route ends, the third number of struct rta_cacheinfo. It
// is negative for one that ended, and 0 for one with no end.
func timeLeft(attrs routeAttrs) time.Duration {
	info := attrs[unix.RTA_CACHEINFO].Value
	if len(info) < 12 {
		return 0
	}
	return time.Duration(int32(binary.NativeEndian.Uint32(info[8:]))) * routeExpiryUnit //nolint:gosec // the kernel writes a signed number
}
