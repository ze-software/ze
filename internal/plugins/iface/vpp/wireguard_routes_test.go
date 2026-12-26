// Design: docs/features/interfaces.md -- the routes to WireGuard peers in VPP
// Related: wireguard_routes.go -- what these tests cover

package ifacevpp

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/fib"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/wireguard"

	"github.com/ze-software/ze/internal/component/iface"
)

// wireguardVPP is a VPP with WireGuard interfaces. It keeps what it is sent, as
// VPP does, so a second backend on it is a Ze that started again. problems lists
// each request that breaks the order between a route and what it depends on.
type wireguardVPP struct {
	table     uint32 // the table every interface is in
	links     map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails
	keys      map[interface_types.InterfaceIndex]wireguard.WireguardInterface
	peers     []wireguard.WireguardPeer
	addresses map[interface_types.InterfaceIndex][]netip.Prefix
	sources   []fib.FibSource
	routes    map[wireguardRouteKey]wireguardRoute
	lastPeer  uint32

	changes  []string
	problems []string
	// fault answers how the request msg ends: with err, and with the change made
	// or not. Nil, and a nil err, let it succeed.
	fault func(msg api.Message) (made bool, err error)
}

var _ api.Channel = (*wireguardVPP)(nil)

func newWireguardVPP() *wireguardVPP {
	return &wireguardVPP{
		table:     7,
		links:     map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails{},
		keys:      map[interface_types.InterfaceIndex]wireguard.WireguardInterface{},
		addresses: map[interface_types.InterfaceIndex][]netip.Prefix{},
		routes:    map[wireguardRouteKey]wireguardRoute{},
	}
}

// connect answers a new Ze that uses this VPP.
func (v *wireguardVPP) connect() *vppBackendImpl {
	return &vppBackendImpl{ch: v, backendState: &backendState{names: newNameMap()}}
}

// taken answers the changes since the last call.
func (v *wireguardVPP) taken() []string {
	changes := v.changes
	v.changes = nil
	return changes
}

func (v *wireguardVPP) SendRequest(msg api.Message) api.RequestCtx {
	return &wireguardVPPReply{vpp: v, request: msg}
}

func (v *wireguardVPP) SubscribeNotification(chan api.Message, api.Message) (api.SubscriptionCtx, error) {
	return nil, errors.New("wireguardVPP sends no notification")
}

func (v *wireguardVPP) SetReplyTimeout(time.Duration) {}

func (v *wireguardVPP) CheckCompatiblity(...api.Message) error { return nil }

func (v *wireguardVPP) Close() {}

func (v *wireguardVPP) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	rows := &wireguardVPPRows{}
	switch request := msg.(type) {
	case *interfaces.SwInterfaceDump:
		for _, idx := range slices.Sorted(maps.Keys(v.links)) {
			if request.SwIfIndex != ^interface_types.InterfaceIndex(0) && request.SwIfIndex != idx {
				continue
			}
			details := v.links[idx]
			rows.rows = append(rows.rows, &details)
		}
	case *wireguard.WireguardInterfaceDump:
		rows.rows = append(rows.rows, &wireguard.WireguardInterfaceDetails{Interface: v.keys[request.SwIfIndex]})
	case *wireguard.WireguardPeersDump:
		for i := range v.peers {
			rows.rows = append(rows.rows, &wireguard.WireguardPeersDetails{Peer: v.peers[i]})
		}
	case *ip.IPAddressDump:
		for _, own := range v.addresses[request.SwIfIndex] {
			if own.Addr().Is6() == request.IsIPv6 {
				rows.rows = append(rows.rows, &ip.IPAddressDetails{Prefix: toAddressWithPrefix(own)})
			}
		}
	case *fib.FibSourceDump:
		for _, source := range v.sources {
			rows.rows = append(rows.rows, &fib.FibSourceDetails{Src: source})
		}
	case *ip.IPTableDump:
		for _, table := range []uint32{0, v.table} {
			for _, isIP6 := range []bool{false, true} {
				rows.rows = append(rows.rows, &ip.IPTableDetails{Table: ip.IPTable{TableID: table, IsIP6: isIP6}})
			}
		}
	case *ip.IPRouteV2Dump:
		for _, key := range sortedWireguardRoutes(v.routes) {
			if key.table != request.Table.TableID || key.prefix.Addr().Is6() != request.Table.IsIP6 {
				continue
			}
			route := ip.IPRouteV2{TableID: key.table, Prefix: toVPPPrefix(key.prefix), Src: request.Src, NPaths: 1}
			route.Paths = append(route.Paths, toWireguardPath(v.routes[key]))
			rows.rows = append(rows.rows, &ip.IPRouteV2Details{Route: route})
		}
	}
	return rows
}

