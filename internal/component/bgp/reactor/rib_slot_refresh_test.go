// Design: docs/architecture/update-building.md -- direct record replay, slot ownership arbitration, hand-back, ErrWithdrawHeldForRIB, and reactor refresh for rib from disable.
// Related: origin_direct.go -- directOriginTable snapshot and grouped direct writer.
// Related: session_ownership.go -- adjOutWrite.allow slot ownership and heldForRIB rules.
// Related: reactor_rib_refresh.go -- ResendDirectAndConfiguredForPeer and ResendRIBFromDisabledPeers.
package reactor

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestDirectRecordReplayedAtSessionUpAndRefresh proves Design item 4 (A-8/A-10):
// standing direct-origin routes in directOriginTable are replayed during
// sendInitialRoutes after the opQueue drain and before End-of-RIB with
// ReplayNone (marking directHeld), while withdrawn/exited routes are omitted.
//
// VALIDATES: direct-origin session-up replay placement, directHeld slot marking,
// ReplayNone metadata, and omission of withdrawn direct routes.
// PREVENTS: losing direct routes across reconnects, re-queuing them while
// shouldQueue() is true, or resurrecting withdrawn routes.
func TestDirectRecordReplayedAtSessionUpAndRefresh(t *testing.T) {
	acceptAll, err := filterapi.NewPolicy(nil, policy.FinalAccept)
	require.NoError(t, err)

	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	r := New(&Config{LocalAS: 65000})
	peer.reactor = r
	peer.sourceOwner = 41
	peer.settings.LocalAddress = netip.MustParseAddr("192.0.2.254")
	peer.settings.ExportPolicy = acceptAll
	peer.session.doctorPeer = peer
	peer.session.egressRouteFilter = peer.egressGate(peer.session)
	peer.session.proposal = preparedOpenForTest(peer.session, &message.Open{Version: 4, MyAS: 65000, HoldTime: 90, BGPIdentifier: 1})
	peer.session.peerOpen = &message.Open{Version: 4, MyAS: 65001, HoldTime: 90, BGPIdentifier: 2}
	peer.session.negotiateWith(
		[]capability.Capability{
			&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
			&capability.ASN4{ASN: 65000},
		},
		[]capability.Capability{
			&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
			&capability.ASN4{ASN: 65001},
		},
	)
	peer.negotiated.Store(NewNegotiatedCapabilities(peer.session.negotiated))
	peer.setEncodingContexts(peer.session.negotiated)

	var sentMetas []map[string]any
	peer.session.onMessageReceived = func(_ *Session, _ netip.Addr, kind msgtype.MessageType, _ []byte, _ *wireu.WireUpdate, _ bgpctx.ContextID, dir rpc.MessageDirection, _ BufHandle, meta map[string]any, _ string, _ uint64) bool {
		if dir == rpc.DirectionSent && kind == msgtype.TypeUPDATE {
			sentMetas = append(sentMetas, meta)
		}
		return false
	}

	lifetime, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("script-a")), lifetime.Done(), nil)
	require.NoError(t, err)

	keepPfx := netip.MustParsePrefix("198.51.100.0/24")
	dropPfx := netip.MustParsePrefix("198.51.101.0/24")
	keepNLRI := nlri.NewINET(family.IPv4Unicast, keepPfx, 0, false)
	dropNLRI := nlri.NewINET(family.IPv4Unicast, dropPfx, 0, false)

	batch := bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   []nlri.NLRI{keepNLRI, dropNLRI},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1")),
	}
	builds := captureDirectOriginBuilds(&batch)
	require.Len(t, builds, 2)
	r.directOrigins.record(owner, peer, keepNLRI, builds[0])
	r.directOrigins.record(owner, peer, dropNLRI, builds[1])

	// Withdraw dropPfx before session establishment: it must not replay.
	_, removed := r.directOrigins.removeForWithdraw(owner, peer, builds[1].originIdentity)
	require.True(t, removed)

	peer.sendInitialRoutes(peer.session)

	frames := splitWireMessages(t, conn.written())
	require.Len(t, frames, 2, "expected 1 direct-replay UPDATE followed by 1 EOR")
	assert.Equal(t, eorWire(family.IPv4Unicast), frames[1], "direct replay must precede End-of-RIB")

	body := frames[0][message.HeaderLen:]
	assert.Equal(t, []netip.Prefix{keepPfx}, updatePrefixes(t, body, false))

	// A-10: session-up direct replay MUST carry no replay marker (ReplayNone).
	require.NotEmpty(t, sentMetas)
	assert.False(t, metaReplayKind(sentMetas[0]).IsReplay(), "direct session-up replay must use ReplayNone")

	// Slot must be marked directHeld on the new session's Adj-RIB-Out.
	slotKey, ok := directWithdrawKeyFor(peer, family.IPv4Unicast, keepNLRI)
	require.True(t, ok)
	peer.adjOut.mu.Lock()
	entry := peer.adjOut.routes[slotKey]
	require.NotNil(t, entry)
	assert.True(t, entry.directHeld)
	assert.False(t, peer.adjOut.hasDisplacedRIB(slotKey))
	peer.adjOut.mu.Unlock()
}

