// Design: docs/architecture/api/process-protocol.md -- Export filter definition change
// Related: register.go -- bgpBusReceives, EventFilterDefinitionChanged message registration
// Related: ../reactor/reactor_filter_events.go -- onFilterDefinitionChanged engine subscriber
// Related: ../filterapi/definition_notice.go -- DefinitionSends, DefinitionPublisher

package plugin

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_family"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_irr"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_modify"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/filter_remove_private_as"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/role"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	filterDefChildMarker  = "ze-filter-def-registration-child"
	filterDefGrantArg     = "grant"
	filterDefOmitArg      = "omit"
	filterDefObserverName = "filter-def-test-observer"
	filterDefExportMember = "EXPORT"
	filterDefBootVersion  = "boot"
	filterDefWaitBound    = 10 * time.Second
	filterDefIRRPlugin    = "bgp-filter-irr"
)

var filterDefEmitters = []string{
	"bgp-filter-community",
	"bgp-filter-family",
	"bgp-filter-modify",
	"bgp-filter-remove-private-as",
	"bgp-role",
}

type peerWatermarkSnapshot struct {
	generation uint64
	from       uint64
}

type filterDefTestSpawner struct {
	ctx      context.Context
	acceptor *pluginipc.PluginAcceptor
	mu       sync.Mutex
	manager  *process.ProcessManager
	sealed   bool
}

func (s *filterDefTestSpawner) SpawnMore(configs []plugin.PluginConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sealed {
		return process.ErrDaemonStopping
	}
	if s.manager != nil {
		return s.manager.StartMore(configs)
	}
	s.manager = process.NewProcessManager(configs)
	if s.acceptor != nil {
		s.manager.SetAcceptor(s.acceptor)
	}
	return s.manager.StartWithContext(s.ctx)
}

func (s *filterDefTestSpawner) GetProcessManager() any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.manager
}

func (s *filterDefTestSpawner) SealProcessAdmission() func() {
	s.mu.Lock()
	s.sealed = true
	s.mu.Unlock()
	return func() {}
}

func (s *filterDefTestSpawner) stop() {
	s.mu.Lock()
	manager := s.manager
	s.mu.Unlock()
	if manager != nil {
		manager.Stop()
	}
}

type filterDefObserverGate struct {
	mu      sync.Mutex
	entered chan struct{}
	release chan struct{}
	done    chan struct{}
}

func newFilterDefObserverGate() *filterDefObserverGate {
	return &filterDefObserverGate{
		entered: make(chan struct{}, 1),
		release: make(chan struct{}),
		done:    make(chan struct{}, 1),
	}
}

func (g *filterDefObserverGate) rearm() (entered <-chan struct{}, release func(), done <-chan struct{}) {
	e := make(chan struct{}, 1)
	r := make(chan struct{})
	d := make(chan struct{}, 1)
	g.mu.Lock()
	g.entered = e
	g.release = r
	g.done = d
	g.mu.Unlock()
	var once sync.Once
	return e, func() { once.Do(func() { close(r) }) }, d
}

func (g *filterDefObserverGate) handle(_ string) error {
	g.mu.Lock()
	entered, release, done := g.entered, g.release, g.done
	g.mu.Unlock()
	select {
	case entered <- struct{}{}:
	default:
	}
	<-release
	select {
	case done <- struct{}{}:
	default:
	}
	return nil
}

type filterDefEngineGate struct {
	mu      sync.Mutex
	entered chan struct{}
	release chan struct{}
}

func newFilterDefEngineGate() *filterDefEngineGate {
	r := make(chan struct{})
	close(r)
	return &filterDefEngineGate{
		entered: make(chan struct{}, 1),
		release: r,
	}
}

func (g *filterDefEngineGate) rearm() (entered <-chan struct{}, release func()) {
	e := make(chan struct{}, 1)
	r := make(chan struct{})
	g.mu.Lock()
	g.entered = e
	g.release = r
	g.mu.Unlock()
	var once sync.Once
	return e, func() { once.Do(func() { close(r) }) }
}

