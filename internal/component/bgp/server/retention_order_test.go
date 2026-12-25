// Design: docs/guide/graceful-restart.md -- GR retention precedes the forwarders' peer-down.
// Related: events_dependency_alias_test.go -- the delivery order by implementation identity

package server

import (
	"bytes"
	"context"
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

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/report"
	pluginrpc "github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestRetentionEventPrecedesDown proves the D-11 guarantee end to end through
// the event dispatcher: bgp-gr, delivered a DOWN, emits its bgp-gr/retention
// verdict inside its handler, and bgp-rr receives that verdict BEFORE its own
// DOWN for the same peer, with bgp-gr internal and forked, and with bgp-rr
// internal and forked.
//
// Method: three processes (bgp-gr, bgp-rr, bgp-rib) take delivery over a pipe.
// The gr responder emits the verdict through the server's bus before it
// acknowledges the DOWN; the rr responder records what it receives, in order.
// The order holds only if the DOWN reaches gr before rr (the reverse
// dependency tier, sortByReverseDependencyTier) and the verdict is queued on
// rr's one FIFO channel before the DOWN (process.Deliver). Forked, gr is an
// external program, so its edges are the ones its Stage 1 declaration carries
// (plugin.PluginRegistration), never a same-named registration's. Forked, rr is
// reached by gr's start-after bgp-rr edge through the implementation its
// command names (plugin.RegistryNames), never by its process name's sort.
//
// RFC 4724 Section 4.2: "the Receiving Speaker MUST retain the routes received
// from the peer for all the address families that were previously received in
// the Graceful Restart Capability".
func TestRetentionEventPrecedesDown(t *testing.T) {
	internalRR := plugin.PluginConfig{Name: "bgp-rr", Internal: true, Run: "ze.bgp-rr"}
	// A forked reflector under a process name that sorts before bgp-gr, so
	// the order cannot come from the name tie-break: only bgp-gr's
	// start-after bgp-rr edge, resolved to the external program, puts the
	// DOWN to gr first. Its Stage 1 carries the reflector's own edges.
	forkedRR := plugin.PluginConfig{Name: "a-reflector", Run: "ze plugin bgp-rr"}
	forkedRRStage1 := &plugin.PluginRegistration{
		Name:         "bgp-rr",
		Dependencies: []string{"bgp-adj-rib-in", "bgp-rib"},
	}
	// What registrationFromRPC builds from gr's Stage 1 declaration.
	forkedGRStage1 := &plugin.PluginRegistration{
		Name:                 "bgp-gr",
		Dependencies:         []string{"bgp-rib"},
		OptionalDependencies: []string{"bgp-rs"},
		StartAfter:           []string{"bgp-rr"},
	}
	for _, tc := range []struct {
		name     string
		gr       plugin.PluginConfig
		stage1   *plugin.PluginRegistration
		rr       plugin.PluginConfig
		rrStage1 *plugin.PluginRegistration
	}{
		{
			name: "bgp-gr internal",
			gr:   plugin.PluginConfig{Name: "bgp-gr", Internal: true, Run: "ze.bgp-gr"},
			rr:   internalRR,
		},
		{
			name:   "bgp-gr forked",
			gr:     plugin.PluginConfig{Name: "bgp-gr", Run: "ze plugin bgp-gr"},
			stage1: forkedGRStage1,
			rr:     internalRR,
		},
		{
			name:     "bgp-gr internal, bgp-rr forked",
			gr:       plugin.PluginConfig{Name: "bgp-gr", Internal: true, Run: "ze.bgp-gr"},
			rr:       forkedRR,
			rrStage1: forkedRRStage1,
		},
		{
			name:     "bgp-gr and bgp-rr forked",
			gr:       plugin.PluginConfig{Name: "bgp-gr", Run: "ze plugin bgp-gr"},
			stage1:   forkedGRStage1,
			rr:       forkedRR,
			rrStage1: forkedRRStage1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := newBarrierTestServer(t)

			grProc, grConn := newConfiguredProcWithConn(t, tc.gr)
			if tc.stage1 != nil {
				grProc.SetRegistration(tc.stage1)
			}
			rrProc, rrConn := newConfiguredProcWithConn(t, tc.rr)
			if tc.rrStage1 != nil {
				rrProc.SetRegistration(tc.rrStage1)
			}
			ribProc, ribConn := newConfiguredProcWithConn(t, plugin.PluginConfig{Name: "bgp-rib", Internal: true, Run: "ze.bgp-rib"})
			for _, proc := range []*process.Process{grProc, rrProc, ribProc} {
				subscribeState(srv, proc)
			}
			srv.Subscriptions().Add(rrProc, &pluginserver.Subscription{
				Namespace: events.LookupNamespaceID(retention.Namespace),
				EventType: events.LookupEventTypeID(retention.EventType),
				Direction: events.DirUnspecified,
			})
			attachForDelivery(t, srv, testPeerInfo(), "bgp-gr", tc.rr.Name, "bgp-rib")

			go retentionEmitter(t, grConn, srv)
			rr := &receivedLog{}
			go rr.record(t, rrConn)
			go rr.discard(t, ribConn)

			onPeerStateChange(srv, testPeerInfo(), pluginrpc.SessionStateDown, "tcp-failure")

			require.Eventually(t, func() bool { return rr.index(isDown) >= 0 }, 5*time.Second, 10*time.Millisecond,
				"bgp-rr never received the DOWN: %v", rr.all())
			verdict, down := rr.index(isVerdict), rr.index(isDown)
			require.GreaterOrEqual(t, verdict, 0, "bgp-rr never received the retention verdict: %v", rr.all())
			require.Less(t, verdict, down,
				"bgp-rr received its DOWN before bgp-gr's retention verdict, so it decides the DOWN without it: %v", rr.all())
		})
	}
}

