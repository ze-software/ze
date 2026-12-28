// Design: docs/research/vpp-deployment-reference.md -- VPP FIB route programming via GoVPP
// Overview: fibvpp.go -- FIB VPP plugin event processing

package fibvpp

import (
	"fmt"
	"net/netip"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/ip_types"

	"github.com/ze-software/ze/internal/component/iface"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/mplsfib"
)

// vppRichRoute carries all attributes needed for full VPP FIB programming.
type vppRichRoute struct {
	Prefix netip.Prefix
	// Interface is the outgoing device name for NextHop and Weight is NextHop's
	// share of the path list ECMPPaths completes. Both come from an
	// operator-configured route; a protocol-learned route leaves them empty.
	Interface string
	Weight    uint8
	NextHop   netip.Addr
	Labels    []uint32
	RouteType sysribevents.RouteType
	Metric    uint32
	// TableID is the VPP table the route goes in, and NextHopTableID the VPP
	// table NextHop is looked up in, here and in each member of ECMPPaths and
	// Backup. Zero is VPP table 0.
	TableID        uint32
	NextHopTableID uint32
	ECMPPaths      []sysribevents.ECMPPath
	Backup         []sysribevents.ECMPPath
}

const (
	fibPathPreferencePrimary uint8 = 0
	fibPathPreferenceBackup  uint8 = 1
)

// vppBackend abstracts VPP FIB programming via GoVPP. addRoute, delRoute and
// replaceRoute act on the VPP table of the main route table and look the
// gateway up there. The others act on exactly the table they are given.
type vppBackend interface {
	addRoute(prefix netip.Prefix, nextHop netip.Addr) error
	delRoute(prefix netip.Prefix) error
	replaceRoute(prefix netip.Prefix, nextHop netip.Addr) error
	addRichRoute(r vppRichRoute) error
	delRichRoute(prefix netip.Prefix, tableID uint32) error
	replaceRichRoute(r vppRichRoute) error
	close() error
}

// govppBackend implements vppBackend using GoVPP binary API. Every route it
// adds or removes goes through source, under fib-vpp's own VPP FIB source
// (routesource.go).
type govppBackend struct {
	ch      api.Channel
	tableID uint32 // the VPP table of the main route table
	source  *routeSource
}

// newGovppBackend binds the IP backend to ch. source MUST be bound to ch
// too, and shared with the writer's MPLS backend.
func newGovppBackend(ch api.Channel, tableID uint32, source *routeSource) *govppBackend {
	return &govppBackend{ch: ch, tableID: tableID, source: source}
}

func (b *govppBackend) addRoute(prefix netip.Prefix, nextHop netip.Addr) error {
	return b.routeAddDel(true, prefix, nextHop)
}

func (b *govppBackend) delRoute(prefix netip.Prefix) error {
	return b.routeAddDel(false, prefix, netip.Addr{})
}

func (b *govppBackend) replaceRoute(prefix netip.Prefix, nextHop netip.Addr) error {
	// An ip_route_add_del_v2 add that is not multipath replaces the source's
	// existing path list.
	return b.routeAddDel(true, prefix, nextHop)
}

func (b *govppBackend) delRichRoute(prefix netip.Prefix, tableID uint32) error {
	key := ipRouteKey{table: tableID, prefix: prefix}
	return b.source.sendRoute("ip_route_add_del_v2 rich del", false, key, nil)
}

func (b *govppBackend) replaceRichRoute(r vppRichRoute) error {
	return b.addRichRoute(r)
}

