// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- reload conformance fixture
// Related: register.go -- plugin registration and runEngine lifecycle

package local

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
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

var conformanceBackendSeq atomic.Uint64

func init() {
	if err := registry.RegisterReloadConformance(Name, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: ddos-local: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"ddos": map[string]any{
			"local": map[string]any{
				"response-level":          responseAlert,
				"max-mitigation-duration": "1800",
				"forward-mitigation":      "false",
				"confidence-min":          "20",
			},
		},
	}
	treeB = map[string]any{
		"ddos": map[string]any{
			"local": map[string]any{
				"response-level":          "enforce",
				"max-mitigation-duration": "3600",
				"forward-mitigation":      "true",
				"confidence-min":          "60",
			},
		},
	}
	return treeA, treeB
}

type conformanceFirewallBackend struct {
	mu     sync.Mutex
	tables []firewall.Table
}

func (b *conformanceFirewallBackend) Apply(desired []firewall.Table) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tables = append([]firewall.Table(nil), desired...)
	return nil
}

func (b *conformanceFirewallBackend) ListTables() ([]firewall.Table, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]firewall.Table(nil), b.tables...), nil
}

func (b *conformanceFirewallBackend) GetCounters(string) ([]firewall.ChainCounters, error) {
	return nil, nil
}

func (b *conformanceFirewallBackend) Close() error { return nil }

type conformanceObservation struct {
	ResponseLevel         string
	MaxMitigationDuration int
	ForwardMitigation     bool
	ConfidenceMin         int
	Retired               bool
}

type conformanceHarness struct {
	prevBus       *ze.EventBus
	prevResponder *responder
	backendName   string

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
	seq := conformanceBackendSeq.Add(1)
	var nameBuf textbuf.Buffer
	nameBuf.Str("ddos-local-conformance-").Uint(seq)
	backendName := nameBuf.String()

	backend := &conformanceFirewallBackend{}
	if err := firewall.RegisterBackend(backendName, func() (firewall.Backend, error) {
		return backend, nil
	}); err != nil {
		return nil, fmt.Errorf("ddos-local register fake backend: %w", err)
	}
	if err := firewall.LoadBackend(backendName); err != nil {
		_ = firewall.UnregisterBackendForTest(backendName) //nolint:errcheck // cleanup on failed load
		return nil, fmt.Errorf("ddos-local load fake backend: %w", err)
	}

	prevBus := eventBusPtr.Load()
	prevResp := activeResponder.Load()
	var bus ze.EventBus = ddosevent.NewLocalBus()
	eventBusPtr.Store(&bus)
	activeResponder.Store(nil)
	return &conformanceHarness{
		prevBus:       prevBus,
		prevResponder: prevResp,
		backendName:   backendName,
	}, nil
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	if !h.started {
		return h.startAndConfigure(ctx, tree)
	}
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("ddos-local build sections: %w", err)
	}
	verifyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("ddos-local config-verify: %w", err)
	}
	if err := checkConformanceStatus(verifyRaw); err != nil {
		return fmt.Errorf("ddos-local config-verify: %w", err)
	}
	applyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigApply, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRoot}},
	})
	if err != nil {
		return fmt.Errorf("ddos-local config-apply: %w", err)
	}
	if err := checkConformanceStatus(applyRaw); err != nil {
		return fmt.Errorf("ddos-local config-apply: %w", err)
	}
	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("conformance-").Int(int64(h.txSeq))
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigCommitted, struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID.String()}); err != nil {
		return fmt.Errorf("ddos-local config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) startAndConfigure(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("ddos-local build initial sections: %w", err)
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
		return fmt.Errorf("ddos-local configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodDeclareCapabilities, nil); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("ddos-local share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodReady, nil); err != nil {
		return err
	}

	go h.serveRPCs(serveCtx)

	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("ddos-local runtime-ready: %w", err)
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
			return fmt.Errorf("ddos-local: connection closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("ddos-local: expected %s, got %s", want, req.Method)
		}
		if result == nil {
			return h.mux.SendOK(ctx, req.ID)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("ddos-local: waiting for %s: %w", want, ctx.Err())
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
	r := activeResponder.Load()
	if r == nil {
		return nil, errors.New("ddos-local: active responder is nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return conformanceObservation{
		ResponseLevel:         r.cfg.ResponseLevel,
		MaxMitigationDuration: r.cfg.MaxMitigationDuration,
		ForwardMitigation:     r.cfg.ForwardMitigation,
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
				h.closeErr = errors.New("ddos-local: plugin did not exit within timeout")
			}
		}
		activeResponder.Store(h.prevResponder)
		eventBusPtr.Store(h.prevBus)
		_ = firewall.RegisterTables(tableName, nil) //nolint:errcheck // cleanup
		if err := firewall.CloseBackend(); err != nil && h.closeErr == nil {
			h.closeErr = err
		}
		if err := firewall.UnregisterBackendForTest(h.backendName); err != nil && h.closeErr == nil {
			h.closeErr = err
		}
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
