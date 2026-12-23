// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3, a route excluded from an Adj-RIB-Out
// RFC: standards/rfc/short/rfc8654.md -- Section 4, an UPDATE too big for the neighbor
// Related: rfc8654_refused_update_withdrawn_test.go -- the same on the live forward rails
// Related: replay_transition_test.go -- setupReplayTestPeer and the sent-event capture

package reactor

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/rib"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// A second version of a route that a peer limited to 4,096 octets cannot be
// sent. With refusedAtBuild communities the attributes overflow the 4,096-octet
// build buffer. With refusedAtSend they fit it, and the message does not fit:
// 4,064 octets of COMMUNITIES, 20 of ORIGIN, AS_PATH and NEXT_HOP, 23 of header
// and length fields, then the NLRI.
const (
	refusedAtBuild = 1100
	refusedAtSend  = 1015
)

var refusedStages = []struct {
	name        string
	communities int
}{
	{name: "build", communities: refusedAtBuild},
	{name: "send", communities: refusedAtSend},
}

// refusedOriginBatch is a command that announces items with count communities.
func refusedOriginBatch(count int, items ...nlri.NLRI) bgptypes.NLRIBatch {
	batch := singleRouteBatch(family.IPv4Unicast, items[0], "192.0.2.1")
	batch.NLRIs = items
	for i := range count {
		batch.Attrs.AddCommunityValue(uint32(i)) //nolint:gosec // bounded by the constants above
	}
	return batch
}

// refusedReplayPeer is setupReplayTestPeer with an accepting export policy. The
// session is external, and RFC 8212 Section 3 keeps every route from an external
// peer that has no export policy, so without one no route of the test is sent.
func refusedReplayPeer(t *testing.T, addPath bool) (*Peer, *reactorAPIAdapter) {
	t.Helper()
	peer, api := setupReplayTestPeer(t, addPath, family.IPv4Unicast)
	peer.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	peer.refreshForwardFacts()
	return peer, api
}

func refusedHeldRoutes(peer *Peer) int {
	peer.adjOut.mu.Lock()
	defer peer.adjOut.mu.Unlock()
	return len(peer.adjOut.routes)
}

// requireBareWithdrawal fails unless body withdraws field, in wire form, and
// carries nothing else.
func requireBareWithdrawal(t *testing.T, field, body []byte) {
	t.Helper()
	want := append([]byte{0, byte(len(field))}, field...)
	require.Equal(t, append(want, 0, 0), body, "one withdrawal, of that route alone")
}

// TestRefusedCommandWithdrawsHeldVersion announces a route by command, then a
// version of it that does not fit.
//
// VALIDATES: on the direct rail the peer receives one withdrawal of the route it
// holds, under its own Path Identifier with ADD-PATH, the command still fails, a
// repeat of the command writes nothing, a route never announced is not
// withdrawn, and the next command is sent.
// PREVENTS: the peer keeping the version the operator replaced.
func TestRefusedCommandWithdrawsHeldVersion(t *testing.T) {
	for _, stage := range refusedStages {
		for _, addPath := range []bool{false, true} {
			name := stage.name
			if addPath {
				name += "/add-path"
			}
			t.Run(name, func(t *testing.T) {
				peer, api := refusedReplayPeer(t, addPath)
				sent := captureReplaySentEvents(peer.currentSession())
				announce := func(batch bgptypes.NLRIBatch) error {
					return api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender())
				}
				held := ipv4PrefixNLRI(t, "192.0.2.0/24", 7, addPath)
				other := ipv4PrefixNLRI(t, "198.51.100.0/24", 7, addPath)
				require.NoError(t, announce(refusedOriginBatch(0, held)))
				require.NoError(t, announce(refusedOriginBatch(0, other)))
				if addPath {
					require.NoError(t, announce(refusedOriginBatch(0, ipv4PrefixNLRI(t, "192.0.2.0/24", 8, true))))
				}
				before, routes := len(*sent), refusedHeldRoutes(peer)

				require.Error(t, announce(refusedOriginBatch(stage.communities, held)), "the caller is told")
				require.Len(t, *sent, before+1, "one message answers the refused version")
				field := []byte{24, 192, 0, 2}
				if addPath {
					field = []byte{0, 0, 0, 7, 24, 192, 0, 2}
				}
				requireBareWithdrawal(t, field, (*sent)[before].body)
				require.Equal(t, routes-1, refusedHeldRoutes(peer), "only the refused route leaves the Adj-RIB-Out")

				require.Error(t, announce(refusedOriginBatch(stage.communities, held)))
				require.Error(t, announce(refusedOriginBatch(stage.communities, ipv4PrefixNLRI(t, "203.0.113.0/24", 7, addPath))))
				require.Len(t, *sent, before+1, "a route the peer does not hold is not withdrawn")

				require.NoError(t, announce(refusedOriginBatch(0, held)))
				require.Len(t, *sent, before+2, "a version that fits is announced again")
			})
		}
	}
}