func (b *govppBackend) addRichRoute(r vppRichRoute) error {
	pathType := routeTypeToVPP(r.RouteType)
	targetTable := b.resolveNextHopTable(r.NextHopTableID)

	var paths []fib_types.FibPath
	switch {
	case pathType == fib_types.FIB_API_PATH_TYPE_DROP ||
		pathType == fib_types.FIB_API_PATH_TYPE_ICMP_UNREACH ||
		pathType == fib_types.FIB_API_PATH_TYPE_ICMP_PROHIBIT:
		paths = []fib_types.FibPath{{Type: pathType, Weight: 1}}
		key := ipRouteKey{table: r.TableID, prefix: r.Prefix}
		return b.source.sendRoute("ip_route_add_del_v2 rich", true, key, paths)
	case len(r.ECMPPaths) > 0:
		paths = make([]fib_types.FibPath, 0, len(r.ECMPPaths)+1+len(r.Backup))
		if namesRichTarget(r.NextHop, r.Interface, r.TableID, targetTable) {
			p, err := b.buildRichFibPath(r.NextHop, r.Interface, r.Weight, fibPathPreferencePrimary, r.Prefix, targetTable, pathType, r.Labels)
			if err != nil {
				return err
			}
			paths = append(paths, p)
		}
		for _, ep := range r.ECMPPaths {
			epTarget := b.resolveNextHopTable(ep.NextHopTableID)
			if !namesRichTarget(ep.NextHop, ep.Interface, r.TableID, epTarget) {
				continue
			}
			p, err := b.buildRichFibPath(ep.NextHop, ep.Interface, ep.Weight, fibPathPreferencePrimary, r.Prefix, epTarget, pathType, ep.Labels)
			if err != nil {
				return err
			}
			paths = append(paths, p)
		}
	case namesRichTarget(r.NextHop, r.Interface, r.TableID, targetTable):
		p, err := b.buildRichFibPath(r.NextHop, r.Interface, r.Weight, fibPathPreferencePrimary, r.Prefix, targetTable, pathType, r.Labels)
		if err != nil {
			return err
		}
		paths = make([]fib_types.FibPath, 0, 1+len(r.Backup))
		paths = append(paths, p)
	}

	if len(paths) == 0 {
		return fmt.Errorf("ip_route_add_del_v2 rich: no paths for prefix %v", r.Prefix)
	}
	for _, bp := range r.Backup {
		bpTarget := b.resolveNextHopTable(bp.NextHopTableID)
		if !namesRichTarget(bp.NextHop, bp.Interface, r.TableID, bpTarget) {
			continue
		}
		if len(paths) >= 255 {
			return fmt.Errorf("ip_route_add_del_v2 rich: %d paths exceeds uint8 limit for prefix %v", len(paths)+1, r.Prefix)
		}
		p, err := b.buildRichFibPath(bp.NextHop, bp.Interface, bp.Weight, fibPathPreferenceBackup, r.Prefix, bpTarget, pathType, bp.Labels)
		if err != nil {
			return err
		}
		paths = append(paths, p)
	}
	key := ipRouteKey{table: r.TableID, prefix: r.Prefix}
	return b.source.sendRoute("ip_route_add_del_v2 rich", true, key, paths)
}

func (b *govppBackend) buildRichFibPath(
	nextHop netip.Addr,
	ifaceName string,
	weight, pref uint8,
	dst netip.Prefix,
	table uint32,
	pathType fib_types.FibPathType,
	labels []uint32,
) (fib_types.FibPath, error) {
	p, err := toFibPath(nextHop, ifaceName, weight, dst, table)
	if err != nil {
		return fib_types.FibPath{}, err
	}
	p.Type = pathType
	p.Preference = pref
	if err := applyPathLabels(&p, labels); err != nil {
		return fib_types.FibPath{}, err
	}
	return p, nil
}

// resolveNextHopTable maps main-table route ID 254 to b.tableID (the VPP
// table configured by fib vpp table-id, 0 by default) while leaving already
// resolved VPP table IDs unchanged.
func (b *govppBackend) resolveNextHopTable(nextHopTable uint32) uint32 {
	if nextHopTable == mainRouteTable {
		return b.tableID
	}
	return nextHopTable
}

// namesRichTarget reports whether a path carries a forwarding target: a gateway
// address, an outgoing interface, or a next-hop table lookup in another VPP
// table than the route's own.
func namesRichTarget(nextHop netip.Addr, ifaceName string, ownTable, targetTable uint32) bool {
	if nextHop.IsValid() {
		return true
	}
	if ifaceName != "" {
		return true
	}
	return targetTable != ownTable
}

// applyPathLabels validates and attaches a uniform-mode MPLS push label stack
// to path when labels is non-empty.
func applyPathLabels(path *fib_types.FibPath, labels []uint32) error {
	if len(labels) == 0 {
		return nil
	}
	if err := mplsfib.ValidateOutLabels(labels); err != nil {
		return err
	}
	// RFC 3032 Section 2.4.3
	uniformLabels(path, labels)
	return nil
}

