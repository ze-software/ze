// Design: docs/architecture/l2tp/subscriber-session-model.md -- l2tp-shaper reload conformance fixture

package l2tpshaper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	conformanceTxID              = "conformance-tx"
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

func init() {
	err := registry.RegisterReloadConformance(Name, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newShaperConformanceHarness,
	})
	if err != nil {
		panic("BUG: " + Name + ": register reload conformance: " + err.Error())
	}
}

const (
	conformancePolicyKey = "policy"
	conformanceShaperKey = "shaper"
)

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		conformancePolicyKey: map[string]any{
			conformanceShaperKey: map[string]any{
				"broadband": map[string]any{
					"mode":          "tbf",
					"download-rate": "10mbit",
					"upload-rate":   "5mbit",
				},
			},
		},
		configRootL2TP: map[string]any{
			conformanceShaperKey: "broadband",
		},
	}
	treeB = map[string]any{
		conformancePolicyKey: map[string]any{
			conformanceShaperKey: map[string]any{
				"premium": map[string]any{
					"mode":          "htb",
					"download-rate": "50mbit",
					"upload-rate":   "25mbit",
				},
			},
		},
		configRootL2TP: map[string]any{
			conformanceShaperKey: "premium",
		},
	}
	return treeA, treeB
}

type shaperStateObservation struct {
	Configured     bool
	PolicyName     string
	Mode           coreshaper.Mode
	DefaultRateBps uint64
	UploadRateBps  uint64
}

type shaperConformanceHarness struct {
	engineEnd net.Conn
	pluginEnd net.Conn
	mux       *rpc.MuxConn
	bridge    *rpc.DirectBridge
	done      chan int
	started   bool
	closeOnce sync.Once
	closeErr  error
}

func newShaperConformanceHarness() (registry.ReloadConformanceHarness, error) {
	shaperInstance.cfgPtr.Store(nil)
	engineEnd, pluginEnd := net.Pipe()
	h := &shaperConformanceHarness{
		engineEnd: engineEnd,
		pluginEnd: pluginEnd,
		mux:       rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:    rpc.NewDirectBridge(),
		done:      make(chan int, 1),
	}
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h, nil
}

func (h *shaperConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runPlugin(conn)
}

func (h *shaperConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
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

func (h *shaperConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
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

func (h *shaperConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerifyOrApply(ctx, callbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	policyRaw, err := json.Marshal(map[string]any{conformancePolicyKey: tree[conformancePolicyKey]})
	if err != nil {
		return fmt.Errorf("marshal new policy shaper section: %w", err)
	}
	l2tpRaw, err := json.Marshal(map[string]any{configRootL2TP: tree[configRootL2TP]})
	if err != nil {
		return fmt.Errorf("marshal new l2tp section: %w", err)
	}
	diffSections := []rpc.ConfigDiffSection{
		{
			Root:    configRootPolicyShaper,
			Changed: string(policyRaw),
		},
		{
			Root:    configRootL2TP,
			Changed: string(l2tpRaw),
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

func (h *shaperConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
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

func (h *shaperConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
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

func (h *shaperConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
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

func (h *shaperConformanceHarness) expectOK(ctx context.Context, want string) error {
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

func (h *shaperConformanceHarness) waitBridgeReady(ctx context.Context) error {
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

// Observe reads the applied shaper configuration from shaperInstance.
func (h *shaperConformanceHarness) Observe(_ context.Context) (any, error) {
	cfg := shaperInstance.cfgPtr.Load()
	if cfg == nil {
		return shaperStateObservation{}, nil
	}
	if cfg.L2TPRef == "" {
		return shaperStateObservation{Configured: true}, nil
	}
	pol, ok := cfg.Policies[cfg.L2TPRef]
	if !ok {
		return nil, fmt.Errorf("policy shaper %q not found in parsed configuration", cfg.L2TPRef)
	}
	return shaperStateObservation{
		Configured:     true,
		PolicyName:     cfg.L2TPRef,
		Mode:           pol.Mode,
		DefaultRateBps: pol.DownloadRate,
		UploadRateBps:  pol.UploadRateOrDefault(),
	}, nil
}

// Close tears down the RPC transport, waits for runPlugin to exit, and clears shaperInstance config.
func (h *shaperConformanceHarness) Close() error {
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
		shaperInstance.cfgPtr.Store(nil)
	})
	return h.closeErr
}

func encodeConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	policyRaw, err := json.Marshal(map[string]any{conformancePolicyKey: tree[conformancePolicyKey]})
	if err != nil {
		return nil, fmt.Errorf("marshal policy shaper config: %w", err)
	}
	l2tpRaw, err := json.Marshal(map[string]any{configRootL2TP: tree[configRootL2TP]})
	if err != nil {
		return nil, fmt.Errorf("marshal l2tp config: %w", err)
	}
	return []rpc.ConfigSection{
		{Root: configRootPolicyShaper, Data: string(policyRaw)},
		{Root: configRootL2TP, Data: string(l2tpRaw)},
	}, nil
}
