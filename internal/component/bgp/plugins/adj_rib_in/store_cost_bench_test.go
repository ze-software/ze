// Design: docs/architecture/plugin/rib-storage-design.md -- How bgp-adj-rib-in stores a route: what that costs
// Related: store_cost_compact_test.go -- what these ask of the store itself
//
// These benchmarks drive the plugin from a received UPDATE to the routes that a
// replay hands over, and name nothing of the store. So the same file measures a
// store with other insides, which needs a store_cost_compact_test.go of its own.
// Each of them stores one table for each turn: run one with -benchtime=1x, without
// the race detector, and alone when its times count. The ingest times include the
// collection of what the benchmark itself allocates for the UPDATEs, which is the
// same for every store.

package adj_rib_in

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/netip"
	"runtime"
	"strconv"
	"testing"
	"time"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/storecost"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// costRoutesPerBlock is how many routes of a neighbor have equal attributes:
	// 1,048,248 routes with 148,484 attribute blocks in the recorded table of
	// docs/architecture/pool-architecture.md.
	costRoutesPerBlock = 7
	// costEventBatch is how many UPDATEs are built before they are received, so
	// that building them is not in the time of receiving them.
	costEventBatch = 4096
	// costArenaOctets holds the bodies of one batch.
	costArenaOctets = 8 << 20
	// costBodySlack is more than the fields of a body take beside what an UPDATE
	// brings: two lengths, and the head of an MP attribute.
	costBodySlack = 32
	// costRouteOctets is what the routes of a grouped UPDATE may take. It leaves
	// room for the attributes in the 4096 octets of a message.
	costRouteOctets = 2048
	// costWithdrawEvery picks the routes whose withdrawal is timed one by one.
	costWithdrawEvery = 16
	// costArrivalChunk is how many UPDATE records AC-3 of
	// spec-compact-adj-rib-in-storage counts to an arrival chunk.
	costArrivalChunk = 256
	// costJSONRoutesMax is the largest table that replay also carries as JSON. That
	// costs the same for each route of a larger one, and minutes in all.
	costJSONRoutesMax = 2_000_000
)

// costTarget is the neighbor that comes up and gets the replay. It has no routes.
var costTarget = netip.MustParseAddr("203.0.113.1")

// costUpdate is one UPDATE to receive. Its octets are good until the next one.
type costUpdate struct {
	peer       int
	family     family.Family
	withdraw   bool
	attributes []byte
	// nextHop goes into MP_REACH_NLRI. It is empty for IPv4 unicast routes in the
	// NLRI field of the UPDATE, whose NEXT_HOP is in attributes.
	nextHop []byte
	nlris   []byte
}

// costRun is one store with what is measured on it.
type costRun struct {
	b         *testing.B
	r         *AdjRIBInManager
	addresses []netip.Addr
	names     []string
	peerOf    map[string]int
	context   bgpctx.ContextID
	message   uint64
	events    []*rpc.StructuredEvent
	arena     []byte
	received  storecost.Watch
	before    int64 // heap before the store was made
}

func newCostRun(b *testing.B, peers int) *costRun {
	b.Helper()
	id, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	if err != nil {
		b.Fatal(err)
	}
	run := &costRun{
		b: b, context: id, peerOf: make(map[string]int),
		events: make([]*rpc.StructuredEvent, 0, costEventBatch),
		arena:  make([]byte, 0, costArenaOctets),
	}
	for peer := range peers {
		address := netip.AddrFrom4(costPeerAddress(peer))
		run.addresses = append(run.addresses, address)
		run.names = append(run.names, address.String())
		run.peerOf[address.String()] = peer
	}
	run.before = storecost.LiveHeap()
	run.r = benchManager(b)
	return run
}

func costPeerAddress(peer int) [4]byte { return [4]byte{198, 18, byte(peer >> 8), byte(peer)} }

// heap is what the store takes. The queue of UPDATEs MUST be empty.
func (c *costRun) heap() int64 {
	octets := storecost.LiveHeap() - c.before
	runtime.KeepAlive(c.r)
	return octets
}

func (c *costRun) stored() int {
	stored := 0
	for _, address := range c.addresses {
		stored += costStored(c.r, address)
	}
	return stored
}

