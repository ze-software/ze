// Design: docs/architecture/bgp/structural-forwarding.md -- one client's export filter stops no neighbor's reading
// Related: aigp_readvertise.go -- invalidateAIGPReceived and forgetAIGPPeer, the two steps under test
// Related: rfc7311_aigp_readvertise_test.go -- the fixture, and the removal of a route whose replay is already queued
package reactor

import (
	"bufio"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The ways a retained AIGP route or its recipient goes away. removedNothing is
// the control: the same steps with the route left in place.
const (
	removedNothing     = "control"
	removedWithdrawn   = "withdrawal"
	removedReplaced    = "replacement"
	removedSource      = "source-disconnect"
	removedDestination = "destination-disconnect"
)

// heldExportFilter is the export filter of the fixture's destination. Once armed
// it keeps each answer until release. Safe for concurrent use.
type heldExportFilter struct {
	armed   atomic.Bool
	ask     sync.Once
	free    sync.Once
	asked   chan struct{}
	allowed chan struct{}
}

func (h *heldExportFilter) judge(string) rpc.FilterUpdateOutput {
	if h.armed.Load() {
		h.ask.Do(func() { close(h.asked) })
		<-h.allowed
	}
	return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
}

func (h *heldExportFilter) release() { h.free.Do(func() { close(h.allowed) }) }

// newHeldExportFilter gives the destination an accepting plugin filter followed by
// next-hop:self, so that Ze still adds its distance to the AIGP metric.
func newHeldExportFilter(t *testing.T, f *aigpReplayFixture) *heldExportFilter {
	t.Helper()
	h := &heldExportFilter{asked: make(chan struct{}), allowed: make(chan struct{})}
	exportLibraryAnswer(t, f.r, h.judge, f.destination)
	f.destination.settings.ExportPolicy = filteredNextHopSelfPolicy(t)
	f.destination.refreshForwardFacts()
	t.Cleanup(h.release)
	return h
}

func filteredNextHopSelfPolicy(t *testing.T) filterapi.Policy {
	t.Helper()
	reg, err := routepolicy.NewRegistry()
	require.NoError(t, err)
	members := []policychain.Member{{Name: exportLibraryFilter, Plugin: answerPlugin}, {Name: policychain.BuiltinNextHopSelf}}
	refs := []routepolicy.Ref{{Name: answerPlugin + ":" + exportLibraryFilter}, {Name: policychain.BuiltinNextHopSelf}}
	chain, err := policychain.Compile("bgp export", reg, members, routepolicy.FinalAccept, policychain.Bases{LocalPreference: 100})
	require.NoError(t, err)
	return mustPolicy(t, refs, routepolicy.FinalAccept).WithLibrary(chain)
}

// runDuringQuestion starts work, which MUST ask the held filter, and runs step
// while that question is open. It releases the filter and joins both before its
// verdict, so a step that had to wait for the filter fails and hangs nothing.
func (h *heldExportFilter) runDuringQuestion(t *testing.T, work, step func()) {
	t.Helper()
	h.armed.Store(true)
	worked := make(chan struct{})
	go func() {
		defer close(worked)
		work()
	}()
	select {
	case <-h.asked:
	case <-worked:
		t.Fatal("control: the work ended and asked the filter nothing")
	case <-time.After(5 * time.Second):
		h.release()
		<-worked
		t.Fatal("control: the filter was asked nothing")
	}
	stepped := make(chan struct{})
	go func() {
		defer close(stepped)
		step()
	}()
	waited := false
	select {
	case <-stepped:
	case <-time.After(2 * time.Second):
		waited = true
	}
	h.release()
	<-worked
	<-stepped
	require.False(t, waited, "the step waited for the export filter of another neighbor")
}

// heldForward forwards the cached UPDATE id to the fixture's destination. run
// writes err, which the test reads after runDuringQuestion joined run.
type heldForward struct {
	r   *Reactor
	sel *selector.Selector
	id  uint64
	err error
}

func (h *heldForward) run() {
	h.err = (&reactorAPIAdapter{r: h.r}).ForwardUpdate(h.sel, h.id, "aigp-forwarder", plugin.SenderOf("aigp-forwarder"))
}

func (f *aigpReplayFixture) heldForward(t *testing.T, id uint64) *heldForward {
	t.Helper()
	sel, err := selector.Parse(f.destination.Settings().Address.String())
	require.NoError(t, err)
	return &heldForward{r: f.r, sel: sel, id: id}
}

// sessionEndStep ends the session of peer through its FSM, whose leave callback
// runs Peer.leaveSession as Peer.runOnce installs it.
func sessionEndStep(t *testing.T, peer *Peer) func() {
	t.Helper()
	session := peer.currentSession()
	leave := &sessionLeave{signal: make(chan struct{})}
	session.fsm.SetCallback(func(from, to fsm.State, event fsm.Event) {
		if from == fsm.StateEstablished {
			peer.leaveSession(session, leave, from, to, event)
		}
	})
	return func() {
		if err := session.fsm.Event(fsm.EventManualStop); err != nil {
			t.Errorf("end the session: %v", err)
		}
	}
}

// receiveStep prepares the receipt of body from peer as the session's read
// goroutine makes it. The step reports to no test, so any goroutine may run it.
func (f *aigpReplayFixture) receiveStep(t *testing.T, peer *Peer, body []byte) (func(), *wireu.WireUpdate) {
	t.Helper()
	session := peer.currentSession()
	require.NotZero(t, session.sourceReceiptID(), "a source with no receipt leaves invalidateAIGPReceived early")
	update := wireu.NewWireUpdate(body, f.ctxID)
	update.SetSourceID(peer.SourceID())
	receive := session.sourceMessageCallback(f.r.messageReceiverForPeer(peer))
	return func() {
		receive(session, peer.Settings().Address, msgtype.TypeUPDATE, body, update, f.ctxID,
			rpc.DirectionReceived, BufHandle{ID: noPoolBufID, Buf: body}, nil, "", 0)
	}, update
}

// removalStep prepares one removal of the route the source announced. The UPDATE
// is nil when the removal is no UPDATE.
func (f *aigpReplayFixture) removalStep(t *testing.T, kind string) (func(), *wireu.WireUpdate) {
	t.Helper()
	switch kind {
	case removedNothing:
		return func() {}, nil
	case removedWithdrawn:
		return f.receiveStep(t, f.source, makeUpdateBody([]byte{24, 10, 20, 0}, nil, nil))
	case removedReplaced:
		return f.receiveStep(t, f.source, f.body(t, 200))
	case removedSource:
		session := f.source.currentSession()
		return func() { f.r.forgetClosedPeer(f.source, session) }, nil
	case removedDestination:
		session := f.destination.currentSession()
		return func() { f.r.forgetClosedPeer(f.destination, session) }, nil
	}
	t.Fatalf("unknown removal %q", kind)
	return nil, nil
}

// aigpRecipients answers how many recipients a metric change would reach.
func (f *aigpReplayFixture) aigpRecipients() int {
	f.r.aigp.mu.Lock()
	defer f.r.aigp.mu.Unlock()
	return len(f.r.aigp.advertised)
}

// requireNextForwarded forwards next, the UPDATE that removed the route, and
// requires that it is the last thing the destination is sent. metric is what a
// replacement carries. A removal that is no UPDATE has nothing to forward.
func (f *aigpReplayFixture) requireNextForwarded(t *testing.T, kind string, next *wireu.WireUpdate, metric uint64) {
	t.Helper()
	if next == nil {
		return
	}
	f.ids = append(f.ids, next.MessageID())
	before := len(aigpSocketBodies(t, f.conn))
	f.forward(t, next.MessageID())
	f.drain(t)
	bodies := aigpSocketBodies(t, f.conn)
	require.Len(t, bodies, before+1)
	if kind == removedReplaced {
		lastAnnounces(t, bodies, []byte{24, 10, 20, 0}, metric)
		return
	}
	last := bodies[before]
	sections, err := wire.ParseUpdateSections(last)
	require.NoError(t, err)
	require.Equal(t, []byte{24, 10, 20, 0}, sections.Withdrawn(last))
	require.Empty(t, sections.NLRI(last))
}

// TestSlowExportFilterHoldsNoOtherNeighbor keeps the answer of one client's export
// filter, and meanwhile receives an UPDATE of another neighbor, or ends its
// session.
//
// VALIDATES: neither step waits for the filter.
// PREVENTS: one slow filter of one client stopping the reading of every neighbor.
func TestSlowExportFilterHoldsNoOtherNeighbor(t *testing.T) {
	run := func(t *testing.T, step func(f *aigpReplayFixture, neighbor *Peer) func()) {
		f := newAIGPReplayFixture(t, nil)
		held := newHeldExportFilter(t, f)
		neighbor := f.addSource(t, "198.18.233.3")
		// The control: the same neighbor is received while no filter is asked.
		aigpFixtureReceive(t, f, neighbor, neighbor.currentSession(), testUpdatePayload())
		f.metric(7)
		forward := f.heldForward(t, f.receive(t, f.body(t, 100)))
		held.runDuringQuestion(t, forward.run, step(f, neighbor))
		require.NoError(t, forward.err)
		f.drain(t)
		bodies := aigpSocketBodies(t, f.conn)
		require.Len(t, bodies, 1)
		lastAnnounces(t, bodies, []byte{24, 10, 20, 0}, 107)
	}
	t.Run("an UPDATE is received", func(t *testing.T) {
		run(t, func(f *aigpReplayFixture, neighbor *Peer) func() {
			receive, update := f.receiveStep(t, neighbor, testUpdatePayload())
			t.Cleanup(func() { f.r.recentUpdates.Delete(update.MessageID()) })
			return receive
		})
	})
	t.Run("the session ends", func(t *testing.T) {
		run(t, func(f *aigpReplayFixture, neighbor *Peer) func() {
			require.Equal(t, PeerStateEstablished, neighbor.State())
			end := sessionEndStep(t, neighbor)
			return func() {
				end()
				if state := neighbor.State(); state != PeerStateConnecting {
					t.Errorf("the neighbor is %s after its session ended, want %s", state, PeerStateConnecting)
				}
			}
		})
	})
}

// TestAIGPReplayPassAfterItsSourceEndsIsSilent keeps a replay pass in the export
// filter of its first record while the sources of both records lose their
// receipts. The pass then reads the second record, whichever of the two it is.
//
// VALIDATES: a pass over a route that ended raises nothing, and a receipt missing
// for a route still retained is reported.
// PREVENTS: an event telling the operator to restart Ze because a neighbor left.
func TestAIGPReplayPassAfterItsSourceEndsIsSilent(t *testing.T) {
	for _, ended := range []bool{true, false} {
		t.Run(map[bool]string{true: "ended", false: "retained"}[ended], func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			f := newAIGPReplayFixture(t, nil)
			held := newHeldExportFilter(t, f)
			other := f.addSource(t, "198.18.233.3")
			protocol := redistevents.RegisterProtocol("aigp-readvertise-test")
			route := netip.PrefixFrom(other.Settings().Address, 32)
			t.Cleanup(func() { locrib.Default().Remove(family.IPv4Unicast, route, protocol, 0) })
			distances := func(cost uint32) {
				f.metric(cost)
				locrib.Default().Insert(family.IPv4Unicast, route, locrib.Path{Source: protocol, Metric: cost})
			}
			distances(7)
			f.forward(t, f.receive(t, f.body(t, 100)))
			second := f.body(t, 200)
			sections, err := wire.ParseUpdateSections(second)
			require.NoError(t, err)
			sections.NLRI(second)[2] = 21
			_, _, nextHop, found := attribute.AttrFind(sections.Attrs(second), attribute.AttrNextHop)
			require.True(t, found)
			copy(nextHop, other.Settings().Address.AsSlice())
			f.forward(t, aigpFixtureReceive(t, f, other, other.currentSession(), second))
			f.drain(t)
			require.Equal(t, 2, f.aigpRecipients())

			distances(11)
			held.runDuringQuestion(t, f.r.readvertiseAIGP, func() {
				for _, source := range []*Peer{f.source, other} {
					session := source.currentSession()
					if ended {
						f.r.forgetClosedPeer(source, session)
					}
					session.closeSourceReceipt()
				}
			})
			f.drain(t)
			if ended {
				require.Empty(t, raisedSubjects(codeAIGPOriginalSource))
				return
			}
			require.Len(t, raisedSubjects(codeAIGPOriginalSource), 1)
		})
	}
}

