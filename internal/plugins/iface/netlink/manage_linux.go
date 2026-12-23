// Design: docs/features/interfaces.md -- Interface management via netlink
// Overview: ifacenetlink.go -- package hub
// Related: addr_primary.go -- IPv4 primary/secondary policy applied before AddrDel
// Related: addr_primary_linux.go -- the kernel address remover RemoveAddress drives
// Related: instance_linux.go -- the same devices and routes in a named network instance

//go:build linux

package ifacenetlink

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"sync"
	"syscall"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/nldump"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// linkTypeBridge is the netlink link type string for bridge interfaces.
const linkTypeBridge = "bridge"

// VLAN ID range per IEEE 802.1Q.
const (
	minVLANID = 1
	maxVLANID = 4094
)

// MTU limits. 68 is the minimum for IPv4 (RFC 791). 16000 is a practical
// upper bound for common virtual/physical NICs (jumbo frames).
const (
	minMTU = 68
	maxMTU = 16000
)

func validateVLANID(id int) error {
	if id < minVLANID || id > maxVLANID {
		return fmt.Errorf("iface: vlan id %d not in [%d, %d]", id, minVLANID, maxVLANID)
	}
	return nil
}

func validateMTU(mtu int) error {
	if mtu < minMTU || mtu > maxMTU {
		return fmt.Errorf("iface: mtu %d not in [%d, %d]", mtu, minMTU, maxMTU)
	}
	return nil
}

// CreateDummy makes the device in the default network instance, as every Create method
// of the backend does. CreatorIn makes one in a named instance.
func (b *netlinkBackend) CreateDummy(name string) error {
	return b.createDummy(name, nil)
}

func (b *netlinkBackend) createDummy(name string, place placement) error {
	if !qosMapMu.TryLock() {
		return iface.ErrNativeAccessPending
	}
	defer qosMapMu.Unlock()
	if err := b.nativeVLANs.legacyAdmissionLocked(); err != nil {
		return err
	}
	if err := iface.ValidateIfaceName(name); err != nil {
		return fmt.Errorf("iface: create dummy %q: %w", name, err)
	}
	link := &netlink.Dummy{Name: name}
	if err := netlink.LinkAdd(link); err != nil {
		return fmt.Errorf("iface: create dummy %q: %w", name, err)
	}
	if err := place.setUp(link); err != nil {
		return fmt.Errorf("iface: set up dummy %q: %w", name, b.rollbackNativeCreate(link, name, "dummy", "set up", err))
	}
	return nil
}

func (b *netlinkBackend) CreateVeth(name, peerName string) error {
	return b.createVeth(name, peerName, nil)
}

func (b *netlinkBackend) createVeth(name, peerName string, place placement) error {
	if !qosMapMu.TryLock() {
		return iface.ErrNativeAccessPending
	}
	defer qosMapMu.Unlock()
	if err := b.nativeVLANs.legacyAdmissionLocked(); err != nil {
		return err
	}
	if err := iface.ValidateIfaceName(name); err != nil {
		return fmt.Errorf("iface: create veth %q: %w", name, err)
	}
	if err := iface.ValidateIfaceName(peerName); err != nil {
		return fmt.Errorf("iface: create veth peer %q: %w", peerName, err)
	}
	link := &netlink.Veth{Name: name, PeerName: peerName}
	if err := netlink.LinkAdd(link); err != nil {
		return fmt.Errorf("iface: create veth %q/%q: %w", name, peerName, err)
	}
	if err := place.setUp(link); err != nil {
		return fmt.Errorf("iface: set up veth %q: %w", name, b.rollbackNativeCreate(link, name, "veth", "set up", err))
	}
	peer, err := netlink.LinkByName(peerName)
	if err != nil {
		return fmt.Errorf("iface: lookup veth peer %q: %w", peerName, b.rollbackNativeCreate(link, name, "veth", "lookup peer", err))
	}
	if err := place.setUp(peer); err != nil {
		return fmt.Errorf("iface: set up veth peer %q: %w", peerName, b.rollbackNativeCreate(link, name, "veth", "set up peer", err))
	}
	return nil
}

