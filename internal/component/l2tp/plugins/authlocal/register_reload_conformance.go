// Design: docs/architecture/l2tp/subscriber-session-model.md -- l2tp-auth-local reload conformance fixture

package l2tpauthlocal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	conformanceUserAlice = "alice"
	conformanceUserBob   = "bob"
	conformanceUserCarol = "carol"

	conformancePassAliceA = "conformance-secret-a" //nolint:gosec // test fixture credential
	conformancePassAliceB = "conformance-secret-b" //nolint:gosec // test fixture credential
	conformancePassBobA   = "conformance-bob-a"    //nolint:gosec // test fixture credential
	conformancePassCarolB = "conformance-carol-b"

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

const conformancePassKey = "password"

func init() {
	err := registry.RegisterReloadConformance(Name, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newAuthLocalConformanceHarness(), nil
		},
	})
	if err != nil {
		panic("BUG: " + Name + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootL2TP: map[string]any{
			"auth": map[string]any{
				"local": map[string]any{
					"user": map[string]any{
						conformanceUserAlice: map[string]any{conformancePassKey: conformancePassAliceA},
						conformanceUserBob:   map[string]any{conformancePassKey: conformancePassBobA},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootL2TP: map[string]any{
			"auth": map[string]any{
				"local": map[string]any{
					"user": map[string]any{
						conformanceUserAlice: map[string]any{conformancePassKey: conformancePassAliceB},
						conformanceUserCarol: map[string]any{conformancePassKey: conformancePassCarolB},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type authProbeObservation struct {
	Username string
	Password string
	Accept   bool
}

type authLocalConformanceHarness struct {
	engineEnd net.Conn
	pluginEnd net.Conn
	mux       *rpc.MuxConn
	bridge    *rpc.DirectBridge
	done      chan int
	started   bool
	closeOnce sync.Once
	closeErr  error
}

func newAuthLocalConformanceHarness() *authLocalConformanceHarness {
	authInstance.setUsers(make(map[string]userEntry))
	engineEnd, pluginEnd := net.Pipe()
	h := &authLocalConformanceHarness{
		engineEnd: engineEnd,
		pluginEnd: pluginEnd,
		mux:       rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:    rpc.NewDirectBridge(),
		done:      make(chan int, 1),
	}
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h
}

func (h *authLocalConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runPlugin(conn)
}

func (h *authLocalConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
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

func (h *authLocalConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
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

func (h *authLocalConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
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

func (h *authLocalConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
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

func (h *authLocalConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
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

func (h *authLocalConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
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

func (h *authLocalConformanceHarness) expectOK(ctx context.Context, want string) error {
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

func (h *authLocalConformanceHarness) waitBridgeReady(ctx context.Context) error {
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

// Observe evaluates real PAP authentication requests through authInstance.handle.
func (h *authLocalConformanceHarness) Observe(_ context.Context) (any, error) {
	probes := []struct {
		user string
		pass string
	}{
		{user: conformanceUserAlice, pass: conformancePassAliceA},
		{user: conformanceUserAlice, pass: conformancePassAliceB},
		{user: conformanceUserBob, pass: conformancePassBobA},
		{user: conformanceUserCarol, pass: conformancePassCarolB},
	}
	out := make([]authProbeObservation, 0, len(probes))
	for _, probe := range probes {
		res := authInstance.handle(ppp.EventAuthRequest{
			TunnelID:  1,
			SessionID: 1,
			Method:    ppp.AuthMethodPAP,
			Username:  probe.user,
			Response:  []byte(probe.pass),
		}, nil)
		out = append(out, authProbeObservation{
			Username: probe.user,
			Password: probe.pass,
			Accept:   res.Accept,
		})
	}
	return out, nil
}

// Close tears down the RPC transport, waits for runPlugin to exit, and clears authInstance.
func (h *authLocalConformanceHarness) Close() error {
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
		authInstance.setUsers(make(map[string]userEntry))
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
