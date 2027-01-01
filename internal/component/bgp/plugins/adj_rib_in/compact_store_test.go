// Related: compact_store.go -- the store these compare with a plain model

package adj_rib_in

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"
	"time"
	"unique"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/memguard"
)

// newTestStore returns an empty store over tables of its own. When the test has
// passed it drops every peer, and looks for a reference the store kept too long.
func newTestStore(t *testing.T) *receivedStore {
	t.Helper()
	store := newReceivedStore(newSharedOctets(), plainNextHopPlace)
	t.Cleanup(func() {
		if t.Failed() {
			return
		}
		for peer := range store.tables {
			store.drop(peer)
		}
		requireNothingShared(t, store.shared)
	})
	return store
}

// requireNothingShared frees what waits in both tables, and looks for anything
// that is left.
func requireNothingShared(t *testing.T, shared *sharedOctets) {
	t.Helper()
	require.Zero(t, shared.group.DrainForTest(), "a marked read did not end")
	for _, table := range shared.group.Tables() {
		figures := table.Figures()
		require.Zero(t, figures.Live, table.Name())
		require.Zero(t, figures.LiveOctets, table.Name())
		require.Zero(t, figures.Waiting, table.Name())
		require.Zero(t, figures.WaitingOctets, table.Name())
		if !memguard.Enabled { // a debug build gives no place to a second value
			require.Zero(t, figures.Free, "%s keeps a chunk", table.Name())
			require.Zero(t, figures.FreeOctets, table.Name())
		}
	}
}

// sharedLive counts the values that something holds, in both tables.
func sharedLive(shared *sharedOctets) (values int, octets int64) {
	for _, table := range shared.group.Tables() {
		figures := table.Figures()
		values += figures.Live
		octets += figures.LiveOctets
	}
	return values, octets
}

// modelRoute is one route of the reference model: plain values, no sharing.
type modelRoute struct {
	key        compactRouteKey
	nlri       []byte
	attributes []byte
	nextHop    []byte
	facts      routeFacts
}

// modelTable is the reference for one peer: a Go map, sorted when it is read.
type modelTable map[compactRouteKey]*modelRoute

func (m modelTable) sorted() []*modelRoute {
	routes := make([]*modelRoute, 0, len(m))
	for _, route := range m {
		routes = append(routes, route)
	}
	slices.SortFunc(routes, func(a, b *modelRoute) int {
		if a.facts.sequence < b.facts.sequence {
			return -1
		}
		return 1
	})
	return routes
}

// namedRoute is a key with one NLRI that announces it.
type namedRoute struct {
	key  compactRouteKey
	nlri []byte
}