func (b *netlinkBackend) CreateBridge(name string) error {
	return b.createBridge(name, nil)
}

func (b *netlinkBackend) createBridge(name string, place placement) error {
	if !qosMapMu.TryLock() {
		return iface.ErrNativeAccessPending
	}
	defer qosMapMu.Unlock()
	if err := b.nativeVLANs.legacyAdmissionLocked(); err != nil {
		return err
	}
	if err := iface.ValidateIfaceName(name); err != nil {
		return fmt.Errorf("iface: create bridge %q: %w", name, err)
	}
	link := &netlink.Bridge{Name: name}
	if err := netlink.LinkAdd(link); err != nil {
		return fmt.Errorf("iface: create bridge %q: %w", name, err)
	}
	if err := place.setUp(link); err != nil {
		return fmt.Errorf("iface: set up bridge %q: %w", name, b.rollbackNativeCreate(link, name, "bridge", "set up", err))
	}
	return nil
}

func (b *netlinkBackend) CreateVLAN(spec iface.VLANSpec) error {
	return b.nativeVLANs.create(spec, nil)
}

// validateQoSMap checks every entry of an 802.1p QoS map is within the 3-bit
// PCP/priority range. IEEE 802.1Q: the PCP field of the TCI is 3 bits (0-7).
func validateQoSMap(m map[uint32]uint32) error {
	for from, to := range m {
		if from > 7 || to > 7 {
			return fmt.Errorf("entry %d:%d out of range (0-7)", from, to)
		}
	}
	return nil
}

// qosMapMu serializes every UpdateVLANQoSMap from its read of the installed
// maps to its write, so two overlapping calls (the cos RADIUS handler on the
// event bus and an iface apply in a transaction) never compute their replace
// from one snapshot, which would leave the entry one of them removes. It is
// package-level, not a backend field, because the kernel state it guards is
// shared by every backend instance and iface.LoadBackend can leave two live.
var qosMapMu sync.Mutex

// afterQoSMapReadForTest is a test seam called between the read of the
// installed maps and the write. Nil in production.
var afterQoSMapReadForTest func()

// UpdateVLANQoSMap installs exactly the given maps on the VLAN, replacing what
// it held (iface.Backend contract). The kernel merges a VLAN QoS attribute per
// entry and the library sends no attribute for a nil map, so a plain modify
// keeps every entry the call omits. The call therefore sends all 8 ingress
// slots and zeroes each egress key the installed map holds and the new one
// omits. Safe for concurrent use: calls are serialized under qosMapMu.
func (b *netlinkBackend) UpdateVLANQoSMap(ifaceName string, ingress, egress map[uint32]uint32) error {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: update vlan qos %q: %w", ifaceName, err)
	}
	if err := validateQoSMap(ingress); err != nil {
		return fmt.Errorf("iface: update vlan qos %q: ingress: %w", ifaceName, err)
	}
	if err := validateQoSMap(egress); err != nil {
		return fmt.Errorf("iface: update vlan qos %q: egress: %w", ifaceName, err)
	}

	qosMapMu.Lock()
	defer qosMapMu.Unlock()

	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: update vlan qos %q: not found: %w", ifaceName, err)
	}
	if err := b.nativeVLANs.legacyTargetLocked(link); err != nil {
		return err
	}
	installed, ok := link.(*netlink.Vlan)
	if !ok {
		return fmt.Errorf("iface: update vlan qos %q: not a VLAN device", ifaceName)
	}
	if afterQoSMapReadForTest != nil {
		afterQoSMapReadForTest()
	}
	ingressSent, egressSent := qosReplaceMaps(installed.EgressQosMap, ingress, egress)
	// A minimal Vlan, so no field of the fetched snapshot but the name, the
	// index and the VLAN id reaches the kernel. TxQLen -1 keeps the library
	// from sending IFLA_TXQLEN.
	modify := &netlink.Vlan{
		Index:         installed.Attrs().Index,
		Name:          installed.Attrs().Name,
		TxQLen:        -1,
		VlanId:        installed.VlanId,
		IngressQosMap: ingressSent,
		EgressQosMap:  egressSent,
	}
	if err := netlink.LinkModify(modify); err != nil {
		return fmt.Errorf("iface: update vlan qos %q: %w", ifaceName, err)
	}
	return nil
}

