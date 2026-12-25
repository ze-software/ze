// Design: docs/architecture/api/architecture.md -- the send half of an attach block
// Related: send_permission.go -- filterPermittedPeers, the one guard every rail shares
// Related: send_permission_test.go -- the same guard over the six rails that
//   resolve a peer selector through getMatchingPeersSel
//
// The four rails here name their peers WITHOUT that resolver: `send bgp <sel>
// cached` matches a selector of its own inside ForwardUpdate, and
// forward-cached, relay-stored-route and `send bgp <addr> raw` address peers
// directly. They were the
// four with no permission at all until round 1 of the Review Gate, so each one
// gets a REFUSAL driven from the entry point a process reaches, beside an
// acceptance that differs only in the process name.

package reactor

import (
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	// The cache plugin's command grammar, which the daemon gets from the
	// composition root (plugin/all/all_ze_bgp.go). Without it the dispatcher has
	// the ze-bgp:cache-forward wire method and no `send bgp <sel> cached` path,
	// so the entry point this file drives would not exist in the test binary.
	// The cache package itself registers the ze-bgp:cache-forward handler the
	// grammar points at; the daemon links it through the same composition root.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/cache"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/cache/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// railGranted is attached to the destination peer with `send [ update ]`, so
	// every rail must serve it.
	railGranted = "relay"
	// railRefused is attached to nothing, so every rail must refuse it. It is a
	// real process name rather than the zero Sender: an unset sender is refused
	// one branch earlier, before any peer is read, so a test built on it would
	// never reach the attach block at all.
	railRefused = "stranger"
	// railOther is attached with a send type the rail under test does not ask
	// for, so it separates "attached" from "permitted". The raw rail needs it:
	// raw used to be gated on attachment alone, so an attached-but-unpermitted
	// process is exactly the case that changed.
	railOther = "bystander"
	// railDest is the destination peer every rail below addresses.
	railDest = "10.0.0.2"
)

// railEnv is the forward-rail fixture: an established source, an established
// destination that attaches railGranted, and a capturing forward pool. The pool
// is the destination's wire on these three rails, so "nothing was sent" is
// "nothing was dispatched".
type railEnv struct {
	api    *reactorAPIAdapter
	cache  *RecentUpdateCache
	source *Peer

	mu         sync.Mutex
	dispatched []fwdItem
	saw        chan struct{}
}

func (e *railEnv) cacheUpdate(t *testing.T, id uint64) {
	t.Helper()
	cacheReflectableUpdate(t, e.cache, id)
	update, ok := e.cache.Get(id)
	require.True(t, ok)
	fixtureForwardOrigin(t, update, e.source, e.source.currentSession())
}

// items returns a snapshot of everything the pool has dispatched.
func (e *railEnv) items() []fwdItem {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]fwdItem(nil), e.dispatched...)
}

// awaitDispatch waits for one pool dispatch, so an acceptance is judged on the
// item that arrived rather than on the absence of an error.
func (e *railEnv) awaitDispatch(t *testing.T) {
	t.Helper()
	select {
	case <-e.saw:
	case <-time.After(2 * time.Second):
		t.Fatal("the permitted process never reached the forward pool")
	}
}

