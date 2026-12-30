// Design: docs/architecture/update-building.md -- a withdrawal outlives the session that sent it
// Related: ended_source_withdrawal.go -- the code under test
// Related: ended_source_withdrawal_test.go -- the plain cases, on the batch rail
// Related: relay_bound_writer_test.go -- the fixture of the bound rail

package reactor

import (
	"context"
	"encoding/binary"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// endedClientLimit is the limit of one client in the test that keeps a client's
	// writer busy for all of it. It leaves the other client ample time.
	endedClientLimit = 2 * time.Second
	endedClient      = "192.0.2.81"
	endedOtherPrefix = "198.18.9.0/24"
)

// receive has source's session, which is up, receive body as message id.
func (e *electionFixture) receive(source endedReloadSource, id uint64, body []byte) *ReceivedUpdate {
	e.t.Helper()
	contextID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(e.t, err)
	wire := wireu.NewWireUpdate(body, contextID)
	wire.SetMessageID(id)
	update := &ReceivedUpdate{WireUpdate: wire, SourcePeerIP: source.peer.settings.Address, ReceivedAt: time.Now()}
	fixtureForwardOrigin(e.t, update, source.peer, source.session)
	e.r.recentUpdates.Add(update)
	e.r.recentUpdates.Activate(id, 1)
	return update
}

func (e *electionFixture) announcement(source endedReloadSource, prefix string) []byte {
	settings := source.peer.settings
	return makeUpdateBody(nil, synthesizedNextHopAttrs(settings.Address, settings.PeerAS), electionNLRI(prefix))
}

// forward has a process forward message id to client on the batch rail.
func (e *electionFixture) forward(id uint64, client *Peer) {
	e.t.Helper()
	api := &reactorAPIAdapter{r: e.r}
	require.NoError(e.t, api.ForwardUpdatesDirect([]uint64{id}, []netip.AddrPort{client.settings.PeerKey()}, "", plugin.OperatorSender()))
}

func (e *electionFixture) drain() {
	e.t.Helper()
	require.NoError(e.t, e.r.fwdPool.Barrier(e.context()))
}

// client adds a second client of the reactor.
func (e *electionFixture) client(addPath bool) (*Peer, *recordingConn) {
	e.t.Helper()
	peer, conn := newGroupUpdatesPeer(e.t, endedClient, "absent")
	acceptingPolicies(e.t, peer.settings)
	peer.settings.LocalAddress = netip.MustParseAddr("192.0.2.254")
	peer.settings.Bus = e.dst.settings.Bus.Clone()
	encoding := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: addPath})
	contextID, err := bgpctx.Registry.Register(encoding)
	require.NoError(e.t, err)
	peer.sendCtx.Store(encoding)
	peer.sendCtxID = contextID
	session := peer.currentSession()
	session.setSendCtxID(contextID)
	session.initialReplay.Store(72)
	peer.establishedSession.Store(session)
	peer.reactor = e.r
	e.r.mu.Lock()
	e.r.peers[peer.settings.PeerKey()] = peer
	e.r.mu.Unlock()
	publishTestBusGraph(e.t, e.r)
	peer.refreshForwardFacts()
	e.r.fwdPool.registerOutgoingPool(fwdKeyForSettings(peer.settings), 4096)
	return peer, conn
}

// endLate ends the session of live either before its message endedWithdrawalNewer is
// forwarded to client, or while the forward waits in client's queue behind a busy
// writer.
func (e *electionFixture) endLate(queued bool, client *Peer) {
	e.t.Helper()
	if !queued {
		e.down(e.live)
		e.forward(endedWithdrawalNewer, client)
		e.drain()
		return
	}
	session := client.currentSession()
	session.writeMu.Lock()
	e.forward(endedWithdrawalNewer, client)
	e.down(e.live)
	session.writeMu.Unlock()
	e.drain()
}

func endedRailName(queued bool) string {
	if queued {
		return "in the queue"
	}
	return "before the forward"
}

