// Design: docs/features/interfaces.md -- the routes to WireGuard peers in VPP
// Related: wireguard.go -- ConfigureWireguardDevice, which changes the peers
//
// VPP sends a packet to a WireGuard peer only when a route has an address of
// that peer as its next hop. The connected prefix of the interface has no next
// hop, so without a route VPP drops what goes to a peer. Linux needs none. This
// file gives VPP the missing routes, from the allowed-ips of the peers and the
// addresses of the interface.
//
// Peers and addresses are read from VPP each time. A commit can change them in
// either order, and an unanswered change can have been made or not. Only the
// routes are recorded, because the read of them walks whole tables. The record
// is dropped when VPP leaves a route request unanswered, and the next use reads
// the routes back.

package ifacevpp

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"sync"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib"
	"go.fd.io/govpp/binapi/fib_types"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/wireguard"

	"github.com/ze-software/ze/internal/component/iface"
)

const (
	// wireguardSourceName is the VPP FIB source these routes are under. VPP keeps
	// a source for its own lifetime, so a later Ze finds the routes by it.
	wireguardSourceName = "ze-wireguard"
	// wireguardSourcePriority is behind the routes of every operator, protocol
	// and API client, so another route for the same prefix wins.
	wireguardSourcePriority = 0x90
)

// wireguardRouteKey names one route: a prefix in a VPP table of its family.
type wireguardRouteKey struct {
	table  uint32
	prefix netip.Prefix
}

// wireguardRoute is the one path of a route.
type wireguardRoute struct {
	device  interface_types.InterfaceIndex
	nextHop netip.Addr
}

// wireguardRouteState records the routes Ze holds in VPP under
// wireguardSourceName. The zero value is ready for use. mu is taken last: a
// caller can hold namesMu, inputMu or addressMu, and nothing that holds mu
// takes one of them, so ensureChannel MUST NOT be called under it.
type wireguardRouteState struct {
	mu sync.Mutex
	// devices holds the WireGuard interfaces whose routes Ze keeps.
	devices map[interface_types.InterfaceIndex]struct{}
	// read says that held, source and registered are what VPP has.
	read       bool
	held       map[wireguardRouteKey]wireguardRoute
	source     uint8
	registered bool // VPP has the source, and source is its id
}

// trackWireguard makes Ze keep the routes of the WireGuard interface at idx.
func (b *vppBackendImpl) trackWireguard(idx interface_types.InterfaceIndex) {
	state := &b.wgRoutes
	state.mu.Lock()
	defer state.mu.Unlock()
	state.trackLocked(idx)
}

func (s *wireguardRouteState) trackLocked(idx interface_types.InterfaceIndex) {
	if s.devices == nil {
		s.devices = make(map[interface_types.InterfaceIndex]struct{})
	}
	s.devices[idx] = struct{}{}
}

// untrackWireguard forgets the interface at idx, which VPP deleted. The caller
// MUST have withdrawn its routes.
func (b *vppBackendImpl) untrackWireguard(idx interface_types.InterfaceIndex) {
	state := &b.wgRoutes
	state.mu.Lock()
	defer state.mu.Unlock()
	delete(state.devices, idx)
}

// trackNewWireguard is trackWireguard for an interface VPP has just made. VPP
// gives a freed index again, so a route by this index is one of an interface
// that somebody else deleted, and it is removed.
func (b *vppBackendImpl) trackNewWireguard(idx interface_types.InterfaceIndex) error {
	state := &b.wgRoutes
	state.mu.Lock()
	defer state.mu.Unlock()
	delete(state.devices, idx)
	state.read = false
	err := b.readWireguardRoutesLocked()
	state.trackLocked(idx)
	return err
}

