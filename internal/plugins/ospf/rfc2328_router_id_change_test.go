// Design: docs/architecture/ospf/ospf-7-lsdb-flooding.md -- a change of the Router ID.
// Related: instance.go -- reconcile, the reload these tests take
// Related: lsdb/router_id.go -- RetireRouterID, the flush
// Related: inject_link_scope_test.go -- eachOSPFVersion and linkScopeRouter
//
// VALIDATES: a reload that changes the Router ID flushes the LSAs of the old one to a neighbor
// that still accepts them, a rollback originates under the old one again, and a graceful restart
// of the old one ends. A reload that keeps the Router ID flushes nothing.
// PREVENTS: LSAs of a router that is gone, kept by the neighbors for up to an hour, and a
// forwarding table held for a restart that no neighbor can end.
package ospf

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
)

// routerIDPeer is the neighbor on eth0, and routerIDRenamed the Router ID a reload changes to.
var (
	routerIDPeer    = types.RouterID{10, 0, 0, 2}
	routerIDRenamed = types.RouterID{10, 0, 0, 9}
)

// sentLSA is one LSA of a Link State Update that left on eth0, read from the octets of the packet.
type sentLSA struct {
	sender types.RouterID // Router ID of the packet header
	area   types.AreaID   // Area ID of the packet header
	key    types.LSAKey
	maxAge bool
	full   bool // the neighbor was Full when the update left
}

// updateCapture records what the database transmits. Safe for concurrent use.
type updateCapture struct {
	mu   sync.Mutex
	sent []sentLSA
}

func (c *updateCapture) all() []sentLSA {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]sentLSA(nil), c.sent...)
}

// capture replaces the transmission of the database by a record of its Link State Updates.
func (r *linkScopeRouter) capture() *updateCapture {
	c := &updateCapture{}
	r.eng.lsdb.SetTx(func(_ string, _ netip.Addr, payload []byte) error {
		full := r.eng.hasFullNeighbor("eth0", routerIDPeer)
		c.mu.Lock()
		defer c.mu.Unlock()
		for _, lsa := range updateOnTheWire(payload) {
			lsa.full = full
			c.sent = append(c.sent, lsa)
		}
		return nil
	})
	return c
}

// updateOnTheWire reads the LSA headers of a Link State Update, and answers none for another
// packet. The packet header is 24 octets long in OSPFv2 (RFC 2328 Appendix A.3.1) and 16 in
// OSPFv3 (RFC 5340 Appendix A.3.1). The number of LSAs and the LSAs follow it.
//
//	octet  0        1       2..3    4..7       8..11
//	       Version  Type    Length  Router ID  Area ID
func updateOnTheWire(payload []byte) []sentLSA {
	const linkStateUpdate = 4
	isV3 := payload[0] == 3
	off := 24
	if isV3 {
		off = 16
	}
	if payload[1] != linkStateUpdate {
		return nil
	}
	count := binary.BigEndian.Uint32(payload[off:])
	off += 4
	var lsas []sentLSA
	for range count {
		h := payload[off:]
		typ := types.LSType(h[3])
		if isV3 {
			typ = v6NeutralLSType(ospfv3types.LSType(binary.BigEndian.Uint16(h[2:])))
		}
		lsas = append(lsas, sentLSA{
			sender: types.RouterID(payload[4:8]),
			area:   types.AreaID(payload[8:12]),
			key: types.LSAKey{
				Type: typ, LinkStateID: types.LinkStateID(h[4:8]), AdvertisingRouter: types.RouterID(h[8:12]),
			},
			maxAge: binary.BigEndian.Uint16(h) == types.MaxAge,
		})
		off += int(binary.BigEndian.Uint16(h[18:]))
	}
	return lsas
}

// neighborFull brings the neighbor on eth0 to Full. The runtime of eth0 then tells the neighbor
// table when it stops, as the one a reload replaces does. The table starts no worker.
func (r *linkScopeRouter) neighborFull(t *testing.T) {
	t.Helper()
	addr := netip.MustParseAddr("192.0.2.2")
	if r.set != nil {
		addr = netip.MustParseAddr("fe80::2")
	}
	r.eng.neighbors.SetEventSink(nil)
	r.eng.mu.Lock()
	r.eng.interfaces["eth0"].SetNeighborSink(nsmAdapter{table: r.eng.neighbors})
	r.eng.mu.Unlock()
	driveDrainNeighborFull(t, r.eng, "eth0", r.eng.cfg.RouterID, routerIDPeer, addr, true)
}

