// Design: docs/architecture/api/architecture.md -- bus RIB exchange, runtime peer grants, and origin intake invariants.
// Related: origin_intake.go, origin_receipt.go, peer_up_delivery.go, delivery_graph.go, dissemination_snapshot.go, register_source_lease.go.
package reactor

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func testOrdinaryRIBDecls() []rpc.DisseminationDecl {
	return []rpc.DisseminationDecl{{
		Namespace:          bgpevents.Namespace,
		Role:               SelectedDisseminationRole,
		SourceReceive:      []string{"update-received", "state"},
		DestinationReceive: []string{"state", "refresh", "update-sent"},
		DestinationSend:    []string{"update"},
	}}
}

func testRIBSelectedOwner(t *testing.T, name string) plugin.SelectedOwner {
	t.Helper()
	ownerCtx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default(name)), ownerCtx.Done(), nil)
	require.NoError(t, err)
	owner, err = owner.WithConnection(nilOriginCurrentReader, ownerCtx)
	require.NoError(t, err)
	return owner
}

// startControllableOriginProvider starts an internal deciding plugin whose
// OriginIntake callback delegates to handler, returning the Server wired to f.
func startControllableOriginProvider(
	t *testing.T,
	ctx context.Context,
	f *selectedWriterFixture,
	providerName string,
	busCfg plugin.BusConfig,
	handler func(context.Context, rpc.OriginIntakeInput) (*rpc.UpdateRouteOutput, error),
) *pluginserver.Server {
	t.Helper()
	decls := testOrdinaryRIBDecls()
	started := make(chan struct{})
	require.NoError(t, registry.Register(registry.Registration{
		Name:          providerName,
		CLIHandler:    func([]string) int { return 0 },
		Sends:         testAllBGPSendDecls(),
		Receives:      testAllBGPReceiveDecls(),
		Dissemination: decls,
		RunEngine: func(conn net.Conn) int {
			decider := sdk.NewWithConn(providerName, conn)
			decider.OnOriginIntake(handler)
			decider.OnStarted(func(context.Context) error { close(started); return nil })
			if err := decider.Run(ctx, &sdk.Registration{
				Sends:         testAllBGPSendDecls(),
				Receives:      testAllBGPReceiveDecls(),
				Dissemination: decls,
			}); err != nil {
				t.Errorf("deciding plugin %s: %v", providerName, err)
				return 1
			}
			return 0
		},
	}))

	host, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		Plugins: []plugin.PluginConfig{{Name: providerName, Run: providerName, Internal: true}},
	}, f.api)
	require.NoError(t, err)
	if !busCfg.IsEmpty() {
		host.SetBusConfig(busCfg)
	}
	startOriginIntakeTestHost(t, ctx, host)
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatalf("deciding plugin %s did not start", providerName)
	}
	require.NoError(t, host.WaitForStartupComplete(ctx))

	f.api.r.api = host
	f.api.r.originReceipts, err = newOriginReceiptStore(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, f.api.r.originReceipts.close(context.Background())) })
	return host
}