// routeShapes returns routes of every record class and every edge of the key:
// several share a key under different NLRI, or an NLRI under different keys.
func routeShapes(t testing.TB) []namedRoute {
	t.Helper()
	labeled6 := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIMPLSLabel}
	vpn6 := family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIVPN}
	vpn4 := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	flow := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	linkState := family.Family{AFI: family.AFIBGPLS, SAFI: family.SAFIBGPLinkState}
	evpn := family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}

	var shapes []namedRoute
	plain := func(fam family.Family, wire ...byte) {
		for _, pathID := range []uint32{0, 1, 0xffffffff} {
			prefix, ok := nlri.WirePrefixToKey(wire, fam)
			require.True(t, ok)
			shapes = append(shapes, namedRoute{routeKeyFromWire(fam, prefix, pathID), wire})
		}
	}
	native := func(fam family.Family, wire ...byte) {
		for _, pathID := range []uint32{0, 7} {
			key, err := new(AdjRIBInManager).routeKeyFromNLRI(fam, wire, pathID, false)
			require.NoError(t, err)
			shapes = append(shapes, namedRoute{key, wire})
		}
	}
	for _, fam := range []family.Family{family.IPv4Unicast, {AFI: family.AFIIPv4, SAFI: family.SAFIMulticast}} {
		plain(fam, 0)
		plain(fam, 24, 10, 0, 1)
		plain(fam, 25, 10, 0, 1, 0xff) // bits set past the length
		plain(fam, 32, 10, 0, 1, 0)
		plain(fam, 33, 10, 0, 1, 0, 0) // longer than the address: one key with the next
		plain(fam, 40, 10, 0, 1, 0, 9)
	}
	plain(family.IPv6Unicast, 0)
	plain(family.IPv6Unicast, 48, 0x20, 1, 0xd, 0xb8, 0, 1)
	plain(family.IPv6Unicast, append([]byte{128, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff}, 10, 0, 1, 0)...) // IPv4-mapped
	plain(family.IPv6Unicast, append([]byte{129}, make([]byte, 17)...)...)

	label := []byte{0x00, 0x01, 0x01}
	outer := []byte{0x00, 0x02, 0x00}
	native(ipv4Labeled, append([]byte{48}, append(label, 10, 0, 1)...)...)
	native(ipv4Labeled, append([]byte{72}, slices.Concat(outer, label, []byte{10, 0, 1})...)...)
	native(ipv4Labeled, append([]byte{44}, append(label, 10, 0, 0x1f)...)...) // bits the key drops
	native(labeled6, append([]byte{72}, append(label, 0x20, 1, 0xd, 0xb8, 0, 0)...)...)
	distinguisher := []byte{0, 0, 0xfd, 0xe8, 0, 0, 0, 1}
	native(vpn4, append([]byte{112}, slices.Concat(label, distinguisher, []byte{10, 0, 1})...)...)
	native(vpn4, append([]byte{136}, slices.Concat(outer, label, distinguisher, []byte{10, 0, 1})...)...)
	native(vpn4, append([]byte{88}, slices.Concat(label, distinguisher)...)...)
	native(vpn6, append([]byte{136}, slices.Concat(label, distinguisher, []byte{0x20, 1, 0xd, 0xb8, 0, 1})...)...)
	native(flow, 5, 1, 24, 10, 0, 1)
	long := make([]byte, 300)
	for i := range long {
		long[i] = byte(i)
	}
	native(linkState, long...)
	native(linkState, long[:299]...)

	// Keys no wire NLRI produces: text keys of the JSON path, and identities
	// that share nothing with the NLRI or are empty.
	plainWire := []byte{24, 10, 0, 1}
	shapes = append(shapes,
		namedRoute{compactRouteKey{Fam: family.IPv4Unicast}, plainWire},
		namedRoute{routeKeyFromStrings(family.IPv4Unicast, "10.0.1.77/24", 0), plainWire},
		namedRoute{routeKeyFromStrings(family.IPv4Unicast, "10.9.9.0/24", 0), plainWire},
		namedRoute{routeKeyFromStrings(family.IPv4Unicast, "10.9.8.0/24", 0), nil},
		namedRoute{routeKeyFromStrings(family.IPv6Unicast, "10.0.1.0/24", 0), plainWire},
		namedRoute{compactRouteKey{Fam: evpn, NLRI: unique.Make("")}, []byte{1, 2, 3}},
		namedRoute{compactRouteKey{Fam: evpn, NLRI: unique.Make("mac route")}, []byte{2, 3, 1, 1, 1}},
		namedRoute{compactRouteKey{Fam: evpn, NLRI: unique.Make("mac route")}, []byte{2, 3, 9, 9, 9}},
		namedRoute{compactRouteKey{Fam: evpn, NLRI: unique.Make("x")}, nil},
	)
	return shapes
}

// equivalence drives the store and the model with the same operations.
type equivalence struct {
	t       *testing.T
	random  *rand.Rand
	seed    uint64
	op      int
	store   *receivedStore
	model   map[receivedPeer]modelTable
	peers   []receivedPeer
	routes  []namedRoute
	waiting []waitingRoute
	message uint64
}

// waitingRoute holds its UPDATE outside the table, as one pending validation.
type waitingRoute struct {
	peer  receivedPeer
	ref   receivedRef
	route *modelRoute
}

func newEquivalence(t *testing.T, seed uint64) *equivalence {
	e := &equivalence{
		t: t, seed: seed, random: rand.New(rand.NewPCG(seed, 0)), //nolint:gosec // a test sequence, printed to repeat it
		store:  newTestStore(t),
		model:  make(map[receivedPeer]modelTable),
		routes: routeShapes(t),
	}
	for i := range byte(3) {
		e.peers = append(e.peers, receivedPeer{address: netip.AddrFrom4([4]byte{192, 0, 2, i}), owner: uint64(i) + 1})
	}
	for i := range uint32(4000) {
		wire := []byte{32, 11, byte(i >> 8), byte(i), 1}
		fam := family.IPv4Unicast
		if i%4 == 0 {
			wire = []byte{64, 0x20, 1, 0xd, 0xb8, byte(i >> 8), byte(i), 0, 0}
			fam = family.IPv6Unicast
		}
		prefix, ok := nlri.WirePrefixToKey(wire, fam)
		require.True(t, ok)
		e.routes = append(e.routes, namedRoute{routeKeyFromWire(fam, prefix, i%3), wire})
	}
	return e
}