// TestRefusedCommandSparesOtherOwners refuses a command for a prefix the peer
// holds from a received route.
//
// VALIDATES: a route another owner put in the slot stays, and nothing is written.
// PREVENTS: an oversize command taking down a route it never replaced.
func TestRefusedCommandSparesOtherOwners(t *testing.T) {
	for _, stage := range refusedStages {
		t.Run(stage.name, func(t *testing.T) {
			peer, api := refusedReplayPeer(t, false)
			session := peer.currentSession()
			sent := captureReplaySentEvents(session)

			source := NewPeer(NewPeerSettings(netip.MustParseAddr("10.0.0.1"), 65001, 65003, 0x0a000001))
			source.reactor = api.r
			source.state.Store(int32(PeerStateEstablished))
			source.forwardGeneration.Store(1)
			source.sourcePolicyEpoch.Store(1)
			attrs := attribute.NewBuilder().SetOrigin(uint8(attribute.OriginIGP)).SetASPath([]uint32{65003}).
				SetNextHopAddr(netip.MustParseAddr("10.0.0.1")).Build()
			owner := fwdItem{
				peer: peer, session: session, authority: adjOutForwarded,
				receivedPeer: source, receivedGeneration: 1, sourcePolicyEpoch: 1,
			}
			require.NoError(t, session.sendUpdateCounted(t.Context(),
				&message.Update{PathAttributes: attrs, NLRI: []byte{24, 192, 0, 2}}, nil,
				bgptypes.ReplayNone, &owner, (*Session).writeUpdatePreFiltered))
			require.Len(t, *sent, 1, "setup: the received route is sent")
			require.Equal(t, 1, refusedHeldRoutes(peer))

			err := api.AnnounceNLRIBatch(t.Context(), selector.All(),
				refusedOriginBatch(stage.communities, ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)), plugin.OperatorSender())
			require.Error(t, err)
			require.Len(t, *sent, 1, "nothing is written")
			require.Equal(t, 1, refusedHeldRoutes(peer), "the received route stays")
		})
	}
}

// TestRefusedSplitUnitWithdrawsTheUnsentRoutes sends a command of two prefixes
// whose attributes leave room for a /8 and not for a /32.
//
// VALIDATES: the message that fits is sent and its route stays, and only the
// route of the message that does not fit is withdrawn.
// PREVENTS: a withdrawal of a route the same command had just announced.
func TestRefusedSplitUnitWithdrawsTheUnsentRoutes(t *testing.T) {
	peer, api := refusedReplayPeer(t, false)
	sent := captureReplaySentEvents(peer.currentSession())
	short := ipv4PrefixNLRI(t, "10.0.0.0/8", 0, false)
	long := ipv4PrefixNLRI(t, "192.0.2.1/32", 0, false)
	require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), refusedOriginBatch(0, short, long), plugin.OperatorSender()))
	before := len(*sent)

	// 4,044 octets of COMMUNITIES, 7 of MULTI_EXIT_DISC and 20 of the mandatory
	// attributes leave 2 octets of NLRI in a 4,096-octet message.
	second := refusedOriginBatch(1010, short, long)
	second.Attrs.SetMED(5)
	require.Error(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), second, plugin.OperatorSender()))

	require.Len(t, *sent, before+2, "one announcement and one withdrawal")
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, updatePrefixes(t, (*sent)[before].body, false))
	requireBareWithdrawal(t, []byte{32, 192, 0, 2, 1}, (*sent)[before+1].body)
	require.Equal(t, 1, refusedHeldRoutes(peer), "the route that was sent stays")
}

