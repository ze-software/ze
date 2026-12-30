// Design: docs/architecture/plugin/plugin-system.md -- reload conformance fixture

package route_refresh

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	conformanceRRTxID           = "conformance-rr-tx"
	conformanceRRMethodCaps     = "ze-plugin-engine:declare-capabilities"
	conformanceRRMethodReady    = "ze-plugin-engine:ready"
	conformanceRRMethodIssue    = "ze-plugin-engine:report-issue"
	conformanceRRMethodRegMet   = "ze-plugin-engine:register-metrics"
	conformanceRRMethodUpdMet   = "ze-plugin-engine:update-metrics"
	conformanceRRCBConfigure    = "ze-plugin-callback:configure"
	conformanceRRCBShareReg     = "ze-plugin-callback:share-registry"
	conformanceRRCBConfigVerify = "ze-plugin-callback:config-verify"
	conformanceRRCBConfigApply  = "ze-plugin-callback:config-apply"
	conformanceRRCBConfigCommit = "ze-plugin-callback:config-committed"
	conformanceRRCBBye          = "ze-plugin-callback:bye"
	conformanceRRLeaf           = "route-refresh"
	conformanceRRSession        = "session"
	conformanceRRTimeout        = 5 * time.Second
)

func init() {
	if err := registry.RegisterReloadConformance(routeRefreshPluginName, registry.ReloadConformanceFixture{
		Trees: conformanceTrees,
		NewHarness: func() (registry.ReloadConformanceHarness, error) {
			return newConformanceHarness(), nil
		},
	}); err != nil {
		panic("BUG: " + routeRefreshPluginName + ": register reload conformance: " + err.Error())
	}
}

func conformanceTrees() (treeA, treeB map[string]any) {
	treeA = map[string]any{
		configRootBGP: map[string]any{
			"peer": map[string]any{
				"edge": map[string]any{
					conformanceRRSession: map[string]any{
						keyCapability: map[string]any{
							conformanceRRLeaf: "enable",
						},
					},
				},
				"core": map[string]any{
					conformanceRRSession: map[string]any{
						keyCapability: map[string]any{
							conformanceRRLeaf: "disable",
						},
					},
				},
			},
		},
	}
	treeB = map[string]any{
		configRootBGP: map[string]any{
			"peer": map[string]any{
				"edge": map[string]any{
					conformanceRRSession: map[string]any{
						keyCapability: map[string]any{
							conformanceRRLeaf: "disable",
						},
					},
				},
				"core": map[string]any{
					conformanceRRSession: map[string]any{
						keyCapability: map[string]any{
							conformanceRRLeaf: "enable",
						},
					},
				},
			},
		},
	}
	return treeA, treeB
}

type conformancePeerRRObservation struct {
	Instance string
	Peer     string
	Mode     string
}

type conformanceHarness struct {
	engineEnd  net.Conn
	pluginEnd  net.Conn
	mux        *rpc.MuxConn
	engineDone chan int
	serveDone  chan struct{}
	prevTree   map[string]any
	mu         sync.Mutex
	committed  []rpc.ConfigSection
	started    bool
	closeOnce  sync.Once
	closeErr   error
}

func newConformanceHarness() *conformanceHarness {
	sdk.HostOwnsSignals()
	engineEnd, pluginEnd := net.Pipe()
	h := &conformanceHarness{
		engineEnd:  engineEnd,
		pluginEnd:  pluginEnd,
		mux:        rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
		engineDone: make(chan int, 1),
		serveDone:  make(chan struct{}),
	}
	go h.runPlugin()
	return h
}

func (h *conformanceHarness) runPlugin() {
	h.engineDone <- RunRouteRefreshPlugin(h.pluginEnd)
}

func (h *conformanceHarness) serveRequests() {
	defer close(h.serveDone)
	for req := range h.mux.Requests() {
		ctx, cancel := context.WithTimeout(context.Background(), conformanceRRTimeout)
		switch req.Method {
		case conformanceRRMethodIssue, conformanceRRMethodRegMet, conformanceRRMethodUpdMet:
			_ = h.mux.SendOK(ctx, req.ID)
		default:
			_ = h.mux.SendError(ctx, req.ID, "unexpected engine request: "+req.Method)
		}
		cancel()
	}
}

func (h *conformanceHarness) Apply(ctx context.Context, tree map[string]any) error {
	sections, err := config.BuildEndpointSections(nil, h.prevTree, tree, []string{configRootBGP, instanceRootBGP})
	if err != nil {
		return err
	}
	if !h.started {
		if err := h.startup(ctx, sections); err != nil {
			return err
		}
		h.started = true
		h.prevTree = tree
		h.setCommitted(sections)
		return nil
	}
	if err := h.reload(ctx, sections, tree); err != nil {
		return err
	}
	h.setCommitted(sections)
	return nil
}

func (h *conformanceHarness) setCommitted(sections []rpc.ConfigSection) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.committed = slices.Clone(sections)
}