// VALIDATES: A sender whose compiled bus filter carries `rib to disable` keeps
// every target peer on the direct rail for both announce and withdraw even when
// the peer has an ordinary OriginIntake-capable owner, while a sender without
// `rib to disable` still enters OriginIntake toward that same peer.
// PREVENTS: Migrated scripts with `rib to disable` entering origin intake once
// another peer feeds the RIB (Design item 1, AC-23).
func TestOfferOriginBatchKeepsRIBToDisabledSenderDirect(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	const (
		providerName = "rib-direct-sender-provider"
		scriptDirect = "script-rib-to-disable"
		scriptNormal = "script-rib-normal"
	)

	var intakeCalls atomic.Int32
	busCfg := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			scriptDirect: {
				RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable},
			},
		},
	}
	host := startControllableOriginProvider(t, ctx, f, providerName, busCfg,
		func(_ context.Context, in rpc.OriginIntakeInput) (*rpc.UpdateRouteOutput, error) {
			intakeCalls.Add(1)
			if in.Operation == rpc.OriginIntakeWithdraw {
				return &rpc.UpdateRouteOutput{Withdrawn: 1}, nil
			}
			return &rpc.UpdateRouteOutput{Admissions: []rpc.RouteAdmission{{
				Family:      in.Route.Family,
				KeyNLRI:     in.Route.KeyNLRI,
				Destination: in.Destination,
				PeerOwner:   in.PeerOwner,
				Generation:  in.OriginReceipt,
				Outcome:     rpc.RouteAdmissionRetained,
				Disposition: rpc.RouteAdmissionSuppressedSelection,
			}}}, nil
		},
	)

	sourceBus := testBusSourceLease(providerName)
	destBus := testBusBlockForGrants(
		testPeerEndpointGrant{Name: providerName, Receive: []string{"state", "refresh", "update-sent"}, Send: []string{"update"}},
		testPeerEndpointGrant{Name: scriptDirect, Send: []string{"update"}},
		testPeerEndpointGrant{Name: scriptNormal, Send: []string{"update"}},
	)
	f.peer.settings.Bus = destBus

	deliveryPeers := []pluginserver.DeliveryPeer{
		testDeliveryPeer("192.0.2.79", "", sourceBus),
		testDeliveryPeer(f.peer.addrString, "", destBus),
	}
	scriptDirectInput := testBusEndpointAll(scriptDirect)
	scriptDirectInput.RIB = plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable}
	require.NoError(t, host.UpdateDeliveryGraphWithEndpoints(
		bgpevents.Namespace,
		deliveryPeers,
		buildTestEndpointInputsForPeers(deliveryPeers, host, []pluginserver.BusParticipantInput{
			testBusEndpointAll(providerName),
			scriptDirectInput,
			testBusEndpointAll(scriptNormal),
		}),
	))
	require.True(t, host.DeliveryGraph().SenderRIBToDisabled(scriptDirect))
	require.False(t, host.DeliveryGraph().SenderRIBToDisabled(scriptNormal))

	configured, err := host.ResolveDisseminationOwnerForPeer(testDeliveryPeer(f.peer.addrString, "", destBus), SelectedDisseminationRole)
	require.NoError(t, err)
	require.Equal(t, providerName, configured.Name())
	f.peer.settings.DisseminationOwner = configured
	f.peer.refreshForwardFacts()

	directSender := plugin.SenderOf(keytest.Default(scriptDirect))
	normalSender := plugin.SenderOf(keytest.Default(scriptNormal))
	directOwner := testRIBSelectedOwner(t, scriptDirect)
	normalOwner := testRIBSelectedOwner(t, scriptNormal)

	batchDirect := participantBatch("10.10.0.0/24", "192.0.2.9", directOwner)
	var out rpc.UpdateRouteOutput
	directRails, err := f.api.offerOriginBatch(ctx, &batchDirect, directSender, []*Peer{f.peer}, rpc.OriginIntakeAnnounce, &out)
	require.NoError(t, err)
	assert.Equal(t, []*Peer{f.peer}, directRails.direct, "sender with rib to disable must keep peer on direct rail for announce")
	assert.Zero(t, intakeCalls.Load(), "sender with rib to disable must not invoke OriginIntake on announce")

	directRails, err = f.api.offerOriginBatch(ctx, &batchDirect, directSender, []*Peer{f.peer}, rpc.OriginIntakeWithdraw, &out)
	require.NoError(t, err)
	assert.Equal(t, []*Peer{f.peer}, directRails.direct, "sender with rib to disable must keep peer on direct rail for withdraw")
	assert.Zero(t, intakeCalls.Load(), "sender with rib to disable must not invoke OriginIntake on withdraw")

	batchNormal := participantBatch("10.10.1.0/24", "192.0.2.9", normalOwner)
	normalRails, err := f.api.offerOriginBatch(ctx, &batchNormal, normalSender, []*Peer{f.peer}, rpc.OriginIntakeAnnounce, &out)
	require.NoError(t, err)
	assert.Empty(t, normalRails.direct, "sender without rib to disable must route ordinary destination through OriginIntake")
	assert.Equal(t, int32(1), intakeCalls.Load())
}