// add queues one UPDATE. flush MUST follow the last one.
func (c *costRun) add(update *costUpdate) {
	if len(c.events) == costEventBatch {
		c.flush()
	}
	room := costBodySlack + len(update.attributes) + len(update.nextHop) + len(update.nlris)
	if cap(c.arena)-len(c.arena) < room {
		c.flush()
	}
	start := len(c.arena)
	c.arena = appendCostBody(c.arena, update)
	wire := wireu.NewWireUpdate(c.arena[start:len(c.arena):len(c.arena)], c.context)
	attributes, err := wire.Attrs()
	if err != nil {
		c.b.Fatal(err)
	}
	c.message++
	c.events = append(c.events, &rpc.StructuredEvent{
		EventType: rpc.EventKindUpdate, PeerAddress: c.names[update.peer],
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: c.message, SourceReceipt: 1, WireUpdate: wire, AttrsWire: attributes,
		},
	})
}

// flush gives the queued UPDATEs to the plugin.
func (c *costRun) flush() {
	c.received.Time(c.b, c.receive)
}

func (c *costRun) receive() {
	for _, event := range c.events {
		c.r.handleReceivedStructured(event)
	}
	clear(c.events)
	c.events, c.arena = c.events[:0], c.arena[:0]
}

// appendCostBody appends the body of an UPDATE message.
//
//	| withdrawn octets (2) | withdrawn | attribute octets (2) | attributes | NLRI |
//
// RFC 4760 Section 3 has MP_REACH_NLRI as AFI (2), SAFI (1), next-hop octets (1),
// next hop, reserved (1) and NLRI. Section 4 has MP_UNREACH_NLRI as AFI, SAFI and
// the withdrawn routes.
func appendCostBody(dst []byte, update *costUpdate) []byte {
	const extendedOptional = 0x90 // RFC 4271 Section 4.3: optional, with two octets of length
	plain := update.family == family.IPv4Unicast && len(update.nextHop) == 0
	if plain {
		if update.withdraw {
			dst = binary.BigEndian.AppendUint16(dst, uint16(len(update.nlris)))
			dst = append(dst, update.nlris...)
			return append(dst, 0, 0)
		}
		dst = append(dst, 0, 0)
		dst = binary.BigEndian.AppendUint16(dst, uint16(len(update.attributes)))
		dst = append(dst, update.attributes...)
		return append(dst, update.nlris...)
	}
	code, value := attribute.AttrMPReachNLRI, 5+len(update.nextHop)+len(update.nlris)
	if update.withdraw {
		code, value = attribute.AttrMPUnreachNLRI, 3+len(update.nlris)
	}
	dst = append(dst, 0, 0)
	dst = binary.BigEndian.AppendUint16(dst, uint16(4+value+len(update.attributes)))
	dst = append(dst, extendedOptional, byte(code))
	dst = binary.BigEndian.AppendUint16(dst, uint16(value))
	dst = binary.BigEndian.AppendUint16(dst, uint16(update.family.AFI))
	dst = append(dst, byte(update.family.SAFI))
	if !update.withdraw {
		dst = append(dst, byte(len(update.nextHop)))
		dst = append(dst, update.nextHop...)
		dst = append(dst, 0)
	}
	dst = append(dst, update.nlris...)
	return append(dst, update.attributes...)
}

// load receives a whole table and reports what it takes. announce answers how many
// routes it gave, and load fails when the store holds another number.
func (c *costRun) load(announce func(add func(*costUpdate)) (routes int)) {
	c.b.Helper()
	routes := announce(c.add)
	c.flush()
	c.requireStored(routes)
	c.received.Report(c.b, "ingest", routes)
	storecost.ReportHeap(c.b, "heap", c.heap(), routes)
	storecost.ReportCollection(c.b)
	runtime.KeepAlive(c.r)
	c.b.ReportMetric(float64(routes), "routes")
}

func (c *costRun) requireStored(routes int) {
	c.b.Helper()
	if stored := c.stored(); stored != routes {
		c.b.Fatalf("the store holds %d routes, want %d", stored, routes)
	}
}