// ownLSA originates an LSA of Ze's own under the current Router ID and answers its key: the
// Router-LSA on OSPFv3, and an external one on OSPFv2, whose Router-LSA needs the addresses of the
// host the test runs on.
func (r *linkScopeRouter) ownLSA(t *testing.T) types.LSAKey {
	t.Helper()
	router := r.eng.cfg.RouterID
	key := v6RouterKey(router)
	if r.set == nil {
		key = types.LSAKey{Type: types.LSTypeASExternal, LinkStateID: types.LinkStateID{192, 0, 2, 0}, AdvertisingRouter: router}
		_, _, err := r.eng.lsdb.OriginateExternal(router, [4]byte{192, 0, 2, 0}, [4]byte{255, 255, 255, 0}, 0, false, 10, [4]byte{}, 0)
		require.NoError(t, err)
	} else {
		r.eng.originateSelfLSAs()
	}
	return key
}

// holds reports whether the database holds the LSA key and has not flushed it.
func (r *linkScopeRouter) holds(key types.LSAKey) bool {
	h, ok := r.eng.lsdb.Lookup(types.BackboneArea, key)
	return ok && !h.Age.IsMaxAge()
}

// reload gives the engine its configuration again with Router ID id, through the reload path.
func (r *linkScopeRouter) reload(id types.RouterID) {
	next := r.eng.cfg
	next.present = true
	next.RouterID = id
	next.Areas = []areaConfig{{AreaID: types.BackboneArea, AreaType: types.AreaTypeNormal}}
	next.Interfaces = []interfaceConfig{r.eng.running["eth0"]}
	next.Timers.MinLSIntervalMS = 1
	r.eng.reconcile(next)
}

// RFC requirement: RFC2328-C.1-2 positive -- a reload changes the Router ID of an OSPFv2 router
// with a Full neighbor: each LSA it originated under the old one leaves at MaxAge, in an update
// whose header holds the old Router ID, while the neighbor is still Full.
//
// The OSPFv3 case checks the same for RFC 5340 Appendix C.1, whose sentence has no requirement row.
// The LSAs are one of Ze's own and one the operator injected in each flooding scope.
func TestRouterIDChangeFlushReachesTheNeighbor(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		r.neighborFull(t)
		old := r.eng.cfg.RouterID
		owed := []types.LSAKey{r.ownLSA(t)}
		require.True(t, r.holds(owed[0]), "Ze originated no LSA")
		for _, in := range r.injections() {
			in.inject(t, r, 7)
			key := r.keyOf(7)
			key.Type = in.typ
			owed = append(owed, key)
		}

		sent := r.capture()
		r.reload(routerIDRenamed)

		var flushed []types.LSAKey
		for _, lsa := range sent.all() {
			if lsa.key.AdvertisingRouter != old {
				continue
			}
			assert.True(t, lsa.maxAge, "%v left again and was not flushed", lsa.key)
			assert.Equal(t, old, lsa.sender, "%v left under another Router ID", lsa.key)
			assert.True(t, lsa.full, "%v left after the neighbor went down", lsa.key)
			flushed = append(flushed, lsa.key)
		}
		for _, key := range owed {
			assert.Contains(t, flushed, key)
		}
		if r.set != nil {
			assert.Equal(t, owed[0], flushed[len(flushed)-1], "the Router-LSA is not the last to leave")
		}
		assert.False(t, r.eng.hasFullNeighbor("eth0", routerIDPeer), "the reload kept the adjacency of the old Router ID")
	})
}