func (e *equivalence) at() string { return fmt.Sprintf("seed %d, operation %d", e.seed, e.op) }

// attributes builds an attribute section and what the store has to keep of it,
// from parts whose place it knows, so the expected octets do not come from the
// splitter. NEXT_HOP can be in order, last, extended, doubled or too long.
// leftOut says that the store takes it out.
func (e *equivalence) attributes(nextHop []byte) (received, kept []byte, leftOut bool) {
	header := []byte{0x40, 3, byte(len(nextHop))}
	extended := e.random.IntN(6) == 0
	if extended {
		header = []byte{0x50, 3, 0, byte(len(nextHop))}
	}
	part := slices.Concat(header, nextHop)
	early, late := e.random.IntN(2) == 0, e.random.IntN(5) == 0
	community := e.random.IntN(3) == 0
	tail := e.random.IntN(20) == 0
	// It goes only when it is alone, in the relay's form, and before every
	// attribute of a higher code.
	outOfOrder := late && community
	keepNextHop := early == late || extended || len(nextHop) != 4 || tail || outOfOrder
	add := func(keep bool, octets ...byte) {
		received = append(received, octets...)
		if keep {
			kept = append(kept, octets...)
		}
	}
	if e.random.IntN(10) != 0 {
		add(true, 0x40, 1, 1, byte(e.random.IntN(3)))
		add(true, 0x40, 2, 6, 2, 1, 0, 0, 0, byte(e.random.IntN(40)))
	}
	if early {
		add(keepNextHop, part...)
	}
	if e.random.IntN(3) == 0 {
		add(false, 0x90, 14, 0, 6, 0, 2, 1, 0, 0, byte(e.op))
	}
	if community {
		add(true, 0xc0, 8, 4, 0xfd, 0xe8, 0, byte(e.random.IntN(4)))
	}
	if e.random.IntN(5) == 0 {
		add(false, 0x80, 15, 4, 0, 1, 1, byte(e.op))
	}
	if late {
		add(keepNextHop, part...)
	}
	if tail {
		add(true, 0x40, 3, 250, 1, 2)
	}
	return received, kept, !keepNextHop
}

// update builds one UPDATE and the route the model keeps of it.
func (e *equivalence) update(peer receivedPeer) (*receivedUpdate, modelRoute) {
	nextHop := make([]byte, []int{4, 12, 16, 24, 32, 48}[e.random.IntN(6)])
	nextHop[0] = byte(e.random.IntN(5))
	received, kept, leftOut := e.attributes(nextHop)
	e.message += uint64(e.random.IntN(3))
	facts := updateFacts{
		messageID: e.message, policyEpoch: uint64(1 + e.random.IntN(3)), owner: peer.owner,
		receipt: peer.owner * 10, connectionID: uint64(1 + e.random.IntN(2)), hasPathID: e.random.IntN(2) == 0,
		nextHopLeftOut: leftOut,
	}
	if e.random.IntN(8) == 0 {
		facts.messageID = 0
	}
	if e.random.IntN(6) == 0 {
		facts.importFiltered = true
		facts.filterStep = []string{"", "deny-bogons", "prefix-limit"}[e.random.IntN(3)]
	}
	return &receivedUpdate{
			attributes: received, nextHop: nextHop, messageID: facts.messageID, policyEpoch: facts.policyEpoch,
			owner: facts.owner, receipt: facts.receipt, connectionID: facts.connectionID, hasPathID: facts.hasPathID,
			importFiltered: facts.importFiltered, filterStep: facts.filterStep,
		},
		modelRoute{attributes: kept, nextHop: nextHop, facts: routeFacts{updateFacts: facts}}
}

func (e *equivalence) verdict() routeVerdict {
	return routeVerdict{
		validationState: uint8(e.random.IntN(int(recordStateMax) + 1)),
		ineligible:      e.random.IntN(3) == 0,
		retained:        e.random.IntN(4) == 0,
	}
}