type wireguardVPPRows struct{ rows []api.Message }

func (r *wireguardVPPRows) ReceiveReply(msg api.Message) (bool, error) {
	if len(r.rows) == 0 {
		return true, nil
	}
	row := r.rows[0]
	r.rows = r.rows[1:]
	switch into := msg.(type) {
	case *interfaces.SwInterfaceDetails:
		if from, ok := row.(*interfaces.SwInterfaceDetails); ok {
			*into = *from
			return false, nil
		}
	case *wireguard.WireguardInterfaceDetails:
		if from, ok := row.(*wireguard.WireguardInterfaceDetails); ok {
			*into = *from
			return false, nil
		}
	case *wireguard.WireguardPeersDetails:
		if from, ok := row.(*wireguard.WireguardPeersDetails); ok {
			*into = *from
			return false, nil
		}
	case *ip.IPAddressDetails:
		if from, ok := row.(*ip.IPAddressDetails); ok {
			*into = *from
			return false, nil
		}
	case *fib.FibSourceDetails:
		if from, ok := row.(*fib.FibSourceDetails); ok {
			*into = *from
			return false, nil
		}
	case *ip.IPTableDetails:
		if from, ok := row.(*ip.IPTableDetails); ok {
			*into = *from
			return false, nil
		}
	case *ip.IPRouteV2Details:
		if from, ok := row.(*ip.IPRouteV2Details); ok {
			*into = *from
			return false, nil
		}
	}
	return false, fmt.Errorf("a %T cannot take the row %T", msg, row)
}

type wireguardVPPReply struct {
	vpp     *wireguardVPP
	request api.Message
}

func (r *wireguardVPPReply) ReceiveReply(msg api.Message) error {
	if r.vpp.fault == nil {
		return r.vpp.change(r.request, msg)
	}
	made, err := r.vpp.fault(r.request)
	if err == nil {
		return r.vpp.change(r.request, msg)
	}
	if made {
		return errors.Join(err, r.vpp.change(r.request, msg))
	}
	return err
}

func (v *wireguardVPP) note(format string, args ...any) {
	v.changes = append(v.changes, fmt.Sprintf(format, args...))
}

func (v *wireguardVPP) problem(format string, args ...any) {
	v.problems = append(v.problems, fmt.Sprintf(format, args...))
}

