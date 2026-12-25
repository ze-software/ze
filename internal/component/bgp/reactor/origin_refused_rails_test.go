// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.3, a next hop that is the peer's own address
// Related: origin_refused_test.go -- the other rails, and requireBareWithdrawal
// Related: origin_refused_owner_test.go -- newRefusedParticipants
// Related: rib_slot_refresh_test.go -- the same hand-back for a withdrawal by command

package reactor

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestRefusedBuildRecordsItsOwnCauseForEachPeer refuses one build for two peers
// that hold the route. On the first peer another participant's version, too long
// for it, is owed in its place, so that peer meets a second refusal.
//
// VALIDATES: the second peer records the next hop as the cause, the caller gets
// both refusals, and both peers lose the version they held.
// PREVENTS: the failure on one peer being counted, and explained to the
// operator, as the cause on every peer after it.
func TestRefusedBuildRecordsItsOwnCauseForEachPeer(t *testing.T) {
	f := newRefusedParticipants(t)
	second, secondConn := newGroupUpdatesPeer(t, "192.0.2.51", "false")
	second.reactor = f.api.r
	second.session.adjOut = &second.adjOut
	f.api.r.peers[second.Settings().PeerKey()] = second

	batch := participantBatch("198.18.7.0/24", "192.0.2.10", f.ownerA)
	targets := make([]announceTarget, 0, 2)
	for _, peer := range []*Peer{f.peer, second} {
		targets = append(targets, announceTarget{peer: peer, session: peer.session, sender: f.ownerA.Sender(),
			directOrigin: true, directOwner: f.ownerA})
	}
	facts := func(nextHop netip.Addr) announceFacts {
		return announceFactsFor(f.peer, family.IPv4Unicast, nextHop, f.peer.IsIBGP(), f.peer.negotiated.Load())
	}
	sent, err := f.api.announceBatchToPeers(t.Context(), targets, &batch, facts(netip.MustParseAddr("192.0.2.10")), nil, nil)
	require.NoError(t, err)
	require.Equal(t, 2, sent, "setup: both peers hold the route")

	record := func(owner plugin.SelectedOwner, communities int) {
		input := selectedOriginBuildInput()
		if communities > 0 {
			input.attributes = append(input.attributes, communitiesAttr(communities)...)
		}
		build, buildErr := newOriginBuildValue(input)
		require.NoError(t, buildErr)
		f.api.r.directOrigins.record(owner, f.peer, batch.NLRIs[0], build)
	}
	record(f.ownerB, refusedAtBuild)
	record(f.ownerA, 0)

	// The unspecified IPv6 address has no form in an MP_REACH_NLRI.
	sent, err = f.api.announceBatchToPeers(t.Context(), targets, &batch, facts(netip.IPv6Unspecified()), nil, nil)
	require.Zero(t, sent)
	require.ErrorIs(t, err, errAnnounceNextHopUnencodable)
	require.ErrorIs(t, err, errAnnounceTooLarge, "the first peer's second refusal is told too")

	require.NotZero(t, f.peer.refusals.data.counts[routeSizeExceeded], "setup: the first peer met the size refusal")
	require.Equal(t, routeNextHopFailed, second.refusals.data.latest[refusedOrigin].reason)
	require.Zero(t, second.refusals.data.counts[routeSizeExceeded])

	for _, conn := range []*recordingConn{f.conn, secondConn} {
		bodies := updateBodies(t, conn.written())
		require.Len(t, bodies, 2, "the route, then its withdrawal")
		requireBareWithdrawal(t, []byte{24, 198, 18, 7}, bodies[1])
	}
}

// TestStaleReplayToItsOwnNextHopIsDenied plans the replay of a stale route whose
// next hop is the address of the peer it goes to.
//
// VALIDATES: RFC 4271 Section 5.1.3: "A route originated by a BGP speaker SHALL
// NOT be advertised to a peer using an address of that peer as NEXT_HOP." The
// stale rail answers a denied plan, whose commit withdraws the held version, as
// the ordinary rail does.
// PREVENTS: a plan that is not denied and carries no body.
func TestStaleReplayToItsOwnNextHopIsDenied(t *testing.T) {
	for _, tc := range []struct {
		name    string
		nextHop string
		denied  bool
	}{
		{name: "another address", nextHop: "10.0.0.1"},
		{name: "the peer", nextHop: "10.0.0.2", denied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStaleChangeFixture(t, true, "med")
			require.Equal(t, netip.MustParseAddr("10.0.0.2"), f.peer.settings.Address)
			receipt := f.seedOwner(t)
			update := &message.Update{PathAttributes: buildTestIPv4Attrs([]uint32{65001}, tc.nextHop, 200, 0, false), NLRI: tenSlash24NLRI}

			body, denied, _, err := f.a.evaluateOriginatedUpdatePlan(f.peer, f.peer.session, update, 1, receipt, false, nil)
			require.NoError(t, err)
			require.NotEmpty(t, f.calls, "setup: the stale chain judged the route")
			require.Equal(t, tc.denied, denied)
			require.Equal(t, tc.denied, len(body) == 0)
		})
	}
}