// TestRefusedQueuedRouteWithdrawsHeldVersion queues a version that fits, one of
// the same route that does not, and a third route, and lets each drain send them.
//
// VALIDATES: both queue drains withdraw the first version and reach the route
// behind the refused one.
// PREVENTS: a route queued while the session synchronizes leaving its older
// version with the peer.
func TestRefusedQueuedRouteWithdrawsHeldVersion(t *testing.T) {
	route := func(prefix string, count int) *rib.Route {
		var attrs []attribute.Attribute
		if count > 0 {
			attrs = append(attrs, bigCommunities(count))
		}
		return rib.NewRouteWithASPath(ipv4PrefixNLRI(t, prefix, 0, false), netip.MustParseAddr("192.0.2.1"), attrs, nil)
	}
	for _, stage := range refusedStages {
		for _, drain := range []string{"main", "final"} {
			t.Run(stage.name+"/"+drain, func(t *testing.T) {
				peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
				negotiateForwardTestFamilies(peer, family.IPv4Unicast)
				queue := []peerOp{
					{Type: PeerOpAnnounce, NextHopPolicy: bgptypes.NextHopExplicit, Route: route("10.40.0.0/24", 0), Batch: 1},
					{Type: PeerOpAnnounce, NextHopPolicy: bgptypes.NextHopExplicit, Route: route("10.40.0.0/24", stage.communities), Batch: 2},
					{Type: PeerOpAnnounce, NextHopPolicy: bgptypes.NextHopExplicit, Route: route("10.40.1.0/24", 0), Batch: 3},
				}
				if drain == "final" {
					peer.runInitialSyncNow()
					conn.reset()
					peer.testInitialSync().sendingInitialRoutes.Store(1)
				}
				peer.mu.Lock()
				peer.opQueue = append(peer.opQueue, queue...)
				peer.mu.Unlock()
				if drain == "final" {
					require.False(t, peer.drainAndCloseQueueGate(peer.testInitialSync(), peer.addrString, message.MaxMsgLen))
				} else {
					peer.runInitialSyncNow()
				}

				stream := conn.written()
				first, second := netip.MustParsePrefix("10.40.0.0/24"), netip.MustParsePrefix("10.40.1.0/24")
				require.Equal(t, []netip.Prefix{first, second}, wirePrefixes(t, stream, false), "the refused version is not sent, the route behind it is")
				require.Equal(t, []netip.Prefix{first}, wirePrefixes(t, stream, true), "the version the peer holds is withdrawn once")
				require.Equal(t, 1, refusedHeldRoutes(peer))
			})
		}
	}
}

// TestRefusedWorkerItemWithdrawsHeldVersion hands the forward worker an
// originated item that does not fit, then one that does, in one batch.
//
// VALIDATES: the worker withdraws the version the peer holds, in either form of
// item, and writes the next item.
// PREVENTS: a retired or queued origination leaving its older version behind.
func TestRefusedWorkerItemWithdrawsHeldVersion(t *testing.T) {
	for _, form := range []string{"body", "update"} {
		t.Run(form, func(t *testing.T) {
			peer, conn, _ := ownershipWriterPeer(t)
			session := peer.currentSession()
			key := fwdKey{peerAddr: peer.Settings().PeerKey()}
			route := []byte{24, 10, 0, 1}
			item := func(attrs, nlris []byte) fwdItem {
				it := fwdItem{peer: peer, session: session, originated: true}
				if form == "body" {
					it.rawBodies = [][]byte{makeUpdateBody(nil, attrs, nlris)}
				} else {
					it.updates = []*message.Update{{PathAttributes: attrs, NLRI: nlris}}
				}
				return it
			}
			fwdBatchHandler(key, []fwdItem{item(forwardDeliveryTestAttrs, route)})
			require.Len(t, updateBodies(t, conn.written()), 1, "setup: the peer holds version 1")
			conn.reset()

			large := append(append([]byte{}, forwardDeliveryTestAttrs...), communitiesAttr(refusedAtBuild)...)
			fwdBatchHandler(key, []fwdItem{item(large, route), item(forwardDeliveryTestAttrs, []byte{24, 10, 0, 2})})

			bodies := updateBodies(t, conn.written())
			require.Len(t, bodies, 2, "one withdrawal, then the next item")
			requireBareWithdrawal(t, route, bodies[0])
			require.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.0.2.0/24")}, updatePrefixes(t, bodies[1], false))
			require.Equal(t, 1, refusedHeldRoutes(peer))
		})
	}
}

