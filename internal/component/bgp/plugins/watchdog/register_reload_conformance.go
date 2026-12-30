// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package watchdog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	conformanceWDTxID           = "conformance-watchdog-tx"
	conformanceWDMethodCaps     = "ze-plugin-engine:declare-capabilities"
	conformanceWDMethodReady    = "ze-plugin-engine:ready"
	conformanceWDMethodUpdate   = "ze-plugin-engine:update-route"
	conformanceWDMethodDispatch = "ze-plugin-engine:dispatch-command"
	conformanceWDMethodDispArgs = "ze-plugin-engine:dispatch-command-args"
	conformanceWDMethodEmit     = "ze-plugin-engine:emit-event"
	conformanceWDMethodIssue    = "ze-plugin-engine:report-issue"
	conformanceWDMethodRegMet   = "ze-plugin-engine:register-metrics"
	conformanceWDMethodUpdMet   = "ze-plugin-engine:update-metrics"
	conformanceWDCBConfigure    = "ze-plugin-callback:configure"
	conformanceWDCBShareReg     = "ze-plugin-callback:share-registry"
	conformanceWDCBConfigVerify = "ze-plugin-callback:config-verify"
	conformanceWDCBConfigApply  = "ze-plugin-callback:config-apply"
	conformanceWDCBConfigCommit = "ze-plugin-callback:config-committed"
	conformanceWDCBBye          = "ze-plugin-callback:bye"
	conformanceWDPoolName       = "dnsr"
	conformanceWDPeerIP         = "127.0.0.1"
	conformanceWDNextHop        = "1.2.3.4"
	conformanceWDTimeout        = 5 * time.Second

	watchdogKeyAttribute      = "attribute"
	watchdogOriginIGP         = "igp"
	watchdogKeyNextHop        = "next-hop"
	watchdogKeyNLRI           = "nlri"
	watchdogFamilyIPv4Unicast = "ipv4/unicast"
	watchdogKeyIPv4Prefix     = "ipv4-prefix"
	watchdogKey               = "watchdog"
	watchdogBoolTrue          = "true"
	watchdogKeyOrigin         = "origin"
	watchdogKeyOperation      = "operation"
)

