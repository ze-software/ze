// Design: docs/architecture/forward-congestion-pool.md -- the replay fence, End-of-RIB behind retained origins
// RFC: standards/rfc/short/rfc4724.md -- End-of-RIB marker (Section 2)
// Related: forward_eor.go -- queueEndOfRIB passes initialUpdate to fwdItem
// Related: reactor_api_forward.go -- announceEOR checks retained origins for (sender, peer, fam)
// Related: origin_receipt.go -- originReceiptStore.hasCurrentForProducerPeerFamily

package reactor

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	policy "github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	eorRIBFenceOwner  = "selected-rib-fence"
	eorOriginProducer = "add-remove"
	eorOtherProducer  = "other-producer"
)

type eorRetainedOriginFixture struct {
	api      *reactorAPIAdapter
	peer     *Peer
	conn     *recordingConn
	store    *originReceiptStore
	ribOwner plugin.SelectedOwner
	producer originProducer
	source   *originSource
	mu       sync.Mutex
	cut      uint64
	current  map[string]uint64
}

func newEORRetainedOriginFixture(t *testing.T, manualEOR bool) *eorRetainedOriginFixture {
	t.Helper()
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	require.NoError(t, events.RegisterNamespace("bgp", "update", "state", "refresh"))
	require.NoError(t, registry.Register(registry.Registration{
		Name:                eorRIBFenceOwner,
		Description:         "selected-output owner fixture holding the replay fence",
		RunEngine:           func(net.Conn) int { return 0 },
		CLIHandler:          func([]string) int { return 0 },
		Sends:               testAllBGPSendDecls(),
		Receives:            testAllBGPReceiveDecls(),
		FencesLiveForwards:  true,
		SignalsSessionReady: true,
		Dissemination: []rpc.DisseminationDecl{{
			Namespace:          "bgp",
			Role:               SelectedDisseminationRole,
			SourceReceive:      []string{"update-received", "state"},
			DestinationReceive: []string{"state", "refresh", "update-sent"},
			DestinationSend:    []string{"update"},
		}},
	}))
	for _, name := range []string{eorOriginProducer, eorOtherProducer} {
		require.NoError(t, registry.Register(registry.Registration{
			Name:        name,
			Description: "origin producer fixture",
			RunEngine:   func(net.Conn) int { return 0 },
			CLIHandler:  func([]string) int { return 0 },
			Sends:       testAllBGPSendDecls(),
			Receives:    testAllBGPReceiveDecls(),
		}))
	}

	host, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		Plugins: []plugin.PluginConfig{
			{Name: eorRIBFenceOwner, Internal: true},
			{Name: eorOriginProducer, Internal: true},
			{Name: eorOtherProducer, Internal: true},
		},
	}, nil)
	require.NoError(t, err)

	peer, conn := newGroupUpdatesPeer(t, "192.0.2.80", "absent")
	peer.settings.ManualEOR = manualEOR
	peer.settings.LocalAddress = netip.MustParseAddr("192.0.2.254")
	peer.settings.ExportPolicy, err = filterapi.NewPolicy(nil, policy.FinalAccept)
	require.NoError(t, err)
	peer.settings.Bus = testBusBlockForGrants(
		testPeerEndpointGrant{
			Name:    eorRIBFenceOwner,
			Receive: []string{bgpevents.EventState, bgpevents.EventRefresh, "update-sent"},
			Send:    []string{bgpevents.SendUpdate},
		},
		testPeerEndpointGrant{Name: eorOriginProducer, Send: []string{bgpevents.SendUpdate}},
		testPeerEndpointGrant{Name: eorOtherProducer, Send: []string{bgpevents.SendUpdate}},
	)
	peer.negotiated.Store(&NegotiatedCapabilities{
		families: map[family.Family]bool{
			family.IPv4Unicast: true,
			family.IPv6Unicast: true,
		},
	})
	encoding := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{
		family.IPv4Unicast: false,
		family.IPv6Unicast: false,
	})
	contextID, err := bgpctx.Registry.Register(encoding)
	require.NoError(t, err)
	peer.sendCtx.Store(encoding)
	peer.sendCtxID = contextID
	peer.session.sendCtxID = contextID
	peer.session.negotiated = forwardFixtureNegotiation(peer)
	peer.session.initialReplay.Store(71)
	peer.session.egressRouteFilter = peer.egressGate(peer.session)
	peer.session.egressFinalAccepts = func(kind filterapi.ExportKind) bool {
		facts := peer.forwardFacts()
		return facts.exportPolicy.AcceptsExportAtEnd(facts.isEBGP, kind)
	}
	peer.setTestInitialSync(1, false)

	host.UpdateDeliveryGraph("bgp", []pluginserver.DeliveryPeer{
		testDeliveryPeer("192.0.2.79", "", testBusSourceLease(eorRIBFenceOwner)),
		testDeliveryPeer("192.0.2.80", "", peer.settings.Bus),
	})

	pool := newFwdPool(fwdBatchHandler, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	t.Cleanup(pool.Stop)
	pool.registerOutgoingPool(fwdKey{peerAddr: peer.Settings().PeerKey()}, 4096)

	lifetime, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	store, err := newOriginReceiptStore(lifetime)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), rpc.RequestCancelTimeout)
		defer stop()
		require.NoError(t, store.close(cleanup))
	})

	r := &Reactor{
		api:             host,
		config:          &Config{LocalAS: 65000},
		clock:           clock.RealClock{},
		attrModHandlers: attrModHandlersWithDefaults(),
		recentUpdates:   newRecentUpdateCache(100),
		fwdPool:         pool,
		originReceipts:  store,
		peers:           map[netip.AddrPort]*Peer{peer.Settings().PeerKey(): peer},
	}
	peer.reactor = r
	peer.refreshForwardFacts()

	f := &eorRetainedOriginFixture{
		api:     &reactorAPIAdapter{r: r},
		peer:    peer,
		conn:    conn,
		store:   store,
		current: make(map[string]uint64),
	}

	ribOwner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default(eorRIBFenceOwner)), lifetime.Done(), nil)
	require.NoError(t, err)
	ribOwner, err = ribOwner.WithConnection(func(_ context.Context, input rpc.CurrentSelectionInput) (*rpc.CurrentSelectionOutput, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		answer := &rpc.CurrentSelectionOutput{
			Destination:        input.Destination,
			DestinationSession: input.DestinationSession,
			Cut:                f.cut,
			Results:            make([]rpc.CurrentSelectionResult, len(input.Keys)),
		}
		for i, key := range input.Keys {
			result := rpc.CurrentSelectionResult{
				Family:   key.Family,
				KeyNLRI:  key.KeyNLRI,
				Revision: key.Revision,
				Presence: rpc.CurrentSelectionAbsent,
			}
			if revision := f.current[string(key.KeyNLRI)]; revision != 0 {
				result.Presence = rpc.CurrentSelectionPresent
				result.CurrentRevision = revision
			}
			answer.Results[i] = result
		}
		return answer, nil
	}, lifetime)
	require.NoError(t, err)
	f.ribOwner = ribOwner

	producerOwner, _ := originOwnerFixture(t, eorOriginProducer)
	f.producer, err = newProcessOriginProducer(producerOwner)
	require.NoError(t, err)
	f.source, err = newOriginSource(originSourceInput{kind: originSourceLocalBGP})
	require.NoError(t, err)

	return f
}