func (e *electionFixture) withdrawnSince(conn *recordingConn, offset int) []string {
	e.t.Helper()
	var withdrawn []string
	for _, body := range updateBodies(e.t, conn.written()[offset:]) {
		for _, prefix := range updateBodyWithdrawnPrefixes(e.t, body) {
			withdrawn = append(withdrawn, prefix.String())
		}
	}
	return withdrawn
}

// TestQueuedWithdrawalOutlivesTheSessionOfItsSource ends the source of a forward
// that waits in the client's queue.
//
// VALIDATES: the client loses the routes that the UPDATE withdraws, or is given the
// next route. The announcements of that UPDATE are refused.
// PREVENTS: the worker dropping the whole item, which leaves the client on the
// route of a dead neighbor with no log line and no later correction.
func TestQueuedWithdrawalOutlivesTheSessionOfItsSource(t *testing.T) {
	withdrawal := makeUpdateBody(electionNLRI(electionPrefix), nil, nil)
	t.Run("another source offers the prefix", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.ranked = []endedReloadSource{e.other}
		offset := len(e.conn.written())
		e.receive(e.live, endedWithdrawalNewer, withdrawal)
		e.endLate(true, e.dst)
		require.Equal(t, 1, e.owedCount(), "the prefix is owed to an election")
		e.rounds()
		announced, withdrawn := e.sentSince(offset)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.other.peer, e.holder())
	})
	t.Run("no process answers elections", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.electsNothing()
		offset := len(e.conn.written())
		e.receive(e.live, endedWithdrawalNewer, withdrawal)
		e.endLate(true, e.dst)
		announced, withdrawn := e.sentSince(offset)
		require.Empty(t, announced)
		require.Equal(t, []string{electionPrefix}, withdrawn)
		require.Nil(t, e.holder())
		require.False(t, e.session.tearingDown.Load())
	})
	t.Run("the UPDATE announces another route", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.electsNothing()
		offset := len(e.conn.written())
		settings := e.live.peer.settings
		e.receive(e.live, endedWithdrawalNewer, makeUpdateBody(electionNLRI(electionPrefix),
			synthesizedNextHopAttrs(settings.Address, settings.PeerAS), electionNLRI(endedOtherPrefix)))
		e.endLate(true, e.dst)
		announced, withdrawn := e.sentSince(offset)
		require.Empty(t, announced, "a route of an ended session is not announced")
		require.Equal(t, []string{electionPrefix}, withdrawn)
	})
}

// TestSourceEndsWhileItsWithdrawalIsWritten ends the source after the client's
// worker checked it, and before the writer reads the client's table.
//
// VALIDATES: the withdrawal still reaches the client, and so does the route of
// another source that waits behind it.
// PREVENTS: one refused item ending the batch, with every later forward in it lost.
func TestSourceEndsWhileItsWithdrawalIsWritten(t *testing.T) {
	e := newElectionFixture(t)
	e.hold(e.live, electionPrefix)
	e.electsNothing()
	offset := len(e.conn.written())
	e.receive(e.live, endedWithdrawalNewer, makeUpdateBody(electionNLRI(electionPrefix), nil, nil))
	e.receive(e.other, endedWithdrawalNewer+1, e.announcement(e.other, endedOtherPrefix))

	var once sync.Once
	e.session.writeMu.Lock()
	e.session.egressFinalAccepts = func(filterapi.ExportKind) bool {
		once.Do(func() { e.down(e.live) })
		return true
	}
	e.forward(endedWithdrawalNewer, e.dst)
	e.forward(endedWithdrawalNewer+1, e.dst)
	e.session.writeMu.Unlock()
	e.drain()

	announced, withdrawn := e.sentSince(offset)
	require.Equal(t, []string{electionPrefix}, withdrawn)
	require.Equal(t, []string{endedOtherPrefix}, announced)
	require.False(t, e.session.tearingDown.Load())
}

