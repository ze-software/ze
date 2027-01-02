// Design: docs/architecture/pool-architecture.md -- Design decisions: a released value waits, and its position then goes to another value
// Design: docs/architecture/memory/lifetime-contracts.md -- a borrow, and the boundary that ends it
// Related: attribute_tables_test.go -- TestReadersUnderAttributeReuse, the same proof for the show commands, the MRT dump and the selected routes
// Related: attribute_tables_fixture_test.go -- helpers
// Related: rib_flowspec_validation.go -- reconcileFlowSpecs
// Related: rib_leak.go -- captureLeakSnapshot, which gives a leak references of its own
// Related: rib_l3vpn_export.go -- handlePeerUpResync
// Related: rib_replay.go -- the replay to a neighbor that comes up
// Related: rib_sent_input.go -- prePolicyAttributes

package rib

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/memguard"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The tests of this file stop a reader in its middle, at a place where it calls
// out of the plugin. There the routes it reads are replaced or withdrawn, what
// was released is freed, and routes of others take the free positions. Then the
// reader goes on. So each round has the interleaving that matters, and no round
// depends on time.
//
// An ordinary build proves that the reader does not show a route with the
// attributes of another. A debug build scrambles a freed value and never gives
// its position out again, so there the same tests prove that no reader looks at
// a freed value. In both, each route has to come with all its attributes.
const (
	reuseRoutes = 8
	reuseRounds = 12
	// reuseNamesPerRoute keeps the names of two routes apart. Each name fits in
	// the 16 bits that a community has for it.
	reuseNamesPerRoute = 1000
	reuseSteadyFirst   = 20_000
	reuseOthersFirst   = 30_000
	// reuseSteady routes stay, so that each of the 16 sections of a table keeps
	// its memory, and a position that is given out again is in the same place.
	reuseSteady = 256
	// reuseOthers routes are released and stored again in each turn.
	reuseOthers = 128
	// reuseWait ends a test whose reader holds a lock that the change needs. It
	// is never what a test waits for.
	reuseWait = 30 * time.Second
	// namedAttributes is how many attributes of reusedAttributes carry the name.
	namedAttributes = 6
	// reuseUnnamed is what namesIn answers for a value that has no name where one
	// belongs. No route has this name.
	reuseUnnamed = ^uint32(0)
)

// reuseHop is the next hop of each route of these tests.
var reuseHop = netip.MustParseAddr("198.51.100.2")

// nameOfRoute names one variant of a route.
func nameOfRoute(route, variant int) uint32 {
	return uint32(route*reuseNamesPerRoute + variant) //nolint:gosec // both are small counts
}

// reusedAttributes are path attributes of which six carry the name: AS_PATH, MED,
// COMMUNITIES, EXTENDED COMMUNITIES, LARGE_COMMUNITIES and an unknown one.
func reusedAttributes(name uint32) []byte {
	hop := reuseHop.As4()
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 10, 2, 2, 0, 0, 0xFD, 0xE9}
	attrs = binary.BigEndian.AppendUint32(attrs, 70_000+name)
	attrs = append(attrs, 0x40, 3, 4, hop[0], hop[1], hop[2], hop[3], 0x80, 4, 4)
	attrs = binary.BigEndian.AppendUint32(attrs, name)
	attrs = append(attrs, 0xC0, 8, 4, 0xFD, 0xF2)
	attrs = binary.BigEndian.AppendUint16(attrs, uint16(name)) //nolint:gosec // the names are below 65536
	attrs = append(attrs, 0xC0, 16, 8, 0x00, 0x03, 0xFD, 0xF2)
	attrs = binary.BigEndian.AppendUint32(attrs, name)
	attrs = append(attrs, 0xC0, 32, 12, 0, 0, 0xFD, 0xF2)
	attrs = binary.BigEndian.AppendUint32(attrs, name)
	attrs = binary.BigEndian.AppendUint32(attrs, name)
	attrs = append(attrs, 0xC0, 99, 4)
	return binary.BigEndian.AppendUint32(attrs, name)
}

// namesIn reads the names out of one attribute. It answers none for an attribute
// that reusedAttributes gives no name.
func namesIn(code attribute.AttributeCode, value []byte) []uint32 {
	word := func(octets, at int) uint32 {
		if len(value) != octets {
			return reuseUnnamed
		}
		return binary.BigEndian.Uint32(value[at:])
	}
	// Only these attributes carry a name.
	//exhaustive:ignore
	switch code {
	case attribute.AttrASPath:
		return []uint32{word(10, 6) - 70_000}
	case attribute.AttrMED, attribute.AttrLocalPref, attribute.AttributeCode(99):
		return []uint32{word(4, 0)}
	case attribute.AttrCommunity:
		return []uint32{word(4, 0) - 0xFDF2_0000}
	case attribute.AttrLargeCommunity:
		return []uint32{word(12, 4), word(12, 8)}
	case attribute.AttrExtCommunity:
		var names []uint32
		for ; len(value) >= 8; value = value[8:] {
			// The export of a VRF adds its route target, which has no name.
			if value[0] == 0x00 && value[1] == 0x03 {
				names = append(names, binary.BigEndian.Uint32(value[4:]))
			}
		}
		return names
	}
	return nil
}

