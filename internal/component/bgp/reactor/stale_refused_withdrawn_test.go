// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn
// Related: filter_atomic_stale_failure_test.go -- the next-hop normalization site, with partial removals
// Related: stale_export_change_test.go -- newStaleChangeFixture

package reactor

import (
	"net/netip"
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
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// staleRefusedReceived turns f's batch into the re-advertisement of a received
// route whose recorded attributes cannot be rebuilt, seeds the version the peer
// holds, and returns the target.
func staleRefusedReceived(t *testing.T, f *staleChangeFixture) announceTarget {
	t.Helper()
	f.a.r.peers = make(map[netip.AddrPort]*Peer)
	f.a.r.publishPeersLocked()
	f.peer.settings.LocalAS = 65000
	f.peer.settings.GlobalLocalAS = 65000
	f.peer.settings.PeerAS = 65001
	f.peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
	f.peer.refreshForwardFacts()

	srcPeer, srcSession, _ := setupReplaySourcePeer(t, f.a, "10.0.0.25", 65025, 0x0a000019)
	f.batch.Wire = attribute.NewAttributesWire(
		buildTestIPv4Attrs([]uint32{65000, 65025}, "10.0.0.1", 200, 0, false), bgpctx.APIContextID)
	f.batch.Attrs = nil
	f.batch.Replay = bgptypes.ReplayRefresh
	f.batch.SourcePolicyEpoch = 1
	f.batch.PrePolicy = wireu.PrePolicyInput{
		Rail: wireu.PrePolicyRailForward,
		ASN4: true,
		// The recorded block repeats an attribute, so no source UPDATE can be
		// rebuilt from it (buildStaleForwardSourcePayload).
		AttributesDistinct: false,
		Attributes:         buildTestIPv4Attrs([]uint32{65025}, "10.0.0.25", 55, 0, false),
	}
	f.batch.ReplaySource = bgptypes.ReplaySource{
		Peer:         srcPeer.addrString,
		Owner:        srcPeer.sourceOwner,
		ConnectionID: srcSession.connectionID,
		Message:      88,
	}
	f.batch.SentOwnerMessage = f.seedOwner(t)
	return announceTarget{peer: f.peer, session: f.peer.session, sender: plugin.OperatorSender()}
}

// TestRefusedStaleReadvertiseWithdraws re-advertises a stale route whose new
// form cannot be built, at each place that can find it out.
//
// VALIDATES: RFC 4271 Section 9.1.3: the version the peer holds, which carries
// no LLGR_STALE community, is withdrawn and leaves the Adj-RIB-Out, and the
// caller still learns that the re-advertisement failed.
// PREVENTS: the peer keeping a route as fresh after its source went stale.
func TestRefusedStaleReadvertiseWithdraws(t *testing.T) {
	nextHop := netip.MustParseAddr("10.0.0.1")
	check := func(t *testing.T, f *staleChangeFixture, before int) {
		t.Helper()
		bodies := updateBodies(t, f.conn.written()[before:])
		require.Len(t, bodies, 1, "one withdrawal")
		assert.False(t, bodyIsReachable(bodies[0]), "the held version is withdrawn")
		assert.Zero(t, f.heldRoutes(), "and leaves the Adj-RIB-Out")
	}

	t.Run("the filter's edit cannot be built", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		f.answers = map[string]rpc.FilterUpdateOutput{"stale": answerSet("med", "200")}
		f.batch.SentOwnerMessage = f.seedOwner(t)
		delete(f.a.r.attrModHandlers, uint8(attribute.AttrMED))

		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, nextHop, false, f.peer.negotiated.Load())
		require.ErrorIs(t, err, errStaleReadvertiseBuildFailed)
		require.Zero(t, sent)
		check(t, f, before)
	})

	t.Run("the announcement cannot be built", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		f.batch.SentOwnerMessage = f.seedOwner(t)
		// The attributes alone exceed the 4096-octet build buffer.
		f.batch.Wire = attribute.NewAttributesWire(append(
			buildTestIPv4Attrs([]uint32{65001}, "10.0.0.1", 200, 0, false), communitiesAttr(1100)...), bgpctx.APIContextID)
		f.batch.Attrs = nil

		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, nextHop, false, f.peer.negotiated.Load())
		require.ErrorIs(t, err, errAnnounceTooLarge)
		require.Zero(t, sent)
		check(t, f, before)
	})

	// The filters decided, and the body they left is what the writer refuses.
	for _, tc := range []struct {
		name string
		body []byte
		want error
	}{
		{name: "the decided body does not fit the peer's maximum",
			body: refusedUpdatePad(t, ownershipRailBody(family.IPv4Unicast, false, tenSlash24NLRI, 1), 1100),
			want: message.ErrAttributesTooLarge},
		{name: "the decided body does not parse", body: []byte{0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStaleChangeFixture(t, true, "med")
			f.batch.SentOwnerMessage = f.seedOwner(t)
			chain := staleChainForBatch(f.peer, &f.batch)
			target := announceTarget{peer: f.peer, session: f.peer.session,
				exportGeneration: chain.generation, checkExportGeneration: true}
			facts := announceFactsFor(f.peer, f.batch.Family, nextHop, false, f.peer.negotiated.Load())

			before := len(f.conn.written())
			sent, err := f.a.applyStaleOutcome(t.Context(), target, &f.batch, facts, message.MaxMsgLen,
				chain, staleModify, tc.body, nil, false)
			require.Error(t, err, "the caller learns that the re-advertisement failed")
			if tc.want != nil {
				require.ErrorIs(t, err, tc.want)
			}
			require.False(t, sent)
			check(t, f, before)
		})
	}

	t.Run("the received route cannot be rebuilt, with a readvertise filter", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		target := staleRefusedReceived(t, f)
		// A changed policy makes the whole chain read the recorded input.
		mustApplyHotSwappableSettings(t, f.peer, &PeerSettings{
			ExportPolicy: answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale", "passes"),
		}, exportPolicySwap)

		before := len(f.conn.written())
		sent, err := f.a.sendStaleReadvertise(t.Context(), target, &f.batch, nextHop, false, f.peer.negotiated.Load())
		require.ErrorIs(t, err, errReplayInputBlock)
		require.Zero(t, sent)
		check(t, f, before)
	})

	t.Run("the received route cannot be rebuilt, without a readvertise filter", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		target := staleRefusedReceived(t, f)

		before := len(f.conn.written())
		sent, err := f.a.sendStaleForwardWithoutOptedRail(t.Context(), target, &f.batch, nextHop, false, f.peer.negotiated.Load())
		require.ErrorIs(t, err, errReplayInputBlock)
		require.Zero(t, sent)
		check(t, f, before)
	})
}
