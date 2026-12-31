// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- plugin registration

package adj_rib_in

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	conformanceAdjRIBInVerify    = "ze-plugin-callback:config-verify"
	conformanceAdjRIBInApply     = "ze-plugin-callback:config-apply"
	conformanceAdjRIBInCommitted = "ze-plugin-callback:config-committed"
	conformanceAdjRIBInExecute   = "ze-plugin-callback:execute-command"
	conformanceAdjRIBInBye       = "ze-plugin-callback:bye"
)

func init() {
	if err := registry.RegisterReloadConformance(adjRIBInPluginName, registry.ReloadConformanceFixture{
		Trees:      adjRIBInConformanceTrees,
		NewHarness: newAdjRIBInConformanceHarness,
	}); err != nil {
		panic("BUG: " + adjRIBInPluginName + ": reload conformance registration failed: " + err.Error())
	}
}

type conformanceAdjRIBInBus struct{}

func (conformanceAdjRIBInBus) Emit(_, _ string, _ any) (int, error) {
	return 0, nil
}

func (conformanceAdjRIBInBus) Subscribe(_, _ string, _ func(any)) func() {
	return func() {}
}

type adjRIBInObservedEntry struct {
	Peer   string
	Family string
	Status string
}

type adjRIBInConformanceHarness struct {
	roots      []string
	prevTree   map[string]any
	prevBus    ze.EventBus
	bridge     *rpc.DirectBridge
	engineConn net.Conn
	pluginConn net.Conn
	engineMux  *rpc.MuxConn
	done       chan int
	closeOnce  sync.Once
	txSeq      int64
}

func adjRIBInConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"bgp": map[string]any{
			prePolicyConfigKey: map[string]any{
				"maximum-paths":      "100",
				"maximum-wire-bytes": "1048576",
				"peer": map[string]any{
					"peer-a": map[string]any{
						"family": []string{"ipv4/unicast"},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		"bgp": map[string]any{
			prePolicyConfigKey: map[string]any{
				"maximum-paths":      "200",
				"maximum-wire-bytes": "2097152",
				"peer": map[string]any{
					"peer-b": map[string]any{
						"family": []string{"ipv6/unicast"},
					},
				},
			},
		},
	}
	return treeA, treeB
}

func newAdjRIBInConformanceHarness() (registry.ReloadConformanceHarness, error) {
	_, warmCancel := sdk.SignalContext()
	warmCancel()

	prevBus := registry.GetEventBus()
	registry.SetEventBus(conformanceAdjRIBInBus{})

	engineConn, pluginConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, method string, _ json.RawMessage) (json.RawMessage, error) {
		if method == rpc.MethodStateGet {
			return json.Marshal(rpc.StateOutput{Status: rpc.StateAbsent})
		}
		return json.RawMessage("{}"), nil
	})
	bridgedConn := rpc.NewBridgedConn(pluginConn, bridge)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))

	h := &adjRIBInConformanceHarness{
		roots:      registry.ConfigSectionRootsOf(adjRIBInPluginName),
		prevBus:    prevBus,
		bridge:     bridge,
		engineConn: engineConn,
		pluginConn: pluginConn,
		engineMux:  engineMux,
		done:       make(chan int, 1),
	}

	go h.runEngineLoop(bridgedConn)

	ctx := context.Background()
	if err := h.startupHandshake(ctx); err != nil {
		_ = h.Close() //nolint:errcheck // best-effort cleanup on startup failure
		return nil, err
	}
	return h, nil
}

func (h *adjRIBInConformanceHarness) runEngineLoop(conn net.Conn) {
	h.done <- runAdjRIBInPlugin(conn)
}

