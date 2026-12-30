// Design: docs/architecture/core-design.md -- post-commit export policy reconciliation.
package reactor

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type exportReconcileWarnBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *exportReconcileWarnBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *exportReconcileWarnBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func captureReconcileReactorWarnings(t *testing.T) *exportReconcileWarnBuf {
	t.Helper()
	sink := &exportReconcileWarnBuf{}
	lg := slog.New(slog.NewJSONHandler(sink, &slog.HandlerOptions{Level: slog.LevelWarn}))
	prev := reactorLogger
	reactorLogger = func() *slog.Logger { return lg }
	t.Cleanup(func() { reactorLogger = prev })
	return sink
}

type exportReconcileTestBindEvents struct {
	mu      sync.Mutex
	calls   []exportPolicyEventCall
	onEvent func(context.Context, *plugin.PeerInfo, plugin.SelectedOwner, bool) error
}

type exportPolicyEventCall struct {
	peerAddr     string
	owner        string
	includeLocal bool
}

func (e *exportReconcileTestBindEvents) OnPeerBound(*plugin.PeerInfo, any, []string, []string) {}
func (e *exportReconcileTestBindEvents) OnPeerUnbound(*plugin.PeerInfo, rpc.SessionState, string, []string) {
}

func (e *exportReconcileTestBindEvents) OnPeerExportPolicy(ctx context.Context, peer *plugin.PeerInfo, owner plugin.SelectedOwner, includeLocal bool) error {
	ownerName, _ := owner.Sender().Issuer()
	e.mu.Lock()
	e.calls = append(e.calls, exportPolicyEventCall{
		peerAddr:     peer.Address.String(),
		owner:        ownerName,
		includeLocal: includeLocal,
	})
	cb := e.onEvent
	e.mu.Unlock()
	if cb != nil {
		return cb(ctx, peer, owner, includeLocal)
	}
	return nil
}

func startTestExportReconcileWorker(t *testing.T, r *Reactor) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.runExportReconcileWorker(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		awaitSignal(t, done, "exportReconcileWorker did not stop on context cancel")
	})
	return cancel
}

func newExportReconcileTxJournal(txID string) *rfc8212TxJournal {
	return &rfc8212TxJournal{
		Journal:  sdk.NewJournal(),
		txID:     txID,
		deadline: time.Now().Add(30 * time.Second),
	}
}

func updateBodyMED(t *testing.T, body []byte) (uint32, bool) {
	t.Helper()
	upd, err := message.UnpackUpdate(body)
	require.NoError(t, err)
	_, _, val, found := attribute.AttrFind(upd.PathAttributes, attribute.AttrMED)
	if !found || len(val) != 4 {
		return 0, false
	}
	return binary.BigEndian.Uint32(val), true
}

func updateBodyWithdrawnPrefixes(t *testing.T, body []byte) []netip.Prefix {
	t.Helper()
	upd, err := message.UnpackUpdate(body)
	require.NoError(t, err)
	return parseIPv4Prefixes(t, upd.WithdrawnRoutes)
}

func updateBodyAnnouncedPrefixes(t *testing.T, body []byte) []netip.Prefix {
	t.Helper()
	upd, err := message.UnpackUpdate(body)
	require.NoError(t, err)
	return parseIPv4Prefixes(t, upd.NLRI)
}

func parseIPv4Prefixes(t *testing.T, raw []byte) []netip.Prefix {
	t.Helper()
	var out []netip.Prefix
	for len(raw) > 0 {
		bits := int(raw[0])
		raw = raw[1:]
		n := (bits + 7) / 8
		require.LessOrEqual(t, n, len(raw))
		var addr [4]byte
		copy(addr[:], raw[:n])
		raw = raw[n:]
		out = append(out, netip.PrefixFrom(netip.AddrFrom4(addr), bits))
	}
	return out
}

// VALIDATES: the end of a section reload, accepted or not, queues no pass for a peer that an
// open transaction owes one. The end of the transaction queues it.
// PREVENTS: a pass that runs before the transaction has decided the import policy of a
// source. It occupies the only export worker, and can leave the routes of that source out
// although the transaction gives them back.
func TestSectionReloadLeavesThePeersOfATransaction(t *testing.T) {
	for _, accepted := range []bool{true, false} {
		r := newTestReactor(t)
		peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
		r.oweExportReconcile(peer)
		r.CompleteExportReconcileTx("", accepted)
		require.Zero(t, r.exportReconcile.pendingCount(), "the transaction is still open")
		r.CompleteExportReconcileTx("tx-open", accepted)
		require.Same(t, peer, r.exportReconcile.takeNext())
		r.CompleteExportReconcileTx("tx-next", accepted)
		require.Zero(t, r.exportReconcile.pendingCount(), "the pass is owed once")
	}
}