// change makes the change request asks for, and fills reply.
func (v *wireguardVPP) change(request, reply api.Message) error {
	switch req := request.(type) {
	case *wireguard.WireguardInterfaceCreate:
		into, ok := reply.(*wireguard.WireguardInterfaceCreateReply)
		if !ok {
			return fmt.Errorf("reply %T for %T", reply, request)
		}
		idx := interface_types.InterfaceIndex(1)
		for _, used := v.links[idx]; used; _, used = v.links[idx] {
			idx++
		}
		v.links[idx] = interfaces.SwInterfaceDetails{SwIfIndex: idx, SupSwIfIndex: uint32(idx),
			InterfaceName: fmt.Sprintf("wg%d", idx+10), InterfaceDevType: vppDevClassWireguard}
		held := req.Interface
		held.SwIfIndex = idx
		v.keys[idx] = held
		into.SwIfIndex = idx
		v.note("+interface")
	case *interfaces.SwInterfaceTagAddDel:
		details := v.links[req.SwIfIndex]
		details.Tag = req.Tag
		v.links[req.SwIfIndex] = details
	case *wireguard.WireguardInterfaceDelete:
		for key, route := range v.routes {
			if route.device == req.SwIfIndex {
				v.problem("the interface went before its route %s", key.prefix)
			}
		}
		delete(v.links, req.SwIfIndex)
		delete(v.keys, req.SwIfIndex)
		delete(v.addresses, req.SwIfIndex)
		v.peers = slices.DeleteFunc(v.peers, func(p wireguard.WireguardPeer) bool { return p.SwIfIndex == req.SwIfIndex })
		v.note("-interface")
	case *wireguard.WireguardPeerAdd:
		v.lastPeer++
		held := req.Peer
		held.PeerIndex = v.lastPeer
		v.peers = append(v.peers, held)
		v.note("+peer %d", held.PublicKey[0])
	case *wireguard.WireguardPeerRemove:
		v.removePeer(req.PeerIndex)
	case *interfaces.SwInterfaceAddDelAddress:
		return v.changeAddress(req)
	case *interfaces.SwInterfaceGetTable:
		if into, ok := reply.(*interfaces.SwInterfaceGetTableReply); ok {
			into.VrfID = v.table
		}
	case *fib.FibSourceAdd:
		into, ok := reply.(*fib.FibSourceAddReply)
		if !ok {
			return fmt.Errorf("reply %T for %T", reply, request)
		}
		into.ID = uint8(40 + len(v.sources))
		v.sources = append(v.sources, fib.FibSource{ID: into.ID, Name: req.Src.Name, Priority: req.Src.Priority})
		v.note("+source %s %#x", req.Src.Name, req.Src.Priority)
	case *ip.IPRouteAddDelV2:
		return v.changeRoute(req)
	}
	return nil
}

func (v *wireguardVPP) removePeer(index uint32) {
	at := slices.IndexFunc(v.peers, func(p wireguard.WireguardPeer) bool { return p.PeerIndex == index })
	if at < 0 {
		v.problem("no peer has the index %d", index)
		return
	}
	peer := v.peers[at]
	v.peers = slices.Delete(v.peers, at, at+1)
	for key, route := range v.routes {
		if route.device == peer.SwIfIndex && peerHolds(&peer, route.nextHop) {
			v.problem("peer %d went before its route %s", peer.PublicKey[0], key.prefix)
		}
	}
	v.note("-peer %d", peer.PublicKey[0])
}

func (v *wireguardVPP) changeAddress(req *interfaces.SwInterfaceAddDelAddress) error {
	address, err := vppAddrToNetip(req.Prefix.Address)
	if err != nil {
		return err
	}
	own := netip.PrefixFrom(address, int(req.Prefix.Len))
	if req.IsAdd {
		v.addresses[req.SwIfIndex] = append(v.addresses[req.SwIfIndex], own)
		v.note("+address %s", own)
		return nil
	}
	left := slices.DeleteFunc(v.addresses[req.SwIfIndex], func(held netip.Prefix) bool { return held == own })
	v.addresses[req.SwIfIndex] = left
	for key, route := range v.routes {
		covered := slices.ContainsFunc(left, func(held netip.Prefix) bool { return held.Contains(route.nextHop) })
		if route.device == req.SwIfIndex && !covered {
			v.problem("the address %s went before the route %s", own, key.prefix)
		}
	}
	v.note("-address %s", own)
	return nil
}

func (v *wireguardVPP) changeRoute(req *ip.IPRouteAddDelV2) error {
	known := slices.ContainsFunc(v.sources, func(s fib.FibSource) bool {
		return s.ID == req.Route.Src && s.Name == "ze-wireguard"
	})
	if !known {
		v.problem("a route has the source %d, which is not ze-wireguard", req.Route.Src)
	}
	prefix, err := fromVPPPrefix(req.Route.Prefix)
	if err != nil {
		return err
	}
	key := wireguardRouteKey{table: req.Route.TableID, prefix: prefix}
	if !req.IsAdd {
		if _, held := v.routes[key]; !held {
			v.problem("the route %s was removed, and VPP had none", prefix)
		}
		delete(v.routes, key)
		v.note("-route %s", prefix)
		return nil
	}
	route := fromWireguardPaths(req.Route.Paths)
	reached := slices.ContainsFunc(v.peers, func(p wireguard.WireguardPeer) bool {
		return p.SwIfIndex == route.device && peerHolds(&p, route.nextHop)
	})
	if !reached {
		v.problem("the route %s came before its peer", prefix)
	}
	v.routes[key] = route
	v.note("+route %s via %s table %d", prefix, route.nextHop, key.table)
	return nil
}