func init() {
	if err := registry.RegisterReloadConformance(watchdogPluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newConformanceHarness(), nil
		},
	}); err != nil {
		panic("BUG: " + watchdogPluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootBGP: map[string]any{
			watchdogLeafPeer: map[string]any{
				"peer1": map[string]any{
					"connection": map[string]any{
						"remote": map[string]any{"ip": conformanceWDPeerIP},
					},
					"update": map[string]any{
						"u1": map[string]any{
							watchdogKeyAttribute: map[string]any{
								watchdogKeyOrigin:  watchdogOriginIGP,
								watchdogKeyNextHop: conformanceWDNextHop,
								medKeyword:         "100",
							},
							watchdogKeyNLRI: map[string]any{
								watchdogFamilyIPv4Unicast: map[string]any{
									watchdogKeyOperation:  nlriOpAdd,
									watchdogKeyIPv4Prefix: []string{"192.0.2.0/24"},
								},
							},
							watchdogKey: map[string]any{
								watchdogLeafName:       conformanceWDPoolName,
								watchdogActionWithdraw: watchdogBoolTrue,
							},
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootBGP: map[string]any{
			watchdogLeafPeer: map[string]any{
				"peer1": map[string]any{
					"connection": map[string]any{
						"remote": map[string]any{"ip": conformanceWDPeerIP},
					},
					"update": map[string]any{
						"u1": map[string]any{
							watchdogKeyAttribute: map[string]any{
								watchdogKeyOrigin:  watchdogOriginIGP,
								watchdogKeyNextHop: conformanceWDNextHop,
								medKeyword:         "200",
							},
							watchdogKeyNLRI: map[string]any{
								watchdogFamilyIPv4Unicast: map[string]any{
									watchdogKeyOperation:  nlriOpAdd,
									watchdogKeyIPv4Prefix: []string{"192.0.2.0/24"},
								},
							},
							watchdogKey: map[string]any{
								watchdogLeafName:       conformanceWDPoolName,
								watchdogActionWithdraw: watchdogBoolTrue,
							},
						},
						"u2": map[string]any{
							watchdogKeyAttribute: map[string]any{
								watchdogKeyOrigin:  watchdogOriginIGP,
								watchdogKeyNextHop: conformanceWDNextHop,
								medKeyword:         "100",
							},
							watchdogKeyNLRI: map[string]any{
								watchdogFamilyIPv4Unicast: map[string]any{
									watchdogKeyOperation:  nlriOpAdd,
									watchdogKeyIPv4Prefix: []string{"198.51.100.0/24"},
								},
							},
							watchdogKey: map[string]any{
								watchdogLeafName: conformanceWDPoolName,
							},
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceWDRouteObservation struct {
	Peer        string
	Pool        string
	Key         string
	Announced   bool
	AnnounceCmd string
}

type conformanceHarness struct {
	engineEnd  net.Conn
	pluginEnd  net.Conn
	mux        *rpc.MuxConn
	engineDone chan int
	serveDone  chan struct{}
	prevTree   map[string]any
	srvMu      sync.Mutex
	srv        *watchdogServer
	started    bool
	closeOnce  sync.Once
	closeErr   error
}

func newConformanceHarness() *conformanceHarness {
	sdk.HostOwnsSignals()
	engineEnd, pluginEnd := net.Pipe()
	h := &conformanceHarness{
		engineEnd:  engineEnd,
		pluginEnd:  pluginEnd,
		mux:        rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		engineDone: make(chan int, 1),
		serveDone:  make(chan struct{}),
	}
	go h.runPlugin()
	return h
}

func (h *conformanceHarness) onStart(srv *watchdogServer) {
	h.srvMu.Lock()
	h.srv = srv
	h.srvMu.Unlock()
}

func (h *conformanceHarness) runPlugin() {
	h.engineDone <- runWatchdogPluginObserved(h.pluginEnd, h.onStart)
}

func (h *conformanceHarness) serveRequests() {
	defer close(h.serveDone)
	for req := range h.mux.Requests() {
		ctx, cancel := context.WithTimeout(context.Background(), conformanceWDTimeout)
		switch req.Method {
		case conformanceWDMethodUpdate:
			_ = h.mux.SendResult(ctx, req.ID, &rpc.UpdateRouteOutput{})
		case conformanceWDMethodDispatch, conformanceWDMethodDispArgs:
			_ = h.mux.SendResult(ctx, req.ID, &rpc.DispatchCommandOutput{Status: rpc.StatusDone})
		case conformanceWDMethodEmit:
			_ = h.mux.SendResult(ctx, req.ID, &rpc.EmitEventOutput{Delivered: 1})
		case conformanceWDMethodIssue, conformanceWDMethodRegMet, conformanceWDMethodUpdMet:
			_ = h.mux.SendOK(ctx, req.ID)
		default:
			_ = h.mux.SendError(ctx, req.ID, "unexpected engine request: "+req.Method)
		}
		cancel()
	}
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{configRootBGP})
	if err != nil {
		return err
	}
	if !h.started {
		if err := h.startup(ctx, sections); err != nil {
			return err
		}
		h.started = true
		h.prevTree = tree
		return nil
	}
	return h.reload(ctx, sections, tree)
}

func (h *conformanceHarness) startup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      watchdogPluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceWDCBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, conformanceWDMethodCaps); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceWDCBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceWDMethodReady); err != nil {
		return err
	}
	go h.serveRequests() //nolint:gosec // G118: harness server goroutine outlives startup ctx and stops when Close closes h.mux
	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	return nil
}

func (h *conformanceHarness) reload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerify(ctx, sections); err != nil {
		return err
	}
	if err := h.callApply(ctx, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootBGP}},
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceWDCBConfigCommit, map[string]any{"transaction-id": conformanceWDTxID}); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) callVerify(ctx context.Context, sections []rpc.ConfigSection) error {
	raw, err := h.mux.CallRPC(ctx, conformanceWDCBConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("config-verify: %w", err)
	}
	var out rpc.ConfigVerifyOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("config-verify unmarshal: %w", err)
	}
	if out.Status == rpc.StatusError {
		return fmt.Errorf("config-verify refused: %s", out.Error)
	}
	return nil
}

func (h *conformanceHarness) callApply(ctx context.Context, input *rpc.ConfigApplyInput) error {
	raw, err := h.mux.CallRPC(ctx, conformanceWDCBConfigApply, input)
	if err != nil {
		return fmt.Errorf("config-apply: %w", err)
	}
	var out rpc.ConfigApplyOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("config-apply unmarshal: %w", err)
	}
	if out.Status == rpc.StatusError {
		return fmt.Errorf("config-apply refused: %s", out.Error)
	}
	return nil
}

func (h *conformanceHarness) Observe(context.Context) (any, error) {
	h.srvMu.Lock()
	srv := h.srv
	h.srvMu.Unlock()
	if srv == nil {
		return nil, fmt.Errorf("%s: server not started", watchdogPluginName)
	}
	srv.mu.RLock()
	peers := make([]string, 0, len(srv.peerPools))
	for peer := range srv.peerPools {
		peers = append(peers, peer)
	}
	slices.Sort(peers)
	var rows []conformanceWDRouteObservation
	for _, peer := range peers {
		pools := srv.peerPools[peer]
		poolNames := pools.poolNames()
		slices.Sort(poolNames)
		for _, poolName := range poolNames {
			pool := pools.getPool(poolName)
			if pool == nil {
				continue
			}
			pool.mu.RLock()
			routeKeys := make([]string, 0, len(pool.routes))
			for key := range pool.routes {
				routeKeys = append(routeKeys, key)
			}
			slices.Sort(routeKeys)
			for _, key := range routeKeys {
				entry := pool.routes[key]
				rows = append(rows, conformanceWDRouteObservation{
					Peer:        peer,
					Pool:        poolName,
					Key:         entry.Key,
					Announced:   entry.announced[peer],
					AnnounceCmd: entry.AnnounceCmd,
				})
			}
			pool.mu.RUnlock()
		}
	}
	srv.mu.RUnlock()
	return rows, nil
}

func (h *conformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("waiting for %s: mux closed", want)
		}
		if req.Method != want {
			return fmt.Errorf("expected %q, got %q", want, req.Method)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("waiting for %s: %w", want, ctx.Err())
	}
}

func (h *conformanceHarness) expectOK(ctx context.Context, want string) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("waiting for %s: mux closed", want)
		}
		if req.Method != want {
			return fmt.Errorf("expected %q, got %q", want, req.Method)
		}
		return h.mux.SendOK(ctx, req.ID)
	case <-ctx.Done():
		return fmt.Errorf("waiting for %s: %w", want, ctx.Err())
	}
}

func (h *conformanceHarness) Close() error {
	h.closeOnce.Do(func() {
		if h.started {
			ctx, cancel := context.WithTimeout(context.Background(), conformanceWDTimeout)
			_, _ = h.mux.CallRPC(ctx, conformanceWDCBBye, nil) //nolint:errcheck // best-effort graceful shutdown
			cancel()
		}
		_ = h.mux.Close()
		if err := h.engineEnd.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
			h.closeErr = err
		}
		if h.started {
			<-h.serveDone
		}
		<-h.engineDone
	})
	return h.closeErr
}