func eorRetainedOriginBuildInput() originBuildInput {
	return originBuildInput{
		family:             family.IPv4Unicast,
		native:             []byte{24, 1, 1, 0},
		attributes:         []byte{0x40, 1, 1, 0, 0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xe8},
		attributesExplicit: true,
		attributeContext:   bgpctx.APIContextID,
		nextHop:            bgptypes.NewNextHopExplicit(netip.MustParseAddr("101.1.101.1")),
	}
}

func (f *eorRetainedOriginFixture) issueOrigin(t *testing.T) (rpc.SelectedRoute, *originBuildValue) {
	t.Helper()
	value, err := newOriginBuildValue(eorRetainedOriginBuildInput())
	require.NoError(t, err)
	receipt, err := f.store.issue(t.Context(), f.producer, f.source, value, f.peer, f.ribOwner)
	require.NoError(t, err)
	route := rpc.SelectedRoute{
		Kind:          rpc.SelectedRouteOrigin,
		Family:        value.family.String(),
		KeyNLRI:       value.native,
		Revision:      1,
		OriginReceipt: receipt,
		StaleLevel:    rpc.SelectedFresh,
		Route: &rpc.StoredRoute{
			Family:      value.family.String(),
			NLRIHex:     hex.EncodeToString(value.native),
			NLRIFraming: rpc.NLRIFramingPrefixOnly,
		},
	}
	return route, value
}