// peerHolds reports whether the allowed-ips of peer hold address.
func peerHolds(peer *wireguard.WireguardPeer, address netip.Addr) bool {
	allowed, err := allowedPrefixesOf([]wireguard.WireguardPeer{*peer})
	return err == nil && slices.ContainsFunc(allowed, func(p netip.Prefix) bool { return p.Contains(address) })
}

// wgSource is where the WireGuard interfaces of the tests send from.
var wgSource = netip.MustParseAddr("198.51.100.1")

// wgSpec answers the config of wg0. Peer n has the key n, and allowed holds the
// allowed-ips of each.
func wgSpec(allowed map[byte][]string) iface.WireguardSpec {
	spec := iface.WireguardSpec{Name: "wg0", PrivateKey: wgKey(0xAA), SourceAddress: wgSource, ListenPort: 51820, ListenPortSet: true}
	for _, seed := range slices.Sorted(maps.Keys(allowed)) {
		spec.Peers = append(spec.Peers, iface.WireguardPeerSpec{
			Name: fmt.Sprintf("peer%d", seed), PublicKey: wgKey(seed), AllowedIPs: allowed[seed],
		})
	}
	return spec
}

func wantChanges(t *testing.T, vpp *wireguardVPP, step string, want ...string) {
	t.Helper()
	if got := vpp.taken(); !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", step, got, want)
	}
	for _, problem := range vpp.problems {
		t.Errorf("%s: %s", step, problem)
	}
	vpp.problems = nil
}

func mustDo(t *testing.T, step string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", step, err)
	}
}