// TestSourceEndsDuringADirectWrite ends the source while the route server's fast path
// writes its withdrawal itself, without the client's worker.
//
// VALIDATES: the client is sent the withdrawal and keeps its session.
// PREVENTS: a fast path that consumes the refused item, which leaves the client on
// the route of a dead neighbor.
func TestSourceEndsDuringADirectWrite(t *testing.T) {
	e := newElectionFixture(t)
	e.hold(e.live, electionPrefix)
	e.electsNothing()
	offset := len(e.conn.written())
	update := e.receive(e.live, endedWithdrawalNewer, makeUpdateBody(electionNLRI(electionPrefix), nil, nil))
	item := fwdItem{peer: e.dst, session: e.session, authority: adjOutForwarded,
		receivedPeer: update.receivedPeer, receivedGeneration: update.receivedGeneration,
		sourceMessageID: update.sourceMessageID(), sourcePolicyEpoch: e.live.peer.sourcePolicyEpoch.Load(),
		sourceReceipt: e.live.session.sourceReceiptID(), rawBodies: [][]byte{update.WireUpdate.Payload()}}
	var once sync.Once
	e.session.writeMu.Lock()
	e.session.egressFinalAccepts = func(filterapi.ExportKind) bool {
		once.Do(func() { e.down(e.live) })
		return true
	}
	e.session.writeMu.Unlock()

	handled, delivered, written := tryDirectWriteNoFlush(&item)
	require.True(t, handled)
	require.False(t, delivered, "the UPDATE itself was refused")
	require.Same(t, e.session, written, "the caller flushes this session")
	e.session.holdWrites()
	require.NoError(t, e.session.flushWrites())
	e.session.releaseWrites()

	require.Equal(t, []string{electionPrefix}, e.withdrawnSince(e.conn, offset))
	require.False(t, e.session.tearingDown.Load())
}

// TestLateWithdrawalOfARemovedSourceIsElected removes the source from the
// configuration before its last withdrawal is written.
//
// VALIDATES: the prefix is owed to the election, which offers the next route.
// PREVENTS: a bare withdrawal, because the delivery graph no longer names the source,
// which takes the prefix from a client although another source offers it.
func TestLateWithdrawalOfARemovedSourceIsElected(t *testing.T) {
	e := newElectionFixture(t)
	e.hold(e.live, electionPrefix)
	e.ranked = []endedReloadSource{e.other}
	offset := len(e.conn.written())
	e.receive(e.live, endedWithdrawalNewer, makeUpdateBody(electionNLRI(electionPrefix), nil, nil))
	e.live.peer.settings.Bus = testBusNone()
	publishTestBusGraph(t, e.r)
	e.down(e.live)
	e.live.peer.stopping.Store(true)
	e.forward(endedWithdrawalNewer, e.dst)
	e.drain()
	require.Equal(t, 1, e.owedCount())
	e.rounds()
	announced, withdrawn := e.sentSince(offset)
	require.Equal(t, []string{electionPrefix}, announced)
	require.Empty(t, withdrawn)
}

