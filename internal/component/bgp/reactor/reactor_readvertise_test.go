// Design: docs/architecture/update-building.md -- send-scoped sent-receipt attribution and C-7 install rule
// Design: docs/architecture/bgp/interface-event-reactions.md -- C-8 ordered link-scope publication and generation
// Design: docs/architecture/doctor-and-health-checks.md -- bgp-next-hop-readvertise runtime check
// Related: session_write.go -- send-scoped configStatic/nextHopSelf and noteLinkScopeWrite under writeMu
// Related: session_ownership_walk.go -- Selected receipt scalar and Expected revision rule
// Related: peer_static_wire.go -- staticWireSet next-hop retention
// Related: peer_forward_facts.go -- scopePublishMu, effectiveLinkScopeChanged, scopeGeneration
// Related: readvertise_diagnostic.go -- bgp-next-hop-readvertise runtime doctor check

package reactor

import (
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRFC2545ConfigStaticAttributionOverlap proves Issue 5 / AC-7 under -race:
// overlapping initial sync (static + default-originate), static delta resends,
// and concurrent API/forwarded sends on the same peer never cross-contaminate
// ConfigStatic or NextHopSelf and never allocate a "config-static" map entry.
//
// VALIDATES: AC-7 (Issue 5) — send-scoped ConfigStatic and NextHopSelf under
// writeMu isolate configured sends from concurrent API and forwarded writers.
// PREVENTS: peer-wide sendingConfigStatic races tagging API/forwarded routes as
// config-static or sticking permanently true.
func TestRFC2545ConfigStaticAttributionOverlap(t *testing.T) {
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	negotiateForwardTestFamilies(peer, family.IPv4Unicast)
	peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
	peer.session.transport.Store(&sessionTransport{local: netip.MustParseAddr("10.0.0.1")})
	peer.settings.StaticRoutes = []StaticRoute{
		staticRouteAt("198.51.100.0/24", "10.0.0.1"),
		staticRouteAt("198.51.101.0/24", "10.0.0.1"),
	}
	peer.settings.DefaultOriginate = map[string]bool{family.IPv4Unicast.String(): true}

	r := New(&Config{LocalAS: 65000})
	r.mu.Lock()
	r.peers[peer.settings.PeerKey()] = peer
	r.mu.Unlock()
	peer.reactor = r
	adapter := &reactorAPIAdapter{r: r}

	type observedSent struct {
		prefix       netip.Prefix
		configStatic bool
		nextHopSelf  bool
		hasMetaKey   bool
	}
	var mu sync.Mutex
	var observations []observedSent
	r.setMessageReceiver(&testMessageReceiver{onSent: func(_ plugin.PeerInfo, msg bgptypes.RawMessage) {
		if msg.Direction != rpc.DirectionSent || msg.Type != msgtype.TypeUPDATE {
			return
		}
		if msg.WireUpdate == nil {
			return
		}
		if _, isEOR := msg.WireUpdate.IsEOR(); isEOR {
			return
		}
		_, hasMetaKey := msg.Meta[bgptypes.ConfigStaticMeta]
		for _, pfx := range updatePrefixes(t, msg.RawBytes, false) {
			mu.Lock()
			observations = append(observations, observedSent{
				prefix:       pfx,
				configStatic: msg.ConfigStatic,
				nextHopSelf:  msg.NextHopSelf,
				hasMetaKey:   hasMetaKey,
			})
			mu.Unlock()
		}
	}})
	peer.session.onMessageReceived = peer.session.sourceMessageCallback(r.messageReceiverForPeer(peer))

	apiSelfPrefix := netip.MustParsePrefix("203.0.113.1/32")
	apiExplicitPrefix := netip.MustParsePrefix("203.0.113.2/32")
	fwdPrefix := netip.MustParsePrefix("203.0.113.3/32")
	staticA := netip.MustParsePrefix("198.51.100.0/24")
	staticB := netip.MustParsePrefix("198.51.101.0/24")
	staticC := netip.MustParsePrefix("198.51.102.0/24")
	defaultV4 := netip.MustParsePrefix("0.0.0.0/0")

	// Start concurrent goroutines overlapping initial sync, static delta, API
	// next-hop self announce, API explicit announce, and a forwarded write.
	var wg sync.WaitGroup
	wg.Add(4)

	go func() {
		defer wg.Done()
		peer.runInitialSyncNow()
	}()

	go func() {
		defer wg.Done()
		for range 8 {
			peer.deliverStaticRouteDelta([]StaticRoute{
				staticRouteAt("198.51.100.0/24", "10.0.0.1"),
				staticRouteAt("198.51.102.0/24", "10.0.0.1"),
			})
			peer.deliverStaticRouteDelta([]StaticRoute{
				staticRouteAt("198.51.100.0/24", "10.0.0.1"),
				staticRouteAt("198.51.101.0/24", "10.0.0.1"),
			})
		}
	}()

	go func() {
		defer wg.Done()
		for i := range 8 {
			ab := attribute.NewBuilder()
			ab.SetOrigin(uint8(attribute.OriginIGP))
			ab.SetASPath([]uint32{65000})
			ab.SetMED(uint32(10 + i))
			nSelf, err := nlri.NewWireNLRI(family.IPv4Unicast, []byte{32, 203, 0, 113, 1}, false)
			if err != nil {
				t.Errorf("wire nlri self: %v", err)
				return
			}
			_ = adapter.AnnounceNLRIBatch(t.Context(), selector.All(), bgptypes.NLRIBatch{
				Family:  family.IPv4Unicast,
				NLRIs:   []nlri.NLRI{nSelf},
				NextHop: bgptypes.NewNextHopSelf(),
				Attrs:   ab,
			}, plugin.OperatorSender())

			abExp := attribute.NewBuilder()
			abExp.SetOrigin(uint8(attribute.OriginIGP))
			abExp.SetASPath([]uint32{65000})
			abExp.SetMED(uint32(100 + i))
			nExp, err := nlri.NewWireNLRI(family.IPv4Unicast, []byte{32, 203, 0, 113, 2}, false)
			if err != nil {
				t.Errorf("wire nlri explicit: %v", err)
				return
			}
			_ = adapter.AnnounceNLRIBatch(t.Context(), selector.All(), bgptypes.NLRIBatch{
				Family:  family.IPv4Unicast,
				NLRIs:   []nlri.NLRI{nExp},
				NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("10.0.0.9")),
				Attrs:   abExp,
			}, plugin.OperatorSender())
		}
	}()

	go func() {
		defer wg.Done()
		for i := range 8 {
			ub := message.GetUpdateBuilder(65000, false, true, false)
			update, err := ub.BuildUnicast(&message.UnicastParams{
				Prefix:  fwdPrefix,
				NextHop: netip.MustParseAddr("10.0.0.8"),
				Origin:  attribute.OriginIGP,
				MED:     uint32(200 + i),
				HasMED:  true,
			})
			if err != nil {
				message.PutUpdateBuilder(ub)
				t.Errorf("build unicast: %v", err)
				return
			}
			_ = peer.session.SendUpdate(update)
			message.PutUpdateBuilder(ub)
		}
	}()

	wg.Wait()

	// Post-overlap control send: verify no stuck flag remains.
	ub := message.GetUpdateBuilder(65000, false, true, false)
	postUpdate, err := ub.BuildUnicast(&message.UnicastParams{
		Prefix:  fwdPrefix,
		NextHop: netip.MustParseAddr("10.0.0.8"),
		Origin:  attribute.OriginIGP,
		MED:     999,
		HasMED:  true,
	})
	require.NoError(t, err)
	require.NoError(t, peer.session.SendUpdate(postUpdate))
	message.PutUpdateBuilder(ub)

	mu.Lock()
	defer mu.Unlock()
	require.NotEmpty(t, observations, "expected sent UPDATE observations")

	sawStatic := false
	sawDefault := false
	sawAPISelf := false
	sawAPIExplicit := false
	sawFwd := false
	for _, obs := range observations {
		assert.False(t, obs.hasMetaKey, "config-static must never be allocated into RawMessage.Meta")
		switch obs.prefix {
		case staticA, staticB, staticC:
			sawStatic = true
			assert.True(t, obs.configStatic, "configured static %s must carry ConfigStatic=true", obs.prefix)
		case defaultV4:
			sawDefault = true
			assert.True(t, obs.configStatic, "default-originate %s must carry ConfigStatic=true", obs.prefix)
		case apiSelfPrefix:
			sawAPISelf = true
			assert.False(t, obs.configStatic, "API next-hop self %s must never carry ConfigStatic=true", obs.prefix)
			assert.True(t, obs.nextHopSelf, "API next-hop self %s must carry NextHopSelf=true", obs.prefix)
		case apiExplicitPrefix:
			sawAPIExplicit = true
			assert.False(t, obs.configStatic, "API explicit %s must never carry ConfigStatic=true", obs.prefix)
			assert.False(t, obs.nextHopSelf, "API explicit %s must carry NextHopSelf=false", obs.prefix)
		case fwdPrefix:
			sawFwd = true
			assert.False(t, obs.configStatic, "non-config send %s must never carry ConfigStatic=true", obs.prefix)
			assert.False(t, obs.nextHopSelf, "non-config send %s must carry NextHopSelf=false", obs.prefix)
		}
	}
	assert.True(t, sawStatic, "must observe configured static send")
	assert.True(t, sawDefault, "must observe default-originate send")
	assert.True(t, sawAPISelf, "must observe API next-hop self send")
	assert.True(t, sawAPIExplicit, "must observe API explicit send")
	assert.True(t, sawFwd, "must observe post-overlap non-config send")
}

