// Design: docs/architecture/bfd.md -- bfd reload conformance fixture

package bfd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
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

	bfdBoolTrue         = "true"
	bfdBoolFalse        = "false"
	bfdKeyDetectMult    = "detect-multiplier"
	bfdKeyDesiredMinTx  = "desired-min-tx"
	bfdKeyRequiredMinRx = "required-min-rx"
	bfdKeyPassive       = "passive"
)

func init() {
	err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newBFDConformanceHarness(), nil
		},
	})
	if err != nil {
		panic("BUG: " + pluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRoot: map[string]any{
			"enabled": bfdBoolTrue,
			"profile": map[string]any{
				"fast": map[string]any{
					bfdKeyDetectMult:    "3",
					bfdKeyDesiredMinTx:  "100000",
					bfdKeyRequiredMinRx: "100000",
					bfdKeyPassive:       bfdBoolFalse,
				},
			},
		},
	}
	treeB = map[string]any{
		configRoot: map[string]any{
			"enabled": bfdBoolTrue,
			"profile": map[string]any{
				"fast": map[string]any{
					bfdKeyDetectMult:    "5",
					bfdKeyDesiredMinTx:  "250000",
					bfdKeyRequiredMinRx: "250000",
					bfdKeyPassive:       bfdBoolTrue,
				},
				"slow": map[string]any{
					bfdKeyDetectMult:    "4",
					bfdKeyDesiredMinTx:  "500000",
					bfdKeyRequiredMinRx: "500000",
					bfdKeyPassive:       bfdBoolFalse,
				},
			},
		},
	}
	return treeA, treeB
}

type bfdProfileObservation struct {
	Name            string
	DetectMult      uint8
	DesiredMinTxUs  uint32
	RequiredMinRxUs uint32
	Passive         bool
}

type bfdConformanceHarness struct {
	engineEnd net.Conn
	pluginEnd net.Conn
	mux       *rpc.MuxConn
	bridge    *rpc.DirectBridge
	done      chan int
	started   bool
	savedSvc  api.Service
	savedCap  api.RawCapture
	savedBus  *ze.EventBus
	closeOnce sync.Once
	closeErr  error
}

func newBFDConformanceHarness() *bfdConformanceHarness {
	savedSvc := api.GetService()
	savedCap := api.RawCaptureProvider()
	savedBus := eventBus.Load()

	api.SetService(nil)
	api.SetRawCaptureProvider(nil)
	eventBus.Store(nil)

	engineEnd, pluginEnd := net.Pipe()
	h := &bfdConformanceHarness{
		engineEnd: engineEnd,
		pluginEnd: pluginEnd,
		mux:       rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:    rpc.NewDirectBridge(),
		done:      make(chan int, 1),
		savedSvc:  savedSvc,
		savedCap:  savedCap,
		savedBus:  savedBus,
	}
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h
}

func (h *bfdConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runBFDPlugin(conn)
}

func (h *bfdConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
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

func (h *bfdConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      pluginName,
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

func (h *bfdConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerifyOrApply(ctx, callbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	newRaw, err := json.Marshal(tree)
	if err != nil {
		return fmt.Errorf("marshal new bfd section: %w", err)
	}
	diffSections := []rpc.ConfigDiffSection{
		{
			Root:    configRoot,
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

func (h *bfdConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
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

func (h *bfdConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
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

func (h *bfdConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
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

func (h *bfdConformanceHarness) expectOK(ctx context.Context, want string) error {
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

func (h *bfdConformanceHarness) waitBridgeReady(ctx context.Context) error {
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

// Observe returns the sorted resolved BFD profiles published on api.Service.
func (h *bfdConformanceHarness) Observe(_ context.Context) (any, error) {
	svc := api.GetService()
	if svc == nil {
		return nil, errors.New("bfd service not published")
	}
	profiles := svc.Profiles()
	out := make([]bfdProfileObservation, 0, len(profiles))
	for _, p := range profiles {
		out = append(out, bfdProfileObservation{
			Name:            p.Name,
			DetectMult:      p.DetectMult,
			DesiredMinTxUs:  p.DesiredMinTxUs,
			RequiredMinRxUs: p.RequiredMinRxUs,
			Passive:         p.Passive,
		})
	}
	slices.SortFunc(out, func(a, b bfdProfileObservation) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return out, nil
}

// Close stops runBFDPlugin and restores the package-level BFD globals.
func (h *bfdConformanceHarness) Close() error {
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
		api.SetService(h.savedSvc)
		api.SetRawCaptureProvider(h.savedCap)
		eventBus.Store(h.savedBus)
	})
	return h.closeErr
}

func encodeConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("marshal bfd config: %w", err)
	}
	return []rpc.ConfigSection{{Root: configRoot, Data: string(raw)}}, nil
}