// railFixture builds the two-peer topology the forward rails need. EBGP on both
// sides, so RFC 4456 reflection rules never suppress the destination and the
// only thing that can stop a forward is the permission.
func railFixture(t *testing.T) *railEnv {
	t.Helper()

	ctx := bgpctx.EncodingContextForASN4(true)
	ctxID, _ := bgpctx.Registry.Register(ctx)

	src := makeRSPeer(t, forwardSourceAddr, 65001, ctx, ctxID)
	src.recvCtxID = ctxID
	srcSession := src.testInitialSync()
	srcSession.SetSourceID(src.SourceID())
	captureRecoveryFixtureOrigin(t, src, srcSession, ctxID)
	dst := makeRSPeer(t, railDest, 65002, ctx, ctxID)
	dst.settings.LocalAddress = netip.MustParseAddr("10.0.0.254")
	dst.settings.Bus = testBusBlockForGrants(sendUpdateOnly(railGranted))

	env := &railEnv{source: src, saw: make(chan struct{}, 8)}
	pool := newFwdPool(func(_ fwdKey, items []fwdItem) {
		env.mu.Lock()
		env.dispatched = append(env.dispatched, items...)
		env.mu.Unlock()
		for i := range items {
			if items[i].done != nil {
				items[i].done()
			}
			env.saw <- struct{}{}
		}
	}, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	t.Cleanup(pool.Stop)

	env.cache = newRecentUpdateCache(100)
	t.Cleanup(env.cache.Stop)

	r := &Reactor{
		config:          &Config{LocalAS: 65000},
		attrModHandlers: attrModHandlersWithDefaults(),
		recentUpdates:   env.cache,
		clock:           clock.RealClock{},
		peers: map[netip.AddrPort]*Peer{
			src.Settings().PeerKey(): src,
			dst.Settings().PeerKey(): dst,
		},
		fwdPool: pool,
	}
	src.reactor = r
	dst.reactor = r
	publishTestBusGraph(t, r)
	dst.refreshForwardFacts()
	env.api = &reactorAPIAdapter{r: r}
	return env
}

// railServer wires a real plugin server over one reactor adapter, which is how
// the daemon builds it (reactor.go, StartWithContext), and returns a command
// context carrying the given sender.
func railServer(t *testing.T, api *reactorAPIAdapter, sender plugin.Sender) *pluginserver.CommandContext {
	t.Helper()
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, api)
	require.NoError(t, err)
	return &pluginserver.CommandContext{Server: srv, Sender: sender}
}

// TestCacheForwardEntryPointRefusesAnUnattachedProcess drives `request cache
// forward` through the registered command, not through ForwardUpdate.
//
// The entry point is what makes this evidence. Round 1 found four rails
// unguarded because their tests called the reactor method while the traffic
// arrived through a registered command, and a test that skips the dispatch chain
// cannot see a handler that drops ctx.Sender on the way.
//
// VALIDATES: AC-9 and AC-10 on the `ze-bgp:cache-forward` rail -- a process the
// destination does not attach is refused, and the UPDATE reaches no wire.
// PREVENTS: any connected process forwarding a cached UPDATE into a peer that
// never attached it, which is route injection under another command's name.
func TestCacheForwardEntryPointRefusesAnUnattachedProcess(t *testing.T) {
	resetSendPermissionReports(t)
	env := railFixture(t)

	const refusedID, grantedID = uint64(41), uint64(42)
	env.cacheUpdate(t, refusedID)
	env.cacheUpdate(t, grantedID)

	refusedParticipant := plugin.EndpointPath(railRefused)
	grantedParticipant := plugin.EndpointPath(railGranted)
	beforeRefused := pluginserver.BusSendRefusedCount(refusedParticipant, testBusMsgUpdate)
	beforeGranted := pluginserver.BusSendRefusedCount(grantedParticipant, testBusMsgUpdate)

	refused := railServer(t, env.api, plugin.SenderOf(keytest.Default(railRefused)))
	resp, err := refused.Server.Dispatcher().Dispatch(refused, "send bgp "+railDest+" cached 41")
	require.ErrorIs(t, err, errSendNotPermitted, "the destination attaches no such process")
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, railRefused, "the refusal must name the process")
	assert.Empty(t, env.items(), "a refused forward must put nothing on the destination's wire")
	assert.Equal(t, beforeRefused+1, pluginserver.BusSendRefusedCount(refusedParticipant, testBusMsgUpdate),
		"the refused cache forward must increment ze_bus_send_refused_total")
	require.Len(t, busRefusalEvents(refusedParticipant), 1,
		"the refused cache forward must raise CodeDoctorPluginRequestRefused on the report bus")

	// The same command, the same destination, the same cached UPDATE: only the
	// process name differs, so what is measured is the attach block and nothing
	// else.
	granted := railServer(t, env.api, plugin.SenderOf(keytest.Default(railGranted)))
	resp, err = granted.Server.Dispatcher().Dispatch(granted, "send bgp "+railDest+" cached 42")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	env.awaitDispatch(t)
	require.Len(t, env.items(), 1, "the attached process must be served")
	assert.Equal(t, beforeGranted, pluginserver.BusSendRefusedCount(grantedParticipant, testBusMsgUpdate),
		"the permitted cache forward must record no refusal")
}