// replay gives every stored route to a neighbor that came up, twice. The first
// time it only builds the pages and takes their records. The second time it is the
// replay owner (bgp-rs, bgp-rr), which asks for each page by command and gets it as
// the JSON that carries it between plugins. A table above costJSONRoutesMax is only
// replayed the first way.
func (c *costRun) replay() {
	c.b.Helper()
	stored := c.stored()
	routes, octets := 0, 0
	relay := func(_ context.Context, _ string, records []rpc.StoredRoute) error {
		for i := range records {
			octets += len(records[i].Attr) + len(records[i].NextHop) + len(records[i].NLRI)
		}
		routes += len(records)
		return nil
	}
	var pages storecost.Watch
	pages.Time(c.b, func() {
		c.eachPage(func(records []rpc.StoredRoute) {
			if err := relay(c.b.Context(), "", records); err != nil {
				c.b.Fatal(err)
			}
		})
	})
	if routes != stored {
		c.b.Fatalf("the pages held %d routes, want %d", routes, stored)
	}
	pages.Report(c.b, "replay", routes)
	c.b.ReportMetric(float64(octets)/float64(routes), "replay-B/route")

	if stored > costJSONRoutesMax {
		c.b.Logf("%d routes are not replayed as JSON: the limit is %d", stored, costJSONRoutesMax)
		return
	}
	routes = 0
	var owner storecost.Watch
	owner.Time(c.b, func() {
		if _, err := ribevents.RelayReplay(c.b.Context(), c.dispatch, relay, costTarget.String(), 0, ""); err != nil {
			c.b.Fatal(err)
		}
	})
	if routes != stored {
		c.b.Fatalf("the owner relayed %d routes, want %d", routes, stored)
	}
	owner.Report(c.b, "replay-json", routes)
}

// eachPage builds the pages of a whole replay, one after the other.
func (c *costRun) eachPage(visit func(records []rpc.StoredRoute)) {
	cursor := uint64(0)
	for {
		page := c.r.buildReplayPage(costTarget, cursor, unboundedReplay(), ribevents.ReplayPageBudget)
		visit(page.Routes)
		if !page.More {
			return
		}
		cursor = page.LastIndex
	}
}

// dispatch answers a command of the replay owner as the engine does.
func (c *costRun) dispatch(_ context.Context, command string, args ...string) (string, json.RawMessage, error) {
	status, data, err := c.r.handleCommand(command, args, "")
	if err != nil {
		return status, nil, err
	}
	encoded, err := json.Marshal(data)
	return status, encoded, err
}

// withdrawSome withdraws one route in costWithdrawEvery, each in an UPDATE of its
// own, and reports the mean and the longest time of one. Both are on the clock, so
// on a busy machine the longest is that of the machine.
func (c *costRun) withdrawSome() {
	c.b.Helper()
	stored := c.stored()
	var withdrawn []costUpdate
	seen := 0
	c.eachPage(func(records []rpc.StoredRoute) {
		for i := range records {
			seen++
			if seen%costWithdrawEvery != 0 {
				continue
			}
			fam, known := family.LookupFamily(records[i].Family)
			if !known {
				c.b.Fatalf("the replay names a family that Ze does not know: %q", records[i].Family)
			}
			withdrawn = append(withdrawn, costUpdate{
				peer: c.peerOf[records[i].SourcePeer], family: fam, withdraw: true,
				// The record shares a block of octets with the whole page.
				nlris: bytes.Clone(records[i].NLRI),
			})
		}
	})
	if len(withdrawn) == 0 {
		c.b.Fatalf("%d routes are too few to withdraw one in %d", stored, costWithdrawEvery)
	}
	var total, longest time.Duration
	for i := range withdrawn {
		c.add(&withdrawn[i])
		start := time.Now()
		c.receive()
		took := time.Since(start)
		total += took
		longest = max(longest, took)
	}
	c.requireStored(stored - len(withdrawn))
	c.b.ReportMetric(float64(total)/float64(len(withdrawn)), "withdraw-ns/route")
	c.b.ReportMetric(float64(longest)/float64(time.Microsecond), "withdraw-max-us")
}

// leave ends the sessions of the peers from first on, as the plugin does for a
// neighbor that goes down.
func (c *costRun) leave(first int) {
	c.b.Helper()
	before := c.stored()
	var gone storecost.Watch
	gone.Time(c.b, func() {
		for _, address := range c.addresses[first:] {
			c.r.mu.Lock()
			c.r.removeObservedRoutesLocked(address)
			c.r.unlockValidation()
		}
	})
	gone.Report(c.b, "drop", before-c.stored())
}

// leaveAll ends every session and reports what is left of the store: at once, and
// when the attribute tables are at rest, which is what a router keeps.
func (c *costRun) leaveAll() {
	c.b.Helper()
	c.leave(0)
	c.requireStored(0)
	storecost.ReportLeft(c.b, "left-waiting", c.heap())
	settleCostStore(c.b, c.r)
	storecost.ReportLeft(c.b, "left", c.heap())
}