// TestExportPolicyReloadCommitEnqueuesAndRollbackDiscards proves BGP
// ExportPolicy swaps defer reconciliation until transaction commit and discard
// pending peers completely on rollback, for both operation transactions and
// section reloads (AC-2, AC-5).
//
// VALIDATES: swapPeerSettingsJournaled records changed peers under txID without
// enqueuing before commit; rollback plus CompleteSourcePolicyTx(false) clears
// pending state with zero worker invocations; commit via CompleteSourcePolicyTx(true)
// enqueues the peer; pure final-reject transitions avoid redundant post-commit work.
// PREVENTS: rolled-back config transactions emitting UPDATEs or withdrawals, and
// non-final ExportPolicy swaps silently skipping post-commit reconciliation.
func TestExportPolicyReloadCommitEnqueuesAndRollbackDiscards(t *testing.T) {
	r := newTestReactor(t)
	peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peer.reactor = r
	peer.settings.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:BEFORE"}}, routepolicy.FinalAccept)
	r.mu.Lock()
	r.putPeerLocked(peer.Settings().PeerKey(), peer)
	r.mu.Unlock()

	reconciled := make(chan *Peer, 4)
	r.exportReconcile.reconcileHook = func(_ context.Context, p *Peer) {
		reconciled <- p
	}
	startTestExportReconcileWorker(t, r)
	adapter := &reactorAPIAdapter{r: r}

	// 1. Apply then roll back: worker must NOT run.
	jRollback := newExportReconcileTxJournal("tx-rollback")
	next := peer.settingsSnapshot()
	next.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:AFTER"}}, routepolicy.FinalAccept)
	require.NoError(t, adapter.swapPeerSettingsJournaled([]peerSettingsSwap{{
		key:   peer.Settings().PeerKey(),
		next:  next,
		apply: hotSwappableSettings,
	}}, jRollback))
	assert.Equal(t, 1, r.exportReconcile.txPendingCount("tx-rollback"), "apply must stage peer under txID before commit")
	assert.Equal(t, 0, r.exportReconcile.pendingCount(), "apply must not enqueue before commit")

	require.Empty(t, jRollback.Rollback())
	require.NoError(t, r.CompleteSourcePolicyTx(t.Context(), "tx-rollback", false))
	assert.Equal(t, 0, r.exportReconcile.txPendingCount("tx-rollback"))
	assert.Equal(t, 0, r.exportReconcile.pendingCount())
	select {
	case p := <-reconciled:
		t.Fatalf("rollback unexpectedly reconciled peer %s", p.addrString)
	default:
	}

	// 2. Apply then commit: worker must reconcile the peer.
	jCommit := newExportReconcileTxJournal("tx-commit")
	next2 := peer.settingsSnapshot()
	next2.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:COMMITTED"}}, routepolicy.FinalAccept)
	require.NoError(t, adapter.swapPeerSettingsJournaled([]peerSettingsSwap{{
		key:   peer.Settings().PeerKey(),
		next:  next2,
		apply: hotSwappableSettings,
	}}, jCommit))
	assert.Equal(t, 1, r.exportReconcile.txPendingCount("tx-commit"))
	assert.Equal(t, 0, r.exportReconcile.pendingCount())

	require.NoError(t, r.CompleteSourcePolicyTx(t.Context(), "tx-commit", true))
	select {
	case p := <-reconciled:
		assert.Same(t, peer, p)
	case <-time.After(filterNoticeBound):
		t.Fatal("commit did not trigger export reconciliation worker")
	}

	// 3. Section reload bucket (txID == ""): rollback discards, commit enqueues.
	sectionJournal := &internalJournal{}
	next3 := peer.settingsSnapshot()
	next3.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:SECTION-RB"}}, routepolicy.FinalAccept)
	require.NoError(t, adapter.swapPeerSettingsJournaled([]peerSettingsSwap{{
		key:   peer.Settings().PeerKey(),
		next:  next3,
		apply: hotSwappableSettings,
	}}, sectionJournal))
	assert.Equal(t, 1, r.exportReconcile.txPendingCount(""))
	r.CompleteExportReconcileTx("", false)
	require.Empty(t, sectionJournal.Rollback())
	assert.Equal(t, 0, r.exportReconcile.txPendingCount(""))

	sectionJournal2 := &internalJournal{}
	next4 := peer.settingsSnapshot()
	next4.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:SECTION-OK"}}, routepolicy.FinalAccept)
	require.NoError(t, adapter.swapPeerSettingsJournaled([]peerSettingsSwap{{
		key:   peer.Settings().PeerKey(),
		next:  next4,
		apply: hotSwappableSettings,
	}}, sectionJournal2))
	r.CompleteExportReconcileTx("", true)
	select {
	case p := <-reconciled:
		assert.Same(t, peer, p)
	case <-time.After(filterNoticeBound):
		t.Fatal("section commit did not trigger export reconciliation worker")
	}

	// 4. Pure final-reject transition with no active filters avoids redundant post-commit work.
	beforeOnlyAccept := mustPolicy(t, nil, routepolicy.FinalAccept)
	afterOnlyReject := mustPolicy(t, nil, routepolicy.FinalReject)
	assert.False(t, needsPostCommitExportReconcile(
		beforeOnlyAccept, afterOnlyReject,
		exportFinalKinds{local: true, learned: true},
		exportFinalKinds{local: false, learned: false},
	))
	afterFilterAndReject := mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:ALLOW-ONE"}}, routepolicy.FinalReject)
	assert.True(t, needsPostCommitExportReconcile(
		beforeOnlyAccept, afterFilterAndReject,
		exportFinalKinds{local: true, learned: true},
		exportFinalKinds{local: false, learned: false},
	))
}