// RFC requirement: RFC2328-C.1-2 negative -- a reload that keeps the Router ID of an OSPFv2 router
// sends no LSA of this router at MaxAge, and the database keeps the LSA of each flooding scope that
// was injected.
func TestSameRouterIDReloadFlushesNothing(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		r.neighborFull(t)
		r.originate(t)
		for _, in := range r.injections() {
			in.inject(t, r, 7)
		}

		sent := r.capture()
		r.reload(r.eng.cfg.RouterID)

		for _, lsa := range sent.all() {
			assert.False(t, lsa.maxAge, "%v was flushed", lsa.key)
		}
		for _, in := range r.injections() {
			assert.Equal(t, craftedBody, in.body(r, 7), in.name)
		}
		assert.Equal(t, len(r.injections()), r.metrics.get(r.gauge), r.gauge)
		assert.True(t, r.eng.hasFullNeighbor("eth0", routerIDPeer), "the reload dropped the adjacency")
	})
}

// TestRouterIDRollbackOriginatesUnderTheOldOneAgain takes the path of a commit another plugin
// refuses: the engine adopts the new Router ID, and the rollback gives it the old one back.
func TestRouterIDRollbackOriginatesUnderTheOldOneAgain(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		old := r.eng.cfg.RouterID
		own := r.ownLSA(t)
		link := r.injections()[0]
		link.inject(t, r, 7)

		r.reload(routerIDRenamed)
		require.False(t, r.holds(own))
		flushed, ok := r.eng.lsdb.Lookup(types.BackboneArea, own)
		require.True(t, ok)

		r.reload(old)

		waitFor(t, func() bool {
			r.ownLSA(t)
			return r.holds(own)
		})
		again, ok := r.eng.lsdb.Lookup(types.BackboneArea, own)
		require.True(t, ok)
		assert.True(t, again.Sequence.NewerThan(flushed.Sequence), "a neighbor that holds the flush discards the new instance")
		assert.False(t, r.holds(v6RouterKey(routerIDRenamed)), "an LSA of the refused Router ID stays")
		assert.Empty(t, link.body(r, 7), "the injection came back")

		r.up(t, "eth0")
		link.inject(t, r, 8)
		assert.Equal(t, craftedBody, link.body(r, 8), "the old Router ID is still retired")
	})
}

// TestRouterIDChangeEndsTheRestart changes the Router ID of a router that is in a graceful
// restart. A neighbor has returned an LSA from before the restart, which the restart keeps.
func TestRouterIDChangeEndsTheRestart(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		own := r.ownLSA(t)
		held, ok := r.eng.lsdb.LookupLSA(types.BackboneArea, own)
		require.True(t, ok)
		r.eng.state = newFakeGRStore()
		graceEnd := time.Now().Add(time.Hour)
		require.NoError(t, writeRestartFact(context.Background(), r.eng.state, r.eng.grFactKey(),
			restartFact{Restarting: true, GraceEndUnix: graceEnd.Unix(), Reason: grReasonReload}))
		r.eng.gr.enterRestart(graceEnd, grReasonReload, nil)
		returned := packet.LSA{Header: held.Header, RawBytes: bytes.Clone(held.RawBytes)}
		returned.Header.Age, returned.Header.Sequence = 1, held.Header.Sequence.Next()
		returned.Header.Checksum, ok = packet.RefreshLSAInPlace(returned.RawBytes, 1, returned.Header.Sequence)
		require.True(t, ok)
		require.True(t, r.eng.lsdb.Install(types.BackboneArea, returned))
		require.True(t, r.eng.gr.suppressInstall(), "the router is in no restart")

		r.reload(routerIDRenamed)

		requireNoGracefulState(t, r.eng)
		assert.False(t, r.holds(own), "the LSA from before the restart stays")
		if r.set != nil {
			assert.True(t, r.holds(v6RouterKey(routerIDRenamed)), "Ze originates nothing under the new Router ID")
		}
	})
}

// TestFirstRouterIDKeepsTheRestart gives an engine that resumed a restart its first
// configuration, as a plugin that started without OSPF configuration gets it.
func TestFirstRouterIDKeepsTheRestart(t *testing.T) {
	eachOSPFVersion(t, func(t *testing.T, r *linkScopeRouter) {
		r.enroll(t)
		configured := r.eng.cfg.RouterID
		r.eng.mu.Lock()
		r.eng.cfg.RouterID = types.RouterID{}
		r.eng.mu.Unlock()
		r.eng.gr.enterRestart(time.Now().Add(time.Hour), grReasonReload, nil)

		r.reload(configured)

		assert.True(t, r.eng.gr.inRestart(), "the first configuration ended the restart it was resumed for")
	})
}