func (g *filterDefEngineGate) handle(_ any) {
	g.mu.Lock()
	entered, release := g.entered, g.release
	g.mu.Unlock()
	select {
	case entered <- struct{}{}:
	default:
	}
	<-release
}

type filterDefHarness struct {
	server        *pluginserver.Server
	reactor       *reactor.Reactor
	matchingPeer  *reactor.Peer
	unrelatedPeer *reactor.Peer
	emitterProc   *process.Process
	observerGate  *filterDefObserverGate
}

// TestFilterDefinitionEventChild is the real TLS subprocess target used by
// TestFilterDefinitionEventRegistration to exercise the forked plugin transport.
func TestFilterDefinitionEventChild(t *testing.T) {
	if !slices.Contains(os.Args, filterDefChildMarker) {
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	name := env.Get("ze.plugin.name")
	p, err := sdk.NewFromEnv(name)
	require.NoError(t, err)
	defer p.Close() //nolint:errcheck // The parent owns transport shutdown.

	newFilterDefTestTx(p, name).Register(p)
	var sends []rpc.MessageSendDecl
	if slices.Contains(os.Args, filterDefGrantArg) {
		sends = filterapi.DefinitionSends()
	}
	// Closing the TLS stream is the parent's normal teardown, not a second verdict.
	_ = p.Run(ctx, &sdk.Registration{
		WantsConfig: []string{configRootBGP},
		Sends:       sends,
	})
}

// TestFilterDefinitionEventRegistration proves the end-to-end bus contract and
// synchronous watermark ordering of bgp:filter-definition-changed (AC-8).
//
// VALIDATES: the BGP event registry defines bgp:filter-definition-changed as a
// tagless message; all five export-definition emitters declare the same grant
// in both compiled registry.Registration.Sends and real Stage 1
// sdk.Registration.Sends; bgp declares receiving it in bgpBusReceives, compiled
// Receives, and real Stage 1 Receives; the real bus gate delivers with the
// Stage 1 grant and refuses when each emitter's Stage 1 grant is omitted on
// both DirectBridge and forked transports; blocking the inline engine callback
// prevents ConfigTx.Apply and Rollback from acknowledging, and releasing it
// while a queued process observer stays paused leaves the matching peer's new
// watermark visible at acknowledgment, with both a paused process observer and
// zero process observers on both transports; bgp-filter-irr declares no send
// grant and emits nothing on import config changes or rollback.
// PREVENTS: Stage 1 and compiled Sends drifting apart, an undeclared emitter
// bypassing checkEngineOpBusSend, Apply/Rollback acknowledging before the
// reactor updates export watermarks, or an import-only filter emitting export
// invalidations.
//
// MUTATION: omit filterapi.DefinitionSends() from any emitter's Stage 1
// sdk.Registration or from bgpBusReceives(), or dispatch onFilterDefinitionChanged
// asynchronously after deliverEventCaptured returns, and this test goes red.
func TestFilterDefinitionEventRegistration(t *testing.T) {
	filterDefMsg := bgpevents.Namespace + ":" + bgpevents.EventFilterDefinitionChanged

	t.Run("registry-and-bgp-receive", func(t *testing.T) {
		require.True(t, events.IsValidEvent(bgpevents.Namespace, bgpevents.EventFilterDefinitionChanged),
			"bgp:filter-definition-changed must be valid in the BGP event namespace")

		def, ok := events.LookupMessage(filterDefMsg)
		require.True(t, ok, "bgp:filter-definition-changed must be registered as a bus message")
		assert.Equal(t, bgpevents.Namespace, def.Namespace)
		assert.Equal(t, bgpevents.EventFilterDefinitionChanged, def.Name)
		assert.Equal(t, filterDefMsg, def.FullName())
		assert.Empty(t, def.Tags, "bgp:filter-definition-changed must be tagless")

		wantReceive := rpc.MessageReceiveDecl{Message: filterDefMsg}
		assert.Contains(t, bgpBusReceives(), wantReceive, "bgpBusReceives must declare bgp:filter-definition-changed")

		bgpReg := registry.Lookup(pluginNameBGP)
		require.NotNil(t, bgpReg)
		assert.Contains(t, bgpReg.Receives, wantReceive, "compiled bgp registration must declare receiving bgp:filter-definition-changed")

		stage1 := captureStage1Declaration(t, pluginNameBGP, runBGPEngine)
		assert.Contains(t, stage1.Receives, wantReceive, "Stage 1 bgp registration must declare receiving bgp:filter-definition-changed")
		assert.Equal(t, bgpBusReceives(), stage1.Receives, "Stage 1 and compiled bgp Receives must agree")
	})

	t.Run("emitters-stage1-and-compiled-sends", func(t *testing.T) {
		wantSend := rpc.MessageSendDecl{Message: filterDefMsg}
		for _, emitter := range filterDefEmitters {
			t.Run(emitter, func(t *testing.T) {
				reg := registry.Lookup(emitter)
				require.NotNil(t, reg, "emitter %s must be registered", emitter)
				require.NotNil(t, reg.RunEngine, "emitter %s must have RunEngine", emitter)
				assert.Contains(t, reg.Sends, wantSend, "compiled %s Sends must declare %s", emitter, filterDefMsg)

				stage1 := captureStage1Declaration(t, emitter, reg.RunEngine)
				assert.Contains(t, stage1.Sends, wantSend, "Stage 1 %s Sends must declare %s", emitter, filterDefMsg)
				assert.Equal(t, reg.Sends, stage1.Sends, "compiled and Stage 1 Sends must match for %s", emitter)
			})
		}
	})

	t.Run("bus-gate-grant-and-omission", func(t *testing.T) {
		for _, forked := range []bool{false, true} {
			transportName := "direct-bridge"
			if forked {
				transportName = "forked"
			}
			t.Run(transportName, func(t *testing.T) {
				for _, emitter := range filterDefEmitters {
					t.Run(emitter, func(t *testing.T) {
						t.Run("declared-grant-delivers", func(t *testing.T) {
							h := startFilterDefHarness(t, emitter, forked, true, false)
							matchBefore := readPeerWatermark(h.matchingPeer)
							otherBefore := readPeerWatermark(h.unrelatedPeer)

							verifyAndApplyVersion(t, h.emitterProc, "v2")

							matchAfter := readPeerWatermark(h.matchingPeer)
							otherAfter := readPeerWatermark(h.unrelatedPeer)
							assert.Equal(t, matchBefore.generation+1, matchAfter.generation)
							assert.Greater(t, matchAfter.from, matchBefore.from)
							assert.Equal(t, otherBefore, otherAfter)
						})

						t.Run("omitted-stage1-grant-refused", func(t *testing.T) {
							h := startFilterDefHarness(t, emitter, forked, false, false)
							matchBefore := readPeerWatermark(h.matchingPeer)
							otherBefore := readPeerWatermark(h.unrelatedPeer)

							ctx, cancel := context.WithTimeout(t.Context(), filterDefWaitBound)
							defer cancel()
							verifyOut, err := h.emitterProc.Conn().SendConfigVerify(ctx, filterDefVersionSection("v2"))
							require.NoError(t, err)
							require.Equal(t, rpc.StatusOK, verifyOut.Status)

							applyOut, err := h.emitterProc.Conn().SendConfigApply(ctx, nil)
							require.NoError(t, err)
							require.NotEqual(t, rpc.StatusOK, applyOut.Status,
								"omitting Stage 1 bus grant must refuse Apply when emitting %s", filterDefMsg)
							assert.Contains(t, applyOut.Error, "its registration does not declare sending "+filterDefMsg,
								"refusal must come from the real bus send gate (checkEngineOpBusSend)")

							assert.Equal(t, matchBefore, readPeerWatermark(h.matchingPeer),
								"refused emit must not advance matching peer watermark")
							assert.Equal(t, otherBefore, readPeerWatermark(h.unrelatedPeer),
								"refused emit must not advance unrelated peer watermark")
						})
					})
				}
			})
		}
	})

	t.Run("inline-callback-blocks-ack-until-released", func(t *testing.T) {
		for _, forked := range []bool{false, true} {
			transportName := "direct-bridge"
			if forked {
				transportName = "forked"
			}
			t.Run(transportName, func(t *testing.T) {
				for _, withObserver := range []bool{true, false} {
					observerName := "zero-process-observers"
					if withObserver {
						observerName = "paused-process-observer"
					}
					t.Run(observerName, func(t *testing.T) {
						h := startFilterDefHarness(t, filterDefEmitters[0], forked, true, withObserver)
						engineGate := newFilterDefEngineGate()
						unsub := h.server.SubscribeEngineEvent(bgpevents.Namespace, bgpevents.EventFilterDefinitionChanged, engineGate.handle)
						t.Cleanup(unsub)

						// Apply phase: block inline engine callback, keep process observer paused.
						assertBlockedNoticeRaisesWatermarkAtAck(t, h, engineGate, withObserver, "apply", func(ctx context.Context) error {
							verifyOut, err := h.emitterProc.Conn().SendConfigVerify(ctx, filterDefVersionSection("v2"))
							if err != nil {
								return err
							}
							if verifyOut.Status != rpc.StatusOK {
								return &rpc.RPCCallError{Message: "verify refused: " + verifyOut.Error}
							}
							applyOut, err := h.emitterProc.Conn().SendConfigApply(ctx, nil)
							if err != nil {
								return err
							}
							if applyOut.Status != rpc.StatusOK {
								return &rpc.RPCCallError{Message: "apply refused: " + applyOut.Error}
							}
							return nil
						})

						// Rollback phase: repeat the exact same ordering proof.
						assertBlockedNoticeRaisesWatermarkAtAck(t, h, engineGate, withObserver, "rollback", func(ctx context.Context) error {
							return h.emitterProc.Conn().SendConfigRollback(ctx, "tx-filter-def-rollback")
						})
					})
				}
			})
		}
	})

	t.Run("irr-import-changes-send-nothing", func(t *testing.T) {
		irrReg := registry.Lookup(filterDefIRRPlugin)
		require.NotNil(t, irrReg, "bgp-filter-irr must be registered")
		wantSend := rpc.MessageSendDecl{Message: filterDefMsg}
		assert.NotContains(t, irrReg.Sends, wantSend,
			"bgp-filter-irr compiled Sends must not declare %s", filterDefMsg)

		stage1 := captureStage1Declaration(t, filterDefIRRPlugin, irrReg.RunEngine)
		assert.NotContains(t, stage1.Sends, wantSend,
			"bgp-filter-irr Stage 1 Sends must not declare %s", filterDefMsg)

		ctx, cancel := context.WithTimeout(t.Context(), filterDefWaitBound)
		t.Cleanup(cancel)

		srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{
			Plugins: []plugin.PluginConfig{{
				Name:     filterDefIRRPlugin,
				Internal: true,
				Encoder:  plugin.EncodingJSON,
			}},
		}, nil)
		require.NoError(t, err)

		spawner := &filterDefTestSpawner{ctx: ctx}
		srv.SetProcessSpawner(spawner)
		t.Cleanup(spawner.stop)
		t.Cleanup(func() {
			srv.Stop()
			stopCtx, stopCancel := context.WithTimeout(context.Background(), filterDefWaitBound)
			defer stopCancel()
			_ = srv.Wait(stopCtx)
		})

		var notices atomic.Int32
		unsub := srv.SubscribeEngineEvent(bgpevents.Namespace, bgpevents.EventFilterDefinitionChanged, func(_ any) {
			notices.Add(1)
		})
		t.Cleanup(unsub)

		require.NoError(t, srv.StartWithContext(ctx))
		require.NoError(t, srv.WaitForStartupComplete(ctx))

		irrProc := srv.ProcessManager().GetProcess(filterDefIRRPlugin)
		require.NotNil(t, irrProc)

		verifyAndApplyIRR := func(asSet string) {
			t.Helper()
			data := `{"bgp":{"peer":{"10.0.0.1":{` +
				`"session":{"asn":{"remote":"65001"},"irr":{"as-set":"` + asSet + `"}},` +
				`"filter":{"import":{"filters":["bgp-filter-irr:65001"],"final":"accept"}}}}}}`
			verifyOut, verifyErr := irrProc.Conn().SendConfigVerify(ctx, []rpc.ConfigSection{{Root: configRootBGP, Data: data}})
			require.NoError(t, verifyErr)
			require.Equal(t, rpc.StatusOK, verifyOut.Status, "IRR verify refused: %s", verifyOut.Error)
			applyOut, applyErr := irrProc.Conn().SendConfigApply(ctx, nil)
			require.NoError(t, applyErr)
			require.Equal(t, rpc.StatusOK, applyOut.Status, "IRR apply refused: %s", applyOut.Error)
		}

		verifyAndApplyIRR("AS-ONE")
		verifyAndApplyIRR("AS-TWO")
		require.NoError(t, irrProc.Conn().SendConfigRollback(ctx, "tx-irr-rollback"))
		assert.Zero(t, notices.Load(), "bgp-filter-irr import config apply and rollback must emit zero filter-definition-changed notices")
	})
}