// newConfiguredProcWithConn is newTestProcWithConn for a full plugin config:
// the delivery order reads Internal and Run, not only the name.
func newConfiguredProcWithConn(t *testing.T, cfg plugin.PluginConfig) (*process.Process, *plugipc.PluginConn) {
	t.Helper()

	engineSide, pluginSide := net.Pipe()
	proc := process.NewProcess(cfg)
	proc.SetConn(plugipc.NewPluginConn(engineSide, engineSide))
	proc.StartDelivery(t.Context())
	t.Cleanup(func() {
		proc.Stop()
		if err := pluginSide.Close(); err != nil {
			t.Logf("close plugin side: %v", err) // Best-effort cleanup in test
		}
	})
	return proc, plugipc.NewPluginConn(pluginSide, pluginSide)
}

// retentionEmitter answers deliveries as bgp-gr does: on a DOWN it emits the
// retention verdict for the peer through the server's bus, then acknowledges.
func retentionEmitter(t *testing.T, conn *plugipc.PluginConn, srv *pluginserver.Server) {
	for {
		req, err := conn.ReadRequest(t.Context())
		if err != nil {
			return
		}
		if isDown(string(req.Params)) {
			verdict := &retention.Verdict{PeerAddress: testPeerInfo().AddrStr(), Families: []string{"ipv4/unicast"}}
			if _, err := srv.Emit(retention.Namespace, retention.EventType, verdict); err != nil {
				t.Errorf("emit retention verdict: %v", err)
			}
		}
		if err := conn.SendResult(t.Context(), req.ID, nil); err != nil {
			return
		}
	}
}

// isDown reports whether a delivery carries the peer's DOWN state event.
func isDown(params string) bool {
	return strings.Contains(params, "down") && !isVerdict(params)
}

// isVerdict reports whether a delivery carries the retention verdict.
func isVerdict(params string) bool { return strings.Contains(params, "peer-address") }

// receivedLog is the events one responder received, in arrival order.
// Safe for concurrent use.
type receivedLog struct {
	mu   sync.Mutex
	seen []string
}

func (l *receivedLog) record(t *testing.T, conn *plugipc.PluginConn) {
	for {
		req, err := conn.ReadRequest(t.Context())
		if err != nil {
			return
		}
		// One delivery carries a batch of events, in channel order.
		var batch struct {
			Events []string `json:"events"`
		}
		if err := json.Unmarshal(req.Params, &batch); err != nil {
			t.Errorf("delivery params %s: %v", req.Params, err)
			return
		}
		l.mu.Lock()
		l.seen = append(l.seen, batch.Events...)
		l.mu.Unlock()
		if err := conn.SendResult(t.Context(), req.ID, nil); err != nil {
			return
		}
	}
}

func (l *receivedLog) discard(t *testing.T, conn *plugipc.PluginConn) {
	sink := &receivedLog{}
	sink.record(t, conn)
}

func (l *receivedLog) index(match func(string) bool) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, params := range l.seen {
		if match(params) {
			return i
		}
	}
	return -1
}

func (l *receivedLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.seen...)
}