// adoptWireguardRoutes brings the routes of every tracked interface to what its
// peers and addresses need, and removes the other routes an earlier Ze left. It
// runs when Ze connects, with the name map filled. It adds routes too: when the
// config did not change since, no later step asks for them.
func (b *vppBackendImpl) adoptWireguardRoutes() error {
	b.wgRoutes.mu.Lock()
	devices := slices.Sorted(maps.Keys(b.wgRoutes.devices))
	b.wgRoutes.mu.Unlock()
	errs := make([]error, 0, len(devices))
	for _, idx := range devices {
		name, known := b.names.lookupName(uint32(idx))
		if !known {
			errs = append(errs, fmt.Errorf("ifacevpp: BUG: the WireGuard interface at index %d has no name", idx))
			continue
		}
		errs = append(errs, b.settleWireguardRoutes(name, idx))
	}
	return errors.Join(errs...)
}

// settleWireguardRoutes makes the routes of the interface at idx the ones that
// the peers and addresses VPP holds now need. It sends only the difference, and
// nothing for an interface that is no tracked WireGuard interface.
func (b *vppBackendImpl) settleWireguardRoutes(name string, idx interface_types.InterfaceIndex) error {
	state := &b.wgRoutes
	state.mu.Lock()
	defer state.mu.Unlock()
	// refuse-by-default: guards AddAddress -- only a WireGuard interface needs routes to peers, and every one is tracked from its creation or adoption
	if _, tracked := state.devices[idx]; !tracked {
		return nil
	}
	wanted, err := b.wantedWireguardRoutes(name, idx, netip.Prefix{})
	if err != nil {
		return err
	}
	if err := b.withdrawUnwantedLocked(name, idx, wanted); err != nil {
		return err
	}
	for _, key := range sortedWireguardRoutes(wanted) {
		if state.held[key] == wanted[key] {
			continue
		}
		if err := b.sendWireguardRouteLocked(true, key, wanted[key]); err != nil {
			return fmt.Errorf("ifacevpp: wireguard %q: add the route %s to its peer: %w", name, key.prefix, err)
		}
	}
	return nil
}

// settleAfter answers failure, the error of a request that was to change the
// peers, an address or the interface itself. When VPP refused the change, the
// routes withdrawn for it come back first. When VPP did not answer, nothing says
// what it holds, and the undo of the step settles the routes.
func (b *vppBackendImpl) settleAfter(name string, idx interface_types.InterfaceIndex, failure error) error {
	if unanswered(failure) {
		return failure
	}
	if err := b.settleWireguardRoutes(name, idx); err != nil {
		return errors.Join(failure, err)
	}
	return failure
}

// withdrawWireguardRoutes removes the routes of the interface at idx for which
// leaves answers true.
func (b *vppBackendImpl) withdrawWireguardRoutes(name string, idx interface_types.InterfaceIndex, leaves func(wireguardRoute) bool) error {
	state := &b.wgRoutes
	state.mu.Lock()
	defer state.mu.Unlock()
	// refuse-by-default: guards DeleteInterface -- only a WireGuard interface needs routes to peers, and every one is tracked from its creation or adoption
	if _, tracked := state.devices[idx]; !tracked {
		return nil
	}
	return b.withdrawLocked(name, func(_ wireguardRouteKey, route wireguardRoute) bool {
		return route.device == idx && leaves(route)
	})
}

// everyRoute selects all routes of an interface that is about to be deleted.
func everyRoute(wireguardRoute) bool { return true }

// withdrawPeerRoutes removes the routes that VPP can have tied to one of
// leaving, which are about to be removed from the interface at idx.
func (b *vppBackendImpl) withdrawPeerRoutes(name string, idx interface_types.InterfaceIndex, leaving []wireguard.WireguardPeer) error {
	if len(leaving) == 0 {
		return nil
	}
	allowed, err := allowedPrefixesOf(leaving)
	if err != nil {
		return fmt.Errorf("ifacevpp: wireguard %q: %w", name, err)
	}
	return b.withdrawWireguardRoutes(name, idx, func(route wireguardRoute) bool {
		return slices.ContainsFunc(allowed, func(p netip.Prefix) bool { return p.Contains(route.nextHop) })
	})
}