// TestLateWithdrawalReadsEachForm sends the withdrawal in the forms a neighbor can
// use, to the kinds of client Ze has, on the direct path and through the queue.
//
// VALIDATES: a withdrawal in MP_UNREACH_NLRI counts. An ADD-PATH client is sent the
// Path Identifier of the path that the source withdrew, and keeps the other one. A
// prefix that the UPDATE also announces is not withdrawn (RFC 4271 Section 4.3).
// PREVENTS: a dead path left at an ADD-PATH client, or another source's path removed.
func TestLateWithdrawalReadsEachForm(t *testing.T) {
	for _, queued := range []bool{false, true} {
		t.Run("MP_UNREACH_NLRI/"+endedRailName(queued), func(t *testing.T) {
			e := newElectionFixture(t)
			e.hold(e.live, electionPrefix)
			e.electsNothing()
			offset := len(e.conn.written())
			e.receive(e.live, endedWithdrawalNewer, makeUpdateBody(nil,
				mpUnreachAttrs(family.IPv4Unicast, electionNLRI(electionPrefix)), nil))
			e.endLate(queued, e.dst)
			announced, withdrawn := e.sentSince(offset)
			require.Empty(t, announced)
			require.Equal(t, []string{electionPrefix}, withdrawn)
			require.Nil(t, e.holder())
		})
		t.Run("the same UPDATE announces the prefix/"+endedRailName(queued), func(t *testing.T) {
			e := newElectionFixture(t)
			e.hold(e.live, electionPrefix)
			e.electsNothing()
			offset := len(e.conn.written())
			settings := e.live.peer.settings
			e.receive(e.live, endedWithdrawalNewer, makeUpdateBody(electionNLRI(electionPrefix),
				synthesizedNextHopAttrs(settings.Address, settings.PeerAS), electionNLRI(electionPrefix)))
			e.endLate(queued, e.dst)
			announced, withdrawn := e.sentSince(offset)
			require.Empty(t, announced)
			require.Empty(t, withdrawn, "the source still offers the prefix, and its departure names it")
			require.Same(t, e.live.peer, e.holder())
		})
		t.Run("ADD-PATH client/"+endedRailName(queued), func(t *testing.T) {
			e := newElectionFixture(t)
			client, conn := e.client(true)
			for i, source := range []endedReloadSource{e.live, e.other} {
				id := uint64(10 + i)
				e.receive(source, id, e.announcement(source, electionPrefix))
				e.forward(id, client)
			}
			e.drain()
			sent := make(map[*Peer]uint32)
			client.adjOut.mu.Lock()
			for key, entry := range client.adjOut.routes {
				sent[entry.owner.source] = key.path.received
			}
			client.adjOut.mu.Unlock()
			require.Len(t, sent, 2, "the client holds a path of each source")

			offset := len(conn.written())
			e.receive(e.live, endedWithdrawalNewer, makeUpdateBody(electionNLRI(electionPrefix), nil, nil))
			e.endLate(queued, client)
			bodies := updateBodies(t, conn.written()[offset:])
			require.Len(t, bodies, 1)
			framed := binary.BigEndian.AppendUint32(nil, sent[e.live.peer])
			framed = append(framed, electionNLRI(electionPrefix)...)
			require.Equal(t, makeUpdateBody(framed, nil, nil), bodies[0])
			client.adjOut.mu.Lock()
			defer client.adjOut.mu.Unlock()
			require.Len(t, client.adjOut.routes, 1)
			for _, entry := range client.adjOut.routes {
				require.Same(t, e.other.peer, entry.owner.source)
			}
		})
	}
}

// TestLateWithdrawalLeavesTheRouteOfANewerSession forwards the withdrawal of an
// ended session once its source is back and has announced the prefix again.
//
// VALIDATES: the route of the newer session stays.
// PREVENTS: an old withdrawal that removes a route which stands.
// Method: the fixture gives the new route a lower message ID than the withdrawal,
// so the generation of the session alone tells the two apart.
func TestLateWithdrawalLeavesTheRouteOfANewerSession(t *testing.T) {
	e := newElectionFixture(t)
	e.receive(e.live, endedWithdrawalNewer, makeUpdateBody(electionNLRI(electionPrefix), nil, nil))
	e.hold(e.returned(e.live), electionPrefix)
	offset := len(e.conn.written())
	e.forward(endedWithdrawalNewer, e.dst)
	e.drain()
	announced, withdrawn := e.sentSince(offset)
	require.Empty(t, announced)
	require.Empty(t, withdrawn)
	require.Zero(t, e.owedCount())
	require.Same(t, e.live.peer, e.holder())
}

// slowAndOther gives the fixture's client and a second one the route of e.live, and
// takes away the process that answers elections. It returns the second client.
func (e *electionFixture) slowAndOther() (*Peer, *recordingConn) {
	e.t.Helper()
	client, conn := e.client(false)
	e.hold(e.live, electionPrefix)
	e.receive(e.live, 10, e.announcement(e.live, electionPrefix))
	e.forward(10, client)
	e.drain()
	require.Len(e.t, updateBodies(e.t, conn.written()), 1)
	e.electsNothing()
	return client, conn
}

