// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- plugin registration

package filter_aspath_length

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
	conformanceAsPathLengthPluginName = "bgp-filter-aspath-length"
	conformanceAsPathLengthVerify     = "ze-plugin-callback:config-verify"
	conformanceAsPathLengthApply      = "ze-plugin-callback:config-apply"
	conformanceAsPathLengthCommitted  = "ze-plugin-callback:config-committed"
	conformanceAsPathLengthBye        = "ze-plugin-callback:bye"
)

func init() {
	if err := registry.RegisterReloadConformance(conformanceAsPathLengthPluginName, registry.ReloadConformanceFixture{
		Trees:      asPathLengthConformanceTrees,
		NewHarness: newAsPathLengthConformanceHarness,
	}); err != nil {
		panic("BUG: " + conformanceAsPathLengthPluginName + ": reload conformance registration failed: " + err.Error())
	}
}

type asPathLengthObserved struct {
	Name string
	Min  int
	Max  int
}

type asPathLengthConformanceHarness struct {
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

func asPathLengthConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"policy": map[string]any{
			"as-path-length": map[string]any{
				"len-a": map[string]any{
					fieldMin: "1",
					fieldMax: "5",
				},
			},
		},
	}
	treeB = map[string]any{
		"policy": map[string]any{
			"as-path-length": map[string]any{
				"len-b": map[string]any{
					fieldMin: "2",
					fieldMax: "12",
				},
			},
		},
	}
	return treeA, treeB
}

func newAsPathLengthConformanceHarness() (registry.ReloadConformanceHarness, error) {
	_, warmCancel := sdk.SignalContext()
	warmCancel()

	installedAsPathLengthDefs.Store(nil)

	engineConn, pluginConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage("{}"), nil
	})
	bridgedConn := rpc.NewBridgedConn(pluginConn, bridge)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))

	h := &asPathLengthConformanceHarness{
		roots:      registry.ConfigSectionRootsOf(conformanceAsPathLengthPluginName),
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

func (h *asPathLengthConformanceHarness) runEngineLoop(conn net.Conn) {
	h.done <- RunFilterAsPathLength(conn)
}

func (h *asPathLengthConformanceHarness) startupHandshake(ctx context.Context) error {
	req, err := h.readRequest(ctx, rpc.MethodDeclareRegistration)
	if err != nil {
		return err
	}
	if err := h.engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("filter-aspath-length conformance: send stage 1 result: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{}); err != nil {
		return fmt.Errorf("filter-aspath-length conformance: stage 2 configure: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:declare-capabilities")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-aspath-length conformance: send stage 3 ok: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("filter-aspath-length conformance: stage 4 share-registry: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:ready")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-aspath-length conformance: send stage 5 ok: %w", err)
	}
	return nil
}

func (h *asPathLengthConformanceHarness) readRequest(ctx context.Context, expected string) (*rpc.Request, error) {
	select {
	case req, ok := <-h.engineMux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		if req.Method != expected {
			return nil, fmt.Errorf("filter-aspath-length conformance: expected %q, got %q", expected, req.Method)
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.engineMux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// Apply verifies, applies, and commits tree on the running plugin instance.
func (h *asPathLengthConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, h.roots, nil)
	if err != nil {
		return fmt.Errorf("filter-aspath-length conformance: build sections: %w", err)
	}
	verifyRaw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("filter-aspath-length conformance: marshal verify: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformanceAsPathLengthVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("filter-aspath-length conformance: verify callback: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(respRaw, &verifyOut); err != nil {
		return fmt.Errorf("filter-aspath-length conformance: decode verify output: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-aspath-length conformance: verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(rpc.ConfigApplyInput{})
	if err != nil {
		return fmt.Errorf("filter-aspath-length conformance: marshal apply: %w", err)
	}
	applyRespRaw, err := h.bridge.SendCallback(ctx, conformanceAsPathLengthApply, applyRaw)
	if err != nil {
		return fmt.Errorf("filter-aspath-length conformance: apply callback: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRespRaw, &applyOut); err != nil {
		return fmt.Errorf("filter-aspath-length conformance: decode apply output: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-aspath-length conformance: apply refused: %s", applyOut.Error)
	}

	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("tx-").Int(h.txSeq)
	committedRaw, err := json.Marshal(map[string]string{"transaction-id": txID.String()})
	if err != nil {
		return fmt.Errorf("filter-aspath-length conformance: marshal committed: %w", err)
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceAsPathLengthCommitted, committedRaw); err != nil {
		return fmt.Errorf("filter-aspath-length conformance: committed callback: %w", err)
	}
	h.prevTree = tree
	return nil
}

// Observe reads the parsed AS-path length bounds installed by the plugin.
func (h *asPathLengthConformanceHarness) Observe(_ context.Context) (any, error) {
	ptr := installedAsPathLengthDefs.Load()
	if ptr == nil {
		return []asPathLengthObserved(nil), nil
	}
	defs := *ptr
	observed := make([]asPathLengthObserved, 0, len(defs))
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		def := defs[name]
		observed = append(observed, asPathLengthObserved{
			Name: def.name,
			Min:  def.min,
			Max:  def.max,
		})
	}
	return observed, nil
}

// Close shuts down the running plugin instance and clears the observer seam.
func (h *asPathLengthConformanceHarness) Close() error {
	var closeErr error
	h.closeOnce.Do(func() {
		byeRaw, err := json.Marshal(rpc.ByeInput{Reason: "reload-conformance-close"})
		if err == nil {
			_, _ = h.bridge.SendCallback(context.Background(), conformanceAsPathLengthBye, byeRaw) //nolint:errcheck // best-effort shutdown notification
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
		installedAsPathLengthDefs.Store(nil)
	})
	return closeErr
}
