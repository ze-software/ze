// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- firewall-wireguard reload conformance fixture

package wireguard

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	conformanceTxID              = "conformance-tx"
	methodDeclareCapabilities    = "ze-plugin-engine:declare-capabilities"
	methodEngineReady            = "ze-plugin-engine:ready"
	callbackConfigure            = "ze-plugin-callback:configure"
	callbackShareRegistry        = "ze-plugin-callback:share-registry"
	callbackConfigVerify         = "ze-plugin-callback:config-verify"
	callbackConfigApply          = "ze-plugin-callback:config-apply"
	callbackConfigCommitted      = "ze-plugin-callback:config-committed"
	conformancePipeTimeout       = 5 * time.Second
	conformanceReadyPollInterval = time.Millisecond
)

var wireguardConformanceSeq atomic.Uint64

func init() {
	err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newWireguardConformanceHarness()
		},
	})
	if err != nil {
		panic("BUG: " + pluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		ifaceRoot: map[string]any{
			wireguardList: map[string]any{
				"wg0": map[string]any{
					leafListenPort: "51820",
					leafAllowFrom:  []any{"192.0.2.0/24"},
				},
			},
		},
	}
	treeB = map[string]any{
		ifaceRoot: map[string]any{
			wireguardList: map[string]any{
				"wg0": map[string]any{
					leafListenPort: "51821",
					leafAllowFrom:  []any{"198.51.100.0/24", "203.0.113.0/24"},
				},
			},
		},
	}
	return treeA, treeB
}

type fakeConformanceWGBackend struct {
	mu    sync.RWMutex
	holds []firewall.Table
}

func (b *fakeConformanceWGBackend) Apply(desired []firewall.Table) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	copied := make([]firewall.Table, len(desired))
	copy(copied, desired)
	b.holds = copied
	return nil
}

func (b *fakeConformanceWGBackend) ListTables() ([]firewall.Table, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	copied := make([]firewall.Table, len(b.holds))
	copy(copied, b.holds)
	return copied, nil
}

func (*fakeConformanceWGBackend) GetCounters(string) ([]firewall.ChainCounters, error) {
	return nil, nil
}

func (*fakeConformanceWGBackend) Close() error {
	return nil
}

type wgSetObservation struct {
	Name     string
	Elements []string
}

type wgTableObservation struct {
	Name   string
	Family string
	Chains []string
	Sets   []wgSetObservation
}

func (b *fakeConformanceWGBackend) snapshot() []wgTableObservation {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]wgTableObservation, 0, len(b.holds))
	for _, tbl := range b.holds {
		chains := make([]string, 0, len(tbl.Chains))
		for _, c := range tbl.Chains {
			chains = append(chains, c.Name)
		}
		slices.Sort(chains)
		sets := make([]wgSetObservation, 0, len(tbl.Sets))
		for _, s := range tbl.Sets {
			elems := make([]string, 0, len(s.Elements))
			for _, e := range s.Elements {
				elems = append(elems, e.Value)
			}
			slices.Sort(elems)
			sets = append(sets, wgSetObservation{
				Name:     s.Name,
				Elements: elems,
			})
		}
		slices.SortFunc(sets, func(a, b wgSetObservation) int {
			return cmp.Compare(a.Name, b.Name)
		})
		out = append(out, wgTableObservation{
			Name:   tbl.Name,
			Family: tbl.Family.String(),
			Chains: chains,
			Sets:   sets,
		})
	}
	slices.SortFunc(out, func(a, b wgTableObservation) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return out
}

type wireguardConformanceHarness struct {
	backendName string
	backend     *fakeConformanceWGBackend
	engineEnd   net.Conn
	pluginEnd   net.Conn
	mux         *rpc.MuxConn
	bridge      *rpc.DirectBridge
	done        chan int
	started     bool
	closeOnce   sync.Once
	closeErr    error
}

func newWireguardConformanceHarness() (*wireguardConformanceHarness, error) {
	_ = firewall.RegisterTables(tableOwner, nil)
	_ = firewall.CloseBackend()

	b := &fakeConformanceWGBackend{}
	var tb textbuf.Buffer
	backendName := tb.Str("conformance-wg-").Uint(wireguardConformanceSeq.Add(1)).String()
	if err := firewall.RegisterBackend(backendName, func() (firewall.Backend, error) {
		return b, nil
	}); err != nil {
		return nil, fmt.Errorf("register firewall backend: %w", err)
	}
	if err := firewall.LoadBackend(backendName); err != nil {
		_ = firewall.UnregisterBackendForTest(backendName)
		return nil, fmt.Errorf("load firewall backend: %w", err)
	}

	engineEnd, pluginEnd := net.Pipe()
	h := &wireguardConformanceHarness{
		backendName: backendName,
		backend:     b,
		engineEnd:   engineEnd,
		pluginEnd:   pluginEnd,
		mux:         rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:      rpc.NewDirectBridge(),
		done:        make(chan int, 1),
	}
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h, nil
}