// VALIDATES: Concurrent identical offers on the origin-intake rail join the
// single in-flight OriginIntake RPC without invalidating or withdrawing it;
// canceling one waiter while another stays attached does not cancel or
// compensate the shared RPC; a different build still replaces the prior offer.
// PREVENTS: Cluster 4 spurious withdrawals when an identical route is offered
// twice concurrently (AC-5, AC-11).
func TestOfferOriginRepeatJoinsInFlightOffer(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	const providerName = "origin-repeat-join-provider"

	var (
		mu             sync.Mutex
		announceCalls  int
		withdrawCalls  int
		firstEntered   = make(chan struct{})
		releaseFirst   = make(chan struct{})
		firstEnteredOK bool
		blockAnnounce  = true
	)

	host := startControllableOriginProvider(t, ctx, f, providerName, plugin.BusConfig{},
		func(callCtx context.Context, in rpc.OriginIntakeInput) (*rpc.UpdateRouteOutput, error) {
			mu.Lock()
			if in.Operation == rpc.OriginIntakeWithdraw {
				withdrawCalls++
				mu.Unlock()
				return &rpc.UpdateRouteOutput{Withdrawn: 1}, nil
			}
			announceCalls++
			shouldBlock := blockAnnounce && announceCalls == 1
			if shouldBlock && !firstEnteredOK {
				firstEnteredOK = true
				close(firstEntered)
			}
			mu.Unlock()

			if shouldBlock {
				select {
				case <-releaseFirst:
				case <-callCtx.Done():
					return nil, callCtx.Err()
				}
			}
			return &rpc.UpdateRouteOutput{
				Announced: 1,
				Admissions: []rpc.RouteAdmission{{
					Family:      in.Route.Family,
					KeyNLRI:     in.Route.KeyNLRI,
					Destination: in.Destination,
					PeerOwner:   in.PeerOwner,
					Generation:  in.OriginReceipt,
					Outcome:     rpc.RouteAdmissionRetained,
					Disposition: rpc.RouteAdmissionSelected,
				}},
			}, nil
		},
	)

	destBus := testBusSelectedDest(providerName)
	host.UpdateDeliveryGraph(bgpevents.Namespace, []pluginserver.DeliveryPeer{
		testDeliveryPeer("192.0.2.79", "", testBusSourceLease(providerName)),
		testDeliveryPeer(f.peer.addrString, "", destBus),
	})
	f.peer.settings.Bus = destBus
	configured, err := host.ResolveDisseminationOwnerForPeer(testDeliveryPeer(f.peer.addrString, "", destBus), SelectedDisseminationRole)
	require.NoError(t, err)
	f.peer.settings.DisseminationOwner = configured
	f.peer.refreshForwardFacts()

	srcCtx, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	batchA := bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("10.20.0.0/24"), 0, false)},
		NextHop: bgptypes.NewNextHopSelf(),
		Wire:    attribute.NewAttributesWire([]byte{64, 1, 1, 0}, srcCtx),
	}

	// Sub-scenario 1 & 2: Two identical concurrent offers; waiter 1 cancels while
	// waiter 2 remains attached -> 1 RPC, 0 withdrawals, waiter 2 succeeds.
	ctx1, cancel1 := context.WithCancel(ctx)
	defer cancel1()

	type callResult struct {
		out *rpc.UpdateRouteOutput
		err error
	}
	res1Ch := make(chan callResult, 1)
	res2Ch := make(chan callResult, 1)

	go func() {
		out, callErr := f.api.AnnounceNLRIBatchResult(ctx1, selector.ParseDefault(f.peer.addrString), batchA, plugin.OperatorSender())
		res1Ch <- callResult{out: out, err: callErr}
	}()

	select {
	case <-firstEntered:
	case <-ctx.Done():
		t.Fatal("first offer did not reach provider")
	}

	go func() {
		out, callErr := f.api.AnnounceNLRIBatchResult(ctx, selector.ParseDefault(f.peer.addrString), batchA, plugin.OperatorSender())
		res2Ch <- callResult{out: out, err: callErr}
	}()

	// Wait until waiter 2 attaches to the single in-flight offer.
	require.Eventually(t, func() bool {
		store := f.api.r.originReceipts
		store.mu.Lock()
		defer store.mu.Unlock()
		for _, rec := range store.current {
			if rec.inFlight != nil {
				rec.inFlight.mu.Lock()
				w := rec.inFlight.waiters
				rec.inFlight.mu.Unlock()
				if w == 2 {
					return true
				}
			}
		}
		return false
	}, 2*time.Second, 5*time.Millisecond, "second identical offer must attach to in-flight offer")

	// Cancel waiter 1 while waiter 2 stays attached; the shared RPC context must
	// remain live and zero withdrawals must occur.
	cancel1()
	require.Eventually(t, func() bool {
		store := f.api.r.originReceipts
		store.mu.Lock()
		defer store.mu.Unlock()
		for _, rec := range store.current {
			if rec.inFlight != nil {
				rec.inFlight.mu.Lock()
				w := rec.inFlight.waiters
				rec.inFlight.mu.Unlock()
				if w == 1 && rec.inFlight.ctx.Err() == nil {
					return true
				}
			}
		}
		return false
	}, 2*time.Second, 5*time.Millisecond, "canceling waiter 1 must leave shared offer context live for waiter 2")

	close(releaseFirst)

	res2 := <-res2Ch
	require.NoError(t, res2.err, "waiter 2 must succeed after waiter 1 detached")
	require.NotNil(t, res2.out)
	assert.Equal(t, uint32(1), res2.out.Announced)

	res1 := <-res1Ch
	require.ErrorIs(t, res1.err, context.Canceled, "detached waiter 1 must receive its own context error")

	mu.Lock()
	assert.Equal(t, 1, announceCalls, "two identical concurrent offers must invoke OriginIntake exactly once")
	assert.Equal(t, 0, withdrawCalls, "repeat join must trigger zero withdrawals")
	blockAnnounce = false
	mu.Unlock()

	// Sub-scenario 3: Different build value replaces the prior contribution.
	batchB := batchA
	batchB.Wire = attribute.NewAttributesWire([]byte{64, 1, 1, 1}, srcCtx)
	resDiff, err := f.api.AnnounceNLRIBatchResult(ctx, selector.ParseDefault(f.peer.addrString), batchB, plugin.OperatorSender())
	require.NoError(t, err)
	require.NotNil(t, resDiff)
	require.Len(t, resDiff.Admissions, 1)
	assert.NotEqual(t, res2.out.Admissions[0].Generation, resDiff.Admissions[0].Generation, "different build must issue a replacement receipt")

	mu.Lock()
	assert.Equal(t, 2, announceCalls)
	mu.Unlock()
}