func (f *eorRetainedOriginFixture) writeSelected(t *testing.T, route rpc.SelectedRoute) {
	t.Helper()
	f.mu.Lock()
	f.cut = route.Revision
	f.current[string(route.KeyNLRI)] = route.Revision
	f.mu.Unlock()
	batch, err := plugin.NewSelectedBatch(rpc.SelectRoutesInput{
		Destination:        f.peer.addrString,
		DestinationSession: f.peer.session.initialReplay.Load(),
		Routes:             []rpc.SelectedRoute{route},
	})
	require.NoError(t, err)
	answer, err := f.api.SelectRoutes(t.Context(), batch, f.ribOwner)
	require.NoError(t, err)
	require.Len(t, answer.Results, 1)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
}

type eorWireFrame struct {
	kind     string
	prefixes []netip.Prefix
}

// parseEORWireFrames splits raw wire bytes into complete BGP UPDATE frames and
// classifies each as "end-of-rib" or "announce". Truncated tails are ignored
// so polling callers never race a concurrent flush.
func parseEORWireFrames(t *testing.T, raw []byte) []eorWireFrame {
	t.Helper()
	var frames []eorWireFrame
	for len(raw) >= message.HeaderLen {
		length := int(binary.BigEndian.Uint16(raw[16:18]))
		if length < message.HeaderLen || length > len(raw) {
			break
		}
		msgType := msgtype.MessageType(raw[18])
		body := raw[message.HeaderLen:length]
		raw = raw[length:]
		if msgType != msgtype.TypeUPDATE {
			continue
		}
		upd, err := message.UnpackUpdate(body)
		require.NoError(t, err)
		if upd.IsEndOfRIBAnyFamily() {
			frames = append(frames, eorWireFrame{kind: "end-of-rib"})
			continue
		}
		frames = append(frames, eorWireFrame{
			kind:     "announce",
			prefixes: updatePrefixes(t, body, false),
		})
	}
	return frames
}

// TestRequestedEORFollowsRetainedOriginRoute proves that a requested End-of-RIB
// marker from a producer holding an active retained origin waits behind the
// peer's replay fence until the selected-output owner flushes the retained
// route and lowers the fence.
//
// VALIDATES: reactorAPIAdapter.announceEOR checks
// originReceiptStore.hasCurrentForProducerPeerFamily for explicit requests
// (once == false) and queues the End-of-RIB with initialUpdate: false
// (queueEndOfRIB) so Peer.forwardOrderHold keeps it in overflow until
// SignalAPIReady lowers initialUpdateOwed and wakes the forward worker.
//
// PREVENTS: a requested End-of-RIB overtaking a retained origin route announced
// earlier inside the producer's peer-UP handler before bgp-rib processes its
// own peer-UP callback and writes the retained route (api-eor-during-initial-sync).
//
// Method: hold both the initial-sync gate and the replay fence, issue a
// retained origin from add-remove, request IPv4 End-of-RIB from add-remove,
// open the initial-sync gate, assert the marker stays parked while the fence is
// up, write the retained origin through SelectRoutes, lower the fence through
// SignalAPIReady, and assert exact wire order [announce(1.1.0.0/24), end-of-rib].
func TestRequestedEORFollowsRetainedOriginRoute(t *testing.T) {
	f := newEORRetainedOriginFixture(t, true)
	f.peer.resetAPISync([]string{eorRIBFenceOwner})
	raiseTestReplayFence(f.peer, eorRIBFenceOwner)

	route, _ := f.issueOrigin(t)
	sel := selector.Addr(f.peer.Settings().Address)
	require.NoError(t, f.api.AnnounceEOR(sel, 1, 1, plugin.SenderOf(keytest.Default(eorOriginProducer))))

	// Initial sync finishes and wakes the forward worker while bgp-rib still
	// holds the replay fence and has not yet written the retained route.
	f.peer.testInitialSync().sendingInitialRoutes.Store(0)
	f.peer.wakeForwardOverflow()

	require.Never(t, func() bool {
		return len(parseEORWireFrames(t, f.conn.written())) > 0
	}, 200*time.Millisecond, 5*time.Millisecond,
		"requested End-of-RIB must stay behind the replay fence while the producer holds a retained origin")

	// bgp-rib writes the retained origin, then lowers the replay fence.
	f.writeSelected(t, route)
	require.Never(t, func() bool {
		return len(parseEORWireFrames(t, f.conn.written())) > 1
	}, 200*time.Millisecond, 5*time.Millisecond,
		"requested End-of-RIB must wait until SignalAPIReady lowers the replay fence")

	require.NoError(t, f.peer.SignalAPIReady(plugin.SenderOf(keytest.Default(eorRIBFenceOwner)), f.peer.session.initialReplay.Load()))

	var frames []eorWireFrame
	require.Eventually(t, func() bool {
		frames = parseEORWireFrames(t, f.conn.written())
		return len(frames) >= 2
	}, 5*time.Second, 5*time.Millisecond,
		"requested End-of-RIB must leave once the replay fence lowers")

	require.Len(t, frames, 2)
	require.Equal(t, "announce", frames[0].kind)
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix("1.1.0.0/24")}, frames[0].prefixes)
	require.Equal(t, "end-of-rib", frames[1].kind)
	require.Equal(t, uint32(1), f.peer.counters.eorSent.Load(), "the marker is metered once, when written")
}

