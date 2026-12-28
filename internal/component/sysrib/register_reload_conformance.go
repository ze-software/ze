// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- sysrib plugin registration and runRouteViewPlugin

package sysrib

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const sysribConformanceExitWait = 5 * time.Second

func init() {
	if err := registry.RegisterReloadConformance(configRootRIB, registry.ReloadConformanceFixture{
		Trees:      sysribConformanceTrees,
		NewHarness: newSysRIBConformanceHarness,
	}); err != nil {
		panic("BUG: rib: reload conformance registration failed: " + err.Error())
	}
}

func sysribConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootRIB: map[string]any{
			columnDistance: map[string]any{
				"static": "15",
				"ospf":   "115",
			},
		},
	}
	treeB = map[string]any{
		configRootRIB: map[string]any{
			columnDistance: map[string]any{
				"static": "25",
				"ospf":   "125",
			},
		},
	}
	return treeA, treeB
}

type sysribConformanceHarness struct {
	mu           sync.Mutex
	distancesMu  sync.Mutex
	started      bool
	closed       bool
	session      string
	distances    []rpc.RouteViewDistance
	cancelRun    context.CancelFunc
	cancelPump   context.CancelFunc
	mux          *rpc.MuxConn
	bridge       *rpc.DirectBridge
	engineEnd    net.Conn
	pluginEnd    net.Conn
	exited       chan error
	pumpDone     chan struct{}
	declared     chan struct{}
	capabilities chan struct{}
	ready        chan struct{}
	txSeq        int
}

func newSysRIBConformanceHarness() (registry.ReloadConformanceHarness, error) {
	return &sysribConformanceHarness{}, nil
}

func (h *sysribConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("rib conformance harness is closed")
	}
	if !h.started {
		return h.startLocked(ctx, tree)
	}
	return h.reloadLocked(ctx, tree)
}

func (h *sysribConformanceHarness) Observe(_ context.Context) (any, error) {
	h.mu.Lock()
	started := h.started
	h.mu.Unlock()
	if !started {
		return nil, errors.New("rib conformance harness has not been started")
	}
	h.distancesMu.Lock()
	out := slices.Clone(h.distances)
	h.distancesMu.Unlock()
	if len(out) == 0 {
		return nil, errors.New("rib conformance harness: no route-view distances applied")
	}
	slices.SortFunc(out, func(a, b rpc.RouteViewDistance) int {
		return cmp.Compare(a.Protocol, b.Protocol)
	})
	return out, nil
}

func (h *sysribConformanceHarness) Close() error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	started := h.started
	cancelRun := h.cancelRun
	cancelPump := h.cancelPump
	bridge := h.bridge
	mux := h.mux
	engineEnd := h.engineEnd
	pluginEnd := h.pluginEnd
	exited := h.exited
	pumpDone := h.pumpDone
	h.mu.Unlock()

	if !started {
		return nil
	}

	if cancelRun != nil {
		cancelRun()
	}
	if cancelPump != nil {
		cancelPump()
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
		case err := <-exited:
			if err != nil {
				exitErr = err
			}
		case <-time.After(sysribConformanceExitWait):
			exitErr = errors.New("rib conformance harness: plugin did not exit after connection close")
		}
	}
	if pumpDone != nil {
		<-pumpDone
	}
	if bridge != nil {
		bridge.StopDispatch()
		bridge.WaitDispatch()
	}
	return exitErr
}

func (h *sysribConformanceHarness) runPluginWorker(runCtx context.Context, p *sdk.Plugin) {
	h.exited <- runRouteViewPlugin(runCtx, p)
}

func (h *sysribConformanceHarness) pumpRequests(pumpCtx context.Context) {
	defer close(h.pumpDone)
	for {
		select {
		case <-pumpCtx.Done():
			return
		case req, ok := <-h.mux.Requests():
			if !ok {
				return
			}
			switch req.Method {
			case rpc.MethodDeclareRegistration:
				if err := h.mux.SendResult(pumpCtx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
					return
				}
				close(h.declared)
			case "ze-plugin-engine:declare-capabilities":
				if err := h.mux.SendOK(pumpCtx, req.ID); err != nil {
					return
				}
				close(h.capabilities)
			case "ze-plugin-engine:ready":
				if err := h.mux.SendOK(pumpCtx, req.ID); err != nil {
					return
				}
				close(h.ready)
			default:
				answer, err := h.handleEngineRPC(pumpCtx, req.Method, req.Params)
				if err != nil {
					if sendErr := h.mux.SendError(pumpCtx, req.ID, err.Error()); sendErr != nil {
						return
					}
					continue
				}
				if err := h.mux.SendResult(pumpCtx, req.ID, answer); err != nil {
					return
				}
			}
		}
	}
}

func (h *sysribConformanceHarness) awaitSignal(ctx context.Context, ch <-chan struct{}, what string) error {
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("rib conformance: waiting for %s: %w", what, ctx.Err())
	}
}