// TestSelectedWriteHeldBackOnDirectHeldSlot proves Design item 5:
// a direct announce displaces a RIB-selected route and marks directHeld +
// displacedRIB; subsequent RIB selected announces return SelectedHeldBack
// without writing to the wire; RIB selected withdrawals (absent) clear
// displacedRIB without wire output; RIB owner exit clears displacedRIB without
// wire output.
//
// VALIDATES: slot ownership arbitration between direct and RIB selected rails.
// PREVENTS: RIB selected writes overwriting a standing direct route, or RIB
// withdrawals/exit leaking bare withdrawals onto a direct-held slot.
func TestSelectedWriteHeldBackOnDirectHeldSlot(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	input := selectedOriginBuildInput()
	pfx := netip.MustParsePrefix("198.18.7.0/24")
	inet := nlri.NewINET(family.IPv4Unicast, pfx, 0, false)

	// Step 1: RIB installs its selected route.
	ribRoute, _ := f.issue(t, input, 1)
	ans, err := f.send(t, t.Context(), ribRoute)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, ans.Results[0].Outcome)
	slotKey, ok := directWithdrawKeyFor(f.peer, family.IPv4Unicast, inet)
	require.True(t, ok)

	// Step 2: Direct announce takes the slot and records displacedRIB.
	directBatch := bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   []nlri.NLRI{inet},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.200")),
	}
	var out rpc.UpdateRouteOutput
	err = f.api.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{f.peer}, &directBatch, plugin.OperatorSender(),
		[]attribute.Attribute{attribute.OriginIGP}, nil, PeerState(0), &out)
	require.NoError(t, err)

	f.peer.adjOut.mu.Lock()
	entry := f.peer.adjOut.routes[slotKey]
	require.NotNil(t, entry)
	assert.True(t, entry.directHeld)
	displaced, hasDisplaced := f.peer.adjOut.displacedEntry(slotKey)
	assert.True(t, hasDisplaced)
	assert.True(t, f.owner.SameIncarnation(displaced.owner))
	assert.Nil(t, entry.selection)
	f.peer.adjOut.mu.Unlock()

	// Step 3: Subsequent RIB selected announce while directHeld stands returns
	// SelectedHeldBack and writes nothing to the wire.
	wireBefore := len(f.conn.written())
	ribRoute2, _ := f.issue(t, input, 2)
	ans2, err := f.send(t, t.Context(), ribRoute2)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedHeldBack, ans2.Results[0].Outcome)
	assert.Equal(t, wireBefore, len(f.conn.written()), "held-back selected write must produce zero wire bytes")

	// Step 4: RIB selected withdrawal (absent) clears displacedRIB without wire output.
	absentRoute := rpc.SelectedRoute{
		Kind:     rpc.SelectedRouteAbsent,
		Family:   family.IPv4Unicast.String(),
		KeyNLRI:  input.native,
		Revision: 3,
	}
	ans3, err := f.send(t, t.Context(), absentRoute)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedAbsent, ans3.Results[0].Outcome)
	assert.Equal(t, wireBefore, len(f.conn.written()), "RIB absent on direct-held slot must produce zero wire bytes")

	f.peer.adjOut.mu.Lock()
	entry = f.peer.adjOut.routes[slotKey]
	require.NotNil(t, entry)
	assert.True(t, entry.directHeld, "directHeld must survive RIB withdrawal")
	assert.False(t, f.peer.adjOut.hasDisplacedRIB(slotKey), "RIB withdrawal must clear displacedRIB")
	f.peer.adjOut.mu.Unlock()

	// Step 5: Re-offer RIB route (marks displacedRIB again), then retire RIB
	// owner (simulating RIB process exit): displacedRIB must clear with zero
	// wire output.
	ribRoute4, _ := f.issue(t, input, 4)
	ans4, err := f.send(t, t.Context(), ribRoute4)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedHeldBack, ans4.Results[0].Outcome)
	f.peer.adjOut.mu.Lock()
	assert.True(t, f.peer.adjOut.hasDisplacedRIB(slotKey))
	f.peer.adjOut.mu.Unlock()

	require.NoError(t, f.peer.session.retireSelectedOwner(t.Context(), f.peer, f.owner, nil))
	assert.Equal(t, wireBefore, len(f.conn.written()), "RIB exit must clear displacedRIB with zero wire output")
	f.peer.adjOut.mu.Lock()
	assert.True(t, f.peer.adjOut.routes[slotKey].directHeld)
	assert.False(t, f.peer.adjOut.hasDisplacedRIB(slotKey))
	f.peer.adjOut.mu.Unlock()
}

