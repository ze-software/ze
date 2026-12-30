// Design: docs/architecture/l2tp/subscriber-session-model.md -- l2tp-auth-radius reload conformance fixture

package l2tpauthradius

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	conformanceTxID              = "conformance-tx"
	conformanceLoopbackIP        = "127.0.0.1"
	methodDeclareCapabilities    = "ze-plugin-engine:declare-capabilities"
	methodEngineReady            = "ze-plugin-engine:ready"
	callbackConfigure            = "ze-plugin-callback:configure"
	callbackShareRegistry        = "ze-plugin-callback:share-registry"
	callbackConfigVerify         = "ze-plugin-callback:config-verify"
	callbackConfigApply          = "ze-plugin-callback:config-apply"
	callbackConfigCommitted      = "ze-plugin-callback:config-committed"
	conformancePipeTimeout       = 5 * time.Second
	conformanceReadyPollInterval = time.Millisecond
)

const (
	l2tpKeyAuth   = "auth"
	l2tpKeyRadius = "radius"
)

func init() {
	err := registry.RegisterReloadConformance(Name, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newAuthRadiusConformanceHarness(), nil
		},
	})
	if err != nil {
		panic("BUG: " + Name + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootL2TP: map[string]any{
			l2tpKeyAuth: map[string]any{
				l2tpKeyRadius: map[string]any{
					"nas-identifier":     "conformance-nas-a",
					"nas-port-id-format": "{nas-id}/tun-{tunnel-id}/ses-{session-id}",
					"acct-interval":      120,
					"timeout":            3,
					"retries":            2,
					"server": map[string]any{
						"primary": map[string]any{
							"address":         conformanceLoopbackIP,
							"source-address":  conformanceLoopbackIP,
							"port":            1812,
							"accounting-port": 1813,
							"key":             "conformance-radius-key-a",
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootL2TP: map[string]any{
			l2tpKeyAuth: map[string]any{
				l2tpKeyRadius: map[string]any{
					"nas-identifier":     "conformance-nas-b",
					"nas-port-id-format": "l2tp/{tunnel-id}/{session-id}",
					"acct-interval":      300,
					"timeout":            5,
					"retries":            4,
					"server": map[string]any{
						"secondary": map[string]any{
							"address":         conformanceLoopbackIP,
							"source-address":  conformanceLoopbackIP,
							"port":            11812,
							"accounting-port": 11813,
							"key":             "conformance-radius-key-b",
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type authRadiusObservation struct {
	AuthClientInstalled bool
	AuthNASID           string
	AuthServerAddr      string
	AuthNASPortIDFormat string
	AcctAccepting       bool
	AcctEndpointNASID   string
	AcctServerAddr      string
	AcctNASPortIDFormat string
	AcctIntervalSeconds int64
}

type authRadiusConformanceHarness struct {
	engineEnd net.Conn
	pluginEnd net.Conn
	mux       *rpc.MuxConn
	bridge    *rpc.DirectBridge
	done      chan int
	started   bool
	savedBus  ze.EventBus
	closeOnce sync.Once
	closeErr  error
}

func newAuthRadiusConformanceHarness() *authRadiusConformanceHarness {
	eventBusMu.Lock()
	savedBus := storedBus
	storedBus = nil
	eventBusMu.Unlock()

	retireAuthClient()
	acctInstance.setClient(nil, "", 0, "", "")
	authInstance.setExclusions(nil)
	acctInstance.setExclusions(nil)
	l2tp.UnregisterAuthHandler(l2tp.AuthPriorityRemote)
	closeCoAListener()

	engineEnd, pluginEnd := net.Pipe()
	h := &authRadiusConformanceHarness{
		engineEnd: engineEnd,
		pluginEnd: pluginEnd,
		mux:       rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:    rpc.NewDirectBridge(),
		done:      make(chan int, 1),
		savedBus:  savedBus,
	}
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h
}

func (h *authRadiusConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runPlugin(conn)
}

func (h *authRadiusConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := encodeConformanceSections(tree)
	if err != nil {
		return err
	}
	if !h.started {
		if err := h.performStartup(ctx, sections); err != nil {
			return err
		}
		h.started = true
		return nil
	}
	return h.performReload(ctx, sections, tree)
}

func (h *authRadiusConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      Name,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, callbackConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, methodDeclareCapabilities); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, callbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, methodEngineReady); err != nil {
		return err
	}
	if err := h.waitBridgeReady(ctx); err != nil {
		return err
	}
	_, err := h.bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil)
	if err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	return nil
}

func (h *authRadiusConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerifyOrApply(ctx, callbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	newRaw, err := json.Marshal(tree)
	if err != nil {
		return fmt.Errorf("marshal new l2tp section: %w", err)
	}
	diffSections := []rpc.ConfigDiffSection{
		{
			Root:    configRootL2TP,
			Changed: string(newRaw),
		},
	}
	if err := h.callVerifyOrApply(ctx, callbackConfigApply, &rpc.ConfigApplyInput{Sections: diffSections}); err != nil {
		return err
	}
	commitInput := map[string]any{"transaction-id": conformanceTxID}
	if _, err := h.sendCallback(ctx, callbackConfigCommitted, commitInput); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	return nil
}

func (h *authRadiusConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
	var raw json.RawMessage
	if params != nil {
		encoded, err := json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("marshal %s: %w", method, err)
		}
		raw = encoded
	}
	return h.bridge.SendCallback(ctx, method, raw)
}

func (h *authRadiusConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
	raw, err := h.sendCallback(ctx, method, params)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	if len(raw) == 0 {
		return nil
	}
	var out rpc.ConfigApplyOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("%s unmarshal output: %w", method, err)
	}
	if out.Status == rpc.StatusError {
		return fmt.Errorf("%s refused: %s", method, out.Error)
	}
	return nil
}

func (h *authRadiusConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("waiting for %s: mux closed", want)
		}
		if req.Method != want {
			return fmt.Errorf("expected method %q, got %q", want, req.Method)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *authRadiusConformanceHarness) expectOK(ctx context.Context, want string) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("waiting for %s: mux closed", want)
		}
		if req.Method != want {
			return fmt.Errorf("expected method %q, got %q", want, req.Method)
		}
		return h.mux.SendOK(ctx, req.ID)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *authRadiusConformanceHarness) waitBridgeReady(ctx context.Context) error {
	ticker := time.NewTicker(conformanceReadyPollInterval)
	defer ticker.Stop()
	for !h.bridge.Ready() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}

// Observe reads applied RADIUS auth and accounting state from authInstance and acctInstance.
func (h *authRadiusConformanceHarness) Observe(_ context.Context) (any, error) {
	authInstance.mu.RLock()
	obs := authRadiusObservation{
		AuthClientInstalled: authInstance.client != nil,
		AuthNASID:           authInstance.nasID,
		AuthServerAddr:      authInstance.serverAddr,
		AuthNASPortIDFormat: authInstance.nasPortIDFormat,
	}
	authInstance.mu.RUnlock()

	acctInstance.mu.Lock()
	obs.AcctAccepting = acctInstance.accepting
	obs.AcctNASPortIDFormat = acctInstance.nasPortIDFormat
	obs.AcctIntervalSeconds = int64(acctInstance.interval / time.Second)
	if acctInstance.endpoint != nil {
		obs.AcctEndpointNASID = acctInstance.endpoint.nasID
		obs.AcctServerAddr = acctInstance.endpoint.serverAddr
	}
	acctInstance.mu.Unlock()

	return obs, nil
}

// Close shuts down the RPC bridge, waits for runPlugin to clean up, and restores globals.
func (h *authRadiusConformanceHarness) Close() error {
	h.closeOnce.Do(func() {
		h.bridge.CloseCallbacks()
		if err := h.mux.Close(); err != nil {
			if !errors.Is(err, net.ErrClosed) {
				if !errors.Is(err, io.EOF) {
					h.closeErr = err
				}
			}
		}
		_ = h.engineEnd.Close()
		_ = h.pluginEnd.Close()
		timer := time.NewTimer(conformancePipeTimeout)
		defer timer.Stop()
		select {
		case <-h.done:
		case <-timer.C:
			if h.closeErr == nil {
				h.closeErr = errors.New("timed out waiting for plugin engine shutdown")
			}
		}

		retireAuthClient()
		acctInstance.setClient(nil, "", 0, "", "")
		authInstance.setExclusions(nil)
		acctInstance.setExclusions(nil)
		l2tp.UnregisterAuthHandler(l2tp.AuthPriorityRemote)
		closeCoAListener()

		eventBusMu.Lock()
		storedBus = h.savedBus
		eventBusMu.Unlock()
	})
	return h.closeErr
}

func encodeConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("marshal l2tp config: %w", err)
	}
	return []rpc.ConfigSection{{Root: configRootL2TP, Data: string(raw)}}, nil
}