// withdrawAddressRoutes removes the routes that the interface at idx needs no
// longer once address is gone from it.
func (b *vppBackendImpl) withdrawAddressRoutes(name string, idx interface_types.InterfaceIndex, address netip.Prefix) error {
	state := &b.wgRoutes
	state.mu.Lock()
	defer state.mu.Unlock()
	// refuse-by-default: guards RemoveAddress -- only a WireGuard interface needs routes to peers, and every one is tracked from its creation or adoption
	if _, tracked := state.devices[idx]; !tracked {
		return nil
	}
	wanted, err := b.wantedWireguardRoutes(name, idx, address)
	if err != nil {
		return err
	}
	return b.withdrawUnwantedLocked(name, idx, wanted)
}

// undoAddress answers failure, the error of the routes after address was added
// (added is true) or removed. A step that VPP refused records no undo, so the
// address goes back here, and the routes with it.
func (b *vppBackendImpl) undoAddress(name string, idx interface_types.InterfaceIndex, address netip.Prefix, added bool, failure error) error {
	if unanswered(failure) {
		return failure
	}
	errs := []error{failure}
	op := "AddAddress"
	if added {
		op = "RemoveAddress"
		errs = append(errs, b.withdrawAddressRoutes(name, idx, address))
	}
	errs = append(errs, b.sendAddress(op, idx, address, !added), b.settleWireguardRoutes(name, idx))
	return errors.Join(errs...)
}

// withdrawUnwantedLocked removes the routes of the interface at idx that wanted
// has not.
func (b *vppBackendImpl) withdrawUnwantedLocked(name string, idx interface_types.InterfaceIndex, wanted map[wireguardRouteKey]wireguardRoute) error {
	return b.withdrawLocked(name, func(key wireguardRouteKey, route wireguardRoute) bool {
		_, keep := wanted[key]
		return route.device == idx && !keep
	})
}

// withdrawLocked removes each route Ze holds for which leaves answers true.
func (b *vppBackendImpl) withdrawLocked(name string, leaves func(wireguardRouteKey, wireguardRoute) bool) error {
	if err := b.readWireguardRoutesLocked(); err != nil {
		return err
	}
	held := maps.Clone(b.wgRoutes.held)
	for _, key := range sortedWireguardRoutes(held) {
		if !leaves(key, held[key]) {
			continue
		}
		if err := b.sendWireguardRouteLocked(false, key, held[key]); err != nil {
			return fmt.Errorf("ifacevpp: wireguard %q: remove the route %s to its peer: %w", name, key.prefix, err)
		}
	}
	return nil
}

// sendWireguardRouteLocked adds or removes one route and records it. An add
// replaces the path of a route VPP has already. After a request that VPP did not
// answer the record is unknown, so the next use reads it back. The caller MUST
// have read the routes.
func (b *vppBackendImpl) sendWireguardRouteLocked(isAdd bool, key wireguardRouteKey, route wireguardRoute) error {
	state := &b.wgRoutes
	if !state.registered {
		if err := b.registerWireguardSourceLocked(); err != nil {
			return err
		}
	}
	req := &ip.IPRouteAddDelV2{IsAdd: isAdd, Route: ip.IPRouteV2{
		TableID: key.table, Prefix: toVPPPrefix(key.prefix), Src: state.source,
	}}
	if isAdd {
		req.Route.NPaths = 1
		req.Route.Paths = []fib_types.FibPath{toWireguardPath(route)}
	}
	reply := &ip.IPRouteAddDelV2Reply{}
	err := b.ch.SendRequest(req).ReceiveReply(reply)
	if err == nil {
		err = api.RetvalToVPPApiError(reply.Retval)
	}
	if err != nil {
		if _, refused := errors.AsType[api.VPPApiError](err); !refused {
			state.read = false
		}
		return err
	}
	if isAdd {
		state.held[key] = route
		return nil
	}
	delete(state.held, key)
	return nil
}