// TestWireguardPeerRoutesWanted covers which routes the addresses of an
// interface and the allowed-ips of its peers need.
//
// VALIDATES: spec-bgp-netns AC-26: a route to the part of the allowed-ips inside
// a prefix of the interface, with a next hop that is not Ze's own address.
// PREVENTS: a route hidden behind the connected one, and a whole prefix sent to
// the peer of one address in it.
func TestWireguardPeerRoutesWanted(t *testing.T) {
	tests := []struct {
		name      string
		addresses []string
		allowed   []string
		want      map[string]string
	}{
		{"the address of a peer", []string{"10.0.0.1/24"}, []string{"10.0.0.2/32"}, map[string]string{"10.0.0.2/32": "10.0.0.2"}},
		{"the IPv6 address of a peer", []string{"2001:db8::1/64"}, []string{"2001:db8::2/128"}, map[string]string{"2001:db8::2/128": "2001:db8::2"}},
		{"a prefix inside", []string{"10.0.0.1/24"}, []string{"10.0.0.0/28"}, map[string]string{"10.0.0.0/28": "10.0.0.2"}},
		{"every address", []string{"10.0.0.1/24"}, []string{"0.0.0.0/0"}, map[string]string{"10.0.0.0/25": "10.0.0.2", "10.0.0.128/25": "10.0.0.128"}},
		{"every IPv6 address", []string{"2001:db8::1/64"}, []string{"::/0"}, map[string]string{"2001:db8::/65": "2001:db8::2", "2001:db8:0:0:8000::/65": "2001:db8:0:0:8000::"}},
		{"the prefix of the interface", []string{"10.0.0.1/24"}, []string{"10.0.0.0/24"}, map[string]string{"10.0.0.0/25": "10.0.0.2", "10.0.0.128/25": "10.0.0.128"}},
		{"a prefix outside", []string{"10.0.0.1/24"}, []string{"192.168.10.0/24", "2001:db8::/32"}, nil},
		{"the other family", []string{"10.0.0.1/24"}, []string{"::/0"}, nil},
		{"Ze's own address", []string{"10.0.0.1/24"}, []string{"10.0.0.1/32"}, nil},
		{"a half with no address for a peer", []string{"10.0.0.1/30"}, []string{"0.0.0.0/0"}, map[string]string{"10.0.0.2/31": "10.0.0.2"}},
		{"a /31", []string{"10.0.0.0/31"}, []string{"0.0.0.0/0"}, map[string]string{"10.0.0.1/32": "10.0.0.1"}},
		{"a /127", []string{"2001:db8::1/127"}, []string{"::/0"}, map[string]string{"2001:db8::/128": "2001:db8::"}},
		{"a /32", []string{"10.0.0.1/32"}, []string{"0.0.0.0/0", "10.0.0.2/32"}, nil},
		{"a /128", []string{"2001:db8::1/128"}, []string{"::/0"}, nil},
		{"a link-local prefix", []string{"fe80::1/64"}, []string{"::/0"}, nil},
		{"two addresses of one prefix", []string{"10.0.0.1/24", "10.0.0.2/24"}, []string{"10.0.0.0/29"}, map[string]string{"10.0.0.0/29": "10.0.0.3"}},
		{"two prefixes", []string{"10.0.0.1/24", "10.1.0.1/24"}, []string{"10.0.0.2/32", "10.1.0.2/32"}, map[string]string{"10.0.0.2/32": "10.0.0.2", "10.1.0.2/32": "10.1.0.2"}},
		{"a prefix inside another", []string{"10.0.0.1/24", "10.0.0.129/25"}, []string{"0.0.0.0/0"}, map[string]string{
			"10.0.0.0/25": "10.0.0.2", "10.0.0.128/26": "10.0.0.130", "10.0.0.192/26": "10.0.0.192",
		}},
		{"a peer for the rest", []string{"10.0.0.1/24"}, []string{"0.0.0.0/0", "10.0.0.2/32"}, map[string]string{
			"10.0.0.0/25": "10.0.0.3", "10.0.0.2/32": "10.0.0.2", "10.0.0.128/25": "10.0.0.128",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var addresses, allowed []netip.Prefix
			for _, text := range tt.addresses {
				addresses = append(addresses, netip.MustParsePrefix(text))
			}
			for _, text := range tt.allowed {
				allowed = append(allowed, netip.MustParsePrefix(text))
			}
			got := make(map[string]string)
			for prefix, nextHop := range wireguardRoutesWanted(addresses, allowed) {
				got[prefix.String()] = nextHop.String()
			}
			if !maps.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// TestWireguardPeerRoutesFollowPeersAndAddresses covers the life of one
// interface, with a commit in each step.
//
// VALIDATES: spec-bgp-netns AC-26: the routes are under ze-wireguard at 0x90 in
// the table of the interface. Only the difference is sent, a peer that did not
// change is left alone, and a route goes before its peer, address or interface.
// PREVENTS: a peer VPP drops the traffic to, and a route that leads nowhere.
func TestWireguardPeerRoutesFollowPeersAndAddresses(t *testing.T) {
	vpp := newWireguardVPP()
	b := vpp.connect()

	mustDo(t, "make", b.ConfigureWireguardDevice(wgSpec(map[byte][]string{1: {"10.0.0.2/32"}})))
	wantChanges(t, vpp, "peers before the address", "+interface", "+peer 1")

	mustDo(t, "address", b.AddAddress("wg0", "10.0.0.1/24"))
	wantChanges(t, vpp, "the address after the peers",
		"+address 10.0.0.1/24", "+source ze-wireguard 0x90", "+route 10.0.0.2/32 via 10.0.0.2 table 7")

	both := map[byte][]string{1: {"10.0.0.2/32"}, 2: {"10.0.0.3/32"}}
	mustDo(t, "second peer", b.ConfigureWireguardDevice(wgSpec(both)))
	wantChanges(t, vpp, "a second peer", "+peer 2", "+route 10.0.0.3/32 via 10.0.0.3 table 7")

	mustDo(t, "IPv6 address", b.AddAddress("wg0", "2001:db8::1/64"))
	wantChanges(t, vpp, "an address no peer needs", "+address 2001:db8::1/64")

	both[1] = []string{"10.0.0.4/32"}
	mustDo(t, "changed peer", b.ConfigureWireguardDevice(wgSpec(both)))
	wantChanges(t, vpp, "a changed peer",
		"-route 10.0.0.2/32", "-peer 1", "+peer 1", "+route 10.0.0.4/32 via 10.0.0.4 table 7")

	disabled := wgSpec(both)
	disabled.Peers[1].Disable = true
	mustDo(t, "disabled peer", b.ConfigureWireguardDevice(disabled))
	wantChanges(t, vpp, "a disabled peer", "-route 10.0.0.3/32", "-peer 2")

	mustDo(t, "remove address", b.RemoveAddress("wg0", "10.0.0.1/24"))
	wantChanges(t, vpp, "the address goes", "-route 10.0.0.4/32", "-address 10.0.0.1/24")

	mustDo(t, "address again", b.AddAddress("wg0", "10.0.0.1/24"))
	wantChanges(t, vpp, "the address is back", "+address 10.0.0.1/24", "+route 10.0.0.4/32 via 10.0.0.4 table 7")

	mustDo(t, "delete", b.DeleteInterface("wg0"))
	wantChanges(t, vpp, "the interface goes", "-route 10.0.0.4/32", "-interface")
}

// TestWireguardPeerRoutesAfterRestart covers a Ze that finds the interface of an
// earlier one.
//
// VALIDATES: spec-bgp-netns AC-26: exactly the wanted routes are left, under the
// source VPP has already, before any commit.
// PREVENTS: a leftover route that hides the default route, and a kept interface
// with no route when the config did not change.
func TestWireguardPeerRoutesAfterRestart(t *testing.T) {
	vpp := newWireguardVPP()
	earlier := vpp.connect()
	mustDo(t, "make", earlier.ConfigureWireguardDevice(wgSpec(map[byte][]string{1: {"10.0.0.2/32"}, 2: {"10.0.0.3/32"}})))
	mustDo(t, "address", earlier.AddAddress("wg0", "10.0.0.1/24"))
	vpp.taken()

	idx, found := earlier.names.lookupIndex("wg0")
	if !found {
		t.Fatal("wg0 has no index")
	}
	route := func(address string, device interface_types.InterfaceIndex) {
		nextHop := netip.MustParseAddr(address)
		vpp.routes[wireguardRouteKey{table: 7, prefix: netip.PrefixFrom(nextHop, 32)}] = wireguardRoute{device: device, nextHop: nextHop}
	}
	route("10.0.0.77", interface_types.InterfaceIndex(idx)) // Its peer is gone.
	route("10.9.0.2", 99)                                   // Its interface is gone.
	delete(vpp.routes, wireguardRouteKey{table: 7, prefix: netip.MustParsePrefix("10.0.0.3/32")})

	mustDo(t, "connect", vpp.connect().ensureChannel())
	wantChanges(t, vpp, "a Ze that starts again",
		"-route 10.9.0.2/32", "-route 10.0.0.77/32", "+route 10.0.0.3/32 via 10.0.0.3 table 7")
}

// routeFault makes each add of a route end with err, and VPP make it or not.
func routeFault(made bool, err error) func(api.Message) (bool, error) {
	return func(msg api.Message) (bool, error) {
		if request, ok := msg.(*ip.IPRouteAddDelV2); ok && request.IsAdd {
			return made, err
		}
		return false, nil
	}
}

// TestWireguardPeerRouteRefusedTakesTheAddressBack covers a route VPP refuses.
//
// VALIDATES: the step fails with VPP's answer, and VPP has no address of it. A
// step that VPP refused records no undo.
func TestWireguardPeerRouteRefusedTakesTheAddressBack(t *testing.T) {
	vpp := newWireguardVPP()
	b := vpp.connect()
	mustDo(t, "make", b.ConfigureWireguardDevice(wgSpec(map[byte][]string{1: {"10.0.0.2/32"}})))
	vpp.fault = routeFault(false, api.TABLE_TOO_BIG)

	if err := b.AddAddress("wg0", "10.0.0.1/24"); !errors.Is(err, api.TABLE_TOO_BIG) {
		t.Errorf("AddAddress = %v, want VPP's answer", err)
	}
	for idx, held := range vpp.addresses {
		if len(held) != 0 {
			t.Errorf("the interface at %d keeps %v", idx, held)
		}
	}
}

// TestWireguardPeerRouteWithNoAnswer covers a route request that VPP leaves
// unanswered, and the undo of its step.
//
// VALIDATES: the undo removes the route when VPP made it, sends no removal when
// it did not, and the next commit adds the route.
// PREVENTS: a record that says something else than VPP.
func TestWireguardPeerRouteWithNoAnswer(t *testing.T) {
	for _, made := range []bool{true, false} {
		t.Run(fmt.Sprintf("made %t", made), func(t *testing.T) {
			vpp := newWireguardVPP()
			b := vpp.connect()
			mustDo(t, "make", b.ConfigureWireguardDevice(wgSpec(map[byte][]string{1: {"10.0.0.2/32"}})))
			vpp.fault = routeFault(made, iface.ErrBackendTimeout)
			if err := b.AddAddress("wg0", "10.0.0.1/24"); !errors.Is(err, iface.ErrBackendTimeout) {
				t.Fatalf("AddAddress = %v, want a missing answer", err)
			}
			vpp.fault = nil
			vpp.taken()

			mustDo(t, "undo", b.RemoveAddress("wg0", "10.0.0.1/24"))
			want := []string{"-address 10.0.0.1/24"}
			if made {
				want = []string{"-route 10.0.0.2/32", "-address 10.0.0.1/24"}
			}
			wantChanges(t, vpp, "undo", want...)

			mustDo(t, "next commit", b.AddAddress("wg0", "10.0.0.1/24"))
			wantChanges(t, vpp, "next commit", "+address 10.0.0.1/24", "+route 10.0.0.2/32 via 10.0.0.2 table 7")
		})
	}
}

// TestWireguardPeerRoutesComeBackAfterARefusal covers a removal that VPP refuses
// after the routes went.
//
// VALIDATES: what stays in VPP has its routes again.
// PREVENTS: a refused commit that leaves a working peer without its route.
func TestWireguardPeerRoutesComeBackAfterARefusal(t *testing.T) {
	refusals := []struct {
		name   string
		remove func(b *vppBackendImpl) error
	}{
		{"the interface", func(b *vppBackendImpl) error { return b.DeleteInterface("wg0") }},
		{"the address", func(b *vppBackendImpl) error { return b.RemoveAddress("wg0", "10.0.0.1/24") }},
		{"the peer", func(b *vppBackendImpl) error { return b.ConfigureWireguardDevice(wgSpec(nil)) }},
	}
	for _, tt := range refusals {
		t.Run(tt.name, func(t *testing.T) {
			vpp := newWireguardVPP()
			b := vpp.connect()
			mustDo(t, "make", b.ConfigureWireguardDevice(wgSpec(map[byte][]string{1: {"10.0.0.2/32"}})))
			mustDo(t, "address", b.AddAddress("wg0", "10.0.0.1/24"))
			vpp.taken()
			vpp.fault = func(msg api.Message) (bool, error) {
				switch msg.(type) {
				case *wireguard.WireguardInterfaceDelete, *interfaces.SwInterfaceAddDelAddress, *wireguard.WireguardPeerRemove:
					return false, api.INSTANCE_IN_USE
				default:
					return false, nil
				}
			}
			if err := tt.remove(b); !errors.Is(err, api.INSTANCE_IN_USE) {
				t.Errorf("the removal = %v, want VPP's refusal", err)
			}
			wantChanges(t, vpp, "refused", "-route 10.0.0.2/32", "+route 10.0.0.2/32 via 10.0.0.2 table 7")
		})
	}
}