// vlanPCPSlots is the number of 802.1p PCP values, the size of the kernel's
// ingress map (IEEE 802.1Q: the PCP field of the TCI is 3 bits).
const vlanPCPSlots = 8

// qosReplaceMaps computes what a modify must send so the VLAN ends up holding
// exactly ingress and egress, given the egress map installed now. Ingress
// carries every PCP slot, an absent one at priority 0, the kernel default.
// Egress carries every wanted entry plus each installed key the wanted map
// omits, at PCP 0, which the kernel keeps and does not dump, so it behaves as
// an absent key. Pure.
func qosReplaceMaps(installedEgress, ingress, egress map[uint32]uint32) (ingressSent, egressSent map[uint32]uint32) {
	ingressSent = make(map[uint32]uint32, vlanPCPSlots)
	for pcp := range uint32(vlanPCPSlots) {
		ingressSent[pcp] = ingress[pcp]
	}
	egressSent = make(map[uint32]uint32, len(egress)+len(installedEgress))
	for priority := range installedEgress {
		egressSent[priority] = 0
	}
	maps.Copy(egressSent, egress)
	return ingressSent, egressSent
}

func (b *netlinkBackend) DeleteInterface(name string) error {
	if err := iface.ValidateIfaceName(name); err != nil {
		return fmt.Errorf("iface: delete %q: %w", name, err)
	}
	_, err := b.nativeVLANs.run(context.Background(), false, func(ctx context.Context) (any, error) {
		_, cause := b.nativeVLANs.deleteDirect(ctx, name)
		return nil, cause
	}, nil)
	if err != nil {
		return fmt.Errorf("iface: delete %q: %w", name, err)
	}
	return nil
}

func (b *netlinkBackend) AddAddress(ifaceName, cidr string) error {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: add address on %q: %w", ifaceName, err)
	}
	addr, err := netlink.ParseAddr(cidr)
	if err != nil {
		return fmt.Errorf("iface: add address %q on %q: %w", cidr, ifaceName, err)
	}
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: add address on %q: not found: %w", ifaceName, err)
	}
	if err := netlink.AddrAdd(link, addr); err != nil {
		return fmt.Errorf("iface: add address %q on %q: %w", cidr, ifaceName, err)
	}
	return nil
}

func (b *netlinkBackend) RemoveAddress(ifaceName, cidr string) error {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: remove address on %q: %w", ifaceName, err)
	}
	addr, err := netlink.ParseAddr(cidr)
	if err != nil {
		return fmt.Errorf("iface: remove address %q on %q: %w", cidr, ifaceName, err)
	}
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: remove address on %q: %w", ifaceName, linkLookupError(err))
	}
	target, ok := toDeviceAddress(addr)
	if !ok {
		return fmt.Errorf("iface: remove address %q on %q: address is not representable", cidr, ifaceName)
	}
	// Deleting a PRIMARY IPv4 address makes the kernel delete every secondary
	// in the same subnet with it. Ze's reconcilers add the new address before
	// removing the old one, so a same-subnet renumber would otherwise take the
	// new address down too and leave the interface bare. removeAddressGuarded
	// performs the delete only after making that impossible -- addr_primary.go.
	return removeAddressGuarded(&netlinkAddrRemover{link: link, addr: addr}, ifaceName, target)
}