// raisedSubjects answers the peers named by the raised error events of one code.
func raisedSubjects(code string) []string {
	var subjects []string
	events := report.Errors(0)
	for i := range events {
		if events[i].Code == code {
			subjects = append(subjects, events[i].Subject)
		}
	}
	return subjects
}

// TestPathOriginLostInTheFilterIsSilent keeps the work for an ADD-PATH client in
// its export filter while the source loses its receipt, so the Path Identifier has
// no origin when the answer comes.
//
// VALIDATES: nothing is counted or reported for a source that ended, and a receipt
// missing for a source still current is.
// PREVENTS: an event telling the operator to restart Ze because a neighbor left.
func TestPathOriginLostInTheFilterIsSilent(t *testing.T) {
	for _, replay := range []bool{true, false} {
		for _, ended := range []bool{true, false} {
			name := map[bool]string{true: "replay", false: "live forward"}[replay] + "/" + map[bool]string{true: "ended", false: "current"}[ended]
			t.Run(name, func(t *testing.T) {
				report.ResetForTest()
				t.Cleanup(report.ResetForTest)
				f := newAIGPReplayFixture(t, nil)
				ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true})
				ctxID, err := bgpctx.Registry.Register(ctx)
				require.NoError(t, err)
				f.destination.sendCtx.Store(ctx)
				f.destination.sendCtxID, f.destination.session.sendCtxID = ctxID, ctxID
				held := newHeldExportFilter(t, f)
				f.metric(7)
				id := f.receive(t, f.body(t, 100))
				session := f.source.currentSession()
				work := f.heldForward(t, id).run
				end := sessionEndStep(t, f.source)
				if replay {
					f.forward(t, id)
					f.drain(t)
					require.Equal(t, 1, f.aigpRecipients())
					f.metric(11)
					work = f.r.readvertiseAIGP
					// The peer stays Established, so the record alone tells.
					end = func() { f.r.forgetClosedPeer(f.source, session) }
				}
				held.runDuringQuestion(t, work, func() {
					if ended {
						end()
					}
					session.closeSourceReceipt()
				})
				f.drain(t)
				if ended {
					require.Empty(t, raisedSubjects(codeForwardPathOrigin))
					require.Zero(t, refusedPathCount(f.destination, forwardPathOriginMissing))
					return
				}
				// The write that follows can report the source as well (noteAIGPWrite).
				require.Contains(t, raisedSubjects(codeForwardPathOrigin), f.destination.addrString)
				require.Equal(t, uint64(1), refusedPathCount(f.destination, forwardPathOriginMissing))
			})
		}
	}
}