// TestRefusedStaticReplacementWithdrawsHeldVersion reloads a configured route
// with communities that do not fit.
//
// VALIDATES: the running session withdraws the configured version it had sent,
// sends the other changed route, and no longer counts the refused one as held.
// PREVENTS: a reload that reports the new route and leaves the old one in place.
func TestRefusedStaticReplacementWithdrawsHeldVersion(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	negotiateForwardTestFamilies(peer, family.IPv4Unicast)
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("10.0.0.0/24", "10.9.9.9")}
	peer.runInitialSyncNow()
	conn.reset()

	next := *peer.settings
	large := staticRouteAt("10.0.0.0/24", "10.9.9.9")
	large.Communities = make([]uint32, refusedAtBuild)
	for i := range large.Communities {
		large.Communities[i] = uint32(i) //nolint:gosec // bounded by the constant
	}
	next.StaticRoutes = []StaticRoute{large, staticRouteAt("10.0.2.0/24", "10.9.9.9")}
	mustApplyHotSwappableSettings(t, peer, &next, hotSwappableSettings)

	stream := conn.written()
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")}, wirePrefixes(t, stream, true))
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.0.2.0/24")}, wirePrefixes(t, stream, false))
	require.Len(t, peer.staticWire.routes, 1, "the refused route is not recorded as held")
}

// TestRefusedCommandEndsTheRecordedVersion refuses the replacement of a route a
// bus participant announced directly.
//
// VALIDATES: the record of the first version is removed and the refused one gets
// none, so no later refresh, session or choice between participants sends either.
// PREVENTS: the withdrawn version coming back at the next route refresh.
func TestRefusedCommandEndsTheRecordedVersion(t *testing.T) {
	api, peer, _ := newDirectOriginPeerFixture(t, "script-a")
	peer.session.adjOut = &peer.adjOut
	owner, _ := originOwnerFixture(t, "script-a")
	announce := func(prefix string, count int) error {
		batch := participantBatch(prefix, "192.0.2.10", owner)
		if count > 0 {
			input := selectedOriginBuildInput()
			attrs := append(append([]byte{}, input.attributes...), communitiesAttr(count)...)
			batch.Wire = attribute.NewAttributesWire(attrs, input.attributeContext)
		}
		return api.AnnounceNLRIBatch(t.Context(), selector.ParseDefault(peer.addrString), batch, owner.Sender())
	}
	recorded := func() []*directOriginContribution {
		api.r.directOrigins.mu.Lock()
		defer api.r.directOrigins.mu.Unlock()
		var all []*directOriginContribution
		for _, list := range api.r.directOrigins.entries {
			all = append(all, list...)
		}
		return all
	}
	require.NoError(t, announce("198.18.7.0/24", 0))
	require.Len(t, recorded(), 1)

	require.Error(t, announce("198.18.7.0/24", refusedAtBuild))
	require.Empty(t, recorded(), "neither version is left to send again")

	require.Error(t, announce("198.18.8.0/24", refusedAtBuild))
	require.Empty(t, recorded(), "a route that was never sent is not recorded")
}