func (h *adjRIBInConformanceHarness) startupHandshake(ctx context.Context) error {
	req, err := h.readRequest(ctx, rpc.MethodDeclareRegistration)
	if err != nil {
		return err
	}
	if err := h.engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("adj-rib-in conformance: send stage 1 result: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{}); err != nil {
		return fmt.Errorf("adj-rib-in conformance: stage 2 configure: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:declare-capabilities")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("adj-rib-in conformance: send stage 3 ok: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("adj-rib-in conformance: stage 4 share-registry: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:ready")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("adj-rib-in conformance: send stage 5 ok: %w", err)
	}
	return nil
}

func (h *adjRIBInConformanceHarness) readRequest(ctx context.Context, expected string) (*rpc.Request, error) {
	select {
	case req, ok := <-h.engineMux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		if req.Method != expected {
			return nil, fmt.Errorf("adj-rib-in conformance: expected %q, got %q", expected, req.Method)
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.engineMux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// Apply verifies, applies, and commits tree on the running plugin instance.
func (h *adjRIBInConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, h.roots, nil)
	if err != nil {
		return fmt.Errorf("adj-rib-in conformance: build sections: %w", err)
	}
	verifyRaw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("adj-rib-in conformance: marshal verify: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformanceAdjRIBInVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("adj-rib-in conformance: verify callback: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(respRaw, &verifyOut); err != nil {
		return fmt.Errorf("adj-rib-in conformance: decode verify output: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("adj-rib-in conformance: verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(rpc.ConfigApplyInput{})
	if err != nil {
		return fmt.Errorf("adj-rib-in conformance: marshal apply: %w", err)
	}
	applyRespRaw, err := h.bridge.SendCallback(ctx, conformanceAdjRIBInApply, applyRaw)
	if err != nil {
		return fmt.Errorf("adj-rib-in conformance: apply callback: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRespRaw, &applyOut); err != nil {
		return fmt.Errorf("adj-rib-in conformance: decode apply output: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("adj-rib-in conformance: apply refused: %s", applyOut.Error)
	}

	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("tx-").Int(h.txSeq)
	committedRaw, err := json.Marshal(map[string]string{"transaction-id": txID.String()})
	if err != nil {
		return fmt.Errorf("adj-rib-in conformance: marshal committed: %w", err)
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceAdjRIBInCommitted, committedRaw); err != nil {
		return fmt.Errorf("adj-rib-in conformance: committed callback: %w", err)
	}
	h.prevTree = tree
	return nil
}

// Observe queries the running pre-policy view via ExecuteCommand and returns
// sorted coverage entries.
func (h *adjRIBInConformanceHarness) Observe(ctx context.Context) (any, error) {
	cmdRaw, err := json.Marshal(rpc.ExecuteCommandInput{Command: cmdAdjRIBInQueryPrePolicy})
	if err != nil {
		return nil, fmt.Errorf("adj-rib-in conformance: marshal command: %w", err)
	}
	outRaw, err := h.bridge.SendCallback(ctx, conformanceAdjRIBInExecute, cmdRaw)
	if err != nil {
		return nil, fmt.Errorf("adj-rib-in conformance: execute command: %w", err)
	}
	var cmdOut rpc.ExecuteCommandOutput
	if err := json.Unmarshal(outRaw, &cmdOut); err != nil {
		return nil, fmt.Errorf("adj-rib-in conformance: decode command output: %w", err)
	}
	if cmdOut.Status == rpc.StatusError {
		return nil, fmt.Errorf("adj-rib-in conformance: command failed: %s", string(cmdOut.Data))
	}
	var payload struct {
		Coverage struct {
			Families []struct {
				Peer    string `json:"peer"`
				Address string `json:"address"`
				Family  string `json:"family"`
				Status  string `json:"status"`
			} `json:"families"`
		} `json:"coverage"`
	}
	if err := json.Unmarshal(cmdOut.Data, &payload); err != nil {
		return nil, fmt.Errorf("adj-rib-in conformance: decode pre-policy payload: %w", err)
	}
	observed := make([]adjRIBInObservedEntry, 0, len(payload.Coverage.Families))
	for _, entry := range payload.Coverage.Families {
		peer := entry.Peer
		if peer == "" {
			peer = entry.Address
		}
		observed = append(observed, adjRIBInObservedEntry{
			Peer:   peer,
			Family: entry.Family,
			Status: entry.Status,
		})
	}
	slices.SortFunc(observed, func(a, b adjRIBInObservedEntry) int {
		return cmp.Or(cmp.Compare(a.Peer, b.Peer), cmp.Compare(a.Family, b.Family), cmp.Compare(a.Status, b.Status))
	})
	return observed, nil
}

// Close shuts down the running plugin instance and restores the EventBus.
func (h *adjRIBInConformanceHarness) Close() error {
	var closeErr error
	h.closeOnce.Do(func() {
		byeRaw, err := json.Marshal(rpc.ByeInput{Reason: "reload-conformance-close"})
		if err == nil {
			_, _ = h.bridge.SendCallback(context.Background(), conformanceAdjRIBInBye, byeRaw) //nolint:errcheck // best-effort shutdown notification
		}
		h.bridge.CloseCallbacks()
		if err := h.engineMux.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			closeErr = errors.Join(closeErr, err)
		}
		if err := h.engineConn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			closeErr = errors.Join(closeErr, err)
		}
		if err := h.pluginConn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			closeErr = errors.Join(closeErr, err)
		}
		<-h.done
		registry.SetEventBus(h.prevBus)
	})
	return closeErr
}