// TestForwardOvertakenInTheFilterSparesTheClient ends the source of a forward to
// an ADD-PATH client while the export filter keeps its answer. A refresh cannot
// name the route without the source, whether the filter accepts or rejects it. The
// answer of the other forward excludes one of its two routes, whose withdrawal
// cannot be named either.
//
// VALIDATES: the forward of a refresh returns that the source ended, and the
// excluded route does not reset the client. A receipt missing for a source still
// current keeps both failures. The refresh cases prove the returned error only, not
// what the caller does with it.
// PREVENTS: a neighbor that leaves resetting the session of another neighbor.
func TestForwardOvertakenInTheFilterSparesTheClient(t *testing.T) {
	const refreshed, refused, excluded = "refresh", "refused-refresh", "excluded-route"
	for _, kind := range []string{refreshed, refused, excluded} {
		refresh := kind != excluded
		for _, ended := range []bool{true, false} {
			t.Run(kind+"/"+map[bool]string{true: "ended", false: "current"}[ended], func(t *testing.T) {
				report.ResetForTest()
				t.Cleanup(report.ResetForTest)
				f := newAIGPReplayFixture(t, nil)
				ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true})
				ctxID, err := bgpctx.Registry.Register(ctx)
				require.NoError(t, err)
				f.destination.sendCtx.Store(ctx)
				f.destination.sendCtxID, f.destination.session.sendCtxID = ctxID, ctxID
				held := newHeldExportFilter(t, f)
				kept := rfc4271ProofRelayBody([]byte{24, 10, 42, 0}, true, 10)
				exportLibraryAnswer(t, f.r, func(peer string) rpc.FilterUpdateOutput {
					answer := held.judge(peer)
					switch kind {
					case refused:
						return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
					case excluded:
						return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: kept}
					}
					return answer
				}, f.destination)
				id := f.receive(t, rfc4271ProofRelayBody([]byte{24, 10, 42, 0, 24, 10, 43, 0}, true, 10))
				update, present := f.r.recentUpdates.Get(id)
				require.True(t, present)
				source, err := originalCachedSource(update)
				require.NoError(t, err)
				if refresh {
					source.heldReceipt = 1
				}
				session, client := f.source.currentSession(), f.destination.currentSession()
				end := sessionEndStep(t, f.source)
				var got error
				held.runDuringQuestion(t, func() {
					got = (&reactorAPIAdapter{r: f.r}).forwardUpdateCore(update, id, []*Peer{f.destination}, source)
				}, func() {
					if ended {
						end()
					}
					session.closeSourceReceipt()
				})
				want, code := errForwardWithdrawn, codeForwardPathOrigin
				if !ended {
					want = errNoEstablishedPeersToForwardTo
				}
				if refresh && ended {
					want = errForwardNoSource
				}
				if !refresh {
					code = codeAtomicAggregateRetirement
				}
				require.ErrorIs(t, got, want)
				if ended {
					f.drain(t)
					require.Empty(t, raisedSubjects(code))
					require.False(t, client.tearingDown.Load(), "the client lost its session because its neighbor left")
					return
				}
				require.Contains(t, raisedSubjects(code), f.destination.addrString)
				require.Equal(t, !refresh, client.tearingDown.Load(), "control: a lost exclusion resets the client")
			})
		}
	}
}