// AddAddressP2P installs a point-to-point address pair on ifaceName:
// localCIDR as IFA_LOCAL and peerCIDR as IFA_ADDRESS. Used by PPP NCPs
// after IPCP / IPv6CP negotiation. rtnetlink stores the pair and
// `ip addr show` renders `<local> peer <peer>`.
func (b *netlinkBackend) AddAddressP2P(ifaceName, localCIDR, peerCIDR string) error {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: add p2p address on %q: %w", ifaceName, err)
	}
	local, err := netlink.ParseAddr(localCIDR)
	if err != nil {
		return fmt.Errorf("iface: add p2p address local %q on %q: %w", localCIDR, ifaceName, err)
	}
	peer, err := netlink.ParseAddr(peerCIDR)
	if err != nil {
		return fmt.Errorf("iface: add p2p address peer %q on %q: %w", peerCIDR, ifaceName, err)
	}
	local.Peer = peer.IPNet
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: add p2p address on %q: not found: %w", ifaceName, err)
	}
	if err := netlink.AddrAdd(link, local); err != nil {
		return fmt.Errorf("iface: add p2p address %q peer %q on %q: %w",
			localCIDR, peerCIDR, ifaceName, err)
	}
	return nil
}

// RemoveAddressP2P MUST preserve every other pair, including a replacement
// the caller added before this removal. The primary guard protects that pair.
// A successful dump proving the exact pair absent satisfies removal without Delete.
func (b *netlinkBackend) RemoveAddressP2P(ifaceName, localCIDR, peerCIDR string) error {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: remove p2p address on %q: %w", ifaceName, err)
	}
	local, err := netlink.ParseAddr(localCIDR)
	if err != nil {
		return fmt.Errorf("iface: remove p2p local %q on %q: %w", localCIDR, ifaceName, err)
	}
	peer, err := netlink.ParseAddr(peerCIDR)
	if err != nil {
		return fmt.Errorf("iface: remove p2p peer %q on %q: %w", peerCIDR, ifaceName, err)
	}
	local.Peer = peer.IPNet
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: remove p2p address on %q: %w", ifaceName, err)
	}
	target, ok := toDeviceAddress(local)
	if !ok {
		return fmt.Errorf("iface: remove p2p address %q peer %q on %q: address is not representable", localCIDR, peerCIDR, ifaceName)
	}
	err = removeAddressGuarded(&netlinkAddrRemover{link: link, addr: local, exactPair: true}, ifaceName, target)
	if errors.Is(err, errP2PPairAbsent) {
		return nil
	}
	return err
}

func (b *netlinkBackend) ReplaceAddressWithLifetime(ifaceName, cidr string, validLft, preferredLft int) error {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: replace address on %q: %w", ifaceName, err)
	}
	addr, err := netlink.ParseAddr(cidr)
	if err != nil {
		return fmt.Errorf("iface: replace address %q on %q: %w", cidr, ifaceName, err)
	}
	addr.ValidLft = validLft
	addr.PreferedLft = preferredLft
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: replace address on %q: not found: %w", ifaceName, err)
	}
	if err := netlink.AddrReplace(link, addr); err != nil {
		return fmt.Errorf("iface: replace address %q on %q: %w", cidr, ifaceName, err)
	}
	return nil
}

// AddRoute writes the route in the main table. AddRouteInTable writes one in the table of
// a network instance.
func (b *netlinkBackend) AddRoute(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto) error {
	return b.addRoute(ifaceName, destCIDR, gateway, metric, proto, unix.RT_TABLE_UNSPEC)
}