// replayHeldRoute refreshes batch, a route the peer holds, as transaction tx: the
// offer, its commit and the acknowledgment that ends it. A slot stays unresolved
// until the commit is acknowledged, and the next transaction waits for that.
func replayHeldRoute(t *testing.T, api *reactorAPIAdapter, sender plugin.Sender, tx uint64, batch *bgptypes.NLRIBatch) (offered, committed *rpc.ReplayResult) {
	t.Helper()
	replay := *batch
	replay.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: tx, ConfiguredKey: true}
	offer, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), replay, sender)
	require.NoError(t, err, "a refused route is not an error of the refresh")
	require.Equal(t, rpc.ReplayPhasePrepared, offer.ReplayResult.Phase)
	commit, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionCommit, TxID: tx, Cut: offer.ReplayResult.Cut, HasCut: true,
			Digest: offer.ReplayResult.Digest, Candidate: offer.ReplayResult.Candidate,
		},
	}, sender)
	require.NoError(t, err)
	_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionAck, TxID: tx},
	}, sender)
	require.NoError(t, err)
	return offer.ReplayResult, commit.ReplayResult
}

// TestRefusedTransactionalRefreshWithdrawsAndGoesOn replays a held route whose
// attributes no longer fit, as a transaction, then the next route.
//
// VALIDATES: RFC 7313 Section 4: "After the speaker completes the
// re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR
// message." The offer of the refused route is a denied plan, not an error; its
// commit withdraws the held version, and the next route is offered and
// committed, so the refresh can complete.
// PREVENTS: one route that does not fit ending the refresh with no End-of-RIB.
func TestRefusedTransactionalRefreshWithdrawsAndGoesOn(t *testing.T) {
	for _, stage := range refusedStages {
		t.Run(stage.name, func(t *testing.T) {
			peer, api := refusedReplayPeer(t, false)
			sent := captureReplaySentEvents(peer.currentSession())
			held := ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)
			next := ipv4PrefixNLRI(t, "198.51.100.0/24", 0, false)
			receipts := make([]uint64, 0, 2)
			for _, route := range []nlri.NLRI{held, next} {
				require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), refusedOriginBatch(0, route), plugin.OperatorSender()))
				require.Len(t, *sent, len(receipts)+1, "setup: the route is sent")
				receipts = append(receipts, (*sent)[len(*sent)-1].msgID)
			}
			sender := boundOperatorSender(t, peer)

			refused := refusedOriginBatch(stage.communities, held)
			refused.SentOwnerMessage = receipts[0]
			offered, _ := replayHeldRoute(t, api, sender, 1, &refused)
			require.True(t, offered.Denied, "the plan is denied")
			require.Len(t, *sent, 3)
			requireBareWithdrawal(t, []byte{24, 192, 0, 2}, (*sent)[2].body)
			require.Equal(t, 1, refusedHeldRoutes(peer))

			other := refusedOriginBatch(0, next)
			other.SentOwnerMessage = receipts[1]
			offered, _ = replayHeldRoute(t, api, sender, 2, &other)
			require.False(t, offered.Denied)
			require.Len(t, *sent, 4, "the next route is replayed")
			require.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}, updatePrefixes(t, (*sent)[3].body, false))
		})
	}
}