// TestSlowClientDelaysNoLateWithdrawal keeps the writer of the first client busy
// while a withdrawal of an ended source is forwarded to both clients.
//
// VALIDATES: the forward returns, and the second client is sent the withdrawal, while
// the first client's writer is still busy. The first client is sent it afterwards.
// PREVENTS: a caller that waits for each client in turn. A route server that runs as
// a process of its own loses its connection to Ze when such a request takes too long.
func TestSlowClientDelaysNoLateWithdrawal(t *testing.T) {
	e := newElectionFixture(t)
	client, conn := e.slowAndOther()
	update := e.receive(e.live, endedWithdrawalNewer, makeUpdateBody(electionNLRI(electionPrefix), nil, nil))
	e.down(e.live)
	offset, slowOffset := len(conn.written()), len(e.conn.written())

	e.session.writeMu.Lock()
	complete, err := withdrawAfterSourceEnd(update, []*Peer{e.dst, client})
	otherErr := e.r.fwdPool.barrierPeerForKey(e.context(), fwdKeyForSettings(client.settings))
	other := e.withdrawnSince(conn, offset)
	e.session.writeMu.Unlock()

	require.NoError(t, err)
	require.True(t, complete)
	require.NoError(t, otherErr)
	require.Equal(t, []string{electionPrefix}, other)
	e.drain()
	require.Equal(t, []string{electionPrefix}, e.withdrawnSince(e.conn, slowOffset))
	require.False(t, e.session.tearingDown.Load())
	require.False(t, client.currentSession().tearingDown.Load())
}

// TestSlowClientCostsNoOtherClientItsSession keeps the writer of the first client
// busy for the whole limit, while the routes that a stopped process retained are
// taken back.
//
// VALIDATES: the first client's session is closed, and the second client is sent the
// withdrawal and keeps its session.
// PREVENTS: one limit shared by all clients, which a slow one uses up.
func TestSlowClientCostsNoOtherClientItsSession(t *testing.T) {
	e := newElectionFixture(t)
	client, conn := e.slowAndOther()
	e.down(e.live)
	offset := len(conn.written())

	e.session.writeMu.Lock()
	err := retireRetainedSources(endedClientLimit, []*Peer{e.dst, client}, map[uint64]struct{}{e.live.session.sourceReceiptID(): {}})
	e.session.writeMu.Unlock()

	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.True(t, e.session.tearingDown.Load(), "the slow client would keep the route")
	require.False(t, client.currentSession().tearingDown.Load())
	require.Equal(t, []string{electionPrefix}, e.withdrawnSince(conn, offset))
}

// TestSelectorForwardAfterSourceEnd sends the withdrawal through the forward that
// names its clients with a selector (`send bgp <selector> cached <id>`).
//
// VALIDATES: a source that ends after the forward checked it loses no withdrawal,
// and a process that no client permits is refused as it is for a live source.
// PREVENTS: a client left on a dead route, and success answered for a refused send.
func TestSelectorForwardAfterSourceEnd(t *testing.T) {
	withdrawal := makeUpdateBody(electionNLRI(electionPrefix), nil, nil)
	t.Run("the source ends during the forward", func(t *testing.T) {
		resetSendPermissionReports(t)
		e := newElectionFixture(t)
		client, _ := e.client(false)
		e.hold(e.live, electionPrefix)
		e.dst.settings.Bus = testBusBlockForGrants(sendUpdateOnly(railGranted))
		client.settings.Bus = testBusNone()
		publishTestBusGraph(t, e.r)
		e.receive(e.live, endedWithdrawalNewer, withdrawal)

		// The refusal of client is counted after the check of the source. From there
		// the forward has only to wait for the dispatch lock.
		participant := plugin.EndpointPath(railGranted)
		refusals := plugindispatch.BusSendRefusedCount(participant, testBusMsgUpdate)
		result := make(chan error, 1)
		e.r.aigp.dispatch.Lock()
		go func() {
			api := &reactorAPIAdapter{r: e.r}
			result <- api.ForwardUpdate(selector.All(), endedWithdrawalNewer, "", plugin.SenderOf(railGranted))
		}()
		lowEventually(t, func() bool {
			return plugindispatch.BusSendRefusedCount(participant, testBusMsgUpdate) > refusals
		}, "the forward passed the check of its source")
		e.down(e.live)
		e.r.aigp.dispatch.Unlock()
		require.NoError(t, <-result, "the UPDATE only withdraws, so nothing of it was refused")
		e.drain()
		require.Equal(t, 1, e.owedCount(), "the prefix is owed to an election")
	})
	t.Run("no client permits the process", func(t *testing.T) {
		resetSendPermissionReports(t)
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.receive(e.live, endedWithdrawalNewer, withdrawal)
		e.down(e.live)
		api := &reactorAPIAdapter{r: e.r}
		err := api.ForwardUpdate(selector.Addr(e.dst.settings.Address), endedWithdrawalNewer, "", plugin.SenderOf(railRefused))
		require.ErrorIs(t, err, errSendNotPermitted)
		e.drain()
		require.Zero(t, e.owedCount())
		require.Same(t, e.live.peer, e.holder())
	})
}

