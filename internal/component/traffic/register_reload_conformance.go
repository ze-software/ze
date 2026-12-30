// Design: docs/architecture/traffic/README.md -- traffic reload conformance fixture

package traffic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	conformanceBackendName       = "conformance-fake"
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

func init() {
	err := registry.RegisterReloadConformance("traffic", registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newTrafficConformanceHarness()
		},
	})
	if err != nil {
		panic("BUG: traffic: register reload conformance: " + err.Error())
	}
}

const trafficKeyType = "type"

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		trafficReportSource: map[string]any{
			trafficKeyControl: map[string]any{
				trafficKeyBackend: conformanceBackendName,
				trafficKeyInterface: map[string]any{
					"eth0": map[string]any{
						trafficKeyQdisc: map[string]any{
							trafficKeyType: qdiscTypeTBF,
							trafficKeyRate: "10mbit",
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		trafficReportSource: map[string]any{
			trafficKeyControl: map[string]any{
				trafficKeyBackend: conformanceBackendName,
				trafficKeyInterface: map[string]any{
					"eth0": map[string]any{
						trafficKeyQdisc: map[string]any{
							trafficKeyType: qdiscTypeTBF,
							trafficKeyRate: "25mbit",
						},
					},
					"eth1": map[string]any{
						trafficKeyQdisc: map[string]any{
							trafficKeyType: qdiscTypeTBF,
							trafficKeyRate: "5mbit",
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type fakeConformanceTrafficBackend struct {
	mu      sync.RWMutex
	applied map[string]InterfaceQoS
	closed  bool
}

func newFakeConformanceTrafficBackend() *fakeConformanceTrafficBackend {
	return &fakeConformanceTrafficBackend{
		applied: make(map[string]InterfaceQoS),
	}
}

func (b *fakeConformanceTrafficBackend) Apply(_ context.Context, desired map[string]InterfaceQoS) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = false
	next := make(map[string]InterfaceQoS, len(desired))
	maps.Copy(next, desired)
	b.applied = next
	return nil
}

func (b *fakeConformanceTrafficBackend) ListQdiscs(ifaceName string) (InterfaceQoS, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	qos, ok := b.applied[ifaceName]
	if !ok {
		return InterfaceQoS{}, fmt.Errorf("no qdisc on %s", ifaceName)
	}
	return qos, nil
}

func (b *fakeConformanceTrafficBackend) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	b.applied = make(map[string]InterfaceQoS)
	return nil
}

func (b *fakeConformanceTrafficBackend) snapshot() []trafficIfaceObservation {
	b.mu.RLock()
	defer b.mu.RUnlock()
	names := slices.Sorted(maps.Keys(b.applied))
	out := make([]trafficIfaceObservation, 0, len(names))
	for _, name := range names {
		qos := b.applied[name]
		out = append(out, trafficIfaceObservation{
			Interface: name,
			QdiscType: qos.Qdisc.Type.String(),
			RateBps:   qos.Qdisc.RateBps,
			Policer:   qos.Ingress.RateBps,
		})
	}
	return out
}

type trafficIfaceObservation struct {
	Interface string
	QdiscType string
	RateBps   uint64
	Policer   uint64
}

type trafficConformanceHarness struct {
	engineEnd       net.Conn
	pluginEnd       net.Conn
	mux             *rpc.MuxConn
	bridge          *rpc.DirectBridge
	done            chan int
	started         bool
	fake            *fakeConformanceTrafficBackend
	restoreBackends func()
	closeOnce       sync.Once
	closeErr        error
}

func newTrafficConformanceHarness() (*trafficConformanceHarness, error) {
	restoreBackends := ResetBackendsForTest()
	fake := newFakeConformanceTrafficBackend()
	if err := RegisterBackend(conformanceBackendName, func() (Backend, error) {
		return fake, nil
	}); err != nil {
		restoreBackends()
		return nil, fmt.Errorf("register conformance backend: %w", err)
	}

	engineEnd, pluginEnd := net.Pipe()
	h := &trafficConformanceHarness{
		engineEnd:       engineEnd,
		pluginEnd:       pluginEnd,
		mux:             rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:          rpc.NewDirectBridge(),
		done:            make(chan int, 1),
		fake:            fake,
		restoreBackends: restoreBackends,
	}
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h, nil
}

func (h *trafficConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runEngine(conn)
}

func (h *trafficConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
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

func (h *trafficConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      "traffic",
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

func (h *trafficConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerifyOrApply(ctx, callbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	newRaw, err := json.Marshal(tree)
	if err != nil {
		return fmt.Errorf("marshal new traffic section: %w", err)
	}
	diffSections := []rpc.ConfigDiffSection{
		{
			Root:    configRootTraffic,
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

func (h *trafficConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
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

func (h *trafficConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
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

func (h *trafficConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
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

func (h *trafficConformanceHarness) expectOK(ctx context.Context, want string) error {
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

func (h *trafficConformanceHarness) waitBridgeReady(ctx context.Context) error {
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

// Observe returns the sorted QoS state held by the fake traffic backend.
func (h *trafficConformanceHarness) Observe(_ context.Context) (any, error) {
	return h.fake.snapshot(), nil
}

// Close shuts down the plugin engine and restores registered traffic backends.
func (h *trafficConformanceHarness) Close() error {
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
		if h.restoreBackends != nil {
			h.restoreBackends()
		}
	})
	return h.closeErr
}

func encodeConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("marshal traffic config: %w", err)
	}
	return []rpc.ConfigSection{{Root: configRootTraffic, Data: string(raw)}}, nil
}