// TestCacheForwardRefusalNamesTheAttachBlock holds what an unattached process
// reads when it forwards a cached UPDATE, through the registered command.
//
// GOAL: the refusal names the actual fault, a process the destination does not
// permit, why, and the attach statement that permits it, never "requires a
// selector" or a bare sentinel.
// METHOD: dispatch `send bgp <destination> cached 41` from a process no peer
// attaches and require the whole message, on the error and on the answer.
//
// VALIDATES: AC-13 of spec-operator-errors-name-the-fix (journal
// earlier-guard-hides-the-better-error, 2026-09-05 row).
// PREVENTS: a refusal that leaves the process author guessing which config
// grants the send.
func TestCacheForwardRefusalNamesTheAttachBlock(t *testing.T) {
	resetSendPermissionReports(t)
	env := railFixture(t)
	env.cacheUpdate(t, 41)

	refused := railServer(t, env.api, plugin.SenderOf(keytest.Default(railRefused)))
	resp, err := refused.Server.Dispatcher().Dispatch(refused, "send bgp "+railDest+" cached 41")
	require.ErrorIs(t, err, errSendNotPermitted)

	const want = "process stranger may not send update messages to selector 10.0.0.2\n" +
		"a peer takes a message from a process only when the compiled bus filter permits the endpoint" +
		" to send that message type to the peer: send refused: no peer this selector names attaches" +
		" this process with the required send permission: selector 10.0.0.2, process stranger, send type update\n" +
		"fix: permit bgp:update from /bus/endpoint/stranger in the peer's bus receive filter or the endpoint's bus send filter"
	assert.Equal(t, want, err.Error())
	require.NotNil(t, resp)
	assert.Equal(t, "forward failed: "+want, resp.Error)
	assert.Empty(t, env.items(), "a refused forward must put nothing on the destination's wire")
	require.Len(t, busRefusalEvents(plugin.EndpointPath(railRefused)), 1,
		"the refused cache forward must raise CodeDoctorPluginRequestRefused on the report bus")
}

// TestPeerRawEntryPointNeedsTheRawSendWord drives `send bgp <addr> raw` through the
// registered command.
//
// Raw is gated on `send [ raw ]`, the word the owner added to the send
// vocabulary on 2026-08-30. Until then it was gated on ATTACHMENT alone, and
// this test pinned that: a process attached with `send [ update ]` reached the
// socket. The ruling overturned the rule, so the case it used to accept is the
// sharp negative here.
//
// VALIDATES: the raw rail refuses a process the peer does not attach AND a
// process attached with another send type, and the bytes reach no socket in
// either case.
// PREVENTS: a connected process writing a BGP message of its own choosing, a
// forged NOTIFICATION included, into a session that granted it routes only.
func TestPeerRawEntryPointNeedsTheRawSendWord(t *testing.T) {
	resetSendPermissionReports(t)

	peer, conn := newAttachedPeer(t, railDest, sendUpdateOnly(railOther), sendRawOnly(railGranted))
	api := newSendPermissionReactor(t, peer)

	refusedParticipant := plugin.EndpointPath(railRefused)
	otherParticipant := plugin.EndpointPath(railOther)
	grantedParticipant := plugin.EndpointPath(railGranted)
	beforeRefused := pluginserver.BusSendRefusedCount(refusedParticipant, testBusMsgRaw)
	beforeOther := pluginserver.BusSendRefusedCount(otherParticipant, testBusMsgRaw)
	beforeGranted := pluginserver.BusSendRefusedCount(grantedParticipant, testBusMsgRaw)

	refused := railServer(t, api, plugin.SenderOf(keytest.Default(railRefused)))
	resp, err := refused.Server.Dispatcher().Dispatch(refused, "send bgp "+railDest+" raw hex DEADBEEF type update")
	require.ErrorIs(t, err, errSendNotPermitted)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Empty(t, conn.written(), "a refused raw injection must put nothing on the peer's socket")
	assert.Equal(t, beforeRefused+1, pluginserver.BusSendRefusedCount(refusedParticipant, testBusMsgRaw),
		"an unattached raw refusal must increment ze_bus_send_refused_total under bgp:raw")
	require.Len(t, busRefusalEvents(refusedParticipant), 1)

	updateOnly := railServer(t, api, plugin.SenderOf(keytest.Default(railOther)))
	resp, err = updateOnly.Server.Dispatcher().Dispatch(updateOnly, "send bgp "+railDest+" raw hex DEADBEEF type update")
	require.ErrorIs(t, err, errSendNotPermitted,
		"`send [ update ]` permits routes ze builds, never a message the process builds itself")
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Empty(t, conn.written(), "an attached process without `send [ raw ]` must reach no socket")
	assert.Equal(t, beforeOther+1, pluginserver.BusSendRefusedCount(otherParticipant, testBusMsgRaw),
		"an update-only raw refusal must increment ze_bus_send_refused_total under bgp:raw")
	require.Len(t, busRefusalEvents(otherParticipant), 1)

	granted := railServer(t, api, plugin.SenderOf(keytest.Default(railGranted)))
	resp, err = granted.Server.Dispatcher().Dispatch(granted, "send bgp "+railDest+" raw hex DEADBEEF type update")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	assert.NotEmpty(t, conn.written(), "the process the peer grants `send [ raw ]` must reach the socket")
	assert.Equal(t, beforeGranted, pluginserver.BusSendRefusedCount(grantedParticipant, testBusMsgRaw),
		"the permitted raw injection must record no refusal")
}

