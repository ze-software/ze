// Design: docs/architecture/plugin/rib-storage-design.md -- which peers hold an aggregate
// Related: aggregate_peers.go -- aggregateWithheldFrom, settleAggregatePeers, replayAggregatesToPeer
//
// VALIDATES: an aggregate is sent to every peer except those in a contributing
// AS, live and when a peer comes up, and is taken back from a peer whose AS
// becomes a contributor (RFC 9774 Section 6.2).
// PREVENTS: the forwarding loop the AS_SET used to prevent. A contributing AS
// that installs the aggregate sends traffic back to this router.

package rib

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// aggPeerLog records which peer each aggregate command was sent to. updateHook
// sees the command alone.
type aggPeerLog struct {
	mu    sync.Mutex
	sends []rpc.UpdateRouteInput
	// refuse, when set, answers for the engine.
	refuse func(rpc.UpdateRouteInput) error
}

func (l *aggPeerLog) record(input rpc.UpdateRouteInput) error {
	if refuse := l.refuse; refuse != nil {
		if err := refuse(input); err != nil {
			return err
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sends = append(l.sends, input)
	return nil
}

func (l *aggPeerLog) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sends = nil
}

// verbs answers what each peer was told about the aggregate, in order: "add" or
// "del". A peer that was told nothing has no key.
func (l *aggPeerLog) verbs() map[string][]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string][]string{}
	for _, send := range l.sends {
		if !strings.HasSuffix(send.Command, " "+aggTestPrefix.String()) {
			continue
		}
		verb := "add"
		if strings.Contains(send.Command, " del ") {
			verb = "del"
		}
		out[send.PeerSelector] = append(out[send.PeerSelector], verb)
	}
	return out
}

func newAggregatePeerTestRIB(t *testing.T) (*RIBManager, *locrib.RIB, *aggCapture, *aggPeerLog) {
	t.Helper()
	r, loc, sent := newAggregateTestRIB(t, nil, aggTestPeer)
	r.dispatchHook = func(string) {}
	log := &aggPeerLog{}
	r.updateRefuseHook = log.record
	installAggregateTestConfig(t, r, aggTestConfig())
	return r, loc, sent, log
}

// contribute makes aggTestPeer (AS 65010) hold a selected route in the aggregate.
func contribute(t *testing.T, r *RIBManager, prefix netip.Prefix, asPath ...uint32) {
	t.Helper()
	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, prefix, aggTestRoute(asPath, 10))
}

// aggState feeds one peer state event through the structured rail. The peer
// sends no route, so its AS is known from this event alone.
func aggState(r *RIBManager, owner uint64, addr netip.Addr, asn uint32, session uint64, state rpc.SessionState) {
	r.handleStructuredState(&rpc.StructuredEvent{
		EventType: rpc.EventKindState, State: state, PeerAddress: addr.String(), PeerOwner: owner,
		ConnectionID: session, DestinationSession: session,
		PeerAS: rpc.RemoteASOf(asn), LocalAS: aggTestLocalAS, IsIBGP: asn == aggTestLocalAS,
	})
}