// judgeAttributes expects that the attributes are those of the route of that name,
// and that none is missing.
func judgeAttributes(t testing.TB, reader string, attrs []byte, name uint32) {
	t.Helper()
	named := make(map[attribute.AttributeCode]struct{})
	iter := attribute.NewAttrIterator(attrs)
	for code, _, value, ok := iter.Next(); ok; code, _, value, ok = iter.Next() {
		for _, found := range namesIn(code, value) {
			if found != name {
				t.Errorf("%s: the route of name %d has attribute %d of name %d", reader, name, code, found)
			}
			if code != attribute.AttrLocalPref {
				named[code] = struct{}{}
			}
		}
	}
	if len(named) != namedAttributes {
		t.Errorf("%s: the route of name %d came with %d of its %d attributes: %x", reader, name, len(named), namedAttributes, attrs)
	}
}

// routeOf is the number of a route, which is the last octet of its NLRI.
func routeOf(nlri []byte, routes int) (route int, known bool) {
	if len(nlri) == 0 {
		return 0, false
	}
	route = int(nlri[len(nlri)-1])
	return route, route < routes
}

// judgeCommand reads the attributes and the prefix out of an `update hex` command,
// and expects the attributes of the name that the route has in names. It answers
// false for a command that announces no route of this test.
func judgeCommand(t testing.TB, reader, command string, names []uint32) (route int, announces bool) {
	t.Helper()
	if !strings.Contains(command, " add ") {
		return 0, false
	}
	words := strings.Fields(command) // update hex attr set <attributes> ... add <prefix>
	if len(words) < 8 {
		t.Errorf("%s: %q is no announcement", reader, command)
		return 0, false
	}
	attrs, err := hex.DecodeString(words[4])
	if err != nil {
		t.Errorf("%s: the attributes of %q: %v", reader, command, err)
		return 0, false
	}
	nlri, err := hex.DecodeString(words[len(words)-1])
	if err != nil {
		t.Errorf("%s: the prefix of %q: %v", reader, command, err)
		return 0, false
	}
	route, known := routeOf(nlri, len(names))
	if !known {
		t.Errorf("%s: %q names no route of this test", reader, command)
		return 0, false
	}
	judgeAttributes(t, reader, attrs, names[route])
	return route, true
}

// otherBatch is what some other routes hold: the attributes of a received route
// and the block of a sent one, for each.
type otherBatch struct {
	received []storage.RouteEntry
	sent     []pool.SentRef
}

func (b *otherBatch) release() {
	for i := range b.received {
		b.received[i].Release()
	}
	for _, ref := range b.sent {
		pool.ReleaseSent(ref)
	}
	*b = otherBatch{}
}

// otherRoutes are the routes that take the freed positions. NOT safe for
// concurrent use.
type otherRoutes struct {
	t            testing.TB
	steady, held otherBatch
	next         uint32
	turns        int
}

func newOtherRoutes(t testing.TB) *otherRoutes {
	t.Helper()
	o := &otherRoutes{t: t, next: reuseOthersFirst}
	o.steady = o.store(reuseSteadyFirst, reuseSteady)
	o.held = o.store(o.next, reuseOthers)
	o.next += reuseOthers
	t.Cleanup(func() {
		o.held.release()
		o.steady.release()
	})
	return o
}

func (o *otherRoutes) store(first uint32, count int) otherBatch {
	o.t.Helper()
	var batch otherBatch
	for i := range count {
		attrs := reusedAttributes(first + uint32(i)) //nolint:gosec // a small count
		entry, err := storage.ParseAttributes(attrs)
		if !assert.NoError(o.t, err) {
			break
		}
		batch.received = append(batch.received, entry)
		ref, err := pool.StoreSent(attrs)
		if !assert.NoError(o.t, err) {
			break
		}
		batch.sent = append(batch.sent, ref)
	}
	return batch
}

// leftByReaders frees everything that was released, and answers how much a reader
// still keeps. A worker of the plugin can read for a moment meanwhile, so this waits
// for it. A reader that the test has stopped keeps its mark through the whole wait.
// After a failure it does not wait, so that the test ends and says what was wrong.
func leftByReaders(t testing.TB) int {
	t.Helper()
	const wait = 5 * time.Second
	left := pool.DrainForTest()
	for end := time.Now().Add(wait); left != 0 && !t.Failed() && time.Now().Before(end); left = pool.DrainForTest() {
		time.Sleep(time.Millisecond)
	}
	return left
}

// turn frees everything that was released, and lets other routes take the
// positions. In an ordinary build it fails when none of them got the position of
// another value, and in a debug build when one did.
func (o *otherRoutes) turn() {
	o.t.Helper()
	o.turns++
	paths := make(map[storage.ASPathRef]struct{}, reuseOthers)
	for i := range o.held.received {
		paths[o.held.received[i].ASPathRef()] = struct{}{}
	}
	sent := make(map[pool.SentRef]struct{}, reuseOthers)
	for _, ref := range o.held.sent {
		sent[ref] = struct{}{}
	}
	o.held.release()
	assert.Zero(o.t, leftByReaders(o.t), "a reader calls out of the plugin under a mark")
	o.held = o.store(o.next, reuseOthers)
	o.next += reuseOthers

	pathsReused, sentReused := 0, 0
	for i := range o.held.received {
		if _, reused := paths[o.held.received[i].ASPathRef()]; reused {
			pathsReused++
		}
	}
	for _, ref := range o.held.sent {
		if _, reused := sent[ref]; reused {
			sentReused++
		}
	}
	if memguard.Enabled {
		assert.Zero(o.t, pathsReused+sentReused, "a debug build gave a position out again")
		return
	}
	assert.NotZero(o.t, pathsReused, "no AS path took the position of a freed one")
	assert.NotZero(o.t, sentReused, "no sent block took the position of a freed one")
}