// TestRFC2545SentReceiptSelectedAndExpectedRevision verifies:
//   - SentOrigin.Selected is true on adjOutSelected writes, cleared by direct
//     writes, and preserved by adjOutExpected writes.
//   - C-7 install rule: an adjOutExpected write without replay advances the
//     path record's revision to its own receipt while preserving its owner,
//     whereas an adjOutExpected replay preserves the existing revision.
//   - staticWireSet records the sent next hop so withdrawStaticRoutes can
//     withdraw a route after next-hop resolution fails.
//   - sendDefaultOriginateRoutesForFamily limits emission to one family.
//
// VALIDATES: AC-6, AC-10 (Selected scalar), C-7 install rule, static writer
// next-hop retention, and per-family default-originate filter.
// PREVENTS: Selected lost on Expected replay, non-replay refeed leaving record
// revision behind ribOut, failed static withdrawals when self address vanishes.
func TestRFC2545SentReceiptSelectedAndExpectedRevision(t *testing.T) {
	t.Run("selected-scalar-and-expected-revision-rule", func(t *testing.T) {
		f := newSelectedWriterFixture(t, false)
		route := f.route(t, 1, "192.0.2.79", 0, false)

		var captured []struct {
			receipt uint64
			origin  wireu.SentOrigin
		}
		f.peer.session.onMessageReceived = func(_ *Session, _ netip.Addr, _ msgtype.MessageType, _ []byte, update *wireu.WireUpdate,
			_ bgpctx.ContextID, direction rpc.MessageDirection, _ BufHandle, _ map[string]any, _ string, _ uint64) bool {
			require.Equal(t, rpc.DirectionSent, direction)
			origin := update.SentOrigin()
			require.NotNil(t, origin)
			captured = append(captured, struct {
				receipt uint64
				origin  wireu.SentOrigin
			}{
				receipt: update.MessageID(),
				origin:  *origin,
			})
			return false
		}

		// 1. Selected write sets Selected=true on path record and sent receipt.
		ans, err := f.send(t, t.Context(), route)
		require.NoError(t, err)
		require.Equal(t, rpc.SelectedWritten, ans.Results[0].Outcome)
		require.Len(t, captured, 1)
		assert.True(t, captured[0].origin.Selected, "adjOutSelected write must emit Selected=true")
		selectedReceipt := captured[0].receipt
		require.NotZero(t, selectedReceipt)

		// Lookup installed key in adjOut.
		var installedKey adjOutKey
		f.peer.adjOut.mu.Lock()
		require.Len(t, f.peer.adjOut.routes, 1)
		for k, entry := range f.peer.adjOut.routes {
			installedKey = k
			assert.Equal(t, selectedReceipt, entry.revision)
			assert.NotNil(t, entry.selection.owner.Done())
		}
		f.peer.adjOut.mu.Unlock()

		// 2. Expected REPLAY on the selected path preserves Selected=true AND keeps revision.
		ub := message.GetUpdateBuilder(65000, false, true, false)
		replayUpdate, err := ub.BuildUnicast(&message.UnicastParams{
			Prefix:  netip.MustParsePrefix("198.18.7.0/24"),
			NextHop: netip.MustParseAddr("192.0.2.79"),
			Origin:  attribute.OriginIGP,
		})
		require.NoError(t, err)
		expectedReplayOwner := fwdItem{
			peer:              f.peer,
			session:           f.peer.session,
			originated:        true,
			authority:         adjOutExpected,
			expectedMessage:   selectedReceipt,
			sourcePolicyEpoch: route.Route.SourcePolicyEpoch,
		}
		require.NoError(t, f.peer.session.sendUpdateCounted(t.Context(), replayUpdate, nil, bgptypes.ReplayRefresh, &expectedReplayOwner, (*Session).writeUpdate))
		message.PutUpdateBuilder(ub)
		require.Len(t, captured, 2)
		assert.True(t, captured[1].origin.Selected, "adjOutExpected replay must keep Selected=true from path record")
		f.peer.adjOut.mu.Lock()
		assert.Equal(t, selectedReceipt, f.peer.adjOut.routes[installedKey].revision, "Expected replay must preserve existing revision")
		f.peer.adjOut.mu.Unlock()

		// 3. Direct write clears Selected=false on path record and sent receipt.
		ub = message.GetUpdateBuilder(65000, false, true, false)
		directUpdate, err := ub.BuildUnicast(&message.UnicastParams{
			Prefix:  netip.MustParsePrefix("198.18.7.0/24"),
			NextHop: netip.MustParseAddr("192.0.2.10"),
			Origin:  attribute.OriginIGP,
			MED:     11,
			HasMED:  true,
		})
		require.NoError(t, err)
		directOwner := fwdItem{peer: f.peer, session: f.peer.session, originated: true, nextHopSelf: true}
		require.NoError(t, f.peer.session.sendUpdateCounted(t.Context(), directUpdate, nil, bgptypes.ReplayNone, &directOwner, (*Session).writeUpdate))
		message.PutUpdateBuilder(ub)
		require.Len(t, captured, 3)
		assert.False(t, captured[2].origin.Selected, "direct write must clear Selected=false")
		assert.True(t, captured[2].origin.NextHopSelf, "direct write must preserve NextHopSelf=true")
		directReceipt := captured[2].receipt
		require.NotZero(t, directReceipt)

		// 4. C-7: Expected NON-REPLAY rebuild on the direct path keeps Selected=false,
		// keeps its owner, AND advances record revision to its own receipt.
		ub = message.GetUpdateBuilder(65000, false, true, false)
		rebuildUpdate, err := ub.BuildUnicast(&message.UnicastParams{
			Prefix:  netip.MustParsePrefix("198.18.7.0/24"),
			NextHop: netip.MustParseAddr("192.0.2.11"),
			Origin:  attribute.OriginIGP,
			MED:     12,
			HasMED:  true,
		})
		require.NoError(t, err)
		rebuildOwner := fwdItem{
			peer:            f.peer,
			session:         f.peer.session,
			originated:      true,
			nextHopSelf:     true,
			authority:       adjOutExpected,
			expectedMessage: directReceipt,
		}
		require.NoError(t, f.peer.session.sendUpdateCounted(t.Context(), rebuildUpdate, nil, bgptypes.ReplayNone, &rebuildOwner, (*Session).writeUpdate))
		message.PutUpdateBuilder(ub)
		require.Len(t, captured, 4)
		rebuildReceipt := captured[3].receipt
		require.NotEqual(t, directReceipt, rebuildReceipt)
		assert.False(t, captured[3].origin.Selected, "Expected rebuild on direct path must keep Selected=false")
		assert.True(t, captured[3].origin.Local, "Expected rebuild must preserve local owner")
		assert.True(t, captured[3].origin.NextHopSelf, "Expected rebuild must preserve NextHopSelf=true")
		f.peer.adjOut.mu.Lock()
		entry := f.peer.adjOut.routes[installedKey]
		require.NotNil(t, entry)
		assert.Equal(t, rebuildReceipt, entry.revision, "C-7: Expected non-replay write must advance revision to its own receipt")
		assert.Nil(t, entry.owner.source, "C-7: Expected non-replay write must keep local owner")
		f.peer.adjOut.mu.Unlock()
	})

	t.Run("static-wire-retains-next-hop-for-withdrawal", func(t *testing.T) {
		peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
		negotiateForwardTestFamilies(peer, family.IPv4Unicast)
		peer.session.transport.Store(&sessionTransport{local: netip.MustParseAddr("10.0.0.1")})
		route := StaticRoute{
			Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
			NextHop: bgptypes.NewNextHopSelf(),
		}
		peer.settings.StaticRoutes = []StaticRoute{route}
		peer.runInitialSyncNow()

		// Lose the session's local endpoint so next-hop self no longer resolves.
		peer.session.transport.Store(&sessionTransport{})
		before := len(conn.written())
		peer.deliverStaticRouteDelta(nil)

		bodies := updateBodies(t, conn.written()[before:])
		require.Len(t, bodies, 1, "withdrawStaticRoutes must withdraw using recorded sent next hop when resolution fails")
		assert.Equal(t, []netip.Prefix{route.Prefix}, updatePrefixes(t, bodies[0], true))
	})

	t.Run("default-originate-family-filter", func(t *testing.T) {
		peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast, family.IPv6Unicast)
		negotiateForwardTestFamilies(peer, family.IPv4Unicast, family.IPv6Unicast)
		peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
		peer.session.transport.Store(&sessionTransport{local: netip.MustParseAddr("2001:db8::1")})
		peer.settings.DefaultOriginate = map[string]bool{
			family.IPv4Unicast.String(): true,
			family.IPv6Unicast.String(): true,
		}

		var sentFamilies []family.Family
		var sentConfigStatic []bool
		peer.session.onMessageReceived = func(_ *Session, _ netip.Addr, _ msgtype.MessageType, body []byte, update *wireu.WireUpdate,
			_ bgpctx.ContextID, _ rpc.MessageDirection, _ BufHandle, _ map[string]any, _ string, _ uint64) bool {
			origin := update.SentOrigin()
			require.NotNil(t, origin)
			sentConfigStatic = append(sentConfigStatic, origin.ConfigStatic)
			wu := wireu.NewWireUpdate(body, peer.session.sendCtxID)
			if nlriBytes, err := wu.NLRI(); err == nil && len(nlriBytes) > 0 {
				sentFamilies = append(sentFamilies, family.IPv4Unicast)
			}
			if mp, err := wu.MPReach(); err == nil && mp != nil {
				sentFamilies = append(sentFamilies, mp.Family())
			}
			return false
		}

		// Filter to IPv6 unicast only: IPv4 default must not be emitted.
		peer.settings.LocalAddress = netip.Addr{}
		peer.sendDefaultOriginateRoutesForFamily(t.Context(), peer.session, peer.negotiated.Load(), family.IPv6Unicast)
		require.Equal(t, []family.Family{family.IPv6Unicast}, sentFamilies)
		require.Equal(t, []bool{true}, sentConfigStatic)
	})
}