// plainSocketConn wraps net.Conn without implementing rpc.Bridger so sdk.NewWithConn
// stays on the socket/pipe RPC transport (deliverViaConn with ze.plugin.delivery.timeout)
// instead of switching to DirectBridge.
type plainSocketConn struct {
	net.Conn
}

// syncLogBuffer is a goroutine-safe bytes.Buffer for capturing slog JSON records
// while delivery and supervisor goroutines run concurrently.
type syncLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureRetentionJSONLog redirects the package logger to a WARN-level JSON
// handler and resets the operational report bus for the duration of the test.
func captureRetentionJSONLog(t *testing.T) *syncLogBuffer {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	buf := &syncLogBuffer{}
	captured := slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	oldLogger := logger
	logger = func() *slog.Logger { return captured }
	t.Cleanup(func() { logger = oldLogger })
	return buf
}

// TestPeerDownReachesDependencyAfterDependentAnswered proves sequential
// acknowledged delivery in reverse dependency order.
//
// VALIDATES: AC-12 -- a dependency receives a peer-down only after its
// dependent has answered that peer-down.
// PREVENTS: parallel or unacknowledged peer-state delivery reaching a
// dependency (such as bgp-rib) before its dependent (such as bgp-gr) finished
// processing the down event.
func TestPeerDownReachesDependencyAfterDependentAnswered(t *testing.T) {
	srv, _ := newBarrierTestServer(t)

	// Name the dependency alphabetically before the dependent so name order
	// cannot accidentally produce the expected order.
	depProc, depConn := newConfiguredProcWithConn(t, plugin.PluginConfig{Name: "aaa-rib", Internal: true, Run: "ze.bgp-rib"})
	dependentProc, dependentConn := newConfiguredProcWithConn(t, plugin.PluginConfig{Name: "zzz-gr", Internal: true, Run: "ze.bgp-gr"})
	subscribeState(srv, depProc)
	subscribeState(srv, dependentProc)
	attachForDelivery(t, srv, testPeerInfo(), depProc.Name(), dependentProc.Name())

	dependentReceived := make(chan struct{})
	releaseDependent := make(chan struct{})
	depReceived := make(chan struct{})

	var orderMu sync.Mutex
	var order []string
	recordStep := func(step string) {
		orderMu.Lock()
		order = append(order, step)
		orderMu.Unlock()
	}

	go func() {
		req, err := dependentConn.ReadRequest(t.Context())
		if err != nil {
			return
		}
		recordStep("dependent-received")
		close(dependentReceived)
		<-releaseDependent
		recordStep("dependent-answered")
		_ = dependentConn.SendResult(t.Context(), req.ID, nil) //nolint:errcheck // test responder
	}()

	go func() {
		req, err := depConn.ReadRequest(t.Context())
		if err != nil {
			return
		}
		recordStep("dependency-received")
		_ = depConn.SendResult(t.Context(), req.ID, nil) //nolint:errcheck // test responder
		close(depReceived)
	}()

	deliverDone := make(chan struct{})
	go func() {
		onPeerStateChange(srv, testPeerInfo(), pluginrpc.SessionStateDown, "tcp-failure")
		close(deliverDone)
	}()

	select {
	case <-dependentReceived:
	case <-time.After(5 * time.Second):
		t.Fatal("dependent never received peer-down")
	}

	select {
	case <-depReceived:
		t.Fatal("dependency received peer-down before dependent answered")
	default:
	}

	close(releaseDependent)

	select {
	case <-deliverDone:
	case <-time.After(5 * time.Second):
		t.Fatal("peer-down delivery did not finish after dependent answered")
	}
	select {
	case <-depReceived:
	case <-time.After(5 * time.Second):
		t.Fatal("dependency never received peer-down after dependent answered")
	}

	orderMu.Lock()
	got := append([]string(nil), order...)
	orderMu.Unlock()
	require.Equal(t, []string{"dependent-received", "dependent-answered", "dependency-received"}, got)
}