// costTable is a table that is computed and needs no recording.
type costTable struct {
	name   string
	family family.Family
	peers  int
	routes int // that each peer announces
	// pool is how many prefixes the peers announce together, each of them a part.
	// Zero gives every peer the same prefixes.
	pool    int
	nlri    func(dst []byte, prefix int) []byte
	nextHop func(peer int) []byte // nil puts NEXT_HOP into the attributes
}

// The synthetic tables. Their sizes are round numbers near those of a full table
// of the Internet, and of a provider that sells labeled and VPN routes.
var (
	costIPv4 = costTable{name: "ipv4", family: family.IPv4Unicast, peers: 1, routes: 1_000_000, nlri: costIPv4NLRI}
	costIPv6 = costTable{
		name: "ipv6", family: family.IPv6Unicast, peers: 1, routes: 220_000, nlri: costIPv6NLRI,
		nextHop: func(peer int) []byte {
			return append([]byte{0x20, 1, 0xd, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0}, costPeerOctets(peer)...)
		},
	}
	costLabeled = costTable{
		name: "labeled", family: family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel},
		peers: 1, routes: 250_000, nlri: costLabeledNLRI, nextHop: costPeerOctets,
	}
	costVPN = costTable{
		name: "vpn", family: family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN},
		peers: 1, routes: 250_000, nlri: costVPNNLRI,
		nextHop: func(peer int) []byte { return append(make([]byte, 8), costPeerOctets(peer)...) },
	}
	// Each prefix of the exchange comes from 20 of its 100 members.
	costExchange = costTable{
		name: "exchange", family: family.IPv4Unicast, peers: 100, routes: 10_000, pool: 50_000, nlri: costIPv4NLRI,
	}
	costHalf = costTable{name: "half", family: family.IPv4Unicast, peers: 10, routes: 100_000, nlri: costIPv4NLRI}
)

func costPeerOctets(peer int) []byte {
	address := costPeerAddress(peer)
	return address[:]
}

// costIPv4NLRI appends the n-th /24 from 1.0.0.0 on.
func costIPv4NLRI(dst []byte, n int) []byte {
	return append(dst, 24, byte(1+n>>16), byte(n>>8), byte(n))
}

// costIPv6NLRI appends the n-th /48 of 2a00::/16.
func costIPv6NLRI(dst []byte, n int) []byte {
	return binary.BigEndian.AppendUint32(append(dst, 48, 0x2a, 0), uint32(n))
}

// appendCostLabel appends the label of the n-th route, as the bottom of the stack.
// n is below 2^20 - 16, so each route has a label of its own.
func appendCostLabel(dst []byte, n int) []byte {
	field := (n+16)<<4 | 1
	return append(dst, byte(field>>16), byte(field>>8), byte(field))
}

func costLabeledNLRI(dst []byte, n int) []byte {
	dst = appendCostLabel(append(dst, 24+24), n)
	return append(dst, byte(1+n>>16), byte(n>>8), byte(n))
}

// costVPNNLRI appends the n-th prefix, under one of 100 Route Distinguishers.
func costVPNNLRI(dst []byte, n int) []byte {
	dst = appendCostLabel(append(dst, 24+64+24), n)
	dst = append(dst, 0, 0, 0xfd, 0xe9, 0, 0, 0, byte(n%100))
	return append(dst, byte(1+n>>16), byte(n>>8), byte(n))
}

// attributes appends the attributes of one block of routes of peer, in the order
// of their codes: a path of three to six systems that ends at one of this block
// alone, and communities that other blocks have too.
func (t *costTable) attributes(dst []byte, peer, block int) []byte {
	number := func(n int) { dst = binary.BigEndian.AppendUint32(dst, uint32(n)) }
	systems := 3 + block%4
	dst = append(dst, 0x40, 1, 1, 0, 0x40, 2, byte(2+4*systems), 2, byte(systems))
	number(4_200_000_000 + peer)
	for transit := range systems - 2 {
		number(3000 + (block*7+transit*13)%800)
	}
	number(100_000 + block)
	if t.nextHop == nil {
		dst = append(dst, 0x40, 3, 4)
		dst = append(dst, costPeerOctets(peer)...)
	}
	if block%3 == 0 {
		dst = append(dst, 0x80, 4, 4)
		number(block % 50)
	}
	communities := 1 + block%3
	dst = append(dst, 0xc0, 8, byte(4*communities))
	for i := range communities {
		number((64_500+i)<<16 | block%200)
	}
	if t.family.SAFI == family.SAFIVPN {
		dst = append(dst, 0xc0, 16, 8, 0, 2, 0xfd, 0xe9)
		number(block % 100)
	}
	return dst
}

