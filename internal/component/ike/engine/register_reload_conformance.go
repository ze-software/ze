// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- ike reload conformance fixture

package engine

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	conformanceRootPKI           = "pki"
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

var ikeConformanceSeq atomic.Uint64

func init() {
	err := registry.RegisterReloadConformance("ike", registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newIKEConformanceHarness()
		},
	})
	if err != nil {
		panic("BUG: ike: register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootVPN: map[string]any{
			ipsecName: map[string]any{
				"unmatched":            actionBypass,
				"application-override": "allow",
				"cookie-threshold":     "10",
				"policy": map[string]any{
					"pol-a": map[string]any{
						"action":      actionBypass,
						"order":       "100",
						"direction":   "out",
						spdSideLocal:  map[string]any{configLeafPrefix: "192.0.2.0/24"},
						spdSideRemote: map[string]any{configLeafPrefix: "198.51.100.0/24"},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootVPN: map[string]any{
			ipsecName: map[string]any{
				"unmatched":            actionDiscard,
				"application-override": "allow",
				"cookie-threshold":     "25",
				"policy": map[string]any{
					"pol-b": map[string]any{
						"action":      actionDiscard,
						"order":       "200",
						"direction":   "in",
						spdSideLocal:  map[string]any{configLeafPrefix: "203.0.113.0/24"},
						spdSideRemote: map[string]any{configLeafPrefix: "198.51.100.0/24"},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type ikeSPKey struct {
	src        string
	dst        string
	dir        dataplane.SADir
	upperProto uint8
	srcPort    dataplane.PortMatch
	dstPort    dataplane.PortMatch
	ifIndex    int
	ifID       uint32
}

func ikeKeyOf(p dataplane.SPParams) ikeSPKey {
	return ikeSPKey{
		src:        p.Src.String(),
		dst:        p.Dst.String(),
		dir:        p.Dir,
		upperProto: p.UpperProto,
		srcPort:    p.SrcPort,
		dstPort:    p.DstPort,
		ifIndex:    p.IfIndex,
		ifID:       p.IfID,
	}
}

type fakeConformanceIKEDP struct {
	mu       sync.RWMutex
	policies map[ikeSPKey]*dataplane.SPParams
	guard    dataplane.OverrideGuardStatus
}

func newFakeConformanceIKEDP() *fakeConformanceIKEDP {
	return &fakeConformanceIKEDP{
		policies: make(map[ikeSPKey]*dataplane.SPParams),
		guard:    dataplane.OverrideGuardDetached,
	}
}

func (*fakeConformanceIKEDP) RequiresForwardPolicy() bool   { return false }
func (*fakeConformanceIKEDP) RequiresPolicyInterface() bool { return false }
func (*fakeConformanceIKEDP) SetPolicyInterface(string) error {
	return nil
}
func (*fakeConformanceIKEDP) CatchAllSupported() error { return nil }
func (*fakeConformanceIKEDP) GathersForwardFragments() (bool, error) {
	return false, nil
}
func (*fakeConformanceIKEDP) SAOptionsSupported(dataplane.SAOptions) error {
	return nil
}
func (*fakeConformanceIKEDP) SACountersSupported() error { return nil }

func (d *fakeConformanceIKEDP) AttachOverrideGuard() error {
	d.mu.Lock()
	d.guard = dataplane.OverrideGuardAttached
	d.mu.Unlock()
	return nil
}

func (d *fakeConformanceIKEDP) DetachOverrideGuard() error {
	d.mu.Lock()
	d.guard = dataplane.OverrideGuardDetached
	d.mu.Unlock()
	return nil
}

func (d *fakeConformanceIKEDP) OverrideGuardState() (dataplane.OverrideGuardState, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return dataplane.OverrideGuardState{Status: d.guard}, nil
}

func (*fakeConformanceIKEDP) InstallSA(dataplane.SAParams) error { return nil }
func (*fakeConformanceIKEDP) RemoveSA(uint32, net.IP, uint8) error {
	return nil
}
func (*fakeConformanceIKEDP) ListSAs(uint32) ([]dataplane.SAInfo, error) {
	return nil, nil
}

func (d *fakeConformanceIKEDP) InstallPolicy(p dataplane.SPParams) error {
	params := p
	d.mu.Lock()
	d.policies[ikeKeyOf(p)] = &params
	d.mu.Unlock()
	return nil
}

func conformanceSameIPNet(a, b *net.IPNet) bool {
	if a == nil {
		return b == nil
	}
	if b == nil {
		return false
	}
	return a.IP.Equal(b.IP) && bytes.Equal(a.Mask, b.Mask)
}

func (d *fakeConformanceIKEDP) RemovePolicy(src, dst *net.IPNet, dir dataplane.SADir) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, p := range d.policies {
		if k.dir == dir {
			if conformanceSameIPNet(p.Src, src) {
				if conformanceSameIPNet(p.Dst, dst) {
					delete(d.policies, k)
				}
			}
		}
	}
	return nil
}

func (d *fakeConformanceIKEDP) RemovePolicyParams(p dataplane.SPParams) error {
	d.mu.Lock()
	delete(d.policies, ikeKeyOf(p))
	d.mu.Unlock()
	return nil
}

func (d *fakeConformanceIKEDP) ListPolicies() ([]dataplane.PolicyInfo, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]dataplane.PolicyInfo, 0, len(d.policies))
	for _, p := range d.policies {
		out = append(out, dataplane.PolicyInfo{
			Src:      p.Src,
			Dst:      p.Dst,
			Dir:      p.Dir,
			Priority: p.Priority,
			Action:   p.Action,
		})
	}
	return out, nil
}

func (d *fakeConformanceIKEDP) Close() error {
	d.mu.Lock()
	clear(d.policies)
	d.guard = dataplane.OverrideGuardDetached
	d.mu.Unlock()
	return nil
}

type ikePolicyObservation struct {
	Src      string
	Dst      string
	Dir      dataplane.SADir
	Priority int
	Action   dataplane.SPAction
}

type ikeStateObservation struct {
	CookieThreshold uint32
	Policies        []ikePolicyObservation
}

func (d *fakeConformanceIKEDP) snapshot(threshold uint32) ikeStateObservation {
	d.mu.RLock()
	defer d.mu.RUnlock()
	policies := make([]ikePolicyObservation, 0, len(d.policies))
	for _, p := range d.policies {
		policies = append(policies, ikePolicyObservation{
			Src:      p.Src.String(),
			Dst:      p.Dst.String(),
			Dir:      p.Dir,
			Priority: p.Priority,
			Action:   p.Action,
		})
	}
	slices.SortFunc(policies, func(a, b ikePolicyObservation) int {
		if c := cmp.Compare(a.Priority, b.Priority); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Dir, b.Dir); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Src, b.Src); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Dst, b.Dst); c != 0 {
			return c
		}
		return cmp.Compare(a.Action, b.Action)
	})
	return ikeStateObservation{
		CookieThreshold: threshold,
		Policies:        policies,
	}
}

type conformanceIKEBus struct{}

var _ ze.EventBus = conformanceIKEBus{}

func (conformanceIKEBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (conformanceIKEBus) Subscribe(_, _ string, _ func(any)) func() {
	return func() {}
}

type ikeConformanceHarness struct {
	dp              *fakeConformanceIKEDP
	engineEnd       net.Conn
	pluginEnd       net.Conn
	mux             *rpc.MuxConn
	bridge          *rpc.DirectBridge
	done            chan int
	started         bool
	origDataplaneFn func() string
	origLogger      *slog.Logger
	origBus         ze.EventBus
	origCookie      uint32
	closeOnce       sync.Once
	closeErr        error
}

func newIKEConformanceHarness() (*ikeConformanceHarness, error) {
	dp := newFakeConformanceIKEDP()
	var tb textbuf.Buffer
	backendName := tb.Str("conformance-ike-").Uint(ikeConformanceSeq.Add(1)).String()
	if err := dataplane.Register(backendName, func() (dataplane.Dataplane, error) {
		return dp, nil
	}); err != nil {
		return nil, fmt.Errorf("register ike dataplane: %w", err)
	}

	origDataplaneFn := ikeDataplaneFn
	origLogger := loggerPtr.Load()
	origBus := getEventBus()
	origCookie := CookieThreshold()

	ikeDataplaneFn = func() string { return backendName }
	setEventBus(conformanceIKEBus{})
	setCookieThreshold(0)

	engineEnd, pluginEnd := net.Pipe()
	h := &ikeConformanceHarness{
		dp:              dp,
		engineEnd:       engineEnd,
		pluginEnd:       pluginEnd,
		mux:             rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:          rpc.NewDirectBridge(),
		done:            make(chan int, 1),
		origDataplaneFn: origDataplaneFn,
		origLogger:      origLogger,
		origBus:         origBus,
		origCookie:      origCookie,
	}
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h, nil
}

func (h *ikeConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runEngine(conn)
}

func (h *ikeConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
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

func (h *ikeConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      ikePluginName,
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
	if _, err := h.bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	return nil
}

func (h *ikeConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerifyOrApply(ctx, callbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	newRaw, err := json.Marshal(tree)
	if err != nil {
		return fmt.Errorf("marshal new vpn section: %w", err)
	}
	diffSections := []rpc.ConfigDiffSection{
		{
			Root:    configRootVPN,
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

func (h *ikeConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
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

func (h *ikeConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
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

func (h *ikeConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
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

func (h *ikeConformanceHarness) expectOK(ctx context.Context, want string) error {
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

func (h *ikeConformanceHarness) waitBridgeReady(ctx context.Context) error {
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

// Observe captures the installed SPD policies and cookie threshold from the fake dataplane.
func (h *ikeConformanceHarness) Observe(_ context.Context) (any, error) {
	return h.dp.snapshot(CookieThreshold()), nil
}

// Close stops runEngine and restores IKE process-wide globals.
func (h *ikeConformanceHarness) Close() error {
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
		ikeDataplaneFn = h.origDataplaneFn
		loggerPtr.Store(h.origLogger)
		setEventBus(h.origBus)
		setCookieThreshold(h.origCookie)
	})
	return h.closeErr
}

func encodeConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("marshal vpn config: %w", err)
	}
	return []rpc.ConfigSection{
		{Root: configRootVPN, Data: string(raw)},
		{Root: conformanceRootPKI, Data: "{}"},
		{Root: policy.RootName, Data: "{}"},
	}, nil
}