// put stores route in both.
func (e *equivalence) put(peer receivedPeer, ref receivedRef, route *modelRoute) {
	require.NoError(e.t, e.store.open(peer).put(route.key, route.nlri, ref, route.facts.routeVerdict), e.at())
	route.facts.sequence = e.store.sequence
	if e.model[peer] == nil {
		e.model[peer] = make(modelTable)
	}
	e.model[peer][route.key] = route
	e.check(peer, route.key)
}

func (e *equivalence) announce(peer receivedPeer) {
	update, shared := e.update(peer)
	ref, err := e.store.open(peer).receive(update)
	require.NoError(e.t, err, e.at())
	for range 1 + e.random.IntN(12) {
		named := e.pick()
		route := shared
		route.key, route.nlri = named.key, named.nlri
		route.facts.family, route.facts.pathID = named.key.Fam, named.key.PathID
		if e.random.IntN(8) == 0 {
			route.facts.routeVerdict = e.verdict()
			e.store.open(peer).hold(ref)
			e.waiting = append(e.waiting, waitingRoute{peer, ref, &route})
			continue
		}
		e.put(peer, ref, &route)
	}
	e.store.table(peer).release(ref)
}

// pick favors the shapes, which are few and collide.
func (e *equivalence) pick() namedRoute {
	if e.random.IntN(4) == 0 {
		return e.routes[e.random.IntN(len(e.routes)-4000)]
	}
	return e.routes[e.random.IntN(len(e.routes))]
}

// settle stores or discards one waiting route.
func (e *equivalence) settle() {
	if len(e.waiting) == 0 {
		return
	}
	i := e.random.IntN(len(e.waiting))
	waiting := e.waiting[i]
	e.waiting = slices.Delete(e.waiting, i, i+1)
	require.Equal(e.t, waiting.route.facts.updateFacts, e.store.table(waiting.peer).updateFacts(waiting.ref), e.at())
	if e.random.IntN(3) != 0 {
		e.put(waiting.peer, waiting.ref, waiting.route)
	}
	e.store.table(waiting.peer).release(waiting.ref)
}

// restamp pins some routes, lets others replace a few, and restamps the pins.
func (e *equivalence) restamp(peer receivedPeer) {
	table := e.store.table(peer)
	pins := make(map[compactRouteKey]routePin)
	table.walkAfter(0, func(route storedRoute) bool {
		if e.random.IntN(3) != 0 {
			facts := route.facts()
			pins[route.key()] = facts.pin()
		}
		return true
	})
	e.announce(peer)
	const epoch = 9
	pass := e.store.open(peer).restampTo(epoch)
	for key, pin := range pins {
		want := e.model[peer][key]
		same := want != nil && want.facts.messageID == pin.messageID && want.facts.connectionID == pin.connectionID
		if same && pin.messageID == 0 {
			same = want.facts.sequence == pin.sequence
		}
		restamped, err := pass.route(key, pin)
		require.NoError(e.t, err, e.at())
		require.Equal(e.t, same, restamped, e.at())
		if same {
			want.facts.policyEpoch = epoch
		}
	}
	for i := range e.waiting {
		if e.waiting[i].peer != peer {
			continue
		}
		ref, err := pass.held(e.waiting[i].ref)
		require.NoError(e.t, err, e.at())
		e.waiting[i].ref = ref
		e.waiting[i].route.facts.policyEpoch = epoch
	}
}

func (e *equivalence) step() {
	peer := e.peers[e.random.IntN(len(e.peers))]
	key := e.pick().key
	_, stored := e.model[peer][key]
	switch roll := e.random.IntN(1000); {
	case roll < 300:
		e.announce(peer)
	case roll < 800:
		require.Equal(e.t, stored, e.store.open(peer).remove(key), e.at())
		delete(e.model[peer], key)
	case roll < 860:
		e.settle()
	case roll < 930:
		if route, found := e.store.table(peer).lookup(key); found {
			verdict := e.verdict()
			require.NoError(e.t, route.setVerdict(verdict), e.at())
			e.model[peer][key].facts.routeVerdict = verdict
		}
	case roll < 997:
		moved, err := e.store.open(peer).resequence(key)
		require.NoError(e.t, err, e.at())
		require.Equal(e.t, stored, moved, e.at())
		if stored {
			e.model[peer][key].facts.sequence = e.store.sequence
		}
	case roll < 999:
		e.restamp(peer)
	default:
		if e.random.IntN(4) == 0 {
			e.drop(peer)
		}
	}
	e.check(peer, key)
}

