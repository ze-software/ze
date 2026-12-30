// Design: docs/architecture/plugin/plugin-system.md -- registration-driven reload conformance
// Related: register.go -- plugin registration

package filter_community

import (
	"context"
	"encoding/hex"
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
	conformanceCommunityVerify    = "ze-plugin-callback:config-verify"
	conformanceCommunityApply     = "ze-plugin-callback:config-apply"
	conformanceCommunityCommitted = "ze-plugin-callback:config-committed"
	conformanceCommunityBye       = "ze-plugin-callback:bye"
)

func init() {
	if err := registry.RegisterReloadConformance(filterCommunityPluginName, registry.ReloadConformanceFixture{
		Trees:      communityConformanceTrees,
		NewHarness: newCommunityConformanceHarness,
	}); err != nil {
		panic("BUG: " + filterCommunityPluginName + ": reload conformance registration failed: " + err.Error())
	}
}

type communityObservedDef struct {
	Name   string
	Type   string
	Values []string
}

type communityObservedPeer struct {
	Peer        string
	IngressTag  []string
	EgressTag   []string
	IngressRefs []string
}

type communityObservedState struct {
	Defs  []communityObservedDef
	Peers []communityObservedPeer
}

type communityConformanceHarness struct {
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

const communityKey = "community"

func communityConformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		"bgp": map[string]any{
			communityKey: map[string]any{
				"standard": map[string]any{
					"tag-a": map[string]any{
						"value": []string{"65001:100"},
					},
				},
			},
			"peer": map[string]any{
				"peer-a": map[string]any{
					"connection": map[string]any{
						"remote": map[string]any{"ip": "192.0.2.1"},
					},
					"filter": map[string]any{
						"import": map[string]any{
							"filters": []string{"bgp-filter-community:ingress"},
						},
						"ingress": map[string]any{
							communityKey: map[string]any{
								"tag": []string{"tag-a"},
							},
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		"bgp": map[string]any{
			communityKey: map[string]any{
				"large": map[string]any{
					"tag-b": map[string]any{
						"value": []string{"65002:10:20"},
					},
				},
			},
			"peer": map[string]any{
				"peer-b": map[string]any{
					"connection": map[string]any{
						"remote": map[string]any{"ip": "192.0.2.2"},
					},
					"filter": map[string]any{
						"export": map[string]any{
							"filters": []string{"bgp-filter-community:egress"},
						},
						"egress": map[string]any{
							communityKey: map[string]any{
								"tag": []string{"tag-b"},
							},
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

func newCommunityConformanceHarness() (registry.ReloadConformanceHarness, error) {
	_, warmCancel := sdk.SignalContext()
	warmCancel()

	engineConn, pluginConn := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage("{}"), nil
	})
	bridgedConn := rpc.NewBridgedConn(pluginConn, bridge)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))

	h := &communityConformanceHarness{
		roots:      registry.ConfigSectionRootsOf(filterCommunityPluginName),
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

func (h *communityConformanceHarness) runEngineLoop(conn net.Conn) {
	h.done <- runFilterCommunity(conn)
}

func (h *communityConformanceHarness) startupHandshake(ctx context.Context) error {
	req, err := h.readRequest(ctx, rpc.MethodDeclareRegistration)
	if err != nil {
		return err
	}
	if err := h.engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}); err != nil {
		return fmt.Errorf("filter-community conformance: send stage 1 result: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{}); err != nil {
		return fmt.Errorf("filter-community conformance: stage 2 configure: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:declare-capabilities")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-community conformance: send stage 3 ok: %w", err)
	}
	if _, err := h.engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("filter-community conformance: stage 4 share-registry: %w", err)
	}
	req, err = h.readRequest(ctx, "ze-plugin-engine:ready")
	if err != nil {
		return err
	}
	if err := h.engineMux.SendOK(ctx, req.ID); err != nil {
		return fmt.Errorf("filter-community conformance: send stage 5 ok: %w", err)
	}
	return nil
}

func (h *communityConformanceHarness) readRequest(ctx context.Context, expected string) (*rpc.Request, error) {
	select {
	case req, ok := <-h.engineMux.Requests():
		if !ok {
			return nil, rpc.ErrMuxConnClosed
		}
		if req.Method != expected {
			return nil, fmt.Errorf("filter-community conformance: expected %q, got %q", expected, req.Method)
		}
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-h.engineMux.Done():
		return nil, rpc.ErrMuxConnClosed
	}
}

// Apply verifies, applies, and commits tree on the running plugin instance.
func (h *communityConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildReloadSections(nil, h.prevTree, tree, h.roots, nil)
	if err != nil {
		return fmt.Errorf("filter-community conformance: build sections: %w", err)
	}
	verifyRaw, err := json.Marshal(rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("filter-community conformance: marshal verify: %w", err)
	}
	respRaw, err := h.bridge.SendCallback(ctx, conformanceCommunityVerify, verifyRaw)
	if err != nil {
		return fmt.Errorf("filter-community conformance: verify callback: %w", err)
	}
	var verifyOut rpc.ConfigVerifyOutput
	if err := json.Unmarshal(respRaw, &verifyOut); err != nil {
		return fmt.Errorf("filter-community conformance: decode verify output: %w", err)
	}
	if verifyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-community conformance: verify refused: %s", verifyOut.Error)
	}

	applyRaw, err := json.Marshal(rpc.ConfigApplyInput{})
	if err != nil {
		return fmt.Errorf("filter-community conformance: marshal apply: %w", err)
	}
	applyRespRaw, err := h.bridge.SendCallback(ctx, conformanceCommunityApply, applyRaw)
	if err != nil {
		return fmt.Errorf("filter-community conformance: apply callback: %w", err)
	}
	var applyOut rpc.ConfigApplyOutput
	if err := json.Unmarshal(applyRespRaw, &applyOut); err != nil {
		return fmt.Errorf("filter-community conformance: decode apply output: %w", err)
	}
	if applyOut.Status == rpc.StatusError {
		return fmt.Errorf("filter-community conformance: apply refused: %s", applyOut.Error)
	}

	h.txSeq++
	var txID textbuf.Buffer
	txID.Str("tx-").Int(h.txSeq)
	committedRaw, err := json.Marshal(map[string]string{"transaction-id": txID.String()})
	if err != nil {
		return fmt.Errorf("filter-community conformance: marshal committed: %w", err)
	}
	if _, err := h.bridge.SendCallback(ctx, conformanceCommunityCommitted, committedRaw); err != nil {
		return fmt.Errorf("filter-community conformance: committed callback: %w", err)
	}
	h.prevTree = tree
	return nil
}

// Observe reads the published community definitions and per-peer filter rules.
func (h *communityConformanceHarness) Observe(_ context.Context) (any, error) {
	mu.RLock()
	defer mu.RUnlock()

	defs := make([]communityObservedDef, 0, len(definitions))
	for _, name := range slices.Sorted(maps.Keys(definitions)) {
		def := definitions[name]
		vals := make([]string, 0, len(def.wireValues))
		for _, raw := range def.wireValues {
			vals = append(vals, hex.EncodeToString(raw))
		}
		defs = append(defs, communityObservedDef{
			Name:   name,
			Type:   def.typ.String(),
			Values: vals,
		})
	}

	peers := make([]communityObservedPeer, 0, len(peerConfigs))
	for _, peer := range slices.Sorted(maps.Keys(peerConfigs)) {
		fc := peerConfigs[peer]
		peers = append(peers, communityObservedPeer{
			Peer:        peer,
			IngressTag:  slices.Clone(fc.ingressTag),
			EgressTag:   slices.Clone(fc.egressTag),
			IngressRefs: slices.Clone(fc.ingressStrip),
		})
	}

	return communityObservedState{
		Defs:  defs,
		Peers: peers,
	}, nil
}

// Close shuts down the running plugin instance cleanly.
func (h *communityConformanceHarness) Close() error {
	var closeErr error
	h.closeOnce.Do(func() {
		byeRaw, err := json.Marshal(rpc.ByeInput{Reason: "reload-conformance-close"})
		if err == nil {
			_, _ = h.bridge.SendCallback(context.Background(), conformanceCommunityBye, byeRaw) //nolint:errcheck // best-effort shutdown notification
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
	})
	return closeErr
}
