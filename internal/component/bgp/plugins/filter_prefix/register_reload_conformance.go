// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- plugin registration

package filter_prefix

import (
	"cmp"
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
	conformancePrefixPluginName = "bgp-filter-prefix"
	conformancePrefixVerify     = "ze-plugin-callback:config-verify"
	conformancePrefixApply      = "ze-plugin-callback:config-apply"
	conformancePrefixCommitted  = "ze-plugin-callback:config-committed"
	conformancePrefixBye        = "ze-plugin-callback:bye"
)

func init() {
	if err := registry.RegisterReloadConformance(conformancePrefixPluginName, registry.ReloadConformanceFixture{
		Trees:      prefixConformanceTrees,
		NewHarness: newPrefixConformanceHarness,
	}); err != nil {
		panic("BUG: " + conformancePrefixPluginName + ": reload conformance registration failed: " + err.Error())
	}
}

type prefixObservedEntry struct {
	Prefix string
	Ge     uint8
	Le     uint8
}

type prefixObservedList struct {
	Name    string
	Entries []prefixObservedEntry
}

type prefixConformanceHarness struct {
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

func prefixConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"policy": map[string]any{
			"prefix-list": map[string]any{
				"pl-a": map[string]any{
					"entry": map[string]any{
						"e1": map[string]any{
							"prefix": "192.0.2.0/24",
							"ge":     "24",
							"le":     "28",
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		"policy": map[string]any{
			"prefix-list": map[string]any{
				"pl-b": map[string]any{
					"entry": map[string]any{
						"e1": map[string]any{
							"prefix": "2001:db8::/32",
							"le":     "48",
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

func newPrefixConformanceHarness() (registry.ReloadConformanceHarness, error) {
	_, warmCancel := sdk.SignalContext()
	warmCancel()

	installedPrefixLists.Store(nil)

	engineConn, pluginConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage("{}"), nil
	})
	bridgedConn := rpc.NewBridgedConn(pluginConn, bridge)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))

	h := &prefixConformanceHarness{
		roots:      registry.ConfigSectionRootsOf(conformancePrefixPluginName),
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

func (h *prefixConformanceHarness) runEngineLoop(conn net.Conn) {
	h.done <- RunFilterPrefix(conn)
}

func (h *prefixConformanceHarness) startupHandshake(ctx context.Context) error {
	req, err := h.readRequest(ctx, rpc.MethodDeclareRegistration)
	if err != nil {
		return err
	}
	if err := h.engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("filter-prefix conformance: send stage 1 result: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{}); err != nil {
		return fmt.Errorf("filter-prefix conformance: stage 2 configure: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:declare-capabilities")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-prefix conformance: send stage 3 ok: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("filter-prefix conformance: stage 4 share-registry: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:ready")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-prefix conformance: send stage 5 ok: %w", err)
	}
	return nil
}

func (h *prefixConformanceHarness) readRequest(ctx context.Context, expected string) (*rpc.Request, error) {
	select {
	case req, ok := <-h.engineMux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		if req.Method != expected {
			return nil, fmt.Errorf("filter-prefix conformance: expected %q, got %q", expected, req.Method)
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.engineMux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// Apply verifies, applies, and commits tree on the running plugin instance.
func (h *prefixConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, h.roots, nil)
	if err != nil {
		return fmt.Errorf("filter-prefix conformance: build sections: %w", err)
	}
	verifyRaw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("filter-prefix conformance: marshal verify: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformancePrefixVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("filter-prefix conformance: verify callback: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(respRaw, &verifyOut); err != nil {
		return fmt.Errorf("filter-prefix conformance: decode verify output: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-prefix conformance: verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(rpc.ConfigApplyInput{})
	if err != nil {
		return fmt.Errorf("filter-prefix conformance: marshal apply: %w", err)
	}
	applyRespRaw, err := h.bridge.SendCallback(ctx, conformancePrefixApply, applyRaw)
	if err != nil {
		return fmt.Errorf("filter-prefix conformance: apply callback: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRespRaw, &applyOut); err != nil {
		return fmt.Errorf("filter-prefix conformance: decode apply output: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-prefix conformance: apply refused: %s", applyOut.Error)
	}

	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("tx-").Int(h.txSeq)
	committedRaw, err := json.Marshal(map[string]string{"transaction-id": txID.String()})
	if err != nil {
		return fmt.Errorf("filter-prefix conformance: marshal committed: %w", err)
	}
	if _, err := h.bridge.SendCallback(ctx, conformancePrefixCommitted, committedRaw); err != nil {
		return fmt.Errorf("filter-prefix conformance: committed callback: %w", err)
	}
	h.prevTree = tree
	return nil
}

// Observe reads the compiled prefix lists installed by the plugin.
func (h *prefixConformanceHarness) Observe(_ context.Context) (any, error) {
	ptr := installedPrefixLists.Load()
	if ptr == nil {
		return []prefixObservedList(nil), nil
	}
	defs := *ptr
	observed := make([]prefixObservedList, 0, len(defs))
	for _, name := range slices.Sorted(maps.Keys(defs)) {
		list := defs[name]
		entries := make([]prefixObservedEntry, 0, len(list.entries))
		for i := range list.entries {
			entries = append(entries, prefixObservedEntry{
				Prefix: list.entries[i].Prefix.String(),
				Ge:     list.entries[i].Ge,
				Le:     list.entries[i].Le,
			})
		}
		slices.SortFunc(entries, func(a, b prefixObservedEntry) int {
			if c := cmp.Compare(a.Prefix, b.Prefix); c != 0 {
				return c
			}
			if c := cmp.Compare(a.Ge, b.Ge); c != 0 {
				return c
			}
			return cmp.Compare(a.Le, b.Le)
		})
		observed = append(observed, prefixObservedList{
			Name:    list.name,
			Entries: entries,
		})
	}
	return observed, nil
}

// Close shuts down the running plugin instance and clears the observer seam.
func (h *prefixConformanceHarness) Close() error {
	var closeErr error
	h.closeOnce.Do(func() {
		byeRaw, err := json.Marshal(rpc.ByeInput{Reason: "reload-conformance-close"})
		if err == nil {
			_, _ = h.bridge.SendCallback(context.Background(), conformancePrefixBye, byeRaw) //nolint:errcheck // best-effort shutdown notification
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
		installedPrefixLists.Store(nil)
	})
	return closeErr
}