// TestExportPolicyReloadReconcilesSelectedDestination proves an ordinary
// selected destination reoffers selected routes (includeLocal=true), dispatches
// bgp-rib's reconcile-export-local command for non-selected local ribOut entries,
// and suppresses unchanged local advertisements while honoring genuine reject
// and fail-closed preservation under ReconcileMeta (AC-2, AC-4).
//
// VALIDATES: reconcilePeerExportPolicy calls OnPeerExportPolicy(..., true) and
// forwards request bgp rib reconcile-export-local with [peer, owner, session];
// adjOutWrite.allow with ReconcileMeta suppresses unchanged local routes,
// emits replacements on attribute changes, withdraws on genuine reject, and
// preserves held routes on fail-closed error.
// PREVENTS: selected destinations skipping reoffer on non-final edits, or
// non-selected local ribOut reconciliation churning unchanged routes or
// withdrawing routes on transient filter errors.
func TestExportPolicyReloadReconcilesSelectedDestination(t *testing.T) {
	t.Run("selected-reoffer-and-rib-local-reconcile", func(t *testing.T) {
		f := newSelectedWriterFixture(t, false)
		r := f.api.r

		const selectedOwnerProc = "reconcile-selected-owner"
		declaration := []rpc.DisseminationDecl{{
			Namespace: "bgp", Role: SelectedDisseminationRole,
			SourceReceive:      []string{"update-received", "state"},
			DestinationReceive: []string{"state", "refresh", "update-sent"},
			DestinationSend:    []string{"update"},
		}}
		require.NoError(t, registry.Register(registry.Registration{
			Name: selectedOwnerProc, Description: "selected owner test stub",
			Dissemination: declaration,
			Sends:         testAllBGPSendDecls(), Receives: testAllBGPReceiveDecls(),
			RunEngine: func(conn net.Conn) int {
				p := sdk.NewWithConn(selectedOwnerProc, conn)
				if err := p.Run(context.Background(), &sdk.Registration{
					Dissemination: declaration,
					Sends:         testAllBGPSendDecls(),
					Receives:      testAllBGPReceiveDecls(),
				}); err != nil {
					return 1
				}
				return 0
			},
			CLIHandler: func([]string) int { return 0 },
		}))

		reconcileLocalCh := make(chan []string, 2)
		const localCmdProc = "reconcile-local-stub"
		require.NoError(t, registry.Register(registry.Registration{
			Name: localCmdProc, Description: "reconcile-export-local test stub",
			Sends: testAllBGPSendDecls(), Receives: testAllBGPReceiveDecls(),
			RunEngine: func(conn net.Conn) int {
				p := sdk.NewWithConn(localCmdProc, conn)
				p.OnExecuteCommand(func(_, _ string, args []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
					reconcileLocalCh <- append([]string(nil), args...)
					return rpc.StatusDone, map[string]any{"replayed": 1}, nil
				})
				if err := p.Run(context.Background(), &sdk.Registration{
					Sends:    testAllBGPSendDecls(),
					Receives: testAllBGPReceiveDecls(),
					Commands: []sdk.CommandDecl{{Name: ribevents.ReconcileExportLocalCommand}},
				}); err != nil {
					return 1
				}
				return 0
			},
			CLIHandler: func([]string) int { return 0 },
		}))

		// Run both the selected owner process and the reconcile-export-local command stub.
		srv := policyFinalPluginServer(t, r, selectedOwnerProc, localCmdProc)
		f.peer.settings.Bus = testBusSelectedDest(selectedOwnerProc)
		srv.UpdateDeliveryGraph("bgp", []busgraph.DeliveryPeer{
			testDeliveryPeer("192.0.2.79", "", testBusSourceLease(selectedOwnerProc)),
			testDeliveryPeer(f.peer.addrString, "", f.peer.settings.Bus),
		})
		f.peer.refreshForwardFacts()
		require.True(t, f.peer.ordinarySelectedExport(), "fixture peer must be an ordinary selected destination")

		bindEvents := &exportReconcileTestBindEvents{}
		r.bindEvents = bindEvents

		r.reconcilePeerExportPolicy(t.Context(), f.peer, f.peer.currentSession())

		bindEvents.mu.Lock()
		calls := append([]exportPolicyEventCall(nil), bindEvents.calls...)
		bindEvents.mu.Unlock()
		require.Len(t, calls, 1, "selected destination must trigger OnPeerExportPolicy once")
		assert.Equal(t, f.peer.addrString, calls[0].peerAddr)
		assert.Equal(t, selectedOwnerProc, calls[0].owner)
		assert.True(t, calls[0].includeLocal)

		select {
		case args := <-reconcileLocalCh:
			wantArgs := []string{
				f.peer.addrString,
				textbuf.StringUint(f.peer.sourceOwner),
				textbuf.StringUint(f.peer.currentSession().initialReplay.Load()),
			}
			assert.Equal(t, wantArgs, args)
		case <-time.After(filterNoticeBound):
			t.Fatal("reconcilePeerExportPolicy did not dispatch request bgp rib reconcile-export-local")
		}
	})

	t.Run("reconcile-meta-local-suppression-update-reject-and-fail-closed", func(t *testing.T) {
		f := newStaleChangeFixture(t, true, "med")
		f.peer.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "passes")
		f.peer.session.egressRouteFilter = f.peer.egressGate(f.peer.session)
		f.peer.refreshForwardFacts()
		owner := f.seedOwner(t)

		// Helper that sends a refresh carrying SentOwnerMessage == owner using
		// the exact same prefix and baseline attributes that f.seedOwner wrote.
		sendRefresh := func(reconcile bool) {
			b := f.batch
			b.SentOwnerMessage = owner
			b.Replay = bgptypes.ReplayRefresh
			b.Reconcile = reconcile
			facts := announceFactsFor(f.peer, b.Family, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
			upd, err := f.a.buildBatchAnnounceUpdate(make([]byte, 4096), make([]byte, 4096), &b, facts)
			require.NoError(t, err)
			target := announceTarget{peer: f.peer, session: f.peer.session}
			require.NoError(t, target.sendBatchUpdate(t.Context(), upd, 4096, false, &b))
		}

		// Non-vacuity control: ordinary refresh (Reconcile=false) DOES emit on the wire.
		// Per the 2026-11-30 design decision, ReplayRefresh preserves entry.revision
		// in adjOut even though sentReceipt.MessageID() advances, so owner stays valid.
		beforeOrdinaryRefresh := len(f.conn.written())
		sendRefresh(false)
		require.Len(t, updateBodies(t, f.conn.written()[beforeOrdinaryRefresh:]), 1,
			"non-vacuity control: ReplayRefresh without ReconcileMeta must still emit")

		// 1. Unchanged local route with Reconcile=true must be suppressed (zero wire bytes).
		beforeUnchanged := len(f.conn.written())
		sendRefresh(true)
		assert.Equal(t, beforeUnchanged, len(f.conn.written()),
			"unchanged local route under ReconcileMeta must be suppressed with zero wire frames")

		// 2. Attribute modification (MED added by filter) must emit replacement UPDATE.
		f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			if in.Filter == "passes" {
				return rpc.FilterUpdateOutput{
					Action: rpc.FilterModify,
					Sets:   []rpc.FilterSet{{Field: "med", Action: rpc.FilterSetActionSet, Value: json.RawMessage("42")}},
				}, true
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
		}
		beforeModify := len(f.conn.written())
		sendRefresh(true)
		bodies := updateBodies(t, f.conn.written()[beforeModify:])
		require.Len(t, bodies, 1, "modified local route must emit replacement UPDATE")
		med, hasMED := updateBodyMED(t, bodies[0])
		require.True(t, hasMED)
		assert.Equal(t, uint32(42), med)

		// Read the current adjOut entry revision for the next checks.
		f.peer.adjOut.mu.Lock()
		for _, entry := range f.peer.adjOut.routes {
			owner = entry.revision
		}
		f.peer.adjOut.mu.Unlock()
		require.NotZero(t, owner)

		// 3. Fail-closed filter error (error returned by plugin) must NOT withdraw the held route.
		f.transport.conn = errorVerdictConnection(t, true, func(rpc.FilterUpdateInput) (*rpc.FilterUpdateOutput, error) {
			return nil, errors.New("transient filter backend error")
		})
		beforeFailClosed := len(f.conn.written())
		sendRefresh(true)
		assert.Equal(t, beforeFailClosed, len(f.conn.written()),
			"fail-closed filter error must never synthesize a withdrawal for a held local route")

		// 4. Genuine policy reject must withdraw the held local route.
		f.transport.conn = errorVerdictConnection(t, true, func(rpc.FilterUpdateInput) (*rpc.FilterUpdateOutput, error) {
			return &rpc.FilterUpdateOutput{Action: rpc.FilterReject}, nil
		})
		beforeReject := len(f.conn.written())
		sendRefresh(true)
		rejectBodies := updateBodies(t, f.conn.written()[beforeReject:])
		require.Len(t, rejectBodies, 1, "genuine policy reject must withdraw held local route")
		assert.False(t, bodyIsReachable(rejectBodies[0]))
	})
}

