//go:build linux

// Design: docs/architecture/fib/README.md -- the routes the kernel still holds
// Overview: forwarding_held.go -- heldForwardingState asks through this listing
// Related: nexthop_object_linux.go -- rawNexthopNetlinkOps, the raw dumps

package fibkernel

import (
	"encoding/binary"
	"fmt"
	"net/netip"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/nldump"
)

// kernelForwardingReader reads the kernel's routes over sockets of its own.
type kernelForwardingReader struct {
	backend *netlinkBackend
	raw     *rawNexthopNetlinkOps
}

// openForwardingReader opens the listing without newBackend, which writes the
// MPLS guard rules: a question about the kernel changes nothing in it. Its
// close does not run the backend's, which removes the private MPLS routes a
// running fib-kernel uses.
func openForwardingReader() (forwardingReader, error) {
	handle, err := netlink.NewHandle()
	if err != nil {
		return nil, fmt.Errorf("netlink socket unavailable: %w", err)
	}
	raw := newRawNexthopNetlinkOps()
	return &kernelForwardingReader{backend: &netlinkBackend{handle: handle, nhOps: raw}, raw: raw}, nil
}

func (r *kernelForwardingReader) listZeRoutes() ([]installedRoute, error) {
	return r.backend.listZeRoutes()
}

func (r *kernelForwardingReader) close() {
	r.raw.close()
	r.backend.handle.Close()
}

// listTableRoutes reads the raw route messages, because the netlink library
// drops the encapsulation of a redirect: it has no decoder for that type, so a
// redirect would read as an ordinary device route.
func (r *kernelForwardingReader) listTableRoutes(want map[routeKey]struct{}) ([]tableRoute, error) {
	var routes []tableRoute
	objects := make(map[int]uint32)
	for _, family := range []uint8{unix.AF_INET, unix.AF_INET6} {
		msgs, err := nldump.Complete(func() ([][]byte, error) {
			req := r.raw.newRequest(unix.RTM_GETROUTE, unix.NLM_F_DUMP)
			req.AddData(&nl.RtMsg{Family: family, Table: unix.RT_TABLE_UNSPEC})
			return req.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWROUTE)
		})
		if err != nil {
			return nil, fmt.Errorf("route list: %w", err)
		}
		for _, msg := range msgs {
			route, object, listed, parseErr := parseTableRoute(msg)
			if parseErr != nil {
				return nil, parseErr
			}
			if !listed {
				continue
			}
			if _, asked := want[route.key]; !asked {
				continue
			}
			if object != 0 {
				objects[len(routes)] = object
			}
			routes = append(routes, route)
		}
	}
	if len(objects) == 0 {
		return routes, nil
	}

	dumped, err := r.raw.DumpNexthops()
	if err != nil {
		return nil, fmt.Errorf("nexthop list: %w", err)
	}
	byID := make(map[uint32]*dumpedNexthop, len(dumped))
	for i := range dumped {
		byID[dumped[i].id] = &dumped[i]
	}
	for i, object := range objects {
		applyNexthopObject(&routes[i], object, byID)
	}
	return routes, nil
}