// TestDirectWithdrawalHandsPrefixBackToRIB proves Design item 5 + C-15 and
// defect fix d73e2e6ff3:
//   - when the RIB's prefix-restricted refresh-selected writes a replacement
//     route, no bare withdrawal is emitted;
//   - when refresh-selected returns done WITHOUT writing a replacement route,
//     the reactor immediately emits the held-back withdrawal;
//   - when refresh-selected returns an error, the reactor raises a warning AND
//     immediately emits the held-back withdrawal.
//
// VALIDATES: direct-withdrawal hand-back RPC args, slot-replacement check, and
// fail-closed held-back withdrawal emission.
// PREVENTS: leaking withdrawn direct routes permanently when the RIB no longer
// holds a winner or export policy denies it.
func TestDirectWithdrawalHandsPrefixBackToRIB(t *testing.T) {
	type handBackCase struct {
		name           string
		handlerMode    string // "replace", "done-no-write", "error"
		expectWithdraw bool
		expectWarning  bool
	}
	for _, tc := range []handBackCase{
		{name: "rib_replaces_slot", handlerMode: "replace", expectWithdraw: false, expectWarning: false},
		{name: "rib_done_without_write_emits_withdrawal", handlerMode: "done-no-write", expectWithdraw: true, expectWarning: false},
		{name: "rib_error_raises_warning_and_emits_withdrawal", handlerMode: "error", expectWithdraw: true, expectWarning: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)

			f := newSelectedOriginFixture(t, false)
			const ribProcName = "test-handback-rib"
			snap := registry.Snapshot()
			t.Cleanup(func() { registry.Restore(snap) })

			input := selectedOriginBuildInput()
			pfx := netip.MustParsePrefix("198.18.7.0/24")
			inet := nlri.NewINET(family.IPv4Unicast, pfx, 0, false)

			var gotMu sync.Mutex
			var gotArgs []string
			decls := testOrdinaryRIBDecls()
			require.NoError(t, registry.Register(registry.Registration{
				Name:          ribProcName,
				Sends:         testAllBGPSendDecls(),
				Receives:      testAllBGPReceiveDecls(),
				Dissemination: decls,
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn(ribProcName, conn)
					p.OnExecuteCommand(func(_, _ string, args []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
						gotMu.Lock()
						gotArgs = append([]string(nil), args...)
						gotMu.Unlock()
						switch tc.handlerMode {
						case "replace":
							replacement, _ := f.issue(t, input, 10)
							ans, sendErr := f.send(t, context.Background(), replacement)
							if sendErr != nil {
								return rpc.StatusError, nil, sendErr
							}
							if ans.Results[0].Outcome != rpc.SelectedWritten {
								return rpc.StatusError, nil, errors.New("expected SelectedWritten on hand-back")
							}
							return rpc.StatusDone, map[string]any{"settled": true}, nil
						case "done-no-write":
							return rpc.StatusDone, map[string]any{"settled": true}, nil
						default:
							return rpc.StatusError, nil, errors.New("simulated hand-back failure")
						}
					})
					if err := p.Run(context.Background(), &sdk.Registration{
						Sends:         testAllBGPSendDecls(),
						Receives:      testAllBGPReceiveDecls(),
						Dissemination: decls,
						Commands:      []sdk.CommandDecl{{Name: ribevents.RefreshSelectedCommand}},
					}); err != nil {
						return 1
					}
					return 0
				},
				CLIHandler: func([]string) int { return 0 },
			}))

			f.peer.settings.Bus = testBusSelectedDest(ribProcName)
			srv := policyFinalPluginServer(t, f.api.r, ribProcName)
			f.api.r.api = srv
			srv.UpdateDeliveryGraph("bgp", []pluginserver.DeliveryPeer{
				testDeliveryPeer("192.0.2.79", "", testBusSourceLease(ribProcName)),
				testDeliveryPeer(f.peer.addrString, "", f.peer.settings.Bus),
			})
			ownerLife, stopOwner := context.WithCancel(t.Context())
			t.Cleanup(stopOwner)
			ribOwner, ownerErr := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default(ribProcName)), ownerLife.Done(), nil)
			require.NoError(t, ownerErr)
			ribOwner, ownerErr = ribOwner.WithConnection(f.owner.CurrentSelection, ownerLife)
			require.NoError(t, ownerErr)
			f.owner = ribOwner
			f.producer, ownerErr = newProcessOriginProducer(ribOwner)
			require.NoError(t, ownerErr)
			f.peer.refreshForwardFacts()

			// Install RIB selected route, then displace with direct route.
			ribRoute, _ := f.issue(t, input, 1)
			ans, err := f.send(t, t.Context(), ribRoute)
			require.NoError(t, err)
			require.Equal(t, rpc.SelectedWritten, ans.Results[0].Outcome)

			directBatch := bgptypes.NLRIBatch{
				Family:  family.IPv4Unicast,
				NLRIs:   []nlri.NLRI{inet},
				NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.200")),
			}
			var annOut rpc.UpdateRouteOutput
			require.NoError(t, f.api.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{f.peer}, &directBatch, plugin.OperatorSender(),
				[]attribute.Attribute{attribute.OriginIGP}, nil, PeerState(0), &annOut))

			wireBefore := len(f.conn.written())
			wdBatch := bgptypes.NLRIBatch{
				Family: family.IPv4Unicast,
				NLRIs:  []nlri.NLRI{inet},
			}
			var wdOut rpc.UpdateRouteOutput
			require.NoError(t, f.api.writeWithdrawNLRIBatch(t.Context(), []*Peer{f.peer}, &wdBatch, plugin.OperatorSender(), &wdOut))

			gotMu.Lock()
			args := gotArgs
			gotMu.Unlock()
			require.Len(t, args, 9, "expected prefix-restricted refresh-selected args")
			assert.Equal(t, ribevents.RefreshSelectedPrefixArgument, args[7])
			assert.Equal(t, "198.18.7.0/24", args[8])

			newBodies := updateBodies(t, f.conn.written()[wireBefore:])
			require.Len(t, newBodies, 1)
			if tc.expectWithdraw {
				withdrawn := updateWithdrawnPrefixes(t, newBodies[0])
				assert.Equal(t, []netip.Prefix{pfx}, withdrawn, "held-back withdrawal must be emitted when RIB wrote no replacement")
			} else {
				withdrawn := updateWithdrawnPrefixes(t, newBodies[0])
				assert.Empty(t, withdrawn, "no bare withdrawal may precede RIB replacement")
				announced := updatePrefixes(t, newBodies[0], false)
				assert.Equal(t, []netip.Prefix{pfx}, announced, "RIB replacement must be on the wire")
			}

			diags := readvertiseDiagnostics()
			if tc.expectWarning {
				assert.NotEmpty(t, diags, "RPC failure during hand-back must raise warning")
			} else {
				assert.Empty(t, diags)
			}
		})
	}
}

