// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- reload conformance fixture
// Related: register.go -- plugin registration and runEngine lifecycle

package flowspec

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
)

const (
	conformanceMethodDeclareCapabilities = "ze-plugin-engine:declare-capabilities"
	conformanceMethodReady               = "ze-plugin-engine:ready"
	conformanceCallbackConfigure         = "ze-plugin-callback:configure"
	conformanceCallbackShareRegistry     = "ze-plugin-callback:share-registry"
	conformanceCallbackPostStartup       = "ze-plugin-callback:post-startup"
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
		panic("BUG: ddos-flowspec: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		cfgRootDDoS: map[string]any{
			cfgSubFlowspec: map[string]any{
				cfgKeyResponseLevel:       responseAlert,
				"action":                  "rate-limit",
				"rate-limit-bytes":        "1000000",
				"hold-down":               "300",
				"probe-interval":          "60",
				"probe-window":            "10",
				"probe-rate":              "1000000",
				"announce-rate-limit":     "10",
				"max-mitigation-duration": "3600",
				"backoff-cap":             "3600",
				"blackhole-fallback":      "false",
				"confidence-min":          "0",
			},
		},
	}
	treeB = map[string]any{
		cfgRootDDoS: map[string]any{
			cfgSubFlowspec: map[string]any{
				cfgKeyResponseLevel:       responseEnforce,
				"action":                  "discard",
				"hold-down":               "600",
				"probe-interval":          "120",
				"probe-window":            "20",
				"probe-rate":              "500000",
				"announce-rate-limit":     "5",
				"max-mitigation-duration": "7200",
				"backoff-cap":             "7200",
				"blackhole-fallback":      "true",
				"confidence-min":          "70",
			},
		},
	}
	return treeA, treeB
}

type conformanceObservation struct {
	ResponseLevel         string
	Action                string
	RateLimitBytes        uint64
	HoldDown              int
	ProbeInterval         int
	ProbeWindow           int
	ProbeRate             float64
	AnnounceRateLimit     int
	MaxMitigationDuration int
	BackoffCap            int
	BlackholeFallback     bool
	ConfidenceMin         int
	Retired               bool
}

type conformanceHarness struct {
	prevResponder *responder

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
	prevResp := activeResponder.Load()
	activeResponder.Store(nil)
	return &conformanceHarness{
		prevResponder: prevResp,
	}, nil
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	if !h.started {
		return h.startAndConfigure(ctx, tree)
	}
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("ddos-flowspec build sections: %w", err)
	}
	verifyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("ddos-flowspec config-verify: %w", err)
	}
	if err := checkConformanceStatus(verifyRaw); err != nil {
		return fmt.Errorf("ddos-flowspec config-verify: %w", err)
	}
	applyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigApply, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRoot}},
	})
	if err != nil {
		return fmt.Errorf("ddos-flowspec config-apply: %w", err)
	}
	if err := checkConformanceStatus(applyRaw); err != nil {
		return fmt.Errorf("ddos-flowspec config-apply: %w", err)
	}
	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("conformance-").Int(int64(h.txSeq))
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigCommitted, struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID.String()}); err != nil {
		return fmt.Errorf("ddos-flowspec config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) startAndConfigure(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("ddos-flowspec build initial sections: %w", err)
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
		return fmt.Errorf("ddos-flowspec configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodDeclareCapabilities, nil); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("ddos-flowspec share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodReady, nil); err != nil {
		return err
	}

	go h.serveRPCs(serveCtx)

	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("ddos-flowspec runtime-ready: %w", err)
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackPostStartup, nil); err != nil {
		return fmt.Errorf("ddos-flowspec post-startup: %w", err)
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
			return fmt.Errorf("ddos-flowspec: connection closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("ddos-flowspec: expected %s, got %s", want, req.Method)
		}
		if result == nil {
			return h.mux.SendOK(ctx, req.ID)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("ddos-flowspec: waiting for %s: %w", want, ctx.Err())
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
			case rpc.MethodUpdateRoute:
				_ = h.mux.SendResult(ctx, req.ID, &rpc.UpdateRouteOutput{}) //nolint:errcheck // best-effort conformance reply during teardown
			default:
				_ = h.mux.SendOK(ctx, req.ID) //nolint:errcheck // best-effort conformance reply during teardown
			}
		case <-ctx.Done():
			return
		}
	}
}

func (h *conformanceHarness) Observe(context.Context) (any, error) {
	r := activeResponder.Load()
	if r == nil {
		return nil, errors.New("ddos-flowspec: active responder is nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return conformanceObservation{
		ResponseLevel:         r.cfg.ResponseLevel,
		Action:                r.cfg.Action,
		RateLimitBytes:        r.cfg.RateLimitBytes,
		HoldDown:              r.cfg.HoldDown,
		ProbeInterval:         r.cfg.ProbeInterval,
		ProbeWindow:           r.cfg.ProbeWindow,
		ProbeRate:             r.cfg.ProbeRate,
		AnnounceRateLimit:     r.cfg.AnnounceRateLimit,
		MaxMitigationDuration: r.cfg.MaxMitigationDuration,
		BackoffCap:            r.cfg.BackoffCap,
		BlackholeFallback:     r.cfg.BlackholeFallback,
		ConfidenceMin:         r.cfg.ConfidenceMin,
		Retired:               r.retired,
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
				h.closeErr = errors.New("ddos-flowspec: plugin did not exit within timeout")
			}
		}
		activeResponder.Store(h.prevResponder)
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