// awaitReuseWork waits for work that another goroutine does while a reader is
// stopped in its middle.
func awaitReuseWork(t testing.TB, what string, done <-chan struct{}) {
	t.Helper()
	bound := time.NewTimer(reuseWait)
	defer bound.Stop()
	select {
	case <-done:
	case <-bound.C:
		t.Errorf("%s did not end: the stopped reader holds a lock that it needs", what)
	}
}

// meanwhile does work in a goroutine of its own, and returns when it is done.
func meanwhile(t testing.TB, what string, work func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		work()
	}()
	awaitReuseWork(t, what, done)
}

// calledFrom reports whether a function whose name ends with suffix is on the stack.
func calledFrom(suffix string) bool {
	var counters [64]uintptr
	frames := runtime.CallersFrames(counters[:runtime.Callers(2, counters[:])])
	for {
		frame, more := frames.Next()
		if strings.HasSuffix(frame.Function, suffix) {
			return true
		}
		if !more {
			return false
		}
	}
}

// reuseEncoding is the encoding of every UPDATE of these tests.
func reuseEncoding(t testing.TB) bgpctx.ContextID {
	t.Helper()
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	return encoding
}

// reusePeer is a neighbor that sends routes to the plugin.
type reusePeer struct {
	instance string
	owner    uint64
	receipt  uint64 // zero where the fixture leases no source
	address  netip.Addr
	encoding bgpctx.ContextID
	messages uint64
}

// update is the event of one UPDATE that the neighbor sent.
func (p *reusePeer) update(body []byte) *rpc.StructuredEvent {
	p.messages++
	update := wireu.NewWireUpdate(body, p.encoding)
	update.SetSourceOwner(p.owner)
	update.SetSourceReceipt(p.receipt)
	message := &bgptypes.RawMessage{
		Type: msgtype.TypeUPDATE, MessageID: p.messages, SourceOwner: p.owner, SourceReceipt: p.receipt,
		RawBytes: body, WireUpdate: update,
	}
	if attrs, err := update.Attrs(); err == nil {
		message.AttrsWire = attrs // an UPDATE that only withdraws has none
	}
	return &rpc.StructuredEvent{
		NetworkInstance: p.instance, EventType: rpc.EventKindUpdate, PeerOwner: p.owner, ConnectionID: 41,
		PeerAddress: p.address.String(), PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000,
		SourceReceipt: p.receipt, RemoteRouterID: 0x02020202, RawMessage: message,
	}
}

