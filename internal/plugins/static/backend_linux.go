// Design: docs/architecture/static-routes.md -- Linux kernel backend with multipath
// Related: doctor.go -- pre-flight readiness check for interface-only next-hops

//go:build linux

package static

import (
	"errors"
	"fmt"
	"net"
	"net/netip"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/rtproto"
)

const rtprotStatic = rtproto.Static

type netlinkStaticBackend struct {
	handle *netlink.Handle
}

// newStaticBackendForDataPlane creates the named-table routeBackend matching
// dataPlane, which MUST come from the configured primary data-plane selector.
// Under "kernel", it always uses the Linux kernel route backend regardless
// of whether a VPP connector exists. Under "vpp", it opens the VPP backend and
// returns an *opererr.Error naming doctorCodeVPPChannel if the channel cannot
// be opened; it NEVER falls back to the Linux kernel backend.
func newStaticBackendForDataPlane(dataPlane string) (routeBackend, error) {
	switch dataPlane {
	case dataPlaneKernel:
		return newKernelStaticBackend()
	case dataPlaneVPP:
		return newVPPStaticBackend()
	default:
		return nil, unrecognizedDataPlaneError(dataPlane)
	}
}

func newKernelStaticBackend() (routeBackend, error) {
	h, err := netlink.NewHandle()
	if err != nil {
		logger().Error("static: netlink handle failed", "error", err)
		return nil, fmt.Errorf("netlink socket unavailable: %w", err)
	}
	return &netlinkStaticBackend{handle: h}, nil
}

func (b *netlinkStaticBackend) applyRoute(r staticRoute) error {
	route, err := b.buildRoute(r)
	if err != nil {
		return err
	}
	return b.handle.RouteReplace(route)
}

// removeRoute deletes the route static installed for (table, prefix) at its
// metric, and names no next-hop. Static is the one writer of a named table and
// holds one route per (table, prefix), so the key is exact; naming the members
// would resolve each interface first, and a member whose device was deleted
// (a pppoe-client session that dropped) no longer resolves, which turned the
// removal of a route the kernel had already flushed into a failure.
//
// ESRCH is the kernel's answer for a route that is not there: when a device is
// deleted the kernel flushes every route through it, so the removal that
// follows finds nothing. The route is gone, which is what the removal asked
// for, so it is done (the precedent is the mpls context route removal in
// internal/plugins/fib/kernel/mplscontext_linux.go).
func (b *netlinkStaticBackend) removeRoute(r staticRoute) error {
	if r.Action == actionLocal {
		return b.removeLocalRoute(r)
	}
	key := r
	key.NextHops = nil
	route, err := b.buildRoute(key)
	if err != nil {
		return err
	}
	if err := b.handle.RouteDel(route); err != nil && !errors.Is(err, unix.ESRCH) {
		return fmt.Errorf("route %s table %d remove: %w", r.Prefix, r.Table, err)
	}
	return nil
}

// removeLocalRoute deletes a static RTN_LOCAL route. When r.LocalInterface
// still resolves, it deletes the route directly; when the interface is already
// gone (for example deleted before the route was withdrawn), it scans the table
// for matching static RTN_LOCAL routes by prefix and removes any that remain.
func (b *netlinkStaticBackend) removeLocalRoute(r staticRoute) error {
	if uint64(r.Table) > maxNetlinkInt {
		return fmt.Errorf("table %d exceeds %d, the largest this build can program through netlink", r.Table, maxNetlinkInt)
	}
	if err := validateRouteMetric(r.Metric, maxNetlinkInt); err != nil {
		return err
	}
	if idx, err := resolveNexthopIndex(r.LocalInterface); err == nil {
		route := buildLocalNetlinkRoute(r, idx)
		if err := b.handle.RouteDel(route); err != nil && !errors.Is(err, unix.ESRCH) {
			return fmt.Errorf("route %s table %d remove: %w", r.Prefix, r.Table, err)
		}
		return nil
	}
	fam := netlink.FAMILY_V6
	if r.Prefix.Addr().Is4() {
		fam = netlink.FAMILY_V4
	}
	filter := &netlink.Route{
		Table:    int(r.Table),
		Protocol: rtprotStatic,
		Type:     unix.RTN_LOCAL,
		Dst:      prefixToIPNet(r.Prefix),
	}
	const filterMask = netlink.RT_FILTER_TABLE | netlink.RT_FILTER_PROTOCOL | netlink.RT_FILTER_TYPE | netlink.RT_FILTER_DST
	routes, err := b.handle.RouteListFiltered(fam, filter, filterMask)
	if err != nil {
		return fmt.Errorf("route %s table %d list for remove: %w", r.Prefix, r.Table, err)
	}
	for i := range routes {
		if r.Metric != 0 && routes[i].Priority != int(r.Metric) {
			continue
		}
		if err := b.handle.RouteDel(&routes[i]); err != nil && !errors.Is(err, unix.ESRCH) {
			return fmt.Errorf("route %s table %d remove: %w", r.Prefix, r.Table, err)
		}
	}
	return nil
}

