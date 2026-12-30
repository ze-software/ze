// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- bgp-role plugin registration
// Related: role.go -- RunRolePlugin

package role

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const roleConformanceExitWait = 5 * time.Second

func init() {
	if err := registry.RegisterReloadConformance(rolePluginName, registry.ReloadConformanceFixture{
		Trees:      roleConformanceTrees,
		NewHarness: newRoleConformanceHarness,
	}); err != nil {
		panic("BUG: bgp-role: reload conformance registration failed: " + err.Error())
	}
}

const (
	roleKeyImport        = "import"
	conformancePeerEdge  = "edge"
	conformanceKeyRemote = "remote"
)

func roleConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootBGP: map[string]any{
			"peer": map[string]any{
				conformancePeerEdge: map[string]any{
					"connection": map[string]any{
						conformanceKeyRemote: map[string]any{"ip": "192.0.2.2"},
					},
					"session": map[string]any{
						"asn": map[string]any{conformanceKeyRemote: "65002"},
					},
					"role": map[string]any{
						roleKeyImport: roleCustomer,
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootBGP: map[string]any{
			"peer": map[string]any{
				conformancePeerEdge: map[string]any{
					"connection": map[string]any{
						conformanceKeyRemote: map[string]any{"ip": "192.0.2.2"},
					},
					"session": map[string]any{
						"asn": map[string]any{conformanceKeyRemote: "65002"},
					},
					"role": map[string]any{
						roleKeyImport: roleProvider,
					},
				},
			},
		},
	}
	return treeA, treeB
}

type roleConformanceObservation struct {
	AcceptsProvider bool
	AcceptsCustomer bool
}

type roleConformanceHarness struct {
	mu        sync.Mutex
	started   bool
	closed    bool
	mux       *rpc.MuxConn
	bridge    *rpc.DirectBridge
	engineEnd net.Conn
	pluginEnd net.Conn
	exited    chan int
	txSeq     int
}

func newRoleConformanceHarness() (registry.ReloadConformanceHarness, error) {
	return &roleConformanceHarness{}, nil
}

func (h *roleConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("bgp-role conformance harness is closed")
	}
	if !h.started {
		return h.startLocked(ctx, tree)
	}
	return h.reloadLocked(ctx, tree)
}

func (h *roleConformanceHarness) Observe(ctx context.Context) (any, error) {
	h.mu.Lock()
	started := h.started
	h.mu.Unlock()
	if !started {
		return nil, errors.New("bgp-role conformance harness has not been started")
	}

	// Probe the running plugin's installed OPEN policy provisionally so no
	// learned role or doctor state is mutated.
	acceptsProvider, err := h.probeOpenRole(ctx, 0)
	if err != nil {
		return nil, err
	}
	acceptsCustomer, err := h.probeOpenRole(ctx, 3)
	if err != nil {
		return nil, err
	}
	return roleConformanceObservation{
		AcceptsProvider: acceptsProvider,
		AcceptsCustomer: acceptsCustomer,
	}, nil
}

func (h *roleConformanceHarness) probeOpenRole(ctx context.Context, roleCode uint8) (bool, error) {
	input := &rpc.ValidateOpenInput{
		Peer:        "edge",
		Provisional: true,
		Generation:  1,
		Remote: rpc.ValidateOpenMessage{
			ASN: 65002,
			Capabilities: []rpc.ValidateOpenCapability{{
				Code: roleCapCode,
				Hex:  hex.EncodeToString([]byte{roleCode}),
			}},
		},
	}
	raw, err := h.callBridge(ctx, "ze-plugin-callback:validate-open", input)
	if err != nil {
		return false, fmt.Errorf("bgp-role conformance: validate-open: %w", err)
	}
	var out rpc.ValidateOpenOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return false, fmt.Errorf("bgp-role conformance: decode validate-open: %w", err)
	}
	return out.Accept, nil
}