// addRoute writes the route in table. RT_TABLE_UNSPEC names none, and the kernel then
// takes the main table.
func (b *netlinkBackend) addRoute(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto, table int) error {
	// rtproto.Any is a match rule, not a producer. Installing with it would put
	// an unowned route in the kernel, which the matching delete could then only
	// remove blindly -- the failure this stamp exists to remove.
	if proto == rtproto.Any {
		return fmt.Errorf("iface: add route %s on %q: protocol is rtproto.Any, which names no producer", destCIDR, ifaceName)
	}
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: add route on %q: %w", ifaceName, err)
	}
	dst, err := netlink.ParseIPNet(destCIDR)
	if err != nil {
		return fmt.Errorf("iface: add route dest %q: %w", destCIDR, err)
	}
	gw := net.ParseIP(gateway)
	if gw == nil {
		return fmt.Errorf("iface: add route gateway %q: invalid IP", gateway)
	}
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: add route on %q: not found: %w", ifaceName, err)
	}
	route := &netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       dst,
		Gw:        gw,
		Priority:  metric,
		Protocol:  netlink.RouteProtocol(proto),
		Table:     table,
	}
	if err := netlink.RouteReplace(route); err != nil {
		return fmt.Errorf("iface: add route %s via %s on %q (metric %d): %w", destCIDR, gateway, ifaceName, metric, err)
	}
	return nil
}

// RemoveRoute removes the route from the main table. RemoveRouteInTable removes one from
// the table of a network instance.
func (b *netlinkBackend) RemoveRoute(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto) error {
	return b.removeRoute(ifaceName, destCIDR, gateway, metric, proto, unix.RT_TABLE_UNSPEC)
}

// removeRoute removes the route from table, which means what it does for addRoute.
func (b *netlinkBackend) removeRoute(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto, table int) error {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: remove route on %q: %w", ifaceName, err)
	}
	dst, err := netlink.ParseIPNet(destCIDR)
	if err != nil {
		return fmt.Errorf("iface: remove route dest %q: %w", destCIDR, err)
	}
	gw := net.ParseIP(gateway)
	if gw == nil {
		return fmt.Errorf("iface: remove route gateway %q: invalid IP", gateway)
	}
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: remove route on %q: %w", ifaceName, linkLookupError(err))
	}
	// A zero Protocol in RTM_DELROUTE is a WILDCARD: the kernel then matches on
	// destination, gateway, link and metric alone and deletes whatever route
	// carries them, whoever installed it. Stamping the delete is what stops this
	// backend removing a static route that shares that four-tuple.
	route := &netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       dst,
		Gw:        gw,
		Priority:  metric,
		Protocol:  netlink.RouteProtocol(proto),
		Table:     table,
	}
	if err := netlink.RouteDel(route); err != nil {
		// ESRCH says one thing only: nothing matched. It carries no cause, so
		// reportRemoveRouteMiss reads the table back to find one instead of
		// naming a cause this code cannot establish. Either way the caller's
		// intent -- that route gone -- is satisfied, so this is not an error.
		if errors.Is(err, syscall.ESRCH) {
			reportRemoveRouteMiss(link, route, ifaceName, destCIDR, gateway, metric, proto)
			return nil
		}
		return fmt.Errorf("iface: remove route %s via %s metric %d on %q: %w", destCIDR, gateway, metric, ifaceName, err)
	}
	return nil
}

