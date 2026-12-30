// Design: docs/architecture/traffic/cp-survival-2-copp-port179.md -- reload conformance fixture
// Related: register.go -- plugin registration and runCoppPlugin lifecycle

package copp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	conformancePluginName                = "copp"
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
	if err := registry.RegisterReloadConformance(conformancePluginName, registry.ReloadConformanceFixture{
		Trees:      conformanceTrees,
		NewHarness: newConformanceHarness,
	}); err != nil {
		panic("BUG: copp: reload conformance registration failed: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"control-plane-protection": map[string]any{
			"bgp": map[string]any{
				"rate":              "100/second",
				"burst":             "200",
				"over-limit-policy": "drop",
				"protected-port":    []string{"179"},
				"trusted-source":    []string{"192.0.2.0/24"},
			},
		},
	}
	treeB = map[string]any{
		"control-plane-protection": map[string]any{
			"bgp": map[string]any{
				"rate":              "500/second",
				"burst":             "1000",
				"over-limit-policy": "accept",
				"protected-port":    []string{"179", "1179"},
				"trusted-source":    []string{"198.51.100.0/24", "2001:db8::/32"},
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

type conformanceTermView struct {
	Name   string
	Ports  []uint16
	HasLim bool
	Rate   uint64
	Unit   string
	Over   bool
	Burst  uint32
}

type conformanceChainView struct {
	Name  string
	Terms []conformanceTermView
}

type conformanceObservation struct {
	TableName string
	Family    string
	Chains    []conformanceChainView
}

type conformanceHarness struct {
	backendName string
	backend     *conformanceFirewallBackend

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
	nameBuf.Str("copp-conformance-").Uint(seq)
	backendName := nameBuf.String()

	backend := &conformanceFirewallBackend{}
	if err := firewall.RegisterBackend(backendName, func() (firewall.Backend, error) {
		return backend, nil
	}); err != nil {
		return nil, fmt.Errorf("copp register fake backend: %w", err)
	}
	if err := firewall.LoadBackend(backendName); err != nil {
		_ = firewall.UnregisterBackendForTest(backendName) //nolint:errcheck // cleanup on failed load
		return nil, fmt.Errorf("copp load fake backend: %w", err)
	}
	return &conformanceHarness{
		backendName: backendName,
		backend:     backend,
	}, nil
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	if !h.started {
		return h.startAndConfigure(ctx, tree)
	}
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("copp build sections: %w", err)
	}
	verifyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("copp config-verify: %w", err)
	}
	if err := checkConformanceStatus(verifyRaw); err != nil {
		return fmt.Errorf("copp config-verify: %w", err)
	}
	applyRaw, err := h.mux.CallRPC(ctx, conformanceCallbackConfigApply, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRoot}},
	})
	if err != nil {
		return fmt.Errorf("copp config-apply: %w", err)
	}
	if err := checkConformanceStatus(applyRaw); err != nil {
		return fmt.Errorf("copp config-apply: %w", err)
	}
	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("conformance-").Int(int64(h.txSeq))
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigCommitted, struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: txID.String()}); err != nil {
		return fmt.Errorf("copp config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) startAndConfigure(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildPluginConfigSections(tree, []string{configRoot})
	if err != nil {
		return fmt.Errorf("copp build initial sections: %w", err)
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
		PluginName:      conformancePluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("copp configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodDeclareCapabilities, nil); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceCallbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("copp share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, conformanceMethodReady, nil); err != nil {
		return err
	}

	go h.serveRPCs(serveCtx)

	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("copp runtime-ready: %w", err)
	}
	h.prevTree = tree
	h.started = true
	return nil
}

func (h *conformanceHarness) runPlugin(conn net.Conn) {
	h.exited <- runCoppPlugin(conn)
}

func (h *conformanceHarness) expectAndAnswer(ctx context.Context, want string, result any) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("copp: connection closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("copp: expected %s, got %s", want, req.Method)
		}
		if result == nil {
			return h.mux.SendOK(ctx, req.ID)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("copp: waiting for %s: %w", want, ctx.Err())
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
	tables, err := h.backend.ListTables()
	if err != nil {
		return nil, err
	}
	for i := range tables {
		t := &tables[i]
		if t.Name != coppTableName {
			continue
		}
		chains := make([]conformanceChainView, 0, len(t.Chains))
		for j := range t.Chains {
			c := &t.Chains[j]
			terms := make([]conformanceTermView, 0, len(c.Terms))
			for k := range c.Terms {
				term := &c.Terms[k]
				tv := conformanceTermView{Name: term.Name}
				for _, m := range term.Matches {
					if dp, ok := m.(firewall.MatchDestinationPort); ok {
						for _, r := range dp.Ranges {
							tv.Ports = append(tv.Ports, r.Lo)
						}
					}
				}
				slices.Sort(tv.Ports)
				for _, a := range term.Actions {
					lim, ok := a.(firewall.Limit)
					if !ok {
						continue
					}
					tv.HasLim = true
					tv.Rate = lim.Rate
					tv.Unit = lim.Unit
					tv.Over = lim.Over
					tv.Burst = lim.Burst
				}
				terms = append(terms, tv)
			}
			chains = append(chains, conformanceChainView{Name: c.Name, Terms: terms})
		}
		return conformanceObservation{
			TableName: t.Name,
			Family:    t.Family.String(),
			Chains:    chains,
		}, nil
	}
	return nil, errors.New("copp: ze_copp table not present in firewall backend")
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
				h.closeErr = errors.New("copp: plugin did not exit within timeout")
			}
		}
		_ = firewall.RegisterTables(coppOwner, nil) //nolint:errcheck // cleanup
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
