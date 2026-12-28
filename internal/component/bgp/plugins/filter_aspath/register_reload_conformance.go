// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- plugin registration

package filter_aspath

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
	conformanceAsPathPluginName = "bgp-filter-aspath"
	conformanceAsPathVerify     = "ze-plugin-callback:config-verify"
	conformanceAsPathApply      = "ze-plugin-callback:config-apply"
	conformanceAsPathCommitted  = "ze-plugin-callback:config-committed"
	conformanceAsPathBye        = "ze-plugin-callback:bye"
)

func init() {
	if err := registry.RegisterReloadConformance(conformanceAsPathPluginName, registry.ReloadConformanceFixture{
		Trees:      asPathConformanceTrees,
		NewHarness: newAsPathConformanceHarness,
	}); err != nil {
		panic("BUG: " + conformanceAsPathPluginName + ": reload conformance registration failed: " + err.Error())
	}
}

type asPathObservedList struct {
	Name     string
	Patterns []string
}

type asPathConformanceHarness struct {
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

func asPathConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"policy": map[string]any{
			"as-path-list": map[string]any{
				"list-a": map[string]any{
					"entry": map[string]any{
						"^65001$": map[string]any{},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		"policy": map[string]any{
			"as-path-list": map[string]any{
				"list-b": map[string]any{
					"entry": map[string]any{
						"^65002 ": map[string]any{},
					},
				},
			},
		},
	}
	return treeA, treeB
}

func newAsPathConformanceHarness() (registry.ReloadConformanceHarness, error) {
	_, warmCancel := sdk.SignalContext()
	warmCancel()

	installedAsPathLists.Store(nil)

	engineConn, pluginConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage("{}"), nil
	})
	bridgedConn := rpc.NewBridgedConn(pluginConn, bridge)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))

	h := &asPathConformanceHarness{
		roots:      registry.ConfigSectionRootsOf(conformanceAsPathPluginName),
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

func (h *asPathConformanceHarness) runEngineLoop(conn net.Conn) {
	h.done <- runFilterAsPath(conn)
}

func (h *asPathConformanceHarness) startupHandshake(ctx context.Context) error {
	req, err := h.readRequest(ctx, rpc.MethodDeclareRegistration)
	if err != nil {
		return err
	}
	if err := h.engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("filter-aspath conformance: send stage 1 result: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{}); err != nil {
		return fmt.Errorf("filter-aspath conformance: stage 2 configure: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:declare-capabilities")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-aspath conformance: send stage 3 ok: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("filter-aspath conformance: stage 4 share-registry: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:ready")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-aspath conformance: send stage 5 ok: %w", err)
	}
	return nil
}

func (h *asPathConformanceHarness) readRequest(ctx context.Context, expected string) (*rpc.Request, error) {
	select {
	case req, ok := <-h.engineMux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		if req.Method != expected {
			return nil, fmt.Errorf("filter-aspath conformance: expected %q, got %q", expected, req.Method)
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.engineMux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// Apply verifies, applies, and commits tree on the running plugin instance.
func (h *asPathConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, h.roots, nil)
	if err != nil {
		return fmt.Errorf("filter-aspath conformance: build sections: %w", err)
	}
	verifyRaw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("filter-aspath conformance: marshal verify: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformanceAsPathVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("filter-aspath conformance: verify callback: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(respRaw, &verifyOut); err != nil {
		return fmt.Errorf("filter-aspath conformance: decode verify output: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-aspath conformance: verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(rpc.ConfigApplyInput{})
	if err != nil {
		return fmt.Errorf("filter-aspath conformance: marshal apply: %w", err)
	}
	applyRespRaw, err := h.bridge.SendCallback(ctx, conformanceAsPathApply, applyRaw)
	if err != nil {
		return fmt.Errorf("filter-aspath conformance: apply callback: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRespRaw, &applyOut); err != nil {
		return fmt.Errorf("filter-aspath conformance: decode apply output: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-aspath conformance: apply refused: %s", applyOut.Error)
	}

	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("tx-").Int(h.txSeq)
	committedRaw, err := json.Marshal(map[string]string{"transaction-id": txID.String()})
	if err != nil {
		return fmt.Errorf("filter-aspath conformance: marshal committed: %w", err)
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceAsPathCommitted, committedRaw); err != nil {
		return fmt.Errorf("filter-aspath conformance: committed callback: %w", err)
	}
	h.prevTree = tree
	return nil
}

// Observe reads the compiled AS-path lists installed by the plugin.
func (h *asPathConformanceHarness) Observe(_ context.Context) (any, error) {
	ptr := installedAsPathLists.Load()
	if ptr == nil {
		return []asPathObservedList(nil), nil
	}
	defs := *ptr
	observed := make([]asPathObservedList, 0, len(defs))
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		list := defs[name]
		patterns := make([]string, 0, len(list.entries))
		for i := range list.entries {
			patterns = append(patterns, list.entries[i].regex.String())
		}
		observed = append(observed, asPathObservedList{
			Name:     list.name,
			Patterns: patterns,
		})
	}
	return observed, nil
}

// Close shuts down the running plugin instance and clears the observer seam.
func (h *asPathConformanceHarness) Close() error {
	var closeErr error
	h.closeOnce.Do(func() {
		byeRaw, err := json.Marshal(rpc.ByeInput{Reason: "reload-conformance-close"})
		if err == nil {
			_, _ = h.bridge.SendCallback(context.Background(), conformanceAsPathBye, byeRaw) //nolint:errcheck // best-effort shutdown notification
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
		installedAsPathLists.Store(nil)
	})
	return closeErr
}
