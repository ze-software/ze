// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package fibkernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	conformanceFKMethodCaps     = "ze-plugin-engine:declare-capabilities"
	conformanceFKMethodReady    = "ze-plugin-engine:ready"
	conformanceFKCBConfigure    = "ze-plugin-callback:configure"
	conformanceFKCBShareReg     = "ze-plugin-callback:share-registry"
	conformanceFKCBConfigVerify = "ze-plugin-callback:config-verify"
	conformanceFKCBConfigApply  = "ze-plugin-callback:config-apply"
	conformanceFKCBConfigCommit = "ze-plugin-callback:config-committed"
	conformanceFKCBBye          = "ze-plugin-callback:bye"
	conformanceFKTxID           = "conformance-fib-kernel-tx"
	conformanceFKTimeout        = 5 * time.Second
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newConformanceHarness(), nil
		},
	}); err != nil {
		panic("BUG: " + pluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"fib": map[string]any{
			"kernel": map[string]any{
				"flush-on-stop": "false",
				"sweep-delay":   "30",
			},
		},
	}
	treeB = map[string]any{
		"fib": map[string]any{
			"kernel": map[string]any{
				"flush-on-stop": "true",
				"sweep-delay":   "60",
			},
		},
	}
	return treeA, treeB
}

type conformanceEventBus struct{}

func (conformanceEventBus) Emit(string, string, any) (int, error)      { return 0, nil }
func (conformanceEventBus) Subscribe(string, string, func(any)) func() { return func() {} }

type conformanceFakeBackend struct{}

func (conformanceFakeBackend) addRoute(string, string) error           { return nil }
func (conformanceFakeBackend) delRoute(string) (bool, error)           { return false, nil }
func (conformanceFakeBackend) replaceRoute(string, string) error       { return nil }
func (conformanceFakeBackend) listZeRoutes() ([]installedRoute, error) { return nil, nil }
func (conformanceFakeBackend) close() error                            { return nil }

type conformanceObservedState struct {
	FlushOnStop bool
	SweepDelay  time.Duration
}

type conformanceHarness struct {
	engineEnd     net.Conn
	pluginEnd     net.Conn
	mux           *rpc.MuxConn
	bridge        *rpc.DirectBridge
	engineDone    chan int
	prevTree      map[string]any
	prevBusPtr    *ze.EventBus
	origBackendFn func() routeBackend
	fkMu          sync.Mutex
	fk            *fibKernel
	started       bool
	closeOnce     sync.Once
	closeErr      error
}

var conformanceHarnessMu sync.Mutex

func newConformanceHarness() *conformanceHarness {
	conformanceHarnessMu.Lock()
	sdk.HostOwnsSignals()

	origBackendFn := newFIBBackend
	newFIBBackend = func() routeBackend { return conformanceFakeBackend{} }
	prevBusPtr := eventBusPtr.Load()
	var bus ze.EventBus = conformanceEventBus{}
	eventBusPtr.Store(&bus)

	engineEnd, pluginEnd := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		switch method {
		case rpc.MethodStateGet:
			return json.Marshal(rpc.StateOutput{Status: rpc.StateAbsent})
		case rpc.MethodStatePut, rpc.MethodStateRemove:
			return json.Marshal(rpc.StateOutput{Status: rpc.StateOK})
		case rpc.MethodReportIssue, rpc.MethodMetricsPublish, rpc.MethodEmitEvent,
			rpc.MethodSubscribeEvents, rpc.MethodUnsubscribeEvents:
			return json.RawMessage("{}"), nil
		default:
			return nil, fmt.Errorf("fib-kernel conformance: unexpected engine RPC %q", method)
		}
	})
	bridgedConn := rpc.NewBridgedConn(pluginEnd, bridge)

	h := &conformanceHarness{
		engineEnd:     engineEnd,
		pluginEnd:     pluginEnd,
		mux:           rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:        bridge,
		engineDone:    make(chan int, 1),
		prevBusPtr:    prevBusPtr,
		origBackendFn: origBackendFn,
	}
	go h.runPlugin(bridgedConn)
	return h
}

func (h *conformanceHarness) onStart(f *fibKernel) {
	h.fkMu.Lock()
	h.fk = f
	h.fkMu.Unlock()
}

func (h *conformanceHarness) runPlugin(conn net.Conn) {
	h.engineDone <- runFIBKernelPluginObserved(conn, h.onStart)
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, []string{configRoot}, nil)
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
		PluginName:      pluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceFKCBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, conformanceFKMethodCaps); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceFKCBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceFKMethodReady); err != nil {
		return err
	}
	for !h.bridge.Ready() {
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait bridge ready: %w", ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	if _, err := h.bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	return nil
}

func (h *conformanceHarness) reload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	verifyRaw, err := json.Marshal(&rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return err
	}
	verifyResp, err := h.bridge.SendCallback(ctx, conformanceFKCBConfigVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("config-verify: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(verifyResp, &verifyOut); err != nil {
		return fmt.Errorf("config-verify unmarshal: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("config-verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(&rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRoot}},
	})
	if err != nil {
		return err
	}
	applyResp, err := h.bridge.SendCallback(ctx, conformanceFKCBConfigApply, applyRaw)
	if err != nil {
		return fmt.Errorf("config-apply: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyResp, &applyOut); err != nil {
		return fmt.Errorf("config-apply unmarshal: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("config-apply refused: %s", applyOut.Error)
	}

	commitRaw, err := json.Marshal(map[string]any{"transaction-id": conformanceFKTxID})
	if err != nil {
		return err
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceFKCBConfigCommit, commitRaw); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) Observe(context.Context) (any, error) {
	h.fkMu.Lock()
	f := h.fk
	h.fkMu.Unlock()
	if f == nil {
		return nil, fmt.Errorf("%s: fibKernel not started", pluginName)
	}
	cfg := f.currentConfig()
	return conformanceObservedState(cfg), nil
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
		defer conformanceHarnessMu.Unlock()
		defer func() {
			newFIBBackend = h.origBackendFn
			eventBusPtr.Store(h.prevBusPtr)
		}()
		if h.started && h.bridge.Ready() {
			ctx, cancel := context.WithTimeout(context.Background(), conformanceFKTimeout)
			byeRaw, _ := json.Marshal(&rpc.ByeInput{Reason: "conformance-close"})
			_, _ = h.bridge.SendCallback(ctx, conformanceFKCBBye, byeRaw) //nolint:errcheck // best-effort graceful shutdown
			cancel()
		}
		h.bridge.CloseCallbacks()
		_ = h.mux.Close()
		if err := h.engineEnd.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) && !errors.Is(err, net.ErrClosed) {
			h.closeErr = err
		}
		<-h.engineDone
	})
	return h.closeErr
}