// boundWithdrawal gives the client the fixture's route, and then has the source
// withdraw it in a cached UPDATE. It returns the targets of its forward.
func boundWithdrawal(t *testing.T, f *boundRelayWireFixture) []rpc.ForwardTarget {
	t.Helper()
	// The fixture's own pool refuses every item, because its tests expect none.
	client := f.target.peer
	key := fwdKeyForSettings(client.settings)
	pool := newFwdPool(fwdBatchHandler, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	t.Cleanup(pool.Stop)
	pool.registerOutgoingPool(key, 4096)
	f.target.api.r.fwdPool = pool
	require.NoError(t, f.relay(t, f.route))
	require.Len(t, updateBodies(t, f.target.conn.written()), 1)
	wire := wireu.NewWireUpdate(makeUpdateBody([]byte{24, 198, 18, 7}, nil, nil), f.session.recvCtxID)
	wire.SetMessageID(endedWithdrawalNewer)
	update := &ReceivedUpdate{WireUpdate: wire, SourcePeerIP: f.source.settings.Address, ReceivedAt: time.Now()}
	fixtureForwardOrigin(t, update, f.source, f.session)
	cache := f.target.api.r.recentUpdates
	cache.Add(update)
	cache.Activate(endedWithdrawalNewer, 1)
	return []rpc.ForwardTarget{{Destination: client.settings.PeerKey().String(), DestinationOwner: client.sourceOwner,
		DestinationSession: client.currentSession().initialReplay.Load()}}
}

// TestBoundWithdrawalOutlivesTheSessionOfItsSource forwards the withdrawal on the
// rail that bgp-rs and bgp-rr use, which joins its writes.
//
// VALIDATES: the client is sent the withdrawal, whether the source ended before the
// forward or while the client's writer had it.
// PREVENTS: a client left on a dead route.
func TestBoundWithdrawalOutlivesTheSessionOfItsSource(t *testing.T) {
	forward := func(t *testing.T, f *boundRelayWireFixture, targets []rpc.ForwardTarget) {
		t.Helper()
		require.NoError(t, f.target.api.ForwardUpdatesBound(t.Context(), []uint64{endedWithdrawalNewer}, targets, "",
			f.target.owner.Sender(), f.target.owner))
		require.NoError(t, f.target.api.r.fwdPool.Barrier(t.Context()))
		bodies := updateBodies(t, f.target.conn.written())
		require.Len(t, bodies, 2)
		require.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.18.7.0/24")}, updateBodyWithdrawnPrefixes(t, bodies[1]))
		require.False(t, f.target.peer.currentSession().tearingDown.Load())
	}
	t.Run("before the forward", func(t *testing.T) {
		f := newBoundRelayWireFixture(t, false)
		targets := boundWithdrawal(t, f)
		f.source.state.Store(int32(PeerStateStopped))
		forward(t, f, targets)
	})
	t.Run("during the write", func(t *testing.T) {
		f := newBoundRelayWireFixture(t, false)
		targets := boundWithdrawal(t, f)
		session := f.target.peer.currentSession()
		var once sync.Once
		session.writeMu.Lock()
		accepts := session.egressFinalAccepts
		session.egressFinalAccepts = func(kind filterapi.ExportKind) bool {
			once.Do(func() { f.source.state.Store(int32(PeerStateStopped)) })
			return accepts(kind)
		}
		session.writeMu.Unlock()
		forward(t, f, targets)
	})
}