// TestFlowSpecRulesUnderAttributeReuse makes FlowSpec rules usable, by the route
// that covers their destinations. bgp-rib then asks the receive gate about that
// route, between the moment it took the rules out of the store and the moment it
// reads them. There a second goroutine withdraws the rules, and other routes take
// their positions.
//
// VALIDATES: AC-10: each rule that is published to the firewall, and each one that
// is selected for sending, has the attributes that it was received with. In a debug
// build: none is read after it was freed.
// PREVENTS: a rule that drops or redirects traffic as another rule says.
//
// MUTATION: in reconcileFlowSpecs (rib_flowspec_validation.go), take the rule out of
// the store with no reference: remove `|| entry.AddRef() != nil`.
func TestFlowSpecRulesUnderAttributeReuse(t *testing.T) {
	const reader = "FlowSpec"
	r, bus := flowValidationFixture(t)
	peer := &reusePeer{owner: 1, receipt: 1, address: netip.MustParseAddr("192.0.2.1"), encoding: reuseEncoding(t)}
	rule := func(route int) []byte { return flowspecNLRI(24, 10, 20, byte(route)) } //nolint:gosec // a small count
	announce := func(route int, name uint32) {
		reach := append([]byte{0, 1, 133, 0, 0}, rule(route)...)
		attrs := concatBytes(reusedAttributes(name), []byte{0x80, 14, byte(len(reach))}, reach) //nolint:gosec // one short rule
		r.handleReceivedStructured(peer.update(buildTestIPv4UpdateBody(nil, attrs, nil)))
	}
	var all []byte
	for route := range reuseRoutes {
		all = append(all, rule(route)...)
	}
	withdrawal := concatBytes([]byte{0x80, 15, byte(3 + len(all)), 0, 1, 133}, all) //nolint:gosec // eight rules of six octets
	cover := []byte{8, 10}

	// One rule stays for the whole test. So the withdrawal of the others judges
	// that one again, and asks the gate too.
	const rules = reuseRoutes + 1
	var names [rules]uint32
	names[reuseRoutes] = nameOfRoute(reuseRoutes, 0)
	announce(reuseRoutes, names[reuseRoutes])
	r.peerMu.RLock()
	stored := r.bgpPeers[peer.owner]
	r.peerMu.RUnlock()
	require.NotNil(t, stored)
	require.Equal(t, 1, stored.FamilyLen(flowspecFamily))
	others := newOtherRoutes(t)

	const (
		gateIdle       int32 = iota
		gateReading          // the next question comes from the reader
		gateWithdrawal       // the next question comes from the withdrawal
	)
	var (
		gate        atomic.Int32
		withdrawing *rpc.StructuredEvent
		withdrawn   chan struct{}
		selected    []advertiseRoute
		selectedErr error
	)
	ribevents.RegisterValidationLookup(func(ribevents.ValidationRoute, uint64) bool {
		// The election of the covering route asks as well. Only the FlowSpec
		// selection holds this lock while it asks.
		if r.flowSpecMu.TryLock() {
			r.flowSpecMu.Unlock()
			return true
		}
		switch gate.Load() {
		case gateReading:
			gate.Store(gateWithdrawal)
			go func() {
				defer close(withdrawn)
				r.handleReceivedStructured(withdrawing) // it waits for the reader once the store is changed
			}()
			assert.Eventually(t, func() bool { return stored.FamilyLen(flowspecFamily) == 1 },
				reuseWait, time.Millisecond, "the rules must leave the store while the reader is stopped")
			others.turn()
		case gateWithdrawal:
			gate.Store(gateIdle)
			selected, selectedErr = r.advertiseSnapshot() // what the reader selected, before the withdrawal changes it
		}
		return true
	}, nil)
	t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })

	for round := range reuseRounds {
		for route := range reuseRoutes {
			names[route] = nameOfRoute(route, round)
			announce(route, names[route])
		}
		require.Equal(t, rules, stored.FamilyLen(flowspecFamily))
		withdrawing, withdrawn = peer.update(buildTestIPv4UpdateBody(nil, withdrawal, nil)), make(chan struct{})
		selected, selectedErr = nil, nil
		published := bus.eventCount()

		gate.Store(gateReading)
		r.handleReceivedStructured(peer.update(buildTestIPv4UpdateBody(nil, reusedAttributes(reuseSteadyFirst), cover)))
		require.NotEqual(t, gateReading, gate.Load(), "the selection of the rules must ask the gate")
		awaitReuseWork(t, "the withdrawal of the rules", withdrawn)
		require.Equal(t, gateIdle, gate.Load(), "the withdrawal must judge the rule that stays")

		require.NoError(t, selectedErr)
		sending := 0
		for i := range selected {
			if selected[i].key.family != flowspecFamily {
				continue
			}
			route, known := routeOf([]byte(selected[i].key.native), rules)
			require.True(t, known)
			judgeAttributes(t, reader+" selected for sending", selected[i].route.Attributes, names[route])
			sending++
		}
		require.Equal(t, rules, sending, "each rule must be selected for sending")

		toFirewall, asBest := 0, 0
		bus.mu.Lock()
		events := slices.Clone(bus.events[published:])
		bus.mu.Unlock()
		for _, event := range events {
			switch change := event.Payload.(type) {
			case *ribevents.FlowSpecChange:
				if change.Withdraw {
					continue
				}
				route, known := routeOf(change.NLRI, rules)
				require.True(t, known)
				require.Equal(t, []uint32{names[route]}, namesIn(attribute.AttrExtCommunity, change.ExtendedCommunities),
					"%s: the actions of rule %d are of another route", reader, route)
				toFirewall++
			case *bestChangeBatch:
				for i := range change.Changes {
					best := &change.Changes[i]
					if best.Prefix.IsValid() {
						continue // the covering route
					}
					if best.Action == routeaction.Withdraw {
						continue
					}
					route, known := routeOf(best.NLRI, rules)
					require.True(t, known)
					require.Equal(t, names[route], best.Metric, "%s: the MED of rule %d is of another route", reader, route)
					asBest++
				}
			}
		}
		require.Equal(t, rules, toFirewall, "each rule must be published to the firewall")
		require.Equal(t, rules, asBest, "each rule must be published as a best route")
		r.handleReceivedStructured(peer.update(buildTestIPv4UpdateBody(cover, nil, nil)))
	}
	require.Equal(t, reuseRounds, others.turns)
	require.Zero(t, leftByReaders(t), "a reader left its mark")
}

// leakedRow is what this test reads of one row of `show rib bgp | best`.
type leakedRow struct {
	Prefix     netip.Prefix `json:"prefix"`
	Attributes struct {
		ASPath struct {
			Value []uint32 `json:"value"`
		} `json:"as-path"`
		MED struct {
			Value uint32 `json:"value"`
		} `json:"med"`
		Community struct {
			Value []string `json:"value"`
		} `json:"community"`
		LargeCommunity struct {
			Value []string `json:"value"`
		} `json:"large-community"`
		ExtendedCommunity struct {
			Value []string `json:"value"`
		} `json:"extended-community"`
	} `json:"attributes"`
}

// shownBest runs `show rib bgp | best` in the network instance of r.
func shownBest(r *RIBManager) ([]leakedRow, error) {
	_, payload, err := r.handleCommand(cmdShowRIB, "*", nil, sdk.PipeOperation{Name: pipeOpBest})
	if err != nil {
		return nil, err
	}
	document, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Routes []leakedRow `json:"routes"`
	}
	err = json.Unmarshal(document, &answer)
	return answer.Routes, err
}