// TestPeerDownDeliveryFailureEndsDependentBeforeDependency proves that when a
// recipient fails a peer-state delivery while the daemon is running,
// deliverPeerState logs a Warn naming the plugin, peer, event, and
// ze.plugin.delivery.timeout, stops that failed generation so superviseProcess
// raises ProcessManager.ReportCrash and applies its declared failure policy,
// and then continues delivering the DOWN to remaining recipients.
//
// VALIDATES: AC-13 -- both forked timeout (deliverViaConn) and internal handler
// error (DirectBridge) end the failed dependent generation, run its failure
// policy, and still deliver the DOWN to the dependency after it.
// PREVENTS: a failed dependent staying alive with stale state after missing a
// peer-down, or a failed recipient blocking delivery to remaining recipients.
func TestPeerDownDeliveryFailureEndsDependentBeforeDependency(t *testing.T) {
	stateRecv := []pluginrpc.MessageReceiveDecl{{Message: bgpevents.Namespace + ":" + bgpevents.EventState}}

	for _, tc := range []struct {
		name      string
		forked    bool
		policy    pluginrpc.FailurePolicy
		wantStart int64
	}{
		{
			name:      "internal handler error ends generation and runs restart policy",
			forked:    false,
			policy:    pluginrpc.FailureRestart,
			wantStart: 2,
		},
		{
			name:      "forked timeout ends generation and runs ignore policy",
			forked:    true,
			policy:    pluginrpc.FailureIgnore,
			wantStart: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := registry.Snapshot()
			t.Cleanup(func() { registry.Restore(snap) })

			logBuf := captureRetentionJSONLog(t)

			depName := "aaa-fail-dep"
			dependentName := "zzz-fail-dependent"
			if tc.forked {
				depName = "aaa-timeout-dep"
				dependentName = "zzz-timeout-dependent"
			}

			var dependentStarts atomic.Int64
			var depGotDown atomic.Int64
			var orderMu sync.Mutex
			var order []string
			recordOrder := func(step string) {
				orderMu.Lock()
				order = append(order, step)
				orderMu.Unlock()
			}

			unblockTimeout := make(chan struct{})
			var unblockOnce sync.Once
			releaseTimeout := func() { unblockOnce.Do(func() { close(unblockTimeout) }) }

			require.NoError(t, registry.Register(registry.Registration{
				Name:        depName,
				Description: "test dependency receiving peer-down",
				Receives:    stateRecv,
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn(depName, conn)
					p.OnStructuredEvent(func(evs []any) error {
						for _, raw := range evs {
							if se, ok := raw.(*pluginrpc.StructuredEvent); ok && se.State == pluginrpc.SessionStateDown {
								recordOrder("dependency-down")
								depGotDown.Add(1)
							}
						}
						return nil
					})
					if err := p.Run(context.Background(), &sdk.Registration{Receives: stateRecv}); err != nil {
						return 1
					}
					return 0
				},
				CLIHandler: func([]string) int { return 0 },
			}))

			require.NoError(t, registry.Register(registry.Registration{
				Name:         dependentName,
				Description:  "test dependent failing peer-down delivery",
				Dependencies: []string{depName},
				Receives:     stateRecv,
				RunEngine: func(conn net.Conn) int {
					gen := dependentStarts.Add(1)
					useConn := conn
					if tc.forked {
						useConn = plainSocketConn{Conn: conn}
					}
					p := sdk.NewWithConn(dependentName, useConn)
					if tc.forked {
						p.OnEvent(func(ev string) error {
							if gen == 1 && strings.Contains(ev, "down") {
								recordOrder("dependent-timeout-start")
								<-unblockTimeout
							}
							return nil
						})
					} else {
						p.OnStructuredEvent(func(evs []any) error {
							if gen == 1 {
								for _, raw := range evs {
									if se, ok := raw.(*pluginrpc.StructuredEvent); ok && se.State == pluginrpc.SessionStateDown {
										recordOrder("dependent-handler-error")
										return errors.New("simulated peer-down handler error")
									}
								}
							}
							return nil
						})
					}
					if err := p.Run(context.Background(), &sdk.Registration{
						Dependencies:  []string{depName},
						FailurePolicy: tc.policy,
						Receives:      stateRecv,
					}); err != nil {
						return 1
					}
					return 0
				},
				CLIHandler: func([]string) int { return 0 },
			}))

			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)

			plugins := []plugin.PluginConfig{
				{Name: depName, Internal: true, Run: "ze." + depName, Encoder: plugin.EncodingJSON},
				{Name: dependentName, Internal: true, Run: "ze." + dependentName, Encoder: plugin.EncodingJSON},
			}
			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{
				Plugins:         plugins,
				ConfigNeedHolds: config.ConfigNeedHolds(map[string]any{}),
			}, nil)
			require.NoError(t, err)
			srv.SetProcessSpawner(&openObserverSpawner{ctx: ctx})
			require.NoError(t, srv.StartWithContext(ctx))
			t.Cleanup(srv.Stop)
			t.Cleanup(releaseTimeout)
			require.NoError(t, srv.WaitForStartupComplete(ctx))

			pm := srv.ProcessManager()
			require.NotNil(t, pm)
			firstGen := pm.Get(keytest.Default(dependentName))
			require.NotNil(t, firstGen)

			peer := &plugin.PeerInfo{
				Name:    "gr-peer",
				Address: netip.MustParseAddr("192.0.2.10"),
				PeerAS:  pluginrpc.RemoteASOf(65001),
			}
			srv.UpdateDeliveryGraph(bgpevents.Namespace, []pluginserver.DeliveryPeer{{
				Addr:           peer.AddrStr(),
				Name:           peer.Name,
				Path:           "/bgp/peer/" + peer.Name,
				SecondaryPaths: []string{"/bgp/ip/" + peer.AddrStr()},
			}})

			onPeerStateChange(srv, peer, pluginrpc.SessionStateDown, "tcp-failure")
			releaseTimeout()

			// Dependent generation 1 must have been stopped.
			select {
			case <-firstGen.Done():
			case <-time.After(5 * time.Second):
				t.Fatal("failed dependent generation was not stopped by deliverPeerState")
			}

			// Dependency must still receive the DOWN, strictly after the dependent failed.
			require.Equal(t, int64(1), depGotDown.Load(), "dependency must receive peer-down after failed dependent")
			orderMu.Lock()
			gotOrder := append([]string(nil), order...)
			orderMu.Unlock()
			require.Len(t, gotOrder, 2)
			require.Equal(t, "dependency-down", gotOrder[1])

			// Warn log must name the plugin, peer, event, timeout env, and doctor code.
			logs := logBuf.String()
			require.Contains(t, logs, dependentName)
			require.Contains(t, logs, peer.AddrStr())
			require.Contains(t, logs, "peer-state")
			require.Contains(t, logs, "ze.plugin.delivery.timeout")
			require.Contains(t, logs, CodeDoctorBGPPluginEventsUndelivered)

			// Supervisor must raise ProcessManager.ReportCrash and apply the declared policy.
			require.Eventually(t, func() bool {
				for _, issue := range report.Errors(0) {
					if issue.Code == diagnostic.CodeDoctorPluginCrashed && issue.Subject == dependentName {
						return true
					}
				}
				return false
			}, 10*time.Second, 10*time.Millisecond, "supervisor never raised plugin-crash report for failed dependent")

			if tc.policy == pluginrpc.FailureRestart {
				require.Eventually(t, func() bool {
					if dependentStarts.Load() < tc.wantStart {
						return false
					}
					cur := pm.Get(keytest.Default(dependentName))
					return cur != nil && cur != firstGen && cur.Stage() == plugin.StageRunning
				}, 10*time.Second, 10*time.Millisecond, "restart policy did not start replacement generation")
			} else {
				require.Eventually(t, func() bool {
					rec, ok := pm.StopOf(keytest.Default(dependentName))
					return ok && rec.Cause == process.StopPolicyExit
				}, 10*time.Second, 10*time.Millisecond, "ignore policy did not record plugin stopped")
			}
		})
	}
}