// blocks is how many attribute blocks each peer has.
func (t *costTable) blocks() int { return t.routes / costRoutesPerBlock }

// prefix is the n-th prefix that peer announces.
func (t *costTable) prefix(peer, n int) int {
	if t.pool == 0 {
		return n
	}
	// The steps of one peer end before they meet its first prefix again.
	return (peer*491 + n*(t.pool/t.routes)) % t.pool
}

// announce gives every route of the table, and answers how many that is. The peers
// announce at the same time, so their UPDATEs alternate. Grouped, an UPDATE has all
// routes of one block. Otherwise each route has an UPDATE of its own, and the next
// one has other attributes, as in a table that is read in the order of its prefixes.
func (t *costTable) announce(grouped bool, add func(*costUpdate)) (routes int) {
	updates, step := t.routes, t.routes
	if grouped {
		updates, step = t.blocks(), t.blocks()
	}
	var attributes, nlris []byte
	for first := range updates {
		for peer := range t.peers {
			attributes, nlris = t.attributes(attributes[:0], peer, first%t.blocks()), nlris[:0]
			for n := first; n < t.routes; n += step {
				nlris = t.nlri(nlris, t.prefix(peer, n))
			}
			update := costUpdate{peer: peer, family: t.family, attributes: attributes, nlris: nlris}
			if t.nextHop != nil {
				update.nextHop = t.nextHop(peer)
			}
			add(&update)
		}
	}
	return t.peers * t.routes
}

func costArrival(grouped bool) string {
	if grouped {
		return "grouped"
	}
	return "ungrouped"
}

// BenchmarkCompactStoreMemoryAndReplay stores a full IPv4 and IPv6 table, a
// labeled and a VPN one, and the table of an exchange.
//
// VALIDATES: AC-3 of spec-compact-adj-rib-in-storage: the live heap of a route, one
// collection, the replay to a neighbor that comes up, and what is left when the
// neighbors are gone.
// PREVENTS: a figure for the memory of a route that nobody else can repeat.
func BenchmarkCompactStoreMemoryAndReplay(b *testing.B) {
	for _, table := range []costTable{costIPv4, costIPv6, costLabeled, costVPN, costExchange} {
		for _, grouped := range []bool{false, true} {
			b.Run(table.name+"/"+costArrival(grouped), func(b *testing.B) {
				for b.Loop() {
					run := newCostRun(b, table.peers)
					run.load(func(add func(*costUpdate)) int { return table.announce(grouped, add) })
					run.replay()
					run.withdrawSome()
					run.leaveAll()
				}
			})
		}
	}
}

// BenchmarkCompactStoreHalfThePeersLeave ends five of ten sessions.
//
// VALIDATES: AC-3 of spec-compact-adj-rib-in-storage: when half of the neighbors
// left, the heap is that of the routes that stay, and they still replay.
// PREVENTS: memory of a neighbor that left, kept until the others leave too.
func BenchmarkCompactStoreHalfThePeersLeave(b *testing.B) {
	table := costHalf
	for _, grouped := range []bool{false, true} {
		b.Run(costArrival(grouped), func(b *testing.B) {
			for b.Loop() {
				run := newCostRun(b, table.peers)
				run.load(func(add func(*costUpdate)) int { return table.announce(grouped, add) })
				run.leave(table.peers / 2)
				settleCostStore(b, run.r)
				staying := table.peers / 2 * table.routes
				run.requireStored(staying)
				storecost.ReportHeap(b, "half-heap", run.heap(), staying)
				run.replay()
				run.leaveAll()
			}
		})
	}
}