func (h *wireguardConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runWireguardPlugin(conn)
}

func (h *wireguardConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := encodeConformanceSections(tree)
	if err != nil {
		return err
	}
	if !h.started {
		if err := h.performStartup(ctx, sections); err != nil {
			return err
		}
		h.started = true
		return nil
	}
	return h.performReload(ctx, sections, tree)
}

func (h *wireguardConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      pluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, callbackConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, methodDeclareCapabilities); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, callbackShareRegistry, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, methodEngineReady); err != nil {
		return err
	}
	if err := h.waitBridgeReady(ctx); err != nil {
		return err
	}
	_, err := h.bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil)
	if err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	return nil
}

func (h *wireguardConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerifyOrApply(ctx, callbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	newRaw, err := json.Marshal(tree)
	if err != nil {
		return fmt.Errorf("marshal new interface/wireguard section: %w", err)
	}
	diffSections := []rpc.ConfigDiffSection{
		{
			Root:    configRoot,
			Changed: string(newRaw),
		},
	}
	if err := h.callVerifyOrApply(ctx, callbackConfigApply, &rpc.ConfigApplyInput{Sections: diffSections}); err != nil {
		return err
	}
	commitInput := map[string]any{"transaction-id": conformanceTxID}
	if _, err := h.sendCallback(ctx, callbackConfigCommitted, commitInput); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	return nil
}

func (h *wireguardConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
	var raw json.RawMessage
	if params != nil {
		encoded, err := json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("marshal %s: %w", method, err)
		}
		raw = encoded
	}
	return h.bridge.SendCallback(ctx, method, raw)
}

func (h *wireguardConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
	raw, err := h.sendCallback(ctx, method, params)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	if len(raw) == 0 {
		return nil
	}
	var out rpc.ConfigApplyOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("%s unmarshal output: %w", method, err)
	}
	if out.Status == rpc.StatusError {
		return fmt.Errorf("%s refused: %s", method, out.Error)
	}
	return nil
}

func (h *wireguardConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("waiting for %s: mux closed", want)
		}
		if req.Method != want {
			return fmt.Errorf("expected method %q, got %q", want, req.Method)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *wireguardConformanceHarness) expectOK(ctx context.Context, want string) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("waiting for %s: mux closed", want)
		}
		if req.Method != want {
			return fmt.Errorf("expected method %q, got %q", want, req.Method)
		}
		return h.mux.SendOK(ctx, req.ID)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *wireguardConformanceHarness) waitBridgeReady(ctx context.Context) error {
	ticker := time.NewTicker(conformanceReadyPollInterval)
	defer ticker.Stop()
	for !h.bridge.Ready() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}

// Observe captures sorted tables, chains, and sets held by the fake firewall backend.
func (h *wireguardConformanceHarness) Observe(_ context.Context) (any, error) {
	return h.backend.snapshot(), nil
}

// Close shuts down the plugin engine and unregisters the fake firewall backend.
func (h *wireguardConformanceHarness) Close() error {
	h.closeOnce.Do(func() {
		h.bridge.CloseCallbacks()
		if err := h.mux.Close(); err != nil {
			if !errors.Is(err, net.ErrClosed) {
				if !errors.Is(err, io.EOF) {
					h.closeErr = err
				}
			}
		}
		_ = h.engineEnd.Close()
		_ = h.pluginEnd.Close()
		timer := time.NewTimer(conformancePipeTimeout)
		defer timer.Stop()
		select {
		case <-h.done:
		case <-timer.C:
			if h.closeErr == nil {
				h.closeErr = errors.New("timed out waiting for plugin engine shutdown")
			}
		}
		_ = firewall.RegisterTables(tableOwner, nil)
		_ = firewall.CloseBackend()
		_ = firewall.UnregisterBackendForTest(h.backendName)
	})
	return h.closeErr
}

func encodeConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("marshal interface/wireguard config: %w", err)
	}
	return []rpc.ConfigSection{
		{Root: configRoot, Data: string(raw)},
		{Root: policy.RootName, Data: "{}"},
	}, nil
}