// registerWireguardSourceLocked gives VPP the FIB source. The caller MUST have
// looked for it first, because VPP makes a second source of the same name.
func (b *vppBackendImpl) registerWireguardSourceLocked() error {
	reply := &fib.FibSourceAddReply{}
	err := b.ch.SendRequest(&fib.FibSourceAdd{
		Src: fib.FibSource{Priority: wireguardSourcePriority, Name: wireguardSourceName},
	}).ReceiveReply(reply)
	if err == nil {
		err = api.RetvalToVPPApiError(reply.Retval)
	}
	if err != nil {
		b.wgRoutes.read = false
		return fmt.Errorf("register the FIB source %s: %w", wireguardSourceName, err)
	}
	b.wgRoutes.source, b.wgRoutes.registered = reply.ID, true
	return nil
}

// readWireguardRoutesLocked reads the routes VPP holds under the source, unless
// the record is current. It removes the routes by an interface that Ze does not
// track.
func (b *vppBackendImpl) readWireguardRoutesLocked() error {
	state := &b.wgRoutes
	if state.read {
		return nil
	}
	id, found, err := b.findFIBSource(wireguardSourceName)
	if err != nil {
		return err
	}
	held := make(map[wireguardRouteKey]wireguardRoute)
	if found {
		if held, err = b.dumpWireguardRoutes(id); err != nil {
			return err
		}
	}
	state.held, state.source, state.registered, state.read = held, id, found, true
	for _, key := range sortedWireguardRoutes(held) {
		route := held[key]
		if _, tracked := state.devices[route.device]; tracked {
			continue
		}
		if err := b.sendWireguardRouteLocked(false, key, route); err != nil {
			state.read = false // The next use finds the route again.
			return fmt.Errorf("ifacevpp: remove the route %s, which an earlier Ze left for a WireGuard peer: %w", key.prefix, err)
		}
	}
	return nil
}

// findFIBSource looks the FIB source called name up: VPP gives a registered source
// its number, so the name is what identifies it.
func (b *vppBackendImpl) findFIBSource(name string) (id uint8, found bool, err error) {
	dump := b.ch.SendMultiRequest(&fib.FibSourceDump{})
	// Bounded by VPP: the dump ends with its last-reply marker.
	for {
		details := &fib.FibSourceDetails{}
		last, err := dump.ReceiveReply(details)
		if err != nil {
			return 0, false, fmt.Errorf("ifacevpp: FibSourceDump: %w", err)
		}
		if last {
			return id, found, nil
		}
		if trimCString(details.Src.Name) == name {
			id, found = details.Src.ID, true
		}
	}
}

// ipTables lists the IP tables of VPP, both families.
func (b *vppBackendImpl) ipTables() ([]ip.IPTable, error) {
	var tables []ip.IPTable
	dump := b.ch.SendMultiRequest(&ip.IPTableDump{})
	// Bounded by VPP: the dump ends with its last-reply marker.
	for {
		details := &ip.IPTableDetails{}
		last, err := dump.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("ifacevpp: IPTableDump: %w", err)
		}
		if last {
			return tables, nil
		}
		tables = append(tables, details.Table)
	}
}

// dumpWireguardRoutes reads the routes of source in every IP table of VPP.
func (b *vppBackendImpl) dumpWireguardRoutes(source uint8) (map[wireguardRouteKey]wireguardRoute, error) {
	tables, err := b.ipTables()
	if err != nil {
		return nil, err
	}
	held := make(map[wireguardRouteKey]wireguardRoute)
	for _, table := range tables {
		dump := b.ch.SendMultiRequest(&ip.IPRouteV2Dump{Src: source, Table: table})
		// Bounded by VPP: the dump ends with its last-reply marker.
		for {
			details := &ip.IPRouteV2Details{}
			last, err := dump.ReceiveReply(details)
			if err != nil {
				return nil, fmt.Errorf("ifacevpp: IPRouteV2Dump table %d: %w", table.TableID, err)
			}
			if last {
				break
			}
			prefix, err := fromVPPPrefix(details.Route.Prefix)
			if err != nil {
				return nil, fmt.Errorf("ifacevpp: IPRouteV2Dump table %d: %w", table.TableID, err)
			}
			held[wireguardRouteKey{table: table.TableID, prefix: prefix}] = fromWireguardPaths(details.Route.Paths)
		}
	}
	return held, nil
}