// TestPeerDownDeliveryFailureDuringStopEndsNothing proves the two AC-13
// survivors: a delivery failure while the daemon is stopping ends nothing, and
// a refused enqueue for an already-stopping recipient is served past without
// stopping it a second time.
//
// VALIDATES: AC-13 survivors -- daemon stop drain/teardown and already-stopping
// recipient.
// PREVENTS: spurious plugin stops and crash warnings during orderly daemon
// shutdown, or a second stop blocking remaining recipients.
func TestPeerDownDeliveryFailureDuringStopEndsNothing(t *testing.T) {
	t.Run("daemon stopping ends nothing", func(t *testing.T) {
		logBuf := captureRetentionJSONLog(t)
		srv, _ := newBarrierTestServer(t)

		proc, conn := newConfiguredProcWithConn(t, plugin.PluginConfig{Name: "zzz-gr", Internal: true, Run: "ze.bgp-gr"})
		subscribeState(srv, proc)
		attachForDelivery(t, srv, testPeerInfo(), proc.Name())

		// Responder returns an RPC error on peer-down.
		go func() {
			req, err := conn.ReadRequest(t.Context())
			if err != nil {
				return
			}
			_ = conn.SendError(t.Context(), req.ID, "handler failed during stop") //nolint:errcheck // test responder
		}()

		// Mark daemon stop under way (as BeginDrain / shutdown does while s.Context() is still live).
		srv.SignalShutdownRequested()
		require.True(t, srv.IsStopping())

		onPeerStateChange(srv, testPeerInfo(), pluginrpc.SessionStateDown, "local-close")

		select {
		case <-proc.Done():
			t.Fatal("deliverPeerState must not stop a recipient when the daemon is already stopping")
		default:
		}
		require.Empty(t, logBuf.String(), "deliverPeerState must not log delivery-failure warnings during daemon stop")
	})

	t.Run("already-stopping recipient served past without second stop", func(t *testing.T) {
		logBuf := captureRetentionJSONLog(t)
		srv, _ := newBarrierTestServer(t)

		stoppingProc, _ := newConfiguredProcWithConn(t, plugin.PluginConfig{Name: "zzz-gr", Internal: true, Run: "ze.bgp-gr"})
		depProc, depConn := newConfiguredProcWithConn(t, plugin.PluginConfig{Name: "aaa-rib", Internal: true, Run: "ze.bgp-rib"})
		subscribeState(srv, stoppingProc)
		subscribeState(srv, depProc)
		attachForDelivery(t, srv, testPeerInfo(), stoppingProc.Name(), depProc.Name())

		// Stop the dependent beforehand so Deliver refuses enqueue.
		stoppingProc.Stop()

		depGotDown := make(chan struct{})
		go func() {
			req, err := depConn.ReadRequest(t.Context())
			if err != nil {
				return
			}
			_ = depConn.SendResult(t.Context(), req.ID, nil) //nolint:errcheck // test responder
			close(depGotDown)
		}()

		onPeerStateChange(srv, testPeerInfo(), pluginrpc.SessionStateDown, "tcp-failure")

		select {
		case <-depGotDown:
		case <-time.After(5 * time.Second):
			t.Fatal("dependency never received peer-down after already-stopping dependent")
		}
		require.NotContains(t, logBuf.String(), "stopping plugin after peer-state delivery failed")
	})
}