// RFC requirement: RFC9774-6.2-1 positive -- no aggregate is sent to a peer whose AS is in an AS_SEQUENCE or the AS_SET of the contributor's AS_PATH, nor to the neighbor the contributor came from
// RFC requirement: RFC9774-6.2-1 negative -- an external peer in an AS that did not contribute, an internal peer and a second peer in another AS that did not contribute are each sent the aggregate once
func TestAggregateIsWithheldFromEveryContributingAS(t *testing.T) {
	r, _, _, log := newAggregatePeerTestRIB(t)
	peers := []struct {
		name string
		asn  uint32
		want []string
	}{
		{"an AS behind the neighbor", 65020, nil},
		{"an AS inside an AS_SET", 65030, nil},
		{"an AS after an AS_SET", 65040, nil},
		{"an unrelated AS", 65050, []string{"add"}},
		{"an internal peer", aggTestLocalAS, []string{"add"}},
	}
	addrs := make([]netip.Addr, len(peers))
	for i, peer := range peers {
		addrs[i] = netip.AddrFrom4([4]byte{192, 0, 2, byte(10 + i)})
		aggState(r, uint64(10+i), addrs[i], peer.asn, 1, rpc.SessionStateUp)
	}

	// The neighbor's own AS 65010 is in no AS_PATH here, as behind a route
	// server that does not add it.
	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, aggTestContributor, aggContributorSpec{
		origin: attribute.OriginIGP, nextHop: aggTestPeer,
		asPathRaw: []byte{
			byte(attribute.ASSequence), 1, 0, 0, 0xfd, 0xfc, // 65020
			byte(attribute.ASSet), 1, 0, 0, 0xfe, 0x06, // {65030}
			byte(attribute.ASSequence), 1, 0, 0, 0xfe, 0x10, // 65040
		},
	})

	verbs := log.verbs()
	for i, peer := range peers {
		require.Equal(t, peer.want, verbs[addrs[i].String()], "%s (AS %d)", peer.name, peer.asn)
	}
	require.Empty(t, verbs[aggTestPeer.String()], "the neighbor the contributor came from was sent the aggregate")
	require.Equal(t, []string{"add"}, verbs[aggObserverAddr.String()])
}

func TestAggregateFollowsAPeerIntoAndOutOfTheContributingASes(t *testing.T) {
	r, loc, sent, log := newAggregatePeerTestRIB(t)
	later := netip.MustParseAddr("192.0.2.20")
	aggState(r, 20, later, 65020, 1, rpc.SessionStateUp)

	contribute(t, r, aggTestContributor, aggTestPeerAS)
	require.Equal(t, []string{"add"}, log.verbs()[later.String()], "the peer contributes nothing yet")

	// A second contributor that came through AS 65020. The aggregate's own
	// attributes stay what they were: its origin is this router's AS, whoever
	// contributes.
	log.reset()
	contribute(t, r, aggTestSecond, aggTestPeerAS, 65020)
	require.Equal(t, []string{"del"}, log.verbs()[later.String()], "the new contributing AS keeps the aggregate")

	// A third one from an AS no peer is in changes the set and not the route.
	log.reset()
	sent.reset()
	before, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
	require.True(t, found)
	third := netip.MustParsePrefix("10.3.0.0/16")
	contribute(t, r, third, aggTestPeerAS, 65030)
	require.Empty(t, log.verbs(), "a set that concerns no peer sent something")
	_, changed := sent.lastChangeFor(aggTestPrefix)
	require.False(t, changed, "the route did not change and a best-change event says it did")
	after, _ := loc.Best(family.IPv4Unicast, aggTestPrefix)
	require.True(t, before.Equal(after))

	// AS 65020 stops contributing. The route is the same, and this peer alone
	// is owed it again.
	log.reset()
	sent.reset()
	withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, aggTestSecond)
	require.Equal(t, map[string][]string{later.String(): {"add"}}, log.verbs())
	_, changed = sent.lastChangeFor(aggTestPrefix)
	require.False(t, changed)
}

func TestAggregateWithdrawalReachesOnlyThePeersThatHoldIt(t *testing.T) {
	r, _, _, log := newAggregatePeerTestRIB(t)
	contribute(t, r, aggTestContributor, aggTestPeerAS)
	log.reset()

	withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, aggTestContributor)

	require.Equal(t, map[string][]string{aggObserverAddr.String(): {"del"}}, log.verbs())
	require.Empty(t, r.aggregateHolders, "a withdrawn aggregate still has holders")
}