// BenchmarkCompactStoreScatteredWithdrawals announces each route in an UPDATE of
// its own, and withdraws all of them except one in each run of 256 UPDATEs.
//
// VALIDATES: AC-3 of spec-compact-adj-rib-in-storage: what a surviving route takes
// when it alone keeps an arrival chunk, and that the chunks stay within the bound of
// Known Limitations.
// PREVENTS: the worst case of the store staying a guess.
func BenchmarkCompactStoreScatteredWithdrawals(b *testing.B) {
	const survivors = 2000
	table := costIPv4
	table.routes = survivors * costArrivalChunk
	for b.Loop() {
		run := newCostRun(b, 1)
		run.load(func(add func(*costUpdate)) int { return table.announce(false, add) })
		withdrawal := costUpdate{family: table.family, withdraw: true}
		for n := range table.routes {
			if n%costArrivalChunk == costArrivalChunk/2 {
				continue
			}
			withdrawal.nlris = table.nlri(withdrawal.nlris, n)
			if len(withdrawal.nlris) >= costRouteOctets {
				run.add(&withdrawal)
				withdrawal.nlris = withdrawal.nlris[:0]
			}
		}
		run.add(&withdrawal)
		run.flush()
		settleCostStore(b, run.r)
		run.requireStored(survivors)
		storecost.ReportHeap(b, "scattered-heap", run.heap(), survivors)
		reportCostChunks(b, run.r, run.addresses[0], table.routes)
		run.replay()
		run.leaveAll()
	}
}

// costRecordedGroup is what the routes of one UPDATE have in common.
type costRecordedGroup struct {
	neighbor            int
	ipv6                bool
	attributes, nextHop string
}

// hasRecordedNextHop reports whether route came with a next hop. The plugin does
// not store one without, because nobody can relay it.
func hasRecordedNextHop(route *storecost.Route) bool {
	if len(route.NextHop) != 0 {
		return true
	}
	if route.IPv6 {
		return false
	}
	_, _, _, found := attribute.AttrFind(route.Attributes, attribute.AttrNextHop)
	return found
}

func recordedUpdate(route *storecost.Route) costUpdate {
	update := costUpdate{
		peer: route.Neighbor, family: family.IPv4Unicast, attributes: route.Attributes, nextHop: route.NextHop,
	}
	if route.IPv6 {
		update.family = family.IPv6Unicast
	}
	return update
}

// announceRecorded gives the routes of one batch of a recorded table, and answers
// how many. Grouped, the routes of the batch with equal attributes share an UPDATE,
// as far as one message has room.
func announceRecorded(batch []storecost.Route, grouped bool, add func(*costUpdate)) (routes int) {
	groupOf := make(map[costRecordedGroup]int)
	var groups []costUpdate
	for i := range batch {
		route := &batch[i]
		if !hasRecordedNextHop(route) {
			continue
		}
		routes++
		if !grouped {
			update := recordedUpdate(route)
			update.nlris = route.NLRI
			add(&update)
			continue
		}
		key := costRecordedGroup{route.Neighbor, route.IPv6, string(route.Attributes), string(route.NextHop)}
		at, known := groupOf[key]
		if !known {
			at = len(groups)
			groupOf[key] = at
			groups = append(groups, recordedUpdate(route))
		}
		groups[at].nlris = append(groups[at].nlris, route.NLRI...)
		if len(groups[at].nlris) >= costRouteOctets {
			add(&groups[at])
			groups[at].nlris = groups[at].nlris[:0]
		}
	}
	for i := range groups {
		if len(groups[i].nlris) != 0 {
			add(&groups[i])
		}
	}
	return routes
}

// BenchmarkCompactStoreMemoryAndReplayMRT stores the recorded table that
// ze.test.mrt.file names, for the one and for the ten neighbors with the most
// routes. Ungrouped, each route has an UPDATE of its own.
//
// VALIDATES: AC-3 of spec-compact-adj-rib-in-storage on a table of the Internet.
// PREVENTS: figures that only hold for computed routes.
func BenchmarkCompactStoreMemoryAndReplayMRT(b *testing.B) {
	table := storecost.Open(b)
	for _, neighbors := range []int{1, 10} {
		for _, grouped := range []bool{false, true} {
			b.Run("neighbors="+strconv.Itoa(neighbors)+"/"+costArrival(grouped), func(b *testing.B) {
				for b.Loop() {
					run := newCostRun(b, min(neighbors, table.Neighbors()))
					run.load(func(add func(*costUpdate)) int {
						routes := 0
						table.Each(b, neighbors, func(batch []storecost.Route) {
							routes += announceRecorded(batch, grouped, add)
						})
						if without := table.Routes(neighbors) - routes; without != 0 {
							b.Logf("%d recorded routes have no next hop and are not stored", without)
						}
						return routes
					})
					run.replay()
					run.withdrawSome()
					run.leaveAll()
				}
			})
		}
	}
}