func (h *sysribConformanceHarness) startLocked(ctx context.Context, tree map[string]any) error {
	pluginEnd, engineEnd := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(h.handleEngineRPC)
	bridged := rpc.NewBridgedConn(pluginEnd, bridge)
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	runCtx, cancelRun := context.WithCancel(context.Background())
	pumpCtx, cancelPump := context.WithCancel(context.Background())
	p := sdk.NewWithConn(configRootRIB, bridged)

	h.started = true
	h.session = "sysrib-conformance"
	h.cancelRun = cancelRun
	h.cancelPump = cancelPump
	h.mux = mux
	h.bridge = bridge
	h.engineEnd = engineEnd
	h.pluginEnd = pluginEnd
	h.exited = make(chan error, 1)
	h.pumpDone = make(chan struct{})
	h.declared = make(chan struct{})
	h.capabilities = make(chan struct{})
	h.ready = make(chan struct{})

	go h.pumpRequests(pumpCtx)
	go h.runPluginWorker(runCtx, p)

	if err := h.awaitSignal(ctx, h.declared, rpc.MethodDeclareRegistration); err != nil {
		return err
	}
	sections, err := sysribConformanceSections(tree)
	if err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("rib conformance: configure: %w", err)
	}
	if err := h.awaitSignal(ctx, h.capabilities, "ze-plugin-engine:declare-capabilities"); err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{Commands: []rpc.RegistryCommand{}}); err != nil {
		return fmt.Errorf("rib conformance: share-registry: %w", err)
	}
	if err := h.awaitSignal(ctx, h.ready, "ze-plugin-engine:ready"); err != nil {
		return err
	}
	for !bridge.Ready() {
		select {
		case <-ctx.Done():
			return fmt.Errorf("rib conformance: waiting for bridge ready: %w", ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("rib conformance: runtime-ready: %w", err)
	}
	return nil
}

func (h *sysribConformanceHarness) handleEngineRPC(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	switch method {
	case rpc.MethodRouteViewOpen:
		return json.Marshal(&rpc.RouteViewOpenOutput{
			Session:  h.session,
			Epoch:    "conformance",
			Snapshot: "initial",
		})
	case rpc.MethodRouteViewDistances:
		var input rpc.RouteViewDistancesInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, err
		}
		h.distancesMu.Lock()
		h.distances = slices.Clone(input.Distances)
		h.distancesMu.Unlock()
		return json.Marshal(&rpc.RouteViewDistancesOutput{
			Session:   input.Session,
			Operation: input.Operation,
		})
	case rpc.MethodRouteViewRead:
		<-ctx.Done()
		return nil, ctx.Err()
	case rpc.MethodRouteViewPublish:
		var input rpc.RouteViewPublishInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, err
		}
		return json.Marshal(&rpc.RouteViewPublishOutput{
			Session:   input.Session,
			Cursor:    input.Cursor,
			Operation: input.Operation,
		})
	case rpc.MethodRouteViewClose:
		return json.Marshal(&rpc.RouteViewCloseOutput{Session: h.session})
	case rpc.MethodEmitEvent:
		return json.Marshal(&rpc.EmitEventOutput{})
	case rpc.MethodReportIssue:
		return json.RawMessage("{}"), nil
	case rpc.MethodMetricsPublish:
		return json.Marshal(&rpc.MetricsPublishOutput{})
	default:
		return nil, fmt.Errorf("rib conformance: unexpected engine RPC %q", method)
	}
}

func (h *sysribConformanceHarness) reloadLocked(ctx context.Context, tree map[string]any) error {
	sections, err := sysribConformanceSections(tree)
	if err != nil {
		return err
	}
	verifyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-verify", &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("rib conformance: config-verify: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(verifyRaw, &verifyOut); err != nil {
		return fmt.Errorf("rib conformance: decode config-verify: %w", err)
	}
	if verifyOut.Error != "" {
		return errors.New(verifyOut.Error)
	}

	data, err := sysribConformanceSectionData(tree)
	if err != nil {
		return err
	}
	h.txSeq++
	var tb textbuf.Buffer
	txID := tb.Str("rib-conf-").Int(int64(h.txSeq)).String()

	applyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-apply", &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootRIB, Changed: data}},
	})
	if err != nil {
		return fmt.Errorf("rib conformance: config-apply: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRaw, &applyOut); err != nil {
		return fmt.Errorf("rib conformance: decode config-apply: %w", err)
	}
	if applyOut.Error != "" {
		return errors.New(applyOut.Error)
	}

	if _, err := h.callBridge(ctx, "ze-plugin-callback:config-committed", map[string]string{"transaction-id": txID}); err != nil {
		return fmt.Errorf("rib conformance: config-committed: %w", err)
	}
	return nil
}

func (h *sysribConformanceHarness) callBridge(ctx context.Context, method string, params any) (json.RawMessage, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return h.bridge.SendCallback(ctx, method, body)
}

func sysribConformanceSectionData(tree map[string]any) (string, error) {
	rawRIB, ok := tree[configRootRIB]
	if !ok {
		return "", fmt.Errorf("rib conformance: missing %q root", configRootRIB)
	}
	data, err := json.Marshal(map[string]any{configRootRIB: rawRIB})
	if err != nil {
		return "", fmt.Errorf("rib conformance: marshal rib section: %w", err)
	}
	return string(data), nil
}

func sysribConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	data, err := sysribConformanceSectionData(tree)
	if err != nil {
		return nil, err
	}
	return []rpc.ConfigSection{{Root: configRootRIB, Data: data}}, nil
}
