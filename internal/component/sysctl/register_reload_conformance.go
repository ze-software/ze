// Design: docs/architecture/core-design.md -- sysctl reload conformance fixture

package sysctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	conformanceKeySomaxconn  = "net.core.somaxconn"
	conformanceKeySyncookies = "net.ipv4.tcp_syncookies"
	conformanceKeyRmemMax    = "net.core.rmem_max"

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
	err := registry.RegisterReloadConformance("sysctl", registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newSysctlConformanceHarness(), nil
		},
	})
	if err != nil {
		panic("BUG: sysctl: register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRoot: map[string]any{
			"setting": map[string]any{
				conformanceKeySomaxconn:  map[string]any{leafSysctlValue: "1024"},
				conformanceKeySyncookies: map[string]any{leafSysctlValue: "1"},
			},
		},
	}
	treeB = map[string]any{
		configRoot: map[string]any{
			"setting": map[string]any{
				conformanceKeySomaxconn: map[string]any{leafSysctlValue: "4096"},
				conformanceKeyRmemMax:   map[string]any{leafSysctlValue: "1048576"},
			},
		},
	}
	return treeA, treeB
}

type fakeConformanceSysctlBackend struct {
	mu     sync.RWMutex
	values map[string]string
}

func newFakeConformanceSysctlBackend() *fakeConformanceSysctlBackend {
	return &fakeConformanceSysctlBackend{
		values: map[string]string{
			conformanceKeySomaxconn:  "128",
			conformanceKeySyncookies: "0",
			conformanceKeyRmemMax:    "212992",
		},
	}
}

func (b *fakeConformanceSysctlBackend) read(key string) (string, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	val, ok := b.values[key]
	if !ok {
		return "", fmt.Errorf("sysctl read %s: %w", key, fs.ErrNotExist)
	}
	return val, nil
}

func (b *fakeConformanceSysctlBackend) write(key, value string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.values[key]; !ok {
		return fmt.Errorf("sysctl write %s: %w", key, fs.ErrNotExist)
	}
	b.values[key] = value
	return nil
}

func (*fakeConformanceSysctlBackend) instances(string) ([]string, error) {
	return nil, nil
}

func (b *fakeConformanceSysctlBackend) snapshot() []sysctlKVObservation {
	keys := []string{conformanceKeyRmemMax, conformanceKeySomaxconn, conformanceKeySyncookies}
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]sysctlKVObservation, 0, len(keys))
	for _, key := range keys {
		out = append(out, sysctlKVObservation{
			Key:   key,
			Value: b.values[key],
		})
	}
	return out
}

type sysctlKVObservation struct {
	Key   string
	Value string
}

type sysctlConformanceHarness struct {
	engineEnd     net.Conn
	pluginEnd     net.Conn
	mux           *rpc.MuxConn
	bridge        *rpc.DirectBridge
	done          chan int
	started       bool
	fake          *fakeConformanceSysctlBackend
	origBackendFn func() backend
	origEventBus  ze.EventBus
	closeOnce     sync.Once
	closeErr      error
}

func newSysctlConformanceHarness() *sysctlConformanceHarness {
	fake := newFakeConformanceSysctlBackend()
	origBackendFn := newSysctlBackend
	origBus := getEventBusRef()
	newSysctlBackend = func() backend { return fake }
	setEventBusRef(nil)

	engineEnd, pluginEnd := net.Pipe()
	h := &sysctlConformanceHarness{
		engineEnd:     engineEnd,
		pluginEnd:     pluginEnd,
		mux:           rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:        rpc.NewDirectBridge(),
		done:          make(chan int, 1),
		fake:          fake,
		origBackendFn: origBackendFn,
		origEventBus:  origBus,
	}
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h
}

func (h *sysctlConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runSysctlPlugin(conn)
}

func (h *sysctlConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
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

func (h *sysctlConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      configRoot,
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

func (h *sysctlConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerifyOrApply(ctx, callbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	newRaw, err := json.Marshal(tree)
	if err != nil {
		return fmt.Errorf("marshal new sysctl section: %w", err)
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

func (h *sysctlConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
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

func (h *sysctlConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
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

func (h *sysctlConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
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

func (h *sysctlConformanceHarness) expectOK(ctx context.Context, want string) error {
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

func (h *sysctlConformanceHarness) waitBridgeReady(ctx context.Context) error {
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

// Observe reads actual applied values from the fake sysctl backend.
func (h *sysctlConformanceHarness) Observe(_ context.Context) (any, error) {
	return h.fake.snapshot(), nil
}

// Close stops the plugin engine and restores newSysctlBackend and the EventBus reference.
func (h *sysctlConformanceHarness) Close() error {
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
		newSysctlBackend = h.origBackendFn
		setEventBusRef(h.origEventBus)
	})
	return h.closeErr
}

func encodeConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("marshal sysctl config: %w", err)
	}
	return []rpc.ConfigSection{{Root: configRoot, Data: string(raw)}}, nil
}