// TestRFC2545ExpectedNonReplayCallerCensus verifies that every non-test
// assignment of adjOutExpected in the reactor package belongs to a known site
// and that no existing announcement caller sends an Expected announcement
// without a replay marker.
//
// VALIDATES: C-7 safety precondition — no existing production caller silently
// changes revision behavior when Expected non-replay writes advance revision.
// PREVENTS: an unaudited adjOutExpected announcement caller accidentally
// advancing revision without updating its caller state.
func TestRFC2545ExpectedNonReplayCallerCensus(t *testing.T) {
	allowed := map[string]bool{
		"reactor_api_batch.go":     true, // initBatchOwner / queueBehindForwards (caller-controlled Replay)
		"reactor_api_forward.go":   true, // fenceHeld (forward-rail refresh replay)
		"relay_retire_original.go": true, // withdrawal-only original retirement
		"replay_transition.go":     true, // handleReplayCommit (always sets metaKeyReplay: true)
	}

	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	fset := token.NewFileSet()
	found := make(map[string]int)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, parseErr := parser.ParseFile(fset, filepath.Clean(name), nil, 0)
		require.NoError(t, parseErr)
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.AssignStmt:
				for _, rhs := range node.Rhs {
					if ident, ok := rhs.(*ast.Ident); ok && ident.Name == "adjOutExpected" {
						found[name]++
					}
				}
			case *ast.KeyValueExpr:
				if ident, ok := node.Value.(*ast.Ident); ok && ident.Name == "adjOutExpected" {
					found[name]++
				}
			}
			return true
		})
	}
	for file := range found {
		assert.True(t, allowed[file], "unexpected production adjOutExpected assignment in %s; verify whether it carries a replay marker", file)
	}
	assert.NotEmpty(t, found, "census must locate known adjOutExpected assignment sites")
}