// The engine keeps what this plugin announced for a peer and sends it again
// when the peer returns, so the withdrawal cannot wait for the session.
func TestAggregateIsWithdrawnFromAPeerThatIsDown(t *testing.T) {
	down := netip.MustParseAddr("192.0.2.20")
	for name, change := range map[string]func(*testing.T, *RIBManager){
		"its AS becomes a contributor": func(t *testing.T, r *RIBManager) {
			contribute(t, r, aggTestSecond, aggTestPeerAS, 65020)
		},
		"the aggregate goes away": func(t *testing.T, r *RIBManager) {
			withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, aggTestContributor)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, _, _, log := newAggregatePeerTestRIB(t)
			aggState(r, 20, down, 65020, 1, rpc.SessionStateUp)
			contribute(t, r, aggTestContributor, aggTestPeerAS)
			require.Equal(t, []string{"add"}, log.verbs()[down.String()])
			aggState(r, 20, down, 65020, 1, rpc.SessionStateDown)
			log.reset()

			change(t, r)
			require.Equal(t, []string{"del"}, log.verbs()[down.String()])

			log.reset()
			aggState(r, 20, down, 65020, 2, rpc.SessionStateUp)
			require.Empty(t, log.verbs(), "the returning peer was sent something")
		})
	}
}

func TestAggregateReplayAsksWhoThePeerIs(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.20")
	rails := map[string]func(*testing.T, *RIBManager, uint32){
		"structured": func(_ *testing.T, r *RIBManager, asn uint32) {
			aggState(r, 20, peer, asn, 1, rpc.SessionStateUp)
		},
		"json": func(t *testing.T, r *RIBManager, asn uint32) {
			event, err := parseEvent(fmt.Appendf(nil,
				`{"type":"state","peer-owner":20,"destination-session":"1","peer":{"address":%q,"remote":{"address":%q,"as":%d}},"state":"up"}`,
				peer, peer, asn))
			require.NoError(t, err)
			r.handleState(event)
		},
	}
	for name, comeUp := range rails {
		t.Run(name, func(t *testing.T) {
			for asn, want := range map[uint32][]string{65020: nil, 65050: {"add"}} {
				r, _, _, log := newAggregatePeerTestRIB(t)
				contribute(t, r, aggTestContributor, aggTestPeerAS, 65020)
				log.reset()

				comeUp(t, r, asn)
				require.Equal(t, want, log.verbs()[peer.String()], "AS %d", asn)
			}
		})
	}
}

func TestAggregateReplayRetriesARefusedWithdrawal(t *testing.T) {
	r, _, _, log := newAggregatePeerTestRIB(t)
	peer := netip.MustParseAddr("192.0.2.20")
	aggState(r, 20, peer, 65020, 1, rpc.SessionStateUp)
	contribute(t, r, aggTestContributor, aggTestPeerAS)

	log.refuse = func(input rpc.UpdateRouteInput) error {
		if input.PeerSelector == peer.String() {
			return errors.New("the engine is not answering")
		}
		return nil
	}
	contribute(t, r, aggTestSecond, aggTestPeerAS, 65020)
	log.refuse = nil
	log.reset()

	aggState(r, 20, peer, 65020, 1, rpc.SessionStateDown)
	aggState(r, 20, peer, 65020, 2, rpc.SessionStateUp)
	require.Equal(t, []string{"del"}, log.verbs()[peer.String()])
}

// The recomputation runs between the replay's decision and its send, so the
// replay's announcement reaches the peer after the withdrawal.
func TestAggregateReplayEndsOnTheCurrentAnswer(t *testing.T) {
	r, _, _, log := newAggregatePeerTestRIB(t)
	peer := netip.MustParseAddr("192.0.2.20")
	contribute(t, r, aggTestContributor, aggTestPeerAS)

	overtaken := false
	log.refuse = func(input rpc.UpdateRouteInput) error {
		if overtaken || input.PeerSelector != peer.String() {
			return nil
		}
		overtaken = true
		withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, aggTestContributor)
		return nil
	}
	aggState(r, 20, peer, 65020, 1, rpc.SessionStateUp)

	require.Equal(t, []string{"del", "add", "del"}, log.verbs()[peer.String()])
	require.Empty(t, r.aggregateHolders)
}

func TestAggregateIsWithheldFromAPeerWhoseASIsUnknown(t *testing.T) {
	r, _, _, log := newAggregatePeerTestRIB(t)
	contribute(t, r, aggTestContributor, aggTestPeerAS)
	log.reset()

	peer := netip.MustParseAddr("192.0.2.20")
	aggState(r, 20, peer, 0, 1, rpc.SessionStateUp)
	require.Empty(t, log.verbs()[peer.String()])
}