// TestWithheldAndHeldForRIBAnswersStayDistinct proves item 15:
//   - direct withdrawal on a RIB-held slot returns route.ErrWithdrawHeldForRIB,
//     increments HeldForRIBCount(), leaves withheldCount() at 0, and writes
//     nothing to the wire;
//   - direct withdrawal on an unarmed connection returns route.ErrWithdrawWithheld
//     and increments withheldCount() without touching HeldForRIBCount();
//   - direct withdrawal on an armed connection with an empty slot writes the
//     withdrawal normally.
//
// VALIDATES: separation between route.ErrWithdrawHeldForRIB and
// route.ErrWithdrawWithheld and their counters.
// PREVENTS: direct withdrawals deleting a RIB-selected route or conflating
// RIB-held withdrawals with unarmed-session withheld withdrawals.
func TestWithheldAndHeldForRIBAnswersStayDistinct(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	input := selectedOriginBuildInput()
	pfx := netip.MustParsePrefix("198.18.7.0/24")
	inet := nlri.NewINET(family.IPv4Unicast, pfx, 0, false)

	// 1. RIB-held slot: direct withdrawal must be held for RIB, never withheld.
	ribRoute, _ := f.issue(t, input, 1)
	ans, err := f.send(t, t.Context(), ribRoute)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, ans.Results[0].Outcome)

	wireBefore := len(f.conn.written())
	wdBatch := bgptypes.NLRIBatch{Family: family.IPv4Unicast, NLRIs: []nlri.NLRI{inet}}
	var out rpc.UpdateRouteOutput
	err = f.api.writeWithdrawNLRIBatch(t.Context(), []*Peer{f.peer}, &wdBatch, plugin.OperatorSender(), &out)
	require.ErrorIs(t, err, route.ErrWithdrawHeldForRIB)
	assert.False(t, errors.Is(err, route.ErrWithdrawWithheld))
	assert.Equal(t, uint64(1), f.peer.adjOut.HeldForRIBCount())
	assert.Equal(t, uint64(0), f.peer.adjOut.withheldCount())
	assert.Equal(t, wireBefore, len(f.conn.written()), "RIB-held slot must not be withdrawn")

	// 2. Armed session, empty slot: direct withdrawal is written normally.
	otherPfx := netip.MustParsePrefix("198.18.99.0/24")
	otherNLRI := nlri.NewINET(family.IPv4Unicast, otherPfx, 0, false)
	wdEmpty := bgptypes.NLRIBatch{Family: family.IPv4Unicast, NLRIs: []nlri.NLRI{otherNLRI}}
	var outEmpty rpc.UpdateRouteOutput
	require.NoError(t, f.api.writeWithdrawNLRIBatch(t.Context(), []*Peer{f.peer}, &wdEmpty, plugin.OperatorSender(), &outEmpty))
	bodies := updateBodies(t, f.conn.written()[wireBefore:])
	require.Len(t, bodies, 1)
	assert.Equal(t, []netip.Prefix{otherPfx}, updateWithdrawnPrefixes(t, bodies[0]))

	// 3. Unarmed session: direct withdrawal returns ErrWithdrawWithheld and
	// increments withheldCount without touching HeldForRIBCount.
	unarmedPeer, unarmedConn := newGroupUpdatesPeer(t, "192.0.2.91", "absent")
	unarmedAPI := newSendPermissionReactor(t, unarmedPeer)
	var outUnarmed rpc.UpdateRouteOutput
	err = unarmedAPI.writeWithdrawNLRIBatch(t.Context(), []*Peer{unarmedPeer}, &wdEmpty, plugin.OperatorSender(), &outUnarmed)
	require.ErrorIs(t, err, route.ErrWithdrawWithheld)
	assert.False(t, errors.Is(err, route.ErrWithdrawHeldForRIB))
	assert.Equal(t, uint64(1), unarmedPeer.adjOut.withheldCount())
	assert.Equal(t, uint64(0), unarmedPeer.adjOut.HeldForRIBCount())
	assert.Empty(t, unarmedConn.written())
}

// buildTestRIBFromDisableGraph compiles a DeliveryGraph where the named peers
// have `rib from disable` (and optional extra endpoints).
func buildTestRIBFromDisableGraph(t *testing.T, peers []*Peer, disabledAddrs map[string]bool, extraEndpoints ...pluginserver.BusParticipantInput) *pluginserver.DeliveryGraph {
	t.Helper()
	dPeers := make([]pluginserver.DeliveryPeer, 0, len(peers))
	participants := make(map[string]plugin.BusParticipantOverride)
	for _, p := range peers {
		path := "/bgp/ip/" + p.addrString
		dPeers = append(dPeers, pluginserver.DeliveryPeer{
			Addr: p.addrString,
			Path: path,
		})
		if disabledAddrs[p.addrString] {
			participants[path] = plugin.BusParticipantOverride{
				Path: path,
				Block: plugin.BusBlock{
					RIB: plugin.BusRIBConfig{From: plugin.BusRIBDisable},
				},
			}
		}
	}
	g, err := pluginserver.BuildDeliveryGraph("bgp", dPeers, plugin.BusConfig{Participants: participants}, extraEndpoints)
	require.NoError(t, err)
	return g
}

// TestRefreshSendsTheConfiguredRouteBehindARefusedOne refreshes a `rib from
// disable` peer twice, when a script's routes for a static prefix and for the
// default route have the peer's own address as next hop.
//
// VALIDATES: each refresh sends the static route and the `default-originate` route
// in place of the refused ones, once and before EoRR, with no withdrawal. RFC 7313
// Section 4: "When a BGP speaker receives an EoRR message from a peer, it MUST
// immediately remove any routes from the peer that are still marked as stale for
// that <AFI, SAFI>."
// PREVENTS: a peer that drops a configured route after a refresh, because the
// refresh skipped it for a script's route that Ze did not send.
// Break: drop the refreshGivenBack call in ResendDirectAndConfiguredForPeer, which
// fails the second refresh, or leave an empty slot out of the routes that
// settleWithheldRoutes hands to restoreConfigured, which fails the first.
func TestRefreshSendsTheConfiguredRouteBehindARefusedOne(t *testing.T) {
	acceptAll, err := filterapi.NewPolicy(nil, policy.FinalAccept)
	require.NoError(t, err)
	shared, defaultRoute := netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("0.0.0.0/0")
	peer, conn := setupRIBFromDisableRefreshPeer(t, "192.0.2.10", true, acceptAll)
	peer.settings.StaticRoutes = []StaticRoute{{Prefix: shared, NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1"))}}
	peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
	peer.settings.GroupUpdates = false
	peer.staticWire = staticWireSet{session: peer.session} // The initial sync is over.
	r := New(&Config{LocalAS: 65000})
	peer.reactor = r
	r.peers[peer.settings.PeerKey()] = peer
	r.SetDeliveryGraph(buildTestRIBFromDisableGraph(t, []*Peer{peer}, map[string]bool{peer.addrString: true}))

	lifetime, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("script-x")), lifetime.Done(), nil)
	require.NoError(t, err)
	batch := bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, shared, 0, false), nlri.NewINET(family.IPv4Unicast, defaultRoute, 0, false)},
		NextHop: bgptypes.NewNextHopExplicit(peer.settings.Address),
	}
	for i, build := range captureDirectOriginBuilds(&batch) {
		r.directOrigins.record(owner, peer, batch.NLRIs[i], build)
	}

	for _, pass := range []string{"first refresh", "second refresh"} {
		start := len(conn.written())
		_, refused, err := r.ResendDirectAndConfiguredForPeer(t.Context(), peer, peer.session, family.IPv4Unicast)
		require.ErrorIs(t, err, errNextHopPeerOwn, pass)
		require.Equal(t, 2, refused, pass)

		labels := refreshWireLabels(t, conn.written()[start:])
		require.NotEmpty(t, labels, pass)
		require.Equal(t, "eorr", labels[len(labels)-1], "%s: nothing follows EoRR", pass)
		hops := make(map[netip.Prefix][]byte)
		for _, body := range updateBodies(t, conn.written()[start:]) {
			require.Empty(t, updateWithdrawnPrefixes(t, body), pass)
			for _, prefix := range updatePrefixes(t, body, false) {
				require.NotContains(t, hops, prefix, "%s: sent once", pass)
				hop, present := bodyPathAttr(t, body, 3)
				require.True(t, present, pass)
				hops[prefix] = hop
			}
		}
		require.Equal(t, map[netip.Prefix][]byte{shared: {192, 0, 2, 1}, defaultRoute: {192, 0, 2, 254}}, hops, pass)
		kind, _ := peer.heldSlot(peer.session, family.IPv4Unicast, batch.NLRIs[0])
		require.Equal(t, originSlotStatic, kind, pass)
		kind, _ = peer.heldSlot(peer.session, family.IPv4Unicast, batch.NLRIs[1])
		require.Equal(t, originSlotDefault, kind, pass)
	}
}

