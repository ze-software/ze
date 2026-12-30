// Design: docs/architecture/update-building.md -- a withdrawal outlives the session that sent it
// Related: ended_source_withdrawal.go -- the code under test
// Related: election_retained_test.go -- the fixture: a client whose election rounds the test runs

package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
)

const (
	// endedWithdrawalNewer is above every message ID that electionFixture gives a route.
	endedWithdrawalNewer = uint64(1) << 40
	// endedWithdrawalOlder is below every one of them.
	endedWithdrawalOlder = uint64(1)
)

// lateForward has source send body as message id, ends source's session, and then
// has a process forward the UPDATE to the client.
func (e *electionFixture) lateForward(source endedReloadSource, id uint64, body []byte) {
	e.t.Helper()
	contextID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(e.t, err)
	wire := wireu.NewWireUpdate(body, contextID)
	wire.SetMessageID(id)
	update := &ReceivedUpdate{WireUpdate: wire, SourcePeerIP: source.peer.settings.Address, ReceivedAt: time.Now()}
	fixtureForwardOrigin(e.t, update, source.peer, source.session)
	e.r.recentUpdates.Add(update)
	e.r.recentUpdates.Activate(id, 1)
	e.down(source)
	api := &reactorAPIAdapter{r: e.r}
	require.NoError(e.t, api.ForwardUpdatesDirect([]uint64{id}, []netip.AddrPort{e.dst.Settings().PeerKey()}, "", plugin.OperatorSender()))
	e.drain()
}

// electsNothing takes the process that answers elections away from every source.
func (e *electionFixture) electsNothing() {
	e.t.Helper()
	for _, source := range []endedReloadSource{e.live, e.kept, e.other} {
		source.peer.settings.Bus = testBusNone()
	}
	publishTestBusGraph(e.t, e.r)
}

// TestWithdrawalOutlivesTheSessionOfItsSource forwards an UPDATE whose source
// withdrew a route and closed its session at once.
//
// VALIDATES: the client is given the next route, or the withdrawal when no process
// answers elections. The announcements of that UPDATE are still refused.
// PREVENTS: a client left on the route of a dead neighbor. The departure of the
// source does not name the route, because the source had withdrawn it.
func TestWithdrawalOutlivesTheSessionOfItsSource(t *testing.T) {
	withdrawal := makeUpdateBody(electionNLRI(electionPrefix), nil, nil)
	t.Run("another source offers the prefix", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.ranked = []endedReloadSource{e.other}
		offset := len(e.conn.written())
		e.lateForward(e.live, endedWithdrawalNewer, withdrawal)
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
		e.lateForward(e.live, endedWithdrawalNewer, withdrawal)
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
		e.lateForward(e.live, endedWithdrawalNewer, makeUpdateBody(electionNLRI(electionPrefix),
			synthesizedNextHopAttrs(settings.Address, settings.PeerAS), electionNLRI("198.18.9.0/24")))
		announced, withdrawn := e.sentSince(offset)
		require.Empty(t, announced, "a route of an ended session is not announced")
		require.Equal(t, []string{electionPrefix}, withdrawn)
	})
}

// TestLateWithdrawalLeavesOtherRoutes forwards such an UPDATE to a client that
// holds a route the UPDATE does not withdraw.
//
// VALIDATES: a route of another source stays, and so does one that the source
// announced after the withdrawal.
// PREVENTS: a late withdrawal that removes a route which still stands.
func TestLateWithdrawalLeavesOtherRoutes(t *testing.T) {
	for name, test := range map[string]struct {
		holdsOther bool
		message    uint64
	}{
		"another source":                {holdsOther: true, message: endedWithdrawalNewer},
		"a later route of the same one": {message: endedWithdrawalOlder},
	} {
		t.Run(name, func(t *testing.T) {
			e := newElectionFixture(t)
			holder := e.live
			if test.holdsOther {
				holder = e.other
			}
			e.hold(holder, electionPrefix)
			offset := len(e.conn.written())
			e.lateForward(e.live, test.message, makeUpdateBody(electionNLRI(electionPrefix), nil, nil))
			announced, withdrawn := e.sentSince(offset)
			require.Empty(t, announced)
			require.Empty(t, withdrawn)
			require.Zero(t, e.owedCount())
			require.Same(t, holder.peer, e.holder())
		})
	}
}
