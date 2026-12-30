// Design: docs/architecture/firewall/firewall-irr.md -- firewall-irr reload conformance fixture

package irr

import (
	"cmp"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	conformanceASSetA            = "AS-CONFORM-A"
	conformanceASSetB            = "AS-CONFORM-B"
	conformanceTxID              = "conformance-tx"
	methodDeclareCapabilities    = "ze-plugin-engine:declare-capabilities"
	methodEngineReady            = "ze-plugin-engine:ready"
	callbackConfigure            = "ze-plugin-callback:configure"
	callbackShareRegistry        = "ze-plugin-callback:share-registry"
	callbackConfigVerify         = "ze-plugin-callback:config-verify"
	callbackConfigApply          = "ze-plugin-callback:config-apply"
	callbackConfigCommitted      = "ze-plugin-callback:config-committed"
	callbackConfigComplete       = "ze-plugin-callback:config-complete"
	conformancePipeTimeout       = 5 * time.Second
	conformanceReadyPollInterval = time.Millisecond
	conformanceSourceASSet       = "source-as-set"
)

var irrConformanceSeq atomic.Uint64

func init() {
	err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newIRRConformanceHarness()
		},
	})
	if err != nil {
		panic("BUG: " + pluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRoot: map[string]any{
			"irr": map[string]any{
				"interface": map[string]any{
					"eth0": map[string]any{
						conformanceSourceASSet: conformanceASSetA,
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRoot: map[string]any{
			"irr": map[string]any{
				"interface": map[string]any{
					"eth0": map[string]any{
						conformanceSourceASSet: conformanceASSetB,
					},
					"eth1": map[string]any{
						conformanceSourceASSet: conformanceASSetA,
					},
				},
			},
		},
	}
	return treeA, treeB
}

type fakeConformanceIRRBackend struct {
	mu         sync.RWMutex
	holds      []firewall.Table
	applyCount atomic.Uint64
}

func (b *fakeConformanceIRRBackend) Apply(desired []firewall.Table) error {
	b.mu.Lock()
	copied := make([]firewall.Table, len(desired))
	copy(copied, desired)
	b.holds = copied
	b.mu.Unlock()
	b.applyCount.Add(1)
	return nil
}

func (b *fakeConformanceIRRBackend) ListTables() ([]firewall.Table, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	copied := make([]firewall.Table, len(b.holds))
	copy(copied, b.holds)
	return copied, nil
}

func (*fakeConformanceIRRBackend) GetCounters(string) ([]firewall.ChainCounters, error) {
	return nil, nil
}

func (*fakeConformanceIRRBackend) Close() error {
	return nil
}

type irrSetObservation struct {
	Name     string
	Elements []string
}

type irrTableObservation struct {
	Name   string
	Family string
	Chains []string
	Sets   []irrSetObservation
}

func (b *fakeConformanceIRRBackend) snapshot() []irrTableObservation {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]irrTableObservation, 0, len(b.holds))
	for _, tbl := range b.holds {
		chains := make([]string, 0, len(tbl.Chains))
		for _, c := range tbl.Chains {
			chains = append(chains, c.Name)
		}
		slices.Sort(chains)
		sets := make([]irrSetObservation, 0, len(tbl.Sets))
		for _, s := range tbl.Sets {
			elems := make([]string, 0, len(s.Elements))
			for _, e := range s.Elements {
				elems = append(elems, e.Value)
			}
			slices.Sort(elems)
			sets = append(sets, irrSetObservation{
				Name:     s.Name,
				Elements: elems,
			})
		}
		slices.SortFunc(sets, func(a, b irrSetObservation) int {
			return cmp.Compare(a.Name, b.Name)
		})
		out = append(out, irrTableObservation{
			Name:   tbl.Name,
			Family: tbl.Family.String(),
			Chains: chains,
			Sets:   sets,
		})
	}
	slices.SortFunc(out, func(a, b irrTableObservation) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return out
}

type irrStoreFixture struct {
	mu     sync.RWMutex
	values map[string][]byte
}

func newIRRStoreFixture() (*irrStoreFixture, error) {
	f := &irrStoreFixture{values: make(map[string][]byte)}
	if err := f.seedSet(1, conformanceASSetA, "192.0.2.0/24"); err != nil {
		return nil, err
	}
	if err := f.seedSet(2, conformanceASSetB, "198.51.100.0/24", "203.0.113.0/24"); err != nil {
		return nil, err
	}
	var genBuf [4]byte
	binary.BigEndian.PutUint32(genBuf[:], 2)
	f.values[store.GenerationKey()] = genBuf[:]
	return f, nil
}

func (f *irrStoreFixture) seedSet(gen uint32, asSet string, cidrs ...string) error {
	v4 := make([]netip.Prefix, 0, len(cidrs))
	for _, cidr := range cidrs {
		v4 = append(v4, netip.MustParsePrefix(cidr))
	}
	dataset, err := store.NewDataset(store.DatasetInput{
		ASSet:       asSet,
		Server:      "irr.example.invalid",
		RefreshedAt: time.Unix(1_700_000_000, 0),
		CheckedAt:   time.Unix(1_700_000_600, 0),
		IPv4:        v4,
	})
	if err != nil {
		return err
	}
	val := make([]byte, dataset.EncodedLen())
	dataset.WriteTo(val, 0)
	digest := store.DatasetDigest(val)
	ptr := store.Pointer{
		Server:     dataset.Server(),
		Generation: gen,
		Digest:     hex.EncodeToString(digest[:]),
	}
	encoded, err := store.EncodePointer(ptr)
	if err != nil {
		return err
	}
	f.values[ptr.DatasetKey(asSet)] = val
	f.values[store.PointerKey(asSet)] = encoded
	return nil
}

func (f *irrStoreFixture) dispatchRPC(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	switch method {
	case rpc.MethodStateGet:
		var in rpc.StateInput
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, err
		}
		f.mu.RLock()
		data, ok := f.values[in.Key]
		f.mu.RUnlock()
		out := rpc.StateOutput{Status: rpc.StateAbsent}
		if ok {
			out = rpc.StateOutput{Status: rpc.StateOK, Data: data}
		}
		return json.Marshal(out)
	case rpc.MethodStatePut:
		var in rpc.StateInput
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, err
		}
		f.mu.Lock()
		f.values[in.Key] = slices.Clone(in.Data)
		f.mu.Unlock()
		return json.Marshal(rpc.StateOutput{Status: rpc.StateOK})
	default:
		return json.Marshal(struct{}{})
	}
}

type irrConformanceHarness struct {
	backendName string
	backend     *fakeConformanceIRRBackend
	store       *irrStoreFixture
	engineEnd   net.Conn
	pluginEnd   net.Conn
	mux         *rpc.MuxConn
	bridge      *rpc.DirectBridge
	done        chan int
	started     bool
	closeOnce   sync.Once
	closeErr    error
}

func newIRRConformanceHarness() (*irrConformanceHarness, error) {
	_ = firewall.RegisterTables(pluginName, nil)
	_ = firewall.CloseBackend()

	storeFixture, err := newIRRStoreFixture()
	if err != nil {
		return nil, fmt.Errorf("seed irr store fixture: %w", err)
	}
	b := &fakeConformanceIRRBackend{}
	var tb textbuf.Buffer
	backendName := tb.Str("conformance-irr-").Uint(irrConformanceSeq.Add(1)).String()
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
	h := &irrConformanceHarness{
		backendName: backendName,
		backend:     b,
		store:       storeFixture,
		engineEnd:   engineEnd,
		pluginEnd:   pluginEnd,
		mux:         rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:      rpc.NewDirectBridge(),
		done:        make(chan int, 1),
	}
	h.bridge.SetDispatchRPC(storeFixture.dispatchRPC)
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h, nil
}

func (h *irrConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runFirewallIRR(conn)
}

func (h *irrConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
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

func (h *irrConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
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
	before := h.backend.applyCount.Load()
	if err := h.expectOK(ctx, methodEngineReady); err != nil {
		return err
	}
	if err := h.waitBridgeReady(ctx); err != nil {
		return err
	}
	if _, err := h.bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	return h.waitForApply(ctx, before)
}

func (h *irrConformanceHarness) waitForApply(ctx context.Context, prev uint64) error {
	ticker := time.NewTicker(conformanceReadyPollInterval)
	defer ticker.Stop()
	for h.backend.applyCount.Load() == prev {
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for initial firewall-irr pass: %w", ctx.Err())
		case <-ticker.C:
		}
	}
	return nil
}

func (h *irrConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerifyOrApply(ctx, callbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	newRaw, err := json.Marshal(tree)
	if err != nil {
		return fmt.Errorf("marshal new firewall section: %w", err)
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
	completeInput := &rpc.ConfigCompleteInput{
		TransactionID: conformanceTxID,
		Accepted:      true,
		DeadlineMS:    time.Now().Add(conformancePipeTimeout).UnixMilli(),
	}
	if _, err := h.sendCallback(ctx, callbackConfigComplete, completeInput); err != nil {
		return fmt.Errorf("config-complete: %w", err)
	}
	return nil
}

func (h *irrConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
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

func (h *irrConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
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

func (h *irrConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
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

func (h *irrConformanceHarness) expectOK(ctx context.Context, want string) error {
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

func (h *irrConformanceHarness) waitBridgeReady(ctx context.Context) error {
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
func (h *irrConformanceHarness) Observe(_ context.Context) (any, error) {
	return h.backend.snapshot(), nil
}

// Close shuts down the plugin engine and unregisters the fake firewall backend.
func (h *irrConformanceHarness) Close() error {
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
		_ = firewall.RegisterTables(pluginName, nil)
		_ = firewall.CloseBackend()
		_ = firewall.UnregisterBackendForTest(h.backendName)
	})
	return h.closeErr
}

func encodeConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("marshal firewall irr config: %w", err)
	}
	return []rpc.ConfigSection{{Root: configRoot, Data: string(raw)}}, nil
}