// TestVRFLeaksUnderAttributeReuse replaces routes of the default instance that the
// instance red imports. The store of the neighbor has the new route already, and red
// still has the older one, when the election asks for the distance to the next hop.
// There the older attributes belong to nobody but red, other routes take every free
// position, and a second goroutine shows the routes of red.
//
// VALIDATES: AC-10: each leaked route has its own AS path, MED, communities, large
// and extended communities, whatever became of the route it was made from. In a debug
// build: none of them was freed.
// PREVENTS: a VRF that shows and uses a leaked route with the attributes of another.
//
// MUTATION: in captureLeakSnapshot (rib_leak.go), copy the route with no reference:
// `leaked := newBest.entry; cloned := &leaked` in place of newBest.entry.Clone().
func TestVRFLeaksUnderAttributeReuse(t *testing.T) {
	const instance = "red"
	// The election asks here. Every next hop resolves. Only the election of the UPDATE
	// that this test delivers stops: a worker of red asks too, and holds its lock.
	var stopped atomic.Pointer[func()]
	igpcost.Set(func(netip.Addr) igpcost.Distance {
		if !calledFrom(".dispatchStructured") {
			return igpcost.Distance{Resolved: true}
		}
		if during := stopped.Swap(nil); during != nil {
			(*during)()
		}
		return igpcost.Distance{Resolved: true}
	})
	t.Cleanup(func() { igpcost.Set(nil) })
	// A route is a candidate only when the table of its instance reaches its next hop.
	table, err := locrib.DefaultTables().Table(ni.DefaultTableID)
	require.NoError(t, err)
	connected, cover := redistevents.RegisterProtocol("connected"), netip.PrefixFrom(reuseHop, 24).Masked()
	table.Insert(family.IPv4Unicast, cover, locrib.Path{Source: connected, Interface: "uplink", Metric: 10})
	t.Cleanup(func() { table.Remove(family.IPv4Unicast, cover, connected, 0) })
	rp := setupTestVRFLeakPlugin(t, vrfLeakSections(map[string]uint32{instance: 1021}, nil,
		map[string]map[string]any{instance: {"from": map[string]any{"default": map[string]any{"ipv4": true}}}}, nil))
	red, found := rp.ribForInstance(instance)
	require.True(t, found)
	peer := &reusePeer{owner: 1, address: netip.MustParseAddr("192.0.2.10"), encoding: reuseEncoding(t)}
	rp.dispatchStructured(&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerOwner: peer.owner, DestinationSession: 101,
		ConnectionID: 41, PeerAddress: peer.address.String(), State: rpc.SessionStateUp})

	prefix := func(route int) []byte { return []byte{24, 10, 130, byte(route)} } //nolint:gosec // a small count
	announce := func(route int, name uint32) {
		rp.dispatchStructured(peer.update(buildTestIPv4UpdateBody(nil, reusedAttributes(name), prefix(route))))
	}
	withdraw := func(route int) {
		rp.dispatchStructured(peer.update(buildTestIPv4UpdateBody(prefix(route), nil, nil)))
	}
	names := make([]uint32, reuseRoutes)
	for route := range names {
		names[route] = nameOfRoute(route, 0)
		announce(route, names[route])
	}
	t.Cleanup(func() { // the Loc-RIB of each table outlives this test
		for route := range names {
			withdraw(route)
		}
	})
	others := newOtherRoutes(t)

	// A worker of the default instance can elect the new route first, so while a route
	// is replaced red has the older one or the newer one: changed, whose new name is next.
	judge := func(rows []leakedRow, changed int, next uint32) {
		assert.Len(t, rows, reuseRoutes, "red must show each leaked route")
		for i := range rows {
			row := &rows[i]
			octets := row.Prefix.Addr().As4()
			route, known := routeOf(octets[:3], reuseRoutes)
			if !assert.True(t, known, "red shows %s, which is no route of this test", row.Prefix) {
				continue
			}
			name, shown := names[route], &row.Attributes
			if route == changed && shown.MED.Value == next {
				name = next // and then everything else has to be of the new one
			}
			assert.Equal(t, []uint32{65001, 70_000 + name}, shown.ASPath.Value, "AS path of %s", row.Prefix)
			assert.Equal(t, name, shown.MED.Value, "MED of %s", row.Prefix)
			assert.Equal(t, []string{fmt.Sprintf("65010:%d", name)}, shown.Community.Value, "communities of %s", row.Prefix)
			assert.Equal(t, []string{fmt.Sprintf("65010:%d:%d", name, name)}, shown.LargeCommunity.Value, "large communities of %s", row.Prefix)
			assert.Equal(t, []string{fmt.Sprintf("0003fdf2%08x", name)}, shown.ExtendedCommunity.Value, "extended communities of %s", row.Prefix)
		}
	}
	olderHeld := 0
	for round := range reuseRounds {
		for route := range reuseRoutes {
			name := nameOfRoute(route, round+1)
			leakedPrefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 130, byte(route), 0}), 24) //nolint:gosec // a small count
			during := func() {
				leaked, held := red.lookupLeakedRetained(ni.DefaultTableID, family.IPv4Unicast, leakedPrefix)
				assert.True(t, held, "red must hold the older route")
				if med, _ := leaked.Attributes().MED(); med == names[route] {
					olderHeld++
					// A worker that elects the route of red again has a reference for a moment.
					assert.Eventually(t, func() bool { return leaked.AttributeReferencesForTest() == 2 }, 5*time.Second, time.Millisecond,
						"only red and this test may hold the older attributes")
				}
				leaked.Release()
				others.turn()
				meanwhile(t, "show rib bgp | best", func() {
					rows, err := shownBest(red)
					assert.NoError(t, err)
					judge(rows, route, name)
				})
			}
			stopped.Store(&during)
			announce(route, name)
			require.Nil(t, stopped.Load(), "the election must ask for the distance to the next hop")
			names[route] = name
			if round%3 == 2 {
				withdraw(route)
				announce(route, name)
			}
		}
	}
	require.Equal(t, reuseRounds*reuseRoutes, others.turns)
	rows, err := shownBest(red)
	require.NoError(t, err)
	judge(rows, -1, 0)
	require.Greater(t, olderHeld, reuseRounds*reuseRoutes/2, "red must have the older route in most turns")
	require.Zero(t, leftByReaders(t), "a reader left its mark")
}

