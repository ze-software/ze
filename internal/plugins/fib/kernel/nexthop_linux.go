// Design: docs/architecture/core-design.md -- Linux kernel rich route programming
// Related: richroute.go -- RichRoute struct and richRouteBackend interface
// Related: backend_linux.go -- base netlinkBackend

//go:build linux

package fibkernel

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// maxNetlinkInt is the largest value this build can carry in one of the
// netlink library int-typed route fields (netlink.Route.Table, .Priority). On a
// 32-bit build a uint32 above MaxInt32 turns negative there and the encoder
// drops the attribute silently; the bound turns that into an error. On the
// 64-bit targets Ze ships it is above every uint32 and never bites.
const maxNetlinkInt = uint64(math.MaxInt)

func (n *netlinkBackend) addRichRoute(r RichRoute) error {
	route, err := buildInstallRoute(r, &n.srv6Patch)
	if err != nil {
		return err
	}
	// The kernel refuses a label the table has no room for, and its table is
	// empty by default. Repair that before the push route goes in, not after
	// (labelspace_linux.go).
	if needsLabelSpace(r) {
		ensureLabelSpace()
	}
	return wrapSEG6InstallError(r.Prefix, route, n.handle.RouteAdd(route))
}

func (n *netlinkBackend) delRichRoute(prefix netip.Prefix, tableID uint32) (bool, error) {
	route, err := ownedRouteKey(prefix.String(), tableID)
	if err != nil {
		return false, err
	}
	return delOwnedRoute(n.handle, route)
}

func (n *netlinkBackend) replaceRichRoute(r RichRoute) error {
	route, err := buildInstallRoute(r, &n.srv6Patch)
	if err != nil {
		return err
	}
	// The same repair as addRichRoute: a replace is the first programming of a
	// label just as often as an add is (labelspace_linux.go).
	if needsLabelSpace(r) {
		ensureLabelSpace()
	}
	return wrapSEG6InstallError(r.Prefix, route, n.replaceOwnedRoute(route))
}

// routeHasSEG6Encap reports whether route or any of its multipath members
// carries a Linux seg6 lwtunnel encapsulation. Checking the built
// netlink route ensures routes that dropped Encap (such as discard routes) are never
// misclassified as SEG6 installs.
func routeHasSEG6Encap(route *netlink.Route) bool {
	if route == nil {
		return false
	}
	if _, ok := route.Encap.(*netlink.SEG6Encap); ok {
		return true
	}
	for _, member := range route.MultiPath {
		if member == nil {
			continue
		}
		if _, ok := member.Encap.(*netlink.SEG6Encap); ok {
			return true
		}
	}
	return false
}

// wrapSEG6InstallError turns a kernel EOPNOTSUPP on a netlink route carrying
// SEG6 encapsulation into an operator error naming the prefix,
// CONFIG_IPV6_SEG6_LWTUNNEL, that the route was not installed, and ze doctor.
// Routes without SEG6 encapsulation (such as MPLS, plain IP, or discard routes)
// and other errnos pass through unchanged.
func wrapSEG6InstallError(prefix netip.Prefix, route *netlink.Route, err error) error {
	if err == nil {
		return nil
	}
	if _, partial := errors.AsType[*supersededDeleteError](err); partial {
		return err
	}
	if !routeHasSEG6Encap(route) {
		return err
	}
	if !errors.Is(err, unix.EOPNOTSUPP) {
		return err
	}
	var problem textbuf.Buffer
	problem.Str("SRv6 Service SID route for ").Prefix(prefix).
		Str(" was not installed: kernel has no SRv6 encapsulation")
	return opererr.Wrap(
		err,
		problem.String(),
		"The running Linux kernel lacks CONFIG_IPV6_SEG6_LWTUNNEL, so lwtunnel refused the seg6 encap route. Run Ze's kernel or a kernel built with CONFIG_IPV6_SEG6_LWTUNNEL, then confirm with ze doctor",
		"ze doctor",
	)
}

func needsLabelSpace(r RichRoute) bool {
	if len(r.Labels) > 0 {
		return true
	}
	for i := range r.ECMPPaths {
		if len(r.ECMPPaths[i].Labels) > 0 {
			return true
		}
	}
	return false
}