// TestLimitedElectionAsksAgainWhenRetentionEndsInTheFilter elects for a client that
// holds nothing and may hold one path. The answer names one path, of a retained
// session, and that retention ends while the export filter judges the path.
//
// VALIDATES: the RIB is asked again, then once more without that session, and the
// client gets the next path and keeps its session.
// PREVENTS: a prefix that counts as decided while another path is there.
// Method: the test runs the rounds of the client's recovery worker.
func TestLimitedElectionAsksAgainWhenRetentionEndsInTheFilter(t *testing.T) {
	e := newLimitedElectionFixture(t, 1)
	owner := e.retained(e.kept)
	transport := newElectionFilterTransport(rpc.OnErrorReject, func(question int, _ rpc.FilterUpdateInput) error {
		if question == 1 {
			e.requireReleasable(e.kept, owner)
		}
		return nil
	})
	e.r.filterTransportSeam = transport
	e.ranked = []endedReloadSource{e.kept, e.live}
	e.owe()
	require.Equal(t, []string{"announce"}, e.decide())
	e.requireHolds(e.live)
	require.Equal(t, 2, transport.calls(), "one question for each path")
	require.Len(t, e.asked, 3, "the session is excluded once, and the rounds end")
	require.NotContains(t, e.asked[1].Keys[0].Excluded, e.kept.peer.sourceOwner)
	require.Contains(t, e.asked[2].Keys[0].Excluded, e.kept.peer.sourceOwner)
	require.False(t, e.session.tearingDown.Load(), "the client keeps its session")
}