func routeTypeToVPP(rt sysribevents.RouteType) fib_types.FibPathType {
	switch rt {
	case sysribevents.RouteTypeBlackhole:
		return fib_types.FIB_API_PATH_TYPE_DROP
	case sysribevents.RouteTypeUnreachable:
		return fib_types.FIB_API_PATH_TYPE_ICMP_UNREACH
	case sysribevents.RouteTypeProhibit:
		return fib_types.FIB_API_PATH_TYPE_ICMP_PROHIBIT
	case 0, sysribevents.RouteTypeUnicast:
		return fib_types.FIB_API_PATH_TYPE_NORMAL
	default:
		// Route types are open event inputs; preserve the normal-path fallback.
		return fib_types.FIB_API_PATH_TYPE_NORMAL
	}
}

func defaultWeight() uint8 {
	return 1
}

func (b *govppBackend) close() error {
	b.ch.Close()
	return nil
}

func (b *govppBackend) routeAddDel(isAdd bool, prefix netip.Prefix, nextHop netip.Addr) error {
	key := ipRouteKey{table: b.tableID, prefix: prefix}
	// A delete names the prefix and no path, so it is not asked for a next-hop
	// and must not be refused for the want of one.
	if !isAdd {
		return b.source.sendRoute("ip_route_add_del_v2", false, key, nil)
	}
	path, err := gatewayPath(nextHop, prefix)
	if err != nil {
		return err
	}
	path.TableID = b.tableID
	return b.source.sendRoute("ip_route_add_del_v2", true, key, []fib_types.FibPath{path})
}

// toVPPPrefix converts a Go netip.Prefix to a VPP ip_types.Prefix.
func toVPPPrefix(p netip.Prefix) ip_types.Prefix {
	addr := p.Addr()
	if addr.Is4() {
		a4 := addr.As4()
		var ip4 ip_types.IP4Address
		copy(ip4[:], a4[:])
		return ip_types.Prefix{
			Address: ip_types.Address{
				Af: ip_types.ADDRESS_IP4,
				Un: ip_types.AddressUnionIP4(ip4),
			},
			Len: uint8(p.Bits()),
		}
	}
	a16 := addr.As16()
	var ip6 ip_types.IP6Address
	copy(ip6[:], a16[:])
	return ip_types.Prefix{
		Address: ip_types.Address{
			Af: ip_types.ADDRESS_IP6,
			Un: ip_types.AddressUnionIP6(ip6),
		},
		Len: uint8(p.Bits()),
	}
}

// toFibPath converts a next-hop address to a VPP fib_types.FibPath.
// namesATarget reports whether a next-hop names somewhere to forward to: a
// gateway address, an outgoing device, or both. A path that names neither is not
// a next-hop and never enters the path list.
func namesATarget(nextHop netip.Addr, ifaceName string) bool {
	return nextHop.IsValid() || ifaceName != ""
}

// toFibPath renders one FIB path: a gateway, an outgoing interface, a
// next-table lookup target, or a combination, with the share the producer
// declared.
//
// dst is the ROUTE's prefix and it decides the protocol for an address-less
// path (interface-only or next-table). A zero netip.Addr reports Is4() == false,
// so deriving the family from an absent next-hop would encode an IPv4 route as
// PROTO_IP6 with an all-zero IPv6 gateway (docs/architecture/static-routes.md).
//
// table is the VPP table nextHop (or a next-table lookup) is looked up in.
// VPP reads it only on a path that names no interface (sw_if_index == ~0), so
// a path with one leaves it out.
//
// REQUIRES: namesATarget or namesRichTarget reports true for this path.
func toFibPath(nextHop netip.Addr, ifaceName string, weight uint8, dst netip.Prefix, table uint32) (fib_types.FibPath, error) {
	// A path that names no device carries ~0: VPP reads sw_if_index 0 as
	// local0 and makes the path attached to it (fib_path_create), where it
	// resolves to nothing, instead of resolving the next hop recursively.
	path := fib_types.FibPath{Weight: weight, SwIfIndex: noInterface}
	if path.Weight == 0 {
		path.Weight = defaultWeight()
	}
	if ifaceName == "" {
		path.TableID = table
	} else {
		idx, err := iface.ResolveVPPIndex(ifaceName)
		if err != nil {
			return fib_types.FibPath{}, fmt.Errorf("fib/vpp: %w", err)
		}
		path.SwIfIndex = idx
	}
	switch {
	case nextHop.IsValid():
		path.Proto, path.Nh.Address = nextHopAddress(nextHop)
	case dst.Addr().Is4():
		path.Proto = fib_types.FIB_API_PATH_NH_PROTO_IP4
	default:
		path.Proto = fib_types.FIB_API_PATH_NH_PROTO_IP6
	}
	return path, nil
}