func (h *conformanceHarness) startup(ctx context.Context, sections []rpc.ConfigSection) error {
	if err := h.expectMethod(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
		PluginName:      routeRefreshPluginName,
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceRRCBConfigure, &rpc.ConfigureInput{Sections: sections}); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if err := h.expectOK(ctx, conformanceRRMethodCaps); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceRRCBShareReg, &rpc.ShareRegistryInput{}); err != nil {
		return fmt.Errorf("share-registry: %w", err)
	}
	if err := h.expectOK(ctx, conformanceRRMethodReady); err != nil {
		return err
	}
	go h.serveRequests() //nolint:gosec // G118: harness server goroutine outlives startup ctx and stops when Close closes h.mux
	if _, err := h.mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil); err != nil {
		return fmt.Errorf("runtime-ready: %w", err)
	}
	return nil
}

func (h *conformanceHarness) reload(ctx context.Context, sections []rpc.ConfigSection, tree map[string]any) error {
	if err := h.callVerify(ctx, sections); err != nil {
		return err
	}
	if err := h.callApply(ctx, &rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{{Root: configRootBGP}},
	}); err != nil {
		return err
	}
	if _, err := h.mux.CallRPC(ctx, conformanceRRCBConfigCommit, map[string]any{"transaction-id": conformanceRRTxID}); err != nil {
		return fmt.Errorf("config-committed: %w", err)
	}
	h.prevTree = tree
	return nil
}

func (h *conformanceHarness) callVerify(ctx context.Context, sections []rpc.ConfigSection) error {
	raw, err := h.mux.CallRPC(ctx, conformanceRRCBConfigVerify, &rpc.ConfigVerifyInput{Sections: sections})
	if err != nil {
		return fmt.Errorf("config-verify: %w", err)
	}
	var out rpc.ConfigVerifyOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("config-verify unmarshal: %w", err)
	}
	if out.Status == rpc.StatusError {
		return fmt.Errorf("config-verify refused: %s", out.Error)
	}
	return nil
}

func (h *conformanceHarness) callApply(ctx context.Context, input *rpc.ConfigApplyInput) error {
	raw, err := h.mux.CallRPC(ctx, conformanceRRCBConfigApply, input)
	if err != nil {
		return fmt.Errorf("config-apply: %w", err)
	}
	var out rpc.ConfigApplyOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("config-apply unmarshal: %w", err)
	}
	if out.Status == rpc.StatusError {
		return fmt.Errorf("config-apply refused: %s", out.Error)
	}
	return nil
}

func (h *conformanceHarness) Observe(context.Context) (any, error) {
	h.mu.Lock()
	sections := slices.Clone(h.committed)
	h.mu.Unlock()
	var obs []conformancePeerRRObservation
	for _, sec := range sections {
		if sec.Root != configRootBGP && sec.Root != instanceRootBGP {
			continue
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(sec.Data), &doc); err != nil {
			return nil, fmt.Errorf("unmarshal committed bgp section: %w", err)
		}
		bgpMap, ok := doc[configRootBGP].(map[string]any)
		if !ok {
			continue
		}
		peers, ok := bgpMap["peer"].(map[string]any)
		if !ok {
			continue
		}
		for peerName, rawPeer := range peers {
			peerMap, ok := rawPeer.(map[string]any)
			if !ok {
				continue
			}
			session, ok := peerMap[conformanceRRSession].(map[string]any)
			if !ok {
				continue
			}
			caps, ok := session[keyCapability].(map[string]any)
			if !ok {
				continue
			}
			mode, _ := caps[conformanceRRLeaf].(string)
			obs = append(obs, conformancePeerRRObservation{
				Instance: sec.NetworkInstance,
				Peer:     peerName,
				Mode:     mode,
			})
		}
	}
	slices.SortFunc(obs, func(a, b conformancePeerRRObservation) int {
		if c := cmp.Compare(a.Instance, b.Instance); c != 0 {
			return c
		}
		return cmp.Compare(a.Peer, b.Peer)
	})
	return obs, nil
}

func (h *conformanceHarness) expectMethod(ctx context.Context, want string, result any) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("waiting for %s: mux closed", want)
		}
		if req.Method != want {
			return fmt.Errorf("expected %q, got %q", want, req.Method)
		}
		return h.mux.SendResult(ctx, req.ID, result)
	case <-ctx.Done():
		return fmt.Errorf("waiting for %s: %w", want, ctx.Err())
	}
}

func (h *conformanceHarness) expectOK(ctx context.Context, want string) error {
	select {
	case req, ok := <-h.mux.Requests():
		if !ok {
			return fmt.Errorf("waiting for %s: mux closed", want)
		}
		if req.Method != want {
			return fmt.Errorf("expected %q, got %q", want, req.Method)
		}
		return h.mux.SendOK(ctx, req.ID)
	case <-ctx.Done():
		return fmt.Errorf("waiting for %s: %w", want, ctx.Err())
	}
}

func (h *conformanceHarness) Close() error {
	h.closeOnce.Do(func() {
		if h.started {
			ctx, cancel := context.WithTimeout(context.Background(), conformanceRRTimeout)
			_, _ = h.mux.CallRPC(ctx, conformanceRRCBBye, nil) //nolint:errcheck // best-effort graceful shutdown
			cancel()
		}
		_ = h.mux.Close()
		if err := h.engineEnd.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
			h.closeErr = err
		}
		if h.started {
			<-h.serveDone
		}
		<-h.engineDone
	})
	return h.closeErr
}