// setupRIBFromDisableRefreshPeer creates an established peer wired to a
// recordingConn with configurable Enhanced Route Refresh and export policy.
func setupRIBFromDisableRefreshPeer(t *testing.T, addr string, enhancedRR bool, exportPolicy filterapi.Policy) (*Peer, *recordingConn) {
	t.Helper()
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.settings.Address = netip.MustParseAddr(addr)
	peer.addrString = addr
	peer.settings.LocalAddress = netip.MustParseAddr("192.0.2.254")
	peer.settings.ExportPolicy = exportPolicy
	peer.sourceOwner = 77
	peer.session.settings = peer.settings
	peer.session.doctorPeer = peer
	peer.session.egressRouteFilter = peer.egressGate(peer.session)
	peer.session.egressFinalAccepts = func(kind filterapi.ExportKind) bool {
		facts := peer.forwardFacts()
		return facts.exportPolicy.AcceptsExportAtEnd(facts.isEBGP, kind)
	}
	writer := &observedBGPWriter{session: peer.session, writer: conn}
	peer.session.wireWriter = writer
	peer.session.bufWriter = bufio.NewWriter(writer)

	localCaps := []capability.Capability{
		&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
		&capability.ASN4{ASN: 65000},
		&capability.RouteRefresh{},
	}
	peerCaps := []capability.Capability{
		&capability.Multiprotocol{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast},
		&capability.ASN4{ASN: 65001},
		&capability.RouteRefresh{},
	}
	if enhancedRR {
		localCaps = append(localCaps, &capability.EnhancedRouteRefresh{})
		peerCaps = append(peerCaps, &capability.EnhancedRouteRefresh{})
	}
	peer.session.proposal = preparedOpenForTest(peer.session, &message.Open{Version: 4, MyAS: 65000, HoldTime: 90, BGPIdentifier: 1})
	peer.session.peerOpen = &message.Open{Version: 4, MyAS: 65001, HoldTime: 90, BGPIdentifier: 2}
	peer.session.negotiateWith(localCaps, peerCaps)
	peer.negotiated.Store(NewNegotiatedCapabilities(peer.session.negotiated))
	peer.session.sendingInitialRoutes.Store(0)
	peer.session.initialReplay.Store(501)
	peer.establishedSession.Store(peer.session)
	peer.setEncodingContexts(peer.session.negotiated)
	return peer, conn
}