// nextHopAddress renders a valid next hop as VPP's path protocol and address.
func nextHopAddress(nextHop netip.Addr) (fib_types.FibPathNhProto, ip_types.AddressUnion) {
	if nextHop.Is4() {
		a4 := nextHop.As4()
		var ip4 ip_types.IP4Address
		copy(ip4[:], a4[:])
		return fib_types.FIB_API_PATH_NH_PROTO_IP4, ip_types.AddressUnionIP4(ip4)
	}
	a16 := nextHop.As16()
	var ip6 ip_types.IP6Address
	copy(ip6[:], a16[:])
	return fib_types.FIB_API_PATH_NH_PROTO_IP6, ip_types.AddressUnionIP6(ip6)
}

// gatewayPath renders the one path of a plain route: a gateway address, no
// device, no declared weight. It is the caller that has a next-hop by
// construction; an invalid one is a programmer error the caller cannot recover
// from, so it is reported rather than programmed as a path to nowhere. The path
// names VPP table 0: the caller MUST set the table the gateway is looked up in.
func gatewayPath(nextHop netip.Addr, dst netip.Prefix) (fib_types.FibPath, error) {
	if !namesATarget(nextHop, "") {
		return fib_types.FibPath{}, fmt.Errorf("fib/vpp: route %v names no next-hop", dst)
	}
	return toFibPath(nextHop, "", 0, dst, 0)
}

// richRouteOp records a rich route operation for test verification.
type richRouteOp struct {
	prefix    netip.Prefix
	nextHop   netip.Addr
	routeType sysribevents.RouteType
	metric    uint32
	tableID   uint32
	ecmpPaths []sysribevents.ECMPPath
	backup    []sysribevents.ECMPPath
}

// richDelOp records a rich route deletion.
type richDelOp struct {
	prefix  netip.Prefix
	tableID uint32
}

// mockBackend is a test double that records calls for verification.
type mockBackend struct {
	adds         []routeOp
	dels         []netip.Prefix
	replaces     []routeOp
	richAdds     []richRouteOp
	richDels     []richDelOp
	richReplaces []richRouteOp
	closed       bool
	err          error // if set, all operations return this error
}

type routeOp struct {
	prefix  netip.Prefix
	nextHop netip.Addr
}

func (m *mockBackend) addRoute(prefix netip.Prefix, nextHop netip.Addr) error {
	if m.err != nil {
		return m.err
	}
	m.adds = append(m.adds, routeOp{prefix, nextHop})
	return nil
}

func (m *mockBackend) delRoute(prefix netip.Prefix) error {
	if m.err != nil {
		return m.err
	}
	m.dels = append(m.dels, prefix)
	return nil
}

func (m *mockBackend) replaceRoute(prefix netip.Prefix, nextHop netip.Addr) error {
	if m.err != nil {
		return m.err
	}
	m.replaces = append(m.replaces, routeOp{prefix, nextHop})
	return nil
}

func (m *mockBackend) addRichRoute(r vppRichRoute) error {
	if m.err != nil {
		return m.err
	}
	m.richAdds = append(m.richAdds, richRouteOp{
		prefix:    r.Prefix,
		nextHop:   r.NextHop,
		routeType: r.RouteType,
		metric:    r.Metric,
		tableID:   r.TableID,
		ecmpPaths: r.ECMPPaths,
		backup:    r.Backup,
	})
	return nil
}

func (m *mockBackend) delRichRoute(prefix netip.Prefix, tableID uint32) error {
	if m.err != nil {
		return m.err
	}
	m.richDels = append(m.richDels, richDelOp{prefix, tableID})
	return nil
}

func (m *mockBackend) replaceRichRoute(r vppRichRoute) error {
	if m.err != nil {
		return m.err
	}
	m.richReplaces = append(m.richReplaces, richRouteOp{
		prefix:    r.Prefix,
		nextHop:   r.NextHop,
		routeType: r.RouteType,
		metric:    r.Metric,
		tableID:   r.TableID,
		ecmpPaths: r.ECMPPaths,
		backup:    r.Backup,
	})
	return nil
}

func (m *mockBackend) close() error {
	m.closed = true
	return nil
}
