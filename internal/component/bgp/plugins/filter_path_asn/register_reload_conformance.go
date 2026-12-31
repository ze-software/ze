// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- plugin registration

package filter_path_asn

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
)

const (
	conformancePathASNPluginName = "bgp-filter-path-asn"
	conformancePathASNVerify     = "ze-plugin-callback:config-verify"
	conformancePathASNApply      = "ze-plugin-callback:config-apply"
	conformancePathASNCommitted  = "ze-plugin-callback:config-committed"
	conformancePathASNExecCmd    = "ze-plugin-callback:execute-command"
	conformancePathASNBye        = "ze-plugin-callback:bye"
)

func init() {
	if err := registry.RegisterReloadConformance(conformancePathASNPluginName, registry.ReloadConformanceFixture{
		Trees:      pathASNConformanceTrees,
		NewHarness: newPathASNConformanceHarness,
	}); err != nil {
		panic("BUG: " + conformancePathASNPluginName + ": reload conformance registration failed: " + err.Error())
	}
}

type pathASNObservedEntry struct {
	ASN       uint32   `json:"asn"`
	Direct    bool     `json:"direct,omitempty"`
	Indirect  bool     `json:"indirect,omitempty"`
	Origin    bool     `json:"origin,omitempty"`
	Positions []string `json:"positions,omitempty"`
}

type pathASNObservedList struct {
	Name    string                 `json:"name"`
	Entries []pathASNObservedEntry `json:"entries"`
}

type pathASNShowPayload struct {
	Lists []pathASNObservedList `json:"lists"`
}

type pathASNConformanceHarness struct {
	roots      []string
	prevTree   map[string]any
	bridge     *rpc.DirectBridge
	engineConn net.Conn
	pluginConn net.Conn
	engineMux  *rpc.MuxConn
	done       chan int
	closeOnce  sync.Once
	txSeq      int64
}

func pathASNConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"policy": map[string]any{
			"reject-asn": map[string]any{
				"no-transit-a": map[string]any{
					"indirect": []string{"174", "3356"},
				},
			},
		},
		"bgp": map[string]any{
			"router-id": "192.0.2.1",
			"session": map[string]any{
				columnASN: map[string]any{
					"local": "65000",
				},
			},
		},
	}
	treeB = map[string]any{
		"policy": map[string]any{
			"reject-asn": map[string]any{
				"no-transit-b": map[string]any{
					positionKeyDirect: []string{"65001"},
					"nth": map[string]any{
						"2": map[string]any{
							columnASN: []string{"2914"},
						},
					},
				},
			},
		},
		"bgp": map[string]any{
			"router-id": "192.0.2.1",
			"session": map[string]any{
				columnASN: map[string]any{
					"local": "65000",
				},
			},
		},
	}
	return treeA, treeB
}