// VALIDATES: An origin offer toward an Established peer waits until the
// deciding process acknowledges that session's UP state, unblocks immediately
// if the session ends, skips waiting when the caller is itself inside
// deliverPeerState, and skips waiting when the peer is not Established.
// PREVENTS: Cluster 7 race where an offer returns retained/0 announcements
// before the deciding process has admitted the Established session (AC-12).
func TestOfferOriginWaitsForOwnerPeerUpDelivery(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	const (
		providerName = "origin-peerup-wait-provider"
		watchdogName = "origin-peerup-watchdog"
	)

	var intakeCalls atomic.Int32
	intakeEntered := make(chan struct{}, 4)

	host := startControllableOriginProvider(t, ctx, f, providerName, plugin.BusConfig{},
		func(_ context.Context, in rpc.OriginIntakeInput) (*rpc.UpdateRouteOutput, error) {
			intakeCalls.Add(1)
			intakeEntered <- struct{}{}
			return &rpc.UpdateRouteOutput{
				Announced: 1,
				Admissions: []rpc.RouteAdmission{{
					Family:      in.Route.Family,
					KeyNLRI:     in.Route.KeyNLRI,
					Destination: in.Destination,
					PeerOwner:   in.PeerOwner,
					Generation:  in.OriginReceipt,
					Outcome:     rpc.RouteAdmissionRetained,
					Disposition: rpc.RouteAdmissionSelected,
				}},
			}, nil
		},
	)

	destBus := testBusBlockForGrants(
		testPeerEndpointGrant{Name: providerName, Receive: []string{"state", "refresh", "update-sent"}, Send: []string{"update"}},
		testPeerEndpointGrant{Name: watchdogName, Send: []string{"update"}},
	)
	deliveryPeers := []pluginserver.DeliveryPeer{
		testDeliveryPeer("192.0.2.79", "", testBusSourceLease(providerName)),
		testDeliveryPeer(f.peer.addrString, "", destBus),
	}
	require.NoError(t, host.UpdateDeliveryGraphWithEndpoints(
		bgpevents.Namespace,
		deliveryPeers,
		buildTestEndpointInputsForPeers(deliveryPeers, host, []pluginserver.BusParticipantInput{
			testBusEndpointAll(providerName),
			testBusEndpointAll(watchdogName),
		}),
	))
	f.peer.settings.Bus = destBus
	configured, err := host.ResolveDisseminationOwnerForPeer(testDeliveryPeer(f.peer.addrString, "", destBus), SelectedDisseminationRole)
	require.NoError(t, err)
	f.peer.settings.DisseminationOwner = configured
	f.peer.refreshForwardFacts()

	srcCtx, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	batch := bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("10.30.0.0/24"), 0, false)},
		NextHop: bgptypes.NewNextHopSelf(),
		Wire:    attribute.NewAttributesWire([]byte{64, 1, 1, 0}, srcCtx),
	}

	// Open peer-up delivery on the Established session so offers must wait for
	// providerName to acknowledge UP.
	delivery := f.peer.session.openPeerUpDelivery()
	defer delivery.finish()

	// Case 1: Sender inside BeginPeerUpDelivery skips wait (no deadlock for
	// plugins announcing synchronously from handleStateUp).
	f.peer.session.pluginReadiness.BeginPeerUpDelivery(watchdogName)
	wdOwner := testRIBSelectedOwner(t, watchdogName)
	wdBatch := participantBatch("10.30.1.0/24", "192.0.2.9", wdOwner)
	outWD, err := f.api.AnnounceNLRIBatchResult(ctx, selector.ParseDefault(f.peer.addrString), wdBatch, plugin.SenderOf(keytest.Default(watchdogName)))
	require.NoError(t, err)
	assert.Equal(t, uint32(1), outWD.Announced)
	<-intakeEntered
	f.peer.session.pluginReadiness.EndPeerUpDelivery(watchdogName)

	// Case 2: External/operator offer blocks until AcknowledgeProcessPeerUp(owner).
	doneCh := make(chan error, 1)
	go func() {
		_, callErr := f.api.AnnounceNLRIBatchResult(ctx, selector.ParseDefault(f.peer.addrString), batch, plugin.OperatorSender())
		doneCh <- callErr
	}()

	// Verify it is waiting and has not entered OriginIntake yet.
	require.Eventually(t, func() bool {
		r := &f.peer.session.pluginReadiness
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.waiters[providerName] != nil
	}, 2*time.Second, 5*time.Millisecond, "offer must register a waiter for deciding process peer-up")
	select {
	case <-intakeEntered:
		t.Fatal("offer reached OriginIntake before deciding process acknowledged peer-up")
	default:
	}

	f.peer.session.pluginReadiness.AcknowledgeProcessPeerUp(providerName)
	require.NoError(t, <-doneCh)
	<-intakeEntered

	// Case 3: Direct WaitProcessPeerUp returns nil immediately when sessionDone closes.
	var fresh sessionPluginReadiness
	sessDone := make(chan struct{})
	waitErrCh := make(chan error, 1)
	go func() {
		waitErrCh <- fresh.WaitProcessPeerUp(ctx, providerName, sessDone)
	}()
	require.Eventually(t, func() bool {
		fresh.mu.Lock()
		defer fresh.mu.Unlock()
		return fresh.waiters[providerName] != nil
	}, 2*time.Second, 5*time.Millisecond)
	close(sessDone)
	require.NoError(t, <-waitErrCh, "WaitProcessPeerUp must unblock cleanly on session end")

	// Case 4: Peer that is not Established skips wait and offers directly.
	r := &f.peer.session.pluginReadiness
	r.mu.Lock()
	r.acked = nil
	r.waiters = nil
	r.mu.Unlock()
	f.peer.setState(PeerStateStopped)
	outDown, err := f.api.AnnounceNLRIBatchResult(ctx, selector.ParseDefault(f.peer.addrString), batch, plugin.OperatorSender())
	require.NoError(t, err)
	assert.Equal(t, uint32(1), outDown.Announced)
	<-intakeEntered
}

