// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- reload conformance fixture
// Related: register.go -- plugin registration and runEngine lifecycle

package detect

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
	"github.com/ze-software/ze/internal/core/ddosevent"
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
		panic("BUG: ddos-detect: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		cfgRootDDoS: map[string]any{
			cfgSubDetect: map[string]any{
				cfgKeyEnabled:              cfgValTrue,
				"check-interval":           "1",
				"confirm-duration":         "3",
				"clear-consecutive-checks": "10",
				"baseline-window":          "300",
				"threshold-multiplier":     "3.0",
				"absolute-floor":           "5000",
				"startup-grace":            "90",
				"bps-trigger-enable":       cfgValTrue,
				"bps-threshold-multiplier": "3.0",
				"bps-floor":                "50000000",
				"characterize-enable":      cfgValTrue,
				"top-n-sources":            "10",
				"characterize-window":      "10",
				"characterize-timeout":     "2000",
				"entropy-threshold":        "2.0",
				"policy": map[string]any{
					"default-action": "deny",
					"rule": map[string]any{
						"192.0.2.0/24": map[string]any{
							"action":    "allow",
							"match":     "any",
							cfgKeyScope: "mitigation",
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		cfgRootDDoS: map[string]any{
			cfgSubDetect: map[string]any{
				cfgKeyEnabled:              cfgValTrue,
				"check-interval":           "2",
				"confirm-duration":         "5",
				"clear-consecutive-checks": "15",
				"baseline-window":          "600",
				"threshold-multiplier":     "4.5",
				"absolute-floor":           "10000",
				"startup-grace":            "120",
				"bps-trigger-enable":       cfgValFalse,
				"bps-threshold-multiplier": "4.0",
				"bps-floor":                "100000000",
				"characterize-enable":      cfgValFalse,
				"top-n-sources":            "20",
				"characterize-window":      "15",
				"characterize-timeout":     "3000",
				"entropy-threshold":        "2.5",
				"policy": map[string]any{
					"default-action": "allow",
					"rule": map[string]any{
						"198.51.100.0/24": map[string]any{
							"action":    "deny",
							"match":     "destination",
							cfgKeyScope: "detection",
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformancePolicyRule struct {
	Prefix string
	Action string
	Match  string
	Scope  string
}

type conformanceObservation struct {
	Enabled                bool
	CheckInterval          int
	ConfirmDuration        int
	ClearConsecutive       int
	BaselineWindow         int
	ThresholdMultiplier    float64
	AbsoluteFloor          float64
	StartupGrace           int
	BpsTriggerEnable       bool
	BpsThresholdMultiplier float64
	BpsFloor               float64
	CharacterizeEnable     bool
	TopNSources            int
	CharacterizeWindow     int
	CharacterizeTimeout    int
	EntropyThreshold       float64
	DefaultPolicyAction    string
	PolicyRules            []conformancePolicyRule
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
	prevDet := loadActiveDetector()
	var bus ze.EventBus = ddosevent.NewLocalBus()
	eventBusPtr.Store(&bus)
	setActiveDetector(nil)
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
		return fmt.Errorf("ddos-detect build sections: %w", err)
	}
	verifyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("ddos-detect config-verify: %w", err)
	}
	if err := checkConformanceStatus(verifyRaw); err != nil {
		return fmt.Errorf("ddos-detect config-verify: %w", err)
	}
	applyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigApply, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRoot}},
	})
	if err != nil {
		return fmt.Errorf("ddos-detect config-apply: %w", err)
	}
	if err := checkConformanceStatus(applyRaw); err != nil {
		return fmt.Errorf("ddos-detect config-apply: %w", err)
	}
	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("conformance-").Int(int64(h.txSeq))
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigCommitted, struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID.String()}); err != nil {
		return fmt.Errorf("ddos-detect config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) startAndConfigure(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("ddos-detect build initial sections: %w", err)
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
		return fmt.Errorf("ddos-detect configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodDeclareCapabilities, nil); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("ddos-detect share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodReady, nil); err != nil {
		return err
	}

	go h.serveRPCs(serveCtx)

	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("ddos-detect runtime-ready: %w", err)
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
			return fmt.Errorf("ddos-detect: connection closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("ddos-detect: expected %s, got %s", want, req.Method)
		}
		if result == nil {
			return h.mux.SendOK(ctx, req.ID)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("ddos-detect: waiting for %s: %w", want, ctx.Err())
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
			switch req.Method {
			case rpc.MethodStateGet:
				_ = h.mux.SendResult(ctx, req.ID, &rpc.StateOutput{Status: rpc.StateAbsent}) //nolint:errcheck // best-effort conformance reply during teardown
			case rpc.MethodStatePut, rpc.MethodStateRemove:
				_ = h.mux.SendResult(ctx, req.ID, &rpc.StateOutput{Status: rpc.StateOK}) //nolint:errcheck // best-effort conformance reply during teardown
			default:
				_ = h.mux.SendOK(ctx, req.ID) //nolint:errcheck // best-effort conformance reply during teardown
			}
		case <-ctx.Done():
			return
		}
	}
}

func (h *conformanceHarness) Observe(context.Context) (any, error) {
	d := loadActiveDetector()
	if d == nil {
		return nil, errors.New("ddos-detect: active detector is nil")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	obs := conformanceObservation{
		Enabled:                d.cfg.Enabled,
		CheckInterval:          d.cfg.CheckInterval,
		ConfirmDuration:        d.cfg.ConfirmDuration,
		ClearConsecutive:       d.cfg.ClearConsecutive,
		BaselineWindow:         d.cfg.BaselineWindow,
		ThresholdMultiplier:    d.cfg.ThresholdMultiplier,
		AbsoluteFloor:          d.cfg.AbsoluteFloor,
		StartupGrace:           d.cfg.StartupGrace,
		BpsTriggerEnable:       d.cfg.BpsTriggerEnable,
		BpsThresholdMultiplier: d.cfg.BpsThresholdMultiplier,
		BpsFloor:               d.cfg.BpsFloor,
		CharacterizeEnable:     d.cfg.CharacterizeEnable,
		TopNSources:            d.cfg.TopNSources,
		CharacterizeWindow:     d.cfg.CharacterizeWindow,
		CharacterizeTimeout:    d.cfg.CharacterizeTimeout,
		EntropyThreshold:       d.cfg.EntropyThreshold,
	}
	if d.cfg.Policy != nil {
		obs.DefaultPolicyAction = d.cfg.Policy.DefaultAction
		rules := make([]conformancePolicyRule, 0, len(d.cfg.Policy.Rules))
		for _, rule := range d.cfg.Policy.Rules {
			rules = append(rules, conformancePolicyRule{
				Prefix: rule.Prefix.String(),
				Action: rule.Action,
				Match:  rule.Match,
				Scope:  rule.Scope,
			})
		}
		slices.SortFunc(rules, func(a, b conformancePolicyRule) int {
			return cmp.Compare(a.Prefix, b.Prefix)
		})
		obs.PolicyRules = rules
	}
	return obs, nil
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
				h.closeErr = errors.New("ddos-detect: plugin did not exit within timeout")
			}
		}
		setActiveDetector(h.prevDetector)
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