// TestForwardOvertakenTellsAnEndFromADefect asks about a source that ended.
//
// VALIDATES: only a released receipt that no token keeps is the end of a source,
// and a session that an election found retained can lose its receipt too.
// PREVENTS: a lost origin hidden because its source happened to end.
func TestForwardOvertakenTellsAnEndFromADefect(t *testing.T) {
	source, _ := newAnnouncePeer(t, "198.18.231.1")
	update := &ReceivedUpdate{receivedPeer: source, receivedGeneration: source.forwardGeneration.Load()}
	r := &Reactor{}
	require.False(t, r.forwardOvertaken(update, forwardSourceInfo{peer: source}, errFwdPathOriginReleased), "the source is still current")
	source.state.Store(int32(PeerStateStopped))
	for _, tt := range []struct {
		name   string
		source forwardSourceInfo
		cause  error
		want   bool
	}{
		{"live", forwardSourceInfo{peer: source}, errFwdPathOriginReleased, true},
		{"retained", forwardSourceInfo{peer: source, retainedElection: true}, errFwdPathOriginReleased, true},
		{"bound", forwardSourceInfo{peer: source, bound: &boundForwardStage{}}, errFwdPathOriginReleased, false},
		{"selected", forwardSourceInfo{peer: source, selected: &selectedForwardStage{}}, errFwdPathOriginReleased, false},
		{"other cause", forwardSourceInfo{peer: source}, errPolicyRemovalEncoding, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, r.forwardOvertaken(update, tt.source, tt.cause))
		})
	}
}