// parseTableRoute reads one RTM_NEWROUTE message. object is the nexthop object
// the route uses, 0 for a route that carries its own next hops. listed is false
// for a message that is no route of a table: a truncated one, or a cached copy.
func parseTableRoute(msg []byte) (route tableRoute, object uint32, listed bool, err error) {
	if len(msg) < unix.SizeofRtMsg {
		return tableRoute{}, 0, false, nil
	}
	header := nl.DeserializeRtMsg(msg)
	if header.Flags&unix.RTM_F_CLONED != 0 {
		return tableRoute{}, 0, false, nil
	}
	attrs, err := nl.ParseRouteAttr(msg[unix.SizeofRtMsg:])
	if err != nil {
		return tableRoute{}, 0, false, fmt.Errorf("parse route attributes: %w", err)
	}

	destination := netip.IPv6Unspecified()
	if header.Family == unix.AF_INET {
		destination = netip.IPv4Unspecified()
	}
	table := uint32(header.Table)
	single := tableHop{dead: header.Flags&unix.RTNH_F_DEAD != 0}
	var several []tableHop
	for i := range attrs {
		value := attrs[i].Value
		switch attrs[i].Attr.Type & nlattrTypeMask {
		case unix.RTA_DST:
			if addr, ok := netip.AddrFromSlice(value); ok {
				destination = addr
			}
		case unix.RTA_TABLE:
			if len(value) >= 4 {
				table = binary.NativeEndian.Uint32(value)
			}
		case unix.RTA_PRIORITY:
			if len(value) >= 4 {
				route.priority = binary.NativeEndian.Uint32(value)
			}
		case unix.RTA_ENCAP_TYPE:
			single.redirects = isRedirectEncap(value)
		case unix.RTA_MULTIPATH:
			several, err = parseMultipathHops(value)
			if err != nil {
				return tableRoute{}, 0, false, err
			}
		case attrNexthopID:
			if len(value) >= 4 {
				object = binary.NativeEndian.Uint32(value)
			}
		}
	}

	prefix := netip.PrefixFrom(destination, int(header.Dst_len))
	if !prefix.IsValid() {
		return tableRoute{}, 0, false, nil
	}
	route.key = routeKey{prefix: prefix.String(), table: table}
	// A local route delivers to the router itself, which is how a table holds
	// the address of an interface that has no wider subnet.
	route.discards = header.Type != unix.RTN_UNICAST && header.Type != unix.RTN_LOCAL
	route.hops = several
	if several == nil {
		route.hops = []tableHop{single}
	}
	return route, object, true, nil
}

// parseMultipathHops reads the rtnexthop records of an RTA_MULTIPATH, each a
// fixed header with its own attributes behind it.
func parseMultipathHops(value []byte) ([]tableHop, error) {
	hops := make([]tableHop, 0, 2)
	for len(value) >= unix.SizeofRtNexthop {
		size := int(binary.NativeEndian.Uint16(value[0:2]))
		if size < unix.SizeofRtNexthop {
			return nil, fmt.Errorf("parse route next hops: record of %d bytes, shorter than its header", size)
		}
		if size > len(value) {
			return nil, fmt.Errorf("parse route next hops: record of %d bytes in %d", size, len(value))
		}
		hop := tableHop{dead: value[2]&unix.RTNH_F_DEAD != 0}
		attrs, err := nl.ParseRouteAttr(value[unix.SizeofRtNexthop:size])
		if err != nil {
			return nil, fmt.Errorf("parse route next hop attributes: %w", err)
		}
		for i := range attrs {
			if attrs[i].Attr.Type&nlattrTypeMask == unix.RTA_ENCAP_TYPE {
				hop.redirects = isRedirectEncap(attrs[i].Value)
			}
		}
		hops = append(hops, hop)
		// The kernel pads each record to a multiple of four bytes.
		value = value[min((size+unix.RTNH_ALIGNTO-1)&^(unix.RTNH_ALIGNTO-1), len(value)):]
	}
	return hops, nil
}

func isRedirectEncap(value []byte) bool {
	return len(value) >= 2 && binary.NativeEndian.Uint16(value) == lwtunnelEncapNextTable
}

// applyNexthopObject gives a route the next hops of the object it uses. An
// object the kernel no longer lists forwards nothing.
func applyNexthopObject(route *tableRoute, object uint32, byID map[uint32]*dumpedNexthop) {
	nexthop, found := byID[object]
	if !found {
		route.hops = nil
		return
	}
	if len(nexthop.group) == 0 {
		route.discards = route.discards || nexthop.blackhole
		route.hops = []tableHop{objectHop(nexthop)}
		return
	}
	route.hops = make([]tableHop, 0, len(nexthop.group))
	for _, member := range nexthop.group {
		if target, known := byID[member.id]; known {
			route.hops = append(route.hops, objectHop(target))
		}
	}
}

// objectHop reads one member object. A blackhole member delivers nothing, so it
// counts as dead beside the members that forward.
func objectHop(nexthop *dumpedNexthop) tableHop {
	return tableHop{
		dead:      nexthop.blackhole || nexthop.flags&unix.RTNH_F_DEAD != 0,
		redirects: nexthop.encapType == lwtunnelEncapNextTable,
	}
}
