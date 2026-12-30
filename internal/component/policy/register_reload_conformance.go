// Design: docs/architecture/rib/unified-locrib.md -- policy reload conformance fixture

package policy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	conformancePolicyStmt        = "CONFORM"
	conformanceRIBRoot           = "rib"
	conformancePrefixA           = "192.0.2.0/24"
	conformancePrefixB           = "198.51.100.0/24"
	conformanceProbeA            = "192.0.2.1/32"
	conformanceProbeB            = "198.51.100.1/32"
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

func init() {
	err := registry.RegisterReloadConformance(PluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newPolicyConformanceHarness(), nil
		},
	})
	if err != nil {
		panic("BUG: " + PluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = buildPolicyTree(conformancePrefixA)
	treeB = buildPolicyTree(conformancePrefixB)
	return treeA, treeB
}

func buildPolicyTree(denyPrefix string) map[string]any {
	return map[string]any{
		RootName: map[string]any{
			StatementFilterType: map[string]any{
				conformancePolicyStmt: map[string]any{
					"rule": map[string]any{
						"drop-prefix": map[string]any{
							"when": map[string]any{
								"prefix": map[string]any{
									denyPrefix: map[string]any{"le": 32},
								},
							},
							"action": statementActionNameDeny,
						},
					},
					"default": statementActionNameAccept,
				},
			},
		},
		conformanceRIBRoot: map[string]any{
			"filter": map[string]any{
				filterDirectionImport: map[string]any{
					"filters": []any{conformancePolicyStmt},
					"final":   statementActionNameAccept,
				},
			},
		},
	}
}

type policyProbeVerdict struct {
	Prefix string
	Action ribpolicy.Action
}

type policyConformanceHarness struct {
	engineEnd net.Conn
	pluginEnd net.Conn
	mux       *rpc.MuxConn
	bridge    *rpc.DirectBridge
	done      chan int
	started   bool
	closeOnce sync.Once
	closeErr  error
}

func newPolicyConformanceHarness() *policyConformanceHarness {
	locrib.PublishPolicy(nil)
	engineEnd, pluginEnd := net.Pipe()
	h := &policyConformanceHarness{
		engineEnd: engineEnd,
		pluginEnd: pluginEnd,
		mux:       rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		bridge:    rpc.NewDirectBridge(),
		done:      make(chan int, 1),
	}
	go h.runEngine(rpc.NewBridgedConn(pluginEnd, h.bridge), h.done)
	return h
}

func (h *policyConformanceHarness) runEngine(conn net.Conn, done chan<- int) {
	done <- runPolicy(conn)
}

func (h *policyConformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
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

func (h *policyConformanceHarness) performStartup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      PluginName,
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

func (h *policyConformanceHarness) performReload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerifyOrApply(ctx, callbackConfigVerify, &rpc.ConfigVerifyInput{Sections: sections}); err != nil {
		return err
	}
	diffSections := make([]rpc.ConfigDiffSection, 0, 2)
	for _, root := range []string{RootName, conformanceRIBRoot} {
		newData, err := encodeConformanceRoot(tree, root)
		if err != nil {
			return err
		}
		diffSections = append(diffSections, rpc.ConfigDiffSection{
			Root:    root,
			Changed: newData,
		})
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

func (h *policyConformanceHarness) sendCallback(ctx context.Context, method string, params any) (json.RawMessage, error) {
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

func (h *policyConformanceHarness) callVerifyOrApply(ctx context.Context, method string, params any) error {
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

func (h *policyConformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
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

func (h *policyConformanceHarness) expectOK(ctx context.Context, want string) error {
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

func (h *policyConformanceHarness) waitBridgeReady(ctx context.Context) error {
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

// Observe evaluates two probe prefixes against the published Loc-RIB policy snapshot.
func (h *policyConformanceHarness) Observe(_ context.Context) (any, error) {
	snap := ribpolicy.Current()
	if snap == nil {
		return nil, errors.New("policy snapshot is nil")
	}
	probes := []string{conformanceProbeA, conformanceProbeB}
	out := make([]policyProbeVerdict, 0, len(probes))
	for _, probe := range probes {
		pfx := netip.MustParsePrefix(probe)
		verdict := snap.Evaluate(ribpolicy.Route{
			Family: family.IPv4Unicast,
			Prefix: pfx,
		})
		out = append(out, policyProbeVerdict{
			Prefix: probe,
			Action: verdict.Action,
		})
	}
	return out, nil
}

// Close shuts down the policy plugin engine and clears the published Loc-RIB policy snapshot.
func (h *policyConformanceHarness) Close() error {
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
		locrib.PublishPolicy(nil)
	})
	return h.closeErr
}

func encodeConformanceSections(tree map[string]any) ([]rpc.ConfigSection, error) {
	roots := []string{RootName, conformanceRIBRoot}
	sections := make([]rpc.ConfigSection, 0, len(roots))
	for _, root := range roots {
		data, err := encodeConformanceRoot(tree, root)
		if err != nil {
			return nil, err
		}
		sections = append(sections, rpc.ConfigSection{Root: root, Data: data})
	}
	return sections, nil
}

func encodeConformanceRoot(tree map[string]any, root string) (string, error) {
	sub, ok := tree[root]
	if !ok {
		return "", fmt.Errorf("missing %s section", root)
	}
	raw, err := json.Marshal(map[string]any{root: sub})
	if err != nil {
		return "", fmt.Errorf("marshal %s section: %w", root, err)
	}
	return string(raw), nil
}