// TestAIGPRemovalWhileReplayIsInPolicy removes a route after its metric replay
// passed the first check, while the replay waits for the export filter. The replay
// is therefore queued after the removal.
//
// VALIDATES: the removal does not wait, the destination's worker drops the replay,
// and the UPDATE that removed the route is sent.
// PREVENTS: a removed route advertised again with a new metric.
func TestAIGPRemovalWhileReplayIsInPolicy(t *testing.T) {
	for _, kind := range []string{removedNothing, removedWithdrawn, removedReplaced, removedSource, removedDestination} {
		t.Run(kind, func(t *testing.T) {
			f := newAIGPReplayFixture(t, nil)
			held := newHeldExportFilter(t, f)
			f.metric(7)
			f.forward(t, f.receive(t, f.body(t, 100)))
			f.drain(t)
			initial := aigpSocketBodies(t, f.conn)
			require.Len(t, initial, 1)
			lastAnnounces(t, initial, []byte{24, 10, 20, 0}, 107)
			before := f.conn.written()
			f.metric(11)
			step, next := f.removalStep(t, kind)
			held.runDuringQuestion(t, f.r.readvertiseAIGP, step)
			f.drain(t)
			if kind == removedNothing {
				bodies := aigpSocketBodies(t, f.conn)
				require.Len(t, bodies, 2)
				lastAnnounces(t, bodies, []byte{24, 10, 20, 0}, 111)
				return
			}
			require.Equal(t, before, f.conn.written(), "a replay queued after the removal reached the socket")
			f.requireNextForwarded(t, kind, next, 211)
		})
	}
}