// reportRemoveRouteMiss says what a stamped delete that matched nothing means.
// Three outcomes are possible, and each names only what the kernel established:
//
//   - The table read FAILED. A dump of a large FIB can answer ENOBUFS, and an
//     interrupted dump answers ErrDumpInterrupted with no routes at all. Nothing
//     is known about a survivor, so the report says the read failed. Reporting a
//     failed read as an absence would hide the orphan below exactly when the
//     table is too big or too busy to read.
//   - No route carries this destination, gateway, link and metric under any
//     protocol: the ESRCH established that for this backend's own protocol, and
//     the read establishes it for every other one. That is the routine teardown
//     case, a remove of a route another path already took away, and it is
//     reported at DEBUG.
//   - A route with that key IS there, under another protocol. This backend can
//     never remove it, and its caller believes it did. A route installed by a Ze
//     version that stamped nothing lands as RTPROT_BOOT and survives every
//     stamped delete. That orphan is what AC-5 of
//     spec-fixit-route-removal-protocol-blind asks to be observable, so it is a
//     WARN naming the protocol that holds the route.
//
// The read costs one route dump of the family (routeUnderAnotherProtocol), so it
// MUST stay off any path that runs per event. It does: the link handlers in
// internal/component/iface/register.go track the metric their route sits at, and
// an event reporting a state they have already reached deletes nothing. One
// repeat still reaches a delete, and it is the repair: a handler whose own
// AddRoute failed records routeMetricUnknown, so the next event runs the full
// remove-and-add that puts the route back. What reaches this function is a
// delete the kernel refused when the caller believed the route was there.
//
// A blind delete (rtproto.Any) is silent. It matches on the four-tuple alone,
// so its ESRCH already means the route is gone and there is nothing to find.
func reportRemoveRouteMiss(link netlink.Link, route *netlink.Route, ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto) {
	if proto == rtproto.Any {
		return
	}
	holder, found, err := routeUnderAnotherProtocol(link, route)
	switch {
	case err != nil:
		logger().Warn("iface: route delete matched nothing and the route table read failed; ze cannot tell whether another protocol holds this route",
			"iface", ifaceName, "dest", destCIDR, "gw", gateway, "metric", metric, "proto", int(proto), "err", err)
	case found:
		logRemoveRouteMiss(ifaceName, destCIDR, gateway, metric, proto, holder)
	default:
		logger().Debug("iface: route delete matched nothing; no route carries this destination, gateway, link and metric",
			"iface", ifaceName, "dest", destCIDR, "gw", gateway, "metric", metric, "proto", int(proto))
	}
}

// listRoutesForMiss reads the route table for routeUnderAnotherProtocol. It is a
// package var because no test can make the kernel's own dump fail, and the
// report of a FAILED read is the behavior that has to be proven.
var listRoutesForMiss = netlink.RouteList

// routeUnderAnotherProtocol reports the rtm_protocol of a route that carries the
// destination, gateway, link, table and metric of the delete that just missed,
// and a different protocol. It returns three states, never two: the route table
// could not be read (err), a survivor was read (found), or the read completed
// and no route carries that key (neither). A report never invents what it could
// not read, so a failed read never returns as an absence.
//
// The read is a dump of every route of the family: netlink.RouteList asks for
// RTM_GETROUTE with NLM_F_DUMP and filters by output interface in userspace
// (vendor/github.com/vishvananda/netlink/route_linux.go, RouteListFilteredIter).
// On a box that redistributes a full table into the kernel that is the whole
// FIB, which is why the caller runs it only on a delete the kernel refused.
func routeUnderAnotherProtocol(link netlink.Link, route *netlink.Route) (holder int, found bool, err error) {
	family := netlink.FAMILY_V6
	if route.Dst != nil && route.Dst.IP.To4() != nil {
		family = netlink.FAMILY_V4
	}
	// A delete that names no table reaches the main table, so that is the table
	// the survivor has to be in for this delete to have been aimed at it.
	table := route.Table
	if table == 0 {
		table = unix.RT_TABLE_MAIN
	}
	list := listRoutesForMiss
	if table != unix.RT_TABLE_MAIN {
		// The library leaves every other table out of an answer it is not asked for.
		list = func(link netlink.Link, family int) ([]netlink.Route, error) {
			return listTable(link, family, table)
		}
	}
	routes, err := list(link, family)
	if err != nil {
		return 0, false, err
	}
	for i := range routes {
		r := &routes[i]
		if r.Protocol == route.Protocol || r.Table != table {
			continue
		}
		if r.Dst == nil || route.Dst == nil || r.Dst.String() != route.Dst.String() {
			continue
		}
		if !r.Gw.Equal(route.Gw) || r.Priority != route.Priority {
			continue
		}
		return int(r.Protocol), true, nil
	}
	return 0, false, nil
}