// TestExportPolicyReloadReconcilesRSRoutes proves RS / non-selected destinations
// replay received routes from bgp-adj-rib-in through the updated export policy
// (emitting attribute replacements and withdrawals, while sparing never-advertised
// routes), and emit a coded WARN when bgp-adj-rib-in is absent while Adj-RIB-Out
// holds source-owned ordinary routes (AC-1, AC-9).
//
// VALIDATES: updated filter attributes re-advertise on the wire; newly rejected
// previously advertised routes withdraw; never-advertised rejected routes emit
// zero wire frames; missing bgp-adj-rib-in emits codeDoctorBGPConfigNotInEffect
// with fix naming bgp-adj-rib-in.
// PREVENTS: RS peers leaving stale attributes or withdrawn routes advertised
// after export-policy reload, or silently failing without operator guidance when
// bgp-adj-rib-in is unloaded.
func TestExportPolicyReloadReconcilesRSRoutes(t *testing.T) {
	t.Run("rs-replay-updates-and-withdraws", func(t *testing.T) {
		r, source, destination, conn, _ := newSyncOrderRail(t)
		r.clock = clock.RealClock{}
		r.attrModHandlers = attrModHandlersWithDefaults()
		destination.testInitialSync().sendingInitialRoutes.Store(0)

		var filterMode atomic.Int32 // 0=accept all, 1=modify 192.0.2.0/24 MED=77 & reject 198.51.100.0/24 & reject unadvertised 203.0.113.0/24
		judge := func(input rpc.FilterUpdateInput) (*rpc.FilterUpdateOutput, error) {
			if filterMode.Load() == 0 {
				return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
			}
			fields := string(input.Fields)
			switch {
			case strings.Contains(fields, "192.0.2.0/24"):
				return &rpc.FilterUpdateOutput{
					Action: rpc.FilterModify,
					Sets:   []rpc.FilterSet{{Field: "med", Action: rpc.FilterSetActionSet, Value: json.RawMessage("77")}},
				}, nil
			case strings.Contains(fields, "198.51.100.0/24"),
				strings.Contains(fields, "203.0.113.0/24"):
				return &rpc.FilterUpdateOutput{Action: rpc.FilterReject}, nil
			default:
				return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
			}
		}
		transport := &writerBoundaryTransport{
			answerTransport: &answerTransport{
				reads: []string{rpc.FilterFieldRaw, "prefix", "med"},
				sets:  []string{"med"},
			},
			conn: errorVerdictConnection(t, true, judge),
		}
		r.filterTransportSeam = transport
		r.orderedEgressSteps = []orderedEgressStep{{name: policyChainStepName}}

		ctx := bgpctx.EncodingContextWithAddPath(true, nil)
		ctxID, err := bgpctx.Registry.Register(ctx)
		require.NoError(t, err)
		source.recvCtxID = ctxID
		sourceSession := source.testInitialSync()
		sourceSession.SetSourceID(source.SourceID())
		originalSource := captureRecoveryFixtureOrigin(t, source, sourceSession, ctxID)
		destination.sendCtx.Store(ctx)
		destination.sendCtxID = ctxID
		destination.session.setSendCtxID(ctxID)
		destination.session.negotiated = forwardFixtureNegotiation(destination)
		destination.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "rs-export")
		destination.settings.Bus = testBusBlockForGrants(operatorGrant("policy-retained-page", "state", "update"))
		destination.refreshForwardFacts()

		api := &reactorAPIAdapter{r: r}
		// Seed two advertised routes from source to destination: 192.0.2.0/24 and 198.51.100.0/24.
		prefixA := netip.MustParsePrefix("192.0.2.0/24")
		prefixB := netip.MustParsePrefix("198.51.100.0/24")
		prefixUnadv := netip.MustParsePrefix("203.0.113.0/24")
		buildNLRI := func(p netip.Prefix) []byte {
			a := p.Addr().As4()
			return []byte{24, a[0], a[1], a[2]}
		}
		bodyA := ownershipRailBody(family.IPv4Unicast, false, buildNLRI(prefixA), 0)
		bodyB := ownershipRailBody(family.IPv4Unicast, false, buildNLRI(prefixB), 0)
		updA := syncOrderPublish(t, r, ctxID, 8001, bodyA)
		updB := syncOrderPublish(t, r, ctxID, 8002, bodyB)
		require.NoError(t, api.forwardUpdateCore(updA, 8001, []*Peer{destination}, replayFenceSource(source, false)))
		require.NoError(t, api.forwardUpdateCore(updB, 8002, []*Peer{destination}, replayFenceSource(source, false)))
		require.NoError(t, r.fwdPool.barrierPeer(t.Context(), destination.Settings().PeerKey()))

		makeStored := func(p netip.Prefix, msgID uint64) rpc.StoredRoute {
			rt := storedIPv4Route(source.Settings().Address.String())
			rt.SourceOwner = originalSource.owner
			rt.SourceReceipt = originalSource.receipt
			rt.SourceConnectionID = sourceSession.connectionID
			rt.SourcePolicyEpoch = source.sourcePolicyEpoch.Load()
			rt.MsgID = msgID
			rt.NLRIHex = hex.EncodeToString(buildNLRI(p))
			rt.NLRIFraming = rpc.NLRIFramingPrefixOnly
			return rt
		}
		page := ribevents.ReplayPage{
			Routes: []rpc.StoredRoute{
				makeStored(prefixA, 8001),
				makeStored(prefixB, 8002),
				makeStored(prefixUnadv, 8003),
			},
			LastIndex: 3,
		}
		policyReplayServer(t, r, func() (any, error) { return page, nil })

		// Switch export policy filter behavior and run post-commit reconciliation.
		wireOffset := len(conn.written())
		filterMode.Store(1)
		r.reconcilePeerExportPolicy(t.Context(), destination, destination.currentSession())
		require.NoError(t, r.fwdPool.barrierPeer(t.Context(), destination.Settings().PeerKey()))

		bodies := updateBodies(t, conn.written()[wireOffset:])
		var sawModifiedA, sawWithdrawnB, sawWithdrawnUnadv bool
		for _, body := range bodies {
			for _, pfx := range updateBodyAnnouncedPrefixes(t, body) {
				if pfx == prefixA {
					med, ok := updateBodyMED(t, body)
					if ok && med == 77 {
						sawModifiedA = true
					}
				}
			}
			for _, pfx := range updateBodyWithdrawnPrefixes(t, body) {
				switch pfx {
				case prefixB:
					sawWithdrawnB = true
				case prefixUnadv:
					sawWithdrawnUnadv = true
				}
			}
		}
		assert.True(t, sawModifiedA, "reconcile must re-advertise 192.0.2.0/24 with updated MED=77")
		assert.True(t, sawWithdrawnB, "reconcile must withdraw newly rejected previously advertised 198.51.100.0/24")
		assert.False(t, sawWithdrawnUnadv, "reconcile must NOT emit a withdrawal for never-advertised 203.0.113.0/24")
	})

	t.Run("missing-adj-rib-in-logs-coded-warning", func(t *testing.T) {
		sink := captureReconcileReactorWarnings(t)

		r, source, destination, _, _ := newSyncOrderRail(t)
		r.clock = clock.RealClock{}
		destination.testInitialSync().sendingInitialRoutes.Store(0)

		ctx := bgpctx.EncodingContextWithAddPath(true, nil)
		ctxID, err := bgpctx.Registry.Register(ctx)
		require.NoError(t, err)
		source.recvCtxID = ctxID
		sourceSession := source.testInitialSync()
		sourceSession.SetSourceID(source.SourceID())
		destination.sendCtx.Store(ctx)
		destination.sendCtxID = ctxID
		destination.session.setSendCtxID(ctxID)
		destination.session.negotiated = forwardFixtureNegotiation(destination)
		destination.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
		destination.settings.Bus = testBusBlockForGrants(operatorGrant("rs-no-store", "state", "update"))
		destination.refreshForwardFacts()

		// Advertise one source-owned ordinary route into destination's adjOut.
		api := &reactorAPIAdapter{r: r}
		body := ownershipRailBody(family.IPv4Unicast, false, []byte{24, 192, 0, 2}, 0)
		upd := syncOrderPublish(t, r, ctxID, 8101, body)
		require.NoError(t, api.forwardUpdateCore(upd, 8101, []*Peer{destination}, replayFenceSource(source, false)))
		require.NoError(t, r.fwdPool.barrierPeer(t.Context(), destination.Settings().PeerKey()))
		require.True(t, destination.adjOut.hasSourceOwnedOrdinary(destination.currentSession()))

		// Attach an API server with NO bgp-adj-rib-in registered.
		srv, srvErr := pluginserver.NewServer(&pluginserver.ServerConfig{}, api)
		require.NoError(t, srvErr)
		r.api = srv

		r.reconcilePeerExportPolicy(t.Context(), destination, destination.currentSession())
		logs := sink.String()
		assert.Contains(t, logs, codeDoctorBGPConfigNotInEffect, "missing bgp-adj-rib-in must emit coded WARN")
		assert.Contains(t, logs, "bgp-adj-rib-in", "WARN must tell operator how to fix missing receive store")
	})
}