// TestAIGPRemovalWhileForwardIsInPolicy removes a route while its first forward
// waits for the export filter, so the write that follows looks up the messages map
// of a receipt that is gone.
//
// VALIDATES: the write records no recipient, a metric change replays nothing, and
// the UPDATE that removed the route is sent after the forward.
// PREVENTS: a recipient recorded for a route that Ze no longer retains.
func TestAIGPRemovalWhileForwardIsInPolicy(t *testing.T) {
	for _, kind := range []string{removedNothing, removedWithdrawn, removedReplaced, removedSource} {
		t.Run(kind, func(t *testing.T) {
			f := newAIGPReplayFixture(t, nil)
			held := newHeldExportFilter(t, f)
			f.metric(7)
			forward := f.heldForward(t, f.receive(t, f.body(t, 100)))
			step, next := f.removalStep(t, kind)
			held.runDuringQuestion(t, forward.run, step)
			require.NoError(t, forward.err)
			f.drain(t)
			bodies := aigpSocketBodies(t, f.conn)
			require.Len(t, bodies, 1)
			lastAnnounces(t, bodies, []byte{24, 10, 20, 0}, 107)
			recipients, updates := 0, 1
			if kind == removedNothing {
				recipients, updates = 1, 2
			}
			require.Equal(t, recipients, f.aigpRecipients())
			f.metric(11)
			f.r.readvertiseAIGP()
			f.drain(t)
			require.Len(t, aigpSocketBodies(t, f.conn), updates)
			f.requireNextForwarded(t, kind, next, 211)
		})
	}
}

// aigpFlushConn runs during once, inside the first socket write. That write comes
// after noteAIGPWrite and before commitAIGPWrites. The holder of the session's
// write path owns during.
type aigpFlushConn struct {
	*recordingConn
	during func()
}

func (c *aigpFlushConn) Write(b []byte) (int, error) {
	if run := c.during; run != nil {
		c.during = nil
		run()
	}
	return c.recordingConn.Write(b)
}

// TestAIGPRemovalDuringFlushRecordsNoRecipient removes a route, or ends one of its
// two sessions, between the note of a write and its commit. Only aigpState.mu
// orders these two: no writer takes the dispatch lock.
//
// VALIDATES: a commit that follows the removal records no recipient.
// PREVENTS: an ended session's advertisement kept after forgetAIGPPeer ran.
func TestAIGPRemovalDuringFlushRecordsNoRecipient(t *testing.T) {
	for _, kind := range []string{removedNothing, removedWithdrawn, removedReplaced, removedSource, removedDestination} {
		t.Run(kind, func(t *testing.T) {
			f := newAIGPReplayFixture(t, nil)
			f.metric(7)
			id := f.receive(t, f.body(t, 100))
			remove, next := f.removalStep(t, kind)
			session := f.destination.currentSession()
			noted := 0
			conn := &aigpFlushConn{recordingConn: f.conn, during: func() {
				noted = len(session.aigpPending)
				if kind == removedDestination {
					// The leave arm runs after the FSM left Established.
					if err := session.fsm.Event(fsm.EventManualStop); err != nil {
						t.Errorf("stop the destination: %v", err)
					}
				}
				remove()
			}}
			// A worker takes the write path before s.mu (session.go, lock order).
			session.writeMu.Lock()
			session.mu.Lock()
			session.conn = conn
			session.bufWriter = bufio.NewWriterSize(conn, 4096)
			session.mu.Unlock()
			session.writeMu.Unlock()
			f.forward(t, id)
			f.waitBatch(t)
			require.Equal(t, 1, noted, "the removal must run between the note and the commit")
			recipients := 0
			if kind == removedNothing {
				recipients = 1
			}
			require.Equal(t, recipients, f.aigpRecipients())
			f.requireNextForwarded(t, kind, next, 207)
		})
	}
}
