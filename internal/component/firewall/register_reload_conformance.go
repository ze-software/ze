// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- firewall plugin registration
// Related: engine.go -- runEngine

package firewall

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	fwConformanceExitWait    = 5 * time.Second
	fwConformanceBackendPref = "conformance-mem-"
)

var fwConformanceSeq atomic.Uint64

func init() {
	if err := registry.RegisterReloadConformance(ConfigRoot, registry.ReloadConformanceFixture{
		Trees:      firewallConformanceTrees,
		NewHarness: newFirewallConformanceHarness,
	}); err != nil {
		panic("BUG: firewall: reload conformance registration failed: " + err.Error())
	}
}

func firewallConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		ConfigRoot: map[string]any{
			"flush-on-shutdown": fwBoolTrue,
			traceLeafTable: map[string]any{
				"conf": map[string]any{
					fwLeafFamily: fwFamilyInet,
					traceLeafChain: map[string]any{
						hookNameInput: map[string]any{
							fwLeafType: fwChainFilter,
							"hook":     hookNameInput,
							"priority": "0",
							"policy":   verdictAccept,
							fwLeafTerm: map[string]any{
								"allow": map[string]any{
									"then": map[string]any{verdictAccept: fwBoolTrue},
								},
							},
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		ConfigRoot: map[string]any{
			"flush-on-shutdown": fwBoolTrue,
			traceLeafTable: map[string]any{
				"conf": map[string]any{
					fwLeafFamily: fwFamilyInet,
					traceLeafChain: map[string]any{
						hookNameInput: map[string]any{
							fwLeafType: fwChainFilter,
							"hook":     hookNameInput,
							"priority": "0",
							"policy":   verdictDrop,
							fwLeafTerm: map[string]any{
								"deny": map[string]any{
									"then": map[string]any{verdictDrop: fwBoolTrue},
								},
							},
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type fwConformanceBackend struct {
	mu     sync.Mutex
	tables []Table
}

func (b *fwConformanceBackend) Apply(desired []Table) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tables = CloneTables(desired)
	return nil
}

func (b *fwConformanceBackend) ListTables() ([]Table, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return CloneTables(b.tables), nil
}

func (*fwConformanceBackend) GetCounters(string) ([]ChainCounters, error) {
	return nil, nil
}

func (*fwConformanceBackend) Close() error {
	return nil
}

type fwConformanceObservedChain struct {
	Name   string
	Policy string
	Terms  []string
}

type fwConformanceObservedTable struct {
	Name   string
	Family string
	Chains []fwConformanceObservedChain
}

type firewallConformanceHarness struct {
	mu          sync.Mutex
	started     bool
	closed      bool
	backendName string
	backend     *fwConformanceBackend
	mux         *rpc.MuxConn
	bridge      *rpc.DirectBridge
	engineEnd   net.Conn
	pluginEnd   net.Conn
	exited      chan int
	txSeq       int
}

func newFirewallConformanceHarness() (registry.ReloadConformanceHarness, error) {
	seq := fwConformanceSeq.Add(1)
	var tb textbuf.Buffer
	name := tb.Str(fwConformanceBackendPref).Uint(seq).String()
	backend := &fwConformanceBackend{}
	if err := RegisterBackend(name, func() (Backend, error) {
		return backend, nil
	}); err != nil {
		return nil, fmt.Errorf("firewall conformance: register backend: %w", err)
	}
	return &firewallConformanceHarness{
		backendName: name,
		backend:     backend,
	}, nil
}

func (h *firewallConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("firewall conformance harness is closed")
	}
	withBackend := h.withBackend(tree)
	if !h.started {
		return h.startLocked(ctx, withBackend)
	}
	return h.reloadLocked(ctx, withBackend)
}

func (h *firewallConformanceHarness) withBackend(tree map[string]any) map[string]any {
	rawFW, _ := tree[ConfigRoot].(map[string]any)
	cloned := make(map[string]any, len(rawFW)+1)
	maps.Copy(cloned, rawFW)
	cloned["backend"] = h.backendName
	return map[string]any{ConfigRoot: cloned}
}

func (h *firewallConformanceHarness) Observe(_ context.Context) (any, error) {
	h.mu.Lock()
	backend := h.backend
	started := h.started
	h.mu.Unlock()
	if !started {
		return nil, errors.New("firewall conformance harness has not been started")
	}
	if backend == nil {
		return nil, errors.New("firewall conformance harness: backend is not initialized")
	}
	tables, err := backend.ListTables()
	if err != nil {
		return nil, fmt.Errorf("firewall conformance: list tables: %w", err)
	}
	out := make([]fwConformanceObservedTable, 0, len(tables))
	for i := range tables {
		t := &tables[i]
		chains := make([]fwConformanceObservedChain, 0, len(t.Chains))
		for j := range t.Chains {
			c := &t.Chains[j]
			terms := make([]string, 0, len(c.Terms))
			for k := range c.Terms {
				terms = append(terms, c.Terms[k].Name)
			}
			slices.Sort(terms)
			chains = append(chains, fwConformanceObservedChain{
				Name:   c.Name,
				Policy: string(c.Policy),
				Terms:  terms,
			})
		}
		slices.SortFunc(chains, func(a, b fwConformanceObservedChain) int {
			return cmp.Compare(a.Name, b.Name)
		})
		out = append(out, fwConformanceObservedTable{
			Name:   t.Name,
			Family: string(t.Family),
			Chains: chains,
		})
	}
	slices.SortFunc(out, func(a, b fwConformanceObservedTable) int {
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.Family, b.Family)
	})
	return out, nil
}

func (h *firewallConformanceHarness) Close() error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	started := h.started
	backendName := h.backendName
	bridge := h.bridge
	mux := h.mux
	engineEnd := h.engineEnd
	pluginEnd := h.pluginEnd
	exited := h.exited
	h.mu.Unlock()

	var closeErr error
	if started {
		if bridge != nil {
			byeCtx, cancel := context.WithTimeout(context.Background(), fwConformanceExitWait)
			body, err := json.Marshal(&rpc.ByeInput{})
			if err == nil {
				_, _ = bridge.SendCallback(byeCtx, "ze-plugin-callback:bye", body) //nolint:errcheck // best-effort shutdown
			}
			cancel()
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
		if exited != nil {
			select {
			case <-exited:
			case <-time.After(fwConformanceExitWait):
				closeErr = errors.New("firewall conformance harness: engine did not exit after connection close")
			}
		}
		if bridge != nil {
			bridge.StopDispatch()
			bridge.WaitDispatch()
		}
	}

	setFlushOnShutdown(true)
	if err := RegisterTables(ConfigRoot, nil); err != nil {
		closeErr = errors.Join(closeErr, err)
	}
	if err := RegisterTables(conntrackHelperOwner, nil); err != nil {
		closeErr = errors.Join(closeErr, err)
	}
	if err := CloseBackend(); err != nil {
		closeErr = errors.Join(closeErr, err)
	}
	if err := UnregisterBackendForTest(backendName); err != nil {
		closeErr = errors.Join(closeErr, err)
	}
	return closeErr
}

func (h *firewallConformanceHarness) runPluginWorker(conn net.Conn) {
	h.exited <- runEngine(conn)
}

func (h *firewallConformanceHarness) startLocked(ctx context.Context, tree map[string]any) error {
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
		default:
			return nil, fmt.Errorf("firewall conformance: unexpected engine RPC %q", method)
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
	sections, err := firewallConformanceSections(tree)
	if err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("firewall conformance: configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, mux, "ze-plugin-engine:declare-capabilities", nil); err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{Commands: []rpc.RegistryCommand{}}); err != nil {
		return fmt.Errorf("firewall conformance: share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, mux, "ze-plugin-engine:ready", nil); err != nil {
		return err
	}
	if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("firewall conformance: runtime-ready: %w", err)
	}
	return nil
}

func (h *firewallConformanceHarness) reloadLocked(ctx context.Context, tree map[string]any) error {
	sections, err := firewallConformanceSections(tree)
	if err != nil {
		return err
	}
	verifyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-verify", &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("firewall conformance: config-verify: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(verifyRaw, &verifyOut); err != nil {
		return fmt.Errorf("firewall conformance: decode config-verify: %w", err)
	}
	if verifyOut.Error != "" {
		return errors.New(verifyOut.Error)
	}

	data, err := firewallConformanceSectionData(tree)
	if err != nil {
		return err
	}
	h.txSeq++
	var tb textbuf.Buffer
	txID := tb.Str("fw-conf-").Int(int64(h.txSeq)).String()

	applyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-apply", &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: ConfigRoot, Changed: data}},
	})
	if err != nil {
		return fmt.Errorf("firewall conformance: config-apply: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRaw, &applyOut); err != nil {
		return fmt.Errorf("firewall conformance: decode config-apply: %w", err)
	}
	if applyOut.Error != "" {
		return errors.New(applyOut.Error)
	}

	if _, err := h.callBridge(ctx, "ze-plugin-callback:config-committed", map[string]string{"transaction-id": txID}); err != nil {
		return fmt.Errorf("firewall conformance: config-committed: %w", err)
	}
	return nil
}

func (h *firewallConformanceHarness) callBridge(ctx context.Context, method string, params any) (json.RawMessage, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return h.bridge.SendCallback(ctx, method, body)
}

func (h *firewallConformanceHarness) expectAndAnswer(ctx context.Context, mux *rpc.MuxConn, want string, result any) error {
	select {
	case req, ok := <-mux.Requests():
		if !ok {
			return fmt.Errorf("firewall conformance: closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("firewall conformance: got %s, want %s", req.Method, want)
		}
		if result == nil {
			return mux.SendOK(ctx, req.ID)
		}
		return mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("firewall conformance: waiting for %s: %w", want, ctx.Err())
	}
}

func firewallConformanceSectionData(tree map[string]any) (string, error) {
	rawFW, ok := tree[ConfigRoot]
	if !ok {
		return "", fmt.Errorf("firewall conformance: missing %q root", ConfigRoot)
	}
	data, err := json.Marshal(map[string]any{ConfigRoot: rawFW})
	if err != nil {
		return "", fmt.Errorf("firewall conformance: marshal firewall section: %w", err)
	}
	return string(data), nil
}

func firewallConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	data, err := firewallConformanceSectionData(tree)
	if err != nil {
		return nil, err
	}
	return []rpc.ConfigSection{{Root: ConfigRoot, Data: data}}, nil
}