// logRemoveRouteMiss reports the route that survived a stamped delete. Every
// field it prints was read from the kernel or from the call that missed, holder
// included. Returning success to the caller satisfies its intent; saying nothing
// would leave a route Ze believes it removed, and the kernel still forwards on,
// invisible to the operator.
func logRemoveRouteMiss(ifaceName, destCIDR, gateway string, metric int, proto rtproto.Proto, holder int) {
	logger().Warn("iface: route delete matched no route with this protocol; the kernel still holds this route under another one",
		"iface", ifaceName, "dest", destCIDR, "gw", gateway, "metric", metric,
		"proto", int(proto), "held-by", protocolName(holder))
}

// ListRoutes reads the main table. ListRoutesInTable reads that of a network instance.
func (b *netlinkBackend) ListRoutes(ifaceName, destCIDR string) ([]iface.RouteInfo, error) {
	return b.listRoutes(ifaceName, destCIDR, unix.RT_TABLE_MAIN)
}

// listTable reads the routes of one table over link, and asks again when the table
// changed during the read.
func listTable(link netlink.Link, family, table int) ([]netlink.Route, error) {
	filter := &netlink.Route{LinkIndex: link.Attrs().Index, Table: table}
	return nldump.Complete(func() ([]netlink.Route, error) {
		return netlink.RouteListFiltered(family, filter, netlink.RT_FILTER_OIF|netlink.RT_FILTER_TABLE)
	})
}

func (b *netlinkBackend) listRoutes(ifaceName, destCIDR string, table int) ([]iface.RouteInfo, error) {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return nil, fmt.Errorf("iface: list routes on %q: %w", ifaceName, err)
	}
	dst, err := netlink.ParseIPNet(destCIDR)
	if err != nil {
		return nil, fmt.Errorf("iface: list routes dest %q: %w", destCIDR, err)
	}
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return nil, fmt.Errorf("iface: list routes on %q: not found: %w", ifaceName, err)
	}
	family := netlink.FAMILY_V6
	if dst.IP.To4() != nil {
		family = netlink.FAMILY_V4
	}
	routes, err := listTable(link, family, table)
	if err != nil {
		return nil, fmt.Errorf("iface: list routes on %q: %w", ifaceName, err)
	}
	var result []iface.RouteInfo
	for i := range routes {
		r := &routes[i]
		if r.Dst == nil || r.Dst.String() != dst.String() {
			continue
		}
		gw := ""
		if r.Gw != nil {
			gw = r.Gw.String()
		}
		result = append(result, iface.RouteInfo{
			Destination: r.Dst.String(),
			Gateway:     gw,
			Metric:      r.Priority,
		})
	}
	return result, nil
}

func (b *netlinkBackend) SetMTU(ifaceName string, mtu int) error {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: set mtu on %q: %w", ifaceName, err)
	}
	if err := validateMTU(mtu); err != nil {
		return fmt.Errorf("iface: set mtu on %q: %w", ifaceName, err)
	}
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: set mtu on %q: not found: %w", ifaceName, err)
	}
	if err := netlink.LinkSetMTU(link, mtu); err != nil {
		return fmt.Errorf("iface: set mtu %d on %q: %w", mtu, ifaceName, err)
	}
	return nil
}

func (b *netlinkBackend) SetAdminUp(ifaceName string) error {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: set up %q: %w", ifaceName, err)
	}
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: set up %q: not found: %w", ifaceName, err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		return fmt.Errorf("iface: set up %q: %w", ifaceName, err)
	}
	return nil
}