// newIPv6ScopePeer creates a reactor and an IPv6 eBGP peer wired with fake
// address and neighbor tables so tests can deterministically drive ordered
// link-scope publication across watch, reload, and establishment.
func newIPv6ScopePeer(t *testing.T, liveSession bool) (*Reactor, *Peer, *atomic.Pointer[[]netip.Prefix], *atomic.Pointer[[]network.Neighbor]) {
	t.Helper()

	r := New(&Config{LocalAS: 65000})
	settings := NewPeerSettings(netip.MustParseAddr("2001:db8:1::2"), 65000, 65001, 0x0a000001)
	settings.LocalAddress = netip.MustParseAddr("2001:db8:1::1")
	settings.LinkLocal = netip.MustParseAddr("fe80::1")

	peer := NewPeer(settings)
	peer.reactor = r
	r.mu.Lock()
	r.peers[settings.PeerKey()] = peer
	r.mu.Unlock()

	var curAddrs atomic.Pointer[[]netip.Prefix]
	var curNeighbors atomic.Pointer[[]network.Neighbor]
	initAddrs := []netip.Prefix{netip.MustParsePrefix("2001:db8:1::/64")}
	initNeighbors := []network.Neighbor{}
	curAddrs.Store(&initAddrs)
	curNeighbors.Store(&initNeighbors)

	savedAddr := readAddressTable
	savedNeigh := readNeighborTable
	readAddressTable = func() ([]netip.Prefix, error) {
		p := curAddrs.Load()
		if p == nil {
			return nil, nil
		}
		out := make([]netip.Prefix, len(*p))
		copy(out, *p)
		return out, nil
	}
	readNeighborTable = func() ([]network.Neighbor, error) {
		p := curNeighbors.Load()
		if p == nil {
			return nil, nil
		}
		out := make([]network.Neighbor, len(*p))
		copy(out, *p)
		return out, nil
	}
	t.Cleanup(func() {
		readAddressTable = savedAddr
		readNeighborTable = savedNeigh
	})

	if liveSession {
		session := NewSession(settings)
		session.transport.Store(&sessionTransport{
			local: netip.MustParseAddr("2001:db8:1::1"),
		})
		peer.mu.Lock()
		peer.session = session
		peer.mu.Unlock()
		peer.refreshForwardFacts()
	}

	return r, peer, &curAddrs, &curNeighbors
}

// TestRFC2545LinkScopePublicationOrder proves AC-9 / C-8 / Risk R-12 under -race:
//   - An older reload read cannot overwrite a newer watch-published table, while
//     the reload's new settings are still rebuilt on the newer table and
//     scopeGeneration/signals do not fire twice.
//   - A watch fan-out stores linkScope on a peer with no session (keeping
//     fwdFacts nil) so an in-flight establishment that read an older table
//     builds its first facts from the newer table without signaling.
//   - Concurrent watch and reload publications race cleanly and converge to the
//     newest read.
//   - Table reorder, unrelated neighbor entries, and watch-status-only changes
//     do not raise scopeGeneration or signal, whereas a tracked third-party
//     Link-Local flip raises scopeGeneration and signals once.
//
// VALIDATES: AC-9 / C-8 ordered link-scope publication and Effective-change predicate.
// PREVENTS: Risk R-12 stale table overwrites between reload, watch, and
// establishment, and spurious re-advertisement passes on unrelated table noise.
func TestRFC2545LinkScopePublicationOrder(t *testing.T) {
	t.Run("reload-older-table-keeps-watch-newer-table", func(t *testing.T) {
		r, peer, curAddrs, _ := newIPv6ScopePeer(t, true)
		require.True(t, peer.llScope.Load().peerOnLink)
		require.Equal(t, nhModeSelfV6LL, peer.forwardFacts().selfMode)
		genStart := peer.scopeGeneration.Load()
		require.GreaterOrEqual(t, genStart, uint64(1))

		var signals atomic.Int32
		hook := func(*Session, bool) { signals.Add(1) }
		peer.readvertiseSignalHook.Store(&hook)

		// Reload reads old on-link table before kernel flips.
		oldRead := r.readLinkTables()

		// Kernel flips to /128 (peer off-link), watch publishes newer table.
		offLink := []netip.Prefix{netip.MustParsePrefix("2001:db8:1::1/128")}
		curAddrs.Store(&offLink)
		r.refreshPeerLinkScopes()

		require.False(t, peer.llScope.Load().peerOnLink)
		require.Equal(t, nhModeSelfV6, peer.forwardFacts().selfMode)
		assert.Equal(t, genStart+1, peer.scopeGeneration.Load(), "watch flip must raise scopeGeneration once")
		assert.Equal(t, int32(1), signals.Load(), "watch flip must signal once")

		// Reload applies a new hot-swappable policy and publishes with its older read.
		peer.mu.Lock()
		peer.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
		peer.mu.Unlock()
		peer.refreshForwardFactsIfLiveSeq(oldRead.connected, oldRead.neighbors, oldRead.seq)

		// Newer table MUST win AND reload's new settings MUST be reflected on the rebuilt facts.
		assert.False(t, peer.llScope.Load().peerOnLink, "older reload read must not overwrite newer watch table")
		assert.Equal(t, nhModeSelfV6, peer.forwardFacts().selfMode)
		assert.Equal(t, routepolicy.FinalAccept, peer.forwardFacts().exportPolicy.Final())
		assert.Equal(t, genStart+1, peer.scopeGeneration.Load(), "older reload rebuild on unchanged newer table must not bump scopeGeneration again")
		assert.Equal(t, int32(1), signals.Load(), "older reload rebuild must not signal a second time")
	})

	t.Run("establishment-older-table-uses-fanout-newer-table", func(t *testing.T) {
		r, peer, curAddrs, _ := newIPv6ScopePeer(t, false)
		offLink := []netip.Prefix{netip.MustParsePrefix("2001:db8:1::1/128")}
		curAddrs.Store(&offLink)

		var signals atomic.Int32
		hook := func(*Session, bool) { signals.Add(1) }
		peer.readvertiseSignalHook.Store(&hook)

		// Establishment reads old /128 table before the session finishes publishing.
		oldRead := r.readLinkTables()

		// Kernel gains /64; watch fan-out delivers newer scope while peer has NO session.
		onLink := []netip.Prefix{netip.MustParsePrefix("2001:db8:1::/64")}
		curAddrs.Store(&onLink)
		r.refreshPeerLinkScopes()

		require.Nil(t, peer.forwardFacts(), "peer without session must keep fwdFacts nil")
		require.NotNil(t, peer.llScope.Load(), "watch fan-out must store linkScope for peer without session")
		require.True(t, peer.llScope.Load().peerOnLink)
		assert.Equal(t, int32(0), signals.Load(), "watch fan-out on down peer must not signal")

		// Session now establishes using its older read; scopePublishMu must select the newer fan-out table.
		session := NewSession(peer.settings)
		session.transport.Store(&sessionTransport{
			local: netip.MustParseAddr("2001:db8:1::1"),
		})
		peer.mu.Lock()
		peer.session = session
		peer.mu.Unlock()
		peer.refreshForwardFactsFrom(oldRead)

		require.NotNil(t, peer.forwardFacts())
		assert.True(t, peer.llScope.Load().peerOnLink, "establishment must adopt newer fan-out table")
		assert.Equal(t, nhModeSelfV6LL, peer.forwardFacts().selfMode)
		assert.GreaterOrEqual(t, peer.scopeGeneration.Load(), uint64(1))
		assert.Equal(t, int32(0), signals.Load(), "establishment must signal nothing")
	})

	t.Run("concurrent-interleaved-reload-and-watch", func(t *testing.T) {
		r, peer, curAddrs, curNeighbors := newIPv6ScopePeer(t, true)
		onLink := []netip.Prefix{netip.MustParsePrefix("2001:db8:1::/64")}
		offLink := []netip.Prefix{netip.MustParsePrefix("2001:db8:1::1/128")}
		neighA := []network.Neighbor{
			{Address: netip.MustParseAddr("2001:db8:1::9"), LinkAddress: "aa:bb:cc:dd:ee:01", Device: "eth0", Binding: network.NeighborBindingValid},
			{Address: netip.MustParseAddr("fe80::9"), LinkAddress: "aa:bb:cc:dd:ee:01", Device: "eth0", Binding: network.NeighborBindingValid},
		}
		neighB := []network.Neighbor{
			{Address: netip.MustParseAddr("2001:db8:1::9"), LinkAddress: "aa:bb:cc:dd:ee:02", Device: "eth0", Binding: network.NeighborBindingValid},
			{Address: netip.MustParseAddr("fe80::99"), LinkAddress: "aa:bb:cc:dd:ee:02", Device: "eth0", Binding: network.NeighborBindingValid},
		}

		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			for i := range 25 {
				if i%2 == 0 {
					curAddrs.Store(&onLink)
					curNeighbors.Store(&neighA)
				} else {
					curAddrs.Store(&offLink)
					curNeighbors.Store(&neighB)
				}
			}
		}()
		go func() {
			defer wg.Done()
			for range 25 {
				r.refreshPeerLinkScopes()
			}
		}()
		go func() {
			defer wg.Done()
			for range 25 {
				peer.refreshForwardFactsIfLive()
			}
		}()
		wg.Wait()

		// Converge to a known final table.
		curAddrs.Store(&onLink)
		curNeighbors.Store(&neighB)
		r.refreshPeerLinkScopes()

		assert.True(t, peer.llScope.Load().peerOnLink)
		assert.Equal(t, nhModeSelfV6LL, peer.forwardFacts().selfMode)
		assert.Equal(t, netip.MustParseAddr("fe80::99"), peer.linkLocalNextHopFor(peer.session, netip.MustParseAddr("2001:db8:1::9"), family.IPv6Unicast))
	})

	t.Run("negative-controls-and-third-party-flip", func(t *testing.T) {
		r, peer, curAddrs, curNeighbors := newIPv6ScopePeer(t, true)
		twoPrefixes := []netip.Prefix{
			netip.MustParsePrefix("2001:db8:1::/64"),
			netip.MustParsePrefix("2001:db8:2::/64"),
		}
		curAddrs.Store(&twoPrefixes)
		neighInit := []network.Neighbor{
			{Address: netip.MustParseAddr("2001:db8:1::9"), LinkAddress: "aa:bb:cc:dd:ee:01", Device: "eth0", Binding: network.NeighborBindingValid},
			{Address: netip.MustParseAddr("fe80::aa"), LinkAddress: "aa:bb:cc:dd:ee:01", Device: "eth0", Binding: network.NeighborBindingValid},
		}
		curNeighbors.Store(&neighInit)
		r.refreshPeerLinkScopes()

		// Track third-party global 2001:db8:1::9 by evaluating it once.
		gotLL := peer.linkLocalNextHopFor(peer.session, netip.MustParseAddr("2001:db8:1::9"), family.IPv6Unicast)
		require.Equal(t, netip.MustParseAddr("fe80::aa"), gotLL)

		var signals atomic.Int32
		hook := func(*Session, bool) { signals.Add(1) }
		peer.readvertiseSignalHook.Store(&hook)
		genBefore := peer.scopeGeneration.Load()

		// 1. Table reorder -> no effective change.
		reordered := []netip.Prefix{
			netip.MustParsePrefix("2001:db8:2::/64"),
			netip.MustParsePrefix("2001:db8:1::/64"),
		}
		curAddrs.Store(&reordered)
		r.refreshPeerLinkScopes()
		assert.Equal(t, genBefore, peer.scopeGeneration.Load(), "prefix table reorder must not bump scopeGeneration")
		assert.Equal(t, int32(0), signals.Load(), "prefix table reorder must not signal")

		// 2. Unrelated neighbor entry -> no effective change.
		withUnrelated := append(append([]network.Neighbor(nil), neighInit...),
			network.Neighbor{Address: netip.MustParseAddr("2001:db8:1::77"), LinkAddress: "00:11:22:33:44:77", Device: "eth0", Binding: network.NeighborBindingValid},
			network.Neighbor{Address: netip.MustParseAddr("fe80::77"), LinkAddress: "00:11:22:33:44:77", Device: "eth0", Binding: network.NeighborBindingValid},
		)
		curNeighbors.Store(&withUnrelated)
		r.refreshPeerLinkScopes()
		assert.Equal(t, genBefore, peer.scopeGeneration.Load(), "unrelated neighbor entry must not bump scopeGeneration")
		assert.Equal(t, int32(0), signals.Load(), "unrelated neighbor entry must not signal")

		// 3. Watch-status-only change -> no effective change.
		r.neighborWatch.Store(&neighborWatchState{status: neighborWatchRunning})
		r.refreshPeerLinkScopes()
		assert.Equal(t, genBefore, peer.scopeGeneration.Load(), "watch-status-only change must not bump scopeGeneration")
		assert.Equal(t, int32(0), signals.Load(), "watch-status-only change must not signal")

		// 4. Positive control: tracked third-party Link-Local moves fe80::aa -> fe80::bb.
		moved := []network.Neighbor{
			{Address: netip.MustParseAddr("2001:db8:1::9"), LinkAddress: "aa:bb:cc:dd:ee:01", Device: "eth0", Binding: network.NeighborBindingValid},
			{Address: netip.MustParseAddr("fe80::bb"), LinkAddress: "aa:bb:cc:dd:ee:01", Device: "eth0", Binding: network.NeighborBindingValid},
		}
		curNeighbors.Store(&moved)
		r.refreshPeerLinkScopes()
		assert.Equal(t, genBefore+1, peer.scopeGeneration.Load(), "tracked third-party Link-Local move must bump scopeGeneration")
		assert.Equal(t, int32(1), signals.Load(), "tracked third-party Link-Local move must signal once")
	})
}