// VALIDATES: One node set drives dissemination owner resolution across load,
// reload, live delivery graph (including source-only dynamic group templates),
// and runtime peer add/remove; dynamic creation/removal re-resolves running
// peers and updates affected peers; script-created peer with `rib to disable`
// leaves running peers' owners unchanged; state projection carries
// RIBFromDisable and RIBToDisable.
// PREVENTS: Split-brain owner resolution between settings and session snapshots
// (Design items 6, 8, 9; AC-14, AC-25).
func TestOwnersResolvedOverOneNodeSet(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	const (
		providerName = "one-node-set-provider"
		scriptName   = "one-node-set-script"
	)
	decls := testOrdinaryRIBDecls()
	require.NoError(t, registry.Register(registry.Registration{
		Name:          providerName,
		CLIHandler:    func([]string) int { return 0 },
		Sends:         testAllBGPSendDecls(),
		Receives:      testAllBGPReceiveDecls(),
		Dissemination: decls,
		RunEngine:     func(net.Conn) int { return 0 },
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name:       scriptName,
		CLIHandler: func([]string) int { return 0 },
		Sends:      testAllBGPSendDecls(),
		Receives:   testAllBGPReceiveDecls(),
		RunEngine:  func(net.Conn) int { return 0 },
	}))

	peerAAddr := netip.MustParseAddr("192.0.2.10")
	peerBAddr := netip.MustParseAddr("192.0.2.11")
	busCfg := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			scriptName: {
				RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable},
			},
		},
		Participants: map[string]plugin.BusParticipantOverride{
			"/bgp/peer/peer-a": {
				Path:  "/bgp/peer/peer-a",
				Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable}},
			},
			"/bgp/peer/peer-b": {
				Path:  "/bgp/peer/peer-b",
				Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBDisable}},
			},
		},
	}

	host, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		Plugins: []plugin.PluginConfig{
			{Name: providerName, Run: providerName, Internal: true},
			{Name: scriptName, Run: scriptName, Internal: true},
		},
	}, nil)
	require.NoError(t, err)
	host.SetBusConfig(busCfg)

	r := New(&Config{LocalAS: 65001, RouterID: 0x01010101})
	r.api = host
	r.SetTreeReloadFunc(func(tree map[string]any) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
		bgp, _ := tree["bgp"].(map[string]any)
		peersMap, _ := bgp["peer"].(map[string]any)
		var out []*PeerSettings
		for name, raw := range peersMap {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			addr, ok := peerEntryRemoteAddr(m)
			if !ok {
				continue
			}
			out = append(out, &PeerSettings{
				Name:     name,
				Address:  addr,
				LocalAS:  65001,
				PeerAS:   65002,
				RouterID: 0x01010101,
			})
		}
		return out, Globals{LocalAS: 65001, RouterID: 0x01010101}, nil, nil
	})

	peerASettings := &PeerSettings{Name: "peer-a", Address: peerAAddr, LocalAS: 65001, PeerAS: 65002, RouterID: 0x01010101}
	peerBSettings := &PeerSettings{Name: "peer-b", Address: peerBAddr, LocalAS: 65001, PeerAS: 65002, RouterID: 0x01010101}
	require.NoError(t, r.AddPeer(peerASettings))
	require.NoError(t, r.AddPeer(peerBSettings))

	r.mu.Lock()
	r.publishDeliveryGraphLocked()
	r.mu.Unlock()

	// Part 1: All peers have `rib to disable` -> no ordinary owner.
	peerA := r.peers[peerASettings.PeerKey()]
	peerB := r.peers[peerBSettings.PeerKey()]
	snapA := peerA.buildDisseminationSnapshot(nil, peerA.settingsSnapshot())
	require.NoError(t, snapA.err)
	assert.False(t, snapA.owner.IsSet(), "with all peers rib-to-disable, peer-a has no ordinary owner")
	assert.True(t, snapA.ribToDisable)
	assert.False(t, snapA.ribFromDisable)

	snapB := peerB.buildDisseminationSnapshot(nil, peerB.settingsSnapshot())
	require.NoError(t, snapB.err)
	assert.False(t, snapB.owner.IsSet())
	assert.True(t, snapB.ribToDisable)
	assert.True(t, snapB.ribFromDisable)

	// Verify boundPeerInfo and selectedDestinationStateForSession project
	// RIBFromDisable and RIBToDisable even when no ordinary owner is set.
	sessB := &Session{settings: peerB.settings}
	sessB.initialReplay.Store(77)
	peerB.mu.Lock()
	peerB.session = sessB
	peerB.mu.Unlock()
	peerB.establishedSession.Store(sessB)
	peerB.refreshForwardFacts()
	infoB := boundPeerInfo(peerB, sessB)
	assert.Equal(t, uint64(77), infoB.DestinationSession)
	assert.Empty(t, infoB.SelectedOwner)
	assert.True(t, infoB.RIBFromDisable)
	assert.True(t, infoB.RIBToDisable)

	// Part 2: Dynamic group template as sole source -> live graph publishes it
	// as SourceOnly so peer-a resolves providerName while peer-b (rib from
	// disable) stays unowned.
	tmplGroup := &DynamicGroupConfig{
		GroupName: "dyn-feed",
		Settings: &PeerSettings{
			GroupName: "dyn-feed",
			LocalAS:   65001,
			RouterID:  0x01010101,
		},
	}
	r.mu.Lock()
	r.dynamicGroups = []*DynamicGroupConfig{tmplGroup}
	r.publishDeliveryGraphLocked()
	r.mu.Unlock()

	snapAWithTmpl := peerA.buildDisseminationSnapshot(nil, peerA.settingsSnapshot())
	require.NoError(t, snapAWithTmpl.err)
	assert.Equal(t, providerName, snapAWithTmpl.owner.Name(), "source-only dynamic template must supply ordinary owner in live graph")
	assert.Empty(t, host.DeliveryGraph().ProcessListForPeer("dynamic-group:dyn-feed"), "SourceOnly template must not become a live delivery target")

	snapBWithTmpl := peerB.buildDisseminationSnapshot(nil, peerB.settingsSnapshot())
	require.NoError(t, snapBWithTmpl.err)
	assert.False(t, snapBWithTmpl.owner.IsSet(), "rib from disable must still answer no ordinary owner even when a source exists")

	// Remove dynamic group template so we return to zero-source state.
	r.mu.Lock()
	r.dynamicGroups = nil
	r.publishDeliveryGraphLocked()
	r.mu.Unlock()

	// Part 3: Script with `rib to disable` creates a peer -> created peer
	// inherits `rib to disable`, so peer-a's owner stays unset and zero sessions restart.
	scriptPeerAddr := netip.MustParseAddr("192.0.2.20")
	require.NoError(t, r.AddDynamicPeerWithGrant(scriptPeerAddr, map[string]any{
		"connection": map[string]any{"local": map[string]any{"ip": "auto"}},
		"session":    map[string]any{"asn": map[string]any{"remote": "65003"}},
	}, scriptName, nil))
	assert.False(t, peerA.settingsSnapshot().DisseminationOwner.IsSet(), "script-created peer with rib to disable must not flip running peers' owner")
	require.NoError(t, r.RemovePeer(scriptPeerAddr))

	// Part 4: Operator creates a peer with no bus rule -> it feeds the RIB, so
	// peer-a's owner flips to providerName; reload over the unchanged configured
	// peer set includes the kept created peer and keeps providerName; RemovePeer
	// flips peer-a back to unset.
	opPeerAddr := netip.MustParseAddr("192.0.2.21")
	require.NoError(t, r.AddDynamicPeer(opPeerAddr, map[string]any{
		"connection": map[string]any{"local": map[string]any{"ip": "auto"}},
		"session":    map[string]any{"asn": map[string]any{"remote": "65004"}},
	}))
	assert.Equal(t, providerName, peerA.settingsSnapshot().DisseminationOwner.Name(), "operator-created source peer must promote running peer-a to ordinary owner")
	assert.False(t, peerB.settingsSnapshot().DisseminationOwner.IsSet(), "peer-b with rib from disable stays unowned")

	reloadCandidates := []*PeerSettings{
		{Name: "peer-a", Address: peerAAddr, LocalAS: 65001, PeerAS: 65002, RouterID: 0x01010101},
		{Name: "peer-b", Address: peerBAddr, LocalAS: 65001, PeerAS: 65002, RouterID: 0x01010101},
	}
	_, err = r.resolveDisseminationSettingsWithRIB(reloadCandidates, dynamicGroupsLoad{})
	require.NoError(t, err)
	assert.Equal(t, providerName, reloadCandidates[0].DisseminationOwner.Name(), "reload candidate resolution must include kept created peers")

	require.NoError(t, r.RemovePeer(opPeerAddr))
	assert.False(t, peerA.settingsSnapshot().DisseminationOwner.IsSet(), "removing sole source peer must revert running peer-a to no owner")
}