// wantedWireguardRoutes answers the routes that the interface at idx needs for
// the peers and addresses VPP holds. without, when valid, is an address that
// counts as gone.
func (b *vppBackendImpl) wantedWireguardRoutes(name string, idx interface_types.InterfaceIndex, without netip.Prefix) (map[wireguardRouteKey]wireguardRoute, error) {
	peers, err := b.wireguardPeersOf(name, idx)
	if err != nil {
		return nil, err
	}
	allowed, err := allowedPrefixesOf(peers)
	if err != nil {
		return nil, fmt.Errorf("ifacevpp: wireguard %q: %w", name, err)
	}
	addresses, err := b.addressesOf(idx)
	if err != nil {
		return nil, fmt.Errorf("ifacevpp: wireguard %q: %w", name, err)
	}
	addresses = slices.DeleteFunc(addresses, func(own netip.Prefix) bool { return own == without })

	tables := make(map[bool]uint32, 2) // by "is IPv6"
	wanted := make(map[wireguardRouteKey]wireguardRoute)
	for prefix, nextHop := range wireguardRoutesWanted(addresses, allowed) {
		isIPv6 := prefix.Addr().Is6()
		table, known := tables[isIPv6]
		if !known {
			if table, err = b.tableOf(idx, isIPv6); err != nil {
				return nil, fmt.Errorf("ifacevpp: wireguard %q: %w", name, err)
			}
			tables[isIPv6] = table
		}
		wanted[wireguardRouteKey{table: table, prefix: prefix}] = wireguardRoute{device: idx, nextHop: nextHop}
	}
	return wanted, nil
}

// addressesOf reads the addresses VPP holds on the interface at idx.
func (b *vppBackendImpl) addressesOf(idx interface_types.InterfaceIndex) ([]netip.Prefix, error) {
	var info iface.InterfaceInfo
	if err := b.fillAddresses(&info, idx); err != nil {
		return nil, err
	}
	addresses := make([]netip.Prefix, 0, len(info.Addresses))
	for i := range info.Addresses {
		address, err := netip.ParseAddr(info.Addresses[i].Address)
		if err != nil {
			return nil, err
		}
		addresses = append(addresses, netip.PrefixFrom(address, info.Addresses[i].PrefixLength))
	}
	return addresses, nil
}

// tableOf reads the VPP table the interface at idx is in for one family.
func (b *vppBackendImpl) tableOf(idx interface_types.InterfaceIndex, isIPv6 bool) (uint32, error) {
	reply := &interfaces.SwInterfaceGetTableReply{}
	err := b.ch.SendRequest(&interfaces.SwInterfaceGetTable{SwIfIndex: idx, IsIPv6: isIPv6}).ReceiveReply(reply)
	if err == nil {
		err = api.RetvalToVPPApiError(reply.Retval)
	}
	if err != nil {
		return 0, fmt.Errorf("read the VPP table of the interface: %w", err)
	}
	return reply.VrfID, nil
}

