// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- bgp-gr plugin registration
// Related: gr.go -- runGRPlugin

package gr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const grConformanceExitWait = 5 * time.Second

func init() {
	if err := registry.RegisterReloadConformance(grPluginName, registry.ReloadConformanceFixture{
		Trees:      grConformanceTrees,
		NewHarness: newGRConformanceHarness,
	}); err != nil {
		panic("BUG: bgp-gr: reload conformance registration failed: " + err.Error())
	}
}

func grConformanceTrees() (treeA, treeB map[string]any) {
	const (
		localIP   = "127.0.0.1"
		asNum     = "65000"
		capKey    = "capability"
		grKey     = "graceful-restart"
		shortKey  = "short-lived"
		rtKey     = "restart-time"
		peerNode  = "peer"
		connNode  = "connection"
		sessNode  = "session"
		asnNode   = "asn"
		localKey  = "local"
		remoteKey = "remote"
		ipKey     = "ip"
	)
	treeA = map[string]any{
		configRootBGP: map[string]any{
			sessNode: map[string]any{
				asnNode: map[string]any{localKey: asNum},
			},
			peerNode: map[string]any{
				"edge1": map[string]any{
					connNode: map[string]any{
						localKey:  map[string]any{ipKey: localIP},
						remoteKey: map[string]any{ipKey: "192.0.2.1"},
					},
					sessNode: map[string]any{
						asnNode: map[string]any{remoteKey: asNum},
						capKey: map[string]any{
							grKey: map[string]any{
								shortKey: map[string]any{rtKey: "120"},
							},
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootBGP: map[string]any{
			sessNode: map[string]any{
				asnNode: map[string]any{localKey: asNum},
			},
			peerNode: map[string]any{
				"edge2": map[string]any{
					connNode: map[string]any{
						localKey:  map[string]any{ipKey: localIP},
						remoteKey: map[string]any{ipKey: "192.0.2.2"},
					},
					sessNode: map[string]any{
						asnNode: map[string]any{remoteKey: asNum},
						capKey: map[string]any{
							grKey: map[string]any{
								shortKey: map[string]any{rtKey: "240"},
							},
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type grConformanceHarness struct {
	mu           sync.Mutex
	started      bool
	closed       bool
	prevState    *egressFilterState
	declaredCaps []rpc.CapabilityDecl
	mux          *rpc.MuxConn
	bridge       *rpc.DirectBridge
	engineEnd    net.Conn
	pluginEnd    net.Conn
	exited       chan int
	txSeq        int
}

func newGRConformanceHarness() (registry.ReloadConformanceHarness, error) {
	return &grConformanceHarness{}, nil
}

func (h *grConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("bgp-gr conformance harness is closed")
	}
	if h.started {
		return h.reloadLocked(ctx, tree)
	}
	return h.startLocked(ctx, tree)
}

func (h *grConformanceHarness) Observe(_ context.Context) (any, error) {
	if egressState.Load() == nil {
		return nil, errors.New("bgp-gr conformance harness: egress state is not installed")
	}
	h.mu.Lock()
	caps := slices.Clone(h.declaredCaps)
	h.mu.Unlock()
	if len(caps) == 0 {
		return nil, errors.New("bgp-gr conformance harness: no capabilities declared")
	}
	observed := make([]string, 0, len(caps))
	for i := range caps {
		c := &caps[i]
		peers := slices.Clone(c.Peers)
		slices.Sort(peers)
		var tb textbuf.Buffer
		tb.Str(c.NetworkInstance).Byte('|').Int(int64(c.Code)).Byte('|').Str(string(c.Encoding)).Byte('|').Str(c.Payload).Byte('|').Str(strings.Join(peers, ","))
		observed = append(observed, tb.String())
	}
	slices.Sort(observed)
	return observed, nil
}

func (h *grConformanceHarness) Close() error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	started := h.started
	prevState := h.prevState
	bridge := h.bridge
	mux := h.mux
	engineEnd := h.engineEnd
	pluginEnd := h.pluginEnd
	exited := h.exited
	h.mu.Unlock()

	if !started {
		return nil
	}

	if bridge != nil {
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

	var exitErr error
	if exited != nil {
		select {
		case <-exited:
		case <-time.After(grConformanceExitWait):
			exitErr = errors.New("bgp-gr conformance harness: plugin did not exit after connection close")
		}
	}
	if bridge != nil {
		bridge.StopDispatch()
		bridge.WaitDispatch()
	}
	setEgressState(prevState)
	return exitErr
}

func (h *grConformanceHarness) runPluginWorker(conn net.Conn) {
	h.exited <- runGRPlugin(conn)
}

func (h *grConformanceHarness) startLocked(ctx context.Context, tree map[string]any) error {
	prevState := egressState.Load()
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
			return nil, fmt.Errorf("bgp-gr conformance: unexpected engine RPC %q", method)
		}
	})
	bridged := rpc.NewBridgedConn(pluginEnd, bridge)
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	exited := make(chan int, 1)

	h.started = true
	h.prevState = prevState
	h.mux = mux
	h.bridge = bridge
	h.engineEnd = engineEnd
	h.pluginEnd = pluginEnd
	h.exited = exited

	go h.runPluginWorker(bridged)

	if err := h.expectAndAnswer(ctx, mux, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return err
	}
	sections, err := grConformanceSections(tree)
	if err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("bgp-gr conformance: configure: %w", err)
	}
	if err := h.expectAndAnswerCaps(ctx, mux); err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{Commands: []rpc.RegistryCommand{}}); err != nil {
		return fmt.Errorf("bgp-gr conformance: share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, mux, "ze-plugin-engine:ready", nil); err != nil {
		return err
	}
	if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("bgp-gr conformance: runtime-ready: %w", err)
	}
	return nil
}

func (h *grConformanceHarness) reloadLocked(ctx context.Context, tree map[string]any) error {
	sections, err := grConformanceSections(tree)
	if err != nil {
		return err
	}
	verifyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-verify", &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("bgp-gr conformance: config-verify: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(verifyRaw, &verifyOut); err != nil {
		return fmt.Errorf("bgp-gr conformance: decode config-verify: %w", err)
	}
	if verifyOut.Error != "" {
		return errors.New(verifyOut.Error)
	}

	data, err := grConformanceSectionData(tree)
	if err != nil {
		return err
	}
	h.txSeq++
	var tb textbuf.Buffer
	txID := tb.Str("gr-conf-").Int(int64(h.txSeq)).String()

	applyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-apply", &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootBGP, Changed: data}},
	})
	if err != nil {
		return fmt.Errorf("bgp-gr conformance: config-apply: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRaw, &applyOut); err != nil {
		return fmt.Errorf("bgp-gr conformance: decode config-apply: %w", err)
	}
	if applyOut.Error != "" {
		return errors.New(applyOut.Error)
	}

	if _, err := h.callBridge(ctx, "ze-plugin-callback:config-committed", map[string]string{"transaction-id": txID}); err != nil {
		return fmt.Errorf("bgp-gr conformance: config-committed: %w", err)
	}
	if verifyOut.Capabilities != nil {
		h.declaredCaps = slices.Clone(verifyOut.Capabilities.Capabilities)
	}
	return nil
}

func (h *grConformanceHarness) expectAndAnswerCaps(ctx context.Context, mux *rpc.MuxConn) error {
	select {
	case req, ok := <-mux.Requests():
		if !ok {
			return errors.New("bgp-gr conformance: closed before ze-plugin-engine:declare-capabilities")
		}
		if req.Method != "ze-plugin-engine:declare-capabilities" {
			return fmt.Errorf("bgp-gr conformance: got %s, want ze-plugin-engine:declare-capabilities", req.Method)
		}
		var decl rpc.DeclareCapabilitiesInput
		if err := json.Unmarshal(req.Params, &decl); err != nil {
			return fmt.Errorf("bgp-gr conformance: decode declare-capabilities: %w", err)
		}
		h.declaredCaps = slices.Clone(decl.Capabilities)
		return mux.SendOK(ctx, req.ID)
	case <-ctx.Done():
		return fmt.Errorf("bgp-gr conformance: waiting for ze-plugin-engine:declare-capabilities: %w", ctx.Err())
	}
}

func (h *grConformanceHarness) callBridge(ctx context.Context, method string, params any) (json.RawMessage, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return h.bridge.SendCallback(ctx, method, body)
}

func (h *grConformanceHarness) expectAndAnswer(ctx context.Context, mux *rpc.MuxConn, want string, result any) error {
	select {
	case req, ok := <-mux.Requests():
		if !ok {
			return fmt.Errorf("bgp-gr conformance: closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("bgp-gr conformance: got %s, want %s", req.Method, want)
		}
		if result == nil {
			return mux.SendOK(ctx, req.ID)
		}
		return mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("bgp-gr conformance: waiting for %s: %w", want, ctx.Err())
	}
}

func grConformanceSectionData(tree map[string]any) (string, error) {
	rawBGP, ok := tree[configRootBGP]
	if !ok {
		return "", fmt.Errorf("bgp-gr conformance: missing %q root", configRootBGP)
	}
	data, err := json.Marshal(map[string]any{configRootBGP: rawBGP})
	if err != nil {
		return "", fmt.Errorf("bgp-gr conformance: marshal bgp section: %w", err)
	}
	return string(data), nil
}

func grConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	data, err := grConformanceSectionData(tree)
	if err != nil {
		return nil, err
	}
	return []rpc.ConfigSection{{Root: configRootBGP, Data: data}}, nil
}