// assertBlockedNoticeRaisesWatermarkAtAck runs op (Apply or Rollback), proves
// op cannot acknowledge while the inline engine callback is held, releases the
// inline callback while any queued process observer remains paused, and asserts
// the matching peer's watermark is already raised at acknowledgment.
func assertBlockedNoticeRaisesWatermarkAtAck(
	t *testing.T,
	h *filterDefHarness,
	engineGate *filterDefEngineGate,
	withObserver bool,
	phase string,
	op func(context.Context) error,
) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), filterDefWaitBound)
	defer cancel()

	matchBefore := readPeerWatermark(h.matchingPeer)
	otherBefore := readPeerWatermark(h.unrelatedPeer)

	engineEntered, releaseEngine := engineGate.rearm()
	defer releaseEngine()

	var observerEntered, observerDone <-chan struct{}
	var releaseObserver func()
	if withObserver {
		observerEntered, releaseObserver, observerDone = h.observerGate.rearm()
		defer releaseObserver()
	}

	opDone := make(chan error, 1)
	go func() {
		opDone <- op(ctx)
	}()

	select {
	case <-engineEntered:
	case err := <-opDone:
		t.Fatalf("%s returned before entering inline engine callback: %v", phase, err)
	case <-ctx.Done():
		t.Fatalf("%s did not enter inline engine callback: %v", phase, ctx.Err())
	}

	if withObserver {
		select {
		case <-observerEntered:
		case err := <-opDone:
			t.Fatalf("%s returned while inline engine callback was blocked: %v", phase, err)
		case <-ctx.Done():
			t.Fatalf("%s queued process observer did not receive notice: %v", phase, ctx.Err())
		}
	}

	// While the inline engine callback is blocked, Apply/Rollback cannot acknowledge.
	select {
	case err := <-opDone:
		t.Fatalf("%s acknowledged while inline engine callback was still blocked: %v", phase, err)
	default:
	}

	// Release only the inline engine callback; the queued process observer stays paused.
	releaseEngine()

	select {
	case err := <-opDone:
		require.NoError(t, err, "%s must succeed once inline engine callback returns", phase)
	case <-ctx.Done():
		t.Fatalf("%s did not acknowledge after inline engine callback released: %v", phase, ctx.Err())
	}

	// At acknowledgment, with the process observer still paused, the matching
	// peer's watermark must already reflect the change.
	matchAfter := readPeerWatermark(h.matchingPeer)
	otherAfter := readPeerWatermark(h.unrelatedPeer)
	assert.Equal(t, matchBefore.generation+1, matchAfter.generation,
		"%s must raise matching peer export generation before acknowledgment", phase)
	assert.Greater(t, matchAfter.from, matchBefore.from,
		"%s must raise matching peer export watermark before acknowledgment", phase)
	assert.Equal(t, otherBefore, otherAfter,
		"%s must leave unrelated peer watermark unchanged", phase)

	if withObserver {
		// Confirm the observer was genuinely still paused at acknowledgment.
		select {
		case <-observerDone:
			t.Fatalf("%s process observer finished before being released", phase)
		default:
		}
		releaseObserver()
		select {
		case <-observerDone:
		case <-ctx.Done():
			t.Fatalf("%s process observer did not finish after release: %v", phase, ctx.Err())
		}
	}
}