// TestExportPolicyReloadReconcilesConfiguredStatic proves peer-configured static
// routes re-evaluate cleanly under post-commit export reconciliation: unchanged
// routes are suppressed, attribute edits re-advertise, genuine policy denials
// synthesize withdrawals and update staticWire.routes, and fail-closed filter
// errors preserve both the wire advertisement and staticWire.routes (AC-3).
//
// VALIDATES: unchanged route emits 0 wire frames; modified route emits updated
// MED; genuinely denied route withdraws and leaves staticWire.routes; re-denying
// an already-withdrawn route emits 0 wire frames; fail-closed error preserves
// advertisement and staticWire.routes.
// PREVENTS: config-static routes staying stale after export policy reload, or
// transient filter errors withdrawing live static advertisements.
func TestExportPolicyReloadReconcilesConfiguredStatic(t *testing.T) {
	pUnchanged := netip.MustParsePrefix("10.10.1.0/24")
	pModified := netip.MustParsePrefix("10.10.2.0/24")
	pDenied := netip.MustParsePrefix("10.10.3.0/24")

	var mode atomic.Int32 // 0=accept all, 1=unchanged/modify/deny, 2=fail-closed on pUnchanged & deny pDenied again
	judge := func(input rpc.FilterUpdateInput) (*rpc.FilterUpdateOutput, error) {
		fields := string(input.Fields)
		switch mode.Load() {
		case 0:
			return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
		case 1:
			switch {
			case strings.Contains(fields, "10.10.2.0/24"):
				return &rpc.FilterUpdateOutput{
					Action: rpc.FilterModify,
					Sets:   []rpc.FilterSet{{Field: "med", Action: rpc.FilterSetActionSet, Value: json.RawMessage("55")}},
				}, nil
			case strings.Contains(fields, "10.10.3.0/24"):
				return &rpc.FilterUpdateOutput{Action: rpc.FilterReject}, nil
			default:
				return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
			}
		default:
			switch {
			case strings.Contains(fields, "10.10.1.0/24"):
				return nil, errors.New("filter plugin unavailable")
			case strings.Contains(fields, "10.10.3.0/24"):
				return &rpc.FilterUpdateOutput{Action: rpc.FilterReject}, nil
			default:
				return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
			}
		}
	}
	transport := &writerBoundaryTransport{
		answerTransport: &answerTransport{
			reads: []string{rpc.FilterFieldRaw, "prefix", "med"},
			sets:  []string{"med"},
		},
		conn: errorVerdictConnection(t, true, judge),
	}

	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	negotiateForwardTestFamilies(peer, family.IPv4Unicast)
	encCtx := bgpctx.EncodingContextWithAddPath(true, nil)
	ctxID, err := bgpctx.Registry.Register(encCtx)
	require.NoError(t, err)
	peer.sendCtx.Store(encCtx)
	peer.sendCtxID = ctxID
	peer.session.setSendCtxID(ctxID)
	r := &Reactor{
		clock:               clock.RealClock{},
		attrModHandlers:     attrModHandlersWithDefaults(),
		filterTransportSeam: transport,
		peers:               map[netip.AddrPort]*Peer{peer.Settings().PeerKey(): peer},
	}
	peer.reactor = r
	peer.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "static-export")
	peer.session.egressRouteFilter = peer.egressGate(peer.session)
	peer.settings.StaticRoutes = []StaticRoute{
		staticRouteAt("10.10.1.0/24", "10.9.9.9"),
		staticRouteAt("10.10.2.0/24", "10.9.9.9"),
		staticRouteAt("10.10.3.0/24", "10.9.9.9"),
	}
	peer.refreshForwardFacts()
	peer.runInitialSyncNow()
	require.Len(t, peer.staticWire.routes, 3)

	// Pass 1: pUnchanged unchanged (suppressed), pModified gets MED=55, pDenied rejected (withdrawn).
	wireBeforePass1 := len(conn.written())
	mode.Store(1)
	r.reconcilePeerExportPolicy(t.Context(), peer, peer.currentSession())

	bodies1 := updateBodies(t, conn.written()[wireBeforePass1:])
	var announcedPrefixes, withdrawnPrefixes []netip.Prefix
	var sawMED55 bool
	for _, body := range bodies1 {
		for _, pfx := range updateBodyAnnouncedPrefixes(t, body) {
			announcedPrefixes = append(announcedPrefixes, pfx)
			if pfx == pModified {
				if med, ok := updateBodyMED(t, body); ok && med == 55 {
					sawMED55 = true
				}
			}
		}
		withdrawnPrefixes = append(withdrawnPrefixes, updateBodyWithdrawnPrefixes(t, body)...)
	}
	assert.Equal(t, []netip.Prefix{pModified}, announcedPrefixes, "only modified route must re-advertise; unchanged route must be suppressed")
	assert.True(t, sawMED55, "re-advertised static route must carry updated MED=55")
	assert.Equal(t, []netip.Prefix{pDenied}, withdrawnPrefixes, "genuinely denied static route must be withdrawn")
	require.Len(t, peer.staticWire.routes, 2, "staticWire.routes must drop genuinely denied route")
	assert.Equal(t, pUnchanged, peer.staticWire.routes[0].Prefix)
	assert.Equal(t, pModified, peer.staticWire.routes[1].Prefix)

	// Pass 2: pUnchanged fails closed (preserved, 0 withdrawals); pDenied stays unheld (0 withdrawals); pModified restored to accept without MED.
	wireBeforePass2 := len(conn.written())
	mode.Store(2)
	r.reconcilePeerExportPolicy(t.Context(), peer, peer.currentSession())

	bodies2 := updateBodies(t, conn.written()[wireBeforePass2:])
	for _, body := range bodies2 {
		assert.Empty(t, updateBodyWithdrawnPrefixes(t, body),
			"fail-closed error on pUnchanged and repeated denial of unheld pDenied must emit zero withdrawals")
	}
	require.Len(t, peer.staticWire.routes, 2, "fail-closed route must stay in staticWire.routes")
	assert.Equal(t, pUnchanged, peer.staticWire.routes[0].Prefix)
	assert.Equal(t, pModified, peer.staticWire.routes[1].Prefix)
}