// buildRichRoute translates a RichRoute into the netlink route form.
//
// RTA_PRIORITY comes from routePriority(r.Distance, r.Metric): when a route
// carries an administrative distance from sysrib, that distance becomes the
// kernel metric (matching FRR), keeping Ze routes out of Linux's default
// IPv4 (0) and IPv6 (1024) slots. Priority and TableID are bounded before
// conversion because netlink.Route carries both in a Go int and the encoder
// emits RTA_PRIORITY / RTA_TABLE only for positive values
// (vendor/github.com/vishvananda/netlink/route_linux.go:1058,1069). A value
// that does not survive the conversion would otherwise be dropped without an
// error, installing the route in RT_TABLE_MAIN at the kernel default metric
// instead of where the routing protocol put it. On the 64-bit targets Ze ships
// the bound is above every uint32 and never bites.
func buildRichRoute(r RichRoute) (*netlink.Route, error) {
	priority := routePriority(r.Distance, r.Metric)
	if uint64(priority) > maxNetlinkInt {
		return nil, fmt.Errorf("metric %d exceeds %d, the largest this build can program through netlink", priority, maxNetlinkInt)
	}
	if uint64(r.TableID) > maxNetlinkInt {
		return nil, fmt.Errorf("table %d exceeds %d, the largest this build can program through netlink", r.TableID, maxNetlinkInt)
	}
	if uint64(r.PathMTU) > maxNetlinkInt {
		return nil, fmt.Errorf("path MTU %d exceeds the netlink attribute integer range", r.PathMTU)
	}

	_, cidr, err := net.ParseCIDR(r.Prefix.String())
	if err != nil {
		return nil, fmt.Errorf("parse prefix %v: %w", r.Prefix, err)
	}

	route := &netlink.Route{
		Dst:      cidr,
		Protocol: rtprotZE,
		Priority: int(priority),
		MTU:      int(r.PathMTU),
	}

	if r.TableID != 0 {
		route.Table = int(r.TableID)
	}

	route.Type = routeTypeToLinux(r.RouteType)

	// A discarding route answers a packet itself, so it names no next-hop. Linux
	// refuses one that does: fib_create_info rejects RTN_BLACKHOLE,
	// RTN_UNREACHABLE and RTN_PROHIBIT carrying RTA_GATEWAY, RTA_OIF or
	// RTA_MULTIPATH with EINVAL ("Gateway, device and multipath can not be
	// specified for this route type"). A BGP path always resolves a next-hop, so
	// without this the whole discard route is rejected and nothing is programmed.
	// Encap is dropped for the same reason: it describes how to reach a next-hop
	// this route does not have.
	if r.RouteType.Discards() {
		return route, nil
	}

	if r.SRv6SID.IsValid() {
		if err := validateSRv6SID(r.SRv6SID); err != nil {
			return nil, err
		}
	}

	if len(r.ECMPPaths) > 0 {
		route.MultiPath, err = buildMultiPath(r, r.ECMPPaths)
		if err != nil {
			return nil, err
		}
	} else {
		route.Gw, route.Via, err = buildGateway(r.Prefix, r.NextHop)
		if err != nil {
			return nil, err
		}
		if r.OnLink {
			route.Flags |= unix.RTNH_F_ONLINK
		}
		// A route may name an outgoing device instead of, or beside, a gateway.
		// Without the index the kernel gets a route with no next-hop at all and
		// refuses it, which is how an interface-only route disappears.
		if r.Interface != "" {
			idx, ifErr := iface.ResolveLinuxIndex(r.Interface)
			if ifErr != nil {
				return nil, ifErr
			}
			route.LinkIndex = idx
		}
	}

	// An ECMP member owns its encapsulation. A route-level stack would also
	// apply to a member whose producer supplied a different stack or plain IP.
	if len(route.MultiPath) == 0 {
		route.Encap = buildRouteEncap(r.Labels, r.SRv6SID)
	}

	// r.Backup, a fast-reroute backup (RFC 5286 LFA, TI-LFA), is not encoded.
	// RTA_MULTIPATH has no standby member: every member load-shares, and Linux
	// refuses RTNH_F_LINKDOWN from userspace with EINVAL for the whole route,
	// primary included (net/ipv4/fib_semantics.c, fib_get_nhs: "Invalid flags
	// for nexthop - can not contain DEAD or LINKDOWN"). The kernel gets the
	// primary path(s) alone, and backup_report.go reports the backups it lacks.

	route.Scope = forwardingScope(route)
	return route, nil
}