// TestRFC2545StaleScopeWriteStartsPass proves AC-9 link-scope generation stale-
// write detection across all write paths, negative controls (withdrawal, zero
// stamp, current stamp), reload-before-watch signaling, and a static AST census
// verifying every link-scope next-hop builder stamps its write.
//
// VALIDATES: AC-9 — a reachable announcement stamped with an older nonzero
// scopeGeneration signals scheduleReadvertise under writeMu, while withdrawals,
// unstamped writes, and current stamps signal nothing.
// PREVENTS: a write built before a link-scope flip overwriting the peer's wire
// state after the flip pass with no follow-up pass to repair it.
func TestRFC2545StaleScopeWriteStartsPass(t *testing.T) {
	t.Run("paths-and-negative-controls", func(t *testing.T) {
		peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast, family.IPv6Unicast)
		negotiateForwardTestFamilies(peer, family.IPv4Unicast, family.IPv6Unicast)
		peer.settings.LocalAddress = netip.MustParseAddr("2001:db8:1::1")
		peer.session.transport.Store(&sessionTransport{local: netip.MustParseAddr("2001:db8:1::1")})

		peer.scopeGeneration.Store(5)
		staleGen := uint64(4)
		currentGen := uint64(5)

		var signals atomic.Int32
		var allFamCount atomic.Int32
		hook := func(_ *Session, allCandidates bool) {
			signals.Add(1)
			if allCandidates {
				allFamCount.Add(1)
			}
		}
		peer.readvertiseSignalHook.Store(&hook)

		buildAnnounce := func(pfx string, med uint32) *message.Update {
			ub := message.GetUpdateBuilder(65000, false, true, false)
			defer message.PutUpdateBuilder(ub)
			u, err := ub.BuildUnicast(&message.UnicastParams{
				Prefix:  netip.MustParsePrefix(pfx),
				NextHop: netip.MustParseAddr("2001:db8:1::1"),
				Origin:  attribute.OriginIGP,
				MED:     med,
				HasMED:  true,
			})
			require.NoError(t, err)
			return u
		}

		// 1. Forward rail (fwdItem carrying stale stamp) -> signals with allCandidates=true.
		fwdOwner := fwdItem{peer: peer, session: peer.session, originated: true, scopeGeneration: staleGen}
		require.NoError(t, peer.session.sendUpdateCounted(t.Context(), buildAnnounce("2001:db8:10::/48", 1), nil, bgptypes.ReplayNone, &fwdOwner, (*Session).writeUpdate))
		assert.Equal(t, int32(1), signals.Load(), "stale forward write must signal")
		assert.Equal(t, int32(1), allFamCount.Load(), "stale write must signal allCandidates=true")

		// 2. Selected rail (writeSelectedItem carrying stale stamp) -> signals.
		selUpd := buildAnnounce("2001:db8:11::/48", 2)
		selBuf := make([]byte, message.MaxMsgLen)
		selLen := selUpd.WriteTo(selBuf, 0, nil)
		selBody := selBuf[message.HeaderLen:selLen]
		selItem := fwdItem{
			peer:            peer,
			session:         peer.session,
			originated:      true,
			scopeGeneration: staleGen,
			rawBodies:       [][]byte{selBody},
		}
		require.NoError(t, peer.session.acquireWriteContext(t.Context(), fwdWriteDeadline()))
		selErr := peer.session.writeSelectedItem(&selItem)
		flushErr := peer.session.flushWrites()
		peer.session.releaseWrites()
		require.NoError(t, selErr)
		require.NoError(t, flushErr)
		assert.Equal(t, int32(2), signals.Load(), "stale selected write must signal")

		// 3. Static / default / direct sendAnnounceStamped carrying stale stamp -> signals.
		routeSpec := bgptypes.RouteSpec{
			Prefix:  netip.MustParsePrefix("2001:db8:12::/48"),
			NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("2001:db8:1::1")),
		}
		require.NoError(t, peer.session.sendAnnounceStamped(routeSpec, netip.Addr{}, 65000, false, true, true, staleGen))
		assert.Equal(t, int32(3), signals.Load(), "stale sendAnnounceStamped write must signal")

		// 4. API rail (announceTarget carrying stale stamp) -> signals.
		target := announceTarget{peer: peer, session: peer.session, scopeGeneration: staleGen}
		require.NoError(t, target.sendBatchUpdate(t.Context(), buildAnnounce("2001:db8:13::/48", 4), message.MaxMsgLen, false, bgptypes.NLRIBatch{Family: family.IPv6Unicast}))
		assert.Equal(t, int32(4), signals.Load(), "stale API batch write must signal")

		// Negative control A: pure withdrawal with stale stamp -> ZERO signals.
		seedV4 := func() {
			ub := message.GetUpdateBuilder(65000, false, true, false)
			defer message.PutUpdateBuilder(ub)
			u, err := ub.BuildUnicast(&message.UnicastParams{
				Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
				NextHop: netip.MustParseAddr("10.0.0.1"),
				Origin:  attribute.OriginIGP,
			})
			require.NoError(t, err)
			o := fwdItem{peer: peer, session: peer.session, originated: true, scopeGeneration: currentGen}
			require.NoError(t, peer.session.sendUpdateCounted(t.Context(), u, nil, bgptypes.ReplayNone, &o, (*Session).writeUpdate))
		}
		seedV4()
		withdrawUpd := &message.Update{WithdrawnRoutes: []byte{24, 198, 51, 100}}
		wdOwner := fwdItem{peer: peer, session: peer.session, originated: true, scopeGeneration: staleGen}
		require.NoError(t, peer.session.sendUpdateCounted(t.Context(), withdrawUpd, nil, bgptypes.ReplayNone, &wdOwner, (*Session).writeUpdate))
		assert.Equal(t, int32(4), signals.Load(), "withdrawal with stale stamp must signal nothing")

		// Negative control B: unstamped (0) reachable write -> ZERO signals.
		zeroSpec := bgptypes.RouteSpec{
			Prefix:  netip.MustParsePrefix("2001:db8:14::/48"),
			NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("2001:db8:1::1")),
		}
		require.NoError(t, peer.session.sendAnnounceStamped(zeroSpec, netip.Addr{}, 65000, false, true, true, 0))
		assert.Equal(t, int32(4), signals.Load(), "unstamped reachable write must signal nothing")

		// Negative control C: current-generation reachable write -> ZERO signals.
		curOwner := fwdItem{peer: peer, session: peer.session, originated: true, scopeGeneration: currentGen}
		require.NoError(t, peer.session.sendUpdateCounted(t.Context(), buildAnnounce("2001:db8:15::/48", 6), nil, bgptypes.ReplayNone, &curOwner, (*Session).writeUpdate))
		assert.Equal(t, int32(4), signals.Load(), "current-generation write must signal nothing")
	})

	t.Run("reload-changed-answer-signals-before-watch", func(t *testing.T) {
		r, peer, curAddrs, _ := newIPv6ScopePeer(t, true)
		var signals atomic.Int32
		hook := func(*Session, bool) { signals.Add(1) }
		peer.readvertiseSignalHook.Store(&hook)
		genBefore := peer.scopeGeneration.Load()

		// Kernel flips before watch runs; reload reads the new table first.
		offLink := []netip.Prefix{netip.MustParsePrefix("2001:db8:1::1/128")}
		curAddrs.Store(&offLink)
		peer.refreshForwardFactsIfLive()

		assert.Equal(t, genBefore+1, peer.scopeGeneration.Load(), "reload reading changed answer must bump scopeGeneration")
		assert.Equal(t, int32(1), signals.Load(), "reload reading changed answer must signal")

		// Watch runs next and hits equal-table guard: must not signal a second time.
		r.refreshPeerLinkScopes()
		assert.Equal(t, genBefore+1, peer.scopeGeneration.Load())
		assert.Equal(t, int32(1), signals.Load())
	})

	t.Run("builder-scope-stamp-census", func(t *testing.T) {
		// Every production file in reactor that calls linkLocalNextHopFor,
		// applyEgressNextHopScope, or normalizeOrdinaryNextHop must be in this
		// audited set, and every non-helper file must reference scopeGeneration.
		audited := map[string]bool{
			"egress_inject_filter.go":    true, // normalizeOrdinaryNextHop + gateScopeGeneration
			"forward_rs.go":              true, // reactorForwardRSSectionResult stamps scopeGeneration
			"peer_initial_sync.go":       true, // default-originate + configuredDefaultOriginateRecipe stamp scopeGeneration
			"peer_send.go":               true, // SendAnnounce stamps scopeGeneration
			"peer_static_wire.go":        true, // static builders + configuredStaticRecipeForKey stamp scopeGeneration
			"reactor_api_batch.go":       true, // writeDirectAnnounceNLRIBatch + stale rail stamp scopeGeneration
			"reactor_api_forward.go":     true, // forwardUpdateSelected stamps scopeGeneration
			"stale_readvertise_chain.go": true, // evaluateStaleForwardWholeChain (callers load scopeGeneration before calling)
		}
		helperOnly := map[string]bool{
			"stale_readvertise_chain.go": true, // noteLinkScopeWrite also lives here, so check passes either way
		}

		entries, err := os.ReadDir(".")
		require.NoError(t, err)
		fset := token.NewFileSet()
		found := make(map[string]bool)
		hasScopeGen := make(map[string]bool)
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, parseErr := parser.ParseFile(fset, filepath.Clean(name), nil, 0)
			require.NoError(t, parseErr)
			ast.Inspect(file, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.CallExpr:
					switch fun := node.Fun.(type) {
					case *ast.Ident:
						if fun.Name == "applyEgressNextHopScope" {
							found[name] = true
						}
					case *ast.SelectorExpr:
						if fun.Sel.Name == "linkLocalNextHopFor" || fun.Sel.Name == "normalizeOrdinaryNextHop" {
							found[name] = true
						}
					}
				case *ast.Ident:
					if node.Name == "scopeGeneration" || node.Name == "gateScopeGeneration" || node.Name == "sendAnnounceStamped" {
						hasScopeGen[name] = true
					}
				}
				return true
			})
		}
		assert.NotEmpty(t, found)
		for file := range found {
			assert.True(t, audited[file], "unaudited production link-scope next-hop builder in %s; must load peer.scopeGeneration before reading scope/facts", file)
			if !helperOnly[file] {
				assert.True(t, hasScopeGen[file], "production link-scope builder %s must stamp writes with scopeGeneration", file)
			}
		}
	})
}