// TestReactorAnswersRefreshForPeerRIBDoesNotFeed proves C-14 and A-9:
//   - with Enhanced Route Refresh: BoRR, then configured static + default-originate
//     (skipping any prefix also held by a standing direct route), then standing
//     direct routes, then EoRR;
//   - without Enhanced Route Refresh: routes with no BoRR/EoRR;
//   - withdrawn direct routes are omitted; export-policy-denied routes are
//     withdrawn;
//   - ResendRIBFromDisabledPeers counts peers and resent routes while skipping
//     peers without rib from disable;
//   - A-9 forward/relay guard blocks non-explicit cached forwards and stored
//     relays toward a rib from disable peer while permitting its explicit owner.
//
// VALIDATES: C-14 reactor refresh answer and A-9 forward/relay guard.
// PREVENTS: silent ROUTE-REFRESH / clear bgp rib out on rib from disable peers,
// configured routes overwriting standing direct routes during refresh, and
// non-explicit forwards leaking onto a rib from disable peer.
func TestReactorAnswersRefreshForPeerRIBDoesNotFeed(t *testing.T) {
	acceptAll, err := filterapi.NewPolicy(nil, policy.FinalAccept)
	require.NoError(t, err)

	sharedPfx := netip.MustParsePrefix("198.51.100.0/24")
	staticOnlyPfx := netip.MustParsePrefix("198.51.102.0/24")
	directOnlyPfx := netip.MustParsePrefix("198.51.103.0/24")
	withdrawnPfx := netip.MustParsePrefix("198.51.104.0/24")
	defaultPfx := netip.MustParsePrefix("0.0.0.0/0")

	peerErr, connErr := setupRIBFromDisableRefreshPeer(t, "192.0.2.10", true, acceptAll)
	peerPlain, connPlain := setupRIBFromDisableRefreshPeer(t, "192.0.2.11", false, acceptAll)
	peerNormal, connNormal := setupRIBFromDisableRefreshPeer(t, "192.0.2.12", true, acceptAll)

	for _, p := range []*Peer{peerErr, peerPlain} {
		p.settings.StaticRoutes = []StaticRoute{
			{Prefix: staticOnlyPfx, NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1"))},
			{Prefix: sharedPfx, NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.1"))},
		}
		p.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
		p.settings.GroupUpdates = false
	}

	r := New(&Config{LocalAS: 65000})
	for _, p := range []*Peer{peerErr, peerPlain, peerNormal} {
		p.reactor = r
		r.peers[p.settings.PeerKey()] = p
	}
	g := buildTestRIBFromDisableGraph(t, []*Peer{peerErr, peerPlain, peerNormal}, map[string]bool{
		peerErr.addrString:   true,
		peerPlain.addrString: true,
	})
	r.SetDeliveryGraph(g)

	// Record standing direct routes (sharedPfx with distinct next hop 192.0.2.99,
	// directOnlyPfx, and withdrawnPfx which is then removed).
	lifetime, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	scriptOwner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("script-x")), lifetime.Done(), nil)
	require.NoError(t, err)

	sharedNLRI := nlri.NewINET(family.IPv4Unicast, sharedPfx, 0, false)
	directOnlyNLRI := nlri.NewINET(family.IPv4Unicast, directOnlyPfx, 0, false)
	withdrawnNLRI := nlri.NewINET(family.IPv4Unicast, withdrawnPfx, 0, false)

	directBatch := bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   []nlri.NLRI{sharedNLRI, directOnlyNLRI, withdrawnNLRI},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.99")),
	}
	builds := captureDirectOriginBuilds(&directBatch)
	for _, p := range []*Peer{peerErr, peerPlain} {
		r.directOrigins.record(scriptOwner, p, sharedNLRI, builds[0])
		r.directOrigins.record(scriptOwner, p, directOnlyNLRI, builds[1])
		r.directOrigins.record(scriptOwner, p, withdrawnNLRI, builds[2])
		_, _ = r.directOrigins.removeForWithdraw(scriptOwner, p, builds[2].originIdentity)
	}

	// Perform initial send on peerErr so slots hold revisions.
	_, _, err = r.ResendDirectAndConfiguredForPeer(t.Context(), peerErr, peerErr.session, family.IPv4Unicast)
	require.NoError(t, err)

	// Record slot revision of sharedPfx before ROUTE-REFRESH: refresh replay MUST
	// preserve the slot's revision!
	sharedKey, ok := directWithdrawKeyFor(peerErr, family.IPv4Unicast, sharedNLRI)
	require.True(t, ok)
	revBefore, hasRev := peerErr.adjOut.slotRevision(peerErr.session, sharedKey)
	require.True(t, hasRev)

	// 1. Trigger 1 (Enhanced Route Refresh): handleRouteRefresh emits BoRR -> routes -> EoRR.
	startOff := len(connErr.written())
	rrBody := []byte{0, 1, 0, 1}
	require.NoError(t, peerErr.session.handleRouteRefresh(rrBody))

	labels := refreshWireLabels(t, connErr.written()[startOff:])
	require.GreaterOrEqual(t, len(labels), 3)
	assert.Equal(t, "borr", labels[0], "Enhanced Route Refresh must open with BoRR")
	assert.Equal(t, "eorr", labels[len(labels)-1], "Enhanced Route Refresh must close with EoRR")
	assert.False(t, peerErr.session.hasEngineRefreshPending(family.IPv4Unicast), "EoRR must clear engine refresh pending")

	bodies := updateBodies(t, connErr.written()[startOff:])
	var seenPrefixes []netip.Prefix
	sharedNextHops := 0
	for _, b := range bodies {
		for _, pfx := range updatePrefixes(t, b, false) {
			seenPrefixes = append(seenPrefixes, pfx)
			if pfx == sharedPfx {
				nh, present := bodyPathAttr(t, b, 3)
				require.True(t, present)
				assert.Equal(t, []byte{192, 0, 2, 99}, nh, "direct route must win over configured static route on shared prefix")
				sharedNextHops++
			}
		}
	}
	assert.Equal(t, 1, sharedNextHops, "shared prefix must be sent once as the direct route, never overwritten by configured")
	assert.Contains(t, seenPrefixes, staticOnlyPfx)
	assert.Contains(t, seenPrefixes, defaultPfx)
	assert.Contains(t, seenPrefixes, directOnlyPfx)
	assert.NotContains(t, seenPrefixes, withdrawnPfx, "withdrawn direct route must be omitted")

	revAfter, _ := peerErr.adjOut.slotRevision(peerErr.session, sharedKey)
	assert.Equal(t, revBefore, revAfter, "ROUTE-REFRESH replay must preserve slot revision")

	// 2. Without Enhanced Route Refresh: routes are sent with NO BoRR/EoRR.
	require.NoError(t, peerPlain.session.handleRouteRefresh(rrBody))
	plainLabels := refreshWireLabels(t, connPlain.written())
	assert.NotContains(t, plainLabels, "borr")
	assert.NotContains(t, plainLabels, "eorr")
	assert.NotEmpty(t, plainLabels)

	// 3. Policy denial during refresh withdraws held route.
	rejectAll, err := filterapi.NewPolicy(nil, policy.FinalReject)
	require.NoError(t, err)
	peerErr.settings.ExportPolicy = rejectAll
	peerErr.refreshForwardFacts()
	denyOff := len(connErr.written())
	require.NoError(t, peerErr.session.handleRouteRefresh(rrBody))
	denyBodies := updateBodies(t, connErr.written()[denyOff:])
	var deniedWithdrawn []netip.Prefix
	for _, b := range denyBodies {
		deniedWithdrawn = append(deniedWithdrawn, updateWithdrawnPrefixes(t, b)...)
	}
	assert.Contains(t, deniedWithdrawn, sharedPfx, "export policy denial during refresh must withdraw held direct route")

	// Restore accept policy: empty slot must announce fresh!
	peerErr.settings.ExportPolicy = acceptAll
	peerErr.refreshForwardFacts()
	restoreOff := len(connErr.written())
	resent, refused, peerCount, err := (&reactorAPIAdapter{r: r}).ResendRIBFromDisabledPeers(t.Context(), "*")
	require.NoError(t, err)
	assert.Equal(t, 2, peerCount, "only the two rib-from-disable peers must be resent")
	assert.Equal(t, 0, refused)
	assert.Greater(t, resent, 0)
	assert.Empty(t, connNormal.written(), "non-rib-from-disable peer must be untouched")
	restoredBodies := updateBodies(t, connErr.written()[restoreOff:])
	var restoredPrefixes []netip.Prefix
	for _, b := range restoredBodies {
		restoredPrefixes = append(restoredPrefixes, updatePrefixes(t, b, false)...)
	}
	assert.Contains(t, restoredPrefixes, sharedPfx, "previously policy-denied route must announce fresh once policy permits again")

	// 4. A-9 forward/relay guard:
	// Non-explicit senders (including OperatorSender and a generic process) are
	// blocked from forwarding/relaying to a rib-from-disable peer, while an
	// explicit dissemination owner IS permitted.
	srcPeer, _ := setupRIBFromDisableRefreshPeer(t, "192.0.2.50", false, acceptAll)
	srcPeer.reactor = r
	srcPeer.state.Store(int32(PeerStateEstablished))
	srcPeer.sourcePolicyEpoch.Store(1)
	srcPeer.advanceForwardGeneration()
	require.NoError(t, srcPeer.session.captureSourceReceipt(srcPeer, &sourceReceipts))
	t.Cleanup(srcPeer.session.closeSourceReceipt)
	r.peers[srcPeer.settings.PeerKey()] = srcPeer

	rsEndpoint := pluginserver.BusParticipantInput{
		Path:         plugin.EndpointPath("bgp-rs"),
		EndpointName: "bgp-rs",
		Sends:        testAllBGPSendDecls(),
		Receives:     testAllBGPReceiveDecls(),
	}
	otherEndpoint := pluginserver.BusParticipantInput{
		Path:         plugin.EndpointPath("other-fwd"),
		EndpointName: "other-fwd",
		Sends:        testAllBGPSendDecls(),
		Receives:     testAllBGPReceiveDecls(),
	}
	g2 := buildTestRIBFromDisableGraph(t, []*Peer{peerErr, peerNormal, srcPeer}, map[string]bool{
		peerErr.addrString: true,
	}, rsEndpoint, otherEndpoint)
	r.SetDeliveryGraph(g2)

	// Mark bgp-rs as explicit owner of peerErr via DisseminationOwner.
	rsOwner, err := g2.ResolveDisseminationOwner(peerErr.addrString, SelectedDisseminationRole, []pluginserver.DisseminationProcess{
		{
			Name:   "bgp-rs",
			Claims: []string{SelectedDisseminationRole},
			Declarations: []rpc.DisseminationDecl{{
				Namespace:          "bgp",
				Role:               SelectedDisseminationRole,
				SourceReceive:      []string{"update-received", "state"},
				DestinationReceive: []string{"state"},
				DestinationSend:    []string{"update"},
			}},
		},
	})
	require.NoError(t, err)
	require.True(t, rsOwner.Explicit())
	peerErr.settings.DisseminationOwner = rsOwner

	// OperatorSender blocked on rib-from-disable peer.
	okOp, ribBlockedOp := peerErr.mayForwardOrRelay(announceOrigin(plugin.OperatorSender()))
	assert.False(t, okOp)
	assert.True(t, ribBlockedOp)

	// Non-explicit process blocked on rib-from-disable peer even with bus send grant.
	okOther, ribBlockedOther := peerErr.mayForwardOrRelay(announceOrigin(plugin.SenderOf(keytest.Default("other-fwd"))))
	assert.False(t, okOther)
	assert.True(t, ribBlockedOther)

	// Explicit owner permitted on rib-from-disable peer.
	okRS, ribBlockedRS := peerErr.mayForwardOrRelay(announceOrigin(plugin.SenderOf(keytest.Default("bgp-rs"))))
	assert.True(t, okRS)
	assert.False(t, ribBlockedRS)

	// Verify ForwardUpdate, ForwardUpdatesDirect, and RelayStoredRoute enforce the guard.
	adapter := &reactorAPIAdapter{r: r}
	rawBody := []byte{
		0, 0, // withdrawn len 0
		0, 14, // path attr len 14
		0x40, 1, 1, 0, // ORIGIN IGP
		0x40, 2, 0, // AS_PATH empty
		0x40, 3, 4, 192, 0, 2, 50, // NEXT_HOP
		24, 203, 0, 113, // NLRI 203.0.113.0/24
	}
	const updateID uint64 = 9001
	wu := wireu.NewWireUpdate(rawBody, srcPeer.session.recvCtxID)
	wu.SetSourceID(srcPeer.SourceID())
	wu.SetMessageID(updateID)
	r.recentUpdates.Add(&ReceivedUpdate{
		WireUpdate:         wu,
		SourcePeerIP:       srcPeer.Settings().Address,
		SourceOwner:        srcPeer.sourceOwner,
		SourceReceipt:      srcPeer.session.sourceReceiptID(),
		SourcePolicyEpoch:  srcPeer.sourcePolicyEpoch.Load(),
		receivedPeer:       srcPeer,
		receivedGeneration: srcPeer.forwardGeneration.Load(),
		ReceivedAt:         time.Now(),
	})
	selErr := selector.ParseDefault(peerErr.addrString)
	err = adapter.ForwardUpdate(selErr, updateID, "", plugin.SenderOf(keytest.Default("other-fwd")))
	require.ErrorIs(t, err, errSendNotPermitted)

	err = adapter.ForwardUpdatesDirect([]uint64{updateID}, []netip.AddrPort{peerErr.Settings().PeerKey()}, "", plugin.SenderOf(keytest.Default("other-fwd")))
	require.ErrorIs(t, err, errSendNotPermitted)

	stored := []rpc.StoredRoute{{
		SourcePeer:    srcPeer.addrString,
		SourceOwner:   srcPeer.sourceOwner,
		SourceReceipt: srcPeer.session.sourceReceiptID(),
		Family:        family.IPv4Unicast.String(),
		NLRIHex:       hex.EncodeToString([]byte{24, 203, 0, 113}),
		AttrHex:       hex.EncodeToString(rawBody[4:18]),
		NextHopHex:    hex.EncodeToString([]byte{192, 0, 2, 50}),
		NLRIFraming:   rpc.NLRIFramingPrefixOnly,
	}}
	err = adapter.RelayStoredRoute(peerErr.Settings().Address, stored, plugin.SenderOf(keytest.Default("other-fwd")))
	require.ErrorIs(t, err, errSendNotPermitted)
}