// wireguardRoutesWanted answers the prefix and the next hop of each route that a
// WireGuard interface with these addresses needs, when its enabled peers have
// these allowed-ips. A prefix outside those of the interface gets no route, as
// on Linux: the operator or a protocol gives it.
func wireguardRoutesWanted(addresses, allowed []netip.Prefix) map[netip.Prefix]netip.Addr {
	connected := make(map[netip.Prefix]struct{}, len(addresses))
	unusable := make(map[netip.Addr]struct{}, len(addresses))
	for _, own := range addresses {
		connected[own.Masked()] = struct{}{}
		unusable[own.Addr()] = struct{}{}
	}
	for prefix := range connected {
		for _, reserved := range reservedAddresses(prefix) {
			unusable[reserved] = struct{}{}
		}
	}
	wanted := make(map[netip.Prefix]netip.Addr)
	for prefix := range connected {
		if prefix.Addr().Is6() && prefix.Addr().IsLinkLocalUnicast() {
			continue // Each interface has this prefix, so no table can hold a route for it.
		}
		for _, peerPrefix := range allowed {
			for _, route := range routesInside(prefix, peerPrefix) {
				if _, hidden := connected[route]; hidden {
					continue // VPP's own route for the prefix is ahead of this one.
				}
				if nextHop, found := peerNextHop(route, unusable, allowed); found {
					wanted[route] = nextHop
				}
			}
		}
	}
	return wanted
}

// routesInside answers the routes that bring allowed, a prefix of a peer, to the
// part of it inside connected, a prefix of the interface. When allowed holds all
// of connected, the routes are its two halves, because VPP's own route hides one
// for connected itself.
func routesInside(connected, allowed netip.Prefix) []netip.Prefix {
	if !connected.Overlaps(allowed) {
		return nil
	}
	if allowed.Bits() > connected.Bits() {
		return []netip.Prefix{allowed}
	}
	if connected.IsSingleIP() {
		return nil // The one address is Ze's own.
	}
	bits := connected.Bits()
	upper := connected.Addr().AsSlice()
	upper[bits/8] |= 0x80 >> (bits % 8)
	return []netip.Prefix{
		netip.PrefixFrom(connected.Addr(), bits+1),
		netip.PrefixFrom(addressOf(upper), bits+1),
	}
}

// reservedAddresses answers the addresses of prefix that no peer can have: the
// network and broadcast addresses of IPv4, and the subnet-router anycast address
// of IPv6, which every router on the prefix answers to. A prefix of one or two
// addresses reserves none.
func reservedAddresses(prefix netip.Prefix) []netip.Addr {
	if prefix.Addr().BitLen()-prefix.Bits() < 2 {
		return nil
	}
	if prefix.Addr().Is6() {
		return []netip.Addr{prefix.Addr()}
	}
	return []netip.Addr{prefix.Addr(), lastAddress(prefix)}
}

// lastAddress answers the highest address of prefix, which MUST be masked.
func lastAddress(prefix netip.Prefix) netip.Addr {
	octets := prefix.Addr().AsSlice()
	for bit := prefix.Bits(); bit < len(octets)*8; bit++ {
		octets[bit/8] |= 0x80 >> (bit % 8)
	}
	return addressOf(octets)
}

// addressOf answers the address of octets, which MUST come from AsSlice.
func addressOf(octets []byte) netip.Addr {
	address, valid := netip.AddrFromSlice(octets)
	if !valid {
		panic("BUG: ifacevpp: an address with an impossible length")
	}
	return address
}

// peerNextHop answers the first address of route that is not unusable, and that
// no narrower prefix of allowed holds. VPP finds the peer by the next hop alone,
// so an address of a narrower prefix would send the whole route to the peer of
// that one. It answers false when no address is left, and then no destination
// needs the route: each is Ze's own, is reserved, or has a narrower route.
func peerNextHop(route netip.Prefix, unusable map[netip.Addr]struct{}, allowed []netip.Prefix) (netip.Addr, bool) {
	candidate := route.Addr()
	// Each turn passes one unusable address or one narrower prefix for good, so
	// the turns are bounded by the number of both.
	for route.Contains(candidate) {
		if _, skip := unusable[candidate]; skip {
			candidate = candidate.Next()
			continue
		}
		narrower, found := narrowerPrefix(route, candidate, allowed)
		if found {
			candidate = lastAddress(narrower).Next()
			continue
		}
		return candidate, true
	}
	return netip.Addr{}, false
}