// VALIDATES: A peer created at run time by a bus endpoint inherits its
// creator's compiled RIB lines (when no bus rule matches its path), grants
// send access to both its creator and explicitly named endpoints while
// refusing ungranted endpoints, exposes its inherited RIB and canonical bus
// path for config save, and clears metadata on RemovePeer.
// PREVENTS: Runtime-created peers losing creator RIB policy or send scope
// (C-4, C-8, C-9; AC-6, AC-14, AC-21).
func TestCreatedPeerCarriesCreatorRIBLines(t *testing.T) {
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	const (
		creatorEP = "creator-script"
		grantedEP = "second-script"
		otherEP   = "unrelated-script"
	)

	busCfg := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			creatorEP: {
				Send: plugin.BusDirectionBlock{
					TargetsPresent: true,
					Targets:        []string{"/bgp/peer/existing"},
				},
				RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable},
			},
			grantedEP: {
				Send: plugin.BusDirectionBlock{
					TargetsPresent: true,
					Targets:        []string{"/bgp/peer/existing"},
				},
			},
			otherEP: {
				Send: plugin.BusDirectionBlock{
					TargetsPresent: true,
					Targets:        []string{"/bgp/peer/existing"},
				},
			},
		},
	}

	for _, ep := range []string{creatorEP, grantedEP, otherEP} {
		require.NoError(t, registry.Register(registry.Registration{
			Name:       ep,
			CLIHandler: func([]string) int { return 0 },
			Sends:      testAllBGPSendDecls(),
			Receives:   testAllBGPReceiveDecls(),
			RunEngine:  func(net.Conn) int { return 0 },
		}))
	}

	host, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		Plugins: []plugin.PluginConfig{
			{Name: creatorEP, Run: creatorEP, Internal: true},
			{Name: grantedEP, Run: grantedEP, Internal: true},
			{Name: otherEP, Run: otherEP, Internal: true},
		},
	}, nil)
	require.NoError(t, err)
	host.SetBusConfig(busCfg)

	r := New(&Config{LocalAS: 65001, RouterID: 0x01010101})
	r.api = host
	r.SetTreeReloadFunc(func(tree map[string]any) ([]*PeerSettings, Globals, []*DynamicGroupConfig, error) {
		bgp, _ := tree["bgp"].(map[string]any)
		peersMap, _ := bgp["peer"].(map[string]any)
		var out []*PeerSettings
		for name, raw := range peersMap {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			addr, ok := peerEntryRemoteAddr(m)
			if !ok {
				continue
			}
			out = append(out, &PeerSettings{
				Name:     name,
				Address:  addr,
				LocalAS:  65001,
				PeerAS:   65002,
				RouterID: 0x01010101,
			})
		}
		return out, Globals{LocalAS: 65001, RouterID: 0x01010101}, nil, nil
	})

	existingSettings := &PeerSettings{Name: "existing", Address: netip.MustParseAddr("192.0.2.1"), LocalAS: 65001, PeerAS: 65002, RouterID: 0x01010101}
	require.NoError(t, r.AddPeer(existingSettings))
	r.mu.Lock()
	r.publishDeliveryGraphLocked()
	r.mu.Unlock()

	createdAddr := netip.MustParseAddr("192.0.2.9")
	api := &reactorAPIAdapter{r: r}
	require.NoError(t, api.AddDynamicPeerWithGrant(createdAddr, map[string]any{
		"connection": map[string]any{"local": map[string]any{"ip": "auto"}},
		"session":    map[string]any{"asn": map[string]any{"remote": "65009"}},
	}, creatorEP, []string{grantedEP}))

	ribCfg, origin, ok := api.CreatedPeerInheritedRIB(createdAddr)
	require.True(t, ok, "script-created peer must expose inherited RIB lines")
	assert.Equal(t, plugin.BusRIBDisable, ribCfg.To)
	assert.Equal(t, plugin.BusRIBEnable, ribCfg.From)
	assert.Contains(t, origin, creatorEP)

	busPath, hasPath := api.CreatedPeerBusPath(createdAddr)
	require.True(t, hasPath)
	assert.Equal(t, "/bgp/peer/peer-192.0.2.9", busPath)

	graph := host.DeliveryGraph()
	assert.True(t, graph.PeerRIBToDisabled(createdAddr), "created peer must inherit rib to disable in compiled DeliveryGraph")
	assert.False(t, graph.PeerRIBFromDisabled(createdAddr))
	assert.True(t, graph.MaySend(createdAddr.String(), creatorEP, bgpevents.SendUpdate), "creator must be granted send access to created peer")
	assert.True(t, graph.MaySend(createdAddr.String(), grantedEP, bgpevents.SendUpdate), "named endpoint must be granted send access to created peer")
	assert.False(t, graph.MaySend(createdAddr.String(), otherEP, bgpevents.SendUpdate), "unnamed endpoint must stay refused")

	// Operator-created peer carries no inherited RIB lines.
	opAddr := netip.MustParseAddr("192.0.2.12")
	require.NoError(t, api.AddDynamicPeer(opAddr, map[string]any{
		"connection": map[string]any{"local": map[string]any{"ip": "auto"}},
		"session":    map[string]any{"asn": map[string]any{"remote": "65012"}},
	}))
	_, _, hasOpRIB := api.CreatedPeerInheritedRIB(opAddr)
	assert.False(t, hasOpRIB, "operator-created peer must not inherit RIB disable lines")
	assert.False(t, host.DeliveryGraph().PeerRIBToDisabled(opAddr))

	// Removing created peer cleans up metadata.
	require.NoError(t, api.RemovePeer(createdAddr))
	_, _, stillHas := api.CreatedPeerInheritedRIB(createdAddr)
	assert.False(t, stillHas)
}