func (h *roleConformanceHarness) Close() error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	started := h.started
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
		case <-time.After(roleConformanceExitWait):
			exitErr = errors.New("bgp-role conformance harness: plugin did not exit after connection close")
		}
	}
	if bridge != nil {
		bridge.StopDispatch()
		bridge.WaitDispatch()
	}
	return exitErr
}

func (h *roleConformanceHarness) runPluginWorker(conn net.Conn) {
	h.exited <- RunRolePlugin(conn)
}

func (h *roleConformanceHarness) startLocked(ctx context.Context, tree map[string]any) error {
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
			return nil, fmt.Errorf("bgp-role conformance: unexpected engine RPC %q", method)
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
	sections, err := roleConformanceSections(tree)
	if err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("bgp-role conformance: configure: %w", err)
	}
	if err := h.expectAndAnswer(ctx, mux, "ze-plugin-engine:declare-capabilities", nil); err != nil {
		return err
	}
	if _, err := mux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{Commands: []rpc.RegistryCommand{}}); err != nil {
		return fmt.Errorf("bgp-role conformance: share-registry: %w", err)
	}
	if err := h.expectAndAnswer(ctx, mux, "ze-plugin-engine:ready", nil); err != nil {
		return err
	}
	if _, err := bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("bgp-role conformance: runtime-ready: %w", err)
	}
	return nil
}

func (h *roleConformanceHarness) reloadLocked(ctx context.Context, tree map[string]any) error {
	sections, err := roleConformanceSections(tree)
	if err != nil {
		return err
	}
	verifyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-verify", &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("bgp-role conformance: config-verify: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(verifyRaw, &verifyOut); err != nil {
		return fmt.Errorf("bgp-role conformance: decode config-verify: %w", err)
	}
	if verifyOut.Error != "" {
		return errors.New(verifyOut.Error)
	}

	data, err := roleConformanceSectionData(tree)
	if err != nil {
		return err
	}
	h.txSeq++
	var tb textbuf.Buffer
	txID := tb.Str("role-conf-").Int(int64(h.txSeq)).String()

	applyRaw, err := h.callBridge(ctx, "ze-plugin-callback:config-apply", &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootBGP, Changed: data}},
	})
	if err != nil {
		return fmt.Errorf("bgp-role conformance: config-apply: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRaw, &applyOut); err != nil {
		return fmt.Errorf("bgp-role conformance: decode config-apply: %w", err)
	}
	if applyOut.Error != "" {
		return errors.New(applyOut.Error)
	}

	if _, err := h.callBridge(ctx, "ze-plugin-callback:config-committed", map[string]string{"transaction-id": txID}); err != nil {
		return fmt.Errorf("bgp-role conformance: config-committed: %w", err)
	}
	return nil
}

func (h *roleConformanceHarness) callBridge(ctx context.Context, method string, params any) (json.RawMessage, error) {
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return h.bridge.SendCallback(ctx, method, body)
}

func (h *roleConformanceHarness) expectAndAnswer(ctx context.Context, mux *rpc.MuxConn, want string, result any) error {
	select {
	case req, ok := <-mux.Requests():
		if !ok {
			return fmt.Errorf("bgp-role conformance: closed before %s", want)
		}
		if req.Method != want {
			return fmt.Errorf("bgp-role conformance: got %s, want %s", req.Method, want)
		}
		if result == nil {
			return mux.SendOK(ctx, req.ID)
		}
		return mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("bgp-role conformance: waiting for %s: %w", want, ctx.Err())
	}
}

func roleConformanceSectionData(tree map[string]any) (string, error) {
	rawBGP, ok := tree[configRootBGP]
	if !ok {
		return "", fmt.Errorf("bgp-role conformance: missing %q root", configRootBGP)
	}
	data, err := json.Marshal(map[string]any{configRootBGP: rawBGP})
	if err != nil {
		return "", fmt.Errorf("bgp-role conformance: marshal bgp section: %w", err)
	}
	return string(data), nil
}

func roleConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	data, err := roleConformanceSectionData(tree)
	if err != nil {
		return nil, err
	}
	return []rpc.ConfigSection{{Root: configRootBGP, Data: data}}, nil
}