// startFilterDefHarness starts a real pluginserver.Server wired to a real
// reactor.Reactor with one matching peer and one unrelated peer, plus the named
// emitter on either DirectBridge (forked=false) or a real TLS forked child
// (forked=true), and optionally a paused process observer subscribed to
// bgp:filter-definition-changed.
func startFilterDefHarness(
	t *testing.T,
	emitterName string,
	forked, declareGrant, withObserver bool,
) *filterDefHarness {
	t.Helper()
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)

	var observerGate *filterDefObserverGate
	configs := make([]plugin.PluginConfig, 0, 2)

	var acceptor *pluginipc.PluginAcceptor
	if forked {
		certPEM, keyPEM, err := selfcert.GenerateWebCertWithNames("127.0.0.1:0", nil, time.Hour)
		require.NoError(t, err)
		certificate, err := tls.X509KeyPair(certPEM, keyPEM)
		require.NoError(t, err)
		listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
			Certificates: []tls.Certificate{certificate},
			MinVersion:   tls.VersionTLS13,
		})
		require.NoError(t, err)
		acceptor = pluginipc.NewPluginAcceptor(listener, "filter-def-registration-test", certPEM)
		acceptor.Start()
		t.Cleanup(acceptor.Stop)

		executable, err := os.Executable()
		require.NoError(t, err)
		quoted := "'" + strings.ReplaceAll(executable, "'", "'\"'\"'") + "'"
		mode := filterDefOmitArg
		if declareGrant {
			mode = filterDefGrantArg
		}
		configs = append(configs, plugin.PluginConfig{
			Name: emitterName,
			Run:  "exec " + quoted + " -test.run='^TestFilterDefinitionEventChild$' -- " + filterDefChildMarker + " " + mode,
		})
	} else {
		registry.Reset()
		registerFilterDefInternalEmitter(t, emitterName, declareGrant)
		configs = append(configs, plugin.PluginConfig{
			Name:     emitterName,
			Internal: true,
			Encoder:  plugin.EncodingJSON,
		})
	}

	if withObserver {
		observerGate = newFilterDefObserverGate()
		registerFilterDefObserver(t, observerGate)
		configs = append(configs, plugin.PluginConfig{
			Name:     filterDefObserverName,
			Internal: true,
			Encoder:  plugin.EncodingJSON,
		})
	}

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		Plugins:         configs,
		ConfigNeedHolds: config.ConfigNeedHolds(map[string]any{}),
	}, nil)
	require.NoError(t, err)

	spawner := &filterDefTestSpawner{ctx: ctx, acceptor: acceptor}
	srv.SetProcessSpawner(spawner)
	t.Cleanup(spawner.stop)
	t.Cleanup(func() {
		srv.Stop()
		stopCtx, stopCancel := context.WithTimeout(context.Background(), filterDefWaitBound)
		defer stopCancel()
		_ = srv.Wait(stopCtx)
	})

	r := reactor.New(&reactor.Config{Standalone: true})
	r.SetEventBus(srv)

	matchingPolicy, err := filterapi.NewPolicy(
		[]routepolicy.Ref{{Name: emitterName + ":" + filterDefExportMember}},
		routepolicy.FinalAccept,
	)
	require.NoError(t, err)
	unrelatedPolicy, err := filterapi.NewPolicy(
		[]routepolicy.Ref{{Name: "unrelated-filter:OTHER"}},
		routepolicy.FinalAccept,
	)
	require.NoError(t, err)

	matchingSettings := reactor.NewPeerSettings(netip.MustParseAddr("10.0.0.1"), 65000, 65001, 0x01020304)
	matchingSettings.Connection = reactor.ConnectionPassive
	matchingSettings.ExportPolicy = matchingPolicy
	require.NoError(t, r.AddPeer(matchingSettings))

	unrelatedSettings := reactor.NewPeerSettings(netip.MustParseAddr("10.0.0.2"), 65000, 65002, 0x01020304)
	unrelatedSettings.Connection = reactor.ConnectionPassive
	unrelatedSettings.ExportPolicy = unrelatedPolicy
	require.NoError(t, r.AddPeer(unrelatedSettings))

	require.NoError(t, r.StartWithContext(ctx))
	t.Cleanup(func() {
		r.Stop()
		stopCtx, stopCancel := context.WithTimeout(context.Background(), filterDefWaitBound)
		defer stopCancel()
		_ = r.Wait(stopCtx)
	})

	var matchingPeer, unrelatedPeer *reactor.Peer
	for _, peer := range r.Peers() {
		switch peer.Settings().Address.String() {
		case "10.0.0.1":
			matchingPeer = peer
		case "10.0.0.2":
			unrelatedPeer = peer
		}
	}
	require.NotNil(t, matchingPeer)
	require.NotNil(t, unrelatedPeer)

	require.NoError(t, srv.StartWithContext(ctx))
	require.NoError(t, srv.WaitForStartupComplete(ctx))

	emitterProc := srv.ProcessManager().GetProcess(emitterName)
	require.NotNil(t, emitterProc)
	if forked {
		require.True(t, emitterProc.Config().RunsExternalProgram(), "forked case must run an external process")
		require.False(t, emitterProc.Conn().HasBridge(), "forked case must not use DirectBridge")
	} else {
		require.True(t, emitterProc.Conn().HasBridge(), "direct-bridge case must use DirectBridge")
	}

	return &filterDefHarness{
		server:        srv,
		reactor:       r,
		matchingPeer:  matchingPeer,
		unrelatedPeer: unrelatedPeer,
		emitterProc:   emitterProc,
		observerGate:  observerGate,
	}
}