// TestForwardCachedRailRefusesAnUnattachedProcess is the forward-cached rail,
// the route server's per-flush fast path.
//
// The plugin server's own entry point for it is Server.forwardCached
// (plugin/server/dispatch_cached.go), which cannot be called from this package:
// the plugin server imports the reactor, so the dependency runs one way only.
// What that entry point owes is the process NAME, and
// TestCachedRailsNameTheProcessAsTheSender pins it there. What this test owes is
// the answer the guard gives that name, and it is driven with the ProcessSender
// the entry point builds.
//
// VALIDATES: a destination that does not attach the process is refused, the
// whole batch fails, and nothing is dispatched.
// PREVENTS: a cache consumer flushing UPDATEs into any peer address it can name.
func TestForwardCachedRailRefusesAnUnattachedProcess(t *testing.T) {
	resetSendPermissionReports(t)
	env := railFixture(t)

	const refusedID, grantedID = uint64(51), uint64(52)
	env.cacheUpdate(t, refusedID)
	env.cacheUpdate(t, grantedID)
	dst := []netip.AddrPort{netip.AddrPortFrom(netip.MustParseAddr(railDest), 0)}

	refusedParticipant := plugin.EndpointPath(railRefused)
	grantedParticipant := plugin.EndpointPath(railGranted)
	beforeRefused := pluginserver.BusSendRefusedCount(refusedParticipant, testBusMsgUpdate)
	beforeGranted := pluginserver.BusSendRefusedCount(grantedParticipant, testBusMsgUpdate)

	err := env.api.ForwardUpdatesDirect([]uint64{refusedID}, dst, railRefused, plugin.SenderOf(keytest.Default(railRefused)))
	require.ErrorIs(t, err, errSendNotPermitted)
	assert.Contains(t, err.Error(), railRefused, "the refusal must name the process")
	assert.Empty(t, env.items(), "a refused batch must put nothing on the destination's wire")
	assert.Equal(t, beforeRefused+1, pluginserver.BusSendRefusedCount(refusedParticipant, testBusMsgUpdate))
	require.Len(t, busRefusalEvents(refusedParticipant), 1)

	require.NoError(t, env.api.ForwardUpdatesDirect([]uint64{grantedID}, dst, railGranted, plugin.SenderOf(keytest.Default(railGranted))))
	env.awaitDispatch(t)
	require.Len(t, env.items(), 1, "the attached process must be served")
	assert.Equal(t, beforeGranted, pluginserver.BusSendRefusedCount(grantedParticipant, testBusMsgUpdate))
}