// reuseSink is the engine side of the L3VPN controller.
type reuseSink struct {
	sent func(input rpc.UpdateRouteInput)
}

func (s *reuseSink) UpdateRoute(_ context.Context, input rpc.UpdateRouteInput) error {
	s.sent(input)
	return nil
}

// TestL3VPNExportUnderAttributeReuse has neighbors come up that are sent the routes
// of a VRF. The engine takes the first of these routes only after a second goroutine
// replaced half of the routes of the VRF and withdrew the other half, and after other
// routes took their positions.
//
// VALIDATES: AC-10: each route that the neighbor is sent has the attributes that the
// route of the customer had when the neighbor came up, and so has each route that is
// exported to everybody. In a debug build: none is read after it was freed.
// PREVENTS: the route of one customer sent with the communities of another.
//
// MUTATION: in handlePeerUpResync (rib_l3vpn_export.go), copy the route with no
// reference: `cloned := &v.entry` in place of v.entry.Clone().
func TestL3VPNExportUnderAttributeReuse(t *testing.T) {
	const (
		instance = "red"
		tableID  = uint32(1022)
	)
	table, err := locrib.DefaultTables().Table(tableID)
	require.NoError(t, err)
	connected := redistevents.RegisterProtocol("connected")
	cover := netip.PrefixFrom(reuseHop, 24).Masked()
	table.Insert(family.IPv4Unicast, cover, locrib.Path{Source: connected, Interface: "customer"})
	t.Cleanup(func() { table.Remove(family.IPv4Unicast, cover, connected, 0) })

	var (
		exported = make([]uint32, reuseRoutes) // the names that an export to everybody has
		offered  []uint32                      // the names when the neighbor came up
		comingUp string
		offers   int
		during   func()
	)
	sink := &reuseSink{sent: func(input rpc.UpdateRouteInput) {
		if input.PeerSelector != comingUp {
			judgeCommand(t, "L3VPN export", input.Command, exported)
			return
		}
		if _, announces := judgeCommand(t, "L3VPN export to a neighbor that comes up", input.Command, offered); announces {
			offers++
		}
		if stop := during; stop != nil {
			during = nil
			stop()
		}
	}}
	rp := setupTestL3VPNPlugin(t, buildL3VPNTestSections(false, map[string]l3vpnTestVRFSpec{
		instance: {tableID: tableID, hasBGP: true, rd: "65000:1", imp: []string{"65000:100"}, exp: []string{"65000:100"}},
	}), &fakeL3VPNMPLSClient{}, sink)
	customer := &reusePeer{instance: instance, owner: 21, address: reuseHop, encoding: reuseEncoding(t)}
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: instance, EventType: rpc.EventKindState, PeerOwner: customer.owner,
		DestinationSession: 321, ConnectionID: 41, PeerAddress: customer.address.String(), State: rpc.SessionStateUp})
	prefix := func(route int) []byte { return []byte{24, 10, 140, byte(route)} } //nolint:gosec // a small count
	announcement := func(route, variant int) *rpc.StructuredEvent {
		exported[route] = nameOfRoute(route, variant)
		return customer.update(buildTestIPv4UpdateBody(nil, reusedAttributes(exported[route]), prefix(route)))
	}
	withdrawal := func(route int) *rpc.StructuredEvent {
		return customer.update(buildTestIPv4UpdateBody(prefix(route), nil, nil))
	}
	for route := range reuseRoutes {
		rp.dispatchStructured(announcement(route, 0))
	}
	t.Cleanup(func() { // the Loc-RIB of the table outlives this test
		for route := range reuseRoutes {
			rp.dispatchStructured(withdrawal(route))
		}
	})
	others := newOtherRoutes(t)

	for round := range reuseRounds {
		offered = slices.Clone(exported)
		changes := make([]*rpc.StructuredEvent, 0, reuseRoutes)
		for route := range reuseRoutes {
			if (route+round)%2 == 0 {
				changes = append(changes, withdrawal(route))
				continue
			}
			changes = append(changes, announcement(route, 2*round+1))
		}
		during = func() {
			meanwhile(t, "the change of the routes of the VRF", func() {
				for _, change := range changes {
					rp.dispatchStructured(change)
				}
			})
			others.turn()
		}
		offers = 0
		number := uint64(100 + round)                                         //nolint:gosec // a small count
		comingUp = netip.AddrFrom4([4]byte{192, 0, 2, byte(number)}).String() //nolint:gosec // a small count
		rp.dispatchStructured(&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerOwner: number, DestinationSession: number,
			PeerAddress: comingUp, IsIBGP: true, State: rpc.SessionStateUp})
		require.Nil(t, during, "the neighbor must be sent a route")
		require.Equal(t, reuseRoutes, offers, "the neighbor must be sent each route of the VRF")
		comingUp = ""
		for route := range reuseRoutes {
			rp.dispatchStructured(announcement(route, 2*round+2))
		}
	}
	require.Equal(t, reuseRounds, others.turns)
	require.Zero(t, leftByReaders(t), "a reader left its mark")
}