// TestRefusedTransactionalRestoreWritesNothing offers a route the peer does not
// hold, with attributes that do not fit. A refresh withdrew the route before, and
// the offer carries the denial receipt of that refresh, as every restore does. A
// restore of a configured key also needs the configured route to stand
// (verifyReplaySourceLive).
//
// VALIDATES: the restore is denied, no message is written and no error stops the
// caller.
// PREVENTS: a withdrawal of a route the peer does not hold.
func TestRefusedTransactionalRestoreWritesNothing(t *testing.T) {
	for _, stage := range refusedStages {
		t.Run(stage.name, func(t *testing.T) {
			peer, api := refusedReplayPeer(t, false)
			peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("192.0.2.0/24", "192.0.2.1")}
			peer.configuredRecipeEpoch.Store(1)
			sent := captureReplaySentEvents(peer.currentSession())
			route := ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)
			require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), refusedOriginBatch(0, route), plugin.OperatorSender()))
			require.Len(t, *sent, 1, "setup: the peer holds the route")
			sender := boundOperatorSender(t, peer)
			refused := refusedOriginBatch(stage.communities, route)
			refused.SentOwnerMessage = (*sent)[0].msgID
			_, denial := replayHeldRoute(t, api, sender, 1, &refused)
			require.NotEmpty(t, denial.DenialReceipt, "setup: the refresh was denied")
			require.Len(t, *sent, 2, "setup: the refresh withdrew the route")
			require.Zero(t, refusedHeldRoutes(peer), "setup: the peer holds no route")

			restore := refusedOriginBatch(stage.communities, route)
			restore.ReplayControl = bgptypes.ReplayControl{
				Action: bgptypes.ReplayActionOffer, TxID: 2, ConfiguredKey: true,
				Cut: denial.Cut, HasCut: true, DenialReceipt: denial.DenialReceipt,
			}
			offered, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), restore, sender)
			require.NoError(t, err)
			require.NotNil(t, offered.ReplayResult)
			require.True(t, offered.ReplayResult.Denied)
			require.Empty(t, offered.ReplayResult.Candidate)
			require.Len(t, *sent, 2, "the restore writes nothing")
		})
	}
}

// TestRefusedStaleRouteIsAHardError reads how the announce rail classifies the
// refusal of a stale route, alone and beside a stopped batch.
//
// VALIDATES: the caller is told of the refusal, not that the peer declined the
// family.
// PREVENTS: a stale refusal reported as a family that was not negotiated.
func TestRefusedStaleRouteIsAHardError(t *testing.T) {
	// A cause that is no hard error of its own: only the refusal makes it one.
	cause := errors.New("a cause of this test")
	refused := &staleRouteRefused{cause: cause}
	require.False(t, isHardAnnounceError(cause))
	assert.True(t, isHardAnnounceError(refused))
	assert.True(t, isHardAnnounceError(errors.Join(refused, errors.New("another"))))
	assert.False(t, isHardAnnounceError(ErrNotConnected))
}

// TestStaleBatchRefusalsStaySmall re-advertises a hundred stale routes, one per
// UPDATE. The filter's edit of all but the last does not build, and the session
// ends at the last.
//
// VALIDATES: the caller gets the first refusal, a count of the others and the
// error that stopped the batch, in one short error.
// PREVENTS: an error that grows with the batch.
func TestStaleBatchRefusalsStaySmall(t *testing.T) {
	const routes = 100
	f := newStaleChangeFixture(t, true, "med")
	f.peer.settings.GroupUpdates = false
	f.batch.NLRIs = nil
	for i := range routes {
		route, err := nlri.NewWireNLRI(family.IPv4Unicast, []byte{24, 10, 60, byte(i)}, false)
		require.NoError(t, err)
		f.batch.NLRIs = append(f.batch.NLRIs, route)
	}
	f.batch.SentOwnerMessage = f.seedOwner(t)

	code := uint8(attribute.AttrMED)
	handler := f.a.r.attrModHandlers[code]
	delete(f.a.r.attrModHandlers, code)
	asked := 0
	f.respond = func(rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
		asked++
		if asked == routes {
			f.a.r.attrModHandlers[code] = handler
			s := f.peer.session
			s.writeMu.Lock()
			s.mu.Lock()
			s.conn = nil
			s.mu.Unlock()
			s.writeMu.Unlock()
		}
		return answerSet("med", "200"), true
	}

	sent, err := f.readvertise(t)
	require.Zero(t, sent)
	require.Equal(t, routes, asked, "each route is judged once")
	require.ErrorIs(t, err, errStaleReadvertiseBuildFailed)
	require.ErrorIs(t, err, ErrNotConnected)
	require.True(t, staleUnitRefused(err))
	require.ErrorContains(t, err, "98 more refused")
	require.Less(t, len(err.Error()), 400)
}