// TestRelayStoredRouteRailRefusesAnUnattachedProcess is the relay rail, which a
// plugin uses to replay its stored routes into a peer that has just come up.
//
// Its plugin-server entry point is Server.opRelayStoredRoute, unreachable from
// here for the reason TestForwardCachedRailRefusesAnUnattachedProcess states,
// and pinned there by TestCachedRailsNameTheProcessAsTheSender.
//
// VALIDATES: a destination that does not attach the process is refused, and so
// is one that attaches it without `send [ update ]` (receive only, the binding
// bgp-adj-rib-in holds beside a route server, or `send [ raw ]` only); no
// stored route reaches the forward pool.
// PREVENTS: a plugin replaying routes it supplies into a peer that never
// attached it -- the destination and the route bytes both come from the caller
// on this rail. It also prevents a receive-only store from relaying a peer-up
// replay or a revalidated path on the strength of being attached at all, which
// is why the replay owner relays instead (docs/architecture/api/architecture.md).
func TestRelayStoredRouteRailRefusesAnUnattachedProcess(t *testing.T) {
	resetSendPermissionReports(t)
	env := railFixture(t)

	const receiveOnly, rawOnly = "adj-rib-in", "raw-builder"
	dst := netip.MustParseAddr(railDest)
	for key, peer := range env.api.r.peers {
		if key.Addr() == dst {
			peer.settings.Bus = testBusBlockForGrants(
				sendUpdateOnly(railGranted),
				testPeerEndpointGrant{Name: receiveOnly, ReceiveAll: true},
				sendRawOnly(rawOnly),
			)
		}
	}
	publishTestBusGraph(t, env.api.r)

	route := storedIPv4Route(forwardSourceAddr)
	route.SourceOwner = env.source.sourceOwner
	route.SourceReceipt = env.source.currentSession().sourceReceiptID()
	route.SourceConnectionID = env.source.currentSession().connectionID
	route.SourcePolicyEpoch = env.source.sourcePolicyEpoch.Load()
	routes := []rpc.StoredRoute{route}
	for _, process := range []string{railRefused, receiveOnly, rawOnly} {
		participant := plugin.EndpointPath(process)
		before := pluginserver.BusSendRefusedCount(participant, testBusMsgUpdate)
		err := env.api.RelayStoredRoute(dst, routes, plugin.SenderOf(keytest.Default(process)))
		require.ErrorIs(t, err, errSendNotPermitted, "process %s", process)
		assert.Contains(t, err.Error(), process, "the refusal must name the process")
		assert.Equal(t, before+1, pluginserver.BusSendRefusedCount(participant, testBusMsgUpdate), "process %s", process)
		require.Len(t, busRefusalEvents(participant), 1, "process %s", process)
	}
	assert.Empty(t, env.items(), "a refused relay must put nothing on the destination's wire")

	grantedParticipant := plugin.EndpointPath(railGranted)
	beforeGranted := pluginserver.BusSendRefusedCount(grantedParticipant, testBusMsgUpdate)
	require.NoError(t, env.api.RelayStoredRoute(dst, routes, plugin.SenderOf(keytest.Default(railGranted))))
	env.awaitDispatch(t)
	require.Len(t, env.items(), 1, "the attached process must be served")
	assert.Equal(t, beforeGranted, pluginserver.BusSendRefusedCount(grantedParticipant, testBusMsgUpdate))
}