// sentRoutesUnderReuse is a neighbor that was sent routes, and is sent them again.
type sentRoutesUnderReuse struct {
	t        *testing.T
	r        *RIBManager
	encoding bgpctx.ContextID
	session  uint64
	messages uint64
	variant  int
	names    []uint32
	others   *otherRoutes

	reader string
	wanted []uint32 // the names when the routes were asked for again
	during func()
	seen   int
}

func newSentRoutesUnderReuse(t *testing.T, reader string) *sentRoutesUnderReuse {
	t.Helper()
	s := &sentRoutesUnderReuse{t: t, r: newMPHopRIB(t), encoding: reuseEncoding(t), session: 11,
		names: make([]uint32, reuseRoutes), reader: reader}
	s.r.dispatchHook = func(string) {}
	s.r.updateHook = s.request
	s.state(rpc.SessionStateUp)
	s.sendAll()
	s.others = newOtherRoutes(t)
	return s
}

func (s *sentRoutesUnderReuse) state(state rpc.SessionState) {
	s.r.handleStructuredState(&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerOwner: 1, PeerAddress: prePolicyDestination,
		DestinationSession: s.session, InitialReplay: s.session, PeerAS: rpc.RemoteASOf(65001), State: state})
}

// sent is the event of one UPDATE that the neighbor was sent.
func (s *sentRoutesUnderReuse) sent(body []byte, input wireu.PrePolicyInput) *rpc.StructuredEvent {
	s.messages++
	update := wireu.NewWireUpdate(body, s.encoding)
	message := &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, MessageID: s.messages, WireUpdate: update, SourceLocal: true, PrePolicy: input}
	if attrs, err := update.Attrs(); err == nil {
		message.AttrsWire = attrs // an UPDATE that only withdraws has none
	}
	return &rpc.StructuredEvent{EventType: rpc.EventKindSent, PeerOwner: 1, PeerAddress: prePolicyDestination,
		DestinationSession: s.session, MessageID: s.messages, RawMessage: message}
}

func (s *sentRoutesUnderReuse) prefix(route int) []byte {
	return []byte{24, 10, 150, byte(route)} //nolint:gosec // a small count
}

// announcement sends a route under its next name. Export policy read an input of
// its own, which has one attribute more than what was sent.
func (s *sentRoutesUnderReuse) announcement(route int) *rpc.StructuredEvent {
	s.variant++ // one count for all routes, which stays below reuseNamesPerRoute
	name := nameOfRoute(route, s.variant)
	s.names[route] = name
	input := binary.BigEndian.AppendUint32(append(reusedAttributes(name), 0x40, 5, 4), name)
	return s.sent(buildTestIPv4UpdateBody(nil, reusedAttributes(name), s.prefix(route)),
		wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: input})
}

func (s *sentRoutesUnderReuse) sendAll() {
	for route := range reuseRoutes {
		s.r.handleSentStructured(s.announcement(route))
	}
}

// request takes one request to the engine to send a route again.
func (s *sentRoutesUnderReuse) request(command string, meta map[string]any) {
	if meta == nil {
		return // a reset of the cursor
	}
	if route, announces := judgeCommand(s.t, s.reader, command, s.wanted); announces {
		s.seen++
		text, _ := meta[bgptypes.PrePolicyAttributesMeta].(string)
		input, err := hex.DecodeString(text)
		assert.NoError(s.t, err)
		judgeAttributes(s.t, s.reader+", input of export policy", input, s.wanted[route])
	}
	if stop := s.during; stop != nil {
		s.during = nil
		stop()
	}
}

// round has the routes sent again by ask. When the engine takes the first one, a
// second goroutine replaces half of the routes and withdraws the other half, and
// other routes take their positions.
func (s *sentRoutesUnderReuse) round(round int, ask func()) {
	s.t.Helper()
	s.wanted = slices.Clone(s.names)
	changes := make([]*rpc.StructuredEvent, 0, reuseRoutes)
	for route := range reuseRoutes {
		if (route+round)%2 == 0 {
			changes = append(changes, s.sent(buildTestIPv4UpdateBody(s.prefix(route), nil, nil), wireu.PrePolicyInput{}))
			continue
		}
		changes = append(changes, s.announcement(route))
	}
	s.during = func() {
		meanwhile(s.t, "the change of the sent routes", func() {
			for _, change := range changes {
				s.r.handleSentStructured(change)
			}
		})
		s.others.turn()
	}
	s.seen = 0
	ask()
	require.Nil(s.t, s.during, "%s must send a route", s.reader)
	require.Equal(s.t, reuseRoutes, s.seen, "%s must send each route", s.reader)
	s.sendAll()
}