func (e *equivalence) drop(peer receivedPeer) {
	e.store.drop(peer)
	delete(e.model, peer)
	e.waiting = slices.DeleteFunc(e.waiting, func(w waitingRoute) bool { return w.peer == peer })
}

// check compares one key.
func (e *equivalence) check(peer receivedPeer, key compactRouteKey) {
	want := e.model[peer][key]
	route, stored := e.store.table(peer).lookup(key)
	require.Equal(e.t, want != nil, stored, e.at())
	if stored {
		e.same(want, route)
	}
}

func (e *equivalence) same(want *modelRoute, route storedRoute) {
	if want.key != route.key() {
		require.Equal(e.t, want.key, route.key(), e.at())
	}
	if want.facts != route.facts() {
		require.Equal(e.t, want.facts, route.facts(), e.at())
	}
	attributes, nextHop, err := route.octets()
	require.NoError(e.t, err, e.at())
	require.True(e.t, bytes.Equal(want.attributes, attributes), "%s: attributes %x, want %x", e.at(), attributes, want.attributes)
	require.True(e.t, bytes.Equal(want.nextHop, nextHop), "%s: next hop %x, want %x", e.at(), nextHop, want.nextHop)
	wire := route.appendNLRI(nil)
	require.True(e.t, bytes.Equal(want.nlri, wire), "%s: NLRI %x, want %x", e.at(), wire, want.nlri)
}

// checkAll compares every table, from the start and from a cursor.
func (e *equivalence) checkAll() {
	for _, peer := range e.peers {
		table := e.store.table(peer)
		want := e.model[peer].sorted()
		filtered := 0
		for _, route := range want {
			if route.facts.importFiltered {
				filtered++
			}
		}
		require.Equal(e.t, len(want), table.length(), e.at())
		require.Equal(e.t, filtered, table.importFiltered(), e.at())
		cursor := uint64(0)
		for range 3 {
			rest := want[slices.IndexFunc(append(want, &modelRoute{facts: routeFacts{sequence: 1 << 63}}),
				func(route *modelRoute) bool { return route.facts.sequence > cursor }):]
			seen := 0
			table.walkAfter(cursor, func(route storedRoute) bool {
				require.Less(e.t, seen, len(rest), e.at())
				e.same(rest[seen], route)
				seen++
				return true
			})
			require.Equal(e.t, len(rest), seen, "%s: cursor %d", e.at(), cursor)
			cursor = e.random.Uint64N(e.store.sequence + 2)
		}
	}
}

// TestCompactStoreRandomizedEquivalence runs the same random operations on the
// store and on a Go map with a sorted slice. 40000 operations for each of two
// seeds, the second new every run, take a few seconds. Before each full
// comparison everything released is freed, so a value that a route still needs
// and no longer holds is gone by then.
//
// VALIDATES: AC-1: every fact, every stored octet, the key, the counts and the
// replay order match for every class of route, and draining leaves nothing.
// PREVENTS: two keys merged or one split by how a route is stored, a sibling
// route changed by another's restamp, a leaked reference to shared octets, and
// one given back too early.
func TestCompactStoreRandomizedEquivalence(t *testing.T) {
	for _, seed := range []uint64{1, uint64(time.Now().UnixNano())} { //nolint:gosec // only a seed
		t.Logf("seed %d", seed)
		e := newEquivalence(t, seed)
		for e.op = range 40000 {
			e.step()
			if e.op%4000 == 3999 {
				require.Zero(t, e.store.shared.group.DrainForTest(), e.at())
				e.checkAll()
			}
		}
		// One peer goes at once, the others route by route.
		e.drop(e.peers[0])
		for _, waiting := range e.waiting {
			e.store.table(waiting.peer).release(waiting.ref)
		}
		for _, peer := range e.peers[1:] {
			table := e.store.open(peer) // the last operation can have dropped it
			for key := range e.model[peer] {
				require.True(t, table.remove(key), e.at())
			}
			require.Zero(t, table.length(), e.at())
			require.Zero(t, table.importFiltered(), e.at())
			require.Empty(t, table.updates.chunks, e.at())
			require.Empty(t, table.index.SegmentsForTest(), e.at())
			for class := range table.logs {
				require.Empty(t, table.logs[class].chunks, e.at())
			}
		}
		requireNothingShared(t, e.store.shared)
	}
}