// TestRailsRefuseACommandWithNoSender pins the branch these four rails take
// BEFORE any peer is read, which no test above can reach: every case there names
// a real process, because an unset sender is refused one branch earlier
// (railRefused).
//
// It is driven at the reactor rather than at a registered command, because the
// state it describes is a dispatch path that failed to name its sender: every
// entry point in the tree names one, so the command grammar cannot produce it.
// What is pinned is the answer the rails owe when a future one forgets.
//
// VALIDATES: cache forward, forward-cached, relay-stored-route and raw each
// refuse the zero plugin.Sender with errSendNoSender, report it under the
// bounded "unset" participant label in ze_bus_send_refused_total and
// CodeDoctorPluginRequestRefused on the report bus, and dispatch nothing.
// PREVENTS: the branch being dropped and the rails falling through to the attach
// filter, which answers errSendNotPermitted -- a defect in the dispatch path
// reported to an operator as their config mistake, on the rail where raw bytes
// reach a socket. cmd/raw's mock carries its own copy of this rule
// (plugins/cmd/raw/mock_reactor_test.go, SendRawMessage), and a mirror whose
// original is gone goes on passing alone.
func TestRailsRefuseACommandWithNoSender(t *testing.T) {
	resetSendPermissionReports(t)
	reg := wireBusRefusalRegistry(t)
	beforeUnsetUpdate := pluginserver.BusSendRefusedCount(testUnsetSender, testBusMsgUpdate)
	beforeUnsetRaw := pluginserver.BusSendRefusedCount(testUnsetSender, testBusMsgRaw)
	env := railFixture(t)

	const cachedID = uint64(61)
	cacheReflectableUpdate(t, env.cache, cachedID)
	addr := netip.MustParseAddr(railDest)

	var nobody plugin.Sender // the zero value: nobody said who is sending

	err := env.api.ForwardUpdate(selector.All(), cachedID, "", nobody)
	require.ErrorIs(t, err, errSendNoSender, "a cache forward from nobody must be refused")
	assert.Contains(t, err.Error(), "CommandContext.Sender",
		"the refusal must name the field the dispatch path failed to set")

	require.ErrorIs(t,
		env.api.ForwardUpdatesDirect([]uint64{cachedID}, []netip.AddrPort{netip.AddrPortFrom(addr, 0)}, "", nobody),
		errSendNoSender, "a forward-cached batch from nobody must be refused")
	require.ErrorIs(t,
		env.api.RelayStoredRoute(addr, []rpc.StoredRoute{storedIPv4Route(forwardSourceAddr)}, nobody),
		errSendNoSender, "a stored-route relay from nobody must be refused")
	require.ErrorIs(t,
		env.api.SendRawMessage(addr, 2, []byte{0x00, 0x00, 0x00, 0x00}, nobody),
		errSendNoSender, "a raw injection from nobody must be refused")

	assert.Empty(t, env.items(), "a command nobody claimed must reach no destination")

	// Reported, not only refused. The series is keyed on the bounded "unset"
	// participant label and the bus message name.
	require.NotNil(t, reg.vec)
	require.Contains(t, reg.vec.counters, testUnsetSender+"|"+testBusMsgUpdate)
	assert.Equal(t, 3, reg.vec.counters[testUnsetSender+"|"+testBusMsgUpdate].n,
		"the three UPDATE rails must move the Prometheus unset|bgp:update series once each")
	require.Contains(t, reg.vec.counters, testUnsetSender+"|"+testBusMsgRaw)
	assert.Equal(t, 1, reg.vec.counters[testUnsetSender+"|"+testBusMsgRaw].n,
		"raw is refused under its own Prometheus unset|bgp:raw series")
	assert.Equal(t, beforeUnsetUpdate+3, pluginserver.BusSendRefusedCount(testUnsetSender, testBusMsgUpdate),
		"the three UPDATE rails must move the unset/bgp:update series once each")
	assert.Equal(t, beforeUnsetRaw+1, pluginserver.BusSendRefusedCount(testUnsetSender, testBusMsgRaw),
		"raw is refused under its own bgp:raw message, which no send list can grant")

	events := busRefusalEvents(testUnsetSender)
	require.Len(t, events, 4, "all four no-sender rail refusals must raise CodeDoctorPluginRequestRefused on the report bus")
	for _, ev := range events {
		assert.Equal(t, reportSourceBGPReactor, ev.Source)
		assert.Equal(t, diagnostic.CodeDoctorPluginRequestRefused, ev.Code)
		assert.Equal(t, testUnsetSender, ev.Subject)
		assert.Contains(t, ev.Fix, "CommandContext.Sender")
	}
}