// forwardingScope makes an IPv4 device-only cover available to the kernel's
// gateway lookup. That lookup requires link scope even when the interface's
// configured subnet does not cover the gateway. Judge the completed group so a
// gateway in an ECMP member cannot acquire a device-only scope.
func forwardingScope(route *netlink.Route) netlink.Scope {
	if route.Dst.IP.To4() == nil {
		return netlink.SCOPE_UNIVERSE
	}
	if route.Type != unix.RTN_UNICAST {
		return netlink.SCOPE_UNIVERSE
	}
	if len(route.Gw) > 0 {
		return netlink.SCOPE_UNIVERSE
	}
	if route.Via != nil {
		return netlink.SCOPE_UNIVERSE
	}
	if len(route.MultiPath) == 0 {
		if route.LinkIndex > 0 {
			return netlink.SCOPE_LINK
		}
		return netlink.SCOPE_UNIVERSE
	}
	for _, member := range route.MultiPath {
		if len(member.Gw) > 0 {
			return netlink.SCOPE_UNIVERSE
		}
		if member.Via != nil {
			return netlink.SCOPE_UNIVERSE
		}
		if member.LinkIndex == 0 {
			return netlink.SCOPE_UNIVERSE
		}
	}
	return netlink.SCOPE_LINK
}

func routeTypeToLinux(rt events.RouteType) int {
	switch rt {
	case events.RouteTypeBlackhole:
		return unix.RTN_BLACKHOLE
	case events.RouteTypeUnreachable:
		return unix.RTN_UNREACHABLE
	case events.RouteTypeProhibit:
		return unix.RTN_PROHIBIT
	case 0, events.RouteTypeUnicast:
		return unix.RTN_UNICAST
	default:
		// Route types are open event inputs; preserve the unicast fallback.
		return unix.RTN_UNICAST
	}
}

// buildMultiPath builds the RTA_MULTIPATH next-hop list: the route's own
// next-hop first, then every equal-cost member. Each entry carries its gateway,
// its outgoing device where one is named, and its share of the group.
//
// The kernel expresses a share as rtnh_hops, which is the weight MINUS ONE, so
// an unweighted member (weight 0 or 1) carries 0 and every member of an
// unweighted group gets the same traffic.
func buildMultiPath(r RichRoute, ecmpPaths []events.ECMPPath) ([]*netlink.NexthopInfo, error) {
	paths := make([]*netlink.NexthopInfo, 0, len(ecmpPaths)+1)
	if namesATarget(r.NextHop, r.Interface) {
		primary, err := buildNexthopInfo(r.Prefix, r.NextHop, r.Interface, r.Weight, r.OnLink)
		if err != nil {
			return nil, err
		}
		primary.Encap = buildRouteEncap(r.Labels, r.SRv6SID)
		paths = append(paths, primary)
	}
	for _, p := range ecmpPaths {
		nhi, err := buildNexthopInfo(r.Prefix, p.NextHop, p.Interface, p.Weight, p.OnLink)
		if err != nil {
			return nil, err
		}
		nhi.Encap = buildRouteEncap(p.Labels, r.SRv6SID)
		paths = append(paths, nhi)
	}
	return paths, nil
}

// namesATarget reports whether a next-hop names somewhere to forward to: a
// gateway address, an outgoing device, or both. A member that names neither is
// not a next-hop and never enters a multipath list.
func namesATarget(addr netip.Addr, ifaceName string) bool {
	return addr.IsValid() || ifaceName != ""
}