// TestReplayEORPassesFenceWithRetainedOrigin proves that an automatic replay
// End-of-RIB (AnnounceReplayEOR, once == true) still passes the replay fence
// even when origins exist in originReceipts for the same producer, peer and
// family.
//
// VALIDATES: reactorAPIAdapter.announceEOR sets initialUpdate: true whenever
// once is true, regardless of retained origins in originReceiptStore.
//
// PREVENTS: automatic replay End-of-RIB markers deadlocking behind a peer's
// replay fence when the same issuer also holds an origin contribution.
//
// Method: open the initial-sync gate while the replay fence remains raised,
// issue an origin from add-remove, call AnnounceReplayEOR from add-remove, and
// require the marker to reach the wire without lowering the fence.
func TestReplayEORPassesFenceWithRetainedOrigin(t *testing.T) {
	f := newEORRetainedOriginFixture(t, false)
	f.peer.testInitialSync().sendingInitialRoutes.Store(0)
	f.peer.resetAPISync([]string{eorRIBFenceOwner})
	raiseTestReplayFence(f.peer, eorRIBFenceOwner)

	f.issueOrigin(t)
	sel := selector.Addr(f.peer.Settings().Address)
	require.NoError(t, f.api.AnnounceReplayEOR(sel, 1, 1, plugin.SenderOf(keytest.Default(eorOriginProducer))))

	var frames []eorWireFrame
	require.Eventually(t, func() bool {
		frames = parseEORWireFrames(t, f.conn.written())
		return len(frames) >= 1
	}, 5*time.Second, 5*time.Millisecond,
		"automatic replay End-of-RIB must pass the replay fence even when retained origins exist")
	require.Equal(t, []eorWireFrame{{kind: "end-of-rib"}}, frames)
	require.True(t, f.peer.initialUpdateOwed.Load(), "the replay fence must still be up")
}