// VALIDATES: Flipping a running peer's compiled `rib to` or `rib from` through
// central `bus { participant }` is detected as non-hot-swappable even when
// `!session.advertised.Load()`, forcing session re-establishment on reload.
// PREVENTS: C-6 trap where `effectiveBusDeliverable` hot-swaps a `rib to`
// change without restarting the session (AC-15).
func TestPeerRIBFlipForcesReloadRestart(t *testing.T) {
	peerAddr := "192.0.2.50"
	peer := testDeliveryPeer(peerAddr, "p50", plugin.BusBlock{})

	gBefore, err := pluginserver.BuildDeliveryGraph(bgpevents.Namespace, []pluginserver.DeliveryPeer{peer}, plugin.BusConfig{}, nil)
	require.NoError(t, err)
	gAfter, err := pluginserver.BuildDeliveryGraph(bgpevents.Namespace, []pluginserver.DeliveryPeer{peer}, plugin.BusConfig{
		Participants: map[string]plugin.BusParticipantOverride{
			"/bgp/peer/p50": {
				Path:  "/bgp/peer/p50",
				Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable}},
			},
		},
	}, nil)
	require.NoError(t, err)

	diff := diffEffectivePeerEdges(gBefore, gAfter, peerAddr)
	assert.True(t, diff.changed)
	assert.True(t, diff.ribChanged)

	// Unadvertised session (!advertised.Load()) must STILL require restart.
	unadvertised := &Session{}
	assert.False(t, effectiveBusDeliverable(&diff, unadvertised), "rib to flip must force session re-establishment even when nothing was advertised")

	assert.False(t, onlyReceiveOnlyBusDiffers(
		plugin.BusBlock{},
		plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable}},
	), "BusBlock.RIB change must never classify as hot-swappable")
}