func newPathASNConformanceHarness() (registry.ReloadConformanceHarness, error) {
	_, warmCancel := sdk.SignalContext()
	warmCancel()

	installedRejectASN.Store(nil)

	engineConn, pluginConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage("{}"), nil
	})
	bridgedConn := rpc.NewBridgedConn(pluginConn, bridge)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))

	h := &pathASNConformanceHarness{
		roots:      registry.ConfigSectionRootsOf(conformancePathASNPluginName),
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

func (h *pathASNConformanceHarness) runEngineLoop(conn net.Conn) {
	h.done <- runFilterPathASN(conn)
}

func (h *pathASNConformanceHarness) startupHandshake(ctx context.Context) error {
	req, err := h.readRequest(ctx, rpc.MethodDeclareRegistration)
	if err != nil {
		return err
	}
	if err := h.engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("filter-path-asn conformance: send stage 1 result: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{}); err != nil {
		return fmt.Errorf("filter-path-asn conformance: stage 2 configure: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:declare-capabilities")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-path-asn conformance: send stage 3 ok: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("filter-path-asn conformance: stage 4 share-registry: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:ready")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-path-asn conformance: send stage 5 ok: %w", err)
	}
	return nil
}

func (h *pathASNConformanceHarness) readRequest(ctx context.Context, expected string) (*rpc.Request, error) {
	select {
	case req, ok := <-h.engineMux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		if req.Method != expected {
			return nil, fmt.Errorf("filter-path-asn conformance: expected %q, got %q", expected, req.Method)
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.engineMux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// Apply verifies, applies, and commits tree on the running plugin instance.
func (h *pathASNConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, h.roots, nil)
	if err != nil {
		return fmt.Errorf("filter-path-asn conformance: build sections: %w", err)
	}
	verifyRaw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("filter-path-asn conformance: marshal verify: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformancePathASNVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("filter-path-asn conformance: verify callback: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(respRaw, &verifyOut); err != nil {
		return fmt.Errorf("filter-path-asn conformance: decode verify output: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-path-asn conformance: verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(rpc.ConfigApplyInput{})
	if err != nil {
		return fmt.Errorf("filter-path-asn conformance: marshal apply: %w", err)
	}
	applyRespRaw, err := h.bridge.SendCallback(ctx, conformancePathASNApply, applyRaw)
	if err != nil {
		return fmt.Errorf("filter-path-asn conformance: apply callback: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRespRaw, &applyOut); err != nil {
		return fmt.Errorf("filter-path-asn conformance: decode apply output: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-path-asn conformance: apply refused: %s", applyOut.Error)
	}

	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("tx-").Int(h.txSeq)
	committedRaw, err := json.Marshal(map[string]string{"transaction-id": txID.String()})
	if err != nil {
		return fmt.Errorf("filter-path-asn conformance: marshal committed: %w", err)
	}
	if _, err := h.bridge.SendCallback(ctx, conformancePathASNCommitted, committedRaw); err != nil {
		return fmt.Errorf("filter-path-asn conformance: committed callback: %w", err)
	}
	h.prevTree = tree
	return nil
}

// Observe queries the running plugin via show bgp reject-asn and returns sorted lists.
func (h *pathASNConformanceHarness) Observe(ctx context.Context) (any, error) {
	reqRaw, err := json.Marshal(rpc.ExecuteCommandInput{Command: cmdShowRejectASN})
	if err != nil {
		return nil, fmt.Errorf("filter-path-asn conformance: marshal show command: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformancePathASNExecCmd, reqRaw)
	if err != nil {
		return nil, fmt.Errorf("filter-path-asn conformance: execute show command: %w", err)
	}
	var cmdOut rpc.ExecuteCommandOutput
	if err := json.Unmarshal(respRaw, &cmdOut); err != nil {
		return nil, fmt.Errorf("filter-path-asn conformance: decode command output: %w", err)
	}
	if cmdOut.Status == rpc.StatusError {
		return nil, fmt.Errorf("filter-path-asn conformance: show command error: %s", string(cmdOut.Data))
	}

	dataRaw, err := json.Marshal(cmdOut.Data)
	if err != nil {
		return nil, fmt.Errorf("filter-path-asn conformance: marshal command data: %w", err)
	}
	var payload pathASNShowPayload
	if err := json.Unmarshal(dataRaw, &payload); err != nil {
		return nil, fmt.Errorf("filter-path-asn conformance: decode show payload: %w", err)
	}

	for i := range payload.Lists {
		for j := range payload.Lists[i].Entries {
			slices.Sort(payload.Lists[i].Entries[j].Positions)
		}
		slices.SortFunc(payload.Lists[i].Entries, func(a, b pathASNObservedEntry) int {
			return cmp.Compare(a.ASN, b.ASN)
		})
	}
	slices.SortFunc(payload.Lists, func(a, b pathASNObservedList) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return payload.Lists, nil
}

// Close shuts down the running plugin instance and clears installed reject-asn state.
func (h *pathASNConformanceHarness) Close() error {
	var closeErr error
	h.closeOnce.Do(func() {
		byeRaw, err := json.Marshal(rpc.ByeInput{Reason: "reload-conformance-close"})
		if err == nil {
			_, _ = h.bridge.SendCallback(context.Background(), conformancePathASNBye, byeRaw) //nolint:errcheck // best-effort shutdown notification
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
		installedRejectASN.Store(nil)
	})
	return closeErr
}
