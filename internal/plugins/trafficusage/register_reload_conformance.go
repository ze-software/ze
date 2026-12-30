// Design: docs/architecture/traffic/traffic-usage.md -- reload conformance fixture
// Related: register.go -- plugin registration and runEngine lifecycle

package trafficusage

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

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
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
	if err := registry.RegisterReloadConformance(Name, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: traffic-usage: reload conformance registration failed: " + err.Error())
	}
}

const (
	conformanceTUKeyEnabled    = "enabled"
	conformanceTUKeyMaxEntries = "max-entries"
	conformanceTUBoolTrue      = "true"
)

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"traffic": map[string]any{
			"usage": map[string]any{
				conformanceTUKeyEnabled:    conformanceTUBoolTrue,
				"interval":                 "1000",
				"track-ip":                 "false",
				"stale-timeout":            "300000",
				conformanceTUKeyMaxEntries: "1024",
				"interfaces": map[string]any{
					"interface": map[string]any{
						"tu-conformance-0": map[string]any{
							conformanceTUKeyEnabled: conformanceTUBoolTrue,
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		"traffic": map[string]any{
			"usage": map[string]any{
				conformanceTUKeyEnabled:    conformanceTUBoolTrue,
				"interval":                 "2500",
				"track-ip":                 conformanceTUBoolTrue,
				"stale-timeout":            "600000",
				conformanceTUKeyMaxEntries: "4096",
				"interfaces": map[string]any{
					"interface": map[string]any{
						"tu-conformance-0": map[string]any{
							conformanceTUKeyEnabled: conformanceTUBoolTrue,
						},
						"tu-conformance-1": map[string]any{
							conformanceTUKeyEnabled:    conformanceTUBoolTrue,
							conformanceTUKeyMaxEntries: "2048",
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformanceIfaceView struct {
	Name         string
	TrackIP      bool
	StaleTimeout time.Duration
	MaxEntries   uint32
	OutcomeState attachState
}

type conformanceObservation struct {
	Enabled      bool
	Interval     time.Duration
	TrackIP      bool
	StaleTimeout time.Duration
	MaxEntries   uint32
	Interfaces   []conformanceIfaceView
}

type conformanceHarness struct {
	prevMonitor *Monitor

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
	prevMon := activeMonitor.Swap(nil)
	return &conformanceHarness{
		prevMonitor: prevMon,
	}, nil
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	if !h.started {
		return h.startAndConfigure(ctx, tree)
	}
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("traffic-usage build sections: %w", err)
	}
	verifyRaw, err := h.sendBridgeCallback(ctx, conformanceCallbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("traffic-usage config-verify: %w", err)
	}
	if err := checkConformanceStatus(verifyRaw); err != nil {
		return fmt.Errorf("traffic-usage config-verify: %w", err)
	}
	applyRaw, err := h.sendBridgeCallback(ctx, conformanceCallbackConfigApply, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRoot}},
	})
	if err != nil {
		return fmt.Errorf("traffic-usage config-apply: %w", err)
	}
	if err := checkConformanceStatus(applyRaw); err != nil {
		return fmt.Errorf("traffic-usage config-apply: %w", err)
	}
	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("conformance-").Int(int64(h.txSeq))
	if _, err := h.sendBridgeCallback(ctx, conformanceCallbackConfigCommitted, struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID.String()}); err != nil {
		return fmt.Errorf("traffic-usage config-committed: %w", err)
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
	sections, err := config.BuildPluginConfigSections(tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("traffic-usage build initial sections: %w", err)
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
		PluginName:      Name,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("traffic-usage configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodDeclareCapabilities, nil); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("traffic-usage share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodReady, nil); err != nil {
		return err
	}
	if _, err := h.bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("traffic-usage runtime-ready: %w", err)
	}
	h.prevTree = tree
	h.started = true
	return nil
}

func (h *conformanceHarness) runPlugin(conn net.Conn) {
	h.exited <- runEngine(conn)
}

func (h *conformanceHarness) dispatchBridged(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return nil, nil
}

func (h *conformanceHarness) expectAndAnswer(ctx context.Context, want string, result any) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("traffic-usage: connection closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("traffic-usage: expected %s, got %s", want, req.Method)
		}
		if result == nil {
			return h.mux.SendOK(ctx, req.ID)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("traffic-usage: waiting for %s: %w", want, ctx.Err())
	}
}

func (h *conformanceHarness) Observe(context.Context) (any, error) {
	mon := getMonitor()
	if mon == nil {
		return nil, errors.New("traffic-usage: active monitor is nil")
	}
	mon.mu.Lock()
	defer mon.mu.Unlock()
	if mon.cfg == nil {
		return nil, errors.New("traffic-usage: monitor config is nil")
	}
	ifaces := make([]conformanceIfaceView, 0, len(mon.cfg.Interfaces))
	for _, ifc := range mon.cfg.Interfaces {
		ifaces = append(ifaces, conformanceIfaceView{
			Name:         ifc.Name,
			TrackIP:      ifc.TrackIP,
			StaleTimeout: ifc.StaleTimeout,
			MaxEntries:   ifc.MaxEntries,
			OutcomeState: mon.outcomes[ifc.Name].state,
		})
	}
	slices.SortFunc(ifaces, func(a, b conformanceIfaceView) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return conformanceObservation{
		Enabled:      mon.cfg.Enabled,
		Interval:     mon.cfg.Interval,
		TrackIP:      mon.cfg.TrackIP,
		StaleTimeout: mon.cfg.StaleTimeout,
		MaxEntries:   mon.cfg.MaxEntries,
		Interfaces:   ifaces,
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
				h.closeErr = errors.New("traffic-usage: plugin did not exit within timeout")
			}
		}
		activeMonitor.Store(h.prevMonitor)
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
