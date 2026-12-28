// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- bgp-rib plugin registration
// Related: rib.go -- runRIBPlugin

package rib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const ribConformanceExitWait = 5 * time.Second

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees:      ribConformanceTrees,
		NewHarness: newRIBConformanceHarness,
	}); err != nil {
		panic("BUG: bgp-rib: reload conformance registration failed: " + err.Error())
	}
}

func ribConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootBGP: map[string]any{
			"multipath": map[string]any{
				"maximum-paths": "2",
				"relax-as-path": "true",
			},
		},
	}
	treeB = map[string]any{
		configRootBGP: map[string]any{
			"multipath": map[string]any{
				"maximum-paths": "4",
				"relax-as-path": "false",
			},
		},
	}
	return treeA, treeB
}

type ribConformanceState struct {
	MaximumPaths uint32
	RelaxASPath  bool
	AcceptOwn    bool
}

type ribConformanceHarness struct {
	mu        sync.Mutex
	started   bool
	closed    bool
	mux       *rpc.MuxConn
	bridge    *rpc.DirectBridge
	engineEnd net.Conn
	pluginEnd net.Conn
	exited    chan int
	txSeq     int
}

func newRIBConformanceHarness() (registry.ReloadConformanceHarness, error) {
	return &ribConformanceHarness{}, nil
}

func (h *ribConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("bgp-rib conformance harness is closed")
	}
	if !h.started {
		return h.startLocked(ctx, tree)
	}
	return h.reloadLocked(ctx, tree)
}

func (h *ribConformanceHarness) Observe(_ context.Context) (any, error) {
	rp := activePlugin.Load()
	if rp == nil {
		return nil, errors.New("bgp-rib conformance harness: plugin runtime is not active")
	}
	mgr, ok := rp.ribForInstance("")
	if !ok {
		return nil, errors.New("bgp-rib conformance harness: default RIB manager is not initialized")
	}
	if mgr == nil {
		return nil, errors.New("bgp-rib conformance harness: default RIB manager is nil")
	}
	return ribConformanceState{
		MaximumPaths: mgr.maximumPaths.Load(),
		RelaxASPath:  mgr.relaxASPath.Load(),
		AcceptOwn:    mgr.acceptOwn.Load(),
	}, nil
}

func (h *ribConformanceHarness) Close() error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	started := h.started
	bridge := h.bridge
	mux := h.mux
	engineEnd := h.engineEnd
	pluginEnd := h.pluginEnd
	exited := h.exited
	h.mu.Unlock()

	if !started {
		return nil
	}

	if bridge != nil {
		bridge.CloseCallbacks()
	}
	if mux != nil {
		_ = mux.Close() //nolint:errcheck // harness teardown
	}
	if engineEnd != nil {
		_ = engineEnd.Close() //nolint:errcheck // harness teardown
	}
	if pluginEnd != nil {
		_ = pluginEnd.Close() //nolint:errcheck // harness teardown
	}

	var exitErr error
	if exited != nil {
		select {
		case <-exited:
		case <-time.After(ribConformanceExitWait):
			exitErr = errors.New("bgp-rib conformance harness: plugin did not exit after connection close")
		}
	}
	if bridge != nil {
		bridge.StopDispatch()
		bridge.WaitDispatch()
	}
	return exitErr
}

func (h *ribConformanceHarness) runPluginWorker(conn net.Conn) {
	h.exited <- runRIBPlugin(conn)
}

func (h *ribConformanceHarness) startLocked(ctx context.Context, tree map[string]any) error {
	pluginEnd, engineEnd := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		switch method {
		case rpc.MethodEmitEvent:
			return json.Marshal(&rpc.EmitEventOutput{})
		case rpc.MethodReportIssue:
			return json.RawMessage("{}"), nil
		case rpc.MethodMetricsPublish:
			return json.Marshal(&rpc.MetricsPublishOutput{})
		case rpc.MethodRouteMetrics:
			return json.Marshal(&rpc.RouteMetricsOutput{})
		default:
			return nil, fmt.Errorf("bgp-rib conformance: unexpected engine RPC %q", method)
		}
	})
	bridged := rpc.NewBridgedConn(pluginEnd, bridge)
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	exited := make(chan int, 1)

	h.started = true
	h.mux = mux
	h.bridge = bridge
	h.engineEnd = engineEnd
	h.pluginEnd = pluginEnd
	h.exited = exited

	go h.runPluginWorker(bridged)

	if err := h.expectAndAnswer(ctx, mux, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return err
	}
	sections, err := ribConformanceSections(tree)
	if err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("bgp-rib conformance: configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, mux, "ze-plugin-engine:declare-capabilities", nil); err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{Commands: []rpc.RegistryCommand{}}); err != nil {
		return fmt.Errorf("bgp-rib conformance: share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, mux, "ze-plugin-engine:ready", nil); err != nil {
		return err
	}
	if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("bgp-rib conformance: runtime-ready: %w", err)
	}
	return nil
}

func (h *ribConformanceHarness) reloadLocked(ctx context.Context, tree map[string]any) error {
	sections, err := ribConformanceSections(tree)
	if err != nil {
		return err
	}
	verifyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-verify", &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("bgp-rib conformance: config-verify: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(verifyRaw, &verifyOut); err != nil {
		return fmt.Errorf("bgp-rib conformance: decode config-verify: %w", err)
	}
	if verifyOut.Error != "" {
		return errors.New(verifyOut.Error)
	}

	data, err := ribConformanceSectionData(tree)
	if err != nil {
		return err
	}
	h.txSeq++
	var tb textbuf.Buffer
	txID := tb.Str("rib-conf-").Int(int64(h.txSeq)).String()

	applyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-apply", &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootBGP, Changed: data}},
	})
	if err != nil {
		return fmt.Errorf("bgp-rib conformance: config-apply: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRaw, &applyOut); err != nil {
		return fmt.Errorf("bgp-rib conformance: decode config-apply: %w", err)
	}
	if applyOut.Error != "" {
		return errors.New(applyOut.Error)
	}

	if _, err := h.callBridge(ctx, "ze-plugin-callback:config-committed", map[string]string{"transaction-id": txID}); err != nil {
		return fmt.Errorf("bgp-rib conformance: config-committed: %w", err)
	}
	return nil
}

func (h *ribConformanceHarness) callBridge(ctx context.Context, method string, params any) (json.RawMessage, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return h.bridge.SendCallback(ctx, method, body)
}

func (h *ribConformanceHarness) expectAndAnswer(ctx context.Context, mux *rpc.MuxConn, want string, result any) error {
	select {
	case req, ok := <-mux.Requests():
		if !ok {
			return fmt.Errorf("bgp-rib conformance: closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("bgp-rib conformance: got %s, want %s", req.Method, want)
		}
		if result == nil {
			return mux.SendOK(ctx, req.ID)
		}
		return mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("bgp-rib conformance: waiting for %s: %w", want, ctx.Err())
	}
}

func ribConformanceSectionData(tree map[string]any) (string, error) {
	rawBGP, ok := tree[configRootBGP]
	if !ok {
		return "", fmt.Errorf("bgp-rib conformance: missing %q root", configRootBGP)
	}
	data, err := json.Marshal(map[string]any{configRootBGP: rawBGP})
	if err != nil {
		return "", fmt.Errorf("bgp-rib conformance: marshal bgp section: %w", err)
	}
	return string(data), nil
}

func ribConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	data, err := ribConformanceSectionData(tree)
	if err != nil {
		return nil, err
	}
	return []rpc.ConfigSection{{Root: configRootBGP, Data: data}}, nil
}
