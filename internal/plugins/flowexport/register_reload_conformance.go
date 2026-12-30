// Design: docs/architecture/flowexport/flow-export-0-umbrella.md -- reload conformance fixture
// Related: register.go -- plugin registration and exporterRun lifecycle

package flowexport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/flowexport/conntrack"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	conformancePluginName                = "flow-export"
	conformanceMethodDeclareCapabilities = "ze-plugin-engine:declare-capabilities"
	conformanceMethodReady               = "ze-plugin-engine:ready"
	conformanceCallbackConfigure         = "ze-plugin-callback:configure"
	conformanceCallbackShareRegistry     = "ze-plugin-callback:share-registry"
	conformanceCallbackConfigVerify      = "ze-plugin-callback:config-verify"
	conformanceCallbackConfigApply       = "ze-plugin-callback:config-apply"
	conformanceCallbackConfigCommitted   = "ze-plugin-callback:config-committed"
	conformanceExitTimeout               = 5 * time.Second
)

func init() {
	if err := registry.RegisterReloadConformance(conformancePluginName, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: flow-export: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootFlowExport: map[string]any{
			"conntrack": map[string]any{
				"enabled":          configBoolTrue,
				"active-timeout":   "30",
				"recent-flow-ring": "256",
			},
			flowExportKeyEnrichment: map[string]any{
				flowExportKeyBGP: "false",
			},
		},
	}
	treeB = map[string]any{
		configRootFlowExport: map[string]any{
			"conntrack": map[string]any{
				"enabled":          configBoolTrue,
				"active-timeout":   "90",
				"recent-flow-ring": "1024",
			},
			flowExportKeyEnrichment: map[string]any{
				flowExportKeyBGP: configBoolTrue,
			},
		},
	}
	return treeA, treeB
}

type conformanceConntrackReader struct{}

func (conformanceConntrackReader) Dump() ([]conntrack.FlowEntry, error) { return nil, nil }
func (conformanceConntrackReader) Close() error                         { return nil }

type conformanceDestroyListener struct {
	closed chan struct{}
	once   sync.Once
}

func newConformanceDestroyListener() *conformanceDestroyListener {
	return &conformanceDestroyListener{closed: make(chan struct{})}
}

func (l *conformanceDestroyListener) Read() ([]conntrack.FlowEntry, error) {
	<-l.closed
	return nil, errors.New("conformance destroy listener closed")
}

func (l *conformanceDestroyListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

type conformanceObservation struct {
	ConntrackActiveTimeout int
	RecentRingSize         int
	EnricherEnabled        bool
}

type conformanceHarness struct {
	prevBus             *ze.EventBus
	prevExporter        *exporter
	prevConntrackReader func() (conntrackReader, error)
	prevDestroyListener func() (conntrackDestroyListener, error)
	prevBootClock       func() (time.Duration, error)

	started   bool
	prevTree  map[string]any
	txSeq     int
	bridge    *rpc.DirectBridge
	mux       *rpc.MuxConn
	pluginEnd net.Conn
	engineEnd net.Conn
	exited    chan int
	closeOnce sync.Once
	closeErr  error
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	prevBus := eventBusPtr.Load()
	prevExp := activeExporter.Swap(nil)
	prevReader := newConntrackReaderFn
	prevDestroy := newConntrackDestroyListenerFn
	prevClock := readHostBootClock

	var bus ze.EventBus = ddosevent.NewLocalBus()
	eventBusPtr.Store(&bus)
	newConntrackReaderFn = func() (conntrackReader, error) {
		return conformanceConntrackReader{}, nil
	}
	newConntrackDestroyListenerFn = func() (conntrackDestroyListener, error) {
		return newConformanceDestroyListener(), nil
	}
	readHostBootClock = func() (time.Duration, error) {
		return time.Hour, nil
	}

	return &conformanceHarness{
		prevBus:             prevBus,
		prevExporter:        prevExp,
		prevConntrackReader: prevReader,
		prevDestroyListener: prevDestroy,
		prevBootClock:       prevClock,
	}, nil
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	if !h.started {
		return h.startAndConfigure(ctx, tree)
	}
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{configRootFlowExport})
	if err != nil {
		return fmt.Errorf("flow-export build sections: %w", err)
	}
	verifyRaw, err := h.sendBridgeCallback(ctx, conformanceCallbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("flow-export config-verify: %w", err)
	}
	if err := checkConformanceStatus(verifyRaw); err != nil {
		return fmt.Errorf("flow-export config-verify: %w", err)
	}
	applyRaw, err := h.sendBridgeCallback(ctx, conformanceCallbackConfigApply, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootFlowExport}},
	})
	if err != nil {
		return fmt.Errorf("flow-export config-apply: %w", err)
	}
	if err := checkConformanceStatus(applyRaw); err != nil {
		return fmt.Errorf("flow-export config-apply: %w", err)
	}
	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("conformance-").Int(int64(h.txSeq))
	if _, err := h.sendBridgeCallback(ctx, conformanceCallbackConfigCommitted, struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID.String()}); err != nil {
		return fmt.Errorf("flow-export config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) sendBridgeCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return h.bridge.SendCallback(ctx, method, body)
}

func (h *conformanceHarness) startAndConfigure(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRootFlowExport})
	if err != nil {
		return fmt.Errorf("flow-export build initial sections: %w", err)
	}

	pluginEnd, engineEnd := net.Pipe()
	h.pluginEnd = pluginEnd
	h.engineEnd = engineEnd
	h.mux = rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	h.bridge = rpc.NewDirectBridge()
	h.bridge.SetDispatchRPC(h.dispatchBridged)
	h.exited = make(chan int, 1)

	bridgedConn := rpc.NewBridgedConn(pluginEnd, h.bridge)
	go h.runPlugin(bridgedConn)

	if err := h.expectAndAnswer(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      conformancePluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("flow-export configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodDeclareCapabilities, nil); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("flow-export share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodReady, nil); err != nil {
		return err
	}
	if _, err := h.bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("flow-export runtime-ready: %w", err)
	}
	h.prevTree = tree
	h.started = true
	return nil
}

