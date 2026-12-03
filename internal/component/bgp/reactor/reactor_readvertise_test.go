// Design: docs/architecture/update-building.md -- send-scoped sent-receipt attribution and C-7 install rule
// Related: session_write.go -- send-scoped configStatic/nextHopSelf under writeMu
// Related: session_ownership_walk.go -- Selected receipt scalar and Expected revision rule
// Related: peer_static_wire.go -- staticWireSet next-hop retention

package reactor

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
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