func (b *netlinkBackend) SetAdminDown(ifaceName string) error {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: set down %q: %w", ifaceName, err)
	}
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: set down %q: not found: %w", ifaceName, err)
	}
	if err := netlink.LinkSetDown(link); err != nil {
		return fmt.Errorf("iface: set down %q: %w", ifaceName, err)
	}
	return nil
}

func (b *netlinkBackend) SetMACAddress(ifaceName, mac string) error {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return fmt.Errorf("iface: set mac on %q: %w", ifaceName, err)
	}
	hw, err := net.ParseMAC(mac)
	if err != nil {
		return fmt.Errorf("iface: set mac %q on %q: %w", mac, ifaceName, err)
	}
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return fmt.Errorf("iface: set mac on %q: not found: %w", ifaceName, err)
	}
	if err := netlink.LinkSetHardwareAddr(link, hw); err != nil {
		return fmt.Errorf("iface: set mac %q on %q: %w", mac, ifaceName, err)
	}
	return nil
}

func (b *netlinkBackend) GetMACAddress(ifaceName string) (string, error) {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return "", fmt.Errorf("iface: get mac on %q: %w", ifaceName, err)
	}
	link, err := netlink.LinkByName(ifaceName)
	if err != nil {
		return "", fmt.Errorf("iface: get mac on %q: not found: %w", ifaceName, err)
	}
	hw := link.Attrs().HardwareAddr
	if len(hw) == 0 {
		return "", nil
	}
	return hw.String(), nil
}

// linkByNameForStats isolates the kernel lookup so tests can supply read errors
// and a link without counters. Tests MUST restore it and MUST NOT run in parallel.
var linkByNameForStats = netlink.LinkByName

func (b *netlinkBackend) GetStats(ifaceName string) (*iface.InterfaceStats, error) {
	if err := iface.ValidateIfaceName(ifaceName); err != nil {
		return nil, fmt.Errorf("iface: get stats on %q: %w", ifaceName, err)
	}
	link, err := linkByNameForStats(ifaceName)
	if _, notFound := errors.AsType[netlink.LinkNotFoundError](err); notFound {
		// No such link is absence and only absence, as in readLink: every
		// other error is a read that did not answer.
		return nil, fmt.Errorf("iface: get stats on %q: %w (%w)", ifaceName, iface.ErrInterfaceNotFound, err)
	}
	if err != nil {
		return nil, fmt.Errorf("iface: get stats on %q: %w", ifaceName, err)
	}
	s := link.Attrs().Statistics
	if s == nil {
		// A link answered without IFLA_STATS64 or IFLA_STATS carries no
		// counters: zeroes would read as an idle device.
		return nil, fmt.Errorf("iface: get stats on %q: the kernel answered no counters", ifaceName)
	}
	return &iface.InterfaceStats{
		RxBytes:     s.RxBytes,
		RxPackets:   s.RxPackets,
		RxErrors:    s.RxErrors,
		RxDropped:   s.RxDropped,
		RxMulticast: s.Multicast,
		TxBytes:     s.TxBytes,
		TxPackets:   s.TxPackets,
		TxErrors:    s.TxErrors,
		TxDropped:   s.TxDropped,
	}, nil
}

func (b *netlinkBackend) rollbackNativeCreate(link netlink.Link, name, kind, stage string, cause error) error {
	if rollbackErr := b.nativeVLANs.nativeVLANRollbackLocked(link); rollbackErr != nil {
		reportOwnedRollbackFailure(name, kind, stage, rollbackErr)
		return errors.Join(cause, rollbackErr)
	}
	return cause
}

// linkLookupError names a failed link lookup for the caller of a removal. Only
// the kernel's answer that no such link exists wraps iface.ErrInterfaceNotFound;
// any other error is a read that did not answer, and stays as it is.
func linkLookupError(err error) error {
	if _, absent := errors.AsType[netlink.LinkNotFoundError](err); absent {
		return fmt.Errorf("%w (%w)", iface.ErrInterfaceNotFound, err)
	}
	return err
}
