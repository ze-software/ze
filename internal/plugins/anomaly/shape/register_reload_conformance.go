// Design: docs/architecture/anomaly/anomaly-2-shape.md -- reload conformance fixture
// Related: register.go -- plugin registration and runEngine lifecycle

package shape

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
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
		panic("BUG: anomaly-shape: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"anomaly": map[string]any{
			"shape": map[string]any{
				fieldMode:          "shadow",
				fieldAction:        "limit",
				"limit-rate":       "1000",
				"limit-unit":       "second",
				"limit-burst":      "50",
				"auto-revert-ttl":  "300",
				"blast-radius-cap": "16",
				fieldKillSwitch:    "false",
				"allowlist":        []string{"192.0.2.0/24"},
			},
		},
	}
	treeB = map[string]any{
		"anomaly": map[string]any{
			"shape": map[string]any{
				fieldMode:          "armed",
				fieldAction:        "drop",
				"limit-rate":       "2500",
				"limit-unit":       "minute",
				"limit-burst":      "100",
				"auto-revert-ttl":  "600",
				"blast-radius-cap": "32",
				fieldKillSwitch:    "false",
				"allowlist":        []string{"198.51.100.0/24", "2001:db8::/32"},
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
	Mode           string
	Action         string
	LimitRate      uint64
	LimitUnit      string
	LimitBurst     uint32
	AutoRevertTTL  int
	BlastRadiusCap int
	KillSwitch     bool
	Allowlist      []string
	Retired        bool
}

type conformanceHarness struct {
	prevBus            *ze.EventBus
	prevResponder      *responder
	prevApplyTables    func(string, []firewall.Table) (firewall.ReconcileResult, error)
	prevRegisterTables func(string, []firewall.Table) error
	prevApplyAll       func() error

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
	prevResp := loadGlobalResponder()
	prevApply := applyTables
	prevReg := registerTables
	prevAll := applyAll

	var bus ze.EventBus = conformanceEventBus{}
	eventBusPtr.Store(&bus)
	setGlobalResponder(nil)
	applyTables = func(string, []firewall.Table) (firewall.ReconcileResult, error) {
		return firewall.ReconcileApplied, nil
	}
	registerTables = func(string, []firewall.Table) error { return nil }
	applyAll = func() error { return nil }

	return &conformanceHarness{
		prevBus:            prevBus,
		prevResponder:      prevResp,
		prevApplyTables:    prevApply,
		prevRegisterTables: prevReg,
		prevApplyAll:       prevAll,
	}, nil
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	if !h.started {
		return h.startAndConfigure(ctx, tree)
	}
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("anomaly-shape build sections: %w", err)
	}
	verifyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("anomaly-shape config-verify: %w", err)
	}
	if err := checkConformanceStatus(verifyRaw); err != nil {
		return fmt.Errorf("anomaly-shape config-verify: %w", err)
	}
	applyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigApply, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRoot}},
	})
	if err != nil {
		return fmt.Errorf("anomaly-shape config-apply: %w", err)
	}
	if err := checkConformanceStatus(applyRaw); err != nil {
		return fmt.Errorf("anomaly-shape config-apply: %w", err)
	}
	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("conformance-").Int(int64(h.txSeq))
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigCommitted, struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID.String()}); err != nil {
		return fmt.Errorf("anomaly-shape config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) startAndConfigure(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("anomaly-shape build initial sections: %w", err)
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
		return fmt.Errorf("anomaly-shape configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodDeclareCapabilities, nil); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("anomaly-shape share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodReady, nil); err != nil {
		return err
	}

	go h.serveRPCs(serveCtx)

	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("anomaly-shape runtime-ready: %w", err)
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
			return fmt.Errorf("anomaly-shape: connection closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("anomaly-shape: expected %s, got %s", want, req.Method)
		}
		if result == nil {
			return h.mux.SendOK(ctx, req.ID)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("anomaly-shape: waiting for %s: %w", want, ctx.Err())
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
	r := loadGlobalResponder()
	if r == nil {
		return nil, errors.New("anomaly-shape: active responder is nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	allow := make([]string, 0, len(r.cfg.Allowlist))
	for _, p := range r.cfg.Allowlist {
		allow = append(allow, p.String())
	}
	slices.Sort(allow)
	return conformanceObservation{
		Mode:           r.cfg.Mode,
		Action:         r.cfg.Action,
		LimitRate:      r.cfg.LimitRate,
		LimitUnit:      r.cfg.LimitUnit,
		LimitBurst:     r.cfg.LimitBurst,
		AutoRevertTTL:  r.cfg.AutoRevertTTL,
		BlastRadiusCap: r.cfg.BlastRadiusCap,
		KillSwitch:     r.cfg.KillSwitch,
		Allowlist:      allow,
		Retired:        r.retired,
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
				h.closeErr = errors.New("anomaly-shape: plugin did not exit within timeout")
			}
		}
		applyTables = h.prevApplyTables
		registerTables = h.prevRegisterTables
		applyAll = h.prevApplyAll
		setGlobalResponder(h.prevResponder)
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