// TestRFC2545BoundExpectedSkippedKeyWarning verifies that a bound
// adjOutExpected announcement whose final writer skips a key with no error
// appends boundExpectedSkippedWarning to UpdateRouteOutput.Warnings (leaving
// Announced unchanged) across all four skip cases (absent/no-released,
// overtaken revision, zero SentOwnerMessage, owed to recovery), while policy
// exclusion and unbound Expected writes emit no warning.
//
// VALIDATES: Spec "The Configured phase does not consume a key it did not write"
// — bound Expected skipped-key warning on UpdateRouteOutput.Warnings.
// PREVENTS: a bound replay silently treating an overtaken, absent, zero-receipt,
// or recovery-owed key as written without telling the caller.
func TestRFC2545BoundExpectedSkippedKeyWarning(t *testing.T) {
	newBoundFixture := func(t *testing.T) (*Reactor, *Peer, *reactorAPIAdapter, uint64, adjOutKey) {
		t.Helper()
		peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
		negotiateForwardTestFamilies(peer, family.IPv4Unicast)
		peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
		peer.session.transport.Store(&sessionTransport{local: netip.MustParseAddr("10.0.0.1")})
		peer.session.initialReplay.Store(77)

		r := New(&Config{LocalAS: 65000})
		r.mu.Lock()
		r.peers[peer.settings.PeerKey()] = peer
		r.mu.Unlock()
		peer.reactor = r
		adapter := &reactorAPIAdapter{r: r}

		// Seed one route at 198.51.100.0/24 so adjOut holds a known receipt.
		ub := message.GetUpdateBuilder(65000, false, true, false)
		seedUpd, err := ub.BuildUnicast(&message.UnicastParams{
			Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
			NextHop: netip.MustParseAddr("10.0.0.1"),
			Origin:  attribute.OriginIGP,
		})
		message.PutUpdateBuilder(ub)
		require.NoError(t, err)
		owner := fwdItem{peer: peer, session: peer.session, originated: true}
		require.NoError(t, peer.session.sendUpdateCounted(t.Context(), seedUpd, nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdate))

		var key adjOutKey
		var receipt uint64
		peer.adjOut.mu.Lock()
		require.Len(t, peer.adjOut.routes, 1)
		for k, entry := range peer.adjOut.routes {
			key = k
			receipt = entry.revision
		}
		peer.adjOut.mu.Unlock()
		require.NotZero(t, receipt)
		return r, peer, adapter, receipt, key
	}

	makeBatch := func(t *testing.T, pfxWire []byte, destOwner, destSession, sentMsg uint64) (bgptypes.NLRIBatch, plugin.Sender) {
		t.Helper()
		n, err := nlri.NewWireNLRI(family.IPv4Unicast, pfxWire, false)
		require.NoError(t, err)
		ab := attribute.NewBuilder()
		ab.SetOrigin(uint8(attribute.OriginIGP))
		ab.SetASPath([]uint32{65000})
		ab.SetMED(42)
		sender := plugin.OperatorSender()
		if destOwner != 0 && destSession != 0 {
			sender, err = sender.WithDestination(destOwner, destSession)
			require.NoError(t, err)
		}
		return bgptypes.NLRIBatch{
			Family:           family.IPv4Unicast,
			NLRIs:            []nlri.NLRI{n},
			NextHop:          bgptypes.NewNextHopExplicit(netip.MustParseAddr("10.0.0.1")),
			Attrs:            ab,
			DestinationOwner: destOwner,
			SentOwnerMessage: sentMsg,
			Replay:           bgptypes.ReplayRefresh,
		}, sender
	}

	t.Run("case-1-absent-record-and-no-released-receipt", func(t *testing.T) {
		_, peer, adapter, receipt, _ := newBoundFixture(t)
		// 198.51.101.0/24 is absent from adjOut and has no released receipt.
		batch, sender := makeBatch(t, []byte{24, 198, 51, 101}, peer.sourceOwner, peer.session.initialReplay.Load(), receipt)
		out, err := adapter.AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, sender)
		require.NoError(t, err)
		require.NotNil(t, out)
		assert.Contains(t, out.Warnings, boundExpectedSkippedWarning)
		assert.Equal(t, uint32(1), out.Announced, "Announced count must stay unchanged")
	})

	t.Run("case-2-overtaken-revision", func(t *testing.T) {
		_, peer, adapter, oldReceipt, key := newBoundFixture(t)
		// Overwrite 198.51.100.0/24 with a newer direct write so entry.revision advances.
		ub := message.GetUpdateBuilder(65000, false, true, false)
		newerUpd, err := ub.BuildUnicast(&message.UnicastParams{
			Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
			NextHop: netip.MustParseAddr("10.0.0.1"),
			Origin:  attribute.OriginIGP,
			MED:     9,
			HasMED:  true,
		})
		message.PutUpdateBuilder(ub)
		require.NoError(t, err)
		owner := fwdItem{peer: peer, session: peer.session, originated: true}
		require.NoError(t, peer.session.sendUpdateCounted(t.Context(), newerUpd, nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdate))

		peer.adjOut.mu.Lock()
		newEntry, ok := peer.adjOut.routes[key]
		var newRevision uint64
		if ok {
			newRevision = newEntry.revision
		}
		peer.adjOut.mu.Unlock()
		require.True(t, ok, "route must remain in adjOut after overwrite")
		require.Greater(t, newRevision, oldReceipt, "overwrite must advance adjOut entry revision")

		batch, sender := makeBatch(t, []byte{24, 198, 51, 100}, peer.sourceOwner, peer.session.initialReplay.Load(), oldReceipt)
		out, err := adapter.AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, sender)
		require.NoError(t, err)
		require.NotNil(t, out)
		assert.Contains(t, out.Warnings, boundExpectedSkippedWarning)
		assert.Equal(t, uint32(1), out.Announced)
	})

	t.Run("case-3-zero-sent-owner-message", func(t *testing.T) {
		_, peer, _, _, _ := newBoundFixture(t)
		ub := message.GetUpdateBuilder(65000, false, true, false)
		upd, err := ub.BuildUnicast(&message.UnicastParams{
			Prefix:  netip.MustParsePrefix("198.51.100.0/24"),
			NextHop: netip.MustParseAddr("10.0.0.1"),
			Origin:  attribute.OriginIGP,
			MED:     7,
			HasMED:  true,
		})
		message.PutUpdateBuilder(ub)
		require.NoError(t, err)
		owner := fwdItem{
			peer:               peer,
			session:            peer.session,
			originated:         true,
			authority:          adjOutExpected,
			expectedMessage:    0,
			destinationOwner:   peer.sourceOwner,
			destinationSession: peer.session.initialReplay.Load(),
		}
		require.NoError(t, peer.session.sendUpdateCounted(t.Context(), upd, nil, bgptypes.ReplayRefresh, &owner, (*Session).writeUpdate))
		assert.Equal(t, 1, owner.expectedSkipped, "bound adjOutExpected with zero expectedMessage must record expectedSkipped")
	})

	t.Run("case-4-key-owed-to-recovery", func(t *testing.T) {
		_, peer, adapter, receipt, key := newBoundFixture(t)
		peer.adjOut.mu.Lock()
		if peer.adjOut.owed == nil {
			peer.adjOut.owed = make(map[adjOutKey]*adjOutOwed)
		}
		peer.adjOut.owed[key] = &adjOutOwed{session: peer.session, family: family.IPv4Unicast, nlri: []byte{24, 198, 51, 100}}
		peer.adjOut.mu.Unlock()

		batch, sender := makeBatch(t, []byte{24, 198, 51, 100}, peer.sourceOwner, peer.session.initialReplay.Load(), receipt)
		out, err := adapter.AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, sender)
		require.NoError(t, err)
		require.NotNil(t, out)
		assert.Contains(t, out.Warnings, boundExpectedSkippedWarning)
		assert.Equal(t, uint32(1), out.Announced)
	})

	t.Run("negative-control-policy-exclusion-emits-no-warning", func(t *testing.T) {
		_, peer, adapter, receipt, _ := newBoundFixture(t)
		peer.mu.Lock()
		peer.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalReject)
		peer.mu.Unlock()
		peer.refreshForwardFactsIfLiveFrom(nil, neighborView{})

		batch, sender := makeBatch(t, []byte{24, 198, 51, 100}, peer.sourceOwner, peer.session.initialReplay.Load(), receipt)
		out, err := adapter.AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, sender)
		require.NoError(t, err)
		require.NotNil(t, out)
		assert.Empty(t, out.Warnings, "export policy exclusion must not emit boundExpectedSkippedWarning")
	})

	t.Run("negative-control-unbound-expected-emits-no-warning", func(t *testing.T) {
		_, _, adapter, receipt, _ := newBoundFixture(t)
		// Absent key, but UNBOUND (DestinationOwner == 0, DestinationSession == 0).
		batch, sender := makeBatch(t, []byte{24, 198, 51, 101}, 0, 0, receipt)
		out, err := adapter.AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, sender)
		require.NoError(t, err)
		require.NotNil(t, out)
		assert.Empty(t, out.Warnings, "unbound Expected write must not emit boundExpectedSkippedWarning")
	})
}