func (h *conformanceHarness) runPlugin(conn net.Conn) {
	h.exited <- runEngine(conn)
}

func (h *conformanceHarness) dispatchBridged(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
	if method == rpc.MethodEmitEvent {
		return json.Marshal(&rpc.EmitEventOutput{})
	}
	return nil, nil
}

func (h *conformanceHarness) expectAndAnswer(ctx context.Context, want string, result any) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("flow-export: connection closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("flow-export: expected %s, got %s", want, req.Method)
		}
		if result == nil {
			return h.mux.SendOK(ctx, req.ID)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("flow-export: waiting for %s: %w", want, ctx.Err())
	}
}

func (h *conformanceHarness) Observe(context.Context) (any, error) {
	exp := getExporter()
	if exp == nil {
		return nil, errors.New("flow-export: active exporter is nil")
	}
	exp.mu.Lock()
	defer exp.mu.Unlock()
	var activeTimeout int
	if exp.conntrack != nil {
		activeTimeout = exp.conntrack.cfg.ActiveTimeout
	}
	var ringSize int
	if exp.recent != nil {
		ringSize = exp.recent.size
	}
	return conformanceObservation{
		ConntrackActiveTimeout: activeTimeout,
		RecentRingSize:         ringSize,
		EnricherEnabled:        exp.enricher != nil,
	}, nil
}

func (h *conformanceHarness) Close() error {
	h.closeOnce.Do(func() {
		if h.bridge != nil {
			h.bridge.CloseCallbacks()
		}
		if h.mux != nil {
			_ = h.mux.Close() //nolint:errcheck // teardown
		}
		if h.engineEnd != nil {
			_ = h.engineEnd.Close() //nolint:errcheck // teardown
		}
		if h.pluginEnd != nil {
			_ = h.pluginEnd.Close() //nolint:errcheck // teardown
		}
		if h.bridge != nil {
			h.bridge.StopDispatch()
			h.bridge.WaitDispatch()
		}
		if h.exited != nil {
			select {
			case <-h.exited:
			case <-time.After(conformanceExitTimeout):
				h.closeErr = errors.New("flow-export: plugin did not exit within timeout")
			}
		}
		readHostBootClock = h.prevBootClock
		newConntrackDestroyListenerFn = h.prevDestroyListener
		newConntrackReaderFn = h.prevConntrackReader
		activeExporter.Store(h.prevExporter)
		eventBusPtr.Store(h.prevBus)
	})
	return h.closeErr
}

func checkConformanceStatus(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var resp struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return err
	}
	if resp.Status != "" && resp.Status != rpc.StatusOK {
		return errors.New(resp.Error)
	}
	return nil
}