// TestRequestedEORNotHeldWithoutMatchingOrigin proves that an explicit
// requested End-of-RIB is not held behind the replay fence when the active
// retained origin belongs to a different producer, belongs to a different
// family, or has already been withdrawn.
//
// VALIDATES: originReceiptStore.hasCurrentForProducerPeerFamily scopes its
// match strictly to unrevoked records for the exact (sender, peer, family)
// tuple.
//
// PREVENTS: over-broad fence holding that would stall unrelated producers,
// unrelated families, or markers requested after an origin withdrawal.
//
// Method: keep the replay fence raised with the initial-sync gate open, issue
// an IPv4 origin for add-remove, and verify that a different producer's IPv4
// EOR, add-remove's IPv6 EOR, and add-remove's IPv4 EOR after withdrawing the
// origin each pass the fence immediately.
func TestRequestedEORNotHeldWithoutMatchingOrigin(t *testing.T) {
	for _, tt := range []struct {
		name     string
		withdraw bool
		sender   plugin.Sender
		afi      uint16
		safi     uint8
	}{
		{
			name:   "different-producer",
			sender: plugin.SenderOf(keytest.Default(eorOtherProducer)),
			afi:    1,
			safi:   1,
		},
		{
			name:   "different-family",
			sender: plugin.SenderOf(keytest.Default(eorOriginProducer)),
			afi:    2,
			safi:   1,
		},
		{
			name:     "withdrawn-origin",
			withdraw: true,
			sender:   plugin.SenderOf(keytest.Default(eorOriginProducer)),
			afi:      1,
			safi:     1,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newEORRetainedOriginFixture(t, true)
			f.peer.testInitialSync().sendingInitialRoutes.Store(0)
			f.peer.resetAPISync([]string{eorRIBFenceOwner})
			raiseTestReplayFence(f.peer, eorRIBFenceOwner)

			_, value := f.issueOrigin(t)
			if tt.withdraw {
				require.NoError(t, f.store.withdraw(t.Context(), f.producer, f.source, value.originIdentity, f.peer))
			}

			sel := selector.Addr(f.peer.Settings().Address)
			require.NoError(t, f.api.AnnounceEOR(sel, tt.afi, tt.safi, tt.sender))

			var frames []eorWireFrame
			require.Eventually(t, func() bool {
				frames = parseEORWireFrames(t, f.conn.written())
				return len(frames) >= 1
			}, 5*time.Second, 5*time.Millisecond,
				"requested End-of-RIB must pass the replay fence when no matching active origin exists")
			require.Equal(t, []eorWireFrame{{kind: "end-of-rib"}}, frames)
			require.True(t, f.peer.initialUpdateOwed.Load(), "the replay fence must still be up")
		})
	}
}

// TestRequestedEORLeavesWhenNoReplayFenceHeld proves that a requested
// End-of-RIB for a producer with an active retained origin leaves as soon as
// the initial-sync queue gate opens when no replay fence is held.
//
// VALIDATES: queueing with initialUpdate: false only waits on
// Peer.initialUpdateOwed when a fence is actually raised; once
// sendingInitialRoutes opens and no fence is held, forwardOrderHold(false)
// returns false and wakeForwardOverflow releases the marker immediately.
//
// PREVENTS: stalling requested End-of-RIB markers on peers that have no
// replay-fencing selected-output owner.
//
// Method: close the initial-sync gate without raising the replay fence, issue
// an origin from add-remove, request IPv4 End-of-RIB, assert it waits while
// the gate is closed, open the gate and wake overflow, and assert the marker
// reaches the wire immediately.
func TestRequestedEORLeavesWhenNoReplayFenceHeld(t *testing.T) {
	f := newEORRetainedOriginFixture(t, true)
	f.peer.resetAPISync(nil)
	require.False(t, f.peer.initialUpdateOwed.Load(), "no replay fence may be raised")

	f.issueOrigin(t)
	sel := selector.Addr(f.peer.Settings().Address)
	require.NoError(t, f.api.AnnounceEOR(sel, 1, 1, plugin.SenderOf(keytest.Default(eorOriginProducer))))

	require.Never(t, func() bool {
		return len(parseEORWireFrames(t, f.conn.written())) > 0
	}, 100*time.Millisecond, 5*time.Millisecond,
		"requested End-of-RIB must still wait while the initial-sync gate is closed")

	f.peer.testInitialSync().sendingInitialRoutes.Store(0)
	f.peer.wakeForwardOverflow()

	var frames []eorWireFrame
	require.Eventually(t, func() bool {
		frames = parseEORWireFrames(t, f.conn.written())
		return len(frames) >= 1
	}, 5*time.Second, 5*time.Millisecond,
		"requested End-of-RIB must leave as soon as the initial-sync gate opens when no fence is held")
	require.Equal(t, []eorWireFrame{{kind: "end-of-rib"}}, frames)
	require.Equal(t, uint32(1), f.peer.counters.eorSent.Load(), "the marker is metered once, when written")
}
