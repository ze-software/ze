// Design: docs/architecture/anomaly/anomaly-1-detect.md -- reload conformance fixture
// Related: register.go -- plugin registration and runEngine lifecycle

package detect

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
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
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
		panic("BUG: anomaly-detect: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		rootAnomaly: map[string]any{
			sectionDetect: map[string]any{
				enabledLeaf:                 boolTrue,
				"deviation-threshold":       "3.5",
				"min-features-to-correlate": "2",
				"min-cohort-size":           "4",
				"corroboration-weight":      "0.5",
				"confirm-duration":          "3",
				"clear-consecutive":         "10",
				"baseline-window":           "300",
				"cohort-prefix-len-v4":      "24",
				"cohort-prefix-len-v6":      "48",
			},
		},
	}
	treeB = map[string]any{
		rootAnomaly: map[string]any{
			sectionDetect: map[string]any{
				enabledLeaf:                 boolTrue,
				"deviation-threshold":       "5.5",
				"min-features-to-correlate": "3",
				"min-cohort-size":           "6",
				"corroboration-weight":      "0.75",
				"confirm-duration":          "5",
				"clear-consecutive":         "15",
				"baseline-window":           "600",
				"cohort-prefix-len-v4":      "20",
				"cohort-prefix-len-v6":      "56",
			},
		},
	}
	return treeA, treeB
}

type conformanceEventBus struct{}

func (conformanceEventBus) Emit(string, string, any) (int, error) { return 0, nil }
func (conformanceEventBus) Subscribe(string, string, func(any)) func() {
	return func() {}
}

type conformanceObservation struct {
	Enabled                bool
	DeviationThreshold     float64
	MinFeaturesToCorrelate int
	MinCohortSize          int
	CorroborationWeight    float64
	ConfirmDuration        int
	ClearConsecutive       int
	BaselineWindow         int
	CohortPrefixLenV4      int
	CohortPrefixLenV6      int
	Alpha                  float64
}

type conformanceHarness struct {
	prevBus      *ze.EventBus
	prevDetector *detector

	started   bool
	prevTree  map[string]any
	txSeq     int
	mux       *rpc.MuxConn
	pluginEnd net.Conn
	engineEnd net.Conn
	serveStop context.CancelFunc
	exited    chan int
	serveDone chan struct{}
	closeOnce sync.Once
	closeErr  error
}

func newConformanceHarness() (registry.ReloadConformanceHarness, error) {
	prevBus := eventBusPtr.Load()
	prevDet := loadGlobalDetector()
	var bus ze.EventBus = conformanceEventBus{}
	eventBusPtr.Store(&bus)
	setGlobalDetector(nil)
	return &conformanceHarness{
		prevBus:      prevBus,
		prevDetector: prevDet,
	}, nil
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	if !h.started {
		return h.startAndConfigure(ctx, tree)
	}
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("anomaly-detect build sections: %w", err)
	}
	verifyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("anomaly-detect config-verify: %w", err)
	}
	if err := checkConformanceStatus(verifyRaw); err != nil {
		return fmt.Errorf("anomaly-detect config-verify: %w", err)
	}
	applyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigApply, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRoot}},
	})
	if err != nil {
		return fmt.Errorf("anomaly-detect config-apply: %w", err)
	}
	if err := checkConformanceStatus(applyRaw); err != nil {
		return fmt.Errorf("anomaly-detect config-apply: %w", err)
	}
	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("conformance-").Int(int64(h.txSeq))
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigCommitted, struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID.String()}); err != nil {
		return fmt.Errorf("anomaly-detect config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) startAndConfigure(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("anomaly-detect build initial sections: %w", err)
	}

	pluginEnd, engineEnd := net.Pipe()
	h.pluginEnd = pluginEnd
	h.engineEnd = engineEnd
	h.mux = rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	h.exited = make(chan int, 1)
	h.serveDone = make(chan struct{})
	serveCtx, serveStop := context.WithCancel(context.Background())
	h.serveStop = serveStop

	go h.runPlugin(pluginEnd)

	if err := h.expectAndAnswer(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      Name,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("anomaly-detect configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodDeclareCapabilities, nil); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("anomaly-detect share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodReady, nil); err != nil {
		return err
	}

	go h.serveRPCs(serveCtx)

	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("anomaly-detect runtime-ready: %w", err)
	}
	h.prevTree = tree
	h.started = true
	return nil
}

func (h *conformanceHarness) runPlugin(conn net.Conn) {
	h.exited <- runEngine(conn)
}

func (h *conformanceHarness) expectAndAnswer(ctx context.Context, want string, result any) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("anomaly-detect: connection closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("anomaly-detect: expected %s, got %s", want, req.Method)
		}
		if result == nil {
			return h.mux.SendOK(ctx, req.ID)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("anomaly-detect: waiting for %s: %w", want, ctx.Err())
	}
}

func (h *conformanceHarness) serveRPCs(ctx context.Context) {
	defer close(h.serveDone)
	for {
		select {
		case req, ok := <-h.mux.Requests():
			if !ok {
				return
			}
			_ = h.mux.SendOK(ctx, req.ID) //nolint:errcheck // best-effort conformance reply during teardown
		case <-ctx.Done():
			return
		}
	}
}

func (h *conformanceHarness) Observe(context.Context) (any, error) {
	d := loadGlobalDetector()
	if d == nil {
		return nil, errors.New("anomaly-detect: active detector is nil")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return conformanceObservation{
		Enabled:                d.cfg.Enabled,
		DeviationThreshold:     d.cfg.DeviationThreshold,
		MinFeaturesToCorrelate: d.cfg.MinFeaturesToCorrelate,
		MinCohortSize:          d.cfg.MinCohortSize,
		CorroborationWeight:    d.cfg.CorroborationWeight,
		ConfirmDuration:        d.cfg.ConfirmDuration,
		ClearConsecutive:       d.cfg.ClearConsecutive,
		BaselineWindow:         d.cfg.BaselineWindow,
		CohortPrefixLenV4:      d.cfg.CohortPrefixLenV4,
		CohortPrefixLenV6:      d.cfg.CohortPrefixLenV6,
		Alpha:                  d.alpha,
	}, nil
}

func (h *conformanceHarness) Close() error {
	h.closeOnce.Do(func() {
		if h.serveStop != nil {
			h.serveStop()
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
		if h.serveDone != nil {
			<-h.serveDone
		}
		if h.exited != nil {
			select {
			case <-h.exited:
			case <-time.After(conformanceExitTimeout):
				h.closeErr = errors.New("anomaly-detect: plugin did not exit within timeout")
			}
		}
		setGlobalDetector(h.prevDetector)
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