// buildLocalNetlinkRoute constructs the RTN_LOCAL netlink route for r bound to
// linkIndex. Linux IPv4 RTN_LOCAL routes carry RT_SCOPE_HOST, while Linux IPv6
// FIB6 local routes carry RT_SCOPE_UNIVERSE.
func buildLocalNetlinkRoute(r staticRoute, linkIndex int) *netlink.Route {
	scope := netlink.SCOPE_UNIVERSE
	if r.Prefix.Addr().Is4() {
		scope = netlink.SCOPE_HOST
	}
	return &netlink.Route{
		Dst:       prefixToIPNet(r.Prefix),
		Protocol:  rtprotStatic,
		Priority:  int(r.Metric),
		Table:     int(r.Table),
		Type:      unix.RTN_LOCAL,
		Scope:     scope,
		LinkIndex: linkIndex,
	}
}

func (b *netlinkStaticBackend) listRoutes() ([]installedStaticRoute, error) {
	routes, err := b.handle.RouteList(nil, netlink.FAMILY_ALL)
	if err != nil {
		return nil, fmt.Errorf("route list: %w", err)
	}

	var result []installedStaticRoute
	for i := range routes {
		if routes[i].Protocol != rtprotStatic {
			continue
		}
		if routes[i].Dst == nil {
			continue
		}
		tbl := uint32(routes[i].Table)
		if tbl == 254 {
			tbl = 0 // RT_TABLE_MAIN -> our internal representation
		}
		ir := installedStaticRoute{
			prefix: routes[i].Dst.String(),
			table:  tbl,
		}
		if routes[i].Gw != nil {
			ir.nextHop = routes[i].Gw.String()
		}
		result = append(result, ir)
	}
	return result, nil
}

// resolveNexthopIndex maps a logical nexthop interface name to its kernel
// ifindex through the shared iface resolver, so a static route's nexthop honors
// the os-name / mac-match selectors instead of assuming name == kernel device.
// For the common case (name == kernel device) the resolver returns the same
// index a direct LinkByName would, so existing configs are unaffected.
//
// The two failure messages an operator needs live in iface.ResolveLinuxIndex, which
// the FIB plugin calls for the same job on the main-table path
// (spec-fixit-static-interface-nexthops C-2).
func resolveNexthopIndex(name string) (int, error) {
	return iface.ResolveLinuxIndex(name)
}

func (b *netlinkStaticBackend) close() error {
	if b.handle != nil {
		b.handle.Close()
	}
	return nil
}

// buildRoute translates a staticRoute into the netlink route form.
//
// The Table and Metric bounds are not redundant with config validation:
// netlink.Route.Table and .Priority are Go ints, and the encoder emits the
// attribute only for positive values (route_linux.go:1058,1069), so a value
// that does not survive the conversion is silently dropped rather than
// rejected. Refuse to build such a route instead of installing it in the wrong
// table or at the wrong metric. See maxNetlinkInt in config.go.
func (b *netlinkStaticBackend) buildRoute(r staticRoute) (*netlink.Route, error) {
	if uint64(r.Table) > maxNetlinkInt {
		return nil, fmt.Errorf("table %d exceeds %d, the largest this build can program through netlink", r.Table, maxNetlinkInt)
	}
	if err := validateRouteMetric(r.Metric, maxNetlinkInt); err != nil {
		return nil, err
	}

	dst := prefixToIPNet(r.Prefix)

	route := &netlink.Route{
		Dst:      dst,
		Protocol: rtprotStatic,
		Priority: int(r.Metric),
		Table:    int(r.Table),
	}

	switch r.Action {
	case actionBlackhole:
		route.Type = unix.RTN_BLACKHOLE
		return route, nil
	case actionReject:
		route.Type = unix.RTN_UNREACHABLE
		return route, nil
	case actionLocal:
		idx, err := resolveNexthopIndex(r.LocalInterface)
		if err != nil {
			return nil, err
		}
		return buildLocalNetlinkRoute(r, idx), nil
	case actionNextTable:
		return nil, fmt.Errorf("route %s: next-table is supported only in the default table and network instances", r.Prefix)
	case actionForward:
		// handled below
	default:
		panic("BUG: static: invalid route action")
	}

	if len(r.NextHops) == 1 {
		nh := r.NextHops[0]
		if nh.Address.IsValid() {
			route.Gw = nh.Address.AsSlice()
		}
		if nh.Interface != "" {
			idx, err := resolveNexthopIndex(nh.Interface)
			if err != nil {
				return nil, err
			}
			route.LinkIndex = idx
		}
		return route, nil
	}

	var multipath []*netlink.NexthopInfo
	for _, nh := range r.NextHops {
		nhi := &netlink.NexthopInfo{
			Hops: int(nh.Weight) - 1,
		}
		if nh.Address.IsValid() {
			nhi.Gw = nh.Address.AsSlice()
		}
		if nh.Interface != "" {
			idx, err := resolveNexthopIndex(nh.Interface)
			if err != nil {
				return nil, err
			}
			nhi.LinkIndex = idx
		}
		multipath = append(multipath, nhi)
	}
	route.MultiPath = multipath

	return route, nil
}

func prefixToIPNet(p netip.Prefix) *net.IPNet {
	addr := p.Masked().Addr()
	bits := p.Bits()
	if addr.Is4() {
		ip := addr.As4()
		return &net.IPNet{
			IP:   net.IP(ip[:]),
			Mask: net.CIDRMask(bits, 32),
		}
	}
	ip := addr.As16()
	return &net.IPNet{
		IP:   net.IP(ip[:]),
		Mask: net.CIDRMask(bits, 128),
	}
}