// TestPeerStateOrderFailureNeverOrdersByName proves that even if a dependency
// cycle reaches sortByReverseDependencyTier through a seam, delivery never
// falls back to ascending process name order: it logs at Error naming the
// recipients and that their order is undefined, and sorts by the compiled-in
// registry edges alone (leaving out the forked programs' declared edges).
//
// VALIDATES: AC-16 -- no name-order fallback when TopologicalGraphTiers fails.
// PREVENTS: an operator alias (such as aaa-rib beside zzz-gr) silently
// inverting bgp-gr and bgp-rib on peer-down.
func TestPeerStateOrderFailureNeverOrdersByName(t *testing.T) {
	logBuf := captureRetentionJSONLog(t)

	// Name the compiled plugins so ascending name order (aaa-rib, ext-cycle, zzz-gr)
	// is the opposite of compiled reverse-dependency order (zzz-gr before aaa-rib).
	ribProc := process.NewProcess(plugin.PluginConfig{Name: "aaa-rib", Internal: true, Run: "ze.bgp-rib"})
	grProc := process.NewProcess(plugin.PluginConfig{Name: "zzz-gr", Internal: true, Run: "ze.bgp-gr"})
	extCycle := process.NewProcess(plugin.PluginConfig{Name: "ext-cycle", Run: "/external/cycle"})
	// Seam: inject a Stage 1 cycle (bgp-gr -> ext-cycle via bgp-rib, ext-cycle -> bgp-gr)
	// that Stage 1 cycle refusal normally rejects.
	extCycle.SetRegistration(&plugin.PluginRegistration{
		Name:         "bgp-rib",
		Dependencies: []string{"bgp-gr"},
	})

	procs := []*process.Process{ribProc, extCycle, grProc}
	sortByReverseDependencyTier(procs)

	got := make([]string, 0, len(procs))
	for _, p := range procs {
		got = append(got, p.Name())
	}

	require.Equal(t, []string{"zzz-gr", "aaa-rib", "ext-cycle"}, got,
		"order failure must use compiled registry tiers (zzz-gr before aaa-rib), never ascending name order")

	logs := logBuf.String()
	require.Contains(t, logs, `"level":"ERROR"`)
	require.Contains(t, logs, "undefined")
	require.Contains(t, logs, "aaa-rib")
	require.Contains(t, logs, "zzz-gr")
	require.Contains(t, logs, "ext-cycle")
	require.Contains(t, logs, diagnostic.CodeDoctorInternalDefect)
}