// TestReadvertisePassRebuildsDirectRowsForRIBFromDisabledPeer proves C-14
// condition-flip rebuild: for a peer with `rib from disable`,
// runExplicitReadvertisePass rebuilds standing direct rows carrying each slot's
// stored sent receipt with ReplayNone (advancing revision while preserving
// directHeld), without calling bgp-rib refeed-local.
//
// VALIDATES: condition-flip direct rebuild with ReplayNone and advancing revision.
// PREVENTS: condition flips dropping or skipping direct rows on rib-from-disable
// peers where bgp-rib does not feed the peer.
func TestReadvertisePassRebuildsDirectRowsForRIBFromDisabledPeer(t *testing.T) {
	acceptAll, err := filterapi.NewPolicy(nil, policy.FinalAccept)
	require.NoError(t, err)

	peer, conn := newInitialSyncPeer(t, true, family.IPv6Unicast)
	peer.settings.Address = netip.MustParseAddr("2001:db8::2")
	peer.addrString = "2001:db8::2"
	peer.settings.LocalAddress = netip.MustParseAddr("2001:db8::1")
	peer.settings.ExportPolicy = acceptAll
	peer.sourceOwner = 88
	peer.session.settings = peer.settings
	peer.session.doctorPeer = peer
	peer.session.egressRouteFilter = peer.egressGate(peer.session)
	peer.session.egressFinalAccepts = func(kind filterapi.ExportKind) bool {
		facts := peer.forwardFacts()
		return facts.exportPolicy.AcceptsExportAtEnd(facts.isEBGP, kind)
	}
	writer := &observedBGPWriter{session: peer.session, writer: conn}
	peer.session.wireWriter = writer
	peer.session.bufWriter = bufio.NewWriter(writer)
	peer.session.proposal = preparedOpenForTest(peer.session, &message.Open{Version: 4, MyAS: 65000, HoldTime: 90, BGPIdentifier: 1})
	peer.session.peerOpen = &message.Open{Version: 4, MyAS: 65001, HoldTime: 90, BGPIdentifier: 2}
	peer.session.negotiateWith(
		[]capability.Capability{
			&capability.Multiprotocol{AFI: family.AFIIPv6, SAFI: family.SAFIUnicast},
			&capability.ASN4{ASN: 65000},
		},
		[]capability.Capability{
			&capability.Multiprotocol{AFI: family.AFIIPv6, SAFI: family.SAFIUnicast},
			&capability.ASN4{ASN: 65001},
		},
	)
	peer.negotiated.Store(NewNegotiatedCapabilities(peer.session.negotiated))
	peer.session.sendingInitialRoutes.Store(0)
	peer.session.initialReplay.Store(601)
	peer.establishedSession.Store(peer.session)
	peer.setEncodingContexts(peer.session.negotiated)

	r := New(&Config{LocalAS: 65000})
	peer.reactor = r
	r.peers[peer.settings.PeerKey()] = peer
	r.SetDeliveryGraph(buildTestRIBFromDisableGraph(t, []*Peer{peer}, map[string]bool{peer.addrString: true}))

	lifetime, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("script-v6")), lifetime.Done(), nil)
	require.NoError(t, err)

	v6Pfx := netip.MustParsePrefix("2001:db8:100::/48")
	v6NLRI := nlri.NewINET(family.IPv6Unicast, v6Pfx, 0, false)
	batch := bgptypes.NLRIBatch{
		Family:  family.IPv6Unicast,
		NLRIs:   []nlri.NLRI{v6NLRI},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("2001:db8::1")),
	}
	builds := captureDirectOriginBuilds(&batch)
	r.directOrigins.record(owner, peer, v6NLRI, builds[0])

	// First advertise so the slot holds a directHeld entry with a nonzero revision.
	entries := r.directOrigins.snapshotPeer(peer, family.IPv6Unicast)
	_, _, err = peer.sendDirectOriginEntries(t.Context(), peer.session, peer.negotiated.Load(), entries, false, bgptypes.ReplayNone)
	require.NoError(t, err)

	slotKey, ok := directWithdrawKeyFor(peer, family.IPv6Unicast, v6NLRI)
	require.True(t, ok)
	revBefore, hasRev := peer.adjOut.slotRevision(peer.session, slotKey)
	require.True(t, hasRev)

	var replayFlags []bgptypes.ReplayKind
	peer.session.onMessageReceived = func(_ *Session, _ netip.Addr, kind msgtype.MessageType, _ []byte, _ *wireu.WireUpdate, _ bgpctx.ContextID, dir rpc.MessageDirection, _ BufHandle, meta map[string]any, _ string, _ uint64) bool {
		if dir == rpc.DirectionSent && kind == msgtype.TypeUPDATE {
			replayFlags = append(replayFlags, metaReplayKind(meta))
		}
		return false
	}

	beforeLen := len(conn.written())
	peer.runExplicitReadvertisePass(t.Context(), t.Context(), peer.session, peer.negotiated.Load(), []family.Family{family.IPv6Unicast}, "88", "601")

	assert.Greater(t, len(conn.written()), beforeLen, "condition-flip pass must emit rebuilt direct IPv6 route")
	require.NotEmpty(t, replayFlags)
	assert.Equal(t, bgptypes.ReplayNone, replayFlags[0], "condition-flip direct rebuild must carry ReplayNone")

	revAfter, _ := peer.adjOut.slotRevision(peer.session, slotKey)
	assert.Greater(t, revAfter, revBefore, "ReplayNone Expected write must advance slot revision")
	peer.adjOut.mu.Lock()
	assert.True(t, peer.adjOut.routes[slotKey].directHeld, "directHeld must be preserved across Expected rebuild")
	peer.adjOut.mu.Unlock()
}

// updateWithdrawnPrefixes decodes withdrawn IPv4 unicast prefixes from an
// UPDATE body for test assertions.
func updateWithdrawnPrefixes(t *testing.T, body []byte) []netip.Prefix {
	t.Helper()
	require.GreaterOrEqual(t, len(body), 4)
	wdLen := int(body[0])<<8 | int(body[1])
	require.GreaterOrEqual(t, len(body), 2+wdLen)
	wd := body[2 : 2+wdLen]
	var out []netip.Prefix
	for len(wd) > 0 {
		bits := int(wd[0])
		octets := (bits + 7) / 8
		require.GreaterOrEqual(t, len(wd), 1+octets)
		var ip [4]byte
		copy(ip[:], wd[1:1+octets])
		out = append(out, netip.PrefixFrom(netip.AddrFrom4(ip), bits))
		wd = wd[1+octets:]
	}
	return out
}