// buildNexthopInfo renders one multipath member.
//
// A member without a gateway or device rejects the whole route, because
// silently removing it would change the producer's forwarding decision.
func buildNexthopInfo(prefix netip.Prefix, addr netip.Addr, ifaceName string, weight uint8, onLink bool) (*netlink.NexthopInfo, error) {
	if !namesATarget(addr, ifaceName) {
		return nil, fmt.Errorf("next hop for %s has no gateway or device", prefix)
	}
	gw, via, err := buildGateway(prefix, addr)
	if err != nil {
		return nil, err
	}
	nhi := &netlink.NexthopInfo{Gw: gw, Via: via}
	if onLink {
		nhi.Flags |= unix.RTNH_F_ONLINK
	}
	if ifaceName != "" {
		idx, err := iface.ResolveLinuxIndex(ifaceName)
		if err != nil {
			return nil, err
		}
		nhi.LinkIndex = idx
	}
	if weight > 1 {
		nhi.Hops = int(weight) - 1
	}
	return nhi, nil
}

// buildGateway selects the gateway attribute for the destination family.
// Linux supports IPv4 forwarding through IPv6 gateways with RTA_VIA.
func buildGateway(prefix netip.Prefix, addr netip.Addr) (net.IP, netlink.Destination, error) {
	if !addr.IsValid() {
		return nil, nil, nil
	}
	addr = addr.Unmap()
	if prefix.Addr().Unmap().Is4() == addr.Is4() {
		return addr.AsSlice(), nil, nil
	}
	if addr.Is6() {
		return nil, &netlink.Via{AddrFamily: unix.AF_INET6, Addr: addr.AsSlice()}, nil
	}
	return nil, nil, fmt.Errorf("IPv6 route %s cannot use IPv4 gateway %s", prefix, addr)
}

// buildRouteEncap gives the Service SID precedence over NLRI label fields,
// which can hold SID transposition bits (RFC 9252 Section 5; standards/rfc/short/rfc9252.md).
func buildRouteEncap(labels []uint32, sid netip.Addr) netlink.Encap {
	if sid.Is6() {
		return buildSEG6Encap(sid)
	}
	if len(labels) > 0 {
		return buildMPLSEncap(labels)
	}
	return nil
}

func buildMPLSEncap(labels []uint32) *netlink.MPLSEncap {
	intLabels := make([]int, len(labels))
	for i, l := range labels {
		intLabels[i] = int(l)
	}
	return &netlink.MPLSEncap{Labels: intLabels}
}

const seg6IptunModeEncap = 1

// buildSEG6Encap builds a Linux seg6 lwtunnel encapsulation in H.Encaps mode
// (RFC 8986 Section 5.1: "S05.   Decrement inner IPv6 Hop Limit or IPv4 TTL").
// The kernel requires CONFIG_IPV6_SEG6_LWTUNNEL to accept the route (otherwise
// lwtunnel_valid_encap_type returns EOPNOTSUPP, which addRichRoute and
// replaceRichRoute wrap via wrapSEG6InstallError), and Ze's patch
// 0014-seg6-forward-ttl.patch (CONFIG_IPV6_SEG6_FORWARD_TTL) to decrement the
// inner TTL or Hop Limit on forwarded packets.
func buildSEG6Encap(sid netip.Addr) *netlink.SEG6Encap {
	ip6 := sid.As16()
	return &netlink.SEG6Encap{
		Mode:     seg6IptunModeEncap,
		Segments: []net.IP{net.IP(ip6[:])},
	}
}

// validateSRv6SID rejects non-empty Service SIDs that cannot be encoded as a
// routable IPv6 SRv6 outer destination so buildRichRoute refuses the route
// instead of degrading to plain IP or MPLS forwarding.
// RFC 9252 Section 5: "This TLV serves two purposes -- first, it indicates that the egress PE supports SRv6 overlay, and the BGP ingress PE receiving this route MUST perform IPv6 encapsulation and insert an SRH [RFC8754] when required; second, it indicates the value of the Service SID to be used in the encapsulation."
func validateSRv6SID(sid netip.Addr) error {
	if !sid.Is6() {
		return fmt.Errorf("SRv6 service SID %s must be IPv6", sid)
	}
	if sid.Is4In6() {
		return fmt.Errorf("SRv6 service SID %s must not be IPv4-mapped", sid)
	}
	if !sid.IsGlobalUnicast() {
		return fmt.Errorf("SRv6 service SID %s must be global unicast", sid)
	}
	if sid.Zone() != "" {
		return fmt.Errorf("SRv6 service SID %s must not have a zone", sid)
	}
	return nil
}