// TestPeerUpReplayUnderAttributeReuse ends the session of a neighbor and has it come
// up again, so that it is sent again what it had.
//
// VALIDATES: AC-10: each replayed route has the attributes that it was sent with, and
// the input that export policy read, although both were replaced or withdrawn and
// their positions taken while the replay ran. In a debug build: none is read after it
// was freed.
// PREVENTS: a neighbor that gets a route with the attributes of another after its
// session was reset.
//
// MUTATION: in prePolicyAttributes (rib_sent_input.go), case ribOutInputDistinct, hand
// out the stored octets: `return stored, true` in place of nonMPAttributes(stored).
func TestPeerUpReplayUnderAttributeReuse(t *testing.T) {
	s := newSentRoutesUnderReuse(t, "replay to a neighbor that comes up")
	for round := range reuseRounds {
		s.state(rpc.SessionStateDown)
		s.session++
		s.round(round, func() { s.state(rpc.SessionStateUp) })
	}
	require.Equal(t, reuseRounds, s.others.turns)
	require.Zero(t, leftByReaders(t), "a reader left its mark")
}

// TestRouteRefreshUnderAttributeReuse has a neighbor ask for its routes again, with a
// ROUTE-REFRESH message.
//
// VALIDATES: AC-10: each route of the answer has the attributes that it was sent with,
// and the input that export policy read, although both were replaced or withdrawn and
// their positions taken while the answer was sent. In a debug build: none is read
// after it was freed.
// PREVENTS: a refresh, which a neighbor asks for to repair its table, that puts the
// attributes of one route on another.
//
// MUTATION: in prePolicyAttributes (rib_sent_input.go), case ribOutInputDistinct, hand
// out the stored octets: `return stored, true` in place of nonMPAttributes(stored).
func TestRouteRefreshUnderAttributeReuse(t *testing.T) {
	s := newSentRoutesUnderReuse(t, "answer to a route refresh")
	for round := range reuseRounds {
		s.round(round, func() {
			s.r.handleRefreshStructured(&rpc.StructuredEvent{EventType: rpc.EventKindRefresh, PeerOwner: 1,
				PeerAddress: prePolicyDestination, DestinationSession: s.session,
				RawMessage: &bgptypes.RawMessage{RawBytes: []byte{0, 1, 0, 1}}}) // IPv4 unicast, a normal request
		})
	}
	require.Equal(t, reuseRounds, s.others.turns)
	require.Zero(t, leftByReaders(t), "a reader left its mark")
}

// TestVPNImportWithoutBGPUnderAttributeReuse imports two routes for one prefix into an
// instance that has no BGP. Between the store of the second one and the choice of the
// best, the instance loses both, and other routes take their positions.
//
// VALIDATES: the choice goes by the attributes that the two routes had: the one with
// the higher LOCAL_PREF wins, and it gives its references back.
// PREVENTS: a wrong route in an instance without BGP, chosen by the attributes of
// other routes.
//
// MUTATION: in holdPrefixLocked (rib_l3vpn_nonbgp.go), append item without its Clone,
// and release nothing in reconcileNonBGPImportedPrefix.
func TestVPNImportWithoutBGPUnderAttributeReuse(t *testing.T) {
	const tableID = uint32(1031)
	table, err := locrib.DefaultTables().Table(tableID)
	require.NoError(t, err)
	prefix := netip.MustParsePrefix("10.131.0.0/24")
	t.Cleanup(func() { table.Remove(family.IPv4Unicast, prefix, bgpProtocolID, vpnLocRIBInstance) })

	others := newOtherRoutes(t)
	lists, paths := tableFigures(t, "attribute-list").Live, tableFigures(t, "as-path").Live
	// Without its LOCAL_PREF the preferred route loses: its neighbor has the higher address.
	route := func(distinguisher, localPref uint32, hop string) vpnImportEntry {
		attrs := binary.BigEndian.AppendUint32(append(reusedAttributes(distinguisher), 0x40, 5, 4), localPref)
		entry, err := storage.ParseAttributes(attrs)
		require.NoError(t, err)
		rd, err := nlri.ParseRDString(fmt.Sprintf("65009:%d", distinguisher))
		require.NoError(t, err)
		address := netip.MustParseAddr(hop)
		return vpnImportEntry{
			key:   vpnImportKey{rd: rd, fam: family.IPv4Unicast, pfx: prefix},
			entry: entry, nextHop: address, peerAddr: hop, peerIP: address, peerASN: 65001, localASN: 65000,
		}
	}
	preferred, other := route(1, 300, "198.51.100.9"), route(2, 100, "198.51.100.3")

	ctrl := newL3VPNPEController(nil)
	t.Cleanup(ctrl.cancel)
	instance := &l3vpnVRFConfig{name: "printers", tableID: tableID}
	imports := 0
	ctrl.forkSinkFactory = func(uint32) (*routeinstall.Sink, error) {
		imports++
		if imports != 2 {
			return nil, nil //nolint:nilnil // no sink: the route goes into the table of this process
		}
		ctrl.mu.Lock()
		gone := ctrl.nonBGP[tableID].imported.clearLocked()
		ctrl.mu.Unlock()
		assert.Len(t, gone, 2)
		for i := range gone {
			gone[i].entry.Release()
		}
		others.turn()
		return nil, nil //nolint:nilnil // as above
	}
	ctrl.installNonBGPImportedRoute(instance, preferred)
	ctrl.installNonBGPImportedRoute(instance, other)
	require.Equal(t, 2, imports)
	best, found := table.Best(family.IPv4Unicast, prefix)
	require.True(t, found)
	require.Equal(t, preferred.nextHop, best.NextHop, "the route with the higher LOCAL_PREF")
	require.Equal(t, lists, tableFigures(t, "attribute-list").Live, "a reference to an attribute list is left")
	require.Equal(t, paths, tableFigures(t, "as-path").Live, "a reference to an AS path is left")
}