func registerFilterDefInternalEmitter(t *testing.T, emitterName string, declareGrant bool) {
	t.Helper()
	var sends []rpc.MessageSendDecl
	if declareGrant {
		sends = filterapi.DefinitionSends()
	}
	// Compiled and Stage 1 Sends match here so Stage 1 passes and EmitEvent
	// reaches checkEngineOpBusSend on DirectBridge when declareGrant is false.
	reg := registry.Registration{
		Name:        emitterName,
		Description: "filter definition event registration test emitter",
		Sends:       sends,
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(emitterName, conn)
			defer p.Close() //nolint:errcheck // Test harness owns connection shutdown.
			newFilterDefTestTx(p, emitterName).Register(p)
			if err := p.Run(context.Background(), &sdk.Registration{
				WantsConfig: []string{configRootBGP},
				Sends:       sends,
			}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}
	require.NoError(t, registry.Register(reg))
}

func registerFilterDefObserver(t *testing.T, gate *filterDefObserverGate) {
	t.Helper()
	receives := []rpc.MessageReceiveDecl{{Message: bgpevents.Namespace + ":" + bgpevents.EventFilterDefinitionChanged}}
	require.NoError(t, registry.Register(registry.Registration{
		Name:        filterDefObserverName,
		Description: "filter definition event test observer",
		Receives:    receives,
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(filterDefObserverName, conn)
			defer p.Close() //nolint:errcheck // Test harness owns connection shutdown.
			p.OnEvent(gate.handle)
			if err := p.Run(context.Background(), &sdk.Registration{
				Receives: receives,
			}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))
}

func newFilterDefTestTx(notifier filterapi.DefinitionNotifier, pluginName string) *sdk.ConfigTx[string] {
	parse := func(sections []sdk.ConfigSection) (string, bool, error) {
		for _, s := range sections {
			if s.Root != configRootBGP {
				continue
			}
			var doc struct {
				Version string `json:"version"`
			}
			if err := json.Unmarshal([]byte(s.Data), &doc); err != nil {
				return "", false, err
			}
			if doc.Version != "" {
				return doc.Version, true, nil
			}
		}
		return filterDefBootVersion, true, nil
	}
	changed := func(before, after string) []string {
		if before == after {
			return nil
		}
		return []string{filterDefExportMember}
	}
	published := filterapi.NewDefinitionPublisher(notifier, pluginName, changed, func(string) {})
	install := func(version string) error {
		return published.Publish(context.Background(), version)
	}
	return sdk.NewConfigTx(filterDefBootVersion, parse, install)
}

func filterDefVersionSection(version string) []rpc.ConfigSection {
	return []rpc.ConfigSection{{Root: configRootBGP, Data: `{"version":"` + version + `"}`}}
}

func verifyAndApplyVersion(t *testing.T, proc *process.Process, version string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), filterDefWaitBound)
	defer cancel()
	verifyOut, err := proc.Conn().SendConfigVerify(ctx, filterDefVersionSection(version))
	require.NoError(t, err)
	require.Equal(t, rpc.StatusOK, verifyOut.Status, "verify refused: %s", verifyOut.Error)

	applyOut, err := proc.Conn().SendConfigApply(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, rpc.StatusOK, applyOut.Status, "apply refused: %s", applyOut.Error)
}

// captureStage1Declaration runs runEngine on one end of net.Pipe, reads its
// real Stage 1 declare-registration request, decodes it with rpc.DecodeDeclaration,
// and closes the pipe so the plugin goroutine exits cleanly.
func captureStage1Declaration(t *testing.T, name string, runEngine func(net.Conn) int) rpc.DeclareRegistrationInput {
	t.Helper()
	engConn, plugConn := net.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- runEngine(plugConn)
	}()

	pc := pluginipc.NewPluginConn(engConn, engConn)
	ctx, cancel := context.WithTimeout(t.Context(), filterDefWaitBound)
	defer cancel()
	req, err := pc.HoldStartupRequest(ctx)
	_ = engConn.Close()
	_ = plugConn.Close()

	select {
	case <-done:
	case <-time.After(filterDefWaitBound):
		t.Fatalf("%s RunEngine did not exit after Stage 1 pipe closed", name)
	}

	require.NoError(t, err, "%s did not send a Stage 1 request", name)
	require.Equal(t, rpc.MethodDeclareRegistration, req.Method, "%s first Stage 1 method", name)
	decl, err := rpc.DecodeDeclaration(name, req.Params)
	require.NoError(t, err, "%s Stage 1 declaration decode failed", name)
	return decl
}

// readPeerWatermark reads a reactor.Peer's atomic exportGeneration and
// exportPolicyFrom counters without editing internal/component/bgp/reactor.
func readPeerWatermark(peer *reactor.Peer) peerWatermarkSnapshot {
	v := reflect.ValueOf(peer).Elem()
	genPtr := (*atomic.Uint64)(unsafe.Pointer(v.FieldByName("exportGeneration").UnsafeAddr()))  //nolint:gosec // Test reads atomic Peer watermark field without modifying reactor.
	fromPtr := (*atomic.Uint64)(unsafe.Pointer(v.FieldByName("exportPolicyFrom").UnsafeAddr())) //nolint:gosec // Test reads atomic Peer watermark field without modifying reactor.
	return peerWatermarkSnapshot{
		generation: genPtr.Load(),
		from:       fromPtr.Load(),
	}
}