// hostRoute is the n-th of a run of distinct IPv4 host routes.
func hostRoute(n uint32) namedRoute {
	wire := binary.BigEndian.AppendUint32([]byte{32}, 10<<24+n)
	return namedRoute{routeKeyFromWire(family.IPv4Unicast, netip.PrefixFrom(netip.AddrFrom4([4]byte(wire[1:])), 32), 0), wire}
}

// loadHostRoutes stores count host routes, perUpdate to an UPDATE, each UPDATE
// with its own attributes.
func loadHostRoutes(t *testing.T, table *receivedTable, count, perUpdate uint32) {
	t.Helper()
	for first := uint32(0); first < count; first += perUpdate {
		ref, err := table.receive(&receivedUpdate{
			attributes: binary.BigEndian.AppendUint32([]byte{0x80, 4, 4}, first),
			nextHop:    []byte{192, 0, 2, 1}, messageID: uint64(first) + 1, connectionID: 1, owner: 1,
		})
		require.NoError(t, err)
		for n := first; n < min(first+perUpdate, count); n++ {
			route := hostRoute(n)
			require.NoError(t, table.put(route.key, route.nlri, ref, routeVerdict{}))
		}
		table.release(ref)
	}
}

// TestReplayOctetsOutliveTheStore copies routes, drops their peer until their
// octets are freed, and stores others in their place. A second peer keeps a few
// of the attributes, so the memory around them stays in use and the freed places
// are written again. With nothing left, the tables would give that memory back,
// and octets that were only borrowed would still read right.
//
// VALIDATES: copied octets keep their value after their routes are removed, and
// routes of one UPDATE share one copy of the attributes.
// PREVENTS: a page relayed after the unlock reading reused or poisoned octets.
func TestReplayOctetsOutliveTheStore(t *testing.T) {
	store := newTestStore(t)
	peer := receivedPeer{address: netip.MustParseAddr("192.0.2.1"), owner: 1}
	table := store.open(peer)
	const count = 5000 // more than one block
	loadHostRoutes(t, table, count, 2)
	loadHostRoutes(t, store.open(receivedPeer{address: netip.MustParseAddr("192.0.2.2"), owner: 2}), 512, 2)
	var octets replayOctets
	var attributes, nextHops, wires [][]byte
	table.walkAfter(0, func(route storedRoute) bool {
		attr, nextHop, wire, err := octets.copyRoute(route)
		require.NoError(t, err)
		attributes, nextHops, wires = append(attributes, attr), append(nextHops, nextHop), append(wires, wire)
		return true
	})
	store.drop(peer)
	require.Nil(t, store.table(peer))
	require.Zero(t, store.shared.group.DrainForTest())
	require.Equal(t, 256, store.shared.attributes.Figures().Live, "what the second peer keeps")
	loadHostRoutes(t, store.open(peer), count, 1)
	require.Len(t, wires, count)
	for n := range uint32(count) {
		require.Equal(t, binary.BigEndian.AppendUint32([]byte{0x80, 4, 4}, n/2*2), attributes[n])
		require.Equal(t, []byte{192, 0, 2, 1}, nextHops[n])
		require.Equal(t, hostRoute(n).nlri, wires[n])
	}
	require.Same(t, &attributes[0][0], &attributes[1][0], "one UPDATE, one copy")
	require.NotSame(t, &attributes[1][0], &attributes[2][0])
}