// TestExportPolicyReloadUnaffectedPeerSilent proves peer-scoped and group-scoped
// filter-definition commit events and single-peer BGP ExportPolicy edits enqueue
// ONLY the affected peer and leave unaffected peers completely silent (AC-6).
//
// VALIDATES: FilterDefinitionChanged with Peers or Groups enqueues only matching
// peers; single-peer BGP swap enqueues only the edited peer; sibling peer sees
// zero reconciliations and zero wire writes.
// PREVENTS: over-broad fan-out reconciling every peer on a router when one peer
// or group's policy changed.
func TestExportPolicyReloadUnaffectedPeerSilent(t *testing.T) {
	bus := newFakeEventBus()
	r := newTestReactor(t)
	r.SetEventBus(bus)
	r.subscribeFilterDefinitions()
	t.Cleanup(r.releaseEventSubscriptions)

	peerA, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peerA.settings.Address = mustParseAddr("10.0.0.1")
	peerA.addrString = "10.0.0.1"
	peerA.settings.GroupName = "transit"
	peerA.settings.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:EXPORT"}}, routepolicy.FinalAccept)
	peerA.reactor = r

	peerB, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	peerB.settings.Address = mustParseAddr("10.0.0.2")
	peerB.addrString = "10.0.0.2"
	peerB.settings.GroupName = "ixp"
	peerB.settings.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:EXPORT"}}, routepolicy.FinalAccept)
	peerB.reactor = r

	r.mu.Lock()
	r.putPeerLocked(peerA.Settings().PeerKey(), peerA)
	r.putPeerLocked(peerB.Settings().PeerKey(), peerB)
	r.mu.Unlock()

	reconciled := make(chan string, 8)
	r.exportReconcile.reconcileHook = func(_ context.Context, p *Peer) {
		reconciled <- p.addrString
	}
	startTestExportReconcileWorker(t, r)

	// 1. Peer-scoped filter-definition commit: only peerA reconciles.
	_, err := filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{
		Refs:  []string{"bgp-filter-community:EXPORT"},
		Phase: bgpevents.FilterDefinitionPhaseCommit,
		Peers: []string{"10.0.0.1"},
	})
	require.NoError(t, err)
	select {
	case addr := <-reconciled:
		assert.Equal(t, "10.0.0.1", addr)
	case <-time.After(filterNoticeBound):
		t.Fatal("peer-scoped commit did not reconcile peerA")
	}
	assert.Equal(t, 0, r.exportReconcile.pendingCount())

	// 2. Group-scoped filter-definition commit: only group "transit" (peerA) reconciles.
	_, err = filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{
		Refs:   []string{"bgp-filter-community:EXPORT"},
		Phase:  bgpevents.FilterDefinitionPhaseCommit,
		Groups: []string{"transit"},
	})
	require.NoError(t, err)
	select {
	case addr := <-reconciled:
		assert.Equal(t, "10.0.0.1", addr)
	case <-time.After(filterNoticeBound):
		t.Fatal("group-scoped commit did not reconcile peerA")
	}

	// 3. Single-peer BGP ExportPolicy swap: only peerA reconciles.
	adapter := &reactorAPIAdapter{r: r}
	j := newExportReconcileTxJournal("tx-single")
	nextA := peerA.settingsSnapshot()
	nextA.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:NEW"}}, routepolicy.FinalAccept)
	require.NoError(t, adapter.swapPeerSettingsJournaled([]peerSettingsSwap{{
		key:   peerA.Settings().PeerKey(),
		next:  nextA,
		apply: hotSwappableSettings,
	}}, j))
	require.NoError(t, r.CompleteSourcePolicyTx(t.Context(), "tx-single", true))
	select {
	case addr := <-reconciled:
		assert.Equal(t, "10.0.0.1", addr)
	case <-time.After(filterNoticeBound):
		t.Fatal("single-peer BGP swap commit did not reconcile peerA")
	}
	select {
	case extra := <-reconciled:
		t.Fatalf("unaffected peer %s was unexpectedly reconciled", extra)
	default:
	}
}