// TestRFC2545ReadvertiseDiagnosticRaiseAndClear proves AC-8: the reactor-owned
// runtime doctor check bgp-next-hop-readvertise is registered under
// DoctorPhaseRuntime with CodeDoctorBGPNextHopReadvertise, deduplicates
// repeated warnings with the same cause, re-logs on cause change, and clears on
// recovery, session reset, and reactor stop.
//
// VALIDATES: AC-8 runtime doctor check registration, deduplication, and clearing.
// PREVENTS: silent re-advertisement failures, log spam on repeated passes with
// the same cause, or stale doctor warnings surviving recovery or session reset.
func TestRFC2545ReadvertiseDiagnosticRaiseAndClear(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	sink := &syncBuffer{}
	lg := slog.New(slog.NewTextHandler(sink, &slog.HandlerOptions{Level: slog.LevelDebug}))
	savedLogger := reactorLogger
	reactorLogger = func() *slog.Logger { return lg }
	t.Cleanup(func() { reactorLogger = savedLogger })

	// 1. Verify runtime doctor check and code registration.
	require.NotNil(t, diagnostic.Lookup(CodeDoctorBGPNextHopReadvertise), "CodeDoctorBGPNextHopReadvertise must be registered in diagnostic.Lookup")

	var foundCheck *diagnostic.DoctorCheck
	for _, check := range diagnostic.DoctorChecks() {
		if check.Name == bgpNextHopReadvertiseCheckName {
			c := check
			foundCheck = &c
			break
		}
	}
	require.NotNil(t, foundCheck, "bgp-next-hop-readvertise check must be registered")
	assert.Equal(t, diagnostic.DoctorPhaseRuntime, foundCheck.Phase)
	assert.Contains(t, foundCheck.Codes, CodeDoctorBGPNextHopReadvertise)

	r := New(&Config{LocalAS: 65000})
	settings := NewPeerSettings(netip.MustParseAddr("2001:db8:1::2"), 65000, 65001, 0x0a000001)
	peer := NewPeer(settings)
	r.mu.Lock()
	r.peers[settings.PeerKey()] = peer
	r.mu.Unlock()

	countWarnLines := func() int {
		return strings.Count(sink.String(), "code="+CodeDoctorBGPNextHopReadvertise)
	}

	// 2. First raise -> 1 active warning + 1 coded Warn log with fix.
	r.raiseReadvertiseWarning(peer, "receive store unavailable", "")
	rows := foundCheck.Check(diagnostic.DoctorCheckContext{})
	require.Len(t, rows, 1)
	assert.Equal(t, CodeDoctorBGPNextHopReadvertise, rows[0].Code)
	assert.Contains(t, rows[0].Message, "2001:db8:1::2")
	assert.Contains(t, rows[0].Message, "receive store unavailable")
	assert.NotEmpty(t, rows[0].Fix)
	assert.Equal(t, 1, countWarnLines())
	assert.Contains(t, sink.String(), "fix=")

	// 3. Repeat with same cause -> still 1 active warning and 1 Warn log.
	r.raiseReadvertiseWarning(peer, "receive store unavailable", "")
	assert.Len(t, foundCheck.Check(diagnostic.DoctorCheckContext{}), 1)
	assert.Equal(t, 1, countWarnLines(), "identical cause must not emit duplicate Warn logs")

	// 4. Cause changes -> still 1 active warning with updated message, and re-logged Warn.
	r.raiseReadvertiseWarning(peer, "applied-event barrier timed out", "")
	rows = foundCheck.Check(diagnostic.DoctorCheckContext{})
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Message, "applied-event barrier timed out")
	assert.Equal(t, 2, countWarnLines(), "changed cause must emit a new coded Warn log")

	// 5. Clear on subsequent pass success.
	r.clearReadvertiseWarning(peer)
	assert.Empty(t, foundCheck.Check(diagnostic.DoctorCheckContext{}))

	// 6. Clear on session reset (clearEncodingContexts).
	r.raiseReadvertiseWarning(peer, "refeed-local command failed", "")
	require.Len(t, foundCheck.Check(diagnostic.DoctorCheckContext{}), 1)
	peer.clearEncodingContexts()
	assert.Empty(t, foundCheck.Check(diagnostic.DoctorCheckContext{}), "session reset must clear active readvertise warning")

	// 7. Clear on reactor stop (cleanup).
	r.raiseReadvertiseWarning(peer, "refresh-selected failed", "")
	require.Len(t, foundCheck.Check(diagnostic.DoctorCheckContext{}), 1)
	r.cleanup()
	assert.Empty(t, foundCheck.Check(diagnostic.DoctorCheckContext{}), "reactor stop must clear active readvertise warning")
}
