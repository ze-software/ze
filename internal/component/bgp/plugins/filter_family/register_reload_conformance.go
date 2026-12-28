// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- plugin registration

package filter_family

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
	conformanceFFVerify    = "ze-plugin-callback:config-verify"
	conformanceFFApply     = "ze-plugin-callback:config-apply"
	conformanceFFCommitted = "ze-plugin-callback:config-committed"
	conformanceFFBye       = "ze-plugin-callback:bye"
)

func init() {
	if err := registry.RegisterReloadConformance(pluginName, registry.ReloadConformanceFixture{
		Trees:      ffConformanceTrees,
		NewHarness: newFFConformanceHarness,
	}); err != nil {
		panic("BUG: " + pluginName + ": reload conformance registration failed: " + err.Error())
	}
}

type ffObservedFilter struct {
	Name   string
	Family string
	Action string
}

type ffObservedRef struct {
	Name     string
	Instance string
}

type ffObservedState struct {
	Filters    []ffObservedFilter
	References []ffObservedRef
}

type ffConformanceHarness struct {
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

func ffConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"policy": map[string]any{
			"family-filter": map[string]any{
				"ff-a": map[string]any{
					"family": "ipv4/unicast",
					"action": "remove",
				},
			},
		},
		"bgp": map[string]any{
			"router-id": "192.0.2.1",
			"session": map[string]any{
				"asn": map[string]any{
					"local": "65000",
				},
			},
		},
	}
	treeB = map[string]any{
		"policy": map[string]any{
			"family-filter": map[string]any{
				"ff-b": map[string]any{
					"family": "ipv6/unicast",
					"action": "tear-down",
				},
			},
		},
		"bgp": map[string]any{
			"router-id": "192.0.2.1",
			"session": map[string]any{
				"asn": map[string]any{
					"local": "65000",
				},
			},
		},
	}
	return treeA, treeB
}

func newFFConformanceHarness() (registry.ReloadConformanceHarness, error) {
	_, warmCancel := sdk.SignalContext()
	warmCancel()

	instancesByName.Store(nil)
	referencedFilters.Store(nil)

	engineConn, pluginConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage("{}"), nil
	})
	bridgedConn := rpc.NewBridgedConn(pluginConn, bridge)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))

	h := &ffConformanceHarness{
		roots:      registry.ConfigSectionRootsOf(pluginName),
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

func (h *ffConformanceHarness) runEngineLoop(conn net.Conn) {
	h.done <- runFilterFamily(conn)
}

func (h *ffConformanceHarness) startupHandshake(ctx context.Context) error {
	req, err := h.readRequest(ctx, rpc.MethodDeclareRegistration)
	if err != nil {
		return err
	}
	if err := h.engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("filter-family conformance: send stage 1 result: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{}); err != nil {
		return fmt.Errorf("filter-family conformance: stage 2 configure: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:declare-capabilities")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-family conformance: send stage 3 ok: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("filter-family conformance: stage 4 share-registry: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:ready")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-family conformance: send stage 5 ok: %w", err)
	}
	return nil
}

func (h *ffConformanceHarness) readRequest(ctx context.Context, expected string) (*rpc.Request, error) {
	select {
	case req, ok := <-h.engineMux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		if req.Method != expected {
			return nil, fmt.Errorf("filter-family conformance: expected %q, got %q", expected, req.Method)
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.engineMux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// Apply verifies, applies, and commits tree on the running plugin instance.
func (h *ffConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, h.roots, nil)
	if err != nil {
		return fmt.Errorf("filter-family conformance: build sections: %w", err)
	}
	verifyRaw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("filter-family conformance: marshal verify: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformanceFFVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("filter-family conformance: verify callback: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(respRaw, &verifyOut); err != nil {
		return fmt.Errorf("filter-family conformance: decode verify output: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-family conformance: verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(rpc.ConfigApplyInput{})
	if err != nil {
		return fmt.Errorf("filter-family conformance: marshal apply: %w", err)
	}
	applyRespRaw, err := h.bridge.SendCallback(ctx, conformanceFFApply, applyRaw)
	if err != nil {
		return fmt.Errorf("filter-family conformance: apply callback: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRespRaw, &applyOut); err != nil {
		return fmt.Errorf("filter-family conformance: decode apply output: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-family conformance: apply refused: %s", applyOut.Error)
	}

	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("tx-").Int(h.txSeq)
	committedRaw, err := json.Marshal(map[string]string{"transaction-id": txID.String()})
	if err != nil {
		return fmt.Errorf("filter-family conformance: marshal committed: %w", err)
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceFFCommitted, committedRaw); err != nil {
		return fmt.Errorf("filter-family conformance: committed callback: %w", err)
	}
	h.prevTree = tree
	return nil
}

// Observe reads the applied family-filter definitions and active references.
func (h *ffConformanceHarness) Observe(_ context.Context) (any, error) {
	var state ffObservedState
	if ptr := instancesByName.Load(); ptr != nil {
		defs := *ptr
		state.Filters = make([]ffObservedFilter, 0, len(defs))
		for _, name := range slices.Sorted(maps.Keys(defs)) {
			ff := defs[name]
			state.Filters = append(state.Filters, ffObservedFilter{
				Name:   ff.name,
				Family: ff.family.String(),
				Action: ff.action,
			})
		}
	}
	if ptr := referencedFilters.Load(); ptr != nil {
		refs := *ptr
		state.References = make([]ffObservedRef, 0, len(refs))
		for i := range refs {
			state.References = append(state.References, ffObservedRef{
				Name:     refs[i].filter,
				Instance: refs[i].networkInstance,
			})
		}
		slices.SortFunc(state.References, func(a, b ffObservedRef) int {
			if c := cmp.Compare(a.Instance, b.Instance); c != 0 {
				return c
			}
			return cmp.Compare(a.Name, b.Name)
		})
	}
	return state, nil
}

// Close shuts down the running plugin instance and resets plugin state.
func (h *ffConformanceHarness) Close() error {
	var closeErr error
	h.closeOnce.Do(func() {
		byeRaw, err := json.Marshal(rpc.ByeInput{Reason: "reload-conformance-close"})
		if err == nil {
			_, _ = h.bridge.SendCallback(context.Background(), conformanceFFBye, byeRaw) //nolint:errcheck // best-effort shutdown notification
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
		instancesByName.Store(nil)
		referencedFilters.Store(nil)
	})
	return closeErr
}