// TestExportPolicyReloadDynamicGroupTemplate proves dynamic group template
// ExportPolicy reloads stage all running dynamic peers for post-commit
// reconciliation (discarding on rollback) and external filter commit notices
// match only the dynamic peers whose resolved policy names that filter (AC-7).
//
// VALIDATES: reconcileDynamicGroupsJournaled records running dynamic peers
// under txID, discards on rollback, enqueues on commit; FilterDefinitionChanged
// with phase "commit" for AS65010 enqueues only peerA and spares peerB.
// PREVENTS: dynamic peers being missed on template export-policy reload or
// cross-matching sibling dynamic peers' resolved filter instances.
func TestExportPolicyReloadDynamicGroupTemplate(t *testing.T) {
	bus := newFakeEventBus()
	r := newTestReactor(t)
	r.SetEventBus(bus)
	r.subscribeFilterDefinitions()
	t.Cleanup(r.releaseEventSubscriptions)

	dg := dynamicReloadGroup(t)
	dg.Settings.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:AS$remote_as"}}, routepolicy.FinalAccept).
		WithTemplated(externalCompileTemplated{})
	r.dynamicGroups = []*DynamicGroupConfig{dg}

	r.mu.Lock()
	peerA, errA := r.createDynamicPeer(dg, netip.MustParseAddr("185.1.69.41"))
	peerB, errB := r.createDynamicPeer(dg, netip.MustParseAddr("185.1.69.42"))
	r.mu.Unlock()
	require.NoError(t, errA)
	require.NoError(t, errB)

	establishDynamic := func(peer *Peer, asn uint16) {
		sess := NewSession(peer.settings)
		sess.mu.Lock()
		sess.peerOpen = &message.Open{MyAS: asn, BGPIdentifier: 0x0a0b0c0d}
		sess.mu.Unlock()
		peer.mu.Lock()
		peer.session = sess
		peer.mu.Unlock()
		peer.state.Store(int32(PeerStateEstablished))
		peer.resolveDynamicPeerSettings(sess)
	}
	establishDynamic(peerA, 65010)
	establishDynamic(peerB, 65020)

	reconciled := make(chan string, 8)
	r.exportReconcile.reconcileHook = func(_ context.Context, p *Peer) {
		reconciled <- p.addrString
	}
	startTestExportReconcileWorker(t, r)

	// 1. External filter commit for AS65010 enqueues ONLY peerA.
	_, err := filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{
		Refs:  []string{"bgp-filter-community:AS65010"},
		Phase: bgpevents.FilterDefinitionPhaseCommit,
	})
	require.NoError(t, err)
	select {
	case addr := <-reconciled:
		assert.Equal(t, "185.1.69.41", addr)
	case <-time.After(filterNoticeBound):
		t.Fatal("dynamic peer matching AS65010 was not reconciled")
	}
	select {
	case extra := <-reconciled:
		t.Fatalf("sibling dynamic peer %s was unexpectedly reconciled", extra)
	default:
	}

	// 2. Dynamic group template ExportPolicy reload: rollback discards, commit enqueues both peers.
	adapter := &reactorAPIAdapter{r: r}
	dgUpdated := dynamicReloadGroup(t)
	dgUpdated.Settings.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:DYN-$remote_as"}}, routepolicy.FinalAccept).
		WithTemplated(externalCompileTemplated{})

	jRB := newExportReconcileTxJournal("tx-dyn-rb")
	require.NoError(t, adapter.reconcileDynamicGroupsJournaled([]*DynamicGroupConfig{dgUpdated}, "test-rb", jRB))
	assert.Equal(t, 2, r.exportReconcile.txPendingCount("tx-dyn-rb"))
	require.Empty(t, jRB.Rollback())
	require.NoError(t, r.CompleteSourcePolicyTx(t.Context(), "tx-dyn-rb", false))
	assert.Equal(t, 0, r.exportReconcile.txPendingCount("tx-dyn-rb"))
	assert.Equal(t, 0, r.exportReconcile.pendingCount())

	jOK := newExportReconcileTxJournal("tx-dyn-ok")
	require.NoError(t, adapter.reconcileDynamicGroupsJournaled([]*DynamicGroupConfig{dgUpdated}, "test-ok", jOK))
	assert.Equal(t, 2, r.exportReconcile.txPendingCount("tx-dyn-ok"))
	require.NoError(t, r.CompleteSourcePolicyTx(t.Context(), "tx-dyn-ok", true))

	seen := map[string]bool{}
	for range 2 {
		select {
		case addr := <-reconciled:
			seen[addr] = true
		case <-time.After(filterNoticeBound):
			t.Fatalf("expected both dynamic peers to reconcile, got %v", seen)
		}
	}
	assert.True(t, seen["185.1.69.41"])
	assert.True(t, seen["185.1.69.42"])
}

// TestExportReconcileWorkerCoalesceCancelAndNonBlocking proves the single
// long-lived exportReconcileWorker coalesces duplicate enqueues into at most
// one trailing re-pass, never blocks enqueue callers, cancels promptly on both
// session teardown and Reactor stop, and takes no r.mu on commit notices (AC-8).
//
// VALIDATES: coalescing before and during an active pass; non-blocking enqueue;
// immediate peerCtx cancel on session.seal(); immediate peerCtx cancel and
// goroutine exit on worker ctx cancel; lock-free phase "commit" delivery while
// a writer waits on r.mu.
// PREVENTS: unbounded goroutine spawning on rapid commits, blocked config
// commit callbacks, leaked worker goroutines, or r.mu deadlocks.
func TestExportReconcileWorkerCoalesceCancelAndNonBlocking(t *testing.T) {
	t.Run("coalesce-and-non-blocking", func(t *testing.T) {
		r := newTestReactor(t)
		peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
		peer.reactor = r

		pass1Entered := make(chan struct{})
		pass1Release := make(chan struct{})
		pass2Done := make(chan struct{})
		var passes atomic.Int32
		r.exportReconcile.reconcileHook = func(_ context.Context, _ *Peer) {
			n := passes.Add(1)
			switch n {
			case 1:
				close(pass1Entered)
				<-pass1Release
			case 2:
				close(pass2Done)
			}
		}

		// Enqueue duplicate marks before worker runs: must coalesce into pass 1.
		r.enqueueExportReconcile(peer, peer, peer)
		assert.Equal(t, 1, r.exportReconcile.pendingCount())
		startTestExportReconcileWorker(t, r)
		awaitSignal(t, pass1Entered, "pass 1 did not start")

		// While pass 1 is blocked, burst 5 more enqueues: all return immediately
		// and coalesce into at most ONE trailing re-pass.
		for range 5 {
			r.enqueueExportReconcile(peer)
		}
		assert.Equal(t, 1, r.exportReconcile.pendingCount())
		close(pass1Release)
		awaitSignal(t, pass2Done, "trailing re-pass did not run")
		assert.Equal(t, int32(2), passes.Load(), "5 overlapping commits must coalesce into exactly 1 trailing pass")
	})

	t.Run("cancel-on-session-close", func(t *testing.T) {
		r := newTestReactor(t)
		peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
		peer.reactor = r

		entered := make(chan struct{})
		canceled := make(chan struct{})
		r.exportReconcile.reconcileHook = func(ctx context.Context, _ *Peer) {
			close(entered)
			<-ctx.Done()
			close(canceled)
		}
		startTestExportReconcileWorker(t, r)
		r.enqueueExportReconcile(peer)
		awaitSignal(t, entered, "reconcile hook did not start")

		peer.currentSession().seal()
		awaitSignal(t, canceled, "peerCtx did not cancel on session.seal()")
	})

	t.Run("cancel-on-worker-stop", func(t *testing.T) {
		r := newTestReactor(t)
		peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
		peer.reactor = r

		entered := make(chan struct{})
		canceled := make(chan struct{})
		r.exportReconcile.reconcileHook = func(ctx context.Context, _ *Peer) {
			close(entered)
			<-ctx.Done()
			close(canceled)
		}
		stopWorker := startTestExportReconcileWorker(t, r)
		r.enqueueExportReconcile(peer)
		awaitSignal(t, entered, "reconcile hook did not start")

		stopWorker()
		awaitSignal(t, canceled, "peerCtx did not cancel on worker stop")
	})

	t.Run("commit-notice-takes-no-reactor-lock", func(t *testing.T) {
		bus := newFakeEventBus()
		r := newTestReactor(t)
		r.SetEventBus(bus)
		r.subscribeFilterDefinitions()
		t.Cleanup(r.releaseEventSubscriptions)

		peer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
		peer.settings.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:EXPORT"}}, routepolicy.FinalAccept)
		peer.reactor = r
		r.mu.Lock()
		r.putPeerLocked(peer.Settings().PeerKey(), peer)
		r.mu.Unlock()

		r.mu.RLock()
		readerHeld := true
		releaseReader := func() {
			if readerHeld {
				readerHeld = false
				r.mu.RUnlock()
			}
		}
		t.Cleanup(releaseReader)

		writerRan := make(chan struct{})
		go func() {
			r.mu.Lock()
			close(writerRan)
			r.mu.Unlock()
		}()
		requireWriterQueued(t, r)

		emitted := make(chan error, 1)
		go func() {
			_, err := filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{
				Refs:  []string{"bgp-filter-community:EXPORT"},
				Phase: bgpevents.FilterDefinitionPhaseCommit,
			})
			emitted <- err
		}()
		select {
		case err := <-emitted:
			require.NoError(t, err)
		case <-time.After(filterNoticeBound):
			releaseReader()
			awaitSignal(t, writerRan, "queued writer never acquired r.mu")
			t.Fatal("phase=commit filter-definition notice deadlocked on r.mu")
		}
		releaseReader()
		awaitSignal(t, writerRan, "queued writer never acquired r.mu")
		assert.Equal(t, 1, r.exportReconcile.pendingCount(), "phase=commit must enqueue established peer without taking r.mu")
	})
}

