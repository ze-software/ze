// Design: docs/architecture/l2tp/subscriber-session-model.md -- l2tp-pool reload conformance fixture

package l2tppool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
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

const (
	poolLeafStart = "start"
	poolLeafEnd   = "end"
)

func init() {
	err := registry.RegisterReloadConformance(Name, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newPoolConformanceHarness(), nil
		},
	})
	if err != nil {
		panic("BUG: " + Name + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootL2TP: map[string]any{
			"pool": map[string]any{
				"ipv4": map[string]any{
					showFieldGateway:    "10.10.0.1",
					poolLeafStart:       "10.10.0.10",
					poolLeafEnd:         "10.10.0.20",
					showFieldDNSPrimary: "192.0.2.53",
				},
			},
		},
	}
	treeB = map[string]any{
		configRootL2TP: map[string]any{
			"pool": map[string]any{
				"ipv4": map[string]any{
					showFieldGateway:    "10.20.0.1",
					poolLeafStart:       "10.20.0.100",
					poolLeafEnd:         "10.20.0.120",
					showFieldDNSPrimary: "198.51.100.53",
					"dns-secondary":     "198.51.100.54",
				},
				"ipv6-pd": map[string]any{
					"block":             "2001:db8:100::/48",
					"delegation-length": 56,
				},
			},
		},
	}
	return treeA, treeB
}

type poolNamedIPv4Observation struct {
	Name string
	Pool poolIPv4ShowResult
}

type poolNamedIPv6Observation struct {
	Name string
	Pool poolV6ShowResult
}

type poolStateObservation struct {
	Configured bool
	DefaultV4  poolIPv4ShowResult
	DefaultV6  *poolV6ShowResult
	NamedV4    []poolNamedIPv4Observation
	NamedV6    []poolNamedIPv6Observation
}

type poolConformanceHarness struct {
	engineEnd net.Conn
	pluginEnd net.Conn
	mux       *rpc.MuxConn
	bridge    *rpc.DirectBridge
	done      chan int
	started   bool
	closeOnce sync.Once
	closeErr  error
}

func newPoolConformanceHarness() *poolConformanceHarness {
	_ = poolInstance.installPoolConfiguration(poolConfiguration{})
	poolInstance.withdraw()

	engineEnd, pluginEnd := net.Pipe()
	h := &poolConformanceHarness{
		engineEnd: engineEnd,
		pluginEnd: pluginEnd,
		mux:       rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:    rpc.NewDirectBridge(),
		done:      make(chan int, 1),
	}
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h
}

func (h *poolConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runPlugin(conn)
}

func (h *poolConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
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

func (h *poolConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      Name,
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

func (h *poolConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerifyOrApply(ctx, callbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	newRaw, err := json.Marshal(tree)
	if err != nil {
		return fmt.Errorf("marshal new l2tp section: %w", err)
	}
	diffSections := []rpc.ConfigDiffSection{
		{
			Root:    configRootL2TP,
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

func (h *poolConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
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

func (h *poolConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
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

func (h *poolConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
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

func (h *poolConformanceHarness) expectOK(ctx context.Context, want string) error {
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

func (h *poolConformanceHarness) waitBridgeReady(ctx context.Context) error {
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

// Observe captures live installed pool bitmaps and DNS selections from poolInstance.
func (h *poolConformanceHarness) Observe(_ context.Context) (any, error) {
	snapshot, configured := poolInstance.showPoolSnapshot()
	obs := poolStateObservation{
		Configured: configured,
		DefaultV4:  snapshot.poolIPv4ShowResult,
		DefaultV6:  snapshot.IPv6PD,
	}
	if len(snapshot.NamedPools) > 0 {
		names := make([]string, 0, len(snapshot.NamedPools))
		for name := range snapshot.NamedPools {
			names = append(names, name)
		}
		slices.Sort(names)
		obs.NamedV4 = make([]poolNamedIPv4Observation, 0, len(names))
		for _, name := range names {
			obs.NamedV4 = append(obs.NamedV4, poolNamedIPv4Observation{
				Name: name,
				Pool: snapshot.NamedPools[name],
			})
		}
	}
	if len(snapshot.NamedIPv6Pools) > 0 {
		names := make([]string, 0, len(snapshot.NamedIPv6Pools))
		for name := range snapshot.NamedIPv6Pools {
			names = append(names, name)
		}
		slices.Sort(names)
		obs.NamedV6 = make([]poolNamedIPv6Observation, 0, len(names))
		for _, name := range names {
			obs.NamedV6 = append(obs.NamedV6, poolNamedIPv6Observation{
				Name: name,
				Pool: snapshot.NamedIPv6Pools[name],
			})
		}
	}
	return obs, nil
}

// Close tears down the RPC transport, waits for runPlugin to exit, and clears poolInstance.
func (h *poolConformanceHarness) Close() error {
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
		_ = poolInstance.installPoolConfiguration(poolConfiguration{})
		poolInstance.withdraw()
	})
	return h.closeErr
}

func encodeConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	raw, err := json.Marshal(tree)
	if err != nil {
		return nil, fmt.Errorf("marshal l2tp config: %w", err)
	}
	return []rpc.ConfigSection{{Root: configRootL2TP, Data: string(raw)}}, nil
}