// TestRefusedPeerOwnNextHopHandsPrefixBackToRIB announces over the RIB's route
// by command, then again with the peer's own address as next hop.
//
// VALIDATES: the caller gets the refusal and the RIB is asked for that prefix.
// The peer then holds the RIB's route again with no withdrawal between, or is
// sent the withdrawal when the RIB has none.
// PREVENTS: the peer keeping the version the command replaced, or losing a route
// the RIB still selects.
func TestRefusedPeerOwnNextHopHandsPrefixBackToRIB(t *testing.T) {
	for _, tc := range []struct {
		name     string
		replaces bool
	}{
		{name: "the RIB has a route", replaces: true},
		{name: "the RIB has none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSelectedOriginFixture(t, false)
			const ribProcess = "test-refused-handback-rib"
			snapshot := registry.Snapshot()
			t.Cleanup(func() { registry.Restore(snapshot) })

			var mu sync.Mutex
			var asked []string
			declarations := testOrdinaryRIBDecls()
			require.NoError(t, registry.Register(registry.Registration{
				Name:          ribProcess,
				Sends:         testAllBGPSendDecls(),
				Receives:      testAllBGPReceiveDecls(),
				Dissemination: declarations,
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn(ribProcess, conn)
					p.OnExecuteCommand(func(_, _ string, args []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
						mu.Lock()
						asked = append([]string(nil), args...)
						mu.Unlock()
						if tc.replaces {
							route, _ := f.issue(t, selectedOriginBuildInput(), 10)
							answer, err := f.send(t, context.Background(), route)
							if err != nil {
								return rpc.StatusError, nil, err
							}
							if answer.Results[0].Outcome != rpc.SelectedWritten {
								return rpc.StatusError, nil, errors.New("the RIB's route was not written")
							}
						}
						return rpc.StatusDone, map[string]any{"settled": true}, nil
					})
					if err := p.Run(context.Background(), &sdk.Registration{
						Sends:         testAllBGPSendDecls(),
						Receives:      testAllBGPReceiveDecls(),
						Dissemination: declarations,
						Commands:      []sdk.CommandDecl{{Name: ribevents.RefreshSelectedCommand}},
					}); err != nil {
						return 1
					}
					return 0
				},
				CLIHandler: func([]string) int { return 0 },
			}))

			f.peer.settings.Bus = testBusSelectedDest(ribProcess)
			server := policyFinalPluginServer(t, f.api.r, ribProcess)
			f.api.r.api = server
			server.UpdateDeliveryGraph("bgp", []pluginserver.DeliveryPeer{
				testDeliveryPeer("192.0.2.79", "", testBusSourceLease(ribProcess)),
				testDeliveryPeer(f.peer.addrString, "", f.peer.settings.Bus),
			})
			life, stop := context.WithCancel(t.Context())
			t.Cleanup(stop)
			owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default(ribProcess)), life.Done(), nil)
			require.NoError(t, err)
			owner, err = owner.WithConnection(f.owner.CurrentSelection, life)
			require.NoError(t, err)
			f.owner = owner
			f.producer, err = newProcessOriginProducer(owner)
			require.NoError(t, err)
			f.peer.refreshForwardFacts()

			route, _ := f.issue(t, selectedOriginBuildInput(), 1)
			answer, err := f.send(t, t.Context(), route)
			require.NoError(t, err)
			require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)

			command := func(nextHop string) error {
				batch := bgptypes.NLRIBatch{
					Family:  family.IPv4Unicast,
					NLRIs:   []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("198.18.7.0/24"), 0, false)},
					NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr(nextHop)),
				}
				var output rpc.UpdateRouteOutput
				return f.api.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{f.peer}, &batch, plugin.OperatorSender(),
					[]attribute.Attribute{attribute.OriginIGP}, nil, PeerState(0), &output)
			}
			require.NoError(t, command("192.0.2.200"), "setup: the command displaces the RIB's route")
			before := len(updateBodies(t, f.conn.written()))

			require.ErrorIs(t, command("192.0.2.80"), errNextHopPeerOwn)

			mu.Lock()
			args := asked
			mu.Unlock()
			require.Len(t, args, 9, "the RIB is asked for the prefix")
			require.Equal(t, ribevents.RefreshSelectedPrefixArgument, args[7])
			require.Equal(t, "198.18.7.0/24", args[8])

			bodies := updateBodies(t, f.conn.written())[before:]
			require.Len(t, bodies, 1)
			if tc.replaces {
				requireAnnouncedNextHop(t, bodies[0], 254)
				return
			}
			requireBareWithdrawal(t, []byte{24, 198, 18, 7}, bodies[0])
			require.Zero(t, refusedHeldRoutes(f.peer))
		})
	}
}