// TestExportPolicyReloadExternalFilterEvent proves all bgp:filter-definition-changed
// phase values behave as specified: apply and rollback advance watermarks only,
// commit enqueues established peers only, empty phase (legacy plugin) advances
// watermarks and enqueues established peers, and unknown phases are ignored (AC-10).
//
// VALIDATES: phase "apply", "rollback", "commit", "", and unknown phase; idle
// peers are never enqueued; malformed refs without non-empty plugin:filter are
// ignored.
// PREVENTS: premature reconciliation on apply/rollback, broken legacy external
// filter plugins omitting phase, or panics/broad reconciliation on unknown phases.
func TestExportPolicyReloadExternalFilterEvent(t *testing.T) {
	bus := newFakeEventBus()
	r := newTestReactor(t)
	r.SetEventBus(bus)
	r.subscribeFilterDefinitions()
	t.Cleanup(r.releaseEventSubscriptions)

	estPeer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	estPeer.settings.Address = mustParseAddr("10.0.1.1")
	estPeer.addrString = "10.0.1.1"
	estPeer.settings.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "ext-filter:CUSTOM"}}, routepolicy.FinalAccept)
	estPeer.reactor = r

	idlePeer, _ := newInitialSyncPeer(t, true, family.IPv4Unicast)
	idlePeer.state.Store(int32(PeerStateStopped))
	idlePeer.settings.Address = mustParseAddr("10.0.1.2")
	idlePeer.addrString = "10.0.1.2"
	idlePeer.settings.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "ext-filter:CUSTOM"}}, routepolicy.FinalAccept)
	idlePeer.reactor = r

	r.mu.Lock()
	r.putPeerLocked(estPeer.Settings().PeerKey(), estPeer)
	r.putPeerLocked(idlePeer.Settings().PeerKey(), idlePeer)
	r.mu.Unlock()

	gen := estPeer.exportGeneration.Load()

	// 1. phase="apply": watermark bumps, zero enqueue.
	_, err := filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{
		Refs:  []string{"ext-filter:CUSTOM"},
		Phase: bgpevents.FilterDefinitionPhaseApply,
	})
	require.NoError(t, err)
	assert.Equal(t, gen+1, estPeer.exportGeneration.Load())
	assert.Equal(t, 0, r.exportReconcile.pendingCount())

	// 2. phase="rollback": watermark bumps, zero enqueue.
	_, err = filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{
		Refs:  []string{"ext-filter:CUSTOM"},
		Phase: bgpevents.FilterDefinitionPhaseRollback,
	})
	require.NoError(t, err)
	assert.Equal(t, gen+2, estPeer.exportGeneration.Load())
	assert.Equal(t, 0, r.exportReconcile.pendingCount())

	// 3. Unknown phase: ignored completely (no watermark bump, no enqueue).
	_, err = filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{
		Refs:  []string{"ext-filter:CUSTOM"},
		Phase: "unknown-phase",
	})
	require.NoError(t, err)
	assert.Equal(t, gen+2, estPeer.exportGeneration.Load())
	assert.Equal(t, 0, r.exportReconcile.pendingCount())

	// 4. Malformed refs (empty plugin or empty filter): ignored.
	_, err = filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{
		Refs:  []string{":CUSTOM", "ext-filter:", "no-colon"},
		Phase: bgpevents.FilterDefinitionPhaseCommit,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, r.exportReconcile.pendingCount())

	// 5. phase="commit": watermark unchanged, ONLY established peer enqueued.
	_, err = filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{
		Refs:  []string{"ext-filter:CUSTOM"},
		Phase: bgpevents.FilterDefinitionPhaseCommit,
	})
	require.NoError(t, err)
	assert.Equal(t, gen+2, estPeer.exportGeneration.Load())
	assert.Equal(t, 1, r.exportReconcile.pendingCount())
	assert.Same(t, estPeer, r.exportReconcile.takeNext())
	assert.Nil(t, r.exportReconcile.takeNext())

	// 6. Legacy empty phase="": watermark bumps AND established peer enqueued.
	_, err = filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{
		Refs: []string{"ext-filter:CUSTOM"},
	})
	require.NoError(t, err)
	assert.Equal(t, gen+3, estPeer.exportGeneration.Load())
	assert.Equal(t, 1, r.exportReconcile.pendingCount())
	assert.Same(t, estPeer, r.exportReconcile.takeNext())
}
