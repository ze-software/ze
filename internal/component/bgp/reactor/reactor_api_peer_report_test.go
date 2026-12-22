// Design: docs/architecture/api/commands.md -- what each peer took of a named commit
// Related: reactor_api_batch.go -- the withdrawal that fills the report
// Related: reactor_api_forward.go -- the End-of-RIB that fills it

package reactor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// eachFixturePeer runs set on every established peer of adapter.
func eachFixturePeer(adapter *reactorAPIAdapter, set func(*Peer)) {
	for _, peer := range adapter.r.peers {
		if peer.session != nil {
			set(peer)
		}
	}
}

// VALIDATES: a withdrawal toward five peers states, for each, whether it was
// sent, waits for the session, was owed to nobody, does not concern the session,
// or was lost, and names the lost routes.
// PREVENTS: a peer whose socket refused the message counted as withdrawn, and a
// down peer whose queue holds the withdrawal counted as lost.
func TestWithdrawReportStatesWhatEachPeerTook(t *testing.T) {
	adapter, conns := newCommitFixture(t,
		commitPeerOption{address: "10.0.0.2", name: "up", established: true, writesLeft: 8},
		commitPeerOption{address: "10.0.0.3", name: "down"},
		commitPeerOption{address: "10.0.0.4", name: "broken", established: true},
		commitPeerOption{address: "10.0.0.5", name: "fresh", established: true, writesLeft: 8},
		commitPeerOption{address: "10.0.0.6", name: "ipv6", established: true, writesLeft: 8},
	)
	eachFixturePeer(adapter, func(peer *Peer) {
		peer.settings.GroupUpdates = true
		// RFC 4271 Section 4.3: a connection that advertised nothing is written
		// no withdrawal.
		peer.session.advertised.Store(peer.settings.Name != "fresh")
		if peer.settings.Name == "ipv6" {
			peer.negotiated.Store(&NegotiatedCapabilities{families: map[family.Family]bool{family.IPv6Unicast: true}})
		}
	})

	withdrawals := commitWithdrawals(2)
	var report bgptypes.PeerReport
	err := adapter.WithdrawNLRIBatch(t.Context(), selector.All(),
		bgptypes.NLRIBatch{Family: family.IPv4Unicast, NLRIs: withdrawals, Report: &report}, plugin.OperatorSender())
	report.Close(withdrawals, err)
	require.Len(t, report.Peers, 5, "one row for each matched peer")

	up := report.Row("10.0.0.2")
	assert.Equal(t, "up", up.Name)
	assert.Equal(t, 2, up.RoutesWithdrawn)
	assert.Equal(t, 1, up.UpdatesSent)
	assert.Empty(t, up.Reasons)
	assert.NotEmpty(t, conns[0].written())

	down := report.Row("10.0.0.3")
	assert.Equal(t, 2, down.RoutesWaiting)
	assert.Zero(t, down.RoutesLost)
	assert.Equal(t, []string{bgptypes.CommitReasonNotEstablished}, down.Reasons)
	assert.Empty(t, down.LossReasons)

	broken := report.Row("10.0.0.4")
	assert.Zero(t, broken.RoutesWithdrawn, "the message never left the buffer")
	assert.Zero(t, broken.UpdatesSent)
	assert.Equal(t, 2, broken.RoutesLost)
	assert.Equal(t, withdrawals, broken.WithdrawalsLost)
	assert.Equal(t, []string{bgptypes.CommitReasonSendFailed}, broken.LossReasons)

	fresh := report.Row("10.0.0.5")
	assert.Equal(t, 2, fresh.WithdrawalsNotOwed)
	assert.Zero(t, fresh.RoutesLost)
	assert.Empty(t, conns[3].written())

	other := report.Row("10.0.0.6")
	assert.Equal(t, []string{bgptypes.CommitReasonFamilyNotNegotiated}, other.Reasons)
	assert.Zero(t, other.RoutesLost)
}

// VALIDATES: an End-of-RIB states at each peer whether it left. A down peer gets
// it from its next initial sync, which is no loss, except a manual-eor peer,
// whose sync sends none.
// PREVENTS: an End-of-RIB nothing will ever send, reported as waiting.
func TestEORReportStatesWhatEachPeerTook(t *testing.T) {
	adapter, conns := newCommitFixture(t,
		commitPeerOption{address: "10.0.0.2", established: true, writesLeft: 8},
		commitPeerOption{address: "10.0.0.3"},
		commitPeerOption{address: "10.0.0.4", name: "manual"},
		commitPeerOption{address: "10.0.0.5", established: true},
	)
	for _, peer := range adapter.r.peers {
		peer.settings.ManualEOR = peer.settings.Name == "manual"
	}

	var report bgptypes.PeerReport
	ipv4 := family.IPv4Unicast
	require.NoError(t, adapter.AnnounceEORReport(selector.All(), uint16(ipv4.AFI), uint8(ipv4.SAFI), plugin.OperatorSender(), &report),
		"the rows state each failure")
	require.Len(t, report.Peers, 4)

	assert.Equal(t, 1, report.Row("10.0.0.2").EORSent)
	assert.Empty(t, report.Row("10.0.0.2").Reasons)
	assert.NotEmpty(t, conns[0].written())

	down := report.Row("10.0.0.3")
	assert.Equal(t, []string{bgptypes.CommitReasonNotEstablished}, down.Reasons)
	assert.Empty(t, down.EORLost)

	manual := report.Row("10.0.0.4")
	assert.Equal(t, []family.Family{ipv4}, manual.EORLost)
	assert.Equal(t, []string{bgptypes.CommitReasonNotEstablished}, manual.LossReasons)

	refused := report.Row("10.0.0.5")
	assert.Zero(t, refused.EORSent)
	assert.Equal(t, []family.Family{ipv4}, refused.EORLost)
	assert.Equal(t, []string{bgptypes.CommitReasonEORRefused}, refused.LossReasons)
}