// exitPolicyRecordingReactor embeds *reactorAPIAdapter to satisfy
// plugin.ReactorLifecycle while recording the keep flag passed to
// EndOriginOwnerWithPolicy by sourceGenerationCleanup.
type exitPolicyRecordingReactor struct {
	*reactorAPIAdapter
	mu     sync.Mutex
	called bool
	keep   bool
}

func (e *exitPolicyRecordingReactor) EndOriginOwnerWithPolicy(_ context.Context, _ plugin.SelectedOwner, keep bool) error {
	e.mu.Lock()
	e.called = true
	e.keep = keep
	e.mu.Unlock()
	return nil
}

// VALIDATES: sourceGenerationCleanup reads proc.KeepsOnExit() so a process
// whose runtime exit disposition is `keep` (with no static on-exit leaf)
// retains its routes on exit, while an operator's explicit `on-exit withdraw`
// overrides runtime `keep`.
// PREVENTS: Reactor exit cleanup ignoring runtime exit disposition statements
// (AC-3, AC-10).
func TestExitDispositionReadByBothCleanups(t *testing.T) {
	runCleanup := func(t *testing.T, pluginName, staticOnExit, runtimeDisp string) bool {
		t.Helper()
		snapshot := registry.Snapshot()
		t.Cleanup(func() { registry.Restore(snapshot) })

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		started := make(chan struct{})
		require.NoError(t, registry.Register(registry.Registration{
			Name:       pluginName,
			CLIHandler: func([]string) int { return 0 },
			Sends:      testAllBGPSendDecls(),
			Receives:   testAllBGPReceiveDecls(),
			RunEngine: func(conn net.Conn) int {
				p := sdk.NewWithConn(pluginName, conn)
				p.OnStarted(func(context.Context) error { close(started); return nil })
				if err := p.Run(ctx, &sdk.Registration{
					Sends:    testAllBGPSendDecls(),
					Receives: testAllBGPReceiveDecls(),
				}); err != nil {
					return 1
				}
				return 0
			},
		}))

		r := New(&Config{LocalAS: 65001, RouterID: 0x01010101})
		rec := &exitPolicyRecordingReactor{reactorAPIAdapter: &reactorAPIAdapter{r: r}}
		host, err := pluginserver.NewServer(&pluginserver.ServerConfig{
			Plugins: []plugin.PluginConfig{{
				Name:     pluginName,
				Run:      pluginName,
				Internal: true,
				OnExit:   staticOnExit,
			}},
		}, rec)
		require.NoError(t, err)
		startOriginIntakeTestHost(t, ctx, host)
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatalf("plugin %s did not start", pluginName)
		}
		require.NoError(t, host.WaitForStartupComplete(ctx))

		proc := host.ProcessManager().Get(keytest.Default(pluginName))
		require.NotNil(t, proc)
		// Capture SelectedOwner on proc so SelectedOwnerForCleanup returns true.
		_, err = proc.SelectedOwner()
		require.NoError(t, err)
		if runtimeDisp != "" {
			require.NoError(t, proc.SetExitDisposition(runtimeDisp))
		}
		sourceGenerationCleanup(host, proc)

		rec.mu.Lock()
		called, keep := rec.called, rec.keep
		rec.mu.Unlock()
		require.True(t, called, "sourceGenerationCleanup must invoke EndOriginOwnerWithPolicy")
		return keep
	}

	assert.True(t, runCleanup(t, "exit-disp-keep", "", rpc.ExitDispositionKeep), "omitted on-exit + runtime keep must pass keep=true")
	assert.False(t, runCleanup(t, "exit-disp-withdraw", "", rpc.ExitDispositionWithdraw), "omitted on-exit + runtime withdraw must pass keep=false")
	assert.False(t, runCleanup(t, "exit-disp-op-withdraw", plugin.OnExitWithdraw, rpc.ExitDispositionKeep), "operator on-exit withdraw must override runtime keep")
	assert.True(t, runCleanup(t, "exit-disp-op-keep", plugin.OnExitKeep, rpc.ExitDispositionWithdraw), "operator on-exit keep must override runtime withdraw")
}