// TestAttributesIDNamesTheAttributes stores equal and different attributes.
//
// VALIDATES: equal attributes have one ID across UPDATEs and peers, different
// ones have two, and attributes keep their ID for as long as any route holds
// them: while others are freed and stored, after the route that stored them
// went, and for the same attributes received again.
// PREVENTS: a filter verdict kept for one route used for another, or never
// found again.
func TestAttributesIDNamesTheAttributes(t *testing.T) {
	store := newTestStore(t)
	peers := []receivedPeer{limitsPeer, {address: netip.MustParseAddr("192.0.2.10"), owner: 2}}
	messageID := uint64(0)
	add := func(peer, route int, attributes ...byte) {
		t.Helper()
		messageID++
		table := store.open(peers[peer])
		ref, err := table.receive(&receivedUpdate{attributes: attributes, messageID: messageID})
		require.NoError(t, err)
		named := hostRoute(uint32(route))
		require.NoError(t, table.put(named.key, named.nlri, ref, routeVerdict{}))
		table.release(ref)
	}
	id := func(peer, route int) attributesRef {
		t.Helper()
		stored, found := store.table(peers[peer]).lookup(hostRoute(uint32(route)).key)
		require.True(t, found)
		return stored.attributesID()
	}
	med := []byte{0x80, 4, 4, 0, 0, 0, 1}
	other := []byte{0x80, 4, 4, 0, 0, 0, 2}
	unreach := []byte{0x80, 15, 3, 0, 2, 1}
	add(0, 0, other...)
	add(0, 1, med...)
	add(0, 2, slices.Concat(med, unreach)...)
	add(1, 1, med...)
	add(1, 2, other...)
	add(1, 3)
	add(1, 4, unreach...)

	first := id(0, 1)
	require.Equal(t, first, id(0, 2), "another UPDATE, equal once MP_UNREACH_NLRI is gone")
	require.Equal(t, first, id(1, 1), "another peer")
	require.NotEqual(t, first, id(1, 2))
	require.Equal(t, id(1, 3), id(1, 4), "neither has base attributes")
	require.NotEqual(t, first, id(1, 3))

	// other is freed, and new attributes of its size can take its place.
	require.True(t, store.table(peers[0]).remove(hostRoute(0).key))
	require.True(t, store.table(peers[1]).remove(hostRoute(2).key))
	require.Zero(t, store.shared.group.DrainForTest())
	const later = 200
	for n := range later {
		add(0, 10+n, 0x80, 4, 4, 9, 9, 9, byte(n))
	}
	require.Equal(t, first, id(0, 1))
	seen := map[attributesRef]bool{first: true}
	for n := range later {
		require.False(t, seen[id(0, 10+n)], "two attributes have one ID")
		seen[id(0, 10+n)] = true
	}
	// Both routes of the peer that stored med first go.
	require.True(t, store.table(peers[0]).remove(hostRoute(1).key))
	require.True(t, store.table(peers[0]).remove(hostRoute(2).key))
	require.Zero(t, store.shared.group.DrainForTest())
	require.Equal(t, first, id(1, 1))
	add(1, 5, med...)
	require.Equal(t, first, id(1, 5))
	route, found := store.table(peers[1]).lookup(hostRoute(1).key)
	require.True(t, found)
	attributes, _, err := route.octets()
	require.NoError(t, err)
	require.Equal(t, med, attributes)
}

// TestRestampSharesTheStoredOctets restamps one of two routes of one UPDATE.
//
// VALIDATES: the two records name the same stored octets, each with a reference
// of its own, and the tables were not asked to store them again.
// PREVENTS: a restamp of a large table that reads and hashes every attribute
// block under the store's lock, and a route whose octets go with its sibling.
func TestRestampSharesTheStoredOctets(t *testing.T) {
	store := newTestStore(t)
	table := store.open(limitsPeer)
	loadHostRoutes(t, table, 2, 2)
	stored := func() uint64 {
		return store.shared.attributes.Figures().Stored + store.shared.nextHops.Figures().Stored
	}
	lookup := func(n uint32) storedRoute {
		t.Helper()
		route, found := table.lookup(hostRoute(n).key)
		require.True(t, found)
		return route
	}
	before := stored()
	facts := lookup(0).facts()
	pass := table.restampTo(7)
	restamped, err := pass.route(hostRoute(0).key, facts.pin())
	require.NoError(t, err)
	require.True(t, restamped)

	require.Equal(t, before, stored())
	require.Equal(t, uint64(7), lookup(0).facts().policyEpoch)
	require.Zero(t, lookup(1).facts().policyEpoch)
	require.NotEqual(t, lookup(0).header().receivedRef(), lookup(1).header().receivedRef())
	require.Equal(t, lookup(1).attributesID(), lookup(0).attributesID())

	require.True(t, table.remove(hostRoute(1).key))
	require.Zero(t, store.shared.group.DrainForTest())
	attributes, nextHop, err := lookup(0).octets()
	require.NoError(t, err)
	require.Equal(t, []byte{0x80, 4, 4, 0, 0, 0, 0}, attributes)
	require.Equal(t, []byte{192, 0, 2, 1}, nextHop)
}