// narrowerPrefix answers a prefix of allowed that holds address and is narrower
// than route.
func narrowerPrefix(route netip.Prefix, address netip.Addr, allowed []netip.Prefix) (netip.Prefix, bool) {
	if route.IsSingleIP() {
		return netip.Prefix{}, false
	}
	for _, prefix := range allowed {
		if prefix.Bits() > route.Bits() && prefix.Contains(address) {
			return prefix, true
		}
	}
	return netip.Prefix{}, false
}

// allowedPrefixesOf answers the allowed-ips of peers, masked, in order and each
// one once.
func allowedPrefixesOf(peers []wireguard.WireguardPeer) ([]netip.Prefix, error) {
	var allowed []netip.Prefix
	for i := range peers {
		for _, held := range peers[i].AllowedIps {
			prefix, err := fromVPPPrefix(held)
			if err != nil {
				return nil, fmt.Errorf("read the allowed-ips of a peer: %w", err)
			}
			allowed = append(allowed, prefix)
		}
	}
	slices.SortFunc(allowed, netip.Prefix.Compare)
	return slices.Compact(allowed), nil
}

// sortedWireguardRoutes answers the keys of routes by table and prefix, so that
// the same change sends the same requests in the same order.
func sortedWireguardRoutes(routes map[wireguardRouteKey]wireguardRoute) []wireguardRouteKey {
	return slices.SortedFunc(maps.Keys(routes), func(a, b wireguardRouteKey) int {
		return cmp.Or(cmp.Compare(a.table, b.table), a.prefix.Compare(b.prefix))
	})
}

// toWireguardPath answers the path of route: its interface and its next hop. A
// path that names an interface names no table.
func toWireguardPath(route wireguardRoute) fib_types.FibPath {
	path := fib_types.FibPath{SwIfIndex: uint32(route.device), Weight: 1, Proto: fib_types.FIB_API_PATH_NH_PROTO_IP6}
	if route.nextHop.Is4() {
		path.Proto = fib_types.FIB_API_PATH_NH_PROTO_IP4
	}
	path.Nh.Address = hostPrefix(route.nextHop).Address.Un
	return path
}

// fromWireguardPaths answers the path VPP holds. Ze gives a route one path, so
// one with another number is by no interface of Ze's, and it is removed. A next
// hop that is no IP address stays invalid: it equals no wanted one, so the route
// is written again.
func fromWireguardPaths(paths []fib_types.FibPath) wireguardRoute {
	if len(paths) != 1 {
		return wireguardRoute{device: allSwIfIndex}
	}
	route := wireguardRoute{device: interface_types.InterfaceIndex(paths[0].SwIfIndex)}
	switch paths[0].Proto {
	case fib_types.FIB_API_PATH_NH_PROTO_IP4:
		route.nextHop = netip.AddrFrom4(paths[0].Nh.Address.GetIP4())
	case fib_types.FIB_API_PATH_NH_PROTO_IP6:
		route.nextHop = netip.AddrFrom16(paths[0].Nh.Address.GetIP6())
	case fib_types.FIB_API_PATH_NH_PROTO_MPLS,
		fib_types.FIB_API_PATH_NH_PROTO_ETHERNET,
		fib_types.FIB_API_PATH_NH_PROTO_BIER:
	default: // The protocols of VPP are an open set, and none of the others is an IP address.
	}
	return route
}

// toVPPPrefix converts prefix for a request.
func toVPPPrefix(prefix netip.Prefix) ip_types.Prefix {
	converted := hostPrefix(prefix.Addr())
	converted.Len = uint8(prefix.Bits())
	return converted
}

// fromVPPPrefix converts a prefix VPP reported, and masks it.
func fromVPPPrefix(reported ip_types.Prefix) (netip.Prefix, error) {
	address, err := vppAddrToNetip(reported.Address)
	if err != nil {
		return netip.Prefix{}, err
	}
	prefix, err := address.Prefix(int(reported.Len))
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("VPP reported the prefix %s/%d: %w", address, reported.Len, err)
	}
	return prefix, nil
}
